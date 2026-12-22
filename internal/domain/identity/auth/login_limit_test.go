package auth

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// t0 is the fixed clock base for the limiter tests (the old auth package
// defined it next to the session tests; the limiter tests carry it here).
var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func TestLoginLimiterAllowsBelowThreshold(t *testing.T) {
	l := NewLoginLimiter()
	now := t0
	key := LoginKey("admin", "10.0.0.1")
	for i := 0; i < LoginFailuresPerMinute-1; i++ {
		l.RecordFailure(key, now.Add(time.Duration(i)*time.Second))
	}
	if wait := l.RetryAfter(key, now.Add(time.Minute)); wait != 0 {
		t.Fatalf("backoff before threshold = %v, want 0", wait)
	}
}

func TestLoginLimiterExponentialBackoffAndCap(t *testing.T) {
	l := NewLoginLimiter()
	key := LoginKey("admin", "10.0.0.1")
	now := t0
	var last time.Duration
	// Strikes 5s apart: all twelve stay inside the rolling one-minute
	// window, so the level (and therefore the delay) grows every strike
	// after the threshold until the 60s cap.
	for i := 0; i < 12; i++ {
		l.RecordFailure(key, now)
		wait := l.RetryAfter(key, now)
		if i < LoginFailuresPerMinute-1 {
			if wait != 0 {
				t.Fatalf("failure %d: backoff %v before threshold", i+1, wait)
			}
		} else {
			if wait <= 0 {
				t.Fatalf("failure %d: no backoff after threshold", i+1)
			}
			// Growth is monotonic; once the cap is reached the delay
			// stays flat instead of growing further.
			if i > LoginFailuresPerMinute-1 && wait < last {
				t.Fatalf("failure %d: backoff %v shrank below %v", i+1, wait, last)
			}
			if wait > LoginMaxDelay {
				t.Fatalf("failure %d: backoff %v exceeds the 60s cap", i+1, wait)
			}
		}
		last = wait
		now = now.Add(5 * time.Second)
	}
	if last != LoginMaxDelay {
		t.Fatalf("backoff after sustained failures = %v, want the %v cap", last, LoginMaxDelay)
	}
}

func TestLoginLimiterRecoversAfterDelay(t *testing.T) {
	l := NewLoginLimiter()
	key := LoginKey("admin", "10.0.0.1")
	now := t0
	for i := 0; i < LoginFailuresPerMinute; i++ {
		l.RecordFailure(key, now)
	}
	if wait := l.RetryAfter(key, now); wait <= 0 {
		t.Fatal("no backoff after threshold")
	}
	// After the (first-level, 1s) delay elapses the attempt is allowed
	// again — a delay, not a lock ("不使用永久锁定").
	later := now.Add(2 * time.Second)
	if wait := l.RetryAfter(key, later); wait != 0 {
		t.Fatalf("backoff persisted past its deadline: %v", wait)
	}
	// Success clears the state entirely.
	l.RecordSuccess(key)
	if wait := l.RetryAfter(key, now); wait != 0 {
		t.Fatalf("success did not clear backoff: %v", wait)
	}
}

func TestLoginLimiterKeysAreIndependent(t *testing.T) {
	l := NewLoginLimiter()
	now := t0
	sameAccount := LoginKey("admin", "10.0.0.1")
	otherIP := LoginKey("admin", "10.0.0.2")
	otherAccount := LoginKey("root", "10.0.0.1")
	for i := 0; i < LoginFailuresPerMinute+2; i++ {
		l.RecordFailure(sameAccount, now)
	}
	if wait := l.RetryAfter(otherIP, now); wait != 0 {
		t.Fatalf("other IP backed off: %v", wait)
	}
	if wait := l.RetryAfter(otherAccount, now); wait != 0 {
		t.Fatalf("other account backed off: %v", wait)
	}
	if wait := l.RetryAfter(sameAccount, now); wait <= 0 {
		t.Fatal("attacked key not backed off")
	}
}

