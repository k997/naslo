package protection

// versions.go — 统一文件历史读面(naslo-dpt.2,architecture.md §6.3
// 「统一文件历史入口可以展示快照或备份中的版本,注明来源和可访问性。
// 没有历史提供者时不显示虚构历史。恢复既支持原位置,也支持其他已授权
// 位置」)。
//
// 分层与诚实裁决:
//
//   - 聚合在本域:快照(空间原生历史,SnapshotEngine)与备份(恢复点账本
//     + 引擎锚定读回)两个来源按对象聚合成一张版本表;每条版本携带来源
//     词(snapshot/backup)、时间、节点类型与字节数、可访问性。域不
//     import storage(archtest 规则 (a)):备份腿按绝对路径与任务捕获根
//     自行匹配;快照腿按 spaceUID+空间内相对路径寻址(SnapshotEngine
//     的既定端口形状),空间解析由装配承担(对象绝对路径 → 空间),解析
//     不到时快照腿如实缺席(OBJECT_OUTSIDE_SPACES),绝不伪造快照条目。
//   - 来源缺席是产品事实:引擎未接线(ReasonSnapshotNoEngine,快照来源
//     当前缺席的现状,dpt.1 同一词)、对象不在任何空间、无任务覆盖对象
//     路径——都按 typed 词逐字上屏;不伪造任何来源的版本条目。两条来源
//     全部缺席时版本表为空,产品入口由入口面(VersionSources)诚实隐藏。
//   - 版本条目只来自读回:快照条目 = 引擎 SnapshotEntries 观察到该路径
//     在快照内;备份条目 = 锚定读回(AnchoredItems,digest 对账本锚)里
//     有该路径。任何「账本说有但读回证不了」的点不产条目——记入
//     Notes(轴词/漂移词逐字),绝不静默跳过、绝不虚构。
//   - 可访问性按真实能力:备份条目的可恢复性与资格门(restoreEligible)
//     同源——ACTIVE+PRESENT+HEALTHY 才可恢复;不可恢复的点(已清理/
//     缺席/受损)不产条目,以 Notes 披露轴词。快照条目在能力探测支持时
//     即可恢复(复制/覆盖恢复动词是已交付的域面)。词汇(snapshot/
//     backup、RESTORABLE)是稳定 wire 词,未来引擎(0t4.3 ZFS)落地后
//     自然出现快照条目,本面不写死引擎、不预留未兑现的可访问性词。
//   - 预算诚实:快照数/恢复点数各有 examined 上限,超出截断并以
//     Truncated=true 披露(绝不静默截断)。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"naslo/internal/errs"
)

// Source vocabulary (the wire words; versions carry their source verbatim).
const (
	VersionSourceSnapshot = "snapshot"
	VersionSourceBackup   = "backup"
)

// Accessibility vocabulary: a listed version's real capability. 每个列出
// 的版本条目按构造即可恢复(备份条目过 restoreEligible 资格门,快照条目
// 在能力探测之后)——「可枚举但不可恢复」的引擎落地那天再引入第二个词
// (存了不解释的词是 S2 通道:词汇随真实引擎能力走,不预留)。
const VersionAccessRestorable = "RESTORABLE"

// Source-status reason words (verbatim on the wire). The snapshot words
// reuse dpt.1's disabled-state vocabulary; the probe word keeps
// 「不可观察 ≠ 不支持」 visible at the product face.
const (
	// ReasonVersionSnapshotProbeFailed: the capability probe itself failed
	// (backend unreachable) — an availability fact, never folded into
	// "unsupported".
	ReasonVersionSnapshotProbeFailed = "SNAPSHOT_PROBE_FAILED"
	// ReasonVersionNoSnapshotSpace: a snapshot engine IS wired, but the
	// object path resolved to no storage space (the assembly's resolution).
	ReasonVersionNoSnapshotSpace = "OBJECT_OUTSIDE_SPACES"
	// ReasonVersionNoBackupTasks: no backup task exists at all (entry gate).
	ReasonVersionNoBackupTasks = "NO_BACKUP_TASKS"
	// ReasonVersionNoBackupHistory: tasks exist but the ledger holds no
	// accepted point (entry gate).
	ReasonVersionNoBackupHistory = "NO_BACKUP_HISTORY"
	// ReasonVersionNoBackupCoverage: no task's capture root covers the
	// object path (per-object leg).
	ReasonVersionNoBackupCoverage = "NO_BACKUP_COVERAGE"
)

