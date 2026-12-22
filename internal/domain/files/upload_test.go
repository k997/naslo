//go:build linux

package files

// upload_test.go — 传输会话生命周期钉测(naslo-d9x.4,任务 §1–§5):
// 真临时目录 + 克隆控制库(fixture_test.go 基线克隆)。
//
// 任务条款 → 测试映射:
//   §2 分块写幂等链      → TestUploadDuplicateChunkSameDigestIsNoOp /
//                            TestUploadSameOffsetDifferentDigestConflicts
//   §3 续传按服务端 frontier → TestUploadFrontierIsServerAuthority
//   §4 staging 原子发布    → TestUploadLifecycleCommitsWithDigest /
//                            TestIO001PublishWindowCrashSurfacesCommitUncertain
//   §5 配额预留同事务      → TestUploadQuotaReserveConsumeRelease /
//                            TestUploadOverCapacityQuotaRefused
//   IO-001 契约族         → upload_io001_test.go
//   跨 FS 名称竞争         → upload_crossfs_test.go

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

type uploadFixture struct {
	t       *testing.T
	svc     *UploadService
	db      *sqlite.DB
	root    string
	staging string
}

func newUploadFixture(t *testing.T) *uploadFixture {
	t.Helper()
	return newUploadFixtureCfg(t, UploadConfig{})
}

func newUploadFixtureCfg(t *testing.T, cfg UploadConfig) *uploadFixture {
	t.Helper()
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	if cfg.Roots == nil {
		cfg.Roots = mapRootResolver{testRootID: root}
	}
	if cfg.Authorizer == nil {
		cfg.Authorizer = allowAllAuthorizer{}
	}
	svc, err := NewUploadServiceOn(db, cfg)
	if err != nil {
		t.Fatalf("NewUploadServiceOn: %v", err)
	}
	if roots, ok := cfg.Roots.(mapRootResolver); ok {
		if configured := roots[testRootID]; configured != "" {
			root = configured
		}
	}
	return &uploadFixture{t: t, svc: svc, db: db, root: root, staging: filepath.Join(root, stagingNamespace)}
}

func sha256hexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// create opens a session and materializes the destination's parent
// directory in the view root: the publish leg requires a reachable parent
// (same convention as the file pipeline — executor.go refuses
// "destination parent directory is not reachable"; directory creation is
// the files service's job, not the transfer face's).
func (f *uploadFixture) create(t *testing.T, principal, path string, content []byte) UploadSession {
	f.t.Helper()
	if dir := filepath.Dir(filepath.FromSlash(path)); dir != "." {
		if err := os.MkdirAll(filepath.Join(f.root, dir), 0o700); err != nil {
			f.t.Fatalf("mkdir destination parent: %v", err)
		}
	}
	u, err := f.svc.Create(context.Background(), CreateUploadRequest{
		Principal: principal, RootID: testRootID, Path: path, TotalSize: int64(len(content)),
		Digest: sha256hexBytes(content),
	})
	if err != nil {
		f.t.Fatalf("Create(%s): %v", path, err)
	}
	return u
}

// sendChunk submits one chunk and fails the test on refusal.
func (f *uploadFixture) sendChunk(t *testing.T, principal, uid string, offset int64, body []byte) ChunkResult {
	f.t.Helper()
	res, err := f.svc.Chunk(context.Background(), ChunkRequest{
		Principal: principal, UID: uid, Offset: offset,
		Digest: sha256hexBytes(body), Body: body,
	})
	if err != nil {
		f.t.Fatalf("Chunk(%s@%d): %v", uid, offset, err)
	}
	return res
}

func (f *uploadFixture) get(t *testing.T, principal, uid string) UploadSession {
	f.t.Helper()
	u, err := f.svc.Get(context.Background(), principal, uid)
	if err != nil {
		f.t.Fatalf("Get(%s): %v", uid, err)
	}
	return u
}

