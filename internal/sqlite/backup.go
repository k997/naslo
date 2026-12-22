package sqlite

// 维护面：online Backup API 与 PASSIVE checkpoint。绝不复制活 WAL 库文件，
// 不用长读事务+复制（钉 WAL）；checkpoint 用 PASSIVE 不等读者，WAL 文件
// 长度不缩短是正常的（docs/lessons/persistence.md §6）。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"naslo/internal/errs"

	sqlite "modernc.org/sqlite"
)

// CheckpointResult is the observed outcome of one PASSIVE wal_checkpoint —
// the PRAGMA's three columns verbatim (naslo-c0vev: all three were
// previously scanned and dropped, so a caller could not tell "checkpointed"
// from "a reader blocked it"; 写后必观察:the result is the observation,
// not a promise).
type CheckpointResult struct {
	// Busy is wal_checkpoint's busy flag, copied verbatim. Empirical pin
	// (TestCheckpointBlockedByReaderReportsBusy): this engine reports
	// busy=0 even when a reader keeps a PASSIVE checkpoint from back-filling
	// (PASSIVE does not set the flag for reader blocks) — the BLOCKED signal
	// under PASSIVE is Checkpointed < LogPages; busy=1 surfaces verbatim
	// when the engine does set it. Callers must not read err==nil with
	// Busy==false as "everything was checkpointed" — check Checkpointed vs
	// LogPages.
	Busy bool
	// LogPages is the number of frames in the WAL at checkpoint time.
	LogPages int
	// Checkpointed is the number of frames copied back into the database.
	// Uncontended, Checkpointed == LogPages; Checkpointed < LogPages is the
	// "a reader held an older snapshot" shape (frames remain in the WAL,
	// reused in place — the WAL file keeps its length either way).
	Checkpointed int
}

// Checkpoint runs one PASSIVE WAL checkpoint on the write connection and
// reports the PRAGMA's three columns verbatim. A passive checkpoint copies
// WAL frames back into the database when no reader blocks it and never
// waits; the WAL file keeps its length (frames are reused in place
// afterwards), so callers must not read success as "the WAL file shrank".
// Safe to call alongside Mutate/Read.
func (db *DB) Checkpoint(ctx context.Context) (CheckpointResult, error) {
	conn, err := db.write.Conn(ctx)
	if err != nil {
		return CheckpointResult{}, fmt.Errorf("sqlite: acquire write conn for checkpoint: %w", err)
	}
	defer func() { _ = conn.Close() }()
	var busy, logPages, checkpointed int
	if err := conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)").Scan(
		&busy, &logPages, &checkpointed); err != nil {
		return CheckpointResult{}, fmt.Errorf("sqlite: wal_checkpoint(PASSIVE): %w", err)
	}
	return CheckpointResult{Busy: busy != 0, LogPages: logPages, Checkpointed: checkpointed}, nil
}

// Backup writes a consistent snapshot of the live control database to
// targetPath with SQLite's online backup API. Chosen over copying the
// database file (never safe on a live WAL database) and over a held read
// transaction plus file copy (long reads pin the WAL): the backup API reads
// one implicit snapshot page by page and the output is a self-contained
// database file. POOL-LAYER FACT (naslo-b3d2's BackupFenced documents the
// same for its fence window): this pool has exactly ONE write connection,
// and Backup checks it out for the whole Step(-1) — every Mutate blocks
// until the copy finishes, exactly like BackupFenced's fence window. Do
// NOT move a call onto a hot path on the "writers keep committing" SQLite
// reading; that was true of the C API's snapshot semantics, not of this
// pool's single write conn. The driver exposes the
// API on its unexported connection type, reached through an
// anonymous-interface assertion inside sql.Conn.Raw (the driver connection
// is only valid for the duration of the Raw callback). Once Step starts
// copying, the C API runs to completion without observing ctx — ctx bounds
// connection acquisition only. An existing target is removed first so the
// fresh destination file cannot inherit stale WAL/SHM side files or a
// foreign page size. targetPath must not resolve to the live database
// itself — guarded two ways (naslo-kh6j, the backup-direction mirror of
// RestoreSnapshot's ptcm F guard, BEFORE removeBackupTarget unlinks the
// target trio): see refuseLiveBackupTarget.
func (db *DB) Backup(ctx context.Context, targetPath string) error {
	if targetPath == "" {
		return errsInternal("sqlite: backup target path is empty")
	}
	if err := db.refuseLiveBackupTarget(targetPath); err != nil {
		return err
	}
	if dir := filepath.Dir(targetPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("sqlite: create backup directory: %w", err)
		}
	}
	// The backup API overwrites an existing destination, but starting from a
	// fresh file keeps the snapshot self-contained; remove a previous target
	// AND its -wal/-shm sidecars — a leftover sidecar would be paired with
	// the fresh main file and can poison the open or serve stale pages
	// (2026-10-05 审查裁决:注释承诺的防护此前并未实现)。
	if err := removeBackupTarget(targetPath); err != nil {
		return err
	}
	conn, err := db.write.Conn(ctx)
	if err != nil {
		return fmt.Errorf("sqlite: acquire write conn for backup: %w", err)
	}
	defer func() { _ = conn.Close() }()
	return backupFromConn(ctx, db.path, conn, targetPath)
}

