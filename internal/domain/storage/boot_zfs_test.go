package storage_test

// ZFS boot 对账腿的域级竖切(naslo-hrw3):枚举 storage_zfs_pool_records
// 逐行——身份(在场核 GUID/缺席走 cachefile 导入)→ 挂载观察
// (SettleZFSDatasetMount 同款观察词)→ 证据缺席恢复(MountDataset 效应
// + 重观察)→ 台账 CAS(PENDING→MOUNTED,SettleZFSDatasetMount 同款
// 结算词)。零真效应:池动词/导入白名单/挂载效应/挂载表全替身;实机
// 词形(zpool import 经 cachefile 的跨重启行为、重启后 mountinfo fstype=
// zfs 词)归 VM 轮 naslo-pt2s 首钉,如实登记。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// vtBootPools 是 boot 对账腿的池动词替身:身份读三态(在场值/观测缺席/
// transport 错误)+ 导入(回放收据 GUID 或失败)。
type vtBootPools struct {
	guidCalls   int
	importCalls int
	importReqs  []vtBootImportReq
	// guid 非空 = 池在场,身份读回该值;guidErr 非空 = 身份读失败;
	// 两者全空 = 观测到缺席(Provider 词:typed OBSERVATION_STALE)。
	guid    string
	guidErr error
	// importGUID 是导入收据的池 GUID(缺省 = 请求的期望 GUID)。
	importGUID string
	// importErr 模拟导入失败(逐字上抛)。
	importErr error
}

type vtBootImportReq struct {
	Name         string
	ExpectedGUID string
	Members      []string
}

func (f *vtBootPools) ReadPoolGUID(context.Context, string) (string, error) {
	f.guidCalls++
	switch {
	case f.guidErr != nil:
		return "", f.guidErr
	case f.guid != "":
		return f.guid, nil
	default:
		return "", errs.E(errs.CodeObservationStale,
			"zfs: pool identity read observed absence (exit != 0)", "pool", "nsl-0123456789abcdef")
	}
}

func (f *vtBootPools) ImportPool(_ context.Context, name, expectedGUID string, members []string) (string, error) {
	f.importCalls++
	f.importReqs = append(f.importReqs, vtBootImportReq{Name: name, ExpectedGUID: expectedGUID,
		Members: append([]string(nil), members...)})
	if f.importErr != nil {
		return "", f.importErr
	}
	if f.importGUID != "" {
		return f.importGUID, nil
	}
	return expectedGUID, nil
}

// vtBootAllowlist 是导入白名单替身。
type vtBootAllowlist struct {
	calls int
	refs  []string
	err   error
}

func (f *vtBootAllowlist) ImportMemberRefs(context.Context) ([]string, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.refs, nil
}

// vtBootTable 是挂载表替身:挂载效应(mounter)落地后渲染 fstype=zfs
// 条目,效应前回放 before(zfMountTable 同款因果闭合形状)。
type vtBootTable struct {
	mounter    *zfMounter
	mountPoint string
	before     string
}

func (f vtBootTable) ReadMountTable(_ context.Context) (string, error) {
	if f.mounter.calls > 0 && len(f.mounter.datasets) > 0 {
		dataset := f.mounter.datasets[len(f.mounter.datasets)-1]
		return "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
			"24 1 0:80 / " + f.mountPoint + " rw - zfs " + dataset + " rw\n", nil
	}
	return f.before, nil
}

// bootZFSMountedTable 渲染一条已挂载的 fstype=zfs 世界(MOUNTED 行
// INTACT 腿/PENDING 行免效应结算腿)。
func bootZFSMountedTable(mountPoint, dataset string) string {
	return "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
		"24 1 0:80 / " + mountPoint + " rw - zfs " + dataset + " rw\n"
}

