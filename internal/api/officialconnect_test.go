package api

// officialconnect_test.go — 官方集成外部实例连接面的钉测(naslo-l52m,
// README §4.1 路径 a):会话门、admin 角色门(次序即语义)、请求形状门
// (必填三字段,拒绝只带字段名)、成功投影(201 信封)、typed 拒绝逐字透传、
// 构造期 fail-closed。
//
// stub 全部本文件独立命名(officialapps_test.go 同款纪律:不与并行改动
// 中的既有测试文件共享符号)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const officialConnectTestSession = "official-connect-session-token"

// officialConnectStubSessions 只认 officialConnectTestSession(管理员主体)。
type officialConnectStubSessions struct{}

func (officialConnectStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == officialConnectTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "official-connect-test: invalid session")
}

// officialConnectStubSurface 是 OfficialConnectSurface 的可编程 stub:记录
// 调用(请求投影)、按需回 typed 拒绝。
type officialConnectStubSurface struct {
	jellyfinReqs []OfficialConnectRequest
	immichReqs   []OfficialConnectRequest
	jellyfinRes  OfficialConnectView
	immichRes    OfficialConnectView
	officeReqs   []OfficeConnectRequest
	officeRes    OfficeConnectView
	officeStatus OfficeStatusView

	officeDisconnected int
	failWith           error
}

func (s *officialConnectStubSurface) ConnectJellyfin(_ context.Context, req OfficialConnectRequest) (OfficialConnectView, error) {
	if s.failWith != nil {
		return OfficialConnectView{}, s.failWith
	}
	s.jellyfinReqs = append(s.jellyfinReqs, req)
	return s.jellyfinRes, nil
}

func (s *officialConnectStubSurface) ConnectImmich(_ context.Context, req OfficialConnectRequest) (OfficialConnectView, error) {
	if s.failWith != nil {
		return OfficialConnectView{}, s.failWith
	}
	s.immichReqs = append(s.immichReqs, req)
	return s.immichRes, nil
}

func (s *officialConnectStubSurface) ConnectOnlyOffice(_ context.Context, req OfficeConnectRequest) (OfficeConnectView, error) {
	if s.failWith != nil {
		return OfficeConnectView{}, s.failWith
	}
	s.officeReqs = append(s.officeReqs, req)
	return s.officeRes, nil
}

func (s *officialConnectStubSurface) DisconnectOnlyOffice(_ context.Context) error {
	if s.failWith != nil {
		return s.failWith
	}
	s.officeDisconnected++
	return nil
}

func (s *officialConnectStubSurface) OnlyOfficeStatus(_ context.Context) (OfficeStatusView, error) {
	return s.officeStatus, nil
}

func newOfficialConnectServer(t *testing.T, surface OfficialConnectSurface, authorize OfficialConnectAuthorizer) *httptest.Server {
	t.Helper()
	svc, err := NewOfficialConnectService(OfficialConnectDeps{
		Surface:   surface,
		Sessions:  officialConnectStubSessions{},
		Authorize: authorize,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func officialConnectDo(t *testing.T, srv *httptest.Server, method, path, session, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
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

type officialConnectEnvelope struct {
	Instance struct {
		AppInstanceUID    string `json:"appInstanceUid"`
		BaseURL           string `json:"baseUrl"`
		BackendVersion    string `json:"backendVersion"`
		SupportedContract string `json:"supportedContract"`
	} `json:"instance"`
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Details map[string]string `json:"details"`
	} `json:"error"`
}

func decodeOfficialConnectEnvelope(t *testing.T, resp *http.Response) officialConnectEnvelope {
	t.Helper()
	var e officialConnectEnvelope
	if err := jsonx.DecodeStrict(readAllOfficial(t, resp), &e); err != nil {
		t.Fatalf("envelope decode: %v", err)
	}
	return e
}

func officialConnectStubView(kind string) OfficialConnectView {
	if kind == "jellyfin" {
		return OfficialConnectView{AppInstanceUID: "app-jellyfin-external",
			BaseURL: "http://naslo-host.invalid:8096", BackendVersion: "12.1.0",
			SupportedContract: "jellyfin-12.1"}
	}
	return OfficialConnectView{AppInstanceUID: "app-immich-external",
		BaseURL: "http://naslo-host.invalid:2283", BackendVersion: "3.2.4",
		SupportedContract: "immich-3.2"}
}

// 门钉:无会话 401(缺席词逐字),非 admin 403,坏令牌 401——次序即语义
// (角色门在路由注册期钉死,拒绝的请求不触达连接面)。
func TestOfficialConnectGates(t *testing.T) {
	surface := &officialConnectStubSurface{jellyfinRes: officialConnectStubView("jellyfin")}
	srv := newOfficialConnectServer(t, surface, testAllowAdmin)
	const body = `{"baseUrl":"http://naslo-host.invalid:8096","username":"operator","password":"s3cret"}`
	resp := officialConnectDo(t, srv, http.MethodPost, "/api/v1/integrations/jellyfin/connect", "", body)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", resp.StatusCode)
	}
	if e := decodeOfficialConnectEnvelope(t, resp); e.Error.Code != "UNAUTHORIZED" ||
		e.Error.Message != "integrations: session required" {
		t.Fatalf("401 envelope = %+v, want the integrations face word verbatim", e.Error)
	}
	resp = officialConnectDo(t, srv, http.MethodPost, "/api/v1/integrations/jellyfin/connect", "wrong-token", body)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token = %d, want 401", resp.StatusCode)
	}
	if len(surface.jellyfinReqs) != 0 {
		t.Fatalf("ungated requests must not reach the surface: %+v", surface.jellyfinReqs)
	}

	deny := func(SessionPrincipal) error {
		return errs.E(errs.CodePermissionDenied,
			"integrations: connecting an external official app instance requires the admin role", "principal", "u-admin")
	}
	srv2 := newOfficialConnectServer(t, surface, deny)
	resp = officialConnectDo(t, srv2, http.MethodPost, "/api/v1/integrations/jellyfin/connect", officialConnectTestSession, body)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin = %d, want 403", resp.StatusCode)
	}
	if e := decodeOfficialConnectEnvelope(t, resp); e.Error.Code != "PERMISSION_DENIED" {
		t.Fatalf("403 envelope = %+v", e.Error)
	}
	if len(surface.jellyfinReqs) != 0 {
		t.Fatalf("role-refused requests must not reach the surface: %+v", surface.jellyfinReqs)
	}
}

