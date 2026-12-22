package storage_test

// ZFS 池空间销毁链的域级竖切(naslo-yoj9,基于 v070 台账):预检
// (台账自洽 + 池 GUID 身份重验——名字同≠身份同 + 成员表作用域对齐
// 扫描行 + 系统盘闭包拒绝 + 外域引用)→ 确认门 → 串行闸 → 锚复核 →
// zpool destroy 效应(ConfirmGUID 携台账 GUID)→ 逐成员分区擦除 →
// 写后必观察(签名缺席)→ 台账收口(Managed→External + 绑定行删除 +
// zfs 记录行退役,同一事务)。零真效应:池动词/擦除/引用解析全替身;
// 实机行为证据是 2026-10-16 VM 竖切 zfs-vertical 9/9 的 destroy+wipes
// 腿(日志 tests/vm/build/zfs-vertical-20261016-202753.log),产品级
// 端到端归后续 VM 轮,如实登记。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/zfs"
	"naslo/internal/sqlite"
)

// zfzPoolOps 是池动词替身:记录调用,回放身份/成员表/效应。
type vtWipe struct {
	calls    int
	requests []storage.DestroyRequest
	receipt  storage.DestroyReceipt
	failErr  error
}

func (f *vtWipe) WipeDevice(_ context.Context, req storage.DestroyRequest) (storage.DestroyReceipt, error) {
	f.calls++
	f.requests = append(f.requests, req)
	if f.failErr != nil {
		return storage.DestroyReceipt{}, f.failErr
	}
	return f.receipt, nil
}

type zfzPoolOps struct {
	guidCalls    int
	memberCalls  int
	destroyCalls int
	destroyReqs  []storage.ZFSPoolDestroyEffect
	// guid 覆写身份读回(词形失配钉测);缺省 = 台账 GUID。
	guid string
	// guidErr 模拟身份读失败(逐字上抛)。
	guidErr error
	// memberErr 模拟成员表读失败。
	memberErr error
	// destroyErr 模拟销毁效应失败。
	destroyErr error
	// destroyGUID 覆写收据 GUID(收据核算钉测)。
	destroyGUID string
}

func (f *zfzPoolOps) ReadPoolGUID(context.Context, string) (string, error) {
	f.guidCalls++
	if f.guidErr != nil {
		return "", f.guidErr
	}
	if f.guid != "" {
		return f.guid, nil
	}
	return zfGUID, nil
}

func (f *zfzPoolOps) PoolMemberPaths(context.Context, string) ([]string, error) {
	f.memberCalls++
	if f.memberErr != nil {
		return nil, f.memberErr
	}
	return []string{rdRefA, rdRefB}, nil
}

func (f *zfzPoolOps) DestroyPool(_ context.Context, req storage.ZFSPoolDestroyEffect) (storage.ZFSPoolDestroyReceipt, error) {
	f.destroyCalls++
	f.destroyReqs = append(f.destroyReqs, req)
	if f.destroyErr != nil {
		return storage.ZFSPoolDestroyReceipt{}, f.destroyErr
	}
	guid := req.ConfirmGUID
	if f.destroyGUID != "" {
		guid = f.destroyGUID
	}
	return storage.ZFSPoolDestroyReceipt{Name: req.PoolName, DestroyedGUID: guid}, nil
}

// zfzForeign 是外域引用替身。
type zfzForeign struct{ hits []storage.ReferenceHit }

func (f zfzForeign) ReferencesOnSpace(context.Context, string) ([]storage.ReferenceHit, error) {
	return f.hits, nil
}

// zfzBlankMemberScan 是效应后世界:成员分区仍在但签名缺席(分区表未
// 擦——擦除作用是分区上的 zfs_member 签名;块设备链 allMembersBlank
// 同款判定)。
func zfzBlankMemberScan() *storage.CommittedScan {
	return zfScan([]storage.ObservedDevice{
		vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "", 400<<20),
		{MajorMinor: "8:17", Name: "sdb1", DeviceType: "part", ParentMajorMinor: "8:16",
			SizeBytes: 500 << 20},
		{MajorMinor: "8:33", Name: "sdc1", DeviceType: "part", ParentMajorMinor: "8:32",
			SizeBytes: 400 << 20},
	})
}

// zfzRefs 把池成员表引用对齐到成员分区行(生产是 rdev 解析)。
func zfzRefs() vtRefs {
	return vtRefs{keys: map[string]string{rdRefA: "8:17", rdRefB: "8:33"}}
}

// zfzAssemble 组装销毁器与台账世界(space+binding+zfs 记录 MOUNTED)。
func zfzAssemble(t *testing.T, scans []*storage.CommittedScan, pools *zfzPoolOps,
	wipe *vtWipe, foreign zfzForeign) (*storage.ZFSSpaceDestroyer, *sqlite.DB, storage.ZFSRecord) {
	t.Helper()
	db := vtDB(t)
	ctx := context.Background()
	_, _, record, err := storage.CreateManagedSpaceWithZFSIntent(ctx, db,
		storage.SpaceSpec{Name: "tank"}, storage.SpaceAuditFact{Actor: "usr-setup"},
		storage.BindingSpec{Provider: storage.BackendZFS, FsUUID: zfGUID, Path: "/srv/spaces/tank"},
		storage.ZFSRecordSpec{PoolName: "nsl-0123456789abcdef", PoolGUID: zfGUID,
			Dataset: "nsl-0123456789abcdef/data", MountPoint: "/srv/spaces/tank"})
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	// 记录保持 PENDING(销毁链对 PENDING/MOUNTED 同样成立——结算失败
	// 留 PENDING 的空间照样可销毁,台账收口同形)。
	destroyer, err := storage.NewZFSSpaceDestroyer(db, &vtScanSource{scans: scans},
		pools, zfzRefs(), wipe, &vtInvalidator{}, foreign)
	if err != nil {
		t.Fatalf("assemble zfs destroyer: %v", err)
	}
	return destroyer, db, record
}

