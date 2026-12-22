package storage

// audit_tx_test.go — storage 域写面同事务审计发射钉测(naslo-2ea0 落缝,
// naslo-duik 换词)。证据族:
//  1. 销毁链结算(ReleaseSpace)落 storage.destroy、单盘创建链首笔台账写
//     (CreateSpace)落 storage.create,各自在同一写事务内恰一条:actor=
//     会话主体、target=空间 UID、result=OK、source=API,收据事实进
//     details(创建=格式化收据;销毁=擦除收据;创建不再挪用 destroy 词);
//  2. 审计写失败 → 业务写同事务回滚:销毁后空间仍在管、绑定在;创建后
//     台账零行(拒绝即零写的既有纪律,审计拒绝是其中一腿);
//  3. 动作词汇逐字钉 audit 域白名单(_test 跨包合法,archtest (a) 只限
//     生产 import;词汇单点在 internal/domain/audit)。
//
// 审计写失败的注入形状:控制库 bootstrap 后 DROP audit_events——发射点
// 的 INSERT 失败即同事务回滚,与生产里审计面损坏的语义同一方向。

import (
	"context"
	"database/sql"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/sqlite"
)

// countAuditRows 统计 audit_events 里 action 的行数(测试侧唯一取证读法)。
func countAuditRows(t *testing.T, db *sqlite.DB, action string) int {
	t.Helper()
	var n int
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT count(*) FROM audit_events WHERE action = ?", action).Scan(&n)
	}); err != nil {
		t.Fatalf("count audit_events: %v", err)
	}
	return n
}