// 形状门:三字段必填、未知字段拒绝、超预算 413——拒绝不触达连接面,且
// 拒绝信封只带字段名(凭据绝不进错误)。
func TestOfficialConnectShapeGate(t *testing.T) {
	surface := &officialConnectStubSurface{jellyfinRes: officialConnectStubView("jellyfin")}
	srv := newOfficialConnectServer(t, surface, testAllowAdmin)
	for _, body := range []string{
		`{"username":"operator","password":"s3cret"}`,
		`{"baseUrl":"http://naslo-host.invalid:8096","password":"s3cret"}`,
		`{"baseUrl":"http://naslo-host.invalid:8096","username":"operator"}`,
		`{"baseUrl":"   ","username":"operator","password":"s3cret"}`,
		`{"baseUrl":"http://naslo-host.invalid:8096","username":"operator","password":"s3cret","kind":"Official"}`,
	} {
		resp := officialConnectDo(t, srv, http.MethodPost, "/api/v1/integrations/jellyfin/connect",
			officialConnectTestSession, body)
		if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
			t.Fatalf("body %s = %d, want 422", body, resp.StatusCode)
		}
		if e := decodeOfficialConnectEnvelope(t, resp); e.Error.Code != "SCHEMA_INVALID" {
			t.Fatalf("body %s envelope = %+v", e.Error, body)
		}
	}
	// 凭据纪律:拒绝信封的任何位置都不出现口令值。
	const withSecret = `{"baseUrl":"http://naslo-host.invalid:8096","username":"operator"}`
	resp := officialConnectDo(t, srv, http.MethodPost, "/api/v1/integrations/immich/connect",
		officialConnectTestSession, withSecret)
	raw := string(readAllOfficial(t, resp))
	if strings.Contains(raw, "s3cret") {
		t.Fatalf("refusal envelope leaked a credential value: %s", raw)
	}
	big := `{"baseUrl":"http://` + strings.Repeat("x", MaxOfficialConnectBodyBytes) + `","username":"operator","password":"s3cret"}`
	resp = officialConnectDo(t, srv, http.MethodPost, "/api/v1/integrations/jellyfin/connect",
		officialConnectTestSession, big)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize body = %d, want 413", resp.StatusCode)
	}
	if len(surface.jellyfinReqs) != 0 || len(surface.immichReqs) != 0 {
		t.Fatalf("refused bodies must not reach the surface: %+v %+v", surface.jellyfinReqs, surface.immichReqs)
	}
}

