package helper

// network.fw.ruleset.show / init / add / del 动作族（naslo-dz8.1）：NAS
// 专属 nftables 表（inet/naslo）的只读规则集枚举与幂等 bootstrap、规则
// 铸造/删除。票面红线（architecture.md §10「保留其他规则；无法
// 安全局部修改时拒绝」）在本族的落点：本族只触碰 inet/naslo 一张表——
// 外部表与本族动作零交集；规则的 managed 凭证由铸造时的 comment 词形
// `naslo:<id>` 携带（观察面 AttributedFirewallRules 据此归属），删除按
// handle 寻址，handle 由领域侧从观察台账解析（外部规则永不进入删除路径，
// 拒绝在领域预检，本族不复制归属语义）。
//
// argv 红线（与 addr/route/link 族逐字同一条）：argv 只由词形校验过的
// payload 字段渲染（本文件导出渲染函数是唯一拼写来源，领域侧回退产物
// 消费同一组函数）；规则 ID 是 comment 串的注入面，词形门收紧为
// [a-z0-9-]（无引号/空白/冒号），先于一切渲染。
//
// 实机钉死的事实（unshare -rn netns，本地 nftables，2026-10-07；原则 9）：
//
//   - nft CLI 的 comment 值必须带引号字符作为单个 argv token
//     （`comment` + `"naslo:<id>"`）；裸词报 "syntax error, unexpected
//     colon"（exec 直发无 shell，引号字符由渲染函数放进 token）。
//   - 链初始化的细粒度 argv token 形态（`{` `type` `filter` … `10;`
//     `accept;` `}`）与引号整段形态等价，实采 -d 回显同词形。
//   - 规则删除只认 handle：`delete rule … <spec>` 报 "syntax error,
//     unexpected tcp / expected any of: handle"——句柄不存在于变更前
//     观察时，删除不可预渲染（回退车对 fw-add 批按 typed 拒绝，见领域
//     RenderRollbackScript）。
//   - 无端口 tcp/udp 的规则词形是 `meta l4proto tcp`（裸 `tcp` 非法）；
//     v6 源是 `ip6 saddr`（inet 表内 v4/v6 前缀词分立）；区间端口
//     `dport 5005-5006` 原样。
//   - naslo 表的 base chain 形状：input/output，priority `filter + 10`
//     （晚于外部 filter 链的惯用优先级，观测词形实采在案），policy
//     accept（不放全 drop——NAS 规则是定向放行/阻断，默认语义不归本域）。

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// 动作名（wire-stable）：本族只绑独立 nft 二进制（NftTool）。
const (
	ActionFwRulesetShow = "network.fw.ruleset.show"
	ActionFwInit        = "network.fw.init"
	ActionFwAdd         = "network.fw.add"
	ActionFwDel         = "network.fw.del"
)

// FwRulesetPayload 是 ruleset 只读枚举的空 typed payload；该动作不接收
// 任何调用方参数，避免特权观察面成为任意 nft 查询入口。
type FwRulesetPayload struct{}

// FwRulesetResult 携带 `nft -a list ruleset` 的完整原文，后续文法解析由
// network 域完成。
type FwRulesetResult struct {
	Output string `json:"output"`
}

// FwRulesetArgs 是唯一的观察 argv 形状（不含 argv[0]）。
func FwRulesetArgs() []string { return []string{"-a", "list", "ruleset"} }

// ParseFwRulesetRead 拒绝 runner 有界 stdout 尾巴标记；被截断的规则集不
// 是完整证据，不能交给调用方误当成完整枚举。
func ParseFwRulesetRead(stdout string) (any, error) {
	if strings.HasPrefix(stdout, StdoutTruncatedMark) {
		return nil, fmt.Errorf("nft ruleset exceeded the helper stdout capture budget")
	}
	return FwRulesetResult{Output: stdout}, nil
}

// ActionNetworkctlReload 是 networkctl reload 动作（wire-stable）：DHCP
// drop-in 落盘后的配置重载（naslo-dz8.1 批 3 产品腿；领域侧 DHCP 编排
// 的第二段呼叫，效应动作——reload 改变网络状态，非 cancel-safe）。
const ActionNetworkctlReload = "network.networkctl.reload"

// NetworkctlReloadPayload 是 network.networkctl.reload 的 typed payload:
// 无轴（reload 是全局动作；目标链路的事实由领域预检与结算负责）。
type NetworkctlReloadPayload struct{}

