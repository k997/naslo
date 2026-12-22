package sqlite

// Open/Mutate/Backup 的验收测试：durability pragma 复读正负例、存在性
// 三态与降级拒绝、单写归因、UNIQUE 驱动码分类、写路径 IOERR/FULL 分家
// (naslo-p0vs)、backup 完整性。

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"

	sqlite3 "modernc.org/sqlite/lib"
)

// mustOpen opens a fresh bootstrap database in dir and registers cleanup.
func mustOpen(t *testing.T, cfg Config) *DB {
	t.Helper()
	db, err := Open(cfg)
	if err != nil {
		t.Fatalf("Open(%s): %v", cfg.Path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// mustOpenFresh bootstraps a new database at a unique path in dir.
func mustOpenFresh(t *testing.T, dir string) *DB {
	t.Helper()
	return mustOpen(t, Config{Path: filepath.Join(dir, "control-"+t.Name()+".db"), Bootstrap: true})
}

// TestExistenceThreeStates pins the NX-0590 classification: a missing
// database without bootstrap is refused with the filesystem untouched;
// missing with bootstrap creates; existing opens.
func TestExistenceThreeStates(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent.db")

	// 1. missing + no bootstrap → typed refusal, nothing created.
	_, err := Open(Config{Path: missing})
	if !errs.Is(err, CodeRecoveryRequired) {
		t.Fatalf("missing without bootstrap: err = %v, want RECOVERY_REQUIRED", err)
	}
	if _, serr := os.Stat(missing); !os.IsNotExist(serr) {
		t.Fatal("refused open must not create the database file")
	}

	// 2. missing + bootstrap → created with schema.
	db := mustOpen(t, Config{Path: missing, Bootstrap: true})
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TABLE t (v TEXT)")
		return err
	}); err != nil {
		t.Fatalf("bootstrap mutate: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// 3. exists → opens without bootstrap.
	db2 := mustOpen(t, Config{Path: missing})
	if err := db2.Read(context.Background(), func(q Querier) error {
		var n int
		return q.QueryRowContext(context.Background(), "SELECT count(*) FROM t").Scan(&n)
	}); err != nil {
		t.Fatalf("existing database must open: %v", err)
	}
}

// TestForeignDatabaseRefused: an existing SQLite file without nas_meta is a
// foreign or corrupt database — never silently re-bootstrapped.
func TestForeignDatabaseRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "foreign.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("CREATE TABLE other (x)"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	_, oerr := Open(Config{Path: path, Bootstrap: true})
	if !errs.Is(oerr, CodeRecoveryRequired) {
		t.Fatalf("foreign database: err = %v, want RECOVERY_REQUIRED", oerr)
	}
}

// TestSchemaNewerThanBinaryRefused pins the downgrade refusal: a database
// written by a newer binary must not be opened (and implicitly downgraded)
// by an older one.
func TestSchemaNewerThanBinaryRefused(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenFresh(t, dir)
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE nas_meta SET schema_version = schema_version + 1000 WHERE singleton = 1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, oerr := Open(Config{Path: db.path})
	if !errs.Is(oerr, CodeRecoveryRequired) || !strings.Contains(oerr.Error(), "newer") {
		t.Fatalf("newer schema: err = %v, want RECOVERY_REQUIRED naming the downgrade", oerr)
	}
}

// TestOpenVerifiesDurabilityPragmasAtRuntime: Open already gated on the
// re-read; record the observed values on the write connection as positive
// evidence.
func TestOpenVerifiesDurabilityPragmasAtRuntime(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	var sync int64
	if err := db.write.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&sync); err != nil {
		t.Fatalf("read synchronous on write pool: %v", err)
	}
	if sync != 2 {
		t.Fatalf("write pool synchronous = %d, want FULL(2)", sync)
	}
	jm, err := pragmaString(ctx, db.write, "journal_mode")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(jm, "wal") {
		t.Fatalf("journal_mode = %q, want wal", jm)
	}
	// The read pool is query-only: writes through it must fail.
	rerr := db.Read(ctx, func(q Querier) error {
		rows, err := q.QueryContext(ctx, "CREATE TABLE nope (x)")
		if err != nil {
			return err
		}
		return rows.Close()
	})
	if rerr == nil {
		t.Fatal("read pool accepted a write; query_only did not land")
	}
}

// TestDegradedSynchronousLosesTheWriter: a write connection whose
// synchronous pragma is degraded loses the writer via a typed refusal — the
// re-read observes the connection's real value instead of trusting the DSN
// string, so a driver/filesystem that silently drops the pragma cannot carry
// the durability contract.
func TestDegradedSynchronousLosesTheWriter(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	// Degrade the single write connection after Open (per-connection pragma,
	// so this is exactly the connection every Mutate uses).
	if _, err := db.write.ExecContext(ctx, "PRAGMA synchronous=NORMAL"); err != nil {
		t.Fatalf("degrade synchronous: %v", err)
	}
	err := verifyWriteDurabilityPragmas(ctx, db.write, db.path)
	if !errs.Is(err, CodeRecoveryRequired) {
		t.Fatalf("verify after synchronous=NORMAL: err = %v, want RECOVERY_REQUIRED", err)
	}
	if !strings.Contains(err.Error(), "synchronous") {
		t.Fatalf("refusal does not name synchronous: %v", err)
	}

	// journal_mode is still healthy on the same connection: the refusal is
	// specifically about the degraded synchronous pragma.
	jm, err := pragmaString(ctx, db.write, "journal_mode")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(jm, "wal") {
		t.Fatalf("journal_mode = %q, want wal (the invalidation must be synchronous-only)", jm)
	}
}

// TestMutateCommitRollbackAndAttribution: commits are visible, fn errors roll
// back, and caller cancellation surfaces as the caller's error — never as a
// fabricated busy classification.
func TestMutateCommitRollbackAndAttribution(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TABLE kv (k TEXT PRIMARY KEY, v TEXT)")
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Committed write is visible through the read pool.
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO kv (k, v) VALUES ('a', '1')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT count(*) FROM kv WHERE k = 'a'").Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("committed row visible: n=%d err=%v", n, err)
	}

	// fn error rolls the transaction back.
	ferr := errors.New("business rule failed")
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO kv (k, v) VALUES ('b', '2')"); err != nil {
			return err
		}
		return ferr
	}); err == nil || !errors.Is(err, ferr) {
		t.Fatalf("fn error must surface: %v", err)
	}
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT count(*) FROM kv WHERE k = 'b'").Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("rolled-back row must not persist: n=%d err=%v", n, err)
	}

	// Cancelled parent context: the caller's error, not SERVER_BUSY.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	err := db.Mutate(cancelled, func(tx *sql.Tx) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled begin: err = %v, want context.Canceled", err)
	}
	if errs.Is(err, errs.CodeServerBusy) {
		t.Fatal("caller cancellation must not be classified as busy")
	}
}