func (f *uploadFixture) targetPath(rel string) string {
	return filepath.Join(f.root, filepath.FromSlash(rel))
}

func (f *uploadFixture) readFile(rel string) string {
	f.t.Helper()
	b, err := os.ReadFile(f.targetPath(rel))
	if err != nil {
		f.t.Fatalf("read target %s: %v", rel, err)
	}
	return string(b)
}

func (f *uploadFixture) stagingFile(uid string) string {
	return filepath.Join(f.staging, uid, "upload.bin")
}

// wantCode asserts the typed refusal code.
func wantUploadCode(t *testing.T, err error, code errs.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("want typed %s, got nil", code)
	}
	if !errs.Is(err, code) {
		t.Fatalf("want typed %s, got %v", code, err)
	}
	// The wire status of every upload code is fixed by the Declare/Define
	// table; a refusal whose status drifted is caught here.
	status := code.HTTPStatus()
	if status == 0 || (code == CodeChunkOffsetConflict && status != http.StatusConflict) {
		t.Fatalf("code %s maps to unexpected status %d", code, status)
	}
}

func TestUploadLifecycleCommitsWithDigest(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	content := []byte("0123456789abcdef0123456789abcdef")
	half := int64(len(content) / 2)
	u := f.create(t, "alice", "docs/blob.bin", content)
	if u.State != UploadStatePending {
		t.Fatalf("new session state = %s, want PENDING", u.State)
	}

	r1 := f.sendChunk(t, "alice", u.UID, 0, content[:half])
	if r1.Frontier != half {
		t.Fatalf("frontier after chunk 1 = %d, want %d", r1.Frontier, half)
	}
	if s := f.get(t, "alice", u.UID); s.State != UploadStateActive {
		t.Fatalf("state after first chunk = %s, want ACTIVE", s.State)
	}
	r2 := f.sendChunk(t, "alice", u.UID, half, content[half:])
	if r2.Frontier != int64(len(content)) {
		t.Fatalf("frontier after chunk 2 = %d, want %d", r2.Frontier, len(content))
	}

	res, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r2.Revision})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if res.State != UploadStateCommitted || res.Uncertain || res.PublishedPath != "docs/blob.bin" {
		t.Fatalf("commit result = %+v", res)
	}
	if got := f.readFile("docs/blob.bin"); got != string(content) {
		t.Fatalf("published bytes = %q", got)
	}
	if _, err := os.Lstat(f.stagingFile(u.UID)); !os.IsNotExist(err) {
		t.Fatalf("staging copy survived the commit: %v", err)
	}
	// Terminal: no further chunks, no re-commit.
	if _, err := f.svc.Chunk(ctx, ChunkRequest{Principal: "alice", UID: u.UID,
		Offset: 0, Digest: sha256hexBytes(content[:4]), Body: content[:4]}); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("post-commit chunk accepted: %v", err)
	}
}

// TestUploadDuplicateChunkSameDigestIsNoOp is the IF-01 replay leg: the
// same offset + same digest on CONFIRMED content replays the original
// ack — the frontier never moves and the durable bytes are never rewritten.
func TestUploadDuplicateChunkSameDigestIsNoOp(t *testing.T) {
	f := newUploadFixture(t)
	content := []byte("0123456789abcdef")
	u := f.create(t, "alice", "if01/blob.bin", content)
	first := f.sendChunk(t, "alice", u.UID, 0, content)

	replay := f.sendChunk(t, "alice", u.UID, 0, content)
	if replay.Frontier != int64(len(content)) || replay.State != UploadStateActive {
		t.Fatalf("replay moved the frontier: %+v", replay)
	}
	if replay.Revision != first.Revision {
		t.Fatalf("replay bumped the revision (not a no-op): %d → %d", first.Revision, replay.Revision)
	}
	// The confirmed bytes on disk are byte-identical to the first write.
	b, err := os.ReadFile(f.stagingFile(u.UID))
	if err != nil || string(b) != string(content) {
		t.Fatalf("confirmed bytes were rewritten: %q err=%v", b, err)
	}
}

