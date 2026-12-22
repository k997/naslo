package sqlite

// v053(根寻址补列)钉测(naslo-7lnn):oivm.3(6781a38)原地修订了已应用
// 的 v011/v014/v018,存量库越过这三版永不重跑,缺列使 opdb 查询在 prepare
// 阶段报 "no such column"(nas-a 实库 boot upload reconcile crash 循环)。
// 本文件以 v052 链前缀构造「旧形状存量库」fixture——回退后的 v011/v014/
// v018 恰是存量库实际应用过的原形——种子行按旧列集(staging_dev/ino 形状、
// 无任何 root 列)落库,再升级到生产链尾,钉死:
//  1. 补列存在、存量行回填 ''(「先于根寻址」哨兵);
//  2. 启动清点工作集查询(UploadSessionsWithIntent)与批台账/回收站查询在
//     升级后的存量库上逐条可执行——修前同一 fixture 在 prepare 阶段即报
//     "no such column"(该错误与行数无关),这是 crash 循环的直接反证;
//  3. fresh bootstrap(回退 v014 + v053 ALTER)不撞 duplicate column,
//     写入/读取面带根值正常往返——两条升级线收敛到同一可用形状。

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// v053TestEpoch 是种子行的定宽 UTC 时刻(时间戳格式纪律:30 字符定宽)。
var v053TestEpoch = time.Date(2026, 10, 11, 8, 0, 0, 0, time.UTC)

// seedStockUploadSessions 逐旧列集插入两条传输会话(oivm.3 之前的世界:
// 无 root_id,staging 以 dev/ino 记锚):
//   - ACTIVE + publish_intent=1:发布窗口行——boot reconcile 的工作集,
//     nas-a crash 循环里正在飞过的那类行;
//   - PENDING + publish_intent=0:普通开路会话——GC sweep 的工作集。
func seedStockUploadSessions(t *testing.T, db *DB) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			`INSERT INTO upload_sessions (
				uid, principal, dest_rel, total_size, declared_digest, state,
				next_offset, staging_rel, staging_dev, staging_ino,
				reserved_bytes, publish_intent, target_dev, target_ino,
				last_code, last_reason, revision, created_at, updated_at
			) VALUES (
				'upl-stockrow00000000000001', 'usr-admin', 'docs/notes.txt', 128,
				'`+strings.Repeat("a", 64)+`', 'ACTIVE',
				128, 'upl-stockrow00000000000001', 2049, 4711,
				128, 1, 0, 0,
				'', '', 3, ?, ?)`,
			jsonx.FormatTime(v053TestEpoch), jsonx.FormatTime(v053TestEpoch)); err != nil {
			return err
		}
		_, err := tx.Exec(
			`INSERT INTO upload_sessions (
				uid, principal, dest_rel, total_size, declared_digest, state,
				next_offset, staging_rel, staging_dev, staging_ino,
				reserved_bytes, publish_intent, target_dev, target_ino,
				last_code, last_reason, revision, created_at, updated_at
			) VALUES (
				'upl-stockold00000000000001', 'usr-admin', 'docs/other.txt', 64,
				'`+strings.Repeat("e", 64)+`', 'PENDING',
				0, '', 0, 0,
				0, 0, 0, 0,
				'', '', 1, ?, ?)`,
			jsonx.FormatTime(v053TestEpoch), jsonx.FormatTime(v053TestEpoch))
		return err
	})
	if err != nil {
		t.Fatalf("seed stock upload sessions: %v", err)
	}
}

// seedStockBatchItem 逐旧列集插入一条 DONE 批证据行(无 src_root/dst_root;
// delete 形状:dst_rel = ”,旧表级 CHECK 只谈 dst_rel)。
func seedStockBatchItem(t *testing.T, db *DB) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO file_op_items (
				batch_uid, seq, op_kind, principal, src_rel, dst_rel, state,
				src_dev, src_ino, src_mtime_ns, src_size, digest,
				staging_dir, staging_file, dest_dev, dest_ino,
				error_code, error_reason, updated_at
			) VALUES (
				'opb-stock00000000000000001', 1, 'files.delete', 'usr-admin',
				'docs/old.txt', '', 'DONE',
				2049, 42, 0, 0,
				'`+strings.Repeat("b", 64)+`',
				'', '', 0, 0,
				'', '', ?)`,
			jsonx.FormatTime(v053TestEpoch))
		return err
	})
	if err != nil {
		t.Fatalf("seed stock batch item: %v", err)
	}
}

// seedStockTrashItem 逐旧列集插入一条 ACTIVE 回收站行(无 root_id;origin
// 锚在旧世界只有 (folder_uid, original_rel);未决判定住 error_code)。
func seedStockTrashItem(t *testing.T, db *DB) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO file_trash_items (
				uid, folder_uid, principal, original_rel,
				slot_name, slot_ino, object_name, object_dev, object_ino,
				object_mtime_ns, object_size, deleted_at, retention_until,
				state, purge_uid, error_code, error_reason, updated_at
			) VALUES (
				'tr-stockrow0000000000001', 'shf-0000000000000000000001', 'usr-admin',
				'docs/gone.txt',
				'tr-stockrow0000000000001', 4712, 'entry', 2049, 43,
				0, 64, ?, ?,
				'ACTIVE', '', 'COMMIT_UNCERTAIN', 'recovery pending', ?)`,
			jsonx.FormatTime(v053TestEpoch), jsonx.FormatTime(v053TestEpoch),
			jsonx.FormatTime(v053TestEpoch))
		return err
	})
	if err != nil {
		t.Fatalf("seed stock trash item: %v", err)
	}
}

