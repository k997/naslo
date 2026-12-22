package mergerfs

// 配置 xattr 的生产读腿:listxattr/getxattr 原生系统调用(只读;不经
// 子进程,不依赖 attr 包)。证据形态与键族见 doc.go(2026-10-06 实测钉死;
// 原生读路径的真实挂载竖切归 tests/vm 腿)。

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// ConfigXattrName 是承载配置的伪文件相对名(实测:.mergerfs 是文件,
// 不是目录——ls 它只给出自身)。
const ConfigXattrName = ".mergerfs"

// NativeXattrLister 是 XattrLister 的生产实现。
type NativeXattrLister struct{}

// ListXattrs 实现 XattrLister:读 <mountPoint>/.mergerfs 的全部 user.*
// 属性。伪文件缺席 = (nil, nil)(挂载点不是 mergerfs——观察事实);
// 其他读失败上抛(fail closed,绝不把读失败折叠成"没有配置")。
func (NativeXattrLister) ListXattrs(ctx context.Context, mountPoint string) ([]ConfigKV, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path := filepath.Join(mountPoint, ConfigXattrName)
	if _, err := os.Lstat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	// 两段式:listxattr 取名单,逐键 getxattr 取值(写后必观察不适用——
	// 纯读;值超界按截断重试一次仍失败即上抛)。
	size, err := unix.Listxattr(path, nil)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, size)
	for {
		n, err := unix.Listxattr(path, buf)
		if err != nil {
			if err == unix.ERANGE {
				buf = append(buf, make([]byte, len(buf))...)
				continue
			}
			return nil, err
		}
		buf = buf[:n]
		break
	}
	var out []ConfigKV
	for _, name := range splitXattrNames(buf) {
		if !strings.HasPrefix(name, "user.") {
			continue
		}
		val, err := readXattr(path, name)
		if err != nil {
			return nil, err
		}
		out = append(out, ConfigKV{Key: name, Value: val})
	}
	return out, nil
}

// readXattr 读单个属性(两次调用:先探长度再取值;ERANGE 加倍重试)。
func readXattr(path, name string) (string, error) {
	size, err := unix.Getxattr(path, name, nil)
	if err != nil {
		return "", err
	}
	buf := make([]byte, size)
	for {
		n, err := unix.Getxattr(path, name, buf)
		if err != nil {
			if err == unix.ERANGE {
				buf = append(buf, make([]byte, len(buf))...)
				continue
			}
			return "", err
		}
		return string(buf[:n]), nil
	}
}

// splitXattrNames 按 listxattr 的 NUL 分隔名单切段。
func splitXattrNames(buf []byte) []string {
	var out []string
	for _, part := range strings.Split(string(buf), "\x00") {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
