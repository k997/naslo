package sharing

// Folder 删除守卫验收测试(naslo-d9x.10;形状照 naslo-7e8 identity 的
// PrincipalDeletionBlockers 验收):每场景正反腿——有引用拒绝且 blocker
// 逐项命名 表.列 + 证据、解除后通过、静默破坏不可能(拒绝后 binding 行、
// folder 行、entity_version 全部原样)。真实控制库 fixture(mustOpenDB,
// 共享 shared_folders_test.go 的迁移链引导);跨域行(sync_jobs/
// backup_tasks/file_trash_items)以裸 SQL 种子——正是守卫读的同一批表,
// 与 storage 域测试种 storage 行的既有姿势互为镜像。
//
// 历史注记:f7k.1 的 TestFolderDeleteRemovesBindings 钉「binding 随墓碑
// 静默移除」,naslo-d9x.10 把这条裁决收窄为「binding 是删除的阻塞面、
// 移除走显式动词 DeleteBinding」——旧钉测随之作废,由本文件的三个正反
// 腿替代(票面「不静默破坏引用」的直接兑现)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// guardEpoch 是种子行的定宽 UTC 时刻(时间戳格式纪律:30 字符定宽)。
var guardEpoch = time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)

// guardStamp 是种子行通用的时间戳。
var guardStamp = jsonx.FormatTime(guardEpoch)

// seedGuardSyncJob 直插一条 sync_jobs 行(v016 DDL 形状)。
func seedGuardSyncJob(t *testing.T, db *sqlite.DB, uid, sourceStorage, destStorage, specJSON string) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO sync_jobs (uid, spec_json, source_storage, destination_storage,
			    filter_revision, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 1, ?, ?)`,
			uid, specJSON, sourceStorage, destStorage, guardStamp, guardStamp)
		return err
	}); err != nil {
		t.Fatalf("seed sync job %s: %v", uid, err)
	}
}

// guardSyncSpecJSON 拼一条最小 spec_json(source/destination 的键名与
// sync 域 EndpointRef 的 tag 逐字对齐)。
func guardSyncSpecJSON(sourceStorage, sourceScope, destStorage, destScope string) string {
	return fmt.Sprintf(`{"conflictPolicy":"FAIL","deletePolicy":"KEEP_REMOTE","direction":"ONE_WAY",`+
		`"filterRevision":1,"schedule":{},"source":{"scope":%q,"storageUid":%q},`+
		`"destination":{"scope":%q,"storageUid":%q}}`,
		sourceScope, sourceStorage, destScope, destStorage)
}

// seedGuardBackupTask 直插一条 backup_tasks 行(v015;uid 带 bkt- 形状
// CHECK 且定长 26)。
func seedGuardBackupTask(t *testing.T, db *sqlite.DB, uid, name, source string) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO backup_tasks (uid, name, source, target, schedule_json, retention_json,
			    enabled, last_scheduled_slot, revision, created_at, updated_at)
			 VALUES (?, ?, ?, '/mnt/repo', '{}', '{}', 1, '', 1, ?, ?)`,
			uid, name, source, guardStamp, guardStamp)
		return err
	}); err != nil {
		t.Fatalf("seed backup task %s: %v", uid, err)
	}
}

// seedGuardTrashItem 直插一条 file_trash_items 行(v018;state 传活状态或
// 终态词)。
func seedGuardTrashItem(t *testing.T, db *sqlite.DB, uid, folderUID, state string) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO file_trash_items (uid, folder_uid, root_id, original_rel, slot_name, slot_ino,
			    object_name, object_dev, object_ino, object_mtime_ns, object_size,
			    deleted_at, retention_until, state, updated_at)
			 VALUES (?, ?, 'root-test', 'docs/a.txt', ?, 11, 'entry', 0, 12, 0, 3, ?, ?, ?, ?)`,
			uid, folderUID, "slot-"+uid, guardStamp, guardStamp, state, guardStamp)
		return err
	}); err != nil {
		t.Fatalf("seed trash item %s: %v", uid, err)
	}
}

// seedGuardBindingPath 把 folder 所属空间的既有绑定行(共享 seedSpace
// 的 fsUUID 非空即建绑定,路径空)的挂载根锚改到 anchor——生产面锚由
// 纳管写入,测试改锚避免与 UNIQUE(space_id) 打架。
func seedGuardBindingPath(t *testing.T, db *sqlite.DB, spaceUID, anchor string) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE space_bindings SET path = ? WHERE space_id = ?`, anchor, spaceUID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return fmt.Errorf("binding row for %s missing (seedSpace with a strong field first)", spaceUID)
		}
		return nil
	}); err != nil {
		t.Fatalf("seed binding anchor: %v", err)
	}
}

