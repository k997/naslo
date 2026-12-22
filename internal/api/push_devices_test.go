package api

// push_devices_test.go — 推送设备自助面钉测(naslo-uty.10):会话门 401
// 信封逐字;列表/注册信封逐字(canonical JSON、空集 [] 不是 null);
// 自助面身份钉死——principal 恒取会话 UID,请求体带 principal/id 等
// 越权字段一律 unknown-field 422;域 typed 拒绝逐字透传(SCHEMA_INVALID
// 422、NOT_FOUND 404);严格解码(unknown field/空体 422、预算 413、
// Content-Type 415);DELETE 204;路由 405;构造 fail-closed。
// stub 全部本文件独立命名(与并行改动文件零共享符号)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

const (
	pushDevicesTestSession = "push-devices-test-session"
	pushDevicesTestNow     = "2026-10-05T12:00:00.000000000Z"
	pushDevicesTestID      = "pd-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h" // 25 字符(铸 id 形状)
)

// fakePushDeviceSessions 只认 pushDevicesTestSession,UID 恒 usr-admin。
type fakePushDeviceSessions struct{}

func (fakePushDeviceSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == pushDevicesTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "push-devices-test: invalid session")
}

// fakePushDeviceStore 记录收到的 (principal, spec),回放预置设备/错误。
type fakePushDeviceStore struct {
	mu          sync.Mutex
	devices     []PushDevice
	registered  []fakePushDeviceCall
	deregister  []fakePushDeviceDereg
	listErr     error
	registerErr error
	deregErr    error
}

type fakePushDeviceCall struct {
	principal string
	spec      PushDeviceSpec
}

type fakePushDeviceDereg struct {
	principal string
	id        string
}

func (f *fakePushDeviceStore) ListPushDevices(context.Context, string) ([]PushDevice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.devices, nil
}

func (f *fakePushDeviceStore) RegisterPushDevice(_ context.Context, principal string, spec PushDeviceSpec) (PushDevice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.registerErr != nil {
		return PushDevice{}, f.registerErr
	}
	f.registered = append(f.registered, fakePushDeviceCall{principal: principal, spec: spec})
	return PushDevice{
		ID: pushDevicesTestID, Principal: principal,
		Token: spec.Token, Label: spec.Label,
		CreatedAt: pushDevicesTestNow, UpdatedAt: pushDevicesTestNow,
	}, nil
}

func (f *fakePushDeviceStore) DeregisterPushDevice(_ context.Context, principal, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deregErr != nil {
		return f.deregErr
	}
	f.deregister = append(f.deregister, fakePushDeviceDereg{principal: principal, id: id})
	return nil
}

type pushDevicesFixture struct {
	svc   *PushDevicesService
	store *fakePushDeviceStore
}

func newPushDevicesFixture(t *testing.T) *pushDevicesFixture {
	t.Helper()
	f := &pushDevicesFixture{store: &fakePushDeviceStore{}}
	svc, err := NewPushDevicesService(PushDevicesDeps{
		Store:    f.store,
		Sessions: fakePushDeviceSessions{},
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, pushDevicesTestNow)
			return n
		},
	})
	if err != nil {
		t.Fatalf("push devices service: %v", err)
	}
	f.svc = svc
	return f
}

func (f *pushDevicesFixture) do(t *testing.T, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.svc.Handler().ServeHTTP(rec, req)
	return rec
}

func pushDevicesSessionCookies() []*http.Cookie {
	return []*http.Cookie{{Name: SessionCookieName, Value: pushDevicesTestSession}}
}

func pushDevicesEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// TestPushDevicesRequiresSession 钉会话门:GET/POST/DELETE 无 cookie →
// 401 信封逐字;无效会话 → 解析器 typed 401 逐字透传。
func TestPushDevicesRequiresSession(t *testing.T) {
	f := newPushDevicesFixture(t)

	for _, tc := range []struct {
		name, method, path string
	}{
		{"list", http.MethodGet, "/api/v1/push-devices"},
		{"register", http.MethodPost, "/api/v1/push-devices"},
		{"deregister", http.MethodDelete, "/api/v1/push-devices/" + pushDevicesTestID},
	} {
		rec := f.do(t, tc.method, tc.path, "", nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: no-session status = %d, want 401 (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		env := pushDevicesEnvelope(t, rec)
		if env.Code != errs.CodeUnauthorized || env.Message != "push devices: session required" {
			t.Fatalf("%s: envelope = %v/%v, want UNAUTHORIZED verbatim", tc.name, env.Code, env.Message)
		}
	}

	rec := f.do(t, http.MethodGet, "/api/v1/push-devices", "",
		[]*http.Cookie{{Name: SessionCookieName, Value: "bogus"}}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid session status = %d, want 401", rec.Code)
	}
	if env := pushDevicesEnvelope(t, rec); env.Message != "push-devices-test: invalid session" {
		t.Fatalf("invalid session message = %q, want verbatim passthrough", env.Message)
	}
}

// TestPushDevicesListEnvelopeVerbatim 钉列表信封逐字:canonical JSON
// 全文(字段声明序、principal 回显、时间布局);空集 [] 不是 null。
func TestPushDevicesListEnvelopeVerbatim(t *testing.T) {
	f := newPushDevicesFixture(t)
	f.store.devices = []PushDevice{{
		ID: pushDevicesTestID, Principal: "usr-admin",
		Token: "fcm-token-abc", Label: "Phone",
		CreatedAt: "2026-10-05T08:00:00.000000000Z",
		UpdatedAt: "2026-10-05T08:00:00.000000000Z",
	}}
	rec := f.do(t, http.MethodGet, "/api/v1/push-devices", "", pushDevicesSessionCookies(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"devices":[{"id":"pd-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h","principal":"usr-admin",` +
		`"token":"fcm-token-abc","label":"Phone",` +
		`"createdAt":"2026-10-05T08:00:00.000000000Z",` +
		`"updatedAt":"2026-10-05T08:00:00.000000000Z"}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("list body =\n%s\nwant\n%s", got, want)
	}

	f.store.devices = nil
	rec = f.do(t, http.MethodGet, "/api/v1/push-devices", "", pushDevicesSessionCookies(), nil)
	if got := rec.Body.String(); got != `{"devices":[]}` {
		t.Fatalf("empty list body = %s, want devices:[] not null", got)
	}
}

// TestPushDevicesRegisterIdentityFromSession 钉自助面核心契约:201 +
// 投影逐字;spec 逐字到达域面;principal 恒取会话 UID;请求体里任何
// 身份/服务端铸造字段(principal/id/createdAt)都是 unknown field 422
// ——transport 不收伪造身份。
func TestPushDevicesRegisterIdentityFromSession(t *testing.T) {
	f := newPushDevicesFixture(t)
	body := `{"token":"fcm-token-abc","label":"Phone"}`
	rec := f.do(t, http.MethodPost, "/api/v1/push-devices", body,
		pushDevicesSessionCookies(), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"id":"pd-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h","principal":"usr-admin",` +
		`"token":"fcm-token-abc","label":"Phone",` +
		`"createdAt":"2026-10-05T12:00:00.000000000Z",` +
		`"updatedAt":"2026-10-05T12:00:00.000000000Z"}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("register body =\n%s\nwant\n%s", got, want)
	}
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	if len(f.store.registered) != 1 {
		t.Fatalf("spec not forwarded: %+v", f.store.registered)
	}
	got := f.store.registered[0]
	if got.principal != "usr-admin" {
		t.Fatalf("principal = %q, want session UID usr-admin verbatim", got.principal)
	}
	if got.spec.Token != "fcm-token-abc" || got.spec.Label != "Phone" {
		t.Fatalf("spec forwarded = %+v, want verbatim", got.spec)
	}

	// 越权字段一律拒绝:身份由会话裁决,不在请求体。
	for _, forged := range []string{
		`{"token":"t","label":"l","principal":"usr-victim"}`,
		`{"token":"t","label":"l","id":"pd-Zz2Bb3Cc4Dd5Ee6Ff7Gg8h"}`,
		`{"token":"t","label":"l","createdAt":"2020-01-01T00:00:00.000000000Z"}`,
	} {
		rec := f.do(t, http.MethodPost, "/api/v1/push-devices", forged,
			pushDevicesSessionCookies(), map[string]string{"Content-Type": "application/json"})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("forged field %s: status = %d, want 422", forged, rec.Code)
		}
	}
}

// TestPushDevicesStrictDecode 钉严格解码:空体/unknown field → 422
// SCHEMA_INVALID,预算 413,Content-Type 415——全部零触达 store。
func TestPushDevicesStrictDecode(t *testing.T) {
	f := newPushDevicesFixture(t)
	jsonHeader := map[string]string{"Content-Type": "application/json"}

	cases := []struct {
		name       string
		body       string
		headers    map[string]string
		wantStatus int
		wantCode   errs.Code
	}{
		{"empty body", "", jsonHeader, 422, errs.CodeSchemaInvalid},
		{"trailing garbage", `{"token":"t"}{}`, jsonHeader, 422, errs.CodeSchemaInvalid},
		{"over budget", `{"token":"` + strings.Repeat("t", 6000) + `"}`, jsonHeader, 413, errs.CodePayloadTooLarge},
		{"wrong content type", `{"token":"t"}`, map[string]string{"Content-Type": "text/plain"}, 415, errs.CodeUnsupportedMediaType},
	}
	for _, tc := range cases {
		rec := f.do(t, http.MethodPost, "/api/v1/push-devices", tc.body, pushDevicesSessionCookies(), tc.headers)
		if rec.Code != tc.wantStatus {
			t.Errorf("%s: status = %d, want %d (body %s)", tc.name, rec.Code, tc.wantStatus, rec.Body.String())
		}
		if env := pushDevicesEnvelope(t, rec); env.Code != tc.wantCode {
			t.Errorf("%s: envelope code = %v, want %v", tc.name, env.Code, tc.wantCode)
		}
	}
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	if len(f.store.registered) != 0 {
		t.Fatalf("shape refusals reached the store: %+v", f.store.registered)
	}
}

// TestPushDevicesDomainRefusalPassthrough 钉 typed 拒绝逐字透传:
// SCHEMA_INVALID 422(形状违规)与 NOT_FOUND 404(未知 id/越权注销,
// 二者在域里同一回答,api 零复制)。
func TestPushDevicesDomainRefusalPassthrough(t *testing.T) {
	f := newPushDevicesFixture(t)
	f.store.registerErr = errs.E(errs.CodeSchemaInvalid,
		"notify: device registration rejected: token is required")
	rec := f.do(t, http.MethodPost, "/api/v1/push-devices", `{"token":"","label":""}`,
		pushDevicesSessionCookies(), map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("register status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if env := pushDevicesEnvelope(t, rec); env.Message != "notify: device registration rejected: token is required" {
		t.Fatalf("register message = %q, want verbatim domain refusal", env.Message)
	}

	f.store.deregErr = errs.E(errs.CodeNotFound,
		"notify: push device not found for this principal", "id", pushDevicesTestID)
	rec = f.do(t, http.MethodDelete, "/api/v1/push-devices/"+pushDevicesTestID, "",
		pushDevicesSessionCookies(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("deregister status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
	}
	env := pushDevicesEnvelope(t, rec)
	if env.Message != "notify: push device not found for this principal" {
		t.Fatalf("deregister message = %q, want verbatim domain refusal", env.Message)
	}
	if env.Details["id"] != pushDevicesTestID {
		t.Fatalf("deregister details = %v, want id verbatim", env.Details)
	}
}

// TestPushDevicesDeregisterScoped 钉注销转发的 principal 是会话 UID
// (principal-scoped DELETE 的传输半边;越权与未知同答案由域裁决)。
func TestPushDevicesDeregisterScoped(t *testing.T) {
	f := newPushDevicesFixture(t)
	rec := f.do(t, http.MethodDelete, "/api/v1/push-devices/"+pushDevicesTestID, "",
		pushDevicesSessionCookies(), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("deregister status = %d, want 204", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("204 must carry no body, got %q", rec.Body.String())
	}
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	if len(f.store.deregister) != 1 || f.store.deregister[0].principal != "usr-admin" ||
		f.store.deregister[0].id != pushDevicesTestID {
		t.Fatalf("deregister forwarded = %+v, want (usr-admin, %s)", f.store.deregister, pushDevicesTestID)
	}
}

// TestPushDevicesMethodRouting 钉未注册方法 405(ServeMux 方法模式)。
func TestPushDevicesMethodRouting(t *testing.T) {
	f := newPushDevicesFixture(t)
	rec := f.do(t, http.MethodPut, "/api/v1/push-devices", "", pushDevicesSessionCookies(), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT status = %d, want 405", rec.Code)
	}
}

// TestPushDevicesFailClosed 钉构造期依赖门:缺 store/缺 sessions 直接
// 装配失败,不产出裸奔面。
func TestPushDevicesFailClosed(t *testing.T) {
	if _, err := NewPushDevicesService(PushDevicesDeps{Sessions: fakePushDeviceSessions{}}); err == nil {
		t.Error("missing store must fail construction")
	}
	if _, err := NewPushDevicesService(PushDevicesDeps{Store: &fakePushDeviceStore{}}); err == nil {
		t.Error("missing sessions must fail construction")
	}
}
