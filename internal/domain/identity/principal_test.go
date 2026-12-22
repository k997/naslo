package identity

// principals/roles/group CRUD + 删除守卫的验收测试（naslo-7e8）：
//   - 同名不同源两行合法（同源同名 typed ALREADY_EXISTS）；
//   - 组成员关系按稳定主体 UID 写入、读取和移除；
//   - 删除被引用用户被阻断并列出具体引用（sessions.principal_uid /
//     group_members.member_id / group_members.group_id），typed
//     DEPENDENCY_BLOCKED；外键 RESTRICT/CASCADE 是兜底而非报错通道。

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/migrations"
)

// mustOpenDB bootstraps a fresh control database (applying the full
// migration chain including v3) and registers cleanup.
func mustOpenDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control-"+t.Name()+".db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustCreate(t *testing.T, db *sqlite.DB, source, typ, name string) Principal {
	t.Helper()
	p, err := CreatePrincipal(context.Background(), db, PrincipalSpec{Source: source, Type: typ, Name: name})
	if err != nil {
		t.Fatalf("create %s %s %q: %v", source, typ, name, err)
	}
	return p
}

// TestPrincipalCRUD: create → get → find → list → set state, timestamps in
// the canonical layout, UID prefixes per type.
func TestPrincipalCRUD(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	if !strings.HasPrefix(alice.UID, "usr-") {
		t.Fatalf("user UID = %s, want usr- prefix", alice.UID)
	}
	if alice.State != StateActive || alice.Source != SourceLocal || alice.Type != TypeUser {
		t.Fatalf("defaults wrong: %+v", alice)
	}
	if _, err := jsonx.ParseTime(alice.CreatedAt.Format(jsonx.TimeLayout)); err != nil {
		t.Fatalf("created_at not canonical: %v", err)
	}

	// Get by stable UID round-trips every field.
	got, err := GetPrincipal(ctx, db, alice.UID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.UID != alice.UID || got.Name != "alice" || got.State != StateActive {
		t.Fatalf("round trip mismatch: %+v vs %+v", got, alice)
	}
	if !got.CreatedAt.Equal(alice.CreatedAt) || !got.UpdatedAt.Equal(alice.UpdatedAt) {
		t.Fatalf("timestamps not round-tripped: %+v vs %+v", got, alice)
	}

	// Unknown UID is typed NOT_FOUND (no lifecycle enumeration).
	if _, err := GetPrincipal(ctx, db, "usr-missing0000000000"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing principal err = %v, want NOT_FOUND", err)
	}

	// Set state: two-stage RowsAffected — 0 rows is NOT_FOUND, not success.
	if err := SetPrincipalState(ctx, db, alice.UID, StateDisabled); err != nil {
		t.Fatalf("set state: %v", err)
	}
	got, err = GetPrincipal(ctx, db, alice.UID)
	if err != nil || got.State != StateDisabled {
		t.Fatalf("state after set = %+v err=%v, want DISABLED", got, err)
	}
	if got.UpdatedAt.Before(got.CreatedAt) {
		t.Fatalf("updated_at moved backwards: %+v", got)
	}
	if err := SetPrincipalState(ctx, db, "usr-missing0000000000", StateActive); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("set state on missing err = %v, want NOT_FOUND", err)
	}

	// List is deterministic.
	mustCreate(t, db, SourceLocal, TypeGroup, "media")
	list, err := ListPrincipals(ctx, db)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %v err=%v, want 2 rows", list, err)
	}
	if list[0].Type != TypeGroup || list[1].Type != TypeUser {
		t.Fatalf("list order not deterministic by type: %+v", list)
	}
}

