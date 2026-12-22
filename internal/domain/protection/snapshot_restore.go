package protection

// snapshot_restore.go — Snapshot 恢复面(naslo-dpt.1):复制恢复(非破坏
// 性)与覆盖恢复(破坏性动词,确认守卫自足),architecture.md §8.1「恢复
// 采用非破坏性的历史读取/复制,涉及覆盖时明确确认,不默默丢弃较新历
// 史」、02-requirements §13「原位置恢复;恢复到其他位置」。
//
// 语义词汇(Provider 中立;真实 ZFS 适配时 clone≈复制恢复、rollback≈
// 覆盖恢复,产品语义不变):
//
//   - 复制恢复(overwrite=false,NORMAL):把快照内容复制到目标——只创
//     建,绝不替换。覆盖范围内任一条目已存在 = typed RESTORE_CONFLICT
//     (冲突 FAIL only,与 backup 恢复同词),用户清理/换目标后 re-plan。
//   - 覆盖恢复(overwrite=true,DANGEROUS):授权替换确认范围内的既有
//     内容。确认即冻结范围:受理时扫描的「占用集」(路径+现存字节大小)
//     digest 锚进 params;执行前重扫,digest 漂移 = typed 拒绝(绝不放宽
//     也绝不静默收窄——与 destructive_gate.go 的冻结-重验同一精神,自足
//     不依赖;d3z.1 守设备盘,此闸守恢复目标)。范围之外的目标条目永不
//     触碰(镜像删除是另一个动词,不在本票)。
//   - 不默默丢弃较新历史:覆盖恢复在第一次目标写入之前必须先建成「安全
//     快照」(引擎 CreateSnapshot——能力已探测支持);建成失败或结局不可
//     证明 = 拒绝/封存,零目标写入。被替换的较新内容因此永远可回溯,
//     安全快照名落 result。
//
// 执行面门序(每一步都在下一步之前,第一次目标写入前零触碰):
//
//	1. params 派生链复核(planKey 单向派生,伪造计划拒)
//	2. 能力重探测(世界会变:盘拔了/后端换了,执行面不信任受理时)
//	3. 快照在册重读(后端原生历史重列,缺席 = typed NOT_FOUND)
//	4. 覆盖重推导 + digest 对照(NX-0307:受理那次读回不证明执行这次)
//	5. 占用集重扫 + scope digest 对照(覆盖确认的第二阶段)
//	6. 安全快照(仅覆盖恢复;失败/不可证明 → 拒绝/封存,零写入)
//	7. 发布循环:域自持逐条目发布(引擎永不接触最终路径)——暂存读回
//	   复核(字节对锚定条目)→ 普通恢复 os.Link 原子占位(EEXIST=冲突,
//	   绝不 rename 覆盖)/ 覆盖恢复 os.Rename 原子替换(仅确认范围内条
//	   目,发布前重验在册)→ 进度一格;
//	8. NAMES_CONTENTS_ONLY:端口只携带名字+内容,发布权限位固定
//	   0600/0755——快照历史里没有任何特权位可复活(比 lrj.3 更强:无位
//	   可载)。
//
// resume 语义:KindSnapshotRestore 声明 RecoveryUnknown——逐条目发布没
// 有账本面(后端原生历史语义,无 restore_items 可接回),中途被杀无法
// 证明走到哪;boot 封存 interrupted、保留占用;重进必须 re-plan +
// re-confirm(覆盖确认不跨运行继承)。已发布条目不清零(取消是请求)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
)

// KindSnapshotRestore is the snapshot restore execution kind
// ("protection.snapshot.restore"); RecoveryUnknown (see RegisterKinds).
const KindSnapshotRestore = "protection.snapshot.restore"

// SnapshotRestoreDomain is the conflict domain of ONE space's snapshot
// restore: 单 ACTIVE 恢复(同一空间的恢复互斥由占用围栏承担——原位置
// 覆盖与并发复制进同一空间串行;不同空间可并行)。
func SnapshotRestoreDomain(spaceUID string) string { return "protection.snapshot.space." + spaceUID }

// MaxSnapshotCoverageNodes bounds the coverage walk: beyond it the restore
// face refuses (honest bound, never silent truncation — the plan must
// describe the WHOLE coverage or not exist).
const MaxSnapshotCoverageNodes = 100000

// SnapshotScopeItem is one occupied coverage entry: a path of the snapshot
// coverage that exists at the target, with the size observed at scan time.
// For plain restore it is a conflict (refusal reason); for overwrite
// restore it is the confirmation scope — the newer content whose explicit
// replacement the user authorizes (§8.1 不默默丢弃较新历史:范围逐条上
// 屏,确认即冻结)。
//
// Digest freezes the CONTENT of a scoped regular file (streamed sha256 at
// scan time, naslo-cngfk): the publish fence re-reads the scoped path just
// before the replace and refuses on any difference, so a same-size rewrite
// landing after the safety snapshot can no longer be silently swapped out.
// Non-regular scoped objects (the probe never follows, so a symlink/FIFO is
// observed AS itself) carry no digest; the fence still refuses them on
// shape/size and the shrunk remaining window is documented at the fence.
type SnapshotScopeItem struct {
	RelPath string `json:"relPath"`
	Size    int64  `json:"size"`
	Digest  string `json:"digest,omitempty"`
}

