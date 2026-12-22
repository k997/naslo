package storage

// 销毁链接入 create 族串行闸的钉测(naslo-3bcc):修前销毁链与 create 的
// 互斥只由「绑定行在擦除全程在场」的隐式事实间接保证——销毁预检依赖
// 绑定行定位目标,创建链的空白闸看见绑定签名;绑定行语义一变(或聚合
// 销毁的第一成员已擦、绑定行仍在但世界已变)互斥即失。修后销毁链在
// 预检结算成员集的同一刻显式占用成员集设备键,与创建/迁移/初始化链同
// 一张装配闸:重叠设备集上跨链的破坏性效应(wipe vs mkfs)互斥,后到者
// typed OPERATION_IN_PROGRESS。
//
// 并发竖切确定性:销毁链停在第二成员擦除效应在飞(阻塞替身,entered/
// release 通道,无 sleep、无轮询);此刻成员 A 已真实回空白(效应替身
// 在放行前真实改变世界,观察者现读——create_gate_test.go 同款因果闭合
// 纪律),一个以成员 A 为目标的新建创建链在修前能过全部四拒腿并把
// mkfs 打进在飞销毁的作用域(红:第二破坏性效应);修后在闸口 typed
// 拒绝、零观察消费、零效应、零台账。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"sync"
	"testing"

	"naslo/internal/errs"
)

// 销毁器构造的闸三腿(fail-closed 与缺省自带,createGateOrOwn 同规)。
func TestNewSpaceDestroyerSerialGateConstruction(t *testing.T) {
	db := mustOpenDB(t)
	src := &fakeScanSource{scans: []*CommittedScan{wipedScan()}}
	destroy := &fakeDestroyEffect{receipt: DestroyReceipt{DeviceRef: "/dev/block/8:16", Cleared: true}}
	pre, err := NewDestroyPrechecker(db, src, &fakeRefResolver{keys: map[string]string{}}, testForeignSource{})
	if err != nil {
		t.Fatalf("assemble prechecker: %v", err)
	}
	opts, _ := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n"}

	// 不传 = 自带私有实例(闸永不缺席,单链互斥不缺席)。
	own, err := NewSpaceDestroyer(db, src, destroy, &fakeInvalidator{}, pre, opts)
	if err != nil {
		t.Fatalf("default constructor: %v", err)
	}
	if own.SerialGate() == nil {
		t.Fatal("the destroyer must always carry a serial gate")
	}
	// 显式 nil = 部署错误(fail-closed,不静默回落私有实例)。
	if _, err := NewSpaceDestroyer(db, src, destroy, &fakeInvalidator{}, pre, opts, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("explicit nil gate err = %v, want typed INTERNAL", err)
	}
	// 显式实例 = 装配共享(SerialGate 观测缝可验)。
	gate := NewCreateSerialGate()
	shared, err := NewSpaceDestroyer(db, src, destroy, &fakeInvalidator{}, pre, opts, gate)
	if err != nil {
		t.Fatalf("shared constructor: %v", err)
	}
	if shared.SerialGate() != gate {
		t.Fatal("the destroyer must hold exactly the injected gate instance")
	}
}

// gateWorldDestroy 是并发竖切的可变聚合世界:成员 A(8:16)/B(8:32)
// 同带 agg-fs;效应替身在擦除时真实改变世界,扫描源每次现读世界
// (FreshScan 语义:观察是当下的真实,不是回放)。
type gateWorldDestroy struct {
	mu     sync.Mutex
	aWiped bool
	bWiped bool
}

func (w *gateWorldDestroy) member(mm, name, serial string, wiped bool) ObservedDevice {
	if wiped {
		return gateObsDevice(mm, name, "", "", serial, "", 1<<40)
	}
	return gateObsDevice(mm, name, "agg-fs", "", serial, "btrfs", 1<<40)
}

