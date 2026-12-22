package webdav

// auththrottle_test.go — Basic 认证失败节流的钉测(naslo-s5y20)。
//
// 缺陷面:自研 Basic 认证门只承诺「未知主体与坏口令不可区分 + 恒定时间
// 比较」,没有任何失败节流;webdav 监听器独立 net.Listen,不经 API mux
// 的 LoginLimiter,同一主体/来源的 401 可无限重试——在线爆破 NAS 口令。
//
// 钉测语义(票面验收):
//   - 同一 (principal, peer) 连续 N 次错口令后,正确口令也要按节流策略
//     被拒(退避窗口内不跑口令工作——退避不得白得哈希);
//   - 被节流拒绝的 401 与认证边界上的未知主体/坏口令逐字节同形(反枚举
//     合同不回归);
//   - 节流键是 (principal, peer) 二元组:一个主体的退避不波及同来源的
//     另一主体(per-key 退避是安全属性,不是全局开关)。
//
// 错口令次数取字面量 5(与 identity/auth.LoginFailuresPerMinute 同档),
// 生产阈值常数不得低于它——阈值漂移时本钉测先红。

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
)

// TestBasicAuthFailureThrottleRefusesCorrectPassword 是票面主腿:同一
// principal+peer 的 N 次错口令把退避武装起来,正确口令在窗口内被同一
// 401 拒绝。
func TestBasicAuthFailureThrottleRefusesCorrectPassword(t *testing.T) {
	c, in := bindServing(t, MountSpec{Name: "docs", Path: tempMountDir(t, "docs")})
	base := fmt.Sprintf("http://127.0.0.1:%d/docs", in.Endpoint.Port)

	var challenge string
	for i := 0; i < 5; i++ {
		code, _, hdr := davAs(t, probeUser, "wrong-口令", "PROPFIND", base+"/", nil)
		if code != http.StatusUnauthorized {
			t.Fatalf("wrong-password attempt %d = %d, want 401", i+1, code)
		}
		got := hdr.Get("WWW-Authenticate")
		if got == "" {
			t.Fatalf("wrong-password attempt %d carries no WWW-Authenticate challenge", i+1)
		}
		if challenge == "" {
			challenge = got
		}
	}

	// 退避已武装:正确口令也必须被同一 401 拒绝(否则就是无限爆破面)。
	code, body, hdr := davAs(t, probeUser, probePassword, "PROPFIND", base+"/", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("correct password after 5 failures = %d, want 401 while the backoff is armed (unthrottled brute-force face)", code)
	}
	if got := hdr.Get("WWW-Authenticate"); got != challenge {
		t.Fatalf("throttled rejection challenge = %q, want the authentication-boundary challenge %q", got, challenge)
	}

	// 反枚举不回退:未知主体的失败与节流拒绝同形(状态/挑战/体逐字同),
	// 401 之外的任何差异都是主体存在性信号。
	codeGhost, bodyGhost, hdrGhost := davAs(t, "no-such-principal", "irrelevant", "PROPFIND", base+"/", nil)
	if codeGhost != http.StatusUnauthorized {
		t.Fatalf("unknown-principal PROPFIND = %d, want 401", codeGhost)
	}
	if body != bodyGhost {
		t.Fatalf("throttled rejection body = %q, unknown-principal body = %q; authentication-boundary failures must be indistinguishable", body, bodyGhost)
	}
	if got, want := hdr.Get("WWW-Authenticate"), hdrGhost.Get("WWW-Authenticate"); got != want {
		t.Fatalf("throttled rejection challenge = %q, unknown-principal challenge = %q; shapes must match", got, want)
	}

	if _, err := c.Stop(t.Context()); err != nil {
		t.Fatalf("stop: %v", err)
	}
}

