package network

// 观察面解析测试:解析逐字节钉在本机真实样本上(原则 9「后端行为差异
// 实机钉死」)。样本采集(naslo-ez8u,iproute2 -json 词形):
//
//	ip-addr-show.json  ← /usr/sbin/ip -json addr show   (iproute2-7.2.0, 2026-10-13)
//	ip-route-show.json ← /usr/sbin/ip -json route show  (同上)
//	proc-net-dev.txt   ← cat /proc/net/dev              (同前,内核 ABI 不变)
//
// 其余 netns-*.json / ip-route-host-netns.json 均 unshare -rn netns 内
// 真实 /usr/sbin/ip -json 二进制逐字节采集(同日;各世界的采集序列见
// apply_link_test.go / apply_mtu_test.go 头注与旧 fixture 记录)。
//
// 诚实边界:node-addr-dynamic.json / node-addr-static.json 的世界事实
// 出自 nas-a VM 真机采集(2026-10-08,enp1s0 DHCP 租约),本工作树无法
// 复采真机 DHCP 世界;两文件按本宿主实采钉死的 -json 词形转写同一批
// 事实,世界输入(非解析钉测)——解析钉测全部消费上面的直采字节。
//
// 样本是这台开发宿主的逐字节原文(多 Docker 网桥/libvirt 网桥/tailscale
// /zerotier,覆盖 default 路由、proto dhcp、proto static、linkdown、
// master 成员、altname、跨 netns 对端 @if 标注等真实形态)。断言钉样本
// 里的具体事实,不是"能解析就行"。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

func mustTestdata(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read testdata/%s: %v", name, err)
	}
	return string(raw)
}