// TestUploadSameOffsetDifferentDigestConflicts is the second half of the
// idempotency contract: the same offset carrying DIFFERENT content is a
// typed conflict and the durable bytes stay exactly as confirmed.
func TestUploadSameOffsetDifferentDigestConflicts(t *testing.T) {
	f := newUploadFixture(t)
	content := []byte("original-bytes!!")
	u := f.create(t, "alice", "if01/blob.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, content)

	tampered := []byte("tampered-bytes!!")
	_, err := f.svc.Chunk(context.Background(), ChunkRequest{
		Principal: "alice", UID: u.UID, Offset: 0,
		Digest: sha256hexBytes(tampered), Body: tampered,
	})
	wantUploadCode(t, err, CodeChunkOffsetConflict)

	b, rerr := os.ReadFile(f.stagingFile(u.UID))
	if rerr != nil || string(b) != string(content) {
		t.Fatalf("confirmed content was overwritten: %q err=%v", b, rerr)
	}
	// The frontier is queryable and honest (阶段可查询).
	s := f.get(t, "alice", u.UID)
	if s.Frontier != int64(len(content)) || s.State != UploadStateActive {
		t.Fatalf("frontier misrepresented: %+v", s)
	}
}

// TestUploadZeroByteSessionCommits — naslo-ni9m 钉测:tus Upload-Length:0
// 的会话没有任何 PATCH 腿,staging 文件从未创建;修前 Commit 无条件
// digestAnchored(staging) → typed NOT_FOUND,零字节文件经正式上传协议
// 100% 不可发布。修后:声明 sha256("") 的零字节会话 Commit 即发布
// (目标 0 字节)、staging 无残料、重复 CONFIRM 只读回 durable 行
// (Adjudicate 的 COMMITTED 早退腿),发布 claim 握手(BeginPublish
// 回执/UNCERTAIN 窗)与非零字节同链。
func TestUploadZeroByteSessionCommits(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	u := f.create(t, "alice", "empty/.gitkeep", []byte{})
	if u.TotalSize != 0 {
		t.Fatalf("fixture session totalSize = %d, want 0", u.TotalSize)
	}

	res, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID, Revision: u.Revision})
	if err != nil {
		t.Fatalf("zero-byte Commit: %v", err)
	}
	if res.State != UploadStateCommitted || res.Uncertain || res.PublishedPath != "empty/.gitkeep" {
		t.Fatalf("zero-byte commit result = %+v", res)
	}
	// 写后必观察:目标存在且 0 字节。
	st, err := os.Stat(f.targetPath("empty/.gitkeep"))
	if err != nil {
		t.Fatalf("published empty file missing: %v", err)
	}
	if st.Size() != 0 {
		t.Fatalf("published file size = %d, want 0", st.Size())
	}
	// staging 已清:零字节会话本无 staging 子目录,提交后也不得有残料。
	if _, err := os.Lstat(filepath.Join(f.staging, u.UID)); !os.IsNotExist(err) {
		t.Fatalf("zero-byte commit left staging material: %v", err)
	}
	// CONFIRM 幂等:COMMITTED 后的裁决只是读回 durable 行,不改状态、不重发布。
	adj, err := f.svc.Adjudicate(ctx, "alice", u.UID, AdjudicationConfirm)
	if err != nil {
		t.Fatalf("repeat CONFIRM after commit: %v", err)
	}
	if adj.State != UploadStateCommitted || adj.Revision != res.Revision {
		t.Fatalf("repeat CONFIRM = state %s revision %d, want COMMITTED/%d (durable readback)",
			adj.State, adj.Revision, res.Revision)
	}
}

