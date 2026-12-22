package smb

// naslo-qq3k 验收钉测(用户裁决:运行时验证不成立不得结算 serving,
// 不得发布新确认基线)。红先于修:本文件两条钉测(验收①④)先写先红,
// FAIL 输出逐字存档于票面简报;修复与红测同进 commit(docs/lessons/
// testing.md)。
//
//	① reload ACK + ICMP + testparm + 管理片段摘要全成功,但 SMB 端口无
//	   listener → 不得结算 StateServing(真 NEGOTIATE 探测打真闭合端口,
//	   ECONNREFUSED = 确证负);
//	④ TCP listener 单独不构成 SMB served 证据(真回显监听者:应答原样
//	   返回探测请求,缺 server-to-redirect 方向位 → NotServed)。
//
// 两条钉测的共同形状:其余腿(观察三链/reload ACK)脚本全正,唯独协议
// 轴接生产实现 Negotiate——红的原因必须是「结算无视运行时协议证据」。

import (
	"context"
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"testing"
)

// closedPort binds and closes a listener to claim a genuinely closed
// 127.0.0.1 port (the ECONNREFUSED target of the negative probe).
func closedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

// echoListener is the acceptance-④ fixture: a real TCP listener that is a
// listener in every socket sense, but speaks no SMB — it echoes every byte
// it receives back to the peer.
func echoListener(t *testing.T) (port int, stop func()) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				_, _ = io.Copy(c, c)
				_ = c.Close()
			}(conn)
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, func() { _ = l.Close(); <-done }
}

// TestApplyAllFileEvidencePositiveButNoSMBListenerIsNotServing is
// acceptance ①: reload ACK, ICMP, testparm and the managed-fragment digest
// all read positive while the SMB port has no listener. The real NEGOTIATE
// probe reports NotServed, and the apply must not settle StateServing.
func TestApplyAllFileEvidencePositiveButNoSMBListenerIsNotServing(t *testing.T) {
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		return positiveObservation(), nil
	})
	// 协议轴换生产实现,打真闭合端口:验收①的场景是真实的(不是脚本
	// 断言脚本)。
	c.negotiate = Negotiate
	spec := testSpec(t)
	spec.Port = closedPort(t)
	if err := os.WriteFile(spec.ConfigPath, []byte("previous bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), digestOf("previous bytes"), nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State == StateServing {
		t.Fatalf("state = %q: an apply without an SMB listener on the wire must never settle serving (detail %q)", receipt.State, receipt.Detail)
	}
	if receipt.Protocol.Outcome != ProtocolNotServed {
		t.Fatalf("protocol probe = %q (%s), want NotServed against a genuinely closed port", receipt.Protocol.Outcome, receipt.Protocol.Detail)
	}
}

// TestApplyTCPListenerAloneIsNotSMBServedEvidence is acceptance ④: a real
// TCP listener accepting connections is not SMB. The echo listener answers
// the negotiate with our own request bytes; the MS-SMB2 server-to-redirect
// direction flag is absent, so the real probe must classify NotServed — and
// the apply must not settle StateServing on a port that "has a listener".
func TestApplyTCPListenerAloneIsNotSMBServedEvidence(t *testing.T) {
	port, stop := echoListener(t)
	defer stop()
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		return positiveObservation(), nil
	})
	c.negotiate = Negotiate
	spec := testSpec(t)
	spec.Port = port
	if err := os.WriteFile(spec.ConfigPath, []byte("previous bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), digestOf("previous bytes"), nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State == StateServing {
		t.Fatalf("state = %q: a bare TCP listener must never settle serving (detail %q)", receipt.State, receipt.Detail)
	}
	if receipt.Protocol.Outcome != ProtocolNotServed {
		t.Fatalf("protocol probe = %q (%s), want NotServed: a listener that echoes is not an SMB server", receipt.Protocol.Outcome, receipt.Protocol.Detail)
	}
	if !strings.Contains(receipt.Protocol.Detail, "server-to-redirect") {
		t.Fatalf("the echo must be identified by its missing direction flag, got %q", receipt.Protocol.Detail)
	}
}

