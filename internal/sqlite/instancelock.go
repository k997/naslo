package sqlite

// 单实例护栏(naslo-89cn + naslo-tnh5):一个控制库文件同一时刻至多一个
// 持有者。NX-0501 的孤儿 run 归档判定(30 分钟无进展 CAS 归档)安全性依赖
// 「归档只可达自已持有 worker slot 的代码路径」,而 worker slot 是进程内
// 事实——没有跨进程所有权证据时,第二个 nasd 打开同一控制库即可归档第一
// 个进程仍在推进的活 run,同 job 双 pass 并发写两端点与账本。Open 在打开
// 连接池之前对库文件同目录的 <db>.instance.lock 持排他 flock;拿不到即
// typed INSTANCE_HELD 拒绝并报持有者线索。
//
// 为什么是独立锁文件上的 flock,而不是对库文件本身加锁:
//   - SQLite 自己的锁面(Linux 上 modernc 驱动用 fcntl POSIX 记录锁)
//     服务于页级并发,不是所有权声明;在库文件上抢 fcntl 会与活连接的
//     WAL/-shm 锁语义纠缠。
//   - flock 与 fcntl 是两套互不相扰的机制(2026-10-20 实机钉死:对活
//     WAL 连接的主库/-shm,flock EX 恒可获取,fcntl WRLCK 恒失败;见
//     naslo-89cn 提交信息),锁文件又是独立 inode——护栏在任何
//     journal 模式下都不干扰 SQLite 锁,包括 WAL。
//   - flock 按打开文件描述符判定:跨进程互斥,同进程的第二个 fd 同样
//     互斥——「双 nasd」与「一进程两个句柄」两种形状一起关死。
//
// 文件级别名第二护栏(naslo-tnh5):锁文件路径是字符串推导(<db 路径>
// + .instance.lock),目录级符号链接别名安全——别名路径的锁文件与原路
// 径锁文件解析进同一目录 inode,同名即同一锁文件(且护栏路径先经
// EvalSymlinks(父目录) 规范化);但库文件自身的别名(hardlink、单文件
// bind-mount)让同一库 inode 有第二条路径,各目录各落一个锁文件,两个
// 打开序列的锁文件 flock 全部成功——BackupFenced 单写论证被击穿(备份
// 工具对活库 hardlink 快照后误当生产库打开正是此形状)。补第二护栏:
// 对库主文件 inode 本身再持一个排它 flock(flock 锚定 inode,经任一路
// 径打开的同一文件互斥;与 SQLite 的 fcntl 锁面互不相扰——同上实机结
// 论,所以对主库文件 flock 是安全的),并把库 dev/inode 写进锁文件作
// 持有者线索。别名路径的第二打开序列在此 typed 拒绝,而不是把双开
// 走到 SQLite 层变成无诊断的 I/O 错误。
//
// 释放语义:Close 关闭 fd 即释放;进程死亡(含 SIGKILL)由内核回收 fd
// 释放——崩溃的持有者不会把库锁死(同上实机钉死)。锁文件本身崩溃后
// 遗留在盘:内容只是持有者线索(flock 才是事实),绝不因文件在场判定
// 持有;也不做 Close 时 unlink——unlink+重建存在让两个进程各持不同
// inode 的经典竞态,一个几字节的常驻文件是诚实代价。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"naslo/internal/errs"
)

// CodeInstanceHeld 扩展 wire 错误词汇:另一个进程持有本控制库的单实例
// 锁。这是部署形状冲突(同库双控制面),不是库内容问题——所以不并入
// RECOVERY_REQUIRED。TERMINAL:确定性失败,等待不自愈(纪律 6)。
const CodeInstanceHeld errs.Code = "INSTANCE_HELD"

// ReasonDBFileAliasHeld 是 INSTANCE_HELD 在文件级别名形状上的拒绝理由
// 词:锁文件路径各归各,冲突证据在库主文件的 inode flock 上。
const ReasonDBFileAliasHeld = "DB_FILE_ALIAS_HELD"

func init() {
	errs.Declare(CodeInstanceHeld)
	errs.Define(CodeInstanceHeld, 409, errs.Terminal)
}

// instanceLockPath 是库文件的护栏锁文件路径。
func instanceLockPath(dbPath string) string {
	return dbPath + ".instance.lock"
}

// InstanceLockPath 是库文件的单实例护栏锁文件路径(导出面:recovery 面
// 的目录成员盘点等需要知道这个与库文件同目录的常驻文件名;内容只是
// 持有者线索,flock 才是持有事实)。
func InstanceLockPath(dbPath string) string {
	return instanceLockPath(dbPath)
}

// canonicalDatabasePath 冻结护栏的库文件基路径:绝对 + Clean,再把父目
// 录过 EvalSymlinks——目录级符号链接别名显式收敛到同一锁文件路径(此
// 前依赖「同目录 inode+同名=同一锁文件」的隐式论证,如今路径本身即规
// 范形态,不回退)。父目录不可解析时(实践中不可达:存在性分类已保证
// 父目录可达)退回绝对路径,护栏不因规范化失败而拒绝开库。
func canonicalDatabasePath(dbPath string) string {
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return filepath.Clean(dbPath)
	}
	if realParent, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(realParent, filepath.Base(abs))
	}
	return abs
}

// instanceLock 是一次已获取的单实例护栏:锁文件 fd(路径面)+ 库主文件
// fd(inode 面,文件级别名护栏),Close 即一并释放。
type instanceLock struct {
	file   *os.File
	dbFile *os.File
}

