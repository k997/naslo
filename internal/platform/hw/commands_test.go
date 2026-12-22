package hw

// commands_test.go — hw.lsblk 注册类与 spawn 通道的钉测(naslo-mbi7)。
//
// 环境 canary(restic argv_test TestEnvWhitelistCarriesPasswordOnly 姿态):
// 测试进程 PATH 前置含假 lsblk 的临时目录,断言观察仍来自注册表钉死的
// 真实二进制。注册发生在包 init()(进程原始 PATH),spawn 通道不查
// PATH——修前 ExecRunner 以 argv[0] 裸名在 spawn 时查 PATH,假二进制
// 顶替生效,本测红。

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/executil"
)

// lsblkBin 是解析好的绝对 lsblk 路径("" = 缺席,真实二进制腿跳过)。
var lsblkBin string

func TestMain(m *testing.M) {
	if p, err := exec.LookPath("lsblk"); err == nil {
		lsblkBin = p
		// 与包 init() 幂等共存(Lookup 查重):init 已注册时是无操作。
		RegisterClasses(p)
	}
	os.Exit(m.Run())
}

// shimLSBLKMarker 是假 lsblk 的输出指纹:观察到它 = PATH 顶替生效。
const shimLSBLKMarker = "NASLO-MBI7-SHIM-LSBLK"

// writePATHShim 在临时目录写一个假二进制并把它前置到测试进程 PATH。
func writePATHShim(t *testing.T, name, marker string) {
	t.Helper()
	dir := t.TempDir()
	shim := filepath.Join(dir, name)
	script := "#!/bin/sh\necho " + marker + "\n"
	if err := os.WriteFile(shim, []byte(script), 0o755); err != nil {
		t.Fatalf("write shim: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestExecRunnerIgnoresPATHShim:PATH 前置假 lsblk 后,冻结向量仍打到
// 注册表钉死的真实二进制——输出是真实 lsblk JSON,绝无 shim 指纹。
func TestExecRunnerIgnoresPATHShim(t *testing.T) {
	if _, err := exec.LookPath("lsblk"); err != nil {
		t.Skip("lsblk not installed on this host")
	}
	writePATHShim(t, "lsblk", shimLSBLKMarker)
	out, err := (ExecRunner{}).Run(context.Background(), frozenLSBLK)
	if err != nil {
		t.Fatalf("run frozen vector: %v", err)
	}
	if strings.Contains(string(out), shimLSBLKMarker) {
		t.Fatalf("PATH shim supplanted the pinned lsblk: output %q", string(out))
	}
	var doc struct {
		Devices []json.RawMessage `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("output is not real lsblk JSON: %v; output %q", err, string(out))
	}
}

// TestExecRunnerRefusesNonFrozenVector:seam 只认冻结 lsblk 向量这一条
// 词形,白名单外 typed 拒绝、零 spawn(词形错误在子进程存在前被拒)。
func TestExecRunnerRefusesNonFrozenVector(t *testing.T) {
	for _, argv := range [][]string{
		{"lsblk"},
		{"lsblk", "--json"},
		{"lsblk", "--json", "--bytes"},
		{"lsblk", "--json", "--bytes", "--output", "NAME"},
		{"lsblk", "--bytes", "--json", "--output", "NAME,UUID,FSTYPE,TYPE,LABEL,RO,SIZE,MAJ:MIN,WWN,SERIAL"},
		{"sh", "-c", "echo pwned"},
		{},
	} {
		out, err := (ExecRunner{}).Run(context.Background(), argv)
		if err == nil {
			t.Errorf("argv %q must be refused, got output %q", argv, out)
		}
		if out != nil {
			t.Errorf("argv %q: refused runs carry no output, got %q", argv, out)
		}
	}
}

// TestClassPinsFrozenVector:注册类把冻结向量钉成白名单——Bin 是解析好的
// 绝对路径,ExactArgs 只认冻结参数形态(去 argv[0] 头),EnvKeys 空
// (最小显式环境,lsblk 无需任何环境键),纯只读 CancelSafe。
func TestClassPinsFrozenVector(t *testing.T) {
	if lsblkBin == "" {
		t.Skip("lsblk not installed on this host")
	}
	c, ok := executil.Lookup(ClassLSBLK)
	if !ok {
		t.Fatalf("class %q is not registered (binary %q present?)", ClassLSBLK, lsblkBin)
	}
	if c.Bin != lsblkBin {
		t.Errorf("class bin = %q, want the resolved %q", c.Bin, lsblkBin)
	}
	if len(c.EnvKeys) != 0 {
		t.Errorf("class EnvKeys = %v, want empty (minimal explicit environment)", c.EnvKeys)
	}
	if !c.CancelSafe {
		t.Error("lsblk is a read-only topology listing: CancelSafe must be true")
	}
	if err := c.Args(frozenLSBLK[1:]); err != nil {
		t.Errorf("frozen vector args %q must pass the class whitelist: %v", frozenLSBLK[1:], err)
	}
	for _, bad := range [][]string{
		{},
		frozenLSBLK[1:2],
		{"--json", "--bytes", "--output", "NAME"},
		append(append([]string(nil), frozenLSBLK[1:]...), "--paths"),
		{"--bytes", "--json", "--output", "NAME,UUID,FSTYPE,TYPE,LABEL,RO,SIZE,MAJ:MIN,WWN,SERIAL"},
	} {
		if err := c.Args(bad); err == nil {
			t.Errorf("argv %q must be refused by the class whitelist", bad)
		}
	}
}

// TestRegisterClassesIdempotent:重注册是无操作(init/装配双注册共存契约,
// restic/pkgmgr 同规)。
func TestRegisterClassesIdempotent(t *testing.T) {
	if lsblkBin == "" {
		t.Skip("lsblk not installed on this host")
	}
	RegisterClasses(lsblkBin) // 不得 panic、不得换 bin
	c, ok := executil.Lookup(ClassLSBLK)
	if !ok || c.Bin != lsblkBin {
		t.Fatalf("after re-registration: class = %+v ok=%v, want bin %q", c, ok, lsblkBin)
	}
}

// TestRegisterClassesRefusesBinMismatch 钉 naslo-d1a 项9:同类名、不同
// bin 的重复注册必须 panic,不得静默沿用旧 bin。选 panic 不选 typed 拒绝:
// 调用面在 init()/TestMain,错误返回无从上浮(executil.Register 与装配期
// panic 姿势同规)。
func TestRegisterClassesRefusesBinMismatch(t *testing.T) {
	if lsblkBin == "" {
		t.Skip("lsblk not installed on this host")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("RegisterClasses with the same class name and a different bin must panic, not silently keep the old registration")
		}
	}()
	RegisterClasses("/naslo-lsblk-mismatch-probe")
}
