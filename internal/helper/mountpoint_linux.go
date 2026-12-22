//go:build linux

package helper

// mountpoint_linux.go — mountpoint.ensure 效应的 Linux 生产形状（naslo-
// bt4m）：fd 锚定的 no-follow 操作（actions_filewrite_linux.go 同族纪律，
// naslo-2q1x 的 TOCTOU 收口）。门（gateMountpointTarget 的管理根白名单）
// 与效应不是原子的——授权之后父目录链可能被持父目录写权的一方换成符号
// 链接或异形组件；本动作的 mkdir/chown/读回全部相对 no-follow 钉定的父
// 目录 fd 执行，授权后的路径替换不能重定向效应。
//
// 层级裁决（票面 naslo-bt4m）：挂载根目录是部署自足层（install.sh 预建
// /srv/spaces 并赋服务用户属主），本效应只建 <root>/<name> 叶子——父目
// 录缺席是确定性拒绝（typed，带可操作原因），绝不代建根；叶子目录缺席
// 则建（0755），属主与期望不符则立（幂等，两半都已成立时零写）。
// 写后必观察：收据从锚定 fd 重新读出，属主/位形不符 = typed 拒绝
// （呼叫成功不是证据）。

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// mountpointDirMode 是 ensure 建叶子的权限位：非组写/非他者写下界
// （createdDirMode 同族纪律）+ 他者可遍历/可读——挂载点是根下的寻址面，
// 消费方不都是 root；挂载之后访问面由 fs 根 inode 管，此位形只是挂载前
// 的兜底形状。
const mountpointDirMode = 0o755

// mountpoint.ensure 拒绝侧的 reason token（mount 族封闭词表内的稳定
// token，Details["reason"]）。
const (
	// ReasonMountpointParentAbsent：叶子父目录缺席——挂载根未部署，或
	// 请求路径深于根下一层（产品路径全部 <root>/<name> 单层）。部署
	// 自足归 install.sh，本效应不代建根。
	ReasonMountpointParentAbsent = "MOUNTPOINT_PARENT_ABSENT"
	// ReasonMountpointParentForeign：父目录属主既非 root 又非请求的
	// 服务用户——持父目录的异属主方可整体 rename/替换叶子，在敌意
	// 父目录里建立挂载点是提权形状，typed 拒绝。
	ReasonMountpointParentForeign = "MOUNTPOINT_PARENT_FOREIGN"
)

// ensureMountpointDir 是 mountpoint.ensure 的生产效应：叶子缺席则建
// （mountpointDirMode）、属主与期望不符则立（uid:gid），两半都已成立时
// 零写幂等。收据是写后必观察的读回事实。
func ensureMountpointDir(target string, uid, gid int) (MountpointResult, error) {
	clean := filepath.Clean(target)
	parentDir, base := filepath.Split(clean)
	if base == "" || base == "." || base == ".." {
		return MountpointResult{}, gateRefuse(ReasonTargetNotManaged,
			"mountpoint target %q has no final path component inside a managed root", target)
	}
	parentFD, err := openMountpointParent(parentDir, uid)
	if err != nil {
		return MountpointResult{}, err
	}
	defer func() { _ = unix.Close(parentFD) }()
	var st unix.Stat_t
	err = unix.Fstatat(parentFD, base, &st, unix.AT_SYMLINK_NOFOLLOW)
	created := false
	switch {
	case errors.Is(err, unix.ENOENT):
		// 缺席即建（单层：父目录已在场且过了属主/位形门）。
		if mkErr := unix.Mkdirat(parentFD, base, mountpointDirMode); mkErr != nil {
			return MountpointResult{}, errsFailed(ReasonWriteFailed,
				fmt.Sprintf("create mountpoint %s: %v", target, mkErr))
		}
		created = true
	case err != nil:
		return MountpointResult{}, errsFailed(ReasonStateUnreadable,
			fmt.Sprintf("observe mountpoint %s: %v", target, err))
	default:
		if st.Mode&unix.S_IFMT == unix.S_IFLNK {
			return MountpointResult{}, gateRefuse(ReasonTargetSymlink,
				"mountpoint %s is a symlink; refusing to establish a mountpoint through it", target)
		}
		if st.Mode&unix.S_IFMT != unix.S_IFDIR {
			return MountpointResult{}, gateRefuse(ReasonTargetNotDirectory,
				"mountpoint %s exists and is not a directory", target)
		}
	}
	// 属主建立（幂等）：新建叶（st 为零值）或属主漂移都走 Fchownat；
	// 已是期望属主时零写。AT_SYMLINK_NOFOLLOW：绝不穿过符号链接。
	if created || int(st.Uid) != uid || int(st.Gid) != gid {
		if chownErr := unix.Fchownat(parentFD, base, uid, gid, unix.AT_SYMLINK_NOFOLLOW); chownErr != nil {
			return MountpointResult{}, errsFailed(ReasonWriteFailed,
				fmt.Sprintf("chown mountpoint %s to %d:%d: %v", target, uid, gid, chownErr))
		}
	}
	// 写后必观察：从锚定 fd 重读，属主/位形不符 = typed 拒绝（呼叫
	// 成功不是证据；chown 已发生而读不回 = 结果不明）。
	if err := unix.Fstatat(parentFD, base, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return MountpointResult{}, errsUncertain(ReasonVerifyFailed,
			fmt.Sprintf("re-read mountpoint %s after ensure: %v; the effect may have landed", target, err))
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return MountpointResult{}, gateRefuse(ReasonTargetNotDirectory,
			"mountpoint %s is not a directory after ensure", target)
	}
	if int(st.Uid) != uid || int(st.Gid) != gid {
		return MountpointResult{}, errsFailed(ReasonVerifyFailed,
			fmt.Sprintf("mountpoint %s reads back uid %d gid %d, want %d:%d; refusing to report an unverified effect",
				target, st.Uid, st.Gid, uid, gid))
	}
	return MountpointResult{Target: clean, UID: uid, GID: gid,
		Mode: uint32(st.Mode & 0o7777), Created: created}, nil
}

