package api

// nativesvc_test.go — 原生服务 HTTP 面钉测：路由挂载与方法语义（405）、
// 会话门（401）、严格解码（422）、域 typed 拒绝逐字透传（404/403/409）、
// 空集列归一（[] 不是 null）。域面用替身 surface（域逻辑钉测在
// internal/providers/native；本面只钉投影与传输形状）。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

type fakeNativeSurface struct {
	list      []NativeServiceView
	regView   NativeServiceView
	state     NativeServiceStateView
	control   NativeServiceControlView
	impact    NativeServiceImpactView
	retire    NativeServiceRetireView
	err       error
	lastUnit  string
	lastBin   string
	lastAct   string
	lastScp   []string
	lastActor string
}

func (f *fakeNativeSurface) ListServices(context.Context) ([]NativeServiceView, error) {
	return f.list, f.err
}
func (f *fakeNativeSurface) RegisterService(_ context.Context, actorID, unit, binary string) (NativeServiceView, error) {
	f.lastActor, f.lastUnit, f.lastBin = actorID, unit, binary
	return f.regView, f.err
}
func (f *fakeNativeSurface) ServiceState(_ context.Context, uid string) (NativeServiceStateView, error) {
	f.state.UID = uid
	return f.state, f.err
}
func (f *fakeNativeSurface) StartService(_ context.Context, actorID, uid string) (NativeServiceControlView, error) {
	f.lastActor = actorID
	return f.control, f.err
}
func (f *fakeNativeSurface) StopService(_ context.Context, actorID, uid string) (NativeServiceControlView, error) {
	f.lastActor = actorID
	return f.control, f.err
}
func (f *fakeNativeSurface) ServiceImpact(_ context.Context, uid, action string) (NativeServiceImpactView, error) {
	f.impact.InstanceUID, f.lastAct = uid, action
	return f.impact, f.err
}

func (f *fakeNativeSurface) RetireService(_ context.Context, actorID, _ string) (NativeServiceRetireView, error) {
	f.lastActor = actorID
	return f.retire, f.err
}

const nativeTestSession = "native-session-token"

// nativeStubSessions 只认 nativeTestSession（apps 测试同一姿势）。
type nativeStubSessions struct{}

func (nativeStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == nativeTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "native-test: invalid session")
}