// TestMutateBusyMapsToServerBusy: a write lock held by another connection
// past the busy timeout surfaces as the typed SERVER_BUSY class.
func TestMutateBusyMapsToServerBusy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "busy.db")
	db := mustOpen(t, Config{Path: path, Bootstrap: true, BusyTimeout: 50 * time.Millisecond})
	ctx := context.Background()
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TABLE t (v TEXT)")
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Hold the write lock from an independent connection.
	holder, err := sql.Open("sqlite", fileDSN(path, time.Second, true))
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	hctx, hcancel := context.WithTimeout(ctx, 5*time.Second)
	defer hcancel()
	htx, err := holder.BeginTx(hctx, nil)
	if err != nil {
		t.Fatalf("holder begin: %v", err)
	}
	defer func() { _ = htx.Rollback() }()
	if _, err := htx.Exec("INSERT INTO t (v) VALUES ('holder')"); err != nil {
		t.Fatal(err)
	}

	merr := db.Mutate(ctx, func(tx *sql.Tx) error { return nil })
	if !errs.Is(merr, errs.CodeServerBusy) {
		t.Fatalf("contended write: err = %v, want SERVER_BUSY", merr)
	}
}

// TestMapUniqueUsesDriverCode: a UNIQUE violation maps to ALREADY_EXISTS
// while a CHECK violation passes through unclassified.
func TestMapUniqueUsesDriverCode(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TABLE u (a TEXT UNIQUE, b INT CHECK (b > 0))")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO u (a, b) VALUES ('x', 1)"); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO u (a, b) VALUES ('x', 1)"); err != nil {
			return MapUnique(err, "duplicate a")
		}
		return nil
	}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("unique violation: err = %v, want ALREADY_EXISTS", err)
	}
	cerr := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO u (a, b) VALUES ('y', -1)")
		if err != nil {
			return MapUnique(err, "duplicate a")
		}
		return nil
	})
	if errs.Is(cerr, errs.CodeAlreadyExists) {
		t.Fatal("CHECK violation must not be classified as ALREADY_EXISTS")
	}
	if cerr == nil {
		t.Fatal("CHECK violation must surface as an error")
	}
}

