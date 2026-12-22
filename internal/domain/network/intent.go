package network

// 配置意图面:静态地址/路由的意图词形、对新鲜观察的预览(零变更)与
// Apply 形状。
//
// 形状(naslo 先例:protection 的 Preview/Apply 两段 + 决策锚):
//
//	PreviewApply   纯决策——意图逐条对观察取证(链路在否/地址路由已在否),
//	               投影后的管理面存活预检(safety.go),零 IO 零变更。
//	               任一拒绝 = 整批拒绝(组合不安全就拒绝,不半应用)。
//	ApplyChange    确认门(confirm,428)→ 预检 → Applier 端口执行。
//	               Applier 是域声明端口,VM 腿落地前装配无实现:typed
//	               NOT_IMPLEMENTED(fail-closed,绝不静默装成功)。
//
// 意图台账的持久化与限时回退归 naslo-dz8.2(本票 BLOCKS 它):PlanDigest
// 是操作员确认的决策锚(sha256 over canonical intents,configexport 的
// manifestDigest 同型),dz8.2 的恢复依据以它对齐本次变更范围。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// 意图类别封闭词表(运行时不猜:词表外一律 CodeIntentInvalid)。
const (
	// IntentKindAddrAdd 在链路上添加一个静态地址(CIDR)。
	IntentKindAddrAdd = "static-address"
	// IntentKindAddrRemove 从链路上移除一个地址(按 CIDR 精确匹配)。
	IntentKindAddrRemove = "address-remove"
	// IntentKindRouteAdd 添加一条静态路由(主表)。
	IntentKindRouteAdd = "static-route"
	// IntentKindRouteRemove 移除一条路由(按目的 + 可选网关/出口匹配)。
	IntentKindRouteRemove = "route-remove"
	// IntentKindBondCreate 创建一个 Bond 设备(naslo-dz8.1 续作腿)。
	// Mode 缺省 = 内核 balance-rr;Miimon 缺省 0。成员收编是独立的
	// link-master 意图(批内组合;Members 轴不在创建意图上——内核对
	// 成员的收编是逐设备动作,一词一动作,回退反演才逐条可证)。
	IntentKindBondCreate = "bond-create"
	// IntentKindVLANCreate 在母口上创建一个 VLAN 子接口(Parent + VlanID)。
	IntentKindVLANCreate = "vlan-create"
	// IntentKindBridgeCreate 创建一个 Bridge 设备(STP 缺省 off)。
	IntentKindBridgeCreate = "bridge-create"
	// IntentKindLinkRemove 删除一个链路设备(bond/vlan/bridge;物理网卡
	// 不在本词表的删除对象里——ip link del 对物理口不是本域的配置对象)。
	IntentKindLinkRemove = "link-remove"
	// IntentKindLinkMaster 把一条链路收编进 bond/bridge(成员收编)。
	IntentKindLinkMaster = "link-master"
	// IntentKindLinkUnmaster 把一条链路从其 master 之下脱离。
	IntentKindLinkUnmaster = "link-unmaster"
	// IntentKindBondPrimary 设定 bond 的主成员(naslo-dz8.1 primary 执行
	// 轴,一词一动作)。目标必须是该 bond 的成员:已收编(观察 master
	// 事实)或批内收编(先 link-master 再 bond-primary)。primary 对未
	// 收编成员没有可证事实——内核静默接受设置但 -d 明细不回显 primary
	// 键(实机钉定,U4/p1 同源),写后读回不可证的轴不派发。
	IntentKindBondPrimary = "bond-primary"
	// IntentKindFirewallRuleAdd 在本域专属表(naslo)铸造一条带凭证
	// (comment "naslo:<id>")的规则(naslo-dz8.1 批 2)。一词一动作的
	// 注记:编排含幂等 bootstrap 前置(helper network.fw.init,观察证明
	// 表/链缺席才发,每步独立结算)——表/链是基础设施,不是操作员可
	// 表达的配置对象,§10 的管理对象是规则本身,故不设独立 bootstrap 词。
	IntentKindFirewallRuleAdd = "fw-rule-add"
	// IntentKindFirewallRuleRemove 按 ID 删除一条 managed 规则(句柄由
	// 领域侧从观察台账解析;外部规则在预检被保留闸拒绝,永不进入执行)。
	IntentKindFirewallRuleRemove = "fw-rule-del"
	// IntentKindDHCPEnable / IntentKindDHCPDisable 在链路的 networkd
	// 配置上落 DHCPv4 drop-in(naslo-dz8.1 批 3:enable=`DHCP=ipv4`,
	// disable=`DHCP=no` 覆写词——drop-in 标量键后写胜,disable 无需
	// 「移除文件」语义,双向都是纯写+reload,反演对称可证)。协议族
	// ipv4 照真机竖切钉定(network-dhcp-vertical.sh:lab dnsmasq
	// DHCPv4 事务,addr.Dynamic 读回)。编排=helper file.write 幂等
	// drop-in + network.networkctl.reload,结算锚=观察面 addr.Dynamic
	// (有界重观察窗:租约获取需要时间,单次读回会假阴)。
	IntentKindDHCPEnable  = "dhcp-enable"
	IntentKindDHCPDisable = "dhcp-disable"
	// IntentKindMTUSet 把一条链路的 MTU 设为给定值(naslo-dz8.4,link 轴
	// + mtu 数值轴)。一词一动作:净设定,无 replace 语义(同批双设定按
	// 已计划拒绝,拆批提交)。qna/03 §A1「高级模式可配置 IP、DHCP、静态
	// 地址、MTU 等」。
	IntentKindMTUSet = "mtu-set"
)

// intentKinds 是词表全集(校验单点)。
var intentKinds = map[string]bool{
	IntentKindAddrAdd: true, IntentKindAddrRemove: true,
	IntentKindRouteAdd: true, IntentKindRouteRemove: true,
	IntentKindBondCreate: true, IntentKindVLANCreate: true,
	IntentKindBridgeCreate: true, IntentKindLinkRemove: true,
	IntentKindLinkMaster: true, IntentKindLinkUnmaster: true,
	IntentKindBondPrimary:     true,
	IntentKindFirewallRuleAdd: true, IntentKindFirewallRuleRemove: true,
	IntentKindDHCPEnable: true, IntentKindDHCPDisable: true,
	IntentKindMTUSet: true,
}

// firewallKinds 是防火墙意图全集(取证面 = 规则集枚举台账,预检与结算
// 都显式检查该面,fail-closed)。
var firewallKinds = map[string]bool{
	IntentKindFirewallRuleAdd: true, IntentKindFirewallRuleRemove: true,
}

// dhcpKinds 是 DHCP 意图全集(取证面 = addr 面的动态租约 + networkd 面
// 的 drop-in 寻址;预检与结算显式检查后者,fail-closed)。
var dhcpKinds = map[string]bool{
	IntentKindDHCPEnable: true, IntentKindDHCPDisable: true,
}

// linkCreateKinds 是链路创建类意图全集(需要 -d link 明细面作决策证据:
// 设备类型与 bond/vlan/bridge 键值只有明细面可证)。
var linkCreateKinds = map[string]bool{
	IntentKindBondCreate: true, IntentKindVLANCreate: true, IntentKindBridgeCreate: true,
}

// needsLinkDetail 报告一类意图的取证/结算是否依赖 -d link 明细面:链路
// 创建类(设备存在性与类型只有明细面可证)与 bond-primary(primary 键
// 只在收编后回显、只有明细面可证)。verifyPremises 的执行前门与
// settlementBlocked 的结算门共用同一条判定(证据缺口 fail-closed)。
func needsLinkDetail(kind string) bool {
	return linkCreateKinds[kind] || kind == IntentKindBondPrimary
}

