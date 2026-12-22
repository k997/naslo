package storage

// disk_init_test.go — 磁盘初始化编排钉测（naslo-n15i）：确认门、词形腿、
// 串行闸（与 create 族同实例的互斥）、四拒腿零效应、效应链顺序与证据、
// 写后必观察（水位线 + 传播窗 + 效应从不重试）、登记腿（GPT 稳定引用
// 核验 / MBR typed UNSUPPORTED / 台账行落账）。全链零真盘,效应全替身。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// fakePartitionEffect 是分区表效应替身:记录调用,回放收据或错误。
type fakePartitionEffect struct {
	labelCalls []MakeLabelRequest
	partCalls  []MakePartRequest
	receipt    PartitionReceipt
	labelErr   error
	partErr    error
}

func (f *fakePartitionEffect) MakeLabel(_ context.Context, req MakeLabelRequest) (PartitionLabelReceipt, error) {
	f.labelCalls = append(f.labelCalls, req)
	if f.labelErr != nil {
		return PartitionLabelReceipt{}, f.labelErr
	}
	return PartitionLabelReceipt{DeviceRef: req.DeviceRef, Label: req.Label}, nil
}

func (f *fakePartitionEffect) MakePart(_ context.Context, req MakePartRequest) (PartitionReceipt, error) {
	f.partCalls = append(f.partCalls, req)
	if f.partErr != nil {
		return PartitionReceipt{}, f.partErr
	}
	return f.receipt, nil
}

// fakePartitionFormat 是分区文件系统效应替身。
type fakePartitionFormat struct {
	calls   []PartitionFormatRequest
	receipt FormatReceipt
	err     error
}

func (f *fakePartitionFormat) FormatPartition(_ context.Context, req PartitionFormatRequest) (FormatReceipt, error) {
	f.calls = append(f.calls, req)
	if f.err != nil {
		return FormatReceipt{}, f.err
	}
	return f.receipt, nil
}

// initReceipts 是标准效应收据样板:分区节点 8:17（8:16 的 1 号分区）。
func initReceipts() (PartitionReceipt, FormatReceipt) {
	return PartitionReceipt{
		DeviceRef: testDeviceRef, NodePath: "/dev/sdb1", Number: 1,
		Label: "gpt", MajorMinor: "8:17", SizeBytes: (1 << 40) - 1024*1024,
	}, FormatReceipt{
		DeviceRef: "/dev/sdb1", FSType: "ext4", FSUUID: "part-fs-uuid",
	}
}

// initFakes 汇集初始化链的全部替身。
type initFakes struct {
	part         *fakePartitionEffect
	format       *fakePartitionFormat
	src          *fakeScanSource
	stale        *fakeInvalidator
	caller       *recordingCaller
	resolver     *fakeRefResolver
	funcResolver DeviceRefResolver
}

// newTestInit 组装一套全缝注入的初始化器。scans 按序回放（耗尽停最后
// 一笔）;mountPoint 是真实存在的临时目录（登记腿的挂载点 stat 腿走真实
// os.Stat）;resolver 键集由调用方给（登记腿要稳定引用 → 分区身份）。
func newTestInit(t *testing.T, scans []*CommittedScan, resolver DeviceRefResolver, mountPoint string, gate ...*CreateSerialGate) (*DiskInitializer, *initFakes) {
	t.Helper()
	return newTestInitOnDB(t, mustOpenDB(t), scans, resolver, mountPoint, gate...)
}

