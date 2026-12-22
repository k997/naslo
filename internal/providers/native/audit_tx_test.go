package native

// audit_tx_test.go — 原生服务管理审计与分期结算钉测（naslo-i7ou.6）：
//   - nativesvc.register/retire 的事件与对应的 SQLite 变更同事务（审计
//     写失败随事务回滚登记/退场行）；
//   - 跨身份文件与 SQLite 两个持久化面按各自实际效果分期结算：SQLite
//     腿失败时文件面效果如实报告（记录清不掉就说还在盘上），绝不谎报
//     回滚；
//   - retire 的事件钉 resource_preserved=true（保留资源，不表示销毁）；
//   - details 键集逐字段钉死——凭据/密封引用/秘密摘要没有进入 details
//     的形状通道。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// TestNativeAuditActionLiteralsPinnedToAuditVocabulary:动作字面量与
// audit 域白名单常量逐字一致——漂移即红。
func TestNativeAuditActionLiteralsPinnedToAuditVocabulary(t *testing.T) {
	if AuditActionRegister != string(audit.ActionNativesvcRegister) {
		t.Fatalf("register word %q drifted from %q", AuditActionRegister, audit.ActionNativesvcRegister)
	}
	if AuditActionRetire != string(audit.ActionNativesvcRetire) {
		t.Fatalf("retire word %q drifted from %q", AuditActionRetire, audit.ActionNativesvcRetire)
	}
}

// auditEventRows 读回指定 action 的全部事件（存储事实，直刺 audit_events）。
func auditEventRows(t *testing.T, db *sqlite.DB, action string) []opdb.ListAuditEventsRow {
	t.Helper()
	var rows []opdb.ListAuditEventsRow
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		rows, err = opdb.New(sqlite.ReadOnly{Querier: q}).ListAuditEvents(context.Background(),
			opdb.ListAuditEventsParams{
				FromAt: "", ToAt: "", Action: action, Source: "", Result: "",
				AfterAt: "", AfterID: "", PageLimit: 200,
			})
		return err
	})
	if err != nil {
		t.Fatalf("list audit events %s: %v", action, err)
	}
	return rows
}

// auditEventDetails 解一条事件的 details JSON。
func auditEventDetails(t *testing.T, row opdb.ListAuditEventsRow) map[string]string {
	t.Helper()
	var d map[string]string
	if err := json.Unmarshal([]byte(row.DetailsJson), &d); err != nil {
		t.Fatalf("decode details %s: %v", row.DetailsJson, err)
	}
	return d
}

// TestRegisterAuditRidesBothPersistenceFaces:nativesvc.register 的事件
// details 逐字段 = {unit, identity_ref=登记时核实的指纹锚}；同一时刻
// 记录文件与登记行都在案——两个持久化面各自实际成立。
func TestRegisterAuditRidesBothPersistenceFaces(t *testing.T) {
	f := newFixture(t)
	rec := registerFixture(t, f)

	rows := auditEventRows(t, f.db, AuditActionRegister)
	if len(rows) != 1 {
		t.Fatalf("nativesvc.register events = %d, want 1", len(rows))
	}
	if rows[0].Target != rec.UID || rows[0].Source != "API" || rows[0].ActorID != "u-admin" || rows[0].Result != "OK" {
		t.Fatalf("event head = %+v", rows[0])
	}
	d := auditEventDetails(t, rows[0])
	wantFP, err := InstanceFingerprint(fixtureUnit, "", rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d) != 2 || d["unit"] != fixtureUnit || d["identity_ref"] != wantFP {
		t.Fatalf("details = %v, want exactly {unit,%s} {identity_ref,%s}", d, fixtureUnit, wantFP)
	}
	// 两个持久化面：记录文件在案 + 登记行在案。
	if _, err := LoadRecord(f.recordsDir, rec.UID); err != nil {
		t.Fatalf("record file must persist: %v", err)
	}
	if _, err := instance.Resolve(context.Background(), f.db, rec.UID); err != nil {
		t.Fatalf("registration row must persist: %v", err)
	}
}

