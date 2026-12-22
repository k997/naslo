package api

// auth_test.go — 密码登录端点的传输边验收(naslo-aja):
//   - 反枚举:未知用户与错密码的 401 信封逐字节相同、不回显 loginName、
//     失败腿零 Set-Cookie(§2/§4);
//   - 限流:阈值内失败逐个 401、超限 503 且不跑口令工作、被封住的尝试
//     不计失败、成功清账(真实域 limiter 经交接形状适配器驱动);
//   - schema 边:字段字节预算/控制字符/严格解码/body 预算,全部先于
//     限流门与认证(不消耗次数、不哈希);
//   - 成功腿:双 cookie 属性逐项、响应体形状、token/凭据不进响应体;
//   - CSRF 装配语义:login 自身无会话 → 门放行;登录后的 unsafe 调用
//     必须带 naslo_csrf 回显,否则门 403(f10 语义)。
//
// 测试合法跨包(archtest 白盒豁免):直接 import 域 auth 包造真实
// limiter 并钉字节上限对齐;生产代码仍零域依赖,cmd 适配器形状以
// testLimiterAdapter 为交接样板(naslo-aja → 1hp)。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/identity/auth"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// loginNow 是全部登录测试的注入时钟(限流退避按它推演,零睡眠)。
var loginNow = time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)

const (
	testLoginName = "admin"
	testPassword  = "correct horse battery staple"
	testLoginUID  = "usr-admin-1"
	// loginToken 是 fake issuer 签出的 raw session token(只应出现在
	// Set-Cookie,永不在响应体)。
	loginToken = "0aaa0123456789abcdef0123456789abcdef0123456789abcdef0123456789ab"
)

// --- fakes -----------------------------------------------------------------

// fakePasswordAuth 模拟域等成本认证:未知名与错密码同一个 false。计数
// 暴露给限流测试(门必须在不跑口令工作的前提下拒绝)。
type fakePasswordAuth struct {
	mu        sync.Mutex
	passwords map[string]string
	calls     int
}

func (f *fakePasswordAuth) AuthenticatePassword(loginName, password string) (LoginCredentials, bool) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if pw, ok := f.passwords[loginName]; ok && pw == password {
		return LoginCredentials{UID: testLoginUID, Name: "admin", CredentialEpoch: 3}, true
	}
	return LoginCredentials{}, false
}

func (f *fakePasswordAuth) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeLoginIssuer struct{ token string }

func (f fakeLoginIssuer) IssueSession(uid string, epoch int64, now time.Time) (string, error) {
	return f.token, nil
}

// failingLoginIssuer 模拟签发腿的基础设施失败(typed 透传)。
type failingLoginIssuer struct{ err error }

func (f failingLoginIssuer) IssueSession(uid string, epoch int64, now time.Time) (string, error) {
	return "", f.err
}

// spyLimiter 记录每一次限流交互:schema 边不得触碰它、被封住的尝试不得
// 记失败、成功腿必须清账。wait 模拟既有退避(默认 0=放行)。
type spyLimiter struct {
	mu        sync.Mutex
	wait      time.Duration
	gates     int
	failures  int
	successes int
}

func (l *spyLimiter) LoginRetryAfter(loginName, peerIP string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gates++
	return l.wait
}

func (l *spyLimiter) LoginRecordFailure(loginName, peerIP string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.failures++
}

func (l *spyLimiter) LoginRecordSuccess(loginName, peerIP string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.successes++
}

func (l *spyLimiter) counts() (gates, failures, successes int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.gates, l.failures, l.successes
}

// testLimiterAdapter 是 cmd/nasd 装配适配器的交接样板(naslo-aja → 1hp):
// key 构造(loginName+"\0"+peerIP)是域安全细节,适配器用 auth.LoginKey
// 闭合,api 面只见 (loginName, peerIP)。真实域 limiter 从这里驱动。
type testLimiterAdapter struct{ l *auth.LoginLimiter }