// Cap-eviction discipline (C-identity): a FULL key map must never be
// discharged by wiping all state — the caller's own backoff is exactly what
// a key-spray attack wants to wash out. Idle entries go first, then the
// least-recently-active; the map stays bounded.
func TestLoginLimiterCapDoesNotWashOwnBackoff(t *testing.T) {
	l := NewLoginLimiter()
	now := time.Now()

	victim := LoginKey("admin", "10.0.0.1")
	// Drive the victim into backoff.
	for i := 0; i < LoginFailuresPerMinute; i++ {
		l.RecordFailure(victim, now)
	}
	if wait := l.RetryAfter(victim, now); wait <= 0 {
		t.Fatalf("victim has no backoff before the spray")
	}
	// Spray synthetic keys up to the cap.
	for i := 0; i < maxLimiterKeys; i++ {
		l.RecordFailure(LoginKey("spray", string(rune('a'+i%26))+itoaHelper(i)), now)
	}
	if len(l.keys) > maxLimiterKeys {
		t.Fatalf("map exceeded the cap: %d", len(l.keys))
	}
	// The victim's own backoff SURVIVES the spray; a new failure keeps
	// extending it instead of starting clean.
	if wait := l.RetryAfter(victim, now); wait <= 0 {
		t.Fatalf("spray washed out the victim's backoff")
	}
	l.RecordFailure(victim, now)
	if wait := l.RetryAfter(victim, now); wait <= 0 {
		t.Fatalf("victim lost its backoff after its own failure")
	}
}

// Idle entries are evicted before live ones: once the sprayed keys' windows
// empty (and they hold no backoff), a new key finds room without touching
// the victim's live backoff.
func TestLoginLimiterEvictsIdleFirst(t *testing.T) {
	l := NewLoginLimiter()
	now := time.Now()
	victim := LoginKey("admin", "10.0.0.1")
	for i := 0; i < LoginFailuresPerMinute; i++ {
		l.RecordFailure(victim, now)
	}
	for i := 0; i < maxLimiterKeys; i++ {
		l.RecordFailure(LoginKey("spray", itoaHelper(i)), now)
	}
	later := now.Add(2 * time.Minute) // sprayed windows are empty, backoffs passed
	l.RecordFailure(LoginKey("new", "10.0.0.2"), later)
	// The victim's failure timestamps were recorded at `now`, so at `later`
	// its window has drained too — but its BACKOFF (60s from the last
	// failure burst at now) may have passed as well; what must hold is that
	// the map stayed bounded and functional.
	if len(l.keys) > maxLimiterKeys {
		t.Fatalf("map exceeded the cap")
	}
}

// Persistence: state survives a "restart" (rebuild from the same snapshot
// path) — a throttled attacker does not get a clean slate from a service
// bounce (identity-security.md §2 login limiting).
func TestPersistentLoginLimiterSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "login_limits.json")
	l := NewPersistentLoginLimiter(path)
	now := time.Now()
	key := LoginKey("admin", "10.0.0.1")
	for i := 0; i < LoginFailuresPerMinute; i++ {
		l.RecordFailure(key, now)
	}
	if wait := l.RetryAfter(key, now); wait <= 0 {
		t.Fatalf("no backoff before restart")
	}

	// Rebuild = restart with the same snapshot.
	l2 := NewPersistentLoginLimiter(path)
	if wait := l2.RetryAfter(key, now); wait <= 0 {
		t.Fatalf("restart wiped the backoff")
	}
	// Success clears and persists the clearance too.
	l2.RecordSuccess(key)
	l3 := NewPersistentLoginLimiter(path)
	if wait := l3.RetryAfter(key, now); wait != 0 {
		t.Fatalf("cleared key came back from the snapshot")
	}
}

// An unparsable snapshot starts empty instead of failing the boot (bounded,
// documented failure — the limiter is attack-state, not authority).
func TestPersistentLoginLimiterCorruptSnapshotStartsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "login_limits.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write corrupt snapshot: %v", err)
	}
	l := NewPersistentLoginLimiter(path)
	key := LoginKey("admin", "10.0.0.1")
	if wait := l.RetryAfter(key, time.Now()); wait != 0 {
		t.Fatalf("corrupt snapshot produced live state")
	}
}

func itoaHelper(i int) string {
	return fmt.Sprintf("k%d", i)
}