// TestZFSDestroyVerticalChain:全链竖切——预览产锚,Destroy 恰好一次
// 池效应+逐成员擦除,台账收口(External+绑定删+zfs 记录退役)。
func TestZFSDestroyVerticalChain(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{}
	wipe := &vtWipe{receipt: storage.DestroyReceipt{DeviceRef: "/dev/block/8:17", Cleared: true}}
	// 扫描序:预览 → Destroy 自预检 → 效应后重观察(耗尽后停在末笔)。
	destroyer, db, record := zfzAssemble(t,
		[]*storage.CommittedScan{zfMemberScan(), zfMemberScan(), zfzBlankMemberScan()},
		pools, wipe, zfzForeign{})

	plan, err := destroyer.Preview(ctx, "spc-unknown")
	if err == nil {
		t.Fatal("preview of an unknown space must refuse typed")
	}
	plan, err = destroyer.Preview(ctx, record.SpaceID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if plan.Anchor == "" || plan.GUIDReadback != zfGUID || len(plan.Members) != 2 {
		t.Fatalf("plan = %+v, want anchor + guid readback + two member rows", plan)
	}
	if plan.Members[0].MajorMinor != "8:17" || plan.Members[1].MajorMinor != "8:33" {
		t.Fatalf("plan members = %+v, want the two zfs_member partition rows", plan.Members)
	}
	if pools.destroyCalls != 0 || wipe.calls != 0 {
		t.Fatal("preview is zero-write: no pool verb, no wipe")
	}

	out, err := destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true, Actor: "usr-operator",
	})
	if err != nil {
		t.Fatalf("destroy: %v", err)
	}
	// 池效应恰好一次,确认门词形:寻址名+台账 GUID。
	if pools.destroyCalls != 1 || len(pools.destroyReqs) != 1 {
		t.Fatalf("pool destroy calls = %d, want exactly 1", pools.destroyCalls)
	}
	if pools.destroyReqs[0].PoolName != "nsl-0123456789abcdef" || pools.destroyReqs[0].ConfirmGUID != zfGUID {
		t.Fatalf("pool destroy request = %+v, want ledger pool name + guid", pools.destroyReqs[0])
	}
	// 逐成员擦除恰好两次,证据 = 预检观察到的分区行身份(zfs_member 的
	// UUID 词形——helper 写前匹配腿对着它核验)。
	if wipe.calls != 2 {
		t.Fatalf("wipe calls = %d, want exactly 2 (one per pool member)", wipe.calls)
	}
	for i, req := range wipe.requests {
		if req.FSUUID != zfGUID || req.MajorMinor != plan.Members[i].MajorMinor {
			t.Fatalf("wipe[%d] = %+v, want the precheck-observed member evidence", i, req)
		}
	}
	// 台账收口:空间 External、绑定行删除、zfs 记录行退役、mount_records
	// 零行(zfs 从不进 fstab 面)。
	if out.Space.Management != storage.ManagementExternal {
		t.Fatalf("space management = %s, want External", out.Space.Management)
	}
	if out.DestroyedGUID != zfGUID || out.ClearedFSUUID != zfGUID || len(out.MemberReceipts) != 2 {
		t.Fatalf("outcome = %+v", out)
	}
	if _, err := storage.GetBinding(ctx, db, record.SpaceID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding after destroy = %v, want typed NOT_FOUND", err)
	}
	records, err := storage.ListZFSRecords(ctx, db)
	if err != nil || len(records) != 0 {
		t.Fatalf("zfs records after destroy = %+v err=%v, want zero rows (retired with the release tx)", records, err)
	}
	mounts, err := storage.ListMountRecords(ctx, db)
	if err != nil || len(mounts) != 0 {
		t.Fatalf("mount records = %+v err=%v, want zero rows", mounts, err)
	}
}

// TestZFSDestroyConfirmGateAndAnchor:确认门 428 零效应;预览后世界变过
// (锚失配)409 零效应。
func TestZFSDestroyConfirmGateAndAnchor(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{}
	wipe := &vtWipe{receipt: storage.DestroyReceipt{Cleared: true}}
	destroyer, db, record := zfzAssemble(t,
		[]*storage.CommittedScan{zfMemberScan(), zfMemberScan(), zfzBlankMemberScan()},
		pools, wipe, zfzForeign{})

	if _, err := destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: "anch", Confirm: false,
	}); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("confirm=false err = %v, want typed 428", err)
	}
	if pools.destroyCalls != 0 || wipe.calls != 0 {
		t.Fatal("a refused confirm must leave zero effects")
	}

	plan, err := destroyer.Preview(ctx, record.SpaceID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	// 预览后世界变过:池身份换了(同池名,别的 GUID)→ 锚失配 409。
	pools.guid = "4341214828080666279"
	if _, err := destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true,
	}); !errs.Is(err, storage.CodeDeviceIdentityMismatch) && !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("anchor/identity drift err = %v, want typed refusal", err)
	}
	if pools.destroyCalls != 0 || wipe.calls != 0 {
		t.Fatal("a drifted anchor must leave zero effects")
	}
	// 拒绝即不写:台账三件套原样。
	space, err := storage.GetSpace(ctx, db, record.SpaceID)
	if err != nil || space.Management != storage.ManagementManaged {
		t.Fatalf("space after refusal = %+v err=%v, want still Managed", space, err)
	}
	records, err := storage.ListZFSRecords(ctx, db)
	if err != nil || len(records) != 1 {
		t.Fatalf("zfs records after refusal = %+v err=%v, want the row intact", records, err)
	}
}

// TestZFSDestroyPrecheckRefusals:词形外的逐腿拒绝(非 zfs 绑定/记录
// 缺席/成员行不对齐/系统盘成员/外域引用),全部零效应零台账写。
func TestZFSDestroyPrecheckRefusals(t *testing.T) {
	ctx := context.Background()

	t.Run("guid mismatch refuses before any effect", func(t *testing.T) {
		pools := &zfzPoolOps{guid: "4341214828080666279"}
		wipe := &vtWipe{}
		destroyer, _, record := zfzAssemble(t, []*storage.CommittedScan{zfMemberScan()}, pools, wipe, zfzForeign{})
		plan, err := destroyer.Preview(ctx, record.SpaceID)
		if !errs.Is(err, storage.CodeDeviceIdentityMismatch) {
			t.Fatalf("guid mismatch err = %v, want DEVICE_IDENTITY_MISMATCH (name match is never identity)", err)
		}
		if plan.Anchor != "" || pools.destroyCalls != 0 || wipe.calls != 0 {
			t.Fatal("identity mismatch must refuse with zero effects")
		}
	})

	t.Run("unresolvable member ref refuses typed stale", func(t *testing.T) {
		db := vtDB(t)
		_, _, record, err := storage.CreateManagedSpaceWithZFSIntent(ctx, db,
			storage.SpaceSpec{Name: "tank"}, storage.SpaceAuditFact{Actor: "usr"},
			storage.BindingSpec{Provider: storage.BackendZFS, FsUUID: zfGUID, Path: "/srv/spaces/tank"},
			storage.ZFSRecordSpec{PoolName: "nsl-0123456789abcdef", PoolGUID: zfGUID,
				Dataset: "nsl-0123456789abcdef/data", MountPoint: "/srv/spaces/tank"})
		if err != nil {
			t.Fatalf("ledger: %v", err)
		}
		// 引用解析指向不存在 zfs_member 行的设备 → 作用域证明不了。
		destroyer, err := storage.NewZFSSpaceDestroyer(db, &vtScanSource{scans: []*storage.CommittedScan{zfMemberScan()}},
			&zfzPoolOps{}, vtRefs{keys: map[string]string{rdRefA: "8:99", rdRefB: "8:33"}},
			&vtWipe{}, &vtInvalidator{}, zfzForeign{})
		if err != nil {
			t.Fatalf("assemble: %v", err)
		}
		if _, err := destroyer.Preview(ctx, record.SpaceID); !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("unaligned member row err = %v, want typed OBSERVATION_STALE (never guess the scope)", err)
		}
	})

	t.Run("system-disk member refuses", func(t *testing.T) {
		// 两枚成员分区都坐在系统盘闭包上:root 挂载在 8:16 的分区上。
		world := zfScan([]storage.ObservedDevice{
			vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 500<<20),
			{MajorMinor: "8:17", Name: "sdb1", DeviceType: "part", ParentMajorMinor: "8:16",
				SizeBytes: 500 << 20, Fstype: "zfs_member", UUID: zfGUID},
			{MajorMinor: "8:18", Name: "sdb2", DeviceType: "part", ParentMajorMinor: "8:16",
				SizeBytes: 400 << 20, Fstype: "zfs_member", UUID: zfGUID},
		})
		world.Mounts = []storage.ObservedDeviceMount{{Device: "8:17", MountPoint: "/", Fstype: "zfs"}}
		world.Judged = storage.JudgeCandidates(&storage.DeviceObservation{
			ScanID: world.ScanID, Coverage: storage.DeviceCoverageComplete,
			Devices: world.Devices, Mounts: world.Mounts, ControlPlaneDevices: []string{"254:1"},
		})
		db := vtDB(t)
		_, _, record, err := storage.CreateManagedSpaceWithZFSIntent(ctx, db,
			storage.SpaceSpec{Name: "tank"}, storage.SpaceAuditFact{Actor: "usr"},
			storage.BindingSpec{Provider: storage.BackendZFS, FsUUID: zfGUID, Path: "/srv/spaces/tank"},
			storage.ZFSRecordSpec{PoolName: "nsl-0123456789abcdef", PoolGUID: zfGUID,
				Dataset: "nsl-0123456789abcdef/data", MountPoint: "/srv/spaces/tank"})
		if err != nil {
			t.Fatalf("ledger: %v", err)
		}
		destroyer, err := storage.NewZFSSpaceDestroyer(db, &vtScanSource{scans: []*storage.CommittedScan{world}},
			&zfzPoolOps{}, vtRefs{keys: map[string]string{rdRefA: "8:17", rdRefB: "8:18"}},
			&vtWipe{}, &vtInvalidator{}, zfzForeign{})
		if err != nil {
			t.Fatalf("assemble: %v", err)
		}
		if _, err := destroyer.Preview(ctx, record.SpaceID); !errs.Is(err, storage.CodeSystemDeviceProtected) {
			t.Fatalf("system-disk member err = %v, want SYSTEM_DEVICE_PROTECTED", err)
		}
	})

	t.Run("foreign references refuse", func(t *testing.T) {
		pools := &zfzPoolOps{}
		wipe := &vtWipe{}
		destroyer, _, record := zfzAssemble(t, []*storage.CommittedScan{zfMemberScan()}, pools, wipe,
			zfzForeign{hits: []storage.ReferenceHit{{Kind: "FOREIGN_REFERENCE", UID: "shr-1"}}})
		if _, err := destroyer.Preview(ctx, record.SpaceID); !errs.Is(err, storage.CodeDeviceReferenced) {
			t.Fatalf("foreign hits err = %v, want DEVICE_REFERENCED", err)
		}
		if pools.destroyCalls != 0 || wipe.calls != 0 {
			t.Fatal("foreign hits must refuse with zero effects")
		}
	})
}

