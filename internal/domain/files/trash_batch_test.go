//go:build linux

package files

// trash_batch_test.go — 批量回收站动词钉测(naslo-7wqby,35lga 裁决票 B)。
//
// 票面缺口②:批删除(files.delete batch)是 Operation 账本驱动,回收站
// submit 是逐项同步循环——大集合不可靠、无逐项证据账本。钉测:批动词
// (kind files.trash.batch)走 Operation 账本,逐项在 file_trash_items 落
// 独立证据行(PREPARED→ACTIVE 的 trash 状态机),批终态(成功/interrupted)
// 沿逐项结局结算;恢复续做沿 trash 行证据补记,绝不重复隔离。

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/operation"
)

// slotEntryPath is the quarantined tree/object path inside its slot.
func slotEntryPath(f *trashFixture, rec TrashRecord) string {
	return filepath.Join(f.slotPath(rec.SlotName), rec.ObjectName)
}

// activeRowByPath returns the ACTIVE trash row naming (folder, rel).
func (f *trashFixture) activeRowByPath(folder, rel string) (TrashRecord, bool) {
	f.t.Helper()
	rows, err := f.svc.trash.ListTrashByPath(f.t.Context(), folder, testRootID, rel)
	if err != nil {
		f.t.Fatalf("list trash rows for %s: %v", rel, err)
	}
	for _, r := range rows {
		if r.State == TrashActive {
			return r, true
		}
	}
	return TrashRecord{}, false
}

