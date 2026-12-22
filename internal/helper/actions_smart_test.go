package helper

// actions_smart_test.go — smart 动作族钉测（naslo-9qzj）：argv 冻结词表
// 逐字断言（渲染函数 + registry prepare 双层）、设备词形白名单拒绝例、
// 自检类型封闭词表、只读轴的事实位掩码退出（AcceptExits 认账 + 退出码
// 随结果交付）、通道漂移/形状破坏的 typed 读失败、start 效应动作的普通
// spawn 三态。全链走真 Server+真 Client（fake runner 回放 smartctl）。

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"naslo/internal/errs"
)

func fakeSmartctl(t *testing.T) string {
	t.Helper()
	return fakeTool(t, t.TempDir(), "smartctl")
}

// smartRegistry 装配只含 smart 族的注册表（返回工具路径供 argv 断言）。
func smartRegistry(t *testing.T) (*Registry, string) {
	t.Helper()
	r := NewRegistry()
	bin := fakeSmartctl(t)
	if registered, err := r.RegisterSmartFamily(SmartTools{SmartctlTool: bin}); err != nil || len(registered) != 3 {
		t.Fatalf("family registration = %v (%v)", registered, err)
	}
	return r, bin
}

// TestSmartActionArgsFrozen：argv 词表冻结——三个动作的渲染函数逐字等
// 于票面钉死的词形（不含 argv[0]）。
func TestSmartActionArgsFrozen(t *testing.T) {
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"health", SmartHealthArgs("/dev/sda"), []string{"--json", "-H", "-A", "/dev/sda"}},
		{"selftest log", SmartSelftestLogArgs("/dev/sda"), []string{"--json", "-l", "selftest", "/dev/sda"}},
		{"selftest short", SmartSelftestStartArgs("/dev/sda", "short"), []string{"--json", "-t", "short", "/dev/sda"}},
		{"selftest long", SmartSelftestStartArgs("/dev/nvme0n1", "long"), []string{"--json", "-t", "long", "/dev/nvme0n1"}},
	}
	for _, c := range cases {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Fatalf("%s: args = %q, want %q", c.name, c.got, c.want)
		}
	}
}

// TestRegisterSmartFamily：注册边界 + prepare 产出的 spawn 计划与渲染
// 函数逐字一致（读动作带 ParseExit/AcceptExits 读轴；start 是普通 spawn）。
func TestRegisterSmartFamily(t *testing.T) {
	// 缺工具：整族不注册（诚实缺席）。
	empty := NewRegistry()
	if registered, err := empty.RegisterSmartFamily(SmartTools{}); err != nil || registered != nil {
		t.Fatalf("absent tool family = %v (%v), want none", registered, err)
	}
	missing := NewRegistry()
	if registered, err := missing.RegisterSmartFamily(SmartTools{SmartctlTool: "/nonexistent/smartctl"}); err != nil || registered != nil {
		t.Fatalf("missing tool family = %v (%v), want none", registered, err)
	}
	// 相对路径：配置形状错误，boot 拒绝。
	rel := NewRegistry()
	if _, err := rel.RegisterSmartFamily(SmartTools{SmartctlTool: "smartctl"}); err == nil {
		t.Fatal("a relative tool path must be a boot rejection")
	}

	r, bin := smartRegistry(t)
	// Types() 即边界陈述：三动作在场。
	types := r.Types()
	wantTypes := []string{"smart.health", "smart.selftest.log", "smart.selftest.start"}
	if !reflect.DeepEqual(types, wantTypes) {
		t.Fatalf("types = %v, want %v", types, wantTypes)
	}

	health, ok := r.lookup(ActionSmartHealth)
	if !ok {
		t.Fatal("smart.health must be registered")
	}
	eff, err := health.prepare([]byte(`{"device":"/dev/sda"}`))
	if err != nil {
		t.Fatalf("prepare health: %v", err)
	}
	if eff.spawn == nil || eff.spawn.Tool != bin {
		t.Fatalf("health spawn tool = %+v, want %q", eff.spawn, bin)
	}
	if want := SmartHealthArgs("/dev/sda"); !reflect.DeepEqual(eff.spawn.Args, want) {
		t.Fatalf("health spawn args = %q, want %q", eff.spawn.Args, want)
	}
	if eff.spawn.Read == nil || eff.spawn.Read.ParseExit == nil || eff.spawn.Read.Parse != nil {
		t.Fatal("smart.health must declare the ParseExit read leg")
	}
	if eff.spawn.Timeout != smartFamilyTimeout {
		t.Fatalf("health timeout = %v, want %v", eff.spawn.Timeout, smartFamilyTimeout)
	}

	start, ok := r.lookup(ActionSmartSelftestStart)
	if !ok {
		t.Fatal("smart.selftest.start must be registered")
	}
	eff, err = start.prepare([]byte(`{"device":"/dev/sda","kind":"long"}`))
	if err != nil {
		t.Fatalf("prepare start: %v", err)
	}
	if want := SmartSelftestStartArgs("/dev/sda", "long"); !reflect.DeepEqual(eff.spawn.Args, want) {
		t.Fatalf("start spawn args = %q, want %q", eff.spawn.Args, want)
	}
	if eff.spawn.Read != nil {
		t.Fatal("smart.selftest.start is an effect action: no read leg")
	}

	// 未知字段：形状拒绝（严格解码）。
	if _, err := health.prepare([]byte(`{"device":"/dev/sda","extra":1}`)); err == nil {
		t.Fatal("unknown payload field must be refused (strict decode)")
	}
}

