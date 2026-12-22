package protection

// overview.go — 数据保护四分区聚合读面(naslo-dpt.3,architecture.md
// §8.1「数据保护产品入口四分区 Snapshot/Backup/Sync/Version History;
// Shared Folder 上展示保护状态」)。
//
// 聚合是读投影,不造新事实:
//
//   - snapshot 分区:dpt.1 的能力探测裁决原样(snapshotSourceStatus)。
//     引擎缺席 = 诚实禁用态(SNAPSHOT_ENGINE_NOT_WIRED 逐字——当前装配
//     没有快照 Provider 是现状产品事实);探测失败 = SNAPSHOT_PROBE_FAILED
//     (不可观察 ≠ 不支持);不支持 = 引擎词逐字。
//   - backup 分区:任务列表 + 最近活动(ListTasks/PointsByTask 既有账
//     本;最近活动 = 各任务最新接受点的 CapturedAt,'' = 从未运行,事实
//     缺席省略)。分区可用性沿用 dpt.2 的来源门词汇逐字(NO_BACKUP_TASKS
//     / NO_BACKUP_HISTORY;folder 问法下任务在而无一关联 = NO_BACKUP_
//     COVERAGE)。
//   - sync 分区:jobs 读面的寻址子集,经消费者侧小接口(SyncJobsSource)
//     进入——域不 import sync(archtest 规则 (a)),装配闭合。端口缺席 =
//     SYNC_SURFACE_NOT_WIRED(与快照引擎缺席词同形的诚实装配事实);
//     无任务 = NO_SYNC_JOBS;folder 问法下任务在而无一覆盖 = NO_SYNC_
//     COVERAGE。三个是本面新铸的全部词汇。
//   - version history 分区:dpt.2 的来源门原样(逐来源 available +
//     缺席 reason 逐字;分区可用 = 任一来源可用)。
//
// folder 问法(Shared Folder 详情的保护状态块):关联语义一个事实一个
// 归属——internal/domain/sharing/delete_guard.go 的既有判定(共享目录
// 删除守卫同款):backup 任务按「绑定挂载根锚下的段边界重叠」关联
// (备份树包含 folder,或 folder 包含备份根);sync 任务按「端点落在
// folder 所属空间且 scope 为空(空间根=覆盖一切)或 scope 与 folder 路径
// 段边界重叠」关联。锚由装配解析(域不看 storage,archtest (a);锚缺席
// 的地址在装配 typed 拒绝,不进本面猜)。
//
// 缺席矩阵(每个分区缺席都带 typed 词逐字,绝不伪造「一切正常」):
//
//	分区        全域缺席词                          folder 问法追加
//	snapshot    SNAPSHOT_ENGINE_NOT_WIRED /         (folder 所属空间探测,词同)
//	            BACKEND_NO_SNAPSHOT_SUPPORT /
//	            SNAPSHOT_PROBE_FAILED
//	backup      NO_BACKUP_TASKS / NO_BACKUP_HISTORY NO_BACKUP_COVERAGE
//	sync        SYNC_SURFACE_NOT_WIRED /            NO_SYNC_COVERAGE
//	            NO_SYNC_JOBS
//	version     逐来源词(dpt.2 sources 门原样)      (folder 路径的 backup 腿,
//	history                                          词同 dpt.2)

import (
	"context"
	"path/filepath"
	"strings"

	"naslo/internal/errs"
)

// 分区词(wire 词汇;§8.1 四分区的稳定名)。
const (
	PartitionSnapshot       = "snapshot"
	PartitionBackup         = "backup"
	PartitionSync           = "sync"
	PartitionVersionHistory = "versionHistory"
)

// scope 词(聚合应答回显的问法;客户端所见即所问)。
const (
	OverviewScopeGlobal = "global"
	OverviewScopeFolder = "folder"
)

// folder 路径语法预算(sharing/paths.go 同档:段 1—255 字节、至多 256
// 段、canonical 全文至多 4096 字节——maxPathBudget 是 task.go 的既有档)。
const (
	maxPathSegmentBytes = 255
	maxPathSegments     = 256
)

