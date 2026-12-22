package storage_test

// ZFS 池创建链的域级竖切(naslo-bene 放行):成员盘四拒腿闸(与块设备
// 链同一张闸)→ 池+数据集效应(恰好一次,产品铸造池名 nsl-+16hex)→
// 收据核算(池 GUID 自证 + 数据集坐自家池)→ 写后必观察(每成员闭包
// zfs_member 签名)→ 台账(space+binding+zfs PENDING 意图同一事务)→
// 数据集显式挂载结算(mounter 效应 + 挂载表 fstype=zfs 观察 + CAS)。
// 零真效应:效应/mountinfo/mounter 全部注入替身;实机行为证据是
// 2026-10-16 VM 竖切 zfs-vertical 9/9 PASS 48 断言(日志
// tests/vm/build/zfs-vertical-20261016-202753.log),产品级端到端归
// 后续 VM 轮,如实登记。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/sqlite"
)

// zfPoolNamePattern 是产品铸造池名的词形("nsl-"+16 hex;与域面铸造
// 同源,providers/zfs validZFSName 词形域独立拼写——跨包不互 import)。
var zfPoolNamePattern = regexp.MustCompile(`^nsl-[0-9a-f]{16}$`)

// zfGUID 是收据里的池 GUID 十进制串词形样本(VM 轮 leg2 逐字形态:
// zpool get -H -p -o value guid 的十进制串)。
const zfGUID = "13584463017994821388"

// zfChainEffect 是池+数据集效应替身:按请求渲染收据(与真实效应面的
// 自证形态同构——身份 = 池 GUID 读回,数据集 = <铸造池>/data,成员 =
// 请求成员回显)。
type zfChainEffect struct {
	calls int
	reqs  []storage.RedundantEffectRequest
	// err 模拟效应失败(逐字上抛,零台账)。
	err error
	// foreignDataset 模拟效应答了别的池的数据集(收据自洽拒绝钉测)。
	foreignDataset bool
}

func (f *zfChainEffect) CreateRedundant(_ context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	f.calls++
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return storage.RedundantCreateReceipt{}, f.err
	}
	dataset := req.PoolName + "/data"
	if f.foreignDataset {
		dataset = "nsl-ffffffffffffffff/data"
	}
	return storage.RedundantCreateReceipt{
		Backend:         storage.BackendZFS,
		Layout:          req.Layout,
		BackendIdentity: zfGUID,
		DeviceRef:       dataset,
		Members:         append([]string(nil), req.Members...),
	}, nil
}

// zfMounter 是数据集显式挂载效应替身。
type zfMounter struct {
	calls    int
	datasets []string
	err      error
}

func (f *zfMounter) MountDataset(_ context.Context, dataset string) error {
	f.calls++
	f.datasets = append(f.datasets, dataset)
	return f.err
}

// zfMountTable 是挂载表替身:mounter 效应落地后渲染 fstype=zfs 条目
// (source=效应寻址的数据集名,从 mounter 的捕获取——铸造词在效应请求
// 落地时才知道);效应前的世界回放 before。
type zfMountTable struct {
	mounter    *zfMounter
	mountPoint string
	before     string
}

func (f zfMountTable) ReadMountTable(_ context.Context) (string, error) {
	if f.mounter.calls > 0 && len(f.mounter.datasets) > 0 {
		dataset := f.mounter.datasets[len(f.mounter.datasets)-1]
		return "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
			"24 1 0:80 / " + f.mountPoint + " rw - zfs " + dataset + " rw\n", nil
	}
	return f.before, nil
}

// zfScan 把观察向量结算成台账扫描(Judged 走真实 JudgeCandidates,与
// 生产同一判定面;Devices 携带全设备行——分区闭包证据从这里取)。
func zfScan(devices []storage.ObservedDevice) *storage.CommittedScan {
	obs := &storage.DeviceObservation{
		ScanID: "zfs-vertical", Coverage: storage.DeviceCoverageComplete,
		Devices: devices, ControlPlaneDevices: []string{"254:1"},
	}
	return &storage.CommittedScan{
		ScanID: obs.ScanID, BootID: "boot-zfs", Coverage: storage.DeviceCoverageComplete,
		Producer: storage.DeviceScanProducer, Judged: storage.JudgeCandidates(obs), Devices: devices,
	}
}

// zfBlankScan 是效应前的空白成员盘世界(两盘 ELIGIBLE)。
func zfBlankScan() *storage.CommittedScan {
	return zfScan([]storage.ObservedDevice{
		vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "", 400<<20),
	})
}

