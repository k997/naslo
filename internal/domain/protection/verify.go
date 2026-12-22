package protection

// verify.go — 验证域(naslo-lrj.3,architecture.md §8.1"成功以数据读回
// 复核为准")。两级验证,词表沿用旧仓 verify.go 审计行:
//
//   - CONTENT_METADATA(元数据级):锚定清单重推导——从引擎自己的读回
//     重推导 manifest 并对照账本锚(naslo 的映射:restic ls 元数据面的
//     "还是那个点"证明;旧仓此级为逐对象流式 hash+size,restic 形态下
//     清单锚定复核是其元数据等价物,内容级证据由 RESTORE_DRILL 承担);
//   - RESTORE_DRILL(内容级):真走 restore 缝——整树抽取进一次性隔离
//     目录,逐 item 读回(存在性/类型/字节数对照锚定清单),§8.1 数据
//     读回复核的本义。
//
// 不继承(票面钉死,两条都是结构性的,不是调用方约定):
//   - 级不继承:证据行以 (point_uid, level) 为查询面,LatestVerifyEvidence
//     只答精确 level——父点的 CONTENT_METADATA PASSED 永远不是该点(或
//     任何点)的 RESTORE_DRILL 证据,"上次验证过"不升级;
//   - 点不继承:证据行绑定单点 uid;另一个点的验证只能来自它自己的
//     读回(每个消费面自读回、自对照锚,NX-0307/NX-0208 的教训)。
//
// 证据与升级(NX-0476 producer 纪律):只有"完成了且得出结论"的验证落
// 证据行(PASSED/FAILED + 具体证据);机制失败(引擎起不来、读回 IO
// 失败)不落证据、不升级 integrity——那是运行失败,不是内容坏。
// RESTORE_DRILL 的读回失配(缺文件/类型错/字节数错)是具体内容证据 →
// integrity 轴 DAMAGED(MarkIntegrity);DRILL PASSED 是可恢复性证明 →
// DAMAGED 愈合为 HEALTHY(reproof 只恢复已证范围)。CONTENT_METADATA
// 不写 integrity 轴:元数据级既证明不了内容坏,也证明不了内容好。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
)

// KindVerifyRun is the verify execution kind. RecoveryRerun: verification
// is world-read-only (the drill's temp directory is run-private scratch) —
// a re-run from params is the declared recovery, no per-item evidence
// needed.
const KindVerifyRun = "protection.verify.run"

// drillScratchPrefix 是 RESTORE_DRILL 抽取树在 scratch 根下的前缀
// (naslo-ty9o):boot 清点(SweepDrillScratch)按前缀+属主回收 SIGKILL
// 遗留(defer RemoveAll 只覆盖优雅退出路径)。
const drillScratchPrefix = "naslo-drill-"

// ReasonDrillScratchNotWired 是未注入 drill scratch 根的装配的诚实降级词
// (naslo-ty9o;restore_placement.go 的 RESTORE_ROOTS_NOT_WIRED 同族):
// 整快照抽取必须有数据面落点,装配缺席时 typed 拒绝——静默回落 /tmp 会把
// 本票修的无界崩溃泄漏原样带回(fail-closed,绝不 fail-open)。
const ReasonDrillScratchNotWired = "DRILL_SCRATCH_NOT_WIRED"

// EnableDrillScratch 接线 RESTORE_DRILL 的 scratch 根(naslo-ty9o;装配
// 落数据面 <data-dir>/scratch,0700):抽取树与空间预算都以它为落点。
// EnableSnapshots/EnableRestoreRoots 同款接线纪律——必须先于
// RegisterKinds;空路径是接线 bug(fail-closed:无默认,不猜 /tmp);
// 重复接入 typed 拒绝。
func (s *Service) EnableDrillScratch(root string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if root == "" {
		return errs.E(errs.CodeInternal, "protection: drill scratch root is required (fail-closed,无默认)")
	}
	if s.drillScratch != "" {
		return errs.E(errs.CodeInternal, "protection: drill scratch root is already wired")
	}
	if s.runner != nil {
		return errs.E(errs.CodeInternal, "protection: EnableDrillScratch must precede RegisterKinds")
	}
	s.drillScratch = root
	return nil
}

