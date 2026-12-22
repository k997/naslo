package network

// DHCP 写腿(批 3 产品词表)的预检/执行/回退钉测:与 apply_link_test.go
// 同一纪律——假 helper caller + 假 Source,结算从不 self-assert:addr 面
// 走真实字节 fixture(静态世界 = netns-link-addr-show.json;动态世界 =
// node-addr-dynamic.txt,nas-a 真机逐字节采集 2026-10-08,batch 3 竖切
// 的快照原文);networkd 面走真机 networkctl status fixture(管理态/
// 未管理态两件)。租约的墙钟时间由结算窗变量收窄,单测不真等。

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

// dhcpApplySource 是 addr 面逐轮推进的假源:networkd 面按链返回真机
// fixture(enp1s0 托管/lo 未管理),nft/detail 面静态。
type dhcpApplySource struct {
	addrStates []string // 每轮 ObserveNetwork 消费一件(越界复用末件)
	addrErrs   []error  // 可选:按轮次的 IPAddr 源失败(nil=成功)
	route      string
	nft        string
	detail     string
	nctl       map[string]string // 链路 → networkctl status fixture
	calls      int
}

func newDhcpApplySource(t *testing.T, addrStates ...string) *dhcpApplySource {
	t.Helper()
	return &dhcpApplySource{
		addrStates: addrStates,
		route:      mustFixtureRoute(t),
		nft:        mustFixture(t, "netns-nft-ruleset.txt"),
		detail:     mustFixture(t, "netns-link-detail.txt"),
		nctl: map[string]string{
			"enp1s0": mustFixture(t, "networkctl-status-nas-a.txt"),
			"lo":     mustFixture(t, "networkctl-status-lo-unmanaged.txt"),
		},
	}
}

func (f *dhcpApplySource) round() int {
	i := f.calls - 1
	if i < 0 {
		i = 0
	}
	if i >= len(f.addrStates) {
		i = len(f.addrStates) - 1
	}
	return i
}

func (f *dhcpApplySource) IPAddr(_ context.Context) (string, error) {
	round := f.calls
	f.calls++
	if round < len(f.addrErrs) && f.addrErrs[round] != nil {
		return "", f.addrErrs[round]
	}
	return f.addrStates[f.round()], nil
}

func (f *dhcpApplySource) IPDetailLink(context.Context) (string, error) {
	return f.detail, nil
}

func (f *dhcpApplySource) IPRoute(context.Context) (string, error) {
	return f.route, nil
}

func (f *dhcpApplySource) ProcNetDev(context.Context) (string, error) {
	return "", errors.New("proc not served by this fake")
}

func (f *dhcpApplySource) NftRuleset(_ context.Context) (string, error) {
	return f.nft, nil
}

func (f *dhcpApplySource) NetworkctlStatus(_ context.Context, link string) (string, error) {
	raw, ok := f.nctl[link]
	if !ok {
		return "", errors.New("networkctl: no fixture for link " + link)
	}
	return raw, nil
}

func (f *dhcpApplySource) observeDhcp(t *testing.T) Observation {
	t.Helper()
	obs, err := ObserveNetwork(context.Background(), f)
	if err != nil {
		t.Fatalf("ObserveNetwork(round %d): %v", f.calls, err)
	}
	return obs
}

// TestObserveNetworkctlStatusPinned:networkd 面的解析钉测(真机 bytes)——
// 托管链路映射生效 .network basename;未管理链路(n/a)不进台账。
func TestObserveNetworkctlStatusPinned(t *testing.T) {
	managed, err := ParseNetworkctlStatus(mustFixture(t, "networkctl-status-nas-a.txt"))
	if err != nil {
		t.Fatalf("ParseNetworkctlStatus(managed): %v", err)
	}
	if managed["enp1s0"] != "/run/systemd/network/10-netplan-enp1s0.network" {
		t.Errorf("managed = %v, want enp1s0 → /run/systemd/network/10-netplan-enp1s0.network", managed)
	}
	unmanaged, err := ParseNetworkctlStatus(mustFixture(t, "networkctl-status-lo-unmanaged.txt"))
	if err != nil {
		t.Fatalf("ParseNetworkctlStatus(unmanaged): %v", err)
	}
	if _, ok := unmanaged["lo"]; ok {
		t.Errorf("unmanaged lo must not enter the ledger: %v", unmanaged)
	}
}