func (a testLimiterAdapter) LoginRetryAfter(loginName, peerIP string, now time.Time) time.Duration {
	return a.l.RetryAfter(auth.LoginKey(loginName, peerIP), now)
}

func (a testLimiterAdapter) LoginRecordFailure(loginName, peerIP string, now time.Time) {
	a.l.RecordFailure(auth.LoginKey(loginName, peerIP), now)
}

func (a testLimiterAdapter) LoginRecordSuccess(loginName, peerIP string) {
	a.l.RecordSuccess(auth.LoginKey(loginName, peerIP))
}

// LoginClearIPKeys 镜像生产 LoginLimiterAdapter 的清账闭合(naslo-uig20):
// 同一 limiter 实例上端到端钉「管理员清账后立即恢复」。
func (a testLimiterAdapter) LoginClearIPKeys() int {
	return a.l.ClearIPKeys()
}

func newTestLoginService(t *testing.T, cred PasswordAuthenticator, iss LoginSessionIssuer, lim LoginRateLimiter) *LoginService {
	t.Helper()
	svc, err := NewLoginService(LoginDeps{
		Credentials: cred,
		Sessions:    iss,
		Limiter:     lim,
		Now:         func() time.Time { return loginNow },
	})
	if err != nil {
		t.Fatalf("NewLoginService: %v", err)
	}
	return svc
}

func postLogin(t *testing.T, h http.Handler, loginName, password string) *httptest.ResponseRecorder {
	t.Helper()
	return doH(t, h, http.MethodPost, LoginPath,
		fmt.Sprintf(`{"loginName":%q,"password":%q}`, loginName, password), nil, nil)
}

func loginCookiesOf(t *testing.T, rec *httptest.ResponseRecorder) (session, csrf *http.Cookie) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case SessionCookieName:
			session = c
		case CSRFCookieName:
			csrf = c
		}
	}
	return session, csrf
}

// --- constructor / constants -----------------------------------------------

func TestNewLoginServiceRequiresDeps(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	iss := fakeLoginIssuer{token: loginToken}
	lim := &spyLimiter{}
	cases := []struct {
		name string
		deps LoginDeps
	}{
		{"no credentials", LoginDeps{Sessions: iss, Limiter: lim}},
		{"no issuer", LoginDeps{Credentials: cred, Limiter: lim}},
		{"no limiter", LoginDeps{Credentials: cred, Sessions: iss}},
	}
	for _, c := range cases {
		if _, err := NewLoginService(c.deps); err == nil {
			t.Fatalf("%s: assembly must be refused", c.name)
		} else if !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("%s: err = %v, want typed INTERNAL", c.name, err)
		}
	}
}

// TestLoginFieldCapPinsDomain 钉住字节上限与域新口令策略上限逐字一致:
// 登录输入上限=可能存在的凭据上限,一个不可能存在的凭据在 schema 边
// 拒绝,永不进 KDF。
func TestLoginFieldCapPinsDomain(t *testing.T) {
	if MaxLoginFieldBytes != auth.MaxPasswordBytes {
		t.Fatalf("MaxLoginFieldBytes = %d, want auth.MaxPasswordBytes = %d",
			MaxLoginFieldBytes, auth.MaxPasswordBytes)
	}
}

// --- success leg ------------------------------------------------------------

