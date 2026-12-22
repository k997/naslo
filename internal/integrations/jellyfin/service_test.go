package jellyfin

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	curated "naslo/integrations/jellyfin"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func jsonUnmarshalBody(r *http.Request, v any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, MaxRequestBytes))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func errs_CodeAlreadyExists() errs.Code { return errs.CodeAlreadyExists }

func errs_CodeNotFound() errs.Code { return errs.CodeNotFound }

// sealerFake 是密封面的内存替身(纪律:白盒测试合法跨包;生产装配用
// identity secret store 闭合)。
type sealerFake struct {
	lock   sync.Mutex
	sealed map[string][]byte
	fail   bool
}

func newSealerFake() *sealerFake { return &sealerFake{sealed: map[string][]byte{}} }

func (s *sealerFake) Seal(_ context.Context, ref, purpose string, pt []byte) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.fail {
		return fmt.Errorf("sealer down")
	}
	s.sealed[ref+"|"+purpose] = append([]byte(nil), pt...)
	return nil
}

func (s *sealerFake) Open(_ context.Context, ref, purpose string) ([]byte, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if v, ok := s.sealed[ref+"|"+purpose]; ok {
		return v, nil
	}
	return nil, errs.E(errs.CodeNotFound, "secret reference is absent", "ref", ref)
}

// fakeUpstream 是一个按路径应答的最小 Jellyfin(形状 = 实测钉死;只覆
// 盖编排腿涉及的端点)。
type fakeUpstream struct {
	t              *testing.T
	srv            *httptest.Server
	startupDone    atomic.Bool
	probeVersion   string // /System/Info/Public 的可编排版本(空 = 12.1.0)
	users          map[string]map[string]any
	keys           []string
	qcEnabled      bool
	qcAuthorized   map[string]string // code → userId
	libraries      []map[string]any
	itemsParentID  atomic.Value
	authOK         map[string]string // username → password
	tokenSeq       atomic.Int64
	tokens         map[string]string // token → username
	tokenDevices   map[string]string // token → user/device authorization key
	rejectedTokens map[string]bool   // 可编排的上游 token 撤销,仅用于数据面 401 观察
	// lastShowsUserID 是最近一次 /Shows/NextUp 调用的 userId query
	// (naslo-6xx.35 编排腿观察面)。
	lastShowsUserID         string
	collections             map[string][]string
	collectionNames         map[string]string
	collectionReads         map[string]int
	collectionVisibilityLag int
	collectionSeq           atomic.Int64
	// naslo-ykch 供给收敛腿的编排面:onUserCreate 在 POST /Users/New 存储
	// 前同步触发(并发交错钉点:第一个供给在此停住,第二个照常跑);
	// onUserCreated 在存储后触发(半途失败注入点:建号已落、映射未写);
	// policyWriteFail 让策略写 500(策略腿半途失败);passwordResets 记录
	// 口令重置写入(收敛接管必须轮换口令);userCreates 计建号次数(收敛
	// = 不再建第二个同名用户)。
	onUserCreate    func()
	onUserCreated   func()
	policyWriteFail bool
	passwordResets  map[string]string
	userCreates     atomic.Int64
	// startupWrites 计 /Startup/* 全部命中(naslo-l52m connect-existing
	// 的零初始化写入观察面:connect 动词一次都不许碰启动写入端点)。
	startupWrites atomic.Int64
	// multiInit 是并发双 init 钉测(naslo-6spr4)的夹具开关:置位后
	// /Startup/User 观测过的每个 bootstrap 口令都记入 initPasswords,
	// AuthenticateByName 接受其中任何一个。真上游保留最后一次启动写入,
	// 先写方的认证会 401、到不了登记写——开关只让双方都走完全链,把
	// 唯一裁决点留给 PutInstance;口令形状仍受 initPasswords 限定。
	multiInit     bool
	initPasswords map[string]map[string]bool
}

func newFakeUpstream(t *testing.T) *fakeUpstream {
	f := &fakeUpstream{
		t:               t,
		users:           map[string]map[string]any{},
		qcAuthorized:    map[string]string{},
		authOK:          map[string]string{},
		tokens:          map[string]string{},
		tokenDevices:    map[string]string{},
		rejectedTokens:  map[string]bool{},
		collections:     map[string][]string{},
		collectionNames: map[string]string{},
		collectionReads: map[string]int{},
		passwordResets:  map[string]string{},
		initPasswords:   map[string]map[string]bool{},
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeUpstream) writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	b, _ := jsonMarshal(v)
	_, _ = w.Write(b)
}

