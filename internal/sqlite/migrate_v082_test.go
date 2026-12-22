package sqlite

// v082(identity_protocol_credentials.protocol 词汇扩展 SFTP)三路径钉测
// (naslo-rfi4y;v037 同款形状):fresh bootstrap 带扩后的 CHECK、v081 时代
// 的库升级到链尾时既有 SMB 行字节零变化(只扩词形,不改既有行)、升级后
// SFTP 词形可写而词表外词形仍拒——约束是迁移的产物,坏了就是迁移坏了。

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/jsonx"
)

// protocolCredentialTestEpoch 是种子行的定宽 UTC 时刻(30 字符定宽纪律)。
var protocolCredentialTestEpoch = time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)

// insertProtocolCredential 是测试的记账原语(直刺表 CHECK)。
func insertProtocolCredential(t *testing.T, db *DB, uid, protocol string) error {
	t.Helper()
	return db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO identity_protocol_credentials (principal_uid, protocol, created_at, updated_at)
			 VALUES (?, ?, ?, ?)`,
			uid, protocol, jsonx.FormatTime(protocolCredentialTestEpoch), jsonx.FormatTime(protocolCredentialTestEpoch))
		return err
	})
}

// TestV082FreshBootstrapCarriesSFTPVocabulary:fresh 库的 CHECK 接受 SMB
// 与 SFTP,词表外词形仍进不了库。
func TestV082FreshBootstrapCarriesSFTPVocabulary(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	if err := insertProtocolCredential(t, db, "pro-smb000000000001", "SMB"); err != nil {
		t.Fatalf("insert SMB supply fact: %v", err)
	}
	if err := insertProtocolCredential(t, db, "pro-sftp00000000001", "SFTP"); err != nil {
		t.Fatalf("insert SFTP supply fact: %v (the v082 CHECK must admit SFTP)", err)
	}
	if err := insertProtocolCredential(t, db, "pro-webdav0000000001", "WEBDAV"); err == nil {
		t.Fatal("out-of-vocabulary protocol accepted by the table CHECK")
	}
	var n int
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(), `SELECT count(*) FROM identity_protocol_credentials`).Scan(&n)
	}); err != nil || n != 2 {
		t.Fatalf("supply fact rows = %d err=%v, want exactly the two admitted rows", n, err)
	}
}

// TestUpgradeToV082KeepsSMBRowsVerbatim:v081 时代的库(带一条 SMB 供给事
// 实行)经生产链升级到链尾——既有行逐列原样(时间戳都不动),SFTP 词形随
// 新 CHECK 打开。只扩不改的升级纪律在真实重建路径上直刺。
func TestUpgradeToV082KeepsSMBRowsVerbatim(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, chainPrefix(t, 81))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	if err := insertProtocolCredential(t, db, "pro-era0000000000001", "SMB"); err != nil {
		t.Fatalf("insert SMB supply fact at the v081 era: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restore()

	db2 := mustOpen(t, Config{Path: path})
	defer func() { _ = db2.Close() }()
	ctx := context.Background()
	var rows []struct {
		PrincipalUID string
		Protocol     string
		CreatedAt    string
		UpdatedAt    string
	}
	if err := db2.Read(ctx, func(q Querier) error {
		rws, err := q.QueryContext(ctx,
			`SELECT principal_uid, protocol, created_at, updated_at FROM identity_protocol_credentials`)
		if err != nil {
			return err
		}
		defer rws.Close()
		for rws.Next() {
			var row struct {
				PrincipalUID string
				Protocol     string
				CreatedAt    string
				UpdatedAt    string
			}
			if err := rws.Scan(&row.PrincipalUID, &row.Protocol, &row.CreatedAt, &row.UpdatedAt); err != nil {
				return err
			}
			rows = append(rows, row)
		}
		return rws.Err()
	}); err != nil {
		t.Fatalf("read supply facts after upgrade: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("supply fact rows after upgrade = %+v, want exactly the era row", rows)
	}
	want := struct{ PrincipalUID, Protocol, CreatedAt, UpdatedAt string }{
		"pro-era0000000000001", "SMB",
		jsonx.FormatTime(protocolCredentialTestEpoch), jsonx.FormatTime(protocolCredentialTestEpoch),
	}
	got := rows[0]
	if got.PrincipalUID != want.PrincipalUID || got.Protocol != want.Protocol ||
		got.CreatedAt != want.CreatedAt || got.UpdatedAt != want.UpdatedAt {
		t.Fatalf("era row after upgrade = %+v, want byte-verbatim %+v (只扩词形,不改既有行)", got, want)
	}
	// 升级后的库接受 SFTP 词形。
	if err := insertProtocolCredential(t, db2, "pro-era0000000000002", "SFTP"); err != nil {
		t.Fatalf("upgraded database must admit the SFTP vocabulary: %v", err)
	}
}
