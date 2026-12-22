package protection

// restore.go — 恢复域的词汇、计划派生与逐 item 发布账本(naslo-lrj.3,
// architecture.md §8.1"恢复前展示来源、目标、覆盖范围和依赖;成功以
// 数据读回复核为准")。
//
// 红线(旧仓 restore.go 审计行的原样采纳,docs/audit/nexora/reports/
// protection.md):
//
//   - 恢复默认隔离:引擎永不接触最终目标——抽取落在 run 私有的暂存
//     目录(目标内 ".naslo-restore-<planKey>"),发布是本域逐 item 的
//     动作(mkdir/link),绝不把覆盖语义托付给引擎(实测钉死:restic
//     0.19.1 restore 对已存在文件静默覆盖且 exit 0——覆盖门必须是域的
//     前置门,不能是引擎的);
//   - 冲突 FAIL only:决策 item 的目标路径已被占用 → typed 拒绝,绝不
//     覆盖、绝不静默跳过(§8.1"涉及覆盖时明确确认,不默默丢弃较新
//     历史");冲突扫描在第一次引擎抽取之前完成(发布前目标零触碰);
//   - NAMES_CONTENTS_ONLY:恢复只发布 file/dir 名字与内容,清单里出现
//     其他类型(symlink/特殊节点)整个计划拒绝——特权属性永不借恢复
//     复活;
//   - 选集 untrusted 再准入:params 里冻结的选集只是意图;执行面把它
//     逐条对照"本次锚定重推导"的清单,任何不在清单内的选集路径 typed
//     拒绝——绝不放宽、绝不静默收窄(NX-0307 同族:两阶段决策的第二
//     阶段必须重验第一阶段的指纹);
//   - 执行面 manifest digest 复核(NX-0307):受理时与执行时各自从
//     引擎读回重推导并对照账本锚,受理那次读回不证明执行这次读回;
//   - 逐 item 进度+断点续做:发布一行账本(restore_items)、进度一格
//     (operations.progress);中断 resume 沿 planKey 接回同一组已发布
//     事实——已发布跳过(引擎抽取也跳过),未发布重做。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// Wire codes for the restore face (Declare/Define discipline, see the
// files/datapath.go precedent).
const (
	// CodeRestoreConflict: a decided item's final path is occupied at the
	// target. 409 Replan: the run never overwrites (冲突 FAIL only) — the
	// user resolves the target (or picks another) and re-submits; the
	// already-published prefix stays (取消是请求,已发生的部分不清零).
	CodeRestoreConflict = "RESTORE_CONFLICT"
)

func init() {
	errs.Declare(CodeRestoreConflict)
	errs.Define(CodeRestoreConflict, 409, errs.Replan)
}

// stagingDirPrefix is the run-private scratch directory inside the target:
// extraction lands here, publication moves bytes out of it, and it is
// removed when the run settles. It is the ONLY place the engine writes.
const stagingDirPrefix = ".naslo-restore-"

// publishableTypes is the NAMES_CONTENTS_ONLY whitelist: the restore face
// publishes file contents and directory names, nothing else.
var publishableTypes = map[string]bool{"file": true, "dir": true}

// RestorePlan is the frozen decision of one restore (the operation params
// document). Every field is re-derived or re-anchored at execution: the
// tag/pointUID/planKey chains are checked against their derivations, the
// anchor digest against the ledger row AND a fresh engine read-back, the
// coverage digest against the freshly derived items.
type RestorePlan struct {
	PointUID     string   `json:"pointUid"`
	RunKey       string   `json:"runKey"`
	TaskUID      string   `json:"taskUid"`
	Tag          string   `json:"tag"`
	SnapshotID   string   `json:"snapshotId"`
	AnchorDigest string   `json:"anchorDigest"`
	Target       string   `json:"target"`
	Include      []string `json:"include,omitempty"`
	// TargetRootID/TargetRel freeze the Storage-anchored addressing of the
	// target (rootId+rel, naslo-o6gl): the execution face re-resolves the
	// root through the assembly port, re-opens and pins it
	// (openat O_DIRECTORY|O_NOFOLLOW), and walks TargetRel no-follow — the
	// absolute Target is display/gate material the executor NEVER resolves
	// through (the gate→execution TOCTOU: a path component swapped to a
	// symlink between admission and execution used to redirect every
	// path-based write). The executor also proves Target == Join(pinned
	// host, TargetRel): the display path binds the anchor to the planKey
	// derivation (which digests Target), so a swapped anchor leg trips one
	// of the two gates. A plan without the anchor predates the anchored
	// execution face and is refused (fail-closed: re-plan).
	TargetRootID string `json:"targetRootId"`
	TargetRel    string `json:"targetRel"`
	// InPlace marks the 原位置 admission (naslo-dpt.2, §6.3 恢复支持原位
	// 置): the target is the object's own directory inside the live capture
	// root. It relaxes ONLY the source-isolation leg of the target gate —
	// the repository isolation, the conflict FAIL-only gate, the staged
	// isolation and the no-replace publish are all unchanged, so an in-place
	// run structurally cannot replace existing content (a live file at the
	// decided path is a typed RESTORE_CONFLICT, never an overwrite).
	InPlace bool `json:"inPlace,omitempty"`
	// CoverageDigest anchors the frozen coverage: sha256 over the
	// canonical JSON of the admission-time anchored items (sorted). The
	// execution re-derivation must reproduce it exactly — drift means the
	// plan no longer describes reality (re-plan, never widen).
	CoverageDigest string `json:"coverageDigest"`
	// PlanKey is the deterministic identity of the plan (point+target+
	// selection): the restore_items ledger keys published facts under it,
	// so a resume of the SAME plan reuses them and a DIFFERENT plan never
	// does. Re-derived at execution and compared (forged-plan gate).
	PlanKey string `json:"planKey"`
}

