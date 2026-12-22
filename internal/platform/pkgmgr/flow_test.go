package pkgmgr

// 确认流状态机钉测(表驱动):合法路径 discover→missing→prompt→confirmed→
// installing→三态 逐级钉死;每一步的非法旁路同时钉死(转换律是双向合同)。
// 「宿主不可用+容器可替代→告知选择不静默切换」的负例在
// TestFlowNeverSilentlySwitches:alternative prompt 到 Installing 不存在
// 任何合法转换序列。RunInstall 的诚实腿(exit 0 不定案、uncertain 不盲重)
// 用 Driver 缝 fake 钉死。

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

var flowDeps = []Dependency{
	{Name: "ffmpeg", Reason: "transcoding"},
	{Name: "libssl3", Reason: "TLS"},
}

var containerAlt = []Alternative{{Kind: "container", Ref: "ghcr.io/naslo/ffmpeg:1.0"}}

// aptAvailable builds the canonical probe table with exactly one available
// family (apt 2.6.1) and the rest honestly unavailable.
func aptAvailable() []ProbeResult {
	return []ProbeResult{
		{Family: Apt, Status: ProbeAvailable, Version: "2.6.1", Bin: "/usr/bin/apt-get"},
		{Family: Dnf, Status: ProbeUnavailable, Note: "dnf not found on this host"},
		{Family: Pacman, Status: ProbeUnavailable, Note: "pacman not found on this host"},
		{Family: Zypper, Status: ProbeUnavailable, Note: "zypper not found on this host"},
	}
}

func allUnavailable() []ProbeResult {
	return []ProbeResult{
		{Family: Apt, Status: ProbeUnavailable, Note: "apt-get not found on this host"},
		{Family: Dnf, Status: ProbeUnavailable, Note: "dnf not found on this host"},
		{Family: Pacman, Status: ProbeUnavailable, Note: "pacman not found on this host"},
		{Family: Zypper, Status: ProbeUnknown, Note: "probe timed out (re-observe)"},
	}
}

func missingStatuses() []DepStatus {
	return []DepStatus{
		{Name: "ffmpeg", Installed: false, Verified: true},
		{Name: "libssl3", Installed: false, Verified: true},
	}
}

func installedStatuses() []DepStatus {
	return []DepStatus{
		{Name: "ffmpeg", Installed: true, Verified: true},
		{Name: "libssl3", Installed: true, Verified: true},
	}
}

// checkStep asserts one transition's outcome: the typed error code ("" =
// expect success) and the resulting state. Typed codes, not error pointers —
// the code IS the contract.
func checkStep(t *testing.T, stepName string, err error, wantCode errs.Code, flow *Flow, want State) {
	t.Helper()
	if wantCode == "" {
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", stepName, err)
		}
	} else if !errs.Is(err, wantCode) {
		t.Fatalf("%s: error = %v, want code %s", stepName, err, wantCode)
	}
	if got := flow.State(); got != want {
		t.Fatalf("%s: state = %s, want %s", stepName, got, want)
	}
}

