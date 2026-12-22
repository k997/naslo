//go:build linux

package helper

// mountprobe_linux.go — mount 目标身份锚定与效应后重走的 Linux 生产形状
// （naslo-yp2s）：从文件系统根起逐段 O_DIRECTORY|O_NOFOLLOW 打开目标词形
// （filewrite_linux openAbsoluteWriteDir / mountpoint_linux
// openMountpointParent 同族姿势，naslo-2q1x 的 TOCTOU 收口），任何时刻
// 不跟随符号链接。走链是 helper 自身的一次观察：所见即锚定/比对的事实，
// 不做任何路径重解析（EvalSymlinks 一类会把换靶解析认账，读回失效）。

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// walkMountTargetIdentity 把 target 词形从根逐段 no-follow 走到底，Fstat
// 最终目录返回内核身份。可分类终态：任一组件 ENOENT → (nil,
// errMountTargetAbsent)；任一组件是符号链接 → (nil, errMountTargetSymlink)
// （内核对 O_NOFOLLOW|O_DIRECTORY 打开符号链接的 errno 在 ELOOP 与
// ENOTDIR 间漂移，isSymlinkComponent 的 AT_SYMLINK_NOFOLLOW stat 钉死
// 词形）；其余错误（含真非目录组件的 ENOTDIR、权限、IO）带上下文原样
// 上抛，由调用方按相位裁决。
func walkMountTargetIdentity(target string) (*mountTargetIdentity, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open filesystem root for %s: %v", target, err)
	}
	rel := strings.Trim(filepath.Clean(target), string(filepath.Separator))
	if rel == "" || rel == "." {
		// 目标词形即根目录（门期的遮蔽矩阵会先拒绝它——根非空且是挂载
		// 点；走链仍按词形如实返回根的身份，不特判放行形状）。
		id, statErr := identityAt(fd, target)
		_ = unix.Close(fd)
		return id, statErr
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if openErr != nil {
			symlink := isSymlinkComponent(fd, part, openErr) || errors.Is(openErr, unix.ELOOP)
			_ = unix.Close(fd)
			if symlink {
				return nil, fmt.Errorf("%w: component %q of %s", errMountTargetSymlink, part, target)
			}
			if errors.Is(openErr, unix.ENOENT) {
				return nil, fmt.Errorf("%w: %q (%v)", errMountTargetAbsent, target, openErr)
			}
			return nil, fmt.Errorf("open component %q of %s: %v", part, target, openErr)
		}
		_ = unix.Close(fd)
		fd = next
	}
	id, statErr := identityAt(fd, target)
	_ = unix.Close(fd)
	return id, statErr
}

// identityAt 读出已打开目录 fd 的内核身份（Fstat 事实，不再触碰路径）。
func identityAt(fd int, target string) (*mountTargetIdentity, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return nil, fmt.Errorf("stat %s after the no-follow walk: %v", target, err)
	}
	// btime 补读(naslo-6tbiy):statx 直接读 fd 钉住的对象——就是锚定那
	// 次解析,无二次路径解析窗;不报 btime 的文件系统保持 0,sameAs 回落
	// dev+ino。
	btime, _ := statxBtimeFd(fd)
	return &mountTargetIdentity{Dev: uint64(st.Dev), Ino: uint64(st.Ino), Btime: btime}, nil
}

// deviceMatches 报告身份的设备号是否就是给定的内核 maj:min（mountinfo
// 字段 3 的词形）。st_dev 的 glibc huge 编码经 unix.Major/Minor 解出与
// mountinfo 同源的设备号——效应后读回用它核对「词形解析进恰是表所记录
// 的那次挂载」（verifyMountedTarget 的设备对应腿；VM 实机核对项见
// naslo-yp2s 票面）。
func (id mountTargetIdentity) deviceMatches(major, minor int) bool {
	return int(unix.Major(id.Dev)) == major && int(unix.Minor(id.Dev)) == minor
}
