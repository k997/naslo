package protection

// external_restore.go — 外部仓库的恢复出口(naslo-dpt.4,architecture.md
// §8.1「恢复采用非破坏性的历史读取/复制」「成功以数据读回复核为准」)。
//
// 与 dpt.1 覆盖恢复的边界差异(有意的):外部仓库恢复没有 overwrite 词。
// dpt.1 的覆盖恢复服务"原位置恢复"(快照的历史落回同一空间,安全快照
// 前置);外部仓库的"原位置"在用户的仓库里,NAS 永不写仓库——所以这里
// 只有一种恢复:复制到显式目标、暂存隔离、逐 item 发布、绝不覆盖。
// 目标与仓库位置交叠(双向)在门口 typed 拒绝(恢复默认隔离语义)。
//
// 门序(每一步都在下一步之前,第一次目标写入前零触碰;与
// snapshot_restore.go 同构,机制自足不跨文件依赖):
//
//	1. params 派生链复核(planKey 单向派生,伪造计划拒)
//	2. 登记重解析(停止管理立即生效:注销后执行面拒绝)
//	3. 凭据开启(密封引用 → 材料,仅进程内存)与会话重开
//	4. 快照在册重读(引擎重列,缺席 = typed NOT_FOUND)
//	5. 覆盖重推导 + digest 对照(NX-0307:受理那次读回不证明执行这次)
//	6. 占用集重扫 + scope digest 对照(冲突 FAIL only)
//	7. 引擎整份提取进 run 私有暂存(目标内 staging 目录,唯一引擎可写
//	   面;提取形态 = restic dump --archive tar 的 stdout 流,受限解析器
//	   逐节点对锚定清单验收——引擎不接收任何暂存路径;naslo-881w 更正:
//	   早期「restore 在暂存下重建绝对路径层级」的形态已废弃)
//	8. 暂存走读:每个节点必须在锚定覆盖内、必须 file/dir、文件字节数
//	   必须与锚定条目一致(引擎少交/多交/夹带都拒)——暂存读回是唯一
//	   发布证明,引擎回执只是 tally
//	9. 发布循环:目录先以受限临时权限建立,文件按锚定清单 chmod 普通
//	   rwx 位后 os.Link 原子占位;所有目录在子项发布后按清单恢复普通
//	   rwx 位。EEXIST = 冲突,绝不 rename 覆盖;setuid/setgid/sticky 不复活。
//
// resume 语义:KindExternalRestore 声明 RecoveryUnknown(与
// KindSnapshotRestore 同款):逐 item 发布没有账本面,中途被杀无法证明
// 走到哪;boot 封存 interrupted、保留占用;重进必须 re-plan(取消是
// 请求,已发布前缀不清零)。
//
// 登记 ≠ 接管在这里的形状:恢复永不触碰仓库本体(只读提取),结果不
// 改仓库,注册表不记账(外部仓库的恢复点台账归用户自己的工具)。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
)

// KindExternalRestore is the external-restore execution kind
// ("protection.external.restore"); RecoveryUnknown (see RegisterKinds).
const KindExternalRestore = "protection.external.restore"

// ExternalRestoreDomain is the conflict domain of ONE external repository's
// restore runs (同一仓库的恢复互斥;不同仓库可并行).
func ExternalRestoreDomain(repoUID string) string { return "protection.external.repo." + repoUID }

// MaxExternalCoverageNodes bounds the coverage walk AND the staged walk:
// beyond it the face refuses (honest bound, never silent truncation — the
// plan must describe the WHOLE coverage or not exist).
const MaxExternalCoverageNodes = 100000

// ExternalRestorePlan is the frozen decision of one external restore (the
// operation params document). No overwrite field exists: the only mode is
// non-destructive copy. Every identity re-derives at execution.
type ExternalRestorePlan struct {
	RepoUID        string `json:"repoUid"`
	SnapshotID     string `json:"snapshotId"`
	Target         string `json:"target"`
	TargetRootID   string `json:"targetRootId"`
	TargetRel      string `json:"targetRel"`
	CoverageDigest string `json:"coverageDigest"`
	ScopeDigest    string `json:"scopeDigest"`
	PlanKey        string `json:"planKey"`
	// Submission is a replay receipt for API-created operations. It is stored
	// atomically with the operation so a restart can reproduce the accepted
	// response without re-reading a target that may now contain published data.
	// It is excluded from PlanKey and does not affect execution decisions.
	Submission *ExternalRestoreSubmission `json:"submission,omitempty"`
}

