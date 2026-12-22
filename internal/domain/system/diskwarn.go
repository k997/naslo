package system

// diskwarn.go — 磁盘预警判定面(naslo-uty.12,qna/03 §B2「磁盘温度/故障
// 预警→Core」、§B24「Hardware Event→统一 Notification」)。
//
// 与 diskobs.go 的协同边界(那份文件头已预告的联动):diskobs.go 只产出
// 观察字段(Temperature/HealthPassed 两轴,缺席= nil),本文件把一轮观察
// 判成预警事实词汇;通知发布(cmd/nasd 的 notify 生产者)按判定做边沿与
// 发布翻译。判定是纯函数、零跨轮状态——episode 边沿(在册/关账)归发布
// 面,域不持任何「上一轮」记忆,钉测直喂。
//
// 判定语义按实机词面钉死(工程纪律 9,与 diskobs.go 同一证据链:
// smartctl 7.4 @ Debian 13 root 与 7.5 @ 开发宿主非 root 的 --json -H -A
// 逐字样本,testdata/smartctl_*.json):
//   - 温度超阈 = Temperature 可观察(nil 之外)且读数 ≥ 生效阈值。0 是
//     virtio 设备自报的合法读数(不是缺席、也不是「永远告警」的配置),
//     只参与 ≥ 比较不特判。
//   - SMART 属性恶化 = smart_status.passed=false(设备自身整体健康自评
//     FAIL,--json -H -A 词形里唯一钉死的健康判定键)。属性表(id 5/197/
//     198 …)的逐属性阈值判定不属本面:那些键未在真机样本钉过,凭文档
//     发明解析是纪律 9 明令禁止的事;VM 真盘金样本落地前,「恶化」的
//     产品事实就是设备自评 FAIL 这一条。
//   - 自检失败不在本文件:它是日程 pass 的逐台结局(uty.8 触发面),
//     词汇 SelftestFailed 在 selftest.go,发布面直接消费。
//
// 诚实缺席(验收标准「无 SMART 能力设备诚实缺席不报警」):两轴 nil =
// 本次不可观察(Detail 带原因),缺席轴不参与判定、不产生告警、也绝不
// 产生恢复(恢复需要新鲜的反面证据,缺席证据不关账——fail-closed);
// smartctl 二进制缺席/宿主无盘是观察面整轮缺席(UNSUPPORTED/空集),
// 判定根本不发生。

// DefaultWarnTempC 是磁盘温度预警的缺省阈值(摄氏)。消费级盘规格的常
// 见最高运行温度线(超此进入寿命加速区间);数值是保守占位缺省,现实校
// 准是 reviewed change,不是实现常量随手调(diskObservationTTL 同纪律)。
const DefaultWarnTempC = 60

// DiskWarnThresholds 是磁盘预警的可配阈值。零值 = 全缺省:TempC ≤ 0 不
// 是合法配置——0°C 是 virtio 真机钉样的合法自报读数,不能兼作「立即
// 告警」的配置语义(≤0 一律回落缺省,归一化单点 EffectiveTempC)。
type DiskWarnThresholds struct {
	// TempC 是温度告警阈值(摄氏):设备自报读数 ≥ TempC 判超阈。
	TempC float64
}

// EffectiveTempC 返回生效阈值:TempC ≤ 0 回落缺省。判定与测试共用同一
// 归一化词汇,发布面的通知正文携带这里的返回值(证据链可回查)。
func (t DiskWarnThresholds) EffectiveTempC() float64 {
	if t.TempC <= 0 {
		return DefaultWarnTempC
	}
	return t.TempC
}

// DiskWarnJudgment 是一台盘一轮观察的预警判定(纯函数产物)。三个布尔
// 轴互相独立:TempOverThreshold 只在 TempObserved 时有意义,HealthFailed
// 只在 HealthObserved 时有意义——调用方不得只看布尔不看观察性(那是把
// 缺席化妆成判定)。
type DiskWarnJudgment struct {
	// Device 是设备路径(观察原样)。
	Device string
	// TempObserved 报告温度轴本次是否可观察(读数键在场)。
	TempObserved bool
	// TempOverThreshold 报告读数是否达到生效阈值(≥,边界含等号:恰在
	// 阈值上的读数是「已到警戒线」,不是「还没到」)。
	TempOverThreshold bool
	// TempC 是设备自报读数(仅 TempObserved 时有意义;0 是读数)。
	TempC float64
	// ThresholdC 是本次判定生效的阈值(归一化后;证据链进通知正文)。
	ThresholdC float64
	// HealthObserved 报告 SMART 整体健康轴本次是否可观察。
	HealthObserved bool
	// HealthFailed 报告设备自评是否 FAIL(smart_status.passed=false)。
	HealthFailed bool
	// Detail 照抄观察缺席原因(diskobs.go 的诊断面,不参与判定)。
	Detail string
}

// JudgeDiskWarn 把一台盘的读数判成预警判定(纯函数)。缺席轴如实缺席,
// 绝不猜默认值、绝不折叠 0(diskobs.go 文件头的「0 是读数」裁决在这里
// 兑现为:0 参与比较,不特判)。
func JudgeDiskWarn(r DiskReading, th DiskWarnThresholds) DiskWarnJudgment {
	j := DiskWarnJudgment{
		Device:     r.Device,
		Detail:     r.Detail,
		ThresholdC: th.EffectiveTempC(),
	}
	if r.Temperature != nil {
		j.TempObserved = true
		j.TempC = *r.Temperature
		j.TempOverThreshold = *r.Temperature >= j.ThresholdC
	}
	if r.HealthPassed != nil {
		j.HealthObserved = true
		j.HealthFailed = !*r.HealthPassed
	}
	return j
}
