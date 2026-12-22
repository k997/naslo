// debug_btime.go — 目录 statx 诞生时间的诊断端点(naslo-6tbiy,仅测试
// 进程挂载):410 RESCAN 注入腿在 btime 半边失灵的宿主上需要 runner 侧
// 的实测观察(两种读取形态的 mask 与值),失败输出据此定性——不是生产
// 面,生产装配绝不挂载。
package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type btimeProbe struct {
	Channel   string `json:"channel"`
	MaskHasBT bool   `json:"maskHasBT"`
	BtimeNs   int64  `json:"btimeNs"`
	Err       string `json:"err,omitempty"`
}

func statxDir(channel, path string, dirfd int, flags int) btimeProbe {
	var sx unix.Statx_t
	p := btimeProbe{Channel: channel}
	if err := unix.Statx(dirfd, path, flags, unix.STATX_BTIME, &sx); err != nil {
		p.Err = err.Error()
		return p
	}
	p.MaskHasBT = sx.Mask&unix.STATX_BTIME != 0
	p.BtimeNs = int64(sx.Btime.Sec)*1_000_000_000 + int64(sx.Btime.Nsec)
	return p
}

// debugDirBtime 观察一个路径的 btime:fd 直读(AT_EMPTY_PATH)、fd 经
// /proc 回退、path 直读三通道逐字报告,与产品读取的形状同族。
func debugDirBtime(dataDir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := r.URL.Query().Get("path")
		if rel == "" || filepath.IsAbs(rel) {
			writeFaultJSON(w, http.StatusUnprocessableEntity, map[string]string{
				"error": "e2e: debug-dir-btime requires a root-relative path",
			})
			return
		}
		// 视根落点 = dataDir + ViewRootDirName("data",assembly 既有装配):
		// 根相对 path 的真实基。
		abs := filepath.Join(dataDir, "data", filepath.FromSlash(rel))
		fd, err := unix.Open(abs, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		var viaFd, viaProc, viaPath btimeProbe
		if err != nil {
			viaFd.Err = err.Error()
			viaProc.Err = err.Error()
		} else {
			viaFd = statxDir("fd", "", fd, unix.AT_EMPTY_PATH)
			viaProc = statxDir("proc", filepath.Join("/proc/self/fd", itoa(fd)), unix.AT_FDCWD, 0)
			_ = unix.Close(fd)
		}
		viaPath = statxDir("path", abs, unix.AT_FDCWD, 0)
		writeFaultJSON(w, http.StatusOK, map[string]any{"probes": []btimeProbe{viaFd, viaProc, viaPath}})
	})
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
