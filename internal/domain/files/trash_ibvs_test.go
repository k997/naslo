//go:build linux

package files

// trash_ibvs_test.go — naslo-ibvs 钉测:moveAnchored 首腿 ENOENT『零移动』
// 契约(writefs.go)被两个调用方丢弃的形状。.naslo-trash 物理在共享树内
// (SMB 可直触),ACTIVE 条目的 entry 缺失、锚定后源被外部删都是现实可达:
//
//   - 恢复侧:entry 物理缺失时 RestoreTrash 不得落成功路径(修前:虚假
//     RESTORED + removeSlotDirChecked 销毁 slot 目录证据)。期望
//     TRASH_NOT_ACTIVE、行保持 ACTIVE(交 RecoverTrash Uncertain 臂)、
//     slot 保留。
//   - 入站侧:BeforeTrashRename 钩子内删源(锚定后、rename 前的确定性
//     注入,无竞速)时 SubmitTrash 不得落 ACTIVE(修前:虚假在册 + 空
//     slot)。期望 SOURCE_MISSING typed 拒绝、行 ABANDONED、slot 清除。

import (
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

// TestRestoreEntryPhysicallyMissingRefusesNotActive:ACTIVE 条目的 slot
// entry 被外部删(SMB 直触/清理腿中断)。恢复必须 typed 拒绝并把判定交还
// 恢复观察——绝不虚构一次从未发生的恢复,绝不销毁 slot inode 锚。
func TestRestoreEntryPhysicallyMissingRefusesNotActive(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.enable("folder-a")

	rec := f.trash("folder-a", "work/vanished-entry.txt", "quarantined-bytes")
	// The externally-deleted quarantine entry: the slot directory stays, the
	// object name is gone.
	f.removeRel(trashEntryRel(rec.SlotName, rec.ObjectName))

	_, err := f.svc.RestoreTrash(t.Context(), "alice", rec.UID)
	if !errs.Is(err, CodeTrashNotActive) {
		t.Fatalf("restore err = %v, want TRASH_NOT_ACTIVE (the quarantined object is missing; re-observation required)", err)
	}
	if row := f.row(rec.UID); row.State != TrashActive {
		t.Fatalf("row state after the refused restore = %s, want ACTIVE (recovery re-judges along both ends)", row.State)
	}
	if _, serr := os.Stat(f.slotPath(rec.SlotName)); serr != nil {
		t.Fatalf("the slot directory evidence was destroyed by the refused restore: %v", serr)
	}
}

// TestSubmitTrashSourceVanishedBeforeRenameSettlesAbandoned:锚定后、rename
// 前,源被外部删(钩子内 os.Remove 的确定性注入)。『零移动』是权威事实:
// intent 落 ABANDONED、独占 slot 清除、提交答 SOURCE_MISSING typed 拒绝
// ——绝不冒充 ACTIVE(对象在回收站)。
func TestSubmitTrashSourceVanishedBeforeRenameSettlesAbandoned(t *testing.T) {
	const srcRel = "work/external-delete.txt"
	var f *trashFixture
	f = newTrashFixture(t, Config{
		Hooks: Hooks{BeforeTrashRename: func(string) error {
			// The deterministic window: the anchor was pinned, the rename has
			// not run — the source is externally deleted here.
			return os.Remove(filepath.Join(f.root, filepath.FromSlash(srcRel)))
		}},
	})
	f.enable("folder-a")
	f.writeRel(srcRel, "anchored-then-deleted")

	_, err := f.svc.SubmitTrash(f.t.Context(), TrashRequest{
		RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: srcRel,
	})
	if !errs.Is(err, CodeSourceMissing) {
		t.Fatalf("submit err = %v, want SOURCE_MISSING typed refusal", err)
	}
	rows := f.rowsInState(TrashAbandoned)
	if len(rows) != 1 {
		t.Fatalf("ABANDONED rows = %d, want 1 (the authoritative nothing-moved)", len(rows))
	}
	if rows[0].ErrorCode != CodeSourceMissing {
		t.Fatalf("ABANDONED evidence code = %s, want %s", rows[0].ErrorCode, CodeSourceMissing)
	}
	if _, serr := os.Stat(f.slotPath(rows[0].SlotName)); !os.IsNotExist(serr) {
		t.Fatalf("the abandoned intent's exclusive slot survived: %v", serr)
	}
	if len(f.rowsInState(TrashActive)) != 0 {
		t.Fatal("an intent whose source vanished mid-window is listed ACTIVE (a false in-quarantine receipt)")
	}
}