// TestObserveNetworkNetworkdPlane:NetworkdSource 集成——面在册
// (HaveNetworkd+NetworkdConfigs),源缺席 = 面如实缺席。
func TestObserveNetworkNetworkdPlane(t *testing.T) {
	src := newDhcpApplySource(t, mustFixture(t, "node-addr-dynamic.json"))
	obs := src.observeDhcp(t)
	if !obs.HaveNetworkd || obs.NetworkdConfigs["enp1s0"] != "/run/systemd/network/10-netplan-enp1s0.network" {
		t.Fatalf("networkd plane = %+v have=%v", obs.NetworkdConfigs, obs.HaveNetworkd)
	}
	if !linkHasDynamicAddr(obs, "enp1s0") {
		t.Error("the real dynamic fixture must carry a dynamic lease on enp1s0")
	}
}

// dhcpEnablePairWorlds 是 netplan 布局 enable 词的世界序列(naslo-iikt
// 世界模型):staticPlus99 = Address= drop-in 落地后(.99 配置面静态在
// 场,基线 .11 内核静态原样);dynamicPlus99 = enable 结算后(租约回来,
// 配置面 .99 经 reload 存活——ftlq R1 的反面即本世界:配置面地址才是
// reload 存活面)。世界事实按真机 fixture(nas-a)内联构造,词形按
// iproute2 -json 实采形状转写(naslo-ez8u)。
const dhcpEnablePairWorlds = `[
{"ifindex":1,"ifname":"lo","flags":["LOOPBACK","UP","LOWER_UP"],"mtu":65536,"qdisc":"noqueue","operstate":"UNKNOWN","link_type":"loopback","addr_info":[{"family":"inet","local":"127.0.0.1","prefixlen":8,"scope":"host","label":"lo","valid_life_time":4294967295,"preferred_life_time":4294967295},{"family":"inet6","local":"::1","prefixlen":128,"scope":"host","noprefixroute":true,"valid_life_time":4294967295,"preferred_life_time":4294967295}]},
{"ifindex":2,"ifname":"enp1s0","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"mtu":1500,"qdisc":"fq_codel","operstate":"UP","link_type":"ether","address":"52:54:00:77:00:11","broadcast":"ff:ff:ff:ff:ff:ff","altnames":["enx525400770011"],"addr_info":[{"family":"inet","local":"192.168.79.11","prefixlen":24,"metric":100,"broadcast":"192.168.79.255","scope":"global","label":"enp1s0","valid_life_time":3552,"preferred_life_time":3552},{"family":"inet","local":"192.168.79.99","prefixlen":24,"metric":100,"broadcast":"192.168.79.255","scope":"global","label":"enp1s0","valid_life_time":4294967295,"preferred_life_time":4294967295},{"family":"inet6","local":"fe80::5054:ff:fe77:11","prefixlen":64,"scope":"link","protocol":"kernel_ll","valid_life_time":4294967295,"preferred_life_time":4294967295}]}
]`

const dhcpEnableSettledWorld = `[
{"ifindex":1,"ifname":"lo","flags":["LOOPBACK","UP","LOWER_UP"],"mtu":65536,"qdisc":"noqueue","operstate":"UNKNOWN","link_type":"loopback","addr_info":[{"family":"inet","local":"127.0.0.1","prefixlen":8,"scope":"host","label":"lo","valid_life_time":4294967295,"preferred_life_time":4294967295},{"family":"inet6","local":"::1","prefixlen":128,"scope":"host","noprefixroute":true,"valid_life_time":4294967295,"preferred_life_time":4294967295}]},
{"ifindex":2,"ifname":"enp1s0","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"mtu":1500,"qdisc":"fq_codel","operstate":"UP","link_type":"ether","address":"52:54:00:77:00:11","broadcast":"ff:ff:ff:ff:ff:ff","altnames":["enx525400770011"],"addr_info":[{"family":"inet","local":"192.168.79.11","prefixlen":24,"metric":100,"broadcast":"192.168.79.255","scope":"global","dynamic":true,"label":"enp1s0","valid_life_time":3552,"preferred_life_time":3552},{"family":"inet","local":"192.168.79.99","prefixlen":24,"metric":100,"broadcast":"192.168.79.255","scope":"global","label":"enp1s0","valid_life_time":4294967295,"preferred_life_time":4294967295},{"family":"inet6","local":"fe80::5054:ff:fe77:11","prefixlen":64,"scope":"link","protocol":"kernel_ll","valid_life_time":4294967295,"preferred_life_time":4294967295}]}
]`

