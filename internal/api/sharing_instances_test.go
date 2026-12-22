package api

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

const sharingInstancesTestSession = "sharing-instances-session-token"

// sharingInstancesStubSessions 只认本文件会话(独立命名纪律)。
type sharingInstancesStubSessions struct{}

func (sharingInstancesStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == sharingInstancesTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "sharing-instances-test: invalid session")
}

// sharingInstancesStubSurface 是 SharingInstancesSurface 的可编程 stub:
// 记录调用、按需回 typed 拒绝。
type sharingInstancesStubSurface struct {
	impactCalls []sharingImpactCall
	grantCalls  []sharingAuthCall
	revokeCalls []sharingAuthCall
	impactView  SharingInstanceImpactView
	impactErr   error
	grantErr    error
	revokeErr   error
	listCalls   int
	listViews   []SharingInstanceListView
	listErr     error
}

type sharingImpactCall struct {
	instanceUID string
	action      string
}

type sharingAuthCall struct {
	actorID     string
	instanceUID string
	scopes      []string
}

func (s *sharingInstancesStubSurface) InstanceImpact(_ context.Context, instanceUID, action string) (SharingInstanceImpactView, error) {
	s.impactCalls = append(s.impactCalls, sharingImpactCall{instanceUID: instanceUID, action: action})
	if s.impactErr != nil {
		return SharingInstanceImpactView{}, s.impactErr
	}
	return s.impactView, nil
}

func (s *sharingInstancesStubSurface) List(_ context.Context) ([]SharingInstanceListView, error) {
	s.listCalls++
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.listViews, nil
}

func newSharingInstancesServer(t *testing.T, instances SharingInstancesSurface) *httptest.Server {
	return newSharingInstancesServerWithGate(t, instances, func(SessionPrincipal) error { return nil })
}

// newSharingInstancesServerWithGate 允许钉测注入可编程角色门(admin 门
// 逐字断言用)。
func newSharingInstancesServerWithGate(t *testing.T, instances SharingInstancesSurface, authorize SharingAuthorizer) *httptest.Server {
	t.Helper()
	svc, err := NewSharingService(SharingDeps{
		Surface:   &sharingStubSurface{},
		Sessions:  sharingInstancesStubSessions{},
		Authorize: authorize,
		Instances: instances,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func sharingInstancesDo(t *testing.T, srv *httptest.Server, method, path, session, body string) *http.Response {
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

func sharingInstancesReadAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 1024)
	for {
		n, err := resp.Body.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if err != nil {
			break
		}
	}
	return string(buf)
}

type sharingInstancesEnvelope struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Details map[string]string `json:"details"`
	} `json:"error"`
}

func decodeSharingInstancesEnvelope(t *testing.T, resp *http.Response) sharingInstancesEnvelope {
	t.Helper()
	var e sharingInstancesEnvelope
	if err := jsonx.DecodeStrict([]byte(sharingInstancesReadAll(t, resp)), &e); err != nil {
		t.Fatalf("envelope decode: %v", err)
	}
	return e
}

// TestSharingInstancesUnwiredAbsent 钉诚实缺席:Instances surface 未注入
// 时实例级路由不存在(404)——与 internal/apidoc manifest 的 Unwired 在册
// 和装配探针的反向钉同判;接线时本测与 manifest/spec 同批翻正。
func TestSharingInstancesUnwiredAbsent(t *testing.T) {
	srv := newSharingInstancesServer(t, nil)
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodGet, "/api/v1/sharing/instances"},
		{http.MethodGet, "/api/v1/sharing/instances/pin-abc/impact?action=config.apply"},
	} {
		resp := sharingInstancesDo(t, srv, tc.method, tc.path, sharingInstancesTestSession, `{}`)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s %s unwired = %d, want 404 (面缺席诚实呈现)", tc.method, tc.path, resp.StatusCode)
		}
	}
}

// TestSharingInstancesRequireSession 钉会话门先于一切(无 cookie 401;
// 表面未注入时路由缺席,所以本测打注入了 surface 的装配)。
func TestSharingInstancesRequireSession(t *testing.T) {
	srv := newSharingInstancesServer(t, &sharingInstancesStubSurface{})
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodGet, "/api/v1/sharing/instances", ""},
		{http.MethodGet, "/api/v1/sharing/instances/pin-abc/impact?action=config.apply", ""},
	} {
		resp := sharingInstancesDo(t, srv, tc.method, tc.path, "", tc.body)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s without session = %d, want 401", tc.method, tc.path, resp.StatusCode)
		}
		if e := decodeSharingInstancesEnvelope(t, resp); e.Error.Code != "UNAUTHORIZED" {
			t.Fatalf("code = %q, want UNAUTHORIZED", e.Error.Code)
		}
	}
}

