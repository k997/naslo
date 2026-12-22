package storage

// 销毁效应端口与销毁执行链钉测（naslo-eh4）：确认门（无确认零效应）、
// 决策锚复核（预览后世界变过 409）、擦除效应恰好一次、写后必观察
// （水位线 + 签名缺席）、台账结算（拒绝/结果不明零台账行）。全链零真盘
// （效应/观察/命令面全注入替身,与创建链钉测同一纪律）。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/sqlite"
)

// fakeDestroyEffect 是销毁效应替身:记录调用(含证据请求),回放收据或
// 错误。
type fakeDestroyEffect struct {
	calls    int
	requests []DestroyRequest
	receipt  DestroyReceipt
	err      error
	failAt   int
	failErr  error
}

func (f *fakeDestroyEffect) WipeDevice(_ context.Context, req DestroyRequest) (DestroyReceipt, error) {
	f.calls++
	f.requests = append(f.requests, req)
	if f.failAt == f.calls && f.failErr != nil {
		return DestroyReceipt{}, f.failErr
	}
	if f.err != nil {
		return DestroyReceipt{}, f.err
	}
	return f.receipt, nil
}

// destroyScanAt 是一块在管数据盘的 COMPLETE 扫描:8:16 携带 pool-fs
// (ext4),挂载在 mountPoint(挂载中的盘是销毁对象的预期状态),控制面在
// 254:1。
func destroyScanAt(mountPoint string) *CommittedScan {
	bound := blankTank()
	bound.UUID = "pool-fs"
	bound.Fstype = "ext4"
	return gateScan(DeviceCoverageComplete, []ObservedDevice{bound},
		[]ObservedDeviceMount{{Device: "8:16", MountPoint: mountPoint, Fstype: "ext4"}}, []string{"254:1"})
}

// wipedScan 是擦除后世界的 COMPLETE 扫描:同一块盘,签名缺席(回到空白
// 合格盘),挂载退场。
func wipedScan() *CommittedScan {
	return gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"})
}

// wipedScanWith 造效应后扫描:目标盘空白,旁观盘原样在场。
func wipedScanWith(other ObservedDevice) *CommittedScan {
	return gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank(), other}, nil, []string{"254:1"})
}

// seedDestroyableSpace 造一个可销毁空间:Managed + single-disk 绑定
// (fs_uuid pool-fs,W-16/S-16,path=真实临时目录)+ 挂载记录
// (settle=false → PENDING;settle=true → APPLIED,fstab 腿全缝注入)。
// 返回挂载点(扫描夹具以同一路径构造占用事实)。
func seedDestroyableSpace(t *testing.T, db *sqlite.DB, settle bool) (Space, MountRecord, string) {
	t.Helper()
	ctx := context.Background()
	mountPoint := t.TempDir() // SettleMount 的目标 stat 腿走真实 os.Stat
	space := mustCreateSpace(t, db, "tank")
	if _, err := AdoptSpace(ctx, db, space.UID, space.EntityVersion,
		BindingSpec{Provider: ProviderSingleDisk, FsUUID: "pool-fs", WWN: "W-16", Serial: "S-16", Path: mountPoint}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	rec, err := RecordMount(ctx, db, RecordMountSpec{SpaceID: space.UID,
		Device: testDeviceRef, MountPoint: mountPoint, FSType: "ext4"})
	if err != nil {
		t.Fatalf("seed mount record: %v", err)
	}
	if settle {
		opts := MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader: fakeMountReader{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
				"23 1 8:16 / " + mountPoint + " rw - ext4 /dev/sdb1 rw\n"},
			LstatDevice: func(p string) (os.FileInfo, error) {
				if p == testDeviceRef {
					return fakeBlock("sdb", 8, 16), nil
				}
				return nil, fs.ErrNotExist
			},
			StatTarget: os.Stat,
			ReadFstab:  fakeFstabReader(testFstab),
			Caller:     &recordingCaller{},
			Stale:      &fakeInvalidator{},
		}
		if _, _, err := SettleMount(ctx, db, rec.UID, opts); err != nil {
			t.Fatalf("seed settle mount: %v", err)
		}
		rec, err = GetMountRecord(ctx, db, rec.UID)
		if err != nil || rec.State != MountStateApplied {
			t.Fatalf("seed record state = %s err=%v, want APPLIED", rec.State, err)
		}
	}
	return space, rec, mountPoint
}

// newTestDestroyer 在 db 之上组装一套全缝注入的销毁器(scans 按
// FreshScan 调用序回放:预览 → 执行期预检 → 效应后重观察)。
func newTestDestroyer(t *testing.T, db *sqlite.DB, foreign testForeignSource, scans ...*CommittedScan) (*SpaceDestroyer, *fakeScanSource, *fakeDestroyEffect, *fakeInvalidator, *recordingCaller) {
	t.Helper()
	src := &fakeScanSource{scans: scans}
	destroy := &fakeDestroyEffect{receipt: DestroyReceipt{DeviceRef: "/dev/block/8:16", Cleared: true}}
	refs := &fakeRefResolver{keys: map[string]string{testDeviceRef: "8:16"}}
	pre, err := NewDestroyPrechecker(db, src, refs, foreign)
	if err != nil {
		t.Fatalf("assemble prechecker: %v", err)
	}
	opts, caller := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n"}
	d, err := NewSpaceDestroyer(db, src, destroy, &fakeInvalidator{}, pre, opts)
	if err != nil {
		t.Fatalf("new destroyer: %v", err)
	}
	return d, src, destroy, d.stale.(*fakeInvalidator), caller
}

// 销毁是最高危动词:无确认 typed 428、零效应、台账零变更
// (so9.5 reset 确认门先例)。
func TestDestroyRequiresConfirmation(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, mp := seedDestroyableSpace(t, db, false)
	d, _, destroy, _, _ := newTestDestroyer(t, db, testForeignSource{}, destroyScanAt(mp))
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor})
	if !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("err = %v, want PRECONDITION_REQUIRED", err)
	}
	if destroy.calls != 0 {
		t.Fatalf("an unconfirmed destroy must not run the effect: %v", destroy.requests)
	}
	// 台账零变更:空间仍在管、绑定在、挂载意图原样。
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space = %+v err=%v, want untouched managed row", final, err)
	}
	if _, err := GetBinding(context.Background(), db, space.UID); err != nil {
		t.Fatalf("binding must survive an unconfirmed destroy: %v", err)
	}
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStatePending {
		t.Fatalf("mount record = %s err=%v, want untouched PENDING", got.State, err)
	}
}

// 决策锚:同世界同锚;任一被锚覆盖的事实漂移即异锚。执行期锚复核把
// "操作员确认过的世界"钉死(so9.5 同形)。
func TestDestroyAnchorShape(t *testing.T) {
	db := mustOpenDB(t)
	space, _, mp := seedDestroyableSpace(t, db, false)
	d, _, _, _, _ := newTestDestroyer(t, db, testForeignSource{}, destroyScanAt(mp), destroyScanAt(mp))
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if len(plan.Anchor) != 64 {
		t.Fatalf("anchor = %q, want a sha256 hex digest", plan.Anchor)
	}
	plan2, err := d.Preview(context.Background(), space.UID)
	if err != nil || plan2.Anchor != plan.Anchor {
		t.Fatalf("same world must anchor identically: %q vs %q (err=%v)", plan2.Anchor, plan.Anchor, err)
	}
	drifted := plan.DestroyPrecheck
	drifted.Device.UUID = "someone-elses-fs"
	if destroyAnchor(space.UID, drifted) == plan.Anchor {
		t.Fatalf("a drifted target identity must produce a different anchor")
	}
}

