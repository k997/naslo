package network

// 链路意图(Bond/VLAN/Bridge)的预检/执行/回退钉测(naslo-dz8.1 续作
// 腿):与 apply_test.go 同一纪律——假 helper caller + 假 Source,结算
// 从不 self-assert:重观察一律走真实 ip 输出 fixture(testdata/netns-
// link-addr-*:unshare -rn netns 内 iproute2-7.2.0 `ip -json addr show`
// 逐字节采集,naslo-ez8u 重采 2026-10-13;testdata/netns-link-detail-*:
// `ip -d link show` 文本面 2026-10-07 采集,明细词形不在本票迁移范围;
// 世界=A 态净拓扑+bond1/dummy8 收编/vlan/bridge 的六态序列,采集序列
// 见各 fixture 与 observe_link.go 头注)。

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// ---- 假件:addr+detail 双面队列的观察源(链路意图的决策与结算读两
// 面);route 面是静态世界(净拓扑的两条 kernel 路由,态间不变)。

type linkPair struct{ addr, detail string }

type linkFixtureSource struct {
	fixtures  []linkPair // 每轮 ObserveNetwork 消耗一条(越界复用最后一条)
	route     string     // route 面:静态世界(态间不变)
	calls     int
	cur       int   // 当前轮下标(IPAddr 取定,IPDetailLink 复用——同轮同世界)
	detailErr error // 非 nil:detail 面从第一轮起源失败
}

// linkFixtures 是 A→F 六态的 addr+detail 对(采集序列:净拓扑 → +bond1
// → dummy8 收编 → +bond1.50 → +br9(stp on) → bond1.50 收编 br9)。
func linkFixtures(t *testing.T) []linkPair {
	t.Helper()
	return []linkPair{
		{mustFixture(t, "netns-link-addr-show.json"), mustFixture(t, "netns-link-detail.txt")},    // A:净拓扑
		{mustFixture(t, "netns-link-addr-b1.json"), mustFixture(t, "netns-link-detail-b1.txt")},   // B:+bond1
		{mustFixture(t, "netns-link-addr-m1.json"), mustFixture(t, "netns-link-detail-m1.txt")},   // C:dummy8→bond1
		{mustFixture(t, "netns-link-addr-v50.json"), mustFixture(t, "netns-link-detail-v50.txt")}, // D:+bond1.50
		{mustFixture(t, "netns-link-addr-e9.json"), mustFixture(t, "netns-link-detail-e9.txt")},   // E:+br9(stp on)
		{mustFixture(t, "netns-link-addr-f9.json"), mustFixture(t, "netns-link-detail-f9.txt")},   // F:bond1.50→br9
	}
}

// newLinkFixtureSource 构造 A→F 六态源(route 面是静态世界)。
func newLinkFixtureSource(t *testing.T) *linkFixtureSource {
	t.Helper()
	return &linkFixtureSource{fixtures: linkFixtures(t), route: mustFixture(t, "netns-link-route.json")}
}

func (f *linkFixtureSource) IPAddr(_ context.Context) (string, error) {
	f.cur = f.clamp(f.calls)
	f.calls++ // ObserveNetwork 每轮先取 addr 源
	return f.fixtures[f.cur].addr, nil
}

func (f *linkFixtureSource) IPDetailLink(context.Context) (string, error) {
	if f.detailErr != nil {
		return "", f.detailErr
	}
	// 同轮同世界:detail 与 addr 读同一下标(修前红:旧 round() 让 detail
	// 比 addr 领先一轮,六态序列因键值事实跨态不变侥幸通过,m1→p1 的
	// 单意图结算队列在基线就读到 p1 明细,批前世界失真——bond-primary
	// 结算钉测因此红了才修)。
	return f.fixtures[f.cur].detail, nil
}

func (f *linkFixtureSource) IPRoute(context.Context) (string, error) {
	return f.route, nil
}

func (f *linkFixtureSource) ProcNetDev(context.Context) (string, error) {
	return "", errors.New("proc not served by this fake")
}

func (f *linkFixtureSource) clamp(i int) int {
	if i >= len(f.fixtures) {
		return len(f.fixtures) - 1
	}
	return i
}

// observe 是一轮完整观察(推进轮次;测试编排外的轮次由 ObserveNetwork
// 经 IPAddr 推进)。
func (f *linkFixtureSource) observe(t *testing.T) Observation {
	t.Helper()
	obs, err := ObserveNetwork(context.Background(), f)
	if err != nil {
		t.Fatalf("ObserveNetwork(round %d): %v", f.calls, err)
	}
	return obs
}

// linkHappyBatch 是五意图组合批(与 linkFixtures 的 A→F 态序列逐条对应)。
func linkHappyBatch() []Intent {
	return []Intent{
		{Kind: IntentKindBondCreate, Link: "bond1"},
		{Kind: IntentKindLinkMaster, Link: "dummy8", Parent: "bond1"},
		{Kind: IntentKindVLANCreate, Link: "bond1.50", Parent: "bond1", VlanID: 50},
		{Kind: IntentKindBridgeCreate, Link: "br9", STP: "on"},
		{Kind: IntentKindLinkMaster, Link: "bond1.50", Parent: "br9"},
	}
}

// TestPreviewLinkBatchHappy:五意图组合批在 A 态观察上全部放行,管理路径
// (dummy9 不触及)存活;批内世界(创建→收编→子接口→再收编)按序取证。
func TestPreviewLinkBatchHappy(t *testing.T) {
	src := &linkFixtureSource{fixtures: linkFixtures(t)}
	obs := src.observe(t)
	preview, err := PreviewApply(obs, linkHappyBatch())
	if err != nil {
		t.Fatalf("PreviewApply: %v", err)
	}
	if preview.Blocked {
		t.Fatalf("preview blocked: %+v", preview.Intents)
	}
	if !preview.Survives {
		t.Fatal("management path on dummy9 must survive the batch")
	}
	for _, v := range preview.Intents {
		if v.Status != VerdictOK {
			t.Errorf("intent %d (%s): %s %s", v.Index, v.Kind, v.Status, v.Reason)
		}
	}
}

