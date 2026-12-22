package network

// dhcp-disable 组合词(远程安全流程,naslo-btz6;用户裁决 2026-10-11)的
// 全链路钉测:配对门(计划校验期 typed 拒绝,零效应)、执行腿组合批的
// 逐条重观察结算(写后必观察,三态)、回退反演(enable + 撤静态地址,
// 从计划冻结时的观察事实推导)、限时回退脚本字节(前提谓词 + 文件写/
// reload 行)、部分落地前缀含 dhcp 词的改期接管。
//
// naslo-iikt 世界模型(真机事实改写):netplan 布局上 static-address 词
// 落 networkd 配置面(Address= drop-in,与 dhcp drop-in 同锚),reload 后
// 静态地址是 networkd 自己的配置而存活——dhcpMidWorld/dhcpAfterPairWorld
// 的世界事实(静态存活)与真机一致,执行机制由内核 ip addr add 改道为
// 配置面 drop-in + reload(ftlq 真机钉定:内核级地址活不过任何配置变更
// 的 reload)。
//
// 假件复用:rollback_test.go(fakeRollbackApplier/fakeRollbackScheduler/
// memRollbackRecords)、apply_dhcp_test.go(dhcpApplySource,真机
// networkctl fixture)、apply_test.go(fakeCaller/wantCode)。观察输入用
// 真机 fixture(原则 9);组合批的中间/终态世界按真机字节形状内联构造
// (仅地址行按钉定格式变化,解析器不新增消费形态),真机腿归 VM 票。

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// pairedBatch 是组合词批(用户裁决 2026-10-11:关闭 DHCP 必须同时设置
// 静态地址;先加地址后关 DHCP,同链路同批)。
func pairedBatch() []Intent {
	return []Intent{
		{Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "192.168.79.50/24"},
		{Kind: IntentKindDHCPDisable, Link: "enp1s0"},
	}
}

// dhcpMidWorld 是组合批第一步落地后的世界:真机动态 fixture(nas-a,
// 2026-10-08)的事实,按 iproute2 -json 词形(naslo-ez8u,本宿主
// iproute2-7.2.0 实采词形对齐)转写,计划静态词并存——租约仍在(DHCP
// 尚未关),静态地址已由 networkd 从 Address= drop-in 编程到链路(netplan
// 布局落地形态,naslo-iikt)。
const dhcpMidWorld = `[
{"ifindex":1,"ifname":"lo","flags":["LOOPBACK","UP","LOWER_UP"],"mtu":65536,"qdisc":"noqueue","operstate":"UNKNOWN","link_type":"loopback","addr_info":[{"family":"inet","local":"127.0.0.1","prefixlen":8,"scope":"host","label":"lo","valid_life_time":4294967295,"preferred_life_time":4294967295},{"family":"inet6","local":"::1","prefixlen":128,"scope":"host","noprefixroute":true,"valid_life_time":4294967295,"preferred_life_time":4294967295}]},
{"ifindex":2,"ifname":"enp1s0","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"mtu":1500,"qdisc":"fq_codel","operstate":"UP","link_type":"ether","address":"52:54:00:77:00:11","broadcast":"ff:ff:ff:ff:ff:ff","altnames":["enx525400770011"],"addr_info":[{"family":"inet","local":"192.168.79.11","prefixlen":24,"metric":100,"broadcast":"192.168.79.255","scope":"global","dynamic":true,"label":"enp1s0","valid_life_time":3552,"preferred_life_time":3552},{"family":"inet","local":"192.168.79.50","prefixlen":24,"metric":100,"broadcast":"192.168.79.255","scope":"global","label":"enp1s0","valid_life_time":4294967295,"preferred_life_time":4294967295},{"family":"inet6","local":"fe80::5054:ff:fe77:11","prefixlen":64,"scope":"link","protocol":"kernel_ll","valid_life_time":4294967295,"preferred_life_time":4294967295}]}
]`

