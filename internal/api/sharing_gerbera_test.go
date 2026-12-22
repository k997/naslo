package api

// Gerbera 产品面的传输形状钉测(naslo-lim.7):会话门、路由、typed 信封、
// 严格解码、投影透传(形状照 s3gateway_test 的面测裁剪)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

type fakeGerberaSurface struct {
	obs     GerberaObservationView
	obsErr  error
	plan    GerberaPlanReceiptView
	planErr error
	deploy  GerberaDeployReceiptView
	depErr  error

	lastUID   string
	lastPlan  GerberaPlanRequest
	lastActor string
}

func (f *fakeGerberaSurface) Observation(ctx context.Context, instanceUID string) (GerberaObservationView, error) {
	f.lastUID = instanceUID
	if f.obsErr != nil {
		return GerberaObservationView{}, f.obsErr
	}
	return f.obs, nil
}

func (f *fakeGerberaSurface) ApplyPlan(ctx context.Context, instanceUID string, req GerberaPlanRequest, actor string) (GerberaPlanReceiptView, error) {
	f.lastUID, f.lastPlan, f.lastActor = instanceUID, req, actor
	if f.planErr != nil {
		return GerberaPlanReceiptView{}, f.planErr
	}
	return f.plan, nil
}

func (f *fakeGerberaSurface) Deploy(ctx context.Context, instanceUID string, actor string) (GerberaDeployReceiptView, error) {
	f.lastUID, f.lastActor = instanceUID, actor
	if f.depErr != nil {
		return GerberaDeployReceiptView{}, f.depErr
	}
	return f.deploy, nil
}

func (f *fakeGerberaSurface) Stop(ctx context.Context, instanceUID string, actor string) (GerberaDeployReceiptView, error) {
	f.lastUID, f.lastActor = instanceUID, actor
	if f.depErr != nil {
		return GerberaDeployReceiptView{}, f.depErr
	}
	return f.deploy, nil
}

type fakeGerberaSessions struct{}

func (fakeGerberaSessions) ResolveSession(token string, now time.Time) (SessionPrincipal, error) {
	if token == "sess-ok" {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "no session")
}

