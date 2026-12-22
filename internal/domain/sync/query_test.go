package sync

// query_test.go — 任务列表只读查询面钉测(naslo-0t4.5.2):keyset 分页的
// 新→旧序与续页锚(不跳行、不重放、穷尽边界)、limit/锚形状 typed 拒绝、
// 状态投影以现有表为源(在途 run 状态、OPEN 冲突计数;终态 run 与
// RESOLVED 冲突不冒充)、日程词与消费事实投影、坏 spec 行 typed INTERNAL
// (读面不跳坏行——原则 5)。
//
// 真实控制库(testutil 基线克隆)之上验证:行形状、定宽时间与 CHECK 都
// 是迁移的真 DDL,不另立 schema。

import (
	"context"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

type queryFixture struct {
	t     *testing.T
	db    *sqlite.DB
	store *Store
}

func newQueryFixture(t *testing.T) *queryFixture {
	t.Helper()
	db := testutil.OpenControlClone(t)
	return &queryFixture{t: t, db: db, store: NewStore(db)}
}

// createJob 经域内准入创建任务(name 进 uid;schedule 词可带)。
func (f *queryFixture) createJob(name string, schedule Schedule) string {
	f.t.Helper()
	store := NewStore(f.db)
	job, err := store.CreateJob(context.Background(), "syncjob-"+name, Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: "src-" + name},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "dst-" + name},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
		Schedule:       schedule,
	})
	if err != nil {
		f.t.Fatalf("create job %s: %v", name, err)
	}
	return job.UID
}

