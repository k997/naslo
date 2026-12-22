package auth

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// testPassword is long enough for the policy and shared by the credential
// tests to limit full-cost derivations.
const testPassword = "correct horse battery staple"

// mustDerive 是 DeriveCredential 的装置形(D-12 预派生腿)。
func mustDerive(t *testing.T, password string) DerivedCredential {
	t.Helper()
	cred, err := DeriveCredential(password)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	return cred
}

// --- DB 测试装置 -----------------------------------------------------------
//
// naslo-avp 起 auth 的测试面是 DB:每测试一个 bootstrap 控制库(全链迁移,
// 含 v034 identity_credentials/sessions)+ master key + 文件窗 store。
// 时间不注入时钟:凭据面用显式 now 参数,会话面方法自带 now。

// openTestControlDBAt 在给定路径打开控制库(全链迁移,含 v034)。
func openTestControlDBAt(t *testing.T, path string) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      path,
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// openTestControlDB 打开每测试独立的控制库(参考 notify/fixture_test.go
// 的 openControlDB:Bootstrap:true 跑全链迁移,cleanup 关闭)。
func openTestControlDB(t *testing.T) *sqlite.DB {
	t.Helper()
	return openTestControlDBAt(t, filepath.Join(t.TempDir(), "control.db"))
}

// openTestControlDBAtNoMigrate 重开一个已迁移的既有库文件(观察盘上真相
// 用;迁移已落,不再执行)。
func openTestControlDBAtNoMigrate(t *testing.T, path string) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: path, Bootstrap: false})
	if err != nil {
		t.Fatalf("reopen control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// mustMasterKey 每测试一把独立 master key(0600 文件,LoadOrCreate 幂等)。
func mustMasterKey(t *testing.T) *identity.MasterKey {
	t.Helper()
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(t.TempDir(), identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	return mk
}

// testWorld 是带控制库的测试世界。
type testWorld struct {
	t      *testing.T
	ctx    context.Context
	dir    string
	dbPath string
	db     *sqlite.DB
	mk     *identity.MasterKey
	s      *Store
}

// newTestWorld 装配标准世界:文件窗 admin + 控制库 + master key,并把
// admin 镜像进 principals 行(生产 EnsureAdmin 同款;生命周期权威在 DB,
// 装载后立即可用)。
func newTestWorld(t *testing.T) *testWorld {
	t.Helper()
	dir := t.TempDir()
	w := &testWorld{
		t:      t,
		ctx:    context.Background(),
		dir:    dir,
		dbPath: filepath.Join(t.TempDir(), "control.db"),
		mk:     mustMasterKey(t),
	}
	w.db = openTestControlDBAt(t, w.dbPath)
	w.s = mustBootstrapDB(t, dir, w.db, w.mk)
	w.ensureAdminRow()
	return w
}

// newTestStore 是只要 *Store 的测试的捷径。
func newTestStore(t *testing.T) *Store {
	t.Helper()
	return newTestWorld(t).s
}

// mustBootstrapDB 在既有 dir/db/mk 上装配文件窗(重载/恢复场景用)。
func mustBootstrapDB(t *testing.T, dir string, db *sqlite.DB, mk *identity.MasterKey) *Store {
	t.Helper()
	s, err := Bootstrap(dir, db, mk)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	return s
}

// ensureAdminRow 把文件窗 admin 记录镜像成 principals 行(LOCAL/USER,
// 名即登录名;幂等)。
func (w *testWorld) ensureAdminRow() {
	w.t.Helper()
	uid, loginName, ok := w.s.BootstrapIdentity()
	if !ok {
		return // 已认领:无 live bootstrap 记录可镜像
	}
	if _, err := identity.CreatePrincipalWithUID(w.ctx, w.db, uid, identity.PrincipalSpec{
		Source: identity.SourceLocal,
		Type:   identity.TypeUser,
		Name:   loginName,
	}); err != nil && !errs.Is(err, errs.CodeAlreadyExists) {
		w.t.Fatalf("mirror admin principal row: %v", err)
	}
}

// dbCreatePrincipal 建一个可用主体行(LOCAL/USER/ACTIVE)。
func (w *testWorld) dbCreatePrincipal(uid, name string) {
	w.t.Helper()
	if _, err := identity.CreatePrincipalWithUID(w.ctx, w.db, uid, identity.PrincipalSpec{
		Source: identity.SourceLocal,
		Type:   identity.TypeUser,
		Name:   name,
	}); err != nil {
		w.t.Fatalf("create principal %s: %v", uid, err)
	}
}

// dbDeletePrincipalRow 直接删除权威行——D-20「行删除」的施加动作(被删
// 世界不需要删除守卫的礼貌;守卫语义归 identity 域自己的测试)。
func (w *testWorld) dbDeletePrincipalRow(uid string) {
	w.t.Helper()
	err := w.db.Mutate(w.ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(w.ctx, `DELETE FROM principals WHERE id = ?`, uid)
		return err
	})
	if err != nil {
		w.t.Fatalf("delete principal row %s: %v", uid, err)
	}
}

// dbSetPrincipalState 翻转主体行生命周期——D-20「DISABLED」的施加动作。
func (w *testWorld) dbSetPrincipalState(uid, state string) {
	w.t.Helper()
	if err := identity.SetPrincipalState(w.ctx, w.db, uid, state); err != nil {
		w.t.Fatalf("set principal %s state %s: %v", uid, state, err)
	}
}

// dbBumpCredentialEpoch 绕过凭据面直接改行——epoch 腰带钉的施加动作
// (改代次不经钩子:模拟「凭据面之外的漂移」,Resolve 每请求代次门必须
// 自愈)。
func (w *testWorld) dbBumpCredentialEpoch(uid string, epoch int64) {
	w.t.Helper()
	err := w.db.Mutate(w.ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(w.ctx,
			`UPDATE identity_credentials SET credential_epoch = ? WHERE principal_uid = ?`, epoch, uid)
		return err
	})
	if err != nil {
		w.t.Fatalf("bump credential epoch of %s: %v", uid, err)
	}
}

// dbCredentialEpoch 读回凭据行代次(写后必观察)。
func (w *testWorld) dbCredentialEpoch(uid string) int64 {
	w.t.Helper()
	epoch, err := readCredentialEpoch(w.ctx, w.db, uid)
	if err != nil {
		w.t.Fatalf("read credential epoch of %s: %v", uid, err)
	}
	return epoch
}

// dbCredentialRowExists 报告凭据行是否存在(补偿后的「行已死」观察)。
func (w *testWorld) dbCredentialRowExists(uid string) bool {
	w.t.Helper()
	_, ok, err := readCredentialRow(w.ctx, w.db, uid)
	if err != nil {
		w.t.Fatalf("read credential row of %s: %v", uid, err)
	}
	return ok
}

// dbSecretBlobCount 统计某 ref 的密封 blob 行数(密封落库形状钉)。
func (w *testWorld) dbSecretBlobCount(ref string) int {
	w.t.Helper()
	var n int
	err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(w.ctx,
			`SELECT count(*) FROM secret_blobs WHERE secret_uid = ?`, ref).Scan(&n)
	})
	if err != nil {
		w.t.Fatalf("count secret blobs of %s: %v", ref, err)
	}
	return n
}

