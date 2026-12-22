package helper

// disk.wipe 动作族的钉测（naslo-eh4）：argv builder 纯函数（-f 强制旗标
// 红线）、注册表编译期边界、payload 词形/证据形状、目标盘二次核验门
// （与 format 族同一道门,借 format 测试的事实缝 fixture 换擦除载荷）、
// blkid 缺席读回解析（不认账 exit 0）、以及经真实服务端的全链三态
// （runner 假实现,不执行任何真实 wipefs）。写前 FSUUID 匹配腿的钉测
// （naslo-n1wb 裁决 A 与 naslo-lqcj 架构 §5.1 同门）:预检→wipefs 之间
// 内容被替换时 typed 拒绝、零效应;读取失败/超时腿按 STATE_UNREADABLE
// 分词。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// wipePayload 是合法擦除 payload 的样板(对准 blankWorld 的 8:0 事实)。
// FSUUID 是预检观察到的文件系统身份(naslo-n1wb 写前匹配腿的期望值,
// naslo-lqcj 架构 §5.1 同锚)。
func wipePayload(device string) WipePayload {
	return WipePayload{
		Device:     device,
		MajorMinor: "8:0", Serial: "serial-a", SizeBytes: 2048 * 512,
		FSUUID: "pool-fs",
	}
}

func wipeServer(t *testing.T, runner Runner) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	r := NewRegistry()
	if _, err := r.RegisterWipeFamily(WipeTools{
		ProbeTool: fakeTool(t, dir, "blkid"),
		WipeTool:  fakeTool(t, dir, "wipefs"),
	}); err != nil {
		t.Fatalf("register wipe family: %v", err)
	}
	srv, err := Serve(ServerConfig{
		SocketPath: filepath.Join(dir, "helper.sock"),
		AllowUIDs:  []int{os.Getuid()},
		Registry:   r,
		Runner:     runner,
		Audit:      func(string) {},
	})
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, dir
}

func callWipe(t *testing.T, srv *Server, payload WipePayload) (json.RawMessage, error) {
	t.Helper()
	client := NewClient(srv.SocketPath())
	return client.Call(context.Background(), WipeActionName(), payload)
}

// preflightMatchedStep 是写前 FSUUID 匹配腿的认账步(naslo-n1wb 裁决 A、
// naslo-lqcj 同门):blkid exit 0 + UUID 与 wipePayload 样板的预检身份
// (pool-fs)逐字相等,DEVNAME 回显实际探测的设备(naslo-ff01 起 argv 恒为
// 内核规范名,blkid -p 对给定参数逐字回显)。
func preflightMatchedStep(probed string) scriptedStep {
	return scriptedStep{inv: Invocation{ExitCode: 0,
		StdoutTail: "DEVNAME=" + probed + "\nUUID=pool-fs\nTYPE=ext4\n"}}
}

func TestWipeArgvPinned(t *testing.T) {
	// argv builder 纯函数:-a(擦除全部可识别签名)+ 目标引用。-f(强制:
	// 对占用/嵌套结构的强制擦除)是本动作族的红线回归;占用已由 pre-spawn
	// 门拒绝,本族永不强制。
	device := "/dev/block/8:0"
	got := wipefsArgv(device)
	if fmt.Sprint(got) != fmt.Sprint([]string{"-a", device}) {
		t.Fatalf("wipefsArgv = %v, want exactly [-a %s]", got, device)
	}
	for _, arg := range got {
		if strings.HasPrefix(arg, "-") && arg != "-a" {
			t.Fatalf("wipefs argv must never carry a flag other than -a, got %q", arg)
		}
	}
}

