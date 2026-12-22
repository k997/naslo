package system

// diskobs.go — 磁盘健康/温度观察面(naslo-jaq,docs/02-requirements-
// summary.md §12「SMART」「磁盘温度/故障告警」「主板/传感器(有能力时)」;
// 与 uty.12 预警的协同边界:本文件只做观察字段,预警联动是 uty.12 的
// 事——本面不产生任何告警判断)。
//
// 命令形状与 JSON 词形的纪律边界(工程纪律 9「实机钉死」):
//   - 命令形状(smartctl --scan / --json -H -A DEV,冻结向量)与退出
//     码分类单点在 internal/platform/smart(它拥有 smartctl 的词形,
//     HealthJSON 即本面的专属命令腿);
//   - JSON 载荷的产品化解析(哪些键是事实)住本文件,词形按真机逐字
//     钉样:smartctl 7.4 @ Debian 13 真机 root(exit 0,smart_status.
//     passed / temperature.current / temperature.drive_trip 在场)与
//     7.5 @ 开发宿主非 root(exit 2,messages 信封),样本逐字存
//     testdata/smartctl_health_ok_virtio.json 与 smartctl_open_denied.
//     json,钉测直喂。未知键一律忽略(smartctl 满盘都是键,截取钉过
//     的子集),键缺席 = 该事实本次不可观察——绝不猜默认值。
//
// 缺席词汇(三态纪律;与 Sample 的缺席形态同族):逐台 DiskReading 的
// Temperature/HealthPassed 为 nil = 该轴本次不可观察(typed 观察缺席,
// Unknown),缺席原因进 Detail(诊断面,不参与判定);smartctl 二进制
// 缺席 = 能力缺席(typed UNSUPPORTED,selftest 同裁决),整面观察以
// 错误上抛(缓存如实登记失败,读侧得「磁盘轴缺席」);宿主没盘(scan
// 空集)= 合法缺席,空快照不是错误;JSON 结构损坏/应答设备错位 =
// 通道腐败,typed 上抛整轮作废——腐败读数不得化妆成「缺席」。
//
// 特意如实的一点(真机钉样里的事实):virtio 盘 temperature.current
// = 0 是设备自己报的读数——0 是读数,不是缺席;缺席只能是键不在。
// 折叠 0 为「不可观察」与折叠缺席为 0,是同一枚硬币的两面,都不干。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/platform/smart"
)

// DiskReading 是一台盘的观察。Device 是 scan 报告的设备路径;两个指针
// 轴 nil = Unknown(键缺席/通道拒绝/退出码未分类,原因在 Detail);
// 非 nil = 设备自报的事实,逐字透传(0 是读数)。
type DiskReading struct {
	// Device 是 scan 枚举的设备路径("/dev/sda")。
	Device string
	// Temperature 是设备自报的摄氏读数;nil = 本次不可观察。零下读数
	// 合法,0 也是读数(virtio 真机钉样事实)。
	Temperature *float64
	// HealthPassed 是 SMART 整体健康判定(smart_status.passed);nil =
	// 本次不可观察。
	HealthPassed *bool
	// Detail 记录本次不可观察的原因(诊断面,不参与判定);两轴齐全
	// 时为空。
	Detail string
}

// DiskSnapshot 是一轮磁盘观察的全量:每台盘一条 + 快照级备注。
type DiskSnapshot struct {
	// Disks 是 scan 枚举序的逐台读数;空集 = 宿主没盘(合法缺席)。
	Disks []DiskReading
	// Notes 记录快照级缺席/局部失败原因(诊断面)。
	Notes []string
}

// DiskSource 是磁盘观察源(observe.Provider[DiskSnapshot] 形状)。
// 值持有 smart.Client(值语义),可并发复用。
type DiskSource struct {
	smart *smart.Client
}

// NewDiskSource 构造磁盘观察源。bin 是 smartctl 可执行(空 = 缺接线
// typed SCHEMA_INVALID;生产恒 "smartctl",缺席在使用时 typed
// UNSUPPORTED——§10 运行能力探测,不在装配期探测);runner 必填
// (测试注入 fake)。
func NewDiskSource(bin string, runner smart.CommandRunner) (*DiskSource, error) {
	client, err := smart.New(bin, runner)
	if err != nil {
		return nil, err
	}
	return &DiskSource{smart: client}, nil
}

