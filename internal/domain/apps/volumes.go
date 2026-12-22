package apps

// volumes.go — volume 映射(naslo-6xx.2,§7"用户选择空间/Shared Folder
// 作为数据映射"):一条映射 = 容器内挂载点(target)+ 被引用的产品行
// (Storage Space 或 Active Shared Folder)。映射表是产品层声明;NAS 不
// 解析 compose 文件(§7 最小面,providers/container 裁决),与 compose
// 内容的一致性由用户/装配保证,不由本层自动核验。
//
// 引用纪律与 sharing 的空间存在性校验同款:裸列引用、无跨表外键、存在
// 性用只读 SQL 校验(存在性事实,不 import 他域类型);映射到墓碑共享
// 是悬空引用(typed NOT_FOUND);Space 可整空间映射(ref_path 空)。
// 映射只服务于 Active 应用(安装期配置;卸载后行保留,重装重挂引用)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 引用类别词汇(app_volumes.ref_kind)。
const (
	RefSpace  = "Space"
	RefFolder = "Folder"
)

// MaxVolumesPerApp 是一次安装可声明的映射批预算(安装参数面;装后 CRUD
// 是逐条 admin 动作,不走本预算)。同 spec 重复 target 在准入即拒(确定性
// 形状冲突,不等 UNIQUE 撞)。
const MaxVolumesPerApp = 16

// Volume 是一条 app_volumes 行。
type Volume struct {
	UID string
	// AppUID 是所属应用的裸列引用。
	AppUID string
	// Target 是容器内挂载点(绝对路径)。
	Target string
	// RefKind ∈ Space|Folder;RefUID 是被引用产品行的 UID。
	RefKind string
	RefUID  string
	// RefPath 是空间内规范化相对路径(Space;空=整空间);Folder 时恒空
	// (共享行本身就是路径)。
	RefPath   string
	CreatedAt time.Time
}

// VolumeSpec 是添加映射的输入。
type VolumeSpec struct {
	Target  string
	RefKind string
	RefUID  string
	RefPath string
}

func (v VolumeSpec) validate() (VolumeSpec, error) {
	switch {
	case v.Target == "":
		return v, errs.E(errs.CodeSchemaInvalid, "volume target is required", "field", "target")
	case strings.ContainsRune(v.Target, 0):
		return v, errs.E(errs.CodeSchemaInvalid, "volume target must not contain NUL", "field", "target")
	case !strings.HasPrefix(v.Target, "/"):
		return v, errs.E(errs.CodeSchemaInvalid, "volume target must be an absolute container path", "field", "target", "target", v.Target)
	case len(v.Target) > MaxPathBytes:
		return v, errs.E(errs.CodeSchemaInvalid, "volume target exceeds the 4096-byte budget", "field", "target")
	}
	if v.RefUID = strings.TrimSpace(v.RefUID); v.RefUID == "" {
		return v, errs.E(errs.CodeSchemaInvalid, "volume reference uid is required", "field", "refUid")
	}
	switch v.RefKind {
	case RefSpace:
		// ref_path 空 = 整空间映射;非空时按共享域同款规则规范化。
		if v.RefPath != "" {
			rp, err := normalizeSpacePath(v.RefPath)
			if err != nil {
				return v, err
			}
			v.RefPath = rp
		}
	case RefFolder:
		if v.RefPath != "" {
			return v, errs.E(errs.CodeSchemaInvalid,
				"a folder mapping takes no ref path (the shared folder row is the path)", "field", "refPath")
		}
	default:
		return v, errs.E(errs.CodeSchemaInvalid, "unknown volume reference kind: "+v.RefKind, "field", "refKind")
	}
	return v, nil
}

// normalizeSpacePath canonicalizes a space-relative mapping path: collapse
// slashes and ".", reject ".." and an empty result, bound the shape. 与
// sharing.NormalizePath 同款词汇(拒绝逃逸;保留前缀是共享目录的规则,
// 空间内应用数据路径不受其约束——应用数据可以落在服务命名空间之外,
// 由 Space 的视图根规则统一管理)。
func normalizeSpacePath(p string) (string, error) {
	segments := strings.Split(strings.Trim(p, "/"), "/")
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		switch seg {
		case "", ".":
			continue
		case "..":
			return "", errs.E(errs.CodeSchemaInvalid, `ref path must not contain ".." segments`, "field", "refPath")
		default:
			if strings.ContainsRune(seg, '\x00') {
				return "", errs.E(errs.CodeSchemaInvalid, "ref path segment must not contain NUL", "field", "refPath")
			}
			if len(seg) > 255 {
				return "", errs.E(errs.CodeSchemaInvalid, "ref path segment exceeds 255 bytes", "field", "refPath")
			}
			out = append(out, seg)
		}
	}
	if len(out) == 0 {
		return "", errs.E(errs.CodeSchemaInvalid, "ref path must name at least one segment", "field", "refPath")
	}
	return strings.Join(out, "/"), nil
}

