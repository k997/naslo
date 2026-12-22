//go:build linux

package files

// cancel_settlement_test.go — 批操作被取消时的落定纪律(naslo-f1zhx 腿①)。
// architecture.md §9:「只有能够确认尚未派发、已停止或到达安全停止点时才
// 结算 cancelled…不能因取消请求、重启或超时直接解除这种占用」。
//
// 修前形状:批 item 的 publish 不受 ctx 约束,落地之后的账本 CAS 却绑定
// handler ctx——用户取消恰落在 publish 与 CAS 之间时,CAS 因 ctx 取消而
// 失败,行停在 STAGED、目的文件已落地;RedriveBatch 在边界裸返 ctx.Err(),
// 操作落终态 cancelled 无人再驱动(USER 层配额记账只在 DONE 发生,永久
// 少记)。本文件把取消钉在 AfterPublish 缝上,断言:
//   - 落地的效果必须被结算成事实(行 DONE),不因取消而丢失;
//   - 已落地条目的配额记账照发生,且用的是活 ctx;
//   - 取消后不再起跑新 item(未起跑的行保持 PENDING,不被已取消的 ctx
//     判成 FAILED/IO_ERROR);
//   - 效果已落地而行仍停在中间态(CAS 输给了并发写方)时,取消退出不得
//     落 cancelled——归 errUnresolved(操作 interrupted,留给重新观察)。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// recordingLedgerGate 是 USER 层记账缝的替身:记录每一笔记账与其 ctx 的
// 存活事实(已落地条目的记账不得因取消而丢失或拿死 ctx 去写)。
type recordingLedgerGate struct {
	mu      sync.Mutex
	booked  []QuotaWrite
	deadCtx int
}

func (g *recordingLedgerGate) EvaluateWrite(context.Context, QuotaWrite) error { return nil }
func (g *recordingLedgerGate) RecordWriteUsage(context.Context, QuotaWrite)    {}
func (g *recordingLedgerGate) BookWriteFaceUsage(ctx context.Context, w QuotaWrite) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if ctx.Err() != nil {
		g.deadCtx++
	}
	g.booked = append(g.booked, w)
}

// TestBatchCancelAfterPublishSettlesLandedEffect:取消落在 publish 之后、
// 账本 CAS 之前——落地的发布必须照常结算(DONE)、照常记账,操作以已观察
// 到的取消收尾且携带真实事实。
func TestBatchCancelAfterPublishSettlesLandedEffect(t *testing.T) {
	gate := &recordingLedgerGate{}
	restore := SwapQuotaGateForTest(gate)
	defer restore()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := newFilesFixture(t, Config{Hooks: Hooks{AfterPublish: func(string, int) { cancel() }}})
	content := "cancel-lands-after-the-publish"
	f.writeRel(t, "work/src.bin", content)
	f.mkdirRel(t, "out")
	it := item(KindCopy, "work/src.bin", "out/src.bin")
	it.SrcIdentity, it.HasSrcIdentity = f.identity(t, "work/src.bin"), true
	batch := testBatchUID()
	insertCrash(t, f, batch, it)

	res, err := f.svc.RedriveBatch(ctx, batch)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the observed cancellation", err)
	}
	if res.Done != 1 {
		t.Fatalf("result = %+v, want done=1 (the publish had landed)", res)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("item after a cancel that landed after the publish = %+v, want DONE (a landed effect is a settled fact)", items)
	}
	if got := f.readRel(t, "out/src.bin"); got != content {
		t.Fatalf("destination bytes = %q, want the published content", got)
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if len(gate.booked) != 1 || gate.deadCtx != 0 {
		t.Fatalf("USER-layer booking = %d call(s), %d with a dead ctx; want exactly one live booking of the landed copy", len(gate.booked), gate.deadCtx)
	}
}

// TestBatchCancelNeverStartsAnotherItem:取消被观察到之后,同批剩余 item
// 不再起跑——它们保持 PENDING(未起跑是事实),而不是被已取消的 ctx 判成
// FAILED/IO_ERROR,目的端零触碰。
func TestBatchCancelNeverStartsAnotherItem(t *testing.T) {
	gate := &recordingLedgerGate{}
	restore := SwapQuotaGateForTest(gate)
	defer restore()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := newFilesFixture(t, Config{Hooks: Hooks{AfterPublish: func(string, int) { cancel() }}})
	content := "first-item-lands-then-cancel"
	f.writeRel(t, "work/first.bin", content)
	f.writeRel(t, "work/second.bin", content)
	f.mkdirRel(t, "out")
	first := item(KindCopy, "work/first.bin", "out/first.bin")
	first.SrcIdentity, first.HasSrcIdentity = f.identity(t, "work/first.bin"), true
	second := item(KindCopy, "work/second.bin", "out/second.bin")
	second.Seq = 1
	second.SrcIdentity, second.HasSrcIdentity = f.identity(t, "work/second.bin"), true
	batch := testBatchUID()
	insertCrash(t, f, batch, first, second)

	if _, err := f.svc.RedriveBatch(ctx, batch); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the observed cancellation", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 2 || items[0].State != StateDone || items[1].State != StatePending {
		t.Fatalf("items after the cancel = %+v, want [DONE, PENDING] — no item starts on a cancelled ctx", items)
	}
	if items[1].ErrorCode != "" {
		t.Fatalf("the never-started item carries a verdict: code=%q reason=%q", items[1].ErrorCode, items[1].ErrorReason)
	}
	if _, err := os.Stat(filepath.Join(f.root, "out", "second.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the never-started item's destination must be absent, stat err = %v", err)
	}
}

// TestBatchCancelWithLandedEffectStuckMidFlightStaysOpen:效果已落地而行仍
// 停在中间态(结算 CAS 输给了并发写方,行被推到 DEST_DURABLE 而非 DONE)
// 时,取消退出不得落 cancelled——归 errUnresolved,操作 interrupted,占用
// 保留给重新观察;绝不把命运未知的条目封进终态。
func TestBatchCancelWithLandedEffectStuckMidFlightStaysOpen(t *testing.T) {
	gate := &recordingLedgerGate{}
	restore := SwapQuotaGateForTest(gate)
	defer restore()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := newFilesFixture(t, Config{})
	content := "publish-landed-row-left-mid-flight"
	f.writeRel(t, "work/src.bin", content)
	f.mkdirRel(t, "out")
	it := item(KindCopy, "work/src.bin", "out/src.bin")
	it.SrcIdentity, it.HasSrcIdentity = f.identity(t, "work/src.bin"), true
	batch := testBatchUID()
	insertCrash(t, f, batch, it)
	// 并发写方抢在本趟结算之前把行推到 DEST_DURABLE(本趟的
	// STAGED→DEST_DURABLE CAS 随即落空),然后取消落地。
	f.svc.cfg.Hooks.AfterPublish = func(string, int) {
		won, err := f.svc.ledger.SettleItem(t.Context(), batch, it.Seq, StateStaged, StateDestDurable, "", "", Evidence{})
		if err != nil || !won {
			t.Errorf("concurrent writer settle: won=%v err=%v", won, err)
		}
		cancel()
	}

	_, err := f.svc.RedriveBatch(ctx, batch)
	if !errors.Is(err, errUnresolved) {
		t.Fatalf("err = %v, want errUnresolved — a landed effect whose row is stuck mid-flight must keep the operation open", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDestDurable {
		t.Fatalf("fixture premise broken: row = %+v, want DEST_DURABLE (the concurrent writer's state)", items)
	}
	if got := f.readRel(t, "out/src.bin"); got != content {
		t.Fatalf("destination bytes = %q, want the published content", got)
	}
}
