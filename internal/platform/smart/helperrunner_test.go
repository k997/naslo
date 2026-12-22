package smart

// helperrunner_test.go — HelperRunner 的假传输竖切（naslo-9qzj）：适配
// 器 → 帧协议 → helper handler（真 Server+真 Client，spawn 由 fake
// runner 回放）全链。钉死：
//   - 适配器把平台冻结向量逐字映射到 helper 动作（payload 词形、动作
//     名），helper 侧 spawn 的 argv 与票面词表逐字相等；
//   - 退出码分类跨通道存活（OK/CLIFailure/OpenDenied/事实位掩码）；
//   - start 失败终态的 exitCode/stderrTail 折回，UNCERTAIN 不折成失败；
//   - 设备词形外的拒绝（helper 词形门）typed 浮出；
//   - 非设备向量（--scan/--version）原样回落 base，绝不走 helper；
//   - wire 词面与 internal/helper 常量钉测对齐。

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// fakeSpawnRunner 是 helper 侧 spawn 缝的替身：记录计划并回放脚本。
type fakeSpawnRunner struct {
	mu    sync.Mutex
	plans []helper.SpawnPlan
	inv   helper.Invocation
}

func (f *fakeSpawnRunner) Run(_ context.Context, plan helper.SpawnPlan) (helper.Invocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.plans = append(f.plans, plan)
	return f.inv, nil
}

func (f *fakeSpawnRunner) recorded() []helper.SpawnPlan {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]helper.SpawnPlan(nil), f.plans...)
}

// fakeBaseRunner 是回落面的替身：原样记录 argv 并回放脚本。
type fakeBaseRunner struct {
	mu     sync.Mutex
	argvs  [][]string
	output []byte
	code   int
}

func (f *fakeBaseRunner) Run(_ context.Context, argv []string) ([]byte, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.argvs = append(f.argvs, append([]string(nil), argv...))
	return f.output, f.code, nil
}

func (f *fakeBaseRunner) recorded() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.argvs...)
}

// harnessServer 起一个只含 smart 族的真 helper 服务端（工具 = 假
// smartctl 绝对路径），返回假 spawn runner、指向它的客户端与工具路径。
func harnessServer(t *testing.T, inv helper.Invocation) (*fakeSpawnRunner, *helper.Client, string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "smartctl")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake tool: %v", err)
	}
	r := helper.NewRegistry()
	if registered, err := r.RegisterSmartFamily(helper.SmartTools{SmartctlTool: bin}); err != nil || len(registered) != 3 {
		t.Fatalf("family registration = %v (%v)", registered, err)
	}
	spawn := &fakeSpawnRunner{inv: inv}
	srv, err := helper.Serve(helper.ServerConfig{
		SocketPath: filepath.Join(dir, "helper.sock"),
		AllowUIDs:  []int{os.Getuid()},
		Registry:   r,
		Runner:     spawn,
		Audit:      func(string) {},
	})
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return spawn, helper.NewClient(srv.SocketPath()), bin
}

// harnessRunner 构造 HelperRunner（真 Client + 假回落）。
func harnessRunner(cl *helper.Client, base *fakeBaseRunner) *HelperRunner {
	hr, err := NewHelperRunner(cl, base)
	if err != nil {
		panic(err)
	}
	return hr
}

const wireEnvelope = `{"json_format_version":[1,0],"device":{"name":"/dev/sda"}}`

// TestHelperRunnerVerticalHealth：健康读全链——平台冻结向量逐字映射，
// helper 侧 spawn argv 与票面词表逐字相等，退出码与信封跨通道存活。
func TestHelperRunnerVerticalHealth(t *testing.T) {
	spawn, cl, bin := harnessServer(t, helper.Invocation{ExitCode: 0, StdoutTail: wireEnvelope})
	base := &fakeBaseRunner{}
	client, err := New("smartctl", harnessRunner(cl, base))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.HealthJSON(context.Background(), "/dev/sda")
	if err != nil {
		t.Fatalf("HealthJSON: %v", err)
	}
	if res.Outcome != OutcomeOK || res.ExitCode != 0 || res.Output != wireEnvelope {
		t.Fatalf("result = %+v, want OK exit 0 with the envelope verbatim", res)
	}
	plans := spawn.recorded()
	if len(plans) != 1 {
		t.Fatalf("helper spawns = %d, want 1", len(plans))
	}
	if want := []string{"--json", "-H", "-A", "/dev/sda"}; !reflect.DeepEqual(plans[0].Args, want) {
		t.Fatalf("helper argv = %q, want frozen %q", plans[0].Args, want)
	}
	if plans[0].Tool != bin {
		t.Fatalf("helper tool = %q, want the absolute fake path %q", plans[0].Tool, bin)
	}
	if len(base.recorded()) != 0 {
		t.Fatal("the health vector must not reach the fallback runner")
	}
}