// stockDatabaseAtV52 构造旧形状存量库:v052 链前缀 bootstrap(回退后的
// v011/v014/v018 与存量库实跑的原形逐字一致),落三张表的旧行,收尾关闭。
func stockDatabaseAtV52(t *testing.T, path string) {
	t.Helper()
	restore := withChain(t, chainPrefix(t, 52))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	seedStockUploadSessions(t, db)
	seedStockBatchItem(t, db)
	seedStockTrashItem(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restore()
}

// TestUpgradeStockDatabaseAddsRootColumns:旧形状存量库升级到链尾后,三个
// root 列存在且存量行回填 ”(「先于根寻址」哨兵,不虚构 spc-* 根)。
func TestUpgradeStockDatabaseAddsRootColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	stockDatabaseAtV52(t, path)

	db := mustOpen(t, Config{Path: path})
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	var version int64
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("upgraded schema_version = %d, want %d", version, CurrentSchemaVersion())
	}

	// 回填读回:三列全部落地且值为 ''(写后必观察,读实际状态)。
	var uploadRoot, itemSrcRoot, itemDstRoot, trashRoot string
	if err := db.Read(ctx, func(q Querier) error {
		err := q.QueryRowContext(ctx,
			"SELECT root_id FROM upload_sessions WHERE uid = 'upl-stockrow00000000000001'").Scan(&uploadRoot)
		if err != nil {
			return err
		}
		if err := q.QueryRowContext(ctx,
			"SELECT src_root, dst_root FROM file_op_items WHERE batch_uid = 'opb-stock00000000000000001' AND seq = 1").
			Scan(&itemSrcRoot, &itemDstRoot); err != nil {
			return err
		}
		return q.QueryRowContext(ctx,
			"SELECT root_id FROM file_trash_items WHERE uid = 'tr-stockrow0000000000001'").Scan(&trashRoot)
	}); err != nil {
		t.Fatalf("read backfilled root columns: %v", err)
	}
	if uploadRoot != "" || itemSrcRoot != "" || itemDstRoot != "" || trashRoot != "" {
		t.Fatalf("backfill = upload %q src %q dst %q trash %q, want all '' (先于根寻址的哨兵)",
			uploadRoot, itemSrcRoot, itemDstRoot, trashRoot)
	}

	// 旧列不动:旧行的既有事实逐字保留(迁移不改写历史)。
	var destRel, stagingRel string
	var stagingDev, stagingIno int64
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT dest_rel, staging_rel, staging_dev, staging_ino FROM upload_sessions WHERE uid = 'upl-stockrow00000000000001'").
			Scan(&destRel, &stagingRel, &stagingDev, &stagingIno)
	}); err != nil {
		t.Fatal(err)
	}
	if destRel != "docs/notes.txt" || stagingRel != "upl-stockrow00000000000001" || stagingDev != 2049 || stagingIno != 4711 {
		t.Fatalf("stock row columns drifted: %q %q %d %d", destRel, stagingRel, stagingDev, stagingIno)
	}
}

