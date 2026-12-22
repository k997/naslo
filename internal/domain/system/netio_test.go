package system

// NIC 速率轴钉测(naslo-lo8q):/proc/net/dev 裸读解析与逐 NIC 差分
// 求和在 fixture 上竖切钉死,行格式逐字取自本机 /proc/net/dev 实样
// (工程纪律 9:解析逻辑配真实格式 fixture)。验收腿:接口中途消失
// 不产生下溢(负例)、虚拟接口过滤清单(默认+可配)、伪重置阈值、
// 单接口计数器倒退、首样 NULL、差分跨读取故障接续。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// netDevFile 组装 /proc/net/dev 全文:真实表头两行 + 每接口一行
// ` iface: rx_bytes packets errs drop fifo frame compressed multicast
// tx_bytes packets errs drop fifo colls carrier compressed`。
func netDevFile(nics ...nicCountersWithName) string {
	var b strings.Builder
	b.WriteString("Inter-|   Receive                                                |  Transmit\n")
	b.WriteString(" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n")
	for _, n := range nics {
		fmt.Fprintf(&b, " %s: %d 100 0 0 0 0 0 0 %d 100 0 0 0 0 0 0\n", n.name, n.rx, n.tx)
	}
	return b.String()
}

func nic(name string, rx, tx uint64) nicCountersWithName {
	return nicCountersWithName{name: name, rx: rx, tx: tx}
}

// netTestCollector 构造带 /proc/net/dev 的采集器、可变 fixture 表与
// 时钟推进器:step 把采集时刻前移(差分轴的确定性时间 seam)。
func netTestCollector(t *testing.T, files map[string]string) (*Collector, map[string]string, func(time.Duration)) {
	t.Helper()
	files["proc/stat"] = procStatFixture
	files["proc/meminfo"] = memInfoFixture
	c := NewCollector(fixtureSources(files))
	now := time.Date(2026, 10, 13, 13, 0, 0, 0, time.UTC)
	c.Clock = func() time.Time { return now }
	return c, files, func(d time.Duration) { now = now.Add(d) }
}

func TestParseNetDev(t *testing.T) {
	nics, err := ParseNetDev([]byte(netDevFile(nic("lo", 100, 100), nic("ens18", 4420703732, 5282374336))))
	if err != nil {
		t.Fatalf("ParseNetDev: %v", err)
	}
	if len(nics) != 2 || nics[0].name != "lo" || nics[0].rx != 100 || nics[0].tx != 100 {
		t.Fatalf("nics[0] = %+v", nics[0])
	}
	if nics[1].name != "ens18" || nics[1].rx != 4420703732 || nics[1].tx != 5282374336 {
		t.Fatalf("nics[1] = %+v", nics[1])
	}
	for name, input := range map[string]string{
		"missing headers": "lo: 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1\n",
		"no separator":    "Inter-|a\n face |b\nlo 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1\n",
		"short counters":  "Inter-|a\n face |b\nlo: 1 2 3\n",
		"rx non-numeric":  "Inter-|a\n face |b\nlo: x 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1\n",
		"tx non-numeric":  "Inter-|a\n face |b\nlo: 1 1 1 1 1 1 1 1 y 1 1 1 1 1 1 1\n",
	} {
		if _, err := ParseNetDev([]byte(input)); err == nil {
			t.Fatalf("%s: parse succeeded on corrupt input", name)
		}
	}
}

// TestCollectNetDifferential:首样 NULL(无基线);第二样速率 = 逐
// 接口差分/流逝时间;零流量方向是 0 的合法读数(不是缺席);同刻
// 重采无速率可算,轴缺席。
func TestCollectNetDifferential(t *testing.T) {
	c, files, step := netTestCollector(t, map[string]string{
		"proc/net/dev": netDevFile(nic("ens18", 1_000_000, 2_000_000)),
	})

	first, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	if first.Net != nil {
		t.Fatal("first sample must carry no net rates (no baseline yet)")
	}
	if !containsNote(first.Notes, "first sample") {
		t.Fatalf("first sample note missing: %v", first.Notes)
	}

	// +10s:收 +500_000(50_000 B/s),发零增量(0 B/s 合法读数)。
	step(10 * time.Second)
	files["proc/net/dev"] = netDevFile(nic("ens18", 1_500_000, 2_000_000))
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if second.Net == nil || second.Net.RecvBytesPerSec != 50_000 || second.Net.SentBytesPerSec != 0 {
		t.Fatalf("net = %+v, want recv 50000 B/s sent 0 B/s", second.Net)
	}

	// 同刻重采(不推进时钟):无流逝时间,速率不可观察,轴缺席。
	third, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #3: %v", err)
	}
	if third.Net != nil || !containsNote(third.Notes, "no elapsed time") {
		t.Fatalf("same-tick resample: net = %+v, notes = %v", third.Net, third.Notes)
	}
}

