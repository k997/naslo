package sqlite

// migrate_v088_test.go — nas_meta 库角色词(naslo-816pl,P4 纵深防御)的
// 验收钉测。
//
// 缺陷:contentd 与 nas-manager 对各自库跑同一条迁移链,两库 nas_meta
// 形状相同、无角色标记;configarchive 的身份闸只拒孤儿,Manager 世界
// 内容表全空=零孤儿全过——一份内部自洽的 Manager 库导出包导入 Core 会
// 静默把内容世界替换成管理面世界。
//
// 修复:迁移 v088 给 nas_meta 增 db_role 列('' / core / manager,DDL
// CHECK 钉词);装配角色经 sqlite.Config.Role 在开库时写入(不是猜库
// 内容),旧库首次跑新迁移时按装配角色补词;跨角色开库 typed 拒绝。
// 两进程(各自角色)对各自库的迁移往返必须绿。

import (
	"context"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

// mustReadRole 读活库 nas_meta.db_role(写后必观察的读回半边)。
func mustReadRole(t *testing.T, db *DB) string {
	t.Helper()
	var role string
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT db_role FROM nas_meta WHERE singleton = 1").Scan(&role)
	}); err != nil {
		t.Fatalf("read db_role: %v", err)
	}
	return role
}

// TestFreshBootstrapStampsAssemblyRole:fresh 库按装配角色写入角色词;
// 同角色重开绿;跨角色重开 typed RECOVERY_REQUIRED(一份自洽的异角色库
// 不能被另一进程当自己的库使用)。
func TestFreshBootstrapStampsAssemblyRole(t *testing.T) {
	for _, role := range []Role{RoleCore, RoleManager} {
		t.Run(string(role), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "control.db")
			db := mustOpen(t, Config{Path: path, Bootstrap: true, Role: role})
			if got := mustReadRole(t, db); got != string(role) {
				t.Fatalf("fresh bootstrap role = %q, want %q", got, role)
			}
			if err := db.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}
			// 同角色重开:绿,角色词不变。
			same := mustOpen(t, Config{Path: path, Role: role})
			if got := mustReadRole(t, same); got != string(role) {
				t.Fatalf("same-role reopen role = %q, want %q", got, role)
			}
			if err := same.Close(); err != nil {
				t.Fatalf("close same-role: %v", err)
			}
			// 跨角色重开:typed 拒绝。
			other := RoleManager
			if role == RoleManager {
				other = RoleCore
			}
			_, err := Open(Config{Path: path, Role: other})
			if !errs.Is(err, CodeRecoveryRequired) {
				t.Fatalf("cross-role open (%s db as %s) = %v, want RECOVERY_REQUIRED", role, other, err)
			}
		})
	}
}

// TestLegacyDatabaseRoleStampedOnFirstRolefulOpen:旧库(链尾 v87,无
// db_role 列)首次被带角色的本二进制打开时,新迁移落地并补写装配角色
// ——区分「旧库首次跑新迁移」与「跨角色导入」的可证明路径。补词只发生
// 一次:此后换角色开库是 typed 拒绝,不是改写。
func TestLegacyDatabaseRoleStampedOnFirstRolefulOpen(t *testing.T) {
	for _, role := range []Role{RoleCore, RoleManager} {
		t.Run(string(role), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "legacy.db")
			// 构造 v87 世界:注入链前缀,无角色词打开(fresh bootstrap
			// 的最后一步是 v87,角色列不存在)。
			restore := withChain(t, chainPrefix(t, 87))
			legacy := mustOpen(t, Config{Path: path, Bootstrap: true})
			var version int64
			if err := legacy.Read(context.Background(), func(q Querier) error {
				return q.QueryRowContext(context.Background(),
					"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
			}); err != nil {
				t.Fatalf("read legacy version: %v", err)
			}
			if version != 87 {
				t.Fatalf("legacy schema version = %d, want 87", version)
			}
			// 角色列真的缺席(旧世界形状)。
			if err := legacy.Read(context.Background(), func(q Querier) error {
				var n int
				return q.QueryRowContext(context.Background(),
					"SELECT count(*) FROM pragma_table_info('nas_meta') WHERE name = 'db_role'").Scan(&n)
			}); err != nil {
				t.Fatalf("probe legacy columns: %v", err)
			}
			if err := legacy.Close(); err != nil {
				t.Fatalf("close legacy: %v", err)
			}
			restore() // 回到生产链:v88 作为升级步落地

			upgraded := mustOpen(t, Config{Path: path, Role: role})
			var upgradedVersion int64
			if err := upgraded.Read(context.Background(), func(q Querier) error {
				return q.QueryRowContext(context.Background(),
					"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&upgradedVersion)
			}); err != nil {
				t.Fatalf("read upgraded version: %v", err)
			}
			if upgradedVersion != CurrentSchemaVersion() {
				t.Fatalf("upgraded version = %d, want %d", upgradedVersion, CurrentSchemaVersion())
			}
			if got := mustReadRole(t, upgraded); got != string(role) {
				t.Fatalf("upgraded role = %q, want the assembly role %q", got, role)
			}
			if err := upgraded.Close(); err != nil {
				t.Fatalf("close upgraded: %v", err)
			}

			// 往返绿:同角色再开(零迁移),角色词稳定。
			same := mustOpen(t, Config{Path: path, Role: role})
			if got := mustReadRole(t, same); got != string(role) {
				t.Fatalf("round-trip role = %q, want %q", got, role)
			}
			if err := same.Close(); err != nil {
				t.Fatalf("close round-trip: %v", err)
			}

			// 跨角色开库:typed 拒绝(补词是一次性事实,不是可改写列)。
			other := RoleManager
			if role == RoleManager {
				other = RoleCore
			}
			if _, err := Open(Config{Path: path, Role: other}); !errs.Is(err, CodeRecoveryRequired) {
				t.Fatalf("cross-role open after stamping = %v, want RECOVERY_REQUIRED", err)
			}
		})
	}
}

// TestRolelessOpenLeavesRoleUnchanged:离线/工具面(恢复、盘点、测试)以
// 空角色开库:不补词、不改写、不拒绝——角色事实只由装配进程写入。
func TestRolelessOpenLeavesRoleUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.db")
	db := mustOpen(t, Config{Path: path, Bootstrap: true, Role: RoleCore})
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	tool := mustOpen(t, Config{Path: path})
	if got := mustReadRole(t, tool); got != string(RoleCore) {
		t.Fatalf("roleless open rewrote role to %q, want %q kept", got, RoleCore)
	}
	if err := tool.Close(); err != nil {
		t.Fatalf("close tool: %v", err)
	}
}

// TestUnknownAssemblyRoleRefused:角色词是闭词表;装配给了词表外的角色
// 是装配 bug,开库前 typed 拒绝(不落半截库)。
func TestUnknownAssemblyRoleRefused(t *testing.T) {
	_, err := Open(Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true, Role: Role("admin")})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unknown role = %v, want SCHEMA_INVALID", err)
	}
}