// bootAssemble 组装 boot 对账器:真实临时目录作挂载点(观察腿的 stat 缝
// 走真实 os.Stat),真实临时 fstab 路径(validate 必填,本腿不触 fstab
// 动词)。
func bootAssemble(t *testing.T, pools *vtBootPools, allowlist *vtBootAllowlist,
	mounter *zfMounter, table storage.MountTableReader) (*storage.ZFSBootReconciler, *sqlite.DB) {
	t.Helper()
	db := vtDB(t)
	reconciler, err := storage.NewZFSBootReconciler(db, pools, allowlist,
		storage.MountApplyOptions{
			FSTabPath:       filepath.Join(t.TempDir(), "fstab"),
			Caller:          &vtCaller{},
			Reader:          table,
			Stale:           &vtInvalidator{},
			StatTarget:      os.Stat,
			ZFSDatasetMount: mounter,
		})
	if err != nil {
		t.Fatalf("assemble zfs boot reconciler: %v", err)
	}
	return reconciler, db
}

// bootSeed 落一条 zfs 记录(PENDING;zfzAssemble 同形直落台账)。guid
// 可覆写(多行并存的台账受 UNIQUE(pool_guid) 约束,各行身份必须互异)。
func bootSeed(t *testing.T, db *sqlite.DB, name, mountPoint, guid string) storage.ZFSRecord {
	t.Helper()
	_, _, record, err := storage.CreateManagedSpaceWithZFSIntent(context.Background(), db,
		storage.SpaceSpec{Name: name}, storage.SpaceAuditFact{Actor: "usr-setup"},
		storage.BindingSpec{Provider: storage.BackendZFS, FsUUID: guid, Path: mountPoint},
		storage.ZFSRecordSpec{PoolName: "nsl-0123456789abcdef", PoolGUID: guid,
			Dataset: "nsl-0123456789abcdef/data", MountPoint: mountPoint})
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	return record
}

// bootSeedMounted 落一条 MOUNTED 记录:先 PENDING 落账,再经
// SettleZFSDatasetMount(挂载替身+已挂载表)真实结算——结算词与生产同源。
func bootSeedMounted(t *testing.T, db *sqlite.DB, name, mountPoint, guid string) storage.ZFSRecord {
	t.Helper()
	rec := bootSeed(t, db, name, mountPoint, guid)
	mounter := &zfMounter{}
	settled, err := storage.SettleZFSDatasetMount(context.Background(), db, rec.UID,
		storage.MountApplyOptions{
			FSTabPath:       filepath.Join(t.TempDir(), "fstab"),
			Caller:          &vtCaller{},
			Reader:          vtMountTable{content: bootZFSMountedTable(mountPoint, rec.Dataset)},
			Stale:           &vtInvalidator{},
			StatTarget:      os.Stat,
			ZFSDatasetMount: mounter,
		})
	if err != nil {
		t.Fatalf("seed mounted row: %v", err)
	}
	return settled
}

// bootRow 读回台账行(结局断言用)。
func bootRow(t *testing.T, db *sqlite.DB, uid string) storage.ZFSRecord {
	t.Helper()
	rec, err := storage.GetZFSRecord(context.Background(), db, uid)
	if err != nil {
		t.Fatalf("reload record: %v", err)
	}
	return rec
}