func TestWipeRegistryBoundary(t *testing.T) {
	t.Run("full toolset registers disk.wipe", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		registered, err := r.RegisterWipeFamily(WipeTools{
			ProbeTool: fakeTool(t, dir, "blkid"),
			WipeTool:  fakeTool(t, dir, "wipefs"),
		})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if fmt.Sprint(registered) != "[disk.wipe]" || fmt.Sprint(r.Types()) != "[disk.wipe]" {
			t.Fatalf("registered = %v Types = %v, want [disk.wipe]", registered, r.Types())
		}
	})
	t.Run("missing wipefs drops the action", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		registered, err := r.RegisterWipeFamily(WipeTools{ProbeTool: fakeTool(t, dir, "blkid")})
		if err != nil || registered != nil || len(r.Types()) != 0 {
			t.Fatalf("registered = %v err = %v: a missing wipefs must drop the action", registered, err)
		}
	})
	t.Run("missing probe drops the action (no read-back, no wipe)", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		registered, err := r.RegisterWipeFamily(WipeTools{WipeTool: fakeTool(t, dir, "wipefs")})
		if err != nil || registered != nil || len(r.Types()) != 0 {
			t.Fatalf("registered = %v err = %v: a missing blkid must drop the action", registered, err)
		}
	})
	t.Run("relative tool path is a boot config error", func(t *testing.T) {
		r := NewRegistry()
		_, err := r.RegisterWipeFamily(WipeTools{ProbeTool: "/bin/blkid", WipeTool: "wipefs"})
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want HELPER_CONFIG_INVALID", err)
		}
	})
}

func TestWipePayloadValidation(t *testing.T) {
	p := wipePayload("/dev/block/8:0")
	cases := []struct {
		name   string
		mutate func(*WipePayload)
		reason string
	}{
		{"relative device", func(p *WipePayload) { p.Device = "block/8:0" }, ReasonPathNotAbsolute},
		{"at-sign in device", func(p *WipePayload) { p.Device = "/dev/block/a@b" }, ReasonPathForbiddenChars},
		{"bad major:minor", func(p *WipePayload) { p.MajorMinor = "sda" }, ReasonTargetIdentityMismatch},
		{"zero size", func(p *WipePayload) { p.SizeBytes = 0 }, ReasonTargetIdentityMismatch},
		{"missing precheck fs uuid", func(p *WipePayload) { p.FSUUID = "" }, ReasonTargetIdentityMismatch},
		{"blank fs uuid", func(p *WipePayload) { p.FSUUID = "  " }, ReasonTargetIdentityMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := p
			tc.mutate(&payload)
			err := payload.validate()
			if err == nil {
				t.Fatalf("validate passed, want %s refusal", tc.reason)
			}
			assertGateRefusal(t, err, tc.reason)
		})
	}
	t.Run("well-formed payload passes validation", func(t *testing.T) {
		if err := p.validate(); err != nil {
			t.Fatalf("validate: %v", err)
		}
	})
}

func TestWipeTargetGate(t *testing.T) {
	// 与 format 族同一道门(gateBlockTarget):借同一事实缝 fixture 换擦除
	// 载荷复验关键裁决腿——门是共享的,拒绝词形必须是同一套。
	device := "/dev/block/8:0"
	t.Run("clean disk passes", func(t *testing.T) {
		w := blankWorld(device)
		w.install(t)
		if err := gateBlockTarget(device, "8:0", "serial-a", 2048*512); err != nil {
			t.Fatalf("gate refused a clean disk: %v", err)
		}
	})
	t.Run("mounted disk refuses as in use (occupied disks are never wiped)", func(t *testing.T) {
		w := blankWorld(device)
		w.mountinfo = "33 2 8:0 / /mnt/data rw - ext4 /dev/sda rw\n"
		w.install(t)
		err := gateBlockTarget(device, "8:0", "serial-a", 2048*512)
		assertGateRefusal(t, err, ReasonTargetInUse)
	})
	t.Run("identity drift refuses", func(t *testing.T) {
		w := blankWorld(device)
		w.sysfs["8:0"]["size"] = "4096\n"
		w.install(t)
		err := gateBlockTarget(device, "8:0", "serial-a", 2048*512)
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)
	})
	t.Run("absent device refuses as device absent", func(t *testing.T) {
		w := blankWorld(device)
		delete(w.nodes, device)
		w.install(t)
		err := gateBlockTarget(device, "8:0", "serial-a", 2048*512)
		assertGateRefusal(t, err, ReasonTargetDeviceAbsent)
	})
}

