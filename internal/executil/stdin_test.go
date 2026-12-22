package executil

// stdin 写面测试族(naslo-f7k.3;docs/lessons/identity-security.md §3 秘密
// 卫生手法:stdin 逐字节断言 + argv/env 负断言 + 清零断言)。全部真子进程
// 实弹(与本包 TestMain 的实弹姿势一致),固定装置注册在 main_test.go。

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

// stdinPayload builds a deterministic secret with no \n bytes (the payload
// shape smb.passwd.set consumers use; \n is the line framing).
func stdinPayload(t *testing.T, n int) []byte {
	t.Helper()
	p := make([]byte, n)
	for i := range p {
		p[i] = byte('a' + i%26)
	}
	return p
}

func allZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

// TestRunWithStdinDeliversExactBytes: the payload reaches the child byte for
// byte through the pipe — and through NOTHING else. The pristine copy is the
// oracle: the caller's slice is zeroed by the one-shot contract before the
// assertions run.
func TestRunWithStdinDeliversExactBytes(t *testing.T) {
	secret := stdinPayload(t, 200)
	pristine := bytes.Clone(secret)
	res, err := RunWithStdin(t.Context(), "test.stdin-cat", shScript("cat"), nil, secret)
	if err != nil {
		t.Fatalf("RunWithStdin: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", res.ExitCode, res.Stderr)
	}
	if !bytes.Equal(res.Stdout, pristine) {
		t.Fatalf("stdin delivery is not byte-exact: got %q", res.Stdout)
	}
	if !res.StdinComplete {
		t.Fatal("a fully delivered payload must report StdinComplete=true")
	}
	if !allZero(secret) {
		t.Fatal("the caller's slice must be zeroed after the run")
	}
}

// TestRunWithStdinZeroesSecretOnEveryPath: the one-shot contract — the
// caller's slice is zeroed in place after success AND after a typed refusal.
func TestRunWithStdinZeroesSecretOnEveryPath(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		secret := stdinPayload(t, 64)
		if _, err := RunWithStdin(t.Context(), "test.stdin-cat", shScript("cat"), nil, secret); err != nil {
			t.Fatalf("RunWithStdin: %v", err)
		}
		if !allZero(secret) {
			t.Fatal("the secret buffer must be zeroed in place after the run")
		}
	})
	t.Run("oversize-refusal", func(t *testing.T) {
		secret := stdinPayload(t, 9) // over test.stdin-sentinel's 8-byte budget
		_, err := RunWithStdin(t.Context(), "test.stdin-sentinel", []string{"-f", filepath.Join(t.TempDir(), "sentinel")}, nil, secret)
		if !errs.Is(err, CodeArgvRejected) {
			t.Fatalf("oversize payload: err = %v, want EXEC_ARGV_REJECTED", err)
		}
		if !allZero(secret) {
			t.Fatal("the secret buffer must be zeroed even on a pre-spawn refusal")
		}
	})
}

// TestRunWithStdinNeverInArgvOrEnv: the child prints its full argv and its
// whole environment; the secret must appear NOWHERE (argv 负断言,
// identity-security.md §3).
func TestRunWithStdinNeverInArgvOrEnv(t *testing.T) {
	secret := stdinPayload(t, 100)
	pristine := bytes.Clone(secret)
	res, err := RunWithStdin(t.Context(), "test.stdin-argv-env", shScript(`printf 'ARGS:'; printf ' [%s]' "$@"; printf '\nENV:\n'; env | sort`), nil, secret)
	if err != nil {
		t.Fatalf("RunWithStdin: %v", err)
	}
	if bytes.Contains(res.Stdout, pristine) || bytes.Contains(res.Stderr, pristine) {
		t.Fatal("the secret leaked into the child's argv/env face")
	}
	// $@ 为空:脚本本身不是位置参数;子进程看到的 argv 只有钉死的 -c 形态。
	if !bytes.HasPrefix(res.Stdout, []byte("ARGS: []\n")) {
		t.Fatalf("the child must see exactly the pinned argv, got %q", res.Stdout)
	}
}

