package api

// login_limit_clear_test.go — naslo-uig20 管理员清账动词的传输面门测:
// POST /api/v1/identity/login-limit/clear(会话门+admin 角色门)。清账是
// 反代形态全体性登录 DoS 的恢复路径:纯 IP 键被全体客户端共享,单个用户
// 的成功清账永远清不掉它。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/identity/auth"
	"naslo/internal/errs"
)

// clearSpyLimiter 记录清账调用并携带可观察的删除数。
type clearSpyLimiter struct {
	mu      sync.Mutex
	cleared int
}

func (l *clearSpyLimiter) LoginClearIPKeys() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleared++
	return 3
}

func (l *clearSpyLimiter) calls() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cleared
}

// identityAdminEnvWithClear 是 identityAdminEnv 的清账变体:同一面形状,
// 注入清账面与审计 spy(本文件专属,不扰他测)。
func identityAdminEnvWithClear(t *testing.T, clear LoginLimitClearer, authorize func(context.Context, string) error, audit *fakeAdminAuditor) *IdentityAdminService {
	t.Helper()
	if authorize == nil {
		authorize = func(context.Context, string) error { return nil }
	}
	if audit == nil {
		audit = &fakeAdminAuditor{}
	}
	svc, err := NewIdentityAdminService(IdentityAdminDeps{
		Surface:         &fakeAdminSurface{},
		Credentials:     &fakeCredSurface{},
		Sessions:        identityFakeSessions{},
		Authorize:       authorize,
		Reauth:          reauthTestProtector{},
		Audit:           audit,
		LoginLimitClear: clear,
		Now:             func() time.Time { return time.Unix(1_777_000_000, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("NewIdentityAdminService: %v", err)
	}
	return svc
}

// TestIdentityAdminClearConstructionFailClosed 清账面缺席拒绝组装(naslo-
// uig20:缺席的清账面=缺席的恢复路径,不存在合理缺席)。
func TestIdentityAdminClearConstructionFailClosed(t *testing.T) {
	deps := IdentityAdminDeps{
		Surface:     &fakeAdminSurface{},
		Credentials: &fakeCredSurface{},
		Sessions:    identityFakeSessions{},
		Authorize:   func(context.Context, string) error { return nil },
		Reauth:      reauthTestProtector{},
		Audit:       &fakeAdminAuditor{},
	}
	if _, err := NewIdentityAdminService(deps); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("missing clear surface: err = %v, want typed INTERNAL", err)
	}
}

// TestLoginLimitClearGates 钉门次序:无会话 401 → 非管理 403(到不了
// 清账面)→ 管理员放行。
func TestLoginLimitClearGates(t *testing.T) {
	clear := &clearSpyLimiter{}
	noAdmin := func(context.Context, string) error {
		return errs.E(errs.CodePermissionDenied, "test: admin only")
	}

	t.Run("no session 401", func(t *testing.T) {
		svc := identityAdminEnvWithClear(t, clear, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/login-limit/clear", "", "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("no session: status %d, want 401", resp.StatusCode)
		}
	})
	t.Run("non-admin 403", func(t *testing.T) {
		svc := identityAdminEnvWithClear(t, clear, noAdmin, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/login-limit/clear", "", "identity-admin-session")
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("non-admin: status %d, want 403", resp.StatusCode)
		}
		if clear.calls() != 0 {
			t.Fatalf("gate refused but the clear surface ran %d times", clear.calls())
		}
	})
	t.Run("admin clears", func(t *testing.T) {
		audit := &fakeAdminAuditor{}
		svc := identityAdminEnvWithClear(t, clear, nil, audit)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/login-limit/clear", "", "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("admin clear: status %d (body %s), want 200", resp.StatusCode, readBody(t, resp))
		}
		if clear.calls() != 1 {
			t.Fatalf("clear surface calls = %d, want 1", clear.calls())
		}
		if len(audit.events) != 1 {
			t.Fatalf("audit events = %d, want 1", len(audit.events))
		}
		ev := audit.events[0]
		if ev.action != auditLoginLimitClear {
			t.Fatalf("audit action = %q, want %q", ev.action, auditLoginLimitClear)
		}
		if ev.result != string(ActionResultOK) {
			t.Fatalf("audit result = %q, want OK", ev.result)
		}
		if ev.details["cleared"] == "" || ev.details["scope"] != "ip_keys" {
			t.Fatalf("audit details = %v, want cleared + scope=ip_keys", ev.details)
		}
	})
	t.Run("wrong method 405", func(t *testing.T) {
		svc := identityAdminEnvWithClear(t, clear, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodGet, "/api/v1/identity/login-limit/clear", "", "identity-admin-session")
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("GET: status %d, want 405", resp.StatusCode)
		}
	})
}

