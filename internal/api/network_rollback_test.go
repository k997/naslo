package api

// network_rollback_test.go — 网络面确认/未决回退端点钉测(naslo-dz8.2,
// 远程修改安全流程的 transport 面):确认动词的会话门/角色门/形状门/
// typed 透传、pending 的 null 与投影信封、apply 回退安排事实的逐字信封。
// 复用本包 fakeNetworkFacade 的回放轴(该 stub 归 network_test.go 所有)。

import (
	"net/http"
	"strings"
	"testing"

	"naslo/internal/errs"
)

const rollbackTestDigest = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

func networkAuthorizer(t *testing.T, allow bool) (*NetworkService, *fakeNetworkFacade) {
	t.Helper()
	facade := &fakeNetworkFacade{}
	svc, err := NewNetworkService(NetworkDeps{
		Facade: facade, Sessions: fakeNetworkSessions{},
		Authorize: func(SessionPrincipal) error {
			if allow {
				return nil
			}
			return errs.E(errs.CodePermissionDenied, "network-test: not admin")
		},
	})
	if err != nil {
		t.Fatalf("NewNetworkService: %v", err)
	}
	return svc, facade
}

// TestNetworkConfirmGates:会话门 401、角色门逐字透传、形状门 422。
func TestNetworkConfirmGates(t *testing.T) {
	h := func(allow bool) http.Handler {
		svc, _ := networkAuthorizer(t, allow)
		return svc.Handler()
	}
	anon := networkPost(t, h(true), "/api/v1/network/changes/confirm", `{"planDigest":"`+rollbackTestDigest+`"}`, "")
	if anon.Code != http.StatusUnauthorized {
		t.Errorf("anonymous confirm = %d, want 401", anon.Code)
	}
	denied := networkPost(t, h(false), "/api/v1/network/changes/confirm", `{"planDigest":"`+rollbackTestDigest+`"}`, networkTestSession)
	if denied.Code != http.StatusForbidden {
		t.Errorf("non-admin confirm = %d, want 403 (typed passthrough)", denied.Code)
	}
	if !strings.Contains(denied.Body.String(), "PERMISSION_DENIED") {
		t.Errorf("denied body = %s", denied.Body.String())
	}
	allow := h(true)
	for name, body := range map[string]string{
		"missing digest": `{}`,
		"foreign field":  `{"planDigest":"` + rollbackTestDigest + `","evil":1}`,
	} {
		got := networkPost(t, allow, "/api/v1/network/changes/confirm", body, networkTestSession)
		if got.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d, want 422: %s", name, got.Code, got.Body.String())
		}
	}
	// 方法面:GET confirm 未注册。
	if got := networkGet(t, allow, "/api/v1/network/changes/confirm", networkTestSession); got.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET confirm = %d, want 405", got.Code)
	}
}

// TestNetworkConfirmPassthrough:确认结局的 typed 透传与成功信封。
func TestNetworkConfirmPassthrough(t *testing.T) {
	svc, facade := networkAuthorizer(t, true)
	h := svc.Handler()
	body := `{"planDigest":"` + rollbackTestDigest + `"}`

	t.Run("already executed is a typed conflict", func(t *testing.T) {
		facade.confirmErr = errs.E(errs.CodeInternal, "placeholder") // 折成下面的词形
		facade.confirmErr = errs.E("NETWORK_APPLY_BLOCKED", "rollback already executed",
			"reason", "NETWORK_ROLLBACK_ALREADY_EXECUTED")
		got := networkPost(t, h, "/api/v1/network/changes/confirm", body, networkTestSession)
		if got.Code != http.StatusConflict {
			t.Errorf("confirm = %d, want 409: %s", got.Code, got.Body.String())
		}
		if !strings.Contains(got.Body.String(), "NETWORK_ROLLBACK_ALREADY_EXECUTED") {
			t.Errorf("body = %s", got.Body.String())
		}
	})

	t.Run("cancelled answers the pinned envelope", func(t *testing.T) {
		facade.confirmErr = nil
		facade.confirm = NetworkConfirmResult{PlanDigest: rollbackTestDigest,
			Outcome: "rollback-cancelled", At: "2026-10-07T12:00:00Z"}
		got := networkPost(t, h, "/api/v1/network/changes/confirm", body, networkTestSession)
		if got.Code != http.StatusOK {
			t.Fatalf("confirm = %d: %s", got.Code, got.Body.String())
		}
		want := `{"result":{"planDigest":"` + rollbackTestDigest + `","outcome":"rollback-cancelled","at":"2026-10-07T12:00:00Z"}}`
		if strings.TrimSpace(got.Body.String()) != want {
			t.Errorf("body = %s, want %s", got.Body.String(), want)
		}
		if len(facade.confirmIn) == 0 || facade.confirmIn[len(facade.confirmIn)-1] != rollbackTestDigest {
			t.Errorf("facade saw digests %v", facade.confirmIn)
		}
	})
}

