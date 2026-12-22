package recovery

// liveprobe.go — 防御性停服探针(naslo-n272):替库(rename 活库)之前
// 证明「没有进程持有活库」。停服是 systemd/操作员腿,纯文档约定会被误
// 操作击穿:nasd 仍运行时其已打开 fd 继续写被改名的回滚产物,新库提升
// 后既有连接与新路径脑裂。
//
// 探针形状(锁语义 2026-10-20 实机钉死,Linux + modernc.org/sqlite
// v1.60.1,跨进程逐腿验证;结论写进票 naslo-n272 提交信息):
//   - modernc SQLite 在 Linux 持 fcntl POSIX 记录锁。任意活 WAL 连接
//     (写池空闲、写事务中、query-only)都持久持有主库文件与 -shm 的
//     fcntl 锁;对主库文件尝试 fcntl(F_SETLK) 全文件写锁,活连接在场
//     恒 EAGAIN,无人持有恒成功。
//   - flock 探不到 SQLite 的锁(两套独立机制),所以探针必须用 fcntl。
//   - 持有进程 SIGKILL 后锁即被内核回收(陈旧 -wal/-shm 仍在场但无锁,
//     探针不误拒崩溃后的世界)。
//   - fcntl 按进程判定:探针对本进程自身的连接失明——nas-recovery 自己
//     的只读盘点(countActiveSessions)不会造成误报;同时这也意味着探针
//     防的是「别的进程」,本进程纪律仍是离线前提的一部分。
//   - 活库缺席(W1 续跑形状)无可保护对象,探针直接放行。
//
// 探针自身故障(open 失败等)按 fail-closed 处理:证明不了「无人持有」
// 就当持有拒绝(纪律 5/7),线索如实报告。锁尝试成功后立即释放——探针
// 只做判定,不占锁跨越任何窗口(离线面无并发竞争者,判定的瞬时性足够)。

import (
	"fmt"
	"os"
	"syscall"
)

// probeLiveDBHeld 报告活库主文件是否仍被某进程持有(true = 有人持有,
// detail 是线索词;false = 可证明无人持有/文件缺席)。
func probeLiveDBHeld(path string) (held bool, detail string) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return false, "" // W1 续跑形状:活路径无文件,无可保护对象
		}
		return true, fmt.Sprintf("probe stat failed (fail closed): %v", err)
	}
	fd, err := syscall.Open(path, syscall.O_RDWR, 0o600)
	if err != nil {
		return true, fmt.Sprintf("probe open failed (fail closed): %v", err)
	}
	defer syscall.Close(fd)
	lk := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: int16(os.SEEK_SET), Start: 0, Len: 0}
	if err := syscall.FcntlFlock(uintptr(fd), syscall.F_SETLK, &lk); err != nil {
		// EAGAIN/EACCES = 有进程在该文件上持有 fcntl 锁;活 WAL 连接
		// 的持久锁面实机钉死(见文件头)。
		return true, fmt.Sprintf("a process holds the live database (fcntl write-lock refused: %v)", err)
	}
	ul := syscall.Flock_t{Type: syscall.F_UNLCK, Whence: int16(os.SEEK_SET), Start: 0, Len: 0}
	_ = syscall.FcntlFlock(uintptr(fd), syscall.F_SETLK, &ul)
	return false, ""
}
