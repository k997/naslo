package storage

// 删除守卫(naslo-d9x.10;architecture.md §2/§4.1「产品对象的移除、实际
// 资源的删除和迁移由资源所属领域编排,各实际使用方保存并查询自己的具体
// 引用,先报告并处理阻塞项」;extract 自 naslo-7e8
// internal/domain/identity/delete_guard.go 的 blocker 清单形状——「逐引用
// 列证据」:每个阻塞项命名 表.列 + 证据行,调用方直接上屏,不需要从裸
// 外键错误里猜)。删除被引用的 Storage Space 产品行或 Provider 后端登记
// 前,按「表.列」清单逐面检查引用,依赖未清则 typed 阻塞
// (errs.CodeDependencyBlocked,409 Blocked)并给出清单——绝不静默级联
// 清除使用方引用(lessons 原则 8:删除资源 ≠ 删除数据)。
//
// 清单式而非依赖图引擎(§2「不新增通用 Lifecycle Manager、引用注册中心
// 或依赖图」):每一个已知引用面是下面一段显式检查(表名.列名进 blocker
// 文案),新引用面 = 新增一段检查。控制库无跨表外键(骨架纪律),守卫
// 先行,阻塞发生在任何 DELETE 语句之前。
//
// Storage Space 的已知引用面(控制库内,v005/v007/v008/v015/v016/v018/
// v030/v032/v049 现有表):
//   - storage_grants.space_id(v049):本空间的逐主体授权行——权限事实
//     源(§6.1),删除空间先清授权。
//   - shared_folders.space_id(status='Active'):空间上的在册共享目录。
//     Deleted 墓碑不引用——名字留墓碑、路径已释放,停止共享即解除
//     (sharing 域删除语义,shared_folders.go 不变量 2)。
//   - sync_jobs.source_storage / sync_jobs.destination_storage(v016 列):
//     同步端点以空间稳定产品 ID 寻址(EndpointRef.StorageUID,V1 词汇
//     只放行本机 storage)。任一侧命中即阻塞——任务不是空间的附件,
//     是持有引用的使用方。
//   - file_trash_policies.space_uid(enabled=1):Files 域按 SharedFolder
//     启用的回收站策略在启用时记录归属空间(v018)。禁用行不阻塞——
//     enabled=0 就是已解除。
//   - content_index_policies.space_uid(enabled=1):content 域按
//     SharedFolder 启用的索引策略,形状沿用 v018 先例。
//   - space_migrations(space_uid,outcome IN RUNNING/UNCERTAIN/
//     COMMIT_UNCERTAIN,v032):在途迁移尝试。终态行是台账证据不是引用
//     ——迁移保留产品 ID,历史全留(「失败路径不丢数据」的证据基座),
//     不为删除阻塞,也不随删除清除。
//   - mount_records.space_id(state IN ('PENDING','APPLIED'),v009):
//     活跃挂载记录是 fstab 的活足迹,不是纯台账——APPLIED 行的 fstab
//     条目每次 boot 继续挂载,空间行删除后即成无主行,产品内无法再寻址
//     收尾。撤条到 REMOVED 终态(经 RemoveMount/DetachMount/AbandonMount)
//     才放行;终态行是台账证据,不阻塞也不清除(naslo-o5fw)。
//   - backup_tasks(v015):任务行只存绝对路径 source,没有空间 UID 列
//     ——可用的匹配证据是空间绑定的挂载根(v005 space_bindings.path,
//     「NAS 侧数据映射…使用所引用对象的稳定产品身份和相对位置,执行时
//     结合当前绑定核对」,§2)。三段裁决:零任务行 = 可证明无引用;
//     有绑定路径 = 逐行字面前缀归类(命中/无关);有任务行而无绑定路径
//     = 无法归类 → 按「检查不完整」阻塞(§2「已发现的关联配置无法可靠
//     匹配时如实报告检查不完整,不能把未匹配或读取失败当成无引用并继续
//     破坏性动作」;fail closed,纪律 5)。按字面路径匹配,不重写不清洗
//     ——路径是记录形状,守卫不替写入方规范化。
//
// 控制库外的引用面(守卫看不见,这里如实记录,不假装检查过):
//   - Snapshot:快照真相在后端原生历史,protection 域明确不镜像台账、
//     不建本地清单表(protection/snapshot.go 文件头)——控制库内没有
//     快照引用行可枚举。真实资源销毁路径的身份/观察闸与引擎观察面
//     (SnapshotEngine)是这一面的归属;本守卫只对产品行移除负责。
//   - quota_limits SHARED_FOLDER/USER 层行(scope_uid 指向本空间):是
//     其他主体(folder/user)在本空间上的限额配置,属 storage 域自有
//     配置行(v029「台账只服务配额闸」);活 folder 已由第一面阻塞,
//     墓碑 folder 的残留限额行归 DeleteQuota 清理,不在此重复设卡。
//
// DeleteSpace 的级联范围(空间自身属性,随行清除,同 identity 删除
// principal 连带 principal_roles 的裁决):space_bindings 行(空间自己的
// 后端绑定)、quota_limits/quota_usage 的 SPACE 层行(限额删除时用量
// 观察同事务移除,v029 既有纪律)。台账行(import 记录、终态迁移行、
// REMOVED 终态挂载记录)一律保留——台账是证据,不是引用;活状态的
// mount 记录(PENDING/APPLIED)除外:它是 fstab 活足迹,按引用面阻塞,
// 先撤条收尾再删行。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// SpaceDeletionBlockers enumerates why the storage space must not be removed
// yet; an empty list means the delete may proceed. Each item names the
// referencing 表.列 and its evidence so the caller can show what still must
// move. The read runs on the caller's query surface (a read pool for a
// pre-check, or the delete transaction itself — DeleteSpace runs it inside
// the write transaction so the check and the delete observe one state).
func SpaceDeletionBlockers(ctx context.Context, q sqlite.Querier, spaceUID string) ([]string, error) {
	var blockers []string

	// shared_folders.space_id:在册共享目录(Active)。墓碑不引用。
	folderRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSpaceDeletionFolders(ctx, spaceUID)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate space folders: %w", err)
	}
	for _, folder := range folderRows {
		blockers = append(blockers,
			fmt.Sprintf("shared_folders.space_id: active shared folder %s (%q) still lives on this space", folder.ID, folder.Name))
	}

	// storage_grants.space_id(v049,naslo-oivm.1):本空间的逐主体授权
	// 行。授权行是权限界面的事实源(§6.1),删除空间先清授权——否则
	// 求值/继承读面出现指向已删空间的死行。残留行按主体逐行列证据。
	grantRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSpaceDeletionGrants(ctx, spaceUID)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate space grants: %w", err)
	}
	for _, grant := range grantRows {
		blockers = append(blockers,
			fmt.Sprintf("storage_grants.space_id: storage grant for subject %q still authorizes this space", grant))
	}

	// sync_jobs.source_storage / sync_jobs.destination_storage:同步端点
	// 以空间 UID 寻址(v016 列;任一侧命中即引用)。
	syncRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSpaceDeletionSyncJobs(ctx, spaceUID)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate space sync jobs: %w", err)
	}
	for _, job := range syncRows {
		side := ""
		if job.SourceStorage == spaceUID {
			side = "source_storage"
		}
		if job.DestinationStorage == spaceUID {
			if side != "" {
				side += "+"
			}
			side += "destination_storage"
		}
		blockers = append(blockers,
			fmt.Sprintf("sync_jobs.%s: sync job %s still endpoints on this space", side, job.Uid))
	}

	// file_trash_policies.space_uid(enabled=1):Files 域的回收站启用事实
	// 记录归属空间;禁用行(enabled=0)是已解除状态,不阻塞。
	policyRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSpaceDeletionTrashPolicies(ctx, spaceUID)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate space trash policies: %w", err)
	}
	for _, folderUID := range policyRows {
		blockers = append(blockers,
			fmt.Sprintf("file_trash_policies.space_uid: trash policy of folder %s is still enabled on this space", folderUID))
	}

	// content_index_policies.space_uid(enabled=1):content 域的索引启用
	// 事实(v030,形状沿用 v018 先例)。
	indexRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSpaceDeletionContentPolicies(ctx, spaceUID)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate space index policies: %w", err)
	}
	for _, folderUID := range indexRows {
		blockers = append(blockers,
			fmt.Sprintf("content_index_policies.space_uid: content index policy of folder %s is still enabled on this space", folderUID))
	}

	// space_migrations(space_uid):在途迁移尝试是未决操作,删除会让
	// 「失败路径不丢数据」的证据基座悬空;终态行是台账,不阻塞。
	migrationRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSpaceDeletionMigrations(ctx, spaceUID)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate space migrations: %w", err)
	}
	for _, migration := range migrationRows {
		blockers = append(blockers,
			fmt.Sprintf("space_migrations.space_uid: migration attempt %s is still open (phase %s, outcome %s)", migration.ID, migration.Phase, migration.Outcome))
	}

	// mount_records.space_id(v009,naslo-o5fw):活跃挂载记录(PENDING/
	// APPLIED)是 fstab 活足迹——空间行删除会让 fstab 条目成无主行,每次
	// boot 继续挂载且产品内无法再寻址收尾。逐行列证据;REMOVED 终态行是
	// 台账,不阻塞。
	mountRows, err := listLiveMountRecordsForSpace(ctx, q, spaceUID)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate space mount records: %w", err)
	}
	for _, rec := range mountRows {
		blockers = append(blockers,
			fmt.Sprintf("mount_records.space_id: mount record %s (%s on %s) still has a live fstab footprint on this space (state %s)", rec.UID, rec.Device, rec.MountPoint, rec.State))
	}

	// backup_tasks:路径形状的 source 对空间绑定挂载根做字面前缀归类
	// (三段裁决见文件头;任务行没有空间 UID 列,这是现有表上唯一可用的
	// 匹配证据)。
	backupBlockers, err := backupTaskBlockersForSpace(ctx, q, spaceUID)
	if err != nil {
		return nil, err
	}
	blockers = append(blockers, backupBlockers...)

	return blockers, nil
}