// TestSmartFamilyGates：payload 词形门逐条钉死（token 封闭；拒绝发生在
// spawn 之前）。
func TestSmartFamilyGates(t *testing.T) {
	r, _ := smartRegistry(t)
	health, _ := r.lookup(ActionSmartHealth)
	start, _ := r.lookup(ActionSmartSelftestStart)

	deviceCases := []struct {
		name   string
		packet string
	}{
		{"empty device", `{"device":""}`},
		{"missing device", `{}`},
		{"bare word", `{"device":"sda"}`},
		{"dev root", `{"device":"/dev"}`},
		{"dev slash", `{"device":"/dev/"}`},
		{"controller without index", `{"device":"/dev/sd"}`},
		{"partition", `{"device":"/dev/sda1"}`},
		{"nvme partition", `{"device":"/dev/nvme0n1p2"}`},
		{"mmcblk partition", `{"device":"/dev/mmcblk0p1"}`},
		{"by-id path", `{"device":"/dev/disk/by-id/scsi-36001405"}`},
		{"uppercase", `{"device":"/DEV/sda"}`},
		{"xen disk", `{"device":"/dev/xvda"}`},
		{"loop device", `{"device":"/dev/loop0"}`},
		{"option smuggling", `{"device":"--scan"}`},
		{"path traversal", `{"device":"/dev/../etc"}`},
		{"whitespace word", `{"device":"/dev/sda /dev/sdb"}`},
		{"newline injection", `{"device":"/dev/sda\n-x"}`},
	}
	for _, c := range deviceCases {
		_, err := health.prepare([]byte(c.packet))
		if err == nil {
			t.Fatalf("%s: prepare = nil error, want refusal", c.name)
		}
		assertGateRefusal(t, err, ReasonSmartDeviceInvalid)
	}

	// 合法词形过门（覆盖白名单全部词族）。
	for _, dev := range []string{"/dev/sda", "/dev/sdaa", "/dev/hdb", "/dev/vdz", "/dev/nvme0", "/dev/nvme0n1", "/dev/nvme12n3", "/dev/mmcblk0", "/dev/mmcblk1"} {
		if _, err := health.prepare([]byte(`{"device":"` + dev + `"}`)); err != nil {
			t.Fatalf("valid device %s refused: %v", dev, err)
		}
	}

	// 自检类型封闭词表。
	for _, kind := range []string{"", "extended", "conveyance", "SHORT", "short "} {
		packet := `{"device":"/dev/sda","kind":"` + kind + `"}`
		_, err := start.prepare([]byte(packet))
		if err == nil {
			t.Fatalf("kind %q must be refused", kind)
		}
		assertGateRefusal(t, err, ReasonSmartKindInvalid)
	}
	// 设备门优先于类型词表（同一 payload 两轴都坏时先拒设备）。
	_, err := start.prepare([]byte(`{"device":"/dev/sda1","kind":"weird"}`))
	assertGateRefusal(t, err, ReasonSmartDeviceInvalid)
}

// smartServer 起一个只含 smart 族的真服务端。
func smartServer(t *testing.T, inv Invocation, runErr error) (*fakeRunner, *Client) {
	t.Helper()
	r, _ := smartRegistry(t)
	runner := &fakeRunner{inv: inv, err: runErr}
	srv, err := Serve(ServerConfig{
		SocketPath: filepath.Join(t.TempDir(), "helper.sock"),
		AllowUIDs:  []int{os.Getuid()},
		Registry:   r,
		Runner:     runner,
		Audit:      func(string) {},
	})
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return runner, NewClient(srv.SocketPath())
}

