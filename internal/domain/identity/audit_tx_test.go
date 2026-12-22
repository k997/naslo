package identity

// identity 管理写面同事务审计发射钉测(naslo-x1ir①;architecture.md §12
// 「审计失败只能使同一数据库事务回滚」)。覆盖:
//   - 动作/来源/结果字面量逐字钉回 internal/domain/audit 白名单常量(漂移
//     即红,instance 面 TestAuditActionLiteralsPinnedToAuditVocabulary 同款);
//   - 注入失败的发射器 → 纯 DB 管理动词的业务写随事务回滚(角色行/状态行/
//     主体行/成员行原样,零审计行,零半态)——验收①的三条代表性动词钉;
//   - 成功腿的落行读回:actor/source/action/details 逐字段,details 键取
//     §12 snake_case(previous_role——旧驼峰键 audit.AppendTx 按构造拒绝,
//     事后缝里从未落过行,本钉把「方向事实确实落库」钉死);
//   - role.grant/role.revoke 方向判定(naslo-w1n3 判据的域内落点);
//   - CreateUserAudited 的建行/授角色/审计一支事务(审计失败零半创建)。
// 撞库纪律同包内其余钉测:mustOpenDB 全迁移真实 schema;audit 行读回直刺
// audit_events(存储事实,不做第二解释)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// TestIdentityAuditVocabularyPinnedToAuditDomain:域内字面量与 audit 域
// 白名单常量逐字一致——任何一侧漂移都让本测试红。
func TestIdentityAuditVocabularyPinnedToAuditDomain(t *testing.T) {
	pins := map[string]audit.Action{
		auditActionPrincipalCreate:     audit.ActionPrincipalCreate,
		auditActionPrincipalDelete:     audit.ActionPrincipalDelete,
		auditActionPrincipalInvalidate: audit.ActionPrincipalInvalidate,
		auditActionPrincipalDisable:    audit.ActionPrincipalDisable,
		auditActionPrincipalEnable:     audit.ActionPrincipalEnable,
		auditActionRoleGrant:           audit.ActionRoleGrant,
		auditActionRoleRevoke:          audit.ActionRoleRevoke,
		auditActionGroupMemberAdd:      audit.ActionGroupMemberAdd,
		auditActionGroupMemberRemove:   audit.ActionGroupMemberRemove,
	}
	for got, want := range pins {
		if got != string(want) {
			t.Fatalf("identity audit action %q drifted from the audit vocabulary %q", got, want)
		}
	}
	if auditSourceAPI != string(audit.SourceAPI) {
		t.Fatalf("audit source literal %q drifted from %q", auditSourceAPI, audit.SourceAPI)
	}
	if auditSourceUnknown != string(audit.SourceUnknown) {
		t.Fatalf("audit source literal %q drifted from %q", auditSourceUnknown, audit.SourceUnknown)
	}
	if auditResultOK != string(audit.ResultOK) {
		t.Fatalf("audit result literal %q drifted from %q", auditResultOK, audit.ResultOK)
	}
}

// failingEmitter 是验收①的确定性注入:AppendIdentityAuditTx 恒败(审计表
// 磁盘满/锁的替身),业务写必须整支回滚。
type failingEmitter struct{}

func (failingEmitter) AppendIdentityAuditTx(context.Context, *sql.Tx, IdentityAuditEvent) error {
	return errs.E(errs.CodeInternal, "identity-test: audit storage unavailable")
}

// recordingEmitter 落下事件供断言(不触库;落库读回另经生产投影在装配层
// 钉测)。
type recordingEmitter struct {
	events []IdentityAuditEvent
}

func (r *recordingEmitter) AppendIdentityAuditTx(_ context.Context, _ *sql.Tx, ev IdentityAuditEvent) error {
	r.events = append(r.events, ev)
	return nil
}

// auditAdminCaller 是钉测的已认证来源(生产 = api 会话主体经装配透传)。
var auditAdminCaller = AuditCaller{Source: auditSourceAPI, ActorID: "u-admin"}