// 锚复核拒绝腿:执行期携带的锚与当前世界不符 → typed 409,零效应。
func TestDestroyRefusesStaleAnchor(t *testing.T) {
	db := mustOpenDB(t)
	space, _, mp := seedDestroyableSpace(t, db, false)
	d, _, destroy, _, _ := newTestDestroyer(t, db, testForeignSource{}, destroyScanAt(mp), destroyScanAt(mp))
	forged := destroyAnchor(space.UID, DestroyPrecheck{
		Space: space, Device: gateObsDevice("8:48", "sdd", "pool-fs", "W-16", "S-16", "ext4", 1<<40),
	})
	_, err := d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: forged, Confirm: true})
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if destroy.calls != 0 {
		t.Fatalf("a stale-anchor destroy must not run the effect: %v", destroy.requests)
	}
}

// 全链竖切:预览 → 确认执行。效应恰好一次且携带闸核验证据;效应后
// ForceRefresh;挂载记录退役;空间停止管理、绑定收回;outcome 携带
// 重读台账行与双面认账的清空身份。
func TestDestroyFullChain(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, mp := seedDestroyableSpace(t, db, true)
	d, _, destroy, stale, caller := newTestDestroyer(t, db, testForeignSource{},
		destroyScanAt(mp), destroyScanAt(mp), wipedScan())
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	out, err := d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if err != nil {
		t.Fatalf("destroy: %v", err)
	}
	// 效应恰好一次,证据 = 闸运行所依据的观察事实。
	if destroy.calls != 1 {
		t.Fatalf("wipe ran %d times, want exactly once", destroy.calls)
	}
	req := destroy.requests[0]
	if req.MajorMinor != "8:16" || req.Serial != "S-16" || req.SizeBytes != 1<<40 || req.FSUUID != "pool-fs" {
		t.Fatalf("wipe request = %+v, want the scan-verified facts (8:16/S-16/1TiB/pool-fs)", req)
	}
	// 写后必观察缝:效应后 ForceRefresh 恰好一次(naslo-w10)。
	if stale.calls != 1 {
		t.Fatalf("ForceRefresh ran %d times, want exactly once", stale.calls)
	}
	// 卸载腿幂等跳过:本替身挂载表里目标未挂载,零 umount 调用。
	if actionIndex(caller.actions, "mount.remove") >= 0 {
		t.Fatalf("an unmounted target must not be unmounted: %v", caller.actions)
	}
	// 台账:挂载记录退役、停止管理、绑定收回。
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("mount record = %s err=%v, want REMOVED", got.State, err)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementExternal {
		t.Fatalf("space management = %s err=%v, want External", final.Management, err)
	}
	if _, err := GetBinding(context.Background(), db, space.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding err = %v, want NOT_FOUND (release deletes the row)", err)
	}
	// outcome:重读台账行 + 双面认账的清空身份 + 效应后盘事实。
	if out.Space.UID != space.UID || out.Space.Management != ManagementExternal {
		t.Fatalf("outcome space = %+v, want the re-read External row", out.Space)
	}
	if !out.Receipt.Cleared || out.ClearedFSUUID != "pool-fs" {
		t.Fatalf("receipt = %+v cleared fs = %q, want the confirmed absence of pool-fs", out.Receipt, out.ClearedFSUUID)
	}
	if out.Device.MajorMinor != "8:16" || out.Device.UUID != "" {
		t.Fatalf("post device = %+v, want the blank 8:16", out.Device)
	}
}

// PENDING 意图随销毁关闭(无效应腿;fstab 从未写过,撤条腿零调用)。
func TestDestroyAbandonsPendingIntent(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, mp := seedDestroyableSpace(t, db, false)
	d, _, _, _, caller := newTestDestroyer(t, db, testForeignSource{},
		destroyScanAt(mp), destroyScanAt(mp), wipedScan())
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if _, err := d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true}); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("mount record = %s err=%v, want REMOVED", got.State, err)
	}
	// PENDING 意图无宿主足迹:卸载腿不碰它,撤条腿也不碰 fstab。
	for _, action := range caller.actions {
		if action == "fstab.remove" {
			t.Fatalf("a PENDING intent has no fstab footprint; fstab.remove must not be called: %v", caller.actions)
		}
		if action == "mount.remove" {
			t.Fatalf("a PENDING intent names no live mount; umount must not be called: %v", caller.actions)
		}
	}
}

// 写后必观察不认账(效应后重观察仍见旧签名):typed OBSERVATION_STALE,
// 空间台账零变更——绝不把"可能没擦掉"的盘结算成已释放空间(效应确已
// 发生,诚实上报,结果不明归观察)。挂载记录已在效应前的卸载腿退役
// (naslo-ljv:卸载是销毁的准备腿,不是台账结算——空间行/绑定行不受
// 影响是本钉的核心)。
func TestDestroyRefusesWhenPostWipeObservationDisagrees(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, mp := seedDestroyableSpace(t, db, true)
	d, _, destroy, _, _ := newTestDestroyer(t, db, testForeignSource{},
		destroyScanAt(mp), destroyScanAt(mp), destroyScanAt(mp))
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE", err)
	}
	if destroy.calls != 1 {
		t.Fatalf("the wipe effect did happen and must be reported honestly: %v", destroy.calls)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space = %+v err=%v, want untouched managed row", final, err)
	}
	if _, err := GetBinding(context.Background(), db, space.UID); err != nil {
		t.Fatalf("binding must survive an unsettled wipe: %v", err)
	}
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("mount record = %s err=%v, want REMOVED (the pre-wipe detach leg retired it)", got.State, err)
	}
}

// 水位线兜底(naslo-w10 同构负向钉):效应后的重观察若采集不晚于退休
// 水位线,typed 拒——「复用效应前观察」确认签名的路径堵死。
func TestDestroyWaterlineRefusesStalePostObservation(t *testing.T) {
	db := mustOpenDB(t)
	space, _, mp := seedDestroyableSpace(t, db, true)
	d, _, destroy, stale, _ := newTestDestroyer(t, db, testForeignSource{},
		destroyScanAt(mp), destroyScanAt(mp), wipedScan())
	stale.watermark = time.Now().Add(time.Hour) // 效应后的观察"早于"水位线
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE", err)
	}
	if destroy.calls != 1 {
		t.Fatalf("the wipe effect did happen: %v", destroy.calls)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space = %+v err=%v, want untouched managed row", final, err)
	}
}

// 收据自证:效应端口没有报告签名缺席确认 = 效应不完整,typed INTERNAL
// (执行面不以无证明收据结算销毁)。
func TestDestroyRefusesReceiptWithoutCleared(t *testing.T) {
	db := mustOpenDB(t)
	space, _, mp := seedDestroyableSpace(t, db, true)
	d, _, destroy, _, _ := newTestDestroyer(t, db, testForeignSource{},
		destroyScanAt(mp), destroyScanAt(mp), destroyScanAt(mp), wipedScan())
	destroy.receipt.Cleared = false
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want INTERNAL (receipt must self-observe)", err)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space = %+v err=%v, want untouched managed row", final, err)
	}
}

// 效应失败逐字上抛:零台账行,不吞、不重试(FAILED/UNCERTAIN 由效应
// 端口自己的 typed 错误承载)。
func TestDestroyPropagatesEffectFailure(t *testing.T) {
	db := mustOpenDB(t)
	space, _, mp := seedDestroyableSpace(t, db, true)
	d, _, destroy, _, _ := newTestDestroyer(t, db, testForeignSource{}, destroyScanAt(mp))
	destroy.err = errs.E(errs.CodeOperationUncertain, "wipefs outcome unknowable")
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("err = %v, want the effect's typed uncertainty verbatim", err)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space = %+v err=%v, want untouched managed row", final, err)
	}
}