// TestCollectNetVanishedInterfaceNoUnderflow:验收负例——被跟踪接口在
// 两样之间消失(veth 删除/容器停止是常态):总量差分会倒退下溢,
// 逐 NIC 差分求和只计在场接口的真实增量,消失接口贡献 0。
func TestCollectNetVanishedInterfaceNoUnderflow(t *testing.T) {
	c, files, step := netTestCollector(t, map[string]string{
		// eth1(不在过滤清单)持有 5_000_000 收字节,中途消失。
		"proc/net/dev": netDevFile(nic("ens18", 1_000_000, 0), nic("eth1", 5_000_000, 0)),
	})
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	// +10s:只剩 ens18,收 +500_000。若按总量差分:6_000_000 →
	// 1_500_000 倒退,负数/伪重置都可能;逐 NIC 差分 = 50_000 B/s。
	step(10 * time.Second)
	files["proc/net/dev"] = netDevFile(nic("ens18", 1_500_000, 0))
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if second.Net == nil || second.Net.RecvBytesPerSec != 50_000 {
		t.Fatalf("net = %+v, want recv 50000 B/s from the surviving NIC only", second.Net)
	}
}

// TestCollectNetNewInterfaceSeedsSilently:两样之间出现的接口本轮只
// 播种基线(贡献 0),下一样起计入。
func TestCollectNetNewInterfaceSeedsSilently(t *testing.T) {
	c, files, step := netTestCollector(t, map[string]string{
		"proc/net/dev": netDevFile(nic("ens18", 1_000_000, 0)),
	})
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	step(10 * time.Second)
	files["proc/net/dev"] = netDevFile(nic("ens18", 1_000_000, 0), nic("eth1", 5_000_000, 0))
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if second.Net == nil || second.Net.RecvBytesPerSec != 0 {
		t.Fatalf("net = %+v, want 0 — the new NIC only seeds its baseline this round", second.Net)
	}
}

// TestCollectNetFiltersVirtualInterfaces:验收腿——默认清单滤掉
// lo/docker/br-/veth/bond/cali 前缀;显式空清单 = 有意不过滤(lo 也
// 计入);清单可配(自定义前缀生效)。虚拟接口在两样间同步增流量,
// 速率只计通过过滤的接口。
func TestCollectNetFiltersVirtualInterfaces(t *testing.T) {
	virtual := []nicCountersWithName{
		nic("lo", 900_000, 900_000),
		nic("docker0", 800_000, 800_000),
		nic("br-aaf61a86d876", 700_000, 700_000),
		nic("veth6d8099a", 600_000, 600_000),
		nic("bond0", 500_000, 500_000),
		nic("cali123abc", 400_000, 400_000),
	}
	// 第二拍:ens18 发 +1_000_000,每个虚拟接口发 +100_000。
	bumpVirtual := func(n nicCountersWithName) nicCountersWithName {
		return nic(n.name, n.rx, n.tx+100_000)
	}
	cases := []struct {
		name   string
		filter []string
		// 通过过滤的接口发送增量之和 / 10s:默认滤全部 6 个虚拟
		// 前缀 = 1_000_000;显式空清单全计 = 1_600_000;自定义只
		// 滤 lo/docker = 1_000_000 + 4×100_000。
		wantSentPerSec uint64
	}{
		{"default filter drops all virtual prefixes", nil, 100_000},
		{"explicit empty filter tracks virtual NICs too", []string{}, 160_000},
		{"custom list filters only named prefixes", []string{"lo", "docker"}, 140_000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			all := append([]nicCountersWithName{nic("ens18", 0, 0)}, virtual...)
			c, files, step := netTestCollector(t, map[string]string{
				"proc/net/dev": netDevFile(all...),
			})
			c.VirtualNICPrefixes = tc.filter
			if _, err := c.Collect(context.Background()); err != nil {
				t.Fatalf("Collect #1: %v", err)
			}
			step(10 * time.Second)
			bumped := []nicCountersWithName{nic("ens18", 0, 1_000_000)}
			for _, v := range virtual {
				bumped = append(bumped, bumpVirtual(v))
			}
			files["proc/net/dev"] = netDevFile(bumped...)
			second, err := c.Collect(context.Background())
			if err != nil {
				t.Fatalf("Collect #2: %v", err)
			}
			if second.Net == nil || second.Net.SentBytesPerSec != tc.wantSentPerSec {
				t.Fatalf("sent rate = %+v, want %d B/s", second.Net, tc.wantSentPerSec)
			}
		})
	}
}

