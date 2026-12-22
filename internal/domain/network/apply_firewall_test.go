package network

// 防火墙写腿(批 2)的预检/执行/回退钉测:与 apply_link_test.go 同一
// 纪律——假 helper caller + 假 Source,结算从不 self-assert:重观察一律
// 走真实 nft -a 输出 fixture(testdata/netns-nft-ruleset-*.txt,本地
// netns 逐字节采集,2026-10-07;状态序列:无 naslo 表 → 表+链 → 表+链
// +规则,采集脚本见各 fixture)。世界量:addr/detail/route 面静态
// (linkFixtures 的 A 态,存量管理路径在册),只有 nft 台账逐轮推进。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// fwApplySource 是 nft 台账逐轮推进的假源:addr/detail/route 静态(A 态
// 世界,管理路径 dummy9 在册),nft 每轮 ObserveNetwork 消耗一条(越界
// 复用最后一条)。
type fwApplySource struct {
	nftStates []string
	route     string
	addr      string // addr/detail 面静态(A 态世界,管理路径 dummy9 在册)
	detail    string
	calls     int
}

func newFwApplySource(t *testing.T, nftStates ...string) *fwApplySource {
	t.Helper()
	return &fwApplySource{
		nftStates: nftStates,
		route:     mustFixtureRoute(t),
		addr:      mustFixture(t, "netns-link-addr-show.json"),
		detail:    mustFixture(t, "netns-link-detail.txt"),
	}
}

func (f *fwApplySource) round() int {
	// 每轮 ObserveNetwork 恰好一次 IPAddr 增量:第 N 轮观察读第 N 件
	// nft 状态(0 基;越界钳到末件——结算复用末态世界)。
	i := f.calls - 1
	if i < 0 {
		i = 0
	}
	if i >= len(f.nftStates) {
		i = len(f.nftStates) - 1
	}
	return i
}

func (f *fwApplySource) IPAddr(_ context.Context) (string, error) {
	f.calls++ // ObserveNetwork 每轮先取 addr 源
	return f.addr, nil
}

func (f *fwApplySource) IPDetailLink(context.Context) (string, error) {
	return f.detail, nil
}

func (f *fwApplySource) IPRoute(context.Context) (string, error) {
	return f.route, nil
}

func (f *fwApplySource) ProcNetDev(context.Context) (string, error) {
	return "", errors.New("proc not served by this fake")
}

func (f *fwApplySource) NftRuleset(_ context.Context) (string, error) {
	if f.calls == 0 {
		return "", errors.New("nft read before any round")
	}
	return f.nftStates[f.round()], nil
}

// observeFw 是一轮完整观察(推进轮次;测试编排外的轮次由 ObserveNetwork
// 经 IPAddr 推进)。
func (f *fwApplySource) observeFw(t *testing.T) Observation {
	t.Helper()
	obs, err := ObserveNetwork(context.Background(), f)
	if err != nil {
		t.Fatalf("ObserveNetwork(round %d): %v", f.calls, err)
	}
	return obs
}

// fwAddIntent 是操作员提交形的铸造意图(与 api NetworkIntentSpec 的
// rule 轴同域拼写)。
func fwAddIntent() Intent {
	return Intent{Kind: IntentKindFirewallRuleAdd, Rule: &FirewallRule{
		ID: "fw-smb-1", Direction: "in", Action: "accept", Proto: "tcp", Port: "8000",
	}}
}

