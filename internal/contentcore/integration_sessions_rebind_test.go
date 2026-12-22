package contentcore

// integration_sessions_rebind_test.go — naslo-ecpcn ④ 钉测:上游 401
// (backend_auth_invalid)是活绑定下的现实过期形态(Immich 90 天空闲
// session 清理/Jellyfin session 失效),供给装饰器必须把它当作与
// mapping_missing 同级的触发词——EstablishSession(journal 幂等)一次,
// 重试委托一次;第二次同类拒绝原样上浮,绝不循环。上传流(一次性 body)
// 是显式例外:只有 mapping_missing(首腿未读字节)可安全重试。
//
// 夹具走真实件:真 sqlite + 真 identity + 真 immich Service + httptest
// 上游。上游计数器区分「数据面旧 token 命中」与「重新登录次数」,重绑
// 事实用绑定行与服务端凭据观察,不用日志猜测。

import (
	"context"
	"encoding/json"
	"errors"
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
	"naslo/internal/domain/identity/auth"
	"naslo/internal/errs"
	immichint "naslo/internal/integrations/immich"
	"naslo/internal/sqlite"
)

// rebindUpstream 是一个可编排的 immich 最小对话者:登录发新 token 并把
// 旧 token 置为失效(上游空闲清理的等价形态),数据面按 token 是否在
// liveTokens 应答。
type rebindUpstream struct {
	mu         sync.Mutex
	srv        *httptest.Server
	userID     string
	email      string
	tokenSeq   int
	liveTokens map[string]bool
	logins     int
	staleHits  int
	loginFails bool
}

func newRebindUpstream(t *testing.T, userID, email string) *rebindUpstream {
	t.Helper()
	u := &rebindUpstream{userID: userID, email: email, liveTokens: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/server/config", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"isInitialized":true}`))
	})
	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Email string `json:"email"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		u.mu.Lock()
		u.logins++
		if u.loginFails || in.Email != u.email {
			u.mu.Unlock()
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		u.tokenSeq++
		tok := fmt.Sprintf("fresh-%d", u.tokenSeq)
		u.liveTokens = map[string]bool{tok: true} // 上游清理旧 session
		u.mu.Unlock()
		_, _ = fmt.Fprintf(w, `{"accessToken":%q,"userId":%q,"isAdmin":false}`, tok, u.userID)
	})
	mux.HandleFunc("/api/users/me", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		u.mu.Lock()
		live := u.liveTokens[tok]
		u.mu.Unlock()
		if !live {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":%q}`, u.userID)
	})
	mux.HandleFunc("/api/timeline/buckets", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		u.mu.Lock()
		live := u.liveTokens[tok]
		if !live {
			u.staleHits++
		}
		u.mu.Unlock()
		if !live {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})
	u.srv = httptest.NewServer(mux)
	t.Cleanup(u.srv.Close)
	return u
}

func (u *rebindUpstream) counts() (logins, staleHits int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.logins, u.staleHits
}

// rebindFixture 装配生产形状:实例行 + 主体 + 映射 + 已密封口令/旧 token
// + 旧绑定行 + 真实供给装饰器。
type rebindFixture struct {
	backend      immichSupplyBackend
	up           *rebindUpstream
	svc          *immichint.Service
	db           *sqlite.DB
	raw          string // 会话原始 token(装饰器入口值)
	principalUID string
}

