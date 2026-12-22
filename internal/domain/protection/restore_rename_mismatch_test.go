package protection

// restore_rename_mismatch_test.go — naslo-7pt7 的确定性钉测:覆盖恢复
// renameat2 发布后的身份复证。与 link 路径(naslo-ig8a,
// restore_publish_mismatch_test.go)同一威胁模型与同一纪律:暂存名在
// openStaged(取证身份)之后、发布动词之前被换成异内容替身时,替身字节
// 未经校验就替换了确认范围内的较新内容——发布后必须复证终名 dev+ino 与
// 暂存锚一致;不符则『现场保留+typed 拒绝』,绝不 unlink(此刻终名上的
// 对象无法证明是本次发布放置的:被换名送入的替身与 rename 之后终名被换,
// 在复证点不可区分)。
//
// 竞态注入不经真实并发休眠竞速:注入点就是复证腿存在的那个窗口——调用方
// openStaged 取证身份之后、renameOverFinal 内部 renameat2 之前的确定性
// 停车点,用异内容文件换掉暂存名。renameat2 会把替身搬到终名,复证腿必然
// 看到身份不符,分支被确定性命中。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"naslo/internal/errs"
)

func TestRenameOverFinalIdentityMismatchKeepsSceneAndRefuses(t *testing.T) {
	ws := newDumpWorkspace(t)
	const stagedRel, finalRel = "snapshot/a.txt", "published.txt"
	targetDir := filepath.Join(ws.root.path, ws.targetRel)

	// The overwrite shape's final name: the confirmed newer content only a
	// PROVEN publish may replace.
	if err := os.WriteFile(filepath.Join(targetDir, filepath.FromSlash(finalRel)), []byte("newer-confirmed"), 0o600); err != nil {
		t.Fatal(err)
	}

	// The genuine staged leaf: written, closed, then opened for the proof
	// identity — the exact shape the publish callers run (openStaged gives
	// the anchorStat the re-verification compares against).
	genuine, err := ws.createStaged(stagedRel)
	if err != nil {
		t.Fatalf("create staged: %v", err)
	}
	if _, err := genuine.Write([]byte("genuine")); err != nil {
		t.Fatalf("write staged: %v", err)
	}
	if err := genuine.Close(); err != nil {
		t.Fatal(err)
	}
	fd, staged, err := ws.openStaged(stagedRel)
	if err != nil {
		t.Fatalf("open staged: %v", err)
	}
	if !staged.IsRegular {
		ws.closeStaged(fd)
		t.Fatalf("staged proof identity = %+v, want a regular file", staged)
	}
	ws.closeStaged(fd)

	// The race injection: inside the window the re-verification exists to
	// close, the staged NAME is swapped to a stand-in (a fresh object, a
	// different inode, different content). The rename will publish the
	// stand-in over the final name; the re-verify must see the mismatch.
	stagedPath := filepath.Join(targetDir, ws.stagingName, filepath.FromSlash(stagedRel))
	swappedAside := stagedPath + ".swapped"
	if err := os.Rename(stagedPath, swappedAside); err != nil {
		t.Fatalf("rename staged aside: %v", err)
	}
	if err := os.WriteFile(stagedPath, []byte("stand-in"), 0o600); err != nil {
		t.Fatalf("plant stand-in: %v", err)
	}
	si, err := os.Lstat(stagedPath)
	if err != nil {
		t.Fatalf("lstat stand-in: %v", err)
	}
	standIn, ok := si.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("stand-in stat type %T, want syscall.Stat_t", si.Sys())
	}

	pubErr := ws.renameOverFinal(stagedRel, finalRel, staged)
	if !errs.Is(pubErr, errs.CodeDependencyBlocked) {
		t.Fatalf("mismatched replace = %v, want DEPENDENCY_BLOCKED (typed refusal)", pubErr)
	}

	// The refusal carries the REAL verification finding — staged identity,
	// observed identity — never a swallowed placeholder.
	facts := []string{
		fmt.Sprintf("staged %d:%d", staged.Dev, staged.Ino),
		fmt.Sprintf("observed %d:%d", standIn.Dev, standIn.Ino),
	}
	for _, want := range facts {
		if !strings.Contains(pubErr.Error(), want) {
			t.Errorf("refusal message %q lacks the verification fact %q", pubErr, want)
		}
	}

	// Scene kept: the object now at the final name cannot be proven to be
	// one this publish placed, so it is not ours to remove. The replace
	// refuses and leaves it exactly where it is.
	finalPath := filepath.Join(targetDir, filepath.FromSlash(finalRel))
	got, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("final name was removed on the mismatch path (an object the restore does not own was deleted): %v", err)
	}
	if string(got) != "stand-in" {
		t.Fatalf("final object content = %q, want the raced-in stand-in kept in place", got)
	}
	// The genuine leaf (renamed aside by the injection) is untouched.
	got, err = os.ReadFile(swappedAside)
	if err != nil || string(got) != "genuine" {
		t.Fatalf("genuine staged leaf disturbed: %q err=%v", got, err)
	}
}