// identityAuditEvents 读回 audit_events 中指定 action 的行数(存储事实,
// 直刺表)。
func identityAuditEvents(t *testing.T, db *sqlite.DB, action string) []opdb.ListAuditEventsRow {
	t.Helper()
	var rows []opdb.ListAuditEventsRow
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		rows, err = opdb.New(sqlite.ReadOnly{Querier: q}).ListAuditEvents(context.Background(),
			opdb.ListAuditEventsParams{
				FromAt: "", ToAt: "", Action: action, Source: "", Result: "",
				AfterAt: "", AfterID: "", PageLimit: 200,
			})
		return err
	})
	if err != nil {
		t.Fatalf("list audit events %s: %v", action, err)
	}
	return rows
}

// TestAuditedVerbRollsBackWhenAuditFails:验收①——审计 INSERT 失败时,纯
// DB 管理动词的业务写随事务回滚(三条代表性动词:角色/状态/删除)。
func TestAuditedVerbRollsBackWhenAuditFails(t *testing.T) {
	ctx := context.Background()
	t.Run("role demotion rolls back", func(t *testing.T) {
		db := mustOpenSubDB(t)
		sole := mustAdmin(t, db, "sole")
		mustAdmin(t, db, "second")
		if _, err := SetPrincipalRole(ctx, db, sole.UID, RoleUser); err != nil {
			t.Fatalf("seed demote: %v", err)
		}
		if _, err := SetPrincipalRole(ctx, db, sole.UID, RoleAdmin); err != nil {
			t.Fatalf("seed re-promote: %v", err)
		}

		_, err := SetPrincipalRoleAudited(ctx, db, sole.UID, RoleUser, auditAdminCaller, failingEmitter{})
		if err == nil {
			t.Fatal("audit failure must fail the audited role change")
		}
		if role, ok, _ := PrincipalRole(ctx, db, sole.UID); !ok || role != RoleAdmin {
			t.Fatalf("role = %q ok=%v, want ADMIN intact (业务写随审计回滚)", role, ok)
		}
	})
	t.Run("disable rolls back", func(t *testing.T) {
		db := mustOpenSubDB(t)
		sole := mustAdmin(t, db, "sole")
		mustAdmin(t, db, "second")

		if err := SetUserStateAudited(ctx, db, sole.UID, StateDisabled, auditAdminCaller, failingEmitter{}); err == nil {
			t.Fatal("audit failure must fail the audited state change")
		}
		if p, err := GetPrincipal(ctx, db, sole.UID); err != nil || p.State != StateActive {
			t.Fatalf("state = %q err=%v, want ACTIVE intact (业务写随审计回滚)", p.State, err)
		}
	})
	t.Run("delete rolls back", func(t *testing.T) {
		db := mustOpenSubDB(t)
		sole := mustAdmin(t, db, "sole")
		mustAdmin(t, db, "second")

		if _, err := DeleteUserAudited(ctx, db, sole.UID, UserDeleteResolution{}, auditAdminCaller, failingEmitter{}); err == nil {
			t.Fatal("audit failure must fail the audited delete")
		}
		if _, err := GetPrincipal(ctx, db, sole.UID); err != nil {
			t.Fatalf("principal must survive the rolled-back delete: %v", err)
		}
	})
	t.Run("create leaves no half principal", func(t *testing.T) {
		db := mustOpenSubDB(t)
		if _, err := CreateUserAudited(ctx, db, UserCreateSpec{Name: "halfway", Role: RoleAdmin}, auditAdminCaller, failingEmitter{}); err == nil {
			t.Fatal("audit failure must fail the audited create")
		}
		// 建行/授角色/审计一支事务:主体行连角色带行整支回滚,零半创建。
		if _, err := FindPrincipal(ctx, db, SourceLocal, "halfway"); !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("half principal err = %v, want NOT_FOUND", err)
		}
	})
}

