//go:build linux

package api

import "testing"

// TestObjectIdentitySameBtimeReuseAwareness 钉目录代际判定的 btime 半边
// (naslo-6tbiy):ext4 快速复用刚释放的 inode 号,同目录名的换入目录
// dev+ino 判同会把换入代际误认签发代际,410 RESCAN 不发;两侧都有 btime
// 时必须相等。宿主 FS 行为不可编程复现,以合成身份对钉死;0 = 未知半边
// (不报 STATX_BTIME 的文件系统/旧词形 cursor),按既有 dev+ino 落回。
func TestObjectIdentitySameBtimeReuseAwareness(t *testing.T) {
	receipt := ObjectIdentity{Dev: 7, Ino: 42, BtimeNs: 1_000}
	swapped := ObjectIdentity{Dev: 7, Ino: 42, BtimeNs: 2_000}
	if receipt.same(swapped) || swapped.same(receipt) {
		t.Fatal("a reused inode number with a fresh birth time must not compare as the same directory incarnation")
	}
	if !(ObjectIdentity{Dev: 7, Ino: 42, BtimeNs: 1_000}).same(ObjectIdentity{Dev: 7, Ino: 42, BtimeNs: 1_000}) {
		t.Fatal("the same directory observed twice must compare as the same")
	}
	legacy := ObjectIdentity{Dev: 7, Ino: 42}
	if !receipt.same(legacy) || !legacy.same(receipt) {
		t.Fatal("a missing birth-time half (old-word cursor / no-STATX_BTIME fs) is never a mismatch")
	}
}