// ExternalRestoreSubmission stores only the request signature and original
// preview needed to reconnect a transport retry to its durable operation.
type ExternalRestoreSubmission struct {
	RequestHash string                 `json:"requestHash"`
	Preview     ExternalRestorePreview `json:"preview"`
}

// ExternalRestorePreview is the 恢复前展示 face (§8.1 来源/目标/覆盖范
// 围): the coverage as the engine's inventory projects it and the occupied
// set (always a refusal reason here — there is no overwrite confirmation
// to freeze).
type ExternalRestorePreview struct {
	RepoUID        string              `json:"repoUid"`
	SnapshotID     string              `json:"snapshotId"`
	SnapshotTime   string              `json:"snapshotTime,omitempty"`
	Target         string              `json:"target"`
	TargetRootID   string              `json:"targetRootId"`
	TargetRel      string              `json:"targetRel"`
	Coverage       []ManifestItem      `json:"coverage"`
	CoverageDigest string              `json:"coverageDigest"`
	Occupied       []SnapshotScopeItem `json:"occupied"`
	ScopeDigest    string              `json:"scopeDigest"`
	PlanKey        string              `json:"planKey"`
}

// externalRestoreResult is the KindExternalRestore result JSON.
type externalRestoreResult struct {
	RepoUID    string `json:"repoUid"`
	SnapshotID string `json:"snapshotId"`
	Target     string `json:"target"`
	Total      int    `json:"total"`
	Published  int    `json:"published"`
}

// ExternalRestorePlanKeyFor derives the deterministic plan identity: sha256
// over the canonical JSON of every decision fact. Any changed fact is a
// different plan.
func ExternalRestorePlanKeyFor(p ExternalRestorePlan) (string, error) {
	b, err := jsonx.CanonicalJSON(struct {
		RepoUID        string `json:"repoUid"`
		SnapshotID     string `json:"snapshotId"`
		Target         string `json:"target"`
		TargetRootID   string `json:"targetRootId"`
		TargetRel      string `json:"targetRel"`
		CoverageDigest string `json:"coverageDigest"`
		ScopeDigest    string `json:"scopeDigest"`
	}{p.RepoUID, p.SnapshotID, p.Target, p.TargetRootID, p.TargetRel, p.CoverageDigest, p.ScopeDigest})
	if err != nil {
		return "", errs.E(errs.CodeInternal, "protection: external restore plan is not canonicalizable")
	}
	return "xrs-" + jsonSHA256Hex(b)[:20], nil
}

// scanExternalOccupiedAnchored derives the occupied set from the pinned
// Storage root. Every probe is root-relative and no-follow; replacement of
// a path component by a symlink or a mount crossing is refused.
func scanExternalOccupiedAnchored(coverage []ManifestItem, ws *restoreWorkspace, targetRel string) ([]SnapshotScopeItem, error) {
	var out []SnapshotScopeItem
	for _, it := range coverage {
		st, err := ws.probeRootRel(anchorRelJoin(targetRel, it.RelativePath))
		if err != nil {
			return nil, fmt.Errorf("protection: conflict scan of %s: %w", it.RelativePath, err)
		}
		if !st.Present {
			continue
		}
		if it.Type == "dir" && st.IsDir {
			continue
		}
		out = append(out, SnapshotScopeItem{RelPath: it.RelativePath, Size: st.Size})
	}
	return sortedScope(out), nil
}

func validateExternalRestoreAddress(p RestorePlacement) error {
	// Abs is resolved from the currently pinned root below; validate the
	// frozen root identity and relative-path grammar here.
	if err := validatePlacement(RestorePlacement{
		RootID: p.RootID, Rel: p.Rel, Abs: "/external-restore-target",
	}, "external restore"); err != nil {
		return err
	}
	for _, seg := range strings.Split(p.Rel, "/") {
		if reservedNamespaceSegments[seg] {
			return errs.E(errs.CodeSchemaInvalid,
				"external restore target must not address a reserved Storage namespace",
				"field", "targetRel", "segment", seg)
		}
	}
	return nil
}

func validateExternalTargetPath(ws *restoreWorkspace, rel string) error {
	st, err := ws.probeRootRel(rel)
	if err != nil {
		return err
	}
	if st.Present && (!st.IsDir || st.IsLink) {
		return errs.E(errs.CodePermissionDenied,
			"external restore target must resolve to a directory inside its Storage root; symlinks and non-directories are refused",
			"targetRel", rel)
	}
	return nil
}

