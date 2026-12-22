package api

// s3gateway_test.go — S3 网关面钉测(naslo-ppx;network_test.go 同姿势,
// stub 本文件独立命名,与并行改动文件零共享符号):会话门 401 信封、
// typed 拒绝逐字透传(基线漂移 409/未授权 403/未知实例 404)、严格解码
// (unknown field 422、预算 413、Content-Type 415)、路由 405、构造
// fail-closed、首落盘前观察不发明证据。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

const s3gatewayTestSession = "s3gateway-test-session"

// fakeS3GatewaySessions 只认 s3gatewayTestSession。
type fakeS3GatewaySessions struct{}

func (fakeS3GatewaySessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == s3gatewayTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "s3gateway-test: invalid session")
}

// fakeS3GatewaySurface 回放预置视图与 typed 错误,并记录提交体。
type fakeS3GatewaySurface struct {
	obs       S3GatewayObservationView
	obsErr    error
	receipt   S3GatewayPlanReceiptView
	applyErr  error
	applied   []S3GatewayPlanRequest
	lastActor string
}

func (f *fakeS3GatewaySurface) Observation(context.Context, string) (S3GatewayObservationView, error) {
	return f.obs, f.obsErr
}

func (f *fakeS3GatewaySurface) ApplyPlan(_ context.Context, _ string, req S3GatewayPlanRequest, actor string) (S3GatewayPlanReceiptView, error) {
	f.applied = append(f.applied, req)
	f.lastActor = actor
	return f.receipt, f.applyErr
}

func newS3GatewayTestService(t *testing.T, surface S3GatewaySurface) (*S3GatewayService, *fakeS3GatewaySessions) {
	t.Helper()
	svc, err := NewS3GatewayService(S3GatewayDeps{
		Surface:  surface,
		Sessions: fakeS3GatewaySessions{},
		// 本文件的钉测不测角色门:放行门(naslo-guj1 的门钉在
		// admin_gate_test.go TestT80S3GatewayPlanAdminGate)。
		Authorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return svc, &fakeS3GatewaySessions{}
}

func s3GatewayGet(t *testing.T, h http.Handler, path, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestS3GatewayObservationHonestBeforeFirstLanding(t *testing.T) {
	surface := &fakeS3GatewaySurface{obs: S3GatewayObservationView{
		InstanceUID:   "pin-abc",
		PlanPersisted: false,
		Detail:        "no serving plan is persisted for this instance (first landing); nothing has been rendered, launched or observed",
	}}
	svc, _ := newS3GatewayTestService(t, surface)
	rec := s3GatewayGet(t, svc.Handler(), "/api/v1/sharing/s3gateway/instances/pin-abc/observation", s3gatewayTestSession)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
	}
	for _, want := range []string{`"planPersisted":false`, `"instanceUid":"pin-abc"`, `"detail":`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("body lacks %s:\n%s", want, rec.Body)
		}
	}
	if strings.Contains(rec.Body.String(), `"evidence":`) {
		t.Fatal("a first-landing observation must not invent evidence")
	}
	// 无会话:401 信封。
	rec = s3GatewayGet(t, svc.Handler(), "/api/v1/sharing/s3gateway/instances/pin-abc/observation", "")
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"code":"UNAUTHORIZED"`) {
		t.Fatalf("unauthenticated status = %d body=%s", rec.Code, rec.Body)
	}
}

func TestS3GatewayPlanApplyTypedPassthrough(t *testing.T) {
	surface := &fakeS3GatewaySurface{
		receipt: S3GatewayPlanReceiptView{State: "serving", LoadKnown: true, PlanDigest: "abc123",
			Evidence: &S3GatewayEvidenceView{Availability: "Available"}},
	}
	svc, _ := newS3GatewayTestService(t, surface)
	h := svc.Handler()

	body := `{"expectedPlanDigest":"","rootAccessKey":"AK","rootSecretKey":"SK","endpoint":{"address":"127.0.0.1","port":7070},"region":"us-east-1","metadata":"xattr","tls":{},"buckets":[{"name":"media","grants":[{"account":"AKIA01ROETESTKEY","actions":["s3:GetObject","s3:ListBucket"]}]}]}`
	req := httptest.NewRequest(http.MethodPut, "/api/v1/sharing/s3gateway/instances/pin-abc/plan", strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: s3gatewayTestSession})
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"serving"`) || !strings.Contains(rec.Body.String(), `"planDigest":"abc123"`) {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
	}
	if len(surface.applied) != 1 || len(surface.applied[0].Buckets) != 1 ||
		surface.applied[0].Buckets[0].Grants[0].Actions[0] != "s3:GetObject" {
		t.Fatalf("the submission body must reach the seam intact: %+v", surface.applied)
	}
	// 会话主体 UID 随提交进 surface(naslo-i7ou.7:它是
	// sharing.s3gateway.plan_apply 审计行的 actor,§12;装配层落账)。
	if surface.lastActor != "usr-admin" {
		t.Fatalf("the session principal uid must reach the surface as the audit actor, got %q", surface.lastActor)
	}

	// 严格解码:unknown field 422。
	bad := `{"expectedPlanDigest":"","bogusField":1}`
	req = httptest.NewRequest(http.MethodPut, "/api/v1/sharing/s3gateway/instances/pin-abc/plan", strings.NewReader(bad))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: s3gatewayTestSession})
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field status = %d body=%s", rec.Code, rec.Body)
	}
	// 预算:413。
	huge := `{"buckets":[` + strings.Repeat(`{"name":"aaaaaaaaaaaaaaaaaaaaaaaa"},`, 5000) + `]}`
	req = httptest.NewRequest(http.MethodPut, "/api/v1/sharing/s3gateway/instances/pin-abc/plan", strings.NewReader(huge))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: s3gatewayTestSession})
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d body=%s", rec.Code, rec.Body)
	}
	// Content-Type 415。
	req = httptest.NewRequest(http.MethodPut, "/api/v1/sharing/s3gateway/instances/pin-abc/plan", strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: s3gatewayTestSession})
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("content-type status = %d body=%s", rec.Code, rec.Body)
	}
	// 未挂载方法:405。
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sharing/s3gateway/instances/pin-abc/plan", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: s3gatewayTestSession})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("unregistered method status = %d", rec.Code)
	}
}

