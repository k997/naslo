package immich

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	immich "naslo/integrations/immich"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// service_test.go — 服务面的钉测:真控制库(Bootstrap 迁移链尾)+ 内存
// 密封面 + httptest 上游。钉的是请求边界(§2.1:会话事实→映射→后端
// session→调用)、凭据分层(管理 key 面 x-api-key;数据面用户 bearer)、
// typed 缺席(mapping_missing)与网关票绑定(§8.1)。真实上游的形状由
// apps 的 immich 契约矩阵/竖切实机钉死,此处不重复。

// sessAuth 构造数据面调用的会话事实(naslo-b7nf):SessionAuth 的主体
// 参与绑定行交叉校验。本包测试的主导绑定主体是 prn-1,缺省取它;绑定
// 到其他主体的会话(或特意构造主体错配)以第二参显式给出。
func sessAuth(sessionID string, principalUID ...string) SessionAuth {
	p := "prn-1"
	if len(principalUID) > 0 {
		p = principalUID[0]
	}
	return SessionAuth{SessionID: sessionID, PrincipalUID: p}
}

type fakeSealer struct {
	mu    sync.Mutex
	seled map[string]map[string][]byte // ref → purpose → plaintext
	// failSeal 是 Seal 失败注入的剩余次数(naslo-c4yr:供给半途失败腿)。
	failSeal int
}

func newFakeSealer() *fakeSealer { return &fakeSealer{seled: make(map[string]map[string][]byte)} }

// setFailSeal 注入接下来 n 次 Seal 失败(0 = 不注入)。
func (f *fakeSealer) setFailSeal(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failSeal = n
}

func (f *fakeSealer) Seal(_ context.Context, ref, purpose string, plaintext []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSeal > 0 {
		f.failSeal--
		return errs.E(errs.CodeDependencyBlocked, "stub: seal refused", "ref", ref)
	}
	if f.seled[ref] == nil {
		f.seled[ref] = make(map[string][]byte)
	}
	f.seled[ref][purpose] = append([]byte(nil), plaintext...)
	return nil
}

func (f *fakeSealer) Open(_ context.Context, ref, purpose string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.seled[ref]
	if !ok {
		return nil, errs.E(errs.CodeNotFound, "seal ref is absent", "ref", ref)
	}
	raw, ok := p[purpose]
	if !ok {
		return nil, errs.E(errs.CodePermissionDenied, "seal purpose mismatch", "ref", ref, "purpose", purpose)
	}
	return append([]byte(nil), raw...), nil
}

// stubUser 是上游 stub 的有状态用户记录(naslo-c4yr:恢复路径需要上游
// 事实——email 唯一约束、口令可校验、部分更新语义——按 v3.2.4 服务端
// 行为钉死:重复 email 400 "Email is not available";admin update 只动
// 提交的字段;login 校验 email+口令)。
type stubUser struct {
	id, email, name, storageLabel, password string
	isAdmin                                 bool
}

// upstreamStub 是按路径分派的 httptest 上游,记录每次命中的凭据形态。
type upstreamStub struct {
	srv              *httptest.Server
	mu               sync.Mutex
	lastAuth         map[string]string // path → Authorization/x-api-key 头原词
	logins           [][2]string       // email, password
	logouts          int
	revokeAlls       int    // DELETE /api/sessions 命中次数(全设备撤销腿)
	userDeletes      int    // /api/admin/users/* 删用户观察(集成腿恒 0)
	failRevokeAll    bool   // 注入全设备撤销失败(UNCERTAIN 腿)
	failAuth         bool   // 注入上游 401(数据面 bearer 与管理面 x-api-key 同拒)
	failShape        bool   // 注入契约形状漂移(timeline 应答非钉定形状体)
	setupInitialized bool   // §6.3 初始化门实测(缺省 true=已初始化常态;false=门回归,drift 腿)
	probeVersion     string // /api/server/version 观测(登记判定的可编排面)
	adminSignups     int    // POST /api/auth/admin-sign-up 命中次数(初始化只跑一次的观察)
	failAdminSignUp  bool   // 注入 admin-sign-up 上游 500(登记编排失败腿)
	failLogin        bool   // 注入 login 上游 500(登记编排中段失败腿)
	failAPIKey       bool   // 注入 api-keys 上游 500(登记编排后段失败腿)
	signupNoInit     bool   // 注入「signup 受了写但门未动」(写后观察拒绝腿)
	// multiInit 是并发双 init 钉测(naslo-6spr4)的夹具开关:置位后 login
	// 对已存在用户接受任何口令。stub 保留首次 signup 铸造的口令,并发双
	// init 各自铸造 bootstrap 口令,后到方的登录会 401、到不了登记写——
	// 开关只让双方都走完全链,把唯一裁决点留给 PutInstance。
	multiInit bool
	// lastLibraryCreate 是 POST /api/libraries 请求体的观测(naslo-6xx.33:
	// 建库 owner 恒取会话映射用户的钉测面)。
	lastLibraryCreate map[string]any
	// librariesJSON 是 GET /api/libraries 的可编排应答(缺省空列表;
	// naslo-sfk96 ownerId 投影钉测面)。
	librariesJSON string
	retiredTokens map[string]bool
	// 有状态用户库(naslo-c4yr):email → 记录;login 签发 token → 用户 id。
	users          map[string]*stubUser
	tokenUsers     map[string]string
	userSeq        int
	failUserUpdate bool      // 注入 PUT /api/admin/users/{id} 上游 500(恢复腿)
	lastUserUpdate [2]string // userID, password(恢复腿口令重置的观测面)
}