// routeDstDefault 是静态路由目的的缺省词("default" 路由)。
const routeDstDefault = "default"

// maxRouteMetric 是内核 u32 metric 的上界。
const maxRouteMetric = 4294967295

// maxNetMTU 是 mtu-set 数值轴的词法上界(INT_MAX):实机钉定
// (unshare -rn netns,iproute2 7.2.0,2026-10-08,原则 9)——iproute2 的
// mtu 解析上界是 INT_MAX,2147483647 受理、2147483648 起逐字
// `Error: argument "…" is wrong: Invalid "mtu" value` exit 255(spawn
// 之前的词法拒绝,无可派发效应)。下限 1 是领域词表收紧:内核按设备类型
// 的 minmtu/maxmtu 执界(ether 68..65535;dummy/lo 报 0=不设限,mtu 0
// 只在后者受理)——「IPv4 最小 68」是 ether 族的设备下限不是全域常数
// (回环 65536 同样否证全域 65535 上限),设备专属界不进词表:越界是
// 内核侧观察到的失败终态(exit 2,逐字 `Error: mtu less than device
// minimum.` / `greater than device maximum.`),由强制重观察如实结算,
// 不在 spawn 前复制内核的设备属性门。0 不是可表达的意图(vlan id
// 1..4094 对内核 0..4095 的收紧同一先例)。与 helper 侧 maxNetMTU 同一
// 数值,helper 不 import 领域,漂移由两侧钉测对齐(maxRouteMetric 先例)。
const maxNetMTU = 2147483647

// Intent 是一条配置意图(transport 中立;json 拼写是 PlanDigest 决策锚
// 的稳定契约,不随手改字段名)。链路创建/收编轴(naslo-dz8.1 续作腿,
// 全部 omitempty:旧批的 digest 不受新字段影响)。
type Intent struct {
	Kind   string `json:"kind"`
	Link   string `json:"link,omitempty"`   // 地址意图:目标链路;链路意图:设备名(内核名,禁 '@')
	Addr   string `json:"addr,omitempty"`   // 地址意图:CIDR(如 10.0.0.9/24)
	Dst    string `json:"dst,omitempty"`    // 路由意图:"default" 或前缀
	Via    string `json:"via,omitempty"`    // 路由意图:网关(可选)
	Dev    string `json:"dev,omitempty"`    // 路由意图:出口链路(static-route 必填)
	Metric int    `json:"metric,omitempty"` // 路由意图:metric(缺省 0)
	// Mode 是 bond-create 的 bonding 模式(""=内核缺省 balance-rr,
	// canonical 化归一为词表值)。
	Mode string `json:"mode,omitempty"`
	// Miimon 是 bond-create 的 MII 监测间隔 ms(0=内核缺省,不渲染)。
	Miimon int `json:"miimon,omitempty"`
	// Parent 是 vlan-create 的母口 / link-master 的目标主设备 /
	// bond-primary 的主成员(本 bond 的一个收编成员)。
	Parent string `json:"parent,omitempty"`
	// VlanID 是 vlan-create 的 VLAN ID(1..4094)。
	VlanID int `json:"vlanId,omitempty"`
	// STP 是 bridge-create 的 STP 开关(""=内核缺省 off,canonical 化
	// 归一为 "off")。
	STP string `json:"stp,omitempty"`
	// RuleID 是 fw-rule-del 的寻址轴(规则 ID = comment 凭证后缀)与
	// fw-rule-add 反演形的回指轴。
	RuleID string `json:"ruleId,omitempty"`
	// Rule 是 fw-rule-add 的规则轴(操作员提交形;Origin/Handle/Chain
	// 是证据轴,提交面不携带——见 validateIntent)。nil = 非提交形。
	Rule *FirewallRule `json:"rule,omitempty"`
	// RuleSpec 是 fw-rule-add 反演形的规则原文(nft canonical 回显字节,
	// 观察台账取回;回退产物重铸消费——操作员提交形禁止携带,提交面的
	// 规则拼写只来自语义轴渲染,单点在 helper 渲染函数)。
	RuleSpec string `json:"ruleSpec,omitempty"`
	// MTU 是 mtu-set 的数值轴(1..2147483647;实机钉定的词法界见
	// maxNetMTU)。omitempty:旧批 digest 不受新字段影响,0 也不在词表。
	MTU int `json:"mtu,omitempty"`
}

// PlanDigest 是一次意图批的决策锚:canonical JSON 的 sha256 hex。
func PlanDigest(intents []Intent) string {
	blob, err := jsonx.CanonicalJSON(intents)
	if err != nil {
		// Intent 是纯值类型,canonical 化不失败;防御性兜底不吞错。
		return ""
	}
	sum := sha256.Sum256(blob)
	return hex.EncodeToString(sum[:])
}

