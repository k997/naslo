package api

// capabilities_test.go — capabilities 面的钉测(naslo-ujzr):门序(未登录
// 401)、四轴投影、permitted 的 admin 求值、探针 fail-closed、确定序。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/errs"
)

type capsStubSessions struct{}

func (capsStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == "caps-admin" {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	if rawToken == "caps-user" {
		return SessionPrincipal{UID: "u-alice", Name: "alice"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "caps: invalid session")
}

func newCapsService(t *testing.T, facts CapabilitiesFacts, admin func(context.Context, string) (bool, error)) *CapabilitiesService {
	t.Helper()
	svc, err := NewCapabilitiesService(CapabilitiesDeps{
		Sessions: capsStubSessions{},
		Facts:    facts,
		Admin:    admin,
	})
	if err != nil {
		t.Fatalf("NewCapabilitiesService: %v", err)
	}
	return svc
}

func capsDo(t *testing.T, svc *CapabilitiesService, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)
	if token != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	}
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	return rec
}

func TestCapabilitiesGateAndProjection(t *testing.T) {
	svc := newCapsService(t, CapabilitiesFacts{
		"files":   {Installed: true, Enabled: true, Available: true},
		"manager": {Installed: false, AdminOnly: true},
		"backup":  {Installed: true, Enabled: false, Available: false, AdminOnly: true},
	}, func(_ context.Context, uid string) (bool, error) {
		return uid == "u-admin", nil
	})

	// 未登录:401(门先于一切)。
	if rec := capsDo(t, svc, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated = %d, want 401", rec.Code)
	}
	// admin 视图。
	rec := capsDo(t, svc, "caps-admin")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin = %d body %s", rec.Code, rec.Body.String())
	}
	var adminView struct {
		Modules []CapabilityModule `json:"modules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &adminView); err != nil {
		t.Fatal(err)
	}
	byID := map[string]CapabilityModule{}
	for _, m := range adminView.Modules {
		byID[m.ID] = m
	}
	if m := byID["files"]; !m.Installed || !m.Enabled || !m.Available || !m.Permitted {
		t.Fatalf("files module for admin = %+v", m)
	}
	if m := byID["manager"]; m.Installed || m.Permitted {
		t.Fatalf("manager module for admin = %+v (permitted 必须 false:不在场无权)", m)
	}
	if m := byID["backup"]; !m.Permitted {
		t.Fatalf("backup module for admin = %+v (admin-only 面对 admin 有权)", m)
	}
	// 普通用户:admin-only 面 permitted=false。
	recUser := capsDo(t, svc, "caps-user")
	if recUser.Code != http.StatusOK {
		t.Fatalf("user = %d", recUser.Code)
	}
	var userView struct {
		Modules []CapabilityModule `json:"modules"`
	}
	if err := json.Unmarshal(recUser.Body.Bytes(), &userView); err != nil {
		t.Fatal(err)
	}
	for _, m := range userView.Modules {
		if m.ID == "backup" && m.Permitted {
			t.Fatalf("backup permitted for a regular user: %+v", m)
		}
	}
}

func TestCapabilitiesProbeFailClosed(t *testing.T) {
	svc := newCapsService(t, CapabilitiesFacts{
		"media": {Installed: true, Enabled: true, ProbeAvailable: func(context.Context) (bool, error) {
			return false, errors.New("probe channel is down")
		}},
	}, nil)
	rec := capsDo(t, svc, "caps-user")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("probe failure = %d body %s, want 500 (fail-closed,清单不答)", rec.Code, rec.Body.String())
	}
}

func TestCapabilitiesDeterministicOrder(t *testing.T) {
	svc := newCapsService(t, CapabilitiesFacts{
		"zz": {Installed: true},
		"aa": {Installed: true},
		"mm": {Installed: true},
	}, nil)
	rec := capsDo(t, svc, "caps-user")
	var view struct {
		Modules []CapabilityModule `json:"modules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if got := []string{view.Modules[0].ID, view.Modules[1].ID, view.Modules[2].ID}; got[0] != "aa" || got[1] != "mm" || got[2] != "zz" {
		t.Fatalf("module order = %v, want dictionary order", got)
	}
}

func TestCapabilitiesConstructorFailClosed(t *testing.T) {
	if _, err := NewCapabilitiesService(CapabilitiesDeps{Facts: CapabilitiesFacts{}}); err == nil {
		t.Fatal("missing session resolver must refuse construction")
	}
	if _, err := NewCapabilitiesService(CapabilitiesDeps{Sessions: capsStubSessions{}}); err == nil {
		t.Fatal("missing facts must refuse construction")
	}
}
