package protection

// orphan_reclaim_test.go — retention 关闭形态的受控孤儿回收入口
// (naslo-vmbh1)。
//
// 缺陷(票面):未锚定引擎快照只在 protection_orphan_snapshots 登记
// (OPEN);回收路径只有保留清理,而 SubmitGC 在 task.Retention 关闭时
// typed 拒绝——retention 未配置的任务上孤儿只可观察、永不回收,仓库
// 空间仍无界泄漏。本入口语义窄:只处理 OPEN 且账本无行的孤儿,复用
// DecideOrphanCandidates 纯函数与 forget 证实链,绝不触碰账本已锚定
// 快照;DANGEROUS 提交 + 确认绑定提交人(GC resubmit 同款纪律),操作
// 行(主体/冻结集/结果)是审计事实的携带面。

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
)

// retentionDisabledScene 造一个 retention 关闭的任务,并把一条已落地
// 快照做成孤儿:acceptance 瞬态失败 → 操作 FAILED、账本无行、登记面
// OPEN。返回任务、孤儿行与快照 id。
func retentionDisabledScene(t *testing.T) (f *fixture, task BackupTask, orphan OrphanSnapshot, runKey, snapshotID string) {
	t.Helper()
	f = newFixture(t)
	task = f.createTask("manual", `{}`, `{}`)
	runKey = slotRunKey(task)
	f.engine.mu.Lock()
	f.engine.acceptFailures = 1
	f.engine.mu.Unlock()
	runOp := f.waitTerminal(f.admitRunFor(task, runKey, testSlot).ID)
	if runOp.State != operation.StateFailed {
		t.Fatalf("run landed %s, want failed after the scripted acceptance refusal", runOp.State)
	}
	f.requireNoPoint(runKey)
	snapshotID = f.snapshotForTag(TagFor(PointUIDFor(runKey)))
	orphan = requireOrphan(t, f, task.UID, runKey, snapshotID, OrphanSnapshotOpen)
	return f, task, orphan, runKey, snapshotID
}

// TestReclaimOrphansRetentionDisabled 是票面主腿(修前红:入口不存在,
// retention 关闭任务上的孤儿无任何回收路径):提交 → 确认 → 真 forget
// → 登记结算 RECLAIMED;操作行携带审计事实。
func TestReclaimOrphansRetentionDisabled(t *testing.T) {
	f, task, _, runKey, snapshotID := retentionDisabledScene(t)
	ctx := context.Background()

	// 缺陷形状先钉住:保留清理对 retention 关闭任务 typed 拒绝,孤儿
	// 因此永不进 forget 决策。
	if _, err := f.svc.SubmitGC(ctx, task.UID); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("SubmitGC on a retention-disabled task = %v, want PRECONDITION_REQUIRED", err)
	}
	if got := f.engine.removals(); len(got) != 0 {
		t.Fatalf("engine removals before the reclaim = %v, want none", got)
	}

	// 新入口:显式提交,冻结当前孤儿决策集;DANGEROUS 停 queued 等确认。
	sub, err := f.svc.ReclaimOrphans(ctx, "alice", task.UID)
	if err != nil {
		t.Fatalf("ReclaimOrphans: %v", err)
	}
	if sub.Kind != KindBackupOrphanReclaim {
		t.Fatalf("reclaim kind = %s, want %s", sub.Kind, KindBackupOrphanReclaim)
	}
	if sub.State != operation.StateQueued || sub.Danger != operation.DangerDangerous || sub.Confirm != operation.ConfirmPending {
		t.Fatalf("reclaim parked wrong: state=%s danger=%s confirm=%s, want queued/DANGEROUS/PENDING",
			sub.State, sub.Danger, sub.Confirm)
	}
	if sub.Subject != "alice" {
		t.Fatalf("reclaim subject = %q, want the submitting principal (audit fact)", sub.Subject)
	}
	var p orphanReclaimParams
	if err := json.Unmarshal(sub.Params, &p); err != nil {
		t.Fatalf("reclaim params are not a frozen orphan plan: %v", err)
	}
	digest, err := DecidedSetDigest([]string{snapshotID})
	if err != nil {
		t.Fatal(err)
	}
	if p.TaskUID != task.UID || p.Submitter != "alice" || p.SetDigest != digest ||
		len(p.IDs) != 1 || p.IDs[0] != snapshotID {
		t.Fatalf("reclaim froze the wrong plan: %+v (want digest %s)", p, digest)
	}
	// 确认绑定提交人:他人确认 typed 拒绝且状态不动。
	if _, err := f.svc.ConfirmOrphanReclaim(ctx, "bob", sub.ID); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("confirm by another principal = %v, want PERMISSION_DENIED", err)
	}
	if op, gerr := f.runner.Get(ctx, sub.ID); gerr != nil || op.Confirm != operation.ConfirmPending {
		t.Fatalf("refused confirm moved the confirm state: %+v, %v", op.Confirm, gerr)
	}
	if got := f.engine.removals(); len(got) != 0 {
		t.Fatalf("unconfirmed reclaim reached the engine: %v", got)
	}

	// 正确主体确认 → 执行:恰好冻结集 forget,孤儿结算 RECLAIMED。
	if _, err := f.svc.ConfirmOrphanReclaim(ctx, "alice", sub.ID); err != nil {
		t.Fatalf("ConfirmOrphanReclaim: %v", err)
	}
	done := f.waitTerminal(sub.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("reclaim landed %s (%s)", done.State, done.ErrorMessage)
	}
	if got := f.engine.removals(); len(got) != 1 || got[0] != snapshotID {
		t.Fatalf("engine removed %v, want exactly [%s]", got, snapshotID)
	}
	var res gcResult
	if err := json.Unmarshal(done.Result, &res); err != nil {
		t.Fatalf("reclaim result is not a GC-shaped result: %v", err)
	}
	if len(res.Removed) != 1 || res.Removed[0] != snapshotID {
		t.Fatalf("reclaim result removed = %v, want [%s] (the deletion fact travels)", res.Removed, snapshotID)
	}
	if len(res.Orphans) != 1 || res.Orphans[0] != snapshotID {
		t.Fatalf("reclaim result orphans = %v, want [%s] (the orphan provenance travels)", res.Orphans, snapshotID)
	}
	settled := requireOrphan(t, f, task.UID, runKey, snapshotID, OrphanSnapshotReclaimed)
	if settled.SettledAt == "" {
		t.Fatalf("reclaimed registration carries no settle timestamp: %+v", settled)
	}
	if !strings.Contains(settled.OutcomeNote, "alice") {
		t.Fatalf("reclaimed registration note %q must carry the authorized submitter", settled.OutcomeNote)
	}
}

