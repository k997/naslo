package contentcore

// photos_share_test.go — naslo-syks5 钉测:相册分享目标的使用权资格门。
// photosBackendAdapter 的 PhotosAlbumShareUsers/PhotosShareAlbum 此前只验证
// active user:无 photos 使用权(角色缺席)的 active 主体被 EnsureUser 铸成
// 上游账号(随机口令密封落库)+共享行——后端账号无序扩张、共享对目标方
// 永远死信;share-users 面同时向相册 owner 枚举全部 NAS 用户。修复后两面
// 都以 AuthorizeUse(rights.RightUsePhotos)同源事实(角色 ∈ {ADMIN,
// USER},photosUsageAuthorizer 同核)过滤/拒绝。
//
// 夹具走真实装配件:真 sqlite(完整迁移链)+ 真 identity + 真 immichint
// Service + httptest 上游(供给/登录/相册的最小端点面)。上游用户创建
// (POST /api/admin/users)带计数——「上游零新用户」是管理面断言。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	immichint "naslo/internal/integrations/immich"
	"naslo/internal/sqlite"
)

// shareUpstream 是 immich 上游的最小有状态对话者:§6.3 配置探针、§6.5
// 登录、§6.3 管理 key 用户观测/创建、§6.9 相册读/分享。用户 id 恒铸
// UUID v4(AddUsersToAlbum 的 albumUserID 文法门)。
type shareUpstream struct {
	mu           sync.Mutex
	srv          *httptest.Server
	users        map[string]upstreamUser // email → 记录
	tokenUsers   map[string]string       // access token → 后端用户 id
	usersCreated int                     // POST /api/admin/users 命中(「上游零新用户」断言面)
	albumID      string
	albumMembers map[string]string // backend user id → role
	userSeq      int
}

type upstreamUser struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

func (u *shareUpstream) createdUsers() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.usersCreated
}