// refuseLiveBackupTarget is the backup-direction live-target guard
// (naslo-kh6j): both backup entries unlink the target trio before copying,
// so a targetPath that resolves to the live database itself would destroy
// the live main file (and its -wal/-shm) first. The SAME two-way guard as
// RestoreSnapshot's source check (naslo-ptcm F): the target passes through
// canonicalDatabasePath normalization (an Abs-only equality check cannot
// see through a symlinked parent), then — when a file exists at the target
// — an inode-level (dev,ino) comparison against the HELD database-file fd
// closes the hardlink / single-file bind-mount shapes no path
// normalization can see through. Either hit is a typed refusal; callers
// MUST run this BEFORE removeBackupTarget. A missing target is the normal
// fresh-destination shape and passes (unlike RestoreSnapshot there is no
// existence requirement to classify); any other stat error fails closed.
func (db *DB) refuseLiveBackupTarget(targetPath string) error {
	canon := canonicalDatabasePath(targetPath)
	if canon == db.path {
		return errs.E(errs.CodeSchemaInvalid,
			"sqlite: backup target is the live control database itself")
	}
	info, err := os.Stat(canon)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // fresh destination — nothing to alias
		}
		return fmt.Errorf("sqlite: stat backup target: %w", err)
	}
	// inode 级别名守卫:持有中的库文件 fd 已有 fileIdentity(instancelock.go)
	// ——对目标 stat 比对 (dev,ino),同一 inode 即活库本体,别名路径一律
	// typed 拒绝(与 RestoreSnapshot 的源守卫同形)。
	if db.instance != nil && db.instance.dbFile != nil {
		if held, ok := fileIdentity(db.instance.dbFile); ok {
			if sys, sok := info.Sys().(*syscall.Stat_t); sok && held.Dev == sys.Dev && held.Ino == sys.Ino {
				return errs.E(errs.CodeSchemaInvalid,
					"sqlite: backup target is the live control database file itself (same inode via an alias path: hardlink or single-file bind mount)",
					"identity", fmt.Sprintf("dev=%d ino=%d", sys.Dev, sys.Ino))
			}
		}
	}
	return nil
}

// removeBackupTarget deletes a previous backup main file and its WAL/SHM
// sidecars (ENOENT on each is fine). A snapshot opened read-write at this
// path (OpenReadOnlyFile without immutable=1) leaves the sidecars behind;
// they must not survive into the next snapshot generation.
func removeBackupTarget(targetPath string) error {
	for _, p := range []string{targetPath, targetPath + "-wal", targetPath + "-shm"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("sqlite: remove stale backup target %s: %w", filepath.Base(p), err)
		}
	}
	return nil
}

