package sqlite

// v046(user_preferences.theme 形状校验)钉测(用户 2026-10-09 指示,
// bd naslo-2fsu,qna/07 §J):fresh bootstrap 带新形状 CHECK、v45 库升级
// 到链尾(表重建,v045 行逐列搬运)、形状边界双向钉死——目录外合法 id
// (ocean-dark/单字符/32 字符)可入库,空串/大写/含空格/下划线/
// 数字或连字符开头/33 字符越界被 CHECK 拒绝。SQLite 无内建正则,形状
// 语义只能对真实驱动实测钉死(原则:后端行为差异实机钉死)。
// 注:'system' 曾在此钉为「形状合法可入库」;v047(naslo-yzw3)把它定为
// 永久保留词(architecture.md §11.1 无系统跟随),它移入 v047 钉测的
// 拒绝集,本文件只保留形状边界的归属。

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/jsonx"
)

// v046TestEpoch 是种子行的定宽 UTC 时刻(时间戳格式纪律:30 字符定宽)。
var v046TestEpoch = time.Date(2026, 10, 9, 8, 0, 0, 0, time.UTC)

func v046SeedPrefs(t *testing.T, db *DB, principal, locale, theme string, shortcuts bool) {
	t.Helper()
	short := 0
	if shortcuts {
		short = 1
	}
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO user_preferences (principal, locale, theme, shortcuts_enabled, updated_at)
			 VALUES (?, ?, ?, ?, ?)`,
			principal, locale, theme, short, jsonx.FormatTime(v046TestEpoch))
		return err
	})
	if err != nil {
		t.Fatalf("seed prefs %s (theme %q): %v", principal, theme, err)
	}
}

// TestFreshBootstrapCarriesThemeIDShape:fresh 库的 user_preferences 接受
// 目录外合法形状 id(theme registry 在前端,transport/schema 只看形状),
// 形状越界被 CHECK 拒绝;nas_meta 钉在链尾。
func TestFreshBootstrapCarriesThemeIDShape(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	var version int64
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("schema_version = %d, want %d", version, CurrentSchemaVersion())
	}

	// 合法形状:内置 light/dark、目录外 id(ocean-dark)、单字符、
	// 尾部连字符、恰 32 字符(形状上限内)。'system' 自 v047 起是保留词,
	// 拒绝集归 migrate_v047_test.go。
	accepted := []string{"light", "dark", "ocean-dark", "a", "a-9-", strings.Repeat("a", 32)}
	for i, theme := range accepted {
		v046SeedPrefs(t, db, fmt.Sprintf("usr-%02d", i), "en", theme, true)
	}
	// 目录外合法 id 全链路可存储可读回(ocean-dark 为代表)。
	var stored string
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT theme FROM user_preferences WHERE principal = 'usr-02'`).Scan(&stored)
	}); err != nil {
		t.Fatal(err)
	}
	if stored != "ocean-dark" {
		t.Fatalf("stored theme = %q, want ocean-dark (目录外合法 id 必须可存储)", stored)
	}

	// 形状越界:空串、大写、含空格、下划线、数字开头、连字符开头、
	// 33 字符(超 32 上限)。库是第一道也是唯一一道静态门。
	for _, bad := range []string{"", "LIGHT", "Light", "has space", "abc_def", "1abc", "-abc", strings.Repeat("a", 33)} {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(
				`INSERT INTO user_preferences (principal, locale, theme, shortcuts_enabled, updated_at)
				 VALUES ('usr-bad', 'en', ?, 1, ?)`, bad, jsonx.FormatTime(v046TestEpoch))
			return err
		})
		if err == nil {
			t.Fatalf("out-of-shape theme %q accepted by the table CHECK", bad)
		}
	}
	var n int
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM user_preferences WHERE principal = 'usr-bad'`).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("rejected theme rows landed = %d, want 0", n)
	}
}

// TestUpgradeToThemeIDShapePreservesRows:v45 时代的库(两行偏好)经生产
// 链升级到 v46:既有行逐列不动;新形状 CHECK 在升级后的库上活着——
// 目录外合法 id 可写、越界形状仍被拒,且拒绝路径不污染既有行。
func TestUpgradeToThemeIDShapePreservesRows(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, chainPrefix(t, 45))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	v046SeedPrefs(t, db, "usr-admin", "zh", "dark", false)
	v046SeedPrefs(t, db, "usr-guest", "en", "light", true)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restore()

	db2 := mustOpen(t, Config{Path: path})
	defer func() { _ = db2.Close() }()
	ctx := context.Background()
	var version int64
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("upgraded schema_version = %d, want %d", version, CurrentSchemaVersion())
	}
	// v045 行逐列不动(表重建不丢数据、不改写历史)。
	var theme string
	var short int
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT theme, shortcuts_enabled FROM user_preferences WHERE principal = 'usr-admin'`).Scan(&theme, &short)
	}); err != nil {
		t.Fatalf("upgraded database lost the seeded row: %v", err)
	}
	if theme != "dark" || short != 0 {
		t.Fatalf("seeded row = %s/%d, want dark/0 (升级不改写历史)", theme, short)
	}
	// 新形状在升级后的库上可用:目录外合法 id 可写。
	v046SeedPrefs(t, db2, "usr-new", "en", "ocean-dark", true)
	// 新 CHECK 在升级后的库上活着:越界形状仍被拒。
	for _, bad := range []string{"", "has space", strings.Repeat("a", 33)} {
		err := db2.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(`UPDATE user_preferences SET theme = ? WHERE principal = 'usr-admin'`, bad)
			return err
		})
		if err == nil {
			t.Fatalf("out-of-shape theme %q accepted after upgrade", bad)
		}
	}
	// 写后必观察:被拒的 UPDATE 没有半途污染既有行。
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT theme FROM user_preferences WHERE principal = 'usr-admin'`).Scan(&theme)
	}); err != nil {
		t.Fatal(err)
	}
	if theme != "dark" {
		t.Fatalf("row after rejected updates = %q, want dark (CHECK 拒绝不落半途状态)", theme)
	}
}