// TestReclaimOrphansNeverTouchesAnchoredSnapshots: 账本是权威——账本已
// 锚定的快照即使有残留 OPEN 登记行也绝不成为候选、绝不被 forget;真正
// 的孤儿照常回收。
func TestReclaimOrphansNeverTouchesAnchoredSnapshots(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	task := f.createTask("nightly", `{}`, `{}`)

	// 账本锚定点 + 残留 OPEN 登记行(结算写失败的形状)。
	anchored := f.seedPoint(task, task.UID+"@anchored", "", time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC))
	if _, err := OpenOrphanSnapshot(ctx, f.db, task.UID, anchored.RunKey, "",
		TagFor(PointUIDFor(anchored.RunKey)), anchored.SnapshotID); err != nil {
		t.Fatalf("seed stale OPEN registration: %v", err)
	}

	// 真孤儿:另一个 runKey 的 acceptance 失败。
	runKey := slotRunKey(task)
	f.engine.mu.Lock()
	f.engine.acceptFailures = 1
	f.engine.mu.Unlock()
	if op := f.waitTerminal(f.admitRunFor(task, runKey, testSlot).ID); op.State != operation.StateFailed {
		t.Fatalf("run landed %s, want failed", op.State)
	}
	f.requireNoPoint(runKey)
	genuineID := f.snapshotForTag(TagFor(PointUIDFor(runKey)))
	requireOrphan(t, f, task.UID, runKey, genuineID, OrphanSnapshotOpen)

	sub, err := f.svc.ReclaimOrphans(ctx, "alice", task.UID)
	if err != nil {
		t.Fatalf("ReclaimOrphans: %v", err)
	}
	// 冻结集必须只含真孤儿(锚定快照的残留行被账本权威剔除)。
	var p orphanReclaimParams
	if err := json.Unmarshal(sub.Params, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.IDs) != 1 || p.IDs[0] != genuineID {
		t.Fatalf("frozen reclaim set = %v, want only the unanchored orphan %s", p.IDs, genuineID)
	}
	if _, err := f.svc.ConfirmOrphanReclaim(ctx, "alice", sub.ID); err != nil {
		t.Fatal(err)
	}
	if done := f.waitTerminal(sub.ID); done.State != operation.StateSucceeded {
		t.Fatalf("reclaim landed %s (%s)", done.State, done.ErrorMessage)
	}
	if got := f.engine.removals(); len(got) != 1 || got[0] != genuineID {
		t.Fatalf("engine removed %v, want only the genuine orphan %s (the ledger-anchored snapshot must never be forgotten)", got, genuineID)
	}
	// 锚定点仍在账本上 ACTIVE/PRESENT;它的残留 OPEN 行保持 OPEN(不在
	// 本趟决策集,不结算——账本自己拥有它)。
	assertActive(t, f, anchored)
	requireOrphan(t, f, task.UID, anchored.RunKey, anchored.SnapshotID, OrphanSnapshotOpen)
	requireOrphan(t, f, task.UID, runKey, genuineID, OrphanSnapshotReclaimed)
}

// TestReclaimOrphansTypedRefusals 确定性条件在门口 typed 拒绝,绝不先建
// 操作再发现:空提交人、未知任务、无 OPEN 孤儿。
func TestReclaimOrphansTypedRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	task := f.createTask("nightly", `{}`, `{}`)

	if _, err := f.svc.ReclaimOrphans(ctx, "", task.UID); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty submitter = %v, want SCHEMA_INVALID", err)
	}
	if _, err := f.svc.ReclaimOrphans(ctx, "alice", "bkt-0000000000000000000000"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown task = %v, want NOT_FOUND", err)
	}
	if _, err := f.svc.ReclaimOrphans(ctx, "alice", task.UID); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("no orphan rows = %v, want PRECONDITION_REQUIRED", err)
	}
}
