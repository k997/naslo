package system

// 主机指标观察(naslo-uty.1,docs/architecture.md §10 "System 提供
// CPU/Memory、主板/温度/传感器…和轻量短期历史")。
//
// 纯文件解析,零 exec:/proc/stat 的聚合计行、/proc/meminfo 的 kB 行、
// /sys/class/thermal/thermal_zone*/temp 的毫度读数——全部经注入的文件
// seam(Sources)读取,测试在 fixture 目录上跑完整解析,生产默认读真实
// procfs/sysfs(与 platform/hw 的 seam 纪律同族:seam 缺省读真实文件,
// 测试注入)。
//
// 缺席语义(§10 能力探测的落点):温度源缺席(无 thermal_zone 目录)
// 是合法的"该轴无数据",不是故障也不是健康——Sample.Temps 为空,采集
// 成功;CPU 首样没有差分基线,CPUPercent 缺席(NULL),从不落 0 冒充
// "空闲"(docs/lessons/concurrency.md §7:失败/缺席 = 字段缺席,不用
// 零值化妆)。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CPUSample 是 /proc/stat 聚合行的累计 jiffies 快照:Busy+Idle = 全部
// 时间。占用率是两次采样的差分,单样没有占用率可言。
type CPUSample struct {
	// Busy 是 user+nice+system+irq+softirq+steal 的累计 jiffies。
	Busy uint64
	// Idle 是 idle+iowait 的累计 jiffies。
	Idle uint64
}

// ParseCPUJiffies 从 /proc/stat 内容取聚合 "cpu" 行的 Busy/Idle 计数。
// 缺聚合行或字段不可解析是错误(损坏输入,不猜零)。
func ParseCPUJiffies(data []byte) (CPUSample, error) {
	for _, line := range strings.Split(string(data), "\n") {
		// 聚合行恒为 "cpu" + 空格 + 字段;per-cpu 行 "cpu0"… 不匹配。
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)[1:]
		if len(fields) < 5 {
			return CPUSample{}, fmt.Errorf("system: /proc/stat cpu line has %d fields, want at least 5", len(fields))
		}
		var vals [5]uint64
		for i, f := range fields[:5] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				return CPUSample{}, fmt.Errorf("system: /proc/stat cpu field %d %q: %w", i, f, err)
			}
			vals[i] = v
		}
		// fields: user nice system idle iowait (irq softirq steal 之后
		// 的字段计入 Busy 一侧,内核版本差异不影响 idle 侧定义)。
		idle := vals[3] + vals[4]
		busy := vals[0] + vals[1] + vals[2]
		// 剩余字段(irq/softirq/steal…)若存在,同样记入 Busy。
		for i := 5; i < len(fields); i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return CPUSample{}, fmt.Errorf("system: /proc/stat cpu field %d %q: %w", i, fields[i], err)
			}
			busy += v
		}
		return CPUSample{Busy: busy, Idle: idle}, nil
	}
	return CPUSample{}, errors.New("system: /proc/stat has no aggregate cpu line")
}

// CPUUsagePercent 是两次采样之间的总体占用率(0..100)。总差分为零
// (同刻重采、计数器回绕)时不可判定——ok=false,调用方把该轴记为
// 缺席,绝不落 0。
func CPUUsagePercent(prev, cur CPUSample) (percent float64, ok bool) {
	if cur.Busy+cur.Idle < prev.Busy+prev.Idle {
		return 0, false // 计数器回绕/非单调:差分不可信
	}
	total := (cur.Busy + cur.Idle) - (prev.Busy + prev.Idle)
	if total == 0 {
		return 0, false
	}
	busyDelta := cur.Busy - prev.Busy
	return float64(busyDelta) / float64(total) * 100, true
}

// MemUsage 是 /proc/meminfo 的内存账。Available 是"服务实际可用"
// (MemAvailable:含可回收页,内核口径),不是 MemFree。
type MemUsage struct {
	TotalBytes     uint64
	AvailableBytes uint64
}

// UsedBytes 是 Available 口径下的已用字节(Total−Available,饱和减)。
func (m MemUsage) UsedBytes() uint64 {
	if m.AvailableBytes > m.TotalBytes {
		return 0
	}
	return m.TotalBytes - m.AvailableBytes
}

// ParseMemInfo 提取 MemTotal 与 MemAvailable(kB 行,×1024 落字节)。
// 任一缺失是错误:这两个键自 2.6 起恒在,缺了说明解析目标不是
// meminfo。
func ParseMemInfo(data []byte) (MemUsage, error) {
	var mem MemUsage
	var haveTotal, haveAvail bool
	for _, line := range strings.Split(string(data), "\n") {
		key, rest, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		var target *uint64
		switch strings.TrimSpace(key) {
		case "MemTotal":
			target, haveTotal = &mem.TotalBytes, true
		case "MemAvailable":
			target, haveAvail = &mem.AvailableBytes, true
		default:
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return MemUsage{}, fmt.Errorf("system: meminfo %s has no value", key)
		}
		kb, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return MemUsage{}, fmt.Errorf("system: meminfo %s value %q: %w", key, fields[0], err)
		}
		if len(fields) > 1 && fields[1] != "kB" {
			return MemUsage{}, fmt.Errorf("system: meminfo %s unit %q, want kB", key, fields[1])
		}
		*target = kb * 1024
	}
	if !haveTotal || !haveAvail {
		return MemUsage{}, fmt.Errorf("system: meminfo missing MemTotal=%v MemAvailable=%v", haveTotal, haveAvail)
	}
	return mem, nil
}