// TestParseAddrShowRealSample:对真实样本的逐事实断言。
func TestParseAddrShowRealSample(t *testing.T) {
	links, err := ParseAddrShow(mustTestdata(t, "ip-addr-show.json"))
	if err != nil {
		t.Fatalf("ParseAddrShow(real sample): %v", err)
	}
	if len(links) != 22 {
		t.Fatalf("link count = %d, want 22 (sample pinned)", len(links))
	}
	byName := map[string]Link{}
	for _, l := range links {
		byName[l.Name] = l
	}

	lo, ok := byName["lo"]
	if !ok {
		t.Fatal("lo missing")
	}
	if lo.Index != 1 || lo.LinkKind != "loopback" {
		t.Errorf("lo = index %d kind %s, want 1/loopback", lo.Index, lo.LinkKind)
	}
	if len(lo.Addrs) != 2 {
		t.Fatalf("lo addrs = %d, want 2", len(lo.Addrs))
	}
	if lo.Addrs[0].CIDR != "127.0.0.1/8" || lo.Addrs[0].Scope != "host" {
		t.Errorf("lo v4 = %s scope %s, want 127.0.0.1/8 host", lo.Addrs[0].CIDR, lo.Addrs[0].Scope)
	}
	if lo.Addrs[1].CIDR != "::1/128" || lo.Addrs[1].Scope != "host" {
		t.Errorf("lo v6 = %s scope %s, want ::1/128 host", lo.Addrs[1].CIDR, lo.Addrs[1].Scope)
	}

	ens, ok := byName["ens18"]
	if !ok {
		t.Fatal("ens18 missing")
	}
	if ens.OperState != "UP" || ens.MTU != 1500 || ens.MAC != "bc:24:11:c9:c4:b6" || ens.LinkKind != "ether" {
		t.Errorf("ens18 = state %s mtu %d mac %s kind %s", ens.OperState, ens.MTU, ens.MAC, ens.LinkKind)
	}
	if len(ens.Flags) != 4 || ens.Flags[0] != "BROADCAST" || ens.Flags[3] != "LOWER_UP" {
		t.Errorf("ens18 flags = %v, want [BROADCAST MULTICAST UP LOWER_UP]", ens.Flags)
	}
	if len(ens.AltNames) != 2 || ens.AltNames[0] != "enp6s18" {
		t.Errorf("ens18 altnames = %v, want [enp6s18 enxbc2411c9c4b6]", ens.AltNames)
	}
	if len(ens.Addrs) != 3 {
		t.Fatalf("ens18 addrs = %d, want 3", len(ens.Addrs))
	}
	v4 := ens.Addrs[0]
	if v4.Family != "inet" || v4.CIDR != "10.0.0.172/24" || v4.Scope != "global" || !v4.Dynamic {
		t.Errorf("ens18 v4 = %s/%s scope %s dynamic %v", v4.Family, v4.CIDR, v4.Scope, v4.Dynamic)
	}
	if len(v4.Attrs) != 0 {
		t.Errorf("ens18 v4 attrs = %v, want [] (dynamic/noprefixroute 进词表, label 是 ifname 回声)", v4.Attrs)
	}
	v6g := ens.Addrs[1]
	if v6g.Family != "inet6" || v6g.CIDR != "2409:8a28:9c13:9670:97cf:9ef2:ead6:e34f/64" || !v6g.Dynamic {
		t.Errorf("ens18 global v6 = %s dynamic %v", v6g.CIDR, v6g.Dynamic)
	}
	if len(v6g.Attrs) != 0 {
		t.Errorf("ens18 global v6 attrs = %v, want [] (mngtmpaddr/noprefixroute 进词表)", v6g.Attrs)
	}
	v6l := ens.Addrs[2]
	if v6l.CIDR != "fe80::f579:b2f7:be83:3b89/64" || v6l.Scope != "link" || v6l.Dynamic {
		t.Errorf("ens18 link v6 = %s scope %s dynamic %v", v6l.CIDR, v6l.Scope, v6l.Dynamic)
	}

	ts, ok := byName["tailscale0"]
	if !ok {
		t.Fatal("tailscale0 missing")
	}
	if ts.LinkKind != "none" || ts.OperState != "UNKNOWN" || ts.MAC != "" {
		t.Errorf("tailscale0 = kind %s state %s mac %q, want none/UNKNOWN/empty", ts.LinkKind, ts.OperState, ts.MAC)
	}
	if len(ts.Addrs) != 2 || ts.Addrs[0].CIDR != "100.115.143.35/32" || ts.Addrs[0].Scope != "global" {
		t.Errorf("tailscale0 addrs = %+v", ts.Addrs)
	}

	// veth 的对端标注:-json 词形里对端在 link_index 键(跨 netns 不可解
	// 析名),观测名重建为文本词形 name@ifN——管理面按 BaseName 匹配、
	// 明细面按 Name 合并的语义都建立在这个观测形态上。
	veth, ok := byName["veth6d8099a@if2"]
	if !ok {
		t.Fatalf("veth6d8099a@if2 missing (@if 观测形态必须原样保留; got %d links)", len(byName))
	}
	if veth.Master != "br-f4050254e63b" {
		t.Errorf("veth master = %q, want br-f4050254e63b", veth.Master)
	}
	if veth.BaseName != "veth6d8099a" {
		t.Errorf("veth base name = %q, want veth6d8099a (内核设备名)", veth.BaseName)
	}

	down, ok := byName["virbr78"]
	if !ok {
		t.Fatal("virbr78 missing")
	}
	if down.OperState != "DOWN" || down.Flags[0] != "NO-CARRIER" {
		t.Errorf("virbr78 = state %s flags %v, want DOWN/[NO-CARRIER …]", down.OperState, down.Flags)
	}
}

// TestParseRouteShowRealSample:对真实样本的逐事实断言。
func TestParseRouteShowRealSample(t *testing.T) {
	routes, err := ParseRouteShow(mustTestdata(t, "ip-route-show.json"))
	if err != nil {
		t.Fatalf("ParseRouteShow(real sample): %v", err)
	}
	if len(routes) != 16 {
		t.Fatalf("route count = %d, want 16 (sample pinned)", len(routes))
	}

	def := routes[0]
	if !def.Default || def.Via != "10.0.0.1" || def.Dev != "ens18" ||
		def.Proto != "dhcp" || def.Src != "10.0.0.172" || def.Metric != 1002 {
		t.Errorf("default route = %+v", def)
	}

	var viaStatic, kernelLink, linkdown int
	var foundStatic bool
	for _, r := range routes[1:] {
		if r.LinkDown {
			linkdown++
		}
		if r.Proto == "static" && r.Dst == "10.0.0.0/24" {
			foundStatic = true
			viaStatic = r.Metric
			if r.Via != "192.168.192.164" || r.Dev != "zthnhabwu3" {
				t.Errorf("static route = %+v", r)
			}
		}
		if r.Scope == "link" && r.Proto == "kernel" {
			kernelLink++
		}
	}
	if !foundStatic || viaStatic != 5000 {
		t.Errorf("static route via metric = %d (found %v), want 5000", viaStatic, foundStatic)
	}
	if linkdown != 7 {
		t.Errorf("linkdown routes = %d, want 7 (sample pinned)", linkdown)
	}
	if kernelLink < 10 {
		t.Errorf("kernel link routes = %d, want >=10 (docker/libvirt 网段)", kernelLink)
	}
}