func TestLoginSuccessShapeAndCookies(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	svc := newTestLoginService(t, cred, fakeLoginIssuer{token: loginToken}, &spyLimiter{})
	rec := postLogin(t, svc.Handler(), testLoginName, testPassword)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	var resp loginResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	if resp.UID != testLoginUID || resp.Name != "admin" {
		t.Fatalf("response = %+v", resp)
	}
	// sessionExpiresAt = now + cookieMaxAge(bootstrap 先例;服务端门仍是
	// 权威)。
	exp, err := jsonx.ParseTime(resp.SessionExpiresAt)
	if err != nil {
		t.Fatalf("sessionExpiresAt %q unparsable: %v", resp.SessionExpiresAt, err)
	}
	if want := loginNow.UTC().Add(cookieMaxAge); !exp.Equal(want) {
		t.Fatalf("sessionExpiresAt = %v, want %v", exp, want)
	}

	// 双 cookie:会话(HttpOnly/Secure/Strict/Path=/api/MaxAge)与
	// csrf(可读/Secure/Strict/Path=/)逐项对照。
	session, csrf := loginCookiesOf(t, rec)
	if session == nil || csrf == nil {
		t.Fatalf("cookies = %+v, want session + csrf", rec.Result().Cookies())
	}
	if session.Value != loginToken || !session.HttpOnly || !session.Secure ||
		session.SameSite != http.SameSiteStrictMode || session.Path != "/api" {
		t.Fatalf("session cookie = %+v", session)
	}
	if session.MaxAge != int(cookieMaxAge.Seconds()) {
		t.Fatalf("session cookie MaxAge = %d, want %d", session.MaxAge, int(cookieMaxAge.Seconds()))
	}
	if !csrfHex.MatchString(csrf.Value) {
		t.Fatalf("csrf value = %q, want 64 lowercase hex", csrf.Value)
	}
	if csrf.HttpOnly || !csrf.Secure || csrf.SameSite != http.SameSiteStrictMode || csrf.Path != "/" {
		t.Fatalf("csrf cookie = %+v", csrf)
	}
	if csrf.MaxAge != int(cookieMaxAge.Seconds()) {
		t.Fatalf("csrf MaxAge = %d, want %d (same as session)", csrf.MaxAge, int(cookieMaxAge.Seconds()))
	}

	// 凭据卫生:raw session token 与密码只走 Set-Cookie/请求,永不进响应体。
	body := rec.Body.String()
	if strings.Contains(body, loginToken) {
		t.Fatal("session token leaked into the response body")
	}
	if strings.Contains(body, testPassword) {
		t.Fatal("password leaked into the response body")
	}
}

// --- role projection (naslo-8rqx) -------------------------------------------

// loginRoleSource 钉住装配注入形状(setup 面 AdminRole 同款):逐次读,
// 不缓存,fail-closed 的三态由调用方裁决。
func loginRoleSource(admin bool, err error) func(context.Context, string) (bool, error) {
	return func(context.Context, string) (bool, error) { return admin, err }
}

// TestLoginResponseProjectsPrincipalRole:成功腿响应体携带主体产品角色,
// 词汇逐字镜像域 identity.RoleAdmin/RoleUser(两值);普通用户 USER、
// 管理员 ADMIN。
func TestLoginResponseProjectsPrincipalRole(t *testing.T) {
	for _, tc := range []struct {
		name  string
		admin bool
		want  string
	}{
		{"ordinary user", false, LoginRoleUser},
		{"nas admin", true, LoginRoleAdmin},
	} {
		svc, err := NewLoginService(LoginDeps{
			Credentials: &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}},
			Sessions:    fakeLoginIssuer{token: loginToken},
			Limiter:     &spyLimiter{},
			AdminRole:   loginRoleSource(tc.admin, nil),
			Now:         func() time.Time { return loginNow },
		})
		if err != nil {
			t.Fatalf("%s: NewLoginService: %v", tc.name, err)
		}
		rec := postLogin(t, svc.Handler(), testLoginName, testPassword)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		var resp loginResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("%s: decode %q: %v", tc.name, rec.Body.String(), err)
		}
		if resp.Role != tc.want {
			t.Fatalf("%s: role = %q, want %q (body %s)", tc.name, resp.Role, tc.want, rec.Body.String())
		}
		// 词汇纪律:登录面只讲两值产品角色词,不发明第三个词。
		if resp.Role != LoginRoleAdmin && resp.Role != LoginRoleUser {
			t.Fatalf("%s: role %q outside the product-role vocabulary", tc.name, resp.Role)
		}
	}
}