// newTestInitOnDB 是 newTestInit 的台账注入形:同一控制库供初始化链与
// 后续消费链(销毁预检/停止管理)共用,登记行对它们可见(naslo-gf3e)。
// db 面是 ControlDB(调用方可传 *sqlite.DB,也可传故障注入等包装面)。
func newTestInitOnDB(t *testing.T, db ControlDB, scans []*CommittedScan, resolver DeviceRefResolver, mountPoint string, gate ...*CreateSerialGate) (*DiskInitializer, *initFakes) {
	t.Helper()
	partReceipt, formatReceipt := initReceipts()
	f := &initFakes{
		part:   &fakePartitionEffect{receipt: partReceipt},
		format: &fakePartitionFormat{receipt: formatReceipt},
		src:    &fakeScanSource{scans: scans},
		stale:  &fakeInvalidator{},
		caller: &recordingCaller{result: `{"path":"/etc/fstab","backupPath":"/etc/fstab.naslo-init.bak","changed":true}`},
	}
	if resolver == nil {
		f.resolver = &fakeRefResolver{keys: map[string]string{testDeviceRef: "8:16"}}
	} else {
		switch r := resolver.(type) {
		case *fakeRefResolver:
			f.resolver = r
		default:
			f.funcResolver = resolver
		}
	}
	opts := MountApplyOptions{
		FSTabPath: "/etc/fstab",
		// 挂载表替身:控制面行 + 盘行(8:16) + 分区行(8:17,登记腿的
		// settle 探针按稳定引用的 8:17 认账)。非登记链永不消费后两行。
		Reader: fakeMountReader{content: tankMountTable(mountPoint) +
			"24 1 8:17 / " + mountPoint + " rw - ext4 /dev/sdb1 rw\n"},
		SpacesMountRoot:    filepath.Dir(mountPoint),
		MountpointOwnerUID: &testMountpointOwnerUID,
		MountpointOwnerGID: &testMountpointOwnerGID,
		LstatDevice: func(p string) (os.FileInfo, error) {
			switch {
			case p == testDeviceRef:
				return fakeBlock("wwn-W-16", 8, 16), nil
			case strings.HasPrefix(p, gptStableRefPrefix):
				// 分区名按链现铸（naslo-0cbx），测试按词形前缀认账。
				return fakeBlock("partlabel", 8, 17), nil
			}
			return nil, fs.ErrNotExist
		},
		StatTarget: os.Stat,
		ReadFstab:  fakeFstabReader(testFstab),
		Caller:     f.caller,
		Stale:      f.stale,
	}
	var refPort DeviceRefResolver = f.resolver
	if f.funcResolver != nil {
		refPort = f.funcResolver
	}
	init, err := NewDiskInitializer(db, f.src, f.part, f.format, refPort, f.stale, opts, noNestedMounts, gate...)
	if err != nil {
		t.Fatalf("new disk initializer: %v", err)
	}
	return init, f
}

// funcResolver 是函数形引用解析替身（逐引用键的悬空腿用）。
type funcResolver struct{ f func(string) (string, error) }

func (r funcResolver) ResolveDeviceRef(_ context.Context, ref string) (string, error) {
	return r.f(ref)
}

// initResolver 是登记腿的引用解析替身:盘引用 → 8:16,by-partlabel 词形
// → 8:17(分区名按链现铸,naslo-0cbx,替身按词形前缀认账)。
func initResolver() DeviceRefResolver {
	return funcResolver{func(ref string) (string, error) {
		if ref == testDeviceRef {
			return "8:16", nil
		}
		if strings.HasPrefix(ref, gptStableRefPrefix) {
			return "8:17", nil
		}
		return "", fs.ErrNotExist
	}}
}

// initReq 是与 blankTank 逐字匹配的初始化请求（默认不登记）。
func initReq() InitDiskRequest {
	return InitDiskRequest{
		DeviceMajorMinor: "8:16", DeviceRef: testDeviceRef,
		ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		Table: TableGPT, FSType: "ext4",
		Confirm: true,
	}
}

// initScans 是 happy path 的观察世代:空白 → 建分区后（仍无签名,盘行
// 事实不变）→ 格式化后（判定行事实面提升携带 ext4 签名）。
func initScans() []*CommittedScan {
	return []*CommittedScan{
		gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"}),
		gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"}),
		gateScan(DeviceCoverageComplete, []ObservedDevice{
			gateObsDevice("8:16", "sdb", "", "W-16", "S-16", "ext4", 1<<40),
		}, nil, []string{"254:1"}),
	}
}

func TestDiskInitConfirmGate(t *testing.T) {
	init, f := newTestInit(t, initScans(), nil, t.TempDir())
	req := initReq()
	req.Confirm = false
	_, err := init.Init(context.Background(), req)
	if !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("err = %v, want PRECONDITION_REQUIRED", err)
	}
	if len(f.part.labelCalls) != 0 || len(f.part.partCalls) != 0 || len(f.format.calls) != 0 {
		t.Fatalf("effects ran without confirmation: label=%d part=%d format=%d",
			len(f.part.labelCalls), len(f.part.partCalls), len(f.format.calls))
	}
}

