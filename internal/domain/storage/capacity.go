// 容量水位判定(可复用清单 #10:旧仓 internal/domains/storage/capacity.go
// 的纯判定半)。字节与 inode 双轴独立判水位——单一轴耗尽必须保持可区分,
// 从不合并成一个笼统的"空间不足";BREACH 立即生效,恢复要回到滞回带之上
// 并连续确认(防抖);Unknown 是观察缺失,不是健康也不是故障(architecture
// .md §3.2:Unknown 是观察缺失或过期),且从不覆盖已确证的故障。
//
// 零依赖纯函数:只消费基本类型的容量事实,零 IO,同输入恒同输出。输入是
// 每挂载的 statfs 投影(ObservedMountSpace):装配层把 internal/platform/hw
// 的 Mount.Space 映射过来——字节轴判 BytesAvail(f_bavail,服务实际可用),
// 不是 f_bfree(保留块不属于可支配空间)。调用方先按空间归属选出挂载集,
// 本文件只判定给定的集合;同一文件系统的多个挂载共享同一 superblock 数字,
// 第一 breaching 挂载定案(mountinfo 顺序,确定性的)。
//
// inode 的特殊语义:后端不报告 inode 计数(总数 0,如无 inode 限额的文件
// 系统)是"不报告"——0-total 后端≠耗尽,不可观察≠已降级,轴降为 Unknown;
// 只有真实总数下的 0 空闲才是真耗尽(BREACH)。
package storage

import (
	"fmt"
)

// 判定 reason 词汇(冻结字符串):证据不是散文,消费方直接渲染,无需重推
// 物理。拼写与全仓 typed reason 主词汇(UPPER_SNAKE,见 devicecandidate、
// rights、helper)统一为 2026-10-04 冗余审计的收敛结论;旧仓 capacity 的
// PascalCase 拼写废弃,不再作为第二套词汇存在。
const (
	// ReasonSpaceUnobserved:事实缺席(statfs 失败或 0-total)——轴不可
	// 观察,不证明任何一边。
	ReasonSpaceUnobserved = "SPACE_UNOBSERVED"
	// ReasonNoObservedMount:挂载集为空——没有可判定的对象。
	ReasonNoObservedMount = "NO_OBSERVED_MOUNT"
	// ReasonBytesWatermarkBreached:可用字节跌破字节进入水位。
	ReasonBytesWatermarkBreached = "BYTES_WATERMARK_BREACHED"
	// ReasonBytesReservedBreached:可用字节跌破绝对紧急保留地板。
	ReasonBytesReservedBreached = "BYTES_RESERVED_BREACHED"
	// ReasonInodesWatermarkBreached:空闲 inode 跌破 inode 进入水位。
	ReasonInodesWatermarkBreached = "INODES_WATERMARK_BREACHED"
	// ReasonAboveRecoverWatermark:读数在恢复阈值之上(CLEAR)。
	ReasonAboveRecoverWatermark = "ABOVE_RECOVER_WATERMARK"
	// ReasonWithinHysteresisBand:读数落在进入水位与恢复阈值之间。
	ReasonWithinHysteresisBand = "WITHIN_HYSTERESIS_BAND"
	// ReasonRecoveryPending:故障在册而恢复确认未满——保持 False。
	ReasonRecoveryPending = "RECOVERY_PENDING"
)

// FactState 是判定事实的发布三态,按状态词汇拼写,消费方逐字上屏。
// Unknown 是观察缺失或过期——不是第三种结论,更不是健康(不以占位 False
// 表示健康,也不以占位 True 隐瞒缺口)。
type FactState string

const (
	FactTrue    FactState = "True"
	FactFalse   FactState = "False"
	FactUnknown FactState = "Unknown"
)

// SpaceWatermarks 是双轴水位集(选项注入:纯函数不读任何配置,发行
// profile/装配层把最终数值构造进来;零值字段用 WithDefaults 从默认集补齐
// ——部分配置的选项集不得静默关闭某条约束)。
type SpaceWatermarks struct {
	// BytesWatermarkPct 是字节进入水位:可用字节低于总数的此百分比即
	// BREACH。
	BytesWatermarkPct int
	// InodesWatermarkPct 是 inode 进入水位(独立判定,单轴耗尽保持可
	// 区分)。
	InodesWatermarkPct int
	// RecoverMarginPct 是滞回带:每轴只在高于"进入水位+总数的此百分比"
	// 时读作 CLEAR(带内既非故障也非已证明恢复)。
	RecoverMarginPct int
	// ReservedBytes 是字节轴的绝对紧急保留地板;0 表示禁用(0 是明确的
	// 关,不是"待补默认")——WithDefaults 从不回填本字段,想要保留量的
	// 调用方显式填(2026-10-07 审查裁决)。
	ReservedBytes int64
	// RecoveryConfirmations 是恢复确认数:故障在册后,需要连续这么多次
	// CLEAR 观测才解除。
	RecoveryConfirmations int
}