// verifyExternalTargetPath detects a replaced/moved target chain before
// each publication. Operations still use the pinned target fd, so a raced
// symlink cannot redirect the write outside the root.
func verifyExternalTargetPath(ws *restoreWorkspace) error {
	if ws.target == nil {
		return errs.E(errs.CodeInternal, "protection: external restore target is not pinned")
	}
	if ws.targetRel == "" {
		if ws.target.dev == ws.root.dir.dev && ws.target.ino == ws.root.dir.ino {
			return nil
		}
		return errs.E(errs.CodeObservationStale, "external restore target no longer resolves to its pinned Storage root")
	}
	st, err := ws.probeRootRel(ws.targetRel)
	if err != nil {
		return err
	}
	if !st.Present || !st.IsDir || st.IsLink || st.Dev != ws.target.dev || st.Ino != ws.target.ino {
		return errs.E(errs.CodeObservationStale,
			"external restore target no longer resolves to the pinned directory; refusing publication",
			"targetRel", ws.targetRel)
	}
	return nil
}

// validateExternalRestoreTarget pins the target grammar AND the isolation
// gates against the registered repository: absolute, within the byte
// budget, never flag-shaped or NUL-bearing, never the filesystem root, and
// never overlapping the repository location in EITHER direction (restoring
// into the repository corrupts it; restoring the repository under the
// target publishes over it — 恢复默认隔离,双向都拒).
func validateExternalRestoreTarget(target, repository string) error {
	switch {
	case target == "":
		return errs.E(errs.CodeSchemaInvalid, "external restore requires a target directory")
	case !strings.HasPrefix(target, "/"):
		return errs.E(errs.CodeSchemaInvalid, "external restore target must be an absolute path", "target", target)
	case strings.HasPrefix(target, "-"):
		return errs.E(errs.CodeSchemaInvalid, "external restore target must not start with '-' (flag-shaped)", "target", target)
	case strings.ContainsRune(target, 0):
		return errs.E(errs.CodeSchemaInvalid, "external restore target must not contain NUL")
	case len(target) > maxPathBudget:
		return errs.E(errs.CodeSchemaInvalid, "external restore target exceeds the 4096-byte budget")
	case filepath.Clean(target) == "/":
		return errs.E(errs.CodeSchemaInvalid, "external restore target must not be the filesystem root")
	}
	f := filepath.Clean(repository)
	t := filepath.Clean(target)
	if t == f || strings.HasPrefix(t, f+"/") {
		return errs.E(errs.CodeSchemaInvalid,
			"external restore target must be isolated from the registered repository (恢复默认隔离)",
			"target", target)
	}
	if strings.HasPrefix(f, t+"/") {
		return errs.E(errs.CodeSchemaInvalid,
			"external restore target must not contain the registered repository (恢复默认隔离)",
			"target", target)
	}
	return nil
}

// projectExternalCoverage projects the engine's inventory into the restore
// coverage: absolute snapshot paths trimmed to staging-relative rel paths
// (the layout the engine rebuilds under the staging dir — pinned by the
// vertical), the NAMES_CONTENTS_ONLY whitelist (a special node anywhere in
// the inventory refuses the WHOLE restore — the publish face does not do
// selective skipping), the relative-path grammar, sorted, duplicate-free.
// The "/" root node is pure structure and refused as a coverage item only
// via the grammar (rel "" is not a path).
func projectExternalCoverage(nodes []ExternalNode) ([]ManifestItem, error) {
	items := make([]ManifestItem, 0, len(nodes))
	seen := map[string]bool{}
	for _, n := range nodes {
		if len(items) >= MaxExternalCoverageNodes {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"external snapshot coverage exceeds the restore face budget; the plan refuses to describe a truncated coverage",
				"limit", fmt.Sprint(MaxExternalCoverageNodes))
		}
		if !strings.HasPrefix(n.Path, "/") {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"the engine inventory carries a non-absolute path; the read-back is unusable",
				"path", n.Path)
		}
		rel := strings.TrimPrefix(n.Path, "/")
		if rel == "" {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"the snapshot inventory carries the filesystem root; the restore face refuses to reproduce it",
				"path", n.Path)
		}
		if seen[rel] {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"the engine inventory carries a duplicate path; the read-back is ambiguous",
				"path", n.Path)
		}
		seen[rel] = true
		var mode *uint32
		if n.Mode != nil {
			ordinary := *n.Mode & 0o777
			mode = &ordinary
		} else if n.Type == "file" || n.Type == "dir" {
			return nil, errs.E(errs.CodeDependencyBlocked,
				"external snapshot inventory omits an anchored rwx mode; restore refuses an incomplete manifest",
				"path", rel)
		}
		items = append(items, ManifestItem{RelativePath: rel, Type: n.Type, Size: n.Size, Mode: mode})
	}
	if err := decidable(items); err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].RelativePath < items[j].RelativePath })
	return items, nil
}