// acquireInstanceLock 对 <db>.instance.lock 取非阻塞排他 flock,成功后
// 把本进程 pid(+库文件 dev/inode,在场时)写进文件(持有者线索,供拒
// 绝路径与其他工具诊断;内容是尽力而为的事实,flock 才是判定)。库里
// 文件已在场时立刻补取库主文件 inode 上的 flock(文件级别名护栏;文件
// 缺席的 bootstrap 建库形状由 Open 在库文件建出后补调 lockDatabaseFile)。
// 任一 flock 拿不到时读出线索并 typed 拒绝。
func acquireInstanceLock(dbPath string) (*instanceLock, error) {
	lockPath := instanceLockPath(dbPath)
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open instance lock %s: %w", lockPath, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		hint := readHolderHint(f)
		_ = f.Close()
		details := []string{"lock", lockPath}
		if hint != "" {
			details = append(details, "holder", hint)
		}
		return nil, errs.E(CodeInstanceHeld,
			"another process holds this control database; refusing to open a second control plane on it (stop the running nasd first)",
			details...)
	}
	guard := &instanceLock{file: f}
	if _, serr := os.Stat(dbPath); serr == nil {
		if err := guard.lockDatabaseFile(dbPath); err != nil {
			_ = guard.release()
			return nil, err
		}
	}
	writeHolderHint(guard, dbPath)
	return guard, nil
}

// lockDatabaseFile 在库主文件 inode 上取非阻塞排他 flock(文件级别名
// 护栏,naslo-tnh5),幂等(已持有直接通过)。flock 锚定 inode:hardlink
// 或单文件 bind-mount 让同一库 inode 有第二条路径时,别名打开序列对同
// 一 inode 的 flock 必然冲突——typed INSTANCE_HELD(reason
// DB_FILE_ALIAS_HELD)并报冲突的 dev/inode 身份。与 SQLite 自身的
// fcntl 锁面互不相扰(文件头实机结论),对主库文件 flock 安全。
func (l *instanceLock) lockDatabaseFile(dbPath string) error {
	if l == nil || l.file == nil {
		return errs.E(errs.CodeInternal, "sqlite: instance lock is not held")
	}
	if l.dbFile != nil {
		return nil
	}
	f, err := os.OpenFile(dbPath, os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("sqlite: open database file for the instance guard: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		details := []string{"lock", instanceLockPath(dbPath), "reason", ReasonDBFileAliasHeld}
		if sys, ok := fileIdentity(f); ok {
			details = append(details, "identity", fmt.Sprintf("dev=%d ino=%d", sys.Dev, sys.Ino))
		}
		_ = f.Close()
		return errs.E(CodeInstanceHeld,
			"another holder already flocks this database file's inode; an alias path (hardlink or single-file bind mount) cannot open a second control plane on one database (stop the running nasd first)",
			details...)
	}
	l.dbFile = f
	writeHolderHint(l, dbPath)
	return nil
}

// fileIdentity 取一个已打开文件的 (dev, ino) 身份(同 inode 必是同一
// 文件对象;§3.2 身份锚定词汇的锁内形态)。
func fileIdentity(f *os.File) (sys *syscall.Stat_t, ok bool) {
	info, err := f.Stat()
	if err != nil {
		return nil, false
	}
	sys, ok = info.Sys().(*syscall.Stat_t)
	return sys, ok
}

// writeHolderHint 重写锁文件持有者线索:pid 一行 + 库身份一行(在场时;
// bootstrap 建库后由 lockDatabaseFile 补写)。truncate + seek(0) + 重写
// ——truncate 不移动 fd 偏移,不归零就会把第二次写入落到旧偏移之后
// (NUL 填充);不做 durability 承诺(线索缺席只是少一条 hint,不影响
// 判定)。
func writeHolderHint(l *instanceLock, dbPath string) {
	if l == nil || l.file == nil {
		return
	}
	content := strconv.Itoa(os.Getpid()) + "\n"
	if l.dbFile != nil {
		if sys, ok := fileIdentity(l.dbFile); ok {
			content += fmt.Sprintf("db dev=%d ino=%d\n", sys.Dev, sys.Ino)
		}
	} else if st, err := os.Stat(dbPath); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok {
			content += fmt.Sprintf("db dev=%d ino=%d\n", sys.Dev, sys.Ino)
		}
	}
	if _, err := l.file.Seek(0, 0); err == nil {
		if err := l.file.Truncate(0); err == nil {
			_, _ = l.file.WriteString(content)
		}
	}
}

// release 关闭护栏的全部 fd(锁文件 + 库主文件),flock 随之释放。幂等。
func (l *instanceLock) release() error {
	if l == nil {
		return nil
	}
	var closeErrs []error
	if l.file != nil {
		closeErrs = append(closeErrs, l.file.Close())
		l.file = nil
	}
	if l.dbFile != nil {
		closeErrs = append(closeErrs, l.dbFile.Close())
		l.dbFile = nil
	}
	return errors.Join(closeErrs...)
}

// readHolderHint 读取锁文件里的持有者线索并附上进程存活观察(pid 格式
// 才做存活判定;其余内容原样带出)。
func readHolderHint(f *os.File) string {
	raw := make([]byte, 64)
	n, err := f.ReadAt(raw, 0)
	if n == 0 && err != nil {
		return ""
	}
	content := strings.TrimSpace(string(raw[:n]))
	if pid, perr := strconv.Atoi(strings.TrimSpace(strings.Split(content, "\n")[0])); perr == nil && pid > 0 {
		if kerr := syscall.Kill(pid, 0); kerr == nil {
			return fmt.Sprintf("pid=%d (running)", pid)
		}
		return fmt.Sprintf("pid=%d (not running)", pid)
	}
	return content
}
