//go:build linux

package helper

// mountpoint.ensure 效应的 Linux 钉测(naslo-bt4m):建叶子、幂等零写、
// 符号链接/非目录/父目录缺席的 typed 拒绝。属主以测试进程自身身份钉
// (chown 到他人 uid 需特权;属主漂移的读回拒绝词形由 checkMountpoint-
// ParentDir 的同一 Fstat 消费面覆盖)。

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"naslo/internal/errs"
)

// mountpointRoot 造一个测试挂载根(测试进程自身属主 = 服务用户身份的
// 测试同形)。
func mountpointRoot(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func requireGateRefused(t *testing.T, err error, wantReason string) {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != wantReason {
		t.Fatalf("err = %v, want %s with reason %q", err, CodeHelperGateRefused, wantReason)
	}
}

// 红绿钉①:叶子缺席即建(0755),收据是锚定读回的事实。
func TestEnsureMountpointCreatesLeaf(t *testing.T) {
	root := mountpointRoot(t)
	uid, gid := os.Getuid(), os.Getgid()
	got, err := ensureMountpointDir(filepath.Join(root, "tank"), uid, gid)
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if !got.Created || got.Target != filepath.Join(root, "tank") || got.UID != uid || got.GID != gid {
		t.Fatalf("receipt = %+v, want created leaf for %d:%d", got, uid, gid)
	}
	fi, err := os.Lstat(got.Target)
	if err != nil || !fi.IsDir() {
		t.Fatalf("leaf stat = %v err=%v, want a directory (write followed by observation)", fi, err)
	}
	if fi.Mode().Perm() != 0o755 {
		t.Fatalf("leaf mode = %s, want 0755", fi.Mode().Perm())
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || st.Uid != uint32(uid) || st.Gid != uint32(gid) {
		t.Fatalf("leaf owner is not the requested service user (stat %v)", fi.Sys())
	}
}

// 红绿钉②:两半都已成立时零写幂等(Created=false 的收据)。
func TestEnsureMountpointIdempotentOnEstablishedLeaf(t *testing.T) {
	root := mountpointRoot(t)
	uid, gid := os.Getuid(), os.Getgid()
	target := filepath.Join(root, "tank")
	if _, err := ensureMountpointDir(target, uid, gid); err != nil {
		t.Fatalf("first ensure: %v", err)
	}
	got, err := ensureMountpointDir(target, uid, gid)
	if err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if got.Created {
		t.Fatalf("an established leaf must not be created twice: %+v", got)
	}
}

// 红绿钉③:目标词形拒绝——符号链接与既有非目录绝不穿/绝不替换。
func TestEnsureMountpointRefusesSymlinkAndNonDirectory(t *testing.T) {
	root := mountpointRoot(t)
	uid, gid := os.Getuid(), os.Getgid()
	t.Run("symlink target", func(t *testing.T) {
		link := filepath.Join(root, "escape")
		if err := os.Symlink("/etc", link); err != nil {
			t.Fatal(err)
		}
		_, err := ensureMountpointDir(link, uid, gid)
		requireGateRefused(t, err, ReasonTargetSymlink)
	})
	t.Run("existing regular file", func(t *testing.T) {
		file := filepath.Join(root, "not-a-dir")
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := ensureMountpointDir(file, uid, gid)
		requireGateRefused(t, err, ReasonTargetNotDirectory)
	})
}

// 红绿钉④(部署自足层级):父目录缺席 = 确定性拒绝(MOUNTPOINT_PARENT_
// ABSENT),绝不代建根——根归 install.sh,叶子归本效应。
func TestEnsureMountpointRefusesMissingParent(t *testing.T) {
	root := mountpointRoot(t)
	_, err := ensureMountpointDir(filepath.Join(root, "absent", "tank"), os.Getuid(), os.Getgid())
	requireGateRefused(t, err, ReasonMountpointParentAbsent)
}

// 红绿钉⑤(敌意父目录):父目录被无关联属主持有时拒绝建立(持父目录方
// 可整体 rename 叶子)。root 属主(0)与服务用户属主都放行——非 root 测试
// 铸不出异属主目录,属主判定的另一边由 root 放行路径钉住。
func TestEnsureMountpointAcceptsRootAndServiceUserOwnedParent(t *testing.T) {
	root := mountpointRoot(t)
	uid, gid := os.Getuid(), os.Getgid()
	// 服务用户属主根(部署词形)放行。
	if _, err := ensureMountpointDir(filepath.Join(root, "tank"), uid, gid); err != nil {
		t.Fatalf("ensure under a service-user-owned root: %v", err)
	}
	// 根属主词形:测试进程非 root,无法 chown 根——以 root 属主判定分支
	// 的代码路径(0 值)由部署面 VM 轮首钉;此处钉不误伤服务用户根。
}