// TestLoginRoleOmittedWithoutSource:nil 角色源 = 不投影(字段从响应体
// 省略,不是空串假词)——harness/未注入装配的诚实缺席形状。
func TestLoginRoleOmittedWithoutSource(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	svc := newTestLoginService(t, cred, fakeLoginIssuer{token: loginToken}, &spyLimiter{})
	rec := postLogin(t, svc.Handler(), testLoginName, testPassword)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "role") {
		t.Fatalf("response without a role source must omit the field: %s", rec.Body.String())
	}
}

// TestLoginRoleReadFailureFailsClosed:权威读失败 → typed 逐字透传(500),
// 不签会话(零 Set-Cookie)、限流账两边都不动(与签发腿同一裁决:不是
// 认证失败,登录也没完成)。
func TestLoginRoleReadFailureFailsClosed(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	lim := &spyLimiter{}
	roleErr := errs.E(errs.CodeInternal, "identity: read principal role: db gone")
	svc, err := NewLoginService(LoginDeps{
		Credentials: cred,
		Sessions:    fakeLoginIssuer{token: loginToken},
		Limiter:     lim,
		AdminRole:   loginRoleSource(false, roleErr),
		Now:         func() time.Time { return loginNow },
	})
	if err != nil {
		t.Fatalf("NewLoginService: %v", err)
	}
	rec := postLogin(t, svc.Handler(), testLoginName, testPassword)
	if rec.Code != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, errs.CodeInternal.HTTPStatus(), rec.Body.String())
	}
	if env := decodeEnvelope(t, rec); env.Code != errs.CodeInternal || env.Message != roleErr.Message {
		t.Fatalf("envelope = %+v, want verbatim typed passthrough of %v", env, roleErr)
	}
	// naslo-uefd 双键纪律:每请求过两道门(纯 IP + (name,IP));500 路径
	// 仍零记账。
	gates, failures, successes := lim.counts()
	if gates != 2 || failures != 0 || successes != 0 {
		t.Fatalf("limiter = (gates %d, failures %d, successes %d), want (2, 0, 0)",
			gates, failures, successes)
	}
	if n := len(rec.Result().Cookies()); n != 0 {
		t.Fatalf("failed role read set %d cookies, want none", n)
	}
}

// --- anti-enumeration -------------------------------------------------------

// TestLoginFailureAntiEnumeration 钉住单一公开答案:未知登录名与错密码
// 的 401 信封逐字节相同(状态+body),不回显 loginName,失败腿零
// Set-Cookie,每次失败恰好记一次限流账。
func TestLoginFailureAntiEnumeration(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	lim := &spyLimiter{}
	svc := newTestLoginService(t, cred, fakeLoginIssuer{token: loginToken}, lim)
	h := svc.Handler()

	attempts := []struct {
		name         string
		loginName    string
		password     string
		sensitiveStr string // 绝不许出现在响应体里的字符串
	}{
		{"unknown user", "ghost-user", "whatever", "ghost-user"},
		{"wrong password", testLoginName, "definitely-wrong", "definitely-wrong"},
		{"unknown user, wrong password", "ghost-user", "definitely-wrong", "ghost-user"},
	}
	var first string
	for _, a := range attempts {
		rec := postLogin(t, h, a.loginName, a.password)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status = %d, want 401 (body %s)", a.name, rec.Code, rec.Body.String())
		}
		if env := decodeEnvelope(t, rec); env.Code != errs.CodeUnauthorized {
			t.Fatalf("%s: code = %q, want UNAUTHORIZED", a.name, env.Code)
		}
		if strings.Contains(rec.Body.String(), a.sensitiveStr) {
			t.Fatalf("%s: response echoes attacker-controlled input: %s", a.name, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), testLoginName) {
			t.Fatalf("%s: response reveals the known login name: %s", a.name, rec.Body.String())
		}
		if n := len(rec.Result().Cookies()); n != 0 {
			t.Fatalf("%s: failure set %d cookies, want none", a.name, n)
		}
		if first == "" {
			first = rec.Body.String()
		} else if rec.Body.String() != first {
			t.Fatalf("%s: answer shape differs across failure kinds:\n%s\nvs\n%s",
				a.name, rec.Body.String(), first)
		}
	}
	if calls := cred.callCount(); calls != len(attempts) {
		t.Fatalf("authenticator calls = %d, want %d", calls, len(attempts))
	}
	// naslo-uefd 双键纪律:每请求过两道门(纯 IP + (name,IP))、每次
	// 失败记两键,3 次尝试 = (6, 6, 0)。
	gates, failures, successes := lim.counts()
	if gates != 2*len(attempts) || failures != 2*len(attempts) || successes != 0 {
		t.Fatalf("limiter interactions = (gates %d, failures %d, successes %d), want (%d, %d, 0)",
			gates, failures, successes, 2*len(attempts), 2*len(attempts))
	}
}