func TestDiskInitWordShapeLegs(t *testing.T) {
	cases := []struct {
		name    string
		mut     func(*InitDiskRequest)
		wantErr errs.Code
	}{
		{"table outside vocabulary", func(r *InitDiskRequest) { r.Table = "EXT4" }, errs.CodeSchemaInvalid},
		{"blind-mount fsType", func(r *InitDiskRequest) { r.FSType = "zfs" }, errs.CodeSchemaInvalid},
		{"fstab-foreign fsType", func(r *InitDiskRequest) { r.FSType = "ext2" }, errs.CodeSchemaInvalid},
		{"bad major:minor", func(r *InitDiskRequest) { r.DeviceMajorMinor = "sdb" }, errs.CodeSchemaInvalid},
		{"relative device ref", func(r *InitDiskRequest) { r.DeviceRef = "sdb" }, errs.CodeSchemaInvalid},
		{
			"register on MBR has no stable reference",
			func(r *InitDiskRequest) {
				r.Table = TableMBR
				r.RegisterSpace = true
				r.Name = "tank"
				r.MountPoint = t.TempDir()
			},
			errs.CodeUnsupported,
		},
		{
			"register with unsafe name derives nothing",
			func(r *InitDiskRequest) { r.RegisterSpace = true; r.Name = "../escape"; r.MountPoint = t.TempDir() },
			errs.CodeSchemaInvalid,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			init, f := newTestInit(t, initScans(), nil, t.TempDir())
			req := initReq()
			c.mut(&req)
			_, err := init.Init(context.Background(), req)
			if !errs.Is(err, c.wantErr) {
				t.Fatalf("err = %v, want %s", err, c.wantErr)
			}
			if len(f.part.labelCalls) != 0 || len(f.part.partCalls) != 0 || len(f.format.calls) != 0 {
				t.Fatalf("effects ran on a refused request")
			}
		})
	}
}