// TestStockDatabaseReconcileQueriesExecute:升级后存量库上,boot 清点与
// 台账的 root 列查询逐条执行成功。修前这些查询在同一 fixture 上于 prepare
// 阶段即报 "no such column"(prepare 错误与行数无关,存量库无论有没有
// 发布窗口行都 crash)——本测试是 crash 循环的直接反证。
func TestStockDatabaseReconcileQueriesExecute(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock-queries.db")
	stockDatabaseAtV52(t, path)

	db := mustOpen(t, Config{Path: path})
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	err := db.Read(ctx, func(q Querier) error {
		ro := opdb.New(ReadOnly{Querier: q})
		// boot upload reconcile 的工作集查询(wiring.go Start):
		// 发布窗口旧行(publish_intent=1,root_id='')必须能列出——域层
		// 随后按「根不可寻址 → OPERATION_UNCERTAIN 标注」消化,绝不 crash。
		sessions, err := ro.UploadSessionsWithIntent(ctx)
		if err != nil {
			return err
		}
		if len(sessions) != 1 || sessions[0].Uid != "upl-stockrow00000000000001" {
			t.Fatalf("publish-window sessions = %+v, want the seeded intent row", sessions)
		}
		if sessions[0].RootID != "" {
			t.Fatalf("reconcile view RootID = %q, want '' sentinel", sessions[0].RootID)
		}
		// 上传 GC sweep 的工作集查询:开路旧行按更新时间正常列出。
		stale, err := ro.UploadStaleOpenSessions(ctx, jsonx.FormatTime(v053TestEpoch.Add(time.Minute)))
		if err != nil {
			return err
		}
		if len(stale) != 1 || stale[0].Uid != "upl-stockold00000000000001" {
			t.Fatalf("stale open sessions = %+v, want the seeded pending row", stale)
		}
		// 回收站 boot 恢复(ListTrashByState)与 origin 锚寻址
		// (ListTrashByPath)——修前同为 "no such column: root_id"。
		byState, err := ro.ListTrashByState(ctx, "ACTIVE")
		if err != nil {
			return err
		}
		if len(byState) != 1 {
			t.Fatalf("trash rows by state = %d, want 1", len(byState))
		}
		byPath, err := ro.ListTrashByPath(ctx, opdb.ListTrashByPathParams{
			FolderUid:   "shf-0000000000000000000001",
			RootID:      "",
			OriginalRel: "docs/gone.txt",
		})
		if err != nil {
			return err
		}
		if len(byPath) != 1 {
			t.Fatalf("trash rows by path = %d, want 1 (origin 锚 = ('' 哨兵, rel))", len(byPath))
		}
		// 批台账读面(操作恢复/执行器重读)。
		item, err := ro.GetFileOpItem(ctx, opdb.GetFileOpItemParams{
			BatchUid: "opb-stock00000000000000001", Seq: 1,
		})
		if err != nil {
			return err
		}
		if item.SrcRoot != "" || item.DstRoot != "" || item.State != "DONE" {
			t.Fatalf("stock batch item = %+v, want DONE with '' root sentinels", item)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("stock-database root-column queries must execute after upgrade: %v", err)
	}
}

// TestFreshBootstrapCarriesRootColumns:fresh 库(回退后的 v011/v014/v018
// 原形 + v053 ALTER)不撞 duplicate column——oivm.3 之后 bootstrap 的库
// 升级到含本迁移的版本是保命前提——且写入/读取面带根值正常往返。
func TestFreshBootstrapCarriesRootColumns(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	var version int64
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("fresh schema_version = %d, want %d", version, CurrentSchemaVersion())
	}

	// 带根写入(UploadInsertSession/InsertFileOpItem 引用全部新列)。
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		if _, err := q.UploadInsertSession(ctx, opdb.UploadInsertSessionParams{
			Uid:            "upl-freshrow00000000000001",
			Principal:      "usr-admin",
			RootID:         "spc-freshroot0000000001",
			DestRel:        "docs/new.txt",
			TotalSize:      16,
			DeclaredDigest: strings.Repeat("c", 64),
			StagingDev:     1,
			StagingIno:     2,
			ReservedBytes:  16,
			CreatedAt:      jsonx.FormatTime(v053TestEpoch),
			UpdatedAt:      jsonx.FormatTime(v053TestEpoch),
		}); err != nil {
			return err
		}
		_, err := q.InsertFileOpItem(ctx, opdb.InsertFileOpItemParams{
			BatchUid:  "opb-fresh0000000000000001",
			Seq:       1,
			OpKind:    "files.copy",
			Principal: "usr-admin",
			SrcRel:    "docs/a.txt",
			DstRel:    "docs/b.txt",
			SrcRoot:   "spc-freshroot0000000001",
			DstRoot:   "spc-freshroot0000000002",
			State:     "PENDING",
			Digest:    strings.Repeat("d", 64),
			UpdatedAt: jsonx.FormatTime(v053TestEpoch),
		})
		return err
	})
	if err != nil {
		t.Fatalf("root-column writes on a fresh database: %v", err)
	}

	// 读回:根值逐字往返(列由 v053 ALTER 提供,扫描按列名)。
	var rootID string
	if err := db.Read(ctx, func(q Querier) error {
		session, err := opdb.New(ReadOnly{Querier: q}).UploadGetSession(ctx, "upl-freshrow00000000000001")
		if err != nil {
			return err
		}
		rootID = session.RootID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if rootID != "spc-freshroot0000000001" {
		t.Fatalf("fresh write/readback RootID = %q, want spc-freshroot0000000001", rootID)
	}
}
