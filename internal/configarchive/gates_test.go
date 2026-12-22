package configarchive

// gates_test.go — 快照状态闸的包内钉测(消费域各自再钉自己的码与流程
// 面:protection configtransfer_test / recovery archive_test、restore_test)。
// 本文件的主体是闸 5「身份连续性」(naslo-b429,architecture.md §6.1
// 「NAS 分配的数字身份不能因数据库恢复而转授给新用户,恢复后需核对留
// 存账号及文件身份记录」):
//
//   - 留存账号的密封半边(identity_credentials/identity_passkeys/在途
//     注册仪式)必须配得上一枚 principals 行——拆散=撕裂/异源世界,typed
//     拒绝;健康配对与空表世界零误报;
//   - 仪式行的 principal_uid 可空(断言仪式不携带主体):空值不进闸,
//     非空值照核;
//   - CountRetiredIdentityRecords 是「文件身份记录」核对半边的报告面:
//     退休身份(被删主体,uid 永不复用)名下的记录按 RETAIN 语义如实
//     计数,不拒绝;'' 与活主体引用不计入。
//
// 撞库纪律:真实迁移链 schema(sqlite.Open Bootstrap),fixture 行按各表
// CHECK 逐列落库,不加索引不绕约束。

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

// gateNS 是本包钉测的归档面词汇(消费域各自的码由各自的钉测钉住)。
const gateTestCode errs.Code = "CONFIG_ARCHIVE_TEST_INVALID"

var gateNS = Namespace{Code: gateTestCode, Prefix: "gatetest"}

func init() { errs.Declare(gateTestCode) }

func gateStamp() string { return jsonx.FormatTime(time.Now()) }

func openGateDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func gateManifestFor(t *testing.T, db *sqlite.DB) Manifest {
	t.Helper()
	m := Manifest{Format: Format, FormatVersion: FormatVersion}
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT schema_version, db_incarnation, db_role FROM nas_meta WHERE singleton = 1",
		).Scan(&m.SchemaVersion, &m.DBIncarnation, &m.DBRole)
	}); err != nil {
		t.Fatalf("read nas_meta: %v", err)
	}
	return m
}

func gateSeed(t *testing.T, db *sqlite.DB, stmt string, args ...any) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(stmt, args...)
		return err
	}); err != nil {
		t.Fatalf("seed [%s]: %v", stmt, err)
	}
}

func gateValidate(t *testing.T, db *sqlite.DB, m Manifest) error {
	t.Helper()
	var gateErr error
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		gateErr = ValidateDBState(context.Background(), q, m, gateNS)
		return nil
	}); err != nil {
		t.Fatalf("read pass for ValidateDBState: %v", err)
	}
	return gateErr
}

// seedPairedAccount 落一枚健康配对:主体行 + 本地口令密封行(生产写面
// requireUsablePrincipal 的结果形状)。
func seedPairedAccount(t *testing.T, db *sqlite.DB, uid string) {
	t.Helper()
	gateSeed(t, db, `INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
		VALUES (?, 'LOCAL', 'USER', 'alice', 'ACTIVE', ?, ?)`, uid, gateStamp(), gateStamp())
	gateSeed(t, db, `INSERT INTO identity_credentials (principal_uid, credential_epoch, password_ref, updated_at)
		VALUES (?, 1, ?, ?)`, uid, "auth/password/"+uid, gateStamp())
}

// TestGate5IdentityContinuityHealthyWorldPasses 健康配对(含通行密钥与
// 非空仪式)不得误报;空表世界同样零误报。
func TestGate5IdentityContinuityHealthyWorldPasses(t *testing.T) {
	db := openGateDB(t)
	seedPairedAccount(t, db, "usr-alice")
	gateSeed(t, db, `INSERT INTO identity_passkeys (credential_id, principal_uid, label, public_key,
		attestation_format, aaguid, sign_count, transports, backup_eligible, backup_state, created_at)
		VALUES ('cred-1', 'usr-alice', 'keys', x'00', 'none', '', 0, '[]', 0, 0, ?)`, gateStamp())
	gateSeed(t, db, `INSERT INTO identity_webauthn_ceremonies (challenge, kind, principal_uid, session_data, created_at, expires_at)
		VALUES ('chal-1', 'REGISTRATION', 'usr-alice', '{}', ?, ?)`, gateStamp(), gateStamp())
	if err := gateValidate(t, db, gateManifestFor(t, db)); err != nil {
		t.Fatalf("healthy paired world must pass the identity continuity gate: %v", err)
	}

	empty := openGateDB(t)
	if err := gateValidate(t, empty, gateManifestFor(t, empty)); err != nil {
		t.Fatalf("empty world must pass the identity continuity gate: %v", err)
	}
}

