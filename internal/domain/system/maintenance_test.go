package system

// 日程宿主验收(naslo-uty.9,§10):三类任务可登记/注销/列表;日程词汇
// 封闭({} / dailyAtUtc,不解释的词 typed 拒绝);slot 数学(只看最近
// 到期、错过最多补 1 次);消费与派发解耦(绝不 success-ack);busy 不
// 烧窗口;NO_HANDLER 消费(确定性配置缺失不每轮空转);重叠禁止(上轮
// 在途不二次派发);资源错峰(同资源每轮一个,轮间轮转);v027 schema
// 契约。全程注入时钟,无 sleep。

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/schedule"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/migrations"
)

func openMaintenanceDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// mtClock 是测试时钟(命名 mt 前缀,与包内其他测试零共享符号)。
type mtClock struct {
	mu  sync.Mutex
	now time.Time
}

func newMTClock() *mtClock {
	return &mtClock{now: time.Date(2026, 10, 5, 4, 0, 0, 0, time.UTC)}
}

func (c *mtClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *mtClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *mtClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

func TestMaintenanceRegisterListUnregister(t *testing.T) {
	ctx := t.Context()
	db := openMaintenanceDB(t)
	ck := newMTClock()

	var tasks []Task
	for i, kind := range []string{KindMaintenance, KindSelftest, KindUpdate} {
		ck.Advance(time.Duration(i) * time.Minute) // 登记序可观察
		task, err := AddTask(ctx, db, ck.Now(), kind, kind+" task", Schedule{DailyAtUTC: "03:00"}, "pool-1")
		if err != nil {
			t.Fatalf("add %s: %v", kind, err)
		}
		if !strings.HasPrefix(task.ID, "mt-") || len(task.ID) != 25 {
			t.Fatalf("minted id = %q, want mt-* with 25 chars", task.ID)
		}
		if task.Kind != kind || task.Name != kind+" task" ||
			task.Schedule.DailyAtUTC != "03:00" || task.ResourceKey != "pool-1" {
			t.Fatalf("task projection lost fields: %+v", task)
		}
		if !task.CreatedAt.Equal(ck.Now()) || !task.UpdatedAt.Equal(ck.Now()) {
			t.Fatalf("times not from injected clock: %+v", task)
		}
		if task.LastScheduledSlot != "" {
			t.Fatalf("fresh task must start unconsumed: %+v", task)
		}
		tasks = append(tasks, task)
	}

	list, err := ListTasks(ctx, db)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("list size = %d, want 3", len(list))
	}
	for i, want := range tasks {
		if list[i].ID != want.ID {
			t.Fatalf("list order: task %d = %s, want %s", i, list[i].ID, want.ID)
		}
	}

	if err := UnregisterTask(ctx, db, tasks[1].ID); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	list, err = ListTasks(ctx, db)
	if err != nil {
		t.Fatalf("list after unregister: %v", err)
	}
	if len(list) != 2 || list[0].ID != tasks[0].ID || list[1].ID != tasks[2].ID {
		t.Fatalf("unregister left: %+v", list)
	}
	if err := UnregisterTask(ctx, db, tasks[1].ID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unregister twice: want NOT_FOUND, got %v", err)
	}
}

