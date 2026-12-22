//go:build linux

package files

// trash_dir_test.go — 回收站入站目录树钉测(naslo-7wqby,35lga 裁决票 B)。
//
// 票面缺口①:SubmitTrash 只收 regular 文件(trashSource 的 NON_REGULAR
// 拒绝),而删除支持目录树(write_ops.go Delete / executor.go runDelete 的
// isTree 腿)——目录删除后无回收站可走。钉测:整树入隔离槽(单次同 FS
// rename,槽内对象 inode == 源 inode,裁决 2 同一证据面),restore 出站
// 同一 rename 保 inode 回原位;符号链接仍按 NON_REGULAR 纪律拒绝(票面
// 只放开目录,不放开逃逸面)。

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

// TestTrashDirectoryTreeRoundTripPreservesInode 钉整树入站+出站保 inode:
// submit 把目录整体 rename 进独占槽(源路径消失、槽端 dev+ino+锚一致、
// 子树原样),restore 把同一目录 rename 回原位(原位 inode == 入站前
// inode,槽已清扫,子树原样)。
func TestTrashDirectoryTreeRoundTripPreservesInode(t *testing.T) {
	f := newTrashFixture(t, Config{})
	f.enable("folder-a")

	mkdirRel := func(rel string) {
		if err := os.MkdirAll(filepath.Join(f.root, filepath.FromSlash(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mkdirRel("work/projects")
	f.writeRel("work/projects/a.txt", "alpha")
	mkdirRel("work/projects/nested")
	f.writeRel("work/projects/nested/b.txt", "beta")

	srcID := f.identity("work/projects")
	if srcID.Ino == 0 {
		t.Fatal("fixture identity probe failed")
	}

	rec, err := f.svc.SubmitTrash(f.t.Context(), TrashRequest{
		RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "work/projects",
	})
	if err != nil {
		t.Fatalf("SubmitTrash(directory): %v", err)
	}
	if rec.State != TrashActive {
		t.Fatalf("trash directory = %s, want ACTIVE", rec.State)
	}
	// 槽行钉的锚就是源对象的锚(整树 rename 不改目录自身 dev/ino/mtime/size)。
	if rec.ObjectIdentity != srcID {
		t.Fatalf("trash row identity = %+v, want the source anchor %+v", rec.ObjectIdentity, srcID)
	}
	if f.existsRel("work/projects") {
		t.Fatal("the source directory is still at its origin after the quarantine")
	}
	// 槽端:同一对象(entry 名下),inode 未变,子树原样。
	slotID, ok := f.slotIdentity(rec.SlotName, trashSlotObject)
	if !ok {
		t.Fatalf("the quarantined tree is missing from its slot %s", rec.SlotName)
	}
	if !slotID.SameObject(srcID) {
		t.Fatalf("slot entry identity = %+v, want the source inode %+v (rename must preserve the inode)", slotID, srcID)
	}
	for _, rel := range []string{"a.txt", "nested/b.txt"} {
		if _, err := os.Stat(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("quarantined child %s: %v", rel, err)
		}
	}

	// restore 出站:单次同 FS rename 回原位,inode 保留。
	back, err := f.svc.RestoreTrash(f.t.Context(), "alice", rec.UID)
	if err != nil {
		t.Fatalf("RestoreTrash(directory): %v", err)
	}
	if back.State != TrashRestored {
		t.Fatalf("restore = %s, want RESTORED", back.State)
	}
	if !f.existsRel("work/projects") {
		t.Fatal("the restored directory is not at its origin")
	}
	backID := f.identity("work/projects")
	if !backID.SameObject(srcID) {
		t.Fatalf("restored identity = %+v, want the original inode %+v (restore must preserve the inode)", backID, srcID)
	}
	if _, err := os.Stat(filepath.Join(f.root, "work", "projects", "a.txt")); err != nil {
		t.Fatalf("restored child a.txt: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.root, "work", "projects", "nested", "b.txt")); err != nil {
		t.Fatalf("restored child nested/b.txt: %v", err)
	}
	// 槽已清扫(恢复腿的独占槽 rmdir)。
	if _, err := os.Stat(f.slotPath(rec.SlotName)); !os.IsNotExist(err) {
		t.Fatalf("the emptied slot must be removed: %v", err)
	}
}

// TestTrashSubmitStillRefusesSymlinkSource 钉 NON_REGULAR 纪律不随目录
// 放开而松动:符号链接源仍是 typed 拒绝(永不跟链隔离逃逸面)。
func TestTrashSubmitStillRefusesSymlinkSource(t *testing.T) {
	f := newTrashFixture(t, Config{})
	f.enable("folder-a")
	f.writeRel("work/target.txt", "payload")
	if err := os.Symlink(filepath.Join(f.root, "work", "target.txt"), filepath.Join(f.root, "work", "link")); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.SubmitTrash(f.t.Context(), TrashRequest{
		RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "work/link",
	})
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("symlink source err = %v, want the typed UNSUPPORTED refusal", err)
	}
	if !f.existsRel("work/link") || !f.existsRel("work/target.txt") {
		t.Fatal("a refused submission must leave the disk untouched")
	}
}

// slotIdentity probes one entry inside a slot (type-agnostic; the returned
// identity carries dev/ino/mtime/size of the object under the name).
func (f *trashFixture) slotIdentity(slotName, name string) (FileIdentity, bool) {
	f.t.Helper()
	st, err := os.Lstat(filepath.Join(f.slotPath(slotName), name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FileIdentity{}, false
		}
		f.t.Fatalf("lstat slot entry %s/%s: %v", slotName, name, err)
	}
	return identityOf(st), true
}