// TestSharingInstanceListAdminGate 钉清单读面的 admin 门(naslo-6gtip):
// 登记行是本机基础设施拓扑事实,普通会话逐字 403 且 surface 零触达
// (externalrepo 读面提门 naslo-5exs 同判法);门次序 = 会话 → 角色
// (无会话 401 先于角色 403);admin 过则到达 surface。
func TestSharingInstanceListAdminGate(t *testing.T) {
	const denyMsg = "sharing: the instance registration list requires the admin role"
	denied := true
	surface := &sharingInstancesStubSurface{listViews: []SharingInstanceListView{{
		InstanceUID: "pin-abcdefghijklmnopqrst", Provider: "smb",
	}}}
	srv := newSharingInstancesServerWithGate(t, surface, t80DenyGate(&denied, denyMsg))

	// 无会话 401 先于一切。
	resp := sharingInstancesDo(t, srv, http.MethodGet, "/api/v1/sharing/instances", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	// 有会话无角色:403 逐字,surface 零触达。
	resp = sharingInstancesDo(t, srv, http.MethodGet, "/api/v1/sharing/instances", sharingInstancesTestSession, "")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("denied list = %d, want 403", resp.StatusCode)
	}
	if e := decodeSharingInstancesEnvelope(t, resp); e.Error.Code != "PERMISSION_DENIED" || e.Error.Message != denyMsg {
		t.Fatalf("envelope = %+v, want verbatim PERMISSION_DENIED %q", e.Error, denyMsg)
	}
	if surface.listCalls != 0 {
		t.Fatalf("denied list reached the surface %d times, want 0 (topology never leaves)", surface.listCalls)
	}

	// admin 过:到达 surface,200。
	denied = false
	resp = sharingInstancesDo(t, srv, http.MethodGet, "/api/v1/sharing/instances", sharingInstancesTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("allowed list = %d, want 200", resp.StatusCode)
	}
	if surface.listCalls != 1 {
		t.Fatalf("allowed list surface calls = %d, want 1", surface.listCalls)
	}
	resp.Body.Close()
}

// TestSharingInstanceListFace 钉清单投影:行逐字段逐字透传;空库如实
// [](null 折叠为 []);typed 拒绝逐字透传。
func TestSharingInstanceListFace(t *testing.T) {
	surface := &sharingInstancesStubSurface{
		listViews: []SharingInstanceListView{
			{
				InstanceUID:    "pin-aaaa",
				Provider:       "smb",
				Creation:       "NASCreated",
				IdentityState:  "Confirmed",
				CreationMarker: "asm-1",
				CreatedAt:      "2026-11-11T00:00:00.000000000Z",
				UpdatedAt:      "2026-11-11T00:00:00.000000000Z",
			},
			{
				InstanceUID: "pin-bbbb",
				Provider:    "gerbera",
				Creation:    "NASCreated",
				// Disputed 行如实带状态词出现(不是清单的过滤条件)。
				IdentityState: "Disputed",
				CreatedAt:     "2026-11-11T00:00:00.000000000Z",
				UpdatedAt:     "2026-11-11T01:00:00.000000000Z",
			},
		},
	}
	srv := newSharingInstancesServer(t, surface)
	resp := sharingInstancesDo(t, srv, http.MethodGet, "/api/v1/sharing/instances", sharingInstancesTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d, want 200, body %s", resp.StatusCode, sharingInstancesReadAll(t, resp))
	}
	var got struct {
		Instances []SharingInstanceListView `json:"instances"`
	}
	if err := jsonx.DecodeStrict([]byte(sharingInstancesReadAll(t, resp)), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Instances) != 2 || got.Instances[0] != surface.listViews[0] || got.Instances[1] != surface.listViews[1] {
		t.Fatalf("instances = %+v, want verbatim rows %+v", got.Instances, surface.listViews)
	}

	// 空库如实 []:nil 列表在 wire 上是 [],不是 null。
	surface.listViews = nil
	resp = sharingInstancesDo(t, srv, http.MethodGet, "/api/v1/sharing/instances", sharingInstancesTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("empty list = %d, want 200", resp.StatusCode)
	}
	raw := sharingInstancesReadAll(t, resp)
	if !strings.Contains(raw, `"instances":[]`) {
		t.Fatalf("empty list body %s, want \"instances\":[]", raw)
	}

	// 证据通道失效:typed 拒绝逐字透传,不折叠成空集。
	surface.listErr = errs.E(errs.CodeInternal, "instance: list registrations: db gone")
	resp = sharingInstancesDo(t, srv, http.MethodGet, "/api/v1/sharing/instances", sharingInstancesTestSession, "")
	if resp.StatusCode != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("failed list = %d, want typed refusal", resp.StatusCode)
	}
	if e := decodeSharingInstancesEnvelope(t, resp); e.Error.Code != "INTERNAL" {
		t.Fatalf("code = %q, want INTERNAL", e.Error.Code)
	}
}