// validateIntent 是单条意图的纯形状校验(spawn 之前可判定的 422):
// 词表、链路名形态(IFNAMSIZ 16 含 NUL)、netip 可解析的 CIDR/网关、
// metric 上界。
func validateIntent(in Intent) error {
	if !intentKinds[in.Kind] {
		return errs.E(CodeIntentInvalid,
			"network: intent kind outside the closed vocabulary",
			"field", "kind", "kind", in.Kind)
	}
	switch in.Kind {
	case IntentKindAddrAdd, IntentKindAddrRemove:
		if err := validateIfName(in.Link, "link"); err != nil {
			return err
		}
		if _, err := netip.ParsePrefix(in.Addr); err != nil {
			return errs.E(CodeIntentInvalid,
				"network: addr must be a CIDR prefix (address and mask length)",
				"field", "addr", "addr", in.Addr)
		}
	case IntentKindRouteAdd:
		if err := validateIfName(in.Dev, "dev"); err != nil {
			return err
		}
		if err := validateRouteDst(in.Dst); err != nil {
			return err
		}
		if err := validateOptionalAddr(in.Via, "via"); err != nil {
			return err
		}
		if in.Metric < 0 || in.Metric > maxRouteMetric {
			return errs.E(CodeIntentInvalid,
				"network: metric must be within 0..4294967295",
				"field", "metric")
		}
	case IntentKindRouteRemove:
		if err := validateRouteDst(in.Dst); err != nil {
			return err
		}
		if err := validateOptionalAddr(in.Via, "via"); err != nil {
			return err
		}
		if in.Dev != "" {
			if err := validateIfName(in.Dev, "dev"); err != nil {
				return err
			}
		}
	case IntentKindBondCreate, IntentKindVLANCreate, IntentKindBridgeCreate, IntentKindLinkRemove,
		IntentKindLinkMaster, IntentKindLinkUnmaster, IntentKindBondPrimary, IntentKindMTUSet:
		// 链路级意图按内核设备名寻址:'@' 是 iproute2 的展示标注分隔符
		// (veth 对端/vlan 母口),创建带 '@' 的名字会与观测形态冲突;观察
		// 匹配按 BaseName('@' 之前)进行,意图名禁 '@'。
		if strings.Contains(in.Link, "@") {
			return errs.E(CodeIntentInvalid,
				"network: link intent names must not contain '@' (the kernel device name, not the iproute2 display form)",
				"field", "link", "link", in.Link)
		}
		if err := validateIfName(in.Link, "link"); err != nil {
			return err
		}
		switch in.Kind {
		case IntentKindBondCreate:
			if in.Mode != "" && !bondModes[in.Mode] {
				return errs.E(CodeIntentInvalid,
					"network: bond mode outside the closed vocabulary",
					"field", "mode", "mode", in.Mode)
			}
			if in.Miimon < 0 || in.Miimon > maxRouteMetric {
				return errs.E(CodeIntentInvalid,
					"network: miimon must be within 0..4294967295",
					"field", "miimon")
			}
		case IntentKindVLANCreate:
			if err := validateIfName(in.Parent, "parent"); err != nil {
				return err
			}
			if strings.Contains(in.Parent, "@") {
				return errs.E(CodeIntentInvalid,
					"network: vlan parent must be a plain interface name",
					"field", "parent", "parent", in.Parent)
			}
			if in.Link == in.Parent {
				return errs.E(CodeIntentInvalid,
					"network: vlan device must differ from its parent",
					"field", "link", "link", in.Link)
			}
			if in.VlanID < 1 || in.VlanID > 4094 {
				return errs.E(CodeIntentInvalid,
					"network: vlan id must be within 1..4094",
					"field", "vlanId")
			}
		case IntentKindBridgeCreate:
			if in.STP != "" && !stpStates[in.STP] {
				return errs.E(CodeIntentInvalid,
					"network: bridge stp must be on or off",
					"field", "stp", "stp", in.STP)
			}
		case IntentKindLinkMaster:
			if err := validateIfName(in.Parent, "parent"); err != nil {
				return err
			}
			if strings.Contains(in.Parent, "@") {
				return errs.E(CodeIntentInvalid,
					"network: link-master target must be a plain interface name",
					"field", "parent", "parent", in.Parent)
			}
			if in.Link == in.Parent {
				return errs.E(CodeIntentInvalid,
					"network: a link cannot be enslaved to itself",
					"field", "link", "link", in.Link)
			}
		case IntentKindBondPrimary:
			if err := validateIfName(in.Parent, "parent"); err != nil {
				return err
			}
			if strings.Contains(in.Parent, "@") {
				return errs.E(CodeIntentInvalid,
					"network: bond primary member must be a plain interface name",
					"field", "parent", "parent", in.Parent)
			}
			if in.Link == in.Parent {
				return errs.E(CodeIntentInvalid,
					"network: a bond cannot be its own primary member",
					"field", "link", "link", in.Link)
			}
		case IntentKindMTUSet:
			// 数值轴词界(实机钉定见 maxNetMTU);link 轴已按内核名收口
			// ('@' 禁 + IFNAMSIZ)。没有 UP/DOWN 前置臂:admin DOWN 的
			// 设备照常受理 MTU 设定(netns 实测 exit 0 读回坐实,与 bond
			// 收编的 admin-up quirk 不同源)。
			if in.MTU < 1 || in.MTU > maxNetMTU {
				return errs.E(CodeIntentInvalid,
					"network: mtu must be within 1..2147483647 (device-type bounds are the kernel's observed verdict)",
					"field", "mtu")
			}
		}
	case IntentKindFirewallRuleAdd, IntentKindFirewallRuleRemove:
		// 防火墙意图按规则 ID 寻址,与链路名无关。提交形校验单点:
		// 规则语义轴走 ValidateFirewallRule,凭证词形与证据轴归属在此
		// (Origin/Handle/Chain 是证据轴,提交面不携带;RuleSpec 只在
		// 反演形出现)。
		if in.Kind == IntentKindFirewallRuleAdd {
			if in.Rule == nil {
				return errs.E(CodeIntentInvalid,
					"network: fw-rule-add requires a rule", "field", "rule")
			}
			if in.RuleSpec != "" {
				return errs.E(CodeIntentInvalid,
					"network: fw-rule-add must not carry a rule spec (specs are observation echoes; the operator form spells the rule via its semantic axes)",
					"field", "ruleSpec")
			}
			if err := validateFwRuleID(in.Rule.ID); err != nil {
				return err
			}
			if in.Rule.Origin != "" && in.Rule.Origin != FirewallOriginManaged {
				return errs.E(CodeIntentInvalid,
					"network: fw rule origin is not an operator axis (created rules are managed by definition)",
					"field", "rule.origin", "origin", in.Rule.Origin)
			}
			// 提交面的 Origin 缺省 = managed(铸造定义使然);模型校验
			// 单点收全词表,在副本上归一后验(不动提交批)。
			rule := *in.Rule
			if rule.Origin == "" {
				rule.Origin = FirewallOriginManaged
			}
			if err := ValidateFirewallRule(rule); err != nil {
				return err
			}
			return nil
		}
		if in.RuleID == "" {
			return errs.E(CodeIntentInvalid,
				"network: fw-rule-del requires a rule id", "field", "ruleId")
		}
		if err := validateFwRuleID(in.RuleID); err != nil {
			return err
		}
		if in.Rule != nil || in.RuleSpec != "" {
			return errs.E(CodeIntentInvalid,
				"network: fw-rule-del addresses a rule by id; it carries no rule body",
				"field", "rule")
		}
	case IntentKindDHCPEnable, IntentKindDHCPDisable:
		// DHCP 意图只携带链路轴(协议族 ipv4 照真机竖切钉定;enable=
		// DHCP=ipv4 词,disable=DHCP=no 覆写词——drop-in 标量键后写胜)。
		// 地址轴不是 DHCP 词的轴:静态地址是独立词(static-address),远程
		// 面按同批配对组合(fw-rule-del 不携带规则体同一裁决——静默吞掉
		// 挂错轴的字段是对提交批的谎报)。
		if in.Addr != "" {
			return errs.E(CodeIntentInvalid,
				"network: dhcp intents carry the link axis only; a static address is its own intent (static-address), paired with the disable in the same remote plan",
				"field", "addr", "addr", in.Addr)
		}
		if err := validateIfName(in.Link, "link"); err != nil {
			return err
		}
	}
	return nil
}

// validateIfName 冻结链路名形态:1..15 字节(IFNAMSIZ 16 含 NUL),禁
// 空白/控制字符/'/'(接口名是 argv 与 iproute2 生态的敌意输入面),
// 禁 "." / ".."(路径遍历伪装)。field 是调用方的语境标签(意图里的
// link/dev、拓扑模型里的 name/members),拒绝细节按语境回位。
func validateIfName(name, field string) error {
	if name == "" {
		return errs.E(CodeIntentInvalid, "network: "+field+" name must not be empty", "field", field)
	}
	if len(name) > 15 {
		return errs.E(CodeIntentInvalid, "network: "+field+" name exceeds 15 bytes (IFNAMSIZ)", "field", field, field, name)
	}
	if name == "." || name == ".." {
		return errs.E(CodeIntentInvalid, "network: "+field+" name must not be a path segment", "field", field, field, name)
	}
	for i := 0; i < len(name); i++ {
		// '$' 与反引号一并拒绝(naslo-rwdz7):内核允许两者进 ifname,而
		// 远程变更的回退脚本以 Go %q 插值进 #!/bin/sh——sh 双引号内
		// $(...)/反引号仍执行命令替换。此前防线后置在 helper 的回退词
		// 表门(rollbackIfNameOK),拒绝发生在流程深处;入口即拒,词形
		// 与 helper 门对齐。
		// '"' 与 ';' 一并拒绝(naslo-ehjgv):回退脚本的 drift 标签以 %q 插
		// 值、helper 词表门(rollbackIfNameOK/rollbackQuotedSafe)拒引号——
		// 域入口词形与 helper 门对齐,病态 ifname 的变更在入口 typed 拒
		// 绝,不落到 Schedule 腿才失败(内核允许这些字节进 ifname,词形门
		// 是产品纪律不是内核语义)。
		if c := name[i]; c <= 0x20 || c == 0x7f || c == '/' || c == '$' || c == '`' || c == '"' || c == ';' {
			return errs.E(CodeIntentInvalid,
				"network: "+field+" name must not contain whitespace, control characters, '/', '$', a backquote, a double quote or a semicolon",
				"field", field, field, name)
		}
	}
	return nil
}