// dhcpEnablePair 批:enable 在 netplan 布局必须携带落配置面的静态词——
// enable 的 reload 清内核级外来地址(ftlq R1 真机钉定),独词 enable 在
// 只有内核静态管理地址的链路上=必然断联批,存活推演拒绝;配对后存活
// 面是配置面地址。远程面的 enable 仍在词族门外,本批是执行腿词形。
func dhcpEnablePair() []Intent {
	return []Intent{
		{Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "192.168.79.99/24"},
		{Kind: IntentKindDHCPEnable, Link: "enp1s0"},
	}
}

// TestApplyDHCPEnableHappy:enable 编排 = file.write(幂等 drop-in,词形
// 逐字)+ networkctl reload;结算 = 有界窗内 addr.Dynamic 成立。批首的
// static-address 词按 netplan 布局落 Address= drop-in + reload(存活面)。
func TestApplyDHCPEnableHappy(t *testing.T) {
	src := newDhcpApplySource(t,
		mustFixture(t, "node-addr-static.json"), // 基线:静态世界(无动态租约)
		dhcpEnablePairWorlds,                    // .99 配置面落地:静态在场、租约未落
		dhcpEnableSettledWorld,                  // enable 结算:租约坐实、.99 存活
	)
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	plan := planOf(dhcpEnablePair())
	receipt, err := a.Apply(context.Background(), plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if receipt.PlanDigest != plan.PlanDigest {
		t.Error("receipt digest mismatch")
	}
	if len(caller.calls) != 4 {
		t.Fatalf("helper calls = %d, want 4 (addr drop-in write+reload, dhcp drop-in write+reload)", len(caller.calls))
	}
	addrPath, addrContent := addrDropInWith("/run/systemd/network/10-netplan-enp1s0.network", dhcpEnablePair()[0])
	raw, _ := json.Marshal(helper.FileWritePayload{
		Path:    addrPath,
		Content: []byte(addrContent),
		Mode:    0o644,
	})
	if string(caller.calls[0].payload) != string(raw) || caller.calls[0].action != helper.ActionFileWrite {
		t.Errorf("call 0 = %s %s, want the Address= drop-in", caller.calls[0].action, caller.calls[0].payload)
	}
	if caller.calls[1].action != helper.ActionNetworkctlReload {
		t.Errorf("call 1 = %s, want %s", caller.calls[1].action, helper.ActionNetworkctlReload)
	}
	raw, _ = json.Marshal(helper.FileWritePayload{
		Path:    "/run/systemd/network/10-netplan-enp1s0.network.d/naslo-dhcp.conf",
		Content: []byte("[Network]\nDHCP=ipv4\n"),
		Mode:    0o644,
	})
	if string(caller.calls[2].payload) != string(raw) {
		t.Errorf("file.write payload = %s, want %s", caller.calls[2].payload, raw)
	}
	if caller.calls[3].action != helper.ActionNetworkctlReload {
		t.Errorf("call 3 = %s, want %s", caller.calls[3].action, helper.ActionNetworkctlReload)
	}
	if src.calls != 3 {
		t.Errorf("observation rounds = %d, want 3 (baseline + one settle round per intent)", src.calls)
	}
}

// TestApplyLoneDhcpDisableRefusedBySurvival:netplan 布局的裸 disable 在
// 执行腿入口被存活推演拒绝(naslo-iikt)——disable 的 reload 移除一切
// 地址(ftlq R2 真机钉定),批后世界零配置面地址=必然断联批;远程面由
// 配对门拒绝,执行腿面由本闸兜底(同一条存活推演,零效应)。
func TestApplyLoneDhcpDisableRefusedBySurvival(t *testing.T) {
	src := newDhcpApplySource(t, mustFixture(t, "node-addr-dynamic.json")) // 恒动态世界
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	_, err = a.Apply(context.Background(), planOf([]Intent{{Kind: IntentKindDHCPDisable, Link: "enp1s0"}}))
	e := wantCode(t, err, CodeApplyBlocked, ReasonPlanDrift)
	if e.Details["intentReason"] != ReasonAdminPathLost {
		t.Errorf("intentReason = %v, want %s", e.Details["intentReason"], ReasonAdminPathLost)
	}
	if len(caller.calls) != 0 || src.calls != 1 {
		t.Fatalf("refusal must be zero-effect: calls=%d obs=%d", len(caller.calls), src.calls)
	}
}

// TestApplyDHCPSettleWindowExhausted:窗口耗尽如实 NotEffective(租约需要
// 可达的 DHCP 服务器)——绝不把「还在路上」折成成功,也不盲重试。配置面
// 静态词先行落地(index 0 确认),enable 未生效如实携带 index+confirmedCount。
func TestApplyDHCPSettleWindowExhausted(t *testing.T) {
	oldWindow, oldPoll := netdSettleWindow, netdSettlePoll
	netdSettleWindow, netdSettlePoll = 20*time.Millisecond, 5*time.Millisecond
	defer func() { netdSettleWindow, netdSettlePoll = oldWindow, oldPoll }()

	src := newDhcpApplySource(t,
		mustFixture(t, "node-addr-static.json"), // 基线:静态世界
		dhcpEnablePairWorlds,                    // 恒中间态:.99 落地、租约不落
	)
	caller := &fakeCaller{}
	a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}
	_, err = a.Apply(context.Background(), planOf(dhcpEnablePair()))
	e := wantCode(t, err, CodeApplyBlocked, ReasonIntentNotEffective)
	if !strings.Contains(e.Message, "reachable DHCP server") {
		t.Errorf("message = %q, want the DHCP-server diagnosis", e.Message)
	}
	if e.Details["confirmedCount"] != "1" || e.Details["index"] != "1" {
		t.Errorf("details = %v, want the landed static prefix (confirmedCount=1, index=1)", e.Details)
	}
}

