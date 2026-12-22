package api

// passkey_test.go — naslo-bnw 的 api 面钉测:passkey 管理四端点 + 登录
// 两腿(消费者接口 + 顺序裁决)。域事实用 fake 消费者进入;fake 同时钉
// 住 cmd 适配器的闭合形状(PasskeyCredentialManager/PasskeyLoginVerifier
// 是装配在域 PasskeyFace 之上的窄面)。核心反枚举钉测:断言失败的公开
// 应答与口令错误逐字节同形;已解析主体的失败记账、未解析失败不记账;
// 告警缝复用 hm4.2 的同一事实形状。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/identity/auth"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// fakePasskeyManager 是 PasskeyCredentialManager 的最小 fake。
type fakePasskeyManager struct {
	options     json.RawMessage
	finishID    string
	finishEpoch int64
	finishErr   error
	removeErr   error
	removeEpoch int64
	list        []PasskeyDevice
	listErr     error
}

func (f *fakePasskeyManager) BeginPasskeyRegistration(string, time.Time) (json.RawMessage, error) {
	return f.options, nil
}
func (f *fakePasskeyManager) FinishPasskeyRegistration(string, string, []byte, time.Time) (string, int64, error) {
	return f.finishID, f.finishEpoch, f.finishErr
}
func (f *fakePasskeyManager) RemovePasskey(string, string, time.Time) (int64, error) {
	return f.removeEpoch, f.removeErr
}
func (f *fakePasskeyManager) ListPasskeys(string) ([]PasskeyDevice, error) {
	return f.list, f.listErr
}

// fakePasskeyLogin 是 PasskeyLoginVerifier 的最小 fake;invalid 决定
// 断言结果与「是否解析过主体」。
type fakePasskeyLogin struct {
	options      json.RawMessage
	creds        PasskeyCredentials
	invalid      bool
	resolved     bool
	infraFailure error
	finishCalls  int
	beginCalls   int
}

func (f *fakePasskeyLogin) BeginPasskeyLogin(time.Time) (json.RawMessage, error) {
	f.beginCalls++
	return f.options, nil
}
func (f *fakePasskeyLogin) FinishPasskeyLogin([]byte, time.Time) (PasskeyCredentials, bool, error) {
	f.finishCalls++
	switch {
	case f.infraFailure != nil:
		return PasskeyCredentials{}, false, f.infraFailure
	case f.invalid:
		creds := PasskeyCredentials{}
		if f.resolved {
			creds = f.creds
		}
		return creds, false, errUnauthorized("passkey: assertion did not verify")
	}
	return f.creds, true, nil
}

func errUnauthorized(msg string) error { return errs.E(errs.CodeUnauthorized, msg) }

func newPasskeyServiceForTest(t *testing.T, m PasskeyCredentialManager, l PasskeyLoginVerifier, lim LoginRateLimiter, alerts LoginAlertSink) *PasskeyService {
	t.Helper()
	svc, err := NewPasskeyService(PasskeyDeps{
		Manager:  m,
		Login:    l,
		Sessions: fakeTOTPSessions{},
		Issuer:   fakeSessions{},
		Limiter:  lim,
		Alerts:   alerts,
		Reauth:   reauthTestProtector{},
		Now:      func() time.Time { return loginTestNow },
	})
	if err != nil {
		t.Fatalf("NewPasskeyService: %v", err)
	}
	return svc
}

