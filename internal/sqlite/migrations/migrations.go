package migrations

import (
	"fmt"
	"sort"
)

// Migration is one immutable schema step: version N+1 may assume version N.
// Each step lives in its own file (vNNN_名称.go) and registers itself via
// init; the engine (internal/sqlite) applies every step in its own
// transaction and stamps schema_version on the nas_meta singleton.
type Migration struct {
	Version int64
	// SQL applies the schema change. It must be idempotent in shape (plain
	// DDL/DML) — it runs exactly once per database. Multi-statement strings
	// are fine; they execute inside the step's single transaction.
	SQL string
	// VerifySQL observes a committed schema postcondition. It must return one
	// boolean column; false or a query error prevents Open from succeeding.
	VerifySQL string
	// RequiresFKOff marks migrations that drop and recreate a table other
	// tables reference by foreign key (the only way to change a CHECK
	// constraint or column type in SQLite). The runner pins one connection,
	// disables foreign_keys before BEGIN (the pragma is a no-op inside a
	// transaction), applies the migration, commits, verifies PRAGMA
	// foreign_key_check is empty and re-enables enforcement. Any verification
	// failure fails Open — boot enters recovery instead of half-applying.
	RequiresFKOff bool
}

// all is the registered chain in file-declared order; Chain sorts it. Only
// register (from init) may touch it — the registry is append-only by
// discipline: shipped versions are never renumbered or rewritten.
var all []Migration

// register adds one migration to the chain. A duplicate version panics at
// package init, so a copy-pasted version number fails the first test run
// instead of silently skipping a step.
func register(m Migration) {
	for _, existing := range all {
		if existing.Version == m.Version {
			panic(fmt.Sprintf("migrations: duplicate version %d", m.Version))
		}
	}
	all = append(all, m)
}

// Chain returns the registered chain sorted ascending by version, as a
// defensive copy: callers (engine and tests) cannot reorder or append to the
// registry through it.
func Chain() []Migration {
	out := make([]Migration, len(all))
	copy(out, all)
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out
}

// CurrentVersion returns the newest schema version this binary ships: the
// last entry of the sorted chain. The package always registers at least the
// v1 baseline, so the chain is never empty.
func CurrentVersion() int64 {
	chain := Chain()
	return chain[len(chain)-1].Version
}