// TestSetPrincipalRoleAuditedEmitsDirectionFacts:方向判定(naslo-w1n3
// 判据域内化)与 details 方向事实逐字段——ADMIN→USER 是 role.revoke 携带
// previous_role;首次授予是 role.grant 且无 previous_role 键。
func TestSetPrincipalRoleAuditedEmitsDirectionFacts(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	mustAdmin(t, db, "bob") // 第二个 ACTIVE ADMIN:alice 的降级不触发 rlt1 守卫

	emit := &recordingEmitter{}
	// 首次授予:role.grant,无 previous_role。
	if _, err := SetPrincipalRoleAudited(ctx, db, alice.UID, RoleAdmin, auditAdminCaller, emit); err != nil {
		t.Fatalf("first grant: %v", err)
	}
	// 降级(第二个 ACTIVE ADMIN 在场):role.revoke,携带 previous_role。
	if _, err := SetPrincipalRoleAudited(ctx, db, alice.UID, RoleUser, auditAdminCaller, emit); err != nil {
		t.Fatalf("demote: %v", err)
	}
	// 升级:role.grant,携带 previous_role。
	if _, err := SetPrincipalRoleAudited(ctx, db, alice.UID, RoleAdmin, auditAdminCaller, emit); err != nil {
		t.Fatalf("promote: %v", err)
	}

	if len(emit.events) != 3 {
		t.Fatalf("events = %+v, want 3", emit.events)
	}
	first, revoke, promote := emit.events[0], emit.events[1], emit.events[2]
	if first.Action != auditActionRoleGrant {
		t.Fatalf("first grant action = %q, want role.grant", first.Action)
	}
	if _, ok := first.Details["previous_role"]; ok {
		t.Fatalf("first grant carried previous_role: %+v(首次授予无旧角色事实)", first)
	}
	if first.Source != auditSourceAPI || first.ActorID != "u-admin" || first.Result != auditResultOK || first.Target != alice.UID {
		t.Fatalf("first grant event = %+v, want API/u-admin/OK/target", first)
	}
	if first.Details["role"] != RoleAdmin {
		t.Fatalf("first grant role fact = %q, want ADMIN", first.Details["role"])
	}
	if revoke.Action != auditActionRoleRevoke || revoke.Details["previous_role"] != RoleAdmin || revoke.Details["role"] != RoleUser {
		t.Fatalf("demote event = %+v, want role.revoke with previous_role=ADMIN", revoke)
	}
	if promote.Action != auditActionRoleGrant || promote.Details["previous_role"] != RoleUser {
		t.Fatalf("promote event = %+v, want role.grant with previous_role=USER", promote)
	}
}

// TestDeleteUserAuditedEmitsResolutionFacts:principal.delete 的 details 落
// §C13 决议事实(mode/target_uid),空 target 如实缺席。
func TestDeleteUserAuditedEmitsResolutionFacts(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	bob := mustCreate(t, db, SourceLocal, TypeUser, "bob")
	if _, err := SetPrincipalRole(ctx, db, alice.UID, RoleUser); err != nil {
		t.Fatal(err)
	}

	emit := &recordingEmitter{}
	if _, err := DeleteUserAudited(ctx, db, alice.UID, UserDeleteResolution{Mode: UserDeleteTransfer, TargetUID: bob.UID}, auditAdminCaller, emit); err != nil {
		t.Fatalf("transfer delete: %v", err)
	}
	if len(emit.events) != 1 {
		t.Fatalf("events = %+v, want 1", emit.events)
	}
	ev := emit.events[0]
	if ev.Action != auditActionPrincipalDelete || ev.Target != alice.UID {
		t.Fatalf("event = %+v, want principal.delete targeting alice", ev)
	}
	if ev.Details["mode"] != UserDeleteTransfer || ev.Details["target_uid"] != bob.UID {
		t.Fatalf("details = %+v, want mode/target_uid facts", ev.Details)
	}

	// 裸删除(无决议):details 只有 mode=""(空串如实,不发明)。
	carol := mustCreate(t, db, SourceLocal, TypeUser, "carol")
	emit2 := &recordingEmitter{}
	if _, err := DeleteUserAudited(ctx, db, carol.UID, UserDeleteResolution{}, auditAdminCaller, emit2); err != nil {
		t.Fatalf("bare delete: %v", err)
	}
	if got := emit2.events[0].Details["target_uid"]; got != "" {
		t.Fatalf("bare delete carried target_uid %q, want honestly absent", got)
	}
}