func pkPost(t *testing.T, h http.Handler, path, body string, withSession bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.RemoteAddr = "203.0.113.9:4432"
	if withSession {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "raw"})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestNewPasskeyServiceRequiresDeps:装配纪律(Manager/Login/Sessions/
// Issuer/Limiter/Reauth 缺一即拒;Alerts 可选)。
func TestNewPasskeyServiceRequiresDeps(t *testing.T) {
	base := func() PasskeyDeps {
		return PasskeyDeps{
			Manager: &fakePasskeyManager{}, Login: &fakePasskeyLogin{},
			Sessions: fakeTOTPSessions{}, Issuer: fakeSessions{},
			Limiter: &countingLimiter{}, Reauth: reauthTestProtector{},
		}
	}
	if _, err := NewPasskeyService(base()); err != nil {
		t.Fatalf("full deps refused: %v", err)
	}
	for name, mutate := range map[string]func(*PasskeyDeps){
		"manager":  func(d *PasskeyDeps) { d.Manager = nil },
		"login":    func(d *PasskeyDeps) { d.Login = nil },
		"sessions": func(d *PasskeyDeps) { d.Sessions = nil },
		"issuer":   func(d *PasskeyDeps) { d.Issuer = nil },
		"limiter":  func(d *PasskeyDeps) { d.Limiter = nil },
		"reauth":   func(d *PasskeyDeps) { d.Reauth = nil },
	} {
		deps := base()
		mutate(&deps)
		if _, err := NewPasskeyService(deps); err == nil {
			t.Fatalf("assembled without %s", name)
		}
	}
}

// TestPasskeyManagementEndpoints:管理四端点的形状钉——会话门 401、
// setup 免体逐字 options、enable 信封、remove/列表投影。
func TestPasskeyManagementEndpoints(t *testing.T) {
	m := &fakePasskeyManager{
		options:     json.RawMessage(`{"publicKey":{"challenge":"abc"}}`),
		finishID:    "cred-id-1",
		finishEpoch: 3,
		list: []PasskeyDevice{{
			ID: "cred-id-1", Label: "yubikey", AAGUID: "00000000-0000-0000-0000-000000000000",
			Transports: []string{"internal"}, CreatedAt: "2026-10-07T09:00:00.000+00:00",
		}},
	}
	svc := newPasskeyServiceForTest(t, m, &fakePasskeyLogin{}, &countingLimiter{}, nil)
	h := svc.Handler()

	// 会话门:无 cookie 一律 401。
	for _, path := range []string{"/api/v1/account/passkey/setup", "/api/v1/account/passkey/enable",
		"/api/v1/account/passkey/remove", "/api/v1/account/passkeys"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
		if path == "/api/v1/account/passkeys" {
			req = httptest.NewRequest(http.MethodGet, path, nil)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unguarded %s = %d, want 401", path, rec.Code)
		}
	}

	// setup:options 逐字透传(库 wire 形状不被二次包装)。
	rec := pkPost(t, h, "/api/v1/account/passkey/setup", "", true)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"publicKey":{"challenge":"abc"}}` {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body.String())
	}

	// enable:信封 {label, credential};credential 必须是 JSON 对象。
	rec = pkPost(t, h, "/api/v1/account/passkey/enable",
		`{"label":"yubikey","credential":{"id":"aGk","response":{}}}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable = %d %s", rec.Code, rec.Body.String())
	}
	var enabled struct {
		Enabled         bool   `json:"enabled"`
		CredentialID    string `json:"credentialId"`
		CredentialEpoch int64  `json:"credentialEpoch"`
	}
	if err := jsonx.DecodeStrict(rec.Body.Bytes(), &enabled); err != nil || !enabled.Enabled || enabled.CredentialID != "cred-id-1" {
		t.Fatalf("enable response = %s (%v)", rec.Body.String(), err)
	}
	rec = pkPost(t, h, "/api/v1/account/passkey/enable", `{"label":"x","credential":"nonsense"}`, true)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("non-object credential = %d, want 422", rec.Code)
	}
	rec = pkPost(t, h, "/api/v1/account/passkey/enable", `{"label":"x"}`, true)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing credential = %d, want 422", rec.Code)
	}

	// remove:信封 {id}。
	rec = pkPost(t, h, "/api/v1/account/passkey/remove", `{"id":"cred-id-1"}`, true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed":true`) {
		t.Fatalf("remove = %d %s", rec.Code, rec.Body.String())
	}

	// 列表:投影逐字段;lastUsedAt 空串 = 从未用。
	req := httptest.NewRequest(http.MethodGet, "/api/v1/account/passkeys", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "raw"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Passkeys []PasskeyDevice `json:"passkeys"`
	}
	if err := jsonx.DecodeStrict(rec.Body.Bytes(), &listed); err != nil || len(listed.Passkeys) != 1 ||
		listed.Passkeys[0].Label != "yubikey" || listed.Passkeys[0].LastUsedAt != "" {
		t.Fatalf("list response = %s (%v)", rec.Body.String(), err)
	}
}