// backupFromConn runs the online backup copy over an already checked-out
// write connection (shared by Backup and BackupFenced).
func backupFromConn(ctx context.Context, dbPath string, conn *sql.Conn, targetPath string) error {
	err := conn.Raw(func(driverConn any) error {
		// NewBackup lives on the driver-internal connection type; reach it
		// structurally so this file does not depend on driver internals
		// beyond the exported *sqlite.Backup handle.
		src, ok := driverConn.(interface {
			NewBackup(dstUri string) (*sqlite.Backup, error)
		})
		if !ok {
			return errsInternal("sqlite driver does not expose the online backup API")
		}
		// A plain path (no file: URI) avoids URI metacharacter
		// interpretation.
		b, err := src.NewBackup(targetPath)
		if err != nil {
			return fmt.Errorf("open backup destination: %w", err)
		}
		// A negative page count copies all remaining pages in one step; the
		// driver reports completion as (false, nil). On error, Finish still
		// releases the backup and closes the driver-side destination
		// connection.
		if _, err := b.Step(-1); err != nil {
			_ = b.Finish()
			return fmt.Errorf("backup step: %w", err)
		}
		if err := b.Finish(); err != nil {
			return fmt.Errorf("backup finish: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("sqlite: backup %s: %w", filepath.Base(targetPath), err)
	}
	return nil
}

// OpenReadOnlyFile opens ONE existing database file read-only (single
// query-only connection): the import face reads foreign snapshot files
// for validation (schema gate, integrity/foreign-key checks, resource
// projection) and never writes them. The DSN carries the same pragmas as
// the read pool (query_only, foreign_keys, busy timeout). A missing file
// is a typed NOT_FOUND; anything the driver cannot open surfaces raw.
func OpenReadOnlyFile(path string) (*sql.DB, error) {
	if path == "" {
		return nil, errsInternal("sqlite: read-only file path is empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: resolve read-only path: %w", err)
	}
	if _, err := os.Stat(abs); err != nil {
		if os.IsNotExist(err) {
			return nil, errs.E(errs.CodeNotFound, "sqlite: database file does not exist", "path", abs)
		}
		return nil, fmt.Errorf("sqlite: stat read-only file: %w", err)
	}
	db, err := sql.Open("sqlite", fileDSN(abs, DefaultBusyTimeout, false))
	if err != nil {
		return nil, fmt.Errorf("sqlite: open read-only file: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.PingContext(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: open read-only file %s: %w", filepath.Base(abs), err)
	}
	return db, nil
}

// BackupFenced is Backup under the SINGLE FENCE WINDOW (naslo-lrj.4:
// fixation 事务 + backup 读同窗): the write connection is checked out ONCE
// for the whole window — the fixate transaction (BEGIN IMMEDIATE, the
// DSN's _txlock) commits on that connection, and the backup copy starts
// on the SAME still-checked-out connection. Because the write pool is
// MaxOpenConns(1), no other writer can exist between the fixation commit
// and the backup copy: the facts fixate reads are provably the facts the
// snapshot carries, and a concurrent writer is refused for the whole
// window — it blocks on the database/sql write pool, where busy_timeout
// never applies (it bounds SQLite-level lock waits, not Go pool checkout;
// naslo-b3d2), so only the writer's own context deadline bounds the wait.
// fixate must be cheap reads/writes — 昂贵计算不进写事务; the backup copy
// itself runs OUTSIDE any transaction.
func (db *DB) BackupFenced(ctx context.Context, targetPath string, fixate func(tx *sql.Tx) error) error {
	if targetPath == "" {
		return errsInternal("sqlite: backup target path is empty")
	}
	if fixate == nil {
		return errsInternal("sqlite: fenced backup requires a fixation transaction (plain Backup is the unfenced face)")
	}
	// 守卫先于 removeBackupTarget(naslo-kh6j):活库别名的目标在这里被
	// typed 拒绝,三件套 unlink 永不发生。
	if err := db.refuseLiveBackupTarget(targetPath); err != nil {
		return err
	}
	if dir := filepath.Dir(targetPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("sqlite: create backup directory: %w", err)
		}
	}
	if err := removeBackupTarget(targetPath); err != nil {
		return err
	}
	conn, err := db.write.Conn(ctx)
	if err != nil {
		return fmt.Errorf("sqlite: acquire write conn for fenced backup: %w", err)
	}
	defer func() { _ = conn.Close() }()
	// Phase 1 — the fixation transaction, bound to the checked-out
	// connection. Finishing the Tx does NOT return the connection to the
	// pool (Conn owns it until Close), so the window stays sealed.
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("sqlite: begin fixation tx: %w", ctx.Err())
		}
		return fmt.Errorf("sqlite: begin fixation tx: %w", mapWriteErr(err))
	}
	if err := fixate(tx); err != nil {
		_ = tx.Rollback()
		var me *errs.Error
		if errors.As(err, &me) {
			return fmt.Errorf("sqlite: fixation rolled back: %w", err)
		}
		return fmt.Errorf("sqlite: fixation rolled back: %w", mapWriteErr(err))
	}
	if err := tx.Commit(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("sqlite: commit fixation tx: %w", ctx.Err())
		}
		return fmt.Errorf("sqlite: commit fixation tx: %w", mapWriteErr(err))
	}
	// Phase 2 — the page copy, same connection, window still sealed.
	return backupFromConn(ctx, db.path, conn, targetPath)
}