// validateRouteDst 校验路由目的:"default" 词或 netip 前缀。
func validateRouteDst(dst string) error {
	if dst == routeDstDefault {
		return nil
	}
	if _, err := netip.ParsePrefix(dst); err != nil {
		return errs.E(CodeIntentInvalid,
			`network: dst must be "default" or a CIDR prefix`,
			"field", "dst", "dst", dst)
	}
	return nil
}

// validateOptionalAddr 校验可选拼写的 IP(空 = 缺省)。
func validateOptionalAddr(v, field string) error {
	if v == "" {
		return nil
	}
	if _, err := netip.ParseAddr(v); err != nil {
		return errs.E(CodeIntentInvalid, "network: "+field+" must be an IP address",
			"field", field, field, v)
	}
	return nil
}

// IntentVerdict 是预览里一条意图的裁决。
type IntentVerdict struct {
	Index   int
	Kind    string
	Status  string // "OK" | "REFUSED"
	Reason  string // 拒绝原因 token(codes.go 词表);OK = ""
	Message string // 人读摘要
}

// 意图裁决状态词表。
const (
	VerdictOK      = "OK"
	VerdictRefused = "REFUSED"
)

// ApplyPreview 是一次意图批对新鲜观察的预览:逐条裁决 + 管理面存活
// 判定。零变更——预览不写任何状态。
type ApplyPreview struct {
	Intents        []IntentVerdict
	Blocked        bool // 任一拒绝 = 整批拒绝
	Refusals       int
	Survives       bool        // 投影后至少一条管理路径存活
	SurvivingPaths []AdminPath // 存活路径(空 = 变更会锁死管理面)
}

// PreviewApply 对观察 obs 预览意图批。输入必须已过形状校验(本函数对
// 形状失败 typed CodeIntentInvalid 并带 index——形状单点在 validateIntent,
// 这里不复制判定)。空批是形状错误(没有"什么都不做"的意图批)。
func PreviewApply(obs Observation, intents []Intent) (ApplyPreview, error) {
	return previewApply(obs, intents, nil)
}

// previewApply 是 PreviewApply 的前缀知识版:configFace 是执行腿已确认
// 前缀落进 networkd 配置面的地址(内核名 → CIDR 集;nil = 无前缀知识,
// 操作员预览形态)。步进预检(verifyPremises)带着执行腿知识重跑剩余批
// ——观察面证明不了的配置面事实(本执行自己写下的 drop-in)在 reload
// 清外来地址的世界里(naslo-iikt)必须如实继承,否则组合批第二步的
// 存活推演会把第一步刚落地的配置面地址误当内核外来地址清掉。
func previewApply(obs Observation, intents []Intent, configFace map[string]map[string]bool) (ApplyPreview, error) {
	if len(intents) == 0 {
		return ApplyPreview{}, errs.E(CodeIntentInvalid, "network: intent batch is empty", "field", "intents")
	}
	for i := range intents {
		if err := validateIntent(intents[i]); err != nil {
			return ApplyPreview{}, errs.E(CodeIntentInvalid, err.Error(), "index", itoa(i))
		}
	}

	preview := ApplyPreview{Intents: make([]IntentVerdict, len(intents))}
	linkByName := linkIndex(obs.Links)
	baseByName := baseLinkIndex(obs.Links)

	// 投影:地址意图逐条落到链路的全局地址集(仅预检视野,零写入)。
	// 路由增的批内去重走 plannedRoutes(同批两条同路由:第二条
	// AlreadyPresent——执行腿按内核语义逐条落地,批内重复必然撞车,
	// 预检先拦)。同批"先删后加同一路由"按观察事实拒绝(本批词表没有
	// replace 语义;换网关这类流程拆批提交,dz8.2/VM 腿可扩词表)。
	// 链路级意图的批内世界(创建/删除/收编)走 linkBatchState。
	projected := map[string]map[string]bool{}
	for _, l := range obs.Links {
		set := map[string]bool{}
		for _, a := range l.Addrs {
			if a.Scope == "global" {
				set[a.CIDR] = true
			}
		}
		projected[l.Name] = set
	}
	plannedRoutes := map[string]bool{}
	batch := newLinkBatchState()

	for i, in := range intents {
		verdict := IntentVerdict{Index: i, Kind: in.Kind}
		reason, msg := judgeIntent(obs, linkByName, baseByName, projected, plannedRoutes, batch, in)
		if reason != "" {
			verdict.Status = VerdictRefused
			verdict.Reason = reason
			verdict.Message = msg
			preview.Blocked = true
			preview.Refusals++
		} else {
			verdict.Status = VerdictOK
		}
		preview.Intents[i] = verdict
	}

	// reload 批的管理连续性补偿(naslo-iikt;ftlq 真机三向钉定 2026-10-12):
	// 凡批会经 networkctl reload,托管链路的存活推演只保留配置面地址。
	compensateReloadProjection(obs, projected, configFace, intents)

	survives, paths := CheckAdminPathSurvival(obs, projected)
	// 存活簿对齐批内 master 事实:批内收编的成员按安全词表不再是管理
	// 端点,其存活路径在此剔除(观察 master 事实已由载体判定排除,批内
	// 事实在这里补齐;bond 母口的收编自事实簿分记后地址留在投影里,这
	// 一剔是它退出存活簿的唯一闸,不可省)。
	if len(paths) > 0 && len(batch.masters) > 0 {
		kept := paths[:0]
		for _, p := range paths {
			if i, ok := linkByName[p.Link]; ok && batch.masters[obs.Links[i].BaseName] != "" {
				continue
			}
			kept = append(kept, p)
		}
		paths = kept
		survives = len(paths) > 0
	}
	preview.Survives = survives
	preview.SurvivingPaths = paths
	if !survives {
		// 存活预检失败是整批拒绝:锁死管理面的组合没有"部分安全"形态。
		preview.Blocked = true
		preview.Refusals++
	}
	return preview, nil
}

// linkBatchState 是批内链路世界的投影状态:创建/删除/收编意图逐条落到
// 这里,后续意图的取证(存在性/收编冲突/母口类型)读批内事实,不重读
// 观察。
type linkBatchState struct {
	created        map[string]bool   // 批内已计划创建的设备名(BaseName)
	createdKind    map[string]string // 批内已计划创建的设备类型(创建意图即类型声明)
	createdMode    map[string]string // 批内已计划创建的 bond 模式(创建意图即声明;""=balance-rr 缺省词,与 canonical 化同域)
	removed        map[string]bool   // 批内已计划删除的设备名
	masters        map[string]string // 批内已计划的成员 → 主设备
	plannedPrimary map[string]string // 批内已计划的 bond → 主成员(primary 一词一动作,无 replace 语义)
	unmastered     map[string]bool   // 批内已计划脱离的成员(观察 master 事实对其失效)
	plannedFwAdds  map[string]bool   // 批内已计划铸造的防火墙规则 ID(一词一动作,无 replace 语义)
	plannedFwDels  map[string]bool   // 批内已计划删除的防火墙规则 ID
	plannedDHCPEn  map[string]bool   // 批内已计划 enable 的链路
	plannedDHCPDis map[string]bool   // 批内已计划 disable 的链路
	plannedMTU     map[string]int    // 批内已计划的 MTU 设定(链路 → 值;一词一动作,无 replace 语义)
}