// SnapshotRestorePlan is the frozen decision of one snapshot restore (the
// operation params document). Every identity is re-derived at execution:
// the planKey against its own derivation, the coverage/scope digests
// against fresh read-backs.
type SnapshotRestorePlan struct {
	SpaceUID       string `json:"spaceUid"`
	SnapshotName   string `json:"snapshotName"`
	Target         string `json:"target"`
	Overwrite      bool   `json:"overwrite"`
	CoverageDigest string `json:"coverageDigest"`
	// TargetRootID/TargetRel freeze the Storage-anchored addressing of the
	// target (rootId+rel, naslo-o6gl): the execution face re-resolves the
	// root through the assembly port, re-opens and pins it, and walks
	// TargetRel no-follow — the absolute Target is display/gate material
	// the executor NEVER resolves through (the gate→execution TOCTOU). The
	// executor also proves Target == Join(pinned host, TargetRel): the
	// display path binds the anchor to the planKey derivation (which
	// digests Target). A plan without the anchor predates the anchored
	// execution face and is refused (fail-closed: re-plan).
	TargetRootID string `json:"targetRootId"`
	TargetRel    string `json:"targetRel"`
	// ScopeDigest anchors the frozen occupied set (canonical, sorted). For
	// plain restore it is the EMPTY set's digest: any appearance breaks it.
	ScopeDigest string `json:"scopeDigest"`
	// Submitter is the principal who froze this plan (naslo-3ytn): the
	// confirmation of a DANGEROUS overwrite restore is bound to the
	// submitting principal — the domain refuses a confirm from anyone else.
	// It is a WHO-AUTHORIZED fact, not a decision fact: it travels in the
	// frozen params but is deliberately NOT digested into the planKey (the
	// plan identity stays the target/coverage/scope decision; two principals
	// freezing the same decision freeze the same plan).
	Submitter string `json:"submitter,omitempty"`
	PlanKey   string `json:"planKey"`
}

// SnapshotRestorePreview is the 恢复前展示 face (§8.1 来源/目标/覆盖范
// 围): the plan as the user sees it before and at submission, derived from
// the same read-backs the submission freezes (展示与冻结决策永不打架)。
// Occupied is the scan's occupied set — the confirmation scope when
// Overwrite, the refusal reason otherwise.
type SnapshotRestorePreview struct {
	SpaceUID          string              `json:"spaceUid"`
	SnapshotName      string              `json:"snapshotName"`
	SnapshotCreatedAt string              `json:"snapshotCreatedAt,omitempty"`
	Target            string              `json:"target"`
	Overwrite         bool                `json:"overwrite"`
	Coverage          []ManifestItem      `json:"coverage"`
	CoverageDigest    string              `json:"coverageDigest"`
	Occupied          []SnapshotScopeItem `json:"occupied"`
	ScopeDigest       string              `json:"scopeDigest"`
	PlanKey           string              `json:"planKey"`
}

// snapshotRestoreResult is the KindSnapshotRestore result JSON.
type snapshotRestoreResult struct {
	SpaceUID           string `json:"spaceUid"`
	SnapshotName       string `json:"snapshotName"`
	Target             string `json:"target"`
	Overwrite          bool   `json:"overwrite"`
	Total              int    `json:"total"`
	Published          int    `json:"published"`
	SafetySnapshotName string `json:"safetySnapshotName,omitempty"`
}

// scopeDigestFor anchors an occupied set: SHA-256 over the canonical JSON
// of the size-sorted items (the same scan digests identically at admission
// and at the execution re-scan; a drifted world digests differently).
func scopeDigestFor(items []SnapshotScopeItem) (string, error) {
	sorted := sortedScope(items)
	b, err := jsonx.CanonicalJSON(struct {
		Items []SnapshotScopeItem `json:"items"`
	}{sorted})
	if err != nil {
		return "", errs.E(errs.CodeInternal, "protection: overwrite scope is not canonicalizable")
	}
	return jsonSHA256Hex(b), nil
}

// jsonSHA256Hex digests canonical JSON bytes (the anchor helper behind
// scope/plan derivations; CoverageDigestFor shares the construction).
func jsonSHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// sortedScope returns a RelPath-sorted defensive copy (上屏与 digest 序
// 确定)。
func sortedScope(items []SnapshotScopeItem) []SnapshotScopeItem {
	out := append([]SnapshotScopeItem(nil), items...)
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out
}

// SnapshotPlanKeyFor derives the deterministic snapshot restore-plan
// identity: sha256 over the canonical JSON of every decision fact. Any
// changed fact (target/overwrite/coverage/scope) is a different plan.
func SnapshotPlanKeyFor(p SnapshotRestorePlan) (string, error) {
	b, err := jsonx.CanonicalJSON(struct {
		SpaceUID       string `json:"spaceUid"`
		SnapshotName   string `json:"snapshotName"`
		Target         string `json:"target"`
		Overwrite      bool   `json:"overwrite"`
		CoverageDigest string `json:"coverageDigest"`
		ScopeDigest    string `json:"scopeDigest"`
	}{p.SpaceUID, p.SnapshotName, p.Target, p.Overwrite, p.CoverageDigest, p.ScopeDigest})
	if err != nil {
		return "", errs.E(errs.CodeInternal, "protection: snapshot restore plan is not canonicalizable")
	}
	return "srp-" + jsonSHA256Hex(b)[:20], nil
}

