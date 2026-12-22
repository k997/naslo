package system

// netio.go — NIC 速率轴(naslo-lo8q):/proc/net/dev 裸读差分。差分
// 数学吸收自 beszel agent/network.go(MIT,Copyright (c) 2024 henrygd,
// commit bb23f99;来源登记 THIRD_PARTY_NOTICES.md),按本域 seam/
// fixture/缺席纪律重写:
//   - 逐 NIC 差分后求和(beszel network.go:159-205):不差分"求和后的
//     总量"——被跟踪接口中途消失(虚拟接口增删是常态)时,逐 NIC 差分
//     的总和不会从别的接口借数,天然无下溢;消失接口本轮贡献 0,新
//     接口本轮只播种基线。
//   - 单接口计数器倒退(cur < prev,接口重置/驱动重载)= 从零数到当前
//     值(beszel 同款),不当作回绕补偿。
//   - 伪重置阈值(beszel :215-227):聚 合 速 率 > 10 GB/s 说明读到的
//     计数不是物理可达的速率(计数器跳变),本样不作数——清基线、轴
//     缺席(不落 0),下一样重新播种。
//
// 虚拟接口过滤清单可配(默认 lo/docker/br-/veth/bond/cali,beszel
// :235-260 的前缀表):物理 NIC 的计数进速率,容器/桥接虚拟接口的
// 本地回环流量不重复计入。清单是前缀匹配。
//
// 缺席词汇:首样无差分基线 → Net=nil(与 CPU 首样同词);/proc/net/dev
// 不可读/损坏 → 整轴缺席记 Note(基线保留,恢复后差分接得上);零
// 流量是 0 B/s 的合法读数,不是缺席。

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultVirtualNICPrefixes 是虚拟/本地接口前缀过滤默认清单(beszel
// skipNetworkInterface 的前缀表)。
var DefaultVirtualNICPrefixes = []string{"lo", "docker", "br-", "veth", "bond", "cali"}

// NetRates 是一次采样的 NIC 聚合速率(全部通过过滤的物理接口之和)。
type NetRates struct {
	// SentBytesPerSec 是发送方向聚合字节速率。
	SentBytesPerSec uint64
	// RecvBytesPerSec 是接收方向聚合字节速率。
	RecvBytesPerSec uint64
}

// nicCounters 是一个接口的收发字节累计数快照。
type nicCounters struct {
	rx, tx uint64
}

// netState 是 Collector 的 NIC 差分基线(单写采集循环独占,与 CPU
// 基线同族:进程内,重启即从零开始——首样缺席是常态)。
type netState struct {
	mu       sync.Mutex
	at       time.Time
	counters map[string]nicCounters
}

// netDevPseudoResetThreshold 是伪重置阈值:聚合速率超过它 = 计数器
// 跳变不是物理流量(beszel :215-227 用 10 GB/s),本样不作数。
const netDevPseudoResetThreshold = 10_000_000_000 // bytes/sec

// nicCountersWithName 是 ParseNetDev 的行产物:接口名 + 收/发字节
// 累计数。
type nicCountersWithName struct {
	name   string
	rx, tx uint64
}

// ParseNetDev 解析 /proc/net/dev:前两行表头,之后每行 `iface: 16 个
// 计数器`(收 8 + 发 8,词形实样见 fixture 与 network 域
// ParseProcNetDev 同源钉样)。表头缺席(不足两行,或前两行不含表头
// 的管道符——数据行永不含 "|")/行无名字分隔/计数器数不足/非数字 =
// 协议偏差,typed 错误(坏行装好行是 fail-open);只取本轴需要的
// 收/发字节两列。
func ParseNetDev(data []byte) ([]nicCountersWithName, error) {
	lines := strings.Split(string(data), "\n")
	if len(lines) < 2 || !strings.Contains(lines[0], "|") || !strings.Contains(lines[1], "|") {
		return nil, fmt.Errorf("system: /proc/net/dev is missing its two header lines")
	}
	var nics []nicCountersWithName
	for _, line := range lines[2:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, rest, found := strings.Cut(line, ":")
		if !found {
			return nil, fmt.Errorf("system: /proc/net/dev line without a name separator: %q", line)
		}
		fields := strings.Fields(rest)
		if len(fields) != 16 {
			return nil, fmt.Errorf("system: /proc/net/dev line does not carry 16 counters: %q", line)
		}
		var c nicCountersWithName
		c.name = strings.TrimSpace(name)
		// 列序实样(本机 /proc/net/dev):收 bytes packets errs drop
		// fifo frame compressed multicast | 发 bytes packets errs drop
		// fifo colls carrier compressed——收字节 0、发字节 8。
		rx, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("system: /proc/net/dev %s rx bytes %q: %w", c.name, fields[0], err)
		}
		tx, err := strconv.ParseUint(fields[8], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("system: /proc/net/dev %s tx bytes %q: %w", c.name, fields[8], err)
		}
		c.rx, c.tx = rx, tx
		nics = append(nics, c)
	}
	return nics, nil
}