func TestAddTaskVocabularyAndShape(t *testing.T) {
	ctx := t.Context()
	db := openMaintenanceDB(t)
	ck := newMTClock()

	badSchedule := Schedule{DailyAtUTC: "25:00"}
	cases := []struct {
		name, kind, sched, resourceKey string
	}{
		{"unknown kind", "REBOOT", "", ""},
		{"lowercase kind", "maintenance", "", ""},
		{"empty name", KindMaintenance, "", ""},
		{"blank name", KindMaintenance, "", ""},
		{"long name", KindMaintenance, "", ""},
		{"control name", KindMaintenance, "", ""},
		{"bad schedule", KindMaintenance, "25:00", ""},
		{"unpadded schedule", KindMaintenance, "9:00", ""},
		{"long resource key", KindMaintenance, "", strings.Repeat("r", 129)},
		{"control resource key", KindMaintenance, "", "pool\n1"},
	}
	for _, tc := range cases {
		name := "n"
		switch tc.name {
		case "long name":
			name = strings.Repeat("n", 129)
		case "control name":
			name = "na\x00me"
		case "blank name":
			name = "   "
		case "empty name":
			name = ""
		}
		sched := tc.sched
		schedule := Schedule{}
		if sched != "" {
			schedule = Schedule{DailyAtUTC: sched}
		}
		if sched == "25:00" {
			schedule = badSchedule
		}
		_, err := AddTask(ctx, db, ck.Now(), tc.kind, name, schedule, tc.resourceKey)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: want SCHEMA_INVALID, got %v", tc.name, err)
		}
	}
	list, err := ListTasks(ctx, db)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("shape refusals wrote rows: %+v", list)
	}
}

func TestParseScheduleVocabulary(t *testing.T) {
	// {} = 手动(零值语义)。
	s, err := ParseSchedule([]byte(`{}`))
	if err != nil || !s.Manual() {
		t.Fatalf("empty object: %v %+v", err, s)
	}
	s, err = ParseSchedule([]byte(`{"dailyAtUtc":"03:30"}`))
	if err != nil || s.DailyAtUTC != "03:30" {
		t.Fatalf("daily word: %v %+v", err, s)
	}
	for _, bad := range []string{
		`null`, `[`, `""`, `3`, `{"dailyAtUtc":"9:00"}`, `{"dailyAtUtc":"24:00"}`,
		`{"dailyAtUtc":"03:60"}`, `{"dailyAtUtc":3}`, `{"daily":"03:00"}`,
		`{"dailyAtUtc":"03:00","extra":1}`,
	} {
		if _, err := ParseSchedule([]byte(bad)); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("word %s: want SCHEMA_INVALID, got %v", bad, err)
		}
	}
}

func TestSlotMath(t *testing.T) {
	sched := Schedule{DailyAtUTC: "03:00"}
	// 未到点:昨天的 slot 是最近到期。
	slot, due := sched.LatestDueSlot(time.Date(2026, 10, 5, 2, 59, 59, 0, time.UTC))
	if !due || slot != "20261004" {
		t.Fatalf("before fire time: slot=%q due=%v, want 20261004 true", slot, due)
	}
	// 到点(含边界):今天的 slot。
	slot, _ = sched.LatestDueSlot(time.Date(2026, 10, 5, 3, 0, 0, 0, time.UTC))
	if slot != "20261005" {
		t.Fatalf("at fire time: slot = %q, want 20261005", slot)
	}
	// 本地时区偏移不改 UTC 墙钟语义。
	east := time.FixedZone("UTC+8", 8*3600)
	slot, _ = sched.LatestDueSlot(time.Date(2026, 10, 5, 10, 59, 0, 0, east)) // 02:59Z
	if slot != "20261004" {
		t.Fatalf("zone-offset input: slot = %q, want 20261004", slot)
	}
	// 手动:永无 slot。
	if _, due := (Schedule{}).LatestDueSlot(time.Now()); due {
		t.Fatal("manual schedule must have no due slots")
	}
	if schedule.SlotOfTime(time.Date(2026, 10, 5, 23, 59, 0, 0, time.UTC)) != "20261005" {
		t.Fatal("SlotOfTime")
	}
	// slotIsWellFormed 读形。
	for _, ok := range []string{"", "20261005", "00000000", "99991231"} {
		if !slotIsWellFormed(ok) {
			t.Errorf("slot %q must be well-formed", ok)
		}
	}
	for _, bad := range []string{"2026100A", "202610", "2026-10-5", " 20261005"} {
		if slotIsWellFormed(bad) {
			t.Errorf("slot %q must be malformed", bad)
		}
	}
}