// TestRetireAuditCarriesRemovedScopesAndPreservation:retire 的事件携带
// 删除前核实的身份、实际清理的授权范围与 resource_preserved=true（停止
// 管理保留资源——宿主 unit 零触碰）。
func TestRetireAuditCarriesRemovedScopesAndPreservation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := registerFixture(t, f)
	spawns := len(f.caller.calls)
	if _, err := f.ctl.Retire(ctx, auditTestCaller, rec.UID); err != nil {
		t.Fatalf("retire: %v", err)
	}

	rows := auditEventRows(t, f.db, AuditActionRetire)
	if len(rows) != 1 {
		t.Fatalf("nativesvc.retire events = %d, want 1", len(rows))
	}
	d := auditEventDetails(t, rows[0])
	wantFP, err := InstanceFingerprint(fixtureUnit, "", rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"unit":               fixtureUnit,
		"identity_ref":       wantFP,
		"removed_scopes":     "",
		"resource_preserved": "true",
	}
	if len(d) != len(want) {
		t.Fatalf("retire details = %v, want exactly the §12 key set %v", d, want)
	}
	for k, v := range want {
		if d[k] != v {
			t.Fatalf("retire details[%s] = %q, want %q", k, d[k], v)
		}
	}
	// 停止管理不动宿主：retire 全程零 helper spawn。
	if len(f.caller.calls) != spawns {
		t.Fatalf("retire must not touch the host service: spawns %d -> %d", spawns, len(f.caller.calls))
	}
}

// failingMutateDB 把写腿拨死的 DB 包装（读腿照常透传）——分期结算钉测
// 的 SQLite 腿故障注入。onFail 在返回注入错误前执行（把文件面拨进
// 「清理必败」状态的钩子）。
type failingMutateDB struct {
	instance.DB
	onFail func()
}

func (d *failingMutateDB) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if d.onFail != nil {
		d.onFail()
	}
	return errs.E(errs.CodeInternal, "injected sqlite write failure")
}

// TestRegisterSQLiteLegFailureSettlesStagedHonest:SQLite 腿失败时——清理
// 得掉记录 = 零宿主效果的干净失败；清不掉（目录被拨成只读）= 错误如实
// 报告记录仍在盘上，绝不谎报回滚了文件面效果；两种结局都零事件、零登
// 记行（审计与登记同事务，一起回滚）。
func TestRegisterSQLiteLegFailureSettlesStagedHonest(t *testing.T) {
	ctx := context.Background()

	// 结局一：清理成功——登记失败且记录被清掉，零半态。
	plain := newFixture(t)
	plain.enable(fixtureUnit, "enabled", 0)
	plain.ctl = NewControl(Config{
		DB:         &failingMutateDB{DB: plain.db},
		RecordsDir: plain.recordsDir,
		Helper:     plain.caller,
		Run:        plain.run.run,
		Init:       helper.InitSystemd,
	})
	if _, err := plain.ctl.Register(ctx, auditTestCaller, fixtureUnit, ""); err == nil {
		t.Fatal("a failed sqlite leg must fail the register")
	}
	if recs, err := ListRecords(plain.recordsDir); err != nil || len(recs) != 0 {
		t.Fatalf("records after clean cleanup = %v (%v), want empty (zero host effects)", recs, err)
	}
	rows, err := instance.List(ctx, plain.db)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Provider == ProviderKind {
			t.Fatalf("no registration row may survive: %+v", row)
		}
	}
	if n := len(auditEventRows(t, plain.db, AuditActionRegister)); n != 0 {
		t.Fatalf("register events after rollback = %d, want 0", n)
	}

	// 结局二：清理失败——记录留在盘上的事实必须进错误（三态诚实：
	// 不谎报回滚），可经 Retire 恢复。
	held := newFixture(t)
	held.enable(fixtureUnit, "enabled", 0)
	dir := held.recordsDir
	held.ctl = NewControl(Config{
		DB: &failingMutateDB{DB: held.db, onFail: func() {
			_ = os.Chmod(dir, 0o500) // 记录从此不可删——文件面清理必败
		}},
		RecordsDir: dir,
		Helper:     held.caller,
		Run:        held.run.run,
		Init:       helper.InitSystemd,
	})
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	_, err = held.ctl.Register(ctx, auditTestCaller, fixtureUnit, "")
	if err == nil {
		t.Fatal("the staged failure must fail the register")
	}
	if !strings.Contains(err.Error(), "remains on disk") {
		t.Fatalf("the settlement must report the surviving record, got: %v", err)
	}
	// 记录确实还在（宿主效果未被回滚——事实与结算一致）。
	records, rerr := ListRecords(dir)
	if rerr != nil || len(records) != 1 {
		t.Fatalf("records = %v (%v), want the surviving record", records, rerr)
	}
	_ = os.Chmod(dir, 0o700)
	if n := len(auditEventRows(t, held.db, AuditActionRegister)); n != 0 {
		t.Fatalf("register events after rollback = %d, want 0", n)
	}
	// 重发 DELETE（Retire）完成清理：仅剩记录的残迹退场是既有退场的幂等
	// 完成——回执如实（记录已删、登记行本就缺席），没有 SQLite 事实，
	// 不发射事件（§12「幂等重放不重复记事件」）。
	survivor := records[0]
	rr, err := held.ctl.Retire(ctx, auditTestCaller, survivor.UID)
	if err != nil {
		t.Fatalf("retire of the record-only remnant: %v", err)
	}
	if rr.RowExisted || !rr.RecordRemoved {
		t.Fatalf("remnant retire receipt = %+v, want record-only cleanup", rr)
	}
	if n := len(auditEventRows(t, held.db, AuditActionRetire)); n != 0 {
		t.Fatalf("retire events after the record-only completion = %d, want 0 (no sqlite fact, no event)", n)
	}
}

