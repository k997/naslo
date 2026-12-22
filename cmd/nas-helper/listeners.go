package main

// 监听表观察缝的组合根装配（naslo-yxcjw）：internal/helper 不 import
// platform/hw（hw 自持 os/exec——其 commands.go 在 init 期 LookPath 并注册
// lsblk 类；archtest 规则 f 的传递升级后，helper 的依赖闭包不得携带任何
// os/exec 包，否则『helper 无通用执行面』的静态陈述重新失真）。/proc/net
// 解析单源仍在 platform/hw（全仓只此一份），helper 经
// helper.SetTCPListenerObserver 消费其观察结果；本文件只做事实形状映射
// （hw.Listener → helper.TCPListenerFact），不重复任何表解析。

import (
	"context"

	"naslo/internal/helper"
	"naslo/internal/platform/hw"
)

// newTCPListenerObserver 返回 helper 观察缝的生产实现：hw.Real 读 procfs
// （ReadProcNet 留空 = 真实 /proc/net），只保留占用判定消费的两项事实
// （地址族与解码后地址——端口已由探测按 port 过滤）。读错误原样上抛，
// helper 侧按 fail-closed 折 STATE_UNREADABLE。
func newTCPListenerObserver() func(port int) ([]helper.TCPListenerFact, error) {
	real := &hw.Real{}
	return func(port int) ([]helper.TCPListenerFact, error) {
		listeners, err := real.ObserveListeners(context.Background(), port)
		if err != nil {
			return nil, err
		}
		out := make([]helper.TCPListenerFact, 0, len(listeners))
		for _, l := range listeners {
			out = append(out, helper.TCPListenerFact{Family: l.Family, Address: l.Address})
		}
		return out, nil
	}
}
