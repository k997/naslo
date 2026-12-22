//go:build linux

package helper

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// writeFileAtomicSecure performs the production file.write effect through
// directory descriptors. Every path component is opened with O_NOFOLLOW,
// and all create/rename/read-back operations stay relative to the pinned
// parent descriptor, so replacing an ancestor after authorization cannot
// redirect the write.
func writeFileAtomicSecure(roots []string, target string, content []byte, mode uint32) (FileWriteResult, error) {
	root, rel, err := matchedWriteRoot(roots, target)
	if err != nil {
		return FileWriteResult{}, err
	}
	rootFD, err := openAbsoluteWriteDir(root, true)
	if err != nil {
		return FileWriteResult{}, err
	}
	defer unix.Close(rootFD)
	if err := checkWriteDir(rootFD, root); err != nil {
		return FileWriteResult{}, err
	}

	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) == 0 || parts[len(parts)-1] == "" || parts[len(parts)-1] == "." || parts[len(parts)-1] == ".." {
		return FileWriteResult{}, gateRefuse(ReasonPathNotInAllowedRoot, "path %q has no valid file name under its allowed root", target)
	}
	base := parts[len(parts)-1]
	parentFD, err := unix.Openat(rootFD, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return FileWriteResult{}, writeParentsError(target, err)
	}
	defer func() { _ = unix.Close(parentFD) }()
	for _, part := range parts[:len(parts)-1] {
		nextFD, err := openChildWriteDir(parentFD, part, target)
		if err != nil {
			return FileWriteResult{}, err
		}
		_ = unix.Close(parentFD)
		parentFD = nextFD
	}
	if err := checkWriteDir(parentFD, filepath.Dir(target)); err != nil {
		return FileWriteResult{}, err
	}
	if err := checkWriteTarget(parentFD, base, target); err != nil {
		return FileWriteResult{}, err
	}

	tmpName, tmpFD, err := createWriteTemp(parentFD)
	if err != nil {
		return FileWriteResult{}, errsFailed(ReasonWriteFailed,
			fmt.Sprintf("create temporary file in the authorized directory for %s: %v", target, err))
	}
	committed := false
	tmpOpen := true
	defer func() {
		if tmpOpen {
			_ = unix.Close(tmpFD)
		}
		if !committed {
			_ = unix.Unlinkat(parentFD, tmpName, 0)
		}
	}()
	if err := writeAllFD(tmpFD, content); err != nil {
		return FileWriteResult{}, errsFailed(ReasonWriteFailed, fmt.Sprintf("write temporary file for %s: %v", target, err))
	}
	if err := unix.Fchmod(tmpFD, mode); err != nil {
		return FileWriteResult{}, errsFailed(ReasonWriteFailed, fmt.Sprintf("chmod temporary file for %s: %v", target, err))
	}
	if err := unix.Fsync(tmpFD); err != nil {
		return FileWriteResult{}, errsFailed(ReasonWriteFailed, fmt.Sprintf("fsync temporary file for %s: %v", target, err))
	}
	var written unix.Stat_t
	if err := unix.Fstat(tmpFD, &written); err != nil {
		return FileWriteResult{}, errsFailed(ReasonWriteFailed, fmt.Sprintf("stat temporary file for %s: %v", target, err))
	}
	if err := unix.Renameat(parentFD, tmpName, parentFD, base); err != nil {
		return FileWriteResult{}, errsFailed(ReasonWriteFailed, fmt.Sprintf("rename into the authorized directory for %s: %v", target, err))
	}
	committed = true
	if err := unix.Fsync(parentFD); err != nil {
		return FileWriteResult{}, errsUncertain(ReasonDirSyncUnproven,
			fmt.Sprintf("directory fsync for %s failed after rename; crash durability is unproven: %v", target, err))
	}
	if err := verifyWriteAt(parentFD, base, written, content, target); err != nil {
		return FileWriteResult{}, err
	}
	if err := unix.Close(tmpFD); err != nil {
		tmpOpen = false
		return FileWriteResult{}, errsUncertain(ReasonVerifyFailed,
			fmt.Sprintf("close of committed file %s failed: %v", target, err))
	}
	tmpOpen = false
	return FileWriteResult{Path: target, Bytes: len(content)}, nil
}

func matchedWriteRoot(roots []string, target string) (string, string, error) {
	cleanTarget := filepath.Clean(target)
	for _, root := range roots {
		cleanRoot := filepath.Clean(root)
		inside := cleanRoot == string(filepath.Separator) && strings.HasPrefix(cleanTarget, cleanRoot)
		if cleanRoot != string(filepath.Separator) {
			inside = cleanTarget == cleanRoot || strings.HasPrefix(cleanTarget, cleanRoot+string(filepath.Separator))
		}
		if cleanTarget == cleanRoot || !inside {
			continue
		}
		rel, err := filepath.Rel(cleanRoot, cleanTarget)
		if err != nil || rel == "." || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			break
		}
		return cleanRoot, rel, nil
	}
	return "", "", gateRefuse(ReasonPathNotInAllowedRoot, "path %q is outside every allowed write root", target)
}

