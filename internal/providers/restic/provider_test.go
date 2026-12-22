package restic

// N-0568 classification legs (真实子进程,注入不可伪造):被杀按类的
// cancel-safety 折叠(信号/caller-cancel/timeout → EXEC_* 码),观察
// 到的退出(任何码,含 restic exit 1)与"未观察到结局"严格分离,
// exit 3 双事实保留回执,引擎不可用答 500 typed。

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// TestKillClassificationRealSignal (SIGKILL 族腿): a REAL child
// killing itself with SIGKILL must answer the typed kill contract
// folded by the class's declared cancel-safety — cancel-safe →
// EXEC_KILLED, non-cancel-safe → EXEC_UNCERTAIN; never a fabricated
// observed exit (docs/lessons/concurrency.md §3).
func TestKillClassificationRealSignal(t *testing.T) {
	_, err := executil.Run(t.Context(), "test.restic-selfkill-safe", []string{"-c", "kill -9 $$"}, nil)
	if !errs.Is(err, executil.CodeKilled) {
		t.Fatalf("a signaled cancel-safe child must be EXEC_KILLED, got %v", err)
	}
	_, err = executil.Run(t.Context(), "test.restic-selfkill-unsafe", []string{"-c", "kill -9 $$"}, nil)
	if !errs.Is(err, executil.CodeUncertain) {
		t.Fatalf("a signaled non-cancel-safe child must be EXEC_UNCERTAIN, got %v", err)
	}
	// The killed outcome carries NO observed exit: a signal death is
	// not an exit code the provider may interpret.
	res, err := executil.Run(t.Context(), "test.restic-selfkill-unsafe", []string{"-c", "kill -9 $$"}, nil)
	if err == nil || res.ExitCode != 0 {
		t.Fatalf("a killed run must report no observed exit, got %+v %v", res, err)
	}
}