// dbSecretUpdatedAt 读回 blob 行的 updated_at(写后必观察:回写时刻必须
// 等于动词注入的时钟,不得取墙钟——naslo-ju8xx②)。
func (w *testWorld) dbSecretUpdatedAt(ref string) string {
	w.t.Helper()
	var at string
	err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(w.ctx,
			`SELECT updated_at FROM secret_blobs WHERE secret_uid = ?`, ref).Scan(&at)
	})
	if err != nil {
		w.t.Fatalf("read secret_blobs.updated_at of %s: %v", ref, err)
	}
	return at
}

// injectCredentialRowWriteFailure 注入「仅凭据行写腿失败」的确定性缝
// (naslo-pwtn):identity_credentials 上的 UPDATE 一律被触发器 ABORT;
// SELECT 与 secret_blobs 的写不受影响——这正是密封与行写拆两个事务时,
// 密封已提交而行写崩溃的窗口。对照 TestTOTPDBWriteFailureLeavesNoHalfState
// 的整库关库注入:那边两腿一起失败,覆盖不到本窗口。
func injectCredentialRowWriteFailure(t *testing.T, w *testWorld) {
	t.Helper()
	err := w.db.Mutate(w.ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(w.ctx, `CREATE TRIGGER fail_credential_row_write
			BEFORE UPDATE ON identity_credentials
			BEGIN SELECT RAISE(ABORT, 'injected credential-row write failure'); END`)
		return err
	})
	if err != nil {
		t.Fatalf("install credential-row write failure trigger: %v", err)
	}
}

// liftCredentialRowWriteFailure 解除上述注入(恢复腿观察用)。
func liftCredentialRowWriteFailure(t *testing.T, w *testWorld) {
	t.Helper()
	err := w.db.Mutate(w.ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(w.ctx, `DROP TRIGGER fail_credential_row_write`)
		return err
	})
	if err != nil {
		t.Fatalf("drop credential-row write failure trigger: %v", err)
	}
}

// dbSessionState 读回某 raw token 会话行的持久化状态(懒标观察)。
func (w *testWorld) dbSessionState(rawToken string) string {
	w.t.Helper()
	var state string
	err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(w.ctx,
			`SELECT state FROM sessions WHERE token_hash = ?`, TokenHashHex(rawToken)).Scan(&state)
	})
	if err != nil {
		w.t.Fatalf("read session state: %v", err)
	}
	return state
}

// dbSessionRowCount 统计主体的会话行数(含死行)。
func (w *testWorld) dbSessionRowCount(principalUID string) int {
	w.t.Helper()
	var n int
	err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(w.ctx,
			`SELECT count(*) FROM sessions WHERE principal_uid = ?`, principalUID).Scan(&n)
	})
	if err != nil {
		w.t.Fatalf("count session rows: %v", err)
	}
	return n
}

// seedAuditActor 是装置 seed 的审计 actor(管理面形状;与业务断言按 actor
// 过滤的审计行互不干扰——mustAuthAuditRow 按 (action, actor) 取行)。
const seedAuditActor = "u-admin"

// seedCredential 是测试装置的口令前置(首建/重置皆可,返回落库 epoch):
// naslo-9i7n 起非审计凭据写族已删,装置与生产同路——派生在写事务外
// (D-12),走生产唯一凭据写面 EstablishDerivedCredentialAudited 落行。
func (w *testWorld) seedCredential(uid, password string, now time.Time) int64 {
	w.t.Helper()
	cred, err := DeriveCredential(password)
	if err != nil {
		w.t.Fatalf("derive credential for %s: %v", uid, err)
	}
	epoch, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, uid, cred, now, seedAuditActor)
	if err != nil {
		w.t.Fatalf("seed credential for %s: %v", uid, err)
	}
	return epoch
}

// addPrincipal creates a second usable principal the way the credential
// surface does (first establishment, epoch 1) — sessions tests need more
// than one actor to pin the per-principal revocation scope.
func (w *testWorld) addPrincipal(uid, name string) int64 {
	w.t.Helper()
	w.dbCreatePrincipal(uid, name)
	return w.seedCredential(uid, testPassword, t0)
}

func mustBootstrap(t *testing.T, dir string) *Store {
	t.Helper()
	return mustBootstrapDB(t, dir, openTestControlDB(t), mustMasterKey(t))
}

