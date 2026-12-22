package smart

// 测试纪律(§10 + 纪律 9):真实二进制(/usr/sbin/smartctl 7.5)只跑
// 非特权可观察形状(--version/--scan/-i 缺设备=退出 1/-i 无权限=退出 2,
// 全部本机逐字实测);触发/读回命令向量与退出码分类用 fake runner 钉
// 冻结 argv;真实盘读回解析吃本包 testdata/ 实捕字节(realdata_test.go,
// naslo-13e0:QEMU 盘实得面 + 词形门)。无二进制时真实测试 t.Skip,
// 单测保持封闭。

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// fakeRunner 记录逐次调用的 argv 并回放预置输出/退出码。
type fakeRunner struct {
	calls  [][]string
	output []byte
	code   int
	runErr error
}

func (f *fakeRunner) Run(_ context.Context, argv []string) ([]byte, int, error) {
	f.calls = append(f.calls, argv)
	if f.runErr != nil {
		return f.output, -1, f.runErr
	}
	return f.output, f.code, nil
}

func TestNewFailClosed(t *testing.T) {
	if _, err := New("", &fakeRunner{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("empty bin: want SCHEMA_INVALID, got %v", err)
	}
	if _, err := New("smartctl", nil); !errs.Is(err, errs.CodeInternal) {
		t.Errorf("nil runner: want INTERNAL, got %v", err)
	}
}

// TestFrozenVectors 钉四组冻结参数向量(命令面即产品边界:新增参数
// 必须过真实二进制证据,改向量会先在这里红)。
func TestFrozenVectors(t *testing.T) {
	f := &fakeRunner{code: 0, output: []byte("/dev/sda -d scsi # /dev/sda, SCSI device\n")}
	c, err := New("/usr/sbin/smartctl", f)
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
	if _, err := c.StartSelftest(ctx, "/dev/sda", SelftestShort); err != nil {
		t.Fatalf("start short: %v", err)
	}
	if _, err := c.StartSelftest(ctx, "/dev/sdb", SelftestLong); err != nil {
		t.Fatalf("start long: %v", err)
	}
	if _, err := c.SelftestResults(ctx, "/dev/sda"); err != nil {
		t.Fatalf("results: %v", err)
	}
	want := [][]string{
		{"/usr/sbin/smartctl", "--version"},
		{"/usr/sbin/smartctl", "--scan"},
		{"/usr/sbin/smartctl", "-i", "/dev/sda"},
		{"/usr/sbin/smartctl", "-t", "short", "/dev/sda"},
		{"/usr/sbin/smartctl", "-t", "long", "/dev/sdb"},
		{"/usr/sbin/smartctl", "-l", "selftest", "/dev/sda"},
	}
	if len(f.calls) != len(want) {
		t.Fatalf("calls = %d, want %d", len(f.calls), len(want))
	}
	for i, w := range want {
		got := strings.Join(f.calls[i], " ")
		if got != strings.Join(w, " ") {
			t.Errorf("call %d argv = %q, want %q", i, got, strings.Join(w, " "))
		}
	}
}

// TestExitCodeClassification 钉实测退出码 → 分类映射(0/1/2 本机
// 逐字观察;其余一律 Unknown 携带原始码,不发明语义)。
func TestExitCodeClassification(t *testing.T) {
	for _, tc := range []struct {
		code int
		want Outcome
	}{
		{0, OutcomeOK},
		{1, OutcomeCLIFailure},
		{2, OutcomeOpenDenied},
		{3, OutcomeUnknown},
		{4, OutcomeUnknown},
		{8, OutcomeUnknown},
		{16, OutcomeUnknown},
		{17, OutcomeUnknown},
	} {
		f := &fakeRunner{code: tc.code, output: []byte("out")}
		c, _ := New("smartctl", f)
		res, err := c.Info(context.Background(), "/dev/sda")
		if err != nil {
			t.Fatalf("code %d: %v", tc.code, err)
		}
		if res.Outcome != tc.want {
			t.Errorf("exit %d: outcome = %v, want %v", tc.code, res.Outcome, tc.want)
		}
		if res.ExitCode != tc.code {
			t.Errorf("exit %d: ExitCode = %d", tc.code, res.ExitCode)
		}
		if res.Output != "out" {
			t.Errorf("exit %d: output not carried: %q", tc.code, res.Output)
		}
	}
}

// TestVersionNonZeroIsFailure 钉成功语义:--version 非零退出是失败,
// 首行文本进错误(证据链)。
func TestVersionNonZeroIsFailure(t *testing.T) {
	f := &fakeRunner{code: 1, output: []byte("bad usage\nusage summary\n")}
	c, _ := New("smartctl", f)
	if _, err := c.Version(context.Background()); err == nil {
		t.Fatal("version must fail on exit 1")
	} else if !strings.Contains(err.Error(), "exited 1: bad usage") {
		t.Errorf("error should carry exit code and first output line: %v", err)
	}
}

// TestParseScanRealShape 用本机 7.5 逐字输出钉解析。
func TestParseScanRealShape(t *testing.T) {
	// 逐字形(本机 /dev/sda 实扫):
	out := "/dev/sda -d scsi # /dev/sda, SCSI device\n"
	devices, err := parseScan(out)
	if err != nil {
		t.Fatalf("parse real scan shape: %v", err)
	}
	if len(devices) != 1 || devices[0].Path != "/dev/sda" ||
		devices[0].Type != "scsi" || devices[0].Description != "/dev/sda, SCSI device" {
		t.Fatalf("parsed: %+v", devices)
	}
	// 无说明段:
	devices, err = parseScan("/dev/nvme0 -d nvme\n")
	if err != nil || len(devices) != 1 || devices[0].Type != "nvme" || devices[0].Description != "" {
		t.Fatalf("desc-optional shape: %v %+v", err, devices)
	}
	// 多设备 + 空行:
	devices, err = parseScan("/dev/sda -d scsi # a\n\n/dev/sdb -d sat # b\n")
	if err != nil || len(devices) != 2 {
		t.Fatalf("multi-device: %v %+v", err, devices)
	}
	// 观察形之外:拒绝猜测,逐条 typed 失败。
	for _, bad := range []string{
		"/dev/sda # /dev/sda, SCSI device",
		"/dev/sda -d",
		"-d scsi /dev/sda",
		"garbage",
	} {
		if _, err := parseScan(bad); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("scan line %q: want SCHEMA_INVALID, got %v", bad, err)
		}
	}
}

