package network

// MTU 写腿(dz8.4 产品词表)的预检/执行/回退钉测:与 apply_dhcp_test.go
// 同一纪律——假 helper caller + 假 Source,结算从不 self-assert:addr 面
// 走 netns 实采 fixture(unshare -rn netns,iproute2 7.2.0;addr 面
// naslo-ez8u 重采 `ip -json addr show` 2026-10-13,明细文本面
// 2026-10-08):
//   - netns-link-addr-mtub/mtua(+route-mtu/-detail-mtua):管理载体世界
//     (dummy9 UP 带 10.9.0.9/24 全局地址——MTU 变更不动地址,管理路径
//     存活锚;b=mtu 1500 / a=mtu 9000,route 面随世界实采)。
//   - netns-link-addr-mtud:down 世界(dummy9 admin DOWN 带全局地址,
//     mtu 9000 设置 exit 0 读回坐实;dev 过滤采集,故无 lo 条目)——
//     「down 接口可设 MTU」的实机事实钉在 fixture 本身,域预检因此
//     没有 UP/DOWN 前置臂。
//
// 实机钉定的词界(unshare -rn netns,iproute2 7.2.0,2026-10-08;原则 9):
//   - mtu 解析上界 INT_MAX:2147483647 受理,2147483648 起逐字
//     `Error: argument "…" is wrong: Invalid "mtu" value` exit 255。
//   - 设备类型专属界:ether(veth 实测)min 68 / max 65535,越界逐字
//     `Error: mtu less than device minimum.` / `greater than device
//     maximum.` exit 2;dummy/lo 报 minmtu 0 / maxmtu 0(=不设限),
//     mtu 0 也受理——「IPv4 最小 68」是 ether 族设备下限,不是全域常数
//     (本仓既有 fixture 的回环 mtu 65536 同样否证全域 65535 上限)。
//     设备专属界不进词表:越界是内核侧观察到的失败终态,执行后强制
//     重观察按「未生效」如实结算(TestApplyMTUKernelRefusalNotEffective)。

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// mtuFixtureSource 是两态 addr 队列的观察源(每轮 ObserveNetwork 消费
// 一件,越界复用末件);route 面随世界实采(直连路由一条,态间不变)。
type mtuFixtureSource struct {
	addrStates []string
	route      string
	calls      int
}

func newMTUFixtureSource(t *testing.T) *mtuFixtureSource {
	t.Helper()
	return &mtuFixtureSource{
		addrStates: []string{
			mustFixture(t, "netns-link-addr-mtub.json"), // 设定前:dummy9 UP mtu 1500
			mustFixture(t, "netns-link-addr-mtua.json"), // 设定后:dummy9 UP mtu 9000
		},
		route: mustFixture(t, "netns-link-route-mtu.json"),
	}
}

func (f *mtuFixtureSource) at(i int) string {
	if i >= len(f.addrStates) {
		i = len(f.addrStates) - 1
	}
	return f.addrStates[i]
}

func (f *mtuFixtureSource) IPAddr(_ context.Context) (string, error) {
	raw := f.at(f.calls)
	f.calls++
	return raw, nil
}

func (f *mtuFixtureSource) IPRoute(context.Context) (string, error) {
	return f.route, nil
}

func (f *mtuFixtureSource) ProcNetDev(context.Context) (string, error) {
	return "", errors.New("proc not served by this fake")
}

// TestParseMTUFixtures:解析面对实采字节的 MTU 断言(观察面已有 mtu 解析
// ——scanLinkAttrs;补的是实采世界的读回值钉测,含明细面 minmtu/maxmtu
// 键按观察噪声跳过、不伤解析,与 down 世界读回 fixture)。
func TestParseMTUFixtures(t *testing.T) {
	before, err := ParseAddrShow(mustFixture(t, "netns-link-addr-mtub.json"))
	if err != nil {
		t.Fatalf("ParseAddrShow(before): %v", err)
	}
	if len(before) != 2 {
		t.Fatalf("before links = %d, want 2 (lo + dummy9)", len(before))
	}
	if before[1].BaseName != "dummy9" || before[1].MTU != 1500 {
		t.Errorf("before dummy9 = name %q mtu %d, want dummy9/1500", before[1].BaseName, before[1].MTU)
	}
	if before[0].MTU != 65536 {
		t.Errorf("before lo mtu = %d, want 65536 (否证全域 65535 上限的实机事实)", before[0].MTU)
	}

	after, err := ParseAddrShow(mustFixture(t, "netns-link-addr-mtua.json"))
	if err != nil {
		t.Fatalf("ParseAddrShow(after): %v", err)
	}
	if len(after) != 2 || after[1].BaseName != "dummy9" || after[1].MTU != 9000 {
		t.Fatalf("after dummy9 = %+v, want dummy9 mtu 9000", after)
	}

	// down 世界:admin DOWN 的 dummy9 上 mtu 9000 读回坐实(实机 exit 0;
	// 域预检没有 UP/DOWN 前置臂的依据)。
	down, err := ParseAddrShow(mustFixture(t, "netns-link-addr-mtud.json"))
	if err != nil {
		t.Fatalf("ParseAddrShow(down world): %v", err)
	}
	if len(down) != 1 || down[0].BaseName != "dummy9" || down[0].MTU != 9000 || down[0].OperState != "DOWN" {
		t.Fatalf("down world = %+v, want dummy9 mtu 9000 state DOWN", down)
	}
	for _, a := range down[0].Addrs {
		if a.Scope == "global" && a.CIDR != "10.9.0.9/24" {
			t.Errorf("down world addr = %q, want 10.9.0.9/24", a.CIDR)
		}
	}

	detail, err := ParseDetailLink(mustFixture(t, "netns-link-detail-mtua.txt"))
	if err != nil {
		t.Fatalf("ParseDetailLink(mtu world): %v (minmtu/maxmtu 键必须按噪声消化)", err)
	}
	if len(detail) != 2 {
		t.Fatalf("detail links = %d, want 2", len(detail))
	}
}

