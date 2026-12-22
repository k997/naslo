package container

// The receipt three-value contract — ONE helper (settle) settles every
// command leg, and no leg path bypasses it (naslo-6xx.1 acceptance: 每条
// 命令回执 {Known, Observed, Err} 由同一条裁决链产生).
//
// Arms, in order, transplanted from the旧仓 runtime drive (applications
// runtime.go "Receipt honesty" + runtime_drive.go 重驱/裁决/park 纪律):
//
//	Known=true, Err=nil   the engine answered with an observed outcome —
//	                      success is settled by DATA READ-BACK (ps/inspect),
//	                      never by a quiet stdout.
//	Known=true, Err!=nil  an observed DEFINITE outcome: a non-zero exit (a
//	                      genuine, fully-observed failure) or a pre-spawn
//	                      typed refusal (argv/env rejected, class absent,
//	                      start failure — provably zero side effects).
//	Known=false            the leg is UNOBSERVABLE (timeout/cancel/external
//	                      kill, or a kill of a non-cancel-safe class): the
//	                      engine's answer was never received. The provider
//	                      never advances on an unknown:
//	                        1. 重驱同腿 — the same idempotent, converging
//	                           command is re-sent (bounded redrive; every
//	                           class here declares CancelSafe convergence);
//	                        2. Observe 裁决 — the authoritative read-back
//	                           (ps/inspect) re-adjudicates the effect;
//	                        3. 仍不可证 — the leg DEGRADES to
//	                           RuntimeUnavailable (不谎报: no status is
//	                           fabricated) and PARKS into the parked set
//	                           for later-observation/manual closure
//	                           (不静默丢弃).
//
// A caller cancellation, a daemon that vanishes mid-leg, and an engine
// receipt the provider cannot parse all land on the same honest arm.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// RunFunc is the injection seam to executil.Run (the 注入 leg of the
// receipt matrix tests; production wiring passes executil.Run, and New
// defaults to it).
type RunFunc func(ctx context.Context, class string, args, env []string) (executil.Result, error)

// Receipt is the three-value settlement of one command leg.
type Receipt[T any] struct {
	Command  string // the leg name ("up", "down", "ps", "logs", "health")
	AppID    string // the internal application identity the leg ran for
	Known    bool   // false = outcome unobservable (never advance on false)
	Observed T      // the engine's observed state (meaningful only when Known)
	Err      error  // non-nil = definite failure (Known) or RuntimeUnavailable (parked)

	// Redriven counts the 同腿 re-sends the settle spent before settling.
	Redriven int
	// Adjudicated marks a leg settled by the Observe 裁决 arm (the command
	// receipt itself was never observed; the authoritative re-read proved it).
	Adjudicated bool
	// Parked marks a leg recorded into the parked set (arm 3: the outcome
	// stayed unprovable and the leg degraded to RuntimeUnavailable).
	Parked bool
}

// Leg names (the receipt vocabulary; settle records one per command).
const (
	CmdUp      = "up"
	CmdDown    = "down"
	CmdPs      = "ps"
	CmdLogs    = "logs"
	CmdHealth  = "health"
	CmdUpgrade = "upgrade"
	CmdPull    = "pull"
)

// ExitError is a COMPLETED run with a non-zero exit: an observed outcome
// (never a kill, never an unobserved result) — a definite failure the
// receipt settles as Known=true (旧仓 runtime.go: an error is a TERMINAL
// KNOWN FAILURE, never a reason to fabricate progress). Stderr is a
// bounded excerpt for the API detail field.
type ExitError struct {
	Command string
	Class   string
	Code    int
	Stderr  string
}

func (e *ExitError) Error() string {
	if e.Stderr == "" {
		return fmt.Sprintf("container %s: %s exited %d", e.Command, e.Class, e.Code)
	}
	return fmt.Sprintf("container %s: %s exited %d: %s", e.Command, e.Class, e.Code, e.Stderr)
}

