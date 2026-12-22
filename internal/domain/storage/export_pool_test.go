package storage_test

// export_pool_test.go — naslo-rir3 ZFS export 腿(2026-10-22 裁决)的域级
// 竖切:export=暂时下线动词(Managed 保持,池从内核导出,成员盘数据保留
// 可再导入),ImportExportedPool=显式再导入动词(EXPORTED→PENDING→挂载
// 观察结算)。零真效应:池动词/导入白名单/挂载效应/挂载表全替身;内核对
// 挂载中数据集 zpool export 的拒绝词形按纪律 9 归 VM 轮实机钉死,本测以
// fake 端口注入 typed 拒绝验证透传。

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

// vtExportPools 是 export/import 动词的池动词替身:身份读三态(在场值/
// 观测缺席/transport 错误)+ 受控卸出(回放失败或成功)+ 导入(回放收据
// GUID 或失败)。
type vtExportPools struct {
	guidCalls   int
	exportCalls int
	importCalls int
	exportNames []string
	importReqs  []vtBootImportReq

	guid    string
	guidErr error

	exportErr error

	importErr  error
	importGUID string
}

func (f *vtExportPools) ReadPoolGUID(context.Context, string) (string, error) {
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

func (f *vtExportPools) ExportPool(_ context.Context, name string) error {
	f.exportCalls++
	f.exportNames = append(f.exportNames, name)
	return f.exportErr
}

func (f *vtExportPools) ImportPool(_ context.Context, name, expectedGUID string, members []string) (string, error) {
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

// exportAssembleMountOpts 组装导入动词的挂载选项(结算腿;bootAssemble
// 同形)。
func exportMountOpts(t *testing.T, mounter *zfMounter, table storage.MountTableReader) storage.MountApplyOptions {
	t.Helper()
	return storage.MountApplyOptions{
		FSTabPath:       filepath.Join(t.TempDir(), "fstab"),
		Caller:          &vtCaller{},
		Reader:          table,
		Stale:           &vtInvalidator{},
		StatTarget:      os.Stat,
		ZFSDatasetMount: mounter,
	}
}

// exportSeedMounted 落一条 MOUNTED 记录(bootSeedMounted 同形,可定名)。
func exportSeedMounted(t *testing.T, db *sqlite.DB, name, mountPoint, guid string) storage.ZFSRecord {
	t.Helper()
	return bootSeedMounted(t, db, name, mountPoint, guid)
}

// exportNow 用替身池动词(在场且身份相符)执行 export,返回台账行。
func exportNow(t *testing.T, db *sqlite.DB, spaceUID string) storage.ZFSRecord {
	t.Helper()
	pools := &vtExportPools{guid: zfGUID}
	rec, _, err := storage.ExportSpace(context.Background(), db, pools, &vtInvalidator{}, spaceUID)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	return rec
}

// TestExportSpaceFromMounted:验收 ①——MOUNTED 行 export 后台账 EXPORTED
// + 空间可用性 Unavailable;卸出效应恰好一次、按记录池名寻址;卸出后
// 观察退休(ScanInvalidator 被消费)。
func TestExportSpaceFromMounted(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := exportSeedMounted(t, db, "tank", mountPoint, zfGUID)
	spaceBefore, err := storage.GetSpace(ctx, db, rec.SpaceID)
	if err != nil {
		t.Fatalf("space before: %v", err)
	}

	pools := &vtExportPools{guid: zfGUID}
	stale := &vtInvalidator{}
	got, sp, err := storage.ExportSpace(ctx, db, pools, stale, rec.SpaceID)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if got.UID != rec.UID || got.State != storage.ZFSMountStateExported {
		t.Fatalf("record after export = %s/%s, want %s/EXPORTED", got.UID, got.State, rec.UID)
	}
	if sp.UID != rec.SpaceID || sp.Availability != storage.AvailabilityUnavailable {
		t.Fatalf("space after export = %s/%s, want %s/Unavailable", sp.UID, sp.Availability, rec.SpaceID)
	}
	if pools.exportCalls != 1 || pools.exportNames[0] != "nsl-0123456789abcdef" {
		t.Fatalf("export effect calls=%d names=%v, want one by ledger pool name", pools.exportCalls, pools.exportNames)
	}
	if stale.calls == 0 {
		t.Fatal("export must retire the scan ledger (the exported pool changes the observed mount world)")
	}
	if sp.Management != storage.ManagementManaged {
		t.Fatalf("management = %s, want Managed (export keeps the ownership; it is not release)", sp.Management)
	}
	if sp.ObservedRevision != spaceBefore.ObservedRevision+1 || sp.EntityVersion != spaceBefore.EntityVersion+1 {
		t.Fatalf("availability write must be exactly one edge-driven observe (revision %d->%d, version %d->%d)",
			spaceBefore.ObservedRevision, sp.ObservedRevision, spaceBefore.EntityVersion, sp.EntityVersion)
	}
	// 台账行重读复核(写后必观察)。
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStateExported {
		t.Fatalf("reload state = %s, want EXPORTED", row.State)
	}
}

// TestExportSpaceFromPending:PENDING 行(挂载意图未结算)同样可 export
// ——池在内核、服务断掉,意图行如实转入 EXPORTED。
func TestExportSpaceFromPending(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := bootSeed(t, db, "tank", mountPoint, zfGUID)

	pools := &vtExportPools{guid: zfGUID}
	got, sp, err := storage.ExportSpace(ctx, db, pools, &vtInvalidator{}, rec.SpaceID)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if got.State != storage.ZFSMountStateExported || sp.Availability != storage.AvailabilityUnavailable {
		t.Fatalf("after export = %s/%s, want EXPORTED/Unavailable", got.State, sp.Availability)
	}
}

// TestExportSpaceRefusesExportedRow:已 EXPORTED 行再 export = typed 生命周期
// 冲突,零效应。
func TestExportSpaceRefusesExportedRow(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := exportSeedMounted(t, db, "tank", mountPoint, zfGUID)
	exportNow(t, db, rec.SpaceID)

	pools := &vtExportPools{guid: zfGUID}
	_, _, err := storage.ExportSpace(ctx, db, pools, &vtInvalidator{}, rec.SpaceID)
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("double export err = %v, want typed OPERATION_IN_PROGRESS", err)
	}
	if pools.exportCalls != 0 {
		t.Fatalf("refused export must drive no effects, calls=%d", pools.exportCalls)
	}
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStateExported {
		t.Fatalf("row state = %s, want EXPORTED untouched", row.State)
	}
}

// TestExportSpaceIdentityMismatch:名字背后的池 GUID 与台账不符 = typed
// DEVICE_IDENTITY_MISMATCH,零卸出效应,行/可用性不动。
func TestExportSpaceIdentityMismatch(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := exportSeedMounted(t, db, "tank", mountPoint, zfGUID)
	before, err := storage.GetSpace(ctx, db, rec.SpaceID)
	if err != nil {
		t.Fatal(err)
	}

	pools := &vtExportPools{guid: "9999999999999999999"}
	_, _, err = storage.ExportSpace(ctx, db, pools, &vtInvalidator{}, rec.SpaceID)
	if !errs.Is(err, storage.CodeDeviceIdentityMismatch) {
		t.Fatalf("identity mismatch err = %v, want typed DEVICE_IDENTITY_MISMATCH", err)
	}
	if pools.exportCalls != 0 {
		t.Fatalf("mismatched identity must drive no effects, calls=%d", pools.exportCalls)
	}
	after, err := storage.GetSpace(ctx, db, rec.SpaceID)
	if err != nil {
		t.Fatal(err)
	}
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStateMounted {
		t.Fatalf("row state = %s, want MOUNTED untouched", row.State)
	}
	if after.Availability != before.Availability || after.EntityVersion != before.EntityVersion {
		t.Fatalf("refused export must not touch the space row (%s/%d -> %s/%d)",
			before.Availability, before.EntityVersion, after.Availability, after.EntityVersion)
	}
}

// TestExportSpaceKernelRefusalPassthrough:验收 ④——挂载中数据集的
// zpool export 被内核拒(fake 端口注入 Provider 面的确定拒绝词形
// CodeDependencyBlocked + stderr 首行,ops.go effect 法系),逐字透传;
// 台账保持 MOUNTED、可用性不动、不发明额外闸。
func TestExportSpaceKernelRefusalPassthrough(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := exportSeedMounted(t, db, "tank", mountPoint, zfGUID)

	kernel := errs.E(errs.CodeDependencyBlocked,
		"zfs: zpool.export.pool exited 1: cannot export 'tank': pool is busy")
	pools := &vtExportPools{guid: zfGUID, exportErr: kernel}
	_, _, err := storage.ExportSpace(ctx, db, pools, &vtInvalidator{}, rec.SpaceID)
	if err == nil || !strings.Contains(err.Error(), "cannot export 'tank': pool is busy") {
		t.Fatalf("kernel refusal must pass through verbatim, got %v", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("kernel refusal code must be typed DEPENDENCY_BLOCKED, got %+v", err)
	}
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStateMounted {
		t.Fatalf("row state = %s, want MOUNTED (refused export keeps the ledger)", row.State)
	}
}

// TestImportExportedPoolFullChain:验收 ③——EXPORTED→导入效应(身份绑定:
// 名字+台账 GUID+成员白名单逐字)→CAS PENDING→挂载观察结算 MOUNTED。
func TestImportExportedPoolFullChain(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := exportSeedMounted(t, db, "tank", mountPoint, zfGUID)
	exportNow(t, db, rec.SpaceID)

	pools := &vtExportPools{} // 导入腿:身份读不前置(缺席即世界常态)
	allowlist := &vtBootAllowlist{refs: []string{rdRefA + "-part1", rdRefB + "-part1"}}
	mounter := &zfMounter{}
	table := vtBootTable{mounter: mounter, mountPoint: mountPoint,
		before: "22 1 254:2 / / rw - ext4 /dev/root rw\n"}

	got, err := storage.ImportExportedPool(ctx, db, pools, allowlist, rec.SpaceID,
		exportMountOpts(t, mounter, table))
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if got.UID != rec.UID || got.State != storage.ZFSMountStateMounted {
		t.Fatalf("record after import = %s/%s, want %s/MOUNTED", got.UID, got.State, rec.UID)
	}
	if pools.importCalls != 1 || len(pools.importReqs) != 1 {
		t.Fatalf("import calls = %d, want exactly one", pools.importCalls)
	}
	req := pools.importReqs[0]
	if req.Name != "nsl-0123456789abcdef" || req.ExpectedGUID != zfGUID {
		t.Fatalf("import request = %+v, want identity-bound (ledger name + ledger guid)", req)
	}
	if len(req.Members) != 2 || req.Members[0] != rdRefA+"-part1" || req.Members[1] != rdRefB+"-part1" {
		t.Fatalf("import members = %v, want allowlist verbatim", req.Members)
	}
	if mounter.calls != 1 || mounter.datasets[0] != "nsl-0123456789abcdef/data" {
		t.Fatalf("mount effect calls=%d datasets=%v, want one dataset mount", mounter.calls, mounter.datasets)
	}
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStateMounted {
		t.Fatalf("reload state = %s, want MOUNTED", row.State)
	}
}

// TestImportExportedPoolRefusesNonExported:非 EXPORTED 行导入 = typed
// 生命周期冲突,零导入效应。
func TestImportExportedPoolRefusesNonExported(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := bootSeed(t, db, "tank", mountPoint, zfGUID) // PENDING

	pools := &vtExportPools{}
	allowlist := &vtBootAllowlist{refs: []string{rdRefA + "-part1"}}
	mounter := &zfMounter{}
	_, err := storage.ImportExportedPool(ctx, db, pools, allowlist, rec.SpaceID,
		exportMountOpts(t, mounter, vtMountTable{content: ""}))
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("import on %s err = %v, want typed OPERATION_IN_PROGRESS", "PENDING", err)
	}
	if pools.importCalls != 0 || mounter.calls != 0 {
		t.Fatalf("refused import must drive no effects (import=%d mount=%d)", pools.importCalls, mounter.calls)
	}
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStatePending {
		t.Fatalf("row state = %s, want PENDING untouched", row.State)
	}
}

// TestImportExportedPoolEmptyAllowlist:观察世界零成员证据 = typed 观察,
// 零导入效应(池缺席导入不了,行保持 EXPORTED)。
func TestImportExportedPoolEmptyAllowlist(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := exportSeedMounted(t, db, "tank", mountPoint, zfGUID)
	exportNow(t, db, rec.SpaceID)

	pools := &vtExportPools{}
	allowlist := &vtBootAllowlist{refs: nil}
	mounter := &zfMounter{}
	_, err := storage.ImportExportedPool(ctx, db, pools, allowlist, rec.SpaceID,
		exportMountOpts(t, mounter, vtMountTable{content: ""}))
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("empty allowlist err = %v, want typed OBSERVATION_STALE", err)
	}
	if pools.importCalls != 0 {
		t.Fatalf("no member evidence must drive no import, calls=%d", pools.importCalls)
	}
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStateExported {
		t.Fatalf("row state = %s, want EXPORTED untouched", row.State)
	}
}

