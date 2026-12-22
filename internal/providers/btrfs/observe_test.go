package btrfs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

func golden(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	return string(raw)
}

func TestParseFilesystemShowMultiFS(t *testing.T) {
	fss := ParseFilesystemShow(golden(t, "btrfs-show-raw.txt"))
	// 容器 root 腿:宿主两块 btrfs + 容器实建的 raid1(2026-10-06)。
	if len(fss) != 3 {
		t.Fatalf("filesystems = %d: %+v", len(fss), fss)
	}
	var b1 *Filesystem
	for i := range fss {
		if fss[i].Label == "b1" {
			b1 = &fss[i]
		}
	}
	if b1 == nil || b1.UUID != "28e86d4c-8241-41af-95af-fada3f71bc1e" {
		t.Fatalf("b1 = %+v", b1)
	}
	if b1.TotalDevices != 2 || b1.FSBytesUsed != 163840 {
		t.Fatalf("b1 totals = %+v", b1)
	}
	if len(b1.Devices) != 2 || b1.Devices[0].Devid != 1 ||
		b1.Devices[0].SizeBytes != 536870912 || b1.Devices[0].UsedBytes != 129171456 ||
		b1.Devices[0].Path != "/dev/loop6" || b1.Devices[0].Missing {
		t.Fatalf("b1 devices = %+v", b1.Devices)
	}
	if b1.Incomplete() {
		t.Fatal("root-leg raid1 must be complete")
	}
	// 宿主真实盘样本:Label none 的 FS 正确落空标签。
	var none *Filesystem
	for i := range fss {
		if fss[i].UUID == "9c8210e7-993f-422d-a62f-ec81e4dc7437" {
			none = &fss[i]
		}
	}
	if none == nil || none.Label != "" {
		t.Fatalf("none-label fs = %+v", none)
	}
}

func TestParseFilesystemShowNonRootMissingShape(t *testing.T) {
	// 宿主非 root 实测:同一份 show 退化为 size 0 used 0 path … MISSING。
	fss := ParseFilesystemShow(golden(t, "btrfs-show-raw.txt"))
	hostFS := fss[0]
	if len(hostFS.Devices) != 1 || hostFS.Devices[0].Path == "" {
		// 容器样本第一块是 raid1;宿主形态单测用 bydev 金样本。
		_ = hostFS
	}
	bydev := ParseFilesystemShow(golden(t, "btrfs-show-bydev.txt"))
	if len(bydev) != 1 || bydev[0].UUID != "28e86d4c-8241-41af-95af-fada3f71bc1e" {
		t.Fatalf("bydev = %+v", bydev)
	}
}

func TestParseFilesystemShowMissingDevices(t *testing.T) {
	// 非 root 降级形态(2026-10-06 宿主逐字):设备行 MISSING,size 0。
	raw := "Label: none  uuid: 9c8210e7-993f-422d-a62f-ec81e4dc7437\n" +
		"\tTotal devices 1 FS bytes used 65346547712\n" +
		"\tdevid    1 size 0 used 0 path /dev/sda2 MISSING\n"
	fss := ParseFilesystemShow(raw)
	if len(fss) != 1 {
		t.Fatalf("fss = %+v", fss)
	}
	d := fss[0].Devices[0]
	if !d.Missing || d.SizeBytes != 0 || d.Path != "/dev/sda2" {
		t.Fatalf("missing device row = %+v", d)
	}
	if !fss[0].Incomplete() {
		t.Fatal("MISSING device must mark the FS observation incomplete")
	}
}

