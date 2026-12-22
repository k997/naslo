package main

// 网络动作族的本机竖切(unshare -rn netns,iproute2 真实二进制):真
// Client → 真 Server(execRunner spawn)→ 真内核 netlink → 真 `ip addr
// show` 读回。原则 9「后端行为差异实机钉死」的进程级钉子——argv 渲染、
// 词形门、spawn 三态、内核结局全走真实链路,不假 runner、不 fixture。
//
// 环境门:宿主无 unshare/unprivileged userns 不可用时跳过(与
// runner_test 的 lookBin 跳过同姿势);VM 实机腿(trixie 真机 root、
// golden iproute2 6.12.0 重采)归 tests/vm 的后续票,naslo-dz8.1 票注
// VM 腿 1-4 清单。
//
// 复现(is8 附录 A.1 同源):
//	unshare -rn sh -c 'ip link set lo up; ip addr add 10.99.99.1/24 dev lo'

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/network"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
)

// verticalIP resolves the real iproute2 binary for the slice (skip when
// the host has none — same posture as lookBin).
func verticalIP(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"/usr/sbin/ip", "/usr/bin/ip", "/bin/ip"} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	t.Skip("no iproute2 ip binary on this host")
	return ""
}

func unshareAvailable(t *testing.T) {
	t.Helper()
	if err := exec.Command("unshare", "-rn", "true").Run(); err != nil {
		t.Skipf("unshare -rn unavailable on this host: %v", err)
	}
}

// verticalNetworkSource keeps the real HostSource readers and routes nft
// ruleset observation through the helper action exercised by this vertical
// slice.
type verticalNetworkSource struct {
	network.HostSource
	client *helper.Client
}

func (s verticalNetworkSource) NftRuleset(ctx context.Context) (string, error) {
	raw, err := s.client.Call(ctx, helper.ActionFwRulesetShow, helper.FwRulesetPayload{})
	if err != nil {
		return "", err
	}
	var result struct {
		Output *string `json:"output"`
	}
	if err := jsonx.DecodeStrict(raw, &result); err != nil {
		return "", err
	}
	if result.Output == nil {
		return "", errors.New("helper firewall result omitted ruleset output")
	}
	return *result.Output, nil
}

