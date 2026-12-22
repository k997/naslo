//go:build linux

package files

// writefs_fsync_seam_test.go — fsync 走缝钉测(2026-10-07 审查项 1)。
//
// fsyncFdFn 是写面唯一的 durability 缝(writefs.go 的定义注释:"Only the
// anchored verbs route through it"):deleteAnchored/deleteResume/fsyncDirRel
// 已走缝,而 moveAnchored/moveResume/publishFrom 曾直接调 unix.Fsync 绕缝
// ——durability 证明变得不可注入、不可观测,naslo-4lr 的绑定轴断言(哪些
// 目录对象被 fsync)对这三个动词全部失明。本文件逐动词钉死:三个动词的
// 每次 durability fsync 都必须经 fsyncFdFn 落在被钉扎的父目录对象上
// (seam 无记录即红)。

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

// seamRecorder swaps fsyncFdFn for a recorder that notes the dev:ino of every
// fsynced object and still performs the real fsync.
type seamRecorder struct {
	mu      sync.Mutex
	fsynced map[string]bool
}

func recordSeamFsyncs(t *testing.T) *seamRecorder {
	t.Helper()
	rec := &seamRecorder{fsynced: map[string]bool{}}
	real := fsyncFdFn
	fsyncFdFn = func(fd int) error {
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			t.Fatalf("fstat during durability fsync: %v", err)
		}
		rec.mu.Lock()
		rec.fsynced[fmt.Sprintf("%d:%d", st.Dev, st.Ino)] = true
		rec.mu.Unlock()
		return real(fd)
	}
	t.Cleanup(func() { fsyncFdFn = real })
	return rec
}

// inoOf renders one path's dev:ino (identity axis of the seam recording).
func inoOf(t *testing.T, path string) string {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Fstatat(unix.AT_FDCWD, path, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		t.Fatalf("fstatat %s: %v", path, err)
	}
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino)
}

// require asserts that the object at path received a durability fsync through
// the seam. An empty record means the verb bypassed fsyncFdFn entirely.
func (r *seamRecorder) require(t *testing.T, verb, path string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.fsynced) == 0 {
		t.Fatalf("%s: no durability fsync ran through the fsyncFdFn seam (a direct unix.Fsync bypasses the binding axis)", verb)
	}
	if !r.fsynced[inoOf(t, path)] {
		t.Fatalf("%s: the durability fsync did not bind to %s (fsynced=%v)", verb, path, r.fsynced)
	}
}

// TestMoveAnchoredFsyncRunsThroughSeam — moveAnchored 的两条父目录 fsync
// (src/dst)必须经 fsyncFdFn 落在锚定 walk 出的目录对象上。
func TestMoveAnchoredFsyncRunsThroughSeam(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "work/a.bin", "moved-through-the-seam")
	if err := os.Mkdir(filepath.Join(dir, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := openTestRoot(t, dir)
	ps, err := root.probe("work/a.bin")
	if err != nil || !ps.Present {
		t.Fatalf("probe source: %+v err=%v", ps, err)
	}

	rec := recordSeamFsyncs(t)
	if _, partial, err := root.moveAnchoredFor("work/a.bin", "out/a.bin", "seam-mov-1", ps.ID); err != nil || partial {
		t.Fatalf("moveAnchoredFor: partial=%v err=%v", partial, err)
	}
	if _, serr := os.Lstat(filepath.Join(dir, "out", "a.bin")); serr != nil {
		t.Fatalf("the move did not land: %v", serr)
	}
	rec.require(t, "moveAnchored source parent", filepath.Join(dir, "work"))
	rec.require(t, "moveAnchored destination parent", filepath.Join(dir, "out"))
}

// TestMoveResumeFsyncRunsThroughSeam — moveResume(崩溃续做第二腿)的两条
// 父目录 fsync 必须经缝:构造"对象停在本 item 的 move token 临时名下、源名
// 已空"的崩溃形状后续做。
func TestMoveResumeFsyncRunsThroughSeam(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "work/a.bin", "resumed-through-the-seam")
	if err := os.Mkdir(filepath.Join(dir, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := openTestRoot(t, dir)
	ps, err := root.probe("work/a.bin")
	if err != nil || !ps.Present {
		t.Fatalf("probe source: %+v err=%v", ps, err)
	}
	// Crash window: the first rename leg landed (object under the token temp
	// name), the second leg and its durability proof did not.
	token := "seam-res-1"
	tmp := moveTempPrefix + token
	if err := os.Rename(filepath.Join(dir, "work", "a.bin"), filepath.Join(dir, "work", tmp)); err != nil {
		t.Fatal(err)
	}

	rec := recordSeamFsyncs(t)
	if _, resumed, err := root.moveResume("work/a.bin", "out/a.bin", token, ps.ID); err != nil || !resumed {
		t.Fatalf("moveResume: resumed=%v err=%v", resumed, err)
	}
	rec.require(t, "moveResume source parent", filepath.Join(dir, "work"))
	rec.require(t, "moveResume destination parent", filepath.Join(dir, "out"))
}

// TestPublishFromFsyncRunsThroughSeam — publishFrom 的两条 fsync(目的父
// 目录 + staging 目录)必须经缝落在各自锚定 walk 出的目录对象上。
func TestPublishFromFsyncRunsThroughSeam(t *testing.T) {
	viewDir := t.TempDir()
	stagingDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(viewDir, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, stagingDir, "batch/part-0.bin", "published-through-the-seam")
	view := openTestRoot(t, viewDir)
	staging := openTestRoot(t, stagingDir)

	rec := recordSeamFsyncs(t)
	if _, err := view.publishFrom(staging, "batch/part-0.bin", "out/pub.bin", "seam-pub-1"); err != nil {
		t.Fatalf("publishFrom: %v", err)
	}
	if _, serr := os.Lstat(filepath.Join(viewDir, "out", "pub.bin")); serr != nil {
		t.Fatalf("the publish did not land: %v", serr)
	}
	rec.require(t, "publishFrom destination parent", filepath.Join(viewDir, "out"))
	rec.require(t, "publishFrom staging dir", filepath.Join(stagingDir, "batch"))
}