// Note reason words (Versions.Notes; a disclosed non-entry, never silence).
const (
	VersionNotePointRemoved = "POINT_REMOVED"
	VersionNotePointMissing = "POINT_MISSING"
	VersionNotePointDamaged = "POINT_DAMAGED"
	VersionNoteAnchorDrift  = "ANCHOR_DRIFT"
)

// Examination budgets: the biggest honest answer, never silent truncation.
const (
	// MaxVersionSnapshots bounds the snapshot legs' engine reads per object.
	MaxVersionSnapshots = 64
	// MaxVersionPoints bounds the anchored read-backs per object (one
	// engine spawn per examined point).
	MaxVersionPoints = 64
)

// VersionSourceStatus is one source's availability verdict: the entry-gate
// face (§6.3 没有历史提供者时不显示虚构历史) and the per-object face's
// honesty header. Available=false carries the reason word verbatim.
type VersionSourceStatus struct {
	Source    string
	Available bool
	Reason    string
}

// ObjectVersion is one aggregated version entry: the object observed inside
// one source artifact. Source carries the wire word; Name is the artifact's
// address (snapshot name / recovery point uid); Time is the artifact's own
// capture time (unreported → empty, never fabricated); ItemType/Size come
// from the read-back that proved membership.
type ObjectVersion struct {
	Source        string
	Name          string
	Time          string
	ItemType      string
	Size          int64
	Accessibility string
	// backup-only facts (the restore verbs address the artifact through
	// them); snapshot entries leave them empty.
	TaskUID    string
	TaskName   string
	SnapshotID string
}

// VersionNote is a disclosed non-entry: a source artifact that could not
// prove (or lost) the object's membership, with the typed reason word.
type VersionNote struct {
	Ref    string
	Reason string
}

// ObjectVersions is one object's aggregated history answer.
type ObjectVersions struct {
	Path      string
	SpaceUID  string
	Sources   []VersionSourceStatus
	Versions  []ObjectVersion
	Notes     []VersionNote
	Truncated bool
}

// VersionSources answers the product-level entry gate: which history
// sources exist in this assembly at all. spaceUIDs are the assembly's
// managed spaces (the snapshot leg probes them; the domain cannot see
// storage). One read, no fabricated availability.
func (s *Service) VersionSources(ctx context.Context, spaceUIDs []string) ([]VersionSourceStatus, error) {
	out := []VersionSourceStatus{s.snapshotSourceStatus(ctx, spaceUIDs)}
	backup, err := s.backupSourceStatus(ctx, "")
	if err != nil {
		return nil, err
	}
	out = append(out, backup)
	return out, nil
}

// ObjectVersions aggregates one object's versions across both sources.
// objectPath is the object's absolute host path (the backup leg matches it
// against tasks' capture roots); spaceUID/relInSpace are the assembly's
// resolution of the same object into a snapshot space ("" = no space — the
// snapshot leg answers honestly absent).
func (s *Service) ObjectVersions(ctx context.Context, objectPath, spaceUID, relInSpace string) (ObjectVersions, error) {
	if err := validateObjectPath(objectPath); err != nil {
		return ObjectVersions{}, err
	}
	if spaceUID == "" && relInSpace != "" {
		return ObjectVersions{}, errs.E(errs.CodeSchemaInvalid,
			"version history requires a space uid whenever a space-relative path is given")
	}
	if err := snapshotRelPath(relInSpace); err != nil {
		return ObjectVersions{}, err
	}
	out := ObjectVersions{Path: objectPath, SpaceUID: spaceUID}

	snapStatus, snapshotEntries, snapTruncated, err := s.snapshotObjectLeg(ctx, spaceUID, relInSpace)
	if err != nil {
		return ObjectVersions{}, err
	}
	backupStatus, backupEntries, notes, backupTruncated, err := s.backupObjectLeg(ctx, objectPath)
	if err != nil {
		return ObjectVersions{}, err
	}
	out.Sources = []VersionSourceStatus{snapStatus, backupStatus}
	out.Versions = append(out.Versions, snapshotEntries...)
	out.Versions = append(out.Versions, backupEntries...)
	out.Notes = notes
	out.Truncated = snapTruncated || backupTruncated
	sortVersions(out.Versions)
	return out, nil
}

