package storage

// mountpoint_test.go — 挂载点 ensure 腿钉测(naslo-bt4m):首盘链自足的
// 两半事实(挂载点目录存在 + 挂载后 fs 根 inode 属主)由 SettleMount 的
// ensure 腿建立。钉面:
//   - 无证据分支:ensure(建目录)在 mount.add 之前;挂载证据确认后
//     ensure(立属主)在 fstab.add 之前——动作序逐字钉死;
//   - ensure typed 拒绝 → 挂载效应零发出、台账保持 PENDING;
//   - 属主未装配的产品路径记录 → typed INTERNAL 拒绝(不静默跳过);
//   - 挂载根外的记录不在 ensure 腿辖域(行为与钉扎前逐字一致);
//   - 辖域判定的纯函数表(mergerfs/根外/根词形解析失败)。
// 测试世界复用 /mnt/tank 夹具:把 SpacesMountRoot 注入为 /mnt 使记录
// 落在产品根内(默认根 /srv/spaces 之外的世界用于辖域对照)。

import (
	"context"
	"encoding/json"
	"io/fs"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// rootWorldOpts 把 /mnt/tank 夹具世界钉进产品挂载根内并注入服务用户属主
// (生产装配形状:属主取运行身份)。
func rootWorldOpts(t *testing.T, fstab string) (MountApplyOptions, *recordingCaller) {
	t.Helper()
	opts, caller := settleOpts(fstab)
	opts.SpacesMountRoot = "/mnt"
	opts.MountpointOwnerUID = &testMountpointOwnerUID
	opts.MountpointOwnerGID = &testMountpointOwnerGID
	return opts, caller
}

// ensurePayloadOf 取第 at 次呼叫的 payload 并解成 MountpointPayload。
func ensurePayloadOf(t *testing.T, caller *recordingCaller, at int) helper.MountpointPayload {
	t.Helper()
	var p helper.MountpointPayload
	if err := json.Unmarshal(caller.payloads[at], &p); err != nil {
		t.Fatalf("decode ensure payload: %v", err)
	}
	return p
}

// 红绿钉①(目录半边):挂载证据缺席的结算——ensure(建目录)先于
// mount.add,挂载证据确认后 ensure(立属主)先于 fstab.add;首笔 ensure
// payload 携带记录挂载点与装配的服务用户 id 对。
func TestSettleMountEnsuresMountpointDirectoryAndOwnership(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := rootWorldOpts(t, testFstab)
	opts.Reader = settleReader(caller)
	settled, _, err := SettleMount(ctx, db, rec.UID, opts)
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.State != MountStateApplied {
		t.Fatalf("state = %s, want APPLIED", settled.State)
	}
	want := []string{
		helper.ActionMountpointEnsure, // 目录半边(mount 的落点)
		helper.ActionMount,            // 挂载效应
		helper.ActionMountpointEnsure, // 属主半边(挂载后 fs 根 inode)
		helper.ActionFstabAdd,         // 持久化
	}
	if len(caller.actions) != len(want) {
		t.Fatalf("actions = %v, want %v", caller.actions, want)
	}
	for i := range want {
		if caller.actions[i] != want[i] {
			t.Fatalf("actions = %v, want %v", caller.actions, want)
		}
	}
	p := ensurePayloadOf(t, caller, 0)
	if p.Target != "/mnt/tank" || p.UID != testMountpointOwnerUID || p.GID != testMountpointOwnerGID {
		t.Fatalf("ensure payload = %+v, want the recorded mountpoint with the assembled owner", p)
	}
}

// 红绿钉②(拒绝即不写):ensure typed 拒绝(建不成)时挂载效应零发出、
// 台账保持 PENDING——typed 码跨 wire 保真,拒绝带 reason 可操作。
func TestSettleMountEnsureRefusalKeepsPendingWithoutMountEffect(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := rootWorldOpts(t, testFstab)
	opts.Reader = settleReader(caller)
	caller.err = errs.E(helper.CodeHelperGateRefused,
		"mountpoint target refused by the helper gate", "reason", helper.ReasonMountpointParentAbsent)
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); !errs.Is(err, helper.CodeHelperGateRefused) {
		t.Fatalf("settle err = %v, want the helper gate refusal verbatim", err)
	}
	if len(caller.actions) != 1 || caller.actions[0] != helper.ActionMountpointEnsure {
		t.Fatalf("actions = %v, want exactly [mountpoint.ensure] (a refused ensure never reaches the mount effect)", caller.actions)
	}
	got, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil || got.State != MountStatePending {
		t.Fatalf("record = %s err=%v, want PENDING (rejection is not a state change)", got.State, err)
	}
}

