//go:build linux

package files

// writeface_4hgk_test.go — naslo-4hgk 的红旗钉测:Delete 目录腿的写前身份
// 重证。攻击面:probe(clean) 取得 st.ID 之后、树删的 unlinkat/rmdir 落地
// 之前,共享树内的并发写者(SMB 同树可达)把目录 rmdir+mkdir 换成同名替身
// 树——修前树删腿只做 dev/类型复核不比对锚(批删除 runDelete 在
// executor.go:178 有 !srcID.equal(it.SrcIdentity) 复核,同一产品两个入口
// 纪律不一致),替身树会被整树删除。确定性红:经 fstatatFn 注入缝,在树删
// 腿对该名字的收口 fstat 观察点上执行真实换名,断言 Delete 返回
// VERSION_CONFLICT(与 renameErr 的 errForeignObject 映射同形)且替身树
// 原样存活。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// Test4HGKDeleteDirLegRefusesStandInTree — probe 后、树删收口观察点处把
// doomed 目录换成替身树:Delete 必须 VERSION_CONFLICT 拒绝,替身树必须
// 存活(修前:收口观察只见替身,无身份比对,替身树被整树删除)。
func Test4HGKDeleteDirLegRefusesStandInTree(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.mkdirRel(t, "doomed")
	f.writeRel(t, "doomed/real.txt", "real-tree")

	// 换名替身树:与并发写者同构的真实 rmdir+mkdir(新 inode),替身自带
	// 可观察内容以证明"被删的是替身"。
	swapInStandIn := func() {
		p := filepath.Join(f.root, "doomed")
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "standin.txt"), []byte("stand-in-tree"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// 注入缝:base 名 "doomed" 的第 1 次 fstatat 是 probe(放行),第 2 次
	// 是树删的收口观察——在那里换名,再把替身的真实 stat 诚实上交(不做
	// stat 造假;替身是真实存在的对象,考题是删不删)。
	real := fstatatFn
	armed := false
	swapped := false
	fstatatFn = func(dirfd int, name string) (unix.Stat_t, error) {
		if name == "doomed" {
			if armed {
				armed = false
				swapInStandIn()
				swapped = true
			} else {
				armed = true
			}
		}
		return real(dirfd, name)
	}
	t.Cleanup(func() { fstatatFn = real })

	_, err := f.svc.Delete(context.Background(), "alice", testRootID, "doomed")
	if !swapped {
		t.Fatal("the swap window was never exercised: the seam did not observe the tree-delete probe")
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("Delete against a swapped directory = %v, want VERSION_CONFLICT: the directory leg must re-attest the probe identity before the tree sweep (a stand-in tree is never deleted)", err)
	}
	if got, rerr := os.ReadFile(filepath.Join(f.root, "doomed", "standin.txt")); rerr != nil || string(got) != "stand-in-tree" {
		t.Fatalf("the stand-in tree standing under the name was destroyed: %q err=%v", got, rerr)
	}
}