// TestHelperRunnerVerticalFactExit：健康 FAILING 的盘（位掩码事实位退
// 出）跨通道存活为本包分类——退出 8 如实抵达，不折成通道错误。
func TestHelperRunnerVerticalFactExit(t *testing.T) {
	_, cl, _ := harnessServer(t, helper.Invocation{ExitCode: 8, StdoutTail: wireEnvelope})
	client, err := New("smartctl", harnessRunner(cl, &fakeBaseRunner{}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.HealthJSON(context.Background(), "/dev/sda")
	if err != nil {
		t.Fatalf("HealthJSON: %v", err)
	}
	if res.Outcome != OutcomeUnknown || res.ExitCode != 8 {
		t.Fatalf("outcome = %v exit %d, want Unknown exit 8 (observed fact, verbatim)", res.Outcome, res.ExitCode)
	}
}

// TestHelperRunnerVerticalSelftestVectors：自检日志读与短/长触发的冻结
// 词形逐字映射。
func TestHelperRunnerVerticalSelftestVectors(t *testing.T) {
	spawn, cl, _ := harnessServer(t, helper.Invocation{ExitCode: 0, StdoutTail: wireEnvelope})
	client, err := New("smartctl", harnessRunner(cl, &fakeBaseRunner{}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := client.SelftestResults(context.Background(), "/dev/sdb"); err != nil {
		t.Fatalf("SelftestResults: %v", err)
	}
	if _, err := client.StartSelftest(context.Background(), "/dev/sdb", SelftestShort); err != nil {
		t.Fatalf("StartSelftest: %v", err)
	}
	if _, err := client.StartSelftest(context.Background(), "/dev/sdb", SelftestLong); err != nil {
		t.Fatalf("StartSelftest long: %v", err)
	}
	want := [][]string{
		{"--json", "-l", "selftest", "/dev/sdb"},
		{"--json", "-t", "short", "/dev/sdb"},
		{"--json", "-t", "long", "/dev/sdb"},
	}
	plans := spawn.recorded()
	if len(plans) != 3 {
		t.Fatalf("helper spawns = %d, want 3", len(plans))
	}
	for i, p := range plans {
		if !reflect.DeepEqual(p.Args, want[i]) {
			t.Fatalf("spawn %d argv = %q, want frozen %q", i, p.Args, want[i])
		}
	}
}

// TestHelperRunnerVerticalStartFailureFolded：触发被拒（exit 2，open
// denied）——helper 失败终态的 exitCode/stderrTail 折回，本包分类
// OpenDenied、域三态照旧；绝不化妆成通道错误。
func TestHelperRunnerVerticalStartFailureFolded(t *testing.T) {
	_, cl, _ := harnessServer(t, helper.Invocation{
		ExitCode:   2,
		StderrTail: "Smartctl open device: /dev/sda failed: Permission denied",
	})
	client, err := New("smartctl", harnessRunner(cl, &fakeBaseRunner{}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.StartSelftest(context.Background(), "/dev/sda", SelftestShort)
	if err != nil {
		t.Fatalf("StartSelftest: %v", err)
	}
	if res.Outcome != OutcomeOpenDenied || res.ExitCode != 2 {
		t.Fatalf("outcome = %v exit %d, want OpenDenied exit 2", res.Outcome, res.ExitCode)
	}
	if res.Output == "" {
		t.Fatal("the folded stderr tail must survive as output evidence")
	}
}

// TestHelperRunnerVerticalUncertainNotFolded：不可收割（UNCERTAIN）绝不
// 折成退出码——typed 原样浮出，调用方先观察。
func TestHelperRunnerVerticalUncertainNotFolded(t *testing.T) {
	_, cl, _ := harnessServer(t, helper.Invocation{Uncertain: true, UncertainReason: "reap lost"})
	client, err := New("smartctl", harnessRunner(cl, &fakeBaseRunner{}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := client.StartSelftest(context.Background(), "/dev/sda", SelftestShort); !errs.Is(err, helper.CodeInvocationUncertain) {
		t.Fatalf("err = %v, want typed INVOCATION_UNCERTAIN", err)
	}
}

// TestHelperRunnerDeviceGateSurfaces：设备词形外的参数被 helper 词形门
// 权威拒绝，typed 浮出（reason token 机器可查），spawn 不发生。
func TestHelperRunnerDeviceGateSurfaces(t *testing.T) {
	spawn, cl, _ := harnessServer(t, helper.Invocation{ExitCode: 0})
	client, err := New("smartctl", harnessRunner(cl, &fakeBaseRunner{}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	// 注意：平台层 validateDevice 只挡选项走私，/dev/sda1 过平台门——
	// helper 词形门是权威防线。
	res, err := client.HealthJSON(context.Background(), "/dev/sda1")
	if err == nil {
		t.Fatalf("result = %+v, want a typed gate refusal", res)
	}
	if !errs.Is(err, helper.CodeHelperGateRefused) {
		t.Fatalf("err = %v, want typed HELPER_GATE_REFUSED", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != "SMART_DEVICE_INVALID" {
		t.Fatalf("reason = %v, want SMART_DEVICE_INVALID", e)
	}
	if len(spawn.recorded()) != 0 {
		t.Fatal("a gate refusal must not spawn")
	}
}

// TestHelperRunnerFallback：非设备向量（--scan/--version/-i、词表外任
// 何拼写）原样回落 base——helper 通道零接触。
func TestHelperRunnerFallback(t *testing.T) {
	spawn, cl, _ := harnessServer(t, helper.Invocation{ExitCode: 0})
	base := &fakeBaseRunner{output: []byte("/dev/sda -d scsi # /dev/sda, SCSI device\n")}
	client, err := New("smartctl", harnessRunner(cl, base))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := client.Scan(context.Background()); err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if _, err := client.Version(context.Background()); err != nil {
		t.Fatalf("Version: %v", err)
	}
	if _, err := client.Info(context.Background(), "/dev/sda"); err != nil {
		t.Fatalf("Info: %v", err)
	}
	if len(spawn.recorded()) != 0 {
		t.Fatal("fallback vectors must not reach the helper")
	}
	got := base.recorded()
	want := [][]string{
		{"smartctl", "--scan"},
		{"smartctl", "--version"},
		{"smartctl", "-i", "/dev/sda"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fallback argvs = %q, want verbatim %q", got, want)
	}
}

// TestNewHelperRunnerFailClosed：构造期门。
func TestNewHelperRunnerFailClosed(t *testing.T) {
	if _, err := NewHelperRunner(nil, ExecRunner{}); err == nil {
		t.Fatal("a nil caller must be a construction refusal")
	}
	if _, err := NewHelperRunner(stubCaller{}, nil); err == nil {
		t.Fatal("a nil base runner must be a construction refusal")
	}
}

// stubCaller 是窄接口的最小替身。
type stubCaller struct{}

func (stubCaller) Call(context.Context, string, any) (json.RawMessage, error) { return nil, nil }

// TestWireWordsAlignedWithHelper：动作名与 INVOCATION_FAILED 码字面和
// internal/helper 常量钉测对齐（platform 生产代码不 import helper，
// wire 词面靠本钉测保持同字）。
func TestWireWordsAlignedWithHelper(t *testing.T) {
	if wireActionHealth != helper.ActionSmartHealth ||
		wireActionSelftestLog != helper.ActionSmartSelftestLog ||
		wireActionSelftestStart != helper.ActionSmartSelftestStart {
		t.Fatal("smart action names must stay aligned with internal/helper")
	}
	if wireCodeInvocationFailed != helper.CodeInvocationFailed {
		t.Fatal("INVOCATION_FAILED wire code must stay aligned with internal/helper")
	}
}