func TestV027MaintenanceSchemaContract(t *testing.T) {
	var v27 string
	for _, m := range migrations.Chain() {
		if m.Version == 27 {
			v27 = m.SQL
		}
	}
	if v27 == "" {
		t.Fatal("migration v27 not registered")
	}
	for _, col := range []string{"id", "kind", "name", "schedule_json", "resource_key", "last_scheduled_slot", "created_at", "updated_at"} {
		if !strings.Contains(v27, col) {
			t.Errorf("column %q missing from v027 maintenance_tasks DDL", col)
		}
	}

	db := openMaintenanceDB(t)
	ctx := t.Context()
	ts := "1970-01-01T00:00:00.000000000Z"
	valid := func(id string) string {
		return `INSERT INTO maintenance_tasks (id, kind, name, schedule_json, resource_key, last_scheduled_slot, created_at, updated_at) VALUES (` +
			`'` + id + `', 'MAINTENANCE', 'n', '{}', '', '', '` + ts + `', '` + ts + `')`
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, valid("mt-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h"))
		return err
	}); err != nil {
		t.Fatalf("valid task row rejected: %v", err)
	}
	rejections := []struct {
		name string
		sql  string
	}{
		{"id prefix", valid("bad-id0000000000000000")},
		{"id length", valid("mt-short")},
		{"kind vocabulary", `INSERT INTO maintenance_tasks (id, kind, name, created_at, updated_at)
			VALUES ('mt-Ba2Bb3Cc4Dd5Ee6Ff7Gg8h', 'REBOOT', 'n', '` + ts + "', '" + ts + `')`},
		{"empty name", `INSERT INTO maintenance_tasks (id, kind, name, created_at, updated_at)
			VALUES ('mt-Ca2Bb3Cc4Dd5Ee6Ff7Gg8h', 'MAINTENANCE', '', '` + ts + "', '" + ts + `')`},
		{"name over 128", `INSERT INTO maintenance_tasks (id, kind, name, created_at, updated_at)
			VALUES ('mt-Da2Bb3Cc4Dd5Ee6Ff7Gg8h', 'MAINTENANCE', '` + strings.Repeat("n", 129) + `', '` + ts + "', '" + ts + `')`},
		{"schedule not json", `INSERT INTO maintenance_tasks (id, kind, name, schedule_json, created_at, updated_at)
			VALUES ('mt-Ea2Bb3Cc4Dd5Ee6Ff7Gg8h', 'MAINTENANCE', 'n', 'daily', '` + ts + "', '" + ts + `')`},
		{"schedule empty string", `INSERT INTO maintenance_tasks (id, kind, name, schedule_json, created_at, updated_at)
			VALUES ('mt-Fa2Bb3Cc4Dd5Ee6Ff7Gg8h', 'MAINTENANCE', 'n', '', '` + ts + "', '" + ts + `')`},
		{"schedule over 256", `INSERT INTO maintenance_tasks (id, kind, name, schedule_json, created_at, updated_at)
			VALUES ('mt-Ga2Bb3Cc4Dd5Ee6Ff7Gg8h', 'MAINTENANCE', 'n', '["` + strings.Repeat("x", 260) + `"]', '` + ts + "', '" + ts + `')`},
		{"resource key over 128", `INSERT INTO maintenance_tasks (id, kind, name, resource_key, created_at, updated_at)
			VALUES ('mt-Ha2Bb3Cc4Dd5Ee6Ff7Gg8h', 'MAINTENANCE', 'n', '` + strings.Repeat("r", 129) + `', '` + ts + "', '" + ts + `')`},
		{"malformed slot", `INSERT INTO maintenance_tasks (id, kind, name, last_scheduled_slot, created_at, updated_at)
			VALUES ('mt-Ia2Bb3Cc4Dd5Ee6Ff7Gg8h', 'MAINTENANCE', 'n', '2026-10-05', '` + ts + "', '" + ts + `')`},
		{"half slot", `INSERT INTO maintenance_tasks (id, kind, name, last_scheduled_slot, created_at, updated_at)
			VALUES ('mt-Ja2Bb3Cc4Dd5Ee6Ff7Gg8h', 'MAINTENANCE', 'n', '2026100', '` + ts + "', '" + ts + `')`},
		{"time width", `INSERT INTO maintenance_tasks (id, kind, name, created_at, updated_at)
			VALUES ('mt-Ka2Bb3Cc4Dd5Ee6Ff7Gg8h', 'MAINTENANCE', 'n', '2026-10-05', '` + ts + `')`},
	}
	for _, tc := range rejections {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, tc.sql)
			return err
		})
		if err == nil {
			t.Errorf("%s: insert accepted, want DDL rejection", tc.name)
		}
	}
}

