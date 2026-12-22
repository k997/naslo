package protection

// orphan_reclaim.go — retention 关闭形态的受控孤儿回收入口(naslo-vmbh1)。
//
// 缺陷语境(naslo-qyrd6 的残余面):未锚定引擎快照在
// protection_orphan_snapshots 登记为 OPEN,但回收路径只有保留清理,而
// SubmitGC/ResubmitGC 在 task.Retention 关闭时 typed 拒绝——retention
// 未配置的任务上孤儿快照只可观察、永不回收,仓库空间仍无界泄漏。
//
// 本动词语义刻意窄(不污染 GC 账本语义):
//
//   - 候选 = DecideOrphanCandidates 的既有纯决策(OPEN 且账本无行);
//     账本已锚定的快照即使残留 OPEN 行也绝不进候选——账本是权威,删
//     账本点会把成功备份变成丢失;
//   - 执行 = 引擎重列证实链:present 重列(缺席即 PROVEN_ABSENT)→
//     恰好冻结集 forget → 结算 RECLAIMED/PROVEN_ABSENT。全程不写
//     recovery_points(没有账本行可写),不跑 prune 阶段(forget-only;
//     pack 回收仍归保留清理的共享核心);
//   - 授权 = GC resubmit 同款纪律:DANGEROUS 停 queued 等 Confirm,确认
//     绑定提交人(principal 冻结在 params,他人 typed 拒绝)。
//
// 审计事实:操作行本身就是可回查的证据(kind/target/subject/冻结集
// digest/结果)。结果携带「删了什么」与「哪些 id 来自登记面而非账本」
// (gcResult.Orphans);结算注记携带授权提交人。
//
// 三态纪律:引擎结局不可证明(ErrUncertain)→ 封存 interrupted 保留
// 占用,行保持 OPEN 等重观察;结算写失败只记日志,下一趟幂等收敛。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
)

// KindBackupOrphanReclaim is the explicit orphan-reclaim execution kind.
// RecoveryResume: the handler re-derives the candidate set from its own
// persisted evidence plus a fresh engine re-list, so a resumed pass
// converges without widening the frozen set.
const KindBackupOrphanReclaim = "protection.backup.orphan.reclaim"

// orphanReclaimParams is the frozen plan of ONE explicit reclaim attempt:
// the decided snapshot ids, their digest anchor, the task and the
// submitting principal the confirmation binds to.
type orphanReclaimParams struct {
	TaskUID   string   `json:"taskUid"`
	IDs       []string `json:"ids"`
	SetDigest string   `json:"setDigest"`
	Submitter string   `json:"submitter"`
}

// ReclaimOrphans is the explicit orphan-reclaim entry. It is the ONLY
// collection face for tasks whose retention policy is off (SubmitGC is
// typed-refused there) and remains available on retention-enabled tasks
// (same narrow semantics, no ledger write). It freezes the CURRENT
// unanchored orphan set (ledger-authoritative); zero candidates is a typed
// refusal. The same request replays the same operation (store idempotency);
// a set change is a different request and mints a new attempt identity.
func (s *Service) ReclaimOrphans(ctx context.Context, submitter, taskUID string) (operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	if submitter == "" {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"orphan reclaim requires a submitting principal", "field", "submitter")
	}
	task, err := GetTask(ctx, s.db, taskUID)
	if err != nil {
		return operation.Operation{}, err
	}
	// 受理即重观察: the frozen set is derived from the ledger and the
	// OPEN registration rows NOW (账本已锚定的 id 被纯决策剔除).
	points, err := PointsByTask(ctx, s.db, task.UID)
	if err != nil {
		return operation.Operation{}, err
	}
	orphans, err := OrphanSnapshotsByTask(ctx, s.db, task.UID, OrphanSnapshotOpen)
	if err != nil {
		return operation.Operation{}, err
	}
	candidates := DecideOrphanCandidates(points, orphans)
	if len(candidates) == 0 {
		return operation.Operation{}, errs.E(errs.CodePreconditionRequired,
			"no unanchored orphan snapshots to reclaim (the ledger already anchors every registered snapshot, or none is OPEN)",
			"uid", task.UID)
	}
	ids := make([]string, 0, len(candidates))
	for _, o := range candidates {
		ids = append(ids, o.SnapshotID)
	}
	digest, err := DecidedSetDigest(ids)
	if err != nil {
		return operation.Operation{}, err
	}
	params, err := json.Marshal(orphanReclaimParams{
		TaskUID: task.UID, IDs: sortedCopy(ids), SetDigest: digest, Submitter: submitter,
	})
	if err != nil {
		return operation.Operation{}, fmt.Errorf("protection: encode orphan reclaim params: %w", err)
	}
	return runner.Submit(ctx, operation.New{
		Kind:    KindBackupOrphanReclaim,
		Target:  task.UID,
		Domains: []string{BackupDomain(task.UID)},
		Params:  params,
		Danger:  operation.DangerDangerous,
		Subject: submitter,
		// 尝试身份: the frozen set is the request; the same set replays,
		// a grown set (a new orphan landed) is a different request.
		IdempotencyKey: "protection:orphan-reclaim:" + task.UID + ":" + digest[:16],
	})
}

