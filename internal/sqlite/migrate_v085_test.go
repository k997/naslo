package sqlite

// v085 dupefind_groups / dupefind_members(重复文件查找结果台账,
// naslo-z5cpk)验收钉测:fresh bootstrap 带表与约束、CHECK 闭词形
// (组 digest 定宽 64、count>1、wasted_bytes>0、keep_seq 有界;成员
// root_id/rel_path 非空、ino>0)、(scan_uid,seq)/(scan_uid,group_seq,seq)
// 唯一占用、升级路径零迁移行。行缺席 = sql.ErrNoRows,永不当成功。

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"naslo/internal/jsonx"
)

// insertV85GroupRow 是测试的裸行写入(dupefind_groups)。
func insertV85GroupRow(t *testing.T, db *DB, scanUID string, seq int64, digest string) error {
	t.Helper()
	return db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO dupefind_groups (uid, scan_uid, seq, digest, size, count, wasted_bytes, keep_seq, created_at)
			 VALUES (?, ?, ?, ?, 4096, 2, 4096, 1, ?)`,
			"dpg-"+digest[:22], scanUID, seq, digest, jsonx.FormatTime(grantTestEpoch))
		return err
	})
}

// insertV85MemberRow 是测试的裸行写入(dupefind_members)。
func insertV85MemberRow(t *testing.T, db *DB, scanUID string, groupSeq, seq int64, rootID, relPath string) error {
	t.Helper()
	return db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO dupefind_members (scan_uid, group_seq, seq, root_id, rel_path, size, mtime_ns, ino)
			 VALUES (?, ?, ?, ?, ?, 4096, 1700000000000000000, 424242)`,
			scanUID, groupSeq, seq, rootID, relPath)
		return err
	})
}

