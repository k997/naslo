package pkgmgr

// 确认流状态机(票 naslo-uty.5 验收面;docs/architecture.md §13):
//
//	discover ──┬→ missing ──(Present)→ prompt ──(Confirm)→ confirmed ──(BeginInstall)→ installing ──(Finish)→ succeeded | failed | uncertain
//	           │            (决策即落定:NothingToDo → done;Blocked → blocked)        │
//	           │                                                                    └─(Decline)→ declined
//	           └─(决策 Blocked 且无替代时直接 blocked)
//
// prompt 有两种(promptKind):install_confirm(缺依赖 + 有可用宿主管理器,
// 告知将装什么、用哪个管理器)与 alternative_choice(宿主全不可用 + 有容器
// 替代,告知各家不可用原因与替代引用)。两条硬裁决钉进转换律:
//
//  1. 用户确认是 Installing 的唯一入口:Confirm 只存在于 install_confirm
//     prompt;未确认的 BeginInstall 得 typed PKG_CONFIRMATION_REQUIRED。
//     没有"默认确认",没有超时自动确认。
//  2. 宿主不可用 + 容器可替代 → 告知选择,绝不静默切换:alternative_choice
//     prompt 到 Installing/confirmed 不存在任何转换;用户显式选择替代后流
//     以 alternative_chosen 终结,容器编排交还调用方(跨模块操作只在其业务
//     归属模块编排,architecture.md §4)。
//
// 三态terminal:succeeded/failed/uncertain;uncertain 的唯一合法后续是
// 重新观察(新的 discover),流内不存在重试转换(lessons:区分瞬态与确定
// 性失败;EXEC_UNCERTAIN 的效果范围不可证明)。
//
// 状态机是纯同步面(互斥锁只护并发访问,不做 I/O):driver 调用由调用方在
// 转换之间编排,RunInstall 是标准编排腿(含写后必观察的安装重读)。

import (
	"context"
	"fmt"
	"sync"

	"naslo/internal/errs"
)

// State is the flow's explicit state vocabulary.
type State string

const (
	StateDiscover          State = "discover"           // probe + query in flight (flow start)
	StateMissing           State = "missing"            // discovery observed; awaiting presentation
	StatePrompt            State = "prompt"             // UI 呈现确认/选择(promptKind 区分)
	StateConfirmed         State = "confirmed"          // 用户已确认,installing 的前厅
	StateInstalling        State = "installing"         // install leg in flight
	StateSucceeded         State = "succeeded"          // 三态之一:exit 0 且逐包重读已装
	StateFailed            State = "failed"             // 三态之二:观察到的失败
	StateUncertain         State = "uncertain"          // 三态之三:结果不明,只重观察
	StateDeclined          State = "declined"           // 用户拒绝——流终结,什么都不装
	StateDone              State = "done"               // 依赖已满足,无需安装
	StateBlocked           State = "blocked"            // 无可用管理器且无替代——typed 拒绝
	StateAlternativeChosen State = "alternative_chosen" // 用户显式选择容器替代——交还编排
)

// PromptKind distinguishes the two prompt faces.
type PromptKind string

const (
	PromptInstallConfirm PromptKind = "install_confirm"
	PromptAlternative    PromptKind = "alternative_choice"
)

// Decision is the discovery verdict computed once, verbatim-presented.
type Decision string

const (
	DecisionPromptInstall    Decision = "prompt_install"    // 有缺失 + 有可用管理器 → 确认安装
	DecisionOfferAlternative Decision = "offer_alternative" // 宿主全不可用 + 有替代 → 告知选择
	DecisionNothingToDo      Decision = "nothing_to_do"     // 依赖全部已核实安装
	DecisionBlocked          Decision = "blocked"           // 无可用管理器、无替代 → 拒绝
)

// Dependency is one declared host dependency (业务归属在调用方;本包只验证
// 名字形状并探测其存在)。
type Dependency struct {
	Name   string // package name (validated)
	Reason string // why the app needs it — prompt copy material, product data
}

// Alternative is one declared non-host path (kind "container" today). The
// flow REPORTS it for the user's choice and never executes it.
type Alternative struct {
	Kind string // "container"
	Ref  string // e.g. image reference — product data, rendered verbatim
}

