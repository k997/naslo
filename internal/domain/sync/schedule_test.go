package sync

// schedule_test.go — 日程词汇与 slot 数学钉测(naslo-beq)。表驱动:到期/
// 未到期/错过窗口(停机一周恰见一个到期 slot);词汇封闭(解释不了的词
// 拒绝);准入放宽后的组合矩阵。先例:protection/schedule_test.go 同族。

import (
	"context"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

func TestScheduleValidateVocabulary(t *testing.T) {
	valid := []string{
		"",      // manual-only(零值;存量行读回同形)
		"00:00", // midnight UTC
		"23:59", // last minute
		"09:05",
	}
	for _, word := range valid {
		if err := (Schedule{DailyAtUTC: word}).Validate(); err != nil {
			t.Errorf("Validate(%q) = %v, want nil", word, err)
		}
	}
	invalid := map[string]string{
		"0:00":     "unpadded hour",
		"24:00":    "hour out of range",
		"12:60":    "minute out of range",
		"12:00:00": "seconds face",
		"0900":     "no face separator",
		"ab:cd":    "not digits",
	}
	for word, why := range invalid {
		if err := (Schedule{DailyAtUTC: word}).Validate(); err == nil {
			t.Errorf("Validate(%q) accepted (%s)", word, why)
		}
	}
}

func TestScheduleLatestDueSlot(t *testing.T) {
	manual := Schedule{}
	if _, due := manual.LatestDueSlot(time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)); due {
		t.Fatal("manual schedule produced a slot")
	}

	daily := Schedule{DailyAtUTC: "03:00"}
	cases := []struct {
		now  time.Time
		want string
	}{
		// 未到期:今天的点火时刻未到,最近到期 slot 是昨天(且只有这一个)。
		{time.Date(2026, 10, 5, 2, 59, 59, 0, time.UTC), "20261004"},
		// 到期:点火时刻当天 slot 到期。
		{time.Date(2026, 10, 5, 3, 0, 0, 0, time.UTC), "20261005"},
		{time.Date(2026, 10, 5, 23, 59, 0, 0, time.UTC), "20261005"},
		// 零点边界:03:00 的日程在 00:00 看到的最近到期 slot 是前一天。
		{time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), "20261004"},
		// 月/年边界。
		{time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), "20251231"},
		{time.Date(2026, 3, 1, 2, 0, 0, 0, time.UTC), "20260228"},
		// 错过窗口:停机一周后仍恰见一个到期 slot——最多补 1 次,不回放积压。
		{time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC), "20261012"},
	}
	for _, c := range cases {
		got, due := daily.LatestDueSlot(c.now)
		if !due {
			t.Fatalf("daily schedule reported no due slot at %s", c.now)
		}
		if got != c.want {
			t.Errorf("LatestDueSlot(%s) = %s, want %s", c.now, got, c.want)
		}
	}
}

func TestScheduleAdmissionGateIsMonotone(t *testing.T) {
	// 准入闸:last < slot 才准入;消费后同 slot 永不再准入,更旧 slot 永不
	// 出现(错过最多补 1 次)。
	daily := Schedule{DailyAtUTC: "03:00"}
	now := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	slot, _ := daily.LatestDueSlot(now)
	last := ""
	if !(last < slot) {
		t.Fatal("fresh job did not admit its first slot")
	}
	last = slot
	slot2, _ := daily.LatestDueSlot(now.Add(2 * time.Hour))
	if slot2 != slot {
		t.Fatalf("same day produced a second slot %s (want %s)", slot2, slot)
	}
	if last < slot2 {
		t.Fatalf("consumed slot %s re-admitted", slot2)
	}
	nextDay, _ := daily.LatestDueSlot(now.Add(24 * time.Hour))
	if !(last < nextDay) {
		t.Fatalf("next day slot %s did not advance past %s", nextDay, last)
	}
}