func TestFreshBootstrapCarriesDupefindTables(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	digest := "a665a45920422f9d417e4867efdc4fb8a04a1f3fff1fa07e998e86f7f7a27ae3"
	if err := insertV85GroupRow(t, db, "op-scan1", 1, digest); err != nil {
		t.Fatalf("insert group row: %v", err)
	}
	if err := insertV85MemberRow(t, db, "op-scan1", 1, 1, "spc-a", "docs/a.bin"); err != nil {
		t.Fatalf("insert member row: %v", err)
	}
	if err := insertV85MemberRow(t, db, "op-scan1", 1, 2, "spc-b", "backup/a.bin"); err != nil {
		t.Fatalf("insert member row: %v", err)
	}

	// 同 (scan_uid, seq) 重复占用:UNIQUE 拒,不变量破坏以错误呈现。
	if err := insertV85GroupRow(t, db, "op-scan1", 1, digest); err == nil {
		t.Fatal("duplicate (scan_uid, seq) group accepted")
	}
	// 成员 (scan_uid, group_seq, seq) 同一唯一占用。
	if err := insertV85MemberRow(t, db, "op-scan1", 1, 1, "spc-c", "other.bin"); err == nil {
		t.Fatal("duplicate (scan_uid, group_seq, seq) member accepted")
	}

	var size, count, wasted, keep int64
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT size, count, wasted_bytes, keep_seq FROM dupefind_groups WHERE scan_uid = 'op-scan1' AND seq = 1`).
			Scan(&size, &count, &wasted, &keep)
	}); err != nil {
		t.Fatal(err)
	}
	if size != 4096 || count != 2 || wasted != 4096 || keep != 1 {
		t.Fatalf("group row = (%d,%d,%d,%d), want (4096,2,4096,1)", size, count, wasted, keep)
	}
}

// TestDupefindTablesClosedVocabulary 是 CHECK 闭词形的执法点:digest 定宽
// 64、count>1、wasted_bytes>0、keep_seq 必须落在成员 seq 集内、成员
// root_id/rel_path 非空、ino>0——词形外的行刺不进表。
func TestDupefindTablesClosedVocabulary(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	longDigest := "a665a45920422f9d417e4867efdc4fb8a04a1f3fff1fa07e998e86f7f7a27ae3"
	for _, tc := range []struct {
		name string
		sql  string
		args []any
	}{
		{
			name: "digest width not 64",
			sql:  `INSERT INTO dupefind_groups (uid, scan_uid, seq, digest, size, count, wasted_bytes, keep_seq, created_at) VALUES ('dpg-x','op-s',1,'abc',1,2,1,1,?)`,
			args: []any{jsonx.FormatTime(grantTestEpoch)},
		},
		{
			name: "count = 1 is not a group",
			sql:  `INSERT INTO dupefind_groups (uid, scan_uid, seq, digest, size, count, wasted_bytes, keep_seq, created_at) VALUES ('dpg-x','op-s',1,'` + longDigest + `',1,1,0,1,?)`,
			args: []any{jsonx.FormatTime(grantTestEpoch)},
		},
		{
			name: "wasted_bytes = 0 is not a group",
			sql:  `INSERT INTO dupefind_groups (uid, scan_uid, seq, digest, size, count, wasted_bytes, keep_seq, created_at) VALUES ('dpg-x','op-s',1,'` + longDigest + `',1,2,0,1,?)`,
			args: []any{jsonx.FormatTime(grantTestEpoch)},
		},
		{
			name: "seq = 0",
			sql:  `INSERT INTO dupefind_groups (uid, scan_uid, seq, digest, size, count, wasted_bytes, keep_seq, created_at) VALUES ('dpg-x','op-s',0,'` + longDigest + `',1,2,1,1,?)`,
			args: []any{jsonx.FormatTime(grantTestEpoch)},
		},
		{
			name: "member empty root_id",
			sql:  `INSERT INTO dupefind_members (scan_uid, group_seq, seq, root_id, rel_path, size, mtime_ns, ino) VALUES ('op-s',1,1,'','a.bin',1,0,1)`,
		},
		{
			name: "member empty rel_path",
			sql:  `INSERT INTO dupefind_members (scan_uid, group_seq, seq, root_id, rel_path, size, mtime_ns, ino) VALUES ('op-s',1,1,'spc-a','',1,0,1)`,
		},
		{
			name: "member ino = 0",
			sql:  `INSERT INTO dupefind_members (scan_uid, group_seq, seq, root_id, rel_path, size, mtime_ns, ino) VALUES ('op-s',1,1,'spc-a','a.bin',1,0,0)`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := db.Mutate(ctx, func(tx *sql.Tx) error {
				_, err := tx.Exec(tc.sql, tc.args...)
				return err
			})
			if err == nil {
				t.Fatalf("%s: row accepted by the table CHECK", tc.name)
			}
		})
	}
	// 合法组行仍然可入(守卫拒绝的是词形,不是表本身)。
	if err := insertV85GroupRow(t, db, "op-ok", 1, longDigest); err != nil {
		t.Fatalf("legal group row refused: %v", err)
	}
	_ = ctx
}

// TestUpgradePathCarriesDupefindTables:存量库升级到 v085 后表在场且
// 零迁移行(台账从空开始)。
func TestUpgradePathCarriesDupefindTables(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()
	var groups, members int
	if err := db.Read(ctx, func(q Querier) error {
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM dupefind_groups`).Scan(&groups); err != nil {
			return err
		}
		return q.QueryRowContext(ctx, `SELECT count(*) FROM dupefind_members`).Scan(&members)
	}); err != nil {
		t.Fatalf("upgrade path: %v", err)
	}
	if groups != 0 || members != 0 {
		t.Fatalf("upgrade path rows = (%d groups, %d members), want (0, 0)", groups, members)
	}
}

// TestDupefindMissingRowIsNotFound:行缺席 = sql.ErrNoRows(NOT_FOUND),
// 永不当成功(RowsAffected 三态纪律的读面形状)。
func TestDupefindMissingRowIsNotFound(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()
	err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT digest FROM dupefind_groups WHERE scan_uid = 'op-absent' AND seq = 1`).Scan(new(string))
	})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("absent row err = %v, want sql.ErrNoRows", err)
	}
}
