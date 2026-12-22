package network

// HelperRollbackScheduler 的撤销语义钉测(naslo-dz8.2):stop 的观察终
// 态 + query 结算——exit 0 = 定时器在册且已停(wasPending=true);非零
// (「not loaded」观察终态)后 query 不在 pending = 本就不在
// (wasPending=false);撤销后 query 仍 pending = 撤销真失败(typed)。

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// fakeRollbackCaller 是 ActionCaller 的假件:cancel 回放可配置结局,
// query 回放可配置的定时器状态,schedule 捕获 payload 做词表门镜面。
type fakeRollbackCaller struct {
	cancelErr     error
	queryState    helper.RollbackTimerState
	calls         []string
	scheduleSaw   helper.RollbackSchedulePayload
	scheduleError error
}

func (c *fakeRollbackCaller) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	c.calls = append(c.calls, action)
	if action == helper.ActionRollbackCancel {
		return nil, c.cancelErr
	}
	if action == helper.ActionRollbackQuery {
		raw, _ := json.Marshal(c.queryState)
		return raw, nil
	}
	if action == helper.ActionRollbackSchedule {
		if p, ok := payload.(helper.RollbackSchedulePayload); ok {
			c.scheduleSaw = p
		}
		if c.scheduleError != nil {
			return nil, c.scheduleError
		}
		return nil, nil // systemd-run 成功终态(exit 0 不是「已登记」的证据)
	}
	return nil, errs.E(errs.CodeInternal, "unexpected action "+action)
}

func TestHelperRollbackCancelSemantics(t *testing.T) {
	ctx := context.Background()

	t.Run("successful stop answers wasPending", func(t *testing.T) {
		caller := &fakeRollbackCaller{
			cancelErr:  nil, // stop exit 0:单元在册且已停
			queryState: helper.RollbackTimerState{Pending: false, LoadState: "not-found"},
		}
		s, err := NewHelperRollbackScheduler(caller, "/rb")
		if err != nil {
			t.Fatalf("scheduler: %v", err)
		}
		wasPending, err := s.Cancel(ctx, rollbackTestDigest64)
		if err != nil || !wasPending {
			t.Fatalf("cancel = (%v, %v), want (true, nil)", wasPending, err)
		}
	})

	t.Run("already-gone timer answers not-pending without error", func(t *testing.T) {
		caller := &fakeRollbackCaller{
			// 「not loaded」是 stop 的观察失败终态(INVOCATION_FAILED),
			// 不是文本:分类靠随后的 query。
			cancelErr:  errs.E(helper.CodeInvocationFailed, "not loaded"),
			queryState: helper.RollbackTimerState{Pending: false, LoadState: "not-found"},
		}
		s, _ := NewHelperRollbackScheduler(caller, "/rb")
		wasPending, err := s.Cancel(ctx, rollbackTestDigest64)
		if err != nil || wasPending {
			t.Fatalf("cancel = (%v, %v), want (false, nil)", wasPending, err)
		}
	})

	t.Run("still pending after cancel is a typed failure", func(t *testing.T) {
		caller := &fakeRollbackCaller{
			cancelErr:  errs.E(helper.CodeInvocationFailed, "job cancelled"),
			queryState: helper.RollbackTimerState{Pending: true, LoadState: "loaded", SubState: "waiting"},
		}
		s, _ := NewHelperRollbackScheduler(caller, "/rb")
		wasPending, err := s.Cancel(ctx, rollbackTestDigest64)
		if !wasPending || err == nil {
			t.Fatalf("cancel = (%v, %v), want (true, typed failure)", wasPending, err)
		}
		wantCode(t, err, CodeApplyBlocked, ReasonRollbackScheduleUnconfirmed)
	})

	t.Run("unreachable helper is dependency-blocked", func(t *testing.T) {
		caller := &fakeRollbackCaller{cancelErr: &net.OpError{Op: "dial", Net: "unix", Err: errors.New("refused")}}
		s, _ := NewHelperRollbackScheduler(caller, "/rb")
		_, err := s.Cancel(ctx, rollbackTestDigest64)
		wantCode(t, err, errs.CodeDependencyBlocked, ReasonHelperUnreachable)
	})
}

// TestHelperRollbackScheduleVerifiesPending:登记后的复核——query 不是
// pending = 登记没被证明,typed 拒绝(写后必观察,systemd-run exit 0
// 不是证据)。呼叫序(naslo-ktgq 后):schedule(携带脚本内容)→ query
// (复核)——nasd 侧不再有 file.write 腿。
func TestHelperRollbackScheduleVerifiesPending(t *testing.T) {
	caller := &fakeRollbackCaller{queryState: helper.RollbackTimerState{Pending: false, LoadState: "not-found"}}
	s, _ := NewHelperRollbackScheduler(caller, "/rb")
	err := s.Schedule(context.Background(), rollbackTestDigest64, 45, "#!/bin/sh\n")
	if err == nil {
		t.Fatal("schedule must fail when the post-schedule query cannot prove pending")
	}
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackScheduleUnconfirmed)
	// 呼叫序:schedule → query(复核)。
	if len(caller.calls) != 2 ||
		caller.calls[0] != helper.ActionRollbackSchedule ||
		caller.calls[1] != helper.ActionRollbackQuery {
		t.Errorf("call order = %v, want schedule→query", caller.calls)
	}
	// 脚本内容进 payload(helper 侧词表门的输入面)。
	if string(caller.scheduleSaw.Content) != "#!/bin/sh\n" ||
		caller.scheduleSaw.Digest != rollbackTestDigest64 || caller.scheduleSaw.DelaySeconds != 45 {
		t.Errorf("schedule payload = %+v, want content/digest/delay carried", caller.scheduleSaw)
	}
}

const rollbackTestDigest64 = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
