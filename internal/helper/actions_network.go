package helper

// network.addr.add / network.addr.del / network.route.add /
// network.route.del 动作族（naslo-dz8.1 执行腿）：网络配置执行腿经
// nas-helper 受控动作族执行 iproute2 命令（architecture.md §10 已入文
// 裁决：白名单化精确 argv 逐条 spawn；选型依据 docs/audit/
// netlink-vs-iproute2.md 与用户 2026-10-07 采纳裁决）。与 mount/format/
// wipe 族同构形态——绝对路径 ip 二进制 + typed payload 严格解码 → 精确
// argv 渲染；spawn 由 cmd/nas-helper 注入，超时杀进程组按三事实上报。
//
// 与 format/wipe 两族的两处刻意差异：
//
//   - 无 pre-spawn 物理门：format/wipe 的目标盘二次核验门服务于破坏性
//     动词的前门全额担保；地址/路由动词没有物理破坏半径，业务授权在
//     领域安全预检（管理面存活/已在否/链路在否，domain/network 的
//     PreviewApply），helper 只钉词形。观察与执行之间的 TOCTOU（链路
//     消失等）由内核拒绝的观察到的非零退出如实回答，不靠猜测性门。
//   - 无 probe 读回腿：§10 裁决逐字「每条动作后必须经既有观察通道重读
//     真实状态作为唯一结算依据（exit 0 不承诺生效）」——结算通道就是
//     领域侧既有观察面（`ip addr/route show` 解析，observe.go）。本族
//     若再带一条探针会制造第二个结算面；因此本族 exit 0 明确不是生效
//     证据，逐条重观察结算归领域 Applier（domain/network apply.go），
//     这与 format/wipe 用 blkid 探针补齐「领域无其他读回通道」的情形
//     相反。
//
// argv 红线：四个动作的 argv 只由词形校验过的 payload 字段渲染（本文件
// 的四个导出渲染函数是唯一拼写来源，领域侧回退脚本消费同一组函数）。
// 永不渲染任何强制/替换旗标（--force、replace、flush 等不在词表）——
// 领域预检拒绝的组合没有「强制执行」后门。
//
// 幂等语义（诚实钉死）：零重试。每个写动词是单条 netlink 消息，内核
// 拒绝（exit 2）与语法/设备缺席（exit 1）是观察到的失败终态；超时/
// 收割失败是 UNCERTAIN。调用方（领域 Applier）在每条动作后重观察结算，
// 绝不凭 exit code 折叠成功。

import (
	"net/netip"
	"strconv"
	"time"
)

// 动作名（wire-stable）：一个动作族共享一个绝对路径 ip 二进制（registry
// 的"动作=工具"形态，四动作绑同一 bin）。
const (
	ActionAddrAdd  = "network.addr.add"
	ActionAddrDel  = "network.addr.del"
	ActionRouteAdd = "network.route.add"
	ActionRouteDel = "network.route.del"
)

// 本族拒绝的 reason token（Details["reason"]，封闭词表）。词形门全部
// 在 spawn 之前判定的纯事实（422 形）；kernel 侧结局不走这些 token。
const (
	// ReasonNetLinkNameInvalid:链路名不是 IFNAMSIZ 词形（空/超 15 字节/
	// 空白控制字符 '/'/路径段伪装）。
	ReasonNetLinkNameInvalid = "NETWORK_LINK_NAME_INVALID"
	// ReasonNetAddrNotCanonical:addr 不是 canonical CIDR 拼写(netip 可
	// 解析但与 canonical 不等,如 IPv6 大写/非压缩形)——argv 与领域
	// 结算必须同一拼写,非 canonical 在前门拒绝。
	ReasonNetAddrNotCanonical = "NETWORK_ADDR_NOT_CANONICAL"
	// ReasonNetViaNotCanonical:via 不是 canonical IP 拼写。
	ReasonNetViaNotCanonical = "NETWORK_VIA_NOT_CANONICAL"
	// ReasonNetDstInvalid:dst 既不是 "default" 也不是 canonical 前缀。
	ReasonNetDstInvalid = "NETWORK_DST_INVALID"
	// ReasonNetMetricOutOfRange:metric 越出内核 u32 上界。
	ReasonNetMetricOutOfRange = "NETWORK_METRIC_OUT_OF_RANGE"
	// ReasonNetDevRequired:route add 没有出口链路(意图词表 static-route
	// 必填 dev;helper 侧镜像同一条形状规则)。
	ReasonNetDevRequired = "NETWORK_DEV_REQUIRED"
)

