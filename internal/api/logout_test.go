package api

// logout_test.go — POST /api/v1/logout 的路由契约钉测(naslo-0t4.5.1):
// 幂等撤销 + 双 cookie 过期 + typed 拒绝不误报成功。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
)

type logoutRevokerFake struct {
	calls   int
	lastRaw string
	revoked bool
	err     error
}

func (f *logoutRevokerFake) RevokeSession(rawToken string) (bool, error) {
	f.calls++
	f.lastRaw = rawToken
	return f.revoked, f.err
}

func newLogoutServer(t *testing.T, f *logoutRevokerFake) *httptest.Server {
	t.Helper()
	svc, err := NewLogoutService(LogoutDeps{Sessions: f})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func logoutPost(client *http.Client, url, cookie string) *http.Response {
	req, _ := http.NewRequest(http.MethodPost, url, nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	}
	resp, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	return resp
}

// 会话在场:撤销恰好一次(raw token 逐字透传),204,双 cookie 过期(删除语义)
// (Max-Age=0 删除属性;会话 cookie 属性与签发面同形——Path=/api、HttpOnly、
// Secure、Strict)。
func TestLogoutRevokesAndClearsCookies(t *testing.T) {
	f := &logoutRevokerFake{revoked: true}
	srv := newLogoutServer(t, f)

	resp := logoutPost(srv.Client(), srv.URL+LogoutPath, "raw-session-token")
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if f.calls != 1 || f.lastRaw != "raw-session-token" {
		t.Fatalf("revoker calls = %d last = %q, want exactly one with the raw token", f.calls, f.lastRaw)
	}
	var session, csrf *http.Cookie
	for _, c := range resp.Cookies() {
		switch c.Name {
		case SessionCookieName:
			session = c
		case CSRFCookieName:
			csrf = c
		}
	}
	if session == nil || csrf == nil {
		t.Fatalf("response cookies missing (session=%v csrf=%v), both must be expired", session, csrf)
	}
	// 客户端解析面:携带 Max-Age=0 属性的 cookie 被 net/http 解析为
	// MaxAge==-1(负值=按删除语义过期,naslo-9ytb)。
	if session.MaxAge != -1 || session.Path != "/api" || !session.HttpOnly || !session.Secure || session.SameSite != http.SameSiteStrictMode {
		t.Fatalf("expired session cookie shape = %+v", session)
	}
	if csrf.MaxAge != -1 || csrf.Path != "/" {
		t.Fatalf("expired csrf cookie shape = %+v", csrf)
	}
}

// 没有会话:登出幂等——不撤销、204、cookie 照清(客户端清理契约不依赖
// 服务端会话状态),不制造会话枚举差异。
func TestLogoutIdempotentWithoutSession(t *testing.T) {
	f := &logoutRevokerFake{}
	srv := newLogoutServer(t, f)

	resp := logoutPost(srv.Client(), srv.URL+LogoutPath, "")
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if f.calls != 0 {
		t.Fatalf("revoker called %d times without a session cookie", f.calls)
	}
	// naslo-efjly:无 cookie 分支零 Set-Cookie——无 cookie 呈现时删除是
	// no-op,唯一可见效果是跨站强制清除已登录受害者的 cookie(CSRF
	// logout 骚扰面);答 204 但不动浏览器 cookie jar。
	if got := len(resp.Cookies()); got != 0 {
		t.Fatalf("no-session leg answered %d Set-Cookie headers, want none (naslo-efjly): %v", got, resp.Cookies())
	}
}

// 已失效会话(revoked=false, nil):撤销面如实回答"没发生",登出仍 204
// ——本就不存在的会话不是错误。
func TestLogoutAlreadyRevokedIsStillNoContent(t *testing.T) {
	f := &logoutRevokerFake{revoked: false}
	srv := newLogoutServer(t, f)

	resp := logoutPost(srv.Client(), srv.URL+LogoutPath, "stale-token")
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (nothing to revoke is not an error)", resp.StatusCode)
	}
}

// 撤销失败:typed INTERNAL 信封,绝不答 204——会话可能仍有效,客户端
// 不该据此清掉唯一凭据;cookie 也不清(失败不是登出)。
func TestLogoutRevocationFailureRefuses(t *testing.T) {
	f := &logoutRevokerFake{err: errs.E(errs.CodeInternal, "auth: revoke session: disk on fire")}
	srv := newLogoutServer(t, f)

	resp := logoutPost(srv.Client(), srv.URL+LogoutPath, "raw-session-token")
	body := readAll(t, resp)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(body, "INTERNAL") {
		t.Fatalf("status = %d body = %s, want 500 INTERNAL envelope", resp.StatusCode, body)
	}
	for _, c := range resp.Cookies() {
		if c.Name == SessionCookieName && c.MaxAge == -1 {
			t.Fatalf("session cookie expired despite revocation failure")
		}
	}
}

// 方法面:GET 不是登出动词,405。
func TestLogoutRejectsGet(t *testing.T) {
	srv := newLogoutServer(t, &logoutRevokerFake{})
	resp, err := srv.Client().Get(srv.URL + LogoutPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", resp.StatusCode)
	}
}

// 构造期 fail-closed:缺会话面拒绝构造(启动期红)。
func TestLogoutRequiresRevoker(t *testing.T) {
	if _, err := NewLogoutService(LogoutDeps{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("deps without revoker = %v, want typed INTERNAL", err)
	}
}

// TestLogoutCookieCarriesMaxAgeZeroAttribute 钉住删除属性的线上形状
// (naslo-9ytb):Go 的 Cookie.MaxAge==0 语义是「未指定」——不发出 Max-Age
// 属性,旧 cookie 只是被同名空值覆盖而非按删除语义过期;硬删除必须
// MaxAge<0(线上 Max-Age=0)。
func TestLogoutCookieCarriesMaxAgeZeroAttribute(t *testing.T) {
	f := &logoutRevokerFake{revoked: true}
	srv := newLogoutServer(t, f)

	resp := logoutPost(srv.Client(), srv.URL+LogoutPath, "raw-session-token")
	defer func() { _ = resp.Body.Close() }()
	var session, csrf bool
	for _, h := range resp.Header.Values("Set-Cookie") {
		if !strings.Contains(h, "Max-Age=0") {
			t.Fatalf("Set-Cookie missing Max-Age=0 deletion attribute: %q", h)
		}
		if strings.HasPrefix(h, SessionCookieName+"=") {
			session = true
		}
		if strings.HasPrefix(h, CSRFCookieName+"=") {
			csrf = true
		}
	}
	if !session || !csrf {
		t.Fatalf("both cookies must be deleted with the attribute (session=%v csrf=%v)", session, csrf)
	}
}
