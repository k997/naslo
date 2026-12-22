package network

// 网络观察面:枚举链路/地址/路由(/proc + `ip -json` 命令解析)。
//
// 解析纪律(原则 9「后端行为差异实机钉死」):解析是纯函数,逐字节钉在
// 本机真实样本上(testdata/ip-addr-show.json、ip-route-show.json、
// proc-net-dev.txt;采集命令 /usr/sbin/ip -json addr show、/usr/sbin/ip
// -json route show、cat /proc/net/dev,iproute2-7.2.0,2026-10-13;
// naslo-ez8u 从人读文本词形迁移——iproute2 明示文本词形不保证稳定,
// -json 是官方为此提供的机器接口,同族先例 journalctl -o json)。样本里
// 没有的结构不想象:数组条目缺 ifindex/ifname、地址缺 family/local/
// prefixlen 或 CIDR 不可解析、路由缺目的或缺出口 dev,都是 typed 协议
// 偏差(CodeObservationMalformed,Terminal——重试永不自愈);消费词表
// 之外的键(qdisc/group/txqlen/linkmode/valid_life_time/…)按观察噪声
// 跳过。
//
// 证据诚实(纪律:诚实降级,拒绝 fail-open):地址/链路是管理面预检的
// 决策输入,其证据源失败 = 整次观察失败(上层拿不到完整决策证据就拒绝
// 行动);路由与计数器本轮只作展示,其源失败按 PARTIAL 覆盖如实携带
// (SourceErrs),不假装完整。
//
// 全部 IO 走 Source 端口注入:生产 HostSource 经 executil 命令类与
// /proc 直读;测试注入 fixture 字符串,零真实网络依赖。

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// Source 是网络证据源的消费者自声明端口(mountprobe 的 MountTableReader
// 同型):三个方法各返回一份原文,解析与采集分离。
type Source interface {
	// IPAddr 返回 `ip -json addr show` 全文(链路与地址的权威观察源)。
	IPAddr(ctx context.Context) (string, error)
	// IPRoute 返回 `ip -json route show` 全文(主路由表)。
	IPRoute(ctx context.Context) (string, error)
	// ProcNetDev 返回 /proc/net/dev 全文(每链路收发计数器)。
	ProcNetDev(ctx context.Context) (string, error)
}

// procNetDevPath 是生产计数器来源(测试经 Source 端口注入,不碰此路径)。
const procNetDevPath = "/proc/net/dev"

// ProcNetDev 直读 /proc/net/dev。读不出(权限/proc 缺席)返回 typed
// CodeSourceFailed——fail closed,绝不返回空表装无事发生。
func (HostSource) ProcNetDev(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	raw, err := os.ReadFile(procNetDevPath)
	if err != nil {
		return "", errs.E(CodeSourceFailed, "network: /proc/net/dev unreadable: "+err.Error())
	}
	return string(raw), nil
}

// Link 是一条观察到的链路(`ip -json addr show` 条目;`ip -d link show`
// 的明细经 ParseDetailLink 补齐 DevKind/Detail,observe_link.go)。Name
// 是观测名重建的文本词形:ifname 本名,或 '@' 标注(veth 对端跨 netns
// 的 "name@ifN"——-json 词形里对端在 link_index 键;同 netns 可解析名的
// "name@对端"——link 键;vlan 的 "name@母口")。'@' 标注带对端/母口
// 事实,不擅自截断;BaseName 是 '@' 之前的内核设备名(无 '@' 时与 Name
// 相等)——链路级意图(创建/删除/收编)按 BaseName 匹配,地址级意图
// 保持原文。
type Link struct {
	Index     int
	Name      string
	BaseName  string   // Name 的 '@' 之前部分(内核设备名)
	Flags     []string // <> 内的接口标志(BROADCAST,UP,LOWER_UP,…)
	OperState string   // state 令牌(UP/DOWN/UNKNOWN/…);缺失 = ""(未知)
	MTU       int
	Master    string // master 令牌(bridge/bond 成员身份);无主 = ""
	LinkKind  string // link/<kind> 的 kind(ether/loopback/none/…)
	MAC       string // link/ether 的地址;非 ether = ""
	AltNames  []string
	Addrs     []IfaceAddr
	// DevKind 是 `ip -d link show` 明细的设备类型词(bond/vlan/bridge/
	// dummy/veth/…);addr show 通道无明细,恒 ""。*_slave 行(bond_slave/
	// bridge_slave)是成员身份明细,不是设备类型,不进本字段。
	DevKind string
	// Detail 是 bond/vlan/bridge 型设备的钉定键值(observe_link.go 的
	// LinkDetail);其他类型 nil。
	Detail *LinkDetail
}

