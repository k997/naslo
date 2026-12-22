package files

// accept_test.go — 全链路验收:Submit → operation runner 派发 → 逐 item
// 证据落终态 → 盘上真实效果;删除按 DANGEROUS 走"确认门";幂等键重放落
// 同一 operation;占用栅栏(occupancy fence)让与在途批路径相交的新操作
// 被 typed 拒绝。

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

func acceptFixture(t *testing.T) (*Service, *operation.Runner, *filesFixture) {
	t.Helper()
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	svc, err := NewService(db, Config{Roots: mapRootResolver{testRootID: root}, YieldWindow: DefaultYieldWindow, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{}})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	r := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(r); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	f := &filesFixture{t: t, svc: svc, root: root, staging: filepath.Join(root, stagingNamespace)}
	// The view's destination directories exist before any batch is booked.
	f.mkdirRel(t, "out")
	return svc, r, f
}

// waitTerminal polls the runner until the operation reaches a terminal
// state; succeeded returns the decoded result, anything else fails.
func waitTerminal(t *testing.T, r *operation.Runner, id string) Result {
	t.Helper()
	ctx := t.Context()
	deadline := time.Now().Add(15 * time.Second)
	for {
		op, err := r.Get(ctx, id)
		if err != nil {
			t.Fatalf("get operation %s: %v", id, err)
		}
		switch op.State {
		case operation.StateSucceeded:
			var res Result
			if err := json.Unmarshal(op.Result, &res); err != nil {
				t.Fatalf("decode result of %s: %v (raw %s)", id, err, op.Result)
			}
			return res
		case operation.StateFailed, operation.StateCancelled, operation.StateInterrupted:
			t.Fatalf("operation %s settled %s (message %q), want succeeded", id, op.State, op.ErrorMessage)
		}
		if time.Now().After(deadline) {
			t.Fatalf("operation %s still %s after 15s", id, op.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestEndToEndCopyMoveDelete(t *testing.T) {
	svc, r, f := acceptFixture(t)
	if err := r.Start(t.Context()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	defer r.Stop(t.Context())
	ctx := t.Context()

	// COPY: two items, submitted through the runner pipeline. The
	// destinations' parent directories must exist in the view (the executor
	// publishes into a prepared destination tree; it never invents parents).
	f.writeRel(t, "in/a.bin", "alpha")
	f.writeRel(t, "in/b.bin", "beta")
	f.mkdirRel(t, "out")
	copyOp, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "in/a.bin", Dst: "out/a.bin"}, {Src: "in/b.bin", Dst: "out/b.bin"}},
	})
	if err != nil {
		t.Fatalf("submit copy: %v", err)
	}
	res := waitTerminal(t, r, copyOp.ID)
	if res.Done != 2 || res.Failed != 0 || res.Unresolved != 0 || res.Pending != 0 {
		t.Fatalf("copy result = %+v, want 2 done", res)
	}
	if got := f.readRel(t, "out/a.bin"); got != "alpha" {
		t.Fatalf("copied content = %q, want alpha", got)
	}
	if !f.existsRel("in/a.bin") || !f.existsRel("in/b.bin") {
		t.Fatal("copy must leave sources in place")
	}
	// The evidence column records the business facts.
	items, err := svc.Ledger().Items(ctx, res.BatchUID)
	if err != nil {
		t.Fatalf("ledger items: %v", err)
	}
	for _, it := range items {
		if it.State != StateDone {
			t.Fatalf("ledger item %d state = %s, want DONE", it.Seq, it.State)
		}
	}

	// MOVE on the same filesystem: source ends up gone, destination present.
	f.writeRel(t, "work/m.bin", "gamma")
	f.mkdirRel(t, "moved")
	moveOp, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindMove, Principal: "alice",
		Items: []Item{{Src: "work/m.bin", Dst: "moved/m.bin"}},
	})
	if err != nil {
		t.Fatalf("submit move: %v", err)
	}
	mres := waitTerminal(t, r, moveOp.ID)
	if mres.Done != 1 || mres.Failed != 0 || mres.Unresolved != 0 {
		t.Fatalf("move result = %+v, want 1 done", mres)
	}
	if f.existsRel("work/m.bin") {
		t.Fatal("move completed but the source still exists")
	}
	if got := f.readRel(t, "moved/m.bin"); got != "gamma" {
		t.Fatalf("moved content = %q, want gamma", got)
	}

	// DELETE is DANGEROUS: the batch parks queued with confirmation PENDING
	// and must NOT execute before the user confirms.
	f.writeRel(t, "trashme/d.bin", "delta")
	delOp, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, Kind: KindDelete, Principal: "alice",
		Items: []Item{{Src: "trashme/d.bin"}},
	})
	if err != nil {
		t.Fatalf("submit delete: %v", err)
	}
	if delOp.Danger != operation.DangerDangerous || delOp.Confirm != operation.ConfirmPending {
		t.Fatalf("delete op danger/confirm = %s/%s, want DANGEROUS/PENDING", delOp.Danger, delOp.Confirm)
	}
	// 确定性确认门屏障(naslo-8fft1):200ms 时窗改为机制证据——在
	// DANGEROUS delete 之后提交一发 NORMAL copy probe 并等它终态。probe
	// 终态证明完整 claim 轮次已发生;取件按 created_at 先老后新,更老的
	// PENDING delete 行被取件排除是 probe 能被取走的唯一解释。门回归
	//(PENDING 可派发)时更老的 delete 行先被取走,下面的 queued/PENDING
	// 断言即红。前提(delete 严格早于 probe)显式钉死,退化同刻即红。
	f.writeRel(t, "elsewhere/p.bin", "probe")
	probeOp, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "elsewhere/p.bin", Dst: "out/p.bin"}},
	})
	if err != nil {
		t.Fatalf("submit probe copy: %v", err)
	}
	if delOp.CreatedAt >= probeOp.CreatedAt {
		t.Fatalf("delete op created_at %q not strictly before probe %q — claim-order precondition degenerated", delOp.CreatedAt, probeOp.CreatedAt)
	}
	waitTerminal(t, r, probeOp.ID)
	if !f.existsRel("trashme/d.bin") {
		t.Fatal("delete executed before confirmation (confirmation gate broken)")
	}
	if op, err := r.Get(ctx, delOp.ID); err != nil {
		t.Fatalf("get delete op: %v", err)
	} else if op.State != operation.StateQueued || op.Confirm != operation.ConfirmPending {
		t.Fatalf("unconfirmed delete = %s/%s after a completed claim round, want queued/PENDING", op.State, op.Confirm)
	}
	if _, err := r.Confirm(ctx, delOp.ID); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	dres := waitTerminal(t, r, delOp.ID)
	if dres.Done != 1 {
		t.Fatalf("delete result = %+v, want 1 done", dres)
	}
	if f.existsRel("trashme/d.bin") {
		t.Fatal("confirmed delete succeeded but the file still exists")
	}
}