// drillScratchOf 返回已接线的 drill scratch 根("" = 未接入)。
func (s *Service) drillScratchOf() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drillScratch
}

// VerifyDomain is the conflict domain of one point's verification (one
// verify at a time per point; restore and verify do NOT fence each other —
// verification reads the repository, restore publishes to an isolated
// target; neither invalidates the other's facts).
func VerifyDomain(pointUID string) string { return "protection.verify.point." + pointUID }

// verifyParams is the KindVerifyRun params: the point identity plus the
// anchor the run must verify against. Derivations are re-checked at
// execution (same forged-plan posture as restore/run).
type verifyParams struct {
	PointUID     string `json:"pointUid"`
	RunKey       string `json:"runKey"`
	Tag          string `json:"tag"`
	SnapshotID   string `json:"snapshotId"`
	AnchorDigest string `json:"anchorDigest"`
	Level        string `json:"level"`
}

// verifyResult is the KindVerifyRun result JSON.
type verifyResult struct {
	PointUID      string `json:"pointUid"`
	Level         string `json:"level"`
	Outcome       string `json:"outcome"`
	Items         int    `json:"items,omitempty"`
	EvidenceUID   string `json:"evidenceUid"`
	AnchorDigest  string `json:"anchorDigest"`
	Reason        string `json:"reason,omitempty"`
	IntegrityNote string `json:"integrityNote,omitempty"`
}

// SubmitVerify admits one verification of one point at one level. DAMAGED
// points are admissible ON PURPOSE: the verify flow owns the disposition
// of damaged points (retention.go) — re-verification is how a suspicion is
// proven or refuted.
func (s *Service) SubmitVerify(ctx context.Context, submitter, pointUID, level string) (operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	if level != VerifyLevelContentMetadata && level != VerifyLevelRestoreDrill {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid, "verify level is outside the vocabulary", "level", level)
	}
	point, found, err := PointByUID(ctx, s.db, pointUID)
	if err != nil {
		return operation.Operation{}, err
	}
	if !found {
		return operation.Operation{}, errs.E(errs.CodeNotFound, "recovery point not found", "uid", pointUID)
	}
	if point.State != PointStateActive {
		return operation.Operation{}, errs.E(errs.CodeDependencyBlocked,
			"recovery point is not ACTIVE; removed points do not verify", "state", point.State)
	}
	if point.Accessibility != PointAccessibilityPresent {
		return operation.Operation{}, errs.E(errs.CodeDependencyBlocked,
			"recovery point is not PRESENT in the repository; re-list before verify", "accessibility", point.Accessibility)
	}
	params, err := json.Marshal(verifyParams{
		PointUID:     point.UID,
		RunKey:       point.RunKey,
		Tag:          point.Tag,
		SnapshotID:   point.SnapshotID,
		AnchorDigest: point.ManifestDigest,
		Level:        level,
	})
	if err != nil {
		return operation.Operation{}, fmt.Errorf("protection: encode verify params: %w", err)
	}
	return runner.Submit(ctx, operation.New{
		Kind:    KindVerifyRun,
		Target:  pointUID,
		Domains: []string{VerifyDomain(pointUID)},
		Params:  params,
		Subject: submitter,
	})
}

