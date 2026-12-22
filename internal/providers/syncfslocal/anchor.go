//go:build linux

package syncfslocal

// anchor.go — 本机端点的锚定目录原语(naslo-bfvli A 半「安全」条)。
//
// 与 internal/domain/files 的 datapath.go/writefs.go 同一纪律(不互相
// import:providers 不消费 domain/files 的内部对象,只复用形状):
//
//   - 根目录一次 openat(O_RDONLY|O_DIRECTORY|O_NOFOLLOW|O_CLOEXEC),身份
//     (st_dev, st_ino) 从打开后的 fd 上 fstat 取得——路径字符串只是访问
//     位置,从不参与对象解析;
//   - 每一段 openat 相对父 fd 进行,O_NOFOLLOW 拒符号链接,子 fd 的 st_dev
//     必须等于根锚 st_dev(嵌套挂载在已导入树之外);
//   - 叶子读写一律 O_NOFOLLOW + O_CLOEXEC(O_NONBLOCK 防 FIFO 阻塞),
//     打开后 fstat 再验类型与 dev;
//   - 破坏性动词(rename/unlink/mkdir)只接收「从锚定父 fd 打开来的目录
//     fd + 单个已校验段名」,不存在按路径字符串重新解析的对象。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"

	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
)

// errAbsent 是「该路径当前没有对象」的包内 sentinel(与 typed NOT_FOUND
// 同时携带:调用面按 errors.Is(err, errAbsent) 区分缺席与其他读失败,
// errs.Is(err, CodeNotFound) 保持 wire 词形)。
var errAbsent = errors.New("sync fslocal: path is absent")

// absentErr 构造一次缺席:typed NOT_FOUND + errAbsent,两段都可用
// errors.Is/errs.Is 判决(§8.2 末行:读失败与缺席是不同事实)。
func absentErr(op, name string) error {
	return fmt.Errorf("%w: %w", errs.E(errs.CodeNotFound,
		"sync fslocal: "+op+" "+name+": no such object"), errAbsent)
}

// symlinkErr 构造符号链接拒绝:符号链接永不被映射成同步内容(枚举面
// 跳过、寻址面 typed 拒绝,与 fslocal 盘点纪律同)。
func symlinkErr(op, name string) error {
	return errs.E(errs.CodeUnsupported,
		"sync fslocal: "+op+" "+name+": symbolic links are never mapped content", "reason", "SYMLINK")
}

// mapOpenErr 把一段 openat/fstatat 的 errno 翻成 typed 拒绝。ENOENT/
// ENOTDIR(且不是符号链接)是缺席;ELOOP 与「O_DIRECTORY 打开符号链接
// 时内核报的 ENOTDIR」都是符号链接;EXDEV 是挂载边界;权限与名称问题
// 分别 typed。
func mapOpenErr(dirFD int, op, name string, err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ENOENT:
			return absentErr(op, name)
		case syscall.ELOOP:
			return symlinkErr(op, name)
		case syscall.ENOTDIR:
			if isSymlinkAt(dirFD, name) {
				return symlinkErr(op, name)
			}
			return absentErr(op, name)
		case syscall.EXDEV:
			return errs.E(errs.CodeUnsupported,
				"sync fslocal: "+op+" "+name+": traversal crosses a mount boundary outside the imported tree",
				"reason", "MOUNT_BOUNDARY")
		case syscall.EACCES, syscall.EPERM:
			return errs.E(errs.CodePermissionDenied, "sync fslocal: "+op+" "+name+": permission denied")
		case syscall.ENAMETOOLONG:
			return errs.E(errs.CodeSchemaInvalid, "sync fslocal: "+op+" "+name+": name too long")
		}
	}
	return fmt.Errorf("sync fslocal: %s %s: %w", op, name, err)
}

// isSymlinkAt 判定一个名字在 dirFD 下是否符号链接(不解引用)。只用于
// 区分 ENOTDIR 的两种含义;stat 本身失败按「不是链接」处置,原 errno
// 仍是主错误。
func isSymlinkAt(dirFD int, name string) bool {
	var st unix.Stat_t
	if err := unix.Fstatat(dirFD, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return false
	}
	return st.Mode&unix.S_IFMT == unix.S_IFLNK
}

// rootAnchor 是一个被打开并钉扎的端点根:fd 是整条链的锚,dev 是打开
// fd 上 fstat 取得的设备号(逐段子项必须同设备——嵌套挂载在已导入树
// 之外)。
type rootAnchor struct {
	fd  int
	dev uint64
}

