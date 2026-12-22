package identity

// 最后一个 ACTIVE ADMIN 守卫钉测(naslo-rlt1)。三条路径(降级/删除/停用)
// 在主体是唯一 ACTIVE ADMIN 时一律 typed DEPENDENCY_BLOCKED,且业务写
// 原样回滚(写后必观察:角色行/主体行读回不变);存在第二个 ACTIVE
// ADMIN 时三条路径全部放行。守卫只认 ACTIVE 集合:停用的 ADMIN 降级/
// 删除不损失 ACTIVE ADMIN,放行(「ACTIVE」限定词的钉测)。
// 撞库纪律同 users_delete_test.go:mustOpenDB 全迁移真实 schema。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

// mustAdmin creates one NAS-managed ADMIN user (the promote leg never
// trips the guard).
func mustAdmin(t *testing.T, db ControlDB, name string) Principal {
	t.Helper()
	p, err := CreateUser(context.Background(), db, UserCreateSpec{Name: name, Role: RoleAdmin})
	if err != nil {
		t.Fatalf("create admin %q: %v", name, err)
	}
	return p
}

func TestLastActiveAdminDemotionRefused(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	sole := mustAdmin(t, db, "sole-admin")

	_, err := SetPrincipalRole(ctx, db, sole.UID, RoleUser)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("demote the only ACTIVE ADMIN: err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	// 写后必观察:拒绝必须原样回滚——角色行与主体行读回不变。
	if role, ok, _ := PrincipalRole(ctx, db, sole.UID); !ok || role != RoleAdmin {
		t.Fatalf("role = %q ok=%v, want ADMIN intact after the refused demotion", role, ok)
	}
	if p, err := GetPrincipal(ctx, db, sole.UID); err != nil || p.State != StateActive {
		t.Fatalf("principal after refusal = %+v err=%v, want the ACTIVE row intact", p, err)
	}
}

func TestLastActiveAdminDeleteRefused(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	sole := mustAdmin(t, db, "sole-admin")

	blockers, err := DeleteUser(ctx, db, sole.UID, UserDeleteResolution{})
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("delete the only ACTIVE ADMIN: err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	if _, err := GetPrincipal(ctx, db, sole.UID); err != nil {
		t.Fatalf("principal must survive the refused delete: %v", err)
	}
	_ = blockers
}

func TestLastActiveAdminDisableRefused(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	sole := mustAdmin(t, db, "sole-admin")

	if err := SetUserState(ctx, db, sole.UID, StateDisabled); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("disable the only ACTIVE ADMIN: err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	if p, err := GetPrincipal(ctx, db, sole.UID); err != nil || p.State != StateActive {
		t.Fatalf("state after refusal = %q err=%v, want ACTIVE intact", p.State, err)
	}
}

func TestSecondActiveAdminUnblocksAllThree(t *testing.T) {
	ctx := context.Background()
	t.Run("demote", func(t *testing.T) {
		db := mustOpenSubDB(t)
		sole := mustAdmin(t, db, "sole-admin")
		mustAdmin(t, db, "second-admin")

		if _, err := SetPrincipalRole(ctx, db, sole.UID, RoleUser); err != nil {
			t.Fatalf("demote with a second ACTIVE ADMIN present: %v", err)
		}
		if role, ok, _ := PrincipalRole(ctx, db, sole.UID); !ok || role != RoleUser {
			t.Fatalf("role = %q ok=%v, want USER after the allowed demotion", role, ok)
		}
	})
	t.Run("delete", func(t *testing.T) {
		db := mustOpenSubDB(t)
		sole := mustAdmin(t, db, "sole-admin")
		second := mustAdmin(t, db, "second-admin")

		if blockers, err := DeleteUser(ctx, db, sole.UID, UserDeleteResolution{}); err != nil || blockers != nil {
			t.Fatalf("delete with a second ACTIVE ADMIN present: blockers=%v err=%v, want success", blockers, err)
		}
		if _, err := GetPrincipal(ctx, db, sole.UID); !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("sole survived the allowed delete: %v", err)
		}
		if p, err := GetPrincipal(ctx, db, second.UID); err != nil || p.State != StateActive {
			t.Fatalf("second admin = %+v err=%v, want untouched", p, err)
		}
	})
	t.Run("disable", func(t *testing.T) {
		db := mustOpenSubDB(t)
		sole := mustAdmin(t, db, "sole-admin")
		mustAdmin(t, db, "second-admin")

		if err := SetUserState(ctx, db, sole.UID, StateDisabled); err != nil {
			t.Fatalf("disable with a second ACTIVE ADMIN present: %v", err)
		}
		if p, err := GetPrincipal(ctx, db, sole.UID); err != nil || p.State != StateDisabled {
			t.Fatalf("state = %q err=%v, want DISABLED after the allowed disable", p.State, err)
		}
	})
}

// TestGuardTracksActiveSetNotRoleRow: the guard counts the ACTIVE ADMIN
// set, not role rows — a DISABLED administrator can be demoted or deleted
// freely (no ACTIVE admin is lost), and the moment only one ACTIVE ADMIN
// remains, disabling that one is refused again.
func TestGuardTracksActiveSetNotRoleRow(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	a := mustAdmin(t, db, "admin-a")
	b := mustAdmin(t, db, "admin-b")

	// 停用 a 放行:b 仍是 ACTIVE ADMIN。
	if err := SetUserState(ctx, db, a.UID, StateDisabled); err != nil {
		t.Fatalf("disable one of two admins: %v", err)
	}
	// 停用的 ADMIN 降级/删除不损失 ACTIVE ADMIN:放行。
	if _, err := SetPrincipalRole(ctx, db, a.UID, RoleUser); err != nil {
		t.Fatalf("demote a DISABLED admin: %v", err)
	}
	if blockers, err := DeleteUser(ctx, db, a.UID, UserDeleteResolution{}); err != nil || blockers != nil {
		t.Fatalf("delete a DISABLED non-admin: blockers=%v err=%v, want success", blockers, err)
	}
	// 此刻 b 是唯一 ACTIVE ADMIN:停用重新被拒。
	if err := SetUserState(ctx, db, b.UID, StateDisabled); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("disable the last remaining ACTIVE ADMIN: err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
}
