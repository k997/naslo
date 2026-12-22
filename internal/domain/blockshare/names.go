package blockshare

// names.go — target 与 initiator 名的词形校验与协议派生（naslo-kl4r）。
//
// 块共享 target 的名字就是后端身份词：iSCSI target 名是 IQN，NVMe-oF
// subsystem 名是 NQN。协议词从名字前缀派生（iqn→iSCSI，nqn→NVMe-oF），
// 不设可漂移的独立协议字段——「iSCSI 协议标签配 nqn 名字」这类矛盾
// 组合在词形层就不存在。
//
// 产品词形（钉测见 names_test.go）：
//   - iqn.yyyy-mm.reversed-domain[:identifier]（RFC 3720/3721 的产品
//     词形：标识段可选）；
//   - nqn.yyyy-mm.reversed-domain:identifier（NVM Express Base Spec 的
//     产品词形：标识段必填——well-known discovery NQN
//     nqn.2014-08.org.nvmexpress.discovery 没有标识段，天然落在词形外，
//     不需要单独的保留词表）。
//
// 统一规则：全小写（RFC 层面名字不区分大小写，小写是唯一的规范形，
// NAS 存什么 initiator 就按什么字面回连——不做隐藏改写）；字符集
// [a-z0-9.:+-]；域名段为反写 DNS 名（标签不以连字符开头/结尾）；日期段
// 月份 01-12；总长 ≤223 字节（iSCSI 名与 NQN 的共同上限）。协议相关的
// 取值范围（如 LIO 的 lun 上限、nvmet 的 nsid 下限）归 Provider 竖切
// 钉死，不在域词形里发明（后端行为差异实机钉死，原则 9）。

import (
	"fmt"
	"regexp"
	"strconv"

	"naslo/internal/errs"
)

// Protocol 是块共享协议词（wire 可见的封闭词表）。
type Protocol string

const (
	// ProtocolISCSI：iSCSI（LIO/targetcli 后端，feature-provider-matrix
	// §12 建议等级 A）。
	ProtocolISCSI Protocol = "iscsi"
	// ProtocolNVMeOF：NVMe-oF（Linux nvmet 后端，同上 A/B）。
	ProtocolNVMeOF Protocol = "nvme-of"
)

// protocols 是协议封闭词表（防合同破坏词穿透）。
var protocols = map[Protocol]bool{
	ProtocolISCSI:  true,
	ProtocolNVMeOF: true,
}

// Valid 报告 p 是否在协议词表内。
func (p Protocol) Valid() bool { return protocols[p] }

// maxNameLen 是 iSCSI 名与 NQN 的共同字节上限（RFC 3720 §3.2.6.1 与
// NVM Express Base Spec 的 223 字节上限）。
const maxNameLen = 223

// iqnRe / nqnRe 是产品词形正则：前缀字面 + yyyy-mm 日期段 + 反写域名
// （≥1 个标签，标签不以连字符开头/结尾）+ 可选/必填的冒号标识段
// （标识段字符集含 ':'，多段冒号在真实名字里常见）。月份范围在代码里
// 复核（正则不定数值域）。
var (
	iqnRe = regexp.MustCompile(`^iqn\.(\d{4})-(\d{2})(\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+(?::[a-z0-9.:+-]+)?$`)
	nqnRe = regexp.MustCompile(`^nqn\.(\d{4})-(\d{2})(\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+:[a-z0-9.:+-]+$`)
)

// ProtocolOf 从名字前缀派生协议词；两者皆非时返回零值（非法名字，
// ValidateTargetName 会给出 typed 拒绝）。
func ProtocolOf(name string) Protocol {
	switch {
	case iqnRe.MatchString(name):
		return ProtocolISCSI
	case nqnRe.MatchString(name):
		return ProtocolNVMeOF
	default:
		return ""
	}
}

// ValidateTargetName 校验 target 名的产品词形并派生协议词。词形非法
// 是 spawn 之前可判定的纯事实：typed SCHEMA_INVALID（Terminal，重试
// 同一个词永远是同一个拒绝）。
func ValidateTargetName(name string) (Protocol, error) {
	switch ProtocolOf(name) {
	case ProtocolISCSI:
		if err := validateNameForm(name, iqnRe, "iqn"); err != nil {
			return "", err
		}
		return ProtocolISCSI, nil
	case ProtocolNVMeOF:
		if err := validateNameForm(name, nqnRe, "nqn"); err != nil {
			return "", err
		}
		return ProtocolNVMeOF, nil
	default:
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("target name %q is outside the product word form: want iqn.yyyy-mm.reversed-domain[:id] or nqn.yyyy-mm.reversed-domain:id", name),
			"name", name)
	}
}

// ValidateInitiator 校验 initiator 名与目标协议族一致：iSCSI target 的
// ACL 词是 IQN，NVMe-oF subsystem 的 host 词是 NQN。跨族名字
// （nqn initiator 配 iSCSI target）是词形拒绝，不是运行时才发现的错误。
func ValidateInitiator(name string, p Protocol) error {
	switch p {
	case ProtocolISCSI:
		return validateNameForm(name, iqnRe, "iqn")
	case ProtocolNVMeOF:
		return validateNameForm(name, nqnRe, "nqn")
	default:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("unknown protocol %q for initiator name validation", p),
			"protocol", string(p))
	}
}

// validateNameForm 执行单一协议正则之外的共同规则：长度上限与日期段
// 月份复核（正则只钉形状，不定数值域）。
func validateNameForm(name string, re *regexp.Regexp, prefix string) error {
	if len(name) > maxNameLen {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("%s name exceeds the %d-byte limit (%d bytes)", prefix, maxNameLen, len(name)),
			"name", name, "limit", strconv.Itoa(maxNameLen))
	}
	m := re.FindStringSubmatch(name)
	if m == nil {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("%s name %q is outside the product word form", prefix, name),
			"name", name)
	}
	month, err := strconv.Atoi(m[2])
	if err != nil || month < 1 || month > 12 {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("%s name %q carries date month %q outside 01-12", prefix, name, m[2]),
			"name", name, "month", m[2])
	}
	return nil
}
