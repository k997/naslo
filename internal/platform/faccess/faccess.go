//go:build linux

// Package faccess 是有效权限的内核问询面(naslo-f7k.4;architecture.md
// §6.1"说明有效权限";docs/reusable-code.md「nativerights.go | faccessat
// 有效权限问询 | 权限 UI」;docs/audit/nexora/reports/adapters-b.md:71)。
//
// 三值语义(lessons/identity-security.md §6 逐字裁决):
//
//	问询成功            → ProvenYes(有,具证)
//	EACCES              → ProvenNo(已证实的无——内核 DAC 明确拒绝)
//	其他一切 syscall 失败 → Unknown(整层不判定,fail-closed;
//	                      缺席 ENOENT/环 ELOOP/IO 错误都不冒充"无")
//
// EACCES 是唯一"已证实拒绝"的 errno:它是内核访问控制的原生答案。
// 把任何其他失败读成"无"就是伪造证据(NX-0424 方向的反面同样成立:
// 无证据的否定也是无证据),读成"有"则是 fail-open——两者都禁止。
//
// 形状裁决(AT_EACCESS / AT_SYMLINK_NOFOLLOW):
//   - 只加 AT_EACCESS:问的是"本进程有效凭据下内核会放行吗"——这正是
//     §6.1 的"有效权限"(nasd 以普通权限运行;helper/worker 形态下
//     effective 与 real 可分离,effective 才是执行语义)。
//   - 不加 AT_SYMLINK_NOFOLLOW:Linux 5.8 前的 faccessat 静默忽略该标志
//     (设了等于没设——形状撒谎),5.8+ faccessat2 的同位标志是
//     REJECT_SYMLINKS 语义,与"不跟随"并不严格等价。链接逃逸判定属于
//     pin/根层(os.OpenRoot 形态,architecture.md §6.2"逐次核对根身份、
//     链接/挂载逃逸"),本包只回答凭据问题,不做路径安全层——一层一职,
//     借道 faccessat 追问链接形状是把两层职责混进一个不可靠的 syscall
//     标志里,拒绝。
//
// 诚实边界(消费方必读):本包回答的是"调用进程自身有效凭据"的问询。
// 它永远不能回答"SMB 用户 X 能否读该路径"——那是协议面以 X 的身份执行
// 的事实(§6.1:产品权限、实际文件 ACL、协议规则分别生效)。用本包的
// 结果冒充任一其他主体的协议面有效权限是证据伪造;SMB/NFS 面的逐主体
// 有效权限由各 Provider 的协议面负责(providers/smb 以 smb.conf 规则与
// 实连验证承担,见 smbperm.go)。

package faccess

import (
	"fmt"
	"syscall"
)

// Linux faccessat 的两个常数(stdlib syscall 未命名,逐字按 faccessat(2)):
// AT_FDCWD = 相对 path 以 CWD 为基准;AT_EACCESS = 用有效凭据而非真实凭据。
const (
	unixAtFdcwd   = -100
	unixAtEaccess = 0x200
)

// Verdict 是问询的三值结局。零值不是合法结局——调用方必须处理 Unknown
// (整层不判定:既不是有也不是无,权限 UI 如实呈现"未知",引擎 fail-closed)。
type Verdict string

const (
	// ProvenYes:内核以本进程有效凭据实测放行(有,具证)。
	ProvenYes Verdict = "ProvenYes"
	// ProvenNo:内核返回 EACCES——已证实的无(不是 unknown)。
	ProvenNo Verdict = "ProvenNo"
	// Unknown:证据通道本身没产结果(ENOENT/ELOOP/EIO/...整层不判定)。
	// Detail 携带底层 errno 文本;Unknown 永不参与"放行"判定。
	Unknown Verdict = "Unknown"
)

// Mode 是问询的访问类型(access(2) 的 R_OK/W_OK/X_OK)。Go 的 syscall 包
// 不导出这三个常数;取值逐字是 POSIX <unistd.h> 的 ABI 值(R=4/W=2/X=1),
// 内核侧自 Linux 0.x 起未变过。
type Mode uint32

const (
	ModeRead Mode = 4 // R_OK
	// ModeWrite 是写意愿问询;对只读介质同样以 EACCES 回答(已证实的无)。
	ModeWrite Mode = 2 // W_OK
	// ModeExecute:对文件是 x 位,对目录是搜索权(路径逐段需要;本包不
	// 逐段展开——目录搜索拒绝会以 EACCES 浮出,同样的三值)。
	ModeExecute Mode = 1 // X_OK
)

// Access 对 path 做一次 faccessat(AT_FDCWD, path, mode, AT_EACCESS) 问询。
// path 形状与链接语义由调用方的 pin 层负责(包注释:本包不是路径安全层)。
// 返回 (结局, Detail);Detail 在 Unknown 时携带 errno 文本,其余为空。
// 本函数永不 panic、永不跟随 PATH、无任何全局状态。
func Access(path string, mode Mode) (Verdict, string) {
	if err := syscall.Faccessat(unixAtFdcwd, path, uint32(mode), unixAtEaccess); err != nil {
		if err == syscall.EACCES {
			return ProvenNo, ""
		}
		return Unknown, fmt.Sprintf("faccessat: %v", err)
	}
	return ProvenYes, ""
}
