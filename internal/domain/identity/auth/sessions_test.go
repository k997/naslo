package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// 会话管理测试（naslo-gek → naslo-avp 迁库）：D-20 三件套（行删除/
// DISABLED/恢复世界）与改密吊销旧会话的移植版 + 旧仓 sessions_test.go 的
// 生命期/吊销/观察者测试。权威与存储都在控制库：D-20 的「行删除/禁用」
// 直接施加在 principals 行上（SetPrincipalState / 删行），会话侧纪律不变：
// 每请求查权威、读失败 fail-closed、恢复世界全灭。

// newSessionFixture boots the standard session-test world: the store with a
// credentialed admin (credential epoch 1 after the seeded credential below) and
// the session store opened over it — the credential-change hook wired the
// way production's NewSessionStore call does. Returns the world, the session
// store and the admin's uid.
func newSessionFixture(t *testing.T) (*testWorld, *SessionStore, string) {
	t.Helper()
	w := newTestWorld(t)
	p, ok := w.s.Authenticate(w.s.AdminToken())
	if !ok {
		t.Fatal("bearer auth broken")
	}
	w.seedCredential(p.UID, testPassword, t0)
	ss, err := NewSessionStore(w.s, w.db)
	if err != nil {
		t.Fatalf("NewSessionStore: %v", err)
	}
	return w, ss, p.UID
}

// TestSessionIssueAndResolve pins the issue/resolve shape: 64-hex token,
// hash-only persistence, the double TTL windows, and the single public
// refusal for unknown/empty tokens.
func TestSessionIssueAndResolve(t *testing.T) {
	_, ss, uid := newSessionFixture(t)
	raw, sess, err := ss.Issue(context.Background(), uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if len(raw) != 2*SessionTokenLen {
		t.Fatalf("raw token = %d chars, want %d hex chars from %d bytes", len(raw), 2*SessionTokenLen, SessionTokenLen)
	}
	if sess.TokenHash != TokenHashHex(raw) {
		t.Fatalf("issue shape broken: raw=%q hash=%q", raw, sess.TokenHash)
	}
	if sess.IdleExpiresAt.Sub(sess.IssuedAt) != SessionIdleTTL {
		t.Fatalf("idle window = %v", sess.IdleExpiresAt.Sub(sess.IssuedAt))
	}
	if sess.AbsoluteExpiresAt.Sub(sess.IssuedAt) != SessionAbsoluteTTL {
		t.Fatalf("absolute window = %v", sess.AbsoluteExpiresAt.Sub(sess.IssuedAt))
	}
	got, err := ss.Resolve(context.Background(), raw, t0.Add(time.Second))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.PrincipalUID != uid || got.CredentialEpoch != 1 {
		t.Fatalf("Resolve = %+v", got)
	}
	// A different token never resolves (hex: any changed character is a
	// different value).
	mutated := []byte(raw)
	mutated[0] = 'f'
	if mutated[0] == raw[0] {
		mutated[0] = '0'
	}
	if _, err := ss.Resolve(context.Background(), string(mutated), t0); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("unknown token err = %v, want typed UNAUTHORIZED", err)
	}
	if _, err := ss.Resolve(context.Background(), "", t0); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("empty token err = %v, want typed UNAUTHORIZED", err)
	}
}

// TestIssueRefusesPrincipalOutsideAuthority is the D-20 issue-side port
// (旧仓 TestIssueRefusesMissingPrincipalRow/TestIssueRefusesNonActive):
// a principal the authority does not carry — row deleted, or outside ACTIVE
// — obtains NO session, with the public unauthorized answer and no persisted
// rows (the ghost-login refusal).
func TestIssueRefusesPrincipalOutsideAuthority(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		w, ss, uid := newSessionFixture(t)
		w.dbDeletePrincipalRow(uid)
		_, _, err := ss.Issue(w.ctx, uid, 1, t0)
		if err == nil {
			t.Fatal("session issued for a principal with no authority row (D-20 ghost login)")
		}
		if !errs.Is(err, errs.CodeUnauthorized) {
			t.Fatalf("refusal must be the public UNAUTHORIZED answer, got %v", err)
		}
		if n := w.dbSessionRowCount(uid); n != 0 {
			t.Fatalf("%d session rows persisted for the refused principal", n)
		}
	})
	for _, state := range []string{"DISABLED", "DELETING", "TOMBSTONED", "PROVISIONING"} {
		t.Run(state, func(t *testing.T) {
			w, ss, uid := newSessionFixture(t)
			w.dbSetPrincipalState(uid, state)
			if _, _, err := ss.Issue(w.ctx, uid, 1, t0); !errs.Is(err, errs.CodeUnauthorized) {
				t.Fatalf("session issued/refusal shape wrong for a %s principal: %v", state, err)
			}
		})
	}
}