// TestImportExportedPoolMountPointOccupied:EXPORTED 期间挂载点被另一条
// 开放记录占用 = 效应前 typed ALREADY_EXISTS(先拒绝后效应,不靠索引
// 事后报错),零导入效应。
func TestImportExportedPoolMountPointOccupied(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := exportSeedMounted(t, db, "tank", mountPoint, zfGUID)
	exportNow(t, db, rec.SpaceID)
	// 另一空间在已释放的挂载点上落下开放记录(v073 部分唯一索引只覆盖
	// PENDING/MOUNTED,EXPORTED 行不占用)。
	bootSeed(t, db, "other", mountPoint, "13584463017994821389")

	pools := &vtExportPools{}
	allowlist := &vtBootAllowlist{refs: []string{rdRefA + "-part1"}}
	_, err := storage.ImportExportedPool(ctx, db, pools, allowlist, rec.SpaceID,
		exportMountOpts(t, &zfMounter{}, vtMountTable{content: ""}))
	if !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("occupied mount point err = %v, want typed ALREADY_EXISTS", err)
	}
	if pools.importCalls != 0 {
		t.Fatalf("occupied mount point must drive no import, calls=%d", pools.importCalls)
	}
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStateExported {
		t.Fatalf("row state = %s, want EXPORTED untouched", row.State)
	}
}