// smartEnvelope 渲染一次 smartctl --json 信封（实机钉样形状：
// internal/domain/system/testdata 的 json_format_version/device/smartctl
// 键族——此处只承诺「JSON 对象」这一通道形状）。
func smartEnvelope(device string) string {
	raw, _ := json.Marshal(map[string]any{
		"json_format_version": [2]any{1, 0},
		"device":              map[string]any{"name": device, "type": "sat"},
		"smartctl":            map[string]any{"version": [3]any{7, 4, 0}},
	})
	return string(raw)
}

// TestSmartReadRoundTrip：全链（真 Server+Client）——健康读的精确 argv、
// 捕获声明、退出码与信封原样随行。
func TestSmartReadRoundTrip(t *testing.T) {
	envelope := smartEnvelope("/dev/sda")
	runner, cl := smartServer(t, Invocation{ExitCode: 0, StdoutTail: envelope}, nil)
	raw, err := cl.Call(context.Background(), ActionSmartHealth, SmartDevicePayload{Device: "/dev/sda"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	var res SmartReadResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("result %s is not a SmartReadResult: %v", raw, err)
	}
	if res.ExitCode != 0 || res.Output != envelope {
		t.Fatalf("result = %+v, want exit 0 with the envelope verbatim", res)
	}
	plans := runner.recorded()
	if len(plans) != 1 {
		t.Fatalf("spawn plans = %d, want 1", len(plans))
	}
	if want := SmartHealthArgs("/dev/sda"); !reflect.DeepEqual(plans[0].Args, want) {
		t.Fatalf("spawned argv = %q, want frozen %q", plans[0].Args, want)
	}
	if !plans[0].CaptureStdout {
		t.Fatal("the read spawn must declare CaptureStdout")
	}
}

// TestSmartFactExitSurvives：健康 FAILING 的盘以位掩码事实位退出
// （smartctl(8) bit 3 = 8）——非零事实退出必须连同信封一起返回，不折
// 成通道失败（健康观测的目的就是读出故障盘）。
func TestSmartFactExitSurvives(t *testing.T) {
	for _, code := range []int{2, 4, 8, 16, 32, 64, 128, 136, 254} {
		_, cl := smartServer(t, Invocation{ExitCode: code, StdoutTail: smartEnvelope("/dev/sda")}, nil)
		raw, err := cl.Call(context.Background(), ActionSmartHealth, SmartDevicePayload{Device: "/dev/sda"})
		if err != nil {
			t.Fatalf("fact exit %d: Call: %v", code, err)
		}
		var res SmartReadResult
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatalf("fact exit %d: %v", code, err)
		}
		if res.ExitCode != code {
			t.Fatalf("fact exit %d traveled as %d", code, res.ExitCode)
		}
	}
}

// TestSmartCLIParseExitIsChannelDrift：位 0（exit 1）= 命令行解析失败
// ——冻结向量由代码拥有，这是通道漂移不是设备事实：typed 读失败。
func TestSmartCLIParseExitIsChannelDrift(t *testing.T) {
	_, cl := smartServer(t, Invocation{ExitCode: 1, StdoutTail: "Unknown option: -Z"}, nil)
	_, err := cl.Call(context.Background(), ActionSmartHealth, SmartDevicePayload{Device: "/dev/sda"})
	if !errs.Is(err, CodeInvocationFailed) {
		t.Fatalf("err = %v, want typed INVOCATION_FAILED", err)
	}
	if errs.Is(err, CodeInvocationUncertain) {
		t.Fatal("a drifted channel must not be reported uncertain")
	}
}

// TestSmartReadDecodeInvalid：stdout 不是承诺的 --json 信封（文本装饰
// 行/非 JSON/截断前缀）= 读失败（typed，reason token 机器可查）。
func TestSmartReadDecodeInvalid(t *testing.T) {
	for _, name := range []string{"text output", "json array", "empty", "truncated"} {
		var stdout string
		switch name {
		case "text output":
			stdout = "smartctl 7.4\n=== START OF INFORMATION SECTION ===\n"
		case "json array":
			stdout = `[{"x":1}]`
		case "empty":
			stdout = ""
		case "truncated":
			stdout = StdoutTruncatedMark + smartEnvelope("/dev/sda")
		}
		_, cl := smartServer(t, Invocation{ExitCode: 0, StdoutTail: stdout}, nil)
		_, err := cl.Call(context.Background(), ActionSmartHealth, SmartDevicePayload{Device: "/dev/sda"})
		if !errs.Is(err, CodeInvocationFailed) {
			t.Fatalf("%s: err = %v, want typed INVOCATION_FAILED", name, err)
		}
		var e *errs.Error
		if !errors.As(err, &e) || e.Details["reason"] != ReasonReadDecodeInvalid {
			t.Fatalf("%s: reason token = %v, want %s", name, e, ReasonReadDecodeInvalid)
		}
	}
}

