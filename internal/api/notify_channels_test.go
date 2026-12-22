package api

// notify_channels_test.go — 渠道枚举面钉测(naslo-jaq):会话门、升序
// 只读枚举、空注册表 [](不是 null)、typed 失败逐字、GET-only、构造期
// fail-closed。凭据永不过面:过线的只有名字。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/errs"
)

const channelsTestSession = "channels-session-token"

type channelsStubSessions struct{}

func (channelsStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == channelsTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "channels-test: invalid session")
}

type channelsStubRegistry struct {
	names    []string
	failWith error
}

func (r *channelsStubRegistry) ListChannels(context.Context) ([]string, error) {
	if r.failWith != nil {
		return nil, r.failWith
	}
	return r.names, nil
}

func newChannelsServer(t *testing.T, reg NotificationChannelRegistry) *httptest.Server {
	t.Helper()
	svc, err := NewNotificationChannelsService(NotificationChannelsDeps{Registry: reg, Sessions: channelsStubSessions{}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func TestChannelsRequiresSession(t *testing.T) {
	srv := newChannelsServer(t, &channelsStubRegistry{names: []string{"smtp"}})
	resp, err := http.Get(srv.URL + "/api/v1/notification-channels")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-cookie channels = %d, want 401", resp.StatusCode)
	}
}

func TestChannelsListedAscending(t *testing.T) {
	srv := newChannelsServer(t, &channelsStubRegistry{names: []string{"webhook", "push", "smtp"}})
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/notification-channels", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+channelsTestSession)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("channels = %d, want 200", resp.StatusCode)
	}
	var got NotificationChannelsView
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("body not JSON: %v", err)
	}
	// 升序是域 Channels 的读回契约;钉测直喂乱序,面不重排。
	if len(got.Channels) != 3 || got.Channels[0] != "webhook" || got.Channels[1] != "push" || got.Channels[2] != "smtp" {
		t.Fatalf("channels = %+v, want registry order verbatim", got.Channels)
	}
}

func TestChannelsEmptyRegistryIsEmptyArray(t *testing.T) {
	srv := newChannelsServer(t, &channelsStubRegistry{})
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/notification-channels", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+channelsTestSession)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("body not JSON: %v", err)
	}
	channels, ok := raw["channels"].([]any)
	if !ok || len(channels) != 0 {
		t.Fatalf("channels = %v, want [] (an empty registry is a legal absence)", raw["channels"])
	}
}

func TestChannelsTypedFailureFlowsVerbatim(t *testing.T) {
	srv := newChannelsServer(t, &channelsStubRegistry{failWith: errs.E(errs.CodeTimeout, "channels-test: registry read timed out")})
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/notification-channels", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+channelsTestSession)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != errs.CodeTimeout.HTTPStatus() {
		t.Fatalf("channels failure = %d, want %d", resp.StatusCode, errs.CodeTimeout.HTTPStatus())
	}
}

func TestChannelsMethodNotAllowed(t *testing.T) {
	srv := newChannelsServer(t, &channelsStubRegistry{})
	resp, err := http.Post(srv.URL+"/api/v1/notification-channels", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/v1/notification-channels = %d, want 405", resp.StatusCode)
	}
}

func TestNewNotificationChannelsServiceFailsClosed(t *testing.T) {
	if _, err := NewNotificationChannelsService(NotificationChannelsDeps{Sessions: channelsStubSessions{}}); err == nil {
		t.Fatal("nil registry must refuse at construction")
	}
	if _, err := NewNotificationChannelsService(NotificationChannelsDeps{Registry: &channelsStubRegistry{}}); err == nil {
		t.Fatal("nil sessions must refuse at construction")
	}
}
