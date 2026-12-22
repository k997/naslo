package contentcore

// restic_timeouts_wiring_test.go — naslo-w3ed2 装配级钉测(2026-11-18 代
// 裁决:装配旋钮路线,默认维持 1h 不放大)。
//
// 钉住四件事:
//  1. 未配置预算时 Build 走裁决默认(三个批量类各 1h;注册表读回即证据);
//  2. 显式预算经 BackupWiring.Timeouts 透传到 executil 注册表(非默认值
//     真生效,且只拨这三个批量类);
//  3. 非法预算在 Build 阶段 typed 拒绝,注册表零改动(装配不静默纠正);
//  4. 不能因注入而放宽 argv/环境/cancel-safety 等类形状。
//
// 注册表是进程级编译期表面(executil),本文件在测试内显式恢复默认预算,
// 避免污染同进程的其他装配测试。

import (
	"os/exec"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/restic"
)

// restoreResticBulkTimeouts 在测试出口把三个批量类的预算恢复成裁决默认
// (注册表是进程级事实;后到装配测试不该继承本文件的注入值)。
func restoreResticBulkTimeouts(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		for name, want := range map[string]time.Duration{
			restic.ClassBackup:  time.Hour,
			restic.ClassRestore: time.Hour,
			restic.ClassDump:    time.Hour,
		} {
			if err := executil.OverrideClassTimeout(name, want); err != nil {
				t.Fatalf("restore %s timeout: %v", name, err)
			}
		}
	})
}

// TestBuildAppliesDefaultBulkTimeouts:未配置预算 = 1h 默认(不放大)。
func TestBuildAppliesDefaultBulkTimeouts(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic binary not available (class registration is PATH-gated)")
	}
	restoreResticBulkTimeouts(t)
	asm, err := buildForTest(t, AssemblyConfig{DataDir: t.TempDir(), Version: "test-core"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	for _, name := range []string{restic.ClassBackup, restic.ClassRestore, restic.ClassDump} {
		c, ok := executil.Lookup(name)
		if !ok {
			t.Fatalf("class %s is not registered", name)
		}
		if c.Timeout != time.Hour {
			t.Fatalf("%s timeout = %s, want the default 1h", name, c.Timeout)
		}
	}
}

// TestBuildAppliesConfiguredBulkTimeout:显式装配预算生效,且只拨三个
// 批量类——prune/check 等类保持各自既有预算。
func TestBuildAppliesConfiguredBulkTimeout(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic binary not available (class registration is PATH-gated)")
	}
	restoreResticBulkTimeouts(t)
	want := restic.ClassTimeouts{Backup: 3 * time.Hour, Restore: 2 * time.Hour, Dump: 90 * time.Minute}
	asm, err := buildForTest(t, AssemblyConfig{
		DataDir: t.TempDir(), Version: "test-core",
		Backup: &BackupWiring{
			Repo:     restic.Config{Location: "/naslo-nonexistent-bulk-timeout-repo", Password: "pw"},
			Timeouts: want,
		},
	})
	if err != nil {
		// 仓库路径不存在会让会话资格腿失败(version probe 以外的 lock 可能
		// 仍通过);本钉只关心注册表事实,资格腿失败不改变已落的类预算。
		t.Logf("Build reported %v; the class registration write is the fact under test", err)
	} else {
		t.Cleanup(func() { _ = asm.Close() })
	}
	for name, timeout := range map[string]time.Duration{
		restic.ClassBackup: want.Backup, restic.ClassRestore: want.Restore, restic.ClassDump: want.Dump,
	} {
		c, ok := executil.Lookup(name)
		if !ok {
			t.Fatalf("class %s is not registered", name)
		}
		if c.Timeout != timeout {
			t.Fatalf("%s timeout = %s, want the configured %s", name, c.Timeout, timeout)
		}
	}
	if c, _ := executil.Lookup(restic.ClassPrune); c.Timeout != 4*time.Hour {
		t.Fatalf("prune timeout = %s, want the unchanged 4h (the knob is scoped)", c.Timeout)
	}
	if c, _ := executil.Lookup(restic.ClassCheck); c.Timeout != 30*time.Minute {
		t.Fatalf("check timeout = %s, want the unchanged 30m (the knob is scoped)", c.Timeout)
	}
}

// TestBuildRefusesInvalidBulkTimeout:非法预算在 Build 阶段 typed 拒绝
// (装配断言 >0 且不过分小),注册表保持既有值——拒绝不是半应用。
func TestBuildRefusesInvalidBulkTimeout(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic binary not available (class registration is PATH-gated)")
	}
	restoreResticBulkTimeouts(t)
	before, _ := executil.Lookup(restic.ClassBackup)
	_, err := buildForTest(t, AssemblyConfig{
		DataDir: t.TempDir(), Version: "test-core",
		Backup: &BackupWiring{
			Repo:     restic.Config{Location: "/naslo-nonexistent-bulk-timeout-repo", Password: "pw"},
			Timeouts: restic.ClassTimeouts{Backup: time.Second, Restore: time.Hour, Dump: time.Hour},
		},
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("below-floor bulk timeout = %v, want typed SCHEMA_INVALID", err)
	}
	after, _ := executil.Lookup(restic.ClassBackup)
	if after.Timeout != before.Timeout {
		t.Fatalf("refused Build changed the registry: %s -> %s", before.Timeout, after.Timeout)
	}
}

// TestBulkTimeoutKnobDoesNotTouchClassShapes:旋钮只拨时间,不拨语义——
// 注入预算后 argv 白名单、环境白名单与 cancel-safety 逐字保持。
func TestBulkTimeoutKnobDoesNotTouchClassShapes(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic binary not available (class registration is PATH-gated)")
	}
	restoreResticBulkTimeouts(t)
	base := map[string]executil.Class{}
	for _, name := range []string{restic.ClassBackup, restic.ClassRestore, restic.ClassDump} {
		c, _ := executil.Lookup(name)
		base[name] = c
	}
	bin, err := exec.LookPath("restic")
	if err != nil {
		t.Skipf("restic binary not available: %v", err)
	}
	if err := restic.RegisterClassesWithTimeouts(bin, restic.ClassTimeouts{
		Backup: 5 * time.Hour, Restore: 5 * time.Hour, Dump: 5 * time.Hour,
	}); err != nil {
		t.Fatalf("inject timeouts: %v", err)
	}
	for name, want := range base {
		got, _ := executil.Lookup(name)
		if got.Timeout == want.Timeout {
			t.Fatalf("%s timeout did not change; the fixture is degenerate", name)
		}
		if got.Bin != want.Bin || got.CancelSafe != want.CancelSafe ||
			len(got.EnvKeys) != len(want.EnvKeys) || got.StdoutLimit != want.StdoutLimit {
			t.Fatalf("%s non-time shape drifted: %+v vs %+v", name, got, want)
		}
		// 白名单未变的正向证据:backup 的 canonical argv 仍被接受。
		if name == restic.ClassBackup {
			if err := got.Args(restic.BackupArgs("/r", "", []string{"naslo:point:u1"}, "/s")); err != nil {
				t.Fatalf("backup canonical argv rejected after the timeout override: %v", err)
			}
		}
	}
}