// TestValidateMTUIntentShapes:mtu-set 形状校验表(链路轴内核名收口 +
// 数值轴 1..INT_MAX)。
func TestValidateMTUIntentShapes(t *testing.T) {
	ok := []Intent{
		{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 9000},
		{Kind: IntentKindMTUSet, Link: "d0", MTU: 1},
		{Kind: IntentKindMTUSet, Link: "d0", MTU: 2147483647},
	}
	for _, in := range ok {
		if err := validateIntent(in); err != nil {
			t.Errorf("validateIntent(%+v) = %v, want nil", in, err)
		}
	}
	bad := []struct {
		in    Intent
		field string
	}{
		{Intent{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 0}, "mtu"},
		{Intent{Kind: IntentKindMTUSet, Link: "dummy9", MTU: -1}, "mtu"},
		{Intent{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 2147483648}, "mtu"},
		{Intent{Kind: IntentKindMTUSet, Link: "", MTU: 1500}, "link"},
		{Intent{Kind: IntentKindMTUSet, Link: "eth0@eth1", MTU: 1500}, "link"},
		{Intent{Kind: IntentKindMTUSet, Link: "et/h0", MTU: 1500}, "link"},
	}
	for _, c := range bad {
		err := validateIntent(c.in)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeIntentInvalid {
			t.Errorf("validateIntent(%+v) = %v, want %s", c.in, err, CodeIntentInvalid)
			continue
		}
		if e.Details["field"] != c.field {
			t.Errorf("validateIntent(%+v) field = %q, want %q", c.in, e.Details["field"], c.field)
		}
	}
}

// TestPreviewMTUVerdicts:预检裁决表——链路在册、同值已在、批内双设定
// (一词一动作,无 replace 语义)、放行臂(管理路径存活:MTU 变更不动
// 地址,dummy9 载体的存活路径批后不变)。
func TestPreviewMTUVerdicts(t *testing.T) {
	src := newMTUFixtureSource(t)
	obs, err := ObserveNetwork(context.Background(), src)
	if err != nil {
		t.Fatalf("ObserveNetwork(before): %v", err)
	}

	cases := []struct {
		name       string
		intents    []Intent
		wantIndex  int
		wantReason string
		wantMsg    string // 人读摘要须含的子串(""=不查)
	}{
		{
			name:       "set on unknown link",
			intents:    []Intent{{Kind: IntentKindMTUSet, Link: "noeth0", MTU: 9000}},
			wantReason: ReasonLinkUnknown,
		},
		{
			name:       "set to the observed value (already present)",
			intents:    []Intent{{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 1500}},
			wantReason: ReasonAlreadyPresent,
		},
		{
			name: "batch double-set same value",
			intents: []Intent{
				{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 9000},
				{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 9000},
			},
			wantIndex:  1,
			wantReason: ReasonAlreadyPresent,
		},
		{
			name: "batch double-set different values (no replace semantics)",
			intents: []Intent{
				{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 9000},
				{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 1400},
			},
			wantIndex:  1,
			wantReason: ReasonAlreadyPresent,
			wantMsg:    "no replace semantics, split the batch",
		},
		{
			name:       "set 9000 on the 1500 world passes (path survives)",
			intents:    []Intent{{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 9000}},
			wantReason: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			preview, err := PreviewApply(obs, c.intents)
			if err != nil {
				t.Fatalf("PreviewApply: %v", err)
			}
			v := preview.Intents[c.wantIndex]
			if c.wantReason == "" {
				if v.Status != VerdictOK {
					t.Errorf("verdict = %s/%s/%s, want OK", v.Status, v.Reason, v.Message)
				}
				if !preview.Survives {
					t.Errorf("mtu change must not touch the management path (paths=%v)", preview.SurvivingPaths)
				}
				return
			}
			if v.Status != VerdictRefused || v.Reason != c.wantReason {
				t.Errorf("verdict = %s/%s, want REFUSED/%s", v.Status, v.Reason, c.wantReason)
			}
			if !preview.Blocked {
				t.Errorf("preview with a refusal must be Blocked")
			}
			if c.wantMsg != "" && !strings.Contains(v.Message, c.wantMsg) {
				t.Errorf("message = %q, want substring %q", v.Message, c.wantMsg)
			}
		})
	}
}

