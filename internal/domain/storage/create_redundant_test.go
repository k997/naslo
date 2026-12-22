package storage_test

// 冗余空间创建链的域级竖切(naslo-d3z.3):逐成员四拒腿闸 → 聚合效应
// (恰好一次)→ 收据核算(成员全覆盖)→ [块设备后端:上层格式化] →
// 写后必观察 → 空间+绑定+挂载结算。零真盘:设备图/挂载表/fstab/helper
// 命令面/聚合效应全部注入替身(替身家族复用 create_disk_vertical_test.go;
// 真实 mdadm/LVM/Btrfs 动作归 tests/vm 腿)。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

const (
	rdRefA   = "/dev/disk/by-id/wwn-W-16"
	rdRefB   = "/dev/disk/by-id/wwn-W-32"
	rdRefM   = "/dev/md0"
	rdByUUID = "/dev/disk/by-uuid/bfs-uuid"
)

// vtRedundantEffect 是聚合效应替身(记录调用,回放固定收据)。
type vtRedundantEffect struct {
	calls    int
	requests []storage.RedundantEffectRequest
	Receipt  storage.RedundantCreateReceipt
	Err      error
}

func (f *vtRedundantEffect) CreateRedundant(_ context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	f.calls++
	f.requests = append(f.requests, req)
	if f.Err != nil {
		return storage.RedundantCreateReceipt{}, f.Err
	}
	return f.Receipt, nil
}

// rdHarness 是创建链的全替身组。
type rdHarness struct {
	db     *sqlite.DB
	scans  *vtScanSource
	effect *vtRedundantEffect
	format *vtFormat
	caller *vtCaller
}

// rdAssemble 组装创建器(替换身注入;creator 已挂好全部端口)。可变参
// nested 注入嵌套挂载观察替身(缺省恒空观察;含嵌套挂载的注册链竖切用)。
func rdAssemble(t *testing.T, scans []*storage.CommittedScan, receipt storage.RedundantCreateReceipt,
	formatReceipt storage.FormatReceipt, refKeys map[string]string, mountPoint, mountinfo string,
	nested ...storage.NestedMountScanner) (
	*storage.RedundantSpaceCreator, rdHarness) {
	t.Helper()
	db := vtDB(t)
	effect := &vtRedundantEffect{Receipt: receipt}
	format := &vtFormat{Receipt: formatReceipt}
	caller := &vtCaller{}
	scanner := storage.NestedMountScanner(vtNoNestedMounts)
	if len(nested) > 0 {
		scanner = nested[0]
	}
	creator, err := storage.NewRedundantSpaceCreator(db, &vtScanSource{scans: scans}, effect, format,
		vtRefs{keys: refKeys},
		&vtInvalidator{}, // ScanInvalidator(naslo-0vl):回放式替身,零值水位线;缝的生产语义由 create_redundant_posteffect_test.go 的真协调器竖切钉死
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader:    vtMountTable{content: mountinfo},
			// naslo-fe1p:创建面挂载点钉根——竖切仍以真实临时目录作挂载点,
			// 把挂载根注入为其父目录(挂载点严格在根内,真实 os.Stat 腿不变)。
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(refKeys),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
			Caller:             caller,
			Stale:              &vtInvalidator{},
		},
		scanner)
	if err != nil {
		t.Fatalf("assemble redundant creator: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return creator, rdHarness{db: db, scans: &vtScanSource{scans: scans},
		effect: effect, format: format, caller: caller}
}

func rdMountinfo(mountPoint, majmin, fstype string) string {
	return "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
		"24 1 " + majmin + " / " + mountPoint + " rw - " + fstype + " md rw\n"
}

func rdMembers() []storage.RedundantMemberSpec {
	return []storage.RedundantMemberSpec{
		{MajorMinor: "8:16", DeviceRef: rdRefA, ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 500 << 20},
		{MajorMinor: "8:32", DeviceRef: rdRefB, ExpectedWWN: "W-32", ExpectedSerial: "S-32", ExpectedSizeBytes: 400 << 20},
	}
}

