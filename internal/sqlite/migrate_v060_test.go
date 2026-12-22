package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/jsonx"
)

func TestUpgradeV059LifecycleVocabularyPreservesRowsAndIndexes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v059.db")
	restore := withChain(t, chainPrefix(t, 59))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	ctx := context.Background()
	ts := jsonx.FormatTime(time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC))
	wantRows := []struct {
		id, source, actor, action, result, target, details string
	}{
		{"ae-v059-1", "WEB", "usr-old", "storage.create", "OK", "spc-old", `{"capacity_bytes":"1024"}`},
		{"ae-v059-2", "API", "", "storage.grant", "DENIED", "spc-old", `{"reason":"policy_denied"}`},
		{"ae-v059-3", "UNKNOWN", "", "legacy.record", "FAILED", "legacy-target", `{}`},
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
		t.Fatalf("seed v059 audit rows: %v", err)
	}
	beforeIndexes := auditIndexes(t, db)
	if got := auditIndexNames(beforeIndexes); got != "idx_audit_events_action,idx_audit_events_actor_id,idx_audit_events_at" {
		t.Fatalf("v059 indexes = %q, want all three audit indexes", got)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v059 database: %v", err)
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
		t.Fatalf("v060 index definitions = %q, want unchanged v059 definitions %q", got, beforeIndexes)
	}
	var carriedRows int
	if err := upgraded.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT count(*) FROM audit_events").Scan(&carriedRows)
	}); err != nil || carriedRows != len(wantRows) {
		t.Fatalf("v060 carried rows = %d err=%v, want %d", carriedRows, err, len(wantRows))
	}

	if err := upgraded.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-v060-uncertain', ?, 'SYSTEM', NULL, 'sharing.gerbera.deploy', 'UNCERTAIN', 'op-purge-1', '{"reason":"completion_unobserved"}', ?)`, ts, ts)
		return err
	}); err != nil {
		t.Fatalf("v060 DDL must accept new action and UNCERTAIN: %v", err)
	}
	for _, bad := range []struct{ action, result string }{
		{"files.read", "OK"}, {"trash.purge", "MAYBE"},
	} {
		err := upgraded.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
				 VALUES ('ae-v060-reject', ?, 'SYSTEM', NULL, ?, ?, 'target', '{}', ?)`, ts, bad.action, bad.result, ts)
			return err
		})
		if err == nil {
			t.Errorf("v060 DDL accepted action/result %q/%q outside its checks", bad.action, bad.result)
		}
	}
}