// handlerRecorder 记录每个任务被派发的次数与派发时的 slot(读后写:
// 测试只观察派发次数与顺序)。
type handlerRecorder struct {
	mu     sync.Mutex
	calls  []string // "taskID@slot"
	block  chan struct{}
	onCall func(taskID string)
}

func (h *handlerRecorder) count(taskID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, c := range h.calls {
		if strings.HasPrefix(c, taskID+"@") {
			n++
		}
	}
	return n
}

func (h *handlerRecorder) handler(state string) TaskHandler {
	return func(ctx context.Context, task Task) (string, error) {
		h.mu.Lock()
		h.calls = append(h.calls, task.ID+"@"+schedule.SlotOfTime(time.Now()))
		onCall := h.onCall
		h.mu.Unlock()
		if onCall != nil {
			onCall(task.ID)
		}
		if h.block != nil {
			<-h.block
		}
		if state == "busy" {
			return "", errs.E(errs.CodeOperationInProgress, "recorder: busy")
		}
		return state, nil
	}
}

func TestSchedulerFiresDueSlotOnceAndConsumes(t *testing.T) {
	ctx := t.Context()
	db := openMaintenanceDB(t)
	ck := newMTClock()
	rec := &handlerRecorder{}
	sched, err := NewMaintenanceScheduler(db, map[string]TaskHandler{KindMaintenance: rec.handler("ok")},
		MaintenanceSchedulerConfig{}, ck.Now)
	if err != nil {
		t.Fatalf("new scheduler: %v", err)
	}
	// 10-04 12:00 登记(已过当日 03:00 日程)。首轮消费 day-0 窗口
	// (错过最多补 1 次);此后未到点的时刻(10-05 02:00)零派发——
	// 最近到期 slot 20261004 已消费,今天 03:00 未到。
	ck.Set(time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC))
	task, err := AddTask(ctx, db, ck.Now(), KindMaintenance, "nightly", Schedule{DailyAtUTC: "03:00"}, "")
	if err != nil {
		t.Fatalf("add task: %v", err)
	}
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once day0: %v", err)
	}
	list, _ := ListTasks(ctx, db)
	if len(list) != 1 || list[0].LastScheduledSlot != "20261004" {
		t.Fatalf("day0 window not consumed: %+v", list)
	}
	ck.Set(time.Date(2026, 10, 5, 2, 0, 0, 0, time.UTC))
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once before fire: %v", err)
	}
	if rec.count(task.ID) != 1 {
		t.Fatalf("dispatched before fire time: %d", rec.count(task.ID))
	}

	// 过点(day 1 04:00):恰好一次派发 + 消费。
	ck.Set(time.Date(2026, 10, 5, 4, 0, 0, 0, time.UTC))
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once day1: %v", err)
	}
	list, _ = ListTasks(ctx, db)
	if len(list) != 1 || list[0].LastScheduledSlot != "20261005" {
		t.Fatalf("window not consumed: %+v", list)
	}

	// 同日再跑:零派发(同一 slot 至多提交一次,绝不 success-ack 重放)。
	before := rec.count(task.ID)
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once day1 again: %v", err)
	}
	if rec.count(task.ID) != before {
		t.Fatalf("replayed a consumed slot")
	}

	// 次日:新窗口,再派发一次(day-0 补跑 + day1 + day2 = 3 次)。
	ck.Set(time.Date(2026, 10, 6, 4, 0, 0, 0, time.UTC))
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once day2: %v", err)
	}
	if rec.count(task.ID) != 3 {
		t.Fatalf("day2 dispatches = %d, want 3 total", rec.count(task.ID))
	}
}