// TestParseProcNetDevRealSample。
func TestParseProcNetDevRealSample(t *testing.T) {
	stats, err := ParseProcNetDev(mustTestdata(t, "proc-net-dev.txt"))
	if err != nil {
		t.Fatalf("ParseProcNetDev(real sample): %v", err)
	}
	if len(stats) != 28 {
		t.Fatalf("iface count = %d, want 28 (sample pinned)", len(stats))
	}
	byName := map[string]IfaceStats{}
	for _, s := range stats {
		byName[s.Name] = s
	}
	ens, ok := byName["ens18"]
	if !ok {
		t.Fatal("ens18 missing from /proc/net/dev")
	}
	if ens.RxBytes != 13366224217 || ens.TxPackets != 26687038 {
		t.Errorf("ens18 counters = rx %d tx packets %d (样本逐字节钉死)", ens.RxBytes, ens.TxPackets)
	}
}

// TestParseAddrShowMalformed:结构走样是 typed 协议偏差(Terminal),
// 不是空结果装无事发生(-json 词形:解码失败/缺 ifname/缺 CIDR/值型
// 错位全部 typed 拒绝)。
func TestParseAddrShowMalformed(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"not json", "garbage\n"},
		{"element not an object", "[1]\n"},
		{"link without ifname", `[{"ifindex":1,"flags":["UP"]}]` + "\n"},
		{"addr without cidr", `[{"ifindex":1,"ifname":"lo","addr_info":[{"family":"inet"}]}]` + "\n"},
		{"addr with bad cidr", `[{"ifindex":1,"ifname":"lo","addr_info":[{"family":"inet","local":"nonsense","prefixlen":24}]}]` + "\n"},
		{"mtu not a number", `[{"ifindex":1,"ifname":"lo","mtu":"big"}]` + "\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseAddrShow(c.raw)
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != CodeObservationMalformed {
				t.Fatalf("err = %v, want %s", err, CodeObservationMalformed)
			}
		})
	}
}

// TestParseRouteShowMalformed。
func TestParseRouteShowMalformed(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"not json", "not-a-prefix dev ens18\n"},
		{"dst neither default nor prefix", `[{"dst":"not-a-prefix","dev":"ens18"}]` + "\n"},
		{"route without dst", `[{"dev":"ens18"}]` + "\n"},
		{"route without dev", `[{"dst":"10.0.0.0/24","protocol":"static"}]` + "\n"},
		{"metric not a number", `[{"dst":"default","dev":"lo","metric":"fast"}]` + "\n"},
		{"type word outside vocabulary", `[{"type":"mystery","dst":"10.0.0.0/24","dev":"eth0"}]` + "\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseRouteShow(c.raw)
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != CodeObservationMalformed {
				t.Fatalf("err = %v, want %s", err, CodeObservationMalformed)
			}
		})
	}
}

// TestParseProcNetDevMalformed。
func TestParseProcNetDevMalformed(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"missing headers", "lo: 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16"},
		{"no colon separator", "header\nheader\n  lo 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16\n"},
		{"counter count wrong", "h\nh\n  lo: 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15\n"},
		{"counter not a number", "h\nh\n  lo: 1 2 3 4 5 6 7 8 9 10 11 12 13 14 x 16\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseProcNetDev(c.raw)
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != CodeObservationMalformed {
				t.Fatalf("err = %v, want %s", err, CodeObservationMalformed)
			}
		})
	}
}