// --- rate limiting ----------------------------------------------------------

// TestLoginLimiterGateBlocksWithoutPasswordWork 用真实域 limiter 钉三件事:
// 阈值内失败逐个 401;超限 503 且认证器零调用(退避不得白得哈希)、被封
// 住的尝试不计失败(否则 +2s 仍在退避);退避到期后放行(delay not lock)。
func TestLoginLimiterGateBlocksWithoutPasswordWork(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	lim := testLimiterAdapter{l: auth.NewLoginLimiter()}
	gateNow := loginNow
	svc, err := NewLoginService(LoginDeps{
		Credentials: cred, Sessions: fakeLoginIssuer{token: loginToken},
		Limiter: lim, Now: func() time.Time { return gateNow },
	})
	if err != nil {
		t.Fatalf("NewLoginService: %v", err)
	}
	h := svc.Handler()

	// 阈值内:每个失败都是 401,认证器逐次真实运行。
	for i := 0; i < auth.LoginFailuresPerMinute; i++ {
		rec := postLogin(t, h, testLoginName, "wrong-"+fmt.Sprint(i))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d: status = %d, want 401", i, rec.Code)
		}
	}
	if calls := cred.callCount(); calls != auth.LoginFailuresPerMinute {
		t.Fatalf("calls after threshold = %d, want %d", calls, auth.LoginFailuresPerMinute)
	}

	// 超限:503 SERVER_BUSY + retryAfterSeconds,认证器不再被调用。
	rec := postLogin(t, h, testLoginName, "wrong-blocked")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("blocked: status = %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != errs.CodeServerBusy {
		t.Fatalf("blocked: code = %q, want SERVER_BUSY", env.Code)
	}
	if secs, ok := env.Details["retryAfterSeconds"]; !ok || secs == "" {
		t.Fatalf("blocked: details = %v, want retryAfterSeconds", env.Details)
	} else if n := atoi(secs); n < 1 {
		t.Fatalf("blocked: retryAfterSeconds = %q, want >= 1", secs)
	}
	if calls := cred.callCount(); calls != auth.LoginFailuresPerMinute {
		t.Fatalf("gate ran password work: calls = %d, want %d", calls, auth.LoginFailuresPerMinute)
	}

	// 退避到期后放行(一级退避 1s):若被封住的尝试计过失败,退避会在
	// +2s 仍未到期,这里就会 503 而不是 401。
	gateNow = loginNow.Add(2 * time.Second)
	rec = postLogin(t, h, testLoginName, "wrong-after-backoff")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("after backoff: status = %d, want 401 (body %s)", rec.Code, rec.Body.String())
	}
	if calls := cred.callCount(); calls != auth.LoginFailuresPerMinute+1 {
		t.Fatalf("calls after backoff = %d, want %d", calls, auth.LoginFailuresPerMinute+1)
	}
}

