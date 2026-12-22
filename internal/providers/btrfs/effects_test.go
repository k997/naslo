package btrfs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

const (
	refA = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1"
	refB = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK2"
	refC = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK3"
	refD = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK4"
)

// showOutput 是 filesystem show --raw 的替身文本(形态逐字对齐实机:
// 「Label: none  uuid: …」头行 + tab 缩进 devid 行; raid1 FS 携带两个
// 成员,single FS 携带两个成员,另有一个外来 FS 证明过滤正确)。
const showRaid1 = `Label: none  uuid: 9c8210e7-993f-422d-a62f-ec81e4dc7437
	Total devices 1 FS bytes used 66629611520
	devid    1 size 128849018880 used 107449679872 path /dev/sda2

Label: none  uuid: 4e29c7d9-5596-499b-87bf-96d058ffae28
	Total devices 2 FS bytes used 163840
	devid    1 size 536870912 used 129171456 path /dev/loop0
	devid    2 size 536870912 used 129171456 path /dev/loop1
`

const showSingle = `Label: none  uuid: 14ba7cdc-07d5-4e50-8760-a8b3787f36b4
	Total devices 2 FS bytes used 163840
	devid    1 size 536870912 used 20971520 path /dev/loop2
	devid    2 size 536870912 used 0 path /dev/loop3
`

// mkfsRaid1Stdout 是 mkfs.btrfs -d raid1 -m raid1 的 stdout 尾段
// (testdata/btrfs-effect-mkfs-raid1.txt 逐字裁剪:UUID 行大写键 +
// 冒号后多空白对齐)。
const mkfsRaid1Stdout = `btrfs-progs v7.1
NOTE: default settings have changed in version 6.19 (supported since linux 6.1):
      - enable block-group-tree (-O bgt)

Label:              (null)
UUID:               4e29c7d9-5596-499b-87bf-96d058ffae28
Number of devices:  2
Devices:
   ID        SIZE  PATH
    1   512.00MiB  /dev/loop0
    2   512.00MiB  /dev/loop1
`

const mkfsSingleStdout = `Label:              (null)
UUID:               14ba7cdc-07d5-4e50-8760-a8b3787f36b4
Number of devices:  2
`

type btrfsFixture struct {
	t        *testing.T
	outcomes map[string]outcome
	show     string
	// shows 是按序回放的 show 文本(效应前/效应后世界不同时的替身):
	// 非空时优先于 show,耗尽后停在最后一笔。
	shows []string
	// mountTable 是 /proc/self/mountinfo 替身(naslo-w7fdr:device 动词
	// 效应前证明 mountpoint 所在的 FS 就是身份锚 UUID 所指 FS)。nil =
	// 用 defaultMountTable。
	mountTable storage.MountTableReader
}

// defaultMountTable 是 showRaid1 世界的挂载表:raid1 FS 的两个成员是
// loop0/loop1,分别挂在 /mnt/pinbtrfs 与 /mnt/pinbtrfs2;single FS
// 的成员 loop2/loop3 挂在 /mnt/other(错配目标的世界)。行形逐字对齐
// 内核 proc_pid_mountinfo(匿名设备 0:N + "-" 后 fstype/source);
// 20/21 是挂载 id/parent id,single FS 覆盖 /mnt。
const defaultMountTable = `20 1 0:35 / /mnt/pinbtrfs rw,relatime shared:1 - btrfs /dev/loop0 rw
21 1 0:36 / /mnt/pinbtrfs2 rw,relatime shared:2 - btrfs /dev/loop1 rw
22 1 0:37 / /mnt rw,relatime shared:3 - btrfs /dev/loop2 rw
`

type outcome struct {
	exit   int
	stdout string
	stderr string
	err    error
}

func (f *btrfsFixture) runner(_ context.Context, class string, _ []string) (executil.Result, error) {
	o, ok := f.outcomes[class]
	if !ok {
		f.t.Fatalf("unexpected command class %q", class)
	}
	if o.err != nil {
		return executil.Result{}, o.err
	}
	return executil.Result{ExitCode: o.exit, Stdout: []byte(o.stdout), Stderr: []byte(o.stderr)}, nil
}

// fixedMountTable 是 storage.MountTableReader 的替身(全文/错误)。
type fixedMountTable struct {
	content string
	err     error
}

func (f fixedMountTable) ReadMountTable(context.Context) (string, error) {
	return f.content, f.err
}