func TestFlowHappyPathWithIllegalBypasses(t *testing.T) {
	flow, err := NewFlow(flowDeps, nil)
	if err != nil {
		t.Fatal(err)
	}
	if flow.State() != StateDiscover {
		t.Fatalf("fresh flow state = %s, want discover", flow.State())
	}
	// discover: every bypass is illegal.
	checkStep(t, "Present@discover", flow.Present(), errs.CodePreconditionRequired, flow, StateDiscover)
	checkStep(t, "Confirm@discover", flow.Confirm(), errs.CodePreconditionRequired, flow, StateDiscover)
	checkStep(t, "Decline@discover", flow.Decline(), errs.CodePreconditionRequired, flow, StateDiscover)

	if err := flow.ApplyDiscovery(aptAvailable(), missingStatuses()); err != nil {
		t.Fatal(err)
	}
	checkStep(t, "ApplyDiscovery", nil, "", flow, StateMissing)
	if flow.Decision() != DecisionPromptInstall {
		t.Fatalf("decision = %s, want prompt_install", flow.Decision())
	}
	sel := flow.SelectedManager()
	if sel == nil || sel.Family != Apt || sel.Version != "2.6.1" {
		t.Fatalf("selected manager = %+v, want apt 2.6.1 (surfaced, never silent)", sel)
	}
	if missing := flow.MissingNames(); len(missing) != 2 || missing[0] != "ffmpeg" || missing[1] != "libssl3" {
		t.Fatalf("missing = %q, want [ffmpeg libssl3]", missing)
	}

	// missing: presentation is the only legal move; installing without even
	// a prompt is the ticket's core refusal (typed).
	checkStep(t, "BeginInstall@missing", flow.BeginInstall(), CodeConfirmationRequired, flow, StateMissing)
	checkStep(t, "Confirm@missing", flow.Confirm(), errs.CodePreconditionRequired, flow, StateMissing)

	if err := flow.Present(); err != nil {
		t.Fatal(err)
	}
	checkStep(t, "Present", nil, "", flow, StatePrompt)
	if flow.Prompt() != PromptInstallConfirm {
		t.Fatalf("prompt = %s, want install_confirm", flow.Prompt())
	}

	// prompt: the bypasses stay illegal.
	checkStep(t, "ChooseAlternative@install-prompt", flow.ChooseAlternative(0), errs.CodePreconditionRequired, flow, StatePrompt)
	checkStep(t, "BeginInstall@prompt", flow.BeginInstall(), CodeConfirmationRequired, flow, StatePrompt)

	if err := flow.Confirm(); err != nil {
		t.Fatal(err)
	}
	checkStep(t, "Confirm", nil, "", flow, StateConfirmed)

	// confirmed: a second confirm cannot re-enter; finish is premature.
	checkStep(t, "Confirm@confirmed", flow.Confirm(), errs.CodePreconditionRequired, flow, StateConfirmed)
	checkStep(t, "Finish@confirmed", flow.Finish(InstallOutcome{Phase: InstallSucceeded}), errs.CodePreconditionRequired, flow, StateConfirmed)

	if err := flow.BeginInstall(); err != nil {
		t.Fatal(err)
	}
	checkStep(t, "BeginInstall", nil, "", flow, StateInstalling)
	checkStep(t, "BeginInstall@installing", flow.BeginInstall(), errs.CodePreconditionRequired, flow, StateInstalling)

	if err := flow.Finish(InstallOutcome{Phase: InstallSucceeded}); err != nil {
		t.Fatal(err)
	}
	checkStep(t, "Finish(succeeded)", nil, "", flow, StateSucceeded)

	// tri-state terminals are terminal: no retry-in-flow, no re-begin.
	checkStep(t, "BeginInstall@succeeded", flow.BeginInstall(), errs.CodePreconditionRequired, flow, StateSucceeded)
	checkStep(t, "Finish@terminal", flow.Finish(InstallOutcome{Phase: InstallFailed}), errs.CodePreconditionRequired, flow, StateSucceeded)
	if out := flow.Outcome(); out == nil || out.Phase != InstallSucceeded {
		t.Fatalf("outcome = %+v, want succeeded", flow.Outcome())
	}
}

func TestFlowDeclineIsTerminal(t *testing.T) {
	flow, _ := NewFlow(flowDeps, nil)
	if err := flow.ApplyDiscovery(aptAvailable(), missingStatuses()); err != nil {
		t.Fatal(err)
	}
	if err := flow.Present(); err != nil {
		t.Fatal(err)
	}
	if err := flow.Decline(); err != nil {
		t.Fatal(err)
	}
	checkStep(t, "Decline", nil, "", flow, StateDeclined)
	// Nothing whatsoever installs after a refusal.
	checkStep(t, "BeginInstall@declined", flow.BeginInstall(), errs.CodePreconditionRequired, flow, StateDeclined)
	checkStep(t, "Present@declined", flow.Present(), errs.CodePreconditionRequired, flow, StateDeclined)
}

