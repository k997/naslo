package api

// build_test.go — 构建信息读面钉测(naslo-jaq):会话门、投影逐字、
// GET-only、构造期 fail-closed(半份构建信息不是合法装配)。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/errs"
)

const buildTestSession = "build-session-token"

type buildStubSessions struct{}

func (buildStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == buildTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "build-test: invalid session")
}

func newBuildServer(t *testing.T) *httptest.Server {
	t.Helper()
	svc, err := NewBuildService(BuildDeps{
		Version: "1.2.3", GoVersion: "go1.25.0", GOOS: "linux", GOARCH: "amd64",
		Sessions: buildStubSessions{},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func TestBuildRequiresSession(t *testing.T) {
	srv := newBuildServer(t)
	resp, err := http.Get(srv.URL + "/api/v1/build")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-cookie build = %d, want 401", resp.StatusCode)
	}
}

func TestBuildViewIsTheInjectedFactsVerbatim(t *testing.T) {
	srv := newBuildServer(t)
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/build", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+buildTestSession)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("build = %d, want 200", resp.StatusCode)
	}
	var got BuildView
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("body not JSON: %v", err)
	}
	if got.Version != "1.2.3" || got.GoVersion != "go1.25.0" || got.GOOS != "linux" || got.GOARCH != "amd64" {
		t.Fatalf("build = %+v, want the injected facts verbatim", got)
	}
}

func TestBuildMethodNotAllowed(t *testing.T) {
	srv := newBuildServer(t)
	resp, err := http.Post(srv.URL+"/api/v1/build", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/v1/build = %d, want 405", resp.StatusCode)
	}
}

func TestNewBuildServiceFailsClosed(t *testing.T) {
	if _, err := NewBuildService(BuildDeps{Sessions: buildStubSessions{}}); err == nil {
		t.Fatal("empty build facts must refuse at construction")
	}
	if _, err := NewBuildService(BuildDeps{
		Version: "1", GoVersion: "go1", GOOS: "linux", GOARCH: "amd64",
	}); err == nil {
		t.Fatal("nil sessions must refuse at construction")
	}
}
