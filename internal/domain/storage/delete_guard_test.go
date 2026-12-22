package storage

// 删除守卫验收测试(naslo-d9x.10;形状照 naslo-7e8 identity 的
// PrincipalDeletionBlockers 验收):每场景正反腿——有引用拒绝且 blocker
// 逐项命名 表.列 + 证据、解除后通过、静默破坏不可能(拒绝后世界原样:
// 引用行都在、空间行原封、entity_version 不动)。真实控制库 fixture
// (t.TempDir + sqlite.Open Bootstrap:true,迁移链真 DDL);跨域行
// (shared_folders/sync_jobs/file_trash_*/content_index_policies/
// backup_tasks/space_migrations/quota_*)以裸 SQL 种子——正是守卫读的
// 同一批表,与 sharing 域测试种 storage 行的既有姿势互为镜像。

import (
	"context"
	"database/sql"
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

// guardStamp 是种子行通用的时间戳(定宽 30 字符,TEXT 字典序即时间序)。
var guardStamp = jsonx.FormatTime(guardEpoch)

// uid26 铸一条形状合规的测试 UID(前缀 + 22 字符 = 26;带形状 CHECK 的
// 列——space_migrations.space_uid、quota_*、backup_tasks.uid——需要它)。
func uid26(prefix, tag string) string {
	body := tag + strings.Repeat("0", 22-len(tag))
	if len(body) != 22 {
		body = body[:22]
	}
	return prefix + body
}

// seedGuardSpace 直插一条 storage_spaces 行;anchorPath 非空时连绑定行
// 一起插(provider 记后端族词,与生产写入面同形状)。
func seedGuardSpace(t *testing.T, db *sqlite.DB, uid, name, anchorPath string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			`INSERT INTO storage_spaces (id, name, management, availability,
			    confirmed_revision, observed_revision, entity_version, created_at, updated_at)
			 VALUES (?, ?, 'External', 'Unknown', 0, 0, 1, ?, ?)`,
			uid, name, guardStamp, guardStamp); err != nil {
			return err
		}
		if anchorPath == "" {
			return nil
		}
		_, err := tx.Exec(
			`INSERT INTO space_bindings (id, space_id, provider, fs_uuid, wwn, serial, path, created_at)
			 VALUES (?, ?, 'fslocal', ?, '', '', ?, ?)`,
			"sbnd-"+uid, uid, "uuid-"+uid, anchorPath, guardStamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed space %s: %v", uid, err)
	}
}

// seedGuardFolder 直插一条 Active shared_folders 行(v008 DDL 形状)。
func seedGuardFolder(t *testing.T, db *sqlite.DB, uid, spaceUID, name, path string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO shared_folders (id, name, space_id, path, read_only, status,
			    entity_version, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 0, 'Active', 1, ?, ?)`,
			uid, name, spaceUID, path, guardStamp, guardStamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed folder %s: %v", uid, err)
	}
}

// seedGuardSyncJob 直插一条 sync_jobs 行(v016 DDL;specJSON 是守卫投影
// 要解析的端点规格)。
func seedGuardSyncJob(t *testing.T, db *sqlite.DB, uid, sourceStorage, destStorage, specJSON string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO sync_jobs (uid, spec_json, source_storage, destination_storage,
			    filter_revision, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 1, ?, ?)`,
			uid, specJSON, sourceStorage, destStorage, guardStamp, guardStamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed sync job %s: %v", uid, err)
	}
}

// syncSpecJSON 拼一条最小 spec_json(source/destination 的键名与 sync 域
// EndpointRef 的 tag 逐字对齐)。
func syncSpecJSON(sourceStorage, sourceScope, destStorage, destScope string) string {
	return fmt.Sprintf(`{"conflictPolicy":"FAIL","deletePolicy":"KEEP_REMOTE","direction":"ONE_WAY",`+
		`"filterRevision":1,"schedule":{},"source":{"scope":%q,"storageUid":%q},`+
		`"destination":{"scope":%q,"storageUid":%q}}`,
		sourceScope, sourceStorage, destScope, destStorage)
}