// zfzPartialMemberScan 是 PARTIAL 投影的池世界(naslo-x541 钉的注入形状,
// 生产 devicesweep 兑现 fresh⇒COMPLETE 契约,测试替身/未来装配不受它保
// 护):只有成员分区行在场,父盘行缺席——topLevelAncestor 沿观察全向量
// 上行停在被观察成员分区本身,「观察不完整」与「系统盘闭包」两腿同时被
// 削弱;覆盖完整性不能只押在端口的 fresh 布尔上。
func zfzPartialMemberScan() *storage.CommittedScan {
	devices := []storage.ObservedDevice{
		{MajorMinor: "8:17", Name: "sdb1", DeviceType: "part", ParentMajorMinor: "8:16",
			SizeBytes: 500 << 20, Fstype: "zfs_member", UUID: zfGUID},
		{MajorMinor: "8:33", Name: "sdc1", DeviceType: "part", ParentMajorMinor: "8:32",
			SizeBytes: 400 << 20, Fstype: "zfs_member", UUID: zfGUID},
	}
	obs := &storage.DeviceObservation{
		ScanID: "zfs-vertical-partial", Coverage: storage.DeviceCoveragePartial,
		Devices: devices, ControlPlaneDevices: []string{"254:1"},
	}
	return &storage.CommittedScan{
		ScanID: obs.ScanID, BootID: "boot-zfs", Coverage: storage.DeviceCoveragePartial,
		Producer: storage.DeviceScanProducer, Judged: storage.JudgeCandidates(obs), Devices: devices,
	}
}

// TestZFSDestroyPrecheckRefusesPartialCoverage(naslo-x541 红绿钉):注入
// 实现对 PARTIAL 投影答 fresh=true 时,修前预检照常解析成员并放行(系统
// 盘闭包腿停在成员分区本身);域级 Coverage 复核必须拦在一切成员解析之前
// ——typed OBSERVATION_STALE、零池动词零擦除零台账写(与块设备链
// destructive_gate.go 的「没有 COMPLETE 覆盖证明不了任何一边」同一法系)。
func TestZFSDestroyPrecheckRefusesPartialCoverage(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{}
	wipe := &vtWipe{}
	destroyer, db, record := zfzAssemble(t,
		[]*storage.CommittedScan{zfzPartialMemberScan()}, pools, wipe, zfzForeign{})

	if _, err := destroyer.Preview(ctx, record.SpaceID); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("partial-coverage preview err = %v, want typed OBSERVATION_STALE (an incomplete scan proves nothing)", err)
	}
	if pools.destroyCalls != 0 || wipe.calls != 0 {
		t.Fatalf("partial-coverage preview ran effects: pool %d wipes %d", pools.destroyCalls, wipe.calls)
	}
	// Destroy 路径同样拦在预检(确认门之后、效应与尝试行之前):零效应
	// 零台账。
	if _, err := destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: "anch", Confirm: true, Actor: "usr",
	}); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("partial-coverage destroy err = %v, want typed OBSERVATION_STALE", err)
	}
	if pools.destroyCalls != 0 || wipe.calls != 0 {
		t.Fatalf("partial-coverage destroy ran effects: pool %d wipes %d", pools.destroyCalls, wipe.calls)
	}
	if rows := zpzAttemptRows(t, db, record.SpaceID); len(rows) != 0 {
		t.Fatalf("attempt rows after a partial-coverage refusal = %+v, want zero (the refusal precedes the effect-precondition row)", rows)
	}
	space, err := storage.GetSpace(ctx, db, record.SpaceID)
	if err != nil || space.Management != storage.ManagementManaged {
		t.Fatalf("space after partial-coverage refusal = %+v err=%v, want still Managed", space, err)
	}
	records, err := storage.ListZFSRecords(ctx, db)
	if err != nil || len(records) != 1 {
		t.Fatalf("zfs records after partial-coverage refusal = %+v err=%v, want the row intact", records, err)
	}
}

// TestZFSDestroyPostObservationUncertain:效应后观察不认账(成员分区仍
// 带 zfs_member 签名)= typed OBSERVATION_STALE、台账零行(结果不明,
// 绝不结算;重试的预检按新鲜观察重新裁决,绝不盲重试)。
func TestZFSDestroyPostObservationUncertain(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{}
	wipe := &vtWipe{receipt: storage.DestroyReceipt{Cleared: true}}
	// 效应后世界仍是成员世界(签名未退场)。
	destroyer, db, record := zfzAssemble(t,
		[]*storage.CommittedScan{zfMemberScan(), zfMemberScan(), zfMemberScan()},
		pools, wipe, zfzForeign{})

	plan, err := destroyer.Preview(ctx, record.SpaceID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true, Actor: "usr",
	})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("post-observation err = %v, want typed OBSERVATION_STALE (uncertain, never settled)", err)
	}
	if pools.destroyCalls != 1 || wipe.calls != 2 {
		t.Fatalf("effects = pool %d wipes %d, want exactly one pool verb + per-member wipes (never retried)", pools.destroyCalls, wipe.calls)
	}
	// 结果不明:物理效应已落,台账零结算(空间仍 Managed,记录仍在——
	// 恢复语义:重试预检按新鲜世界重新裁决)。
	space, err := storage.GetSpace(ctx, db, record.SpaceID)
	if err != nil || space.Management != storage.ManagementManaged {
		t.Fatalf("space after uncertain = %+v err=%v, want still Managed", space, err)
	}
	records, err := storage.ListZFSRecords(ctx, db)
	if err != nil || len(records) != 1 {
		t.Fatalf("zfs records after uncertain = %+v err=%v, want the row intact", records, err)
	}
}

