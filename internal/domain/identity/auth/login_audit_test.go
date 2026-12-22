package auth

// 登录失败审计缝的验收(naslo-226):每个失败分支发出逐字的结构化事实
// (登录名+拒绝原因),成功登录不发缝;缝错误只观察不打断(拒绝结论不变、
// 不 panic);未装配(nil)跳过——生产装配必须安装,装配验收钉在 cmd/nasd
// (wiring 测试断言审计行落库)。

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// seamCall 是缝的一次调用记录。
type seamCall struct {
	loginName string
	reason    string
}

// recordingSeam 记录调用并可注入错误。
type recordingSeam struct {
	mu    sync.Mutex
	calls []seamCall
	err   error
}

func (r *recordingSeam) record(_ context.Context, loginName, reason string) error {
	r.mu.Lock()
	r.calls = append(r.calls, seamCall{loginName, reason})
	r.mu.Unlock()
	return r.err
}

func (r *recordingSeam) snapshot() []seamCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]seamCall(nil), r.calls...)
}

func TestLoginFailureAuditBranchReasons(t *testing.T) {
	t.Run("no credential and unknown name", func(t *testing.T) {
		w := newTestWorld(t)
		s := w.s
		seed := &recordingSeam{}
		s.SetLoginFailureAudit(seed.record)

		// 有身份、无本地口令(首装 store 的 admin 在凭据建立之前)。
		if _, _, ok := s.AuthenticatePassword(w.ctx, "admin", testPassword); ok {
			t.Fatal("password login accepted without a credential")
		}
		// 无此登录身份。
		if _, _, ok := s.AuthenticatePassword(w.ctx, "nobody-here", testPassword); ok {
			t.Fatal("unknown login accepted")
		}
		calls := seed.snapshot()
		if len(calls) != 2 {
			t.Fatalf("seam calls = %d, want 2: %+v", len(calls), calls)
		}
		if calls[0] != (seamCall{"admin", loginFailNoCredential}) {
			t.Fatalf("call[0] = %+v, want admin/%s", calls[0], loginFailNoCredential)
		}
		if calls[1] != (seamCall{"nobody-here", loginFailUnknownName}) {
			t.Fatalf("call[1] = %+v, want nobody-here/%s", calls[1], loginFailUnknownName)
		}
	})

	t.Run("invalid password audits, success does not", func(t *testing.T) {
		w := newTestWorld(t)
		s := w.s
		now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		p, _ := s.Authenticate(s.AdminToken())
		w.seedCredential(p.UID, testPassword, now)
		seed := &recordingSeam{}
		s.SetLoginFailureAudit(seed.record)

		if _, _, ok := s.AuthenticatePassword(w.ctx, "admin", "wrong password entirely"); ok {
			t.Fatal("wrong password accepted")
		}
		if got, _, ok := s.AuthenticatePassword(w.ctx, "admin", testPassword); !ok || got.UID != p.UID {
			t.Fatal("correct password refused")
		}
		calls := seed.snapshot()
		if len(calls) != 1 {
			t.Fatalf("seam calls = %d, want 1 (success must not audit): %+v", len(calls), calls)
		}
		if calls[0] != (seamCall{"admin", loginFailInvalidPassword}) {
			t.Fatalf("call[0] = %+v, want admin/%s", calls[0], loginFailInvalidPassword)
		}
	})

	t.Run("lifecycle-refused principal", func(t *testing.T) {
		w := newTestWorld(t)
		s := w.s
		p, _ := s.Authenticate(s.AdminToken())
		// 生命周期权威是 principals 行(naslo-avp):禁用施加在行上。
		w.dbSetPrincipalState(p.UID, "DISABLED")
		if _, _, err := s.EstablishDerivedCredentialAudited(w.ctx, p.UID, mustDerive(t, testPassword), time.Now(), seedAuditActor); err == nil {
			t.Fatal("fixture broken: credential accepted for a DISABLED principal")
		}
		seed := &recordingSeam{}
		s.SetLoginFailureAudit(seed.record)

		if _, _, ok := s.AuthenticatePassword(w.ctx, "admin", testPassword); ok {
			t.Fatal("DISABLED principal authenticated")
		}
		calls := seed.snapshot()
		if len(calls) != 1 || calls[0] != (seamCall{"admin", loginFailNotUsable}) {
			t.Fatalf("calls = %+v, want admin/%s", calls, loginFailNotUsable)
		}
	})
}

// TestLoginFailureAuditErrorObservedNotFatal:缝失败只观察——拒绝结论
// (false)不变、不 panic、不上抛(签名没有 error 位;组合根的缝实现负责
// 把落库失败留痕,本包不打断登录应答)。
func TestLoginFailureAuditErrorObservedNotFatal(t *testing.T) {
	w := newTestWorld(t)
	seed := &recordingSeam{err: errors.New("audit pipeline down")}
	w.s.SetLoginFailureAudit(seed.record)
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "admin", testPassword); ok {
		t.Fatal("refusal changed by audit failure")
	}
	if calls := seed.snapshot(); len(calls) != 1 {
		t.Fatalf("seam calls = %d, want 1", len(calls))
	}
}

// TestLoginFailureAuditUnwiredSkips:nil 缝(未装配)跳过审计且不影响拒绝。
func TestLoginFailureAuditUnwiredSkips(t *testing.T) {
	w := newTestWorld(t)
	// 从不安装缝。
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "admin", testPassword); ok {
		t.Fatal("refusal changed by missing audit seam")
	}
}
