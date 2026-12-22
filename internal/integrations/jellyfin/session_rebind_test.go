package jellyfin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/integrations/sessionchange"
)

func TestRebindRejectsLivePreviousCredential(t *testing.T) {
	fx := newServiceFixture(t)
	fx.up.qcEnabled = true
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.EstablishSession(ctx, "rebind-session", "principal-1", "Alice"); err != nil {
		t.Fatal(err)
	}
	previous, err := fx.store.GetSessionBinding(ctx, "rebind-session")
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1")
	if err != nil {
		t.Fatal(err)
	}
	original := fx.up.srv.Config.Handler
	fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Users/Me" {
			w.Write([]byte(fmt.Sprintf(`{"Id":%q}`, mapping.BackendUserID)))
			return
		}
		original.ServeHTTP(w, r)
	})
	if err := fx.svc.EstablishSession(ctx, "rebind-session", "principal-1", "Alice"); !isCode(err, errs.CodeOperationUncertain) {
		t.Fatalf("rebind reported success without observing previous token invalidation: %v", err)
	}
	observed, err := fx.store.GetSessionBinding(ctx, previous.SessionID)
	if err != nil || observed.BackendSessionRef != previous.BackendSessionRef {
		t.Fatalf("unconfirmed rebind replaced previous binding: %+v err=%v", observed, err)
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
		if err := tx.QueryRowContext(ctx, "SELECT backend_session_ref FROM jellyfin_session_bindings WHERE session_id='write-failure-session'").Scan(&ref); err == nil && ref != d.oldRef && d.fail.Load() {
			return fmt.Errorf("deterministic injected binding publication failure")
		}
		return nil
	})
}

func TestRebindBindingFailureRecoversWithoutNewLogin(t *testing.T) {
	fx := newServiceFixture(t)
	fx.up.qcEnabled = true
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.EstablishSession(ctx, "write-failure-session", "principal-1", "Alice"); err != nil {
		t.Fatal(err)
	}
	old, _ := fx.store.GetSessionBinding(ctx, "write-failure-session")
	oldToken, _ := fx.svc.userToken(ctx, old.BackendSessionRef)
	mapping, _ := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1")
	db := &bindingFailureDB{ControlDB: fx.svc.cfg.DB, oldRef: old.BackendSessionRef}
	db.fail.Store(true)
	cfg := fx.svc.cfg
	cfg.DB = db
	svc, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	original := fx.up.srv.Config.Handler
	var replaced atomic.Bool
	fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Users/AuthenticateWithQuickConnect" {
			replaced.Store(true)
		}
		if r.URL.Path == "/Users/Me" {
			if replaced.Load() && strings.Contains(r.Header.Get("Authorization"), `Token="`+oldToken+`"`) {
				w.WriteHeader(401)
			} else {
				w.Write([]byte(fmt.Sprintf(`{"Id":%q}`, mapping.BackendUserID)))
			}
			return
		}
		original.ServeHTTP(w, r)
	})
	if err := svc.EstablishSession(ctx, "write-failure-session", "principal-1", "Alice"); err == nil {
		t.Fatal("injected binding publication failure reported success")
	}
	before := fx.up.tokenSeq.Load()
	db.fail.Store(false)
	if err := svc.EstablishSession(ctx, "write-failure-session", "principal-1", "Alice"); err != nil {
		t.Fatal(err)
	}
	if fx.up.tokenSeq.Load() != before {
		t.Fatal("binding-write recovery blindly created another token instead of reconciling retained credentials")
	}
}

func TestConcurrentRevokeRejectsRebind(t *testing.T) {
	fx := newServiceFixture(t)
	fx.up.qcEnabled = true
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.EstablishSession(ctx, "concurrent-session", "principal-1", "Alice"); err != nil {
		t.Fatal(err)
	}
	original := fx.up.srv.Config.Handler
	entered, release := make(chan struct{}), make(chan struct{})
	fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Sessions/Logout" {
			close(entered)
			<-release
		}
		original.ServeHTTP(w, r)
	})
	done := make(chan error, 1)
	go func() { done <- fx.svc.RevokeSession(ctx, "concurrent-session") }()
	<-entered
	err := fx.svc.EstablishSession(ctx, "concurrent-session", "principal-1", "Alice")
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
	fx := newServiceFixture(t)
	fx.up.qcEnabled = true
	svc := fx.svc
	if _, err := svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.EstablishSession(ctx, "seal-failure", "principal-1", "Alice"); err != nil {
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
	if err := broken.EstablishSession(ctx, "seal-failure", "principal-1", "Alice"); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("seal failure=%v", err)
	}
	pending, err := broken.sessionJournal().Get(ctx, "seal-failure")
	if err != nil {
		t.Fatal(err)
	}
	if pending.OldRef != old.BackendSessionRef || pending.NewRef == "" || pending.Phase != "LOGIN_STARTED" {
		t.Fatalf("recovery references lost: %+v", pending)
	}
	before := fx.up.tokenSeq.Load()
	recovery, err := NewService(svc.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := recovery.EstablishSession(ctx, "seal-failure", "principal-1", "Alice"); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unknown token recovery was falsely accepted: %v", err)
	}
	if fx.up.tokenSeq.Load() != before {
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
	if fx.up.rejectedTokens[fmt.Sprintf("tok-%d", before)] {
		t.Fatal("the new unsealed token was silently revoked; its possible residual should be reported honestly")
	}
}