func newLinkBatchState() *linkBatchState {
	return &linkBatchState{
		created:        map[string]bool{},
		createdKind:    map[string]string{},
		createdMode:    map[string]string{},
		removed:        map[string]bool{},
		masters:        map[string]string{},
		plannedPrimary: map[string]string{},
		unmastered:     map[string]bool{},
		plannedFwAdds:  map[string]bool{},
		plannedFwDels:  map[string]bool{},
		plannedDHCPEn:  map[string]bool{},
		plannedDHCPDis: map[string]bool{},
		plannedMTU:     map[string]int{},
	}
}

// masterKind 是主设备类型的证据单点:批内创建的设备类型在 createdKind
// (bond-create/vlan-create/bridge-create 的 kind 词就是声明);观察在册
// 的设备类型只有 -d 明细面可证(DevKind);两处都拿不到 = ""(类型不可
// 证)——调用方对 "" 不做任何依赖类型的判定。
func (b *linkBatchState) masterKind(obs Observation, name string) string {
	if k, ok := b.createdKind[name]; ok {
		return k
	}
	if l, ok := linkByBaseName(obs, name); ok {
		return l.DevKind
	}
	return ""
}

// bondMode 是目标 bond 的 bonding 模式证据单点:批内创建读创建声明
// (createdMode,缺省词与 canonical 化同域),观察在册读 -d 明细
// (Detail.BondMode,实采 fixture:bond 创建参数在明细行逐字回显);两处
// 都拿不到 = ""(模式不可证)——调用方对 "" 按 fail-closed 处理,不猜。
func (b *linkBatchState) bondMode(obs Observation, name string) string {
	if m, ok := b.createdMode[name]; ok {
		return m
	}
	if l, ok := linkByBaseName(obs, name); ok && l.Detail != nil {
		return l.Detail.BondMode
	}
	return ""
}

// exists 判定设备名在「观察 + 批内投影」世界里是否存在(批内删除先于
// 批内创建时,创建复活同一名字是合法批:先删后建同名设备)。
func (b *linkBatchState) exists(obs Observation, baseByName map[string]int, name string) bool {
	if b.removed[name] {
		return b.created[name]
	}
	_, ok := baseByName[name]
	return ok || b.created[name]
}

