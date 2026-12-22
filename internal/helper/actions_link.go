package helper

// network.link.add / network.link.del / network.link.master /
// network.link.nomaster / network.link.primary / network.link.mtu 动作族
// （naslo-dz8.1 续作腿 + primary 执行轴 + dz8.4 MTU 轴）：Bond/VLAN/
// Bridge 设备的创建/删除、成员收编/脱离、bond 主成员设定与链路 MTU
// 设定，经 nas-helper 受控动作族执行 iproute2 命令。与 actions_network.go
// 的 addr/route 四动作同构形态（同包、同一
// ip 二进制、同一超时预算、同一「无 pre-spawn 物理门、无 probe 读回腿」
// 的两处刻意差异——结算通道是领域侧既有观察面 `ip addr/-d link show`
// 解析，exit 0 不承诺生效）。
//
// argv 红线（与 addr/route 族逐字同一条）：argv 只由词形校验过的 payload
// 字段渲染（本文件的六个导出渲染函数是唯一拼写来源，领域侧回退脚本消费
// 同一组函数）。永不渲染任何强制/替换旗标（--force、replace、flush 不在
// 词表）；ip link add 对已存在的名字是内核确定的失败（实测 "RTNETLINK
// answers: File exists" exit 2），没有覆盖后门。
//
// 实机钉死的事实（unshare -rn netns，iproute2 7.2.0，2026-10-07；原则 9）：
//
//   - `ip link add name <n> type bond mode <m> miimon <n2>` 一次成形，
//     mode/miimon 在 `ip -d link show` 的 bond 明细行回显。
//   - VLAN 的母口参数 `link <parent>` 必须在 `type vlan` 之前——
//     `type vlan id 5 link <parent>` 是 iproute2 词法错误（实测
//     `vlan: unknown command "link"?`）。渲染函数钉住
//     link → type → id 的词序。
//   - `ip link add <br> type bridge stp_state <0|1>` 接受 STP 开关；
//     内核缺省 stp_state 0（off），故 STP=off 不渲染（route metric 0
//     同一原则：内核缺省不进 argv）。
//   - `ip link set <dev> master <m>` / `nomaster` 是成员收编/脱离的
//     唯一词形；对未收编设备 nomaster 是内核幂等成功（exit 0）——领域
//     预检按观察拒绝「未收编而脱离」，helper 不复制该语义（kernel 的
//     宽容不是领域结算的证据）。
//   - `ip link set dev <bond> type bond primary <member>` 是 bond 主成员
//     的唯一词形（naslo-dz8.1 primary 执行轴；配方由 tests/vm
//     network-vertical.sh U4/p1-2 钉定）。实机钉定的事实（unshare -rn
//     netns，iproute2 7.2.0，2026-10-07；原则 9）：
//       · 内核对「primary 指向未收编设备」静默接受（exit 0）且 `-d`
//         明细不回显 primary 键——「写后读回」只对已收编成员可证，
//         结算锚 = 收编后 `ip -d link show` 的 `primary <dev>` 键
//         （ParseDetailLink 已解析该键）；成员资格预检归领域侧
//         （ReasonPrimaryNotMember，spawn 之前拒），helper 不复制该
//         语义（nomaster 幂等同一姿势：kernel 的宽容不是结算证据）。
//       · 对非 bond 设备是确定性拒绝：逐字 `RTNETLINK answers:
//         Operation not supported`，exit 2（观察到的失败终态）。
//       · 设备缺席：逐字 `Cannot find device "x"`，exit 1。
//   - `ip link set dev <x> mtu <n>` 是 MTU 设置的唯一词形（naslo-dz8.4；
//     netns 实机钉定，iproute2 7.2.0，2026-10-08；原则 9）：
//       · admin DOWN 的设备照常受理（dummy 创建即 DOWN，mtu 9000 设置
//         exit 0 且 `ip addr show` 头行回显 mtu 9000）——与 bond 收编的
//         admin-up quirk 不同，MTU 轴没有 UP/DOWN 前置语义，领域侧因此
//         无该预检臂。
//       · 上下限是设备类型属性（`ip -d link show` 的 minmtu/maxmtu 键），
//         不是全域常数：ether（veth 实测）min 68 / max 65535，越界逐字
//         `Error: mtu less than device minimum.` / `Error: mtu greater
//         than device maximum.` exit 2（iproute2 客户端门，观察到的失败
//         终态）；dummy 的 minmtu/maxmtu 报 0（=不设限），mtu 0/1/
//         2147483647 全部受理——「IPv4 最小 68」只是 ether 族的设备下限，
//         回环 65536 的存在同样否证 65535 全域上限。
//       · 词法上界（spawn 之前的纯事实）：mtu 解析上界是 INT_MAX——
//         2147483647 受理、2147483648/4294967295 逐字 `Error: argument
//         "…" is wrong: Invalid "mtu" value` exit 255。词形门按同一
//         上界（maxNetMTU）收紧，下限 1（0 仅 minmtu=0 设备受理且不是
//         可表达的操作员意图，vlan id 1..4094 对内核 0..4095 的收紧
//         同一先例）。
//       · 设备缺席：逐字 `Cannot find device "x"`，exit 1。