// TestApplyFirewallAddHappy:铸造经 helper fw.add 落地,结算读重观察
// 台账(ID 在场 = 锚;句柄无关);bootstrap 在表/链已在场时零呼叫。
func TestApplyFirewallAddHappy(t *testing.T) {
	src := newFwApplySource(t,
		mustFixture(t, "netns-nft-ruleset-fw-empty.txt"),
		mustFixture(t, "netns-nft-ruleset-fw-added.txt"),
	)
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	plan := planOf([]Intent{fwAddIntent()})
	receipt, err := a.Apply(context.Background(), plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if receipt.PlanDigest != plan.PlanDigest {
		t.Error("receipt digest mismatch")
	}
	if len(caller.calls) != 1 {
		t.Fatalf("helper calls = %d, want 1 (infra present: zero bootstrap calls)", len(caller.calls))
	}
	if caller.calls[0].action != helper.ActionFwAdd {
		t.Errorf("action = %s, want %s", caller.calls[0].action, helper.ActionFwAdd)
	}
	raw, _ := json.Marshal(helper.FwAddPayload{
		Chain: "input", ID: "fw-smb-1", Action: "accept", Proto: "tcp", Port: "8000",
	})
	if string(caller.calls[0].payload) != string(raw) {
		t.Errorf("payload = %s, want %s", caller.calls[0].payload, raw)
	}
	if src.calls != 2 {
		t.Errorf("observation rounds = %d, want 2 (baseline + settle)", src.calls)
	}

	// 结算锚实采:added 态台账的 naslo:fw-smb-1 凭证支撑本意图。
	obs := src.observeFw(t)
	if !intentHolds(obs, fwAddIntent()) {
		t.Error("added-state ledger must settle the add intent")
	}
	if intentHolds(obs, Intent{Kind: IntentKindFirewallRuleRemove, RuleID: "fw-smb-1"}) {
		t.Error("presence must not settle a remove intent")
	}
}

// TestApplyFirewallAddWithBootstrap:台账里没有 naslo 表 → 编排先发
// 幂等 bootstrap(表;链随表在下一轮观察已在场,零多余呼叫),每件独立
// 重观察结算,然后铸造。
func TestApplyFirewallAddWithBootstrap(t *testing.T) {
	src := newFwApplySource(t,
		mustFixture(t, "netns-nft-ruleset.txt"),          // 轮 1:无 naslo 表(naslo_svc 外部表并存)
		mustFixture(t, "netns-nft-ruleset-fw-empty.txt"), // 轮 2+:表+链在册
		mustFixture(t, "netns-nft-ruleset-fw-added.txt"),
	)
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	if _, err = a.Apply(context.Background(), planOf([]Intent{fwAddIntent()})); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(caller.calls) != 2 {
		for i, c := range caller.calls {
			t.Logf("call %d: %s %s", i, c.action, c.payload)
		}
		t.Fatalf("helper calls = %d, want 2 (init table + add)", len(caller.calls))
	}
	if caller.calls[0].action != helper.ActionFwInit {
		t.Errorf("call 0 = %s, want %s", caller.calls[0].action, helper.ActionFwInit)
	}
	raw, _ := json.Marshal(helper.FwInitPayload{Object: "table"})
	if string(caller.calls[0].payload) != string(raw) {
		t.Errorf("init payload = %s, want %s", caller.calls[0].payload, raw)
	}
	if caller.calls[1].action != helper.ActionFwAdd {
		t.Errorf("call 1 = %s, want %s", caller.calls[1].action, helper.ActionFwAdd)
	}
	if src.calls != 3 {
		t.Errorf("observation rounds = %d, want 3 (baseline + bootstrap settle + settle)", src.calls)
	}
}

// TestApplyFirewallDelHappy:按 ID 删除,句柄在渲染时点从观察台账解析
// (fw-added 态里 fw-smb-1 的句柄是 3,实采字节);结算 = 台账 ID 缺席。
func TestApplyFirewallDelHappy(t *testing.T) {
	src := newFwApplySource(t,
		mustFixture(t, "netns-nft-ruleset-fw-added.txt"),
		mustFixture(t, "netns-nft-ruleset-fw-empty.txt"),
	)
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	del := Intent{Kind: IntentKindFirewallRuleRemove, RuleID: "fw-smb-1"}
	if _, err = a.Apply(context.Background(), planOf([]Intent{del})); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(caller.calls) != 1 || caller.calls[0].action != helper.ActionFwDel {
		t.Fatalf("calls = %+v, want one fw.del", caller.calls)
	}
	raw, _ := json.Marshal(helper.FwDelPayload{Chain: "input", Handle: "3"})
	if string(caller.calls[0].payload) != string(raw) {
		t.Errorf("payload = %s, want %s (handle resolved from the ledger)", caller.calls[0].payload, raw)
	}
}

// TestPreviewFirewallRefusals:预检拒绝逐 token(台账归属闸 + 证据闸,
// 全部真实台账取证)。
func TestPreviewFirewallRefusals(t *testing.T) {
	src := newFwApplySource(t, mustFixture(t, "netns-nft-ruleset-attributed.txt"))
	obs := src.observeFw(t)

	armed := []struct {
		name    string
		intents []Intent
		want    string
	}{
		{
			"dup add (managed exists)",
			[]Intent{{Kind: IntentKindFirewallRuleAdd, Rule: &FirewallRule{
				ID: "fw-smb-1", Direction: "in", Action: "accept", Proto: "udp", Port: "53",
			}}},
			ReasonAlreadyPresent,
		},
		// (外部复合标识的碰撞臂不在此表:ID 凭证词形门 [a-z0-9-] 使
		// 提交面根本表达不出含 '/' ':' 的复合 ID——注入防御在词形门闭合,
		// 台账碰撞检查是纵深防御的第二层。)
		// (外部复合标识的两个"删除外部规则"臂移到 TestFirewallExternalRuleUnaddressable:
		// ID 凭证词形门使提交面根本表达不出含 '/' ':' 的复合 ID——外部
		// 规则在操作员词汇里不可寻址,红线的第一层闸就在词形门;台账
		// 归属闸 PlanFirewallChange 是纵深第二层。)
		{
			"del unknown id (no evidence it is ours)",
			[]Intent{{Kind: IntentKindFirewallRuleRemove, RuleID: "fw-never-existed"}},
			ReasonExternalRuleUnsafe,
		},
		{
			"add then del same id (order discipline: split the batch)",
			[]Intent{
				{Kind: IntentKindFirewallRuleAdd, Rule: &FirewallRule{
					ID: "fw-new-1", Direction: "in", Action: "accept", Proto: "any",
				}},
				{Kind: IntentKindFirewallRuleRemove, RuleID: "fw-new-1"},
			},
			ReasonExternalRuleUnsafe,
		},
	}
	for _, arm := range armed {
		preview, err := PreviewApply(obs, arm.intents)
		if err != nil {
			t.Fatalf("%s: PreviewApply: %v", arm.name, err)
		}
		found := false
		for _, v := range preview.Intents {
			if v.Status == VerdictRefused && v.Reason == arm.want {
				found = true
			}
		}
		if !found || !preview.Blocked {
			t.Errorf("%s: preview = %+v blocked=%v, want %s refusal", arm.name, preview.Intents, preview.Blocked, arm.want)
		}
	}

	// 证据闸:源不实现枚举面(无 nft 宿主形态)→ 写腿整体不可用
	// (纪律 7 的能力缺席语义,与纪律 5 的证据缺口同闸)。
	plain := &plainLinkSource{addr: mustFixture(t, "netns-link-addr-show.json"), route: mustFixtureRoute(t)}
	obsNoFw, err := ObserveNetwork(context.Background(), plain)
	if err != nil {
		t.Fatalf("ObserveNetwork(plain): %v", err)
	}
	preview, err := PreviewApply(obsNoFw, []Intent{fwAddIntent()})
	if err != nil {
		t.Fatalf("PreviewApply(no ledger): %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonEvidenceIncomplete {
		t.Fatalf("no-ledger verdict = %+v, want %s", preview.Intents[0], ReasonEvidenceIncomplete)
	}
}

// plainLinkSource 只实现必填端口 + 明细面缺席的形态(枚举面缺席 = 无
// nft 宿主的能力形状)。
type plainLinkSource struct{ addr, route string }

func (s plainLinkSource) IPAddr(context.Context) (string, error)  { return s.addr, nil }
func (s plainLinkSource) IPRoute(context.Context) (string, error) { return s.route, nil }
func (plainLinkSource) ProcNetDev(context.Context) (string, error) {
	return "", errors.New("proc not served")
}

// TestFirewallExternalRuleUnaddressable:外部规则在操作员词汇里不可寻
// 址——ID 凭证词形 [a-z0-9-] 使含 '/' ':' 的台账复合标识在提交面 422
// (红线的第一层闸;注释凭证 naslo: 前缀是 managed 的唯一可表达词形,
// 外部规则永不进入删除路径)。
func TestFirewallExternalRuleUnaddressable(t *testing.T) {
	for _, id := range []string{
		"ip/filter/forward#handle-2", // 外部表的台账复合标识
		"inet/naslo/input#handle-4",  // 本表内无凭证规则(未归属=external)
	} {
		err := validateIntent(Intent{Kind: IntentKindFirewallRuleRemove, RuleID: id})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeIntentInvalid {
			t.Errorf("external id %q: err = %v, want %s (unaddressable by the operator vocabulary)", id, err, CodeIntentInvalid)
		}
	}
}

// TestInvertFirewallPlan:回退反演——删的反演从台账取回规则原文重铸
// (凭证随字节恢复,脚本逐词可审计);铸的反演=删除,但句柄不存在于
// 变更前(实机钉定:nft 删除只认 handle),脚本车拒绝产出(typed,-helper
// 介导定时车是 dz8.2 接缝),操作员知情选择。
func TestInvertFirewallPlan(t *testing.T) {
	src := newFwApplySource(t, mustFixture(t, "netns-nft-ruleset-fw-added.txt"))
	before := src.observeFw(t)

	// 删 → 重铸:反演意图携带台账原文;脚本行是 nft 命令。
	inverted, err := InvertPlan(planOf([]Intent{{Kind: IntentKindFirewallRuleRemove, RuleID: "fw-smb-1"}}), before)
	if err != nil {
		t.Fatalf("InvertPlan: %v", err)
	}
	if len(inverted) != 1 || inverted[0].Kind != IntentKindFirewallRuleAdd ||
		inverted[0].RuleID != "fw-smb-1" || inverted[0].Rule == nil ||
		inverted[0].Rule.Direction != "in" {
		t.Fatalf("inverted = %+v, want fw-rule-add re-mint of fw-smb-1", inverted)
	}
	wantSpec := `tcp dport 8000 accept comment "naslo:fw-smb-1"`
	if inverted[0].RuleSpec != wantSpec {
		t.Errorf("ruleSpec = %q, want %q (verbatim ledger bytes)", inverted[0].RuleSpec, wantSpec)
	}
	script, err := RenderRollbackScript(planOf([]Intent{{Kind: IntentKindFirewallRuleRemove, RuleID: "fw-smb-1"}}), before, time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("RenderRollbackScript: %v", err)
	}
	wantLine := `nft add rule inet naslo input tcp dport 8000 accept comment "naslo:fw-smb-1"`
	if !strings.Contains(script, wantLine) {
		t.Errorf("rollback script missing %q:\n%s", wantLine, script)
	}

	// 铸 → 删:反演可证(before 缺席 = 删除事实成立),但回退脚本拒绝
	// 产出(句柄不存在于变更前;helper 介导定时车 = dz8.2 接缝)。
	empty := newFwApplySource(t, mustFixture(t, "netns-nft-ruleset-fw-empty.txt"))
	emptyBefore := empty.observeFw(t)
	addPlan := planOf([]Intent{fwAddIntent()})
	inverted, err = InvertPlan(addPlan, emptyBefore)
	if err != nil {
		t.Fatalf("InvertPlan(add): %v", err)
	}
	if len(inverted) != 1 || inverted[0].Kind != IntentKindFirewallRuleRemove || inverted[0].RuleID != "fw-smb-1" {
		t.Fatalf("inverted(add) = %+v, want fw-rule-del fw-smb-1", inverted)
	}
	_, err = RenderRollbackScript(addPlan, emptyBefore, time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC))
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)
}