// TestRetireSQLiteLegFailureKeepsFileFaceSettled:retire 的 SQLite 腿失败
// 时——文件面已结算（记录已删，不回滚）、登记行仍在（可重发完成）、
// 零事件（退场账随事务回滚，不留半张）；重发 DELETE 完成，事件按当时
// 的事实拼装（记录已不在 → unit 键如实缺席）。
func TestRetireSQLiteLegFailureKeepsFileFaceSettled(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := registerFixture(t, f)
	failing := NewControl(Config{
		DB:         &failingMutateDB{DB: f.db},
		RecordsDir: f.recordsDir,
		Helper:     f.caller,
		Run:        f.run.run,
		Init:       helper.InitSystemd,
	})
	if _, err := failing.Retire(ctx, auditTestCaller, rec.UID); err == nil {
		t.Fatal("the failed sqlite leg must fail the retire")
	}
	// 文件面已结算：记录已删（不随 SQLite 事务回滚）。
	if _, err := LoadRecord(f.recordsDir, rec.UID); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("record after failed retire = %v, want gone (the file face stays settled)", err)
	}
	// SQLite 面未结算：登记行与授权行都在（回滚还原），零事件。
	if _, err := instance.Resolve(ctx, f.db, rec.UID); err != nil {
		t.Fatalf("registration row after failed retire = %v, want restored", err)
	}
	if n := len(auditEventRows(t, f.db, AuditActionRetire)); n != 0 {
		t.Fatalf("retire events after rollback = %d, want 0", n)
	}
	// 重发 DELETE 完成：事件按重发时的事实拼装——记录已不在,unit 键
	// 如实缺席(identity_ref/removed_scopes/resource_preserved 照记)。
	if _, err := f.ctl.Retire(ctx, auditTestCaller, rec.UID); err != nil {
		t.Fatalf("retry retire: %v", err)
	}
	rows := auditEventRows(t, f.db, AuditActionRetire)
	if len(rows) != 1 {
		t.Fatalf("retire events after retry = %d, want 1", len(rows))
	}
	d := auditEventDetails(t, rows[0])
	if _, ok := d["unit"]; ok {
		t.Fatalf("unit = %q, want the key honestly absent (the record was already gone)", d["unit"])
	}
	if d["resource_preserved"] != "true" || d["removed_scopes"] != "" {
		t.Fatalf("retry details = %v", d)
	}
}
