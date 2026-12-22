package network

// Apply 执行腿钉测(naslo-dz8.1):helper 动作呼叫 + 逐条重观察结算的
// 三态(确认/未生效如实/UNCERTAIN)、决策锚重验、基线与步进前提漂移
// 拒绝、依赖缺席降级、确定性拒绝透传——全部域级,假 helper caller +
// 假 Source,不 mock 自证结算:重观察一律走真实 ip 输出 fixture
// (testdata/netns-*,unshare -rn 内 iproute2-7.2.0 逐字节采集,
// 2026-10-07;采集序列见各 fixture 注引用)。回退脚本反演纯函数同样钉
// 真实观察 fixture。

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// ---- 假件:Source 吃真实 ip 输出 fixture 队列;Caller 记录呼叫并按
// 剧本应答。结算从不由 caller 自证——只由 fixture 观察裁决。

type obsPair struct{ addr, route string }

type fixtureSource struct {
	fixtures []obsPair // 每次 ObserveNetwork 消耗一条(最后一条复用)
	addrErr  []error   // 可选:按轮次的 IPAddr 源失败(nil=成功)
	routeErr []error   // 可选:按轮次的 IPRoute 源失败(nil=成功)
	calls    int       // 观察轮次(ObserveNetwork 每轮先调 IPAddr)
}

func mustFixture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read testdata/%s: %v", name, err)
	}
	return string(raw)
}

// netnsFixtures 是 unshare -rn 真机采集的五态序列(每态 addr+route 两
// 原文):before → 加 .10 → 加 default 路由 → 加 10.55/16 → 删 .9。
// 注意 state E 的真实内核级联:同子网的 .10 在场,10.0.0.0/24 直连路由
// 不随 .9 消失,而是改写 src(route-step4 实测)。
func netnsFixtures(t *testing.T) []obsPair {
	return []obsPair{
		{mustFixture(t, "netns-addr-before.json"), mustFixture(t, "netns-route-before.json")},
		{mustFixture(t, "netns-addr-step1.json"), mustFixture(t, "netns-route-before.json")},
		{mustFixture(t, "netns-addr-step1.json"), mustFixture(t, "netns-route-step2.json")},
		{mustFixture(t, "netns-addr-step1.json"), mustFixture(t, "netns-route-step3.json")},
		{mustFixture(t, "netns-addr-step4.json"), mustFixture(t, "netns-route-step4.json")},
	}
}

// fixtureIndexOf 把观察轮次折算到 fixture 下标(越界复用最后一条)。
func (f *fixtureSource) fixtureIndexOf(round int) int {
	if round >= len(f.fixtures) {
		return len(f.fixtures) - 1
	}
	return round
}

func (f *fixtureSource) IPAddr(_ context.Context) (string, error) {
	round := f.calls
	f.calls++ // ObserveNetwork 每轮先取 addr 源(决策输入,fail-closed)
	i := f.fixtureIndexOf(round)
	if i < len(f.addrErr) && f.addrErr[i] != nil {
		return "", f.addrErr[i]
	}
	return f.fixtures[i].addr, nil
}

func (f *fixtureSource) IPRoute(_ context.Context) (string, error) {
	round := f.calls - 1 // 同一轮次(IPAddr 已推进计数)
	if round < 0 {
		round = 0
	}
	i := f.fixtureIndexOf(round)
	if i < len(f.routeErr) && f.routeErr[i] != nil {
		return "", f.routeErr[i]
	}
	return f.fixtures[i].route, nil
}

func (f *fixtureSource) ProcNetDev(_ context.Context) (string, error) {
	return "", errors.New("proc not served by this fake")
}

type callRecord struct {
	action  string
	payload json.RawMessage
}

type fakeCaller struct {
	script []error // 按次应答(nil=成功;越界=成功)
	calls  []callRecord
}