// networkFamilyTimeout 是本族声明的子进程预算:地址/路由是毫秒级
// netlink 往返,30s 对慢驱动停顿已宽裕(声明即契约,超时由 runner 杀
// 整组并按三事实上报)。
const networkFamilyTimeout = 30 * time.Second

// AddrPayload 是 network.addr.add/del 的 typed payload:链路上精确增删
// 一个 CIDR。Addr 必须是 canonical 拼写(领域侧 canonicalIntent 单点
// canonical 化;helper 前门复读同一条规则)。
type AddrPayload struct {
	Link string `json:"link"`
	Addr string `json:"addr"`
}

// RoutePayload 是 network.route.add/del 的 typed payload。Via/Dev 是
// 意图轴:route add 必填 Dev;route del 两轴皆可选(缺席的轴不进 argv,
// 与领域 routeMatchesIntent 的按声明轴匹配同语义)。Metric 只在 route
// add 语义里(>0 渲染,0=内核缺省不渲染);route del 不携带 metric 轴。
type RoutePayload struct {
	Dst    string `json:"dst"`
	Via    string `json:"via,omitempty"`
	Dev    string `json:"dev,omitempty"`
	Metric int    `json:"metric,omitempty"`
}

// NetworkTools 携带本族的工具绝对路径(参数化常量,部署可覆盖)。NftTool
// 服务防火墙动作族(RegisterFirewallFamily;缺席 → 整族不注册,诚实缺席)。
type NetworkTools struct {
	IPTool         string
	NftTool        string
	NetworkctlTool string
}

// AddrAddArgs 渲染 `ip addr add` 参数(不含 argv[0])。导出:领域侧回退
// 脚本消费同一拼写来源(dz8.1 回退产物=可人审计的纯 ip 脚本)。
func AddrAddArgs(cidr, link string) []string {
	return []string{"addr", "add", cidr, "dev", link}
}

// AddrDelArgs 渲染 `ip addr del` 参数(不含 argv[0])。
func AddrDelArgs(cidr, link string) []string {
	return []string{"addr", "del", cidr, "dev", link}
}

// RouteAddArgs 渲染 `ip route add` 参数(不含 argv[0]):
// route add <dst> [via <via>] dev <dev> [metric <n>]。metric 0 = 内核
// 缺省,不渲染。dst 取 "default" 或前缀原文。
func RouteAddArgs(dst, via, dev string, metric int) []string {
	args := []string{"route", "add", dst}
	if via != "" {
		args = append(args, "via", via)
	}
	if dev != "" {
		args = append(args, "dev", dev)
	}
	if metric > 0 {
		args = append(args, "metric", strconv.Itoa(metric))
	}
	return args
}

// RouteDelArgs 渲染 `ip route del` 参数(不含 argv[0]):
// route del <dst> [via <via>] [dev <dev>]。缺席的意图轴不进 argv(按
// 声明轴删,不猜补);metric 不是删除轴,永不渲染。
func RouteDelArgs(dst, via, dev string) []string {
	args := []string{"route", "del", dst}
	if via != "" {
		args = append(args, "via", via)
	}
	if dev != "" {
		args = append(args, "dev", dev)
	}
	return args
}

