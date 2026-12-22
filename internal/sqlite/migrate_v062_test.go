package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"naslo/internal/errs"
)

func TestV062RetiresOnlyScopeStore(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v61.db")
	restore := withChain(t, chainPrefix(t, 61))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	const at = "2026-10-14T00:00:00.000000000Z"
	const uid = "pin-scope000000000000000aa"
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		statements := []string{
			`INSERT INTO provider_instances (id,provider,backend_identity,creation,identity_state,created_at,updated_at) VALUES ('` + uid + `','smb','existing-identity','External','Confirmed','` + at + `','` + at + `')`,
			`INSERT INTO principals VALUES ('normal','LOCAL','USER','normal','ACTIVE','` + at + `','` + at + `')`,
			`INSERT INTO principals VALUES ('app','LOCAL','APP','app','ACTIVE','` + at + `','` + at + `')`,
			`INSERT INTO principal_roles VALUES ('normal','USER','` + at + `')`,
			`INSERT INTO storage_grants VALUES ('space','normal','` + at + `','` + at + `')`,
			`INSERT INTO sftpgo_accounts VALUES ('` + uid + `','normal','$fixture','[]','` + at + `','` + at + `')`,
			`INSERT INTO identity_protocol_credentials VALUES ('normal','SMB','` + at + `','` + at + `')`,
			`INSERT INTO jellyfin_user_mappings VALUES ('app','normal','backend-user','normal','` + at + `')`,
			`INSERT INTO jellyfin_library_bindings VALUES ('app','library','backend-library','Library','','/media','[]','["normal"]','` + at + `')`,
		}
		for _, scope := range []string{"SharedConfig", "SharedUsers", "Process"} {
			statements = append(statements, `INSERT INTO instance_scope_grants VALUES ('`+uid+`','`+scope+`','`+at+`','`+at+`')`)
		}
		for i, action := range []string{"sharing.instance.scope_grant", "sharing.instance.scope_revoke", "nativesvc.authorization.grant", "nativesvc.authorization.revoke"} {
			statements = append(statements, fmt.Sprintf(`INSERT INTO audit_events (id,at,source,actor_id,action,result,target,details_json,created_at) VALUES ('history-%d','%s','API','normal','%s','OK','%s','{"scopes":"Process"}','%s')`, i, at, action, uid, at))
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	before := scopeMigrationSnapshot(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restore()
	upgraded := mustOpen(t, Config{Path: path})
	defer upgraded.Close()
	assertNoScopeTable(t, upgraded)
	after := scopeMigrationSnapshot(t, upgraded)
	// Tables CREATED by migrations after v61 (the fixed chain beyond the
	// migration under test) are schema additions, not v062 mutations: the
	// pin is row invariance of the surviving business/history tables, so an
	// after-only table is a drift finding only when it carries rows
	// (naslo-vk0m: protection_view_leases is v65's empty recovery-evidence
	// table; a dropped or mutated table still fails the comparison below).
	for name, rows := range after {
		if _, seen := before[name]; !seen {
			if len(rows) != 0 {
				t.Fatalf("upgrade materialized rows into a table the v61 baseline does not have: %s = %v", name, rows)
			}
			delete(after, name)
		}
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("business/history changed during scope retirement:\nbefore=%v\nafter=%v", before, after)
	}
	if err := upgraded.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := mustOpen(t, Config{Path: path})
	defer reopened.Close()
	assertNoScopeTable(t, reopened)
}

func TestV062FreshHasNoScopeStore(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	assertNoScopeTable(t, db)
}

func TestV062ReopenObservesRetiredStorePostcondition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recreated-store.db")
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`CREATE TABLE instance_scope_grants (instance_uid TEXT, scope TEXT)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(Config{Path: path})
	if reopened != nil {
		reopened.Close()
		t.Fatal("inconsistent retired schema opened")
	}
	if !errs.Is(err, CodeRecoveryRequired) {
		t.Fatalf("schema postcondition failure = %v", err)
	}
}

func assertNoScopeTable(t *testing.T, db *DB) {
	t.Helper()
	err := db.Read(context.Background(), func(q Querier) error {
		var count int
		if err := q.QueryRowContext(context.Background(), `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='instance_scope_grants'`).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Fatalf("retired scope table remains: %d", count)
		}
		var version int64
		if err := q.QueryRowContext(context.Background(), `SELECT schema_version FROM nas_meta`).Scan(&version); err != nil {
			return err
		}
		if version != CurrentSchemaVersion() {
			t.Fatalf("version=%d", version)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Observe all surviving business tables, not just the rows known to consumers.
func scopeMigrationSnapshot(t *testing.T, db *DB) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	err := db.Read(context.Background(), func(q Querier) error {
		tables, err := q.QueryContext(context.Background(), `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name NOT IN ('nas_meta','instance_scope_grants') ORDER BY name`)
		if err != nil {
			return err
		}
		var names []string
		for tables.Next() {
			var name string
			if err := tables.Scan(&name); err != nil {
				tables.Close()
				return err
			}
			names = append(names, name)
		}
		if err := tables.Err(); err != nil {
			tables.Close()
			return err
		}
		tables.Close()
		for _, name := range names {
			rows, err := q.QueryContext(context.Background(), `SELECT * FROM "`+name+`"`)
			if err != nil {
				return err
			}
			columns, err := rows.Columns()
			if err != nil {
				rows.Close()
				return err
			}
			out[name] = []string{}
			for rows.Next() {
				values := make([]any, len(columns))
				ptrs := make([]any, len(columns))
				for i := range values {
					ptrs[i] = &values[i]
				}
				if err := rows.Scan(ptrs...); err != nil {
					rows.Close()
					return err
				}
				out[name] = append(out[name], fmt.Sprint(values))
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()
			sort.Strings(out[name])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
