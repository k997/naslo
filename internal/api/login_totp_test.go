package api

// login_totp_test.go — naslo-hm4.2 的 api 面钉测:登录链第二因子强制
// 与异常登录告警缝(消费者接口 + 顺序裁决)。域事实用 fake 消费者
// 进入;这些 fake 同时钉住 cmd 适配器的闭合形状(LoginFactorJudge/
// LoginAlertSink/LoginFailureCounter 都是装配在域之上实现的窄面,
// counting limiter fake 演示「Limiter 同时实现 LoginFailureCounter」
// 的可选能力断言)。
//
// 反枚举钉测是本文件的核心:码错误与口令错误的公开应答必须逐字节
// 同形(同一信封代码、同一消息、无 details),Required 是唯一区分
// 且只对已证明口令的调用方可见——其区分信号是固定 message 加稳定
// details.reason 词(naslo-omjb),不携带任何主体信号。

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/jsonx"
)

var loginTestNow = time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)

// fakeFactorJudge 是 LoginFactorJudge 的最小 fake。
type fakeFactorJudge struct {
	answer func(uid, code string) LoginFactor
}

func (f fakeFactorJudge) JudgeLoginFactor(uid, code string, _ time.Time) LoginFactor {
	return f.answer(uid, code)
}

// fakeAlertSink 记录发射的告警事实;可控错误。
type fakeAlertSink struct {
	facts []LoginAlertFact
	err   error
}

func (f *fakeAlertSink) LoginAlert(fact LoginAlertFact) error {
	if f.err != nil {
		return f.err
	}
	f.facts = append(f.facts, fact)
	return nil
}

// fakeFailureCounter 是 LoginFailureCounter 的最小 fake(预设窗口失败数)。
type fakeFailureCounter struct{ n int }

func (f fakeFailureCounter) LoginFailuresInWindow(string, string, time.Time) int { return f.n }

// countingLimiter 同时实现 LoginRateLimiter 与 LoginFailureCounter
// (cmd 适配器的闭合形状:Limiter 适配器携带只读计数视图)。
type countingLimiter struct {
	failures      int
	successes     int
	windowFails   int
	retryAfter    time.Duration
	failureLogged bool
	keysMu        sync.Mutex
	keys          []string
}

func (l *countingLimiter) LoginRetryAfter(string, string, time.Time) time.Duration {
	return l.retryAfter
}
func (l *countingLimiter) LoginRecordFailure(loginName string, _ string, _ time.Time) {
	l.failures++
	l.keysMu.Lock()
	l.keys = append(l.keys, loginName)
	l.keysMu.Unlock()
}

// sawKey 报告失败记账是否覆盖到该键(naslo-4j85a 纯 IP 键断言)。
func (l *countingLimiter) sawKey(name string) bool {
	l.keysMu.Lock()
	defer l.keysMu.Unlock()
	for _, k := range l.keys {
		if k == name {
			return true
		}
	}
	return false
}
func (l *countingLimiter) LoginRecordSuccess(string, string) { l.successes++ }
func (l *countingLimiter) LoginFailuresInWindow(string, string, time.Time) int {
	return l.windowFails
}

// fakeCreds 是双主体凭据 fake:admin/pw → usr-1;nofactor/pw → usr-2。
type fakeCreds struct{}

func (fakeCreds) AuthenticatePassword(loginName, password string) (LoginCredentials, bool) {
	if password != "pw" {
		return LoginCredentials{}, false
	}
	switch loginName {
	case "admin":
		return LoginCredentials{UID: "usr-1", Name: "admin", CredentialEpoch: 7}, true
	case "nofactor":
		return LoginCredentials{UID: "usr-2", Name: "nofactor", CredentialEpoch: 3}, true
	}
	return LoginCredentials{}, false
}

type fakeSessions struct{}

func (fakeSessions) IssueSession(string, int64, time.Time) (string, error) {
	return "raw-session-token", nil
}

