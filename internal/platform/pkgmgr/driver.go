package pkgmgr

// Driver 是本包的执行缝(container Provider 的 Run 注入同规):确认流与
// 编排只依赖这个接口,executil 的真实子进程面由 ExecDriver 承担。测试在
// 两个层面注入 fake:
//
//   - RunFunc 缝:脚本化的 (Result, error) 携带各家真实格式的输出/退出码,
//     驱动 ExecDriver 全链(argv 构造 → 类路由 → 解析 → 分类)——fake 无法
//     暴露解析与分类错误的地方不在此(container testmain 同规的纯腿面)。
//   - Driver 缝:流状态机表驱动用脚本化 Driver,钉转换律与决策律。

import (
	"context"
	"fmt"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// RunFunc is the executor seam: one registered-class subprocess run
// (production: executil.Run).
type RunFunc func(ctx context.Context, class string, args, env []string) (executil.Result, error)

// ProbeStatus is the honest three-value probe verdict (architecture.md §13:
// 运行能力探测决定功能可用性). unknown 是一等居民:typed kill、输出不可
// 解释都不是"不可用"——证据不足必须如实携带,绝不折叠(fail-open 纪律的
// 镜像:不把"读不到"当"没有",也不把"读不到"当"坏")。
type ProbeStatus string

const (
	ProbeAvailable   ProbeStatus = "available"   // exit 0 + version parsed
	ProbeUnavailable ProbeStatus = "unavailable" // binary absent / start failure / non-zero exit
	ProbeUnknown     ProbeStatus = "unknown"     // typed kill / unparseable output — re-observe
)

// ProbeResult reports one family's availability with the honest reason
// surface (告知 material for the prompt UI).
type ProbeResult struct {
	Family  Family
	Status  ProbeStatus
	Version string // available only
	Bin     string // registered absolute binary ("" when the class is unregistered)
	Note    string // unavailable/unknown 的原因摘录(UI 呈现,不猜测)
}

// DepStatus is one dependency's query verdict. Verified=false means the
// query could not decide (typed reason in Note) — the flow treats unverified
// as NOT confirmed-installed and says so in the prompt (绝不把未知当已装).
type DepStatus struct {
	Name      string
	Installed bool
	Verified  bool
	Note      string
}

// InstallPhase is the honest tri-state of one install leg (architecture.md
// §12: 结果必须是三态;UNCERTAIN 重新观察,永不盲重试).
type InstallPhase string

const (
	InstallSucceeded InstallPhase = "succeeded"
	InstallFailed    InstallPhase = "failed"
	InstallUncertain InstallPhase = "uncertain" // killed non-cancel-safe class; re-observe
)

// InstallOutcome is one finished (or unobservable) install leg. Err carries
// the typed cause for failed/uncertain; Note carries a bounded, presentable
// excerpt for the UI.
type InstallOutcome struct {
	Phase InstallPhase
	Err   error
	Note  string
}

// Driver is the package-manager capability seam: probe the host, query one
// dependency, install a batch. Implementations must be safe for sequential
// use; the flow never runs drivers concurrently.
type Driver interface {
	// Probe enumerates the four families in canonical order with honest
	// three-value verdicts. "A family is unavailable" is a VALUE, not a
	// failure — the method carries no error return (naslo-d1a 项10: the
	// implementation's err was constant nil, so the signature promised a
	// failure channel that cannot happen; unknown/unavailable observations
	// ride ProbeResult.Status + Note instead).
	Probe(ctx context.Context) []ProbeResult
	// QueryInstalled answers one package's presence. An undecidable
	// observation is an error (typed), never (false, nil).
	QueryInstalled(ctx context.Context, f Family, name string) (bool, error)
	// Install installs the names with the family's non-interactive form and
	// answers the tri-state. A kill of the non-cancel-safe install class
	// arrives as InstallUncertain — the ONLY honest answer.
	Install(ctx context.Context, f Family, names []string) InstallOutcome
}

// --- ExecDriver ------------------------------------------------------------

// ExecDriver drives the registered command classes through the executor
// seam. A nil run function means executil.Run.
type ExecDriver struct {
	run RunFunc
}

// NewExecDriver builds the production driver over run (nil → executil.Run).
func NewExecDriver(run RunFunc) *ExecDriver {
	if run == nil {
		return &ExecDriver{run: executil.Run}
	}
	return &ExecDriver{run: run}
}

// excerpt folds raw child output into one bounded, presentable line (UI
// 告知 material — never a parsed fact).
func excerpt(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	const max = 200
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}

// Probe implements Driver: one version-probe class run per family. No error
// return — every per-family outcome (unavailable/unknown/available) is a
// ProbeResult value; there is no whole-probe failure shape.
func (d *ExecDriver) Probe(ctx context.Context) []ProbeResult {
	out := make([]ProbeResult, 0, len(familyOrder))
	for _, f := range familyOrder {
		out = append(out, d.probeOne(ctx, f))
	}
	return out
}

func (d *ExecDriver) probeOne(ctx context.Context, f Family) ProbeResult {
	res := ProbeResult{Family: f}
	class := probeClass(f)
	if c, ok := executil.Lookup(class); ok {
		res.Bin = c.Bin
	} else {
		res.Status = ProbeUnavailable
		res.Note = fmt.Sprintf("%s not found on this host (command class %q unregistered)", f, class)
		return res
	}
	argv, err := ProbeArgs(f)
	if err != nil {
		res.Status = ProbeUnknown
		res.Note = err.Error() // unreachable: f is from familyOrder
		return res
	}
	r, rerr := d.run(ctx, class, argv, nil)
	switch {
	case rerr != nil:
		if errs.Is(rerr, executil.CodeStartFailed) {
			// The executable could not be started (ENOENT/EACCES): a
			// configuration fact, provably zero side effects.
			res.Status = ProbeUnavailable
			res.Note = rerr.Error()
			return res
		}
		// Typed kill (cancel/timeout/uncertain): no verdict was observed.
		res.Status = ProbeUnknown
		res.Note = rerr.Error()
		return res
	case r.ExitCode != 0:
		res.Status = ProbeUnavailable
		res.Note = fmt.Sprintf("%s --version exited %d: %s", f, r.ExitCode, excerpt(r.Stderr))
		return res
	case r.Truncated:
		res.Status = ProbeUnknown
		res.Note = "probe output was truncated — no verdict without full evidence"
		return res
	}
	v, ok := parseProbe(f, r.Stdout)
	if !ok {
		res.Status = ProbeUnknown
		res.Note = fmt.Sprintf("unparseable %s version output: %q", f, excerpt(r.Stdout))
		return res
	}
	res.Status = ProbeAvailable
	res.Version = v
	res.Note = ""
	return res
}

// QueryInstalled implements Driver.
func (d *ExecDriver) QueryInstalled(ctx context.Context, f Family, name string) (bool, error) {
	class := queryClass(f)
	if _, ok := executil.Lookup(class); !ok {
		return false, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("pkgmgr: %s query class %q unregistered (tool absent on this host)", f, class),
			"family", string(f))
	}
	argv, err := QueryArgs(f, name)
	if err != nil {
		return false, errs.E(errs.CodeSchemaInvalid, err.Error(), "package", name)
	}
	r, rerr := d.run(ctx, class, argv, nil)
	if rerr != nil {
		// Typed kill of a read-only class: re-observation is the recovery —
		// passthrough, never folded into a negative answer.
		return false, rerr
	}
	switch {
	case r.ExitCode == 0:
		if r.Truncated {
			return false, errs.E(errs.CodeObservationStale,
				fmt.Sprintf("pkgmgr: %s query output for %q was truncated — no verdict without full evidence", f, name),
				"family", string(f), "package", name)
		}
		installed, ok := parseQuery(f, name, r.Stdout)
		if !ok {
			return false, errs.E(errs.CodeObservationStale,
				fmt.Sprintf("pkgmgr: unparseable %s query output for %q: %q", f, name, excerpt(r.Stdout)),
				"family", string(f), "package", name)
		}
		return installed, nil
	case r.ExitCode == 1 && looksNotFound(f, name, r.Stdout, r.Stderr):
		return false, nil
	default:
		return false, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("pkgmgr: %s query for %q exited %d without the family not-found marker: %s",
				f, name, r.ExitCode, excerpt(r.Stderr)),
			"family", string(f), "package", name)
	}
}