// TestImportExportedPoolSettleFailureKeepsPending:导入效应成功、挂载结算
// 失败(挂载表无证据)→错误逐字上抛,行保持 PENDING(显式
// SettleZFSDatasetMount/boot 对账恢复,创建链同款恢复语义)。
func TestImportExportedPoolSettleFailureKeepsPending(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := exportSeedMounted(t, db, "tank", mountPoint, zfGUID)
	exportNow(t, db, rec.SpaceID)

	pools := &vtExportPools{}
	allowlist := &vtBootAllowlist{refs: []string{rdRefA + "-part1"}}
	// 挂载效应拒绝(替身注入 typed 失败)。
	mounter := &zfMounter{err: errs.E(errs.CodeOperationUncertain, "zfs: dataset mount refused")}
	_, err := storage.ImportExportedPool(ctx, db, pools, allowlist, rec.SpaceID,
		exportMountOpts(t, mounter, vtMountTable{content: ""}))
	if err == nil {
		t.Fatal("settle failure must surface, got nil")
	}
	if row := bootRow(t, db, rec.UID); row.State != storage.ZFSMountStatePending {
		t.Fatalf("row state = %s, want PENDING (import settled, mount intent pending retry)", row.State)
	}
	// 恢复语义:显式 SettleZFSDatasetMount 重试成功后到 MOUNTED。
	ok := &zfMounter{}
	settled, err := storage.SettleZFSDatasetMount(ctx, db, rec.UID,
		exportMountOpts(t, ok, vtMountTable{content: bootZFSMountedTable(mountPoint, rec.Dataset)}))
	if err != nil || settled.State != storage.ZFSMountStateMounted {
		t.Fatalf("explicit settle retry: %v state=%s, want MOUNTED", err, settled.State)
	}
}

