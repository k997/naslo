//go:build linux

package helper

// 写根目录链的属主纪律钉测（naslo-gd7h）：checkWriteDir/
// checkWriteAncestorDir 此前只查 022 位——sticky 可写祖先（/tmp 类）下
// 非特权本地用户可预建攻击者属主 0755 写根，root/位检查全过，helper 以
// root 向攻击者属主目录写入，属主可事后 rename/替换落盘文件。修复对齐
// nvmet 族先例（actions_nvmet.go checkNoSymlinkPath）：链上每个目录的
// 属主必须 ∈ {root, euid}；root+sticky 祖先豁免语义不变（豁免本就要求
// root 属主）。受控写自建目录（createdDirMode 0755）属主恒为 euid，
// 不受影响。
//
// 测试身份：root 环境直接 chown 铸「异属主」目录；非 root 铸不了
// （chown 需特权），以 writeDirOwnerEUID seam 把进程身份钉为他人——
// 目录属主（当前 euid）相对该身份即异属主，同一谓词的确定性钉测。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// foreignOwnedDir 让 dir 对属主纪律呈现「属主 ∉ {0, euid}」：root 直接
// chown 到陌生 uid；非 root 以 writeDirOwnerEUID seam 把进程身份钉为
// euid+1（≠0、≠属主）。返回还原函数。
func foreignOwnedDir(t *testing.T, dir string) func() {
	t.Helper()
	if os.Geteuid() == 0 {
		if err := os.Chown(dir, 31337, -1); err != nil {
			t.Fatalf("chown %s to a foreign uid (root arm): %v", dir, err)
		}
		return func() {}
	}
	prev := writeDirOwnerEUID
	writeDirOwnerEUID = func() int { return os.Geteuid() + 1 }
	return func() { writeDirOwnerEUID = prev }
}

func openDirFD(t *testing.T, dir string) int {
	t.Helper()
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("open %s: %v", dir, err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	return fd
}

func mustRefuseRootUnprotected(t *testing.T, err error) {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != ReasonRootUnprotected {
		t.Fatalf("err = %v, want typed %s with reason %s", err, CodeHelperGateRefused, ReasonRootUnprotected)
	}
}

func TestWriteDirChainOwnerDiscipline(t *testing.T) {
	t.Run("owner in {root, euid} passes both checks (normal write root)", func(t *testing.T) {
		dir := t.TempDir() // 属主 = euid（root 环境 = 0），同在白名单
		if err := checkWriteDir(openDirFD(t, dir), dir); err != nil {
			t.Fatalf("euid-owned write root refused: %v", err)
		}
		if err := checkWriteAncestorDir(openDirFD(t, dir), dir); err != nil {
			t.Fatalf("euid-owned ancestor refused: %v", err)
		}
	})

	t.Run("foreign-owned 0755 write root is refused (typed ROOT_UNPROTECTED)", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		restore := foreignOwnedDir(t, dir)
		defer restore()
		mustRefuseRootUnprotected(t, checkWriteDir(openDirFD(t, dir), dir))
	})

	t.Run("foreign-owned ancestor is refused", func(t *testing.T) {
		dir := t.TempDir()
		restore := foreignOwnedDir(t, dir)
		defer restore()
		mustRefuseRootUnprotected(t, checkWriteAncestorDir(openDirFD(t, dir), dir))
	})

	t.Run("root-owned sticky ancestor stays allowed (exemption semantics preserved)", func(t *testing.T) {
		// 非 root 铸不出 root 属主目录；/tmp 即该形状，本包全部写根测试
		// 都挂在它下面，套件整体已在钉。root 环境显式铸一枚再逐字断言。
		if os.Geteuid() != 0 {
			t.Skip("minting a root-owned sticky ancestor needs privileges; the /tmp shape is exercised by the whole suite")
		}
		// os.Chmod 吃的是 fs.FileMode，sticky 是 ModeSticky（1<<20），
		// 不是 Unix 八进制 0o1000——传 0o1777 时该位在 FileMode 里是无意
		// 义位，被静默丢弃（无 err、落成 0777）：铸出的"sticky 祖先"根
		// 本没有 sticky 位，checkWriteAncestorDir 的组/世界可写臂反而正
		// 确拒绝，豁免语义从未被钉到（naslo-6tbiy；euid==0 的容器环境必
		// 现，非 root 环境本子测 skip，故开发机全绿）。
		dir := t.TempDir()
		if err := os.Chmod(dir, os.ModeSticky|0o777); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		if err := checkWriteAncestorDir(openDirFD(t, dir), dir); err != nil {
			t.Fatalf("root-owned sticky ancestor refused: %v", err)
		}
	})
}

// TestControlledWriteForeignOwnerRootRefused 端到端钉「预建异属主写根」：
// 门（gateWritePath）不查属主，0755 真目录照过；拒绝必须发生在效应期的
// fd 逐段核查，且零落盘。
func TestControlledWriteForeignOwnerRootRefused(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "attacker-prebuilt")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	restore := foreignOwnedDir(t, root)
	defer restore()
	r := NewRegistry()
	if _, err := r.RegisterFileWriteFamily([]string{root}); err != nil {
		t.Fatal(err)
	}
	entry, ok := r.lookup(ActionFileWrite)
	if !ok {
		t.Fatal("file.write not registered")
	}
	target := filepath.Join(root, "smb.conf")
	eff, err := entry.prepare([]byte(fmt.Sprintf(`{"path":%q,"content":%q}`, target, "aGk="))) // "hi"
	if err != nil {
		t.Fatalf("prepare (the gate must pass a real 0755 directory): %v", err)
	}
	_, err = eff.direct(context.Background())
	mustRefuseRootUnprotected(t, err)
	if _, serr := os.Lstat(target); !errors.Is(serr, os.ErrNotExist) {
		t.Fatalf("a refused write must not create the target, stat err = %v", serr)
	}
}