func TestRevokeSettlesJournalWhenNewCredentialRefWasNeverSealed(t *testing.T) {
	fx := newServiceFixture(t)
	fx.up.qcEnabled = true
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatal(err)
	}
	const session = "unsealed-new-ref"
	if err := fx.svc.EstablishSession(ctx, session, "principal-1", "Alice"); err != nil {
		t.Fatal(err)
	}
	old, err := fx.store.GetSessionBinding(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1")
	if err != nil {
		t.Fatal(err)
	}
	change := sessionchange.Change{
		Kind: "jellyfin", SessionID: session, OperationUid: "jsc-crash-window",
		AppInstanceUid: old.AppInstanceUID, PrincipalUid: old.PrincipalUID,
		BackendUserID: mapping.BackendUserID, OldRef: old.BackendSessionRef,
		NewRef: sessionDeviceRefPrefix + "not-sealed", Phase: "LOGIN_STARTED",
		UpdatedAt: nowStamp(testEpoch()),
	}
	if err := fx.svc.sessionJournal().Start(ctx, change); err != nil {
		t.Fatal(err)
	}
	oldToken, err := fx.sealer.Open(ctx, old.BackendSessionRef, PurposeUserSession)
	if err != nil {
		t.Fatal(err)
	}
	err = fx.svc.RevokeSession(ctx, session)
	var typed *errs.Error
	if !errors.As(err, &typed) || typed.Code != errs.CodeOperationUncertain ||
		typed.Details["newCredentialResidual"] != "POSSIBLY_ISSUED_BUT_UNSEALED" {
		t.Fatalf("revoke result = %v details=%+v, want an explicit possible-unsealed-token residual", err, typed.Details)
	}
	if typed.Details["oldCredentialRevoked"] != "true" {
		t.Fatalf("revoke result does not prove old credential cleanup: %+v", typed.Details)
	}
	if !fx.up.rejectedTokens[string(oldToken)] {
		t.Fatal("old backend credential remains usable")
	}
	if _, err := fx.store.GetSessionBinding(ctx, session); !isNotFound(err) {
		t.Fatalf("old binding remains after revocation: %v", err)
	}
	if _, err := fx.svc.sessionJournal().Get(ctx, session); !isNotFound(err) {
		t.Fatalf("settled crash-window journal remains: %v", err)
	}
}

// TestRebindDeterministicLoginFailurePreservesPreviousSession(immich 同形,
// session_rebind_test.go:290):journal.Start 之后的确定性上游拒绝(Authorize
// 401 → client 层 upstreamError 折 CodeDependencyBlocked+backend_auth_
// invalid)必须清除过渡行后原样上抛 typed 拒绝,旧绑定原样,重试可成功;
// 不得折叠 OPERATION_UNCERTAIN 把重绑 journal 永久卡死(§7 重绑语义)。
func TestRebindDeterministicLoginFailurePreservesPreviousSession(t *testing.T) {
	fx := newServiceFixture(t)
	fx.up.qcEnabled = true
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.EstablishSession(ctx, "login-failure", "principal-1", "Alice"); err != nil {
		t.Fatal(err)
	}
	old, err := fx.store.GetSessionBinding(ctx, "login-failure")
	if err != nil {
		t.Fatal(err)
	}
	original := fx.up.srv.Config.Handler
	var logouts atomic.Int64
	fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/QuickConnect/Authorize" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/Sessions/Logout" {
			logouts.Add(1)
		}
		original.ServeHTTP(w, r)
	})
	err = fx.svc.EstablishSession(ctx, "login-failure", "principal-1", "Alice")
	if !errs.Is(err, errs.CodeDependencyBlocked) || mediaState(err) != stateBackendAuthInvalid {
		t.Fatalf("deterministic login refusal=%v", err)
	}
	observed, bindErr := fx.store.GetSessionBinding(ctx, "login-failure")
	if bindErr != nil || observed != old {
		t.Fatalf("login refusal lost previous binding: %+v %v", observed, bindErr)
	}
	if logouts.Load() != 0 {
		t.Fatal("previous credential was logged out before replacement login succeeded")
	}
	if _, jErr := fx.svc.sessionJournal().Get(ctx, "login-failure"); !isNotFound(jErr) {
		t.Fatalf("deterministically failed login left an ambiguous journal: %v", jErr)
	}
	// 解除注入后重试必须成功且无残留 pending 行(卡死态下恒 UNCERTAIN)。
	fx.up.srv.Config.Handler = original
	if err := fx.svc.EstablishSession(ctx, "login-failure", "principal-1", "Alice"); err != nil {
		t.Fatal(err)
	}
	rebound, err := fx.store.GetSessionBinding(ctx, "login-failure")
	if err != nil {
		t.Fatal(err)
	}
	if rebound.BackendSessionRef == old.BackendSessionRef {
		t.Fatal("retry after cleared deterministic failure did not establish a new binding")
	}
	if _, jErr := fx.svc.sessionJournal().Get(ctx, "login-failure"); !isNotFound(jErr) {
		t.Fatalf("successful retry left a pending journal row: %v", jErr)
	}
}