// DefaultSpaceWatermarks 返回默认水位集。占位校准待证据:当前数值是保守
// 占位(10/5/5/3,保留地板默认关),最终数字应来自真实文件系统上的演练与
// 故障证据,由发行 profile 以选项注入覆盖——本函数只是"未配置时不得无界"
// 的兜底,不是校准结论。
func DefaultSpaceWatermarks() SpaceWatermarks {
	return SpaceWatermarks{
		BytesWatermarkPct:     10,
		InodesWatermarkPct:    5,
		RecoverMarginPct:      5,
		ReservedBytes:         0,
		RecoveryConfirmations: 3,
	}
}

// WithDefaults 用默认集补齐零值字段(部分配置的选项集不得静默关闭某条
// 约束)。注意零值与"显式 0"不可区分:要显式关掉滞回带的 profile 应给足
// 全部字段,而不是依赖零值语义。唯一例外是 ReservedBytes:0 是显式的
// "不保留",从不回填——否则默认集一旦给出非零保留量,显式关掉它的
// profile 会被静默改写(2026-10-07 审查裁决)。
func (w SpaceWatermarks) WithDefaults() SpaceWatermarks {
	d := DefaultSpaceWatermarks()
	if w.BytesWatermarkPct == 0 {
		w.BytesWatermarkPct = d.BytesWatermarkPct
	}
	if w.InodesWatermarkPct == 0 {
		w.InodesWatermarkPct = d.InodesWatermarkPct
	}
	if w.RecoverMarginPct == 0 {
		w.RecoverMarginPct = d.RecoverMarginPct
	}
	if w.RecoveryConfirmations == 0 {
		w.RecoveryConfirmations = d.RecoveryConfirmations
	}
	return w
}

// ObservedMountSpace 是一次挂载的判定输入:装配层从平台观察(hw.Mount 的
// statfs 事实)投影而来,只含判定消费的字段,再无其他。BytesTotal<=0 表示
// 字节轴不可观察;InodesTotal<=0 表示后端不报告 inode 计数——两者都是
// Unknown,不是零,更不是健康。
type ObservedMountSpace struct {
	// BytesAvail 是服务实际可用的字节(f_bavail 投影)。
	BytesAvail int64
	// BytesTotal 是字节轴总数;<=0 即该轴不可观察(0-total 后端≠耗尽)。
	BytesTotal int64
	// InodesFree 是空闲 inode 数(f_ffree;inode 无保留池,它就是可用值)。
	InodesFree int64
	// InodesTotal 是 inode 轴总数;<=0 即后端不报告 inode(不报告≠耗尽)。
	InodesTotal int64
	// IOErrors 是文件系统自挂载以来的错误计数;nil 表示计数不可读或不适
	// 用(Unknown——不填零)。0 是读到的健康事实,正数是确证的 I/O 错误。
	IOErrors *int64
}

// spaceReading 是单轴在滞回判定前的原始读数。CLEAR 在恢复阈值之上;
// IN_BAND 在进入水位与恢复阈值之间(无故障,但也未证明恢复)。
type spaceReading string

const (
	readingBreach  spaceReading = "BREACH"
	readingInBand  spaceReading = "IN_BAND"
	readingClear   spaceReading = "CLEAR"
	readingUnknown spaceReading = "UNKNOWN"
)

// SpaceReading 是单轴对当前观测的原始判定:读数加上机器 reason 与供上屏
// 的人类细节。细节串对同一观测是确定的,收敛轮次不会反复改写。
type SpaceReading struct {
	Reading spaceReading
	Reason  string
	Detail  string
}

// State 把原始读数映射到发布三态(不带滞回——滞回门会结合在册故障细化
// IN_BAND/CLEAR 两态)。
func (r SpaceReading) State() FactState {
	switch r.Reading {
	case readingBreach:
		return FactFalse
	case readingClear, readingInBand:
		return FactTrue
	default:
		return FactUnknown
	}
}

// SpaceFact 是滞回门之后发布的事实。
type SpaceFact struct {
	State  FactState
	Reason string
	Detail string
}

// pctOf 返回 floor(avail*100/total)。走浮点路径:int64 statfs 在超大文件
// 系统上会溢出整数乘法,浮点对任何真实文件系统尺寸都足够精确。
func pctOf(avail, total int64) int {
	if total <= 0 {
		return 0
	}
	return int(float64(avail) / float64(total) * 100)
}