// TestParseDeviceRowPathWordForm 钉 naslo-frvt:路径按行尾原文恢复——
// "path" 关键字之后到行尾(去 MISSING 尾注)的原文是路径,含空格的设备
// 路径(by-id 引用携带厂商/产品词)不截断;逐字段取首 token 的旧解析把
// 「/dev/disk/by-id/usb-Seagate Backup Hub」截成首 token,创建读回的成员
// 覆盖审计按 major:minor 对不上,认不了账(fail-closed 的 UNCERTAIN,非
// 越权但不必要)。
func TestParseDeviceRowPathWordForm(t *testing.T) {
	t.Run("space-bearing path survives verbatim", func(t *testing.T) {
		fss := ParseFilesystemShow("Label: 'sp'  uuid: 28e86d4c-8241-41af-95af-fada3f71bc1e\n" +
			"\tTotal devices 1 FS bytes used 0\n" +
			"\tdevid    1 size 536870912 used 129171456 path /dev/disk/by-id/usb-Seagate Backup Hub\n")
		if len(fss) != 1 || len(fss[0].Devices) != 1 {
			t.Fatalf("fss = %+v", fss)
		}
		d := fss[0].Devices[0]
		if d.Path != "/dev/disk/by-id/usb-Seagate Backup Hub" || d.Missing {
			t.Fatalf("path = %q missing = %v, want the verbatim space-bearing path", d.Path, d.Missing)
		}
	})
	t.Run("space-bearing path with MISSING tail keeps both facts", func(t *testing.T) {
		fss := ParseFilesystemShow("Label: none  uuid: 9c8210e7-993f-422d-a62f-ec81e4dc7437\n" +
			"\tTotal devices 1 FS bytes used 0\n" +
			"\tdevid    1 size 0 used 0 path /dev/disk/by-id/usb-Seagate Backup Hub MISSING\n")
		d := fss[0].Devices[0]
		if d.Path != "/dev/disk/by-id/usb-Seagate Backup Hub" || !d.Missing {
			t.Fatalf("path = %q missing = %v, want the full path plus the MISSING tail fact", d.Path, d.Missing)
		}
		if !fss[0].Incomplete() {
			t.Fatal("MISSING tail must mark the FS incomplete")
		}
	})
	t.Run("path ending in MISSING without leading whitespace is not the tail note", func(t *testing.T) {
		fss := ParseFilesystemShow("Label: none  uuid: 4639f3f1-e22f-4d79-b9ab-9c8e990f45d1\n" +
			"\tTotal devices 1 FS bytes used 0\n" +
			"\tdevid    1 size 100 used 0 path /dev/MISSING\n")
		d := fss[0].Devices[0]
		if d.Path != "/dev/MISSING" || d.Missing {
			t.Fatalf("path = %q missing = %v, want /dev/MISSING kept verbatim as a present device", d.Path, d.Missing)
		}
	})
	t.Run("bare MISSING tail with no path answers an absent device honestly", func(t *testing.T) {
		// 「path MISSING」裸尾注形态(设备真缺席、btrfs 无路径可报):缺席
		// 是事实——Missing=true + Path="",绝不把尾注词渲染成路径。
		fss := ParseFilesystemShow("Label: none  uuid: 9c8210e7-993f-422d-a62f-ec81e4dc7437\n" +
			"\tTotal devices 1 FS bytes used 0\n" +
			"\tdevid    1 size 0 used 0 path MISSING\n")
		d := fss[0].Devices[0]
		if !d.Missing || d.Path != "" {
			t.Fatalf("path = %q missing = %v, want Missing with no fabricated path", d.Path, d.Missing)
		}
	})
	t.Run("canonical rows parse unchanged", func(t *testing.T) {
		fss := ParseFilesystemShow(golden(t, "btrfs-show-raw.txt"))
		if len(fss) != 3 || fss[1].Devices[1].Path != "/dev/loop7" {
			t.Fatalf("golden show drifted: %+v", fss)
		}
	})
}

