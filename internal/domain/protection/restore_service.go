package protection

// restore_service.go — 恢复的运行服务面(naslo-lrj.3):预览(恢复前展示
// 来源/目标/覆盖范围/依赖)、提交(计划冻结进 params)、以及
// KindRestoreRun handler(执行面)。
//
// 执行面的门序(每一步都在下一步之前,发布前目标零触碰):
//
//	1. params 派生链复核(tag/pointUID/planKey 三条单向派生,伪造计划拒)
//	2. 账本行资格(ACTIVE/PRESENT/HEALTHY)
//	3. NX-0307 执行面复核:AnchoredItems 从引擎重新读回、对照账本锚;
//	   受理那次读回不证明执行这次——受理与执行之间被调包的 manifest 在
//	   这里 typed 拒绝,零目标触碰;
//	4. 覆盖 digest 复核:新推导 items 必须复现冻结的 CoverageDigest;
//	5. 选集再准入:冻结选集逐条对照新清单,不在清单内 = typed 拒绝,
//	   绝不放宽也绝不静默收窄;
//	6. 锚定执行面(naslo-o6gl):重开并钉住 Storage root(经 rootId 端口
//	   解析宿主路径,openat O_DIRECTORY|O_NOFOLLOW + fstat 锚),展示
//	   Target 与重解析锚一致性复核(计划锚与 planKey 派生互绑);
//	7. 冲突扫描:每个未发布 item 的最终路径经锚定 no-follow 探测,已占
//	   用 → RESTORE_CONFLICT(冲突 FAIL only,扫描先于任何引擎抽取);
//	8. 批抽取+逐 item 发布:带批量动词的引擎把剩余集(全部未发布
//	   items)在发布循环前一次 spawn 抽完(naslo-267,N spawn → 1);
//	   无批量动词的引擎保持 lrj.3 交错形状(抽一个发一个)——两条路径
//	   语义相同,只差 spawn 数与引擎内停车点,并存期都要绿;引擎只写
//	   run 私有暂存(按路径派发——派发路径在每次 spawn 前后对照钉扎暂
//	   存身份复验,被换名的链 typed 拒,引擎从不在被劫持链上运行);
//	   发布 = 暂存读回复证(类型+字节数对锚定清单,身份取自打开的 fd)
//	   → 文件经钉扎父 fd linkat 原子占位(EEXIST=冲突,绝不覆盖)→
//	   发布后终名身份复证(换入的替身回滚 unlink)→ 目录 mkdirat 链 →
//	   账本一行发布事实 → 进度一格;
//	9. 账本复核:已发布行数 == 决策 item 数(成功以读回复核为准);
//	10. 暂存清理(best-effort,锚定树清除,事实面在账本不在暂存)。
//
// resume:同一计划(planKey 相同)的重复执行沿 restore_items 接回——
// 已发布 item 跳过(批抽取同样只覆盖剩余集),未发布重做;中断
// (ErrUncertain/runner 停机)封存 interrupted,已发布部分不清零。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
)

// KindRestoreRun is the restore execution kind. RecoveryResume: the handler
// resumes from its own persisted per-item evidence (restore_items by
// planKey) — the §9 row "可以证明未派发或安全续做 → 按声明的恢复能力
// 继续原工作".
const KindRestoreRun = "protection.restore.run"

// RestoreDomain is the conflict domain of ONE recovery point's restore:
// 单 ACTIVE restore(旧仓 pin CAS 单赢家的 naslo 形状——同一恢复点的
// 恢复互斥由占用围栏承担,不同恢复点可并行)。
func RestoreDomain(pointUID string) string { return "protection.restore.point." + pointUID }

// PreviewRestore is the 恢复前展示 face: source, target, coverage and the
// dependency (the repository), derived from the same anchored read-back a
// submission freezes. No operation is created, no directory is touched.
func (s *Service) PreviewRestore(ctx context.Context, pointUID string, placement RestorePlacement, include []string) (RestorePreview, error) {
	_, preview, _, err := s.BuildRestorePlan(ctx, pointUID, placement, include)
	if err != nil {
		return RestorePreview{}, err
	}
	return preview, nil
}