// validateSnapshotTarget pins the restore-target placement grammar
// (validatePlacement: rootId present, root-relative rel without
// `.`/`..`/NUL/flag-shaped/over-budget segments, absolute display path
// within the byte budget, never the filesystem root). Unlike the backup
// restore face there is no source-isolation leg: restoring into the live
// space IS the overwrite use case (原位置恢复,02-requirements §13) — the
// overwrite confirmation and the safety snapshot are what make it honest,
// not a silent isolation rule. The live-tree half of the gate (拒绝当前已
// 存在的 symlink 前缀) stays in the assembly's admission gates
// (resolveRootTarget) AND re-runs anchored at execution.
func validateSnapshotTarget(target RestorePlacement) error {
	return validatePlacement(target, "snapshot restore target")
}

// walkSnapshotCoverage derives the WHOLE snapshot coverage from the
// engine's own read-backs (iterative walk, bounded — 超预算 typed 拒绝,
// 绝不静默截断): every node passes the NAMES_CONTENTS_ONLY whitelist and
// the relative-path grammar (decidable), and the result is sorted so the
// coverage digest is a pure function of the read-back.
func (s *Service) walkSnapshotCoverage(ctx context.Context, engine SnapshotEngine, spaceUID, snapshotName string) ([]ManifestItem, error) {
	var out []ManifestItem
	stack := []string{""}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rel := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		nodes, err := engine.SnapshotEntries(ctx, spaceUID, snapshotName, rel)
		if err != nil {
			return nil, fmt.Errorf("protection: coverage walk of %q: %w", snapshotName, err)
		}
		for _, n := range nodes {
			if len(out) >= MaxSnapshotCoverageNodes {
				return nil, errs.E(errs.CodeSchemaInvalid,
					"snapshot coverage exceeds the restore face budget; the plan refuses to describe a truncated coverage",
					"limit", fmt.Sprint(MaxSnapshotCoverageNodes))
			}
			if err := decidable([]ManifestItem{n}); err != nil {
				return nil, err
			}
			out = append(out, n)
			if n.Type == "dir" {
				stack = append(stack, n.RelativePath)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelativePath < out[j].RelativePath })
	return out, nil
}

// scanOccupiedAnchored derives the occupied set: coverage paths that exist
// at the target RIGHT NOW. Files conflict on any existing node;
// directories only when a non-directory sits at the path (mkdirat over an
// existing directory is structure, not content). The scan never touches
// anything, and it is ANCHORED (naslo-o6gl): every probe resolves
// no-follow from the pinned root, so a swapped component is a typed
// refusal — the old path-based Lstat could be redirected through a
// raced-in symlink and scan an alien tree.
//
// Regular scoped files additionally freeze their CONTENT (streamed sha256
// through the anchored fd, naslo-cngfk): path+size alone cannot tell a
// same-size rewrite from the confirmed object, so the publish fence
// re-reads this digest immediately before the replace. The scan reads
// each scoped file once — the same read volume as the fence itself.
func scanOccupiedAnchored(coverage []ManifestItem, ws *restoreWorkspace, targetRel string) ([]SnapshotScopeItem, error) {
	var out []SnapshotScopeItem
	for _, it := range coverage {
		rel := anchorRelJoin(targetRel, it.RelativePath)
		st, err := ws.probeRootRel(rel)
		if err != nil {
			return nil, err
		}
		if !st.Present {
			continue
		}
		if it.Type == "dir" && st.IsDir {
			continue
		}
		item := SnapshotScopeItem{RelPath: it.RelativePath, Size: st.Size}
		if st.IsRegular {
			digest, err := digestOccupiedAnchored(ws, rel, it.RelativePath, st.Size)
			if err != nil {
				return nil, err
			}
			item.Digest = digest
		}
		out = append(out, item)
	}
	return sortedScope(out), nil
}

// digestOccupiedAnchored streams one scoped regular file's content into
// sha256 through a fresh anchored no-follow handle. The probe above and
// this open are two observations of the same name: the open's own identity
// is the authority for the bytes frozen (a shape/size change between them
// is a drift, typed refusal — never a digest of an unobserved world).
func digestOccupiedAnchored(ws *restoreWorkspace, rel, displayRel string, size int64) (string, error) {
	f, fst, err := ws.openRootRel(rel)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return "", errs.E(errs.CodeObservationStale,
				"scoped path disappeared between scan observations; re-plan and re-confirm",
				"path", displayRel)
		}
		return "", err
	}
	defer func() { _ = f.Close() }()
	if !fst.IsRegular || fst.Size != size {
		return "", errs.E(errs.CodeObservationStale,
			"scoped path changed shape between scan observations; re-plan and re-confirm",
			"path", displayRel)
	}
	return digestScopeContent(f, fst.Size, displayRel)
}

