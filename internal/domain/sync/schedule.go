package sync

// schedule.go — Sync Job 的日程词汇接线(naslo-beq「S2 slot 制」)。
//
// 词汇与 slot 数学已按 architecture.md §14「调度仅按实际重复提取计算」
// 提取到 internal/schedule(naslo-2p7;先例次序 protection lrj.2 → 本域
// beq → system uty.9,同一份数学第三次落地)。数学形状与审计出处见该包
// 文档注释(docs/audit/nexora/reports/sync.md「唯一 slot/最多补 1 次」)。
//
// 本域保留的是域准入与消费语义,不随提取走:
//
//   - 词汇在类型层封闭(Spec.Schedule 字段,vocab.go):不解释的词在准入
//     (mvpSpecRefusal)typed 拒绝,而不是存下忽略——S2 事故的根因就是
//     「schedule 存了但不解释」,闸在入口。
//   - 消费判定是单调 CAS(last_scheduled_slot < slot,见 selfschedule.go
//     consumeJobSlot);消费后调度循环持有界轮询盯下一 slot,绝不
//     success-ack(审计故障 4:「窗口消费后 success-ack 删队列行,调度
//     退化成 5 分钟反熵扫描驱动」)。
//
// Schedule 是共享词汇类型的别名:方法集(Validate/Manual/LatestDueSlot)
// 随别名带入,域内调用点与既有测试零改动。

import (
	"naslo/internal/schedule"
)

// Schedule is the executable schedule vocabulary of a Sync Job. The zero
// value is the manual-only schedule: it never self-schedules(零值=手动,
// 存量行 spec_json 无 schedule 键读回即手动——旧数据不需要迁移)。
type Schedule = schedule.Schedule

// SlotLayout is the UTC-date slot encoding: fixed width, lexicographic
// order equals chronological order(与持久化时间戳同一 TEXT 列纪律)。
const SlotLayout = schedule.SlotLayout

// slotIsWellFormed reports whether s is an 8-digit slot date(存储的
// last_scheduled_slot 词汇;"" = 从未消费)。与 v021 迁移的 CHECK 同一
// 词形,读回时复验——畸形存储词绝不冒充消费事实。
func slotIsWellFormed(s string) bool { return schedule.SlotIsWellFormed(s) }