import (
	"strconv"
)

// 动作名（wire-stable）：五动作绑与 addr/route 族同一绝对路径 ip 二进制。
const (
	ActionLinkAdd      = "network.link.add"
	ActionLinkDel      = "network.link.del"
	ActionLinkMaster   = "network.link.master"
	ActionLinkNomaster = "network.link.nomaster"
	ActionLinkPrimary  = "network.link.primary"
	ActionLinkMTU      = "network.link.mtu"
)

// 本族拒绝的 reason token（Details["reason"]，封闭词表；与 addr/route
// 族同形，词形门全部在 spawn 之前判定的纯事实）。
const (
	// ReasonNetLinkKindInvalid:link add 的 kind 不在 {bond,vlan,bridge}
	// 封闭词表。
	ReasonNetLinkKindInvalid = "NETWORK_LINK_KIND_INVALID"
	// ReasonNetBondModeInvalid:bond mode 不在内核 bonding 模式词表。
	ReasonNetBondModeInvalid = "NETWORK_BOND_MODE_INVALID"
	// ReasonNetBondMiimonOutOfRange:miimon 越出内核 u32 上界或为负。
	ReasonNetBondMiimonOutOfRange = "NETWORK_BOND_MIIMON_OUT_OF_RANGE"
	// ReasonNetVlanParentRequired:vlan 创建没有母口（vlan 的结构性必填
	// 轴,镜像领域意图词表）。
	ReasonNetVlanParentRequired = "NETWORK_VLAN_PARENT_REQUIRED"
	// ReasonNetVlanIDRange:vlan id 越出 1..4094（0 与 4095 不是可创建的
	// 业务 VLAN;内核词法收 0-4095,本面按领域词表收紧）。
	ReasonNetVlanIDRange = "NETWORK_VLAN_ID_RANGE"
	// ReasonNetStpInvalid:bridge stp 不在 {""(缺省=off),on,off} 词表。
	ReasonNetStpInvalid = "NETWORK_BRIDGE_STP_INVALID"
	// ReasonNetLinkParamMismatch:kind 专属参数出现在别的 kind 上（bond
	// 参数给了 vlan 等）——词表错位,spawn 之前拒绝。
	ReasonNetLinkParamMismatch = "NETWORK_LINK_PARAM_MISMATCH"
	// ReasonNetMTUOutOfRange:mtu 越出 1..2147483647（下限 1 是领域词表
	// 对 minmtu=0 设备的收紧;上限 INT_MAX 是 iproute2 的 mtu 解析上界,
	// 越界必是 spawn 之前的确定性拒绝——实机钉定 exit 255）。设备类型
	// 专属的 minmtu/maxmtu（ether 68..65535 等）不归本门:那是内核侧的
	// 观察到的失败终态（exit 2）,结算归领域重观察,不在此复制。
	ReasonNetMTUOutOfRange = "NETWORK_MTU_OUT_OF_RANGE"
)

