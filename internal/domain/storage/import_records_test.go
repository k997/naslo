package storage

// 导入记录与 Judge 落账验收测试(naslo-v3u):
//   - 正常落账:Judge 在单一写事务内消费完整快照,落 import_records +
//     storage_spaces(External/Unknown——导入≠纳管,不建绑定行)并把
//     意图 CAS 到 SETTLED(record_id 回填);
//   - fail closed:不完整快照(Complete=false)→ OBSERVATION_STALE,
//     零落行、意图留在 OPEN;快照路径与意图不符 → SCHEMA_INVALID;
//     设备身份形态非法 → SCHEMA_INVALID;空名 → SCHEMA_INVALID;
//   - 重复导入被挡:路径重复 → IMPORT_BLOCKED(ALREADY_IMPORTED);
//     同 (device, inode) 身份换路径 → IMPORT_BLOCKED
//     (IDENTITY_ALREADY_IMPORTED)——路径相同不证明同一对象,身份
//     相同必是同一对象(§3.2);
//   - 终态不可逆:对 SETTLED 意图二次 Judge → OPERATION_IN_PROGRESS;
//   - 属主清单升序去重落库、读回一致;时间戳定宽;空间名冲突
//     ALREADY_EXISTS(拒绝不落半行)。

import (
	"context"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

func completeSnapshot(path, device string, inode uint64) ImportSnapshot {
	return ImportSnapshot{
		Path: path, Device: device, Inode: inode,
		EntryCount: 10, TotalBytes: 5000,
		UIDs: []int{1000, 1001}, GIDs: []int{100},
		Complete: true,
	}
}

func TestJudgeImportSettlesIntent(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	intent := mustOpenIntent(t, db, "/mnt/data/tank")

	record, space, err := JudgeImport(ctx, db, intent.UID, "tank", completeSnapshot("/mnt/data/tank", "8:1", 42))
	if err != nil {
		t.Fatalf("judge: %v", err)
	}
	// 产品引用:空间行以 External/Unknown 起步——导入建立引用,不授予
	// 修改权(§4.1 发现≠导入≠管理;AdoptSpace 是唯一纳管入口)。
	if space.Management != ManagementExternal || space.Availability != AvailabilityUnknown {
		t.Fatalf("imported space: %+v, want External/Unknown", space)
	}
	if space.EntityVersion != 1 {
		t.Fatalf("imported space entity_version = %d, want 1", space.EntityVersion)
	}
	if record.Provider != "fslocal" || record.SpaceUID != space.UID {
		t.Fatalf("record: %+v", record)
	}
	if record.Path != "/mnt/data/tank" || record.Device != "8:1" || record.Inode != 42 {
		t.Fatalf("record facts: %+v", record)
	}
	if record.EntryCount != 10 || record.TotalBytes != 5000 {
		t.Fatalf("record counts: %+v", record)
	}
	// 意图结算:OPEN→SETTLED,record_id 回填(DDL CHECK 钉死配对)。
	gotIntent, err := GetImportIntent(ctx, db, intent.UID)
	if err != nil {
		t.Fatalf("get intent: %v", err)
	}
	if gotIntent.State != ImportStateSettled || gotIntent.RecordID != record.UID {
		t.Fatalf("settled intent: %+v", gotIntent)
	}
	// 读路径 round-trip。
	byPath, err := GetImportByPath(ctx, db, "/mnt/data/tank/")
	if err != nil {
		t.Fatalf("get by path: %v", err)
	}
	if byPath.UID != record.UID || byPath.UIDs == nil {
		t.Fatalf("get by path: %+v", byPath)
	}
	bySpace, err := GetImportBySpace(ctx, db, space.UID)
	if err != nil || bySpace.UID != record.UID {
		t.Fatalf("get by space: %+v err %v", bySpace, err)
	}
	// 导入不创建后端绑定:绑定属于纳管授权,不在本路径。
	if _, err := GetBinding(ctx, db, space.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("import created a binding: %v", err)
	}
	// created_at 定宽 30 字符。
	var created string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, `SELECT created_at FROM import_records WHERE id = ?`, record.UID).Scan(&created)
	}); err != nil {
		t.Fatalf("raw read: %v", err)
	}
	if _, err := jsonx.ParseTime(created); err != nil {
		t.Fatalf("record created_at %q not canonical: %v", created, err)
	}
}