// digestScopeContent streams the object behind an OWNED no-follow handle
// into sha256, bounded by the frozen size + 1 (an overlong object is a
// drift, never an unbounded read). A read that does not reproduce the
// frozen size is a drift too: the bytes cannot anchor what was scanned.
func digestScopeContent(f *os.File, size int64, displayRel string) (string, error) {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, size+1))
	if err != nil {
		return "", fmt.Errorf("protection: scoped content digest of %s: %w", displayRel, err)
	}
	if n != size {
		return "", errs.E(errs.CodeObservationStale,
			"scoped path byte size drifted while digesting; re-plan and re-confirm",
			"path", displayRel, "observed", fmt.Sprint(n), "frozen", fmt.Sprint(size))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// BuildSnapshotRestorePlan is the shared admission derivation of
// PreviewSnapshotRestore and SubmitSnapshotRestore (one face, one
// derivation): capability probe, target placement grammar, snapshot
// presence via a fresh engine re-list, coverage walk, anchored occupied
// scan, plan key. Nothing here touches the target beyond anchored probes.
func (s *Service) BuildSnapshotRestorePlan(ctx context.Context, spaceUID, snapshotName string, target RestorePlacement, overwrite bool) (SnapshotRestorePlan, SnapshotRestorePreview, error) {
	engine := s.snapshotEngineOf()
	if err := s.probeSnapshot(ctx, engine, spaceUID); err != nil {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{}, err
	}
	if err := validateSnapshotTarget(target); err != nil {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{}, err
	}
	if snapshotName == "" {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{},
			errs.E(errs.CodeSchemaInvalid, "snapshot restore requires a snapshot name", "field", "snapshotName")
	}
	// 快照在册重读:the restored snapshot must exist in THIS re-list of the
	// native history — a name the backend does not serve is restored from
	// nothing (读回优先).
	entries, err := engine.ListSnapshots(ctx, spaceUID)
	if err != nil {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{}, fmt.Errorf("protection: snapshot re-list: %w", err)
	}
	var entry SnapshotEntry
	found := false
	for _, e := range entries {
		if e.Name == snapshotName {
			entry, found = e, true
			break
		}
	}
	if !found {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{},
			errs.E(errs.CodeNotFound, "snapshot is not present in the backend history", "snapshotName", snapshotName)
	}

	// The anchored probe face for the occupied scan (naslo-o6gl): the
	// Storage root is re-opened and pinned for admission's read-only scan
	// too — the scan's honesty (which tree did we look at?) is anchored the
	// same way the execution's writes are.
	ws, err := openRestoreWorkspace(ctx, s.restoreRootsOf(), target.RootID, target.Rel)
	if err != nil {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{}, err
	}
	defer ws.close()
	if want := filepath.Join(ws.root.path, filepath.FromSlash(target.Rel)); want != filepath.Clean(target.Abs) {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{}, errs.E(errs.CodeObservationStale,
			"snapshot restore display target disagrees with the re-resolved Storage root; re-plan (binding moved or anchor swapped)",
			"rootId", target.RootID, "target", target.Abs)
	}

	coverage, err := s.walkSnapshotCoverage(ctx, engine, spaceUID, snapshotName)
	if err != nil {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{}, err
	}
	coverageDigest, err := CoverageDigestFor(AnchoredManifest{Items: coverage})
	if err != nil {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{}, err
	}
	occupied, err := scanOccupiedAnchored(coverage, ws, target.Rel)
	if err != nil {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{}, err
	}
	scopeDigest, err := scopeDigestFor(occupied)
	if err != nil {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{}, err
	}
	plan := SnapshotRestorePlan{
		SpaceUID:       spaceUID,
		SnapshotName:   snapshotName,
		Target:         filepath.Clean(target.Abs),
		TargetRootID:   target.RootID,
		TargetRel:      target.Rel,
		Overwrite:      overwrite,
		CoverageDigest: coverageDigest,
		ScopeDigest:    scopeDigest,
	}
	planKey, err := SnapshotPlanKeyFor(plan)
	if err != nil {
		return SnapshotRestorePlan{}, SnapshotRestorePreview{}, err
	}
	plan.PlanKey = planKey
	preview := SnapshotRestorePreview{
		SpaceUID:          spaceUID,
		SnapshotName:      snapshotName,
		SnapshotCreatedAt: formatSnapshotTime(entry.CreatedAt),
		Target:            plan.Target,
		Overwrite:         overwrite,
		Coverage:          coverage,
		CoverageDigest:    coverageDigest,
		Occupied:          occupied,
		ScopeDigest:       scopeDigest,
		PlanKey:           planKey,
	}
	return plan, preview, nil
}

// formatSnapshotTime renders an observed backend timestamp (零值 = 后端
// 未报告,省略——事实缺席省略,不伪造时间)。
func formatSnapshotTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return jsonx.FormatTime(t)
}

// PreviewSnapshotRestore is the 恢复前展示 face: no operation, no target
// write beyond anchored probes (纯推导)。
func (s *Service) PreviewSnapshotRestore(ctx context.Context, spaceUID, snapshotName string, target RestorePlacement, overwrite bool) (SnapshotRestorePreview, error) {
	_, preview, err := s.BuildSnapshotRestorePlan(ctx, spaceUID, snapshotName, target, overwrite)
	return preview, err
}