// TestPreviewDHCPRefusals:预检拒绝逐 token(真机 fixture 取证)。
func TestPreviewDHCPRefusals(t *testing.T) {
	dynamic := newDhcpApplySource(t, mustFixture(t, "node-addr-dynamic.json")).observeDhcp(t)
	static := newDhcpApplySource(t, mustFixture(t, "node-addr-static.json")).observeDhcp(t)

	arms := []struct {
		name   string
		obs    Observation
		intent Intent
		want   string
	}{
		{"enable on already-dynamic link", dynamic,
			Intent{Kind: IntentKindDHCPEnable, Link: "enp1s0"}, ReasonAlreadyPresent},
		{"disable on static link (nothing to disable)", static,
			Intent{Kind: IntentKindDHCPDisable, Link: "enp1s0"}, ReasonNotPresent},
		{"enable on unmanaged link (no drop-in anchor)", dynamic,
			Intent{Kind: IntentKindDHCPEnable, Link: "lo"}, ReasonEvidenceIncomplete},
		{"enable unknown link", dynamic,
			Intent{Kind: IntentKindDHCPEnable, Link: "noeth0"}, ReasonLinkUnknown},
	}
	for _, arm := range arms {
		preview, err := PreviewApply(arm.obs, []Intent{arm.intent})
		if err != nil {
			t.Fatalf("%s: PreviewApply: %v", arm.name, err)
		}
		if !preview.Blocked || preview.Intents[0].Reason != arm.want {
			t.Errorf("%s: verdict = %+v blocked=%v, want %s", arm.name, preview.Intents[0], preview.Blocked, arm.want)
		}
	}

	// 证据闸:源不实现 networkd 面(无 networkctl 宿主形态)→ DHCP 写
	// 意图整体不可用(纪律 7 的能力缺席语义)。
	plain := &plainLinkSource{addr: mustFixture(t, "node-addr-static.json"), route: mustFixtureRoute(t)}
	obsNoPlane, err := ObserveNetwork(context.Background(), plain)
	if err != nil {
		t.Fatalf("ObserveNetwork(plain): %v", err)
	}
	preview, err := PreviewApply(obsNoPlane, []Intent{{Kind: IntentKindDHCPEnable, Link: "enp1s0"}})
	if err != nil {
		t.Fatalf("PreviewApply(no plane): %v", err)
	}
	if !preview.Blocked || preview.Intents[0].Reason != ReasonEvidenceIncomplete {
		t.Fatalf("no-plane verdict = %+v, want %s", preview.Intents[0], ReasonEvidenceIncomplete)
	}
}