// seedGuardBackupTask 直插一条 backup_tasks 行(v015 DDL;uid 带 bkt- 形状
// CHECK,source 是形状校验过的绝对路径)。
func seedGuardBackupTask(t *testing.T, db *sqlite.DB, uid, name, source string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO backup_tasks (uid, name, source, target, schedule_json, retention_json,
			    enabled, last_scheduled_slot, revision, created_at, updated_at)
			 VALUES (?, ?, ?, '/mnt/repo', '{}', '{}', 1, '', 1, ?, ?)`,
			uid, name, source, guardStamp, guardStamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed backup task %s: %v", uid, err)
	}
}

// seedGuardTrashPolicy 直插一条 file_trash_policies 行(v018)。
func seedGuardTrashPolicy(t *testing.T, db *sqlite.DB, folderUID, spaceUID string, enabled int) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO file_trash_policies (folder_uid, space_uid, anchor_rel, enabled, updated_at)
			 VALUES (?, ?, '', ?, ?)`,
			folderUID, spaceUID, enabled, guardStamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed trash policy %s: %v", folderUID, err)
	}
}

// seedGuardTrashItem 直插一条 file_trash_items 行(v018;state 用活状态
// PREPARED/ACTIVE/RETIRING 或终态)。
func seedGuardTrashItem(t *testing.T, db *sqlite.DB, uid, folderUID, state string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO file_trash_items (uid, folder_uid, root_id, original_rel, slot_name, slot_ino,
			    object_name, object_dev, object_ino, object_mtime_ns, object_size,
			    deleted_at, retention_until, state, updated_at)
			 VALUES (?, ?, 'root-test', 'docs/a.txt', ?, 11, 'entry', 0, 12, 0, 3, ?, ?, ?, ?)`,
			uid, folderUID, "slot-"+uid, guardStamp, guardStamp, state, guardStamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed trash item %s: %v", uid, err)
	}
}

// seedGuardOpenMigration 直插一条 space_migrations 行(v032;id 带 smig-
// 形状 CHECK 且定长 27)。
func seedGuardOpenMigration(t *testing.T, db *sqlite.DB, n int, spaceUID, outcome string) {
	t.Helper()
	id := "smig-" + fmt.Sprintf("%022d", n)
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO space_migrations (id, space_uid, phase, outcome,
			    target_device_ref, target_major_minor, target_fs_type, target_staging_mount,
			    entity_version, created_at, updated_at)
			 VALUES (?, ?, 'COPY', ?, '/dev/sdz', '8:240', 'ext4', '/mnt/staging', 1, ?, ?)`,
			id, spaceUID, outcome, guardStamp, guardStamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed migration %s: %v", id, err)
	}
}

// seedGuardQuota 直插一条 SPACE 层限额行与随行用量(v029;subject=scope)。
func seedGuardQuota(t *testing.T, db *sqlite.DB, spaceUID string, limitBytes int64) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			`INSERT INTO quota_limits (id, layer, subject_uid, scope_uid, limit_bytes,
			    entity_version, created_at, updated_at)
			 VALUES (?, 'SPACE', ?, ?, ?, 1, ?, ?)`,
			"qta-"+strings.Repeat("q", 22), spaceUID, spaceUID, limitBytes, guardStamp, guardStamp); err != nil {
			return err
		}
		_, err := tx.Exec(
			`INSERT INTO quota_usage (layer, subject_uid, scope_uid, usage_bytes, observed_at, updated_at)
			 VALUES ('SPACE', ?, ?, 1, ?, ?)`,
			spaceUID, spaceUID, guardStamp, guardStamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed quota %s: %v", spaceUID, err)
	}
}

