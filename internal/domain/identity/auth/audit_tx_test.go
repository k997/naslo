package auth

// audit_tx_test.go — 凭据面同事务审计发射钉测(naslo-2ea0 绑定方向,
// naslo-duik 补移除方向):
//   - TOTP 确认绑定(ConfirmTOTPEnrollment,槽位晋升+代次提升的同一条
//     事务)→ credential.set(建立第二因子凭据;details factor=totp);
//   - passkey 注册完成(insertPasskeyRow,凭据行+代次提升同一条事务)
//     → credential.set(details factor=passkey + credential_id);
//   - TOTP 解除(DisableTOTP)/ passkey 移除(RemovePasskey)→
//     credential.remove(naslo-duik 缺口①:凭据移除事实,details
//     change=remove,passkey 行携 credential_id);
//   - 审计写失败 → 业务写同事务回滚(槽位不晋升/不清、凭据行不落/不删);
//   - 动作词汇逐字钉 audit 域白名单(_test 跨包合法,archtest (a) 只限
//     生产 import;词汇单点在 internal/domain/audit)。
//
// actor 形状:TOTP/passkey 管理面是纯自助面(api 会话门证明会话主体 ==
// 目标 uid),域发射以 uid 记 actor;自助面上 target==actor 是门结构性
// 保证。审计写失败注入:DROP audit_events(发射点 INSERT 必败)。

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// countAuthAuditRows 统计 audit_events 里 action 的行数。
func countAuthAuditRows(t *testing.T, w *testWorld, action string) int {
	t.Helper()
	var n int
	if err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(w.ctx,
			"SELECT count(*) FROM audit_events WHERE action = ?", action).Scan(&n)
	}); err != nil {
		t.Fatalf("count audit_events: %v", err)
	}
	return n
}

// mustAuthAuditRow 读回 (action, actor) 的审计行并核对 source/result
// (naslo-9i7n 起按 actor 过滤:装置 seedCredential 的 fixture 行与本测
// 业务行同 action 不同 actor,表内不再有「每 action 恰一行」的全局性质);
// 返回 target 与 details_json。
func mustAuthAuditRow(t *testing.T, w *testWorld, action, wantActor string) (target, details string) {
	t.Helper()
	var src, result string
	var actorAny any
	err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(w.ctx,
			`SELECT source, actor_id, result, target, details_json FROM audit_events
			 WHERE action = ? AND actor_id = ?`, action, wantActor).
			Scan(&src, &actorAny, &result, &target, &details)
	})
	if err != nil {
		t.Fatalf("read %s audit row: %v", action, err)
	}
	if src != string(audit.SourceAPI) {
		t.Fatalf("audit source = %q, want API", src)
	}
	if result != string(audit.ResultOK) {
		t.Fatalf("audit result = %q, want OK", result)
	}
	actor, _ := actorAny.(string)
	if actor != wantActor {
		t.Fatalf("audit actor = %q, want the session principal %q (self-service face: target==actor)", actor, wantActor)
	}
	return target, details
}

// authDropAuditEvents 注入审计写失败。
func authDropAuditEvents(t *testing.T, w *testWorld) {
	t.Helper()
	if err := w.db.Mutate(w.ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("DROP TABLE audit_events")
		return err
	}); err != nil {
		t.Fatalf("drop audit_events: %v", err)
	}
}

// TOTP 确认绑定落 credential.set 审计行(同事务:槽位晋升提交 ⇔ 审计行
// 提交;actor=自助主体,target=主体 uid;begin 只是 pending 槽,不发)。
func TestConfirmTOTPEnrollmentLandsCredentialSetAudit(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	secret, _, err := w.s.BeginTOTPEnrollment(w.ctx, uid, totpNow)
	if err != nil {
		t.Fatalf("BeginTOTPEnrollment: %v", err)
	}
	// 基线:装置 seedCredential 的 credential.set 行(actor=u-admin)先在;
	// 确认只应再加一行(begin 是 pending 槽,不是凭据变更)。
	before := countAuthAuditRows(t, w, "credential.set")
	if _, err := w.s.ConfirmTOTPEnrollment(w.ctx, uid, totpCodeFor(t, secret, totpNow), totpNow.Add(time.Second)); err != nil {
		t.Fatalf("ConfirmTOTPEnrollment: %v", err)
	}
	if got := countAuthAuditRows(t, w, "credential.set"); got != before+1 {
		t.Fatalf("audit rows for credential.set = %d, want exactly %d (begin is a pending slot, not a credential change)", got, before+1)
	}
	target, details := mustAuthAuditRow(t, w, "credential.set", uid)
	if target != uid {
		t.Fatalf("audit target = %q, want the enrolled principal %q", target, uid)
	}
	if details == "" || details == "{}" {
		t.Fatalf("audit details = %q, want the factor facts", details)
	}
}