// handleVerify is the KindVerifyRun handler.
func (s *Service) handleVerify(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p verifyParams
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "protection: verify params are not a verify plan", "cause", err.Error())
	}
	// Derivation gates (forged-plan posture).
	if p.PointUID != PointUIDFor(p.RunKey) || p.Tag != TagFor(p.PointUID) {
		return nil, errs.E(errs.CodeSchemaInvalid, "verify params identity chain is broken; refusing the plan")
	}
	point, found, err := PointByUID(ctx, s.db, p.PointUID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errs.E(errs.CodeNotFound, "recovery point not found", "uid", p.PointUID)
	}
	if point.ManifestDigest != p.AnchorDigest || point.SnapshotID != p.SnapshotID || point.Tag != p.Tag {
		return nil, errs.E(errs.CodeVersionConflict,
			"verify plan anchor disagrees with the ledger row; refusing the plan", "uid", p.PointUID)
	}
	if point.Accessibility != PointAccessibilityPresent || point.State != PointStateActive {
		return nil, errs.E(errs.CodeDependencyBlocked,
			"recovery point is not an ACTIVE PRESENT row at execution; refusing", "uid", p.PointUID)
	}

	switch p.Level {
	case VerifyLevelContentMetadata:
		return s.verifyContentMetadata(ctx, op.ID, point)
	case VerifyLevelRestoreDrill:
		return s.verifyRestoreDrill(ctx, op.ID, point)
	default:
		return nil, errs.E(errs.CodeSchemaInvalid, "verify level is outside the vocabulary", "level", p.Level)
	}
}

// verifyContentMetadata is the metadata level: the anchored re-derivation
// (the engine's own read-back gated against the ledger anchor — the same
// discipline every consumer face runs for itself). No integrity writes:
// metadata cannot prove content good or bad.
func (s *Service) verifyContentMetadata(ctx context.Context, opID string, point RecoveryPoint) (json.RawMessage, error) {
	if verr := s.engine.VerifyAnchored(ctx, point.Tag, point.SnapshotID, point.ManifestDigest); verr != nil {
		if errors.Is(verr, ErrUncertain) {
			return nil, s.sealInterrupted(ctx, opID, "verify read-back outcome cannot be proven: "+verr.Error())
		}
		if ctxErr(verr) {
			return nil, verr
		}
		if !errors.Is(verr, ErrReadbackRefuted) {
			// The read-back itself failed (engine unavailable, spawn
			// refused, IO broken): a MECHANISM failure — the operation
			// fails, no evidence row, no integrity move (机制失败不升级:
			// "engine down" is not "content bad").
			return nil, verr
		}
		// A completed read-back that refutes the anchor is CONCRETE
		// evidence — whether the tagged snapshot is gone or its tree no
		// longer derives to the anchor, the point is provably not "the
		// recoverable thing the ledger anchored". The failure is recorded
		// as evidence, and the integrity axis moves to DAMAGED (受损点
		// 不充数不成为删除候选、不恢复;the NX-0476 producer face).
		if _, merr := MarkIntegrity(ctx, s.db, point.TaskUID, point.SnapshotID, PointIntegrityDamaged); merr != nil {
			return nil, merr
		}
		ev, err := RecordVerifyEvidence(ctx, s.db, VerifyEvidence{
			PointUID:     point.UID,
			Level:        VerifyLevelContentMetadata,
			Outcome:      VerifyOutcomeFailed,
			AnchorDigest: point.ManifestDigest,
			EvidenceJSON: evidenceJSON("anchored re-derivation refused: " + verr.Error()),
		})
		if err != nil {
			return nil, err
		}
		return marshalResult(verifyResult{
			PointUID: point.UID, Level: VerifyLevelContentMetadata, Outcome: VerifyOutcomeFailed,
			AnchorDigest: point.ManifestDigest, EvidenceUID: ev.UID,
			Reason:        "anchored re-derivation refused: " + boundedText(verr.Error()),
			IntegrityNote: "integrity moved to DAMAGED (concrete refutation of the anchor)",
		})
	}
	ev, err := RecordVerifyEvidence(ctx, s.db, VerifyEvidence{
		PointUID:     point.UID,
		Level:        VerifyLevelContentMetadata,
		Outcome:      VerifyOutcomePassed,
		AnchorDigest: point.ManifestDigest,
		EvidenceJSON: evidenceJSON("anchored manifest re-derivation matches the ledger anchor"),
	})
	if err != nil {
		return nil, err
	}
	return marshalResult(verifyResult{
		PointUID: point.UID, Level: VerifyLevelContentMetadata, Outcome: VerifyOutcomePassed,
		AnchorDigest: point.ManifestDigest, EvidenceUID: ev.UID,
	})
}