func newUpstream(t *testing.T) *upstreamStub {
	t.Helper()
	u := &upstreamStub{lastAuth: make(map[string]string), lastLibraryCreate: make(map[string]any), librariesJSON: "[]", setupInitialized: true, probeVersion: "3.2.4", retiredTokens: make(map[string]bool), users: make(map[string]*stubUser), tokenUsers: make(map[string]string)}
	mux := http.NewServeMux()
	rec := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			u.mu.Lock()
			auth := r.Header.Get("Authorization")
			if k := r.Header.Get("x-api-key"); k != "" {
				auth = "x-api-key:" + k
			}
			u.lastAuth[r.URL.Path] = auth
			failAuth := u.failAuth
			u.mu.Unlock()
			// 上游 401 注入优先于一切路径行为(backend_auth_invalid 腿);
			// 探针面(/api/server/*)不注入——健康/契约探针无凭据。
			if failAuth && !strings.HasPrefix(r.URL.Path, "/api/server/") {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"stub: invalid credentials"}`))
				return
			}
			h(w, r)
		})
	}
	// §6.4 用户开通面(naslo-c4yr 起按 v3.2.4 服务端语义有状态):POST 重复
	// email = 400 "Email is not available"(楔死面的源头);GET = 全量
	// UserAdminResponseDto 数组(恢复探测面);子路径 PUT = 部分更新(只动
	// 提交字段,口令重置原语)。
	rec("/api/admin/users", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"stub: management key required"}`))
			return
		}
		switch r.Method {
		case http.MethodGet:
			u.mu.Lock()
			users := make([]*stubUser, 0, len(u.users))
			for _, su := range u.users {
				users = append(users, su)
			}
			u.mu.Unlock()
			sort.Slice(users, func(i, j int) bool { return users[i].email < users[j].email })
			var b strings.Builder
			b.WriteByte('[')
			for i, su := range users {
				if i > 0 {
					b.WriteByte(',')
				}
				fmt.Fprintf(&b, `{"id":%q,"email":%q,"name":%q,"storageLabel":%q,"isAdmin":%v}`,
					su.id, su.email, su.name, su.storageLabel, su.isAdmin)
			}
			b.WriteByte(']')
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(b.String()))
		case http.MethodPost:
			var in struct{ Email, Password, Name, StorageLabel string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			u.mu.Lock()
			defer u.mu.Unlock()
			if u.users[in.Email] != nil {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"message":"Email is not available","error":"Bad Request","statusCode":400}`))
				return
			}
			u.userSeq++
			su := &stubUser{id: fmt.Sprintf("u-uuid-%d", u.userSeq), email: in.Email, password: in.Password, name: in.Name, storageLabel: in.StorageLabel}
			u.users[in.Email] = su
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(fmt.Sprintf(`{"id":%q,"email":%q,"name":%q,"storageLabel":%q,"isAdmin":false}`, su.id, su.email, su.name, su.storageLabel)))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	// §6.3 版本探针(GET /api/server/version;钉定 ServerVersionResponseDto
	// 形状)。probeVersion 可编排:登记判定(判契线)的注入面。
	rec("/api/server/version", func(w http.ResponseWriter, _ *http.Request) {
		u.mu.Lock()
		v := u.probeVersion
		u.mu.Unlock()
		var major, minor, patch int
		var pre string
		if _, err := fmt.Sscanf(v, "%d.%d.%d-%s", &major, &minor, &patch, &pre); err != nil {
			if _, err := fmt.Sscanf(v, "%d.%d.%d", &major, &minor, &patch); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fmt.Sprintf(`{"major":%d,"minor":%d,"patch":%d,"prerelease":%q}`,
			major, minor, patch, pre)))
	})
	// §6.3 初始化门写入(POST /api/auth/admin-sign-up;201 回 id)。命中
	// 即翻转初始化门(真上游行为:注册管理员后 isInitialized=true),
	// signupNoInit 注入「受了写而门未动」的契约异常腿。
	rec("/api/auth/admin-sign-up", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Email, Password, Name string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		u.mu.Lock()
		fail, noInit := u.failAdminSignUp, u.signupNoInit
		u.adminSignups++
		u.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"stub refused sign-up"}`))
			return
		}
		// 受了写才落用户记录(500 腿不产生上游用户)。
		u.mu.Lock()
		if u.users[in.Email] == nil {
			u.users[in.Email] = &stubUser{id: "u-admin-1", email: in.Email, password: in.Password, name: in.Name, isAdmin: true, storageLabel: "naslo-system"}
		}
		u.mu.Unlock()
		if !noInit {
			u.mu.Lock()
			u.setupInitialized = true
			u.mu.Unlock()
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"u-admin-1","email":"naslo-system@users.invalid","name":"Naslo System","storageLabel":"naslo-system","isAdmin":true}`))
	})
	// §6.3 scoped key 建立(POST /api/api-keys;bearer = 管理员 session,
	// 201 回顶层 secret——固定版本契约:secret 只在本次响应出现)。
	rec("/api/api-keys", func(w http.ResponseWriter, _ *http.Request) {
		u.mu.Lock()
		fail := u.failAPIKey
		u.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"stub refused api key"}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"secret":"mgmt-key-new","name":"naslo"}`))
	})
	// §6.3 初始化门探针(GET /api/server/config,无凭据;钉定 13 字段
	// ServerConfigDto 形状)。setupInitialized=false 注入门回归:实测
	// setup 入口重开 vs closed 登记基线(configuration_drift 注入腿经
	// EstablishSession 真实生产路径)。
	rec("/api/server/config", func(w http.ResponseWriter, _ *http.Request) {
		u.mu.Lock()
		initialized := u.setupInitialized
		u.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"externalDomain":"","isInitialized":` +
			map[bool]string{true: "true", false: "false"}[initialized] +
			`,"isOnboarded":` + map[bool]string{true: "true", false: "false"}[initialized] +
			`,"loginPageMessage":"","maintenanceMode":false,` +
			`"mapDarkStyleUrl":"https://map.immich.app/dark/style.json",` +
			`"mapLightStyleUrl":"https://map.immich.app/light/style.json",` +
			`"minFaces":1,"oauthAccountManagementUrl":"","oauthButtonText":"",` +
			`"publicUsers":true,"trashDays":30,"userDeleteDelay":7}`))
	})
	rec("/api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Email, Password string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		u.mu.Lock()
		u.logins = append(u.logins, [2]string{in.Email, in.Password})
		fail := u.failLogin
		sequence := len(u.logins)
		su := u.users[in.Email]
		u.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"stub refused login"}`))
			return
		}
		if su == nil || (su.password != in.Password && !u.multiInit) {
			// v3.2.4 服务端钉死:凭据不匹配 = 401(恢复收敛的判据面)。
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Incorrect email or password","error":"Unauthorized","statusCode":401}`))
			return
		}
		token := fmt.Sprintf("tok-session-%d", sequence)
		if su.isAdmin {
			token = "tok-admin-1"
		}
		u.mu.Lock()
		u.tokenUsers[token] = su.id
		u.mu.Unlock()
		_, _ = w.Write([]byte(fmt.Sprintf(`{"accessToken":%q,"userId":%q,"isAdmin":%v}`, token, su.id, su.isAdmin)))
	})
	rec("/api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.logouts++
		u.retiredTokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] = true
		u.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"successful":true}`))
	})
	rec("/api/users/me", func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		u.mu.Lock()
		retired := u.retiredTokens[token]
		uid := u.tokenUsers[token]
		u.mu.Unlock()
		if retired || uid == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(fmt.Sprintf(`{"id":%q}`, uid)))
	})
	// 全设备撤销腿(immich.md §6.5"退出所有设备"):DELETE /api/sessions
	// 必须 204(RevokeAllSessions 的钉死契约);failRevokeAll 注入失败。
	rec("/api/sessions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		u.mu.Lock()
		u.revokeAlls++
		fail := u.failRevokeAll
		u.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"stub refused"}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// §6.4 用户管理子路径(naslo-c4yr):PUT /{id} = 部分更新(v3.2.4 服务
	// 端语义:只动提交字段;口令字段即口令重置原语);其余方法保持删用户
	// 观察口(immich.md §6.5:禁止用删除 Immich 用户实现停用/撤用——集成
	// 腿对 DELETE 恒 404,命中即计数失败)。
	mux.HandleFunc("/api/admin/users/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/admin/users/")
		u.mu.Lock()
		var su *stubUser
		for _, cand := range u.users {
			if cand.id == id {
				su = cand
				break
			}
		}
		fail := u.failUserUpdate
		u.mu.Unlock()
		if su == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"User not found","error":"Not Found","statusCode":404}`))
			return
		}
		switch r.Method {
		case http.MethodPut:
			var in struct {
				Password             string
				Name                 string
				StorageLabel         string
				ShouldChangePassword bool
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			u.mu.Lock()
			if in.Password != "" {
				su.password = in.Password
			}
			if in.Name != "" {
				su.name = in.Name
			}
			if in.StorageLabel != "" {
				su.storageLabel = in.StorageLabel
			}
			u.lastUserUpdate = [2]string{su.id, in.Password}
			u.mu.Unlock()
			if fail {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"message":"stub refused user update"}`))
				return
			}
			u.mu.Lock()
			id, email, name, label, admin := su.id, su.email, su.name, su.storageLabel, su.isAdmin
			u.mu.Unlock()
			_, _ = w.Write([]byte(fmt.Sprintf(`{"id":%q,"email":%q,"name":%q,"storageLabel":%q,"isAdmin":%v}`, id, email, name, label, admin)))
		default:
			u.mu.Lock()
			u.userDeletes++
			u.mu.Unlock()
			w.WriteHeader(http.StatusNotFound)
		}
	})
	rec("/api/timeline/buckets", func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		failShape := u.failShape
		u.mu.Unlock()
		if failShape {
			// 契约形状漂移注入:对象冒充数组(非钉定形状,HTTP 200)。
			_, _ = w.Write([]byte(`{"res":"not-an-array"}`))
			return
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok-session-") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`[{"timeBucket":"2026-10-01","count":2}]`))
	})
	// 相册面(§6.9):detail/改/删按 ID 点名,stub 无此相册 → 上游 404
	// 语义(library_unavailable 注入经真实路径)。列表未挂,不打这里。
	mux.HandleFunc("/api/albums/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"not found"}`))
	})
	rec("/api/libraries", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost {
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			u.mu.Lock()
			u.lastLibraryCreate = in
			u.mu.Unlock()
			if in["importPaths"].([]any)[0].(string) != "/naslo/photos/external/f1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"lib-1","name":"Ext","ownerId":"u-uuid-1","importPaths":["/naslo/photos/external/f1"],"assetCount":0}`))
			return
		}
		u.mu.Lock()
		list := u.librariesJSON
		u.mu.Unlock()
		_, _ = w.Write([]byte(list))
	})
	// PUT /api/libraries/{id}(§6.12 改库读回;ownerId 是会话映射的后端
	// 用户 u-uuid-1——投影反查的钉测面,naslo-sfk96)。
	mux.HandleFunc("/api/libraries/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/libraries/")
		_, _ = w.Write([]byte(fmt.Sprintf(`{"id":%q,"name":"Renamed","ownerId":"u-uuid-1","importPaths":[],"assetCount":0}`, id)))
	})
	// §6.8 搜索面(naslo-6xx.38 服务层投影钉测):V3 cursor 翻页应答形状
	// (词形由 integrations/immich search 钉测与实机矩阵钉定,这里只钉
	// 服务面不吞词)。
	rec("/api/search/metadata", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok-session-") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"albums":{"items":[],"total":0},"assets":{"count":1,"total":1,` +
			`"items":[{"id":"a1","type":"IMAGE","originalFileName":"a1.png"}],` +
			`"nextCursor":"eyJvZmZzZXQiOjI1MH0","nextPage":null}}`))
	})
	rec("/api/assets/a1/original", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok-session-") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("original-bytes"))
	})
	u.srv = httptest.NewServer(mux)
	t.Cleanup(u.srv.Close)
	return u
}

func (u *upstreamStub) auth(path string) string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.lastAuth[path]
}

func (u *upstreamStub) revokeAllCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.revokeAlls
}

func (u *upstreamStub) userDeleteCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.userDeletes
}

func (u *upstreamStub) setFailRevokeAll(v bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.failRevokeAll = v
}

func (u *upstreamStub) setFailAuth(v bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.failAuth = v
}