func TestParseBlkidEmptyExport(t *testing.T) {
	expected := WipeResult{Device: "/dev/block/8:0", MajorMinor: "8:0", Cleared: true}
	const probed = "/dev/sda" // 探针 argv 的内核规范名（DEVNAME 自指认核对对象）
	t.Run("empty read-back is the absence proof", func(t *testing.T) {
		result, err := parseBlkidEmptyExport("", probed, expected)
		if err != nil || !result.Cleared || result.Device != expected.Device {
			t.Fatalf("result = %+v err = %v, want the cleared receipt", result, err)
		}
	})
	t.Run("whitespace-only read-back is the absence proof", func(t *testing.T) {
		if _, err := parseBlkidEmptyExport("\n\r\n", probed, expected); err != nil {
			t.Fatalf("err = %v, want the cleared receipt", err)
		}
	})
	// 分区节点的 PART_ENTRY_* 簿记不构成擦除后残留签名(naslo-5nhu 第二
	// 面):disk-init 分区锚定销毁链的擦除成员是分区,wipefs -a 之后分区
	// 表条目按设计保留(父表完整性是销毁链断言),分区设备上内核恒暴露
	// PART_ENTRY_*(scheme/type/number/offset/size/disk)——这是承载分区
	// 的表的事实,不是目标上仍有文件系统的证据。实机证据:tests/vm
	// disk-init-vertical 20261022-075206 腿7 destroy 503
	// INVOCATION_UNCERTAIN(POST_WIPE_UNPROVEN)。
	t.Run("partition-table bookkeeping on a wiped partition is the absence proof", func(t *testing.T) {
		stdout := "DEVNAME=" + probed + "\n" +
			"PART_ENTRY_SCHEME=gpt\nPART_ENTRY_TYPE=0fc63daf-8483-4772-8e79-3d69d8477de4\n" +
			"PART_ENTRY_NUMBER=1\nPART_ENTRY_OFFSET=2048\nPART_ENTRY_SIZE=16775168\n" +
			"PART_ENTRY_DISK=8:32\n"
		result, err := parseBlkidEmptyExport(stdout, probed, expected)
		if err != nil || !result.Cleared {
			t.Fatalf("result = %+v err = %v, want the cleared receipt (bookkeeping is not a surviving signature)", result, err)
		}
	})
	cases := []struct {
		name   string
		stdout string
	}{
		{"surviving filesystem", "DEVNAME=" + probed + "\nUUID=1111-2222\nTYPE=ext4\n"},
		{"surviving uuid only", "DEVNAME=" + probed + "\nUUID=1111-2222\n"},
		{"surviving partition table", "DEVNAME=" + probed + "\nPTTYPE=dos\n"},
		{"foreign device", "DEVNAME=/dev/sdb\nUUID=x\nTYPE=ext4\n"},
		{"malformed export", "garbage line\n"},
		// 豁免不扩大:分区节点上残留的文件系统内容签名仍然拒认。
		{"surviving filesystem on a partition node", "DEVNAME=" + probed + "\nPART_ENTRY_SCHEME=gpt\nUUID=1111-2222\nTYPE=ext4\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseBlkidEmptyExport(tc.stdout, probed, expected); err == nil {
				t.Fatalf("parse must refuse a read-back that is not the absence proof: %q", tc.stdout)
			}
		})
	}
}

