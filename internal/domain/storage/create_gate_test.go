package storage_test

// create 族进程内串行闸钉测(naslo-dvd6,architecture.md §9「同一设备、
// 后端配置或任务的冲突动作串行」):
//
//   - 同设备并发破坏性创建必须恰好一次效应:两个 goroutine 经同一生产
//     形状的扫描源(真 DeviceScanCoordinator)消费同一笔 COMPLETE 空白
//     观察(缺陷链:四拒腿同时放行,效应各执行一次),先到者效应在飞
//     期间后到者必须 typed OPERATION_IN_PROGRESS 拒绝、零台账行;
//   - 成员集重叠的并发冗余创建同规(单盘链与冗余链同一张闸语义);
//   - 串行重放(前一请求完全结束后的显式重发)不得被闸误伤——重放的
//     拒绝走既有空盘闸语义(DEVICE_NO_LONGER_BLANK),效应后二次创建
//     的防线在 create_disk_posteffect_test.go 已钉,本文件钉的是「闸
//     不把串行重放读成并发冲突」。
//
// 先红后修(工程纪律):并发回归测试在闸落地前对当前代码运行必红——
// 红输出逐字存档 /tmp/dvd6-red.txt;闸接线后全绿。效应与观察的因果在
// 可变世界内闭合(效应替身在放行后真实改变 poWorld,观察者现读),
// 阻塞效应替身提供确定性的「先到者在飞」窗口,无 sleep、无轮询。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// dvdBlockingFormat 是并发测试的格式化效应替身:进入即发签并阻塞到
// release 关闭——先到者此刻已过四拒腿闸、效应在飞(闸若在必持锁)。
// 放行后在世界里真实落签名(mkfs 语义:效应与观察的因果闭合)。
type dvdBlockingFormat struct {
	mu      sync.Mutex
	calls   int
	entered chan struct{} // buffered:每次调用非阻塞发一签
	release chan struct{} // close 放行全部在飞调用
	world   *poWorld
	uuid    string
}

func (f *dvdBlockingFormat) FormatDevice(_ context.Context, req storage.FormatRequest) (storage.FormatReceipt, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	f.entered <- struct{}{}
	<-f.release
	f.world.formatLands(req.MajorMinor, f.uuid, req.FSType)
	return storage.FormatReceipt{DeviceRef: req.DeviceRef, FSType: req.FSType, FSUUID: f.uuid}, nil
}

func (f *dvdBlockingFormat) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// dvdBlockingAgg 是并发测试的聚合效应替身(冗余链):进入即发签并阻塞
// 到 release 关闭;放行后在世界里真实落地(成员带阵列签名 + 聚合器带
// 上层文件系统身份,产线真形见 TestRedundantMDADMVerticalChain)。
type dvdBlockingAgg struct {
	mu      sync.Mutex
	calls   int
	entered chan struct{}
	release chan struct{}
	world   *poWorld
	Receipt storage.RedundantCreateReceipt
}

func (e *dvdBlockingAgg) CreateRedundant(_ context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	e.mu.Lock()
	e.calls++
	e.mu.Unlock()
	e.entered <- struct{}{}
	<-e.release
	dvdRaidLands(e.world, req.Members, e.Receipt.BackendIdentity)
	return e.Receipt, nil
}

func (e *dvdBlockingAgg) callCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls
}

// dvdRaidLands 在世界里真实落地 mdadm 聚合(mkadm --create 语义:成员盘
// 带阵列签名,聚合器 md0 带上层文件系统身份;产线真形见
// TestRedundantMDADMVerticalChain 的 after 观察)。poWorld 的锁在同包内
// 直接复用,不另立世界类型。
func dvdRaidLands(world *poWorld, members []string, backendIdentity string) {
	world.mu.Lock()
	defer world.mu.Unlock()
	for i := range world.devices {
		for _, ref := range members {
			if world.devices[i].Name == raidMemberName(ref) {
				world.devices[i].UUID = ""
				world.devices[i].Fstype = "linux_raid_member"
			}
		}
	}
	world.devices = append(world.devices, storage.ObservedDevice{
		MajorMinor: "9:0", Name: "md0", DeviceType: "raid1", ParentMajorMinor: "8:16",
		SizeBytes: 400 << 20, UUID: backendIdentity, Fstype: "ext4",
	})
}

// raidMemberName 把稳定引用映射回观察面的设备名(替身世界按名找成员)。
func raidMemberName(ref string) string {
	switch ref {
	case rdRefA:
		return "sdb"
	case rdRefB:
		return "sdc"
	}
	return ref
}

