package system

// 每盘 I/O 轴钉测(naslo-akwn):/proc/diskstats 裸读解析、挂载点→
// 设备映射三策略(表驱动)与差分数学在 fixture 上竖切钉死,行格式
// 逐字取自本机 /proc/diskstats、/proc/self/mounts 实样(工程纪律 9)。
// 黄金用例吸收 beszel agent/disk_io_linux_test.go(:688-827 数学):
// 32 位毫秒计数回绕、伪重置阈值、差分基线播种。

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// diskStatsLine 组装 /proc/diskstats 一行(14 核心字段形态)。
func diskStatsLine(major, minor int, dev string, c diskCounters) string {
	return fmt.Sprintf(" %d       %d %s %d 0 %d %d %d 0 %d %d 0 %d %d\n",
		major, minor, dev, c.reads, c.readSectors, c.readMs, c.writes, c.writeSectors, c.writeMs, c.ioMs, c.weightedMs)
}

func diskStatsFile(lines ...string) string { return strings.Join(lines, "") }

func TestParseDiskStats(t *testing.T) {
	// 实样行(本机,17 字段含 discard/flush 追加):核心 11 列位不受
	// 追加字段影响。
	counters, err := ParseDiskStats([]byte(
		"   8       0 sda 1656037 87504 110560701 2006608 15239206 295263 448060329 42779509 0 3242189 45794919 1421510 0 1014818312 693647 702567 315153\n" +
			" 253       0 zram0 7022 0 58424 189 112434 0 899472 7206 0 6866 7395 0 0 0 0 0 0\n"))
	if err != nil {
		t.Fatalf("ParseDiskStats: %v", err)
	}
	sda := counters["sda"]
	if sda.reads != 1656037 || sda.readSectors != 110560701 || sda.readMs != 2006608 ||
		sda.writes != 15239206 || sda.writeSectors != 448060329 || sda.writeMs != 42779509 ||
		sda.ioMs != 3242189 || sda.weightedMs != 45794919 {
		t.Fatalf("sda = %+v", sda)
	}
	if counters["zram0"].reads != 7022 || counters["zram0"].weightedMs != 7395 {
		t.Fatalf("zram0 = %+v", counters["zram0"])
	}
	for name, input := range map[string]string{
		"short line":   " 8 0 sda 1 0 2 3 4\n",
		"non-numeric":  " 8 0 sda 1 0 2 x 4 0 5 6 0 7 8\n",
		"empty device": " 8 0  1 0 2 3 4 0 5 6 0 7 8\n",
	} {
		if _, err := ParseDiskStats([]byte(input)); err == nil {
			t.Fatalf("%s: parse succeeded on corrupt input", name)
		}
	}
}

func TestParseMountDevices(t *testing.T) {
	mounts := ParseMountDevices([]byte(strings.Join([]string{
		"/dev/sda2 / btrfs rw,relatime,compress=zstd:3 0 0",
		"devtmpfs /dev devtmpfs rw 0 0",
		"tmpfs /dev/shm tmpfs rw 0 0",
		"proc /proc proc rw 0 0",
		"/dev/sdb1 /mnt/data ext4 rw 0 0",
	}, "\n")))
	if len(mounts) != 5 {
		t.Fatalf("mounts = %+v, want all 5 lines kept (root 判定需要非 /dev/ 行)", mounts)
	}
	if mounts[0].device != "/dev/sda2" || mounts[0].mountpoint != "/" {
		t.Fatalf("mounts[0] = %+v", mounts[0])
	}
	if mounts[3].device != "proc" || mounts[3].mountpoint != "/proc" {
		t.Fatalf("mounts[3] = %+v", mounts[3])
	}
}