// 预检拒绝腿在执行面上零效应:外域引用命中(销毁范围不可证)与
// External 空间(不是销毁对象)都不触效应。
func TestDestroyRefusalLegsAreZeroEffect(t *testing.T) {
	t.Run("foreign references", func(t *testing.T) {
		db := mustOpenDB(t)
		space, _, mp := seedDestroyableSpace(t, db, false)
		d, _, destroy, _, _ := newTestDestroyer(t, db, testForeignSource{
			hits: []ReferenceHit{{Kind: RefKindForeign, UID: "folder-9"}},
		}, destroyScanAt(mp))
		if _, err := d.Preview(context.Background(), space.UID); !errs.Is(err, CodeDeviceReferenced) {
			t.Fatalf("preview err = %v, want DEVICE_REFERENCED", err)
		}
		_, err := d.Destroy(context.Background(), DestroySpaceRequest{
			SpaceUID: space.UID, Anchor: "any", Confirm: true})
		if !errs.Is(err, CodeDeviceReferenced) {
			t.Fatalf("err = %v, want DEVICE_REFERENCED", err)
		}
		if destroy.calls != 0 {
			t.Fatalf("a refused destroy must not run the effect: %v", destroy.requests)
		}
	})
	t.Run("external space", func(t *testing.T) {
		db := mustOpenDB(t)
		external := mustCreateSpace(t, db, "imported")
		d, _, destroy, _, _ := newTestDestroyer(t, db, testForeignSource{}, wipedScan())
		if _, err := d.Destroy(context.Background(), DestroySpaceRequest{
			SpaceUID: external.UID, Anchor: "any", Confirm: true}); !errs.Is(err, CodeSpaceNotManaged) {
			t.Fatalf("err = %v, want SPACE_NOT_MANAGED", err)
		}
		if destroy.calls != 0 {
			t.Fatalf("a refused destroy must not run the effect: %v", destroy.requests)
		}
	})
}

// 非目标盘零触碰(域级钉):扫描中的另一块盘(8:48)不进效应请求——
// 销毁的破坏半径以闸核验的目标为界,请求只携带目标的证据。(字节级
// 前后对照在 VM 实机腿;本轮域级竖切以"请求 = 目标且仅目标"钉死。)
func TestDestroyEffectEvidenceIsExactlyTheTarget(t *testing.T) {
	db := mustOpenDB(t)
	space, _, mp := seedDestroyableSpace(t, db, false)
	other := gateObsDevice("8:48", "sdd", "", "W-48", "S-48", "", 2<<40)
	bound := blankTank()
	bound.UUID = "pool-fs"
	bound.Fstype = "ext4"
	busy := gateScan(DeviceCoverageComplete, []ObservedDevice{bound, other},
		[]ObservedDeviceMount{{Device: "8:16", MountPoint: mp, Fstype: "ext4"}}, []string{"254:1"})
	d, _, destroy, _, _ := newTestDestroyer(t, db, testForeignSource{}, busy, busy, wipedScanWith(other))
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if _, err := d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true}); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if destroy.calls != 1 {
		t.Fatalf("wipe ran %d times, want exactly once", destroy.calls)
	}
	req := destroy.requests[0]
	if req.MajorMinor != "8:16" || req.Serial != "S-16" || req.FSUUID != "pool-fs" {
		t.Fatalf("wipe request = %+v, want exactly the target's facts (8:16/S-16/pool-fs), never the bystander 8:48", req)
	}
}

// ===== 卸载腿钉测(naslo-ljv):挂载中的盘先卸载,失败如实拒绝 =====

// seqMountReader 是按序回放的挂载表替身:每次读取消费一张表,最后一张
// 复用(卸载效应的重探针据此读到"已卸载"的世界)。
type seqMountReader struct {
	tables []string
	n      int
}

func (r *seqMountReader) ReadMountTable(context.Context) (string, error) {
	i := r.n
	if i >= len(r.tables) {
		i = len(r.tables) - 1
	}
	r.n++
	return r.tables[i], nil
}

// wipeOrderFaker 把擦除效应调用记入命令替身的同一条调用时间线,钉死
// "卸载先于擦除"的链序。
type wipeOrderFaker struct {
	inner   *fakeDestroyEffect
	actions *[]string
}

func (w *wipeOrderFaker) WipeDevice(ctx context.Context, req DestroyRequest) (DestroyReceipt, error) {
	*w.actions = append(*w.actions, "disk.wipe")
	return w.inner.WipeDevice(ctx, req)
}

var _ DestroyEffect = (*wipeOrderFaker)(nil)

// newMountedTestDestroyer 在 db 之上组装带挂载表序列的销毁器:lstat 缝
// 认识销毁目标引用(testDeviceRef → 8:16),挂载表按 tables 逐次回放。
// 返回擦除替身(断言请求证据)与命令替身(断言调用序/payload)。
func newMountedTestDestroyer(t *testing.T, db *sqlite.DB, foreign testForeignSource, scans []*CommittedScan, tables []string) (*SpaceDestroyer, *fakeDestroyEffect, *recordingCaller) {
	t.Helper()
	src := &fakeScanSource{scans: scans}
	destroy := &fakeDestroyEffect{receipt: DestroyReceipt{DeviceRef: "/dev/block/8:16", Cleared: true}}
	refs := &fakeRefResolver{keys: map[string]string{testDeviceRef: "8:16"}}
	pre, err := NewDestroyPrechecker(db, src, refs, foreign)
	if err != nil {
		t.Fatalf("assemble prechecker: %v", err)
	}
	opts, caller := settleOpts(testFstab)
	opts.Reader = &seqMountReader{tables: tables}
	opts.StatTarget = func(string) (os.FileInfo, error) {
		// 挂载点可达性按存在目录回放(探针观察腿的最后一站;真实挂载点
		// 在挂载表报告时必可 stat)。
		return fakeDirInfo("target"), nil
	}
	opts.LstatDevice = func(p string) (os.FileInfo, error) {
		if p == testDeviceRef {
			return fakeBlock("sdb", 8, 16), nil
		}
		return nil, fs.ErrNotExist
	}
	d, err := NewSpaceDestroyer(db, src, &wipeOrderFaker{inner: destroy, actions: &caller.actions},
		&fakeInvalidator{}, pre, opts)
	if err != nil {
		t.Fatalf("new destroyer: %v", err)
	}
	return d, destroy, caller
}

// actionIndex 返回动作在调用序中的首次下标(缺席 = -1)。
func actionIndex(actions []string, action string) int {
	for i, a := range actions {
		if a == action {
			return i
		}
	}
	return -1
}

