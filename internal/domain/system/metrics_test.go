package system

// 指标观察钉测试(naslo-uty.1):/proc/stat、/proc/meminfo、
// thermal_zone 的纯文件解析在 fixture 上逐字段钉死,零 exec、零真实
// procfs 依赖。验收腿:温度源缺席(无 thermal_zone)→ 合法缺席,采集
// 成功不报错,不折叠成零读数。

import (
	"context"
	"io/fs"
	"sort"
	"strings"
	"testing"
	"time"
)

// fixtureSources 把 map 内容映射成 Sources seam:ReadFile 查表,
// ReadDir 返回前缀下的直接子名(升序;"没有子项"读作空目录)。
func fixtureSources(files map[string]string) Sources {
	return Sources{
		ProcRoot: "proc",
		SysRoot:  "sys",
		ReadFile: func(path string) ([]byte, error) {
			data, ok := files[path]
			if !ok {
				return nil, fs.ErrNotExist
			}
			return []byte(data), nil
		},
		ReadDir: func(path string) ([]string, error) {
			// 列出 path 的直接子项:更深嵌套的键以首段身份出现
			// ("sys/class/thermal/thermal_zone0/temp" 是目录
			// thermal_zone0 的子文件,列目录名一次)。
			prefix := path + "/"
			seen := map[string]bool{}
			for p := range files {
				rest, ok := strings.CutPrefix(p, prefix)
				if !ok {
					continue
				}
				seg, _, _ := strings.Cut(rest, "/")
				if seg != "" {
					seen[seg] = true
				}
			}
			names := make([]string, 0, len(seen))
			for n := range seen {
				names = append(names, n)
			}
			sort.Strings(names)
			return names, nil
		},
	}
}

const procStatFixture = `cpu  100 10 50 800 100 5 5 20 0 0
cpu0 50 5 25 400 50 2 2 10 0 0
intr 12345
ctxt 999
btime 1700000000
`

func TestParseCPUJiffies(t *testing.T) {
	s, err := ParseCPUJiffies([]byte(procStatFixture))
	if err != nil {
		t.Fatalf("ParseCPUJiffies: %v", err)
	}
	// Busy = user+nice+system+irq+softirq+steal+guest+guest_nice
	//        = 100+10+50+5+5+20+0+0 = 190;Idle = idle+iowait = 800+100 = 900。
	if s.Busy != 190 || s.Idle != 900 {
		t.Fatalf("CPU jiffies = %+v, want Busy 190 Idle 900", s)
	}
}

func TestParseCPUJiffiesFailures(t *testing.T) {
	cases := map[string]string{
		"no aggregate line": "cpu0 1 2 3 4 5\n",
		"short aggregate":   "cpu 1 2 3\n",
		"non-numeric field": "cpu 1 x 3 4 5\n",
		"empty input":       "",
	}
	for name, input := range cases {
		if _, err := ParseCPUJiffies([]byte(input)); err == nil {
			t.Fatalf("%s: parse succeeded on corrupt input", name)
		}
	}
}

func TestCPUUsagePercent(t *testing.T) {
	prev := CPUSample{Busy: 100, Idle: 900}
	cur := CPUSample{Busy: 150, Idle: 950} // total delta 100, busy delta 50
	pct, ok := CPUUsagePercent(prev, cur)
	if !ok || pct != 50 {
		t.Fatalf("CPUUsagePercent = %v/%v, want 50/true", pct, ok)
	}
	if _, ok := CPUUsagePercent(prev, prev); ok {
		t.Fatal("zero total delta must be unobservable, not 0%")
	}
	// 计数器回绕(cur 总量 < prev):差分不可信,缺席而非负数占用。
	if _, ok := CPUUsagePercent(cur, prev); ok {
		t.Fatal("counter wrap must be unobservable")
	}
}

const memInfoFixture = `MemTotal:       16384000 kB
MemFree:         8192000 kB
MemAvailable:   12288000 kB
Buffers:          512000 kB
`

func TestParseMemInfo(t *testing.T) {
	m, err := ParseMemInfo([]byte(memInfoFixture))
	if err != nil {
		t.Fatalf("ParseMemInfo: %v", err)
	}
	if m.TotalBytes != 16384000*1024 || m.AvailableBytes != 12288000*1024 {
		t.Fatalf("mem = %+v", m)
	}
	if want := uint64(16384000-12288000) * 1024; m.UsedBytes() != want {
		t.Fatalf("UsedBytes = %d, want %d", m.UsedBytes(), want)
	}
}

func TestParseMemInfoFailures(t *testing.T) {
	cases := map[string]string{
		"no keys":            "MemFree: 1 kB\n",
		"missing available":  "MemTotal: 1 kB\n",
		"missing total":      "MemAvailable: 1 kB\n",
		"non-numeric":        "MemTotal: lots kB\nMemAvailable: 1 kB\n",
		"non-kB unit":        "MemTotal: 1 MB\nMemAvailable: 1 kB\n",
		"valueless key line": "MemTotal:\nMemAvailable: 1 kB\n",
	}
	for name, input := range cases {
		if _, err := ParseMemInfo([]byte(input)); err == nil {
			t.Fatalf("%s: parse succeeded on corrupt input", name)
		}
	}
}