// RestorePreview is the 恢复前展示 face (§8.1: 来源、目标、覆盖范围和
// 依赖) — the plan as the user sees it before and at submission. It is
// derived from the same anchored read-back the submission freezes, so the
// display can never disagree with the frozen decision.
type RestorePreview struct {
	TaskUID        string         `json:"taskUid"`
	TaskName       string         `json:"taskName"`
	PointUID       string         `json:"pointUid"`
	SnapshotID     string         `json:"snapshotId"`
	CapturedAt     string         `json:"capturedAt"`
	Source         string         `json:"source"`     // the capture root the manifest derives over
	Repository     string         `json:"repository"` // the dependency: the backup target that must stay reachable
	Target         string         `json:"target"`     // the isolated restore destination
	Coverage       []ManifestItem `json:"coverage"`   // the full anchored coverage (selection narrows the publish set)
	CoverageDigest string         `json:"coverageDigest"`
	Include        []string       `json:"include,omitempty"`
	PlanKey        string         `json:"planKey"`
	// App/AppRestore 是官方应用组成的披露(naslo-bshq,§8.1「恢复前展示
	// ……依赖」):App 携带恢复点的应用组成(账本 receipt 读回;路径任务
	// 缺席);AppRestore 披露应用半边的编排还原能力(AppRestoreStatus 的
	// 诚实词——本面恢复的是原始数据半边,恢复语义零改动)。两者只对应用
	// 任务的出现,组成读回失败是 typed 拒绝(存量词汇外,不静默降级)。
	App        *AppComposition         `json:"app,omitempty"`
	AppRestore *AppRestoreAvailability `json:"appRestore,omitempty"`
}

