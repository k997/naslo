package smart

// parse.go — 真盘读回解析(naslo-13e0,纪律 9「后端行为差异实机钉死」):
// 只解析有真实字节钉住的词形,钉住词形之外的一切 typed 拒绝(与 parseScan
// 同一 posture:解析器拒绝猜测,smartctl/设备方言漂移发现即报错,绝不
// 静默跳过)。实捕样本与出处:本包 testdata/(2026-10-13,VM nas-b,
// smartctl 7.4,QEMU virtio-scsi 数据盘,见 testdata/README.md)。
//
// VM 竖切边界(如实,后置裁决):QEMU scsi-hd 无 SMART 能力——
//   - `-i` info 面完整可得(已解析);
//   - `-A` 属性表实得为空节(exit 0、零行;字节已钉):真实 ATA/SATA
//     九列属性表与 SCSI 健康属性表词形在本 lab 无实捕字节,属性行解析
//     后置,不凭文档发明;
//   - `-l selftest` / `-t short` 被设备确定性拒绝(exit 4 + 实捕措辞,
//     已解析为 capability-absent / unsupported-opcode 判定);有表字节
//     的真实盘 selftest 表词形同样后置。
//
// 在钉住词形之外的输入 typed 拒绝是有意裁决:真盘捕获落地后扩词形,
// 在此之前解析器 fail-closed——诚实报"方言未钉",绝不猜行形。

import (
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// DeviceInfo 是一次 `-i` 读回解析出的设备事实(呈现/能力探测用)。
type DeviceInfo struct {
	Vendor            string
	Product           string
	Revision          string
	SerialNumber      string
	UserCapacityBytes int64
	// SmartSupport 是 `SMART support is:` 行的观察裁决。本包只实捕过
	// Unavailable 一词形(QEMU scsi-hd);行缺席时零值 Unobserved——
	// "未观察到"是如实状态,不是任何一种能力的断言。
	SmartSupport SmartSupport
}

// SmartSupport 是设备 SMART 能力线的词形词汇(逐字实捕钉;新词形待
// 真盘捕获后扩)。
type SmartSupport int

const (
	// SmartSupportUnobserved:`SMART support is:` 行缺席(零值)。
	SmartSupportUnobserved SmartSupport = iota
	// SmartSupportUnavailable:实捕词形 "Unavailable - device lacks
	// SMART capability."(QEMU scsi-hd,smartctl 7.4)。
	SmartSupportUnavailable
)

// smartSupportWord 与实捕行逐字钉(smartctl-info-scsi.txt):
// "SMART support is:     Unavailable - device lacks SMART capability."
const smartSupportWord = "Unavailable - device lacks SMART capability."

// ParseDeviceInfo 解析 `smartctl -i DEV` 的 stdout(OutcomeOK 面)。
// 已知键逐行解析;横幅/版权/分节头/LU 特性行按形忽略;信息节外的
// 一切行形 typed 拒绝并携带行内容(发现方言漂移,绝不静默跳过)。
func ParseDeviceInfo(raw string) (DeviceInfo, error) {
	var info DeviceInfo
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "",
			strings.HasPrefix(line, "smartctl "), // 版本横幅(版本号可变,按前缀忽略)
			strings.HasPrefix(line, "Copyright (C)"),
			strings.HasPrefix(line, "==="),    // "=== START OF ... SECTION ==="
			strings.HasPrefix(line, "LU is "): // "LU is thin provisioned, LBPRZ=0" 等特性行
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return DeviceInfo{}, schemaErrLine("smart: -i line outside observed shape", line)
		}
		value = strings.TrimSpace(value)
		switch key {
		case "Vendor":
			info.Vendor, seen["vendor"] = value, true
		case "Product":
			info.Product, seen["product"] = value, true
		case "Revision":
			info.Revision, seen["revision"] = value, true
		case "Serial number":
			info.SerialNumber, seen["serial"] = value, true
		case "User Capacity":
			// 实捕形:"8,589,934,592 bytes [8.58 GB]"——取逗号前导数量。
			n, rest, _ := strings.Cut(value, " ")
			bytes, err := strconv.ParseInt(strings.ReplaceAll(n, ",", ""), 10, 64)
			if err != nil || !strings.HasPrefix(rest, "bytes") {
				return DeviceInfo{}, schemaErrLine("smart: -i User Capacity outside observed shape", line)
			}
			info.UserCapacityBytes, seen["capacity"] = bytes, true
		case "Logical block size", "Device type", "Local Time is", "Compliance":
			// 实捕在场、本轮无消费方的键:识别即忽略(呈现面)。
		case "SMART support is":
			if value != smartSupportWord {
				return DeviceInfo{}, schemaErrLine(
					"smart: -i SMART support wording outside the pinned vocabulary", line)
			}
			info.SmartSupport, seen["smartsupport"] = SmartSupportUnavailable, true
		default:
			return DeviceInfo{}, schemaErrLine("smart: -i line outside observed shape", line)
		}
	}
	for _, req := range []struct{ key, id string }{
		{"Vendor", "vendor"}, {"Product", "product"}, {"Revision", "revision"},
		{"Serial number", "serial"}, {"User Capacity", "capacity"},
	} {
		if !seen[req.id] {
			return DeviceInfo{}, errs.E(errs.CodeSchemaInvalid,
				"smart: -i output lacks the required key; refusing to project a partial device",
				"key", req.key)
		}
	}
	return info, nil
}