// TestPasskeyLoginVerifyIssuesSessionCookiePair:断言成功 → 双 cookie
// (session Path=/api + csrf)+ loginResponse 形状,与密码登录逐字同源。
func TestPasskeyLoginVerifyIssuesSessionCookiePair(t *testing.T) {
	svc := newPasskeyServiceForTest(t, &fakePasskeyManager{}, &fakePasskeyLogin{
		creds: PasskeyCredentials{UID: "usr-1", Name: "admin", CredentialEpoch: 7},
	}, &countingLimiter{}, nil)
	rec := pkPost(t, svc.Handler(), "/api/v1/login/passkey/verify",
		`{"credential":{"id":"aGk","response":{}}}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify = %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	names := map[string]bool{}
	for _, c := range cookies {
		names[c.Name] = true
		if c.Name == SessionCookieName && c.Path != "/api" {
			t.Fatalf("session cookie path = %s, want /api", c.Path)
		}
	}
	if !names[SessionCookieName] || !names[CSRFCookieName] {
		t.Fatalf("cookies = %+v, want session+csrf pair", cookies)
	}
	var login struct {
		UID              string `json:"uid"`
		Name             string `json:"name"`
		SessionExpiresAt string `json:"sessionExpiresAt"`
	}
	if err := jsonx.DecodeStrict(rec.Body.Bytes(), &login); err != nil || login.UID != "usr-1" || login.Name != "admin" {
		t.Fatalf("verify response = %s (%v)", rec.Body.String(), err)
	}
}

// TestPasskeyLoginRefusalMatchesPasswordBytes:断言失败的公开应答与口令
// 错误逐字节相同(反枚举:签名错/句柄未知/仪式已消费不区分);已解析
// 主体的失败记账,未解析失败不记账。
func TestPasskeyLoginRefusalMatchesPasswordBytes(t *testing.T) {
	lim := &countingLimiter{}
	svc := newPasskeyServiceForTest(t, &fakePasskeyManager{}, &fakePasskeyLogin{
		invalid: true, resolved: true,
		creds: PasskeyCredentials{UID: "usr-1", Name: "admin"},
	}, lim, nil)
	body := `{"credential":{"id":"aGk","response":{}}}`
	rec := pkPost(t, svc.Handler(), "/api/v1/login/passkey/verify", body, false)
	// 口令错误的信封(auth.go 同一固定消息)取自既有钉测词汇。
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "login: invalid credentials") {
		t.Fatalf("refusal = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "admin") || strings.Contains(rec.Body.String(), "details") {
		t.Fatalf("refusal leaks account signal: %s", rec.Body.String())
	}
	// 已解析主体的失败记两把键:共享 (主体,IP) 键 + 纯 IP 键(断言面
	// 前置门,naslo-o2bh)。
	if lim.failures != 2 {
		t.Fatalf("failures recorded = %d, want 2 (shared subject key + IP-only key)", lim.failures)
	}

	// 未解析失败(句柄不可解):同一信封,不进任何账户账。
	lim2 := &countingLimiter{}
	svc2 := newPasskeyServiceForTest(t, &fakePasskeyManager{}, &fakePasskeyLogin{
		invalid: true, resolved: false,
	}, lim2, nil)
	rec2 := pkPost(t, svc2.Handler(), "/api/v1/login/passkey/verify", body, false)
	if rec2.Body.String() != rec.Body.String() || rec2.Code != rec.Code {
		t.Fatalf("unresolved refusal diverges:\n resolved: %d %s\n unresolved: %d %s",
			rec.Code, rec.Body.String(), rec2.Code, rec2.Body.String())
	}
	if lim2.failures != 0 {
		t.Fatalf("unresolved failure consumed accounting: %+v", lim2)
	}
}

// TestPasskeyLoginInfraFailureIsTypedPassThrough:基础设施失效(INIT 下
// 的 typed 错误)不折成凭据错,不记失败账(三态诚实)。
func TestPasskeyLoginInfraFailureIsTypedPassThrough(t *testing.T) {
	lim := &countingLimiter{}
	svc := newPasskeyServiceForTest(t, &fakePasskeyManager{}, &fakePasskeyLogin{
		infraFailure: errs.E(errs.CodeInternal, "auth: read webauthn ceremony: db gone"),
	}, lim, nil)
	rec := pkPost(t, svc.Handler(), "/api/v1/login/passkey/verify",
		`{"credential":{"id":"aGk","response":{}}}`, false)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("infra failure = %d %s, want 500 typed passthrough", rec.Code, rec.Body.String())
	}
	if lim.failures != 0 || lim.successes != 0 {
		t.Fatalf("infra failure consumed accounting: %+v", lim)
	}
}

// TestPasskeyLoginAlertReusesHm42Seam:成功且限流键窗内有失败 → 恰好一
// 条 LoginAlertFact(字段逐项,与密码登录同一事实形状);告警缝错误不
// 影响登录;无计数器的 Limiter 静默关闭告警。
func TestPasskeyLoginAlertReusesHm42Seam(t *testing.T) {
	sink := &fakeAlertSink{}
	lim := &countingLimiter{windowFails: 4}
	svc := newPasskeyServiceForTest(t, &fakePasskeyManager{}, &fakePasskeyLogin{
		creds: PasskeyCredentials{UID: "usr-1", Name: "admin", CredentialEpoch: 7},
	}, lim, sink)
	rec := pkPost(t, svc.Handler(), "/api/v1/login/passkey/verify",
		`{"credential":{"id":"aGk","response":{}}}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify = %d %s", rec.Code, rec.Body.String())
	}
	if len(sink.facts) != 1 {
		t.Fatalf("alerts fired = %d, want 1", len(sink.facts))
	}
	f := sink.facts[0]
	if f.LoginName != "admin" || f.PrincipalUID != "usr-1" || f.PeerIP != "203.0.113.9" || f.FailureCount != 4 {
		t.Fatalf("fact = %+v", f)
	}
	// 告警缝错误:登录照常成功。
	sink2 := &fakeAlertSink{err: errors.New("notify down")}
	svc2 := newPasskeyServiceForTest(t, &fakePasskeyManager{}, &fakePasskeyLogin{
		creds: PasskeyCredentials{UID: "usr-1", Name: "admin", CredentialEpoch: 7},
	}, &countingLimiter{windowFails: 2}, sink2)
	rec2 := pkPost(t, svc2.Handler(), "/api/v1/login/passkey/verify",
		`{"credential":{"id":"aGk","response":{}}}`, false)
	if rec2.Code != http.StatusOK {
		t.Fatalf("sink error broke the login: %d", rec2.Code)
	}
	// 计数器缺席(fakeLoginLimiter 不实现 LoginFailureCounter):静默。
	sink3 := &fakeAlertSink{}
	svc3 := newPasskeyServiceForTest(t, &fakePasskeyManager{}, &fakePasskeyLogin{
		creds: PasskeyCredentials{UID: "usr-1", Name: "admin", CredentialEpoch: 7},
	}, fakeLoginLimiter{}, sink3)
	if rec3 := pkPost(t, svc3.Handler(), "/api/v1/login/passkey/verify",
		`{"credential":{"id":"aGk","response":{}}}`, false); rec3.Code != http.StatusOK {
		t.Fatalf("verify without counter = %d", rec3.Code)
	}
	if len(sink3.facts) != 0 {
		t.Fatalf("alerts fired without a counter: %+v", sink3.facts)
	}
}