// zfMemberScan 是效应后的成员盘世界:整盘只见分区表,zfs_member 标签
// 坐在 -part1 分区上(VM 轮 leg9 残留形态与 devicecandidate.go 事实面
// 的同一词形——签名判定必须观察到分区层)。
func zfMemberScan() *storage.CommittedScan {
	return zfScan([]storage.ObservedDevice{
		vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "", 400<<20),
		{MajorMinor: "8:17", Name: "sdb1", DeviceType: "part", ParentMajorMinor: "8:16",
			SizeBytes: 500 << 20, Fstype: "zfs_member", UUID: zfGUID},
		{MajorMinor: "8:33", Name: "sdc1", DeviceType: "part", ParentMajorMinor: "8:32",
			SizeBytes: 400 << 20, Fstype: "zfs_member", UUID: zfGUID},
	})
}

// zfAssemble 组装 ZFS 创建链:真实临时目录作挂载点(结算观察腿的 stat
// 缝走真实 os.Stat),挂载根 = 挂载点父目录。
func zfAssemble(t *testing.T, scans []*storage.CommittedScan, effect *zfChainEffect,
	mounter *zfMounter, table zfMountTable, mountPoint string) (*storage.RedundantSpaceCreator, *sqlite.DB) {
	t.Helper()
	db := vtDB(t)
	creator, err := storage.NewRedundantSpaceCreator(db, &vtScanSource{scans: scans},
		effect, &vtFormat{}, vtRefs{keys: map[string]string{rdRefA: "8:16", rdRefB: "8:32"}},
		&vtInvalidator{},
		storage.MountApplyOptions{
			FSTabPath:          "/etc/fstab",
			Reader:             table,
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab(""),
			Caller:             &vtCaller{},
			Stale:              &vtInvalidator{},
			ZFSDatasetMount:    mounter,
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble zfs creator: %v", err)
	}
	return creator, db
}

func zfRequest(mountPoint string) storage.CreateRedundantSpaceRequest {
	return storage.CreateRedundantSpaceRequest{
		Name:       "tank",
		Layout:     storage.LayoutZFSMirror,
		Members:    rdMembers(),
		MountPoint: mountPoint,
		Actor:      "usr-operator",
	}
}

func TestZFSPoolVerticalChain(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mountPoint := filepath.Join(root, "pool")
	if err := os.Mkdir(mountPoint, 0o755); err != nil {
		t.Fatal(err)
	}
	effect := &zfChainEffect{}
	mounter := &zfMounter{}
	table := zfMountTable{mounter: mounter, mountPoint: mountPoint, before: "22 1 254:2 / / rw - ext4 /dev/root rw\n"}
	creator, h := zfAssemble(t, []*storage.CommittedScan{zfBlankScan(), zfMemberScan()}, effect, mounter, table, mountPoint)

	out, err := creator.Create(ctx, zfRequest(mountPoint))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// 效应恰好一次,请求形态:布局词/成员引用(按请求序)/挂载点/铸造池名
	// (nsl-+16 hex;数据集 = <池>/data)。
	if effect.calls != 1 {
		t.Fatalf("effect calls = %d, want exactly 1", effect.calls)
	}
	req := effect.reqs[0]
	if req.Layout != storage.LayoutZFSMirror || req.MountPoint != mountPoint {
		t.Fatalf("effect request = %+v", req)
	}
	if len(req.Members) != 2 || req.Members[0] != rdRefA || req.Members[1] != rdRefB {
		t.Fatalf("effect members = %v, want the normalized refs in request order", req.Members)
	}
	if !zfPoolNamePattern.MatchString(req.PoolName) {
		t.Fatalf("minted pool name %q is outside the product word form", req.PoolName)
	}
	// 台账:空间 + 绑定(Provider=zfs,FsUUID=池 GUID;identity 语义由
	// 审计 details 承载)+ zfs 记录 MOUNTED;mount_records 零行(zfs 不走
	// fstab 面)。
	if out.Space.Management != storage.ManagementManaged || out.Space.Name != "tank" {
		t.Fatalf("space = %+v", out.Space)
	}
	binding, err := storage.GetBinding(ctx, h, out.Space.UID)
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	if binding.Provider != storage.BackendZFS || binding.FsUUID != zfGUID || binding.Path != mountPoint {
		t.Fatalf("binding = %+v, want provider=zfs fs_uuid=pool guid", binding)
	}
	if out.ZFS == nil || out.ZFS.State != storage.ZFSMountStateMounted {
		t.Fatalf("zfs record = %+v, want MOUNTED", out.ZFS)
	}
	if out.ZFS.Dataset != req.PoolName+"/data" || out.ZFS.PoolGUID != zfGUID || out.ZFS.MountPoint != mountPoint {
		t.Fatalf("zfs record = %+v", out.ZFS)
	}
	records, err := storage.ListZFSRecords(ctx, h)
	if err != nil || len(records) != 1 || records[0].State != storage.ZFSMountStateMounted {
		t.Fatalf("zfs records = %+v err=%v, want one MOUNTED row", records, err)
	}
	mounts, err := storage.ListMountRecords(ctx, h)
	if err != nil || len(mounts) != 0 {
		t.Fatalf("mount records = %+v err=%v, want zero rows (zfs never enters the fstab face)", mounts, err)
	}
	// 数据集挂载效应恰好一次,寻址词 = 铸造数据集名。
	if mounter.calls != 1 || mounter.datasets[0] != req.PoolName+"/data" {
		t.Fatalf("mounter = %d calls %v, want one mount of the minted dataset", mounter.calls, mounter.datasets)
	}
}

// TestZFSPoolEffectFailureZeroLedger:效应失败逐字上抛,台账零行(拒绝
// 即不写;效应可能已落地的 UNCERTAIN 也零结算)。
func TestZFSPoolEffectFailureZeroLedger(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mountPoint := filepath.Join(root, "pool")
	effect := &zfChainEffect{err: errs.E(errs.CodeOperationUncertain, "pool create unprovable")}
	mounter := &zfMounter{}
	creator, h := zfAssemble(t, []*storage.CommittedScan{zfBlankScan(), zfMemberScan()},
		effect, mounter, zfMountTable{mounter: mounter, mountPoint: mountPoint}, mountPoint)
	if _, err := creator.Create(ctx, zfRequest(mountPoint)); err == nil {
		t.Fatal("create must refuse on the effect failure")
	}
	assertZFSLedgerEmpty(t, ctx, h)
	if mounter.calls != 0 {
		t.Fatalf("mounter calls = %d, want zero (settle never runs)", mounter.calls)
	}
}

// TestZFSPoolPostObservationUnconfirmedZeroLedger:写后必观察不认账(成员
// 盘仍空白)→ OBSERVATION_STALE,台账零行(绝不结算成已创建,窗口重试
// 的只是观察)。
func TestZFSPoolPostObservationUnconfirmedZeroLedger(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mountPoint := filepath.Join(root, "pool")
	effect := &zfChainEffect{}
	mounter := &zfMounter{}
	// 回放世界恒空白:效应后观察永远确认不了 zfs_member 签名。
	creator, h := zfAssemble(t, []*storage.CommittedScan{zfBlankScan()}, effect, mounter,
		zfMountTable{mounter: mounter, mountPoint: mountPoint}, mountPoint)
	_, err := creator.Create(ctx, zfRequest(mountPoint))
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE", err)
	}
	assertZFSLedgerEmpty(t, ctx, h)
	if mounter.calls != 0 {
		t.Fatalf("mounter calls = %d, want zero", mounter.calls)
	}
}