func (f *fakeCaller) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	f.calls = append(f.calls, callRecord{action: action, payload: raw})
	i := len(f.calls) - 1
	if i < len(f.script) && f.script[i] != nil {
		return nil, f.script[i]
	}
	return json.RawMessage(`{}`), nil
}

func newTestApplier(t *testing.T, src *fixtureSource, caller *fakeCaller) *HelperApplier {
	t.Helper()
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	return a
}

func planOf(intents []Intent) ApplyPlan {
	return ApplyPlan{Intents: intents, PlanDigest: PlanDigest(intents), CreatedAt: time.Now()}
}

func wantCode(t *testing.T, err error, code errs.Code, reason string) *errs.Error {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
	if reason != "" && e.Details["reason"] != reason {
		t.Errorf("reason = %q, want %q", e.Details["reason"], reason)
	}
	return e
}

// happyBatch 是四类意图各一条的混合批(与 netnsFixtures 的五态序列
// 逐条对应)。地址意图管理的是全局作用域地址(预览投影词表只追
// global);host-scope 地址(如 127.0.0.1/8)在预检即拒,不是本腿的
// 执行对象。
func happyBatch() []Intent {
	return []Intent{
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.10/24"},
		{Kind: IntentKindRouteAdd, Dev: "eth0", Dst: "default", Via: "10.0.0.1", Metric: 100},
		{Kind: IntentKindRouteAdd, Dev: "eth0", Dst: "10.55.0.0/16", Metric: 42},
		{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.0.0.9/24"},
	}
}

// TestApplyHappyPathSettlesByReobservation:全批逐条执行、逐条重观察
// 确认;helper 收到的动作/载荷与意图逐条对应;结算证据是 fixture 观察
// 而非 caller 应答。
func TestApplyHappyPathSettlesByReobservation(t *testing.T) {
	src := &fixtureSource{fixtures: netnsFixtures(t)}
	caller := &fakeCaller{}
	a := newTestApplier(t, src, caller)

	plan := planOf(happyBatch())
	receipt, err := a.Apply(context.Background(), plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if receipt.PlanDigest != plan.PlanDigest {
		t.Errorf("receipt digest = %q, want %q", receipt.PlanDigest, plan.PlanDigest)
	}
	if receipt.AppliedAt.IsZero() {
		t.Error("receipt must carry the settlement time")
	}
	if src.calls != 5 {
		t.Errorf("observation calls = %d, want 5 (baseline + one per intent)", src.calls)
	}
	if len(caller.calls) != 4 {
		t.Fatalf("helper calls = %d, want 4", len(caller.calls))
	}
	want := []struct {
		action  string
		payload any
	}{
		{helper.ActionAddrAdd, helper.AddrPayload{Link: "eth0", Addr: "10.0.0.10/24"}},
		{helper.ActionRouteAdd, helper.RoutePayload{Dst: "default", Via: "10.0.0.1", Dev: "eth0", Metric: 100}},
		{helper.ActionRouteAdd, helper.RoutePayload{Dst: "10.55.0.0/16", Dev: "eth0", Metric: 42}},
		{helper.ActionAddrDel, helper.AddrPayload{Link: "eth0", Addr: "10.0.0.9/24"}},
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
}

// TestApplyCanonicalizesSpelling:非 canonical IPv6 拼写归一后才渲染与
// 结算——kernel 把 2001:DB8::1/64 摆成 2001:db8::1/64(真实 fixture),
// 结算按 canonical 同域比对,确认成立。批内预检读原始拼写(决策锚域),
// 执行与结算读 canonical 域,两域各自自洽。
func TestApplyCanonicalizesSpelling(t *testing.T) {
	src := &fixtureSource{fixtures: []obsPair{
		{mustFixture(t, "netns-addr-before.json"), mustFixture(t, "netns-route-before.json")},
		{mustFixture(t, "netns-addr-v6-after.json"), mustFixture(t, "netns-route-before.json")},
	}}
	caller := &fakeCaller{}
	a := newTestApplier(t, src, caller)

	intents := []Intent{{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "2001:DB8::1/64"}}
	receipt, err := a.Apply(context.Background(), planOf(intents))
	if err != nil {
		t.Fatalf("Apply(non-canonical v6): %v", err)
	}
	if receipt.PlanDigest != PlanDigest(intents) {
		t.Error("decision anchor is computed over the submitted spelling")
	}
	var got helper.AddrPayload
	if err := json.Unmarshal(caller.calls[0].payload, &got); err != nil {
		t.Fatalf("payload: %v", err)
	}
	if got.Addr != "2001:db8::1/64" {
		t.Errorf("canonical addr = %q, want 2001:db8::1/64", got.Addr)
	}
}

// TestApplyDigestAnchorMismatch:提交批与确认过的 digest 不符 = 旧批/
// 被改批,typed 拒绝(ExpectedDigest 形态),零呼叫零观察。
func TestApplyDigestAnchorMismatch(t *testing.T) {
	src := &fixtureSource{fixtures: netnsFixtures(t)}
	caller := &fakeCaller{}
	a := newTestApplier(t, src, caller)

	plan := planOf(happyBatch())
	plan.Intents = plan.Intents[:2] // 确认后被裁剪的批再来执行
	_, err := a.Apply(context.Background(), plan)
	wantCode(t, err, CodeApplyBlocked, ReasonPlanDigestMismatch)
	if len(caller.calls) != 0 || src.calls != 0 {
		t.Errorf("stale batch must be refused before any effect: calls=%d obs=%d", len(caller.calls), src.calls)
	}

	_, err = a.Apply(context.Background(), ApplyPlan{Intents: happyBatch()})
	wantCode(t, err, CodeApplyBlocked, ReasonPlanDigestMismatch)
}

// TestApplyBaselineDriftRefusesZeroExecution:基线观察里意图事实已被
// 外部满足(预览之后世界变了)= 前提漂移,零执行拒绝,携带底层裁决。
func TestApplyBaselineDriftRefusesZeroExecution(t *testing.T) {
	// addr-step1 里 10.0.0.10/24 已在——外部 actor 抢先加了它。
	src := &fixtureSource{fixtures: []obsPair{
		{mustFixture(t, "netns-addr-step1.json"), mustFixture(t, "netns-route-before.json")},
	}}
	caller := &fakeCaller{}
	a := newTestApplier(t, src, caller)

	_, err := a.Apply(context.Background(), planOf(happyBatch()[:1]))
	e := wantCode(t, err, CodeApplyBlocked, ReasonPlanDrift)
	if e.Details["intentReason"] != ReasonAlreadyPresent {
		t.Errorf("intentReason = %q, want %s", e.Details["intentReason"], ReasonAlreadyPresent)
	}
	if len(caller.calls) != 0 {
		t.Error("drifted baseline must refuse before any helper call")
	}
}

// TestApplyMidBatchDriftStops:步进预检发现剩余批前提漂移即停止——
// 已确认前缀如实携带,后续意图零派发。
func TestApplyMidBatchDriftStops(t *testing.T) {
	// 第二条地址在批执行中途被外部加上(settle-0 的观察=真机采集的
	// 三地址态,192.168.77.9/24 已在)。
	src := &fixtureSource{fixtures: []obsPair{
		{mustFixture(t, "netns-addr-before.json"), mustFixture(t, "netns-route-before.json")},
		{mustFixture(t, "netns-addr-both.json"), mustFixture(t, "netns-route-before.json")},
	}}
	caller := &fakeCaller{}
	a := newTestApplier(t, src, caller)

	intents := []Intent{
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.10/24"},
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "192.168.77.9/24"},
	}
	_, err := a.Apply(context.Background(), planOf(intents))
	e := wantCode(t, err, CodeApplyBlocked, ReasonPlanDrift)
	if e.Details["intentReason"] != ReasonAlreadyPresent || e.Details["index"] != "1" {
		t.Errorf("details = %v, want intentReason=%s index=1", e.Details, ReasonAlreadyPresent)
	}
	if len(caller.calls) != 1 {
		t.Errorf("helper calls = %d, want 1 (second intent never dispatched)", len(caller.calls))
	}
}

// TestApplyNotEffectiveIsHonest:动作应答成功而重观察证明事实不成立
// (exit 0 不是证据)= 未生效如实,绝不折成成功。
func TestApplyNotEffectiveIsHonest(t *testing.T) {
	before := mustFixture(t, "netns-addr-before.json")
	src := &fixtureSource{fixtures: []obsPair{
		{before, mustFixture(t, "netns-route-before.json")},
		{before, mustFixture(t, "netns-route-before.json")}, // 结算观察:世界没变
	}}
	caller := &fakeCaller{}
	a := newTestApplier(t, src, caller)

	_, err := a.Apply(context.Background(), planOf(happyBatch()[:1]))
	e := wantCode(t, err, CodeApplyBlocked, ReasonIntentNotEffective)
	if e.Details["index"] != "0" || e.Details["confirmedCount"] != "0" {
		t.Errorf("details = %v, want index=0 confirmedCount=0", e.Details)
	}
}

// TestApplyUncertainWhenObservationFails:已派发而重观察拿不到答案 =
// UNCERTAIN,禁盲重试;已确认前缀如实携带。
func TestApplyUncertainWhenObservationFails(t *testing.T) {
	t.Run("observation source dead after dispatch", func(t *testing.T) {
		src := &fixtureSource{
			fixtures: netnsFixtures(t),
			addrErr:  []error{nil, errors.New("ip addr show: host vanished")},
		}
		caller := &fakeCaller{}
		a := newTestApplier(t, src, caller)
		_, err := a.Apply(context.Background(), planOf(happyBatch()[:1]))
		e := wantCode(t, err, errs.CodeOperationUncertain, ReasonSettleUnproven)
		if e.Details["confirmedCount"] != "0" {
			t.Errorf("confirmedCount = %q, want 0", e.Details["confirmedCount"])
		}
	})

	t.Run("route plane gap is not absence", func(t *testing.T) {
		// 路由证据面 PARTIAL 缺口:删除意图的"缺席"不可证 = UNCERTAIN,
		// 不把未知读成已删(fail-closed,纪律 5)。
		src := &fixtureSource{
			fixtures: []obsPair{
				{mustFixture(t, "netns-addr-before.json"), mustFixture(t, "netns-route-step3.json")},
				{mustFixture(t, "netns-addr-before.json"), mustFixture(t, "netns-route-step3.json")},
			},
			routeErr: []error{nil, errors.New("route source degraded")},
		}
		caller := &fakeCaller{}
		a := newTestApplier(t, src, caller)
		intents := []Intent{{Kind: IntentKindRouteRemove, Dst: "10.55.0.0/16", Dev: "eth0"}}
		_, err := a.Apply(context.Background(), planOf(intents))
		wantCode(t, err, errs.CodeOperationUncertain, ReasonSettleUnproven)
	})
}

// TestApplyHelperUncertainResolvedByObservation:helper 报 UNCERTAIN
// (超时/收割失败)时先重观察再回答——观察证明事实成立即确认,不折叠
// 成失败也不盲重试(纪律 4)。
func TestApplyHelperUncertainResolvedByObservation(t *testing.T) {
	src := &fixtureSource{fixtures: []obsPair{
		{mustFixture(t, "netns-addr-before.json"), mustFixture(t, "netns-route-before.json")},
		{mustFixture(t, "netns-addr-step1.json"), mustFixture(t, "netns-route-before.json")},
	}}
	caller := &fakeCaller{script: []error{
		errs.E(helper.CodeInvocationUncertain, "outcome of /usr/sbin/ip cannot be stated", "reason", "STATE_UNREADABLE"),
	}}
	a := newTestApplier(t, src, caller)

	receipt, err := a.Apply(context.Background(), planOf(happyBatch()[:1]))
	if err != nil {
		t.Fatalf("Apply(helper uncertain): %v", err)
	}
	if receipt.PlanDigest == "" {
		t.Error("observation-proven fact settles the intent")
	}
}

// TestApplyHelperUnreachableMidBatch:拨号失败 = typed
// DEPENDENCY_BLOCKED(效应未发出),已确认前缀如实携带,后续零派发。
func TestApplyHelperUnreachableMidBatch(t *testing.T) {
	src := &fixtureSource{fixtures: []obsPair{
		{mustFixture(t, "netns-addr-before.json"), mustFixture(t, "netns-route-before.json")},
		{mustFixture(t, "netns-addr-step1.json"), mustFixture(t, "netns-route-before.json")},
	}}
	dialErr := &net.OpError{Op: "dial", Net: "unix", Err: errors.New("connect: no such file or directory")}
	caller := &fakeCaller{script: []error{nil, dialErr}}
	a := newTestApplier(t, src, caller)

	_, err := a.Apply(context.Background(), planOf(happyBatch()[:2]))
	e := wantCode(t, err, errs.CodeDependencyBlocked, ReasonHelperUnreachable)
	if e.Details["index"] != "1" || e.Details["confirmedCount"] != "1" {
		t.Errorf("details = %v, want index=1 confirmedCount=1", e.Details)
	}
	if len(caller.calls) != 2 {
		t.Errorf("helper calls = %d, want 2 (second dispatched then failed)", len(caller.calls))
	}
}

// TestApplyDeterministicRefusalPassesThrough:pre-spawn 确定性拒绝
// (helper 门/未知动作)零效应,typed wire 码逐字透传,不折成域错误。
func TestApplyDeterministicRefusalPassesThrough(t *testing.T) {
	src := &fixtureSource{fixtures: []obsPair{
		{mustFixture(t, "netns-addr-before.json"), mustFixture(t, "netns-route-before.json")},
	}}
	gateErr := errs.E(helper.CodeHelperGateRefused, "link name is not an IFNAMSIZ-shaped interface name", "reason", helper.ReasonNetLinkNameInvalid)
	caller := &fakeCaller{script: []error{gateErr}}
	a := newTestApplier(t, src, caller)

	_, err := a.Apply(context.Background(), planOf(happyBatch()[:1]))
	wantCode(t, err, helper.CodeHelperGateRefused, helper.ReasonNetLinkNameInvalid)
	if src.calls != 1 {
		t.Errorf("observation calls = %d, want 1 (zero-effect refusals settle without re-observation)", src.calls)
	}
}

// TestApplyWitnessesHelperObservedFailure:helper 观察到失败终态
// (INVOCATION_FAILED)而重观察证明事实已成立(竞态窗口内外部满足)——
// 结算只认观察,如实确认。
func TestApplyWitnessesHelperObservedFailure(t *testing.T) {
	src := &fixtureSource{fixtures: []obsPair{
		{mustFixture(t, "netns-addr-before.json"), mustFixture(t, "netns-route-before.json")},
		{mustFixture(t, "netns-addr-step1.json"), mustFixture(t, "netns-route-before.json")},
	}}
	caller := &fakeCaller{script: []error{
		errs.E(helper.CodeInvocationFailed, "/usr/sbin/ip reported failure (terminal state observed)", "exitCode", "2"),
	}}
	a := newTestApplier(t, src, caller)

	if _, err := a.Apply(context.Background(), planOf(happyBatch()[:1])); err != nil {
		t.Fatalf("Apply: %v (observation, not the exit code, is the settlement)", err)
	}
}

// TestRenderRollbackScript:回退产物=纯 ip 脚本(逐行可审计),反演
// 锚定在变更前观察上;route-remove 的反演从观察取回完整轴。
func TestRenderRollbackScript(t *testing.T) {
	before := Observation{}
	before.Links, _ = ParseAddrShow(mustFixture(t, "netns-addr-before.json"))
	before.Routes, _ = ParseRouteShow(mustFixture(t, "netns-route-before.json"))

	intents := []Intent{
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.10/24"},
		{Kind: IntentKindRouteRemove, Dst: "10.0.0.0/24", Dev: "eth0"},
	}
	generated := time.Date(2026, 10, 7, 3, 0, 0, 0, time.UTC)
	script, err := RenderRollbackScript(planOf(intents), before, generated)
	if err != nil {
		t.Fatalf("RenderRollbackScript: %v", err)
	}
	want := strings.Join([]string{
		"#!/bin/sh",
		"# naslo 网络回退脚本(naslo-dz8.1;architecture.md §10)。",
		"#",
		"# plan digest: " + PlanDigest(intents),
		"# generated:   2026-10-07T03:00:00Z",
		"#",
		"# 恢复依据:逆序反演上述计划批的全部意图,每条反演已在变更前",
		"# 观察中核证。逐行一条 ip 命令,可人审计;登记前必须逐行审查。",
		"# 执行主体是宿主定时机制(systemd-run/at 类登记,归 naslo-dz8.2),",
		"# 独立于 nasd 与 nas-helper 的存活;本脚本不接管 timer。",
		"# 逐行失败不阻断其余行(尽力恢复);回退落地后的核实以观察面",
		"# 复核为准,脚本的退出状态不是生效证据。",
		"ip route add 10.0.0.0/24 dev eth0",
		"ip addr del 10.0.0.10/24 dev eth0",
		"",
	}, "\n")
	if script != want {
		t.Errorf("script =\n%s\nwant\n%s", script, want)
	}
}

// TestInvertPlanEnrichesRouteAxes:删除意图允许按声明轴缺省匹配,反演
// 从变更前观察取回完整路由轴(via/dev/metric)。
func TestInvertPlanEnrichesRouteAxes(t *testing.T) {
	before := Observation{}
	before.Routes, _ = ParseRouteShow(mustFixture(t, "netns-route-step3.json"))

	intents := []Intent{{Kind: IntentKindRouteRemove, Dst: "10.55.0.0/16"}}
	got, err := InvertPlan(planOf(intents), before)
	if err != nil {
		t.Fatalf("InvertPlan: %v", err)
	}
	want := []Intent{{Kind: IntentKindRouteAdd, Dst: "10.55.0.0/16", Dev: "eth0", Metric: 42}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("inverted = %+v, want %+v", got, want)
	}
}

// TestInvertPlanAnchorMissing:恢复依据锚定在观察事实上——计划要删的
// 事实不在变更前观察里,回退依据拒绝产出。
func TestInvertPlanAnchorMissing(t *testing.T) {
	before := Observation{}
	before.Links, _ = ParseAddrShow(mustFixture(t, "netns-addr-before.json"))

	intents := []Intent{{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.99.99.99/24"}}
	_, err := InvertPlan(planOf(intents), before)
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)

	// digest 锚同样先验:旧批不给回退依据。
	plan := planOf(intents)
	plan.Intents = nil
	_, err = InvertPlan(plan, before)
	wantCode(t, err, CodeApplyBlocked, ReasonPlanDigestMismatch)
}

// TestRenderRollbackDefaultRouteRestore:default 路由反演保留
// via/dev/metric 轴(断网批的恢复依据逐词可审计)。
func TestRenderRollbackDefaultRouteRestore(t *testing.T) {
	before := Observation{}
	before.Routes, _ = ParseRouteShow(mustFixture(t, "netns-route-step2.json"))

	intents := []Intent{{Kind: IntentKindRouteRemove, Dst: "default", Via: "10.0.0.1", Dev: "eth0"}}
	script, err := RenderRollbackScript(planOf(intents), before, time.Date(2026, 10, 7, 3, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("RenderRollbackScript: %v", err)
	}
	if !strings.Contains(script, "ip route add default via 10.0.0.1 dev eth0 metric 100\n") {
		t.Errorf("rollback line missing: %s", script)
	}
}