// 本族拒绝的 reason token（Details["reason"]，封闭词表）。
const (
	// ReasonNetFwObjectInvalid:fw.init 的 object 不在 {table,chain} 词表。
	ReasonNetFwObjectInvalid = "NETWORK_FW_OBJECT_INVALID"
	// ReasonNetFwChainInvalid:链轴不在 {input,output} 词表（本域的
	// NAS 服务面只有这两条 base chain；chain 词表外 = 词形错位）。
	ReasonNetFwChainInvalid = "NETWORK_FW_CHAIN_INVALID"
	// ReasonNetFwIDInvalid:规则 ID 词形非法（[a-z0-9-]，1..64；ID 是
	// comment 串的注入面，引号/空白/冒号一律拒）。
	ReasonNetFwIDInvalid = "NETWORK_FW_ID_INVALID"
	// ReasonNetFwDirectionInvalid:fw payload 的 action 词表外。
	ReasonNetFwActionInvalid = "NETWORK_FW_ACTION_INVALID"
	// ReasonNetFwProtoInvalid:proto 不在 {tcp,udp,any} 词表。
	ReasonNetFwProtoInvalid = "NETWORK_FW_PROTO_INVALID"
	// ReasonNetFwPortInvalid:端口拼写非法（1..65535 单端口或有序区间；
	// proto=any 带端口 = 语义矛盾）。
	ReasonNetFwPortInvalid = "NETWORK_FW_PORT_INVALID"
	// ReasonNetFwAddrInvalid:source/dest 不是 canonical 的 IP/CIDR。
	ReasonNetFwAddrInvalid = "NETWORK_FW_ADDR_INVALID"
	// ReasonNetFwHandleInvalid:handle 不是 1..16 位数字（nft 句柄的
	// 观测域；非数字在 spawn 前拒绝）。
	ReasonNetFwHandleInvalid = "NETWORK_FW_HANDLE_INVALID"
)

// fwTable / fwChains 是本域专属表的钉定形状（领域侧同表对齐：领域
// firewall.go 的方向→链映射与 bootstrap 判定消费同一词表）。
const (
	fwTable        = "naslo"
	fwChainInput   = "input"
	fwChainOutput  = "output"
	fwPriorityRaw  = "filter + 10"
	maxNetFwIDLen  = 64
	maxNetFwHandle = 16
)

// fwRuleMarker 是 managed 凭证的 comment 前缀（领域侧 firewall.go 同值
// 钉对——helper 不 import 领域，两侧常量与钉测对齐，bondModes 先例）。
const fwRuleMarker = "naslo:"

// fwChains 是链封闭词表。
var fwChains = map[string]bool{fwChainInput: true, fwChainOutput: true}

// FwInitPayload 是 network.fw.init 的 typed payload:创建表或一条 base
// chain（幂等前置——领域侧只在观察证明缺席时才发；nft 无 upsert，对
// 已存在对象 spawn 是内核确定性失败，实采 "File exists"）。
type FwInitPayload struct {
	Object string `json:"object"`          // table | chain
	Chain  string `json:"chain,omitempty"` // object=chain 时必填
}

// FwAddPayload 是 network.fw.add 的 typed payload:在 naslo 表的 base
// chain 上铸造一条带凭证的规则。ID 进 comment 凭证；Chain 由领域侧的
// 方向映射给出（in→input/out→output,本族不再携带方向词）。
type FwAddPayload struct {
	Chain  string `json:"chain"`
	ID     string `json:"id"`
	Action string `json:"action"`           // accept | drop | reject
	Proto  string `json:"proto"`            // tcp | udp | any
	Port   string `json:"port,omitempty"`   // 可选;proto=any 时禁止
	Source string `json:"source,omitempty"` // 可选;canonical IP/CIDR
	Dest   string `json:"dest,omitempty"`   // 可选;canonical IP/CIDR
}

// FwDelPayload 是 network.fw.del 的 typed payload:按句柄删除一条
// naslo 表规则。句柄由领域侧从观察台账解析（ID→handle）;本族不收 ID
// ——归属与句柄解析是领域预检的事，本族只执行受约束的删除。
type FwDelPayload struct {
	Chain  string `json:"chain"`
	Handle string `json:"handle"`
}

// FwInitArgs 渲染 `nft add table/chain` 参数（不含 argv[0]）。链规格是
// 细粒度 argv token 形态（实采与整段引号形态等价，见文件头）。
func FwInitArgs(p FwInitPayload) []string {
	switch p.Object {
	case "table":
		return []string{"add", "table", "inet", fwTable}
	case "chain":
		return []string{"add", "chain", "inet", fwTable, p.Chain,
			"{", "type", "filter", "hook", p.Chain, "priority", fwPriorityRaw + ";",
			"policy", "accept;", "}"}
	}
	return nil
}