// CoverageDigestFor anchors a coverage: SHA-256 over the canonical JSON of
// the anchored manifest document (the AnchoredManifest JSON tags pin the
// shape, items are sorted — the same read-back digests identically at
// admission and at the execution re-derivation).
func CoverageDigestFor(m AnchoredManifest) (string, error) {
	b, err := jsonx.CanonicalJSON(m)
	if err != nil {
		return "", errs.E(errs.CodeInternal, "protection: coverage manifest is not canonicalizable")
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// PlanKeyFor derives the deterministic restore-plan identity: sha256 over
// the canonical JSON of {pointUid, target, include}. The same plan always
// lands on the same ledger rows (断点续做的事实面); a changed target or
// selection is a different plan and never reuses them.
func PlanKeyFor(pointUID, target string, include []string) (string, error) {
	b, err := jsonx.CanonicalJSON(struct {
		PointUID string   `json:"pointUid"`
		Target   string   `json:"target"`
		Include  []string `json:"include"`
	}{pointUID, target, sortedCopy(include)})
	if err != nil {
		return "", errs.E(errs.CodeInternal, "protection: restore plan is not canonicalizable")
	}
	sum := sha256.Sum256(b)
	return "rst-" + hex.EncodeToString(sum[:])[:20], nil
}

// PlanKeyForMode is PlanKeyFor over the plan's mode: the in-place
// admission (原位置, naslo-dpt.2) digests its mode into the identity, so
// the two admissions of the same point/target/selection are different
// plans that never share ledger rows, and a forged plan cannot flip the
// mode past the planKey gate. The isolated mode reproduces PlanKeyFor byte
// for byte (legacy rows resume; the v019 ledger CHECK pins the rst- shape
// for both modes — the mode lives in the digested content, not the prefix).
func PlanKeyForMode(pointUID, target string, include []string, inPlace bool) (string, error) {
	if !inPlace {
		return PlanKeyFor(pointUID, target, include)
	}
	b, err := jsonx.CanonicalJSON(struct {
		PointUID string   `json:"pointUid"`
		Target   string   `json:"target"`
		Include  []string `json:"include"`
		InPlace  bool     `json:"inPlace"`
	}{pointUID, target, sortedCopy(include), true})
	if err != nil {
		return "", errs.E(errs.CodeInternal, "protection: restore plan is not canonicalizable")
	}
	sum := sha256.Sum256(b)
	return "rst-" + hex.EncodeToString(sum[:])[:20], nil
}

// normalizeInclude sorts, de-duplicates and shape-checks the untrusted
// selection. Entries are manifest RELATIVE paths; anything outside the
// relative-path grammar (absolute, "..", NUL, flag-shaped, over budget,
// the staging namespace) is a typed refusal at admission.
func normalizeInclude(include []string) ([]string, error) {
	seen := make(map[string]bool, len(include))
	out := make([]string, 0, len(include))
	for _, in := range include {
		if err := validateRelPath(in); err != nil {
			return nil, err
		}
		if seen[in] {
			continue
		}
		seen[in] = true
		out = append(out, in)
	}
	sort.Strings(out)
	return out, nil
}

// validateRelPath pins the manifest-relative path grammar (defense in
// depth at the domain face: the provider's derivation already refuses
// escapes, this pins the domain's own publish arithmetic — the final path
// is filepath.Join(target, rel) and must never be able to leave target).
func validateRelPath(rel string) error {
	switch {
	case rel == "":
		return errs.E(errs.CodeSchemaInvalid, "restore selection paths must be non-empty relative manifest paths")
	case strings.HasPrefix(rel, "/"):
		return errs.E(errs.CodeSchemaInvalid, "restore selection paths must be relative to the capture root", "path", rel)
	case strings.ContainsRune(rel, 0):
		return errs.E(errs.CodeSchemaInvalid, "restore selection paths must not contain NUL")
	case len(rel) > maxPathBudget:
		return errs.E(errs.CodeSchemaInvalid, "restore selection path exceeds the 4096-byte budget")
	case rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(rel, "/../") || strings.HasSuffix(rel, "/.."):
		return errs.E(errs.CodeSchemaInvalid, "restore selection paths must not traverse upward", "path", rel)
	}
	for _, seg := range strings.Split(rel, "/") {
		if reservedNamespaceSegments[seg] {
			return errs.E(errs.CodeSchemaInvalid,
				"restore selection path enters a reserved Storage namespace the product face can never address; "+
					"re-plan with a narrower selection or a deeper target (files model.go IsReservedSegment 同一纪律)",
				"path", rel, "segment", seg)
		}
	}
	return nil
}

// reservedNamespaceSegments 是 files 数据面保留命名空间(datapath.go
// reservedSegmentNames:.zfs/snapshot/.naslo-staging/.naslo-trash)在本域的
// 镜像词表:发布进这些命名空间的字节在 files 读写面任意深度不可寻址
// ——不可见、经产品不可删,du/配额照常计数;恢复受理即拒(与 files 解压
// 面 cleanMemberName 拒保留段成员同一语义)。域间不建生产 import,两侧
// 一致性由 parity 钉测把守(restore_parity_test.go,smb renderer
// validateSharePath 跨包同款先例)。目标寻址腿(external_restore.go
// validateExternalRestoreAddress)原先的私有副本收敛到本表。
var reservedNamespaceSegments = map[string]bool{
	".zfs":           true,
	"snapshot":       true,
	".naslo-staging": true,
	".naslo-trash":   true,
}

// engineRepoIsolationGate is the repository leg of the restore isolation,
// anchored on the ENGINE's disclosed location (naslo-mjeb 裁决:部署级单仓
// 库 + 引擎位置为隔离事实源). The declared task.Target proved forgeable —
// an imported task declares its script's repository while the wired engine
// serves another, and a target inside the REAL repository used to pass the
// gate. 空串 = the engine does not disclose its location: isolation cannot
// be proven, and an unprovable isolation is a typed refusal — the gate
// NEVER passes on "cannot prove" (fail-closed). Both the admission face
// (validateRestoreTarget) and the execution face (handleRestore's
// re-derivation leg) run THIS gate; the admission pass proves nothing
// about the execution pass (NX-0307 同款).
func engineRepoIsolationGate(target, engineLocation string) error {
	if engineLocation == "" {
		return errs.E(errs.CodeDependencyBlocked,
			"backup engine does not disclose its repository location; restore isolation cannot be proven and the gate refuses (fail-closed)",
			"target", target)
	}
	f := filepath.Clean(engineLocation)
	t := filepath.Clean(target)
	if t == f || strings.HasPrefix(t, f+"/") {
		return errs.E(errs.CodeSchemaInvalid,
			"restore target must be isolated from the backup repository (恢复默认隔离;以引擎真实位置为准)",
			"target", target, "engineRepository", engineLocation)
	}
	return nil
}

// validateRestoreTarget pins the isolated-target shape: absolute, within
// the byte budget, never flag-shaped or NUL-bearing, never the filesystem
// root, and — unless the plan is the 原位置 admission (inPlace, naslo-dpt.2:
// the target IS the object's own directory inside the live source, §6.3 恢
// 复支持原位置) — NEVER the live capture source or the backup repository
// (or anything under them). The repository leg is unconditional: no
// admission ever restores into the repository. 恢复默认隔离 stays the
// default: only the explicit in-place admission lifts the source leg, and
// that admission never overwrites (conflict FAIL only).
//
// naslo-mjeb: the repository leg carries TWO facts — engineRepo (the
// engine's disclosed location, the isolation fact source; empty = fail
// closed inside the gate) and repository (the task's declared Target, the
// second comparison leg: a target under EITHER the real or the declared
// repository refuses, 双比对任一命中即拒).
func validateRestoreTarget(target, source, repository, engineRepo string, inPlace bool) error {
	switch {
	case target == "":
		return errs.E(errs.CodeSchemaInvalid, "restore requires a target directory")
	case !strings.HasPrefix(target, "/"):
		return errs.E(errs.CodeSchemaInvalid, "restore target must be an absolute path", "target", target)
	case strings.HasPrefix(target, "-"):
		return errs.E(errs.CodeSchemaInvalid, "restore target must not start with '-' (flag-shaped)", "target", target)
	case strings.ContainsRune(target, 0):
		return errs.E(errs.CodeSchemaInvalid, "restore target must not contain NUL")
	case len(target) > maxPathBudget:
		return errs.E(errs.CodeSchemaInvalid, "restore target exceeds the 4096-byte budget")
	case filepath.Clean(target) == "/":
		return errs.E(errs.CodeSchemaInvalid, "restore target must not be the filesystem root")
	}
	if err := engineRepoIsolationGate(target, engineRepo); err != nil {
		return err
	}
	if repository != "" {
		f := filepath.Clean(repository)
		t := filepath.Clean(target)
		if t == f || strings.HasPrefix(t, f+"/") {
			return errs.E(errs.CodeSchemaInvalid,
				"restore target must be isolated from the backup repository (恢复默认隔离)", "target", target)
		}
	}
	if inPlace {
		return nil
	}
	if source != "" {
		f := filepath.Clean(source)
		t := filepath.Clean(target)
		if t == f || strings.HasPrefix(t, f+"/") {
			return errs.E(errs.CodeSchemaInvalid,
				"restore target must be isolated from the live backup source (恢复默认隔离)", "target", target)
		}
	}
	return nil
}

// decidable enforces the NAMES_CONTENTS_ONLY whitelist and relative-path
// grammar over a coverage before it can become a plan.
func decidable(items []ManifestItem) error {
	for _, it := range items {
		if !publishableTypes[it.Type] {
			return errs.E(errs.CodeUnsupported,
				"recovery point carries a non-publishable node; the restore face publishes names and contents only (NAMES_CONTENTS_ONLY)",
				"path", it.RelativePath, "type", it.Type)
		}
		if err := validateRelPath(it.RelativePath); err != nil {
			return err
		}
	}
	return nil
}

// restoreEligible pins the restore admission gates on the ledger row:
// ACTIVE (never a removed point), PRESENT (the engine artifact is listed),
// HEALTHY. A DAMAGED point refuses: 受损点的唯一去向是验证流程处置
// (retention.go) — restoring an unproven point would publish unproven
// bytes; re-verify first.
func restoreEligible(p RecoveryPoint) error {
	switch {
	case p.State != PointStateActive:
		return errs.E(errs.CodeDependencyBlocked,
			"recovery point is not ACTIVE; only active points restore", "state", p.State)
	case p.Accessibility != PointAccessibilityPresent:
		return errs.E(errs.CodeDependencyBlocked,
			"recovery point is not PRESENT in the repository; re-list before restore", "accessibility", p.Accessibility)
	case p.Integrity != PointIntegrityHealthy:
		return errs.E(errs.CodeDependencyBlocked,
			"recovery point integrity is DAMAGED; the verify flow owns its disposition, restore is refused",
			"integrity", p.Integrity)
	}
	return nil
}

// stagingDirName is the run-private scratch directory name for one plan,
// inside the target: the ONLY place the engine writes.
func stagingDirName(planKey string) string { return stagingDirPrefix + planKey }

// BuildRestorePlan is the shared admission derivation of PreviewRestore
// and SubmitRestore (one face, one derivation — the display can never
// disagree with the frozen decision): the ledger anchor gates an engine
// read-back, the coverage is derived and frozen, the plan key is derived
// from the plan facts. The target placement is frozen in BOTH shapes — the
// Storage-anchored (rootId, rel) the executor pins and walks, and the
// display absolute path the isolation gates run on. Nothing here touches
// any target directory.
func (s *Service) BuildRestorePlan(ctx context.Context, pointUID string, placement RestorePlacement, include []string) (RestorePlan, RestorePreview, AnchoredManifest, error) {
	return s.BuildRestorePlanMode(ctx, pointUID, placement, include, false)
}

// BuildRestorePlanMode is BuildRestorePlan over the admission mode: the
// in-place admission (inPlace, naslo-dpt.2) lifts ONLY the target gate's
// source-isolation leg (§6.3 原位置恢复) — every other gate (ledger
// eligibility, anchor read-back, NAMES_CONTENTS_ONLY, selection
// re-admission, staging namespace) is the shared derivation verbatim.
func (s *Service) BuildRestorePlanMode(ctx context.Context, pointUID string, placement RestorePlacement, include []string, inPlace bool) (RestorePlan, RestorePreview, AnchoredManifest, error) {
	if err := validatePlacement(placement, "restore target"); err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	target := filepath.Clean(placement.Abs)
	point, found, err := PointByUID(ctx, s.db, pointUID)
	if err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	if !found {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, errs.E(errs.CodeNotFound,
			"recovery point not found", "uid", pointUID)
	}
	if err := restoreEligible(point); err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	task, err := GetTask(ctx, s.db, point.TaskUID)
	if err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	// naslo-mjeb:隔离门的仓库腿以引擎披露的真实位置为事实源(空串在
	// 门内 fail-closed),task.Target 退居第二重比对(双比对,任一命中
	// 即拒)。
	if err := validateRestoreTarget(target, task.Source, task.Target, s.engine.RepositoryLocation(), inPlace); err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	include, err = normalizeInclude(include)
	if err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	// The admission read-back: derived from the engine's own re-list and
	// gated against the LEDGER anchor (the anchor of record — an engine
	// manifest that no longer matches what acceptance anchored is a
	// drifted point, refused before any plan exists).
	manifest, err := s.engine.AnchoredItems(ctx, point.Tag, point.SnapshotID, point.ManifestDigest)
	if err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, errs.E(errs.CodeObservationStale,
			"recovery point read-back is not provably the anchored point; restore plan refused",
			"uid", pointUID, "cause", err.Error())
	}
	if err := decidable(manifest.Items); err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	// Admission-side selection check (UX fail-fast): the execution face
	// re-admits the frozen selection against a FRESH derivation — this
	// check never makes the execution one redundant (NX-0307).
	known := make(map[string]bool, len(manifest.Items))
	for _, it := range manifest.Items {
		known[it.RelativePath] = true
	}
	for _, in := range include {
		if !known[in] {
			return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, errs.E(errs.CodeSchemaInvalid,
				"selected path is not in the anchored coverage of this recovery point", "path", in)
		}
	}
	coverageDigest, err := CoverageDigestFor(manifest)
	if err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	planKey, err := PlanKeyForMode(point.UID, target, include, inPlace)
	if err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	// Namespace gate: a coverage item named exactly like this plan's
	// staging directory would publish onto the run's own scratch — refuse
	// the plan instead of racing the run's private directory.
	staging := stagingDirName(planKey)
	for _, it := range manifest.Items {
		if it.RelativePath == staging {
			return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, errs.E(errs.CodeSchemaInvalid,
				"coverage collides with the restore staging namespace; pick another target", "path", it.RelativePath)
		}
	}
	plan := RestorePlan{
		PointUID:       point.UID,
		RunKey:         point.RunKey,
		TaskUID:        point.TaskUID,
		Tag:            point.Tag,
		SnapshotID:     point.SnapshotID,
		AnchorDigest:   point.ManifestDigest,
		Target:         target,
		TargetRootID:   placement.RootID,
		TargetRel:      placement.Rel,
		Include:        include,
		InPlace:        inPlace,
		CoverageDigest: coverageDigest,
		PlanKey:        planKey,
	}
	preview := RestorePreview{
		TaskUID:    task.UID,
		TaskName:   task.Name,
		PointUID:   point.UID,
		SnapshotID: point.SnapshotID,
		CapturedAt: point.CapturedAt,
		Source:     manifest.Root,
		// naslo-mjeb:依赖呈现报引擎真实服务的仓库位置(部署级单仓库),
		// 绝不把声明仓库当依赖——错配世界(导入任务)也如实呈现真实
		// 依赖。受理门已证引擎披露非空(空串 fail-closed)。
		Repository:     s.engine.RepositoryLocation(),
		Target:         target,
		Coverage:       manifest.Items,
		CoverageDigest: coverageDigest,
		Include:        include,
		PlanKey:        planKey,
	}
	// 应用组成的披露(naslo-bshq):应用任务的恢复点携带 receipt 里的
	// 组合事实与 app 腿能力词;读回失败 typed 拒绝(存量词汇外)。
	if _, appUID, isApp, err := AppSourceOf(task); err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	} else if isApp {
		comp, err := AppCompositionOf(point.ReceiptJSON)
		if err != nil {
			return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
		}
		if comp == nil {
			return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, errs.E(errs.CodeInternal,
				"app-source recovery point carries no composition facts; the point cannot be shown honestly",
				"uid", point.UID, "appUid", appUID)
		}
		avail, reason, err := AppRestoreStatus(comp.Kind)
		if err != nil {
			return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
		}
		preview.App = comp
		preview.AppRestore = &AppRestoreAvailability{Available: avail, Reason: reason}
	}
	return plan, preview, manifest, nil
}