// ConfirmOrphanReclaim records the confirmation fact of an explicit orphan
// reclaim and drives it toward execution. principal is bound to the frozen
// submitter: a confirmation from anyone else is a typed refusal BEFORE any
// state moves — nobody confirms another principal's deletion attempt.
func (s *Service) ConfirmOrphanReclaim(ctx context.Context, principal, opUID string) (operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	op, err := runner.Get(ctx, opUID)
	if err != nil {
		return operation.Operation{}, err
	}
	var p orphanReclaimParams
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"orphan reclaim params are not a frozen orphan plan", "cause", err.Error())
	}
	if p.Submitter == "" || p.Submitter != principal {
		return operation.Operation{}, errs.E(errs.CodePermissionDenied,
			"orphan reclaim confirmation is bound to the submitting principal", "opUid", opUID)
	}
	return runner.Confirm(ctx, opUID)
}

// handleOrphanReclaim is the KindBackupOrphanReclaim handler: re-derive the
// candidate set from the ledger as it stands now (NX-0307 — 受理那次读回
// 不证明执行这次), refuse a drifted frozen set, then run the forget
// 证实链 over exactly the frozen ids. Only registration rows of the frozen
// candidates are settled; recovery_points is never written.
func (s *Service) handleOrphanReclaim(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p orphanReclaimParams
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "protection: orphan reclaim params are not a frozen orphan plan", "cause", err.Error())
	}
	digest, err := DecidedSetDigest(p.IDs)
	if err != nil {
		return nil, err
	}
	if digest != p.SetDigest {
		return nil, errs.E(errs.CodeVersionConflict,
			"orphan reclaim digest drift: params do not match their own deletion anchor; refusing",
			"taskUid", p.TaskUID)
	}
	if len(p.IDs) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "orphan reclaim set is empty; the verb refuses an empty plan")
	}

	// 执行前重推导:账本权威 + OPEN 登记行 → 候选集,必须仍 digest 到
	// 冻结集。漂移 = 冻结之后世界变了(新孤儿落地、或另一条腿已结算
	// 某些行),typed 拒绝,要求 re-plan + re-confirm,绝不放宽。
	points, err := PointsByTask(ctx, s.db, p.TaskUID)
	if err != nil {
		return nil, err
	}
	orphans, err := OrphanSnapshotsByTask(ctx, s.db, p.TaskUID, OrphanSnapshotOpen)
	if err != nil {
		return nil, err
	}
	current := DecideOrphanCandidates(points, orphans)
	currentIDs := make([]string, 0, len(current))
	for _, o := range current {
		currentIDs = append(currentIDs, o.SnapshotID)
	}
	currentDigest, err := DecidedSetDigest(currentIDs)
	if err != nil {
		return nil, err
	}
	if currentDigest != p.SetDigest {
		// 漂移即拒:冻结之后世界变了(新孤儿落地、或登记行已被另一条
		// 腿结算)。要求 re-plan + re-confirm,绝不放宽——已结算的腿拥有
		// 那些事实,本动词不重写别人的结局。
		return nil, errs.E(errs.CodeVersionConflict,
			"orphan reclaim set drifted since the freeze (ledger presence or OPEN registrations changed); "+
				"refusing the stale plan — re-plan and re-confirm, never widen",
			"taskUid", p.TaskUID)
	}

	present, err := s.engine.PresentSnapshots(ctx)
	if err != nil {
		return nil, fmt.Errorf("protection: orphan reclaim pre-execution re-verification: %w", err)
	}
	var targets, provenAbsent []string
	for _, id := range p.IDs {
		if present[id] {
			targets = append(targets, id)
		} else {
			provenAbsent = append(provenAbsent, id)
		}
	}
	removed := append([]string(nil), provenAbsent...)
	var stillPresent []string
	if len(targets) > 0 {
		receipt, err := s.engine.Remove(ctx, targets)
		if err != nil {
			if errors.Is(err, ErrUncertain) {
				if serr := s.sealInterrupted(ctx, op.ID,
					"orphan reclaim outcome cannot be proven; the frozen set stays OPEN for re-observation: "+err.Error()); serr != nil {
					return nil, serr
				}
				return nil, err
			}
			return nil, err
		}
		removed = append(removed, receipt.Removed...)
		stillPresent = receipt.StillPresent
	}

	// 登记面结算:只有冻结集的 OPEN 行被结算;引擎证实移除 → RECLAIMED,
	// 重列已证缺席 → PROVEN_ABSENT,仍存在(抵抗)→ 保持 OPEN。结算写
	// 失败只记日志(引擎事实已观察;行保持 OPEN 是下一趟的幂等入口)。
	removedSet := make(map[string]bool, len(removed))
	for _, id := range removed {
		removedSet[id] = true
	}
	frozen := make(map[string]bool, len(p.IDs))
	for _, id := range p.IDs {
		frozen[id] = true
	}
	var orphansReclaimed []string
	for _, o := range current {
		if !frozen[o.SnapshotID] {
			continue // 决策集未变时不会出现;防御面不越冻结集
		}
		var state string
		switch {
		case !present[o.SnapshotID]:
			// 冻结集成员在引擎重列里已缺席:外部消失/已被清理,不谎报
			// 成「本趟 forget 成功」。
			state = OrphanSnapshotProvenAbsent
		case removedSet[o.SnapshotID]:
			state = OrphanSnapshotReclaimed
		default:
			continue // still present (engine resistance): stays OPEN
		}
		orphansReclaimed = append(orphansReclaimed, o.SnapshotID)
		note := "reclaimed by explicit orphan reclaim (submitter " + p.Submitter + ")"
		if _, serr := SettleOrphanSnapshot(ctx, s.db, o.UID, state, note); serr != nil {
			log.Printf("protection: orphan snapshot %s settle %s: %v (the row stays OPEN for re-observation)", o.UID, state, serr)
		}
	}
	return landGCResult(p.TaskUID, removed, provenAbsent, stillPresent, orphansReclaimed, nil)
}