// TestNetworkFamilyVerticalSlice runs the whole leg inside a fresh netns
// (re-exec self under unshare -rn), then proves: real add lands, real
// duplicate add is an observed kernel failure (INVOCATION_FAILED), real
// route add lands.
func TestNetworkFamilyVerticalSlice(t *testing.T) {
	if os.Getenv("NASLO_NETNS_VERTICAL") == "" {
		unshareAvailable(t)
		verticalIP(t)
		bin, err := os.Executable()
		if err != nil {
			t.Fatalf("executable: %v", err)
		}
		cmd := exec.Command("unshare", "-rn", bin, "-test.run", "TestNetworkFamilyVerticalSlice", "-test.timeout", "120s")
		cmd.Env = append(os.Environ(), "NASLO_NETNS_VERTICAL=1")
		out, err := cmd.CombinedOutput()
		if err != nil && !strings.Contains(string(out), "=== RUN") {
			// 子进程没跑起来(沙箱禁 userns 等):环境能力缺口,跳过。
			t.Skipf("netns slice unavailable in this environment: %v\n%s", err, out)
		}
		if err != nil {
			t.Fatalf("netns slice failed:\n%s", out)
		}
		t.Logf("netns slice output:\n%s", out)
		return
	}

	// —— 以下运行在 unshare -rn 的子进程里(本进程 uid 映射为 0)。
	ipBin := verticalIP(t)

	// 竖切夹具初始化(不经产品面:链路 up/down 不是本票四动作词表——
	// 新 netns 的 lo 是 DOWN,路由动词对 DOWN 出口是内核确定的 exit 2
	// 「Device for nexthop is not up」,先归位再验产品腿)。
	if out, err := exec.Command(ipBin, "link", "set", "lo", "up").CombinedOutput(); err != nil {
		t.Fatalf("harness setup (ip link set lo up): %v\n%s", err, out)
	}

	registry := helper.NewRegistry()
	if _, err := registry.RegisterNetworkFamily(helper.NetworkTools{IPTool: ipBin}); err != nil {
		t.Fatalf("register: %v", err)
	}
	socket := t.TempDir() + "/helper.sock"
	srv, err := helper.Serve(helper.ServerConfig{
		SocketPath: socket,
		AllowUIDs:  []int{os.Getuid()},
		Registry:   registry,
		Runner:     execRunner{},
		Audit:      func(string) {},
	})
	if err != nil {
		t.Fatalf("serve: %v", err)
	}
	defer srv.Close()

	client := helper.NewClient(socket)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 正腿:真 Client → 真 Server → 真 spawn → 真内核;结算证据是真实
	// `ip` 读回,不是 helper 应答。
	if _, err := client.Call(ctx, helper.ActionAddrAdd, helper.AddrPayload{Link: "lo", Addr: "10.99.99.1/24"}); err != nil {
		t.Fatalf("network.addr.add: %v", err)
	}
	if got := ipShow(t, ipBin, "addr", "show", "dev", "lo"); !strings.Contains(got, "inet 10.99.99.1/24") {
		t.Fatalf("addr add did not land per real re-observation:\n%s", got)
	}

	// 重复添加:内核拒绝是观察到的失败终态(INVOCATION_FAILED 透传)。
	var e *errs.Error
	_, callErr := client.Call(ctx, helper.ActionAddrAdd, helper.AddrPayload{Link: "lo", Addr: "10.99.99.1/24"})
	if !errors.As(callErr, &e) || e.Code != helper.CodeInvocationFailed {
		t.Fatalf("duplicate add err = %v, want %s", callErr, helper.CodeInvocationFailed)
	}

	// 路由正腿:真落真读回(UP 出口 + metric 轴逐词渲染)。
	if _, err := client.Call(ctx, helper.ActionRouteAdd, helper.RoutePayload{Dst: "10.55.0.0/16", Dev: "lo", Metric: 42}); err != nil {
		t.Fatalf("network.route.add: %v", err)
	}
	if got := ipShow(t, ipBin, "route", "show"); !strings.Contains(got, "10.55.0.0/16 dev lo") ||
		!strings.Contains(got, "metric 42") {
		t.Fatalf("route add did not land per real re-observation:\n%s", got)
	}
}

// ipShow runs a real read-only ip query (the settlement channel's raw
// form).
func ipShow(t *testing.T, ipBin string, args ...string) string {
	t.Helper()
	out, err := exec.Command(ipBin, args...).Output()
	if err != nil {
		t.Fatalf("ip %v: %v", args, err)
	}
	return string(out)
}