func TestS3GatewayTypedRejectionsPassThrough(t *testing.T) {
	surface := &fakeS3GatewaySurface{
		obsErr:   errs.E(errs.CodeVersionConflict, "s3gateway apply: the persisted plan changed outside this submission"),
		applyErr: errs.E(errs.CodeVersionConflict, "s3gateway apply: the persisted plan changed outside this submission"),
	}
	svc, _ := newS3GatewayTestService(t, surface)
	h := svc.Handler()
	rec := s3GatewayGet(t, h, "/api/v1/sharing/s3gateway/instances/pin-abc/observation", s3gatewayTestSession)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"RESOURCE_VERSION_CONFLICT"`) {
		t.Fatalf("observation passthrough status = %d body=%s", rec.Code, rec.Body)
	}
	body := `{"endpoint":{"address":"127.0.0.1","port":7070},"region":"r","metadata":"xattr","tls":{},"buckets":[]}`
	req := httptest.NewRequest(http.MethodPut, "/api/v1/sharing/s3gateway/instances/pin-abc/plan", strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: s3gatewayTestSession})
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("apply passthrough status = %d body=%s", rec.Code, rec.Body)
	}
}

func TestS3GatewayServiceConstructionFailClosed(t *testing.T) {
	if _, err := NewS3GatewayService(S3GatewayDeps{Sessions: fakeS3GatewaySessions{}}); err == nil {
		t.Fatal("nil surface must be refused at construction")
	}
	if _, err := NewS3GatewayService(S3GatewayDeps{Surface: &fakeS3GatewaySurface{}}); err == nil {
		t.Fatal("nil session resolver must be refused at construction")
	}
	// nil 角色门同样是构造错误:没有角色门的 plan 提交面不允许存在
	// (fail-open 禁止,naslo-guj1)。
	if _, err := NewS3GatewayService(S3GatewayDeps{Surface: &fakeS3GatewaySurface{}, Sessions: fakeS3GatewaySessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil plan authorizer err = %v, want INTERNAL", err)
	}
}