// 成功投影:201 + instance 信封;两个 kind 各自路由;请求投影逐字段(基址
// 原样交给域层归一,不在此发明形态)。
func TestOfficialConnectProjection(t *testing.T) {
	surface := &officialConnectStubSurface{
		jellyfinRes: officialConnectStubView("jellyfin"),
		immichRes:   officialConnectStubView("immich"),
	}
	srv := newOfficialConnectServer(t, surface, testAllowAdmin)
	resp := officialConnectDo(t, srv, http.MethodPost, "/api/v1/integrations/jellyfin/connect",
		officialConnectTestSession, `{"baseUrl":"http://naslo-host.invalid:8096/","username":"operator","password":"s3cret"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("jellyfin connect = %d, want 201", resp.StatusCode)
	}
	e := decodeOfficialConnectEnvelope(t, resp)
	if e.Instance.AppInstanceUID != "app-jellyfin-external" ||
		e.Instance.BaseURL != "http://naslo-host.invalid:8096" ||
		e.Instance.BackendVersion != "12.1.0" || e.Instance.SupportedContract != "jellyfin-12.1" {
		t.Fatalf("jellyfin projection = %+v", e.Instance)
	}
	if len(surface.jellyfinReqs) != 1 || surface.jellyfinReqs[0].BaseURL != "http://naslo-host.invalid:8096/" ||
		surface.jellyfinReqs[0].Username != "operator" || surface.jellyfinReqs[0].Password != "s3cret" {
		t.Fatalf("jellyfin surface call = %+v", surface.jellyfinReqs)
	}

	resp = officialConnectDo(t, srv, http.MethodPost, "/api/v1/integrations/immich/connect",
		officialConnectTestSession, `{"baseUrl":"http://naslo-host.invalid:2283","username":"operator@example.com","password":"s3cret"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("immich connect = %d, want 201", resp.StatusCode)
	}
	e = decodeOfficialConnectEnvelope(t, resp)
	if e.Instance.AppInstanceUID != "app-immich-external" || e.Instance.SupportedContract != "immich-3.2" {
		t.Fatalf("immich projection = %+v", e.Instance)
	}
	if len(surface.immichReqs) != 1 || surface.immichReqs[0].Username != "operator@example.com" {
		t.Fatalf("immich surface call = %+v", surface.immichReqs)
	}

	// 方法分派:GET 落 405。
	resp = officialConnectDo(t, srv, http.MethodGet, "/api/v1/integrations/jellyfin/connect",
		officialConnectTestSession, "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET connect = %d, want 405", resp.StatusCode)
	}
}

// typed 拒绝逐字透传(已登记/上游未初始化/契约外/非管理员都是域动词的
// typed 事实,本面不翻译、不折算)——九态词随 details 原样透传(媒体/相册
// 集成面的产品词汇,客户端逐字呈现)。
func TestOfficialConnectTypedPassthrough(t *testing.T) {
	surface := &officialConnectStubSurface{failWith: errs.E(errs.CodeDependencyBlocked,
		"jellyfin instance reports its startup wizard is not complete; finish the upstream setup (or install a managed instance through the Manager) before connecting",
		"mediaError", "backend_unavailable", "observed", "startupWizardCompleted=false")}
	srv := newOfficialConnectServer(t, surface, testAllowAdmin)
	resp := officialConnectDo(t, srv, http.MethodPost, "/api/v1/integrations/jellyfin/connect",
		officialConnectTestSession, `{"baseUrl":"http://naslo-host.invalid:8096","username":"operator","password":"s3cret"}`)
	if resp.StatusCode != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("typed refusal = %d, want %d", resp.StatusCode, errs.CodeDependencyBlocked.HTTPStatus())
	}
	e := decodeOfficialConnectEnvelope(t, resp)
	if e.Error.Code != "DEPENDENCY_BLOCKED" || !strings.Contains(e.Error.Message, "startup wizard is not complete") {
		t.Fatalf("refusal envelope = %+v, want the surface's typed words verbatim", e.Error)
	}
	if e.Error.Details["mediaError"] != "backend_unavailable" || e.Error.Details["observed"] != "startupWizardCompleted=false" {
		t.Fatalf("nine-state word and observation must ride the envelope verbatim: %+v", e.Error.Details)
	}
	// 已登记(恰好一个实例策略)同样逐字。
	registered := &officialConnectStubSurface{failWith: errs.E(errs.CodeAlreadyExists,
		"a jellyfin integration instance is already registered; the media product resolves exactly one instance, so connecting another one is refused",
		"registered", "1")}
	srv2 := newOfficialConnectServer(t, registered, testAllowAdmin)
	resp = officialConnectDo(t, srv2, http.MethodPost, "/api/v1/integrations/immich/connect",
		officialConnectTestSession, `{"baseUrl":"http://naslo-host.invalid:2283","username":"operator","password":"s3cret"}`)
	if resp.StatusCode != errs.CodeAlreadyExists.HTTPStatus() {
		t.Fatalf("registered refusal = %d, want %d", resp.StatusCode, errs.CodeAlreadyExists.HTTPStatus())
	}
	e = decodeOfficialConnectEnvelope(t, resp)
	if e.Error.Code != "ALREADY_EXISTS" || !strings.Contains(e.Error.Message, "already registered") {
		t.Fatalf("refusal envelope = %+v, want the surface's typed words verbatim", e.Error)
	}
}

// 构造期 fail-closed:三个注入面缺一不可。
func TestOfficialConnectConstructionFailClosed(t *testing.T) {
	surface := &officialConnectStubSurface{}
	if _, err := NewOfficialConnectService(OfficialConnectDeps{
		Sessions: officialConnectStubSessions{}, Authorize: testAllowAdmin,
	}); err == nil {
		t.Fatal("missing connect surface accepted")
	}
	if _, err := NewOfficialConnectService(OfficialConnectDeps{
		Surface: surface, Authorize: testAllowAdmin,
	}); err == nil {
		t.Fatal("missing session resolver accepted")
	}
	if _, err := NewOfficialConnectService(OfficialConnectDeps{
		Surface: surface, Sessions: officialConnectStubSessions{},
	}); err == nil {
		t.Fatal("missing admin authorizer accepted")
	}
}