func (u *upstreamStub) setFailShape(v bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.failShape = v
}

// setLibrariesJSON 编排 GET /api/libraries 的应答体(naslo-sfk96)。
func (u *upstreamStub) setLibrariesJSON(raw string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.librariesJSON = raw
}

// setSetupGate 注入 §6.3 初始化门实测值(isInitialized;false = 门回归,
// configuration_drift 腿的判据)。
func (u *upstreamStub) setSetupGate(initialized bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.setupInitialized = initialized
}

// setProbeVersion 注入 /api/server/version 观测值(登记判定的可编排面)。
func (u *upstreamStub) setProbeVersion(v string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.probeVersion = v
}

// setFailAdminSignUp / setFailLogin / setFailAPIKey / setSignupNoInit 是
// 登记编排各步的失败注入面(逐腿 typed 三态钉测)。
func (u *upstreamStub) setFailAdminSignUp(v bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.failAdminSignUp = v
}

func (u *upstreamStub) setFailLogin(v bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.failLogin = v
}

func (u *upstreamStub) setFailAPIKey(v bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.failAPIKey = v
}

func (u *upstreamStub) setSignupNoInit(v bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.signupNoInit = v
}

// setUserUpdateFailure 注入 PUT /api/admin/users/{id} 上游 500(恢复腿的
// 瞬态失败注入面)。
func (u *upstreamStub) setUserUpdateFailure(v bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.failUserUpdate = v
}

// userCount 观测上游用户库大小(半途失败后「上游已有孤儿」的判据)。
func (u *upstreamStub) userCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.users)
}

// lastUpdate 观测恢复腿的口令重置(目标用户 ID 与提交的新口令)。
func (u *upstreamStub) lastUpdate() [2]string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.lastUserUpdate
}

// seedUser 直接落一条上游用户记录(构造「内部 email 已被占用」的态)。
func (u *upstreamStub) seedUser(su stubUser) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.users[su.email] == nil {
		u.users[su.email] = &su
	}
}

// adminSignupCount 观测 admin-sign-up 命中次数(初始化只跑一次;失败腿
// 不留第二次写入)。
func (u *upstreamStub) adminSignupCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.adminSignups
}