// PreviewRestoreObject is the unified version-history face's 恢复前展示
// (naslo-dpt.2): one object of one recovery point, to its ORIGINAL
// location (original=true — the domain derives the target as the object's
// own directory inside the live capture root and refuses a hand-picked
// target) or to an explicit isolated target (original=false — the same
// admission the backup restore face runs, include narrowed to the object).
// The object placement (rootId+rel+abs, the files 读面 addressing) is what
// the original mode derives its OWN anchored target from; the explicit
// target placement is frozen verbatim. Submission lives beside its
// siblings in restore_service.go.
func (s *Service) BuildRestoreObject(ctx context.Context, pointUID string, object RestorePlacement, target RestorePlacement, original bool) (RestorePlan, RestorePreview, AnchoredManifest, error) {
	if err := validatePlacement(object, "restore object"); err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	point, found, err := PointByUID(ctx, s.db, pointUID)
	if err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	if !found {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, errs.E(errs.CodeNotFound,
			"recovery point not found", "uid", pointUID)
	}
	task, err := GetTask(ctx, s.db, point.TaskUID)
	if err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	if err := validateObjectPath(object.Abs); err != nil {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, err
	}
	if !pathUnderSource(task.Source, object.Abs) {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, errs.E(errs.CodeSchemaInvalid,
			"object path is not under the recovery point's capture root",
			"path", object.Abs, "source", task.Source)
	}
	if original {
		if target != (RestorePlacement{}) {
			return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, errs.E(errs.CodeSchemaInvalid,
				"the original-location restore derives its target; a hand-picked target is refused",
				"field", "target")
		}
		// The derived target freezes BOTH shapes from the object placement:
		// the anchor rel is the ROOT-relative parent (the object placement's
		// own rel, not the capture-root-relative derivation — the capture
		// root may sit deeper than the Storage root), the display abs is the
		// object's own directory under the capture root. The execution
		// face's display-consistency gate proves the two agree.
		target = RestorePlacement{
			RootID: object.RootID,
			Rel:    anchorParentRel(object.Rel),
			Abs:    filepath.Dir(filepath.Clean(object.Abs)),
		}
	} else if target == (RestorePlacement{}) {
		return RestorePlan{}, RestorePreview{}, AnchoredManifest{}, errs.E(errs.CodeSchemaInvalid,
			"the explicit-target restore requires a target placement", "field", "target")
	}
	return s.BuildRestorePlanMode(ctx, pointUID, target, []string{objectRelUnder(task.Source, object.Abs)}, original)
}