// readBody 读响应体供失败消息(测试辅助)。
func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	buf := make([]byte, 512)
	n, _ := resp.Body.Read(buf)
	return string(buf[:n])
}

// TestLoginLimitClearRestoresLoginAfterProxyLockout 端到端恢复钉测:反代
// 形态纯 IP 键达阈(全体 503)→ 管理员清账 → 下一次登录通过前置门
// (401/200,而非 503)——同一 limiter 实例在登录面与清账面之间闭合。
func TestLoginLimitClearRestoresLoginAfterProxyLockout(t *testing.T) {
	cred := &fakePasswordAuth{passwords: map[string]string{testLoginName: testPassword}}
	lim := testLimiterAdapter{l: auth.NewLoginLimiter()}
	loginSvc, err := NewLoginService(LoginDeps{
		Credentials: cred, Sessions: fakeLoginIssuer{token: loginToken},
		Limiter: lim, Now: func() time.Time { return loginNow },
	})
	if err != nil {
		t.Fatalf("NewLoginService: %v", err)
	}
	adminSvc := identityAdminEnvWithClear(t, lim, nil, nil)

	// 喷洒至纯 IP 键达阈:不同用户名各失败一次((name,peer) 键永不达阈,
	// 唯一可读的攻击态在纯 IP 键上)。
	for i := 0; i < auth.LoginIPFailuresPerMinute; i++ {
		rec := postLogin(t, loginSvc.Handler(), fmt.Sprintf("spray-%d", i), "one-shared-wrong-password")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("spray failure %d: status = %d, want 401", i, rec.Code)
		}
	}
	// 全体性封锁:正确口令也被前置门 503。
	rec := postLogin(t, loginSvc.Handler(), testLoginName, testPassword)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("pre-clear correct login: status = %d, want 503 (pure-IP lockout)", rec.Code)
	}
	// 管理员清账。
	resp := identityAdminDo(t, adminSvc, http.MethodPost, "/api/v1/identity/login-limit/clear", "", "identity-admin-session")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin clear: status %d, want 200", resp.StatusCode)
	}
	// 立即恢复:正确口令登录通过前置门(会话签发腿照常,200)。
	rec = postLogin(t, loginSvc.Handler(), testLoginName, testPassword)
	if rec.Code != http.StatusOK {
		t.Fatalf("post-clear correct login: status = %d (body %s), want 200 — the admin clear must restore login immediately",
			rec.Code, rec.Body.String())
	}
}

// clearStepUpProtector 记录清账动词的取票事实并可注入拒绝(本文件专属,
// groupCreateProtector 同族):ops/target 是词表与绑定目标的钉,completed
// 是结算钉,refuse 是步升拒绝注入。
type clearStepUpProtector struct {
	ops       []string
	target    []string
	completed int
	refuse    error
}

func (p *clearStepUpProtector) ReserveReauth(_ *http.Request, _ SessionPrincipal, op, target string, _ []byte) (ReauthReservation, error) {
	if p.refuse != nil {
		return ReauthReservation{}, p.refuse
	}
	p.ops = append(p.ops, op)
	p.target = append(p.target, target)
	return ReauthReservation{TicketHash: strings.Repeat("c", 64)}, nil
}

func (p *clearStepUpProtector) CompleteReauth(context.Context, ReauthReservation) error {
	p.completed++
	return nil
}