// bondModes 是内核 bonding 模式封闭词表（与领域 topology.go 的词表同一
// 数值,helper 不 import 领域,两侧钉测对齐——maxNetMetric 先例）。
var bondModes = map[string]bool{
	"balance-rr":    true,
	"active-backup": true,
	"balance-xor":   true,
	"broadcast":     true,
	"802.3ad":       true,
	"balance-tlb":   true,
	"balance-alb":   true,
}

// linkKinds 是本族可创建的设备类型封闭词表（dummy/物理网卡不进词表:
// dummy 不是业务设备,物理网卡的创建不归网络配置面）。
var linkKinds = map[string]bool{"bond": true, "vlan": true, "bridge": true}

// stpStates 是 Bridge STP 开关词表（""=内核缺省 off;topology.go 同表）。
var stpStates = map[string]bool{"": true, "on": true, "off": true}

// maxNetMiimon 是内核 bonding miimon 的 u32 上界。
const maxNetMiimon = 4294967295

// maxNetMTU 是 mtu 轴的词法上界（INT_MAX;实机钉定:2147483647 受理、
// 2147483648 是 iproute2 的 `Invalid "mtu" value` exit 255——超过它没有
// 可派发的效应,spawn 之前拒）。与领域意图词表同一数值,helper 不 import
// 领域,数值漂移由两侧钉测对齐（maxNetMetric 先例）。
const maxNetMTU = 2147483647

// LinkPayload 是 network.link.add 的 typed payload:一次创建一个
// bond/vlan/bridge 设备。kind 专属轴(Mode/Miimon/Parent/VlanID/STP)
// 只在对应 kind 上合法,错位在词形门拒绝。
type LinkPayload struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Mode   string `json:"mode,omitempty"`   // bond:balance-rr 等词表值;""=内核缺省 balance-rr
	Miimon int    `json:"miimon,omitempty"` // bond:>0 渲染,0=内核缺省不渲染
	Parent string `json:"parent,omitempty"` // vlan:母口(必填)
	VlanID int    `json:"vlanId,omitempty"` // vlan:1..4094(必填)
	STP    string `json:"stp,omitempty"`    // bridge:""=off(缺省不渲染),on/off
}

// LinkDelPayload 是 network.link.del 的 typed payload:按名删除一个设备。
type LinkDelPayload struct {
	Name string `json:"name"`
}

// LinkMasterPayload 是 network.link.master 的 typed payload:把 Dev 收编
// 进 Master(bond 或 bridge)之下。
type LinkMasterPayload struct {
	Dev    string `json:"dev"`
	Master string `json:"master"`
}

// LinkNomasterPayload 是 network.link.nomaster 的 typed payload:把 Dev
// 从其 master 之下脱离。
type LinkNomasterPayload struct {
	Dev string `json:"dev"`
}

// LinkPrimaryPayload 是 network.link.primary 的 typed payload:把 Bond
// 的主成员设为 Primary(active-backup/tlb/alb 的故障切换偏好轴)。成员
// 资格归领域预检(见文件头实机钉定事实),helper 只钉词形。
type LinkPrimaryPayload struct {
	Dev     string `json:"dev"`
	Primary string `json:"primary"`
}

// LinkMTUPayload 是 network.link.mtu 的 typed payload:把 Dev 的 MTU 设
// 为 MTU(一词一动作,无 replace 语义;同值/异值都是一次净设定,已在否
// 与批内去重归领域预检)。MTU 词界 1..maxNetMTU;设备类型专属的
// minmtu/maxmtu 越界是内核侧观察到的失败终态,领域重观察结算。
type LinkMTUPayload struct {
	Dev string `json:"dev"`
	MTU int    `json:"mtu"`
}