// TestZFSBootReconcileRestoresPendingRow:PENDING 行的正常恢复腿——池
// 缺席→白名单导入(身份绑定:期望 GUID=台账 GUID,成员白名单逐字透传)→
// 挂载证据缺席→MountDataset 效应→重观察认账→CAS MOUNTED。
func TestZFSBootReconcileRestoresPendingRow(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{} // 观测到缺席
	allowlist := &vtBootAllowlist{refs: []string{rdRefA + "-part1", rdRefB + "-part1"}}
	mounter := &zfMounter{}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtBootTable{
		mounter: mounter, mountPoint: mountPoint,
		before: "22 1 254:2 / / rw - ext4 /dev/root rw\n",
	})
	rec := bootSeed(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(report.Rows) != 1 || report.Rows[0].Outcome != storage.ZFSBootRowSettled {
		t.Fatalf("outcome = %+v, want one SETTLED row", report.Rows)
	}
	if report.Count(storage.ZFSBootRowSettled) != 1 || report.Facts() != 1 {
		t.Fatalf("report counts: settled=%d facts=%d", report.Count(storage.ZFSBootRowSettled), report.Facts())
	}
	// 导入腿:期望 GUID=台账 GUID,白名单逐字透传。
	if pools.importCalls != 1 || len(pools.importReqs) != 1 {
		t.Fatalf("import calls = %d, want 1", pools.importCalls)
	}
	req := pools.importReqs[0]
	if req.Name != "nsl-0123456789abcdef" || req.ExpectedGUID != zfGUID {
		t.Fatalf("import request = %+v, want identity-bound (name + ledger guid)", req)
	}
	if len(req.Members) != 2 || req.Members[0] != rdRefA+"-part1" || req.Members[1] != rdRefB+"-part1" {
		t.Fatalf("import members = %v, want allowlist verbatim", req.Members)
	}
	// 挂载恢复腿:效应恰好一次,寻址数据集名。
	if mounter.calls != 1 || mounter.datasets[0] != "nsl-0123456789abcdef/data" {
		t.Fatalf("mount effect calls=%d datasets=%v", mounter.calls, mounter.datasets)
	}
	// 台账:PENDING→MOUNTED 落定。
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStateMounted {
		t.Fatalf("row state = %s, want MOUNTED", row.State)
	}
}

// TestZFSBootReconcileMountedDriftRestored:MOUNTED 行漂移——池在场
// (GUID 相符)但挂载证据缺席→恢复动作→重观察认账→世界还原,台账零写
// (行保持 MOUNTED,updated_at 不动——绝不盲 CAS,无降级词)。
func TestZFSBootReconcileMountedDriftRestored(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{guid: zfGUID} // 在场且身份相符
	allowlist := &vtBootAllowlist{}
	mounter := &zfMounter{}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtBootTable{
		mounter: mounter, mountPoint: mountPoint,
		before: "22 1 254:2 / / rw - ext4 /dev/root rw\n",
	})
	rec := bootSeedMounted(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(report.Rows) != 1 || report.Rows[0].Outcome != storage.ZFSBootRowRestored {
		t.Fatalf("outcome = %+v, want one RESTORED row", report.Rows)
	}
	if pools.importCalls != 0 || allowlist.calls != 0 {
		t.Fatalf("pool absent legs must not run for a present pool (import=%d allowlist=%d)",
			pools.importCalls, allowlist.calls)
	}
	if mounter.calls != 1 {
		t.Fatalf("mount effect calls = %d, want exactly one recovery effect", mounter.calls)
	}
	row := bootRow(t, db, rec.UID)
	if row.State != storage.ZFSMountStateMounted || !row.UpdatedAt.Equal(rec.UpdatedAt) {
		t.Fatalf("mounted row must keep its ledger facts untouched (state=%s updated moved=%v)",
			row.State, !row.UpdatedAt.Equal(rec.UpdatedAt))
	}
}

// TestZFSBootReconcileMountedIntact:MOUNTED 行观察认账——无事发生,
// 零效应零写。
func TestZFSBootReconcileMountedIntact(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{guid: zfGUID}
	allowlist := &vtBootAllowlist{}
	mounter := &zfMounter{}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{
		content: bootZFSMountedTable(mountPoint, "nsl-0123456789abcdef/data"),
	})
	rec := bootSeedMounted(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(report.Rows) != 1 || report.Rows[0].Outcome != storage.ZFSBootRowIntact {
		t.Fatalf("outcome = %+v, want one INTACT row", report.Rows)
	}
	if pools.importCalls != 0 || mounter.calls != 0 {
		t.Fatalf("intact row must drive no effects (import=%d mount=%d)", pools.importCalls, mounter.calls)
	}
	if row := bootRow(t, db, rec.UID); row.UpdatedAt.Equal(rec.UpdatedAt) != true {
		t.Fatal("intact row must not be rewritten")
	}
}