// LinkDetail 是 `ip -d link show` 明细行里 bond/vlan/bridge 型设备的
// 消费键(实机钉定:iproute2 7.2.0,2026-10-07,testdata/netns-link-
// detail.txt)。每个字段只在自己的 DevKind 上有值;解析对样本外键按
// 观察噪声跳过,不猜语义。
type LinkDetail struct {
	BondMode    string // bond: mode 词(balance-rr/active-backup/802.3ad/…)
	BondMiimon  int    // bond: miimon 毫秒值
	BondPrimary string // bond: primary 成员名;只在成员已收编后由 iproute2 回显(实机 quirk)
	VLANID      int    // vlan: id(1..4094 观测域)
	VLANProto   string // vlan: protocol(802.1Q/802.1ad)
	BridgeSTP   bool   // bridge: stp_state 1
}

// IfaceAddr 是链路上的一个观察到的地址(-json addr_info 条目;CIDR 由
// local/prefixlen 重建)。
type IfaceAddr struct {
	Family  string   // "inet" | "inet6"
	CIDR    string   // 观测原文(如 "10.0.0.172/24")
	Scope   string   // global/link/host/site;缺 scope = ""
	Dynamic bool     // dynamic 属性(DHCP/自动配置事实)
	Attrs   []string // 消费词表之外的属性词:词表外属性键的键名(排序
	// 确定),label 与内核设备名相异时的标签值——样本外事实原样携带,
	// 不猜语义
}

// Route 是主路由表里的一条路由(`ip -json route show` 条目)。
type Route struct {
	Default  bool   // "default" 路由
	Type     string // ip-route(8) 路由类型词(throw/unreachable/blackhole/…;普通 unicast 行 = "",-json 词形无 type 键)
	Dst      string // 目的前缀;"default" 路由 = "";裸地址目的按主机前缀观测(v4 /32、v6 /128)
	Via      string // 网关(gateway 键);无 = ""
	Dev      string // 出口链路(缺失 = 协议偏差,解析期 typed 拒绝;throw/unreachable/blackhole/prohibit 类型路由无出口是结构事实,缺席合法)
	Proto    string // dhcp/static/kernel/boot/…(protocol 键;boot 不回显键,缺 = "")
	Scope    string // link 等;缺 = ""
	Src      string // 首选源地址(prefsrc 键);缺 = ""
	Metric   int    // 缺 = 0
	LinkDown bool   // flags 数组的 linkdown 词(出口 NO-CARRIER 的内核标注)
}

// IfaceStats 是 /proc/net/dev 里一条链路的收发计数器。
type IfaceStats struct {
	Name      string
	RxBytes   uint64
	RxPackets uint64
	RxErrors  uint64
	RxDropped uint64
	TxBytes   uint64
	TxPackets uint64
	TxErrors  uint64
	TxDropped uint64
}

// NetworkdSource 是 networkd 配置事实源的可选接口(Source 的能力扩展):
// 返回 `networkctl status <link> --no-pager` 全文(按链调用;不带链名的
// status 只出概览,无配置文件事实——实机钉定)。生产实现 HostSource
// (commands.go 的 ClassNetworkctlStatus);测试注入 fixture 字符串。
type NetworkdSource interface {
	NetworkctlStatus(ctx context.Context, link string) (string, error)
}

// NetworkdFileSource 是生效 .network 文件内容源的可选接口(naslo-ptcm G:
// 回退词冻结的事实源——生效文件里冻结的原 DHCP= 词,architecture.md §10
// 「恢复词取自计划冻结时的观察台账」)。path 来自 NetworkdSource 台账里
// 的生效文件路径;生产实现 HostSource 只读 networkd 受控目录内的该文件
// (world-readable 配置,与 /proc/net/dev 直读同规)。测试注入 fixture。
type NetworkdFileSource interface {
	NetworkdFile(ctx context.Context, path string) (string, error)
}

