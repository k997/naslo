// Package schedule 承载三域（protection/sync/system）逐字同形的日程词汇
// 与 slot 数学，按 architecture.md §14「调度仅按实际重复提取计算」在同一
// 份数学第三次落地时提取（naslo-2p7；先例次序 protection lrj.2 →
// sync beq → system uty.9）。
//
// 边界纪律：本包只承载纯数学——词汇解释（Schedule/Validate/ParseStored）
// 与 UTC slot 投影（LatestDueSlot/SlotOfTime/SlotIsWellFormed）。各域的
// 调度循环、消费 CAS（last_scheduled_slot 单调推进）与准入语义（域对象
// 名词、组合闸）留在域内：域间不 import（architecture.md §2），本包不
// 依赖任何业务域，内部依赖仅限 errs/jsonx（其余为标准库）。
//
// 数学形状是旧仓审计钉死的（docs/audit/nexora/reports/sync.md「schedule.go
// 日程解析 + slot 数学 → reuse；唯一 slot/最多补 1 次」、
// docs/lessons/operations.md §5）：
//
//   - 日程只存能解释的词汇：{}（手动，永不自排）或 {"dailyAtUtc":"HH:MM"}。
//     S2 事故的根因就是「schedule 存了但不解释」——每次 reconcile 都 run，
//     任务变成连续同步。词汇在类型层封闭，不解释的词 typed 拒绝，而不是
//     存下忽略。
//   - slot = UTC 日期（"20060102"，定宽，字典序即时间序）：dailyAtUtc
//     每天至多一个 slot，不引入时区/夏令时形态；宿主 timezone 变化不
//     静默改变已保存日程（architecture.md §10——日程词汇本身就是 UTC
//     墙钟）。
//   - 只看「最近一个到期 slot」：LatestDueSlot 只返回 now 之前最近的
//     slot；更旧的 slot 永不出现——错过（停机一周）最多补 1 次，不回放
//     积压。
package schedule

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// SlotLayout is the UTC-date slot encoding: fixed width, lexicographic
// order equals chronological order(与持久化时间戳同一 TEXT 列纪律)。
const SlotLayout = "20060102"

// MaxStoredJSON bounds the stored schedule document: the vocabulary is one
// optional key, so anything past this budget is not a schedule.
const MaxStoredJSON = 256

// Schedule is the executable schedule vocabulary. The zero value is the
// manual-only schedule: it never self-schedules(零值=手动,存量行无
// schedule 键读回即手动——旧数据不需要迁移)。
type Schedule struct {
	// DailyAtUTC is "HH:MM" in UTC; empty means the task is manual-only.
	DailyAtUTC string `json:"dailyAtUtc,omitempty"`
}

// ParseStored decodes and validates a stored schedule document. The
// vocabulary is closed: unknown fields, null and non-object documents are
// typed SCHEMA_INVALID refusals("只存能解释的词汇" — a stored word the
// scheduler cannot explain is a silent skip waiting to happen).
//
// noun names the domain object in the refusal text("backup schedule"/
// "maintenance schedule")：域对象叫什么是域准入词汇，由调用方注入，
// 本包不替域起名。
func ParseStored(raw []byte, noun string) (Schedule, error) {
	if !isObjectDoc(raw) {
		return Schedule{}, errs.E(errs.CodeSchemaInvalid,
			noun+" must be a JSON object ({} or {\"dailyAtUtc\":\"HH:MM\"})")
	}
	var s Schedule
	if err := jsonx.DecodeStrict(raw, &s); err != nil {
		return Schedule{}, errs.E(errs.CodeSchemaInvalid,
			noun+" is outside the executable vocabulary ({} or {\"dailyAtUtc\":\"HH:MM\"})",
			"cause", err.Error())
	}
	if err := s.Validate(); err != nil {
		return Schedule{}, err
	}
	return s, nil
}