func rdBlankScan() *storage.CommittedScan {
	return vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
		vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "", 400<<20),
	}, nil, []string{"254:1"})
}

// TestRedundantCreatorConstructionFailsClosed:端口缺一即拒(纪律 7)——
// 含 naslo-0vl 新增的 ScanInvalidator:没有效应后重观察缝的冗余链,写后
// 必观察可能复用效应前观察,构造期即拒绝。
func TestRedundantCreatorConstructionFailsClosed(t *testing.T) {
	mountPoint := t.TempDir()
	opts := storage.MountApplyOptions{
		FSTabPath:   "/etc/fstab",
		Reader:      vtMountTable{content: rdMountinfo(mountPoint, "9:0", "ext4")},
		LstatDevice: vtLstat(map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"}),
		StatTarget:  os.Stat,
		ReadFstab:   vtFstab(""),
		Caller:      &vtCaller{},
		Stale:       &vtInvalidator{},
	}
	negatives := []struct {
		name string
		new  func() (*storage.RedundantSpaceCreator, error)
	}{
		{"nil db", func() (*storage.RedundantSpaceCreator, error) {
			return storage.NewRedundantSpaceCreator(nil, &vtScanSource{}, &vtRedundantEffect{},
				&vtFormat{}, vtRefs{}, &vtInvalidator{}, opts, vtNoNestedMounts)
		}},
		{"nil scans", func() (*storage.RedundantSpaceCreator, error) {
			return storage.NewRedundantSpaceCreator(vtDB(t), nil, &vtRedundantEffect{},
				&vtFormat{}, vtRefs{}, &vtInvalidator{}, opts, vtNoNestedMounts)
		}},
		{"nil effect", func() (*storage.RedundantSpaceCreator, error) {
			return storage.NewRedundantSpaceCreator(vtDB(t), &vtScanSource{}, nil,
				&vtFormat{}, vtRefs{}, &vtInvalidator{}, opts, vtNoNestedMounts)
		}},
		{"nil refs", func() (*storage.RedundantSpaceCreator, error) {
			return storage.NewRedundantSpaceCreator(vtDB(t), &vtScanSource{}, &vtRedundantEffect{},
				&vtFormat{}, nil, &vtInvalidator{}, opts, vtNoNestedMounts)
		}},
		{"nil scan invalidator", func() (*storage.RedundantSpaceCreator, error) {
			return storage.NewRedundantSpaceCreator(vtDB(t), &vtScanSource{}, &vtRedundantEffect{},
				&vtFormat{}, vtRefs{}, nil, opts, vtNoNestedMounts)
		}},
		{"nil nested mount scanner", func() (*storage.RedundantSpaceCreator, error) {
			return storage.NewRedundantSpaceCreator(vtDB(t), &vtScanSource{}, &vtRedundantEffect{},
				&vtFormat{}, vtRefs{}, &vtInvalidator{}, opts, nil)
		}},
	}
	for _, c := range negatives {
		if _, err := c.new(); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("%s: err = %v, want a typed INTERNAL construction refusal", c.name, err)
		}
	}
	// 挂载选项缺退休缝(naslo-26k):挂载效应改变 mountinfo——设备扫描的
	// 两主源之一,缺退休缝的结算腿会留下「效应前」的 COMPLETE 冒充新鲜;
	// SCHEMA_INVALID 构造期拒绝(与 Caller/Reader 端口同规)。
	bad := opts
	bad.Stale = nil
	if _, err := storage.NewRedundantSpaceCreator(vtDB(t), &vtScanSource{}, &vtRedundantEffect{},
		&vtFormat{}, vtRefs{}, &vtInvalidator{}, bad, vtNoNestedMounts); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("mount opts without scan invalidator: err = %v, want a typed SCHEMA_INVALID refusal", err)
	}
}