// restoreItem is one published row of the per-item ledger (restore_items).
// Rows exist ONLY for published items — a publish is a fact, an intention
// is not (没有证据不写行).
type restoreItem struct {
	PlanKey     string
	PointUID    string
	RelPath     string
	ItemType    string
	ItemSize    int64
	PublishedAt string
}

// RecordPublishedItem lands one publish fact. The PRIMARY KEY is the
// resume referee: a replay of the same publish (crash between the rename
// and the insert) answers CodeAlreadyExists and the caller re-reads the
// row — the fact is already on the books, never double-published.
func RecordPublishedItem(ctx context.Context, db *sqlite.DB, it restoreItem) error {
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertRestoreItem(ctx, opdb.InsertRestoreItemParams{
			PlanKey: it.PlanKey, PointUid: it.PointUID, RelPath: it.RelPath,
			ItemType: it.ItemType, ItemSize: it.ItemSize, PublishedAt: it.PublishedAt,
		})
		if err != nil {
			return sqlite.MapUnique(err, "restore item already published for plan "+it.PlanKey)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "protection: restore item insert affected rows != 1")
		}
		stored, err := opdb.New(tx).GetRestoreItem(ctx, opdb.GetRestoreItemParams{
			PlanKey: it.PlanKey, RelPath: it.RelPath,
		})
		if err != nil {
			return err
		}
		if stored.PointUid != it.PointUID || stored.ItemType != it.ItemType ||
			stored.ItemSize != it.ItemSize || stored.PublishedAt != it.PublishedAt {
			return errs.E(errs.CodeInternal,
				"protection: restore item read-back disagrees with the published fact; refusing",
				"planKey", it.PlanKey, "relPath", it.RelPath)
		}
		return nil
	})
	return err
}