// Coverage 如实报告观察覆盖(hw 域 Coverage 三态的最小二态:本面没有
// "全失败但返回成功" 的形态——主证据失败直接返回错误)。
type Coverage string

const (
	CoverageFull    Coverage = "FULL"
	CoveragePartial Coverage = "PARTIAL"
)

// Observation 是一次网络观察的产出。
type Observation struct {
	Links  []Link
	Routes []Route
	Stats  []IfaceStats
	// HaveLinkDetail 报告 `ip -d link show` 明细面(链路设备类型与
	// bond/vlan/bridge 键值)本轮是否采集成功。假源可以不实现
	// LinkDetailSource(可选接口):此时本位为 false 且 SourceErrs 无
	// linkdetail 项——「明细面没采」与「明细面采集失败」都不得被读成
	// 「链路不存在」,bond/vlan/bridge 创建意图的预检与结算显式检查
	// 本位(fail-closed)。
	HaveLinkDetail bool
	// HaveNetworkd 报告 `networkctl status` 面(networkd 每链路配置文件
	// 事实)本轮是否采集成功(NetworkdSource 可选接口)。DHCP 写意图的
	// 预检显式检查本位:面缺席(源未实现=无 networkctl 宿主,或失败)
	// 时 drop-in 寻址不可证,fail-closed 拒绝(纪律 5/7)。
	HaveNetworkd bool
	// NetworkdConfigs 是每链路(内核设备名)→ 生效 .network 文件的完整
	// 路径(drop-in 目录 = 其所在目录 + basename + ".d";naslo-t55k 实机
	// 重钉:netplan 布局的生效文件在 /run,drop-in 必须贴着它写)。只含
	// networkd 托管的链路(unmanaged 链路缺席)。
	NetworkdConfigs map[string]string
	// NetworkdDHCP 是每链路(内核设备名)→ 生效 .network 文件里冻结的
	// 原 DHCP= 标量词(naslo-ptcm G:回退词取自计划冻结时的观察台账,
	// architecture.md §10 逐字)。词条缺席 = 生效文件无 DHCP= 词(systemd
	// 默认);整张表缺席 = 源未实现文件内容读取能力(NetworkdFileSource
	// 可选接口)——消费面按「无词条」处理,回退词维持既有现状词,不猜。
	// 只在 HaveNetworkd 为真时有意义。
	NetworkdDHCP map[string]string
	// Firewall 是 nftables 规则集枚举(表/链/规则计数;firewall_observe.go)。
	// nil = 明细面缺席(源未实现/失败,SourceErrs["firewall"] 携带原因)。
	Firewall   *RulesetSummary
	Coverage   Coverage
	SourceErrs map[string]string // 覆盖缺口:源名 → 失败摘要
	ObservedAt time.Time
}

// addrSingleFlags 是地址条目上的单词旗标布尔键(-json 词形与文本词表
// 同名,iproute2 样本实测 dynamic/noprefixroute/mngtmpaddr/secondary;
// 词表外属性键进 Attrs 原样携带,不猜语义)。
var addrSingleFlags = map[string]bool{
	"dynamic": true, "permanent": true, "secondary": true, "primary": true,
	"deprecated": true, "tentative": true, "temporary": true, "dadfailed": true,
	"home": true, "nodad": true, "optimistic": true, "mngtmpaddr": true,
	"noprefixroute": true, "stable-privacy": true, "autojoin": true,
}

// ipLinkJSON 是 `ip -json addr show`(及同词形的 `ip -json link show`)
// 一个链路条目的消费投影:只声明本面消费的键,其余(qdisc/group/txqlen/
// linkmode/…)按观察噪声跳过。指针位区分「键缺席」与「空值」——
// addr_info 缺席是 `ip -json link show` 的合法形态。
type ipLinkJSON struct {
	IfIndex   *int              `json:"ifindex"`
	IfName    *string           `json:"ifname"`
	Flags     []string          `json:"flags"`
	MTU       *int              `json:"mtu"`
	OperState *string           `json:"operstate"`
	Master    *string           `json:"master"`
	LinkType  *string           `json:"link_type"`
	Address   *string           `json:"address"`
	AltNames  []string          `json:"altnames"`
	PeerName  *string           `json:"link"`       // 对端/母口名(同 netns 可解析时)
	PeerIndex *int              `json:"link_index"` // 对端 ifindex(跨 netns 不可解析名时)
	AddrInfo  []json.RawMessage `json:"addr_info"`
}