// FwAddArgs 渲染 `nft add rule inet naslo <chain>` 参数（不含 argv[0]）：
// [匹配轴…] <verdict> comment "<naslo:id>"。匹配轴：source/dest 按地址族
// 渲染 ip/ip6 saddr/daddr；tcp/udp 带端口渲染 <proto> dport <p>（区间
// 原样），无端口渲染 meta l4proto <proto>（实机钉定词形）；any 无协议
// 轴。comment token 携带引号字符（实机钉定：nft CLI 需引号定界）。
func FwAddArgs(p FwAddPayload) []string {
	args := []string{"add", "rule", "inet", fwTable, p.Chain}
	if p.Source != "" {
		args = append(args, fwFamilyWord(p.Source), "saddr", p.Source)
	}
	if p.Dest != "" {
		args = append(args, fwFamilyWord(p.Dest), "daddr", p.Dest)
	}
	switch p.Proto {
	case "tcp", "udp":
		if p.Port != "" {
			args = append(args, p.Proto, "dport", p.Port)
		} else {
			args = append(args, "meta", "l4proto", p.Proto)
		}
	}
	args = append(args, p.Action, "comment", "\""+fwRuleMarker+p.ID+"\"")
	return args
}

// FwAddRawArgs 渲染观察 Raw 字节的重铸参数（领域回退产物消费:fw-del 的
// 反演从变更前观察取回规则原文，逐 token 重加——comment 凭证原样保留，
// 归属随字节恢复）。Raw 的旗标/值 token 是 nft 的 canonical 回显;但
// comment="…" 是规则作者任意串,引号/分号/反引号等字节都可能出现在回显
// 里——领域把产物拼进 root 执行的回退脚本行前必须过 FwRawTokensOK
// (naslo-sk8o6:渲染器不得发射 shell 元字符,词表门是第二道)。
func FwAddRawArgs(chain, raw string) []string {
	return append([]string{"add", "rule", "inet", fwTable, chain}, strings.Fields(raw)...)
}

// fwRawTokenSafe 是重铸 token 的字符集。nft 的 canonical 回显把 comment
// 渲染为带引号的串(apply_firewall_test 钉死 `comment "naslo:fw-smb-1"`
// 词形),含空格的 comment 会被 strings.Fields 撕成多个带残引号的片段、
// 重铸 Join 后逐字节复原——因此 token 允许首/尾一个成对边界引号,但内部
// 字节必须落在安全字符集内:分号、美元、反引号、内嵌引号、反斜杠等
// shell 语法字节使 token 不安全(整段引号配平由 FwRawTokensOK 核对)。
func fwRawTokenSafe(tok string) bool {
	if tok == "" || strings.HasPrefix(tok, "-") {
		return false // 空 token 不该出现;前导 - 是 argv 选项注入面
	}
	inner := tok
	if strings.HasPrefix(inner, `"`) {
		inner = inner[1:]
	}
	if strings.HasSuffix(inner, `"`) && len(inner) > 0 {
		inner = inner[:len(inner)-1]
	}
	if inner == "" && tok != `""` {
		return tok != "" // 边界引号外的空片段不合法
	}
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		switch {
		case c >= '0' && c <= '9', c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
		case c == '.' || c == '_' || c == '-' || c == ':' || c == '/' || c == '=' ||
			c == '+' || c == ',' || c == '[' || c == ']':
		default:
			return false
		}
	}
	return true
}

// FwRawTokensOK 判定一段观察原文是否可安全重铸:每个 token 过字符集门,
// 且全文引号配平(canonical 引号串被 Fields 撕开后片段数恒为偶数个边界
// 引号;奇数 = 词形残缺或注入)。
func FwRawTokensOK(raw string) bool {
	if strings.Count(raw, `"`)%2 != 0 {
		return false
	}
	for _, tok := range strings.Fields(raw) {
		if !fwRawTokenSafe(tok) {
			return false
		}
	}
	return true
}

// FwDelArgs 渲染 `nft delete rule inet naslo <chain> handle <h>` 参数
// （不含 argv[0]）。删除只认 handle（实机钉定：nft 文法 "expected any
// of: handle"，规格删除不存在）。
func FwDelArgs(chain, handle string) []string {
	return []string{"delete", "rule", "inet", fwTable, chain, "handle", handle}
}