// TestTrashBatchVerbPerItemLedgerAndTerminal 钉批动词的逐项账本:一次批
// 提交(两文件+一目录)→ 每项一条独立 ACTIVE trash 证据行(逐项隔离效
// 应),Operation succeeded,逐项终态计数 done=total;源路径全部消失。
// 幂等重放钉在执行前(queued 行):同 key + 同请求回到已录操作行。
func TestTrashBatchVerbPerItemLedgerAndTerminal(t *testing.T) {
	f := newTrashFixture(t, Config{})
	f.enable("folder-a")

	f.writeRel("work/a.txt", "alpha")
	f.writeRel("work/b.txt", "beta")
	if err := os.MkdirAll(filepath.Join(f.root, "work", "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.writeRel("work/projects/c.txt", "gamma")
	aID, bID, pID := f.identity("work/a.txt"), f.identity("work/b.txt"), f.identity("work/projects")

	// 未启动 claim 循环:提交停在 queued,重放钉在执行前。
	f.withTrashBatchRunnerQueued()
	op, err := f.svc.SubmitTrashBatch(f.t.Context(), TrashBatchRequest{
		Principal: "alice", FolderUID: "folder-a", RootID: testRootID,
		Paths:          []string{"work/a.txt", "work/projects", "work/b.txt"},
		IdempotencyKey: "batch-1",
	})
	if err != nil {
		t.Fatalf("SubmitTrashBatch: %v", err)
	}
	if op.Kind != KindTrashBatch {
		t.Fatalf("operation kind = %s, want %s", op.Kind, KindTrashBatch)
	}
	// 幂等重放:同 key + 同请求(可重导的同一冻结计划)→ 已录操作行。
	replay, err := f.svc.SubmitTrashBatch(f.t.Context(), TrashBatchRequest{
		Principal: "alice", FolderUID: "folder-a", RootID: testRootID,
		Paths:          []string{"work/a.txt", "work/projects", "work/b.txt"},
		IdempotencyKey: "batch-1",
	})
	if err != nil {
		t.Fatalf("replay SubmitTrashBatch: %v", err)
	}
	if replay.ID != op.ID {
		t.Fatalf("replay = new operation %s, want the recorded %s", replay.ID, op.ID)
	}
	// 异请求(路径漂移)同 key → IDEMPOTENCY_KEY_REUSED,不扩范围。
	f.writeRel("work/other.txt", "delta")
	if _, err := f.svc.SubmitTrashBatch(f.t.Context(), TrashBatchRequest{
		Principal: "alice", FolderUID: "folder-a", RootID: testRootID,
		Paths:          []string{"work/a.txt", "work/other.txt"},
		IdempotencyKey: "batch-1",
	}); !errs.Is(err, errs.CodeIdempotencyKeyReused) {
		t.Fatalf("drifted replay err = %v, want IDEMPOTENCY_KEY_REUSED", err)
	}

	// 现在启动 claim 循环,驱动到终态。
	if err := f.runner.Start(f.t.Context()); err != nil {
		f.t.Fatalf("runner start: %v", err)
	}
	f.t.Cleanup(func() { f.runner.Stop(context.WithoutCancel(f.t.Context())) })
	final := f.waitOp(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("batch operation = %s (%s), want succeeded", final.State, final.ErrorMessage)
	}
	var res TrashBatchResult
	if err := json.Unmarshal(final.Result, &res); err != nil {
		t.Fatalf("result decode: %v", err)
	}
	if res.Total != 3 || res.Done != 3 || res.Failed != 0 || res.Unresolved != 0 {
		t.Fatalf("batch result = %+v, want total/done 3/3 with no failures", res)
	}
	if res.Done+res.Failed+res.Unresolved != res.Total {
		t.Fatalf("batch buckets are not exclusive: %+v", res)
	}

	// 逐项证据行:每项一条 ACTIVE 行,锚定验收时的身份,槽内对象在位。
	for _, tc := range []struct {
		rel      string
		anchor   FileIdentity
		children []string
	}{
		{"work/a.txt", aID, nil},
		{"work/b.txt", bID, nil},
		{"work/projects", pID, []string{"c.txt"}},
	} {
		row, ok := f.activeRowByPath("folder-a", tc.rel)
		if !ok {
			t.Fatalf("no ACTIVE trash evidence row for %s", tc.rel)
		}
		if row.ObjectIdentity != tc.anchor {
			t.Fatalf("%s evidence row identity = %+v, want the acceptance anchor %+v", tc.rel, row.ObjectIdentity, tc.anchor)
		}
		if f.existsRel(tc.rel) {
			t.Fatalf("%s is still at its origin after the batch", tc.rel)
		}
		if _, ok := f.slotIdentity(row.SlotName, row.ObjectName); !ok {
			t.Fatalf("%s is missing from its slot %s", tc.rel, row.SlotName)
		}
		for _, child := range tc.children {
			if _, err := os.Stat(filepath.Join(slotEntryPath(f, row), filepath.FromSlash(child))); err != nil {
				t.Fatalf("quarantined child %s/%s: %v", tc.rel, child, err)
			}
		}
	}
}

// TestTrashBatchCompensatesAlreadyQuarantined 钉证据补记(恢复续做面):
// 批受理后、批执行前,某项的对象已被隔离成 ACTIVE 行(先一步的单发
// submit 与批项共享同一锚)——批动词沿 ACTIVE 证据行补记 DONE:零文件变
// 更、不铸第二条 intent、Operation succeeded。
func TestTrashBatchCompensatesAlreadyQuarantined(t *testing.T) {
	f := newTrashFixture(t, Config{})
	f.enable("folder-a")

	f.writeRel("work/a.txt", "alpha")
	f.writeRel("work/b.txt", "beta")

	// 未启动 claim 循环:批计划先落 queued,再制造「该项已被隔离」的
	// 证据状态(单发 submit 与批项锚同一未变对象),最后启动驱动。
	f.withTrashBatchRunnerQueued()
	op, err := f.svc.SubmitTrashBatch(f.t.Context(), TrashBatchRequest{
		Principal: "alice", FolderUID: "folder-a", RootID: testRootID,
		Paths:          []string{"work/a.txt", "work/b.txt"},
		IdempotencyKey: "batch-comp",
	})
	if err != nil {
		t.Fatalf("SubmitTrashBatch: %v", err)
	}
	pre, err := f.svc.SubmitTrash(f.t.Context(), TrashRequest{
		RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "work/b.txt",
	})
	if err != nil || pre.State != TrashActive {
		t.Fatalf("pre-quarantine: %v (%s)", err, pre.State)
	}
	if err := f.runner.Start(f.t.Context()); err != nil {
		f.t.Fatalf("runner start: %v", err)
	}
	f.t.Cleanup(func() { f.runner.Stop(context.WithoutCancel(f.t.Context())) })

	final := f.waitOp(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("batch operation = %s (%s), want succeeded", final.State, final.ErrorMessage)
	}
	var res TrashBatchResult
	if err := json.Unmarshal(final.Result, &res); err != nil {
		t.Fatalf("result decode: %v", err)
	}
	if res.Total != 2 || res.Done != 2 || res.Failed != 0 || res.Unresolved != 0 {
		t.Fatalf("batch result = %+v, want total/done 2/2 (the quarantined item compensates DONE)", res)
	}
	// 先行的证据行是唯一的 b.txt 行:批动词没有叠放第二条 intent。
	rows, err := f.svc.trash.ListTrashByPath(f.t.Context(), "folder-a", testRootID, "work/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].UID != pre.UID {
		t.Fatalf("b.txt rows = %d, want exactly the pre-existing %s", len(rows), pre.UID)
	}
	if f.existsRel("work/a.txt") {
		t.Fatal("a.txt is still at its origin after the batch")
	}
	if f.existsRel("work/b.txt") {
		t.Fatal("b.txt must remain quarantined (the compensation re-quarantines nothing)")
	}
}

// TestTrashBatchVanishedSourceInterrupts 钉终态诚实:受理后、执行前某项
// 源对象消失(外部删除)——该项不可判(归因未证),操作 interrupted,
// 其余项正常隔离;绝不冒充全成。
func TestTrashBatchVanishedSourceInterrupts(t *testing.T) {
	f := newTrashFixture(t, Config{})
	f.enable("folder-a")

	f.writeRel("work/a.txt", "alpha")
	f.writeRel("work/b.txt", "beta")

	// 未启动 claim 循环:先把计划落 queued,再制造执行前消亡,最后启动
	// 循环驱动——确定性,无取件竞态。
	f.withTrashBatchRunnerQueued()
	op, err := f.svc.SubmitTrashBatch(f.t.Context(), TrashBatchRequest{
		Principal: "alice", FolderUID: "folder-a", RootID: testRootID,
		Paths:          []string{"work/a.txt", "work/b.txt"},
		IdempotencyKey: "batch-gone",
	})
	if err != nil {
		t.Fatalf("SubmitTrashBatch: %v", err)
	}
	// 执行前外部删除 a.txt(无任何账本行:归因不可证)。
	f.removeRel("work/a.txt")
	if err := f.runner.Start(f.t.Context()); err != nil {
		f.t.Fatalf("runner start: %v", err)
	}
	f.t.Cleanup(func() { f.runner.Stop(context.WithoutCancel(f.t.Context())) })

	live := f.waitInterruptedOp(op.ID)
	var res TrashBatchResult
	if err := json.Unmarshal(live.Result, &res); err == nil && res.Total != 0 {
		// interrupted 行的结果列不承载 handler 数据(行被 InterruptFrom
		// 先行结算)——此处只允许空,绝不许冒充计数。
		t.Fatalf("interrupted row carries a result payload: %+v", res)
	}
	// b.txt 已隔离;a.txt 无行(不可判不落行)。
	if f.existsRel("work/b.txt") {
		t.Fatal("b.txt must be quarantined")
	}
	if _, ok := f.activeRowByPath("folder-a", "work/b.txt"); !ok {
		t.Fatal("b.txt must carry its ACTIVE evidence row")
	}
	if _, ok := f.activeRowByPath("folder-a", "work/a.txt"); ok {
		t.Fatal("the vanished source must not gain an ACTIVE evidence row")
	}
}

// withTrashBatchRunner registers the batch trash kind and starts the claim
// loop (the operation-driven pins need real dispatch).
func (f *trashFixture) withTrashBatchRunner() *trashFixture {
	f.t.Helper()
	f.withRunner()
	if err := f.svc.RegisterTrashBatchKind(f.runner); err != nil {
		f.t.Fatalf("RegisterTrashBatchKind: %v", err)
	}
	return f
}

// withTrashBatchRunnerQueued registers the kind WITHOUT starting the claim
// loop: submissions stay queued, and the tests drive the handler directly
// (deterministic mid-flight disk manipulation).
func (f *trashFixture) withTrashBatchRunnerQueued() *trashFixture {
	f.t.Helper()
	f.runner = operation.NewRunner(f.db, nil)
	if err := f.svc.RegisterKinds(f.runner); err != nil {
		f.t.Fatalf("RegisterKinds: %v", err)
	}
	if err := f.svc.RegisterTrashBatchKind(f.runner); err != nil {
		f.t.Fatalf("RegisterTrashBatchKind: %v", err)
	}
	return f
}
