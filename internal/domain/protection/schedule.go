package protection

// schedule.go — Backup Task 的日程词汇接线(naslo-lrj.2,
// architecture.md §8.1"Backup Task 直接保存 Source、Target、Schedule、
// Retention" + §11"内部日程……只触发明确任务;不管理任意 shell cron、
// 不回放无限积压")。
//
// 词汇与 slot 数学已按 architecture.md §14「调度仅按实际重复提取计算」
// 提取到 internal/schedule(naslo-2p7;本域是这份数学的第一次落地,审计
// 出处 docs/audit/nexora/reports/sync.md「schedule.go 日程解析 + slot
// 数学 → reuse;唯一 slot/最多补 1 次」、docs/lessons/operations.md §5,
// 词形与形状见该包文档注释)。
//
// 本域保留的是域准入与消费语义,不随提取走:
//
//   - Backup Task 的日程以 JSON 文档持久化(task.go),ParseSchedule 是
//     唯一解释点:封闭词汇,域对象名词("backup schedule")留在拒绝文本
//     里——存储词必须能被解释,不解释的词 typed 拒绝而不是存下忽略。
//   - 消费判定是单调 CAS(last_scheduled_slot < slot),消费后调度循环
//     持有界轮询盯下一 slot,绝不 success-ack(operations.md §5 J5/P0-13:
//     裸成功=调度退化成反熵扫描的副产物),循环在 service.go。
//
// Schedule 是共享词汇类型的别名:方法集(Validate/Manual/LatestDueSlot)
// 随别名带入,域内调用点与既有测试零改动。

import (
	"bytes"

	"naslo/internal/schedule"
)

// isObjectDoc reports whether raw is a JSON object document (`null` and
// arrays decode silently into structs — the gate refuses them before the
// decode, so the stored word can never be "explained away")。同一谓词
// 服务本包第二个封闭词汇解释点 ParseRetention(retention.go)——保留
// 词汇是域准入语义,不随 slot 数学进共享包。
func isObjectDoc(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

// MaxScheduleJSON bounds the stored schedule document: the vocabulary is
// one optional key, so anything past this budget is not a schedule.
const MaxScheduleJSON = schedule.MaxStoredJSON

// Schedule is the executable schedule vocabulary of a Backup Task. The
// zero value is the manual-only schedule: it never self-schedules.
type Schedule = schedule.Schedule

// ParseSchedule decodes and validates a stored schedule document. The
// vocabulary is closed: unknown fields, null and non-object documents are
// typed SCHEMA_INVALID refusals ("只存能解释的词汇" — a stored word the
// scheduler cannot explain is a silent skip waiting to happen).
func ParseSchedule(raw []byte) (Schedule, error) {
	return schedule.ParseStored(raw, "backup schedule")
}

// slotIsWellFormed reports whether s is an 8-digit slot date (the stored
// last_scheduled_slot vocabulary; "" = never consumed)。
func slotIsWellFormed(s string) bool { return schedule.SlotIsWellFormed(s) }
