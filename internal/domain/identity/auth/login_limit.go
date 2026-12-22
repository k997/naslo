package auth

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// Login rate limiting (docs/lessons/identity-security.md §2): key =
// loginName + "\0" + socket peer IP（永不使用 X-Forwarded-For）；5 次失败/min
// 滚动窗；超限指数退避 1s→60s 封顶；无永久锁定（不用永久锁定导致简单远程拒
// 绝服务）。输入超限的 422 拒绝与「不消耗限速次数、不哈希」由 API 面执行。
//
// Bounded-memory discipline: the tracked key set is capped at
// maxLimiterKeys, but the cap is NEVER discharged by wiping the whole map —
// a full map first evicts IDLE entries (backoff expired, rolling window
// empty), then the least-recently-active keys, and never the CALLER'S OWN
// key. The old full-map reset let an attacker spray synthetic keys to wash
// out its own backoff (the bound must hold per attacker, not per map — the
// eviction policy of a bounded structure is a security property). Memory
// stays bounded either way.
//
// Restart behavior: an optional persistence path turns the limiter into a
// crash-surviving snapshot store (atomic rewrite, 0600) so a service
// restart does not hand every throttled attacker a clean slate. The
// snapshot is fsynced but NOT directory-fsynced (the documented, accepted
// gap: the limiter is attack-state, not authority — losing the very last
// state change to a power cut is acceptable, and the rename is atomic). A
// missing snapshot starts empty; an unparsable one logs and starts empty —
// the limiter must never block a boot.

const (
	// LoginFailuresPerMinute is the failure threshold inside the rolling
	// window before exponential backoff engages. It applies to the
	// (loginName, peer) key — the per-name brute-force ladder.
	LoginFailuresPerMinute = 5
	// LoginIPFailuresPerMinute is the independent threshold for the pure-IP
	// key (naslo-uig20). Behind the production reverse proxy every browser
	// client presents RemoteAddr=127.0.0.1, so the pure-IP key is SHARED by
	// all users; at the per-name threshold 5/min a single minute of failed
	// attempts locks every login out indefinitely (unauthenticated
	// whole-surface DoS). The pure-IP key therefore backs off only at a
	// much higher spray volume, while the per-name key keeps the tight
	// direct-connection brute-force ladder.
	LoginIPFailuresPerMinute = 30
	// loginWindow is the rolling window for the failure count.
	loginWindow = time.Minute
	// loginBaseDelay is the first backoff once the threshold trips.
	loginBaseDelay = time.Second
	// LoginMaxDelay caps the exponential backoff.
	LoginMaxDelay = 60 * time.Second
	// maxLimiterKeys bounds the tracked account+IP keys.
	maxLimiterKeys = 65536
	// ipKeyPrefix marks pure-IP keys: LoginKey joins the name and peer with
	// a NUL, so the empty name part leaves the NUL at position 0. Login
	// names are rejected at the transport schema edge when they carry
	// control bytes (loginFieldWithin), and a non-empty name always leaves
	// the NUL after it — prefix-NUL is exactly "no name half".
	ipKeyPrefix = "\x00"
)

// loginAttempt is the per-key state. The fields are exported (with JSON
// tags) solely so the persistence snapshot can round-trip the state —
// encoding/json ignores unexported fields, which would silently persist
// nothing. Timestamps ride encoding/json's RFC3339 round-trip: the snapshot
// is a process-internal document with no cross-reader, so the jsonx
// canonical layout is not required.
type loginAttempt struct {
	Fails []time.Time `json:"fails"` // failure timestamps, pruned to the window
	Until time.Time   `json:"until"` // current backoff deadline (zero = none)
}

// lastActivity reports the newest tracked failure (zero when none) — the
// recency signal for cap eviction.
func (a *loginAttempt) lastActivity() time.Time {
	if len(a.Fails) == 0 {
		return time.Time{}
	}
	return a.Fails[len(a.Fails)-1]
}

// idle reports whether the key holds no live state at time now: no backoff
// pending and an empty rolling window.
func (a *loginAttempt) idle(now time.Time) bool {
	return now.After(a.Until) && len(a.Fails) == 0
}

// LoginLimiter tracks failures per "account+IP" key and exposes the
// exponential backoff. All methods take the current time so callers with an
// injected clock are consistently limited.
type LoginLimiter struct {
	mu   sync.Mutex
	keys map[string]*loginAttempt
	// path is the optional persistence snapshot; empty = in-memory only.
	path string
}