// TestFindDiskIoDevice:验收腿——映射三策略之前两策略表驱动(精确/
// 前缀·最活跃,含字节↓/操作↓/名字升序平局全序)。
func TestFindDiskIoDevice(t *testing.T) {
	cases := []struct {
		name      string
		requested string
		counters  map[string]diskCounters
		want      string
		wantOK    bool
	}{
		{
			name:      "exact basename match",
			requested: "/dev/sda1",
			counters:  map[string]diskCounters{"sda1": {}, "sdb": {}},
			want:      "sda1", wantOK: true,
		},
		{
			name:      "bare name normalizes too",
			requested: "sda",
			counters:  map[string]diskCounters{"sda": {}},
			want:      "sda", wantOK: true,
		},
		{
			name:      "prefix maps root partition to whole disk",
			requested: "/dev/ada0p2",
			counters:  map[string]diskCounters{"ada0": {readSectors: 100, writes: 1}},
			want:      "ada0", wantOK: true,
		},
		{
			name:      "prefix candidates resolve to most active by bytes",
			requested: "/dev/nvme0n1",
			counters: map[string]diskCounters{
				"nvme0n1p1": {readSectors: 100, reads: 50},
				"nvme0n1p2": {readSectors: 200, reads: 10},
			},
			want: "nvme0n1p2", wantOK: true,
		},
		{
			name:      "byte tie resolves by ops",
			requested: "/dev/nvme0n1",
			counters: map[string]diskCounters{
				"nvme0n1p1": {readSectors: 100, reads: 50},
				"nvme0n1p2": {readSectors: 100, reads: 10},
			},
			want: "nvme0n1p1", wantOK: true,
		},
		{
			name:      "byte and op tie resolves by name ascending",
			requested: "/dev/a",
			counters: map[string]diskCounters{
				"a2": {readSectors: 100, reads: 10},
				"a1": {readSectors: 100, reads: 10},
			},
			want: "a1", wantOK: true,
		},
		{
			name:      "unrelated device does not match",
			requested: "/dev/mapper/luks-2bcb02be",
			counters:  map[string]diskCounters{"sda": {}},
			want:      "", wantOK: false,
		},
		{
			name:      "empty request does not match",
			requested: "",
			counters:  map[string]diskCounters{"sda": {}},
			want:      "", wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := FindDiskIoDevice(tc.requested, tc.counters)
			if got != tc.want || ok != tc.wantOK {
				t.Fatalf("FindDiskIoDevice(%q) = %q/%v, want %q/%v", tc.requested, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

// TestMostActiveDiskIoDevice:第三策略——最活跃兜底(字节↓、操作↓、
// 名字升序);空表返回空串。
func TestMostActiveDiskIoDevice(t *testing.T) {
	counters := map[string]diskCounters{
		"sda": {readSectors: 100, reads: 10},
		"sdb": {readSectors: 200, reads: 10},
	}
	if got := MostActiveDiskIoDevice(counters); got != "sdb" {
		t.Fatalf("most active = %q, want sdb", got)
	}
	tie := map[string]diskCounters{
		"sda": {readSectors: 100, reads: 10},
		"sdb": {readSectors: 100, reads: 10},
	}
	if got := MostActiveDiskIoDevice(tie); got != "sda" {
		t.Fatalf("tie = %q, want sda (name ascending)", got)
	}
	if got := MostActiveDiskIoDevice(map[string]diskCounters{}); got != "" {
		t.Fatalf("empty = %q, want empty", got)
	}
}

// diskTestCollector 构造带 diskstats+mounts 的采集器与时钟推进器。
func diskTestCollector(t *testing.T, files map[string]string) (*Collector, map[string]string, func(time.Duration)) {
	t.Helper()
	files["proc/stat"] = procStatFixture
	files["proc/meminfo"] = memInfoFixture
	c := NewCollector(fixtureSources(files))
	now := time.Date(2026, 10, 13, 14, 0, 0, 0, time.UTC)
	c.Clock = func() time.Time { return now }
	return c, files, func(d time.Duration) { now = now.Add(d) }
}

const diskMountsFixture = "/dev/sda1 / ext4 rw,relatime 0 0\n"

// TestCollectDisksGoldenWrap:beszel disk.go:688-827 黄金数学——差分
// 各轴 60s 窗口钉死,含 32 位毫秒计数回绕(回绕样与非回绕样同值)。
func TestCollectDisksGoldenWrap(t *testing.T) {
	const wrap = uint64(1) << 32
	for _, tc := range []struct {
		name string
		base uint64 // 加到每个毫秒计数基线上的偏移
	}{
		{"no wrap", 0},
		{"32-bit wrap", wrap - 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prev := diskCounters{
				reads: 1000, readSectors: 20000, readMs: tc.base + 900,
				writes: 500, writeSectors: 10000, writeMs: tc.base + 700,
				ioMs: tc.base + 400, weightedMs: tc.base,
			}
			mod := func(v uint64) uint64 { return v % wrap }
			cur := diskCounters{
				reads: 1010, readSectors: 21200, readMs: mod(prev.readMs + 300),
				writes: 520, writeSectors: 10400, writeMs: mod(prev.writeMs + 400),
				ioMs: mod(prev.ioMs + 1200), weightedMs: mod(prev.weightedMs + 3000),
			}
			c, files, step := diskTestCollector(t, map[string]string{
				"proc/diskstats":   diskStatsFile(diskStatsLine(8, 0, "sda", prev)),
				"proc/self/mounts": diskMountsFixture,
			})
			if _, err := c.Collect(context.Background()); err != nil {
				t.Fatalf("Collect #1: %v", err)
			}
			step(60 * time.Second)
			files["proc/diskstats"] = diskStatsFile(diskStatsLine(8, 0, "sda", cur))
			second, err := c.Collect(context.Background())
			if err != nil {
				t.Fatalf("Collect #2: %v", err)
			}
			if len(second.Disks) != 1 || second.Disks[0].Device != "sda" {
				t.Fatalf("disks = %+v, want one sda entry", second.Disks)
			}
			d := second.Disks[0]
			// 60s 窗口:读 +10 ops/1200 扇区,写 +20 ops/400 扇区;
			// 毫秒增量(回绕补偿后)读 300/写 400/io 1200/加权 3000。
			assertFloat(t, "read IOPS", d.ReadIOPS, 10.0/60)
			assertFloat(t, "write IOPS", d.WriteIOPS, 20.0/60)
			if d.ReadBytesPerSec != 1200*512/60 {
				t.Errorf("read B/s = %d, want %d", d.ReadBytesPerSec, 1200*512/60)
			}
			if d.WriteBytesPerSec != 400*512*1000/60000 {
				t.Errorf("write B/s = %d, want %d", d.WriteBytesPerSec, 400*512*1000/60000)
			}
			assertFloatPtr(t, "read await ms", d.ReadAwaitMs, 300.0/10)
			assertFloatPtr(t, "write await ms", d.WriteAwaitMs, 400.0/20)
			assertFloat(t, "util %", d.UtilPercent, 1200.0/60000*100)
			assertFloat(t, "queue depth", d.QueueDepth, 3000.0/60000)
		})
	}
}

// TestCollectDisksBaselineSeeding:验收腿——首样只播种基线(Disks 空+
// 首样 Note);第二样起出速率;卸载弃基线;重挂按新盘重新播种。
func TestCollectDisksBaselineSeeding(t *testing.T) {
	sda := diskCounters{reads: 1000, readSectors: 20000, readMs: 900, writes: 500, writeSectors: 10000, writeMs: 700, ioMs: 400, weightedMs: 0}
	sdb := diskCounters{reads: 100, readSectors: 2000, readMs: 90, writes: 50, writeSectors: 1000, writeMs: 70, ioMs: 40, weightedMs: 0}
	c, files, step := diskTestCollector(t, map[string]string{
		"proc/diskstats": diskStatsFile(
			diskStatsLine(8, 0, "sda", sda), diskStatsLine(8, 16, "sdb", sdb)),
		"proc/self/mounts": "/dev/sda1 / ext4 rw 0 0\n/dev/sdb1 /mnt/data ext4 rw 0 0\n",
	})

	first, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	if len(first.Disks) != 0 || !containsNote(first.Notes, "first sample") {
		t.Fatalf("first sample must only seed baselines: disks=%d notes=%v", len(first.Disks), first.Notes)
	}

	// 第二样(+60s):两盘计数微增,双双出速率。
	step(60 * time.Second)
	files["proc/diskstats"] = diskStatsFile(
		diskStatsLine(8, 0, "sda", bumpDisk(sda, 10, 1200, 300, 20, 400, 1200, 3000)),
		diskStatsLine(8, 16, "sdb", bumpDisk(sdb, 5, 600, 150, 10, 200, 600, 1500)))
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if len(second.Disks) != 2 || second.Disks[0].Device != "sda" || second.Disks[1].Device != "sdb" {
		t.Fatalf("disks = %+v, want sda+sdb", second.Disks)
	}

	// sdb 卸载:退出跟踪集,Disks 只剩 sda(基线弃)。
	step(60 * time.Second)
	files["proc/self/mounts"] = "/dev/sda1 / ext4 rw 0 0\n"
	third, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #3: %v", err)
	}
	if len(third.Disks) != 1 || third.Disks[0].Device != "sda" {
		t.Fatalf("disks after unmount = %+v, want only sda", third.Disks)
	}

	// sdb 重挂(计数同旧值):按新盘播种,本样不出;下一样恢复速率。
	step(60 * time.Second)
	files["proc/self/mounts"] = "/dev/sda1 / ext4 rw 0 0\n/dev/sdb1 /mnt/data ext4 rw 0 0\n"
	fourth, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #4: %v", err)
	}
	if len(fourth.Disks) != 1 || fourth.Disks[0].Device != "sda" {
		t.Fatalf("remounted disk must reseed first: %+v", fourth.Disks)
	}
	step(60 * time.Second)
	fifth, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #5: %v", err)
	}
	if len(fifth.Disks) != 2 {
		t.Fatalf("reseeded disk must resume: %+v", fifth.Disks)
	}
}

// bumpDisk 给基线计数加增量,组装第二样计数。
func bumpDisk(base diskCounters, reads, readSectors, readMs, writes, writeSectors, writeMs, weightedMs uint64) diskCounters {
	return diskCounters{
		reads: base.reads + reads, readSectors: base.readSectors + readSectors, readMs: base.readMs + readMs,
		writes: base.writes + writes, writeSectors: base.writeSectors + writeSectors, writeMs: base.writeMs + writeMs,
		ioMs: base.ioMs + 600, weightedMs: base.weightedMs + weightedMs,
	}
}

// TestCollectDisksPseudoResetThreshold:验收腿——吞吐超 50_000 MiB/s
// 阈值 = 计数跳变不是物理速率:该盘本样缺席(不落 0)、重播种,下
// 一样恢复正常差分。
func TestCollectDisksPseudoResetThreshold(t *testing.T) {
	base := diskCounters{reads: 1000, readSectors: 1000, writes: 500, writeSectors: 500}
	c, files, step := diskTestCollector(t, map[string]string{
		"proc/diskstats":   diskStatsFile(diskStatsLine(8, 0, "sda", base)),
		"proc/self/mounts": diskMountsFixture,
	})
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	// +1s 读 200_000_000 扇区 = 102.4 GB/s > 52.4 GB/s(50_000 MiB/s)。
	step(1 * time.Second)
	files["proc/diskstats"] = diskStatsFile(diskStatsLine(8, 0, "sda",
		diskCounters{reads: 1001, readSectors: 201_000_000, writes: 500, writeSectors: 500}))
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if len(second.Disks) != 0 {
		t.Fatalf("implausible rate must be absent, got %+v", second.Disks)
	}
	if !containsNote(second.Notes, "plausibility threshold") {
		t.Fatalf("pseudo-reset note missing: %v", second.Notes)
	}
	// 重播种后恢复:+60s 正常增量重新出速率。
	step(60 * time.Second)
	files["proc/diskstats"] = diskStatsFile(diskStatsLine(8, 0, "sda",
		diskCounters{reads: 1011, readSectors: 201_001_200, writes: 520, writeSectors: 900}))
	third, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #3: %v", err)
	}
	if len(third.Disks) != 1 || third.Disks[0].ReadBytesPerSec != 1200*512*1000/60000 {
		t.Fatalf("disks after reseed = %+v, want sda at 10240 B/s", third.Disks)
	}
}