// --- 结算词各臂(裁决词汇与 §5.2 对齐;smbcontrol/观察轴沿用脚本) ----------

// applyWithScripted is the shared harness for the settlement-arm nails: all
// reload/observation legs scripted positive, the two runtime-verification
// seams scripted per-test.
func applyWithScripted(t *testing.T, spec Spec, negotiate func(ctx context.Context, address string, port int) (ProtocolResult, error), probe func(ctx context.Context, spec Spec, in RenderInput, creds *AccessCredentials) AccessResult, creds *AccessCredentials) ApplyReceipt {
	t.Helper()
	run := newScriptedRun()
	c := newScriptedControl(run, func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
		return positiveObservation(), nil
	})
	c.negotiate = negotiate
	c.probeShares = probe
	receipt, err := c.Apply(context.Background(), spec, canonicalInput(), "", creds)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return receipt
}

// TestApplyMissingCredentialsStillSettlesServiceNormal is acceptance ③:
// access validation is optional, so missing credentials cannot block the
// no-credential service verdict after the protocol axis served.
func TestApplyMissingCredentialsStillSettlesServiceNormal(t *testing.T) {
	spec := testSpec(t)
	probeCalled := false
	receipt := applyWithScripted(t, spec,
		func(ctx context.Context, address string, port int) (ProtocolResult, error) {
			return ProtocolResult{Outcome: ProtocolServed, Detail: "scripted"}, nil
		},
		func(ctx context.Context, spec Spec, in RenderInput, creds *AccessCredentials) AccessResult {
			probeCalled = true
			return AccessResult{Outcome: AccessUnknown, Detail: "no credentials"}
		},
		nil)
	if receipt.State != StateServing || receipt.Status != ApplyStatusServiceNormal ||
		receipt.Access.Outcome != AccessNotRequested || probeCalled {
		goroutines := make([]byte, 1<<20)
		n := runtime.Stack(goroutines, true)
		t.Fatalf("FAIL: no-credential L1-L3 result = state %q status %q access %q, optional access probe called=%v; want service-normal with L4 not requested\ngoroutine dump:\n%s", receipt.State, receipt.Status, receipt.Access.Outcome, probeCalled, goroutines[:n])
	}
}

func TestProbeEmptyDeclaredFaceIsNotRequestedWithoutCredentials(t *testing.T) {
	result := probeShares(context.Background(), testSpec(t), RenderInput{}, nil)
	if result.Outcome != AccessNotRequested {
		t.Fatalf("empty declared face = %+v, want NotRequested because there is no share access diagnostic to exercise", result)
	}
}

// TestApplyProtocolNotServedIsProvablyDead: reload ACK + 三链全正,但协议
// 探测确证负(如无监听者)→ provably-dead(变更确证未在协议面生效)。
func TestApplyProtocolNotServedIsProvablyDead(t *testing.T) {
	spec := testSpec(t)
	receipt := applyWithScripted(t, spec,
		func(ctx context.Context, address string, port int) (ProtocolResult, error) {
			return ProtocolResult{Outcome: ProtocolNotServed, Detail: "connection refused (no listener)"}, nil
		},
		func(ctx context.Context, spec Spec, in RenderInput, creds *AccessCredentials) AccessResult {
			t.Fatal("the access probe must not run when the protocol axis is negatively proven")
			return AccessResult{}
		},
		&AccessCredentials{Username: "u", Password: []byte("p")})
	if receipt.State != StateProvablyDead || receipt.Status != ApplyStatusServiceVerificationFailed {
		t.Fatalf("state/status = %q/%q, want provably-dead/service-verification-failed (detail %q)", receipt.State, receipt.Status, receipt.Detail)
	}
	if !strings.Contains(receipt.Detail, "not in effect on the wire") {
		t.Fatalf("the receipt must carry the wire-level cause: %q", receipt.Detail)
	}
}