// buildExternalRestorePlan is the shared admission derivation of
// PreviewExternalRestore and SubmitExternalRestore (one face, one
// derivation): registration resolve, isolation gates, snapshot presence
// via a fresh engine re-list, coverage projection, occupied scan, plan
// key. Nothing here touches the target beyond lstats.
func (s *Service) buildExternalRestorePlan(ctx context.Context, repoUID, snapshotID string, target RestorePlacement) (ExternalRestorePlan, ExternalRestorePreview, error) {
	entry, session, snaps, err := s.resolveExternalSnapshot(ctx, repoUID, snapshotID)
	if err != nil {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, err
	}
	if err := validateExternalRestoreAddress(target); err != nil {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, err
	}
	ws, err := openRestoreWorkspace(ctx, s.restoreRootsOf(), target.RootID, target.Rel)
	if err != nil {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, err
	}
	defer ws.close()
	resolvedTarget := filepath.Clean(filepath.Join(ws.root.path, filepath.FromSlash(target.Rel)))
	if target.Abs != "" && resolvedTarget != filepath.Clean(target.Abs) {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, errs.E(errs.CodeObservationStale,
			"external restore display target disagrees with the re-resolved Storage root; re-plan",
			"rootId", target.RootID, "target", target.Abs)
	}
	if err := validateExternalRestoreTarget(resolvedTarget, entry.Location); err != nil {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, err
	}
	if err := validateExternalTargetPath(ws, target.Rel); err != nil {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, err
	}
	var snapTime string
	for _, sn := range snaps {
		if sn.ID == snapshotID {
			snapTime = sn.Time
			break
		}
	}
	coverage, err := s.deriveExternalCoverage(ctx, session, snapshotID)
	if err != nil {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, err
	}
	coverageDigest, err := CoverageDigestFor(AnchoredManifest{Items: coverage})
	if err != nil {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, err
	}
	occupied, err := scanExternalOccupiedAnchored(coverage, ws, target.Rel)
	if err != nil {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, err
	}
	scopeDigest, err := scopeDigestFor(occupied)
	if err != nil {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, err
	}
	plan := ExternalRestorePlan{
		RepoUID:        repoUID,
		SnapshotID:     snapshotID,
		Target:         resolvedTarget,
		TargetRootID:   target.RootID,
		TargetRel:      target.Rel,
		CoverageDigest: coverageDigest,
		ScopeDigest:    scopeDigest,
	}
	planKey, err := ExternalRestorePlanKeyFor(plan)
	if err != nil {
		return ExternalRestorePlan{}, ExternalRestorePreview{}, err
	}
	plan.PlanKey = planKey
	preview := ExternalRestorePreview{
		RepoUID:        repoUID,
		SnapshotID:     snapshotID,
		SnapshotTime:   snapTime,
		Target:         plan.Target,
		TargetRootID:   target.RootID,
		TargetRel:      target.Rel,
		Coverage:       coverage,
		CoverageDigest: coverageDigest,
		Occupied:       occupied,
		ScopeDigest:    scopeDigest,
		PlanKey:        planKey,
	}
	return plan, preview, nil
}

// resolveExternalSnapshot re-resolves the registration, opens a fresh
// session over its sealed credential and re-lists the snapshots (the
// presence leg every admission and execution starts from).
func (s *Service) resolveExternalSnapshot(ctx context.Context, repoUID, snapshotID string) (ExternalRepoEntry, ExternalRepoSession, []ExternalSnapshot, error) {
	_, secrets, store := s.externalWiring()
	if store == nil {
		return ExternalRepoEntry{}, nil, nil, externalUnwired()
	}
	if snapshotID == "" {
		return ExternalRepoEntry{}, nil, nil, errs.E(errs.CodeSchemaInvalid,
			"external restore requires the full snapshot id", "field", "snapshotId")
	}
	entry, err := store.Get(ctx, repoUID)
	if err != nil {
		return ExternalRepoEntry{}, nil, nil, err
	}
	session, err := s.openEntrySession(ctx, secrets, entry)
	if err != nil {
		return ExternalRepoEntry{}, nil, nil, err
	}
	snaps, err := session.ListSnapshots(ctx)
	if err != nil {
		return ExternalRepoEntry{}, nil, nil, fmt.Errorf("protection: external repo re-list %s: %w", entry.Location, err)
	}
	return entry, session, snaps, nil
}

