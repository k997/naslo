package system

// diskio.go — 每盘 I/O 速率轴(naslo-akwn):/proc/diskstats 裸读差分。
// 差分数学吸收自 beszel agent/disk.go(MIT,Copyright (c) 2024 henrygd,
// commit bb23f99;来源登记 THIRD_PARTY_NOTICES.md),不引入 gopsutil,
// 解析与缺席语义按本域纪律重写:
//   - 32 位毫秒计数回绕(:819-827 ioTimeDelta):/proc/diskstats 的
//     读/写/IO/加权 IO 四个毫秒字段在内核是无符号 32 位,忙盘数天
//     即回绕到零——cur < prev 且 prev ≤ 2^32 按 2^32 补偿,prev 已
//     超过 2^32 的倒退按设备重置计(0 增量);
//   - 伪重置阈值(:735-740):吞吐超过 50_000 MiB/s = 计数不是物理
//     可达速率(计数器跳变),该盘本样不作数——重播种基线、缺席,
//     不落 0;
//   - 字节/操作计数(64 位)倒退 = 设备计数重置,同走重播种,不按
//     回绕补偿(毫秒字段才回绕);
//   - 挂载点→I/O 设备映射三策略(:472-536):精确(基名相等)→
//     前缀(任一为另一前缀,取最活跃候选:字节↓、操作↓、名字升序)
//     → 最活跃兜底(仅根挂载映射不到时,ZFS 数据集名与 diskstats
//     无关的形态)。
//
// 挂载设备表裸读 /proc/self/mounts(/dev/ 前缀设备);跟踪集 = 挂载
// 设备经映射命中的 diskstats 条目(beszel fsNames 同款口径:只报
// 承载文件系统的设备,分区/整盘由挂载表决定,避免分区与整盘双计,
// loop/ram 等虚拟盘天然不进)。已知缺口(如实记录):mapper 符号链
// /dev/mapper/xxx → dm-N 的解析(beszel 经 filepath.EvalSymlinks)
// 未搬——它在三策略之外,待真实 LVM/LUKS 部署需求立票再补。
//
// 缺席词汇:首样/新盘只播种基线,Disks 不含该盘(差分无基线不可
// 算,不落 0);盘卸载即从跟踪集消失并弃基线(重挂按新盘播种,不
// 用陈旧基线算差分);await 在窗口内无操作 = nil(无事实),不是 0。

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// diskSectorBytes 是 /proc/diskstats 扇区字段的固定单位(内核口径,
// 与物理扇区大小无关)。
const diskSectorBytes = 512

// diskIoPseudoResetThreshold 是吞吐伪重置阈值(beszel :735-740 的
// 50_000 MiB/s,字节口径)。
const diskIoPseudoResetThreshold = 50_000 * 1048576 // bytes/sec

// DiskRate 是一块盘(承载文件系统的 diskstats 设备)的差分速率。
type DiskRate struct {
	// Device 是 diskstats 设备名(sda3/nvme0n1p2…),映射后的跟踪键。
	Device string
	// ReadIOPS/WriteIOPS 是每秒读/写完成数。
	ReadIOPS, WriteIOPS float64
	// ReadBytesPerSec/WriteBytesPerSec 是读/写字节吞吐。
	ReadBytesPerSec, WriteBytesPerSec uint64
	// ReadAwaitMs/WriteAwaitMs 是每操作平均耗时(毫秒,iostat 的
	// r_await/w_await);nil = 窗口内该方向无操作(无事实,不落 0)。
	ReadAwaitMs, WriteAwaitMs *float64
	// UtilPercent 是设备有 I/O 在进行的墙钟占比(0..100)。
	UtilPercent float64
	// QueueDepth 是加权 I/O 时间/墙钟 = 平均在途请求数(可 >1)。
	QueueDepth float64
}