func newTestService(t *testing.T) (*Service, *upstreamStub, *fakeSealer) {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	up := newUpstream(t)
	sealer := newFakeSealer()
	// 实例登记态携带的管理 key 引用(sampleInstance "sec-mgmt")在密封面
	// 预置:管理面开封是服务面前提(生产由 identity secret store 闭合)。
	if err := sealer.Seal(context.Background(), "sec-mgmt", PurposeManagement, []byte("mgmt-key")); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(ServiceConfig{
		DB:      db,
		Sealer:  sealer,
		BaseURL: func(context.Context, string) (string, *http.Client, error) { return up.srv.URL, up.srv.Client(), nil },
		Now:     func() time.Time { return time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	st := sampleInstance("app-1")
	if _, err := NewStore(db).PutInstance(context.Background(), st); err != nil {
		t.Fatalf("put instance: %v", err)
	}
	return svc, up, sealer
}

func isCodeT(t *testing.T, err error, code errs.Code) bool {
	t.Helper()
	var e *errs.Error
	return errors.As(err, &e) && e.Code == code
}

// newUnregisteredService 是 newTestService 的未登记变体(实例表为空、密
// 封面为空):登记编排腿(naslo-6xx.14 InitializeInstance)的进场形状。
func newUnregisteredService(t *testing.T) (*Service, *upstreamStub, *fakeSealer) {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	up := newUpstream(t)
	sealer := newFakeSealer()
	// 未登记实例:初始化门钉在 false(真上游的新实例形状;signup 命中
	// 后由 stub 翻转为 true,同真上游行为)。
	up.setSetupGate(false)
	svc, err := NewService(ServiceConfig{
		DB:      db,
		Sealer:  sealer,
		BaseURL: func(context.Context, string) (string, *http.Client, error) { return up.srv.URL, up.srv.Client(), nil },
		Now:     func() time.Time { return time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return svc, up, sealer
}

// 登记编排全链(naslo-6xx.14;§6.3;§6.1 版本契约 → §6.3 门 → signup →
// 写后观察 → 管理员登录 → scoped key → 密封 → PutInstance 写后读回):
// 逐列登记事实、凭据分层(bootstrap/管理 key 各归各 purpose)、重复登记
// ALREADY_EXISTS(jellyfin 语义逐字:initialization runs once),以及登
// 记行被 §6.5 生命周期真实消费(6xx.13 drift 门的判据来自登记腿)。
func TestInitializeInstanceFlow(t *testing.T) {
	svc, up, sealer := newUnregisteredService(t)
	ctx := context.Background()

	st, err := svc.InitializeInstance(ctx, "app-1", "")
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if st.BackendInstanceID != "u-admin-1" || st.BackendVersion != "3.2.4" {
		t.Fatalf("registered identity/version = %q/%q, want u-admin-1/3.2.4", st.BackendInstanceID, st.BackendVersion)
	}
	if st.SupportedContract != immich.SupportedContract {
		t.Fatalf("supported contract = %q, want %q", st.SupportedContract, immich.SupportedContract)
	}
	if st.AllowSetupBaseline != SetupClosed {
		t.Fatalf("initial baseline = %q, want %q (§6.3:初始化完成即 closed)", st.AllowSetupBaseline, SetupClosed)
	}
	if st.ConfigFingerprint != immich.SupportedContract+"/3.2.4/u-admin-1" {
		t.Fatalf("config fingerprint = %q, want the observed contract/version/identity fingerprint", st.ConfigFingerprint)
	}
	// 写后读回(原则 1):登记以持久面读回值为准。
	after, err := svc.store.GetInstance(ctx, "app-1")
	if err != nil || after != st {
		t.Fatalf("registration not persisted verbatim: got %+v err=%v, want %+v", after, err, st)
	}
	// 凭据分层:bootstrap 与管理 key 各归各 purpose,管理 key 是 stub 的
	// 顶层 secret(只在 CreateAPIKey 应答出现)。
	if got := string(sealer.seled[st.BootstrapSecretRef][PurposeBootstrap]); len(got) != 64 || !isHexWord(got) {
		t.Fatalf("bootstrap secret = %q, want 64 hex chars (A-Za-z0-9 文法)", got)
	}
	if got := string(sealer.seled[st.ManagementSecretRef][PurposeManagement]); got != "mgmt-key-new" {
		t.Fatalf("management key = %q, want the api-key secret verbatim", got)
	}
	// 请求面:signup 一次;CreateAPIKey 用管理员 session(bearer);登录
	// 用 bootstrap 口令。
	if up.adminSignupCount() != 1 {
		t.Fatalf("admin sign-ups = %d, want 1", up.adminSignupCount())
	}
	if up.auth("/api/api-keys") != "Bearer tok-admin-1" {
		t.Fatalf("api-key credential drifted: %q (管理员 session bearer)", up.auth("/api/api-keys"))
	}

	// 重复登记:typed ALREADY_EXISTS,不二次初始化(jellyfin 语义逐字)。
	if _, err := svc.InitializeInstance(ctx, "app-1", ""); !isCodeT(t, err, errs.CodeAlreadyExists) {
		t.Fatalf("re-initialize = %v, want typed ALREADY_EXISTS", err)
	}
	if up.adminSignupCount() != 1 {
		t.Fatalf("re-initialize hit admin-sign-up again (%d)", up.adminSignupCount())
	}

	// 登记行被消费(与 6xx.13 的闭环):closed 基线 + 实测门已初始化,
	// EnsureUser/EstablishSession 在真实登记数据上照常工作(门可判、无
	// 假阳性 drift)。
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatalf("ensure user on freshly registered instance: %v", err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatalf("establish session on freshly registered instance: %v", err)
	}
}

// naslo-27se:InitializeInstance 的显式基址参数(Manager 经 Core 窄面把
// Manager 数据目录里的发布端口带进来的调用形)。钉三件事:
//   - 非空 = 形状校验后使用并登记进行(尾斜杠归一),初始化全链真的打
//     在显式基址上(signup 命中它、装配解析器的上游零命中);
//   - 控制面寻址以实例行为准:装配解析器指向的上游关闭后,EnsureUser
//     仍按登记的基址成功(回落解析器会连接拒绝);
//   - 空 = 回落装配解析器(既有行为逐字节不变:行不记基址),形状非法
//     的显式基址 typed SCHEMA_INVALID 且零行副作用。
func TestInitializeInstanceExplicitBaseURL(t *testing.T) {
	ctx := context.Background()
	svc, up, _ := newUnregisteredService(t)
	other := newUpstream(t)
	other.setSetupGate(false)
	st, err := svc.InitializeInstance(ctx, "app-1", other.srv.URL+"/")
	if err != nil {
		t.Fatalf("initialize with explicit base url: %v", err)
	}
	if st.BaseURL != other.srv.URL {
		t.Fatalf("registered base url = %q, want the normalized %q", st.BaseURL, other.srv.URL)
	}
	if other.adminSignupCount() != 1 || up.adminSignupCount() != 0 {
		t.Fatalf("signup landed on other=%d/up=%d, want 1/0 (the explicit base is the one initialized)",
			other.adminSignupCount(), up.adminSignupCount())
	}
	after, err := svc.store.GetInstance(ctx, "app-1")
	if err != nil || after != st {
		t.Fatalf("instance row does not carry the registered base url: %+v err=%v, want %+v", after, err, st)
	}
	// 控制面(实例行优先):装配解析器指着的上游关闭后,EnsureUser 仍按登记
	// 的基址成功——回落解析器只会连接拒绝。
	up.srv.Close()
	if _, err := svc.EnsureUser(ctx, "prn-explicit", "Explicit"); err != nil {
		t.Fatalf("ensure user via the registered base url: %v", err)
	}

	// 空基址 = 既有装配解析器路径:行不记基址。
	svc2, _, _ := newUnregisteredService(t)
	st2, err := svc2.InitializeInstance(ctx, "app-1", "")
	if err != nil {
		t.Fatalf("initialize without explicit base url: %v", err)
	}
	if st2.BaseURL != "" {
		t.Fatalf("empty base url must not be registered, got %q", st2.BaseURL)
	}

	// 形状拒绝(typed SCHEMA_INVALID)且不写实例行。
	svc3, _, _ := newUnregisteredService(t)
	for _, bad := range []string{"127.0.0.1:2283", "ftp://127.0.0.1:2283", "/relative", "http://"} {
		if _, err := svc3.InitializeInstance(ctx, "app-1", bad); !isCodeT(t, err, errs.CodeSchemaInvalid) {
			t.Fatalf("base url %q = %v, want typed SCHEMA_INVALID", bad, err)
		}
	}
	if _, err := svc3.store.GetInstance(ctx, "app-1"); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("refused initialize must leave no instance row: %v", err)
	}
}

// isHexWord 报告 s 是否全为 hex 字母数字(登记口令文法观察)。
func isHexWord(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return s != ""
}

// §6.3 门在登记前先发言(README §4.1:已初始化或外部导入实例不得执行初
// 始化写入):无登记行 + 实测门已初始化 = typed ALREADY_EXISTS,一次写入
// 都不发生。记录存在与门已开是「初始化只跑一次」的两个入口,同码收口。
func TestInitializeInstanceRefusesInitializedBackend(t *testing.T) {
	svc, up, _ := newUnregisteredService(t)
	ctx := context.Background()
	up.setSetupGate(true)

	if _, err := svc.InitializeInstance(ctx, "app-1", ""); !isCodeT(t, err, errs.CodeAlreadyExists) {
		t.Fatalf("initialize over an initialized backend = %v, want typed ALREADY_EXISTS", err)
	}
	if up.adminSignupCount() != 0 {
		t.Fatalf("admin sign-ups = %d, want 0 (门在写入之前)", up.adminSignupCount())
	}
	if _, err := svc.store.GetInstance(ctx, "app-1"); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("instance row after refused init = %v, want typed NOT_FOUND", err)
	}
}

// 登记编排失败腿逐段注入(三态如实;原则 1/4/6):每段 typed 上抛、
// 不写登记行、密封面零残留;中段(管理员已建)失败后重跑在 §6.3 门
// ALREADY_EXISTS 收口——确定性失败不盲重试,恢复是显式受控动作。
func TestInitializeInstanceFailureLegs(t *testing.T) {
	ctx := context.Background()

	t.Run("VersionOutOfContract", func(t *testing.T) {
		svc, up, sealer := newUnregisteredService(t)
		up.setProbeVersion("3.3.0")
		_, err := svc.InitializeInstance(ctx, "app-1", "")
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked || e.Details["photosError"] != photosBackendContractMismatch {
			t.Fatalf("out-of-contract version = %v, want DEPENDENCY_BLOCKED backend_contract_mismatch", err)
		}
		if up.adminSignupCount() != 0 {
			t.Fatalf("admin sign-ups = %d, want 0 (契约外不执行初始化写入)", up.adminSignupCount())
		}
		if len(sealer.seled) != 0 {
			t.Fatalf("seals = %d, want 0", len(sealer.seled))
		}
		if _, err := svc.store.GetInstance(ctx, "app-1"); !isCodeT(t, err, errs.CodeNotFound) {
			t.Fatalf("instance row = %v, want typed NOT_FOUND", err)
		}
	})

	t.Run("AdminSignUpFails", func(t *testing.T) {
		svc, up, sealer := newUnregisteredService(t)
		up.setFailAdminSignUp(true)
		if _, err := svc.InitializeInstance(ctx, "app-1", ""); !isCodeT(t, err, errs.CodeDependencyBlocked) {
			t.Fatalf("failing sign-up = %v, want typed DEPENDENCY_BLOCKED", err)
		}
		if len(sealer.seled) != 0 {
			t.Fatalf("seals = %d, want 0 (上游没受写,凭据不落密封面)", len(sealer.seled))
		}
		if _, err := svc.store.GetInstance(ctx, "app-1"); !isCodeT(t, err, errs.CodeNotFound) {
			t.Fatalf("instance row = %v, want typed NOT_FOUND", err)
		}
	})

	t.Run("AdminLoginFailsThenGateCloses", func(t *testing.T) {
		svc, up, _ := newUnregisteredService(t)
		up.setFailLogin(true)
		if _, err := svc.InitializeInstance(ctx, "app-1", ""); !isCodeT(t, err, errs.CodeDependencyBlocked) {
			t.Fatalf("failing admin login = %v, want typed DEPENDENCY_BLOCKED", err)
		}
		if _, err := svc.store.GetInstance(ctx, "app-1"); !isCodeT(t, err, errs.CodeNotFound) {
			t.Fatalf("instance row = %v, want typed NOT_FOUND (上游已初始化而未登记)", err)
		}
		// 三态收口:上游已受 signup(门已转 true),重跑 = ALREADY_EXISTS,
		// 不盲重试、不产生第二条管理员。
		up.setFailLogin(false)
		if _, err := svc.InitializeInstance(ctx, "app-1", ""); !isCodeT(t, err, errs.CodeAlreadyExists) {
			t.Fatalf("re-init after mid-flow failure = %v, want typed ALREADY_EXISTS (deterministic, not retried)", err)
		}
		if up.adminSignupCount() != 1 {
			t.Fatalf("admin sign-ups = %d, want 1 (重跑不二次写入)", up.adminSignupCount())
		}
	})

	t.Run("APIKeyFails", func(t *testing.T) {
		svc, up, sealer := newUnregisteredService(t)
		up.setFailAPIKey(true)
		if _, err := svc.InitializeInstance(ctx, "app-1", ""); !isCodeT(t, err, errs.CodeDependencyBlocked) {
			t.Fatalf("failing api-key = %v, want typed DEPENDENCY_BLOCKED", err)
		}
		if len(sealer.seled) != 0 {
			t.Fatalf("seals = %d, want 0 (key 未到手,密封面零残留)", len(sealer.seled))
		}
		if _, err := svc.store.GetInstance(ctx, "app-1"); !isCodeT(t, err, errs.CodeNotFound) {
			t.Fatalf("instance row = %v, want typed NOT_FOUND", err)
		}
	})

	t.Run("GateNotObservedAfterSignUp", func(t *testing.T) {
		svc, up, _ := newUnregisteredService(t)
		up.setSignupNoInit(true)
		if _, err := svc.InitializeInstance(ctx, "app-1", ""); !isCodeT(t, err, errs.CodeDependencyBlocked) {
			t.Fatalf("unobserved initialization = %v, want typed DEPENDENCY_BLOCKED (2xx 不是证据,原则 1)", err)
		}
		if _, err := svc.store.GetInstance(ctx, "app-1"); !isCodeT(t, err, errs.CodeNotFound) {
			t.Fatalf("instance row = %v, want typed NOT_FOUND (未观察到完成,不登记)", err)
		}
	})
}

// 请求边界与凭据分层:开通(管理 key)→ 建立会话(密封口令登录)→ 数
// 据面(用户 bearer)→ 撤销(幂等;绑定摘除后数据面 typed 缺席)。
func TestServiceUserAndSessionLifecycle(t *testing.T) {
	svc, up, sealer := newTestService(t)
	ctx := context.Background()

	// 数据面在无绑定时的诚实缺席(typed NOT_FOUND + photosError 词)。
	_, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1"))
	// typed NOT_FOUND;photosError=mapping_missing 是信封属性(消息词是
	// 上面的缺席句子)。
	if !isCodeT(t, err, errs.CodeNotFound) || !strings.Contains(err.Error(), "no bound backend photos session") {
		t.Fatalf("unbound session = %v, want typed NOT_FOUND mapping_missing", err)
	}

	m, err := svc.EnsureUser(ctx, "prn-1", "Principal")
	if err != nil {
		t.Fatalf("ensure user: %v", err)
	}
	if m.BackendUserID != "u-uuid-1" || m.BackendEmail != "naslo-prn-1@users.invalid" || m.PasswordSecretRef == "" {
		t.Fatalf("mapping = %+v", m)
	}
	if !strings.HasPrefix(up.auth("/api/admin/users"), "x-api-key:") {
		t.Fatalf("provisioning credential drifted: %q (管理面恒 x-api-key)", up.auth("/api/admin/users"))
	}
	if _, ok := sealer.seled[m.PasswordSecretRef][PurposeUserPassword]; !ok {
		t.Fatalf("mapping password not sealed under %s", PurposeUserPassword)
	}
	// 幂等:再次开通返回既有映射,不打上游。
	creates := up.auth("/api/admin/users")
	m2, err := svc.EnsureUser(ctx, "prn-1", "Principal")
	if err != nil || m2.BackendUserID != m.BackendUserID {
		t.Fatalf("re-ensure = %+v err=%v", m2, err)
	}
	if up.auth("/api/admin/users") != creates {
		t.Fatal("re-ensure hit upstream again")
	}

	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatalf("establish session: %v", err)
	}
	if len(up.logins) != 1 || up.logins[0] != [2]string{"naslo-prn-1@users.invalid", string(sealer.seled[m.PasswordSecretRef][PurposeUserPassword])} {
		t.Fatalf("login words drifted: %v", up.logins)
	}
	buckets, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1"))
	if err != nil || len(buckets) != 1 || buckets[0].Count != 2 {
		t.Fatalf("timeline = %+v err=%v", buckets, err)
	}
	if up.auth("/api/timeline/buckets") != "Bearer tok-session-1" {
		t.Fatalf("data-plane credential drifted: %q", up.auth("/api/timeline/buckets"))
	}

	// 撤销:登出 + 摘绑定;再撤销幂等;之后数据面诚实缺席。
	if err := svc.RevokeSession(ctx, "naslo-sess-1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if up.logouts != 1 {
		t.Fatalf("logouts = %d", up.logouts)
	}
	if err := svc.RevokeSession(ctx, "naslo-sess-1"); err != nil {
		t.Fatalf("idempotent revoke: %v", err)
	}
	if up.logouts != 1 {
		t.Fatalf("idempotent revoke hit upstream: %d", up.logouts)
	}
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1")); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("post-revoke data plane = %v, want typed NOT_FOUND", err)
	}
}

// §6.3 基线运行时比对门(naslo-6xx.13;baseline.go SetupGateDrift 在
// EstablishSession 的落地):closed 登记基线下实测门重开 = typed
// configuration_drift(观测/登记值进 details);open 恢复窗口预期门未
// 就绪不作此判;探针读不到 = typed 拒绝不继续(fail-closed,原则 5),
// 绝不把门回归折算成 backend_auth_invalid。
func TestEstablishSessionSetupGateDrift(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}

	// 常态:closed 基线 + 实测门已初始化 → 登录照常(门只在偏离时发言)。
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatalf("establish under intact baseline: %v", err)
	}

	// 门回归:实测 isInitialized=false vs closed 登记基线 → drift。
	up.setSetupGate(false)
	err := svc.EstablishSession(ctx, "naslo-sess-drift", "prn-1")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked || e.Details["photosError"] != "configuration_drift" {
		t.Fatalf("regressed gate = %v, want DEPENDENCY_BLOCKED photosError=configuration_drift", err)
	}
	if e.Details["observed"] == "" || e.Details["recorded"] == "" {
		t.Fatalf("drift error lacks observed/recorded evidence: %v", e.Details)
	}
	if _, err := svc.store.GetSessionBinding(ctx, "naslo-sess-drift"); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("binding written under drift = %v, want typed NOT_FOUND (漂移门在登录前)", err)
	}

	// 受控恢复窗口:登记基线 open → 门未就绪是窗口的预期形状,不作 drift
	// 判,登录照常(恢复收尾的读回验证是恢复动词的职责)。
	if _, err := svc.store.SetSetupBaseline(ctx, "app-1", SetupOpen); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-open", "prn-1"); err != nil {
		t.Fatalf("establish under open recovery baseline: %v", err)
	}

	// 探针读不到(上游下线):typed 拒绝不继续,不造 drift 词也不透传。
	up.srv.Close()
	err = svc.EstablishSession(ctx, "naslo-sess-down", "prn-1")
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("unreachable probe = %v, want typed DEPENDENCY_BLOCKED (fail-closed)", err)
	}
	if got := e.Details["photosError"]; got == "configuration_drift" {
		t.Fatal("unreachable probe misreported as configuration drift (读不到证据 ≠ 漂移)")
	}
}