func (f *fakeUpstream) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/Startup/") {
		// connect-existing 的零初始化写入观察面(任何启动端点命中即计数,
		// GET 与 POST 都算)。
		f.startupWrites.Add(1)
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("authorization header required (实测:缺失即上游异常)"))
		return
	}
	for token := range f.rejectedTokens {
		if strings.Contains(r.Header.Get("Authorization"), `Token="`+token+`"`) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	switch {
	case r.URL.Path == "/System/Info/Public":
		version := f.probeVersion
		if version == "" {
			version = "12.1.0"
		}
		f.writeJSON(w, map[string]any{"Version": version, "Id": "srv-1", "ServerName": "fake",
			"StartupWizardCompleted": f.startupDone.Load()})
	case r.URL.Path == "/Startup/User" && r.Method == http.MethodGet:
		name := "MyJellyfinUser"
		if u, ok := f.users["__startup"]; ok {
			name = u["Name"].(string)
		}
		f.writeJSON(w, map[string]any{"Name": name})
	case r.URL.Path == "/Startup/User" && r.Method == http.MethodPost:
		var body struct {
			Name     string `json:"Name"`
			Password string `json:"Password"`
		}
		_ = jsonUnmarshalBody(r, &body)
		f.users["__startup"] = map[string]any{"Name": body.Name}
		f.authOK[body.Name] = body.Password // 记录真实写入的口令(回读验证用)
		if f.multiInit {                    // 并发双 init 钉测夹具:观测过的口令全记
			if f.initPasswords[body.Name] == nil {
				f.initPasswords[body.Name] = map[string]bool{}
			}
			f.initPasswords[body.Name][body.Password] = true
		}
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(r.URL.Path, "/Startup/"):
		w.WriteHeader(http.StatusNoContent)
		f.startupDone.Store(true)
	case r.URL.Path == "/Users/AuthenticateByName" && r.Method == http.MethodPost:
		var body struct{ Username, Pw string }
		_ = jsonUnmarshalBody(r, &body)
		if pw, ok := f.authOK[body.Username]; (!ok || pw != body.Pw) && !f.multiInitAuth(body.Username, body.Pw) {
			f.t.Logf("auth reject: user=%q sent=%q recorded=%v", body.Username, body.Pw, pw)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		tok := fmt.Sprintf("tok-%d", f.tokenSeq.Add(1))
		f.tokens[tok] = body.Username
		f.writeJSON(w, map[string]any{
			"User":        map[string]any{"Id": "u-admin", "Name": body.Username},
			"AccessToken": tok, "ServerId": "srv-1"})
	case r.URL.Path == "/Auth/Keys":
		if r.Method == http.MethodPost {
			f.keys = append(f.keys, fmt.Sprintf("key-%d", len(f.keys)+1))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		items := []map[string]any{}
		for _, k := range f.keys {
			items = append(items, map[string]any{"AppName": clientName, "AccessToken": k})
		}
		f.writeJSON(w, map[string]any{"Items": items})
	case r.URL.Path == "/Users" && r.Method == http.MethodGet:
		// 实钉形状(naslo-ykch,真容器 12.1.0 2026-10-20):GET /Users 直接
		// 回裸用户行数组,不是 {"Items":[...]} 包装(此前 fake 按包装形状
		// 写,与真机相反)。
		out := []map[string]any{}
		for id, u := range f.users {
			if id == "__startup" {
				continue
			}
			out = append(out, map[string]any{"Id": id, "Name": u["Name"], "Policy": u["Policy"]})
		}
		f.writeJSON(w, out)
	case strings.HasPrefix(r.URL.Path, "/Users/") && r.Method == http.MethodGet && r.URL.Path != "/Users/Me":
		id := strings.TrimPrefix(r.URL.Path, "/Users/")
		if u, ok := f.users[id]; ok {
			f.writeJSON(w, map[string]any{"Id": id, "Name": u["Name"], "Policy": u["Policy"]})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case r.URL.Path == "/Users/New" && r.Method == http.MethodPost:
		var body struct{ Name, Password string }
		_ = jsonUnmarshalBody(r, &body)
		if hook := f.onUserCreate; hook != nil {
			hook()
		}
		id := fmt.Sprintf("u-%d", len(f.users)+1)
		f.users[id] = map[string]any{"Name": body.Name, "Policy": defaultPolicy()}
		f.userCreates.Add(1)
		if hook := f.onUserCreated; hook != nil {
			hook()
		}
		f.writeJSON(w, map[string]any{"Id": id, "Name": body.Name, "Policy": f.users[id]["Policy"]})
	case strings.HasSuffix(r.URL.Path, "/Password") && r.Method == http.MethodPost:
		// 实钉形状(naslo-ykch):POST /Users/{id}/Password {Id,NewPw,
		// ResetPassword:false} → 204,旧口令即死、新口令即活(真容器
		// 12.1.0 2026-10-20)。fake 记录写入值供收敛断言。
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/Users/"), "/Password")
		var body struct{ NewPw string }
		_ = jsonUnmarshalBody(r, &body)
		f.passwordResets[id] = body.NewPw
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(r.URL.Path, "/Policy") && r.Method == http.MethodPost:
		if f.policyWriteFail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var policy map[string]any
		_ = jsonUnmarshalBody(r, &policy)
		if policy["AuthenticationProviderId"] == nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":{"AuthenticationProviderId":["required"]}}`))
			return
		}
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/Users/"), "/Policy")
		f.users[id]["Policy"] = policy
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/QuickConnect/Enabled":
		_, _ = w.Write([]byte(fmt.Sprintf("%v", f.qcEnabled)))
	case r.URL.Path == "/QuickConnect/Initiate" && r.Method == http.MethodPost:
		if r.URL.Query().Get("DeviceId") == "" && !strings.Contains(r.Header.Get("Authorization"), "DeviceId") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.writeJSON(w, map[string]any{"Code": "424242", "Secret": "sec-1", "Authenticated": false})
	case r.URL.Path == "/QuickConnect/Authorize":
		f.qcAuthorized[r.URL.Query().Get("code")] = r.URL.Query().Get("userId")
		_, _ = w.Write([]byte("true"))
	case r.URL.Path == "/Users/AuthenticateWithQuickConnect":
		var body struct{ Secret string }
		_ = jsonUnmarshalBody(r, &body)
		_ = body
		uid := f.qcAuthorized["424242"]
		if uid == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		name := f.users[uid]["Name"].(string)
		device := uid + "/" + strings.SplitN(strings.SplitN(r.Header.Get("Authorization"), `DeviceId="`, 2)[1], `"`, 2)[0]
		for token, key := range f.tokenDevices {
			if key == device {
				f.rejectedTokens[token] = true
			}
		}
		tok := fmt.Sprintf("tok-%d", f.tokenSeq.Add(1))
		f.tokens[tok] = name
		f.tokenDevices[tok] = device
		f.writeJSON(w, map[string]any{
			"User": map[string]any{"Id": uid, "Name": name}, "AccessToken": tok, "ServerId": "srv-1"})
	case r.URL.Path == "/Sessions/Logout" && r.Method == http.MethodPost:
		for token := range f.tokens {
			if strings.Contains(r.Header.Get("Authorization"), `Token="`+token+`"`) {
				f.rejectedTokens[token] = true
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/Users/Me":
		for token, name := range f.tokens {
			if strings.Contains(r.Header.Get("Authorization"), `Token="`+token+`"`) {
				for uid, user := range f.users {
					if user["Name"] == name {
						f.writeJSON(w, map[string]any{"Id": uid})
						return
					}
				}
			}
		}
		w.WriteHeader(http.StatusUnauthorized)
	case r.URL.Path == "/UserViews":
		views := []map[string]any{}
		for _, lib := range f.libraries {
			views = append(views, map[string]any{"Id": lib["ItemId"], "Name": lib["Name"], "Type": "CollectionFolder", "IsFolder": true})
		}
		f.writeJSON(w, map[string]any{"Items": views, "TotalRecordCount": len(views)})
	case r.URL.Path == "/Items/Latest":
		f.writeJSON(w, []map[string]any{})
	case r.URL.Path == "/UserItems/Resume":
		f.writeJSON(w, map[string]any{"Items": []map[string]any{}, "TotalRecordCount": 0})
	case r.URL.Path == "/Shows/NextUp":
		// Shows 族(naslo-6xx.35):记录调用方身份(service 编排腿断言
		// 走的是映射用户),应答 BaseItemDtoQueryResult 形状样本。
		f.lastShowsUserID = r.URL.Query().Get("userId")
		f.writeJSON(w, map[string]any{
			"Items": []map[string]any{{
				"Id": "ep-2", "Name": "The Next One", "Type": "Episode",
				"SeriesId": "ser-1", "SeriesName": "Battlestar", "IndexNumber": 2,
				"IsFolder": false,
				"UserData": map[string]any{"Played": false, "UnplayedItemCount": 7},
			}},
			"TotalRecordCount": 1,
		})
	case r.URL.Path == "/Items/it-1/Similar":
		f.writeJSON(w, map[string]any{
			"Items": []map[string]any{{
				"Id": "ep-2", "Name": "The Next One", "Type": "Episode", "IsFolder": false,
			}},
			"TotalRecordCount": 1,
		})
	case r.URL.Path == "/Collections" && r.Method == http.MethodPost:
		id := fmt.Sprintf("coll-%d", f.collectionSeq.Add(1))
		ids := r.URL.Query()["Ids"]
		members := []string{}
		if len(ids) > 0 && ids[0] != "" {
			members = strings.Split(ids[0], ",")
		}
		f.collections[id] = members
		f.collectionNames[id] = r.URL.Query().Get("Name")
		f.writeJSON(w, map[string]any{"Id": id})
	case strings.HasPrefix(r.URL.Path, "/Items/") && r.Method == http.MethodDelete:
		// 控制面通用条目删除 = collection 删除动词(playlist.go 实测钉死:
		// DELETE /Items/{id} → 204;合集条目从两表同时摘除,读回 404)。
		id := strings.TrimPrefix(r.URL.Path, "/Items/")
		if _, ok := f.collections[id]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(f.collections, id)
		delete(f.collectionNames, id)
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(r.URL.Path, "/Collections/") && strings.HasSuffix(r.URL.Path, "/Items"):
		// 控制面合集条目增删(POST/DELETE /Collections/{id}/Items?Ids= →
		// 204;playlist.go mutateCollectionItems 的实测形状)。
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/Collections/"), "/Items")
		members, ok := f.collections[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		ids := r.URL.Query()["Ids"]
		var delta []string
		if len(ids) > 0 && ids[0] != "" {
			delta = strings.Split(ids[0], ",")
		}
		switch r.Method {
		case http.MethodPost:
			f.collections[id] = append(members, delta...)
		case http.MethodDelete:
			removed := make(map[string]bool, len(delta))
			for _, d := range delta {
				removed[d] = true
			}
			kept := members[:0]
			for _, m := range members {
				if !removed[m] {
					kept = append(kept, m)
				}
			}
			f.collections[id] = kept
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(r.URL.Path, "/Items/") && r.Method == http.MethodGet:
		id := strings.TrimPrefix(r.URL.Path, "/Items/")
		if name, ok := f.collectionNames[id]; ok {
			f.writeJSON(w, map[string]any{"Id": id, "Name": name, "Type": "BoxSet", "IsFolder": true})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case r.URL.Path == "/Shows/ser-1/Seasons":
		f.writeJSON(w, map[string]any{
			"Items": []map[string]any{{
				"Id": "sea-2", "Name": "Season 2", "Type": "Season", "IsFolder": true,
				"ChildCount": 12,
				"UserData":   map[string]any{"UnplayedItemCount": 7},
			}},
			"TotalRecordCount": 1,
		})
	case r.URL.Path == "/Shows/ser-1/Episodes":
		f.writeJSON(w, map[string]any{
			"Items": []map[string]any{{
				"Id": "ep-2", "Name": "The Next One", "Type": "Episode",
				"SeriesId": "ser-1", "IndexNumber": 2, "IsFolder": false,
			}},
			"TotalRecordCount": 1,
		})
	case r.URL.Path == "/Items" && r.Method == http.MethodGet:
		parentID := r.URL.Query().Get("ParentId")
		f.itemsParentID.Store(parentID)
		members, ok := f.collections[parentID]
		if !ok {
			f.writeJSON(w, map[string]any{"Items": []map[string]any{}, "TotalRecordCount": 0})
			return
		}
		f.collectionReads[parentID]++
		visible := f.collectionReads[parentID] > f.collectionVisibilityLag
		items := []map[string]any{}
		if visible {
			for _, id := range members {
				items = append(items, map[string]any{"Id": id, "Name": id, "Type": "Movie", "IsFolder": false})
			}
		}
		f.writeJSON(w, map[string]any{"Items": items, "TotalRecordCount": len(items)})
	case r.URL.Path == "/Library/VirtualFolders" && r.Method == http.MethodDelete:
		name := r.URL.Query().Get("name")
		kept := f.libraries[:0]
		for _, lib := range f.libraries {
			if lib["Name"] != name {
				kept = append(kept, lib)
			}
		}
		f.libraries = kept
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/Library/VirtualFolders" && r.Method == http.MethodPost:
		q := r.URL.Query()
		f.libraries = append(f.libraries, map[string]any{
			"Name": q.Get("name"), "Locations": q["paths"], "CollectionType": q.Get("collectionType"),
			"ItemId": fmt.Sprintf("vf-%d", len(f.libraries)+1), "RefreshStatus": "Idle"})
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/Library/VirtualFolders" && r.Method == http.MethodGet:
		f.writeJSON(w, f.libraries)
	case r.URL.Path == "/Library/Refresh" && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/ScheduledTasks":
		f.writeJSON(w, []map[string]any{{"Name": "Scan Media Library", "State": "Idle"}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func defaultPolicy() map[string]any {
	return map[string]any{
		"IsAdministrator": false, "EnableAllFolders": true,
		"AuthenticationProviderId": "Default", "PasswordResetProviderId": "Default",
	}
}

// startupWriteCount 观测 /Startup/* 命中次数(naslo-l52m:connect 动词
// 的零初始化写入判据)。
func (f *fakeUpstream) startupWriteCount() int { return int(f.startupWrites.Load()) }

// multiInitAuth 在并发双 init 夹具(multiInit)下接受 /Startup/User 观测
// 过的任何口令(调用方在 serve 的互斥区内;字段注释见 fakeUpstream)。
func (f *fakeUpstream) multiInitAuth(name, pw string) bool {
	return f.multiInit && f.initPasswords[name][pw]
}

// seedAdmin 在上游预置一个管理员账户(connect-existing 的调用方凭据:
// 用户已运行实例上真实存在的管理员,不是 naslo 铸造的)。
func (f *fakeUpstream) seedAdmin(username, password string) {
	f.users["u-admin"] = map[string]any{"Name": username,
		"Policy": map[string]any{"IsAdministrator": true,
			"AuthenticationProviderId": "Default", "PasswordResetProviderId": "Default"}}
	f.authOK[username] = password
}

// newServiceFixture 造服务:真控制库(v025 迁移链)+ 内存密封面 + fake
// 上游。
type serviceFixture struct {
	t      *testing.T
	svc    *Service
	up     *fakeUpstream
	sealer *sealerFake
	store  *Store
	db     *sqlite.DB
	appUID string
}

func newServiceFixture(t *testing.T) *serviceFixture {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &serviceFixture{t: t, up: newFakeUpstream(t), sealer: newSealerFake(), appUID: "app-1", db: db}
	f.store = NewStore(db)
	svc, err := NewService(ServiceConfig{
		DB:       db,
		Sealer:   f.sealer,
		Identity: clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev-1", Version: "0.1.0"},
		BaseURL: func(ctx context.Context, appInstanceUID string) (string, *http.Client, error) {
			if appInstanceUID != f.appUID {
				return "", nil, fmt.Errorf("unknown instance %s", appInstanceUID)
			}
			return f.up.srv.URL, f.up.srv.Client(), nil
		},
		Now: func() time.Time { return testEpoch() },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	f.svc = svc
	return f
}

func testEpoch() time.Time { return time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC) }

// sessAuth 构造数据面调用的会话事实(naslo-b7nf):SessionAuth 的主体
// 参与绑定行交叉校验。本包测试的主导绑定主体是 principal-1,缺省取它;
// 绑定到其他主体的会话(或特意构造主体错配)以第二参显式给出。
func sessAuth(sessionID string, principalUID ...string) SessionAuth {
	p := "principal-1"
	if len(principalUID) > 0 {
		p = principalUID[0]
	}
	return SessionAuth{SessionID: sessionID, PrincipalUID: p}
}

// 初始化腿(§5.2):未初始化实例 → 全流程 → 状态登记 + 管理 key 密封
// 可开;已初始化实例二次初始化 typed 拒绝。
func TestInitializeInstanceFlow(t *testing.T) {
	fx := newServiceFixture(t)
	st, err := fx.svc.InitializeInstance(context.Background(), fx.appUID, "")
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if st.BackendInstanceID != "srv-1" || st.BackendVersion != "12.1.0" || st.SupportedContract != SupportedContract {
		t.Fatalf("instance state = %+v", st)
	}
	key, err := fx.sealer.Open(context.Background(), st.ManagementSecretRef, PurposeManagement)
	if err != nil || !strings.HasPrefix(string(key), "key-") {
		t.Fatalf("management key not sealed/openable: %q %v", key, err)
	}
	if _, err := fx.sealer.Open(context.Background(), st.BootstrapSecretRef, PurposeBootstrap); err != nil {
		t.Fatalf("bootstrap secret not sealed: %v", err)
	}

	if _, err := fx.svc.InitializeInstance(context.Background(), fx.appUID, ""); !isCode(err, errs.CodeAlreadyExists) {
		t.Fatalf("second initialize not refused: %v", err)
	}

	// 契约外版本 typed 拒绝(README §10.1)。
	fx2 := newServiceFixture(t)
	fx2.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		b, _ := json.Marshal(map[string]any{"Version": "13.0.0", "Id": "srv-2", "StartupWizardCompleted": false})
		_, _ = w.Write(b)
	})
	if _, err := fx2.svc.InitializeInstance(context.Background(), fx2.appUID, ""); !strings.Contains(fmt.Sprint(err), "13.0.0") {
		t.Fatalf("contract-foreign version not refused with observed version: %v", err)
	}
}

// naslo-27se:InitializeInstance 的显式基址参数(Manager 经 Core 窄面把
// Manager 数据目录里的发布端口带进来的调用形)。钉三件事:
//   - 非空 = 形状校验后使用并登记进行(尾斜杠归一),探针真的打到显式
//     基址(观测版本取自它);
//   - 控制面寻址以实例行为准:装配解析器指着的上游改判契约外版本,
//     VerifyInstance 仍按登记的基址观察(回落解析器会 typed 拒绝);
//   - 空 = 回落装配解析器(既有行为逐字节不变:行不记基址),形状非法
//     的显式基址 typed SCHEMA_INVALID 且零行副作用。
func TestInitializeInstanceExplicitBaseURL(t *testing.T) {
	ctx := context.Background()
	fx := newServiceFixture(t)
	other := newFakeUpstream(t)
	other.probeVersion = "12.1.9"
	st, err := fx.svc.InitializeInstance(ctx, fx.appUID, other.srv.URL+"/")
	if err != nil {
		t.Fatalf("initialize with explicit base url: %v", err)
	}
	if st.BaseURL != other.srv.URL {
		t.Fatalf("registered base url = %q, want the normalized %q", st.BaseURL, other.srv.URL)
	}
	if st.BackendVersion != "12.1.9" {
		t.Fatalf("backend version = %q, want the explicit upstream's 12.1.9", st.BackendVersion)
	}
	row, err := fx.store.GetInstance(ctx, fx.appUID)
	if err != nil || row != st {
		t.Fatalf("instance row does not carry the registered base url: %+v err=%v, want %+v", row, err, st)
	}
	// 控制面(实例行优先):解析器指向的上游改判契约外版本后,VerifyInstance
	// 仍以登记的基址观察成功——回落解析器会撞上 13.0.0 的契约拒绝。
	fx.up.probeVersion = "13.0.0"
	verified, err := fx.svc.VerifyInstance(ctx, fx.appUID)
	if err != nil {
		t.Fatalf("verify via the registered base url: %v", err)
	}
	if verified.BackendVersion != "12.1.9" {
		t.Fatalf("verified version = %q, want the registered upstream's 12.1.9", verified.BackendVersion)
	}

	// 空基址 = 既有装配解析器路径:行不记基址。
	fx2 := newServiceFixture(t)
	st2, err := fx2.svc.InitializeInstance(ctx, fx2.appUID, "")
	if err != nil {
		t.Fatalf("initialize without explicit base url: %v", err)
	}
	if st2.BaseURL != "" {
		t.Fatalf("empty base url must not be registered, got %q", st2.BaseURL)
	}

	// 形状拒绝(typed SCHEMA_INVALID)且不写实例行。
	fx3 := newServiceFixture(t)
	for _, bad := range []string{"127.0.0.1:8096", "ftp://127.0.0.1:8096", "/relative", "http://"} {
		if _, err := fx3.svc.InitializeInstance(ctx, fx3.appUID, bad); !isCode(err, errs.CodeSchemaInvalid) {
			t.Fatalf("base url %q = %v, want typed SCHEMA_INVALID", bad, err)
		}
	}
	if _, err := fx3.store.GetInstance(ctx, fx3.appUID); !isNotFound(err) {
		t.Fatalf("refused initialize must leave no instance row: %v", err)
	}
}

// 用户开通 + Quick Connect session 腿(§5.3/§5.4):建立 session → 映射
// 落库 → 策略写入真实生效(EnabledFolders 授权)→ 撤销后 token 死。
func TestEstablishAndRevokeSession(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true

	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	mapping, err := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1")
	if err != nil {
		t.Fatalf("mapping: %v", err)
	}
	// §5.3:策略真实写入(读 fake 的用户策略)。
	policy := fx.up.users[mapping.BackendUserID]["Policy"].(map[string]any)
	if policy["IsAdministrator"] != false || policy["EnableAllFolders"] != false ||
		policy["EnableContentDeletion"] != false || policy["EnablePublicSharing"] != false ||
		policy["EnableMediaPlayback"] != true {
		t.Fatalf("media policy not written: %v", policy)
	}

	// 数据面走用户 token(session 上下文解析)。
	if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("home with user session: %v", err)
	}

	// Quick Connect 关闭 = drift typed 拒绝(不回退管理员)。
	fx.up.qcEnabled = false
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-2", "principal-2", "Bob"); err == nil ||
		errDetails(err)["mediaError"] != "configuration_drift" {
		t.Fatalf("disabled quick connect not refused as drift: %v", err)
	}

	// 撤销:绑定摘除(读回缺席),幂等。
	if err := fx.svc.RevokeSession(ctx, "naslo-sess-1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := fx.svc.RevokeSession(ctx, "naslo-sess-1"); err != nil {
		t.Fatalf("revoke not idempotent: %v", err)
	}
	if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("revoked session still served: %v", err)
	}
}

func TestMediaCreateCollectionWaitsForInitialMembers(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish session: %v", err)
	}

	// Jellyfin may accept collection creation before its product-facing
	// ParentId list has propagated the initial member. Keep two reads empty to
	// deterministically exercise the same create-then-add race seen under load.
	fx.up.collectionVisibilityLag = 2
	coll, err := fx.svc.MediaCreateCollection(ctx, sessAuth("naslo-sess-1"), "delayed-membership", []string{"movie-1"})
	if err != nil {
		t.Fatalf("create collection: %v", err)
	}
	sc, err := fx.svc.sessionContextOf(ctx, sessAuth("naslo-sess-1"))
	if err != nil {
		t.Fatalf("session context: %v", err)
	}
	present, err := userFaceCollectionPresent(ctx, sc, coll.ID)
	if err != nil {
		t.Fatalf("read initial collection membership: %v", err)
	}
	if !present["movie-1"] {
		goroutines := make([]byte, 1<<20)
		n := runtime.Stack(goroutines, true)
		t.Fatalf("FAIL: create returned before the initial member propagated; membership=%v\ngoroutine dump:\n%s", present, goroutines[:n])
	}
}

func TestReestablishSessionEvictsOldTokenAndRecoversAfterUpstream401(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatal(err)
	}
	fx.up.qcEnabled = true
	beforeEstablish := fx.up.tokenSeq.Load()
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("first establish: %v", err)
	}
	afterFirstEstablish := fx.up.tokenSeq.Load()
	if afterFirstEstablish != beforeEstablish+1 {
		t.Fatalf("first establish authenticate count=%d, want %d", afterFirstEstablish, beforeEstablish+1)
	}
	first, err := fx.store.GetSessionBinding(ctx, "naslo-sess-1")
	if err != nil {
		t.Fatal(err)
	}
	oldToken, err := fx.svc.userToken(ctx, first.BackendSessionRef)
	if err != nil {
		t.Fatalf("open first token: %v", err)
	}
	fx.up.rejectedTokens[oldToken] = true
	if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); !isCode(err, errs.CodeDependencyBlocked) || mediaState(err) != stateBackendAuthInvalid {
		t.Fatalf("data plane with revoked upstream token = %v, want backend_auth_invalid", err)
	}
	if got := fx.up.tokenSeq.Load(); got != afterFirstEstablish {
		t.Fatalf("401 caused an implicit re-authentication: authenticate count=%d, want unchanged %d", got, afterFirstEstablish)
	}

	// 恢复只能由显式重建触发;成功绑定后旧 ref 的明文缓存立即摘除。
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("explicit re-establish: %v", err)
	}
	second, err := fx.store.GetSessionBinding(ctx, "naslo-sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if second.BackendSessionRef == first.BackendSessionRef {
		t.Fatal("re-establish retained the previous backend session ref")
	}
	fx.svc.tokMu.Lock()
	_, oldCached := fx.svc.tokens[first.BackendSessionRef]
	fx.svc.tokMu.Unlock()
	if oldCached {
		t.Fatal("previous backend session ref remained in the process token cache")
	}
	if got := fx.up.tokenSeq.Load(); got != afterFirstEstablish+1 {
		t.Fatalf("explicit re-establish authenticate count=%d, want %d", got, afterFirstEstablish+1)
	}
	if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("data plane after explicit re-establish: %v", err)
	}
}

func TestUserTokenCacheIsBoundedAndReopensEvictedRef(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	refs := make([]string, maxCachedUserTokens+1)
	for i := range refs {
		refs[i] = fmt.Sprintf("cache-ref-%03d", i)
		token := fmt.Sprintf("token-%03d", i)
		if err := fx.sealer.Seal(ctx, refs[i], PurposeUserSession, []byte(token)); err != nil {
			t.Fatal(err)
		}
		if got, err := fx.svc.userToken(ctx, refs[i]); err != nil || got != token {
			t.Fatalf("cache %s = %q, %v", refs[i], got, err)
		}
	}
	fx.svc.tokMu.Lock()
	count := len(fx.svc.tokens)
	_, oldestCached := fx.svc.tokens[refs[0]]
	fx.svc.tokMu.Unlock()
	if count != maxCachedUserTokens || oldestCached {
		t.Fatalf("cache after overflow: entries=%d oldest present=%v, want %d and false", count, oldestCached, maxCachedUserTokens)
	}
	if got, err := fx.svc.userToken(ctx, refs[0]); err != nil || got != "token-000" {
		t.Fatalf("open evicted ref through Sealer: token=%q err=%v", got, err)
	}
	fx.svc.tokMu.Lock()
	count = len(fx.svc.tokens)
	_, reopenedCached := fx.svc.tokens[refs[0]]
	_, nextOldestCached := fx.svc.tokens[refs[1]]
	fx.svc.tokMu.Unlock()
	if count != maxCachedUserTokens || !reopenedCached || nextOldestCached {
		t.Fatalf("cache after reopen: entries=%d reopened=%v next-oldest=%v, want %d/true/false", count, reopenedCached, nextOldestCached, maxCachedUserTokens)
	}
}

// 库管理腿(§5.5):建库 → 绑定读回 → 策略 EnabledFolders 授权同步;
// §5.5.1 不一致主体集 typed 拒绝;删库摘绑定。
func TestLibraryLifecycleAndPolicySync(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}

	lv, err := fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
		Name: "Movies", CollectionType: "movies",
		Folders: []SharedFolderRef{{ID: "sf_movies", MountPath: curated.MediaTarget("sf_movies"), AllowedPrincipals: []string{"principal-1"}}},
	})
	if err != nil {
		t.Fatalf("create library: %v", err)
	}
	mapping, _ := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1")
	policy := fx.up.users[mapping.BackendUserID]["Policy"].(map[string]any)
	if got := fmt.Sprint(policy["EnabledFolders"]); got != "[vf-1]" {
		t.Fatalf("EnabledFolders not synced to the mapping's library: %v", policy["EnabledFolders"])
	}

	// §5.5.1:同库不一致主体集 = typed 拒绝。
	_, err = fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
		Name: "Mixed", CollectionType: "movies",
		Folders: []SharedFolderRef{
			{ID: "sf_a", MountPath: curated.MediaTarget("sf_a"), AllowedPrincipals: []string{"principal-1"}},
			{ID: "sf_b", MountPath: curated.MediaTarget("sf_b"), AllowedPrincipals: []string{"principal-2"}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "5.5.1") {
		t.Fatalf("mixed principals not refused: %v", err)
	}

	if err := fx.svc.MediaDeleteLibrary(ctx, sessAuth("naslo-sess-1"), lv.LibraryUID); err != nil {
		t.Fatalf("delete library: %v", err)
	}
	policy = fx.up.users[mapping.BackendUserID]["Policy"].(map[string]any)
	if got := fmt.Sprint(policy["EnabledFolders"]); got != "[]" {
		t.Fatalf("EnabledFolders not revoked after delete: %v", policy["EnabledFolders"])
	}
}