// diskCounters 是一个设备的累计计数快照(sectors 为原始扇区数)。
type diskCounters struct {
	reads, readSectors, readMs    uint64
	writes, writeSectors, writeMs uint64
	ioMs, weightedMs              uint64
}

// diskSnapshot 是差分基线:计数快照 + 基线时刻。
type diskSnapshot struct {
	counters diskCounters
	at       time.Time
}

// diskState 是 Collector 的每盘差分基线(单写采集循环独占,与
// CPU/NIC 基线同族:进程内,重启即从零开始)。
type diskState struct {
	mu        sync.Mutex
	baselines map[string]diskSnapshot
}

// mountDevice 是 /proc/self/mounts 的一条块设备挂载。
type mountDevice struct {
	device     string
	mountpoint string
}

// ParseDiskStats 解析 /proc/diskstats:每行 `major minor name` + 至少
// 11 个计数(读完成/读合并/读扇区/读毫秒/写完成/写合并/写扇区/写
// 毫秒/在途/IO 毫秒/加权 IO 毫秒;4.18+ 追加 discard、5.5+ 追加
// flush 字段——多余字段忽略)。字段数不足/非数字 = 协议偏差,typed
// 错误(实样:本机 17 字段行,fixture 逐字钉)。
func ParseDiskStats(data []byte) (map[string]diskCounters, error) {
	counters := make(map[string]diskCounters)
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		// 3 个标识列 + 11 个核心计数 = 14;discard/flush 追加字段
		// 在尾部,不参与本轴,忽略。
		if len(fields) < 14 {
			return nil, fmt.Errorf("system: /proc/diskstats line has %d fields, want at least 14: %q", len(fields), line)
		}
		var vals [11]uint64
		for i := 3; i < 14; i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("system: /proc/diskstats %s field %d %q: %w", fields[2], i, fields[i], err)
			}
			vals[i-3] = v
		}
		counters[fields[2]] = diskCounters{
			reads: vals[0], readSectors: vals[2], readMs: vals[3],
			writes: vals[4], writeSectors: vals[6], writeMs: vals[7],
			ioMs: vals[9], weightedMs: vals[10],
		}
	}
	return counters, nil
}

// ParseMountDevices 解析 /proc/self/mounts 的 (device, mountpoint)
// 对(全部行;虚拟文件系统/数据集名——proc/sysfs/overlay/zroot/…——
// 不带 /dev/ 前缀,保留给根挂载判定,映射阶段再滤)。mountpoint 只
// 用于根判定,根不含八进制转义,不解转义。
func ParseMountDevices(data []byte) []mountDevice {
	var mounts []mountDevice
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		mounts = append(mounts, mountDevice{device: fields[0], mountpoint: fields[1]})
	}
	return mounts
}

// normalizeDiskName 把设备引用规范化为比较基名(/dev/sda1 → sda1)。
func normalizeDiskName(device string) string {
	name := strings.TrimSpace(device)
	if name == "" {
		return ""
	}
	return filepath.Base(name)
}

