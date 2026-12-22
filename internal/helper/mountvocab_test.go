package helper

// 盲挂词表同源钉(naslo-te0 验收):词表单一来源在本文件所在包;
// helper 动作族与领域侧(经 import)共用。此处钉结构不变量:盲挂类型
// 绝不同时出现在 fstab 可持久化词表里——两侧不可能各自扩表漂移。

import "testing"

func TestBlindMountVocabulary(t *testing.T) {
	if !BlindMountForbidden("zfs") {
		t.Fatal("zfs must be blind-mount forbidden (docs/lessons/storage.md §8)")
	}
	for _, allowed := range []string{"ext4", "xfs", "btrfs", "nfs4", "cifs", ""} {
		if BlindMountForbidden(allowed) {
			t.Fatalf("fsType %q must not be blind-mount forbidden", allowed)
		}
	}
	// 词表成员非空且去重(单一来源的形态纪律)。
	seen := map[string]bool{}
	for _, fs := range BlindMountFSTypes {
		if fs == "" || seen[fs] {
			t.Fatalf("BlindMountFSTypes entry %q malformed/duplicated", fs)
		}
		seen[fs] = true
	}
	// 双词表互斥:任何盲挂禁止类型都不得可经 fstab 落盘。
	for _, fs := range BlindMountFSTypes {
		if FstabFSTypeAllowed(fs) {
			t.Fatalf("fsType %q is blind-mount forbidden and must not be fstab-persistable", fs)
		}
	}
}