// TestLoginSuccessClearsLimiter 钉成功清账:失败未达阈值 → 成功 → 再失败
// 从零计数。若成功不清账,累计 6 次失败会触发退避(第 6 次失败 503);
// 清了账则后续失败仍是 401。
func TestLoginSuccessClearsLimiter(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	lim := testLimiterAdapter{l: auth.NewLoginLimiter()}
	svc := newTestLoginService(t, cred, fakeLoginIssuer{token: loginToken}, lim)
	h := svc.Handler()

	for i := 0; i < 3; i++ {
		if rec := postLogin(t, h, testLoginName, "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("pre-success failure %d: status = %d", i, rec.Code)
		}
	}
	rec := postLogin(t, h, testLoginName, testPassword)
	if rec.Code != http.StatusOK {
		t.Fatalf("success: status = %d (body %s)", rec.Code, rec.Body.String())
	}
	// 成功清 (name,IP) 键(单主体账被洗掉);纯 IP 键是 IP 级攻击态,
	// 不被单主体成功洗掉、自然过期(naslo-uefd,镜像 passkey 面
	// naslo-o2bh 的同款裁决)——pre-success 3 次 + post-success 2 次 + 跨
	// 用户名喷洒补足:纯 IP 键按它自己的独立阈值(naslo-uig20)累计,
	// 跨过后同对端的一切新尝试(含正确口令)被前置门拦为 503。喷洒腿用
	// 互异用户名隔离纯 IP 键:testLoginName 自己的 (name,peer) 键只有
	// 2 次失败(清账后从零计),不得先于纯 IP 键拦人。
	if wait := lim.LoginRetryAfter(testLoginName, "192.0.2.1", loginNow); wait != 0 {
		t.Fatalf("backoff after success = %v, want 0", wait)
	}
	for i := 0; i < 2; i++ {
		rec := postLogin(t, h, testLoginName, "wrong")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("post-success failure %d: status = %d, want 401 (stale name-key count leaked: %s)",
				i, rec.Code, rec.Body.String())
		}
	}
	// 纯 IP 键当前 5 次(3 pre + 2 post);再喷 25 个互异用户名 → 30 达阈。
	for i := 0; i < auth.LoginIPFailuresPerMinute-5; i++ {
		rec := postLogin(t, h, fmt.Sprintf("post-success-spray-%d", i), "wrong")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("post-success spray failure %d: status = %d, want 401", i, rec.Code)
		}
	}
	rec = postLogin(t, h, "another-user", "wrong")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("pure-IP gate after cumulative failures = %d, want 503 (IP-level state survives single-principal success: %s)",
			rec.Code, rec.Body.String())
	}
}

// --- schema edge ------------------------------------------------------------

