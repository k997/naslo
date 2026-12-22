package network

// 链路明细观察面:`ip -d link show` 的解析(naslo-dz8.1 续作腿,Bond/
// VLAN/Bridge 观察扩展)。
//
// 解析纪律与 observe.go 同一条(原则 9「后端行为差异实机钉死」):解析
// 是纯函数,逐字节钉在真实样本上(testdata/netns-link-detail.txt,
// unshare -rn netns 内 iproute2-7.2.0 逐字节采集,2026-10-07;采集序列:
// lo up → bond0(mode active-backup miimon 100)→ eth0(dummy)入 bond0
// → br0(bridge,stp 缺省)→ bond0.100(link bond0 type vlan id 100)入
// br0 → veth0↔veth1 → dummy9)。样本里没有的结构不想象:消费的键
// (bond 的 mode/miimon/primary、vlan 的 protocol/id、bridge 的
// stp_state)解析失败是 typed 协议偏差;`*_slave` 行(bond_slave/
// bridge_slave,成员身份明细)与本面其余键按观察噪声跳过——成员身份
// 的权威事实在链路头的 master 令牌(addr 面已钉)。
//
// 实机钉定的形状事实(原则 9,每条都有样本行背书):
//   - 明细行是缩进行,首词即设备类型词:dummy/veth/bond/vlan/bridge;
//     设备类型行在成员明细行(`*_slave`)之前(vlan-in-bridge 与
//     dummy-in-bond 两个样本一致)。
//   - bond 行是单行长键值表,mode/miimon 逐字回显创建参数;primary 键
//     只在 primary 成员已收编后出现(未收编时内核接受 primary 设置但
//     不回显——实测 quirk,写后读回在创建时点不可证)。
//   - vlan 行:`vlan protocol 802.1Q id 100 <REORDER_HDR> …`;母口事实
//     在链路名 '@' 后缀(如 bond0.100@bond0)。
//   - bridge 行:stp_state 是数值 0/1(不是 on/off——领域词表与观测词
//     表在此不同域,解析按数值钉,判定在领域侧映射)。
//   - 设备类型的 `link/<kind>`(link/ether 等)是链路层词,不是设备
//     类型词——两词表正交,Link.LinkKind 与 Link.DevKind 各自保留。
//
// 明细面是可选证据面(Source 端口的 LinkDetailSource 可选接口):源未
// 实现/失败时观察缺该面,由 Observation.HaveLinkDetail 如实区分;链路
// 创建类意图的预检与结算显式检查该位(fail-closed,不把「没看清设备
// 类型」读成「设备不存在」)。