// TestZFSBootReconcilePendingAlreadyMounted:PENDING 行但挂载证据已在
// (导入 fence 被世界翻过的形态)——免效应结算:直接 CAS PENDING→MOUNTED,
// MountDataset 零调用(SettleMount 探针先行的同形)。
func TestZFSBootReconcilePendingAlreadyMounted(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{guid: zfGUID}
	allowlist := &vtBootAllowlist{}
	mounter := &zfMounter{}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{
		content: bootZFSMountedTable(mountPoint, "nsl-0123456789abcdef/data"),
	})
	rec := bootSeed(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(report.Rows) != 1 || report.Rows[0].Outcome != storage.ZFSBootRowSettled {
		t.Fatalf("outcome = %+v, want one SETTLED row", report.Rows)
	}
	if mounter.calls != 0 {
		t.Fatalf("mount effect calls = %d, want 0 (evidence already present)", mounter.calls)
	}
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStateMounted {
		t.Fatalf("row state = %s, want MOUNTED", row.State)
	}
}

// TestZFSBootReconcilePoolAbsentWorldEmpty:池缺席且观察世界零 zfs_member
// 证据(盘不在/池被外域销毁)= typed 观察(reason=ZFS_BOOT_POOL_ABSENT),
// 行保持原态,导入效应零调用。
func TestZFSBootReconcilePoolAbsentWorldEmpty(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{}
	allowlist := &vtBootAllowlist{refs: nil}
	mounter := &zfMounter{}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{content: ""})
	rec := bootSeed(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	row := report.Rows[0]
	if row.Outcome != storage.ZFSBootRowRefused {
		t.Fatalf("outcome = %s, want REFUSED", row.Outcome)
	}
	if row.Err == nil || !errs.Is(row.Err, errs.CodeObservationStale) {
		t.Fatalf("refusal = %v, want typed OBSERVATION_STALE", row.Err)
	}
	var e *errs.Error
	if !errors.As(row.Err, &e) || e.Details["reason"] != storage.ReasonZFSBootPoolAbsent {
		t.Fatalf("refusal reason = %+v, want ZFS_BOOT_POOL_ABSENT", e)
	}
	if pools.importCalls != 0 {
		t.Fatalf("import calls = %d, want 0 (no member evidence, no import)", pools.importCalls)
	}
	if after := bootRow(t, db, rec.UID); after.State != storage.ZFSMountStatePending {
		t.Fatalf("row state = %s, want PENDING untouched", after.State)
	}
}

// TestZFSBootReconcileImportRefused:池缺席但导入失败(内核确定性拒绝,
// 如成员盘残缺)——typed 拒绝,行保持原态;白名单确实被消费过。
func TestZFSBootReconcileImportRefused(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{importErr: errs.E(errs.CodeDependencyBlocked,
		"zfs: zpool.import.pool exited 1: cannot import 'nsl-0123456789abcdef': no such device available")}
	allowlist := &vtBootAllowlist{refs: []string{rdRefA + "-part1"}}
	mounter := &zfMounter{}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{content: ""})
	rec := bootSeed(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	row := report.Rows[0]
	if row.Outcome != storage.ZFSBootRowRefused || row.Err == nil {
		t.Fatalf("outcome = %+v, want REFUSED with typed error", row)
	}
	if pools.importCalls != 1 || allowlist.calls != 1 {
		t.Fatalf("import=%d allowlist=%d, want 1/1", pools.importCalls, allowlist.calls)
	}
	if mounter.calls != 0 {
		t.Fatalf("mount calls = %d, want 0 (import refused before mount leg)", mounter.calls)
	}
	if after := bootRow(t, db, rec.UID); after.State != storage.ZFSMountStatePending {
		t.Fatalf("row state = %s, want PENDING untouched", after.State)
	}
}