func TestSharingInstanceImpactFace(t *testing.T) {
	surface := &sharingInstancesStubSurface{
		impactView: SharingInstanceImpactView{
			InstanceUID: "pin-abcdefghijklmnopqrst",
			Provider:    "smb",
			Action:      "config.apply",
			Affected:    []string{"share library", "[global] baseline (protocol floor, guest off, listener pin)"},
			Reason:      "the whole managed smb.conf fragment is rewritten by one apply",
		},
	}
	srv := newSharingInstancesServer(t, surface)

	// action 缺席:传输形状缺口,本面 422(surface 零调用)。
	resp := sharingInstancesDo(t, srv, http.MethodGet,
		"/api/v1/sharing/instances/pin-abcdefghijklmnopqrst/impact", sharingInstancesTestSession, "")
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("impact without action = %d, want 422", resp.StatusCode)
	}
	if e := decodeSharingInstancesEnvelope(t, resp); e.Error.Code != "SCHEMA_INVALID" || e.Error.Details["field"] != "action" {
		t.Fatalf("envelope = %+v, want SCHEMA_INVALID field=action", e.Error)
	}
	if len(surface.impactCalls) != 0 {
		t.Fatalf("surface called %d times, want 0 (形状门在面内)", len(surface.impactCalls))
	}

	// 预检:查询参数与路径段逐字转发,视图逐字段。
	resp = sharingInstancesDo(t, srv, http.MethodGet,
		"/api/v1/sharing/instances/pin-abcdefghijklmnopqrst/impact?action=config.apply",
		sharingInstancesTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("impact = %d, want 200, body %s", resp.StatusCode, sharingInstancesReadAll(t, resp))
	}
	if len(surface.impactCalls) != 1 ||
		surface.impactCalls[0].instanceUID != "pin-abcdefghijklmnopqrst" ||
		surface.impactCalls[0].action != "config.apply" {
		t.Fatalf("surface calls = %+v, want one verbatim call", surface.impactCalls)
	}
	var got map[string]any
	if err := jsonx.DecodeStrict([]byte(sharingInstancesReadAll(t, resp)), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"instanceUid": "pin-abcdefghijklmnopqrst",
		"provider":    "smb",
		"action":      "config.apply",
		"affected":    []any{"share library", "[global] baseline (protocol floor, guest off, listener pin)"},
		"reason":      "the whole managed smb.conf fragment is rewritten by one apply",
	}
	for k, v := range want {
		if got[k] == nil && v != nil {
			t.Fatalf("impact view field %q missing (got %v)", k, got)
		}
	}
	if got["reason"] != want["reason"] {
		t.Fatalf("reason = %v, want %v", got["reason"], want["reason"])
	}

	// reason omitempty:申报方省略时 wire 上不出现该键(域面 omitempty 逐字)。
	surface.impactView.Reason = ""
	resp = sharingInstancesDo(t, srv, http.MethodGet,
		"/api/v1/sharing/instances/pin-abcdefghijklmnopqrst/impact?action=config.apply",
		sharingInstancesTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("impact = %d, want 200", resp.StatusCode)
	}
	raw := sharingInstancesReadAll(t, resp)
	if strings.Contains(raw, "reason") {
		t.Fatalf("empty reason must be omitted, body %s", raw)
	}

	// 登记面缺行:typed NOT_FOUND 逐字透传(实例存在性单点在登记面)。
	surface.impactErr = errs.E(errs.CodeNotFound, "provider instance registration not found")
	resp = sharingInstancesDo(t, srv, http.MethodGet,
		"/api/v1/sharing/instances/pin-abcdefghijklmnopqrst/impact?action=config.apply",
		sharingInstancesTestSession, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown instance = %d, want 404", resp.StatusCode)
	}
	if e := decodeSharingInstancesEnvelope(t, resp); e.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", e.Error.Code)
	}

}

// TestSharingInstanceAuthorizationGrantRevokeFace 钉授予/撤销:body 严格
// 解码;scopes 逐字转发;幂等授予是 200(不是 201/409);撤销同形;域面
// 拒绝逐字透传;未知字段 422;超预算 413;方法外 405。