func (p *clearStepUpProtector) MarkReauthUncertain(context.Context, ReauthReservation) error {
	return nil
}

// TestReauthOperationsVocabularyIncludesLoginLimitClear 钉词表注册
// (naslo-6l3zh 接线):清账动词的步升取票词必须真实在册——词表漂移会让
// web 步升取票恒拒,产品入口在生产面死锁(取票 422,清账永远到不了)。
func TestReauthOperationsVocabularyIncludesLoginLimitClear(t *testing.T) {
	if _, ok := reauthOperations["identity.login_limit.clear"]; !ok {
		t.Fatalf("identity.login_limit.clear missing from reauthOperations")
	}
}

// TestClearLoginLimitRequiresReauthStepUp 钉清账动词的步升纪律(naslo-
// 6l3zh:web 端 requestSensitive 包裹的取票词与目标必须在服务端 reserve/
// settle 闭环——票只铸不结会让一次性授权台账悬空,审计链断裂)。拒绝时
// 零清账效果;放行时 reserve(identity.login_limit.clear / login-limiter)
// → 清账 → 审计 → settle → 200 {cleared}。
func TestClearLoginLimitRequiresReauthStepUp(t *testing.T) {
	newSvc := func(p *clearStepUpProtector) (*IdentityAdminService, *clearSpyLimiter, *fakeAdminAuditor) {
		clear := &clearSpyLimiter{}
		audit := &fakeAdminAuditor{}
		svc, err := NewIdentityAdminService(IdentityAdminDeps{
			Surface:         &fakeAdminSurface{},
			Credentials:     &fakeCredSurface{},
			Sessions:        identityFakeSessions{},
			Authorize:       func(context.Context, string) error { return nil },
			Reauth:          p,
			Audit:           audit,
			LoginLimitClear: clear,
			Now:             func() time.Time { return time.Unix(1_777_000_000, 0).UTC() },
		})
		if err != nil {
			t.Fatalf("NewIdentityAdminService: %v", err)
		}
		return svc, clear, audit
	}

	t.Run("refusal answers typed and never reaches the clear surface", func(t *testing.T) {
		p := &clearStepUpProtector{refuse: errs.E(errs.CodeUnauthorized, "test: no step-up ticket")}
		svc, clear, _ := newSvc(p)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/login-limit/clear", "", "identity-admin-session")
		if resp.StatusCode != errs.CodeUnauthorized.HTTPStatus() {
			t.Fatalf("status %d, want 401 (body %s)", resp.StatusCode, readBody(t, resp))
		}
		if clear.calls() != 0 {
			t.Fatalf("refused step-up ran the clear surface %d times", clear.calls())
		}
	})

	t.Run("admission reserves and settles identity.login_limit.clear on the limiter target", func(t *testing.T) {
		p := &clearStepUpProtector{}
		svc, clear, audit := newSvc(p)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/login-limit/clear", "", "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d (body %s), want 200", resp.StatusCode, readBody(t, resp))
		}
		if len(p.ops) != 1 || p.ops[0] != "identity.login_limit.clear" {
			t.Fatalf("reserved ops = %v, want [identity.login_limit.clear]", p.ops)
		}
		if len(p.target) != 1 || p.target[0] != "login-limiter" {
			t.Fatalf("reserved targets = %v, want [login-limiter]", p.target)
		}
		if p.completed != 1 {
			t.Fatalf("settlements = %d, want 1 (one-time authorization must settle after success)", p.completed)
		}
		if clear.calls() != 1 {
			t.Fatalf("clear surface calls = %d, want 1", clear.calls())
		}
		if len(audit.events) != 1 {
			t.Fatalf("audit events = %d, want 1", len(audit.events))
		}
		var body struct {
			Cleared int `json:"cleared"`
		}
		if err := json.Unmarshal([]byte(readBody(t, resp)), &body); err != nil {
			t.Fatalf("decode clear body: %v", err)
		}
		if body.Cleared != 3 {
			t.Fatalf("cleared = %d, want the limiter observation 3", body.Cleared)
		}
	})
}
