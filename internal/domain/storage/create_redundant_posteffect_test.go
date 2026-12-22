package storage_test

// 冗余创建链效应后重观察的竖切钉测(naslo-0vl,naslo-w10 的缝随冗余链
// 同批接上):扫描源必须是生产形状的真协调器(DeviceScanCoordinator,
// 与 cmd/nasd 装配同一类型同一语义),聚合效应替身真实地改变可变世界
// (btrfs:聚合即格式化,两个成员盘落 btrfs 签名),效应与观察之间的
// 因果在测试内闭合。钉三条:
//
//   ① 聚合效应落盘后,「写后必观察」必须拿到效应后的重观察(见到新
//      后端身份)——纯年龄新鲜度会把效应前的 COMPLETE 原样复用,创建链
//      在真实后端永远无法结算(naslo-w10 在单盘链钉死的缺陷同构);
//   ② 同世代同成员二次 create 的空盘闸绝不能拿到效应前观察——陈旧的
//      空白观察会让闸放行第二次聚合效应,把已带签名的盘再覆盖一遍
//      (零二次聚合/格式化);
//   ③ 域级兜底:效应后的观察若采集不晚于退休水位线,一律 typed 拒
//      (观察面不诚实或合并了效应进行中的扫描时,「复用效应前观察」
//      确认新身份的路径被结构性堵死)。
//
// 真实 mdadm/LVM/Btrfs 动作归 tests/vm 腿;单元侧零真盘。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// peBtrfsEffect 是聚合效应替身:每次调用在可变世界里给每个成员真实落
// btrfs 签名(mkfs.btrfs 语义:聚合即格式化;重试 = 二次覆盖)并记录
// 全部调用。
type peBtrfsEffect struct {
	world *poWorld
	keys  map[string]string // 成员引用 → major:minor
	calls int
}

func (e *peBtrfsEffect) CreateRedundant(_ context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	e.calls++
	for _, ref := range req.Members {
		e.world.formatLands(e.keys[ref], "bfs-uuid", storage.BackendBtrfs)
	}
	return storage.RedundantCreateReceipt{
		Backend: storage.BackendBtrfs, Layout: storage.LayoutBtrfsRAID1,
		BackendIdentity: "bfs-uuid", DeviceRef: rdByUUID,
		Members: append([]string(nil), req.Members...),
	}, nil
}

// peWatermark 是携带固定水位线的 ScanInvalidator 替身(域级兜底钉测用;
// 回放式替身见 vtInvalidator,零值水位线不启用兜底)。
type peWatermark struct{ at time.Time }

func (f peWatermark) ForceRefresh() time.Time { return f.at }

// peRedundantAssemble 在真协调器上组装冗余创建器(生产装配形状:扫描源
// 与 ScanInvalidator 是同一个协调器实例)。
func peRedundantAssemble(t *testing.T, world *poWorld, effect storage.RedundantCreateEffect,
	mountPoint string) *storage.RedundantSpaceCreator {
	t.Helper()
	db := vtDB(t)
	coord := storage.NewDeviceScanCoordinator(&poMemStore{}, world, "boot-rd",
		storage.DeviceObserverBudgets{}, nil)
	keys := map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdByUUID: "8:16"}
	creator, err := storage.NewRedundantSpaceCreator(db, poScanSource{coord: coord}, effect,
		&vtFormat{}, // btrfs:mkfs 即格式化,上层格式化腿必须零调用
		vtRefs{keys: keys},
		coord, // ScanInvalidator:与扫描源同一协调器(生产装配形状)
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader:    vtMountTable{content: rdMountinfo(mountPoint, "8:16", "btrfs")},
			// naslo-fe1p:创建面挂载点钉根——注入临时父目录为根(二次
			// create 的 t.TempDir() 与首挂载点同父,严格在根内)。
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(keys),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
			Caller:             &vtCaller{},
			Stale:              coord, // 挂载效应的退休缝:与扫描源同一协调器(naslo-26k)
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble redundant creator: %v", err)
	}
	return creator
}

func peRedundantReq(mountPoint string) storage.CreateRedundantSpaceRequest {
	return storage.CreateRedundantSpaceRequest{
		Name: "btank", Layout: storage.LayoutBtrfsRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint,
	}
}

// TestRedundantCreateSettlesOnRealScanSource:聚合效应落盘后创建链在
// 生产形状扫描源上结算——重观察见新后端身份(①正面)。
func TestRedundantCreateSettlesOnRealScanSource(t *testing.T) {
	ctx := context.Background()
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk",
			SizeBytes: 500 << 20, WWN: "W-16", Serial: "S-16"},
		{MajorMinor: "8:32", Name: "sdc", DeviceType: "disk",
			SizeBytes: 400 << 20, WWN: "W-32", Serial: "S-32"},
	}}
	effect := &peBtrfsEffect{world: world, keys: map[string]string{rdRefA: "8:16", rdRefB: "8:32"}}
	mountPoint := t.TempDir() // 静态挂载表替身与请求共用同一点(挂载结算腿按它核对)
	creator := peRedundantAssemble(t, world, effect, mountPoint)

	out, err := creator.Create(ctx, peRedundantReq(mountPoint))
	if err != nil {
		t.Fatalf("redundant create on a production-shaped scan source must settle, got: %v", err)
	}
	if out.Binding.Provider != storage.BackendBtrfs || out.Binding.FsUUID != "bfs-uuid" {
		t.Fatalf("binding = %+v", out.Binding)
	}
	if out.Mount.State != storage.MountStateApplied {
		t.Fatalf("mount = %+v", out.Mount)
	}
	if effect.calls != 1 {
		t.Fatalf("aggregate effect calls = %d, want exactly one", effect.calls)
	}
	// 重观察真的发生了:效应前+效应后各一次(不是复用效应前的 COMPLETE)。
	if got := world.scanCount(); got != 2 {
		t.Fatalf("device observations = %d, want 2 (pre-effect + forced post-effect re-observation)", got)
	}
}