// TestRedundantCreateRefusesNestedMounts — naslo-7nt0 注册链竖切:请求根
// 之下已有挂载点(嵌套挂载观察替身如实回报)→ typed NESTED_MOUNTS,聚合
// 效应零调用,台账零行。§5.2「纳管前识别危险链接/嵌套挂载」在冗余链的
// 真实接线(旧仓 NX-0533:代码存在+单测绿 ≠ 生产路径经过它)。
func TestRedundantCreateRefusesNestedMounts(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	after := vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
		vtDisk("8:16", "sdb", "", "W-16", "S-16", "linux_raid_member", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "linux_raid_member", 400<<20),
		{MajorMinor: "9:0", Name: "md0", DeviceType: "raid1", ParentMajorMinor: "8:16",
			SizeBytes: 400 << 20, UUID: "fresh-fs", Fstype: "ext4"},
	}, nil, []string{"254:1"})
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{rdBlankScan(), after},
		storage.RedundantCreateReceipt{
			Backend: storage.BackendMDADM, Layout: storage.LayoutMDADMRAID1,
			BackendIdentity: "4da886f9:7b153b10:161612e9:d8c0f6eb",
			DeviceRef:       rdRefM,
			Members:         []string{rdRefA, rdRefB},
		},
		storage.FormatReceipt{DeviceRef: rdRefM, FSType: "ext4", FSUUID: "fresh-fs"},
		map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"},
		mountPoint, rdMountinfo(mountPoint, "9:0", "ext4"),
		func(root string) ([]string, error) { return []string{root + "/vol"}, nil })

	_, err := creator.Create(ctx, storage.CreateRedundantSpaceRequest{
		Name:       "tank",
		Layout:     storage.LayoutMDADMRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint,
		FSType:     "ext4",
	})
	if !errs.Is(err, storage.CodeNestedMounts) {
		t.Fatalf("err = %v, want typed NESTED_MOUNTS", err)
	}
	if h.effect.calls != 0 || h.format.calls != 0 {
		t.Fatalf("effects must not run on a refused create: aggregate=%d format=%d", h.effect.calls, h.format.calls)
	}
	spaces, listErr := storage.ListSpaces(ctx, h.db)
	if listErr != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows (拒绝即不写)", spaces, listErr)
	}
}