// sync 分区缺席词(本面新铸的全部词汇;与既有缺席词同形:装配缺席词、
// 数据缺席词、folder 覆盖缺席词各一)。
const (
	// ReasonOverviewSyncNotWired:本装配没有接入 sync 读面端口(装配事
	// 实,与 SNAPSHOT_ENGINE_NOT_WIRED 同形;生产装配恒接入)。
	ReasonOverviewSyncNotWired = "SYNC_SURFACE_NOT_WIRED"
	// ReasonOverviewNoSyncJobs:sync 面已接入,但不存在任何同步任务。
	ReasonOverviewNoSyncJobs = "NO_SYNC_JOBS"
	// ReasonOverviewNoSyncCoverage:任务存在,但没有端点覆盖该 folder。
	ReasonOverviewNoSyncCoverage = "NO_SYNC_COVERAGE"
)

// PartitionStatus 是一个分区的可用性裁决:缺席词逐字上屏,不伪造可用。
type PartitionStatus struct {
	Partition string
	Available bool
	// Reason 是缺席词(Available=true 时空)。version history 分区的缺席
	// 原因是逐来源的,携带在 Sources 各自的 Reason 上,本字段留空。
	Reason string
}

// BackupTaskFact 是一条备份任务的总览事实(域 BackupTask 的客户端相关
// 子集 + 最近活动)。LastActivity 是该任务最新接受点的 CapturedAt,
// 空串 = 从未运行(事实缺席省略,绝不造零值冒充)。
type BackupTaskFact struct {
	UID          string
	Name         string
	Source       string
	Enabled      bool
	LastActivity string
}

// SyncJobFact 是一条同步任务的总览事实(sync 读面的寻址子集;装配从
// sync 域投影,域间零 import——archtest (a))。Scope 为空串 = 空间根;
// ActiveRunState 空串 = 无在途 run(事实缺席省略)。
type SyncJobFact struct {
	UID              string
	Direction        string
	Mode             string
	SourceSpaceUID   string
	SourceScope      string
	DestSpaceUID     string
	DestScope        string
	ActiveRunState   string
	OpenConflicts    int
	DeleteAuthorized bool
}

// SyncJobsSource 是 sync 分区的消费者侧端口(cmd/nasd 以 sync 域的只读
// 查询面闭合;protection 不 import sync——archtest (a))。返回全部任务
// 的寻址事实(分页由装配承担并穷尽——聚合面不静默截断)。
type SyncJobsSource interface {
	ListSyncJobFacts(ctx context.Context) ([]SyncJobFact, error)
}

// FolderScope 把一个 Shared Folder 寻址进聚合面:所属空间、空间视图根
// 内的 canonical 相对路径(sharing 词汇),与该空间绑定挂载根(装配的
// 解析;域不看 storage——archtest (a))。
type FolderScope struct {
	SpaceUID string
	Path     string
	// Anchor 是所属空间的绑定挂载根(绝对路径)。空/相对 = 形状违规
	//(装配对解析不到锚的地址 typed 拒绝,不进本面)。
	Anchor string
}

// OverviewQuery 是聚合问法。SpaceUIDs 是全域问法的快照腿探测集(装配
// 从 storage 空间事实取);Folder 非 nil = folder 问法(忽略 SpaceUIDs,
// 快照腿只探测 folder 所属空间)。
type OverviewQuery struct {
	SpaceUIDs []string
	Folder    *FolderScope
}

// BackupOverview 是 backup 分区的应答:分区裁决 + 任务事实。全域问法
// Tasks 是全部任务;folder 问法 Tasks 只携带关联任务。
type BackupOverview struct {
	Status PartitionStatus
	// LastActivity 是任务集内最新接受点的 CapturedAt('' = 从未运行)。
	LastActivity string
	Tasks        []BackupTaskFact
}

// SyncOverview 是 sync 分区的应答。全域问法 Jobs 是全部任务;folder
// 问法 Jobs 只携带覆盖该 folder 的任务。
type SyncOverview struct {
	Status PartitionStatus
	Jobs   []SyncJobFact
}

// VersionsOverview 是 version history 分区的应答:dpt.2 来源门原样
// (逐来源 available + 缺席 reason 逐字)。Status.Available = 任一来源
// 可用;两来源全缺席时逐来源的词就是诚实的头版。
type VersionsOverview struct {
	Status  PartitionStatus
	Sources []VersionSourceStatus
}

