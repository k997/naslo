package api

// host_test.go — 宿主主机名读面钉测(naslo-jaq):会话门、投影逐字、
// typed 失败逐字透传、GET-only、构造期 fail-closed。两态面:读到 → 200,
// 观察通道失败 → typed 拒绝;没有 Unknown 形态可投影。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/errs"
)

const hostTestSession = "host-session-token"

type hostStubSessions struct{}

func (hostStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == hostTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "host-test: invalid session")
}

type hostStubReader struct {
	view     HostView
	failWith error
}

func (r *hostStubReader) ReadHost(context.Context) (HostView, error) {
	if r.failWith != nil {
		return HostView{}, r.failWith
	}
	return r.view, nil
}

func newHostServer(t *testing.T, reader HostReader) *httptest.Server {
	t.Helper()
	svc, err := NewHostService(HostDeps{Reader: reader, Sessions: hostStubSessions{}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func TestHostRequiresSession(t *testing.T) {
	srv := newHostServer(t, &hostStubReader{view: HostView{Hostname: "nas-host"}})
	resp, err := http.Get(srv.URL + "/api/v1/host")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-cookie host = %d, want 401", resp.StatusCode)
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("body not an envelope: %v", err)
	}
	if env.Error.Code != errs.CodeUnauthorized {
		t.Fatalf("code = %q, want UNAUTHORIZED", env.Error.Code)
	}
}

func TestHostHostnameVerbatim(t *testing.T) {
	srv := newHostServer(t, &hostStubReader{view: HostView{Hostname: "nas-host"}})
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/host", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+hostTestSession)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("host = %d, want 200", resp.StatusCode)
	}
	var got HostView
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("body not JSON: %v", err)
	}
	if got.Hostname != "nas-host" {
		t.Fatalf("hostname = %q, want the observation verbatim", got.Hostname)
	}
}

func TestHostTypedFailureFlowsVerbatim(t *testing.T) {
	srv := newHostServer(t, &hostStubReader{
		failWith: errs.E(errs.CodeInternal, "system: host hostname is not readable: boom"),
	})
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/host", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+hostTestSession)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("host failure = %d, want %d", resp.StatusCode, errs.CodeInternal.HTTPStatus())
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("body not an envelope: %v", err)
	}
	if env.Error.Message != "system: host hostname is not readable: boom" {
		t.Fatalf("refusal not verbatim: %+v", env.Error)
	}
}

func TestHostMethodNotAllowed(t *testing.T) {
	srv := newHostServer(t, &hostStubReader{view: HostView{Hostname: "nas-host"}})
	resp, err := http.Post(srv.URL+"/api/v1/host", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/v1/host = %d, want 405", resp.StatusCode)
	}
}

func TestNewHostServiceFailsClosed(t *testing.T) {
	if _, err := NewHostService(HostDeps{Sessions: hostStubSessions{}}); err == nil {
		t.Fatal("nil reader must refuse at construction")
	}
	if _, err := NewHostService(HostDeps{Reader: &hostStubReader{}}); err == nil {
		t.Fatal("nil sessions must refuse at construction")
	}
}