// TestEstablishDerivedCredentialAuditedEnablesPasswordLogin 是原
// TestSetCredentialEnablesPasswordLogin 的映射(naslo-9i7n:SetCredential
// 非审计族删除,首建启用密码登录的断言走生产唯一写面 Audited 变体)。
func TestEstablishDerivedCredentialAuditedEnablesPasswordLogin(t *testing.T) {
	w := newTestWorld(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	admin := w.s.AdminToken()
	p, ok := w.s.Authenticate(admin)
	if !ok {
		t.Fatal("bearer auth broken")
	}
	cred, err := DeriveCredential(testPassword)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	epoch, established, err := w.s.EstablishDerivedCredentialAudited(w.ctx, p.UID, cred, now, seedAuditActor)
	if err != nil || epoch != 1 || !established {
		t.Fatalf("audited establish: epoch=%d established=%v err=%v", epoch, established, err)
	}
	got, epoch2, ok := w.s.AuthenticatePassword(w.ctx, "admin", testPassword)
	if !ok || got.UID != p.UID || epoch2 != 1 {
		t.Fatalf("login: principal=%+v epoch=%d ok=%v", got, epoch2, ok)
	}
	// Wrong password and unknown user are the same public answer.
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "admin", "wrong password entirely"); ok {
		t.Fatal("wrong password accepted")
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "nobody-here", testPassword); ok {
		t.Fatal("unknown user accepted")
	}
	_ = admin
}

// TestSealedPasswordShape pins the sealed-at-rest shape of the password
// material: the deterministic ref carries the blob (purpose-bound), the
// open round-trip returns the exact PHC, and a wrong master key refuses
// typed (凭据材料在库里只以密封形态存在).
func TestSealedPasswordShape(t *testing.T) {
	w := newTestWorld(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p, _ := w.s.Authenticate(w.s.AdminToken())
	prepared, err := DeriveCredential(testPassword)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if _, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, p.UID, prepared, now, seedAuditActor); err != nil {
		t.Fatalf("audited establish: %v", err)
	}
	ref := passwordRef(p.UID)
	if n := w.dbSecretBlobCount(ref); n != 1 {
		t.Fatalf("secret_blobs rows for %s = %d, want 1", ref, n)
	}
	// 往返:开封即派生时那串 PHC(逐字节)。
	phc, err := identity.OpenSecret(w.ctx, w.db, w.mk, ref, purposePassword)
	if err != nil {
		t.Fatalf("OpenSecret: %v", err)
	}
	if string(phc) != prepared.Hash() {
		t.Fatalf("round-trip PHC = %q, want the pre-derived %q", phc, prepared.Hash())
	}
	// purpose 绑定:换用途开封一律拒绝(AD 绑定不可跨用途)。
	if _, err := identity.OpenSecret(w.ctx, w.db, w.mk, ref, purposeTOTP); !errs.Is(err, identity.CodeSecretKeyInvalid) {
		t.Fatalf("cross-purpose open err = %v, want typed SECRET_KEY_INVALID", err)
	}
	// 篡改密钥:换一把 master key 开封拒绝 typed(密钥与密封数据分离保存,
	// 错钥不解密)。
	other := mustMasterKey(t)
	if _, err := identity.OpenSecret(w.ctx, w.db, other, ref, purposePassword); !errs.Is(err, identity.CodeSecretKeyInvalid) {
		t.Fatalf("wrong-key open err = %v, want typed SECRET_KEY_INVALID", err)
	}
}

// TestCredentialResetBumpsEpochAndInvalidatesOldPassword pins the epoch
// mechanics over the DB face.
func TestCredentialResetBumpsEpochAndInvalidatesOldPassword(t *testing.T) {
	w := newTestWorld(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p, _ := w.s.Authenticate(w.s.AdminToken())
	if epoch := w.seedCredential(p.UID, testPassword, now); epoch != 1 {
		t.Fatalf("seed epoch = %d, want 1", epoch)
	}
	rotated, err := DeriveCredential("another fine password indeed")
	if err != nil {
		t.Fatalf("derive rotated: %v", err)
	}
	epoch, established, err := w.s.EstablishDerivedCredentialAudited(w.ctx, p.UID, rotated, now.Add(time.Minute), seedAuditActor)
	if err != nil || epoch != 2 || established {
		t.Fatalf("reset: epoch=%d established=%v err=%v", epoch, established, err)
	}
	if got, err := w.s.CredentialEpoch(w.ctx, p.UID); err != nil || got != 2 {
		t.Fatalf("CredentialEpoch = %d, %v; want 2", got, err)
	}
	// 写后必观察:重密封是同一 ref 的版本替换,不新增行。
	if n := w.dbSecretBlobCount(passwordRef(p.UID)); n != 1 {
		t.Fatalf("secret_blobs rows after reset = %d, want 1 (re-seal replaces)", n)
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "admin", testPassword); ok {
		t.Fatal("old password accepted after reset")
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "admin", "another fine password indeed"); !ok {
		t.Fatal("new password refused")
	}
}

// TestEstablishDerivedCredentialAuditedRowWriteFailureKeepsOldPassword 是
// naslo-9i7n 的钉测(红测 TestCredentialResetRowWriteFailureKeepsOldPassword
// 的映射:红测对准已删除的 SetCredential 两段式,Inject 同款失败断言本测——
// 管理面重置方向的单事务语义)。passwordRef 是确定性 ref,重密封是同 ref
// 版本替换;若密封与行写拆两个事务,行写失败(触发器 ABORT)时 blob 已被
// 新口令哈希替换而行保持旧 epoch:旧口令死、『重置失败』的新口令反而活着。
// 注入仅行写腿失败,断言:重置失败后旧口令照常登录、失败口令拒绝、epoch
// 原样、blob 仍 1 行(密封随整支回滚);注入解除后同一重置原样成功。
func TestEstablishDerivedCredentialAuditedRowWriteFailureKeepsOldPassword(t *testing.T) {
	w := newTestWorld(t)
	now := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	p, _ := w.s.Authenticate(w.s.AdminToken())
	if epoch := w.seedCredential(p.UID, testPassword, now); epoch != 1 {
		t.Fatalf("seed epoch = %d, want 1", epoch)
	}
	rotated, err := DeriveCredential("another fine password indeed")
	if err != nil {
		t.Fatalf("derive rotated: %v", err)
	}

	injectCredentialRowWriteFailure(t, w)
	if _, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, p.UID, rotated, now.Add(time.Minute), seedAuditActor); err == nil {
		t.Fatal("audited reset succeeded despite the injected credential-row write failure")
	}
	// 单事务语义(密封与行写同生共死):旧口令照常登录,失败口令拒绝。
	if _, epoch, ok := w.s.AuthenticatePassword(w.ctx, "admin", testPassword); !ok || epoch != 1 {
		t.Fatalf("OLD password after failed reset: ok=%v epoch=%d (the seal outran the row write — half-state)", ok, epoch)
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "admin", "another fine password indeed"); ok {
		t.Fatal("the FAILED reset's password authenticates (half-state)")
	}
	if got := w.dbCredentialEpoch(p.UID); got != 1 {
		t.Fatalf("epoch after failed reset = %d, want 1", got)
	}
	if n := w.dbSecretBlobCount(passwordRef(p.UID)); n != 1 {
		t.Fatalf("secret_blobs rows after failed reset = %d, want 1 (the seal rolled back WITH the transaction)", n)
	}

	// 注入解除:同一重置原样成功,此后才换钥。
	liftCredentialRowWriteFailure(t, w)
	epoch, established, err := w.s.EstablishDerivedCredentialAudited(w.ctx, p.UID, rotated, now.Add(2*time.Minute), seedAuditActor)
	if err != nil || epoch != 2 || established {
		t.Fatalf("retry reset: epoch=%d established=%v err=%v", epoch, established, err)
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "admin", "another fine password indeed"); !ok {
		t.Fatal("the rotated password does not authenticate after the successful reset")
	}
}