// TestLoginSchemaEdgeRefusesWithoutSideEffects 钉 schema 边在限流门与
// 认证之前:所有 422/413 都不触碰 limiter(零交互)、不进认证器
// (不哈希),拒绝理由按字段定位但对所有账号同形。
func TestLoginSchemaEdgeRefusesWithoutSideEffects(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	lim := &spyLimiter{}
	svc := newTestLoginService(t, cred, fakeLoginIssuer{token: loginToken}, lim)
	h := svc.Handler()

	long := strings.Repeat("a", MaxLoginFieldBytes+1)
	cases := []struct {
		name   string
		body   string
		status int
		code   errs.Code
	}{
		{"loginName over budget", `{"loginName":"` + long + `","password":"x"}`,
			http.StatusUnprocessableEntity, errs.CodeSchemaInvalid},
		{"password over budget", `{"loginName":"admin","password":"` + long + `"}`,
			http.StatusUnprocessableEntity, errs.CodeSchemaInvalid},
		{"control char in loginName", `{"loginName":"ad\x01min","password":"x"}`,
			http.StatusUnprocessableEntity, errs.CodeSchemaInvalid},
		{"control char in password", `{"loginName":"admin","password":"pw\x7f"}`,
			http.StatusUnprocessableEntity, errs.CodeSchemaInvalid},
		{"empty loginName", `{"loginName":"","password":"x"}`,
			http.StatusUnprocessableEntity, errs.CodeSchemaInvalid},
		{"empty password", `{"loginName":"admin","password":""}`,
			http.StatusUnprocessableEntity, errs.CodeSchemaInvalid},
		{"unknown field", `{"loginName":"admin","password":"x","extra":1}`,
			http.StatusUnprocessableEntity, errs.CodeSchemaInvalid},
		{"body over budget", `{"loginName":"` + strings.Repeat("a", MaxLoginBodyBytes+1) + `","password":"x"}`,
			http.StatusRequestEntityTooLarge, errs.CodePayloadTooLarge},
	}
	for _, c := range cases {
		rec := doH(t, h, http.MethodPost, LoginPath, c.body, nil, nil)
		if rec.Code != c.status {
			t.Fatalf("%s: status = %d, want %d (body %s)", c.name, rec.Code, c.status, rec.Body.String())
		}
		if env := decodeEnvelope(t, rec); env.Code != c.code {
			t.Fatalf("%s: code = %q, want %q", c.name, env.Code, c.code)
		}
	}
	if calls := cred.callCount(); calls != 0 {
		t.Fatalf("schema refusals ran password work: calls = %d, want 0", calls)
	}
	gates, failures, successes := lim.counts()
	if gates != 0 || failures != 0 || successes != 0 {
		t.Fatalf("schema refusals touched the limiter: (gates %d, failures %d, successes %d), want all zero",
			gates, failures, successes)
	}
}

// --- session issue failure --------------------------------------------------

// TestLoginSessionIssueFailureTypedAndUnaccounted 钉签发腿裁决:typed
// 错误逐字透传(500),限流账两边都不动——不是认证失败(不计失败),
// 登录也未完成(不清账)。
func TestLoginSessionIssueFailureTypedAndUnaccounted(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	lim := &spyLimiter{}
	issErr := errs.E(errs.CodeInternal, "auth: insert session: disk full")
	svc := newTestLoginService(t, cred, failingLoginIssuer{err: issErr}, lim)
	rec := postLogin(t, svc.Handler(), testLoginName, testPassword)

	if rec.Code != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, errs.CodeInternal.HTTPStatus(), rec.Body.String())
	}
	if env := decodeEnvelope(t, rec); env.Code != errs.CodeInternal || env.Message != issErr.Message {
		t.Fatalf("envelope = %+v, want verbatim typed passthrough of %v", env, issErr)
	}
	gates, failures, successes := lim.counts()
	if gates != 2 || failures != 0 || successes != 0 {
		t.Fatalf("limiter = (gates %d, failures %d, successes %d), want (2, 0, 0)",
			gates, failures, successes)
	}
	if n := len(rec.Result().Cookies()); n != 0 {
		t.Fatalf("failed issue set %d cookies, want none", n)
	}
}

// --- CSRF assembly semantics ------------------------------------------------