func openAbsoluteWriteDir(path string, create bool) (int, error) {
	fd, err := unix.Open(string(filepath.Separator), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, errsFailed(ReasonWriteFailed, fmt.Sprintf("open filesystem root for %s: %v", path, err))
	}
	if err := checkWriteDir(fd, string(filepath.Separator)); err != nil {
		_ = unix.Close(fd)
		return -1, err
	}
	if filepath.Clean(path) == string(filepath.Separator) {
		return fd, nil
	}
	cleanRoot := filepath.Clean(path)
	currentPath := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(filepath.Clean(path), string(filepath.Separator)), string(filepath.Separator)) {
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if errors.Is(openErr, unix.ENOENT) && create {
			missingPath := filepath.Join(currentPath, part)
			if hookErr := beforeCreateWriteDir(missingPath); hookErr != nil {
				_ = unix.Close(fd)
				return -1, writeParentsError(path, hookErr)
			}
			if mkdirErr := unix.Mkdirat(fd, part, createdDirMode); mkdirErr != nil && !errors.Is(mkdirErr, unix.EEXIST) {
				_ = unix.Close(fd)
				return -1, writeParentsError(path, mkdirErr)
			}
			next, openErr = unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		}
		if openErr != nil {
			_ = unix.Close(fd)
			if isSymlinkComponent(fd, part, openErr) || errors.Is(openErr, unix.ELOOP) {
				return -1, gateRefuse(ReasonPathSymlink, "path component %q is a symlink; refusing to follow it", part)
			}
			return -1, writeParentsError(path, openErr)
		}
		currentPath = filepath.Join(currentPath, part)
		checkErr := error(nil)
		if currentPath == cleanRoot {
			checkErr = checkWriteDir(next, currentPath)
		} else {
			checkErr = checkWriteAncestorDir(next, currentPath)
		}
		if checkErr != nil {
			_ = unix.Close(next)
			_ = unix.Close(fd)
			return -1, checkErr
		}
		_ = unix.Close(fd)
		fd = next
	}
	return fd, nil
}

func openChildWriteDir(parentFD int, name, target string) (int, error) {
	fd, err := unix.Openat(parentFD, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) {
		if hookErr := beforeCreateWriteDir(filepath.Join(filepath.Dir(target), name)); hookErr != nil {
			return -1, writeParentsError(target, hookErr)
		}
		if mkdirErr := unix.Mkdirat(parentFD, name, createdDirMode); mkdirErr != nil && !errors.Is(mkdirErr, unix.EEXIST) {
			return -1, writeParentsError(target, mkdirErr)
		}
		fd, err = unix.Openat(parentFD, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	}
	if err != nil {
		if isSymlinkComponent(parentFD, name, err) || errors.Is(err, unix.ELOOP) {
			return -1, gateRefuse(ReasonPathSymlink, "path component %q is a symlink; refusing to follow it", name)
		}
		if errors.Is(err, unix.ENOTDIR) {
			return -1, gateRefuse(ReasonPathNotRegularFile, "path component %q is not a directory", name)
		}
		return -1, writeParentsError(target, err)
	}
	if err := checkWriteDir(fd, filepath.Join(filepath.Dir(target), name)); err != nil {
		_ = unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

// isSymlinkComponent 判定一次 no-follow 目录 Openat 失败的组件是否符号
// 链接:内核对 O_NOFOLLOW|O_DIRECTORY 打开符号链接的 errno 在 ELOOP 与
// ENOTDIR 间漂移(naslo-2q1x 实证:zen 7.2 报 ENOTDIR),两者都以
// AT_SYMLINK_NOFOLLOW 的 stat 钉死词形——符号链接是 TOCTOU 攻击形状,
// 必须与「真不是目录」的普通失格分开 typed 上报(PATH_COMPONENT_SYMLINKED)。
func isSymlinkComponent(dirFD int, name string, openErr error) bool {
	if !errors.Is(openErr, unix.ELOOP) && !errors.Is(openErr, unix.ENOTDIR) {
		return false
	}
	var st unix.Stat_t
	return unix.Fstatat(dirFD, name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil &&
		st.Mode&unix.S_IFMT == unix.S_IFLNK
}

// writeDirOwnerEUID 是目录链属主纪律的进程身份 seam：生产即真实有效
// uid；测试用它把身份钉为他人——非 root 测试环境铸不出异属主目录
// （chown 需特权），属主判定的另一边只能由身份侧钉死。
var writeDirOwnerEUID = os.Geteuid

func checkWriteDir(fd int, path string) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return errsFailed(ReasonWriteFailed, fmt.Sprintf("observe authorized directory %s: %v", path, err))
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return gateRefuse(ReasonPathNotRegularFile, "path component %q is not a directory", path)
	}
	// 属主纪律（naslo-gd7h，nvmet 族同款）：受限根/链上目录的属主必须在
	// {root, euid} 内——sticky 可写祖先下预建的非特权属主 0755 目录，位
	// 检查全过，但属主可事后 rename/替换 helper 落盘的文件。受控写自建
	// 目录（createdDirMode）属主恒为 euid，不受影响。
	if st.Uid != 0 && int(st.Uid) != writeDirOwnerEUID() {
		return gateRefuse(ReasonRootUnprotected, "directory %q is not owned by root or the helper user", path)
	}
	if st.Mode&0o022 != 0 {
		return gateRefuse(ReasonRootUnprotected, "directory %q is group/world writable", path)
	}
	return nil
}

func checkWriteAncestorDir(fd int, path string) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return errsFailed(ReasonWriteFailed, fmt.Sprintf("observe ancestor directory %s: %v", path, err))
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return gateRefuse(ReasonPathNotRegularFile, "path component %q is not a directory", path)
	}
	// 属主纪律同 checkWriteDir：祖先由攻击者属主持有即可整体搬移/替换
	// 受限根（naslo-gd7h）。
	if st.Uid != 0 && int(st.Uid) != writeDirOwnerEUID() {
		return gateRefuse(ReasonRootUnprotected, "ancestor directory %q is not owned by root or the helper user", path)
	}
	// A root-owned sticky ancestor such as /tmp cannot be used to rename
	// another owner's entry. Other writable ancestors could move the pinned
	// allowed root out of its authorized path and are rejected.
	if st.Mode&0o022 != 0 && !(st.Mode&unix.S_ISVTX != 0 && st.Uid == 0) {
		return gateRefuse(ReasonRootUnprotected, "ancestor directory %q is group/world writable", path)
	}
	return nil
}