func (f *btrfsFixture) effects() *Effects {
	table := f.mountTable
	if table == nil {
		table = fixedMountTable{content: defaultMountTable}
	}
	observe := func(context.Context) (string, error) { return f.show, nil }
	if len(f.shows) > 0 {
		observe = func(context.Context) (string, error) {
			s := f.shows[0]
			if len(f.shows) > 1 {
				f.shows = f.shows[1:]
			}
			return s, nil
		}
	}
	return &Effects{
		run:     f.runner,
		observe: observe,
		resolveMember: func(ref string) (string, error) {
			switch ref {
			case refA, "/dev/loop0":
				return "7:0", nil
			case refB, "/dev/loop1":
				return "7:1", nil
			case refC, "/dev/loop2":
				return "7:2", nil
			case refD, "/dev/loop3":
				return "7:3", nil
			}
			return "", errors.New("no such device")
		},
		mounts: table,
	}
}

func newCreateFixture(t *testing.T) *btrfsFixture {
	t.Helper()
	return &btrfsFixture{
		t: t,
		outcomes: map[string]outcome{
			ClassFSMkfs: {exit: 0, stdout: mkfsRaid1Stdout},
		},
		show: showRaid1,
	}
}

func TestMkfsUUIDFromStdoutPinnedForm(t *testing.T) {
	// 实机形态:行键恰为 UUID(大小写不敏感)+ 冒号后多空白对齐。
	if got := mkfsUUIDFromStdout(mkfsRaid1Stdout); got != "4e29c7d9-5596-499b-87bf-96d058ffae28" {
		t.Fatalf("mkfsUUIDFromStdout = %q", got)
	}
	// 行键不是 UUID 的行(Label 头行、Devices 表)不参与提取;show 的
	// 「Label: 'x'  uuid: …」由 ParseFilesystemShow 解析,不归本函数。
	if got := mkfsUUIDFromStdout("Label: 'x'  uuid: 28e86d4c-8241-41af-95af-fada3f71bc1e"); got != "" {
		t.Fatalf("label line = %q, want empty (key must be UUID)", got)
	}
	if got := mkfsUUIDFromStdout("no identity here\n"); got != "" {
		t.Fatalf("absent line = %q, want empty", got)
	}
}

func TestCreateRedundantVertical(t *testing.T) {
	f := newCreateFixture(t)
	receipt, err := f.effects().CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout:  storage.LayoutBtrfsRAID1,
		Members: []string{refA, refB},
	})
	if err != nil {
		t.Fatalf("CreateRedundant: %v", err)
	}
	if receipt.Backend != storage.BackendBtrfs || receipt.Layout != storage.LayoutBtrfsRAID1 {
		t.Fatalf("receipt identity = %s/%s", receipt.Backend, receipt.Layout)
	}
	if receipt.BackendIdentity != "4e29c7d9-5596-499b-87bf-96d058ffae28" {
		t.Fatalf("BackendIdentity = %q (FS UUID from the mkfs stdout)", receipt.BackendIdentity)
	}
	if receipt.DeviceRef != "/dev/disk/by-uuid/4e29c7d9-5596-499b-87bf-96d058ffae28" {
		t.Fatalf("DeviceRef = %q", receipt.DeviceRef)
	}
	if len(receipt.Members) != 2 || receipt.Members[0] != refA || receipt.Members[1] != refB {
		t.Fatalf("Members = %v", receipt.Members)
	}
}

func TestCreateRedundantSingleProfile(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassFSMkfs] = outcome{exit: 0, stdout: mkfsSingleStdout}
	f.show = showSingle
	receipt, err := f.effects().CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout:  storage.LayoutBtrfsSingle,
		Members: []string{refC, refD},
	})
	if err != nil {
		t.Fatalf("CreateRedundant single: %v", err)
	}
	if receipt.BackendIdentity != "14ba7cdc-07d5-4e50-8760-a8b3787f36b4" {
		t.Fatalf("single receipt identity = %q", receipt.BackendIdentity)
	}
}