func nativeTestService(t *testing.T, surf *fakeNativeSurface) (*NativeServicesService, http.Handler) {
	t.Helper()
	svc, err := NewNativeServicesService(NativeServicesDeps{AuditLifecycleRejection: discardLifecycleRejection,
		Surface:   surf,
		Sessions:  nativeStubSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, svc.Handler()
}

func nativeDo(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: nativeTestSession})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// TestNativeServicesRoutesAndGates:九条路由 + 会话门/形状门的传输纪律。
func TestNativeServicesRoutesAndGates(t *testing.T) {
	surf := &fakeNativeSurface{}
	_, h := nativeTestService(t, surf)

	// 无会话一律 401（会话门在域面之前）。
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/services"},
		{"POST", "/api/v1/services"},
		{"GET", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa"},
		{"DELETE", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa"},
		{"POST", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa/start"},
		{"POST", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa/stop"},
		{"GET", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa/impact?action=process.start"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without session = %d, want 401", tc.method, tc.path, w.Code)
		}
	}

	// 方法语义：面内 mux 未注册的方法一律 405。
	if w := nativeDo(t, h, "PUT", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa", "{}"); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT state = %d, want 405", w.Code)
	}

	// impact 缺 action 查询参数 = 传输形状缺口（422 本面）。
	if w := nativeDo(t, h, "GET", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa/impact", ""); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("impact without action = %d, want 422", w.Code)
	}

	// 严格解码：未知字段/坏 JSON 422。
	for _, body := range []string{`{"unit":"x.service","extra":1}`, `not-json`} {
		if w := nativeDo(t, h, "POST", "/api/v1/services", body); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("register body %s = %d, want 422", body, w.Code)
		}
	}

	// 域 typed 拒绝逐字透传：unit 不在宿主上 = NOT_FOUND。
	surf.err = errs.E(errs.CodeNotFound, "no service unit file for gone.service exists on this host")
	if w := nativeDo(t, h, "POST", "/api/v1/services", `{"unit":"gone.service"}`); w.Code != http.StatusNotFound {
		t.Fatalf("typed NOT_FOUND passthrough = %d, want 404", w.Code)
	}
	// 通道缺席 = DEPENDENCY_BLOCKED 409。
	surf.err = errs.E(errs.CodeDependencyBlocked, "cannot observe")
	if w := nativeDo(t, h, "POST", "/api/v1/services", `{"unit":"gone.service"}`); w.Code != http.StatusConflict {
		t.Fatalf("typed DEPENDENCY_BLOCKED passthrough = %d, want 409", w.Code)
	}
	surf.err = nil
}

// TestNativeServicesProjection:投影形状——空集列归一 []、请求体逐字达
// 域面、回执逐字段搬运。
func TestNativeServicesProjection(t *testing.T) {
	surf := &fakeNativeSurface{}
	_, h := nativeTestService(t, surf)

	// 登记请求体逐字达域面；登记视图逐字段搬运。
	surf.regView = NativeServiceView{
		UID: "pin-aaaaaaaaaaaaaaaaaaaaaa", Unit: "mpd.service", Binary: "/usr/bin/mpd",
		IdentityState: "Confirmed", Creation: "External",
		CreatedAt: "t", UpdatedAt: "t",
	}
	w := nativeDo(t, h, "POST", "/api/v1/services", `{"unit":"mpd.service","binary":"/usr/bin/mpd"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("register = %d: %s", w.Code, w.Body.String())
	}
	if surf.lastUnit != "mpd.service" || surf.lastBin != "/usr/bin/mpd" {
		t.Fatalf("register body reached the surface as (%q,%q)", surf.lastUnit, surf.lastBin)
	}
	if surf.lastActor != "u-admin" {
		t.Fatalf("register actor = %q, want the session principal UID (audit actor seam)", surf.lastActor)
	}
	var reg NativeServiceView
	if err := json.Unmarshal(w.Body.Bytes(), &reg); err != nil {
		t.Fatal(err)
	}
	if reg.Unit != "mpd.service" || reg.Binary != "/usr/bin/mpd" || reg.IdentityState != "Confirmed" {
		t.Fatalf("register view = %+v", reg)
	}

	// 状态观察投影：词事实逐字段。
	surf.state = NativeServiceStateView{
		UID: "pin-aaaaaaaaaaaaaaaaaaaaaa", Unit: "mpd.service",
		Active:  NativeServiceStateWord{Word: "active", Known: true},
		Enabled: NativeServiceStateWord{Word: "disabled", Known: true},
	}
	w = nativeDo(t, h, "GET", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa", "")
	var st NativeServiceStateView
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Active.Word != "active" || !st.Active.Known || st.Enabled.Word != "disabled" {
		t.Fatalf("state view = %+v", st)
	}

	// 影响面：空集列归一 []（wire 上不是 null）；action 逐字达域面。
	surf.impact = NativeServiceImpactView{InstanceUID: "pin-aaaaaaaaaaaaaaaaaaaaaa", Provider: "nativesvc", Action: "process.start"}
	w = nativeDo(t, h, "GET", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa/impact?action=process.start", "")
	var imp NativeServiceImpactView
	if err := json.Unmarshal(w.Body.Bytes(), &imp); err != nil {
		t.Fatal(err)
	}
	if imp.Affected == nil {
		t.Fatalf("impact view carries null lists: %+v", imp)
	}
	if surf.lastAct != "process.start" {
		t.Fatalf("impact action = %q", surf.lastAct)
	}

	// 撤权回执投影。
	surf.retire = NativeServiceRetireView{UID: "pin-aaaaaaaaaaaaaaaaaaaaaa", Unit: "mpd.service", RowExisted: true, RecordRemoved: true}
	w = nativeDo(t, h, "DELETE", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa", "")
	var rr NativeServiceRetireView
	if err := json.Unmarshal(w.Body.Bytes(), &rr); err != nil {
		t.Fatal(err)
	}
	if !rr.RowExisted || !rr.RecordRemoved || rr.Unit != "mpd.service" {
		t.Fatalf("retire view = %+v", rr)
	}

	// 列表空集如实 []。
	surf.list = nil
	w = nativeDo(t, h, "GET", "/api/v1/services", "")
	if !strings.Contains(w.Body.String(), "[]") {
		t.Fatalf("empty list = %s, want []", w.Body.String())
	}
}

// TestNativeServicesSurfaceRequired:域面/会话门/角色门缺席拒绝构造（fail fast）。
func TestNativeServicesSurfaceRequired(t *testing.T) {
	if _, err := NewNativeServicesService(NativeServicesDeps{AuditLifecycleRejection: discardLifecycleRejection, Sessions: nativeStubSessions{}}); err == nil {
		t.Fatal("nil surface must refuse construction")
	}
	if _, err := NewNativeServicesService(NativeServicesDeps{AuditLifecycleRejection: discardLifecycleRejection, Surface: &fakeNativeSurface{}}); err == nil {
		t.Fatal("nil session resolver must refuse construction")
	}
	if _, err := NewNativeServicesService(NativeServicesDeps{AuditLifecycleRejection: discardLifecycleRejection, Surface: &fakeNativeSurface{}, Sessions: nativeStubSessions{}}); err == nil {
		t.Fatal("nil authorizer must refuse construction")
	}
}

// TestNativeServicesActionFacesTransmitPrincipal(naslo-3erh):启停动作面把
// 会话主体 UID 透传 surface——与 register/retire 的审计 actor 缝同姿势。
// 此前 handleStart/handleStop 形参丢弃 principal,
// 主体到不了任何审计缝。
func TestNativeServicesActionFacesTransmitPrincipal(t *testing.T) {
	surf := &fakeNativeSurface{}
	_, h := nativeTestService(t, surf)
	for _, verb := range []string{"start", "stop"} {
		if w := nativeDo(t, h, "POST", "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa/"+verb, ""); w.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", verb, w.Code, w.Body.String())
		}
		if surf.lastActor != "u-admin" {
			t.Fatalf("%s reached the surface with actor %q, want the session principal UID (audit actor seam)", verb, surf.lastActor)
		}
	}
}