// seedGuardMountRecord 直插一条 mount_records 行(v009 DDL;state 用
// PENDING/APPLIED/REMOVED;device/mount_point 带 uid 派生词形,避开
// mount_records_active 部分唯一索引的同 (device, point) 占用)。
func seedGuardMountRecord(t *testing.T, db *sqlite.DB, uid, spaceUID, state string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO mount_records (id, space_id, device, mount_point, fs_type, options,
			    state, backup_path, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 'ext4', 'defaults', ?, ?, ?, ?)`,
			uid, spaceUID, "/dev/disk/by-id/guard-"+uid, "/srv/spaces/guard-"+uid,
			state, "srv/backup-"+uid, guardStamp, guardStamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed mount record %s: %v", uid, err)
	}
}

// TestSpaceDeleteBlockedByActiveMountRecords 钉挂载记录面(v009,naslo-
// o5fw):活跃记录(PENDING/APPLIED)的 fstab 活足迹阻塞空间行删除——
// APPLIED 行的 fstab 条目在删行后会成无主行(每次 boot 继续挂载,产品内
// 无法再寻址收尾);REMOVED 终态是台账证据,不阻塞。撤条到 REMOVED 后
// 删除通过;拒绝路径零效应(记录行、空间行、版本原样)。
func TestSpaceDeleteBlockedByActiveMountRecords(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := uid26("spc-", "mnt1")
	applied, pending := uid26("mnt-", "appl"), uid26("mnt-", "pend")
	seedGuardSpace(t, db, space, "tank", "")
	seedGuardMountRecord(t, db, applied, space, MountStateApplied)
	seedGuardMountRecord(t, db, pending, space, MountStatePending)

	// 命中:逐条 blocker 点名 表.列 + 记录证据(PENDING 与 APPLIED 各一条)。
	blockers := readSpaceBlockers(t, db, space)
	if len(blockers) != 2 {
		t.Fatalf("blockers = %d items, want 2 (one per live mount record): %v", len(blockers), blockers)
	}
	for _, b := range blockers {
		if !strings.Contains(b, "mount_records.space_id") {
			t.Fatalf("blocker must name the referencing 表.列: %q", b)
		}
	}
	if !strings.Contains(blockers[0], applied) && !strings.Contains(blockers[1], applied) {
		t.Fatalf("blockers must carry the APPLIED record evidence: %v", blockers)
	}
	if !strings.Contains(blockers[0], pending) && !strings.Contains(blockers[1], pending) {
		t.Fatalf("blockers must carry the PENDING record evidence: %v", blockers)
	}

	// 删除被拒(typed),零效应:空间行与两条挂载记录行原样。
	if _, err := DeleteSpace(ctx, db, space, 1); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("delete: err = %v, want DEPENDENCY_BLOCKED", err)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM storage_spaces WHERE id = ?`, space); got != 1 {
		t.Fatalf("refused delete mutated the space row: count = %d", got)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM mount_records WHERE space_id = ?`, space); got != 2 {
		t.Fatalf("refused delete destroyed the live mount records: count = %d", got)
	}

	// 撤条到终态(REMOVED = fstab 足迹已收尾):blocker 清空,删除通过;
	// REMOVED 台账行保留(删除资源 ≠ 删除数据)。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE mount_records SET state = 'REMOVED' WHERE space_id = ?`, space)
		return err
	}); err != nil {
		t.Fatalf("retire mount records: %v", err)
	}
	blockers = readSpaceBlockers(t, db, space)
	if len(blockers) != 0 {
		t.Fatalf("blockers after retire = %v, want empty", blockers)
	}
	if _, err := DeleteSpace(ctx, db, space, 1); err != nil {
		t.Fatalf("delete after retire: %v", err)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM mount_records WHERE id = ?`, applied); got != 1 {
		t.Fatalf("REMOVED ledger row must stay as evidence: count = %d", got)
	}
}

// readSpaceBlockers 是守卫的预检读法(db.Read 单快照,identity
// principal_test 同款):枚举面吃 sqlite.Querier,读池与删除事务都能供。
func readSpaceBlockers(t *testing.T, db *sqlite.DB, spaceUID string) []string {
	t.Helper()
	var blockers []string
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		blockers, err = SpaceDeletionBlockers(context.Background(), q, spaceUID)
		return err
	}); err != nil {
		t.Fatalf("space blockers: %v", err)
	}
	return blockers
}

// readProviderBlockers 是 Provider 实例枚举面的预检读法(同上)。
func readProviderBlockers(t *testing.T, db *sqlite.DB, instanceUID string) []string {
	t.Helper()
	var blockers []string
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		blockers, err = ProviderInstanceDeletionBlockers(context.Background(), q, instanceUID)
		return err
	}); err != nil {
		t.Fatalf("provider blockers: %v", err)
	}
	return blockers
}

// countGuardRows 统计一条查询的行数(级联/残留断言用;名字避开
// import_records_test.go 的同名既有助手)。
func countGuardRows(t *testing.T, db *sqlite.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(), query, args...).Scan(&n)
	}); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

// TestSpaceDeleteBlockedByReferences 逐引用面的正反腿:每面命中时 blocker
// 文案命名 表.列 + 证据;全部解除后删除通过;拒绝路径零效应(引用行都在、
// 空间行原封)。
func TestSpaceDeleteBlockedByReferences(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := uid26("spc-", "faces")
	seedGuardSpace(t, db, space, "tank", "")

	// 逐面命中(一次一间,blocker 清单必须逐项点名):
	seedGuardFolder(t, db, "shf-1", space, "media", "media")
	seedGuardSyncJob(t, db, "sync-1", space, "spc-other", syncSpecJSON(space, "", "spc-other", ""))
	seedGuardTrashPolicy(t, db, "shf-1", space, 1)
	seedGuardOpenMigration(t, db, 1, space, "RUNNING")

	blockers := readSpaceBlockers(t, db, space)
	for _, want := range []string{
		"shared_folders.space_id",
		"sync_jobs.source_storage",
		"file_trash_policies.space_uid",
		"space_migrations.space_uid",
	} {
		found := false
		for _, b := range blockers {
			if strings.Contains(b, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("blockers missing face %q: got %v", want, blockers)
		}
	}
	if len(blockers) != 4 {
		t.Fatalf("blockers = %d items, want 4 (each face listed exactly): %v", len(blockers), blockers)
	}

	// 删除被拒(typed),零效应:空间行与全部引用行原样。
	if _, err := DeleteSpace(ctx, db, space, 1); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("delete: err = %v, want DEPENDENCY_BLOCKED", err)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM storage_spaces WHERE id = ?`, space); got != 1 {
		t.Fatalf("refused delete mutated the space row: count = %d", got)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM shared_folders WHERE id = 'shf-1'`); got != 1 {
		t.Fatalf("refused delete destroyed the referencing folder: count = %d", got)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM sync_jobs WHERE uid = 'sync-1'`); got != 1 {
		t.Fatalf("refused delete destroyed the referencing sync job: count = %d", got)
	}

	// 逐面解除,每清一面 blocker 少一条,清完删除通过(解除后通过)。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM shared_folders WHERE id = 'shf-1'`)
		return err
	}); err != nil {
		t.Fatalf("remove folder: %v", err)
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM sync_jobs WHERE uid = 'sync-1'`)
		return err
	}); err != nil {
		t.Fatalf("remove sync job: %v", err)
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM file_trash_policies WHERE folder_uid = 'shf-1'`)
		return err
	}); err != nil {
		t.Fatalf("disable trash policy: %v", err)
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE space_migrations SET outcome = 'FAILED' WHERE space_uid = ?`, space)
		return err
	}); err != nil {
		t.Fatalf("settle migration: %v", err)
	}
	blockers = readSpaceBlockers(t, db, space)
	if len(blockers) != 0 {
		t.Fatalf("blockers after resolve = %v, want empty", blockers)
	}
	if _, err := DeleteSpace(ctx, db, space, 1); err != nil {
		t.Fatalf("delete after resolve: %v", err)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM storage_spaces WHERE id = ?`, space); got != 0 {
		t.Fatalf("space row survived delete: count = %d", got)
	}
}

