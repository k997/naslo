package storage

// 设备→挂载目标探针的验收测试(naslo-te0):四拒码逐场景(无证据 /
// 歧义 / 不可观察 / 权限),每条拒绝都是零写(探针面没有写 API);
// 成功路径逐字段钉住。旧仓 mounttarget_test.go 的场景移植到 naslo
// 词汇:探针返回结构体+typed reason,不再依赖 zfs 数据集台账。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"naslo/internal/errs"
)

// fakeFileInfo 是 fs.FileInfo 的测试替身(块设备用 ModeDevice 无
// ModeCharDevice;Sys 返回带 Rdev 的 *syscall.Stat_t)。
type fakeFileInfo struct {
	name string
	mode fs.FileMode
	sys  *syscall.Stat_t
}

func (f fakeFileInfo) Name() string       { return f.name }
func (f fakeFileInfo) Size() int64        { return 0 }
func (f fakeFileInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeFileInfo) Sys() any           { return f.sys }

// blockInfo 造一个块设备 FileInfo(major:minor = 8:1 等)。
func blockInfo(name string, major, minor int) os.FileInfo {
	return fakeFileInfo{name: name, mode: fs.ModeDevice | 0o660,
		sys: &syscall.Stat_t{Rdev: uint64(major)<<8 | uint64(minor)}}
}

// fakeMountTable 是 MountTableReader 的字符串替身。
type fakeMountTable []string

func (f fakeMountTable) ReadMountTable(context.Context) (string, error) {
	out := ""
	for _, line := range f {
		out += line + "\n"
	}
	return out, nil
}

// failingMountTable 模拟"挂载表读不出"(EACCES/ENOENT 类)。
type failingMountTable struct{ err error }

func (f failingMountTable) ReadMountTable(context.Context) (string, error) { return "", f.err }

func dirStat(name string) (os.FileInfo, error) {
	return fakeFileInfo{name: name, mode: fs.ModeDir | 0o755}, nil
}

func TestProbeDeviceToMountPointSuccess(t *testing.T) {
	ctx := context.Background()
	probe := &mountProbe{Reader: fakeMountTable{
		"22 1 8:16 / /mnt/other rw - ext4 /dev/sdb1 rw",
		"23 1 8:1 / /srv/nas/data rw - ext4 /dev/disk/by-id/ata-X-part1 rw",
	}}
	lstat := func(name string) (os.FileInfo, error) {
		if name == "/dev/disk/by-id/ata-X-part1" {
			return blockInfo("sda1", 8, 1), nil
		}
		return nil, fs.ErrNotExist
	}
	target, err := probe.ProbeDeviceMountTarget(ctx, "/dev/disk/by-id/ata-X-part1", lstat, dirStat)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	want := MountTarget{DeviceRef: "/dev/disk/by-id/ata-X-part1", DevNumber: "8:1", MountPoint: "/srv/nas/data", FSType: "ext4"}
	if target != want {
		t.Fatalf("target = %+v, want %+v", target, want)
	}
}

func TestProbeRefusesNoEvidence(t *testing.T) {
	ctx := context.Background()
	t.Run("device ref does not exist", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{"23 1 8:1 / /mnt/x rw - ext4 /dev/sda1 rw"}}
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/sdz9",
			func(string) (os.FileInfo, error) { return nil, fs.ErrNotExist }, os.Stat)
		requireProbeReason(t, err, ReasonMountTargetNoEvidence)
	})
	t.Run("device not mounted", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{"23 1 8:16 / /mnt/x rw - ext4 /dev/sdb1 rw"}}
		lstat := func(string) (os.FileInfo, error) { return blockInfo("sdb1", 8, 1), nil }
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, dirStat)
		requireProbeReason(t, err, ReasonMountTargetNoEvidence)
	})
	t.Run("non-block device ref", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{"23 1 8:1 / /mnt/x rw - ext4 /dev/sdb1 rw"}}
		lstat := func(string) (os.FileInfo, error) {
			return fakeFileInfo{name: "sdb1", mode: fs.ModeDir | 0o755}, nil
		}
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, os.Stat)
		requireProbeReason(t, err, ReasonMountTargetNoEvidence)
	})
	t.Run("malformed mountinfo lines are not evidence", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{"garbage line", "23 1 8:1 / /mnt/x rw", "23 1 8:1 / /mnt/x rw - ext4 /dev/sdb1 rw -extra-"}}
		lstat := func(string) (os.FileInfo, error) { return blockInfo("sdb1", 8, 9), nil }
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, dirStat)
		requireProbeReason(t, err, ReasonMountTargetNoEvidence)
	})
}