// recoverPct 是以百分比表达的恢复阈值,钳在 100——配置错误的 profile 不
// 能让一条轴永远无法恢复。
func recoverPct(enterPct, marginPct int) int {
	if enterPct+marginPct > 100 {
		return 100
	}
	return enterPct + marginPct
}

// RecoverBytesOf 是滞回带在一个文件系统总数上的字节尺寸(保留地板的退出
// 阈值乘同一条带)。
func (w SpaceWatermarks) RecoverBytesOf(total int64) int64 {
	if w.RecoverMarginPct <= 0 || total <= 0 {
		return 0
	}
	return total * int64(w.RecoverMarginPct) / 100
}

func bytesDetail(avail, total int64, w SpaceWatermarks) string {
	return fmt.Sprintf("%d of %d bytes available (%d%%); enter watermark %d%%, recovery %d%%",
		avail, total, pctOf(avail, total), w.BytesWatermarkPct, recoverPct(w.BytesWatermarkPct, w.RecoverMarginPct))
}

func inodesDetail(free, total int64, w SpaceWatermarks) string {
	return fmt.Sprintf("%d of %d inodes free (%d%%); enter watermark %d%%, recovery %d%%",
		free, total, pctOf(free, total), w.InodesWatermarkPct, recoverPct(w.InodesWatermarkPct, w.RecoverMarginPct))
}

// spaceUnknown 是"该轴无法证明任何一边"的共享 Unknown 读数。
func spaceUnknown(detail string) SpaceReading {
	return SpaceReading{Reading: readingUnknown, Reason: ReasonSpaceUnobserved, Detail: detail}
}

// noMountReading 是挂载集为空时的 Unknown 读数。
func noMountReading() SpaceReading {
	return SpaceReading{Reading: readingUnknown, Reason: ReasonNoObservedMount,
		Detail: "no observed mount belongs to this space"}
}

// ReadBytesAxis 从当前观测判定字节轴。同一空间的每个挂载报告同一
// superblock 数字,第一 breaching 挂载定案(调用方给定的顺序——mountinfo
// 顺序,确定性的);判不了的挂载(BytesTotal<=0)不能证明健康,在无任何
// 确证故障时把轴降为 Unknown——Unknown 只填补事实的缺席,从不覆盖已观测
// 到的事实(确证的 BREACH 保持 False)。
func ReadBytesAxis(mounts []ObservedMountSpace, w SpaceWatermarks) SpaceReading {
	if len(mounts) == 0 {
		return noMountReading()
	}
	breached := false
	missing := false
	worst := spaceUnknown("no usable statfs facts for this space's mounts")
	for _, m := range mounts {
		if m.BytesTotal <= 0 {
			missing = true // 一个判不了的挂载:下面降级
			continue
		}
		avail, total := m.BytesAvail, m.BytesTotal
		enter := pctOf(avail, total) < w.BytesWatermarkPct ||
			(w.ReservedBytes > 0 && avail < w.ReservedBytes)
		exit := pctOf(avail, total) >= recoverPct(w.BytesWatermarkPct, w.RecoverMarginPct) &&
			(w.ReservedBytes == 0 || avail >= w.ReservedBytes+w.RecoverBytesOf(total))
		var r SpaceReading
		switch {
		case enter:
			reason := ReasonBytesWatermarkBreached
			if w.ReservedBytes > 0 && avail < w.ReservedBytes {
				reason = ReasonBytesReservedBreached
			}
			r = SpaceReading{Reading: readingBreach, Reason: reason,
				Detail: fmt.Sprintf("%d of %d bytes available (%d%%); enter watermark %d%%, reserved floor %d, recovery %d%%",
					avail, total, pctOf(avail, total), w.BytesWatermarkPct, w.ReservedBytes, recoverPct(w.BytesWatermarkPct, w.RecoverMarginPct))}
		case exit:
			r = SpaceReading{Reading: readingClear, Reason: ReasonAboveRecoverWatermark, Detail: bytesDetail(avail, total, w)}
		default:
			r = SpaceReading{Reading: readingInBand, Reason: ReasonWithinHysteresisBand, Detail: bytesDetail(avail, total, w)}
		}
		if !breached {
			worst = r
		}
		if r.Reading == readingBreach {
			breached = true
		}
	}
	if breached {
		return worst
	}
	if missing {
		return spaceUnknown("some mounts of this space lack statfs facts")
	}
	return worst
}