// LinkAddArgs 渲染 `ip link add` 参数(不含 argv[0]):link add name <n>
// + kind 专属轴。导出:领域侧回退脚本消费同一拼写来源。VLAN 的
// link <parent> 在 type 词之前(实机钉死的 iproute2 词法,见文件头)。
func LinkAddArgs(p LinkPayload) []string {
	args := []string{"link", "add", "name", p.Name}
	switch p.Kind {
	case "bond":
		args = append(args, "type", "bond")
		if p.Mode != "" {
			args = append(args, "mode", p.Mode)
		}
		if p.Miimon > 0 {
			args = append(args, "miimon", strconv.Itoa(p.Miimon))
		}
	case "vlan":
		args = append(args, "link", p.Parent, "type", "vlan", "id", strconv.Itoa(p.VlanID))
	case "bridge":
		args = append(args, "type", "bridge")
		if p.STP == "on" {
			args = append(args, "stp_state", "1")
		}
	}
	return args
}

// LinkDelArgs 渲染 `ip link del` 参数(不含 argv[0])。
func LinkDelArgs(name string) []string {
	return []string{"link", "del", name}
}

// LinkMasterArgs 渲染 `ip link set <dev> master <m>`(不含 argv[0])。
func LinkMasterArgs(dev, master string) []string {
	return []string{"link", "set", dev, "master", master}
}

// LinkNomasterArgs 渲染 `ip link set <dev> nomaster`(不含 argv[0])。
func LinkNomasterArgs(dev string) []string {
	return []string{"link", "set", dev, "nomaster"}
}

// LinkPrimaryArgs 渲染 `ip link set dev <bond> type bond primary <m>`
// (不含 argv[0];U4/p1-2 钉定的唯一词形——dev → type → primary 的词序
// 实机钉死)。导出:领域侧回退脚本消费同一拼写来源。
func LinkPrimaryArgs(bond, primary string) []string {
	return []string{"link", "set", "dev", bond, "type", "bond", "primary", primary}
}

// LinkMTUArgs 渲染 `ip link set dev <x> mtu <n>`(不含 argv[0];dz8.4
// netns 实机钉定的唯一词形——dev → mtu 词序,数值十进制)。导出:领域
// 侧回退脚本消费同一拼写来源。
func LinkMTUArgs(dev string, mtu int) []string {
	return []string{"link", "set", "dev", dev, "mtu", strconv.Itoa(mtu)}
}