// TestPreviewLinkRefusals:预检拒绝逐 token 钉死(全部真实观察取证)。
func TestPreviewLinkRefusals(t *testing.T) {
	src := &linkFixtureSource{fixtures: linkFixtures(t)}
	obs := src.observe(t)

	cases := []struct {
		name   string
		intent Intent
		want   string
	}{
		{"existing device", Intent{Kind: IntentKindBondCreate, Link: "bond0"}, ReasonAlreadyPresent},
		{"existing by base name", Intent{Kind: IntentKindBridgeCreate, Link: "veth0"}, ReasonAlreadyPresent},
		{"vlan parent missing", Intent{Kind: IntentKindVLANCreate, Link: "eth0.9", Parent: "nosuch", VlanID: 9}, ReasonLinkUnknown},
		{"remove absent", Intent{Kind: IntentKindLinkRemove, Link: "bond7"}, ReasonNotPresent},
		{"member enslaved elsewhere", Intent{Kind: IntentKindLinkMaster, Link: "eth0", Parent: "br0"}, ReasonEnslavedElsewhere},
		{"master missing", Intent{Kind: IntentKindLinkMaster, Link: "dummy9", Parent: "nobond"}, ReasonLinkUnknown},
		{"unmaster never enslaved", Intent{Kind: IntentKindLinkUnmaster, Link: "dummy9"}, ReasonNotPresent},
		{"duplicate in batch", Intent{Kind: IntentKindBondCreate, Link: "bond1"}, ReasonAlreadyPresent},
	}
	for _, c := range cases {
		intents := []Intent{c.intent}
		if c.name == "duplicate in batch" {
			intents = []Intent{linkHappyBatch()[0], c.intent}
		}
		preview, err := PreviewApply(obs, intents)
		if err != nil {
			t.Fatalf("%s: PreviewApply: %v", c.name, err)
		}
		if !preview.Blocked {
			t.Errorf("%s: want refusal, got %+v", c.name, preview.Intents)
			continue
		}
		found := false
		for _, v := range preview.Intents {
			if v.Reason == c.want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: reason = %+v, want %s", c.name, preview.Intents, c.want)
		}
	}
}

