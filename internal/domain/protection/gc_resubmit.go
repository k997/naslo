package protection

// gc_resubmit.go — GC 显式重提交面(naslo-scbx.1)。裁决语境(naslo-scbx
// DESIGN):同幂等键同请求的 FAILED Operation 是终态;自动调度同候选集
// 永续重放该失败(取证钉测 service_test.go,本面不改不碰);用户显式重
// 提交是重试升级的唯一授权路径——人再次决策,系统绝不自动递增尝试
// (NX-0424 反模式的重试策略由用户承担)。
//
// 尝试身份(naslo-scbx「独立且自身可幂等重放」):
//
//   - Kind 独立(protection.backup.gc.resubmit),幂等键独立
//     ("protection:gc-resubmit:<原失败OP>:<digest[:16]>")——auto 轴的
//     "protection:gc:<task>:<digest>" 键空间永不与之相交,自动调度永不
//     重放或认领重提交尝试(验收④);
//   - 自身可幂等重放:同一重提交请求(同一原失败 OP + 同一当前决策集)
//     重复提交只返回该新 Operation;集合变化 = 新 digest = 新尝试身份;
//     终态尝试原样重放(请求已被回答),与新集合同为「世界变化才重武装」,
//     与 auto 轴的终态重放契约同构。
//
// 授权/确认纪律(参照 snapshot_restore.go 的 DANGEROUS 先例):提交冻结
// 提交人(principal 绑定,确认是 WHO-AUTHORIZED 事实);DANGEROUS 停队
// 列等 Confirm;确认绑定提交人,他人 typed 拒绝。执行面(确认之后)按
// NX-0307 重推导:账本现行决策集(健康×在场×KeepLast)digest 对照冻结
// digest——漂移即拒过期确认,要求 re-plan + re-confirm,绝不放宽。该
// 重推导门在共享删除核心 runDecidedRemoval 内(naslo-7k7x 下沉):自动
// GC 与本显式面过同一道门,一处事实一处归属,逻辑无双份漂移。
//
// 驱动语义:已确认的重提交占用任务冲突域(单活动围栏),期间自动调度的
// SubmitGC 得到 typed OPERATION_IN_PROGRESS(围栏即答案);用户不改主意
// 时 Cancel 是请求,取消后终态重放照旧。

import (
	"context"
	"encoding/json"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
)

// KindBackupGCResubmit is the explicit GC resubmit execution kind
// ("protection.backup.gc.resubmit"); RecoveryResume like KindBackupGC —
// the handler re-verifies the frozen set from its own persisted evidence
// plus fresh read-backs, so a resumed pass converges without widening.
const KindBackupGCResubmit = "protection.backup.gc.resubmit"

// gcResubmitParams is the KindBackupGCResubmit params: the frozen decided
// set of ONE explicit attempt, the link to the FAILED operation it retries,
// and the submitting principal the confirmation binds to.
type gcResubmitParams struct {
	TaskUID    string   `json:"taskUid"`
	IDs        []string `json:"ids"`
	SetDigest  string   `json:"setDigest"`
	ResubmitOf string   `json:"resubmitOf"`
	Submitter  string   `json:"submitter"`
}

// ResubmitGC is the user-explicit resubmit entry: it freezes the CURRENT
// decided set (health × presence × KeepLast, re-derived now) into a NEW
// DANGEROUS operation linked to the original FAILED GC operation. The
// duplicate of the same request replays that same new operation (store
// idempotency); a set change mints a new identity. Deterministic
// preconditions refuse typed, before anything is created.
func (s *Service) ResubmitGC(ctx context.Context, submitter, taskUID, failedOpUID string) (operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	if submitter == "" {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid, "GC resubmit requires a submitting principal", "field", "submitter")
	}
	task, err := GetTask(ctx, s.db, taskUID)
	if err != nil {
		return operation.Operation{}, err
	}
	if !task.Retention.Enabled() {
		return operation.Operation{}, errs.E(errs.CodePreconditionRequired,
			"backup task has no retention policy; GC is disabled", "uid", task.UID)
	}
	original, err := runner.Get(ctx, failedOpUID)
	if err != nil {
		return operation.Operation{}, err
	}
	if original.Kind != KindBackupGC {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"GC resubmit links a protection.backup.gc operation", "kind", original.Kind)
	}
	if original.Target != taskUID {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"the failed GC operation belongs to another task", "operation", original.ID, "target", original.Target)
	}
	if original.State != operation.StateFailed {
		return operation.Operation{}, errs.E(errs.CodePreconditionRequired,
			"only a FAILED GC operation can be explicitly resubmitted; terminal replay and Settle own the other states",
			"state", string(original.State))
	}

	// 受理即重观察: the frozen set is derived from the ledger NOW (the
	// same decision math as SubmitGC — 受损点不充数也不清理,KeepLast 是
	// 地板;未锚定孤儿快照同 SubmitGC 一并入集,naslo-qyrd6);执行前还会
	// 重推导对照(漂移即拒)。
	points, err := PointsByTask(ctx, s.db, task.UID)
	if err != nil {
		return operation.Operation{}, err
	}
	candidates := DecideGCCandidates(points, task.Retention.KeepLast)
	orphans, err := OrphanSnapshotsByTask(ctx, s.db, task.UID, OrphanSnapshotOpen)
	if err != nil {
		return operation.Operation{}, err
	}
	orphanCandidates := DecideOrphanCandidates(points, orphans)
	if len(candidates) == 0 && len(orphanCandidates) == 0 {
		return operation.Operation{}, errs.E(errs.CodePreconditionRequired,
			"retention has no eligible candidates to resubmit (受损点不充数也不清理;地板未超出;无未锚定孤儿快照)",
			"uid", task.UID)
	}
	ids := make([]string, 0, len(candidates)+len(orphanCandidates))
	for _, p := range candidates {
		ids = append(ids, p.SnapshotID)
	}
	for _, o := range orphanCandidates {
		ids = append(ids, o.SnapshotID)
	}
	digest, err := DecidedSetDigest(ids)
	if err != nil {
		return operation.Operation{}, err
	}
	params, err := json.Marshal(gcResubmitParams{
		TaskUID: task.UID, IDs: sortedCopy(ids), SetDigest: digest,
		ResubmitOf: failedOpUID, Submitter: submitter,
	})
	if err != nil {
		return operation.Operation{}, fmt.Errorf("protection: encode gc resubmit params: %w", err)
	}
	return runner.Submit(ctx, operation.New{
		Kind:    KindBackupGCResubmit,
		Target:  task.UID,
		Domains: []string{BackupDomain(task.UID)},
		Params:  params,
		Danger:  operation.DangerDangerous,
		Subject: submitter,
		// 尝试身份: independent of the auto key space, idempotently
		// replayable by itself; a set change is a different request.
		IdempotencyKey: "protection:gc-resubmit:" + failedOpUID + ":" + digest[:16],
	})
}

