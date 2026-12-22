package sqlite

// 迁移引擎:每步独立事务,nas_meta 记 schema_version 与库化身。
// 一版一文件的注册表在 internal/sqlite/migrations(各自 init 登记,
// Chain 按版本号排序);本文件只含执行逻辑。中断的 bootstrap 留对象
// 无 meta 行 → 下次按异库拒绝,不会半启动
// (docs/lessons/persistence.md §5)。

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"naslo/internal/jsonx"
	"naslo/internal/sqlite/migrations"
)

// migrationChain is the schema chain source for migrate. A package-level
// variable so white-box tests can inject throwaway chains to exercise engine
// paths (FK-off 正反例) without touching the production registry, which
// stays append-only.
var migrationChain = migrations.Chain

// CurrentSchemaVersion is the schema version this binary ships.
func CurrentSchemaVersion() int64 {
	return migrations.CurrentVersion()
}

// metaStamp selects the nas_meta write one migration step performs.
type metaStamp int

const (
	// stampNone: a fresh-bootstrap step before the last one. It writes no
	// meta at all — the singleton exists only once the whole chain is in,
	// so an interrupted bootstrap leaves objects without a meta row and is
	// refused as foreign on the next open instead of silently half-booted.
	stampNone metaStamp = iota
	// stampUpdate: an upgrade step; the singleton exists and moves to this
	// step's version.
	stampUpdate
	// stampInsert: the final fresh-bootstrap step; inserts the singleton
	// with a fresh database incarnation at the final version.
	stampInsert
)

// migrate brings the schema to the tail of the chain. A fresh bootstrap
// applies every migration in order; an existing database is checked for
// downgrades and foreign schemas before anything runs.
func migrate(ctx context.Context, db *sql.DB, cfg Config) error {
	chain := migrationChain()

	var metaTables int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'nas_meta'",
	).Scan(&metaTables); err != nil {
		return fmt.Errorf("sqlite: probe nas_meta: %w", err)
	}

	if metaTables == 0 {
		// No nas_meta: either a brand-new file or a foreign/corrupt one.
		var objects int
		if err := db.QueryRowContext(ctx,
			"SELECT count(*) FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%'",
		).Scan(&objects); err != nil {
			return fmt.Errorf("sqlite: probe schema objects: %w", err)
		}
		if objects > 0 {
			return recoveryRequired(
				"database exists but carries no nas_meta schema; refusing to touch it",
				"path", cfg.Path)
		}
		if !cfg.Bootstrap {
			return recoveryRequired(
				"control database exists but has no schema; bootstrap required",
				"path", cfg.Path)
		}
		// Fresh bootstrap: apply every migration in order. The nas_meta
		// singleton is inserted by the LAST migration so schema_version
		// records the final version; a bootstrap interrupted between steps
		// leaves no nas_meta row and is refused as foreign on the next open
		// rather than silently half-booted.
		for i, m := range chain {
			stamp := stampNone
			if i == len(chain)-1 {
				stamp = stampInsert
			}
			if err := applyStep(ctx, db, m, stamp); err != nil {
				return err
			}
		}
		return nil
	}

	var version int64
	if err := db.QueryRowContext(ctx,
		"SELECT schema_version FROM nas_meta WHERE singleton = 1",
	).Scan(&version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// nas_meta exists but records no version: a bootstrap that died
			// between the first and last migration. The schema is a partial
			// unknown; recovery is a human decision, never a silent resume.
			return recoveryRequired(
				"control database has nas_meta but no schema_version row; interrupted bootstrap, refusing to touch it",
				"path", cfg.Path)
		}
		return fmt.Errorf("sqlite: read schema_version: %w", err)
	}
	current := chain[len(chain)-1].Version
	if version > current {
		return recoveryRequired(
			fmt.Sprintf("control database schema version %d is newer than supported version %d; downgrade unsupported", version, current),
			"path", cfg.Path)
	}
	for _, m := range chain {
		if m.Version <= version {
			if err := observeMigration(ctx, db, m); err != nil {
				return err
			}
			continue
		}
		if err := applyStep(ctx, db, m, stampUpdate); err != nil {
			return err
		}
	}
	return nil
}

// applyStep runs one migration step, dispatching to the FK-off procedure
// when the step rebuilds a table other tables reference.
func applyStep(ctx context.Context, db *sql.DB, m migrations.Migration, stamp metaStamp) error {
	var err error
	if m.RequiresFKOff {
		err = applyMigrationFKOff(ctx, db, m, stamp)
	} else {
		err = applyMigration(ctx, db, m, stamp)
	}
	if err != nil {
		return err
	}
	return observeMigration(ctx, db, m)
}

func observeMigration(ctx context.Context, db *sql.DB, m migrations.Migration) error {
	if m.VerifySQL != "" {
		var verified bool
		if err := db.QueryRowContext(ctx, m.VerifySQL).Scan(&verified); err != nil {
			return fmt.Errorf("sqlite: observe migration v%d: %w", m.Version, err)
		}
		if !verified {
			return recoveryRequired(fmt.Sprintf("migration v%d committed but its schema postcondition was not observed", m.Version))
		}
	}
	return nil
}