// TestZFSPoolSettleFailureLeavesPendingIntent:结算腿失败 → 完整台账 +
// PENDING 意图留给显式 SettleZFSDatasetMount 重试(fstab 链同款恢复语
// 义;挂载失败不是创建失败,池与身份已在台账)。
func TestZFSPoolSettleFailureLeavesPendingIntent(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mountPoint := filepath.Join(root, "pool")
	if err := os.Mkdir(mountPoint, 0o755); err != nil {
		t.Fatal(err)
	}
	effect := &zfChainEffect{}
	mounter := &zfMounter{err: errs.E(errs.CodeDependencyBlocked, "zfs mount: target busy")}
	creator, h := zfAssemble(t, []*storage.CommittedScan{zfBlankScan(), zfMemberScan()},
		effect, mounter, zfMountTable{mounter: mounter, mountPoint: mountPoint}, mountPoint)
	_, err := creator.Create(ctx, zfRequest(mountPoint))
	if err == nil {
		t.Fatal("create must surface the settle failure")
	}
	spaces, listErr := storage.ListSpaces(ctx, h)
	if listErr != nil || len(spaces) != 1 {
		t.Fatalf("spaces = %+v err=%v, want the created space (settle failure is not creation failure)", spaces, listErr)
	}
	records, err := storage.ListZFSRecords(ctx, h)
	if err != nil || len(records) != 1 || records[0].State != storage.ZFSMountStatePending {
		t.Fatalf("zfs records = %+v err=%v, want one PENDING intent", records, err)
	}
	// 显式重试:恢复的 mounter + 已渲染挂载证据的观察面 → CAS MOUNTED。
	mounter.err = nil
	settled, err := storage.SettleZFSDatasetMount(ctx, h, records[0].UID, storage.MountApplyOptions{
		FSTabPath: "/etc/fstab",
		Reader: zfMountTable{mounter: mounter,
			mountPoint: mountPoint, before: "22 1 254:2 / / rw - ext4 /dev/root rw\n"},
		StatTarget:      os.Stat,
		Caller:          &vtCaller{},
		Stale:           &vtInvalidator{},
		ZFSDatasetMount: mounter,
	})
	if err != nil {
		t.Fatalf("explicit settle retry: %v", err)
	}
	if settled.State != storage.ZFSMountStateMounted {
		t.Fatalf("settled = %+v", settled)
	}
	// 终态不可逆:再 settle 是 lifecycle 冲突。
	if _, err := storage.SettleZFSDatasetMount(ctx, h, records[0].UID, storage.MountApplyOptions{
		FSTabPath: "/etc/fstab", Reader: vtMountTable{content: ""}, Caller: &vtCaller{},
		Stale: &vtInvalidator{}, ZFSDatasetMount: mounter,
	}); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("re-settle err = %v, want the lifecycle conflict", err)
	}
}