// isObjectDoc reports whether raw is a JSON object document (`null` and
// arrays decode silently into structs — the gate refuses them before the
// decode, so the stored word can never be "explained away").
func isObjectDoc(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

// Validate pins the word shapes: DailyAtUTC is either empty or a real UTC
// wall-clock "HH:MM" (00:00–23:59). This is the admission-side executable-
// vocabulary gate(S2 教训:存了不能执行的词=埋一个必然误读的字段)。
func (s Schedule) Validate() error {
	if s.DailyAtUTC == "" {
		return nil
	}
	if _, _, err := parseDailyAt(s.DailyAtUTC); err != nil {
		return err
	}
	return nil
}

// Manual reports whether the schedule never self-schedules.
func (s Schedule) Manual() bool { return s.DailyAtUTC == "" }

// LatestDueSlot returns the most recent slot (UTC date, SlotLayout) whose
// daily fire time is at or before now. Older slots are NEVER returned: only
// the most recent due slot exists for admission, so a backlog of missed days
// replays at most once(错过最多补 1 次,不回放积压)。A manual schedule
// has no slots at all.
func (s Schedule) LatestDueSlot(now time.Time) (string, bool) {
	if s.Manual() {
		return "", false
	}
	hh, mm := parseDailyAtMust(s.DailyAtUTC)
	t := now.UTC()
	today := time.Date(t.Year(), t.Month(), t.Day(), hh, mm, 0, 0, time.UTC)
	if t.Before(today) {
		today = today.AddDate(0, 0, -1) // today's fire time not reached: yesterday's slot is the most recent due one
	}
	return today.Format(SlotLayout), true
}

// SlotOfTime renders one moment's UTC date as a slot value(准入侧从不
// 造 slot;这是测试与交叉核对用的投影)。
func SlotOfTime(t time.Time) string { return t.UTC().Format(SlotLayout) }

// SlotIsWellFormed reports whether s is an 8-digit slot date (the stored
// last_scheduled_slot vocabulary; "" = never consumed, 同样接受)。读回时
// 复验——畸形存储词绝不冒充消费事实，也绝不反过来触发补跑。
func SlotIsWellFormed(s string) bool {
	if s == "" {
		return true
	}
	if len(s) != 8 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// parseDailyAt validates the "HH:MM" word and returns its parts.
func parseDailyAt(v string) (int, int, error) {
	parts := strings.Split(v, ":")
	if len(parts) != 2 {
		return 0, 0, errs.E(errs.CodeSchemaInvalid,
			"dailyAtUtc must be \"HH:MM\" in UTC", "value", v)
	}
	hh, mm := parts[0], parts[1]
	if len(hh) != 2 || len(mm) != 2 {
		return 0, 0, errs.E(errs.CodeSchemaInvalid,
			"dailyAtUtc must be zero-padded \"HH:MM\" in UTC", "value", v)
	}
	// 逐字节 ASCII 数字判定(naslo-y38x):fmt.Sscanf 不要求消费完输入,
	// "1a"/"+1"/" 1"/"0x" 这类非数字词形都能通过 len==2 检查解析成功,
	// 词形闸失效(Sscanf 实测;只存能解释的词形是本词表的准入承诺)。
	if !twoAsciiDigits(hh) {
		return 0, 0, errs.E(errs.CodeSchemaInvalid,
			"dailyAtUtc hour must be two ASCII digits", "value", v)
	}
	if !twoAsciiDigits(mm) {
		return 0, 0, errs.E(errs.CodeSchemaInvalid,
			"dailyAtUtc minute must be two ASCII digits", "value", v)
	}
	h := int(hh[0]-'0')*10 + int(hh[1]-'0')
	m := int(mm[0]-'0')*10 + int(mm[1]-'0')
	if h > 23 {
		return 0, 0, errs.E(errs.CodeSchemaInvalid,
			"dailyAtUtc hour is outside 00–23", "value", v)
	}
	if m > 59 {
		return 0, 0, errs.E(errs.CodeSchemaInvalid,
			"dailyAtUtc minute is outside 00–59", "value", v)
	}
	return h, m, nil
}

// twoAsciiDigits 报告 s 恰为两个 ASCII 数字(0-9)。
func twoAsciiDigits(s string) bool {
	return len(s) == 2 && s[0] >= '0' && s[0] <= '9' && s[1] >= '0' && s[1] <= '9'
}

func parseDailyAtMust(v string) (int, int) {
	h, m, err := parseDailyAt(v)
	if err != nil {
		// Validate runs at every admission and scheduling path; an invalid
		// word here is a programmer bug, never a runtime shape.
		panic(fmt.Sprintf("schedule: word %q passed admission unvalidated: %v", v, err))
	}
	return h, m
}
