package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/jsonx"
)

func TestUpgradeV051AuditVocabularyPreservesRowsAndIndexes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v051.db")
	restore := withChain(t, chainPrefix(t, 51))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	ctx := context.Background()
	ts := jsonx.FormatTime(time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC))
	wantRows := []struct {
		id, source, actor, action, result, target, details string
	}{
		{"ae-v051-1", "WEB", "usr-old", "storage.create", "OK", "spc-old", `{"capacity_bytes":"1024"}`},
		{"ae-v051-2", "API", "", "storage.grant", "DENIED", "spc-old", `{"reason":"policy_denied"}`},
		{"ae-v051-3", "UNKNOWN", "", "legacy.record", "FAILED", "legacy-target", `{}`},
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		for _, row := range wantRows {
			var actor any
			if row.actor != "" {
				actor = row.actor
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				row.id, ts, row.source, actor, row.action, row.result, row.target, row.details, ts); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed v051 audit rows: %v", err)
	}
	beforeIndexes := auditIndexes(t, db)
	if got := auditIndexNames(beforeIndexes); got != "idx_audit_events_action,idx_audit_events_actor_id,idx_audit_events_at" {
		t.Fatalf("v051 indexes = %q, want all three audit indexes", got)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v051 database: %v", err)
	}
	restore()

	upgraded := mustOpen(t, Config{Path: path})
	var version int64
	if err := upgraded.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatalf("read upgraded schema version: %v", err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("schema version = %d, want %d (链头随版本推进)", version, CurrentSchemaVersion())
	}
	for _, want := range wantRows {
		var source, actor, action, result, target, details, at, createdAt string
		var actorID sql.NullString
		if err := upgraded.Read(ctx, func(q Querier) error {
			return q.QueryRowContext(ctx,
				`SELECT at, source, actor_id, action, result, target, details_json, created_at
				 FROM audit_events WHERE id = ?`, want.id).
				Scan(&at, &source, &actorID, &action, &result, &target, &details, &createdAt)
		}); err != nil {
			t.Fatalf("read carried row %s: %v", want.id, err)
		}
		if actorID.Valid {
			actor = actorID.String
		}
		if at != ts || createdAt != ts || source != want.source || actor != want.actor ||
			action != want.action || result != want.result || target != want.target || details != want.details {
			t.Errorf("carried row %s changed: at=%q source=%q actor=%q action=%q result=%q target=%q details=%q created_at=%q",
				want.id, at, source, actor, action, result, target, details, createdAt)
		}
	}
	if got := auditIndexes(t, upgraded); got != beforeIndexes {
		t.Fatalf("v052 index definitions = %q, want unchanged v051 definitions %q", got, beforeIndexes)
	}
	var carriedRows int
	if err := upgraded.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT count(*) FROM audit_events").Scan(&carriedRows)
	}); err != nil || carriedRows != len(wantRows) {
		t.Fatalf("v052 carried rows = %d err=%v, want %d", carriedRows, err, len(wantRows))
	}

	if err := upgraded.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-v052-uncertain', ?, 'SYSTEM', NULL, 'trash.purge', 'UNCERTAIN', 'op-purge-1', '{"reason":"completion_unobserved"}', ?)`, ts, ts)
		return err
	}); err != nil {
		t.Fatalf("v052 DDL must accept new action and UNCERTAIN: %v", err)
	}
	for _, bad := range []struct{ action, result string }{
		{"files.read", "OK"}, {"trash.purge", "MAYBE"},
	} {
		err := upgraded.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
				 VALUES ('ae-v052-reject', ?, 'SYSTEM', NULL, ?, ?, 'target', '{}', ?)`, ts, bad.action, bad.result, ts)
			return err
		})
		if err == nil {
			t.Errorf("v052 DDL accepted action/result %q/%q outside its checks", bad.action, bad.result)
		}
	}
}

func auditIndexes(t *testing.T, db *DB) string {
	t.Helper()
	var definitions []string
	if err := db.Read(context.Background(), func(q Querier) error {
		rows, err := q.QueryContext(context.Background(),
			`SELECT name, sql FROM sqlite_master WHERE type = 'index' AND tbl_name = 'audit_events'
			 AND name LIKE 'idx_audit_events_%' ORDER BY name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name, definition string
			if err := rows.Scan(&name, &definition); err != nil {
				return err
			}
			definitions = append(definitions, name+"="+definition)
		}
		return rows.Err()
	}); err != nil {
		t.Fatalf("read audit indexes: %v", err)
	}
	return strings.Join(definitions, ",")
}

func auditIndexNames(definitions string) string {
	parts := strings.Split(definitions, ",")
	names := make([]string, 0, len(parts))
	for _, part := range parts {
		name, _, _ := strings.Cut(part, "=")
		names = append(names, name)
	}
	return strings.Join(names, ",")
}
