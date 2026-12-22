package api

import (
	"net/http"
	"testing"
)

func TestInstanceScopeGrantRevokeRoutesRetired(t *testing.T) {
	_, native := nativeTestService(t, &fakeNativeSurface{})
	sharing := newSharingInstancesServer(t, &sharingInstancesStubSurface{})
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		for _, session := range []string{"", nativeTestSession} {
			w := t80Do(t, native, method, "/api/v1/services/pin-aaaaaaaaaaaaaaaaaaaaaa/authorization", `{"scopes":["Process"]}`, session)
			if w.Code != http.StatusNotFound {
				t.Fatalf("retired native %s route = %d", method, w.Code)
			}
		}
		for _, session := range []string{"", sharingInstancesTestSession} {
			resp := sharingInstancesDo(t, sharing, method, "/api/v1/sharing/instances/pin-aaaaaaaaaaaaaaaaaaaaaa/authorization", session, `{"scopes":["SharedConfig","SharedUsers","Process"]}`)
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("retired sharing %s route = %d", method, resp.StatusCode)
			}
		}
	}
	for _, operation := range []string{"sharing.instance.scope_grant", "sharing.instance.scope_revoke"} {
		if _, exists := reauthOperations[operation]; exists {
			t.Fatalf("retired sensitive operation remains: %s", operation)
		}
	}
}