// snapshotSourceStatus is the snapshot leg's verdict: no engine → the
// honest disabled word; engine wired with no space → OBJECT_OUTSIDE_SPACES;
// engine wired → the probe decides (supported = available; unsupported =
// the engine's reason verbatim; probe MECHANISM failure = the unobservable
// word — 不可观察 ≠ 不支持, never folded into "unsupported").
func (s *Service) snapshotSourceStatus(ctx context.Context, spaceUIDs []string) VersionSourceStatus {
	engine := s.snapshotEngineOf()
	if engine == nil {
		return VersionSourceStatus{Source: VersionSourceSnapshot, Reason: ReasonSnapshotNoEngine}
	}
	unsupported := ""
	for _, spaceUID := range spaceUIDs {
		support, err := engine.ProbeSnapshotSupport(ctx, spaceUID)
		if err != nil {
			return VersionSourceStatus{Source: VersionSourceSnapshot, Reason: ReasonVersionSnapshotProbeFailed}
		}
		if support.Supported {
			return VersionSourceStatus{Source: VersionSourceSnapshot, Available: true}
		}
		if unsupported == "" {
			unsupported = support.Reason
		}
	}
	if unsupported == "" {
		if len(spaceUIDs) == 0 {
			unsupported = ReasonVersionNoSnapshotSpace
		} else {
			unsupported = ReasonSnapshotBackendUnsupported
		}
	}
	return VersionSourceStatus{Source: VersionSourceSnapshot, Reason: unsupported}
}

// backupSourceStatus is the backup leg's verdict. path=="" asks the entry
// gate (any point anywhere); a non-empty path asks the per-object leg (any
// covering task with a point).
func (s *Service) backupSourceStatus(ctx context.Context, path string) (VersionSourceStatus, error) {
	tasks, err := ListTasks(ctx, s.db)
	if err != nil {
		return VersionSourceStatus{}, err
	}
	if len(tasks) == 0 {
		return VersionSourceStatus{Source: VersionSourceBackup, Reason: ReasonVersionNoBackupTasks}, nil
	}
	anyPoint := false
	for _, task := range tasks {
		if path != "" && !pathUnderSource(task.Source, path) {
			continue
		}
		points, err := PointsByTask(ctx, s.db, task.UID)
		if err != nil {
			return VersionSourceStatus{}, err
		}
		if len(points) > 0 {
			anyPoint = true
			break
		}
	}
	if !anyPoint {
		reason := ReasonVersionNoBackupHistory
		if path != "" {
			reason = ReasonVersionNoBackupCoverage
		}
		return VersionSourceStatus{Source: VersionSourceBackup, Reason: reason}, nil
	}
	return VersionSourceStatus{Source: VersionSourceBackup, Available: true}, nil
}