// verifyRestoreDrill is the content level: a REAL restore into run-private
// scratch, then the item-by-item data read-back against the anchored
// manifest (§8.1 成功以数据读回复核为准). PASSED heals DAMAGED (a drill is
// a recoverability proof — reproof restores the proven range); a read-back
// mismatch is concrete content evidence and lands DAMAGED.
func (s *Service) verifyRestoreDrill(ctx context.Context, opID string, point RecoveryPoint) (json.RawMessage, error) {
	manifest, err := s.engine.AnchoredItems(ctx, point.Tag, point.SnapshotID, point.ManifestDigest)
	if err != nil {
		if errors.Is(err, ErrUncertain) {
			return nil, s.sealInterrupted(ctx, opID, "drill read-back outcome cannot be proven: "+err.Error())
		}
		if ctxErr(err) {
			return nil, err
		}
		return nil, errs.E(errs.CodeObservationStale,
			"drill read-back is not provably the anchored point; drill refused", "uid", point.UID,
			"cause", err.Error())
	}
	if err := decidable(manifest.Items); err != nil {
		return nil, err
	}

	// Drill scratch(naslo-ty9o):抽取树落装配注入的数据面 scratch 根,
	// 绝不落 /tmp——defer RemoveAll 只覆盖优雅退出,SIGKILL 的遗留由 boot
	// 清点按前缀+属主回收(SweepDrillScratch)。未接线 = typed 拒绝
	//(fail-closed:整快照抽取必须有可回收的落点,回落 /tmp 是被修掉的
	// 无界泄漏)。
	scratch := s.drillScratchOf()
	if scratch == "" {
		return nil, errs.E(errs.CodeDependencyBlocked,
			"restore drill is refused: this assembly wires no drill scratch root (DRILL_SCRATCH_NOT_WIRED)",
			"reason", ReasonDrillScratchNotWired, "uid", point.UID)
	}
	// 空间预算(naslo-ty9o,抽取前):按覆盖清单文件字节总和对照 scratch
	// 根空闲空间,不足 typed 拒绝——大快照钻探不得把落点打满后才失败。
	// 词汇沿用本地空闲空间拒绝的既有语义(files 归档 spool 同款
	// PAYLOAD_TOO_LARGE);这是机制性不足,不落证据、不动 integrity。
	if err := drillScratchBudget(scratch, manifest.Items); err != nil {
		return nil, err
	}
	drill, err := os.MkdirTemp(scratch, drillScratchPrefix)
	if err != nil {
		return nil, fmt.Errorf("protection: drill scratch: %w", err)
	}
	defer func() {
		// Cleanup is best-effort: scratch loss never changes an outcome —
		// the evidence lives in verify_evidence, not in the temp dir.
		if rerr := os.RemoveAll(drill); rerr != nil {
			log.Printf("protection: drill scratch cleanup of %s: %v", drill, rerr)
		}
	}()

	var ws *restoreWorkspace
	if dumper, ok := s.engine.(StreamDumper); ok {
		root, err := openRestoreRoot(drill)
		if err != nil {
			return nil, fmt.Errorf("protection: drill staging root: %w", err)
		}
		ws = &restoreWorkspace{root: root}
		defer ws.close()
		if err := ws.ensureTargetDir(); err != nil {
			return nil, fmt.Errorf("protection: drill target pin: %w", err)
		}
		if err := ws.ensureStagingDir("dump"); err != nil {
			return nil, fmt.Errorf("protection: drill staging create: %w", err)
		}
		defer func() {
			if err := ws.cleanupStaging(); err != nil {
				log.Printf("protection: drill staging cleanup: %v", err)
			}
		}()
		if err := extractManifestDump(ctx, dumper, point.SnapshotID, manifest.Root, manifest.Items, manifest.Items, ws); err != nil {
			if errors.Is(err, ErrUncertain) {
				return nil, s.sealInterrupted(ctx, opID, "drill extraction outcome cannot be proven: "+err.Error())
			}
			if ctxErr(err) {
				return nil, err
			}
			return nil, fmt.Errorf("protection: drill extraction: %w", err)
		}
		for _, it := range manifest.Items {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			rel, err := anchorStagedRel(manifest.Root, it.RelativePath)
			if err != nil {
				return nil, err
			}
			st, err := ws.probeStaged(rel)
			if err != nil || !st.Present || (it.Type == "dir" && !st.IsDir) || (it.Type == "file" && (!st.IsRegular || st.Size != it.Size)) {
				return s.drillFailed(ctx, point, manifest,
					fmt.Sprintf("staged read-back disagrees with anchored item %s", it.RelativePath))
			}
		}
	} else {
		if _, err := s.engine.RestoreExtract(ctx, point.SnapshotID, drill); err != nil {
			if errors.Is(err, ErrUncertain) {
				return nil, s.sealInterrupted(ctx, opID, "drill extraction outcome cannot be proven: "+err.Error())
			}
			if ctxErr(err) {
				return nil, err
			}
			return nil, fmt.Errorf("protection: drill extraction: %w", err)
		}
		for _, it := range manifest.Items {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			staged := filepath.Join(drill, manifest.Root, it.RelativePath)
			fi, ferr := os.Lstat(staged)
			switch {
			case ferr != nil:
				return s.drillFailed(ctx, point, manifest,
					fmt.Sprintf("staged tree is missing anchored item %s", it.RelativePath))
			case it.Type == "dir" && !fi.IsDir():
				return s.drillFailed(ctx, point, manifest,
					fmt.Sprintf("staged %s is not a directory where the anchor carries one", it.RelativePath))
			// naslo-g5bx1①:symlink 的 Lstat size 是目标串长度,与锚定
			// size 巧合相等时会以「file」形态蒙混——锚定项必须是普通
			// 文件(dump 分支 probeStaged 的 IsRegular 同款纪律)。
			case it.Type == "file" && (fi.IsDir() || !fi.Mode().IsRegular()):
				return s.drillFailed(ctx, point, manifest,
					fmt.Sprintf("staged %s is not a regular file where the anchor carries one", it.RelativePath))
			case it.Type == "file" && fi.Size() != it.Size:
				return s.drillFailed(ctx, point, manifest,
					fmt.Sprintf("staged %s carries %d bytes where the anchor carries %d",
						it.RelativePath, fi.Size(), it.Size))
			}
		}
	}

	ev, err := RecordVerifyEvidence(ctx, s.db, VerifyEvidence{
		PointUID:     point.UID,
		Level:        VerifyLevelRestoreDrill,
		Outcome:      VerifyOutcomePassed,
		AnchorDigest: point.ManifestDigest,
		EvidenceJSON: evidenceJSON(fmt.Sprintf(
			"restore drill reproduced all %d anchored items (type+size read-back)", len(manifest.Items))),
	})
	if err != nil {
		return nil, err
	}
	// A passed drill is a recoverability proof: DAMAGED heals (reproof
	// restores the proven range — here the whole anchored coverage).
	healed, err := MarkIntegrity(ctx, s.db, point.TaskUID, point.SnapshotID, PointIntegrityHealthy)
	if err != nil {
		return nil, err
	}
	note := ""
	if healed {
		note = "integrity healed to HEALTHY (drill is a recoverability proof)"
	}
	return marshalResult(verifyResult{
		PointUID: point.UID, Level: VerifyLevelRestoreDrill, Outcome: VerifyOutcomePassed,
		Items: len(manifest.Items), AnchorDigest: point.ManifestDigest, EvidenceUID: ev.UID,
		IntegrityNote: note,
	})
}