// TestUploadZeroByteNonEmptyDigestVerifyFails — naslo-ni9m 钉测:零字节
// 会话声明非空摘要(≠ sha256(""))时,Commit 走与其他形状同一
// VERIFY_FAILED 判形:typed SCHEMA_INVALID、会话留 PENDING、证据行
// VERIFY_FAILED。修前这条腿同样在 digestAnchored 处 NOT_FOUND,永远到
// 不了摘要判定。
func TestUploadZeroByteNonEmptyDigestVerifyFails(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	u, err := f.svc.Create(ctx, CreateUploadRequest{
		Principal: "alice", RootID: testRootID, Path: "empty/bad.bin",
		TotalSize: 0, Digest: sha256hexBytes([]byte("declared-but-not-empty")),
	})
	if err != nil {
		t.Fatalf("Create zero-byte with non-empty digest: %v", err)
	}
	_, err = f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID, Revision: u.Revision})
	wantUploadCode(t, err, errs.CodeSchemaInvalid)
	s := f.get(t, "alice", u.UID)
	if s.State != UploadStatePending {
		t.Fatalf("state after VERIFY_FAILED = %s, want PENDING (undecided, abortable)", s.State)
	}
	if s.LastCode != "VERIFY_FAILED" {
		t.Fatalf("last evidence code = %q, want VERIFY_FAILED", s.LastCode)
	}
}

// TestUploadZeroByteOccupiedTargetRefused — naslo-ni9m 钉测:零字节发布
// 腿不得绕过覆盖保护——目标名已被占(任意类型,含符号链接)时与 rename
// 发布同拒(TARGET_OCCUPIED),原对象一字节不动,会话保持未决可中止。
func TestUploadZeroByteOccupiedTargetRefused(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Join(f.root, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.targetPath("empty/taken"), []byte("incumbent"), 0o600); err != nil {
		t.Fatal(err)
	}
	u := f.create(t, "alice", "empty/taken", []byte{})
	_, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID, Revision: u.Revision})
	wantUploadCode(t, err, CodeTargetOccupied)
	if got := f.readFile("empty/taken"); got != "incumbent" {
		t.Fatalf("occupied incumbent was overwritten: %q", got)
	}
	if s := f.get(t, "alice", u.UID); s.State != UploadStatePending || s.PublishIntent {
		t.Fatalf("occupied refusal left state=%s intent=%v, want PENDING/false", s.State, s.PublishIntent)
	}
	// 符号链接占名同样拒绝(创建腿 O_NOFOLLOW + 占名预判,不跟随不覆盖)。
	if err := os.Symlink("taken", f.targetPath("empty/link-taken")); err != nil {
		t.Fatal(err)
	}
	u2 := f.create(t, "alice", "empty/link-taken", []byte{})
	_, err = f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u2.UID, Revision: u2.Revision})
	wantUploadCode(t, err, CodeTargetOccupied)
	if _, err := os.Lstat(f.targetPath("empty/link-taken")); err != nil {
		t.Fatalf("symlink incumbent was disturbed: %v", err)
	}
}