// TestZFSBootReconcileGUIDMismatchConflict:名字背后的池 GUID 与台账不符
// (名字同≠身份同)= typed 冲突行显式呈现(DEVICE_IDENTITY_MISMATCH),
// 行保持原态,零效应。
func TestZFSBootReconcileGUIDMismatchConflict(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{guid: "99999999999999999999"} // 名同 GUID 异
	allowlist := &vtBootAllowlist{}
	mounter := &zfMounter{}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{content: ""})
	rec := bootSeed(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	row := report.Rows[0]
	if row.Outcome != storage.ZFSBootRowConflict {
		t.Fatalf("outcome = %s, want CONFLICT", row.Outcome)
	}
	if !errs.Is(row.Err, storage.CodeDeviceIdentityMismatch) {
		t.Fatalf("conflict = %v, want DEVICE_IDENTITY_MISMATCH", row.Err)
	}
	if pools.importCalls != 0 || mounter.calls != 0 {
		t.Fatalf("effects must not run on identity conflict (import=%d mount=%d)",
			pools.importCalls, mounter.calls)
	}
	if after := bootRow(t, db, rec.UID); after.State != storage.ZFSMountStatePending {
		t.Fatalf("row state = %s, want PENDING untouched", after.State)
	}
}

// TestZFSBootReconcileImportReceiptMismatchConflict:导入收据 GUID 与台账
// 不符(保险带;Provider 面已按期望 GUID 认账)——typed 冲突,行保持原态。
func TestZFSBootReconcileImportReceiptMismatchConflict(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{importGUID: "88888888888888888888"}
	allowlist := &vtBootAllowlist{refs: []string{rdRefA + "-part1"}}
	mounter := &zfMounter{}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{content: ""})
	rec := bootSeed(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	row := report.Rows[0]
	if row.Outcome != storage.ZFSBootRowConflict || !errs.Is(row.Err, storage.CodeDeviceIdentityMismatch) {
		t.Fatalf("outcome = %+v, want CONFLICT/identity mismatch", row)
	}
	if after := bootRow(t, db, rec.UID); after.State != storage.ZFSMountStatePending {
		t.Fatalf("row state = %s, want PENDING untouched", after.State)
	}
}

// TestZFSBootReconcileMountFailureKeepsRow:恢复动作失败(挂载效应拒绝)
// ——行保持原态 + typed 拒绝记录,绝不盲 CAS(fstab 链恢复失败同款)。
func TestZFSBootReconcileMountFailureKeepsRow(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{guid: zfGUID}
	allowlist := &vtBootAllowlist{}
	mounter := &zfMounter{err: errs.E(errs.CodeDependencyBlocked,
		"zfs: zfs.mount.dataset exited 1: filesystem already mounted")}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{content: ""})
	rec := bootSeed(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	row := report.Rows[0]
	if row.Outcome != storage.ZFSBootRowRefused || row.Err == nil {
		t.Fatalf("outcome = %+v, want REFUSED with typed error", row)
	}
	if !strings.Contains(row.Err.Error(), "dataset mount") {
		t.Fatalf("refusal = %v, want the mount leg in the causal chain", row.Err)
	}
	if after := bootRow(t, db, rec.UID); after.State != storage.ZFSMountStatePending {
		t.Fatalf("row state = %s, want PENDING untouched", after.State)
	}
}

// TestZFSBootReconcileIdentityTransportError:身份读 transport 错误
// (证明不了在场也证明不了缺席)——typed 拒绝,行保持原态,导入零调用
// (fail-closed,不把读不出当缺席)。
func TestZFSBootReconcileIdentityTransportError(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{guidErr: errs.E(errs.CodeOperationUncertain,
		"agg call failed after dispatch (the effect may have landed)")}
	allowlist := &vtBootAllowlist{refs: []string{rdRefA + "-part1"}}
	mounter := &zfMounter{}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{content: ""})
	rec := bootSeed(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	row := report.Rows[0]
	if row.Outcome != storage.ZFSBootRowRefused || row.Err == nil {
		t.Fatalf("outcome = %+v, want REFUSED", row)
	}
	if pools.importCalls != 0 {
		t.Fatalf("import calls = %d, want 0 (unreadable identity is not absence)", pools.importCalls)
	}
	if after := bootRow(t, db, rec.UID); after.State != storage.ZFSMountStatePending {
		t.Fatalf("row state = %s, want PENDING untouched", after.State)
	}
}