// drillFailed lands the concrete-content-evidence branch of the drill:
// FAILED evidence row + integrity DAMAGED + a failed operation carrying
// the mismatch.
func (s *Service) drillFailed(ctx context.Context, point RecoveryPoint, manifest AnchoredManifest, reason string) (json.RawMessage, error) {
	if _, err := MarkIntegrity(ctx, s.db, point.TaskUID, point.SnapshotID, PointIntegrityDamaged); err != nil {
		return nil, err
	}
	ev, err := RecordVerifyEvidence(ctx, s.db, VerifyEvidence{
		PointUID:     point.UID,
		Level:        VerifyLevelRestoreDrill,
		Outcome:      VerifyOutcomeFailed,
		AnchorDigest: point.ManifestDigest,
		EvidenceJSON: evidenceJSON(reason),
	})
	if err != nil {
		return nil, err
	}
	return marshalResult(verifyResult{
		PointUID: point.UID, Level: VerifyLevelRestoreDrill, Outcome: VerifyOutcomeFailed,
		Items: len(manifest.Items), AnchorDigest: point.ManifestDigest, EvidenceUID: ev.UID,
		Reason:        reason,
		IntegrityNote: "integrity moved to DAMAGED (concrete content evidence)",
	})
}

// evidenceJSON renders one bounded evidence document (canonical single-line
// JSON; the shape is one reason string — evidence is a fact note, not a
// log).
func evidenceJSON(reason string) string {
	b, err := json.Marshal(map[string]string{"reason": reason})
	if err != nil {
		return `{"reason":"evidence encode failure"}`
	}
	return string(b)
}

