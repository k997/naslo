package managercore

// identity_test.go — 身份契约的单元钉测(naslo-cztn Phase 2):合成
// cookie 的铸造/验签/重放窗、伪造拒绝、监听门字面量。

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/errs"
)

// TestActorCookieRoundtrip 钸合法铸造 → 验签解析(UID/角色词逐字回来)。
func TestActorCookieRoundtrip(t *testing.T) {
	r := &actorSessionResolver{token: []byte("token-a")}
	cookie, err := r.mint("usr-abc", "ADMIN", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.ResolveSession(cookie, time.Now())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if p.UID != "usr-abc" || p.Name != "ADMIN" {
		t.Fatalf("principal = %+v, want uid usr-abc role ADMIN", p)
	}
}

// TestActorCookieRejectsForgedAndStaleValues 钸伪造/篡改/跨令牌/过期值:
// 全部 typed 401,答案形状统一(不区分失败种类)。
func TestActorCookieRejectsForgedAndStaleValues(t *testing.T) {
	r := &actorSessionResolver{token: []byte("token-a")}
	other := &actorSessionResolver{token: []byte("token-b")}
	cases := map[string]string{
		"empty":         "",
		"foreign shape": "some-random-session-token",
		"no separator":  "b2d2FkYWRtaW4",
		"tampered payload": func() string {
			c, _ := r.mint("usr-abc", "ADMIN", time.Now())
			return c + "x"
		}(),
		"other token": func() string {
			c, _ := other.mint("usr-abc", "ADMIN", time.Now())
			return c
		}(),
		"stale": func() string {
			c, _ := r.mint("usr-abc", "ADMIN", time.Now().Add(-time.Hour))
			return c
		}(),
	}
	for name, cookie := range cases {
		if _, err := r.ResolveSession(cookie, time.Now()); err == nil || !errs.Is(err, errs.CodeUnauthorized) {
			t.Errorf("%s: resolve err = %v, want typed UNAUTHORIZED", name, err)
		}
	}
}

// TestGateInjectsSyntheticCookie 钸门剥净客户端 cookie、注入自己的合成
// 值:用一个能回显 Cookie 头的下游 handler 观察门后事实。
func TestGateInjectsSyntheticCookie(t *testing.T) {
	var seenCookie, seenRole, seenUID string
	downstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenCookie = r.Header.Get("Cookie")
		actor, err := actorFromContext(r.Context())
		if err == nil {
			seenUID, seenRole = actor.UID, actor.Role
		}
		w.WriteHeader(http.StatusOK)
	})
	resolver := &actorSessionResolver{token: []byte("tok")}
	gate := &serviceTokenGate{token: "tok", resolver: resolver, next: downstream}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	req.Header.Set(serviceTokenHeader, "tok")
	req.Header.Set(actorUIDHeader, "usr-1")
	req.Header.Set(actorRoleHeader, "ADMIN")
	req.Header.Set("Cookie", api.SessionCookieName+"=client-forged; other=1")
	gate.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("gate: status %d", rec.Code)
	}
	if seenCookie == "" || seenCookie == "naslo_session=client-forged; other=1" {
		t.Fatalf("cookie after gate = %q, want the gate-minted synthetic value only", seenCookie)
	}
	if !seenUIDIs(seenUID, "usr-1") || seenRole != "ADMIN" {
		t.Fatalf("ctx actor = %q/%q, want usr-1/ADMIN", seenUID, seenRole)
	}
	// 合成值必须能被解析器消费(门与解析器同一令牌)。
	if _, err := resolver.ResolveSession(mustCookieValue(t, seenCookie), time.Now()); err != nil {
		t.Fatalf("synthetic cookie does not resolve: %v", err)
	}
}

func seenUIDIs(got, want string) bool { return got == want }

func mustCookieValue(t *testing.T, raw string) string {
	t.Helper()
	const prefix = api.SessionCookieName + "="
	if len(raw) < len(prefix) || raw[:len(prefix)] != prefix {
		t.Fatalf("cookie header %q lacks the synthetic prefix", raw)
	}
	return raw[len(prefix):]
}

// TestValidateLoopbackListenAddr 钸监听门:仅 127.0.0.1/[::1] 字面量。
func TestValidateLoopbackListenAddr(t *testing.T) {
	ok := []string{"127.0.0.1:8092", "[::1]:8092", "127.0.0.1:1"}
	for _, addr := range ok {
		if err := ValidateLoopbackListenAddr(addr); err != nil {
			t.Errorf("ValidateLoopbackListenAddr(%q) = %v, want nil", addr, err)
		}
	}
	// nasd 的 IsLoopback 门会放过 127.5.4.3;Manager 的收紧版必须拒绝它
	// 与其他一切非字面量形态。
	bad := []string{
		"127.5.4.3:8092",
		"localhost:8092",
		"0.0.0.0:8092",
		"192.168.1.5:8092",
		"[::]:8092",
		"[fe80::1%eth0]:8092",
		"127.0.0.1",       // 缺端口
		"127.0.0.1:0",     // 非法端口
		"127.0.0.1:65536", // 越界端口
		"127.0.0.1:x",     // 非数字端口
	}
	for _, addr := range bad {
		if err := ValidateLoopbackListenAddr(addr); err == nil {
			t.Errorf("ValidateLoopbackListenAddr(%q) = nil, want typed refusal", addr)
		}
	}
}
