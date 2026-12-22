package protection

// viewlease_cancel_test.go — naslo-650p:释放腿的引擎调用与结算写不得
// 随运行 ctx 取消而中途夭折。operation runner 的 Cancel 会取消 handler
// ctx;真实引擎在已死 ctx 上 spawn 即败(context.Canceled 属瞬态条件),
// 而 releaseLeasedView 的 default 分支会把一切非 ErrUncertain 错误钉成
// 终态 RESIDUAL——取消路径的临时快照永久泄漏且账本声称已结清。
// 修复:结算核用 context.WithoutCancel 收口(与 sealInterrupted 同款)。

import (
	"context"
	"testing"
)

// cancelledCtxReleaser 建模真实引擎形状:ctx 已死则 spawn 即败,ctx 活着
// 则释放成功并证实缺席(端口契约的幂等腿)。
type cancelledCtxReleaser struct{ liveCalls int }

func (r *cancelledCtxReleaser) ReleaseSnapshot(ctx context.Context, spaceUID, snapshotName string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.liveCalls++
	return nil
}

func TestReleaseSettlesOnCancelledRunContext(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	lease, err := OpenViewLease(ctx, f.db, "op-cancel-1", "runkey-1", "spc-1", "snap-cancel-1")
	if err != nil {
		t.Fatalf("open lease: %v", err)
	}
	releaser := &cancelledCtxReleaser{}

	// 运行 ctx 已被取消(handler 取消路径的确定性形状)。
	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	outcome, _ := f.svc.releaseLeasedView(cancelled, releaser, "spc-1", "snap-cancel-1", lease.UID)
	if outcome != ViewLeaseReleased {
		t.Fatalf("outcome on cancelled run ctx = %q, want RELEASED (release must not die with the run)", outcome)
	}
	if releaser.liveCalls != 1 {
		t.Fatalf("release engine calls on live ctx = %d, want 1", releaser.liveCalls)
	}
	settled, found, err := GetViewLease(ctx, f.db, lease.UID)
	if err != nil || !found {
		t.Fatalf("lease readback: found=%v err=%v", found, err)
	}
	if settled.State != ViewLeaseReleased {
		t.Fatalf("lease state = %q, want RELEASED", settled.State)
	}
}