// diskPrefixRelated 判定两个基名是否前缀相关(sda3 vs sda:分区与
// 整盘;相等不算)。
func diskPrefixRelated(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

// FindDiskIoDevice 是挂载点→I/O 设备映射前两策略(beszel
// findIoDevice:472-497):精确基名命中直接返回;否则在前缀相关候选
// 中取最活跃(字节↓、操作↓、名字升序——确定性平局)。第三策略
// (最活跃兜底)见 MostActiveDiskIoDevice。
func FindDiskIoDevice(requested string, counters map[string]diskCounters) (string, bool) {
	want := normalizeDiskName(requested)
	if want == "" {
		return "", false
	}
	var best string
	var bestCounters diskCounters
	for name, c := range counters {
		normalized := normalizeDiskName(name)
		if normalized == want {
			return name, true // 精确:遍历序无关,立即定案
		}
		if !diskPrefixRelated(normalized, want) {
			continue
		}
		if best == "" || diskMoreActive(c, bestCounters, name, best) {
			best, bestCounters = name, c
		}
	}
	return best, best != ""
}

// MostActiveDiskIoDevice 是第三策略(beszel mostActiveIoDevice):全
// 体计数里最活跃的设备,根挂载映射不到时的兜底;空表返回空串。
func MostActiveDiskIoDevice(counters map[string]diskCounters) string {
	var best string
	var bestCounters diskCounters
	for name, c := range counters {
		if best == "" || diskMoreActive(c, bestCounters, name, best) {
			best, bestCounters = name, c
		}
	}
	return best
}

// diskMoreActive 是活跃度全序:字节↓、操作↓、名字升序(平局确定)。
func diskMoreActive(a, b diskCounters, aName, bName string) bool {
	ab, bb := (a.readSectors+a.writeSectors)*diskSectorBytes, (b.readSectors+b.writeSectors)*diskSectorBytes
	if ab != bb {
		return ab > bb
	}
	ao, bo := a.reads+a.writes, b.reads+b.writes
	if ao != bo {
		return ao > bo
	}
	return aName < bName
}

// ioTimeDelta 是累计毫秒计数的增量(beszel :819-827 黄金数学):
// /proc/diskstats 的毫秒字段是 32 位,回绕按 2^32 补偿;prev 已超
// 2^32 的倒退不是回绕,按重置计 0。
func ioTimeDelta(cur, prev uint64) uint64 {
	if cur >= prev {
		return cur - prev
	}
	if prev <= math.MaxUint32 {
		return cur + (1<<32 - prev)
	}
	return 0
}

// collectDisks 采一轮每盘 I/O 速率。diskstats/mounts 任一不可读 =
// 整轴缺席记 Note(基线保留,恢复后差分接续);映射阶段每挂载设备
// 独立判定,映射不到的设备缺席记 Note,不拖垮其余盘。
func (c *Collector) collectDisks(s *Sample, now time.Time) {
	dsData, err := c.readFile(filepath.Join(c.procRoot(), "diskstats"))
	if err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("disk: /proc/diskstats unreadable: %v", err))
		return
	}
	counters, err := ParseDiskStats(dsData)
	if err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("disk: %v", err))
		return
	}
	mountsData, err := c.readFile(filepath.Join(c.procRoot(), "self", "mounts"))
	if err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("disk: /proc/self/mounts unreadable: %v", err))
		return
	}
	mounts := ParseMountDevices(mountsData)

	// 策略一/二:精确与前缀,把挂载设备映到 diskstats 条目;只有
	// /dev/ 前缀设备参与映射(虚拟文件系统/数据集名只参与根判定);
	// 同一设备多挂载点(绑定挂载/btrfs 子卷)只跟踪一次;映射不到
	// 的设备缺席记 Note(去重)。
	tracked := make(map[string]bool, len(mounts))
	rootMounted, rootMapped := false, false
	unmapped := map[string]bool{}
	for _, m := range mounts {
		if m.mountpoint == "/" {
			rootMounted = true
		}
		if !strings.HasPrefix(m.device, "/dev/") {
			continue
		}
		dev, ok := FindDiskIoDevice(m.device, counters)
		if !ok {
			unmapped[m.device] = true
			continue
		}
		if m.mountpoint == "/" {
			rootMapped = true
		}
		tracked[dev] = true
	}
	for _, dev := range sortedKeys(unmapped) {
		s.Notes = append(s.Notes, fmt.Sprintf("disk: mount device %s has no /proc/diskstats match", dev))
	}
	// 策略三:根挂载映射不到(典型 ZFS:数据集名与 diskstats 无关)
	// → 最活跃设备兜底(beszel addLastResortRootFs),Note 钉住这是
	// 兜底判定,不是映射事实。
	if rootMounted && !rootMapped {
		if fallback := MostActiveDiskIoDevice(counters); fallback != "" {
			tracked[fallback] = true
			s.Notes = append(s.Notes, fmt.Sprintf(
				"disk: root mount has no /proc/diskstats match; using most active device %s as fallback", fallback))
		}
	}

	c.disks.mu.Lock()
	defer c.disks.mu.Unlock()
	if c.disks.baselines == nil {
		c.disks.baselines = make(map[string]diskSnapshot)
	}
	seeded := 0
	for _, dev := range sortedKeys(tracked) {
		cur := counters[dev]
		prev, ok := c.disks.baselines[dev]
		if !ok {
			c.disks.baselines[dev] = diskSnapshot{counters: cur, at: now}
			seeded++
			continue
		}
		msElapsed := now.Sub(prev.at).Milliseconds()
		if msElapsed <= 0 {
			// 同刻重采:无流逝时间无速率,计数刷新,该盘本样不出。
			c.disks.baselines[dev] = diskSnapshot{counters: cur, at: now}
			continue
		}
		// 字节/操作计数倒退 = 设备计数重置,不按回绕补偿(回绕只
		// 发生在毫秒字段),重播种跳过本样。
		p := prev.counters
		if cur.reads < p.reads || cur.writes < p.writes ||
			cur.readSectors < p.readSectors || cur.writeSectors < p.writeSectors {
			c.disks.baselines[dev] = diskSnapshot{counters: cur, at: now}
			s.Notes = append(s.Notes, fmt.Sprintf("disk %s: counters regressed; baseline reseeded", dev))
			continue
		}
		readBps := (cur.readSectors - p.readSectors) * diskSectorBytes * 1000 / uint64(msElapsed)
		writeBps := (cur.writeSectors - p.writeSectors) * diskSectorBytes * 1000 / uint64(msElapsed)
		if readBps > diskIoPseudoResetThreshold || writeBps > diskIoPseudoResetThreshold {
			// 吞吐超物理上限 = 计数跳变,该盘本样不作数(beszel
			// :735-740),重播种,不落 0。
			c.disks.baselines[dev] = diskSnapshot{counters: cur, at: now}
			s.Notes = append(s.Notes, fmt.Sprintf(
				"disk %s: rate %d/%d B/s exceeds the %d B/s plausibility threshold; baseline reseeded",
				dev, readBps, writeBps, diskIoPseudoResetThreshold))
			continue
		}
		rate := DiskRate{Device: dev}
		ms := float64(msElapsed)
		rate.ReadIOPS = float64(cur.reads-p.reads) * 1000 / ms
		rate.WriteIOPS = float64(cur.writes-p.writes) * 1000 / ms
		rate.ReadBytesPerSec, rate.WriteBytesPerSec = readBps, writeBps
		if deltaReads := cur.reads - p.reads; deltaReads > 0 {
			await := float64(ioTimeDelta(cur.readMs, p.readMs)) / float64(deltaReads)
			rate.ReadAwaitMs = &await
		}
		if deltaWrites := cur.writes - p.writes; deltaWrites > 0 {
			await := float64(ioTimeDelta(cur.writeMs, p.writeMs)) / float64(deltaWrites)
			rate.WriteAwaitMs = &await
		}
		rate.UtilPercent = float64(ioTimeDelta(cur.ioMs, p.ioMs)) / ms * 100
		rate.QueueDepth = float64(ioTimeDelta(cur.weightedMs, p.weightedMs)) / ms
		s.Disks = append(s.Disks, rate)
		c.disks.baselines[dev] = diskSnapshot{counters: cur, at: now}
	}
	// 卸载/失配的盘退出跟踪集并弃基线:重挂时按新盘播种,不用陈旧
	// 基线算差分。
	for dev := range c.disks.baselines {
		if !tracked[dev] {
			delete(c.disks.baselines, dev)
		}
	}
	if seeded > 0 && len(s.Disks) == 0 {
		s.Notes = append(s.Notes, "disk: first sample, no baseline yet")
	}
}

// sortedKeys 是 map 键升序(确定性遍历/输出)。
func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
