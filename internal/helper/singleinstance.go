package helper

// 单实例守卫（privilege.md §3，socketowner 提取，路径参数化）：
// "<socket>.owner" 锁文件 flock 独占——内核在持有者死亡时释放 flock，
// 守卫永不过期；锁文件刻意不删（删锁重开 inode 竞态：新锁与旧持有者
// 锁不同 inode，双双放行）。bind-first + 存活探针兜底：先证死、只删
// 探针证明死亡的条目；无法证明死亡 = typed 拒绝启动，绝不 unlink 猜测。

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// ownerProbeTimeout 限定启动存活探针：活监听立刻接受连接（unix 套接字
// 排队）；卡死的 accept 队列恰恰是应当拒绝启动的情形。
const ownerProbeTimeout = time.Second

// singleInstanceGuard 持有一个 socket 路径的独占引导权。
type singleInstanceGuard struct {
	fd int
}

// acquireSingleInstance 认领 socketPath 的单实例权：活持有者 → typed
// CodeHelperInUse；守卫立不起来或条目无法证明死亡 → typed
// CodeHelperGuardUnavailable（fail-closed）。
func acquireSingleInstance(socketPath string) (*singleInstanceGuard, error) {
	dir := filepath.Dir(socketPath)
	// 与 bindSocket 同一常量：本函数先于 bindSocket 建目录，权限位最终
	// 由 bindSocket 的显式 Chmod 收口，这里不引入第二个数（naslo-69j）。
	if err := os.MkdirAll(dir, socketDirMode); err != nil {
		return nil, errs.E(CodeHelperGuardUnavailable, fmt.Sprintf("create %s: %v", dir, err))
	}
	lockPath := socketPath + ".owner"
	fd, err := unix.Open(lockPath, unix.O_RDWR|unix.O_CREAT|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, errs.E(CodeHelperGuardUnavailable, fmt.Sprintf("open %s: %v", lockPath, err))
	}
	switch ferr := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); {
	case ferr == nil:
	case errors.Is(ferr, unix.EWOULDBLOCK) || errors.Is(ferr, unix.EAGAIN):
		_ = unix.Close(fd)
		return nil, errs.E(CodeHelperInUse, fmt.Sprintf("another live process holds %s", lockPath))
	default:
		_ = unix.Close(fd)
		return nil, errs.E(CodeHelperGuardUnavailable, fmt.Sprintf("lock %s: %v", lockPath, ferr))
	}
	// 兜底：锁文件可能被外部清理而旧服务仍在。路径上有活监听就是有主，
	// 与锁标记状态无关。
	live, probeErr := probeSocketListener(socketPath)
	if probeErr != nil {
		_ = unix.Close(fd)
		return nil, errs.E(CodeHelperGuardUnavailable,
			fmt.Sprintf("%s cannot be proven dead: %v (the boot never unlinks what it has not proven dead)", socketPath, probeErr))
	}
	if live {
		_ = unix.Close(fd)
		return nil, errs.E(CodeHelperInUse, fmt.Sprintf("a live listener answers on %s", socketPath))
	}
	return &singleInstanceGuard{fd: fd}, nil
}

// release 释放守卫。幂等且 nil 安全（失败启动经同一路径释放半取守卫）。
// 锁文件刻意留在盘上。
func (g *singleInstanceGuard) release() {
	if g == nil || g.fd < 0 {
		return
	}
	_ = unix.Flock(g.fd, unix.LOCK_UN)
	_ = unix.Close(g.fd)
	g.fd = -1
}

// probeSocketListener 报告 socketPath 上是否有活监听：成功拨号证明有主
// （探针不发帧——门会看到一个 connect/close）；ECONNREFUSED（绑死）、
// ENOTSOCK（非套接字残留）与 ENOENT（空）证明条目死亡；其余不可判定，
// 必须拒绝启动。
func probeSocketListener(socketPath string) (bool, error) {
	conn, err := net.DialTimeout("unix", socketPath, ownerProbeTimeout)
	if err == nil {
		_ = conn.Close()
		return true, nil
	}
	if errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ENOTSOCK) ||
		errors.Is(err, syscall.ENOENT) {
		return false, nil
	}
	return false, err
}
