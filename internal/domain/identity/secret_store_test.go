package identity

// 密封 blob 写路径与「明文永不入库」验收（naslo-ak4）：
//
//   - SealSecret/OpenSecret 走真实控制库（WAL 模式，sqlite.Open 保证）；
//   - 验收断言：写路径之后扫描 DB+WAL 文件字节——已知密文必须出现（写路径
//     真的落盘、扫描器读到真实字节），明文必须不出现；
//   - 阳性对照：在另一把真实 sqlite 库里故意插入一份明文副本，扫描器必须
//     找到它——证明扫描器对真实 DB/WAL 文件字节有效，而不是恒假阴性。
//
// 表来自真实迁移链：v004 按 secret_store.go 文件头的契约建 secret_blobs
// （契约兑现于 migrations/v004_operations.go），Bootstrap:true 开库即到位，
// 测试不再自建同形替身。

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// mustOpenControlDB bootstraps a fresh control database (WAL mode enforced
// by sqlite.Open, full migration chain incl. v004 secret_blobs) at an
// explicit path so the test can scan the raw files.
func mustOpenControlDB(t *testing.T, name string) (*sqlite.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	db, err := sqlite.Open(sqlite.Config{Path: path, Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

// assertDBFiles asserts over the DB and its WAL sidecar that every needle in
// want is present and every needle in refuse is absent, reading the raw file
// bytes.
func assertDBFiles(t *testing.T, dbPath string, want, refuse [][]byte) {
	t.Helper()
	paths := []string{dbPath, dbPath + "-wal"}
	var blob []byte
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue // an absent (fully checkpointed) WAL is fine
			}
			t.Fatalf("read %s: %v", p, err)
		}
		blob = append(blob, b...)
	}
	for _, n := range want {
		if !bytes.Contains(blob, n) {
			t.Fatalf("expected bytes not found in %v (scanner or write path broken)", paths)
		}
	}
	for _, n := range refuse {
		if bytes.Contains(blob, n) {
			t.Fatalf("forbidden bytes found in %v (plaintext leaked into the database)", paths)
		}
	}
}