// TestUploadZeroBytePublishWindowCrashIsCommitUncertain — naslo-ni9m 钉测:
// 零字节发布腿的崩溃窗口不因空文件降级——ACK 前崩溃(空文件已可见、
// BeginPublish 回执已落)后,重启 Reconcile 沿目的地重观察把会话结算为
// COMMIT_UNCERTAIN(sha256("") 可再推导),Adjudicate CONFIRM 补记
// COMMITTED 且不重写已发布对象。
func TestUploadZeroBytePublishWindowCrashIsCommitUncertain(t *testing.T) {
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{
		BeforeCommitAck: func(string) error { return errCrashWindow },
	}})
	ctx := context.Background()
	u := f.create(t, "alice", "empty/window.bin", []byte{})

	if _, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: u.Revision}); !errors.Is(err, errCrashWindow) {
		t.Fatalf("zero-byte commit swallowed the crash sentinel: %v", err)
	}
	// 崩溃落点事实:目标已可见(0 字节),会话 PENDING 持发布回执——
	// 零字节会话无 chunk,永远不经 ACTIVE(naslo-ni9m 的窗口形状)。
	if st, err := os.Stat(f.targetPath("empty/window.bin")); err != nil || st.Size() != 0 {
		t.Fatalf("post-crash target: size=%d err=%v, want visible 0 bytes", st.Size(), err)
	}
	s := f.get(t, "alice", u.UID)
	if s.State != UploadStatePending || !s.PublishIntent {
		t.Fatalf("post-crash session = %+v, want PENDING + publish receipt", s)
	}

	// --- 重启清点:COMMIT_UNCERTAIN 一等呈现,再经 CONFIRM 结算 ---
	svc2, err := NewUploadServiceOn(f.db, UploadConfig{Roots: mapRootResolver{testRootID: f.root}, Authorizer: allowAllAuthorizer{}})
	if err != nil {
		t.Fatal(err)
	}
	settled, err := svc2.Reconcile(ctx)
	if err != nil || settled != 1 {
		t.Fatalf("reconcile: settled=%d err=%v, want 1", settled, err)
	}
	s2, err := svc2.Get(ctx, "alice", u.UID)
	if err != nil || s2.State != UploadStateCommitUncertain {
		t.Fatalf("after restart: state=%s err=%v, want COMMIT_UNCERTAIN", s2.State, err)
	}
	before, err := os.Lstat(f.targetPath("empty/window.bin"))
	if err != nil {
		t.Fatal(err)
	}
	up, err := svc2.Adjudicate(ctx, "alice", u.UID, AdjudicationConfirm)
	if err != nil || up.State != UploadStateCommitted {
		t.Fatalf("CONFIRM after crash: %+v err=%v", up, err)
	}
	after, err := os.Lstat(f.targetPath("empty/window.bin"))
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("CONFIRM re-wrote the published empty object: %v", err)
	}
}