// ReadInodesAxis 从当前观测判定 inode 轴——与字节轴同形,但无保留地板
// (inode 没有保留池),因此 inode 单独耗尽在本轴读 False 而字节轴保持
// True,两轴始终可区分。后端不报告 inode 计数(总数 0)不是耗尽:轴降为
// Unknown——"unknown is NOT exhaustion",不可观察≠已降级。
func ReadInodesAxis(mounts []ObservedMountSpace, w SpaceWatermarks) SpaceReading {
	if len(mounts) == 0 {
		return noMountReading()
	}
	breached := false
	missing := false
	worst := spaceUnknown("no usable statfs facts for this space's mounts")
	for _, m := range mounts {
		if m.InodesTotal <= 0 {
			missing = true
			continue
		}
		free, total := m.InodesFree, m.InodesTotal
		enter := pctOf(free, total) < w.InodesWatermarkPct
		exit := pctOf(free, total) >= recoverPct(w.InodesWatermarkPct, w.RecoverMarginPct)
		var r SpaceReading
		switch {
		case enter:
			r = SpaceReading{Reading: readingBreach, Reason: ReasonInodesWatermarkBreached, Detail: inodesDetail(free, total, w)}
		case exit:
			r = SpaceReading{Reading: readingClear, Reason: ReasonAboveRecoverWatermark, Detail: inodesDetail(free, total, w)}
		default:
			r = SpaceReading{Reading: readingInBand, Reason: ReasonWithinHysteresisBand, Detail: inodesDetail(free, total, w)}
		}
		if !breached {
			worst = r
		}
		if r.Reading == readingBreach {
			breached = true
		}
	}
	if breached {
		return worst
	}
	if missing {
		return spaceUnknown("some mounts of this space lack statfs facts")
	}
	return worst
}

// SpaceGate 是单轴的滞回门:BREACH 立即阻断(保护侧快速失败),恢复则要
// 在故障在册后积累 RecoveryConfirmations 次连续 CLEAR 观测——新鲜证据+
// 滞回,从不凭一个好样本解除。streak 活在进程内存:重启即重数,恢复只会
// 更慢、不会更快(fail closed)。
type SpaceGate struct {
	streak int
}

// Apply 把一个原始读数折进门里,返回应发布的事实。wasFalse 报告在册条件
// 当前是否记录着故障(False)——恢复滞回只在故障在册时生效:
//
//   - BREACH → 立即 False,streak 清零;
//   - UNKNOWN → Unknown,streak 清零(未知不是健康样本:"连续正常"要求
//     真实观测到的健康——一次未知观测打断连续计数);
//   - IN_BAND → 故障在册时 False(RecoveryPending);无故障时 True(高于
//     进入水位,没有可恢复的故障);
//   - CLEAR → 无故障时立即 True;故障在册时须确认数连续 CLEAR 攒满才
//     True(攒满之前 RecoveryPending,细节携带当前计数)。
func (g *SpaceGate) Apply(r SpaceReading, wasFalse bool, confirmations int) SpaceFact {
	switch r.Reading {
	case readingBreach:
		g.streak = 0
		return SpaceFact{State: FactFalse, Reason: r.Reason, Detail: r.Detail}
	case readingUnknown:
		g.streak = 0
		return SpaceFact{State: FactUnknown, Reason: r.Reason, Detail: r.Detail}
	case readingInBand:
		g.streak = 0
		if wasFalse {
			return SpaceFact{State: FactFalse, Reason: ReasonRecoveryPending, Detail: r.Detail}
		}
		return SpaceFact{State: FactTrue, Reason: r.Reason, Detail: r.Detail}
	default: // readingClear
		if !wasFalse {
			g.streak = 0
			return SpaceFact{State: FactTrue, Reason: r.Reason, Detail: r.Detail}
		}
		g.streak++
		if g.streak >= confirmations {
			return SpaceFact{State: FactTrue, Reason: r.Reason, Detail: r.Detail}
		}
		return SpaceFact{State: FactFalse, Reason: ReasonRecoveryPending,
			Detail: fmt.Sprintf("%s (%d of %d recovery confirmations)", r.Detail, g.streak, confirmations)}
	}
}

// IOErrorsObserved 报告挂载集是否携带确证的 I/O 错误事实:任何计数被读到
// 且为正的挂载即确证。读不到的计数(nil)是 Unknown——既不确证故障也不
// 解除故障;零是读到的健康事实(自挂载无错误),不是缺席。空集确证不了
// 任何东西。
func IOErrorsObserved(mounts []ObservedMountSpace) bool {
	for _, m := range mounts {
		if m.IOErrors != nil && *m.IOErrors > 0 {
			return true
		}
	}
	return false
}