// TestZFSBootReconcileRowsIndependent:逐行独立——一条漂移 MOUNTED 行与
// 一条池缺席 PENDING 行同报告,各自结局如实,互不阻断。
func TestZFSBootReconcileRowsIndependent(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mountA := filepath.Join(root, "a")
	mountB := filepath.Join(root, "b")
	for _, p := range []string{mountA, mountB} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	db := vtDB(t)
	mounted := bootSeedMounted(t, db, "tank-a", mountA, zfGUID)
	pending := bootSeed(t, db, "tank-b", mountB, "13584463017994821389")
	// 表替身:mountedA 的条目在场;两池都观测到缺席,世界零 zfs_member
	// 证据 → 两行都走池缺席 typed 观察(行不盲改,与表证据无关)。
	mounter := &zfMounter{}
	reconciler, err := storage.NewZFSBootReconciler(db,
		&vtBootPools{},     // 两池都观测到缺席
		&vtBootAllowlist{}, // 世界零 zfs_member 证据 → 两行都是池缺席 typed 观察
		storage.MountApplyOptions{
			FSTabPath:       filepath.Join(t.TempDir(), "fstab"),
			Caller:          &vtCaller{},
			Reader:          vtMountTable{content: bootZFSMountedTable(mountA, mounted.Dataset)},
			Stale:           &vtInvalidator{},
			StatTarget:      os.Stat,
			ZFSDatasetMount: mounter,
		})
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(report.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(report.Rows))
	}
	for _, row := range report.Rows {
		if row.Outcome != storage.ZFSBootRowRefused {
			t.Fatalf("row %s outcome = %s, want REFUSED (pool absent)", row.Record.UID, row.Outcome)
		}
	}
	// 池缺席 typed 观察的行不盲改:两行状态原样。
	if row := bootRow(t, db, mounted.UID); row.State != storage.ZFSMountStateMounted {
		t.Fatalf("mounted row = %s, want MOUNTED untouched", row.State)
	}
	if row := bootRow(t, db, pending.UID); row.State != storage.ZFSMountStatePending {
		t.Fatalf("pending row = %s, want PENDING untouched", row.State)
	}
}

// TestZFSBootReconcileEmptyLedgerQuiet:零行 = 安静 boot,零效应零错误。
func TestZFSBootReconcileEmptyLedgerQuiet(t *testing.T) {
	ctx := context.Background()
	pools := &vtBootPools{}
	mounter := &zfMounter{}
	reconciler, _ := bootAssemble(t, pools, &vtBootAllowlist{}, mounter, vtMountTable{content: ""})
	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.Facts() != 0 || len(report.Rows) != 0 {
		t.Fatalf("report = %+v, want empty", report.Rows)
	}
	if pools.guidCalls != 0 || mounter.calls != 0 {
		t.Fatalf("zero rows must drive zero effects (guid=%d mount=%d)", pools.guidCalls, mounter.calls)
	}
}

// TestZFSBootReconcilerConstructorRefusals:端口缺席 = 部署错误,构造期
// typed INTERNAL(纪律 7);挂载效应缝缺席同拒(恢复腿没有可退化形态)。
func TestZFSBootReconcilerConstructorRefusals(t *testing.T) {
	db := vtDB(t)
	full := storage.MountApplyOptions{
		FSTabPath:       "/etc/fstab",
		Caller:          &vtCaller{},
		Reader:          vtMountTable{},
		Stale:           &vtInvalidator{},
		ZFSDatasetMount: &zfMounter{},
	}
	cases := []struct {
		name    string
		build   func() error
		wantSub string
	}{
		{"nil pools", func() error {
			_, err := storage.NewZFSBootReconciler(db, nil, &vtBootAllowlist{}, full)
			return err
		}, "pool ops"},
		{"nil allowlist", func() error {
			_, err := storage.NewZFSBootReconciler(db, &vtBootPools{}, nil, full)
			return err
		}, "allowlist"},
		{"nil mounter seam", func() error {
			_, err := storage.NewZFSBootReconciler(db, &vtBootPools{}, &vtBootAllowlist{},
				storage.MountApplyOptions{FSTabPath: "/etc/fstab", Caller: &vtCaller{},
					Reader: vtMountTable{}, Stale: &vtInvalidator{}})
			return err
		}, "dataset mount effect port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.build()
			if err == nil || !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("err = %v, want typed INTERNAL mentioning %q", err, tc.wantSub)
			}
		})
	}
	if _, err := storage.NewZFSBootReconciler(nil, &vtBootPools{}, &vtBootAllowlist{}, full); err == nil {
		t.Fatal("nil db must refuse")
	}
}

