package storage

// partition_closure_test.go — naslo-gf3e 验收钉测:破坏性闸对「分区锚定
// 绑定与挂载记录」的结构性盲区(先红后修,红输出逐字存档于 issue)。
//
// 根因:CommittedScan.Judged 只含顶层候选(disk/holder,type=part 永不入
// 列),破坏性闸闭包与销毁/迁移证据集只遍历 Judged → 分区键/分区 FsUUID
// 结构性不可见;disk-init 登记的绑定 FsUUID 与挂载记录(by-partlabel →
// 分区 major:minor)都坐在分区上。
//
//   ① 在册 init 空间 + 分区 fstype 为空的 COMPLETE 扫描提交 create-disk:
//      引用腿必须经分区闭包命中挂载记录(DEVICE_REFERENCED),格式化效应
//      零调用——现状腿全空,链会走进格式化效应。
//   ② disk-init 登记后的 DestroyPrecheck 对分区上的绑定文件系统必须
//      VERIFIED(销毁目标=整盘)——现状证据集只含顶层盘行,恒 NOT_FOUND。
//   ③ 停止管理出口(api/装配侧)在 internal/api/storage_test.go。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

// lostFstypeScan 造「udev 传播窗内的 COMPLETE 扫描」:分区节点 8:17 在场
// (拓扑是 COMPLETE 的事实),但 fstype/UUID 列为空;内核挂载已退场——在册
// 空间此刻只被 NAS 台账行(绑定 + 挂载记录)锚着。整盘行因此无任何签名/
// 占用证据 → 判定 ELIGIBLE(分区表本身不产生排除证据,devicecandidate.go
// 既有边界)。
func lostFstypeScan() *CommittedScan {
	return gateScan(DeviceCoverageComplete, []ObservedDevice{
		blankTank(),
		{MajorMinor: "8:17", Name: "sdb1", ParentMajorMinor: "8:16",
			DeviceType: "part", SizeBytes: (1 << 40) - 1024*1024},
	}, nil, []string{"254:1"})
}