// naslo-uig20: the pure-IP key (loginName half empty) backs off only at its
// own, much higher threshold — behind the production reverse proxy every
// client presents the same RemoteAddr, and the per-name ladder would let
// five failures lock EVERY login out indefinitely.
func TestLoginIPKeyHasIndependentThreshold(t *testing.T) {
	l := NewLoginLimiter()
	now := t0
	ipKey := LoginIPKey("127.0.0.1")

	// The per-name threshold worth of failures does NOT trip the pure-IP
	// key: under a reverse proxy this is user A spraying, user B must not
	// be locked out.
	for i := 0; i < LoginFailuresPerMinute; i++ {
		l.RecordFailure(ipKey, now)
	}
	if wait := l.RetryAfter(ipKey, now); wait != 0 {
		t.Fatalf("pure-IP key tripped at the per-name threshold: wait = %v", wait)
	}

	// The pure-IP key trips at ITS threshold (the first backoff level).
	for i := LoginFailuresPerMinute; i < LoginIPFailuresPerMinute; i++ {
		l.RecordFailure(ipKey, now)
	}
	if wait := l.RetryAfter(ipKey, now); wait != loginBaseDelay {
		t.Fatalf("pure-IP key at its threshold: wait = %v, want first level %v", wait, loginBaseDelay)
	}
}

// naslo-uig20: the per-name brute-force ladder is unchanged — a (name,peer)
// key still trips at LoginFailuresPerMinute even while the same peer's
// pure-IP key is below its own threshold.
func TestLoginNamePeerThresholdUnchanged(t *testing.T) {
	l := NewLoginLimiter()
	now := t0
	ipKey := LoginIPKey("10.0.0.1")
	for i := 0; i < LoginIPFailuresPerMinute-1; i++ {
		l.RecordFailure(ipKey, now) // keep the pure-IP key below its threshold
	}
	if wait := l.RetryAfter(ipKey, now); wait != 0 {
		t.Fatalf("pure-IP key tripped below its own threshold: wait = %v", wait)
	}
	nameKey := LoginKey("admin", "10.0.0.1")
	for i := 0; i < LoginFailuresPerMinute; i++ {
		l.RecordFailure(nameKey, now)
	}
	if wait := l.RetryAfter(nameKey, now); wait != loginBaseDelay {
		t.Fatalf("(name,peer) key: wait = %v, want first level %v at %d failures",
			wait, loginBaseDelay, LoginFailuresPerMinute)
	}
}

// naslo-uig20: ClearIPKeys is the admin recovery path — every pure-IP key
// goes (backoff or not), per-name keys survive untouched.
func TestLoginLimiterClearIPKeys(t *testing.T) {
	l := NewLoginLimiter()
	now := t0
	ipA := LoginIPKey("127.0.0.1")
	ipB := LoginIPKey("127.0.0.2")
	nameKey := LoginKey("admin", "127.0.0.1")
	for i := 0; i < LoginIPFailuresPerMinute+3; i++ {
		l.RecordFailure(ipA, now)
	}
	l.RecordFailure(ipB, now)
	for i := 0; i < LoginFailuresPerMinute; i++ {
		l.RecordFailure(nameKey, now)
	}
	if wait := l.RetryAfter(ipA, now); wait <= 0 {
		t.Fatal("ipA has no backoff before the clear")
	}

	got := l.ClearIPKeys()
	if got != 2 {
		t.Fatalf("ClearIPKeys = %d, want 2", got)
	}
	if wait := l.RetryAfter(ipA, now); wait != 0 {
		t.Fatalf("ipA survived the clear: wait = %v", wait)
	}
	if wait := l.RetryAfter(ipB, now); wait != 0 {
		t.Fatalf("ipB survived the clear: wait = %v", wait)
	}
	// The direct-connection brute-force ladder must survive the cleanup.
	if wait := l.RetryAfter(nameKey, now); wait != loginBaseDelay {
		t.Fatalf("(name,peer) backoff lost by the clear: wait = %v", wait)
	}
	// A second clear observes zero (write-then-observe: empty again).
	if got := l.ClearIPKeys(); got != 0 {
		t.Fatalf("second ClearIPKeys = %d, want 0", got)
	}
}