// PreviewRestoreObject is the unified version-history face's 恢复前展示
// (naslo-dpt.2, §6.3 恢复支持原位置与其他已授权位置): one object of one
// recovery point, to its ORIGINAL location (original=true — the domain
// derives the target from the object's own placement and refuses a
// hand-picked one) or to an explicit target (original=false — the same
// isolated admission the backup restore face runs, with the selection
// narrowed to exactly the object).
func (s *Service) PreviewRestoreObject(ctx context.Context, pointUID string, object, target RestorePlacement, original bool) (RestorePreview, error) {
	_, preview, _, err := s.BuildRestoreObject(ctx, pointUID, object, target, original)
	return preview, err
}

// SubmitRestoreObject freezes the object restore into an operation. Both
// modes submit NORMAL: an in-place run structurally cannot replace content
// (conflict FAIL only; the publish act is a no-follow hard link, never a
// replace), so the confirmation gate the DANGEROUS class demands never
// triggers — §8.1 涉及覆盖时明确确认 has no overwrite capability to
// authorize here (the backup.go adjudication verbatim).
func (s *Service) SubmitRestoreObject(ctx context.Context, submitter, pointUID string, object, target RestorePlacement, original bool) (RestorePreview, operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return RestorePreview{}, operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	plan, preview, _, err := s.BuildRestoreObject(ctx, pointUID, object, target, original)
	if err != nil {
		return RestorePreview{}, operation.Operation{}, err
	}
	params, err := json.Marshal(plan)
	if err != nil {
		return RestorePreview{}, operation.Operation{}, fmt.Errorf("protection: encode restore plan: %w", err)
	}
	op, err := runner.Submit(ctx, operation.New{
		Kind:    KindRestoreRun,
		Target:  pointUID,
		Domains: []string{RestoreDomain(pointUID)},
		Params:  params,
		Subject: submitter,
		// Manual discipline (lrj.3): every submission is a fresh operation;
		// the ledger, not the idempotency key, carries the resume identity.
		IdempotencyKey: "protection:restore:" + plan.PlanKey + ":" + ids.NewHex(8),
	})
	if err != nil {
		return RestorePreview{}, operation.Operation{}, err
	}
	return preview, op, nil
}

// SubmitRestore freezes the plan into an operation and admits it. Each
// submission is its own operation (manual discipline: replay convergence
// is the scheduled slots', not manual runs') — the fence is the point
// conflict domain, and the ledger linkage is the plan's own PlanKey, so a
// re-submission of the same plan resumes its published facts. The target
// placement freezes BOTH shapes: the Storage anchor (rootId+rel) the
// executor pins and walks no-follow, and the display absolute path the
// isolation gates ran on.
func (s *Service) SubmitRestore(ctx context.Context, submitter, pointUID string, placement RestorePlacement, include []string) (RestorePreview, operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return RestorePreview{}, operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	plan, preview, _, err := s.BuildRestorePlan(ctx, pointUID, placement, include)
	if err != nil {
		return RestorePreview{}, operation.Operation{}, err
	}
	params, err := json.Marshal(plan)
	if err != nil {
		return RestorePreview{}, operation.Operation{}, fmt.Errorf("protection: encode restore plan: %w", err)
	}
	op, err := runner.Submit(ctx, operation.New{
		Kind:    KindRestoreRun,
		Target:  pointUID,
		Domains: []string{RestoreDomain(pointUID)},
		Params:  params,
		Subject: submitter,
		// Manual discipline (lrj.2): every submission is a fresh operation;
		// the ledger, not the idempotency key, carries the resume identity.
		IdempotencyKey: "protection:restore:" + plan.PlanKey + ":" + ids.NewHex(8),
	})
	if err != nil {
		return RestorePreview{}, operation.Operation{}, err
	}
	return preview, op, nil
}