// 管理面:libraries 走管理 key,importPaths 由 folderID 策展派生;会话
// 门在管理面前(无绑定 → typed 缺席)。
func TestServiceLibraryPlane(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()

	if err := svc.EstablishSession(ctx, "naslo-sess-9", "prn-x"); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("establish without mapping = %v, want typed NOT_FOUND", err)
	}
	// 造映射与绑定(经真实生命周期)。
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-9", "prn-1"); err != nil {
		t.Fatal(err)
	}
	lv, err := svc.PhotosCreateLibrary(ctx, sessAuth("naslo-sess-9"), PhotosCreateLibraryInput{
		Name: "Ext", FolderID: "f1",
	})
	if err != nil || lv.ID != "lib-1" || len(lv.ImportPaths) != 1 || lv.ImportPaths[0] != "/naslo/photos/external/f1" {
		t.Fatalf("create library = %+v err=%v", lv, err)
	}
	if !strings.HasPrefix(up.auth("/api/libraries"), "x-api-key:") {
		t.Fatalf("library credential drifted: %q (库管理面走管理 key)", up.auth("/api/libraries"))
	}
}

// 文法门 + owner 会话映射闭合(naslo-6xx.33):folderID 与 compose 声明面
// 同一文法([A-Za-z0-9][A-Za-z0-9_-]*,ValidateFolderID 单一词表)——
// path.Join 的清洗救不了越根 ID(ExternalImportPath 清洗实测见
// integrations/immich 的 folderid_test.go);owner 恒取当前会话映射用户
// (§6.9 稳定映射,server 端解析),客户端无 ownerId 入参。
func TestPhotosCreateLibraryFolderIDGrammar(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-9", "prn-1"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		folderID string
		wantErr  bool
	}{
		{name: "parent escape", folderID: "../x", wantErr: true},
		{name: "bare parent", folderID: "..", wantErr: true},
		{name: "absolute path", folderID: "/etc/immich", wantErr: true},
		{name: "legal name", folderID: "f1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.PhotosCreateLibrary(ctx, sessAuth("naslo-sess-9"), PhotosCreateLibraryInput{
				Name: "Ext", FolderID: tc.folderID,
			})
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("create with folderID %q = %v, want accepted", tc.folderID, err)
				}
				return
			}
			// 钉 field=folderId:SCHEMA_INVALID 必须来自文法门本尊,不是
			// 下游 owner 校验的巧合同码(修复前后者顶替,红在这里)。
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid || e.Details["field"] != "folderId" {
				t.Fatalf("folderID %q = %v, want typed SCHEMA_INVALID field=folderId (compose 同一文法门)", tc.folderID, err)
			}
		})
	}
	// owner 恒取当前会话映射用户(server 端 §6.9 映射;客户端无入参)。
	up.mu.Lock()
	sent := up.lastLibraryCreate["ownerId"]
	up.mu.Unlock()
	if sent != "u-uuid-1" {
		t.Fatalf("library owner sent upstream = %v, want the session-mapped backend user u-uuid-1", sent)
	}
	// 无映射用户:typed 拒绝(§6.9 mapping_missing 词族),不触上游。
	if err := svc.EstablishSession(ctx, "naslo-sess-none", "prn-none"); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("establish without mapping = %v, want typed NOT_FOUND", err)
	}
	if _, err := svc.PhotosCreateLibrary(ctx, sessAuth("naslo-sess-none"), PhotosCreateLibraryInput{
		Name: "Ext", FolderID: "f1",
	}); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("create without a mapped user = %v, want typed NOT_FOUND", err)
	}
}