func TestSlotIsWellFormed(t *testing.T) {
	for _, s := range []string{"", "20261005"} {
		if !slotIsWellFormed(s) {
			t.Errorf("slotIsWellFormed(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"2026105", "2026-10-05", "20261005 ", "abcdefgh"} {
		if slotIsWellFormed(s) {
			t.Errorf("slotIsWellFormed(%q) = true, want false", s)
		}
	}
}

// TestScheduleWordSurvivesStorageRoundTrip:日程词经 canonical spec_json
// 往返不失真;无 schedule 键的存量行读回 = 手动(零值,永不自排)。
func TestScheduleWordSurvivesStorageRoundTrip(t *testing.T) {
	f := newEngineFixture(t)
	ctx := context.Background()
	store := NewStore(f.db)

	job, err := store.CreateJob(ctx, "job-sched", Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: "docs"},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
		Schedule:       Schedule{DailyAtUTC: "04:30"},
	})
	if err != nil {
		t.Fatalf("create scheduled job: %v", err)
	}
	if job.Schedule.DailyAtUTC != "04:30" {
		t.Fatalf("schedule did not survive admission read-back: %+v", job.Schedule)
	}
	var sj string
	if err := f.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT spec_json FROM sync_jobs WHERE uid = ?`, job.UID).Scan(&sj)
	}); err != nil {
		t.Fatal(err)
	}
	back, err := jobRowOf(job.UID, sj, 1)
	if err != nil {
		t.Fatal(err)
	}
	if back.Schedule != (Schedule{DailyAtUTC: "04:30"}) {
		t.Fatalf("storage round trip changed the schedule: %+v", back.Schedule)
	}

	// 存量形状:spec_json 无 schedule 键 → 零值手动,永不自排。
	legacy, err := jobRowOf("job-legacy", `{"source":{"storageUid":"a"},
		"destination":{"storageUid":"b"},"direction":"ONE_WAY",
		"conflictPolicy":"FAIL","deletePolicy":"KEEP_REMOTE","filterRevision":1}`, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !legacy.Schedule.Manual() {
		t.Fatalf("legacy row decoded as scheduled: %+v", legacy.Schedule)
	}
}

// TestCreateJobScheduleAdmissionMatrix:准入放宽后的组合矩阵——日程词合法
// 化不 legalize 其他未验证组合;坏词 typed UNSUPPORTED。
func TestCreateJobScheduleAdmissionMatrix(t *testing.T) {
	f := newEngineFixture(t)
	ctx := context.Background()
	store := NewStore(f.db)

	base := func(schedule Schedule) Spec {
		return Spec{
			Source:         EndpointRef{StorageUID: "fs-src", Scope: "docs"},
			Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
			Direction:      DirectionONE_WAY,
			ConflictPolicy: ConflictFAIL,
			DeletePolicy:   DeleteKEEP_REMOTE,
			FilterRevision: 1,
			Schedule:       schedule,
		}
	}

	// 放行:手动 {} 与可执行 dailyAtUtc。
	for _, s := range []Schedule{
		{},
		{DailyAtUTC: "03:30"},
		{DailyAtUTC: "23:59"},
	} {
		if _, err := store.CreateJob(ctx, "", base(s)); err != nil {
			t.Fatalf("CreateJob(schedule=%+v): %v", s, err)
		}
	}
	// 拒绝:解释不了的日程词(S2 通道在入口关闭)。
	for word, why := range map[string]string{
		"24:00":    "hour out of range",
		"12:60":    "minute out of range",
		"1:00":     "unpadded",
		"03:00:00": "seconds face",
	} {
		if _, err := store.CreateJob(ctx, "", base(Schedule{DailyAtUTC: word})); !errs.Is(err, errs.CodeUnsupported) {
			t.Fatalf("CreateJob(dailyAtUtc=%q) = %v, want typed UNSUPPORTED (%s)", word, err, why)
		}
	}
	// 日程合法化与方向组合:TWO_WAY 自 naslo-rd6.2 转正后,双向 + 合法
	// 日程照常受理(rd6.1 期此处是关闭钉——转正后改写为放行钉,不留死
	// 词汇;坏日程词的拒绝已由上方矩阵钉死,与方向无关)。
	twoWay := base(Schedule{DailyAtUTC: "03:00"})
	twoWay.Direction = DirectionTWO_WAY
	if _, err := store.CreateJob(ctx, "", twoWay); err != nil {
		t.Fatalf("TWO_WAY with valid schedule must be admitted since rd6.2: %v", err)
	}
}
