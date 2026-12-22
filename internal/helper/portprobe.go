package helper

// 端口占用判定（naslo-4y00）：nvmet/targetcli 两族的 port.probe 与 create
// 前置都要回答"address:port 是否已被外来套接字占用"。原实现用临时 bind
// 试探——Listen→close→mkdir 之间他进程可抢占（竞窗），探测自身短暂占用
// 端口是可观察副作用，竞争失败者还把 bind 错误折进结果。现改为读内核
// 监听表（/proc/net/tcp、/proc/net/tcp6）的 LISTEN 事实作判定：零副作用、
// 表可注入、读不出就拒绝（fail-closed）。监听表的解析单源在
// internal/platform/hw（全仓 /proc/net 解析只此一份），helper 不 import
// 它——hw 自持 os/exec（init 期 LookPath），传递 exec 边界（archtest 规
// 则 f，naslo-yxcjw）下 helper 的依赖闭包不得携带它；解析实现经
// observeTCPListeners 缝由 cmd/nas-helper 组合根注入。本文件只落"哪些
// LISTEN 事实压住目标地址"的占用策略。

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"naslo/internal/errs"
)

// procNetTable 是 v4 表存在性预检的只读事实缝（测试注入假表；生产即
// procfs 直读）。只消费 /proc/net/tcp 的可读性：v4 表缺席是 procfs 观察
// 面整体不可用的事实，占用判定必须先于此拒绝（见 tcpPortListenConflict）。
var procNetTable = func(name string) ([]byte, error) {
	return os.ReadFile(name)
}

// TCPListenerFact 是端口占用判定消费的监听事实（naslo-yxcjw）：helper 的
// 本地词表——地址族与解码后的监听地址。观察实现包不进 helper 的依赖
// 闭包，事实形状经本类型交付。
type TCPListenerFact struct {
	// Family 是地址族词形（观察实现自带词表，如 IPV4/IPV6；消费面只作
	// 小写渲染进占用详情）。
	Family string
	// Address 是解码后的监听地址（如 "0.0.0.0"、"::"、点分十进制）。
	Address string
}

// observeTCPListeners 是内核监听表观察缝（naslo-yxcjw）：返回 port 上当前
// LISTEN 的 TCP 套接字事实。生产由 SetTCPListenerObserver 在组合根装配
// （platform/hw 的 procfs 解析实现）；nil = 缝未接线，占用判定按观察面
// 不可用 typed uncertain 拒绝（fail-closed——无证据既不判占也不判空）。
// 契约：观察实现自带按端口过滤与 fail-closed 读错误（v4 表缺席由本文件
// 的存在性预检先拒，观察实现照常把族表缺席当"该族无监听者"处理）。
var observeTCPListeners func(port int) ([]TCPListenerFact, error)

// SetTCPListenerObserver 装配监听表观察缝（组合根面，naslo-yxcjw）：
// /proc/net 解析单源保持在 platform/hw，helper 经本缝消费其观察实现——
// hw 自持 os/exec，传递 exec 边界（archtest 规则 f）下不得出现在 helper
// 的依赖闭包。重复装配后到者胜（与 executil.SetChildHOME 同姿态）；nil
// 是装配 bug，panic 在组合根第一次运行即暴露。
func SetTCPListenerObserver(fn func(port int) ([]TCPListenerFact, error)) {
	if fn == nil {
		panic("helper: SetTCPListenerObserver: nil observer")
	}
	observeTCPListeners = fn
}

// tcpPortListenConflict 报告内核监听表中是否存在压住 address:port 的
// LISTEN 套接字——即此后 kernel 在该地址上 bind 会失败的那些事实：
//
//   - v4 通配 0.0.0.0 压住一切 v4 目标地址；
//   - v6 通配 :: 按双栈压住 v4（/proc/net/tcp6 不携带 v6only 位，无法
//     证明该套接字是 v6-only；按占用判定是保守向——误报占用只会拒绝建
//     port，漏报空闲会让 kernel 在变更中途 bind 失败折 UNCERTAIN）；
//   - 与目标地址相同的监听（tcp6 的 v4-mapped 形态经解码成点分十进制
//     后在此命中）。
//
// 读取是一次有界 procfs 直读，没有需要让位的阻塞等待。v4 表在 Linux
// 内核不可缺席（TCP 不可编译出去）：它缺席说明 procfs 观察面整体不可
// 用，"无监听者"结论无从谈起——先于观察缝的表扫描做存在性预检，缺席按
// typed uncertain 拒绝，绝不宣称空闲（fail-closed）；其余读错误经观察
// 缝的 typed 探测错误同折 uncertain。占用判定没有证据时既不得宣称空闲
// （fail-open），也不得无证据归因占用。
func tcpPortListenConflict(address string, port int) (bool, string, error) {
	unreadable := func(err error) (bool, string, error) {
		return false, "", errs.E(CodeInvocationUncertain,
			fmt.Sprintf("kernel listen tables unreadable; TCP %s:%d occupancy cannot be decided: %v", address, port, err),
			"reason", ReasonStateUnreadable)
	}
	if _, err := procNetTable("/proc/net/tcp"); err != nil && errors.Is(err, fs.ErrNotExist) {
		return unreadable(err)
	}
	if observeTCPListeners == nil {
		return unreadable(errors.New("listener observation seam is not wired (the composition root must inject the platform procfs observer)"))
	}
	listeners, err := observeTCPListeners(port)
	if err != nil {
		return unreadable(err)
	}
	for _, listener := range listeners {
		if listener.Address == "0.0.0.0" || listener.Address == "::" || listener.Address == address {
			return true, fmt.Sprintf("TCP %s:%d is already occupied: a %s listener on %s was observed in the kernel listen tables",
				address, port, strings.ToLower(listener.Family), listener.Address), nil
		}
	}
	return false, "TCP port is free", nil
}