// dhcpAfterPairWorld 是组合批落地后的世界:租约地址被 networkd 移除
// (DHCP=no 的 t55k 实钉形态),静态地址存活且无 dynamic 旗标(配置面
// Address= 词经 reload 保留——naslo-iikt 修复后的真机预期世界,VM 腿
// 复验;-json 词形转写同上)。
const dhcpAfterPairWorld = `[
{"ifindex":1,"ifname":"lo","flags":["LOOPBACK","UP","LOWER_UP"],"mtu":65536,"qdisc":"noqueue","operstate":"UNKNOWN","link_type":"loopback","addr_info":[{"family":"inet","local":"127.0.0.1","prefixlen":8,"scope":"host","label":"lo","valid_life_time":4294967295,"preferred_life_time":4294967295},{"family":"inet6","local":"::1","prefixlen":128,"scope":"host","noprefixroute":true,"valid_life_time":4294967295,"preferred_life_time":4294967295}]},
{"ifindex":2,"ifname":"enp1s0","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"mtu":1500,"qdisc":"fq_codel","operstate":"UP","link_type":"ether","address":"52:54:00:77:00:11","broadcast":"ff:ff:ff:ff:ff:ff","altnames":["enx525400770011"],"addr_info":[{"family":"inet","local":"192.168.79.50","prefixlen":24,"metric":100,"broadcast":"192.168.79.255","scope":"global","label":"enp1s0","valid_life_time":4294967295,"preferred_life_time":4294967295},{"family":"inet6","local":"fe80::5054:ff:fe77:11","prefixlen":64,"scope":"link","protocol":"kernel_ll","valid_life_time":4294967295,"preferred_life_time":4294967295}]}
]`

// dhcpDropInRollbackLine 是 disable 反演的定时车回退行字节( enable 覆写
// 词写回 naslo-dhcp.conf + networkctl reload;drop-in 路径取自 before
// 观察台账的生效文件)。
const dhcpDropInRollbackLine = `printf "[Network]\nDHCP=ipv4\n" > "/run/systemd/network/10-netplan-enp1s0.network.d/naslo-dhcp.conf" && networkctl reload`

// testAddrDropInPath / testAddrDropInUndoLine 是 netplan 布局
// static-address 的配置面锚字节(naslo-iikt):每个 CIDR 独立落地;
// 撤销只移除本 CIDR 的 drop-in + reload(同锚纪律,与 dhcp drop-in 同目录)。
var (
	testAddrDropInPath = func() string {
		p, _ := addrDropInWith("/run/systemd/network/10-netplan-enp1s0.network", Intent{
			Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "192.168.79.50/24",
		})
		return p
	}()
	testAddrDropInUndoLine = `rm -f "` + testAddrDropInPath + `" && networkctl reload`
)