// TestCollectDisksCounterRegressionReseeds:64 位计数倒退 = 设备计数
// 重置(不是回绕——回绕只发生在毫秒字段):重播种、本样缺席。
func TestCollectDisksCounterRegressionReseeds(t *testing.T) {
	base := diskCounters{reads: 1000, readSectors: 20000, writes: 500, writeSectors: 10000}
	c, files, step := diskTestCollector(t, map[string]string{
		"proc/diskstats":   diskStatsFile(diskStatsLine(8, 0, "sda", base)),
		"proc/self/mounts": diskMountsFixture,
	})
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	step(60 * time.Second)
	files["proc/diskstats"] = diskStatsFile(diskStatsLine(8, 0, "sda",
		diskCounters{reads: 900, readSectors: 100, writes: 500, writeSectors: 10000}))
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if len(second.Disks) != 0 || !containsNote(second.Notes, "counters regressed") {
		t.Fatalf("regression must reseed: disks=%d notes=%v", len(second.Disks), second.Notes)
	}
}

// TestCollectDisksAwaitAbsentWithoutOps:窗口内某方向零操作 = 该方向
// await 无事实(nil),不是 0;另一方向正常出值。
func TestCollectDisksAwaitAbsentWithoutOps(t *testing.T) {
	base := diskCounters{reads: 1000, readSectors: 20000, readMs: 900, writes: 500, writeSectors: 10000, writeMs: 700}
	c, files, step := diskTestCollector(t, map[string]string{
		"proc/diskstats":   diskStatsFile(diskStatsLine(8, 0, "sda", base)),
		"proc/self/mounts": diskMountsFixture,
	})
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	// +60s:零读操作,写 +20 ops/400ms。
	step(60 * time.Second)
	files["proc/diskstats"] = diskStatsFile(diskStatsLine(8, 0, "sda",
		diskCounters{reads: 1000, readSectors: 20000, readMs: 900, writes: 520, writeSectors: 10400, writeMs: 1100, ioMs: 400, weightedMs: 500}))
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if len(second.Disks) != 1 {
		t.Fatalf("disks = %+v", second.Disks)
	}
	d := second.Disks[0]
	if d.ReadAwaitMs != nil {
		t.Fatalf("read await = %v, want nil (no read ops in window — absence, not 0)", *d.ReadAwaitMs)
	}
	if d.WriteAwaitMs == nil || *d.WriteAwaitMs != 20 {
		t.Fatalf("write await = %v, want 20 (400ms/20ops)", d.WriteAwaitMs)
	}
	if d.ReadIOPS != 0 {
		t.Fatalf("read IOPS = %v, want 0 (a legal zero rate)", d.ReadIOPS)
	}
}