// snapshotObjectLeg answers the snapshot leg: status + the version entries
// the engine's own reads prove. Reads happen only behind a passed probe
// (probe-then-act, dpt.1 discipline); membership comes from
// SnapshotEntries, and a typed NOT_FOUND means the path (or the snapshot)
// is not in that artifact — an honest absence, not an error. Snapshots
// sort newest first; unreported backend times sort last (事实缺席不冒充新).
func (s *Service) snapshotObjectLeg(ctx context.Context, spaceUID, relInSpace string) (VersionSourceStatus, []ObjectVersion, bool, error) {
	status := s.snapshotSourceStatus(ctx, one(spaceUID))
	if !status.Available {
		return status, nil, false, nil
	}
	engine := s.snapshotEngineOf()
	entries, err := engine.ListSnapshots(ctx, spaceUID)
	if err != nil {
		return VersionSourceStatus{}, nil, false, err
	}
	sorted := append([]SnapshotEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].Name > sorted[j].Name
		}
		if sorted[i].CreatedAt.IsZero() {
			return false
		}
		if sorted[j].CreatedAt.IsZero() {
			return true
		}
		return sorted[i].CreatedAt.After(sorted[j].CreatedAt)
	})
	var out []ObjectVersion
	truncated := false
	for i, snap := range sorted {
		if i >= MaxVersionSnapshots {
			truncated = true // examined budget spent; disclosed, never silent
			break
		}
		nodes, err := engine.SnapshotEntries(ctx, spaceUID, snap.Name, relInSpace)
		if err != nil {
			if errs.Is(err, errs.CodeNotFound) {
				continue // path (or snapshot) absent from this artifact
			}
			return VersionSourceStatus{}, nil, false, err
		}
		itemType, size := snapshotNodeShape(relInSpace, nodes)
		out = append(out, ObjectVersion{
			Source:        VersionSourceSnapshot,
			Name:          snap.Name,
			Time:          formatSnapshotTime(snap.CreatedAt),
			ItemType:      itemType,
			Size:          size,
			Accessibility: VersionAccessRestorable,
		})
	}
	return status, out, truncated, nil
}

// backupObjectLeg answers the backup leg: the tasks whose capture root
// covers the object, their points newest first, membership proven by the
// anchored read-back. Points failing the restore-eligibility axes and
// points whose anchor drifted are disclosed as Notes, never entries;
// examined points are budgeted and the budget's exhaustion is disclosed.
// 官方应用源任务(naslo-bshq)的 source 词不是绝对路径,永不匹配
// pathUnderSource——应用组成恢复点不进逐对象文件版本表(它们的查证面是
// 应用组成披露与恢复预览;诚实缺席,不是覆盖缺口)。
func (s *Service) backupObjectLeg(ctx context.Context, objectPath string) (VersionSourceStatus, []ObjectVersion, []VersionNote, bool, error) {
	status, err := s.backupSourceStatus(ctx, objectPath)
	if err != nil {
		return VersionSourceStatus{}, nil, nil, false, err
	}
	if !status.Available {
		return status, nil, nil, false, nil
	}
	tasks, err := ListTasks(ctx, s.db)
	if err != nil {
		return VersionSourceStatus{}, nil, nil, false, err
	}
	var out []ObjectVersion
	var notes []VersionNote
	examined := 0
	for _, task := range tasks {
		if !pathUnderSource(task.Source, objectPath) {
			continue
		}
		rel := objectRelUnder(task.Source, objectPath)
		points, err := PointsByTask(ctx, s.db, task.UID)
		if err != nil {
			return VersionSourceStatus{}, nil, nil, false, err
		}
		for i := len(points) - 1; i >= 0; i-- { // newest capture first
			if examined >= MaxVersionPoints {
				return status, out, notes, true, nil
			}
			point := points[i]
			if err := restoreEligible(point); err != nil {
				notes = append(notes, VersionNote{Ref: point.UID, Reason: pointAxisWord(point)})
				continue
			}
			manifest, err := s.engine.AnchoredItems(ctx, point.Tag, point.SnapshotID, point.ManifestDigest)
			examined++ // one engine spawn spent on this point, whatever it answered
			if err != nil {
				if errors.Is(err, ErrReadbackRefuted) {
					// The read-back COMPLETED and refuted the anchor: the
					// point is on the books but unprovable right now — a
					// disclosed non-entry (verify owns the repair).
					notes = append(notes, VersionNote{Ref: point.UID, Reason: VersionNoteAnchorDrift})
					continue
				}
				return VersionSourceStatus{}, nil, nil, false,
					fmt.Errorf("protection: version read-back of point %s: %w", point.UID, err)
			}
			item, found := manifestItemFor(manifest, rel)
			if !found {
				continue // the object provably did not exist at this capture
			}
			out = append(out, ObjectVersion{
				Source:        VersionSourceBackup,
				Name:          point.UID,
				Time:          point.CapturedAt,
				ItemType:      item.Type,
				Size:          item.Size,
				Accessibility: VersionAccessRestorable,
				TaskUID:       task.UID,
				TaskName:      task.Name,
				SnapshotID:    point.SnapshotID,
			})
		}
	}
	return status, out, notes, false, nil
}