// handleRestore is the KindRestoreRun handler: the gated pipeline above.
// The whole target side runs through the anchored workspace
// (restore_anchor_linux.go): the Storage root is re-opened and pinned at
// execution, every traversal/publish walks no-follow from the pinned fds —
// the gate→execution TOCTOU (a path component swapped to a symlink between
// admission and execution) dies at the first anchored walk, typed and
// zero-write.
func (s *Service) handleRestore(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p RestorePlan
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "protection: restore params are not a frozen restore plan", "cause", err.Error())
	}
	// Derivation-chain gates: a params doc whose identities disagree with
	// their one-way derivations is a forged plan (same posture as the
	// backup run's tag gate).
	if p.PointUID != PointUIDFor(p.RunKey) {
		return nil, errs.E(errs.CodeSchemaInvalid, "restore plan pointUid does not match the runKey derivation; refusing the plan")
	}
	if p.Tag != TagFor(p.PointUID) {
		return nil, errs.E(errs.CodeSchemaInvalid, "restore plan tag does not match the pointUid derivation; refusing the plan")
	}
	include, err := normalizeInclude(p.Include)
	if err != nil {
		return nil, err
	}
	planKey, err := PlanKeyForMode(p.PointUID, p.Target, include, p.InPlace)
	if err != nil {
		return nil, err
	}
	if planKey != p.PlanKey {
		return nil, errs.E(errs.CodeSchemaInvalid, "restore plan key does not match its own derivation; refusing the plan")
	}
	// Anchor gate (naslo-o6gl): a plan frozen before the anchored execution
	// face carries no Storage root anchor and cannot be executed honestly —
	// the path-based execution it describes is exactly the TOCTOU this face
	// closed. Refused (re-plan), never executed by path.
	if p.TargetRootID == "" {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"restore plan carries no Storage root anchor; the anchored execution face refuses it (re-plan)",
			"uid", p.PointUID)
	}

	// naslo-mjeb 执行期仓库隔离重推导(受理+执行 NX-0307 同款):受理那次
	// 的隔离证明不证明执行这一次——以引擎当下披露的真实位置对账计划
	// Target,空串=无法证明,fail-closed typed 拒绝,零目标触碰。
	if err := engineRepoIsolationGate(p.Target, s.engine.RepositoryLocation()); err != nil {
		return nil, err
	}

	// Ledger eligibility (the point of record, re-read at execution).
	point, found, err := PointByUID(ctx, s.db, p.PointUID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errs.E(errs.CodeNotFound, "recovery point not found", "uid", p.PointUID)
	}
	if err := restoreEligible(point); err != nil {
		return nil, err
	}
	// The anchor of record must be the plan's anchor: a plan frozen
	// against a different anchoring is not this point's plan.
	if point.ManifestDigest != p.AnchorDigest || point.SnapshotID != p.SnapshotID {
		return nil, errs.E(errs.CodeVersionConflict,
			"restore plan anchor disagrees with the ledger row; refusing the plan", "uid", p.PointUID)
	}

	// NX-0307 execution-face re-read: derive from the engine's own
	// read-back NOW and gate against the ledger anchor. This is the second
	// stage of the two-stage decision re-verifying the first stage's
	// fingerprint; a manifest swapped between admission and execution dies
	// HERE, before the target is touched.
	manifest, err := s.engine.AnchoredItems(ctx, p.Tag, p.SnapshotID, point.ManifestDigest)
	if err != nil {
		return nil, errs.E(errs.CodeObservationStale,
			"execution read-back is not provably the anchored point; restore refused before any target write",
			"uid", p.PointUID, "cause", err.Error())
	}
	coverageDigest, err := CoverageDigestFor(manifest)
	if err != nil {
		return nil, err
	}
	if coverageDigest != p.CoverageDigest {
		return nil, errs.E(errs.CodeObservationStale,
			"frozen coverage no longer matches the anchored manifest; re-plan, never widen",
			"uid", p.PointUID)
	}
	if err := decidable(manifest.Items); err != nil {
		return nil, err
	}

	// Selection re-admission: the frozen selection is UNTRUSTED — every
	// selected path must be an exact item of THIS read-back. Unknown paths
	// are typed refusals: never widened, never silently narrowed.
	known := make(map[string]bool, len(manifest.Items))
	for _, it := range manifest.Items {
		known[it.RelativePath] = true
	}
	for _, in := range include {
		if !known[in] {
			return nil, errs.E(errs.CodeObservationStale,
				"selected path is not in the anchored coverage; the selection is stale, re-plan",
				"path", in)
		}
	}
	decided := make([]ManifestItem, 0, len(manifest.Items))
	for _, it := range manifest.Items {
		if len(include) == 0 || selectionContains(include, it.RelativePath) {
			decided = append(decided, it)
		}
	}

	// Resume leg: the plan's published facts are the authority for what is
	// already at the target. 已发布跳过,未发布重做.
	published, err := PublishedItems(ctx, s.db, p.PlanKey)
	if err != nil {
		return nil, err
	}
	doneSet := publishedRelPaths(published)

	// The anchored execution face (naslo-o6gl): re-resolve the frozen
	// rootId through the port, re-open and PIN the Storage root. From here
	// every target-side act resolves through pinned fds, no-follow — the
	// absolute Target is never resolved again. The display consistency gate
	// binds the anchor to the planKey derivation: Target (which the planKey
	// digests) must equal Join(pinned host, TargetRel), so a swapped anchor
	// leg trips this gate or the planKey gate.
	ws, err := s.openAnchoredTarget(ctx, p)
	if err != nil {
		return nil, err
	}
	defer ws.close()

	// Conflict scan (冲突 FAIL only) BEFORE any engine extraction: every
	// not-yet-published decided item's final path must be free. The scan
	// never touches anything — it is the gate that keeps the engine's own
	// overwrite semantics out of the picture (real restic silently
	// overwrites; pinned by the vertical). Anchored: the probe resolves
	// no-follow from the pinned root, so a swapped component is a typed
	// refusal here, never a scan of an alien tree.
	var conflicts []string
	for _, it := range decided {
		if doneSet[it.RelativePath] {
			continue
		}
		st, err := ws.probeRootRel(anchorRelJoin(p.TargetRel, it.RelativePath))
		if err != nil {
			return nil, err
		}
		if st.Present {
			conflicts = append(conflicts, it.RelativePath)
		}
	}
	if len(conflicts) > 0 {
		return nil, errs.E(CodeRestoreConflict,
			"restore target holds content at decided item paths; the run never overwrites (冲突 FAIL only): "+boundedIDList(conflicts),
			"count", fmt.Sprint(len(conflicts)), "planKey", p.PlanKey)
	}

	// The remaining set (the resume leg's output): decided items without
	// published facts. The ledger, not the staging, is the resume truth —
	// staging is reset fresh below and the extraction covers ONLY this
	// remaining set (已发布不重抽).
	remaining := make([]ManifestItem, 0, len(decided))
	for _, it := range decided {
		if !doneSet[it.RelativePath] {
			remaining = append(remaining, it)
		}
	}

	// 写面配额闸(naslo-hyrb):发布腿的净增长判定先于任何目标侧效果
	//(ensureTargetDir/staging/引擎抽取/link 全在其后)。声明量 = 剩余集
	// 文件字节和(冲突扫描已证发布路径全部缺席——非覆盖恢复的增长就是
	// 落地字节;resume 腿只声明剩余:已发布 item 的续做不是新写入)。
	// 拒绝 typed 透传(STORAGE_QUOTA_EXCEEDED / OBSERVATION_STALE),目标
	// 零效果,run FAIL(确定性失败:解除超限后 re-run,盲重试永不自愈)。
	var restoreBytes int64
	for _, it := range remaining {
		if it.Type != "dir" {
			restoreBytes += it.Size
		}
	}
	if err := restoreQuotaEvaluate(ctx, p.Target, restoreBytes); err != nil {
		return nil, err
	}

	// Run-private staging inside the pinned target: extraction lands here
	// and publication moves bytes out (same-filesystem, link-able — the
	// dev checks refuse a cross-device staging). Anchored reset+create:
	// fresh per attempt, the ledger is the resume truth.
	if err := ws.ensureTargetDir(); err != nil {
		return nil, err
	}
	if err := ws.ensureStagingDir(stagingDirName(p.PlanKey)); err != nil {
		return nil, err
	}
	defer func() {
		if err := ws.cleanupStaging(); err != nil {
			log.Printf("protection: staging cleanup of %s: %v", ws.stagingName, err)
		}
	}()
	staging := ws.engineStagingPath()

	// ONE extraction pass over the whole remaining set, BEFORE the publish
	// loop (naslo-267): batch-capable engines spawn once. The engine writes
	// ONLY staging (by path — the engine dispatch path is verified against
	// the pinned staging identity before and after every spawn: a swapped
	// component is a typed refusal, the engine never runs on a hijacked
	// chain). Engines WITHOUT the batch verb keep the lrj.3 interleaved
	// shape — extract one, publish one, inside the loop below — so the
	// per-item seal point and resume semantics are unchanged: the two paths
	// are semantically identical, they differ only in spawn count, and both
	// stay green while they coexist.
	var batch BatchRestorer
	streamed := false
	if dumper, ok := s.engine.(StreamDumper); ok {
		streamed = true
		if len(remaining) > 0 {
			if err := extractManifestDump(ctx, dumper, p.SnapshotID, manifest.Root, manifest.Items, remaining, ws); err != nil {
				if errors.Is(err, ErrUncertain) {
					return nil, s.sealInterrupted(ctx, op.ID, "restore extraction outcome cannot be proven: "+err.Error())
				}
				if ctxErr(err) {
					return nil, err
				}
				return nil, fmt.Errorf("protection: manifest-bound dump extraction: %w", err)
			}
		}
	} else if be, ok := s.engine.(BatchRestorer); ok {
		batch = be
		if len(remaining) > 0 {
			if err := ws.verifyEngineStagingPath(); err != nil {
				return nil, err
			}
			if err := extractBatch(ctx, be, p.SnapshotID, staging, restoreIncludes(manifest.Root, remaining)); err != nil {
				if errors.Is(err, ErrUncertain) {
					return nil, s.sealInterrupted(ctx, op.ID, "restore extraction outcome cannot be proven: "+err.Error())
				}
				return nil, err
			}
			if err := ws.verifyEngineStagingPath(); err != nil {
				return nil, err
			}
		}
	}

	store := operation.NewStore(s.db)
	total := int64(len(decided))
	var newlyPublished int
	for i, it := range decided {
		if err := ctx.Err(); err != nil {
			return nil, err // cooperative exit; the runner lands the state
		}
		if doneSet[it.RelativePath] {
			if _, err := store.SetProgress(ctx, op.ID, op.ClaimEpoch, int64(i+1), total); err != nil {
				return nil, err
			}
			continue
		}
		if batch == nil && !streamed {
			// Per-item fallback: the pre-batch lrj.3 extraction verb,
			// inline in the publish loop exactly as it always ran, with
			// the same staging-path verification around the spawn.
			if err := ws.verifyEngineStagingPath(); err != nil {
				return nil, err
			}
			if err := extractOne(ctx, s.engine, p.SnapshotID, staging, manifest.Root, it.RelativePath); err != nil {
				if errors.Is(err, ErrUncertain) {
					return nil, s.sealInterrupted(ctx, op.ID, "restore extraction outcome cannot be proven: "+err.Error())
				}
				return nil, err
			}
			if err := ws.verifyEngineStagingPath(); err != nil {
				return nil, err
			}
		}
		if err := s.publishStaged(ctx, p, ws, manifest.Root, it); err != nil {
			return nil, err
		}
		newlyPublished++
		if _, err := store.SetProgress(ctx, op.ID, op.ClaimEpoch, int64(i+1), total); err != nil {
			return nil, err
		}
	}

	// Ledger re-read (写后必观察): the published set must now cover every
	// decided item — success is the ledger's read-back, never the loop's
	// quiet completion.
	final, err := PublishedItems(ctx, s.db, p.PlanKey)
	if err != nil {
		return nil, err
	}
	// 写后单 scope du 观察(naslo-hyrb):有落地才观察;失败由装配留痕,
	// 不翻转结算(观察是台账校准,不是写的一部分)。
	if newlyPublished > 0 {
		restoreQuotaRecord(ctx, p.Target)
	}
	if len(final) != len(decided) {
		return nil, errs.E(errs.CodeInternal,
			"restore ledger does not cover the decided set after publication; refusing success",
			"published", fmt.Sprint(len(final)), "decided", fmt.Sprint(len(decided)))
	}

	skipped := len(decided) - newlyPublished
	return marshalResult(restoreResult{
		PointUID:       p.PointUID,
		PlanKey:        p.PlanKey,
		Target:         p.Target,
		Total:          len(decided),
		Published:      newlyPublished,
		SkippedResume:  skipped,
		CoverageDigest: p.CoverageDigest,
	})
}