// TestPreviewLinkCreateNeedsDetailPlane:明细面缺席时创建意图被残缺证据
// 拒绝——「设备不存在」不可证(纪律 5,不把未知读成缺席)。非创建类
// 意图(删除/收编)的取证在 addr 面,不受明细面缺席影响。
func TestPreviewLinkCreateNeedsDetailPlane(t *testing.T) {
	src := &linkFixtureSource{fixtures: linkFixtures(t), route: mustFixtureRoute(t), detailErr: errors.New("ip -d link show: gone")}
	obs, err := ObserveNetwork(context.Background(), src)
	if err != nil {
		t.Fatalf("ObserveNetwork: %v", err)
	}
	if obs.HaveLinkDetail {
		t.Fatal("detail plane must be absent for this arm")
	}
	preview, err := PreviewApply(obs, []Intent{{Kind: IntentKindBondCreate, Link: "bond1"}})
	if err != nil {
		t.Fatalf("PreviewApply: %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonEvidenceIncomplete {
		t.Fatalf("verdict = %+v blocked=%v, want %s refusal", preview.Intents[0], preview.Blocked, ReasonEvidenceIncomplete)
	}
	preview, err = PreviewApply(obs, []Intent{{Kind: IntentKindLinkRemove, Link: "bond7"}})
	if err != nil {
		t.Fatalf("PreviewApply(remove): %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonNotPresent {
		t.Errorf("remove verdict = %+v, want NotPresent refusal on the addr plane alone", preview.Intents[0])
	}
}

// TestPreviewLinkMasterKillsLastAdminPath:把唯一管理路径载体(dummy9)
// 收编进 bond = 投影后无存活路径,整批拒绝(存活预检)。成员按 quirk
// 预检的要求先 admin down(收编前世界),存活簿独立裁决锁死。
func TestPreviewLinkMasterKillsLastAdminPath(t *testing.T) {
	src := &linkFixtureSource{fixtures: linkFixtures(t)}
	obs := src.observe(t)
	for i := range obs.Links {
		if obs.Links[i].BaseName == "dummy9" {
			obs.Links[i].Flags = []string{"BROADCAST", "NOARP"}
			obs.Links[i].OperState = "DOWN"
		}
	}
	preview, err := PreviewApply(obs, []Intent{{Kind: IntentKindLinkMaster, Link: "dummy9", Parent: "bond0"}})
	if err != nil {
		t.Fatalf("PreviewApply: %v", err)
	}
	// 存活预检失败是整批拒绝(不给单条裁决加注——round-1 语义):断言
	// Blocked + 无存活路径。
	if !preview.Blocked || preview.Survives {
		t.Fatalf("preview = %+v, want blocked with no surviving paths", preview)
	}
}

// mustFixtureRoute 是 route 面静态 fixture(字段构造用)。
func mustFixtureRoute(t *testing.T) string {
	t.Helper()
	return mustFixture(t, "netns-link-route.json")
}

// TestApplyLinkBatchSettlesByReobservation:组合批逐条执行、逐条重观察
// 确认;bond 模式缺省词归一(balance-rr)进 payload 与结算同域。
func TestApplyLinkBatchSettlesByReobservation(t *testing.T) {
	src := newLinkFixtureSource(t)
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}

	plan := planOf(linkHappyBatch())
	receipt, err := a.Apply(context.Background(), plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if receipt.PlanDigest != plan.PlanDigest {
		t.Error("receipt digest mismatch")
	}
	if len(caller.calls) != 5 {
		t.Fatalf("helper calls = %d, want 5", len(caller.calls))
	}
	want := []struct {
		action  string
		payload any
	}{
		{helper.ActionLinkAdd, helper.LinkPayload{Name: "bond1", Kind: "bond", Mode: "balance-rr"}},
		{helper.ActionLinkMaster, helper.LinkMasterPayload{Dev: "dummy8", Master: "bond1"}},
		{helper.ActionLinkAdd, helper.LinkPayload{Name: "bond1.50", Kind: "vlan", Parent: "bond1", VlanID: 50}},
		{helper.ActionLinkAdd, helper.LinkPayload{Name: "br9", Kind: "bridge", STP: "on"}},
		{helper.ActionLinkMaster, helper.LinkMasterPayload{Dev: "bond1.50", Master: "br9"}},
	}
	for i, w := range want {
		if caller.calls[i].action != w.action {
			t.Errorf("call %d action = %s, want %s", i, caller.calls[i].action, w.action)
		}
		raw, _ := json.Marshal(w.payload)
		if string(caller.calls[i].payload) != string(raw) {
			t.Errorf("call %d payload = %s, want %s", i, caller.calls[i].payload, raw)
		}
	}
	if src.calls != 6 {
		t.Errorf("observation rounds = %d, want 6 (baseline + one per intent)", src.calls)
	}
}

// TestApplyLinkSettleUncertainWithoutDetail:明细面在执行后失效 = 创建
// 意图不可结算(UNCERTAIN),不把未知读成失败或成功。
func TestApplyLinkSettleUncertainWithoutDetail(t *testing.T) {
	src := &detailFailAfterFirst{linkFixtureSource: *newLinkFixtureSource(t)}
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}

	_, err = a.Apply(context.Background(), planOf([]Intent{{Kind: IntentKindBondCreate, Link: "bond1"}}))
	e := wantCode(t, err, errs.CodeOperationUncertain, ReasonSettleUnproven)
	if e.Details["index"] != "0" {
		t.Errorf("details = %v, want index=0", e.Details)
	}
}

// detailFailAfterFirst 在第一轮观察后让 detail 面失效(基线预检拿到
// 明细,结算拿不到——证据缺口在结算时点暴露)。
type detailFailAfterFirst struct {
	linkFixtureSource
	rounds int
}

func (d *detailFailAfterFirst) IPDetailLink(ctx context.Context) (string, error) {
	d.rounds++
	if d.rounds > 1 {
		return "", errors.New("detail plane vanished")
	}
	return d.linkFixtureSource.IPDetailLink(ctx)
}

// TestApplyLinkRemoveUnknownSettles:link-remove/link-unmaster 的结算只
// 读 addr 面——设备缺席即删除成立;G 态(nomaster 真采集)证明脱离后
// 的成员 Master 为空。
func TestApplyLinkRemoveUnknownSettles(t *testing.T) {
	src := newLinkFixtureSource(t)
	obs := src.observe(t)
	if intentHolds(obs, Intent{Kind: IntentKindLinkRemove, Link: "bond7"}) != true {
		t.Error("absence of a device must settle a remove intent")
	}
	if intentHolds(obs, Intent{Kind: IntentKindLinkRemove, Link: "bond0"}) != false {
		t.Error("presence of a device must refuse a remove settlement")
	}

	// G 态:bond1.50 已从 br9 脱离(F→G 的真实内核读回)。
	g := &linkFixtureSource{
		fixtures: []linkPair{{
			mustFixture(t, "netns-link-addr-g.json"),
			mustFixture(t, "netns-link-detail-f9.txt"),
		}},
		route: mustFixtureRoute(t),
	}
	gobs := g.observe(t)
	if intentHolds(gobs, Intent{Kind: IntentKindLinkUnmaster, Link: "bond1.50"}) != true {
		t.Error("nomaster fact must settle an unmaster intent (G state)")
	}
	if intentHolds(gobs, Intent{Kind: IntentKindLinkUnmaster, Link: "dummy8"}) != false {
		t.Error("dummy8 is still enslaved in the G state (master bond1)")
	}
}

// TestInvertLinkPlanAndRollbackScript:回退反演锚定在 A 态观察——逆序
// 互换词表,unmaster 的反演对 before 缺席的设备按空事实成立(vacuous);
// 脚本逐行可审计。
func TestInvertLinkPlanAndRollbackScript(t *testing.T) {
	src := &linkFixtureSource{fixtures: linkFixtures(t)}
	before := src.observe(t)

	plan := planOf(linkHappyBatch())
	script, err := RenderRollbackScript(plan, before, time.Date(2026, 10, 7, 5, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("RenderRollbackScript: %v", err)
	}
	want := []string{
		"ip link set bond1.50 nomaster",
		"ip link del br9",
		"ip link del bond1.50",
		"ip link set dummy8 nomaster",
		"ip link del bond1",
	}
	for _, line := range want {
		if !containsLine(script, line) {
			t.Errorf("rollback script missing %q:\n%s", line, script)
		}
	}
}

// TestInvertLinkRemoveRestoresFromObservation:删除意图的反演从 before
// 的 -d 明细面取回创建轴(bond 的 mode/miimon、vlan 的母口+id、bridge
// 的 stp);明细面缺失或类型不在创建词表的删除拒绝产出回退依据。
func TestInvertLinkRemoveRestoresFromObservation(t *testing.T) {
	src := &linkFixtureSource{fixtures: linkFixtures(t)}
	// 用 F 态作 before(bond1/bond1.50/br9 都在场):先消耗到 F。
	var obs Observation
	for i := 0; i < 6; i++ {
		obs = src.observe(t)
	}

	inverted, err := InvertPlan(planOf([]Intent{
		{Kind: IntentKindLinkRemove, Link: "bond1.50"},
		{Kind: IntentKindLinkRemove, Link: "br9"},
	}), obs)
	if err != nil {
		t.Fatalf("InvertPlan: %v", err)
	}
	want := []Intent{
		{Kind: IntentKindBridgeCreate, Link: "br9", STP: "on"},
		{Kind: IntentKindVLANCreate, Link: "bond1.50", Parent: "bond1", VlanID: 50},
	}
	if len(inverted) != 2 || inverted[0] != want[0] || inverted[1] != want[1] {
		t.Errorf("inverted = %+v, want %+v", inverted, want)
	}

	// bond1 的反演从观察取回缺省 mode/miimon(观测词 balance-rr/0)。
	inverted, err = InvertPlan(planOf([]Intent{{Kind: IntentKindLinkRemove, Link: "bond1"}}), obs)
	if err != nil {
		t.Fatalf("InvertPlan(bond1): %v", err)
	}
	if len(inverted) != 1 || inverted[0].Kind != IntentKindBondCreate ||
		inverted[0].Mode != "balance-rr" || inverted[0].Miimon != 0 {
		t.Errorf("inverted = %+v, want bond-create balance-rr/0", inverted)
	}

	// dummy8(master 成员)的反演:内核释放成员保留原身份,dummy 的
	// 类型在创建词表之外——回退依据拒绝产出(类型不可证重建)。
	_, err = InvertPlan(planOf([]Intent{{Kind: IntentKindLinkRemove, Link: "dummy8"}}), obs)
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)

	// 收编意图的反演从 before 取回 master。
	inverted, err = InvertPlan(planOf([]Intent{{Kind: IntentKindLinkUnmaster, Link: "dummy8"}}), obs)
	if err != nil {
		t.Fatalf("InvertPlan(unmaster): %v", err)
	}
	if len(inverted) != 1 || inverted[0].Kind != IntentKindLinkMaster ||
		inverted[0].Link != "dummy8" || inverted[0].Parent != "bond1" {
		t.Errorf("inverted = %+v, want link-master dummy8→bond1", inverted)
	}
}

// TestValidateLinkIntentShapes:链路意图的形状校验单点(@' 禁词/词表/
// 词界;母口与成员目标必须是普通接口名)。
func TestValidateLinkIntentShapes(t *testing.T) {
	cases := []struct {
		name   string
		intent Intent
		wantOk bool
	}{
		{"bond bare ok", Intent{Kind: IntentKindBondCreate, Link: "bond1"}, true},
		{"bond mode vocab", Intent{Kind: IntentKindBondCreate, Link: "bond1", Mode: "802.3ad", Miimon: 50}, true},
		{"bond mode outside", Intent{Kind: IntentKindBondCreate, Link: "bond1", Mode: "round-robin"}, false},
		{"bond negative miimon", Intent{Kind: IntentKindBondCreate, Link: "bond1", Miimon: -1}, false},
		{"at sign in name", Intent{Kind: IntentKindBridgeCreate, Link: "br@0"}, false},
		{"at sign in parent", Intent{Kind: IntentKindVLANCreate, Link: "e0.5", Parent: "e@0", VlanID: 5}, false},
		{"vlan id zero", Intent{Kind: IntentKindVLANCreate, Link: "e0.5", Parent: "eth0", VlanID: 0}, false},
		{"vlan self parent", Intent{Kind: IntentKindVLANCreate, Link: "eth0", Parent: "eth0", VlanID: 5}, false},
		{"bridge stp vocab", Intent{Kind: IntentKindBridgeCreate, Link: "br0", STP: "on"}, true},
		{"bridge stp outside", Intent{Kind: IntentKindBridgeCreate, Link: "br0", STP: "yes"}, false},
		{"master self", Intent{Kind: IntentKindLinkMaster, Link: "eth0", Parent: "eth0"}, false},
		{"unmaster ok", Intent{Kind: IntentKindLinkUnmaster, Link: "eth0"}, true},
		{"primary ok", Intent{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth0"}, true},
		{"primary self", Intent{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "bond0"}, false},
		{"primary at in member", Intent{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "e@0"}, false},
		{"primary empty member", Intent{Kind: IntentKindBondPrimary, Link: "bond0"}, false},
	}
	for _, c := range cases {
		err := validateIntent(c.intent)
		if c.wantOk && err != nil {
			t.Errorf("%s: err = %v, want ok", c.name, err)
		}
		if !c.wantOk {
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != CodeIntentInvalid {
				t.Errorf("%s: err = %v, want %s", c.name, err, CodeIntentInvalid)
			}
		}
	}
}

// ---- 收编编排腿(余量①)与存活投影精化(余量②)的决策表:合成最小
// 世界,形态逐处标注实机钉定出处;解析真实性由上面对 testdata 的钉测
// 承担,两层各司其职(intent_test.go 同一分工)。 ----

// linkBondObs 是收编决策表的确定性观察(G 态实采的收编前世界形态):
//   - bond0:在册 bond(-d 明细可证类型),DOWN 无地址(A 态实采形态);
//   - br0:在册 bridge(-d 明细可证类型);
//   - eth1:UP、masterless、带全局地址 10.0.0.9/24(G 态钉定形态:成员
//     收编后内核保留其地址,这里是收编前世界);
//   - dummy0:UP、全局地址 10.9.0.9/24(独立管理路径,A 态 dummy9 同形)
//     ——收编 eth1 不锁死管理面,存活判定与意图裁决解耦。
func linkBondObs() Observation {
	return Observation{
		Coverage:       CoverageFull,
		HaveLinkDetail: true,
		Links: []Link{
			{Index: 1, Name: "lo", BaseName: "lo", LinkKind: "loopback", OperState: "UNKNOWN",
				Flags: []string{"LOOPBACK", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "127.0.0.1/8", Scope: "host"}}},
			{Index: 2, Name: "bond0", BaseName: "bond0", DevKind: "bond", Detail: &LinkDetail{BondMode: "active-backup", BondMiimon: 100},
				Flags: []string{"BROADCAST", "MULTICAST", "MASTER"}, OperState: "DOWN"},
			{Index: 3, Name: "br0", BaseName: "br0", DevKind: "bridge", Detail: &LinkDetail{BridgeSTP: false},
				Flags: []string{"BROADCAST", "MULTICAST"}, OperState: "DOWN"},
			{Index: 4, Name: "eth1", BaseName: "eth1", LinkKind: "ether", OperState: "UP",
				Flags: []string{"BROADCAST", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "10.0.0.9/24", Scope: "global"}}},
			{Index: 5, Name: "dummy0", BaseName: "dummy0", LinkKind: "ether", OperState: "UNKNOWN",
				Flags: []string{"BROADCAST", "NOARP", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "10.9.0.9/24", Scope: "global"}}},
		},
		ObservedAt: time.Date(2026, 10, 7, 6, 0, 0, 0, time.UTC),
	}
}