// TestInvertDHCPPlan:反演对称(enable↔disable,覆写词双向可证);
// 回退车拒绝裸脚本产物(编排=file.write+reload,非 ip/nft 单命令;
// helper 介导定时车 = dz8.2 接缝,§10 逐字)。
func TestInvertDHCPPlan(t *testing.T) {
	dynamic := newDhcpApplySource(t, mustFixture(t, "node-addr-dynamic.json")).observeDhcp(t)
	inverted, err := InvertPlan(planOf([]Intent{{Kind: IntentKindDHCPDisable, Link: "enp1s0"}}), dynamic)
	if err != nil {
		t.Fatalf("InvertPlan(disable): %v", err)
	}
	if len(inverted) != 1 || inverted[0] != (Intent{Kind: IntentKindDHCPEnable, Link: "enp1s0"}) {
		t.Fatalf("inverted = %+v, want dhcp-enable enp1s0", inverted)
	}

	static := newDhcpApplySource(t, mustFixture(t, "node-addr-static.json")).observeDhcp(t)
	inverted, err = InvertPlan(planOf([]Intent{{Kind: IntentKindDHCPEnable, Link: "enp1s0"}}), static)
	if err != nil {
		t.Fatalf("InvertPlan(enable): %v", err)
	}
	if len(inverted) != 1 || inverted[0] != (Intent{Kind: IntentKindDHCPDisable, Link: "enp1s0"}) {
		t.Fatalf("inverted(enable) = %+v, want dhcp-disable enp1s0", inverted)
	}

	_, err = RenderRollbackScript(planOf([]Intent{{Kind: IntentKindDHCPEnable, Link: "enp1s0"}}), static, time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC))
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)
}

// TestValidateDHCPIntentShapes:提交形校验(只携带链路轴)。
func TestValidateDHCPIntentShapes(t *testing.T) {
	ok := []Intent{
		{Kind: IntentKindDHCPEnable, Link: "enp1s0"},
		{Kind: IntentKindDHCPDisable, Link: "enp1s0"},
	}
	for _, in := range ok {
		if err := validateIntent(in); err != nil {
			t.Errorf("validateIntent(%+v) = %v, want nil", in, err)
		}
	}
	bad := []Intent{
		{Kind: IntentKindDHCPEnable},
		{Kind: IntentKindDHCPEnable, Link: "en/1"},
		{Kind: IntentKindDHCPDisable, Link: ""},
		// 地址轴不是 DHCP 词的轴:静态地址是独立词,挂在 DHCP 词上是词形
		// 污染,typed 拒绝(远程面按同批配对组合,rollback_dhcp_test.go)。
		{Kind: IntentKindDHCPDisable, Link: "enp1s0", Addr: "192.168.79.50/24"},
	}
	for _, in := range bad {
		err := validateIntent(in)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeIntentInvalid {
			t.Errorf("validateIntent(%+v) = %v, want %s", in, err, CodeIntentInvalid)
		}
	}
}

// netplanAddrFixture 重用 iproute2 实采的地址态,只把测试链路名映射到
// networkctl-status-nas-a.txt 同一台账中的 enp1s0。
func netplanAddrFixture(t *testing.T, name string) string {
	t.Helper()
	return strings.ReplaceAll(mustFixture(t, name), "eth0", "enp1s0")
}