// openAnchoredTarget resolves the frozen plan's rootId through the port,
// pins the Storage root, and proves the display Target still names the
// anchored (rootId, rel) pair: Target (digested by the planKey) must equal
// Join(pinned host, TargetRel). A binding that moved between admission and
// execution — or any params swap of one anchor leg — refuses here.
func (s *Service) openAnchoredTarget(ctx context.Context, p RestorePlan) (*restoreWorkspace, error) {
	ws, err := openRestoreWorkspace(ctx, s.restoreRootsOf(), p.TargetRootID, p.TargetRel)
	if err != nil {
		return nil, err
	}
	if want := filepath.Join(ws.root.path, filepath.FromSlash(p.TargetRel)); want != filepath.Clean(p.Target) {
		ws.close()
		return nil, errs.E(errs.CodeObservationStale,
			"restore plan display target disagrees with the re-resolved Storage root; re-plan (binding moved or anchor swapped)",
			"rootId", p.TargetRootID, "target", p.Target)
	}
	return ws, nil
}

// restoreIncludes renders the remaining set as the include list the engine
// grammar speaks (absolute snapshot paths, root+"/"+rel, manifest order).
func restoreIncludes(root string, remaining []ManifestItem) []string {
	includes := make([]string, 0, len(remaining))
	for _, it := range remaining {
		includes = append(includes, root+"/"+it.RelativePath)
	}
	return includes
}