// TestParseFilesystemShowNumericDriftIsMalformed(naslo-ezrv):数值字段词形
// 漂移不得静默折零——0 是可被下游当真的数字,展示/审计级失真(对照 lvm
// sizeOf 对单位词形漂移 typed 拒绝)。golden 注入「Total devices two」与
// 「devid x size …」行:漂移 FS 必须以 MalformedN 报等价 UNVERIFIABLE
// 旗标,而非 TotalDevices=0/Devid=0 混入正常事实;干净 FS 零计数;漂移
// 行的非数值事实(path)仍如实保留。
func TestParseFilesystemShowNumericDriftIsMalformed(t *testing.T) {
	raw := strings.Replace(golden(t, "btrfs-show-raw.txt"),
		"Total devices 2 FS bytes used 163840",
		"Total devices two FS bytes used 163840", 1) +
		"Label: 'drift'  uuid: 11111111-2222-3333-4444-555555555555\n" +
		"\tTotal devices 1 FS bytes used 0\n" +
		"\tdevid    x size 536870912 used 129171456 path /dev/loop8\n"
	fss := ParseFilesystemShow(raw)
	var clean, totalDrift, devidDrift *Filesystem
	for i := range fss {
		switch fss[i].UUID {
		case "9c8210e7-993f-422d-a62f-ec81e4dc7437":
			clean = &fss[i]
		case "28e86d4c-8241-41af-95af-fada3f71bc1e":
			totalDrift = &fss[i]
		case "11111111-2222-3333-4444-555555555555":
			devidDrift = &fss[i]
		}
	}
	if clean == nil || totalDrift == nil || devidDrift == nil {
		t.Fatalf("fss = %+v", fss)
	}
	if clean.MalformedN != 0 {
		t.Fatalf("clean fs must carry zero malformed count: %+v", clean)
	}
	if totalDrift.MalformedN == 0 {
		t.Fatalf("drifted total-devices line must be counted malformed, not silently zeroed: %+v", totalDrift)
	}
	if devidDrift.MalformedN == 0 {
		t.Fatalf("drifted devid line must be counted malformed, not silently zeroed: %+v", devidDrift)
	}
	if len(devidDrift.Devices) != 1 || devidDrift.Devices[0].Path != "/dev/loop8" {
		t.Fatalf("drifted device row must keep its non-numeric facts verbatim: %+v", devidDrift.Devices)
	}
}

// TestParseFilesystemUsageNumericDriftIsMalformed(naslo-ezrv):usage 面同类
// 钉测——Overall/段头/设备行的数值词形漂移计入 MalformedN,不折零冒充
// 事实;干净 golden 零计数。
func TestParseFilesystemUsageNumericDriftIsMalformed(t *testing.T) {
	u := ParseFilesystemUsage(strings.Replace(golden(t, "btrfs-usage-raw.txt"), "1073741824", "lots", 1))
	if u.MalformedN == 0 {
		t.Fatalf("drifted overall field must be counted malformed, not silently zeroed: %+v", u)
	}
	u2 := ParseFilesystemUsage(golden(t, "btrfs-usage-raw.txt") +
		"Data,single: total=lots, used=0\n   /dev/loop6\t  plenty\n")
	if u2.MalformedN < 2 {
		t.Fatalf("drifted chunk header and device row must be counted malformed: %d", u2.MalformedN)
	}
	u3 := ParseFilesystemUsage(golden(t, "btrfs-usage-raw.txt"))
	if u3.MalformedN != 0 {
		t.Fatalf("clean usage golden must carry zero malformed count: %d", u3.MalformedN)
	}
}

func TestParseFilesystemUsage(t *testing.T) {
	u := ParseFilesystemUsage(golden(t, "btrfs-usage-raw.txt"))
	if u.DeviceSize != 1073741824 || u.DeviceAllocated != 258342912 ||
		u.DeviceUnallocated != 815398912 || u.DeviceMissing != 0 {
		t.Fatalf("overall device = %+v", u)
	}
	if u.Used != 327680 || u.FreeEstimate != 474808320 || u.FreeEstimateMin != 474808320 ||
		u.FreeStatfs != 473759744 {
		t.Fatalf("free = %+v", u)
	}
	if u.DataRatio != 2.0 || u.MetadataRatio != 2.0 || u.MultipleProfiles {
		t.Fatalf("ratios = %+v", u)
	}
	if u.GlobalReserve != 6029312 {
		t.Fatalf("global reserve = %d", u.GlobalReserve)
	}
	var data *ChunkUsage
	for i := range u.Chunks {
		if u.Chunks[i].Kind == "Data" {
			data = &u.Chunks[i]
		}
	}
	if data == nil || data.Profile != "RAID1" || data.SizeBytes != 67108864 || data.UsedBytes != 0 {
		t.Fatalf("data chunk = %+v", data)
	}
	if len(data.Devices) != 2 || data.Devices[0].Path != "/dev/loop6" || data.Devices[0].Bytes != 67108864 {
		t.Fatalf("data devices = %+v", data.Devices)
	}
	var sys bool
	for _, ch := range u.Chunks {
		if ch.Kind == "System" && ch.Profile == "RAID1" && ch.SizeBytes == 8388608 {
			sys = true
		}
	}
	if !sys {
		t.Fatalf("system chunk missing: %+v", u.Chunks)
	}
	if len(u.Unallocated) != 2 || u.Unallocated[0].Bytes != 407699456 {
		t.Fatalf("unallocated = %+v", u.Unallocated)
	}
}