func TestWipeEndToEndThreeStates(t *testing.T) {
	device := "/dev/block/8:0"
	const canonical = "/dev/sda" // 内核对 8:0 的规范命名（uevent DEVNAME；argv 单源，naslo-ff01）
	payload := wipePayload(device)
	world := blankWorld(device)
	world.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\nDEVNAME=sda\n"
	world.install(t) // 门的事实缝在进程级:真服务端在同一个进程里复核

	t.Run("observed success answers the absence-confirmed receipt", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			// 写前匹配腿:blkid 观察到预检身份(pool-fs)精确在场(naslo-n1wb)。
			{inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=" + canonical + "\nUUID=pool-fs\nTYPE=ext4\n"}},
			{inv: Invocation{ExitCode: 0}}, // wipefs -a
			{inv: Invocation{ExitCode: 2}}, // blkid:无签名,缺席终态(exit 2 + 空输出)
		}}
		srv, _ := wipeServer(t, runner)
		raw, err := callWipe(t, srv, payload)
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		var result WipeResult
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("decode result %s: %v", raw, err)
		}
		if !result.Cleared || result.MajorMinor != "8:0" || result.Device != device {
			t.Fatalf("receipt = %+v, want the cleared receipt (Device echoes the caller locator)", result)
		}

		// 分区节点的擦除认账(naslo-5nhu 第二面,server 级):分区承载表
		// 保留时 blkid 恒 exit 0 + 仅簿记输出——缺席由 Parse 裁决,不再
		// 在退出码层一刀切拒绝。实机形态:disk-init 分区锚定销毁链
		// destroy 503 POST_WIPE_UNPROVEN(disk-init-vertical 20261022-
		// 082509 腿7 destroy_body 逐字)。
		t.Run("partition node exit 0 with bookkeeping-only export is absence-confirmed", func(t *testing.T) {
			runner := &scriptedRunner{steps: []scriptedStep{
				{inv: Invocation{ExitCode: 0,
					StdoutTail: "DEVNAME=" + canonical + "\nUUID=pool-fs\nTYPE=ext4\n"}},
				{inv: Invocation{ExitCode: 0}}, // wipefs -a
				{inv: Invocation{ExitCode: 0, StdoutTail: "DEVNAME=" + canonical + "\n" +
					"PART_ENTRY_SCHEME=gpt\nPART_ENTRY_NUMBER=1\nPART_ENTRY_OFFSET=2048\n"}},
			}}
			srv, _ := wipeServer(t, runner)
			raw, err := callWipe(t, srv, payload)
			if err != nil {
				t.Fatalf("call: %v (bookkeeping-only read-back must clear)", err)
			}
			var result WipeResult
			if err := json.Unmarshal(raw, &result); err != nil {
				t.Fatal(err)
			}
			if !result.Cleared {
				t.Fatalf("receipt = %+v, want cleared on the partition-node absence shape", result)
			}
		})

		plans := runner.plans
		if len(plans) != 3 {
			t.Fatalf("runner saw %d plans, want preflight blkid, wipefs, then blkid", len(plans))
		}
		// 计划序:写前 blkid 探针 → wipefs → 写后 blkid 探针。写前腿先于
		// 破坏性 spawn,顺序由 execute 钉死。设备词恒为内核规范名
		// (naslo-ff01):三腿 argv 由 sysfs uevent 派生,不吃调用方词形。
		if fmt.Sprint(plans[0].Args) != fmt.Sprint([]string{"-p", "-o", "export", canonical}) {
			t.Fatalf("preflight blkid argv = %v", plans[0].Args)
		}
		if !plans[0].CaptureStdout {
			t.Fatalf("preflight must declare stdout capture")
		}
		if plans[0].Env == nil || len(plans[0].Env) != 0 {
			t.Fatalf("preflight env = %v, want the literal empty environment", plans[0].Env)
		}
		if fmt.Sprint(plans[1].Args) != fmt.Sprint([]string{"-a", canonical}) {
			t.Fatalf("wipefs argv = %v (never any -f)", plans[1].Args)
		}
		if plans[1].CaptureStdout {
			t.Fatalf("wipefs must not capture stdout")
		}
		if plans[0].Timeout != wipeProbeTimeout || plans[1].Timeout != wipeFamilyTimeout || plans[2].Timeout != wipeProbeTimeout {
			t.Fatalf("declared timeouts = %v, want probe/family/probe", []time.Duration{plans[0].Timeout, plans[1].Timeout, plans[2].Timeout})
		}
		if fmt.Sprint(plans[2].Args) != fmt.Sprint([]string{"-p", "-o", "export", canonical}) {
			t.Fatalf("blkid argv = %v", plans[2].Args)
		}
		if !plans[2].CaptureStdout {
			t.Fatalf("probe must declare stdout capture")
		}
	})

	t.Run("wipefs observed failure is terminal, probe never runs", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			preflightMatchedStep(canonical),
			{inv: Invocation{ExitCode: 1, StderrTail: " nested signature"}},
		}}
		srv, _ := wipeServer(t, runner)
		_, err := callWipe(t, srv, payload)
		if !errs.Is(err, CodeInvocationFailed) {
			t.Fatalf("err = %v, want INVOCATION_FAILED", err)
		}
		if len(runner.plans) != 2 {
			t.Fatalf("probe must not run after an observed wipefs failure")
		}
	})

	t.Run("wipefs outcome unknowable is UNCERTAIN", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			preflightMatchedStep(canonical),
			{inv: Invocation{Uncertain: true, UncertainReason: "not reaped"}},
		}}
		srv, _ := wipeServer(t, runner)
		_, err := callWipe(t, srv, payload)
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("err = %v, want INVOCATION_UNCERTAIN", err)
		}
	})

	t.Run("spawn never happened is a deterministic failure", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			preflightMatchedStep(canonical),
			{err: errors.New("exec: no such file")},
		}}
		srv, _ := wipeServer(t, runner)
		_, err := callWipe(t, srv, payload)
		if !errs.Is(err, CodeInvocationFailed) {
			t.Fatalf("err = %v, want INVOCATION_FAILED", err)
		}
	})

	t.Run("probe refusing the absence is UNCERTAIN (effect landed, evidence missing)", func(t *testing.T) {
		for name, step := range map[string]scriptedStep{
			// 不认账 exit 0:blkid 以 exit 0 应答 = 盘上仍有可观察签名——
			// 对擦除读回即"签名仍在",结果不明,绝不折成成功。
			"probe exits zero with signatures": {inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=" + canonical + "\nUUID=old\nTYPE=ext4\n"}},
			"probe exits zero with no export": {inv: Invocation{ExitCode: 0}},
			"probe fails to start":            {err: errors.New("blkid vanished")},
			"probe exits with usage error":    {inv: Invocation{ExitCode: 4}},
			"absent exit but export carries a signature": {inv: Invocation{ExitCode: 2,
				StdoutTail: "DEVNAME=" + canonical + "\nPTTYPE=gpt\n"}},
		} {
			t.Run(name, func(t *testing.T) {
				runner := &scriptedRunner{steps: []scriptedStep{
					preflightMatchedStep(canonical),
					{inv: Invocation{ExitCode: 0}}, // wipefs 成功
					step,
				}}
				srv, _ := wipeServer(t, runner)
				_, err := callWipe(t, srv, payload)
				var e *errs.Error
				if !errors.As(err, &e) || e.Code != CodeInvocationUncertain {
					t.Fatalf("err = %v, want INVOCATION_UNCERTAIN", err)
				}
				if e.Details["reason"] != ReasonPostWipeUnproven {
					t.Fatalf("reason = %q, want %q", e.Details["reason"], ReasonPostWipeUnproven)
				}
			})
		}
	})

	t.Run("gate refusal never reaches the runner", func(t *testing.T) {
		runner := &scriptedRunner{}
		srv, _ := wipeServer(t, runner)
		bad := payload
		bad.MajorMinor = "65:48" // 不是 fixture 世界的身份
		_, err := callWipe(t, srv, bad)
		if !errs.Is(err, CodeHelperGateRefused) {
			t.Fatalf("err = %v, want HELPER_GATE_REFUSED", err)
		}
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)
		if len(runner.plans) != 0 {
			t.Fatalf("a refused wipe must not spawn; runner saw %d plans", len(runner.plans))
		}
	})
}