// TestRemoteApplyDhcpDisablePairingGate:配对门逐形状(计划校验期拒绝,
// 零观察零效应——诚实拒绝语义的保留形态,错误信息给出原因)。
func TestRemoteApplyDhcpDisablePairingGate(t *testing.T) {
	src := newDhcpApplySource(t, mustFixture(t, "node-addr-dynamic.json"))
	applier := &fakeRollbackApplier{}
	sched := &fakeRollbackScheduler{cancelWasPending: true}
	recs := &memRollbackRecords{}
	rc := newTestRemoteChange(t, src, applier, sched, recs)
	ctx := context.Background()

	t.Run("lone disable is refused at plan validation with the ruling reason", func(t *testing.T) {
		_, err := rc.Apply(ctx, []Intent{{Kind: IntentKindDHCPDisable, Link: "enp1s0"}}, true)
		e := wantCode(t, err, CodeApplyBlocked, ReasonRemoteDhcpDisableUnpaired)
		if !strings.Contains(e.Message, "static-address") {
			t.Errorf("message must name the missing pair: %q", e.Message)
		}
		if e.Details["link"] != "enp1s0" || e.Details["index"] != "0" {
			t.Errorf("details = %v, want link=enp1s0 index=0", e.Details)
		}
	})

	t.Run("an address on another link is not a pair", func(t *testing.T) {
		_, err := rc.Apply(ctx, []Intent{
			{Kind: IntentKindAddrAdd, Link: "eth9", Addr: "10.0.0.50/24"},
			{Kind: IntentKindDHCPDisable, Link: "enp1s0"},
		}, true)
		wantCode(t, err, CodeApplyBlocked, ReasonRemoteDhcpDisableUnpaired)
	})

	t.Run("the static address must land before the disable (order matters)", func(t *testing.T) {
		_, err := rc.Apply(ctx, []Intent{
			{Kind: IntentKindDHCPDisable, Link: "enp1s0"},
			{Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "192.168.79.50/24"},
		}, true)
		wantCode(t, err, CodeApplyBlocked, ReasonRemoteDhcpDisableUnpaired)
	})

	t.Run("an address axis carried on the disable word is vocabulary damage", func(t *testing.T) {
		_, err := rc.Apply(ctx, []Intent{
			{Kind: IntentKindDHCPDisable, Link: "enp1s0", Addr: "192.168.79.50/24"},
		}, true)
		e := wantCode(t, err, CodeIntentInvalid, "")
		if !strings.Contains(e.Message, "static-address") {
			t.Errorf("message must name the own word for a static address: %q", e.Message)
		}
	})

	t.Run("an incomplete static address is a shape refusal", func(t *testing.T) {
		_, err := rc.Apply(ctx, []Intent{
			{Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "192.168.79.50"}, // 缺掩码长度
			{Kind: IntentKindDHCPDisable, Link: "enp1s0"},
		}, true)
		e := wantCode(t, err, CodeIntentInvalid, "")
		if !strings.Contains(e.Message, "CIDR") {
			t.Errorf("message must name the incomplete axis: %q", e.Message)
		}
	})

	if len(sched.digests) != 0 || len(applier.plans) != 0 || recs.rec != nil || src.calls != 0 {
		t.Fatalf("gate refusals must be zero-effect: schedule=%d apply=%d rec=%+v obs=%d",
			len(sched.digests), len(applier.plans), recs.rec, src.calls)
	}
}

// TestRemoteApplyPairedDhcpDisableHappy:配对批放行——登记先于应用、
// 脚本前提=两个承诺事实(静态地址的配置面锚在场/租约已除)、回退行先
// 恢复 DHCP 再撤静态 drop-in(反演序=管理连续性;内核地址不进前提——
// ftlq R3 的锚失效教训:锚必须落在变更自身可持久的证据上)。
func TestRemoteApplyPairedDhcpDisableHappy(t *testing.T) {
	src := newDhcpApplySource(t, mustFixture(t, "node-addr-dynamic.json"))
	applier := &fakeRollbackApplier{}
	sched := &fakeRollbackScheduler{cancelWasPending: true}
	recs := &memRollbackRecords{}
	rc := newTestRemoteChange(t, src, applier, sched, recs)

	got, err := rc.Apply(context.Background(), pairedBatch(), true)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got.PlanDigest != PlanDigest(pairedBatch()) {
		t.Errorf("digest = %s", got.PlanDigest)
	}
	if len(sched.digests) != 1 || len(applier.plans) != 1 {
		t.Fatalf("schedule=%d apply=%d, want 1/1", len(sched.digests), len(applier.plans))
	}
	script := sched.scripts[0]
	for _, w := range []string{
		"dhcp_lease_present() {",
		// 链路在场守卫覆盖组合词的链路(链路消失时租约谓词空输入会假阴)。
		`ip link show dev "enp1s0" >/dev/null 2>&1 || drift "link:enp1s0"`,
		// 前提=两个承诺事实,按批序;静态词的锚在配置面(drop-in 文件),
		// 不是内核地址(netplan reload 清内核级外来地址,ftlq R1)。
		`test -f "` + testAddrDropInPath + `" || drift "0:addr-config:enp1s0:192.168.79.50/24"`,
		`dhcp_lease_present "enp1s0" && drift "1:dhcp-active:enp1s0"`,
		// 回退行:enable 覆写词写回 + reload;静态地址撤销 = rm drop-in + reload。
		dhcpDropInRollbackLine + " || failed=$((failed+1))",
		testAddrDropInUndoLine + " || failed=$((failed+1))",
	} {
		if !strings.Contains(script, w) {
			t.Errorf("script missing %q:\n%s", w, script)
		}
	}
	// 内核地址前提不回潮(R3 的失效锚,红线)。
	if strings.Contains(script, `addr_present "enp1s0" "192.168.79.50/24"`) {
		t.Errorf("the kernel addr premise must not come back (the ftlq R3 anchor):\n%s", script)
	}
	// 回退序:先恢复 DHCP(租约回来),再撤静态 drop-in(地址随配置收敛)。
	dhcpIdx := strings.Index(script, dhcpDropInRollbackLine)
	rmIdx := strings.Index(script, testAddrDropInUndoLine)
	if dhcpIdx == -1 || rmIdx == -1 || dhcpIdx > rmIdx {
		t.Errorf("rollback must restore DHCP before removing the static drop-in:\n%s", script)
	}
	if recs.rec == nil || recs.rec.State != RollbackStateScheduled || recs.rec.PlanDigest != got.PlanDigest {
		t.Fatalf("record = %+v, want scheduled for this digest", recs.rec)
	}
}