// TestZFSPoolWordFormRefusals:zfs 布局的词形级拒绝(fsType/挂载选项/
// 分支/成员数下限),静默忽略不是选项。
func TestZFSPoolWordFormRefusals(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mountPoint := filepath.Join(root, "pool")
	effect := &zfChainEffect{}
	mounter := &zfMounter{}
	creator, _ := zfAssemble(t, []*storage.CommittedScan{zfBlankScan(), zfMemberScan()},
		effect, mounter, zfMountTable{mounter: mounter, mountPoint: mountPoint}, mountPoint)
	refuse := func(name string, mutate func(*storage.CreateRedundantSpaceRequest)) {
		t.Helper()
		req := zfRequest(mountPoint)
		mutate(&req)
		if _, err := creator.Create(ctx, req); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want SCHEMA_INVALID (词形级拒绝,不静默忽略)", name, err)
		}
		if effect.calls != 0 {
			t.Fatalf("%s: effect ran %d times, want zero", name, effect.calls)
		}
	}
	refuse("fsType set", func(r *storage.CreateRedundantSpaceRequest) { r.FSType = "ext4" })
	refuse("client options set", func(r *storage.CreateRedundantSpaceRequest) { r.MountOptions = "noatime" })
	refuse("branches set", func(r *storage.CreateRedundantSpaceRequest) { r.Branches = []string{"/srv/b0"} })
	refuse("empty members", func(r *storage.CreateRedundantSpaceRequest) { r.Members = nil })
	refuse("raidz2 below minimum", func(r *storage.CreateRedundantSpaceRequest) { r.Layout = storage.LayoutZFSRAIDZ2 })
	refuse("duplicate member device", func(r *storage.CreateRedundantSpaceRequest) {
		r.Members = []storage.RedundantMemberSpec{r.Members[0], r.Members[0]}
	})
}

// TestZFSPoolForeignDatasetReceiptRefused:收据答了别的池的数据集(名字
// 背后换了世界)→ typed INTERNAL,台账零行。
func TestZFSPoolForeignDatasetReceiptRefused(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mountPoint := filepath.Join(root, "pool")
	effect := &zfChainEffect{foreignDataset: true}
	mounter := &zfMounter{}
	creator, h := zfAssemble(t, []*storage.CommittedScan{zfBlankScan(), zfMemberScan()},
		effect, mounter, zfMountTable{mounter: mounter, mountPoint: mountPoint}, mountPoint)
	if _, err := creator.Create(ctx, zfRequest(mountPoint)); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want INTERNAL (foreign dataset receipt)", err)
	}
	assertZFSLedgerEmpty(t, ctx, h)
}