func newRebindFixture(t *testing.T, up *rebindUpstream) *rebindFixture {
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
	creds, err := auth.Bootstrap(dir, db, mk)
	if err != nil {
		t.Fatalf("auth bootstrap: %v", err)
	}
	principal, err := identity.CreatePrincipal(context.Background(), db, identity.PrincipalSpec{
		Source: identity.SourceLocal, Type: identity.TypeUser, Name: "watcher",
	})
	if err != nil {
		t.Fatalf("create principal: %v", err)
	}
	sealer := immichSealer{db: db, mk: mk}
	svc, err := immichint.NewService(immichint.ServiceConfig{
		DB:      db,
		Sealer:  sealer,
		BaseURL: func(context.Context, string) (string, *http.Client, error) { return up.srv.URL, up.srv.Client(), nil },
		Now:     func() time.Time { return time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("immich service: %v", err)
	}
	ctx := context.Background()
	now := "2026-11-18T09:00:00.000000000Z"
	if _, err := immichint.NewStore(db).PutInstance(ctx, immichint.InstanceState{
		AppInstanceUID:      "app-immich-1",
		BackendInstanceID:   "inst-1",
		BackendVersion:      "3.2.4",
		SupportedContract:   "3.2.4",
		ManagementSecretRef: "sec-mgmt",
		AllowSetupBaseline:  immichint.InitialSetupBaseline(),
		ConfigFingerprint:   "3.2.4/inst-1",
		BaseURL:             up.srv.URL,
		CreatedAt:           now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("put instance: %v", err)
	}
	const passwordRef = "sec-user-pw"
	if err := sealer.Seal(ctx, passwordRef, immichint.PurposeUserPassword, []byte("user-pw")); err != nil {
		t.Fatalf("seal password: %v", err)
	}
	if up.email == "" {
		up.email = "naslo-" + principal.UID + "@users.invalid"
	}
	if _, err := immichint.NewStore(db).PutUserMapping(ctx, immichint.UserMapping{
		AppInstanceUID: "app-immich-1", PrincipalUID: principal.UID,
		BackendUserID: up.userID, BackendEmail: up.email,
		BackendName: "Watcher", PasswordSecretRef: passwordRef, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("put mapping: %v", err)
	}
	// 活绑定:旧的密封 token(上游已把它清理 = 401 的现实形态)。
	const raw = "raw-naslo-session-token"
	hashed := auth.TokenHashHex(raw)
	if err := sealer.Seal(ctx, "sec-old-token", immichint.PurposeUserSession, []byte("stale-0")); err != nil {
		t.Fatalf("seal old token: %v", err)
	}
	if _, err := immichint.NewStore(db).PutSessionBinding(ctx, immichint.SessionBinding{
		SessionID: hashed, AppInstanceUID: "app-immich-1", PrincipalUID: principal.UID,
		BackendSessionRef: "sec-old-token", UpdatedAt: now,
	}); err != nil {
		t.Fatalf("put binding: %v", err)
	}
	return &rebindFixture{
		backend:      immichSupplyBackend{inner: photosBackendAdapter{svc: svc, db: db}, svc: svc, creds: creds},
		up:           up,
		svc:          svc,
		db:           db,
		raw:          raw,
		principalUID: principal.UID,
	}
}

// TestPhotosAuthInvalidTriggersOneRebindAndRetry 钉票据主张:上游 401 →
// 一次 EstablishSession → 重试一次成功;数据面随后直接命中,不再重绑。
func TestPhotosAuthInvalidTriggersOneRebindAndRetry(t *testing.T) {
	up := newRebindUpstream(t, "backend-user-1", "")
	fx := newRebindFixture(t, up)
	ctx := context.Background()
	authz := api.PhotosAuth{SessionID: fx.raw, PrincipalUID: fx.principalUID}

	buckets, err := fx.backend.PhotosTimelineBuckets(ctx, authz, api.PhotosTimelineFilter{})
	if err != nil {
		t.Fatalf("supplied read: %v (want the stale token to be healed transparently)", err)
	}
	if len(buckets) != 0 {
		t.Fatalf("buckets = %+v, want the upstream's empty answer", buckets)
	}
	logins, staleHits := up.counts()
	if logins != 1 || staleHits != 1 {
		t.Fatalf("logins=%d staleHits=%d, want exactly one rebind login after exactly one 401", logins, staleHits)
	}
	// 绑定行指向新密封引用(重绑的落库事实),旧 ref 已被换成新 ref。
	binding, err := immichint.NewStore(fx.db).GetSessionBinding(ctx, auth.TokenHashHex(fx.raw))
	if err != nil {
		t.Fatalf("binding readback: %v", err)
	}
	if binding.BackendSessionRef == "sec-old-token" || binding.BackendSessionRef == "" {
		t.Fatalf("binding still points at the stale credential: %+v", binding)
	}
	// 第二次读:热路径无 401、无新登录(重绑只发生一次)。
	if _, err := fx.backend.PhotosTimelineBuckets(ctx, authz, api.PhotosTimelineFilter{}); err != nil {
		t.Fatalf("second read: %v", err)
	}
	loginsAfter, staleHitsAfter := up.counts()
	if loginsAfter != logins || staleHitsAfter != staleHits {
		t.Fatalf("second read re-triggered supply: logins=%d staleHits=%d", loginsAfter, staleHitsAfter)
	}
}

// TestPhotosAuthInvalidSecondRefusalSurfacesOnce 钉失败面:重绑本身被上游
// 401 拒绝(密码也失效)时,typed 拒绝原样上浮,且只尝试一次建立——绝不
// 在两次 401 之间循环。
func TestPhotosAuthInvalidSecondRefusalSurfacesOnce(t *testing.T) {
	up := newRebindUpstream(t, "backend-user-1", "")
	up.loginFails = true
	fx := newRebindFixture(t, up)
	ctx := context.Background()
	_, err := fx.backend.PhotosTimelineBuckets(ctx, api.PhotosAuth{SessionID: fx.raw, PrincipalUID: fx.principalUID},
		api.PhotosTimelineFilter{})
	if err == nil {
		t.Fatal("dead stored credential must surface, not silently succeed")
	}
	var typed *errs.Error
	if !errors.As(err, &typed) || typed.Code != errs.CodeDependencyBlocked ||
		typed.Details["photosError"] != "backend_auth_invalid" {
		t.Fatalf("surfaced error = %v, want DEPENDENCY_BLOCKED + backend_auth_invalid", err)
	}
	logins, staleHits := up.counts()
	if logins != 1 || staleHits != 1 {
		t.Fatalf("logins=%d staleHits=%d, want one delegation and one establishment attempt (no retry loop)", logins, staleHits)
	}
}

// TestPhotosUploadDoesNotRebindOnAuthInvalid 钉上传例外:一次性 body 在首
// 腿已被消费,backend_auth_invalid 不触发「重绑 + 重放」;只有
// mapping_missing(首腿死在解析绑定、未读字节)保留重试。
func TestImmichSupplyUploadTriggerIsMappingOnly(t *testing.T) {
	if integSessImmichAuthInvalid(errs.E(errs.CodeDependencyBlocked, "x", "photosError", "backend_auth_invalid")) != true {
		t.Fatal("backend_auth_invalid must be recognized for the read faces")
	}
	if integSessImmichAuthInvalid(errs.E(errs.CodeNotFound, "x", "photosError", "mapping_missing")) {
		t.Fatal("mapping_missing must not be classified as an auth-invalid answer")
	}
	if !integSessImmichMappingMissing(errs.E(errs.CodeNotFound, "x", "photosError", "mapping_missing")) {
		t.Fatal("mapping_missing must stay the upload's only safe trigger")
	}
	// jellyfin 同形词(独立实现,各自钉)。
	if !integSessJellyfinAuthInvalid(errs.E(errs.CodeDependencyBlocked, "x", "mediaError", "backend_auth_invalid")) {
		t.Fatal("jellyfin backend_auth_invalid must be recognized")
	}
	if integSessJellyfinAuthInvalid(errs.E(errs.CodeDependencyBlocked, "x", "mediaError", "backend_unavailable")) {
		t.Fatal("backend_unavailable must not trigger a credential rebind")
	}
	// 两面的公共触发判定:两个词都触发;其余码/别的词一律不触发。
	mappingMissing := errs.E(errs.CodeNotFound, "x", "photosError", "mapping_missing")
	authInvalid := errs.E(errs.CodeDependencyBlocked, "x", "photosError", "backend_auth_invalid")
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"mapping_missing", mappingMissing, true},
		{"backend_auth_invalid", authInvalid, true},
		{"backend_unavailable", errs.E(errs.CodeDependencyBlocked, "x", "photosError", "backend_unavailable"), false},
		{"permission_denied", errs.E(errs.CodePermissionDenied, "x", "photosError", "permission_denied"), false},
		{"untyped", errors.New("plain"), false},
	} {
		if got := integSessImmichSupplyTrigger(tc.err); got != tc.want {
			t.Fatalf("immich supply trigger %s = %v, want %v", tc.name, got, tc.want)
		}
	}
	jfMapping := errs.E(errs.CodeNotFound, "x", "mediaError", "mapping_missing")
	jfInvalid := errs.E(errs.CodeDependencyBlocked, "x", "mediaError", "backend_auth_invalid")
	if !integSessJellyfinSupplyTrigger(jfMapping) || !integSessJellyfinSupplyTrigger(jfInvalid) {
		t.Fatal("jellyfin supply trigger must accept mapping_missing and backend_auth_invalid")
	}
	if integSessJellyfinSupplyTrigger(errs.E(errs.CodeDependencyBlocked, "x", "mediaError", "backend_unavailable")) {
		t.Fatal("jellyfin backend_unavailable must not trigger a rebind")
	}
}