// TestSealedSecretNeverPlaintextInDB is the acceptance test: the real write
// path lands the envelope in a WAL-mode control DB, and the DB+WAL bytes
// carry the known ciphertext but never the plaintext. A separate positive-
// control database receives a deliberately planted plaintext copy that the
// same scanner MUST find — proving the scanner is effective against real
// sqlite files rather than vacuously green.
func TestSealedSecretNeverPlaintextInDB(t *testing.T) {
	ctx := context.Background()
	const purpose = "smb-service-credential"
	plain := []byte("S3cr3t-Plaintext-42!")
	ref := ids.NewUID("sec-")

	db, dbPath := mustOpenControlDB(t, "secrets-control.db")
	mk := testMasterKey(t)

	rec, err := SealSecret(ctx, db, mk, ref, purpose, plain)
	if err != nil {
		t.Fatalf("seal secret: %v", err)
	}
	if rec.Version != 1 || rec.KeyGeneration != 1 {
		t.Fatalf("record = version %d generation %d, want 1/1", rec.Version, rec.KeyGeneration)
	}
	if rec.Envelope[0] != envelopeVersion || len(rec.Envelope) <= len(plain) {
		t.Fatalf("stored envelope is not the two-layer shape: tag=%d len=%d", rec.Envelope[0], len(rec.Envelope))
	}

	// The stored envelope still opens to the exact plaintext.
	if opened, err := OpenSecret(ctx, db, mk, ref, purpose); err != nil || !bytes.Equal(opened, plain) {
		t.Fatalf("round-trip: err=%v equal=%v", err, bytes.Equal(opened, plain))
	}
	// A different declared purpose refuses closed.
	if _, err := OpenSecret(ctx, db, mk, ref, "other-purpose"); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("open under wrong purpose err = %v, want SECRET_KEY_INVALID", err)
	}

	// THE ASSERTION: DB+WAL bytes carry the known ciphertext (positive
	// evidence the write landed and the scanner reads real bytes) and never
	// the plaintext.
	assertDBFiles(t, dbPath, [][]byte{rec.Envelope}, [][]byte{plain})

	// Re-seal bumps the version and the newest envelope is what the DB holds.
	rec2, err := SealSecret(ctx, db, mk, ref, purpose, []byte("second-material-99"))
	if err != nil {
		t.Fatalf("re-seal: %v", err)
	}
	if rec2.Version != 2 {
		t.Fatalf("re-seal version = %d, want 2", rec2.Version)
	}
	if opened, err := OpenSecret(ctx, db, mk, ref, purpose); err != nil || !bytes.Equal(opened, []byte("second-material-99")) {
		t.Fatalf("round-trip after re-seal: err=%v equal=%v", err, bytes.Equal(opened, []byte("second-material-99")))
	}
	assertDBFiles(t, dbPath, [][]byte{rec2.Envelope}, [][]byte{plain})

	// Positive control (separate database): plant a plaintext copy through a
	// real write and require the same scanner to FIND it — a scanner that
	// reported "clean" here would be broken, so its clean verdict above is
	// meaningful.
	cdb, cdbPath := mustOpenControlDB(t, "leak-control.db")
	if err := cdb.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO secret_blobs (secret_uid, purpose, version, key_generation, envelope, updated_at)
			 VALUES (?, ?, 1, 1, ?, ?)`, ref, purpose, plain, jsonx.FormatTime(rec.UpdatedAt))
		return err
	}); err != nil {
		t.Fatalf("plant plaintext copy: %v", err)
	}
	ctlBlob := &bytes.Buffer{}
	for _, p := range []string{cdbPath, cdbPath + "-wal"} {
		b, err := os.ReadFile(p)
		if err != nil && !os.IsNotExist(err) {
			t.Fatalf("read %s: %v", p, err)
		}
		ctlBlob.Write(b)
	}
	if !bytes.Contains(ctlBlob.Bytes(), plain) {
		t.Fatal("positive control failed: the planted plaintext copy was not found in the DB+WAL bytes; the scanner is ineffective and the clean verdict above is void")
	}
}

// TestSealSecretWritePath: 版本推进、按 ref 独立、未知 ref NOT_FOUND、代次
// 不匹配拒绝（轮换未做）、schema 边界。
func TestSealSecretWritePath(t *testing.T) {
	ctx := context.Background()
	db, _ := mustOpenControlDB(t, "write-path.db")
	mk := testMasterKey(t)
	const purpose = "test-purpose"

	refA := ids.NewUID("sec-")
	refB := ids.NewUID("sec-")

	a1, err := SealSecret(ctx, db, mk, refA, purpose, []byte("material-a1"))
	if err != nil {
		t.Fatalf("seal a1: %v", err)
	}
	if _, err := SealSecret(ctx, db, mk, refA, purpose, []byte("material-a2")); err != nil {
		t.Fatalf("seal a2: %v", err)
	}
	b1, err := SealSecret(ctx, db, mk, refB, purpose, []byte("material-b1"))
	if err != nil {
		t.Fatalf("seal b1: %v", err)
	}
	if b1.Version != 1 {
		t.Fatalf("independent ref starts at version %d, want 1", b1.Version)
	}
	// The newest stored material is what OpenSecret serves.
	if opened, err := OpenSecret(ctx, db, mk, refA, purpose); err != nil || !bytes.Equal(opened, []byte("material-a2")) {
		t.Fatalf("open after re-seal: err=%v equal=%v", err, bytes.Equal(opened, []byte("material-a2")))
	}
	// The stale v1 envelope refuses under the row's new version binding —
	// versions are pinned into the AD, so a stale copy never replays as the
	// current version.
	if _, err := mk.Open(a1.Envelope, refA, 2, purpose); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("stale envelope under version 2 binding err = %v, want SECRET_KEY_INVALID", err)
	}

	// Unknown ref is NOT_FOUND.
	if _, err := OpenSecret(ctx, db, mk, "sec-missing000000000000000", purpose); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown ref err = %v, want NOT_FOUND", err)
	}

	// Generation mismatch refuses (rotation deliberately unimplemented):
	// fake a row wrapped under generation 2.
	refC := ids.NewUID("sec-")
	if _, err := SealSecret(ctx, db, mk, refC, purpose, []byte("material-c")); err != nil {
		t.Fatal(err)
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE secret_blobs SET key_generation = 2 WHERE secret_uid = ?`, refC)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_, err = OpenSecret(ctx, db, mk, refC, purpose)
	if !errs.Is(err, CodeSecretKeyInvalid) || !strings.Contains(err.Error(), "rotation is not implemented") {
		t.Fatalf("generation mismatch err = %v, want SECRET_KEY_INVALID naming unimplemented rotation", err)
	}

	// Schema boundaries.
	if _, err := SealSecret(ctx, db, mk, "", purpose, []byte("x")); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty ref err = %v, want SCHEMA_INVALID", err)
	}
	if _, err := SealSecret(ctx, db, mk, refA, "", []byte("x")); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty purpose err = %v, want SCHEMA_INVALID", err)
	}
	if _, err := SealSecret(ctx, db, mk, refA, purpose, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty material err = %v, want SCHEMA_INVALID", err)
	}
	if _, err := SealSecret(ctx, db, mk, refA, purpose, make([]byte, 64<<10+1)); !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("oversized material err = %v, want PAYLOAD_TOO_LARGE", err)
	}
	if _, err := OpenSecret(ctx, db, mk, "", purpose); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("open with empty ref err = %v, want SCHEMA_INVALID", err)
	}
}
