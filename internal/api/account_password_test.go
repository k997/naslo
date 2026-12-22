package api

// account_password_test.go — 自助改密面的 api 钉测(naslo-vurw):顺序
// 裁决(形状 → 限流门 → 当前口令验证 → 写半 → 成功清账)、固定 401 信封、
// 限流账本只在该记的腿上动、写半 typed 透传、构造期 fail-closed。fake
// 全部本文件独立命名(限流计数 fake 复用 login_totp_test.go 的
// countingLimiter)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

var accountPasswordNow = time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

// fakePasswordAuthenticator 按表验证;(name,password) 命中给 creds,
// 其余一律 false(域内等成本姿势在真面,本 fake 只钉调用侧形状)。
type fakePasswordAuthenticator struct {
	creds  LoginCredentials
	verify map[string]string // loginName → password
}

func (f fakePasswordAuthenticator) AuthenticatePassword(loginName, password string) (LoginCredentials, bool) {
	if f.verify[loginName] == password {
		return f.creds, true
	}
	return LoginCredentials{}, false
}

// fakeAccountRotator 记录写半调用;可控错误(typed 透传钉)。
type fakeAccountRotator struct {
	calls   []string // "uid|newPassword|now"
	epoch   int64
	err     error
	touched bool
}

func (f *fakeAccountRotator) RotateOwnPassword(_ context.Context, uid, newPassword string, now time.Time) (int64, error) {
	f.touched = true
	f.calls = append(f.calls, uid+"|"+newPassword+"|"+jsonx.FormatTime(now.UTC()))
	if f.err != nil {
		return 0, f.err
	}
	return f.epoch, nil
}

// accountPasswordSessions 解析 "pw-session" 为 usr-pw/Name=admin。
type accountPasswordSessions struct{}

func (accountPasswordSessions) ResolveSession(raw string, _ time.Time) (SessionPrincipal, error) {
	if raw == "pw-session" {
		return SessionPrincipal{UID: "usr-pw", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "account-test: invalid session")
}

func newAccountPasswordServiceForTest(t *testing.T, auth PasswordAuthenticator, rotator *fakeAccountRotator, limiter LoginRateLimiter) *AccountPasswordService {
	t.Helper()
	svc, err := NewAccountPasswordService(AccountPasswordDeps{
		Passwords: auth,
		Rotate:    rotator,
		Sessions:  accountPasswordSessions{},
		Limiter:   limiter,
		Now:       func() time.Time { return accountPasswordNow },
	})
	if err != nil {
		t.Fatalf("NewAccountPasswordService: %v", err)
	}
	return svc
}

func accountPasswordPost(t *testing.T, svc *AccountPasswordService, body, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, AccountPasswordPath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	}
	req.RemoteAddr = "198.51.100.7:9"
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	return rec
}

// goodAuthenticator 是 usr-pw 主体的成功验证面(admin/current-pw-12345)。
func goodAuthenticator() fakePasswordAuthenticator {
	return fakePasswordAuthenticator{
		creds:  LoginCredentials{UID: "usr-pw", Name: "admin", CredentialEpoch: 4},
		verify: map[string]string{"admin": "current-pw-12345"},
	}
}

func TestNewAccountPasswordServiceFailClosed(t *testing.T) {
	base := AccountPasswordDeps{
		Passwords: goodAuthenticator(),
		Rotate:    &fakeAccountRotator{},
		Sessions:  accountPasswordSessions{},
		Limiter:   &countingLimiter{},
	}
	if _, err := NewAccountPasswordService(AccountPasswordDeps{
		Rotate: base.Rotate, Sessions: base.Sessions, Limiter: base.Limiter,
	}); err == nil {
		t.Fatal("assembled without a password authenticator")
	}
	if _, err := NewAccountPasswordService(AccountPasswordDeps{
		Passwords: base.Passwords, Sessions: base.Sessions, Limiter: base.Limiter,
	}); err == nil {
		t.Fatal("assembled without a credential rotator")
	}
	if _, err := NewAccountPasswordService(AccountPasswordDeps{
		Passwords: base.Passwords, Rotate: base.Rotate, Limiter: base.Limiter,
	}); err == nil {
		t.Fatal("assembled without a session resolver")
	}
	if _, err := NewAccountPasswordService(AccountPasswordDeps{
		Passwords: base.Passwords, Rotate: base.Rotate, Sessions: base.Sessions,
	}); err == nil {
		t.Fatal("assembled without a rate limiter")
	}
}