// drillScratchBudget 是 drill 前的空间预算腿(naslo-ty9o):need = 覆盖
// 清单文件字节总和(目录不占预算),avail = scratch 根 statfs 的
// Bavail*Bsize(非特权可用,与 files 归档 spool 同一观察口径);不足
// typed 拒绝(PAYLOAD_TOO_LARGE,确定性失败:释放空间后重跑收敛,盲
// 重试永不自愈,纪律 6)。
func drillScratchBudget(root string, items []ManifestItem) error {
	var need int64
	for _, it := range items {
		if it.Type == "file" {
			need += it.Size
		}
	}
	var st unix.Statfs_t
	if err := unix.Statfs(root, &st); err != nil {
		return fmt.Errorf("protection: inspect drill scratch free space: %w", err)
	}
	avail := int64(st.Bavail) * int64(st.Bsize)
	if need > avail {
		return errs.E(errs.CodePayloadTooLarge,
			"protection: drill coverage exceeds the scratch root's free space; refusing before extraction",
			"needed", fmt.Sprint(need), "available", fmt.Sprint(avail))
	}
	return nil
}

// SweepDrillScratch 是 drill scratch 的 boot 清点腿(naslo-ty9o):SIGKILL
// 不走 defer RemoveAll,抽取树遗留由启动时按「前缀 + 属主」回收——只删
// scratch 根下名为 drillScratchPrefix* 且属主为当前 euid 的目录;根缺席
// = 空答案(装配从未创建过 scratch,自然没有遗留),读取失败原样上抛
// (fail-closed,清点不了就报告,绝不冒充清点过)。返回清理数(启动
// 事实,调用方写后必观察留痕)。
func SweepDrillScratch(root string) (int, error) {
	if root == "" {
		return 0, errs.E(errs.CodeSchemaInvalid, "protection: drill scratch sweep requires the wired scratch root")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), drillScratchPrefix) || !e.IsDir() {
			continue // 前缀 + 类型双命中才进清点面(抽取树按构造恒为目录)
		}
		p := filepath.Join(root, e.Name())
		if !drillScratchOwnedByCurrentEUID(p) {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// drillScratchOwnedByCurrentEUID 报告 path 是否属主为当前有效 uid(Lstat,
// 不追链接;POSIX 属主事实缺席按「非本进程属主」处置——防线向不删一侧
// 收,配置错的共享根里别人的同名目录不归本清点)。
func drillScratchOwnedByCurrentEUID(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return sys.Uid == uint32(os.Geteuid())
}

// boundedText bounds a failure reason for the result face (失败投影有界).
func boundedText(s string) string {
	const budget = 256
	if len(s) > budget {
		return s[:budget] + "…"
	}
	return s
}