func TestRedundantMDADMVerticalChain(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	// 效应后观察的产线真形(纪律 9,tests/vm/build/mdadm-vertical-
	// 20261007-172815.log 逐字):成员盘 TYPE=disk 携带 linux_raid_member,
	// 聚合器 md0 的 lsblk TYPE 是级别拼写 "raid1"(不是 "disk",也不是旧
	// 拼写 "md")并携带上层 FS 身份——聚合计数是 lsblk 树里的 child。
	// naslo-hsw 的效应后核验按台账行解析聚合设备;候选过滤器排除聚合器
	// 的缺陷曾让本链在生产必然 OBSERVATION_STALE(单元 fabric 误把 md0
	// 造作 disk 而被掩盖)——本 fabric 以产线真形钉死修复。
	after := vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
		vtDisk("8:16", "sdb", "", "W-16", "S-16", "linux_raid_member", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "linux_raid_member", 400<<20),
		{MajorMinor: "9:0", Name: "md0", DeviceType: "raid1", ParentMajorMinor: "8:16",
			SizeBytes: 400 << 20, UUID: "fresh-fs", Fstype: "ext4"},
	}, nil, []string{"254:1"})
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{rdBlankScan(), after},
		storage.RedundantCreateReceipt{
			Backend: storage.BackendMDADM, Layout: storage.LayoutMDADMRAID1,
			BackendIdentity: "4da886f9:7b153b10:161612e9:d8c0f6eb",
			DeviceRef:       rdRefM,
			Members:         []string{rdRefA, rdRefB},
		},
		storage.FormatReceipt{DeviceRef: rdRefM, FSType: "ext4", FSUUID: "fresh-fs"},
		map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"},
		mountPoint, rdMountinfo(mountPoint, "9:0", "ext4"))

	out, err := creator.Create(ctx, storage.CreateRedundantSpaceRequest{
		Name:       "tank",
		Layout:     storage.LayoutMDADMRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint,
		FSType:     "ext4",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if h.effect.calls != 1 {
		t.Fatalf("aggregate effect must run exactly once, ran %d", h.effect.calls)
	}
	if h.format.calls != 1 || h.format.Receipt.DeviceRef != rdRefM {
		t.Fatalf("assembled-device format = %d calls", h.format.calls)
	}
	if out.Space.Management != storage.ManagementManaged {
		t.Fatalf("space = %+v", out.Space)
	}
	binding, err := storage.GetBinding(ctx, h.db, out.Space.UID)
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	if binding.Provider != storage.BackendMDADM || binding.FsUUID != "fresh-fs" {
		t.Fatalf("binding = %+v", binding)
	}
	if out.Mount.State != storage.MountStateApplied {
		t.Fatalf("mount = %+v", out.Mount)
	}
	if out.Receipt.BackendIdentity == "" || len(out.Receipt.Members) != 2 {
		t.Fatalf("receipt = %+v", out.Receipt)
	}
	// 成员引用按请求序进入效应请求(执行面按方案序执行)。
	req := h.effect.requests[0]
	if len(req.Members) != 2 || req.Members[0] != rdRefA || req.Members[1] != rdRefB {
		t.Fatalf("effect request = %+v", req)
	}
}

// naslo-fe1p 红测:冗余链效应前的词形拒绝腿——穿越名与根外挂载点都
// 必须在任何观察消费/聚合效应之前 typed SCHEMA_INVALID(聚合与格式化
// 效应零调用、台账零行;API 直调不得绕过前端 ar8u 的 UI 面)。
func TestRedundantCreateRejectsTraversalNameAndOutsideRootMount(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{rdBlankScan()},
		storage.RedundantCreateReceipt{
			Backend: storage.BackendMDADM, Layout: storage.LayoutMDADMRAID1,
			BackendIdentity: "4da886f9:7b153b10:161612e9:d8c0f6eb",
			DeviceRef:       rdRefM,
			Members:         []string{rdRefA, rdRefB},
		},
		storage.FormatReceipt{DeviceRef: rdRefM, FSType: "ext4", FSUUID: "fresh-fs"},
		map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"},
		mountPoint, rdMountinfo(mountPoint, "9:0", "ext4"))

	traversal := storage.CreateRedundantSpaceRequest{
		Name:       "../foo",
		Layout:     storage.LayoutMDADMRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint,
		FSType:     "ext4",
	}
	if _, err := creator.Create(ctx, traversal); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("traversal name err = %v, want SCHEMA_INVALID", err)
	}
	if h.effect.calls != 0 || h.format.calls != 0 {
		t.Fatalf("effects must not run on a word-shape refusal (aggregate=%d format=%d)",
			h.effect.calls, h.format.calls)
	}
	spaces, err := storage.ListSpaces(ctx, h.db)
	if err != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows (拒绝即不写)", spaces, err)
	}

	escape := traversal
	escape.Name = "tank"
	escape.MountPoint = "/srv/spaces/../escape"
	if _, err := creator.Create(ctx, escape); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("outside-root mount point err = %v, want SCHEMA_INVALID", err)
	}
	if h.effect.calls != 0 || h.format.calls != 0 {
		t.Fatalf("effects must not run on an outside-root refusal (aggregate=%d format=%d)",
			h.effect.calls, h.format.calls)
	}
}