// TestParseRouteShowHostRouteBareDst:DHCP 网关的主机路由是裸地址目的
// (-json 词形:dst 键无 /32 后缀,ip-route-host-netns.json,unshare -rn
// netns iproute2-7.2.0 实采 2026-10-13),在真实租约宿主上常态存在——
// 必须按 /32 观测入表,不得判整轴 malformed 把整条 route 轴打回
// PARTIAL。诚实边界:原 nas-a 实采(2026-10-09,proto dhcp/src 轴)无法
// 在本工作树复采,本钉测的被测事实是裸目的词形的 /32 归一,由 netns
// 真实二进制替代钉死;proto/src 轴的实采证据仍在本仓 git 历史的文本
// 样本与宿主 default 路由(dhcp 词)钉测里。
func TestParseRouteShowHostRouteBareDst(t *testing.T) {
	routes, err := ParseRouteShow(mustTestdata(t, "ip-route-host-netns.json"))
	if err != nil {
		t.Fatalf("ParseRouteShow(host route sample): %v", err)
	}
	if len(routes) != 1 {
		t.Fatalf("route count = %d, want 1 (sample pinned)", len(routes))
	}
	r := routes[0]
	if r.Default || r.Type != "" || r.Dst != "192.168.79.1/32" || r.Dev != "enp1s0" ||
		r.Proto != "" || r.Scope != "link" || r.Src != "" || r.Metric != 100 {
		t.Errorf("DHCP gateway host route shape = %+v, want 192.168.79.1/32 dev enp1s0 scope link metric 100", r)
	}
}

// TestParseRouteShowTypeWords:ip-route(8) 路由类型词行(unshare -rn
// netns 内 iproute2-7.2.0 -json 实采,2026-10-13;throw/unreachable/
// blackhole/prohibit 出自主表,local/broadcast 出自 table local,v6
// blackhole 出自 -6 route show)。类型词在 type 键上如实记录后继续解析;
// unreachable/blackhole/prohibit/throw 类路由无出口 dev 是类型本身的
// 结构事实(实采无 dev 键),不判协议偏差;裸地址目的按主机前缀(v4
// /32、v6 /128)观测。词表外 type 词是 typed 协议偏差(见 malformed 表)。
func TestParseRouteShowTypeWords(t *testing.T) {
	v4, err := ParseRouteShow(mustTestdata(t, "netns-route-types.json"))
	if err != nil {
		t.Fatalf("ParseRouteShow(netns route types): %v", err)
	}
	byDst := map[string]Route{}
	for _, r := range v4 {
		byDst[r.Dst] = r
	}
	for dst, want := range map[string]string{
		"192.0.2.0/28": "throw",
		"192.0.2.0/24": "unreachable",
		"192.0.2.1/32": "blackhole",
		"192.0.2.2/32": "prohibit",
	} {
		r, ok := byDst[dst]
		if !ok {
			t.Errorf("route %s missing (got %d routes)", dst, len(v4))
			continue
		}
		if r.Type != want || r.Dev != "" {
			t.Errorf("route %s = type %q dev %q, want type %q dev \"\"", dst, r.Type, r.Dev, want)
		}
	}

	v6, err := ParseRouteShow(mustTestdata(t, "netns-route-types-v6.json"))
	if err != nil {
		t.Fatalf("ParseRouteShow(netns route types v6): %v", err)
	}
	if len(v6) != 1 || v6[0].Type != "blackhole" || v6[0].Dst != "2001:db8:dead::/128" ||
		v6[0].Dev != "lo" || v6[0].Metric != 1024 {
		t.Errorf("v6 blackhole = %+v, want blackhole 2001:db8:dead::/128 dev lo metric 1024", v6)
	}

	local, err := ParseRouteShow(mustTestdata(t, "netns-route-types-local.json"))
	if err != nil {
		t.Fatalf("ParseRouteShow(netns route types local): %v", err)
	}
	if len(local) != 6 {
		t.Fatalf("local table route count = %d, want 6 (sample pinned)", len(local))
	}
	byDst = map[string]Route{}
	for _, r := range local {
		byDst[r.Dst] = r
	}
	if r := byDst["10.9.9.9/32"]; r.Type != "local" || r.Dev != "lo" || r.Src != "10.9.9.9" {
		t.Errorf("local host route = %+v, want local 10.9.9.9/32 dev lo src 10.9.9.9", r)
	}
	if r := byDst["127.255.255.255/32"]; r.Type != "broadcast" || r.Scope != "link" {
		t.Errorf("broadcast host route = %+v, want broadcast 127.255.255.255/32 scope link", r)
	}
}

