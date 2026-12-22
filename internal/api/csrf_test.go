package api

// csrf_test.go — CSRF double-submit 门的传输边验收(naslo-f10,纪律依据
// docs/lessons/identity-security.md §4):
//   - 常量与 web/src/api/client.ts 的 CSRF_COOKIE_NAME/CSRF_HEADER_NAME
//     逐字对齐(两侧各钉字面值,任何一侧漂移即红);
//   - bootstrap 成功腿同时签发 naslo_csrf(64 hex、Secure、非 HttpOnly、
//     SameSite=Strict、MaxAge 与会话 cookie 相同);
//   - 负例三态(缺头/仅 cookie/两值不一致)给同一个 typed 拒绝;
//   - 豁免面:无会话 cookie 的 unsafe 请求放行(端点自己答 401)、
//     GET/HEAD 永远放行。

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// csrfHex 是 token 形状:64 个小写 hex(32 字节 crypto/rand)。
var csrfHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// doH 是 do() 的带头变体:负例需要手工构造(或刻意缺失)X-CSRF-Token。
func doH(t *testing.T, h http.Handler, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// csrfCookieOf 取响应里的 naslo_csrf cookie。
func csrfCookieOf(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == CSRFCookieName {
			return c
		}
	}
	t.Fatalf("no %s cookie in response", CSRFCookieName)
	return nil
}

// TestCSRFConstantsPinWire 钉住与 web/src/api/client.ts 的逐字对齐
// (naslo-f10 验收标准 4):客户端半环(CSRF_COOKIE_NAME/CSRF_HEADER_NAME)
// 与服务端半环各有一份字面值断言,改名必先红。
func TestCSRFConstantsPinWire(t *testing.T) {
	if CSRFCookieName != "naslo_csrf" {
		t.Fatalf("CSRFCookieName = %q, want %q (web/src/api/client.ts CSRF_COOKIE_NAME)",
			CSRFCookieName, "naslo_csrf")
	}
	if CSRFHeaderName != "X-CSRF-Token" {
		t.Fatalf("CSRFHeaderName = %q, want %q (web/src/api/client.ts CSRF_HEADER_NAME)",
			CSRFHeaderName, "X-CSRF-Token")
	}
}

// TestBootstrapIssuesCSRFCookie 钉住签发半环:bootstrap 成功腿同时签发
// naslo_csrf,属性逐项对照——非 HttpOnly 是 JS 可读的硬要求(双提交回显),
// Secure/SameSite=Strict 与会话 cookie 同纪律(§4)。
func TestBootstrapIssuesCSRFCookie(t *testing.T) {
	svc, _ := newTestService(t)
	h := CSRFMiddleware(svc.Handler())
	rec := establish(t, h)
	c := csrfCookieOf(t, rec)
	if !csrfHex.MatchString(c.Value) {
		t.Fatalf("csrf cookie value = %q, want 64 lowercase hex", c.Value)
	}
	if c.HttpOnly {
		t.Fatalf("csrf cookie must NOT be HttpOnly (app-shell readable echo half): %+v", c)
	}
	if !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Fatalf("csrf cookie flags: %+v", c)
	}
	if c.MaxAge != int(cookieMaxAge.Seconds()) {
		t.Fatalf("csrf cookie MaxAge = %d, want %d (same as naslo_session)", c.MaxAge, int(cookieMaxAge.Seconds()))
	}
	// 签发是"同时",不是"替代":会话 cookie 必须仍在。
	var session *http.Cookie
	for _, sc := range rec.Result().Cookies() {
		if sc.Name == SessionCookieName {
			session = sc
		}
	}
	if session == nil {
		t.Fatalf("no %s cookie in bootstrap response", SessionCookieName)
	}
	// Token hygiene: the CSRF token reaches the client ONLY via Set-Cookie,
	// never in the response body (session token 同纪律,setup_test.go)。
	if strings.Contains(rec.Body.String(), c.Value) {
		t.Fatal("CSRF token leaked into the response body")
	}
}

