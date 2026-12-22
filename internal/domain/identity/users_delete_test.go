package identity

// 用户删除流程钉测(naslo-zgx.1;§C13 采纳 B/§C14)。覆盖:
//   - 裸删除(无决议)遇数据归属面 typed 阻塞并列出逐字归属清单(§C13
//     门:缺省拒);行零变化;
//   - TRANSFER 迁移后归属读回(配额/上传/设备/Storage 授权行改挂目标;
//     回收站出处不改写;自身属性随行销毁);
//   - TRANSFER 合并冲突拒绝(目标配额账户/同 space Storage 授权行)与
//     形状拒绝(自转移/目标缺席/非 USER 目标/app_link 拒迁);
//   - RETAIN 保留语义(全部行逐字保留在旧 uid 名下);
//   - CONFIRM 确认语义(授权/动作状态行清除,回收站条目保留);
//   - 授权归属面落点(naslo-kfpw):storage_grants(v049)——share_folder_grants
//     行模型随 naslo-oivm.4 退役,遗留行不再阻塞删除;
//   - 非协商面(活会话/组成员/在途任务)任何决议不代偿;
//   - §C14:LINUX_LOCAL 删除恒拒;失效动词写前重观察(宿主在场拒/
//     缺席置 TOMBSTONED),引用一行不清除。
// 撞库纪律:全部走 mustOpenDB(全迁移真实 schema),fixture 行按各表
// CHECK 逐列落库,不加索引不绕约束。storage_grants 无 access 列(完整
// RW 一级,v049),fixture 只落 space/subject 事实。

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// stamp 是定宽 UTC 时间戳(fixture 用,jsonx 定宽纪律同生产)。
func stamp() string { return jsonx.FormatTime(time.Now()) }

// mustExec 在控制库上跑一段 fixture SQL,失败即红。
func mustExec(t *testing.T, db *sqlite.DB, query string, args ...any) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	}); err != nil {
		t.Fatalf("fixture exec: %v", err)
	}
}

// mustOpenSubDB 在子测试里开一个独立控制库(mustOpenDB 的文件名带
// t.Name(),子测试名含 "/" 会拼出不存在的嵌套路径——这里把名字拍平;
// t.TempDir 本身对子测试是已存在的独立目录)。
func mustOpenSubDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control-"+strings.ReplaceAll(t.Name(), "/", "_")+".db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// mustQueryCount 读回一个标量计数(写后必观察的读腿)。
func mustQueryCount(t *testing.T, db *sqlite.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(), query, args...).Scan(&n)
	}); err != nil {
		t.Fatalf("read back: %v", err)
	}
	return n
}

// fixtureUpload 落一条上传会话(uid 须 upl- 前缀 26 长;state 任意词汇)。
func fixtureUpload(t *testing.T, db *sqlite.DB, uid, principal, state string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO upload_sessions (uid, principal, root_id, dest_rel, total_size, declared_digest,
		state, next_offset, reserved_bytes, publish_intent, target_dev, target_ino, revision, created_at, updated_at)
		VALUES (?, ?, 'root-test', 'a/b.bin', 10, ?, ?, 0, 0, 0, 0, 0, 1, ?, ?)`,
		uid, principal, strings.Repeat("0", 64), state, stamp(), stamp())
}

// fixtureTrash 落一条回收站条目。
func fixtureTrash(t *testing.T, db *sqlite.DB, uid, principal, state string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO file_trash_items (uid, folder_uid, root_id, principal, original_rel, slot_name,
		slot_ino, object_name, object_ino, deleted_at, retention_until, state, updated_at)
		VALUES (?, 'shf-1', 'root-test', ?, 'a/b.txt', ?, 11, 'b.txt', 12, ?, ?, ?, ?)`,
		uid, principal, "slot-"+uid, stamp(), stamp(), state, stamp())
}

// fixtureOpItem 落一条批量操作行。
func fixtureOpItem(t *testing.T, db *sqlite.DB, batch, principal, state string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO file_op_items (batch_uid, seq, op_kind, principal, src_rel, src_root, dst_rel, dst_root,
		state, updated_at) VALUES (?, 0, 'files.copy', ?, 'a.txt', 'root-test', 'b.txt', 'root-test', ?, ?)`,
		batch, principal, state, stamp())
}

// fixtureDevice 落一条推送设备行(id 须 pd- 前缀 25 长)。
func fixtureDevice(t *testing.T, db *sqlite.DB, id, principal string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO push_devices (id, principal, token, label, created_at, updated_at)
		VALUES (?, ?, ?, 'phone', ?, ?)`, id, principal, "tok-"+id, stamp(), stamp())
}