func TestNewFlowShapeRefusals(t *testing.T) {
	if _, err := NewFlow(nil, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("empty dependency list must be refused, got %v", err)
	}
	badDeps := []Dependency{{Name: "-flag-shaped"}}
	if _, err := NewFlow(badDeps, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("flag-shaped dependency must be refused, got %v", err)
	}
	if _, err := NewFlow(flowDeps, []Alternative{{Kind: "vm", Ref: "x"}}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("alternative kind outside the declared surface must be refused, got %v", err)
	}
	if _, err := NewFlow(flowDeps, []Alternative{{Kind: "container", Ref: ""}}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("empty alternative ref must be refused, got %v", err)
	}
}

func TestFlowDiscoveryVerdicts(t *testing.T) {
	t.Run("nothing-to-do", func(t *testing.T) {
		flow, _ := NewFlow(flowDeps, nil)
		if err := flow.ApplyDiscovery(aptAvailable(), installedStatuses()); err != nil {
			t.Fatal(err)
		}
		if flow.State() != StateDone || flow.Decision() != DecisionNothingToDo {
			t.Fatalf("all installed: state=%s decision=%s, want done/nothing_to_do", flow.State(), flow.Decision())
		}
	})
	t.Run("unverified-is-not-installed", func(t *testing.T) {
		flow, _ := NewFlow(flowDeps, nil)
		sts := []DepStatus{
			{Name: "ffmpeg", Installed: true, Verified: true},
			{Name: "libssl3", Installed: false, Verified: false, Note: "query timed out"},
		}
		if err := flow.ApplyDiscovery(aptAvailable(), sts); err != nil {
			t.Fatal(err)
		}
		if flow.Decision() != DecisionPromptInstall {
			t.Fatalf("unverified dep must prompt (never folded into satisfied), got %s", flow.Decision())
		}
		missing := flow.MissingNames()
		if len(missing) != 1 || missing[0] != "libssl3" {
			t.Fatalf("missing = %q, want the unverified name", missing)
		}
	})
	t.Run("blocked-no-manager-no-alternative", func(t *testing.T) {
		flow, _ := NewFlow(flowDeps, nil)
		if err := flow.ApplyDiscovery(allUnavailable(), missingStatuses()); err != nil {
			t.Fatal(err)
		}
		if flow.State() != StateBlocked || flow.Decision() != DecisionBlocked {
			t.Fatalf("no manager, no alternative: state=%s, want blocked (typed refusal, no fail-open)", flow.State())
		}
	})
	t.Run("unknown-probe-is-not-a-usable-manager", func(t *testing.T) {
		// One available manager + one unknown: the UNKNOWN one must not be
		// selected and must keep its note (告知 material).
		probes := aptAvailable()
		probes[3] = ProbeResult{Family: Zypper, Status: ProbeUnknown, Note: "probe timed out (re-observe)"}
		flow, _ := NewFlow(flowDeps, nil)
		if err := flow.ApplyDiscovery(probes, missingStatuses()); err != nil {
			t.Fatal(err)
		}
		if got := flow.SelectedManager(); got == nil || got.Family != Apt {
			t.Fatalf("selection must pick the AVAILABLE manager, got %+v", got)
		}
		for _, p := range flow.ProbeResults() {
			if p.Family == Zypper && p.Note == "" {
				t.Error("unknown probe must keep its honest note for the prompt")
			}
		}
	})
	t.Run("selection-is-deterministic", func(t *testing.T) {
		probes := aptAvailable()
		probes[1] = ProbeResult{Family: Dnf, Status: ProbeAvailable, Version: "4.14.0"}
		flow, _ := NewFlow(flowDeps, nil)
		if err := flow.ApplyDiscovery(probes, missingStatuses()); err != nil {
			t.Fatal(err)
		}
		if got := flow.SelectedManager(); got == nil || got.Family != Apt {
			t.Fatalf("canonical order must select apt, got %+v", got)
		}
	})
	t.Run("discovery-shape-refusals", func(t *testing.T) {
		flow, _ := NewFlow(flowDeps, nil)
		if err := flow.ApplyDiscovery(nil, missingStatuses()); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("empty probe table must be refused, got %v", err)
		}
		flow2, _ := NewFlow(flowDeps, nil)
		dup := aptAvailable()
		dup[1].Family = Apt
		if err := flow2.ApplyDiscovery(dup, missingStatuses()); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("duplicate family rows must be refused, got %v", err)
		}
		flow3, _ := NewFlow(flowDeps, nil)
		bad := missingStatuses()
		bad[0].Name = "-flag"
		if err := flow3.ApplyDiscovery(aptAvailable(), bad); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("invalid dependency name must be refused, got %v", err)
		}
		// A second discovery is a transition-law refusal, not a recompute.
		flow4, _ := NewFlow(flowDeps, nil)
		_ = flow4.ApplyDiscovery(aptAvailable(), missingStatuses())
		if err := flow4.ApplyDiscovery(aptAvailable(), missingStatuses()); !errs.Is(err, errs.CodePreconditionRequired) {
			t.Errorf("double discovery must be illegal, got %v", err)
		}
	})
}