// TestBasicAuthThrottleDoesNotLeakAcrossPrincipals: 主体的退避只属于
// (principal, peer) 键——同来源的另一主体不被连坐(否则一个攻击者用
// 一个假主体就能把合法用户锁出 WebDAV 面)。
func TestBasicAuthThrottleDoesNotLeakAcrossPrincipals(t *testing.T) {
	mountDir := tempMountDir(t, "docs")
	c := NewControl()
	c.Credentials = testCreds{probeUser: probePassword, "alice": "alice-口令"}
	c.Probe = ProbeCredential{Principal: probeUser, Password: probePassword}
	in := RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: 0},
		Mounts:   withFace([]MountSpec{{Name: "docs", Path: mountDir}}),
	}
	in.Mounts[0].Access = append(in.Mounts[0].Access,
		PrincipalAccess{Principal: "alice", Access: rights.DisplayReadWrite})
	var receipt ApplyReceipt
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		in.Endpoint.Port = freePort(t)
		receipt, err = c.Apply(t.Context(), in)
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if receipt.State == StateProvablyDead && isBindFailure(receipt.Err) {
			continue
		}
		break
	}
	if receipt.State != StateServing {
		t.Fatalf("receipt = %+v, want serving", receipt)
	}
	base := fmt.Sprintf("http://127.0.0.1:%d/docs", in.Endpoint.Port)

	for i := 0; i < 5; i++ {
		if code, _, _ := davAs(t, probeUser, "wrong-口令", "PROPFIND", base+"/", nil); code != http.StatusUnauthorized {
			t.Fatalf("wrong-password attempt %d = %d, want 401", i+1, code)
		}
	}
	// alice 的键未被动过:同来源、另一主体的正确凭据必须照常穿过认证门。
	if code, body, _ := davAs(t, "alice", "alice-口令", "PROPFIND", base+"/", nil); code != http.StatusMultiStatus {
		t.Fatalf("another principal's correct credentials after probe's backoff = %d (%s), want 207: the throttle must not lock other principals out", code, body)
	}

	if _, err := c.Stop(t.Context()); err != nil {
		t.Fatalf("stop: %v", err)
	}
}

// countingCreds 记录内层核验被调用的次数(节流窗口内不得白得哈希的
// 证据面)。
type countingCreds struct {
	calls int
	good  map[string]string
}

func (c *countingCreds) VerifyBasic(principal, password string) bool {
	c.calls++
	want, ok := c.good[principal]
	return ok && want == password
}

// TestThrottleBackoffLadderAndNoInnerWork: 阈值前的失败逐次记账,达到阈值
// 后指数退避(1s→2s→4s…封顶);退避窗口内的尝试不调用内层核验,窗口
// 过后恢复放行。时钟是注入缝,零 sleep。
func TestThrottleBackoffLadderAndNoInnerWork(t *testing.T) {
	inner := &countingCreds{good: map[string]string{"alice": "right"}}
	f := NewThrottledCredentialFace(inner)
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	f.now = func() time.Time { return now }

	// 阈值前的 4 次失败都真实核验过(内层调用 = 失败次数)。
	for i := 0; i < throttleFailuresPerMinute-1; i++ {
		if f.VerifyBasicFromPeer("alice", "wrong", "192.0.2.1") {
			t.Fatalf("wrong password %d accepted", i+1)
		}
	}
	if inner.calls != throttleFailuresPerMinute-1 {
		t.Fatalf("inner verifications before the threshold = %d, want %d", inner.calls, throttleFailuresPerMinute-1)
	}

	// 第 5 次失败武装退避 1s。
	if f.VerifyBasicFromPeer("alice", "wrong", "192.0.2.1") {
		t.Fatal("wrong password accepted at the threshold")
	}
	if inner.calls != throttleFailuresPerMinute {
		t.Fatalf("inner verifications at the threshold = %d, want %d", inner.calls, throttleFailuresPerMinute)
	}
	callsAtArmed := inner.calls
	if wait := f.retryAfter(throttleKey("alice", "192.0.2.1"), now); wait != throttleBaseDelay {
		t.Fatalf("first backoff = %v, want %v", wait, throttleBaseDelay)
	}

	// 退避窗口内:正确口令也拒绝,且内层零调用(退避不得白得哈希)。
	if f.VerifyBasicFromPeer("alice", "right", "192.0.2.1") {
		t.Fatal("correct password accepted inside the backoff window")
	}
	if inner.calls != callsAtArmed {
		t.Fatalf("the backoff window ran password work: inner calls %d -> %d", callsAtArmed, inner.calls)
	}

	// 窗口过后恢复;正确口令成功并清账。
	now = now.Add(throttleBaseDelay + time.Millisecond)
	if !f.VerifyBasicFromPeer("alice", "right", "192.0.2.1") {
		t.Fatal("correct password refused after the backoff expired")
	}
	if wait := f.retryAfter(throttleKey("alice", "192.0.2.1"), now); wait != 0 {
		t.Fatalf("success did not clear the key: retryAfter = %v", wait)
	}
}