// passkey 注册完成落 credential.set 审计行(同事务:凭据行提交 ⇔ 审计行
// 提交;details 携带 credential_id)。
func TestFinishPasskeyRegistrationLandsCredentialSetAudit(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])
	options, err := w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if err != nil {
		t.Fatalf("BeginPasskeyRegistration: %v", err)
	}
	// 基线:装置 seedCredential 的 credential.set 行(actor=u-admin)先在,
	// 注册只应再加一行。
	before := countAuthAuditRows(t, w.testWorld, "credential.set")
	id, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, "test key",
		authn.RegistrationResponse(optionsChallenge(t, options)), pkNow)
	if err != nil {
		t.Fatalf("FinishPasskeyRegistration: %v", err)
	}
	if got := countAuthAuditRows(t, w.testWorld, "credential.set"); got != before+1 {
		t.Fatalf("audit rows for credential.set = %d, want exactly %d", got, before+1)
	}
	target, details := mustAuthAuditRow(t, w.testWorld, "credential.set", uid)
	if target != uid {
		t.Fatalf("audit target = %q, want the enrolling principal %q", target, uid)
	}
	if !strings.Contains(details, id) {
		t.Fatalf("audit details = %q, want the registered credential id %q", details, id)
	}
}

// 负例:审计写失败 → TOTP 确认回滚(槽位不晋升,ACTIVE 记录缺席)。
func TestConfirmTOTPAuditFailureRollsBackPromotion(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	secret, _, err := w.s.BeginTOTPEnrollment(w.ctx, uid, totpNow)
	if err != nil {
		t.Fatalf("BeginTOTPEnrollment: %v", err)
	}
	authDropAuditEvents(t, w)
	if _, err := w.s.ConfirmTOTPEnrollment(w.ctx, uid, totpCodeFor(t, secret, totpNow), totpNow.Add(time.Second)); err == nil {
		t.Fatal("confirm must fail when the audit write fails (same-transaction shape)")
	}
	if w.s.HasActiveTOTP(w.ctx, uid) {
		t.Fatal("TOTP slot must stay unpromoted after audit-failure rollback")
	}
}

// 负例:审计写失败 → passkey 凭据行不落。
func TestPasskeyAuditFailureRollsBackRegistration(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])
	options, err := w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if err != nil {
		t.Fatalf("BeginPasskeyRegistration: %v", err)
	}
	authDropAuditEvents(t, w.testWorld)
	if _, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, "test key",
		authn.RegistrationResponse(optionsChallenge(t, options)), pkNow); err == nil {
		t.Fatal("registration must fail when the audit write fails (same-transaction shape)")
	}
	keys, err := w.face.ListPasskeys(w.ctx, uid)
	if err != nil {
		t.Fatalf("list passkeys: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("passkeys = %+v, want zero rows after audit-failure rollback", keys)
	}
}

// TOTP 解除绑定落 credential.remove 审计行(naslo-duik 缺口①:解除是
// 「凭据移除」事实,2ea0 只接了绑定方向;同事务:双槽清空提交 ⇔ 审计行
// 提交;解除码用确认后下一块,与 TestTOTPDisableFlow 同款时序)。
func TestDisableTOTPLandsCredentialRemoveAudit(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	secret := mustEnrollActive(t, w, uid)
	t1 := totpNow.Add(TOTPPeriodSeconds * time.Second)
	if _, err := w.s.DisableTOTP(w.ctx, uid, totpCodeFor(t, secret, t1), t1); err != nil {
		t.Fatalf("DisableTOTP: %v", err)
	}
	if got := countAuthAuditRows(t, w, "credential.remove"); got != 1 {
		t.Fatalf("audit rows for credential.remove = %d, want exactly 1", got)
	}
	target, details := mustAuthAuditRow(t, w, "credential.remove", uid)
	if target != uid {
		t.Fatalf("audit target = %q, want the unbinding principal %q", target, uid)
	}
	if !strings.Contains(details, `"factor":"totp"`) {
		t.Fatalf("audit details = %q, want the factor fact", details)
	}
}