func TestSubmitIdempotency(t *testing.T) {
	svc, r, f := acceptFixture(t)
	ctx := t.Context()
	f.writeRel(t, "in/x.bin", "x")

	req := BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice", IdempotencyKey: "accept-key-1",
		Items: []Item{{Src: "in/x.bin", Dst: "out/x.bin"}},
	}
	first, err := svc.Submit(ctx, req)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	// Same key + same request: replay lands on the same operation, no
	// second batch, no second evidence set.
	again, err := svc.Submit(ctx, req)
	if err != nil {
		t.Fatalf("replay submit: %v", err)
	}
	if again.ID != first.ID {
		t.Fatalf("replay produced operation %s, want the same %s", again.ID, first.ID)
	}
	// Same key + different items: typed refusal, never a silent second op.
	_, err = svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice", IdempotencyKey: "accept-key-1",
		Items: []Item{{Src: "in/x.bin", Dst: "other/x.bin"}},
	})
	if !errs.Is(err, errs.CodeIdempotencyKeyReused) {
		t.Fatalf("reuse-with-different-items err = %v, want IDEMPOTENCY_KEY_REUSED", err)
	}
	if err := r.Start(ctx); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	defer r.Stop(ctx)
	res := waitTerminal(t, r, first.ID)
	if res.Total != 1 || res.Done != 1 {
		t.Fatalf("result = %+v, want 1 item done (exactly once)", res)
	}
	items, err := svc.Ledger().Items(ctx, res.BatchUID)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("ledger has %d rows, want exactly 1 (replay must not duplicate evidence)", len(items))
	}
}

func TestOccupancyFenceBlocksOverlappingBatch(t *testing.T) {
	svc, _, f := acceptFixture(t)
	ctx := t.Context()
	f.writeRel(t, "work/x.bin", "x")

	// A (unconfirmed) delete parks queued on files/path/work/x.bin…
	delOp, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, Kind: KindDelete, Principal: "alice",
		Items: []Item{{Src: "work/x.bin"}},
	})
	if err != nil {
		t.Fatalf("submit delete: %v", err)
	}
	// …so any new operation whose paths overlap the held domain is refused
	// with a typed OPERATION_IN_PROGRESS naming the blocker — never silently
	// queued behind it (lessons/operations.md §3 占用栅栏).
	_, err = svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "work/x.bin", Dst: "out/x.bin"}},
	})
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("overlapping submit err = %v, want OPERATION_IN_PROGRESS", err)
	}
	if delOp.State != operation.StateQueued {
		t.Fatalf("blocker op state = %s, want queued", delOp.State)
	}
	// Disjoint paths are unaffected by the fence.
	f.writeRel(t, "elsewhere/y.bin", "y")
	if _, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "elsewhere/y.bin", Dst: "out/y.bin"}},
	}); err != nil {
		t.Fatalf("disjoint submit err = %v, want accepted", err)
	}
}

// TestUnregisteredServiceRefusesSubmit guards the wiring shape: a service
// with no runner cannot accept batches (受理 requires the framework side).
func TestUnregisteredServiceRefusesSubmit(t *testing.T) {
	db := testutil.OpenControlClone(t)
	svc, err := NewService(db, Config{Roots: mapRootResolver{testRootID: t.TempDir()}, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{}})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	_, err = svc.Submit(context.Background(), BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "a", Dst: "b"}},
	})
	if err == nil {
		t.Fatal("submit on unregistered service succeeded, want refusal")
	}
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want INTERNAL wiring refusal", err)
	}
}
