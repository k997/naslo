package recovery

// ownership.go — 恢复面落盘产物的属主对齐(naslo-wyb:recovery 域全程零
// chown,root 操作员形状下恢复点以 root:root 0600 落活路径,upgrade-
// rollback 后 nasd(naslo)重启 EACCES——恢复路径把世界留在服务打不开的
// 状态;VM 逐字证据 tests/vm/scenarios/upgrade-vertical.sh UPG4
// db_owner_after_rollback=root:root 0600,测试侧 chown 补救后 healthz 200)。
//
// 形状:数据目录属主是唯一参照(nasd 生产运行身份 naslo:naslo 的锚;
// root 操作员形状与 naslo 操作员形状共用同一条规则——属主已对齐=零动作,
// 幂等)。凡本面落进数据目录、将被服务或后继操作员读开的路径都属对齐面:
// 恢复点(创建点)、commit marker 与其宿主恢复面目录、每条晋升路径上
// 即将落活路径的库文件。
//
// 时机:每条晋升路径在「不可逆改名之前」对齐将要落活路径的文件——晋升
// (rename)带着正确属主落位;失败=确定性拒绝,两界原样,重跑收敛
// (改名前失败不产生半态;restore/rollback 的会话撤销与 marker 幂等,
// 重跑同一对齐点收敛)。取证产物(.pre-upgrade/.pre-rollback/.pre-restore
// 等弃置件)是对「谁在何时做了什么」的证据,不改属主;release 根
// (releases/、current、upgrade-marker)是 root 的程序区,不属数据目录
// 世界,不在对齐范围;reset 把活路径清空为缺席,后继 bootstrap 由服务
// 自身身份落盘,无晋升路径。
//
// 写后必观察:chown ACK 不是证据——重读属主必须等于参照;不过=确定性
// 错误(与同一位置的 fs 失败同形状),绝不静默放行半对齐的世界。

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// fileOwner 是一个路径的 POSIX 属主事实(uid/gid 数字对)。
type fileOwner struct {
	uid uint32
	gid uint32
}

// ownerOfPath 读一个路径的属主事实(Lstat,不改符号链接追随语义——
// 恢复面没有 symlink 成员,形状漂移当场暴露而非误对齐链接目标)。
func ownerOfPath(path string) (fileOwner, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return fileOwner{}, err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return fileOwner{}, fmt.Errorf("recovery: stat %s carries no POSIX owner facts", filepath.Base(path))
	}
	return fileOwner{uid: sys.Uid, gid: sys.Gid}, nil
}

// alignOwnership 把 path 的属主对齐到 dataDir 的属主。path 缺席=零动作
// (配对 side file 等成员各自可缺);属主已对齐=零动作(幂等,重跑
// 收敛的同一点);chown 后写后必观察重读属主。失败=确定性错误:全部
// 调用点都在不可逆改名之前,世界原样,操作员先解决属主环境再重跑。
func alignOwnership(path, dataDir string) error {
	ref, err := ownerOfPath(dataDir)
	if err != nil {
		return fmt.Errorf("recovery: stat data directory for ownership alignment: %w", err)
	}
	cur, err := ownerOfPath(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("recovery: stat %s for ownership alignment: %w", filepath.Base(path), err)
	}
	if cur == ref {
		return nil
	}
	if err := os.Chown(path, int(ref.uid), int(ref.gid)); err != nil {
		return fmt.Errorf("recovery: align %s ownership to the data directory owner (uid %d gid %d): %w",
			filepath.Base(path), ref.uid, ref.gid, err)
	}
	got, err := ownerOfPath(path)
	if err != nil {
		return fmt.Errorf("recovery: stat %s after ownership alignment: %w", filepath.Base(path), err)
	}
	if got != ref {
		return fmt.Errorf("recovery: %s did not read back as the data directory owner (uid %d gid %d, want uid %d gid %d)",
			filepath.Base(path), got.uid, got.gid, ref.uid, ref.gid)
	}
	return nil
}