// passkey 移除落 credential.remove 审计行(naslo-duik 缺口①;同事务:
// 凭据行删除提交 ⇔ 审计行提交;details 携带被移除的 credential_id)。
func TestRemovePasskeyLandsCredentialRemoveAudit(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])
	options, err := w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if err != nil {
		t.Fatalf("BeginPasskeyRegistration: %v", err)
	}
	id, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, "test key",
		authn.RegistrationResponse(optionsChallenge(t, options)), pkNow)
	if err != nil {
		t.Fatalf("FinishPasskeyRegistration: %v", err)
	}
	if _, err := w.face.RemovePasskey(w.ctx, uid, id, pkNow.Add(time.Minute)); err != nil {
		t.Fatalf("RemovePasskey: %v", err)
	}
	if got := countAuthAuditRows(t, w.testWorld, "credential.remove"); got != 1 {
		t.Fatalf("audit rows for credential.remove = %d, want exactly 1", got)
	}
	_, details := mustAuthAuditRow(t, w.testWorld, "credential.remove", uid)
	if !strings.Contains(details, id) {
		t.Fatalf("audit details = %q, want the removed credential id %q", details, id)
	}
}

// 负例:审计写失败 → TOTP 解除回滚(在册槽位保持)。
func TestDisableTOTPAuditFailureRollsBackUnbind(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	secret := mustEnrollActive(t, w, uid)
	t1 := totpNow.Add(TOTPPeriodSeconds * time.Second)
	authDropAuditEvents(t, w)
	if _, err := w.s.DisableTOTP(w.ctx, uid, totpCodeFor(t, secret, t1), t1); err == nil {
		t.Fatal("disable must fail when the audit write fails (same-transaction shape)")
	}
	if !w.s.HasActiveTOTP(w.ctx, uid) {
		t.Fatal("TOTP slot must stay active after audit-failure rollback")
	}
}

// 负例:审计写失败 → passkey 移除回滚(凭据行仍在)。
func TestRemovePasskeyAuditFailureRollsBackRemoval(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])
	options, err := w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if err != nil {
		t.Fatalf("BeginPasskeyRegistration: %v", err)
	}
	id, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, "test key",
		authn.RegistrationResponse(optionsChallenge(t, options)), pkNow)
	if err != nil {
		t.Fatalf("FinishPasskeyRegistration: %v", err)
	}
	authDropAuditEvents(t, w.testWorld)
	if _, err := w.face.RemovePasskey(w.ctx, uid, id, pkNow.Add(time.Minute)); err == nil {
		t.Fatal("remove must fail when the audit write fails (same-transaction shape)")
	}
	keys, err := w.face.ListPasskeys(w.ctx, uid)
	if err != nil {
		t.Fatalf("list passkeys: %v", err)
	}
	if len(keys) != 1 {
		t.Fatalf("passkeys after failed-audit remove = %+v, want the row intact", keys)
	}
}

// —— 词汇钉:域内动作字面量逐字等于 audit 域白名单常量(漂移即红)。 ——
func TestAuthAuditActionPinnedToAuditVocabulary(t *testing.T) {
	if auditActionCredentialSet != audit.ActionCredentialSet {
		t.Fatalf("auth audit action %q drifts from audit.ActionCredentialSet %q",
			auditActionCredentialSet, audit.ActionCredentialSet)
	}
	if auditActionCredentialRemove != audit.ActionCredentialRemove {
		t.Fatalf("auth audit action %q drifts from audit.ActionCredentialRemove %q",
			auditActionCredentialRemove, audit.ActionCredentialRemove)
	}
	// 管理员重置腿的字面量(naslo-x1ir①)同钉。
	if auditActionCredentialReset != audit.ActionCredentialReset {
		t.Fatalf("auth audit action %q drifts from audit.ActionCredentialReset %q",
			auditActionCredentialReset, audit.ActionCredentialReset)
	}
}

// ---- 私有副本白名单执法(naslo-rgyc)------------------------------------
//
// appendCredentialAuditTxAs 曾只做值截断:键形/键数/控制字符/秘密形键全部
// 放行——同一张 audit_events 表,中央 audit.AppendTx 与 notify 域镜像副本
// 都在写入点执法,本域是两套纪律的缺口。以下钉测把中央规则逐条镜像到本
// 写入点。

// runCredentialAuditAppend 在一个 Mutate 内经真实入口直发一条凭据面审计
// 行(白名单钉测的施加动作)。
func runCredentialAuditAppend(t *testing.T, w *testWorld, details map[string]string) error {
	t.Helper()
	return w.db.Mutate(w.ctx, func(tx *sql.Tx) error {
		return appendCredentialAuditTxAs(w.ctx, tx, auditSourceHeader,
			"usr-auditpin", "usr-auditpin", auditActionCredentialSet, details)
	})
}