// virtualNIC 判定接口名是否命中虚拟接口前缀清单。
func virtualNIC(name string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// collectNet 采一轮 NIC 聚合速率。读失败/解析失败 = 整轴缺席(基线
// 保留,记 Note);首样无基线 = 轴缺席(播种基线);零流逝时间 =
// 速率不可观察,刷新计数器基线但轴缺席。
func (c *Collector) collectNet(s *Sample, now time.Time) {
	data, err := c.readFile(filepath.Join(c.procRoot(), "net", "dev"))
	if err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("net: /proc/net/dev unreadable: %v", err))
		return
	}
	parsed, err := ParseNetDev(data)
	if err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("net: %v", err))
		return
	}
	// 过滤后的当前计数器:虚拟接口不进速率,也不进基线。
	cur := make(map[string]nicCounters, len(parsed))
	for _, n := range parsed {
		if virtualNIC(n.name, c.virtualPrefixes()) {
			continue
		}
		cur[n.name] = nicCounters{rx: n.rx, tx: n.tx}
	}

	c.net.mu.Lock()
	defer c.net.mu.Unlock()
	if c.net.counters == nil {
		c.net.counters = cur
		c.net.at = now
		s.Notes = append(s.Notes, "net: first sample, no baseline yet")
		return
	}
	msElapsed := now.Sub(c.net.at).Milliseconds()
	if msElapsed <= 0 {
		// 同刻重采:无流逝时间即无速率,计数器刷新到当前,轴缺席。
		c.net.counters = cur
		c.net.at = now
		s.Notes = append(s.Notes, "net: no elapsed time between samples")
		return
	}
	// 逐 NIC 差分后求和:消失接口贡献 0,新接口本轮只播种;单接口
	// 倒退按从零数到当前值(beszel network.go:159-205)。
	var sentPerSec, recvPerSec uint64
	for name, cn := range cur {
		prev, tracked := c.net.counters[name]
		if !tracked {
			continue
		}
		sentPerSec += counterRate(cn.tx, prev.tx, msElapsed)
		recvPerSec += counterRate(cn.rx, prev.rx, msElapsed)
	}
	if sentPerSec > netDevPseudoResetThreshold || recvPerSec > netDevPseudoResetThreshold {
		// 计数器跳变冒充不出物理速率:本样不作数,清基线重新播种
		// (不落 0 冒充"无流量")。
		c.net.counters = nil
		c.net.at = time.Time{}
		s.Notes = append(s.Notes, fmt.Sprintf(
			"net: aggregate rate %d/%d B/s exceeds the %d B/s plausibility threshold; baselines reset",
			sentPerSec, recvPerSec, netDevPseudoResetThreshold))
		return
	}
	s.Net = &NetRates{SentBytesPerSec: sentPerSec, RecvBytesPerSec: recvPerSec}
	c.net.counters = cur
	c.net.at = now
}

// counterRate 是一个方向的字节速率:倒退 = 接口计数器重置,从零数到
// 当前值(beszel 同款,不按回绕补偿)。
func counterRate(cur, prev uint64, msElapsed int64) uint64 {
	delta := cur
	if cur >= prev {
		delta = cur - prev
	}
	return delta * 1000 / uint64(msElapsed)
}

// virtualPrefixes 解析过滤清单配置:nil = 默认清单;显式空切片 =
// 有意不过滤(连 lo 也计,调用方的明确选择,不是静默关闭)。
func (c *Collector) virtualPrefixes() []string {
	if c.VirtualNICPrefixes == nil {
		return DefaultVirtualNICPrefixes
	}
	return c.VirtualNICPrefixes
}