// SubmitSnapshotRestore freezes the plan into an operation and admits it.
// submitter is the authorizing principal (naslo-3ytn): it is frozen into
// the plan params and binds the later DANGEROUS confirmation to it. Danger
// is the product semantics: plain copy restore runs NORMAL (it only
// creates; conflicts refuse at the door); overwrite restore parks
// DANGEROUS until ConfirmSnapshotRestore (覆盖确认是破坏性动词守卫).
func (s *Service) SubmitSnapshotRestore(ctx context.Context, submitter, spaceUID, snapshotName string, target RestorePlacement, overwrite bool) (SnapshotRestorePreview, operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return SnapshotRestorePreview{}, operation.Operation{},
			errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	if submitter == "" {
		return SnapshotRestorePreview{}, operation.Operation{},
			errs.E(errs.CodeSchemaInvalid, "snapshot restore requires a submitting principal", "field", "submitter")
	}
	plan, preview, err := s.BuildSnapshotRestorePlan(ctx, spaceUID, snapshotName, target, overwrite)
	if err != nil {
		return SnapshotRestorePreview{}, operation.Operation{}, err
	}
	if !overwrite && len(preview.Occupied) > 0 {
		// 冲突 FAIL only at the door: a plain restore never replaces; the
		// user resolves the target (or authorizes overwrite explicitly) and
		// re-submits.
		return SnapshotRestorePreview{}, operation.Operation{},
			errs.E(CodeRestoreConflict,
				"restore target holds content inside the snapshot coverage; a plain restore never overwrites: "+boundedIDList(scopePaths(preview.Occupied)),
				"count", fmt.Sprint(len(preview.Occupied)), "planKey", plan.PlanKey)
	}
	plan.Submitter = submitter
	params, err := json.Marshal(plan)
	if err != nil {
		return SnapshotRestorePreview{}, operation.Operation{}, fmt.Errorf("protection: encode snapshot restore plan: %w", err)
	}
	danger := operation.DangerNormal
	if overwrite {
		danger = operation.DangerDangerous
	}
	op, err := runner.Submit(ctx, operation.New{
		Kind:    KindSnapshotRestore,
		Target:  spaceUID,
		Domains: []string{SnapshotRestoreDomain(spaceUID)},
		Params:  params,
		Danger:  danger,
		Subject: submitter,
		// Manual discipline (lrj.3): every submission is a fresh operation;
		// the frozen plan (planKey digest) is the decision identity.
		IdempotencyKey: "protection:snapshot-restore:" + plan.PlanKey + ":" + ids.NewHex(8),
	})
	if err != nil {
		return SnapshotRestorePreview{}, operation.Operation{}, err
	}
	return preview, op, nil
}

// ConfirmSnapshotRestore records the confirmation fact of a DANGEROUS
// overwrite restore and, in the same logical change, drives it toward
// execution (runner.Confirm projection; replay-safe by the store CAS).
// principal is bound to the plan's frozen submitter (naslo-3ytn): a
// confirmation from anyone else is a typed refusal BEFORE any state moves —
// nobody confirms another principal's destructive overwrite. In-flight
// plans frozen before this gate carry no submitter and refuse all confirms
// (fail-closed: re-plan and re-submit).
func (s *Service) ConfirmSnapshotRestore(ctx context.Context, principal, opUID string) (operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	op, err := runner.Get(ctx, opUID)
	if err != nil {
		return operation.Operation{}, err
	}
	var p SnapshotRestorePlan
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"snapshot restore params are not a frozen snapshot restore plan", "cause", err.Error())
	}
	if p.Submitter == "" || p.Submitter != principal {
		return operation.Operation{}, errs.E(errs.CodePermissionDenied,
			"snapshot restore confirmation is bound to the submitting principal", "opUid", opUID)
	}
	return runner.Confirm(ctx, opUID)
}

// scopePaths renders a scope's rel paths (bounded error projection).
func scopePaths(items []SnapshotScopeItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.RelPath
	}
	return out
}

