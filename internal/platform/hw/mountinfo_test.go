package hw

// mountinfo 观察与匿名挂载行成员归属的测试(naslo-2bot):多设备文件系统
// (btrfs)的挂载行设备号字段是匿名 0:x,成员盘只出现在超块段源路径上——
// VM 红轮逐字行形(tests/vm/build/destroy-redundant-vertical-*.log):
//
//	106 29 0:59 / /mnt/naslo-2bot rw,relatime shared:237 - btrfs \
//	  /dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1 rw,discard=async,...
//
// 设备号字段原样投影时该挂载不归属任何真实设备(身份判定的位置锚、候选
// 判定的占用证据、向导 Mounted 全部读成「没挂」)。归属趟把匿名行按源
// 路径 st_rdev 解析到真实设备;源设备是多设备文件系统成员(fstype+uuid
// 共载)时按成员集展开。全部 IO 走注入 seam——测试不触碰真实设备。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"syscall"
	"testing"
	"time"
)

// TestParseMountinfoCarriesSuperblockSource 钉死超块段源路径的解析:VM 红轮
// 的真实行形逐字进 fixture,Source 字段必须承载 "-" 段的 source 原文。
func TestParseMountinfoCarriesSuperblockSource(t *testing.T) {
	line := "106 29 0:59 / /mnt/naslo-2bot rw,relatime shared:237 - btrfs " +
		"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1 rw,discard=async,space_cache=v2,subvolid=5,subvol=/"
	mounts, err := parseMountinfo(line)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(mounts) != 1 {
		t.Fatalf("mounts = %d, want 1", len(mounts))
	}
	m := mounts[0]
	if m.Device != "0:59" || m.MountPoint != "/mnt/naslo-2bot" || m.Fstype != "btrfs" {
		t.Fatalf("head fields = %+v, want 0:59 /mnt/naslo-2bot btrfs", m)
	}
	if m.Source != "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1" {
		t.Fatalf("source = %q, want the superblock source member path", m.Source)
	}
}

// fakeSourceInfo 是 statSourceFn 的最小 FileInfo 替身:只携带 Mode 与
// st_rdev(归属解码的唯一消费事实)。
type fakeSourceInfo struct {
	mode os.FileMode
	dev  uint64
}

func (f *fakeSourceInfo) Name() string       { return "node" }
func (f *fakeSourceInfo) Size() int64        { return 0 }
func (f *fakeSourceInfo) Mode() os.FileMode  { return f.mode }
func (f *fakeSourceInfo) ModTime() time.Time { return time.Time{} }
func (f *fakeSourceInfo) IsDir() bool        { return f.mode.IsDir() }
func (f *fakeSourceInfo) Sys() any           { return &syscall.Stat_t{Rdev: f.dev} }

// statSwap 安装罐头源路径 stat 缝并在 cleanup 时恢复。
func statSwap(t *testing.T, stat func(string) (os.FileInfo, error)) {
	t.Helper()
	old := statSourceFn
	statSourceFn = stat
	t.Cleanup(func() { statSourceFn = old })
}

func statByPath(paths map[string]uint64) func(string) (os.FileInfo, error) {
	return func(p string) (os.FileInfo, error) {
		dev, ok := paths[p]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return &fakeSourceInfo{mode: 0o660 | os.ModeDevice, dev: dev}, nil
	}
}

// btrfsPairFixture 是双成员 btrfs 的拓扑(同 uuid 共载,与 VM 红轮同形)。
const btrfsPairFixture = `{"blockdevices":[
	{"name":"sda","maj:min":"8:0","type":"disk","size":8589934592,"ro":false,
	 "children":[{"name":"sda1","maj:min":"8:1","type":"part","size":8388608000,"fstype":"ext4","uuid":"uuid-root"}]},
	{"name":"sdb","maj:min":"8:16","type":"disk","size":8589934592,"ro":false,"fstype":"btrfs","uuid":"uuid-btrfs"},
	{"name":"sdc","maj:min":"8:32","type":"disk","size":8589934592,"ro":false,"fstype":"btrfs","uuid":"uuid-btrfs"}
]}`

func anonBtrfsMounts() ([]Mount, error) {
	return []Mount{
		{Device: "0:59", MountPoint: "/mnt/naslo-2bot", Fstype: "btrfs",
			Source: "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1"},
		{Device: "8:1", MountPoint: "/", Fstype: "ext4", Source: "/dev/sda1"},
		{Device: "0:60", MountPoint: "/tmp/scratch", Fstype: "tmpfs", Source: "tmpfs"},
	}, nil
}

func mountsOfDevice(obs *Observation, dev string) []Mount {
	var out []Mount
	for _, m := range obs.Mounts {
		if m.Device == dev {
			out = append(out, m)
		}
	}
	return out
}

func TestObserveAttributesAnonMountsToTheMemberSet(t *testing.T) {
	statSwap(t, statByPath(map[string]uint64{
		"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1": 0x810, // 8:16(huge dev_t:major 8<<8 | minor 16)
	}))
	seamSwap(t, anonBtrfsMounts, absentSysfs, absentReadLink)
	r := &Real{Runner: &recordingRunner{stdout: []byte(btrfsPairFixture)}}
	obs, err := r.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	// 成员集展开:双成员各得一行(拓扑序),挂载点/fstype 逐字保留。
	for _, member := range []string{"8:16", "8:32"} {
		rows := mountsOfDevice(obs, member)
		if len(rows) != 1 {
			t.Fatalf("member %s rows = %d, want 1 (aggregate attribution)", member, len(rows))
		}
		if rows[0].MountPoint != "/mnt/naslo-2bot" || rows[0].Fstype != "btrfs" {
			t.Fatalf("member %s row = %+v, want /mnt/naslo-2bot btrfs", member, rows[0])
		}
	}
	if rows := mountsOfDevice(obs, "0:59"); len(rows) != 0 {
		t.Fatalf("anonymous row survived attribution: %+v", rows)
	}
	// 真实设备号行不重排不复制。
	if rows := mountsOfDevice(obs, "8:1"); len(rows) != 1 || rows[0].MountPoint != "/" {
		t.Fatalf("real-device row disturbed: %+v", mountsOfDevice(obs, "8:1"))
	}
	// 伪文件系统 source(非绝对路径)无设备事实,原样保留。
	if rows := mountsOfDevice(obs, "0:60"); len(rows) != 1 || rows[0].MountPoint != "/tmp/scratch" {
		t.Fatalf("tmpfs row disturbed: %+v", mountsOfDevice(obs, "0:60"))
	}
}