func TestParseThermalTemp(t *testing.T) {
	cases := []struct {
		in   string
		want float64
	}{
		{"44000\n", 44.0},
		{"-5500", -5.5}, // 零下读数是合法事实
		{"0", 0},
		{" 12500 ", 12.5},
	}
	for _, tc := range cases {
		got, err := ParseThermalTemp(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseThermalTemp(%q) = %v/%v, want %v", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "hot", "44000.5"} {
		if _, err := ParseThermalTemp(bad); err == nil {
			t.Fatalf("ParseThermalTemp(%q) accepted non-milli-degree input", bad)
		}
	}
}

func TestCollectComputesCPUPercentBetweenSamples(t *testing.T) {
	files := map[string]string{
		"proc/stat":                            procStatFixture,
		"proc/meminfo":                         memInfoFixture,
		"sys/class/thermal/thermal_zone0/temp": "44000\n",
		"sys/class/thermal/thermal_zone0/type": "x86_pkg_temp\n",
		"sys/class/thermal/thermal_zone1/temp": "12000\n",
	}
	c := NewCollector(fixtureSources(files))
	base := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	c.Clock = func() time.Time { return base }

	first, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	if first.CPUPercent != nil {
		t.Fatal("first sample must carry no CPU percent (no baseline yet)")
	}
	if !containsNote(first.Notes, "first sample") {
		t.Fatalf("first sample note missing: %v", first.Notes)
	}
	if first.Mem == nil || len(first.Temps) != 2 {
		t.Fatalf("first sample lost facts: %+v", first)
	}
	if first.Temps[0].Name != "thermal_zone0" || first.Temps[0].Type != "x86_pkg_temp" || first.Temps[0].Celsius != 44.0 {
		t.Fatalf("thermal zone 0 = %+v", first.Temps[0])
	}
	if first.Temps[1].Name != "thermal_zone1" || first.Temps[1].Type != "" {
		t.Fatalf("zone without type file = %+v", first.Temps[1])
	}

	// 第二样本:busy 从 170 涨到 270,总时间从 1070 涨到 1170 → 100% busy 增量占比
	// (busy delta 100) / (total delta 100) = 100%。
	files["proc/stat"] = "cpu  200 10 60 800 100 5 5 20 0 0\n"
	c.Clock = func() time.Time { return base.Add(30 * time.Second) }
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if second.CPUPercent == nil || *second.CPUPercent != 100 {
		t.Fatalf("second sample CPU percent = %v, want 100", second.CPUPercent)
	}
	if second.Mem == nil {
		t.Fatal("memory axis lost on second sample")
	}
}

// TestCollectThermalAbsentIsLegal:验收腿——宿主无 thermal_zone 目录:
// 采集成功、Temps 为空、不带故障语义(缺席≠错误)。
func TestCollectThermalAbsentIsLegal(t *testing.T) {
	files := map[string]string{
		"proc/stat":    procStatFixture,
		"proc/meminfo": memInfoFixture,
		// 无任何 sys/class/thermal/* 键 = 目录缺席
	}
	c := NewCollector(fixtureSources(files))
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("thermal-absent collection must succeed: %v", err)
	}
	if len(s.Temps) != 0 {
		t.Fatalf("temps = %+v, want empty (legal absence)", s.Temps)
	}
	for _, n := range s.Notes {
		if strings.HasPrefix(n, "thermal") {
			t.Fatalf("legal absence must not generate notes: %v", s.Notes)
		}
	}
}

// TestCollectPartialZoneFailure:单区 temp 损坏只打掉那一区——其余区
// 照常,失败逐区记 Note(部分事实,不折叠)。
func TestCollectPartialZoneFailure(t *testing.T) {
	files := map[string]string{
		"proc/stat":                            procStatFixture,
		"proc/meminfo":                         memInfoFixture,
		"sys/class/thermal/thermal_zone0/temp": "not-a-number",
		"sys/class/thermal/thermal_zone1/temp": "55000",
	}
	c := NewCollector(fixtureSources(files))
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("partial zone failure must not fail the sample: %v", err)
	}
	if len(s.Temps) != 1 || s.Temps[0].Name != "thermal_zone1" {
		t.Fatalf("temps = %+v, want only zone1", s.Temps)
	}
	if !containsNote(s.Notes, "thermal_zone0") {
		t.Fatalf("failed zone must be noted: %v", s.Notes)
	}
}

// TestCollectAllSourcesMissingIsFailure:stat 与 meminfo 都读不到——
// 一个事实都没采到,这是观察失败(错误),不是全零的"健康"样本
// (concurrency.md §7:失败绝不化妆成成功)。
func TestCollectAllSourcesMissingIsFailure(t *testing.T) {
	c := NewCollector(fixtureSources(map[string]string{}))
	if _, err := c.Collect(context.Background()); err == nil {
		t.Fatal("all-sources-missing collection must be an observation failure")
	}
}

func TestCollectRespectsContext(t *testing.T) {
	c := NewCollector(fixtureSources(map[string]string{
		"proc/stat":    procStatFixture,
		"proc/meminfo": memInfoFixture,
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Collect(ctx); err == nil {
		t.Fatal("cancelled context must end the collect as ctx error")
	}
}

func TestMemUsageSaturates(t *testing.T) {
	m := MemUsage{TotalBytes: 100, AvailableBytes: 120} // 病态:可用>总量
	if m.UsedBytes() != 0 {
		t.Fatalf("UsedBytes = %d, want 0 (saturating subtract)", m.UsedBytes())
	}
}

func containsNote(notes []string, substr string) bool {
	for _, n := range notes {
		if strings.Contains(n, substr) {
			return true
		}
	}
	return false
}