// Flow is one dependency-install confirmation flow. Not safe for concurrent
// use of individual transitions is handled by the mutex; interleaving
// transitions from multiple goroutines is a caller bug the state law will
// refuse anyway.
type Flow struct {
	mu       sync.Mutex
	state    State
	deps     []Dependency
	alts     []Alternative
	probes   []ProbeResult
	observed []DepStatus
	decis    Decision
	sel      *ProbeResult // selected host manager (nil unless PromptInstall)
	prompt   PromptKind
	choice   Alternative
	out      *InstallOutcome
}

// NewFlow starts a flow over validated dependency declarations and
// alternatives. Invalid shapes are refused typed and early (no flow starts).
func NewFlow(deps []Dependency, alts []Alternative) (*Flow, error) {
	if len(deps) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "pkgmgr: a dependency flow needs at least one declared dependency")
	}
	for _, d := range deps {
		if err := ValidatePackageName(d.Name); err != nil {
			return nil, errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("pkgmgr: declared dependency: %v", err), "package", d.Name)
		}
	}
	for _, a := range alts {
		if a.Kind != "container" {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("pkgmgr: alternative kind %q is outside the declared surface (container)", a.Kind), "kind", a.Kind)
		}
		if a.Ref == "" {
			return nil, errs.E(errs.CodeSchemaInvalid, "pkgmgr: alternative ref must not be empty", "kind", a.Kind)
		}
	}
	return &Flow{state: StateDiscover, deps: append([]Dependency(nil), deps...), alts: append([]Alternative(nil), alts...)}, nil
}

// --- 观察器(UI/API 呈现面) ------------------------------------------------

// State returns the current state.
func (f *Flow) State() State { f.mu.Lock(); defer f.mu.Unlock(); return f.state }

// Decision returns the discovery verdict (meaningful once past discover).
func (f *Flow) Decision() Decision { f.mu.Lock(); defer f.mu.Unlock(); return f.decis }

// Prompt returns the active prompt kind (meaningful in StatePrompt only).
func (f *Flow) Prompt() PromptKind { f.mu.Lock(); defer f.mu.Unlock(); return f.prompt }

// ProbeResults returns the observed availability table (告知 material).
func (f *Flow) ProbeResults() []ProbeResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ProbeResult(nil), f.probes...)
}

// Dependencies returns the queried dependency statuses.
func (f *Flow) DepStatuses() []DepStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]DepStatus(nil), f.observed...)
}

// SelectedManager returns the host manager the install will run with
// (nil unless Decision==prompt_install).
func (f *Flow) SelectedManager() *ProbeResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sel == nil {
		return nil
	}
	c := *f.sel
	return &c
}

// Alternatives returns the declared alternatives (告知 material).
func (f *Flow) Alternatives() []Alternative {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Alternative(nil), f.alts...)
}

// ChosenAlternative returns the user's alternative pick (valid in
// alternative_chosen).
func (f *Flow) ChosenAlternative() Alternative {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.choice
}

// Outcome returns the install leg's outcome (valid in the tri-state
// terminals).
func (f *Flow) Outcome() *InstallOutcome {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.out == nil {
		return nil
	}
	c := *f.out
	return &c
}

// MissingNames lists the dependency names the flow would install: observed
// absent PLUS unverified (an unverifiable presence is never treated as
// installed — 诚实降级). Unverified entries carry their note via
// DepStatuses().
func (f *Flow) MissingNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, s := range f.observed {
		if !s.Installed {
			out = append(out, s.Name)
		}
	}
	return out
}

// --- 转换律 ----------------------------------------------------------------