// 红绿钉③(属主未装配 = 拒绝,不静默跳过):产品挂载根内的记录而装配
// 未注入服务用户属主——typed INTERNAL,fstaf 效应零发出。
func TestSettleMountRefusesProductMountpointWithoutAssembledOwner(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := settleOpts(testFstab)
	opts.SpacesMountRoot = "/mnt" // 根内记录,但属主两字段缺席
	opts.Reader = mountedTable()
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("settle err = %v, want INTERNAL (an unassembled owner is an assembly defect)", err)
	}
	if len(caller.actions) != 0 {
		t.Fatalf("actions = %v, want none (the ensure leg refuses before any effect)", caller.actions)
	}
	got, _ := GetMountRecord(ctx, db, rec.UID)
	if got.State != MountStatePending {
		t.Fatalf("record = %s, want PENDING", got.State)
	}
}

// 红绿钉④(辖域外不越权):挂载根外的记录(naslo-fe1p 钉扎前的外部
// 世界)不在 ensure 腿辖域——结算行为与钉扎前逐字一致(无 ensure 呼叫,
// 无属主要求)。
func TestSettleMountSkipsEnsureOutsideSpacesRoot(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := settleOpts(testFstab) // 默认根 /srv/spaces:/mnt/tank 在根外
	opts.Reader = settleReader(caller)
	if _, _, err := SettleMount(ctx, db, rec.UID, opts); err != nil {
		t.Fatalf("settle: %v", err)
	}
	for _, a := range caller.actions {
		if a == helper.ActionMountpointEnsure {
			t.Fatalf("an out-of-root record must not be ensured: %v", caller.actions)
		}
	}
}

// 辖域判定的纯函数表:mergerfs 聚合计与根外记录不在辖域;根内记录在
// 辖域;根词形解析失败(装配缺陷)不在辖域。
func TestMountpointEnsureAppliesScope(t *testing.T) {
	cases := []struct {
		name string
		opts MountApplyOptions
		rec  MountRecord
		want bool
	}{
		{"product leaf", MountApplyOptions{SpacesMountRoot: "/srv/spaces"},
			MountRecord{MountPoint: "/srv/spaces/tank", FSType: "ext4"}, true},
		{"root itself never applies", MountApplyOptions{SpacesMountRoot: "/srv/spaces"},
			MountRecord{MountPoint: "/srv/spaces", FSType: "ext4"}, false},
		{"outside the root", MountApplyOptions{SpacesMountRoot: "/srv/spaces"},
			MountRecord{MountPoint: "/mnt/tank", FSType: "ext4"}, false},
		{"mergerfs aggregate", MountApplyOptions{SpacesMountRoot: "/srv/spaces"},
			MountRecord{MountPoint: "/srv/spaces/pool", FSType: MergerfsFSType}, false},
		{"default root", MountApplyOptions{},
			MountRecord{MountPoint: "/srv/spaces/media", FSType: "ext4"}, true},
		{"broken root word form", MountApplyOptions{SpacesMountRoot: "relative/root"},
			MountRecord{MountPoint: "/srv/spaces/media", FSType: "ext4"}, false},
	}
	for _, c := range cases {
		if got := mountpointEnsureApplies(c.opts, c.rec); got != c.want {
			t.Fatalf("%s: applies = %v, want %v", c.name, got, c.want)
		}
	}
}

// boot 对账的结算重试腿同一辖域:挂载根内记录的重试先 ensure(目录/
// 属主)再 mount.add——boot 自愈路径也携带首盘链自足(对照:辖域外的
// boot 重试零 ensure,boot_fstab_test.go 的 /mnt/tank 世界即此)。
func TestFstabBootReconcileSettleRetryEnsuresMountpoint(t *testing.T) {
	w := newFstabBootWorld(t, testFstab)
	w.opts.SpacesMountRoot = "/mnt"
	w.opts.MountpointOwnerUID = &testMountpointOwnerUID
	w.opts.MountpointOwnerGID = &testMountpointOwnerGID
	w.devicePresent(true)
	w.targetReachable(true)
	w.opts.Reader = settleReader(w.caller)
	r := mustFstabBoot(t, w.db, w.opts)
	report, err := r.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := report.Count(FstabBootRowSettled); got != 1 {
		t.Fatalf("settled rows = %d, want 1 (report %+v)", got, report.Rows)
	}
	got, err := GetMountRecord(context.Background(), w.db, w.rec.UID)
	if err != nil || got.State != MountStateApplied {
		t.Fatalf("record = %s err=%v, want APPLIED (the retry heals the missing mountpoint)", got.State, err)
	}
	if len(w.caller.actions) < 2 ||
		w.caller.actions[0] != helper.ActionMountpointEnsure ||
		w.caller.actions[1] != helper.ActionMount {
		t.Fatalf("actions = %v, want [mountpoint.ensure mount.add ...] (the retry creates the leaf before the mount effect)", w.caller.actions)
	}
	_ = fs.ErrNotExist // 保持 io/fs 引用形(与既有夹具同形)
}