// bootSeedExported 落一条 EXPORTED 记录:先 MOUNTED(结算词),再经域动词
// ExportSpace(替身池:在场且身份相符)——与生产 EXPORTED 行同一产生路径。
func bootSeedExported(t *testing.T, db *sqlite.DB, name, mountPoint, guid string) storage.ZFSRecord {
	t.Helper()
	rec := bootSeedMounted(t, db, name, mountPoint, guid)
	pools := &vtExportPools{guid: guid}
	got, _, err := storage.ExportSpace(context.Background(), db, pools, &vtInvalidator{}, rec.SpaceID)
	if err != nil {
		t.Fatalf("seed exported row: %v", err)
	}
	return got
}

// TestZFSBootReconcileExportedAbsentKeepsExported:验收 ② 前半 + 裁决 4
// 承重墙——EXPORTED 行池缺席 = 正常:绝不自动导入(导入/挂载效应零调用、
// 白名单零消费),行保持 EXPORTED。
func TestZFSBootReconcileExportedAbsentKeepsExported(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	pools := &vtBootPools{} // 观测到缺席
	allowlist := &vtBootAllowlist{refs: []string{rdRefA + "-part1"}}
	mounter := &zfMounter{}
	reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{content: ""})
	rec := bootSeedExported(t, db, "tank", mountPoint, zfGUID)

	report, err := reconciler.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(report.Rows) != 1 || report.Rows[0].Outcome != storage.ZFSBootRowExportedKept {
		t.Fatalf("outcome = %+v, want one EXPORTED_KEPT row (absence is the normal world for a temporarily offline pool)", report.Rows)
	}
	if pools.importCalls != 0 || allowlist.calls != 0 || mounter.calls != 0 {
		t.Fatalf("EXPORTED row must drive no effects (import=%d allowlist=%d mount=%d): boot reconcile never auto-imports an exported pool",
			pools.importCalls, allowlist.calls, mounter.calls)
	}
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStateExported {
		t.Fatalf("row state = %s, want EXPORTED kept", row.State)
	}
}

// TestZFSBootReconcileExportedPresentIsConflict:验收 ② 后半——EXPORTED 行
// 池在场(身份相符或异身份同词)都是 typed 冲突『被外部导入』呈现:行
// 保持 EXPORTED,零导入/挂载效应,人工/显式动词处置。
func TestZFSBootReconcileExportedPresentIsConflict(t *testing.T) {
	for _, tc := range []struct {
		name string
		guid string
	}{
		{"same identity imported by an outside actor", zfGUID},
		{"foreign identity behind the ledger name", "9999999999999999999"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			mountPoint := filepath.Join(t.TempDir(), "tank")
			_ = os.MkdirAll(mountPoint, 0o755)
			pools := &vtBootPools{guid: tc.guid} // 在场
			allowlist := &vtBootAllowlist{}
			mounter := &zfMounter{}
			reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{content: ""})
			rec := bootSeedExported(t, db, "tank", mountPoint, zfGUID)

			report, err := reconciler.Reconcile(ctx)
			if err != nil {
				t.Fatalf("reconcile: %v", err)
			}
			row := report.Rows[0]
			if row.Outcome != storage.ZFSBootRowConflict {
				t.Fatalf("outcome = %s, want CONFLICT (a present pool contradicts a temporarily offline row)", row.Outcome)
			}
			if row.Err == nil || !errs.Is(row.Err, storage.CodeDeviceIdentityMismatch) {
				t.Fatalf("conflict err = %v, want typed DEVICE_IDENTITY_MISMATCH", row.Err)
			}
			var e *errs.Error
			if !errors.As(row.Err, &e) || e.Details["reason"] != storage.ReasonZFSBootExportedPoolPresent {
				t.Fatalf("conflict reason = %+v, want ZFS_BOOT_EXPORTED_POOL_PRESENT", e)
			}
			if pools.importCalls != 0 || mounter.calls != 0 {
				t.Fatalf("conflict row must drive no effects (import=%d mount=%d)", pools.importCalls, mounter.calls)
			}
			if after := bootRow(t, db, rec.UID); after.State != storage.ZFSMountStateExported {
				t.Fatalf("row state = %s, want EXPORTED kept for explicit adjudication", after.State)
			}
		})
	}
}