// TestCallerCancelClassification (旧仓 TestRealRunnerKillClassification
// 的 caller-cancel 腿): an already-cancelled context kills before the
// child exists — cancel-safe classes answer EXEC_CANCELLED, non-cancel-
// safe ones EXEC_UNCERTAIN (side-effect extent unprovable).
func TestCallerCancelClassification(t *testing.T) {
	if resticBin == "" {
		t.Skip("restic binary not available")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // kill before spawn
	_, err := executil.Run(ctx, ClassVersion, VersionArgs(), nil)
	if !errs.Is(err, executil.CodeCancelled) {
		t.Fatalf("cancelled cancel-safe class must be EXEC_CANCELLED, got %v", err)
	}
	_, err = executil.Run(ctx, ClassPrune, PruneArgs("/srv/repo", ""),
		[]string{envPasswordKey + "=pw"})
	if !errs.Is(err, executil.CodeUncertain) {
		t.Fatalf("cancelled non-cancel-safe class must be EXEC_UNCERTAIN, got %v", err)
	}
}

// TestTimeoutClassification: the real binary under a nanosecond class
// deadline answers the typed timeout (never an observed exit).
func TestTimeoutClassification(t *testing.T) {
	if resticBin == "" {
		t.Skip("restic binary not available")
	}
	_, err := executil.Run(t.Context(), "test.restic-version-tiny", []string{"version"}, nil)
	if !errs.Is(err, executil.CodeTimeout) {
		t.Fatalf("a timed-out cancel-safe class must be EXEC_TIMEOUT, got %v", err)
	}
}

// TestStartFailureIsTyped500 (N-0568 "500 typed" 腿): an engine binary
// that cannot exist is the EXEC_START_FAILED shape — typed, 500, zero
// side effects, never an untyped leak.
func TestStartFailureIsTyped500(t *testing.T) {
	_, err := executil.Run(t.Context(), "test.restic-missing-bin", []string{"version"}, nil)
	if !errs.Is(err, executil.CodeStartFailed) {
		t.Fatalf("a missing binary must be EXEC_START_FAILED, got %v", err)
	}
	if executil.CodeStartFailed.HTTPStatus() != http.StatusInternalServerError {
		t.Fatalf("the start-failure code must map 500, got %d", executil.CodeStartFailed.HTTPStatus())
	}
}

// TestObservedExitIsNeverKilled (exit 1 vs signal 区分): a real restic
// run against a nonexistent repository exits with an OBSERVED non-zero
// code — an *ExitError carrying the code, provably not a kill.
func TestObservedExitIsNeverKilled(t *testing.T) {
	if resticBin == "" {
		t.Skip("restic binary not available")
	}
	r, err := New(Config{Location: "/naslo-absent-restic-repo", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Snapshots(t.Context(), nil)
	exit, ok := AsExitError(err)
	if !ok {
		t.Fatalf("an engine-decided failure must be an observed exit, got %v", err)
	}
	if exit.Code == 0 {
		t.Fatalf("observed exit code must be non-zero: %+v", exit)
	}
	if errs.Is(err, executil.CodeKilled) || errs.Is(err, executil.CodeUncertain) ||
		errs.Is(err, executil.CodeTimeout) || errs.Is(err, executil.CodeCancelled) {
		t.Fatalf("an observed exit must never fold into a kill class: %v", err)
	}
}

// TestProviderExitFolding: the provider folds executil's nil-error
// non-zero Result into the typed *ExitError carrying class/code/
// stderr; a zero exit passes through untouched.
func TestProviderExitFolding(t *testing.T) {
	if resticBin == "" {
		t.Skip("restic binary not available")
	}
	r, err := New(Config{Location: "/naslo-absent-restic-repo", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Snapshots(t.Context(), nil)
	exit, ok := AsExitError(err)
	if !ok {
		t.Fatal(err)
	}
	if exit.Class != ClassSnapshots {
		t.Fatalf("exit class = %q, want %q", exit.Class, ClassSnapshots)
	}
	// The typed code is a Go error fact, errors.As-visible.
	var e *ExitError
	if !errors.As(err, &e) || e != exit {
		t.Fatalf("errors.As must find the exit: %v", err)
	}
	if e.Stderr == "" {
		t.Fatalf("the observed stderr must ride the exit: %+v", e)
	}
}

// TestNewConfigValidation: session inputs are fail-closed typed before
// any spawn.
func TestNewConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
	}{
		{"empty location", Config{Password: "p"}},
		{"relative location", Config{Location: "srv/repo", Password: "p"}},
		{"flag-shaped location", Config{Location: "-x", Password: "p"}},
		{"empty password", Config{Location: "/srv/repo"}},
		{"newline password", Config{Location: "/srv/repo", Password: "pw\n"}},
		{"relative cache dir", Config{Location: "/srv/repo", Password: "p", CacheDir: "cache"}},
		{"option without value", Config{Location: "/srv/repo", Password: "p", Options: []string{"-o"}}},
	}
	for _, tc := range cases {
		if _, err := New(tc.cfg); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: must be refused schema, got %v", tc.name, err)
		}
	}
	r, err := New(Config{
		Location: "sftp:user@host.example:/srv/repo",
		Password: "p",
		Options:  []string{"sftp.command=ssh -F '/srv/cfg' 'alias' -s sftp"},
	})
	if err != nil {
		t.Fatalf("the sftp-shaped session must construct: %v", err)
	}
	if r.Location() != "sftp:user@host.example:/srv/repo" {
		t.Fatalf("location = %q", r.Location())
	}
}

// TestBackupSourceValidation: the typed backup face refuses non-absolute
// sources before any spawn (schema, never an engine round-trip).
func TestBackupSourceValidation(t *testing.T) {
	r, err := New(Config{Location: "/srv/repo", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{"", "relative/dir", "-flag"} {
		if _, err := r.Backup(t.Context(), src, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("source %q must be refused schema, got %v", src, err)
		}
	}
	// A NUL-bearing source is a pre-spawn argv refusal (422), not a
	// schema refusal and never an execve attempt. argv 腿只在类注册的宿主
	// 上钉 ARGV_REJECTED;restic 缺席的宿主(GitHub runner/最小容器)上
	// 同一输入在类预检即零效应拒绝(EXEC_CLASS_UNREGISTERED)——两个词
	// 形都不 spawn、不落盘,按宿主在场性钉确定词形(naslo-6tbiy)。
	if _, err := r.Backup(t.Context(), "/x\x00y", nil); !errs.Is(err, nulRefusalClass()) {
		t.Errorf("NUL source must be pre-spawn refused (%v), got %v", nulRefusalClass(), err)
	}
	if _, err := r.Backup(t.Context(), "/srv/src", []string{"--keep-daily"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("policy-shaped tag must be schema-refused, got %v", err)
	}
}

// nulRefusalClass 按宿主在场性给出 NUL 源的确定拒绝词形(naslo-6tbiy):
// 类注册 → argv 层 ARGV_REJECTED;restic 缺席 → 类预检 EXEC_CLASS_
// UNREGISTERED。两者皆 pre-spawn 零效应,词形唯一性只在能成立的宿主钉。
func nulRefusalClass() errs.Code {
	if _, ok := executil.Lookup("restic.backup"); ok {
		return executil.CodeArgvRejected
	}
	return executil.CodeClassUnregistered
}

// TestForgetRejectsEmptySelection: removals are driven by an approved
// candidate set, never a policy flag.
func TestForgetRejectsEmptySelection(t *testing.T) {
	r, err := New(Config{Location: "/srv/repo", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Forget(t.Context(), nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty selection must be schema-refused, got %v", err)
	}
	if _, err := r.Forget(t.Context(), []string{"abc"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("prefix id must be schema-refused, got %v", err)
	}
}

// TestTruncatedCaptureRefused:截断的清单/枚举捕获必须 typed 拒绝,绝不
// 解析(2026-10-05 审查裁决:清单是验收锚,严格子集会被 digest 锚定,
// 之后每次同截断重读都"自洽地"通过)。
func TestTruncatedCaptureRefused(t *testing.T) {
	if err := refuseIfTruncated(executil.Result{Truncated: false}, "ls"); err != nil {
		t.Fatalf("untruncated capture must pass, got %v", err)
	}
	for _, face := range []string{"ls", "snapshots"} {
		err := refuseIfTruncated(executil.Result{Truncated: true}, face)
		if !errs.Is(err, CodeHistoryUnknown) {
			t.Fatalf("truncated %s capture = %v, want RESTIC_HISTORY_UNKNOWN", face, err)
		}
	}
}