// TestApplyMTUSetHappy:一词一动作(helper network.link.mtu,payload 逐
// 字)+ 强制重观察结算(after 态 fixture 的 mtu 9000 是唯一证据);基线
// 重验 + 结算恰两轮观察。
func TestApplyMTUSetHappy(t *testing.T) {
	src := newMTUFixtureSource(t)
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	plan := planOf([]Intent{{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 9000}})
	receipt, err := a.Apply(context.Background(), plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if receipt.PlanDigest != plan.PlanDigest {
		t.Error("receipt digest mismatch")
	}
	if len(caller.calls) != 1 {
		t.Fatalf("helper calls = %d, want 1 (一词一动作)", len(caller.calls))
	}
	if caller.calls[0].action != helper.ActionLinkMTU {
		t.Errorf("call action = %s, want %s", caller.calls[0].action, helper.ActionLinkMTU)
	}
	if want := `{"dev":"dummy9","mtu":9000}`; string(caller.calls[0].payload) != want {
		t.Errorf("payload = %s, want %s", caller.calls[0].payload, want)
	}
	if src.calls != 2 {
		t.Errorf("observation rounds = %d, want 2 (baseline + settle)", src.calls)
	}
}

// TestApplyMTUKernelRefusalNotEffective:内核对设备专属界越界是确定性
// 拒绝(ether max 65535,exit 2 实机钉定)——helper 结局错误不折成功,
// 强制重观察证明 MTU 未变,如实 NotEffective;零重试(恰好一次呼叫)。
func TestApplyMTUKernelRefusalNotEffective(t *testing.T) {
	src := &mtuFixtureSource{addrStates: []string{mustFixture(t, "netns-link-addr-mtub.json")}} // 恒 before 世界
	caller := &fakeCaller{script: []error{errors.New("helper: invocation failed (exit 2)")}}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	_, err = a.Apply(context.Background(), planOf([]Intent{{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 9999}}))
	wantCode(t, err, CodeApplyBlocked, ReasonIntentNotEffective)
	if len(caller.calls) != 1 {
		t.Errorf("helper calls = %d, want 1 (确定性失败不重试,纪律 6)", len(caller.calls))
	}
}

// TestInvertMTUPlan:反演 = 改回 before 观察证明的值(1500);回退产物
// 是裸 ip 单命令(与 DHCP 的编排词不同,可逐行人审计),行拼写与 helper
// 渲染函数同源逐字。
func TestInvertMTUPlan(t *testing.T) {
	src := newMTUFixtureSource(t)
	before, err := ObserveNetwork(context.Background(), src)
	if err != nil {
		t.Fatalf("ObserveNetwork(before): %v", err)
	}
	plan := planOf([]Intent{{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 9000}})
	inverted, err := InvertPlan(plan, before)
	if err != nil {
		t.Fatalf("InvertPlan: %v", err)
	}
	if len(inverted) != 1 || inverted[0] != (Intent{Kind: IntentKindMTUSet, Link: "dummy9", MTU: 1500}) {
		t.Fatalf("inverted = %+v, want mtu-set dummy9 1500", inverted)
	}
	script, err := RenderRollbackScript(plan, before, time.Date(2026, 10, 8, 2, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("RenderRollbackScript: %v", err)
	}
	if !strings.Contains(script, "\nip link set dev dummy9 mtu 1500\n") {
		t.Errorf("rollback script must carry the verbatim ip line, got:\n%s", script)
	}
}

// TestInvertMTUAnchorMissing:before 观察里没有该链路 = 无可证恢复依据,
// 拒绝产出回退(RollbackAnchorMissing 同族,不锚定计划的乐观假设)。
func TestInvertMTUAnchorMissing(t *testing.T) {
	src := newMTUFixtureSource(t)
	before, err := ObserveNetwork(context.Background(), src)
	if err != nil {
		t.Fatalf("ObserveNetwork(before): %v", err)
	}
	_, err = InvertPlan(planOf([]Intent{{Kind: IntentKindMTUSet, Link: "noeth0", MTU: 9000}}), before)
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)
}