// TestInvertPairedDhcpDisablePlan:组合批反演 = 逆序 [恢复 DHCP, 删静态
// 地址];每条反演在 before 观察中核证——before 无动态租约时 enable 反演
// 不可证,回退依据拒绝产出(锚定观察事实,不锚定计划假设)。
func TestInvertPairedDhcpDisablePlan(t *testing.T) {
	dynamic := newDhcpApplySource(t, mustFixture(t, "node-addr-dynamic.json")).observeDhcp(t)
	inverted, err := InvertPlan(planOf(pairedBatch()), dynamic)
	if err != nil {
		t.Fatalf("InvertPlan: %v", err)
	}
	want := []Intent{
		{Kind: IntentKindDHCPEnable, Link: "enp1s0"},
		{Kind: IntentKindAddrRemove, Link: "enp1s0", Addr: "192.168.79.50/24"},
	}
	if len(inverted) != len(want) {
		t.Fatalf("inverted = %+v, want %+v", inverted, want)
	}
	for i := range want {
		if inverted[i] != want[i] {
			t.Errorf("inverted[%d] = %+v, want %+v", i, inverted[i], want[i])
		}
	}

	static := newDhcpApplySource(t, mustFixture(t, "node-addr-static.json")).observeDhcp(t)
	_, err = InvertPlan(planOf(pairedBatch()), static)
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)
}

// TestTimedScriptDhcpAnchorMissing:动态租约在场(enable 反演可证)而
// networkd 台账缺席(drop-in 锚不可证)——恢复词由计划冻结时的观察台账
// 推导,台账缺席拒绝产出回退依据,不凭计划输入想象路径。
func TestTimedScriptDhcpAnchorMissing(t *testing.T) {
	before := Observation{}
	var lerr error
	before.Links, lerr = ParseAddrShow(mustFixture(t, "node-addr-dynamic.json"))
	if lerr != nil {
		t.Fatalf("ParseAddrShow: %v", lerr)
	}
	_, err := RenderTimedRollbackScript(planOf(pairedBatch()), before, TimedScriptOptions{
		ScriptPath: "/rb/x.sh", OutcomePath: "/rb/x.outcome",
		GeneratedAt: time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC),
		Deadline:    time.Date(2026, 10, 11, 0, 5, 0, 0, time.UTC), DelaySeconds: 300,
	})
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)
}

