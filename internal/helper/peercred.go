package helper

// SO_PEERCRED 身份门（privilege.md §1）：对端 uid 取自内核，不由对端自报；
// 默认拒绝 allowlist 之外的 uid——uid 0 没有任何特殊地位，不进 allowlist
// 就拒。allowlist 是部署姿态声明：Serve 拒绝空表启动（不接受"任何人"）。

import (
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

// peerUID 读连接对端的真实 uid（SO_PEERCRED）。非 unix 连接与取凭据失败
// 都返回错误——身份读不出来就是不认识，拒绝由调用方执行。
func peerUID(conn net.Conn) (int, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return -1, fmt.Errorf("helper: not a unix connection")
	}
	var credErr error
	var uid int
	raw, err := uc.SyscallConn()
	if err != nil {
		return -1, err
	}
	if cerr := raw.Control(func(fd uintptr) {
		cred, e := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		if e != nil {
			credErr = fmt.Errorf("helper: SO_PEERCRED: %w", e)
			return
		}
		uid = int(cred.Uid)
	}); cerr != nil {
		return -1, cerr
	}
	return uid, credErr
}

// admitUID 判定 uid 是否在显式 allowlist 上。成员判定是唯一的规则：uid 0
// 与任何其他 uid 同等待遇——表外即拒（默认拒 uid0/显式 allow）。
func admitUID(allowUIDs []int, uid int) bool {
	for _, allowed := range allowUIDs {
		if allowed == uid {
			return true
		}
	}
	return false
}