// TestCollectDisksRootFallbackMostActive:ZFS 形态——根挂载设备是数据
// 集名(非 /dev/),映射不到 → 最活跃设备兜底记 Note(beszel
// addLastResortRootFs 同款),数据盘照常精确映射。
func TestCollectDisksRootFallbackMostActive(t *testing.T) {
	sda := diskCounters{readSectors: 100_000, reads: 100} // 最活跃
	sdb1 := diskCounters{readSectors: 1_000, reads: 10}
	c, files, step := diskTestCollector(t, map[string]string{
		"proc/diskstats": diskStatsFile(
			diskStatsLine(8, 0, "sda", sda), diskStatsLine(8, 17, "sdb1", sdb1)),
		"proc/self/mounts": "zroot/ROOT/default / zfs rw 0 0\n/dev/sdb1 /mnt/data ext4 rw 0 0\n",
	})
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	step(60 * time.Second)
	files["proc/diskstats"] = diskStatsFile(
		diskStatsLine(8, 0, "sda", bumpDisk(sda, 1, 100, 10, 1, 100, 10, 100)),
		diskStatsLine(8, 17, "sdb1", bumpDisk(sdb1, 1, 100, 10, 1, 100, 10, 100)))
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if !containsNote(second.Notes, "most active device sda as fallback") {
		t.Fatalf("root fallback note missing: %v", second.Notes)
	}
	devs := map[string]bool{}
	for _, d := range second.Disks {
		devs[d.Device] = true
	}
	if !devs["sda"] || !devs["sdb1"] {
		t.Fatalf("tracked devices = %v, want fallback sda + exact sdb1", devs)
	}
}

