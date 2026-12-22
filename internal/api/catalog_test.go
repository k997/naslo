package api

// catalog_test.go — catalog 面钉测(naslo-6xx.3):会话门、来源标注
// 词汇(同一界面展示来源;添加源请求没有 kind 字段——自封 Official 的
// 入口在协议面不存在)、安装向导(入口 URL 由请求 host 组装)、严格
// 解码与预算、typed 拒绝逐字透传。
//
// stub 全部本文件独立命名(bundle.go 同款纪律:不与并行改动中的既有
// 测试文件共享符号)。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const catalogTestSession = "catalog-session-token"

// catalogStubSessions 只认 catalogTestSession。
type catalogStubSessions struct{}

func (catalogStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == catalogTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "catalog-test: invalid session")
}

// catalogStubSurface 是 CatalogSurface 的可编程 stub:记录调用、按需
// 回 typed 拒绝。
type catalogStubSurface struct {
	sources       []CatalogSourceView
	addCalls      [][2]string // {name, url}
	addActors     []string
	removed       []string
	removeActors  []string
	entries       []CatalogEntryView
	entryLocales  []string
	installReqs   []CatalogInstallRequest
	installActors []string
	installRes    CatalogInstallResponse
	failWith      error
}

func (s *catalogStubSurface) ListSources(context.Context) ([]CatalogSourceView, error) {
	if s.failWith != nil {
		return nil, s.failWith
	}
	return s.sources, nil
}

func (s *catalogStubSurface) AddSource(_ context.Context, actorID, name, url string) (CatalogSourceView, error) {
	if s.failWith != nil {
		return CatalogSourceView{}, s.failWith
	}
	s.addCalls = append(s.addCalls, [2]string{name, url})
	s.addActors = append(s.addActors, actorID)
	return CatalogSourceView{UID: "appsrc-new", Name: name, Kind: "ThirdParty", URL: url,
		CreatedAt: jsonx.FormatTime(time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC))}, nil
}

func (s *catalogStubSurface) RemoveSource(_ context.Context, actorID, uid string) error {
	if s.failWith != nil {
		return s.failWith
	}
	s.removed = append(s.removed, uid)
	s.removeActors = append(s.removeActors, actorID)
	return nil
}

func (s *catalogStubSurface) ListEntries(_ context.Context, _, localePreference string) ([]CatalogEntryView, error) {
	if s.failWith != nil {
		return nil, s.failWith
	}
	s.entryLocales = append(s.entryLocales, localePreference)
	return s.entries, nil
}

func (s *catalogStubSurface) Install(_ context.Context, actorID string, req CatalogInstallRequest) (CatalogInstallResponse, error) {
	if s.failWith != nil {
		return CatalogInstallResponse{}, s.failWith
	}
	s.installReqs = append(s.installReqs, req)
	s.installActors = append(s.installActors, actorID)
	return s.installRes, nil
}

// catalogStubApps 是 CatalogAppsLister 的 stub。
type catalogStubApps struct {
	apps     []CatalogAppView
	failWith error
}

func (a *catalogStubApps) ListApps(context.Context) ([]CatalogAppView, error) {
	if a.failWith != nil {
		return nil, a.failWith
	}
	return a.apps, nil
}