// TestCreateSerialGateOverlappingDeviceSets 是闸本身的钉测:粒度=键集
// 有交集即互斥;不相交集合并行合法;链出口释放后可再占(串行重放的
// 前提);拒绝零占用(拒绝的请求不占住任何键)。
func TestCreateSerialGateOverlappingDeviceSets(t *testing.T) {
	g := storage.NewCreateSerialGate()
	releaseA, err := g.Acquire([]string{"8:16"})
	if err != nil {
		t.Fatalf("acquire {8:16}: %v", err)
	}
	// 重叠:任一键命中即拒,typed OPERATION_IN_PROGRESS 带冲突设备键。
	_, err = g.Acquire([]string{"8:32", "8:16"})
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("overlapping acquire err = %v, want typed OPERATION_IN_PROGRESS", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["device"] != "8:16" {
		t.Fatalf("refusal must name the conflicting device key, got %+v", e)
	}
	if !g.IsHeld("8:16") || g.IsHeld("8:32") {
		t.Fatalf("held = 8:16:%v 8:32:%v, want only the holder's keys held", g.IsHeld("8:16"), g.IsHeld("8:32"))
	}
	// 不相交:并行合法。
	releaseB, err := g.Acquire([]string{"8:32", "8:48"})
	if err != nil {
		t.Fatalf("disjoint acquire: %v", err)
	}
	releaseA()
	releaseB()
	// 释放后可再占:串行重放不受前一请求影响。
	releaseC, err := g.Acquire([]string{"8:16"})
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	releaseC()
	// release 幂等安全(链出口 defer 与显式收尾叠加不重复删)。
	releaseA()
	if g.IsHeld("8:16") {
		t.Fatal("double release must not leave the key held")
	}
}

// TestCreateSerialGateDuplicateKeysCollapse:同请求键集内重复键去重,
// 不因双计数把释放语义写歪。
func TestCreateSerialGateDuplicateKeysCollapse(t *testing.T) {
	g := storage.NewCreateSerialGate()
	release, err := g.Acquire([]string{"8:16", "8:16", "8:32"})
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	release()
	if g.IsHeld("8:16") || g.IsHeld("8:32") {
		t.Fatal("release must clear every key of the collapsed set")
	}
}

// TestCreatorsRejectNilSerialGate:显式 nil 闸是部署错误(fail-closed,
// 不静默回落私有实例);不传 = 自带,SerialGate 观测缝可验。
func TestCreatorsRejectNilSerialGate(t *testing.T) {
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
	if _, err := storage.NewSingleDiskCreator(vtDB(t), &vtScanSource{}, &vtFormat{},
		vtRefs{}, &vtInvalidator{}, opts, vtNoNestedMounts, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("single-disk nil gate err = %v, want typed INTERNAL", err)
	}
	if _, err := storage.NewRedundantSpaceCreator(vtDB(t), &vtScanSource{}, &vtRedundantEffect{},
		&vtFormat{}, vtRefs{}, &vtInvalidator{}, opts, vtNoNestedMounts, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("redundant nil gate err = %v, want typed INTERNAL", err)
	}
	// 不传 = 自带私有实例(闸永不缺席)。
	c, err := storage.NewSingleDiskCreator(vtDB(t), &vtScanSource{}, &vtFormat{},
		vtRefs{}, &vtInvalidator{}, opts, vtNoNestedMounts)
	if err != nil {
		t.Fatalf("default constructor: %v", err)
	}
	if c.SerialGate() == nil {
		t.Fatal("creator must always carry a serial gate")
	}
}

func TestConcurrentSingleDiskCreatesOnSameDeviceSerialize(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	db := vtDB(t)
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk",
			SizeBytes: 1 << 40, WWN: "W-16", Serial: "S-16"},
	}}
	coord := storage.NewDeviceScanCoordinator(&poMemStore{}, world, "boot-dvd",
		storage.DeviceObserverBudgets{}, nil)
	format := &dvdBlockingFormat{
		entered: make(chan struct{}, 4),
		release: make(chan struct{}),
		world:   world,
		uuid:    "dvd-fs",
	}
	creator, err := storage.NewSingleDiskCreator(db, poScanSource{coord: coord}, format,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}},
		coord, // ScanInvalidator:与扫描源同一协调器(生产装配形状)
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader: vtMountTable{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
				"23 1 8:16 / " + mountPoint + " rw - ext4 /dev/sdb1 rw\n"},
			// naslo-fe1p:创建面挂载点钉根——注入临时父目录为根,幂等重放
			// 的第二个 t.TempDir() 同样严格在根内。
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(map[string]string{vtDeviceRef: "8:16"}),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
			Caller:             &vtCaller{},
			Stale:              coord, // 挂载效应的退休缝:与扫描源同一协调器(naslo-26k)
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble creator: %v", err)
	}
	req := storage.CreateSingleDiskRequest{
		Name: "tank", DeviceMajorMinor: "8:16",
		DeviceRef:   vtDeviceRef,
		ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		MountPoint: mountPoint, FSType: "ext4",
	}

	// 先到者:创建进到效应并阻塞(已过四拒腿闸,效应在飞)。
	winner := make(chan error, 1)
	go func() { _, err := creator.Create(ctx, req); winner <- err }()
	<-format.entered

	// 后到者:同盘并发创建。此刻效应未落盘、台账无行、台账最新 COMPLETE
	// 仍是同一笔空白观察——缺陷链正是两请求各自消费它、四拒腿同时放行。
	// 串行闸语义(修后):typed OPERATION_IN_PROGRESS 拒绝;缺陷行为
	// (修前):第二个格式化效应被发起。
	loser := make(chan error, 1)
	go func() { _, err := creator.Create(ctx, req); loser <- err }()
	select {
	case err := <-loser:
		// 串行闸路径:败者 typed 拒绝。
		close(format.release)
		if werr := <-winner; werr != nil {
			t.Fatalf("winner create: %v", werr)
		}
		if !errs.Is(err, errs.CodeOperationInProgress) {
			t.Fatalf("concurrent create err = %v, want typed OPERATION_IN_PROGRESS", err)
		}
	case <-format.entered:
		// 缺陷路径:第二个破坏性效应被发起(红证据,逐字存档)。
		close(format.release)
		<-winner
		t.Fatalf("second create on device 8:16 reached the format effect: %d destructive effects were issued against one blank disk; same-device concurrent creates are not serialized",
			format.callCount())
	}

	if got := format.callCount(); got != 1 {
		t.Fatalf("format effects = %d, want exactly 1", got)
	}
	spaces, err := storage.ListSpaces(ctx, db)
	if err != nil {
		t.Fatalf("list spaces: %v", err)
	}
	if len(spaces) != 1 {
		t.Fatalf("spaces = %+v, want exactly the winner's row (败者零台账行)", spaces)
	}

	// 幂等重放不误伤:胜者完全结束后,同盘的显式重发(新名称/新挂载点)
	// 不得被串行闸拒为 OPERATION_IN_PROGRESS——它的拒绝走既有空盘闸
	// (盘已带 dvd-fs 签名,空白假定破)。
	replay := req
	replay.Name = "tank-again"
	replay.MountPoint = t.TempDir()
	_, err = creator.Create(ctx, replay)
	if errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatal("serial replay after the winner finished must not be refused by the create serial gate")
	}
	if !errs.Is(err, storage.CodeDeviceIdentityMismatch) {
		t.Fatalf("serial replay err = %v, want the blank-disk gate refusal (DEVICE_IDENTITY_MISMATCH)", err)
	}
	if got := format.callCount(); got != 1 {
		t.Fatalf("serial replay reformatted the signed disk: %d format calls, want 1", got)
	}
}

