package protection

// restore_publish_mismatch_test.go — naslo-ig8a 的确定性钉测:发布后复证
// (re-verify)身份不符时,终名上的对象不可证明属于本次发布(暂存名在
// open→link 窗口被换上的替身,与 link 之后终名被换上的外来对象,在复证点
// 不可区分),不得 unlink——保留现场,typed 拒绝,复证实见随拒绝携带。
//
// 竞态注入不经真实并发休眠竞速:注入点就是复证腿存在的那个窗口——调用方
// openStaged(取证身份)之后、publishLinkedFile 内部 linkat 之前的确定性
// 停车点,用替身文件换掉暂存名。linkat 会把替身链到终名,复证腿必然看到
// 身份不符,分支被确定性命中。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"naslo/internal/errs"
)

func TestPublishIdentityMismatchKeepsSceneAndRefuses(t *testing.T) {
	ws := newDumpWorkspace(t)
	const stagedRel, finalRel = "snapshot/a.txt", "published.txt"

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
	// different inode). The link will publish the stand-in; the re-verify
	// must see the mismatch.
	targetDir := filepath.Join(ws.root.path, ws.targetRel)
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

	pubErr := ws.publishLinkedFile(stagedRel, finalRel, staged)
	if !errs.Is(pubErr, errs.CodeDependencyBlocked) {
		t.Fatalf("mismatched publish = %v, want DEPENDENCY_BLOCKED (typed refusal)", pubErr)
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
	// one this publish placed, so it is not ours to remove. The publish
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