// vtAuditRow is one audit_events row as the external test reads it back.
type vtAuditRow struct {
	source, actor, action, result, target, details string
}

func vtAuditRows(t *testing.T, db *sqlite.DB, action string) []vtAuditRow {
	t.Helper()
	var rows []vtAuditRow
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		rs, err := q.QueryContext(context.Background(),
			`SELECT source, coalesce(actor_id,''), action, result, target, details_json
			 FROM audit_events WHERE action = ? ORDER BY rowid`, action)
		if err != nil {
			return err
		}
		defer rs.Close()
		for rs.Next() {
			var row vtAuditRow
			if err := rs.Scan(&row.source, &row.actor, &row.action, &row.result, &row.target, &row.details); err != nil {
				return err
			}
			rows = append(rows, row)
		}
		return rs.Err()
	})
	if err != nil {
		t.Fatalf("read audit rows for %s: %v", action, err)
	}
	return rows
}

// TestExportImportEmitAuditRows(naslo-f0sv):export/import 是断服务/拓扑
// 变更动词,带主体选项时在结算事务内各落一条 §12 审计行(storage.export/
// storage.import-exported,backend/pool/pool_guid 键形态;target=空间 UID,
// source=API);拒绝腿(已 EXPORTED 再 export)零行;审计写失败=结算回滚。
func TestExportImportEmitAuditRows(t *testing.T) {
	ctx := context.Background()
	mountPoint := filepath.Join(t.TempDir(), "tank")
	_ = os.MkdirAll(mountPoint, 0o755)
	db := vtDB(t)
	rec := exportSeedMounted(t, db, "tank", mountPoint, zfGUID)

	if _, _, err := storage.ExportSpace(ctx, db, &vtExportPools{guid: zfGUID}, &vtInvalidator{}, rec.SpaceID,
		storage.WithZFSPoolAudit("usr-admin")); err != nil {
		t.Fatalf("audited export: %v", err)
	}
	rows := vtAuditRows(t, db, "storage.export")
	if len(rows) != 1 {
		t.Fatalf("storage.export rows = %d, want exactly one settle row", len(rows))
	}
	row := rows[0]
	if row.source != "API" || row.actor != "usr-admin" || row.result != "OK" || row.target != rec.SpaceID {
		t.Fatalf("export audit row = %+v, want API/usr-admin/OK against the space uid", row)
	}
	for _, fact := range []string{`"backend":"zfs"`, `"pool_guid":"` + zfGUID + `"`, `"pool":"nsl-0123456789abcdef"`} {
		if !strings.Contains(row.details, fact) {
			t.Fatalf("export audit details %q missing fact %q (destroy-family key shape)", row.details, fact)
		}
	}

	// 拒绝腿零行:已 EXPORTED 行再 export 是 typed 生命周期冲突,不落第二条。
	if _, _, err := storage.ExportSpace(ctx, db, &vtExportPools{guid: zfGUID}, &vtInvalidator{}, rec.SpaceID,
		storage.WithZFSPoolAudit("usr-admin")); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("double export err = %v, want typed OPERATION_IN_PROGRESS", err)
	}
	if rows = vtAuditRows(t, db, "storage.export"); len(rows) != 1 {
		t.Fatalf("refused export emitted %d rows, want the single settle row", len(rows))
	}

	// 再导入:同一空间走 storage.import-exported,一条行,同键形态。
	pools := &vtExportPools{}
	allowlist := &vtBootAllowlist{refs: []string{rdRefA + "-part1", rdRefB + "-part1"}}
	mounter := &zfMounter{}
	table := vtBootTable{mounter: mounter, mountPoint: mountPoint,
		before: "22 1 254:2 / / rw - ext4 /dev/root rw\n"}
	if _, err := storage.ImportExportedPool(ctx, db, pools, allowlist, rec.SpaceID,
		exportMountOpts(t, mounter, table), storage.WithZFSPoolAudit("usr-admin")); err != nil {
		t.Fatalf("audited import: %v", err)
	}
	rows = vtAuditRows(t, db, "storage.import-exported")
	if len(rows) != 1 {
		t.Fatalf("storage.import-exported rows = %d, want exactly one", len(rows))
	}
	row = rows[0]
	if row.source != "API" || row.actor != "usr-admin" || row.result != "OK" || row.target != rec.SpaceID {
		t.Fatalf("import audit row = %+v, want API/usr-admin/OK against the space uid", row)
	}
	if !strings.Contains(row.details, `"backend":"zfs"`) || !strings.Contains(row.details, `"pool_guid":"`+zfGUID+`"`) {
		t.Fatalf("import audit details %q missing the destroy-family facts", row.details)
	}
}