// deriveExternalCoverage re-derives the coverage from THIS engine read
// (the read-back every digest anchor is taken from).
func (s *Service) deriveExternalCoverage(ctx context.Context, session ExternalRepoSession, snapshotID string) ([]ManifestItem, error) {
	nodes, err := session.Inventory(ctx, snapshotID)
	if err != nil {
		return nil, fmt.Errorf("protection: external repo inventory %s: %w", snapshotID, err)
	}
	return projectExternalCoverage(nodes)
}

// PreviewExternalRestore is the 恢复前展示 face: no operation, no target
// write beyond lstats (纯推导).
func (s *Service) PreviewExternalRestore(ctx context.Context, repoUID, snapshotID string, target RestorePlacement) (ExternalRestorePreview, error) {
	_, preview, err := s.buildExternalRestorePlan(ctx, repoUID, snapshotID, target)
	return preview, err
}

// SubmitExternalRestore freezes the plan into a NORMAL operation and
// admits it. There is no overwrite mode: conflicts refuse at the door
// (冲突 FAIL only) and the run never replaces anything (publish is
// os.Link, EEXIST is a conflict).
func (s *Service) SubmitExternalRestore(ctx context.Context, submitter, repoUID, snapshotID string, target RestorePlacement) (ExternalRestorePreview, operation.Operation, error) {
	return s.submitExternalRestore(ctx, submitter, repoUID, snapshotID, target, "", "")
}

// SubmitExternalRestoreWithIdempotency binds an API transport retry to a
// durable operation key. The request hash and original preview ride in the
// operation params, so operation creation is the single persistence point.
func (s *Service) SubmitExternalRestoreWithIdempotency(ctx context.Context, submitter, repoUID, snapshotID string, target RestorePlacement, idempotencyKey, requestHash string) (ExternalRestorePreview, operation.Operation, error) {
	if idempotencyKey == "" || requestHash == "" {
		return ExternalRestorePreview{}, operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"protection: idempotent external restore requires an operation key and request hash")
	}
	return s.submitExternalRestore(ctx, submitter, repoUID, snapshotID, target, idempotencyKey, requestHash)
}

func (s *Service) submitExternalRestore(ctx context.Context, submitter, repoUID, snapshotID string, target RestorePlacement, idempotencyKey, requestHash string) (ExternalRestorePreview, operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return ExternalRestorePreview{}, operation.Operation{},
			errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	plan, preview, err := s.buildExternalRestorePlan(ctx, repoUID, snapshotID, target)
	if err != nil {
		return ExternalRestorePreview{}, operation.Operation{}, err
	}
	if len(preview.Occupied) > 0 {
		// 冲突 FAIL only at the door: the run never overwrites; the user
		// resolves the target and re-submits.
		return ExternalRestorePreview{}, operation.Operation{},
			errs.E(CodeRestoreConflict,
				"restore target holds content inside the snapshot coverage; the run never overwrites: "+boundedIDList(scopePaths(preview.Occupied)),
				"count", fmt.Sprint(len(preview.Occupied)), "planKey", plan.PlanKey)
	}
	params, err := json.Marshal(plan)
	if err != nil {
		return ExternalRestorePreview{}, operation.Operation{}, fmt.Errorf("protection: encode external restore plan: %w", err)
	}
	if idempotencyKey == "" {
		// Non-transport callers retain the existing fresh-operation behavior.
		idempotencyKey = "protection:external-restore:" + plan.PlanKey + ":" + ids.NewHex(8)
	} else {
		plan.Submission = &ExternalRestoreSubmission{RequestHash: requestHash, Preview: preview}
		params, err = json.Marshal(plan)
		if err != nil {
			return ExternalRestorePreview{}, operation.Operation{}, fmt.Errorf("protection: encode external restore replay receipt: %w", err)
		}
	}
	op, err := runner.Submit(ctx, operation.New{
		Kind:           KindExternalRestore,
		Target:         repoUID,
		Domains:        []string{ExternalRestoreDomain(repoUID)},
		Params:         params,
		Danger:         operation.DangerNormal,
		IdempotencyKey: idempotencyKey,
		Subject:        submitter,
	})
	if err != nil {
		return ExternalRestorePreview{}, operation.Operation{}, err
	}
	return preview, op, nil
}