// AsExitError reports the observed exit facts carried by err.
func AsExitError(err error) (*ExitError, bool) {
	var e *ExitError
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// runtimeUnavailableError is the typed degradation: the runtime mechanism
// exists (classes are registered) but this leg's outcome could not be
// observed even after 重驱+裁决. The controller treats it as the honest
// Unknown — 探测=如实降级,不伪造结局 (旧仓 applications.RuntimeUnavailable).
type runtimeUnavailableError struct{ msg string }

func (e *runtimeUnavailableError) Error() string { return e.msg }

// Unwrap exposes the wire code so errs.Is(err, CodeRuntimeUnavailable)
// matches the typed degradation as well.
func (e *runtimeUnavailableError) Unwrap() error {
	return errs.E(CodeRuntimeUnavailable, e.msg)
}

// RuntimeUnavailable builds the typed unavailability error.
func RuntimeUnavailable(msg string) error { return &runtimeUnavailableError{msg: msg} }

// IsRuntimeUnavailable reports whether err is (or wraps) the typed
// unavailability.
func IsRuntimeUnavailable(err error) bool {
	var u *runtimeUnavailableError
	return errors.As(err, &u)
}

// unobservableCodes are the executil kill outcomes — the child died before
// any exit status could be observed. Every code here settles a leg Known=false.
var unobservableCodes = [...]errs.Code{
	executil.CodeTimeout,   // our per-class deadline fired
	executil.CodeCancelled, // the caller cancelled the leg
	executil.CodeKilled,    // an external signal killed the child
	executil.CodeUncertain, // a non-cancel-safe class was killed (defense in depth)
}

func isUnobservable(err error) bool {
	for _, code := range unobservableCodes {
		if errs.Is(err, code) {
			return true
		}
	}
	return false
}

// observedRefusalCodes are executil's PRE-SPAWN refusals: argv/env outside
// the pinned shape, an unregistered class, a binary that cannot start. The
// child provably never existed — a decided outcome (zero side effects), so
// the leg settles Known=true with the typed error; re-sending the same argv
// can never change the answer.
var observedRefusalCodes = [...]errs.Code{
	executil.CodeArgvRejected,
	executil.CodeEnvRejected,
	executil.CodeClassUnregistered,
	executil.CodeStartFailed,
}

func isObservedRefusal(err error) bool {
	for _, code := range observedRefusalCodes {
		if errs.Is(err, code) {
			return true
		}
	}
	return false
}

// Leg names one settle's identity for the receipt and the parked record.
type Leg struct {
	Command string
	AppID   string
	Project string
	Class   string
}

// ParseFunc turns one exit-0 Result into the observed payload T. A parse
// failure is NOT a success: the engine answered with bytes the provider
// cannot honestly read, which is an unobservable outcome (the leg flows to
// 重驱/裁决/park like any kill — 不谎报).
type ParseFunc[T any] func(ctx context.Context, res executil.Result) (T, error)

// AdjudicateFunc is the Observe arm: it re-reads the authoritative engine
// face (ps/inspect) and reports the observed state plus whether the outcome
// is provable from it (provable=false → park).
type AdjudicateFunc[T any] func(ctx context.Context) (T, bool)

// settle is THE three-value contract helper. Every domain verb (Up/Down/
// Ps/Logs/Health) runs its leg(s) through settle; no verb owns its own
// timeout/kill/retry logic.
func (p *Provider) settle[T any](ctx context.Context, l Leg, args, env []string,
	parse ParseFunc[T], adjudicate AdjudicateFunc[T]) Receipt[T] {

	r := Receipt[T]{Command: l.Command, AppID: l.AppID}
	attempts := 1 + p.maxRedrive
	var reason string

	for attempt := 0; attempt < attempts; attempt++ {
		res, rerr := p.run(ctx, l.Class, args, env)
		if rerr != nil {
			if isUnobservable(rerr) {
				// Arm 1 driver: the kill is typed by cause; the receipt is
				// silent — 重驱同腿 (the loop re-sends) then 裁决.
				reason = killReason(rerr)
				continue
			}
			// A pre-spawn refusal is a decided fact: settle Known=true
			// (re-sending the same argv re-answers identically). An
			// executil shape outside both tables is handed back verbatim
			// as an observed, typed, terminal failure.
			r.Known, r.Err = true, rerr
			return r
		}
		if res.ExitCode != 0 {
			// An observed non-zero exit: the engine ran to a definite
			// failure. Known=true; consumers read the ExitError.
			r.Known = true
			r.Err = exitErrorOf(l, res)
			return r
		}
		v, perr := parse(ctx, res)
		if perr != nil {
			// Exit 0 with an unreadable receipt is NOT a proven success:
			// re-drive, then adjudicate, then park.
			reason = fmt.Sprintf("engine exit 0 with unparseable receipt: %v", perr)
			continue
		}
		r.Known, r.Observed = true, v
		r.Redriven = attempt
		return r
	}

	// Arm 2: Observe 裁决 — the authoritative read-back gets its own
	// bounded attempt (the same injected seam, so 注入 legs script it too).
	r.Redriven = attempts - 1
	v, provable := adjudicate(ctx)
	if provable {
		r.Known, r.Observed, r.Adjudicated = true, v, true
		return r
	}

	// Arm 3: still unprovable → RuntimeUnavailable 降级 + park. The receipt
	// claims NOTHING about the app (Observed stays zero), and the leg is
	// recorded for later closure (不静默丢弃).
	if reason == "" {
		reason = "no engine answer observed"
	}
	reason = fmt.Sprintf("%s; authoritative re-read could not prove the outcome", reason)
	park := Parked{Command: l.Command, AppID: l.AppID, Project: l.Project,
		Reason: reason, Attempts: attempts + 1, At: p.now()}
	p.park.Park(park)
	r.Known = false
	r.Parked = true
	r.Err = RuntimeUnavailable(fmt.Sprintf("container leg %q for app %q (project %q): %s — the provider asserts no state",
		l.Command, l.AppID, l.Project, reason))
	return r
}

// killReason names the typed kill cause for the park record.
func killReason(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return "unobserved"
}

// exitErrorOf folds an observed non-zero exit into the typed failure.
func exitErrorOf(l Leg, res executil.Result) *ExitError {
	stderr := strings.TrimSpace(string(res.Stderr))
	if len(stderr) > 2048 {
		stderr = stderr[:2048]
	}
	return &ExitError{Command: l.Command, Class: l.Class, Code: res.ExitCode, Stderr: stderr}
}

// Parked records one unprovable leg for 人工/后续观察收口.
type Parked struct {
	Command  string
	AppID    string
	Project  string
	Reason   string
	Attempts int
	At       time.Time
}

// ParkSink is the parked-set sink (injected; MemoryPark is the default).
// The provider NEVER drops a leg silently: every arm-3 outcome is recorded
// here before the receipt degrades.
type ParkSink interface {
	Park(p Parked)
}

// maxParkedLegs bounds the default in-memory parked set (naslo-d1a 项5):
// production has no Resolve caller yet (the 收口 face is test/ticket-only),
// so an uncapped append would let unprovable legs accumulate without
// bound. Past the cap the OLDEST entries are evicted FIFO — a park record
// is diagnostic material (the receipt already degraded honestly), never
// authority; the cap trades the oldest diagnostics for bounded memory.
const maxParkedLegs = 256

// MemoryPark is the default in-memory parked set. Entries stay pending
// until a caller (the apps domain, a future ticket, or a human operator)
// closes them from a later observation via Resolve; residency is capped at
// maxParkedLegs with FIFO eviction (naslo-d1a 项5).
type MemoryPark struct {
	mu    sync.Mutex
	items []Parked
}

// Park records one unprovable leg, evicting the oldest records past the
// retention cap.
func (m *MemoryPark) Park(p Parked) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items = append(m.items, p)
	if len(m.items) > maxParkedLegs {
		m.items = m.items[len(m.items)-maxParkedLegs:]
	}
}

// Pending snapshots the parked set in arrival order.
func (m *MemoryPark) Pending() []Parked {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Parked, len(m.items))
	copy(out, m.items)
	return out
}

// Resolve removes and returns every parked leg for (appID, command); an
// empty command matches the app's whole parked set. This is the 收口 face:
// a later observation that proves the outcome closes the record.
func (m *MemoryPark) Resolve(appID, command string) []Parked {
	m.mu.Lock()
	defer m.mu.Unlock()
	var kept, out []Parked
	for _, p := range m.items {
		if p.AppID == appID && (command == "" || p.Command == command) {
			out = append(out, p)
			continue
		}
		kept = append(kept, p)
	}
	m.items = kept
	return out
}