// TestPasskeyLoginOptionsOpen:options 腿免会话(登录的起点),逐字透传。
func TestPasskeyLoginOptionsOpen(t *testing.T) {
	svc := newPasskeyServiceForTest(t, &fakePasskeyManager{}, &fakePasskeyLogin{
		options: json.RawMessage(`{"publicKey":{"challenge":"zzz"}}`),
	}, &countingLimiter{}, nil)
	rec := pkPost(t, svc.Handler(), "/api/v1/login/passkey/options", "", false)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"publicKey":{"challenge":"zzz"}}` {
		t.Fatalf("login options = %d %s", rec.Code, rec.Body.String())
	}
	// verify 信封缺失 credential:422,不进域验证。
	rec = pkPost(t, svc.Handler(), "/api/v1/login/passkey/verify", `{}`, false)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing credential = %d, want 422", rec.Code)
	}
}

// TestPasskeyVerifyBackoffGatePreemptsCeremony(naslo-o2bh):注入命中退避的
// limiter → verify 前置答 503 SERVER_BUSY,信封与口令面退避拒绝同形
// (code/消息/retryAfterSeconds);不进域验证(ceremony 不被消耗)、不记
// 失败账(退避已由既有失败设定,被封住的尝试到不了认证)。
func TestPasskeyVerifyBackoffGatePreemptsCeremony(t *testing.T) {
	login := &fakePasskeyLogin{
		creds: PasskeyCredentials{UID: "usr-1", Name: "admin", CredentialEpoch: 7},
	}
	lim := &countingLimiter{retryAfter: 30 * time.Second}
	svc := newPasskeyServiceForTest(t, &fakePasskeyManager{}, login, lim, nil)
	rec := pkPost(t, svc.Handler(), "/api/v1/login/passkey/verify",
		`{"credential":{"id":"aGk","response":{}}}`, false)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("blocked verify = %d %s, want 503", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != errs.CodeServerBusy {
		t.Fatalf("blocked code = %q, want SERVER_BUSY", env.Code)
	}
	// 拒绝词与口令面同形(auth.go 限流门的固定消息,逐字)。
	if env.Message != "login: too many failed attempts; retry later" {
		t.Fatalf("blocked message = %q, want the password-face gate wording", env.Message)
	}
	if secs, ok := env.Details["retryAfterSeconds"]; !ok || secs != "30" {
		t.Fatalf("blocked details = %v, want retryAfterSeconds=30", env.Details)
	}
	if login.finishCalls != 0 {
		t.Fatalf("gate consumed the ceremony: finishCalls = %d, want 0", login.finishCalls)
	}
	if lim.failures != 0 || lim.successes != 0 {
		t.Fatalf("gate consumed accounting: failures=%d successes=%d", lim.failures, lim.successes)
	}
}

// TestPasskeyOptionsBackoffGatePreemptsChallengeMint(naslo-9tjp3):options
// 面的纯 IP 前置门——退避期内答 503(与 verify 面同形),BeginPasskeyLogin
// 的写事务(仪式 INSERT+修剪)不被匿名洪泛触发,不记失败账。
func TestPasskeyOptionsBackoffGatePreemptsChallengeMint(t *testing.T) {
	login := &fakePasskeyLogin{
		options: json.RawMessage(`{"publicKey":{"challenge":"zzz"}}`),
	}
	lim := &countingLimiter{retryAfter: 30 * time.Second}
	svc := newPasskeyServiceForTest(t, &fakePasskeyManager{}, login, lim, nil)
	rec := pkPost(t, svc.Handler(), "/api/v1/login/passkey/options", "", false)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("blocked options = %d %s, want 503", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != errs.CodeServerBusy || env.Message != "login: too many failed attempts; retry later" {
		t.Fatalf("blocked envelope = %s, want the shared gate wording", rec.Body.String())
	}
	if login.beginCalls != 0 {
		t.Fatalf("gate minted a challenge: beginCalls = %d, want 0", login.beginCalls)
	}
	if lim.failures != 0 || lim.successes != 0 {
		t.Fatalf("gate consumed accounting: failures=%d successes=%d", lim.failures, lim.successes)
	}
}

// TestPasskeyVerifyIPKeyBackoffAfterResolvedFailures(naslo-o2bh):真实域
// limiter 之下,已解析主体的断言失败既记 (主体,IP) 也记纯 IP 键(断言面
// 验证前唯一可前置读的键);纯 IP 键超阈后,同 IP 的后续 attempt 前置
// 503、不消耗 ceremony;退避到期后放行(delay not lock)。
func TestPasskeyVerifyIPKeyBackoffAfterResolvedFailures(t *testing.T) {
	gateNow := loginTestNow
	login := &fakePasskeyLogin{
		invalid: true, resolved: true,
		creds: PasskeyCredentials{UID: "usr-1", Name: "admin"},
	}
	svc, err := NewPasskeyService(PasskeyDeps{
		Manager: &fakePasskeyManager{}, Login: login,
		Sessions: fakeTOTPSessions{}, Issuer: fakeSessions{},
		Limiter: testLimiterAdapter{l: auth.NewLoginLimiter()},
		Reauth:  reauthTestProtector{},
		Now:     func() time.Time { return gateNow },
	})
	if err != nil {
		t.Fatalf("NewPasskeyService: %v", err)
	}
	h := svc.Handler()
	body := `{"credential":{"id":"aGk","response":{}}}`

	// 纯 IP 键随每次已解析主体的失败累积;封锁时机随纯 IP 键自己的阈值
	// (LoginIPFailuresPerMinute,naslo-uig20)走,不随每名 5 次的直连
	// 阈值走(断言面验证前唯一可前置读的键是纯 IP 键)。
	for i := 0; i < auth.LoginIPFailuresPerMinute; i++ {
		rec := pkPost(t, h, "/api/v1/login/passkey/verify", body, false)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d: status = %d, want 401", i, rec.Code)
		}
	}
	if login.finishCalls != auth.LoginIPFailuresPerMinute {
		t.Fatalf("finishCalls after threshold = %d, want %d", login.finishCalls, auth.LoginIPFailuresPerMinute)
	}
	// 纯 IP 键退避已起:下一次 attempt 前置 503,不再进域验证。
	rec := pkPost(t, h, "/api/v1/login/passkey/verify", body, false)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("blocked verify = %d %s, want 503", rec.Code, rec.Body.String())
	}
	if env := decodeEnvelope(t, rec); env.Code != errs.CodeServerBusy {
		t.Fatalf("blocked code = %q, want SERVER_BUSY", env.Code)
	}
	if login.finishCalls != auth.LoginIPFailuresPerMinute {
		t.Fatalf("gate consumed the ceremony: finishCalls = %d, want unchanged", login.finishCalls)
	}
	// 退避到期(一级 1s)后放行:delay not lock。
	gateNow = loginTestNow.Add(2 * time.Second)
	rec = pkPost(t, h, "/api/v1/login/passkey/verify", body, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("after backoff = %d %s, want 401 (delay not lock)", rec.Code, rec.Body.String())
	}
}

// TestPasskeyVerifyProjectsPrincipalRole(naslo-8rqx):断言成功(口令的
// 等价物)后,登录响应携带主体产品角色(词汇与密码登录面同源
// productRoleWord);角色读失败 typed 透传、不签会话、不动限流账(auth.go
// 裁决 (4.6) 同款);未注入角色源 = 字段省略。
func TestPasskeyVerifyProjectsPrincipalRole(t *testing.T) {
	newSvc := func(role func(context.Context, string) (bool, error)) *PasskeyService {
		t.Helper()
		svc, err := NewPasskeyService(PasskeyDeps{
			Manager:   &fakePasskeyManager{},
			Login:     &fakePasskeyLogin{creds: PasskeyCredentials{UID: "usr-1", Name: "admin", CredentialEpoch: 7}},
			Sessions:  fakeTOTPSessions{},
			Issuer:    fakeSessions{},
			Limiter:   &countingLimiter{},
			Reauth:    reauthTestProtector{},
			AdminRole: role,
			Now:       func() time.Time { return loginTestNow },
		})
		if err != nil {
			t.Fatalf("NewPasskeyService: %v", err)
		}
		return svc
	}
	body := `{"credential":{"id":"aGk","response":{}}}`

	t.Run("ordinary user and nas admin wear the two-value vocabulary", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			admin bool
			want  string
		}{
			{"ordinary user", false, LoginRoleUser},
			{"nas admin", true, LoginRoleAdmin},
		} {
			svc := newSvc(func(context.Context, string) (bool, error) { return tc.admin, nil })
			rec := pkPost(t, svc.Handler(), "/api/v1/login/passkey/verify", body, false)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: verify = %d %s", tc.name, rec.Code, rec.Body.String())
			}
			var resp loginResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("%s: decode %q: %v", tc.name, rec.Body.String(), err)
			}
			if resp.Role != tc.want {
				t.Fatalf("%s: role = %q, want %q (body %s)", tc.name, resp.Role, tc.want, rec.Body.String())
			}
		}
	})

	t.Run("role read failure fails closed without a session", func(t *testing.T) {
		roleErr := errs.E(errs.CodeInternal, "identity: read principal role: db gone")
		svc := newSvc(func(context.Context, string) (bool, error) { return false, roleErr })
		rec := pkPost(t, svc.Handler(), "/api/v1/login/passkey/verify", body, false)
		if rec.Code != errs.CodeInternal.HTTPStatus() {
			t.Fatalf("status = %d, want %d (body %s)", rec.Code, errs.CodeInternal.HTTPStatus(), rec.Body.String())
		}
		if env := decodeEnvelope(t, rec); env.Code != errs.CodeInternal || env.Message != roleErr.Message {
			t.Fatalf("envelope = %+v, want verbatim typed passthrough of %v", env, roleErr)
		}
		if n := len(rec.Result().Cookies()); n != 0 {
			t.Fatalf("failed role read set %d cookies, want none", n)
		}
	})

	t.Run("no role source omits the field", func(t *testing.T) {
		svc := newSvc(nil)
		rec := pkPost(t, svc.Handler(), "/api/v1/login/passkey/verify", body, false)
		if rec.Code != http.StatusOK {
			t.Fatalf("verify = %d %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "role") {
			t.Fatalf("response without a role source must omit the field: %s", rec.Body.String())
		}
	})
}