func TestDiskInitGateRefusalLegs(t *testing.T) {
	t.Run("incomplete observation refuses before any effect", func(t *testing.T) {
		scans := []*CommittedScan{gateScan(DeviceCoveragePartial, []ObservedDevice{blankTank()}, nil, nil)}
		init, f := newTestInit(t, scans, nil, t.TempDir())
		_, err := init.Init(context.Background(), initReq())
		if !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("err = %v, want OBSERVATION_STALE", err)
		}
		if len(f.part.labelCalls) != 0 || len(f.part.partCalls) != 0 || len(f.format.calls) != 0 {
			t.Fatalf("effects ran on an incomplete observation")
		}
	})
	t.Run("blank assumption failed (disk carries a signature)", func(t *testing.T) {
		scans := []*CommittedScan{gateScan(DeviceCoverageComplete, []ObservedDevice{
			gateObsDevice("8:16", "sdb", "someone-data", "W-16", "S-16", "ext4", 1<<40),
		}, nil, []string{"254:1"})}
		init, f := newTestInit(t, scans, nil, t.TempDir())
		_, err := init.Init(context.Background(), initReq())
		if !errs.Is(err, CodeDeviceIdentityMismatch) {
			t.Fatalf("err = %v, want DEVICE_IDENTITY_MISMATCH", err)
		}
		if len(f.part.labelCalls) != 0 {
			t.Fatalf("partition effects ran on a signed disk")
		}
	})
	t.Run("system disk refuses", func(t *testing.T) {
		scans := []*CommittedScan{gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"8:16"})}
		init, f := newTestInit(t, scans, nil, t.TempDir())
		_, err := init.Init(context.Background(), initReq())
		if !errs.Is(err, CodeSystemDeviceProtected) {
			t.Fatalf("err = %v, want SYSTEM_DEVICE_PROTECTED", err)
		}
		if len(f.part.labelCalls) != 0 {
			t.Fatalf("partition effects ran on the system disk")
		}
	})
	t.Run("zram pseudo-device refuses even when it reports disk type and capacity", func(t *testing.T) {
		pseudo := blankTank()
		pseudo.Name = "zram0"
		pseudo.DeviceType = "disk"
		scans := []*CommittedScan{gateScan(DeviceCoverageComplete, []ObservedDevice{pseudo}, nil, []string{"254:1"})}
		init, f := newTestInit(t, scans, nil, t.TempDir())
		_, err := init.Init(context.Background(), initReq())
		if !errs.Is(err, CodeDeviceIdentityMismatch) {
			t.Fatalf("err = %v, want fail-closed DEVICE_IDENTITY_MISMATCH", err)
		}
		if !hasDetailsReason(err, ReasonHostSpecialDevice) {
			t.Fatalf("err = %v, want the host-pseudo-device reason", err)
		}
		if len(f.part.labelCalls) != 0 || len(f.part.partCalls) != 0 || len(f.format.calls) != 0 {
			t.Fatalf("partition effects ran on a host pseudo-device")
		}
	})
	t.Run("advanced device without authorization refuses before partition effects", func(t *testing.T) {
		// 2026-10-21 设备分类裁决:高级类设备无 advancedStorage 授权 =
		// typed 428 零效应(授权缺席先于一切效应)。
		advanced := blankTank()
		advanced.Transport = "usb"
		advanced.DeviceClass = DeviceClassAdvanced
		scans := []*CommittedScan{gateScan(DeviceCoverageComplete, []ObservedDevice{advanced}, nil, []string{"254:1"})}
		init, f := newTestInit(t, scans, nil, t.TempDir())
		_, err := init.Init(context.Background(), initReq())
		if !errs.Is(err, errs.CodePreconditionRequired) || !hasDetailsReason(err, ReasonGateAdvancedAuthorizationRequired) {
			t.Fatalf("err = %v, want PRECONDITION_REQUIRED with %s", err, ReasonGateAdvancedAuthorizationRequired)
		}
		if len(f.part.labelCalls) != 0 || len(f.part.partCalls) != 0 || len(f.format.calls) != 0 {
			t.Fatalf("partition/format effects ran on an unauthorized advanced device")
		}
	})
	t.Run("referenced disk refuses", func(t *testing.T) {
		scans := []*CommittedScan{gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"})}
		init, f := newTestInit(t, scans, nil, t.TempDir())
		// 8:16 已被一条挂载记录引用（PENDING 是活引用,引用腿命中）。
		// 记录落在本初始化器的控制库:引用腿装载的就是它。
		if _, err := RecordMount(context.Background(), init.db, RecordMountSpec{
			SpaceID: "space-other", Device: testDeviceRef, MountPoint: "/srv/spaces/other", FSType: "ext4",
		}); err != nil {
			t.Fatalf("seed mount record: %v", err)
		}
		_, err := init.Init(context.Background(), initReq())
		if !errs.Is(err, CodeDeviceReferenced) {
			t.Fatalf("err = %v, want DEVICE_REFERENCED", err)
		}
		if len(f.part.labelCalls) != 0 {
			t.Fatalf("partition effects ran on a referenced disk")
		}
	})
}

