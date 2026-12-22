package storage

// boot_fstab_test.go — fstab 族 PENDING 挂载意图的恢复面钉测(naslo-vxb3)。
//
// 红形场景(票面最坏窗):SettleMount 的 fstab.add 应答丢失(UNCERTAIN)
// ——条目实际落盘而台账保持 PENDING。修复前该状态无任何收口面:
// API/boot 均无重入口,销毁链对 PENDING 走零效应 AbandonMount,无主
// fstab 行每次 boot 自动挂载;PENDING 行对 DeleteSpace/FORMAT 持续计为
// 引用且无解除手段。本文件逐腿钉死修复后的恢复面:
//   - 销毁链台账结算段:AbandonMount 前核对 fstab,行在场即改走撤条路径;
//   - boot 对账(boot_fstab.go):已挂载补结算;挂载证据缺席时按
//     fstab 读回事实 + 设备引用在场性分流(撤条收口/零足迹关闭/结算重试)。

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/sqlite"
)

// orphanedFstabLine 重放 UNCERTAIN fstab.add 窗的落盘事实:fstab 里已有
// (device, mountpoint) 的 managed 行,而台账记录仍是 PENDING。
func orphanedFstabLine(device, mountPoint string) string {
	return testFstab + device + " " + mountPoint + " ext4 defaults 0 0\n"
}

// newOrphanDestroyer 组装「PENDING 意图 + fstab 已有无主行」世界的销毁器:
// 与 newTestDestroyer 同形,仅 fstab 读缝回放含无主行的内容。
func newOrphanDestroyer(t *testing.T, db *sqlite.DB, scans []*CommittedScan,
	fstabContent string) (*SpaceDestroyer, *fakeDestroyEffect, *recordingCaller) {
	t.Helper()
	src := &fakeScanSource{scans: scans}
	destroy := &fakeDestroyEffect{receipt: DestroyReceipt{DeviceRef: "/dev/block/8:16", Cleared: true}}
	refs := &fakeRefResolver{keys: map[string]string{testDeviceRef: "8:16"}}
	pre, err := NewDestroyPrechecker(db, src, refs, testForeignSource{})
	if err != nil {
		t.Fatalf("assemble prechecker: %v", err)
	}
	opts, caller := settleOpts(fstabContent)
	opts.Reader = fakeMountReader{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n"}
	opts.LstatDevice = func(p string) (fs.FileInfo, error) {
		if p == testDeviceRef {
			return fakeBlock("sdb", 8, 16), nil
		}
		return nil, fs.ErrNotExist
	}
	d, err := NewSpaceDestroyer(db, src, destroy, &fakeInvalidator{}, pre, opts)
	if err != nil {
		t.Fatalf("new destroyer: %v", err)
	}
	return d, destroy, caller
}

// 红绿钉①(销毁链腿,票面最坏窗④):PENDING 意图 + fstab 已有无主行时,
// 销毁链的台账结算段不得零效应 Abandon——行在场即改走撤条路径
// (fstab.remove 双字段精确命中),台账与 fstab 一致收口到 REMOVED。
func TestDestroyClosesPendingIntentWithOrphanedFstabLine(t *testing.T) {
	db := mustOpenDB(t)
	space, rec, mp := seedDestroyableSpace(t, db, false) // PENDING 意图
	fstab := orphanedFstabLine(testDeviceRef, mp)
	d, _, caller := newOrphanDestroyer(t, db,
		[]*CommittedScan{destroyScanAt(mp), destroyScanAt(mp), wipedScan()}, fstab)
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
	at := actionIndex(caller.actions, helper.ActionFstabRemove)
	if at < 0 {
		t.Fatalf("an orphaned fstab line must be withdrawn, not abandoned in place: %v", caller.actions)
	}
	var payload helper.FstabRemovePayload
	if err := json.Unmarshal(caller.payloads[at], &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Device != testDeviceRef || payload.MountPoint != mp {
		t.Fatalf("fstab.remove payload = %+v, want the recorded device+mount point", payload)
	}
}

// fstabBootWorld 是 boot 对账测试的世界夹具:一条 PENDING 挂载记录 +
// 可注入的挂载表/fstab/设备引用 lstat 缝。
type fstabBootWorld struct {
	db     *sqlite.DB
	rec    MountRecord
	opts   MountApplyOptions
	caller *recordingCaller
}

// newFstabBootWorld 造一条 PENDING 记录(/dev/sdb1 → /mnt/tank,ext4)。
func newFstabBootWorld(t *testing.T, fstabContent string) *fstabBootWorld {
	t.Helper()
	db := mustOpenDB(t)
	rec := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
	opts, caller := settleOpts(fstabContent)
	return &fstabBootWorld{db: db, rec: rec, opts: opts, caller: caller}
}

// devicePresent 注入设备引用 lstat 缝:true = /dev/sdb1 在场(8:16),
// false = 可证明缺席(fs.ErrNotExist)。
func (w *fstabBootWorld) devicePresent(present bool) {
	w.opts.LstatDevice = func(p string) (fs.FileInfo, error) {
		if present && p == "/dev/sdb1" {
			return fakeBlock("sdb1", 8, 16), nil
		}
		return nil, fs.ErrNotExist
	}
}

// targetReachable 注入挂载点 stat 缝(挂载表报告时目标必可 stat)。
func (w *fstabBootWorld) targetReachable(reachable bool) {
	if !reachable {
		w.opts.StatTarget = func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }
	}
}

// mountedTable 是 /dev/sdb1 已挂在 /mnt/tank 的挂载表(复用 mountpersist
// 钉测的同一世界事实)。
func mountedTable() MountTableReader { return fakeMountReader{content: testMountTable} }

// 红绿钉②(boot 补结算腿):UNCERTAIN fstab.add 窗重放——设备已挂载、
// fstab 已含条目、台账 PENDING。对账后台账与 fstab 一致:记录结算到
// APPLIED,fstab 条目在场(补结算经 SettleMount,挂载效应不重发)。
func TestFstabBootReconcileSettlesTheUncertainFstabAddWindow(t *testing.T) {
	w := newFstabBootWorld(t, orphanedFstabLine("/dev/sdb1", "/mnt/tank"))
	w.devicePresent(true)
	w.targetReachable(true)
	w.opts.Reader = mountedTable()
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
		t.Fatalf("record = %s err=%v, want APPLIED (the ledger must adopt the landed world)", got.State, err)
	}
	if len(w.caller.actions) != 1 || w.caller.actions[0] != helper.ActionFstabAdd {
		t.Fatalf("actions = %v, want exactly [fstab.add] (mount evidence present, no mount effect)", w.caller.actions)
	}
}