// TestUploadFrontierIsServerAuthority pins task §3: resume offsets are
// judged against the durable frontier, never the client's self-report;
// a restarted service (fresh instance, same database) reads the same
// frontier — progress lives server-side.
func TestUploadFrontierIsServerAuthority(t *testing.T) {
	f := newUploadFixture(t)
	a := []byte("aaaa")
	b := []byte("bbbb")
	c := []byte("cccc")
	u := f.create(t, "alice", "resume/x.bin",
		append(append(append([]byte{}, a...), b...), c...))
	f.sendChunk(t, "alice", u.UID, 0, a)

	// Client claims offset 8 (self-reported, ahead of the frontier; the
	// body still fits the declared total): the server answers with ITS
	// frontier, not the client's.
	_, err := f.svc.Chunk(context.Background(), ChunkRequest{
		Principal: "alice", UID: u.UID, Offset: 8,
		Digest: sha256hexBytes(b), Body: b,
	})
	wantUploadCode(t, err, CodeChunkOffsetConflict)
	var e *errs.Error
	if !errors.As(err, &e) || !strings.Contains(e.Details["frontier"], "4") {
		t.Fatalf("conflict must quote the server frontier: %v", err)
	}

	// "Restart": a fresh service over the same durable state.
	svc2, err := NewUploadServiceOn(f.db, UploadConfig{Roots: mapRootResolver{testRootID: f.root}, Authorizer: allowAllAuthorizer{}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := svc2.Get(context.Background(), "alice", u.UID)
	if err != nil {
		t.Fatal(err)
	}
	if s.Frontier != int64(len(a)) {
		t.Fatalf("restarted frontier = %d, want %d (server-side durable progress)", s.Frontier, len(a))
	}
	// Resume AT the server frontier succeeds.
	res := f.sendChunk(t, "alice", u.UID, int64(len(a)), b)
	if res.Frontier != int64(len(a)+len(b)) {
		t.Fatalf("resume frontier = %d", res.Frontier)
	}
}

func TestUploadChunkSizeAndDigestGuards(t *testing.T) {
	f := newUploadFixture(t)
	content := []byte("abcd")
	u := f.create(t, "alice", "if01/guard.bin", content)

	// Over the declared total: refused BEFORE any filesystem mutation.
	if _, err := f.svc.Chunk(context.Background(), ChunkRequest{
		Principal: "alice", UID: u.UID, Offset: 0,
		Digest: sha256hexBytes([]byte("way-more-than-4-bytes")), Body: []byte("way-more-than-4-bytes"),
	}); !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("oversized chunk accepted: %v", err)
	}
	// Over the 8 MiB chunk cap.
	big := make([]byte, MaxUploadChunkBytes+1)
	if _, err := f.svc.Chunk(context.Background(), ChunkRequest{
		Principal: "alice", UID: u.UID, Offset: 0,
		Digest: sha256hexBytes(big), Body: big,
	}); !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("over-cap chunk accepted: %v", err)
	}
	// Declared digest ≠ actual bytes: refused before any write.
	wrong := []byte("dcba")
	if _, err := f.svc.Chunk(context.Background(), ChunkRequest{
		Principal: "alice", UID: u.UID, Offset: 0,
		Digest: sha256hexBytes(content), Body: wrong,
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("digest-mismatched chunk accepted: %v", err)
	}
	if _, err := os.Lstat(f.stagingFile(u.UID)); !os.IsNotExist(err) {
		t.Fatalf("a refused chunk touched the staging file: %v", err)
	}
	// The declared digest must be 64 hex.
	if _, err := f.svc.Create(context.Background(), CreateUploadRequest{RootID: testRootID,
		Principal: "alice", Path: "ok.bin", TotalSize: 1, Digest: "abc",
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("malformed digest accepted: %v", err)
	}
}

func TestUploadCommitPreconditions(t *testing.T) {
	f := newUploadFixture(t)
	content := []byte("12345678")
	u := f.create(t, "alice", "pre/bin.bin", content)

	// Incomplete transfer (frontier 0 < 8): refused.
	if _, err := f.svc.Commit(context.Background(), CommitRequest{
		Principal: "alice", UID: u.UID, Revision: u.Revision}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("incomplete commit accepted: %v", err)
	}
	// If-Match is required (428 PRECONDITION_REQUIRED).
	f.sendChunk(t, "alice", u.UID, 0, content)
	if _, err := f.svc.Commit(context.Background(), CommitRequest{
		Principal: "alice", UID: u.UID}); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("commit without If-Match accepted: %v", err)
	}
	// Stale revision: 409.
	if _, err := f.svc.Commit(context.Background(), CommitRequest{
		Principal: "alice", UID: u.UID, Revision: 1}); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale-revision commit accepted: %v", err)
	}
	// Foreign principal: 404 (no existence leak).
	if _, err := f.svc.Commit(context.Background(), CommitRequest{
		Principal: "mallory", UID: u.UID, Revision: 2}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("cross-principal commit accepted: %v", err)
	}
}

