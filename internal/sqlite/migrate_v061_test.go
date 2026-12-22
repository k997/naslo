package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"naslo/internal/sqlite/opdb"
)

func TestV061PreservesHistoricalSessionBindings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v59-snapshot.db")
	restore := withChain(t, chainPrefix(t, 59))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	ctx := context.Background()
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		if _, err := q.PutJellyfinSessionBinding(ctx, opdb.PutJellyfinSessionBindingParams{SessionID: "session-hash-jf", AppInstanceUid: "app-jf", PrincipalUid: "principal", BackendSessionRef: "jfs1-legacyref", UpdatedAt: "2026-10-14T00:00:00.000000000Z"}); err != nil {
			return err
		}
		_, err := q.PutImmichSessionBinding(ctx, opdb.PutImmichSessionBindingParams{SessionID: "session-hash-im", AppInstanceUid: "app-im", PrincipalUid: "principal", BackendSessionRef: "sec-legacyref", UpdatedAt: "2026-10-14T00:00:00.000000000Z"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restore()
	upgraded := mustOpen(t, Config{Path: path})
	defer upgraded.Close()
	if err := upgraded.Read(ctx, func(q Querier) error {
		ro := opdb.New(ReadOnly{Querier: q})
		jf, err := ro.GetJellyfinSessionBinding(ctx, "session-hash-jf")
		if err != nil {
			return err
		}
		im, err := ro.GetImmichSessionBinding(ctx, "session-hash-im")
		if err != nil {
			return err
		}
		if jf.BackendSessionRef != "jfs1-legacyref" || im.BackendSessionRef != "sec-legacyref" {
			t.Fatalf("historical credential references changed")
		}
		var n int
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM integration_session_changes").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatalf("upgrade invented pending changes: %d", n)
		}
		var version int64
		if err := q.QueryRowContext(ctx, "SELECT schema_version FROM nas_meta WHERE singleton=1").Scan(&version); err != nil {
			return err
		}
		if version != CurrentSchemaVersion() {
			t.Fatalf("version=%d", version)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