func newShareUpstream(t *testing.T, albumID string) *shareUpstream {
	t.Helper()
	u := &shareUpstream{users: make(map[string]upstreamUser), tokenUsers: make(map[string]string),
		albumID: albumID, albumMembers: make(map[string]string)}
	mux := http.NewServeMux()
	// §6.3 初始化门探针(无凭据):基线 closed,门必须观察到已初始化。
	mux.HandleFunc("/api/server/config", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"isInitialized":true}`))
	})
	// 会话主体观察(EstablishSession 的写后观察腿):token → 供给出的
	// 后端用户 id,与登录回答一致。
	mux.HandleFunc("/api/users/me", func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		id := u.tokenUsers[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		u.mu.Unlock()
		if id == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(fmt.Sprintf(`{"id":%q}`, id)))
	})
	// §6.5 登录:任意已供给 email 回 access token(密码不校验——供给口令
	// 是服务面密封材料,登录成功词形即本夹具钉的最小事实)。
	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Email string `json:"email"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		u.mu.Lock()
		user, known := u.users[in.Email]
		if known {
			u.userSeq++
			u.tokenUsers[fmt.Sprintf("tok-%d", u.userSeq)] = user.ID
		}
		u.mu.Unlock()
		if !known {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(fmt.Sprintf(`{"accessToken":"tok-%d","userId":%q,"isAdmin":false}`, u.userSeq, user.ID)))
	})
	// §6.3 管理面用户观测/创建(x-api-key)。
	mux.HandleFunc("/api/admin/users", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodGet:
			u.mu.Lock()
			out := make([]upstreamUser, 0, len(u.users))
			for _, user := range u.users {
				out = append(out, user)
			}
			u.mu.Unlock()
			_ = json.NewEncoder(w).Encode(out)
		case http.MethodPost:
			var in struct {
				Email string `json:"email"`
				Name  string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			u.mu.Lock()
			u.userSeq++
			u.usersCreated++
			id := fmt.Sprintf("aaaaaaaa-0000-4000-8000-%012d", u.userSeq)
			u.users[in.Email] = upstreamUser{ID: id, Email: in.Email, Name: in.Name}
			user := u.users[in.Email]
			u.mu.Unlock()
			_ = json.NewEncoder(w).Encode(user)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	// §6.9 相册面(bearer):读回与 PUT 分享都回实况成员表。
	mux.HandleFunc("/api/albums/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok-") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		target := strings.TrimPrefix(r.URL.Path, "/api/albums/")
		isShare := false
		if strings.HasSuffix(target, "/users") && r.Method == http.MethodPut {
			target = strings.TrimSuffix(target, "/users")
			isShare = true
		}
		if target != u.albumID || !(r.Method == http.MethodGet || isShare) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if isShare {
			var in struct {
				AlbumUsers []struct {
					UserID string `json:"userId"`
					Role   string `json:"role"`
				} `json:"albumUsers"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			u.mu.Lock()
			for _, add := range in.AlbumUsers {
				u.albumMembers[add.UserID] = add.Role
			}
			u.mu.Unlock()
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		_, _ = w.Write([]byte(u.albumJSONLocked()))
	})
	u.srv = httptest.NewServer(mux)
	t.Cleanup(u.srv.Close)
	return u
}

// albumJSONLocked 渲染 AlbumResponseDto 的钉定词形(albumUsers 内嵌
// user{id,name};严格解码不接受词表外字段)。
func (u *shareUpstream) albumJSONLocked() string {
	var members []string
	for id, role := range u.albumMembers {
		user := upstreamUser{ID: id, Name: "Backend User"}
		for _, candidate := range u.users {
			if candidate.ID == id {
				user = candidate
			}
		}
		members = append(members, fmt.Sprintf(`{"role":%q,"user":{"id":%q,"name":%q}}`, role, user.ID, user.Name))
	}
	return fmt.Sprintf(`{"id":%q,"albumName":"Trip","description":"","assetCount":0,"shared":true,"albumUsers":[%s],"createdAt":"2026-11-06T00:00:00Z","updatedAt":"2026-11-06T00:00:00Z"}`,
		u.albumID, strings.Join(members, ","))
}

// seedShareFixture 装配真实件:owner(持使用权,相册 owner)、eligible
// (持使用权、可被分享)、ineligible(active 但无任何角色 = 无使用权)。
func seedShareFixture(t *testing.T, up *shareUpstream) (photosBackendAdapter, api.PhotosAuth, string, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(dir, "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(dir, identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	sealer := immichSealer{db: db, mk: mk}
	if err := sealer.Seal(context.Background(), "sec-mgmt", immichint.PurposeManagement, []byte("mgmt-key")); err != nil {
		t.Fatalf("seal management key: %v", err)
	}
	svc, err := immichint.NewService(immichint.ServiceConfig{
		DB:      db,
		Sealer:  sealer,
		BaseURL: func(context.Context, string) (string, *http.Client, error) { return up.srv.URL, up.srv.Client(), nil },
		Now:     func() time.Time { return time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("immich service: %v", err)
	}
	now := "2026-11-06T09:00:00.000000000Z" // 控制库钉定时间词形(30 字符定宽)
	if _, err := immichint.NewStore(db).PutInstance(context.Background(), immichint.InstanceState{
		AppInstanceUID:      "app-immich-1",
		BackendInstanceID:   "inst-fingerprint-1",
		BackendVersion:      "3.2.4",
		SupportedContract:   "3.2.4",
		ManagementSecretRef: "sec-mgmt",
		AllowSetupBaseline:  immichint.InitialSetupBaseline(),
		ConfigFingerprint:   "3.2.4/inst-fingerprint-1",
		CreatedAt:           now,
		UpdatedAt:           now,
	}); err != nil {
		t.Fatalf("put instance: %v", err)
	}

	ctx := context.Background()
	owner, err := identity.CreatePrincipal(ctx, db, identity.PrincipalSpec{Source: identity.SourceLocal, Type: identity.TypeUser, Name: "owner"})
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	eligible, err := identity.CreatePrincipal(ctx, db, identity.PrincipalSpec{Source: identity.SourceLocal, Type: identity.TypeUser, Name: "eligible"})
	if err != nil {
		t.Fatalf("create eligible: %v", err)
	}
	ineligible, err := identity.CreatePrincipal(ctx, db, identity.PrincipalSpec{Source: identity.SourceLocal, Type: identity.TypeUser, Name: "ineligible"})
	if err != nil {
		t.Fatalf("create ineligible: %v", err)
	}
	// 使用权同源事实:photosUsageAuthorizer 的判定核是角色 ∈ {ADMIN,USER}。
	// owner/eligible 持 USER;ineligible 无任何角色(active 但从未授权)。
	for _, uid := range []string{owner.UID, eligible.UID} {
		if _, err := identity.SetPrincipalRole(ctx, db, uid, identity.RoleUser); err != nil {
			t.Fatalf("set role %s: %v", uid, err)
		}
	}

	// 真实供给 + 会话建立(登录/绑定/基线门全走真路径)。
	mapping, err := svc.EnsureUser(ctx, owner.UID, "owner")
	if err != nil {
		t.Fatalf("ensure owner: %v", err)
	}
	if err := svc.EstablishSession(ctx, "naslo-sess-share", owner.UID); err != nil {
		t.Fatalf("establish session: %v", err)
	}
	// 相册 owner 是供给出的 owner 后端用户。
	up.mu.Lock()
	up.albumMembers[mapping.BackendUserID] = "owner"
	seeded := up.usersCreated
	up.mu.Unlock()

	adapter := photosBackendAdapter{svc: svc, db: db}
	auth := api.PhotosAuth{SessionID: "naslo-sess-share", PrincipalUID: owner.UID}
	if seeded != 1 {
		t.Fatalf("fixture seeded %d upstream users, want exactly 1 (the owner)", seeded)
	}
	return adapter, auth, eligible.UID, ineligible.UID
}

// TestPhotosShareRequiresTargetUseRight 钉 naslo-syks5(修前红):无使用权
// 主体不出现在 share-users 列表;对无使用权主体 share → typed
// PERMISSION_DENIED 且上游零新用户;有使用权主体分享不回归。
func TestPhotosShareRequiresTargetUseRight(t *testing.T) {
	const albumID = "e0f1d2c3-b4a5-4696-8d77-666554433221"
	up := newShareUpstream(t, albumID)
	adapter, auth, eligibleUID, ineligibleUID := seedShareFixture(t, up)
	ctx := context.Background()

	// 腿 1:share-users 枚举按使用权过滤——无角色主体不出列表。
	users, err := adapter.PhotosAlbumShareUsers(ctx, auth, albumID)
	if err != nil {
		t.Fatalf("share users: %v", err)
	}
	sawIneligible := false
	for _, user := range users {
		if user.ID == ineligibleUID {
			sawIneligible = true
		}
	}
	if sawIneligible {
		t.Fatalf("share-users enumerated the use-right-less principal %q: %+v", ineligibleUID, users)
	}

	// 腿 2:对无使用权主体 share → typed PERMISSION_DENIED,上游零新用户
	// (管理面断言:EnsureUser 不被触达)。
	before := up.createdUsers()
	_, _, err = adapter.PhotosShareAlbum(ctx, auth, albumID, ineligibleUID, "viewer")
	if !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("share with a use-right-less target = %v, want typed PERMISSION_DENIED", err)
	}
	if after := up.createdUsers(); after != before {
		t.Fatalf("upstream user creations = %d→%d; the refused share must provision nothing", before, after)
	}

	// 腿 3(回归):有使用权主体分享照常成立(EnsureUser 供给 + 上游
	// 共享 + 读回成员)。
	view, status, err := adapter.PhotosShareAlbum(ctx, auth, albumID, eligibleUID, "viewer")
	if err != nil || status != "success" {
		t.Fatalf("share with an eligible target = err %v status %q, want success", err, status)
	}
	found := false
	for _, member := range view.Members {
		if member.Role == "viewer" && member.UserID == eligibleUID {
			found = true
		}
	}
	if !found {
		t.Fatalf("eligible target missing from the shared album members: %+v", view.Members)
	}
}