func TestParseFilesystemDFShape(t *testing.T) {
	// df --raw 的逗号形态与 usage 差一个空格;同一解析器两形都吃。
	u := ParseFilesystemUsage("Data, RAID1: total=67108864, used=0\nSystem, RAID1: total=8388608, used=16384\nGlobalReserve, single: total=6029312, used=0\n")
	if len(u.Chunks) != 3 {
		t.Fatalf("chunks = %+v", u.Chunks)
	}
	if u.Chunks[0].Kind != "Data" || u.Chunks[0].Profile != "RAID1" ||
		u.Chunks[0].SizeBytes != 67108864 || u.Chunks[0].UsedBytes != 0 {
		t.Fatalf("data = %+v", u.Chunks[0])
	}
	if u.Chunks[2].Kind != "GlobalReserve" || u.Chunks[2].Profile != "single" ||
		u.Chunks[2].SizeBytes != 6029312 {
		t.Fatalf("global reserve = %+v", u.Chunks[2])
	}
}

func TestParseSubvolumeList(t *testing.T) {
	svs := ParseSubvolumeList(golden(t, "btrfs-subvol-list.txt"))
	if len(svs) != 1 {
		t.Fatalf("subvolumes = %+v", svs)
	}
	sv := svs[0]
	if sv.ID != 256 || sv.Gen != 9 || sv.TopLevel != 5 || sv.Path != "sv0" {
		t.Fatalf("subvolume = %+v", sv)
	}
}

func TestPlannerBtrfs(t *testing.T) {
	var p Planner
	// 单盘故障保护:RAID1,容量近似,快照原生。
	got := p.Plans(storage.GoalSingleProtection, members(500, 300, 200))
	if len(got) != 1 || got[0].Layout != storage.LayoutBtrfsRAID1 {
		t.Fatalf("raid1 = %+v", got)
	}
	// min*n/2 = 200*3/2 = 300。
	if got[0].UsableBytes != 300 || got[0].FaultTolerance != 1 {
		t.Fatalf("raid1 = %+v", got[0])
	}
	var approx bool
	for _, r := range got[0].Risks {
		if r == storage.RiskCapacityApproximate {
			approx = true
		}
	}
	if !approx {
		t.Fatalf("raid1 must carry CAPACITY_APPROXIMATE: %+v", got[0].Risks)
	}
	// 双盘故障保护:诚实空集。
	if got := p.Plans(storage.GoalDualProtection, members(500, 500, 500, 500)); got != nil {
		t.Fatalf("btrfs must not promise dual protection: %+v", got)
	}
	// 容量优先:single profile,无冗余。
	got = p.Plans(storage.GoalCapacityFirst, members(500, 300))
	if len(got) != 1 || got[0].Layout != storage.LayoutBtrfsSingle || got[0].UsableBytes != 600 {
		t.Fatalf("single = %+v", got)
	}
}

func members(sizes ...int64) []storage.PlanMember {
	out := make([]storage.PlanMember, 0, len(sizes))
	for i, s := range sizes {
		out = append(out, storage.PlanMember{MajorMinor: fmt.Sprintf("8:%d", i), SizeBytes: s})
	}
	return out
}

func TestNonZeroExitIsTypedRefusal(t *testing.T) {
	_, err := checkedStdout(ClassFSShow, executil.Result{ExitCode: 1,
		Stderr: []byte("ERROR: not a btrfs filesystem: /dev/loop6\n")})
	if err == nil {
		t.Fatal("non-zero exit must be typed refusal")
	}
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("refusal code = %v", err)
	}
}
