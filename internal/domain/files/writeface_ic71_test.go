//go:build linux

package files

// writeface_ic71_test.go — naslo-ic71 removeUnder 同设备同类型换名竞态的
// 红/绿钉测(delete/move 族 token 握手同款「以打开的对象为准」纪律在树删
// 路径的落点)。
//
// 攻击面:removeUnder 先 fstatAtNoFollow(dir.fd, name) 预验 dev,再
// openDirSegment 打开并遍历删除;两次名字解析之间,共享树内的并发写者
// (SMB)把名字 rename 换成同设备的另一目录——dev 复验拦不住同设备同类型
// 替换,删的是替换目录的内容。确定性红:经 fstatatFn 注入缝把预验观测换
// 成同 dev、同类型、不同 ino 的对象(预验时名字下站着 A,打开时站着磁盘
// 上真实存在的 B);无 inode 一致性核验的实现无从发现 A≠B,直接清空 B 的
// 内容——红测断言 typed 拒绝且 B 的内容原封不动,修前逐字红。

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// TestRemoveUnderRefusesSameDeviceSwappedDirectory:预验与打开之间名字被
// 换成同设备同类型的另一目录 → 打开对象与预验观测 dev+ino 不一致 →
// typed 拒绝(errForeignObject,与 delete/move 身份腿同款标记),替换目录
// 内容一字不动。
func TestRemoveUnderRefusesSameDeviceSwappedDirectory(t *testing.T) {
	root := t.TempDir()
	// 磁盘上真实存在的「替换目录」:打开时刻名字下站着的 B。它的内容
	// 是断言面——拒绝发生后一个字节都不能动。
	if err := os.MkdirAll(filepath.Join(root, "keep", "victim"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep", "victim", "inner.bin"), []byte("replacement-tree-content"), 0o600); err != nil {
		t.Fatal(err)
	}

	r, err := OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// 注入缝(红测的确定性机制):第一次按名预验 "victim" 时,观测到
	// 同 dev、同类型、不同 ino 的对象——即预验与打开之间发生了同设备
	// 换名(名字从 A 换到磁盘上的 B)。openDirSegment 的 fstat 取在打开
	// 的 fd 上(B 的真实身份),与预验观测对照。
	probed := false
	real := fstatatFn
	fstatatFn = func(dirfd int, name string) (unix.Stat_t, error) {
		st, err := real(dirfd, name)
		if err == nil && name == "victim" && !probed {
			probed = true
			st.Ino++
		}
		return st, err
	}
	t.Cleanup(func() { fstatatFn = real })

	budget := maxRecursiveDeleteEntries
	err = removeTreeAnchored(r, "keep/victim", &budget)
	if !errors.Is(err, errForeignObject) {
		t.Fatalf("tree delete on a same-device swapped directory = %v, want the typed foreign-object refusal: the opened object must be the probed object (dev+ino) before anything under it is destroyed", err)
	}
	if got, rerr := os.ReadFile(filepath.Join(root, "keep", "victim", "inner.bin")); rerr != nil || string(got) != "replacement-tree-content" {
		t.Fatalf("the replacement directory's content was destroyed: %q err=%v", got, rerr)
	}
}
