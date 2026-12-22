package system

// schedule.go — 维护/自检/升级任务的日程词汇接线(naslo-uty.9,
// architecture.md §10「日程采用 UTC 时间槽……每次只考虑最近到期槽,
// 停机错过最多补最新一轮;同一任务同一日程槽至多提交一次」)。
//
// 词汇与 slot 数学已按 architecture.md §14「调度仅按实际重复提取计算」
// 提取到 internal/schedule(naslo-2p7;先例次序 protection lrj.2 →
// sync beq → 本域 uty.9,同一份数学第三次落地——§10 的"到期判断与去重
// 遵循同一规则"由三域共享的同一份数学统一兑现,词形与形状见该包文档
// 注释)。
//
// 本域保留的是域准入与提交语义,不随提取走:
//
//   - maintenance_tasks 行的日程以 JSON 文档持久化(maintenance.go),
//     ParseSchedule 是唯一解释点:封闭词汇,域对象名词("maintenance
//     schedule")留在拒绝文本里——存储词必须能被解释。
//   - 「同一任务同一日程槽至多提交一次」的单调消费与调度循环在
//     maintenance.go;宿主 timezone 变化不静默改变已保存日程(§10——
//     日程词汇本身就是 UTC 墙钟,由共享数学的 UTC 语义兑现)。
//
// Schedule 是共享词汇类型的别名:方法集(Validate/Manual/LatestDueSlot)
// 随别名带入,域内调用点与既有测试零改动。

import (
	"naslo/internal/schedule"
)

// MaxScheduleJSON bounds the stored schedule document: the vocabulary is
// one optional key, so anything past this budget is not a schedule.
const MaxScheduleJSON = schedule.MaxStoredJSON

// Schedule is the executable schedule vocabulary of a maintenance task.
// The zero value is the manual-only schedule: it never self-schedules.
type Schedule = schedule.Schedule

// ParseSchedule decodes and validates a stored schedule document. The
// vocabulary is closed: unknown fields, null and non-object documents are
// typed SCHEMA_INVALID refusals——存储词必须能被解释。
func ParseSchedule(raw []byte) (Schedule, error) {
	return schedule.ParseStored(raw, "maintenance schedule")
}

// slotIsWellFormed reports whether s is "" (never consumed) or an 8-digit
// slot date(存储消费事实的读回复验,与 v027 CHECK 同一词形:畸形存储
// 词绝不冒充消费事实,也绝不反过来触发补跑)。
func slotIsWellFormed(s string) bool { return schedule.SlotIsWellFormed(s) }
