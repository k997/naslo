package api

// account_credential_reauth_test.go — naslo-zhop 的钉测:自助凭据
// 绑定/移除面(passkey setup/remove、TOTP enable/disable)要求操作
// 绑定的一次性重新认证票(§4.1 敏感操作一次性重新认证覆盖凭据变更
// 族;§12「绑定的前置门槛与 TOTP 相同」)。
//
// 修前红(2026-10-20 逐字保存,与修复同批转绿):
//
//	--- FAIL: TestPasskeySetupRequiresReauthTicketRed (0.00s)
//	    account_credential_reauth_test.go:38: passkey setup without a reauth ticket = 200 {"publicKey":{"challenge":"abc"}}, want 428 PRECONDITION_REQUIRED
//	--- FAIL: TestPasskeyRemoveRequiresReauthTicketRed (0.00s)
//	    account_credential_reauth_test.go:51: passkey remove without a reauth ticket = 200 {"removed":true,"credentialEpoch":4}, want 428 PRECONDITION_REQUIRED
//	--- FAIL: TestTOTPEnableRequiresReauthTicketRed (0.00s)
//	    account_credential_reauth_test.go:69: totp enable without a reauth ticket = 200 {"enabled":true,"credentialEpoch":2}, want 428 PRECONDITION_REQUIRED
//	--- FAIL: TestTOTPDisableRequiresReauthTicketRed (0.00s)
//	    account_credential_reauth_test.go:87: totp disable without a reauth ticket = 200 {"enabled":false,"credentialEpoch":2}, want 428 PRECONDITION_REQUIRED
//
// 全链走真实管线:ReauthService(口令腿)签发票 → 变更动词携
// X-Naslo-Reauth 消费 → 账本断言单次消费。fakeCreds/fakeTOTPSessions
// 把会话钉在 usr-1(admin/pw),票的目标必须等于该主体自己的 uid。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// totpPost 发一个带会话 cookie 的 TOTP 管理面请求。
func totpPost(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "raw"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// credentialReauthFixture 是全链钉测的装配:真实 ReauthService(口令
// 腿)+ 注入的 Passkey/TOTP 服务,共享同一 fake 会话(usr-1)与
// authorize 策略(adminOK 决定管理族取票是否放行——自助族永不走它)。
type credentialReauthFixture struct {
	reauth   *ReauthService
	ledger   *reauthTestLedger
	passkey  *PasskeyService
	totp     *TOTPService
	adminOK  bool
	adminHit bool
}

func newCredentialReauthFixture(t *testing.T, adminOK bool, m PasskeyCredentialManager) *credentialReauthFixture {
	t.Helper()
	ledger := newReauthTestLedger()
	f := &credentialReauthFixture{ledger: ledger, adminOK: adminOK}
	authorize := func(context.Context, string) error {
		f.adminHit = true
		if !adminOK {
			return errs.E(errs.CodePermissionDenied, "identity: sensitive management requires the admin role")
		}
		return nil
	}
	var err error
	f.reauth, err = NewReauthService(ReauthDeps{
		Ledger:    ledger,
		Sessions:  fakeTOTPSessions{},
		Authorize: authorize,
		Passwords: fakeCreds{},
		Factors:   fakeFactorJudge{answer: func(string, string) LoginFactor { return FactorNone }},
		Limiter:   &countingLimiter{},
		TokenHash: reauthTestHash,
		Now:       func() time.Time { return reauthTestNow },
	})
	if err != nil {
		t.Fatalf("NewReauthService: %v", err)
	}
	f.passkey, err = NewPasskeyService(PasskeyDeps{
		Manager:  m,
		Login:    &fakePasskeyLogin{},
		Sessions: fakeTOTPSessions{},
		Issuer:   fakeSessions{},
		Limiter:  &countingLimiter{},
		Reauth:   f.reauth,
		Now:      func() time.Time { return loginTestNow },
	})
	if err != nil {
		t.Fatalf("NewPasskeyService: %v", err)
	}
	f.totp, err = NewTOTPService(TOTPDeps{
		Manager:  fakeTOTPManager{},
		Judge:    fakeFactorJudge{},
		Sessions: fakeTOTPSessions{},
		Reauth:   f.reauth,
		Status:   fakeTOTPStatus{},
	})
	if err != nil {
		t.Fatalf("NewTOTPService: %v", err)
	}
	return f
}

// issue 用口令腿取一张自助凭据票(会话 usr-1;目标必须是 usr-1)。
func (f *credentialReauthFixture) issue(t *testing.T, operation, target, intent string) string {
	t.Helper()
	body := `{"operation":"` + operation + `","target":"` + target + `","intent":` + intent + `,"password":"pw"}`
	rec := reauthRequest(t, f.reauth.Handler(), "/api/v1/account/reauth", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("issue %s = %d %s", operation, rec.Code, rec.Body.String())
	}
	var response reauthTicketResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || !validOpaqueReauthToken(response.Ticket) {
		t.Fatalf("ticket response = %s (%v)", rec.Body.String(), err)
	}
	return response.Ticket
}

// credentialPost 发一个带会话 cookie 与可选票头的变更请求。
func credentialPost(t *testing.T, h http.Handler, path, body, ticket string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "raw-session-token"})
	if ticket != "" {
		req.Header.Set(ReauthHeader, ticket)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestPasskeySetupAndRemoveRequireOperationBoundReauth:红测的转正——
// 无票 428;他操作/他意图/过期票 401;有效票成功且单次消费。
func TestPasskeySetupAndRemoveRequireOperationBoundReauth(t *testing.T) {
	f := newCredentialReauthFixture(t, false, &fakePasskeyManager{
		options: json.RawMessage(`{"publicKey":{"challenge":"abc"}}`), removeEpoch: 4,
	})
	h := f.passkey.Handler()

	// 无票:428 PRECONDITION_REQUIRED(修前红点,逐字转绿)。
	rec := credentialPost(t, h, "/api/v1/account/passkey/setup", "", "")
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("setup without a ticket = %d %s, want 428", rec.Code, rec.Body.String())
	}
	rec = credentialPost(t, h, "/api/v1/account/passkey/remove", `{"id":"cred-id-1"}`, "")
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("remove without a ticket = %d %s, want 428", rec.Code, rec.Body.String())
	}

	// 他操作票(TOTP 词)不可用于 passkey 动词。
	foreign := f.issue(t, ReauthOpAccountTOTPEnable, "usr-1", `{}`)
	rec = credentialPost(t, h, "/api/v1/account/passkey/setup", "", foreign)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("setup with a totp ticket = %d %s, want 401", rec.Code, rec.Body.String())
	}
	// 意图不匹配:remove 的票必须绑定 {"id":...}。
	mismatched := f.issue(t, ReauthOpAccountPasskeyRemove, "usr-1", `{}`)
	rec = credentialPost(t, h, "/api/v1/account/passkey/remove", `{"id":"cred-id-1"}`, mismatched)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("remove with an intent-mismatched ticket = %d %s, want 401", rec.Code, rec.Body.String())
	}
	// 过期票:账本行 ExpiresAt 置于过去,预留必拒。
	expired := f.issue(t, ReauthOpAccountPasskeySetup, "usr-1", `{}`)
	f.ledger.mu.Lock()
	if row, ok := f.ledger.rows[reauthTestHash(expired)]; ok {
		row.record.ExpiresAt = reauthTestNow.Add(-time.Second)
		f.ledger.rows[reauthTestHash(expired)] = row
	}
	f.ledger.mu.Unlock()
	rec = credentialPost(t, h, "/api/v1/account/passkey/setup", "", expired)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("setup with an expired ticket = %d %s, want 401", rec.Code, rec.Body.String())
	}

	// 有效票:setup 成功,options 逐字透传;票被结算为 CONSUMED。
	setupTicket := f.issue(t, ReauthOpAccountPasskeySetup, "usr-1", `{}`)
	rec = credentialPost(t, h, "/api/v1/account/passkey/setup", "", setupTicket)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"publicKey":{"challenge":"abc"}}` {
		t.Fatalf("setup with a valid ticket = %d %s", rec.Code, rec.Body.String())
	}
	row, ok := f.ledger.row(reauthTestHash(setupTicket))
	if !ok || row.state != "CONSUMED" {
		t.Fatalf("setup ticket state = %+v exists=%v, want CONSUMED", row, ok)
	}
	// 单次消费:重放已消费票 → 401。
	rec = credentialPost(t, h, "/api/v1/account/passkey/setup", "", setupTicket)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("setup ticket replay = %d %s, want 401", rec.Code, rec.Body.String())
	}

	// 有效票:remove 成功(意图 {"id":...} 与请求体逐字绑定)。
	removeTicket := f.issue(t, ReauthOpAccountPasskeyRemove, "usr-1", `{"id":"cred-id-1"}`)
	rec = credentialPost(t, h, "/api/v1/account/passkey/remove", `{"id":"cred-id-1"}`, removeTicket)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed":true`) {
		t.Fatalf("remove with a valid ticket = %d %s", rec.Code, rec.Body.String())
	}
	// enable 不在步升门内(naslo-zhop 裁决:attestation 响应不可预绑定,
	// 前置门槛由 setup 的票经仪式认领传递):无票照常工作。
	rec = credentialPost(t, h, "/api/v1/account/passkey/enable",
		`{"label":"yubikey","credential":{"id":"aGk","response":{}}}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("enable (ceremony-gated, not ticket-gated) = %d %s", rec.Code, rec.Body.String())
	}
}

// TestTOTPEnableAndDisableRequireFreshReauth:同形钉测的 TOTP 腿。
// 票意图 {}(6 位码 30 秒时效,不可预绑定;新鲜凭据证明在取票步)。
func TestTOTPEnableAndDisableRequireFreshReauth(t *testing.T) {
	f := newCredentialReauthFixture(t, false, &fakePasskeyManager{})
	h := f.totp.Handler()

	// 无票:428(修前红点,逐字转绿)。
	rec := totpPost(t, h, "/api/v1/account/totp/enable", `{"code":"123456"}`)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("totp enable without a ticket = %d %s, want 428", rec.Code, rec.Body.String())
	}
	rec = totpPost(t, h, "/api/v1/account/totp/disable", `{"code":"123456"}`)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("totp disable without a ticket = %d %s, want 428", rec.Code, rec.Body.String())
	}

	// 他操作票不可用于 TOTP 动词。
	foreign := f.issue(t, ReauthOpAccountPasskeySetup, "usr-1", `{}`)
	rec = credentialPost(t, h, "/api/v1/account/totp/enable", `{"code":"123456"}`, foreign)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("totp enable with a passkey ticket = %d %s, want 401", rec.Code, rec.Body.String())
	}

	// 码的 schema 边仍在票门之前:坏码 422,不消耗票。
	badCodeTicket := f.issue(t, ReauthOpAccountTOTPEnable, "usr-1", `{}`)
	rec = credentialPost(t, h, "/api/v1/account/totp/enable", `{"code":"12a456"}`, badCodeTicket)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("malformed code = %d %s, want 422", rec.Code, rec.Body.String())
	}
	row, _ := f.ledger.row(reauthTestHash(badCodeTicket))
	if row.state != "ACTIVE" {
		t.Fatalf("schema refusal consumed the ticket: state=%s", row.state)
	}

	// 有效票:enable/disable 成功且单次消费。
	enableTicket := f.issue(t, ReauthOpAccountTOTPEnable, "usr-1", `{}`)
	rec = credentialPost(t, h, "/api/v1/account/totp/enable", `{"code":"123456"}`, enableTicket)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("totp enable with a valid ticket = %d %s", rec.Code, rec.Body.String())
	}
	rec = credentialPost(t, h, "/api/v1/account/totp/enable", `{"code":"123456"}`, enableTicket)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("totp enable ticket replay = %d %s, want 401", rec.Code, rec.Body.String())
	}
	disableTicket := f.issue(t, ReauthOpAccountTOTPDisable, "usr-1", `{}`)
	rec = credentialPost(t, h, "/api/v1/account/totp/disable", `{"code":"123456"}`, disableTicket)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("totp disable with a valid ticket = %d %s", rec.Code, rec.Body.String())
	}
	// setup 不要票(naslo-zhop 裁决:PENDING 种子不是激活的登录法)。
	rec = totpPost(t, h, "/api/v1/account/totp/setup", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("totp setup (no step-up by design) = %d %s", rec.Code, rec.Body.String())
	}
}

// TestReauthIssueSelfServiceVocabularyAuthorization:取票面的词族分派
// ——自助凭据族对普通会话(非 admin)开放且钉死目标=会话自己的主体;
// 管理族仍走注入的管理员门(403 逐字透传)。
func TestReauthIssueSelfServiceVocabularyAuthorization(t *testing.T) {
	f := newCredentialReauthFixture(t, false, &fakePasskeyManager{})
	h := f.reauth.Handler()

	// 非 admin 会话可为自己的账户取自助凭据票(口令步升通过)。
	selfTicket := f.issue(t, ReauthOpAccountPasskeySetup, "usr-1", `{}`)
	if f.adminHit {
		t.Fatal("self-service issuance consulted the admin gate")
	}
	row, ok := f.ledger.row(reauthTestHash(selfTicket))
	if !ok || row.record.Operation != ReauthOpAccountPasskeySetup || row.record.Target != "usr-1" {
		t.Fatalf("self-service ticket binding = %+v exists=%v", row.record, ok)
	}

	// 自助族的目标钉死会话自己的主体:给别人的账户取票 → 403。
	rec := reauthRequest(t, h, "/api/v1/account/reauth",
		`{"operation":"account.passkey.remove","target":"usr-victim","intent":{},"password":"pw"}`)
	if rec.Code != errs.CodePermissionDenied.HTTPStatus() {
		t.Fatalf("self-service ticket for another account = %d %s, want 403", rec.Code, rec.Body.String())
	}

	// 管理族对非 admin 仍 403(管理员门语义保持)。
	rec = reauthRequest(t, h, "/api/v1/account/reauth",
		`{"operation":"identity.account.role","target":"usr-2","intent":{"role":"USER"},"password":"pw"}`)
	if rec.Code != errs.CodePermissionDenied.HTTPStatus() {
		t.Fatalf("management vocabulary for a non-admin = %d %s, want 403", rec.Code, rec.Body.String())
	}
	// 词表外操作:422(既有形状语义)。
	rec = reauthRequest(t, h, "/api/v1/account/reauth",
		`{"operation":"not.a.word","target":"usr-1","intent":{},"password":"pw"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown operation = %d %s, want 422", rec.Code, rec.Body.String())
	}
}

// TestReauthIssueManagementVocabularyStillRequiresAdmin:admin 会话对
// 管理族取票照常放行(不放松任何既有门)。
func TestReauthIssueManagementVocabularyStillRequiresAdmin(t *testing.T) {
	f := newCredentialReauthFixture(t, true, &fakePasskeyManager{})
	ticket := f.issue(t, ReauthOpIdentityAccountRole, "usr-target", `{"role":"USER"}`)
	row, ok := f.ledger.row(reauthTestHash(ticket))
	if !ok || row.record.Operation != ReauthOpIdentityAccountRole || row.record.Target != "usr-target" {
		t.Fatalf("management ticket binding = %+v exists=%v", row.record, ok)
	}
}