// TestBackupIntegrity: the online backup produces a self-contained database
// that opens on its own, passes integrity_check and carries the committed
// rows.
func TestBackupIntegrity(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenFresh(t, dir)
	ctx := context.Background()
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("CREATE TABLE rows (v INTEGER)"); err != nil {
			return err
		}
		for i := 0; i < 100; i++ {
			if _, err := tx.Exec("INSERT INTO rows (v) VALUES (?)", i); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(dir, "backup", "snapshot.db")
	if err := db.Backup(ctx, target); err != nil {
		t.Fatalf("Backup: %v", err)
	}

	// The snapshot opens independently and checks out.
	restored, err := Open(Config{Path: target})
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	defer restored.Close()
	var check string
	if err := restored.read.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Fatalf("integrity_check = %q err=%v, want ok", check, err)
	}
	var n int
	if err := restored.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT count(*) FROM rows").Scan(&n)
	}); err != nil || n != 100 {
		t.Fatalf("snapshot rows = %d err=%v, want 100", n, err)
	}

	// A repeated backup replaces the previous target cleanly.
	if err := db.Backup(ctx, target); err != nil {
		t.Fatalf("repeated Backup: %v", err)
	}
	if info, err := os.Stat(target); err != nil || info.Size() == 0 {
		t.Fatalf("re-backed-up file missing or empty: %v", err)
	}
}

// TestCheckpointPassive: a passive checkpoint succeeds alongside live
// readers and the database stays consistent.
func TestCheckpointPassive(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TABLE t (v TEXT)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	res, err := db.Checkpoint(ctx)
	if err != nil {
		t.Fatalf("Checkpoint: %v", err)
	}
	// Uncontended PASSIVE: no reader blocks the run, and every WAL frame is
	// copied back (busy=0, checkpointed==log). busy=false is the caller's
	// only honest "the checkpoint completed" signal (naslo-c0vev).
	if res.Busy {
		t.Fatalf("uncontended checkpoint reported busy: %+v", res)
	}
	if res.LogPages <= 0 {
		t.Fatalf("checkpoint observed an empty WAL after a write: %+v", res)
	}
	if res.Checkpointed != res.LogPages {
		t.Fatalf("uncontended checkpoint left frames behind: %+v, want checkpointed==log", res)
	}
}