func TestCreateRedundantRefusals(t *testing.T) {
	// 布局词表外(RAID10/RAID56 与外域布局都不出)。
	f := newCreateFixture(t)
	_, err := f.effects().CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout: storage.LayoutBtrfsRAID1 + "_X", Members: []string{refA, refB},
	})
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("foreign layout err = %v, want SCHEMA_INVALID", err)
	}
	// 负面实机形态:已带 btrfs 签名的成员,无 -f 的确定性拒绝(RC=1,
	// testdata/btrfs-effect-negative-noforce.txt 逐字)。
	f2 := newCreateFixture(t)
	f2.outcomes[ClassFSMkfs] = outcome{exit: 1,
		stderr: "ERROR: /dev/disk/by-id/NASDISK1 appears to contain an existing filesystem (type=btrfs)\nERROR: use the -f option to force overwrite of /dev/disk/by-id/NASDISK1\n"}
	_, err = f2.effects().CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout:  storage.LayoutBtrfsRAID1,
		Members: []string{refA, refB},
	})
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("existing-fs err = %v, want DEPENDENCY_BLOCKED (诚实不强制)", err)
	}
}

func TestCreateRedundantReadbackUnproven(t *testing.T) {
	// exit 0 而 stdout 无 UUID 行 = 结果不明。
	f := newCreateFixture(t)
	f.outcomes[ClassFSMkfs] = outcome{exit: 0, stdout: "silence\n"}
	_, err := f.effects().CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout:  storage.LayoutBtrfsRAID1,
		Members: []string{refA, refB},
	})
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
		t.Fatalf("no-uuid err = %v, want OPERATION_UNCERTAIN", err)
	}
	// UUID 在而 show 不认账 = 结果不明。
	f2 := newCreateFixture(t)
	f2.show = ""
	_, err = f2.effects().CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout:  storage.LayoutBtrfsRAID1,
		Members: []string{refA, refB},
	})
	if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
		t.Fatalf("no-show err = %v, want OPERATION_UNCERTAIN", err)
	}
}

func TestScanDevicesImportReadback(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassDeviceScan] = outcome{exit: 0,
		stdout: "Scanning for btrfs filesystems on '/dev/disk/by-id/NASDISK1'\n"}
	if err := f.effects().ScanDevices(context.Background(), []string{refA}); err != nil {
		t.Fatalf("ScanDevices: %v", err)
	}
	// 成员不在任何 FS 设备表 = 导入未证明,UNCERTAIN。
	f2 := newCreateFixture(t)
	f2.show = showSingle
	f2.outcomes[ClassDeviceScan] = outcome{exit: 0, stdout: "scanned\n"}
	if err := f2.effects().ScanDevices(context.Background(), []string{refA}); err == nil {
		t.Fatal("ScanDevices settled although the member is listed nowhere")
	}
}

