package sharing

// Folder 删除守卫(naslo-d9x.10;architecture.md §2/§4.1「移除产品引用须
// 先解决上层引用」「各使用方保存并查询自己的具体引用,先报告并处理阻塞
// 项」;形状照 naslo-7e8 internal/domain/identity/delete_guard.go——「逐
// 引用列证据」,每个阻塞项命名 表.列 + 证据行)。删除 Shared Folder 前,
// 按「表.列」清单逐面检查引用,依赖未清则 typed 阻塞
// (errs.CodeDependencyBlocked,409 Blocked)并给出清单——绝不静默级联
// 清除使用方引用(lessons 原则 8:删除资源 ≠ 删除数据)。
//
// f7k.1 时代的旧裁决「binding 行随 folder 删除在同一事务内移除(附件随
// 主记录)」由本票收窄:协议 binding 是持有协议配置与真实后端资源引用的
// 使用方面(§5.2「停用或删除 binding 只处理其协议资源」,实际停用是协议
// Provider 的写后观察),随墓碑静默清行会让真实协议配置继续服务一个已
// 删除的目录——正是票面「不静默破坏引用」要关死的通道。binding 的移除
// 改经显式动词 DeleteBinding,清完引用 folder 删除才放行。
//
// 已知引用面(控制库内;v008/v015/v016/v018 现有表,守卫只读):
//   - share_bindings.folder_id:该 folder 的每一条协议 binding(Enabled
//     与 Disabled 都算——Disabled 是停用不是移除,引用行仍在)。
//   - sync_jobs(source_storage/destination_storage + spec_json 端点
//     scope):V1 同步端点按「空间 UID + 空间相对 scope」寻址
//     (sync.EndpointRef),folder 是空间相对路径——同一坐标系,scope 与
//     folder 路径段边界重叠(相等/互为祖先)即任务树包含该 folder。空间
//     由列精确匹配;scope 只在 spec_json,按最小投影解析(域间零 import,
//     archtest 规则 (a);坏行按「无法证明无引用」阻塞,fail closed)。
//   - backup_tasks:任务行只存绝对路径 source(无 UID 列)。锚 = folder
//     所属空间的绑定挂载根(space_bindings.path,§2「执行时结合当前绑定
//     核对」);锚下取相对段与 folder 路径做字面段边界比对。有任务行而无
//     锚 = 无法归类 → 「检查不完整」阻塞(§2:不能把未匹配当成无引用并
//     继续破坏性动作);零任务行 = 可证明无引用。
//   - file_trash_items.folder_uid(state IN PREPARED/ACTIVE/RETIRING):
//     回收站里仍可恢复/在决的条目是活数据引用——folder 墓碑化后其 view
//     root 解析即 NOT_FOUND,这些条目再也无法恢复,所以必须先恢复/清空;
//     RESTORED/PURGED/ABANDONED 终态行不是引用。
//
// 记录在案、不阻塞的面(策略是启用事实,不是数据引用):file_trash_
// policies / content_index_policies 的 folder_uid 行(v018/v030)。票面
// folder 场景点名 binding/sync/backup;活数据由 file_trash_items 面守,
// 墓碑 folder 的残留策略行归 Files/content 域自己的清理路径(禁用即删,
// 跨域级联清理不是本守卫的授权——「删除资源 ≠ 删除数据」的反面同样是
// 纪律:守卫不替他域清配置)。
//
// 控制库外的引用面:协议真实配置与 listener 占用(§5.2,归协议 Provider
// 的观察面)、快照/备份仓库内容(后端原生历史)。守卫只对控制库可枚举
// 的引用负责,不假装检查过 DB 外的面。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// FolderDeletionBlockers enumerates why the shared folder must not be
// removed yet; an empty list means the delete may proceed. Each item names
// the referencing 表.列 and its evidence. The read runs on the caller's
// query surface (a read pool for a pre-check, or the delete transaction
// itself — DeleteFolder runs it inside the write transaction so the check
// and the delete observe one state). A missing folder is typed NOT_FOUND.
func FolderDeletionBlockers(ctx context.Context, q sqlite.Querier, folderUID string) ([]string, error) {
	f, err := getFolder(ctx, q, folderUID)
	if err != nil {
		return nil, err
	}
	var blockers []string

	// share_bindings.folder_id:每条协议 binding 都是持有引用的使用方面
	// (Disabled 也算——停用不是移除)。
	bindingRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSharingFolderBindingsForDelete(ctx, folderUID)
	if err != nil {
		return nil, fmt.Errorf("sharing: enumerate folder bindings: %w", err)
	}
	for _, row := range bindingRows {
		blockers = append(blockers,
			fmt.Sprintf("share_bindings.folder_id: %s binding %s (%q, %s) is still attached to this folder", row.Protocol, row.ID, row.ShareName, row.Status))
	}

	// sync_jobs:端点空间列精确匹配 + spec_json scope 与 folder 路径的
	// 段边界重叠(V1 EndpointRef 坐标系,见文件头)。
	syncBlockers, err := syncJobBlockersForFolder(ctx, q, f.SpaceUID, f.Path)
	if err != nil {
		return nil, err
	}
	blockers = append(blockers, syncBlockers...)

	// backup_tasks:锚定 folder 所属空间的绑定路径,字面段边界比对。
	backupBlockers, err := backupTaskBlockersForFolder(ctx, q, f.SpaceUID, f.Path)
	if err != nil {
		return nil, err
	}
	blockers = append(blockers, backupBlockers...)

	// file_trash_items.folder_uid:仍可恢复/在决的回收站条目是活引用;
	// 终态行不是。(策略行 file_trash_policies / content_index_policies
	// 不在此列——见文件头「记录在案、不阻塞的面」。)
	itemRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSharingFolderTrashItemsForDelete(ctx, folderUID)
	if err != nil {
		return nil, fmt.Errorf("sharing: enumerate folder trash items: %w", err)
	}
	for _, row := range itemRows {
		blockers = append(blockers,
			fmt.Sprintf("file_trash_items.folder_uid: trash entry %s (state %s) still references this folder", row.Uid, row.State))
	}

	return blockers, nil
}