// TestRotateOwnPasswordAuditedRowWriteFailureKeepsOldPassword 与上一测同款
// 注入,对准自助改密写半(RotateOwnPasswordAudited)——两条生产腿共用同一
// 单 Mutate 范式,各自钉死不留豁口。
func TestRotateOwnPasswordAuditedRowWriteFailureKeepsOldPassword(t *testing.T) {
	w := newTestWorld(t)
	now := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	uid := "usr-rotateownfail"
	w.dbCreatePrincipal(uid, "rotateownfail")
	w.seedCredential(uid, testPassword, now)
	rotated, err := DeriveCredential(rotateTestNewPassword)
	if err != nil {
		t.Fatalf("derive rotated: %v", err)
	}

	injectCredentialRowWriteFailure(t, w)
	if _, err := w.s.RotateOwnPasswordAudited(w.ctx, uid, rotated, now.Add(time.Minute)); err == nil {
		t.Fatal("rotation succeeded despite the injected credential-row write failure")
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "rotateownfail", testPassword); !ok {
		t.Fatal("the OLD password stopped verifying behind a failed rotation (half-state)")
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "rotateownfail", rotateTestNewPassword); ok {
		t.Fatal("the FAILED rotation's password authenticates (half-state)")
	}
	if got := w.dbCredentialEpoch(uid); got != 1 {
		t.Fatalf("epoch after failed rotation = %d, want 1", got)
	}

	liftCredentialRowWriteFailure(t, w)
	epoch, err := w.s.RotateOwnPasswordAudited(w.ctx, uid, rotated, now.Add(2*time.Minute))
	if err != nil || epoch != 2 {
		t.Fatalf("retry rotation: epoch=%d err=%v", epoch, err)
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "rotateownfail", rotateTestNewPassword); !ok {
		t.Fatal("the rotated password does not authenticate after the successful rotation")
	}
}

// TestCredentialPolicyRefusalLeavesCredentialUntouched 是原
// TestSetCredentialPolicyRefusalLeavesCredentialUntouched 的映射
// (naslo-9i7n):策略拒绝发生在 DeriveCredential(任何写之前),拒绝后旧
// 凭据原样、epoch 不动。
func TestCredentialPolicyRefusalLeavesCredentialUntouched(t *testing.T) {
	w := newTestWorld(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p, _ := w.s.Authenticate(w.s.AdminToken())
	if epoch := w.seedCredential(p.UID, testPassword, now); epoch != 1 {
		t.Fatalf("seed epoch = %d, want 1", epoch)
	}
	if _, err := DeriveCredential("short"); err == nil {
		t.Fatal("short password accepted")
	}
	// The old credential still works and the epoch is unchanged.
	if _, epoch, ok := w.s.AuthenticatePassword(w.ctx, "admin", testPassword); !ok || epoch != 1 {
		t.Fatalf("after refusal: ok=%v epoch=%d, want true/1", ok, epoch)
	}
}

func TestCredentialPersistsAcrossReload(t *testing.T) {
	dir := t.TempDir()
	db := openTestControlDB(t)
	mk := mustMasterKey(t)
	s := mustBootstrapDB(t, dir, db, mk)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p, _ := s.Authenticate(s.AdminToken())
	if _, err := identity.CreatePrincipalWithUID(ctx, db, p.UID, identity.PrincipalSpec{
		Source: identity.SourceLocal, Type: identity.TypeUser, Name: "admin",
	}); err != nil {
		t.Fatalf("mirror admin row: %v", err)
	}
	if _, _, err := s.EstablishDerivedCredentialAudited(ctx, p.UID, mustDerive(t, testPassword), now, seedAuditActor); err != nil {
		t.Fatalf("seed credential: %v", err)
	}
	// 重载 = 同一控制库上新装配(进程重启的形状);文件窗原样装载。
	reloaded := mustBootstrapDB(t, dir, db, mk)
	if got, err := reloaded.CredentialEpoch(ctx, p.UID); err != nil || got != 1 {
		t.Fatalf("reloaded epoch = %d, %v; want 1", got, err)
	}
	if _, _, ok := reloaded.AuthenticatePassword(ctx, "admin", testPassword); !ok {
		t.Fatal("password login broken after reload")
	}
	// 文件窗仍是 0600(bootstrap 窗口的受限文件纪律不变)。
	info, err := os.Stat(filepath.Join(dir, PrincipalsFileName))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("store file mode = %v, want 0600", info.Mode().Perm())
	}
}