// 钉 naslo-sfk96(修前红):libraries 面的 ownerId 是 Naslo principal UID,
// 永不是 Immich 用户 UUID——与相册 OwnerID 同一边界词(service_photos.go
// 「Naslo principal UID, never an Immich UUID」)。三处投影(列表/建库
// 读回/改库读回)都经用户映射反查;映射缺席按相册 album_unmapped_members
// 先例折算:typed NOT_FOUND + mapping_missing,库对请求方隐藏,上游 UUID
// 不出 wire。
func TestPhotosLibraryOwnerIsPrincipalNeverImmichUUID(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-lib", "prn-1"); err != nil {
		t.Fatal(err)
	}

	// 列表投影:owner 命中映射(u-uuid-1 ↔ prn-1)→ ownerId 是 principal
	// UID;应答里不出现 UUID v4 词形。
	up.setLibrariesJSON(`[{"id":"lib-1","name":"Ext","ownerId":"u-uuid-1","importPaths":["/naslo/photos/external/f1"],"assetCount":0}]`)
	libs, lerr := svc.PhotosLibraries(ctx, sessAuth("naslo-sess-lib"))
	if lerr != nil {
		t.Fatalf("list libraries: %v", lerr)
	}
	if len(libs) != 1 || libs[0].OwnerID != "prn-1" {
		t.Fatalf("library ownerId = %+v, want the mapped principal prn-1", libs)
	}
	uuidV4 := regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-4[0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)
	for _, l := range libs {
		if uuidV4.MatchString(l.OwnerID) {
			t.Fatalf("library ownerId %q leaked an Immich UUID v4 word form", l.OwnerID)
		}
	}

	// 建库读回:owner 恒为会话映射用户,读回投影必须反查回 principal。
	lv, cerr := svc.PhotosCreateLibrary(ctx, sessAuth("naslo-sess-lib"), PhotosCreateLibraryInput{
		Name: "Ext", FolderID: "f1",
	})
	if cerr != nil {
		t.Fatalf("create library: %v", cerr)
	}
	if lv.OwnerID != "prn-1" {
		t.Fatalf("created library ownerId = %q, want the mapped principal prn-1", lv.OwnerID)
	}

	// 改库读回:同款反查。
	newName := "Renamed"
	uv, uerr := svc.PhotosUpdateLibrary(ctx, sessAuth("naslo-sess-lib"),
		"1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d", &newName, nil)
	if uerr != nil {
		t.Fatalf("update library: %v", uerr)
	}
	if uv.OwnerID != "prn-1" {
		t.Fatalf("updated library ownerId = %q, want the mapped principal prn-1", uv.OwnerID)
	}

	// 映射缺席:owner 不在映射表(上游侧直建的外部账号)→ 按相册先例
	// 折算:typed NOT_FOUND + mapping_missing + library_unmapped_owner,
	// 上游 UUID 不出 wire。
	up.setLibrariesJSON(`[{"id":"lib-2","name":"Foreign","ownerId":"9f8d7c6b-1a2b-4c3d-8e5f-0a1b2c3d4e5f","importPaths":[],"assetCount":0}]`)
	_, ferr := svc.PhotosLibraries(ctx, sessAuth("naslo-sess-lib"))
	if !isCodeT(t, ferr, errs.CodeNotFound) {
		t.Fatalf("list with an unmapped library owner = %v, want typed NOT_FOUND (album_unmapped_members precedent)", ferr)
	}
	var fe *errs.Error
	if !errors.As(ferr, &fe) || fe.Details["photosError"] != "mapping_missing" || fe.Details["reason"] != "library_unmapped_owner" {
		t.Fatalf("unmapped owner error = %+v, want mapping_missing + library_unmapped_owner", ferr)
	}
}

// naslo-c4yr:账号供给半途失败的恢复路径。构造:上游 CreateUserWithKey
// 成功后 Seal 失败(映射行未落)——旧实现重试时 GetUserMapping 缺席 → 以
// 确定 email 再建 → 上游重复 email 确定性 400(v3.2.4 服务端钉死
// "Email is not available"),无产品路径恢复(楔死,需手删后端用户)。
// 修复后的契约:重试按内部 email 探测上游孤儿 → 口令重置(v3.2.4 部分
// 更新语义)→ 重新密封 → 映射收敛;EstablishSession 以新密封口令登录成
// 功是收敛的最终判据(stub 的 login 按上游语义校验口令)。
func TestEnsureUserRecoversAfterProvisioningHalfFailure(t *testing.T) {
	svc, up, sealer := newTestService(t)
	ctx := context.Background()

	// 第一腿:上游建用户成功,本地密封失败(注入)。
	sealer.setFailSeal(1)
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err == nil {
		t.Fatal("seal-failing provisioning reported success")
	}
	// 半途失败的如实状态:上游已有该 email 用户,本地映射缺席。
	if up.userCount() != 1 {
		t.Fatalf("upstream users = %d, want 1 (upstream write happened)", up.userCount())
	}
	if got, err := svc.store.GetUserMapping(ctx, "app-1", "prn-1"); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("mapping after half-failure = %+v err=%v, want typed NOT_FOUND", got, err)
	}

	// 第二腿:重试必须收敛(旧实现在此楔死:确定 email 重复 → 上游 400)。
	m, err := svc.EnsureUser(ctx, "prn-1", "Principal")
	if err != nil {
		t.Fatalf("retry after half-failure = %v, want convergent recovery (naslo-c4yr)", err)
	}
	if m.BackendUserID != "u-uuid-1" || m.BackendEmail != "naslo-prn-1@users.invalid" || m.PasswordSecretRef == "" {
		t.Fatalf("recovered mapping = %+v", m)
	}
	// 恢复 = 复用既有孤儿用户并重置口令(不删、不建第二个用户)。
	if up.userCount() != 1 {
		t.Fatalf("upstream users after recovery = %d, want 1 (reuse, no second user)", up.userCount())
	}
	reset := up.lastUpdate()
	if reset[0] != "u-uuid-1" || reset[1] == "" {
		t.Fatalf("password reset = %v, want a fresh password on the orphan user", reset)
	}
	sealed := string(sealer.seled[m.PasswordSecretRef][PurposeUserPassword])
	if sealed == "" || sealed != reset[1] {
		t.Fatalf("sealed password %q diverges from the upstream reset password %q", sealed, reset[1])
	}
	// 收敛最终判据:以新密封口令登录成功(上游口令校验)。
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatalf("establish session after recovery: %v", err)
	}
	if len(up.logins) != 1 || up.logins[0] != [2]string{m.BackendEmail, sealed} {
		t.Fatalf("login words = %v, want the recovered credentials %q", up.logins, sealed)
	}
	if up.userDeleteCount() != 0 {
		t.Fatalf("user deletes = %d, want 0 (recovery never deletes the backend user)", up.userDeleteCount())
	}

	// 第三腿(幂等):收敛后的再次开通走既有映射短路,不打上游。
	if m2, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil || m2 != m {
		t.Fatalf("post-recovery ensure = %+v err=%v, want the settled mapping", m2, err)
	}
	if got := up.lastUpdate(); got != reset {
		t.Fatalf("settled provisioning reset again: %v", got)
	}
}

// naslo-c4yr 三态语义:半途失败(上游用户已建、映射未落)不是裸失败,
// 是 typed OPERATION_UNCERTAIN + operation_uncertain——上游副作用存在而
// Naslo 侧未建立,重试可收敛;确定性失败(探针面不可达)保持原生 typed
// 码,不误报 UNCERTAIN。
func TestEnsureUserHalfFailureIsOperationUncertain(t *testing.T) {
	svc, _, sealer := newTestService(t)
	ctx := context.Background()

	sealer.setFailSeal(1)
	_, err := svc.EnsureUser(ctx, "prn-1", "Principal")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain || e.Details["photosError"] != photosOperationUncertain {
		t.Fatalf("seal-failing provisioning = %v, want typed OPERATION_UNCERTAIN + operation_uncertain", err)
	}
	if e.Details["principalUid"] != "prn-1" || e.Details["backendEmail"] != backendEmail("prn-1") {
		t.Fatalf("uncertain error lacks evidence details: %v", e.Details)
	}
}

// naslo-c4yr 恢复腿的瞬态失败:口令重置上游 500 → typed 上抛(无盲重
// 试);状态仍是可恢复态(孤儿在、映射缺),再次重试照常收敛。
func TestEnsureUserRecoveryLegFailureStillConverges(t *testing.T) {
	svc, up, sealer := newTestService(t)
	ctx := context.Background()

	// 构造孤儿:第一腿密封失败。
	sealer.setFailSeal(1)
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err == nil {
		t.Fatal("half-failure leg reported success")
	}
	// 恢复腿注入上游 500:typed 失败,映射仍缺。
	up.setUserUpdateFailure(true)
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); !isCodeT(t, err, errs.CodeDependencyBlocked) {
		t.Fatalf("failing recovery leg = %v, want typed DEPENDENCY_BLOCKED (no blind retry)", err)
	}
	if got, err := svc.store.GetUserMapping(ctx, "app-1", "prn-1"); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("mapping after failed recovery = %+v err=%v, want typed NOT_FOUND (still recoverable)", got, err)
	}
	// 上游恢复后重试收敛。
	up.setUserUpdateFailure(false)
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatalf("retry after transient recovery failure = %v, want convergence", err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatalf("establish after convergence: %v", err)
	}
}

