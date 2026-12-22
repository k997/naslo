//go:build !linux

package helper

// SMB 实例面动作的属主观察腿(非 linux):本包的部署目标只有 linux,
// 该腿缺席即观察面缺席——typed 拒绝,不发明属主事实。

import (
	"errors"
	"io/fs"
)

func fileOwnerIDs(fi fs.FileInfo) (uint32, uint32, error) {
	return 0, 0, errors.New("ownership is not observable on this platform")
}