// TestAuditedVerbsFailClosedWithoutEmitter:审计缝缺席的 Audited 动词
// typed INTERNAL 拒绝(nil 不默认、不静默免审计;工程纪律 7)。
func TestAuditedVerbsFailClosedWithoutEmitter(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	u := mustCreate(t, db, SourceLocal, TypeUser, "solo")

	if _, err := SetPrincipalRoleAudited(ctx, db, u.UID, RoleUser, auditAdminCaller, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("role without emitter err = %v, want typed INTERNAL", err)
	}
	if err := SetUserStateAudited(ctx, db, u.UID, StateDisabled, auditAdminCaller, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("state without emitter err = %v, want typed INTERNAL", err)
	}
	if _, err := DeleteUserAudited(ctx, db, u.UID, UserDeleteResolution{}, auditAdminCaller, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("delete without emitter err = %v, want typed INTERNAL", err)
	}
}

// TestCreateGroupAuditedEmitsGroupFact:组创建的 principal.create 携带
// GROUP 事实(与既有产品面投影同键)。
func TestCreateGroupAuditedEmitsGroupFact(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	emit := &recordingEmitter{}
	g, err := CreateGroupAudited(ctx, db, "media", auditAdminCaller, emit)
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if len(emit.events) != 1 {
		t.Fatalf("events = %+v, want 1", emit.events)
	}
	ev := emit.events[0]
	if ev.Action != auditActionPrincipalCreate || ev.Target != g.UID ||
		ev.Details["source"] != SourceLocal || ev.Details["type"] != TypeGroup {
		t.Fatalf("event = %+v, want principal.create with LOCAL/GROUP facts", ev)
	}
}

// identityAuditDetails 解出一条事件的 details JSON(存储读回的投影面)。
func identityAuditDetails(t *testing.T, raw string) map[string]string {
	t.Helper()
	var d map[string]string
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatalf("decode details %q: %v", raw, err)
	}
	return d
}

// TestAuditedEmissionSurvivesAppendTxValidation:生产投影经 audit.AppendTx
// 落行(装配 identityAuditEmitter 的域内替身:同校验路径),方向事实键
// previous_role 确实落库——旧驼峰键 previousRole 会被 AppendTx 按构造
// 拒绝,本钉把「details 真的能落库」钉死,防止键形漂移复发。
func TestAuditedEmissionSurvivesAppendTxValidation(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	mustAdmin(t, db, "bob") // 第二个 ACTIVE ADMIN:降级不触发 rlt1 守卫
	// 先授予(普通动词,无审计)再降级:钉的是 revoke 腿的落行。
	if _, err := SetPrincipalRole(ctx, db, alice.UID, RoleAdmin); err != nil {
		t.Fatalf("seed promote: %v", err)
	}

	// 生产投影:逐字段 audit.AppendTx(与 assembly/identity.go 的
	// identityAuditEmitter 同一投影形状,词汇已由钉测钉死)。
	prod := func(ctx context.Context, tx *sql.Tx, ev IdentityAuditEvent) error {
		return audit.AppendTx(ctx, tx, audit.Event{
			Source: audit.Source(ev.Source), ActorID: ev.ActorID,
			Action: audit.Action(ev.Action), Target: ev.Target,
			Result: audit.Result(ev.Result), Details: ev.Details,
		})
	}
	if _, err := SetPrincipalRoleAudited(ctx, db, alice.UID, RoleUser, auditAdminCaller,
		emitterFunc(prod)); err != nil {
		t.Fatalf("demote with the production projection: %v", err)
	}
	rows := identityAuditEvents(t, db, auditActionRoleRevoke)
	if len(rows) != 1 {
		t.Fatalf("role.revoke rows = %d, want 1 (方向事实必须真的落库)", len(rows))
	}
	d := identityAuditDetails(t, rows[0].DetailsJson)
	if d["previous_role"] != RoleAdmin || d["role"] != RoleUser {
		t.Fatalf("landed details = %v, want previous_role/role facts", d)
	}
	if rows[0].ActorID != "u-admin" || rows[0].Source != auditSourceAPI || rows[0].Result != auditResultOK {
		t.Fatalf("landed row = %+v, want actor u-admin from API with result OK", rows[0])
	}
}

// emitterFunc 适配函数为 AuditEmitter(钉测用,不进生产)。
type emitterFunc func(ctx context.Context, tx *sql.Tx, ev IdentityAuditEvent) error

func (f emitterFunc) AppendIdentityAuditTx(ctx context.Context, tx *sql.Tx, ev IdentityAuditEvent) error {
	return f(ctx, tx, ev)
}