// TestRunWithStdinOversizeRefusedPreSpawn: a payload over the class budget is
// refused before the child exists — the sentinel file proves zero side
// effects, and the refusal is typed.
func TestRunWithStdinOversizeRefusedPreSpawn(t *testing.T) {
	sentinel := filepath.Join(t.TempDir(), "sentinel")
	secret := stdinPayload(t, 9)
	res, err := RunWithStdin(t.Context(), "test.stdin-sentinel", []string{"-f", sentinel}, nil, secret)
	if !errs.Is(err, CodeArgvRejected) {
		t.Fatalf("err = %v, want EXEC_ARGV_REJECTED", err)
	}
	if res.ExitCode != 0 || len(res.Stdout) != 0 {
		t.Fatalf("a pre-spawn refusal must not carry an outcome: %+v", res)
	}
	if _, serr := os.Stat(sentinel); !errors.Is(serr, os.ErrNotExist) {
		t.Fatal("the child must never have run: the sentinel file exists")
	}
}

// TestRunWithStdinRefusedOnClassWithoutStdin: StdinMax=0 seals the channel —
// the same shape-sealing family as the argv whitelist.
func TestRunWithStdinRefusedOnClassWithoutStdin(t *testing.T) {
	secret := stdinPayload(t, 4)
	if _, err := RunWithStdin(t.Context(), "test.stdin-nostdin", shScript("exit 0"), nil, secret); !errs.Is(err, CodeArgvRejected) {
		t.Fatalf("err = %v, want EXEC_ARGV_REJECTED (the class shape refuses stdin)", err)
	}
	if !allZero(secret) {
		t.Fatal("the refused payload must still be zeroed")
	}
}

// TestDeliverStdinFoldsDeliveryFact pins the delivery fact deterministically
// at the unit level: a live reader accepts the whole payload (true); a closed
// read end — the child exited or closed stdin before delivery — fails the
// write (false). The error never names the payload bytes.
func TestDeliverStdinFoldsDeliveryFact(t *testing.T) {
	t.Run("live-reader", func(t *testing.T) {
		pr, pw, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer pr.Close()
		payload := stdinPayload(t, 128)
		if !deliverStdin(pw, payload) {
			t.Fatal("a live reader must accept the whole payload: StdinComplete=true")
		}
		// 逐字节:落进管道的就是载荷本身。
		got := make([]byte, len(payload))
		if _, err := io.ReadFull(pr, got); err != nil {
			t.Fatalf("read back: %v", err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatal("the delivered bytes are not the payload")
		}
	})
	t.Run("closed-reader", func(t *testing.T) {
		pr, pw, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		payload := stdinPayload(t, 32)
		if err := pr.Close(); err != nil {
			t.Fatal(err)
		}
		if deliverStdin(pw, payload) {
			t.Fatal("a closed read end must fail the write: StdinComplete=false")
		}
	})
}

// TestStdinWriteFailureNeverMasksTheObservedExit pins the classification
// ruling end to end (execClass's comment block): the child closes stdin and
// exits 0 on its own — whatever the write/close race resolves to, the run's
// outcome stays the OBSERVED exit (exit 0, nil error): a stdin write failure
// is never a start failure (the child existed) and never a masked kill; the
// delivery fact rides StdinComplete only. The secret is zeroed either way.
func TestStdinWriteFailureNeverMasksTheObservedExit(t *testing.T) {
	secret := stdinPayload(t, 32)
	res, err := RunWithStdin(t.Context(), "test.stdin-close-early", shScript("exec 0<&-; sleep 1; exit 0"), nil, secret)
	if err != nil {
		t.Fatalf("a stdin write failure must not mask the observed exit: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, want 0 (the child's own exit is the outcome)", res.ExitCode)
	}
	if !allZero(secret) {
		t.Fatal("the secret must be zeroed regardless of the delivery outcome")
	}
	// 竞态双臂都合法:子进程启动(毫秒级)慢于我们的写(微秒级)时交付成功
	// (StdinComplete=true,字节被丢弃);写失败臂(false)由
	// TestDeliverStdinFoldsDeliveryFact 在单元层确定性钉死。
}