// TestZFSDestroyPrecheckNASReferenceLeg(naslo-j5r3 红绿钉):NAS 侧引用
// 腿对 zfs 链补跑(块设备链 CheckDestructiveTargetVerdict→Collect-
// ReferenceHits 的 zfs 半边)——另一空间的绑定踩在池 GUID 上 → 预检
// typed DEVICE_REFERENCED(reason=DEVICE_REFERENCES_PRESENT),零池动词、
// 零擦除。修前:该腿结构性缺席,预检放行(红)。
func TestZFSDestroyPrecheckNASReferenceLeg(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{}
	wipe := &zfzSeqWipe{receipt: storage.DestroyReceipt{Cleared: true}}
	destroyer, db, record := zfzAssembleWithWipe(t,
		[]*storage.CommittedScan{zfMemberScan()}, pools, wipe)

	// 另一空间的绑定携带同一池 GUID(zfs 台账词汇:GUID 即 fs uuid 收据
	// 词形)——NAS 侧引用事实,命中成员集的 UUID 腿。
	other, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{Name: "other"})
	if err != nil {
		t.Fatalf("seed other space: %v", err)
	}
	if _, err := storage.AdoptSpace(ctx, db, other.UID, other.EntityVersion,
		storage.BindingSpec{Provider: storage.ProviderSingleDisk, FsUUID: zfGUID, Serial: "S-OTHER"}); err != nil {
		t.Fatalf("seed other binding: %v", err)
	}

	_, err = destroyer.Preview(ctx, record.SpaceID)
	if !errs.Is(err, storage.CodeDeviceReferenced) {
		t.Fatalf("nas reference hit err = %v, want typed DEVICE_REFERENCED", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != storage.ReasonGateReferenced {
		t.Fatalf("reason = %v, want DEVICE_REFERENCES_PRESENT (the NAS-side source, not foreign)", err)
	}
	if pools.destroyCalls != 0 || wipe.calls != 0 {
		t.Fatal("a reference hit must refuse with zero effects")
	}
	// 本空间自己的绑定不豁免命中(ExcludeSpaceUID):去掉外来绑定后
	// 预检恢复放行。
	fresh, err := storage.GetSpace(ctx, db, other.UID)
	if err != nil {
		t.Fatalf("reload other space: %v", err)
	}
	if err := storage.ReleaseSpace(ctx, db, other.UID, fresh.EntityVersion); err != nil {
		t.Fatalf("release other space: %v", err)
	}
	if _, err := destroyer.Preview(ctx, record.SpaceID); err != nil {
		t.Fatalf("preview after the foreign binding is gone: %v", err)
	}
}

// TestZFSDestroyWipeFailureZeroLedger:成员擦除效应失败逐字上抛,台账
// 零行(空间/绑定/记录原样——池已销毁,恢复语义是重试预检按池缺席
// typed 拒绝,显式观察后经停止管理收口,绝不盲重试)。
func TestZFSDestroyWipeFailureZeroLedger(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{}
	wipe := &vtWipe{failErr: errs.E(errs.CodeDependencyBlocked, "nas-helper is unreachable")}
	destroyer, db, record := zfzAssemble(t,
		[]*storage.CommittedScan{zfMemberScan(), zfMemberScan(), zfzBlankMemberScan()},
		pools, wipe, zfzForeign{})

	plan, err := destroyer.Preview(ctx, record.SpaceID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true,
	})
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("wipe failure err = %v, want the typed effect error verbatim", err)
	}
	if pools.destroyCalls != 1 {
		t.Fatalf("pool verb = %d, want exactly one (the pool was destroyed before the wipe leg)", pools.destroyCalls)
	}
	space, err := storage.GetSpace(ctx, db, record.SpaceID)
	if err != nil || space.Management != storage.ManagementManaged {
		t.Fatalf("space after wipe failure = %+v err=%v, want still Managed", space, err)
	}
	records, err := storage.ListZFSRecords(ctx, db)
	if err != nil || len(records) != 1 {
		t.Fatalf("zfs records after wipe failure = %+v err=%v, want intact", records, err)
	}
}

// zfzSeqWipe 是按调用序回放结局的擦除替身(outcomes[i]=nil → 成功收据;
// 否则逐字回放该次错误;越界 = 成功)。run22 竞态重放用(naslo-htp6)。
type zfzSeqWipe struct {
	calls    int
	requests []storage.DestroyRequest
	outcomes []error
	receipt  storage.DestroyReceipt
}

func (f *zfzSeqWipe) WipeDevice(_ context.Context, req storage.DestroyRequest) (storage.DestroyReceipt, error) {
	i := f.calls
	f.calls++
	f.requests = append(f.requests, req)
	if i < len(f.outcomes) && f.outcomes[i] != nil {
		return storage.DestroyReceipt{}, f.outcomes[i]
	}
	return f.receipt, nil
}

// zfzPostWipeUnproven 是 run22 腿9 的逐字应答(naslo-htp6 证据,
// agg-privileged-vertical-20261021-132311.log):第二成员擦除后 helper
// 的效应后 blkid 探针不认账。
func zfzPostWipeUnproven() error {
	return errs.E(errs.CodeOperationUncertain,
		"post-effect probe /sbin/blkid did not confirm the intended absence (exit 0)",
		"reason", "POST_WIPE_UNPROVEN")
}

// zfzResidualScan 是重试腿的观察世界:第一成员(8:17)已净,第二成员
// (8:33)仍带 zfs_member 签名——zpool destroy 的内核持有未完全释放即
// 擦除的残留形态(run22 逐字)。
func zfzResidualScan() *storage.CommittedScan {
	return zfScan([]storage.ObservedDevice{
		vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "", 400<<20),
		{MajorMinor: "8:17", Name: "sdb1", DeviceType: "part", ParentMajorMinor: "8:16",
			SizeBytes: 500 << 20},
		{MajorMinor: "8:33", Name: "sdc1", DeviceType: "part", ParentMajorMinor: "8:32",
			SizeBytes: 400 << 20, Fstype: "zfs_member", UUID: zfGUID},
	})
}

// zfzAssembleWithWipe 是 zfzAssemble 的可注入擦除替身变体(htp6 竞态
// 重放;vtWipe 不支持按次回放)。
func zfzAssembleWithWipe(t *testing.T, scans []*storage.CommittedScan, pools *zfzPoolOps,
	wipe storage.DestroyEffect) (*storage.ZFSSpaceDestroyer, *sqlite.DB, storage.ZFSRecord) {
	t.Helper()
	db := vtDB(t)
	ctx := context.Background()
	_, _, record, err := storage.CreateManagedSpaceWithZFSIntent(ctx, db,
		storage.SpaceSpec{Name: "tank"}, storage.SpaceAuditFact{Actor: "usr-setup"},
		storage.BindingSpec{Provider: storage.BackendZFS, FsUUID: zfGUID, Path: "/srv/spaces/tank"},
		storage.ZFSRecordSpec{PoolName: "nsl-0123456789abcdef", PoolGUID: zfGUID,
			Dataset: "nsl-0123456789abcdef/data", MountPoint: "/srv/spaces/tank"})
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	destroyer, err := storage.NewZFSSpaceDestroyer(db, &vtScanSource{scans: scans},
		pools, zfzRefs(), wipe, &vtInvalidator{}, zfzForeign{})
	if err != nil {
		t.Fatalf("assemble zfs destroyer: %v", err)
	}
	return destroyer, db, record
}

