package auth

// 管理员口令建立的同事务审计钉测(naslo-x1ir①;architecture.md §12「审计
// 失败只能使同一数据库事务回滚」)。覆盖:
//   - EstablishDerivedCredentialAudited 首建 → credential.set(actor=管理员,
//     target=被建立凭据的主体,两身份分列;details credential_epoch);
//   - 重置 → credential.reset;
//   - 审计写失败(DROP audit_events 注入)→ 密封材料与凭据行整支回滚,
//     零半态(无行无 blob 无审计)。
// 注入纪律同 audit_tx_test.go:DROP audit_events 是审计 INSERT 必败的
// 确定性替身。

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// auditedEstablishNow 是钉测的固定钟(jsonx 定宽 UTC 纪律同生产)。
var auditedEstablishNow = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func TestEstablishDerivedCredentialAuditedLandsSetAndResetRows(t *testing.T) {
	w := newTestWorld(t)
	uid := "usr-auditedadmin000"
	w.dbCreatePrincipal(uid, "audited")

	cred, err := DeriveCredential(testPassword)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}

	// 首建:credential.set,actor=管理员,target=主体,两身份分列。
	epoch, established, err := w.s.EstablishDerivedCredentialAudited(w.ctx, uid, cred, auditedEstablishNow, "u-admin")
	if err != nil {
		t.Fatalf("audited establish: %v", err)
	}
	if !established || epoch != 1 {
		t.Fatalf("first establish = epoch %d established %v, want epoch 1 established", epoch, established)
	}
	target, details := mustAuthAuditRow(t, w, "credential.set", "u-admin")
	if target != uid {
		t.Fatalf("audit target = %q, want the reset principal %q(actor/target 必须分列)", target, uid)
	}
	if !containsCredentialEpoch(details, 1) {
		t.Fatalf("audit details = %q, want credential_epoch=1", details)
	}

	// 重置:credential.reset,epoch=2。
	epoch, established, err = w.s.EstablishDerivedCredentialAudited(w.ctx, uid, cred, auditedEstablishNow.Add(time.Second), "u-admin")
	if err != nil {
		t.Fatalf("audited reset: %v", err)
	}
	if established || epoch != 2 {
		t.Fatalf("reset = epoch %d established %v, want epoch 2 not established", epoch, established)
	}
	target, details = mustAuthAuditRow(t, w, "credential.reset", "u-admin")
	if target != uid {
		t.Fatalf("reset audit target = %q, want %q", target, uid)
	}
	if !containsCredentialEpoch(details, 2) {
		t.Fatalf("reset audit details = %q, want credential_epoch=2", details)
	}
}

func TestEstablishDerivedCredentialAuditedAuditFailureRollsBack(t *testing.T) {
	w := newTestWorld(t)
	uid := "usr-auditedadmin001"
	w.dbCreatePrincipal(uid, "audited2")

	cred, err := DeriveCredential(testPassword)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	authDropAuditEvents(t, w)

	if _, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, uid, cred, auditedEstablishNow, "u-admin"); err == nil {
		t.Fatal("audited establish must fail when the audit write fails (same-transaction shape)")
	}
	// 密封材料与凭据行整支回滚:无凭据行、无 secret blob、无审计半态。
	if epoch, err := readCredentialEpoch(w.ctx, w.db, uid); err != nil || epoch != 0 {
		t.Fatalf("credential epoch after rollback = %d err=%v, want 0 (业务写随审计回滚)", epoch, err)
	}
	var blobs, rows int
	if err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		if err := q.QueryRowContext(w.ctx,
			`SELECT count(*) FROM secret_blobs WHERE secret_uid = ?`, passwordRef(uid)).Scan(&blobs); err != nil {
			return err
		}
		return q.QueryRowContext(w.ctx,
			`SELECT count(*) FROM identity_credentials WHERE principal_uid = ?`, uid).Scan(&rows)
	}); err != nil {
		t.Fatalf("count rolled-back rows: %v", err)
	}
	if blobs != 0 || rows != 0 {
		t.Fatalf("after rollback: secret_blobs=%d identity_credentials=%d, want 0/0 (密封材料不半落)", blobs, rows)
	}
}

// containsCredentialEpoch 判 details JSON 是否携带 credential_epoch=<n>
// (键为 §12 snake_case;旧驼峰键 credentialEpoch 在 audit 校验下不可写)。
func containsCredentialEpoch(details string, epoch int64) bool {
	want := `"credential_epoch":"` + strconv.FormatInt(epoch, 10) + `"`
	return strings.Contains(details, want)
}

// ---- 自助改密写半(naslo-vurw,§6.1)--------------------------------------
//
// RotateOwnPasswordAudited 的钉测:自助形状审计行(credential.set,
// actor=target=本人)、epoch 提升、旧口令失效/新口令生效、会话全灭钩子、
// 无凭据行 typed 拒绝、审计写失败整支回滚。

// rotateTestNewPassword 与 testPassword 同策略档但不同值。
const rotateTestNewPassword = "a brand new strong pw 42"