// TestStartSelftestVocabulary 钉类型词汇与设备参数门在命令构造之前:
// 违规零触达 runner。
func TestStartSelftestVocabulary(t *testing.T) {
	f := &fakeRunner{code: 0}
	c, _ := New("smartctl", f)
	ctx := context.Background()
	for _, tc := range []struct {
		name, device, kind string
	}{
		{"empty device", "", SelftestShort},
		{"option smuggling device", "-t", SelftestShort},
		{"control char device", "/dev/sd\na", SelftestShort},
		{"long device", strings.Repeat("d", 257), SelftestShort},
		{"unknown kind", "/dev/sda", "rebuild"},
		{"uppercase kind", "/dev/sda", "Short"},
		{"empty kind", "/dev/sda", ""},
	} {
		if _, err := c.StartSelftest(ctx, tc.device, tc.kind); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: want SCHEMA_INVALID, got %v", tc.name, err)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("shape refusals reached the runner: %v", f.calls)
	}
}

func TestInfoAndResultsValidateDevice(t *testing.T) {
	f := &fakeRunner{code: 0}
	c, _ := New("smartctl", f)
	ctx := context.Background()
	if _, err := c.Info(ctx, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("info empty device: %v", err)
	}
	if _, err := c.SelftestResults(ctx, "-l"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("results option smuggling: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("refusals reached the runner: %v", f.calls)
	}
}

// TestExecRunnerPropagatesStartupFailure 的旧钉样(argv 携带不存在的二进制
// → 启动失败上抛)随 spawn 通道改注册类而失效:二进制由注册表钉死,词表
// 外的向量在 spawn 之前 typed 拒绝(EXEC_ARGV_REJECTED),启动失败形状
// (EXEC_START_FAILED/缺席折 ErrNotFound)由 commands_test.go 与
// executil 自身钉测覆盖,本文件不再重复。

// --- 真实二进制(非特权可观察形状;无二进制时跳过) ---

func realBinary(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("smartctl")
	if err != nil {
		t.Skip("smartctl not installed")
	}
	return bin
}

func TestRealBinaryVersion(t *testing.T) {
	c, err := New(realBinary(t), ExecRunner{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	line, err := c.Version(context.Background())
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if !strings.HasPrefix(line, "smartctl ") {
		t.Fatalf("version line = %q", line)
	}
}

func TestRealBinaryScan(t *testing.T) {
	c, _ := New(realBinary(t), ExecRunner{})
	devices, err := c.Scan(context.Background())
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	for _, d := range devices {
		if !strings.HasPrefix(d.Path, "/dev/") || d.Type == "" {
			t.Fatalf("scan device outside shape: %+v", d)
		}
	}
}

// TestRealBinaryInfoExitShapes 钉两类非特权退出形(本机逐字):
// 缺设备 → 1 + "Unable to detect device type";权限 → 2 +
// "Permission denied"。真实盘的 0 形属 VM 竖切。
func TestRealBinaryInfoExitShapes(t *testing.T) {
	c, _ := New(realBinary(t), ExecRunner{})
	ctx := context.Background()

	res, err := c.Info(ctx, "/dev/definitely-not-here")
	if err != nil {
		t.Fatalf("info missing: %v", err)
	}
	if res.Outcome != OutcomeCLIFailure || res.ExitCode != 1 {
		t.Fatalf("missing device: outcome=%v exit=%d, want CLIFailure/1", res.Outcome, res.ExitCode)
	}
	if !strings.Contains(res.Output, "Unable to detect device type") {
		t.Errorf("missing device output shape changed: %q", firstLine(res.Output))
	}

	res, err = c.Info(ctx, "/dev/sda")
	if err != nil {
		t.Fatalf("info sda: %v", err)
	}
	if res.ExitCode == 0 {
		t.Skip("/dev/sda readable without root: open-denied shape not observable")
	}
	if res.Outcome != OutcomeOpenDenied || !strings.Contains(res.Output, "Permission denied") {
		t.Fatalf("permission shape: outcome=%v exit=%d, want OpenDenied + Permission denied; output %q",
			res.Outcome, res.ExitCode, firstLine(res.Output))
	}
}
