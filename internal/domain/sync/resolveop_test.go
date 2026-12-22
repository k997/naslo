package sync

// resolveop_test.go — 持久冲突决议 Operation 的读回钉测(naslo-i7ou.3 兑现
// naslo-i7ou.10 两次裁决的收紧)。修前红基线与 resolve_test.go 同纪律:
// 持久 Operation、两阶段聚合审计与重启恢复在旧实现中整体缺席——以下断言
// 全部以「缺席/旧形状」为红(旧形状:无 operation 行、单条聚合审计、无
// 恢复观察、进程内账本绑定)。
//
// 覆盖映射(票面 AC 逐条):
//   - 重启观察收口:TestResolveRestartRecoveryClosesProvenKeepBoth(外部
//     发布已发生、进程死亡、boot 封存 interrupted → 同 key 重试接回,恢复
//     观察证明效果已在,零二次发布,收口终态);
//   - 跨重启幂等与请求绑定:TestResolveIdempotencyBindingSurvivesRestart;
//   - 真实未知效果/必要占用:TestResolveUnprovableObservationFailsItemOnly
//     (第三态观察失败不映射成缺席)与
//     TestResolveInterruptedOperationKeepsOccupancy(interrupted 行是围栏
//     持有者,新键提交 typed OPERATION_IN_PROGRESS);
//   - intent 失败阻止派发 / completion 回滚可恢复 / 计数与无逐文件审计:
//     audit_tx_test.go 的 TestSyncConflictIntentAuditFailureBlocksDispatch、
//     TestSyncConflictSettlementFailureKeepsOperationRecoverable、
//     TestSyncConflictAuditUsesSettledOutcomesAndDeduplicates。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/operation"
)

// newRestartedEngine 以同一库与 transport 造一台新引擎(进程重启的域内
// 形状:进程内状态全丢,持久事实照旧)。
func newRestartedEngine(f *engineFixture) *Engine {
	return NewEngine(EngineDeps{DB: f.db, Transport: f.ft})
}

// TestResolveRestartRecoveryClosesProvenKeepBoth:KEEP_BOTH 外部发布后的
// 重启观察收口(naslo-i7ou.10)。第一笔提交发布成功、结算事务被注入故障
// 回滚;进程死亡后 boot 清点把 running 行封存 interrupted(必要占用保留,
// 结果不明);同 key 重试接回原 Operation:恢复观察证明冲突对象已在且
// 内容一致 → 补记结果,绝不二次发布;逐项结算、终态与 completed 聚合
// 审计同一事务收口。
func TestResolveRestartRecoveryClosesProvenKeepBoth(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "restart.txt")
	v := viewByPath(t, views, "mirror/restart.txt")
	name := conflictObjectName("restart.txt", v.UID)
	submit := ResolveSubmit{Principal: "usr-recovery", IdempotencyKey: "restart-key"}

	// 第一笔:发布已发生,completed 阶段被注入故障 → 结算整体回滚。
	failSyncAuditPhase(t, f, auditActionSyncConflictResolve, "completed")
	if _, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepBoth)}}, submit); err == nil {
		t.Fatal("the injected settlement failure did not surface")
	}
	if _, published := f.ft.dst.Files[name]; !published {
		t.Fatal("the external publish is missing from the destination")
	}
	if state, _ := conflictState(t, f, job, v.UID); state != conflictStateOpen {
		t.Fatalf("rolled-back settlement settled the conflict: %s", state)
	}
	sealResolveInterrupted(t, f, job, "process died mid-execution; result unknown")
	published := f.ft.writesNoReplace

	// 重启后同 key 重试:接回 interrupted 行,按新鲜端点观察收口。
	dropTrigger(t, f)
	res, err := newRestartedEngine(f).ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepBoth)}}, submit)
	if err != nil || res.Applied[0].Outcome != OutcomeResolved || res.Applied[0].ConflictObject != name {
		t.Fatalf("recovery resolve = %+v err=%v", res, err)
	}
	if f.ft.writesNoReplace != published {
		t.Fatalf("recovery published again (%d → %d); a proven effect must not be redone",
			published, f.ft.writesNoReplace)
	}
	if state, resolution := conflictState(t, f, job, v.UID); state != conflictStateResolved || resolution != ResolutionKeepBoth {
		t.Fatalf("recovered conflict = %s/%s, want RESOLVED/KEEP_BOTH", state, resolution)
	}
	items, _, open := f.itemCounts(job)
	if open != 0 {
		t.Fatalf("recovery left %d open conflicts", open)
	}
	pair := items["mirror/restart.txt"]
	if pair.State != ItemSynced {
		t.Fatalf("decided pair = %+v, want SYNCED", pair)
	}
	op := resolveOperationRow(t, f, job)
	if op.State != operation.StateSucceeded {
		t.Fatalf("recovered operation state = %s, want succeeded", op.State)
	}
	var payload resolveOperationResult
	if err := json.Unmarshal([]byte(op.Result), &payload); err != nil ||
		len(payload.Applied) != 1 || payload.Applied[0].Outcome != OutcomeResolved ||
		payload.ErrorCode != "" {
		t.Fatalf("operation result = %s (err=%v), want the settled outcome without a failure code", op.Result, err)
	}
	if got := countSyncAudit(t, f, auditActionSyncConflictResolve, job); got != 2 {
		t.Fatalf("audit events after recovery = %d, want exactly authorized+completed", got)
	}
	completed := decodeSyncAuditDetails(t, mustCompletedAudit(t, f, job))
	if completed["resolved_count"] != "1" || completed["operation_id"] != op.ID {
		t.Fatalf("completed audit counts = %#v (op %s)", completed, op.ID)
	}
}

