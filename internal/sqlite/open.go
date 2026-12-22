package sqlite

// Open 负责打开控制数据库：库存在性分类先于打开（开库会建库）、单实例
// 护栏（naslo-89cn，见 instancelock.go）、双池（写 1 + 读 query_only）、
// PRAGMA 打开后复读拒绝降级。纪律见 docs/lessons/persistence.md §1。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
)

// DefaultBusyTimeout is the per-connection SQLite busy timeout used when
// Config.BusyTimeout is unset. It covers lock waits inside SQLite; there is
// no Go-side write budget on top of it.
const DefaultBusyTimeout = 2 * time.Second

// ReadPoolSize is the fixed read pool size: query-only connections that
// never see in-flight writes outside WAL snapshots.
const ReadPoolSize = 4

// Config controls Open.
type Config struct {
	// Path is the control database file. The containing directory must
	// exist; it is never created implicitly.
	Path string
	// Bootstrap permits creating a fresh database and schema. Without it a
	// missing or schema-less database is a typed RECOVERY_REQUIRED refusal:
	// an installed system must never silently boot on an empty database.
	Bootstrap bool
	// BusyTimeout is the SQLite busy_timeout per connection; zero uses
	// DefaultBusyTimeout.
	BusyTimeout time.Duration
	// Role is the assembly role this process claims the database for
	// (naslo-816pl): contentd claims core, nas-manager claims manager.
	// Zero means "roleless tool open" — read-only/offline faces and test
	// fixtures never claim ownership and never rewrite the recorded word.
	// The claim runs after the migration chain, so an old database gets
	// the word from the process that owns it (never from a content guess);
	// a database already claimed by the other role is a typed
	// RECOVERY_REQUIRED refusal.
	Role Role
}

// DB is an opened control database: one writer connection plus a query-only
// read pool. Single-writer is guaranteed by the pool shape, not by
// convention.
type DB struct {
	write *sql.DB
	read  *sql.DB
	// instance is the single-instance guard (naslo-89cn): the exclusive
	// flock on <db>.instance.lock, held from Open to Close. It is what makes
	// "one control database, one holder" true across processes.
	instance *instanceLock
	// path is the absolute control database file path (as opened); the
	// maintenance surface uses it to observe the WAL sidecar file. It is
	// never part of the request path.
	path string
}

// CodeRecoveryRequired extends the wire error vocabulary: a database-side
// recovery condition (missing/foreign/newer/interrupted schema, degraded
// durability, foreign key violations left by a migration) that stops startup
// instead of degrading silently.
const CodeRecoveryRequired errs.Code = "RECOVERY_REQUIRED"

func init() {
	errs.Declare(CodeRecoveryRequired)
	errs.Define(CodeRecoveryRequired, 503, errs.Blocked)
}

// recoveryRequired builds the typed refusal for every "this database cannot
// be used as-is" condition.
func recoveryRequired(msg string, details ...string) error {
	return errs.E(CodeRecoveryRequired, msg, details...)
}