// fwFamilyWord 按地址族取 nft 前缀词（inet 表内 v4/v6 分立,实采钉定）。
func fwFamilyWord(cidr string) string {
	if a, err := netip.ParseAddr(cidr); err == nil {
		if a.Is6() {
			return "ip6"
		}
	}
	if p, err := netip.ParsePrefix(cidr); err == nil && p.Addr().Is6() {
		return "ip6"
	}
	return "ip"
}

// RegisterFirewallFamily 登记防火墙动作（NftTool 缺席 → 整族不注册,
// 调用得到 typed unknown-action 拒绝——能力缺席的诚实边界；生产装配在
// cmd/nas-helper 点名 -nft-tool 后上线）。ruleset.show 是精确 argv 的只
// 读规则集观察，init/add/del 是封闭 payload 的写动作。返回实际注册的
// 动作名。
func (r *Registry) RegisterFirewallFamily(tools NetworkTools) ([]string, error) {
	if tools.NftTool == "" {
		return nil, nil
	}
	nftBin, err := resolveTool(tools.NftTool)
	if err != nil {
		return nil, err
	}
	if nftBin == "" {
		return nil, nil
	}
	register(r, TypedSpec[FwRulesetPayload]{
		Name:    ActionFwRulesetShow,
		Tool:    nftBin,
		Timeout: networkFamilyTimeout,
		Validate: func(*FwRulesetPayload) error {
			return nil // 空 payload：调用方不能改变只读命令形状。
		},
		Plan: func(*FwRulesetPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    nftBin,
				Args:    FwRulesetArgs(),
				Timeout: networkFamilyTimeout,
				Read:    &readParse{Parse: ParseFwRulesetRead},
			}}, nil
		},
	})
	register(r, TypedSpec[FwInitPayload]{
		Name:    ActionFwInit,
		Tool:    nftBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *FwInitPayload) error {
			return validateFwInit(p)
		},
		Plan: func(p *FwInitPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    nftBin,
				Args:    FwInitArgs(*p),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[FwAddPayload]{
		Name:    ActionFwAdd,
		Tool:    nftBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *FwAddPayload) error {
			return validateFwAdd(p)
		},
		Plan: func(p *FwAddPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    nftBin,
				Args:    FwAddArgs(*p),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	register(r, TypedSpec[FwDelPayload]{
		Name:    ActionFwDel,
		Tool:    nftBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *FwDelPayload) error {
			return validateFwDel(p)
		},
		Plan: func(p *FwDelPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    nftBin,
				Args:    FwDelArgs(p.Chain, p.Handle),
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	return []string{ActionFwRulesetShow, ActionFwInit, ActionFwAdd, ActionFwDel}, nil
}

// RegisterNetworkctlFamily 登记 networkctl reload 动作（NetworkctlTool
// 缺席 → 不注册，调用得到 typed unknown-action 拒绝——诚实缺席；生产
// 装配在 cmd/nas-helper 点名 -networkctl-tool 后上线）。返回实际注册的
// 动作名。
func (r *Registry) RegisterNetworkctlFamily(tools NetworkTools) ([]string, error) {
	if tools.NetworkctlTool == "" {
		return nil, nil
	}
	nctlBin, err := resolveTool(tools.NetworkctlTool)
	if err != nil {
		return nil, err
	}
	if nctlBin == "" {
		return nil, nil
	}
	register(r, TypedSpec[NetworkctlReloadPayload]{
		Name:    ActionNetworkctlReload,
		Tool:    nctlBin,
		Timeout: networkFamilyTimeout,
		Validate: func(p *NetworkctlReloadPayload) error {
			return nil // 无轴动作:词形门空(全局 reload,目标语义在领域)
		},
		Plan: func(p *NetworkctlReloadPayload) (effect, error) {
			return effect{spawn: &spawnEffect{
				Tool:    nctlBin,
				Args:    []string{"reload"},
				Timeout: networkFamilyTimeout,
			}}, nil
		},
	})
	return []string{ActionNetworkctlReload}, nil
}

// validateFwInit 是 fw.init 的词形门。
func validateFwInit(p *FwInitPayload) error {
	switch p.Object {
	case "table":
		return nil
	case "chain":
		if !fwChains[p.Chain] {
			return gateRefuse(ReasonNetFwChainInvalid,
				"fw chain %q is outside the closed vocabulary (input, output)", p.Chain)
		}
		return nil
	default:
		return gateRefuse(ReasonNetFwObjectInvalid,
			"fw init object %q is outside the closed vocabulary (table, chain)", p.Object)
	}
}

// validateFwAdd 是 fw.add 的词形门:链词表 → ID 注入面 → 动作/proto/
// 端口/CIDR 逐轴。
func validateFwAdd(p *FwAddPayload) error {
	if !fwChains[p.Chain] {
		return gateRefuse(ReasonNetFwChainInvalid,
			"fw chain %q is outside the closed vocabulary (input, output)", p.Chain)
	}
	if err := validateFwID(p.ID); err != nil {
		return err
	}
	switch p.Action {
	case "accept", "drop", "reject":
	default:
		return gateRefuse(ReasonNetFwActionInvalid,
			"fw action %q is outside the closed vocabulary (accept, drop, reject)", p.Action)
	}
	switch p.Proto {
	case "tcp", "udp", "any":
	default:
		return gateRefuse(ReasonNetFwProtoInvalid,
			"fw proto %q is outside the closed vocabulary (tcp, udp, any)", p.Proto)
	}
	if p.Port != "" {
		if p.Proto == "any" {
			return gateRefuse(ReasonNetFwPortInvalid,
				"fw port requires a tcp/udp proto (any is protocol-less)")
		}
		if err := validateNetFwPort(p.Port); err != nil {
			return err
		}
	}
	for _, c := range []string{p.Source, p.Dest} {
		if c == "" {
			continue
		}
		if err := validateNetFwCIDR(c); err != nil {
			return err
		}
	}
	return nil
}

// validateFwDel 是 fw.del 的词形门。
func validateFwDel(p *FwDelPayload) error {
	if !fwChains[p.Chain] {
		return gateRefuse(ReasonNetFwChainInvalid,
			"fw chain %q is outside the closed vocabulary (input, output)", p.Chain)
	}
	if !validateNetFwHandle(p.Handle) {
		return gateRefuse(ReasonNetFwHandleInvalid,
			"fw handle %q is not a plausible nft handle (1..%d digits)", p.Handle, maxNetFwHandle)
	}
	return nil
}

// validateFwID 钉规则 ID 词形:[a-z0-9-]，1..64，首字符字母或数字。ID
// 进 comment 凭证串（naslo:<id>），是注入面——引号/空白/冒号/下划线
// 一律拒（域侧 validateIntent 同表对齐）。
func validateFwID(id string) error {
	if id == "" || len(id) > maxNetFwIDLen {
		return gateRefuse(ReasonNetFwIDInvalid,
			"fw rule id must be 1..%d characters", maxNetFwIDLen)
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-':
		default:
			return gateRefuse(ReasonNetFwIDInvalid,
				"fw rule id %q must be [a-z0-9-] (the id rides the nft comment string)", id)
		}
	}
	if id[0] == '-' {
		return gateRefuse(ReasonNetFwIDInvalid,
			"fw rule id %q must start with a letter or digit", id)
	}
	return nil
}

// validateNetFwPort 钉端口拼写:1..65535 单端口或有序区间。
func validateNetFwPort(p string) error {
	low, high, ranged := strings.Cut(p, "-")
	parse := func(s string) (int, bool) {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 65535 {
			return 0, false
		}
		return n, true
	}
	if !ranged {
		if _, ok := parse(p); !ok {
			return gateRefuse(ReasonNetFwPortInvalid,
				"fw port %q is outside 1..65535", p)
		}
		return nil
	}
	l, lok := parse(low)
	h, hok := parse(high)
	if !lok || !hok || l > h {
		return gateRefuse(ReasonNetFwPortInvalid,
			"fw port range %q must be within 1..65535 and ordered", p)
	}
	return nil
}

// validateNetFwHandle 报告句柄词形（1..16 位数字;nft handle 观测域）。
func validateNetFwHandle(h string) bool {
	if h == "" || len(h) > maxNetFwHandle {
		return false
	}
	for i := 0; i < len(h); i++ {
		if h[i] < '0' || h[i] > '9' {
			return false
		}
	}
	return h[0] != '0'
}

// validateNetFwCIDR 钉 source/dest 的 canonical 拼写（裸 IP 或 CIDR
// 前缀;netip 重拼写相等即 canonical,与 addr 族同一门形）。
func validateNetFwCIDR(s string) error {
	if p, err := netip.ParsePrefix(s); err == nil {
		if p.String() != s {
			return gateRefuse(ReasonNetFwAddrInvalid,
				"fw cidr %q is not the canonical spelling (want %q)", s, p.String())
		}
		return nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return gateRefuse(ReasonNetFwAddrInvalid,
			"fw address %q is neither an IP nor a CIDR prefix", s)
	}
	if a.String() != s {
		return gateRefuse(ReasonNetFwAddrInvalid,
			"fw address %q is not the canonical spelling (want %q)", s, a.String())
	}
	return nil
}