// TestResolveIdempotencyBindingSurvivesRestart:同 key 同请求跨「重启」接回
// 原 Operation(重放已录 result,不重复审计、零新效果);同 key 异请求
// typed IDEMPOTENCY_KEY_REUSED(409)——绑定随 operations 行持久,不再
// 依赖进程内账本。
func TestResolveIdempotencyBindingSurvivesRestart(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "bind.txt")
	v := viewByPath(t, views, "mirror/bind.txt")
	submit := ResolveSubmit{Principal: "usr-bind", IdempotencyKey: "bind-key"}
	first, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, submit)
	if err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	original := resolveOperationRow(t, f, job)
	events := countSyncAudit(t, f, auditActionSyncConflictResolve, job)
	writes := f.writesTotal()

	replayed, err := newRestartedEngine(f).ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, submit)
	if err != nil || len(replayed.Applied) != 1 || replayed.Applied[0].Outcome != first.Applied[0].Outcome {
		t.Fatalf("cross-restart replay = %+v err=%v, want the recorded %+v", replayed, err, first)
	}
	if f.writesTotal() != writes {
		t.Fatal("a replay must not expand effects")
	}
	if got := countSyncAudit(t, f, auditActionSyncConflictResolve, job); got != events {
		t.Fatalf("replay emitted new audit events (%d → %d)", events, got)
	}
	if again := resolveOperationRow(t, f, job); again.ID != original.ID {
		t.Fatalf("replay created operation %s, want the original %s", again.ID, original.ID)
	}

	// 同 key 异请求:typed REUSED,什么都不发生。
	other := selection(v, ResolutionKeepBoth)
	_, reusedErr := newRestartedEngine(f).ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{other}}, submit)
	if !errs.Is(reusedErr, errs.CodeIdempotencyKeyReused) || wireStatus(t, reusedErr) != 409 {
		t.Fatalf("reused key = %v (%d), want IDEMPOTENCY_KEY_REUSED/409", reusedErr, wireStatus(t, reusedErr))
	}
	if f.writesTotal() != writes {
		t.Fatal("a reused key must never execute")
	}
	if state, _ := conflictState(t, f, job, v.UID); state != conflictStateResolved {
		t.Fatalf("a reused-key request touched the settled conflict: %s", state)
	}
}