// TestUploadQuotaReserveConsumeRelease pins task §5: creation reserves in
// the same Mutate as the session row; commit consumes; abort releases —
// the account and the session move together. 观察经 ledger 直读
// (naslo-8fl4j:UploadService.Quota face 无生产接线方已退役;预留/消费/
// 释放记账是 Create/Commit/Abort 的活生产行为,与容量播种无关)。
func TestUploadQuotaReserveConsumeRelease(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	content := []byte("payload-bytes!")
	quotaOf := func(principal string) QuotaAccount {
		t.Helper()
		a, ok, err := newUploadLedger(f.db).Quota(ctx, principal)
		if err != nil || !ok {
			t.Fatalf("quota account: ok=%v err=%v", ok, err)
		}
		return a
	}

	u1 := f.create(t, "alice", "q/a.bin", content)
	if a := quotaOf("alice"); a.ReservedBytes != int64(len(content)) || a.UsedBytes != 0 {
		t.Fatalf("after create: reserved=%d used=%d, want %d/0",
			a.ReservedBytes, a.UsedBytes, len(content))
	}

	r := f.sendChunk(t, "alice", u1.UID, 0, content)
	if _, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u1.UID,
		Revision: r.Revision}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if a := quotaOf("alice"); a.UsedBytes != int64(len(content)) || a.ReservedBytes != 0 {
		t.Fatalf("after commit: used=%d reserved=%d, want %d/0",
			a.UsedBytes, a.ReservedBytes, len(content))
	}

	// Abort releases the reservation.
	u2 := f.create(t, "alice", "q/b.bin", content)
	if a := quotaOf("alice"); a.ReservedBytes != int64(len(content)) {
		t.Fatalf("second create did not reserve: %+v", a)
	}
	ab, err := f.svc.Abort(ctx, "alice", u2.UID)
	if err != nil || ab.State != UploadStateAborted {
		t.Fatalf("abort: %+v err=%v", ab, err)
	}
	if a := quotaOf("alice"); a.ReservedBytes != 0 {
		t.Fatalf("abort did not release the reservation: %+v", a)
	}
	// The quota CHECK (terminal states carry no reservation) is pinned by
	// the schema; the account above proves the service keeps it true.
}

func TestUploadAbortCleansStaging(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	content := []byte("abandoned-bytes")
	u := f.create(t, "alice", "ab/x.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, content)
	if _, err := f.svc.Abort(ctx, "alice", u.UID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(f.stagingFile(u.UID)); !os.IsNotExist(err) {
		t.Fatalf("aborted session left staging behind: %v", err)
	}
	// ABORTED is terminal.
	if _, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID, Revision: 2}); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("commit on aborted session accepted: %v", err)
	}
}