func newCatalogServer(t *testing.T, surface CatalogSurface, apps CatalogAppsLister) *httptest.Server {
	t.Helper()
	svc, err := NewCatalogService(CatalogDeps{
		Catalog:   surface,
		Apps:      apps,
		Sessions:  catalogStubSessions{},
		Authorize: testAllowAdmin,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func catalogDo(t *testing.T, srv *httptest.Server, method, path, session, body string) *http.Response {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

type catalogEnvelope struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Details map[string]string `json:"details"`
	} `json:"error"`
}

func decodeCatalogEnvelope(t *testing.T, resp *http.Response) catalogEnvelope {
	t.Helper()
	var e catalogEnvelope
	if err := jsonx.DecodeStrict(readAllCatalog(t, resp), &e); err != nil {
		t.Fatalf("envelope decode: %v", err)
	}
	return e
}

func readAllCatalog(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	// fail loud(naslo-5omdh):读体错误不得与 EOF 同待遇——静默截断体会
	// 以解析失败或宽松断言仍绿,掩盖短体/连接掐断。
	buf, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return buf
}

func TestCatalogRequiresSession(t *testing.T) {
	srv := newCatalogServer(t, &catalogStubSurface{}, &catalogStubApps{})
	for _, path := range []string{"/api/v1/apps", "/api/v1/apps/catalog/sources"} {
		resp := catalogDo(t, srv, http.MethodGet, path, "", "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s without session = %d, want 401", path, resp.StatusCode)
		}
		if e := decodeCatalogEnvelope(t, resp); e.Error.Code != "UNAUTHORIZED" {
			t.Fatalf("code = %q, want UNAUTHORIZED", e.Error.Code)
		}
	}
	resp := catalogDo(t, srv, http.MethodGet, "/api/v1/apps/catalog/sources", "wrong-token", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token = %d, want 401", resp.StatusCode)
	}
}

func TestCatalogSourcesSameSurfaceAnnotation(t *testing.T) {
	// 官方与第三方在同一应答、同一列表,kind 只是随行的标注词。
	surface := &catalogStubSurface{sources: []CatalogSourceView{
		{UID: "appsrc-1", Name: "community", Kind: "ThirdParty", URL: "https://c.example/index.json", CreatedAt: "x"},
		{UID: "appsrc-2", Name: "naslo", Kind: "Official", URL: "https://o.example/index.json", CreatedAt: "y"},
	}}
	srv := newCatalogServer(t, surface, &catalogStubApps{})
	resp := catalogDo(t, srv, http.MethodGet, "/api/v1/apps/catalog/sources", catalogTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d, want 200", resp.StatusCode)
	}
	body := string(readAllCatalog(t, resp))
	// 顺序保持(stub 序);两类同场;无认证等级词汇。
	if !strings.Contains(body, `"kind":"ThirdParty"`) || !strings.Contains(body, `"kind":"Official"`) {
		t.Fatalf("kinds not annotated in the same list: %s", body)
	}
	if strings.Contains(strings.ToLower(body), "verified") || strings.Contains(strings.ToLower(body), "community-tier") {
		t.Fatalf("certification-tier vocabulary leaked into the surface: %s", body)
	}
	if strings.Index(body, `"name":"community"`) > strings.Index(body, `"name":"naslo"`) {
		t.Fatalf("list order not preserved: %s", body)
	}
}

func TestCatalogAddSourceHasNoKindField(t *testing.T) {
	surface := &catalogStubSurface{}
	srv := newCatalogServer(t, surface, &catalogStubApps{})

	// 请求体带 kind:422——来源标注不由调用方提供,协议面不存在自封
	// Official 的入口(严格解码 unknown field)。
	resp := catalogDo(t, srv, http.MethodPost, "/api/v1/apps/catalog/sources", catalogTestSession,
		`{"name":"x","url":"https://a.example/index.json","kind":"Official"}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("kind field = %d, want 422", resp.StatusCode)
	}
	if e := decodeCatalogEnvelope(t, resp); e.Error.Code != "SCHEMA_INVALID" {
		t.Fatalf("code = %q, want SCHEMA_INVALID", e.Error.Code)
	}
	if len(surface.addCalls) != 0 {
		t.Fatalf("refused request must not reach the domain: %+v", surface.addCalls)
	}

	// 正常添加:只带 name/url,标注词由域落(stub 回 ThirdParty)。
	resp = catalogDo(t, srv, http.MethodPost, "/api/v1/apps/catalog/sources", catalogTestSession,
		`{"name":"feed","url":"https://a.example/index.json"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add = %d, want 200: %s", resp.StatusCode, readAllCatalog(t, resp))
	}
	if len(surface.addCalls) != 1 || surface.addCalls[0] != [2]string{"feed", "https://a.example/index.json"} {
		t.Fatalf("add call = %+v", surface.addCalls)
	}
	if len(surface.addActors) != 1 || surface.addActors[0] != "u-admin" {
		t.Fatalf("add actor = %v, want authenticated principal u-admin", surface.addActors)
	}
	if !strings.Contains(string(readAllCatalog(t, resp)), `"kind":"ThirdParty"`) {
		t.Fatalf("user-added source must present ThirdParty annotation")
	}
}

func TestCatalogRemoveSourceTypedPassthrough(t *testing.T) {
	surface := &catalogStubSurface{}
	srv := newCatalogServer(t, surface, &catalogStubApps{})
	resp := catalogDo(t, srv, http.MethodDelete, "/api/v1/apps/catalog/sources/appsrc-1", catalogTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("remove = %d, want 200", resp.StatusCode)
	}
	if len(surface.removed) != 1 || surface.removed[0] != "appsrc-1" {
		t.Fatalf("removed = %+v", surface.removed)
	}
	if len(surface.removeActors) != 1 || surface.removeActors[0] != "u-admin" {
		t.Fatalf("remove actor = %v, want authenticated principal u-admin", surface.removeActors)
	}

	surface2 := &catalogStubSurface{failWith: errs.E(errs.CodeNotFound, "no such catalog source", "uid", "appsrc-x")}
	srv2 := newCatalogServer(t, surface2, &catalogStubApps{})
	resp = catalogDo(t, srv2, http.MethodDelete, "/api/v1/apps/catalog/sources/appsrc-x", catalogTestSession, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("typed refusal = %d, want 404", resp.StatusCode)
	}
	if e := decodeCatalogEnvelope(t, resp); e.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", e.Error.Code)
	}
}

func TestCatalogEntriesList(t *testing.T) {
	surface := &catalogStubSurface{entries: []CatalogEntryView{{
		ID: "alpha", Name: "Alpha", Description: "d", Version: "1.0.0",
		Thumbnail:   "https://assets.example/thumbnail.webp",
		Screenshots: []CatalogScreenshotView{{URL: "https://assets.example/screen.png", Alt: "An app screenshot"}},
		Compose:     "services:\n  a:\n    image: x\n",
		Params:      []CatalogParamView{{Name: "PORT", Default: "8080", Required: true}},
		Entry:       &CatalogEntryPointView{Scheme: "http", Port: 8080, Path: "/"},
	}}}
	srv := newCatalogServer(t, surface, &catalogStubApps{})
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/apps/catalog/sources/appsrc-1/entries", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: catalogTestSession})
	req.Header.Set("Accept-Language", "zh-CN, en;q=0.5")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("entries = %d, want 200", resp.StatusCode)
	}
	body := string(readAllCatalog(t, resp))
	for _, want := range []string{`"id":"alpha"`, `"compose":"services:\n  a:\n    image: x\n"`,
		`"required":true`, `"port":8080`, `"sourceUid":"appsrc-1"`,
		`"thumbnail":"https://assets.example/thumbnail.webp"`, `"alt":"An app screenshot"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("entries body missing %s: %s", want, body)
		}
	}
	if len(surface.entryLocales) != 1 || surface.entryLocales[0] != "zh-CN, en;q=0.5" {
		t.Fatalf("Accept-Language was not passed through to catalog domain: %v", surface.entryLocales)
	}
}

func TestCatalogInstallComposesEntryURL(t *testing.T) {
	surface := &catalogStubSurface{installRes: CatalogInstallResponse{
		App: CatalogAppView{UID: "app-1", Name: "Alpha", Kind: "Generic", Status: "Active",
			CreatedAt: "c", UpdatedAt: "u"},
		SourceKind: "ThirdParty",
		Entry:      &CatalogEntryPointView{Scheme: "http", Port: 18234, Path: "/"},
	}}
	srv := newCatalogServer(t, surface, &catalogStubApps{})

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/apps/catalog/install",
		strings.NewReader(`{"sourceUid":"appsrc-1","entryId":"alpha","params":{"PORT":"18234"}}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderIdempotencyKey, "k-entry-url")
	req.Header.Set("Accept-Language", "zh-CN")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: catalogTestSession})
	req.Host = "nas.example:8443"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("install = %d: %s", resp.StatusCode, readAllCatalog(t, resp))
	}
	body := string(readAllCatalog(t, resp))
	// 入口 URL:host 取请求 Host(去端口),scheme/port/path 来自条目
	// thin metadata。
	if !strings.Contains(body, `"entryUrl":"http://nas.example:18234/"`) {
		t.Fatalf("entry url not composed from request host: %s", body)
	}
	if len(surface.installReqs) != 1 || surface.installReqs[0].Params["PORT"] != "18234" || surface.installReqs[0].LocalePreference != "zh-CN" {
		t.Fatalf("install request not passed through: %+v", surface.installReqs)
	}
	if len(surface.installActors) != 1 || surface.installActors[0] != "u-admin" {
		t.Fatalf("install actor = %v, want authenticated principal u-admin", surface.installActors)
	}

	// IPv6 字面量 Host:补方括号。
	req2, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/apps/catalog/install",
		strings.NewReader(`{"sourceUid":"appsrc-1","entryId":"alpha"}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set(HeaderIdempotencyKey, "k-entry-url-v6")
	req2.AddCookie(&http.Cookie{Name: SessionCookieName, Value: catalogTestSession})
	req2.Host = "[::1]:8443"
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if !strings.Contains(string(readAllCatalog(t, resp2)), `"entryUrl":"http://[::1]:18234/"`) {
		t.Fatalf("ipv6 host not bracketed")
	}

	// 无入口声明:entryUrl/entry 如实省略。
	surface3 := &catalogStubSurface{installRes: CatalogInstallResponse{
		App: CatalogAppView{UID: "app-2", Name: "Zeta", Kind: "Generic", Status: "Active"},
	}}
	srv3 := newCatalogServer(t, surface3, &catalogStubApps{})
	resp3 := catalogDoKeyed(t, srv3, http.MethodPost, "/api/v1/apps/catalog/install", catalogTestSession,
		`{"sourceUid":"appsrc-1","entryId":"zeta"}`, "k-entry-url-3")
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("install3 = %d", resp3.StatusCode)
	}
	body3 := string(readAllCatalog(t, resp3))
	if strings.Contains(body3, "entryUrl") || strings.Contains(body3, `"entry"`) {
		t.Fatalf("absent entry must be omitted honestly: %s", body3)
	}
}

func TestCatalogInstallBodyBudget(t *testing.T) {
	surface := &catalogStubSurface{}
	srv := newCatalogServer(t, surface, &catalogStubApps{})
	big := `{"sourceUid":"s","entryId":"e","compose":"` + strings.Repeat("x", MaxCatalogInstallBodyBytes) + `"}`
	resp := catalogDoKeyed(t, srv, http.MethodPost, "/api/v1/apps/catalog/install", catalogTestSession, big, "k-budget")
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize install body = %d, want 413", resp.StatusCode)
	}
	if e := decodeCatalogEnvelope(t, resp); e.Error.Code != "PAYLOAD_TOO_LARGE" {
		t.Fatalf("code = %q, want PAYLOAD_TOO_LARGE", e.Error.Code)
	}
	if len(surface.installReqs) != 0 {
		t.Fatalf("refused body must not reach the domain")
	}
}

func TestCatalogAppsList(t *testing.T) {
	apps := &catalogStubApps{apps: []CatalogAppView{
		{UID: "app-1", Name: "Alpha", Kind: "Generic", Status: "Active", CreatedAt: "c", UpdatedAt: "u"},
	}}
	srv := newCatalogServer(t, &catalogStubSurface{}, apps)
	resp := catalogDo(t, srv, http.MethodGet, "/api/v1/apps", catalogTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apps = %d, want 200", resp.StatusCode)
	}
	body := string(readAllCatalog(t, resp))
	if !strings.Contains(body, `{"apps":[{"uid":"app-1","name":"Alpha","kind":"Generic","status":"Active"`) {
		t.Fatalf("apps projection unexpected: %s", body)
	}
}

func TestCatalogMethodNotAllowed(t *testing.T) {
	srv := newCatalogServer(t, &catalogStubSurface{}, &catalogStubApps{})
	resp := catalogDo(t, srv, http.MethodGet, "/api/v1/apps/catalog/install", catalogTestSession, "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET install = %d, want 405", resp.StatusCode)
	}
}

// 构造期 fail-closed:四个注入面缺一不可(缺会话门或角色门的 catalog 面不允许
// 存在)。
func TestCatalogServiceConstructionFailClosed(t *testing.T) {
	surface := &catalogStubSurface{}
	if _, err := NewCatalogService(CatalogDeps{Apps: &catalogStubApps{}, Sessions: catalogStubSessions{}}); err == nil {
		t.Fatal("missing catalog surface accepted")
	}
	if _, err := NewCatalogService(CatalogDeps{Catalog: surface, Sessions: catalogStubSessions{}}); err == nil {
		t.Fatal("missing app lister accepted")
	}
	if _, err := NewCatalogService(CatalogDeps{Catalog: surface, Apps: &catalogStubApps{}}); err == nil {
		t.Fatal("missing session resolver accepted")
	}
	if _, err := NewCatalogService(CatalogDeps{
		Catalog: surface, Apps: &catalogStubApps{}, Sessions: catalogStubSessions{},
	}); err == nil {
		t.Fatal("missing admin authorizer accepted")
	}
}

// catalogDoKeyed 是 catalogDo 的带头变体(幂等键钉测用;键只属
// Idempotency-Key 头,不属体——naslo-6p6)。
func catalogDoKeyed(t *testing.T, srv *httptest.Server, method, path, session, body, key string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set(HeaderIdempotencyKey, key)
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// TestCatalogAppsListSafeModeWordPin 钉安全模式开机门逐行 facts 的 wire
// 词形(naslo-0wjy,§13:514):标注行逐字携带 autostartWithheldBySafeMode
// (词形对齐 i3gp SafeModeAppFact 的 autostartPrevented 家族);未标注行
// 不出现该词(omitempty = 缺席即无断言,常态启动零 wire 变化——
// TestCatalogAppsList 的逐字节前缀钉同证)。
func TestCatalogAppsListSafeModeWordPin(t *testing.T) {
	apps := &catalogStubApps{apps: []CatalogAppView{
		{UID: "app-g", Name: "G", Kind: "Generic", Status: "Active", CreatedAt: "c", UpdatedAt: "u",
			AutostartWithheldBySafeMode: true},
		{UID: "app-e", Name: "E", Kind: "ExternalCompose", Status: "Active", CreatedAt: "c", UpdatedAt: "u"},
	}}
	srv := newCatalogServer(t, &catalogStubSurface{}, apps)
	resp := catalogDo(t, srv, http.MethodGet, "/api/v1/apps", catalogTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apps = %d, want 200", resp.StatusCode)
	}
	body := string(readAllCatalog(t, resp))
	if !strings.Contains(body, `"autostartWithheldBySafeMode":true`) {
		t.Fatalf("safe-mode hold word missing from the wire: %s", body)
	}
	if strings.Contains(body, `"autostartWithheldBySafeMode":false`) {
		t.Fatalf("unheld row must omit the word, not assert false: %s", body)
	}
}

// TestCatalogInstallIdempotencyGate 钉安装幂等键门(naslo-6p6,sync.go
// handleResolve 同一语义):
//   - 缺席 → 428 PRECONDITION_REQUIRED 信封逐字,面零接触;
//   - 超预算键(>200 字节)→ 422;
//   - 带键 → 键经传输专用字段逐字到面(绝不进 wire 体:体里带
//     idempotencyKey 段 422);
//   - 面 typed 拒绝(同键异形状 KEY_REUSED)逐字透传。
func TestCatalogInstallIdempotencyGate(t *testing.T) {
	surface := &catalogStubSurface{installRes: CatalogInstallResponse{
		App: CatalogAppView{UID: "app-1", Name: "Alpha", Kind: "Generic", Status: "Active",
			CreatedAt: "c", UpdatedAt: "u"},
		SourceKind: "ThirdParty",
	}}
	srv := newCatalogServer(t, surface, &catalogStubApps{})
	body := `{"sourceUid":"appsrc-1","entryId":"alpha"}`

	// 缺席键:428,面零接触。
	resp := catalogDo(t, srv, http.MethodPost, "/api/v1/apps/catalog/install", catalogTestSession, body)
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing key status = %d, want %d (body %s)", resp.StatusCode,
			errs.CodePreconditionRequired.HTTPStatus(), readAllCatalog(t, resp))
	}
	env := decodeCatalogEnvelope(t, resp)
	if env.Error.Code != "PRECONDITION_REQUIRED" ||
		env.Error.Message != "apps: install requires an Idempotency-Key header" ||
		env.Error.Details["field"] != HeaderIdempotencyKey {
		t.Fatalf("missing key envelope = %+v", env.Error)
	}
	if len(surface.installReqs) != 0 {
		t.Fatalf("missing key must not reach the surface, calls = %d", len(surface.installReqs))
	}

	// 超预算键:422,面零接触。
	resp = catalogDoKeyed(t, srv, http.MethodPost, "/api/v1/apps/catalog/install", catalogTestSession,
		body, strings.Repeat("k", 201))
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("oversized key status = %d, want 422", resp.StatusCode)
	}
	if env := decodeCatalogEnvelope(t, resp); env.Error.Message != "apps: Idempotency-Key must be at most 200 bytes" {
		t.Fatalf("oversized key envelope = %+v", env.Error)
	}
	if len(surface.installReqs) != 0 {
		t.Fatalf("oversized key must not reach the surface, calls = %d", len(surface.installReqs))
	}

	// 带键:200,键逐字转发;键在体内被严格解码拒绝(键只属头)。
	resp = catalogDoKeyed(t, srv, http.MethodPost, "/api/v1/apps/catalog/install", catalogTestSession, body, "k-1")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("keyed install status = %d (body %s)", resp.StatusCode, readAllCatalog(t, resp))
	}
	if len(surface.installReqs) != 1 || surface.installReqs[0].IdempotencyKey != "k-1" {
		t.Fatalf("key not forwarded verbatim: %+v", surface.installReqs)
	}
	resp = catalogDoKeyed(t, srv, http.MethodPost, "/api/v1/apps/catalog/install", catalogTestSession,
		`{"sourceUid":"appsrc-1","entryId":"alpha","idempotencyKey":"k-body"}`, "k-2")
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("body-borne key status = %d, want 422 (body %s)", resp.StatusCode, readAllCatalog(t, resp))
	}
	if len(surface.installReqs) != 1 {
		t.Fatalf("body-borne key must not reach the surface, calls = %d", len(surface.installReqs))
	}

	// 面 typed 拒绝(同键异形状)逐字透传。
	surface.failWith = errs.E(errs.CodeIdempotencyKeyReused,
		"apps-test: idempotency key was already used for a different catalog install request",
		"field", "Idempotency-Key")
	resp = catalogDoKeyed(t, srv, http.MethodPost, "/api/v1/apps/catalog/install", catalogTestSession, body, "k-3")
	if resp.StatusCode != errs.CodeIdempotencyKeyReused.HTTPStatus() {
		t.Fatalf("reused key status = %d, want %d", resp.StatusCode, errs.CodeIdempotencyKeyReused.HTTPStatus())
	}
	if env := decodeCatalogEnvelope(t, resp); env.Error.Code != "IDEMPOTENCY_KEY_REUSED" ||
		env.Error.Message != "apps-test: idempotency key was already used for a different catalog install request" {
		t.Fatalf("reused key envelope = %+v", env.Error)
	}
}