// handleSnapshotRestore is the KindSnapshotRestore handler: the gated
// pipeline of the file head. Every gate before the publish loop is
// zero-effect on the target beyond anchored probes, and the whole target
// side runs through the anchored workspace (naslo-o6gl): the Storage root
// is re-opened and pinned at execution, every traversal/publish walks
// no-follow from the pinned fds.
func (s *Service) handleSnapshotRestore(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p SnapshotRestorePlan
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "protection: restore params are not a frozen snapshot restore plan", "cause", err.Error())
	}
	// Anchor gate (naslo-o6gl): a plan frozen before the anchored execution
	// face carries no Storage root anchor and cannot be executed honestly —
	// refused (re-plan), never executed by path.
	if p.TargetRootID == "" {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"snapshot restore plan carries no Storage root anchor; the anchored execution face refuses it (re-plan)",
			"snapshotName", p.SnapshotName)
	}
	engine := s.snapshotEngineOf()
	// (1) forged-plan gate: the planKey must reproduce its own derivation.
	derive := p
	derive.PlanKey = ""
	wantKey, err := SnapshotPlanKeyFor(derive)
	if err != nil {
		return nil, err
	}
	if wantKey != p.PlanKey {
		return nil, errs.E(errs.CodeSchemaInvalid, "snapshot restore plan key does not match its own derivation; refusing the plan")
	}
	// (2) capability re-probe: the execution face does not trust the
	// admission probe (world changes; 纪律 7).
	if err := s.probeSnapshot(ctx, engine, p.SpaceUID); err != nil {
		return nil, err
	}
	// (3) snapshot presence re-read.
	entries, err := engine.ListSnapshots(ctx, p.SpaceUID)
	if err != nil {
		return nil, fmt.Errorf("protection: snapshot re-list: %w", err)
	}
	present := false
	for _, e := range entries {
		if e.Name == p.SnapshotName {
			present = true
			break
		}
	}
	if !present {
		return nil, errs.E(errs.CodeNotFound,
			"snapshot is no longer present in the backend history; restore refused", "snapshotName", p.SnapshotName)
	}
	// (4) coverage re-derivation + NX-0307 digest gate (zero target writes
	// so far): the admission read-back proves nothing about THIS one.
	coverage, err := s.walkSnapshotCoverage(ctx, engine, p.SpaceUID, p.SnapshotName)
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
			"snapshotName", p.SnapshotName)
	}

	// The anchored execution face (naslo-o6gl): re-resolve the frozen
	// rootId through the port, re-open and PIN the Storage root. From here
	// every target-side act resolves through pinned fds, no-follow. The
	// display consistency gate binds the anchor to the planKey derivation
	// (which digests Target).
	ws, err := openRestoreWorkspace(ctx, s.restoreRootsOf(), p.TargetRootID, p.TargetRel)
	if err != nil {
		return nil, err
	}
	defer ws.close()
	if want := filepath.Join(ws.root.path, filepath.FromSlash(p.TargetRel)); want != filepath.Clean(p.Target) {
		return nil, errs.E(errs.CodeObservationStale,
			"snapshot restore display target disagrees with the re-resolved Storage root; re-plan (binding moved or anchor swapped)",
			"rootId", p.TargetRootID, "target", p.Target)
	}

	// (5) occupied-set re-scan + scope digest gate (the second stage of the
	// overwrite confirmation), anchored: a swapped component is a typed
	// refusal here, never a scan of an alien tree.
	occupied, err := scanOccupiedAnchored(coverage, ws, p.TargetRel)
	if err != nil {
		return nil, err
	}
	scopeDigest, err := scopeDigestFor(occupied)
	if err != nil {
		return nil, err
	}
	if scopeDigest != p.ScopeDigest {
		if p.Overwrite {
			return nil, errs.E(errs.CodeObservationStale,
				"overwrite scope drifted since confirmation (a scoped path changed or an uncovered path appeared); re-plan and re-confirm, never widen",
				"planKey", p.PlanKey)
		}
		return nil, errs.E(CodeRestoreConflict,
			"restore target holds content inside the snapshot coverage; the run never overwrites: "+boundedIDList(scopePaths(occupied)),
			"count", fmt.Sprint(len(occupied)), "planKey", p.PlanKey)
	}
	scope := scopeMap(occupied)

	// (6) safety snapshot (overwrite only), BEFORE the first target write:
	// the newer content being replaced must be snapshotted first — 不默默
	// 丢弃较新历史 is a precondition, not a disclosure. An unprovable
	// outcome seals interrupted with the target untouched; a failed capture
	// is a typed refusal.
	safetyName := ""
	if p.Overwrite {
		entry, err := engine.CreateSnapshot(ctx, p.SpaceUID)
		if err != nil {
			if errors.Is(err, ErrUncertain) {
				return nil, s.sealInterrupted(ctx, op.ID,
					"pre-overwrite safety snapshot outcome cannot be proven; overwrite refused with the target untouched: "+err.Error())
			}
			return nil, errs.E(errs.CodeDependencyBlocked,
				"pre-overwrite safety snapshot failed; overwrite refused rather than discard newer history unsnapshotted: "+err.Error(),
				"spaceUid", p.SpaceUID)
		}
		if entry.Name == "" {
			return nil, errs.E(errs.CodeDependencyBlocked,
				"pre-overwrite safety snapshot produced no observed name; overwrite is unproven and refused",
				"spaceUid", p.SpaceUID)
		}
		safetyName = entry.Name
	}

	// 写面配额闸(naslo-hyrb):发布腿的净增长判定先于任何目标侧效果
	//(安全快照之后的 ensureTargetDir/staging/发布循环全在其后)。声明量
	// = 覆盖文件字节和;覆盖恢复扣除确认范围内将被替换的占用字节(占用
	// 集重扫已证实其在场),下限 0——负增长如实按 0 声明,du 台账由写后
	// 观察校准。普通恢复的占用集恒空(digest 门已拒),声明量即落地字节。
	// 拒绝 typed 透传,目标零效果(安全快照是读侧历史,不是目标效果),
	// run FAIL。
	var restoreBytes int64
	for _, it := range coverage {
		if it.Type != "dir" {
			restoreBytes += it.Size
		}
	}
	if p.Overwrite {
		for _, occ := range occupied {
			restoreBytes -= occ.Size
		}
		if restoreBytes < 0 {
			restoreBytes = 0
		}
	}
	if err := restoreQuotaEvaluate(ctx, p.Target, restoreBytes); err != nil {
		return nil, err
	}

	// Target + run-private staging (the ONLY place restore bytes land
	// before publication; fresh per attempt — the plan re-run is a re-plan,
	// RecoveryUnknown never resumes). Both anchored under the pinned root.
	if err := ws.ensureTargetDir(); err != nil {
		return nil, err
	}
	if err := ws.ensureStagingDir(stagingDirName(p.PlanKey)); err != nil {
		return nil, err
	}
	// Staging cleanup on EVERY exit (naslo-nhun, same defer shape as the
	// restic paths restore_service.go/external_restore.go): a cancelled or
	// failed run must not leave the 0700 scratch and its staged bytes in
	// the target. Best-effort and anchored — cleanupStaging only sweeps the
	// pinned staging tree (fd+name identity checked), never published
	// content; the facts live at the target and in the ledger, never in
	// the scratch (which is fresh per attempt — a re-run re-plans, staging
	// is never resumed).
	defer func() {
		if err := ws.cleanupStaging(); err != nil {
			log.Printf("protection: snapshot restore staging cleanup of %s: %v", ws.stagingName, err)
		}
	}()

	// (7) publish loop: per-item staged read-back, then the mode's publish
	// act. The domain owns every final-path write; the engine never sees
	// one.
	store := operation.NewStore(s.db)
	total := len(coverage)
	published := 0
	for i, it := range coverage {
		if err := ctx.Err(); err != nil {
			return nil, err // cooperative exit; the runner lands the state
		}
		if it.Type == "dir" {
			if err := publishSnapshotDir(ws, p, scope, it); err != nil {
				return nil, err
			}
		} else {
			if err := s.publishSnapshotFile(ctx, engine, ws, p, scope, it); err != nil {
				return nil, err
			}
		}
		published++
		if _, err := store.SetProgress(ctx, op.ID, op.ClaimEpoch, int64(i+1), int64(total)); err != nil {
			return nil, err
		}
	}
	// 写后单 scope du 观察(naslo-hyrb):有落地才观察;失败由装配留痕,
	// 不翻转结算(观察是台账校准,不是写的一部分)。
	if published > 0 {
		restoreQuotaRecord(ctx, p.Target)
	}

	return marshalResult(snapshotRestoreResult{
		SpaceUID:           p.SpaceUID,
		SnapshotName:       p.SnapshotName,
		Target:             p.Target,
		Overwrite:          p.Overwrite,
		Total:              total,
		Published:          published,
		SafetySnapshotName: safetyName,
	})
}