func TestDiskInitEffectChainOrderAndEvidence(t *testing.T) {
	init, f := newTestInit(t, initScans(), nil, t.TempDir())
	out, err := init.Init(context.Background(), initReq())
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	// 顺序与恰好一次:建表 → 建分区 → 分区文件系统(证据:闸核验的盘事实)。
	if len(f.part.labelCalls) != 1 || len(f.part.partCalls) != 1 || len(f.format.calls) != 1 {
		t.Fatalf("effect calls: label=%d part=%d format=%d, want 1/1/1",
			len(f.part.labelCalls), len(f.part.partCalls), len(f.format.calls))
	}
	lr := f.part.labelCalls[0]
	if lr.Label != "gpt" || lr.MajorMinor != "8:16" || lr.Serial != "S-16" || lr.SizeBytes != 1<<40 {
		t.Fatalf("mklabel evidence = %+v", lr)
	}
	pr := f.part.partCalls[0]
	if pr.Label != "gpt" || pr.MajorMinor != "8:16" {
		t.Fatalf("mkpart evidence = %+v", pr)
	}
	// 分区名按链现铸(naslo-0cbx):词形在产品封闭集内,效应请求与登记
	// 引用从同一名字渲染。
	if !helper.ValidGPTPartitionName(pr.PartitionName) {
		t.Fatalf("mkpart carries minted partition name %q, want the product word shape", pr.PartitionName)
	}
	fr := f.format.calls[0]
	if fr.DeviceRef != "/dev/sdb1" || fr.FSType != "ext4" || fr.MajorMinor != "8:17" {
		t.Fatalf("format evidence = %+v (the partition receipt anchors it, not the disk)", fr)
	}
	// 收据:out 携带 helper 读回认账的分区与文件系统身份;未登记时
	// GPT 的稳定词形如实携带(从同一现铸名字渲染)。
	if out.Partition.NodePath != "/dev/sdb1" || out.FSUUID != "part-fs-uuid" {
		t.Fatalf("outcome = %+v", out)
	}
	if out.StableDeviceRef != GPTStableDeviceRef(pr.PartitionName) {
		t.Fatalf("stable ref = %q, want %q", out.StableDeviceRef, GPTStableDeviceRef(pr.PartitionName))
	}
	if out.Space != nil || out.Mount != nil {
		t.Fatalf("no-register init must not create ledger rows: %+v", out)
	}
}

func TestDiskInitMBRHasNoStableRef(t *testing.T) {
	init, f := newTestInit(t, initScans(), nil, t.TempDir())
	req := initReq()
	req.Table = TableMBR
	out, err := init.Init(context.Background(), req)
	if err != nil {
		t.Fatalf("mbr init: %v", err)
	}
	if out.StableDeviceRef != "" {
		t.Fatalf("mbr carries no stable reference, got %q", out.StableDeviceRef)
	}
	if f.part.labelCalls[0].Label != "dos" {
		t.Fatalf("mbr maps to the dos tool word, got %q", f.part.labelCalls[0].Label)
	}
}

func TestDiskInitRegistersSpaceOnGPT(t *testing.T) {
	// 挂载根 = 临时父目录;登记挂载点严格在根内（与创建链钉测同形状）。
	root := t.TempDir()
	mountPoint := filepath.Join(root, "tank-init")
	if err := os.MkdirAll(mountPoint, 0o755); err != nil {
		t.Fatal(err)
	}
	scans := initScans()
	init, f := newTestInit(t, scans, initResolver(), mountPoint)
	req := initReq()
	req.RegisterSpace = true
	req.Name = "tank"
	req.MountPoint = mountPoint
	out, err := init.Init(context.Background(), req)
	if err != nil {
		t.Fatalf("init+register: %v", err)
	}
	if len(f.part.labelCalls) != 1 || len(f.format.calls) != 1 {
		t.Fatalf("effects = label=%d format=%d", len(f.part.labelCalls), len(f.format.calls))
	}
	if out.Space == nil || out.Space.Name != "tank" || out.Space.Management != ManagementManaged {
		t.Fatalf("space = %+v", out.Space)
	}
	if out.Mount == nil || out.Mount.State != MountStateApplied {
		t.Fatalf("mount = %+v", out.Mount)
	}
	// 挂载记录的设备引用是跨重启稳定词形（不是分区内核名）,从本链现铸
	// 的分区名渲染（naslo-0cbx）。
	if out.Mount.Device != out.StableDeviceRef || !strings.HasPrefix(out.Mount.Device, gptStableRefPrefix) {
		t.Fatalf("mount device = %q, want the stable partition reference %q", out.Mount.Device, out.StableDeviceRef)
	}
	// 挂载腿效应:fstab.add 落账（替身挂载表已声明目标在挂载,mount.add
	// 按幂等语义跳过——SettleMount 的「已在挂载点」探针腿;与创建链同一
	// 领域面,不重复钉它的内部顺序）。
	if len(f.caller.actions) == 0 || f.caller.actions[len(f.caller.actions)-1] != "fstab.add" {
		t.Fatalf("mount leg actions = %v, want fstab.add settled", f.caller.actions)
	}
	// 台账重读:空间行真实存在（写后必观察）。
	got, err := GetSpace(context.Background(), init.db, out.Space.UID)
	if err != nil || got.Name != "tank" {
		t.Fatalf("space row: %+v err=%v", got, err)
	}
}