// TestLegacyFieldsToleratedAndDead is the naslo-avp backward-compatibility
// pin, rewritten for the migrated world: an old principals.json carrying
// state/rights/credential/totp fields LOADS (tolerated, DisallowUnknownFields
// satisfied by the retained tags) and the material is DEAD — the file facts
// are never used (lifecycle/epoch answers come from the DB), never re-written
// (a later persist serializes only the window fields), and the record
// authenticates as a bearer regardless of a legacy DISABLED state (文件不再
// 是生命周期权威).
func TestLegacyFieldsToleratedAndDead(t *testing.T) {
	dir := t.TempDir()
	db := openTestControlDB(t)
	mk := mustMasterKey(t)
	legacyDoc := `{"principals":[{"uid":"usr-legacyadmin000000000","name":"admin","loginName":"admin",
		"token":"abcd1234","state":"DISABLED","rights":["system.manage"],
		"credential":{"algorithm":"argon2id","hash":"$argon2id$v=19$m=8,t=1,p=1$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"epoch":7,"updatedAt":"2026-01-01T00:00:00.000000000Z"},
		"totp":{"secret":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","algorithm":"SHA1","digits":6,"period":30,"state":"ACTIVE","createdAt":"2026-01-01T00:00:00.000000000Z"},
		"numericId":41}]}`
	writeRawStore(t, dir, legacyDoc)

	s, err := Bootstrap(dir, db, mk)
	if err != nil {
		t.Fatalf("legacy file refused: %v", err)
	}
	// 容忍:遗留字段解析后即丢弃,内存里没有可用的旧事实。
	if got := s.entries[0].State; got != "" {
		t.Fatalf("legacy state survived the load: %q", got)
	}
	if s.entries[0].Credential != nil || s.entries[0].TOTP != nil || s.entries[0].Rights != nil {
		t.Fatal("legacy material survived the load")
	}
	// 不使用:生命周期/epoch 的回答来自 DB,文件值(即使 DISABLED/epoch 7)
	// 不参与。
	if _, ok, err := s.LookupUID(context.Background(), "usr-legacyadmin000000000"); err != nil || ok {
		t.Fatalf("LookupUID on a legacy uid = ok:%v err:%v, want false nil (no DB row)", ok, err)
	}
	if epoch, err := s.CredentialEpoch(context.Background(), "usr-legacyadmin000000000"); err != nil || epoch != 0 {
		t.Fatalf("CredentialEpoch on a legacy uid = %d, %v; want 0 (file epoch 7 is dead)", epoch, err)
	}
	if _, ok := s.Authenticate("abcd1234"); !ok {
		t.Fatal("legacy bearer refused despite a legacy DISABLED state (file state is not a fact)")
	}
	// 绝不再写回:一次 persist(mint-stamp 迁移路径)后的文件只含窗口字段。
	recs, err := readPrincipalsFile(filepath.Join(dir, PrincipalsFileName))
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	buf, err := json.Marshal(recs)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, banned := range []string{"credential", "totp", "rights", "state"} {
		if bytes.Contains(buf, []byte(`"`+banned+`"`)) {
			t.Fatalf("persisted window file contains the legacy field %q:\n%s", banned, buf)
		}
	}
	// numericId 是窗口字段,活着(D-21 floor 镜像;分配器的对账源在
	// allocator 的 DB 侧,不再由本包导出读取)。
	if s.entries[0].NumericID != 41 {
		t.Fatalf("numericId mirror = %d, want the persisted 41", s.entries[0].NumericID)
	}
}

// TestCredentialPrincipalGateRefusals 是原 TestSetCredentialUnknownUID 的
// 映射(naslo-9i7n):主体门(NOT_FOUND/PERMISSION_DENIED)在
// EstablishDerivedCredentialAudited 同闸。
func TestCredentialPrincipalGateRefusals(t *testing.T) {
	w := newTestWorld(t)
	cred := mustDerive(t, testPassword)
	if _, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, "usr-missing", cred, time.Now(), seedAuditActor); err == nil {
		t.Fatal("credential establishment for unknown UID accepted")
	}
	// The unknown-UID refusal is typed NOT_FOUND (the principals row is the
	// lifecycle authority).
	if _, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, "usr-missing", cred, time.Now(), seedAuditActor); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown UID err = %v, want NOT_FOUND", err)
	}
	// 生命周期拒绝:行在但 DISABLED 不收凭据。
	w.dbCreatePrincipal("usr-disabled0000", "disabled")
	w.dbSetPrincipalState("usr-disabled0000", identity.StateDisabled)
	if _, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, "usr-disabled0000", cred, time.Now(), seedAuditActor); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("disabled principal err = %v, want PERMISSION_DENIED", err)
	}
}

