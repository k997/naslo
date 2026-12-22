package executil

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/errs"
)

// TestRunSelfSIGKILLIsTypedKill is the acceptance leg 真 SIGKILL: the child
// really SIGKILLs itself (sh -c "kill -9 $$"), both contexts alive, so the
// ONLY evidence is the wait status — the death must classify as the typed
// external-signal kill (EXEC_KILLED), never a generic internal failure, and
// the os/exec sentinel ExitCode -1 must never reach the observed-outcome
// channel. (Ported shape: 旧仓 rclone_runner_test.go
// TestRealRunnerExternalSignalKillIsTypedCancellation, the self-kill variant.)
func TestRunSelfSIGKILLIsTypedKill(t *testing.T) {
	res, err := Run(context.Background(), "test.self-kill", shScript("kill -9 $$"), nil)
	if err == nil {
		t.Fatalf("a self-SIGKILLed child must answer a typed kill error, got nil error with %+v", res)
	}
	if !errs.Is(err, CodeKilled) {
		t.Fatalf("the signal death must classify as EXEC_KILLED, got %v", err)
	}
	if !strings.Contains(err.Error(), "killed before exit") || !strings.Contains(err.Error(), "signaled externally") {
		t.Fatalf("the signal kill did not classify as the typed external-signal kill: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("a signal death must not carry an observed exit code, got %d", res.ExitCode)
	}
}

// TestRunExternalSIGKILLIsTypedKill drives the 旧仓 外杀实弹 scenario
// (rclone_runner_test.go TestRealRunnerExternalSignalKillIsTypedCancellation):
// the child publishes its pid, an out-of-scope third party SIGKILLs it while
// both contexts are alive, and the shared contract answers EXEC_KILLED with
// no fabricated exit code.
func TestRunExternalSIGKILLIsTypedKill(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	type answer struct {
		res Result
		err error
	}
	done := make(chan answer, 1)
	go func() {
		res, err := Run(context.Background(), "test.sh-c",
			[]string{"-c", "echo $$ > " + pidFile + "; exec sleep 30"}, nil)
		done <- answer{res, err}
	}()
	var pid int
	for deadline := time.Now().Add(10 * time.Second); pid == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the child never published its pid")
		}
		b, rerr := os.ReadFile(pidFile)
		if rerr == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatalf("external kill: %v", err)
	}
	a := <-done
	if a.err == nil {
		t.Fatalf("an externally SIGKILLed child must answer a typed kill error, got nil error with %+v", a.res)
	}
	if !errs.Is(a.err, CodeKilled) {
		t.Fatalf("the external kill must classify as EXEC_KILLED, got %v", a.err)
	}
	if a.res.ExitCode != 0 {
		t.Fatalf("an external signal death must not carry an observed exit code, got %d", a.res.ExitCode)
	}
}