// TestZFSDestroyWipeUncertainRetriesResidualMember(naslo-htp6 红绿钉,
// run22 腿9 重放):第二成员擦除回 POST_WIPE_UNPROVEN(INVOCATION_
// UNCERTAIN)——域面按纪律 4 先观察,新鲜世界证明签名仍在(残留)=
// 世界仍携带目标,有界确定性重擦(非盲重试,纪律 6);重擦认账后链
// 收口。修前:UNCERTAIN 逐字上抛、台账零结算、销毁楔死。
func TestZFSDestroyWipeUncertainRetriesResidualMember(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{}
	wipe := &zfzSeqWipe{receipt: storage.DestroyReceipt{DeviceRef: "/dev/block/8:33", Cleared: true},
		outcomes: []error{nil, zfzPostWipeUnproven(), nil}}
	// 扫描序:预览 → 执行预检 → 重试腿观察(残留)→ 效应后观察(全净)。
	destroyer, db, record := zfzAssembleWithWipe(t,
		[]*storage.CommittedScan{zfMemberScan(), zfMemberScan(), zfzResidualScan(), zfzBlankMemberScan()},
		pools, wipe)

	plan, err := destroyer.Preview(ctx, record.SpaceID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	out, err := destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true, Actor: "usr-operator",
	})
	if err != nil {
		t.Fatalf("destroy with the residual-member retry: %v", err)
	}
	// 擦除调用序:成员一(成功)→ 成员二(UNCERTAIN)→ 成员二重擦(成功)。
	if wipe.calls != 3 {
		t.Fatalf("wipe calls = %d, want 3 (member one clean, member two uncertain, member two re-wiped)", wipe.calls)
	}
	if got := wipe.requests[2].MajorMinor; got != "8:33" {
		t.Fatalf("re-wipe target = %s, want the residual member 8:33 with the same evidence", got)
	}
	if got := wipe.requests[2].FSUUID; got != zfGUID {
		t.Fatalf("re-wipe evidence = %q, want the precheck-observed member uuid", got)
	}
	// 链收口:池动词恰好一次、台账结算(External+绑定删+记录退役)。
	if pools.destroyCalls != 1 {
		t.Fatalf("pool verb = %d, want exactly one (the retry never re-destroys the pool)", pools.destroyCalls)
	}
	if out.Space.Management != storage.ManagementExternal || len(out.MemberReceipts) != 2 {
		t.Fatalf("outcome = %+v, want the settled External row with both member receipts", out)
	}
	records, err := storage.ListZFSRecords(ctx, db)
	if err != nil || len(records) != 0 {
		t.Fatalf("zfs records after retry settle = %+v err=%v, want zero rows", records, err)
	}
}

// TestZFSDestroyWipeUncertainResolvedByObservation:UNCERTAIN 但观察证明
// 签名已缺席(helper 探针与域级重观察的读窗竞态)→ 效应按缺席事实收
// 口,零重擦(纪律 4:结果不明先观察,观察认账即结算)。
func TestZFSDestroyWipeUncertainResolvedByObservation(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{}
	wipe := &zfzSeqWipe{receipt: storage.DestroyReceipt{DeviceRef: "/dev/block/8:33", Cleared: true},
		outcomes: []error{nil, zfzPostWipeUnproven()}}
	// 扫描序:预览 → 执行预检 → 重试腿观察(已全净)→ 效应后观察(复读末笔)。
	destroyer, db, record := zfzAssembleWithWipe(t,
		[]*storage.CommittedScan{zfMemberScan(), zfMemberScan(), zfzBlankMemberScan()},
		pools, wipe)

	plan, err := destroyer.Preview(ctx, record.SpaceID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	out, err := destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true,
	})
	if err != nil {
		t.Fatalf("destroy resolved by observation: %v", err)
	}
	if wipe.calls != 2 {
		t.Fatalf("wipe calls = %d, want exactly 2 (an observation-proven absence never re-wipes)", wipe.calls)
	}
	if out.Space.Management != storage.ManagementExternal || len(out.MemberReceipts) != 2 {
		t.Fatalf("outcome = %+v, want the settled External row with both member receipts", out)
	}
	if _, err := storage.GetBinding(ctx, db, record.SpaceID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding after settle = %v, want typed NOT_FOUND", err)
	}
}

// TestZFSDestroyWipeUncertainBoundedWindow:窗口耗尽仍残留 = typed
// UNCERTAIN 诚实上抛(helper 逐字词保持),台账零结算——确定性重试有
// 界,绝不无限重擦。
func TestZFSDestroyWipeUncertainBoundedWindow(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{}
	wipe := &zfzSeqWipe{receipt: storage.DestroyReceipt{Cleared: true},
		outcomes: []error{nil, zfzPostWipeUnproven(), zfzPostWipeUnproven()}}
	// 扫描序:预览 → 执行预检 → 重试腿观察×2(每次都残留)。
	destroyer, db, record := zfzAssembleWithWipe(t,
		[]*storage.CommittedScan{zfMemberScan(), zfMemberScan(), zfzResidualScan()},
		pools, wipe)

	plan, err := destroyer.Preview(ctx, record.SpaceID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true,
	})
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("exhausted window err = %v, want the typed UNCERTAIN verbatim (never settled)", err)
	}
	if wipe.calls != 3 {
		t.Fatalf("wipe calls = %d, want exactly 3 (initial + one bounded re-wipe; the window is bounded)", wipe.calls)
	}
	// 台账零结算:物理效应已落,诚实上报。
	space, err := storage.GetSpace(ctx, db, record.SpaceID)
	if err != nil || space.Management != storage.ManagementManaged {
		t.Fatalf("space after exhausted window = %+v err=%v, want still Managed", space, err)
	}
	records, err := storage.ListZFSRecords(ctx, db)
	if err != nil || len(records) != 1 {
		t.Fatalf("zfs records after exhausted window = %+v err=%v, want intact", records, err)
	}
}

// ===== zfs 销毁链接线持久 attempts 台账(naslo-poz7,8dct.13 同构)=====

// zpzAttemptFact 是 storage_destroy_attempts 的 zfs 测试观测面。
type zpzAttemptFact struct {
	ID     string
	State  string
	Wiped  string
	Anchor string
}

// zpzAttemptRows 直读空间的全部尝试行(created_at 序)。
func zpzAttemptRows(t *testing.T, db *sqlite.DB, spaceUID string) []zpzAttemptFact {
	t.Helper()
	var out []zpzAttemptFact
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(),
			`SELECT id, state, wiped_json, anchor FROM storage_destroy_attempts
			 WHERE space_uid = ? ORDER BY created_at, id`, spaceUID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var f zpzAttemptFact
			if err := rows.Scan(&f.ID, &f.State, &f.Wiped, &f.Anchor); err != nil {
				return err
			}
			out = append(out, f)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read destroy attempts: %v", err)
	}
	return out
}

