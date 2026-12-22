package sqlite

// v084(apps 接管两列 + audit 词汇扩展)三路径钉测(naslo-q8s4p;v083
// 同族形状):fresh bootstrap 带列与约束、存量库升级无损搬迁、audit 新词
// 两方向钉死。management 的二值 CHECK('' 与 'TakenOver')是词表裁决的
// DDL 层执法点——词形外的值刺不进表。

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"naslo/internal/jsonx"
)

// insertV84AppRow 是测试的裸行写入(apps 表,含 v084 两列)。
func insertV84AppRow(t *testing.T, db *DB, id, kind, composeProject, management string) error {
	t.Helper()
	return db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO apps (id, name, kind, status, compose_path, compose_fingerprint,
			    compose_project, management, data_dir, custom_data_dir, data_destroyed_at,
			    entity_version, created_at, updated_at)
			 VALUES (?, ?, ?, 'Active', '/srv/x.yaml', '', ?, ?, '', 0, '', 1, ?, ?)`,
			id, id, kind, composeProject, management,
			jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
		return err
	})
}

// TestFreshBootstrapCarriesAppTakeoverColumns:fresh 库的 apps 行带
// compose_project 与 management,management 词表封闭(TakenOver 之外的
// 一切非默认词被 CHECK 拒);默认值 ” 保持存量语义(未接管)。
func TestFreshBootstrapCarriesAppTakeoverColumns(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	if err := insertV84AppRow(t, db, "app-a", "ExternalCompose", "tunnelproj", ""); err != nil {
		t.Fatalf("insert un-taken-over row: %v", err)
	}
	if err := insertV84AppRow(t, db, "app-b", "ExternalCompose", "userstack", "TakenOver"); err != nil {
		t.Fatalf("insert taken-over row: %v", err)
	}
	// management CHECK:词形外的值一律拒(空串=未接管是唯一默认词)。
	for _, bad := range []string{"ReadOnly", "takenover", "Managed", "TAKENOVER"} {
		if err := insertV84AppRow(t, db, "app-"+bad, "ExternalCompose", "p", bad); err == nil {
			t.Fatalf("management %q accepted by the table CHECK", bad)
		}
	}
	var project, management string
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT compose_project, management FROM apps WHERE id = 'app-b'`).Scan(&project, &management)
	}); err != nil {
		t.Fatal(err)
	}
	if project != "userstack" || management != "TakenOver" {
		t.Fatalf("taken-over row = (%q, %q), want (userstack, TakenOver)", project, management)
	}
}

// TestUpgradeCarriesAppTakeoverColumns:存量库(v83 前缀)升级到链尾,
// 既有 apps 行与 audit 行无损搬迁,新列以默认值落地(升级不改变任何实例
// 的管理命运——接管永远是显式用户动作);audit 新词升级后可写。
func TestUpgradeCarriesAppTakeoverColumns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, chainPrefix(t, 83))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO apps (id, name, kind, status, compose_path, compose_fingerprint,
			    data_dir, custom_data_dir, data_destroyed_at, entity_version, created_at, updated_at)
			 VALUES ('app-pre', 'pre', 'ExternalCompose', 'Active', '/srv/user.yaml', '', '', 0, '', 1, ?, ?)`,
			jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
		return err
	}); err != nil {
		t.Fatalf("seed pre-upgrade app row: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restore()

	db = mustOpen(t, Config{Path: path, Bootstrap: false})
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	var project, management string
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT compose_project, management FROM apps WHERE id = 'app-pre'`).Scan(&project, &management)
	}); err != nil {
		t.Fatal(err)
	}
	if project != "" || management != "" {
		t.Fatalf("upgraded row = (%q, %q), want the default '' pair", project, management)
	}
	// 升级后 audit 新词可写(CHECK 扩词生效)。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-v84', ?, 'API', NULL, 'app.compose.takeover', 'OK', 'app-pre', '{}', ?)`,
			jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
		return err
	}); err != nil {
		t.Fatalf("post-upgrade audit write with the takeover word: %v", err)
	}
}