// ApplyDiscovery lands the discovery leg: the caller (orchestration) probed
// the families and queried the dependencies, the flow computes the verdict
// and settles where the honesty of the observations dictates:
//
//	usable manager + missing/unverified deps → missing (prompt_install ahead)
//	usable manager + everything verified installed → done
//	no usable manager + alternatives declared → missing (offer_alternative ahead)
//	no usable manager, no alternatives → blocked (typed refusal, no fail-open)
//
// unknown probes are NOT usable managers and their notes surface in Reasons
// — 告知,不静默。Illegal from any state but discover.
func (f *Flow) ApplyDiscovery(probes []ProbeResult, statuses []DepStatus) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state != StateDiscover {
		return f.illegal("ApplyDiscovery")
	}
	if len(probes) == 0 || len(statuses) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "pkgmgr: discovery needs probe and dependency observations")
	}
	byF := map[Family]ProbeResult{}
	for _, p := range probes {
		if !validFamily(p.Family) {
			return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("pkgmgr: probe result carries unknown family %q", p.Family))
		}
		if _, dup := byF[p.Family]; dup {
			return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("pkgmgr: duplicate probe result for family %q", p.Family))
		}
		byF[p.Family] = p
	}
	for _, s := range statuses {
		if err := ValidatePackageName(s.Name); err != nil {
			return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("pkgmgr: dependency status: %v", err), "package", s.Name)
		}
	}

	var usable []ProbeResult
	for _, fam := range familyOrder {
		p, ok := byF[fam]
		if !ok {
			continue // a family not probed is simply not a candidate; its absence shows in Reasons
		}
		if p.Status == ProbeAvailable {
			usable = append(usable, p)
		}
	}

	f.probes = append([]ProbeResult(nil), probes...)
	f.observed = append([]DepStatus(nil), statuses...)

	allVerifiedInstalled := true
	for _, s := range statuses {
		if !(s.Installed && s.Verified) {
			allVerifiedInstalled = false
			break
		}
	}

	switch {
	case allVerifiedInstalled:
		f.decis = DecisionNothingToDo
		f.state = StateDone
	case len(usable) > 0:
		sel := usable[0] // deterministic canonical order, surfaced in the prompt
		f.sel = &sel
		f.decis = DecisionPromptInstall
		f.state = StateMissing
	case len(f.alts) > 0:
		f.decis = DecisionOfferAlternative
		f.state = StateMissing
	default:
		f.decis = DecisionBlocked
		f.state = StateBlocked
	}
	return nil
}

// Present records the act of showing the prompt to the user (missing →
// prompt). The UI renders per Decision: install_confirm shows the missing
// list + selected manager; alternative_choice shows the per-family reasons +
// alternative refs. The flow NEVER presents an install prompt without a
// usable host manager and NEVER presents a container path as an install.
func (f *Flow) Present() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state != StateMissing {
		return f.illegal("Present")
	}
	switch f.decis {
	case DecisionPromptInstall:
		f.prompt = PromptInstallConfirm
	case DecisionOfferAlternative:
		f.prompt = PromptAlternative
	default:
		return f.illegal("Present (decision %s does not present)", f.decis)
	}
	f.state = StatePrompt
	return nil
}

// Confirm records the user's explicit confirmation (prompt → confirmed).
// Only the install_confirm prompt confirms; nothing in this package may
// confirm on the user's behalf.
func (f *Flow) Confirm() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state != StatePrompt || f.prompt != PromptInstallConfirm {
		return f.illegal("Confirm")
	}
	f.state = StateConfirmed
	return nil
}

// Decline records the user's refusal (prompt → declined, terminal).
func (f *Flow) Decline() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state != StatePrompt {
		return f.illegal("Decline")
	}
	f.state = StateDeclined
	return nil
}

// ChooseAlternative records the user's EXPLICIT pick of one declared
// alternative (alternative_choice prompt → alternative_chosen, terminal for
// this flow). There is deliberately NO transition from either prompt kind to
// installing from here: the container path is a different domain's
// orchestration, and a silent switch would violate architecture.md §13.
func (f *Flow) ChooseAlternative(i int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state != StatePrompt || f.prompt != PromptAlternative {
		return f.illegal("ChooseAlternative")
	}
	if i < 0 || i >= len(f.alts) {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("pkgmgr: alternative index %d out of range (%d declared)", i, len(f.alts)))
	}
	f.choice = f.alts[i]
	f.state = StateAlternativeChosen
	return nil
}