// scopeMap keys the occupied set by rel path (publish-time membership).
func scopeMap(items []SnapshotScopeItem) map[string]SnapshotScopeItem {
	out := make(map[string]SnapshotScopeItem, len(items))
	for _, it := range items {
		out[it.RelPath] = it
	}
	return out
}

// verifyScopedContent is the publish fence's content leg (naslo-cngfk):
// open the scoped target path no-follow through the pinned target, prove it
// is still a regular file of the frozen size, stream its sha256 and compare
// against the frozen digest. Any difference is a typed stale refusal with
// the scene kept — the frozen scope authorizes exactly the content the user
// confirmed, never whatever now sits at the name.
func verifyScopedContent(ws *restoreWorkspace, rel string, scoped SnapshotScopeItem) error {
	f, st, err := ws.openTargetRel(rel)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return errs.E(errs.CodeObservationStale,
				"scoped path disappeared after confirmation; re-plan and re-confirm",
				"path", rel)
		}
		return err
	}
	defer func() { _ = f.Close() }()
	if !st.IsRegular || st.Size != scoped.Size {
		return errs.E(errs.CodeObservationStale,
			"scoped path changed shape after confirmation; re-plan and re-confirm",
			"path", rel)
	}
	digest, err := digestScopeContent(f, scoped.Size, rel)
	if err != nil {
		return err
	}
	if digest != scoped.Digest {
		return errs.E(errs.CodeObservationStale,
			"scoped path content drifted after confirmation (same size, different bytes); the newer content is not part of the frozen scope: re-plan and re-confirm, never replace",
			"path", rel)
	}
	return nil
}

// publishSnapshotDir publishes one directory node. A scoped path still
// carrying a non-directory at execution is displaced (the confirmed scope
// authorizes exactly this); anything else is an anchored mkdirat chain
// (structure, not content). The displacement runs the SAME content fence as
// the file publish (naslo-cngfk): the frozen scope authorizes the size and
// bytes the user confirmed, so a same-size rewrite that landed after the
// safety snapshot refuses here too instead of being unlinked. Every step
// resolves through the pinned target fd, no-follow — a swapped-in symlinked
// component refuses, never redirects the chain.
func publishSnapshotDir(ws *restoreWorkspace, p SnapshotRestorePlan, scope map[string]SnapshotScopeItem, it ManifestItem) error {
	if p.Overwrite {
		if scoped, inScope := scope[it.RelativePath]; inScope {
			st, err := ws.probeTargetRel(it.RelativePath)
			if err != nil {
				return err
			}
			if st.Present && !st.IsDir {
				if st.IsLink {
					return errs.E(errs.CodeObservationStale,
						"scoped path became a symlink after confirmation; re-plan and re-confirm",
						"path", it.RelativePath)
				}
				if st.Size != scoped.Size {
					return errs.E(errs.CodeObservationStale,
						"scoped path byte size drifted after confirmation; re-plan and re-confirm",
						"path", it.RelativePath, "observed", fmt.Sprint(st.Size), "frozen", fmt.Sprint(scoped.Size))
				}
				if scoped.Digest != "" {
					if err := verifyScopedContent(ws, it.RelativePath, scoped); err != nil {
						return err
					}
				}
				if err := ws.unlinkTargetRel(it.RelativePath); err != nil {
					return err
				}
			}
		}
	}
	if err := ws.mkdirAllTargetRel(it.RelativePath); err != nil {
		return err
	}
	return nil
}

