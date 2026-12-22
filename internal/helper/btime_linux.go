// btime_linux.go — statx 诞生时间读取(naslo-6tbiy):backing/mount 身份
// 的 dev+ino 判同在 ext4 快速 inode 复用下会把同名换入对象误认原对象
// (GitHub runner 实证:删除后立即同名新建,新对象常领到同一 inode 号)。
// btime 随新对象必然变化,是判同的第二半边;不报 STATX_BTIME 的文件系统
// (tmpfs 等)回 0,same 判定对 0 按既有 dev+ino 落回——tmpfs 本就不复用
// inode 号,不弱化。btime 不随 chmod/utimes 变,在位不动不误伤。
package helper

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// statxBtimeFd reads the birth time of the object an fd pins. ok=false when
// the kernel or filesystem does not report STATX_BTIME.
func statxBtimeFd(fd int) (int64, bool) {
	var sx unix.Statx_t
	if err := unix.Statx(fd, "", unix.AT_EMPTY_PATH, unix.STATX_BTIME, &sx); err != nil {
		return statxBtimeViaProcFd(fd)
	}
	if sx.Mask&unix.STATX_BTIME == 0 {
		return statxBtimeViaProcFd(fd)
	}
	return int64(sx.Btime.Sec)*1_000_000_000 + int64(sx.Btime.Nsec), true
}

// statxBtimeViaProcFd 经 /proc/self/fd 路径形态 statx 同一对象(naslo-6tbiy):
// AT_EMPTY_PATH 在部分环境不交付 btime 而 path 形态交付;读的仍是 fd 钉住
// 的对象,无二次解析窗。
func statxBtimeViaProcFd(fd int) (int64, bool) {
	var sx unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, fmt.Sprintf("/proc/self/fd/%d", fd), 0, unix.STATX_BTIME, &sx); err != nil {
		return 0, false
	}
	if sx.Mask&unix.STATX_BTIME == 0 {
		return 0, false
	}
	return int64(sx.Btime.Sec)*1_000_000_000 + int64(sx.Btime.Nsec), true
}

// statxBtimePath reads the birth time of a path (statx default flags follow
// symlinks — the same resolution os.Stat gives the caller beside it).
func statxBtimePath(path string) (int64, bool) {
	var sx unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_BTIME, &sx); err != nil {
		return 0, false
	}
	if sx.Mask&unix.STATX_BTIME == 0 {
		return 0, false
	}
	return int64(sx.Btime.Sec)*1_000_000_000 + int64(sx.Btime.Nsec), true
}