// TestObserveNetworkFirewallCapabilityAbsent(票 naslo-78vb):防火墙观察
// 能力缺席的 typed 结果呈现为可读原因,PARTIAL 如实保留——不化妆成源
// 失败原文,也不假装观测成功;其余源错误仍原样携带。生产 helper adapter
// 将 ACTION_UNKNOWN 规范成同一能力缺席原因。
func TestObserveNetworkFirewallCapabilityAbsent(t *testing.T) {
	good := fakeSource{
		addr:  `[{"ifindex":1,"ifname":"lo","flags":["LOOPBACK","UP","LOWER_UP"],"mtu":65536,"operstate":"UNKNOWN","link_type":"loopback","addr_info":[{"family":"inet","local":"127.0.0.1","prefixlen":8,"scope":"host"}]}]`,
		route: `[{"dst":"default","dev":"lo","flags":[]}]`,
		dev:   mustTestdata(t, "proc-net-dev.txt"),
		nftErr: errs.E(executil.CodeClassUnregistered,
			fmt.Sprintf("executil: no command class named %q", "network.firewall.ruleset.show"),
			"class", "network.firewall.ruleset.show"),
	}
	obs, err := ObserveNetwork(context.Background(), good)
	if err != nil {
		t.Fatalf("ObserveNetwork(nft absent): %v", err)
	}
	if obs.Coverage != CoveragePartial {
		t.Errorf("coverage = %s, want PARTIAL (能力缺席不掩盖)", obs.Coverage)
	}
	if obs.Firewall != nil {
		t.Errorf("firewall summary = %+v, want nil (缺席不是空规则集)", obs.Firewall)
	}
	if got := obs.SourceErrs["firewall"]; got != "firewall: nftables observation capability unavailable" {
		t.Errorf("firewall source err = %q, want typed capability-absence reason", got)
	}

	// 非「类未注册」的防火墙源错误仍按源失败原样呈现,不吞进缺席词。
	other := good
	other.nftErr = errs.E(CodeSourceFailed, "nft exited 1")
	obs, err = ObserveNetwork(context.Background(), other)
	if err != nil {
		t.Fatalf("ObserveNetwork(nft failed): %v", err)
	}
	if got := obs.SourceErrs["firewall"]; got != string(CodeSourceFailed)+": nft exited 1" {
		t.Errorf("firewall source err = %q, want raw source failure passthrough", got)
	}
}

// fakeSource 是注入 fixture 的证据源(单测不碰真实网络)。detail/nft
// 字段服务可选平面(LinkDetailSource/FirewallSource):零值不实现可选
// 接口——「没实现」与「失败」在 ObserveNetwork 里由不同事实位区分。
type fakeSource struct {
	addr, route, dev string
	detail, nft      string
	addrErr          error
	routeErr         error
	devErr           error
	detailErr        error
	nftErr           error
}

func (f fakeSource) IPAddr(context.Context) (string, error)  { return f.addr, f.addrErr }
func (f fakeSource) IPRoute(context.Context) (string, error) { return f.route, f.routeErr }
func (f fakeSource) ProcNetDev(context.Context) (string, error) {
	return f.dev, f.devErr
}

func (f fakeSource) IPDetailLink(context.Context) (string, error) {
	return f.detail, f.detailErr
}

func (f fakeSource) NftRuleset(context.Context) (string, error) {
	return f.nft, f.nftErr
}