// RegisterLinkFamily 登记链路设备六动作(与 RegisterNetworkFamily 同一
// NetworkTools:一个 ip 二进制服务两族)。工具启动期解析,缺文件/未点名
// → 整族不注册(typed unknown-action 拒绝,边界陈述保持诚实)。返回实际
// 注册的动作名(boot 日志素材)。
func (r *Registry) RegisterLinkFamily(tools NetworkTools) ([]string, error) {
	if tools.IPTool == "" {
		return nil, nil
	}
	ipBin, err := resolveTool(tools.IPTool)
	if err != nil {
		return nil, err
	}
	if ipBin == "" {
		return nil, nil
	}
	register(r, TypedSpec[LinkPayload]{
		Name:     ActionLinkAdd,
		Tool:     ipBin,
		Timeout:  networkFamilyTimeout,
		Validate: validateLinkAdd,
		Plan: func(p *LinkPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    ipBin,
				Args:    LinkAddArgs(*p),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[LinkDelPayload]{
		Name:    ActionLinkDel,
		Tool:    ipBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *LinkDelPayload) error {
			return validateNetIfName(p.Name)
		},
		Plan: func(p *LinkDelPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    ipBin,
				Args:    LinkDelArgs(p.Name),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[LinkMasterPayload]{
		Name:    ActionLinkMaster,
		Tool:    ipBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *LinkMasterPayload) error {
			if err := validateNetIfName(p.Dev); err != nil {
				return err
			}
			return validateNetIfName(p.Master)
		},
		Plan: func(p *LinkMasterPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    ipBin,
				Args:    LinkMasterArgs(p.Dev, p.Master),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[LinkNomasterPayload]{
		Name:    ActionLinkNomaster,
		Tool:    ipBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *LinkNomasterPayload) error {
			return validateNetIfName(p.Dev)
		},
		Plan: func(p *LinkNomasterPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    ipBin,
				Args:    LinkNomasterArgs(p.Dev),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[LinkPrimaryPayload]{
		Name:    ActionLinkPrimary,
		Tool:    ipBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *LinkPrimaryPayload) error {
			if err := validateNetIfName(p.Dev); err != nil {
				return err
			}
			return validateNetIfName(p.Primary)
		},
		Plan: func(p *LinkPrimaryPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    ipBin,
				Args:    LinkPrimaryArgs(p.Dev, p.Primary),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[LinkMTUPayload]{
		Name:    ActionLinkMTU,
		Tool:    ipBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *LinkMTUPayload) error {
			if err := validateNetIfName(p.Dev); err != nil {
				return err
			}
			if p.MTU < 1 || p.MTU > maxNetMTU {
				return gateRefuse(ReasonNetMTUOutOfRange,
					"mtu %d is outside 1..%d (INT_MAX, the iproute2 parse ceiling)", p.MTU, maxNetMTU)
			}
			return nil
		},
		Plan: func(p *LinkMTUPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    ipBin,
				Args:    LinkMTUArgs(p.Dev, p.MTU),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	return []string{ActionLinkAdd, ActionLinkDel, ActionLinkMaster, ActionLinkNomaster, ActionLinkPrimary, ActionLinkMTU}, nil
}

// validateLinkAdd 是 link add 的词形门:名字/kind 词表 → kind 专属轴的
// 归属与词形错位即拒(参数只在它的 kind 上合法)。
func validateLinkAdd(p *LinkPayload) error {
	if err := validateNetIfName(p.Name); err != nil {
		return err
	}
	if !linkKinds[p.Kind] {
		return gateRefuse(ReasonNetLinkKindInvalid,
			"link kind %q is outside the closed vocabulary (bond, vlan, bridge)", p.Kind)
	}
	if p.Mode != "" && p.Kind != "bond" || p.Miimon != 0 && p.Kind != "bond" {
		return gateRefuse(ReasonNetLinkParamMismatch,
			"bond-only axis (mode/miimon) given for kind %q", p.Kind)
	}
	if p.Parent != "" && p.Kind != "vlan" || p.VlanID != 0 && p.Kind != "vlan" {
		return gateRefuse(ReasonNetLinkParamMismatch,
			"vlan-only axis (parent/vlanId) given for kind %q", p.Kind)
	}
	if p.STP != "" && p.Kind != "bridge" {
		return gateRefuse(ReasonNetLinkParamMismatch,
			"bridge-only axis (stp) given for kind %q", p.Kind)
	}
	switch p.Kind {
	case "bond":
		if p.Mode != "" && !bondModes[p.Mode] {
			return gateRefuse(ReasonNetBondModeInvalid,
				"bond mode %q is outside the kernel bonding vocabulary", p.Mode)
		}
		if p.Miimon < 0 || p.Miimon > maxNetMiimon {
			return gateRefuse(ReasonNetBondMiimonOutOfRange,
				"miimon %d is outside 0..%d (kernel u32)", p.Miimon, maxNetMiimon)
		}
	case "vlan":
		if p.Parent == "" {
			return gateRefuse(ReasonNetVlanParentRequired,
				"vlan creation requires a parent link (the structural uplink axis)")
		}
		if err := validateNetIfName(p.Parent); err != nil {
			return err
		}
		if p.VlanID < 1 || p.VlanID > 4094 {
			return gateRefuse(ReasonNetVlanIDRange,
				"vlan id %d is outside 1..4094", p.VlanID)
		}
	case "bridge":
		if !stpStates[p.STP] {
			return gateRefuse(ReasonNetStpInvalid,
				"bridge stp %q must be empty (kernel default off), on or off", p.STP)
		}
	}
	return nil
}
