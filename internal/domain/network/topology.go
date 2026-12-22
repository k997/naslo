package network

// Bond/VLAN/Bridge 的域模型与封闭词表(naslo-dz8.1 本轮只落模型与
// 校验;观察扩展与 Apply 腿列 VM 票,见 doc.go)。
//
// 纪律:词表来自 iproute2/link 类型的公开形态,Bond 模式词表与内核
// bonding 文档一致(balance-rr/active-backup/balance-xor/broadcast/
// 802.3ad/balance-tlb/balance-alb);模式与成员的组合约束是纯校验,
// 不做"内核大概会收"的想象——执行腿落地时按真实宿主竖切钉死。

import (
	"naslo/internal/errs"
)

// bondModes 是 Bond 模式封闭词表。
var bondModes = map[string]bool{
	"balance-rr":    true,
	"active-backup": true,
	"balance-xor":   true,
	"broadcast":     true,
	"802.3ad":       true,
	"balance-tlb":   true,
	"balance-alb":   true,
}

// bondPrimaryModes 是 primary 轴有意义的 bonding 模式词表(唯一归属,
// 模型层 ValidateBondSpec 与意图预检 judgeIntent 消费同一张表;用户裁决
// 2026-10-07「收紧」:primary 仅 active-backup/tlb/alb 有意义,其余模式
// 内核静默接受设置但永不消费——golden 6.15.0 实跑同形态,U4/p1-2)。
var bondPrimaryModes = map[string]bool{
	"active-backup": true,
	"balance-tlb":   true,
	"balance-alb":   true,
}

// stpStates 是 Bridge STP 开关词表(brctl/iproute2 的 on/off 形态)。
var stpStates = map[string]bool{
	"on": true, "off": true,
}

// BondSpec 是一个 Bond 设备的配置模型。
type BondSpec struct {
	Name    string   // Bond 设备名
	Mode    string   // bondModes 词表
	Members []string // 成员链路名(至少一个,互不相同,不含自身)
	Miimon  int      // MII 链路监测间隔 ms(0 = 不启用)
	Primary string   // active-backup/tlb/alb 的主成员(可选;必须 ∈ Members)
}

// ValidateBondSpec 纯校验 BondSpec:名字/成员链路名形态、模式词表、
// 成员非空且互异且不含自身、Primary ∈ Members 且模式支持、Miimon 非负。
func ValidateBondSpec(s BondSpec) error {
	if err := validateIfName(s.Name, "name"); err != nil {
		return err
	}
	if !bondModes[s.Mode] {
		return errs.E(CodeIntentInvalid, "network: bond mode outside the closed vocabulary",
			"field", "mode", "mode", s.Mode)
	}
	if len(s.Members) == 0 {
		return errs.E(CodeIntentInvalid, "network: bond requires at least one member link",
			"field", "members")
	}
	seen := map[string]bool{s.Name: true}
	for _, m := range s.Members {
		if err := validateIfName(m, "members"); err != nil {
			return err
		}
		if seen[m] {
			return errs.E(CodeIntentInvalid, "network: bond members must be distinct and exclude the bond itself",
				"field", "members", "member", m)
		}
		seen[m] = true
	}
	if s.Primary != "" {
		if !bondPrimaryModes[s.Mode] {
			return errs.E(CodeIntentInvalid, "network: primary is only meaningful for active-backup, balance-tlb and balance-alb",
				"field", "primary", "mode", s.Mode)
		}
		if !seen[s.Primary] {
			return errs.E(CodeIntentInvalid, "network: bond primary must be one of the members",
				"field", "primary", "primary", s.Primary)
		}
	}
	if s.Miimon < 0 {
		return errs.E(CodeIntentInvalid, "network: bond miimon must not be negative",
			"field", "miimon")
	}
	return nil
}

// VLANSpec 是一个 VLAN 子接口的配置模型。
type VLANSpec struct {
	Name   string // VLAN 设备名(如 ens18.100;命名约定由操作员定,本面只校形态)
	Parent string // 父链路名
	ID     int    // VLAN ID(1..4094)
}

// ValidateVLANSpec 纯校验 VLANSpec:名字/父链路形态、ID 词表边界、
// 子接口不与父同名(VLAN on itself 无意义)。
func ValidateVLANSpec(s VLANSpec) error {
	if err := validateIfName(s.Name, "name"); err != nil {
		return err
	}
	if err := validateIfName(s.Parent, "parent"); err != nil {
		return err
	}
	if s.Name == s.Parent {
		return errs.E(CodeIntentInvalid, "network: vlan device must differ from its parent",
			"field", "name", "name", s.Name)
	}
	if s.ID < 1 || s.ID > 4094 {
		return errs.E(CodeIntentInvalid, "network: vlan id must be within 1..4094",
			"field", "id")
	}
	return nil
}

// BridgeSpec 是一个 Bridge 设备的配置模型。
type BridgeSpec struct {
	Name    string
	Members []string // 桥接成员链路名(可为空:空桥合法,端口后补)
	STP     string   // stpStates 词表(""/缺省 = off)
}

// ValidateBridgeSpec 纯校验 BridgeSpec。
func ValidateBridgeSpec(s BridgeSpec) error {
	if err := validateIfName(s.Name, "name"); err != nil {
		return err
	}
	seen := map[string]bool{s.Name: true}
	for _, m := range s.Members {
		if err := validateIfName(m, "members"); err != nil {
			return err
		}
		if seen[m] {
			return errs.E(CodeIntentInvalid, "network: bridge members must be distinct and exclude the bridge itself",
				"field", "members", "member", m)
		}
		seen[m] = true
	}
	if s.STP != "" && !stpStates[s.STP] {
		return errs.E(CodeIntentInvalid, "network: bridge stp must be on or off",
			"field", "stp", "stp", s.STP)
	}
	return nil
}
