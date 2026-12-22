// writefs_btime_linux.go — statx 诞生时间读取(naslo-6tbiy):staging 回执
// 链的同对象判定在 ext4 快速 inode 复用下被同名换入对象骗过(刚释放的
// inode 号立刻被新对象领走,dev+ino 判同),btime 是 ext4/xfs 上必然随新
// 对象变化的第二半边。tmpfs 等不报 STATX_BTIME 的文件系统回 0:SameObject
// 对 0 按既有 dev+ino 落回,tmpfs 本就不复用 inode 号,不弱化。
package files

import (
	"fmt"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// btimeOfFd reads the birth time of an open fd. ok=false when the kernel or
// filesystem does not report STATX_BTIME (the identity keeps BtimeNs=0 and
// the comparison falls back to dev+ino).
func btimeOfFd(fd int) (int64, bool) {
	var sx unix.Statx_t
	if err := unix.Statx(fd, "", unix.AT_EMPTY_PATH, unix.STATX_BTIME, &sx); err != nil {
		return fallbackViaProcFd(fd)
	}
	if sx.Mask&unix.STATX_BTIME == 0 {
		return fallbackViaProcFd(fd)
	}
	return int64(sx.Btime.Sec)*1_000_000_000 + int64(sx.Btime.Nsec), true
}

// fallbackViaProcFd 经 /proc/self/fd 路径形态 statx 同一对象(naslo-6tbiy):
// AT_EMPTY_PATH 在部分环境不交付 btime 而 path 形态交付;读的仍是 fd 钉住
// 的对象,无二次解析窗。
func fallbackViaProcFd(fd int) (int64, bool) {
	var sx unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, fmt.Sprintf("/proc/self/fd/%d", fd), 0, unix.STATX_BTIME, &sx); err != nil {
		return 0, false
	}
	if sx.Mask&unix.STATX_BTIME == 0 {
		return 0, false
	}
	return int64(sx.Btime.Sec)*1_000_000_000 + int64(sx.Btime.Nsec), true
}

// btimeAt reads the birth time of a name under dirfd without following a
// final symlink (the write face never dereferences one).
func btimeAt(dirfd int, name string) (int64, bool) {
	var sx unix.Statx_t
	if err := unix.Statx(dirfd, name, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME, &sx); err != nil {
		return 0, false
	}
	if sx.Mask&unix.STATX_BTIME == 0 {
		return 0, false
	}
	return int64(sx.Btime.Sec)*1_000_000_000 + int64(sx.Btime.Nsec), true
}

// probeWithBtime 是 staging 回执链的显式观测面(naslo-6tbiy):probe 之上
// 补 statx 诞生时间——ext4 快速 inode 复用下 dev+ino 判同会把同名换入
// 对象误认回执对象,回执链的观测/比对两侧都由本面供给,SameObject 的
// btime 子句才真正激活。只服务回执链(观测点:首块 ACK、commit 门、
// 裁决门);受理/执行面继续走 probe(锚落库为四元列,见 writefs probe
// 处注)。回执路径是根下单段(uid),重复一次 walk 的代价可忽略。
func (r *Root) probeWithBtime(rel string) (probeStat, error) {
	ps, err := r.probe(rel)
	if err != nil || !ps.Present {
		return ps, err
	}
	segs, err := splitRelWrite(rel)
	if err != nil {
		return probeStat{}, err
	}
	parent, err := r.walkWrite(segs[:len(segs)-1])
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return probeStat{}, nil
		}
		return probeStat{}, err
	}
	defer parent.Close()
	ps.ID.BtimeNs, _ = btimeAt(parent.fd, segs[len(segs)-1])
	return ps, nil
}
