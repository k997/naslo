package identity

// 组成员关系（naslo-7e8）：组是 principals 的一种 type（GROUP），一切
// 引用按组的稳定 UID——改名不改授权、删除后同名重建不继承原组授权
// (architecture.md §6.1: 同名不合并；UID 从不复用)。成员行是显式事实：
// Everyone/Authenticated/Guest 保持自己的主体语义，不做成组行；目录服务
// 成员关系不强写入本地组（外部组的成员关系随其来源演化，导入是显式
// 动作）。
//
// 组成员关系按稳定 UID 保存；读取由使用该事实的具体功能在自己的
// 授权事务或查询中完成。

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// MaxDirectGroupsPerPrincipal 是每主体直接组上限（旧仓实现限制家族同一
// 句："每用户最多 128 直接组，超限拒绝"——加组时对该成员的现存行计数）。
const MaxDirectGroupsPerPrincipal = 128

// AddGroupMember adds one membership row: group 必须是 GROUP 型主体，
// member 必须是 USER 型主体（组不嵌套——嵌套组的传递闭包是未来的独立
// 需求，M1 不引入），重复添加是 typed ALREADY_EXISTS。
func AddGroupMember(ctx context.Context, db ControlDB, groupUID, memberUID string) error {
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		return addGroupMemberTx(ctx, tx, groupUID, memberUID)
	})
}

// addGroupMemberTx runs the membership admission and insert inside the
// caller's transaction: both principals are re-read here (existence and
// type are checked in the same state that inserts the row — the foreign
// keys are the backstop, not the error channel).
func addGroupMemberTx(ctx context.Context, tx *sql.Tx, groupUID, memberUID string) error {
	queries := opdb.New(tx)
	group, err := getPrincipal(ctx, tx, groupUID)
	if err != nil {
		return err
	}
	if group.Type != TypeGroup {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal %s is a %s, not a %s", groupUID, group.Type, TypeGroup))
	}
	member, err := getPrincipal(ctx, tx, memberUID)
	if err != nil {
		return err
	}
	if member.Type != TypeUser {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal %s is a %s, not a %s: groups hold users", memberUID, member.Type, TypeUser))
	}
	n, err := queries.CountGroupMembershipsByMember(ctx, memberUID)
	if err != nil {
		return fmt.Errorf("identity: count memberships: %w", err)
	}
	if n >= MaxDirectGroupsPerPrincipal {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal %s already holds %d direct group memberships (max %d)",
				memberUID, n, MaxDirectGroupsPerPrincipal))
	}
	rows, err := queries.InsertGroupMembership(ctx, opdb.InsertGroupMembershipParams{
		GroupID: groupUID, MemberID: memberUID, CreatedAt: jsonx.FormatTime(time.Now()),
	})
	if err != nil {
		return sqlite.MapUnique(err,
			fmt.Sprintf("principal %s is already a member of group %s", memberUID, groupUID))
	}
	if rows != 1 {
		return errsInternal(fmt.Sprintf("identity: insert membership affected %d rows, want 1", rows))
	}
	if n, err := queries.CountGroupMembershipPair(ctx, opdb.CountGroupMembershipPairParams{
		GroupID: groupUID, MemberID: memberUID,
	}); err != nil {
		return fmt.Errorf("identity: read back inserted membership: %w", err)
	} else if n != 1 {
		return errsInternal(fmt.Sprintf("identity: inserted membership read back %d rows, want 1", n))
	}
	return nil
}

// RemoveGroupMember removes one membership row; an absent pair is typed
// NOT_FOUND（0 行不是成功）。
func RemoveGroupMember(ctx context.Context, db ControlDB, groupUID, memberUID string) error {
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		return removeGroupMemberTx(ctx, tx, groupUID, memberUID)
	})
}

// removeGroupMemberTx is the in-transaction half of RemoveGroupMember,
// shared with the audited variant (audit_tx.go,naslo-x1ir)。缺席对是
// NOT_FOUND(0 行不是成功);删除后读回复核。
func removeGroupMemberTx(ctx context.Context, tx *sql.Tx, groupUID, memberUID string) error {
	queries := opdb.New(tx)
	n, err := queries.DeleteGroupMembership(ctx, opdb.DeleteGroupMembershipParams{
		GroupID: groupUID, MemberID: memberUID,
	})
	if err != nil {
		return fmt.Errorf("identity: remove membership: %w", err)
	}
	if n == 0 {
		return errs.E(errs.CodeNotFound,
			fmt.Sprintf("principal %s is not a member of group %s", memberUID, groupUID))
	}
	if n != 1 {
		return errsInternal(fmt.Sprintf("identity: remove membership affected %d rows, want 1", n))
	}
	remaining, err := queries.CountGroupMembershipPair(ctx, opdb.CountGroupMembershipPairParams{
		GroupID: groupUID, MemberID: memberUID,
	})
	if err != nil {
		return fmt.Errorf("identity: read back removed membership: %w", err)
	}
	if remaining != 0 {
		return errsInternal(fmt.Sprintf("identity: removed membership read back %d rows, want 0", remaining))
	}
	return nil
}

// GroupMembers lists the member principals of one group (its stable UID).
func GroupMembers(ctx context.Context, db ControlDB, groupUID string) ([]Principal, error) {
	var out []Principal
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListGroupMembers(ctx, groupUID)
		if err != nil {
			return fmt.Errorf("identity: query principals: %w", err)
		}
		for _, row := range rows {
			p, err := principalFromGroupQueryRow(row.ID, row.Source, row.Type, row.Name, row.State,
				row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

// GroupsOfPrincipal lists the groups one principal belongs to.
func GroupsOfPrincipal(ctx context.Context, db ControlDB, memberUID string) ([]Principal, error) {
	var out []Principal
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListGroupsForMember(ctx, memberUID)
		if err != nil {
			return fmt.Errorf("identity: query principals: %w", err)
		}
		for _, row := range rows {
			p, err := principalFromGroupQueryRow(row.ID, row.Source, row.Type, row.Name, row.State,
				row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

func principalFromGroupQueryRow(uid, source, typ, name, state, created, updated string) (Principal, error) {
	p := Principal{UID: uid, Source: source, Type: typ, Name: name, State: state}
	var err error
	if p.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return Principal{}, errsInternal(fmt.Sprintf("identity: principal %s has corrupt created_at %q", p.UID, created))
	}
	if p.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return Principal{}, errsInternal(fmt.Sprintf("identity: principal %s has corrupt updated_at %q", p.UID, updated))
	}
	return p, nil
}