func TestPrincipalByUID(t *testing.T) {
	w := newTestWorld(t)
	p, _ := w.s.Authenticate(w.s.AdminToken())
	got, ok, err := w.s.PrincipalByUID(w.ctx, p.UID)
	if err != nil || !ok || got.UID != p.UID || got.Name != "admin" {
		t.Fatalf("PrincipalByUID = %+v ok=%v err=%v", got, ok, err)
	}
	if _, ok, err := w.s.PrincipalByUID(w.ctx, "usr-none"); err != nil || ok {
		t.Fatalf("unknown UID resolved: ok=%v err=%v", ok, err)
	}
	// DISABLED 不解析(与未知同答案,无生命周期枚举)。
	w.dbSetPrincipalState(p.UID, identity.StateDisabled)
	if _, ok, err := w.s.PrincipalByUID(w.ctx, p.UID); err != nil || ok {
		t.Fatalf("DISABLED UID resolved: ok=%v err=%v", ok, err)
	}
}

func TestClaimBootstrapTokenOneTimeAtomic(t *testing.T) {
	w := newTestWorld(t)
	s := w.s
	token := s.AdminToken()
	if token == "" {
		t.Fatal("no bootstrap token")
	}
	if s.ClaimBootstrapToken("not-the-token") {
		t.Fatal("wrong token claimed")
	}
	if !s.ClaimBootstrapToken(token) {
		t.Fatal("correct token refused")
	}
	if s.ClaimBootstrapToken(token) {
		t.Fatal("token claimed twice")
	}
	if got := s.AdminToken(); got != "" {
		t.Fatalf("AdminToken after claim = %q", got)
	}
	if _, ok := s.Authenticate(token); ok {
		t.Fatal("bearer auth still accepts the claimed token")
	}
	// Concurrent claim attempts: exactly one wins.
	w2 := newTestWorld(t)
	tok := w2.s.AdminToken()
	var wg sync.WaitGroup
	wins := make([]bool, 8)
	for i := range wins {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			wins[i] = w2.s.ClaimBootstrapToken(tok)
		}(i)
	}
	wg.Wait()
	won := 0
	for _, w := range wins {
		if w {
			won++
		}
	}
	if won != 1 {
		t.Fatalf("concurrent claims won by %d callers, want exactly 1", won)
	}
}

// TestClaimBootstrapForAdoptionRebindsAndRollbackRestores pins the D-24a
// store primitives over the migrated world: the adoption claim re-points
// the window record at the established principal (uid + numeric mirror),
// seals the password under the adopted uid, and RollbackBootstrapClaim
// restores the exact pre-claim content AND kills the credential row the
// claim wrote (文件还原+行删除,两半都死) so a failed establishment never
// strands a half-claimed world. A wrong token cannot compensate; a restart
// has no compensation image by construction.
func TestClaimBootstrapForAdoptionRebindsAndRollbackRestores(t *testing.T) {
	w := newTestWorld(t)
	s := w.s
	now := time.Date(2026, 9, 22, 4, 30, 0, 0, time.UTC)
	token := s.AdminToken()
	freshUID, loginName, live := s.BootstrapIdentity()
	if !live || freshUID == "" || loginName != "admin" {
		t.Fatalf("BootstrapIdentity = %q/%q live=%v, want the live bootstrap record", freshUID, loginName, live)
	}

	// 被收编主体:DB 行在(LOCAL/USER/admin),无凭据行(尚未建立)。登录名
	// 唯一(UNIQUE(source,name)):先撤下 fixture 镜像的 fresh admin 行,
	// 收编目标顶着同一个登录名。
	w.dbDeletePrincipalRow(freshUID)
	w.dbCreatePrincipal("usr-established", "admin")

	// Adoption claim: the record re-points at the established principal.
	p, epoch, ok := s.ClaimBootstrapWithPasswordForAdoption(w.ctx, token, testPassword, "usr-established", 1001, now)
	if !ok || p.UID != "usr-established" {
		t.Fatalf("adopt claim = %+v ok=%v, want the ADOPTED uid", p, ok)
	}
	if epoch != 1 {
		t.Fatalf("adopt epoch = %d, want 1", epoch)
	}
	// 写后必观察:凭据行落在被收编 uid 名下,材料密封成 blob。
	if !w.dbCredentialRowExists("usr-established") || w.dbCredentialEpoch("usr-established") != 1 {
		t.Fatal("adoption claim did not write the credential row")
	}
	if n := w.dbSecretBlobCount(passwordRef("usr-established")); n != 1 {
		t.Fatalf("password blob rows = %d, want 1", n)
	}
	// The fresh mint uid is gone (window record re-pointed; the DB never
	// carried it).
	if _, ok, err := s.PrincipalByUID(w.ctx, freshUID); err != nil || ok {
		t.Fatalf("the minted fresh uid survived the rebind: ok=%v err=%v", ok, err)
	}
	// The adopted identity authenticates by password (DB chain).
	if got, gotEpoch, ok := s.AuthenticatePassword(w.ctx, "admin", testPassword); !ok || got.UID != "usr-established" || gotEpoch != 1 {
		t.Fatalf("post-adopt login = %+v epoch=%d ok=%v, want the adopted uid at epoch 1", got, gotEpoch, ok)
	}
	// The numeric mirror followed the adopted principal (D-21 floor 镜像).
	if s.entries[0].NumericID != 1001 {
		t.Fatalf("numericId mirror = %d, want the adopted mirror 1001", s.entries[0].NumericID)
	}

	// Compensation with the exact token restores the pre-claim record AND
	// removes the credential half.
	if ok, rbErr := s.RollbackBootstrapClaim(token); rbErr != nil || !ok {
		t.Fatalf("RollbackBootstrapClaim refused the exact token: applied=%v err=%v", ok, rbErr)
	}
	if s.AdminToken() != token {
		t.Fatal("compensation did not revive the one-time token")
	}
	if w.dbCredentialRowExists("usr-established") {
		t.Fatal("the credential row survived the compensation (half-live world)")
	}
	if n := w.dbSecretBlobCount(passwordRef("usr-established")); n != 1 {
		t.Fatalf("the orphaned blob vanished: %d rows (孤儿无害,保留)", n)
	}
	if _, _, ok := s.AuthenticatePassword(w.ctx, "admin", testPassword); ok {
		t.Fatal("the claimed credential survived the compensation")
	}
	_, _, live = s.BootstrapIdentity()
	if !live {
		t.Fatal("the bootstrap record is not live again after compensation")
	}

	// A wrong token cannot compensate anything.
	if _, _, ok := s.ClaimBootstrapWithPassword(w.ctx, token, testPassword, now); !ok {
		t.Fatal("re-claim after compensation refused")
	}
	if ok, _ := s.RollbackBootstrapClaim("not-the-token"); ok {
		t.Fatal("a wrong token compensated the claim")
	}
}

