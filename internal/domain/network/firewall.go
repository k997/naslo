package network

// NAS 相关防火墙规则的域模型与词表(naslo-dz8.1 本轮只落模型、纯校验
// 与「外部规则不可安全局部修改」的 typed 决策函数;真实规则集枚举与
// Apply 腿列 VM 票,见 doc.go)。
//
// 票面纪律(architecture.md §10):「保留其他规则;无法安全局部修改时
// 拒绝」——Core 只触碰能证明归自己管理的规则(origin=managed);证据
// 缺失或混杂外部规则的变更面,typed 拒绝(ReasonExternalRuleUnsafe),
// 绝不"当作没有继续"(纪律:诚实降级,拒绝 fail-open)。Core 不提供
// 完整 firewall console(02-requirements §11):模型面只覆盖 NAS 自身
// 服务的放行/阻断表达。

import (
	"net/netip"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// 防火墙规则字段封闭词表。
const (
	FirewallDirIn  = "in"
	FirewallDirOut = "out"

	FirewallActionAccept = "accept"
	FirewallActionDrop   = "drop"
	FirewallActionReject = "reject"

	FirewallProtoTCP = "tcp"
	FirewallProtoUDP = "udp"
	FirewallProtoAny = "any"

	// FirewallOriginManaged / FirewallOriginExternal 是规则归属词:
	// managed = NAS 管理面创建并持有证据;external = 其他来源(用户
	// 手工/其他工具)。外部规则只读保留,永不触碰。
	FirewallOriginManaged  = "managed"
	FirewallOriginExternal = "external"
)

var firewallDirections = map[string]bool{FirewallDirIn: true, FirewallDirOut: true}
var firewallActions = map[string]bool{FirewallActionAccept: true, FirewallActionDrop: true, FirewallActionReject: true}
var firewallProtos = map[string]bool{FirewallProtoTCP: true, FirewallProtoUDP: true, FirewallProtoAny: true}
var firewallOrigins = map[string]bool{FirewallOriginManaged: true, FirewallOriginExternal: true}

// FirewallRule 是一条 NAS 相关防火墙规则的模型。CIDR 与端口为可选;
// 端口拼写是单端口或 "低-高" 区间("8000"、"8000-8100")。json 拼写是
// PlanDigest 决策锚契约的一部分(意图的 rule 轴逐字进 canonical JSON)。
// Handle/Chain 是观察侧回填的证据轴(AttributedFirewallRules 投影;意图
// 提交面不携带——提交面的 rule 轴语义见 Intent.Rule 注释)。
type FirewallRule struct {
	ID        string `json:"id"`
	Direction string `json:"direction"`        // in | out
	Action    string `json:"action"`           // accept | drop | reject
	Proto     string `json:"proto"`            // tcp | udp | any
	Port      string `json:"port,omitempty"`   // 可选;Proto=any 时不得给端口(语义矛盾,拒绝)
	Source    string `json:"source,omitempty"` // 可选;源 CIDR
	Dest      string `json:"dest,omitempty"`   // 可选;目的 CIDR
	Comment   string `json:"comment,omitempty"`
	Origin    string `json:"origin,omitempty"` // managed | external
	// Handle 是 nft -a 的句柄(台账回填;删除寻址锚,提交面永不携带)。
	Handle string `json:"handle,omitempty"`
	// Chain 是规则所在的本域 base 链(input/output;台账回填)。
	Chain string `json:"chain,omitempty"`
}

// fwRuleMarker 是 managed 凭证的 comment 前缀(唯一归属凭证;helper 侧
// actions_firewall.go 同值钉对——领域不 import helper,两侧常量与钉测
// 对齐,bondModes 先例)。
const fwRuleMarker = "naslo:"

// fwChainByDirection / fwDirectionByChain 是方向与 base 链的映射(in→
// input/out→output;本域的 NAS 服务面只有这两条链,词表单点)。
var fwChainByDirection = map[string]string{
	FirewallDirIn: "input", FirewallDirOut: "output",
}

var fwDirectionByChain = map[string]string{
	"input": FirewallDirIn, "output": FirewallDirOut,
}

// FindFirewallRule 在规则集枚举里按 ID 找 managed 规则(comment 凭证
// `naslo:<id>` 精确匹配;外部规则不进本查找)。返回链名与规则记录
// (handle/原文在列)。
func FindFirewallRule(rs RulesetSummary, id string) (chain string, entry RuleEntry, ok bool) {
	for _, t := range rs.Tables {
		for _, c := range t.Chains {
			for _, e := range c.Entries {
				if managedID, found := strings.CutPrefix(e.Comment, fwRuleMarker); found && managedID == id {
					return c.Name, e, true
				}
			}
		}
	}
	return "", RuleEntry{}, false
}

// fwTableName / fwTableFamily 是本域专属表的钉定名(helper 侧
// actions_firewall.go 同值钉对,_fwTable 先例)。
const (
	fwTableFamily = "inet"
	fwTableName   = "naslo"
)

// FirewallInfraReady 报告 naslo 表与目标 base 链在枚举里是否在场
// (fw-add 编排的幂等 bootstrap 判定;表缺席时链必缺席,逐件判定)。
func FirewallInfraReady(rs RulesetSummary, chain string) (tableReady, chainReady bool) {
	for _, t := range rs.Tables {
		if t.Family != fwTableFamily || t.Name != fwTableName {
			continue
		}
		tableReady = true
		for _, c := range t.Chains {
			if c.Name == chain {
				chainReady = true
			}
		}
	}
	return tableReady, chainReady
}

// ValidateFirewallRule 纯校验一条规则的形状(词表/CIDR/端口拼写/归属)。
func ValidateFirewallRule(r FirewallRule) error {
	if !firewallDirections[r.Direction] {
		return errs.E(CodeIntentInvalid, "network: firewall direction must be in or out",
			"field", "direction", "direction", r.Direction)
	}
	if !firewallActions[r.Action] {
		return errs.E(CodeIntentInvalid, "network: firewall action must be accept, drop or reject",
			"field", "action", "action", r.Action)
	}
	if !firewallProtos[r.Proto] {
		return errs.E(CodeIntentInvalid, "network: firewall proto must be tcp, udp or any",
			"field", "proto", "proto", r.Proto)
	}
	if !firewallOrigins[r.Origin] {
		return errs.E(CodeIntentInvalid, "network: firewall origin must be managed or external",
			"field", "origin", "origin", r.Origin)
	}
	if r.Port != "" {
		if r.Proto == FirewallProtoAny {
			return errs.E(CodeIntentInvalid, "network: firewall port requires a tcp/udp proto",
				"field", "port", "port", r.Port)
		}
		if err := validatePortRange(r.Port); err != nil {
			return err
		}
	}
	for field, cidr := range map[string]string{"source": r.Source, "dest": r.Dest} {
		if cidr == "" {
			continue
		}
		if _, err := parseCIDRLoose(cidr); err != nil {
			return errs.E(CodeIntentInvalid, "network: firewall "+field+" must be an IP or CIDR prefix",
				"field", field, field, cidr)
		}
	}
	return nil
}

// validateFwRuleID 钉规则 ID 词形([a-z0-9-],1..64,首字符字母或数字;
// ID 进 comment 凭证串 naslo:<id>,是注入面——引号/空白/冒号一律拒;
// helper 侧 actions_firewall.go 同表钉对)。
func validateFwRuleID(id string) error {
	if id == "" || len(id) > 64 {
		return errs.E(CodeIntentInvalid, "network: fw rule id must be 1..64 characters",
			"field", "ruleId")
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-':
		default:
			return errs.E(CodeIntentInvalid,
				"network: fw rule id must be [a-z0-9-] (the id rides the nft comment string)",
				"field", "ruleId", "ruleId", id)
		}
	}
	if id[0] == '-' {
		return errs.E(CodeIntentInvalid, "network: fw rule id must start with a letter or digit",
			"field", "ruleId", "ruleId", id)
	}
	return nil
}