// PublishedItems loads one plan's published rows (the resume tree's
// leg-one read: 已发布跳过,未发布重做).
func PublishedItems(ctx context.Context, db *sqlite.DB, planKey string) ([]restoreItem, error) {
	var out []restoreItem
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListRestoreItemsByPlan(ctx, planKey)
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, restoreItem{
				PlanKey: row.PlanKey, PointUID: row.PointUid, RelPath: row.RelPath,
				ItemType: row.ItemType, ItemSize: row.ItemSize, PublishedAt: row.PublishedAt,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// publishedRelPaths renders the published set as a lookup.
func publishedRelPaths(items []restoreItem) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, it := range items {
		out[it.RelPath] = true
	}
	return out
}

// newRestoreItemFacts assembles a publish row from the anchored item.
func newRestoreItemFacts(planKey, pointUID string, it ManifestItem, now time.Time) restoreItem {
	return restoreItem{
		PlanKey:     planKey,
		PointUID:    pointUID,
		RelPath:     it.RelativePath,
		ItemType:    it.Type,
		ItemSize:    it.Size,
		PublishedAt: jsonx.FormatTime(now),
	}
}

// verify evidence (verify.go persistence lives beside the restore ledger —
// both are lrj.3's fact faces over v019).

// Verify evidence vocabulary (the v019 CHECKs pin the same words).
const (
	VerifyLevelContentMetadata = "CONTENT_METADATA"
	VerifyLevelRestoreDrill    = "RESTORE_DRILL"
	VerifyOutcomePassed        = "PASSED"
	VerifyOutcomeFailed        = "FAILED"
)

// MaxEvidenceJSON bounds one evidence document.
const MaxEvidenceJSON = 65536

// VerifyEvidence is one completed verification of ONE point at ONE level.
// The level is part of the fact: 不继承 is structural — a CONTENT_METADATA
// row never answers a RESTORE_DRILL query and no row ever travels between
// points (每次读回对照本地锚,"上次验证过"不继承).
type VerifyEvidence struct {
	UID          string // ver-…
	PointUID     string
	Level        string
	Outcome      string
	AnchorDigest string
	EvidenceJSON string
	CreatedAt    string
}

// RecordVerifyEvidence lands one completed verification. The caller owns
// the outcome words; unknown levels/outcomes are typed refusals (the DDL
// CHECK pins the same vocabulary).
func RecordVerifyEvidence(ctx context.Context, db *sqlite.DB, ev VerifyEvidence) (VerifyEvidence, error) {
	if ev.Level != VerifyLevelContentMetadata && ev.Level != VerifyLevelRestoreDrill {
		return VerifyEvidence{}, errs.E(errs.CodeSchemaInvalid, "verify level is outside the vocabulary", "level", ev.Level)
	}
	if ev.Outcome != VerifyOutcomePassed && ev.Outcome != VerifyOutcomeFailed {
		return VerifyEvidence{}, errs.E(errs.CodeSchemaInvalid, "verify outcome is outside the vocabulary", "outcome", ev.Outcome)
	}
	if len(ev.AnchorDigest) != 64 {
		return VerifyEvidence{}, errs.E(errs.CodeSchemaInvalid, "verify evidence requires the anchor digest it verified against")
	}
	if ev.EvidenceJSON == "" || len(ev.EvidenceJSON) > MaxEvidenceJSON {
		return VerifyEvidence{}, errs.E(errs.CodeSchemaInvalid, "verify evidence requires its evidence document")
	}
	if !pointUIDWellFormed(ev.PointUID) {
		return VerifyEvidence{}, errs.E(errs.CodeSchemaInvalid, "verify evidence requires a well-formed point uid")
	}
	ev.UID = ids.NewUID("ver-")
	ev.CreatedAt = jsonx.FormatTime(time.Now())
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertVerifyEvidence(ctx, opdb.InsertVerifyEvidenceParams{
			Uid: ev.UID, PointUid: ev.PointUID, Level: ev.Level, Outcome: ev.Outcome,
			AnchorDigest: ev.AnchorDigest, EvidenceJson: ev.EvidenceJSON, CreatedAt: ev.CreatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "protection: verify evidence insert affected rows != 1")
		}
		stored, err := opdb.New(tx).GetVerifyEvidenceByUID(ctx, ev.UID)
		if err != nil {
			return err
		}
		if stored.PointUid != ev.PointUID || stored.Level != ev.Level ||
			stored.Outcome != ev.Outcome || stored.AnchorDigest != ev.AnchorDigest ||
			stored.EvidenceJson != ev.EvidenceJSON || stored.CreatedAt != ev.CreatedAt {
			return errs.E(errs.CodeInternal,
				"protection: verify evidence read-back disagrees with the accepted fact; refusing",
				"uid", ev.UID)
		}
		ev = VerifyEvidence{
			UID: stored.Uid, PointUID: stored.PointUid, Level: stored.Level,
			Outcome: stored.Outcome, AnchorDigest: stored.AnchorDigest,
			EvidenceJSON: stored.EvidenceJson, CreatedAt: stored.CreatedAt,
		}
		return nil
	})
	if err != nil {
		return VerifyEvidence{}, err
	}
	return ev, nil
}