// TestZFSBootReconcileStopsPassOnChannelFailure 钉通道停轮(naslo-mbln7
// 验收②,zfs 族):观察通道类失败是本轮对账的环境事实,不是任何一行的
// 独立事实——对账在第一行通道拒绝处停轮,其余行零触达(身份读单次)、
// 零效应(导入白名单/挂载动词零调用)、原态保持;假死宿主下启动延迟上界
// ≈ 一个预算,不是行数 × 预算。两个子测分别钉 raw SERVER_BUSY(观察腿
// 折叠词)与 raw OPERATION_UNCERTAIN(身份读经 agg 通道,假死宿主下通道
// 超时折 UNCERTAIN)都必须停轮;池缺席的 typed 观察(OBSERVATION_STALE)
// 不停轮——TestZFSBootReconcileRowsIndependent 同批钉死。
func TestZFSBootReconcileStopsPassOnChannelFailure(t *testing.T) {
	for _, tc := range []struct {
		name     string
		guidErr  error
		wantCode errs.Code
	}{
		{"server busy", errs.E(errs.CodeServerBusy,
			"storage host legs: the observation channel is unavailable; refresh and retry"), errs.CodeServerBusy},
		{"channel uncertain", errs.E(errs.CodeOperationUncertain,
			"agg call failed after dispatch (the effect may have landed)"), errs.CodeOperationUncertain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pools := &vtBootPools{guidErr: tc.guidErr}
			allowlist := &vtBootAllowlist{}
			mounter := &zfMounter{}
			reconciler, db := bootAssemble(t, pools, allowlist, mounter, vtMountTable{content: ""})
			root := t.TempDir()
			for _, p := range []string{filepath.Join(root, "a"), filepath.Join(root, "b")} {
				if err := os.MkdirAll(p, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			rec1 := bootSeed(t, db, "tank-a", filepath.Join(root, "a"), zfGUID)
			rec2 := bootSeed(t, db, "tank-b", filepath.Join(root, "b"), "13584463017994821389")

			report, err := reconciler.Reconcile(context.Background())
			if err != nil {
				t.Fatalf("reconcile: %v", err)
			}
			if len(report.Rows) != 1 {
				t.Fatalf("rows = %d (%+v), want 1 — the pass must stop at the channel failure and leave the remaining rows untouched", len(report.Rows), report.Rows)
			}
			if report.Rows[0].Outcome != storage.ZFSBootRowRefused || !errs.Is(report.Rows[0].Err, tc.wantCode) {
				t.Fatalf("row = %+v, want REFUSED carrying the raw channel word", report.Rows[0])
			}
			if pools.guidCalls != 1 {
				t.Fatalf("identity reads = %d, want 1 (the remaining row must not be touched)", pools.guidCalls)
			}
			if allowlist.calls != 0 || mounter.calls != 0 {
				t.Fatalf("a wedged channel drove effects (allowlist=%d mount=%d): stop means stop", allowlist.calls, mounter.calls)
			}
			for _, rec := range []storage.ZFSRecord{rec1, rec2} {
				if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStatePending {
					t.Fatalf("row %s = %s, want PENDING (rows keep their states until the facts change)", rec.UID, row.State)
				}
			}
		})
	}
}