// TestResolveRefusesDeadPrincipal is the D-20 per-request port: the
// authority is consulted EVERY authentication read — a session never
// outlives its principal row (行删除) or its usable lifecycle (DISABLED) —
// and the dead row is lazily marked REVOKED (the propagation act the change
// should have carried).
func TestResolveRefusesDeadPrincipal(t *testing.T) {
	for name, mutate := range map[string]func(*testWorld, string){
		"missing":  func(w *testWorld, uid string) { w.dbDeletePrincipalRow(uid) },
		"DISABLED": func(w *testWorld, uid string) { w.dbSetPrincipalState(uid, "DISABLED") },
	} {
		t.Run(name, func(t *testing.T) {
			w, ss, uid := newSessionFixture(t)
			raw, _, err := ss.Issue(w.ctx, uid, 1, t0)
			if err != nil {
				t.Fatalf("Issue: %v", err)
			}
			if _, err := ss.Resolve(w.ctx, raw, t0.Add(time.Second)); err != nil {
				t.Fatalf("pre-change Resolve: %v", err)
			}
			mutate(w, uid)
			if _, err := ss.Resolve(w.ctx, raw, t0.Add(2*time.Second)); !errs.Is(err, errs.CodeUnauthorized) {
				t.Fatalf("post-%s Resolve err = %v, want typed UNAUTHORIZED", name, err)
			}
			if state := w.dbSessionState(raw); state != sessionStateRevoked {
				t.Fatalf("persisted state = %q, want lazily REVOKED", state)
			}
		})
	}
}

// TestResolveRefusesStaleCredentialEpoch pins the epoch belt: even when the
// credential-change revocation notification is lost (here the epoch moves
// without the hook — a direct row edit), the per-request epoch comparison
// refuses the session.
func TestResolveRefusesStaleCredentialEpoch(t *testing.T) {
	w, ss, uid := newSessionFixture(t)
	raw, _, err := ss.Issue(w.ctx, uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	// Bump the epoch WITHOUT the credential surface (no hook fires).
	w.dbBumpCredentialEpoch(uid, 2)

	if _, err := ss.Resolve(w.ctx, raw, t0.Add(time.Second)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("stale-epoch Resolve err = %v, want typed UNAUTHORIZED", err)
	}
	if state := w.dbSessionState(raw); state != sessionStateRevoked {
		t.Fatalf("persisted state = %q, want lazily REVOKED", state)
	}
}

// failingAuthority is a PrincipalAuthority whose reads fail — the posture a
// degraded control plane produces. ctx 入参后替身同步改形,拒绝语义逐字
// 不变。
type failingAuthority struct{ err error }

func (f failingAuthority) UsablePrincipal(context.Context, string) (Principal, bool, error) {
	return Principal{}, false, f.err
}

func (f failingAuthority) SessionCredentialEpoch(context.Context, string) (int64, error) {
	return 0, f.err
}

// TestSessionRefusesFailClosedOnAuthorityReadError pins the fail-closed
// contract: an UNRESOLVED authority read is a typed INTERNAL that floats
// out — never a valid session, and never folded into the invalid-session
// answer (identity-security.md §6 NX-0505④: 仅已验证的缺失是 deny).
func TestSessionRefusesFailClosedOnAuthorityReadError(t *testing.T) {
	w, ss, uid := newSessionFixture(t)
	raw, _, err := ss.Issue(w.ctx, uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	ss.authority = failingAuthority{errors.New("authority read failed")}

	if _, err := ss.Resolve(w.ctx, raw, t0.Add(time.Second)); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("Resolve under a failing authority = %v, want typed INTERNAL (fail-closed, floated out)", err)
	}
	if _, _, err := ss.Issue(w.ctx, uid, 1, t0); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("Issue under a failing authority = %v, want typed INTERNAL", err)
	}
	// The unresolved reads touched nothing.
	if n := w.dbSessionRowCount(uid); n != 1 {
		t.Fatalf("session rows = %d, want the single pre-existing row", n)
	}
	if state := w.dbSessionState(raw); state != sessionStateActive {
		t.Fatalf("persisted state = %q, want still ACTIVE (an unresolved read marks nothing)", state)
	}
}