// ThermalReading 是一个 thermal_zone 的一次读数。
type ThermalReading struct {
	// Name 是 sysfs 目录名(thermal_zone0…)——稳定身份。
	Name string
	// Type 是 type 文件内容(x86_pkg_temp…),缺失为空串。
	Type string
	// Celsius 是 temp 毫度读数换算值(可为负:零下读数合法)。
	Celsius float64
}

// ParseThermalTemp 解析 thermal_zone temp 文件(整数毫度,可为负)。
func ParseThermalTemp(content string) (float64, error) {
	s := strings.TrimSpace(content)
	milli, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("system: thermal temp %q: %w", s, err)
	}
	return float64(milli) / 1000.0, nil
}

// Sources 是文件读取 seam。ProcRoot/SysRoot 空值回落 /proc、/sys;
// ReadFile/ReadDir nil 回落 os.ReadFile/os.ReadDir(真实宿主)。测试
// 注入纯函数在 fixture 上跑完整解析。
type Sources struct {
	ProcRoot string
	SysRoot  string
	ReadFile func(path string) ([]byte, error)
	ReadDir  func(path string) ([]string, error)
}

func (s Sources) procRoot() string {
	if s.ProcRoot != "" {
		return s.ProcRoot
	}
	return "/proc"
}

func (s Sources) sysRoot() string {
	if s.SysRoot != "" {
		return s.SysRoot
	}
	return "/sys"
}

func (s Sources) readFile(path string) ([]byte, error) {
	if s.ReadFile != nil {
		return s.ReadFile(path)
	}
	return os.ReadFile(path)
}