// ProtectionOverview 是四分区聚合应答(§8.1 的读投影;每个分区的缺席
// 都如实,聚合面从不合成「一切正常」)。
type ProtectionOverview struct {
	Scope    string
	SpaceUID string // folder 问法回显;全域问法空
	Path     string // folder 问法回显(canonical);全域问法空
	Snapshot PartitionStatus
	Backup   BackupOverview
	Sync     SyncOverview
	Versions VersionsOverview
}

// ProtectionOverview 回答四分区聚合。syncJobs 是 sync 分区端口(nil =
// SYNC_SURFACE_NOT_WIRED,装配事实如实);q 选全域或 folder 问法。
func (s *Service) ProtectionOverview(ctx context.Context, syncJobs SyncJobsSource, q OverviewQuery) (ProtectionOverview, error) {
	if q.Folder == nil {
		return s.overviewGlobal(ctx, syncJobs, q)
	}
	return s.overviewFolder(ctx, syncJobs, *q.Folder)
}

// overviewGlobal 回答全域问法:四分区各答其门,任务/任务事实全列。
func (s *Service) overviewGlobal(ctx context.Context, syncJobs SyncJobsSource, q OverviewQuery) (ProtectionOverview, error) {
	out := ProtectionOverview{Scope: OverviewScopeGlobal}

	snapSource := s.snapshotSourceStatus(ctx, q.SpaceUIDs)
	out.Snapshot = partitionOf(PartitionSnapshot, snapSource)

	backup, err := s.overviewBackup(ctx, nil)
	if err != nil {
		return ProtectionOverview{}, err
	}
	out.Backup = backup

	sync, err := overviewSync(ctx, syncJobs, nil)
	if err != nil {
		return ProtectionOverview{}, err
	}
	out.Sync = sync

	backupSource, err := s.backupSourceStatus(ctx, "")
	if err != nil {
		return ProtectionOverview{}, err
	}
	out.Versions = versionsOverview(snapSource, backupSource)
	return out, nil
}

// overviewFolder 回答 folder 问法:快照腿只探测所属空间;backup 关联按
// 锚下段边界重叠(delete_guard 语义);sync 关联按端点空间 + scope 重叠;
// version history 的 backup 腿按 folder 绝对路径(dpt.2 per-object 门)。
func (s *Service) overviewFolder(ctx context.Context, syncJobs SyncJobsSource, folder FolderScope) (ProtectionOverview, error) {
	if err := validateFolderScope(&folder); err != nil {
		return ProtectionOverview{}, err
	}
	out := ProtectionOverview{
		Scope:    OverviewScopeFolder,
		SpaceUID: folder.SpaceUID,
		Path:     folder.Path,
	}

	snapSource := s.snapshotSourceStatus(ctx, one(folder.SpaceUID))
	out.Snapshot = partitionOf(PartitionSnapshot, snapSource)

	// backup:锚下相对段与 folder 路径的段边界重叠即关联(sharing/
	// delete_guard.go backupTaskBlockersForFolder 同款判定,一个事实一个
	// 归属)。备份根就是锚本身(相对段空)= 覆盖整个空间。
	folderAbs := filepath.Join(folder.Anchor, filepath.FromSlash(folder.Path))
	associated := func(task BackupTask) bool {
		rel, ok := relUnderAnchor(folder.Anchor, task.Source)
		if !ok {
			return false
		}
		if rel == "" {
			return true
		}
		return segmentOverlap(rel, folder.Path)
	}
	backup, err := s.overviewBackup(ctx, associated)
	if err != nil {
		return ProtectionOverview{}, err
	}
	out.Backup = backup

	covering := func(job SyncJobFact) bool {
		return syncJobCovers(job, folder.SpaceUID, folder.Path)
	}
	sync, err := overviewSync(ctx, syncJobs, covering)
	if err != nil {
		return ProtectionOverview{}, err
	}
	out.Sync = sync

	backupSource, err := s.backupSourceStatus(ctx, folderAbs)
	if err != nil {
		return ProtectionOverview{}, err
	}
	out.Versions = versionsOverview(snapSource, backupSource)
	return out, nil
}