// TestNetworkPendingEndpoint:pending 的会话门、null 形状与投影信封。
func TestNetworkPendingEndpoint(t *testing.T) {
	svc, facade := networkAuthorizer(t, true)
	h := svc.Handler()

	anon := networkGet(t, h, "/api/v1/network/changes/pending", "")
	if anon.Code != http.StatusUnauthorized {
		t.Errorf("anonymous pending = %d, want 401", anon.Code)
	}

	facade.pending = nil
	got := networkGet(t, h, "/api/v1/network/changes/pending", networkTestSession)
	if got.Code != http.StatusOK || strings.TrimSpace(got.Body.String()) != `{"pending":null}` {
		t.Errorf("empty pending = %d %s, want {\"pending\":null}", got.Code, got.Body.String())
	}

	secs := 42
	tp := true
	facade.pending = &NetworkPendingRollback{
		State: "scheduled", PlanDigest: rollbackTestDigest,
		Deadline: "2026-10-07T12:05:00Z", SecondsRemaining: &secs,
		TimerPending: &tp, TimerUnit: "naslo-net-rollback-" + rollbackTestDigest + ".timer",
		ScriptPath: "/var/lib/naslo/net-rollback/" + rollbackTestDigest + ".sh",
	}
	got = networkGet(t, h, "/api/v1/network/changes/pending", networkTestSession)
	if got.Code != http.StatusOK {
		t.Fatalf("pending = %d: %s", got.Code, got.Body.String())
	}
	for _, want := range []string{
		`"state":"scheduled"`,
		`"secondsRemaining":42`,
		`"timerPending":true`,
		`"deadline":"2026-10-07T12:05:00Z"`,
		`"timerUnit":"naslo-net-rollback-` + rollbackTestDigest + `.timer"`,
	} {
		if !strings.Contains(got.Body.String(), want) {
			t.Errorf("pending body missing %q: %s", want, got.Body.String())
		}
	}
}

// TestNetworkApplyCarriesRollback:apply 成功信封携带回退安排事实。
func TestNetworkApplyCarriesRollback(t *testing.T) {
	svc, facade := networkAuthorizer(t, true)
	h := svc.Handler()
	facade.result = NetworkApplyResult{
		PlanDigest: rollbackTestDigest, AppliedAt: "2026-10-07T12:00:00Z",
		Rollback: &NetworkRollbackSchedule{
			PlanDigest: rollbackTestDigest, Deadline: "2026-10-07T12:05:00Z",
			DelaySeconds: 300, TimerUnit: "naslo-net-rollback-" + rollbackTestDigest + ".timer",
			ScriptPath: "/var/lib/naslo/net-rollback/" + rollbackTestDigest + ".sh",
		},
	}
	got := networkPost(t, h, "/api/v1/network/changes/apply",
		`{"intents":[{"kind":"static-address","link":"eth0","addr":"10.0.0.99/24"}],"confirm":true}`,
		networkTestSession)
	if got.Code != http.StatusOK {
		t.Fatalf("apply = %d: %s", got.Code, got.Body.String())
	}
	for _, want := range []string{
		`"rollback":{"planDigest":"` + rollbackTestDigest + `","deadline":"2026-10-07T12:05:00Z"`,
		`"delaySeconds":300`,
	} {
		if !strings.Contains(got.Body.String(), want) {
			t.Errorf("apply body missing %q: %s", want, got.Body.String())
		}
	}
}