// TestSpaceDeleteBackupFace 是 backup_tasks 路径面的三段裁决:零任务行 =
// 可证明无引用;有锚逐行归类(锚下命中、锚外无关);有任务行而无锚 =
// 检查不完整阻塞(fail closed,§2)。
func TestSpaceDeleteBackupFace(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := uid26("spc-", "bkp1")
	seedGuardSpace(t, db, space, "vault", "")

	// 零任务行:无 blocker(缺席即证明)。
	blockers := readSpaceBlockers(t, db, space)
	if len(blockers) != 0 {
		t.Fatalf("no-task blockers = %v, want empty", blockers)
	}

	// 有锚 + 锚下任务:命中并点名 表.列 + 路径证据。
	seedGuardSpace(t, db, uid26("spc-", "bkp2"), "disk2", "/srv/spc-bkp2")
	seedGuardBackupTask(t, db, uid26("bkt-", "hits"), "nightly", "/srv/spc-bkp2/media")
	blockers = readSpaceBlockers(t, db, uid26("spc-", "bkp2"))
	if len(blockers) != 1 || !strings.Contains(blockers[0], "backup_tasks.source") ||
		!strings.Contains(blockers[0], uid26("bkt-", "hits")) {
		t.Fatalf("anchored backup blockers = %v, want one backup_tasks.source hit", blockers)
	}
	// 锚外任务不误伤别的空间(命中只属于挂载根下的空间)。
	other := uid26("spc-", "bkp3")
	seedGuardSpace(t, db, other, "disk3", "/srv/spc-bkp3")
	blockers = readSpaceBlockers(t, db, other)
	if len(blockers) != 0 {
		t.Fatalf("unrelated space blockers = %v, want empty", blockers)
	}

	// 无锚 + 有任务行:检查不完整,如实阻塞(不能把未匹配当成无引用)。
	anchorless := uid26("spc-", "bkp4")
	seedGuardSpace(t, db, anchorless, "disk4", "")
	blockers = readSpaceBlockers(t, db, anchorless)
	if len(blockers) != 1 || !strings.Contains(blockers[0], "backup_tasks.source") ||
		!strings.Contains(blockers[0], "incomplete") {
		t.Fatalf("anchorless blockers = %v, want the incomplete-check refusal", blockers)
	}
	// 删除同样被 typed 拒绝。
	if _, err := DeleteSpace(ctx, db, anchorless, 1); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("anchorless delete: err = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// TestSpaceDeleteCascadesOwnAttributes 钉级联边界:空间自己的属性行
// (space_bindings、SPACE 层限额/用量)随行清除;台账行(终态迁移、
// import 记录)保留——删除资源 ≠ 删除数据。
func TestSpaceDeleteCascadesOwnAttributes(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := uid26("spc-", "casc")
	seedGuardSpace(t, db, space, "tank", "/srv/tank")
	seedGuardQuota(t, db, space, 1024)
	seedGuardOpenMigration(t, db, 2, space, "FAILED") // 终态台账行

	if _, err := DeleteSpace(ctx, db, space, 1); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM space_bindings WHERE space_id = ?`, space); got != 0 {
		t.Fatalf("binding row survived the space: count = %d", got)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM quota_limits WHERE layer = 'SPACE' AND subject_uid = ?`, space); got != 0 {
		t.Fatalf("SPACE quota limit survived the space: count = %d", got)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM quota_usage WHERE layer = 'SPACE' AND subject_uid = ?`, space); got != 0 {
		t.Fatalf("SPACE quota usage survived the space: count = %d", got)
	}
	// 台账证据保留:终态迁移行与 import 记录不随空间行消失。
	if got := countGuardRows(t, db, `SELECT count(*) FROM space_migrations WHERE space_uid = ?`, space); got != 1 {
		t.Fatalf("terminal migration row must stay as ledger evidence: count = %d", got)
	}
}

// TestSpaceDeleteCAS 钉版本门:stale entity_version 的删除 typed
// RESOURCE_VERSION_CONFLICT 并携带当前版本;行不存在是 NOT_FOUND。
func TestSpaceDeleteCAS(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := uid26("spc-", "cas1")
	seedGuardSpace(t, db, space, "tank", "")

	_, err := DeleteSpace(ctx, db, space, 7)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale delete: err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if !strings.Contains(fmt.Sprint(err), "current 1") {
		t.Fatalf("conflict must carry the current version: %v", err)
	}
	if got := countGuardRows(t, db, `SELECT count(*) FROM storage_spaces WHERE id = ?`, space); got != 1 {
		t.Fatalf("stale delete mutated the row: count = %d", got)
	}
	missing := uid26("spc-", "miss")
	if _, err := DeleteSpace(ctx, db, missing, 1); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("delete missing: err = %v, want NOT_FOUND", err)
	}
}

// TestProviderInstanceDeletionBlockers 钉 Provider 后端场景:v005
// space_bindings.provider 列义「Provider 实例身份」——pin-* 命中逐行列
// 证据;后端族词('single-disk' 等)与 pin-* 形不可能相撞,零误报。
func TestProviderInstanceDeletionBlockers(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	instance := uid26("pin-", "ins")
	spaceA, spaceB := uid26("spc-", "insa"), uid26("spc-", "insb")
	seedGuardSpace(t, db, spaceA, "a", "")
	seedGuardSpace(t, db, spaceB, "b", "")

	// 无引用:空清单。
	blockers := readProviderBlockers(t, db, instance)
	if len(blockers) != 0 {
		t.Fatalf("no-binding blockers = %v, want empty", blockers)
	}

	// 两条绑定引用同一实例:逐行列证据(表.列 + 绑定 + 空间)。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO space_bindings (id, space_id, provider, fs_uuid, wwn, serial, path, created_at)
			 VALUES ('sbnd-a', ?, ?, 'uuid-a', '', '', '', ?)`, spaceA, instance, guardStamp)
		return err
	}); err != nil {
		t.Fatalf("seed binding a: %v", err)
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO space_bindings (id, space_id, provider, fs_uuid, wwn, serial, path, created_at)
			 VALUES ('sbnd-b', ?, ?, 'uuid-b', '', '', '', ?)`, spaceB, instance, guardStamp)
		return err
	}); err != nil {
		t.Fatalf("seed binding b: %v", err)
	}

	blockers = readProviderBlockers(t, db, instance)
	if len(blockers) != 2 {
		t.Fatalf("blockers = %v, want one per binding row", blockers)
	}
	for _, b := range blockers {
		if !strings.Contains(b, "space_bindings.provider") || !strings.Contains(b, instance) {
			t.Fatalf("blocker must name 表.列 and the instance: %q", b)
		}
	}
	if !strings.Contains(blockers[0], "sbnd-a") || !strings.Contains(blockers[1], "sbnd-b") {
		t.Fatalf("blockers must carry per-row evidence: %v", blockers)
	}

	// 后端族词不误报:家族词行不阻塞 pin-* 实例的删除。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO space_bindings (id, space_id, provider, fs_uuid, wwn, serial, path, created_at)
			 VALUES ('sbnd-family', 'spc-family', 'single-disk', 'uuid-family', '', '', '', ?)`, guardStamp)
		return err
	}); err != nil {
		// spc-family 未登记空间行也不影响本表插入(裸列引用,无外键)。
		t.Fatalf("seed family binding: %v", err)
	}
	blockers = readProviderBlockers(t, db, instance)
	if len(blockers) != 2 {
		t.Fatalf("family-word row must not hit a pin-* instance: %v", blockers)
	}
}
