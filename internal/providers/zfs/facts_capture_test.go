package zfs

// 实机逐字回填的解析钉测(naslo-0t4.3 VM 轮,2026-10-07 nas-b golden
// nas-zfs,OpenZFS 2.3.9):testdata/ 内文件是验收轮逐字捕获,本文件把
// 解析器钉在真实信封与真实词面上。与本包其余解析钉测的分工:那些钉
// fail-closed 纪律(可读性优先、形态可自由合成),这里钉「实机长这样、
// 解析器必须读得出」——漂移以捕获为准红测先行(纪律 9)。

import (
	"os"
	"strings"
	"testing"
	"time"
)

func mustCapture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("testdata/%s: %v", name, err)
	}
	return strings.TrimSpace(string(b))
}

// TestParsePoolStatusRealMachineEnvelope:leg2 建池后的 zpool status -j
// --json-int 逐字全文(建池即刻,scan_stats 键缺席)。实机信封是顶层
// "pools" 对象按池名索引(不是旧台账臆造的 "pool" 单对象);解析器必须
// 从真实信封读出 state=ONLINE,且 scan_stats 缺席只 unknown scan 轴。
func TestParsePoolStatusRealMachineEnvelope(t *testing.T) {
	raw := mustCapture(t, "zpool-status-j-create-time.txt")
	f := ParsePoolStatus("tank", raw, time.Unix(1000, 0))
	if f.Health != HealthOnline {
		t.Fatalf("real-envelope health = %q; want ONLINE (the machine renders pools.<name>.state)", f.Health)
	}
	if f.Scan.Confirmed {
		t.Fatalf("scan_stats absent in the capture must not confirm the scan axis: %+v", f.Scan)
	}
	if f.Trim.Confirmed {
		t.Fatalf("trim_stats absent in the capture must not confirm the trim axis: %+v", f.Trim)
	}
	if f.Live() {
		t.Fatal("an unconfirmed axis never reads as live")
	}
	// 报告里不存在的池名:证明不了任何轴(fail-closed,不冒充空值)。
	fx := ParsePoolStatus("no-such-pool", raw, time.Unix(1000, 0))
	if fx.Health != HealthUnknown || fx.Scan.Confirmed || fx.Trim.Confirmed {
		t.Fatalf("a name absent from the pools map must unknown every axis, got %+v", fx)
	}
}

// TestParsePoolStatusRealMachineScanStats:leg6 的 scan_stats 逐字片段
// (SCANNING/FINISHED 两形态)嵌入逐字信封后的解析。除声明的消费子集外,
// 实机还携带 start_time/end_time/skipped/bytes_per_scan/pass_start/
// scrub_pause/scrub_spent_paused/issued_bytes_per_scan/issued——解析器
// 消费声明子集,未声明键的存在不得破坏解析。
func TestParsePoolStatusRealMachineScanStats(t *testing.T) {
	envelope := func(scanStats string) string {
		return `{"pools":{"tank":{"name":"tank","state":"ONLINE",` + scanStats + `}}}`
	}
	scanning := ParsePoolStatus("tank", envelope(mustCapture(t, "zpool-scan-stats-scanning.json")), time.Unix(1000, 0))
	if !scanning.Scan.Confirmed || scanning.Scan.Kind != ScanScrub || scanning.Scan.Phase != ScanActive {
		t.Fatalf("real SCANNING capture parsed as %+v", scanning.Scan)
	}
	if scanning.Scan.TotalBytes == nil || *scanning.Scan.TotalBytes != 315159552 {
		t.Fatalf("to_examine = %+v; want the captured 315159552", scanning.Scan.TotalBytes)
	}
	if scanning.Scan.ExaminedBytes == nil || *scanning.Scan.ExaminedBytes != 314965504 {
		t.Fatalf("examined = %+v; want the captured 314965504", scanning.Scan.ExaminedBytes)
	}
	if scanning.Scan.Errors == nil || *scanning.Scan.Errors != 0 {
		t.Fatalf("errors = %+v; want the captured 0", scanning.Scan.Errors)
	}
	if !scanning.Live() {
		t.Fatal("a captured SCANNING scrub must read as live")
	}

	finished := ParsePoolStatus("tank", envelope(mustCapture(t, "zpool-scan-stats-finished.json")), time.Unix(1000, 0))
	if !ScrubDoneToCompletion(finished.Scan) {
		t.Fatalf("real FINISHED capture must complete: %+v", finished.Scan)
	}
	if finished.Live() {
		t.Fatal("a captured FINISHED scrub must not read as live")
	}
}