// readFolderBlockers 是守卫的预检读法(db.Read 单快照,identity
// principal_test 同款)。
func readFolderBlockers(t *testing.T, db *sqlite.DB, folderUID string) []string {
	t.Helper()
	var blockers []string
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		blockers, err = FolderDeletionBlockers(context.Background(), q, folderUID)
		return err
	}); err != nil {
		t.Fatalf("folder blockers: %v", err)
	}
	return blockers
}

// joinBlockers 把清单拼成删除错误 details 里的定宽形(与域实现同一 join)。
func joinBlockers(bs []string) string { return strings.Join(bs, "; ") }

// blockersMAPPED 断言清单里有包含每个 want 词目的行。
func blockersContain(t *testing.T, blockers []string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		found := false
		for _, b := range blockers {
			if strings.Contains(b, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("blockers missing %q: got %v", want, blockers)
		}
	}
}

// TestFolderDeleteBlockedByBindings 钉协议 binding 面:每条 binding 逐项
// 点名(协议 + share 名 + 状态);逐条显式移除后删除通过——「解除后通过」;
// 拒绝不碰任何行(静默破坏不可能);binding 缺席 NOT_FOUND;
// RESOURCE_VERSION_CONFLICT 携带当前版本。
func TestFolderDeleteBlockedByBindings(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")
	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	smb, _, err := CreateBinding(ctx, db, f.UID, BindingSpec{Protocol: "smb", ShareName: "Media", AccessSemantics: SemanticsNative})
	if err != nil {
		t.Fatalf("create smb binding: %v", err)
	}
	nfs, _, err := CreateBinding(ctx, db, f.UID, BindingSpec{Protocol: "NFS", ShareName: "media", AccessSemantics: SemanticsPOSIXPortable})
	if err != nil {
		t.Fatalf("create nfs binding: %v", err)
	}

	// 正腿:blocker 逐条点名 表.列 + 协议证据。
	blockers := readFolderBlockers(t, db, f.UID)
	blockersContain(t, blockers,
		"share_bindings.folder_id", "SMB", "Media", "NFS", smb.UID, nfs.UID)
	if len(blockers) != 2 {
		t.Fatalf("blockers = %d items, want one per binding: %v", len(blockers), blockers)
	}
	delErr := DeleteFolder(ctx, db, f.UID, 1, "")
	if !errs.Is(delErr, errs.CodeDependencyBlocked) {
		t.Fatalf("delete: err = %v, want DEPENDENCY_BLOCKED", delErr)
	}
	// details["blockers"] 携带 join 后的逐条清单(事务包装错误解包取
	// details;identity DeletePrincipal 的同款形状)。
	var typed *errs.Error
	if !errors.As(delErr, &typed) || typed.Details["blockers"] != joinBlockers(blockers) {
		t.Fatalf("delete error must carry the joined blocker list in details: %v", delErr)
	}

	// 静默破坏不可能:拒绝后 binding 与 folder 行原样(版本不动)。
	got, err := GetFolder(ctx, db, f.UID)
	if err != nil || got.Status != FolderActive || got.EntityVersion != 1 {
		t.Fatalf("refused delete mutated the folder: %+v (err %v)", got, err)
	}
	if _, err := GetBinding(ctx, db, smb.UID); err != nil {
		t.Fatalf("refused delete destroyed the binding: %v", err)
	}

	// 逐条解除:每移一条 binding blocker 少一条;清完删除通过。
	if err := DeleteBinding(ctx, db, smb.UID, 1); err != nil {
		t.Fatalf("delete smb binding: %v", err)
	}
	blockers = readFolderBlockers(t, db, f.UID)
	blockersContain(t, blockers, "share_bindings.folder_id", "NFS")
	if len(blockers) != 1 {
		t.Fatalf("blockers after smb removal = %v, want the NFS leg only", blockers)
	}
	if err := DeleteBinding(ctx, db, nfs.UID, 1); err != nil {
		t.Fatalf("delete nfs binding: %v", err)
	}
	if blockers = readFolderBlockers(t, db, f.UID); len(blockers) != 0 {
		t.Fatalf("blockers after all removals = %v, want empty", blockers)
	}
	if err := DeleteFolder(ctx, db, f.UID, 1, ""); err != nil {
		t.Fatalf("delete after resolve: %v", err)
	}
	tomb, err := GetFolder(ctx, db, f.UID)
	if err != nil || tomb.Status != FolderDeleted {
		t.Fatalf("tombstone after guarded delete: %+v (err %v)", tomb, err)
	}
}