// TestRunTimeoutKillIsTyped pins the per-class timeout: the deadline kill of
// a cancel-safe class answers EXEC_TIMEOUT — the IDP-12 order (context facts
// BEFORE the wait status) is what keeps this from being misread as an
// observed ExitCode -1. (Ported: TestRealRunnerTimeoutKillIsTypedCancellation.)
func TestRunTimeoutKillIsTyped(t *testing.T) {
	res, err := Run(context.Background(), "test.slow-300ms", slowArgs(), nil)
	if err == nil {
		t.Fatalf("a timeout kill must answer a typed kill error, got nil error with %+v", res)
	}
	if !errs.Is(err, CodeTimeout) {
		t.Fatalf("the timeout kill must classify as EXEC_TIMEOUT, got %v", err)
	}
	if !strings.Contains(err.Error(), "timeout after 300ms") {
		t.Fatalf("the timeout cause is missing from the typed error: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("a killed run must not carry an observed exit code, got %d", res.ExitCode)
	}
}

// TestRunCallerCancelIsTyped: the caller's cancellation kills the child and
// answers EXEC_CANCELLED on a cancel-safe class. (Ported:
// TestRealRunnerCallerCancelIsTypedCancellation.)
func TestRunCallerCancelIsTyped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	defer cancel()
	res, err := Run(ctx, "test.slow-60s", slowArgs(), nil)
	if err == nil {
		t.Fatalf("a caller-cancel kill must answer a typed kill error, got nil error with %+v", res)
	}
	if !errs.Is(err, CodeCancelled) {
		t.Fatalf("the caller-cancel kill must classify as EXEC_CANCELLED, got %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("a killed run must not carry an observed exit code, got %d", res.ExitCode)
	}
}

// TestRunNonCancelSafeKillIsUncertain pins the command-class property
// (docs/lessons/concurrency.md §3): 破坏性命令被杀 = UNCERTAIN — every kill
// cause (timeout, cancellation, external signal) of a non-cancel-safe class
// answers EXEC_UNCERTAIN with the Uncertain retry class (never blind-retry).
// (Ported: TestResticUncertainOnlyForNonCancelSafeKills, over real children.)
func TestRunNonCancelSafeKillIsUncertain(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		_, err := Run(context.Background(), "test.slow-unsafe-300ms", slowArgs(), nil)
		if !errs.Is(err, CodeUncertain) {
			t.Fatalf("a killed non-cancel-safe class must answer EXEC_UNCERTAIN, got %v", err)
		}
	})
	t.Run("caller-cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := Run(ctx, "test.slow-unsafe-300ms", slowArgs(), nil)
		if !errs.Is(err, CodeUncertain) {
			t.Fatalf("a cancelled non-cancel-safe class must answer EXEC_UNCERTAIN, got %v", err)
		}
	})
	t.Run("external-signal", func(t *testing.T) {
		_, err := Run(context.Background(), "test.self-kill-unsafe", shScript("kill -9 $$"), nil)
		if !errs.Is(err, CodeUncertain) {
			t.Fatalf("a signal-killed non-cancel-safe class must answer EXEC_UNCERTAIN, got %v", err)
		}
	})
	t.Run("retry-class-is-uncertain", func(t *testing.T) {
		_, err := Run(context.Background(), "test.slow-unsafe-300ms", slowArgs(), nil)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code.RetryClass() != errs.Uncertain {
			t.Fatalf("EXEC_UNCERTAIN must carry the Uncertain retry class, got %v", err)
		}
	})
}

// TestRunObservedExitPassesThrough: the classification order must not eat
// the observed-outcome path — a child that exits by itself (ANY code) while
// both contexts are alive answers {ExitCode: n}, nil error. (Ported:
// TestRealRunnerObservedExitPassesThrough; the restic exit-3 vocabulary.)
func TestRunObservedExitPassesThrough(t *testing.T) {
	res, err := Run(context.Background(), "test.exit3", shScript("exit 3"), nil)
	if err != nil {
		t.Fatalf("a self-exited child must answer a nil error, got %v", err)
	}
	if res.ExitCode != 3 {
		t.Fatalf("the observed exit code must pass through, got %+v", res)
	}
}

// TestRunBoundedBufferMarksTruncation: output beyond the class limit is
// dropped with the Truncated marker set — the captured bytes stay a prefix,
// the child is never broken, and the exit is still the observed outcome.
func TestRunBoundedBufferMarksTruncation(t *testing.T) {
	res, err := Run(context.Background(), "test.hello-bounded", shScript("printf hello-world"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Stdout) != "hello" {
		t.Fatalf("stdout = %q, want the 5-byte prefix %q", res.Stdout, "hello")
	}
	if !res.Truncated {
		t.Fatal("the overflow beyond the 5-byte stdout limit must set the Truncated marker")
	}
	if res.ExitCode != 0 {
		t.Fatalf("the observed exit code must pass through, got %d", res.ExitCode)
	}
}

// TestRunWaitsPastTheWaitDelayNotBeyondIt: a child that exits while an
// orphaned grandchild keeps the stdout pipe open must be reaped by the
// WaitDelay, not by the 30s timeout (旧仓 executeAction 的 ErrWaitDelay
// 收口: pipes held past the delay are not a death — the exit is observed).
func TestRunWaitsPastTheWaitDelayNotBeyondIt(t *testing.T) {
	start := time.Now()
	res, err := Run(context.Background(), "test.grandchild-pipe", shScript("sleep 30 & exit 0"), nil)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("the child exited by itself (code 0); the late pipe is not a death: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0", res.ExitCode)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("WaitDelay did not bound the drain window: elapsed %s", elapsed)
	}
}

