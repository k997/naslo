package storage

// fuse.mergerfs 记录的挂载证据腿与结算/卸载编排(naslo-bene):分支表
// (冒号连接的目录路径)不是块设备,设备号探针必然无证据——mergerfs
// 记录按「fstype=fuse.mergerfs + 挂载点 + source=fsname」三重证据腿观察
// (2026-10-16 VM 竖切腿4 钉死形态;fsname 是产品铸造身份,挂载表 source
// 随之换写)。结算腿对缺失的挂载零二次发明(不重驱 mount.add);卸载腿
// 与设备记录同一法系。零真挂载:mountinfo/fstab/helper 命令面全注入
// 替身;真机竖切归 tests/vm 腿。

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"syscall"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

const (
	mfFSName      = "mfs-0123456789abcdef"
	mfBranchTable = "/srv/b0:/srv/b1"
	mfMountPoint  = "/mnt/agg"
	mfOptions     = "allow_other,default_permissions,fsname=" + mfFSName
)

// mfMountinfo 是产品词形的 fuse.mergerfs mountinfo 条目(source=fsname;
// 设 fsname= 前 source 是 0:1 内部序号形态,VM 实测)。
func mfMountinfo(source, mountPoint string) string {
	return "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
		"24 1 0:80 / " + mountPoint + " rw - fuse.mergerfs " + source +
		" rw,user_id=0,group_id=0,default_permissions,allow_other\n"
}

// mfStatTarget 缝:挂载点以目录应答,其余缺席;denied 时权限拒绝。
func mfStatTarget(denied bool) func(string) (fs.FileInfo, error) {
	return func(p string) (fs.FileInfo, error) {
		if p == mfMountPoint || p == "/mnt/bare" {
			if denied {
				return nil, fs.ErrPermission
			}
			return fakeDirInfo("agg"), nil
		}
		return nil, fs.ErrNotExist
	}
}

func mfSettleOpts(table string) (MountApplyOptions, *recordingCaller) {
	caller := &recordingCaller{}
	opts := MountApplyOptions{
		FSTabPath:  "/etc/fstab",
		Reader:     fakeMountReader{content: table},
		StatTarget: mfStatTarget(false),
		ReadFstab:  fakeFstabReader(testFstab),
		Caller:     caller,
		Stale:      &fakeInvalidator{},
	}
	return opts, caller
}

func mustRecordMergerfs(t *testing.T, db ControlDB) MountRecord {
	t.Helper()
	return mustRecord(t, db, mfBranchTable, mfMountPoint, MergerfsFSType, mfOptions)
}

// mfUnmountFlip 在 umount 效应落地后把世界翻到「已卸载」(与既有
// vtMountFlip 同构:效应与观察的因果在测试内闭合,无人为时序)。
type mfUnmountFlip struct {
	caller     *recordingCaller
	beforeEvt  string
	afterTable string
}

func (f *mfUnmountFlip) ReadMountTable(_ context.Context) (string, error) {
	for _, a := range f.caller.actions {
		if a == helper.ActionUmount {
			return f.afterTable, nil
		}
	}
	return f.beforeEvt, nil
}