// TestClaimRefusesControlCharacterPassword (naslo-ju8xx):认领族(首装与
// nas-recovery 收编)与各验证边同走 ValidateNewPassword 一个 schema——
// 含控制字符的口令在文件半边消耗 token 之前被拒(廉价预检次序,
// bootstrap/service.go),两次拒绝后 token 仍活,修正后的认领原样成功;
// 收编目标的既有口令不受拒绝影响。
func TestClaimRefusesControlCharacterPassword(t *testing.T) {
	w := newTestWorld(t)
	s := w.s
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	token := s.AdminToken()

	if _, _, ok := s.ClaimBootstrapWithPassword(w.ctx, token, "claim\npassword-1", now); ok {
		t.Fatal("claim accepted a password the verification edges can never present")
	}
	adoptee := "usr-adoptee0001"
	w.dbCreatePrincipal(adoptee, "adoptee")
	w.seedCredential(adoptee, testPassword, now)
	if _, _, ok := s.ClaimBootstrapWithPasswordForAdoption(w.ctx, token, "claim\npassword-1", adoptee, 1002, now); ok {
		t.Fatal("adoption claim accepted a control-character password")
	}
	// 拒绝是纯预检:token 未烧,收编目标旧口令原样。
	if s.AdminToken() != token {
		t.Fatal("the live token was burned by a refused claim")
	}
	if _, _, ok := s.AuthenticatePassword(w.ctx, "adoptee", testPassword); !ok {
		t.Fatal("the adoptee's password stopped verifying behind a refused claim")
	}
	if _, _, ok := s.ClaimBootstrapWithPassword(w.ctx, token, testPassword, now); !ok {
		t.Fatal("the corrected claim failed after refused presentations")
	}
}

// TestClaimDBHalfFailureCompensatesFileClaim pins the internal compensation:
// a DB-half failure inside the claim (here: the sealed write refused by a
// closed control DB) restores the file claim — the token stays live, no
// credential row lands, and the claim reports false.
func TestClaimDBHalfFailureCompensatesFileClaim(t *testing.T) {
	w := newTestWorld(t)
	s := w.s
	now := time.Date(2026, 9, 22, 5, 0, 0, 0, time.UTC)
	token := s.AdminToken()
	uid, _, live := s.BootstrapIdentity()
	if !live {
		t.Fatal("fixture broken: no live bootstrap record")
	}
	_ = w.db.Close() // DB 半边失效注入

	if _, _, ok := s.ClaimBootstrapWithPassword(context.Background(), token, testPassword, now); ok {
		t.Fatal("claim succeeded with a dead control DB")
	}
	// 文件半边已还原:token 活着,认领标记未落。
	if s.AdminToken() != token {
		t.Fatal("the file claim was not compensated after the DB-half failure")
	}
	if _, ok := s.Authenticate(token); !ok {
		t.Fatal("the token is dead after the compensated claim")
	}
	// 重装配观察盘上真相:无凭据行、token 未认领。
	db2 := openTestControlDBAtNoMigrate(t, w.dbPath)
	s2, err := Bootstrap(w.dir, db2, w.mk)
	if err != nil {
		t.Fatalf("re-Bootstrap: %v", err)
	}
	if got := s2.AdminToken(); got != token {
		t.Fatalf("reloaded AdminToken = %q, want the live token", got)
	}
	if row, ok, err := readCredentialRow(context.Background(), db2, uid); err != nil || ok {
		t.Fatalf("credential row after compensated claim: %+v ok=%v err=%v", row, ok, err)
	}
}

// TestAdoptionClaimRowWriteFailureKeepsOldPassword:adoption 认领的半态窗口
// (naslo-pwtn 同票收口;applyCredential 同构问题的生产可达腿)。claimUID
// 是既有主体,passwordRef(claimUID) 与其既有口令 blob 共享确定性 ref——
// 认领的 DB 半边若把密封与行写拆两个事务,行写失败时文件半边被补偿还原
// 而 blob 已被认领口令替换:旧口令死、『认领失败』的口令反而活着。注入
// 仅行写腿失败,断言:token 补偿复活、旧口令照常登录、认领口令拒绝、
// epoch 原样;注入解除后同一认领原样成功,此后才换钥。
func TestAdoptionClaimRowWriteFailureKeepsOldPassword(t *testing.T) {
	w := newTestWorld(t)
	s := w.s
	now := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	token := s.AdminToken()

	// 收编目标:已建立口令的主体(epoch 1)。
	adoptee := "usr-adoptee0001"
	w.dbCreatePrincipal(adoptee, "adoptee")
	w.seedCredential(adoptee, testPassword, now)

	injectCredentialRowWriteFailure(t, w)
	if _, _, ok := s.ClaimBootstrapWithPasswordForAdoption(w.ctx, token, rotateTestNewPassword, adoptee, 1002, now); ok {
		t.Fatal("adoption claim succeeded despite the injected credential-row write failure")
	}
	// 文件半边已补偿还原:token 活着。
	if s.AdminToken() != token {
		t.Fatal("the file claim was not compensated after the row-write failure")
	}
	// DB 半边必须整支未动:旧口令照常登录,认领口令拒绝,epoch 原样。
	if _, _, ok := s.AuthenticatePassword(w.ctx, "adoptee", testPassword); !ok {
		t.Fatal("the adoptee's OLD password stopped verifying behind a compensated claim (half-state)")
	}
	if _, _, ok := s.AuthenticatePassword(w.ctx, "adoptee", rotateTestNewPassword); ok {
		t.Fatal("the FAILED claim's password authenticates (half-state)")
	}
	if got := w.dbCredentialEpoch(adoptee); got != 1 {
		t.Fatalf("epoch after failed adoption claim = %d, want 1", got)
	}

	// 注入解除:同一认领原样成功,此后才换钥。
	liftCredentialRowWriteFailure(t, w)
	p, epoch, ok := s.ClaimBootstrapWithPasswordForAdoption(w.ctx, token, rotateTestNewPassword, adoptee, 1002, now)
	if !ok || p.UID != adoptee {
		t.Fatalf("retry claim = %+v ok=%v, want the adopted uid", p, ok)
	}
	if epoch != 2 {
		t.Fatalf("retry epoch = %d, want 2", epoch)
	}
	if _, _, ok := s.AuthenticatePassword(w.ctx, "adoptee", rotateTestNewPassword); !ok {
		t.Fatal("the adopted password does not authenticate after the successful claim")
	}
}