// overviewBackup 是 backup 分区共享推导:任务全列或按 keep 过滤,最近
// 活动从任务集的账本读回。可用性沿用 dpt.2 来源门词汇逐字:无任务 =
// NO_BACKUP_TASKS;任务在但无一关联(folder 问法)= NO_BACKUP_COVERAGE;
// 任务在(关联在)但一个接受点都没有 = NO_BACKUP_HISTORY——配置存在
// 而从未交付任何恢复点,不是「保护在场」。
func (s *Service) overviewBackup(ctx context.Context, keep func(BackupTask) bool) (BackupOverview, error) {
	tasks, err := ListTasks(ctx, s.db)
	if err != nil {
		return BackupOverview{}, err
	}
	out := BackupOverview{Status: PartitionStatus{Partition: PartitionBackup}}
	for _, task := range tasks {
		if keep != nil && !keep(task) {
			continue
		}
		fact := BackupTaskFact{
			UID: task.UID, Name: task.Name, Source: task.Source, Enabled: task.Enabled,
		}
		points, err := PointsByTask(ctx, s.db, task.UID)
		if err != nil {
			return BackupOverview{}, err
		}
		if len(points) > 0 {
			fact.LastActivity = points[len(points)-1].CapturedAt // ASC 序,末位最新
			if fact.LastActivity > out.LastActivity {
				out.LastActivity = fact.LastActivity
			}
		}
		out.Tasks = append(out.Tasks, fact)
	}
	switch {
	case len(tasks) == 0:
		out.Status.Reason = ReasonVersionNoBackupTasks
	case len(out.Tasks) == 0:
		// 任务存在但无一关联该 folder(folder 问法专属;全域问法 keep==
		// nil 时 out.Tasks 与 tasks 同长,进不了这支)。
		out.Status.Reason = ReasonVersionNoBackupCoverage
	case out.LastActivity == "":
		out.Status.Reason = ReasonVersionNoBackupHistory
	default:
		out.Status.Available = true
	}
	return out, nil
}

// overviewSync 是 sync 分区推导:端口缺席 = 装配事实词;任务全列或按
// keep 过滤;无任务 = NO_SYNC_JOBS,folder 问法过滤后为空 = NO_SYNC_
// COVERAGE(全域问法无此词——过滤不存在)。
func overviewSync(ctx context.Context, syncJobs SyncJobsSource, keep func(SyncJobFact) bool) (SyncOverview, error) {
	out := SyncOverview{Status: PartitionStatus{Partition: PartitionSync}}
	if syncJobs == nil {
		out.Status.Reason = ReasonOverviewSyncNotWired
		return out, nil
	}
	jobs, err := syncJobs.ListSyncJobFacts(ctx)
	if err != nil {
		return SyncOverview{}, err
	}
	for _, job := range jobs {
		if keep != nil && !keep(job) {
			continue
		}
		out.Jobs = append(out.Jobs, job)
	}
	switch {
	case len(jobs) == 0:
		out.Status.Reason = ReasonOverviewNoSyncJobs
	case len(out.Jobs) == 0:
		out.Status.Reason = ReasonOverviewNoSyncCoverage
	default:
		out.Status.Available = true
	}
	return out, nil
}

// versionsOverview 合成 version history 分区:两个来源的裁决原样搬运
// (词零漂移——snapshot 腿词来自探测,backup 腿词来自 dpt.2 来源门)。
func versionsOverview(snapshot, backup VersionSourceStatus) VersionsOverview {
	out := VersionsOverview{
		Status:  PartitionStatus{Partition: PartitionVersionHistory},
		Sources: []VersionSourceStatus{snapshot, backup},
	}
	out.Status.Available = snapshot.Available || backup.Available
	return out
}

// partitionOf 把来源裁决升格为分区裁决(词逐字搬运)。
func partitionOf(partition string, source VersionSourceStatus) PartitionStatus {
	return PartitionStatus{Partition: partition, Available: source.Available, Reason: source.Reason}
}

// syncJobCovers 报告一个 sync 任务是否覆盖 folder(端点落在所属空间且
// scope 为空(空间根=覆盖一切)或与 folder 路径段边界重叠;sharing/
// delete_guard.go syncJobBlockersForFolder 同款判定)。
func syncJobCovers(job SyncJobFact, spaceUID, folderPath string) bool {
	if job.SourceSpaceUID == spaceUID &&
		(job.SourceScope == "" || segmentOverlap(job.SourceScope, folderPath)) {
		return true
	}
	if job.DestSpaceUID == spaceUID &&
		(job.DestScope == "" || segmentOverlap(job.DestScope, folderPath)) {
		return true
	}
	return false
}

