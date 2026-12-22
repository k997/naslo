package hw

// 接线状态(2026-10-06 审查):ProbeTCPPort 零生产消费者(旧仓 smb
// prober 的搬运);真实资源冲突检查的既定落点是 providers/instance 的
// conflicts 面(naslo-lim.3)。接线或删除随 lim.3 裁决。

// TCP 端口探测（复用旧仓 prober.go 的 bind 探测半部）：对 family/address/
// port 做一次 bind 并立即关闭。本地套接字事实之外（NAT、防火墙、转发）
// 没有证据源，因此一律 fail closed——探测跑不了就是 UNKNOWN，绝不发明
// 冲突或空闲。探测者不拥有任何东西：bind 成功即关闭。
//
// 通配跨族竞争者（v6 dual-stack 通配持有 v4-mapped 段）是调用方的策略：
// 需要时对 "::" 再探一次即可，本包不内置协议前置条件。

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"

	"naslo/internal/errs"
)

// CodeProbeUnavailable 是观察源不可用的 wire 错误码：读 /proc/net 表失败、
// 探测无法执行——观察此刻产不出来，稍后可刷新（RetryRead）。
const CodeProbeUnavailable errs.Code = "PROBE_UNAVAILABLE"

func init() {
	errs.Declare(CodeProbeUnavailable)
	errs.Define(CodeProbeUnavailable, 503, errs.RetryRead)
}

// PortProbe 是一次 bind 探测的三态结果：
//
//   - Probed && !Conflict：bind 成功并已关闭——本地无套接字持有者；
//   - Probed && Conflict：EADDRINUSE——本地已有套接字持有者（唯一能证明
//     冲突的错误）；Reason 携带冲突描述；
//   - !Probed：探测跑不了（Reason 说明为什么）——证据不完整，按 UNKNOWN
//     分级，绝不猜测。
type PortProbe struct {
	Conflict bool   `json:"conflict"`
	Probed   bool   `json:"probed"`
	Reason   string `json:"reason,omitempty"`
}

// ProbeTCPPort 对 family（"tcp4" 或 "tcp6"）+ address:port 做一次 TCP bind
// 探测。端口与地址族非法返回 typed 错误；探测结果本身不作为 error 返回
// （跑不了的探测是 UNKNOWN 事实，不是通道错误）。
func ProbeTCPPort(ctx context.Context, family, address string, port int) (PortProbe, error) {
	if port < 1 || port > 65535 {
		return PortProbe{}, errs.E(errs.CodeSchemaInvalid, "port out of range",
			"port", fmt.Sprint(port))
	}
	network := family
	switch family {
	case "tcp4", "tcp6":
	case "tcp":
		network = "tcp4"
	default:
		return PortProbe{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("unsupported probe family %q (want tcp4 or tcp6)", family),
			"family", family)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, network, net.JoinHostPort(address, fmt.Sprint(port)))
	switch {
	case err == nil:
		l.Close()
		return PortProbe{Probed: true}, nil
	case isAddrInUse(err):
		return PortProbe{Probed: true, Conflict: true,
			Reason: fmt.Sprintf("address %s port %d is already owned by another socket", address, port)}, nil
	default:
		return PortProbe{Probed: false,
			Reason: fmt.Sprintf("the bind probe on %s %s:%d could not run (%v); the evidence stays incomplete",
				network, address, port, err)}, nil
	}
}

// isAddrInUse 报告 err 是否为 bind 的地址已占用失败（唯一能证明存在冲突
// 套接字持有者的探测错误）。
func isAddrInUse(err error) bool {
	var oe *net.OpError
	if errors.As(err, &oe) {
		var se *os.SyscallError
		if errors.As(oe.Err, &se) {
			return errors.Is(se.Err, syscall.EADDRINUSE)
		}
	}
	return false
}
