package jellyfin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The real fixed image is required: device authorization and Logout semantics
// cannot be established with a fake HTTP server.
func TestSessionDeviceIdentityRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	image, err := exec.Command(bin, "image", "inspect", "jellyfin/jellyfin:12.1.0", "--format", "{{.Id}}").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("image tag=jellyfin/jellyfin:12.1.0 id=%s", strings.TrimSpace(string(image)))
	base, _ := startJellyfinContainer(t, bin, "device", t.TempDir()+":/config")
	waitHealthy(t, base, 5*time.Minute)
	ctx := context.Background()
	fx := newVerticalFixture(t, base)
	enableSessionIdentityEvidence(fx)
	if _, err := fx.svc.InitializeInstance(ctx, "app-1", ""); err != nil {
		t.Fatal(err)
	}
	ctl := fx.mustControl()
	user, err := fx.svc.EnsureUser(ctx, "unused", "principal-1", "DeviceAlice")
	if err != nil {
		t.Fatal(err)
	}
	quick := func(identity clientIdentity) endpoint {
		t.Helper()
		anon := userSession(base, newHTTPClient(), identity, "")
		code, secret, err := anon.QuickConnectInitiate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		authorize := ctl
		authorize.identity = identity
		// Keep the management token while replacing the request identity.
		key, err := fx.sealer.Open(ctx, mustInstance(t, fx).ManagementSecretRef, PurposeManagement)
		if err != nil {
			t.Fatal(err)
		}
		authorize = controlPlane(base, newHTTPClient(), identity, string(key))
		if err := authorize.QuickConnectAuthorize(ctx, code, user.BackendUserID); err != nil {
			t.Fatal(err)
		}
		auth, err := anon.AuthenticateWithQuickConnect(ctx, secret)
		if err != nil {
			t.Fatal(err)
		}
		return userSession(base, newHTTPClient(), identity, auth.AccessToken)
	}
	status := func(label string, e endpoint, expected int) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, base+"/Users/Me", nil)
		req.Header.Set("Authorization", e.auth)
		res, err := newHTTPClient().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		t.Logf("%s GET /Users/Me HTTP %d", label, res.StatusCode)
		if res.StatusCode != expected {
			t.Fatalf("%s status=%d want=%d", label, res.StatusCode, expected)
		}
	}
	sharedA := quick(fx.svc.cfg.Identity)
	status("shared A before B", sharedA, 200)
	sharedB := quick(fx.svc.cfg.Identity)
	status("shared A after B", sharedA, 401)
	status("shared B", sharedB, 200)
	if err := sharedB.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	status("shared A after B logout", sharedA, 401)
	status("shared B after logout", sharedB, 401)
	for _, session := range []string{"device-A", "device-B"} {
		if err := fx.svc.EstablishSession(ctx, session, "principal-1", "DeviceAlice"); err != nil {
			t.Fatal(err)
		}
	}
	a, err := fx.svc.sessionContextOf(ctx, sessAuth("device-A"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := fx.svc.sessionContextOf(ctx, sessAuth("device-B"))
	if err != nil {
		t.Fatal(err)
	}
	if a.user.identity.DeviceID == b.user.identity.DeviceID {
		t.Fatal("sessions share DeviceID")
	}
	status("isolated A", a.user, 200)
	status("isolated B", b.user, 200)
	// Recreate the service over the same persisted DB and installation identity.
	restarted, err := NewService(fx.svc.cfg)
	if err != nil {
		t.Fatal(err)
	}
	ra, err := restarted.sessionContextOf(ctx, sessAuth("device-A"))
	if err != nil {
		t.Fatal(err)
	}
	if ra.user.identity.DeviceID != a.user.identity.DeviceID {
		t.Fatal("restart changed DeviceID")
	}
	if err := restarted.EstablishSession(ctx, "device-B", "principal-1", "DeviceAlice"); err != nil {
		t.Fatal(err)
	}
	rb, err := restarted.sessionContextOf(ctx, sessAuth("device-B"))
	if err != nil {
		t.Fatal(err)
	}
	if rb.user.identity.DeviceID != b.user.identity.DeviceID {
		t.Fatal("rebind changed DeviceID")
	}
	status("A after B rebind", a.user, 200)
	status("old B after same-session rebind", b.user, 401)
	status("new B after same-session rebind", rb.user, 200)
	if err := restarted.RevokeSession(ctx, "device-B"); err != nil {
		t.Fatal(err)
	}
	status("A after B logout", a.user, 200)
	status("B after logout", rb.user, 401)
	legacy := quick(fx.svc.cfg.Identity)
	// Restore a pre-upgrade binding: the old reference has no device-contract marker.
	legacyToken := strings.TrimSuffix(strings.Split(legacy.auth, `Token="`)[1], `"`)
	if err := fx.sealer.Seal(ctx, "sec-legacy", PurposeUserSession, []byte(legacyToken)); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.store.PutSessionBinding(ctx, SessionBinding{SessionID: "legacy-upgrade", AppInstanceUID: "app-1", PrincipalUID: "principal-1", BackendSessionRef: "sec-legacy", UpdatedAt: nowStamp(time.Now())}); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.sessionContextOf(ctx, sessAuth("legacy-upgrade")); !isNotFound(err) {
		t.Fatalf("legacy binding accepted: %v", err)
	}
	if err := restarted.EstablishSession(ctx, "legacy-upgrade", "principal-1", "DeviceAlice"); err != nil {
		t.Fatal(err)
	}
	status("legacy token after migration", legacy, 401)
	upgraded, err := restarted.sessionContextOf(ctx, sessAuth("legacy-upgrade"))
	if err != nil {
		t.Fatal(err)
	}
	status("migrated isolated token", upgraded.user, 200)
	status("isolated A after legacy migration", a.user, 200)
	if raw, err := ctl.callBody(ctx, http.MethodGet, "/Sessions"); err != nil {
		t.Fatal(err)
	} else {
		t.Logf("GET /Sessions HTTP 200 readback=%s", raw)
	}
}

func mustInstance(t *testing.T, fx *verticalFixture) InstanceState {
	t.Helper()
	st, err := fx.store.GetInstance(context.Background(), "app-1")
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func verifySessionPlaybackIsolation(t *testing.T, fx *verticalFixture, ctl endpoint, item string, plan PlaybackPlan, alice, bob UserMapping) {
	t.Helper()
	ctx := context.Background()
	quick := func(userID string, identity clientIdentity) endpoint {
		t.Helper()
		anon := userSession(fx.base, newHTTPClient(), identity, "")
		code, secret, err := anon.QuickConnectInitiate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		key, err := fx.sealer.Open(ctx, mustInstance(t, fx).ManagementSecretRef, PurposeManagement)
		if err != nil {
			t.Fatal(err)
		}
		if err := controlPlane(fx.base, newHTTPClient(), identity, string(key)).QuickConnectAuthorize(ctx, code, userID); err != nil {
			t.Fatal(err)
		}
		auth, err := anon.AuthenticateWithQuickConnect(ctx, secret)
		if err != nil {
			t.Fatal(err)
		}
		return userSession(fx.base, newHTTPClient(), identity, auth.AccessToken)
	}
	read := func(device string, playing bool) {
		t.Helper()
		raw, err := ctl.callBody(ctx, http.MethodGet, "/Sessions")
		if err != nil {
			t.Fatal(err)
		}
		var sessions []struct {
			DeviceID       string `json:"DeviceId"`
			NowPlayingItem *struct {
				ID string `json:"Id"`
			} `json:"NowPlayingItem"`
		}
		if err := json.Unmarshal(raw, &sessions); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, s := range sessions {
			if s.DeviceID == device && s.NowPlayingItem != nil && s.NowPlayingItem.ID == item {
				found = true
			}
		}
		t.Logf("GET /Sessions HTTP 200 device=%s playing=%v readback=%s", device, found, raw)
		if found != playing {
			t.Fatalf("device %s playing=%v want=%v", device, found, playing)
		}
	}
	status := func(label string, e endpoint, expected int) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, fx.base+"/Users/Me", nil)
		req.Header.Set("Authorization", e.auth)
		res, err := newHTTPClient().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		t.Logf("%s GET /Users/Me HTTP %d", label, res.StatusCode)
		if res.StatusCode != expected {
			t.Fatalf("%s HTTP %d want %d", label, res.StatusCode, expected)
		}
	}
	position := int64(1_200_000_000)
	report := PlayReport{ItemID: item, PlaySessionID: plan.PlaySessionID, PositionTicks: &position, IsPaused: boolPtr(false), PlayMethod: "DirectPlay"}
	shared := fx.svc.cfg.Identity
	shared.DeviceID = "naslo-legacy-cross-user"
	legacyAlice := quick(alice.BackendUserID, shared)
	legacyBob := quick(bob.BackendUserID, shared)
	status("shared cross-user Alice before Logout", legacyAlice, 200)
	status("shared cross-user Bob before Logout", legacyBob, 200)
	if err := legacyAlice.ReportPlaybackStart(ctx, report); err != nil {
		t.Fatal(err)
	}
	read(shared.DeviceID, true)
	if err := legacyBob.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	status("shared cross-user Alice after Bob Logout", legacyAlice, 200)
	status("shared cross-user Bob after Logout", legacyBob, 401)
	read(shared.DeviceID, false)
	// The isolated Alice playback remains active even when a legacy device exits.
	a, err := fx.svc.sessionContextOf(ctx, sessAuth("naslo-sess-1"))
	if err != nil {
		t.Fatal(err)
	}
	read(a.user.identity.DeviceID, true)
	for _, other := range []struct{ session, principal, name string }{{"isolation-same", "principal-1", "Alice"}, {"isolation-other", "principal-2", "Bob"}} {
		if err := fx.svc.EstablishSession(ctx, other.session, other.principal, other.name); err != nil {
			t.Fatal(err)
		}
		b, err := fx.svc.sessionContextOf(ctx, sessAuth(other.session, other.principal))
		if err != nil {
			t.Fatal(err)
		}
		status("isolated peer before Logout", b.user, 200)
		if err := fx.svc.MediaStartPlayback(ctx, sessAuth(other.session, other.principal), report); err != nil {
			t.Fatal(err)
		}
		read(b.user.identity.DeviceID, true)
		if err := fx.svc.RevokeSession(ctx, other.session); err != nil {
			t.Fatal(err)
		}
		status("isolated peer after Logout", b.user, 401)
		read(b.user.identity.DeviceID, false)
		status("isolated Alice after peer Logout", a.user, 200)
		read(a.user.identity.DeviceID, true)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, plan.ResourceURL, nil)
		req.Header.Set("Range", "bytes=0-1023")
		if err := fx.svc.Gateway().ServeResource(ctx, rec, req, "naslo-sess-1", "principal-1"); err != nil {
			t.Fatal(err)
		}
		t.Logf("isolated Alice resource after peer Logout HTTP %d bytes=%d", rec.Code, rec.Body.Len())
		if rec.Code != http.StatusPartialContent || rec.Body.Len() == 0 {
			t.Fatalf("Alice resource HTTP %d bytes=%d", rec.Code, rec.Body.Len())
		}
		if err := fx.svc.MediaPlaybackProgress(ctx, sessAuth("naslo-sess-1"), report); err != nil {
			t.Fatal(err)
		}
	}
}

type sessionEvidenceTransport struct{ t *testing.T }

func (r sessionEvidenceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(req)
	if err == nil {
		identity := ""
		if parts := strings.SplitN(req.Header.Get("Authorization"), `DeviceId="`, 2); len(parts) == 2 {
			identity = strings.SplitN(parts[1], `"`, 2)[0]
		}
		r.t.Logf("HTTP evidence %s %s status=%d DeviceID=%s", req.Method, req.URL.Path, res.StatusCode, identity)
	}
	return res, err
}

func enableSessionIdentityEvidence(fx *verticalFixture) {
	resolve := func(ctx context.Context, app string) (string, *http.Client, error) {
		return fx.base, &http.Client{Timeout: 60 * time.Second, Transport: sessionEvidenceTransport{fx.t}}, nil
	}
	fx.svc.cfg.BaseURL = resolve
	fx.svc.gw.base = resolve
}