// BackupTaskSource 是备份任务源路径的引用事实(backup_tasks 行只有绝对
// 路径 source,没有空间列——匹配证据是绑定路径;v015)。
type BackupTaskSource struct {
	UID    string
	Name   string
	Source string
}

// ListBackupTaskSources 在调用方查询面上枚举全部备份任务的源路径(登记面
// 解除事务的预检腿,naslo-ukf44 腿②:预检读必须与释放写观察同一事务状
// 态,而 protection 域的读函数只收 *sqlite.DB 具体类型,进不了装配事务;
// 本域 delete_guard 已持有 backup_tasks 引用面——backupTaskBlockersForSpace
// 同一查询同一事实源,在 Querier 级开放给调用方事务)。读失败 typed 上抛
// fail-closed(证据通道失效不是「无引用」,纪律 5)。
func ListBackupTaskSources(ctx context.Context, q sqlite.Querier) ([]BackupTaskSource, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSpaceDeletionBackupTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate backup tasks: %w", err)
	}
	out := make([]BackupTaskSource, 0, len(rows))
	for _, row := range rows {
		out = append(out, BackupTaskSource{UID: row.Uid, Name: row.Name, Source: row.Source})
	}
	return out, nil
}

// backupTaskBlockersForSpace 是 backup_tasks 引用面的空间归类(v015 表、
// v005 绑定路径锚)。三段:零任务行 = 可证明无引用(全表可枚举,缺席即
// 证明);有锚 = 逐行字面前缀归类;有任务行而无锚 = 检查不完整,fail
// closed(§2:不能把未匹配当成无引用并继续破坏性动作)。
func backupTaskBlockersForSpace(ctx context.Context, q sqlite.Querier, spaceUID string) ([]string, error) {
	count, err := opdb.New(sqlite.ReadOnly{Querier: q}).CountSpaceDeletionBackupTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage: count backup tasks: %w", err)
	}
	if count == 0 {
		return nil, nil
	}
	anchor, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetStorageGrantBindingPath(ctx, spaceUID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		anchor = "" // 无绑定行:与 path='' 同判,进检查不完整腿
	case err != nil:
		return nil, fmt.Errorf("storage: load space binding path: %w", err)
	}
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSpaceDeletionBackupTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate backup tasks: %w", err)
	}
	var blockers []string
	for _, task := range rows {
		switch {
		case anchor != "" && pathUnderAnchor(task.Source, anchor):
			blockers = append(blockers,
				fmt.Sprintf("backup_tasks.source: backup task %s (%q) still backs up %q under this space's bound path %q", task.Uid, task.Name, task.Source, anchor))
		case anchor == "":
			blockers = append(blockers,
				fmt.Sprintf("backup_tasks.source: backup task %s (%q) has source %q; this space carries no bound path, so the reference check is incomplete and refuses fail-closed", task.Uid, task.Name, task.Source))
		}
	}
	return blockers, nil
}