// judgeIntent 对单条意图取证,返回拒绝 token(""/无拒绝)与人读摘要。
// 取证直接读投影前的观察事实(已在否/链路在否);地址意图的增删同时
// 维护投影,供存活预检消费;路由增同时维护批内计划集;链路级意图维护
// 批内链路世界(创建/删除/收编/主成员)与存活投影(被删链路/被收编
// 成员的全局地址集清空——删链路连带内核回收其 VLAN 子接口,收编成员按
// 安全词表不再是管理端点)。
func judgeIntent(obs Observation, linkByName map[string]int, baseByName map[string]int, projected map[string]map[string]bool, plannedRoutes map[string]bool, batch *linkBatchState, in Intent) (reason, msg string) {
	switch in.Kind {
	case IntentKindAddrAdd:
		if _, ok := linkByName[in.Link]; !ok {
			return ReasonLinkUnknown, "link " + in.Link + " is not in the current observation"
		}
		if projected[in.Link][in.Addr] {
			return ReasonAlreadyPresent, "address " + in.Addr + " is already present on " + in.Link
		}
		projected[in.Link][in.Addr] = true
		return "", ""
	case IntentKindAddrRemove:
		if _, ok := linkByName[in.Link]; !ok {
			return ReasonLinkUnknown, "link " + in.Link + " is not in the current observation"
		}
		if !projected[in.Link][in.Addr] {
			return ReasonNotPresent, "address " + in.Addr + " is not present on " + in.Link
		}
		delete(projected[in.Link], in.Addr)
		return "", ""
	case IntentKindRouteAdd:
		if _, ok := linkByName[in.Dev]; !ok {
			return ReasonLinkUnknown, "egress dev " + in.Dev + " is not in the current observation"
		}
		key := in.Dst + "|" + in.Via + "|" + in.Dev
		if plannedRoutes[key] {
			return ReasonAlreadyPresent, "route " + routeLabel(in.Dst, in.Via, in.Dev) + " is already planned in this batch"
		}
		for _, r := range obs.Routes {
			if routeMatchesIntent(r, in.Dst, in.Via, in.Dev) {
				return ReasonAlreadyPresent, "route " + routeLabel(in.Dst, in.Via, in.Dev) + " already exists"
			}
		}
		plannedRoutes[key] = true
		return "", ""
	case IntentKindRouteRemove:
		for _, r := range obs.Routes {
			if routeMatchesIntent(r, in.Dst, in.Via, in.Dev) {
				return "", ""
			}
		}
		return ReasonNotPresent, "route " + routeLabel(in.Dst, in.Via, in.Dev) + " does not exist in the current observation"
	case IntentKindBondCreate, IntentKindVLANCreate, IntentKindBridgeCreate:
		// 设备类型只有 -d 明细面可证:明细面缺席时「设备不存在」不可证,
		// 拒绝在残缺证据上创建(纪律 5,不把未知读成缺席)。
		if !obs.HaveLinkDetail {
			return ReasonEvidenceIncomplete,
				"the link detail plane (ip -d link show) is absent from the current observation; device existence cannot be proven"
		}
		if batch.exists(obs, baseByName, in.Link) {
			return ReasonAlreadyPresent, "link " + in.Link + " already exists"
		}
		if in.Kind == IntentKindVLANCreate && !batch.exists(obs, baseByName, in.Parent) {
			return ReasonLinkUnknown, "vlan parent " + in.Parent + " is not in the current observation"
		}
		batch.created[in.Link] = true
		batch.createdKind[in.Link] = map[string]string{
			IntentKindBondCreate: "bond", IntentKindVLANCreate: "vlan", IntentKindBridgeCreate: "bridge",
		}[in.Kind]
		if in.Kind == IntentKindBondCreate {
			// 模式声明随创建入批内簿:缺省词与 canonical 化同域(apply.go
			// 的 canonicalIntent 把 "" 归一为内核缺省 balance-rr,实测净
			// bond 的 -d 回显 balance-rr)——bond-primary 的模式门读同一
			// 事实,预览与执行的证据同域。
			mode := in.Mode
			if mode == "" {
				mode = bondModeDefault
			}
			batch.createdMode[in.Link] = mode
		}
		return "", ""
	case IntentKindLinkRemove:
		if !batch.exists(obs, baseByName, in.Link) {
			return ReasonNotPresent, "link " + in.Link + " is not in the current observation"
		}
		batch.removed[in.Link] = true
		delete(batch.created, in.Link)
		delete(batch.createdKind, in.Link)
		delete(batch.createdMode, in.Link)
		delete(batch.masters, in.Link)
		delete(batch.plannedPrimary, in.Link)
		// 存活投影:被删链路与它的内核级联消亡集地址一并清空。级联是
		// 传递闭包(实测内核语义):删链路连带回收以其为母口的 VLAN 子
		// 接口,子接口的子接口随母口链式消亡(vlan 堆叠);'@' 后缀同形
		// 覆盖 veth 对端标注(删一端对端消亡)。只多清不少清——多清只会
		// 少算存活路径(保守方向),漏清会把注定消亡的地址算成存活路径,
		// 放行会锁死管理面的批。成员链路(master 指向被删 bond/bridge)
		// 在内核侧被释放且保留地址,但释放后的 admin 态无实机证据
		// (bond 收编要求成员先 down,释放后是否回到 down 未钉),存活
		// 判定按观察原样的 master 事实——保守方向(少算存活路径)。
		for name := range kernelCascadeKill(obs, in.Link) {
			if set, ok := projected[obsLinkName(obs, baseByName, name)]; ok {
				for k := range set {
					delete(set, k)
				}
			}
		}
		return "", ""
	case IntentKindLinkMaster:
		if !batch.exists(obs, baseByName, in.Link) {
			return ReasonLinkUnknown, "member " + in.Link + " is not in the current observation"
		}
		if !batch.exists(obs, baseByName, in.Parent) {
			return ReasonLinkUnknown, "master " + in.Parent + " is not in the current observation"
		}
		if cur := obsLinkMaster(obs, baseByName, in.Link); cur == in.Parent {
			return ReasonAlreadyPresent, in.Link + " is already a member of " + in.Parent
		} else if cur != "" || (batch.masters[in.Link] != "" && batch.masters[in.Link] != in.Parent) {
			return ReasonEnslavedElsewhere,
				in.Link + " is already a member of " + masterLabel(cur, batch.masters[in.Link]) + "; detach it first (link-unmaster)"
		}
		// bond 收编的 admin-down quirk(实机钉定,本机 6.x 内核全部
		// bonding 模式实测):成员必须 admin down,内核对 admin up 成员
		// 逐字拒绝「Device can not be enslaved while up」;收编成功时内核
		// 自动拉起成员(C 态实采 SLAVE,UP)——「up」是内核的收编效应,
		// 不是动作,不进词表;「down」没有对应意图词,由批外完成。这里
		// 在 spawn 之前拒绝确定性失败(纪律 6),bond-create 已落地的
		// 半应用形态不再可能。母口类型不可证时预检不开火(拒绝优化缺
		// 证据不开火,执行结算按内核裁决如实回答)。
		if batch.masterKind(obs, in.Parent) == "bond" && observedLinkUp(obs, baseByName, in.Link) {
			return ReasonMemberAdminUp,
				in.Link + " is administratively up; the kernel refuses enslaving an up member into a bond (bring it down first)"
		}
		batch.masters[in.Link] = in.Parent
		delete(batch.unmastered, in.Link) // 批内重收编:脱离事实被推翻
		// 事实簿与存活簿分记(收编精化,保守少算安全方向):
		//   事实簿(地址在否的取证)——收编进 bond 的成员保留其地址
		//   (netns G 态实采:eth0 在 bond0 之下仍带全局地址),投影不清,
		//   批内后续地址意图按内核事实裁决(地址仍在场,可被移除);
		//   存活簿——成员由批内 master 事实在存活判定里剔除(安全词表:
		//   成员不是管理端点),不靠清地址表达。
		//   bridge 母口与类型不可证的收编:内核是否迁移成员地址无实机
		//   证据,事实簿按保守方向仍清空(同批地址意图按缺席拒绝,拆批
		//   或先排地址意图)。
		if batch.masterKind(obs, in.Parent) != "bond" {
			if set, ok := projected[obsLinkName(obs, baseByName, in.Link)]; ok {
				for k := range set {
					delete(set, k)
				}
			}
		}
		return "", ""
	case IntentKindLinkUnmaster:
		if !batch.exists(obs, baseByName, in.Link) {
			return ReasonLinkUnknown, "member " + in.Link + " is not in the current observation"
		}
		if obsLinkMaster(obs, baseByName, in.Link) == "" && batch.masters[in.Link] == "" {
			return ReasonNotPresent, in.Link + " has no master to detach from"
		}
		delete(batch.masters, in.Link)
		batch.unmastered[in.Link] = true
		return "", ""
	case IntentKindBondPrimary:
		// primary 轴(一词一动作)的取证:目标 bond 与成员都必须在批内
		// 世界存在;成员必须是本 bond 的成员——观察 master 事实或批内
		// 收编计划指向本 bond,且批内未脱离(与 6993bf7 的收编编排衔接:
		// 批内先 link-master 再 bond-primary,倒序即拒)。实机钉定:内核
		// 对非成员静默接受设置且 -d 明细不回显 primary 键(写后读回不可
		// 证),这里在 spawn 之前拒绝不可结算的效应(纪律 5/6),不做
		// 内核宽容的赌注(nomaster 幂等同一姿势)。
		if !batch.exists(obs, baseByName, in.Link) {
			return ReasonLinkUnknown, "bond " + in.Link + " is not in the current observation"
		}
		// 模式轴(用户裁决 2026-10-07「收紧」):primary 仅
		// active-backup/balance-tlb/alb 有意义——域预检镜像模型层
		// ValidateBondSpec 的同一限制(bondPrimaryModes 同表单点);其余
		// 模式的 bond-primary 意图 typed 拒:内核静默接受设置但永不消费
		// (golden 6.15.0 实跑同形态,U4/p1-2),是写后读回也不可证效的
		// 死效应,spawn 之前拒绝(纪律 6)。模式证据:批内创建读创建声明
		// (createdMode,""=balance-rr 缺省词),观察在册读 -d 明细;证据
		// 缺口 fail-closed(bond-primary 在明细面门族,到得了这里明细通常
		// 仍在,防御性保留)。
		switch mode := batch.bondMode(obs, in.Link); {
		case mode == "":
			return ReasonEvidenceIncomplete,
				"the bonding mode of " + in.Link + " is not visible in the current observation; the primary axis cannot be judged on incomplete evidence"
		case !bondPrimaryModes[mode]:
			return ReasonPrimaryModeUnsupported,
				"primary is only meaningful for active-backup, balance-tlb and balance-alb; " + in.Link + " is " + mode
		}
		if !batch.exists(obs, baseByName, in.Parent) {
			return ReasonLinkUnknown, "primary member " + in.Parent + " is not in the current observation"
		}
		observed := obsLinkMaster(obs, baseByName, in.Parent)
		planned := batch.masters[in.Parent]
		switch {
		case batch.unmastered[in.Parent] && planned == "":
			// 批内已脱离:观察 master 事实对本成员失效,不读旧账。
			return ReasonPrimaryNotMember,
				in.Parent + " was detached in this batch; the primary fact is only provable for members of " + in.Link
		case observed == in.Link || planned == in.Link:
			// 成员资格成立(已收编或批内收编)。
		case observed != "" || planned != "":
			return ReasonEnslavedElsewhere,
				in.Parent + " is a member of " + masterLabel(observed, planned) + ", not " + in.Link
		default:
			return ReasonPrimaryNotMember,
				in.Parent + " is not a member of " + in.Link + "; enslave it first (link-master) — the primary fact is only provable for members"
		}
		// 重复轴:观察已证 primary 即拒(添加已存在的事实不是幂等写,
		// ReasonAlreadyPresent 词表同route/addr);批内已计划 primary 即拒
		// (本词表没有 replace 语义,同 bond 的 primary 变更拆批提交)。
		if l, ok := linkByBaseName(obs, in.Link); ok && l.Detail != nil && l.Detail.BondPrimary != "" {
			if l.Detail.BondPrimary == in.Parent {
				return ReasonAlreadyPresent, "primary of " + in.Link + " is already " + in.Parent
			}
		}
		if prev, ok := batch.plannedPrimary[in.Link]; ok {
			if prev == in.Parent {
				return ReasonAlreadyPresent, "primary of " + in.Link + " is already planned in this batch"
			}
			return ReasonAlreadyPresent,
				"primary of " + in.Link + " is already planned to " + prev + " in this batch; primary has no replace semantics, split the batch"
		}
		batch.plannedPrimary[in.Link] = in.Parent
		return "", ""
	case IntentKindFirewallRuleAdd, IntentKindFirewallRuleRemove:
		// 防火墙意图的取证面是规则集枚举台账:台账缺席(源未实现/失败)
		// 时「无规则」不可证,fail-closed 拒绝(纪律 5);无 nft 宿主上
		// 枚举面缺席,写腿在同一闸整体不可用(纪律 7 的能力缺席语义)。
		if obs.Firewall == nil {
			return ReasonEvidenceIncomplete,
				"the firewall ruleset ledger is absent from the current observation; refusing to act on incomplete evidence"
		}
		attributed := AttributedFirewallRules(*obs.Firewall)
		if in.Kind == IntentKindFirewallRuleAdd {
			// 重复轴:ID 已在任何归属下在场即拒(managed=事实已在;外部
			// 复合标识碰撞=凭证空间冲突);批内重复同理(一词一动作,无
			// replace 语义,同 ID 变更拆批提交)。
			for _, r := range attributed {
				if r.ID == in.Rule.ID {
					return ReasonAlreadyPresent,
						"firewall rule " + in.Rule.ID + " is already in the ledger (" + r.Origin + ")"
				}
			}
			if batch.plannedFwAdds[in.Rule.ID] {
				return ReasonAlreadyPresent,
					"firewall rule " + in.Rule.ID + " is already planned in this batch"
			}
			batch.plannedFwAdds[in.Rule.ID] = true
			return "", ""
		}
		// fw-rule-del:外部规则保留闸(票面红线)——策略单点在
		// PlanFirewallChange(执行腿准入闸,决策零 IO):ID 未知或归属不
		// 能证明为 managed,一律拒绝(ReasonExternalRuleUnsafe)。
		if err := PlanFirewallChange(attributed, []string{in.RuleID}); err != nil {
			reason := ReasonExternalRuleUnsafe
			var e *errs.Error
			if errors.As(err, &e) && e.Details["reason"] != "" {
				reason = e.Details["reason"]
			}
			return reason, err.Error()
		}
		if batch.plannedFwDels[in.RuleID] {
			return ReasonNotPresent, "firewall rule " + in.RuleID + " is already removed in this batch"
		}
		batch.plannedFwDels[in.RuleID] = true
		return "", ""
	case IntentKindDHCPEnable, IntentKindDHCPDisable:
		// 取证面三件:networkd 面(drop-in 寻址)、addr 面(链路在场与
		// 动态租约)。networkd 面缺席 = 源未实现(无 networkctl 宿主,
		// 纪律 7 的能力缺席)或读取失败——drop-in 寻址不可证,fail-closed
		// 拒绝(纪律 5)。
		if !obs.HaveNetworkd {
			return ReasonEvidenceIncomplete,
				"the networkd config plane is absent from the current observation; refusing to act on incomplete evidence"
		}
		if _, ok := linkByName[in.Link]; !ok {
			return ReasonLinkUnknown, "link " + in.Link + " is not in the current observation"
		}
		if _, managed := obs.NetworkdConfigs[in.Link]; !managed {
			return ReasonEvidenceIncomplete,
				"link " + in.Link + " has no networkd configuration file (unmanaged link); there is no drop-in anchor for DHCP"
		}
		dynamic := linkHasDynamicAddr(obs, in.Link)
		if in.Kind == IntentKindDHCPEnable {
			// 重复轴:动态租约已在场即拒(铸造幂等基础设施不是目的,
			// 「启用」的产品事实是租约;已在场的批是冗余写)。
			if dynamic {
				return ReasonAlreadyPresent, "link " + in.Link + " already has a dynamic lease"
			}
			if batch.plannedDHCPEn[in.Link] {
				return ReasonAlreadyPresent, "link " + in.Link + " is already planned for dhcp-enable in this batch"
			}
			batch.plannedDHCPEn[in.Link] = true
			return "", ""
		}
		// disable:无动态租约 = 无可停事实,不装成功。
		if !dynamic {
			return ReasonNotPresent, "link " + in.Link + " has no dynamic lease to disable"
		}
		if batch.plannedDHCPDis[in.Link] {
			return ReasonNotPresent, "link " + in.Link + " is already removed in this batch"
		}
		batch.plannedDHCPDis[in.Link] = true
		return "", ""
	case IntentKindMTUSet:
		// 取证面 = addr 面(链路在场与当前 MTU;fail-closed 证据,面缺席
		// 整次观察已失败,到得了这里即完整)。寻址按内核设备名(BaseName,
		// 链路级意图同族)。UP/DOWN 无前置臂:admin DOWN 设备照常受理
		// MTU 设定(netns 实机钉定,exit 0 读回坐实);设备类型专属的
		// minmtu/maxmtu 越界是内核侧观察到的失败终态,执行后重观察按
		// 「未生效」如实结算,预检不复制内核的设备属性门。
		l, ok := linkByBaseName(obs, in.Link)
		if !ok {
			return ReasonLinkUnknown, "link " + in.Link + " is not in the current observation"
		}
		if l.MTU == in.MTU {
			return ReasonAlreadyPresent, "mtu of " + in.Link + " is already " + itoa(in.MTU)
		}
		if prev, ok := batch.plannedMTU[in.Link]; ok {
			if prev == in.MTU {
				return ReasonAlreadyPresent, "mtu of " + in.Link + " is already planned in this batch"
			}
			return ReasonAlreadyPresent,
				"mtu of " + in.Link + " is already planned to " + itoa(prev) + " in this batch; mtu-set has no replace semantics, split the batch"
		}
		batch.plannedMTU[in.Link] = in.MTU
		return "", ""
	}
	return ReasonLinkUnknown, "unreachable intent kind" // 词表已在 validateIntent 收口,防御性
}

