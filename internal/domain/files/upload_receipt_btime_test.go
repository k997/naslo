// upload_receipt_btime_test.go — SameObject 的 btime 复用感知判定钉
// (naslo-6tbiy):ext4 会在同名换出后立刻复用刚释放的 inode 号(GitHub
// runner 实证,宿主 FS 行为不可编程复现),同对象判定必须靠合成身份对
// 钉死「两侧都有 btime 时必须相等」;0 = 未知(不报 STATX_BTIME 的文件
// 系统/legacy 行),按既有 dev+ino 落回,不弱化。
package files

import "testing"

func TestSameObjectBtimeReuseAwareness(t *testing.T) {
	t.Run("same dev+ino with different birth times is a replacement, not the same object", func(t *testing.T) {
		receipt := FileIdentity{Dev: 7, Ino: 42, BtimeNs: 1_000}
		swappedIn := FileIdentity{Dev: 7, Ino: 42, BtimeNs: 2_000}
		if receipt.SameObject(swappedIn) {
			t.Fatal("a reused inode number with a fresh birth time must not compare as the same object")
		}
		if swappedIn.SameObject(receipt) {
			t.Fatal("SameObject must be symmetric in the birth-time clause")
		}
	})
	t.Run("same dev+ino+birth time is the same object", func(t *testing.T) {
		a := FileIdentity{Dev: 7, Ino: 42, BtimeNs: 1_000}
		b := FileIdentity{Dev: 7, Ino: 42, BtimeNs: 1_000}
		if !a.SameObject(b) {
			t.Fatal("the same object observed twice must compare as the same")
		}
	})
	t.Run("an unknown birth time on either side falls back to dev+ino", func(t *testing.T) {
		known := FileIdentity{Dev: 7, Ino: 42, BtimeNs: 1_000}
		legacy := FileIdentity{Dev: 7, Ino: 42}
		if !known.SameObject(legacy) || !legacy.SameObject(known) {
			t.Fatal("a missing birth-time half (no-STATX_BTIME fs or legacy row) is never a mismatch")
		}
		if !(FileIdentity{Dev: 7, Ino: 42}).SameObject(FileIdentity{Dev: 7, Ino: 42}) {
			t.Fatal("both halves unknown keeps the legacy dev+ino verdict")
		}
	})
	t.Run("dev+ino mismatch stays a mismatch regardless of birth times", func(t *testing.T) {
		a := FileIdentity{Dev: 7, Ino: 42, BtimeNs: 1_000}
		b := FileIdentity{Dev: 7, Ino: 43, BtimeNs: 1_000}
		if a.SameObject(b) {
			t.Fatal("a different inode is a different object, birth time or not")
		}
	})
}