// TestCollectNetPseudoResetThreshold:验收腿——聚合速率超 10 GB/s =
// 计数器跳变不是物理流量:本样轴缺席(不落 0),基线清空,下一样
// 重新播种(首样语义)。
func TestCollectNetPseudoResetThreshold(t *testing.T) {
	c, files, step := netTestCollector(t, map[string]string{
		"proc/net/dev": netDevFile(nic("ens18", 0, 0)),
	})
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	// +1s 收 20_000_000_000 字节 = 20 GB/s > 10 GB/s 阈值。
	step(1 * time.Second)
	files["proc/net/dev"] = netDevFile(nic("ens18", 20_000_000_000, 0))
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if second.Net != nil {
		t.Fatalf("implausible rate must be absent, got %+v", second.Net)
	}
	if !containsNote(second.Notes, "plausibility threshold") {
		t.Fatalf("pseudo-reset note missing: %v", second.Notes)
	}
	// 基线已清:第三样回到首样语义(播种)。
	step(1 * time.Second)
	third, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #3: %v", err)
	}
	if third.Net != nil || !containsNote(third.Notes, "first sample") {
		t.Fatalf("after reset the next sample re-seeds: net=%v notes=%v", third.Net, third.Notes)
	}
}

// TestCollectNetCounterRegressionCountsFromZero:单接口计数器倒退
// (重置/驱动重载)= 从零数到当前值,不按回绕补偿(beszel 同款)。
func TestCollectNetCounterRegressionCountsFromZero(t *testing.T) {
	c, files, step := netTestCollector(t, map[string]string{
		"proc/net/dev": netDevFile(nic("ens18", 1_000_000, 1_000_000)),
	})
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	// +10s:计数器重置后只数到 100_000 → 10_000 B/s(而非负数/巨数)。
	step(10 * time.Second)
	files["proc/net/dev"] = netDevFile(nic("ens18", 100_000, 100_000))
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if second.Net == nil || second.Net.RecvBytesPerSec != 10_000 || second.Net.SentBytesPerSec != 10_000 {
		t.Fatalf("net = %+v, want 10000/10000 B/s counted from zero after reset", second.Net)
	}
}

// TestCollectNetBaselineSurvivesUnreadableRound:net/dev 一拍读不出:
// 轴缺席记 Note,基线保留,恢复后差分跨故障接续(基线时刻 → 恢复
// 时刻的全量增量摊到全程)。
func TestCollectNetBaselineSurvivesUnreadableRound(t *testing.T) {
	c, files, step := netTestCollector(t, map[string]string{
		"proc/net/dev": netDevFile(nic("ens18", 1_000_000, 0)),
	})
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	step(5 * time.Second)
	delete(files, "proc/net/dev")
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if second.Net != nil || !containsNote(second.Notes, "net:") {
		t.Fatalf("unreadable round: net=%v notes=%v", second.Net, second.Notes)
	}
	// 恢复:再 +5s 计 500_000 增量 → 500_000/10s = 50_000 B/s
	// (基线仍是首样,差分跨故障接续)。
	step(5 * time.Second)
	files["proc/net/dev"] = netDevFile(nic("ens18", 1_500_000, 0))
	third, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #3: %v", err)
	}
	if third.Net == nil || third.Net.RecvBytesPerSec != 50_000 {
		t.Fatalf("net = %+v, want 50000 B/s resuming across the failed round", third.Net)
	}
}