// RegisterNetworkFamily 登记地址/路由四动作。工具启动期解析:ip 缺文件
// 或未点名 → 整族不注册(调用得到 typed unknown-action 拒绝,边界陈述
// 保持诚实);相对路径是配置形状错误,boot 拒绝(绝不走 PATH)。返回
// 实际注册的动作名(boot 日志素材)。
func (r *Registry) RegisterNetworkFamily(tools NetworkTools) ([]string, error) {
	if tools.IPTool == "" {
		return nil, nil // 未点名:整族不注册(边界陈述保持诚实)
	}
	ipBin, err := resolveTool(tools.IPTool)
	if err != nil {
		return nil, err
	}
	if ipBin == "" {
		return nil, nil // 缺 ip:整族不注册(边界陈述保持诚实)
	}
	register(r, TypedSpec[AddrPayload]{
		Name:    ActionAddrAdd,
		Tool:    ipBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *AddrPayload) error {
			if err := validateNetIfName(p.Link); err != nil {
				return err
			}
			return validateCanonicalPrefix(p.Addr, ReasonNetAddrNotCanonical)
		},
		Plan: func(p *AddrPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    ipBin,
				Args:    AddrAddArgs(p.Addr, p.Link),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[AddrPayload]{
		Name:    ActionAddrDel,
		Tool:    ipBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *AddrPayload) error {
			if err := validateNetIfName(p.Link); err != nil {
				return err
			}
			return validateCanonicalPrefix(p.Addr, ReasonNetAddrNotCanonical)
		},
		Plan: func(p *AddrPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    ipBin,
				Args:    AddrDelArgs(p.Addr, p.Link),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[RoutePayload]{
		Name:    ActionRouteAdd,
		Tool:    ipBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *RoutePayload) error {
			return p.validate(true)
		},
		Plan: func(p *RoutePayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    ipBin,
				Args:    RouteAddArgs(p.Dst, p.Via, p.Dev, p.Metric),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[RoutePayload]{
		Name:    ActionRouteDel,
		Tool:    ipBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *RoutePayload) error {
			return p.validate(false)
		},
		Plan: func(p *RoutePayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    ipBin,
				Args:    RouteDelArgs(p.Dst, p.Via, p.Dev),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	return []string{ActionAddrAdd, ActionAddrDel, ActionRouteAdd, ActionRouteDel}, nil
}

// validate 是 RoutePayload 的词形校验(devRequired 镜像意图词表:
// static-route 必填出口;route-remove 两轴可选)。
func (p *RoutePayload) validate(devRequired bool) error {
	if err := validateRouteDstWord(p.Dst); err != nil {
		return err
	}
	if p.Via != "" {
		if err := validateCanonicalAddr(p.Via, ReasonNetViaNotCanonical); err != nil {
			return err
		}
	}
	if devRequired && p.Dev == "" {
		return gateRefuse(ReasonNetDevRequired,
			"route add requires an egress dev (static-route intent vocabulary)")
	}
	if p.Dev != "" {
		if err := validateNetIfName(p.Dev); err != nil {
			return err
		}
	}
	if p.Metric < 0 || p.Metric > maxNetMetric {
		return gateRefuse(ReasonNetMetricOutOfRange,
			"metric %d is outside 0..%d (kernel u32)", p.Metric, maxNetMetric)
	}
	return nil
}

// maxNetMetric 是内核 u32 metric 上界(与领域意图词表同一数值,helper
// 侧独立声明——helper 不 import 领域,数值漂移由两侧钉测对齐)。
const maxNetMetric = 4294967295

// validateNetIfName 钉链路名词形:1..15 字节(IFNAMSIZ 16 含 NUL),禁
// 空白/控制字符/'/'(接口名是 argv 与 iproute2 生态的敌意输入面),禁
// "."/".."(路径遍历伪装)。与领域侧 validateIfName 同一规则,独立实现
// (helper 不 import 领域私有符号,deviceNumberOfRdev 先例)。
func validateNetIfName(name string) error {
	if name == "" || len(name) > 15 || name == "." || name == ".." {
		return gateRefuse(ReasonNetLinkNameInvalid,
			"link name %q is not an IFNAMSIZ-shaped interface name", name)
	}
	for i := 0; i < len(name); i++ {
		if c := name[i]; c <= 0x20 || c == 0x7f || c == '/' {
			return gateRefuse(ReasonNetLinkNameInvalid,
				"link name %q contains whitespace, control characters or '/'", name)
		}
	}
	return nil
}

// validateCanonicalPrefix 钉 CIDR 的 canonical 拼写:netip 可解析且
// 重拼写相等(IPv6 大写/非压缩形在此拒绝——argv 与领域结算必须同一
// 拼写,拼写差异不允许漂到执行后才暴露)。
func validateCanonicalPrefix(s, reason string) error {
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return gateRefuse(reason, "addr %q is not a CIDR prefix", s)
	}
	if p.String() != s {
		return gateRefuse(reason,
			"addr %q is not the canonical spelling (want %q)", s, p.String())
	}
	return nil
}

// validateCanonicalAddr 钉裸 IP 的 canonical 拼写(网关轴)。
func validateCanonicalAddr(s, reason string) error {
	a, err := netip.ParseAddr(s)
	if err != nil {
		return gateRefuse(reason, "via %q is not an IP address", s)
	}
	if a.String() != s {
		return gateRefuse(reason,
			"via %q is not the canonical spelling (want %q)", s, a.String())
	}
	return nil
}

// validateRouteDstWord 钉路由目的:"default" 词或 canonical 前缀。
func validateRouteDstWord(dst string) error {
	if dst == "default" {
		return nil
	}
	return validateCanonicalPrefix(dst, ReasonNetDstInvalid)
}
