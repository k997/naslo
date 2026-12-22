package immich

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/integrations/sessionchange"
)

func TestRebindRetiresPreviousCredential(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	original := up.srv.Config.Handler
	var mu sync.Mutex
	issued := 0
	retired := map[string]bool{}
	up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch r.URL.Path {
		case "/api/auth/login":
			issued++
			w.Write([]byte(fmt.Sprintf(`{"accessToken":"rebind-token-%d","userId":"u-uuid-1","isAdmin":false}`, issued)))
		case "/api/auth/logout":
			retired[token] = true
			w.Write([]byte(`{"successful":true}`))
		case "/api/users/me":
			if retired[token] {
				w.WriteHeader(401)
			} else {
				w.Write([]byte(`{"id":"u-uuid-1"}`))
			}
		default:
			original.ServeHTTP(w, r)
		}
	})
	if err := svc.EstablishSession(ctx, "rebind-session", "prn-1"); err != nil {
		t.Fatal(err)
	}
	previous, err := svc.store.GetSessionBinding(ctx, "rebind-session")
	if err != nil {
		t.Fatal(err)
	}
	token, err := svc.userToken(ctx, previous.BackendSessionRef)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "rebind-session", "prn-1"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !retired[token] {
		t.Fatal("Immich rebind reported success while previous token remains usable; Logout was not performed")
	}
}

func TestRebindObservesLogoutResult(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		retired bool
	}{{"ack-with-live-token", 200, false}, {"logout-failed", 503, false}, {"already-retired-401", 401, true}} {
		t.Run(tc.name, func(t *testing.T) {
			svc, up, _ := newTestService(t)
			ctx := context.Background()
			if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
				t.Fatal(err)
			}
			original := up.srv.Config.Handler
			var issued, logouts, oldObservations atomic.Int64
			var retired atomic.Bool
			up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				switch r.URL.Path {
				case "/api/auth/login":
					w.Write([]byte(fmt.Sprintf(`{"accessToken":"observe-token-%d","userId":"u-uuid-1","isAdmin":false}`, issued.Add(1))))
				case "/api/auth/logout":
					logouts.Add(1)
					retired.Store(tc.retired)
					w.WriteHeader(tc.status)
					w.Write([]byte(`{"successful":true}`))
				case "/api/users/me":
					if token == "observe-token-1" {
						oldObservations.Add(1)
					}
					if token == "observe-token-1" && retired.Load() {
						w.WriteHeader(401)
					} else {
						w.Write([]byte(`{"id":"u-uuid-1"}`))
					}
				default:
					original.ServeHTTP(w, r)
				}
			})
			if err := svc.EstablishSession(ctx, "logout-observation", "prn-1"); err != nil {
				t.Fatal(err)
			}
			old, _ := svc.store.GetSessionBinding(ctx, "logout-observation")
			err := svc.EstablishSession(ctx, "logout-observation", "prn-1")
			if !tc.retired {
				if !errs.Is(err, errs.CodeOperationUncertain) {
					t.Fatalf("unobserved Logout reported success: %v", err)
				}
				binding, bindErr := svc.store.GetSessionBinding(ctx, "logout-observation")
				if bindErr != nil || binding.BackendSessionRef != old.BackendSessionRef {
					t.Fatalf("unconfirmed Logout discarded old binding: %+v %v", binding, bindErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if logouts.Load() != 1 || oldObservations.Load() == 0 {
				t.Fatalf("Logout/401 observation missing: logout=%d old-observation=%d", logouts.Load(), oldObservations.Load())
			}
		})
	}
}

type bindingFailureDB struct {
	ControlDB
	oldRef string
	fail   atomic.Bool
}

func (d *bindingFailureDB) Mutate(ctx context.Context, fn func(*sql.Tx) error) error {
	return d.ControlDB.Mutate(ctx, func(tx *sql.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		var ref string
		if err := tx.QueryRowContext(ctx, "SELECT backend_session_ref FROM immich_session_bindings WHERE session_id='write-failure-session'").Scan(&ref); err == nil && ref != d.oldRef && d.fail.Load() {
			return fmt.Errorf("deterministic injected binding publication failure")
		}
		return nil
	})
}

