package protection

// restore_quota_test.go — 恢复发布腿写面配额闸钉测(naslo-hyrb;闸装载/
// 归因/台账的装配半边在 cmd/nasd,域半边在 storage/quota_test.go,files
// 半边在 files/quota_gate_test.go):三条恢复执行面(backup restore /
// snapshot restore / external restore)的发布腿必须过闸——
//   - 超限/证据失效 → typed 拒绝(STORAGE_QUOTA_EXCEEDED /
//     OBSERVATION_STALE),零目标效果(无抽取、无 staging、无发布行、
//     目标树零变化),run FAIL;
//   - 闸输入逐字:目标宿主绝对路径 + 净增长声明量(非覆盖 = 待发布
//     文件字节和;覆盖 = 扣除确认范围内被替换占用字节,下限 0);
//   - 发布落地后写后观察一次,同一目标;
//   - resume/重放腿不重判(已发布 item 的续做不是新写入)。
//
// 闸的 nil 直通腿由全套既有恢复测试背书(它们都跑在未装配闸的缺省上)。

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/operation"
)

// stubRestoreQuotaGate 记录闸输入并按 evalErr 拒绝(测试替身;files 的
// stubQuotaGate 同款纪律——放行是看得见的选择,不是缺省行为)。
type stubRestoreQuotaGate struct {
	evalErr  error
	seen     []restoreQuotaCall
	recorded []string
}

type restoreQuotaCall struct {
	destAbs        string
	requestedBytes int64
}

func (g *stubRestoreQuotaGate) EvaluateWrite(_ context.Context, destAbs string, requestedBytes int64) error {
	g.seen = append(g.seen, restoreQuotaCall{destAbs: destAbs, requestedBytes: requestedBytes})
	return g.evalErr
}

func (g *stubRestoreQuotaGate) RecordWriteUsage(_ context.Context, destAbs string) {
	g.recorded = append(g.recorded, destAbs)
}

// withRestoreQuotaGate 装配替身闸并在测试收尾拆线(包级缝,save/restore)。
func withRestoreQuotaGate(t *testing.T, g *stubRestoreQuotaGate) {
	t.Helper()
	prev := restoreQuotaGate
	restoreQuotaGate = g
	t.Cleanup(func() { restoreQuotaGate = prev })
}

// quotaExceededRefusal 复刻 storage 域闸的 typed 超限拒绝形状(码值逐字
// 对齐 storage.CodeStorageQuotaExceeded;files 的 quotaExceededRefusal 同款)。
func quotaExceededRefusal() error {
	return errs.E(errs.Code("STORAGE_QUOTA_EXCEEDED"),
		"restore-quota-test: storage quota exceeded; refusing the write")
}

// TestRestoreRunQuotaRefusalHasZeroTargetEffect 钉 backup restore 发布腿
// (naslo-hyrb):超限 typed 拒绝先于任何目标侧效果;声明量 = 剩余集文件
// 字节和(6+5,dir 不计);不落台账。
func TestRestoreRunQuotaRefusalHasZeroTargetEffect(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	gate := &stubRestoreQuotaGate{evalErr: quotaExceededRefusal()}
	withRestoreQuotaGate(t, gate)

	_, done := submitRestoreAndWait(f, point, place, nil)
	if done.State != operation.StateFailed {
		t.Fatalf("restore under refused gate landed %s, want FAILED (%s)", done.State, done.ErrorMessage)
	}
	if !strings.Contains(done.ErrorMessage, "STORAGE_QUOTA_EXCEEDED") {
		t.Fatalf("refused restore error=%q, want typed STORAGE_QUOTA_EXCEEDED", done.ErrorMessage)
	}
	plan, _ := restoreTestPlan(f, point, f.placement("target"), nil)
	assertNoTargetEffect(f, plan, place.Abs)
	// 闸输入逐字:目标宿主绝对路径、声明量 = 待发布文件字节和(6+5)。
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1: %+v", len(gate.seen), gate.seen)
	}
	c := gate.seen[0]
	if c.destAbs != place.Abs || c.requestedBytes != 11 {
		t.Fatalf("gate input = %+v, want dest %s bytes 11", c, place.Abs)
	}
	if len(gate.recorded) != 0 {
		t.Fatalf("post-write observation recorded on a refused restore: %v", gate.recorded)
	}
}