// naslo-c4yr 诚实降级:内部 email 被一个 admin 用户占用 = 不是供给孤儿,
// 拒绝接管(admin 口令重置越权),typed 冲突如实上抛;不建映射、不动
// 该用户。
func TestEnsureUserRefusesAdminOccupyingInternalEmail(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()
	up.seedUser(stubUser{id: "u-foreign-admin", email: backendEmail("prn-1"), name: "Foreign", storageLabel: "naslo-x", password: "foreign-pw", isAdmin: true})

	_, err := svc.EnsureUser(ctx, "prn-1", "Principal")
	if !isCodeT(t, err, errs.CodeAlreadyExists) {
		t.Fatalf("admin-occupied internal email = %v, want typed ALREADY_EXISTS (refuse takeover)", err)
	}
	if got := up.lastUpdate(); got[0] != "" {
		t.Fatalf("refused takeover still reset a password: %v", got)
	}
	if up.userCount() != 1 {
		t.Fatalf("upstream users = %d, want 1 (no create, no delete)", up.userCount())
	}
	if got, gerr := svc.store.GetUserMapping(ctx, "app-1", "prn-1"); !isCodeT(t, gerr, errs.CodeNotFound) {
		t.Fatalf("mapping after refusal = %+v err=%v, want typed NOT_FOUND", got, gerr)
	}
}

// naslo-c4yr 供给互斥门:同一 (实例,主体) 的供给在飞行中时,重叠供给
// 是确定的零副作用拒绝(OPERATION_IN_PROGRESS),不是结果不明——口令
// 重置若与并发建号交错,会使密封口令与上游口令脱钩(恢复面自己的楔死)。
func TestUserProvisioningGateRejectsOverlap(t *testing.T) {
	svc, _, _ := newTestService(t)
	release, err := svc.beginUserProvisioning("app-1", "prn-1")
	if err != nil {
		t.Fatalf("first provisioning leg: %v", err)
	}
	if _, err := svc.beginUserProvisioning("app-1", "prn-1"); !isCodeT(t, err, errs.CodeOperationInProgress) {
		t.Fatalf("overlapping provisioning = %v, want typed OPERATION_IN_PROGRESS", err)
	}
	// 不同主体不受影响。
	other, err := svc.beginUserProvisioning("app-1", "prn-2")
	if err != nil {
		t.Fatalf("different principal blocked: %v", err)
	}
	other()
	release()
	after, err := svc.beginUserProvisioning("app-1", "prn-1")
	if err != nil {
		t.Fatalf("provisioning after release: %v", err)
	}
	after()
}

// 构造期 fail-closed(原则 7)。
func TestServiceRequiresDeps(t *testing.T) {
	if _, err := NewService(ServiceConfig{Sealer: newFakeSealer()}); !isCodeT(t, err, errs.CodeInternal) {
		t.Fatalf("deps without db = %v", err)
	}
}

// 撤销使用权全链(README §4.3:150):数据面可用 → RevokeAccess → 绑定摘
// 净(数据面诚实缺席)、重建拒(typed PERMISSION_DENIED)、映射行仍在、
// 后端腿 = 封口令登录 + 撤全部 Immich session(无删用户)、重复幂等。
// 撤销门另在「事实已写、绑定尚存」的可达态钉死(见测试内注释)。
func TestServiceRevokeAccessFullChain(t *testing.T) {
	svc, up, sealer := newTestService(t)
	ctx := context.Background()

	m, err := svc.EnsureUser(ctx, "prn-1", "Principal")
	if err != nil {
		t.Fatal(err)
	}
	// 第二主体承载撤销门的可达态(事实已写、绑定尚存)。
	if _, err := svc.EnsureUser(ctx, "prn-2", "Other"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-2", "prn-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("pre-revoke data plane: %v", err)
	}
	loginsBefore := len(up.logins)

	if err := svc.RevokeAccess(ctx, "app-1", "prn-1"); err != nil {
		t.Fatalf("revoke access: %v", err)
	}

	// 入口门 3(EstablishSession):撤销后不得重新建立。
	if err := svc.EstablishSession(ctx, "naslo-sess-new", "prn-1"); !isCodeT(t, err, errs.CodePermissionDenied) {
		t.Fatalf("re-establish after revoke = %v, want typed PERMISSION_DENIED", err)
	}
	// 绑定摘净:数据面诚实缺席(撤销即断流,同单会话撤销语义)。
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1")); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("post-revoke data plane = %v, want typed NOT_FOUND", err)
	}
	// 映射行仍在(§4.3:150 逐字:不等于删除后端用户)。
	if got, err := svc.store.GetUserMapping(ctx, "app-1", "prn-1"); err != nil || got.BackendUserID != m.BackendUserID {
		t.Fatalf("mapping after revoke = %+v err=%v, want intact", got, err)
	}
	// 后端腿:开封映射口令登录(不是管理 key)+ 撤全部设备 session;无删用户。
	if len(up.logins) != loginsBefore+1 || up.logins[loginsBefore] != [2]string{m.BackendEmail, string(sealer.seled[m.PasswordSecretRef][PurposeUserPassword])} {
		t.Fatalf("backend leg login drifted: %v", up.logins[loginsBefore:])
	}
	if up.revokeAllCount() != 1 {
		t.Fatalf("revokeAlls = %d, want 1 (撤全部设备 session)", up.revokeAllCount())
	}
	if up.userDeleteCount() != 0 {
		t.Fatalf("user deletes = %d, want 0 (不等于删除后端用户)", up.userDeleteCount())
	}
	// 幂等:重复撤销返回 nil,后端腿每次重跑(会话清理腿要能重跑)。
	if err := svc.RevokeAccess(ctx, "app-1", "prn-1"); err != nil {
		t.Fatalf("idempotent revoke: %v", err)
	}
	if up.revokeAllCount() != 2 {
		t.Fatalf("revokeAlls after repeat = %d, want 2", up.revokeAllCount())
	}

	// 数据面撤销门钉测。绑定已摘时数据面走既有「诚实缺席」(上面已钉);
	// 门自身的 typed PERMISSION_DENIED + §9 permission_denied 钉在「事实
	// 已写、绑定尚存」态——strip 未完成/并发重建恰好留下的状态,正是门
	// 存在的意义(§4.3:153 维持隔离)。
	if _, err := svc.store.PutAccessRevocation(ctx, AccessRevocation{
		AppInstanceUID: "app-1",
		PrincipalUID:   "prn-2",
		RevokedAt:      nowStamp(time.Date(2026, 10, 6, 9, 30, 0, 0, time.UTC)),
	}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.sessionContextOf(ctx, sessAuth("naslo-sess-2"))
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodePermissionDenied || e.Details["photosError"] != "permission_denied" {
		t.Fatalf("sessionContextOf under revocation fact = %v, want PERMISSION_DENIED photosError=permission_denied", err)
	}
}

// naslo-b7nf:绑定行主体与会话门解析主体不符 = 绑定行陈旧/DB 手改/未来
// 写入路径出错——数据面 typed PERMISSION_DENIED,绝不按绑定行主体静默
// 服务(jellyfin 数据面同形钉测见其 failclosed_test.go)。
func TestDataPlaneRejectsBindingPrincipalMismatch(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatal(err)
	}
	// 对照腿:同主体照常服务。
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("matching principal refused: %v", err)
	}
	// 绑定行主体(prn-1)≠ 会话门解析主体(prn-2)。
	_, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1", "prn-2"))
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodePermissionDenied || e.Details["photosError"] != "permission_denied" {
		t.Fatalf("principal mismatch = %v, want PERMISSION_DENIED photosError=permission_denied", err)
	}
	// 会话事实缺主体是装配错误,同样拒绝(两字段必填,fail-closed)。
	if _, err := svc.sessionContextOf(ctx, SessionAuth{SessionID: "naslo-sess-1"}); !isCodeT(t, err, errs.CodeInternal) {
		t.Fatalf("principal-less session context = %v, want INTERNAL", err)
	}
}

// 负向钉:单会话退出(RevokeSession)≠ 撤销使用权,不写 v036 事实。
func TestServiceRevokeSessionWritesNoRevocationFact(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.RevokeSession(ctx, "naslo-sess-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.store.GetAccessRevocation(ctx, "app-1", "prn-1"); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("revocation fact after RevokeSession = %v, want typed NOT_FOUND (退出≠撤销使用权)", err)
	}
}

// 用户禁用传播腿(README §4.3:148;immich.md §6.5):同主体绑定全没 +
// 后端撤全部 session;另一主体不动;不写撤销事实(禁用 ≠ 撤销使用权);
// 映射行不动(禁止删 Immich 用户);映射缺席 = 空 nil。
func TestServiceDisablePrincipal(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()

	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EnsureUser(ctx, "prn-2", "Other"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-2", "prn-1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-3", "prn-2"); err != nil {
		t.Fatal(err)
	}

	if err := svc.DisablePrincipal(ctx, "prn-1"); err != nil {
		t.Fatalf("disable: %v", err)
	}

	// 同主体绑定全没。
	for _, sid := range []string{"naslo-sess-1", "naslo-sess-2"} {
		if _, err := svc.store.GetSessionBinding(ctx, sid); !isCodeT(t, err, errs.CodeNotFound) {
			t.Fatalf("binding %s after disable = %v, want typed NOT_FOUND", sid, err)
		}
	}
	// 另一主体不动:绑定与数据面都活着。
	if _, err := svc.store.GetSessionBinding(ctx, "naslo-sess-3"); err != nil {
		t.Fatalf("other principal binding = %v, want intact", err)
	}
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-3", "prn-2")); err != nil {
		t.Fatalf("other principal data plane = %v, want intact", err)
	}
	// 后端腿:撤 prn-1 全部 session;无删用户。
	if up.revokeAllCount() != 1 {
		t.Fatalf("revokeAlls = %d, want 1", up.revokeAllCount())
	}
	if up.userDeleteCount() != 0 {
		t.Fatalf("user deletes = %d, want 0 (禁止删 Immich 用户实现停用)", up.userDeleteCount())
	}
	// 负向钉:禁用 ≠ 撤销使用权,不写 v036 事实。
	if _, err := svc.store.GetAccessRevocation(ctx, "app-1", "prn-1"); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("revocation fact after disable = %v, want typed NOT_FOUND (禁用≠撤销使用权)", err)
	}
	// 映射行不动。
	if got, err := svc.store.GetUserMapping(ctx, "app-1", "prn-1"); err != nil || got.BackendUserID == "" {
		t.Fatalf("mapping after disable = %+v err=%v, want intact", got, err)
	}
	// 映射缺席的主体:空 nil(没有已知可撤)。
	if err := svc.DisablePrincipal(ctx, "prn-absent"); err != nil {
		t.Fatalf("disable unknown principal = %v, want nil", err)
	}
}