func TestMergerfsProbeLegTripleEvidence(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	rec := mustRecordMergerfs(t, db)
	// 产品词形条目:fstype+挂载点+source 三重全中 → 目标证据(挂载表
	// 设备号随行携带,身份锚是 source=fsname)。
	opts, _ := mfSettleOpts(mfMountinfo(mfFSName, mfMountPoint))
	target, err := probeMergerfsWithOpts(ctx, opts, rec)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if target.DeviceRef != mfBranchTable || target.MountPoint != mfMountPoint ||
		target.FSType != MergerfsFSType || target.DevNumber != "0:80" {
		t.Fatalf("target = %+v, want the branch table at %s (fuse.mergerfs, 0:80)", target, mfMountPoint)
	}
	var e *errs.Error
	// 身份漂移(挂的是默认序号形态的别的聚合) = MISMATCH 拒。
	optsDrift, _ := mfSettleOpts(mfMountinfo("0:1", mfMountPoint))
	_, err = probeMergerfsWithOpts(ctx, optsDrift, rec)
	if !errors.As(err, &e) || e.Code != CodeMountTargetUnresolved || e.Details["reason"] != ReasonMountTargetMismatch {
		t.Fatalf("identity drift err = %v, want %s/%s", err, CodeMountTargetUnresolved, ReasonMountTargetMismatch)
	}
	// 无条目 = NoEvidence(挂载缺席是事实,不是错误)。
	optsEmpty, _ := mfSettleOpts("22 1 254:2 / / rw - ext4 /dev/root rw\n")
	_, err = probeMergerfsWithOpts(ctx, optsEmpty, rec)
	if !errors.As(err, &e) || e.Details["reason"] != ReasonMountTargetNoEvidence {
		t.Fatalf("absent entry err = %v, want %s", err, ReasonMountTargetNoEvidence)
	}
	// 畸形行(行以 fstype 收尾、分隔符后无 source 字段)= 观察噪声跳过,
	// 绝不越界 panic(naslo-d3xmz;修复前 fields[sep+2] 越界)。良好条目
	// 仍照常命中——畸形邻居不拖垮整表。
	optsMalformed, _ := mfSettleOpts(
		"22 1 254:2 / / rw - ext4 /dev/root rw\n" +
			"24 1 0:80 / /mnt/truncated rw - fuse.mergerfs\n" +
			mfMountinfo(mfFSName, mfMountPoint))
	targetM, err := probeMergerfsWithOpts(ctx, optsMalformed, rec)
	if err != nil {
		t.Fatalf("probe over malformed neighbor line: %v", err)
	}
	if targetM.MountPoint != mfMountPoint || targetM.DevNumber != "0:80" {
		t.Fatalf("target over malformed neighbor = %+v, want the healthy entry", targetM)
	}
	// 只有畸形行 = 无证据(跳过不是错误)。
	optsOnlyMalformed, _ := mfSettleOpts("24 1 0:80 / /mnt/truncated rw - fuse.mergerfs\n")
	_, err = probeMergerfsWithOpts(ctx, optsOnlyMalformed, rec)
	if !errors.As(err, &e) || e.Details["reason"] != ReasonMountTargetNoEvidence {
		t.Fatalf("only-malformed err = %v, want %s", err, ReasonMountTargetNoEvidence)
	}
	// 条目在别处 = 记录声明挂载点上无证据(同词;挂载在哪不猜)。
	optsElsewhere, _ := mfSettleOpts(mfMountinfo(mfFSName, "/mnt/elsewhere"))
	_, err = probeMergerfsWithOpts(ctx, optsElsewhere, rec)
	if !errors.As(err, &e) || e.Details["reason"] != ReasonMountTargetNoEvidence {
		t.Fatalf("entry elsewhere err = %v, want %s", err, ReasonMountTargetNoEvidence)
	}
	// 歧义(同挂载点两条 fuse.mergerfs) = AMBIGUOUS 拒。
	optsAmbiguous, _ := mfSettleOpts(mfMountinfo(mfFSName, mfMountPoint) + mfMountinfo("0:1", mfMountPoint))
	_, err = probeMergerfsWithOpts(ctx, optsAmbiguous, rec)
	if !errors.As(err, &e) || e.Details["reason"] != ReasonMountTargetAmbiguous {
		t.Fatalf("ambiguous entries err = %v, want %s", err, ReasonMountTargetAmbiguous)
	}
	// 挂载表读不出 = UNOBSERVABLE(fail closed,读不出 ≠ 没挂)。
	unreadable := MountApplyOptions{Reader: failingReader{}, StatTarget: mfStatTarget(false)}
	if _, err := probeMergerfsWithOpts(ctx, unreadable, rec); !errors.As(err, &e) || e.Details["reason"] != ReasonMountTargetUnobservable {
		t.Fatalf("unreadable table err = %v, want %s", err, ReasonMountTargetUnobservable)
	}
	// 表说挂着而文件系统看不到 = 观察互斥,UNOBSERVABLE。
	optsGone, _ := mfSettleOpts(mfMountinfo(mfFSName, mfMountPoint))
	optsGone.StatTarget = func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }
	if _, err := probeMergerfsWithOpts(ctx, optsGone, rec); !errors.As(err, &e) || e.Details["reason"] != ReasonMountTargetUnobservable {
		t.Fatalf("stat absence err = %v, want %s", err, ReasonMountTargetUnobservable)
	}
	// 挂载点观察被权限挡下 = 权限类别(与设备探针同规)。
	optsDenied, _ := mfSettleOpts(mfMountinfo(mfFSName, mfMountPoint))
	optsDenied.StatTarget = mfStatTarget(true)
	if _, err := probeMergerfsWithOpts(ctx, optsDenied, rec); !errors.As(err, &e) || e.Details["reason"] != ReasonMountTargetPermission {
		t.Fatalf("permission err = %v, want %s", err, ReasonMountTargetPermission)
	}
	// 记录选项无 fsname(历史/手工行) = 只按 fstype+挂载点判定,不因身份
	// 缺席拒绝(身份核验是产品词形的读回面,不是观察腿的前置)。
	bare := mustRecord(t, db, mfBranchTable, "/mnt/bare", MergerfsFSType, "allow_other,default_permissions")
	optsBare, _ := mfSettleOpts(mfMountinfo("0:1", "/mnt/bare"))
	target2, err := probeMergerfsWithOpts(ctx, optsBare, bare)
	if err != nil || target2.MountPoint != "/mnt/bare" {
		t.Fatalf("bare record probe = %+v err %v, want fstype+mountpoint judgement", target2, err)
	}
	// 分派面:fuse.mergerfs 记录走本腿,设备记录走设备号腿(既有语义零
	// 漂移;分支表对 devNumber 探针必然无证据——分派错误立即红)。
	optsDispatch, _ := mfSettleOpts(mfMountinfo(mfFSName, mfMountPoint))
	target3, err := probeRecordWithOpts(ctx, optsDispatch, rec)
	if err != nil || target3.FSType != MergerfsFSType {
		t.Fatalf("record dispatch = %+v err %v, want the mergerfs leg", target3, err)
	}
	devRec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "defaults")
	optsDevice, _ := settleOpts(testMountTable)
	optsDevice.Reader = fakeMountReader{content: testMountTable}
	if _, err := probeRecordWithOpts(ctx, optsDevice, devRec); err != nil {
		t.Fatalf("device record dispatch err = %v, want the device leg", err)
	}
}