// Install implements Driver. The class is NOT cancel-safe, so every kill
// already arrives from the registry as EXEC_UNCERTAIN; this method folds it
// — and every other observed shape — into the tri-state.
func (d *ExecDriver) Install(ctx context.Context, f Family, names []string) InstallOutcome {
	class := installClass(f)
	if _, ok := executil.Lookup(class); !ok {
		return InstallOutcome{Phase: InstallFailed,
			Err: errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("pkgmgr: %s install class %q unregistered (tool absent on this host)", f, class),
				"family", string(f)),
		}
	}
	argv, err := InstallArgs(f, names)
	if err != nil {
		return InstallOutcome{Phase: InstallFailed,
			Err: errs.E(errs.CodeSchemaInvalid, err.Error()),
		}
	}
	env := installEnv(f)
	r, rerr := d.run(ctx, class, argv, env)
	if rerr != nil {
		if errs.Is(rerr, executil.CodeUncertain) {
			// The typed kill contract of a non-cancel-safe class: the
			// effect extent is unproven — re-observe, never blind-retry.
			return InstallOutcome{Phase: InstallUncertain, Err: rerr, Note: rerr.Error()}
		}
		// EXEC_START_FAILED / EXEC_ARGV_REJECTED: provably zero side
		// effects — an honest failed leg.
		return InstallOutcome{Phase: InstallFailed, Err: rerr, Note: rerr.Error()}
	}
	if r.ExitCode != 0 {
		return InstallOutcome{Phase: InstallFailed,
			Note: fmt.Sprintf("%s install exited %d: %s", f, r.ExitCode, excerpt(r.Stderr)),
		}
	}
	// exit 0 alone is NOT the verdict — the flow's 写后必观察 re-read
	// (RunInstall) settles it; the driver only reports what it observed.
	return InstallOutcome{Phase: InstallSucceeded}
}

// installEnv is the family's explicit child environment beyond the base
// PATH/HOME: only apt's non-interactive frontend contract.
func installEnv(f Family) []string {
	if f == Apt {
		return []string{"DEBIAN_FRONTEND=noninteractive"}
	}
	return nil
}