// naslo-h4uv 红测:成员表查重——重复 major:minor 在词形校验段 typed
// SCHEMA_INVALID 拒绝。修前缺陷:重复行凑满 RAID1 最小成员数
// (ValidateRedundantLayout 按 len 计数),串行闸键去重后逐成员闸对同盘
// 两次放行,请求一路走到聚合效应——生产里由后端 stderr 退化成
// DEPENDENCY_BLOCKED 伪因,违反「确定性约束失败直接报错」的词形纪律。
// 拒绝零效应、台账零行。
func TestRedundantCreateRejectsDuplicateMembers(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{rdBlankScan()},
		storage.RedundantCreateReceipt{
			Backend: storage.BackendMDADM, Layout: storage.LayoutMDADMRAID1,
			BackendIdentity: "4da886f9:7b153b10:161612e9:d8c0f6eb",
			DeviceRef:       rdRefM,
			Members:         []string{rdRefA},
		},
		storage.FormatReceipt{DeviceRef: rdRefM, FSType: "ext4", FSUUID: "fresh-fs"},
		map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"},
		mountPoint, rdMountinfo(mountPoint, "9:0", "ext4"))

	duplicated := []storage.RedundantMemberSpec{
		{MajorMinor: "8:16", DeviceRef: rdRefA, ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 500 << 20},
		{MajorMinor: "8:16", DeviceRef: rdRefA, ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 500 << 20},
	}
	_, err := creator.Create(ctx, storage.CreateRedundantSpaceRequest{
		Name: "dup", Layout: storage.LayoutMDADMRAID1, Members: duplicated,
		MountPoint: mountPoint, FSType: "ext4",
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("duplicate members err = %v, want typed SCHEMA_INVALID at the word-shape leg", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["majorMinor"] != "8:16" {
		t.Fatalf("refusal must name the duplicated device key, got %+v", e)
	}
	if h.effect.calls != 0 || h.format.calls != 0 {
		t.Fatalf("effects must not run on a duplicate-member refusal (aggregate=%d format=%d)",
			h.effect.calls, h.format.calls)
	}
	spaces, err := storage.ListSpaces(ctx, h.db)
	if err != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows (拒绝即不写)", spaces, err)
	}
}

func TestRedundantBtrfsChainNoSecondFormat(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	// Btrfs 多设备的实测形态(2026-10-06 宿主):每个成员带 fstype=btrfs +
	// 同一 FS uuid。
	after := vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
		vtDisk("8:16", "sdb", "bfs-uuid", "W-16", "S-16", "btrfs", 500<<20),
		vtDisk("8:32", "sdc", "bfs-uuid", "W-32", "S-32", "btrfs", 400<<20),
	}, nil, []string{"254:1"})
	keys := map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdByUUID: "8:16"}
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{rdBlankScan(), after},
		storage.RedundantCreateReceipt{
			Backend: storage.BackendBtrfs, Layout: storage.LayoutBtrfsRAID1,
			BackendIdentity: "bfs-uuid", DeviceRef: rdByUUID,
			Members: []string{rdRefA, rdRefB},
		},
		storage.FormatReceipt{}, // btrfs:mkfs 即格式化,无第二效应
		keys, mountPoint, rdMountinfo(mountPoint, "8:16", "btrfs"))
	out, err := creator.Create(ctx, storage.CreateRedundantSpaceRequest{
		Name:       "btank",
		Layout:     storage.LayoutBtrfsRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if h.format.calls != 0 {
		t.Fatalf("btrfs must not run a second format effect: %d", h.format.calls)
	}
	binding, err := storage.GetBinding(ctx, h.db, out.Space.UID)
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	if binding.Provider != storage.BackendBtrfs || binding.FsUUID != "bfs-uuid" {
		t.Fatalf("binding = %+v", binding)
	}
	if out.Mount.FSType != "btrfs" {
		t.Fatalf("mount fs type = %q", out.Mount.FSType)
	}
}

func TestRedundantBtrfsRejectsFSTypeField(t *testing.T) {
	mountPoint := t.TempDir()
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{rdBlankScan()},
		storage.RedundantCreateReceipt{Backend: storage.BackendBtrfs},
		storage.FormatReceipt{},
		map[string]string{rdRefA: "8:16", rdRefB: "8:32"},
		mountPoint, rdMountinfo(mountPoint, "8:16", "btrfs"))
	_, err := creator.Create(context.Background(), storage.CreateRedundantSpaceRequest{
		Name:       "btank",
		Layout:     storage.LayoutBtrfsRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint,
		FSType:     "ext4", // btrfs 词形级拒绝:mkfs 即格式化
	})
	if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("btrfs + fsType must be SCHEMA_INVALID before any effect: %v", err)
	}
	if h.effect.calls != 0 {
		t.Fatalf("word-form refusal must precede the effect: %d", h.effect.calls)
	}
}

