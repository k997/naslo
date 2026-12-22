package identity

// 最后一个 ACTIVE ADMIN 守卫(naslo-rlt1)。零 ADMIN 后所有管理面永久
// 403——首装 bootstrap token 已消费、不可重走,恢复只能手工改库;因此
// 「至少一个 ACTIVE ADMIN」是系统的生存不变量,由写面在同一写事务内
// 钉住:降级(SetPrincipalRole)、删除(DeleteUser)、停用(SetUserState)
// 会把主体移出 ACTIVE ADMIN 集合时,先在事务内统计 ACTIVE ADMIN 数,
// 唯一即 typed DEPENDENCY_BLOCKED(修复提示随文案点名:先给另一个
// ACTIVE 用户授 ADMIN)。守卫与 pending 写观察同一事务状态,无读-写
// 窗口;角色词汇外存量行照 userAccountFromRecord fail-closed(typed
// INTERNAL),绝不把损坏行折算成「不是管理员」放过。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// refuseLastActiveAdmin rejects the pending write when the subject is the
// only ACTIVE administrator, counting inside the caller's transaction.
// action names the refused leg (demote/delete/disable) for the management
// face wording.
func refuseLastActiveAdmin(ctx context.Context, q sqlite.Querier, uid, action string) error {
	n, err := countActiveAdminsTx(ctx, q)
	if err != nil {
		return err
	}
	if n <= 1 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("refusing to %s %s: it is the last ACTIVE administrator — grant the ADMIN role to another ACTIVE user first, or every management face stays locked out with no way back", action, uid),
			"uid", uid, "reason", "last_active_admin")
	}
	return nil
}

// refuseLastAdminRemoval guards the delete/disable legs: the subject leaves
// the ACTIVE set entirely, which is only dangerous while it holds the ADMIN
// role. 角色行缺席(ErrNoRows)是从未有角色的寻常事实,不是错误;其余读
// 失败 typed 上抛(证据通道失效拒绝放行,不 fail-open)。
func refuseLastAdminRemoval(ctx context.Context, q sqlite.Querier, uid, action string) error {
	r, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetPrincipalRole(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // 无角色行:不是管理员,守卫不适用
	}
	if err != nil {
		return fmt.Errorf("identity: read principal role for the last-admin guard: %w", err)
	}
	if r != RoleAdmin {
		return nil
	}
	return refuseLastActiveAdmin(ctx, q, uid, action)
}

// countActiveAdminsTx counts ACTIVE USER principals holding the ADMIN role
// inside the caller's transaction (the guard and the pending write observe
// the same state). 每行过 userAccountFromRecord 单点:词汇外存量角色是
// 行损坏,typed INTERNAL 拒绝整个动词。
func countActiveAdminsTx(ctx context.Context, q sqlite.Querier) (int, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListUserAccounts(ctx, opdb.ListUserAccountsParams{
		UserType: TypeUser, SecondaryType: TypeUser,
	})
	if err != nil {
		return 0, fmt.Errorf("identity: count active administrators: %w", err)
	}
	n := 0
	for _, row := range rows {
		acc, err := userAccountFromRecord(row)
		if err != nil {
			return 0, err
		}
		if acc.State == StateActive && acc.Role == RoleAdmin {
			n++
		}
	}
	return n, nil
}
