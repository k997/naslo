// Bootstrap token lifecycle tests (docs/lessons/identity-security.md §2 首装
// bootstrap: "root-only 本地一次性 15 min bootstrap token，原子认领"): the
// token is a bearer credential ONLY inside its 15-minute window, the claim
// consumes it durably (a restart cannot revive it), and RequireFreshBootstrap
// reports the boot-visible fact.

package auth

import (
	"path/filepath"
	"testing"
	"time"
)

// atTime replaces the store clock with a fixed one.
func atTime(s *Store, t time.Time) { s.now = func() time.Time { return t } }

func TestRequireFreshBootstrapFreshStore(t *testing.T) {
	s := newTestStore(t)
	if err := s.RequireFreshBootstrap(); err != nil {
		t.Fatalf("fresh store: RequireFreshBootstrap = %v, want nil", err)
	}
}

func TestBootstrapTokenExpiresAfter15Minutes(t *testing.T) {
	s := newTestStore(t)
	token := s.AdminToken()
	mint := time.Now().UTC().Add(-time.Minute) // inside the window
	s.bootstrapIssuedAt = mint

	if _, ok := s.Authenticate(token); !ok {
		t.Fatal("token refused inside its 15-minute window")
	}
	if err := s.RequireFreshBootstrap(); err != nil {
		t.Fatalf("inside window: RequireFreshBootstrap = %v, want nil", err)
	}

	// 15 min + 1 s: the bearer is dead for EVERY purpose.
	after := mint.Add(BootstrapTTL).Add(time.Second)
	atTime(s, after)
	if _, ok := s.Authenticate(token); ok {
		t.Fatal("expired bootstrap token still authenticates")
	}
	if err := s.RequireFreshBootstrap(); err == nil {
		t.Fatal("expired bootstrap token reported fresh to boot")
	}
	// Claiming an expired token is refused: no stale credential may be
	// spent to look current.
	if s.ClaimBootstrapToken(token) {
		t.Fatal("expired token claimed")
	}
}

func TestClaimedBootstrapTokenNeverRevives(t *testing.T) {
	w := newTestWorld(t)
	s := w.s
	token := s.AdminToken()

	if _, ok := s.Authenticate(token); !ok {
		t.Fatal("bearer auth broken before claim")
	}
	if !s.ClaimBootstrapToken(token) {
		t.Fatal("claim refused")
	}
	if s.ClaimBootstrapToken(token) {
		t.Fatal("token claimed twice in-process")
	}
	if _, ok := s.Authenticate(token); ok {
		t.Fatal("claimed token still authenticates in-process")
	}
	if err := s.RequireFreshBootstrap(); err == nil {
		t.Fatal("claimed token reported fresh to boot")
	}

	// THE critical property: a restart (fresh load of the same store file)
	// must NOT revive the claimed token as a valid credential. The
	// consumption marker is durable in principals.json.
	reloaded := mustBootstrapDB(t, w.dir, w.db, w.mk)
	if got := reloaded.AdminToken(); got != "" {
		t.Fatalf("reloaded AdminToken = %q, want empty", got)
	}
	if _, ok := reloaded.Authenticate(token); ok {
		t.Fatal("RESTART REVIVED the claimed bootstrap token")
	}
	if err := reloaded.RequireFreshBootstrap(); err == nil {
		t.Fatal("reloaded claimed store reported a fresh bootstrap")
	}

	// The claim persists exactly once in the file: the admin record carries
	// the marker with an emptied token.
	recs, err := readPrincipalsFile(filepath.Join(w.dir, PrincipalsFileName))
	if err != nil {
		t.Fatalf("read store file: %v", err)
	}
	marked := 0
	for _, r := range recs {
		if r.BootstrapClaimed {
			marked++
			if r.Token != "" {
				t.Fatal("claimed record still carries the token string")
			}
		}
	}
	if marked != 1 {
		t.Fatalf("claimed markers = %d, want 1", marked)
	}
}

func TestUnstampedTokenGetsOneWindowAtFirstLoad(t *testing.T) {
	w := newTestWorld(t)
	dir := w.dir
	// A pre-declaration file: token present, no mint stamp.
	writeRawStore(t, dir, `{"principals":[{"uid":"usr-legacy0000000000000","name":"admin","loginName":"admin","token":"abcd1234","rights":[]}]}`)

	s, err := Bootstrap(dir, w.db, w.mk)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if _, ok := s.Authenticate("abcd1234"); !ok {
		t.Fatal("migrated legacy token refused at its first load")
	}
	// The migrated stamp is durable: a later boot inherits the SAME window
	// (no re-arm) and the token is dead once it passes.
	reloaded, err := Bootstrap(dir, w.db, w.mk)
	if err != nil {
		t.Fatalf("re-Bootstrap: %v", err)
	}
	reloaded.bootstrapIssuedAt = reloaded.bootstrapIssuedAt.Add(-BootstrapTTL)
	reloaded.now = func() time.Time { return time.Now().UTC().Add(time.Hour) }
	if _, ok := reloaded.Authenticate("abcd1234"); ok {
		t.Fatal("legacy token usable after its migrated window passed")
	}
	if err := reloaded.RequireFreshBootstrap(); err == nil {
		t.Fatal("expired migrated token reported fresh")
	}
}

// TestLegacyFileStateIsNotEnforced pins the naslo-avp state-death decision
// from the other side: a hand-DISABLED window record still carries a live
// bearer token (the file no longer judges lifecycle — the principals row
// does), and an unknown lifecycle string in a legacy field does not refuse
// the boot anymore (tolerated bytes, not facts).
func TestLegacyFileStateIsNotEnforced(t *testing.T) {
	w := newTestWorld(t)
	writeRawStore(t, w.dir, `{"principals":[{"uid":"usr-legacy0000000000000","name":"admin","loginName":"admin","token":"abcd1234","state":"PAUSED","rights":[]}]}`)
	s, err := Bootstrap(w.dir, w.db, w.mk)
	if err != nil {
		t.Fatalf("legacy lifecycle string refused the boot: %v", err)
	}
	if _, ok := s.Authenticate("abcd1234"); !ok {
		t.Fatal("bearer refused on a legacy file state (file state is dead)")
	}
}

func TestPasswordSurvivesBootstrapClaim(t *testing.T) {
	w := newTestWorld(t)
	s := w.s
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p, _ := s.Authenticate(s.AdminToken())
	w.seedCredential(p.UID, testPassword, now)
	if !s.ClaimBootstrapToken(s.AdminToken()) {
		t.Fatal("claim refused")
	}
	// The intended lifecycle (set password → claim): the token is dead, the
	// password is the surviving credential.
	if _, _, ok := s.AuthenticatePassword(w.ctx, "admin", testPassword); !ok {
		t.Fatal("password login broken by the bootstrap claim")
	}
	if _, ok := s.Authenticate(s.AdminToken()); ok {
		t.Fatal("claimed token authenticates")
	}
}