// 全链卸载腿:挂载中的盘销毁时,umount(mount.remove)先于擦除效应,
// 目标是记录挂载点;卸载+撤条全部落地后擦除恰好一次。
func TestDestroyDetachesMountedDiskBeforeWipe(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, mp := seedDestroyableSpace(t, db, true)
	mounted := "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
		"23 1 8:16 / " + mp + " rw - ext4 /dev/sdb1 rw\n"
	d, destroy, caller := newMountedTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{destroyScanAt(mp), destroyScanAt(mp), wipedScan()},
		[]string{mounted, "22 1 254:2 / / rw - ext4 /dev/root rw\n"})
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	out, err := d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if err != nil {
		t.Fatalf("destroy: %v", err)
	}
	// 链序:umount 先于擦除;撤条在两者之间任一位置。
	umountAt := actionIndex(caller.actions, "mount.remove")
	wipeAt := actionIndex(caller.actions, "disk.wipe")
	if umountAt < 0 || wipeAt < 0 || umountAt > wipeAt {
		t.Fatalf("call order = %v, want mount.remove before disk.wipe", caller.actions)
	}
	if actionIndex(caller.actions, "fstab.remove") < 0 {
		t.Fatalf("call order = %v, want fstab.remove (the detach leg retires the fstab entry)", caller.actions)
	}
	// umount 目标 = 记录挂载点(不是探针猜的点)。
	var umount struct {
		Target string `json:"target"`
	}
	if err := json.Unmarshal(caller.payloads[umountAt], &umount); err != nil {
		t.Fatalf("decode umount payload: %v", err)
	}
	if umount.Target != mp {
		t.Fatalf("umount target = %q, want the recorded %q", umount.Target, mp)
	}
	if destroy.calls != 1 {
		t.Fatalf("wipe ran %d times, want exactly once", destroy.calls)
	}
	// 台账:记录 REMOVED,空间停止管理,outcome 双面认账。
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("mount record = %s err=%v, want REMOVED", got.State, err)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementExternal {
		t.Fatalf("space management = %s err=%v, want External", final.Management, err)
	}
	if !out.Receipt.Cleared || out.ClearedFSUUID != "pool-fs" {
		t.Fatalf("receipt = %+v cleared fs = %q, want the confirmed absence of pool-fs", out.Receipt, out.ClearedFSUUID)
	}
}

// umount busy(运行中的服务占用文件):typed 拒绝逐字上抛,零擦除效应,
// 台账原样——本链绝不强制卸载(失败落在任何破坏性步骤之前)。
func TestDestroyRefusesWhenUmountBusy(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, mp := seedDestroyableSpace(t, db, true)
	mounted := "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
		"23 1 8:16 / " + mp + " rw - ext4 /dev/sdb1 rw\n"
	d, destroy, caller := newMountedTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{destroyScanAt(mp), destroyScanAt(mp), wipedScan()},
		[]string{mounted})
	caller.err = errs.E(helper.CodeInvocationFailed, "umount: target is busy")
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if !errs.Is(err, helper.CodeInvocationFailed) {
		t.Fatalf("err = %v, want the helper's typed INVOCATION_FAILED verbatim", err)
	}
	if destroy.calls != 0 {
		t.Fatalf("a busy umount must stop the chain before the wipe: %v", destroy.calls)
	}
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateApplied {
		t.Fatalf("mount record = %s err=%v, want untouched APPLIED", got.State, err)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space = %+v err=%v, want untouched managed row", final, err)
	}
}