// addrValueKeys 是地址条目里带值展示键的封闭消费表:值消费后丢弃
// (文本词形的 brd/proto/ttl/valid_lft 同类,实采词形 2026-10-13)。
var addrValueKeys = map[string]bool{
	"broadcast": true, "protocol": true, "metric": true,
	"valid_life_time": true, "preferred_life_time": true,
}

// ParseAddrShow 解析 `ip -json addr show` 全文为链路清单。条目缺
// ifindex/ifname、地址条目缺 family/local/prefixlen 或 CIDR 不可解析
// 都是 typed 协议偏差(地址是预检决策输入,解析不动 = 证据不可用,
// fail-closed)。
func ParseAddrShow(raw string) ([]Link, error) {
	var wire []ipLinkJSON
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return nil, malformedDoc("ip -json addr show output does not decode as a link array", err)
	}
	links := make([]Link, 0, len(wire))
	for i := range wire {
		w := &wire[i]
		if w.IfIndex == nil || w.IfName == nil || *w.IfName == "" {
			return nil, malformedDoc("ip -json addr show link entry without ifindex/ifname", nil)
		}
		// 观测名重建文本词形:name@对端(link 键,同 netns 可解析名)、
		// name@ifN(link_index 键,跨 netns)——BaseName/明细合并/管理
		// 路径匹配的语义都锚在这个形态上。
		name := *w.IfName
		if w.PeerName != nil && *w.PeerName != "" {
			name += "@" + *w.PeerName
		} else if w.PeerIndex != nil {
			name += "@if" + strconv.Itoa(*w.PeerIndex)
		}
		l := Link{Index: *w.IfIndex, Name: name, BaseName: baseIfName(name)}
		l.Flags = w.Flags
		if w.OperState != nil {
			l.OperState = *w.OperState
		}
		if w.MTU != nil {
			l.MTU = *w.MTU
		}
		if w.Master != nil {
			l.Master = *w.Master
		}
		if w.LinkType != nil {
			l.LinkKind = *w.LinkType
			// MAC 只在 ether 链路上消费(文本词形 link/ether 同规);
			// loopback 的全零地址不是身份事实。
			if l.LinkKind == "ether" && w.Address != nil {
				l.MAC = *w.Address
			}
		}
		l.AltNames = w.AltNames
		for _, entry := range w.AddrInfo {
			addr, err := scanAddrJSON(*w.IfName, entry)
			if err != nil {
				return nil, err
			}
			l.Addrs = append(l.Addrs, addr)
		}
		links = append(links, l)
	}
	return links, nil
}

