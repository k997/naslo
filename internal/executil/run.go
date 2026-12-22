package executil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"time"

	"naslo/internal/errs"
)

// Result is one finished subprocess's observed output. A normal process
// exit — ANY exit code — arrives here with a nil error; the error channel is
// reserved for "no outcome was observed" (a kill, a start failure). ExitCode
// is the observed exit code (0 for a clean exit; a killed run reports 0
// here — the -1 sentinel of a signal death is never folded into an observed
// outcome, docs/lessons/concurrency.md §3). Truncated marks that the bounded
// capture hit its limit (the buffers are prefixes of the full output).
// StdinComplete is the one-shot stdin face's delivery fact (RunWithStdin,
// stdin.go); it is always true-with-meaning only on that face — Run and
// Stream never attach stdin, so they leave it false.
type Result struct {
	Stdout        []byte
	Stderr        []byte
	ExitCode      int
	Truncated     bool
	StdinComplete bool
}

// Run executes one registered command class: the class's pinned absolute
// executable, argv validated against the class's shape (白名单拒绝在 spawn
// 之前), the minimal explicit child environment, the class's timeout and
// WaitDelay, bounded stdout/stderr capture, and the typed kill contract.
// A class that declares a stdin budget (StdinMax > 0) is driven through
// RunWithStdin (stdin.go) — Run never attaches stdin.
//
// The returned error is a *errs.Error with one of this package's EXEC_*
// codes; a non-nil error means NO outcome was observed (kill/start failure)
// and ExitCode stays 0 — an observed non-zero exit is a nil-error Result,
// the caller's class-specific semantics (e.g. restic exit 3 双事实) read it.
func Run(ctx context.Context, className string, args []string, env []string) (Result, error) {
	c, err := lookupClass(className)
	if err != nil {
		return Result{}, err
	}
	return execClass(ctx, c, args, env, nil)
}

// execClass is the spawn/wait/classify pipeline Run and RunWithStdin share
// (the classification itself is untouched — classify stays THE typed kill
// contract for both faces). stdin is the optional one-shot payload: non-nil
// and non-empty only on the RunWithStdin face, where the class shape has
// already been checked against StdinMax.
func execClass(ctx context.Context, c *Class, args, env []string, stdin []byte) (Result, error) {
	if err := c.Args(args); err != nil {
		return Result{}, argvRejected(c, err)
	}
	childEnv, err := c.buildEnv(env)
	if err != nil {
		return Result{}, err
	}
	timeout := c.timeout()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, c.Bin, args...)
	cmd.Env = childEnv
	setChildProcAttr(cmd)
	cmd.WaitDelay = c.waitDelay()
	stdout := &boundedBuffer{limit: c.stdoutLimit()}
	stderr := &boundedBuffer{limit: c.stderrLimit()}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	// The stdin pipe is created BEFORE Start: pipe-setup failure is the
	// start-failure family (the child never existed, provably zero side
	// effects — the same posture as stream.go's os.Pipe failure).
	var stdinPipe io.WriteCloser
	if len(stdin) > 0 {
		p, perr := cmd.StdinPipe()
		if perr != nil {
			return Result{}, startFailed(c, perr)
		}
		stdinPipe = p
	}

	// Pdeathsig fires when the SPAWNING THREAD dies: the serial exec window
	// runs on a locked OS thread so the signal means "this process died",
	// never a random runtime thread exit (旧仓 executeAction 纪律).
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := cmd.Start(); err != nil {
		return Result{}, spawnRefusal(c, ctx, runCtx, timeout, err)
	}
	res := Result{}
	if stdinPipe != nil {
		// The one-shot write is SYNCHRONOUS between Start and Wait, and it
		// can never stall: StdinMax ≤ PIPE_BUF means the whole payload fits
		// the kernel pipe buffer of a live reader, and a dead/closed reader
		// fails the write immediately (EPIPE).
		//
		// stdin 写失败的分类裁决(naslo-f7k.3,钉死不含糊):
		//   - 永远不是 start 失败。start 失败的语义是"子进程从未存在,可证
		//     零副作用"(startFailed);写失败发生在 Start 成功之后——子进程
		//     已存在,副作用面已打开。
		//   - 它也不自成一类三态结局:写失败只可能意味着管道读端已不在
		//     (子进程已退出,或已关闭 stdin)——子进程的真实结局必由
		//     Wait/classify 观察。因此分类链一字不动,交付事实以
		//     res.StdinComplete=false 如实携带,绝不并入错误通道掩盖已
		//     观察到的退出。
		//   - 消费纪律:StdinComplete=false 的"成功退出"不得当作写入型命令
		//     的 ACK(如 smb.passwd.set 的消费者必须写后观察,
		//     lessons/config-mutation.md §1);秘密本身绝不进任何错误文本。
		res.StdinComplete = deliverStdin(stdinPipe, stdin)
	}
	werr := cmd.Wait()
	// A death by OUR deadline/cancellation is never folded into the late-
	// pipe shape: the context facts classify first (classify's order, IDP-12).
	if werr != nil && errors.Is(werr, exec.ErrWaitDelay) && ctx.Err() == nil && runCtx.Err() == nil {
		// The child exited by itself; an orphaned grandchild held the pipes
		// past the WaitDelay. The exit is an observed outcome; the late
		// pipes are not a death. A non-zero exit keeps its ExitError so the
		// code passes through below.
		if code := cmd.ProcessState.ExitCode(); code == 0 {
			werr = nil
		}
	}
	res.Stdout = stdout.buf.Bytes()
	res.Stderr = stderr.buf.Bytes()
	res.Truncated = stdout.overflow || stderr.overflow
	return classify(ctx, runCtx, timeout, c, res, werr)
}