// TestCSRFGateRefusesBrokenDoubleSubmit 钉负例三态同一个答案:
// (a) 缺头 (b) 头与 cookie 不一致 (c) 仅头无 cookie——全部携带会话
// cookie,失败必须且只能是 CSRF 门;三个回答逐字节相同(同一 code、同一句
// message、无 details,不区分失败种类、不回显任何一侧的值)。正例对照:
// 回显一致即放行,端点正常应答。
func TestCSRFGateRefusesBrokenDoubleSubmit(t *testing.T) {
	svc, _ := newTestService(t)
	h := CSRFMiddleware(svc.Handler())
	csrf := csrfCookieOf(t, establish(t, h))
	session := sessionCookie()

	postNAS := func(cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
		return doH(t, h, http.MethodPost, "/api/v1/setup/nas", `{"skip":true}`, cookies, headers)
	}

	negatives := []struct {
		name    string
		cookies []*http.Cookie
		headers map[string]string
	}{
		{"header missing", []*http.Cookie{session}, nil},
		{"header mismatches cookie", []*http.Cookie{session, csrf},
			map[string]string{CSRFHeaderName: strings.Repeat("ab", 32)}},
		{"header without cookie", []*http.Cookie{session},
			map[string]string{CSRFHeaderName: csrf.Value}},
	}
	var firstBody string
	for _, n := range negatives {
		rec := postNAS(n.cookies, n.headers)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want 403 (body %s)", n.name, rec.Code, rec.Body.String())
		}
		env := decodeEnvelope(t, rec)
		if env.Code != errs.CodePermissionDenied {
			t.Fatalf("%s: code = %q, want PERMISSION_DENIED", n.name, env.Code)
		}
		if env.Message != "api: CSRF validation failed" {
			t.Fatalf("%s: message = %q, want the verbatim single answer", n.name, env.Message)
		}
		if env.Details != nil {
			t.Fatalf("%s: details = %v, want none (no echo of either value)", n.name, env.Details)
		}
		if firstBody == "" {
			firstBody = rec.Body.String()
		} else if rec.Body.String() != firstBody {
			t.Fatalf("%s: answer shape differs across failure kinds: %s vs %s",
				n.name, rec.Body.String(), firstBody)
		}
	}

	// 正例对照:cookie 与头一致 → 门放行。
	rec := postNAS([]*http.Cookie{session, csrf}, map[string]string{CSRFHeaderName: csrf.Value})
	if rec.Code != http.StatusOK {
		t.Fatalf("positive control: status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
}

// TestCSRFGateExemptions 钉豁免面(§4:只对 authenticated && viaSession &&
// unsafe 生效):无会话 cookie 的 unsafe 请求门放行、端点自己答 401——
// "未过门"与"未认证"是两个不同的答案;bootstrap(会话建立前)天然豁免;
// GET/HEAD 永远放行,带会话也不要求回显。
func TestCSRFGateExemptions(t *testing.T) {
	svc, _ := newTestService(t)
	h := CSRFMiddleware(svc.Handler())

	// (1) bootstrap 自身在门内路径上豁免(无会话 cookie → 门放行):
	// 成功签发会话与 CSRF 双 cookie。
	rec := establish(t, h)
	_ = csrfCookieOf(t, rec) // 无 cookie 时自身 Fatalf。

	// (2) 无会话 cookie 的 unsafe:放行,UNAUTHORIZED 来自端点 guard。
	rec = doH(t, h, http.MethodPost, "/api/v1/setup/nas", `{"skip":true}`, nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated unsafe: status = %d, want 401 passthrough (body %s)",
			rec.Code, rec.Body.String())
	}
	if env := decodeEnvelope(t, rec); env.Code != errs.CodeUnauthorized {
		t.Fatalf("unauthenticated unsafe: code = %q, want UNAUTHORIZED", env.Code)
	}

	// (3) GET 带会话、不带任何回显:放行。
	rec = doH(t, h, http.MethodGet, "/api/v1/setup", "", []*http.Cookie{sessionCookie()}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET with session: status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	// (4) HEAD 同 GET(ServeMux 的 GET pattern 兼配 HEAD):放行。
	rec = doH(t, h, http.MethodHead, "/api/v1/setup", "", []*http.Cookie{sessionCookie()}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD with session: status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
}

// TestCSRFGateStaleSessionCookieDoesNotLockOutCredentialEndpoints 钉住
// naslo-cbfw4:浏览器残留一个已失效的 naslo_session(HttpOnly,换数据目录/
// 重装/会话撤销后都会出现;cookie 不区分端口)时,凭据建立前端点必须仍
// 可进入业务判定——否则用户既无法登录、也无法重新初始化,机器永久锁死
// 在 403。
//
// 反向边界同样钉住:非白名单端点带同一个失效会话 cookie 且不回显 csrf
// 时仍被门拒绝。豁免按端点、NOT 按「cookie 是否有效」推断——后者会把门
// 变成可绕过的。
func TestCSRFGateStaleSessionCookieDoesNotLockOutCredentialEndpoints(t *testing.T) {
	svc, _ := newTestService(t)
	mux := http.NewServeMux()
	// The setup service's own mux carries method-qualified patterns; the
	// outer test mux must not shadow them with a bare-path registration.
	mux.Handle("/api/v1/setup", svc.Handler())
	mux.Handle("/api/v1/setup/", svc.Handler())
	mux.Handle(LoginPath, newTestLoginService(t,
		&fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}},
		fakeLoginIssuer{token: loginToken}, &spyLimiter{}).Handler())
	mux.HandleFunc("POST /api/v1/echo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	// passkey options 的门裁决只看路径(签发点纪律),测试挂占位 handler
	// 即可证明白名单放行(naslo-4y7kv:仪式挑战半环与 verify 同为会话建立
	// 点,stale-cookie 形态不得在第一步被 CSRF 门锁死)。
	mux.HandleFunc("POST /api/v1/login/passkey/options", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	h := CSRFMiddleware(mux)

	stale := &http.Cookie{Name: SessionCookieName, Value: "stale-session-value"}

	// (1) bootstrap:带失效会话 cookie、无 csrf 回显 → 门放行,端点答
	// 自己的业务判定(形状错误的 token → 422 SCHEMA_INVALID,不是 403)。
	rec := doH(t, h, http.MethodPost, "/api/v1/setup/bootstrap",
		`{"token":"not-64-hex","password":"x"}`, []*http.Cookie{stale}, nil)
	if rec.Code == http.StatusForbidden {
		t.Fatalf("bootstrap with a stale session cookie: status = 403, want the endpoint's own verdict (body %s)",
			rec.Body.String())
	}
	if env := decodeEnvelope(t, rec); env.Code == errs.CodePermissionDenied &&
		env.Message == "api: CSRF validation failed" {
		t.Fatalf("bootstrap with a stale session cookie was refused by the CSRF gate, not the endpoint")
	}

	// (2) 密码登录:同一形状 → 门放行(端点答 401/200,不是 403 CSRF)。
	rec = doH(t, h, http.MethodPost, LoginPath,
		`{"loginName":"`+testLoginName+`","password":"wrong"}`, []*http.Cookie{stale}, nil)
	if rec.Code == http.StatusForbidden {
		t.Fatalf("login with a stale session cookie: status = 403, want the endpoint's own verdict (body %s)",
			rec.Body.String())
	}

	// (2b) passkey options(挑战半环):同形状 → 门放行(占位端点答 401,
	// 不是 403 CSRF)。
	rec = doH(t, h, http.MethodPost, "/api/v1/login/passkey/options",
		`{}`, []*http.Cookie{stale}, nil)
	if rec.Code == http.StatusForbidden {
		t.Fatalf("passkey options with a stale session cookie: status = 403, want the endpoint's own verdict (body %s)",
			rec.Body.String())
	}

	// (3) 非白名单端点:同一个失效 cookie、无回显 → 门仍拒绝(不削弱)。
	rec = doH(t, h, http.MethodPost, "/api/v1/echo", `{}`, []*http.Cookie{stale}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-exempt unsafe call with a stale session cookie: status = %d, want 403 (body %s)",
			rec.Code, rec.Body.String())
	}
	if env := decodeEnvelope(t, rec); env.Code != errs.CodePermissionDenied ||
		env.Message != "api: CSRF validation failed" {
		t.Fatalf("non-exempt unsafe call: envelope = %+v, want the verbatim CSRF refusal", env)
	}

	// (4) 白名单的实质边界:恰是三个凭据建立端点,已认证写面不得混入。
	for _, path := range []string{"/api/v1/setup/bootstrap", LoginPath, "/api/v1/login/passkey/verify"} {
		if !csrfSessionlessRoutes[path] {
			t.Fatalf("csrfSessionlessRoutes[%q] = false, want the credential-establishment exemption", path)
		}
	}
	if csrfSessionlessRoutes["/api/v1/account/password"] {
		t.Fatalf("csrfSessionlessRoutes must not exempt authenticated write faces")
	}
}
