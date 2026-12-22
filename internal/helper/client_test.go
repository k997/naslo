package helper

// 客户端回归（验收：错误体带 decision / EPIPE drain）：拒绝跨 wire 重建
// 为 typed 错误（errs.Is 存活、decision 可取）、id 回显校验、写失败时
// 排队拒绝帧的 drain 解码。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func TestClientCallRoundTrip(t *testing.T) {
	srv, env := newTestServer(t, nil)
	cl := NewClient(srv.SocketPath())
	emptyTarget := filepath.Join(env.Dir, "client-target")
	if err := os.MkdirAll(emptyTarget, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("happy path returns the raw result", func(t *testing.T) {
		env.Runner.inv = Invocation{}
		// mount.add 效应后有 mountinfo 读回腿（naslo-yp2s）：门读表时目标
		// 必须尚未挂载，假 mount(8) 退出 0 后必须已挂载——两相位假表。
		before := "1 0 254:0 / / rw - btrfs /dev/root rw\n"
		after := fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 254:1 / %s rw - ext4 /dev/sdb1 rw\n", mountinfoEscape(emptyTarget))
		restoreTableAlternating(t, before, after)
		raw, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/ata-x", Target: emptyTarget, FSType: "ext4", Options: []string{"rw"},
		})
		if err != nil {
			t.Fatalf("Call: %v", err)
		}
		var result struct{}
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("result %s is not the {} envelope: %v", raw, err)
		}
	})

	t.Run("gate refusal rebuilds typed with decision", func(t *testing.T) {
		holder := filepath.Join(env.Dir, "holder")
		if err := os.MkdirAll(holder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(holder, "placeholder"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/ata-x", Target: holder,
		})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
		}
		if decision, ok := decisionOf(err); !ok || decision != DecisionGateRefused {
			t.Fatalf("decision = (%q, %v), want %s", decision, ok, DecisionGateRefused)
		}
	})

	t.Run("unknown action rebuilds typed", func(t *testing.T) {
		_, err := cl.Call(context.Background(), "reboot.system", struct{}{})
		if !errs.Is(err, CodeActionUnknown) {
			t.Fatalf("err = %v, want errs.Is(%s)", err, CodeActionUnknown)
		}
	})

	t.Run("empty action refused locally", func(t *testing.T) {
		if _, err := cl.Call(context.Background(), "", struct{}{}); err == nil {
			t.Fatalf("empty action accepted client-side")
		}
	})
}

func TestClientDrainsQueuedRefusalOnWriteFailure(t *testing.T) {
	// 身份门在 accept 即拒绝：写可能输给对端关闭（EPIPE）——drain 必须
	// 把排队的拒绝解成 typed 决策，而不是抛传输错误。两种时序（写成功
	// 读到拒绝 / 写失败 drain 到拒绝）必须收敛到同一答案。
	srv, _ := newTestServer(t, func(c *ServerConfig) {
		c.AllowUIDs = []int{os.Getuid() + 1}
	})
	cl := NewClient(srv.SocketPath())
	for i := 0; i < 5; i++ {
		_, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/ata-x", Target: "/mnt/x",
		})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperIdentityRefused {
			t.Fatalf("attempt %d: err = %v, want %s (the refusal must survive both write races)", i+1, err, CodeHelperIdentityRefused)
		}
		if decision, ok := decisionOf(err); !ok || decision != DecisionIdentityRefused {
			t.Fatalf("attempt %d: decision = (%q, %v)", i+1, decision, ok)
		}
	}
}

func TestClientRejectsCorrelationMismatch(t *testing.T) {
	// 响应必须回显请求 id；错配是协议破坏，不是数据。服务端从构造上
	// 总是回显——裸读钉下这个事实（拒绝体也回显 id）。
	srv, _ := newTestServer(t, nil)
	conn := dialRaw(t, srv)
	request := `{"v":1,"id":"right","action":"definitely.unknown","payload":{}}`
	rawFrame(t, conn, request)
	raw, ok := readResp(t, conn)
	if !ok {
		t.Fatal("no answer")
	}
	if !strings.Contains(string(raw), `"id":"right"`) {
		t.Fatalf("refusal must echo the request id verbatim: %s", raw)
	}
}

func TestRefusalErrorRebuildsDetailsDeterministically(t *testing.T) {
	body := &ErrorBody{
		Code:     CodeHelperGateRefused,
		Message:  "gate says no",
		Decision: DecisionGateRefused,
		Details:  map[string]string{"reason": ReasonTargetShadowsContent},
	}
	err := refusalError(body)
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want a typed error", err)
	}
	if e.Details["reason"] != ReasonTargetShadowsContent || e.Details["decision"] != DecisionGateRefused {
		t.Fatalf("details = %v, want reason+decision", e.Details)
	}
	// 重建是幂等的：details 里原有的 decision 不被覆盖成双份。
	withDecision := &ErrorBody{Code: CodeHelperGateRefused, Message: "m", Decision: DecisionGateRefused,
		Details: map[string]string{"decision": DecisionGateRefused}}
	err2 := refusalError(withDecision)
	var e2 *errs.Error
	if !errors.As(err2, &e2) || len(e2.Details) != 1 {
		t.Fatalf("rebuild duplicated details: %v", e2.Details)
	}
}

func TestDecisionOfNonTypedError(t *testing.T) {
	if _, ok := decisionOf(errors.New("plain")); ok {
		t.Fatalf("a plain error must not carry a decision")
	}
}