// Open verifies the database file, takes the single-instance guard, opens
// and checks the write pool, applies pending migrations and finally opens
// the read pool. It never creates the database file unless cfg.Bootstrap is
// set; a missing file without bootstrap is a typed RECOVERY_REQUIRED error
// and leaves the filesystem untouched. A second open on the same database
// file — from another process or a second handle in this one — is a typed
// INSTANCE_HELD refusal (naslo-89cn).
func Open(cfg Config) (*DB, error) {
	if cfg.Path == "" {
		return nil, errs.E(errs.CodeInternal, "sqlite: database path is empty")
	}
	// 装配角色词是闭词表:词表外的角色是装配 bug,开库/建文件之前拒绝。
	if err := validateRole(cfg.Role); err != nil {
		return nil, err
	}
	busy := cfg.BusyTimeout
	if busy <= 0 {
		busy = DefaultBusyTimeout
	}

	// Existence classification precedes Open: opening creates the file, so
	// the missing case must be decided from stat alone (absent + explicit
	// first-install declaration → create; absent without it → refuse).
	_, err := os.Stat(cfg.Path)
	switch {
	case err == nil:
		// exists → open
	case errors.Is(err, fs.ErrNotExist):
		if !cfg.Bootstrap {
			return nil, recoveryRequired(
				"control database does not exist; bootstrap required",
				"path", cfg.Path)
		}
	default:
		return nil, fmt.Errorf("sqlite: stat %s: %w", cfg.Path, err)
	}

	// 单实例护栏(naslo-89cn + naslo-tnh5)先于连接池:库文件同目录的
	// <db>.instance.lock 上取排他 flock,拿不到即 typed 拒绝(第二个控制
	// 面进程/句柄不得打开同一控制库);基路径先经 EvalSymlinks(父目录)
	// 规范化,目录级符号链接别名显式落同一锁文件;库文件已在场时另在库
	// 主 inode 上取第二 flock,挡文件级别名(hardlink/单文件 bind-mount)
	// 双开。排在存在性分类之后,保持「缺库拒绝零触碰」的既有承诺。
	lockPath := canonicalDatabasePath(cfg.Path)
	guard, err := acquireInstanceLock(lockPath)
	if err != nil {
		return nil, err
	}
	var writeDB, readDB *sql.DB
	fail := func(closeWrite, closeRead bool, err error) (*DB, error) {
		if closeWrite {
			_ = writeDB.Close()
		}
		if closeRead {
			_ = readDB.Close()
		}
		_ = guard.release()
		return nil, err
	}

	writeDB, err = sql.Open("sqlite", fileDSN(cfg.Path, busy, true))
	if err != nil {
		return fail(false, false, fmt.Errorf("sqlite: open write pool: %w", err))
	}
	writeDB.SetMaxOpenConns(1)
	ctx := context.Background()
	if err := writeDB.PingContext(ctx); err != nil {
		return fail(true, false, fmt.Errorf("sqlite: ping write pool: %w", err))
	}
	// bootstrap 建库形状:库文件此刻才存在,补取库主 inode 上的文件级
	// 别名护栏(已持有时幂等;写观察——Ping 建出文件后立刻锚定身份)。
	if err := guard.lockDatabaseFile(lockPath); err != nil {
		return fail(true, false, err)
	}
	if err := verifyWriteDurabilityPragmas(ctx, writeDB, cfg.Path); err != nil {
		return fail(true, false, err)
	}

	if err := migrate(ctx, writeDB, cfg); err != nil {
		return fail(true, false, err)
	}
	if err := claimDatabaseRole(ctx, writeDB, cfg.Role, cfg.Path); err != nil {
		return fail(true, false, err)
	}

	readDB, err = sql.Open("sqlite", fileDSN(cfg.Path, busy, false))
	if err != nil {
		return fail(true, false, fmt.Errorf("sqlite: open read pool: %w", err))
	}
	readDB.SetMaxOpenConns(ReadPoolSize)
	if err := readDB.PingContext(ctx); err != nil {
		return fail(true, true, fmt.Errorf("sqlite: ping read pool: %w", err))
	}

	return &DB{write: writeDB, read: readDB, instance: guard, path: lockPath}, nil
}

// fileDSN builds the driver DSN. The write pool takes BEGIN IMMEDIATE via
// _txlock, WAL and synchronous FULL; the read pool is query-only. Both
// enforce foreign keys and a busy timeout. The path is made absolute and
// URI-encoded via url.URL so relative paths and paths with spaces or URI
// metacharacters survive.
func fileDSN(path string, busy time.Duration, writer bool) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	q := url.Values{}
	if writer {
		q.Add("_txlock", "immediate")
	}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busy.Milliseconds()))
	if writer {
		q.Add("_pragma", "journal_mode(WAL)")
		q.Add("_pragma", "synchronous(FULL)")
	} else {
		q.Add("_pragma", "query_only(true)")
	}
	q.Add("_pragma", "foreign_keys(1)")
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Clean(path)), RawQuery: q.Encode()}
	return u.String()
}

// pragmaString reads a single string-valued pragma from the pool.
func pragmaString(ctx context.Context, db *sql.DB, name string) (string, error) {
	var v string
	if err := db.QueryRowContext(ctx, "PRAGMA "+name).Scan(&v); err != nil {
		return "", err
	}
	return v, nil
}

// verifyWriteDurabilityPragmas re-reads the durability-critical pragmas
// from the live write pool and refuses a writer unless both took effect:
// journal_mode is persistent and a filesystem may not support WAL;
// synchronous is per-connection, so the re-read is what proves the DSN
// `_pragma` actually reached this pool's connection. The write pool is
// MaxOpenConns(1), so one read observes exactly the connection every Mutate
// will use.
func verifyWriteDurabilityPragmas(ctx context.Context, writeDB *sql.DB, path string) error {
	jm, err := pragmaString(ctx, writeDB, "journal_mode")
	if err != nil {
		return fmt.Errorf("sqlite: read journal_mode: %w", err)
	}
	if !strings.EqualFold(jm, "wal") {
		return recoveryRequired(
			fmt.Sprintf("journal_mode is %q, not wal; refusing to enable writes", jm),
			"path", path)
	}
	var sync int64
	if err := writeDB.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&sync); err != nil {
		return fmt.Errorf("sqlite: read synchronous: %w", err)
	}
	// SQLite synchronous values: 0=OFF, 1=NORMAL, 2=FULL (3=EXTRA). The
	// durability contract names FULL; the DSN requests FULL, so anything
	// else means the pragma did not land on this connection.
	if sync != 2 {
		return recoveryRequired(
			fmt.Sprintf("synchronous is %d, not FULL(2); refusing to enable writes", sync),
			"path", path)
	}
	return nil
}