// fixtureQuota 落一条配额台账账户。
func fixtureQuota(t *testing.T, db *sqlite.DB, principal string, capacity int64) {
	t.Helper()
	mustExec(t, db, `INSERT INTO upload_quota_accounts (principal, capacity_bytes, used_bytes, reserved_bytes, updated_at)
		VALUES (?, ?, 0, 0, ?)`, principal, capacity, stamp())
}

// fixtureStorageGrant 落一条 Storage Space 授权行(v049:完整 RW 一级,
// 无 access 列;subject 是裸 UID 或 "group:<组UID>")。
func fixtureStorageGrant(t *testing.T, db *sqlite.DB, space, subject string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO storage_grants (space_id, subject, created_at, updated_at)
		VALUES (?, ?, ?, ?)`, space, subject, stamp(), stamp())
}

// fixtureCredential 落一条本地口令凭据行(自身属性销毁钉测用)。
func fixtureCredential(t *testing.T, db *sqlite.DB, uid string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO identity_credentials (principal_uid, credential_epoch, password_ref, updated_at)
		VALUES (?, 1, 'kms-ref', ?)`, uid, stamp())
}

// fixturePasskey 落一条 passkey 行(自身属性销毁钉测用)。
func fixturePasskey(t *testing.T, db *sqlite.DB, uid, credID string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO identity_passkeys (credential_id, principal_uid, label, public_key,
		attestation_format, aaguid, sign_count, transports, backup_eligible, backup_state, created_at)
		VALUES (?, ?, 'keys', x'00', 'none', '', 0, '["internal"]', 0, 0, ?)`, credID, uid, stamp())
}

// fakeHostUsers 是 HostUserSource 的罐头(失效动词的写前重观察钉测)。
type fakeHostUsers struct{ names []string }

func (f fakeHostUsers) ObserveHostUsers(context.Context) ([]HostUser, error) {
	out := make([]HostUser, 0, len(f.names))
	for _, n := range f.names {
		out = append(out, HostUser{Name: n, UID: 1000, GID: 1000, Class: HostUserClassNormal})
	}
	return out, nil
}

// TestDeleteUserBareIsBlockedWithDataHoldings:无决议的裸删除遇任何归属面
// typed 阻塞,阻塞清单逐条点名 表.列 + 证据(§C13 门:缺省拒);行零变化。
func TestDeleteUserBareIsBlockedWithDataHoldings(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")

	fixtureStorageGrant(t, db, "spc-media", alice.UID)
	fixtureUpload(t, db, "upl-"+strings.Repeat("a", 22), alice.UID, "ACTIVE")
	fixtureQuota(t, db, alice.UID, 1024)
	fixtureTrash(t, db, "trs-1", alice.UID, "ACTIVE")
	fixtureDevice(t, db, "pd-"+strings.Repeat("b", 22), alice.UID)

	blockers, err := DeleteUser(ctx, db, alice.UID, UserDeleteResolution{})
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("bare delete err = %v, want DEPENDENCY_BLOCKED(§C13 门缺省拒)", err)
	}
	joined := strings.Join(blockers, "\n")
	for _, want := range []string{
		"storage_grants.subject",
		"upload_sessions.principal",
		"upload_quota_accounts.principal",
		"file_trash_items.principal",
		"push_devices.principal",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("blockers miss face anchor %s:\n%s", want, joined)
		}
	}
	// 逐字证据:授权行带 space,上传行带 uid 与状态。
	if !strings.Contains(joined, "spc-media") {
		t.Fatalf("storage grant evidence not verbatim:\n%s", joined)
	}
	if !strings.Contains(joined, "upl-aaaaaaaaaaaaaaaaaaaaaa") {
		t.Fatalf("upload evidence not verbatim:\n%s", joined)
	}

	// 行零变化:阻塞的删除什么都没动。
	if _, err := GetPrincipal(ctx, db, alice.UID); err != nil {
		t.Fatalf("blocked delete removed the principal: %v", err)
	}
	if got := mustQueryCount(t, db, `SELECT count(*) FROM push_devices WHERE principal = ?`, alice.UID); got != 1 {
		t.Fatalf("blocked delete touched the holdings: devices = %d", got)
	}

	// 预检面给出同一份清单(requiresResolution=true)。
	h, err := GetUserDeletionHoldings(ctx, db, alice.UID)
	if err != nil {
		t.Fatalf("holdings: %v", err)
	}
	if !h.RequiresResolution || len(h.Blockers) != len(blockers) {
		t.Fatalf("precheck = %+v, want same list as blockers %v", h, blockers)
	}
}

// TestDeleteUserTransferMovesHoldingsAndDestroysOwnAttributes:TRANSFER 把
// 可转移归属改挂目标(读回逐面核对),回收站出处不改写,自身属性(角色/
// 凭据/passkey)随行销毁,主体行删除。
func TestDeleteUserTransferMovesHoldingsAndDestroysOwnAttributes(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	bob := mustCreate(t, db, SourceLocal, TypeUser, "bob")

	fixtureStorageGrant(t, db, "spc-media", alice.UID)
	fixtureUpload(t, db, "upl-"+strings.Repeat("a", 22), alice.UID, "ACTIVE")
	fixtureQuota(t, db, alice.UID, 1024)
	fixtureTrash(t, db, "trs-1", alice.UID, "ACTIVE")
	fixtureDevice(t, db, "pd-"+strings.Repeat("b", 22), alice.UID)
	fixtureCredential(t, db, alice.UID)
	fixturePasskey(t, db, alice.UID, "cred-1")
	if _, err := SetPrincipalRole(ctx, db, alice.UID, RoleUser); err != nil {
		t.Fatal(err)
	}

	blockers, err := DeleteUser(ctx, db, alice.UID, UserDeleteResolution{
		Mode: UserDeleteTransfer, TargetUID: bob.UID,
	})
	if err != nil || blockers != nil {
		t.Fatalf("transfer delete = %v err=%v, want success", blockers, err)
	}
	if _, err := GetPrincipal(ctx, db, alice.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("alice survived the delete: %v", err)
	}

	// 读回:授权行/上传/配额/设备已改挂 bob。
	if got := mustQueryCount(t, db, `SELECT count(*) FROM storage_grants WHERE subject = ?`, bob.UID); got != 1 {
		t.Fatalf("storage grant not transferred: rows for bob = %d", got)
	}
	if got := mustQueryCount(t, db, `SELECT count(*) FROM upload_sessions WHERE principal = ?`, bob.UID); got != 1 {
		t.Fatalf("upload not transferred: rows for bob = %d", got)
	}
	if got := mustQueryCount(t, db, `SELECT count(*) FROM upload_quota_accounts WHERE principal = ?`, bob.UID); got != 1 {
		t.Fatalf("quota not transferred: rows for bob = %d", got)
	}
	if got := mustQueryCount(t, db, `SELECT count(*) FROM push_devices WHERE principal = ?`, bob.UID); got != 1 {
		t.Fatalf("device not transferred: rows for bob = %d", got)
	}
	// 回收站出处不改写(转移不重写历史;条目与物理文件保留)。
	if got := mustQueryCount(t, db, `SELECT count(*) FROM file_trash_items WHERE principal = ?`, alice.UID); got != 1 {
		t.Fatalf("trash provenance must keep the defunct uid verbatim: rows = %d", got)
	}
	// 自身属性随行销毁。
	if got := mustQueryCount(t, db, `SELECT count(*) FROM identity_credentials WHERE principal_uid = ?`, alice.UID); got != 0 {
		t.Fatalf("credential row must go with the principal: rows = %d", got)
	}
	if got := mustQueryCount(t, db, `SELECT count(*) FROM identity_passkeys WHERE principal_uid = ?`, alice.UID); got != 0 {
		t.Fatalf("passkey rows must go with the principal: rows = %d", got)
	}
	if _, ok, err := PrincipalRole(ctx, db, alice.UID); err != nil || ok {
		t.Fatalf("role row must cascade: ok=%v err=%v", ok, err)
	}
}

// TestDeleteUserDestroysSealedCredentialBlobs(naslo-hatx 修前红):删除
// 用户必须在同一写事务销毁其三枚确定性密封凭据 blob(口令 PHC、TOTP
// 密钥、pending 绑定材料)并读回缺席——「主体已删、密封凭据材料还在」
// 的状态在库内不可表示(sync/endpoints.go DeleteEndpoint 的同款裁决,
// naslo-ggo4「孤儿信封不再永存」)。改前:deletePrincipalTx 只删
// identity_credentials 行,不触 secret_blobs,三枚 blob 无限期留存。
func TestDeleteUserDestroysSealedCredentialBlobs(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	mk := testMasterKey(t)
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")

	// 三枚确定性 ref 的密封 blob(经生产密封面落库;purpose 取生产真值;
	// ref 走 identity 包单一事实源构造)。
	blobs := []struct{ ref, purpose string }{
		{PasswordSecretRef(alice.UID), "auth.password"},
		{TOTPSecretRef(alice.UID), "auth.totp"},
		{TOTPPendingSecretRef(alice.UID), "auth.totpPending"},
	}
	for _, b := range blobs {
		if _, err := SealSecret(ctx, db, mk, b.ref, b.purpose, []byte("sealed credential material")); err != nil {
			t.Fatalf("seal %s: %v", b.ref, err)
		}
	}

	if _, err := DeleteUser(ctx, db, alice.UID, UserDeleteResolution{}); err != nil {
		t.Fatalf("bare delete: %v", err)
	}

	// 写后必观察:三枚 blob 行缺席(逐 ref 读回)。
	for _, b := range blobs {
		if got := mustQueryCount(t, db, `SELECT count(*) FROM secret_blobs WHERE secret_uid = ?`, b.ref); got != 0 {
			t.Fatalf("sealed credential blob %s survived the user delete: rows = %d", b.ref, got)
		}
	}
}

// TestDeleteUserTransferRefusals:合并冲突(目标配额账户/同 folder 授权行)
// 与形状拒绝(自转移/目标缺席/非 USER 目标/应用联动在场的拒绝)——冲突
// 拒绝发生在任何写入之前,行零变化。
func TestDeleteUserTransferRefusals(t *testing.T) {
	ctx := context.Background()

	t.Run("target quota account exists", func(t *testing.T) {
		db := mustOpenSubDB(t)
		alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
		bob := mustCreate(t, db, SourceLocal, TypeUser, "bob")
		fixtureQuota(t, db, alice.UID, 1024)
		fixtureQuota(t, db, bob.UID, 2048)
		_, err := DeleteUser(ctx, db, alice.UID, UserDeleteResolution{Mode: UserDeleteTransfer, TargetUID: bob.UID})
		if !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("err = %v, want DEPENDENCY_BLOCKED(合并台账无此语义)", err)
		}
		if got := mustQueryCount(t, db, `SELECT count(*) FROM upload_quota_accounts WHERE principal = ?`, alice.UID); got != 1 {
			t.Fatalf("refused transfer moved the quota account: rows = %d", got)
		}
		if _, err := GetPrincipal(ctx, db, alice.UID); err != nil {
			t.Fatalf("refused transfer removed the principal: %v", err)
		}
	})

	t.Run("target storage grant on same space", func(t *testing.T) {
		db := mustOpenSubDB(t)
		alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
		bob := mustCreate(t, db, SourceLocal, TypeUser, "bob")
		fixtureStorageGrant(t, db, "spc-media", alice.UID)
		fixtureStorageGrant(t, db, "spc-media", bob.UID)
		_, err := DeleteUser(ctx, db, alice.UID, UserDeleteResolution{Mode: UserDeleteTransfer, TargetUID: bob.UID})
		if !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("err = %v, want DEPENDENCY_BLOCKED(合并授权行无此语义)", err)
		}
		if got := mustQueryCount(t, db, `SELECT count(*) FROM storage_grants WHERE subject = ?`, alice.UID); got != 1 {
			t.Fatalf("refused transfer moved the storage grant: rows = %d", got)
		}
	})

	t.Run("app links refuse transfer", func(t *testing.T) {
		db := mustOpenSubDB(t)
		alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
		bob := mustCreate(t, db, SourceLocal, TypeUser, "bob")
		mustExec(t, db, `INSERT INTO jellyfin_user_mappings (app_instance_uid, principal_uid, backend_user_id, backend_name, updated_at)
			VALUES ('pin-jf1', ?, 'jf-user-1', 'jf-alice', ?)`, alice.UID, stamp())
		_, err := DeleteUser(ctx, db, alice.UID, UserDeleteResolution{Mode: UserDeleteTransfer, TargetUID: bob.UID})
		if !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("err = %v, want DEPENDENCY_BLOCKED(重挂应用身份是应用面决策)", err)
		}
		// 拒绝点名该面:message 带语义,blockers detail 带逐字 表.列 证据。
		var typed *errs.Error
		if !errors.As(err, &typed) || !strings.Contains(typed.Details["blockers"], "jellyfin_user_mappings") {
			t.Fatalf("refusal must name the app-link face: %v", err)
		}
		if got := mustQueryCount(t, db, `SELECT count(*) FROM jellyfin_user_mappings WHERE principal_uid = ?`, alice.UID); got != 1 {
			t.Fatalf("refused transfer cleared the app link: rows = %d", got)
		}
	})

	t.Run("shape refusals", func(t *testing.T) {
		db := mustOpenSubDB(t)
		alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
		group := mustCreate(t, db, SourceLocal, TypeGroup, "media")
		for _, bad := range []UserDeleteResolution{
			{Mode: UserDeleteTransfer, TargetUID: alice.UID},     // 自转移
			{Mode: UserDeleteTransfer, TargetUID: "usr-missing"}, // 目标缺席
			{Mode: UserDeleteTransfer, TargetUID: group.UID},     // 非 USER 目标
			{Mode: UserDeleteTransfer},                           // 缺目标
			{Mode: "FLUSH"},                                      // 词汇外
			{Mode: UserDeleteRetain, TargetUID: "usr-x"},         // 保留不带目标
			{Mode: UserDeleteConfirm, TargetUID: "usr-x"},        // 确认不带目标
		} {
			if _, err := DeleteUser(ctx, db, alice.UID, bad); !errs.Is(err, errs.CodeSchemaInvalid) &&
				!errs.Is(err, errs.CodeNotFound) {
				t.Fatalf("resolution %+v: err = %v, want SCHEMA_INVALID/NOT_FOUND", bad, err)
			}
		}
		if _, err := GetPrincipal(ctx, db, alice.UID); err != nil {
			t.Fatalf("refused shapes removed the principal: %v", err)
		}
	})
}

// TestDeleteUserRetainKeepsRowsVerbatim:RETAIN 零写入——全部归属行逐字
// 保留在旧 uid 名下(uid 永不复用,死者身份不会转授),主体删除。
func TestDeleteUserRetainKeepsRowsVerbatim(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")

	fixtureStorageGrant(t, db, "spc-media", alice.UID)
	fixtureUpload(t, db, "upl-"+strings.Repeat("a", 22), alice.UID, "ACTIVE")
	fixtureQuota(t, db, alice.UID, 1024)
	fixtureTrash(t, db, "trs-1", alice.UID, "ACTIVE")
	fixtureDevice(t, db, "pd-"+strings.Repeat("b", 22), alice.UID)

	if _, err := DeleteUser(ctx, db, alice.UID, UserDeleteResolution{Mode: UserDeleteRetain}); err != nil {
		t.Fatalf("retain delete: %v", err)
	}
	if _, err := GetPrincipal(ctx, db, alice.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("alice survived the delete: %v", err)
	}
	for _, check := range []struct{ what, query string }{
		{"storage grant", `SELECT count(*) FROM storage_grants WHERE subject = '` + alice.UID + `'`},
		{"upload", `SELECT count(*) FROM upload_sessions WHERE principal = '` + alice.UID + `'`},
		{"quota", `SELECT count(*) FROM upload_quota_accounts WHERE principal = '` + alice.UID + `'`},
		{"trash", `SELECT count(*) FROM file_trash_items WHERE principal = '` + alice.UID + `'`},
		{"device", `SELECT count(*) FROM push_devices WHERE principal = '` + alice.UID + `'`},
	} {
		if got := mustQueryCount(t, db, check.query); got != 1 {
			t.Fatalf("%s row must be retained verbatim: rows = %d", check.what, got)
		}
	}
}

// TestDeleteUserConfirmClearsAuthorizationState:CONFIRM 清除授权/动作状态
// 行(含应用联动),回收站条目保留(物理文件不随控制行消失),主体删除。
func TestDeleteUserConfirmClearsAuthorizationState(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")

	fixtureStorageGrant(t, db, "spc-media", alice.UID)
	fixtureUpload(t, db, "upl-"+strings.Repeat("a", 22), alice.UID, "ACTIVE")
	fixtureQuota(t, db, alice.UID, 1024)
	fixtureTrash(t, db, "trs-1", alice.UID, "ACTIVE")
	fixtureDevice(t, db, "pd-"+strings.Repeat("b", 22), alice.UID)
	mustExec(t, db, `INSERT INTO immich_user_mappings (app_instance_uid, principal_uid, backend_user_id,
		backend_email, backend_name, password_secret_ref, updated_at)
		VALUES ('pin-im1', ?, 'im-1', 'a@x', 'a', 'ref', ?)`, alice.UID, stamp())

	if _, err := DeleteUser(ctx, db, alice.UID, UserDeleteResolution{Mode: UserDeleteConfirm}); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	if _, err := GetPrincipal(ctx, db, alice.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("alice survived the delete: %v", err)
	}
	for _, check := range []struct {
		what, query string
		want        int
	}{
		{"storage grant", `SELECT count(*) FROM storage_grants WHERE subject = '` + alice.UID + `'`, 0},
		{"live upload", `SELECT count(*) FROM upload_sessions WHERE principal = '` + alice.UID + `'`, 0},
		{"quota", `SELECT count(*) FROM upload_quota_accounts WHERE principal = '` + alice.UID + `'`, 0},
		{"device", `SELECT count(*) FROM push_devices WHERE principal = '` + alice.UID + `'`, 0},
		{"app mapping", `SELECT count(*) FROM immich_user_mappings WHERE principal_uid = '` + alice.UID + `'`, 0},
		{"trash entry", `SELECT count(*) FROM file_trash_items WHERE principal = '` + alice.UID + `'`, 1},
	} {
		if got := mustQueryCount(t, db, check.query); got != check.want {
			t.Fatalf("%s: rows = %d, want %d", check.what, got, check.want)
		}
	}
}

// TestDeleteUserNonNegotiableFacesNeverSettled:活会话/组成员/在途任务不
// 被任何决议代偿——三种模式下同被 typed 阻塞并点名对应 表.列。
func TestDeleteUserNonNegotiableFacesNeverSettled(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{UserDeleteTransfer, UserDeleteRetain, UserDeleteConfirm} {
		t.Run(mode, func(t *testing.T) {
			db := mustOpenSubDB(t)
			alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
			group := mustCreate(t, db, SourceLocal, TypeGroup, "media")
			bob := mustCreate(t, db, SourceLocal, TypeUser, "bob")
			if err := AddGroupMember(ctx, db, group.UID, alice.UID); err != nil {
				t.Fatal(err)
			}
			fixtureOpItem(t, db, "opb-1", alice.UID, "STAGED")
			mustExec(t, db, `INSERT INTO sessions (token_hash, principal_uid, credential_epoch,
				issued_at, idle_expires_at, absolute_expires_at, state)
				VALUES ('sess-hash-1', ?, 1, ?, ?, ?, 'ACTIVE')`,
				alice.UID, stamp(), stamp(), stamp())

			resolution := UserDeleteResolution{Mode: mode}
			if mode == UserDeleteTransfer {
				resolution.TargetUID = bob.UID
			}
			blockers, err := DeleteUser(ctx, db, alice.UID, resolution)
			if !errs.Is(err, errs.CodeDependencyBlocked) {
				t.Fatalf("delete err = %v, want DEPENDENCY_BLOCKED", err)
			}
			joined := strings.Join(blockers, "\n")
			for _, want := range []string{"sessions.principal_uid", "group_members.member_id", "file_op_items.principal"} {
				if !strings.Contains(joined, want) {
					t.Fatalf("blockers miss non-negotiable face %s:\n%s", want, joined)
				}
			}
			if _, err := GetPrincipal(ctx, db, alice.UID); err != nil {
				t.Fatalf("blocked delete removed the principal: %v", err)
			}
		})
	}
}

func TestProtocolDeletePreflightAllowsLifecycleSessionButRefusesOtherKnownBlockers(t *testing.T) {
	ctx := context.Background()
	db := mustOpenSubDB(t)
	protocol, err := CreateProtocolAccountWithUnixBinding(ctx, db, "preflight-smb", 23001, 23002)
	if err != nil {
		t.Fatal(err)
	}
	group := mustCreate(t, db, SourceLocal, TypeGroup, "protocol-members")
	// The public membership verb correctly rejects PROTOCOL members. Insert a
	// legacy/inconsistent row directly to verify deletion still fails closed
	// if such a reference is present in an existing control database.
	mustExec(t, db, `INSERT INTO group_members (group_id, member_id, created_at) VALUES (?, ?, ?)`,
		group.UID, protocol.UID, stamp())
	fixtureOpItem(t, db, "opb-protocol-preflight", protocol.UID, "STAGED")
	mustExec(t, db, `INSERT INTO sessions (token_hash, principal_uid, credential_epoch,
		issued_at, idle_expires_at, absolute_expires_at, state)
		VALUES ('sess-protocol-preflight', ?, 1, ?, ?, ?, 'ACTIVE')`,
		protocol.UID, stamp(), stamp(), stamp())

	preflight, err := GetProtocolAccountDeletionPreflight(ctx, db, protocol.UID)
	if err != nil {
		t.Fatal(err)
	}
	if preflight.ActiveSessions != 1 {
		t.Fatalf("active lifecycle-managed sessions = %d, want 1", preflight.ActiveSessions)
	}
	joined := strings.Join(preflight.Holdings.Blockers, "\n")
	for _, want := range []string{"group_members.member_id", "file_op_items.principal"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("preflight blockers miss %s:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "sessions.principal_uid") {
		t.Fatalf("session expected in lifecycle stage, not hard blocker: %s", joined)
	}

	err = ValidateProtocolAccountDeleteReadiness(ctx, db, protocol.UID, UserDeleteResolution{Mode: UserDeleteRetain})
	var typed *errs.Error
	if !errs.Is(err, errs.CodeDependencyBlocked) || !errors.As(err, &typed) ||
		!strings.Contains(typed.Details["blockers"], "group_members.member_id") ||
		!strings.Contains(typed.Details["blockers"], "file_op_items.principal") ||
		strings.Contains(typed.Details["blockers"], "sessions.principal_uid") {
		t.Fatalf("preflight error = %v, want only independent membership/op blockers", err)
	}

	// Once the independent blockers settle, an active Naslo session is safe to
	// allow through preflight because the external disable coordinator revokes
	// it before the deletion transaction rechecks references.
	if err := RemoveGroupMember(ctx, db, group.UID, protocol.UID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `DELETE FROM file_op_items WHERE batch_uid='opb-protocol-preflight' AND principal=?`, protocol.UID)
	if err := ValidateProtocolAccountDeleteReadiness(ctx, db, protocol.UID, UserDeleteResolution{Mode: UserDeleteRetain}); err != nil {
		t.Fatalf("preflight should let lifecycle revoke active session: %v", err)
	}
}

func TestProtocolDeletePreflightRefusesUnsettleableTransferBeforeLifecycle(t *testing.T) {
	ctx := context.Background()
	db := mustOpenSubDB(t)
	protocol, err := CreateProtocolAccountWithUnixBinding(ctx, db, "transfer-preflight", 23101, 23102)
	if err != nil {
		t.Fatal(err)
	}
	target := mustCreate(t, db, SourceLocal, TypeUser, "transfer-target")
	fixtureQuota(t, db, target.UID, 500)
	fixtureQuota(t, db, protocol.UID, 100)
	err = ValidateProtocolAccountDeleteReadiness(ctx, db, protocol.UID, UserDeleteResolution{Mode: UserDeleteTransfer, TargetUID: target.UID})
	if !errs.Is(err, errs.CodeDependencyBlocked) || !strings.Contains(err.Error(), "already carries a quota ledger account") {
		t.Fatalf("transfer preflight error = %v, want target quota collision", err)
	}
}

// TestDeleteExternalIdentityRefusedAndInvalidation:§C14——LINUX_LOCAL 删除
// 恒拒(文案点名失效动词,引用零清除);失效动词写前重观察:宿主在场
// typed 拒(428 语义),宿主缺席置 TOMBSTONED 且引用一行不清;LOCAL 主体
// 走失效是 UNSUPPORTED。
func TestDeleteExternalIdentityRefusedAndInvalidation(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	bob := mustCreate(t, db, SourceLinuxLocal, TypeUser, "bob")
	fixtureStorageGrant(t, db, "spc-media", bob.UID)

	// 删除:恒拒,引用不清除。
	_, err := DeleteUser(ctx, db, bob.UID, UserDeleteResolution{Mode: UserDeleteRetain})
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("LINUX_LOCAL delete err = %v, want UNSUPPORTED(§C14)", err)
	}
	if !strings.Contains(err.Error(), "invalidation verb") {
		t.Fatalf("refusal must name the repair path: %v", err)
	}
	if got := mustQueryCount(t, db, `SELECT count(*) FROM storage_grants WHERE subject = ?`, bob.UID); got != 1 {
		t.Fatalf("refused delete cleared a reference: rows = %d", got)
	}

	// 失效·宿主仍在场:写前重观察,typed 拒(身份并未被外部删除)。
	if _, err := InvalidateExternalUser(ctx, db, fakeHostUsers{names: []string{"bob"}}, bob.UID); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("invalidate with host present err = %v, want PRECONDITION_REQUIRED", err)
	}
	p, err := GetPrincipal(ctx, db, bob.UID)
	if err != nil || p.State != StateActive {
		t.Fatalf("refused invalidation changed the state: %+v err=%v", p, err)
	}

	// 失效·宿主已消失:置 TOMBSTONED,引用一行不清。
	got, err := InvalidateExternalUser(ctx, db, fakeHostUsers{names: []string{"carol"}}, bob.UID)
	if err != nil {
		t.Fatalf("invalidate: %v", err)
	}
	if got.State != StateTombstoned {
		t.Fatalf("state = %s, want TOMBSTONED", got.State)
	}
	if got2 := mustQueryCount(t, db, `SELECT count(*) FROM storage_grants WHERE subject = ?`, bob.UID); got2 != 1 {
		t.Fatalf("invalidation must never clear references: rows = %d", got2)
	}

	// LOCAL 主体走失效:UNSUPPORTED(NAS-managed 用户走删除面)。
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	if _, err := InvalidateExternalUser(ctx, db, fakeHostUsers{}, alice.UID); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("LOCAL invalidate err = %v, want UNSUPPORTED", err)
	}

	// APP 主体走删除/失效:UNSUPPORTED(用户面只对 USER 开)。
	app := mustCreate(t, db, SourceLocal, TypeApp, "svc-jellyfin")
	if _, err := DeleteUser(ctx, db, app.UID, UserDeleteResolution{}); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("APP delete err = %v, want UNSUPPORTED", err)
	}
	if _, err := GetUserDeletionHoldings(ctx, db, app.UID); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("APP precheck err = %v, want UNSUPPORTED", err)
	}
}

// TestDeleteUserIgnoresRetiredShareFolderGrantRows:share_folder_grants 行
// 模型已随 naslo-oivm.4 退役(naslo-kfpw 摘除删除守卫对空表的直读)——
// 遗留行不再是授权事实,裸删除不再为其阻塞;授权归属面只认 storage_grants
// (TestDeleteUserBareIsBlockedWithDataHoldings 的 storage_grants.subject 钉)。
func TestDeleteUserIgnoresRetiredShareFolderGrantRows(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	mustExec(t, db, `INSERT INTO share_folder_grants (folder_id, subject, access, created_at, updated_at)
		VALUES ('shf-media', ?, 'RW', ?, ?)`, alice.UID, stamp(), stamp())

	// RETAIN:零写入路径,删除应当成功——遗留行不进 §C13 归属清单。
	if _, err := DeleteUser(ctx, db, alice.UID, UserDeleteResolution{Mode: UserDeleteRetain}); err != nil {
		t.Fatalf("retired folder grant rows must not block the delete: %v", err)
	}
	if _, err := GetPrincipal(ctx, db, alice.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("alice survived the delete: %v", err)
	}
	// 遗留行原样留存:本面既不清写也不复活退役模型的历史行。
	if got := mustQueryCount(t, db, `SELECT count(*) FROM share_folder_grants WHERE subject = ?`, alice.UID); got != 1 {
		t.Fatalf("retired row must stay untouched: rows = %d", got)
	}
}