func TestSchedulerMissedDaysCatchUpOnce(t *testing.T) {
	ctx := t.Context()
	db := openMaintenanceDB(t)
	ck := newMTClock()
	rec := &handlerRecorder{}
	sched, _ := NewMaintenanceScheduler(db, map[string]TaskHandler{KindSelftest: rec.handler("ok")},
		MaintenanceSchedulerConfig{}, ck.Now)
	task, err := AddTask(ctx, db, ck.Now(), KindSelftest, "smart weekly", Schedule{DailyAtUTC: "03:00"}, "")
	if err != nil {
		t.Fatalf("add task: %v", err)
	}
	// 停机一周(10-05 04:00 → 10-12 04:00):错过的 7 个窗口最多补 1 次
	// ——只消费最新到期 slot,不回放积压。
	ck.Set(time.Date(2026, 10, 12, 4, 0, 0, 0, time.UTC))
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once after outage: %v", err)
	}
	if n := rec.count(task.ID); n != 1 {
		t.Fatalf("catch-up dispatched %d times, want exactly 1", n)
	}
	list, _ := ListTasks(ctx, db)
	if list[0].LastScheduledSlot != "20261012" {
		t.Fatalf("consumed slot = %q, want 20261012 (latest due only)", list[0].LastScheduledSlot)
	}
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if n := rec.count(task.ID); n != 1 {
		t.Fatalf("backlog replayed: dispatches = %d", n)
	}
}

func TestSchedulerBusyDefersWindow(t *testing.T) {
	ctx := t.Context()
	db := openMaintenanceDB(t)
	ck := newMTClock()
	ck.Set(time.Date(2026, 10, 5, 4, 0, 0, 0, time.UTC))
	rec := &handlerRecorder{}
	sched, _ := NewMaintenanceScheduler(db, map[string]TaskHandler{KindMaintenance: rec.handler("busy")},
		MaintenanceSchedulerConfig{}, ck.Now)
	task, err := AddTask(ctx, db, ck.Now(), KindMaintenance, "fsck", Schedule{DailyAtUTC: "03:00"}, "")
	if err != nil {
		t.Fatalf("add task: %v", err)
	}

	// busy:派发尝试发生,窗口绝不消费(占用不烧窗口)。
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once: %v", err)
	}
	list, _ := ListTasks(ctx, db)
	if list[0].LastScheduledSlot != "" {
		t.Fatalf("busy consumed the window: %+v", list[0])
	}

	// 下一轮重试(暂时忙碌可在后续检查重试)。
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once 2: %v", err)
	}
	if n := rec.count(task.ID); n != 2 {
		t.Fatalf("busy windows retried: dispatches = %d, want 2", n)
	}

	// 成功派发后消费(运行结果与消费解耦)。
	done := &handlerRecorder{}
	sched2, _ := NewMaintenanceScheduler(db, map[string]TaskHandler{KindMaintenance: done.handler("ok")},
		MaintenanceSchedulerConfig{}, ck.Now)
	if err := sched2.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once ok: %v", err)
	}
	list, _ = ListTasks(ctx, db)
	if list[0].LastScheduledSlot != "20261005" {
		t.Fatalf("success did not consume: %+v", list[0])
	}
	if err := sched2.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once after consume: %v", err)
	}
	if n := done.count(task.ID); n != 1 {
		t.Fatalf("re-dispatched after consume: %d", n)
	}
}