// validatePortRange 校验端口拼写:1..65535 单端口或 "低-高" 区间
// (低 ≤ 高;区间拼写来自内核生态,倒序区间是形状错误不是"自动翻转")。
func validatePortRange(p string) error {
	low, high, ok := strings.Cut(p, "-")
	if !ok {
		return validatePortNumber(p)
	}
	l, err := strconv.Atoi(low)
	if err != nil {
		return errs.E(CodeIntentInvalid, "network: firewall port range lower bound is not a number",
			"field", "port", "port", p)
	}
	h, err := strconv.Atoi(high)
	if err != nil {
		return errs.E(CodeIntentInvalid, "network: firewall port range upper bound is not a number",
			"field", "port", "port", p)
	}
	if l < 1 || h > 65535 || l > h {
		return errs.E(CodeIntentInvalid, "network: firewall port range must be within 1..65535 and ordered",
			"field", "port", "port", p)
	}
	return nil
}

// validatePortNumber 校验单端口 1..65535。
func validatePortNumber(p string) error {
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return errs.E(CodeIntentInvalid, "network: firewall port must be within 1..65535",
			"field", "port", "port", p)
	}
	return nil
}

// parseCIDRLoose 接受裸 IP 或 CIDR 前缀(防火墙面的 host 写法)。
func parseCIDRLoose(s string) (netip.Prefix, error) {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p, nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// PlanFirewallChange 是防火墙局部修改的 typed 决策函数:对将触及的
// 规则 ID 清单,在规则台账里逐条取证——ID 未知或归属不能证明为
// managed,拒绝(ReasonExternalRuleUnsafe);全部证明 managed 才放行
// (空变更面 = 无事可做,形状拒绝)。执行腿是 VM 票;本函数是执行腿
// 的准入闸,决策零 IO。
func PlanFirewallChange(inventory []FirewallRule, touchIDs []string) error {
	if len(touchIDs) == 0 {
		return errs.E(CodeIntentInvalid, "network: firewall change touches no rules", "field", "touch")
	}
	byID := make(map[string]FirewallRule, len(inventory))
	for _, r := range inventory {
		byID[r.ID] = r
	}
	for _, id := range touchIDs {
		r, ok := byID[id]
		if !ok {
			return errs.E(CodeApplyBlocked,
				"network: firewall change references an unknown rule; refusing without evidence",
				"reason", ReasonExternalRuleUnsafe, "rule", id)
		}
		if r.Origin != FirewallOriginManaged {
			return errs.E(CodeApplyBlocked,
				"network: firewall change touches a rule not proven NAS-managed; external rules are preserved and never rewritten",
				"reason", ReasonExternalRuleUnsafe, "rule", id)
		}
	}
	return nil
}