// TestApplyProtocolUnknownSettlesPending:协议探测不决(沉默/截断)→
// unknown(待验证);访问探测不得运行(证据轴按序短路)。
func TestApplyProtocolUnknownSettlesPending(t *testing.T) {
	spec := testSpec(t)
	receipt := applyWithScripted(t, spec,
		func(ctx context.Context, address string, port int) (ProtocolResult, error) {
			return ProtocolResult{Outcome: ProtocolUnknown, Detail: "no negotiate answer within the budget"}, nil
		},
		func(ctx context.Context, spec Spec, in RenderInput, creds *AccessCredentials) AccessResult {
			t.Fatal("the access probe must not run when the protocol axis could not decide")
			return AccessResult{}
		},
		&AccessCredentials{Username: "u", Password: []byte("p")})
	if receipt.State != StateUnknown || receipt.Status != ApplyStatusVerificationIncomplete {
		t.Fatalf("state/status = %q/%q, want unknown/verification-incomplete", receipt.State, receipt.Status)
	}
}

// TestApplyAccessNotVerifiedDoesNotDowngradeService:协议 Served 后,可选
// share 访问诊断即使确证失败也不能改变 L1-L3 服务结论。
func TestApplyAccessNotVerifiedDoesNotDowngradeService(t *testing.T) {
	spec := testSpec(t)
	receipt := applyWithScripted(t, spec,
		func(ctx context.Context, address string, port int) (ProtocolResult, error) {
			return ProtocolResult{Outcome: ProtocolServed, Detail: "scripted"}, nil
		},
		func(ctx context.Context, spec Spec, in RenderInput, creds *AccessCredentials) AccessResult {
			return AccessResult{Outcome: AccessNotVerified, Detail: "an enabled declared share refused a listing"}
		},
		&AccessCredentials{Username: "u", Password: []byte("p")})
	if receipt.State != StateServing || receipt.Status != ApplyStatusServiceNormal ||
		receipt.Access.Outcome != AccessNotVerified {
		t.Fatalf("state/status/access = %q/%q/%q, want serving/service-normal/NotVerified (detail %q)", receipt.State, receipt.Status, receipt.Access.Outcome, receipt.Detail)
	}
}

func TestApplyAccessUnknownDoesNotDowngradeService(t *testing.T) {
	spec := testSpec(t)
	receipt := applyWithScripted(t, spec,
		func(ctx context.Context, address string, port int) (ProtocolResult, error) {
			return ProtocolResult{Outcome: ProtocolServed, Detail: "scripted"}, nil
		},
		func(ctx context.Context, spec Spec, in RenderInput, creds *AccessCredentials) AccessResult {
			return AccessResult{Outcome: AccessUnknown, Detail: "verification credentials were rejected"}
		},
		&AccessCredentials{Username: "u", Password: []byte("p")})
	if receipt.State != StateServing || receipt.Status != ApplyStatusServiceNormal ||
		receipt.Access.Outcome != AccessUnknown {
		t.Fatalf("state/status/access = %q/%q/%q, want serving/service-normal/Unknown (detail %q)", receipt.State, receipt.Status, receipt.Access.Outcome, receipt.Detail)
	}
}

// TestApplyBothRuntimeProofsSettleServing:双证齐(协议 Served + 访问面
// Verified)→ serving——这是裁决下 serving 的唯一入口。
func TestApplyBothRuntimeProofsSettleServing(t *testing.T) {
	spec := testSpec(t)
	receipt := applyWithScripted(t, spec,
		func(ctx context.Context, address string, port int) (ProtocolResult, error) {
			return ProtocolResult{Outcome: ProtocolServed, Detail: "negotiated 0x0302"}, nil
		},
		func(ctx context.Context, spec Spec, in RenderInput, creds *AccessCredentials) AccessResult {
			return AccessResult{Outcome: AccessVerified, Detail: "declared face verified"}
		},
		&AccessCredentials{Username: "u", Password: []byte("p")})
	if receipt.State != StateServing || receipt.Status != ApplyStatusAccessVerified {
		t.Fatalf("state/status = %q/%q, want serving/access-verified when protocol and access are both runtime-verified (detail %q)", receipt.State, receipt.Status, receipt.Detail)
	}
}