func TestRotateOwnPasswordAuditedLandsSelfServiceRow(t *testing.T) {
	w := newTestWorld(t)
	uid := "usr-rotateown0001"
	w.dbCreatePrincipal(uid, "rotateown")
	w.seedCredential(uid, testPassword, auditedEstablishNow)
	cred, err := DeriveCredential(rotateTestNewPassword)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}

	epoch, err := w.s.RotateOwnPasswordAudited(w.ctx, uid, cred, auditedEstablishNow.Add(time.Minute))
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if epoch != 2 {
		t.Fatalf("rotated epoch = %d, want 2", epoch)
	}
	// 旧口令失效、新口令生效(登录面同一验证路径)。
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "rotateown", testPassword); ok {
		t.Fatal("old password still verifies after rotation")
	}
	if got, ep, ok := w.s.AuthenticatePassword(w.ctx, "rotateown", rotateTestNewPassword); !ok || got.UID != uid || ep != 2 {
		t.Fatalf("new password verdict = %v/%d/%v", got, ep, ok)
	}
	// 审计行:credential.set,actor=target=本人(自助面形状)。
	target, details := mustAuthAuditRow(t, w, "credential.set", uid)
	if target != uid {
		t.Fatalf("audit target = %q, want %q (self-service: target==actor)", target, uid)
	}
	if !containsCredentialEpoch(details, 2) {
		t.Fatalf("audit details = %q, want credential_epoch=2", details)
	}
	// 不落 credential.reset 行(词形裁决:reset 是管理员重置他人)。
	var resets int
	if err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(w.ctx,
			`SELECT count(*) FROM audit_events WHERE action = 'credential.reset'`).Scan(&resets)
	}); err != nil {
		t.Fatalf("count reset rows: %v", err)
	}
	if resets != 0 {
		t.Fatalf("self-service rotation emitted %d credential.reset rows, want 0", resets)
	}
}

// TestRotateOwnPasswordAuditedRevokesSessions:改密代次提升吊销该主体全部
// 会话(NewSessionStore 装配的钩子;Resolve 的每请求 epoch 门是腰带)。
func TestRotateOwnPasswordAuditedRevokesSessions(t *testing.T) {
	w := newTestWorld(t)
	uid := "usr-rotateown0002"
	w.dbCreatePrincipal(uid, "rotateown2")
	w.seedCredential(uid, testPassword, auditedEstablishNow)
	sessions, err := NewSessionStore(w.s, w.db)
	if err != nil {
		t.Fatalf("session store: %v", err)
	}
	raw, _, err := sessions.Issue(w.ctx, uid, 1, auditedEstablishNow)
	if err != nil {
		t.Fatalf("issue session: %v", err)
	}
	if _, err := sessions.Resolve(w.ctx, raw, auditedEstablishNow.Add(time.Second)); err != nil {
		t.Fatalf("pre-rotation resolve: %v", err)
	}

	cred, err := DeriveCredential(rotateTestNewPassword)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if _, err := w.s.RotateOwnPasswordAudited(w.ctx, uid, cred, auditedEstablishNow.Add(time.Minute)); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if _, err := sessions.Resolve(w.ctx, raw, auditedEstablishNow.Add(2*time.Minute)); err == nil {
		t.Fatal("pre-rotation session still resolves after the credential change")
	} else if !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("post-rotation resolve error = %v, want typed UNAUTHORIZED", err)
	}
}

// TestRotateOwnPasswordAuditedWithoutCredentialRefuses:无凭据行的主体上
// 自助改密前提不成立 → typed UNAUTHORIZED,不建行、不落审计。
func TestRotateOwnPasswordAuditedWithoutCredentialRefuses(t *testing.T) {
	w := newTestWorld(t)
	uid := "usr-rotateown0003"
	w.dbCreatePrincipal(uid, "rotateown3")
	cred, err := DeriveCredential(rotateTestNewPassword)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if _, err := w.s.RotateOwnPasswordAudited(w.ctx, uid, cred, auditedEstablishNow); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("rotate without a credential row = %v, want typed UNAUTHORIZED", err)
	}
	if epoch, err := readCredentialEpoch(w.ctx, w.db, uid); err != nil || epoch != 0 {
		t.Fatalf("epoch after refusal = %d err=%v, want 0", epoch, err)
	}
	var rows int
	if err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(w.ctx,
			`SELECT count(*) FROM audit_events WHERE actor_id = ?`, uid).Scan(&rows)
	}); err != nil {
		t.Fatalf("count audit rows: %v", err)
	}
	if rows != 0 {
		t.Fatalf("refusal left %d audit rows", rows)
	}
}

// TestRotateOwnPasswordAuditedAuditFailureRollsBack:审计 INSERT 失败 →
// 密封材料与凭据行整支回滚,旧口令世界原样(零半态)。
func TestRotateOwnPasswordAuditedAuditFailureRollsBack(t *testing.T) {
	w := newTestWorld(t)
	uid := "usr-rotateown0004"
	w.dbCreatePrincipal(uid, "rotateown4")
	w.seedCredential(uid, testPassword, auditedEstablishNow)
	authDropAuditEvents(t, w)
	cred, err := DeriveCredential(rotateTestNewPassword)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if _, err := w.s.RotateOwnPasswordAudited(w.ctx, uid, cred, auditedEstablishNow.Add(time.Minute)); err == nil {
		t.Fatal("rotate must fail when the audit write fails (same-transaction shape)")
	}
	if epoch, err := readCredentialEpoch(w.ctx, w.db, uid); err != nil || epoch != 1 {
		t.Fatalf("epoch after rollback = %d err=%v, want 1 (业务写随审计回滚)", epoch, err)
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "rotateown4", testPassword); !ok {
		t.Fatal("old password stopped verifying after a rolled-back rotation")
	}
}