// AddVolume records one volume mapping for an Active app. 单写事务内完成
// 准入(应用状态 + 引用存在性)与插入;同应用同 target 撞 UNIQUE 是
// typed ALREADY_EXISTS(确定性冲突,不重试)。部署级引用权威缝
// (VolumeRefCheck,naslo-afde3)在场时,引用存在性在事务外经缝校验
// (两进程拓扑下引用行在 Core 库,本库同名校恒空行),域内同库校验
// 跳过;缝 typed 拒绝时零写入。
func (s *Service) AddVolume(ctx context.Context, appUID string, spec VolumeSpec) (Volume, error) {
	spec, err := spec.validate()
	if err != nil {
		return Volume{}, err
	}
	if err := s.checkVolumeRef(ctx, spec); err != nil {
		return Volume{}, err
	}
	var v Volume
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		a, err := getApp(ctx, tx, appUID)
		if err != nil {
			return err
		}
		if a.Status != StatusActive {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("app %s is %s; volume mappings are install-time configuration", appUID, a.Status),
				"uid", appUID, "status", a.Status)
		}
		if s.volumeRefs == nil {
			if err := validateVolumeRefTx(ctx, tx, spec); err != nil {
				return err
			}
		}
		v, err = insertVolumeTx(ctx, tx, appUID, spec, time.Now())
		return err
	})
	if err != nil {
		return Volume{}, err
	}
	return v, nil
}

// checkVolumeRef 经部署级权威缝校验一条映射引用(缝缺席 = 同库拓扑,
// 存在性由事务内 validateVolumeRefTx 负责,此处零动作)。缝在写事务外
// 调用(§9:跨进程通道的网络往返不进写事务)。
func (s *Service) checkVolumeRef(ctx context.Context, spec VolumeSpec) error {
	if s.volumeRefs == nil {
		return nil
	}
	if err := s.volumeRefs(ctx, spec); err != nil {
		return fmt.Errorf("apps: volume mapping reference %s %s: %w", spec.RefKind, spec.RefUID, err)
	}
	return nil
}

// insertVolumeTx is the single insert-with-observation of one mapping row
// (AddVolume 与安装事务共用的落行腿;调用方负责准入:应用状态与引用存在性
// 在同一事务内先行校验)。同应用同 target 撞 UNIQUE 是 typed
// ALREADY_EXISTS;写后 RowsAffected 两段式 + 事务内读回比对。
func insertVolumeTx(ctx context.Context, tx *sql.Tx, appUID string, spec VolumeSpec, now time.Time) (Volume, error) {
	v := Volume{
		UID:       ids.NewUID("appvol-"),
		AppUID:    appUID,
		Target:    spec.Target,
		RefKind:   spec.RefKind,
		RefUID:    spec.RefUID,
		RefPath:   spec.RefPath,
		CreatedAt: now,
	}
	n, err := opdb.New(tx).InsertAppVolume(ctx, opdb.InsertAppVolumeParams{
		ID: v.UID, AppID: v.AppUID, Target: v.Target, RefKind: v.RefKind,
		RefUid: v.RefUID, RefPath: v.RefPath, CreatedAt: jsonx.FormatTime(v.CreatedAt),
	})
	if err != nil {
		return Volume{}, sqlite.MapUnique(err,
			fmt.Sprintf("volume target %q is already mapped for app %s", spec.Target, appUID))
	}
	if n != 1 {
		return Volume{}, errsInternal(fmt.Sprintf("apps: insert volume affected %d rows, want 1", n))
	}
	stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetAppVolumeByID(ctx, v.UID)
	if err != nil {
		return Volume{}, errsInternal(fmt.Sprintf("apps: insert volume %s: read-back failed: %v", v.UID, err))
	}
	observed, err := volumeFromDBRow(stored)
	if err != nil {
		return Volume{}, err
	}
	if observed.UID != v.UID || observed.AppUID != v.AppUID || observed.Target != v.Target ||
		observed.RefKind != v.RefKind || observed.RefUID != v.RefUID || observed.RefPath != v.RefPath ||
		jsonx.FormatTime(observed.CreatedAt) != jsonx.FormatTime(v.CreatedAt) {
		return Volume{}, errsInternal(fmt.Sprintf("apps: insert volume %s: read-back differs from accepted values", v.UID))
	}
	return observed, nil
}