// backdate 把任务行的 created_at/updated_at 拨到确定时刻(CHECK length=30
// 由 jsonx.FormatTime 满足),使 keyset 序确定可断言。
func (f *queryFixture) backdate(uid string, at time.Time) {
	f.t.Helper()
	stamp := jsonx.FormatTime(at)
	err := f.db.Mutate(context.Background(), func(tx sqlTx) error {
		_, err := tx.Exec(`UPDATE sync_jobs SET created_at = ?, updated_at = ? WHERE uid = ?`,
			stamp, stamp, uid)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *queryFixture) mustList(q JobListQuery) []JobSummary {
	f.t.Helper()
	jobs, _, err := f.store.ListJobs(context.Background(), q)
	if err != nil {
		f.t.Fatalf("ListJobs: %v", err)
	}
	return jobs
}

// insertRun 直插一行 run(状态投影的注入面;真 DDL CHECK 之内)。
func (f *queryFixture) insertRun(uid, jobUID, state string, at time.Time) {
	f.t.Helper()
	err := f.db.Mutate(context.Background(), func(tx sqlTx) error {
		return insertRunTx(tx, RunRow{
			UID: uid, JobUID: jobUID, State: state,
			CreatedAt: at, UpdatedAt: at,
		})
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *queryFixture) insertConflict(uid, jobUID, pathKey string, at time.Time) {
	f.t.Helper()
	err := f.db.Mutate(context.Background(), func(tx sqlTx) error {
		return insertConflictTx(tx, ConflictRow{
			UID: uid, JobUID: jobUID, PathKey: pathKey, State: "OPEN",
			CreatedAt: at,
		})
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

// resolveConflict 把一条 OPEN 冲突翻 RESOLVED(RESOLVED 是账本历史,
// 状态投影不得计数)。
func (f *queryFixture) resolveConflict(uid string) {
	f.t.Helper()
	err := f.db.Mutate(context.Background(), func(tx sqlTx) error {
		_, err := tx.Exec(`UPDATE sync_conflicts SET state = 'RESOLVED' WHERE uid = ?`, uid)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

// mustRefused 断言 typed 拒绝且词面吻合。
func mustRefused(t *testing.T, err error, want errs.Code) {
	t.Helper()
	if err == nil {
		t.Fatal("want typed refusal, got nil")
	}
	if !errs.Is(err, want) {
		t.Fatalf("refusal = %v, want code %v", err, want)
	}
}

// TestListJobsEmpty 钉空库诚实空页:jobs 是空集不是 nil,complete 钉穷尽。
func TestListJobsEmpty(t *testing.T) {
	f := newQueryFixture(t)
	jobs, hasMore, err := f.store.ListJobs(context.Background(), JobListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if hasMore || len(jobs) != 0 || jobs == nil {
		t.Fatalf("empty page = (%v, hasMore=%v), want empty non-nil complete", jobs, hasMore)
	}
}

// TestListJobsKeysetOrderAndAnchors 钉 keyset 分页:(created_at,uid) 新→旧、
// 续页锚严格更旧、翻页不跳行不重放、穷尽页 hasMore=false。
func TestListJobsKeysetOrderAndAnchors(t *testing.T) {
	f := newQueryFixture(t)
	base := time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)
	ja := f.createJob("a", Schedule{})
	f.backdate(ja, base)
	jb := f.createJob("b", Schedule{})
	f.backdate(jb, base.Add(time.Hour))
	jc := f.createJob("c", Schedule{})
	f.backdate(jc, base.Add(2*time.Hour))

	// 第一页(limit=2):最新两行,hasMore=true,锚 = 本页最后一行。
	p1 := f.mustList(JobListQuery{Limit: 2})
	if len(p1) != 2 {
		t.Fatalf("page1 size = %d, want 2", len(p1))
	}
	if p1[0].UID != jc || p1[1].UID != jb {
		t.Fatalf("page1 order = [%s %s], want newest first [%s %s]", p1[0].UID, p1[1].UID, jc, jb)
	}
	if p1[0].CreatedAt != "2026-10-05T10:00:00.000000000Z" {
		t.Fatalf("created_at = %q, want canonical fixed-width value", p1[0].CreatedAt)
	}

	// 第二页:锚 = 第一页最后一行的 (CreatedAt, UID);严格更旧,穷尽。
	p2, hasMore2, err := f.store.ListJobs(context.Background(), JobListQuery{
		Limit:          2,
		AfterCreatedAt: p1[1].CreatedAt,
		AfterUID:       p1[1].UID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if hasMore2 {
		t.Fatalf("page2 hasMore = true, want exhausted")
	}
	if len(p2) != 1 || p2[0].UID != ja {
		t.Fatalf("page2 = %+v, want exactly [%s]", p2, ja)
	}
	if p2[0].CreatedAt >= p1[1].CreatedAt {
		t.Fatalf("page2 row is not strictly older than the anchor: %s >= %s", p2[0].CreatedAt, p1[1].CreatedAt)
	}

	// 锚行自身不重放(同刻同锚再翻页:更旧谓词把锚行排除)。
	p2b, hasMore2b, err := f.store.ListJobs(context.Background(), JobListQuery{
		Limit:          2,
		AfterCreatedAt: p1[1].CreatedAt,
		AfterUID:       p1[1].UID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if hasMore2b || len(p2b) != 1 || p2b[0].UID != ja {
		t.Fatalf("anchor replay guard = (%v, hasMore=%v)", p2b, hasMore2b)
	}
}

// TestListJobsStatusProjection 钉状态投影以现有表为源:在途 run 状态词、
// OPEN 冲突计数;终态 run 与 RESOLVED 冲突不冒充;未消费 slot / 手动日程
// 如实缺席。
func TestListJobsStatusProjection(t *testing.T) {
	f := newQueryFixture(t)
	base := time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)

	// job-busy:在途 run(APPLYING)+ 两条 OPEN 冲突 + 日程已消费一窗。
	busy := f.createJob("busy", Schedule{DailyAtUTC: "03:30"})
	f.backdate(busy, base)
	f.insertRun("run-busy-1", busy, RunApplying, base)
	f.insertConflict("cfl-1", busy, "docs/a.txt", base)
	f.insertConflict("cfl-2", busy, "docs/b.txt", base)
	if _, err := consumeJobSlot(context.Background(), f.db, busy, "20261005"); err != nil {
		t.Fatal(err)
	}

	// job-done:只有终态 run(COMPLETED)与一条已决议冲突 → 投影零值。
	done := f.createJob("done", Schedule{})
	f.backdate(done, base.Add(time.Hour))
	f.insertRun("run-done-1", done, RunCompleted, base.Add(time.Hour))
	f.insertConflict("cfl-3", done, "docs/c.txt", base.Add(time.Hour))
	f.resolveConflict("cfl-3")

	jobs := f.mustList(JobListQuery{})
	if len(jobs) != 2 {
		t.Fatalf("jobs = %d, want 2", len(jobs))
	}
	byUID := map[string]JobSummary{}
	for _, j := range jobs {
		byUID[j.UID] = j
	}
	busyRow := byUID[busy]
	if busyRow.ActiveRunState != RunApplying {
		t.Fatalf("busy ActiveRunState = %q, want %q", busyRow.ActiveRunState, RunApplying)
	}
	if busyRow.OpenConflicts != 2 {
		t.Fatalf("busy OpenConflicts = %d, want 2", busyRow.OpenConflicts)
	}
	if busyRow.Schedule.DailyAtUTC != "03:30" {
		t.Fatalf("busy DailyAtUTC = %q, want 03:30", busyRow.Schedule.DailyAtUTC)
	}
	if busyRow.LastScheduledSlot != "20261005" {
		t.Fatalf("busy LastScheduledSlot = %q, want 20261005", busyRow.LastScheduledSlot)
	}
	if busyRow.Direction != DirectionONE_WAY || busyRow.ConflictPolicy != ConflictFAIL ||
		busyRow.DeletePolicy != DeleteKEEP_REMOTE || busyRow.FilterRevision != 1 {
		t.Fatalf("busy spec projection = %+v", busyRow)
	}
	doneRow := byUID[done]
	if doneRow.ActiveRunState != "" {
		t.Fatalf("done ActiveRunState = %q, want empty (terminal run is not an in-flight run)", doneRow.ActiveRunState)
	}
	if doneRow.OpenConflicts != 0 {
		t.Fatalf("done OpenConflicts = %d, want 0 (RESOLVED rows are ledger history)", doneRow.OpenConflicts)
	}
	if doneRow.Schedule.DailyAtUTC != "" || doneRow.LastScheduledSlot != "" {
		t.Fatalf("done schedule projection = (%q, %q), want both absent (manual, never consumed)",
			doneRow.Schedule.DailyAtUTC, doneRow.LastScheduledSlot)
	}
}

// TestListJobsValidation 钉形状校验单点在本域:页大小越界、单边锚、
// 非 canonical 锚时间,全部 typed SCHEMA_INVALID。
func TestListJobsValidation(t *testing.T) {
	f := newQueryFixture(t)
	f.createJob("a", Schedule{})

	for _, tc := range []struct {
		name string
		q    JobListQuery
	}{
		{"limit negative", JobListQuery{Limit: -1}},
		{"limit above max", JobListQuery{Limit: ListMaxLimit + 1}},
		{"one-sided anchor (time only)", JobListQuery{AfterCreatedAt: "2026-10-05T08:00:00.000000000Z"}},
		{"one-sided anchor (uid only)", JobListQuery{AfterUID: "syncjob-a"}},
		{"anchor time not canonical", JobListQuery{AfterCreatedAt: "not-a-time", AfterUID: "syncjob-a"}},
	} {
		_, _, err := f.store.ListJobs(context.Background(), tc.q)
		mustRefused(t, err, errs.CodeSchemaInvalid)
	}

	// 边界值放行:limit=1 与 limit=ListMaxLimit 都是合法页大小。
	if _, _, err := f.store.ListJobs(context.Background(), JobListQuery{Limit: 1}); err != nil {
		t.Fatalf("limit=1: %v", err)
	}
	if _, _, err := f.store.ListJobs(context.Background(), JobListQuery{Limit: ListMaxLimit}); err != nil {
		t.Fatalf("limit=max: %v", err)
	}
}

// createJobRefs 经域内准入创建任务,端点空间引用由调用方指定(主体
// 可见性过滤腿的材料,naslo-awqh)。
func (f *queryFixture) createJobRefs(name, srcSpace, dstSpace string) string {
	f.t.Helper()
	job, err := NewStore(f.db).CreateJob(context.Background(), "syncjob-"+name, Spec{
		Source:         EndpointRef{StorageUID: srcSpace, Scope: "src-" + name},
		Destination:    EndpointRef{StorageUID: dstSpace, Scope: "dst-" + name},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if err != nil {
		f.t.Fatalf("create job %s: %v", name, err)
	}
	return job.UID
}

// TestListJobsVisibleSpacesFilter 钉主体可见空间过滤(naslo-awqh):
// nil = 不过滤(部署级读者);任务双侧空间都可见才可见(单侧不算);
// 空集 = 诚实空页;过滤腿的分页契约对可见集成立(limit 可见行 + 对可
// 见集的 hasMore,续页锚不跳不重放)。
func TestListJobsVisibleSpacesFilter(t *testing.T) {
	f := newQueryFixture(t)
	base := time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)
	// aa:srcA→dstA(主体可见);bb:srcA→dstB(只单侧可见);cc:srcB→dstB
	// (不可见);dd:srcA→dstA(可见,更旧)。
	aa := f.createJobRefs("aa", "srcA", "dstA")
	f.backdate(aa, base)
	bb := f.createJobRefs("bb", "srcA", "dstB")
	f.backdate(bb, base.Add(time.Hour))
	cc := f.createJobRefs("cc", "srcB", "dstB")
	f.backdate(cc, base.Add(2*time.Hour))
	dd := f.createJobRefs("dd", "srcA", "dstA")
	f.backdate(dd, base.Add(-time.Hour))

	both := map[string]struct{}{"srcA": {}, "dstA": {}}
	oneSided := map[string]struct{}{"srcA": {}, "dstB": {}}

	// nil = 不过滤:全部 4 行(部署级读者的既有形状零漂移)。
	if got := f.mustList(JobListQuery{}); len(got) != 4 {
		t.Fatalf("unfiltered page = %d rows, want 4", len(got))
	}

	// 双侧可见:{aa, dd}(bb 只单侧,cc 全不可见),新→旧。
	visible := f.mustList(JobListQuery{VisibleSpaces: both})
	if len(visible) != 2 || visible[0].UID != aa || visible[1].UID != dd {
		t.Fatalf("both-sided page = %+v, want [%s %s]", visible, aa, dd)
	}

	// 单侧集同理:bb 对持有 (srcA,dstB) 的主体双侧可见。
	onePage := f.mustList(JobListQuery{VisibleSpaces: oneSided})
	if len(onePage) != 1 || onePage[0].UID != bb {
		t.Fatalf("one-sided-set page = %+v, want exactly [%s]", onePage, bb)
	}

	// 空集 = 诚实空页(空集不是 nil:无可见空间的主体)。
	empty := f.mustList(JobListQuery{VisibleSpaces: map[string]struct{}{}})
	if len(empty) != 0 || empty == nil {
		t.Fatalf("empty visible set page = %+v, want empty non-nil", empty)
	}

	// 过滤腿分页(limit=1):页 1 = aa(最新可见行),hasMore=true;
	// 续页锚 = aa 的 (CreatedAt,UID);页 2 = dd,穷尽——不可见行(bb/cc)
	// 不数页、不占锚,页大小契约对可见集成立。
	p1, hasMore1, err := f.store.ListJobs(context.Background(), JobListQuery{
		Limit: 1, VisibleSpaces: both})
	if err != nil {
		t.Fatal(err)
	}
	if !hasMore1 || len(p1) != 1 || p1[0].UID != aa {
		t.Fatalf("filtered page1 = (%+v, hasMore=%v), want [aa] with hasMore", p1, hasMore1)
	}
	p2, hasMore2, err := f.store.ListJobs(context.Background(), JobListQuery{
		Limit: 1, VisibleSpaces: both,
		AfterCreatedAt: p1[0].CreatedAt, AfterUID: p1[0].UID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if hasMore2 || len(p2) != 1 || p2[0].UID != dd {
		t.Fatalf("filtered page2 = (%+v, hasMore=%v), want [dd] exhausted", p2, hasMore2)
	}
}

// TestListJobsUnreadableSpecTyped 钉坏行诚实拒绝:spec_json 是合法 JSON
// 但不是 Spec 形状 → typed INTERNAL(带 job 定位),整页拒绝,绝不静默
// 跳行(原则 5;调度循环的跳行是它自己的存活纪律,不适用于读面)。
func TestListJobsUnreadableSpecTyped(t *testing.T) {
	f := newQueryFixture(t)
	uid := f.createJob("bad", Schedule{})
	err := f.db.Mutate(context.Background(), func(tx sqlTx) error {
		_, err := tx.Exec(`UPDATE sync_jobs SET spec_json = '[1,2,3]' WHERE uid = ?`, uid)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = f.store.ListJobs(context.Background(), JobListQuery{})
	if err == nil {
		t.Fatal("unreadable spec row must fail the page, got nil")
	}
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("refusal = %v, want typed INTERNAL", err)
	}
}