// --- small derivation helpers -------------------------------------------

// pathUnderSource reports whether abs (an absolute path) is the capture
// root itself or lives under it.
func pathUnderSource(source, abs string) bool {
	if source == "" || !filepath.IsAbs(abs) {
		return false
	}
	cleanSrc := filepath.Clean(source)
	cleanAbs := filepath.Clean(abs)
	return cleanAbs == cleanSrc || strings.HasPrefix(cleanAbs, cleanSrc+string(filepath.Separator))
}

// objectRelUnder renders abs's path under the capture root as the manifest
// grammar speaks it (slash-separated, non-empty for paths strictly below
// the root).
func objectRelUnder(source, abs string) string {
	cleanSrc := filepath.Clean(source)
	cleanAbs := filepath.Clean(abs)
	rel := strings.TrimPrefix(cleanAbs, cleanSrc+string(filepath.Separator))
	return filepath.ToSlash(rel)
}

// validateObjectPath pins the object-address grammar for the aggregate
// face (absolute host path, same lexical rules as a backup source).
func validateObjectPath(path string) error {
	switch {
	case path == "":
		return errs.E(errs.CodeSchemaInvalid, "version history requires an object path")
	case !filepath.IsAbs(path):
		return errs.E(errs.CodeSchemaInvalid, "version history object path must be absolute", "path", path)
	case strings.HasPrefix(path, "-"):
		return errs.E(errs.CodeSchemaInvalid, "version history object path must not start with '-' (flag-shaped)", "path", path)
	case strings.ContainsRune(path, 0):
		return errs.E(errs.CodeSchemaInvalid, "version history object path must not contain NUL")
	case len(path) > maxPathBudget:
		return errs.E(errs.CodeSchemaInvalid, "version history object path exceeds the 4096-byte budget")
	case filepath.Clean(path) == "/":
		return errs.E(errs.CodeSchemaInvalid, "version history object must not be the filesystem root", "path", path)
	}
	return nil
}

// snapshotNodeShape classifies a SnapshotEntries read-back: the port
// contract returns a FILE path as its single node (RelativePath == rel) and
// a DIRECTORY path as its children listing — so one node named rel that is
// a file is the file fact; anything else is the directory fact.
func snapshotNodeShape(rel string, nodes []ManifestItem) (string, int64) {
	if len(nodes) == 1 && nodes[0].RelativePath == rel && nodes[0].Type == "file" {
		return "file", nodes[0].Size
	}
	return "dir", 0
}

// manifestItemFor looks one exact manifest path up.
func manifestItemFor(m AnchoredManifest, rel string) (ManifestItem, bool) {
	for _, it := range m.Items {
		if it.RelativePath == rel {
			return it, true
		}
	}
	return ManifestItem{}, false
}

// pointAxisWord names the eligibility axis a point failed (the note's
// typed word — the same gate restoreEligible refuses on).
func pointAxisWord(p RecoveryPoint) string {
	switch {
	case p.State != PointStateActive:
		return VersionNotePointRemoved
	case p.Accessibility != PointAccessibilityPresent:
		return VersionNotePointMissing
	default:
		return VersionNotePointDamaged
	}
}

// sortVersions orders the aggregate newest first (unknown time last),
// name as the deterministic tie-break.
func sortVersions(v []ObjectVersion) {
	sort.Slice(v, func(i, j int) bool {
		if v[i].Time != v[j].Time {
			if v[i].Time == "" {
				return false
			}
			if v[j].Time == "" {
				return true
			}
			return v[i].Time > v[j].Time
		}
		return v[i].Name > v[j].Name
	})
}

// one returns the single-element slice (nil for the empty word) — the
// probe helpers take the list form.
func one(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}