// NewLoginLimiter builds the in-memory limiter (state resets on restart —
// the transport default).
func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{keys: make(map[string]*loginAttempt)}
}

// NewPersistentLoginLimiter builds a limiter that survives restarts by
// snapshotting to path (atomic 0600 rewrite on every state change; loaded
// on construction). The composition root should pass a path next to the
// credential store (cmd/nasd owns the wiring).
func NewPersistentLoginLimiter(path string) *LoginLimiter {
	l := &LoginLimiter{keys: make(map[string]*loginAttempt), path: path}
	l.loadSnapshot()
	return l
}

// limiterSnapshot is the persisted document format.
type limiterSnapshot struct {
	Keys map[string]*loginAttempt `json:"keys"`
}

// loadSnapshot restores persisted state; a missing file starts empty, an
// unparsable one logs and starts empty (bounded, documented failure).
func (l *LoginLimiter) loadSnapshot() {
	data, err := os.ReadFile(l.path)
	if err != nil {
		return // missing (or unreadable) file: start empty
	}
	var snap limiterSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || snap.Keys == nil {
		log.Printf("auth: %s login limiter snapshot unparsable; starting empty", l.path)
		return
	}
	for k, a := range snap.Keys {
		if a == nil || len(a.Fails) > 64 {
			continue
		}
		l.keys[k] = a
	}
	if len(l.keys) > maxLimiterKeys {
		// Oversize snapshot: start empty rather than trust it.
		l.keys = make(map[string]*loginAttempt)
	}
}

// persistLocked rewrites the snapshot atomically when persistence is on.
// The store mutex must be held. A failed write is logged and dropped: the
// in-memory state remains authoritative for the running process. No
// directory fsync — the accepted gap documented above.
func (l *LoginLimiter) persistLocked() {
	if l.path == "" {
		return
	}
	buf := &bytes.Buffer{}
	enc := json.NewEncoder(buf)
	if err := enc.Encode(limiterSnapshot{Keys: l.keys}); err != nil {
		return
	}
	tmp := l.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		_ = f.Close()
		return
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return
	}
	if err := f.Close(); err != nil {
		return
	}
	if err := os.Rename(tmp, l.path); err != nil {
		_ = os.Remove(tmp)
	}
}

// evictLocked makes room for one more key without resetting live state:
// idle entries go first, then the least-recently-active ones. The caller's
// own key is never evicted (its backoff is exactly what a reset attack
// wants to wash out).
func (l *LoginLimiter) evictLocked(self string, now time.Time) {
	if len(l.keys) < maxLimiterKeys {
		return
	}
	// Pass 1: idle entries hold no live state.
	for k, a := range l.keys {
		if k != self && a.idle(now) {
			delete(l.keys, k)
			if len(l.keys) < maxLimiterKeys {
				return
			}
		}
	}
	// Pass 2: evict the least-recently-active key, repeat until room.
	for len(l.keys) >= maxLimiterKeys {
		oldestKey := ""
		var oldest time.Time
		for k, a := range l.keys {
			if k == self {
				continue
			}
			act := a.lastActivity()
			if oldestKey == "" || act.Before(oldest) {
				oldestKey, oldest = k, act
			}
		}
		if oldestKey == "" {
			// Only self remains (degenerate single-key map at cap).
			return
		}
		delete(l.keys, oldestKey)
	}
}

// LoginKey builds the limiter key from login name and client IP. The IP is
// the socket peer address — never a forwardable header. The pure-IP key is
// LoginKey("", ip) (== LoginIPKey(ip)); its threshold differs
// (LoginIPFailuresPerMinute) and RecordFailure derives it from the key
// shape.
func LoginKey(loginName, ip string) string {
	return loginName + "\x00" + ip
}

// LoginIPKey builds the pure-IP limiter key (naslo-uig20). It is the same
// string LoginKey("", ip) produces — the api face records the shared-IP
// spray fact with the empty name half — kept as a named constructor so the
// admin clear verb (ClearIPKeys) and the threshold branch share one
// vocabulary instead of raw prefixes.
func LoginIPKey(ip string) string {
	return ipKeyPrefix + ip
}