// 设备挂在别处(记录过期/外域换挂):typed 拒绝,零 umount、零擦除——
// 卸载腿对"设备此刻挂在哪"不猜。
func TestDestroyRefusesWhenMountedElsewhere(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, mp := seedDestroyableSpace(t, db, true)
	elsewhere := "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
		"23 1 8:16 / /mnt/elsewhere rw - ext4 /dev/sdb1 rw\n"
	d, destroy, caller := newMountedTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{destroyScanAt(mp), destroyScanAt(mp), wipedScan()},
		[]string{elsewhere})
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if !errs.Is(err, CodeMountTargetUnresolved) {
		t.Fatalf("err = %v, want MOUNT_TARGET_UNRESOLVED", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != ReasonMountTargetMismatch {
		t.Fatalf("err = %v, want reason MOUNT_TARGET_MISMATCH", err)
	}
	if actionIndex(caller.actions, "mount.remove") >= 0 {
		t.Fatalf("a mismatched mount must not be unmounted: %v", caller.actions)
	}
	if destroy.calls != 0 {
		t.Fatalf("a refused detach must not run the wipe: %v", destroy.calls)
	}
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateApplied {
		t.Fatalf("mount record = %s err=%v, want untouched APPLIED", got.State, err)
	}
}

// umount 应答了而重探针仍见挂载证据:效应未获观察确认,typed 拒绝、
// 零擦除——写后必观察对卸载效应同样成立。
func TestDestroyRefusesWhenUmountLeavesMountEvidence(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, mp := seedDestroyableSpace(t, db, true)
	mounted := "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
		"23 1 8:16 / " + mp + " rw - ext4 /dev/sdb1 rw\n"
	d, destroy, caller := newMountedTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{destroyScanAt(mp), destroyScanAt(mp), wipedScan()},
		[]string{mounted}) // 重探针仍见同一挂载表
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if !errs.Is(err, CodeMountTargetUnresolved) {
		t.Fatalf("err = %v, want MOUNT_TARGET_UNRESOLVED", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != ReasonMountStillMounted {
		t.Fatalf("err = %v, want reason MOUNT_TARGET_STILL_MOUNTED", err)
	}
	if actionIndex(caller.actions, "mount.remove") < 0 {
		t.Fatalf("the umount effect must have been attempted: %v", caller.actions)
	}
	if destroy.calls != 0 {
		t.Fatalf("an unconfirmed umount must not reach the wipe: %v", destroy.calls)
	}
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateApplied {
		t.Fatalf("mount record = %s err=%v, want untouched APPLIED", got.State, err)
	}
}

// 端口缺一即拒(纪律 7:能力不完整就拒绝,不静默降级)。
func TestNewSpaceDestroyerFailsClosed(t *testing.T) {
	db := mustOpenDB(t)
	src := &fakeScanSource{scans: []*CommittedScan{wipedScan()}}
	destroy := &fakeDestroyEffect{}
	stale := &fakeInvalidator{}
	opts, _ := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n"}
	pre, err := NewDestroyPrechecker(db, src, &fakeRefResolver{keys: map[string]string{}}, testForeignSource{})
	if err != nil {
		t.Fatalf("assemble prechecker: %v", err)
	}
	negatives := []struct {
		name string
		new  func() (*SpaceDestroyer, error)
	}{
		{"nil db", func() (*SpaceDestroyer, error) { return NewSpaceDestroyer(nil, src, destroy, stale, pre, opts) }},
		{"nil scans", func() (*SpaceDestroyer, error) { return NewSpaceDestroyer(db, nil, destroy, stale, pre, opts) }},
		{"nil destroy effect", func() (*SpaceDestroyer, error) { return NewSpaceDestroyer(db, src, nil, stale, pre, opts) }},
		{"nil scan invalidator", func() (*SpaceDestroyer, error) {
			return NewSpaceDestroyer(db, src, destroy, nil, pre, opts)
		}},
		{"nil prechecker", func() (*SpaceDestroyer, error) {
			return NewSpaceDestroyer(db, src, destroy, stale, nil, opts)
		}},
		{"mount opts without reader", func() (*SpaceDestroyer, error) {
			bad := opts
			bad.Reader = nil
			return NewSpaceDestroyer(db, src, destroy, stale, pre, bad)
		}},
		{"mount opts without scan invalidator", func() (*SpaceDestroyer, error) {
			bad := opts
			bad.Stale = nil
			return NewSpaceDestroyer(db, src, destroy, stale, pre, bad)
		}},
	}
	for _, c := range negatives {
		if _, err := c.new(); !errs.Is(err, errs.CodeInternal) && !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want a typed construction refusal", c.name, err)
		}
	}
	if _, err := NewSpaceDestroyer(db, src, destroy, stale, pre, opts); err != nil {
		t.Fatalf("full ports must assemble: %v", err)
	}
}

// 编译期钉:执行面消费的端口形状(装配层实现这些口)。
var _ DestroyEffect = (*fakeDestroyEffect)(nil)

// ===== 聚合销毁链钉测(naslo-2bot):多设备文件系统的销毁作用域 = 全体成员 =====

// 聚合世界的固定事实:双成员 btrfs(8:16=成员A、8:32=成员B,同 fs uuid
// agg-fs),绑定强字段只有 fs uuid(冗余空间的硬件强字段留空——身份锚是
// 后端对象身份),记录设备是 by-uuid 引用。观察形状两版:
//   - aggScanAttributed:修复后观察(匿名挂载行已按成员集归属,双成员
//     各得一行占用事实;platform/hw 的归属趟产出);
//   - aggScanAnonMount:修复前观察(挂载行保持匿名 0:59,不归属任何
//     真实设备)——VM 红轮的预检拒绝词形由它复现。
func aggMembers() []ObservedDevice {
	return []ObservedDevice{
		gateObsDevice("8:16", "sdb", "agg-fs", "", "S-16", "btrfs", 1<<40),
		gateObsDevice("8:32", "sdd", "agg-fs", "", "S-32", "btrfs", 1<<40),
	}
}

func aggMountRows(device string) []ObservedDeviceMount {
	return []ObservedDeviceMount{{Device: device, MountPoint: aggMountPoint, Fstype: "btrfs"}}
}

func aggScanAttributed(mp string) *CommittedScan {
	return gateScan(DeviceCoverageComplete, aggMembers(),
		[]ObservedDeviceMount{
			{Device: "8:16", MountPoint: mp, Fstype: "btrfs"},
			{Device: "8:32", MountPoint: mp, Fstype: "btrfs"},
		}, []string{"254:1"})
}

func aggScanAnonMount(mp string) *CommittedScan {
	return gateScan(DeviceCoverageComplete, aggMembers(), aggMountRows("0:59"), []string{"254:1"})
}

func aggBlankMembers() []ObservedDevice {
	return []ObservedDevice{
		gateObsDevice("8:16", "sdb", "", "", "S-16", "", 1<<40),
		gateObsDevice("8:32", "sdd", "", "", "S-32", "", 1<<40),
	}
}

func aggWipedScan() *CommittedScan {
	return gateScan(DeviceCoverageComplete, aggBlankMembers(), nil, []string{"254:1"})
}

// aggPartialWipeScan 是销毁不完整的世界:成员 A 已回空白,兄弟成员 B 仍带
// 被绑定文件系统的签名(单成员擦除的残留形状)。
func aggPartialWipeScan() *CommittedScan {
	a := gateObsDevice("8:16", "sdb", "", "", "S-16", "", 1<<40)
	b := gateObsDevice("8:32", "sdd", "agg-fs", "", "S-32", "btrfs", 1<<40)
	return gateScan(DeviceCoverageComplete, []ObservedDevice{a, b}, nil, []string{"254:1"})
}

// seedAggregateSpace 造一个双成员聚合空间:btrfs 绑定 + by-uuid 挂载记录
// (APPLIED;结算腿走成员 A 的真实设备号行)。返回挂载点。
func seedAggregateSpace(t *testing.T, db *sqlite.DB) (Space, MountRecord, string) {
	t.Helper()
	ctx := context.Background()
	space := mustCreateSpace(t, db, "agg")
	if _, err := AdoptSpace(ctx, db, space.UID, space.EntityVersion,
		BindingSpec{Provider: "btrfs", FsUUID: "agg-fs", Path: aggMountPoint}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	rec, err := RecordMount(ctx, db, RecordMountSpec{SpaceID: space.UID,
		Device: aggRecordDevice, MountPoint: aggMountPoint, FSType: "btrfs"})
	if err != nil {
		t.Fatalf("seed mount record: %v", err)
	}
	opts, _ := settleOpts(testFstab)
	opts.Reader = fakeMountReader{content: aggSettledTable}
	opts.LstatDevice = aggLstat
	opts.StatTarget = aggStatTarget
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); err != nil {
		t.Fatalf("seed settle: %v", err)
	}
	rec, err = GetMountRecord(ctx, db, rec.UID)
	if err != nil || rec.State != MountStateApplied {
		t.Fatalf("seed record = %s err=%v, want APPLIED", rec.State, err)
	}
	return space, rec, aggMountPoint
}

// newAggTestDestroyer 组装带挂载表序列的聚合销毁器:lstat 缝认识 by-uuid
// 记录引用、/dev/block/ 成员引用与挂载行源路径;引用词形按销毁链的
// boot 期证据渲染(/dev/block/<major:minor>,与擦除效应同一来源)。
func newAggTestDestroyer(t *testing.T, db *sqlite.DB, foreign testForeignSource, scans []*CommittedScan, tables []string) (*SpaceDestroyer, *fakeDestroyEffect, *recordingCaller) {
	t.Helper()
	src := &fakeScanSource{scans: scans}
	destroy := &fakeDestroyEffect{receipt: DestroyReceipt{DeviceRef: "/dev/block/8:16", Cleared: true}}
	refs := &fakeRefResolver{keys: map[string]string{aggRecordDevice: "8:16"}}
	pre, err := NewDestroyPrechecker(db, src, refs, foreign)
	if err != nil {
		t.Fatalf("assemble prechecker: %v", err)
	}
	opts, caller := settleOpts(testFstab)
	opts.Reader = &seqMountReader{tables: tables}
	opts.StatTarget = aggStatTarget
	opts.LstatDevice = aggLstat
	d, err := NewSpaceDestroyer(db, src, &wipeOrderFaker{inner: destroy, actions: &caller.actions},
		&fakeInvalidator{}, pre, opts)
	if err != nil {
		t.Fatalf("new destroyer: %v", err)
	}
	return d, destroy, caller
}

// VM 红轮的单元级钉(naslo-2bot):挂载行保持匿名 0:59 的观察(修复前
// 形状)下,被绑定文件系统的位置锚不可归属——预检按身份决策表 A1 拒绝,
// 产品销毁链在任何效应之前 typed NOT_FOUND、零效应(VM 逐字词形:
// tests/vm/build/destroy-redundant-vertical-20261010-015320.log)。
func TestDestroyAggregateAnonMountRefusesAtPrecheck(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, _ := seedAggregateSpace(t, db)
	d, destroy, caller := newAggTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{aggScanAnonMount(aggMountPoint), aggScanAnonMount(aggMountPoint), aggWipedScan()},
		[]string{aggAnonMountTable, aggUmountedTable})
	_, err := d.Preview(context.Background(), space.UID)
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("preview err = %v, want NOT_FOUND (the bound fs cannot be located)", err)
	}
	if !strings.Contains(fmt.Sprint(err), "LOCATION_UNOBSERVED") {
		t.Fatalf("err = %v, want the LOCATION_UNOBSERVED reason verbatim", err)
	}
	if actionIndex(caller.actions, helper.ActionUmount) >= 0 || destroy.calls != 0 {
		t.Fatalf("a refused precheck must stay zero-effect: umount=%v wipes=%v", caller.actions, destroy.calls)
	}
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateApplied {
		t.Fatalf("record = %s err=%v, want untouched APPLIED", got.State, err)
	}
}