// RestoreSnapshot replaces the live control database's content with the
// snapshot file at srcPath via the online backup API in REVERSE (the
// snapshot is the source, the live database the destination). The write
// connection is checked out for the whole copy — the same single-writer
// fence as BackupFenced: no Mutate can interleave, concurrent writers are
// refused for the window. The copy is one destination transaction at
// Finish; a failure can leave the destination PARTIALLY restored, so the
// caller must verify afterwards (integrity_check + expected facts) and
// treat a failed restore as an unproven outcome, never as "the old world
// is intact". The snapshot must carry the schema this binary ships
// (schema gate at the caller); srcPath must not be the live file itself —
// guarded two ways (naslo-ptcm F): the source passes through the SAME
// canonicalDatabasePath normalization as db.path (an Abs-only equality
// check cannot see through a symlinked parent), then an inode-level
// (dev,ino) comparison against the HELD database-file fd closes the
// hardlink / single-file bind-mount shapes no path normalization can see
// through. Either hit is a typed refusal — self-replacement is an
// undefined outcome (生产路径源来自受控快照目录,不可达;纵深防御).
func (db *DB) RestoreSnapshot(ctx context.Context, srcPath string) error {
	if srcPath == "" {
		return errsInternal("sqlite: restore source path is empty")
	}
	canon := canonicalDatabasePath(srcPath)
	if canon == db.path {
		return errs.E(errs.CodeSchemaInvalid,
			"sqlite: restore source is the live control database itself")
	}
	srcInfo, err := os.Stat(canon)
	if err != nil {
		if os.IsNotExist(err) {
			return errs.E(errs.CodeNotFound, "sqlite: restore snapshot does not exist", "path", canon)
		}
		return fmt.Errorf("sqlite: stat restore source: %w", err)
	}
	// inode 级别名守卫:持有中的库文件 fd 已有 fileIdentity(instancelock.go)
	// ——对源 stat 比对 (dev,ino),同一 inode 即活库本体,别名路径(符号
	// 链接、hardlink、单文件 bind-mount)一律 typed 拒绝。
	if db.instance != nil && db.instance.dbFile != nil {
		if held, ok := fileIdentity(db.instance.dbFile); ok {
			if sys, sok := srcInfo.Sys().(*syscall.Stat_t); sok && held.Dev == sys.Dev && held.Ino == sys.Ino {
				return errs.E(errs.CodeSchemaInvalid,
					"sqlite: restore source is the live control database file itself (same inode via an alias path: hardlink or single-file bind mount)",
					"identity", fmt.Sprintf("dev=%d ino=%d", sys.Dev, sys.Ino))
			}
		}
	}
	abs := canon
	// The writer fence: the only write connection stays checked out for
	// the whole copy, so no Mutate can interleave with the page replace.
	conn, err := db.write.Conn(ctx)
	if err != nil {
		return fmt.Errorf("sqlite: acquire write conn for restore: %w", err)
	}
	defer func() { _ = conn.Close() }()
	// The source is a foreign snapshot FILE: a dedicated query-only,
	// single-connection open. A plain path keeps URI metacharacters out.
	src, err := sql.Open("sqlite", fileDSN(abs, DefaultBusyTimeout, false))
	if err != nil {
		return fmt.Errorf("sqlite: open snapshot source: %w", err)
	}
	defer func() { _ = src.Close() }()
	src.SetMaxOpenConns(1)
	if err := src.PingContext(ctx); err != nil {
		return fmt.Errorf("sqlite: ping snapshot source: %w", err)
	}
	sconn, err := src.Conn(ctx)
	if err != nil {
		return fmt.Errorf("sqlite: acquire snapshot source conn: %w", err)
	}
	defer func() { _ = sconn.Close() }()
	err = sconn.Raw(func(driverConn any) error {
		// The SOURCE connection owns NewBackup; the live database is the
		// DESTINATION path (the reverse of backupFromConn).
		b, ok := driverConn.(interface {
			NewBackup(dstUri string) (*sqlite.Backup, error)
		})
		if !ok {
			return errsInternal("sqlite driver does not expose the online backup API")
		}
		bk, err := b.NewBackup(db.path)
		if err != nil {
			return fmt.Errorf("open restore destination: %w", err)
		}
		if _, err := bk.Step(-1); err != nil {
			_ = bk.Finish()
			return fmt.Errorf("restore step: %w", err)
		}
		if err := bk.Finish(); err != nil {
			return fmt.Errorf("restore finish: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("sqlite: restore from %s: %w", filepath.Base(abs), err)
	}
	return nil
}