func TestMergerfsSettleRefusesToRedriveTheMount(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	rec := mustRecordMergerfs(t, db)
	// 挂载证据缺席:mergerfs 的挂载效应是创建链的 Provider 动词,mount.add
	// 的 fstab 词表不覆盖它——结算腿 typed 拒绝(台账保持 PENDING 如实
	// 等待),绝不二次发明挂载路径。
	opts, caller := mfSettleOpts("22 1 254:2 / / rw - ext4 /dev/root rw\n")
	_, _, err := SettleMount(ctx, db, rec.UID, opts)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeMountTargetUnresolved || e.Details["reason"] != ReasonMountTargetNoEvidence {
		t.Fatalf("settle err = %v, want %s/%s", err, CodeMountTargetUnresolved, ReasonMountTargetNoEvidence)
	}
	if len(caller.actions) != 0 {
		t.Fatalf("settle called %v: the aggregate mount is not re-driven by mount.add", caller.actions)
	}
	got, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil || got.State != MountStatePending {
		t.Fatalf("record after refusal = %+v err %v, want PENDING (拒绝≠落盘≠终态)", got, err)
	}
}

func TestMergerfsSettlePersistsFstabEntry(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	rec := mustRecordMergerfs(t, db)
	// 证据在场:探针直接取得挂载证据 → fstab.add → CAS APPLIED,全程零
	// mount.add(挂载已由效应腿落在场)。
	opts, caller := mfSettleOpts(mfMountinfo(mfFSName, mfMountPoint))
	settled, backup, err := SettleMount(ctx, db, rec.UID, opts)
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.State != MountStateApplied || backup == "" {
		t.Fatalf("settled = %+v backup %q, want APPLIED with a backup path", settled, backup)
	}
	if strings.Join(caller.actions, ",") != "fstab.add" {
		t.Fatalf("helper actions = %v, want exactly [fstab.add]", caller.actions)
	}
	var payload helper.FstabAddPayload
	if err := json.Unmarshal(caller.payloads[0], &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Device != mfBranchTable || payload.FSType != MergerfsFSType {
		t.Fatalf("fstab payload = %+v, want the branch table with fuse.mergerfs", payload)
	}
	if strings.Join(payload.Options, ",") != mfOptions {
		t.Fatalf("fstab options = %v, want the product word form %s", payload.Options, mfOptions)
	}
}

func TestMergerfsDetachUnmountsAndRemoves(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	rec := mustRecordMergerfs(t, db)
	caller := &recordingCaller{}
	reader := &mfUnmountFlip{caller: caller,
		beforeEvt:  mfMountinfo(mfFSName, mfMountPoint),
		afterTable: "22 1 254:2 / / rw - ext4 /dev/root rw\n"}
	opts := MountApplyOptions{
		FSTabPath:  "/etc/fstab",
		Reader:     reader,
		StatTarget: mfStatTarget(false),
		ReadFstab:  fakeFstabReader(testFstab),
		Caller:     caller,
		Stale:      &fakeInvalidator{},
	}
	// 先结算到 APPLIED(挂载在场的世界;flip 读腿只翻 umount 之后的表)。
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); err != nil {
		t.Fatalf("settle: %v", err)
	}
	// 卸载腿:探针定位挂载点 → helper umount → 写后重观察证据缺席 →
	// 撤条腿 fstab.remove。
	removed, err := DetachMount(ctx, db, rec.UID, opts)
	if err != nil {
		t.Fatalf("detach: %v", err)
	}
	if removed.UID != rec.UID {
		t.Fatalf("removed record = %+v, want %s", removed, rec.UID)
	}
	if strings.Join(caller.actions, ",") != "fstab.add,mount.remove,fstab.remove" {
		t.Fatalf("helper actions = %v, want settle,umount,remove in order", caller.actions)
	}
	got, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("record = %+v err %v, want REMOVED", got, err)
	}
}