func TestRedundantMemberGateRefusalIsZeroEffect(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	// 成员 B 已挂载:闸的用途腿对它拒绝——整链零效应、零台账。
	scan := vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
		vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "", 400<<20),
	}, []storage.ObservedDeviceMount{{Device: "8:32", MountPoint: "/mnt/keep"}}, []string{"254:1"})
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{scan},
		storage.RedundantCreateReceipt{Backend: storage.BackendMDADM,
			Layout: storage.LayoutMDADMRAID1, BackendIdentity: "x", DeviceRef: rdRefM,
			Members: []string{rdRefA, rdRefB}},
		storage.FormatReceipt{FSUUID: "y"},
		map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"},
		mountPoint, rdMountinfo(mountPoint, "9:0", "ext4"))
	_, err := creator.Create(ctx, storage.CreateRedundantSpaceRequest{
		Name:       "tank",
		Layout:     storage.LayoutMDADMRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint,
		FSType:     "ext4",
	})
	if err == nil {
		t.Fatal("mounted member must refuse the chain")
	}
	if h.effect.calls != 0 {
		t.Fatalf("gate refusal must leave the effect uncalled, ran %d", h.effect.calls)
	}
	spaces, err := storage.ListSpaces(ctx, h.db)
	if err != nil {
		t.Fatalf("list spaces: %v", err)
	}
	if len(spaces) != 0 {
		t.Fatalf("gate refusal must leave zero ledger rows: %+v", spaces)
	}
}

// 2026-10-21 设备分类裁决:高级类成员无请求级授权 = typed 428 零效应
// (ADVANCED_DEVICE_AUTHORIZATION_REQUIRED 先于聚合效应与格式化;授权随
// 请求字段携带后放行)。
func TestRedundantCreatorRefusesAdvancedMemberWithoutAuthorization(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	advanced := vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 500<<20)
	advanced.Transport = "usb"
	advanced.DeviceClass = storage.DeviceClassAdvanced
	scan := vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
		advanced,
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "", 400<<20),
	}, nil, []string{"254:1"})
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{scan},
		storage.RedundantCreateReceipt{Backend: storage.BackendMDADM,
			Layout: storage.LayoutMDADMRAID1, BackendIdentity: "x", DeviceRef: rdRefM,
			Members: []string{rdRefA, rdRefB}},
		storage.FormatReceipt{FSUUID: "y"},
		map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"},
		mountPoint, rdMountinfo(mountPoint, "9:0", "ext4"))
	_, err := creator.Create(ctx, storage.CreateRedundantSpaceRequest{
		Name: "tank", Layout: storage.LayoutMDADMRAID1, Members: rdMembers(),
		MountPoint: mountPoint, FSType: "ext4",
	})
	var typed *errs.Error
	if !errs.Is(err, errs.CodePreconditionRequired) || !errors.As(err, &typed) ||
		typed.Details["reason"] != storage.ReasonGateAdvancedAuthorizationRequired {
		t.Fatalf("create err = %v, want PRECONDITION_REQUIRED with %s", err, storage.ReasonGateAdvancedAuthorizationRequired)
	}
	if h.effect.calls != 0 || h.format.calls != 0 {
		t.Fatalf("unauthorized member reached effects: aggregate=%d format=%d", h.effect.calls, h.format.calls)
	}
	spaces, err := storage.ListSpaces(ctx, h.db)
	if err != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows", spaces, err)
	}
	// 授权放行路径由闸级钉测(TestGateFormatRefusesAdvancedDeviceWithout-
	// Authorization 的 authorized 半边)与全部既有 happy-path(零值授权的
	// 标准类链路)共同覆盖,本 harness 不再重复效应后链。
}