func TestMediaItemsTranslatesNasloLibraryUIDToUpstreamParentID(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	library, err := fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
		Name: "Movies", CollectionType: "movies",
		Folders: []SharedFolderRef{{ID: "sf_movies", MountPath: curated.MediaTarget("sf_movies"), AllowedPrincipals: []string{"principal-1"}}},
	})
	if err != nil {
		t.Fatalf("create library: %v", err)
	}
	if _, err := fx.svc.MediaItems(ctx, sessAuth("naslo-sess-1"), ItemsQuery{
		ParentID: library.LibraryUID, Recursive: true, IncludeItemTypes: "Movie",
	}); err != nil {
		t.Fatalf("browse library: %v", err)
	}
	got, _ := fx.up.itemsParentID.Load().(string)
	if got != "vf-1" {
		t.Fatalf("upstream ParentId = %q, want Jellyfin library id %q (Naslo library UID %q leaked into upstream query)", got, "vf-1", library.LibraryUID)
	}
}

// §5.5 多 SharedFolder 挂载面的编排腿:一库多 SF(主体集一致)创建后
// 绑定行保存全部挂载路径;上游观察与绑定一致时无 drift,上游库被外部
// 改掉其中一条路径时如实呈现 changed(全路径集比对,不是只比首路径)。
func TestMultiMountLibraryBindingAndDrift(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}

	lv, err := fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
		Name: "Multi", CollectionType: "movies",
		Folders: []SharedFolderRef{
			{ID: "sf_a", MountPath: "/naslo/media/sf_a", AllowedPrincipals: []string{"principal-1"}},
			{ID: "sf_b", MountPath: "/naslo/media/sf_b", AllowedPrincipals: []string{"principal-1"}},
		},
	})
	if err != nil {
		t.Fatalf("multi-mount create: %v", err)
	}
	// 绑定行:全部挂载路径在场(读回),首路径是视图投影字段。
	b, err := fx.store.GetLibraryBinding(ctx, fx.appUID, lv.LibraryUID)
	if err != nil {
		t.Fatalf("get binding: %v", err)
	}
	if len(b.MountPaths) != 2 || b.MountPaths[0] != "/naslo/media/sf_a" || b.MountPaths[1] != "/naslo/media/sf_b" {
		t.Fatalf("binding lost the multi-mount set: %+v", b)
	}
	if b.MountPath != "/naslo/media/sf_a" {
		t.Fatalf("primary mount path = %q", b.MountPath)
	}
	// 上游一致:无 drift。
	libs, err := fx.svc.MediaLibraries(ctx, sessAuth("naslo-sess-1"))
	if err != nil {
		t.Fatalf("list libraries: %v", err)
	}
	if len(libs) != 1 || libs[0].Drift != "" || libs[0].MountPath != "/naslo/media/sf_a" {
		t.Fatalf("consistent multi-mount library = %+v", libs)
	}
	// 上游库被外部改动(丢一条路径):drift 如实 changed,绑定行不动。
	fx.up.libraries[0]["Locations"] = []string{"/naslo/media/sf_a"}
	libs, err = fx.svc.MediaLibraries(ctx, sessAuth("naslo-sess-1"))
	if err != nil {
		t.Fatalf("relist libraries: %v", err)
	}
	if len(libs) != 1 || libs[0].Drift != "changed" {
		t.Fatalf("partial-location drift not presented: %+v", libs)
	}
}