// LatestVerifyEvidence returns the most recent completed verification of
// the EXACT level for one point. There is no level-fallback and no
// point-fallback in this query on purpose: 不继承 is the query's shape, not
// a caller convention. found=false is the ordinary "never verified at this
// level" answer.
func LatestVerifyEvidence(ctx context.Context, db *sqlite.DB, pointUID, level string) (VerifyEvidence, bool, error) {
	if level != VerifyLevelContentMetadata && level != VerifyLevelRestoreDrill {
		return VerifyEvidence{}, false, errs.E(errs.CodeSchemaInvalid, "verify level is outside the vocabulary", "level", level)
	}
	var out VerifyEvidence
	err := db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetLatestVerifyEvidence(ctx,
			opdb.GetLatestVerifyEvidenceParams{PointUid: pointUID, Level: level})
		if err != nil {
			return err
		}
		out = VerifyEvidence{
			UID: row.Uid, PointUID: row.PointUid, Level: row.Level, Outcome: row.Outcome,
			AnchorDigest: row.AnchorDigest, EvidenceJSON: row.EvidenceJson, CreatedAt: row.CreatedAt,
		}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return VerifyEvidence{}, false, nil
	}
	if err != nil {
		return VerifyEvidence{}, false, err
	}
	return out, true, nil
}

// PointByUID loads one ledger row by uid (the restore/verify faces address
// points by uid). found=false is an ordinary outcome.
func PointByUID(ctx context.Context, db *sqlite.DB, uid string) (point RecoveryPoint, found bool, err error) {
	err = db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetRecoveryPointByUID(ctx, uid)
		if err != nil {
			return err
		}
		point = recoveryPointFromValues(row.Uid, row.TaskUid, row.RunKey, row.Slot, row.Tag,
			row.SnapshotID, row.ManifestRoot, row.ManifestDigest, row.ReceiptJson, row.State,
			row.Accessibility, row.Integrity, row.Verification, row.Revision, row.CapturedAt, row.UpdatedAt)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return RecoveryPoint{}, false, nil
	}
	if err != nil {
		return RecoveryPoint{}, false, err
	}
	return point, true, nil
}