// relUnderAnchor 把任务的绝对捕获根归类到锚下相对段(sharing/
// delete_guard.go 的字面匹配:不 Clean、不解析符号链接,按记录形状比对;
// 任务源不在锚下时 ok=false)。
func relUnderAnchor(anchor, source string) (string, bool) {
	if anchor == "" || source == "" {
		return "", false
	}
	if source == anchor {
		return "", true // 备份根就是锚本身:相对段为空,与任何 folder 重叠
	}
	if strings.HasPrefix(source, anchor+"/") {
		return strings.TrimPrefix(source, anchor+"/"), true
	}
	return "", false
}

// segmentOverlap 报告两条 canonical 相对路径是否段边界重叠(相等或一方
// 是另一方的祖先目录;字符级前缀不是重叠——"a/b" 与 "a/bc" 不相交)。
// 语义与 internal/domain/sharing/paths.go overlaps 一致(一个事实一个
// 归属:delete_guard 的既有判定;本包不 import sharing,故为同语义的
// 域内副本,钉测对齐)。
func segmentOverlap(a, b string) bool {
	if a == b {
		return true
	}
	return strings.HasPrefix(b, a+"/") || strings.HasPrefix(a, b+"/")
}

// validateFolderScope 钉 folder 寻址语法:空间必填、锚必为绝对路径、
// 路径 canonical 化(sharing NormalizePath 同规则:折叠空段与 "."、拒绝
// ".." 逃逸/NUL/超限;字面比对的关联判定要求 canonical 形状)。
func validateFolderScope(folder *FolderScope) error {
	switch {
	case folder.SpaceUID == "":
		return errs.E(errs.CodeSchemaInvalid, "protection: folder scope requires a space uid", "field", "spaceUid")
	case folder.Anchor == "":
		return errs.E(errs.CodeSchemaInvalid, "protection: folder scope requires the space's bound mount root anchor", "field", "anchor")
	case !filepath.IsAbs(folder.Anchor):
		return errs.E(errs.CodeSchemaInvalid, "protection: folder scope anchor must be an absolute path", "field", "anchor")
	}
	canonical, err := canonicalFolderPath(folder.Path)
	if err != nil {
		return err
	}
	folder.Path = canonical
	return nil
}

// canonicalFolderPath canonical 化 folder 相对路径(sharing/paths.go
// NormalizePath 同规则;域间零 import——archtest (a)):折叠首尾与重复
// 斜杠及 "." 段,拒绝 ".." 与 NUL,段数/段长/全文有界。canonical 全文
// 为空 = 未命名路径。
func canonicalFolderPath(p string) (string, error) {
	segments := strings.Split(p, "/")
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		switch seg {
		case "", ".":
			continue // 折叠
		case "..":
			return "", errs.E(errs.CodeSchemaInvalid,
				"protection: folder path must not contain \"..\" segments", "field", "path")
		default:
			if strings.ContainsRune(seg, '\x00') {
				return "", errs.E(errs.CodeSchemaInvalid,
					"protection: folder path segment must not contain NUL", "field", "path")
			}
			if len(seg) > maxPathSegmentBytes {
				return "", errs.E(errs.CodeSchemaInvalid,
					"protection: folder path segment exceeds 255 bytes", "field", "path")
			}
			out = append(out, seg)
		}
	}
	if len(out) == 0 {
		return "", errs.E(errs.CodeSchemaInvalid,
			"protection: folder path must name at least one segment", "field", "path")
	}
	if len(out) > maxPathSegments {
		return "", errs.E(errs.CodeSchemaInvalid,
			"protection: folder path exceeds 256 segments", "field", "path")
	}
	if joined := strings.Join(out, "/"); len(joined) > maxPathBudget {
		return "", errs.E(errs.CodeSchemaInvalid,
			"protection: folder path exceeds the 4096-byte budget", "field", "path")
	}
	return strings.Join(out, "/"), nil
}