// TestLoginCSRFAssemblySemantics 钉 f10 的登录端语义:login 自身无会话
// cookie → CSRF 门天然放行(会话建立必须可行);登录后携带会话的
// unsafe 调用必须回显 naslo_csrf——只带会话 403(门拒绝),带会话+回显
// 放行。这是装配层 CSRFMiddleware 统一包裹下的端到端行为。
func TestLoginCSRFAssemblySemantics(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	svc := newTestLoginService(t, cred, fakeLoginIssuer{token: loginToken}, &spyLimiter{})

	// stub 已认证面:有非空会话 cookie 即 200(门语义测试不需要真 guard,
	// mobile_test.go 同姿势)。
	mux := http.NewServeMux()
	mux.Handle(http.MethodPost+" "+LoginPath, svc.Handler())
	mux.HandleFunc("POST /api/v1/echo", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(SessionCookieName); err != nil || c.Value == "" {
			writeError(w, "api", errs.E(errs.CodeUnauthorized, "stub: session required"))
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
	})
	h := CSRFMiddleware(mux)

	// (1) login 无会话:门放行,端点签发双 cookie。
	rec := postLogin(t, h, testLoginName, testPassword)
	if rec.Code != http.StatusOK {
		t.Fatalf("login through the gate: status = %d (body %s)", rec.Code, rec.Body.String())
	}
	session, csrf := loginCookiesOf(t, rec)
	if session == nil || csrf == nil {
		t.Fatalf("login cookies = %+v, want both", rec.Result().Cookies())
	}

	// (2) 登录后的 unsafe 调用只带会话:门 403(回显半环必须闭合)。
	rec = doH(t, h, http.MethodPost, "/api/v1/echo", `{"x":1}`,
		[]*http.Cookie{session}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("session-only unsafe call: status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if env := decodeEnvelope(t, rec); env.Code != errs.CodePermissionDenied ||
		env.Message != "api: CSRF validation failed" {
		t.Fatalf("session-only unsafe call: envelope = %+v, want the verbatim CSRF refusal", env)
	}

	// (3) 会话 + 回显一致:门放行,端点 200。
	rec = doH(t, h, http.MethodPost, "/api/v1/echo", `{"x":1}`,
		[]*http.Cookie{session, csrf}, map[string]string{CSRFHeaderName: csrf.Value})
	if rec.Code != http.StatusOK {
		t.Fatalf("echoed unsafe call: status = %d (body %s)", rec.Code, rec.Body.String())
	}
}

// --- routing ----------------------------------------------------------------

func TestLoginWrongMethod(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	svc := newTestLoginService(t, cred, fakeLoginIssuer{token: loginToken}, &spyLimiter{})
	rec := doH(t, svc.Handler(), http.MethodGet, LoginPath, "", nil, nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET login: status = %d, want 405", rec.Code)
	}
}

// atoi 是测试内的小工具(避免为断言细节引入 strconv 别名冲突)。
func atoi(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return -1
		}
		n = n*10 + int(s[i]-'0')
	}
	return n
}

// TestLoginPasswordSprayHitsPureIPGate 钉住密码面的纯 IP 前置门
// (naslo-uefd,镜像 passkey 面 naslo-o2bh 的同款门):喷洒形态——每个
// 用户名只失败一次——(name,peer) 键永不达阈值,唯一能拦住的是纯 IP
// 键;没有该门时喷洒完全不受退避约束且无告警信号。
func TestLoginPasswordSprayHitsPureIPGate(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	lim := testLimiterAdapter{l: auth.NewLoginLimiter()}
	svc, err := NewLoginService(LoginDeps{
		Credentials: cred, Sessions: fakeLoginIssuer{token: loginToken},
		Limiter: lim, Now: func() time.Time { return loginNow },
	})
	if err != nil {
		t.Fatalf("NewLoginService: %v", err)
	}
	h := svc.Handler()

	// 喷洒:纯 IP 键阈值个不同用户名各失败一次(同一对端)。阈值是纯 IP
	// 键自己的独立阈值(naslo-uig20:反代共享键不得以每名 5 次的直连
	// 阈值全体锁死,喷洒保护在更高体积上成立)。
	for i := 0; i < auth.LoginIPFailuresPerMinute; i++ {
		rec := postLogin(t, h, fmt.Sprintf("spray-%d", i), "one-shared-wrong-password")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("spray failure %d: status = %d, want 401", i, rec.Code)
		}
	}
	// 第 threshold+1 个用户名:纯 IP 键达阈,前置门 503,口令工作不跑。
	rec := postLogin(t, h, "spray-next", "one-shared-wrong-password")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("spray not throttled by the pure-IP gate: status = %d (body %s)", rec.Code, rec.Body.String())
	}
	if calls := cred.callCount(); calls != auth.LoginIPFailuresPerMinute {
		t.Fatalf("gate ran password work after spray: calls = %d, want %d", calls, auth.LoginIPFailuresPerMinute)
	}
}