// TestCollectDisksUnreadableRoundKeepsBaselines:diskstats 一拍读不出:
// 轴缺席记 Note,基线保留,恢复后差分跨故障接续。
func TestCollectDisksUnreadableRoundKeepsBaselines(t *testing.T) {
	base := diskCounters{reads: 1000, readSectors: 20000, writes: 500, writeSectors: 10000}
	c, files, step := diskTestCollector(t, map[string]string{
		"proc/diskstats":   diskStatsFile(diskStatsLine(8, 0, "sda", base)),
		"proc/self/mounts": diskMountsFixture,
	})
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	step(30 * time.Second)
	delete(files, "proc/diskstats")
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if len(second.Disks) != 0 || !containsNote(second.Notes, "disk:") {
		t.Fatalf("unreadable round: disks=%d notes=%v", len(second.Disks), second.Notes)
	}
	// 恢复:再 +30s 计 1200 扇区 → 512 B/s(基线仍是首样,差分跨
	// 故障接续:1200×512/60)。
	step(30 * time.Second)
	files["proc/diskstats"] = diskStatsFile(diskStatsLine(8, 0, "sda",
		diskCounters{reads: 1010, readSectors: 21200, readMs: 1200, writes: 520, writeSectors: 10400, writeMs: 1100, ioMs: 1600, weightedMs: 3000}))
	third, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #3: %v", err)
	}
	if len(third.Disks) != 1 || third.Disks[0].ReadBytesPerSec != 1200*512/60 {
		t.Fatalf("disks = %+v, want sda resuming across the failed round", third.Disks)
	}
}

func assertFloat(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func assertFloatPtr(t *testing.T, what string, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s = nil, want %v", what, want)
		return
	}
	if math.Abs(*got-want) > 1e-9 {
		t.Errorf("%s = %v, want %v", what, *got, want)
	}
}
