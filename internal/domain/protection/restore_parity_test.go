package protection

// restore_parity_test.go — 恢复面保留命名空间词表与 files 数据面的 parity
// 钉测(naslo-9hc92):reservedNamespaceSegments 是 files.IsReservedSegment
// (datapath.go reservedSegmentNames)在本域的镜像——发布进保留命名空间的
// 字节在 files 读写面任意深度不可寻址,恢复受理即拒(与 files 解压面
// cleanMemberName 拒保留段成员同一语义)。域间不建生产 import(域隔离),
// 两侧一致性在此钉死:任一侧扩词而另一侧未跟,本测试红。
// 先例:helper 的 smb path 值门镜像 providers/smb renderer 谓词的 parity
// 钉测(naslo-uakee ①)。

import (
	"strings"
	"testing"

	"naslo/internal/domain/files"
)

// TestReservedNamespaceSegmentsMirrorFilesVocabulary 钉双侧逐词相等:
// files.IsReservedSegment 是唯一事实源,本域词表是它的镜像。
func TestReservedNamespaceSegmentsMirrorFilesVocabulary(t *testing.T) {
	corpus := []string{
		".zfs", "snapshot", ".naslo-staging", ".naslo-trash",
		".zfs-snapshot", "snapshots", ".naslo", "zfs", "",
		".ZFS", "Snapshot", "SNAPSHOT", ".naslo-TRASH",
		"ordinary", "a.txt", "...", "..",
	}
	for _, name := range corpus {
		want := files.IsReservedSegment(name)
		if got := reservedNamespaceSegments[name]; got != want {
			t.Fatalf("segment %q: protection mirror = %v, files.IsReservedSegment = %v (词表漂移)", name, got, want)
		}
	}
}

// TestValidateRelPathRejectsReservedNamespacesAtAnyDepth 钉受理即拒的
// 段级语义:保留名作为任意深度的段都拒绝(首段、嵌套段、尾段),普通
// 名字(包括拼近词)放行。
func TestValidateRelPathRejectsReservedNamespacesAtAnyDepth(t *testing.T) {
	for _, rel := range []string{
		".naslo-trash", ".naslo-trash/child", "a/b/.naslo-trash/x.txt",
		".naslo-staging", "docs/.naslo-staging",
		".zfs/snapshot/now", "snapshot", "x/snapshot/y",
	} {
		if err := validateRelPath(rel); err == nil {
			t.Fatalf("rel %q: reserved-namespace path admitted", rel)
		}
	}
	for _, rel := range []string{
		"docs/a.txt", "a/snapshotz/b", "not-trash/.naslo-trash-ish",
	} {
		if err := validateRelPath(rel); err != nil {
			t.Fatalf("rel %q: ordinary path refused: %v", rel, err)
		}
	}
	if !strings.HasPrefix("snapshot/x", "snapshot") {
		t.Fatal("unreachable")
	}
}

// TestDecidableRefusesReservedNamespaceCoverage 钮覆盖准入汇合点:内部
// 恢复(restore_service.go:248/restore.go:422)、快照恢复覆盖走查
// (snapshot_restore.go 对每节点 decidable)、外接仓库投影
// (external_restore.go:300)三腿全部经 decidable——含保留段条目的覆盖
// 在准入即拒,受理后不会进入任何发布计划。
func TestDecidableRefusesReservedNamespaceCoverage(t *testing.T) {
	mode := uint32(0o644)
	err := decidable([]ManifestItem{
		{RelativePath: "docs/a.txt", Type: "file", Size: 3, Mode: &mode},
		{RelativePath: "docs/.naslo-trash/entry", Type: "file", Size: 4, Mode: &mode},
	})
	if err == nil {
		t.Fatal("coverage carrying a reserved-namespace node was admitted")
	}
	if !strings.Contains(err.Error(), "reserved Storage namespace") {
		t.Fatalf("refusal reason = %v, want the reserved-namespace word", err)
	}
	// 合法覆盖不受影响。
	if err := decidable([]ManifestItem{
		{RelativePath: "docs/a.txt", Type: "file", Size: 3, Mode: &mode},
		{RelativePath: "docs/sub", Type: "dir", Mode: &mode},
	}); err != nil {
		t.Fatalf("ordinary coverage refused: %v", err)
	}
}