// TestRestoreRunRecordsUsageAfterPublish 钉写后观察缝:发布落地后对同一
// 目标落一次 du 台账;拒绝腿不落(见上)。
func TestRestoreRunRecordsUsageAfterPublish(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	gate := &stubRestoreQuotaGate{}
	withRestoreQuotaGate(t, gate)

	_, done := submitRestoreAndWait(f, point, place, nil)
	if done.State != operation.StateSucceeded {
		t.Fatalf("restore landed %s (%s)", done.State, done.ErrorMessage)
	}
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1", len(gate.seen))
	}
	if len(gate.recorded) != 1 || gate.recorded[0] != place.Abs {
		t.Fatalf("post-write observation = %v, want one record at %s", gate.recorded, place.Abs)
	}
}

// TestRestoreRunRerunDeclaresOnlyRemainingGrowth 钉 resume 腿:同计划的
// 再执行只对剩余集声明增长(已发布 item 的续做不是新写入)——完整发布
// 后的再跑声明 0 字节。
func TestRestoreRunRerunDeclaresOnlyRemainingGrowth(t *testing.T) {
	f := newPerItemFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	gate := &stubRestoreQuotaGate{}
	withRestoreQuotaGate(t, gate)

	_, done := submitRestoreAndWait(f, point, place, nil)
	if done.State != operation.StateSucceeded {
		t.Fatalf("restore landed %s (%s)", done.State, done.ErrorMessage)
	}
	if len(gate.seen) != 1 || gate.seen[0].requestedBytes != 11 {
		t.Fatalf("gate evaluations = %+v, want one full-set evaluation of 11 bytes", gate.seen)
	}
	_, redone := submitRestoreAndWait(f, point, place, nil)
	if redone.State != operation.StateSucceeded {
		t.Fatalf("re-run landed %s (%s)", redone.State, redone.ErrorMessage)
	}
	if len(gate.seen) != 2 || gate.seen[1].requestedBytes != 0 {
		t.Fatalf("re-run gate evaluations = %+v, want a second evaluation of 0 bytes (nothing remaining)", gate.seen)
	}
}

// TestSnapshotRestoreQuotaRefusalHasZeroTargetEffect 钉 snapshot 恢复发布
// 腿(naslo-hyrb):普通恢复超限 typed 拒绝,零目标效果,零安全快照外
// 的任何写入;声明量 = 覆盖文件字节和(6+5)。
func TestSnapshotRestoreQuotaRefusalHasZeroTargetEffect(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	gate := &stubRestoreQuotaGate{evalErr: quotaExceededRefusal()}
	withRestoreQuotaGate(t, gate)
	place := f.targetPlacement("restore-here")

	_, op, err := f.svc.SubmitSnapshotRestore(f.t.Context(), "usr-owner", snapshotTestSpace, "snap-001", place, false)
	if err != nil {
		t.Fatalf("SubmitSnapshotRestore: %v", err)
	}
	final := f.waitTerminal(op.ID)
	if final.State != operation.StateFailed {
		t.Fatalf("snapshot restore under refused gate landed %s (err=%s), want FAILED", final.State, final.ErrorMessage)
	}
	if !strings.Contains(final.ErrorMessage, "STORAGE_QUOTA_EXCEEDED") {
		t.Fatalf("refused snapshot restore error=%q, want typed STORAGE_QUOTA_EXCEEDED", final.ErrorMessage)
	}
	entries, err := os.ReadDir(place.Abs)
	if err != nil || len(entries) != 0 {
		t.Fatalf("target touched by the refused snapshot restore: entries=%d err=%v", len(entries), err)
	}
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1", len(gate.seen))
	}
	c := gate.seen[0]
	if c.destAbs != place.Abs || c.requestedBytes != 11 {
		t.Fatalf("gate input = %+v, want dest %s bytes 11", c, place.Abs)
	}
	if len(gate.recorded) != 0 {
		t.Fatalf("post-write observation recorded on a refused snapshot restore: %v", gate.recorded)
	}
}