// mustAuditRow 读回 action 的唯一审计行并核对 source/result/actor;返回
// target 与 details_json 供各测试继续钉事实。
func mustAuditRow(t *testing.T, db *sqlite.DB, action, wantActor string) (target, details string) {
	t.Helper()
	var src, result string
	var actorAny any
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT source, actor_id, result, target, details_json FROM audit_events WHERE action = ?`, action).
			Scan(&src, &actorAny, &result, &target, &details)
	})
	if err != nil {
		t.Fatalf("read %s audit row: %v", action, err)
	}
	if src != string(audit.SourceAPI) {
		t.Fatalf("audit source = %q, want API", src)
	}
	if result != string(audit.ResultOK) {
		t.Fatalf("audit result = %q, want OK", result)
	}
	actor, _ := actorAny.(string)
	if actor != wantActor {
		t.Fatalf("audit actor = %q, want session principal %q", actor, wantActor)
	}
	return target, details
}

// dropAuditEvents 注入审计写失败:发射点的 INSERT 必败,同事务回滚。
func dropAuditEvents(t *testing.T, db *sqlite.DB) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("DROP TABLE audit_events")
		return err
	}); err != nil {
		t.Fatalf("drop audit_events: %v", err)
	}
}

// formattedScan 是格式化后世界的 COMPLETE 扫描:同一块盘携带新文件系统
// 身份(创建链「写后必观察」的消费形状,与垂直钉测同款)。
func formattedScan() *CommittedScan {
	bound := blankTank()
	bound.UUID = "fresh-fs"
	bound.Fstype = "ext4"
	return gateScan(DeviceCoverageComplete, []ObservedDevice{bound}, nil, []string{"254:1"})
}

// newAuditTestCreator 组装持有显式 db 的单盘创建器(与 newTestCreator 同
// 形,但 db 由调用方持有以便取证读回;mountPoint 由调用方给定,与创建
// 请求共用同一路径事实)。
func newAuditTestCreator(t *testing.T, db *sqlite.DB, mountPoint string, scans ...*CommittedScan) *SingleDiskCreator {
	t.Helper()
	src := &fakeScanSource{scans: scans}
	format := &fakeFormatEffect{receipt: FormatReceipt{
		DeviceRef: testDeviceRef, FSType: "ext4", FSUUID: "fresh-fs"}}
	refs := &fakeRefResolver{keys: map[string]string{testDeviceRef: "8:16"}}
	opts := MountApplyOptions{
		FSTabPath:          "/etc/fstab",
		SpacesMountRoot:    filepath.Dir(mountPoint),
		MountpointOwnerUID: &testMountpointOwnerUID,
		MountpointOwnerGID: &testMountpointOwnerGID,
		Reader:             fakeMountReader{content: tankMountTable(mountPoint)},
		LstatDevice: func(p string) (os.FileInfo, error) {
			if p == testDeviceRef {
				return fakeBlock("wwn-W-16", 8, 16), nil
			}
			return nil, fs.ErrNotExist
		},
		StatTarget: os.Stat,
		ReadFstab:  fakeFstabReader(testFstab),
		Caller:     &recordingCaller{},
		Stale:      &fakeInvalidator{},
	}
	c, err := NewSingleDiskCreator(db, src, format, refs, &fakeInvalidator{}, opts, noNestedMounts)
	if err != nil {
		t.Fatalf("new creator: %v", err)
	}
	return c
}

// auditCreateReq 是与 blankScan 逐字匹配、携带会话主体的创建请求。
func auditCreateReq(mountPoint string) CreateSingleDiskRequest {
	req := createReq(mountPoint)
	req.Actor = "usr-operator"
	return req
}

// 销毁链钉测:擦除+结算成功后,audit_events 恰好一条 storage.destroy 行
// (actor=会话主体,target=空间 UID,收据事实进 details)。
func TestDestroyChainLandsStorageDestroyAudit(t *testing.T) {
	db := mustOpenDB(t)
	space, _, mp := seedDestroyableSpace(t, db, false)
	d, _, _, _, _ := newTestDestroyer(t, db, testForeignSource{},
		destroyScanAt(mp), destroyScanAt(mp), wipedScan())
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	out, err := d.Destroy(context.Background(), DestroySpaceRequest{
		SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true, Actor: "usr-operator",
	})
	if err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if got := countAuditRows(t, db, "storage.destroy"); got != 1 {
		t.Fatalf("audit rows for storage.destroy = %d, want exactly 1", got)
	}
	target, details := mustAuditRow(t, db, "storage.destroy", "usr-operator")
	if target != out.Space.UID {
		t.Fatalf("audit target = %q, want destroyed space %q", target, out.Space.UID)
	}
	if details == "" || details == "{}" {
		t.Fatalf("audit details = %q, want the wipe receipt facts", details)
	}
}

// 单盘创建链钉测:格式化收据随首笔台账写(CreateSpace)同事务落
// storage.create 行(naslo-duik 缺口②:创建事实本身入账,不再挪用
// storage.destroy——空间行在同一事务诞生,destroy 词对它读作假事实;
// 收据事实 fs_uuid/fs_type 进 details)。
func TestCreateChainLandsStorageCreateAudit(t *testing.T) {
	db := mustOpenDB(t)
	mountPoint := t.TempDir()
	c := newAuditTestCreator(t, db, mountPoint, blankScan(), formattedScan())
	out, err := c.Create(context.Background(), auditCreateReq(mountPoint))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := countAuditRows(t, db, "storage.create"); got != 1 {
		t.Fatalf("audit rows for storage.create = %d, want exactly 1", got)
	}
	if got := countAuditRows(t, db, "storage.destroy"); got != 0 {
		t.Fatalf("audit rows for storage.destroy = %d, want 0 (a creation must not read as a destroy)", got)
	}
	target, details := mustAuditRow(t, db, "storage.create", "usr-operator")
	if target != out.Space.UID {
		t.Fatalf("audit target = %q, want created space %q", target, out.Space.UID)
	}
	if details == "" || details == "{}" {
		t.Fatalf("audit details = %q, want the format receipt facts", details)
	}
}

// 负例:审计写失败 → 销毁链台账结算回滚(空间仍在管、绑定在)。
func TestDestroyAuditFailureRollsBackRelease(t *testing.T) {
	db := mustOpenDB(t)
	space, _, mp := seedDestroyableSpace(t, db, false)
	d, _, _, _, _ := newTestDestroyer(t, db, testForeignSource{},
		destroyScanAt(mp), destroyScanAt(mp), wipedScan())
	plan, err := d.Preview(context.Background(), space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	dropAuditEvents(t, db)
	if _, err := d.Destroy(context.Background(), DestroySpaceRequest{
		SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true, Actor: "usr-operator",
	}); err == nil {
		t.Fatal("destroy must fail when the audit write fails (same-transaction shape)")
	}
	final, err := GetSpace(context.Background(), db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space after failed-audit destroy = %+v err=%v, want still Managed", final, err)
	}
	if _, err := GetBinding(context.Background(), db, space.UID); err != nil {
		t.Fatalf("binding must survive a rolled-back destroy: %v", err)
	}
}

// 负例:审计写失败 → 创建链零台账行(无空间行——拒绝即零写)。
func TestCreateAuditFailureLeavesZeroLedgerRows(t *testing.T) {
	db := mustOpenDB(t)
	c := newAuditTestCreator(t, db, t.TempDir(), blankScan(), formattedScan())
	dropAuditEvents(t, db)
	if _, err := c.Create(context.Background(), auditCreateReq(t.TempDir())); err == nil {
		t.Fatal("create must fail when the audit write fails (same-transaction shape)")
	}
	spaces, err := ListSpaces(context.Background(), db)
	if err != nil {
		t.Fatalf("list spaces: %v", err)
	}
	if len(spaces) != 0 {
		t.Fatalf("spaces = %+v, want zero rows after audit-failure rollback", spaces)
	}
}

// —— 词汇钉:域内动作字面量逐字等于 audit 域白名单常量(漂移即红)。 ——
func TestStorageAuditActionPinnedToAuditVocabulary(t *testing.T) {
	if auditActionStorageCreate != audit.ActionStorageCreate {
		t.Fatalf("storage audit action %q drifts from audit.ActionStorageCreate %q",
			auditActionStorageCreate, audit.ActionStorageCreate)
	}
	if auditActionStorageDestroy != audit.ActionStorageDestroy {
		t.Fatalf("storage audit action %q drifts from audit.ActionStorageDestroy %q",
			auditActionStorageDestroy, audit.ActionStorageDestroy)
	}
	if auditActionStorageExport != audit.ActionStorageExport {
		t.Fatalf("storage audit action %q drifts from audit.ActionStorageExport %q",
			auditActionStorageExport, audit.ActionStorageExport)
	}
	if auditActionStorageImportExported != audit.ActionStorageImportExported {
		t.Fatalf("storage audit action %q drifts from audit.ActionStorageImportExported %q",
			auditActionStorageImportExported, audit.ActionStorageImportExported)
	}
	if auditActionStorageQuotaSet != audit.ActionStorageQuotaSet {
		t.Fatalf("storage audit action %q drifts from audit.ActionStorageQuotaSet %q",
			auditActionStorageQuotaSet, audit.ActionStorageQuotaSet)
	}
	if auditActionStorageQuotaRemove != audit.ActionStorageQuotaRemove {
		t.Fatalf("storage audit action %q drifts from audit.ActionStorageQuotaRemove %q",
			auditActionStorageQuotaRemove, audit.ActionStorageQuotaRemove)
	}
	if auditActionStorageMigrate != audit.ActionStorageMigrate {
		t.Fatalf("storage audit action %q drifts from audit.ActionStorageMigrate %q",
			auditActionStorageMigrate, audit.ActionStorageMigrate)
	}
	if auditActionStorageMigrationAdjudicate != audit.ActionStorageMigrationAdjudicate {
		t.Fatalf("storage audit action %q drifts from audit.ActionStorageMigrationAdjudicate %q",
			auditActionStorageMigrationAdjudicate, audit.ActionStorageMigrationAdjudicate)
	}
	if auditActionStorageBaselineConfirm != audit.ActionStorageBaselineConfirm {
		t.Fatalf("storage audit action %q drifts from audit.ActionStorageBaselineConfirm %q",
			auditActionStorageBaselineConfirm, audit.ActionStorageBaselineConfirm)
	}
	if auditSourceHeader != string(audit.SourceAPI) {
		t.Fatalf("storage audit source %q drifts from audit.SourceAPI", auditSourceHeader)
	}
}

// TestStorageAuditDetailKeysMatchAuditDomain 把本域私有 per-action details
// 白名单(与公共键副本)钉到 audit 域导出的单一事实源:逐 action 键集全等,
// 任一侧单方面扩键/缩键即红(naslo-5s1l)。
func TestStorageAuditDetailKeysMatchAuditDomain(t *testing.T) {
	for action, keys := range managementActionDetailKeys {
		want, scoped := audit.ManagementDetailKeys(audit.Action(action))
		if !scoped {
			t.Fatalf("storage audits %q, but the audit domain has no §12 entry for it", action)
		}
		for key := range keys {
			if _, ok := want[key]; !ok {
				t.Errorf("storage action %s allows key %q outside the audit domain §12 allowlist", action, key)
			}
		}
		for key := range want {
			if _, ok := keys[key]; !ok {
				t.Errorf("storage action %s is missing §12 allowlist key %q pinned by the audit domain", action, key)
			}
		}
	}
	public := audit.PublicManagementDetailKeys()
	for key := range managementPublicDetailKeys {
		if _, ok := public[key]; !ok {
			t.Errorf("storage public detail key %q is outside the audit domain public set", key)
		}
	}
	for key := range public {
		if _, ok := managementPublicDetailKeys[key]; !ok {
			t.Errorf("storage public detail key set is missing audit domain public key %q", key)
		}
	}
}
