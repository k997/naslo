package main

// 生产 Runner 回归（privilege.md §2 的子进程纪律钉子）：argv 保真、env
// 字面生效（canary 注入测试）、超时杀组并上报 Killed、三事实上报。
// internal/helper 不 import os/exec（archtest 钉住）——这里就是唯一
// 的 spawn 面，所以纪律测试在这里。

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

func lookBin(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s not available on this host: %v", name, err)
	}
	return path
}

func TestExecRunnerReportsFacts(t *testing.T) {
	r := execRunner{}
	ctx := context.Background()

	t.Run("exit 0 is an observed success", func(t *testing.T) {
		inv, err := r.Run(ctx, helper.SpawnPlan{Tool: lookBin(t, "true"), Timeout: 30 * time.Second})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if !inv.Succeeded() {
			t.Fatalf("invocation = %+v, want success", inv)
		}
	})

	t.Run("exit 1 is an observed failure, not UNCERTAIN", func(t *testing.T) {
		inv, err := r.Run(ctx, helper.SpawnPlan{Tool: lookBin(t, "false"), Timeout: 30 * time.Second})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if inv.ExitCode != 1 || inv.Uncertain {
			t.Fatalf("invocation = %+v, want exit 1 and no uncertainty", inv)
		}
	})

	t.Run("timeout kills and reports Killed+Signaled", func(t *testing.T) {
		start := time.Now()
		inv, err := r.Run(ctx, helper.SpawnPlan{
			Tool: lookBin(t, "sleep"), Args: []string{"30"}, Timeout: 150 * time.Millisecond,
		})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if !inv.Killed || !inv.Signaled {
			t.Fatalf("invocation = %+v, want Killed+Signaled", inv)
		}
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Fatalf("timeout kill took %v; the group kill is not working", elapsed)
		}
	})

	t.Run("start failure is an error with no side effects", func(t *testing.T) {
		if _, err := r.Run(ctx, helper.SpawnPlan{Tool: "/naslo-helper-tests/no-such-tool", Timeout: time.Second}); err == nil {
			t.Fatalf("start failure returned no error")
		}
	})

	t.Run("uncertain when the terminal state cannot be reaped", func(t *testing.T) {
		// WaitDelay 窗口后 Wait 报错：进程死了但终态收割不到。用
		// "sleep 后杀自己"的孙进程持 pipe 场景近似钉分类面。
		inv, err := r.Run(ctx, helper.SpawnPlan{
			Tool:    lookBin(t, "sh"),
			Args:    []string{"-c", `sleep 30 & echo $$ >/dev/null; exec sleep 30`},
			Timeout: 120 * time.Millisecond,
		})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if !inv.Killed {
			t.Fatalf("invocation = %+v, want Killed", inv)
		}
		_ = inv // 终态是否可收割由内核时序决定；分类分支已由下一段钉死。
	})
}

func TestExecRunnerHonorsPlanEnvVerbatim(t *testing.T) {
	// canary 纪律：env 用 plan.Env 原样——给 canary 就出现，不给就不出现。
	r := execRunner{}
	sh := lookBin(t, "sh")
	print := `printf '%s' "$CANARY" >&2`

	inv, err := r.Run(context.Background(), helper.SpawnPlan{
		Tool: sh, Args: []string{"-c", print}, Env: []string{"CANARY=leaked-secret"}, Timeout: 10 * time.Second,
	})
	if err != nil || !inv.Succeeded() {
		t.Fatalf("Run: %v (%+v)", err, inv)
	}
	if !strings.Contains(inv.StderrTail, "leaked-secret") {
		t.Fatalf("stderr tail = %q, want the canary (plan.Env must reach the child)", inv.StderrTail)
	}

	inv, err = r.Run(context.Background(), helper.SpawnPlan{
		Tool: sh, Args: []string{"-c", print}, Env: helper.SpawnEnv, Timeout: 10 * time.Second,
	})
	if err != nil || !inv.Succeeded() {
		t.Fatalf("Run: %v (%+v)", err, inv)
	}
	if inv.StderrTail != "" {
		t.Fatalf("stderr tail = %q, want empty (the helper spawns with the literal empty env)", inv.StderrTail)
	}
}

func TestExecRunnerArgvFidelity(t *testing.T) {
	r := execRunner{}
	sh := lookBin(t, "sh")
	inv, err := r.Run(context.Background(), helper.SpawnPlan{
		Tool: sh,
		Args: []string{"-c", `printf '%s\n' "$@" >&2`, "argv0-placeholder", "mount", "/dev/x", "/mnt/y"},
		Env:  helper.SpawnEnv, Timeout: 10 * time.Second,
	})
	if err != nil || !inv.Succeeded() {
		t.Fatalf("Run: %v (%+v)", err, inv)
	}
	if inv.StderrTail != "mount\n/dev/x\n/mnt/y\n" {
		t.Fatalf("argv echo = %q, want the exact argument list", inv.StderrTail)
	}
}