// TestFlowNeverSilentlySwitches is the architecture.md §13 negative pin:
// the host has NO usable manager, a container alternative exists — the flow
// must stop at an EXPLICIT choice prompt carrying the honest reasons, and no
// sequence of legal transitions may ever reach confirmed/installing from
// there. The alternative pick ends the flow with a hand-off, not an install.
func TestFlowNeverSilentlySwitches(t *testing.T) {
	flow, err := NewFlow(flowDeps, containerAlt)
	if err != nil {
		t.Fatal(err)
	}
	if err := flow.ApplyDiscovery(allUnavailable(), missingStatuses()); err != nil {
		t.Fatal(err)
	}
	if flow.Decision() != DecisionOfferAlternative || flow.State() != StateMissing {
		t.Fatalf("decision=%s state=%s, want offer_alternative/missing", flow.Decision(), flow.State())
	}
	// 告知 not 静默: every family's honest reason is preserved for the UI.
	for _, p := range flow.ProbeResults() {
		if p.Status != ProbeAvailable && p.Note == "" {
			t.Errorf("family %s: unavailability must carry its reason (告知 material)", p.Family)
		}
	}
	// Even before presentation, no silent install: the confirmation gate
	// refuses, the flow never arms.
	checkStep(t, "BeginInstall@alternative-missing", flow.BeginInstall(), CodeConfirmationRequired, flow, StateMissing)

	if err := flow.Present(); err != nil {
		t.Fatal(err)
	}
	if flow.Prompt() != PromptAlternative {
		t.Fatalf("prompt = %s, want alternative_choice", flow.Prompt())
	}
	// THE negative: from the alternative prompt there is NO transition to
	// confirmed/installing. Confirm doesn't exist for this prompt kind.
	checkStep(t, "Confirm@alternative-prompt", flow.Confirm(), errs.CodePreconditionRequired, flow, StatePrompt)
	checkStep(t, "BeginInstall@alternative-prompt", flow.BeginInstall(), CodeConfirmationRequired, flow, StatePrompt)

	if err := flow.ChooseAlternative(0); err != nil {
		t.Fatal(err)
	}
	checkStep(t, "ChooseAlternative", nil, "", flow, StateAlternativeChosen)
	if got := flow.ChosenAlternative(); got != containerAlt[0] {
		t.Errorf("chosen = %+v, want %+v", got, containerAlt[0])
	}
	// The hand-off state is terminal and CANNOT install: the container path
	// is another domain's orchestration.
	checkStep(t, "BeginInstall@alternative-chosen", flow.BeginInstall(), errs.CodePreconditionRequired, flow, StateAlternativeChosen)
	checkStep(t, "Confirm@alternative-chosen", flow.Confirm(), errs.CodePreconditionRequired, flow, StateAlternativeChosen)
	// The index guard: an out-of-range pick is a schema refusal in prompt.
	flow2, _ := NewFlow(flowDeps, containerAlt)
	_ = flow2.ApplyDiscovery(allUnavailable(), missingStatuses())
	_ = flow2.Present()
	if err := flow2.ChooseAlternative(5); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("out-of-range pick must be refused, got %v", err)
	}
}

// flowFakeDriver is the Driver-seam fake: scripted verdicts with a full call
// record.
type flowFakeDriver struct {
	probes       []ProbeResult
	installed    map[string]bool
	queryErr     map[string]error
	installOut   InstallOutcome
	installCalls [][]string
	queryCalls   []string
}