// TestLinkFamilyVerticalSlice(naslo-dz8.1 续作腿):network.link 四动作
// 与域侧 HelperApplier 编排的本机竖切——真 Client→真 Server→真 spawn→
// 真内核 netlink→真 `ip -d link show` 读回,领域结算经 HostSource(真
// executil 命令类)逐条重观察。同一 netns 内顺带钉防火墙枚举腿:`nft
// list ruleset` 真采集真解析(夹具表是测试自建的 scratch 表,产品面
// 没有任何防火墙写动作)。环境门与第一腿同款。
func TestLinkFamilyVerticalSlice(t *testing.T) {
	if os.Getenv("NASLO_NETNS_VERTICAL") == "" {
		unshareAvailable(t)
		verticalIP(t)
		bin, err := os.Executable()
		if err != nil {
			t.Fatalf("executable: %v", err)
		}
		cmd := exec.Command("unshare", "-rn", bin, "-test.run", "TestLinkFamilyVerticalSlice", "-test.timeout", "120s")
		cmd.Env = append(os.Environ(), "NASLO_NETNS_VERTICAL=1")
		out, err := cmd.CombinedOutput()
		if err != nil && !strings.Contains(string(out), "=== RUN") {
			t.Skipf("netns slice unavailable in this environment: %v\n%s", err, out)
		}
		if err != nil {
			t.Fatalf("netns slice failed:\n%s", out)
		}
		t.Logf("netns slice output:\n%s", out)
		return
	}

	// —— 以下运行在 unshare -rn 的子进程里(本进程 uid 映射为 0)。
	ipBin := verticalIP(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 竖切夹具(不经产品面):lo up;dummy9 up+地址(管理路径载体,存活
	// 预检的存活证据);dummy8 收编成员(内核钉死:成员必须 admin down
	// 才能收编);nft scratch 表(枚举腿夹具,产品面无防火墙写动作)。
	mustRun(t, ipBin, "link", "set", "lo", "up")
	mustRun(t, ipBin, "link", "add", "name", "dummy9", "type", "dummy")
	mustRun(t, ipBin, "link", "set", "dummy9", "up")
	mustRun(t, ipBin, "addr", "add", "10.99.0.9/24", "dev", "dummy9")
	mustRun(t, ipBin, "link", "add", "name", "dummy8", "type", "dummy")
	nftBin := verticalNft(t)
	mustRun(t, nftBin, "add", "table", "inet", "naslo_vslice")
	mustRun(t, nftBin, "add", "chain", "inet", "naslo_vslice", "input",
		"{ type filter hook input priority filter ; policy accept ; }")
	mustRun(t, nftBin, "add", "rule", "inet", "naslo_vslice", "input", "tcp dport 5000 accept")
	mustRun(t, nftBin, "add", "rule", "inet", "naslo_vslice", "input", "udp dport 5001 accept")

	registry := helper.NewRegistry()
	if _, err := registry.RegisterNetworkFamily(helper.NetworkTools{IPTool: ipBin}); err != nil {
		t.Fatalf("register addr/route: %v", err)
	}
	if _, err := registry.RegisterLinkFamily(helper.NetworkTools{IPTool: ipBin}); err != nil {
		t.Fatalf("register link: %v", err)
	}
	if _, err := registry.RegisterFirewallFamily(helper.NetworkTools{NftTool: nftBin}); err != nil {
		t.Fatalf("register firewall: %v", err)
	}
	socket := t.TempDir() + "/helper.sock"
	srv, err := helper.Serve(helper.ServerConfig{
		SocketPath: socket,
		AllowUIDs:  []int{os.Getuid()},
		Registry:   registry,
		Runner:     execRunner{},
		Audit:      func(string) {},
	})
	if err != nil {
		t.Fatalf("serve: %v", err)
	}
	defer srv.Close()
	client := helper.NewClient(socket)
	source := verticalNetworkSource{HostSource: network.HostSource{}, client: client}

	// 域侧执行腿:真实 ip 观察 + 经真 helper Client 的 nft 规则集观察,
	// 与真 helper client 组成 HelperApplier;结算=每动作后真实重观察。
	if got := network.RegisterCommandClasses(network.DefaultTools()); len(got) == 0 {
		t.Fatalf("observe command classes not registered: %v", got)
	}
	applier, err := network.NewHelperApplier(network.HelperApplierDeps{
		Caller: client,
		Source: source,
	})
	if err != nil {
		t.Fatalf("NewHelperApplier: %v", err)
	}

	intents := []network.Intent{
		{Kind: network.IntentKindBondCreate, Link: "bondv"},
		{Kind: network.IntentKindLinkMaster, Link: "dummy8", Parent: "bondv"},
		{Kind: network.IntentKindVLANCreate, Link: "bondv.50", Parent: "bondv", VlanID: 50},
		{Kind: network.IntentKindBridgeCreate, Link: "brv", STP: "on"},
		{Kind: network.IntentKindLinkMaster, Link: "bondv.50", Parent: "brv"},
	}
	plan := network.ApplyPlan{Intents: intents, PlanDigest: network.PlanDigest(intents), CreatedAt: time.Now()}
	if _, err := applier.Apply(ctx, plan); err != nil {
		t.Fatalf("Apply(link batch): %v", err)
	}

	// 写后必观察:独立读回证明四类设备与成员关系全部落地(真实 -d 明细
	// 解析,不是 helper 应答)。
	obs, err := network.ObserveNetwork(ctx, source)
	if err != nil {
		t.Fatalf("re-observe: %v", err)
	}
	assertLink(t, obs, "bondv", "bond", func(l network.Link) bool {
		return l.Detail != nil && l.Detail.BondMode == "balance-rr"
	})
	assertLink(t, obs, "dummy8", "dummy", func(l network.Link) bool { return l.Master == "bondv" })
	assertLink(t, obs, "bondv.50@bondv", "vlan", func(l network.Link) bool {
		return l.Detail != nil && l.Detail.VLANID == 50 && l.Detail.VLANProto == "802.1Q"
	})
	assertLink(t, obs, "brv", "bridge", func(l network.Link) bool {
		return l.Detail != nil && l.Detail.BridgeSTP
	})
	assertLink(t, obs, "bondv.50@bondv", "vlan", func(l network.Link) bool { return l.Master == "brv" })

	// 负向两臂:词形门拒(pre-spawn,零效应)/内核重复创建拒(观察到的
	// 失败终态)。
	var e *errs.Error
	_, err = client.Call(ctx, helper.ActionLinkAdd, helper.LinkPayload{Name: "x0", Kind: "macvlan"})
	if !errors.As(err, &e) || e.Code != helper.CodeHelperGateRefused {
		t.Fatalf("unknown kind err = %v, want %s", err, helper.CodeHelperGateRefused)
	}
	_, err = client.Call(ctx, helper.ActionLinkAdd, helper.LinkPayload{Name: "bondv", Kind: "bond"})
	if !errors.As(err, &e) || e.Code != helper.CodeInvocationFailed {
		t.Fatalf("duplicate link add err = %v, want %s", err, helper.CodeInvocationFailed)
	}

	// 防火墙枚举腿(只读):scratch 表的真实枚举形状——一表一链两规则。
	obs, err = network.ObserveNetwork(ctx, source)
	if err != nil {
		t.Fatalf("re-observe (firewall): %v", err)
	}
	if obs.Firewall == nil || len(obs.Firewall.Tables) != 1 {
		t.Fatalf("firewall enumeration = %+v, want one table", obs.Firewall)
	}
	tbl := obs.Firewall.Tables[0]
	if tbl.Family != "inet" || tbl.Name != "naslo_vslice" || len(tbl.Chains) != 1 || tbl.Chains[0].Rules != 2 {
		t.Fatalf("table summary = %+v, want inet/naslo_vslice, 1 chain, 2 rules", tbl)
	}
	if _, bad := obs.SourceErrs["firewall"]; bad {
		t.Fatalf("firewall plane must be complete: %v", obs.SourceErrs)
	}

	// 删除腿:真删真读回(设备缺席即成立;`ip link show <dev>` 对缺席
	// 设备 exit 1 + "does not exist",观察到的缺席就是结算证据)。
	if _, err := client.Call(ctx, helper.ActionLinkDel, helper.LinkDelPayload{Name: "bondv.50"}); err != nil {
		t.Fatalf("network.link.del: %v", err)
	}
	out, err := exec.Command(ipBin, "link", "show", "bondv.50").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "does not exist") {
		t.Fatalf("bondv.50 still present per real re-observation (err=%v):\n%s", err, out)
	}
}

// TestLinkPrimaryVerticalSlice(naslo-dz8.1 primary 执行轴,本票余残唯一
// 硬缺口的进程级钉子):network.link.primary 动作的真链路竖切——真
// Client→真 Server→真 spawn→真内核 netlink→真 `ip -d link show` 读回。
// 钉三件事(全部实机,unshare -rn netns,iproute2 7.2.0,2026-10-07;
// 原则 9;U4/p1-2 场景配方同源):
//
//	①  对真 bond 的已收编成员设 primary:exit 0 且 -d 明细回显
//	   `primary <member>` 键(结算锚实采——bond-primary 意图的唯一
//	   结算证据形态,收编后时点才可证);
//	②  非 bond 设备与不存在设备的 typed 拒绝逐字(实机:RTNETLINK
//	   answers: Operation not supported,exit 2;Cannot find device,
//	   exit 1——INVOCATION_FAILED,stderrTail 携带内核词形);
//	③  内核对「非成员」设 primary 静默接受且 -d 不回显 primary 键
//	   (本机钉定行为,漂移即重钉)——kernel 的宽容不是领域结算的证据,
//	   成员资格预检归域侧 ReasonPrimaryNotMember,helper 不复制该语义
//	   (nomaster 幂等同一姿势)。
func TestLinkPrimaryVerticalSlice(t *testing.T) {
	if os.Getenv("NASLO_NETNS_VERTICAL") == "" {
		unshareAvailable(t)
		verticalIP(t)
		bin, err := os.Executable()
		if err != nil {
			t.Fatalf("executable: %v", err)
		}
		cmd := exec.Command("unshare", "-rn", bin, "-test.run", "TestLinkPrimaryVerticalSlice", "-test.timeout", "120s")
		cmd.Env = append(os.Environ(), "NASLO_NETNS_VERTICAL=1")
		out, err := cmd.CombinedOutput()
		if err != nil && !strings.Contains(string(out), "=== RUN") {
			t.Skipf("netns slice unavailable in this environment: %v\n%s", err, out)
		}
		if err != nil {
			t.Fatalf("netns slice failed:\n%s", out)
		}
		t.Logf("netns slice output:\n%s", out)
		return
	}

	// —— 以下运行在 unshare -rn 的子进程里(本进程 uid 映射为 0)。
	ipBin := verticalIP(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 竖切夹具(不经产品面):bond1(active-backup miimon 100,与 U4/a
	// 同形)+ eth1 dummy(将收编的成员)+ eth2 dummy(非成员臂)。
	mustRun(t, ipBin, "link", "add", "name", "bond1", "type", "bond", "mode", "active-backup", "miimon", "100")
	mustRun(t, ipBin, "link", "add", "name", "eth1", "type", "dummy")
	mustRun(t, ipBin, "link", "add", "name", "eth2", "type", "dummy")

	registry := helper.NewRegistry()
	if _, err := registry.RegisterLinkFamily(helper.NetworkTools{IPTool: ipBin}); err != nil {
		t.Fatalf("register link: %v", err)
	}
	socket := t.TempDir() + "/helper.sock"
	srv, err := helper.Serve(helper.ServerConfig{
		SocketPath: socket,
		AllowUIDs:  []int{os.Getuid()},
		Registry:   registry,
		Runner:     execRunner{},
		Audit:      func(string) {},
	})
	if err != nil {
		t.Fatalf("serve: %v", err)
	}
	defer srv.Close()
	client := helper.NewClient(socket)

	// 臂 ③(先钉,世界干净):primary 指向未收编的 eth2——内核静默
	// 接受(helper 如实回答 exit 0)且 -d 明细不回显 primary 键。
	if _, err := client.Call(ctx, helper.ActionLinkPrimary, helper.LinkPrimaryPayload{Dev: "bond1", Primary: "eth2"}); err != nil {
		t.Fatalf("primary to non-member (kernel tolerance arm): %v", err)
	}
	if got := ipShow(t, ipBin, "-d", "link", "show", "dev", "bond1"); strings.Contains(got, " primary ") {
		t.Fatalf("primary key must not be echoed for a non-member (kernel accepts silently):\n%s", got)
	}

	// 负向臂 ②a:词形门拒(pre-spawn,零效应——空成员名)。
	var e *errs.Error
	_, err = client.Call(ctx, helper.ActionLinkPrimary, helper.LinkPrimaryPayload{Dev: "bond1"})
	if !errors.As(err, &e) || e.Code != helper.CodeHelperGateRefused {
		t.Fatalf("empty primary err = %v, want %s", err, helper.CodeHelperGateRefused)
	}

	// 收编 eth1(quirk 序:成员先 admin down;收编由 network.link.master
	// 真做,内核自动拉起成员),再对已收编成员设 primary。
	mustRun(t, ipBin, "link", "set", "eth1", "down")
	if _, err := client.Call(ctx, helper.ActionLinkMaster, helper.LinkMasterPayload{Dev: "eth1", Master: "bond1"}); err != nil {
		t.Fatalf("network.link.master: %v", err)
	}

	// 正腿 ①:真 Client→真 Server→真 spawn→真内核;结算证据是真实
	// `ip -d link show` 的 primary 键回显,不是 helper 应答。
	if _, err := client.Call(ctx, helper.ActionLinkPrimary, helper.LinkPrimaryPayload{Dev: "bond1", Primary: "eth1"}); err != nil {
		t.Fatalf("network.link.primary: %v", err)
	}
	if got := ipShow(t, ipBin, "-d", "link", "show", "dev", "bond1"); !strings.Contains(got, "primary eth1") {
		t.Fatalf("primary did not land per real re-observation (settlement anchor):\n%s", got)
	}

	// 负向臂 ②b:非 bond 设备——内核确定性拒绝,typed
	// INVOCATION_FAILED,stderrTail 逐字携带内核词形。
	_, err = client.Call(ctx, helper.ActionLinkPrimary, helper.LinkPrimaryPayload{Dev: "eth2", Primary: "eth1"})
	if !errors.As(err, &e) || e.Code != helper.CodeInvocationFailed {
		t.Fatalf("non-bond dev err = %v, want %s", err, helper.CodeInvocationFailed)
	}
	if tail := e.Details["stderrTail"]; !strings.Contains(tail, "RTNETLINK answers: Operation not supported") {
		t.Fatalf("non-bond stderrTail = %q, want pinned kernel wording", tail)
	}

	// 负向臂 ②c:不存在的设备——逐字 Cannot find device。
	_, err = client.Call(ctx, helper.ActionLinkPrimary, helper.LinkPrimaryPayload{Dev: "nosuch0", Primary: "eth1"})
	if !errors.As(err, &e) || e.Code != helper.CodeInvocationFailed {
		t.Fatalf("missing dev err = %v, want %s", err, helper.CodeInvocationFailed)
	}
	if tail := e.Details["stderrTail"]; !strings.Contains(tail, `Cannot find device "nosuch0"`) {
		t.Fatalf("missing dev stderrTail = %q, want pinned kernel wording", tail)
	}
}

// verticalNft resolves the real nft binary (skip when the host has none).
func verticalNft(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"/usr/sbin/nft", "/usr/bin/nft", "/sbin/nft"} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	t.Skip("no nft binary on this host")
	return ""
}

// mustRun 是竖切夹具的硬执行(夹具失败即测试失败,不静默继续)。
func mustRun(t *testing.T, bin string, args ...string) {
	t.Helper()
	if out, err := exec.Command(bin, args...).CombinedOutput(); err != nil {
		t.Fatalf("harness setup (%s %v): %v\n%s", bin, args, err, out)
	}
}

// assertLink 按观测名(或 BaseName 对 '@' 形态)断言设备类型与附加事实。
func assertLink(t *testing.T, obs network.Observation, name, kind string, extra func(network.Link) bool) {
	t.Helper()
	for i := range obs.Links {
		l := &obs.Links[i]
		if l.Name != name && l.BaseName != name {
			continue
		}
		if l.DevKind != kind {
			t.Fatalf("%s DevKind = %q, want %s", name, l.DevKind, kind)
		}
		if extra != nil && !extra(*l) {
			t.Fatalf("%s extra facts failed: %+v", name, l)
		}
		return
	}
	t.Fatalf("link %q not in the real re-observation (%d links)", name, len(obs.Links))
}