func TestDeviceAddDeleteReadback(t *testing.T) {
	// add:目标 FS 由既有成员解析身份;读回 = 新成员以同一 FS UUID 在场。
	f := newCreateFixture(t)
	f.outcomes[ClassDeviceAdd] = outcome{exit: 0,
		stdout: "Performing full device TRIM /dev/disk/by-id/NASDISK3 (512.00MiB) ...\n"}
	f.show = strings.Replace(showRaid1,
		"	devid    2 size 536870912 used 129171456 path /dev/loop1\n",
		"	devid    2 size 536870912 used 129171456 path /dev/loop1\n	devid    3 size 536870912 used 0 path /dev/loop2\n", 1)
	if err := f.effects().AddDevice(context.Background(), refA, refC, "/mnt/pinbtrfs"); err != nil {
		t.Fatalf("AddDevice: %v", err)
	}
	// add 后成员未出现 = 未证明,UNCERTAIN。
	f2 := newCreateFixture(t)
	f2.outcomes[ClassDeviceAdd] = outcome{exit: 0, stdout: "added\n"}
	if err := f2.effects().AddDevice(context.Background(), refA, refC, "/mnt/pinbtrfs"); err == nil {
		t.Fatal("AddDevice settled although the member is absent from the fs")
	}
	// delete:读回 = 成员从目标 FS 消失。
	f3 := newCreateFixture(t)
	f3.outcomes[ClassDeviceDelete] = outcome{exit: 0, stdout: ""}
	if err := f3.effects().DeleteDevice(context.Background(), refA, refC, "/mnt/pinbtrfs"); err != nil {
		t.Fatalf("DeleteDevice: %v", err)
	}
	// 目标成员不属于任何 FS = 目标身份证明不了,typed 拒(零效应)。
	f4 := newCreateFixture(t)
	f4.show = ""
	_, err := f4.effects().fsUUIDOfMember(context.Background(), refA)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("fsUUIDOfMember err = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// TestDeleteDeviceSelfReferentialVictimRefused(naslo-e05u):victim ==
// targetMember 的自指删除在读回面丢失定位锚(fsContainsMember 以该成员
// 解析目标 FS 身份,成员消失即失去锚)——结论虽对但错误分类绕道
// UNCERTAIN。效应前 typed SCHEMA_INVALID 拒绝,零效应。
func TestDeleteDeviceSelfReferentialVictimRefused(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassDeviceDelete] = outcome{exit: 0, stdout: ""}
	var effectCalls []string
	e := f.effects()
	inner := e.run
	e.run = func(ctx context.Context, class string, args []string) (executil.Result, error) {
		effectCalls = append(effectCalls, class)
		return inner(ctx, class, args)
	}
	err := e.DeleteDevice(context.Background(), refA, refA, "/mnt/pinbtrfs")
	var te *errs.Error
	if !errors.As(err, &te) || te.Code != errs.CodeSchemaInvalid {
		t.Fatalf("self-referential delete err = %v, want SCHEMA_INVALID before the effect", err)
	}
	for _, c := range effectCalls {
		if c == ClassDeviceDelete {
			t.Fatal("a self-referential delete must have zero effects")
		}
	}
}

func TestMkfsArgsPolicyMirror(t *testing.T) {
	args, err := mkfsArgs("raid1", []string{refA, refB})
	if err != nil {
		t.Fatalf("mkfsArgs: %v", err)
	}
	want := "-d raid1 -m raid1 " + refA + " " + refB
	if strings.Join(args, " ") != want {
		t.Fatalf("mkfs argv = %q, want %q", args, want)
	}
	if err := validateMkfsArgs(args); err != nil {
		t.Fatalf("policy rejected its own renderer output: %v", err)
	}
	// 零强制旗标:-f 在词形层不可表达。
	if err := validateMkfsArgs([]string{"-f", "-d", "raid1", "-m", "raid1", refA, refB}); err == nil {
		t.Fatal("policy accepted a -f form")
	}
	// 数据/元数据 profile 异形不开放。
	if err := validateMkfsArgs([]string{"-d", "raid1", "-m", "single", refA, refB}); err == nil {
		t.Fatal("policy accepted mixed profiles")
	}
	// RAID10/RAID56 词表外。
	if err := validateMkfsArgs([]string{"-d", "raid10", "-m", "raid10", refA, refB}); err == nil {
		t.Fatal("policy accepted raid10")
	}
}

// eaccesProbeLine 从 eacces 实机词形档案读出 mkfs.btrfs 把身份 EACCES
// 伪因成盘面故障的 stderr 首条词形(naslo-0hxd):锚与实机证据单源,
// 档案词形漂移即锚红。路径从本测试文件位置推导包目录,不赌测试进程 cwd。
func eaccesProbeLine(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed; the eacces anchor cannot be located")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile),
		"testdata", "btrfs-effect-mkfs-naslo-eacces.txt"))
	if err != nil {
		t.Fatalf("read eacces wording archive: %v", err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.Contains(line, "probe of ") {
			return line
		}
	}
	t.Fatalf("eacces archive carries no probe-of line; the anchor cannot be pinned")
	return ""
}

// TestCreateRedundantEaccesWordingVerbatimPinned 钉效应面与 nasd 预检的
// 词形分界(naslo-0hxd):eacces 档案的「probe of … failed」是 mkfs.btrfs
// 把执行身份缺口伪因成盘面故障的词形(naslo-n1fi 实机逐字在案)。效应面
// 的既有语义是后端词逐字透传(DEPENDENCY_BLOCKED,不折叠、不冒充)——
// 本钉测以档案词形作 mkfs 替身 stderr 验证该透传;nasd 侧聚合身份预检以
// 同一词形为「永不透传」锚:身份缺口在 spawn 之前折掉(cmd/nasd
// storage_wiring_test 的混合臂),该词形对用户不可见。两处读同一档案,
// 词形单源,档案漂移任一侧即红。
func TestCreateRedundantEaccesWordingVerbatimPinned(t *testing.T) {
	probe := eaccesProbeLine(t)
	f := newCreateFixture(t)
	f.outcomes[ClassFSMkfs] = outcome{exit: 1, stderr: probe + "\n"}
	_, err := f.effects().CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout:  storage.LayoutBtrfsRAID1,
		Members: []string{refA, refB},
	})
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("err = %v, want DEPENDENCY_BLOCKED (后端词逐字透传,不折叠)", err)
	}
	if !strings.Contains(e.Message, probe) {
		t.Fatalf("message = %q, want the archived probe-of wording verbatim: %q", e.Message, probe)
	}
}

