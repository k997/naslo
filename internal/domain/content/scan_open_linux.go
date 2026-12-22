//go:build linux

package content

// scan_open_linux.go — 索引读取腿的锚定打开(naslo-ghk0):walk 证据是
// lstat 语义(非 regular 一律跳过),读取与 walk 分离,中间是换对象窗口。
// 共享树内把已列候选的文本文件换成指向任意进程可读路径的 symlink,
// os.Open 会跟随,链接目标正文就此进入 FTS 索引。与 files 域读面同款
// 纪律:O_NOFOLLOW 打开(内核答 ELOOP,链接从不被读),打开后 fstat
// 复核 S_IFREG,并与 walk 记录的 mtimeNs/size 对账——不一致说明 walk
// 看到的已不是即将读取的对象,typed 拒绝(OBSERVATION_STALE),绝不做
// 静默跳过(诚实降级:判不了就不读,也不装作没有)。

import (
	"errors"
	"os"
	"syscall"

	"naslo/internal/errs"

	"golang.org/x/sys/unix"
)

// openReadPinned opens one read candidate without following the final symlink
// and revalidates the opened object against the walk evidence (mtimeNs/size).
func openReadPinned(path, rel string, wantMtimeNs, wantSize int64) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, mapScanOpenErr(rel, err)
	}
	f := os.NewFile(uintptr(fd), path)
	if f == nil {
		_ = unix.Close(fd)
		return nil, errs.E(errs.CodeInternal, "content: open read candidate %s: invalid descriptor", rel)
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		f.Close()
		return nil, errs.E(errs.CodeInternal, "content: stat read candidate "+rel+": "+err.Error())
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		f.Close()
		return nil, errs.E(errs.CodeUnsupported,
			"content: read candidate "+rel+": not a regular file at read time; refused",
			"reason", "NOT_REGULAR")
	}
	if gotMtime := st.Mtim.Sec*1e9 + st.Mtim.Nsec; gotMtime != wantMtimeNs || st.Size != wantSize {
		f.Close()
		return nil, errs.E(errs.CodeObservationStale,
			"content: read candidate "+rel+": the object changed between walk and read; refused",
			"reason", "WALK_EVIDENCE_MISMATCH")
	}
	return f, nil
}

// mapScanOpenErr translates the anchored open's errno into typed refusals
// (files 域 mapOpenErring 同形):ELOOP 是 O_NOFOLLOW 对符号链接的拒绝;
// ENOENT/ENOTDIR 是对象已不在;权限问题保持 PERMISSION_DENIED;其余带
// 原始 errno 上抛,绝不返回无归因的成功。
func mapScanOpenErr(rel string, err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ELOOP:
			return errs.E(errs.CodeUnsupported,
				"content: read candidate "+rel+": symlinks are not indexed (O_NOFOLLOW refusal)",
				"reason", "SYMLINK")
		case syscall.ENOENT, syscall.ENOTDIR:
			return errs.E(errs.CodeNotFound, "content: read candidate "+rel+": no such object")
		case syscall.EACCES, syscall.EPERM:
			return errs.E(errs.CodePermissionDenied, "content: read candidate "+rel+": permission denied")
		}
	}
	return errs.E(errs.CodeInternal, "content: open read candidate "+rel+": "+err.Error())
}
