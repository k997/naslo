package auth

// 协议专用账户的登录面拒绝(naslo-8pdi;architecture.md §6.1 能力矩阵
// 「登录 NASlo:协议专用账户=否」)。
//
// 两道门:
//   - 结构门(既有):密码登录解析只查 source=LOCAL AND type=USER
//     (identity.LookupLoginPrincipal)——PROTOCOL 主体结构上就不在登录
//     解析面,AuthenticatePassword 对协议账号名恒给「未知登录名」的同一
//     公开答案;
//   - 凭据面门(本票):登录凭据面(密码/TOTP/passkey 共用的
//     requireUsablePrincipal 闸)只对 USER 主体开口——给 PROTOCOL 主体
//     建立登录凭据是类别错误(凭据永远无法被登录链消费,却让
//     identity_credentials 携带一个假的「可认证主体」事实),typed 拒绝。

import (
	"testing"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/errs"
)

// TestProtocolAccountCannotAuthenticatePassword:协议账号名在密码登录解析
// 面外,任何口令都拿不到会话资格(与未知登录名同一公开答案,不区分)。
func TestProtocolAccountCannotAuthenticatePassword(t *testing.T) {
	w := newTestWorld(t)
	p, err := identity.CreateProtocolAccount(w.ctx, w.db, "immich-smb")
	if err != nil {
		t.Fatalf("create protocol account: %v", err)
	}
	// 协议凭据供给在账(供给腿的记账),登录面仍结构拒绝。
	if err := identity.RecordProtocolCredential(w.ctx, w.db, p.UID, identity.ProtocolSMB); err != nil {
		t.Fatalf("record protocol credential: %v", err)
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "immich-smb", testPassword); ok {
		t.Fatal("protocol account authenticated via the password login face")
	}
	// 会话语义的自然成立(票面④):会话签发只发生在认证成功之后——密码
	// 登录解析只认 LOCAL/USER(本测),passkey/TOTP 登记走会话守卫的自助
	// 端点,协议主体无会话可持、无凭据面可登记(下一测)。凭据面拒绝保证
	// identity_credentials 永不为协议主体携带「可认证主体」的假事实。
}

// TestProtocolAccountRefusesLoginCredential:登录凭据面对 PROTOCOL 主体
// typed 拒绝——凭据写不入 identity_credentials,不会留下「可认证主体」
// 的假事实。
func TestProtocolAccountRefusesLoginCredential(t *testing.T) {
	w := newTestWorld(t)
	p, err := identity.CreateProtocolAccount(w.ctx, w.db, "immich-smb")
	if err != nil {
		t.Fatalf("create protocol account: %v", err)
	}
	cred, err := DeriveCredential(testPassword)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if _, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, p.UID, cred, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), seedAuditActor); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("establish login credential on protocol principal: err = %v, want typed UNSUPPORTED (the login credential face holds users only)", err)
	}
	// 原第二断言(SetCredential 派生后同闸拒绝)随非审计族删除(naslo-9i7n):
	// 闸是同一个 requireUsablePrincipal,写面只剩 Audited 变体,一条断言
	// 覆盖同一拒绝语义。
}