// Observe 采一轮磁盘观察:scan 枚举 + 逐台 --json -H -A。单台拒绝不
// 中断其余盘(逐台记 Detail);smartctl 缺席/scan 启动失败/通道腐败
// 是整轮失败,如实上抛。
func (s *DiskSource) Observe(ctx context.Context) (DiskSnapshot, error) {
	devices, err := s.smart.Scan(ctx)
	if err != nil {
		var e *errs.Error
		if errors.As(err, &e) {
			return DiskSnapshot{}, err
		}
		return DiskSnapshot{}, classifyStartError(err)
	}
	snap := DiskSnapshot{Disks: make([]DiskReading, 0, len(devices))}
	for _, d := range devices {
		reading, rErr := s.observeDevice(ctx, d.Path)
		if rErr != nil {
			return DiskSnapshot{}, rErr
		}
		snap.Disks = append(snap.Disks, reading)
	}
	return snap, nil
}

// observeDevice 是单台盘的观察:通道拒绝/未分类退出码以 nil 轴 +
// Detail 呈现(这台盘这次读不到,不拖垮同轮其他盘);JSON 结构损坏
// 或应答设备错位是通道腐败,typed 上抛。
func (s *DiskSource) observeDevice(ctx context.Context, device string) (DiskReading, error) {
	res, err := s.smart.HealthJSON(ctx, device)
	if err != nil {
		var e *errs.Error
		if errors.As(err, &e) {
			return DiskReading{}, err
		}
		return DiskReading{}, classifyStartError(err)
	}
	switch res.Outcome {
	case smart.OutcomeOK:
		return parseDiskHealth(device, res.Output)
	case smart.OutcomeCLIFailure, smart.OutcomeOpenDenied:
		return DiskReading{Device: device, Detail: fmt.Sprintf(
			"smartctl exited %d: %s", res.ExitCode, smartctlReason(res.Output))}, nil
	default:
		return DiskReading{Device: device, Detail: fmt.Sprintf(
			"smartctl exited with an unclassified code %d; disk state unknown", res.ExitCode)}, nil
	}
}

// smartctlReason 提取一次拒绝的人读原因:--json 模式下拒绝原话在
// smartctl.messages[].string(真机钉样:exit 2 的 "Smartctl open
// device: ... failed: Permission denied");信封都解不出来时回落首行
// (selftest 同款词形)。
func smartctlReason(payload string) string {
	var env pinnedSmartEnvelope
	if err := json.Unmarshal([]byte(payload), &env); err == nil && len(env.Smartctl.Messages) > 0 {
		return env.Smartctl.Messages[0].String
	}
	return firstNonEmptyLine(payload)
}

// pinnedSmartEnvelope 是 --json -H -A 输出的钉样子集(smartctl 7.4/7.5
// 真机逐字钉,见文件头)。json 解码对未知键宽容(smartctl 的键集随
// 版本增长),对钉样键的类型严格。
type pinnedSmartEnvelope struct {
	Smartctl struct {
		ExitStatus int `json:"exit_status"`
		// messages 嵌在 smartctl 对象内(真机钉样词形,非顶层键)。
		Messages []struct {
			String   string `json:"string"`
			Severity string `json:"severity"`
		} `json:"messages"`
	} `json:"smartctl"`
	Device struct {
		Name string `json:"name"`
	} `json:"device"`
	SmartStatus *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	Temperature *struct {
		Current   *float64 `json:"current"`
		DriveTrip *float64 `json:"drive_trip"`
	} `json:"temperature"`
}

// parseDiskHealth 把 exit 0 的 JSON 载荷解析成一台盘的读数。结构损坏
// 或应答设备错位 = 通道腐败,typed SCHEMA_INVALID 上抛(整轮作废);
// 钉样键缺席是合法缺席(nil 轴 + Detail)。
func parseDiskHealth(device, payload string) (DiskReading, error) {
	var env pinnedSmartEnvelope
	if err := json.Unmarshal([]byte(payload), &env); err != nil {
		return DiskReading{}, errs.E(errs.CodeSchemaInvalid,
			"system: smartctl JSON payload is not parseable: "+err.Error())
	}
	if env.Device.Name != "" && env.Device.Name != device {
		return DiskReading{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("system: smartctl answered for device %s, want %s", env.Device.Name, device))
	}
	reading := DiskReading{Device: device}
	if env.SmartStatus != nil {
		passed := env.SmartStatus.Passed
		reading.HealthPassed = &passed
	} else {
		reading.Detail = "smartctl reported no smart_status block for this device"
	}
	if env.Temperature != nil && env.Temperature.Current != nil {
		t := *env.Temperature.Current
		reading.Temperature = &t
	} else if reading.Detail == "" {
		reading.Detail = "smartctl reported no temperature reading for this device"
	}
	return reading, nil
}