// TestParseNetworkdDHCPPinned(naslo-ptcm G):生效 .network 文本的原
// DHCP= 词解析钉测——[Network] 段内最后赋值胜(标量键后写胜);[Match]
// 等其他段的 DHCP= 是 networkd 不消费的形状,不取;无词 = ""(词条缺席
// = 原文件不开 DHCP)。紧凑赋值词形(systemd 配置解析的写面;词表校验
// 归消费面,解析不猜语义)。
func TestParseNetworkdDHCPPinned(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"ipv4 in [Network]", "[Match]\nName=enp1s0\n\n[Network]\nDHCP=ipv4\n", "ipv4"},
		{"yes (dual stack)", "[Network]\nDHCP=yes\n", "yes"},
		{"no", "[Network]\nDHCP=no\n", "no"},
		{"ipv6", "[Network]\nDHCP=ipv6\n", "ipv6"},
		{"last assignment wins", "[Network]\nDHCP=ipv4\nAddress=10.0.0.9/24\nDHCP=no\n", "no"},
		{"DHCP outside [Network] is not consumed", "[Network]\nAddress=10.0.0.9/24\n\n[Match]\nDHCP=yes\n", ""},
		{"comments and blanks skipped", "# generated by netplan\n\n[Network]\n# DHCP=ipv4\nDHCP=yes\n", "yes"},
		{"no DHCP word at all", "[Network]\nAddress=10.0.0.9/24\nGateway=10.0.0.1\n", ""},
	}
	for _, tc := range cases {
		if got := parseNetworkdDHCP(tc.raw); got != tc.want {
			t.Errorf("%s: parseNetworkdDHCP = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// netdWordSource 是 networkd 面 + 生效文件内容面的假源(naslo-ptcm G 的
// 观察钉测):NetworkdFileSource 是可选接口——不实现 = 词面整表缺席
// (HaveNetworkd 仍真,消费面按无词条处理);fileErr 模拟读取失败。
type netdWordSource struct {
	fakeSource
	status  map[string]string // 链路 → networkctl status fixture
	files   map[string]string // 生效文件路径 → 内容
	fileErr error
}

func (s netdWordSource) NetworkctlStatus(_ context.Context, link string) (string, error) {
	raw, ok := s.status[link]
	if !ok {
		return "", fmt.Errorf("no status fixture for link %s", link)
	}
	return raw, nil
}

func (s netdWordSource) NetworkdFile(_ context.Context, path string) (string, error) {
	if s.fileErr != nil {
		return "", s.fileErr
	}
	raw, ok := s.files[path]
	if !ok {
		return "", fmt.Errorf("no file fixture for %s", path)
	}
	return raw, nil
}

// TestObserveNetworkNetworkdDHCPWordFace(naslo-ptcm G):生效 .network 的
// 原 DHCP= 词面三钉——具备文件读取能力时逐链冻结原词;任一链读取失败 =
// 面不完整 fail-closed 整面缺席(与 status 同规:没有原词的 dhcp 批回退
// 不可证);源无文件读取能力 = HaveNetworkd 仍真、词表整表缺席。
func TestObserveNetworkNetworkdDHCPWordFace(t *testing.T) {
	const statusFixture = "● 2: enp1s0\n" +
		"       Link File: /usr/lib/systemd/network/99-default.link\n" +
		"    Network File: /run/systemd/network/10-netplan-enp1s0.network\n"
	addr := `[{"ifindex":2,"ifname":"enp1s0","flags":["BROADCAST","MULTICAST","UP","LOWER_UP"],"mtu":1500,"operstate":"UP","link_type":"ether","addr_info":[]}]`
	const networkFile = "/run/systemd/network/10-netplan-enp1s0.network"

	world := func(files map[string]string, fileErr error) netdWordSource {
		return netdWordSource{
			fakeSource: fakeSource{addr: addr, route: `[{"dst":"default","dev":"enp1s0","flags":[]}]`, dev: mustTestdata(t, "proc-net-dev.txt")},
			status:     map[string]string{"enp1s0": statusFixture},
			files:      files,
			fileErr:    fileErr,
		}
	}

	t.Run("frozen word captured per link", func(t *testing.T) {
		obs, err := ObserveNetwork(context.Background(), world(map[string]string{
			networkFile: "[Match]\nName=enp1s0\n\n[Network]\nDHCP=yes\n",
		}, nil))
		if err != nil {
			t.Fatal(err)
		}
		if !obs.HaveNetworkd || obs.NetworkdConfigs["enp1s0"] != networkFile {
			t.Fatalf("networkd plane = %+v have=%v", obs.NetworkdConfigs, obs.HaveNetworkd)
		}
		if obs.NetworkdDHCP["enp1s0"] != "yes" {
			t.Fatalf("frozen word = %v, want enp1s0 → yes", obs.NetworkdDHCP)
		}
	})
	t.Run("file read failure fails the whole face (fail-closed)", func(t *testing.T) {
		obs, err := ObserveNetwork(context.Background(), world(nil,
			errs.E(CodeSourceFailed, "effective .network file unreadable")))
		if err != nil {
			t.Fatal(err)
		}
		if obs.HaveNetworkd {
			t.Fatal("a failed file read must fail the whole networkd face, not degrade silently")
		}
		if obs.NetworkdDHCP != nil || obs.NetworkdConfigs != nil {
			t.Fatalf("failed face must leave no partial ledger: configs=%v words=%v", obs.NetworkdConfigs, obs.NetworkdDHCP)
		}
		if obs.SourceErrs["networkctl"] == "" {
			t.Fatal("the face failure must be reported in SourceErrs")
		}
	})
	t.Run("source without the file capability keeps the face up without words", func(t *testing.T) {
		plain := netdStatusOnlySource{
			fakeSource: fakeSource{addr: addr, route: `[{"dst":"default","dev":"enp1s0","flags":[]}]`, dev: mustTestdata(t, "proc-net-dev.txt")},
			status:     map[string]string{"enp1s0": statusFixture},
		}
		obs, err := ObserveNetwork(context.Background(), plain)
		if err != nil {
			t.Fatal(err)
		}
		if !obs.HaveNetworkd || obs.NetworkdConfigs["enp1s0"] != networkFile {
			t.Fatalf("networkd plane = %+v have=%v", obs.NetworkdConfigs, obs.HaveNetworkd)
		}
		if obs.NetworkdDHCP != nil {
			t.Fatalf("word ledger = %v, want absent (the source cannot read files; consumers keep the status-quo word)", obs.NetworkdDHCP)
		}
	})
}

// netdStatusOnlySource 只实现 NetworkdSource(不实现 NetworkdFileSource)
// ——「没实现」与「失败」由 ObserveNetwork 的不同事实位区分的钉测腿。
type netdStatusOnlySource struct {
	fakeSource
	status map[string]string
}

func (s netdStatusOnlySource) NetworkctlStatus(_ context.Context, link string) (string, error) {
	raw, ok := s.status[link]
	if !ok {
		return "", fmt.Errorf("no status fixture for link %s", link)
	}
	return raw, nil
}

// TestObserveNetworkCoverageHonesty:主证据(addr)失败 = 整次失败;
// 展示面(route/proc)失败 = PARTIAL + SourceErrs,不假装完整。
func TestObserveNetworkCoverageHonesty(t *testing.T) {
	good := fakeSource{
		addr:  `[{"ifindex":1,"ifname":"lo","flags":["LOOPBACK","UP","LOWER_UP"],"mtu":65536,"operstate":"UNKNOWN","link_type":"loopback","addr_info":[{"family":"inet","local":"127.0.0.1","prefixlen":8,"scope":"host"}]}]`,
		route: `[{"dst":"default","dev":"lo","flags":[]}]`,
		dev:   mustTestdata(t, "proc-net-dev.txt"),
	}
	obs, err := ObserveNetwork(context.Background(), good)
	if err != nil {
		t.Fatalf("ObserveNetwork(good): %v", err)
	}
	if obs.Coverage != CoverageFull || len(obs.SourceErrs) != 0 {
		t.Errorf("coverage = %s errs = %v, want FULL/none", obs.Coverage, obs.SourceErrs)
	}
	if len(obs.Links) != 1 || len(obs.Routes) != 1 {
		t.Errorf("links/routes = %d/%d, want 1/1", len(obs.Links), len(obs.Routes))
	}

	partial := good
	partial.routeErr = errs.E(CodeSourceFailed, "route source down")
	partial.devErr = errs.E(CodeSourceFailed, "proc down")
	obs, err = ObserveNetwork(context.Background(), partial)
	if err != nil {
		t.Fatalf("ObserveNetwork(partial): %v", err)
	}
	if obs.Coverage != CoveragePartial {
		t.Errorf("coverage = %s, want PARTIAL", obs.Coverage)
	}
	if len(obs.SourceErrs) != 2 {
		t.Errorf("source errs = %v, want 2", obs.SourceErrs)
	}

	failed := good
	failed.addrErr = fmt.Errorf("exec failed")
	if _, err := ObserveNetwork(context.Background(), failed); err == nil {
		t.Fatal("addr source failure must fail the whole observation (fail-closed)")
	}

	if _, err := ObserveNetwork(context.Background(), nil); err == nil {
		t.Fatal("nil source must be an internal error, not a panic")
	}

	// addr 源成功但输出走样:typed 协议偏差上浮。
	bad := good
	bad.addr = "garbage\n"
	_, err = ObserveNetwork(context.Background(), bad)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeObservationMalformed {
		t.Fatalf("err = %v, want %s", err, CodeObservationMalformed)
	}
}

// TestObserveNetworkAgainstLiveHost 是真实二进制的竖切腿(原则 9):
// 本机若有 ip 工具,生产 HostSource 的 -json 输出必须能被钉死的解析器
// 消费——格式漂移在这里红,而不是在生产里装无事发生。只读查询,零变更。
func TestObserveNetworkAgainstLiveHost(t *testing.T) {
	src := HostSource{}
	raw, err := src.IPAddr(context.Background())
	if err != nil {
		t.Skipf("no live ip tool on this host: %v", err)
	}
	links, err := ParseAddrShow(raw)
	if err != nil {
		t.Fatalf("live `ip -json addr show` does not match the pinned format: %v", err)
	}
	var haveLo bool
	for _, l := range links {
		if l.Name == "" {
			t.Fatalf("live parse produced an unnamed link: %+v", l)
		}
		if l.Name == "lo" {
			haveLo = true
		}
	}
	if !haveLo || len(links) == 0 {
		t.Errorf("live observation = %d links, haveLo=%v (every Linux host has lo)", len(links), haveLo)
	}
	routeRaw, err := src.IPRoute(context.Background())
	if err != nil {
		t.Skipf("no live ip tool on this host: %v", err)
	}
	routes, err := ParseRouteShow(routeRaw)
	if err != nil {
		t.Fatalf("live `ip -json route show` does not match the pinned format: %v", err)
	}
	for _, r := range routes {
		if r.Dev == "" {
			t.Fatalf("live route without dev: %+v", r)
		}
	}
	devRaw, err := src.ProcNetDev(context.Background())
	if err != nil {
		t.Skipf("no /proc/net/dev on this host: %v", err)
	}
	if _, err := ParseProcNetDev(devRaw); err != nil {
		t.Fatalf("live /proc/net/dev does not match the pinned format: %v", err)
	}
}

// TestJSONWordShapeNoise:样本外键(qdisc/group/txqlen/linkmode/
// valid_life_time 等)按观察噪声消化,不猜语义;flags 数组直通——
// 采集词形迁移后链接属性的封闭消费面不扩大。
func TestJSONWordShapeNoise(t *testing.T) {
	links, err := ParseAddrShow(`[{"ifindex":7,"ifname":"noise0","flags":["BROADCAST","UP"],"mtu":1500,
		"qdisc":"fq_codel","operstate":"UP","group":"default","txqlen":1000,"linkmode":"DEFAULT",
		"link_type":"ether","address":"aa:bb:cc:dd:ee:ff","broadcast":"ff:ff:ff:ff:ff:ff",
		"addr_info":[{"family":"inet","local":"10.9.9.9","prefixlen":24,"scope":"global",
		"metric":100,"protocol":"kernel_ll","label":"noise0","valid_life_time":4294967295,
		"preferred_life_time":4294967295,"broadcast":"10.9.9.255"}]}]`)
	if err != nil {
		t.Fatalf("ParseAddrShow(noise keys): %v", err)
	}
	l := links[0]
	if l.Index != 7 || l.Name != "noise0" || l.OperState != "UP" || l.MTU != 1500 ||
		l.LinkKind != "ether" || l.MAC != "aa:bb:cc:dd:ee:ff" {
		t.Errorf("noise link = %+v", l)
	}
	if len(l.Addrs) != 1 || l.Addrs[0].CIDR != "10.9.9.9/24" || l.Addrs[0].Scope != "global" {
		t.Errorf("noise addr = %+v", l.Addrs)
	}
	if len(l.Addrs[0].Attrs) != 0 {
		t.Errorf("noise attrs = %v, want [] (带值键按噪声消化)", l.Addrs[0].Attrs)
	}
}

// TestUnknownAddrAttrCarriedInAttrs:-json 里词表外的地址属性键按观察
// 词进 Attrs 原样携带(与文本词形「词表外令牌不猜语义」同一纪律)。
func TestUnknownAddrAttrCarriedInAttrs(t *testing.T) {
	links, err := ParseAddrShow(`[{"ifindex":1,"ifname":"eth0","flags":["UP"],"operstate":"UNKNOWN",
		"addr_info":[{"family":"inet","local":"10.0.0.5","prefixlen":24,"scope":"global",
		"somefutureflag":true}]}]`)
	if err != nil {
		t.Fatalf("ParseAddrShow(unknown attr): %v", err)
	}
	if got := links[0].Addrs[0].Attrs; len(got) != 1 || got[0] != "somefutureflag" {
		t.Errorf("attrs = %v, want [somefutureflag]", got)
	}
}