// newLoginServiceForTOTP 组装登录面。
func newLoginServiceForTOTP(t *testing.T, judge LoginFactorJudge, alerts LoginAlertSink, limiter LoginRateLimiter) *LoginService {
	t.Helper()
	svc, err := NewLoginService(LoginDeps{
		Credentials: fakeCreds{},
		Sessions:    fakeSessions{},
		Limiter:     limiter,
		Factors:     judge,
		Alerts:      alerts,
		Now:         func() time.Time { return loginTestNow },
	})
	if err != nil {
		t.Fatalf("NewLoginService: %v", err)
	}
	return svc
}

func totpPostLogin(t *testing.T, svc *LoginService, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/login", strings.NewReader(body))
	req.RemoteAddr = "203.0.113.9:4432"
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	return rec
}

// judgeForUsr1:仅 usr-1(有因子)给出判定;usr-2/未知 = None。
func judgeForUsr1(code string) func(uid, got string) LoginFactor {
	return func(uid, got string) LoginFactor {
		if uid != "usr-1" {
			return FactorNone
		}
		switch got {
		case "":
			return FactorRequired
		case code:
			return FactorOK
		default:
			return FactorInvalid
		}
	}
}

// TestLoginFactorRequiredRefusal:口令正确、因子在册、码缺席 → 固定
// 信封 401 "second factor required" + 稳定 reason details(naslo-omjb:
// details.reason="second_factor_required" 是前端分支的机器可读契约,
// 自由文本 message 只是展示面;reason 词固定、不含主体信号,不构成
// 账号枚举通道——本分支只对已证明口令的调用方可见),不回显登录名;
// 不进限流失败账(没有码被消费)。
func TestLoginFactorRequiredRefusal(t *testing.T) {
	lim := &countingLimiter{}
	svc := newLoginServiceForTOTP(t, fakeFactorJudge{answer: judgeForUsr1("123456")}, nil, lim)
	rec := totpPostLogin(t, svc, `{"loginName":"admin","password":"pw"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	var got struct {
		Error struct {
			Code    string            `json:"code"`
			Message string            `json:"message"`
			Details map[string]string `json:"details"`
		} `json:"error"`
	}
	if err := jsonx.DecodeStrict(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Error.Code != "UNAUTHORIZED" || got.Error.Message != "login: second factor required" {
		t.Fatalf("envelope = %s/%q", got.Error.Code, got.Error.Message)
	}
	if got.Error.Details["reason"] != "second_factor_required" {
		t.Fatalf("details = %v, want reason=second_factor_required (naslo-omjb contract)", got.Error.Details)
	}
	if strings.Contains(rec.Body.String(), "admin") {
		t.Fatalf("response leaks account signal: %s", rec.Body.String())
	}
	if lim.failures != 0 || lim.successes != 0 {
		t.Fatalf("required refusal consumed limiter accounting: failures=%d successes=%d",
			lim.failures, lim.successes)
	}
}

// TestLoginFactorInvalidMatchesPasswordFailureBytes:码错误的公开应答
// 与口令错误逐字节相同(反枚举:因子失败不区分任何事),且进失败账。
func TestLoginFactorInvalidMatchesPasswordFailureBytes(t *testing.T) {
	lim := &countingLimiter{}
	svc := newLoginServiceForTOTP(t, fakeFactorJudge{answer: judgeForUsr1("123456")}, nil, lim)

	wrongPassword := totpPostLogin(t, svc, `{"loginName":"admin","password":"nope"}`)
	wrongCode := totpPostLogin(t, svc, `{"loginName":"admin","password":"pw","totp":"654321"}`)
	if wrongPassword.Code != wrongCode.Code || wrongPassword.Body.String() != wrongCode.Body.String() {
		t.Fatalf("factor failure diverges from password failure:\n pw: %d %s\n totp: %d %s",
			wrongPassword.Code, wrongPassword.Body.String(), wrongCode.Code, wrongCode.Body.String())
	}
	if wrongCode.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", wrongCode.Code)
	}
	// naslo-uefd 双键纪律:每次失败记两键((name,IP) + 纯 IP),两次失败
	// 尝试 = 4 次记账。
	if lim.failures != 4 {
		t.Fatalf("failures recorded = %d, want 4 (password + code, both keys)", lim.failures)
	}
}

// TestLoginFactorOKIssuesSession:验证通过正常签发(session+CSRF 双
// cookie 契约不变);无因子主体的多余码被静默忽略(FactorNone 放行)。
func TestLoginFactorOKIssuesSession(t *testing.T) {
	svc := newLoginServiceForTOTP(t, fakeFactorJudge{answer: judgeForUsr1("123456")}, nil, &countingLimiter{})

	rec := totpPostLogin(t, svc, `{"loginName":"admin","password":"pw","totp":"123456"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if cookies := rec.Result().Cookies(); len(cookies) < 2 {
		t.Fatalf("want session + csrf cookies, got %d", len(cookies))
	}

	// usr-2 无因子:携带多余码照常登录(码是噪音,不是信号)。
	rec = totpPostLogin(t, svc, `{"loginName":"nofactor","password":"pw","totp":"999999"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("extra code on factor-less principal: status = %d, body %s",
			rec.Code, rec.Body.String())
	}
}

// TestLoginFactorNilJudgeKeepsPasswordOnly:Factors 未装配 = 既有
// 口令-only 语义(向后兼容钉)。
func TestLoginFactorNilJudgeKeepsPasswordOnly(t *testing.T) {
	svc := newLoginServiceForTOTP(t, nil, nil, &countingLimiter{})
	rec := totpPostLogin(t, svc, `{"loginName":"admin","password":"pw"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (password-only surface unchanged)", rec.Code)
	}
}

// TestLoginTOTPFieldSchemaEdge:totp 字段出现即必须 6 位数字;形状
// 拒绝不进限流账、不进认证。
func TestLoginTOTPFieldSchemaEdge(t *testing.T) {
	lim := &countingLimiter{}
	svc := newLoginServiceForTOTP(t, nil, nil, lim)
	for _, bad := range []string{`{"loginName":"a","password":"b","totp":"12345"}`,
		`{"loginName":"a","password":"b","totp":"1234567"}`,
		`{"loginName":"a","password":"b","totp":"12a456"}`} {
		rec := totpPostLogin(t, svc, bad)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("body %s: status = %d, want 422", bad, rec.Code)
		}
	}
	if lim.failures != 0 || lim.successes != 0 {
		t.Fatalf("schema refusals consumed limiter accounting: %+v", lim)
	}
}

// TestLoginAlertFiresOnSuccessAfterFailures:成功且限流键窗内有失败 →
// 恰好一条事实,字段逐项;失败路径与无失败成功不发。
func TestLoginAlertFiresOnSuccessAfterFailures(t *testing.T) {
	sink := &fakeAlertSink{}
	lim := &countingLimiter{windowFails: 3}
	svc := newLoginServiceForTOTP(t, nil, sink, lim)

	rec := totpPostLogin(t, svc, `{"loginName":"admin","password":"pw"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if len(sink.facts) != 1 {
		t.Fatalf("alerts fired = %d, want 1", len(sink.facts))
	}
	f := sink.facts[0]
	if f.LoginName != "admin" || f.PrincipalUID != "usr-1" || f.PrincipalName != "admin" ||
		f.PeerIP != "203.0.113.9" || f.FailureCount != 3 || !f.At.Equal(loginTestNow) {
		t.Fatalf("fact fields = %+v", f)
	}

	// 失败路径不发(即便计数器有数)。
	sink.facts = nil
	rec = totpPostLogin(t, svc, `{"loginName":"admin","password":"bad"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("failure status = %d", rec.Code)
	}
	if len(sink.facts) != 0 {
		t.Fatalf("failure path fired an alert: %+v", sink.facts)
	}

	// 窗内无失败的成功不发。
	lim.windowFails = 0
	rec = totpPostLogin(t, svc, `{"loginName":"admin","password":"pw"}`)
	if rec.Code != http.StatusOK || len(sink.facts) != 0 {
		t.Fatalf("clean success fired alerts: %d, status %d", len(sink.facts), rec.Code)
	}
}

// TestLoginAlertErrorNeverFailsLogin:告警缝错误只观察,登录照常成功。
func TestLoginAlertErrorNeverFailsLogin(t *testing.T) {
	sink := &fakeAlertSink{err: errors.New("notify down")}
	svc := newLoginServiceForTOTP(t, nil, sink, &countingLimiter{windowFails: 2})
	rec := totpPostLogin(t, svc, `{"loginName":"admin","password":"pw"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("sink error broke the login: status %d", rec.Code)
	}
}

// TestAlertDisabledWithoutCounter:计数器缺席时告警面静默关闭(宁缺
// 不噪;Limiter 可选能力断言未命中)。
func TestAlertDisabledWithoutCounter(t *testing.T) {
	sink := &fakeAlertSink{}
	svc := newLoginServiceForTOTP(t, nil, sink, fakeLoginLimiter{})
	rec := totpPostLogin(t, svc, `{"loginName":"admin","password":"pw"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if len(sink.facts) != 0 {
		t.Fatalf("alerts fired without a failure counter: %+v", sink.facts)
	}
}

// TestNewTOTPServiceRequiresJudge:装配纪律(能 enroll 必有判定面、
// 凭据变更必有步升票面、状态读不可缺席)的构造期钉。
func TestNewTOTPServiceRequiresJudge(t *testing.T) {
	if _, err := NewTOTPService(TOTPDeps{Manager: fakeTOTPManager{}, Sessions: fakeTOTPSessions{}, Reauth: reauthTestProtector{}}); err == nil {
		t.Fatal("TOTPService assembled without a login factor judge")
	}
	if _, err := NewTOTPService(TOTPDeps{Judge: fakeFactorJudge{}, Sessions: fakeTOTPSessions{}, Reauth: reauthTestProtector{}}); err == nil {
		t.Fatal("TOTPService assembled without a credential manager")
	}
	if _, err := NewTOTPService(TOTPDeps{Manager: fakeTOTPManager{}, Judge: fakeFactorJudge{}, Reauth: reauthTestProtector{}}); err == nil {
		t.Fatal("TOTPService assembled without a session resolver")
	}
	if _, err := NewTOTPService(TOTPDeps{Manager: fakeTOTPManager{}, Judge: fakeFactorJudge{}, Sessions: fakeTOTPSessions{}}); err == nil {
		t.Fatal("TOTPService assembled without a reauthentication guard")
	}
	if _, err := NewTOTPService(TOTPDeps{Manager: fakeTOTPManager{}, Judge: fakeFactorJudge{}, Sessions: fakeTOTPSessions{}, Reauth: reauthTestProtector{}}); err == nil {
		t.Fatal("TOTPService assembled without a status reader")
	}
}

// fakeTOTPStatus 是状态读的固定投影(默认 false;按 uid 显式置位)。
type fakeTOTPStatus struct{ active map[string]bool }

func (f fakeTOTPStatus) TOTPActive(uid string) bool { return f.active[uid] }

// TestTOTPEndpoints:三端点的形状钉(setup 免体、enable/disable 带
// 码字段;码的 schema 边 422)。enable/disable 的 reauth 步升门在
// account_credential_reauth_test.go 用真实取票管线钉;本测试用透传
// protector 保持形状钉聚焦。
func TestTOTPEndpoints(t *testing.T) {
	svc, err := NewTOTPService(TOTPDeps{
		Manager:  fakeTOTPManager{},
		Judge:    fakeFactorJudge{},
		Sessions: fakeTOTPSessions{},
		Reauth:   reauthTestProtector{},
		Status:   fakeTOTPStatus{active: map[string]bool{"usr-1": false}},
		Now:      func() time.Time { return loginTestNow },
	})
	if err != nil {
		t.Fatalf("NewTOTPService: %v", err)
	}
	h := svc.Handler()

	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "raw"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	rec := post("/api/v1/account/totp/setup", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("setup status = %d, body %s", rec.Code, rec.Body.String())
	}
	var setup struct {
		Secret     string `json:"secret"`
		OtpauthURI string `json:"otpauthUri"`
	}
	if err := jsonx.DecodeStrict(rec.Body.Bytes(), &setup); err != nil || setup.Secret == "" || setup.OtpauthURI == "" {
		t.Fatalf("setup response = %s (%v)", rec.Body.String(), err)
	}

	rec = post("/api/v1/account/totp/enable", `{"code":"123456"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable status = %d, body %s", rec.Code, rec.Body.String())
	}
	rec = post("/api/v1/account/totp/enable", `{"code":"12a456"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("malformed code status = %d, want 422", rec.Code)
	}
	rec = post("/api/v1/account/totp/disable", `{"code":"123456"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable status = %d, body %s", rec.Code, rec.Body.String())
	}
	// 无会话 cookie:401 会话门。
	req := httptest.NewRequest(http.MethodPost, "/api/v1/account/totp/setup", strings.NewReader(""))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unguarded setup status = %d, want 401", rec.Code)
	}
}

// TestTOTPStatusRoute:状态读的形状钉(GET、会话门、按 store 事实投影
// active;naslo-k1f1 安全自助视图的数据源)。
func TestTOTPStatusRoute(t *testing.T) {
	svc, err := NewTOTPService(TOTPDeps{
		Manager:  fakeTOTPManager{},
		Judge:    fakeFactorJudge{},
		Sessions: fakeTOTPSessions{},
		Reauth:   reauthTestProtector{},
		Status:   fakeTOTPStatus{active: map[string]bool{"usr-1": true}},
		Now:      func() time.Time { return loginTestNow },
	})
	if err != nil {
		t.Fatalf("NewTOTPService: %v", err)
	}
	h := svc.Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/account/totp/status", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "raw"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Active bool `json:"active"`
	}
	if err := jsonx.DecodeStrict(rec.Body.Bytes(), &out); err != nil || !out.Active {
		t.Fatalf("status body = %s (%v), want {\"active\":true}", rec.Body.String(), err)
	}

	// 会话门:无 cookie 401。
	req = httptest.NewRequest(http.MethodGet, "/api/v1/account/totp/status", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unguarded status = %d, want 401", rec.Code)
	}
}

// fakeTOTPManager/fakeTOTPSessions/fakeLoginLimiter 是上述钉测的
// 最小 fake 基建。
type fakeTOTPManager struct{}

func (fakeTOTPManager) BeginTOTPEnrollment(string, time.Time) (string, string, error) {
	return "SECRETBASE32", "otpauth://totp/Naslo:admin", nil
}
func (fakeTOTPManager) ConfirmTOTPEnrollment(string, string, time.Time) (int64, error) {
	return 2, nil
}
func (fakeTOTPManager) DisableTOTP(string, string, time.Time) (int64, error) {
	return 2, nil
}

type fakeTOTPSessions struct{}

func (fakeTOTPSessions) ResolveSession(string, time.Time) (SessionPrincipal, error) {
	return SessionPrincipal{UID: "usr-1", Name: "admin"}, nil
}

// fakeLoginLimiter 是既有登录面测试同形状的限流 fake(不实现
// LoginFailureCounter——能力断言缺席的负例)。
type fakeLoginLimiter struct{}

func (fakeLoginLimiter) LoginRetryAfter(string, string, time.Time) time.Duration { return 0 }
func (fakeLoginLimiter) LoginRecordFailure(string, string, time.Time)            {}
func (fakeLoginLimiter) LoginRecordSuccess(string, string)                       {}
