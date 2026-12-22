package contentcore

// manager_capabilities_test.go — capabilities 的 manager 模块接线钉测
// (naslo-cztn Phase 2,验收 3):installed/enabled = 部署配置在场;
// available = 探活(Manager 在线 true,停了 false,探活失败不炸整份清
// 单);permitted 按 admin 角色求值。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/api"
)

// assembleCoreWithManager 构造带 Manager 接线的完整装配(backend 由调用
// 方提供,测试控制在线/停机)。
func assembleCoreWithManager(t *testing.T, managerURL string) *Assembly {
	t.Helper()
	dir := t.TempDir()
	wiring, err := ManagerProxyFromFlags(managerURL, "shared-manager-token")
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	asm, err := buildForTest(t, AssemblyConfig{DataDir: dir, Version: "test-core", Manager: wiring})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	return asm
}

// managerModules 解析 capabilities 应答里的 manager 项。
func managerModules(t *testing.T, h http.Handler, cookies []*http.Cookie) (api.CapabilityModule, map[string]api.CapabilityModule) {
	t.Helper()
	rec := doCore(t, h, http.MethodGet, "/api/v1/capabilities", "", cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities: status %d body %s", rec.Code, rec.Body.String())
	}
	var view struct {
		Modules []api.CapabilityModule `json:"modules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	byID := map[string]api.CapabilityModule{}
	for _, m := range view.Modules {
		byID[m.ID] = m
	}
	m, ok := byID["manager"]
	if !ok {
		t.Fatalf("manager module missing from %v", view.Modules)
	}
	return m, byID
}

// TestCapabilitiesManagerWiredOnline 钸接线 + 在线:installed/enabled/
// available 全 true;admin 主体 permitted=true。
func TestCapabilitiesManagerWiredOnline(t *testing.T) {
	restore := swapManagerProbeTTLForTest(40 * time.Millisecond)
	defer restore()
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer backend.Close()

	asm := assembleCoreWithManager(t, backend.URL)
	cookies := coreWizard(t, asm)
	m, others := managerModules(t, asm.Handler, cookies)
	if !m.Installed || !m.Enabled || !m.Available || !m.Permitted {
		t.Fatalf("manager module (admin, online) = %+v, want all true", m)
	}
	// 探活失败不炸整个 capabilities 面:其余模块照常在场。
	for _, id := range []string{"files", "search"} {
		if !others[id].Installed {
			t.Fatalf("module %s must stay listed while the manager probe runs", id)
		}
	}
}

// TestCapabilitiesManagerWiredOffline 钸 Manager 停:available=false(其余
// 轴不变),清单照常 200——探活失败折成缺席事实,不是整面的错误。
func TestCapabilitiesManagerWiredOffline(t *testing.T) {
	restore := swapManagerProbeTTLForTest(40 * time.Millisecond)
	defer restore()
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	asm := assembleCoreWithManager(t, backend.URL)
	cookies := coreWizard(t, asm)

	// 先在线(预热缓存)。
	if m, _ := managerModules(t, asm.Handler, cookies); !m.Available {
		t.Fatalf("manager module must be available while the backend is up: %+v", m)
	}
	// 停 Manager,等 TTL 过窗 → available=false。
	backend.Close()
	time.Sleep(80 * time.Millisecond)
	m, _ := managerModules(t, asm.Handler, cookies)
	if !m.Installed || !m.Enabled {
		t.Fatalf("manager module offline = %+v, installed/enabled must stay true", m)
	}
	if m.Available {
		t.Fatalf("manager module available after backend stop = %+v, want false", m)
	}
}

// TestCapabilitiesManagerPermittedIsAdminOnly 钸 permitted 轴:普通用户
// false(AdminOnly 面;「有权使用」不越过角色事实)。
func TestCapabilitiesManagerPermittedIsAdminOnly(t *testing.T) {
	restore := swapManagerProbeTTLForTest(40 * time.Millisecond)
	defer restore()
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()

	asm := assembleCoreWithManager(t, backend.URL)
	admin := coreWizard(t, asm)
	h := asm.Handler

	// 建普通用户并登录(生产 reauth 票面,TestContentCoreEndToEnd 同链)。
	intent := `{"type":"USER","name":"bob","role":"USER"}`
	ticket := coreReauthTicket(t, h, admin, api.ReauthOpIdentityAccountCreate, "bob", intent)
	recUser := doCoreReauth(t, h, http.MethodPost, "/api/v1/identity/accounts", intent, admin, ticket)
	if recUser.Code != http.StatusOK {
		t.Fatalf("create user: status %d body %s", recUser.Code, recUser.Body.String())
	}
	var created api.PrincipalView
	if err := json.Unmarshal(recUser.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	password := "bob long enough password"
	credIntent := `{"password":"` + password + `"}`
	credTicket := coreReauthTicket(t, h, admin, api.ReauthOpIdentityCredentialReset, created.UID, credIntent)
	recCred := doCoreReauth(t, h, http.MethodPost,
		"/api/v1/identity/accounts/"+created.UID+"/credential", credIntent, admin, credTicket)
	if recCred.Code != http.StatusOK {
		t.Fatalf("establish credential: status %d body %s", recCred.Code, recCred.Body.String())
	}
	recLogin := doCore(t, h, http.MethodPost, "/api/v1/login",
		`{"loginName":"bob","password":"`+password+`"}`, nil)
	if recLogin.Code != http.StatusOK {
		t.Fatalf("bob login: status %d body %s", recLogin.Code, recLogin.Body.String())
	}
	bob := coreCookies(t, recLogin)

	m, _ := managerModules(t, h, bob)
	if m.Permitted {
		t.Fatalf("manager module permitted for a non-admin = %+v, want false", m)
	}
}