// BeginInstall arms the install leg (confirmed → installing). A begin from
// any other state answers PKG_CONFIRMATION_REQUIRED when the flow has not
// confirmed — the ticket's core contract as a typed wire code.
func (f *Flow) BeginInstall() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch f.state {
	case StateConfirmed:
		f.state = StateInstalling
		return nil
	case StatePrompt, StateMissing:
		return errs.E(CodeConfirmationRequired,
			"pkgmgr: install requested before the user confirmed — the prompt awaits an explicit decision",
			"state", string(f.state))
	default:
		return f.illegal("BeginInstall")
	}
}

// Finish settles the install leg into its honest tri-state terminal
// (installing → succeeded | failed | uncertain). The uncertain mapping is
// mechanical: an InstallUncertain outcome can never become failed or
// succeeded inside this flow — re-observation starts a fresh discovery.
func (f *Flow) Finish(out InstallOutcome) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state != StateInstalling {
		return f.illegal("Finish")
	}
	o := out
	f.out = &o
	switch out.Phase {
	case InstallSucceeded:
		f.state = StateSucceeded
	case InstallFailed:
		f.state = StateFailed
	case InstallUncertain:
		f.state = StateUncertain
	default:
		f.out = nil
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("pkgmgr: install outcome phase %q is outside the tri-state", out.Phase))
	}
	return nil
}

// illegal folds a transition-law refusal (the state machine's typed face).
func (f *Flow) illegal(what string, args ...any) error {
	msg := what
	if len(args) > 0 {
		msg = fmt.Sprintf(what, args...)
	}
	return errs.E(errs.CodePreconditionRequired,
		fmt.Sprintf("pkgmgr: %s is illegal in state %q", msg, f.state),
		"state", string(f.state))
}

// --- 编排腿(RunInstall) ----------------------------------------------------

// RunInstall drives the standard install orchestration over a CONFIRMED
// flow: begin → install → 写后必观察 re-read → finish. It is the ONLY
// sanctioned path from confirmed to the tri-state terminals, and it embodies
// the two honesty pins:
//
//   - the confirm gate: calling RunInstall on an unconfirmed flow is a typed
//     PKG_CONFIRMATION_REQUIRED, and the flow stays untouched;
//   - exit 0 is never the verdict: every missing name is re-queried; a name
//     still absent downgrades the leg to failed, an undecidable re-read
//     downgrades it to uncertain — the driver's exit 0 never lies its way
//     into succeeded.
//
// The install driver call happens EXACTLY once: uncertain never retries
// here (the caller's re-observation starts fresh).
func RunInstall(ctx context.Context, f *Flow, d Driver) error {
	if err := f.BeginInstall(); err != nil {
		return err
	}
	names := f.MissingNames()
	if len(names) == 0 {
		// Unreachable via the decision law (prompt_install implies missing),
		// but a shape violation must not become an empty install.
		if ferr := f.Finish(InstallOutcome{Phase: InstallFailed, Note: "no missing dependencies recorded at install time"}); ferr != nil {
			return ferr
		}
		return errs.E(errs.CodeSchemaInvalid, "pkgmgr: confirmed flow carries no missing dependencies")
	}
	sel := f.SelectedManager()
	if sel == nil {
		if ferr := f.Finish(InstallOutcome{Phase: InstallFailed, Note: "no selected host manager recorded"}); ferr != nil {
			return ferr
		}
		return errs.E(errs.CodeDependencyBlocked, "pkgmgr: confirmed flow carries no selected host manager")
	}
	out := d.Install(ctx, sel.Family, names)
	if out.Phase == InstallUncertain {
		return f.Finish(out) // 结果不明:重新观察,永不盲重试
	}
	if out.Phase == InstallFailed {
		return f.Finish(out)
	}
	// exit 0 observed — settle by re-reading every installed name.
	for _, n := range names {
		ok, err := d.QueryInstalled(ctx, sel.Family, n)
		switch {
		case err != nil:
			return f.Finish(InstallOutcome{Phase: InstallUncertain,
				Err:  err,
				Note: fmt.Sprintf("install exited 0 but re-read of %q was undecidable: %v", n, err)})
		case !ok:
			return f.Finish(InstallOutcome{Phase: InstallFailed,
				Note: fmt.Sprintf("install exited 0 but %q still reads absent — refusing to report success", n)})
		}
	}
	return f.Finish(out)
}