// 聚合成员集的预检结算:成员集 = 与绑定强字段同一 fs uuid 的全部候选盘
// (扫描序,Device=Members[0]);mdadm/LVM 空间的成员盘携带阵列/物理卷
// 签名(不同 uuid)→ 单元素,与既有单目标链零漂移。锚覆盖成员集:预览
// 与执行之间成员增减是作用域漂移,同锚复核拒绝。
func TestDestroyAggregateMembersScanAndAnchor(t *testing.T) {
	db := mustOpenDB(t)
	space, _, _ := seedAggregateSpace(t, db)
	d, _, _ := newAggTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{aggScanAttributed(aggMountPoint), aggScanAttributed(aggMountPoint), aggWipedScan()},
		[]string{aggAnonMountTable, aggUmountedTable})
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if len(plan.Members) != 2 || plan.Members[0].MajorMinor != "8:16" || plan.Members[1].MajorMinor != "8:32" {
		t.Fatalf("members = %+v, want both aggregate members in scan order", plan.Members)
	}
	if plan.Device.MajorMinor != plan.Members[0].MajorMinor {
		t.Fatalf("primary = %s, want Members[0]", plan.Device.MajorMinor)
	}
	plan2, err := d.Preview(context.Background(), space.UID)
	if err != nil || plan2.Anchor != plan.Anchor {
		t.Fatalf("same world must anchor identically: %q vs %q (err=%v)", plan2.Anchor, plan.Anchor, err)
	}
	drifted := plan.DestroyPrecheck
	drifted.Members = drifted.Members[:1]
	if destroyAnchor(space.UID, drifted) == plan.Anchor {
		t.Fatalf("a shrunk member set is a scope drift and must produce a different anchor")
	}
	// 单盘空间:成员集单元素(既有单目标销毁钉测同世界)。独立台账:
	// 聚合空间的在管挂载记录是另一空间的在册引用,同一台账里它会把
	// 8:16 如实钉成"被引用"——单盘钉的世界里不该有它。
	db2 := mustOpenDB(t)
	single, _, mp := seedDestroyableSpace(t, db2, false)
	singleDestroyer, _, _, _, _ := newTestDestroyer(t, db2, testForeignSource{}, destroyScanAt(mp))
	singlePlan, err := singleDestroyer.Preview(context.Background(), single.UID)
	if err != nil {
		t.Fatalf("single preview: %v", err)
	}
	if len(singlePlan.Members) != 1 || singlePlan.Members[0].MajorMinor != "8:16" {
		t.Fatalf("single-space members = %+v, want exactly the bound disk", singlePlan.Members)
	}
}

// 聚合全链:卸载腿携成员集穿越匿名挂载行(rec.Device=by-uuid→成员A,
// 挂载行源=成员B——单成员判定判不了,成员集接线使 umount 落地);擦除
// 逐成员恰好一次且各携闸核验证据;写后必观察按全体成员结算签名缺席;
// 台账 APPLIED→REMOVED、空间 released、outcome 携带逐成员收据。
func TestDestroyAggregateFullChain(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, _ := seedAggregateSpace(t, db)
	d, destroy, caller := newAggTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{aggScanAttributed(aggMountPoint), aggScanAttributed(aggMountPoint), aggWipedScan()},
		[]string{aggAnonMountTable, aggUmountedTable})
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	out, err := d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if err != nil {
		t.Fatalf("destroy: %v", err)
	}
	// 链序:umount 先于擦除;撤条在册。
	umountAt := actionIndex(caller.actions, "mount.remove")
	wipeAt := actionIndex(caller.actions, "disk.wipe")
	if umountAt < 0 || wipeAt < 0 || umountAt > wipeAt {
		t.Fatalf("call order = %v, want mount.remove before disk.wipe", caller.actions)
	}
	if actionIndex(caller.actions, "fstab.remove") < 0 {
		t.Fatalf("call order = %v, want fstab.remove", caller.actions)
	}
	// 擦除逐成员恰好一次,证据 = 闸运行所依据的每成员观察事实。
	if destroy.calls != 2 {
		t.Fatalf("wipe ran %d times, want exactly once per member", destroy.calls)
	}
	want := []DestroyRequest{
		{MajorMinor: "8:16", Serial: "S-16", SizeBytes: 1 << 40, FSUUID: "agg-fs"},
		{MajorMinor: "8:32", Serial: "S-32", SizeBytes: 1 << 40, FSUUID: "agg-fs"},
	}
	for i, w := range want {
		if destroy.requests[i] != w {
			t.Fatalf("wipe request[%d] = %+v, want %+v", i, destroy.requests[i], w)
		}
	}
	// 台账:记录 REMOVED,空间 released,绑定收回。
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("mount record = %s err=%v, want REMOVED", got.State, err)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementExternal {
		t.Fatalf("space management = %s err=%v, want External", final.Management, err)
	}
	// outcome:主收据 + 逐成员收据(双成员全覆盖,全部 Cleared)。
	if !out.Receipt.Cleared || out.ClearedFSUUID != "agg-fs" {
		t.Fatalf("receipt = %+v cleared fs = %q, want the confirmed absence of agg-fs", out.Receipt, out.ClearedFSUUID)
	}
	if len(out.MemberReceipts) != 2 {
		t.Fatalf("member receipts = %d, want one per member", len(out.MemberReceipts))
	}
	for i, r := range out.MemberReceipts {
		if !r.Cleared {
			t.Fatalf("member receipt[%d] not cleared: %+v", i, r)
		}
	}
}

// 销毁不完整的诚实拒绝:任一成员仍带被绑定文件系统的签名,写后必观察
// 不认账——typed OBSERVATION_STALE(效应已落地,绝不结算成已销毁,绝不
// 重试第二效应)。台账与单盘世界同规(TestDestroyRefusesWhenPostWipe
// ObservationDisagrees):挂载记录已在效应前的卸载腿退役(naslo-ljv:
// 卸载是销毁的准备腿,不是台账结算),空间行/绑定行不受影响是本钉的核心。
func TestDestroyAggregateRefusesWhenAnyMemberKeepsSignature(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, _ := seedAggregateSpace(t, db)
	d, destroy, caller := newAggTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{aggScanAttributed(aggMountPoint), aggScanAttributed(aggMountPoint), aggPartialWipeScan()},
		[]string{aggAnonMountTable, aggUmountedTable})
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE", err)
	}
	if destroy.calls != 2 {
		t.Fatalf("wipe ran %d times, want the per-member effects that did land", destroy.calls)
	}
	if actionIndex(caller.actions, "fstab.remove") < 0 {
		t.Fatalf("call order = %v, want the pre-wipe detach leg's fstab.remove", caller.actions)
	}
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("record = %s err=%v, want REMOVED (the pre-wipe detach leg retired it)", got.State, err)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space = %+v err=%v, want untouched managed row", final, err)
	}
	if _, err := GetBinding(context.Background(), db, space.UID); err != nil {
		t.Fatalf("binding must survive an unsettled wipe: %v", err)
	}
}

