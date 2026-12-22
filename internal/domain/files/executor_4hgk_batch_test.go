//go:build linux

package files

// executor_4hgk_batch_test.go — naslo-o4fcw 的红旗钉测:批操作两条树删除腿
// (runDelete 的 DELETE item 腿、deleteSource 的 MOVE 源删腿)的写前身份
// 重证。writeface_4hgk_test.go 已为同步面(write_ops 的 Delete 动词)钉死
// 同一纪律;批面此前调用零锚的 removeTreeAnchored——probe 身份复核与树删
// 收口 fstat 之间的换名窗口里,替身树会被整树删除。
//
// 确定性换名经 fstatatFn 注入缝,两阶段计数:阶段一在无换名的同形流程上
// 数出目标名字的观察次数 N(树删收口恒是最后一次);阶段二在全新 fixture
// 于第 N 次观察时执行真实 rmdir+mkdir 换名,断言 item 结算 SOURCE_CHANGED
// 且替身树原样存活。两阶段各在子测试作用域内安装/还原缝,不嵌套。

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// stageStandInFor 把 name 下的真树换成替身树(新 inode,自带可观察内容),
// 与共享树内并发写者的 rmdir+mkdir 同构。
func stageStandInFor(t *testing.T, root, name string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.RemoveAll(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "standin.txt"), []byte("stand-in-tree"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// withVictimSeam 在本子测试作用域内安装 fstatatFn 缝:对目标名 "victim"
// 的第 n 次观察(0 = 只数不换)执行真实换名。返回(是否已换名, 观察总数)。
func withVictimSeam(t *testing.T, root string, swapAt int) (*bool, *int) {
	t.Helper()
	real := fstatatFn
	swapped, seen := new(bool), new(int)
	fstatatFn = func(dirfd int, name string) (unix.Stat_t, error) {
		if name == "victim" {
			(*seen)++
			if swapAt > 0 && *seen == swapAt {
				stageStandInFor(t, root, "victim")
				*swapped = true
			}
		}
		return real(dirfd, name)
	}
	t.Cleanup(func() { fstatatFn = real })
	return swapped, seen
}

// victimFixture 建一个带真实内容的 victim 目录(runner 已启动)。
func victimFixture(t *testing.T) (*Service, *operation.Runner, *filesFixture) {
	t.Helper()
	svc, r, f := acceptFixture(t)
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	t.Cleanup(func() { r.Stop(context.Background()) })
	f.mkdirRel(t, "victim")
	f.writeRel(t, "victim/real.txt", "real-tree")
	return svc, r, f
}

// testDstRootID 是跨根夹具的第二 Storage 根 id(跨根 move 才走
// publish+deleteSource 腿;同根 move 走 moveAnchored 的 rename 快路)。
const testDstRootID = "spc-test-dst"

// crossRootVictimFixture 建一个双根世界(runner 已启动):源根上有
// victim 目录,目的根上有发布目标 out/。
func crossRootVictimFixture(t *testing.T) (*Service, *operation.Runner, *filesFixture) {
	t.Helper()
	db := testutil.OpenControlClone(t)
	root, dstRoot := t.TempDir(), t.TempDir()
	svc, err := NewService(db, Config{
		Roots:       mapRootResolver{testRootID: root, testDstRootID: dstRoot},
		YieldWindow: DefaultYieldWindow, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	r := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(r); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	t.Cleanup(func() { r.Stop(context.Background()) })
	f := &filesFixture{t: t, svc: svc, root: root, staging: filepath.Join(root, stagingNamespace)}
	f.mkdirRel(t, "victim")
	f.writeRel(t, "victim/real.txt", "real-tree")
	if err := os.MkdirAll(filepath.Join(dstRoot, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	return svc, r, f
}

// Test4HGKBatchDeleteTreeLegRefusesStandInTree — DELETE 的树 item 腿:
// probe 与树删收口之间换入替身树 → item FAILED/SOURCE_CHANGED,替身存活
// (修前:零锚树删把替身整树删除)。
func Test4HGKBatchDeleteTreeLegRefusesStandInTree(t *testing.T) {
	// 阶段一:同形流程数观察次数(树删收口观察点 = 最后一次)。
	var obs int
	t.Run("count", func(t *testing.T) {
		svc, r, f := victimFixture(t)
		_, seen := withVictimSeam(t, f.root, 0)
		ctx := context.Background()
		op, err := svc.Submit(ctx, BatchRequest{
			RootID: testRootID, Kind: KindDelete, Principal: "alice",
			Items: []Item{{Src: "victim"}},
		})
		if err != nil {
			t.Fatalf("submit delete: %v", err)
		}
		if _, err := r.Confirm(ctx, op.ID); err != nil {
			t.Fatalf("confirm delete: %v", err)
		}
		res := waitTerminal(t, r, op.ID)
		if res.Done != 1 {
			t.Fatalf("control delete result = %+v, want 1 done (no swap in the counting phase)", res)
		}
		obs = *seen
	})
	if obs < 2 {
		t.Fatalf("victim observed %d times, want >= 2 (probe + tree-delete probe)", obs)
	}

	// 阶段二:第 obs 次(树删收口)换名。
	svc, r, f := victimFixture(t)
	swapped, _ := withVictimSeam(t, f.root, obs)
	ctx := context.Background()
	op, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, Kind: KindDelete, Principal: "alice",
		Items: []Item{{Src: "victim"}},
	})
	if err != nil {
		t.Fatalf("submit delete: %v", err)
	}
	if _, err := r.Confirm(ctx, op.ID); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	res := waitTerminal(t, r, op.ID)
	if !*swapped {
		t.Fatal("the swap window was never exercised: the seam did not observe the tree-delete probe")
	}
	if res.Failed != 1 || res.Done != 0 {
		t.Fatalf("delete result = %+v, want 1 failed item (a stand-in tree is never deleted)", res)
	}
	items, err := svc.Ledger().Items(ctx, res.BatchUID)
	if err != nil {
		t.Fatalf("ledger items: %v", err)
	}
	if items[0].State != StateFailed || items[0].ErrorCode != CodeSourceChanged {
		t.Fatalf("item settled %s/%s, want FAILED/SOURCE_CHANGED", items[0].State, items[0].ErrorCode)
	}
	if got, rerr := os.ReadFile(filepath.Join(f.root, "victim", "standin.txt")); rerr != nil || string(got) != "stand-in-tree" {
		t.Fatalf("the stand-in tree standing under the name was destroyed: %q err=%v", got, rerr)
	}
}

// Test4HGKMoveSourceTreeLegRefusesStandInTree — 跨根 MOVE 的源删腿
// (deleteSource):digest 重证与树删收口之间换入替身树 → item
// UNRESOLVED/SOURCE_CHANGED(源保留;已发布副本是诚实的部分效果),
// 替身存活(修前:零锚树删把替身整树删除)。同根 move 走 moveAnchored
// 的 rename 快路,不经本腿——本钉测用双根夹具;UNRESOLSED 批按 §9 row
// four 落 interrupted,证据面取账本行(batchUID 由 principal+幂等键派生)。
func Test4HGKMoveSourceTreeLegRefusesStandInTree(t *testing.T) {
	submitMove := func(t *testing.T, svc *Service, r *operation.Runner, idemKey string) []ItemRecord {
		t.Helper()
		ctx := context.Background()
		op, err := svc.Submit(ctx, BatchRequest{
			RootID: testRootID, DstRootID: testDstRootID, Kind: KindMove, Principal: "alice",
			Items: []Item{{Src: "victim", Dst: "out/victim"}}, IdempotencyKey: idemKey,
		})
		if err != nil {
			t.Fatalf("submit move: %v", err)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			got, gerr := r.Get(ctx, op.ID)
			if gerr != nil {
				t.Fatalf("get operation %s: %v", op.ID, gerr)
			}
			switch got.State {
			case operation.StateSucceeded, operation.StateFailed, operation.StateInterrupted, operation.StateCancelled:
				items, lerr := svc.Ledger().Items(ctx, newBatchUID("alice", idemKey))
				if lerr != nil {
					t.Fatalf("ledger items: %v", lerr)
				}
				return items
			}
			if time.Now().After(deadline) {
				t.Fatalf("operation %s still %s after 15s", op.ID, got.State)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	// 阶段一:同形流程数观察次数(树删收口观察点 = 最后一次)。
	var obs int
	t.Run("count", func(t *testing.T) {
		svc, r, f := crossRootVictimFixture(t)
		_, seen := withVictimSeam(t, f.root, 0)
		items := submitMove(t, svc, r, "o4fcw-count")
		if len(items) != 1 || items[0].State != StateDone {
			t.Fatalf("control move items = %+v, want 1 done (no swap in the counting phase)", items)
		}
		obs = *seen
	})
	if obs < 2 {
		t.Fatalf("victim observed %d times, want >= 2 (probe + tree-delete probe)", obs)
	}

	// 阶段二:第 obs 次(树删收口)换名。
	svc, r, f := crossRootVictimFixture(t)
	swapped, _ := withVictimSeam(t, f.root, obs)
	items := submitMove(t, svc, r, "o4fcw-armed")
	if !*swapped {
		t.Fatal("the swap window was never exercised: the seam did not observe the tree-delete probe")
	}
	if len(items) != 1 {
		t.Fatalf("armed move items = %d, want 1", len(items))
	}
	if items[0].State != StateUnresolved || items[0].ErrorCode != CodeSourceChanged {
		t.Fatalf("item settled %s/%s, want UNRESOLVED/SOURCE_CHANGED (a stand-in tree is never deleted)", items[0].State, items[0].ErrorCode)
	}
	if got, rerr := os.ReadFile(filepath.Join(f.root, "victim", "standin.txt")); rerr != nil || string(got) != "stand-in-tree" {
		t.Fatalf("the stand-in tree standing under the name was destroyed: %q err=%v", got, rerr)
	}
}