// scanAddrJSON 解析一个 addr_info 条目。family/local/prefixlen 是承诺
// 形状(缺席 = typed 协议偏差);scope/dynamic 投影;带值展示键与单词
// 旗标键按噪声消化;label 与内核设备名相异时按观察事实进 Attrs;其余
// 键名排序进 Attrs(样本外事实原样携带;排序让 Attrs 与键序无关)。
func scanAddrJSON(ifname string, raw json.RawMessage) (IfaceAddr, error) {
	var head struct {
		Family    *string `json:"family"`
		Local     *string `json:"local"`
		PrefixLen *int    `json:"prefixlen"`
		Scope     *string `json:"scope"`
		Dynamic   *bool   `json:"dynamic"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return IfaceAddr{}, malformedDoc("ip -json addr show address entry does not decode", err)
	}
	if head.Family == nil || head.Local == nil || head.PrefixLen == nil {
		return IfaceAddr{}, malformedDoc("ip -json addr show address entry without family/local/prefixlen", nil)
	}
	cidr := *head.Local + "/" + strconv.Itoa(*head.PrefixLen)
	if _, err := netip.ParsePrefix(cidr); err != nil {
		return IfaceAddr{}, malformedDoc("ip -json addr show address CIDR does not parse ("+cidr+")", nil)
	}
	addr := IfaceAddr{Family: *head.Family, CIDR: cidr}
	if head.Scope != nil {
		addr.Scope = *head.Scope
	}
	if head.Dynamic != nil {
		addr.Dynamic = *head.Dynamic
	}

	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return IfaceAddr{}, malformedDoc("ip -json addr show address entry does not decode", err)
	}
	names := make([]string, 0, len(keys))
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, key := range names {
		switch {
		case key == "family" || key == "local" || key == "prefixlen" ||
			key == "scope" || key == "dynamic":
			// 已投影的形状键。
		case addrValueKeys[key]:
			// 带值展示键:消费后丢弃。
		case key == "label":
			var label string
			if err := json.Unmarshal(keys[key], &label); err != nil {
				return IfaceAddr{}, malformedDoc("ip -json addr show address label is not a string", err)
			}
			if label != "" && label != ifname {
				addr.Attrs = append(addr.Attrs, label)
			}
		case addrSingleFlags[key]:
			// 单词旗标布尔键(dynamic 之外按噪声消化)。
		default:
			addr.Attrs = append(addr.Attrs, key)
		}
	}
	return addr, nil
}

// routeTypes 是 ip-route(8) 的路由类型词全集(man TYPE 列表:unicast|
// local|broadcast|multicast|throw|unreachable|prohibit|blackhole|nat,
// 加 anycast(man 词表内)与 any(通配词,票 naslo-vsbx 指名)。类型词
// 行如实记录类型后继续解析,不判整轴失败;unreachable/blackhole/
// prohibit/throw 类路由无出口 dev 是类型本身的结构事实(unshare -rn
// netns 内 iproute2-7.2.0 实采,testdata/netns-route-types*.txt,
// 2026-10-09)。普通 unicast 行不输出类型词,词表不与地址形态冲突。
var routeTypes = map[string]bool{
	"unicast": true, "local": true, "broadcast": true, "multicast": true,
	"throw": true, "unreachable": true, "prohibit": true, "blackhole": true,
	"nat": true, "anycast": true, "any": true,
}

// routeDstWord 解析路由目的词:"default" 词、"addr/len" 前缀或裸地址。
// 裸地址(如 DHCP 网关主机路由 `192.168.79.1 dev …`,nas-a 实机钉样,
// 票 naslo-vsbx)按主机前缀观测:v4 /32、v6 /128——intents 侧
// validateRouteDst 只收 CIDR 词形,观测侧归一成同域前缀,意图的
// already-present 匹配才能命中既有主机路由。两者都不是 = false。
func routeDstWord(word string, r *Route) bool {
	if word == "default" {
		r.Default = true
		return true
	}
	if _, err := netip.ParsePrefix(word); err == nil {
		r.Dst = word
		return true
	}
	if a, err := netip.ParseAddr(word); err == nil {
		bits := 32
		if a.Is6() {
			bits = 128
		}
		r.Dst = word + "/" + strconv.Itoa(bits)
		return true
	}
	return false
}

// ParseRouteShow 解析 `ip -json route show` 全文为主表路由清单。出口
// dev 是普通 unicast 路由的结构事实,缺失 = typed 协议偏差(类型路由
// 例外,见 routeTypes);未知键按噪声跳过。类型词在 type 键上,词表外
// 类型词是协议偏差;普通 unicast 行无 type 键(实采词形)。
func ParseRouteShow(raw string) ([]Route, error) {
	var wire []ipRouteJSON
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return nil, malformedDoc("ip -json route show output does not decode as a route array", err)
	}
	routes := make([]Route, 0, len(wire))
	for i := range wire {
		w := &wire[i]
		r := Route{}
		if w.Type != nil {
			if !routeTypes[*w.Type] {
				return nil, malformedDoc("ip -json route show type word is outside the route vocabulary ("+*w.Type+")", nil)
			}
			r.Type = *w.Type
		}
		if w.Dst == nil {
			return nil, malformedDoc("ip -json route show route entry without a destination", nil)
		}
		if !routeDstWord(*w.Dst, &r) {
			return nil, malformedDoc("ip -json route show destination is neither default nor a parseable prefix ("+*w.Dst+")", nil)
		}
		if w.Gateway != nil {
			r.Via = *w.Gateway
		}
		if w.Dev != nil {
			r.Dev = *w.Dev
		}
		if w.Proto != nil {
			r.Proto = *w.Proto
		}
		if w.Scope != nil {
			r.Scope = *w.Scope
		}
		if w.Src != nil {
			r.Src = *w.Src
		}
		if w.Metric != nil {
			r.Metric = *w.Metric
		}
		for _, f := range w.Flags {
			if f == "linkdown" {
				r.LinkDown = true
			}
		}
		if r.Dev == "" && r.Type == "" {
			return nil, malformedDoc("ip -json route show route without an egress dev (dst "+*w.Dst+")", nil)
		}
		routes = append(routes, r)
	}
	return routes, nil
}

// ipRouteJSON 是 `ip -json route show` 一个路由条目的消费投影:普通
// unicast 行无 type 键;boot 协议不回显 protocol 键(实采词形);flags
// 数组携带 linkdown。未声明的键(table/pref/…)按观察噪声跳过。
type ipRouteJSON struct {
	Type    *string  `json:"type"`
	Dst     *string  `json:"dst"`
	Gateway *string  `json:"gateway"`
	Dev     *string  `json:"dev"`
	Proto   *string  `json:"protocol"`
	Scope   *string  `json:"scope"`
	Src     *string  `json:"prefsrc"`
	Metric  *int     `json:"metric"`
	Flags   []string `json:"flags"`
}

// procNetDevValueCount 是 /proc/net/dev 每行的计数器个数(接收 8 + 发送 8)。
const procNetDevValueCount = 16

// ParseProcNetDev 解析 /proc/net/dev 全文。前两行是表头;数据行形态
// `  ens18: 13366224217 33536621 …`(名字 : 16 个计数器)。行不含 ':'
// 或计数器不足/非数字 = typed 协议偏差(计数器是诚实观察,坏行装好行
// 是 fail-open)。
func ParseProcNetDev(raw string) ([]IfaceStats, error) {
	lines := strings.Split(raw, "\n")
	if len(lines) < 2 {
		return nil, errs.E(CodeObservationMalformed,
			"network: /proc/net/dev is missing its two header lines")
	}
	var stats []IfaceStats
	for _, line := range lines[2:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			return nil, malformedLine("/proc/net/dev line without a name separator", line)
		}
		fields := strings.Fields(rest)
		if len(fields) != procNetDevValueCount {
			return nil, malformedLine("/proc/net/dev line does not carry 16 counters", line)
		}
		nums := make([]uint64, procNetDevValueCount)
		for i, f := range fields {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				return nil, malformedLine("/proc/net/dev counter is not a number", line)
			}
			nums[i] = v
		}
		stats = append(stats, IfaceStats{
			Name:      strings.TrimSpace(name),
			RxBytes:   nums[0],
			RxPackets: nums[1],
			RxErrors:  nums[2],
			RxDropped: nums[3],
			TxBytes:   nums[8],
			TxPackets: nums[9],
			TxErrors:  nums[10],
			TxDropped: nums[11],
		})
	}
	return stats, nil
}

// ObserveNetwork 采集一次网络观察:addr 源是决策输入,fail-closed(源
// 失败/解析不动 = 整次失败,typed 上浮);route/stats 与可选明细面
// (linkdetail:`ip -d link show`;firewall:`nft list ruleset`)源失败
// 如实记入 SourceErrs 并降级 PARTIAL(展示面诚实降级,不假装完整)。
// 明细面/防火墙源是可选接口(LinkDetailSource/FirewallSource):源未
// 实现时该面缺席(linkdetail 缺席不写 SourceErrs,由 HaveLinkDetail
// 如实区分「没实现」与「失败」;firewall 缺席 = Firewall nil)。
func ObserveNetwork(ctx context.Context, src Source) (Observation, error) {
	if src == nil {
		return Observation{}, errs.E(errs.CodeInternal, "network: observation requires a source")
	}
	obs := Observation{ObservedAt: time.Now(), SourceErrs: map[string]string{}}
	addrRaw, err := src.IPAddr(ctx)
	if err != nil {
		return Observation{}, err // EXEC_* / CodeSourceFailed 原样上浮,不化妆
	}
	links, err := ParseAddrShow(addrRaw)
	if err != nil {
		return Observation{}, err
	}
	obs.Links = links

	if ds, ok := src.(LinkDetailSource); ok {
		detailRaw, derr := ds.IPDetailLink(ctx)
		if derr != nil {
			obs.SourceErrs["linkdetail"] = derr.Error()
		} else {
			detailLinks, perr := ParseDetailLink(detailRaw)
			if perr != nil {
				obs.SourceErrs["linkdetail"] = perr.Error()
			} else {
				mergeLinkDetail(obs.Links, detailLinks)
				obs.HaveLinkDetail = true
			}
		}
	}

	if ns, ok := src.(NetworkdSource); ok {
		// 按链调用(addr 面是链路集合的权威;每链一份 status)。
		// 任一链读取失败 = 面不完整,fail-closed 整面缺席(纪律 5;
		// DHCP 预检据此拒绝)。
		configs := map[string]string{}
		nfail := ""
		for _, l := range obs.Links {
			nRaw, nerr := ns.NetworkctlStatus(ctx, l.BaseName)
			if nerr != nil {
				nfail = l.BaseName + ": " + nerr.Error()
				break
			}
			cfg, perr := ParseNetworkctlStatus(nRaw)
			if perr != nil {
				nfail = l.BaseName + ": " + perr.Error()
				break
			}
			for name, base := range cfg {
				configs[name] = base
			}
		}
		// 生效文件内容面(naslo-ptcm G):源具备文件读取能力时逐链冻结
		// 原 DHCP= 词(回退词的事实源)。任一链读取失败 = 面不完整,
		// 与 status 同规 fail-closed 整面缺席——没有原词的 dhcp 批回退
		// 不可证(§10),不能带着猜的回退词放行。
		var words map[string]string
		if dfs, ok := src.(NetworkdFileSource); ok {
			words = map[string]string{}
			for name, path := range configs {
				fRaw, ferr := dfs.NetworkdFile(ctx, path)
				if ferr != nil {
					nfail = name + ": " + ferr.Error()
					break
				}
				words[name] = parseNetworkdDHCP(fRaw)
			}
		}
		if nfail != "" {
			obs.SourceErrs["networkctl"] = nfail
		} else {
			obs.NetworkdConfigs = configs
			obs.NetworkdDHCP = words
			obs.HaveNetworkd = true
		}
	}

	if fs, ok := src.(FirewallSource); ok {
		nftRaw, ferr := fs.NftRuleset(ctx)
		if ferr != nil {
			obs.SourceErrs["firewall"] = firewallSourceReason(ferr)
		} else {
			summary, perr := ParseNftRuleset(nftRaw)
			if perr != nil {
				obs.SourceErrs["firewall"] = perr.Error()
			} else {
				obs.Firewall = &summary
			}
		}
	}

	routeRaw, rerr := src.IPRoute(ctx)
	if rerr != nil {
		obs.SourceErrs["route"] = rerr.Error()
	} else {
		routes, perr := ParseRouteShow(routeRaw)
		if perr != nil {
			obs.SourceErrs["route"] = perr.Error()
		} else {
			obs.Routes = routes
		}
	}

	devRaw, derr := src.ProcNetDev(ctx)
	if derr != nil {
		obs.SourceErrs["proc"] = derr.Error()
	} else {
		stats, perr := ParseProcNetDev(devRaw)
		if perr != nil {
			obs.SourceErrs["proc"] = perr.Error()
		} else {
			obs.Stats = stats
		}
	}

	if len(obs.SourceErrs) == 0 {
		obs.Coverage = CoverageFull
	} else {
		obs.Coverage = CoveragePartial
	}
	return obs, nil
}

// firewallAbsentReason 是防火墙规则集观察能力缺席时的呈现原因(票
// naslo-78vb)。它不臆测是 nft 工具缺席还是 helper 未登记只读动作。
// PARTIAL 语义不掩盖(缺席不折成空规则集,不假装观测成功),其余源错误
// (真失败/取消/超时)原样携带不吞。
const firewallAbsentReason = "firewall: nftables observation capability unavailable"

// firewallSourceReason 把旧 executil 缺席码翻译为能力缺席原因;生产
// helper adapter 将 ACTION_UNKNOWN 规范成同一人类可读原因,其余错误原样。
func firewallSourceReason(err error) string {
	var e *errs.Error
	if errors.As(err, &e) && e.Code == executil.CodeClassUnregistered {
		return firewallAbsentReason
	}
	return err.Error()
}

// linkHasDynamicAddr 报告链路是否携带 dynamic 旗标的全局地址(DHCP
// 租约的观察事实;DHCP 意图的结算锚)。
func linkHasDynamicAddr(obs Observation, link string) bool {
	for _, l := range obs.Links {
		if l.Name != link && l.BaseName != link {
			continue
		}
		for _, a := range l.Addrs {
			if a.Scope == "global" && a.Dynamic {
				return true
			}
		}
	}
	return false
}

// baseIfName 拆出 '@' 之前的内核设备名(veth 的 "veth0@if2"、vlan 的
// "bond0.100@bond0" 是 iproute2 的展示标注;内核设备名不含 '@' 段)。
func baseIfName(name string) string {
	if i := strings.IndexByte(name, '@'); i >= 0 {
		return name[:i]
	}
	return name
}

// mergeLinkDetail 把 -d 明细面的每链路事实按名并入观察(链路集合以
// addr 面为权威,两源各自枚举同一内核世界;明细里多出的链路是源间
// 竞态的诚实证据,丢弃并明记——两读之间世界变了,下一轮观察自会
// 收敛;不合并会把幽灵链路放进决策输入)。
func mergeLinkDetail(links, details []Link) {
	byName := make(map[string]Link, len(links))
	for _, d := range details {
		byName[d.Name] = d
	}
	for i := range links {
		d, ok := byName[links[i].Name]
		if !ok {
			continue // 两读间消失的链路:下一轮观察收敛,不猜补
		}
		links[i].DevKind = d.DevKind
		links[i].Detail = d.Detail
	}
}

// linkHeaderRe 是链路头行的文本词形(`ip link show`/`-d link show` 明细
// 面,observe_link.go;`2: ens18: <BROADCAST,MULTICAST,UP,LOWER_UP> …`)。
// 名字段允许 '@'(veth 的 name@ifN 观测形态),不允许 ':'。
var linkHeaderRe = regexp.MustCompile(`^(\d+): (.+): <([^>]*)>(.*)$`)

// scanLinkAttrs 消费文本链路头行的键值尾段(-d link show 明细面共用,
// observe_link.go;mtu/state/master 消费,qdisc/mode 等展示键跳过)。
// mtu 非数字是协议偏差。
func scanLinkAttrs(l *Link, rest string) error {
	tokens := strings.Fields(rest)
	for i := 0; i < len(tokens); i++ {
		switch tokens[i] {
		case "mtu":
			if i+1 >= len(tokens) {
				return malformedLine("mtu without value", rest)
			}
			mtu, err := strconv.Atoi(tokens[i+1])
			if err != nil {
				return malformedLine("mtu is not a number", rest)
			}
			l.MTU = mtu
			i++
		case "state":
			if i+1 >= len(tokens) {
				return malformedLine("state without value", rest)
			}
			l.OperState = tokens[i+1]
			i++
		case "master":
			if i+1 >= len(tokens) {
				return malformedLine("master without value", rest)
			}
			l.Master = tokens[i+1]
			i++
		default:
			// qdisc/group/qlen/mode 等展示属性:本面不消费,跳过。
		}
	}
	return nil
}

// splitFlags 拆文本头行 <> 内的接口标志(-d link show 明细面共用;
// -json 词形的 flags 是数组,直通不拆)。
func splitFlags(s string) []string {
	return strings.Split(s, ",")
}

// malformedLine 构造 typed 协议偏差(带截断后的行原文,便于回查)。
// 文本词形面(-d link 明细、nft ruleset、/proc/net/dev)继续用它;
// -json 词形面用 malformedDoc。
func malformedLine(what, line string) error {
	return errs.E(CodeObservationMalformed, "network: "+what,
		"line", truncateForDetail(line))
}

// malformedDoc 构造 typed 协议偏差(原因截断到 detail 安全长度,不携带
// 整页宿主输出)。
func malformedDoc(what string, cause error) error {
	if cause != nil {
		return errs.E(CodeObservationMalformed, "network: "+what,
			"cause", truncateForDetail(cause.Error()))
	}
	return errs.E(CodeObservationMalformed, "network: "+what)
}

// truncateForDetail 把行原文截到 detail 安全长度(错误细节不携带整页
// 宿主输出)。
func truncateForDetail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 120 {
		return s[:120]
	}
	return s
}
