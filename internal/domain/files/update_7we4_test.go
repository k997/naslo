//go:build linux

package files

// update_7we4_test.go — naslo-7we4 的红旗钉测:UpdateFile 条件覆盖腿
// (expect!=nil)的同型替身窗口。攻击面:写前重证(fstatAtNoFollow)与最终
// 替换 rename(flags=0 无条件替换)之间的窗口内,共享树内的并发写者
// (SMB/API)把 base 换成同型(普通文件)替身——修前 flags=0 rename 静默
// 销毁替身,版本前置条件在最后一微秒失效;同域其他破坏动词(delete/move/
// publish)都以 RENAME_NOREPLACE+独占名重证封死该窗口,唯独 update 面例外。
//
// 确定性红(顺序模拟):经 fstatatFn 注入缝,在重证观察点处先如实取原对象
// stat、再执行真实换名(替身 = 写临时名 + 原子 rename 顶进 base,新 inode
// 的普通文件),最后交还先前那次真实观察——模拟「重证已完成、替身随后落
// 进 base」的竞窗时序。修前:重证通过后 flags=0 替换把替身毁掉(内容丢
// 失);修后:claim 握手在独占名下复核出替身 → 回搬恢复 + typed
// VERSION_CONFLICT,替身原样存活,现场零残留。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// swapInStandInFile 用真实并发写者的姿势(写临时名 + 原子 rename 顶替)
// 把 rel 换成同型替身:新 inode、自带可观察内容,不是 stat 造假。
func (f *filesFixture) swapInStandInFile(t *testing.T, rel, content string) {
	t.Helper()
	p := filepath.Join(f.root, filepath.FromSlash(rel))
	stage := p + ".standin-tmp"
	if err := os.WriteFile(stage, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(stage, p); err != nil {
		t.Fatal(err)
	}
}

// claimTempsOnDisk 列出夹具根下残留的 claim 握手临时名(.naslo-upd-*)。
func (f *filesFixture) claimTempsOnDisk(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(f.root)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, de := range entries {
		if strings.HasPrefix(de.Name(), updateClaimPrefix) {
			out = append(out, de.Name())
		}
	}
	return out
}

// Test7WE4UpdateRefusesStandInSwappedInReverifyWindow — 第 2 次对 base 的
// 名字观察是写前重证:在该处换入同型替身(交还先前的真实观察)。修前:
// 重证通过后 flags=0 rename 静默毁替身;修后:claim 握手认领到的是替身,
// 独占名下复核不符 → 回搬恢复 + typed VERSION_CONFLICT,替身存活。
func Test7WE4UpdateRefusesStandInSwappedInReverifyWindow(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "doc.txt", "v1 original")
	expect := f.identity(t, "doc.txt")

	real := fstatatFn
	seen := 0
	swapped := false
	fstatatFn = func(dirfd int, name string) (unix.Stat_t, error) {
		if name == "doc.txt" {
			seen++
			if seen == 2 {
				// 先完成重证观察(原对象的真实 stat),再让并发写者换入
				// 替身,最后交还先前那次观察:顺序模拟重证与替换 rename
				// 之间的竞窗。
				st, err := real(dirfd, name)
				if err != nil {
					return st, err
				}
				f.swapInStandInFile(t, "doc.txt", "stand-in body")
				swapped = true
				return st, nil
			}
		}
		return real(dirfd, name)
	}
	t.Cleanup(func() { fstatatFn = real })

	_, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "doc.txt",
		[]byte("my edit"), &expect)
	if !swapped {
		t.Fatal("the swap window was never exercised: the seam did not observe the pre-rename re-verify")
	}
	if got := f.readRel(t, "doc.txt"); got != "stand-in body" {
		t.Fatalf("the stand-in standing under the name was destroyed: %q", got)
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("UpdateFile against a swapped-in stand-in = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if leftovers := f.claimTempsOnDisk(t); len(leftovers) > 0 {
		t.Fatalf("the refused update left claim temps behind: %v", leftovers)
	}
	if leftovers := updateTempsOnDisk(f); len(leftovers) > 0 {
		t.Fatalf("the refused update left staging evidence behind: %v", leftovers)
	}
}

// Test7WE4UpdateUncertainWhenStandInBlocksLanding — 竞窗的另一半:原对象
// 已被认领到独占名(复核通过),并发写者在空出的 base 名上再落同型替
// 身——落名腿必须 NOREPLACE 拒绝(绝不销毁后来者);回搬恢复被替身顶住
// → 效果部分发生,OPERATION_UNCERTAIN,原对象保留在确定性独占名下可循名
// 找回(delete/move 握手 restore-refused 同款结算)。
func Test7WE4UpdateUncertainWhenStandInBlocksLanding(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "doc.txt", "v1 original")
	expect := f.identity(t, "doc.txt")

	real := fstatatFn
	hooked := false
	fstatatFn = func(dirfd int, name string) (unix.Stat_t, error) {
		if !hooked && strings.HasPrefix(name, updateClaimPrefix) {
			hooked = true
			// 独占名下的权威复核:先如实观察(原对象已被认领到此名),
			// 再让并发写者在空出的 base 上落替身,交还先前那次真实观察。
			st, err := real(dirfd, name)
			if err != nil {
				return st, err
			}
			f.swapInStandInFile(t, "doc.txt", "late stand-in")
			return st, nil
		}
		return real(dirfd, name)
	}
	t.Cleanup(func() { fstatatFn = real })

	_, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "doc.txt",
		[]byte("my edit"), &expect)
	if !hooked {
		t.Fatal("the claim window was never exercised: the seam did not observe the claim proof")
	}
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("UpdateFile with a stand-in blocking the landing = %v, want OPERATION_UNCERTAIN", err)
	}
	if got := f.readRel(t, "doc.txt"); got != "late stand-in" {
		t.Fatalf("the late stand-in standing under the name was disturbed: %q", got)
	}
	temps := f.claimTempsOnDisk(t)
	if len(temps) != 1 {
		t.Fatalf("claim temps = %v, want exactly the preserved original", temps)
	}
	if got, rerr := os.ReadFile(filepath.Join(f.root, temps[0])); rerr != nil || string(got) != "v1 original" {
		t.Fatalf("the preserved original under %s = %q err=%v, want the original content", temps[0], got, rerr)
	}
	if leftovers := updateTempsOnDisk(f); len(leftovers) > 0 {
		t.Fatalf("the failed landing left staging evidence behind: %v", leftovers)
	}
}

// Test7WE4UpdateClaimLeavesNoResidueOnSuccess — 正常条件覆盖走完 claim
// 握手(认领→复核→落名→撤除)后:目标名上是新内容,claim 临时名与
// staging 暂存都零残留。
func Test7WE4UpdateClaimLeavesNoResidueOnSuccess(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "doc.txt", "v1")
	id := f.identity(t, "doc.txt")
	if _, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "doc.txt",
		[]byte("v2"), &id); err != nil {
		t.Fatalf("UpdateFile: %v", err)
	}
	if got := f.readRel(t, "doc.txt"); got != "v2" {
		t.Fatalf("content was not replaced: %q", got)
	}
	if leftovers := f.claimTempsOnDisk(t); len(leftovers) > 0 {
		t.Fatalf("the update left claim temps behind: %v", leftovers)
	}
	if leftovers := updateTempsOnDisk(f); len(leftovers) > 0 {
		t.Fatalf("the update left staging evidence behind: %v", leftovers)
	}
}
