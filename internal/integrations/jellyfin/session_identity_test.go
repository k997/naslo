package jellyfin

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"naslo/internal/errs"
)

func TestLegacyDeviceMigrationRequiresObservedTokenRetirement(t *testing.T) {
	fx := newServiceFixture(t)
	fx.up.qcEnabled = true
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatal(err)
	}
	binding, err := fx.store.GetSessionBinding(ctx, "naslo-sess-1")
	if err != nil {
		t.Fatal(err)
	}
	token, err := fx.svc.userToken(ctx, binding.BackendSessionRef)
	if err != nil {
		t.Fatal(err)
	}
	binding.BackendSessionRef = "sec-legacy"
	if err := fx.sealer.Seal(ctx, binding.BackendSessionRef, PurposeUserSession, []byte(token)); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.store.PutSessionBinding(ctx, binding); err != nil {
		t.Fatal(err)
	}
	// ACK succeeds but the authoritative credential probe still succeeds.
	original := fx.up.srv.Config.Handler
	var retired atomic.Bool
	var logoutRequests atomic.Int64
	mapping, err := fx.store.GetUserMapping(ctx, fx.appUID, binding.PrincipalUID)
	if err != nil {
		t.Fatal(err)
	}
	fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Users/Me" {
			if retired.Load() && strings.Contains(r.Header.Get("Authorization"), `Token="`+token+`"`) {
				w.WriteHeader(http.StatusUnauthorized)
			} else {
				w.Write([]byte(fmt.Sprintf(`{"Id":%q}`, mapping.BackendUserID)))
			}
			return
		}
		if r.URL.Path == "/Sessions/Logout" {
			logoutRequests.Add(1)
		}
		original.ServeHTTP(w, r)
	})
	before := fx.up.tokenSeq.Load()
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); !isCode(err, errs.CodeOperationUncertain) {
		t.Fatalf("unobserved legacy retirement was accepted: %v", err)
	}
	if fx.up.tokenSeq.Load() != before+1 {
		t.Fatal("replacement must be staged before retiring the old credential")
	}
	observed, err := fx.store.GetSessionBinding(ctx, binding.SessionID)
	if err != nil || observed != binding {
		t.Fatalf("legacy binding lost after uncertain retirement: %+v %v", observed, err)
	}
	if _, err := fx.svc.sessionContextOf(ctx, sessAuth(binding.SessionID, binding.PrincipalUID)); !isNotFound(err) {
		t.Fatalf("legacy data request accepted: %v", err)
	}
	if _, err := fx.svc.resolveSessionToken(ctx, binding.SessionID, binding.PrincipalUID, binding.AppInstanceUID); !isNotFound(err) {
		t.Fatalf("legacy resource request accepted: %v", err)
	}
	// Recover an uncertain attempt by observation. Once the token is proven
	// retired, issuing an isolated replacement must not repeat its Logout.
	retired.Store(true)
	beforeLogout := logoutRequests.Load()
	if err := fx.svc.EstablishSession(ctx, binding.SessionID, binding.PrincipalUID, "Alice"); err != nil {
		t.Fatal(err)
	}
	if logoutRequests.Load() != beforeLogout {
		t.Fatalf("recovery blindly repeated Logout: before=%d after=%d", beforeLogout, logoutRequests.Load())
	}
}