// TestSameNameDifferentSources: 同名不同源两行合法 — the (source,name)
// natural key resolves each row independently; same-source duplicate is a
// typed ALREADY_EXISTS.
func TestSameNameDifferentSources(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	local := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	imported := mustCreate(t, db, SourceLDAP, TypeUser, "alice")

	if local.UID == imported.UID {
		t.Fatal("two rows shared one UID")
	}

	// Both rows resolve by (source, name), name alone is not a key.
	for _, tc := range []struct {
		source string
		want   string
	}{{SourceLocal, local.UID}, {SourceLDAP, imported.UID}} {
		p, err := FindPrincipal(ctx, db, tc.source, "alice")
		if err != nil {
			t.Fatalf("find %s/alice: %v", tc.source, err)
		}
		if p.UID != tc.want {
			t.Fatalf("find(%s, alice) = %s, want %s", tc.source, p.UID, tc.want)
		}
	}
	if _, err := FindPrincipal(ctx, db, SourceAD, "alice"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("find(AD, alice) err = %v, want NOT_FOUND", err)
	}

	// Same (source, name) is refused by admission AND by the schema's
	// UNIQUE(source, name).
	_, err := CreatePrincipal(ctx, db, PrincipalSpec{Source: SourceLocal, Type: TypeUser, Name: "alice"})
	if !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate err = %v, want ALREADY_EXISTS", err)
	}

	// The DB constraint holds even against raw inserts (schema, not only
	// admission code).
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
			VALUES ('usr-x', 'LOCAL', 'USER', 'alice', 'ACTIVE', ?, ?)`,
			jsonx.FormatTime(local.CreatedAt), jsonx.FormatTime(local.CreatedAt))
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("raw duplicate insert err = %v, want a UNIQUE constraint failure", err)
	}
}

// TestPrincipalVocabularyValidation: out-of-vocabulary source/type/state
// and an empty name are refused before any row is written.
func TestPrincipalVocabularyValidation(t *testing.T) {
	db := mustOpenDB(t)
	for _, spec := range []PrincipalSpec{
		{Source: "KERBEROS", Type: TypeUser, Name: "a"},
		{Source: SourceLocal, Type: "SERVICE", Name: "a"},
		{Source: SourceLocal, Type: TypeUser, Name: "a", State: "SUSPENDED"},
		{Source: SourceLocal, Type: TypeUser, Name: "   "},
	} {
		if _, err := CreatePrincipal(context.Background(), db, spec); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("spec %+v err = %v, want SCHEMA_INVALID", spec, err)
		}
	}
	list, err := ListPrincipals(context.Background(), db)
	if err != nil || len(list) != 0 {
		t.Fatalf("rejected specs wrote rows: %v err=%v", list, err)
	}
}

// TestProductRoles: one role row per USER principal; GROUP/APP refused;
// unknown principal NOT_FOUND; re-assign overwrites.
func TestProductRoles(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	admin := mustCreate(t, db, SourceLocal, TypeUser, "admin")
	group := mustCreate(t, db, SourceLocal, TypeGroup, "operators")

	// A user without an assignment reports no role.
	if _, ok, err := PrincipalRole(ctx, db, admin.UID); ok || err != nil {
		t.Fatalf("fresh user role = %q ok=%v err=%v, want unassigned", admin.UID, ok, err)
	}

	// naslo-w1n3:旧角色与覆盖写在同一写事务内回带——首次授予回 ""
	// (无角色行)。
	if prev, err := SetPrincipalRole(ctx, db, admin.UID, RoleAdmin); err != nil || prev != "" {
		t.Fatalf("first assign previous role = %q err=%v, want \"\"", prev, err)
	}
	role, ok, err := PrincipalRole(ctx, db, admin.UID)
	if err != nil || !ok || role != RoleAdmin {
		t.Fatalf("role = %q ok=%v err=%v, want ADMIN", role, ok, err)
	}

	// Re-assign overwrites (one row per principal) and returns the
	// overwritten role. 降级腿需要第二个 ACTIVE ADMIN 在场(naslo-rlt1
	// 守卫:唯一 ACTIVE ADMIN 的降级 typed 拒绝,拒绝语义在
	// last_admin_test.go 单测)。
	second := mustCreate(t, db, SourceLocal, TypeUser, "second-admin")
	if _, err := SetPrincipalRole(ctx, db, second.UID, RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if prev, err := SetPrincipalRole(ctx, db, admin.UID, RoleUser); err != nil || prev != RoleAdmin {
		t.Fatalf("re-assign previous role = %q err=%v, want ADMIN", prev, err)
	}
	if role, _, _ := PrincipalRole(ctx, db, admin.UID); role != RoleUser {
		t.Fatalf("role after re-assign = %s, want USER", role)
	}

	// Groups carry no product role.
	if _, err := SetPrincipalRole(ctx, db, group.UID, RoleAdmin); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("group role err = %v, want SCHEMA_INVALID", err)
	}
	// Vocabulary check.
	if _, err := SetPrincipalRole(ctx, db, admin.UID, "SUPERADMIN"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad role err = %v, want SCHEMA_INVALID", err)
	}
	// Unknown principal.
	if _, err := SetPrincipalRole(ctx, db, "usr-missing0000000000", RoleUser); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing principal err = %v, want NOT_FOUND", err)
	}
}

// TestGroupMembership: membership by stable group UID and admission guards.
func TestGroupMembership(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	group := mustCreate(t, db, SourceLocal, TypeGroup, "finance")
	other := mustCreate(t, db, SourceLocal, TypeGroup, "media")
	alice := mustCreate(t, db, SourceLDAP, TypeUser, "alice")
	bob := mustCreate(t, db, SourceLocal, TypeApp, "bob-app")

	// 组可来自不同来源的成员；成员按稳定 UID 引用组。
	if err := AddGroupMember(ctx, db, group.UID, alice.UID); err != nil {
		t.Fatalf("add member: %v", err)
	}
	// Duplicate is typed ALREADY_EXISTS.
	if err := AddGroupMember(ctx, db, group.UID, alice.UID); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate member err = %v, want ALREADY_EXISTS", err)
	}
	// Groups hold users: APP-type members refused, group-type members refused.
	if err := AddGroupMember(ctx, db, group.UID, bob.UID); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("app member err = %v, want SCHEMA_INVALID", err)
	}
	if err := AddGroupMember(ctx, db, group.UID, other.UID); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("nested group err = %v, want SCHEMA_INVALID", err)
	}
	// The subject must be a GROUP.
	if err := AddGroupMember(ctx, db, alice.UID, alice.UID); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("user-as-group err = %v, want SCHEMA_INVALID", err)
	}

	members, err := GroupMembers(ctx, db, group.UID)
	if err != nil || len(members) != 1 || members[0].UID != alice.UID {
		t.Fatalf("members = %+v err=%v, want alice", members, err)
	}
	groups, err := GroupsOfPrincipal(ctx, db, alice.UID)
	if err != nil || len(groups) != 1 || groups[0].UID != group.UID {
		t.Fatalf("groups of alice = %+v err=%v, want finance", groups, err)
	}

	// Removal; removing a non-existent pair is typed NOT_FOUND.
	if err := RemoveGroupMember(ctx, db, group.UID, alice.UID); err != nil {
		t.Fatalf("remove member: %v", err)
	}
	if err := RemoveGroupMember(ctx, db, group.UID, alice.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("remove absent pair err = %v, want NOT_FOUND", err)
	}
	members, err = GroupMembers(ctx, db, group.UID)
	if err != nil || len(members) != 0 {
		t.Fatalf("members after removal = %+v err=%v, want empty membership", members, err)
	}
}

// TestDeleteGuardBlocksReferencedUser: 删除被引用用户被阻断并列出依赖 —
// blockers name the exact 表.列 and evidence; the principal survives.
func TestDeleteGuardBlocksReferencedUser(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	group := mustCreate(t, db, SourceLocal, TypeGroup, "finance")
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	if _, err := SetPrincipalRole(ctx, db, alice.UID, RoleUser); err != nil {
		t.Fatal(err)
	}
	if err := AddGroupMember(ctx, db, group.UID, alice.UID); err != nil {
		t.Fatal(err)
	}
	// v034 会话表的两行(naslo-avp):ACTIVE 行是活引用(阻塞删除),
	// REVOKED 行是死行(不阻塞)——守卫「只有活会话算引用」的收窄钉测。
	stamp := jsonx.FormatTime(time.Now())
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO sessions (token_hash, principal_uid, credential_epoch,
			issued_at, idle_expires_at, absolute_expires_at, state)
			VALUES ('sess-1-active-hash', ?, 1, ?, ?, ?, 'ACTIVE'),
			       ('sess-1-dead-hash', ?, 1, ?, ?, ?, 'REVOKED')`,
			alice.UID, stamp, stamp, stamp,
			alice.UID, stamp, stamp, stamp)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	blockers, err := DeletePrincipal(ctx, db, alice.UID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("delete err = %v, want DEPENDENCY_BLOCKED", err)
	}
	joined := strings.Join(blockers, "\n")
	if !strings.Contains(joined, "sessions.principal_uid") || !strings.Contains(joined, "sess-1-active-hash") {
		t.Fatalf("blockers miss sessions.principal_uid evidence: %v", blockers)
	}
	if strings.Contains(joined, "sess-1-dead-hash") {
		t.Fatalf("REVOKED session row must not block the delete (guard narrowed to ACTIVE): %v", blockers)
	}
	if !strings.Contains(joined, "group_members.member_id") || !strings.Contains(joined, group.UID) {
		t.Fatalf("blockers miss group_members.member_id evidence: %v", blockers)
	}

	// The blocked principal is untouched.
	if _, err := GetPrincipal(ctx, db, alice.UID); err != nil {
		t.Fatalf("blocked delete removed the principal: %v", err)
	}

	// The pre-check surface reports the same list before any delete attempt.
	var pre []string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		pre, err = PrincipalDeletionBlockers(ctx, q, alice.UID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(pre) != len(blockers) {
		t.Fatalf("pre-check blockers = %v, want %v", pre, blockers)
	}

	// Settle both faces, then the delete completes — REVOKED 死行留在表里
	// 也不再生阻塞(收窄的端到端兑现)。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM sessions WHERE token_hash = 'sess-1-active-hash'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := RemoveGroupMember(ctx, db, group.UID, alice.UID); err != nil {
		t.Fatal(err)
	}
	if blockers, err := DeletePrincipal(ctx, db, alice.UID); err != nil || blockers != nil {
		t.Fatalf("settled delete = %v err=%v, want success", blockers, err)
	}
	if _, err := GetPrincipal(ctx, db, alice.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("principal survived delete: %v", err)
	}
}