// A later member refusal occurs after the earlier member effect and the
// detach leg. This deterministic fixture records the stranded ledger state
// without issuing any host wipe command.
func TestDestroyAggregateSecondMemberFailureLeavesDetachedManagedBinding(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, _ := seedAggregateSpace(t, db)
	d, destroy, caller := newAggTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{aggScanAttributed(aggMountPoint), aggScanAttributed(aggMountPoint)},
		[]string{aggAnonMountTable, aggUmountedTable})
	destroy.failAt = 2
	destroy.failErr = errs.E(errs.CodeInternal, "injected refusal before the second member effect")
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	_, err = d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(fmt.Sprint(err), "8:32") {
		t.Fatalf("destroy err = %v, want the second-member refusal for 8:32", err)
	}
	if destroy.calls != 2 || len(destroy.requests) != 2 || destroy.requests[0].MajorMinor != "8:16" || destroy.requests[1].MajorMinor != "8:32" {
		t.Fatalf("wipe calls/requests = %d/%+v, want first member confirmed then second member refused", destroy.calls, destroy.requests)
	}
	if actionIndex(caller.actions, "mount.remove") < 0 || actionIndex(caller.actions, "fstab.remove") < 0 {
		t.Fatalf("detach actions = %v, want unmount and fstab removal before the second-member refusal", caller.actions)
	}
	if actionIndex(caller.actions, "mount.remove") > actionIndex(caller.actions, "disk.wipe") {
		t.Fatalf("effect order = %v, want detach before the first wipe", caller.actions)
	}
	got, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("mount record = %s err=%v, want REMOVED after the detach leg", got.State, err)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space management = %s err=%v, want stranded MANAGED row", final.Management, err)
	}
	if _, err := GetBinding(context.Background(), db, space.UID); err != nil {
		t.Fatalf("binding must remain for reconciliation, got %v", err)
	}
	if len(destroy.requests) > len(plan.Members) {
		t.Fatalf("destroy retried a member effect: requests=%+v", destroy.requests)
	}

	// 首跑失败即有持久进度(naslo-8dct.13):RUNNING 尝试行在场——效应前
	// 落行的持久授权 + 第一成员的逐笔认账(wiped_json)。
	rows := attemptRows(t, db, space.UID)
	if len(rows) != 1 || rows[0].State != "RUNNING" {
		t.Fatalf("attempt rows after the mid-chain failure = %+v, want one RUNNING row", rows)
	}
	if rows[0].Wiped != `["8:16"]` {
		t.Fatalf("wiped progress after the first-member receipt = %s, want [\"8:16\"] acknowledged", rows[0].Wiped)
	}

	// Preview 仍按身份决策表 A1 typed 拒绝:卸载腿退场了绑定的视图根,
	// 重入面是 Destroy(按 attempts 行的持久授权续跑),不是 Preview。
	previewAfter, previewDestroy, _ := newAggTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{aggPartialWipeScan()}, []string{aggUmountedTable})
	if _, err := previewAfter.Preview(context.Background(), space.UID); !errs.Is(err, errs.CodeNotFound) || !strings.Contains(fmt.Sprint(err), ReasonLocationUnobserved) {
		t.Fatalf("re-preview of partial state err = %v, want NOT_FOUND/LOCATION_UNOBSERVED (identity table unchanged)", err)
	}
	if previewDestroy.calls != 0 {
		t.Fatalf("a refused re-preview ran wipes: %+v", previewDestroy.requests)
	}

	// 重入销毁(naslo-8dct.13 修复面):按 attempts 行认账跳过已清成员
	// 8:16,对残留成员 8:32 续跑收口,最终 Settle + ReleaseSpace。
	retry, retryDestroy, _ := newAggTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{aggPartialWipeScan(), aggPartialWipeScan(), aggWipedScan()},
		[]string{aggUmountedTable})
	if _, err := retry.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true}); err != nil {
		t.Fatalf("resume destroy: %v", err)
	}
	if retryDestroy.calls != 1 || len(retryDestroy.requests) != 1 || retryDestroy.requests[0].MajorMinor != "8:32" {
		t.Fatalf("resume wipes = %d/%+v, want exactly the residual member 8:32 (the acknowledged 8:16 is skipped)", retryDestroy.calls, retryDestroy.requests)
	}
	final, rerr := GetSpace(context.Background(), db, space.UID)
	if rerr != nil || final.Management != ManagementExternal {
		t.Fatalf("resumed space management = %s err=%v, want External (settled with the release)", final.Management, rerr)
	}
	if _, err := GetBinding(context.Background(), db, space.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding after resume = %v, want NOT_FOUND (released)", err)
	}
	rows = attemptRows(t, db, space.UID)
	if len(rows) != 1 || rows[0].State != "SETTLED" {
		t.Fatalf("attempt row after resume = %+v, want SETTLED in the same tx as the release", rows)
	}
	if rows[0].Wiped != `["8:16","8:32"]` {
		t.Fatalf("wiped progress after resume = %s, want both members acknowledged", rows[0].Wiped)
	}
}

// ===== 销毁尝试持久台账接线(naslo-8dct.13,S-4)=====

// attemptRowFact 是 storage_destroy_attempts 的测试观测面(直读,状态与
// 进度是断言事实)。
type attemptRowFact struct {
	ID      string
	State   string
	Wiped   string
	Members string
}