// TestValidateFirewallIntentShapes:提交形校验(证据轴不携带/RuleSpec
// 提交面禁令/凭证词形/语义轴单点)。
func TestValidateFirewallIntentShapes(t *testing.T) {
	ok := []Intent{
		fwAddIntent(),
		{Kind: IntentKindFirewallRuleRemove, RuleID: "fw-smb-1"},
	}
	for _, in := range ok {
		if err := validateIntent(in); err != nil {
			t.Errorf("validateIntent(%+v) = %v, want nil", in, err)
		}
	}
	bad := []Intent{
		{Kind: IntentKindFirewallRuleAdd},
		{Kind: IntentKindFirewallRuleAdd, Rule: &FirewallRule{ID: "fw x", Direction: "in", Action: "accept", Proto: "any"}},
		{Kind: IntentKindFirewallRuleAdd, Rule: &FirewallRule{ID: "fw-smb-1", Direction: "in", Action: "accept", Proto: "any", Port: "80"}},
		{Kind: IntentKindFirewallRuleAdd, Rule: &FirewallRule{ID: "fw-smb-1", Direction: "sideways", Action: "accept", Proto: "any"}},
		{Kind: IntentKindFirewallRuleAdd, Rule: &FirewallRule{ID: "fw-smb-1", Direction: "in", Action: "accept", Proto: "any", Origin: "external"}},
		{Kind: IntentKindFirewallRuleAdd, Rule: &FirewallRule{ID: "fw-smb-1", Direction: "in", Action: "accept", Proto: "any"}, RuleSpec: "tcp accept"},
		{Kind: IntentKindFirewallRuleRemove},
		{Kind: IntentKindFirewallRuleRemove, RuleID: "fw:x"},
		{Kind: IntentKindFirewallRuleRemove, RuleID: "fw-smb-1", RuleSpec: "tcp accept"},
	}
	for _, in := range bad {
		err := validateIntent(in)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeIntentInvalid {
			t.Errorf("validateIntent(%+v) = %v, want %s", in, err, CodeIntentInvalid)
		}
	}
}