// openRoot 打开并钉扎端点根。符号链接根、非目录、缺席分别是 typed 拒绝
// ——根路径本身不可寻址时不存在「先打开再观察」的形状。
func openRoot(path string) (*rootAnchor, error) {
	clean := filepath.Clean(path)
	fd, err := unix.Openat(unix.AT_FDCWD, clean,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, mapOpenErr(unix.AT_FDCWD, "open root", clean, err)
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("sync fslocal: fstat root %s: %w", clean, err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		_ = unix.Close(fd)
		return nil, errs.E(errs.CodeNotFound,
			"sync fslocal: endpoint root is not a directory", "path", clean)
	}
	return &rootAnchor{fd: fd, dev: st.Dev}, nil
}

func (a *rootAnchor) close() {
	if a != nil && a.fd >= 0 {
		_ = unix.Close(a.fd)
		a.fd = -1
	}
}

// dupRoot 返回根 fd 的一份自有副本(调用方负责关闭)。
func (a *rootAnchor) dupRoot() (int, error) {
	fd, err := unix.FcntlInt(uintptr(a.fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("sync fslocal: dup root fd: %w", err)
	}
	return fd, nil
}

// openDirChild 打开 parentFD 下的一个目录段并复验:O_NOFOLLOW、目录类型、
// dev 等于根锚。返回的 fd 由调用方拥有。
func (a *rootAnchor) openDirChild(parentFD int, name string) (int, error) {
	fd, err := unix.Openat(parentFD, name,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, mapOpenErr(parentFD, "open directory", name, err)
	}
	if err := a.checkDirFD(fd, name); err != nil {
		_ = unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

// checkDirFD 复验一个已打开的目录 fd:类型是目录、dev 等于根锚。
func (a *rootAnchor) checkDirFD(fd int, name string) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fmt.Errorf("sync fslocal: fstat directory %s: %w", name, err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return absentErr("open directory", name)
	}
	if st.Dev != a.dev {
		return errs.E(errs.CodeUnsupported,
			fmt.Sprintf("sync fslocal: %q sits on device %d under a device-%d anchor: nested mount, outside the imported tree",
				name, st.Dev, a.dev),
			"reason", "MOUNT_BOUNDARY")
	}
	return nil
}

// walkDirs 从根锚逐段打开目录链,返回自有 fd。segs 为空时返回根的副本。
// 任何一段缺席/符号链接/非目录/跨 dev 都是 typed 拒绝。
func (a *rootAnchor) walkDirs(segs []string) (int, error) {
	cur, err := a.dupRoot()
	if err != nil {
		return -1, err
	}
	for _, seg := range segs {
		next, err := a.openDirChild(cur, seg)
		_ = unix.Close(cur)
		if err != nil {
			return -1, err
		}
		cur = next
	}
	return cur, nil
}

// openLeaf 打开一个常规文件叶子(只读,不跟随符号链接),复验类型与 dev。
// 返回的 fd 由调用方拥有;缺席经 errAbsent 可判,符号链接/非常规文件是
// 单独的 typed 拒绝。
func (a *rootAnchor) openLeaf(parentFD int, name string) (int, unix.Stat_t, error) {
	fd, err := unix.Openat(parentFD, name,
		unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return -1, unix.Stat_t{}, mapOpenErr(parentFD, "open", name, err)
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return -1, unix.Stat_t{}, fmt.Errorf("sync fslocal: fstat %s: %w", name, err)
	}
	if st.Dev != a.dev {
		_ = unix.Close(fd)
		return -1, unix.Stat_t{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("sync fslocal: %q sits on device %d under a device-%d anchor: nested mount, outside the imported tree",
				name, st.Dev, a.dev),
			"reason", "MOUNT_BOUNDARY")
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return -1, unix.Stat_t{}, errs.E(errs.CodeUnsupported,
			"sync fslocal: "+name+": not a regular file", "reason", "NON_REGULAR")
	}
	return fd, st, nil
}

// ensureParent 逐段保证父目录链存在,返回父目录 fd 与叶子名。既有段必须
// 是目录且 dev 等于根锚;缺席段以 dirPerm 建立。任何链接/异形组件 typed
// 拒绝(写面绝不穿过符号链接建目录)。
func (a *rootAnchor) ensureParent(segs []string) (int, string, error) {
	if len(segs) == 0 {
		return -1, "", errs.E(errs.CodeSchemaInvalid, "sync fslocal: write requires a file path below the endpoint")
	}
	cur, err := a.dupRoot()
	if err != nil {
		return -1, "", err
	}
	for _, seg := range segs[:len(segs)-1] {
		next, err := a.openDirChild(cur, seg)
		if err == nil {
			_ = unix.Close(cur)
			cur = next
			continue
		}
		if !errors.Is(err, errAbsent) {
			_ = unix.Close(cur)
			return -1, "", err
		}
		if mkErr := unix.Mkdirat(cur, seg, dirPerm); mkErr != nil && !errors.Is(mkErr, syscall.EEXIST) {
			_ = unix.Close(cur)
			return -1, "", mapOpenErr(cur, "mkdir", seg, mkErr)
		}
		next, err = a.openDirChild(cur, seg)
		_ = unix.Close(cur)
		if err != nil {
			return -1, "", err
		}
		cur = next
	}
	return cur, segs[len(segs)-1], nil
}

// readDirNames 读一个目录的全部名字(经 `openat(dirFD, ".")` 的私有目录
// 描述符:不与调用方共享目录偏移)。
//
// 只返回名字,不返回 os.DirEntry:os.File.ReadDir 的 DirEntry.Info() 用
// 「文件的名字字符串」做 lstat——本包的目录对象是 fd,没有可 lstat 的
// 路径字符串。类型与身份一律由调用面在同一 dirFD 上以
// AT_SYMLINK_NOFOLLOW 的 fstatat 取得(锚定纪律:名字只相对钉扎的父 fd
// 解析)。
func readDirNames(dirFD int) ([]string, error) {
	streamFD, err := unix.Openat(dirFD, ".",
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, mapOpenErr(dirFD, "open directory stream", ".", err)
	}
	f := os.NewFile(uintptr(streamFD), "syncfslocal-dir")
	if f == nil {
		_ = unix.Close(streamFD)
		return nil, errs.E(errs.CodeInternal, "sync fslocal: directory descriptor is invalid")
	}
	names, err := f.Readdirnames(-1)
	if cerr := f.Close(); cerr != nil && err == nil {
		err = cerr
	}
	if err != nil {
		return nil, fmt.Errorf("sync fslocal: read directory: %w", err)
	}
	return names, nil
}

// statEntry 在一个已打开的目录 fd 上以 AT_SYMLINK_NOFOLLOW 观察一个
// 名字(类型与身份的权威观察面:符号链接报告链接自身,绝不跟随)。
func statEntry(dirFD int, name string) (unix.Stat_t, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(dirFD, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return unix.Stat_t{}, mapOpenErr(dirFD, "stat", name, err)
	}
	return st, nil
}

// hashFD 从当前位置读到 EOF 并返回 sha256 十六进制摘要与字节数;逐块观察
// ctx(取消的扫描/读窗必须能在块界停止)。fd 仍归调用方所有,本函数只做
// unix.Read——不把外部拥有的 fd 包进带 finalizer 的 os.File。
//
// 终止词形:裸 unix.Read 的 EOF 是 (0, nil),不是 io.EOF;两者都按 EOF
// 结算(io.EOF 兼容 os.File 包装路径)。EINTR 重试。
func hashFD(ctx context.Context, fd int) (string, int64, error) {
	h := sha256.New()
	buf := make([]byte, 128*1024)
	var count int64
	for {
		if err := ctx.Err(); err != nil {
			return "", 0, err
		}
		n, err := unix.Read(fd, buf)
		if n > 0 {
			h.Write(buf[:n])
			count += int64(n)
		}
		switch {
		case err == nil && n == 0:
			return hex.EncodeToString(h.Sum(nil)), count, nil
		case errors.Is(err, unix.EINTR):
			continue
		case errors.Is(err, io.EOF):
			return hex.EncodeToString(h.Sum(nil)), count, nil
		case err != nil:
			return "", 0, fmt.Errorf("sync fslocal: read file: %w", err)
		}
	}
}

// hashFileStable 对一个已打开 fd 做「前后指纹一致」的整文件摘要:读取前
// 后 fstat 的 dev/inode/size/mtime 必须一致,且读到的字节数等于 stat 的
// size,否则无法证明窗口稳定(ErrSourceUnstable)。指纹只是窗口稳定性的
// 辅助证据;版本 token 恒为内容摘要(§8.2:mtime/size 不单独判变)。
// fd 位置在返回前不保证,调用方负责 Seek。
func hashFileStable(ctx context.Context, fd int, name string) (string, int64, unix.Stat_t, error) {
	var before unix.Stat_t
	if err := unix.Fstat(fd, &before); err != nil {
		return "", 0, unix.Stat_t{}, fmt.Errorf("sync fslocal: fstat %s: %w", name, err)
	}
	digest, count, err := hashFD(ctx, fd)
	if err != nil {
		return "", 0, unix.Stat_t{}, err
	}
	var after unix.Stat_t
	if err := unix.Fstat(fd, &after); err != nil {
		return "", 0, unix.Stat_t{}, fmt.Errorf("sync fslocal: fstat %s: %w", name, err)
	}
	if before.Dev != after.Dev || before.Ino != after.Ino || before.Size != after.Size ||
		before.Mtim != after.Mtim || count != before.Size {
		return "", 0, unix.Stat_t{}, fmt.Errorf("%w: %s changed during the read window",
			domainsync.ErrSourceUnstable, name)
	}
	return digest, count, after, nil
}

// writeAllFD 把字节完整写入 fd(短写循环)。
func writeAllFD(fd int, p []byte) error {
	for len(p) > 0 {
		n, err := unix.Write(fd, p)
		if err != nil {
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		p = p[n:]
	}
	return nil
}