import (
	"context"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// LinkDetailSource 是链路明细证据源的可选接口(Source 的能力扩展,不
// 破坏既有实现):返回 `ip -d link show` 全文。生产实现 HostSource
// (commands.go);测试注入 fixture 字符串。
type LinkDetailSource interface {
	IPDetailLink(ctx context.Context) (string, error)
}

// ParseDetailLink 解析 `ip -d link show` 全文为链路清单(带设备类型明
// 细)。链路头形态与 `ip addr show` 同一条正则(实测 -d 头行多出
// `mode DEFAULT` 展示键,头扫描按噪声跳过);缩进的明细行按首词分派。
// 消费键解析失败 = typed 协议偏差(CodeObservationMalformed,Terminal
// ——重试永不自愈);不消费键按观察噪声跳过。
func ParseDetailLink(raw string) ([]Link, error) {
	var links []Link
	var cur *Link
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		indented := line[0] == ' ' || line[0] == '\t'
		if !indented {
			m := linkHeaderRe.FindStringSubmatch(line)
			if m == nil {
				return nil, errs.E(CodeObservationMalformed,
					"network: ip -d link show link header does not match the pinned format",
					"line", truncateForDetail(line))
			}
			idx, err := strconv.Atoi(m[1])
			if err != nil {
				return nil, errs.E(CodeObservationMalformed,
					"network: ip -d link show link index is not a number",
					"line", truncateForDetail(line))
			}
			name := m[2]
			links = append(links, Link{Index: idx, Name: name, BaseName: baseIfName(name), Flags: splitFlags(m[3])})
			cur = &links[len(links)-1]
			if err := scanLinkAttrs(cur, m[4]); err != nil {
				return nil, err
			}
			continue
		}
		if cur == nil {
			return nil, errs.E(CodeObservationMalformed,
				"network: ip -d link show body line before any link header",
				"line", truncateForDetail(line))
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch {
		case strings.HasPrefix(fields[0], "link/"):
			// 链路层行(-d 带 promiscuity/minmtu 等附加键,全按噪声)。
			cur.LinkKind = strings.TrimPrefix(fields[0], "link/")
			if cur.LinkKind == "ether" && len(fields) > 1 {
				cur.MAC = fields[1]
			}
		case strings.HasSuffix(fields[0], "_slave"):
			// 成员身份明细(bond_slave/bridge_slave):权威事实在链路头
			// master 令牌,本行按噪声跳过。
		default:
			if err := scanLinkDetail(cur, fields); err != nil {
				return nil, err
			}
		}
	}
	return links, nil
}

// scanLinkDetail 消费一行设备类型明细:首词即设备类型词(实机钉定,
// 见文件头);首条明细行落 DevKind,后续明细行只在与已落类型同词时
// 消费键(防御:两行同类型明细的样本外形态不产生幽灵键)。
func scanLinkDetail(l *Link, fields []string) error {
	kind := fields[0]
	if l.DevKind == "" {
		l.DevKind = kind
	} else if l.DevKind != kind {
		return nil // 首词漂移的样本外明细行:噪声,不猜
	}
	if l.Detail == nil {
		l.Detail = &LinkDetail{}
	}
	d := l.Detail
	switch kind {
	case "bond":
		for i := 1; i < len(fields); i++ {
			switch fields[i] {
			case "mode":
				if i+1 >= len(fields) {
					return malformedLine("bond mode without value", strings.Join(fields, " "))
				}
				d.BondMode = fields[i+1]
				i++
			case "miimon":
				if i+1 >= len(fields) {
					return malformedLine("bond miimon without value", strings.Join(fields, " "))
				}
				n, err := strconv.Atoi(fields[i+1])
				if err != nil {
					return malformedLine("bond miimon is not a number", strings.Join(fields, " "))
				}
				d.BondMiimon = n
				i++
			case "primary":
				if i+1 >= len(fields) {
					return malformedLine("bond primary without value", strings.Join(fields, " "))
				}
				d.BondPrimary = fields[i+1]
				i++
			default:
				// active_slave/updelay/arp_validate 等展示键:噪声。
			}
		}
	case "vlan":
		for i := 1; i < len(fields); i++ {
			switch fields[i] {
			case "protocol":
				if i+1 >= len(fields) {
					return malformedLine("vlan protocol without value", strings.Join(fields, " "))
				}
				d.VLANProto = fields[i+1]
				i++
			case "id":
				if i+1 >= len(fields) {
					return malformedLine("vlan id without value", strings.Join(fields, " "))
				}
				n, err := strconv.Atoi(fields[i+1])
				if err != nil {
					return malformedLine("vlan id is not a number", strings.Join(fields, " "))
				}
				d.VLANID = n
				i++
			default:
				// <REORDER_HDR> 等旗标:噪声。
			}
		}
	case "bridge":
		for i := 1; i < len(fields); i++ {
			if fields[i] == "stp_state" {
				if i+1 >= len(fields) {
					return malformedLine("bridge stp_state without value", strings.Join(fields, " "))
				}
				n, err := strconv.Atoi(fields[i+1])
				if err != nil {
					return malformedLine("bridge stp_state is not a number", strings.Join(fields, " "))
				}
				d.BridgeSTP = n == 1
				i++
			}
		}
	default:
		// dummy/veth 与样本外类型词:类型词本身即全部事实。
	}
	return nil
}