// TestSnapshotRestoreOverwriteDeclaresNetGrowth 钉覆盖恢复的净增长声明
// (naslo-hyrb):确认范围内将被替换的占用字节从声明量扣除,下限 0——
// a.txt 现存 13 字节被 6 字节快照内容替换、b.txt(5)新增:净增长 =
// (6+5) − 13 < 0 → 按 0 声明。
func TestSnapshotRestoreOverwriteDeclaresNetGrowth(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	gate := &stubRestoreQuotaGate{}
	withRestoreQuotaGate(t, gate)
	place := f.targetPlacement("live")
	if err := os.MkdirAll(filepath.Join(place.Abs, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(place.Abs, "a.txt"), []byte("NEWER-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, op, err := f.svc.SubmitSnapshotRestore(f.t.Context(), "usr-owner", snapshotTestSpace, "snap-001", place, true)
	if err != nil {
		t.Fatalf("SubmitSnapshotRestore(overwrite): %v", err)
	}
	if _, err := f.svc.ConfirmSnapshotRestore(f.t.Context(), "usr-owner", op.ID); err != nil {
		t.Fatalf("ConfirmSnapshotRestore: %v", err)
	}
	final := f.waitTerminal(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("overwrite restore landed %s (err=%s)", final.State, final.ErrorMessage)
	}
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1", len(gate.seen))
	}
	c := gate.seen[0]
	if c.destAbs != place.Abs || c.requestedBytes != 0 {
		t.Fatalf("overwrite gate input = %+v, want dest %s bytes 0 (net growth)", c, place.Abs)
	}
	if len(gate.recorded) != 1 || gate.recorded[0] != place.Abs {
		t.Fatalf("post-write observation = %v, want one record at %s", gate.recorded, place.Abs)
	}
}

// TestExternalRestoreQuotaRefusalHasZeroTargetEffect 钉外部仓库恢复发布腿
// (naslo-hyrb):超限 typed 拒绝先于目标侧效果(无 staging、无发布、
// 引擎零提取);声明量 = 覆盖文件字节和(3+5+2)。
func TestExternalRestoreQuotaRefusalHasZeroTargetEffect(t *testing.T) {
	f, entry, _ := restoreFixture(t)
	gate := &stubRestoreQuotaGate{evalErr: quotaExceededRefusal()}
	withRestoreQuotaGate(t, gate)
	target := f.target("restore")

	_, op, err := f.svc.SubmitExternalRestore(f.t.Context(), "usr-owner", entry.UID, externalTestSnapshot, target)
	if err != nil {
		t.Fatalf("SubmitExternalRestore: %v", err)
	}
	done := f.waitExternalTerminal(op.ID)
	if done.State != operation.StateFailed {
		t.Fatalf("external restore under refused gate landed %s (%s), want FAILED", done.State, done.ErrorMessage)
	}
	if !strings.Contains(done.ErrorMessage, "STORAGE_QUOTA_EXCEEDED") {
		t.Fatalf("refused external restore error=%q, want typed STORAGE_QUOTA_EXCEEDED", done.ErrorMessage)
	}
	if calls := f.ext.sessions[externalTestLocation].extractCalls(); len(calls) != 0 {
		t.Fatalf("engine extracted during a refused external restore: %v", calls)
	}
	if entries, err := os.ReadDir(target.Abs); err != nil && !os.IsNotExist(err) {
		t.Fatalf("target stat after refused external restore: %v", err)
	} else if err == nil && len(entries) != 0 {
		t.Fatalf("target touched by the refused external restore: %d entries", len(entries))
	}
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1", len(gate.seen))
	}
	c := gate.seen[0]
	if c.destAbs != target.Abs || c.requestedBytes != 10 {
		t.Fatalf("gate input = %+v, want dest %s bytes 10", c, target.Abs)
	}
	if len(gate.recorded) != 0 {
		t.Fatalf("post-write observation recorded on a refused external restore: %v", gate.recorded)
	}
}

// TestExternalRestoreRecordsUsageAfterPublish 钉外部恢复的写后观察缝。
func TestExternalRestoreRecordsUsageAfterPublish(t *testing.T) {
	f, entry, _ := restoreFixture(t)
	gate := &stubRestoreQuotaGate{}
	withRestoreQuotaGate(t, gate)
	target := f.target("restore")

	_, op, err := f.svc.SubmitExternalRestore(f.t.Context(), "usr-owner", entry.UID, externalTestSnapshot, target)
	if err != nil {
		t.Fatalf("SubmitExternalRestore: %v", err)
	}
	done := f.waitExternalTerminal(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("external restore landed %s (%s)", done.State, done.ErrorMessage)
	}
	var result externalRestoreResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Published == 0 {
		t.Fatal("nothing published; the record leg cannot be asserted")
	}
	if len(gate.recorded) != 1 || gate.recorded[0] != target.Abs {
		t.Fatalf("post-write observation = %v, want one record at %s", gate.recorded, target.Abs)
	}
}
