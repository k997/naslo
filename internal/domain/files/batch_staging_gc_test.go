//go:build linux

package files

// batch_staging_gc_test.go — naslo-89kj 钉测:用户取消的批 operation 落
// cancelled 后,已落盘未发布的 part 留在 .naslo-staging/<batchUID>/ 且不再
// 进任何既有腿的工作集(Cancelled 行不重排——Reconcile 只重排 running;
// retireStagedPart 只在 item 推进时执行;BootSweep 只清 ledger 孤儿行不清
// staging 目录)。SweepTerminalBatchStaging 是该形状的 boot 清点回收腿。
// 修前红:SweepTerminalStaging 不存在(与 naslo-pzm1 同款形状),取消残料
// 永久留存目标 Storage 保留段。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/operation"
	"naslo/internal/platform/faccess"
	"naslo/internal/testutil"
)

// batchParamsOf decodes a batch operation's params (the frozen plan carries
// the batch uid the staging directory is named after).
func batchParamsOf(t *testing.T, op operation.Operation) batchParams {
	t.Helper()
	var p batchParams
	if err := json.Unmarshal(op.Params, &p); err != nil {
		t.Fatalf("decode batch params of %s: %v", op.ID, err)
	}
	return p
}

// TestSweepTerminalBatchStagingReclaimsCancelledLeftovers — 取消残料回收
// 钉测。夹具纪律(runner 不启动):提交的批停在 queued,取消走框架的
// queued→cancelled CAS,取消后的持久状态(op 行 cancelled + item 行 STAGED
// 回执 + part 落盘)按生产路径确定构造——真实执行中该状态是取消打断
// stageFile 完成与发布之间的崩溃窗,无确定性触发面,故按"手写证据行
// (ledger 领域 API,生产同路径)在目标状态"落位(fixture_test.go 纪律)。
func TestSweepTerminalBatchStagingReclaimsCancelledLeftovers(t *testing.T) {
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	svc, err := NewService(db, Config{
		Roots: mapRootResolver{testRootID: root}, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	r := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(r); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	f := &filesFixture{t: t, svc: svc, root: root, staging: filepath.Join(root, stagingNamespace)}
	ctx := t.Context()
	f.writeRel(t, "in/a.bin", "alpha")
	f.writeRel(t, "in/b.bin", "beta")

	// 取消批:取消打断在 part 已落盘、发布未发生处——无人认领的残料。
	dead, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "in/a.bin", Dst: "out/dead.bin"}},
	})
	if err != nil {
		t.Fatalf("submit cancelled batch: %v", err)
	}
	dp := batchParamsOf(t, dead)
	if _, err := r.Cancel(ctx, dead.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	f.writeStaging(t, dp.BatchUID, "part-0.bin", "alpha")
	if won, err := svc.Ledger().SettleItem(ctx, dp.BatchUID, 0, StatePending, StateStaged, "", "",
		Evidence{Digest: sha256hex("alpha"), StagingDir: dp.BatchUID, StagingFile: "part-0.bin"}); err != nil || !won {
		t.Fatalf("settle staged receipt: won=%v err=%v", won, err)
	}
	// 夹具前提(修前可观察的泄漏事实):取消批的 part 在保留段上。
	if _, err := os.Stat(f.stagingPath(dp.BatchUID, "part-0.bin")); err != nil {
		t.Fatalf("fixture premise broken: the cancelled batch's staged part must be on disk: %v", err)
	}

	// 并发活跃批(queued,恢复续做会用到 staging):清扫不得触碰。
	live, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "in/b.bin", Dst: "out/live.bin"}},
	})
	if err != nil {
		t.Fatalf("submit live batch: %v", err)
	}
	lp := batchParamsOf(t, live)
	f.writeStaging(t, lp.BatchUID, "part-0.bin", "beta")
	if won, err := svc.Ledger().SettleItem(ctx, lp.BatchUID, 0, StatePending, StateStaged, "", "",
		Evidence{Digest: sha256hex("beta"), StagingDir: lp.BatchUID, StagingFile: "part-0.bin"}); err != nil || !won {
		t.Fatalf("settle live staged receipt: won=%v err=%v", won, err)
	}

	// interrupted 批(未决重观察/结算的辖区):清扫不得触碰。
	unc, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "in/a.bin", Dst: "out/uncertain.bin"}},
	})
	if err != nil {
		t.Fatalf("submit interrupted batch: %v", err)
	}
	up := batchParamsOf(t, unc)
	if _, won, err := operation.NewStore(db).InterruptFrom(ctx, unc.ID, operation.StateQueued,
		"fixture: seal interrupted for re-observation"); err != nil || !won {
		t.Fatalf("interrupt: won=%v err=%v", won, err)
	}
	f.writeStaging(t, up.BatchUID, "part-0.bin", "alpha")

	// 孤儿目录(无 operation 行):无删除依据,保留(回收站孤儿槽同款纪律)。
	orphan := filepath.Join(f.staging, "fbatch-orphan-no-operation-row")
	if err := os.MkdirAll(orphan, 0o700); err != nil {
		t.Fatal(err)
	}
	// 非批命名空间目录(upload/extract/archive 会话):不属本腿辖区。
	foreign := filepath.Join(f.staging, "upl-foreign-session")
	if err := os.MkdirAll(foreign, 0o700); err != nil {
		t.Fatal(err)
	}

	// 启动清点腿:只清有终态 operation 依据的批目录。
	n, err := svc.SweepTerminalBatchStaging(ctx)
	if err != nil {
		t.Fatalf("SweepTerminalBatchStaging: %v", err)
	}
	if n != 1 {
		t.Fatalf("SweepTerminalBatchStaging cleaned %d dir(s), want exactly the cancelled batch's leftover", n)
	}

	// 写后必观察:取消残料消失、证据行保留、其余形状不受影响。
	if _, err := os.Stat(filepath.Join(f.staging, dp.BatchUID)); !os.IsNotExist(err) {
		t.Fatalf("cancelled batch's staging dir survived the sweep: %v", err)
	}
	items, err := svc.Ledger().Items(ctx, dp.BatchUID)
	if err != nil {
		t.Fatalf("ledger items of the cancelled batch: %v", err)
	}
	if len(items) != 1 || items[0].State != StateStaged {
		t.Fatalf("the sweep disturbed the cancelled batch's evidence rows: %+v", items)
	}
	if _, err := os.Stat(f.stagingPath(lp.BatchUID, "part-0.bin")); err != nil {
		t.Fatalf("queued batch's staging was disturbed: %v", err)
	}
	if _, err := os.Stat(f.stagingPath(up.BatchUID, "part-0.bin")); err != nil {
		t.Fatalf("interrupted batch's staging was disturbed: %v", err)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("orphan batch staging dir without an operation row must be kept: %v", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("non-batch staging dir must be kept: %v", err)
	}

	// 幂等:残料清空后再次清点为 0。
	if n, err := svc.SweepTerminalBatchStaging(ctx); err != nil || n != 0 {
		t.Fatalf("second sweep = %d/%v, want 0/nil", n, err)
	}
}