// TestSmartSelftestLogRead：自检日志读同一冻结词形与读轴语义。
func TestSmartSelftestLogRead(t *testing.T) {
	envelope := smartEnvelope("/dev/sdb")
	runner, cl := smartServer(t, Invocation{ExitCode: 128, StdoutTail: envelope}, nil)
	raw, err := cl.Call(context.Background(), ActionSmartSelftestLog, SmartDevicePayload{Device: "/dev/sdb"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	var res SmartReadResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("result %s: %v", raw, err)
	}
	// 自检日志有错误（bit 7 = 128）是事实：退出码随行。
	if res.ExitCode != 128 {
		t.Fatalf("exit = %d, want 128", res.ExitCode)
	}
	if want := SmartSelftestLogArgs("/dev/sdb"); !reflect.DeepEqual(runner.recorded()[0].Args, want) {
		t.Fatalf("spawned argv = %q, want frozen %q", runner.recorded()[0].Args, want)
	}
}

// TestSmartSelftestStartRoundTrip：触发是效应动作（普通 spawn，不捕获
// stdout）：exit 0 = 被设备接受（结果即成功陈述）；非零 = 观察到的失败
// 终态，exitCode/stderrTail 进 details（调用方分类归还）。
func TestSmartSelftestStartRoundTrip(t *testing.T) {
	runner, cl := smartServer(t, Invocation{ExitCode: 0}, nil)
	if _, err := cl.Call(context.Background(), ActionSmartSelftestStart,
		SmartSelftestStartPayload{Device: "/dev/sda", Kind: "short"}); err != nil {
		t.Fatalf("accepted start: %v", err)
	}
	plans := runner.recorded()
	if len(plans) != 1 {
		t.Fatalf("spawn plans = %d, want 1", len(plans))
	}
	if want := SmartSelftestStartArgs("/dev/sda", "short"); !reflect.DeepEqual(plans[0].Args, want) {
		t.Fatalf("spawned argv = %q, want frozen %q", plans[0].Args, want)
	}
	if plans[0].CaptureStdout {
		t.Fatal("the effect action must not capture stdout")
	}

	_, cl = smartServer(t, Invocation{ExitCode: 2, StderrTail: "Open failed: Permission denied"}, nil)
	_, err := cl.Call(context.Background(), ActionSmartSelftestStart,
		SmartSelftestStartPayload{Device: "/dev/sda", Kind: "long"})
	if !errs.Is(err, CodeInvocationFailed) {
		t.Fatalf("err = %v, want typed INVOCATION_FAILED", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["exitCode"] != "2" {
		t.Fatalf("exitCode detail = %v, want \"2\"", e)
	}
}

// TestSmartFactExits：事实位掩码表自身的不变量——不含 0、不含位 0（奇
// 数）、闭包覆盖 2..254 全部偶数。
func TestSmartFactExits(t *testing.T) {
	seen := map[int]bool{}
	for _, c := range smartFactExits {
		if c == 0 || c%2 == 1 {
			t.Fatalf("fact exit table carries %d: neither 0 nor odd codes may be accepted", c)
		}
		if seen[c] {
			t.Fatalf("fact exit %d duplicated", c)
		}
		seen[c] = true
	}
	if len(smartFactExits) != 127 {
		t.Fatalf("table length = %d, want the 127 even codes 2..254", len(smartFactExits))
	}
}

// TestParseSmartRead：渲染缝直测——退出码随行、对象信封放行、非对象/
// 截断前缀拒绝。
func TestParseSmartRead(t *testing.T) {
	out, err := ParseSmartRead(smartEnvelope("/dev/sda")+"\n", 8)
	if err != nil {
		t.Fatalf("ParseSmartRead: %v", err)
	}
	res := out.(SmartReadResult)
	if res.ExitCode != 8 || res.Output != smartEnvelope("/dev/sda")+"\n" {
		t.Fatalf("result = %+v, want verbatim passthrough with exit 8", res)
	}
	if _, err := ParseSmartRead("not json", 0); err == nil {
		t.Fatal("non-JSON stdout must be a decode refusal")
	}
	if _, err := ParseSmartRead("[]", 0); err == nil {
		t.Fatal("a JSON array is not an envelope")
	}
	if _, err := ParseSmartRead(StdoutTruncatedMark+smartEnvelope("/dev/sda"), 0); err == nil {
		t.Fatal("the truncation mark must be a decode refusal")
	}
}