func TestApplyNetplanStaticAddressesKeepPriorAddresses(t *testing.T) {
	oldWindow, oldPoll := netdSettleWindow, netdSettlePoll
	netdSettleWindow, netdSettlePoll = 20*time.Millisecond, time.Millisecond
	defer func() { netdSettleWindow, netdSettlePoll = oldWindow, oldPoll }()

	intents := []Intent{
		{Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "10.0.0.9/24"},
		{Kind: IntentKindAddrAdd, Link: "enp1s0", Addr: "10.0.0.10/24"},
	}

	t.Run("two addresses get independent config and rollback words", func(t *testing.T) {
		firstSrc := newDhcpApplySource(t,
			mustFixture(t, "node-addr-static.json"),         // baseline: no global IPv4 address
			netplanAddrFixture(t, "netns-addr-before.json"), // first address settled
		)
		caller := &fakeCaller{}
		firstApplier, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: firstSrc})
		if err != nil {
			t.Fatalf("NewHelperApplier(first batch): %v", err)
		}
		if _, err := firstApplier.Apply(context.Background(), planOf(intents[:1])); err != nil {
			t.Fatalf("Apply first static address: %v", err)
		}

		secondSrc := newDhcpApplySource(t,
			netplanAddrFixture(t, "netns-addr-before.json"), // prior batch's address is present
			netplanAddrFixture(t, "netns-addr-step1.json"),  // both addresses survive second reload
		)
		secondApplier, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: secondSrc})
		if err != nil {
			t.Fatalf("NewHelperApplier(second batch): %v", err)
		}
		if _, err := secondApplier.Apply(context.Background(), planOf(intents[1:])); err != nil {
			t.Fatalf("Apply second static address: %v", err)
		}
		if len(caller.calls) != 4 {
			t.Fatalf("helper calls = %d, want two writes and two reloads across both batches", len(caller.calls))
		}
		paths := make([]string, 0, 2)
		for i, in := range intents {
			var payload helper.FileWritePayload
			if err := json.Unmarshal(caller.calls[i*2].payload, &payload); err != nil {
				t.Fatalf("decode address %d write payload: %v", i, err)
			}
			wantPath, wantContent := addrDropInWith("/run/systemd/network/10-netplan-enp1s0.network", in)
			if caller.calls[i*2].action != helper.ActionFileWrite || payload.Path != wantPath || string(payload.Content) != wantContent {
				t.Errorf("address %s write = %+v, want path %q content %q", in.Addr, payload, wantPath, wantContent)
			}
			if caller.calls[i*2+1].action != helper.ActionNetworkctlReload {
				t.Errorf("address %s reload action = %q", in.Addr, caller.calls[i*2+1].action)
			}
			paths = append(paths, wantPath)
		}
		if paths[0] == paths[1] {
			t.Fatalf("addresses share one drop-in and overwrite each other: %q", paths[0])
		}

		before := newDhcpApplySource(t, mustFixture(t, "node-addr-static.json")).observeDhcp(t)
		script := timedScript(t, intents, before)
		for _, in := range intents {
			p, _ := addrDropInWith(before.NetworkdConfigs[in.Link], in)
			if !strings.Contains(script, `rm -f "`+p+`" && networkctl reload`) {
				t.Errorf("rollback script does not remove address %s drop-in %q:\n%s", in.Addr, p, script)
			}
		}
		secondUndo := strings.Index(script, `rm -f "`+paths[1]+`"`)
		firstUndo := strings.Index(script, `rm -f "`+paths[0]+`"`)
		if secondUndo == -1 || firstUndo == -1 || secondUndo > firstUndo {
			t.Errorf("rollback must remove address drop-ins in reverse application order:\n%s", script)
		}
	})

	t.Run("second address does not settle if the first disappeared", func(t *testing.T) {
		src := newDhcpApplySource(t,
			mustFixture(t, "node-addr-static.json"),
			netplanAddrFixture(t, "netns-addr-before.json"), // first address settled
			netplanAddrFixture(t, "netns-addr-step4.json"),  // only the second remains
		)
		caller := &fakeCaller{}
		a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
		if err != nil {
			t.Fatalf("NewHelperApplier: %v", err)
		}
		_, err = a.Apply(context.Background(), planOf(intents))
		e := wantCode(t, err, CodeApplyBlocked, ReasonIntentNotEffective)
		if e.Details["index"] != "1" || e.Details["confirmedCount"] != "1" {
			t.Errorf("details = %v, want failed second address with one confirmed prefix", e.Details)
		}
		if len(caller.calls) != 4 {
			t.Errorf("helper calls = %d, want both writes/reloads before settlement refusal", len(caller.calls))
		}
	})

	t.Run("a later batch does not settle if the earlier static address disappeared", func(t *testing.T) {
		src := newDhcpApplySource(t,
			netplanAddrFixture(t, "netns-addr-before.json"), // first batch's address is present
			netplanAddrFixture(t, "netns-addr-step4.json"),  // only the later address remains
		)
		caller := &fakeCaller{}
		a, err := NewHelperApplier(HelperApplierDeps{Caller: caller, Source: src})
		if err != nil {
			t.Fatalf("NewHelperApplier: %v", err)
		}
		_, err = a.Apply(context.Background(), planOf(intents[1:]))
		e := wantCode(t, err, CodeApplyBlocked, ReasonIntentNotEffective)
		if e.Details["index"] != "0" || e.Details["confirmedCount"] != "0" {
			t.Errorf("details = %v, want second-batch address with zero confirmed prefix", e.Details)
		}
	})
}