func TestJudgeFailClosedOnIncompleteAndMismatch(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	intent := mustOpenIntent(t, db, "/mnt/data/tank")

	// 不完整盘点:扫描没走完就证明不了范围(OBSERVATION_STALE,重扫可
	// 重试);意图留在 OPEN,零落行。
	incomplete := completeSnapshot("/mnt/data/tank", "8:1", 42)
	incomplete.Complete = false
	if _, _, err := JudgeImport(ctx, db, intent.UID, "tank", incomplete); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("incomplete snapshot err = %v, want OBSERVATION_STALE", err)
	}
	// 快照路径≠意图路径:把别的目录的盘点落给本意图,拒绝。
	mismatch := completeSnapshot("/mnt/other", "8:1", 42)
	if _, _, err := JudgeImport(ctx, db, intent.UID, "tank", mismatch); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("path mismatch err = %v, want SCHEMA_INVALID", err)
	}
	// 设备身份形态非法(不是 major:minor)。
	badDevice := completeSnapshot("/mnt/data/tank", "/dev/sda1", 42)
	if _, _, err := JudgeImport(ctx, db, intent.UID, "tank", badDevice); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad device err = %v, want SCHEMA_INVALID", err)
	}
	// 空产品名。
	if _, _, err := JudgeImport(ctx, db, intent.UID, "  ", completeSnapshot("/mnt/data/tank", "8:1", 42)); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("blank name err = %v, want SCHEMA_INVALID", err)
	}
	// 所有拒绝都零落行:记录表为空,意图仍是 OPEN(可重扫后落账)。
	records, err := ListImportRecords(ctx, db)
	if err != nil {
		t.Fatalf("list records: %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("rejected judges left records: %+v", records)
	}
	gotIntent, err := GetImportIntent(ctx, db, intent.UID)
	if err != nil {
		t.Fatalf("get intent: %v", err)
	}
	if gotIntent.State != ImportStateOpen {
		t.Fatalf("intent state = %s, want OPEN after rejected judges", gotIntent.State)
	}
	// 意图不存在:NOT_FOUND(拒绝不建记录)。
	if _, _, err := JudgeImport(ctx, db, "imp-missing", "tank", completeSnapshot("/mnt/data/tank", "8:1", 42)); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown intent err = %v, want NOT_FOUND", err)
	}
	if n := countRows(t, db, "storage_spaces"); n != 0 {
		t.Fatalf("rejected judges created %d spaces, want 0", n)
	}
}

func TestDuplicateImportBlocked(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	// 第一次导入走完两段。
	intent := mustOpenIntent(t, db, "/mnt/data/tank")
	if _, _, err := JudgeImport(ctx, db, intent.UID, "tank", completeSnapshot("/mnt/data/tank", "8:1", 42)); err != nil {
		t.Fatalf("first judge: %v", err)
	}

	// 同路径二次导入:登记阶段就被挡(路径已有终态记录)。
	if _, err := OpenImportIntent(ctx, db, "fslocal", "/mnt/data/tank"); !errs.Is(err, CodeImportBlocked) {
		t.Fatalf("re-open same path err = %v, want IMPORT_BLOCKED", err)
	}
	// 同身份换路径:同一目录(同 device+inode)从新路径出现仍是同一
	// 对象——登记成功(登记只钉路径),Judge 落账时被身份唯一键挡住。
	alias := mustOpenIntent(t, db, "/mnt/tank-alias")
	_, _, err := JudgeImport(ctx, db, alias.UID, "tank-alias", completeSnapshot("/mnt/tank-alias", "8:1", 42))
	if !errs.Is(err, CodeImportBlocked) {
		t.Fatalf("identity-collision judge err = %v, want IMPORT_BLOCKED", err)
	}
	var e *errs.Error
	if !asTyped(err, &e) || e.Details["reason"] != ReasonIdentityAlreadyImported {
		t.Fatalf("identity collision reason = %v, want IDENTITY_ALREADY_IMPORTED", err)
	}
	// 被挡的尝试零落行:一条记录、意图留在 OPEN(Provider 层会代为
	// Abandon;domain 层如实保留在途意图)。
	records, _ := ListImportRecords(ctx, db)
	if len(records) != 1 {
		t.Fatalf("blocked import left records: %+v", records)
	}
	if ai, err := GetImportIntent(ctx, db, alias.UID); err != nil || ai.State != ImportStateOpen {
		t.Fatalf("blocked alias intent: %+v err %v, want OPEN", ai, err)
	}
	// 清理 alias 后,用新身份(真·新目录)导入新路径成功。
	if _, err := AbandonImportIntent(ctx, db, alias.UID); err != nil {
		t.Fatalf("abandon alias: %v", err)
	}
	second := mustOpenIntent(t, db, "/mnt/data/media")
	rec2, _, err := JudgeImport(ctx, db, second.UID, "media", completeSnapshot("/mnt/data/media", "8:2", 99))
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	if rec2.EntryCount != 10 {
		t.Fatalf("second record: %+v", rec2)
	}
	records, _ = ListImportRecords(ctx, db)
	if len(records) != 2 {
		t.Fatalf("records = %d, want 2", len(records))
	}
}