// TestRemoteApplyPartialLandingReschedulesWithDhcpPrefix:组合词落在已证
// 前缀内的部分落地——改期脚本的前提=前缀事实(静态词的配置面锚在场+
// 租约已除),未落地意图不做前提;反演接管先恢复 DHCP 再撤静态 drop-in。
func TestRemoteApplyPartialLandingReschedulesWithDhcpPrefix(t *testing.T) {
	// 批 = [add .50, dhcp-disable, add .60];前两条落地,第三条未生效
	// (改期重观察的世界:.50 在、租约除、.60 未落)。
	src := newDhcpApplySource(t,
		mustFixture(t, "node-addr-dynamic.json"),
		dhcpAfterPairWorld,
	)
	applier := &fakeRollbackApplier{
		failWith: errs.E(CodeApplyBlocked,
			"intent 2 did not take effect", "reason", ReasonIntentNotEffective, "index", "2"),
		failPending: 2,
	}
	sched := &fakeRollbackScheduler{cancelWasPending: true}
	recs := &memRollbackRecords{}
	rc := newTestRemoteChange(t, src, applier, sched, recs)

	batch := append(pairedBatch(), Intent{Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "192.168.79.60/24"})
	_, err := rc.Apply(context.Background(), batch, true)
	e := wantCode(t, err, CodeApplyBlocked, ReasonIntentNotEffective)
	if e.Details["rollback"] == "" {
		t.Errorf("apply error must carry the reschedule fact: %+v", e.Details)
	}
	if len(sched.cancels) != 1 || len(sched.digests) != 2 {
		t.Fatalf("cancel=%d schedule=%d, want cancel 1 + reschedule 1", len(sched.cancels), len(sched.digests))
	}
	rescheduled := sched.scripts[1]
	for _, w := range []string{
		`test -f "` + testAddrDropInPath + `" || drift "0:addr-config:enp1s0:192.168.79.50/24"`,
		`dhcp_lease_present "enp1s0" && drift "1:dhcp-active:enp1s0"`,
		dhcpDropInRollbackLine,
		testAddrDropInUndoLine,
	} {
		if !strings.Contains(rescheduled, w) {
			t.Errorf("rescheduled script missing %q:\n%s", w, rescheduled)
		}
	}
	// 未落地的事实不做前提(否则到期必然 drift-stop,前缀无人回滚)。
	if strings.Contains(rescheduled, "192.168.79.60") {
		t.Errorf("rescheduled script must not premise the un-landed intent:\n%s", rescheduled)
	}
	if recs.rec == nil || recs.rec.PartialNote == "" {
		t.Errorf("record must carry the partial note: %+v", recs.rec)
	}
}

// TestApplyPairedDhcpDisableSettlesByReobservation:执行腿组合批逐条写
// 后必观察——netplan 布局的静态词经 Address= drop-in + reload 落配置面
// (naslo-iikt;不再有内核 ip addr add 呼叫),以读回在场结算;DHCP
// disable 以读回无租约结算(有界窗内第一轮即成立,单测零真实等待)。
func TestApplyPairedDhcpDisableSettlesByReobservation(t *testing.T) {
	src := newDhcpApplySource(t,
		mustFixture(t, "node-addr-dynamic.json"), // 基线:租约在场、静态缺席
		dhcpMidWorld,                             // 地址落地:静态在场、租约仍在
		dhcpAfterPairWorld,                       // 关 DHCP:租约被移除、静态存活
	)
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	receipt, err := a.Apply(context.Background(), planOf(pairedBatch()))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if receipt.PlanDigest != PlanDigest(pairedBatch()) {
		t.Error("receipt digest mismatch")
	}
	if len(caller.calls) != 4 {
		t.Fatalf("helper calls = %d, want 4 (addr drop-in write+reload, dhcp drop-in write+reload)", len(caller.calls))
	}
	raw, _ := json.Marshal(helper.FileWritePayload{
		Path:    testAddrDropInPath,
		Content: []byte("[Network]\nAddress=192.168.79.50/24\n"),
		Mode:    0o644,
	})
	if caller.calls[0].action != helper.ActionFileWrite || string(caller.calls[0].payload) != string(raw) {
		t.Errorf("call 0 = %s %s, want the Address= drop-in write", caller.calls[0].action, caller.calls[0].payload)
	}
	if caller.calls[1].action != helper.ActionNetworkctlReload {
		t.Errorf("call 1 = %s, want networkctl reload (the address drop-in)", caller.calls[1].action)
	}
	raw, _ = json.Marshal(helper.FileWritePayload{
		Path:    "/run/systemd/network/10-netplan-enp1s0.network.d/naslo-dhcp.conf",
		Content: []byte("[Network]\nDHCP=no\n"),
		Mode:    0o644,
	})
	if caller.calls[2].action != helper.ActionFileWrite || string(caller.calls[2].payload) != string(raw) {
		t.Errorf("call 2 = %s %s, want the DHCP=no override drop-in", caller.calls[2].action, caller.calls[2].payload)
	}
	if caller.calls[3].action != helper.ActionNetworkctlReload {
		t.Errorf("call 3 = %s, want networkctl reload", caller.calls[3].action)
	}
	if src.calls != 3 {
		t.Errorf("observation rounds = %d, want 3 (baseline + one settle round per intent)", src.calls)
	}
}