// TestGate5IdentityContinuityRefusesTornAccounts 拆散的留存账号(密封半
// 边在场、主体行缺席)= 撕裂/异源世界,三类行逐一 typed 拒绝并点名表与
// uid;断言仪式的空 principal_uid 不进闸。
func TestGate5IdentityContinuityRefusesTornAccounts(t *testing.T) {
	cases := []struct {
		name   string
		seed   func(t *testing.T, db *sqlite.DB)
		wantIn string
	}{
		{
			name: "credential without principal",
			seed: func(t *testing.T, db *sqlite.DB) {
				seedPairedAccount(t, db, "usr-alice")
				gateSeed(t, db, `DELETE FROM principals WHERE id = 'usr-alice'`)
			},
			wantIn: "identity_credentials",
		},
		{
			name: "passkey without principal",
			seed: func(t *testing.T, db *sqlite.DB) {
				seedPairedAccount(t, db, "usr-alice")
				gateSeed(t, db, `INSERT INTO identity_passkeys (credential_id, principal_uid, label, public_key,
					attestation_format, aaguid, sign_count, transports, backup_eligible, backup_state, created_at)
					VALUES ('cred-1', 'usr-alice', 'keys', x'00', 'none', '', 0, '[]', 0, 0, ?)`, gateStamp())
				gateSeed(t, db, `DELETE FROM principals WHERE id = 'usr-alice'`)
			},
			wantIn: "identity_passkeys",
		},
		{
			name: "registration ceremony without principal",
			seed: func(t *testing.T, db *sqlite.DB) {
				seedPairedAccount(t, db, "usr-alice")
				gateSeed(t, db, `INSERT INTO identity_webauthn_ceremonies (challenge, kind, principal_uid, session_data, created_at, expires_at)
					VALUES ('chal-1', 'REGISTRATION', 'usr-alice', '{}', ?, ?)`, gateStamp(), gateStamp())
				gateSeed(t, db, `DELETE FROM principals WHERE id = 'usr-alice'`)
			},
			wantIn: "identity_webauthn_ceremonies",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := openGateDB(t)
			tc.seed(t, db)
			err := gateValidate(t, db, gateManifestFor(t, db))
			if err == nil {
				t.Fatalf("torn account world (%s) must be refused; the identity continuity gate is absent", tc.name)
			}
			if !errs.Is(err, gateTestCode) {
				t.Fatalf("refusal must carry the namespace code, got %v", err)
			}
			if !strings.Contains(err.Error(), "identity continuity") {
				t.Fatalf("refusal must name identity continuity, got %v", err)
			}
			// 违规行进 details(「表: uid」形状),不在 message 里。
			var ee *errs.Error
			if !errors.As(err, &ee) {
				t.Fatalf("refusal is not a typed error: %v", err)
			}
			if !strings.Contains(ee.Details["violations"], tc.wantIn) {
				t.Fatalf("refusal details must name the orphan table %s, got %v", tc.wantIn, ee.Details)
			}
		})
	}

	// 断言仪式(ASSERTION)的 principal_uid 为空:不携带主体的仪式行是
	// 健康形状,不得进闸。
	db := openGateDB(t)
	gateSeed(t, db, `INSERT INTO identity_webauthn_ceremonies (challenge, kind, principal_uid, session_data, created_at, expires_at)
		VALUES ('chal-1', 'ASSERTION', NULL, '{}', ?, ?)`, gateStamp(), gateStamp())
	if err := gateValidate(t, db, gateManifestFor(t, db)); err != nil {
		t.Fatalf("assertion ceremony with NULL principal must not trip the gate: %v", err)
	}
}

