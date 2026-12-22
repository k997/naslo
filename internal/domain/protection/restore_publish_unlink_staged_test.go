//go:build linux

package protection

// restore_publish_unlink_staged_test.go — naslo-b1xhy 的确定性钉测:发布链
// 里 linkat 成功且终名读回复核成功后,unlink 暂存叶失败只是暂存清理的单点
// 失败——发布事实已由 linkat+读回复核证明(硬链持有 inode),不得把它折叠
// 成 FAILED:
//
//   - 账本行照落(RecordPublishedItem 照常执行);
//   - run 收敛成功,不 FAILED;
//   - 暂存清理由 cleanupStaging/clearPinnedStaging 兜底,零残留;
//   - 同 planKey 重跑按 resume 收敛,不被冲突扫描 RESTORE_CONFLICT 永拒
//     (冲突扫描的 doneSet 读账本,不是裸目标内容)。
//
// 注入缝:publishLinkedFile 的 unlinkStagedFn 包级函数变量(files 写面
// fsyncFdFn 同款缝;本包无 t.Parallel,注入后 t.Cleanup 还原)。EIO 逐次
// 必败,无时序竞速——linkat 与终名读回复核两条证明腿原样运行,只有暂存
// 清理被破坏。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"naslo/internal/operation"
)

func TestRestoreUnlinkStagedFailureSettlesPublished(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	target := place.Abs
	plan, _ := restoreTestPlan(f, point, place, nil)

	// The injection: EVERY staged-leaf unlink in publishLinkedFile fails.
	real := unlinkStagedFn
	unlinkStagedFn = func(_ int, _ string, _ int) error { return unix.EIO }
	t.Cleanup(func() { unlinkStagedFn = real })

	_, done := submitRestoreAndWaitForPlan(f, plan)
	if done.State != operation.StateSucceeded {
		t.Fatalf("unlink-staged-failure restore landed %s (%s); a proven publish must not fold into FAILED", done.State, done.ErrorMessage)
	}

	// ① The ledger rows landed (RecordPublishedItem ran past the failed
	// scratch cleanup) and the content sits at the final names.
	rows, err := PublishedItems(f.t.Context(), f.db, plan.PlanKey)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(defaultRestoreItems()) {
		t.Fatalf("published ledger rows = %d, want %d (the proven publish must settle its ledger rows)", len(rows), len(defaultRestoreItems()))
	}
	if b, err := os.ReadFile(filepath.Join(target, "a.txt")); err != nil || len(b) != 6 {
		t.Fatalf("published a.txt wrong: %d bytes err=%v", len(b), err)
	}

	// ③ Zero staging residue: the leftover staged leaves were swept by the
	// deferred cleanupStaging (clearPinnedStaging removes every child
	// through the pinned staging fd — the unlink-failed leaf included).
	if _, err := os.Lstat(filepath.Join(target, stagingDirName(plan.PlanKey))); !os.IsNotExist(err) {
		t.Fatalf("staging scratch left behind: %v", err)
	}

	// ② The same planKey re-runs as a pure resume: the ledger (not the bare
	// target content) drives the conflict scan's doneSet — never a
	// permanent RESTORE_CONFLICT.
	unlinkStagedFn = real
	_, done2 := submitRestoreAndWaitForPlan(f, plan)
	if done2.State != operation.StateSucceeded {
		t.Fatalf("re-run of the same planKey landed %s (%s), want a clean resume", done2.State, done2.ErrorMessage)
	}
	var result restoreResult
	if err := json.Unmarshal(done2.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Published != 0 || result.SkippedResume != len(defaultRestoreItems()) {
		t.Fatalf("re-run result published=%d skipped=%d, want a pure resume of the already-published set", result.Published, result.SkippedResume)
	}
}