// TestApplyPairedDhcpDisableNotEffectiveIsHonest:静态地址(配置面)落地
// 而租约不落(结算窗耗尽)= 未生效如实,已证前缀(静态地址)如实携带,
// 绝不折成成功;窗口由包级变量收窄,单测零真实等待。
func TestApplyPairedDhcpDisableNotEffectiveIsHonest(t *testing.T) {
	oldWindow, oldPoll := netdSettleWindow, netdSettlePoll
	netdSettleWindow, netdSettlePoll = 20*time.Millisecond, 5*time.Millisecond
	defer func() { netdSettleWindow, netdSettlePoll = oldWindow, oldPoll }()

	src := newDhcpApplySource(t,
		mustFixture(t, "node-addr-dynamic.json"),
		dhcpMidWorld, // 恒中间态:地址在、租约不落
	)
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	_, err = a.Apply(context.Background(), planOf(pairedBatch()))
	e := wantCode(t, err, CodeApplyBlocked, ReasonIntentNotEffective)
	if e.Details["confirmedCount"] != "1" {
		t.Errorf("confirmedCount = %q, want 1 (the static address landed)", e.Details["confirmedCount"])
	}
	if e.Details["index"] != "1" {
		t.Errorf("index = %q, want 1 (the disable)", e.Details["index"])
	}
}

// TestApplyPairedDhcpDisableUncertainWhenObservationFails:效应已派发
// (file.write+reload)而结算重观察拿不到答案 = UNCERTAIN,已证前缀如
// 实携带;证据缺口 fail-closed,不把未知读成成功(纪律 4/5)。
func TestApplyPairedDhcpDisableUncertainWhenObservationFails(t *testing.T) {
	src := newDhcpApplySource(t,
		mustFixture(t, "node-addr-dynamic.json"),
		dhcpMidWorld,
	)
	src.addrErrs = []error{nil, nil, errors.New("ip addr show: host vanished")}
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	_, err = a.Apply(context.Background(), planOf(pairedBatch()))
	e := wantCode(t, err, errs.CodeOperationUncertain, ReasonSettleUnproven)
	if e.Details["confirmedCount"] != "1" {
		t.Errorf("confirmedCount = %q, want 1", e.Details["confirmedCount"])
	}
}

