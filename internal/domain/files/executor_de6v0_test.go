//go:build linux

package files

// executor_de6v0_test.go — 批 copy/move 窗口期目标占名的证据码钉测
// (naslo-de6v0):受理预检看到的目标空闲与 NOREPLACE 发布撞名之间,目标
// 被并发占名是预检腿同一事实(确定性失败,重试永不自愈)——发布腿必须答
// TARGET_OCCUPIED,不得折进 IO_ERROR(预检/同根 move 腿早已如此分诊)。
// 窗口经 StatFile 缝确定性构造:预检对 dst 报 ENOENT,真盘上 dst 已在场,
// publishFrom 的 NOREPLACE 真实撞名。

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// windowOccupiedFixture 建单根世界(runner 已启动):src/occupied-src.txt
// 在场,真盘上 out/occupied-dst.txt 已被占名;StatFile 缝对该 dst 恒报
// ENOENT——预检/受理腿看到的目标恒空闲,发布腿撞真名。
func windowOccupiedFixture(t *testing.T) (*Service, *operation.Runner, *filesFixture) {
	t.Helper()
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	svc, err := NewService(db, Config{
		Roots: mapRootResolver{testRootID: root, testDstRootID: root}, YieldWindow: DefaultYieldWindow,
		Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{},
		Hooks: Hooks{StatFile: func(rootID, rel string) (os.FileInfo, error) {
			if rel == "out/occupied-dst.txt" {
				return nil, os.ErrNotExist
			}
			return os.Lstat(filepath.Join(root, rel))
		}},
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
	f.mkdirRel(t, "out")
	f.writeRel(t, "occupied-src.txt", "source-bytes")
	f.writeRel(t, "out/occupied-dst.txt", "taken-by-someone-else")
	return svc, r, f
}

// waitBatchTerminal 等批操作到任意终态并返回逐 item 账本行(executor_
// 4hgk_batch_test.go 的同款轮询)。
func waitBatchTerminal(t *testing.T, svc *Service, r *operation.Runner, op, idemKey, principal string) []ItemRecord {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(15 * time.Second)
	for {
		got, err := r.Get(ctx, op)
		if err != nil {
			t.Fatalf("get operation %s: %v", op, err)
		}
		switch got.State {
		case operation.StateSucceeded, operation.StateFailed, operation.StateInterrupted, operation.StateCancelled:
			items, lerr := svc.Ledger().Items(ctx, newBatchUID(principal, idemKey))
			if lerr != nil {
				t.Fatalf("ledger items: %v", lerr)
			}
			return items
		}
		if time.Now().After(deadline) {
			t.Fatalf("operation %s still %s after 15s", op, got.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBatchCopyWindowOccupiedAnswersTargetOccupied(t *testing.T) {
	svc, r, f := windowOccupiedFixture(t)
	op, err := svc.Submit(context.Background(), BatchRequest{
		RootID: testRootID, DstRootID: testDstRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "occupied-src.txt", Dst: "out/occupied-dst.txt"}}, IdempotencyKey: "de6v0-copy",
	})
	if err != nil {
		t.Fatalf("submit copy: %v", err)
	}
	items := waitBatchTerminal(t, svc, r, op.ID, "de6v0-copy", "alice")
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	if items[0].State != StateFailed || items[0].ErrorCode != CodeTargetOccupied {
		t.Fatalf("item settled %s/%s, want FAILED/TARGET_OCCUPIED (window occupancy is the precheck leg's own fact, never IO_ERROR)",
			items[0].State, items[0].ErrorCode)
	}
	if got, _ := os.ReadFile(filepath.Join(f.root, "out", "occupied-dst.txt")); string(got) != "taken-by-someone-else" {
		t.Fatalf("the occupying destination was overwritten: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(f.root, "occupied-src.txt")); string(got) != "source-bytes" {
		t.Fatalf("the source was disturbed: %q", got)
	}
}