// handleExternalRestore is the KindExternalRestore handler: the gated
// pipeline of the file head. Every gate before the publish loop is
// zero-effect on the target beyond lstats; the engine writes ONLY the
// run-private staging.
func (s *Service) handleExternalRestore(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p ExternalRestorePlan
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "protection: restore params are not a frozen external restore plan", "cause", err.Error())
	}
	// (1) forged-plan gate: the planKey must reproduce its own derivation.
	derive := p
	derive.PlanKey = ""
	wantKey, err := ExternalRestorePlanKeyFor(derive)
	if err != nil {
		return nil, err
	}
	if wantKey != p.PlanKey {
		return nil, errs.E(errs.CodeSchemaInvalid, "external restore plan key does not match its own derivation; refusing the plan")
	}
	// (2)+(3)+(4) registration re-resolve (停止管理立即生效), credential
	// open, session re-open, snapshot presence re-read.
	entry, session, snaps, err := s.resolveExternalSnapshot(ctx, p.RepoUID, p.SnapshotID)
	if err != nil {
		return nil, err
	}
	present := false
	for _, sn := range snaps {
		if sn.ID == p.SnapshotID {
			present = true
			break
		}
	}
	if !present {
		return nil, errs.E(errs.CodeNotFound,
			"snapshot is no longer present in the repository; restore refused", "snapshotId", p.SnapshotID)
	}
	// Isolation gates re-derive (the registration's location is the
	// authority — it may have been re-registered).
	placement := RestorePlacement{RootID: p.TargetRootID, Rel: p.TargetRel, Abs: p.Target}
	if err := validateExternalRestoreAddress(placement); err != nil {
		return nil, err
	}
	// (5) coverage re-derivation + NX-0307 digest gate (zero target writes
	// so far): the admission read-back proves nothing about THIS one.
	coverage, err := s.deriveExternalCoverage(ctx, session, p.SnapshotID)
	if err != nil {
		return nil, err
	}
	coverageDigest, err := CoverageDigestFor(AnchoredManifest{Items: coverage})
	if err != nil {
		return nil, err
	}
	if coverageDigest != p.CoverageDigest {
		return nil, errs.E(errs.CodeObservationStale,
			"snapshot coverage drifted since the plan froze; re-plan, never widen",
			"snapshotId", p.SnapshotID)
	}
	// (6) re-open and pin the frozen Storage root+relative target. The
	// display path must still derive from this root identity; it is never
	// used to resolve a target-side object.
	ws, err := openRestoreWorkspace(ctx, s.restoreRootsOf(), p.TargetRootID, p.TargetRel)
	if err != nil {
		return nil, err
	}
	defer ws.close()
	if want := filepath.Join(ws.root.path, filepath.FromSlash(p.TargetRel)); want != filepath.Clean(p.Target) {
		return nil, errs.E(errs.CodeObservationStale,
			"external restore display target disagrees with the re-resolved Storage root; re-plan",
			"rootId", p.TargetRootID, "target", p.Target)
	}
	if err := validateExternalRestoreTarget(filepath.Clean(p.Target), entry.Location); err != nil {
		return nil, err
	}
	if err := validateExternalTargetPath(ws, p.TargetRel); err != nil {
		return nil, err
	}
	// (7) occupied-set re-scan + scope digest gate (the second stage).
	occupied, err := scanExternalOccupiedAnchored(coverage, ws, p.TargetRel)
	if err != nil {
		return nil, err
	}
	scopeDigest, err := scopeDigestFor(occupied)
	if err != nil {
		return nil, err
	}
	if scopeDigest != p.ScopeDigest {
		return nil, errs.E(CodeRestoreConflict,
			"restore target holds content inside the snapshot coverage; the run never overwrites: "+boundedIDList(scopePaths(occupied)),
			"count", fmt.Sprint(len(occupied)), "planKey", p.PlanKey)
	}
	// 写面配额闸(naslo-hyrb):发布腿的净增长判定先于任何目标侧效果
	//(ensureTargetDir/staging/引擎 stdout dump/发布循环全在其后)。声明量
	// = 覆盖文件字节和(冲突 FAIL only:占用集 digest 门已证发布路径全部
	// 缺席,增长即落地字节)。拒绝 typed 透传,目标零效果,run FAIL。
	var restoreBytes int64
	for _, it := range coverage {
		if it.Type != "dir" {
			restoreBytes += it.Size
		}
	}
	if err := restoreQuotaEvaluate(ctx, p.Target, restoreBytes); err != nil {
		return nil, err
	}
	// Target + run-private staging (the ONLY place the engine writes;
	// fresh per attempt — RecoveryUnknown never resumes a staging). Both
	// are created through the pinned Storage root. The engine still accepts
	// a path string; its check→open race is recorded as a follow-up boundary.
	if err := ws.ensureTargetDir(); err != nil {
		return nil, err
	}
	if err := verifyExternalTargetPath(ws); err != nil {
		return nil, err
	}
	if err := ws.ensureStagingDir(stagingDirName(p.PlanKey)); err != nil {
		return nil, err
	}
	defer func() {
		if err := ws.cleanupStaging(); err != nil {
			log.Printf("protection: external restore staging cleanup of %s: %v", ws.stagingName, err)
		}
	}()

	// (8) one stdout dump, strictly matched to the anchored inventory. The
	// child receives no destination pathname; writes go through the pinned
	// staging directory fd and O_EXCL leaf fds. dump 被杀/超时的结局不可
	// 证明 → 封存 interrupted(本 kind 声明 RecoveryUnknown,与
	// restore_service/verify 的两处 dump 腿同一三态纪律,naslo-i3lb);
	// 其余错误照旧 FAIL(dump 只写 run 私有暂存,零目标效果)。
	if err := extractManifestDump(ctx, session, p.SnapshotID, "/", coverage, coverage, ws); err != nil {
		if errors.Is(err, ErrUncertain) {
			return nil, s.sealInterrupted(ctx, op.ID, "external dump outcome cannot be proven: "+err.Error())
		}
		if ctxErr(err) {
			return nil, err
		}
		return nil, fmt.Errorf("protection: external manifest-bound dump: %w", err)
	}
	if err := verifyExternalTargetPath(ws); err != nil {
		return nil, err
	}

	// Staged fd read-back — BEFORE the first final-path write. The parser
	// already enforces an exact path/type/size bijection; this second pinned
	// observation is the publish proof and rejects a changed staged node.
	stagedShapes := make(map[string]stagedShape, len(coverage))
	for _, it := range coverage {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rel, err := anchorStagedRel("/", it.RelativePath)
		if err != nil {
			return nil, err
		}
		st, err := ws.probeStaged(rel)
		if err != nil || !st.Present {
			return nil, errs.E(errs.CodeDependencyBlocked,
				"manifest-bound dump did not leave its anchored staged item", "path", it.RelativePath)
		}
		if it.Type == "dir" {
			if !st.IsDir {
				return nil, errs.E(errs.CodeDependencyBlocked,
					"staged node disagrees with the anchored coverage shape", "path", it.RelativePath)
			}
			stagedShapes[it.RelativePath] = stagedShape{isDir: true}
			continue
		}
		fd, fst, err := ws.openStaged(rel)
		if err != nil {
			return nil, err
		}
		ws.closeStaged(fd)
		if !fst.IsRegular || fst.Size != it.Size {
			return nil, errs.E(errs.CodeDependencyBlocked,
				"staged file disagrees with the anchored coverage size/type", "path", it.RelativePath)
		}
		stagedShapes[it.RelativePath] = stagedShape{}
	}

	// (9) publish loop over the ANCHORED coverage (sorted, deterministic):
	// per-item staged proof, then an fd-relative no-replace publish. The
	// domain owns every final-path write; the engine never sees one.
	store := operation.NewStore(s.db)
	total := len(coverage)
	published := 0
	for _, it := range coverage {
		if err := ctx.Err(); err != nil {
			return nil, err // cooperative exit; the runner lands the state
		}
		if err := verifyExternalTargetPath(ws); err != nil {
			return nil, err
		}
		shape := stagedShapes[it.RelativePath]
		var perr error
		if it.Type == "dir" {
			if !shape.isDir {
				return nil, errs.E(errs.CodeDependencyBlocked,
					"staged node disagrees with the anchored coverage shape",
					"path", it.RelativePath, "anchored", it.Type)
			}
			_, perr = ws.mkdirTargetRelMode(it.RelativePath, 0o700)
		} else {
			if shape.isDir {
				return nil, errs.E(errs.CodeDependencyBlocked,
					"staged node disagrees with the anchored coverage shape",
					"path", it.RelativePath, "anchored", it.Type)
			}
			if it.Mode == nil {
				return nil, errs.E(errs.CodeDependencyBlocked,
					"external restore file has no anchored rwx mode", "path", it.RelativePath)
			}
			perr = publishExternalFile(ws, it.RelativePath, it.Size, *it.Mode)
		}
		if perr != nil {
			return nil, perr
		}
		published++
		if _, err := store.SetProgress(ctx, op.ID, op.ClaimEpoch, int64(published), int64(total)); err != nil {
			return nil, err
		}
	}
	// Apply directory permissions only after every descendant has been
	// published. Deepest-first allows restrictive modes (including 000) to
	// take effect without blocking the remaining anchored writes. Existing
	// directories in the frozen manifest receive the same rwx metadata as
	// newly created ones, after their children are complete.
	for _, it := range directoriesDeepestFirst(coverage) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if it.Mode == nil {
			return nil, errs.E(errs.CodeDependencyBlocked,
				"external restore directory has no anchored rwx mode", "path", it.RelativePath)
		}
		if err := ws.chmodTargetRel(it.RelativePath, *it.Mode); err != nil {
			return nil, fmt.Errorf("protection: restore directory mode of %s: %w", it.RelativePath, err)
		}
	}
	// 写后单 scope du 观察(naslo-hyrb):有落地才观察;失败由装配留痕,
	// 不翻转结算(观察是台账校准,不是写的一部分)。
	if published > 0 {
		restoreQuotaRecord(ctx, p.Target)
	}
	return marshalResult(externalRestoreResult{
		RepoUID:    p.RepoUID,
		SnapshotID: p.SnapshotID,
		Target:     p.Target,
		Total:      total,
		Published:  published,
	})
}