// syncEndpointProjection 是 sync.Spec 端点的最小 JSON 投影(域间零
// import:只取守卫需要的 storageUid/scope 键,JSON 键名与 sync 域
// EndpointRef 的 tag 逐字对齐;多出的键忽略,解析失败按无法证明无引用
// 处理)。
type syncEndpointProjection struct {
	StorageUID string `json:"storageUid"`
	Scope      string `json:"scope"`
}

type syncSpecProjection struct {
	Source      syncEndpointProjection `json:"source"`
	Destination syncEndpointProjection `json:"destination"`
}

// syncJobBlockersForFolder 列出端点落在 folder 所属空间、且 scope 树覆盖
// folder 路径的同步任务。scope 为空串 = 空间根 = 覆盖一切;其余按段边界
// 重叠判定(paths.go overlaps,与 folder 准入同一把尺)。
func syncJobBlockersForFolder(ctx context.Context, q sqlite.Querier, spaceUID, folderPath string) ([]string, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSharingSyncJobsForDelete(ctx, spaceUID)
	if err != nil {
		return nil, fmt.Errorf("sharing: enumerate folder sync jobs: %w", err)
	}
	var blockers []string
	for _, row := range rows {
		var spec syncSpecProjection
		if err := json.Unmarshal([]byte(row.SpecJson), &spec); err != nil {
			// 坏行不折成"无引用"(fail closed,纪律 5):解析不了就按
			// 无法证明无关阻塞,证据如实写明。
			blockers = append(blockers,
				fmt.Sprintf("sync_jobs.source_storage: sync job %s endpoints on this folder's space but its spec is unreadable; the reference check cannot prove it unrelated", row.Uid))
			continue
		}
		for _, side := range []struct {
			column   string
			storage  string
			endpoint syncEndpointProjection
		}{
			{column: "source_storage", storage: row.SourceStorage, endpoint: spec.Source},
			{column: "destination_storage", storage: row.DestinationStorage, endpoint: spec.Destination},
		} {
			if side.storage != spaceUID {
				continue
			}
			if side.endpoint.Scope == "" || overlaps(side.endpoint.Scope, folderPath) {
				blockers = append(blockers,
					fmt.Sprintf("sync_jobs.%s: sync job %s (endpoint scope %q) still covers path %q on this folder's space",
						side.column, row.Uid, side.endpoint.Scope, folderPath))
			}
		}
	}
	return blockers, nil
}

// backupTaskBlockersForFolder 以 folder 所属空间的绑定挂载根为锚,把
// backup_tasks 的绝对路径 source 归类到 folder:锚下相对段与 folder 路径
// 段边界重叠(备份树包含该 folder,或 folder 包含备份根)即命中。有任务
// 行而无锚 = 检查不完整,fail closed(§2;零任务行 = 可证明无引用)。
// 字面匹配:不 Clean、不解析符号链接——按记录形状比对。
func backupTaskBlockersForFolder(ctx context.Context, q sqlite.Querier, spaceUID, folderPath string) ([]string, error) {
	queries := opdb.New(sqlite.ReadOnly{Querier: q})
	count, err := queries.CountSharingBackupTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("sharing: count backup tasks: %w", err)
	}
	if count == 0 {
		return nil, nil
	}
	anchor, err := queries.GetSharingSpaceBindingPath(ctx, spaceUID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		anchor = "" // 无绑定行:与 path='' 同判,进检查不完整腿
	case err != nil:
		return nil, fmt.Errorf("sharing: load folder space binding path: %w", err)
	}
	rows, err := queries.ListSharingBackupTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("sharing: enumerate backup tasks: %w", err)
	}
	var blockers []string
	for _, row := range rows {
		switch {
		case anchor != "" && (row.Source == anchor || strings.HasPrefix(row.Source, anchor+"/")):
			rel := strings.TrimPrefix(row.Source, anchor)
			rel = strings.TrimPrefix(rel, "/")
			if overlaps(rel, folderPath) {
				blockers = append(blockers,
					fmt.Sprintf("backup_tasks.source: backup task %s (%q) still backs up %q under this folder's space (bound path %q)", row.Uid, row.Name, row.Source, anchor))
			}
		case anchor == "":
			blockers = append(blockers,
				fmt.Sprintf("backup_tasks.source: backup task %s (%q) has source %q; the folder's space carries no bound path, so the reference check is incomplete and refuses fail-closed", row.Uid, row.Name, row.Source))
		}
	}
	return blockers, nil
}