// ① 域钉测:引用腿必须覆盖分区闭包——挂载记录坐在分区上(by-partlabel
// 解析到分区 major:minor),整盘 FORMAT 必须以 DEVICE_REFERENCED 拒绝、
// 格式化效应零调用、台账零行。
func TestCreateDiskRefusesRegisteredInitSpaceWhenPartitionFstypeLost(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	mountPoint := t.TempDir()
	space := mustCreateSpace(t, db, "tank")
	if _, err := AdoptSpace(ctx, db, space.UID, space.EntityVersion, BindingSpec{
		Provider: ProviderSingleDisk, FsUUID: "part-fs-uuid", Path: mountPoint,
	}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	if _, err := RecordMount(ctx, db, RecordMountSpec{
		SpaceID: space.UID, Device: GPTStableDeviceRef("naslo-cafe0cbxcafe0cbx"), MountPoint: mountPoint, FSType: "ext4",
	}); err != nil {
		t.Fatalf("seed mount record: %v", err)
	}

	creator, _, format, _, _ := newTestCreatorOnDB(t, db, lostFstypeScan(), mountPoint,
		&fakeRefResolver{keys: map[string]string{
			testDeviceRef: "8:16",
			GPTStableDeviceRef("naslo-cafe0cbxcafe0cbx"): "8:17",
		}})

	_, err := creator.Create(ctx, createReq(mountPoint))
	if !errs.Is(err, CodeDeviceReferenced) {
		t.Fatalf("err = %v, want DEVICE_REFERENCED: the active mount record on the partition must hit the disk closure", err)
	}
	if len(format.calls) != 0 {
		t.Fatalf("format effect must never fire on a referenced disk: %+v", format.calls)
	}
	spaces, listErr := ListSpaces(ctx, db)
	if listErr != nil || len(spaces) != 1 {
		t.Fatalf("spaces = %+v err=%v, want only the pre-existing row", spaces, listErr)
	}
}

// ① 的闸级结构钉:闭包消费分区行后,挂载记录/绑定 FsUUID/导入记录三类
// 引用对「坐在分区上」的事实全部命中;分区 fstype 丢失时挂载记录腿仍独立
// 成立(键匹配不依赖签名)。
func TestGateClosureSeesPartitionRows(t *testing.T) {
	disk := blankTank()
	partition := ObservedDevice{MajorMinor: "8:17", Name: "sdb1", ParentMajorMinor: "8:16",
		DeviceType: "part", SizeBytes: (1 << 40) - 1024*1024}
	// udev 窗内:分区 fstype 为空;闭包键仍必须含分区。
	lost := gateScan(DeviceCoverageComplete, []ObservedDevice{disk, partition}, nil, []string{"254:1"})
	exp := DeviceExpectation{MajorMinor: "8:16", DeviceRef: testDeviceRef,
		WWN: "W-16", Serial: "S-16", SizeBytes: 1 << 40, Blank: true}

	t.Run("mount record on the partition hits even with fstype lost", func(t *testing.T) {
		refs := emptyRefs()
		refs.Mounts = []MountRecord{{UID: "mnt-1", SpaceID: "spc-1", Device: GPTStableDeviceRef("naslo-cafe0cbxcafe0cbx"), State: MountStateApplied}}
		refs.ResolvedRefKeys[testDeviceRef] = "8:16"
		refs.ResolvedRefKeys[GPTStableDeviceRef("naslo-cafe0cbxcafe0cbx")] = "8:17"
		v, err := CheckDestructiveTargetVerdict(gateIn(GateFormat, exp, lost, refs))
		if !errs.Is(err, CodeDeviceReferenced) {
			t.Fatalf("err = %v, want DEVICE_REFERENCED", err)
		}
		if len(v.Hits) != 1 || v.Hits[0].Kind != RefKindMountRecord || v.Hits[0].UID != "mnt-1" {
			t.Fatalf("hits = %+v, want one mount-record hit mnt-1", v.Hits)
		}
	})

	t.Run("binding fs uuid on the partition hits", func(t *testing.T) {
		seen := gateScan(DeviceCoverageComplete, []ObservedDevice{disk,
			ObservedDevice{MajorMinor: "8:17", Name: "sdb1", ParentMajorMinor: "8:16",
				DeviceType: "part", SizeBytes: (1 << 40) - 1024*1024, Fstype: "ext4", UUID: "part-fs-uuid"},
		}, nil, []string{"254:1"})
		refs := emptyRefs()
		refs.ResolvedRefKeys[testDeviceRef] = "8:16"
		refs.Bindings = []Binding{{UID: "sbnd-1", SpaceUID: "spc-1", FsUUID: "part-fs-uuid"}}
		// Blank=false(重格式化类动词):签名状态腿不拦,引用腿独立可达——
		// 绑定 FsUUID 坐在分区上,闭包 UUID 集必须含它。
		reformat := exp
		reformat.Blank = false
		if _, err := CheckDestructiveTargetVerdict(gateIn(GateFormat, reformat, seen, refs)); !errs.Is(err, CodeDeviceReferenced) {
			t.Fatalf("err = %v, want DEVICE_REFERENCED (binding uuid sits on the partition)", err)
		}
	})

	t.Run("import record keyed by the partition hits", func(t *testing.T) {
		refs := emptyRefs()
		refs.ResolvedRefKeys[testDeviceRef] = "8:16"
		refs.Imports = []ImportRecord{{UID: "impr-1", SpaceUID: "spc-1", Device: "8:17", Inode: 2}}
		if _, err := CheckDestructiveTargetVerdict(gateIn(GateFormat, exp, lost, refs)); !errs.Is(err, CodeDeviceReferenced) {
			t.Fatalf("err = %v, want DEVICE_REFERENCED (import record on the partition)", err)
		}
	})
}

// ② 域钉测:disk-init 登记后,销毁预检对分区上的绑定文件系统 VERIFIED。
// 整盘承担身份闸;擦除/卸载成员必须仍指向实际承载绑定 UUID 的分区。
func TestDestroyPrecheckVerifiedForInitRegisteredSpace(t *testing.T) {
	db := mustOpenDB(t)
	root := t.TempDir()
	mountPoint := filepath.Join(root, "tank-init")
	if err := os.MkdirAll(mountPoint, 0o755); err != nil {
		t.Fatal(err)
	}
	init, _ := newTestInitOnDB(t, db, initScans(), initResolver(), mountPoint)
	req := initReq()
	req.RegisterSpace = true
	req.Name = "tank"
	req.MountPoint = mountPoint
	out, err := init.Init(context.Background(), req)
	if err != nil {
		t.Fatalf("init+register: %v", err)
	}
	if out.Space == nil {
		t.Fatalf("init did not register a space")
	}

	// 登记后的世界:分区 8:17 携带 ext4/part-fs-uuid 并挂在产品路径;
	// 整盘行只带硬件身份与分区占用(IN_USE)。
	world := gateScan(DeviceCoverageComplete, []ObservedDevice{
		blankTank(),
		{MajorMinor: "8:17", Name: "sdb1", ParentMajorMinor: "8:16", DeviceType: "part",
			SizeBytes: (1 << 40) - 1024*1024, Fstype: "ext4", UUID: "part-fs-uuid"},
	}, []ObservedDeviceMount{{Device: "8:17", MountPoint: mountPoint, Fstype: "ext4"}}, []string{"254:1"})

	pre, err := NewDestroyPrechecker(db, &fakeScanSource{scans: []*CommittedScan{world}},
		initResolver(), testForeignSource{})
	if err != nil {
		t.Fatalf("assemble prechecker: %v", err)
	}
	pc, err := pre.Precheck(context.Background(), out.Space.UID)
	if err != nil {
		t.Fatalf("precheck = %v, want VERIFIED: the bound filesystem lives on the initialized partition", err)
	}
	if pc.Identity.Decision != IdentityVerified {
		t.Fatalf("identity = %s, want VERIFIED", pc.Identity.Decision)
	}
	if pc.Device.MajorMinor != "8:16" {
		t.Fatalf("device = %s, want the whole disk 8:16 (the identity gate target)", pc.Device.MajorMinor)
	}
	if pc.Judgement != DeviceInUse {
		t.Fatalf("judgement = %s, want IN_USE", pc.Judgement)
	}
	if len(pc.Members) != 1 || pc.Members[0].MajorMinor != "8:17" || pc.Members[0].UUID != "part-fs-uuid" {
		t.Fatalf("members = %+v, want the filesystem-bearing partition 8:17", pc.Members)
	}
}

// 完整销毁链必须把 FsUUID 复证、效应和效应后缺席确认都锚在同一分区行。
// 旧行为把整盘 8:16 当成擦除成员,helper 因其没有 part-fs-uuid 在卸载腿
// 之后拒绝盲擦除。
func TestDestroyPartitionAnchoredSpaceWipesFilesystemDevice(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	mountPoint := t.TempDir()
	space := mustCreateSpace(t, db, "tank-init")
	if _, err := AdoptSpace(ctx, db, space.UID, space.EntityVersion, BindingSpec{
		Provider: ProviderSingleDisk, FsUUID: "part-fs-uuid", WWN: "W-16", Serial: "S-16", Path: mountPoint,
	}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	if _, err := RecordMount(ctx, db, RecordMountSpec{
		SpaceID: space.UID, Device: testDeviceRef, MountPoint: mountPoint, FSType: "ext4",
	}); err != nil {
		t.Fatalf("seed pending mount: %v", err)
	}

	disk := blankTank()
	partition := ObservedDevice{
		MajorMinor: "8:17", Name: "sdb1", ParentMajorMinor: "8:16", DeviceType: "part",
		SizeBytes: (1 << 40) - 1024*1024, Fstype: "ext4", UUID: "part-fs-uuid",
	}
	mounted := []ObservedDeviceMount{{Device: "8:17", MountPoint: mountPoint, Fstype: "ext4"}}
	world := gateScan(DeviceCoverageComplete, []ObservedDevice{disk, partition}, mounted, []string{"254:1"})
	blankPartition := partition
	blankPartition.Fstype = ""
	blankPartition.UUID = ""
	after := gateScan(DeviceCoverageComplete, []ObservedDevice{disk, blankPartition}, nil, []string{"254:1"})
	d, _, destroy, _, _ := newTestDestroyer(t, db, testForeignSource{}, world, world, after)
	destroy.receipt.DeviceRef = "/dev/block/8:17"

	plan, err := d.Preview(ctx, space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	out, err := d.Destroy(ctx, DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if destroy.calls != 1 || len(destroy.requests) != 1 {
		t.Fatalf("wipe calls = %d requests=%+v, want exactly one filesystem-device wipe", destroy.calls, destroy.requests)
	}
	req := destroy.requests[0]
	if req.MajorMinor != "8:17" || req.FSUUID != "part-fs-uuid" || req.SizeBytes != partition.SizeBytes {
		t.Fatalf("wipe request = %+v, want partition identity and size", req)
	}
	if out.ClearedFSUUID != "part-fs-uuid" || out.Device.MajorMinor != "8:16" {
		t.Fatalf("outcome cleared=%q device=%+v, want partition UUID cleared under whole-disk identity gate", out.ClearedFSUUID, out.Device)
	}
}