func TestProbeRefusesAmbiguous(t *testing.T) {
	ctx := context.Background()
	probe := &mountProbe{Reader: fakeMountTable{
		"23 1 8:1 / /mnt/two rw - ext4 /dev/sdb1 rw",
		"24 1 8:1 / /srv/also-two rw - ext4 /dev/sdb1 rw",
	}}
	lstat := func(string) (os.FileInfo, error) { return blockInfo("sdb1", 8, 1), nil }
	_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, os.Stat)
	requireProbeReason(t, err, ReasonMountTargetAmbiguous)
}

func TestProbeRefusesUnobservable(t *testing.T) {
	ctx := context.Background()
	t.Run("mount table unreadable", func(t *testing.T) {
		probe := &mountProbe{Reader: failingMountTable{err: syscall.EACCES}}
		lstat := func(string) (os.FileInfo, error) { return blockInfo("sdb1", 8, 1), nil }
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, os.Stat)
		requireProbeReason(t, err, ReasonMountTargetUnobservable)
	})
	t.Run("mount point vanishes", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{"23 1 8:1 / /srv/nas/data rw - ext4 /dev/sdb1 rw"}}
		lstat := func(string) (os.FileInfo, error) { return blockInfo("sdb1", 8, 1), nil }
		stat := func(string) (os.FileInfo, error) { return nil, fs.ErrNotExist }
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, stat)
		requireProbeReason(t, err, ReasonMountTargetUnobservable)
	})
}

func TestProbeRefusesPermission(t *testing.T) {
	ctx := context.Background()
	t.Run("device ref EACCES", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{"23 1 8:1 / /mnt/x rw - ext4 /dev/sdb1 rw"}}
		lstat := func(string) (os.FileInfo, error) { return nil, syscall.EACCES }
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, os.Stat)
		requireProbeReason(t, err, ReasonMountTargetPermission)
	})
	t.Run("mount point EACCES", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{"23 1 8:1 / /srv/nas/data rw - ext4 /dev/sdb1 rw"}}
		lstat := func(string) (os.FileInfo, error) { return blockInfo("sdb1", 8, 1), nil }
		stat := func(string) (os.FileInfo, error) { return nil, syscall.EACCES }
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, stat)
		requireProbeReason(t, err, ReasonMountTargetPermission)
	})
}

func TestProbeShapeAndDedup(t *testing.T) {
	ctx := context.Background()
	lstat := func(name string) (os.FileInfo, error) {
		if name == "/dev/sdb1" {
			return blockInfo("sdb1", 8, 1), nil
		}
		return nil, fs.ErrNotExist
	}
	statDir := func(name string) (os.FileInfo, error) { return fakeFileInfo{name: name, mode: fs.ModeDir | 0o755}, nil }
	// 词形:相对/空白/控制字符在 lstat 之前拒绝(SCHEMA_INVALID)。
	probe := &mountProbe{Reader: fakeMountTable{}}
	for _, bad := range []string{"", "  ", "dev/sdb1", "/dev/sd b1", "/dev/sd\x01b1"} {
		_, err := probe.ProbeDeviceMountTarget(ctx, bad, lstat, statDir)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("device ref %q: err = %v, want SCHEMA_INVALID", bad, err)
		}
	}
	// 同一 (设备号, 挂载点) 的重复条目(传播/共享)折叠为单一目标。
	dup := &mountProbe{Reader: fakeMountTable{
		"23 1 8:1 / /srv/nas/data rw shared:1 - ext4 /dev/sdb1 rw",
		"24 1 8:1 / /srv/nas/data rw master:2 - ext4 /dev/sdb1 rw",
	}}
	target, err := dup.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, statDir)
	if err != nil {
		t.Fatalf("duplicate lines must fold: %v", err)
	}
	if target.MountPoint != "/srv/nas/data" {
		t.Fatalf("target %+v", target)
	}
	// 八进制转义挂载点 \040 → 空格。
	esc := &mountProbe{Reader: fakeMountTable{`23 1 8:1 / /srv/my\040nas rw - ext4 /dev/sdb1 rw`}}
	target, err = esc.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, statDir)
	if err != nil {
		t.Fatalf("escaped mount point: %v", err)
	}
	if target.MountPoint != "/srv/my nas" {
		t.Fatalf("mount point = %q, want %q", target.MountPoint, "/srv/my nas")
	}
	// 挂载点不是目录 → 不可观察(表与 fs 互斥,不猜)。
	nondir := &mountProbe{Reader: fakeMountTable{"23 1 8:1 / /srv/nas/data rw - ext4 /dev/sdb1 rw"}}
	statFile := func(string) (os.FileInfo, error) { return fakeFileInfo{name: "data", mode: 0o644}, nil }
	_, err = nondir.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, statFile)
	requireProbeReason(t, err, ReasonMountTargetUnobservable)
	// Reader 缺失 fail-closed。
	bare := &mountProbe{}
	if _, err := bare.ProbeDeviceMountTarget(ctx, "/dev/sdb1", lstat, statDir); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("nil reader err = %v, want SCHEMA_INVALID", err)
	}
}