// extractBatch runs ONE batch extraction spawn (naslo-267) with the typed
// translation both extraction shapes share. The quiet receipt proves
// nothing: every item is proven per item by the publish face's staged
// read-back. The engine writes ONLY staging.
func extractBatch(ctx context.Context, be BatchRestorer, snapshotID, staging string, includes []string) error {
	if _, err := be.RestoreItems(ctx, snapshotID, staging, includes); err != nil {
		if errors.Is(err, ErrUncertain) {
			return err // the caller seals interrupted
		}
		if ctxErr(err) {
			return err // cooperative cancellation keeps its shape
		}
		return fmt.Errorf("protection: batch extraction of %d items: %w", len(includes), err)
	}
	return nil
}

// extractOne runs ONE per-item extraction (the pre-batch lrj.3 verb, kept
// verbatim for engines without the batch verb) with the same translation.
func extractOne(ctx context.Context, e Engine, snapshotID, staging, root, rel string) error {
	if _, err := e.RestoreItem(ctx, snapshotID, staging, root+"/"+rel); err != nil {
		if errors.Is(err, ErrUncertain) {
			return err // the caller seals interrupted
		}
		if ctxErr(err) {
			return err // cooperative cancellation keeps its shape
		}
		return fmt.Errorf("protection: extraction of %s: %w", rel, err)
	}
	return nil
}