// TestWipePreflightUUIDMatch 钉写前 FSUUID 匹配腿(naslo-n1wb 裁决 A、
// naslo-lqcj 架构 §5.1 同门):同一设备 rdev/容量/serial 不变(gateBlockTarget
// 全过)而预检后文件系统身份漂移时,helper typed 拒绝且 wipefs 永不启动;
// 匹配、签名缺席、输出歧义、读取失败/超时各腿的拒绝词形钉死。零破坏性
// 效应 = wipefs 计划从未到达 runner(preflight 是只读观察,可先行)。
func TestWipePreflightUUIDMatch(t *testing.T) {
	device := "/dev/block/8:0"
	const canonical = "/dev/sda" // 探针 argv 的内核规范名（blkid 逐字回显它）
	payload := wipePayload(device)
	world := blankWorld(device)
	world.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\nDEVNAME=sda\n"
	world.install(t) // 门全过:拒绝只能来自写前匹配腿,不是物理门

	t.Run("exact match is the only pass-through to wipefs", func(t *testing.T) {
		runner := &scriptedRunner{steps: []scriptedStep{
			// blkid -p 回显被探测的路径:DEVNAME 逐字指目标(naslo-lqcj
			// DEVNAME 自我指认纪律,与 format 族 parseBlkidExport 同款)。
			{inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=" + canonical + "\nUUID=pool-fs\nTYPE=ext4\nLABEL=data\n"}},
			{inv: Invocation{ExitCode: 0}}, // wipefs
			{inv: Invocation{ExitCode: 2}}, // 写后缺席读回
		}}
		srv, _ := wipeServer(t, runner)
		if _, err := callWipe(t, srv, payload); err != nil {
			t.Fatalf("an exact FSUUID match must proceed: %v", err)
		}
		if len(runner.plans) != 3 {
			t.Fatalf("runner saw %d plans, want preflight then the wipe chain", len(runner.plans))
		}
	})

	cases := []struct {
		name   string
		step   scriptedStep
		reason string
	}{
		// 身份腿(WIPE_FSUUID_MISMATCH):同一物理设备,签名身份不是预检身份。
		{"fsuuid drift on the same physical device",
			scriptedStep{inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=" + canonical + "\nUUID=someone-else\nTYPE=xfs\n"}},
			ReasonWipeFSUUIDMismatch},
		{"signature absent (blank disk after the precheck)",
			scriptedStep{inv: Invocation{ExitCode: 2}},
			ReasonWipeFSUUIDMismatch},
		{"signature absent as exit zero with no uuid line",
			scriptedStep{inv: Invocation{ExitCode: 0, StdoutTail: "DEVNAME=" + canonical + "\nPTTYPE=gpt\n"}},
			ReasonWipeFSUUIDMismatch},
		// naslo-lqcj:自我指认行指向别的设备——这份输出证不出是"本目标"
		// 的事实(同 UUID 也不认账,blkid -p 对给定参数逐字回显)。
		{"foreign devname answering for another device",
			scriptedStep{inv: Invocation{ExitCode: 0,
				StdoutTail: "DEVNAME=/dev/sdz\nUUID=pool-fs\nTYPE=ext4\n"}},
			ReasonWipeFSUUIDMismatch},
		{"ambiguous double uuid export",
			scriptedStep{inv: Invocation{ExitCode: 0,
				StdoutTail: "UUID=pool-fs\nUUID=other\n"}},
			ReasonWipeFSUUIDMismatch},
		{"malformed export line",
			scriptedStep{inv: Invocation{ExitCode: 0, StdoutTail: "garbage line\n"}},
			ReasonWipeFSUUIDMismatch},
		{"empty uuid value carries no observable identity",
			scriptedStep{inv: Invocation{ExitCode: 0, StdoutTail: "UUID=\n"}},
			ReasonWipeFSUUIDMismatch},
		// 读取失败/超时腿(STATE_UNREADABLE):判不了 ≠ 可以擦。
		{"preflight fails to start",
			scriptedStep{err: errors.New("blkid vanished")},
			ReasonStateUnreadable},
		{"preflight killed by its declared budget (timeout)",
			scriptedStep{inv: Invocation{Signaled: true, Signal: "killed", Killed: true}},
			ReasonStateUnreadable},
		{"preflight outcome cannot be reaped",
			scriptedStep{inv: Invocation{Uncertain: true, UncertainReason: "not reaped"}},
			ReasonStateUnreadable},
		{"preflight usage error exit",
			scriptedStep{inv: Invocation{ExitCode: 4}},
			ReasonStateUnreadable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &scriptedRunner{steps: []scriptedStep{tc.step}}
			srv, _ := wipeServer(t, runner)
			_, err := callWipe(t, srv, payload)
			assertGateRefusal(t, err, tc.reason)
			// 零破坏性效应:只读 preflight 一支计划到达 runner,wipefs 永不启动。
			if len(runner.plans) != 1 {
				t.Fatalf("runner saw %d plans, want the read-only preflight only (wipefs must not start)", len(runner.plans))
			}
			if fmt.Sprint(runner.plans[0].Args) != fmt.Sprint([]string{"-p", "-o", "export", canonical}) {
				t.Fatalf("the single plan must be the read-only blkid observation, got %v", runner.plans[0].Args)
			}
		})
	}
}

// TestWipeArgvSingleSource（naslo-ff01）：设备身份三腿单源。payload
// Device（生产词形 /dev/block/<major:minor>，符号链接）只作定位输入——
// gate 跟随解析核 rdev；preflight/wipefs/写后 blkid argv 一律由 sysfs
// uevent 派生的内核规范名渲染。红测（修前）：symlink 词形过全门后三腿
// argv 携带调用方原文；逐字 FAIL 见 /tmp/red-ff01.txt。
func TestWipeArgvSingleSource(t *testing.T) {
	ref := "/dev/block/8:0" // 生产销毁链渲染的定位词形（symlink → 真块节点）
	const canonical = "/dev/sda"
	newWorld := func() *worldFixture {
		w := blankWorld(ref)
		delete(w.nodes, ref)
		w.symlinks = map[string]string{ref: canonical}
		w.nodes[canonical] = fakeFileInfo{name: "sda", mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(8, 0)}
		w.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\nDEVNAME=sda\n"
		return w
	}
	wipeEntry := func(t *testing.T) actionEntry {
		t.Helper()
		dir := t.TempDir()
		r := NewRegistry()
		if _, err := r.RegisterWipeFamily(WipeTools{
			ProbeTool: fakeTool(t, dir, "blkid"),
			WipeTool:  fakeTool(t, dir, "wipefs"),
		}); err != nil {
			t.Fatalf("register wipe family: %v", err)
		}
		entry, ok := r.lookup(WipeActionName())
		if !ok {
			t.Fatalf("action %s is not registered", WipeActionName())
		}
		return entry
	}

	t.Run("symlink word form passes the gate on the resolved identity, argv renders the canonical name", func(t *testing.T) {
		newWorld().install(t)
		eff, err := wipeEntry(t).prepare(mustJSON(t, wipePayload(ref)))
		if err != nil {
			t.Fatalf("gate must pass for a symlink ref resolving to the evidenced node (locating input): %v", err)
		}
		if eff.preflight == nil || eff.spawn == nil || eff.probe == nil {
			t.Fatalf("effect = %+v, want preflight+spawn+probe", eff)
		}
		for name, args := range map[string][]string{
			"preflight": eff.preflight.Args,
			"spawn":     eff.spawn.Args,
			"probe":     eff.probe.Args,
		} {
			for _, a := range args {
				if a == ref {
					t.Fatalf("%s argv %v carries the caller word form %q: the three legs must re-render the sysfs canonical name, not re-resolve the caller string (symlink re-targeting races every leg)", name, args, ref)
				}
			}
		}
		if got := eff.preflight.Args; fmt.Sprint(got) != fmt.Sprint([]string{"-p", "-o", "export", canonical}) {
			t.Fatalf("preflight argv = %v, want the canonical kernel name %s", got, canonical)
		}
		if got := eff.spawn.Args; fmt.Sprint(got) != fmt.Sprint([]string{"-a", canonical}) {
			t.Fatalf("wipefs argv = %v, want the canonical kernel name %s (never any -f)", got, canonical)
		}
		if got := eff.probe.Args; fmt.Sprint(got) != fmt.Sprint([]string{"-p", "-o", "export", canonical}) {
			t.Fatalf("probe argv = %v, want the canonical kernel name %s", got, canonical)
		}
	})
	t.Run("uevent unreadable refuses fail-closed with zero spawn (a disk the helper cannot name)", func(t *testing.T) {
		w := newWorld()
		delete(w.sysfs["8:0"], "uevent")
		w.install(t)
		_, err := wipeEntry(t).prepare(mustJSON(t, wipePayload(ref)))
		assertGateRefusal(t, err, ReasonStateUnreadable)
	})
}

// TestParseBlkidUUIDExport 钉写前匹配腿的纯解析:唯一非空 UUID 行是唯一
// 认账形状;零/多 UUID、无形状行、空值行都不认账;DEVNAME(在时)必须
// 自我指认目标(naslo-lqcj,与 format 族 parseBlkidExport 同一证据纪律)。
func TestParseBlkidUUIDExport(t *testing.T) {
	device := "/dev/block/8:0"
	t.Run("single uuid line is the observation", func(t *testing.T) {
		uuid, err := parseBlkidUUIDExport("DEVNAME="+device+"\nUUID=pool-fs\nTYPE=ext4\n", device)
		if err != nil || uuid != "pool-fs" {
			t.Fatalf("uuid = %q err = %v, want pool-fs", uuid, err)
		}
	})
	for name, stdout := range map[string]string{
		"empty export":           "",
		"whitespace-only output": "\n\r\n",
		"no uuid line":           "DEVNAME=" + device + "\nTYPE=ext4\n",
		"double uuid":            "UUID=a\nUUID=b\n",
		"empty uuid value":       "UUID=\n",
		"malformed line":         "garbage line\n",
		"carriage return noise":  "UUID=pool-fs\r\nUUID=other\r\n",
		"foreign devname":        "DEVNAME=/dev/sdz\nUUID=pool-fs\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseBlkidUUIDExport(stdout, device); err == nil {
				t.Fatalf("parse must refuse ambiguous/absent uuid evidence: %q", stdout)
			}
		})
	}
}