func TestProbePackageEntryUsesProductionSeams(t *testing.T) {
	// 包级入口(装配面用):真实 Reader 类型 + 真实缝编译存在性。
	var reader MountTableReader = DeviceMountTargetReader{}
	if _, err := ProbeDeviceMountTarget(context.Background(), reader, "relative/path"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative ref err = %v, want SCHEMA_INVALID", err)
	}
}

// requireProbeReason 断言探针拒绝携带 MOUNT_TARGET_UNRESOLVED 与指定 reason。
func requireProbeReason(t *testing.T, err error, reason string) {
	t.Helper()
	if err == nil {
		t.Fatalf("probe accepted, want refusal %s", reason)
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("err %v is not typed", err)
	}
	if e.Code != CodeMountTargetUnresolved {
		t.Fatalf("code %s, want %s", e.Code, CodeMountTargetUnresolved)
	}
	if e.Details["reason"] != reason {
		t.Fatalf("reason %q, want %s (message: %s)", e.Details["reason"], reason, e.Message)
	}
}

// 多设备文件系统的挂载证据第二腿(naslo-tr4p VM 竖切):btrfs raid1 经
// by-uuid 挂载后 mountinfo 行字段 3 是匿名 0:N,成员盘只出现在超块段
// 源路径(2026-10-10 nas-a 实测词形;helper 磁盘占用门同一事实形态)。
// 钉:①匿名行按源路径 st_rdev 复核命中;②源路径是 symlink 时解析后
// 复核;③源路径属别的设备 → 不构成证据(NO_EVIDENCE);④同一 fs 挂两
// 处 → AMBIGUOUS(探针不挑)。
func TestProbeMultiDeviceAnonymousMountRows(t *testing.T) {
	ctx := context.Background()
	t.Run("anonymous device row matches via the superblock source member", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{
			"22 1 8:16 / /mnt/other rw - ext4 /dev/sdb1 rw",
			"36 35 0:38 / /mnt/btrfs rw,relatime - btrfs /dev/disk/by-id/wwn-A rw",
		}}
		lstat := func(name string) (os.FileInfo, error) {
			if name == "/dev/disk/by-id/wwn-A" {
				return blockInfo("sda", 8, 0), nil
			}
			return nil, fs.ErrNotExist
		}
		target, err := probe.ProbeDeviceMountTarget(ctx, "/dev/disk/by-id/wwn-A", lstat, dirStat)
		if err != nil {
			t.Fatalf("probe: %v", err)
		}
		if target.MountPoint != "/mnt/btrfs" || target.FSType != "btrfs" {
			t.Fatalf("target = %+v, want /mnt/btrfs btrfs", target)
		}
	})
	t.Run("anonymous row source symlink resolves before the rdev check", func(t *testing.T) {
		tmp := t.TempDir()
		if err := os.WriteFile(filepath.Join(tmp, "member"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(tmp, "by-uuid")
		if err := os.Symlink(filepath.Join(tmp, "member"), link); err != nil {
			t.Fatal(err)
		}
		probe := &mountProbe{Reader: fakeMountTable{
			"36 35 0:38 / /mnt/btrfs rw - btrfs " + link,
		}}
		lstat := func(name string) (os.FileInfo, error) {
			if name == link {
				return fakeFileInfo{name: "by-uuid", mode: fs.ModeSymlink | 0o777}, nil
			}
			if name == filepath.Join(tmp, "member") {
				return blockInfo("sda", 8, 0), nil
			}
			return nil, fs.ErrNotExist
		}
		target, err := probe.ProbeDeviceMountTarget(ctx, link, lstat, dirStat)
		if err != nil {
			t.Fatalf("probe: %v", err)
		}
		if target.DevNumber != "8:0" || target.MountPoint != "/mnt/btrfs" {
			t.Fatalf("target = %+v, want 8:0 at /mnt/btrfs", target)
		}
	})
	t.Run("anonymous row matches through any member of the recorded aggregate", func(t *testing.T) {
		// by-uuid 引用按 udev 事件序指向任意成员(run 7/8 命中 8:0、
		// run 11 同一世界命中 8:32):探针按「记录设备 ∪ 成员集」判定,
		// 挂载行源是任一成员都构成证据。
		probe := &mountProbe{Reader: fakeMountTable{
			"36 35 0:38 / /mnt/btrfs rw - btrfs /dev/sdc rw",
		}}
		lstat := func(name string) (os.FileInfo, error) {
			switch name {
			case "/dev/disk/by-id/wwn-A":
				return blockInfo("sda", 8, 0), nil
			case "/dev/disk/by-id/wwn-B", "/dev/sdc":
				return blockInfo("sdc", 8, 32), nil
			}
			return nil, fs.ErrNotExist
		}
		// 探针引用解析成 8:0(by-uuid 此刻指向 wwn-A),挂载行源是
		// 8:32——只有经成员集才可判定。
		target, err := probe.ProbeDeviceMountTarget(ctx, "/dev/disk/by-id/wwn-A", lstat, dirStat,
			"/dev/disk/by-id/wwn-B")
		if err != nil {
			t.Fatalf("probe: %v", err)
		}
		if target.MountPoint != "/mnt/btrfs" || target.FSType != "btrfs" {
			t.Fatalf("target = %+v, want /mnt/btrfs btrfs via the member set", target)
		}
	})
	t.Run("a source member outside the recorded set is not evidence", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{
			"36 35 0:39 / /mnt/btrfs rw - btrfs /dev/disk/by-id/wwn-B rw",
		}}
		lstat := func(name string) (os.FileInfo, error) {
			switch name {
			case "/dev/disk/by-id/wwn-A":
				return blockInfo("sda", 8, 0), nil
			case "/dev/disk/by-id/wwn-B":
				return blockInfo("sdb", 8, 16), nil
			}
			return nil, fs.ErrNotExist
		}
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/disk/by-id/wwn-A", lstat, dirStat)
		requireProbeReason(t, err, ReasonMountTargetNoEvidence)
	})
	t.Run("a source member of another device is not evidence", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{
			"36 35 0:39 / /mnt/btrfs rw - btrfs /dev/disk/by-id/wwn-B rw",
		}}
		// lstat 按路径区分两块成员:探针引用 wwn-A(8:0),挂载行源
		// wwn-B(8:16)——源属另一设备,不构成本设备的挂载证据。
		lstat := func(name string) (os.FileInfo, error) {
			switch name {
			case "/dev/disk/by-id/wwn-A":
				return blockInfo("sda", 8, 0), nil
			case "/dev/disk/by-id/wwn-B":
				return blockInfo("sdb", 8, 16), nil
			}
			return nil, fs.ErrNotExist
		}
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/disk/by-id/wwn-A", lstat, dirStat)
		requireProbeReason(t, err, ReasonMountTargetNoEvidence)
	})
	t.Run("the same fs mounted twice is ambiguous", func(t *testing.T) {
		probe := &mountProbe{Reader: fakeMountTable{
			"36 35 0:38 / /mnt/btrfs1 rw - btrfs /dev/disk/by-id/wwn-A rw",
			"37 35 0:39 / /mnt/btrfs2 rw - btrfs /dev/disk/by-id/wwn-A rw",
		}}
		lstat := func(string) (os.FileInfo, error) { return blockInfo("sda", 8, 0), nil }
		_, err := probe.ProbeDeviceMountTarget(ctx, "/dev/disk/by-id/wwn-A", lstat, dirStat)
		requireProbeReason(t, err, ReasonMountTargetAmbiguous)
	})
}