func TestConcurrentRedundantCreatesOnOverlappingMembersSerialize(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	db := vtDB(t)
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 500 << 20, WWN: "W-16", Serial: "S-16"},
		{MajorMinor: "8:32", Name: "sdc", DeviceType: "disk", SizeBytes: 400 << 20, WWN: "W-32", Serial: "S-32"},
	}}
	coord := storage.NewDeviceScanCoordinator(&poMemStore{}, world, "boot-dvd-rd",
		storage.DeviceObserverBudgets{}, nil)
	effect := &dvdBlockingAgg{
		entered: make(chan struct{}, 4),
		release: make(chan struct{}),
		world:   world,
		Receipt: storage.RedundantCreateReceipt{
			Backend: storage.BackendMDADM, Layout: storage.LayoutMDADMRAID1,
			BackendIdentity: "4da886f9:7b153b10:161612e9:d8c0f6eb",
			DeviceRef:       rdRefM,
			Members:         []string{rdRefA, rdRefB},
		},
	}
	format := &vtFormat{Receipt: storage.FormatReceipt{DeviceRef: rdRefM, FSType: "ext4", FSUUID: "4da886f9:7b153b10:161612e9:d8c0f6eb"}}
	creator, err := storage.NewRedundantSpaceCreator(db, poScanSource{coord: coord}, effect, format,
		vtRefs{keys: map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"}},
		coord,
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader:    vtMountTable{content: rdMountinfo(mountPoint, "9:0", "ext4")},
			// naslo-fe1p:创建面挂载点钉根——注入临时父目录为根。
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"}),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab(""),
			Caller:             &vtCaller{},
			Stale:              coord,
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble redundant creator: %v", err)
	}
	req := storage.CreateRedundantSpaceRequest{
		Name: "vault", Layout: storage.LayoutMDADMRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint, FSType: "ext4",
	}

	winner := make(chan error, 1)
	go func() { _, err := creator.Create(ctx, req); winner <- err }()
	<-effect.entered

	loser := make(chan error, 1)
	go func() { _, err := creator.Create(ctx, req); loser <- err }()
	select {
	case err := <-loser:
		close(effect.release)
		if werr := <-winner; werr != nil {
			t.Fatalf("winner redundant create: %v", werr)
		}
		if !errs.Is(err, errs.CodeOperationInProgress) {
			t.Fatalf("concurrent redundant create err = %v, want typed OPERATION_IN_PROGRESS", err)
		}
	case <-effect.entered:
		close(effect.release)
		<-winner
		t.Fatalf("second create on members 8:16+8:32 reached the aggregation effect: %d destructive aggregations were issued against the same blank members; overlapping concurrent redundant creates are not serialized",
			effect.callCount())
	}

	if got := effect.callCount(); got != 1 {
		t.Fatalf("aggregation effects = %d, want exactly 1", got)
	}
	spaces, err := storage.ListSpaces(ctx, db)
	if err != nil {
		t.Fatalf("list spaces: %v", err)
	}
	if len(spaces) != 1 {
		t.Fatalf("spaces = %+v, want exactly the winner's row (败者零台账行)", spaces)
	}
}