// validateVolumeRefTx 校验被引用产品行的存在性(存在性事实,只读 SQL,
// 不 import 他域类型):Space 看 storage_spaces 行;Folder 还要求
// status='Active'——映射到墓碑共享是悬空引用。
func validateVolumeRefTx(ctx context.Context, q sqlite.Querier, spec VolumeSpec) error {
	queries := opdb.New(sqlite.ReadOnly{Querier: q})
	switch spec.RefKind {
	case RefSpace:
		n, err := queries.CountStorageSpaceByID(ctx, spec.RefUID)
		if err != nil {
			return fmt.Errorf("apps: load storage space %s: %w", spec.RefUID, err)
		}
		if n == 0 {
			return errs.E(errs.CodeNotFound, "referenced storage space does not exist", "refUid", spec.RefUID)
		}
	case RefFolder:
		status, err := queries.GetSharedFolderStatus(ctx, spec.RefUID)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "referenced shared folder does not exist", "refUid", spec.RefUID)
		}
		if err != nil {
			return fmt.Errorf("apps: load shared folder %s: %w", spec.RefUID, err)
		}
		if status != "Active" {
			return errs.E(errs.CodeNotFound,
				fmt.Sprintf("referenced shared folder is %s (tombstone): not a mappable target", status),
				"refUid", spec.RefUID, "status", status)
		}
	}
	return nil
}

// RemoveVolume removes one mapping row. 零行是 typed NOT_FOUND(删除不是
// 可重复授予);RowsAffected 两段式全程。
func (s *Service) RemoveVolume(ctx context.Context, appUID, volumeUID string) error {
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteAppVolume(ctx, opdb.DeleteAppVolumeParams{
			ID: volumeUID, AppID: appUID,
		})
		if err != nil {
			return fmt.Errorf("apps: remove volume: %w", err)
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("apps: remove volume affected %d rows, want 1", n))
			}
			return errs.E(errs.CodeNotFound,
				"no such volume mapping on this app", "uid", volumeUID, "appUid", appUID)
		}
		_, err = opdb.New(sqlite.ReadOnly{Querier: tx}).GetAppVolumeByID(ctx, volumeUID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return errsInternal(fmt.Sprintf("apps: remove volume %s: absence read-back failed: %v", volumeUID, err))
		}
		return errsInternal(fmt.Sprintf("apps: remove volume %s: row remains after delete", volumeUID))
	})
}

