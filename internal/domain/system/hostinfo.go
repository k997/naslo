package system

// hostinfo.go — 宿主主机名观察(naslo-jaq,docs/02-requirements-summary.md
// §12「hostname」)。
//
// 身份边界(票据原文):setup.nasName 是产品名(首装向导记录的产品身
// 份),不是宿主机名——二者是两个事实,本文件只拥有后者。读面照
// status 面先例:api 层经消费者小接口进入,观察源住域(本文件),装
// 配适配。
//
// 与健康快照的节律差异(刻意不进 observe.Cache,纪律 10):hostname
// 是 uname(2) 级的即时属性读,一次 syscall,没有「采样成本」也没有
// 「新鲜度窗口」——缓存它只会引入「何时过期」这个不存在的语义。观察
// 通道保留 status 面的形状纪律(域源 + typed 拒绝),丢弃的是缓存机
// 制本身:读即事实,无 Unknown 形态可投影(失败经 error 通道如实上
// 抛,不折叠成空串)。

import (
	"os"

	"naslo/internal/errs"
)

// HostSources 是主机名观察的 seam。Hostname nil 回落 os.Hostname(真
// 实宿主);测试注入纯函数。os.Hostname 的产品语义就是读内核 hostname
// (uname nodename),无第二来源,不需要更多 seam。
type HostSources struct {
	Hostname func() (string, error)
}

func (s HostSources) hostname() (string, error) {
	if s.Hostname != nil {
		return s.Hostname()
	}
	return os.Hostname()
}

// ObserveHostname 读一次宿主主机名。空串与错误同为观察通道失败:空主
// 机名在合法宿主上不存在,落进去只会让下游把「没读到」化妆成读到了
// 空值——一律 typed INTERNAL 上抛,不返回部分事实。
func ObserveHostname(sources HostSources) (string, error) {
	name, err := sources.hostname()
	if err != nil {
		return "", errs.E(errs.CodeInternal,
			"system: host hostname is not readable: "+err.Error())
	}
	if name == "" {
		return "", errs.E(errs.CodeInternal,
			"system: host hostname is empty; the observation channel answered without a name")
	}
	return name, nil
}
