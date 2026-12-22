package sqlite

// role.go — 库角色词与装配写入(naslo-816pl)。
//
// contentd 与 nas-manager 对各自库跑同一条迁移链,两库 nas_meta 形状
// 相同;没有角色词时,一份内部自洽的 Manager 库导出包可以过 configarchive
// 的全部闸并静默替换 Core 的内容世界(P4 纵深防御缺口)。
//
// 词汇住在这里(nas_meta 是本包的 schema 事实):core / manager,空串
// = 尚未被装配进程认领(工具面/离线恢复的只读打开、旧库)。角色不是
// 从库内容猜出来的:装配进程把自己的角色写进自己打开的库,这才是可
// 回查的事实来源;猜「内容表全空就是 Manager」会把一个刚首装的空
// Core 库误判成 Manager 世界。
//
// 写入时机:迁移链跑完之后(列在链尾才存在),同一写连接上的一次
// CAS + 写后必观察:
//   - db_role == '' → 写入装配角色(旧库首次跑新迁移的升级路径);
//   - db_role == 装配角色 → 幂等收敛,零动作;
//   - db_role == 另一角色 → typed RECOVERY_REQUIRED(错库:这个进程
//     不是该库的属主,跨角色迁移是静默损坏的前奏)。
//
// 空角色装配(Config.Role 零值)不写也不拒:离线恢复/盘点/测试工装
// 打开库不等于成为库的属主。
//
// 「旧库首次跑新迁移」与「跨角色导入」的区分是时序性的,也是可证明的:
//   - 旧库(v88 之前)没有角色词,唯一可证明的归属事实是「哪个装配
//     进程先认领了它」——迁移只加列、不读内容,认领写一次;首开即本
//     进程的角色是升级路径,不是猜测;
//   - 认领之后角色词就是库的事实:另一角色进程再开同一库是 typed
//     RECOVERY_REQUIRED(即使迁移已在先前的跨角色尝试中跑过,列里
//     仍是空串,库既未归属也未改写,正当属主仍可认领)。
//
// 不能按内容表猜测角色:刚首装、尚未写入任何行的 Core 库与 Manager
// 库形状相同(内容表全空),猜错会把空 Core 库永久钉成管理面世界。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"naslo/internal/errs"
)

// Role is the closed nas_meta.db_role vocabulary. The DDL CHECK in
// migration v88 pins the same words.
type Role string

const (
	// RoleNone 是「尚未被任何装配进程认领」的诚实前态(零值)。
	RoleNone Role = ""
	// RoleCore 是内容面运行时(contentd)的库。
	RoleCore Role = "core"
	// RoleManager 是管理面运行时(nas-manager)的库。
	RoleManager Role = "manager"
)

// validateRole refuses assembly roles outside the closed vocabulary before
// any filesystem or database work (an assembly bug, not a world fact).
func validateRole(role Role) error {
	switch role {
	case RoleNone, RoleCore, RoleManager:
		return nil
	}
	return errs.E(errs.CodeSchemaInvalid,
		"sqlite: database role is outside the closed vocabulary (core/manager or empty for roleless tool opens)",
		"role", string(role))
}

// claimDatabaseRole 在迁移链之后把装配角色写进 nas_meta(仅在空串前态
// 时),并把已认领的异角色库 typed 拒绝。CAS 的 RowsAffected 两段式:
// err 先上抛,n>1 = 不变量破坏,n==0 = 世界已变(单实例护栏下只可能是
// 行缺席/已被改写),按下一读回裁决;写后必观察读回值。
func claimDatabaseRole(ctx context.Context, db *sql.DB, role Role, path string) error {
	if role == RoleNone {
		return nil
	}
	var current string
	if err := db.QueryRowContext(ctx,
		"SELECT db_role FROM nas_meta WHERE singleton = 1").Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return recoveryRequired(
				"control database has nas_meta but no singleton row; cannot record the assembly role",
				"path", path)
		}
		return fmt.Errorf("sqlite: read database role: %w", err)
	}
	if current == string(role) {
		return nil // 已由同一角色认领:幂等重开零动作。
	}
	if current != "" {
		return recoveryRequired(
			fmt.Sprintf("control database belongs to the %q role but this process is the %q role; "+
				"opening another world's database is refused (wrong data directory or a cross-role copy)", current, role),
			"path", path, "databaseRole", current, "processRole", string(role))
	}
	res, err := db.ExecContext(ctx,
		"UPDATE nas_meta SET db_role = ? WHERE singleton = 1 AND db_role = ''", string(role))
	if err != nil {
		return fmt.Errorf("sqlite: record assembly role: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: record assembly role: rows affected: %w", err)
	}
	if n > 1 {
		return errsInternal(fmt.Sprintf("sqlite: record assembly role: updated %d meta rows, want at most 1", n))
	}
	// 写后必观察: the persisted word is the fact; n==0 is adjudicated by
	// the read-back below (a concurrent claim under the single-instance
	// guard would have to be this same process, so anything but our role
	// is an invariant violation).
	var stored string
	if err := db.QueryRowContext(ctx,
		"SELECT db_role FROM nas_meta WHERE singleton = 1").Scan(&stored); err != nil {
		return fmt.Errorf("sqlite: re-read database role: %w", err)
	}
	if stored != string(role) {
		return recoveryRequired(
			fmt.Sprintf("control database role is %q after the assembly role claim, want %q", stored, role),
			"path", path, "databaseRole", stored, "processRole", string(role))
	}
	return nil
}