// TestChildEnvPinnedBase is the acceptance leg of naslo-a6ah: a HOSTILE
// PATH/HOME planted in the parent process never reaches the child — the
// child's PATH/HOME are exactly the pinned constants (DefaultChildPATH /
// DefaultChildHOME); a class-whitelisted key passes through with the
// request's value. The child sees EXACTLY the minimal explicit set. (Ported:
// 旧仓 restic_test.go TestRealRunnerMinimalExplicitEnv; a6ah flipped the
// base from pass-through to pinned constants — HOME pinned, not dropped,
// because restic hard-exits without a resolvable cache dir, 实机钉死.)
func TestChildEnvPinnedBase(t *testing.T) {
	t.Setenv("HOME", "/home/naslo-fixture")
	t.Setenv("PATH", "/attacker/path:/usr/local/evil")
	t.Setenv("FOO", "canary")

	res, err := Run(context.Background(), "test.env", nil, []string{"NASLO_TEST_TOKEN=via-request-env"})
	if err != nil {
		t.Fatal(err)
	}
	child := parseEnv(res.Stdout)
	want := map[string]string{
		"PATH":             DefaultChildPATH,
		"HOME":             ChildHOME(),
		"NASLO_TEST_TOKEN": "via-request-env",
	}
	for k, v := range want {
		if child[k] != v {
			t.Errorf("child env %s = %q, want %q (full child env: %v)", k, child[k], v, child)
		}
	}
	if len(child) != len(want) {
		t.Errorf("child env must be EXACTLY the minimal explicit set %v, got %d variables: %v", want, len(child), child)
	}
	if _, leaked := child["FOO"]; leaked {
		t.Error("the host-process canary FOO leaked into the child (env injection attempt succeeded)")
	}
	if got := child["PATH"]; got != DefaultChildPATH {
		t.Errorf("the injected hostile parent PATH reached the child: got %q, want pinned %q", got, DefaultChildPATH)
	}
	if got := child["HOME"]; got != ChildHOME() {
		t.Errorf("the injected hostile parent HOME reached the child: got %q, want pinned %q", got, ChildHOME())
	}
}

// TestRunEnvKeyOutsideWhitelistRefused: a request carrying a non-whitelisted
// env key is refused pre-spawn (provably zero subprocess side effects).
// PATH/HOME are pinned constants — not requestable either.
func TestRunEnvKeyOutsideWhitelistRefused(t *testing.T) {
	for _, kv := range []string{"FOO=canary", "PATH=/a", "HOME=/x"} {
		_, err := Run(context.Background(), "test.env", nil, []string{kv})
		if !errs.Is(err, CodeEnvRejected) {
			t.Fatalf("a non-whitelisted env key %q must answer EXEC_ENV_REJECTED, got %v", kv, err)
		}
	}
}

// TestRunEnvMalformedAndDuplicateRefused: env entries must be KEY=VALUE,
// non-empty key, no duplicates — all pre-spawn refusals.
func TestRunEnvMalformedAndDuplicateRefused(t *testing.T) {
	cases := [][]string{
		{"NOEQUALS"},
		{"=novalue"},
		{"NASLO_TEST_TOKEN=a", "NASLO_TEST_TOKEN=b"},
	}
	for _, env := range cases {
		_, err := Run(context.Background(), "test.env", nil, env)
		if !errs.Is(err, CodeEnvRejected) {
			t.Errorf("env %q must answer EXEC_ENV_REJECTED, got %v", env, err)
		}
	}
}