// TestResolveUnprovableObservationFailsItemOnly:恢复观察的第三态——冲突
// 名的读故障既不是「已证明在场」也不是「可证缺席」,绝不映射成发布或
// 缺席:该 item 诚实失败(冲突保持 OPEN、零发布、基线不动),同 Plan 的
// 其余决议照常结算。
func TestResolveUnprovableObservationFailsItemOnly(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt", "b.txt")
	va := viewByPath(t, views, "mirror/a.txt")
	vb := viewByPath(t, views, "mirror/b.txt")
	squatterName := conflictObjectName("a.txt", va.UID)
	f.ft.verifyErr[squatterName] = errors.New("sftp read failed mid-observation")

	writes := f.writesTotal()
	res, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{Selections: []ConflictSelection{
		selection(va, ResolutionKeepBoth), selection(vb, ResolutionKeepRemote),
	}}, ResolveSubmit{Principal: "usr-unprovable", IdempotencyKey: "unprovable-key"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	byUID := map[string]ResolvedConflict{}
	for _, a := range res.Applied {
		byUID[a.ConflictUID] = a
	}
	if got := byUID[va.UID]; got.Outcome != OutcomeFailed || got.Detail == "" ||
		!strings.Contains(got.Detail, "could not be observed") {
		t.Fatalf("unprovable item = %+v, want FAILED with the observation reason", got)
	}
	if got := byUID[vb.UID]; got.Outcome != OutcomeResolved {
		t.Fatalf("sibling = %+v, want RESOLVED (基线只更新成功项)", got)
	}
	if f.writesTotal() != writes {
		t.Fatal("an unprovable observation must never publish (不盲做)")
	}
	if _, present := f.ft.dst.Files[squatterName]; present {
		t.Fatal("the unprovable name materialized out of nowhere")
	}
	if state, _ := conflictState(t, f, job, va.UID); state != conflictStateOpen {
		t.Fatalf("the unprovable item's conflict settled: %s", state)
	}
}

// TestResolveInterruptedOperationKeepsOccupancy:结果不明的 interrupted 行
// 是必要占用(NX-0554/§9:不能因重启或超时解除未知结果的占用)——新键
// 提交 typed OPERATION_IN_PROGRESS 并点名持有者;同 key 重试仍是恢复入口。
func TestResolveInterruptedOperationKeepsOccupancy(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "occupy.txt")
	v := viewByPath(t, views, "mirror/occupy.txt")
	first := ResolveSubmit{Principal: "usr-occupy", IdempotencyKey: "occupy-key"}

	failSyncAuditPhase(t, f, auditActionSyncConflictResolve, "completed")
	if _, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, first); err == nil {
		t.Fatal("the injected settlement failure did not surface")
	}
	sealResolveInterrupted(t, f, job, "process died; result unknown")
	holder := resolveOperationRow(t, f, job)

	writes := f.writesTotal()
	_, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}},
		ResolveSubmit{Principal: "usr-occupy", IdempotencyKey: "another-key"})
	var typed *errs.Error
	if !errors.As(err, &typed) || !errs.Is(err, errs.CodeOperationInProgress) || wireStatus(t, err) != 409 {
		t.Fatalf("new-key submit on an interrupted operation = %v (%d), want OPERATION_IN_PROGRESS/409",
			err, wireStatus(t, err))
	}
	if typed.Details["operation"] != holder.ID {
		t.Fatalf("busy error must name the holder %s: %#v", holder.ID, typed.Details)
	}
	if f.writesTotal() != writes {
		t.Fatal("a fenced-out submission must not touch the endpoints")
	}

	// 同 key 重试 = 恢复入口:接回 interrupted 行并收口。
	dropTrigger(t, f)
	res, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, first)
	if err != nil || res.Applied[0].Outcome != OutcomeResolved {
		t.Fatalf("recovery retry = %+v err=%v", res, err)
	}
	if recovered := resolveOperationRow(t, f, job); recovered.ID != holder.ID || recovered.State != operation.StateSucceeded {
		t.Fatalf("recovery landed %s/%s, want the original %s succeeded", recovered.ID, recovered.State, holder.ID)
	}
}

// dropTrigger 摘除 completed 阶段故障注入(恢复腿前)。
func dropTrigger(t *testing.T, f *engineFixture) {
	t.Helper()
	if err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`DROP TRIGGER IF EXISTS fail_sync_audit_phase`)
		return err
	}); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
}

// mustCompletedAudit 读回 completed 阶段聚合审计的 details(缺席即红)。
func mustCompletedAudit(t *testing.T, f *engineFixture, job string) string {
	t.Helper()
	_, _, _, raw := readSyncAuditByPhase(t, f, auditActionSyncConflictResolve, job, "completed")
	return raw
}