func (w *gateWorldDestroy) wipeA() { w.mu.Lock(); w.aWiped = true; w.mu.Unlock() }
func (w *gateWorldDestroy) wipeB() { w.mu.Lock(); w.bWiped = true; w.mu.Unlock() }

func (w *gateWorldDestroy) scan() *CommittedScan {
	w.mu.Lock()
	defer w.mu.Unlock()
	devices := []ObservedDevice{w.member("8:16", "sdb", "S-16", w.aWiped), w.member("8:32", "sdd", "S-32", w.bWiped)}
	var mounts []ObservedDeviceMount
	if !w.aWiped {
		mounts = append(mounts, ObservedDeviceMount{Device: "8:16", MountPoint: aggMountPoint, Fstype: "btrfs"})
	}
	if !w.bWiped {
		mounts = append(mounts, ObservedDeviceMount{Device: "8:32", MountPoint: aggMountPoint, Fstype: "btrfs"})
	}
	return gateScan(DeviceCoverageComplete, devices, mounts, []string{"254:1"})
}

// gateWorldScanSource 是世界现读型观察源:每次调用产出当下的世界
// (总是新鲜——并发竖切的因果由世界的真实变化闭合,不由回放序)。
type gateWorldScanSource struct {
	w     *gateWorldDestroy
	calls int
}

func (s *gateWorldScanSource) FreshScan(context.Context) (*CommittedScan, bool, error) {
	s.calls++
	return s.w.scan(), true, nil
}

// gateBlockingWipe 是阻塞擦除效应替身:第 1 笔调用真实擦除成员 A 并
// 返回收据;第 2 笔(成员 B)进入即发签并阻塞到 release 关闭,放行后
// 真实擦除成员 B 再返回收据——「第二成员效应在飞」的确定性窗口。
type gateBlockingWipe struct {
	world   *gateWorldDestroy
	entered chan struct{}
	release chan struct{}
	calls   int
}

func (f *gateBlockingWipe) WipeDevice(_ context.Context, req DestroyRequest) (DestroyReceipt, error) {
	f.calls++
	switch f.calls {
	case 1:
		f.world.wipeA()
	default:
		f.entered <- struct{}{}
		<-f.release
		f.world.wipeB()
	}
	return DestroyReceipt{DeviceRef: "/dev/block/" + req.MajorMinor, Cleared: true}, nil
}