// ListVolumes returns one app's mappings in deterministic order; a missing
// app is typed NOT_FOUND (an empty list is an honest fact only for a real
// app).
func (s *Service) ListVolumes(ctx context.Context, appUID string) ([]Volume, error) {
	var out []Volume
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		if _, err := getApp(ctx, q, appUID); err != nil {
			return err
		}
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListAppVolumes(ctx, appUID)
		if err != nil {
			return fmt.Errorf("apps: list volumes: %w", err)
		}
		for _, row := range rows {
			v, err := volumeFromDBRow(row)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

func volumeFromDBRow(row opdb.AppVolume) (Volume, error) {
	v := Volume{UID: row.ID, AppUID: row.AppID, Target: row.Target,
		RefKind: row.RefKind, RefUID: row.RefUid, RefPath: row.RefPath}
	var err error
	v.CreatedAt, err = jsonx.ParseTime(row.CreatedAt)
	if err != nil {
		return Volume{}, errsInternal(fmt.Sprintf("apps: volume %s has corrupt created_at %q", v.UID, row.CreatedAt))
	}
	return v, nil
}

// --- 运行时挂载观察(naslo-0g55d:观察收据携带真实挂载,与映射表对照)---

// VolumeMountCheck is one mapping row's confirmation verdict: Mounted=true
// when the engine read-back proves a mount AT THE DECLARED CONTAINER TARGET
// (container-local comparison — no host-path claim; the observed host source
// rides ObservedSource verbatim for the caller's deeper checking).
type VolumeMountCheck struct {
	VolumeUID string
	Target    string
	// Mounted 是对照结论:引擎读回证明该 target 在场 = true;缺席 =
	// false(诚实事实:此刻未挂载,不是错误)。
	Mounted bool
	// ObservedSource 是证明 Mounted 的那条挂载的引擎读回宿主源(bind 源
	// 或卷挂载点,引擎原词;未挂载时为空)。
	ObservedSource string
}

// VolumeMountReport is the dual-source honest receipt: the mapping table's
// declarations (Mappings) face the engine's real-mount read-back (Mounts),
// with the target-level cross-check (Check/UnmappedTargets) computed over
// both. The receipt never claims host-path equality — the engine words
// carry the host sources; the product claim (which Space/Folder) stays in
// the mapping rows.
type VolumeMountReport struct {
	// Mappings 是映射表的当前行(ListVolumes 同源;Active 应用)。
	Mappings []Volume
	// Mounts 是引擎 inspect 读回的真实挂载(逐容器;引擎原词;空 = 可证
	// 的「无挂载」)。
	Mounts []MountObservation
	// Check 与 Mappings 一一对应(同序):每条映射的对照结论。
	Check []VolumeMountCheck
	// UnmappedTargets 是读回挂载里映射表未声明的容器 target(compose 自
	// 带声明如实呈报;升序,确定呈现)。
	UnmappedTargets []string
}

// ObserveVolumeMounts reads the app's real mounts back from the engine and
// cross-checks them against the mapping table. 门序与 ObserveRuntime 同款
// (loadLifecycleApp:缺席 NOT_FOUND / 已卸载 DEPENDENCY_BLOCKED / Official
// NOT_IMPLEMENTED / 未接管导入 NOT_IMPLEMENTED;Runtime 未接线
// DEPENDENCY_BLOCKED);观察腿不可证时 typed 降级逐字透传——不折算成
// 「无挂载」。读动词不取 per-uid 动词锁(不写记录、不产外部证明,
// AppLogs 同款裁决)。
func (s *Service) ObserveVolumeMounts(ctx context.Context, uid string) (VolumeMountReport, error) {
	if _, err := s.loadLifecycleApp(ctx, uid); err != nil {
		return VolumeMountReport{}, err
	}
	if s.runtime == nil {
		return VolumeMountReport{}, errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; the real-mount observation cannot be served for this app",
			"uid", uid, "verb", "mounts")
	}
	r := s.runtime.Mounts(ctx, uid)
	if !r.Known && r.Err == nil {
		// Port contract defense (drive/AppLogs 同款): a Known=false receipt
		// without its typed degradation is a misbehaving adapter — never an
		// all-clear.
		return VolumeMountReport{}, errsInternal(fmt.Sprintf("apps: runtime returned an unprovable receipt with no error (app %s, verb mounts)", uid))
	}
	if r.Err != nil {
		return VolumeMountReport{}, r.Err
	}
	mappings, err := s.ListVolumes(ctx, uid)
	if err != nil {
		return VolumeMountReport{}, err
	}
	report := VolumeMountReport{Mappings: mappings, Mounts: r.Mounts}
	// target → 宿主源(读回事实;同 target 重复挂载是引擎方形状异常,首
	// 条进对照、其余如实进 Mounts 呈报,不折算)。
	observed := map[string]string{}
	var unmapped []string
	for _, mo := range r.Mounts {
		for _, m := range mo.Mounts {
			if _, seen := observed[m.Destination]; !seen {
				observed[m.Destination] = m.Source
			}
		}
	}
	for _, v := range mappings {
		check := VolumeMountCheck{VolumeUID: v.UID, Target: v.Target}
		if src, ok := observed[v.Target]; ok {
			check.Mounted = true
			check.ObservedSource = src
		}
		report.Check = append(report.Check, check)
	}
	for dest := range observed {
		declared := false
		for _, v := range mappings {
			if v.Target == dest {
				declared = true
				break
			}
		}
		if !declared {
			unmapped = append(unmapped, dest)
		}
	}
	sort.Strings(unmapped)
	report.UnmappedTargets = unmapped
	return report, nil
}
