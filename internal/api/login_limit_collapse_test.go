package api

// login_limit_collapse_test.go — naslo-uig20 修前红钉测:反代部署下
// contentcore/serviceface.go「Core 生产监听恒 loopback,对外由宿主前置反代
// 承担」——全部浏览器客户端 RemoteAddr 恒 127.0.0.1,纯 IP 限流键
// (loginName="" 的键)坍缩为全体共享键。修复前阈值 5 次失败/min:任何人
// 5 次失败即把全部用户(含 admin)的登录+reauth 推入 503 退避,持续喷洒可
// 无限期维持。本钉测模拟反代形态(RemoteAddr 恒 127.0.0.1):用户 A 5 次
// 失败后,用户 B 携正确口令的登录必须仍可用。

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/identity/auth"
)

// postLoginFrom 以指定 RemoteAddr 发登录请求(反代形态模拟:全部客户端
// 对 Core 恒为 127.0.0.1)。
func postLoginFrom(t *testing.T, h http.Handler, remoteAddr, loginName, password string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, LoginPath,
		strings.NewReader(fmt.Sprintf(`{"loginName":%q,"password":%q}`, loginName, password)))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = remoteAddr
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestLoginReverseProxyCollapseDoesNotLockOutOtherUsers 反代形态钉测:用户
// A 5 次失败不得锁死用户 B 的正确登录((name,peer) 账与纯 IP 账分离,
// 纯 IP 键阈值独立)。
func TestLoginReverseProxyCollapseDoesNotLockOutOtherUsers(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{
		testLoginName: testPassword,
		"bob":         "bob-password-long-enough",
	}}
	lim := testLimiterAdapter{l: auth.NewLoginLimiter()}
	svc, err := NewLoginService(LoginDeps{
		Credentials: cred, Sessions: fakeLoginIssuer{token: loginToken},
		Limiter: lim, Now: func() time.Time { return loginNow },
	})
	if err != nil {
		t.Fatalf("NewLoginService: %v", err)
	}
	h := svc.Handler()
	const proxyPeer = "127.0.0.1:443"

	// 用户 A:5 次失败(直连形态的 (name,peer) 暴力破解阈值)。
	for i := 0; i < auth.LoginFailuresPerMinute; i++ {
		rec := postLoginFrom(t, h, proxyPeer, testLoginName, "wrong-password-entirely")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("user A failure %d: status = %d, want 401", i, rec.Code)
		}
	}
	// 用户 A 的 (name,peer) 账在 5 次失败后照旧退避(保护不弱化)。
	rec := postLoginFrom(t, h, proxyPeer, testLoginName, testPassword)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("user A correct login after own 5 failures: status = %d, want 503 (per-name brute-force protection)", rec.Code)
	}
	// 用户 B:正确口令必须仍可用——反代形态下 A 的失败不锁死 B。
	rec = postLoginFrom(t, h, proxyPeer, "bob", "bob-password-long-enough")
	if rec.Code != http.StatusOK {
		t.Fatalf("user B correct login after user A's 5 failures: status = %d (body %s), want 200 — the pure-IP key must not lock out other users under a reverse proxy",
			rec.Code, rec.Body.String())
	}
}