// TestDiskInitRegisterRefusesNestedMounts — naslo-7nt0 注册链竖切(登记腿):
// 请求根之下已有挂载点 → typed NESTED_MOUNTS,建表/建分区/格式化全部零调用
// (识别腿在一切效应之前),台账零行。§5.2「纳管前识别危险链接/嵌套挂载」
// 在初始化链的真实接线(旧仓 NX-0533:代码存在+单测绿 ≠ 生产路径经过它)。
func TestDiskInitRegisterRefusesNestedMounts(t *testing.T) {
	root := t.TempDir()
	mountPoint := filepath.Join(root, "tank")
	if err := os.MkdirAll(mountPoint, 0o755); err != nil {
		t.Fatal(err)
	}
	init, f := newTestInit(t, initScans(), initResolver(), mountPoint)
	init.nested = func(string) ([]string, error) {
		return []string{mountPoint + "/vol"}, nil
	}
	req := initReq()
	req.RegisterSpace = true
	req.Name = "tank"
	req.MountPoint = mountPoint
	if _, err := init.Init(context.Background(), req); !errs.Is(err, CodeNestedMounts) {
		t.Fatalf("err = %v, want typed NESTED_MOUNTS", err)
	}
	if len(f.part.labelCalls) != 0 || len(f.part.partCalls) != 0 || len(f.format.calls) != 0 {
		t.Fatalf("effects must not run on a nested-mount refusal: label=%d part=%d format=%d",
			len(f.part.labelCalls), len(f.part.partCalls), len(f.format.calls))
	}
	spaces, listErr := ListSpaces(context.Background(), init.db)
	if listErr != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows", spaces, listErr)
	}
}

func TestDiskInitRegisterRefusesOnUnresolvableStableRef(t *testing.T) {
	// 稳定引用解析不到（udev 词形缺席）:登记腿 typed 拒绝,台账零行。
	// 稳定引用悬空（udev 词形缺席 → fs.ErrNotExist）:登记腿按依赖缺席拒绝。
	resolver := funcResolver{func(ref string) (string, error) {
		if strings.HasPrefix(ref, gptStableRefPrefix) {
			return "", fs.ErrNotExist
		}
		return "8:16", nil
	}}
	root := t.TempDir()
	init, f := newTestInit(t, initScans(), resolver, filepath.Join(root, "seed"))
	req := initReq()
	req.RegisterSpace = true
	req.Name = "tank"
	req.MountPoint = filepath.Join(root, "tank")
	_, err := init.Init(context.Background(), req)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("err = %v, want DEPENDENCY_BLOCKED", err)
	}
	if len(f.part.labelCalls) != 1 || len(f.part.partCalls) != 1 || len(f.format.calls) != 1 {
		t.Fatalf("initialization effects must have run exactly once before the register refusal: %d/%d/%d",
			len(f.part.labelCalls), len(f.part.partCalls), len(f.format.calls))
	}
	spaces, listErr := ListSpaces(context.Background(), init.db)
	if listErr != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows", spaces, listErr)
	}
}

func TestDiskInitRegisterRefusesOnForeignStableRef(t *testing.T) {
	// 稳定引用解析到了别的身份:登记腿按引用指别处 typed 拒绝——登记一
	// 个指向别处的引用是制造漂移。
	resolver := funcResolver{func(ref string) (string, error) {
		if strings.HasPrefix(ref, gptStableRefPrefix) {
			// 宿主词形解析到了别的身份:登记腿按引用指别处 typed 拒绝。
			return "8:99", nil
		}
		return "8:16", nil
	}}
	root := t.TempDir()
	init, _ := newTestInit(t, initScans(), resolver, filepath.Join(root, "seed"))
	req := initReq()
	req.RegisterSpace = true
	req.Name = "tank"
	req.MountPoint = filepath.Join(root, "tank")
	_, err := init.Init(context.Background(), req)
	if !errs.Is(err, CodeDeviceIdentityMismatch) {
		t.Fatalf("err = %v, want DEVICE_IDENTITY_MISMATCH", err)
	}
	spaces, listErr := ListSpaces(context.Background(), init.db)
	if listErr != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows", spaces, listErr)
	}
}