// ConfirmGCResubmit records the confirmation fact of an explicit GC
// resubmit and drives it toward execution (runner.Confirm projection).
// principal is bound to the frozen submitter: a confirmation from anyone
// else is a typed refusal BEFORE any state moves — nobody confirms another
// principal's deletion attempt.
func (s *Service) ConfirmGCResubmit(ctx context.Context, principal, opUID string) (operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	op, err := runner.Get(ctx, opUID)
	if err != nil {
		return operation.Operation{}, err
	}
	var p gcResubmitParams
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"GC resubmit params are not a frozen resubmit plan", "cause", err.Error())
	}
	if p.Submitter == "" || p.Submitter != principal {
		return operation.Operation{}, errs.E(errs.CodePermissionDenied,
			"GC resubmit confirmation is bound to the submitting principal", "opUid", opUID)
	}
	return runner.Confirm(ctx, opUID)
}

// handleGCResubmit is the KindBackupGCResubmit handler: re-derive every
// decision fact from its own reads (NX-0307 — 受理那次读回不证明执行这次),
// refuse the stale confirmation on any drift, then run the SAME removal
// core as the scheduled GC (恰好冻结集,绝不放宽).
func (s *Service) handleGCResubmit(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p gcResubmitParams
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "protection: gc resubmit params are not a decided set", "cause", err.Error())
	}
	// 决策集 digest 重推导: the frozen set is self-certifying.
	digest, err := DecidedSetDigest(p.IDs)
	if err != nil {
		return nil, err
	}
	if digest != p.SetDigest {
		return nil, errs.E(errs.CodeVersionConflict,
			"decided-set digest drift: params do not match their own deletion anchor; refusing",
			"taskUid", p.TaskUID)
	}
	if len(p.IDs) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "decided set is empty; GC refuses an empty plan")
	}

	// Lineage re-check: the link must still name a FAILED GC operation of
	// this task. Terminal failed rows never re-enter the machine, so any
	// disagreement here is a forged plan, refused before any engine touch.
	runner := s.registeredRunner()
	if runner == nil {
		return nil, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	original, err := runner.Get(ctx, p.ResubmitOf)
	if err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"resubmit link does not resolve: the plan's lineage is not a live fact", "cause", err.Error())
	}
	if original.Kind != KindBackupGC || original.State != operation.StateFailed || original.Target != p.TaskUID {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"resubmit link does not point at a FAILED GC operation of this task; refusing the forged lineage",
			"resubmitOf", p.ResubmitOf, "kind", original.Kind, "state", string(original.State))
	}

	// 确认后重推导(验收②③,naslo-7k7x 下沉为共享门): the ledger
	// re-derivation (candidate health, ledger presence, KeepLast floor vs the
	// frozen digest) lives INSIDE the shared removal core — the explicit face
	// and the scheduled face pass through the same gate, one fact one owner.
	// A drifted world voids the old confirmation; the typed refusal names the
	// recovery path (re-plan and re-confirm), never widen.
	removed, provenAbsent, stillPresent, orphansReclaimed, pruneRes, err := s.runDecidedRemoval(ctx, op.ID, p.TaskUID, p.IDs, p.SetDigest)
	if err != nil {
		return nil, err
	}
	return landGCResult(p.TaskUID, removed, provenAbsent, stillPresent, orphansReclaimed, pruneRes)
}

// landGCResult settles the shared GC result shape: the observed facts land
// in the result; a partial forget fails with the still-present ids in the
// message (bounded rendering; the ledger kept those rows ACTIVE — 不把仍
// 存在的历史记录为已删除). pruneRes(可空)是 pack 回收阶段的结果块
// (naslo-8dct.21;仅本趟真有移除、零抵抗且引擎带能力时非空,阶段在
// runDecidedRemoval 内 forget 与账本结算之间执行)。
func landGCResult(taskUID string, removed, provenAbsent, stillPresent, orphansReclaimed []string, pruneRes *gcPruneResult) (json.RawMessage, error) {
	result := gcResult{
		Removed: sortedCopy(removed), ProvenAbsent: sortedCopy(provenAbsent),
		StillPresent: sortedCopy(stillPresent), Orphans: sortedCopy(orphansReclaimed),
		Prune: pruneRes,
	}
	if len(stillPresent) > 0 {
		res, merr := marshalResult(result)
		if merr != nil {
			return nil, merr
		}
		return res, errs.E(errs.CodeDependencyBlocked,
			"retention cleanup left snapshots still present after forget: "+boundedIDList(stillPresent))
	}
	return marshalResult(result)
}