func directoriesDeepestFirst(coverage []ManifestItem) []ManifestItem {
	out := make([]ManifestItem, 0, len(coverage))
	for _, it := range coverage {
		if it.Type == "dir" {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		depthI := strings.Count(out[i].RelativePath, "/")
		depthJ := strings.Count(out[j].RelativePath, "/")
		if depthI == depthJ {
			return out[i].RelativePath > out[j].RelativePath
		}
		return depthI > depthJ
	})
	return out
}

// stagedShape is one staged node's observed shape (the publish-time proof
// material: the staging is run-private, so the walk's shape holds until
// the publish act).
type stagedShape struct {
	isDir bool
}

// publishExternalFile proves one anchored staged file (regular shape and
// expected size), fixes its mode through the open fd, then publishes by an
// fd-relative no-replace hard link. EEXIST is a conflict, never replacement.
func publishExternalFile(ws *restoreWorkspace, rel string, size int64, mode uint32) error {
	fd, st, err := ws.openStaged(rel)
	if err != nil {
		return fmt.Errorf("protection: staged read-back of %s: %w", rel, err)
	}
	defer ws.closeStaged(fd)
	if !st.IsRegular {
		return errs.E(errs.CodeUnsupported,
			"the engine staged a special node; the publish face carries names and contents only (NAMES_CONTENTS_ONLY)",
			"path", rel)
	}
	if st.Size != size {
		return errs.E(errs.CodeDependencyBlocked,
			"staged bytes disagree with the anchored coverage node; the run refuses to publish unproven bytes",
			"path", rel, "staged", fmt.Sprint(st.Size), "anchored", fmt.Sprint(size))
	}
	// Apply only the ordinary rwx bits anchored by the manifest. The staged
	// archive mode has already been compared with this same manifest value.
	if err := ws.chmodStaged(fd, mode&0o777); err != nil {
		return fmt.Errorf("protection: staged mode fix of %s: %w", rel, err)
	}
	return ws.publishLinkedFile(rel, rel, st)
}

// scopelessCoverageMap keys the anchored coverage by rel path (the
// publish-time membership/size proof).
func scopelessCoverageMap(items []ManifestItem) map[string]ManifestItem {
	out := make(map[string]ManifestItem, len(items))
	for _, it := range items {
		out[it.RelativePath] = it
	}
	return out
}