// TestPreviewLinkMasterBondRequiresAdminDown:bond 收编的 admin-down
// quirk 预检(实机钉定:内核对 admin up 的成员逐字拒绝
// 「Device can not be enslaved while up」,全部 bonding 模式,本机 6.x
// 实测;收编成功时内核自动拉起成员——C 态实采 SLAVE,UP,「up」是内核
// 的收编效应不是动作)。预检在 spawn 之前拒绝确定性失败(纪律 6),
// 批内 bond-create 已落地的半应用形态不再可能。
func TestPreviewLinkMasterBondRequiresAdminDown(t *testing.T) {
	// 臂 1:成员 admin up(观察在册)+ 母口在册 bond → 拒。
	preview, err := PreviewApply(linkBondObs(), []Intent{{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond0"}})
	if err != nil {
		t.Fatalf("PreviewApply: %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonMemberAdminUp {
		t.Fatalf("verdict = %+v blocked=%v, want %s refusal", preview.Intents[0], preview.Blocked, ReasonMemberAdminUp)
	}

	// 臂 2:母口是批内创建的 bond(类型即创建意图的声明)→ 同拒。
	preview, err = PreviewApply(linkBondObs(), []Intent{
		{Kind: IntentKindBondCreate, Link: "bond1"},
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond1"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(batch): %v", err)
	}
	if !preview.Blocked || preview.Intents[1].Reason != ReasonMemberAdminUp {
		t.Fatalf("batch verdict = %+v blocked=%v, want %s refusal on intent 1", preview.Intents, preview.Blocked, ReasonMemberAdminUp)
	}

	// 臂 3:成员 admin down(收编前 quirk 要求的世界)→ 放行。
	down := linkBondObs()
	down.Links[3].Flags = []string{"BROADCAST"}
	down.Links[3].OperState = "DOWN"
	if preview, err = PreviewApply(down, []Intent{{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond0"}}); err != nil {
		t.Fatalf("PreviewApply(down member): %v", err)
	}
	if preview.Blocked || preview.Intents[0].Status != VerdictOK {
		t.Fatalf("down-member verdict = %+v blocked=%v, want OK", preview.Intents[0], preview.Blocked)
	}

	// 臂 4:bridge 母口不吃本预检(quirk 是 bonding 词;bridge 收编对
	// 成员 admin 态无实测要求)→ admin up 成员放行。
	if preview, err = PreviewApply(linkBondObs(), []Intent{{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "br0"}}); err != nil {
		t.Fatalf("PreviewApply(bridge): %v", err)
	}
	if preview.Blocked {
		t.Fatalf("bridge verdict = %+v, want OK (no bond quirk on bridges)", preview.Intents)
	}

	// 臂 5:母口类型不可证(明细面缺席且非批内创建)→ 预检不开火:
	// 拒绝优化缺证据不开火,内核裁决兜底(execution 结算如实)。
	nodetail := linkBondObs()
	nodetail.HaveLinkDetail = false
	nodetail.Links[2].DevKind = ""
	nodetail.Links[2].Detail = nil
	if preview, err = PreviewApply(nodetail, []Intent{{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "br0"}}); err != nil {
		t.Fatalf("PreviewApply(unknown kind): %v", err)
	}
	if preview.Blocked {
		t.Fatalf("unknown-kind verdict = %+v, want OK (precheck must not fire without kind evidence)", preview.Intents)
	}
}

// TestPreviewLinkMasterBondKeepsMemberAddrFacts:事实簿与存活簿分记
// (收编精化,保守少算安全方向)。netns G 态实采钉定:bond 成员收编后
// 内核保留其全局地址(eth0 在 bond0 之下仍带 10.0.0.9/24)——批内收编
// 进 bond 之后,同批对该成员的地址意图按内核事实裁决(地址仍在场);
// 存活簿由批内 master 事实排除成员(安全词表:成员不是管理端点),
// 不再靠清地址表达。bridge 母口与类型不可证的收编:内核是否迁移成员
// 地址无实机证据,事实簿按保守方向仍清空(后续地址意图按缺席拒绝)。
func TestPreviewLinkMasterBondKeepsMemberAddrFacts(t *testing.T) {
	// 成员按 quirk 预检的要求 admin down(收编前世界;quirk 见上测)。
	down := linkBondObs()
	down.Links[3].Flags = []string{"BROADCAST"}
	down.Links[3].OperState = "DOWN"

	// bond 母口:收编后同批 addr-remove 按事实放行,存活路径仍活着
	// (dummy0 未触及)。
	preview, err := PreviewApply(down, []Intent{
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond0"},
		{Kind: IntentKindAddrRemove, Link: "eth1", Addr: "10.0.0.9/24"},
	})
	if err != nil {
		t.Fatalf("PreviewApply: %v", err)
	}
	if preview.Blocked {
		t.Fatalf("preview blocked: %+v", preview.Intents)
	}
	for _, v := range preview.Intents {
		if v.Status != VerdictOK {
			t.Errorf("intent %d (%s): %s %s", v.Index, v.Kind, v.Status, v.Reason)
		}
	}
	if !preview.Survives {
		t.Error("dummy0 must keep the management path alive")
	}

	// 重复移除:事实簿里地址已被上一条移除 → NotPresent(批内事实推进)。
	preview, err = PreviewApply(down, []Intent{
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond0"},
		{Kind: IntentKindAddrRemove, Link: "eth1", Addr: "10.0.0.9/24"},
		{Kind: IntentKindAddrRemove, Link: "eth1", Addr: "10.0.0.9/24"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(dup remove): %v", err)
	}
	if !preview.Blocked || preview.Intents[2].Reason != ReasonNotPresent {
		t.Fatalf("dup remove = %+v, want %s on intent 2", preview.Intents[2], ReasonNotPresent)
	}

	// bridge 母口:无证据(内核是否迁移成员地址)→ 事实簿保守清空,
	// 同批 addr-remove 拒绝(先把地址意图排在收编之前,或拆批)。
	preview, err = PreviewApply(down, []Intent{
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "br0"},
		{Kind: IntentKindAddrRemove, Link: "eth1", Addr: "10.0.0.9/24"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(bridge): %v", err)
	}
	if !preview.Blocked || preview.Intents[1].Reason != ReasonNotPresent {
		t.Fatalf("bridge facts = %+v, want %s on intent 1 (conservative book)", preview.Intents[1], ReasonNotPresent)
	}
}

// TestPreviewLinkMasterLastPathStillBlocked:存活簿独立于事实簿——
// 批内收编唯一管理路径载体仍然整批拒绝(分记不是放松:成员地址留在
// 事实簿里绝不等于它还算存活路径)。
func TestPreviewLinkMasterLastPathStillBlocked(t *testing.T) {
	obs := linkBondObs()
	obs.Links = []Link{obs.Links[0], obs.Links[2], obs.Links[3]} // lo + br0 + eth1(唯一路径)
	preview, err := PreviewApply(obs, []Intent{{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "br0"}})
	if err != nil {
		t.Fatalf("PreviewApply: %v", err)
	}
	if !preview.Blocked || preview.Survives {
		t.Fatalf("preview = %+v, want blocked with no surviving paths", preview)
	}
}

// TestPreviewLinkRemoveCascadeStackedVlan:删链路的内核级联消亡集是
// '@' 母口标注的传递闭包(vlan 堆叠:母口消亡链式回收子接口,实测内核
// 语义;'@' 后缀同形覆盖 veth 对端标注)。修前红:单层级联漏掉二层
// 堆叠,二层子接口的全局地址被算成存活路径=多算,可能放行锁死管理
// 面的批。
func TestPreviewLinkRemoveCascadeStackedVlan(t *testing.T) {
	obs := Observation{
		Coverage:       CoverageFull,
		HaveLinkDetail: true,
		Links: []Link{
			{Index: 1, Name: "lo", BaseName: "lo", LinkKind: "loopback", OperState: "UNKNOWN",
				Flags: []string{"LOOPBACK", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "127.0.0.1/8", Scope: "host"}}},
			{Index: 2, Name: "bond0", BaseName: "bond0", DevKind: "bond",
				Flags: []string{"BROADCAST", "MULTICAST", "MASTER"}, OperState: "UP"},
			{Index: 3, Name: "bond0.100@bond0", BaseName: "bond0.100", OperState: "UP",
				Flags: []string{"BROADCAST", "MULTICAST", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "10.100.0.1/24", Scope: "global"}}},
			{Index: 4, Name: "bond0.100.50@bond0.100", BaseName: "bond0.100.50", OperState: "UP",
				Flags: []string{"BROADCAST", "MULTICAST", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "10.50.0.1/24", Scope: "global"}}},
		},
		ObservedAt: time.Date(2026, 10, 7, 6, 0, 0, 0, time.UTC),
	}

	// 删根:bond0.100 与 bond0.100.50 的地址一并消亡,无存活路径。
	preview, err := PreviewApply(obs, []Intent{{Kind: IntentKindLinkRemove, Link: "bond0"}})
	if err != nil {
		t.Fatalf("PreviewApply: %v", err)
	}
	if !preview.Blocked || preview.Survives {
		t.Fatalf("preview = %+v, want blocked with no surviving paths (stacked vlan must cascade)", preview)
	}

	// 删中层:子接口随母口消亡;根 bond0 不受影响(无地址)。独立管理
	// 路径载体 dummy0 在场证明批不因存活锁死,且存活路径只剩 dummy0
	// (堆叠子接口的地址已随级联退出存活簿)。
	withPath := obs
	withPath.Links = append(append([]Link{}, obs.Links...),
		Link{Index: 5, Name: "dummy0", BaseName: "dummy0", LinkKind: "ether", OperState: "UNKNOWN",
			Flags: []string{"BROADCAST", "NOARP", "UP"},
			Addrs: []IfaceAddr{{Family: "inet", CIDR: "10.9.0.9/24", Scope: "global"}}})
	preview, err = PreviewApply(withPath, []Intent{{Kind: IntentKindLinkRemove, Link: "bond0.100"}})
	if err != nil {
		t.Fatalf("PreviewApply(mid): %v", err)
	}
	if preview.Blocked || !preview.Survives {
		t.Fatalf("mid remove = %+v, want OK with dummy0 alive", preview)
	}
	if len(preview.SurvivingPaths) != 1 || preview.SurvivingPaths[0].Link != "dummy0" {
		t.Fatalf("surviving = %+v, want only dummy0 (stacked vlan addrs must cascade out)", preview.SurvivingPaths)
	}

	// 对照:单层形态(既有行为)不变——删母口回收一层子接口。
	single := obs
	single.Links = []Link{obs.Links[0], obs.Links[1], obs.Links[2]}
	preview, err = PreviewApply(single, []Intent{{Kind: IntentKindLinkRemove, Link: "bond0"}})
	if err != nil {
		t.Fatalf("PreviewApply(single): %v", err)
	}
	if !preview.Blocked || preview.Survives {
		t.Fatalf("single-level cascade = %+v, want blocked (unchanged behavior)", preview)
	}
}

// ---- bond-primary 执行轴(本票余残唯一硬缺口)的决策表与结算钉测: ----
// 预检成员资格(与收编编排衔接)用合成最小世界(形态出处逐处标注);结算
// 锚(-d 明细 primary 键)用真实采集 fixture(净 m1 态→p1 态,unshare -rn
// netns iproute2-7.2.0 逐字节采集,2026-10-07),两层各司其职。

// bondPrimaryObs 是 primary 决策表的确定性观察(G 态收编形态 + p1 态
// primary 形态的合体):bond0 在册 bond(active-backup/100,Detail 可证);
// eth1/eth2 是 bond0 的候选成员(默认 masterless,按臂改写 Master/admin
// 态);dummy0 独立管理路径载体(A 态 dummy9 同形)。
func bondPrimaryObs() Observation {
	return Observation{
		Coverage:       CoverageFull,
		HaveLinkDetail: true,
		Links: []Link{
			{Index: 1, Name: "lo", BaseName: "lo", LinkKind: "loopback", OperState: "UNKNOWN",
				Flags: []string{"LOOPBACK", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "127.0.0.1/8", Scope: "host"}}},
			{Index: 2, Name: "bond0", BaseName: "bond0", DevKind: "bond", Detail: &LinkDetail{BondMode: "active-backup", BondMiimon: 100},
				Flags: []string{"BROADCAST", "MULTICAST", "MASTER"}, OperState: "DOWN"},
			{Index: 3, Name: "eth1", BaseName: "eth1", LinkKind: "ether", OperState: "UP",
				Flags: []string{"BROADCAST", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "10.0.0.9/24", Scope: "global"}}},
			{Index: 4, Name: "eth2", BaseName: "eth2", LinkKind: "ether", OperState: "UP",
				Flags: []string{"BROADCAST", "UP"}},
			{Index: 5, Name: "dummy0", BaseName: "dummy0", LinkKind: "ether", OperState: "UNKNOWN",
				Flags: []string{"BROADCAST", "NOARP", "UP"},
				Addrs: []IfaceAddr{{Family: "inet", CIDR: "10.9.0.9/24", Scope: "global"}}},
		},
		ObservedAt: time.Date(2026, 10, 7, 7, 0, 0, 0, time.UTC),
	}
}

// downMember 把成员摆成收编前形态(quirk 要求的 admin down;实机钉定
// 见 TestPreviewLinkMasterBondRequiresAdminDown)。
func downMember(obs Observation, idx int) Observation {
	obs.Links[idx].Flags = []string{"BROADCAST"}
	obs.Links[idx].OperState = "DOWN"
	return obs
}

// TestPreviewBondPrimaryMembership:bond-primary 的成员资格预检逐臂钉死
// ——目标必须是观察已收编或批内收编的成员(实机钉定:内核对非成员
// 静默接受设置且 -d 不回显,写后读回不可证,spawn 之前拒绝不可结算的
// 效应);批内先 link-master 再 bond-primary,倒序即拒;批内脱离后观察
// master 事实失效,不读旧账。
func TestPreviewBondPrimaryMembership(t *testing.T) {
	// 臂 1:成员已收编(观察 master 事实指向 bond0)→ 放行。
	obs := bondPrimaryObs()
	obs.Links[2].Master = "bond0"
	preview, err := PreviewApply(obs, []Intent{{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"}})
	if err != nil {
		t.Fatalf("PreviewApply: %v", err)
	}
	if preview.Blocked || preview.Intents[0].Status != VerdictOK {
		t.Fatalf("observed-member verdict = %+v blocked=%v, want OK", preview.Intents[0], preview.Blocked)
	}

	// 臂 2:成员未收编 → ReasonPrimaryNotMember(内核会静默收下,但那
	// 不是领域结算的证据——helper 层不复制领域语义,拒绝在预检)。
	preview, err = PreviewApply(bondPrimaryObs(), []Intent{{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"}})
	if err != nil {
		t.Fatalf("PreviewApply(non-member): %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonPrimaryNotMember {
		t.Fatalf("non-member verdict = %+v blocked=%v, want %s", preview.Intents[0], preview.Blocked, ReasonPrimaryNotMember)
	}

	// 臂 3:成员在别的 master 之下 → ReasonEnslavedElsewhere。
	other := bondPrimaryObs()
	other.Links[2].Master = "br0"
	preview, err = PreviewApply(other, []Intent{{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"}})
	if err != nil {
		t.Fatalf("PreviewApply(elsewhere): %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonEnslavedElsewhere {
		t.Fatalf("elsewhere verdict = %+v, want %s", preview.Intents[0], ReasonEnslavedElsewhere)
	}

	// 臂 4:批内收编后设定(quirk 序:成员先 admin down)→ 两条全放行。
	down := downMember(bondPrimaryObs(), 2)
	preview, err = PreviewApply(down, []Intent{
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond0"},
		{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(batch): %v", err)
	}
	if preview.Blocked {
		t.Fatalf("in-batch enslavement verdict = %+v, want all OK", preview.Intents)
	}

	// 臂 5:倒序(primary 先于收编)→ primary 拒(批内事实:此刻还不是
	// 成员),一词一动作的顺序纪律。
	preview, err = PreviewApply(down, []Intent{
		{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"},
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond0"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(reversed): %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonPrimaryNotMember {
		t.Fatalf("reversed verdict = %+v, want %s on intent 0", preview.Intents[0], ReasonPrimaryNotMember)
	}

	// 臂 6:观察已证 primary 即拒(添加已存在的事实不是幂等写)。
	set := bondPrimaryObs()
	set.Links[1].Detail = &LinkDetail{BondMode: "active-backup", BondMiimon: 100, BondPrimary: "eth1"}
	set.Links[2].Master = "bond0"
	preview, err = PreviewApply(set, []Intent{{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"}})
	if err != nil {
		t.Fatalf("PreviewApply(already): %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonAlreadyPresent {
		t.Fatalf("already verdict = %+v, want %s", preview.Intents[0], ReasonAlreadyPresent)
	}

	// 臂 7:批内重复 primary → AlreadyPresent(词表没有 replace 语义)。
	preview, err = PreviewApply(down, []Intent{
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond0"},
		{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"},
		{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(dup): %v", err)
	}
	if !preview.Blocked || preview.Intents[2].Reason != ReasonAlreadyPresent {
		t.Fatalf("dup verdict = %+v, want %s on intent 2", preview.Intents[2], ReasonAlreadyPresent)
	}

	// 臂 8:批内换主成员(同 bond 第二条不同成员)→ AlreadyPresent,拆批。
	two := downMember(bondPrimaryObs(), 2)
	two = downMember(two, 3)
	preview, err = PreviewApply(two, []Intent{
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond0"},
		{Kind: IntentKindLinkMaster, Link: "eth2", Parent: "bond0"},
		{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"},
		{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth2"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(replace): %v", err)
	}
	if !preview.Blocked || preview.Intents[3].Reason != ReasonAlreadyPresent {
		t.Fatalf("replace verdict = %+v, want %s on intent 3", preview.Intents[3], ReasonAlreadyPresent)
	}

	// 臂 9:批内脱离后设定 → 观察旧账不读(ReasonPrimaryNotMember)。
	detached := bondPrimaryObs()
	detached.Links[2].Master = "bond0"
	preview, err = PreviewApply(detached, []Intent{
		{Kind: IntentKindLinkUnmaster, Link: "eth1"},
		{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(detached): %v", err)
	}
	if !preview.Blocked || preview.Intents[1].Reason != ReasonPrimaryNotMember {
		t.Fatalf("detached verdict = %+v, want %s on intent 1", preview.Intents[1], ReasonPrimaryNotMember)
	}

	// 臂 10/11:bond 与成员缺席 → ReasonLinkUnknown(没有证据就拒绝)。
	for _, c := range []struct {
		name   string
		intent Intent
	}{
		{"bond missing", Intent{Kind: IntentKindBondPrimary, Link: "nobond", Parent: "eth1"}},
		{"member missing", Intent{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "noeth"}},
	} {
		preview, err = PreviewApply(bondPrimaryObs(), []Intent{c.intent})
		if err != nil {
			t.Fatalf("%s: PreviewApply: %v", c.name, err)
		}
		if !preview.Blocked || preview.Intents[0].Reason != ReasonLinkUnknown {
			t.Errorf("%s: verdict = %+v, want %s", c.name, preview.Intents[0], ReasonLinkUnknown)
		}
	}
}

// TestPreviewBondPrimaryModeRestriction:primary 轴的模式限制(用户裁决
// 2026-10-07「收紧」)——域预检镜像模型层 ValidateBondSpec 的同一限制
// (bondPrimaryModes 同表):primary 仅 active-backup/balance-tlb/alb 有
// 意义,其余模式的 bond-primary 意图 typed 拒(内核静默接受设置但永不
// 消费,写后读回也不可证效)。模式证据:批内创建读创建声明(""=内核
// 缺省 balance-rr,与 canonical 化同域),观察在册读 -d 明细(实采
// fixture:m1 态 bond1=balance-rr/A 态 bond0=active-backup);证据缺口
// fail-closed。
func TestPreviewBondPrimaryModeRestriction(t *testing.T) {
	// 臂 1:批内创建缺省模式 bond(""=balance-rr)→ 拒(修前红:无
	// 模式门时三意图全放行)。
	down := downMember(bondPrimaryObs(), 2)
	preview, err := PreviewApply(down, []Intent{
		{Kind: IntentKindBondCreate, Link: "bond1"},
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond1"},
		{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "eth1"},
	})
	if err != nil {
		t.Fatalf("PreviewApply: %v", err)
	}
	if !preview.Blocked || preview.Intents[2].Reason != ReasonPrimaryModeUnsupported {
		t.Fatalf("default-mode verdict = %+v blocked=%v, want %s on intent 2",
			preview.Intents[2], preview.Blocked, ReasonPrimaryModeUnsupported)
	}

	// 臂 2:批内创建显式不支持模式(balance-xor)→ 同拒。
	preview, err = PreviewApply(down, []Intent{
		{Kind: IntentKindBondCreate, Link: "bond1", Mode: "balance-xor", Miimon: 50},
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond1"},
		{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "eth1"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(xor): %v", err)
	}
	if !preview.Blocked || preview.Intents[2].Reason != ReasonPrimaryModeUnsupported {
		t.Fatalf("xor verdict = %+v, want %s on intent 2", preview.Intents[2], ReasonPrimaryModeUnsupported)
	}

	// 臂 3:观察在册 rr bond,真实 fixture(m1 态:bond1=balance-rr 且
	// dummy8 已收编)→ 拒(修前红:单意图放行)。
	m1 := &linkFixtureSource{
		fixtures: []linkPair{{
			mustFixture(t, "netns-link-addr-m1.json"),
			mustFixture(t, "netns-link-detail-m1.txt"),
		}},
		route: mustFixtureRoute(t),
	}
	preview, err = PreviewApply(m1.observe(t), []Intent{{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "dummy8"}})
	if err != nil {
		t.Fatalf("PreviewApply(m1): %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonPrimaryModeUnsupported {
		t.Fatalf("m1 rr verdict = %+v blocked=%v, want %s", preview.Intents[0], preview.Blocked, ReasonPrimaryModeUnsupported)
	}

	// 对照臂 4:批内创建 active-backup(收编序:成员先 down)→ 全放行。
	preview, err = PreviewApply(down, []Intent{
		{Kind: IntentKindBondCreate, Link: "bond1", Mode: "active-backup", Miimon: 100},
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond1"},
		{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "eth1"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(active-backup): %v", err)
	}
	if preview.Blocked {
		t.Fatalf("active-backup batch = %+v, want all OK", preview.Intents)
	}

	// 对照臂 5:批内创建 balance-tlb → 放行(支持词表三模式的第二词)。
	preview, err = PreviewApply(down, []Intent{
		{Kind: IntentKindBondCreate, Link: "bond1", Mode: "balance-tlb"},
		{Kind: IntentKindLinkMaster, Link: "eth1", Parent: "bond1"},
		{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "eth1"},
	})
	if err != nil {
		t.Fatalf("PreviewApply(tlb): %v", err)
	}
	if preview.Blocked {
		t.Fatalf("tlb batch = %+v, want all OK", preview.Intents)
	}

	// 对照臂 6:观察在册 active-backup,真实 fixture(A 态 bond0=
	// active-backup/100,eth0 已收编,无 primary 键)→ 放行。
	a := &linkFixtureSource{fixtures: linkFixtures(t), route: mustFixtureRoute(t)}
	preview, err = PreviewApply(a.observe(t), []Intent{{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth0"}})
	if err != nil {
		t.Fatalf("PreviewApply(A active-backup): %v", err)
	}
	if preview.Blocked || preview.Intents[0].Status != VerdictOK {
		t.Fatalf("A active-backup verdict = %+v blocked=%v, want OK", preview.Intents[0], preview.Blocked)
	}

	// 臂 7:模式证据缺口(目标 bond 明细缺席)→ fail-closed 拒,不猜。
	nodetail := bondPrimaryObs()
	nodetail.Links[1].Detail = nil
	preview, err = PreviewApply(nodetail, []Intent{{Kind: IntentKindBondPrimary, Link: "bond0", Parent: "eth1"}})
	if err != nil {
		t.Fatalf("PreviewApply(no mode evidence): %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonEvidenceIncomplete {
		t.Fatalf("no-evidence verdict = %+v, want %s", preview.Intents[0], ReasonEvidenceIncomplete)
	}
}

// TestApplyBondPrimarySettlesByReobservation:primary 意图经 helper 动作
// 真执行后,结算只读重观察的 -d 明细 primary 键(结算锚)——fixture 队列
// m1ab 态(bond1=active-backup+dummy8 已收编,无 primary)→ p1ab 态
// (primary dummy8 回显),真实采集字节,不是 self-assert。模式轴(用户
// 裁决 2026-10-07「收紧」)后结算世界必须是 primary 支持模式:ab 系列
// fixture 与被替下的 m1/p1(rr 世界)同一采集源(unshare -rn netns
// iproute2-7.2.0 逐字节,2026-10-07),仅 bond1 模式轴不同——世界差即
// 模式门的被测事实。
func TestApplyBondPrimarySettlesByReobservation(t *testing.T) {
	src := &linkFixtureSource{
		fixtures: []linkPair{
			{mustFixture(t, "netns-link-addr-m1ab.json"), mustFixture(t, "netns-link-detail-m1ab.txt")}, // 批前:成员已收编,无 primary
			{mustFixture(t, "netns-link-addr-p1ab.json"), mustFixture(t, "netns-link-detail-p1ab.txt")}, // 批后:primary dummy8 回显
		},
		route: mustFixtureRoute(t),
	}
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}

	intents := []Intent{{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "dummy8"}}
	plan := planOf(intents)
	receipt, err := a.Apply(context.Background(), plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if receipt.PlanDigest != plan.PlanDigest {
		t.Error("receipt digest mismatch")
	}
	if len(caller.calls) != 1 {
		t.Fatalf("helper calls = %d, want 1", len(caller.calls))
	}
	if caller.calls[0].action != helper.ActionLinkPrimary {
		t.Errorf("action = %s, want %s", caller.calls[0].action, helper.ActionLinkPrimary)
	}
	raw, _ := json.Marshal(helper.LinkPrimaryPayload{Dev: "bond1", Primary: "dummy8"})
	if string(caller.calls[0].payload) != string(raw) {
		t.Errorf("payload = %s, want %s", caller.calls[0].payload, raw)
	}
	if src.calls != 2 {
		t.Errorf("observation rounds = %d, want 2 (baseline + settle)", src.calls)
	}

	// 结算锚实采:p1 态观察的 -d 明细 primary 键支撑本意图,不支撑别的成员。
	obs := src.observe(t)
	if intentHolds(obs, intents[0]) != true {
		t.Error("p1 detail (primary dummy8) must settle the primary intent")
	}
	if intentHolds(obs, Intent{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "dummy9"}) != false {
		t.Error("a different member must not settle (primary key reads dummy8)")
	}
}

// TestApplyBondPrimaryRefusesWithoutDetailPlane:primary 的取证面是 -d
// 明细(primary 键只有明细面可证)——明细面缺席时基线预检拒绝执行
// (EvidenceIncomplete);明细面在执行后失效时结算 UNCERTAIN,不把未知
// 读成成功或失败。
func TestApplyBondPrimaryRefusesWithoutDetailPlane(t *testing.T) {
	// 基线:明细面从第一轮缺席 → verifyPremises 拒(EvidenceIncomplete)。
	src := &linkFixtureSource{
		fixtures:  linkFixtures(t),
		route:     mustFixtureRoute(t),
		detailErr: errors.New("ip -d link show: gone"),
	}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: &fakeCaller{}, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	_, err = a.Apply(context.Background(), planOf([]Intent{{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "dummy8"}}))
	wantCode(t, err, CodeApplyBlocked, ReasonEvidenceIncomplete)

	// 结算:明细面在基线后在执行时点失效 → UNCERTAIN(SettleUnproven),
	// helper 呼叫已派发效应,答案只能是「结果不明」。世界用 ab 系列
	// (active-backup,模式门放行)——被测事实是证据面失效,不是模式。
	settle := &detailFailAfterFirst{linkFixtureSource: linkFixtureSource{
		fixtures: []linkPair{
			{mustFixture(t, "netns-link-addr-m1ab.json"), mustFixture(t, "netns-link-detail-m1ab.txt")},
			{mustFixture(t, "netns-link-addr-p1ab.json"), mustFixture(t, "netns-link-detail-p1ab.txt")},
		},
		route: mustFixtureRoute(t),
	}}
	a, err = NewHelperApplier(HelperApplierDeps{Caller: &fakeCaller{}, Source: settle})
	if err != nil {
		t.Fatalf("NewHelperApplier(settle): %v", err)
	}
	_, err = a.Apply(context.Background(), planOf([]Intent{{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "dummy8"}}))
	e := wantCode(t, err, errs.CodeOperationUncertain, ReasonSettleUnproven)
	if e.Details["index"] != "0" {
		t.Errorf("details = %v, want index=0", e.Details)
	}
}

// TestInvertBondPrimaryPlan:primary 轴的回退反演——变更前观察证明了
// primary 就改回那一个(脚本逐词与 helper 动作同源);变更前不可证
// primary(键只在收编后回显)时,词表没有「清空 primary」的词,回退
// 依据拒绝产出(RollbackAnchorMissing,保守方向:不给悬空 primary 的
// 回退脚本)。
func TestInvertBondPrimaryPlan(t *testing.T) {
	// before = p1 态(primary=dummy8 可证):改设 dummy9 的批反演回 dummy8。
	p1 := &linkFixtureSource{
		fixtures: []linkPair{{
			mustFixture(t, "netns-link-addr-p1ab.json"),
			mustFixture(t, "netns-link-detail-p1ab.txt"),
		}},
		route: mustFixtureRoute(t),
	}
	before := p1.observe(t)
	inverted, err := InvertPlan(planOf([]Intent{{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "dummy9"}}), before)
	if err != nil {
		t.Fatalf("InvertPlan: %v", err)
	}
	want := Intent{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "dummy8"}
	if len(inverted) != 1 || inverted[0] != want {
		t.Fatalf("inverted = %+v, want %+v", inverted, want)
	}
	script, err := RenderRollbackScript(planOf([]Intent{{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "dummy9"}}), before, time.Date(2026, 10, 7, 7, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("RenderRollbackScript: %v", err)
	}
	if !containsLine(script, "ip link set dev bond1 type bond primary dummy8") {
		t.Errorf("rollback script missing the pinned primary line:\n%s", script)
	}

	// before = m1ab 态(bond1 无 primary 键):反演拒绝产出。
	m1 := &linkFixtureSource{
		fixtures: []linkPair{{
			mustFixture(t, "netns-link-addr-m1ab.json"),
			mustFixture(t, "netns-link-detail-m1ab.txt"),
		}},
		route: mustFixtureRoute(t),
	}
	_, err = InvertPlan(planOf([]Intent{{Kind: IntentKindBondPrimary, Link: "bond1", Parent: "dummy8"}}), m1.observe(t))
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)
}

// containsLine 是脚本的逐行包含判定。
func containsLine(script, line string) bool {
	for _, l := range splitLines(script) {
		if l == line {
			return true
		}
	}
	return false
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
