package helper

// backing_identity_test.go — 身份观察/同一性判定的语义钉测(naslo-3k52v)。
// 效应腿(nvmet/targetcli 的 enable 窗口复核)因 configfs 根校验拒绝普通
// 目录(checkNvmetRoot)不可单测,端到端钉测归 tests/vm 实机轮;本文件钉
// 的是判定轴本身——块设备比 rdev、普通文件比 (dev,ino)、形状漂移拒判、
// 换靶文件同名的 inode 漂移可检出。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBackingIDStableAcrossObservations(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "backing.img")
	if err := os.WriteFile(p, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := statBackingID(p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := statBackingID(p)
	if err != nil {
		t.Fatal(err)
	}
	same, err := a.same(b)
	if err != nil || !same {
		t.Fatalf("same-path observations disagree: same=%v err=%v", same, err)
	}
}

func TestBackingIDDetectsSwappedObject(t *testing.T) {
	// 换靶向量:同名路径下的对象被整体替换(旧 inode 消失、新 inode 顶
	// 名)——两次观察的 (dev,ino) 不同,即使路径词形与形状都没变。
	dir := t.TempDir()
	p := filepath.Join(dir, "backing.img")
	if err := os.WriteFile(p, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	pre, err := statBackingID(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	post, err := statBackingID(p)
	if err != nil {
		t.Fatal(err)
	}
	same, err := pre.same(post)
	if err != nil {
		t.Fatal(err)
	}
	if same {
		t.Fatal("a replaced object (fresh inode, same path and shape) must not compare as the same backing")
	}
}

func TestBackingIDFollowsSymlinkSwap(t *testing.T) {
	// 符号链接换靶:路径是稳定词形,链接目标被换——stat 跟随链接,两次
	// 观察解析到不同目标 inode,可检出。
	dir := t.TempDir()
	t1 := filepath.Join(dir, "t1.img")
	t2 := filepath.Join(dir, "t2.img")
	if err := os.WriteFile(t1, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(t2, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "backing")
	if err := os.Symlink(t1, link); err != nil {
		t.Fatal(err)
	}
	pre, err := statBackingID(link)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t2, link); err != nil {
		t.Fatal(err)
	}
	post, err := statBackingID(link)
	if err != nil {
		t.Fatal(err)
	}
	same, err := pre.same(post)
	if err != nil {
		t.Fatal(err)
	}
	if same {
		t.Fatal("a re-pointed symlink (same path word, different target) must not compare as the same backing")
	}
}

func TestBackingIDRejectsShapeDrift(t *testing.T) {
	// 既非 regular 又非 block 的形状不参与同一性判定(错误上抛)——目录
	// 顶替文件的换靶不以「形状不同但同判」糊弄过去。
	dir := t.TempDir()
	p := filepath.Join(dir, "backing")
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := statBackingID(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.same(a); err == nil {
		t.Fatal("a directory-shaped observation must refuse the identity judgment, not pass it")
	}
}

func TestSameBackingIdentityTwoPaths(t *testing.T) {
	// 既有 sameBackingIdentity 的两路径同刻语义随重构保持:同文件硬链
	// 同一,不同文件不同。
	dir := t.TempDir()
	a := filepath.Join(dir, "a.img")
	b := filepath.Join(dir, "b.img")
	if err := os.WriteFile(a, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}
	same, err := sameBackingIdentity(a, a)
	if err != nil || !same {
		t.Fatalf("same path: same=%v err=%v", same, err)
	}
	same, err = sameBackingIdentity(a, b)
	if err != nil || same {
		t.Fatalf("different files: same=%v err=%v", same, err)
	}
}