// UNCERTAIN 腿(README §4.3:153):后端撤全部 session 失败 → typed
// OPERATION_UNCERTAIN;naslo 侧隔离不回滚(绑定已摘、事实仍在、入口仍拒)。
func TestServiceRevokeAccessUncertainBackend(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()

	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatal(err)
	}

	up.setFailRevokeAll(true)
	if err := svc.RevokeAccess(ctx, "app-1", "prn-1"); !isCodeT(t, err, errs.CodeOperationUncertain) {
		t.Fatalf("revoke with failing backend = %v, want typed OPERATION_UNCERTAIN", err)
	}
	// 隔离不回滚:绑定已摘(数据面诚实缺席)。
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1")); !isCodeT(t, err, errs.CodeNotFound) {
		t.Fatalf("data plane after uncertain revoke = %v, want typed NOT_FOUND (隔离不回滚)", err)
	}
	// 事实仍在。
	if _, err := svc.store.GetAccessRevocation(ctx, "app-1", "prn-1"); err != nil {
		t.Fatalf("revocation fact after uncertain revoke = %v, want present", err)
	}
	// 入口仍拒:重建被撤销门挡下。
	if err := svc.EstablishSession(ctx, "naslo-sess-2", "prn-1"); !isCodeT(t, err, errs.CodePermissionDenied) {
		t.Fatalf("re-establish after uncertain revoke = %v, want typed PERMISSION_DENIED (入口仍拒)", err)
	}
}

func TestReestablishSessionEvictsOldTokenAndRecoversAfterUpstream401(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatalf("first establish: %v", err)
	}
	first, err := svc.store.GetSessionBinding(ctx, "naslo-sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("first data-plane request: %v", err)
	}
	up.setFailAuth(true)
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1")); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("data plane with invalidated upstream token = %v, want typed DEPENDENCY_BLOCKED", err)
	} else {
		var typed *errs.Error
		if !errors.As(err, &typed) || typed.Details["photosError"] != "backend_auth_invalid" {
			t.Fatalf("invalid token error = %v, want backend_auth_invalid", err)
		}
	}
	if len(up.logins) != 1 {
		t.Fatalf("401 caused an implicit re-authentication: login count=%d, want 1", len(up.logins))
	}

	// 重新建立由调用方显式触发;成功绑定后旧 ref 的明文缓存立即摘除。
	up.setFailAuth(false)
	if err := svc.EstablishSession(ctx, "naslo-sess-1", "prn-1"); err != nil {
		t.Fatalf("explicit re-establish: %v", err)
	}
	second, err := svc.store.GetSessionBinding(ctx, "naslo-sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if second.BackendSessionRef == first.BackendSessionRef {
		t.Fatal("re-establish retained the previous backend session ref")
	}
	svc.tokMu.Lock()
	_, oldCached := svc.tokens[first.BackendSessionRef]
	svc.tokMu.Unlock()
	if oldCached {
		t.Fatal("previous backend session ref remained in the process token cache")
	}
	if len(up.logins) != 2 {
		t.Fatalf("explicit re-establish login count=%d, want 2", len(up.logins))
	}
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("data plane after explicit re-establish: %v", err)
	}
}

func TestUserTokenCacheIsBoundedAndReopensEvictedRef(t *testing.T) {
	svc, _, sealer := newTestService(t)
	ctx := context.Background()
	refs := make([]string, maxCachedUserTokens+1)
	for i := range refs {
		refs[i] = fmt.Sprintf("cache-ref-%03d", i)
		token := fmt.Sprintf("token-%03d", i)
		if err := sealer.Seal(ctx, refs[i], PurposeUserSession, []byte(token)); err != nil {
			t.Fatal(err)
		}
		if got, err := svc.userToken(ctx, refs[i]); err != nil || got != token {
			t.Fatalf("cache %s = %q, %v", refs[i], got, err)
		}
	}
	svc.tokMu.Lock()
	count := len(svc.tokens)
	_, oldestCached := svc.tokens[refs[0]]
	svc.tokMu.Unlock()
	if count != maxCachedUserTokens || oldestCached {
		t.Fatalf("cache after overflow: entries=%d oldest present=%v, want %d and false", count, oldestCached, maxCachedUserTokens)
	}
	if got, err := svc.userToken(ctx, refs[0]); err != nil || got != "token-000" {
		t.Fatalf("open evicted ref through Sealer: token=%q err=%v", got, err)
	}
	svc.tokMu.Lock()
	count = len(svc.tokens)
	_, reopenedCached := svc.tokens[refs[0]]
	_, nextOldestCached := svc.tokens[refs[1]]
	svc.tokMu.Unlock()
	if count != maxCachedUserTokens || !reopenedCached || nextOldestCached {
		t.Fatalf("cache after reopen: entries=%d reopened=%v next-oldest=%v, want %d/true/false", count, reopenedCached, nextOldestCached, maxCachedUserTokens)
	}
}

// naslo-6xx.30:thumbhash 是上游的缩略图版本词(官方客户端以 c=<thumbhash>
// 作缩略 URL 缓存键;实机 v3.2.4 钉死:详情/搜索面 AssetResponseDto 与时间
// 线桶面 TimeBucketAssetResponseDto 均携带该词)。详情/搜索投影逐字透传,
// 不折算;空串 = 上游 null/缺席的诚实词形。
func TestProjectAssetCarriesThumbhash(t *testing.T) {
	got := projectAsset(immich.AssetRecord{ID: "a1", Type: "IMAGE", Thumbhash: "QUJD"}, nil)
	if got.Thumbhash != "QUJD" {
		t.Fatalf("projectAsset thumbhash = %q, want QUJD (verbatim cache-key word)", got.Thumbhash)
	}
	empty := projectAsset(immich.AssetRecord{ID: "a2", Type: "IMAGE"}, nil)
	if empty.Thumbhash != "" {
		t.Fatalf("projectAsset absent thumbhash = %q, want empty string", empty.Thumbhash)
	}
}

// naslo-6xx.38:PhotosSearch 的续页投影——上游 assets.nextCursor 逐字入
// 产品应答(结构化面翻页词的透传与到底词形由 integrations/immich 的
// search 钉测钉定;这里钉服务投影面不吞词,assets 照详情同款投影)。
func TestPhotosSearchProjectsNextCursor(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-9", "prn-1"); err != nil {
		t.Fatal(err)
	}
	res, err := svc.PhotosSearch(ctx, sessAuth("naslo-sess-9"), immich.SearchInput{Type: "IMAGE"})
	if err != nil {
		t.Fatalf("photos search: %v", err)
	}
	if res.NextCursor != "eyJvZmZzZXQiOjI1MH0" {
		t.Fatalf("NextCursor = %q, want upstream word verbatim", res.NextCursor)
	}
	if len(res.Assets) != 1 || res.Assets[0].ID != "a1" || res.Assets[0].OriginalFileName != "a1.png" {
		t.Fatalf("assets projection = %+v", res.Assets)
	}
}

// 钉 naslo-nszl:后端显示名按 rune 截断——多字节 UTF-8 显示名截到 32
// rune 后仍是合法 UTF-8(修前按字节切片会产生非法序列)。
func TestBackendDisplayNameRuneTruncation(t *testing.T) {
	long := strings.Repeat("照片", 40) // 80 rune,全部多字节
	got := backendDisplayName(long, "usr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8")
	if !utf8.ValidString(got) {
		t.Fatalf("backend display name is not valid UTF-8: %q", got)
	}
	wantPrefix := strings.Repeat("照片", 16)
	if !strings.HasPrefix(got, wantPrefix+"-") {
		t.Fatalf("backend display name = %q, want prefix of 32 runes then a dash", got)
	}
	if got := backendDisplayName("kong", "usr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h"); !strings.HasPrefix(got, "kong-") {
		t.Fatalf("short display name mangled: %q", got)
	}
}