// TestCheckpointBlockedByReaderReportsBusy(naslo-c0vev):a reader holding an
// OLDER snapshot keeps the PASSIVE checkpoint from completing — the run is
// still not an error (PASSIVE never waits), but the busy flag must surface
// verbatim so the caller can tell "checkpointed" from "blocked". Determinism:
// the reader's snapshot is pinned with an explicit read transaction BEFORE
// the second write appends frames beyond it.
func TestCheckpointBlockedByReaderReportsBusy(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TABLE t (v TEXT)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// First checkpoint empties the WAL: the reader below pins a snapshot
	// AFTER every existing frame.
	if res, err := db.Checkpoint(ctx); err != nil || res.Busy {
		t.Fatalf("pre-reader checkpoint: res=%+v err=%v", res, err)
	}

	// The long-lived reader: its snapshot predates the frames the second
	// write appends. Check out a dedicated read connection so the pinned
	// snapshot survives the Checkpoint call.
	rconn, err := db.read.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rconn.Close() }()
	rtx, err := rconn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rtx.Rollback() }()
	if _, err := rtx.ExecContext(ctx, "SELECT count(*) FROM t"); err != nil {
		t.Fatal(err)
	}

	// Frames beyond the reader's snapshot: unbackfillable while it lives.
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO t (v) VALUES ('beyond-the-snapshot')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	res, err := db.Checkpoint(ctx)
	if err != nil {
		t.Fatalf("blocked checkpoint: %v", err)
	}
	// Observed engine fact (2026-11-18, modernc.org/sqlite): PASSIVE does
	// NOT set busy for reader blocks — busy stays 0 while the frame stays
	// unbackfilled. The blocked/complete distinction therefore rides
	// Checkpointed < LogPages; Busy is pinned verbatim (false here) to catch
	// any silent reinterpretation of the column.
	if res.Busy {
		t.Fatalf("PASSIVE reported busy for a reader block: %+v (observed engine behavior is busy=0)", res)
	}
	if res.Checkpointed >= res.LogPages {
		t.Fatalf("reader-blocked checkpoint claims every frame was copied: %+v", res)
	}
}

// TestQuerierShape: *sql.DB and *sql.Tx both satisfy the read surface, so
// repositories run unchanged against either.
func TestQuerierShape(t *testing.T) {
	var _ Querier = (*sql.DB)(nil)
	var _ Querier = (*sql.Tx)(nil)
	var _ Querier = (Querier)(nil)
	_ = time.Second
}

// TestBackupRetargetRemovesStaleSidecars:换代备份必须清掉同路径的旧
// -wal/-shm——残留 sidecar 会配对新主文件毒化打开或供出陈旧页
// (2026-10-05 审查裁决;注释承诺的防护此前并未实现)。
func TestBackupRetargetRemovesStaleSidecars(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenFresh(t, dir)
	ctx := context.Background()
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TABLE rows (v INTEGER)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "snapshot.db")
	if err := db.Backup(ctx, target); err != nil {
		t.Fatalf("first Backup: %v", err)
	}
	// 模拟一次读写打开留下的 sidecar(OpenReadOnlyFile 不带 immutable
	// 的形态)。
	for _, side := range []string{target + "-wal", target + "-shm"} {
		if err := os.WriteFile(side, []byte("stale sidecar bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Backup(ctx, target); err != nil {
		t.Fatalf("retarget Backup: %v", err)
	}
	for _, side := range []string{target + "-wal", target + "-shm"} {
		if _, err := os.Stat(side); !os.IsNotExist(err) {
			t.Fatalf("stale sidecar %s survived the retarget (stat err = %v)", side, err)
		}
	}
	restored, err := Open(Config{Path: target})
	if err != nil {
		t.Fatalf("open retargeted snapshot: %v", err)
	}
	defer restored.Close()
	var check string
	if err := restored.read.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Fatalf("integrity_check = %q err=%v, want ok", check, err)
	}
}

// injectedResultError carries a bare SQLite result code the way the driver's
// typed *sqlite.Error does (Code() is the classifier's decision surface).
// Deterministic injection stands in for the real thing: a genuine
// SQLITE_IOERR/EIO is not portably reproducible in-process, and the mapping
// under test is code-driven, not message-driven.
type injectedResultError struct {
	code int
	msg  string
}

func (e *injectedResultError) Error() string { return e.msg }
func (e *injectedResultError) Code() int     { return e.code }