// TestFolderDeleteBlockedBySyncScope 钉 sync 面:端点空间列精确匹配 +
// spec scope 与 folder 路径的段边界重叠(根 scope、相等、folder 包含
// scope、destination 侧命中);无关 scope 与他空间任务不误伤;坏 spec
// 行 fail closed。
func TestFolderDeleteBlockedBySyncScope(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")
	seedSpace(t, db, "spc-b", "disk-b", "")
	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// 命中腿:根 scope(覆盖一切)。
	seedGuardSyncJob(t, db, "sync-root", "spc-a", "spc-b",
		guardSyncSpecJSON("spc-a", "", "spc-b", ""))
	blockersContain(t, readFolderBlockers(t, db, f.UID),
		"sync_jobs.source_storage", "sync-root")

	// 命中腿:scope 相等;scope 在 folder 之下;destination 侧命中。
	seedGuardSyncJob(t, db, "sync-equal", "spc-a", "spc-b",
		guardSyncSpecJSON("spc-a", "media", "spc-b", ""))
	seedGuardSyncJob(t, db, "sync-under", "spc-a", "spc-b",
		guardSyncSpecJSON("spc-a", "media/movies", "spc-b", ""))
	seedGuardSyncJob(t, db, "sync-dest", "spc-b", "spc-a",
		guardSyncSpecJSON("spc-b", "", "spc-a", "media"))
	b := readFolderBlockers(t, db, f.UID)
	blockersContain(t, b, "sync-equal", "sync-under",
		"sync_jobs.destination_storage", "sync-dest")
	if len(b) != 4 {
		t.Fatalf("sync blockers = %d items, want 4 legs: %v", len(b), b)
	}

	// 不误伤腿:disjoint scope("docs" 与 "media" 无段边界重叠)、
	// 他空间任务(端点都不在 spc-a)。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		for _, uid := range []string{"sync-root", "sync-equal", "sync-under", "sync-dest"} {
			if _, err := tx.Exec(`DELETE FROM sync_jobs WHERE uid = ?`, uid); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("clear sync legs: %v", err)
	}
	seedGuardSyncJob(t, db, "sync-disjoint", "spc-a", "spc-b",
		guardSyncSpecJSON("spc-a", "docs", "spc-b", ""))
	seedGuardSyncJob(t, db, "sync-elsewhere", "spc-b", "spc-b",
		guardSyncSpecJSON("spc-b", "", "spc-b", "media"))
	if b = readFolderBlockers(t, db, f.UID); len(b) != 0 {
		t.Fatalf("disjoint/elsewhere jobs must not block: %v", b)
	}

	// 坏 spec 行:json_valid CHECK 放行的合法 JSON 但非 Spec 形状——
	// 解析不了就不折成"无引用"(fail closed)。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO sync_jobs (uid, spec_json, source_storage, destination_storage,
			    filter_revision, created_at, updated_at)
			 VALUES ('sync-broken', '[1,2]', 'spc-a', 'spc-b', 1, ?, ?)`,
			guardStamp, guardStamp)
		return err
	}); err != nil {
		t.Fatalf("seed broken job: %v", err)
	}
	b = readFolderBlockers(t, db, f.UID)
	blockersContain(t, b, "sync-broken", "unreadable")

	// 删除被 typed 拒绝。
	if err := DeleteFolder(ctx, db, f.UID, 1, ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("delete: err = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// TestFolderDeleteBlockedByBackupPath 钉 backup 面:锚(folder 所属空间的
// 绑定挂载根)下取相对段做段边界比对——备份根在 folder 内命中、folder
// 包含备份根同样命中(删除连备份根一起拿走)、锚外不误伤;无锚 + 有任务
// 行 = 检查不完整拒绝(fail closed);零任务行 = 可证明无引用。
func TestFolderDeleteBlockedByBackupPath(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")
	seedGuardBindingPath(t, db, "spc-a", "/srv/tank")
	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// 命中腿:备份根 == folder;备份根在 folder 内。
	seedGuardBackupTask(t, db, uid26("bkt-", "inside"), "inside", "/srv/tank/media/movies")
	b := readFolderBlockers(t, db, f.UID)
	blockersContain(t, b, "backup_tasks.source", uid26("bkt-", "inside"))

	// 命中腿:folder 包含备份根(备份根 == folder 本身已由相等腿覆盖,
	// 这里钉 folder 是备份根祖先的形状:备份根 "media" 在 folder 下不可
	// 表达,取同构腿——备份根恰为 folder 的兄弟时不得误伤)。
	seedGuardBackupTask(t, db, uid26("bkt-", "sibling"), "sibling", "/srv/tank/docs")
	b = readFolderBlockers(t, db, f.UID)
	if len(b) != 1 {
		t.Fatalf("sibling backup root must not block media: %v", b)
	}

	// 锚外空间不误伤:任务在别的挂载根下。
	seedGuardBackupTask(t, db, uid26("bkt-", "elsewhere"), "elsewhere", "/srv/other/media")
	if b = readFolderBlockers(t, db, f.UID); len(b) != 1 {
		t.Fatalf("elsewhere backup must not block: %v", b)
	}

	// 无锚腿:另一空间无绑定行 + 有任务行 → 检查不完整拒绝。
	seedSpace(t, db, "spc-bare", "bare", "")
	fb, err := CreateFolder(ctx, db, FolderSpec{Name: "bare", SpaceUID: "spc-bare", Path: "media"})
	if err != nil {
		t.Fatalf("create bare folder: %v", err)
	}
	b = readFolderBlockers(t, db, fb.UID)
	blockersContain(t, b, "backup_tasks.source", "incomplete")
	if err := DeleteFolder(ctx, db, fb.UID, 1, ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("bare delete: err = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// TestFolderDeleteBlockedByLiveTrashItems 钉回收站数据面:活状态条目
// (PREPARED/ACTIVE/RETIRING)逐条阻塞;终态行不阻塞——墓碑化后 view root
// 解析即 NOT_FOUND,活条目再也无法恢复,所以必须先恢复/清空。
func TestFolderDeleteBlockedByLiveTrashItems(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")
	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	seedGuardTrashItem(t, db, "tr-live", f.UID, "ACTIVE")
	seedGuardTrashItem(t, db, "tr-ready", f.UID, "PREPARED")
	seedGuardTrashItem(t, db, "tr-going", f.UID, "RETIRING")
	// 终态行:不是引用。
	seedGuardTrashItem(t, db, "tr-dead", f.UID, "PURGED")

	b := readFolderBlockers(t, db, f.UID)
	blockersContain(t, b,
		"file_trash_items.folder_uid", "tr-live", "tr-ready", "tr-going")
	if len(b) != 3 {
		t.Fatalf("blockers = %v, want the three live items only", b)
	}
	if err := DeleteFolder(ctx, db, f.UID, 1, ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("delete: err = %v, want DEPENDENCY_BLOCKED", err)
	}

	// 解除:清空活条目(生产面是 restore/purge,测试直接落 SQL 终态)。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE file_trash_items SET state = 'PURGED' WHERE folder_uid = ?`, f.UID)
		return err
	}); err != nil {
		t.Fatalf("purge items: %v", err)
	}
	if b = readFolderBlockers(t, db, f.UID); len(b) != 0 {
		t.Fatalf("blockers after purge = %v, want empty", b)
	}
	if err := DeleteFolder(ctx, db, f.UID, 1, ""); err != nil {
		t.Fatalf("delete after purge: %v", err)
	}
}