// TestRunEnvRejectionNeverEchoesEntryBytes: 拒绝词是凭据通道的金丝雀
// (§8.1:凭据永不进错误串)——无 "=" 的畸形项整条都可能是秘密材料
// (bare token、粘贴丢键的密码),拒绝错误不得携带条目任何字节;键
// 形态正常的白名单外键,拒绝词只携带键名,不得携带值。
func TestRunEnvRejectionNeverEchoesEntryBytes(t *testing.T) {
	const secretValue = "hunter2-SECRET-VALUE-canary"
	const bareSecret = "pasted-password-without-key"
	// 畸形无 "=" 项:整条即秘密材料,错误串零回显。
	_, err := Run(context.Background(), "test.env", nil, []string{bareSecret})
	if !errs.Is(err, CodeEnvRejected) {
		t.Fatalf("bare secret entry must answer EXEC_ENV_REJECTED, got %v", err)
	}
	if msg := err.Error(); strings.Contains(msg, bareSecret) {
		t.Fatalf("EXEC_ENV_REJECTED echoed the malformed entry bytes: %s", msg)
	}
	// 白名单外键:值是秘密材料,错误串不得回显值(键名允许)。
	_, err = Run(context.Background(), "test.env", nil, []string{"RESTIC_PASSWORD=" + secretValue})
	if !errs.Is(err, CodeEnvRejected) {
		t.Fatalf("non-whitelisted key must answer EXEC_ENV_REJECTED, got %v", err)
	}
	if msg := err.Error(); strings.Contains(msg, secretValue) {
		t.Fatalf("EXEC_ENV_REJECTED echoed the rejected env VALUE: %s", msg)
	}
}

// TestRunArgvOutsideWhitelistRefused: argv beyond the class shape is a typed
// pre-spawn refusal.
func TestRunArgvOutsideWhitelistRefused(t *testing.T) {
	// test.exit3 pins ExactArgs(): any argument at all is outside the shape.
	_, err := Run(context.Background(), "test.exit3", []string{"extra"}, nil)
	if !errs.Is(err, CodeArgvRejected) {
		t.Fatalf("argv beyond the pinned shape must answer EXEC_ARGV_REJECTED, got %v", err)
	}
	// The parameterized sh-c class: the leading "-c" is pinned too.
	_, err = Run(context.Background(), "test.sh-c", []string{"-e", "x"}, nil)
	if !errs.Is(err, CodeArgvRejected) {
		t.Fatalf("a changed argv prefix must answer EXEC_ARGV_REJECTED, got %v", err)
	}
}

// TestRunUnknownClassRefused: Run only speaks class names; the executable is
// the registered one, never a caller-supplied path.
func TestRunUnknownClassRefused(t *testing.T) {
	_, err := Run(context.Background(), "test.never-registered", nil, nil)
	if !errs.Is(err, CodeClassUnregistered) {
		t.Fatalf("an unregistered class must answer EXEC_CLASS_UNREGISTERED, got %v", err)
	}
}

// TestRunStartFailureIsTyped: a registered absolute path that cannot exist
// is the start-failure shape — the child never existed, provably zero
// subprocess side effects.
func TestRunStartFailureIsTyped(t *testing.T) {
	res, err := Run(context.Background(), "test.missing-bin", nil, nil)
	if !errs.Is(err, CodeStartFailed) {
		t.Fatalf("a missing executable must answer EXEC_START_FAILED, got %v", err)
	}
	if res.ExitCode != 0 || res.Stdout != nil {
		t.Fatalf("a start failure must carry no fabricated outcome, got %+v", res)
	}
}

// TestRunSelfSIGKILLKeepsStreamedBytesAndBoundedStderr: a kill of a
// cancel-safe class that wrote stdout/stderr before dying delivers both the
// bytes and the typed kill (no fabricated exit code).
func TestRunSelfSIGKILLKeepsStreamedBytesAndBoundedStderr(t *testing.T) {
	res, err := Run(context.Background(), "test.self-kill-unsafe-echo", shScript("printf out; printf err 1>&2; kill -9 $$"), nil)
	if !errs.Is(err, CodeKilled) {
		t.Fatalf("the self-SIGKILL must answer EXEC_KILLED, got %v", err)
	}
	if string(res.Stdout) != "out" || string(res.Stderr) != "err" {
		t.Fatalf("stdout=%q stderr=%q, want the bytes written before the kill", res.Stdout, res.Stderr)
	}
	if res.ExitCode != 0 {
		t.Fatalf("a signal death must not carry an observed exit code, got %d", res.ExitCode)
	}
	if res.Truncated {
		t.Fatal("1-byte-per-stream output must not trip the bounded capture")
	}
}
