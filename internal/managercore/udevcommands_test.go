package managercore

// udevcommands_test.go — udevadm settle 注册类与 spawn 通道的钉测(naslo-tke3)。
//
// 环境 canary(hw/commands_test.go TestExecRunnerIgnoresPATHShim 姿态):
// 测试进程 PATH 前置含假 udevadm 的临时目录,断言 settle 仍打到注册表
// 钉死的真实二进制。修前 settleUdev 以 argv[0] 裸名在 spawn 时查 PATH,
// 假二进制顶替生效,本测红。

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/executil"
)

// TestSettleUdevIgnoresPATHShim:PATH 前置假 udevadm(落盘旁证文件后
// exit 0——「成功 settle」形状)后,settle 不得打到替身:旁证文件缺席
// = spawn 通道不查 PATH。宿主有 udevadm 时,钉死的真实二进制对空队列
// settle 毫秒级 exit 0,错误通道也必须干净。
func TestSettleUdevIgnoresPATHShim(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "shim-ran")
	shim := filepath.Join(dir, "udevadm")
	script := "#!/bin/sh\ntouch " + marker + "\nexit 0\n"
	if err := os.WriteFile(shim, []byte(script), 0o755); err != nil {
		t.Fatalf("write shim: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	err := settleUdev(context.Background())
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatalf("PATH shim supplanted the spawn channel: the shim ran (marker %s exists); settleUdev must resolve the binary from the executil registry, not PATH", marker)
	}
	// 「真工具在场」的判据是注册表,不是 exec.LookPath(naslo-6tbiy:本测
	// 的 PATH 已被假 shim 前置,LookPath 找到的恰是替身自己——CI 最小容器
	// 上据此误判「真 udevadm 已安装」,前提塌掉)。注册表是 init 期从进程
	// 原始 PATH 钉定的,不受本测 PATH 改写影响:类在场 = 钉定真二进制在
	// 跑,空队列 settle 毫秒级,错误通道必须干净;类缺席 = 能力诚实缺席,
	// 错误必须携带缺席词形——shim 顶替不了注册表,也顶替不出假成功。
	if _, registered := executil.Lookup(ClassUdevSettle); registered {
		if err != nil {
			t.Fatalf("the pinned real udevadm is registered and an empty queue settles in milliseconds; settleUdev with a shimmed PATH = %v, want nil (the pinned binary ran)", err)
		}
	} else if !strings.Contains(err.Error(), string(executil.CodeClassUnregistered)) {
		t.Fatalf("no real udevadm resolves on the process PATH (class unregistered): settleUdev = %v, want the typed %s absence word folded into the error (honest absence, never a PATH fallback)", err, executil.CodeClassUnregistered)
	}
}

// TestUdevClassPinsFrozenVector:注册类把 settle 钉成白名单——Bin 是解析好
// 的绝对路径,ExactArgs 只认 settle(去 bin 头),EnvKeys 空(最小显式环境,
// settle 无需任何环境键),纯只读 CancelSafe,类预算 15s。
func TestUdevClassPinsFrozenVector(t *testing.T) {
	bin, err := exec.LookPath("udevadm")
	if err != nil {
		t.Skip("udevadm not installed on this host")
	}
	c, ok := executil.Lookup(ClassUdevSettle)
	if !ok {
		t.Fatalf("class %q is not registered (binary %q present?)", ClassUdevSettle, bin)
	}
	if c.Bin != bin {
		t.Errorf("class bin = %q, want the resolved %q", c.Bin, bin)
	}
	if len(c.EnvKeys) != 0 {
		t.Errorf("class EnvKeys = %v, want empty (minimal explicit environment)", c.EnvKeys)
	}
	if !c.CancelSafe {
		t.Error("udevadm settle is a read-only queue drain: CancelSafe must be true")
	}
	if c.Timeout != 15*time.Second {
		t.Errorf("class Timeout = %s, want 15s (the registered wall-clock floor)", c.Timeout)
	}
	if err := c.Args(udevSettleArgs); err != nil {
		t.Errorf("frozen vector args %q must pass the class whitelist: %v", udevSettleArgs, err)
	}
	for _, bad := range [][]string{
		{},
		{"settle", "--timeout=5"},
		{"trigger"},
		{"control", "--reload"},
		{"setle"},
	} {
		if err := c.Args(bad); err == nil {
			t.Errorf("argv %q must be refused by the class whitelist", bad)
		}
	}
}

// TestRegisterUdevadmClassesIdempotent:重注册是无操作(init/装配双注册共存
// 契约,hw/smart 同规)。
func TestRegisterUdevadmClassesIdempotent(t *testing.T) {
	bin, err := exec.LookPath("udevadm")
	if err != nil {
		t.Skip("udevadm not installed on this host")
	}
	RegisterUdevadmClasses(bin) // 不得 panic、不得换 bin
	c, ok := executil.Lookup(ClassUdevSettle)
	if !ok || c.Bin != bin {
		t.Fatalf("after re-registration: class = %+v ok=%v, want bin %q", c, ok, bin)
	}
}

// TestRegisterUdevadmClassesRefusesBinMismatch 钉 naslo-d1a 项9:同类名、
// 不同 bin 的重复注册必须 panic,不得静默沿用旧 bin。选 panic 不选 typed
// 拒绝:调用面在 init()/装配期,错误返回无从上浮(executil.Register 与
// 装配期 panic 姿势同规)。
func TestRegisterUdevadmClassesRefusesBinMismatch(t *testing.T) {
	if _, err := exec.LookPath("udevadm"); err != nil {
		t.Skip("udevadm not installed on this host")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("RegisterUdevadmClasses with the same class name and a different bin must panic, not silently keep the old registration")
		}
	}()
	RegisterUdevadmClasses("/naslo-udevadm-mismatch-probe")
}