// SelftestCapability 是 `-l selftest` 读回的观察裁决词汇。
type SelftestCapability int

const (
	// SelftestCapabilityAbsent:实捕词形(smartctl 7.4,QEMU scsi-hd,
	// exit 4):设备不具备自检日志能力。确定性事实,非瞬态。
	SelftestCapabilityAbsent SelftestCapability = iota + 1
)

// SelftestLog 是 `-l selftest` 读回的解析结果。本 lab 实得面只有
// capability-absent(VM 边界,见 testdata/README.md);有表字节的真实盘
// 词形后置——出现即 typed 拒绝,不凭记忆发明表行形。
type SelftestLog struct {
	Capability SelftestCapability
}

// selftestLogAbsentWord 与实捕行逐字钉:
// "Device does not support Self Test logging"
const selftestLogAbsentWord = "Device does not support Self Test logging"

// ParseSelftestLog 解析 `smartctl -l selftest DEV` 的 stdout。钉住词形:
// 分节头 + capability-absent 行;其余一切行形(包括真实盘的编号自检表)
// typed 拒绝(词形未钉,后置裁决见 testdata/README.md)。
func ParseSelftestLog(raw string) (SelftestLog, error) {
	sawSection := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "",
			strings.HasPrefix(line, "smartctl "),
			strings.HasPrefix(line, "Copyright (C)"),
			strings.HasPrefix(line, "==="):
			if strings.HasPrefix(line, "=== START OF READ SMART DATA SECTION ===") {
				sawSection = true
			}
			continue
		case line == selftestLogAbsentWord:
			if !sawSection {
				return SelftestLog{}, schemaErrLine(
					"smart: -l selftest capability word outside the section shape", line)
			}
			return SelftestLog{Capability: SelftestCapabilityAbsent}, nil
		default:
			return SelftestLog{}, schemaErrLine(
				"smart: -l selftest line outside the pinned vocabulary (selftest table dialects need a real-disk capture)", line)
		}
	}
	return SelftestLog{}, errs.E(errs.CodeSchemaInvalid,
		"smart: -l selftest output carries no pinned face")
}

// SelftestTriggerVerdict 是 `-t short|long` 触发回执的观察裁决词汇。
type SelftestTriggerVerdict int

const (
	// SelftestTriggerDeviceUnsupported:实捕词形(exit 4):设备以
	// unsupported opcode 当场拒绝自检。确定性失败——设备不支持,不是
	// 瞬态(纪律 6:重试策略必须区分),调用方不得盲重试。
	SelftestTriggerDeviceUnsupported SelftestTriggerVerdict = iota + 1
)

// triggerUnsupportedSuffix 与实捕行逐字钉(smartctl-selftest-trigger-
// unsupported.txt):"Short offline self test failed [unsupported scsi opcode]"
// ——kind 词(Short/Long)随触发类型,括号措辞固定。
const triggerUnsupportedSuffix = "self test failed [unsupported scsi opcode]"

// SelftestTriggerVerdictOf 分类 `-t short|long` 的 stdout 回执面。钉住
// 词形之外 typed 拒绝;退出码仍是"命令被设备接受"的既有信号(本函数只
// 认领实捕过的确定性拒绝面)。
func SelftestTriggerVerdictOf(raw string) (SelftestTriggerVerdict, error) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "",
			strings.HasPrefix(line, "smartctl "),
			strings.HasPrefix(line, "Copyright (C)"),
			strings.HasPrefix(line, "==="):
			continue
		default:
			if strings.HasSuffix(line, triggerUnsupportedSuffix) {
				return SelftestTriggerDeviceUnsupported, nil
			}
			return 0, schemaErrLine(
				"smart: -t trigger reply outside the pinned vocabulary (accepted-face wording needs a real-disk capture)", line)
		}
	}
	return 0, errs.E(errs.CodeSchemaInvalid,
		"smart: -t trigger output carries no pinned face")
}

func schemaErrLine(msg, line string) error {
	return errs.E(errs.CodeSchemaInvalid, msg, "line", line)
}