func TestJudgeTwiceBlocked(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	intent := mustOpenIntent(t, db, "/mnt/data/tank")
	rec, _, err := JudgeImport(ctx, db, intent.UID, "tank", completeSnapshot("/mnt/data/tank", "8:1", 42))
	if err != nil {
		t.Fatalf("judge: %v", err)
	}
	// 终态不可逆:对 SETTLED 意图的第二次 Judge 是 lifecycle 冲突,
	// 不产生第二条记录。
	if _, _, err := JudgeImport(ctx, db, intent.UID, "tank2", completeSnapshot("/mnt/data/tank", "8:1", 42)); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("second judge err = %v, want OPERATION_IN_PROGRESS", err)
	}
	records, _ := ListImportRecords(ctx, db)
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	// 产品名冲突:名字空间 UNIQUE,重名拒绝(typed ALREADY_EXISTS),
	// 意图留在 OPEN 不烧掉。
	other := mustOpenIntent(t, db, "/mnt/data/second")
	if _, _, err := JudgeImport(ctx, db, other.UID, "tank", completeSnapshot("/mnt/data/second", "8:1", 77)); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate name err = %v, want ALREADY_EXISTS", err)
	}
	if oi, err := GetImportIntent(ctx, db, other.UID); err != nil || oi.State != ImportStateOpen {
		t.Fatalf("intent after name collision: %+v err %v, want OPEN", oi, err)
	}
	if oi, err := GetImportIntent(ctx, db, intent.UID); err != nil || oi.RecordID != rec.UID {
		t.Fatalf("settled intent disturbed: %+v err %v", oi, err)
	}
}

func TestInventoryCanonicalization(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	intent := mustOpenIntent(t, db, "/mnt/data/tank")

	snap := ImportSnapshot{
		Path: "/mnt/data/tank", Device: "8:1", Inode: 42,
		EntryCount: 5, TotalBytes: 12,
		UIDs: []int{1001, 1000, 1001, 0}, GIDs: []int{100, 100, 0},
		Complete: true,
	}
	rec, _, err := JudgeImport(ctx, db, intent.UID, "tank", snap)
	if err != nil {
		t.Fatalf("judge: %v", err)
	}
	// 落库前升序去重(陈述形态确定;0 是合法 root 属主)。
	if want := []int{0, 1000, 1001}; !equalInts(rec.UIDs, want) {
		t.Fatalf("uids = %v, want %v", rec.UIDs, want)
	}
	if want := []int{0, 100}; !equalInts(rec.GIDs, want) {
		t.Fatalf("gids = %v, want %v", rec.GIDs, want)
	}
	// 存储形态:逗号分隔定宽文本(空清单=空串,不是 "0")。
	var uidInv, gidInv string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT uid_inventory, gid_inventory FROM import_records WHERE id = ?`, rec.UID).
			Scan(&uidInv, &gidInv)
	}); err != nil {
		t.Fatalf("raw read: %v", err)
	}
	if uidInv != "0,1000,1001" || gidInv != "0,100" {
		t.Fatalf("inventory columns = %q / %q, want canonical joined form", uidInv, gidInv)
	}
	// 空清单落空串、读回 nil。
	emptyIntent := mustOpenIntent(t, db, "/mnt/data/empty")
	emptySnap := completeSnapshot("/mnt/data/empty", "8:1", 43)
	emptySnap.UIDs, emptySnap.GIDs = nil, nil
	emptyRec, _, err := JudgeImport(ctx, db, emptyIntent.UID, "empty", emptySnap)
	if err != nil {
		t.Fatalf("empty inventory judge: %v", err)
	}
	if len(emptyRec.UIDs) != 0 || len(emptyRec.GIDs) != 0 {
		t.Fatalf("empty inventories: %+v", emptyRec)
	}
}

func countRows(t *testing.T, db ControlDB, table string) int {
	t.Helper()
	var n int
	// 表名来自测试白名单(固定字面量),不受外部输入影响。
	allowed := map[string]bool{"storage_spaces": true, "import_records": true, "import_intents": true}
	if !allowed[table] {
		t.Fatalf("countRows: table %q not allowed", table)
	}
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM `+table).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