// TestAddDeviceRefusesMountPointOfAnotherFS(naslo-w7fdr,修前红):身份锚
// 是 targetMember 所属 FS 的 UUID,而 argv 的 mountpoint 才决定内核在哪
// 个 FS 上落 device add——两者无绑定核验时,错配的 mountpoint 会把成员
// 盘加进另一个文件系统(真实错误效应已落,读回腿才 UNCERTAIN)。效应前
// 必须证明 mountpoint 挂载的正是 uuid 所指 FS:零 argv、typed 拒绝。
func TestAddDeviceRefusesMountPointOfAnotherFS(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassDeviceAdd] = outcome{exit: 0, stdout: "added\n"}
	e := f.effects()
	var calls []string
	inner := e.run
	e.run = func(ctx context.Context, class string, args []string) (executil.Result, error) {
		calls = append(calls, class)
		return inner(ctx, class, args)
	}
	err := e.AddDevice(context.Background(), refA, refC, "/mnt/other")
	var te *errs.Error
	if !errors.As(err, &te) || te.Code != errs.CodeDependencyBlocked {
		t.Fatalf("cross-fs mountpoint err = %v, want DEPENDENCY_BLOCKED before the effect", err)
	}
	if len(calls) != 0 {
		t.Fatalf("a mismatched mountpoint executed argv: %v (want zero effects)", calls)
	}
}

// TestAddDeviceRefusesRelativeMountPoint(naslo-w7fdr,修前红):相对路径
// 会按守护进程 cwd 解析——请求侧词形错误必须在效应前 typed 拒绝,
// 零 argv。
func TestAddDeviceRefusesRelativeMountPoint(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassDeviceAdd] = outcome{exit: 0, stdout: "added\n"}
	e := f.effects()
	var calls []string
	inner := e.run
	e.run = func(ctx context.Context, class string, args []string) (executil.Result, error) {
		calls = append(calls, class)
		return inner(ctx, class, args)
	}
	err := e.AddDevice(context.Background(), refA, refC, "mnt/pinbtrfs")
	var te *errs.Error
	if !errors.As(err, &te) || te.Code != errs.CodeSchemaInvalid {
		t.Fatalf("relative mountpoint err = %v, want SCHEMA_INVALID before the effect", err)
	}
	if len(calls) != 0 {
		t.Fatalf("a relative mountpoint executed argv: %v (want zero effects)", calls)
	}
}

// TestDeviceEffectMountPointMustBeAbsolute(naslo-w7fdr,修前红):挂载点
// 词形必须钉绝对路径前缀(相对路径按守护进程 cwd 解析)。
func TestDeviceEffectMountPointMustBeAbsolute(t *testing.T) {
	if validPathArg("mnt/pinbtrfs") {
		t.Fatal("validPathArg accepted a relative mountpoint; relative paths resolve against the daemon cwd")
	}
	if !validPathArg("/mnt/pinbtrfs") {
		t.Fatal("validPathArg refused an absolute mountpoint")
	}
	if validPathArg("") {
		t.Fatal("validPathArg accepted an empty path")
	}
}

// TestDeviceVerbArgvPolicyRejectsRelativeMountPoint(naslo-w7fdr,修前红):
// argv 策略层(注册表 spawn 前的同一函数)必须拒绝相对挂载点——权限面
// 白名单不能依赖调用方自觉。
func TestDeviceVerbArgvPolicyRejectsRelativeMountPoint(t *testing.T) {
	for _, verb := range []string{"add", "delete"} {
		policy := validateDeviceVerbArgs(verb)
		bad := []string{"device", verb, refA, "mnt/pinbtrfs"}
		if err := policy(bad); err == nil {
			t.Fatalf("%s policy accepted a relative mountpoint: %v", verb, bad)
		}
		bad2 := []string{"device", verb, refA, "./pinbtrfs"}
		if err := policy(bad2); err == nil {
			t.Fatalf("%s policy accepted a dot-relative mountpoint: %v", verb, bad2)
		}
		good := []string{"device", verb, refA, "/mnt/pinbtrfs"}
		if err := policy(good); err != nil {
			t.Fatalf("%s policy refused an absolute mountpoint: %v", verb, err)
		}
		// 负空间:成员引用仍只认 by-id/by-path。
		if err := policy([]string{"device", verb, "/dev/sda", "/mnt/pinbtrfs"}); err == nil {
			t.Fatalf("%s policy accepted a bare /dev/sdX identity", verb)
		}
	}
}