// TestDeleteGroupWithMembersBlocked: deleting a GROUP that still holds
// members is blocked naming group_members.group_id and the member.
func TestDeleteGroupWithMembersBlocked(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	group := mustCreate(t, db, SourceLocal, TypeGroup, "finance")
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	if err := AddGroupMember(ctx, db, group.UID, alice.UID); err != nil {
		t.Fatal(err)
	}

	blockers, err := DeletePrincipal(ctx, db, group.UID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("delete err = %v, want DEPENDENCY_BLOCKED", err)
	}
	joined := strings.Join(blockers, "\n")
	if !strings.Contains(joined, "group_members.group_id") || !strings.Contains(joined, alice.UID) {
		t.Fatalf("blockers miss group_members.group_id evidence: %v", blockers)
	}
	if _, err := GetPrincipal(ctx, db, group.UID); err != nil {
		t.Fatalf("blocked delete removed the group: %v", err)
	}

	// An empty group deletes.
	if err := RemoveGroupMember(ctx, db, group.UID, alice.UID); err != nil {
		t.Fatal(err)
	}
	if _, err := DeletePrincipal(ctx, db, group.UID); err != nil {
		t.Fatalf("empty group delete: %v", err)
	}
}

// TestDeleteCascadesRoleRow: the product-role row is the principal's own
// attribute — it goes with the principal (CASCADE), and the FK backstops
// against raw deletes leaving orphan rows.
func TestDeleteCascadesRoleRow(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	if _, err := SetPrincipalRole(ctx, db, alice.UID, RoleAdmin); err != nil {
		t.Fatal(err)
	}

	// The FK backstop: a raw delete of a referenced principal fails loudly
	// when the guard is bypassed... except principal_roles, which
	// cascades. A group membership does NOT cascade — it RESTRICTs.
	group := mustCreate(t, db, SourceLocal, TypeGroup, "finance")
	if err := AddGroupMember(ctx, db, group.UID, alice.UID); err != nil {
		t.Fatal(err)
	}
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM principals WHERE id = ?`, alice.UID)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Fatalf("raw delete with membership err = %v, want a FOREIGN KEY failure", err)
	}

	// With the membership settled, the raw delete succeeds AND the role row
	// cascaded away — no orphans.
	if err := RemoveGroupMember(ctx, db, group.UID, alice.UID); err != nil {
		t.Fatal(err)
	}
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM principals WHERE id = ?`, alice.UID)
		return err
	})
	if err != nil {
		t.Fatalf("raw delete after settling: %v", err)
	}
	var roleRows int
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT count(*) FROM principal_roles WHERE principal_id = ?`, alice.UID).Scan(&roleRows)
	}); err != nil {
		t.Fatal(err)
	}
	if roleRows != 0 {
		t.Fatalf("role rows survived the principal: %d", roleRows)
	}
	if _, ok, err := PrincipalRole(ctx, db, alice.UID); ok || err != nil {
		t.Fatalf("role of deleted principal = ok:%v err:%v, want unassigned", ok, err)
	}
}

// TestDeleteUnknownPrincipal: deleting a missing principal is typed
// NOT_FOUND (the guard finds no blockers; the DELETE's 0 rows are not a
// success).
func TestDeleteUnknownPrincipal(t *testing.T) {
	db := mustOpenDB(t)
	blockers, err := DeletePrincipal(context.Background(), db, "usr-missing0000000000")
	if !errs.Is(err, errs.CodeNotFound) || blockers != nil {
		t.Fatalf("delete missing = %v err=%v, want NOT_FOUND", blockers, err)
	}
}

// TestMigrationV3PreservesV2Rows: a database left at v2 with principals
// rows upgrades to v3 — the skeleton rows survive the UNIQUE(name) →
// UNIQUE(source,name) rebuild with the documented LOCAL/USER/ACTIVE
// mapping, and the new constraints hold afterwards.
func TestMigrationV3PreservesV2Rows(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade-v2.db")

	// Hand-build a v2 database with one legacy principal row.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	stamp := jsonx.FormatTime(time.Now())
	if _, err := raw.Exec(migrations.Chain()[0].SQL); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(migrations.Chain()[1].SQL); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO nas_meta (singleton, schema_version, db_incarnation, created_at)
		VALUES (1, 2, ?, ?)`, "incarnation-0000000000000000000000", stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO principals (id, name, created_at)
		VALUES ('usr-legacyadmin00000000', 'admin', ?)`, stamp); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	// Opening under the production chain applies v3 as an upgrade step.
	db, err := sqlite.Open(sqlite.Config{Path: path})
	if err != nil {
		t.Fatalf("upgrade open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	p, err := FindPrincipal(ctx, db, SourceLocal, "admin")
	if err != nil {
		t.Fatalf("legacy row lost: %v", err)
	}
	if p.UID != "usr-legacyadmin00000000" || p.Type != TypeUser || p.State != StateActive {
		t.Fatalf("legacy row mapping wrong: %+v", p)
	}

	// The rebuilt table enforces the new vocabulary and natural key.
	_, err = CreatePrincipal(ctx, db, PrincipalSpec{Source: SourceAD, Type: TypeUser, Name: "admin"})
	if err != nil {
		t.Fatalf("same name under a different source must be legal: %v", err)
	}
}

// TestCreatePrincipalWithUID: the caller-minted-uid insert path (naslo-uww,
// bootstrap.AdminProvisioner's landing) lands the row under exactly the uid
// the caller supplies and shares every discipline with CreatePrincipal
// (vocabulary validation, RowsAffected 两段式, typed ALREADY_EXISTS).
func TestCreatePrincipalWithUID(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	// A file-store-minted admin uid (auth.Bootstrap mints "usr-" ids).
	uid := ids.NewUID("usr-")
	p, err := CreatePrincipalWithUID(ctx, db, uid, PrincipalSpec{Source: SourceLocal, Type: TypeUser, Name: "admin"})
	if err != nil {
		t.Fatalf("create with uid: %v", err)
	}
	if p.UID != uid {
		t.Fatalf("row landed under %s, want the caller uid %s", p.UID, uid)
	}
	if p.Source != SourceLocal || p.Type != TypeUser || p.Name != "admin" || p.State != StateActive {
		t.Fatalf("defaults/spec not honored: %+v", p)
	}
	got, err := GetPrincipal(ctx, db, uid)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.UID != uid || got.Name != "admin" {
		t.Fatalf("round trip mismatch: %+v", got)
	}

	// The (source, name) natural key guards the caller-supplied path too.
	if _, err := CreatePrincipalWithUID(ctx, db, ids.NewUID("usr-"),
		PrincipalSpec{Source: SourceLocal, Type: TypeUser, Name: "admin"}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate name err = %v, want ALREADY_EXISTS", err)
	}

	// The primary key guards the caller-supplied path too: the uid is
	// consumed by the first row, a second spec cannot claim it.
	if _, err := CreatePrincipalWithUID(ctx, db, uid,
		PrincipalSpec{Source: SourceLocal, Type: TypeUser, Name: "root"}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("reused uid err = %v, want ALREADY_EXISTS", err)
	}

	list, err := ListPrincipals(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("list = %d rows, want 1 (rejected inserts wrote nothing)", len(list))
	}
}

// TestCreatePrincipalWithUIDValidation: a caller uid must carry the type's
// own prefix and the ids alphabet — a "grp-" uid never inserts a USER, an
// empty/short suffix and out-of-alphabet bytes are refused before any row
// is written.
func TestCreatePrincipalWithUIDValidation(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	user := PrincipalSpec{Source: SourceLocal, Type: TypeUser, Name: "admin"}
	for _, uid := range []string{
		"",            // empty
		"usr-",        // prefix with empty suffix
		"admin",       // no prefix at all
		"grp-abc",     // another type's prefix
		"usr-abc def", // whitespace
		"usr-abc\tx",  // control byte
		"usr-abc!def", // outside the base64url alphabet
		"usr-中文",      // non-ASCII
		"usrabc-def",  // prefix missing its dash
	} {
		if _, err := CreatePrincipalWithUID(ctx, db, uid, user); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("uid %q err = %v, want SCHEMA_INVALID", uid, err)
		}
	}
	// The ids alphabet (raw-URL base64: letters, digits, '-' and '_') is
	// accepted; the type prefix of GROUP is honored for GROUP specs.
	if _, err := CreatePrincipalWithUID(ctx, db, "usr-ab_c-1", user); err != nil {
		t.Fatalf("ids-alphabet uid rejected: %v", err)
	}
	if _, err := CreatePrincipalWithUID(ctx, db, ids.NewUID("grp-"),
		PrincipalSpec{Source: SourceLocal, Type: TypeGroup, Name: "finance"}); err != nil {
		t.Fatalf("group-prefixed uid for GROUP rejected: %v", err)
	}
	list, err := ListPrincipals(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("list = %d rows, want 2 accepted inserts only", len(list))
	}
}