func (d *flowFakeDriver) Probe(context.Context) []ProbeResult { return d.probes }

func (d *flowFakeDriver) QueryInstalled(_ context.Context, _ Family, name string) (bool, error) {
	d.queryCalls = append(d.queryCalls, name)
	if err := d.queryErr[name]; err != nil {
		return false, err
	}
	return d.installed[name], nil
}

func (d *flowFakeDriver) Install(_ context.Context, _ Family, names []string) InstallOutcome {
	d.installCalls = append(d.installCalls, append([]string(nil), names...))
	return d.installOut
}

func confirmedFlow(t *testing.T) *Flow {
	t.Helper()
	flow, err := NewFlow(flowDeps, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range []func() error{
		func() error { return flow.ApplyDiscovery(aptAvailable(), missingStatuses()) },
		flow.Present,
		flow.Confirm,
	} {
		if err := fn(); err != nil {
			t.Fatal(err)
		}
	}
	return flow
}

// TestRunInstallHonesty legs: the confirm gate, the exit-0 re-read law and
// the no-blind-retry law.
func TestRunInstallHonesty(t *testing.T) {
	t.Run("unconfirmed-flow-is-typed-refused-and-untouched", func(t *testing.T) {
		flow, _ := NewFlow(flowDeps, nil)
		if err := flow.ApplyDiscovery(aptAvailable(), missingStatuses()); err != nil {
			t.Fatal(err)
		}
		d := &flowFakeDriver{installOut: InstallOutcome{Phase: InstallSucceeded}}
		err := RunInstall(context.Background(), flow, d)
		if !errs.Is(err, CodeConfirmationRequired) {
			t.Fatalf("RunInstall without confirmation = %v, want PKG_CONFIRMATION_REQUIRED", err)
		}
		if flow.State() != StateMissing {
			t.Fatalf("refused flow must stay in its state, got %s", flow.State())
		}
		if len(d.installCalls) != 0 {
			t.Fatalf("a refused install must reach the driver zero times, got %d", len(d.installCalls))
		}
	})
	t.Run("success-settles-by-re-read", func(t *testing.T) {
		flow := confirmedFlow(t)
		d := &flowFakeDriver{installOut: InstallOutcome{Phase: InstallSucceeded}, installed: map[string]bool{"ffmpeg": true, "libssl3": true}}
		if err := RunInstall(context.Background(), flow, d); err != nil {
			t.Fatal(err)
		}
		if flow.State() != StateSucceeded {
			t.Fatalf("state = %s, want succeeded", flow.State())
		}
		if len(d.installCalls) != 1 || fmt.Sprint(d.installCalls[0]) != "[ffmpeg libssl3]" {
			t.Fatalf("install calls = %q, want exactly [[ffmpeg libssl3]]", d.installCalls)
		}
		if len(d.queryCalls) != 2 {
			t.Fatalf("re-read must query every missing name, got %q", d.queryCalls)
		}
	})
	t.Run("exit0-lied-is-a-failure", func(t *testing.T) {
		// 写后必观察: exit 0 + re-read absent → FAILED (never a lying success).
		flow := confirmedFlow(t)
		d := &flowFakeDriver{installOut: InstallOutcome{Phase: InstallSucceeded}, installed: map[string]bool{"ffmpeg": true, "libssl3": false}}
		if err := RunInstall(context.Background(), flow, d); err != nil {
			t.Fatal(err)
		}
		if flow.State() != StateFailed {
			t.Fatalf("exit 0 with absent re-read must FAIL, got %s", flow.State())
		}
		if out := flow.Outcome(); out == nil || !strings.Contains(out.Note, "refusing to report success") {
			t.Fatalf("outcome must carry the honest note, got %+v", out)
		}
	})
	t.Run("undecidable-re-read-is-uncertain", func(t *testing.T) {
		flow := confirmedFlow(t)
		d := &flowFakeDriver{installOut: InstallOutcome{Phase: InstallSucceeded},
			queryErr: map[string]error{"ffmpeg": errs.E(errs.CodeObservationStale, "query output unparseable")}}
		if err := RunInstall(context.Background(), flow, d); err != nil {
			t.Fatal(err)
		}
		if flow.State() != StateUncertain {
			t.Fatalf("undecidable re-read must be UNCERTAIN (不谎报成功), got %s", flow.State())
		}
	})
	t.Run("failed-install-terminates-without-re-read", func(t *testing.T) {
		flow := confirmedFlow(t)
		d := &flowFakeDriver{installOut: InstallOutcome{Phase: InstallFailed, Note: "exit 3"}}
		if err := RunInstall(context.Background(), flow, d); err != nil {
			t.Fatal(err)
		}
		if flow.State() != StateFailed || len(d.queryCalls) != 0 {
			t.Fatalf("failed install: state=%s queries=%q", flow.State(), d.queryCalls)
		}
	})
	t.Run("uncertain-install-never-retries", func(t *testing.T) {
		// 三态纪律: 结果不明 → 重新观察,绝不盲重试 — the orchestration calls
		// the install driver EXACTLY once and parks in uncertain.
		flow := confirmedFlow(t)
		d := &flowFakeDriver{installOut: InstallOutcome{Phase: InstallUncertain,
			Err: errs.E(executil.CodeUncertain, "killed non-cancel-safe class")}}
		if err := RunInstall(context.Background(), flow, d); err != nil {
			t.Fatal(err)
		}
		if flow.State() != StateUncertain {
			t.Fatalf("state = %s, want uncertain", flow.State())
		}
		if len(d.installCalls) != 1 {
			t.Fatalf("install calls = %d, want exactly 1 (never blind-retry)", len(d.installCalls))
		}
		checkStep(t, "BeginInstall@uncertain", flow.BeginInstall(), errs.CodePreconditionRequired, flow, StateUncertain)
	})
}

// TestFlowOverRealDriverEndToEnd drives the full flow through ExecDriver
// with scripted subprocess output (RunFunc seam) — the whole ticket path
// discovery → prompt → confirm → install → re-read without any package
// system on the host.
func TestFlowOverRealDriverEndToEnd(t *testing.T) {
	r := newFakeRunner().
		add(ClassAptProbe, scripted{res: executil.Result{ExitCode: 0, Stdout: []byte("apt 2.6.1 (amd64)\n")}}).
		add(ClassAptQuery,
			scripted{res: executil.Result{ExitCode: 1, Stderr: []byte("dpkg-query: no packages found matching ffmpeg\n")}},
			scripted{res: executil.Result{ExitCode: 1, Stderr: []byte("dpkg-query: no packages found matching libssl3\n")}},
			scripted{res: executil.Result{ExitCode: 0, Stdout: []byte("install ok installed 7:6.0-7\n")}},
			scripted{res: executil.Result{ExitCode: 0, Stdout: []byte("install ok installed 3.0.13-1\n")}}).
		add(ClassAptInstall, scripted{res: executil.Result{ExitCode: 0, Stdout: []byte("Setting up ffmpeg ...\n")}})
	d := NewExecDriver(r.runExec)

	flow, err := NewFlow(flowDeps, nil)
	if err != nil {
		t.Fatal(err)
	}
	probes := d.Probe(context.Background())
	sts := make([]DepStatus, 0, len(flowDeps))
	for _, dep := range flowDeps {
		ok, err := d.QueryInstalled(context.Background(), Apt, dep.Name)
		if err != nil {
			t.Fatal(err)
		}
		sts = append(sts, DepStatus{Name: dep.Name, Installed: ok, Verified: true})
	}
	if err := flow.ApplyDiscovery(probes, sts); err != nil {
		t.Fatal(err)
	}
	if flow.Decision() != DecisionPromptInstall || flow.MissingNames()[0] != "ffmpeg" {
		t.Fatalf("decision=%s missing=%q", flow.Decision(), flow.MissingNames())
	}
	for _, fn := range []func() error{flow.Present, flow.Confirm} {
		if err := fn(); err != nil {
			t.Fatal(err)
		}
	}
	if err := RunInstall(context.Background(), flow, d); err != nil {
		t.Fatal(err)
	}
	if flow.State() != StateSucceeded {
		t.Fatalf("end-to-end state = %s, want succeeded", flow.State())
	}
}