func TestDiskInitSerialGateShared(t *testing.T) {
	gate := NewCreateSerialGate()
	init, f := newTestInit(t, initScans(), nil, t.TempDir(), gate)
	if init.SerialGate() != gate {
		t.Fatalf("initializer must carry the injected shared gate")
	}
	// 在飞占用 → OPERATION_IN_PROGRESS,效应零调用（零观察消费）。
	release, err := gate.Acquire([]string{"8:16"})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, err = init.Init(context.Background(), initReq())
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("err = %v, want OPERATION_IN_PROGRESS", err)
	}
	if len(f.part.labelCalls) != 0 {
		t.Fatalf("effects ran while the serial gate was held")
	}
	// 显式 nil 闸是部署错误（fail-closed,不静默回落私有闸）。
	_, err = NewDiskInitializer(mustOpenDB(t), &fakeScanSource{}, &fakePartitionEffect{},
		&fakePartitionFormat{}, initResolver(), &fakeInvalidator{},
		MountApplyOptions{FSTabPath: "/etc/fstab", Caller: &recordingCaller{}, Reader: fakeMountReader{}, Stale: &fakeInvalidator{}},
		nil)
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil gate err = %v, want INTERNAL", err)
	}
}

func TestDiskInitPostEffectObservationDiscipline(t *testing.T) {
	t.Run("post-format world that never confirms stays uncertain; the effect never retries", func(t *testing.T) {
		// 三笔观察全部不带新签名:确认谓词在 3 次有界重观察内不认账
		// → OBSERVATION_STALE;每个效应恰好一次(结果不明绝不盲重试)。
		scans := []*CommittedScan{
			gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"}),
			gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"}),
			gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"}),
		}
		init, f := newTestInit(t, scans, nil, t.TempDir())
		_, err := init.Init(context.Background(), initReq())
		if !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("err = %v, want OBSERVATION_STALE", err)
		}
		if len(f.part.labelCalls) != 1 || len(f.part.partCalls) != 1 || len(f.format.calls) != 1 {
			t.Fatalf("effect calls = label=%d part=%d format=%d; an uncertain observation never retries an effect",
				len(f.part.labelCalls), len(f.part.partCalls), len(f.format.calls))
		}
	})
	t.Run("post-partition observation older than the waterline refuses before formatting", func(t *testing.T) {
		// 水位线兜底:建分区后的观察若不晚于退休水位线,链在格式化效应
		// 之前拒绝（观察面不诚实的世界不得继续破坏性链条）。
		staleScan := gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"})
		staleScan.CollectedAt = time.Now().Add(-time.Hour)
		scans := []*CommittedScan{
			gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"}),
			staleScan,
		}
		init, f := newTestInit(t, scans, nil, t.TempDir())
		init.stale = &fakeInvalidator{watermark: time.Now()}
		_, err := init.Init(context.Background(), initReq())
		if !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("err = %v, want OBSERVATION_STALE", err)
		}
		if len(f.format.calls) != 0 {
			t.Fatalf("format ran on a stale post-partition world")
		}
		if len(f.part.labelCalls) != 1 || len(f.part.partCalls) != 1 {
			t.Fatalf("partition effects must have run exactly once: %d/%d", len(f.part.labelCalls), len(f.part.partCalls))
		}
	})
	t.Run("partition effect failure stops the chain and leaves zero ledger rows", func(t *testing.T) {
		partErr := errors.New("parted: observed failure")
		scans := []*CommittedScan{gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"})}
		init, f := newTestInit(t, scans, nil, t.TempDir())
		f.part.partErr = partErr
		_, err := init.Init(context.Background(), initReq())
		if !errors.Is(err, partErr) {
			t.Fatalf("err = %v, want the effect failure verbatim", err)
		}
		if len(f.format.calls) != 0 {
			t.Fatalf("format ran after a failed partition effect")
		}
		spaces, listErr := ListSpaces(context.Background(), init.db)
		if listErr != nil || len(spaces) != 0 {
			t.Fatalf("spaces = %+v, want zero rows", spaces)
		}
	})
}