func TestSchedulerNoHandlerConsumes(t *testing.T) {
	ctx := t.Context()
	db := openMaintenanceDB(t)
	ck := newMTClock()
	ck.Set(time.Date(2026, 10, 5, 4, 0, 0, 0, time.UTC))
	// 注册表没有 SELFTEST:确定性配置缺失,消费窗口并记日志,不每轮
	// 空转(与未注册渠道诚实 EXPIRED 同族)。
	sched, _ := NewMaintenanceScheduler(db, map[string]TaskHandler{},
		MaintenanceSchedulerConfig{}, ck.Now)
	if _, err := AddTask(ctx, db, ck.Now(), KindSelftest, "smart weekly", Schedule{DailyAtUTC: "03:00"}, ""); err != nil {
		t.Fatalf("add task: %v", err)
	}
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once: %v", err)
	}
	list, _ := ListTasks(ctx, db)
	if len(list) != 1 || list[0].LastScheduledSlot != "20261005" {
		t.Fatalf("NO_HANDLER must consume the window: %+v", list)
	}
}

func TestSchedulerNoOverlapWhileRunning(t *testing.T) {
	ctx := t.Context()
	db := openMaintenanceDB(t)
	ck := newMTClock()
	ck.Set(time.Date(2026, 10, 5, 4, 0, 0, 0, time.UTC))
	rec := &handlerRecorder{block: make(chan struct{})}
	sched, _ := NewMaintenanceScheduler(db, map[string]TaskHandler{KindMaintenance: rec.handler("ok")},
		MaintenanceSchedulerConfig{}, ck.Now)
	task, err := AddTask(ctx, db, ck.Now(), KindMaintenance, "long fsck", Schedule{DailyAtUTC: "03:00"}, "")
	if err != nil {
		t.Fatalf("add task: %v", err)
	}

	// 上轮 handler 挂起(模拟长任务):同任务同 slot 绝不二次派发。
	first := make(chan struct{})
	go func() {
		defer close(first)
		if err := sched.RunOnce(ctx, ck.Now()); err != nil {
			t.Errorf("blocked run once: %v", err)
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for rec.count(task.ID) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("first dispatch never happened")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// 第二轮从旁路直驱:任务在途 → 让开(窗口未消费,不重叠)。
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("concurrent run once: %v", err)
	}
	if n := rec.count(task.ID); n != 1 {
		t.Fatalf("overlap: dispatches = %d while first pass runs, want 1", n)
	}
	close(rec.block)
	<-first
	// 上轮结束后:窗口被消费,后续轮不再派发同一 slot。
	list, _ := ListTasks(ctx, db)
	if list[0].LastScheduledSlot != "20261005" {
		t.Fatalf("window not consumed after pass completed: %+v", list[0])
	}
}

func TestSchedulerStaggersSameResource(t *testing.T) {
	ctx := t.Context()
	db := openMaintenanceDB(t)
	ck := newMTClock()
	ck.Set(time.Date(2026, 10, 5, 4, 0, 0, 0, time.UTC))
	rec := &handlerRecorder{}
	sched, _ := NewMaintenanceScheduler(db, map[string]TaskHandler{KindMaintenance: rec.handler("ok")},
		MaintenanceSchedulerConfig{}, ck.Now)
	// 同资源两任务(登记序 A → B,created_at 递增)+ 一个无资源键任务
	// + 独立资源任务,全部到期。
	a, err := AddTask(ctx, db, ck.Now(), KindMaintenance, "a", Schedule{DailyAtUTC: "03:00"}, "pool-1")
	if err != nil {
		t.Fatalf("add a: %v", err)
	}
	ck.Advance(time.Minute)
	b, err := AddTask(ctx, db, ck.Now(), KindMaintenance, "b", Schedule{DailyAtUTC: "03:00"}, "pool-1")
	if err != nil {
		t.Fatalf("add b: %v", err)
	}
	ck.Advance(time.Minute)
	c, err := AddTask(ctx, db, ck.Now(), KindMaintenance, "c", Schedule{DailyAtUTC: "03:00"}, "")
	if err != nil {
		t.Fatalf("add c: %v", err)
	}
	ck.Advance(time.Minute)
	d, err := AddTask(ctx, db, ck.Now(), KindMaintenance, "d", Schedule{DailyAtUTC: "03:00"}, "pool-2")
	if err != nil {
		t.Fatalf("add d: %v", err)
	}
	ck.Advance(8 * time.Hour) // 过 03:00 日程点(10-05 12:00)

	// 第一轮:pool-1 只派发登记序第一个 A;无键与独立键照常派发。
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once 1: %v", err)
	}
	if n := rec.count(a.ID); n != 1 {
		t.Fatalf("A dispatches = %d, want 1", n)
	}
	if n := rec.count(b.ID); n != 0 {
		t.Fatalf("B dispatched in pass 1, want 0 (staggered behind A on pool-1)")
	}
	if n := rec.count(c.ID); n != 1 {
		t.Fatalf("C (no resource key) dispatches = %d, want 1", n)
	}
	if n := rec.count(d.ID); n != 1 {
		t.Fatalf("D (distinct key) dispatches = %d, want 1", n)
	}

	// 第二轮(同 slot:A 已消费,B 轮到):错峰是轮间轮转,不丢窗口。
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once 2: %v", err)
	}
	if n := rec.count(b.ID); n != 1 {
		t.Fatalf("B dispatches = %d, want 1 (stagger yields next pass)", n)
	}
	if n := rec.count(a.ID); n != 1 {
		t.Fatalf("A re-dispatched: %d", n)
	}
}