// readDir 返回目录内条目名(升序,os.ReadDir 保证);目录不存在 =
// 空集,不是错误(能力缺席)。其他 I/O 错误如实上抛。
func (s Sources) readDir(path string) ([]string, error) {
	if s.ReadDir != nil {
		return s.ReadDir(path)
	}
	entries, err := os.ReadDir(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names, nil
}

// Sample 是一次采集的全量观测:每轴自带缺席形态(nil 切片元素/空
// 切片 + Notes 说明原因)。
type Sample struct {
	// CollectedAt 是实际采集时刻(新鲜度锚点,与 observe.Cache 的
	// 采集时刻语义一致)。
	CollectedAt time.Time
	// CPUPercent 是相对上一采样的总体占用;nil = 本样不可观察:首样
	// 无基线,或 /proc/stat 失败(原因记 Notes)。
	CPUPercent *float64
	// Mem 是内存账;nil = /proc/meminfo 不可观察(原因记 Notes)。
	Mem *MemUsage
	// Temps 是热区读数;空 = 宿主无 thermal_zone(合法缺席)或全部
	// 读数失败(逐区记 Notes)。顺序 = sysfs 目录名升序,确定性。
	Temps []ThermalReading
	// Fans 是风扇转速读数(fans.go,naslo-04ke);空 = 宿主无 hwmon
	// 风扇传感器(合法缺席,VM 常态)。顺序 = 传感器键升序,确定性。
	Fans []FanReading
	// Net 是 NIC 聚合速率(netio.go,naslo-lo8q);nil = 本样不可观察:
	// 首样无差分基线、/proc/net/dev 失败或伪重置(原因记 Notes)。
	Net *NetRates
	// Disks 是每盘 I/O 速率(diskio.go,naslo-akwn);空 = 无承载文件
	// 系统的 diskstats 设备、首样只播种基线或全部盘缺席(原因记
	// Notes)。顺序 = 设备名升序,确定性。
	Disks []DiskRate
	// Notes 记录缺席/局部失败原因(诊断面,不参与任何判定)。
	Notes []string
}

// Collector 把 Sources 采成 Sample,自带 CPU 差分基线(进程内,重启
// 即从零开始——首样 CPU 缺席是常态,不是故障)。
type Collector struct {
	Sources
	// Clock 是采集时钟 seam(测试注入;nil 用 time.Now)。
	Clock func() time.Time
	// VirtualNICPrefixes 是 NIC 速率轴的虚拟接口前缀过滤清单
	// (netio.go):nil = DefaultVirtualNICPrefixes;显式空切片 =
	// 有意不过滤(连 lo 也计,调用方的明确选择,不是静默关闭)。
	VirtualNICPrefixes []string

	mu   sync.Mutex
	last *CPUSample
	// fans 是风扇 hwmon 发现缓存(fans.go:拓扑发现每进程一次)。
	fans fanScan
	// net 是 NIC 差分基线(netio.go)。
	net netState
	// disks 是每盘 I/O 差分基线(diskio.go)。
	disks diskState
}

// NewCollector 以给定来源构造采集器。
func NewCollector(src Sources) *Collector {
	return &Collector{Sources: src}
}

func (c *Collector) now() time.Time {
	if c.Clock != nil {
		return c.Clock()
	}
	return time.Now()
}

// Collect 采一轮。整源不可用(stat 与 meminfo 都读不到)是观察失败,
// 返回错误;单轴缺席(首样 CPU、无热区、单区解析失败)是合法缺席,
// 以 nil/空集 + Note 呈现,不折叠成零值,也不冒充错误。调用方
// (observe 缓存)对 error 与缺席各按各的语义处理——采集失败上抛、
// 事实缺席照常发布。
func (c *Collector) Collect(ctx context.Context) (Sample, error) {
	if err := ctx.Err(); err != nil {
		return Sample{}, err
	}
	s := Sample{CollectedAt: c.now()}

	// CPU:读聚合行,与上一基线差分;基线在场则替换,缺席则本次无占用
	// 率(首样语义)。
	if data, err := c.readFile(filepath.Join(c.procRoot(), "stat")); err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("cpu: /proc/stat unreadable: %v", err))
	} else if cur, err := ParseCPUJiffies(data); err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("cpu: /proc/stat parse: %v", err))
	} else {
		c.mu.Lock()
		prev := c.last
		c.last = &cur
		c.mu.Unlock()
		if prev != nil {
			if pct, ok := CPUUsagePercent(*prev, cur); ok {
				s.CPUPercent = &pct
			} else {
				s.Notes = append(s.Notes, "cpu: no monotonic delta between samples")
			}
		} else {
			s.Notes = append(s.Notes, "cpu: first sample, no baseline yet")
		}
	}

	// 内存:两键齐了才算采到;失败是内存轴缺席(单轴,不拖垮整轮)。
	if data, err := c.readFile(filepath.Join(c.procRoot(), "meminfo")); err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("mem: /proc/meminfo unreadable: %v", err))
	} else if mem, err := ParseMemInfo(data); err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("mem: /proc/meminfo parse: %v", err))
	} else {
		s.Mem = &mem
	}

	// 温度:thermal_zone 目录整体缺席 = 合法缺席(无传感器是宿主的
	// 事实,不是故障);单区读不到/解析失败逐区记 Note,其余区照常。
	zones, err := c.readDir(filepath.Join(c.sysRoot(), "class", "thermal"))
	if err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("thermal: scan failed: %v", err))
	}
	for _, name := range zones {
		if !strings.HasPrefix(name, "thermal_zone") {
			continue
		}
		dir := filepath.Join(c.sysRoot(), "class", "thermal", name)
		tempData, err := c.readFile(filepath.Join(dir, "temp"))
		if err != nil {
			s.Notes = append(s.Notes, fmt.Sprintf("thermal %s: temp unreadable: %v", name, err))
			continue
		}
		celsius, err := ParseThermalTemp(string(tempData))
		if err != nil {
			s.Notes = append(s.Notes, fmt.Sprintf("thermal %s: %v", name, err))
			continue
		}
		zoneType := ""
		if td, err := c.readFile(filepath.Join(dir, "type")); err == nil {
			zoneType = strings.TrimSpace(string(td))
		}
		s.Temps = append(s.Temps, ThermalReading{Name: name, Type: zoneType, Celsius: celsius})
	}

	// 风扇:hwmon 发现缓存一次,逐传感器读 fan*_input(fans.go,
	// naslo-04ke)。
	c.collectFans(&s)

	// NIC 聚合速率:/proc/net/dev 逐接口差分后求和(netio.go,
	// naslo-lo8q)。
	c.collectNet(&s, s.CollectedAt)

	// 每盘 I/O:/proc/diskstats 差分 + 挂载点→设备映射(diskio.go,
	// naslo-akwn)。
	c.collectDisks(&s, s.CollectedAt)

	if s.CPUPercent == nil && s.Mem == nil && s.Net == nil && len(s.Temps) == 0 && len(s.Fans) == 0 &&
		len(s.Disks) == 0 && len(s.Notes) > 0 &&
		!allNotesCPUAndThermal(s) {
		// 六轴全缺席且内存轴是失败(非"无热区"式合法缺席):没有采到
		// 任何事实,这是观察失败,不是全零的"健康"样本。
		return Sample{}, fmt.Errorf("system: metric sources unavailable: %s", strings.Join(s.Notes, "; "))
	}
	return s, nil
}

// allNotesCPUAndThermal 判定 Notes 是否只涉及 CPU 与温度两轴:那意味
// 着 meminfo 成功落账(Mem 非 nil),不属于"三轴全缺席"。
func allNotesCPUAndThermal(s Sample) bool {
	if s.Mem != nil {
		return true
	}
	for _, n := range s.Notes {
		if !strings.HasPrefix(n, "cpu:") && !strings.HasPrefix(n, "thermal ") {
			return false
		}
	}
	return true
}
