package sharing

// audit_tx_test.go — sharing 域写面同事务审计发射钉测(naslo-2ea0 落缝,
// naslo-duik 换词):
//   - DeleteFolder → share.delete(墓碑落库的同一条事务);
//   - 审计写失败 → 业务写同事务回滚(墓碑不落);
//   (share.grant/share.revoke 的发射钉测随该行模型退役,naslo-oivm.4;
//   词汇白名单不变,历史词面不受影响。)
//   - 动作词汇逐字钉 audit 域白名单(_test 跨包合法,archtest (a) 只限
//     生产 import;词汇单点在 internal/domain/audit)。
//
// 审计写失败的注入形状:控制库 bootstrap 后 DROP audit_events——发射点
// 的 INSERT 失败即同事务回滚,与生产里审计面损坏的语义同一方向。

import (
	"context"
	"database/sql"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/sqlite"
)

// countSharingAuditRows 统计 audit_events 里 (action, target) 的行数。
func countSharingAuditRows(t *testing.T, db *sqlite.DB, action, target string) int {
	t.Helper()
	var n int
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT count(*) FROM audit_events WHERE action = ? AND target = ?", action, target).Scan(&n)
	}); err != nil {
		t.Fatalf("count audit_events: %v", err)
	}
	return n
}

// mustSharingAuditRow 读回 (action, target) 的唯一审计行,核对
// source/result/actor 后返回 details_json。
func mustSharingAuditRow(t *testing.T, db *sqlite.DB, action, wantActor, wantTarget string) (details string) {
	t.Helper()
	var src, result string
	var actorAny any
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT source, actor_id, result, details_json FROM audit_events WHERE action = ? AND target = ?`,
			action, wantTarget).Scan(&src, &actorAny, &result, &details)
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
	return details
}

// sharingDropAuditEvents 注入审计写失败。
func sharingDropAuditEvents(t *testing.T, db *sqlite.DB) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("DROP TABLE audit_events")
		return err
	}); err != nil {
		t.Fatalf("drop audit_events: %v", err)
	}
}

// DeleteFolder 落墓碑的同一条事务里出现 share.delete 审计行
// (actor=会话主体,target=folder UID,details 携带墓碑名)。
func TestDeleteFolderLandsShareDeleteAudit(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-tank", "tank", "")
	f, err := CreateFolder(ctx, db, FolderSpec{Name: "docs", SpaceUID: "spc-tank", Path: "docs"})
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	if err := DeleteFolder(ctx, db, f.UID, f.EntityVersion, "usr-operator"); err != nil {
		t.Fatalf("delete folder: %v", err)
	}
	if got := countSharingAuditRows(t, db, "share.delete", f.UID); got != 1 {
		t.Fatalf("audit rows for share.delete/%s = %d, want exactly 1", f.UID, got)
	}
	details := mustSharingAuditRow(t, db, "share.delete", "usr-operator", f.UID)
	if details == "" || details == "{}" {
		t.Fatalf("audit details = %q, want the tombstone facts", details)
	}
}

// SetFolderGrant 落行的同一条事务里出现 share.grant 审计行
// (naslo-duik 缺口③:共享目录授权行立专词,不再挪用 identity 角色面的
func TestSharingAuditFailureRollsBackBusinessWrite(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-tank", "tank", "")
	f, err := CreateFolder(ctx, db, FolderSpec{Name: "docs", SpaceUID: "spc-tank", Path: "docs"})
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	sharingDropAuditEvents(t, db)

	if err := DeleteFolder(ctx, db, f.UID, f.EntityVersion, "usr-operator"); err == nil {
		t.Fatal("delete folder must fail when the audit write fails (same-transaction shape)")
	}
	got, err := GetFolder(ctx, db, f.UID)
	if err != nil || got.Status != FolderActive {
		t.Fatalf("folder after failed-audit delete = %+v err=%v, want still Active", got, err)
	}
}

// —— 词汇钉:域内动作字面量逐字等于 audit 域白名单常量(漂移即红)。
// share.grant/share.revoke 的发射随 share_folder_grants 行模型退役
// (naslo-oivm.4),白名单词面仍由 internal/domain/audit 单点持有。 ——
func TestSharingAuditActionsPinnedToAuditVocabulary(t *testing.T) {
	if auditActionShareDelete != audit.ActionShareDelete {
		t.Fatalf("sharing audit action %q drifts from audit.ActionShareDelete %q",
			auditActionShareDelete, audit.ActionShareDelete)
	}
}