// TestAccountPasswordWrongCurrentIsFixed401AndRecordsFailure:错旧密 →
// 与登录面同形的固定 401(无 details、不回显主体),记限流失败账,写半
// 不被触达;UID 解析到别的主体(name 复用)同一折叠。
func TestAccountPasswordWrongCurrentIsFixed401AndRecordsFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		auth PasswordAuthenticator
	}{
		{"wrong password", fakePasswordAuthenticator{verify: map[string]string{"admin": "other"}}},
		{"unknown name", fakePasswordAuthenticator{}},
		{"resolves another uid", fakePasswordAuthenticator{
			creds:  LoginCredentials{UID: "usr-someone-else", Name: "admin"},
			verify: map[string]string{"admin": "current-pw-12345"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lim := &countingLimiter{}
			rotator := &fakeAccountRotator{epoch: 9}
			svc := newAccountPasswordServiceForTest(t, tc.auth, rotator, lim)

			rec := accountPasswordPost(t, svc,
				`{"currentPassword":"current-pw-12345","newPassword":"a brand new strong pw"}`, "pw-session")
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body %s)", rec.Code, rec.Body.String())
			}
			want := errs.E(errs.CodeUnauthorized, "account: invalid credentials").Envelope()
			canonical, err := jsonx.CanonicalJSON(want)
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(rec.Body.String()) != string(canonical) {
				t.Fatalf("envelope = %s, want %s 逐字节同形", rec.Body.String(), canonical)
			}
			// naslo-4j85a:失败双记账——(name,peer) 共享键 + ("",peer)
			// 纯 IP 键(喷洒形态唯一可读攻击态),与登录面同形。
			if lim.failures != 2 || lim.successes != 0 {
				t.Fatalf("limiter accounting = %d/%d, want both keys recorded (shared + pure-IP)", lim.failures, lim.successes)
			}
			if !lim.sawKey("") {
				t.Fatal("the pure-IP limiter key was not recorded on failure")
			}
			if rotator.touched {
				t.Fatal("rotator reached with an unproven current password")
			}
		})
	}
}

// TestAccountPasswordShapeRefusalsConsumeNothing:两口令字段的 schema 边
// (空/超长/控制字符)422,不进限流账、不进验证、不进写半。
func TestAccountPasswordShapeRefusalsConsumeNothing(t *testing.T) {
	lim := &countingLimiter{}
	rotator := &fakeAccountRotator{epoch: 9}
	svc := newAccountPasswordServiceForTest(t, goodAuthenticator(), rotator, lim)
	for _, bad := range []string{
		`{"currentPassword":"","newPassword":"a brand new strong pw"}`,
		`{"currentPassword":"current-pw-12345","newPassword":""}`,
		`{"currentPassword":"current-pw-12345","newPassword":"` + strings.Repeat("a", 1025) + `"}`,
		`{"currentPassword":"has\tcontrol","newPassword":"a brand new strong pw"}`,
		`{"currentPassword":"current-pw-12345"}`,
		`{"currentPassword":"current-pw-12345","newPassword":"a brand new strong pw","extra":1}`,
	} {
		rec := accountPasswordPost(t, svc, bad, "pw-session")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("body %.40s…: status = %d, want 422", bad, rec.Code)
		}
	}
	if lim.failures != 0 || lim.successes != 0 {
		t.Fatalf("schema refusals consumed limiter accounting: %+v", lim)
	}
	if rotator.touched {
		t.Fatal("rotator reached by shape refusals")
	}
}