// TestDeviceVerbMountPointBindingMatrix(naslo-w7fdr):效应前绑定核验的
// 拒绝矩阵——挂载表读不出 / 无覆盖项 / 非 btrfs 挂载 / 另一 FS 的成员,
// 全部 typed DEPENDENCY_BLOCKED 且零 argv;落在目标 FS 挂载子树下的
// 子目录按内核同一解析规则放行(效应正常发出)。
func TestDeviceVerbMountPointBindingMatrix(t *testing.T) {
	cases := []struct {
		name    string
		table   storage.MountTableReader
		mount   string
		wantErr bool
	}{
		{"mount table unreadable", fixedMountTable{err: errors.New("permission denied")}, "/mnt/pinbtrfs", true},
		{"no covering mount entry", fixedMountTable{content: "22 1 0:37 / /mnt rw shared:3 - btrfs /dev/loop0 rw\n"}, "/srv/elsewhere", true},
		{"non-btrfs mount", fixedMountTable{content: "30 1 8:5 / /mnt/pinbtrfs rw shared:4 - ext4 /dev/sdc1 rw\n"}, "/mnt/pinbtrfs", true},
		{"mount source is another filesystem", fixedMountTable{content: defaultMountTable}, "/mnt/other", true},
		{"mount source is the target filesystem", fixedMountTable{content: defaultMountTable}, "/mnt/pinbtrfs", false},
		{"subdirectory of the target filesystem mount", fixedMountTable{content: defaultMountTable}, "/mnt/pinbtrfs/sub/dir", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newCreateFixture(t)
			f.outcomes[ClassDeviceAdd] = outcome{exit: 0, stdout: "added\n"}
			f.mountTable = c.table
			// 效应后才出现的成员行:效应前世界 = showRaid1(raid1 两成员),
			// 效应后 = 三成员(读回认账的证据)。
			f.shows = []string{showRaid1, strings.Replace(showRaid1,
				"	devid    2 size 536870912 used 129171456 path /dev/loop1\n",
				"	devid    2 size 536870912 used 129171456 path /dev/loop1\n	devid    3 size 536870912 used 0 path /dev/loop2\n", 1)}
			e := f.effects()
			var calls []string
			inner := e.run
			e.run = func(ctx context.Context, class string, args []string) (executil.Result, error) {
				calls = append(calls, class)
				return inner(ctx, class, args)
			}
			err := e.AddDevice(context.Background(), refA, refC, c.mount)
			if c.wantErr {
				var te *errs.Error
				if !errors.As(err, &te) || te.Code != errs.CodeDependencyBlocked {
					t.Fatalf("err = %v, want typed DEPENDENCY_BLOCKED before the effect", err)
				}
				if len(calls) != 0 {
					t.Fatalf("a refused device verb executed argv: %v", calls)
				}
				return
			}
			if err != nil {
				t.Fatalf("binding-verified add: %v", err)
			}
			if len(calls) != 1 || calls[0] != ClassDeviceAdd {
				t.Fatalf("effect calls = %v, want exactly one device add", calls)
			}
		})
	}
}

// TestDeleteDeviceRefusesMountPointOfAnotherFS(naslo-w7fdr):缩容方向同一
// 绑定核验——错配 mountpoint 的 device delete 会把另一个 FS 的成员从它
// 自己的文件系统上摘掉。零 argv。
func TestDeleteDeviceRefusesMountPointOfAnotherFS(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassDeviceDelete] = outcome{exit: 0}
	f.mountTable = fixedMountTable{content: defaultMountTable}
	e := f.effects()
	var calls []string
	inner := e.run
	e.run = func(ctx context.Context, class string, args []string) (executil.Result, error) {
		calls = append(calls, class)
		return inner(ctx, class, args)
	}
	err := e.DeleteDevice(context.Background(), refA, refC, "/mnt/other")
	var te *errs.Error
	if !errors.As(err, &te) || te.Code != errs.CodeDependencyBlocked {
		t.Fatalf("cross-fs delete err = %v, want DEPENDENCY_BLOCKED before the effect", err)
	}
	if len(calls) != 0 {
		t.Fatalf("a mismatched mountpoint executed argv: %v (want zero effects)", calls)
	}
}