func TestRebindBindingFailureRecoversWithoutNewLogin(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	original := up.srv.Config.Handler
	var issued atomic.Int64
	var mu sync.Mutex
	retired := map[string]bool{}
	up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch r.URL.Path {
		case "/api/auth/login":
			w.Write([]byte(fmt.Sprintf(`{"accessToken":"write-token-%d","userId":"u-uuid-1","isAdmin":false}`, issued.Add(1))))
		case "/api/auth/logout":
			retired[token] = true
			w.Write([]byte(`{"successful":true}`))
		case "/api/users/me":
			if retired[token] {
				w.WriteHeader(401)
			} else {
				w.Write([]byte(`{"id":"u-uuid-1"}`))
			}
		default:
			original.ServeHTTP(w, r)
		}
	})
	if err := svc.EstablishSession(ctx, "write-failure-session", "prn-1"); err != nil {
		t.Fatal(err)
	}
	old, _ := svc.store.GetSessionBinding(ctx, "write-failure-session")
	db := &bindingFailureDB{ControlDB: svc.cfg.DB, oldRef: old.BackendSessionRef}
	db.fail.Store(true)
	cfg := svc.cfg
	cfg.DB = db
	restarted, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.EstablishSession(ctx, "write-failure-session", "prn-1"); err == nil {
		t.Fatal("injected binding publication failure reported success")
	}
	before := issued.Load()
	db.fail.Store(false)
	if err := restarted.EstablishSession(ctx, "write-failure-session", "prn-1"); err != nil {
		t.Fatal(err)
	}
	if issued.Load() != before {
		t.Fatal("binding-write recovery blindly created another token instead of reconciling retained credentials")
	}
}

func TestConcurrentRevokeRejectsRebind(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "concurrent-session", "prn-1"); err != nil {
		t.Fatal(err)
	}
	original := up.srv.Config.Handler
	entered, release := make(chan struct{}), make(chan struct{})
	up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth/logout" {
			close(entered)
			<-release
		}
		original.ServeHTTP(w, r)
	})
	done := make(chan error, 1)
	go func() { done <- svc.RevokeSession(ctx, "concurrent-session") }()
	<-entered
	err := svc.EstablishSession(ctx, "concurrent-session", "prn-1")
	close(release)
	if revokeErr := <-done; revokeErr != nil {
		t.Fatal(revokeErr)
	}
	if err == nil {
		t.Fatal("concurrent rebind succeeded while revoke held an earlier binding; stale revoke can delete the replacement")
	}
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("overlapping credential operation rejection=%v, want OPERATION_IN_PROGRESS (deterministic zero-side-effect conflict)", err)
	}
}

type failingSessionSealer struct{ CredentialSealer }

func (f failingSessionSealer) Seal(ctx context.Context, ref, purpose string, raw []byte) error {
	if purpose == PurposeUserSession {
		return fmt.Errorf("deterministic session seal failure")
	}
	return f.CredentialSealer.Seal(ctx, ref, purpose, raw)
}
func TestRebindSealingFailureRetainsIntent(t *testing.T) {
	ctx := context.Background()
	svc, up, _ := newTestService(t)
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "seal-failure", "prn-1"); err != nil {
		t.Fatal(err)
	}
	old, err := svc.store.GetSessionBinding(ctx, "seal-failure")
	if err != nil {
		t.Fatal(err)
	}
	cfg := svc.cfg
	cfg.Sealer = failingSessionSealer{svc.cfg.Sealer}
	broken, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := broken.EstablishSession(ctx, "seal-failure", "prn-1"); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("seal failure=%v", err)
	}
	pending, err := broken.sessionJournal().Get(ctx, "seal-failure")
	if err != nil {
		t.Fatal(err)
	}
	if pending.OldRef != old.BackendSessionRef || pending.NewRef == "" || pending.Phase != "LOGIN_STARTED" {
		t.Fatalf("recovery references lost: %+v", pending)
	}
	before := len(up.logins)
	recovery, err := NewService(svc.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := recovery.EstablishSession(ctx, "seal-failure", "prn-1"); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unknown token recovery was falsely accepted: %v", err)
	}
	if len(up.logins) != before {
		t.Fatal("unknown login result blindly retried authentication")
	}
	err = recovery.RevokeSession(ctx, "seal-failure")
	var residual *errs.Error
	if !errors.As(err, &residual) || residual.Code != errs.CodeOperationUncertain ||
		residual.Details["newCredentialResidual"] != "POSSIBLY_ISSUED_BUT_UNSEALED" ||
		residual.Details["oldCredentialRevoked"] != "true" {
		t.Fatalf("unknown authorization revoke result = %v, want settled old credential plus explicit possible orphan", err)
	}
	if _, err := recovery.sessionJournal().Get(ctx, "seal-failure"); !isNotFound(err) {
		t.Fatalf("settled crash-window journal remains: %v", err)
	}
	if _, err := recovery.store.GetSessionBinding(ctx, "seal-failure"); !isNotFound(err) {
		t.Fatalf("binding remains after crash-window revocation: %v", err)
	}
	up.mu.Lock()
	newTokenRetired := up.retiredTokens[fmt.Sprintf("tok-session-%d", before)]
	up.mu.Unlock()
	if newTokenRetired {
		t.Fatal("the new unsealed token was silently revoked; its possible residual should be reported honestly")
	}
}

