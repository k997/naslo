package sqlite

// Mutate/Read 事务面：单写入口（BEGIN IMMEDIATE 由 DSN 保证），无全局写
// 预算——SQLite busy_timeout 足够（docs/lessons/persistence.md §2/§8）。
// 事务内任何语句错误必须中止事务；错误分类优先驱动码，文本匹配只兜底。
//
// 各域包与 providers、integrations 包各自声明的两方法窄接口（ControlDB/
// DB/writeFace,方法集=本包 *DB 的 Mutate/Read,事务内裸查询面是 Querier）
// 是消费者侧惯用形(consumer-declared interface,与下方 Querier 的读侧
// 同构),故意不收敛为本包的共享写侧接口(naslo-ccg.c,2026-10-06):消费
// 方接口让每包只依赖自己需要的面,且类型名已被装配面引用(storage.ControlDB
// 的消费方 providers/fslocal、identity.ControlDB 的消费方 cmd/nasd)——
// 收敛会波及与持久化无关的装配与 Provider 包。新域包照既有形状自带一份。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"naslo/internal/errs"

	sqlite3 "modernc.org/sqlite/lib"
)

// Querier is the read-side database surface. *sql.DB and *sql.Tx both
// satisfy it, letting repositories run unchanged against either.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// errsInternal builds a typed INTERNAL error for package invariants that
// indicate a bug, an unusable driver or a broken storage path rather than a
// caller mistake.
func errsInternal(msg string) error {
	return errs.E(errs.CodeInternal, msg)
}

// Mutate runs fn inside one immediate write transaction. There is no global
// write budget or admission queue: SQLite's busy_timeout serializes writers,
// and write transactions contain only SQL — external I/O belongs outside
// (docs/lessons/persistence.md §2). When fn returns an error, or the commit
// is not reached, the transaction is rolled back; a transaction is never
// left open.
func (db *DB) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := db.write.BeginTx(ctx, nil)
	if err != nil {
		// A cancelled or expired PARENT context is the caller going away
		// (shutdown, request abort, test teardown) — surface the caller's
		// own error instead of the retryable busy class, so fallout cannot
		// masquerade as contention.
		if ctx.Err() != nil {
			return fmt.Errorf("sqlite: begin write tx: %w", ctx.Err())
		}
		return fmt.Errorf("sqlite: begin write tx: %w", mapWriteErr(err))
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := fn(tx); err != nil {
		// Errors that already carry a stable code pass through untouched —
		// their messages are client-visible text, never a transport signal.
		var me *errs.Error
		if errors.As(err, &me) {
			return fmt.Errorf("sqlite: write rolled back: %w", err)
		}
		if ctx.Err() != nil {
			return fmt.Errorf("sqlite: write rolled back: %w", ctx.Err())
		}
		return fmt.Errorf("sqlite: write rolled back: %w", mapWriteErr(err))
	}
	if err := tx.Commit(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("sqlite: commit write tx: %w", ctx.Err())
		}
		return fmt.Errorf("sqlite: commit write tx: %w", mapWriteErr(err))
	}
	committed = true
	return nil
}

// Read runs fn against the query-only read pool. Each statement sees its own
// WAL snapshot; fn must not write.
func (db *DB) Read(ctx context.Context, fn func(q Querier) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := fn(db.read); err != nil {
		return fmt.Errorf("sqlite: read: %w", err)
	}
	return nil
}

// Close releases both pools and the single-instance guard (naslo-89cn):
// releasing the guard's flock is what lets the next open (restart sequence)
// proceed. The DB is unusable afterwards.
func (db *DB) Close() error {
	return errors.Join(db.write.Close(), db.read.Close(), db.instance.release())
}

// writeClass is the failure class of one write-path error.
type writeClass int

const (
	classOther writeClass = iota
	classBusy
	classFull
	classIO
)

// resultCode is the decision surface of a driver failure: the SQLite result
// code. The driver's typed *sqlite.Error is the production instance; the
// classifier matches the interface shape so the code→class mapping is
// pinnable with deterministically injected codes — a genuine SQLITE_IOERR
// (EIO) is not portably reproducible in-process, and the mapping under
// decision is code-driven, never message-driven.
type resultCode interface{ Code() int }

// driverResultCode extracts the SQLite result code when the error chain
// carries a driver result code. The CODE is the decision surface; prose
// matching stays only as the fallback for errors that never carried one,
// never on top of it.
func driverResultCode(err error) (int, bool) {
	var rc resultCode
	if errors.As(err, &rc) {
		return rc.Code(), true
	}
	return 0, false
}

// writeErrClass classifies one write failure: the driver's typed result code
// first (the primary code of an extended result decides — e.g. every
// SQLITE_IOERR_* lands in the i/o class, naslo-p0vs), the message text only
// when no code exists.
func writeErrClass(err error) writeClass {
	if code, ok := driverResultCode(err); ok {
		switch code & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return classBusy
		case sqlite3.SQLITE_FULL:
			return classFull
		case sqlite3.SQLITE_IOERR:
			return classIO
		}
		return classOther
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "locked") || strings.Contains(msg, "busy"):
		return classBusy
	case strings.Contains(msg, "full") || strings.Contains(msg, "sqlite_full"):
		return classFull
	case strings.Contains(msg, "disk i/o error"):
		return classIO
	}
	return classOther
}

// mapWriteErr translates write-path failures that deserve an API class.
// SQLite busy/locked and storage exhaustion (SQLITE_FULL) surface as the
// typed SERVER_BUSY class (retry later; never fabricate an in-memory
// success). A disk-level i/o failure (SQLITE_IOERR, and every extended
// SQLITE_IOERR_*) is a deterministic fault, not contention: it gets its own
// message and the TERMINAL class via INTERNAL — the transaction is rolled
// back either way, so the outcome is a decided failure, and an automatic
// retry invite would pit a dead disk against the retry budget (纪律 6,
// NX-0424). Everything else passes through for callers to wrap.
func mapWriteErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errs.E(errs.CodeServerBusy, "database busy: write did not make progress in time")
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	switch writeErrClass(err) {
	case classBusy:
		return errs.E(errs.CodeServerBusy, "database busy: "+err.Error())
	case classFull:
		return errs.E(errs.CodeServerBusy, "database storage exhausted: "+err.Error())
	case classIO:
		return errsInternal("database i/o error: " + err.Error())
	}
	return err
}

// MapUnique maps SQLite UNIQUE-constraint failures to a typed API error and
// passes every other error through untouched. Uniqueness is detected via the
// driver's extended result code (CONSTRAINT_UNIQUE / CONSTRAINT_PRIMARYKEY),
// never by prose matching — a bare & 0xff mask would also catch CHECK and
// foreign-key violations.
func MapUnique(err error, msg string) error {
	if err == nil {
		return nil
	}
	if code, ok := driverResultCode(err); ok &&
		(code == sqlite3.SQLITE_CONSTRAINT_UNIQUE || code == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY) {
		return errs.E(errs.CodeAlreadyExists, msg)
	}
	return err
}
