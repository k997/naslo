package sqlite

// v047(user_preferences.theme 保留词排除,naslo-yzw3)钉测:fresh bootstrap
// 与 v46 升级两条路径上保留词 'system' 都被表 CHECK 拒绝;v46 时代已落库
// 的 'system' 行(v046 放行窗口的产物,transport 与 DDL 双双只查形状)在
// 升级时重映射到产品默认值 'light'——否则拷贝被新 CHECK 拒绝、升级步骤
// 回滚、boot 进恢复,一个外观废值不应挡住整机;目录外合法形状 id
// (ocean-dark)逐字保留;形状边界(v046 GLOB 编码)在重建后的表上仍活着。
// 约束语义只对真实驱动实测钉死(原则:后端行为差异实机钉死)。

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/jsonx"
)

// TestFreshBootstrapRejectsReservedThemeSystem:fresh 库的 user_preferences
// 接受合法形状 id(light/dark 内置、ocean-dark 目录外、单字符、恰 32 字符),
// 保留词 'system' 与形状越界值被 CHECK 拒绝;nas_meta 钉在链尾。
func TestFreshBootstrapRejectsReservedThemeSystem(t *testing.T) {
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

	// 合法形状:内置 light/dark、目录外 id(ocean-dark)、单字符、尾部
	// 连字符、恰 32 字符(形状上限内)。'system' 不在其中:保留词,
	// 不是目录成员(v47 文件头)。
	accepted := []string{"light", "dark", "ocean-dark", "a", "a-9-", strings.Repeat("a", 32)}
	for _, theme := range accepted {
		v046SeedPrefs(t, db, "usr-ok-"+theme, "en", theme, true)
	}
	// 合法形状可读回(ocean-dark 为代表)。
	var stored string
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT theme FROM user_preferences WHERE principal = 'usr-ok-ocean-dark'`).Scan(&stored)
	}); err != nil {
		t.Fatal(err)
	}
	if stored != "ocean-dark" {
		t.Fatalf("stored theme = %q, want ocean-dark (目录外合法 id 必须可存储)", stored)
	}

	// 保留词 + 形状越界('system' 过形状、被保留词段拒绝):全被拒。
	for _, bad := range []string{"system", "", "LIGHT", "Light", "has space", "abc_def", "1abc", "-abc", strings.Repeat("a", 33)} {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(
				`INSERT INTO user_preferences (principal, locale, theme, shortcuts_enabled, updated_at)
				 VALUES ('usr-bad', 'en', ?, 1, ?)`, bad, jsonx.FormatTime(v046TestEpoch))
			return err
		})
		if err == nil {
			t.Fatalf("theme %q accepted by the table CHECK, want refusal (reserved word / shape)", bad)
		}
	}
	// 写后必观察:被拒的插入不落半行。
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

// TestUpgradeRepairsReservedSystemThemeToLight:v46 时代的库带着放行窗口
// 里落库的 'system' 行(与一个目录外合法 id 行)经生产链升级到 v47:
// 'system' 行重映射为产品默认值 'light'(其余列逐字不动),'ocean-dark'
// 原样保留;新 CHECK 在升级后的库上活着——'system' 写入与形状越界仍被拒,
// 拒绝路径不污染既有行。
func TestUpgradeRepairsReservedSystemThemeToLight(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, chainPrefix(t, 46))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	// 'system' 在 v46 库上可落库(正是 naslo-yzw3 的放行窗口)——种子
	// 若失败说明前提不成立,测试失去意义。
	v046SeedPrefs(t, db, "usr-system", "zh", "system", true)
	v046SeedPrefs(t, db, "usr-ocean", "en", "ocean-dark", false)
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

	// 'system' 行:theme 重映射 'light',locale/shortcuts 等其余列逐字不动。
	var locale, theme string
	var short int
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT locale, theme, shortcuts_enabled FROM user_preferences WHERE principal = 'usr-system'`).Scan(&locale, &theme, &short)
	}); err != nil {
		t.Fatalf("upgraded database lost the seeded row: %v", err)
	}
	if locale != "zh" || theme != "light" || short != 1 {
		t.Fatalf("repaired row = %s/%s/%d, want zh/light/1 (system→light,其余列不动)", locale, theme, short)
	}
	// 目录外合法 id 逐字保留(重映射只针对保留词)。
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT theme FROM user_preferences WHERE principal = 'usr-ocean'`).Scan(&theme)
	}); err != nil {
		t.Fatal(err)
	}
	if theme != "ocean-dark" {
		t.Fatalf("preserved row theme = %q, want ocean-dark (目录外合法 id 不被改写)", theme)
	}

	// 新 CHECK 在升级后的库上活着:保留词与形状越界都被拒。
	for _, bad := range []string{"system", "", "has space", strings.Repeat("a", 33)} {
		err := db2.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(`UPDATE user_preferences SET theme = ? WHERE principal = 'usr-system'`, bad)
			return err
		})
		if err == nil {
			t.Fatalf("theme %q accepted after upgrade, want refusal", bad)
		}
	}
	// 写后必观察:被拒的 UPDATE 没有半途污染既有行。
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT theme FROM user_preferences WHERE principal = 'usr-system'`).Scan(&theme)
	}); err != nil {
		t.Fatal(err)
	}
	if theme != "light" {
		t.Fatalf("row after rejected updates = %q, want light (CHECK 拒绝不落半途状态)", theme)
	}
}