// TestCountRetiredIdentityRecords 「文件身份记录」报告半边:退休身份
// (无主体行)名下的记录逐族计数——授权(裸 uid 与 group: 前缀两种形)、
// 上传会话、配额台账、推送设备、回收站、批量操作行、两族应用映射;
// 活主体引用与 ”(回收站/操作行的无归属形状)不计入。
func TestCountRetiredIdentityRecords(t *testing.T) {
	db := openGateDB(t)
	gateSeed(t, db, `INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
		VALUES ('usr-live', 'LOCAL', 'USER', 'live', 'ACTIVE', ?, ?)`, gateStamp(), gateStamp())
	gateSeed(t, db, `INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
		VALUES ('grp-live', 'LOCAL', 'GROUP', 'liveg', 'ACTIVE', ?, ?)`, gateStamp(), gateStamp())

	gateSeed(t, db, `INSERT INTO share_folder_grants (folder_id, subject, access, created_at, updated_at) VALUES
		('shf-1', 'usr-live', 'RW', ?, ?),
		('shf-1', 'usr-dead', 'RW', ?, ?),
		('shf-2', 'group:grp-live', 'RO', ?, ?),
		('shf-2', 'group:grp-dead', 'RO', ?, ?),
		('shf-3', 'app-dead', 'DENY', ?, ?)`,
		gateStamp(), gateStamp(), gateStamp(), gateStamp(), gateStamp(), gateStamp(), gateStamp(), gateStamp(), gateStamp(), gateStamp())
	gateSeed(t, db, `INSERT INTO upload_sessions (uid, principal, root_id, dest_rel, total_size, declared_digest,
		state, revision, created_at, updated_at)
		VALUES (?, 'usr-dead', 'root-test', 'a/b.bin', 0, ?, 'PENDING', 1, ?, ?)`,
		"upl-"+strings.Repeat("a", 22), strings.Repeat("0", 64), gateStamp(), gateStamp())
	gateSeed(t, db, `INSERT INTO upload_quota_accounts (principal, updated_at) VALUES ('usr-dead', ?)`, gateStamp())
	gateSeed(t, db, `INSERT INTO push_devices (id, principal, token, created_at, updated_at)
		VALUES (?, 'usr-dead', 'tok-1', ?, ?)`, "pd-"+strings.Repeat("a", 22), gateStamp(), gateStamp())
	gateSeed(t, db, `INSERT INTO file_trash_items (uid, folder_uid, root_id, principal, original_rel, slot_name,
		slot_ino, object_name, object_ino, deleted_at, retention_until, state, updated_at) VALUES
		('tr-1', 'shf-1', 'root-test', '', 'a.txt', 'slot-a', 1, 'entry', 2, ?, ?, 'ACTIVE', ?),
		('tr-2', 'shf-1', 'root-test', 'usr-dead', 'a.txt', 'slot-b', 3, 'entry', 4, ?, ?, 'ACTIVE', ?)`,
		gateStamp(), gateStamp(), gateStamp(), gateStamp(), gateStamp(), gateStamp())
	gateSeed(t, db, `INSERT INTO file_op_items (batch_uid, seq, op_kind, principal, src_rel, src_root, dst_rel, dst_root, state, updated_at)
		VALUES ('op-1', 0, 'files.copy', 'usr-dead', 'a.txt', 'root-test', 'b.txt', 'root-test', 'DONE', ?)`, gateStamp())
	gateSeed(t, db, `INSERT INTO jellyfin_user_mappings (app_instance_uid, principal_uid, backend_user_id, backend_name, updated_at)
		VALUES ('app-1', 'usr-dead', 'jf-1', 'dead', ?)`, gateStamp())
	gateSeed(t, db, `INSERT INTO immich_user_mappings (app_instance_uid, principal_uid, backend_user_id,
		backend_email, backend_name, password_secret_ref, updated_at)
		VALUES ('app-1', 'usr-dead', 'im-1', 'd@x', 'dead', 'auth/immich/usr-dead', ?)`, gateStamp())

	var n int64
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		n, err = CountRetiredIdentityRecords(context.Background(), q)
		return err
	}); err != nil {
		t.Fatalf("count retired identity records: %v", err)
	}
	// 十条退休记录:授权 3(usr-dead/group:grp-dead/app-dead)+ 上传 1 +
	// 配额 1 + 设备 1 + 回收站 1('' 不计)+ 操作行 1 + 两族映射 2。
	if n != 10 {
		t.Fatalf("retired identity records = %d, want 10 (write-after-observe against the seeded ledger)", n)
	}
}
