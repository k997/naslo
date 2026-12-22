package protection

// snapshot_restore_publish_fence_test.go — naslo-9y53 的确定性钉测:覆盖
// 恢复发布围栏(安全快照之后、逐条发布之前的最后一段)。既有 digest 门
// (scopeDigest 对照)只守到步骤5占用集重扫;安全快照(步骤6)之后、
// item 发布之前落入 scoped 路径的外部写入既不在安全快照里、也不过那道
// 门——发布前的最后围栏(publishSnapshotFile 覆盖分支)必须按冻结 scope
// 复核「仍是确认时的内容形状」:字节尺寸一致、且不是 symlink。失配 =
// typed OBSERVATION_STALE 拒绝(re-plan + re-confirm),现场保留,绝不
// renameOverFinal 静默替换(§8.1「不默默丢弃较新历史」在窗口内不破)。
//
// 竞态注入不经真实并发休眠竞速:注入点就是围栏存在的那个窗口——引擎
// OpenSnapshotFile 的确定性阻塞闸(与 cancel 清理钉测同一 hook)。到达
// 该闸即证明:安全快照已建成(步骤6先于发布循环,结构保证)且占用集
// 重扫已过(步骤5先于步骤6);此刻从外部改写 scoped 路径(不同字节数/
// 换成 symlink),再放行。围栏必然看到漂移后的世界,分支被确定性命中。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/operation"
)

// startOverwriteParkedAtFirstOpen submits + confirms an overwrite restore
// whose target carries exactly one occupied file ("a.txt"), and parks the
// publish loop inside the engine's OpenSnapshotFile of that file (the
// deterministic point AFTER the safety snapshot and the scope digest gate).
// It returns the fixture, the operation id, the release channel and the
// target file's absolute path.
func startOverwriteParkedAtFirstOpen(t *testing.T, occupied string) (*snapshotFixture, string, chan struct{}, string) {
	t.Helper()
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", map[string]string{"a.txt": "hello!"})
	eng.mu.Lock()
	eng.blockOpenRel = "a.txt"
	eng.blockOpenGate = make(chan struct{})
	eng.blockEntered = make(chan struct{})
	eng.mu.Unlock()
	f := newSnapshotFixture(t, eng)
	place := f.targetPlacement("live")
	target := place.Abs
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte(occupied), 0o600); err != nil {
		t.Fatal(err)
	}
	_, op, err := f.svc.SubmitSnapshotRestore(f.t.Context(), "usr-owner", snapshotTestSpace, "snap-001", place, true)
	if err != nil {
		t.Fatalf("SubmitSnapshotRestore(overwrite): %v", err)
	}
	if _, err := f.svc.ConfirmSnapshotRestore(f.t.Context(), "usr-owner", op.ID); err != nil {
		t.Fatalf("ConfirmSnapshotRestore: %v", err)
	}
	// 发布停在 a.txt 的 open 上:此刻安全快照已建成(步骤6先于循环——
	// 引擎 callLog 已见 create,佐证窗口语义)、digest 门已过。
	select {
	case <-eng.blockEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("publish loop never reached the blocked open")
	}
	sawCreate := false
	for _, c := range eng.calls() {
		if strings.HasPrefix(c, "create") {
			sawCreate = true
		}
	}
	if !sawCreate {
		t.Fatal("park point must sit after the safety snapshot (create not yet observed)")
	}
	return f, op.ID, eng.blockOpenGate, filepath.Join(target, "a.txt")
}

// TestSnapshotRestoreOverwritePublishFenceSizeDrift(naslo-9y53):安全快照
// 之后、发布之前,scoped 路径被外部改写为不同字节数——发布腿必须 typed
// OBSERVATION_STALE 拒绝,竞入内容原样保留(不被 renameOverFinal 静默替
// 换)。红测:修复前该场景放行替换,内容无痕丢失。
func TestSnapshotRestoreOverwritePublishFenceSizeDrift(t *testing.T) {
	f, opID, release, target := startOverwriteParkedAtFirstOpen(t, "NEWER") // 5 字节被冻结进 scope

	// 窗口内竞入:不同字节数的外部写入(不在安全快照里,digest 门也已过)。
	racedIn := []byte("RACED-IN-LONGER-NEWER-BYTES") // 27 字节 ≠ 冻结的 5
	if err := os.WriteFile(target, racedIn, 0o600); err != nil {
		t.Fatal(err)
	}
	close(release)

	final := f.waitTerminal(opID)
	if final.State != operation.StateFailed {
		t.Fatalf("byte-drift raced-in write must fail the run, got %s (err=%s)", final.State, final.ErrorMessage)
	}
	if !strings.Contains(final.ErrorMessage, "OBSERVATION_STALE") {
		t.Fatalf("refusal must carry the stale vocabulary, got %q", final.ErrorMessage)
	}
	// 现场保留:竞入内容仍在原位——发布腿拒绝替换,绝不静默丢弃。
	got, err := os.ReadFile(target)
	if err != nil || string(got) != string(racedIn) {
		t.Fatalf("raced-in content must be kept in place, got %q, %v", got, err)
	}
}

// TestSnapshotRestoreOverwritePublishFenceSymlink(naslo-9y53):窗口内 scoped
// 路径被换成 symlink——注释语义「a raced-in symlink is observed AS a
// symlink and refused」必须为真:typed OBSERVATION_STALE 拒绝,symlink 现
// 场保留(静默消灭链接同样是无痕丢失)。
func TestSnapshotRestoreOverwritePublishFenceSymlink(t *testing.T) {
	f, opID, release, target := startOverwriteParkedAtFirstOpen(t, "NEWER")

	// 窗口内竞入:同路径换成 symlink。
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/definitely-elsewhere", target); err != nil {
		t.Fatal(err)
	}
	close(release)

	final := f.waitTerminal(opID)
	if final.State != operation.StateFailed {
		t.Fatalf("raced-in symlink must fail the run, got %s (err=%s)", final.State, final.ErrorMessage)
	}
	if !strings.Contains(final.ErrorMessage, "OBSERVATION_STALE") {
		t.Fatalf("refusal must carry the stale vocabulary, got %q", final.ErrorMessage)
	}
	// 现场保留:发布腿拒绝时链接原样在位。
	fi, err := os.Lstat(target)
	if err != nil {
		t.Fatalf("raced-in symlink was removed by the publish leg: %v", err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("target must still carry the raced-in symlink, got mode %v", fi.Mode())
	}
}