// 红绿钉③(结算重试腿):挂载证据缺席而设备在场——意图仍可实现,
// 对账走 SettleMount 重试(挂载效应补位 → fstab.add → APPLIED),
// 绝不撤在场设备的产品条目。
func TestFstabBootReconcileRetriesSettleForPresentDevice(t *testing.T) {
	for _, fstab := range []string{
		orphanedFstabLine("/dev/sdb1", "/mnt/tank"), // 条目在场(UNCERTAIN 窗)
		testFstab, // 条目缺席(效应前拒绝)
	} {
		w := newFstabBootWorld(t, fstab)
		w.devicePresent(true)
		w.targetReachable(true)
		// 挂载表:进场无证据,mount.add 落地后翻面为已挂载。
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
			t.Fatalf("record = %s err=%v, want APPLIED via the settle retry", got.State, err)
		}
		for _, a := range w.caller.actions {
			if a == helper.ActionFstabRemove {
				t.Fatalf("a live intent on a present device must never lose its fstab entry: %v", w.caller.actions)
			}
		}
	}
}

// 红绿钉④(撤条收口腿):fstab 含无主行 + 挂载证据缺席 + 设备可证明
// 缺席——意图永不可达且行是孤儿足迹:撤条收口到 REMOVED,引用腿随之
// 解除(PENDING 不再永久阻塞 DeleteSpace/FORMAT)。
func TestFstabBootReconcileRetiresOrphanedLineWhenDeviceGone(t *testing.T) {
	w := newFstabBootWorld(t, orphanedFstabLine("/dev/sdb1", "/mnt/tank"))
	w.devicePresent(false)
	w.opts.Reader = fakeMountReader{content: unmountedMountTable}
	r := mustFstabBoot(t, w.db, w.opts)
	report, err := r.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := report.Count(FstabBootRowRetired); got != 1 {
		t.Fatalf("retired rows = %d, want 1 (report %+v)", got, report.Rows)
	}
	got, err := GetMountRecord(context.Background(), w.db, w.rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("record = %s err=%v, want REMOVED", got.State, err)
	}
	if actionIndex(w.caller.actions, helper.ActionFstabRemove) < 0 {
		t.Fatalf("the orphaned line must be withdrawn: %v", w.caller.actions)
	}
	// 验收:活跃挂载引用腿清零(DeleteSpace/FORMAT 不再被阻塞)。
	var live []MountRecord
	if err := w.db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		live, err = listLiveMountRecordsForSpace(context.Background(), q, w.rec.SpaceID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(live) != 0 {
		t.Fatalf("live mount records after reconcile: %+v, want none", live)
	}
}

// 红绿钉⑤(零足迹关闭腿):fstab 无条目 + 挂载证据缺席 + 设备可证明
// 缺席——AbandonMount 的「fstab 从未被触碰」前提由读回证明,零效应
// 关闭意图(不撤任何条:没有条可撤)。
func TestFstabBootReconcileAbandonsZeroFootprintWhenDeviceGone(t *testing.T) {
	w := newFstabBootWorld(t, testFstab)
	w.devicePresent(false)
	w.opts.Reader = fakeMountReader{content: unmountedMountTable}
	r := mustFstabBoot(t, w.db, w.opts)
	report, err := r.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := report.Count(FstabBootRowAbandoned); got != 1 {
		t.Fatalf("abandoned rows = %d, want 1 (report %+v)", got, report.Rows)
	}
	got, err := GetMountRecord(context.Background(), w.db, w.rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("record = %s err=%v, want REMOVED", got.State, err)
	}
	if len(w.caller.actions) != 0 {
		t.Fatalf("a zero-footprint closure must dispatch nothing: %v", w.caller.actions)
	}
}

// 拒绝腿:fstab 读不出 = 观察通道失灵(fail-closed,行保持 PENDING,
// 零命令);挂载表歧义 = 探针拒绝逐字上抛(行保持 PENDING)。
func TestFstabBootReconcileRefusals(t *testing.T) {
	t.Run("fstab unreadable", func(t *testing.T) {
		w := newFstabBootWorld(t, testFstab)
		w.devicePresent(false)
		w.opts.Reader = fakeMountReader{content: unmountedMountTable}
		w.opts.ReadFstab = func(string) ([]byte, error) {
			return nil, &fs.PathError{Op: "open", Path: "/etc/fstab", Err: fs.ErrPermission}
		}
		r := mustFstabBoot(t, w.db, w.opts)
		report, err := r.Reconcile(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got := report.Count(FstabBootRowRefused); got != 1 {
			t.Fatalf("refused rows = %d, want 1 (report %+v)", got, report.Rows)
		}
		got, _ := GetMountRecord(context.Background(), w.db, w.rec.UID)
		if got.State != MountStatePending {
			t.Fatalf("record = %s, want PENDING (a refused row keeps its state)", got.State)
		}
		if len(w.caller.actions) != 0 {
			t.Fatalf("refused reconcile dispatched commands: %v", w.caller.actions)
		}
	})
	t.Run("ambiguous mount table", func(t *testing.T) {
		w := newFstabBootWorld(t, testFstab)
		w.devicePresent(true)
		w.targetReachable(true)
		w.opts.Reader = fakeMountReader{content: "23 1 8:16 / /mnt/tank rw - ext4 /dev/sdb1 rw\n" +
			"24 1 8:16 / /mnt/two rw - ext4 /dev/sdb1 rw\n"}
		r := mustFstabBoot(t, w.db, w.opts)
		report, err := r.Reconcile(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got := report.Count(FstabBootRowRefused); got != 1 {
			t.Fatalf("refused rows = %d, want 1 (report %+v)", got, report.Rows)
		}
		if len(report.Rows) == 1 && report.Rows[0].Err == nil {
			t.Fatal("the refusal must carry the probe's typed error verbatim")
		}
		got, _ := GetMountRecord(context.Background(), w.db, w.rec.UID)
		if got.State != MountStatePending {
			t.Fatalf("record = %s, want PENDING", got.State)
		}
	})
}

// 安静对账:APPLIED/REMOVED 行不在 boot 对账面(零事实、零命令)。
func TestFstabBootReconcileQuietOnNonPendingRows(t *testing.T) {
	w := newFstabBootWorld(t, testFstab)
	w.opts.Reader = mountedTable()
	if _, _, err := SettleMount(context.Background(), w.db, w.rec.UID, w.opts); err != nil {
		t.Fatalf("seed settle: %v", err)
	}
	r := mustFstabBoot(t, w.db, w.opts)
	report, err := r.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Facts() != 0 {
		t.Fatalf("non-pending rows must not produce facts: %+v", report.Rows)
	}
	if len(w.caller.actions) != 1 { // 上面 seed settle 的 fstab.add,对账零增量
		t.Fatalf("reconcile dispatched commands on settled rows: %v", w.caller.actions)
	}
}

// errMountReader 是出错挂载表替身(通道失灵世界:观察腿读不出表)。
type errMountReader struct{ err error }

func (e errMountReader) ReadMountTable(context.Context) (string, error) { return "", e.err }

// bothDevicesPresent 把设备引用 lstat 缝扩到两台盘(两行都必须走「证据
// 在场」路径——行序无关的停轮钉测要求两行的首腿都撞同一通道事实)。
func bothDevicesPresent(opts *MountApplyOptions) {
	opts.LstatDevice = func(p string) (os.FileInfo, error) {
		switch p {
		case "/dev/sdb1":
			return fakeBlock("sdb1", 8, 16), nil
		case "/dev/sdb2":
			return fakeBlock("sdb2", 8, 18), nil
		}
		return nil, fs.ErrNotExist
	}
}

// seedSecondPendingMount 落第二条 PENDING 意图(不同 device+挂载点,过
// mount_records_active 部分唯一索引;行序无关)。
func seedSecondPendingMount(t *testing.T, db ControlDB) MountRecord {
	t.Helper()
	rec, err := RecordMount(context.Background(), db, RecordMountSpec{
		SpaceID: "spc-test-2", Device: "/dev/sdb2", MountPoint: "/mnt/tank2", FSType: "ext4",
	})
	if err != nil {
		t.Fatalf("record second mount: %v", err)
	}
	return rec
}

// TestFstabBootReconcileStopsPassOnChannelFailure 钉通道停轮(naslo-mbln7
// 验收②):观察通道类失败是本轮对账的环境事实,不是任何一行的独立事实
// ——对账在第一行通道拒绝处停轮,其余行零触达、原态保持;假死宿主下
// 启动延迟上界 ≈ 一个观察预算,不是行数 × 预算。两个子测分别钉「探针
// 折叠词」(通道失败经探针折成 MOUNT_TARGET_UNOBSERVABLE——折叠用 %v,
// 错误链不保留,通道事实按 reason 识别)与「raw typed 通道词」(命令面
// 透传 UNCERTAIN)都必须停轮;行级事实词(缺席观察/歧义/权限)不停轮
// ——TestFstabBootReconcileRefusals 同批钉死。
func TestFstabBootReconcileStopsPassOnChannelFailure(t *testing.T) {
	t.Run("folded unobservable refusal", func(t *testing.T) {
		db := mustOpenDB(t)
		rec1 := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
		rec2 := seedSecondPendingMount(t, db)
		opts, caller := settleOpts(testFstab)
		bothDevicesPresent(&opts)
		opts.Reader = errMountReader{err: errs.E(errs.CodeServerBusy,
			"storage host legs: the observation channel is unavailable; refresh and retry")}
		r := mustFstabBoot(t, db, opts)
		report, err := r.Reconcile(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if report.Facts() != 1 {
			t.Fatalf("facts = %d (%+v), want 1 — the pass must stop at the channel failure and leave the remaining rows untouched", report.Facts(), report.Rows)
		}
		if report.Rows[0].Outcome != FstabBootRowRefused {
			t.Fatalf("outcome = %s, want REFUSED", report.Rows[0].Outcome)
		}
		for _, rec := range []MountRecord{rec1, rec2} {
			got, err := GetMountRecord(context.Background(), db, rec.UID)
			if err != nil || got.State != MountStatePending {
				t.Fatalf("record %s = %s err=%v, want PENDING (rows keep their states until the facts change)", rec.UID, got.State, err)
			}
		}
		if len(caller.actions) != 0 {
			t.Fatalf("a wedged observation channel dispatched commands: %v", caller.actions)
		}
	})
	t.Run("raw typed channel word", func(t *testing.T) {
		db := mustOpenDB(t)
		rec1 := mustRecord(t, db, "/dev/sdb1", "/mnt/tank", "ext4", "")
		rec2 := seedSecondPendingMount(t, db)
		opts, caller := settleOpts(testFstab)
		bothDevicesPresent(&opts)
		opts.Reader = fakeMountReader{content: unmountedMountTable}
		caller.err = errs.E(errs.CodeOperationUncertain,
			"storage host legs: the call was dispatched and the channel failed; the effect may have landed")
		r := mustFstabBoot(t, db, opts)
		report, err := r.Reconcile(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if report.Facts() != 1 {
			t.Fatalf("facts = %d (%+v), want 1 — a raw typed channel word must stop the pass the same way", report.Facts(), report.Rows)
		}
		if !errs.Is(report.Rows[0].Err, errs.CodeOperationUncertain) {
			t.Fatalf("refusal = %v, want the raw typed channel word verbatim", report.Rows[0].Err)
		}
		for _, rec := range []MountRecord{rec1, rec2} {
			got, err := GetMountRecord(context.Background(), db, rec.UID)
			if err != nil || got.State != MountStatePending {
				t.Fatalf("record %s = %s err=%v, want PENDING", rec.UID, got.State, err)
			}
		}
	})
}

// mustFstabBoot 装配 boot 对账器(构造失败 = 部署错误,测试即刻红)。
func mustFstabBoot(t *testing.T, db ControlDB, opts MountApplyOptions) *FstabBootReconciler {
	t.Helper()
	r, err := NewFstabBootReconciler(db, opts)
	if err != nil {
		t.Fatalf("assemble fstab boot reconciler: %v", err)
	}
	return r
}