// zpzSeedRunningAttempt 直接铸一条 RUNNING 尝试行(授权钉+进度可控)。
func zpzSeedRunningAttempt(t *testing.T, db *sqlite.DB, spaceUID, anchor, membersJSON, wipedJSON string) {
	t.Helper()
	id := fmt.Sprintf("datt-%022d", time.Now().UnixNano()%1e15)
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO storage_destroy_attempts
			 (id, space_uid, anchor, fs_uuid, provider, members_json, wiped_json, state, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 'zfs', ?, ?, 'RUNNING', ?, ?)`,
			id, spaceUID, anchor, zfGUID, membersJSON, wipedJSON,
			"2026-10-22T00:00:00.000000000Z", "2026-10-22T00:00:00.000000000Z")
		return err
	})
	if err != nil {
		t.Fatalf("seed running attempt: %v", err)
	}
}

// zfzResidualMemberScan 是 zfs 中途失败的重入世界:成员 A 分区(8:17)
// 已回空白,成员 B 分区(8:33)仍带 zfs_member 签名(池 GUID 词形)。
func zfzResidualMemberScan() *storage.CommittedScan {
	return zfScan([]storage.ObservedDevice{
		vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "", 400<<20),
		{MajorMinor: "8:17", Name: "sdb1", DeviceType: "part", ParentMajorMinor: "8:16",
			SizeBytes: 500 << 20},
		{MajorMinor: "8:33", Name: "sdc1", DeviceType: "part", ParentMajorMinor: "8:32",
			SizeBytes: 400 << 20, Fstype: "zfs_member", UUID: zfGUID},
	})
}

// zfzDriftedMemberScan:成员 B 分区容量漂移(身份钉失配形状)。
func zfzDriftedMemberScan() *storage.CommittedScan {
	scan := zfzResidualMemberScan().Devices
	scan[3].SizeBytes = 300 << 20
	return zfScan(scan)
}

// zfzForeignMemberScan:成员 B 分区携带外来 zfs_member 签名(非绑定池)。
func zfzForeignMemberScan() *storage.CommittedScan {
	scan := zfzResidualMemberScan().Devices
	scan[3].UUID = "13584463017994829999"
	return zfScan(scan)
}

// zfzMemberGoneScan:成员 B 分区整行缺席(作用域不可观察)。
func zfzMemberGoneScan() *storage.CommittedScan {
	scan := zfzResidualMemberScan().Devices
	return zfScan(scan[:3])
}

// zpzAssembleOn 在既有 db 之上组装 zfs 销毁器(重入测试:RUNNING 行与
// 台账世界必须在同一控制库)。
func zpzAssembleOn(t *testing.T, db *sqlite.DB, scans []*storage.CommittedScan,
	pools *zfzPoolOps, wipe storage.DestroyEffect) *storage.ZFSSpaceDestroyer {
	t.Helper()
	destroyer, err := storage.NewZFSSpaceDestroyer(db, &vtScanSource{scans: scans},
		pools, zfzRefs(), wipe, &vtInvalidator{}, zfzForeign{})
	if err != nil {
		t.Fatalf("assemble zfs destroyer: %v", err)
	}
	return destroyer
}

// zpzObservedPoolAbsent 是 Provider 词面的「观测到缺席」(boot/销毁链
// 同词:typed OBSERVATION_STALE)。
func zpzObservedPoolAbsent() error {
	return errs.E(errs.CodeObservationStale, "no such pool available")
}

// TestZFSDestroySecondMemberFailureResumes(naslo-poz7 红绿钉,对照块设备
// 侧 fixture 形状):第二成员擦除拒绝 → RUNNING 行在(池已毁、第一成员
// 已认账);重入按认账跳过已清成员 8:17、对残留成员 8:33 续跑(池缺席
// 观测 → 不重发 zpool destroy),最终 Settle+ReleaseSpace+记录行退役。
func TestZFSDestroySecondMemberFailureResumes(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{}
	wipe := &zfzSeqWipe{receipt: storage.DestroyReceipt{DeviceRef: "/dev/block/8:17", Cleared: true},
		outcomes: []error{nil, errs.E(errs.CodeInternal, "injected second-member refusal")}}
	destroyer, db, record := zfzAssembleWithWipe(t,
		[]*storage.CommittedScan{zfMemberScan(), zfMemberScan(), zfzBlankMemberScan()},
		pools, wipe)

	plan, err := destroyer.Preview(ctx, record.SpaceID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true, Actor: "usr-operator",
	})
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(fmt.Sprint(err), "8:33") {
		t.Fatalf("destroy err = %v, want the second-member refusal for 8:33", err)
	}
	if pools.destroyCalls != 1 || wipe.calls != 2 {
		t.Fatalf("first run = pool %d wipes %d, want pool once then member one confirmed, member two refused",
			pools.destroyCalls, wipe.calls)
	}
	// 中途失败即有持久进度:RUNNING 行 + 第一成员认账。
	rows := zpzAttemptRows(t, db, record.SpaceID)
	if len(rows) != 1 || rows[0].State != "RUNNING" {
		t.Fatalf("attempt rows after the mid-chain failure = %+v, want one RUNNING row", rows)
	}
	if rows[0].Wiped != `["8:17"]` {
		t.Fatalf("wiped progress after the first-member receipt = %s, want [\"8:17\"]", rows[0].Wiped)
	}
	space, err := storage.GetSpace(ctx, db, record.SpaceID)
	if err != nil || space.Management != storage.ManagementManaged {
		t.Fatalf("space after the mid-chain failure = %+v err=%v, want stranded MANAGED", space, err)
	}

	// 重入:池缺席观测(ReadPoolGUID typed OBSERVATION_STALE)→ 池效应
	// 不重发;残留成员续跑收口。
	pools2 := &zfzPoolOps{guidErr: zpzObservedPoolAbsent()}
	wipe2 := &zfzSeqWipe{receipt: storage.DestroyReceipt{DeviceRef: "/dev/block/8:33", Cleared: true}}
	resume := zpzAssembleOn(t, db,
		[]*storage.CommittedScan{zfzResidualMemberScan(), zfzBlankMemberScan(), zfzBlankMemberScan()},
		pools2, wipe2)
	if _, err := resume.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true, Actor: "usr-operator",
	}); err != nil {
		t.Fatalf("resume destroy: %v", err)
	}
	if pools2.destroyCalls != 0 {
		t.Fatalf("an observed-absent pool must not be re-destroyed: %d call(s)", pools2.destroyCalls)
	}
	if wipe2.calls != 1 || len(wipe2.requests) != 1 || wipe2.requests[0].MajorMinor != "8:33" {
		t.Fatalf("resume wipes = %d/%+v, want exactly the residual member 8:33 (acknowledged 8:17 skipped)", wipe2.calls, wipe2.requests)
	}
	final, err := storage.GetSpace(ctx, db, record.SpaceID)
	if err != nil || final.Management != storage.ManagementExternal {
		t.Fatalf("resumed space = %+v err=%v, want External (settled)", final, err)
	}
	if _, err := storage.GetBinding(ctx, db, record.SpaceID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding after resume = %v, want NOT_FOUND", err)
	}
	records, err := storage.ListZFSRecords(ctx, db)
	if err != nil || len(records) != 0 {
		t.Fatalf("zfs records after resume = %+v err=%v, want zero rows (retired with the release)", records, err)
	}
	rows = zpzAttemptRows(t, db, record.SpaceID)
	if len(rows) != 1 || rows[0].State != "SETTLED" || rows[0].Wiped != `["8:17","8:33"]` {
		t.Fatalf("attempt row after resume = %+v, want SETTLED with both members acknowledged", rows)
	}
}

// TestZFSDestroyResumeDestroysStillAlivePool:崩溃窗在 zpool destroy 之前
// (零进度 RUNNING 行,池仍在)→ 重入先按 GUID 钉重发池效应,再逐成员
// 擦除收口——池裁决的「在场」腿。
func TestZFSDestroyResumeDestroysStillAlivePool(t *testing.T) {
	ctx := context.Background()
	pools := &zfzPoolOps{destroyErr: errs.E(errs.CodeDependencyBlocked, "injected pool destroy refusal")}
	wipe := &zfzSeqWipe{receipt: storage.DestroyReceipt{Cleared: true}}
	destroyer, db, record := zfzAssembleWithWipe(t,
		[]*storage.CommittedScan{zfMemberScan(), zfMemberScan()}, pools, wipe)
	plan, err := destroyer.Preview(ctx, record.SpaceID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true,
	})
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("first run err = %v, want the injected pool refusal", err)
	}
	if wipe.calls != 0 {
		t.Fatalf("a refused pool destroy must not run member wipes: %+v", wipe.requests)
	}
	rows := zpzAttemptRows(t, db, record.SpaceID)
	if len(rows) != 1 || rows[0].State != "RUNNING" || rows[0].Wiped != "[]" {
		t.Fatalf("attempt rows after the pool-leg failure = %+v, want RUNNING with zero progress", rows)
	}

	// 重入:池仍活着(GUID 读回==钉)→ 池效应重发恰一次,双成员擦除收口。
	pools2 := &zfzPoolOps{}
	wipe2 := &zfzSeqWipe{receipt: storage.DestroyReceipt{Cleared: true}}
	resume := zpzAssembleOn(t, db,
		[]*storage.CommittedScan{zfMemberScan(), zfMemberScan(), zfzBlankMemberScan()},
		pools2, wipe2)
	if _, err := resume.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: plan.Anchor, Confirm: true,
	}); err != nil {
		t.Fatalf("resume with a still-alive pool: %v", err)
	}
	if pools2.destroyCalls != 1 || len(pools2.destroyReqs) != 1 || pools2.destroyReqs[0].ConfirmGUID != zfGUID {
		t.Fatalf("resume pool verb = %+v, want exactly one identity-bound destroy of the pinned guid", pools2.destroyReqs)
	}
	if wipe2.calls != 2 || wipe2.requests[0].MajorMinor != "8:17" || wipe2.requests[1].MajorMinor != "8:33" {
		t.Fatalf("resume wipes = %+v, want both members in pin order", wipe2.requests)
	}
	rows = zpzAttemptRows(t, db, record.SpaceID)
	if len(rows) != 1 || rows[0].State != "SETTLED" || rows[0].Wiped != `["8:17","8:33"]` {
		t.Fatalf("attempt row after resume = %+v, want SETTLED with both members", rows)
	}
}

// TestZFSDestroyResumeRefusals:重入 typed 拒绝腿——锚失配/池 GUID 换写/
// 成员身份钉漂移/成员缺席/成员携带外来签名,全部零池动词零擦除、行
// 保持 RUNNING(无盲重试)。
func TestZFSDestroyResumeRefusals(t *testing.T) {
	membersJSON := `[{"majorMinor":"8:17","serial":"","sizeBytes":524288000},{"majorMinor":"8:33","serial":"","sizeBytes":419430400}]`
	cases := []struct {
		name   string
		world  func() *storage.CommittedScan
		pools  func() *zfzPoolOps
		anchor func(real string) string
		code   errs.Code
	}{
		{"anchor does not match the durable authorization", func() *storage.CommittedScan { return zfzResidualMemberScan() },
			func() *zfzPoolOps { return &zfzPoolOps{guidErr: zpzObservedPoolAbsent()} },
			func(real string) string { return strings.Repeat("b", 64) }, errs.CodeVersionConflict},
		{"pool behind the name carries a different guid", func() *storage.CommittedScan { return zfzResidualMemberScan() },
			func() *zfzPoolOps { return &zfzPoolOps{guid: "4341214828080666279"} },
			func(real string) string { return real }, storage.CodeDeviceIdentityMismatch},
		{"member identity pin drift", func() *storage.CommittedScan { return zfzDriftedMemberScan() },
			func() *zfzPoolOps { return &zfzPoolOps{guidErr: zpzObservedPoolAbsent()} },
			func(real string) string { return real }, storage.CodeDeviceIdentityMismatch},
		{"residual member absent from observation", func() *storage.CommittedScan { return zfzMemberGoneScan() },
			func() *zfzPoolOps { return &zfzPoolOps{guidErr: zpzObservedPoolAbsent()} },
			func(real string) string { return real }, errs.CodeNotFound},
		{"residual member carries a foreign pool signature", func() *storage.CommittedScan { return zfzForeignMemberScan() },
			func() *zfzPoolOps { return &zfzPoolOps{guidErr: zpzObservedPoolAbsent()} },
			func(real string) string { return real }, storage.CodeDeviceIdentityMismatch},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			// 完好世界的真实预览铸授权锚。
			previewer, db, record := zfzAssembleWithWipe(t,
				[]*storage.CommittedScan{zfMemberScan()}, &zfzPoolOps{}, &zfzSeqWipe{})
			plan, err := previewer.Preview(ctx, record.SpaceID)
			if err != nil {
				t.Fatalf("seed preview: %v", err)
			}
			zpzSeedRunningAttempt(t, db, record.SpaceID, plan.Anchor, membersJSON, `["8:17"]`)
			pools := c.pools()
			wipe := &zfzSeqWipe{receipt: storage.DestroyReceipt{Cleared: true}}
			resume := zpzAssembleOn(t, db,
				[]*storage.CommittedScan{c.world(), c.world(), c.world()}, pools, wipe)
			_, err = resume.Destroy(ctx, storage.ZFSDestroySpaceRequest{
				SpaceUID: record.SpaceID, Anchor: c.anchor(plan.Anchor), Confirm: true,
			})
			if !errs.Is(err, c.code) {
				t.Fatalf("resume err = %v, want typed %s", err, c.code)
			}
			if pools.destroyCalls != 0 || wipe.calls != 0 {
				t.Fatalf("a refused resume ran effects: pool %d wipes %d", pools.destroyCalls, wipe.calls)
			}
			rows := zpzAttemptRows(t, db, record.SpaceID)
			if len(rows) != 1 || rows[0].State != "RUNNING" {
				t.Fatalf("attempt row after a refused resume = %+v, want RUNNING", rows)
			}
			space, err := storage.GetSpace(ctx, db, record.SpaceID)
			if err != nil || space.Management != storage.ManagementManaged {
				t.Fatalf("space after a refused resume = %+v err=%v, want still Managed", space, err)
			}
		})
	}
}

// ===== naslo-b4p6d: 销毁续作 R3 的池身份读词形分诊 =====

// zfzChannel 是聚合通道替身(把真实 providers/zfs 动词面接到脚本化应答
// 上):销毁续作的池身份读必须走生产 poolGUIDProbe 的同一 stderr 分诊,
// 而非域侧替身直接给一个已折叠的结论。
type zfzChannel struct {
	results map[string]executil.Result
	calls   []string
}

func (c *zfzChannel) RunClass(_ context.Context, class string, _ []string) (executil.Result, error) {
	c.calls = append(c.calls, class)
	if r, ok := c.results[class]; ok {
		return r, nil
	}
	return executil.Result{ExitCode: 0}, nil
}

// RunClassConfirmed 实现 zfs.ConfirmChannel(naslo-hqxve 的 destroy 内容身份
// 门):脚本化应答与 RunClass 同一 results 映射——confirm 载荷(GUID)的
// 正确性由 helper 门钉测与 ops 投递钉测负责,本竖切只关心销毁链的域语义。
func (c *zfzChannel) RunClassConfirmed(_ context.Context, class string, _ []string, _ string) (executil.Result, error) {
	return c.RunClass(context.Background(), class, nil)
}

// zfzProviderDestroyer 组装「真实 providers/zfs 适配 + 域销毁器」的竖切
// (通道应答由 results 脚本化)。
func zfzProviderDestroyer(t *testing.T, db *sqlite.DB, scans []*storage.CommittedScan,
	results map[string]executil.Result, wipe storage.DestroyEffect) (*storage.ZFSSpaceDestroyer, *zfzChannel) {
	t.Helper()
	ch := &zfzChannel{results: results}
	ops, err := zfs.NewOpsVia(ch, vtMountTable{content: ""})
	if err != nil {
		t.Fatalf("zfs ops via channel: %v", err)
	}
	dops, err := zfs.NewDestroyOps(ops)
	if err != nil {
		t.Fatalf("zfs destroy ops: %v", err)
	}
	destroyer, err := storage.NewZFSSpaceDestroyer(db, &vtScanSource{scans: scans},
		dops, zfzRefs(), wipe, &vtInvalidator{}, zfzForeign{})
	if err != nil {
		t.Fatalf("assemble provider-backed zfs destroyer: %v", err)
	}
	return destroyer, ch
}

// zfzSeedRunningZFSDestroy 铸一条 RUNNING 尝试行:锚来自完好世界的真实
// 预览,成员钉 = 双成员签名世界(zfMemberScan 的分区行),零进度。
func zfzSeedRunningZFSDestroy(t *testing.T, db *sqlite.DB, spaceUID string) string {
	t.Helper()
	previewer, err := storage.NewZFSSpaceDestroyer(db,
		&vtScanSource{scans: []*storage.CommittedScan{zfMemberScan()}},
		&zfzPoolOps{}, zfzRefs(), &zfzSeqWipe{}, &vtInvalidator{}, zfzForeign{})
	if err != nil {
		t.Fatalf("preview destroyer: %v", err)
	}
	plan, err := previewer.Preview(context.Background(), spaceUID)
	if err != nil {
		t.Fatalf("seed preview: %v", err)
	}
	const membersJSON = `[{"majorMinor":"8:17","serial":"","sizeBytes":524288000},{"majorMinor":"8:33","serial":"","sizeBytes":419430400}]`
	zpzSeedRunningAttempt(t, db, spaceUID, plan.Anchor, membersJSON, `[]`)
	return plan.Anchor
}

// TestZFSDestroyResumePermissionDeniedIsNotAbsence(naslo-b4p6d,修前红):
// 崩溃于尝试行写入后、zpool destroy 发出前 → 重入时 zpool get 因权限类
// 失败非零退出。修前 probe 把一切非零退出折叠成 absent,R3 据此认为
// 「池效应已落地」,跳过 destroy 直接逐成员擦除在役池(绕过 zpool
// destroy 的 busy 数据集内核拒绝保护),随后结算。词形分诊后:
// permission denied 不是缺席证据,typed 拒绝、零成员擦除、零结算,
// 尝试行保持 RUNNING。
func TestZFSDestroyResumePermissionDeniedIsNotAbsence(t *testing.T) {
	ctx := context.Background()
	_, db, record := zfzAssembleWithWipe(t, []*storage.CommittedScan{zfMemberScan()},
		&zfzPoolOps{}, &zfzSeqWipe{})
	anchor := zfzSeedRunningZFSDestroy(t, db, record.SpaceID)

	wipe := &zfzSeqWipe{receipt: storage.DestroyReceipt{Cleared: true}}
	destroyer, ch := zfzProviderDestroyer(t, db,
		[]*storage.CommittedScan{zfMemberScan(), zfzBlankMemberScan()}, map[string]executil.Result{
			zfs.ClassPoolGet: {ExitCode: 1,
				Stderr: []byte("cannot open 'nsl-0123456789abcdef': permission denied\n")},
		}, wipe)

	_, err := destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: anchor, Confirm: true, Actor: "usr-operator",
	})
	var te *errs.Error
	if !errors.As(err, &te) || !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("resume err = %v, want typed DEPENDENCY_BLOCKED (a failed identity read is not absence)", err)
	}
	if errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("resume err = %v, a permission-denied read must not surface as proven absence (OBSERVATION_STALE)", err)
	}
	if wipe.calls != 0 {
		t.Fatalf("a permission-denied identity read erased %d member(s): %+v (the pool was never destroyed)", wipe.calls, wipe.requests)
	}
	for _, c := range ch.calls {
		if c == zfs.ClassPoolDestroy {
			t.Fatal("a permission-denied identity read sent zpool destroy")
		}
	}
	rows := zpzAttemptRows(t, db, record.SpaceID)
	if len(rows) != 1 || rows[0].State != "RUNNING" {
		t.Fatalf("attempt rows after the refused resume = %+v, want the RUNNING authorization intact", rows)
	}
	space, err := storage.GetSpace(ctx, db, record.SpaceID)
	if err != nil || space.Management != storage.ManagementManaged {
		t.Fatalf("space after the refused resume = %+v err=%v, want still Managed (zero settlement)", space, err)
	}
	records, err := storage.ListZFSRecords(ctx, db)
	if err != nil || len(records) != 1 {
		t.Fatalf("zfs records after the refused resume = %+v err=%v, want intact", records, err)
	}
}

// TestZFSDestroyResumeProvenAbsenceStillSettles(naslo-b4p6d 对照臂):
// 词形证实的缺席(实机 no-such-pool 形态)照常读作「池效应已落地」——
// 不重发 destroy,逐成员擦除收口并结算。
func TestZFSDestroyResumeProvenAbsenceStillSettles(t *testing.T) {
	ctx := context.Background()
	_, db, record := zfzAssembleWithWipe(t, []*storage.CommittedScan{zfMemberScan()},
		&zfzPoolOps{}, &zfzSeqWipe{})
	anchor := zfzSeedRunningZFSDestroy(t, db, record.SpaceID)

	wipe := &zfzSeqWipe{receipt: storage.DestroyReceipt{DeviceRef: "/dev/block/8:17", Cleared: true}}
	destroyer, ch := zfzProviderDestroyer(t, db,
		[]*storage.CommittedScan{zfMemberScan(), zfzBlankMemberScan()}, map[string]executil.Result{
			zfs.ClassPoolGet: {ExitCode: 1,
				Stderr: []byte("Cannot get properties of nsl-0123456789abcdef: no such pool available.\n")},
		}, wipe)

	if _, err := destroyer.Destroy(ctx, storage.ZFSDestroySpaceRequest{
		SpaceUID: record.SpaceID, Anchor: anchor, Confirm: true, Actor: "usr-operator",
	}); err != nil {
		t.Fatalf("resume over a proven-absent pool: %v", err)
	}
	for _, c := range ch.calls {
		if c == zfs.ClassPoolDestroy {
			t.Fatal("a proven-absent pool must not be re-destroyed")
		}
	}
	if wipe.calls != 2 {
		t.Fatalf("resume wipes = %d, want both members (the pin set)", wipe.calls)
	}
	final, err := storage.GetSpace(ctx, db, record.SpaceID)
	if err != nil || final.Management != storage.ManagementExternal {
		t.Fatalf("resumed space = %+v err=%v, want External (settled)", final, err)
	}
}