// TestRollbackBootstrapClaimRefusedAfterEstablishment pins the CONCERN-B
// guard: once the establishment half committed durably (the transport's
// MarkBootstrapClaimEstablished after a successful provision/adopt), a late
// RollbackBootstrapClaim call is REFUSED with the typed error and changes
// NOTHING — reverting the store half would strand the committed DB identity
// (store rolled back, DB committed: the reverse half-state). Pre-guard, the
// compensation fired and revived the consumed token.
func TestRollbackBootstrapClaimRefusedAfterEstablishment(t *testing.T) {
	w := newTestWorld(t)
	s := w.s
	now := time.Date(2026, 9, 22, 5, 30, 0, 0, time.UTC)
	token := s.AdminToken()

	p, _, ok := s.ClaimBootstrapWithPassword(w.ctx, token, testPassword, now)
	if !ok || p.UID == "" {
		t.Fatalf("claim = %+v ok=%v", p, ok)
	}
	if !s.MarkBootstrapClaimEstablished(token) {
		t.Fatal("MarkBootstrapClaimEstablished refused the exact token")
	}
	// The mark is as exact as the compensation it closes: a wrong token or
	// a repeated mark is refused.
	if s.MarkBootstrapClaimEstablished("not-the-token") || s.MarkBootstrapClaimEstablished(token) {
		t.Fatal("MarkBootstrapClaimEstablished accepted a wrong or repeated mark")
	}

	// Byte-for-byte snapshot of the established window; the refused
	// compensation must leave it untouched.
	entriesBefore, err := json.Marshal(s.entries)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	okRb, rbErr := s.RollbackBootstrapClaim(token)
	if okRb {
		t.Fatal("the compensation was applied after establishment (reverse half-state)")
	}
	if !errors.Is(rbErr, ErrBootstrapClaimEstablished) {
		t.Fatalf("rollback err = %v, want ErrBootstrapClaimEstablished", rbErr)
	}
	entriesAfter, err := json.Marshal(s.entries)
	if err != nil {
		t.Fatalf("resnapshot: %v", err)
	}
	if string(entriesAfter) != string(entriesBefore) {
		t.Fatalf("the refused rollback mutated the store:\nbefore=%s\nafter =%s", entriesBefore, entriesAfter)
	}
	if got := s.AdminToken(); got != "" {
		t.Fatalf("AdminToken after refused rollback = %q, want still empty (the token stays consumed)", got)
	}
	// The established credential still authenticates: the committed half
	// the store must not diverge from is intact (凭据行与密封材料都还在).
	if got, _, ok := s.AuthenticatePassword(w.ctx, "admin", testPassword); !ok || got.UID != p.UID {
		t.Fatalf("post-refusal login = %+v ok=%v; the established credential must be untouched", got, ok)
	}
	if !w.dbCredentialRowExists(p.UID) {
		t.Fatal("the committed credential row vanished behind a refused rollback")
	}
	// The closed window is final for the same image; a superseding claim
	// (new mint) would discard it wholesale, which the one-time token
	// discipline already pins.
	if okRb, rbErr := s.RollbackBootstrapClaim(token); okRb || !errors.Is(rbErr, ErrBootstrapClaimEstablished) {
		t.Fatalf("repeated post-establishment rollback = (%v, %v), want the typed refusal again", okRb, rbErr)
	}
	// The typed refusal carries the wire code.
	if !errs.Is(rbErr, CodeBootstrapClaimEstablished) {
		t.Fatalf("rollback err = %v, want code %s", rbErr, CodeBootstrapClaimEstablished)
	}
}

// TestConstructorFailsClosed pins the assembly gate: Bootstrap and
// NewSessionStore refuse when a DB/authority half is missing.
func TestConstructorFailsClosed(t *testing.T) {
	dir := t.TempDir()
	db := openTestControlDB(t)
	mk := mustMasterKey(t)
	if _, err := Bootstrap(dir, nil, mk); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("Bootstrap without db err = %v, want typed INTERNAL", err)
	}
	if _, err := Bootstrap(dir, db, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("Bootstrap without master key err = %v, want typed INTERNAL", err)
	}
	s := mustBootstrapDB(t, dir, db, mk)
	if _, err := NewSessionStore(s, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("NewSessionStore without db err = %v, want typed INTERNAL", err)
	}
	if _, err := NewSessionStore(nil, db); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("NewSessionStore without authority err = %v, want typed INTERNAL", err)
	}
	// sessions.json 不复存在:新装配不创建旧文件。
	if _, err := os.Stat(filepath.Join(dir, "sessions.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sessions.json stat err = %v, want NotNotExist (the file store is gone)", err)
	}
}