func TestSchedulerConstructionFailClosed(t *testing.T) {
	handlers := map[string]TaskHandler{KindMaintenance: func(context.Context, Task) (string, error) { return "ok", nil }}
	if _, err := NewMaintenanceScheduler(nil, handlers, MaintenanceSchedulerConfig{}, nil); err == nil {
		t.Error("nil db must fail construction")
	}
	db := openMaintenanceDB(t)
	if _, err := NewMaintenanceScheduler(db, nil, MaintenanceSchedulerConfig{}, nil); err == nil {
		t.Error("nil handler registry must fail construction")
	}
	if _, err := NewMaintenanceScheduler(db, map[string]TaskHandler{"REBOOT": handlers[KindMaintenance]},
		MaintenanceSchedulerConfig{}, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("out-of-vocabulary handler kind: want SCHEMA_INVALID, got %v", err)
	}
	// 空 map = 合法的「无领域接线」(NO_HANDLER 消费路径),生产 v1 现状。
	if _, err := NewMaintenanceScheduler(db, map[string]TaskHandler{}, MaintenanceSchedulerConfig{}, nil); err != nil {
		t.Errorf("empty handler registry: %v", err)
	}
}

func TestSchedulerLoopStartStop(t *testing.T) {
	ctx := t.Context()
	db := openMaintenanceDB(t)
	ck := newMTClock()
	ck.Set(time.Date(2026, 10, 5, 4, 0, 0, 0, time.UTC))
	rec := &handlerRecorder{}
	sched, err := NewMaintenanceScheduler(db, map[string]TaskHandler{KindUpdate: rec.handler("ok")},
		MaintenanceSchedulerConfig{PollInterval: 10 * time.Millisecond}, ck.Now)
	if err != nil {
		t.Fatalf("new scheduler: %v", err)
	}
	task, err := AddTask(ctx, db, ck.Now(), KindUpdate, "pkg refresh", Schedule{DailyAtUTC: "03:00"}, "")
	if err != nil {
		t.Fatalf("add task: %v", err)
	}
	consumed := make(chan string, 4)
	sched.onSlotConsumed = func(id, slot string, ok bool) {
		if ok {
			consumed <- id + "@" + slot
		}
	}
	if err := sched.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	select {
	case got := <-consumed:
		if got != task.ID+"@20261005" {
			t.Fatalf("consumed signal = %q, want %s@20261005", got, task.ID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("loop never consumed the due slot")
	}
	if err := sched.Start(ctx); err == nil {
		t.Fatal("double start must be refused")
	}
	sched.Stop()
	if n := rec.count(task.ID); n != 1 {
		t.Fatalf("dispatches = %d, want exactly 1 (消费后同一 slot 不重放)", n)
	}
}