// listLiveMountRecordsForSpace 枚举空间名下的活跃挂载记录(v009 部分唯一
// 索引 mount_records_active 的同词形:PENDING/APPLIED)。域内裸 SELECT 经
// sqlite.Querier(本包 audit_tx 的重放键查找、files/trash 的存在性探针
// 同款):单表只读投影,不为此触碰 internal/sqlite 的 opdb 生成面。
func listLiveMountRecordsForSpace(ctx context.Context, q sqlite.Querier, spaceUID string) ([]MountRecord, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, device, mount_point, state FROM mount_records
		 WHERE space_id = ? AND state IN ('PENDING','APPLIED') ORDER BY id`, spaceUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MountRecord
	for rows.Next() {
		var rec MountRecord
		if err := rows.Scan(&rec.UID, &rec.Device, &rec.MountPoint, &rec.State); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// pathUnderAnchor 判定绝对路径 source 是否落在锚路径 anchor 之内(相等
// 或其子路径)。字面匹配:不 Clean、不解析符号链接——守卫按记录形状
// 比对,不替写入方规范化路径。
func pathUnderAnchor(source, anchor string) bool {
	return source == anchor || strings.HasPrefix(source, anchor+"/")
}

// DeleteSpace removes the space's product row after its references are
// settled (纯元数据移除在短事务中一并核对引用、目标版本并完成移除,§2)。
// The deletion guard (SpaceDeletionBlockers) runs FIRST inside the same
// write transaction: any live reference blocks with a typed
// DEPENDENCY_BLOCKED error carrying the 「表.列」 blocker list, and no
// DELETE statement is even attempted. The space's own attribute rows
// (space_bindings, SPACE-layer quota rows) cascade with it; ledger rows
// (mount/import/migration records) stay as evidence. expectedVersion 是
// 调用方读到的 entity_version:stale 提交 typed
// RESOURCE_VERSION_CONFLICT 并携带当前版本(§4.3)。
func DeleteSpace(ctx context.Context, db ControlDB, uid string, expectedVersion int64) ([]string, error) {
	var blockers []string
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		blockers, err = SpaceDeletionBlockers(ctx, tx, uid)
		if err != nil {
			return err
		}
		if len(blockers) > 0 {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("storage space %s has %d unsettled reference(s); resolve them first", uid, len(blockers)),
				"uid", uid, "blockers", strings.Join(blockers, "; "))
		}
		n, err := opdb.New(tx).DeleteStorageSpaceCAS(ctx, opdb.DeleteStorageSpaceCASParams{
			ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return fmt.Errorf("storage: delete space: %w", err)
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("storage: delete space affected %d rows, want 1", n))
			}
			return classifySpaceDeleteConflict(ctx, tx, uid, expectedVersion)
		}
		// 空间自身属性随行清除(见文件头级联范围):后端绑定行与 SPACE
		// 层限额/用量行。台账行一律不动。
		bindingRows, err := opdb.New(tx).DeleteStorageSpaceBindings(ctx, uid)
		if err != nil {
			return fmt.Errorf("storage: delete space binding: %w", err)
		}
		if bindingRows < 0 || bindingRows > 1 {
			return errsInternal(fmt.Sprintf("storage: delete space bindings affected %d rows, want 0..1", bindingRows))
		}
		limitRows, err := opdb.New(tx).DeleteStorageSpaceQuotaLimits(ctx, uid)
		if err != nil {
			return fmt.Errorf("storage: delete space quota limits: %w", err)
		}
		if limitRows < 0 {
			return errsInternal(fmt.Sprintf("storage: delete space quota limits affected invalid row count %d", limitRows))
		}
		usageRows, err := opdb.New(tx).DeleteStorageSpaceQuotaUsage(ctx, uid)
		if err != nil {
			return fmt.Errorf("storage: delete space quota usage: %w", err)
		}
		if usageRows < 0 {
			return errsInternal(fmt.Sprintf("storage: delete space quota usage affected invalid row count %d", usageRows))
		}
		remaining, err := opdb.New(sqlite.ReadOnly{Querier: tx}).CountRemainingStorageSpaceAttributes(ctx, uid)
		if err != nil {
			return fmt.Errorf("storage: verify removed space attributes: %w", err)
		}
		if remaining != 0 {
			return errsInternal(fmt.Sprintf("storage: deleted space %s still has %d attribute row(s)", uid, remaining))
		}
		if _, err := getSpace(ctx, tx, uid); err == nil {
			return errsInternal(fmt.Sprintf("storage: deleted space %s remains persisted", uid))
		} else if !errs.Is(err, errs.CodeNotFound) {
			return fmt.Errorf("storage: verify deleted space: %w", err)
		}
		return nil
	})
	if err != nil {
		return blockers, err
	}
	return nil, nil
}

// classifySpaceDeleteConflict 把删除的零行退出归因到具体 typed 冲突
// (sharing 域 classifyFolderVersionConflict 同款):行不存在是 NOT_FOUND;
// 版本不符是 RESOURCE_VERSION_CONFLICT 并携带当前值(§4.3:拒绝旧提交、
// 回传现状)。守卫通过后才走到这里,行在事务内被并发移动只剩版本竞态
// 一个来源。
func classifySpaceDeleteConflict(ctx context.Context, q sqlite.Querier, uid string, expected int64) error {
	cur, err := getSpace(ctx, q, uid)
	if errs.Is(err, errs.CodeNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("storage: reload space %s: %w", uid, err)
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("storage space %s changed under the caller: expected entity_version %d, current %d",
			uid, expected, cur.EntityVersion),
		"uid", uid, "expectedVersion", fmt.Sprint(expected), "currentVersion", fmt.Sprint(cur.EntityVersion))
}

// ProviderInstanceDeletionBlockers enumerates why a provider backend
// instance (provider_instances 行,pin-) must not be removed yet: the
// space-binding face. v005 space_bindings.provider 的列义就是「Provider
// 实例身份」(v005 迁移注释原文);现有写入面记录的是后端族词
// ('single-disk'/'fslocal'),与 pin-* 形不可能相撞(GLOB 'pin-*'),所以
// 本守卫今天零误报;纳管/rebind 开始写入真实实例 ID 的那一刻它即咬合。
// 实例移除的编排归 internal/providers/instance(登记表所属域,本票写集
// 外)——本枚举面为其预备,调用时照 naslo-7e8 纪律放进删除事务,让
// check 与 delete 观察同一状态。
func ProviderInstanceDeletionBlockers(ctx context.Context, q sqlite.Querier, instanceUID string) ([]string, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListProviderStorageSpaceBindings(ctx, instanceUID)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate provider space bindings: %w", err)
	}
	var blockers []string
	for _, row := range rows {
		blockers = append(blockers,
			fmt.Sprintf("space_bindings.provider: space binding %s (space %s) still references provider instance %s", row.Uid, row.SpaceUid, instanceUID))
	}
	return blockers, nil
}