// TestMapWriteErrIOERRSplitFromFull pins naslo-p0vs: a disk-level I/O failure
// (SQLITE_IOERR, and every extended SQLITE_IOERR_*) is a deterministic fault,
// not contention — its own message (never "storage exhausted") and a
// non-RETRY class (TERMINAL via INTERNAL). SQLITE_FULL keeps the
// storage-exhausted SERVER_BUSY/RETRY_READ contract; SQLITE_BUSY is
// unchanged.
func TestMapWriteErrIOERRSplitFromFull(t *testing.T) {
	mapped := mapWriteErr(&injectedResultError{code: sqlite3.SQLITE_IOERR, msg: "disk I/O error (10)"})
	var io *errs.Error
	if !errors.As(mapped, &io) {
		t.Fatalf("IOERR mapped to untyped error: %v", mapped)
	}
	if strings.Contains(io.Message, "exhausted") {
		t.Fatalf("IOERR message masquerades as storage exhaustion: %q", io.Message)
	}
	if io.Code.RetryClass() == errs.RetryRead {
		t.Fatalf("IOERR classed RETRY: %s — a deterministic disk fault must not invite automatic retry", io.Code.RetryClass())
	}
	if io.Code.RetryClass() != errs.Terminal {
		t.Fatalf("IOERR class = %s, want TERMINAL", io.Code.RetryClass())
	}
	if !strings.Contains(io.Message, "i/o error") {
		t.Fatalf("IOERR message %q does not name the i/o failure", io.Message)
	}

	// Extended codes (the & 0xff primary decides): SQLITE_IOERR_WRITE.
	extended := mapWriteErr(&injectedResultError{code: sqlite3.SQLITE_IOERR | (3 << 8), msg: "write failed (515)"})
	var ex *errs.Error
	if !errors.As(extended, &ex) || strings.Contains(ex.Message, "exhausted") || ex.Code.RetryClass() == errs.RetryRead {
		t.Fatalf("extended IOERR mapped to %v", extended)
	}

	// FULL keeps its contract: storage exhausted + SERVER_BUSY + RETRY_READ.
	full := mapWriteErr(&injectedResultError{code: sqlite3.SQLITE_FULL, msg: "database or disk is full (13)"})
	var fe *errs.Error
	if !errors.As(full, &fe) || fe.Code != errs.CodeServerBusy || fe.Code.RetryClass() != errs.RetryRead ||
		!strings.Contains(fe.Message, "storage exhausted") {
		t.Fatalf("FULL mapping changed: %v", full)
	}

	// BUSY unchanged.
	busy := mapWriteErr(&injectedResultError{code: sqlite3.SQLITE_BUSY, msg: "database is locked (5)"})
	var be *errs.Error
	if !errors.As(busy, &be) || be.Code != errs.CodeServerBusy {
		t.Fatalf("BUSY mapping changed: %v", busy)
	}
}

// TestMutateSurfacesIOERRAsTerminal drives the split through the full Mutate
// path: the failing statement rolls the transaction back and the surfaced
// error is INTERNAL (terminal), not SERVER_BUSY — an i/o-dead write path must
// not read as contention or as a full disk.
func TestMutateSurfacesIOERRAsTerminal(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		return &injectedResultError{code: sqlite3.SQLITE_IOERR, msg: "disk I/O error (10)"}
	})
	if err == nil {
		t.Fatal("Mutate swallowed the injected IOERR")
	}
	if errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("IOERR surfaced as SERVER_BUSY: %v", err)
	}
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("IOERR did not surface as INTERNAL: %v", err)
	}
	if errs.E(errs.CodeInternal, "").Code.RetryClass() != errs.Terminal {
		t.Fatal("INTERNAL is no longer terminal — classification vocabulary moved")
	}
	if strings.Contains(err.Error(), "exhausted") {
		t.Fatalf("IOERR message masquerades as storage exhaustion: %v", err)
	}
}