// obsLinkMaster 取观察里某设备名(内核名)当前的 master 事实。
func obsLinkMaster(obs Observation, baseByName map[string]int, name string) string {
	if i, ok := baseByName[name]; ok {
		return obs.Links[i].Master
	}
	return ""
}

// kernelCascadeKill 计算删除 root 时内核级联消亡的设备名集合(传递闭
// 包):观察名的 '@' 后缀是 iproute2 的母口/对端标注(实机钉定形态
// ——vlan 的 "child@parent"、veth 的 "end@peer"),标注指向正在消亡设备
// 的链路随之消亡(vlan 堆叠链式回收、veth 对端同亡)。集合只增不减:
// 多清只少算存活路径(保守方向);'@' 后缀的 veth 对端在跨 netns 时的
// "@ifN" 数字形态与名为 "ifN" 的设备词形碰撞,方向仍是多清,无害。
func kernelCascadeKill(obs Observation, root string) map[string]bool {
	killed := map[string]bool{root: true}
	for changed := true; changed; {
		changed = false
		for _, l := range obs.Links {
			if killed[l.BaseName] {
				continue
			}
			if _, parent, found := strings.Cut(l.Name, "@"); found && killed[parent] {
				killed[l.BaseName] = true
				changed = true
			}
		}
	}
	return killed
}