func TestUploadStagingNamespaceUnreachable(t *testing.T) {
	f := newUploadFixture(t)
	// The transfer face normalizes destinations through the same
	// NormalizeRelPath: the reserved staging namespace is refused.
	if _, err := f.svc.Create(context.Background(), CreateUploadRequest{RootID: testRootID,
		Principal: "alice", Path: stagingNamespace + "/x.bin", TotalSize: 1,
		Digest: sha256hexBytes([]byte("x")),
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("staging-namespace destination accepted: %v", err)
	}
}

// TestUploadConcurrentSameFrontierChunksSerialize:同 frontier 的两个并发
// chunk(异 body)必须串行——恰一个赢(其 ACK digest 与 staging 字节一
// 致),输者 typed 冲突;任何交错下已确认字节都不被输者覆写
// (2026-10-05 审查裁决:写→fsync→CAS 无锁交错会让输者先覆写赢者区间
// 再输掉 CAS,赢者的 ACK 从此不描述文件)。
func TestUploadConcurrentSameFrontierChunksSerialize(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	u := f.create(t, "alice", "race/blob.bin", []byte("0123456789abcdef"))
	a := []byte("AAAA-first-body!")
	b := []byte("BBBB-second-body")

	var wg sync.WaitGroup
	results := make([]error, 2)
	for i, body := range [][]byte{a, b} {
		wg.Add(1)
		go func(i int, body []byte) {
			defer wg.Done()
			_, err := f.svc.Chunk(ctx, ChunkRequest{
				Principal: "alice", UID: u.UID, Offset: 0,
				Digest: sha256hexBytes(body), Body: body,
			})
			results[i] = err
		}(i, body)
	}
	wg.Wait()

	conflicts := 0
	for _, err := range results {
		switch {
		case err == nil:
		case errs.Is(err, CodeChunkOffsetConflict):
			conflicts++
		default:
			t.Fatalf("concurrent chunk = %v, want a win or the typed frontier conflict", err)
		}
	}
	if conflicts != 1 {
		t.Fatalf("exactly one loser is expected, got %d conflicts", conflicts)
	}
	// 赢者的字节完整在盘:16 字节 frontier,内容与赢者 body 一致
	// (两个 body 等长,谁赢都可接受;半写/覆写不可接受)。
	onDisk, err := os.ReadFile(f.stagingFile(u.UID))
	if err != nil || (string(onDisk) != string(a) && string(onDisk) != string(b)) {
		t.Fatalf("staging bytes = %q err=%v, want one winner's body intact", onDisk, err)
	}
	s := f.get(t, "alice", u.UID)
	if s.Frontier != int64(len(a)) {
		t.Fatalf("frontier = %d, want the winner's end", s.Frontier)
	}
}

// 钉 naslo-yida:写面路径归一化拒绝全部四个保留段(".zfs"/"snapshot"/
// staging/trash),与读面 datapath、解压清洗同一词汇——修前只拒 staging/
// trash 前缀,SMB 先建出 snapshot/ 目录后 Files 可向其写入,而读面永远
// 拒绝列出(数据写进黑箱)。
func TestNormalizeRelPathRejectsAllReservedSegments(t *testing.T) {
	for _, p := range []string{
		".zfs", ".zfs/snapshot/daily/x", "snapshot", "snapshot/a.txt",
		".naslo-staging", ".naslo-staging/upload.bin",
		".naslo-trash", ".naslo-trash/e1",
		"docs/snapshot/inner.txt", "a/.zfs/b",
	} {
		if _, err := NormalizeRelPath(p); err == nil {
			t.Fatalf("NormalizeRelPath(%q) accepted a reserved segment; the write face must refuse it like the read face does", p)
		}
	}
	// 普通名字里含保留词子串(非整段)不受影响。
	for _, p := range []string{"snapshot-report.txt", "photos/album.zfs", "a/snapshots/b.txt"} {
		if _, err := NormalizeRelPath(p); err != nil {
			t.Fatalf("NormalizeRelPath(%q) = %v, want accepted (substring is not a reserved segment)", p, err)
		}
	}
}

// TestSessionLocksBoundedAfterTerminalSessions — naslo-b78w 钉测:锁条目随
// 会话 uid 只插入不淘汰的注释前提(「会话数受配额约束」)不成立——
// SeedQuota 未接线即无限(upload_service.go 如实改口),已认证主体可随时间
// 留下无界锁条目。修后:最后一个持锁者释放即收编条目,N 次
// Create→Commit 的完整生命周期之后锁表必须归零(上界 = 在飞会话数)。
func TestSessionLocksBoundedAfterTerminalSessions(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	const cycles = 32
	for i := 0; i < cycles; i++ {
		content := []byte(fmt.Sprintf("payload-%02d", i))
		u := f.create(t, "alice", fmt.Sprintf("b78w/lock-%02d.bin", i), content)
		f.sendChunk(t, "alice", u.UID, 0, content)
		s := f.get(t, "alice", u.UID)
		if _, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
			Revision: s.Revision}); err != nil {
			t.Fatalf("commit %d: %v", i, err)
		}
	}
	f.svc.sessionLocks.mu.Lock()
	entries := len(f.svc.sessionLocks.locks)
	f.svc.sessionLocks.mu.Unlock()
	if entries != 0 {
		t.Fatalf("session lock table holds %d entries after %d fully terminal sessions, want 0 (锁条目数有界)", entries, cycles)
	}
	// 互斥语义不受淘汰影响:并发同 uid 双锁仍串行(第二个必须等第一个)。
	release := f.svc.sessionLocks.lock("probe-uid")
	acquired := make(chan struct{})
	go func() {
		un := f.svc.sessionLocks.lock("probe-uid")
		un()
		close(acquired)
	}()
	select {
	case <-acquired:
		release()
		t.Fatal("a second lock on the same uid must wait for the first to release")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case <-acquired:
	case <-time.After(5 * time.Second):
		t.Fatal("the second lock must proceed after release")
	}
}