// TestSecondRedundantCreateNeverReaggregates:同世代同成员二次 create 被
// 空盘闸拒绝且绝不二次聚合(负向钉:陈旧观察击穿路径必须不存在)。
func TestSecondRedundantCreateNeverReaggregates(t *testing.T) {
	ctx := context.Background()
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk",
			SizeBytes: 500 << 20, WWN: "W-16", Serial: "S-16"},
		{MajorMinor: "8:32", Name: "sdc", DeviceType: "disk",
			SizeBytes: 400 << 20, WWN: "W-32", Serial: "S-32"},
	}}
	effect := &peBtrfsEffect{world: world, keys: map[string]string{rdRefA: "8:16", rdRefB: "8:32"}}
	mountPoint := t.TempDir() // 静态挂载表替身与请求共用同一点(挂载结算腿按它核对)
	creator := peRedundantAssemble(t, world, effect, mountPoint)

	req := peRedundantReq(mountPoint)
	if _, err := creator.Create(ctx, req); err != nil {
		t.Fatalf("first create must settle: %v", err)
	}

	// 二次 create:成员已带 btrfs 签名(效应落盘的世界),空盘闸必须拒。
	again := req
	again.Name = "btank-again"
	again.MountPoint = t.TempDir()
	_, err := creator.Create(ctx, again)
	if !errs.Is(err, storage.CodeDeviceIdentityMismatch) {
		t.Fatalf("second create err = %v, want DEVICE_IDENTITY_MISMATCH", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != "DEVICE_NO_LONGER_BLANK" {
		t.Fatalf("second create reason = %v, want DEVICE_NO_LONGER_BLANK", e)
	}
	if effect.calls != 1 {
		t.Fatalf("second create re-aggregated signed members: %d effect calls, want 1", effect.calls)
	}
	// 闸消费的是台账里的新鲜观察(效应后那份),不需要第三次观察。
	if got := world.scanCount(); got != 2 {
		t.Fatalf("device observations = %d, want still 2 (the gate consumes the fresh ledger row)", got)
	}
}

// TestRedundantPostObservationMustPostdateWaterline:域级兜底——效应后
// 拿到的观察若采集不晚于退休水位线,typed OBSERVATION_STALE,即使该观察
// 已"确认"了新身份(观察面不诚实/合并效应进行中扫描时,复用路径堵死)。
func TestRedundantPostObservationMustPostdateWaterline(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	blank := *rdBlankScan()
	after := *vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
		vtDisk("8:16", "sdb", "bfs-uuid", "W-16", "S-16", "btrfs", 500<<20),
		vtDisk("8:32", "sdc", "bfs-uuid", "W-32", "S-32", "btrfs", 400<<20),
	}, nil, []string{"254:1"})
	collected := time.Now()
	blank.CollectedAt = collected.Add(-time.Minute)
	after.CollectedAt = collected // 效应"进行中"采集的观察:早于水位线
	effect := &vtRedundantEffect{Receipt: storage.RedundantCreateReceipt{
		Backend: storage.BackendBtrfs, Layout: storage.LayoutBtrfsRAID1,
		BackendIdentity: "bfs-uuid", DeviceRef: rdByUUID,
		Members: []string{rdRefA, rdRefB},
	}}
	db := vtDB(t)
	keys := map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdByUUID: "8:16"}
	creator, err := storage.NewRedundantSpaceCreator(db,
		&vtScanSource{scans: []*storage.CommittedScan{&blank, &after}},
		effect, &vtFormat{}, vtRefs{keys: keys},
		peWatermark{at: collected.Add(time.Minute)}, // 退休水位线晚于效应后观察的采集时刻
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader:    vtMountTable{content: rdMountinfo(mountPoint, "8:16", "btrfs")},
			// naslo-fe1p:创建面挂载点钉根——注入临时父目录为根。
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(keys),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab(""),
			Caller:             &vtCaller{},
			Stale:              peWatermark{at: collected.Add(time.Minute)},
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	_, err = creator.Create(ctx, peRedundantReq(mountPoint))
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE (a pre-waterline observation cannot confirm the post-effect world)", err)
	}
	if effect.calls != 1 {
		t.Fatalf("effect calls = %d, want exactly one (the refusal never retries)", effect.calls)
	}
	spaces, errE := storage.ListSpaces(ctx, db)
	if errE != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero ledger rows (拒绝即不写)", spaces, errE)
	}
}