// TestParsePoolMemberPathsRealMachineEnvelope:同一份 leg2 建池逐字捕获
// 的成员表(naslo-yoj9 销毁链的作用域证据)。mirror 形态下 vdevs 树是
// root → mirror-0 → 两枚 disk 叶子,path 是稳定 by-id 分区引用
// (…-part1);解析必须从真实树读出两成员,序确定(字典序)。
func TestParsePoolMemberPathsRealMachineEnvelope(t *testing.T) {
	raw := mustCapture(t, "zpool-status-j-create-time.txt")
	paths := ParsePoolMemberPaths("tank", raw)
	want := []string{
		"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1-part1",
		"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK2-part1",
	}
	if len(paths) != 2 {
		t.Fatalf("member paths = %v; want the two mirror disk leaves %v", paths, want)
	}
	for i, path := range want {
		if paths[i] != path {
			t.Fatalf("member path[%d] = %q; want %q (sorted, verbatim from the capture)", i, paths[i], path)
		}
	}
	// 报告里不存在的池名 = 空集(fail-closed:成员证据不完整由消费方
	// typed 拒绝,解析面不猜)。
	if got := ParsePoolMemberPaths("no-such-pool", raw); got != nil {
		t.Fatalf("a name absent from the pools map must resolve no members, got %v", got)
	}
	// 坏 JSON/非 JSON 词面 = 空集,同上不猜。
	if got := ParsePoolMemberPaths("tank", "not-json"); got != nil {
		t.Fatalf("unparseable status must resolve no members, got %v", got)
	}
}

// TestParsePoolMemberPathsTreeShapes:树遍历纪律——不假设嵌套层数。
// 单盘形态(root vdevs 直挂 disk,无组层)与更深的组嵌套同树递归读出;
// 缺 path 的 disk 叶子与 pathless 组节点不进成员表;重复 path 去重。
// 词形是合成的(形状纪律,非实机逐字):实机逐字形状由上面的捕获钉
// 测试承担,本测试只钉遍历语义。
func TestParsePoolMemberPathsTreeShapes(t *testing.T) {
	single := `{"pools":{"p":{"vdevs":{"p":{"name":"p","vdev_type":"root","vdevs":` +
		`{"d1":{"name":"d1","vdev_type":"disk","path":"/dev/disk/by-id/d1-part1"}}}}}}}`
	if got := ParsePoolMemberPaths("p", single); len(got) != 1 || got[0] != "/dev/disk/by-id/d1-part1" {
		t.Fatalf("single-disk tree must resolve its one disk leaf, got %v", got)
	}
	deep := `{"pools":{"p":{"vdevs":{"p":{"vdev_type":"root","vdevs":` +
		`{"g":{"vdev_type":"mirror","vdevs":{"h":{"vdev_type":"raidz","vdevs":` +
		`{"a":{"vdev_type":"disk","path":"/dev/disk/by-id/a-part1"},` +
		`"b":{"vdev_type":"disk","path":"/dev/disk/by-id/b-part1"},` +
		`"a-dup":{"vdev_type":"disk","path":"/dev/disk/by-id/a-part1"},` +
		`"nopath":{"vdev_type":"disk"}}}}}}}}}}}`
	got := ParsePoolMemberPaths("p", deep)
	if len(got) != 2 || got[0] != "/dev/disk/by-id/a-part1" || got[1] != "/dev/disk/by-id/b-part1" {
		t.Fatalf("deep tree must resolve both disk leaves deduped and sorted, got %v", got)
	}
	// 无 disk 叶子的树(空/只有组节点)= 空集。
	empty := `{"pools":{"p":{"vdevs":{"p":{"vdev_type":"root","vdevs":{}}}}}}`
	if got := ParsePoolMemberPaths("p", empty); got != nil {
		t.Fatalf("a tree with no disk leaf must resolve no members, got %v", got)
	}
}