// TestAppendCredentialAuditTxEnforcesDetailWhitelist:四类拒绝(修前全部
// 放行)——秘密形键(x_token)、17 键、含 \n 的值、大写开头键,外加
// 键形/长度/值长度的其余边界,一律 typed SCHEMA_INVALID、一行不落;合法
// details(含两个登记豁免的取证事实键 credential_id/credential_epoch)
// 照常放行。
func TestAppendCredentialAuditTxEnforcesDetailWhitelist(t *testing.T) {
	w := newTestWorld(t)
	ok := map[string]string{
		"factor": "totp", "change": "confirm", "credential_epoch": "2",
		"credential_id": "cred-io-_0A",
	}
	seventeen := make(map[string]string, 17)
	for i := 0; i < 17; i++ {
		seventeen[fmt.Sprintf("fact_%02d", i)] = "x"
	}
	cases := []struct {
		name    string
		details map[string]string
	}{
		{"secret-shaped key", map[string]string{"x_token": "redacted"}},
		{"17 keys", seventeen},
		{"newline in value", map[string]string{"factor": "totp\ninject"}},
		{"uppercase key", map[string]string{"Factor": "totp"}},
		{"credential-shaped key outside the exemption", map[string]string{"credential_hash": "phc"}},
		{"password-shaped key", map[string]string{"x_password": "phc"}},
		{"over-long value", map[string]string{"factor": strings.Repeat("a", 513)}},
		{"over-long key", map[string]string{strings.Repeat("k", 33): "x"}},
		{"empty key", map[string]string{"": "x"}},
		{"key starting with a digit", map[string]string{"0factor": "totp"}},
		{"tab in value", map[string]string{"factor": "totp\tinject"}},
	}
	for _, tc := range cases {
		err := runCredentialAuditAppend(t, w, tc.details)
		if err == nil {
			t.Errorf("%s: append accepted, want typed refusal", tc.name)
			continue
		}
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", tc.name, err)
		}
	}
	if err := runCredentialAuditAppend(t, w, ok); err != nil {
		t.Fatalf("ok details refused: %v", err)
	}
	// 拒绝是「一行不落」:拒绝用例零残留。
	if got := countAuthAuditRows(t, w, "credential.set"); got != 1 {
		t.Fatalf("credential.set rows = %d, want exactly 1 (the ok case only)", got)
	}
}

// TestCredentialAuditSecretPartsMirrorCentral:本域私有秘密形子串表逐字
// 镜像中央 audit 域的 secretKeyParts(audit.go 未导出,以同形字面量钉;
// 任一侧漂移即红)。
func TestCredentialAuditSecretPartsMirrorCentral(t *testing.T) {
	want := []string{
		"password", "passwd", "token", "secret", "credential", "authorization",
		"cookie", "apikey", "api_key", "otp", "totp", "seed", "private_key",
	}
	if len(credentialAuditSecretKeyParts) != len(want) {
		t.Fatalf("secret key parts = %d words, want %d (mirror of the audit domain)",
			len(credentialAuditSecretKeyParts), len(want))
	}
	for i := range want {
		if credentialAuditSecretKeyParts[i] != want[i] {
			t.Fatalf("secret key part %d = %q, want %q", i, credentialAuditSecretKeyParts[i], want[i])
		}
	}
	// 逐词行为钉:含任一子串的键名(豁免键除外)被拒。
	w := newTestWorld(t)
	for _, part := range credentialAuditSecretKeyParts {
		key := "x_" + part
		if err := runCredentialAuditAppend(t, w, map[string]string{key: "v"}); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("key %q (contains %q) accepted, want refusal", key, part)
		}
	}
}

// TestCredentialAuditSecretKeyExemptionsAreExact:两个取证事实键的豁免
// 逐字钉死——键集恰为 credential_id/credential_epoch(两个控制库列名的
// 镜像键:passkey 公开句柄、公开代次计数器,均非秘密材料,登记理由见
// audit_tx.go),多了少了都红;豁免是精确键匹配,不是 credential 子串的
// 整体放行(带该子串的其他键名照拒,见上表 credential_hash 用例)。
func TestCredentialAuditSecretKeyExemptionsAreExact(t *testing.T) {
	if len(credentialAuditSecretKeyExemptions) != 2 {
		t.Fatalf("secret key exemptions = %v, want exactly credential_id/credential_epoch",
			credentialAuditSecretKeyExemptions)
	}
	for _, key := range []string{"credential_id", "credential_epoch"} {
		if !credentialAuditSecretKeyExemptions[key] {
			t.Fatalf("secret key exemption set misses %q", key)
		}
	}
}