// TestSessionIdleExpirySlidesAndExpires is the old repo's sliding-window
// port plus the monotonic guard: activity extends the idle window, an
// earlier wall clock never shortens it (the guard lives in the SQL:
// `AND idle_expires_at < ?`), and the expiry is lazily persisted.
func TestSessionIdleExpirySlidesAndExpires(t *testing.T) {
	w, ss, uid := newSessionFixture(t)
	raw, _, err := ss.Issue(w.ctx, uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	// Activity keeps the session alive past the original idle window and
	// slides the deadline (20m + 30m idle = 50m).
	if _, err := ss.Resolve(w.ctx, raw, t0.Add(20*time.Minute)); err != nil {
		t.Fatalf("session refused inside idle window: %v", err)
	}
	// 45m in: the slid window (50m) is what keeps this alive; the slide
	// moves it to 75m.
	if got, err := ss.Resolve(w.ctx, raw, t0.Add(45*time.Minute)); err != nil {
		t.Fatalf("slid window did not extend the session: %v", err)
	} else if want := t0.Add(75 * time.Minute); !got.IdleExpiresAt.Equal(want) {
		t.Fatalf("slid idle deadline = %v, want %v", got.IdleExpiresAt, want)
	}
	// An earlier wall clock must not shorten the window: the deadline stays
	// at 75m and the resolved view reports the STORED (later) value.
	if got, err := ss.Resolve(w.ctx, raw, t0.Add(10*time.Minute)); err != nil {
		t.Fatalf("resolve at an earlier clock refused: %v", err)
	} else if want := t0.Add(75 * time.Minute); !got.IdleExpiresAt.Equal(want) {
		t.Fatalf("earlier activity shortened the idle deadline to %v, want %v (monotonic slide)", got.IdleExpiresAt, want)
	}
	// 80 minutes after the last effective use (75m window) the session is
	// dead.
	if _, err := ss.Resolve(w.ctx, raw, t0.Add(80*time.Minute)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("idle-expired session accepted: %v", err)
	}
	if state := w.dbSessionState(raw); state != sessionStateExpired {
		t.Fatalf("persisted state = %q, want lazily EXPIRED", state)
	}
}

// TestSessionAbsoluteExpiry is the old repo's absolute-TTL port: continuous
// activity inside the idle window cannot extend the 12h deadline.
func TestSessionAbsoluteExpiry(t *testing.T) {
	w, ss, uid := newSessionFixture(t)
	raw, _, err := ss.Issue(w.ctx, uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	cur := t0
	for {
		next := cur.Add(29 * time.Minute)
		if next.After(t0.Add(11*time.Hour + 58*time.Minute)) {
			break
		}
		if _, err := ss.Resolve(w.ctx, raw, next); err != nil {
			t.Fatalf("session refused at %v despite activity: %v", next, err)
		}
		cur = next
	}
	if _, err := ss.Resolve(w.ctx, raw, t0.Add(12*time.Hour+time.Minute)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("absolute-expired session accepted: %v", err)
	}
	if state := w.dbSessionState(raw); state != sessionStateExpired {
		t.Fatalf("persisted state = %q, want lazily EXPIRED", state)
	}
}

// TestSessionRevokePersists is the logout port: the revocation is durable,
// the refused session never resolves, and a double revoke is a no-op.
func TestSessionRevokePersists(t *testing.T) {
	w, ss, uid := newSessionFixture(t)
	raw, _, err := ss.Issue(w.ctx, uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	revoked, err := ss.Revoke(w.ctx, raw)
	if err != nil || !revoked {
		t.Fatalf("Revoke: revoked=%v err=%v", revoked, err)
	}
	if _, err := ss.Resolve(w.ctx, raw, t0.Add(time.Second)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("revoked session accepted: %v", err)
	}
	revoked, err = ss.Revoke(w.ctx, raw)
	if err != nil || revoked {
		t.Fatalf("second Revoke: revoked=%v err=%v", revoked, err)
	}
	if state := w.dbSessionState(raw); state != sessionStateRevoked {
		t.Fatalf("persisted state = %q, want REVOKED", state)
	}
}

// TestRestoreWorldRevokesAllSessions is the D-20 restored-world port: after
// a restore/replace-world, EVERY pre-restore ACTIVE session is dead in one
// commit — old logins never survive (identity-security.md §2; architecture.md
// §13 凭据恢复后撤销旧会话). Already-dead rows stay dead and notify nobody;
// a second AllRevoke is a no-op.
func TestRestoreWorldRevokesAllSessions(t *testing.T) {
	w, ss, adminUID := newSessionFixture(t)
	w.addPrincipal("usr-a", "alice")
	adminRaw, _, err := ss.Issue(w.ctx, adminUID, 1, t0)
	if err != nil {
		t.Fatalf("Issue admin: %v", err)
	}
	aRaw1, _, err := ss.Issue(w.ctx, "usr-a", 1, t0)
	if err != nil {
		t.Fatalf("Issue usr-a: %v", err)
	}
	aRaw2, _, err := ss.Issue(w.ctx, "usr-a", 1, t0)
	if err != nil {
		t.Fatalf("Issue usr-a 2: %v", err)
	}
	// One already-revoked session: AllRevoke neither revokes nor notifies
	// for it.
	if _, err := ss.Revoke(w.ctx, aRaw2); err != nil {
		t.Fatalf("Revoke: %v", err)
	}

	var notified []string
	ss.OnRevoke(func(principalUID, tokenHash string) {
		notified = append(notified, principalUID+"|"+tokenHash)
	})

	n, err := ss.AllRevoke(w.ctx)
	if err != nil || n != 2 {
		t.Fatalf("AllRevoke = %d, %v; want 2 (the ACTIVE rows)", n, err)
	}
	for _, raw := range []string{adminRaw, aRaw1, aRaw2} {
		if _, err := ss.Resolve(w.ctx, raw, t0.Add(time.Second)); !errs.Is(err, errs.CodeUnauthorized) {
			t.Fatalf("restored world accepted a pre-restore session: %v", err)
		}
		if state := w.dbSessionState(raw); state != sessionStateRevoked {
			t.Fatalf("persisted state = %q, want REVOKED", state)
		}
	}
	// The observers saw one empty-hash notification per affected principal,
	// in AllRevoke's deterministic order: sorted by principal UID. The
	// expected order must be built by sorting the UIDs and THEN appending
	// the separator — sorting the composite "uid|hash" strings instead
	// flips the order whenever one UID is a strict prefix of another,
	// because '|' (0x7C) sorts after every base64url UID character
	// (naslo-ghbx: adminUID "usr-a…" made "usr-a" its prefix, ~1/64 runs).
	wantUIDs := []string{"usr-a", adminUID}
	sort.Strings(wantUIDs)
	want := make([]string, len(wantUIDs))
	for i, uid := range wantUIDs {
		want[i] = uid + "|"
	}
	if len(notified) != len(want) || notified[0] != want[0] || notified[1] != want[1] {
		t.Fatalf("observers got %v, want the empty-hash notifications in UID order %v", notified, want)
	}
	// A second AllRevoke finds nothing ACTIVE and notifies nobody.
	before := len(notified)
	if n, err := ss.AllRevoke(w.ctx); err != nil || n != 0 {
		t.Fatalf("second AllRevoke = %d, %v; want 0, nil", n, err)
	}
	if len(notified) != before {
		t.Fatal("the no-op AllRevoke notified the observers")
	}
}

// TestRestoreWorldRevokeNotifiesInSortedUIDOrder pins AllRevoke's
// notification order with a DETERMINISTIC prefix case (naslo-ghbx): the
// affected UIDs are chosen so one is a strict prefix of the other
// ("usr-a" < "usr-aa"), the exact shape the random admin UID hit ~1/64
// runs. The contract is sorted by principal UID — "usr-a|" notifies
// before "usr-aa|" — NOT the sort of the composite "uid|hash" strings,
// where '|' (0x7C) would order "usr-aa|" first.
func TestRestoreWorldRevokeNotifiesInSortedUIDOrder(t *testing.T) {
	w, ss, _ := newSessionFixture(t)
	w.addPrincipal("usr-a", "alice")
	w.addPrincipal("usr-aa", "alice-prefixed")
	if _, _, err := ss.Issue(w.ctx, "usr-a", 1, t0); err != nil {
		t.Fatalf("Issue usr-a: %v", err)
	}
	if _, _, err := ss.Issue(w.ctx, "usr-aa", 1, t0); err != nil {
		t.Fatalf("Issue usr-aa: %v", err)
	}

	var notified []string
	ss.OnRevoke(func(principalUID, tokenHash string) {
		notified = append(notified, principalUID+"|"+tokenHash)
	})

	n, err := ss.AllRevoke(w.ctx)
	if err != nil || n != 2 {
		t.Fatalf("AllRevoke = %d, %v; want 2 (the ACTIVE rows)", n, err)
	}
	// Exact order: the admin holds no session here, so the two chosen
	// UIDs are the whole notification set — no randomness in the input.
	want := []string{"usr-a|", "usr-aa|"}
	if len(notified) != len(want) || notified[0] != want[0] || notified[1] != want[1] {
		t.Fatalf("observers got %v, want the UID-sorted empty-hash notifications %v", notified, want)
	}
}

// TestCredentialChangeRevokesOldSessions pins the credential→session hook
// (改密吊销旧会话): a password reset immediately revokes the principal's
// sessions — durably, not merely at their next epoch read — and only the
// target's sessions die. A session issued after the reset (new epoch) works.
func TestCredentialChangeRevokesOldSessions(t *testing.T) {
	w, ss, uid := newSessionFixture(t)
	w.addPrincipal("usr-a", "alice")

	oldRaw, _, err := ss.Issue(w.ctx, uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue admin: %v", err)
	}
	otherRaw, _, err := ss.Issue(w.ctx, "usr-a", 1, t0)
	if err != nil {
		t.Fatalf("Issue usr-a: %v", err)
	}

	newEpoch, established, err := w.s.EstablishDerivedCredentialAudited(w.ctx, uid,
		mustDerive(t, "another fine password indeed"), t0.Add(time.Minute), seedAuditActor)
	if err != nil || newEpoch != 2 || established {
		t.Fatalf("audited reset: epoch=%d established=%v err=%v", newEpoch, established, err)
	}
	// The OLD session is dead now, not just at its next epoch read.
	if _, err := ss.Resolve(w.ctx, oldRaw, t0.Add(2*time.Minute)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("pre-reset session accepted after the credential change: %v", err)
	}
	if state := w.dbSessionState(oldRaw); state != sessionStateRevoked {
		t.Fatalf("persisted state = %q, want REVOKED by the credential hook", state)
	}
	// Only the target's sessions died.
	if _, err := ss.Resolve(w.ctx, otherRaw, t0.Add(2*time.Minute)); err != nil {
		t.Fatalf("untouched principal's session refused: %v", err)
	}
	// A post-reset login issues a session that resolves (the new epoch).
	newRaw, _, err := ss.Issue(w.ctx, uid, newEpoch, t0.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("Issue after reset: %v", err)
	}
	if _, err := ss.Resolve(w.ctx, newRaw, t0.Add(4*time.Minute)); err != nil {
		t.Fatalf("post-reset session refused: %v", err)
	}

	// The revocation is durable across a reload of both halves (same
	// control DB, fresh stores).
	st2 := mustBootstrapDB(t, w.dir, w.db, w.mk)
	ss2, err := NewSessionStore(st2, w.db)
	if err != nil {
		t.Fatalf("re-Open SessionStore: %v", err)
	}
	if _, err := ss2.Resolve(w.ctx, oldRaw, t0.Add(5*time.Minute)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("reloaded world accepted the pre-reset session: %v", err)
	}
	if _, err := ss2.Resolve(w.ctx, newRaw, t0.Add(5*time.Minute)); err != nil {
		t.Fatalf("reloaded world refused the post-reset session: %v", err)
	}
}

// TestBootstrapClaimRevokesAdoptedPrincipalSessions pins the claim's
// credential half firing the same hook: the adopted principal's pre-claim
// sessions die with the new password, and the compensation
// (RollbackBootstrapClaim) does not resurrect them.
func TestBootstrapClaimRevokesAdoptedPrincipalSessions(t *testing.T) {
	w, ss, _ := newSessionFixture(t)
	const adoptedUID = "usr-established"
	w.addPrincipal(adoptedUID, "established")
	oldRaw, _, err := ss.Issue(w.ctx, adoptedUID, 1, t0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	token := w.s.AdminToken()
	if _, _, ok := w.s.ClaimBootstrapWithPasswordForAdoption(w.ctx, token, testPassword, adoptedUID, 1001, t0.Add(time.Minute)); !ok {
		t.Fatal("adoption claim failed")
	}
	if _, err := ss.Resolve(w.ctx, oldRaw, t0.Add(2*time.Minute)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("pre-claim session accepted after the adoption claim: %v", err)
	}
	if state := w.dbSessionState(oldRaw); state != sessionStateRevoked {
		t.Fatalf("persisted state = %q, want REVOKED by the claim hook", state)
	}
	// The compensation restores the pre-claim credential but never the
	// killed sessions (the conservative direction — a re-armable session
	// over a restored credential would be the non-conservative half-state).
	if ok, rbErr := w.s.RollbackBootstrapClaim(token); !ok || rbErr != nil {
		t.Fatalf("RollbackBootstrapClaim = %v, %v", ok, rbErr)
	}
	if _, err := ss.Resolve(w.ctx, oldRaw, t0.Add(3*time.Minute)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("compensation resurrected the killed session: %v", err)
	}
}

// TestSessionRevocationNotifiesTeardownObserver is the old repo's stream
// teardown seam port: a durable revocation notifies the registered observers
// with the principal and the token hash; a whole-principal or restore-world
// kill notifies with an empty hash; non-matching revocations notify nobody.
func TestSessionRevocationNotifiesTeardownObserver(t *testing.T) {
	w, ss, adminUID := newSessionFixture(t)
	w.addPrincipal("usr-a", "alice")

	var notified []string
	ss.OnRevoke(func(principalUID, tokenHash string) {
		notified = append(notified, principalUID+"|"+tokenHash)
	})

	adminRaw, _, err := ss.Issue(w.ctx, adminUID, 1, t0)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if ok, err := ss.Revoke(w.ctx, adminRaw); err != nil || !ok {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	if len(notified) != 1 || notified[0] != adminUID+"|"+TokenHashHex(adminRaw) {
		t.Fatalf("observer got %v, want one %s|<hash> notification", notified, adminUID)
	}

	// An unrelated session's logout does not notify for this one.
	aRaw, _, err := ss.Issue(w.ctx, "usr-a", 1, t0)
	if err != nil {
		t.Fatalf("issue 2: %v", err)
	}
	if ok, err := ss.Revoke(w.ctx, aRaw); err != nil || !ok {
		t.Fatalf("revoke 2: %v %v", ok, err)
	}
	if len(notified) != 2 || notified[1] != "usr-a|"+TokenHashHex(aRaw) {
		t.Fatalf("observer got %v, want the usr-a hash notification second", notified)
	}

	// The propagation shape: empty hash, once per principal.
	if _, _, err := ss.Issue(w.ctx, "usr-a", 1, t0); err != nil {
		t.Fatalf("issue 3: %v", err)
	}
	if n, err := ss.RevokePrincipalSessions(w.ctx, "usr-a"); err != nil || n != 1 {
		t.Fatalf("RevokePrincipalSessions = %d, %v", n, err)
	}
	if len(notified) != 3 || notified[2] != "usr-a|" {
		t.Fatalf("observer got %v, want the usr-a empty-hash notification third", notified)
	}

	// A no-op revocation (unknown token, already-dead session) notifies
	// nobody.
	before := len(notified)
	if ok, _ := ss.Revoke(w.ctx, "not-a-session-token"); ok {
		t.Fatal("unknown token revoked")
	}
	if _, err := ss.Revoke(w.ctx, adminRaw); err != nil {
		t.Fatalf("double revoke errored: %v", err)
	}
	if n, err := ss.RevokePrincipalSessions(w.ctx, "usr-nobody"); err != nil || n != 0 {
		t.Fatalf("RevokePrincipalSessions(nobody) = %d, %v", n, err)
	}
	if len(notified) != before {
		t.Fatalf("observers got %v, want no notifications from no-op revocations", notified)
	}
}

// TestSessionStorePersistsAcrossReload pins the DB medium: sessions survive
// a restart (fresh stores over the same control DB), dead ones stay dead,
// and the bootstrap window file keeps its 0600 mode. sessions.json 不复存
// 在——持久性归 sqlite(WAL+FULL),文件面只剩 principals.json。
func TestSessionStorePersistsAcrossReload(t *testing.T) {
	w := newTestWorld(t)
	dir, db, mk := w.dir, w.db, w.mk
	p, ok := w.s.Authenticate(w.s.AdminToken())
	if !ok {
		t.Fatal("bearer auth broken")
	}
	w.seedCredential(p.UID, testPassword, t0)
	ss, err := NewSessionStore(w.s, db)
	if err != nil {
		t.Fatalf("NewSessionStore: %v", err)
	}
	liveRaw, _, err := ss.Issue(w.ctx, p.UID, 1, t0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	deadRaw, _, err := ss.Issue(w.ctx, p.UID, 1, t0)
	if err != nil {
		t.Fatalf("Issue 2: %v", err)
	}
	if ok, err := ss.Revoke(w.ctx, deadRaw); err != nil || !ok {
		t.Fatalf("Revoke: %v %v", ok, err)
	}

	// Reload both halves from the same control DB.
	st2 := mustBootstrapDB(t, dir, db, mk)
	ss2, err := NewSessionStore(st2, db)
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}
	if _, err := ss2.Resolve(w.ctx, liveRaw, t0.Add(time.Second)); err != nil {
		t.Fatalf("live session lost across reload: %v", err)
	}
	if _, err := ss2.Resolve(w.ctx, deadRaw, t0.Add(time.Second)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("dead session revived across reload: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, PrincipalsFileName))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("store file mode = %v, want 0600", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(dir, "sessions.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sessions.json stat err = %v, want NotNotExist (the file store is gone)", err)
	}
}

// TestSessionDeadRowRetentionBound pins the retention bound the SQL medium
// enforces inside the terminal-marking transaction: dead rows past
// maxDeadSessions are dropped oldest-expiry-first and ACTIVE rows are never
// touched — the every-request slide cannot grow the table without bound.
func TestSessionDeadRowRetentionBound(t *testing.T) {
	w, ss, uid := newSessionFixture(t)
	liveRaw, _, err := ss.Issue(w.ctx, uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	// Stuff the table with maxDeadSessions+5 synthetic dead rows (the test
	// is about the retention bound, not the issue path).
	err = w.db.Mutate(w.ctx, func(tx *sql.Tx) error {
		for i := range maxDeadSessions + 5 {
			hash := "dead-" + strings.Repeat("0", 59) + fmt.Sprintf("%04x", i)
			if _, err := tx.ExecContext(w.ctx,
				`INSERT INTO sessions (token_hash, principal_uid, credential_epoch, issued_at, idle_expires_at, absolute_expires_at, state)
				 VALUES (?, ?, 1, '2020-01-01T00:00:00.000000000Z', '2020-01-01T00:30:00.000000000Z', ?, 'EXPIRED')`,
				hash, uid, fmt.Sprintf("2021-01-01T00:00:%02d.000000000Z", i%60)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("insert dead rows: %v", err)
	}
	if n := w.dbSessionDeadCount(); n != maxDeadSessions+5 {
		t.Fatalf("fixture dead rows = %d, want %d", n, maxDeadSessions+5)
	}
	// 触发一次终态标记(把 live 行用坏):修剪在终态标记同一 Mutate 内。
	if _, err := ss.Resolve(w.ctx, liveRaw, t0.Add(90*time.Minute)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("expire the live row: %v", err)
	}
	if n := w.dbSessionDeadCount(); n != maxDeadSessions {
		t.Fatalf("retained dead rows = %d, want the cap %d", n, maxDeadSessions)
	}
}

// dbSessionDeadCount 统计死行(REVOKED/EXPIRED)数量。
func (w *testWorld) dbSessionDeadCount() int {
	w.t.Helper()
	var n int
	err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(w.ctx,
			`SELECT count(*) FROM sessions WHERE state <> 'ACTIVE'`).Scan(&n)
	})
	if err != nil {
		w.t.Fatalf("count dead sessions: %v", err)
	}
	return n
}

// ListSessions/RevokeByHashPrefix(naslo-0t4.5.5 自助查看/单撤):
// 列表只含本主体 ACTIVE 会话且 oldest-first;前缀撤销只够得着自己的
// 会话;多匹配 typed 拒绝不猜;撤销触发 OnRevoke(拆流观察者)。
func TestListAndRevokeByHashPrefix(t *testing.T) {
	w := newTestWorld(t)
	ss, err := NewSessionStore(w.s, w.db)
	if err != nil {
		t.Fatal(err)
	}
	w.addPrincipal("usr-a", "alice")
	w.addPrincipal("usr-b", "bob")
	now := time.Now()

	rawA, _, err := ss.Issue(w.ctx, "usr-a", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ss.Issue(w.ctx, "usr-a", 1, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ss.Issue(w.ctx, "usr-b", 1, now); err != nil {
		t.Fatal(err)
	}

	rows, err := ss.ListSessions(w.ctx, "usr-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("usr-a sessions = %d, want 2 (self-scope only)", len(rows))
	}
	if !rows[0].IssuedAt.Before(rows[1].IssuedAt) {
		t.Fatalf("sessions not oldest-first: %v %v", rows[0].IssuedAt, rows[1].IssuedAt)
	}

	// 前缀撤销:usr-b 的前缀够不到 usr-a 的会话。
	prefixA := TokenHashHex(rawA)[:SessionIDPrefixLen]
	revoked, err := ss.RevokeByHashPrefix(w.ctx, "usr-b", prefixA)
	if err != nil || revoked {
		t.Fatalf("cross-principal prefix revoke = %v %v, want false nil", revoked, err)
	}
	// 本主体撤销成功,OnRevoke 收到 (uid, hash)。
	var gotUID, gotHash string
	ss.OnRevoke(func(uid, hash string) { gotUID, gotHash = uid, hash })
	hashA := TokenHashHex(rawA)
	revoked, err = ss.RevokeByHashPrefix(w.ctx, "usr-a", prefixA)
	if err != nil || !revoked {
		t.Fatalf("self prefix revoke = %v %v, want true nil", revoked, err)
	}
	if gotUID != "usr-a" || gotHash != hashA {
		t.Fatalf("OnRevoke = %q %q, want usr-a %s", gotUID, gotHash, hashA)
	}
	// 已撤销的会话再次撤销:false,不再通知。
	if revoked, err = ss.RevokeByHashPrefix(w.ctx, "usr-a", prefixA); err != nil || revoked {
		t.Fatalf("re-revoke = %v %v, want false nil", revoked, err)
	}
	// 撤销后 raw token 立即失效(旧凭据即时失效,验收)。
	if _, err := ss.Resolve(w.ctx, rawA, now.Add(time.Second)); err == nil {
		t.Fatalf("revoked token still resolves")
	}

	// 短前缀:typed SCHEMA_INVALID。
	if _, err := ss.RevokeByHashPrefix(w.ctx, "usr-a", "abc"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("short prefix = %v, want typed SCHEMA_INVALID", err)
	}
}