func gerberaTestService(t *testing.T, surface *fakeGerberaSurface) *GerberaService {
	t.Helper()
	svc, err := NewGerberaService(GerberaDeps{AuditLifecycleRejection: discardLifecycleRejection,
		Surface:  surface,
		Sessions: fakeGerberaSessions{},
		// plan 角色门(naslo-89e3)放行:门语义在 admin_gate_test.go 钉,
		// 本文件的路由/形状/透传钉测只关心门后的面。
		Authorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestGerberaObservationRoute(t *testing.T) {
	surface := &fakeGerberaSurface{obs: GerberaObservationView{
		InstanceUID:   "pin-abcdefghijklmnopqrstuv",
		PlanPersisted: true,
		Availability:  "Available",
		Face:          &GerberaFaceProbeView{Outcome: "Served"},
	}}
	svc := gerberaTestService(t, surface)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sharing/gerbera/instances/pin-abcdefghijklmnopqrstuv/observation", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "sess-ok"})
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("observation must answer 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"planPersisted":true`) || !strings.Contains(rec.Body.String(), `"outcome":"Served"`) {
		t.Fatalf("the projection must carry the axes verbatim: %s", rec.Body.String())
	}
	if surface.lastUID != "pin-abcdefghijklmnopqrstuv" {
		t.Fatalf("the surface must receive the path uid, got %q", surface.lastUID)
	}
}

func TestGerberaSessionGate(t *testing.T) {
	svc := gerberaTestService(t, &fakeGerberaSurface{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sharing/gerbera/instances/pin-abcdefghijklmnopqrstuv/observation", nil)
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("a sessionless observation must 401, got %d", rec.Code)
	}
}

func TestGerberaTypedRefusalPassthrough(t *testing.T) {
	svc := gerberaTestService(t, &fakeGerberaSurface{
		depErr: errs.E(errs.CodeVersionConflict, "drift"),
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sharing/gerbera/instances/pin-abcdefghijklmnopqrstuv/deploy", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "sess-ok"})
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != errs.CodeVersionConflict.HTTPStatus() {
		t.Fatalf("typed refusals must pass through verbatim, got %d", rec.Code)
	}
}

func TestGerberaPlanStrictDecode(t *testing.T) {
	svc := gerberaTestService(t, &fakeGerberaSurface{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/sharing/gerbera/instances/pin-abcdefghijklmnopqrstuv/plan",
		strings.NewReader(`{"port": 49494, "unknownField": true}`))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "sess-ok"})
	req.Header.Set("Content-Type", "application/json")
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("an unknown field must be refused by the strict decode, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestGerberaPlanApplyCarriesSessionActor(naslo-i7ou.7):会话主体 UID 随
// 提交进 surface——它是 sharing.gerbera.plan_apply 审计行的 actor(§12;
// 装配层落账,network.apply 的装配缝同款)。
func TestGerberaPlanApplyCarriesSessionActor(t *testing.T) {
	surface := &fakeGerberaSurface{plan: GerberaPlanReceiptView{State: "applied", RestartPending: true}}
	svc := gerberaTestService(t, surface)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/sharing/gerbera/instances/pin-abcdefghijklmnopqrstuv/plan",
		strings.NewReader(`{"friendlyName":"naslo-media","port":49494,"image":"gerbera/gerbera@sha256:ae15b8ee665d929405c0e634064ad371c3884840a909e5bac96517848ababc32","sources":[]}`))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "sess-ok"})
	req.Header.Set("Content-Type", "application/json")
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan apply must answer 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if surface.lastActor != "usr-admin" {
		t.Fatalf("the session principal uid must reach the surface as the audit actor, got %q", surface.lastActor)
	}
}

func TestGerberaSurfaceRequired(t *testing.T) {
	if _, err := NewGerberaService(GerberaDeps{AuditLifecycleRejection: discardLifecycleRejection, Sessions: fakeGerberaSessions{}}); err == nil {
		t.Fatal("a nil surface must be refused at construction")
	}
	if _, err := NewGerberaService(GerberaDeps{AuditLifecycleRejection: discardLifecycleRejection, Surface: &fakeGerberaSurface{}}); err == nil {
		t.Fatal("a nil session resolver must be refused at construction")
	}
	// naslo-89e3:plan 角色门是构造期必填(fail-open 禁止)。
	if _, err := NewGerberaService(GerberaDeps{AuditLifecycleRejection: discardLifecycleRejection, Surface: &fakeGerberaSurface{}, Sessions: fakeGerberaSessions{}}); err == nil {
		t.Fatal("a nil plan authorizer must be refused at construction")
	}
}

func TestGerberaMethodNotAllowed(t *testing.T) {
	svc := gerberaTestService(t, &fakeGerberaSurface{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/sharing/gerbera/instances/pin-abcdefghijklmnopqrstuv/observation", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "sess-ok"})
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("an unregistered method must 405, got %d", rec.Code)
	}
}

// TestGerberaLifecycleFacesTransmitPrincipal(naslo-3erh):deploy/stop 动作面
// 把会话主体 UID 透传 surface——审计 actor 缝(ApplyPlan 的 actor 透传同
// 姿势)。此前 handleDeploy/handleStop 形参丢弃 principal。
func TestGerberaLifecycleFacesTransmitPrincipal(t *testing.T) {
	surface := &fakeGerberaSurface{}
	svc := gerberaTestService(t, surface)
	for _, verb := range []string{"deploy", "stop"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sharing/gerbera/instances/pin-abcdefghijklmnopqrstuv/"+verb, nil)
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "sess-ok"})
		svc.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s must answer 200, got %d: %s", verb, rec.Code, rec.Body.String())
		}
		if surface.lastActor != "usr-admin" {
			t.Fatalf("%s reached the surface with actor %q, want the session principal UID (audit actor seam)", verb, surface.lastActor)
		}
	}
}