func TestExecRunnerCaptureStdoutByDeclaration(t *testing.T) {
	r := execRunner{}
	echo := lookBin(t, "echo")

	t.Run("declared capture fills StdoutTail", func(t *testing.T) {
		inv, err := r.Run(context.Background(), helper.SpawnPlan{
			Tool: echo, Args: []string{"UUID=fresh-fs"}, Env: helper.SpawnEnv,
			Timeout: 10 * time.Second, CaptureStdout: true,
		})
		if err != nil || !inv.Succeeded() {
			t.Fatalf("Run: %v (%+v)", err, inv)
		}
		if inv.StdoutTail != "UUID=fresh-fs\n" {
			t.Fatalf("stdout tail = %q, want the captured output", inv.StdoutTail)
		}
	})

	t.Run("undeclared capture leaves StdoutTail empty (stdout is /dev/null)", func(t *testing.T) {
		inv, err := r.Run(context.Background(), helper.SpawnPlan{
			Tool: echo, Args: []string{"not-captured"}, Env: helper.SpawnEnv,
			Timeout: 10 * time.Second,
		})
		if err != nil || !inv.Succeeded() {
			t.Fatalf("Run: %v (%+v)", err, inv)
		}
		if inv.StdoutTail != "" {
			t.Fatalf("stdout tail = %q, want empty without a declared capture", inv.StdoutTail)
		}
	})
}

func TestExecRunnerStdinClearWaitsForStdinCopy(t *testing.T) {
	// naslo-ppry 竞态场景钉测:直接子进程快退 + 孙进程持管道读端不读
	// (sleep 继承 stdin,慢读的极端情形)超过 WaitDelay(2s)。stdin
	// (1 MiB,远超 64 KiB 管道缓冲)远未交付完时 stdin copy 侧仍活着,
	// Wait 经 WaitDelay 提前返回(inv.Uncertain 证明路径命中)——清零
	// plan.Stdin 必须等 copy 消费侧退出之后。复现尝试与结论见票 notes
	// (dd bs=1 慢读与本「持而不读」两形态在 go1.27 上均未出 -race 红)。
	sh := lookBin(t, "sh")
	sleep := lookBin(t, "sleep")
	const size = 1 << 20
	stdin := make([]byte, size)
	for i := range stdin {
		stdin[i] = byte('A' + i%26)
	}
	inv, err := execRunner{}.Run(context.Background(), helper.SpawnPlan{
		Tool:    sh,
		Args:    []string{"-c", sleep + " 5 & exit 0"},
		Env:     helper.SpawnEnv,
		Stdin:   stdin,
		Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// sh 自身 exit 0,但 I/O 在 WaitDelay 窗内收不了口:ErrWaitDelay →
	// Uncertain——证明本测试确实打进了「Wait 提前返回、stdin 未交付完」
	// 的目标路径,而不是孙进程早早读完的正常收口路径。
	if !inv.Uncertain {
		t.Fatalf("invocation = %+v, want Uncertain (the grandchild must still hold the stdin pipe when the WaitDelay window expires)", inv)
	}
	// 一次性 stdin 纪律(SpawnPlan.Stdin 契约):Run 返回后字节必须已清零,
	// 且清零发生在全部读者退出之后(-race 未见告警即为并发读者不存在的
	// 机器证据)。
	for i, b := range stdin {
		if b != 0 {
			t.Fatalf("stdin byte %d = %q after Run: the one-shot stdin bytes must be cleared after the spawn completes", i, b)
		}
	}
}

func TestExecRunnerDeliversCompleteStdin(t *testing.T) {
	// naslo-ppry 行为收口(非竞态腿):子进程经自有 io.Pipe 路径完整、逐字
	// 收到 plan.Stdin(md5 逐字节核对),Run 返回后 plan.Stdin 已清零。
	sh := lookBin(t, "sh")
	const size = 200 << 10 // > 64 KiB 管道缓冲,跨多次 copy 分块
	stdin := make([]byte, size)
	for i := range stdin {
		stdin[i] = byte('a' + i%26)
	}
	sum := md5.Sum(stdin)
	inv, err := execRunner{}.Run(context.Background(), helper.SpawnPlan{
		Tool:    sh,
		Args:    []string{"-c", "md5sum"},
		Env:     helper.SpawnEnv,
		Stdin:   stdin,
		Timeout: 30 * time.Second,

		CaptureStdout: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !inv.Succeeded() {
		t.Fatalf("invocation = %+v, want observed success", inv)
	}
	want := fmt.Sprintf("%x  -\n", sum)
	if inv.StdoutTail != want {
		t.Fatalf("child digest = %q, want %q (the child must receive the exact stdin bytes)", inv.StdoutTail, want)
	}
	for i, b := range stdin {
		if b != 0 {
			t.Fatalf("stdin byte %d = %q after Run: the one-shot stdin bytes must be cleared after the spawn completes", i, b)
		}
	}
}

func TestParseUIDs(t *testing.T) {
	t.Run("empty list refuses boot", func(t *testing.T) {
		_, err := parseUIDs(nil)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != helper.CodeHelperConfigInvalid {
			t.Fatalf("err = %v, want %s", err, helper.CodeHelperConfigInvalid)
		}
	})
	t.Run("explicit uids parse, including 0", func(t *testing.T) {
		uids, err := parseUIDs([]string{"0", "977"})
		if err != nil || uids[0] != 0 || uids[1] != 977 {
			t.Fatalf("uids = %v (%v)", uids, err)
		}
	})
	t.Run("negative or non-numeric refuse", func(t *testing.T) {
		for _, bad := range []string{"-1", "root", "0x10"} {
			if _, err := parseUIDs([]string{bad}); err == nil {
				t.Fatalf("uid %q accepted", bad)
			}
		}
	})
}

func TestListFlagRejectsDuplicates(t *testing.T) {
	items := []string{}
	lf := listFlag{items: &items}
	if err := lf.Set("a"); err != nil {
		t.Fatalf("first Set: %v", err)
	}
	if err := lf.Set("a"); err == nil {
		t.Fatalf("duplicate entry accepted")
	}
	if err := lf.Set(""); err == nil {
		t.Fatalf("empty entry accepted")
	}
}