// mount_path 列的双态读钉(v025 列 TEXT 不可迁移;本面起存 canonical
// JSON 数组):旧单路径字面量行(同一未发布特性早期竖切产物)按单元素
// 集还原,首路径字段保持视图契约。
func TestLibraryBindingLegacySinglePathRow(t *testing.T) {
	db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	stamp := jsonx.FormatTime(testEpoch())
	err = db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO jellyfin_library_bindings
			 (app_instance_uid, library_uid, jellyfin_library_id, jellyfin_name, collection_type,
			  mount_path, shared_folders, allowed_principals, updated_at)
			 VALUES ('app-1','lib-old','vf-old','Movies','movies','/media','["sf_movies"]','["principal-1"]',?)`,
			stamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}

	b, err := NewStore(db).GetLibraryBinding(context.Background(), "app-1", "lib-old")
	if err != nil {
		t.Fatalf("read legacy binding: %v", err)
	}
	if b.MountPath != "/media" || len(b.MountPaths) != 1 || b.MountPaths[0] != "/media" {
		t.Fatalf("legacy single-path row not restored: primary=%q paths=%v", b.MountPath, b.MountPaths)
	}
}

// 凭据隔离腿(验收红线):内容请求只携带用户 token;管理 key 永不出现
// 在数据面请求(结构性:数据面端点只从密封的用户 session 引用构造)。
func TestCredentialIsolationOnDataPlane(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	var sawAuth []string
	fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = append(sawAuth, r.Header.Get("Authorization"))
		fx.up.serve(w, r)
	})
	if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("home: %v", err)
	}
	if len(sawAuth) == 0 {
		t.Fatal("no data plane request observed")
	}
	for _, a := range sawAuth {
		if strings.Contains(a, "tok-1") || !strings.Contains(a, `Client="Naslo"`) {
			t.Fatalf("data plane carried a management token or wrong identity: %q", a)
		}
	}
}

// 实例解析(§5.12 路由不带 app id):0 实例 = mapping_missing;多实例 =
// typed 冲突。
func TestInstanceResolution(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.MediaHome(ctx, sessAuth("sess")); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("zero instances not mapping_missing: %v", err)
	}
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	// 多实例行是存量楔死库的形状:naslo-6spr4 起 PutInstance 同事务拒绝
	// 异键登记,API 造不出第二行——raw SQL 种入,resolveInstance 的多行
	// typed 冲突读法照钉。
	if err := fx.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO jellyfin_instances
			 (app_instance_uid, backend_instance_id, backend_version, supported_contract,
			  management_secret_ref, bootstrap_secret_ref, config_fingerprint, base_url,
			  created_at, updated_at)
			 VALUES ('app-2','srv-2','12.1.0',?,'sec-m','sec-b','f','',?,?)`,
			SupportedContract, nowStamp(testEpoch()), nowStamp(testEpoch()))
		return err
	}); err != nil {
		t.Fatalf("seed second instance row: %v", err)
	}
	if _, err := fx.svc.MediaHome(ctx, sessAuth("sess")); !isCode(err, errs.CodeAlreadyExists) {
		t.Fatalf("two instances not a conflict: %v", err)
	}
}
