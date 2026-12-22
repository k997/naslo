package operation

// cancel_stop_overlap_test.go — 取消请求与 runner 停机重叠时的终态纪律
// (naslo-f1zhx 腿②)。
//
// architecture.md §9:「只有能够确认尚未派发、已停止或到达安全停止点时才
// 结算 cancelled…停止执行不等于副作用已知,效果仍不明时保留 interrupted
// 和必要占用;不能因取消请求、重启或超时直接解除这种占用」。
//
// 修前形状:execute 的终态分支 cancelRequested 先于「runner stopped while
// handler was in flight → interrupted」——用户取消与进程停机重叠时,handler
// 是被停机取消放回来的、效果未证,却落 cancelled(终态、释放占用)。
// 本测试把 handler 的返回钉在两个事实都已成立之后,断言终态是 interrupted。

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestCancelThenStopLandsInterrupted(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	inside := make(chan struct{})
	release := make(chan struct{})
	r.Register("copy", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		close(inside)
		// 取消与停机都会取消本 ctx——handler 分不清是哪一个放它出来的;
		// 测试用 release 把「返回」钉在两个事实都已成立之后。
		<-release
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	op, err := r.Submit(ctx, New{Kind: "copy", Target: "pool-cancel-stop-overlap", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	<-inside // handler is inside the run
	waitForState(t, r, op.ID, StateRunning)

	if _, err := r.Cancel(ctx, op.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	stopped := make(chan struct{})
	go func() {
		r.Stop(ctx)
		close(stopped)
	}()
	// 停机已开始(runCtx 已取消)才放 handler 返回。
	deadline := time.Now().Add(8 * time.Second)
	for r.runCtx.Err() == nil {
		if time.Now().After(deadline) {
			t.Fatal("Stop did not cancel the runner ctx")
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	<-stopped

	// interrupted 在本框架是非终态(boot 清点重新接手、占用保留),所以直接
	// 读行而不是等终态。
	final, err := r.Get(ctx, op.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if final.State != StateInterrupted {
		t.Fatalf("state after a cancel×stop overlap = %s (%q), want interrupted — the handler was released by shutdown, its effect is unproven", final.State, final.ErrorMessage)
	}
	if final.ErrorMessage != "runner stopped while handler was in flight; effect cannot be proven, result unknown" {
		t.Fatalf("note = %q, want the shutdown-in-flight note", final.ErrorMessage)
	}
}