// TestDestroyInFlightHoldsMemberKeysAndRefusesConcurrentCreate 是并发
// 竖切:双成员聚合销毁停在第二成员擦除在飞,此刻成员 A 已回空白、绑定
// 行仍在(台账结算段未到)——一个以成员 A 为目标的新建创建链(共享同
// 一张装配闸)必须在闸口 typed OPERATION_IN_PROGRESS 拒绝、零观察消费、
// 零效应、零台账;销毁链放行后照常收敛,闸键全清(串行重放的路开着)。
func TestDestroyInFlightHoldsMemberKeysAndRefusesConcurrentCreate(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	space, rec, _ := seedAggregateSpace(t, db)

	gate := NewCreateSerialGate()
	world := &gateWorldDestroy{}
	src := &gateWorldScanSource{w: world}
	wipe := &gateBlockingWipe{world: world, entered: make(chan struct{}, 4), release: make(chan struct{})}
	refs := &fakeRefResolver{keys: map[string]string{aggRecordDevice: "8:16"}}
	pre, err := NewDestroyPrechecker(db, src, refs, testForeignSource{})
	if err != nil {
		t.Fatalf("assemble prechecker: %v", err)
	}
	opts, _ := settleOpts(testFstab)
	opts.Reader = &seqMountReader{tables: []string{aggAnonMountTable, aggUmountedTable}}
	opts.StatTarget = aggStatTarget
	opts.LstatDevice = aggLstat
	d, err := NewSpaceDestroyer(db, src, wipe, &fakeInvalidator{}, pre, opts, gate)
	if err != nil {
		t.Fatalf("new destroyer: %v", err)
	}

	plan, err := d.Preview(ctx, space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := d.Destroy(ctx, DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
		done <- err
	}()
	<-wipe.entered // 第二成员效应在飞:预检/闸/卸载腿已过,成员 A 已擦。

	// 后到者:以成员 A(此刻已回空白)为目标的新建创建链,共享同一闸。
	createSrc := &gateWorldScanSource{w: world}
	format := &fakeFormatEffect{receipt: FormatReceipt{DeviceRef: testDeviceRef, FSType: "ext4", FSUUID: "fresh-fs"}}
	creator, err := NewSingleDiskCreator(db, createSrc, format,
		&fakeRefResolver{keys: map[string]string{testDeviceRef: "8:16"}},
		&fakeInvalidator{},
		MountApplyOptions{
			FSTabPath:          "/etc/fstab",
			Reader:             fakeMountReader{content: aggSettledTable},
			SpacesMountRoot:    "/mnt",
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice: func(p string) (os.FileInfo, error) {
				if p == testDeviceRef {
					return fakeBlock("wwn-W-16", 8, 16), nil
				}
				return nil, fs.ErrNotExist
			},
			StatTarget: os.Stat,
			Caller:     &recordingCaller{},
			Stale:      &fakeInvalidator{},
		}, noNestedMounts, gate)
	if err != nil {
		t.Fatalf("assemble creator: %v", err)
	}
	_, err = creator.Create(ctx, CreateSingleDiskRequest{
		Name: "tank2", DeviceMajorMinor: "8:16", DeviceRef: testDeviceRef,
		MountPoint: "/mnt/tank2", FSType: "ext4",
	})
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("concurrent create err = %v, want typed OPERATION_IN_PROGRESS", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["device"] != "8:16" {
		t.Fatalf("refusal must name the conflicting member key, got %+v", e)
	}
	// 零效应 + 零观察消费(被拒者连扫描配额都不消耗)+ 零台账。
	if len(format.calls) != 0 || createSrc.calls != 0 {
		t.Fatalf("the gate-refused create consumed scan %d or ran format %v", createSrc.calls, format.calls)
	}
	spaces, err := ListSpaces(ctx, db)
	if err != nil || len(spaces) != 1 {
		t.Fatalf("spaces = %+v err=%v, want exactly the agg space (败者零台账行)", spaces, err)
	}

	// 修后新事实:在飞的销毁持有全体成员键(互斥不再寄居绑定行)。
	if !gate.IsHeld("8:16") || !gate.IsHeld("8:32") {
		t.Fatal("the in-flight destroy must hold every member key on the shared gate")
	}

	// 销毁链不受扰:放行后照常收敛(第二成员擦除、写后必观察、台账结算)。
	close(wipe.release)
	if err := <-done; err != nil {
		t.Fatalf("destroy after the interleave: %v", err)
	}
	if wipe.calls != 2 {
		t.Fatalf("wipe calls = %d, want exactly one per member", wipe.calls)
	}
	final, err := GetSpace(ctx, db, space.UID)
	if err != nil || final.Management != ManagementExternal {
		t.Fatalf("space = %+v err=%v, want External after the undisturbed destroy", final, err)
	}
	if _, err := GetBinding(ctx, db, space.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding err = %v, want NOT_FOUND after the destroy", err)
	}
	got, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("mount record = %s err=%v, want REMOVED", got.State, err)
	}
	// 链出口释放:键全清,串行重放的路开着(占用即可证,create_gate.go
	// 「幂等重放不误伤」同款正腿)。
	if gate.IsHeld("8:16") || gate.IsHeld("8:32") {
		t.Fatal("the settled destroy must release every member key")
	}
	if release, err := gate.Acquire([]string{"8:16", "8:32"}); err != nil {
		t.Fatalf("serial re-acquire after settle: %v", err)
	} else {
		release()
	}
}
