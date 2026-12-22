package smart

// commands_test.go — smartctl 命令类与 spawn 通道的钉测(naslo-mbi7)。
//
// 环境 canary(restic argv_test TestEnvWhitelistCarriesPasswordOnly 姿态):
// 测试进程 PATH 前置含假 smartctl 的临时目录,断言观察仍来自注册表钉死
// 的真实二进制。注册发生在包 init()(进程原始 PATH),spawn 通道不查
// PATH——修前 ExecRunner 以 argv[0] 在 spawn 时查 PATH,假二进制顶替
// 生效,本测红。

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// smartctlBin 是解析好的绝对 smartctl 路径("" = 缺席,真实二进制腿跳过)。
var smartctlBin string

func TestMain(m *testing.M) {
	if p, err := exec.LookPath("smartctl"); err == nil {
		smartctlBin = p
		// 与包 init() 幂等共存(Lookup 查重):init 已注册时是无操作。
		RegisterClasses(p)
	}
	os.Exit(m.Run())
}

// shimSmartctlMarker 是假 smartctl 的输出指纹:观察到它 = PATH 顶替生效。
const shimSmartctlMarker = "NASLO-MBI7-SHIM-SMARTCTL"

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

// TestExecRunnerIgnoresPATHShim:PATH 前置假 smartctl 后,--version 仍
// 打到注册表钉死的真实二进制——首行是真实版本横幅,绝无 shim 指纹。
func TestExecRunnerIgnoresPATHShim(t *testing.T) {
	if _, err := exec.LookPath("smartctl"); err != nil {
		t.Skip("smartctl not installed on this host")
	}
	writePATHShim(t, "smartctl", shimSmartctlMarker)
	c, err := New("smartctl", ExecRunner{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	line, err := c.Version(context.Background())
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if strings.Contains(line, shimSmartctlMarker) {
		t.Fatalf("PATH shim supplanted the pinned smartctl: version line %q", line)
	}
	if !strings.HasPrefix(line, "smartctl ") {
		t.Fatalf("version line = %q, want the real smartctl banner", line)
	}
}

// TestClassVocabulary:六条冻结词形逐一注册(smart.go Client 的全部调用
// 面)——Bin 是解析好的绝对路径,EnvKeys 全空(最小显式环境),观察五类
// CancelSafe、触发类非 CancelSafe;白名单只认各词形的冻结前缀 + 合法
// 设备槽,词形外逐字拒绝。
func TestClassVocabulary(t *testing.T) {
	if smartctlBin == "" {
		t.Skip("smartctl not installed on this host")
	}
	cases := []struct {
		class      string
		ok         []string
		refused    [][]string
		cancelSafe bool
	}{
		{ClassVersion, []string{"--version"}, [][]string{{}, {"--version", "x"}, {"-V"}}, true},
		{ClassScan, []string{"--scan"}, [][]string{{}, {"--scan", "x"}}, true},
		{ClassInfo, []string{"-i", "/dev/sda"},
			[][]string{{"-i"}, {"-i", "/dev/sda", "x"}, {"-i", "-dev"}, {"-i", ""}, {"-i", "/dev/sd\na"}}, true},
		{ClassHealth, []string{"--json", "-H", "-A", "/dev/sda"},
			[][]string{
				{"--json", "-H", "-A"},
				{"--json", "-H", "-A", "/dev/sda", "x"},
				{"-H", "--json", "-A", "/dev/sda"},
				{"--json", "-H", "-A", "-dev"},
				{"--json", "-H", "-A", strings.Repeat("d", 257)},
			}, true},
		{ClassSelftestLog, []string{"-l", "selftest", "/dev/sda"},
			[][]string{{"-l", "selftest"}, {"-l", "error", "/dev/sda"}, {"-l", "selftest", "-dev"}}, true},
		{ClassSelftestStart, []string{"-t", "short", "/dev/sda"},
			[][]string{
				{"-t", "short"},
				{"-t", "short", "/dev/sda", "x"},
				{"-t", "rebuild", "/dev/sda"},
				{"-t", "Short", "/dev/sda"},
				{"-t", "", "/dev/sda"},
				{"-t", "short", "-dev"},
				{"-l", "selftest", "/dev/sda"},
			}, false},
	}
	for _, tc := range cases {
		c, ok := executil.Lookup(tc.class)
		if !ok {
			t.Fatalf("class %q is not registered (binary %q present?)", tc.class, smartctlBin)
		}
		if c.Bin != smartctlBin {
			t.Errorf("class %q bin = %q, want the resolved %q", tc.class, c.Bin, smartctlBin)
		}
		if len(c.EnvKeys) != 0 {
			t.Errorf("class %q EnvKeys = %v, want empty (minimal explicit environment)", tc.class, c.EnvKeys)
		}
		if c.CancelSafe != tc.cancelSafe {
			t.Errorf("class %q CancelSafe = %v, want %v", tc.class, c.CancelSafe, tc.cancelSafe)
		}
		if err := c.Args(tc.ok); err != nil {
			t.Errorf("class %q must accept %q: %v", tc.class, tc.ok, err)
		}
		for _, bad := range tc.refused {
			if err := c.Args(bad); err == nil {
				t.Errorf("class %q must refuse %q", tc.class, bad)
			}
		}
	}
}

// TestBuildersSatisfyTheirPolicies:Client 六个方法构造的向量尾逐条通过
// 各自类的白名单(构造/白名单互钉,restic CheckClassShape 姿态)——构造
// 与注册形态漂移时在此先红。
func TestBuildersSatisfyTheirPolicies(t *testing.T) {
	if smartctlBin == "" {
		t.Skip("smartctl not installed on this host")
	}
	f := &fakeRunner{}
	c, err := New(smartctlBin, f)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()
	if _, err := c.Version(ctx); err != nil {
		t.Fatalf("version: %v", err)
	}
	if _, err := c.Scan(ctx); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if _, err := c.Info(ctx, "/dev/sda"); err != nil {
		t.Fatalf("info: %v", err)
	}
	if _, err := c.HealthJSON(ctx, "/dev/sda"); err != nil {
		t.Fatalf("health: %v", err)
	}
	if _, err := c.SelftestResults(ctx, "/dev/sda"); err != nil {
		t.Fatalf("selftest log: %v", err)
	}
	if _, err := c.StartSelftest(ctx, "/dev/sda", SelftestLong); err != nil {
		t.Fatalf("selftest start: %v", err)
	}
	for _, call := range f.calls {
		cls := classFor(call[1:])
		if cls == "" {
			t.Fatalf("client-built vector tail %q routes to no registered class", call)
		}
		pc, ok := executil.Lookup(cls)
		if !ok {
			t.Fatalf("class %q not registered", cls)
		}
		if err := pc.Args(call[1:]); err != nil {
			t.Errorf("client-built vector tail %q fails class %q whitelist: %v", call[1:], cls, err)
		}
	}
}

// TestExecRunnerRefusesNonFrozenVector:词表外的向量 typed 拒绝、零
// spawn(码 -1,绝非退出码伪装)。
func TestExecRunnerRefusesNonFrozenVector(t *testing.T) {
	for _, argv := range [][]string{
		{"/nonexistent/smartctl"},
		{"smartctl"},
		{"smartctl", "--json"},
		{"smartctl", "-t", "short", "/dev/sda", "extra"},
		{"sh", "-c", "echo pwned"},
	} {
		out, code, err := (ExecRunner{}).Run(context.Background(), argv)
		if err == nil {
			t.Errorf("argv %q must be refused, got output %q code %d", argv, out, code)
		}
		if code != -1 {
			t.Errorf("argv %q: refusal code = %d, want -1 (no process, no code)", argv, code)
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			t.Errorf("argv %q: refusal must not masquerade as exit code: %v", argv, err)
		}
		if !errs.Is(err, executil.CodeArgvRejected) {
			t.Errorf("argv %q: refusal want EXEC_ARGV_REJECTED, got %v", argv, err)
		}
	}
}

// TestExecRunnerAbsentBinaryFoldsToErrNotFound:注册缺席(smartctl 不在
// PATH,init 未注册任何类)时 seam 折回 exec.ErrNotFound 词汇——域
// classifyStartError 的能力缺席分支(UNSUPPORTED)照常。仅在无 smartctl
// 的宿主可观察(本仓开发宿主装有 smartctl,常态跳过)。
func TestExecRunnerAbsentBinaryFoldsToErrNotFound(t *testing.T) {
	if smartctlBin != "" {
		t.Skip("smartctl installed on this host: the absence fold is not observable")
	}
	_, code, err := (ExecRunner{}).Run(context.Background(), []string{"smartctl", "--version"})
	if err == nil {
		t.Fatal("absent binary must be an error")
	}
	if code != -1 {
		t.Errorf("code on absence = %d, want -1", code)
	}
	if !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("absence fold must chain exec.ErrNotFound, got %v", err)
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		t.Errorf("absence must not masquerade as exit code: %v", err)
	}
}

// TestRegisterClassesIdempotent:重注册是无操作(init/装配双注册共存契约,
// restic/pkgmgr 同规)。
func TestRegisterClassesIdempotent(t *testing.T) {
	if smartctlBin == "" {
		t.Skip("smartctl not installed on this host")
	}
	RegisterClasses(smartctlBin) // 不得 panic、不得换 bin
	for _, name := range []string{ClassVersion, ClassScan, ClassInfo, ClassHealth, ClassSelftestLog, ClassSelftestStart} {
		c, ok := executil.Lookup(name)
		if !ok || c.Bin != smartctlBin {
			t.Fatalf("after re-registration: class %q = %+v ok=%v, want bin %q", name, c, ok, smartctlBin)
		}
	}
}

// TestRegisterClassesRefusesBinMismatch 钉 naslo-d1a 项9:同类名、不同
// bin 的重复注册必须 panic,不得静默沿用旧 bin。选 panic 不选 typed 拒绝:
// 调用面在 init()/TestMain,错误返回无从上浮(executil.Register 与装配期
// panic 姿势同规)。
func TestRegisterClassesRefusesBinMismatch(t *testing.T) {
	if smartctlBin == "" {
		t.Skip("smartctl not installed on this host")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("RegisterClasses with the same class names and a different bin must panic, not silently keep the old registration")
		}
	}()
	RegisterClasses("/naslo-smartctl-mismatch-probe")
}