func TestObserveAttributionFallsBackToTheResolvedDevice(t *testing.T) {
	t.Run("source device outside the topology attributes to itself", func(t *testing.T) {
		// 8:48 不在 btrfsPairFixture 拓扑里:源可解析但聚合证明不了
		// (拓扑中无该设备)——单行归属到解析出的设备号,不发明成员。
		statSwap(t, statByPath(map[string]uint64{
			"/dev/disk/by-id/unknown-member": 0x830, // 8:48(huge dev_t)
		}))
		seamSwap(t, func() ([]Mount, error) {
			return []Mount{{Device: "0:59", MountPoint: "/mnt/naslo-2bot", Fstype: "btrfs",
				Source: "/dev/disk/by-id/unknown-member"}}, nil
		}, absentSysfs, absentReadLink)
		r := &Real{Runner: &recordingRunner{stdout: []byte(btrfsPairFixture)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		rows := mountsOfDevice(obs, "8:48")
		if len(rows) != 1 || rows[0].MountPoint != "/mnt/naslo-2bot" {
			t.Fatalf("rows for resolved device = %+v, want the single attributed row", rows)
		}
		if rows := mountsOfDevice(obs, "8:16"); len(rows) != 0 {
			t.Fatalf("topology member must not gain a row without a provable aggregate: %+v", rows)
		}
	})
	t.Run("unreadable source keeps the row as observed", func(t *testing.T) {
		statSwap(t, func(string) (os.FileInfo, error) { return nil, errors.New("EIO") })
		seamSwap(t, anonBtrfsMounts, absentSysfs, absentReadLink)
		r := &Real{Runner: &recordingRunner{stdout: []byte(btrfsPairFixture)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		rows := mountsOfDevice(obs, "0:59")
		if len(rows) != 1 || rows[0].MountPoint != "/mnt/naslo-2bot" {
			t.Fatalf("unreadable source must keep the raw row: %+v", rows)
		}
	})
	t.Run("single member attributes to itself", func(t *testing.T) {
		statSwap(t, statByPath(map[string]uint64{"/dev/disk/by-id/only": 0x810})) // 8:16(huge dev_t)
		single := `{"blockdevices":[
			{"name":"sdb","maj:min":"8:16","type":"disk","size":8589934592,"ro":false,"fstype":"btrfs","uuid":"uuid-btrfs"}]}`
		seamSwap(t, func() ([]Mount, error) {
			return []Mount{{Device: "0:59", MountPoint: "/mnt/one", Fstype: "btrfs",
				Source: "/dev/disk/by-id/only"}}, nil
		}, absentSysfs, absentReadLink)
		r := &Real{Runner: &recordingRunner{stdout: []byte(single)}}
		obs, err := r.Observe(context.Background())
		if err != nil {
			t.Fatalf("Observe: %v", err)
		}
		rows := mountsOfDevice(obs, "8:16")
		if len(rows) != 1 || rows[0].MountPoint != "/mnt/one" {
			t.Fatalf("single-member attribution = %+v, want one row on 8:16", rows)
		}
		if len(obs.Mounts) != 1 {
			t.Fatalf("mount count = %d, want 1 (no duplication without an aggregate)", len(obs.Mounts))
		}
	})
}

// TestObserveKeepsAnonRowsWhenLSBLKFails 钉归属趟的前置条件(observe.go
// 3.5 步文档纪律:naslo-evoh5):lsblk 主源失败(PARTIAL 观察)时归属趟
// 不跑——修前拓扑表为空仍无条件执行,多设备聚合证明缺席,匿名 btrfs 行
// 被降级为单一 st_rdev 归属,其余成员占用读成「没挂」;修后匿名行保持
// 0:x 原样,证据缺席交消费方按 Coverage fail-closed。
func TestObserveKeepsAnonRowsWhenLSBLKFails(t *testing.T) {
	statSwap(t, statByPath(map[string]uint64{
		"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1": 0x810, // 8:16
	}))
	seamSwap(t, anonBtrfsMounts, absentSysfs, absentReadLink)
	// lsblk 主源失败:归属趟的前置条件不成立。
	r := &Real{Runner: &recordingRunner{err: context.DeadlineExceeded}}
	obs, err := r.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if obs.Coverage != CoveragePartial {
		t.Fatalf("coverage = %s, want PARTIAL", obs.Coverage)
	}
	// 匿名行原样保留:0:59 不被改写为单成员 8:16 的归属。
	if rows := mountsOfDevice(obs, "0:59"); len(rows) != 1 {
		t.Fatalf("anonymous row = %d, want exactly 1 kept verbatim (no single-member attribution without topology)", len(rows))
	}
	if rows := mountsOfDevice(obs, "8:16"); len(rows) != 0 {
		t.Fatalf("member row fabricated without lsblk topology: %+v", rows)
	}
}