func TestMergerfsDetachStillMountedFailsClosed(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	rec := mustRecordMergerfs(t, db)
	// umount 应答了而挂载证据仍在:重探针不认账 → STILL_MOUNTED 拒绝,
	// 台账 APPLIED 原样保留(绝不冒充已卸载)。
	caller := &recordingCaller{}
	opts := MountApplyOptions{
		FSTabPath:  "/etc/fstab",
		Reader:     fakeMountReader{content: mfMountinfo(mfFSName, mfMountPoint)},
		StatTarget: mfStatTarget(false),
		ReadFstab:  fakeFstabReader(testFstab),
		Caller:     caller,
		Stale:      &fakeInvalidator{},
	}
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); err != nil {
		t.Fatalf("settle: %v", err)
	}
	_, err := DetachMount(ctx, db, rec.UID, opts)
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != ReasonMountStillMounted {
		t.Fatalf("detach err = %v, want %s", err, ReasonMountStillMounted)
	}
	got, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil || got.State != MountStateApplied {
		t.Fatalf("record after refused detach = %+v err %v, want APPLIED", got, err)
	}
}

// failingReader 是读失败的挂载表替身(fail-closed 钉测用)。
type failingReader struct{}

func (failingReader) ReadMountTable(context.Context) (string, error) {
	return "", syscall.EIO
}