// TestAccountPasswordLimiterBackoffIs503:退避未到期 → 503 SERVER_BUSY
// 携带 retryAfterSeconds,不跑验证、不记新账(退避已由既有失败设定)。
func TestAccountPasswordLimiterBackoffIs503(t *testing.T) {
	lim := &countingLimiter{retryAfter: 7 * time.Second}
	rotator := &fakeAccountRotator{epoch: 9}
	auth := fakePasswordAuthenticator{creds: LoginCredentials{UID: "usr-pw", Name: "admin"},
		verify: map[string]string{"admin": "current-pw-12345"}}
	svc := newAccountPasswordServiceForTest(t, auth, rotator, lim)

	rec := accountPasswordPost(t, svc,
		`{"currentPassword":"current-pw-12345","newPassword":"a brand new strong pw"}`, "pw-session")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"retryAfterSeconds"`) {
		t.Fatalf("503 without retryAfterSeconds: %s", rec.Body.String())
	}
	if lim.failures != 0 || lim.successes != 0 {
		t.Fatalf("backoff gate mutated accounting: %+v", lim)
	}
	if rotator.touched {
		t.Fatal("rotator reached inside backoff")
	}
}

// TestAccountPasswordWeakNewPasswordPassesThrough:当前口令已证明、写半
// 策略拒绝(弱新密)→ typed 422 透传;限流账不动(没有新的失败事实,
// 也未完整成功)。
func TestAccountPasswordWeakNewPasswordPassesThrough(t *testing.T) {
	lim := &countingLimiter{}
	rotator := &fakeAccountRotator{err: errs.E(errs.CodeSchemaInvalid,
		"auth: password must contain at least 12 characters")}
	svc := newAccountPasswordServiceForTest(t, goodAuthenticator(), rotator, lim)

	rec := accountPasswordPost(t, svc,
		`{"currentPassword":"current-pw-12345","newPassword":"short"}`, "pw-session")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "at least 12 characters") {
		t.Fatalf("domain policy message not passed through verbatim: %s", rec.Body.String())
	}
	if lim.failures != 0 || lim.successes != 0 {
		t.Fatalf("weak-new-password leg mutated limiter accounting: %+v", lim)
	}
}

// TestAccountPasswordChangeSuccess:正确旧密 → 写半收 uid+新口令+注入钟,
// 200 {credentialEpoch, reloginRequired:true},成功清账。
func TestAccountPasswordChangeSuccess(t *testing.T) {
	lim := &countingLimiter{}
	rotator := &fakeAccountRotator{epoch: 5}
	svc := newAccountPasswordServiceForTest(t, goodAuthenticator(), rotator, lim)

	rec := accountPasswordPost(t, svc,
		`{"currentPassword":"current-pw-12345","newPassword":"a brand new strong pw"}`, "pw-session")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"credentialEpoch":5,"reloginRequired":true}` {
		t.Fatalf("body = %s", got)
	}
	if len(rotator.calls) != 1 || rotator.calls[0] != "usr-pw|a brand new strong pw|"+jsonx.FormatTime(accountPasswordNow.UTC()) {
		t.Fatalf("rotator calls = %v", rotator.calls)
	}
	if lim.failures != 0 || lim.successes != 1 {
		t.Fatalf("limiter accounting = %d/%d, want success recorded once", lim.failures, lim.successes)
	}
}

// TestAccountPasswordRotatorErrorPassthrough:写半的非策略 typed 错误照
// 样透传(如无凭据行 UNAUTHORIZED),信封逐字。
func TestAccountPasswordRotatorErrorPassthrough(t *testing.T) {
	lim := &countingLimiter{}
	rotator := &fakeAccountRotator{err: errs.E(errs.CodeUnauthorized,
		"auth: no local password credential to change (the verified current password no longer has a row)")}
	svc := newAccountPasswordServiceForTest(t, goodAuthenticator(), rotator, lim)

	rec := accountPasswordPost(t, svc,
		`{"currentPassword":"current-pw-12345","newPassword":"a brand new strong pw"}`, "pw-session")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (body %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "no local password credential") {
		t.Fatalf("typed refusal not verbatim: %s", rec.Body.String())
	}
	if lim.failures != 0 || lim.successes != 0 {
		t.Fatalf("rotator refusal mutated limiter accounting: %+v", lim)
	}
}

// TestAccountPasswordUnauthenticatedIs401:会话门先于形状/语义门(无
// cookie → account 面 401,与 wire pin 矩阵同词)。
func TestAccountPasswordUnauthenticatedIs401(t *testing.T) {
	svc := newAccountPasswordServiceForTest(t, goodAuthenticator(), &fakeAccountRotator{}, &countingLimiter{})
	rec := accountPasswordPost(t, svc, `{"currentPassword":"x","newPassword":"y"}`, "")
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "account: session required") {
		t.Fatalf("unauthenticated = %d %s", rec.Code, rec.Body.String())
	}
}

// 编译期防线:fakeAccountRotator 必须实装消费者接口。
var _ AccountCredentialRotator = (*fakeAccountRotator)(nil)