func TestRevokeSettlesJournalWhenNewCredentialRefWasNeverSealed(t *testing.T) {
	svc, up, sealer := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	const session = "unsealed-new-ref"
	if err := svc.EstablishSession(ctx, session, "prn-1"); err != nil {
		t.Fatal(err)
	}
	old, err := svc.store.GetSessionBinding(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	change := sessionchange.Change{
		Kind: "immich", SessionID: session, OperationUid: "isc-crash-window",
		AppInstanceUid: old.AppInstanceUID, PrincipalUid: old.PrincipalUID,
		BackendUserID: "u-uuid-1", OldRef: old.BackendSessionRef,
		NewRef: "sec-not-sealed", Phase: "LOGIN_STARTED",
		UpdatedAt: nowStamp(time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)),
	}
	if err := svc.sessionJournal().Start(ctx, change); err != nil {
		t.Fatal(err)
	}
	oldToken, err := sealer.Open(ctx, old.BackendSessionRef, PurposeUserSession)
	if err != nil {
		t.Fatal(err)
	}
	err = svc.RevokeSession(ctx, session)
	var typed *errs.Error
	if !errors.As(err, &typed) || typed.Code != errs.CodeOperationUncertain ||
		typed.Details["newCredentialResidual"] != "POSSIBLY_ISSUED_BUT_UNSEALED" {
		t.Fatalf("revoke result = %v details=%+v, want an explicit possible-unsealed-token residual", err, typed.Details)
	}
	if typed.Details["oldCredentialRevoked"] != "true" {
		t.Fatalf("revoke result does not prove old credential cleanup: %+v", typed.Details)
	}
	up.mu.Lock()
	oldRetired := up.retiredTokens[string(oldToken)]
	up.mu.Unlock()
	if !oldRetired {
		t.Fatal("old backend credential remains usable")
	}
	if _, err := svc.store.GetSessionBinding(ctx, session); !isNotFound(err) {
		t.Fatalf("old binding remains after revocation: %v", err)
	}
	if _, err := svc.sessionJournal().Get(ctx, session); !isNotFound(err) {
		t.Fatalf("settled crash-window journal remains: %v", err)
	}
}

func TestRebindDeterministicLoginFailurePreservesPreviousSession(t *testing.T) {
	svc, up, _ := newTestService(t)
	ctx := context.Background()
	if _, err := svc.EnsureUser(ctx, "prn-1", "Principal"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "login-failure", "prn-1"); err != nil {
		t.Fatal(err)
	}
	old, err := svc.store.GetSessionBinding(ctx, "login-failure")
	if err != nil {
		t.Fatal(err)
	}
	original := up.srv.Config.Handler
	up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth/login" {
			w.WriteHeader(401)
			return
		}
		original.ServeHTTP(w, r)
	})
	if err := svc.EstablishSession(ctx, "login-failure", "prn-1"); err == nil || errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("deterministic login refusal=%v", err)
	}
	observed, err := svc.store.GetSessionBinding(ctx, "login-failure")
	if err != nil || observed != old {
		t.Fatalf("login refusal lost previous binding: %+v %v", observed, err)
	}
	if up.logouts != 0 {
		t.Fatal("previous credential logged out before replacement login succeeded")
	}
	if _, err := svc.sessionJournal().Get(ctx, "login-failure"); !isNotFound(err) {
		t.Fatalf("deterministically failed login left an ambiguous journal: %v", err)
	}
}