// TestSweepTerminalBatchStagingKeepsTerminalOpWithNoDir — 终态 operation 行
// 本身不驱动任何文件系统动作:无目录时清点为 0(空工作集是廉价事实,不是
// 错误)。
func TestSweepTerminalBatchStagingKeepsTerminalOpWithNoDir(t *testing.T) {
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	svc, err := NewService(db, Config{
		Roots: mapRootResolver{testRootID: root}, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	r := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(r); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	ctx := t.Context()
	f := &filesFixture{t: t, svc: svc, root: root, staging: filepath.Join(root, stagingNamespace)}
	f.writeRel(t, "in/a.bin", "alpha")
	op, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "in/a.bin", Dst: "out/a.bin"}},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := r.Cancel(ctx, op.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if n, err := svc.SweepTerminalBatchStaging(ctx); err != nil || n != 0 {
		t.Fatalf("sweep with no leftover = %d/%v, want 0/nil", n, err)
	}
}

// TestSweepTerminalBatchStagingRootPosture — 根缺席与根不可读是两个三态
// 事实(2026-10-21 VM 取证改判):NOT_FOUND 是被证明的缺席——该 root 此刻
// 没有可清扫的对象,跳过(零计数;修前整腿 typed 上抛曾把整个 boot 拒掉,
// main.go「装配未完成不监听」);不可读(权限/IO)证明不了缺席,fail-closed
// typed 失败(RecoverTrash 孤儿扫描同款姿态)。
func TestSweepTerminalBatchStagingRootPosture(t *testing.T) {
	db := testutil.OpenControlClone(t)
	roots := mapRootResolver{testRootID: t.TempDir()}
	svc, err := NewService(db, Config{
		Roots: roots, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	// 根指向的宿主路径不存在(NOT_FOUND):被证明的缺席,跳过不拒。
	roots[testRootID] = filepath.Join(t.TempDir(), "vanishing")
	if _, err := svc.SweepTerminalBatchStaging(t.Context()); err != nil {
		t.Fatalf("sweep over an absent root = %v, want skip (proven absence)", err)
	}
	// 根不可读(权限 0000):证明不了缺席,fail-closed typed 失败。
	unreadable := filepath.Join(t.TempDir(), "unreadable")
	if err := os.MkdirAll(unreadable, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadable, 0o700) })
	// 不可读前提探针(naslo-6tbiy):「证明不了缺席」的输入事实是内核
	// 对当前调用方拒绝读——特权身份(容器/CI root 的 CAP_DAC_OVERRIDE)
	// 可读 0000 目录,该前提在此环境不可复现。按 faccess 包 euid 先例
	// 显式 skip 带观测结局,不静默放行;缺席腿(NOT_FOUND=被证明的缺席)
	// 不受调用方身份影响,已照钉。
	if v, _ := faccess.Access(unreadable, faccess.ModeRead); v != faccess.ProvenNo {
		t.Skipf("kernel DAC denial not producible for this caller (chmod-000 dir read ask = %s; privileged caller overrides DAC, same euid gate as the faccess package precedent): the unreadable leg is skipped, not silently passed", v)
	}
	roots[testRootID] = unreadable
	if _, err := svc.SweepTerminalBatchStaging(t.Context()); err == nil {
		t.Fatal("sweep over an unreadable root must fail typed, not scan past")
	}
}
