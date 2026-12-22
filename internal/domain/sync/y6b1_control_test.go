package sync

// y6b1_control_test.go — 任务手动控制钉测(naslo-y6b1):调度暂停/恢复
// (CAS + 审计)、手动 Run Now(sync.run 持久 Operation,与调度共用引擎)、
// run 读面。暂停停的是调度门: paused 任务不被自调度触发,手动运行仍然
// 可用;恢复只重开调度门,不重新授权任何东西。

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

// controlFixture 是一个带 runner 的引擎夹具(手动 Run Now 走公共
// operation runner,与 files/protection 同族)。
type controlFixture struct {
	*engineFixture
	runner *operation.Runner
}

func newControlFixture(t *testing.T) *controlFixture {
	t.Helper()
	f := newEngineFixture(t)
	r := operation.NewRunner(f.db, nil)
	if err := f.eng.RegisterKinds(r); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	return &controlFixture{engineFixture: f, runner: r}
}

// waitOpTerminal 轮询到操作行终态(成功回 result,其余失败)。
func (f *controlFixture) waitOpTerminal(t *testing.T, uid string) (operation.Operation, error) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		op, err := f.runner.Get(context.Background(), uid)
		if err != nil {
			t.Fatalf("get operation %s: %v", uid, err)
		}
		if op.State.Terminal() || op.State == operation.StateInterrupted {
			return op, nil
		}
		if time.Now().After(deadline) {
			t.Fatalf("operation %s still %s after 15s", uid, op.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSetJobPausedRoundTripAndAudit(t *testing.T) {
	f := newEngineFixture(t)
	store := NewStore(f.db)
	job := f.createJob("pause-audit", "docs", "mirror")
	caller := AuditContext{Source: AuditSourceAPI, ActorID: "usr-admin"}

	paused, err := store.SetJobPaused(context.Background(), job, true, false, caller)
	if err != nil {
		t.Fatalf("pause: %v", err)
	}
	if !paused.Paused {
		t.Fatal("pause did not land on the read-back row")
	}
	// 持久事实:库存行带暂停位(事务外重读)。
	var reloaded JobRow
	if rerr := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		reloaded, err = getJobTx(context.Background(), q, job)
		return err
	}); rerr != nil {
		t.Fatal(rerr)
	}
	if !reloaded.Paused {
		t.Fatal("paused bit did not persist")
	}
	resumed, err := store.SetJobPaused(context.Background(), job, false, true, caller)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if resumed.Paused {
		t.Fatal("resume did not land")
	}

	// 审计两行(pause/resume),actor 与事实对逐字。
	if got := countSyncAudit(t, f, auditActionSyncJobPause, job); got != 1 {
		t.Fatalf("pause audit events = %d, want 1", got)
	}
	if got := countSyncAudit(t, f, auditActionSyncJobResume, job); got != 1 {
		t.Fatalf("resume audit events = %d, want 1", got)
	}
	source, actor, result, raw := readSyncAudit(t, f, auditActionSyncJobPause, job)
	if source != AuditSourceAPI || actor != "usr-admin" || result != auditResultOK {
		t.Fatalf("pause audit source/actor/result = %q/%q/%q", source, actor, result)
	}
	details := decodeSyncAuditDetails(t, raw)
	if details["paused_before"] != "false" || details["paused_after"] != "true" || details["schedule"] == "" {
		t.Fatalf("pause audit details = %#v", details)
	}
}

func TestSetJobPausedCASConflict(t *testing.T) {
	f := newEngineFixture(t)
	store := NewStore(f.db)
	job := f.createJob("pause-cas", "docs", "mirror")
	if _, err := store.SetJobPaused(context.Background(), job, true, false); err != nil {
		t.Fatal(err)
	}
	// 第二次暂停带陈旧期望值(expectedPaused=false,实际已暂停):typed
	// 冲突,不静默覆盖。
	if _, err := store.SetJobPaused(context.Background(), job, true, false); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("double pause = %v, want VERSION_CONFLICT", err)
	}
	// 幂等的同值重放(expectedPaused=true → paused=true):CAS 命中,不是错误。
	row, err := store.SetJobPaused(context.Background(), job, true, true)
	if err != nil {
		t.Fatalf("idempotent re-pause: %v", err)
	}
	if !row.Paused {
		t.Fatal("re-pause lost the paused bit")
	}
	// 不存在任务:typed NOT_FOUND。
	if _, err := store.SetJobPaused(context.Background(), "syncjob-nope", true, false); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("pause of unknown job = %v, want NOT_FOUND", err)
	}
}

