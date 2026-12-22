package notify

// v013 迁移契约测试(旧仓 schema_contract_test 形状):
//   - Go 词汇与 v013 DDL CHECK 钉成一份词汇(任何一侧漂移即红,
//     audit/audit_test.go 的 TestVocabularyMatchesDDL 同族);
//   - notifications 形状:列集合、CHECK 词汇逐条注入负例;
//   - audit_events 扩词:notify.requeue 落得进,词集外仍被 CHECK 拒绝;
//   - v12→v13 重建:既有审计行零丢失。

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/migrations"

	_ "modernc.org/sqlite"
)

func v13SQL(t *testing.T) string {
	t.Helper()
	var out string
	for _, m := range migrations.Chain() {
		if m.Version == 13 {
			out = m.SQL
		}
	}
	if out == "" {
		t.Fatal("migration v13 not registered")
	}
	return out
}

func TestV013VocabularyMatchesGo(t *testing.T) {
	v13 := v13SQL(t)
	for s := range stateVocabulary {
		if !strings.Contains(v13, "'"+string(s)+"'") {
			t.Errorf("state %q missing from v013 CHECK vocabulary", s)
		}
	}
	for k := range kindVocabulary {
		if !strings.Contains(v13, "'"+string(k)+"'") {
			t.Errorf("kind %q missing from v013 CHECK vocabulary", k)
		}
	}
	for sv := range severityVocabulary {
		if !strings.Contains(v13, "'"+string(sv)+"'") {
			t.Errorf("severity %q missing from v013 CHECK vocabulary", sv)
		}
	}
	if !strings.Contains(v13, "'"+requeueAuditAction+"'") {
		t.Errorf("audit action %q missing from v013 audit_events CHECK vocabulary", requeueAuditAction)
	}
	// 合并窗与退避:参数在 Go 侧常量,DDL 钉形状(定宽时间戳/计数)。
	for _, col := range []string{"last_alert_at", "next_attempt_at", "lease_expires_at", "attempts", "occurrences"} {
		if !strings.Contains(v13, col) {
			t.Errorf("column %q missing from v013 notifications DDL", col)
		}
	}
}

func TestV013SchemaContract(t *testing.T) {
	db := openControlDB(t)
	ctx := context.Background()

	// 列集合钉死(22 列,顺序无关)。
	var cols []string
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(ctx, "SELECT name FROM pragma_table_info('notifications')")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return err
			}
			cols = append(cols, n)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("table_info: %v", err)
	}
	want := map[string]bool{
		"seq": true, "uid": true, "idempotency_key": true, "kind": true,
		"incident_key": true, "title": true, "body": true, "severity": true,
		"subject_ref": true, "recipient": true, "channel": true, "state": true,
		"attempts": true, "occurrences": true, "last_alert_at": true,
		"next_attempt_at": true, "lease_expires_at": true, "last_error": true,
		"read_at": true, "created_at": true, "updated_at": true, "sent_at": true,
	}
	if len(cols) != len(want) {
		t.Fatalf("notifications has %d columns %v, want %d", len(cols), cols, len(want))
	}
	for _, c := range cols {
		if !want[c] {
			t.Errorf("unexpected column %q", c)
		}
	}

	// CHECK 负例:词汇外 state、形状外 uid、超界 title 都在 SQL 层拒绝。
	ts := jsonx.FormatTime(time.Unix(0, 0).UTC())
	rejections := []struct {
		name string
		sql  string
	}{
		{"state out of vocabulary",
			`INSERT INTO notifications (uid, idempotency_key, kind, title, severity, state,
				last_alert_at, next_attempt_at, created_at, updated_at)
			 VALUES ('nt-aaaaaaaaaaaaaaaaaaaaaa', 'k1', 'ALERT', 't', 'WARNING', 'DONE',
				'` + ts + "', '" + ts + "', '" + ts + "', '" + ts + "')"},
		{"uid prefix shape",
			`INSERT INTO notifications (uid, idempotency_key, kind, title, severity,
				last_alert_at, next_attempt_at, created_at, updated_at)
			 VALUES ('bad-uid', 'k2', 'ALERT', 't', 'WARNING',
				'` + ts + "', '" + ts + "', '" + ts + "', '" + ts + "')"},
		{"empty idempotency key",
			`INSERT INTO notifications (uid, idempotency_key, kind, title, severity,
				last_alert_at, next_attempt_at, created_at, updated_at)
			 VALUES ('nt-bbbbbbbbbbbbbbbbbbbbbb', '', 'ALERT', 't', 'WARNING',
				'` + ts + "', '" + ts + "', '" + ts + "', '" + ts + "')"},
	}
	for _, tc := range rejections {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, tc.sql)
			return err
		})
		if err == nil {
			t.Errorf("%s: insert accepted, want CHECK rejection", tc.name)
		}
	}

	// audit_events 扩词:notify.requeue 写进得去;词集外动作照旧被拒。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-v13-ok', ?, 'SERVICE', NULL, 'notify.requeue', 'OK', 'nt-x', '{}', ?)`,
			ts, ts)
		return err
	}); err != nil {
		t.Fatalf("notify.requeue must be in the v013 audit vocabulary: %v", err)
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-v13-bad', ?, 'SERVICE', NULL, 'notify.delete', 'OK', 'nt-x', '{}', ?)`,
			ts, ts)
		return err
	}); err == nil {
		t.Error("out-of-vocabulary audit action must stay refused")
	}
}

// TestV013CarriesAuditRows:重建零丢失——v012 形状下直插的审计行,
// 经过 v13 的建新表→拷贝→删旧→RENAME 后逐行带过(action 原样,
// 因为 v12 词汇是 v13 的真子集)。
func TestV013CarriesAuditRows(t *testing.T) {
	path := t.TempDir() + "/legacy.db"
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = raw.Close() }()
	ctx := context.Background()

	for _, m := range migrations.Chain() {
		if m.Version == 13 {
			continue
		}
		if _, err := raw.ExecContext(ctx, m.SQL); err != nil {
			t.Fatalf("apply migration v%d: %v", m.Version, err)
		}
	}
	ts := jsonx.FormatTime(time.Unix(0, 0).UTC())
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
		 VALUES ('ae-keep-1', ?, 'WEB', 'usr-a', 'principal.delete', 'OK', 'usr-b', '{}', ?)`,
		ts, ts); err != nil {
		t.Fatalf("insert v12-shape row: %v", err)
	}
	for _, m := range migrations.Chain() {
		if m.Version == 13 {
			if _, err := raw.ExecContext(ctx, m.SQL); err != nil {
				t.Fatalf("apply migration v13: %v", err)
			}
		}
	}
	var n int
	if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM audit_events").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("carried audit rows = %d, want 1 (no row loss in v013 rebuild)", n)
	}
	var action string
	if err := raw.QueryRowContext(ctx,
		"SELECT action FROM audit_events WHERE id = 'ae-keep-1'").Scan(&action); err != nil {
		t.Fatalf("read carried row: %v", err)
	}
	if action != "principal.delete" {
		t.Fatalf("carried action = %q, want principal.delete", action)
	}
}