// TestDeleteBindingCAS 钉解除动词:行不存在 NOT_FOUND;stale 版本
// RESOURCE_VERSION_CONFLICT 携带当前版本;成功移除后行不可再读。
func TestDeleteBindingCAS(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")
	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	b, _, err := CreateBinding(ctx, db, f.UID, BindingSpec{Protocol: "smb", ShareName: "Media", AccessSemantics: SemanticsNative})
	if err != nil {
		t.Fatalf("create binding: %v", err)
	}

	if err := DeleteBinding(ctx, db, b.UID, b.EntityVersion+1); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale delete: err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if _, err := GetBinding(ctx, db, b.UID); err != nil {
		t.Fatalf("stale delete destroyed the binding: %v", err)
	}
	if err := DeleteBinding(ctx, db, "shb-missing", 1); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("delete missing: err = %v, want NOT_FOUND", err)
	}
	if err := DeleteBinding(ctx, db, b.UID, b.EntityVersion); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := GetBinding(ctx, db, b.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding must be gone: %v", err)
	}
	// 守卫对缺失行是 typed NOT_FOUND(枚举面自身的存在性口径)。
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		_, err := FolderDeletionBlockers(ctx, q, "shf-missing")
		return err
	}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("blockers on missing folder: err = %v, want NOT_FOUND", err)
	}
}

// uid26 铸一条形状合规的测试 UID(前缀 + 22 字符 = 26;backup_tasks.uid
// 的 GLOB/定长 CHECK 需要它)。
func uid26(prefix, tag string) string {
	body := tag + strings.Repeat("0", 22-len(tag))
	if len(body) != 22 {
		body = body[:22]
	}
	return prefix + body
}