// publishStaged publishes ONE staged item through the anchored publish
// face (naslo-o6gl). The staged bytes are the item's proof: they are read
// back (no-follow, identity off the opened fd) against the anchored
// manifest BEFORE anything moves to the final path, and the final publish
// resolves through pinned parent fds on both ends.
func (s *Service) publishStaged(ctx context.Context, p RestorePlan, ws *restoreWorkspace, manifestRoot string, it ManifestItem) error {
	stagedRel, err := anchorStagedRel(manifestRoot, it.RelativePath)
	if err != nil {
		return err
	}
	switch it.Type {
	case "dir":
		// The staged read-back must be the anchored directory node —
		// resolved no-follow from the pinned staging (a swapped-in symlink
		// at any staged component is a typed refusal, never a publish).
		st, err := ws.probeStaged(stagedRel)
		if err != nil {
			if errs.Is(err, errs.CodeNotFound) {
				// The engine may exit 0 having extracted nothing (real
				// restic does for a matchless include) — the missing staged
				// bytes are a typed failure, never a skip, never a
				// fabricated publish.
				return errs.E(errs.CodeDependencyBlocked,
					"extraction did not produce the staged item; the run refuses to publish unproven bytes",
					"path", it.RelativePath)
			}
			return err
		}
		if !st.Present {
			// The engine may exit 0 having extracted nothing (real restic
			// does for a matchless include) — the missing staged bytes are
			// a typed failure, never a skip, never a fabricated publish.
			return errs.E(errs.CodeDependencyBlocked,
				"extraction did not produce the staged item; the run refuses to publish unproven bytes",
				"path", it.RelativePath)
		}
		if !st.IsDir {
			return errs.E(errs.CodeDependencyBlocked,
				"staged item is not the anchored directory node", "path", it.RelativePath)
		}
		// Directory names publish as directories. The conflict gate ran
		// before extraction; mkdirat over a raced-in directory is
		// non-destructive and therefore acceptable at this face (files are
		// the strict no-replace case below). Anchored: every segment is
		// opened O_NOFOLLOW — a swapped-in symlinked segment refuses,
		// never redirects the mkdir chain.
		if err := ws.mkdirAllTargetRel(it.RelativePath); err != nil {
			return err
		}
	default:
		// Open the staged leaf O_NOFOLLOW and take the identity off the
		// opened fd (the publish proof axis): a symlinked staged leaf is
		// an ELOOP refusal (never chmod'd through, never linked).
		fd, st, err := ws.openStaged(stagedRel)
		if err != nil {
			if errs.Is(err, errs.CodeNotFound) {
				// The engine may exit 0 having extracted nothing (real
				// restic does for a matchless include) — the missing staged
				// bytes are a typed failure, never a skip, never a
				// fabricated publish.
				return errs.E(errs.CodeDependencyBlocked,
					"extraction did not produce the staged item; the run refuses to publish unproven bytes",
					"path", it.RelativePath)
			}
			return err
		}
		if !st.IsRegular {
			ws.closeStaged(fd)
			return errs.E(errs.CodeDependencyBlocked,
				"staged item is not a regular file where the anchored manifest carries a file", "path", it.RelativePath)
		}
		if st.Size != it.Size {
			ws.closeStaged(fd)
			return errs.E(errs.CodeDependencyBlocked,
				"staged bytes disagree with the anchored manifest size",
				"path", it.RelativePath, "staged", fmt.Sprint(st.Size), "anchored", fmt.Sprint(it.Size))
		}
		// The publish carries names and contents only: privilege bits
		// (setuid/setgid/sticky) never survive a restore — the snapshot may
		// carry another host's or a pre-hardening era's bits
		// (NAMES_CONTENTS_ONLY red line, restore.go). The staged inode is
		// normalized via the OPENED FD (man 2 fchmodat: Linux ignores
		// AT_SYMLINK_NOFOLLOW; an fd cannot be redirected by a name swap)
		// BEFORE the link (the link shares the inode), so the final path
		// never exposes a privileged window. The mode covered by the snapshot
		// digest supplies ordinary rwx bits; legacy/test manifests without
		// mode use parser-validated tar bits or private staging bits.
		publishPerm := ws.stagedPublishPerm(stagedRel, st.Perm)
		if it.Mode != nil {
			publishPerm = *it.Mode
		}
		if err := ws.chmodStaged(fd, publishPerm); err != nil {
			ws.closeStaged(fd)
			return err
		}
		ws.closeStaged(fd)
		// Parent directories are structure, not content: a narrowed
		// selection may skip the ancestor items, so the publish creates the
		// parent chain (anchored mkdirat from the pinned target; never a
		// content overwrite). Then the atomic no-replace publish through
		// pinned parent fds, and the post-link identity re-verification (a
		// swapped staged name would have linked a stand-in — rolled back,
		// refused). EEXIST at the final name = raced-in conflict, never a
		// replace.
		if err := ws.mkdirAllTargetRel(anchorParentRel(it.RelativePath)); err != nil {
			return err
		}
		if err := ws.publishLinkedFile(stagedRel, it.RelativePath, st); err != nil {
			return err
		}
	}
	if err := RecordPublishedItem(ctx, s.db, newRestoreItemFacts(p.PlanKey, p.PointUID, it, time.Now())); err != nil {
		if errs.Is(err, errs.CodeAlreadyExists) {
			// The insert race's loser (crash between rename and insert on a
			// previous attempt): the fact is already on the books — verify
			// it is the same fact, never double-publish.
			rows, gerr := PublishedItems(ctx, s.db, p.PlanKey)
			if gerr != nil {
				return gerr
			}
			for _, row := range rows {
				if row.RelPath == it.RelativePath && row.ItemType == it.Type && row.ItemSize == it.Size {
					return nil
				}
			}
			return errs.E(errs.CodeVersionConflict,
				"published ledger row for this path disagrees with the anchored item", "path", it.RelativePath)
		}
		return err
	}
	return nil
}