// isIPKey reports whether key is a pure-IP key (empty name half, see
// ipKeyPrefix).
func isIPKey(key string) bool {
	return strings.HasPrefix(key, ipKeyPrefix)
}

// loginThresholdFor returns the failure threshold for key: the tight
// per-name ladder for (name, peer) keys, the high spray ladder for pure-IP
// keys (naslo-uig20).
func loginThresholdFor(key string) int {
	if isIPKey(key) {
		return LoginIPFailuresPerMinute
	}
	return LoginFailuresPerMinute
}

// RetryAfter reports how long the next attempt for key must wait before it
// may run (0 = allowed now). While backing off, the attempt is refused
// WITHOUT running password work — the delay must not multiply into free
// hashing.
func (l *LoginLimiter) RetryAfter(key string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.keys[key]
	if !ok || now.After(a.Until) {
		return 0
	}
	return a.Until.Sub(now)
}

// RecordFailure counts one failed attempt. Reaching the threshold (and each
// further failure within the window) extends the backoff exponentially:
// 1s, 2s, 4s, … capped at 60s. The threshold is per key shape: the tight
// per-name ladder for (name, peer) keys, the high spray ladder for pure-IP
// keys (loginThresholdFor, naslo-uig20). The backoff always ends: it is a
// delay, not a lock (不使用永久锁定).
func (l *LoginLimiter) RecordFailure(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.evictLocked(key, now)
	a := l.keys[key]
	if a == nil {
		a = &loginAttempt{}
		l.keys[key] = a
	}
	// Prune the rolling window.
	cutoff := now.Add(-loginWindow)
	kept := a.Fails[:0]
	for _, t := range a.Fails {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	a.Fails = append(kept, now)
	// Bound per-key memory: the backoff level stops growing past 64
	// tracked failures (already far beyond the 60s delay cap).
	if len(a.Fails) > 64 {
		a.Fails = append([]time.Time(nil), a.Fails[len(a.Fails)-64:]...)
	}
	threshold := loginThresholdFor(key)
	if len(a.Fails) >= threshold {
		// Exponential level: the (n-threshold)-th extra failure.
		level := uint(len(a.Fails) - threshold)
		delay := loginBaseDelay << level
		if delay > LoginMaxDelay || delay <= 0 { // cap and overflow guard
			delay = LoginMaxDelay
		}
		a.Until = now.Add(delay)
	}
	l.persistLocked()
}

// RecordSuccess clears the key's state after a successful login: recovery
// is immediate on success, never requiring a timer.
func (l *LoginLimiter) RecordSuccess(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.keys[key]; ok {
		delete(l.keys, key)
		l.persistLocked()
	}
}

// ClearIPKeys deletes every pure-IP key and returns how many were removed
// (naslo-uig20 admin clear verb). Behind the reverse proxy the pure-IP key
// is shared by all clients, so an individual user's success can never
// discharge it (RecordSuccess only clears (name, peer) keys) and a spray
// can keep it alive indefinitely — the admin clear is the recovery path
// that does not wait for the window to age out. Per-name keys are NOT
// touched: the direct-connection brute-force ladder must survive the
// cleanup. The count is the write's observed effect (write-then-observe:
// the caller reports the fact, it is not a promise about future attempts).
// No clock parameter: deletion needs no window judgment, every pure-IP
// entry goes regardless of its backoff state.
func (l *LoginLimiter) ClearIPKeys() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for k := range l.keys {
		if !isIPKey(k) {
			continue
		}
		delete(l.keys, k)
		n++
	}
	if n > 0 {
		l.persistLocked()
	}
	return n
}

// FailuresInWindow reports how many failures the key currently tracks
// inside the rolling window (zero when none or unknown key). Read-only —
// it exists for the login-alert fact (naslo-hm4.2: a successful login
// preceded by windowed failures is the abnormal-login signal) so the api
// layer can observe the streak BEFORE RecordSuccess clears it. The count
// is an attack-side fact about the (loginName, peerIP) key, safe to hand
// to the alert publisher; it never mutates backoff state.
func (l *LoginLimiter) FailuresInWindow(key string, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.keys[key]
	if !ok {
		return 0
	}
	cutoff := now.Add(-loginWindow)
	n := 0
	for _, t := range a.Fails {
		if t.After(cutoff) {
			n++
		}
	}
	return n
}