// TestApplyPairedDhcpDisableHelperDiesAtDropIn:静态地址的 drop-in 编排
// 已完成(写+reload)、disable 的 drop-in 写遭遇 helper 拨号失败——依赖
// 缺席 typed 上浮,已确认前缀(静态地址)如实携带(远程流程据此把定时
// 回退改期到前缀,静态地址不因 disable 失败而失去回退保护)。
func TestApplyPairedDhcpDisableHelperDiesAtDropIn(t *testing.T) {
	src := newDhcpApplySource(t,
		mustFixture(t, "node-addr-dynamic.json"),
		dhcpMidWorld,
	)
	dialErr := &net.OpError{Op: "dial", Net: "unix", Err: errors.New("connect: connection refused")}
	// addr drop-in 写+reload 成功(世界翻到 mid:静态在场),disable 的
	// file.write 拨号失败。
	caller := &fakeCaller{script: []error{nil, nil, nil, dialErr}}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	_, err = a.Apply(context.Background(), planOf(pairedBatch()))
	e := wantCode(t, err, errs.CodeDependencyBlocked, ReasonHelperUnreachable)
	if e.Details["index"] != "1" || e.Details["confirmedCount"] != "1" {
		t.Errorf("details = %v, want index=1 confirmedCount=1 (the landed static address)", e.Details)
	}
}

// TestPreviewReloadProjectionCompensation:reload 清外来地址世界的存活
// 推演(naslo-iikt;ftlq R1/R2 真机事实)——托管链路上凡批会经 reload,
// 推演只算配置面地址(动态租约/落配置面的静态词);不可证明归属的内核
// 级静态从存活簿清除;未托管链路与非 reload 批不受补偿。
func TestPreviewReloadProjectionCompensation(t *testing.T) {
	dynamic := newDhcpApplySource(t, mustFixture(t, "node-addr-dynamic.json")).observeDhcp(t)

	t.Run("the paired batch survives on the config-face static alone", func(t *testing.T) {
		preview, err := PreviewApply(dynamic, pairedBatch())
		if err != nil {
			t.Fatalf("PreviewApply: %v", err)
		}
		if preview.Blocked || !preview.Survives {
			t.Fatalf("preview = %+v, want the paired batch alive", preview)
		}
		// 租约被 disable 移除,存活路径只有配置面静态词。
		if len(preview.SurvivingPaths) != 1 || preview.SurvivingPaths[0].Addr != "192.168.79.50/24" {
			t.Fatalf("surviving paths = %+v, want only the config-face static", preview.SurvivingPaths)
		}
	})

	t.Run("a lone disable is a guaranteed management-loss batch", func(t *testing.T) {
		preview, err := PreviewApply(dynamic, []Intent{{Kind: IntentKindDHCPDisable, Link: "enp1s0"}})
		if err != nil {
			t.Fatalf("PreviewApply: %v", err)
		}
		if !preview.Blocked || preview.Survives {
			t.Fatalf("preview = %+v, want the lone disable locked out", preview)
		}
	})

	t.Run("a kernel-level static is not a surviving path across a reload", func(t *testing.T) {
		// 静态世界:唯一地址是不可证明归属的内核级 .11——enable 的 reload
		// 清掉它(ftlq R1:DHCP 保持 yes 时也一样),推演不得把它算存活。
		static := newDhcpApplySource(t, mustFixture(t, "node-addr-static.json")).observeDhcp(t)
		preview, err := PreviewApply(static, []Intent{{Kind: IntentKindDHCPEnable, Link: "enp1s0"}})
		if err != nil {
			t.Fatalf("PreviewApply: %v", err)
		}
		if !preview.Blocked || preview.Survives {
			t.Fatalf("preview = %+v, want the kernel-only management path refused", preview)
		}
		// 配对 [static-address, enable] 落配置面即存活(enable 词形)。
		preview, err = PreviewApply(static, []Intent{
			{Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "192.168.79.50/24"},
			{Kind: IntentKindDHCPEnable, Link: "enp1s0"},
		})
		if err != nil {
			t.Fatalf("PreviewApply(paired enable): %v", err)
		}
		if preview.Blocked || !preview.Survives {
			t.Fatalf("preview = %+v, want the paired enable alive", preview)
		}
	})

	t.Run("a lone static-address lands config-face and survives the reload", func(t *testing.T) {
		preview, err := PreviewApply(dynamic, []Intent{
			{Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "192.168.79.50/24"},
		})
		if err != nil {
			t.Fatalf("PreviewApply: %v", err)
		}
		if preview.Blocked || !preview.Survives {
			t.Fatalf("preview = %+v, want the lone static alive (lease + config-face static)", preview)
		}
		if len(preview.SurvivingPaths) != 2 {
			t.Fatalf("surviving paths = %+v, want lease + static", preview.SurvivingPaths)
		}
	})

	t.Run("the step-through preview inherits the landed config-face address", func(t *testing.T) {
		// 组合批第二步的步进预检形态:世界已翻到 mid(租约+静态),剩余批
		// = [disable];执行腿已落配置面的 .50 经前缀知识继承,存活推演
		// 不把自家 drop-in 地址误当内核外来地址清掉(否则组合批第二步必
		// 被存活门拦停)。
		mid := newDhcpApplySource(t, dhcpMidWorld).observeDhcp(t)
		preview, err := previewApply(mid, []Intent{{Kind: IntentKindDHCPDisable, Link: "enp1s0"}},
			map[string]map[string]bool{"enp1s0": {"192.168.79.50/24": true}})
		if err != nil {
			t.Fatalf("previewApply: %v", err)
		}
		if preview.Blocked || !preview.Survives {
			t.Fatalf("preview = %+v, want the disable step alive on the inherited config face", preview)
		}
		if len(preview.SurvivingPaths) != 1 || preview.SurvivingPaths[0].Addr != "192.168.79.50/24" {
			t.Fatalf("surviving paths = %+v, want only the inherited static", preview.SurvivingPaths)
		}
	})
}