// classify is the typed kill contract BOTH faces share (Run's buffered wait
// and Stream's streaming wait). Classification order is the contract
// (docs/lessons/concurrency.md §3, 旧仓 IDP-12/NX-0463):
//
//  1. ctx facts FIRST — a context kill's wait status is the same
//     *exec.ExitError(signal: killed, exit -1) as a spontaneous death, so
//     consulting errors.As first would misreport OUR OWN kill as an
//     observed outcome (ExitCode -1, nil error) and make the typed kill
//     classes dead code.
//  2. errors.As(*exec.ExitError) while BOTH contexts are alive: the wait
//     status speaks. ExitCode < 0 = signalled = killed from OUTSIDE this
//     executor (OOM killer, operator) — the child observed no exit, so the
//     death answers the typed kill contract, never a fabricated outcome.
//     ExitCode >= 0 = a genuine self-exit (ANY code) — an observed outcome
//     on the Result channel, nil error.
//  3. Any other wait error: the invocation failed — the child never ran
//     to an exit (start-failure shape).
//
// The class's declared cancel-safety then decides the CODE of every kill:
// cancel-safe classes answer the typed cause (EXEC_CANCELLED /
// EXEC_TIMEOUT / EXEC_KILLED); non-cancel-safe classes answer EXEC_UNCERTAIN
// for every kill cause — side-effect extent unprovable, re-observe, never
// blind-retry.
func classify(ctx, runCtx context.Context, timeout time.Duration, c *Class, res Result, werr error) (Result, error) {
	if werr == nil {
		return res, nil
	}
	// 1. Context facts first.
	if ctx.Err() != nil {
		return res, c.killError("caller cancelled", CodeCancelled)
	}
	if runCtx.Err() != nil {
		return res, c.killError(fmt.Sprintf("timeout after %s", timeout), CodeTimeout)
	}
	// 2. The wait status: both contexts alive.
	var exitErr *exec.ExitError
	if errors.As(werr, &exitErr) {
		if code := exitErr.ExitCode(); code < 0 {
			return res, c.killError(fmt.Sprintf("signaled externally (%s)", signalOf(exitErr)), CodeKilled)
		}
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	// 3. Not a process exit: the invocation never reached an exit.
	return Result{}, errs.E(CodeStartFailed,
		fmt.Sprintf("executil: class %q: subprocess invocation failed: %v", c.Name, werr),
		"class", c.Name)
}

// spawnRefusal classifies a cmd.Start failure: an ALREADY-cancelled or
// already-deadlined context makes Start itself return context.Canceled/
// DeadlineExceeded (exec checks ctx first) — that is the same typed kill the
// context facts dictate (docs/lessons/concurrency.md §3 order: context facts
// before the error's shape), NOT a start failure. Only a spawn error while
// both contexts are alive is EXEC_START_FAILED (ENOENT/EACCES: the child
// never existed, provably zero side effects).
func spawnRefusal(c *Class, ctx, runCtx context.Context, timeout time.Duration, err error) error {
	switch {
	case ctx.Err() != nil:
		return c.killError("caller cancelled", CodeCancelled)
	case runCtx.Err() != nil:
		return c.killError(fmt.Sprintf("timeout after %s", timeout), CodeTimeout)
	default:
		return startFailed(c, err)
	}
}

// killError folds one kill cause with the class's declared cancel-safety.
func (c *Class) killError(cause string, code errs.Code) error {
	if !c.CancelSafe {
		return errs.E(CodeUncertain,
			fmt.Sprintf("executil: class %q killed before exit (%s): the class is not cancel-safe — side-effect extent is unproven, re-observe, never blind-retry", c.Name, cause),
			"class", c.Name, "cause", cause)
	}
	return errs.E(code,
		fmt.Sprintf("executil: class %q killed before exit (%s): cancel-safe class, no side effects to reconcile", c.Name, cause),
		"class", c.Name, "cause", cause)
}
