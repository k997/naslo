//go:build linux

package helper

// sharingauth_linux.go — 围栏的真实路径走链(naslo-hdexl 约束④):从文件
// 系统根 no-follow 走链到签名的根目录、读根身份,再从根逐组件走 relPath
// 到授权目录。与 mountprobe 的 walkMountTargetIdentity 同机械(O_NOFOLLOW
// 逐组件 openat + Fstat 身份),差别是本走链在根位置读一次身份并继续下行
// ——符号链接组件、缺席、走不动都按 mountprobe 的哨兵如实上抛,调用方折
// typed 拒绝。身份来自 helper 自身进程的同一内核视图,与 Core 签发的
// dir:<dev>:<ino> 可比(与登记期 observeRootDir 同词汇)。

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// walkUnderNoFollow 返回 (根身份, relPath 落点身份, 错误)。root 是签名的
// 根目录绝对路径,rel 是根内的 canonical 相对路径(空 = 授权目录即根本身)。
func walkUnderNoFollow(root, rel string) (*mountTargetIdentity, *mountTargetIdentity, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open filesystem root for %s: %v", root, err)
	}
	if err := descendNoFollow(&fd, filepath.Clean(root)); err != nil {
		_ = unix.Close(fd)
		return nil, nil, err
	}
	rootID, err := identityAt(fd, root)
	if err != nil {
		_ = unix.Close(fd)
		return nil, nil, err
	}
	if err := descendNoFollow(&fd, rel); err != nil {
		_ = unix.Close(fd)
		return nil, nil, err
	}
	finalID, err := identityAt(fd, filepath.Join(root, rel))
	_ = unix.Close(fd)
	if err != nil {
		return nil, nil, err
	}
	return rootID, finalID, nil
}

// descendNoFollow 从当前 fd 逐组件 openat(O_NOFOLLOW|O_DIRECTORY)下行;
// *fd 沿途推进(每步替换为打开的下一步)。失败时 *fd 指向最后成功的目录
// (调用方负责关闭),错误按 mountprobe 哨兵分类。
func descendNoFollow(fd *int, path string) error {
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." {
			continue
		}
		next, openErr := unix.Openat(*fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if openErr != nil {
			if isSymlinkComponent(*fd, part, openErr) || openErr == unix.ELOOP {
				return fmt.Errorf("%w: component %q of %s", errMountTargetSymlink, part, path)
			}
			if openErr == unix.ENOENT {
				return fmt.Errorf("%w: component %q of %s", errMountTargetAbsent, part, path)
			}
			return fmt.Errorf("open component %q of %s: %v", part, path, openErr)
		}
		_ = unix.Close(*fd)
		*fd = next
	}
	return nil
}