func checkWriteTarget(parentFD int, base, target string) error {
	var st unix.Stat_t
	err := unix.Fstatat(parentFD, base, &st, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return errsFailed(ReasonWriteFailed, fmt.Sprintf("observe target %s: %v", target, err))
	}
	if st.Mode&unix.S_IFMT == unix.S_IFLNK {
		return gateRefuse(ReasonPathSymlink, "target %q is a symlink; refusing to follow it", target)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return gateRefuse(ReasonPathNotRegularFile, "target %q exists and is not a regular file", target)
	}
	return nil
}

func createWriteTemp(dirFD int) (string, int, error) {
	for attempt := 0; attempt < 8; attempt++ {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return "", -1, err
		}
		name := ".naslo-helper-tmp-" + hex.EncodeToString(nonce[:])
		fd, err := unix.Openat(dirFD, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
		if err == nil {
			return name, fd, nil
		}
		if !errors.Is(err, unix.EEXIST) {
			return "", -1, err
		}
	}
	return "", -1, fmt.Errorf("temporary name collisions exceeded the retry bound")
}

func writeAllFD(fd int, content []byte) error {
	for len(content) > 0 {
		n, err := unix.Write(fd, content)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		content = content[n:]
	}
	return nil
}

func verifyWriteAt(dirFD int, base string, written unix.Stat_t, content []byte, target string) error {
	fd, err := unix.Openat(dirFD, base, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return errsUncertain(ReasonVerifyFailed, fmt.Sprintf("open read-back of %s failed after rename: %v", target, err))
	}
	file := os.NewFile(uintptr(fd), target)
	if file == nil {
		_ = unix.Close(fd)
		return errsUncertain(ReasonVerifyFailed, fmt.Sprintf("open read-back of %s returned an invalid descriptor", target))
	}
	defer file.Close()
	var observed unix.Stat_t
	if err := unix.Fstat(fd, &observed); err != nil {
		return errsUncertain(ReasonVerifyFailed, fmt.Sprintf("stat read-back of %s failed: %v", target, err))
	}
	if observed.Mode&unix.S_IFMT != unix.S_IFREG || observed.Dev != written.Dev || observed.Ino != written.Ino {
		return errsUncertain(ReasonVerifyFailed, fmt.Sprintf("read-back of %s no longer names the file installed by this write", target))
	}
	got, err := io.ReadAll(file)
	if err != nil {
		return errsUncertain(ReasonVerifyFailed, fmt.Sprintf("read-back of %s failed: %v", target, err))
	}
	if !equalBytes(got, content) {
		return errsUncertain(ReasonVerifyFailed, fmt.Sprintf("read-back of %s does not match the written bytes", target))
	}
	return nil
}

func writeParentsError(target string, err error) error {
	if errors.Is(err, unix.ELOOP) {
		return gateRefuse(ReasonPathSymlink, "path component in %q is a symlink; refusing to follow it", target)
	}
	if errors.Is(err, unix.ENOTDIR) {
		return gateRefuse(ReasonPathNotRegularFile, "path component in %q is not a directory", target)
	}
	return errsFailed(ReasonWriteFailed, fmt.Sprintf("prepare authorized parent directory for %s: %v", target, err))
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
