package contentcore

// servicewebdavauth_test.go — WebDAV Basic 凭据核验端点的验收钉测(naslo-
// ha7bc)。面存在的原因是 Manager 进程内的 WebDAV serving 面需要 Core 的
// 口令事实(§1.1):因此这里钉的是 wire 契约与 fail-closed 边界,而不是
// 重测 AuthenticatePassword 本身(auth/credential_test.go 的职责):
//   - 门契约:端点在服务令牌门内(经 newServiceFace 挂载,与生产同组合);
//   - 三态词形:200 {"authenticated":true}(正面)/ 401 UNAUTHORIZED typed
//     信封(负面:坏口令/未知主体同形,反枚举,零主体回显)/ 503
//     SERVER_BUSY typed 信封(核验面缺席,fail-closed);
//   - 形状边:越形请求体 typed 422,不触核验;
//   - 真实核验链:全链走真实 auth.Store(bootstrap 落地 admin)+ 真实
//     sqlite(完整迁移链)——正面/负面都经 login 链的口令面裁决。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/bootstrap"
	"naslo/internal/sqlite"
)

// assembleServiceWebdavAuthFace 构造挂进门后的 webdav-auth 端点(与生产
// 同组合路径:serviceface 通用门 + 本面),身份面用真实 auth.Store——
// bootstrap 落地 admin 主体(coreTestPassword),正面/负面都是域裁决。
func assembleServiceWebdavAuthFace(t *testing.T, store *auth.Store) http.Handler {
	t.Helper()
	return newServiceFace("test-shared-token", newServiceWebdavAuthFace(store))
}

// postServiceWebdavAuth 驱动核验端点(服务令牌头 + JSON 体)。
func postServiceWebdavAuth(t *testing.T, h http.Handler, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, serviceWebdavAuthPath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set(ManagerServiceTokenHeader, token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// bootstrapWebdavAuthStore 构造带真实 admin 主体的身份凭据面(与
// assembleIdentityImportFace 的域装配同形:master key + auth.Bootstrap +
// bootstrap.Complete 落地 coreTestPassword),返回 store 与 admin 登录名
// (域事实,测试不猜字面)。
func bootstrapWebdavAuthStore(t *testing.T) (*auth.Store, string) {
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
	store, err := auth.Bootstrap(dir, db, mk)
	if err != nil {
		t.Fatalf("auth bootstrap: %v", err)
	}
	sessions, err := auth.NewSessionStore(store, db)
	if err != nil {
		t.Fatalf("session store: %v", err)
	}
	bSvc, err := bootstrap.NewService(store, bootstrap.NewSessionIssuer(sessions), &adminProvisioner{DB: db})
	if err != nil {
		t.Fatalf("bootstrap service: %v", err)
	}
	outcome, err := bSvc.Complete(t.Context(), store.AdminToken(), coreTestPassword)
	if err != nil {
		t.Fatalf("bootstrap complete: %v", err)
	}
	return store, outcome.LoginName
}

// TestServiceWebdavAuthAcceptsTheLoginPair:正面词形——真实 login 链裁决
// 成立 → 200 {"authenticated":true}。
func TestServiceWebdavAuthAcceptsTheLoginPair(t *testing.T) {
	store, loginName := bootstrapWebdavAuthStore(t)
	h := assembleServiceWebdavAuthFace(t, store)
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, loginName, coreTestPassword)
	rec := postServiceWebdavAuth(t, h, "test-shared-token", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("accepted pair: %d %s, want 200", rec.Code, rec.Body.String())
	}
	var doc struct {
		Authenticated bool `json:"authenticated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil || !doc.Authenticated {
		t.Fatalf("positive body = %s (%v), want the pinned {authenticated:true} envelope", rec.Body.String(), err)
	}
}

// TestServiceWebdavAuthRefusesBadPairsUniformly:负面词形——坏口令/未知主
// 体同一 typed 401 UNAUTHORIZED 信封(反枚举:两条拒绝路径在 wire 上不可
// 区分),信封不回显主体。
func TestServiceWebdavAuthRefusesBadPairsUniformly(t *testing.T) {
	store, name := bootstrapWebdavAuthStore(t)
	h := assembleServiceWebdavAuthFace(t, store)
	for _, tc := range []struct {
		what string
		body string
	}{
		{"bad password", fmt.Sprintf(`{"username":%q,"password":"not-the-password"}`, name)},
		{"unknown principal", `{"username":"no-such-login","password":"whatever"}`},
	} {
		rec := postServiceWebdavAuth(t, h, "test-shared-token", tc.body)
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"UNAUTHORIZED"`) {
			t.Fatalf("%s: %d %s, want the typed 401 UNAUTHORIZED envelope", tc.what, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), name) || strings.Contains(rec.Body.String(), "no-such-login") {
			t.Fatalf("%s: the refusal envelope must not echo the principal, got %s", tc.what, rec.Body.String())
		}
	}
}

// TestServiceWebdavAuthRefusesUndecidableVerificationFailClosed:核验面缺
// 席(store 未挂载)→ typed 503 SERVER_BUSY——绝不把「核验不了」当成通
// 过(纪律 5)。
func TestServiceWebdavAuthRefusesUndecidableVerificationFailClosed(t *testing.T) {
	h := assembleServiceWebdavAuthFace(t, nil)
	rec := postServiceWebdavAuth(t, h, "test-shared-token", `{"username":"admin","password":"x"}`)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"SERVER_BUSY"`) {
		t.Fatalf("absent identity face: %d %s, want the typed 503 SERVER_BUSY envelope", rec.Code, rec.Body.String())
	}
}

// TestServiceWebdavAuthShapeGates:越形请求体 typed 422,不触核验——形状
// 拒绝不携带任何凭据材料回显。
func TestServiceWebdavAuthShapeGates(t *testing.T) {
	store, name := bootstrapWebdavAuthStore(t)
	h := assembleServiceWebdavAuthFace(t, store)
	for _, tc := range []struct {
		what string
		body string
	}{
		{"empty username", `{"username":"","password":"x"}`},
		{"oversized username", fmt.Sprintf(`{"username":%q,"password":"x"}`, strings.Repeat("a", 129))},
		{"empty password", fmt.Sprintf(`{"username":%q,"password":""}`, name)},
	} {
		rec := postServiceWebdavAuth(t, h, "test-shared-token", tc.body)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"SCHEMA_INVALID"`) {
			t.Fatalf("%s: %d %s, want the typed 422 SCHEMA_INVALID envelope", tc.what, rec.Code, rec.Body.String())
		}
	}
}

// TestServiceWebdavAuthNamespaceGate:端点在服务令牌门内——缺/错令牌 401,
// 对令牌才进核验;非 POST 方法不触核验(method+path 精确分派)。
func TestServiceWebdavAuthNamespaceGate(t *testing.T) {
	store, loginName := bootstrapWebdavAuthStore(t)
	h := assembleServiceWebdavAuthFace(t, store)
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, loginName, coreTestPassword)
	for _, token := range []string{"", "wrong-token"} {
		rec := postServiceWebdavAuth(t, h, token, body)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("token %q: %d %s, want 401 at the service gate", token, rec.Code, rec.Body.String())
		}
	}
	rec := postServiceWebdavAuth(t, h, "test-shared-token", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("the right token must reach the face: %d %s", rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodGet, serviceWebdavAuthPath, nil)
	req.Header.Set(ManagerServiceTokenHeader, "test-shared-token")
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, req)
	if getRec.Code == http.StatusOK {
		t.Fatalf("GET on the auth endpoint = %d, want a refusal (method+path precise dispatch)", getRec.Code)
	}
}