// attemptRows 直读空间的全部尝试行(created_at 序)。
func attemptRows(t *testing.T, db *sqlite.DB, spaceUID string) []attemptRowFact {
	t.Helper()
	var out []attemptRowFact
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(),
			`SELECT id, state, wiped_json, members_json FROM storage_destroy_attempts
			 WHERE space_uid = ? ORDER BY created_at, id`, spaceUID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var f attemptRowFact
			if err := rows.Scan(&f.ID, &f.State, &f.Wiped, &f.Members); err != nil {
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

// seedRunningAttempt 直接铸一条 RUNNING 尝试行(崩溃窗模拟:效应收据
// 已回而链未续,或链外构造的授权钉)。
func seedRunningAttempt(t *testing.T, db *sqlite.DB, spaceUID, anchor, membersJSON, wipedJSON string) string {
	t.Helper()
	id := fmt.Sprintf("datt-%022d", time.Now().UnixNano()%1e15)
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO storage_destroy_attempts
			 (id, space_uid, anchor, fs_uuid, provider, members_json, wiped_json, state, created_at, updated_at)
			 VALUES (?, ?, ?, 'agg-fs', 'btrfs', ?, ?, 'RUNNING', ?, ?)`,
			id, spaceUID, anchor, membersJSON, wipedJSON,
			"2026-10-22T00:00:00.000000000Z", "2026-10-22T00:00:00.000000000Z")
		return err
	})
	if err != nil {
		t.Fatalf("seed running attempt: %v", err)
	}
	return id
}

// TestDestroyAttemptRowLifecycle:拒绝腿零行(无确认 428/锚失配 409 都
// 在效应前落行之前);成功链一行 SETTLED(wiped 全员认账),与
// ReleaseSpace 同事务。
func TestDestroyAttemptRowLifecycle(t *testing.T) {
	db := mustOpenDB(t)
	space, _, mp := seedDestroyableSpace(t, db, true)
	d, _, destroy, _, _ := newTestDestroyer(t, db, testForeignSource{},
		destroyScanAt(mp), destroyScanAt(mp), destroyScanAt(mp), wipedScan())
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	// 拒绝腿一:无确认 → 零行。
	if _, err := d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor}); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("unconfirmed err = %v, want 428", err)
	}
	if rows := attemptRows(t, db, space.UID); len(rows) != 0 {
		t.Fatalf("a refused confirm wrote attempt rows: %+v", rows)
	}
	// 拒绝腿二:锚失配 → 零行。
	forged := destroyAnchor(space.UID, DestroyPrecheck{
		Space: space, Device: gateObsDevice("8:48", "sdd", "pool-fs", "W-16", "S-16", "ext4", 1<<40),
	})
	if _, err := d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: forged, Confirm: true}); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale anchor err = %v, want 409", err)
	}
	if rows := attemptRows(t, db, space.UID); len(rows) != 0 {
		t.Fatalf("a stale anchor wrote attempt rows: %+v", rows)
	}
	// 成功链:一行,SETTLED,成员认账齐全。
	if _, err := d.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true}); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if destroy.calls != 1 {
		t.Fatalf("wipe calls = %d, want exactly one", destroy.calls)
	}
	rows := attemptRows(t, db, space.UID)
	if len(rows) != 1 || rows[0].State != "SETTLED" {
		t.Fatalf("attempt rows after success = %+v, want one SETTLED row", rows)
	}
	if rows[0].Wiped != `["8:16"]` {
		t.Fatalf("wiped after success = %s, want the member acknowledged", rows[0].Wiped)
	}
}

// aggDriftedPartialWipeScan 造残留成员身份漂移的世界:8:32 的 serial 变了。
func aggDriftedPartialWipeScan() *CommittedScan {
	a := gateObsDevice("8:16", "sdb", "", "", "S-16", "", 1<<40)
	b := gateObsDevice("8:32", "sdd", "agg-fs", "", "S-DRIFTED", "btrfs", 1<<40)
	return gateScan(DeviceCoverageComplete, []ObservedDevice{a, b}, nil, []string{"254:1"})
}

// aggForeignSignaturePartialWipeScan 造残留成员携带外来签名的世界:8:32
// 上的文件系统不再是绑定身份。
func aggForeignSignaturePartialWipeScan() *CommittedScan {
	a := gateObsDevice("8:16", "sdb", "", "", "S-16", "", 1<<40)
	b := gateObsDevice("8:32", "sdd", "someone-elses-fs", "", "S-32", "btrfs", 1<<40)
	return gateScan(DeviceCoverageComplete, []ObservedDevice{a, b}, nil, []string{"254:1"})
}

// aggMemberGoneScan 造成员盘缺席的世界:8:32 整行不在观察里。
func aggMemberGoneScan() *CommittedScan {
	a := gateObsDevice("8:16", "sdb", "", "", "S-16", "", 1<<40)
	return gateScan(DeviceCoverageComplete, []ObservedDevice{a}, nil, []string{"254:1"})
}

// TestDestroyResumeRefusals:重入的 typed 拒绝腿——身份钉失配/外来签名/
// 成员缺席/锚失配/台账身份钉失配,全部零擦除、行保持 RUNNING(无盲
// 重试,恢复面只对身份可证的世界开放)。
func TestDestroyResumeRefusals(t *testing.T) {
	membersJSON := `[{"majorMinor":"8:16","serial":"S-16","sizeBytes":1099511627776},{"majorMinor":"8:32","serial":"S-32","sizeBytes":1099511627776}]`
	cases := []struct {
		name   string
		world  func() *CommittedScan
		code   errs.Code
		anchor string // 空 = 原锚
		fsUUID string // 空 = 绑定一致
	}{
		{"member identity pin drift", aggDriftedPartialWipeScan, CodeDeviceIdentityMismatch, "", ""},
		{"residual member carries a foreign signature", aggForeignSignaturePartialWipeScan, CodeDeviceIdentityMismatch, "", ""},
		{"residual member absent from observation", aggMemberGoneScan, errs.CodeNotFound, "", ""},
		{"anchor does not match the durable authorization", func() *CommittedScan { return aggPartialWipeScan() }, errs.CodeVersionConflict, strings.Repeat("a", 64), ""},
		{"binding fs uuid does not match the attempt pin", func() *CommittedScan { return aggPartialWipeScan() }, CodeDeviceIdentityMismatch, "", "someone-elses-fs"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := mustOpenDB(t)
			space, _, _ := seedAggregateSpace(t, db)
			// 原锚来自完好世界的真实预览(授权词形)。
			previewer, _, _ := newAggTestDestroyer(t, db, testForeignSource{},
				[]*CommittedScan{aggScanAttributed(aggMountPoint)}, []string{aggAnonMountTable})
			plan, err := previewer.Preview(context.Background(), space.UID)
			if err != nil {
				t.Fatalf("seed preview: %v", err)
			}
			seedRunningAttempt(t, db, space.UID, plan.Anchor, membersJSON, `["8:16"]`)
			if c.fsUUID != "" {
				// 台账身份钉失配:绑定换写为外来 fs uuid(行钉保持 agg-fs)。
				if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
					_, err := tx.ExecContext(context.Background(),
						`UPDATE space_bindings SET fs_uuid = ? WHERE space_id = ?`, c.fsUUID, space.UID)
					return err
				}); err != nil {
					t.Fatalf("drift binding fs uuid: %v", err)
				}
			}
			anchor := c.anchor
			if anchor == "" {
				anchor = plan.Anchor
			}
			resume, resumeDestroy, _ := newAggTestDestroyer(t, db, testForeignSource{},
				[]*CommittedScan{c.world(), c.world(), c.world()}, []string{aggUmountedTable})
			_, err = resume.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: anchor, Confirm: true})
			if !errs.Is(err, c.code) {
				t.Fatalf("resume err = %v, want typed %s", err, c.code)
			}
			if resumeDestroy.calls != 0 {
				t.Fatalf("a refused resume ran wipes: %+v", resumeDestroy.requests)
			}
			rows := attemptRows(t, db, space.UID)
			if len(rows) != 1 || rows[0].State != "RUNNING" {
				t.Fatalf("attempt row after a refused resume = %+v, want RUNNING (refusal keeps the durable attempt)", rows)
			}
			spaceAfter, err := GetSpace(context.Background(), db, space.UID)
			if err != nil || spaceAfter.Management != ManagementManaged {
				t.Fatalf("space after a refused resume = %+v err=%v, want still Managed", spaceAfter, err)
			}
		})
	}
}

// TestDestroyResumeObservationRecoversLostProgress:崩溃窗重放——残留
// 成员的效应收据已回而进度认账丢失(wiped_json 不含 8:32),续作以
// 「作用域成员现为空白」的世界观察为权威补认:零效应、进度补齐、
// 收口结算(进度是缓存,观察是事实)。
func TestDestroyResumeObservationRecoversLostProgress(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, _ := seedAggregateSpace(t, db)
	previewer, _, _ := newAggTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{aggScanAttributed(aggMountPoint)}, []string{aggAnonMountTable})
	plan, err := previewer.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("seed preview: %v", err)
	}
	membersJSON := `[{"majorMinor":"8:16","serial":"S-16","sizeBytes":1099511627776},{"majorMinor":"8:32","serial":"S-32","sizeBytes":1099511627776}]`
	seedRunningAttempt(t, db, space.UID, plan.Anchor, membersJSON, `["8:16"]`)

	// 世界:两成员都空白(8:32 的擦除效应已落地,认账行未落)。
	resume, resumeDestroy, _ := newAggTestDestroyer(t, db, testForeignSource{},
		[]*CommittedScan{aggWipedScan(), aggWipedScan(), aggWipedScan()}, []string{aggUmountedTable})
	if _, err := resume.Destroy(context.Background(), DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true}); err != nil {
		t.Fatalf("resume with observation-recovered progress: %v", err)
	}
	if resumeDestroy.calls != 0 {
		t.Fatalf("a blank residual member must be acknowledged by observation, not re-wiped: %+v", resumeDestroy.requests)
	}
	rows := attemptRows(t, db, space.UID)
	if len(rows) != 1 || rows[0].State != "SETTLED" || rows[0].Wiped != `["8:16","8:32"]` {
		t.Fatalf("attempt row after observation recovery = %+v, want SETTLED with both members acknowledged", rows)
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementExternal {
		t.Fatalf("space after recovery = %+v err=%v, want External", final, err)
	}
	// 重入的卸载腿幂等收口 APPLIED 记录(探针无证据 → 跳 umount,撤条)。
	gotRec, err := GetMountRecord(context.Background(), db, rec.UID)
	if err != nil || gotRec.State != MountStateRemoved {
		t.Fatalf("mount record after resume = %s err=%v, want REMOVED by the idempotent detach leg", gotRec.State, err)
	}
}