func TestRedundantReceiptMissingMemberIsZeroLedger(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	// 效应"成功"但收据少报一个成员:结果不明,拒绝落账(效应已发生,
	// 绝不重试第二效应——calls 恒为 1)。
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{rdBlankScan()},
		storage.RedundantCreateReceipt{
			Backend: storage.BackendMDADM, Layout: storage.LayoutMDADMRAID1,
			BackendIdentity: "x", DeviceRef: rdRefM,
			Members: []string{rdRefA}, // 少 rdRefB
		},
		storage.FormatReceipt{DeviceRef: rdRefM, FSType: "ext4", FSUUID: "y"},
		map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"},
		mountPoint, rdMountinfo(mountPoint, "9:0", "ext4"))
	_, err := creator.Create(ctx, storage.CreateRedundantSpaceRequest{
		Name:       "tank",
		Layout:     storage.LayoutMDADMRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint,
		FSType:     "ext4",
	})
	if err == nil {
		t.Fatal("partial receipt must refuse settlement")
	}
	if h.effect.calls != 1 {
		t.Fatalf("effect must run exactly once (never retried): %d", h.effect.calls)
	}
	if h.format.calls != 0 {
		t.Fatalf("assembled-device format must not run on an unaccounted receipt: %d", h.format.calls)
	}
	spaces, err := storage.ListSpaces(ctx, h.db)
	if err != nil {
		t.Fatalf("list spaces: %v", err)
	}
	if len(spaces) != 0 {
		t.Fatalf("partial receipt must leave zero ledger rows: %+v", spaces)
	}
}

func TestRedundantPostObservationStaleIsUncertain(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	// 写后观察只看到一个成员带 btrfs 签名:结果不明。
	after := vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
		vtDisk("8:16", "sdb", "bfs-uuid", "W-16", "S-16", "btrfs", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "", 400<<20),
	}, nil, []string{"254:1"})
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{rdBlankScan(), after},
		storage.RedundantCreateReceipt{
			Backend: storage.BackendBtrfs, Layout: storage.LayoutBtrfsRAID1,
			BackendIdentity: "bfs-uuid", DeviceRef: rdByUUID,
			Members: []string{rdRefA, rdRefB},
		},
		storage.FormatReceipt{},
		map[string]string{rdRefA: "8:16", rdRefB: "8:32"},
		mountPoint, rdMountinfo(mountPoint, "8:16", "btrfs"))
	_, err := creator.Create(ctx, storage.CreateRedundantSpaceRequest{
		Name:       "btank",
		Layout:     storage.LayoutBtrfsRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint,
	})
	if err == nil || !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("unconfirmed post-observation = %v, want OBSERVATION_STALE", err)
	}
	if h.effect.calls != 1 {
		t.Fatalf("uncertain result must never retry the effect: %d", h.effect.calls)
	}
	spaces, err := storage.ListSpaces(ctx, h.db)
	if err != nil {
		t.Fatalf("list spaces: %v", err)
	}
	if len(spaces) != 0 {
		t.Fatalf("uncertain result must leave zero ledger rows: %+v", spaces)
	}
}

// mergerfs 聚合创建链(naslo-bene)的域级竖切与词形/观察腿钉测在
// create_redundant_mergerfs_test.go:执行面放行后,typed UNSUPPORTED 词
// 保留给真正不支持的布局(ZFS 归分派面,分派面钉测在 cmd/nasd)。