// anchorStagedRel renders one item's staging-relative path: the engine
// materializes the snapshot's ABSOLUTE source path under the staging
// (staging + root + rel; pinned by the real-binary probe), so the staged
// rel is the manifest root's segments joined with the item rel. Every
// segment is anchor-validated — a manifest root carrying "." or ".."
// (previously a latent escape in the Join arithmetic) is refused here.
func anchorStagedRel(manifestRoot, itemRel string) (string, error) {
	rel := anchorRelJoin(strings.Trim(manifestRoot, "/"), itemRel)
	if _, err := anchorSegs(rel); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			"restore manifest root is not an anchorable path; refusing the staged read-back",
			"root", manifestRoot, "cause", err.Error())
	}
	return rel, nil
}

// selectionContains reports whether the sorted selection contains path
// exactly (an empty selection means "the whole coverage" and never lands
// here — decided is built from the manifest for that case).
func selectionContains(include []string, path string) bool {
	for _, in := range include {
		if in == path {
			return true
		}
	}
	return false
}

// ctxErr reports whether err is a cooperative-cancellation shape (the
// handler re-returns it verbatim so the runner can land
// cancelled/interrupted by its own ordering rules).
func ctxErr(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// restoreResult is the KindRestoreRun result JSON.
type restoreResult struct {
	PointUID       string `json:"pointUid"`
	PlanKey        string `json:"planKey"`
	Target         string `json:"target"`
	Total          int    `json:"total"`
	Published      int    `json:"published"`
	SkippedResume  int    `json:"skippedResume"`
	CoverageDigest string `json:"coverageDigest"`
}