// publishSnapshotFile stages one file's history bytes (staged read-back:
// the byte count must reproduce the anchored node — an engine that served
// fewer bytes never publishes), then lands them at the final path by the
// mode's act: plain restore an anchored no-replace hard link (EEXIST =
// raced-in conflict, never replace) with the post-link identity
// re-verification; overwrite restore an anchored renameat2 replace (scoped
// paths only, existence re-verified just before) with the same post-rename
// identity re-verification (naslo-7pt7: 发布即已证字节). The staged copy
// itself is created O_NOFOLLOW through the pinned staging fd chain.
func (s *Service) publishSnapshotFile(ctx context.Context, engine SnapshotEngine, ws *restoreWorkspace, p SnapshotRestorePlan, scope map[string]SnapshotScopeItem, it ManifestItem) error {
	rc, declared, err := engine.OpenSnapshotFile(ctx, p.SpaceUID, p.SnapshotName, it.RelativePath)
	if err != nil {
		return fmt.Errorf("protection: snapshot file open %s: %w", it.RelativePath, err)
	}
	// Leg 1 — the engine's declared size must already agree with the
	// anchored node: a read-back that announces different bytes is refused
	// before anything is staged.
	if declared != it.Size {
		rc.Close()
		return errs.E(errs.CodeDependencyBlocked,
			"snapshot read-back size disagrees with the anchored node; refusing unproven bytes",
			"path", it.RelativePath, "declared", fmt.Sprint(declared), "anchored", fmt.Sprint(it.Size))
	}
	out, err := ws.createStaged(it.RelativePath)
	if err != nil {
		rc.Close()
		return err
	}
	// naslo-g5bx1②:暂存拷贝按锚定尺寸逐块预算(restore_dump.go 同款
	// 纪律)——声明量校验在先、事后长度校验在后,中间的无界 io.Copy 在
	// 引擎返回超量流时可瞬时超写(仅进 run 私有暂存,defer 清扫,但磁盘
	// 可被打满后才失败);LimitReader(size+1) 让超量流在此截断,既有
	// 的 n != it.Size 校验把截断折成 typed 拒绝。
	n, copyErr := io.Copy(out, io.LimitReader(rc, it.Size+1))
	closeErr := rc.Close()
	closeOutErr := out.Close()
	if copyErr != nil {
		return fmt.Errorf("protection: snapshot file staging of %s: %w", it.RelativePath, copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("protection: snapshot file close %s: %w", it.RelativePath, closeErr)
	}
	if closeOutErr != nil {
		return fmt.Errorf("protection: staged close of %s: %w", it.RelativePath, closeOutErr)
	}
	// Leg 2 — the staged write must have carried exactly the anchored
	// bytes; Leg 3 — the staged INODE is re-proven (no-follow, identity off
	// the opened fd): the publish proof is the staged read-back, never the
	// copy's quiet return.
	if n != it.Size {
		return errs.E(errs.CodeDependencyBlocked,
			"staged bytes disagree with the anchored snapshot node; the run refuses to publish unproven bytes",
			"path", it.RelativePath, "staged", fmt.Sprint(n), "anchored", fmt.Sprint(it.Size))
	}
	fd, st, err := ws.openStaged(it.RelativePath)
	if err != nil {
		return err
	}
	if st.Size != it.Size {
		ws.closeStaged(fd)
		return errs.E(errs.CodeDependencyBlocked,
			"staged read-back disagrees with the anchored node size",
			"path", it.RelativePath, "staged", fmt.Sprint(st.Size), "anchored", fmt.Sprint(it.Size))
	}
	ws.closeStaged(fd)

	if p.Overwrite {
		if scoped, inScope := scope[it.RelativePath]; inScope {
			// Confirmed replacement: the path must still carry the scoped
			// content shape just before the atomic replace; drift refuses
			// (scope never widens or silently narrows mid-run). Anchored
			// probe: a raced-in symlink is observed AS a symlink and
			// refused, never followed.
			fi, err := ws.probeTargetRel(it.RelativePath)
			if err != nil {
				return err
			}
			if !fi.Present || fi.IsDir {
				return errs.E(errs.CodeObservationStale,
					"scoped path changed shape after confirmation; re-plan and re-confirm",
					"path", it.RelativePath)
			}
			// 发布围栏(naslo-9y53,内容级 naslo-cngfk):占用集重扫(步骤5)
			// 与安全快照(步骤6)都止步于发布循环之前——安全快照之后、
			// rename 之前落入 scoped 路径的外部写入不在快照里也过不了
			// digest 门,这道最后围栏必须按冻结 scope 复核内容形状:锚定
			// 探测以 AT_SYMLINK_NOFOLLOW 采集,IsLink 如实可见,逐路径
			// 字节尺寸与冻结值对照,常规文件再流式 sha256 与冻结 digest
			// 对照(同尺寸改写不可分辨不再是上限——写入落到哪个字节都
			// 改变内容 digest)。任一失配 = typed OBSERVATION_STALE 拒绝
			// (re-plan + re-confirm),现场保留,绝不 renameOverFinal 静默
			// 替换。体积成本与步骤5 的扫描同量级:每个 scoped 文件多读
			// 一遍;非普通文件(符号链接/FIFO/目录已在形状门被拒)没有
			// 内容 digest,形状/尺寸/链接门是它们可证明的围栏。
			if fi.IsLink {
				return errs.E(errs.CodeObservationStale,
					"scoped path became a symlink after confirmation; re-plan and re-confirm",
					"path", it.RelativePath)
			}
			if fi.Size != scoped.Size {
				return errs.E(errs.CodeObservationStale,
					"scoped path byte size drifted after confirmation; re-plan and re-confirm",
					"path", it.RelativePath, "observed", fmt.Sprint(fi.Size), "frozen", fmt.Sprint(scoped.Size))
			}
			if scoped.Digest != "" {
				if err := verifyScopedContent(ws, it.RelativePath, scoped); err != nil {
					return err
				}
			}
			if err := ws.renameOverFinal(it.RelativePath, it.RelativePath, st); err != nil {
				return err
			}
			return nil
		}
	}
	// Plain create (both modes, unscoped paths): atomic no-replace — the
	// anchored link fails EEXIST if anything raced in (a rename would
	// silently REPLACE, the one thing an unscoped publish must never do),
	// then the post-link identity re-verification.
	if err := ws.publishLinkedFile(it.RelativePath, it.RelativePath, st); err != nil {
		return err
	}
	return nil
}