// TestTimedScriptNetplanAddrConfigFaceAnchor:netplan 布局 static-address
// 的前提锚与撤销行钉在配置面字节上(test -f drop-in / rm drop-in +
// reload),内核地址前提与 ip addr del 不回潮(naslo-iikt;ftlq R3 的
// 教训:锚必须在变更自身可持久的证据上)。
func TestTimedScriptNetplanAddrConfigFaceAnchor(t *testing.T) {
	before := newDhcpApplySource(t, mustFixture(t, "node-addr-dynamic.json")).observeDhcp(t)
	script := timedScript(t, []Intent{
		{Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "192.168.79.50/24"},
	}, before)
	for _, w := range []string{
		`test -f "` + testAddrDropInPath + `" || drift "0:addr-config:enp1s0:192.168.79.50/24"`,
		testAddrDropInUndoLine + " || failed=$((failed+1))",
	} {
		if !strings.Contains(script, w) {
			t.Errorf("script missing %q:\n%s", w, script)
		}
	}
	for _, banned := range []string{
		`addr_present "enp1s0" "192.168.79.50/24"`,
		"ip addr del 192.168.79.50/24",
	} {
		if strings.Contains(script, banned) {
			t.Errorf("script must not anchor the netplan static on the kernel face (%q):\n%s", banned, script)
		}
	}
}

// TestRenderRollbackScriptRefusesNetplanAddrWord:纯 ip 脚本车对配置面
// static-address 词 typed 拒绝(撤销 = drop-in 移除 + reload,非 ip 单
// 命令;dhcp 词同款裁决,回退车=宿主定时车)。
func TestRenderRollbackScriptRefusesNetplanAddrWord(t *testing.T) {
	before := newDhcpApplySource(t, mustFixture(t, "node-addr-dynamic.json")).observeDhcp(t)
	_, err := RenderRollbackScript(planOf(pairedBatch()), before, time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC))
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)
	// 非 netplan 世界(无 networkd 台账)的纯 ip 车不受影响。
	plain := rollbackFixtures(t)
	if _, err := RenderRollbackScript(planOf([]Intent{
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.99/24"},
	}), plain, time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("RenderRollbackScript(kernel landing): %v", err)
	}
}
