//go:build linux

package helper

// SMB 实例面动作的属主观察腿(linux):os.FileInfo 的 Sys 载荷拆 UID/GID。

import (
	"fmt"
	"io/fs"
	"syscall"
)

func fileOwnerIDs(fi fs.FileInfo) (uint32, uint32, error) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, fmt.Errorf("ownership payload is not syscall.Stat_t on this platform")
	}
	return st.Uid, st.Gid, nil
}