// applyMigration runs one migration step in its own transaction: the step's
// SQL and its nas_meta stamp commit together or not at all. A failure rolls
// the step back and fails Open.
func applyMigration(ctx context.Context, db *sql.DB, m migrations.Migration, stamp metaStamp) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: begin migration v%d: %w", m.Version, mapWriteErr(err))
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
		return fmt.Errorf("sqlite: apply migration v%d: %w", m.Version, err)
	}
	if err := stampMeta(ctx, tx, m.Version, stamp); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit migration v%d: %w", m.Version, mapWriteErr(err))
	}
	return nil
}

// applyMigrationFKOff applies a schema-rebuilding migration with the
// SQLite-documented five-step procedure (docs/lessons/persistence.md §5):
// pin one connection, disable foreign_keys BEFORE beginning the transaction
// (the pragma is a no-op inside one), apply and commit, verify PRAGMA
// foreign_key_check is empty, then re-enable enforcement. MaxOpenConns is 1,
// so the pinned connection is the writer. Verification happens after commit
// (it must observe the committed state); a failure fails Open — boot enters
// recovery — and the connection is discarded with the pool on Close, so no
// later transaction can run without enforcement.
func applyMigrationFKOff(ctx context.Context, db *sql.DB, m migrations.Migration, stamp metaStamp) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("sqlite: pin connection for migration v%d: %w", m.Version, err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("sqlite: disable foreign keys for migration v%d: %w", m.Version, err)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: begin migration v%d: %w", m.Version, mapWriteErr(err))
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
		return fmt.Errorf("sqlite: apply migration v%d: %w", m.Version, err)
	}
	if err := stampMeta(ctx, tx, m.Version, stamp); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit migration v%d: %w", m.Version, mapWriteErr(err))
	}

	rows, err := conn.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("sqlite: foreign_key_check after migration v%d: %w", m.Version, err)
	}
	defer rows.Close()
	var violations int
	var firstViolation string
	for rows.Next() {
		var table, parent string
		var rowid, fkid sql.NullInt64
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return fmt.Errorf("sqlite: scan foreign_key_check row: %w", err)
		}
		violations++
		if violations == 1 {
			firstViolation = fmt.Sprintf("%s row %s -> %s (fk %s)",
				table, nullInt64String(rowid), parent, nullInt64String(fkid))
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("sqlite: iterate foreign_key_check: %w", err)
	}
	if violations > 0 {
		return recoveryRequired(fmt.Sprintf(
			"migration v%d left %d foreign key violation(s) (first: %s); refusing to enable writes",
			m.Version, violations, firstViolation))
	}

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		return fmt.Errorf("sqlite: re-enable foreign keys after migration v%d: %w", m.Version, err)
	}
	return nil
}

// stampMeta writes the nas_meta bookkeeping for one migration step. The
// singleton row is inserted only by the final fresh-bootstrap step
// (stampInsert); upgrade steps move the existing row forward (stampUpdate),
// and earlier fresh-bootstrap steps write nothing (stampNone).
func stampMeta(ctx context.Context, tx *sql.Tx, version int64, stamp metaStamp) error {
	switch stamp {
	case stampNone:
		return nil
	case stampInsert:
		return insertMetaSingleton(ctx, tx, version)
	case stampUpdate:
		return updateMetaVersion(ctx, tx, version)
	}
	return errsInternal(fmt.Sprintf("sqlite: unknown meta stamp %d for migration v%d", stamp, version))
}

// insertMetaSingleton stamps schema_version on a brand-new database,
// minting the database incarnation: a distinct random value per database
// lifetime, used to make stale cross-db references detectable. created_at
// goes through the fixed-width UTC layout (jsonx.FormatTime) so TEXT
// ordering stays chronological.
func insertMetaSingleton(ctx context.Context, tx *sql.Tx, version int64) error {
	incarnation, err := randomHex(16)
	if err != nil {
		return fmt.Errorf("sqlite: new db incarnation: %w", err)
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO nas_meta (singleton, schema_version, db_incarnation, created_at)
		 VALUES (1, ?, ?, ?)`,
		version, incarnation, jsonx.FormatTime(time.Now()))
	if err != nil {
		return fmt.Errorf("sqlite: record migration v%d: %w", version, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("sqlite: record migration v%d: rows affected: %w", version, err)
	} else if n != 1 {
		return errsInternal(fmt.Sprintf("sqlite: record migration v%d: inserted %d meta rows, want 1", version, n))
	}
	return nil
}

// updateMetaVersion moves the existing singleton to the step's version. The
// singleton was just read on the upgrade path and the writer is single, so
// an update touching anything other than 1 row is an invariant violation,
// never a silent success.
func updateMetaVersion(ctx context.Context, tx *sql.Tx, version int64) error {
	res, err := tx.ExecContext(ctx,
		"UPDATE nas_meta SET schema_version = ? WHERE singleton = 1", version)
	if err != nil {
		return fmt.Errorf("sqlite: record migration v%d: %w", version, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("sqlite: record migration v%d: rows affected: %w", version, err)
	} else if n != 1 {
		return errsInternal(fmt.Sprintf("sqlite: record migration v%d: updated %d meta rows, want 1", version, n))
	}
	return nil
}

// randomHex returns n crypto-random bytes as 2n lowercase hex characters.
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("crypto/rand: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// nullInt64String renders a foreign_key_check cell for error messages:
// ordinary rowid tables report numbers, WITHOUT ROWID parents report NULL.
func nullInt64String(v sql.NullInt64) string {
	if !v.Valid {
		return "null"
	}
	return fmt.Sprintf("%d", v.Int64)
}