func TestSubmitRunDrivesEngineAndSettlesResult(t *testing.T) {
	f := newControlFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("manual-run", "docs", "mirror")
	if err := f.runner.Start(context.Background()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	defer f.runner.Stop(context.Background())

	op, err := f.eng.SubmitRun(context.Background(), "usr-admin", job, "key-run-1")
	if err != nil {
		t.Fatalf("SubmitRun: %v", err)
	}
	if op.Kind != KindSyncRun || op.Subject != "usr-admin" || op.State != operation.StateQueued {
		t.Fatalf("submitted op = %+v, want queued sync.run by usr-admin", op)
	}
	final, err := f.waitOpTerminal(t, op.ID)
	if err != nil {
		t.Fatalf("wait terminal: %v", err)
	}
	if final.State != operation.StateSucceeded {
		t.Fatalf("op settled %s (%s), want succeeded", final.State, final.ErrorMessage)
	}
	var res runOperationResult
	if err := json.Unmarshal(final.Result, &res); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if res.JobUID != job || res.RunUID == "" {
		t.Fatalf("result = %+v, want the driven run identity", res)
	}
	if res.State != RunCompleted {
		t.Fatalf("run state = %q, want %s", res.State, RunCompleted)
	}
	if res.Coverage.Created != 1 {
		t.Fatalf("coverage = %+v, want 1 created", res.Coverage)
	}
	// 引擎真的跑了:fake transport 的目的端有内容,run 行终态。
	if file := f.ft.dst.Files["a.txt"]; file == nil || file.Content == nil || string(file.Content) != "alpha" {
		t.Fatalf("destination content missing/wrong (the pass never ran): %+v", file)
	}
	runs := f.runsOfJob(job)
	if len(runs) != 1 || !terminalRunStates[runs[0].State] {
		t.Fatalf("runs = %+v, want exactly 1 terminal", runs)
	}

	// 同键重放接回同一行(丢失响应的重试不双跑)。
	replay, err := f.eng.SubmitRun(context.Background(), "usr-admin", job, "key-run-1")
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replay.ID != op.ID {
		t.Fatalf("replay landed a new operation %s, want %s", replay.ID, op.ID)
	}
	if runs := f.runsOfJob(job); len(runs) != 1 {
		t.Fatalf("replay re-ran the pass: %d runs", len(runs))
	}
}

func TestSubmitRunBusySettlesFailed(t *testing.T) {
	f := newControlFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("manual-busy", "docs", "mirror")
	// 在途 run 的形状(租约内的 APPLYING 行):手动提交受理成功,执行被
	// 单 run 卫兵 typed 拒绝——操作行 failed,确定性问题不重试。
	f.craftStuckRun(job, RunApplying, 0)
	if err := f.runner.Start(context.Background()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	defer f.runner.Stop(context.Background())
	op, err := f.eng.SubmitRun(context.Background(), "usr-admin", job, "key-busy")
	if err != nil {
		t.Fatalf("SubmitRun: %v", err)
	}
	final, err := f.waitOpTerminal(t, op.ID)
	if err != nil {
		t.Fatalf("wait terminal: %v", err)
	}
	if final.State != operation.StateFailed {
		t.Fatalf("op settled %s, want failed (busy refusal)", final.State)
	}
	if !strings.Contains(final.ErrorMessage, string(errs.CodeOperationInProgress)) {
		t.Fatalf("error message = %q, want OPERATION_IN_PROGRESS", final.ErrorMessage)
	}
}

func TestSubmitRunUnknownJobRefusedAtAdmission(t *testing.T) {
	f := newControlFixture(t)
	if _, err := f.eng.SubmitRun(context.Background(), "usr-admin", "syncjob-nope", "key-x"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("SubmitRun on unknown job = %v, want NOT_FOUND", err)
	}
}

func TestListRunsReadFace(t *testing.T) {
	f := newControlFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("runs-read", "docs", "mirror")
	if err := f.runner.Start(context.Background()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	defer f.runner.Stop(context.Background())
	op, err := f.eng.SubmitRun(context.Background(), "usr-admin", job, "key-read")
	if err != nil {
		t.Fatal(err)
	}
	final, err := f.waitOpTerminal(t, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	var res runOperationResult
	if err := json.Unmarshal(final.Result, &res); err != nil {
		t.Fatal(err)
	}
	store := NewStore(f.db)
	runs, err := store.ListRuns(context.Background(), job, 0)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 1 || runs[0].UID != res.RunUID || runs[0].State != RunCompleted {
		t.Fatalf("ListRuns = %+v, want the driven run", runs)
	}
	if runs[0].Coverage.Created != 1 || runs[0].CreatedAt == "" {
		t.Fatalf("run projection incomplete: %+v", runs[0])
	}
	one, err := store.GetRun(context.Background(), res.RunUID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if one.UID != res.RunUID || one.JobUID != job {
		t.Fatalf("GetRun = %+v, want the same row", one)
	}
	if _, err := store.GetRun(context.Background(), "run-nope"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("GetRun unknown = %v, want NOT_FOUND", err)
	}
	// limit 形状:越界 typed 拒绝,不悄悄钳制。
	if _, err := store.ListRuns(context.Background(), job, RunListMaxLimit+1); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("ListRuns over limit = %v, want SCHEMA_INVALID", err)
	}
}

func TestSchedulerSkipsPausedJob(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := newScheduledJob(t, f, "job-paused")
	store := NewStore(f.db)
	if _, err := store.SetJobPaused(context.Background(), job.UID, true, false); err != nil {
		t.Fatalf("pause: %v", err)
	}

	s, err := NewScheduler(f.db, f.eng, SchedulerConfig{PollInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	clock := newManualLoopClock()
	s.clock = clock
	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Stop()
	// 确定性已知轮数:paused 任务的到期窗口不被触发、不被消费。
	clock.driveRounds(t, 20)
	if runs := f.runsOfJob(job.UID); len(runs) != 0 {
		t.Fatalf("paused job self-fired: %d runs", len(runs))
	}
	if got := storedSlot(t, f, job.UID); got != "" {
		t.Fatalf("paused job consumed a window: %s", got)
	}

	// 恢复后同一引擎继续调度:窗口补一次(只补一次,不回放积压)。
	if _, err := store.SetJobPaused(context.Background(), job.UID, false, true); err != nil {
		t.Fatalf("resume: %v", err)
	}
	consumedSlot := make(chan string, 1)
	s.onSlotConsumed = func(jobUID, slot string, consumed bool) {
		if jobUID == job.UID && consumed {
			select {
			case consumedSlot <- slot:
			default:
			}
		}
	}
	if !clock.stepUntil(t, 64, func() bool {
		select {
		case <-consumedSlot:
			return true
		default:
			return false
		}
	}) {
		t.Fatal("resumed job never admitted its due slot")
	}
	if runs := f.runsOfJob(job.UID); len(runs) != 1 || !terminalRunStates[runs[0].State] {
		t.Fatalf("resumed job runs = %+v, want exactly 1 terminal", runs)
	}
}

func TestManualRunOnPausedJobStillRuns(t *testing.T) {
	f := newControlFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("paused-manual", "docs", "mirror")
	store := NewStore(f.db)
	if _, err := store.SetJobPaused(context.Background(), job, true, false); err != nil {
		t.Fatal(err)
	}
	if err := f.runner.Start(context.Background()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	defer f.runner.Stop(context.Background())
	// 暂停停的是调度门:显式手动运行照常执行(用户动作,不是自动触发)。
	op, err := f.eng.SubmitRun(context.Background(), "usr-admin", job, "key-paused")
	if err != nil {
		t.Fatalf("SubmitRun on paused job: %v", err)
	}
	final, err := f.waitOpTerminal(t, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.State != operation.StateSucceeded {
		t.Fatalf("manual run on paused job settled %s (%s)", final.State, final.ErrorMessage)
	}
	if file := f.ft.dst.Files["a.txt"]; file == nil || file.Content == nil || string(file.Content) != "alpha" {
		t.Fatalf("destination = %+v, want alpha", file)
	}
}