// openMountpointParent 把叶子的父目录逐段 no-follow 打开(从文件系统根
// 起,O_DIRECTORY|O_NOFOLLOW):符号链接组件全链 typed 拒绝(isSymlink-
// Component 的词形钉,naslo-2q1x);缺席组件按 MOUNTPOINT_PARENT_ABSENT
// 给可操作原因。位形/属主门只落在叶子的直接父目录上(file.write 族同款
// 纪律:checkWriteDir 从受限根起算,根到 "/" 之间的宿主组件只受
// O_NOFOLLOW 约束)——直接父目录是部署建的管理挂载根,持其写权/异属主
// 的一方可以整体 rename 叶子,其下的挂载点建立不开放。
func openMountpointParent(parent string, leafUID int) (int, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, errsFailed(ReasonWriteFailed,
			fmt.Sprintf("open filesystem root for %s: %v", parent, err))
	}
	rel := strings.Trim(filepath.Clean(parent), string(filepath.Separator))
	if rel == "" || rel == "." {
		// 父目录即根本身:叶子必在根直下(管理根白名单已保证目标严格
		// 在某根内,此形状只在根为 / 的部署出现;属主门落在根自身)。
		if err := checkMountpointParentDir(fd, "/", leafUID); err != nil {
			_ = unix.Close(fd)
			return -1, err
		}
		return fd, nil
	}
	parts := strings.Split(rel, string(filepath.Separator))
	for _, part := range parts {
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if openErr != nil {
			symlink := isSymlinkComponent(fd, part, openErr) || errors.Is(openErr, unix.ELOOP)
			_ = unix.Close(fd)
			if symlink {
				return -1, gateRefuse(ReasonPathSymlink,
					"path component %q of %s is a symlink; refusing to follow it", part, parent)
			}
			if errors.Is(openErr, unix.ENOENT) {
				return -1, gateRefuse(ReasonMountpointParentAbsent,
					"the parent directory %s of the mountpoint leaf is missing: the spaces mount root must exist before any chain runs (install.sh creates it and grants the service-user owner); the ensure leg creates the <root>/<name> leaf only", parent)
			}
			return -1, errsFailed(ReasonStateUnreadable,
				fmt.Sprintf("open parent directory component %q of %s: %v", part, parent, openErr))
		}
		last := part == parts[len(parts)-1]
		if last {
			// 直接父目录(部署建的管理挂载根或其内已有目录):位形/属主门。
			if err := checkMountpointParentDir(next, filepath.Join(parent, part), leafUID); err != nil {
				_ = unix.Close(next)
				_ = unix.Close(fd)
				return -1, err
			}
		}
		_ = unix.Close(fd)
		fd = next
	}
	return fd, nil
}

// checkMountpointParentDir 观察叶子的直接父目录:必须真目录(O_NOFOLLOW
// 已挡链接,此处兜位形);组/他者可写拒绝(持写权方可换叶子);属主必须
// 在 {root, 请求的服务用户} 内——异属主方可整体 rename 叶子,裁决见
// openMountpointParent 文件头。
func checkMountpointParentDir(fd int, path string, leafUID int) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return errsFailed(ReasonStateUnreadable,
			fmt.Sprintf("observe parent directory %s: %v", path, err))
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return gateRefuse(ReasonPathNotRegularFile,
			"path component %s is not a directory", path)
	}
	if st.Mode&0o022 != 0 {
		return gateRefuse(ReasonRootUnprotected,
			"directory %s is group/world writable; the party that can write the parent can rename the mountpoint leaf", path)
	}
	if st.Uid != 0 && int(st.Uid) != leafUID {
		return gateRefuse(ReasonMountpointParentForeign,
			"the spaces mount root %s is owned by uid %d, neither root nor the requested service user %d: an out-of-family owner can rename the mountpoint leaf out from under the effect",
			path, st.Uid, leafUID)
	}
	return nil
}