// TestZFSPoolIntentNeverEntersFstabFace 钉票面验收 2 的盲挂语义:zfs 的
// 挂载意图不得走 fstab 面——RecordMount 对 zfs 词形级拒绝(zfs 在 fstab
// 封闭词表外,词形与 helper.BlindMountFSTypes 同源),SettleZFSDataset-
// Mount 的挂载效应是数据集显式动词,不触 helper mount.add。
func TestZFSPoolIntentNeverEntersFstabFace(t *testing.T) {
	db := vtDB(t)
	_, err := storage.RecordMount(context.Background(), db, storage.RecordMountSpec{
		SpaceID:    "spc-test000000000000000001",
		Device:     "/dev/disk/by-id/wwn-W-16",
		MountPoint: "/srv/spaces/pool",
		FSType:     storage.ZFSMountFSType,
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("RecordMount(zfs) err = %v, want the fstab vocabulary refusal", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != helper.ReasonFstabFSTypeUnknown {
		t.Fatalf("refusal reason = %+v, want the fstab closed-vocabulary token", e)
	}
	if !helper.BlindMountForbidden(storage.ZFSMountFSType) {
		t.Fatal("zfs must stay in the blind-mount forbidden vocabulary (fstab 落盘即驱动后端盲挂)")
	}
}

// TestZFSRecordSpecValidation 是意图登记词形的单元钉测(经创建入口,
// 域内 validate 先于任何写):数据集必须坐在自己的池上(<pool>/<leaf>
// 前缀一致),身份字段非空;拒绝零写。
func TestZFSRecordSpecValidation(t *testing.T) {
	db := vtDB(t)
	ctx := context.Background()
	bad := []struct {
		name string
		spec storage.ZFSRecordSpec
	}{
		{"empty pool name", storage.ZFSRecordSpec{PoolGUID: zfGUID, Dataset: "p/data", MountPoint: "/srv/spaces/x"}},
		{"empty guid", storage.ZFSRecordSpec{PoolName: "p", Dataset: "p/data", MountPoint: "/srv/spaces/x"}},
		{"dataset on another pool", storage.ZFSRecordSpec{PoolName: "p1", PoolGUID: zfGUID, Dataset: "p2/data", MountPoint: "/srv/spaces/x"}},
		{"relative mount point", storage.ZFSRecordSpec{PoolName: "p", PoolGUID: zfGUID, Dataset: "p/data", MountPoint: "srv/rel"}},
	}
	for _, c := range bad {
		_, _, _, err := storage.CreateManagedSpaceWithZFSIntent(ctx, db,
			storage.SpaceSpec{Name: "tank"}, storage.SpaceAuditFact{Actor: "usr"},
			storage.BindingSpec{Provider: storage.BackendZFS, FsUUID: zfGUID, Path: "/srv/spaces/x"},
			c.spec)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", c.name, err)
		}
	}
	assertZFSLedgerEmpty(t, ctx, db)
}

// TestZFSSettleRequiresMounterPort:结算腿的效应端口缺席 = 部署错误
// typed INTERNAL——canmount=noauto 的挂载没有可退化形态(fail-closed,
// 纪律 7)。
func TestZFSSettleRequiresMounterPort(t *testing.T) {
	db := vtDB(t)
	ctx := context.Background()
	space, _, record, err := storage.CreateManagedSpaceWithZFSIntent(ctx, db,
		storage.SpaceSpec{Name: "tank"}, storage.SpaceAuditFact{Actor: "usr"},
		storage.BindingSpec{Provider: storage.BackendZFS, FsUUID: zfGUID, Path: "/srv/spaces/pool"},
		storage.ZFSRecordSpec{PoolName: "nsl-0123456789abcdef", PoolGUID: zfGUID,
			Dataset: "nsl-0123456789abcdef/data", MountPoint: "/srv/spaces/pool"})
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if space.UID == "" || record.State != storage.ZFSMountStatePending {
		t.Fatalf("ledger = %+v %+v", space, record)
	}
	if _, err := storage.SettleZFSDatasetMount(ctx, db, record.UID, storage.MountApplyOptions{
		FSTabPath: "/etc/fstab", Reader: vtMountTable{content: ""}, Caller: &vtCaller{},
		Stale: &vtInvalidator{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want INTERNAL (missing mount effect port)", err)
	}
}

// assertZFSLedgerEmpty 钉零写纪律:空间/绑定/zfs 意图全无。
func assertZFSLedgerEmpty(t *testing.T, ctx context.Context, db *sqlite.DB) {
	t.Helper()
	spaces, err := storage.ListSpaces(ctx, db)
	if err != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows (拒绝即不写)", spaces, err)
	}
	records, err := storage.ListZFSRecords(ctx, db)
	if err != nil || len(records) != 0 {
		t.Fatalf("zfs records = %+v err=%v, want zero rows", records, err)
	}
}