// compensateReloadProjection 是 reload 批的管理连续性补偿(naslo-iikt;
// ftlq 真机三向钉定 2026-10-12):netplan 布局上任何配置变更的
// networkctl reload 都清掉链路上的内核级外来地址(DHCP 保持 yes 时也
// 一样),DHCP=no 的 reload 移除一切地址——btz6 配对批被预检放行后在
// 真机零地址失联,正是本投影此前把注定被清的内核地址算成存活路径的账。
//
// 补偿规则:凡批内含 reload 触发词(dhcp 词,或落配置面的 static-address
// 词),networkd 托管链路(台账在册)的投影地址集重算为——
//   - 动态租约:networkd 自有的配置面事实,批内该链路无 disable 时存活
//     (disable 落地即被移除,ftlq R2);
//   - 本批落配置面的 static-address(Address= drop-in)与执行腿已确认
//     前缀落配置面的地址(configFace 继承);
//   - 其余(观察证明不了归属的内核级静态)一律清除——多清只少算存活
//     路径(保守方向,与 kernelCascadeKill 同向),漏清会放行必然断联批。
//
// 未托管链路不受 reload 影响(networkd 无配置可重放,t55k 实采 lo 未
// 管理态同源),投影原样。
func compensateReloadProjection(obs Observation, projected map[string]map[string]bool, configFace map[string]map[string]bool, intents []Intent) {
	reload := false
	dhcpByLink := map[string]string{}
	configAdds := map[string][]string{} // 内核链路名 → 本批落配置面的地址
	for _, in := range intents {
		if dhcpKinds[in.Kind] {
			reload = true
			dhcpByLink[in.Link] = in.Kind
		}
		if addrLandsInConfigFace(obs, in) {
			reload = true
			configAdds[in.Link] = append(configAdds[in.Link], in.Addr)
		}
	}
	if !reload {
		return
	}
	for _, l := range obs.Links {
		if _, managed := obs.NetworkdConfigs[l.BaseName]; !managed {
			continue
		}
		if _, ok := projected[l.Name]; !ok {
			continue
		}
		next := map[string]bool{}
		if dhcpByLink[l.BaseName] != IntentKindDHCPDisable {
			for _, a := range l.Addrs {
				if a.Scope == "global" && a.Dynamic {
					next[a.CIDR] = true
				}
			}
		}
		for _, addr := range configAdds[l.BaseName] {
			next[addr] = true
		}
		for addr := range configFace[l.BaseName] {
			next[addr] = true
		}
		projected[l.Name] = next
	}
}

// observedLinkUp 报告观察里某设备名(内核名)是否 admin up(标志集含
// UP)。链路不在观察里(批内创建)按 false:新建设备内核缺省 DOWN
// (A 态实采 dummy8/bond1 形态),quirk 预检不开火。
func observedLinkUp(obs Observation, baseByName map[string]int, name string) bool {
	i, ok := baseByName[name]
	if !ok {
		return false
	}
	for _, f := range obs.Links[i].Flags {
		if f == "UP" {
			return true
		}
	}
	return false
}

// obsLinkName 取观察里某设备名(内核名)对应的观测原文(投影键)。
func obsLinkName(obs Observation, baseByName map[string]int, name string) string {
	if i, ok := baseByName[name]; ok {
		return obs.Links[i].Name
	}
	return name
}

// masterLabel 是人读摘要的 master 拼写(批内计划优先于观察)。
func masterLabel(observed, planned string) string {
	if planned != "" {
		return planned
	}
	return observed
}

// baseLinkIndex 是内核设备名(BaseName)→ 下标的观察索引。
func baseLinkIndex(links []Link) map[string]int {
	m := make(map[string]int, len(links))
	for i, l := range links {
		m[l.BaseName] = i
	}
	return m
}

// routeMatchesIntent 判定观察路由是否与意图同一路由:目的必须相等;
// 意图给定的网关/出口必须相等(意图未给的轴不参与匹配——按操作员
// 声明的范围取证据,不猜补)。
func routeMatchesIntent(r Route, dst, via, dev string) bool {
	if r.Default != (dst == routeDstDefault) {
		return false
	}
	if !r.Default && r.Dst != dst {
		return false
	}
	if via != "" && r.Via != via {
		return false
	}
	if dev != "" && r.Dev != dev {
		return false
	}
	return true
}

// routeLabel 是人读摘要的路由拼写。
func routeLabel(dst, via, dev string) string {
	parts := []string{dst}
	if via != "" {
		parts = append(parts, "via "+via)
	}
	if dev != "" {
		parts = append(parts, "dev "+dev)
	}
	return strings.Join(parts, " ")
}

// linkIndex 是链路名 → 下标的观察索引。
func linkIndex(links []Link) map[string]int {
	m := make(map[string]int, len(links))
	for i, l := range links {
		m[l.Name] = i
	}
	return m
}

// Applier 是配置意图的执行端口(域声明、装配注入;VM 腿实现)。实现
// 契约:执行后必须重观察读回实际状态核实(纪律 1:reload ACK/exit 0
// 都不是证据),结果三态如实回答(结果不明 = UNCERTAIN,不盲重试);
// 实现只执行受约束的动作,业务授权在本域(architecture.md §12)。
type Applier interface {
	Apply(ctx context.Context, plan ApplyPlan) (ApplyReceipt, error)
}

// ApplyPlan 是交给执行端口的一次变更计划:意图批 + 决策锚(操作员
// 预览确认过的那一份 digest)。
type ApplyPlan struct {
	Intents    []Intent
	PlanDigest string
	CreatedAt  time.Time
}

// ApplyReceipt 是执行端口回答的一次成功应用的事实。
type ApplyReceipt struct {
	PlanDigest string
	AppliedAt  time.Time
}

// ApplyChange 是意图批的应用入口:确认门 → 预检 → 执行端口。任何
// 预检拒绝零执行(整批 fail-closed);Applier 缺席是 typed
// NOT_IMPLEMENTED(VM 腿未落地,形状先行)。
func ApplyChange(ctx context.Context, applier Applier, obs Observation, intents []Intent, confirm bool) (ApplyReceipt, ApplyPreview, error) {
	if !confirm {
		return ApplyReceipt{}, ApplyPreview{}, errs.E(errs.CodePreconditionRequired,
			"network: applying network changes requires explicit confirmation",
			"action", "network-apply", "confirm", "required")
	}
	preview, err := PreviewApply(obs, intents)
	if err != nil {
		return ApplyReceipt{}, ApplyPreview{}, err
	}
	if preview.Blocked {
		reason := ReasonAdminPathLost
		msg := "projected change leaves no management path alive"
		if preview.Survives {
			for _, v := range preview.Intents {
				if v.Status == VerdictRefused {
					reason = v.Reason
					msg = v.Message
					break
				}
			}
		}
		return ApplyReceipt{}, preview, errs.E(CodeApplyBlocked,
			"network: change batch refused by the safety precheck: "+msg,
			"reason", reason)
	}
	if applier == nil {
		return ApplyReceipt{}, preview, errs.E(errs.CodeNotImplemented,
			"network: apply leg is not available in this build (pending the VM ticket)",
			"reason", ReasonApplyLegPending)
	}
	plan := ApplyPlan{
		Intents:    intents,
		PlanDigest: PlanDigest(intents),
		CreatedAt:  time.Now(),
	}
	receipt, err := applier.Apply(ctx, plan)
	if err != nil {
		return ApplyReceipt{}, preview, err
	}
	return receipt, preview, nil
}

// itoa 是下标 detail 的小整数拼写。
func itoa(n int) string {
	return strconv.Itoa(n)
}
