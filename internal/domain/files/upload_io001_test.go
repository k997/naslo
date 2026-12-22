//go:build linux

package files

// upload_io001_test.go — IO-001 契约测试族移植(naslo-d9x.4,验收 §1)。
//
// 场景 → 旧仓映射(Nexora internal/domains/files/if01_chunk_test.go、
// if02_publish_test.go → 本文件;真 FS + 真 ledger,注入落在 durability
// 链的具名步骤上):
//
//	IF-01 TestIF01FileSyncFailureDoesNotAckOffset
//	  fsync 失败不 ACK、状态不变、重发同 chunk 成功
//	  → TestIO001FsyncFailureNeverAcksChunk
//	IF-01 (多 chunk 变体) 已确认前缀不受 fsync 失败影响
//	  → TestIO001FsyncFailureKeepsConfirmedPrefixIntact
//	IF-02 TestIF02FileFsyncFailureAtCommitNeverReportsDurable
//	  发布时文件 fsync 失败 → 永不 durable,会话 ACTIVE、staging 保留
//	  → TestIO001FileFsyncFailureAtCommitStaysActive
//	IF-02 TestIF02RenameFailureNeverReportsDurable
//	  rename 失败 → 无发布、无 ACK
//	  → TestIO001RenameFailureNeverPublishes
//	IF-02 TestIF02ParentFsyncFailureAfterRenameIsCommitUncertain
//	  rename 后目录 fsync 失败 → COMMIT_UNCERTAIN(可见非 durable)
//	  → TestIO001ParentFsyncFailureAfterRenameIsCommitUncertain
//	任务验收:全 fsync 完成、rename 后 ACK 前崩溃 → 重启后
//	  COMMIT_UNCERTAIN 一等呈现 + 裁决通道(重发末块重推导 + 人工)
//	  → TestIO001PublishWindowCrashSurfacesCommitUncertain /
//	    TestIO001AdjudicateAbandonKeepsTargetAndReleasesQuota

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"

	"naslo/internal/errs"
)

// countingHook counts calls to a durability seam; failOn makes the Nth
// call (1-based) return the given errno.
type fsyncInjector struct {
	calls  int
	failOn int
	err    error
}

func (i *fsyncInjector) hook(string) error {
	i.calls++
	if i.calls == i.failOn {
		return i.err
	}
	return nil
}

func TestIO001FsyncFailureNeverAcksChunk(t *testing.T) {
	inj := &fsyncInjector{failOn: 1, err: syscall.EIO}
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{SyncFile: inj.hook}})
	ctx := context.Background()
	content := []byte("must-be-fsynced-before-ack")
	u := f.create(t, "alice", "io001/sync.bin", content)

	// The write lands in the page cache; the fsync fails. The ACK must
	// NOT claim the offset (IO-001: fsync data BEFORE any offset claim).
	_, err := f.svc.Chunk(ctx, ChunkRequest{Principal: "alice", UID: u.UID,
		Offset: 0, Digest: sha256hexBytes(content), Body: content})
	wantUploadCode(t, err, errs.CodeServerBusy)

	// The ledger frontier did NOT move (no ACK, no chunk row, state is
	// exactly what it was before the attempt).
	s := f.get(t, "alice", u.UID)
	if s.Frontier != 0 || s.State != UploadStatePending {
		t.Fatalf("offset advanced without a successful fsync: %+v", s)
	}
	if _, present, _ := f.svc.ledger.GetChunk(ctx, u.UID, 0); present {
		t.Fatal("a chunk row was recorded despite the fsync failure")
	}
	if inj.calls != 1 {
		t.Fatalf("fsync seam called %d times, want exactly 1 (no ledger work after a failed fsync)", inj.calls)
	}

	// Retry the SAME offset succeeds and writes the same never-confirmed
	// range (重试不重写已确认内容 — nothing was confirmed, so the rewrite
	// is safe).
	res := f.sendChunk(t, "alice", u.UID, 0, content)
	if res.Frontier != int64(len(content)) {
		t.Fatalf("retry frontier = %d, want %d", res.Frontier, len(content))
	}
	b, rerr := os.ReadFile(f.stagingFile(u.UID))
	if rerr != nil || string(b) != string(content) {
		t.Fatalf("staged bytes after retry: %q err=%v", b, rerr)
	}
}

func TestIO001FsyncFailureKeepsConfirmedPrefixIntact(t *testing.T) {
	// Two confirmed chunks, then the THIRD write's fsync fails. The
	// confirmed prefix (and its bytes on disk) stay exactly as ACKed.
	a, b := []byte("AAAAAAAA"), []byte("BBBBBBBB")
	third := []byte("CCCCCCCC")
	inj := &fsyncInjector{failOn: 3, err: syscall.EIO}
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{SyncFile: inj.hook}})
	ctx := context.Background()
	content := append(append(append([]byte{}, a...), b...), third...)
	u := f.create(t, "alice", "io001/prefix.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, a)
	f.sendChunk(t, "alice", u.UID, int64(len(a)), b)

	_, err := f.svc.Chunk(ctx, ChunkRequest{Principal: "alice", UID: u.UID,
		Offset: int64(2 * len(a)), Digest: sha256hexBytes(third), Body: third})
	wantUploadCode(t, err, errs.CodeServerBusy)

	s := f.get(t, "alice", u.UID)
	if s.Frontier != int64(2*len(a)) {
		t.Fatalf("fsync failure moved the frontier: %+v", s)
	}
	// Confirmed rows intact, failed row absent.
	for off := int64(0); off < int64(2*len(a)); off += int64(len(a)) {
		if _, present, _ := f.svc.ledger.GetChunk(ctx, u.UID, off); !present {
			t.Fatalf("confirmed chunk at %d vanished", off)
		}
	}
	if _, present, _ := f.svc.ledger.GetChunk(ctx, u.UID, int64(2*len(a))); present {
		t.Fatal("the fsync-failed chunk was recorded")
	}
	// Resend succeeds: the unconfirmed range is legally rewritable.
	res := f.sendChunk(t, "alice", u.UID, int64(2*len(a)), third)
	if res.Frontier != int64(len(content)) {
		t.Fatalf("resend frontier = %d", res.Frontier)
	}
}

func TestIO001FileFsyncFailureAtCommitStaysActive(t *testing.T) {
	// The chunk phase completes FIRST (its fsyncs pass: calls 1..2),
	// then the publish-time file fsync fails (call 3). Nothing may be
	// published and the transfer must stay resumable (SEALED-shape in
	// the old repo; here: ACTIVE, staging intact, receipt rolled back).
	a, b := []byte("first-8-by"), []byte("second-8-b")
	inj := &fsyncInjector{failOn: 3, err: syscall.EIO}
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{SyncFile: inj.hook}})
	ctx := context.Background()
	content := append(append([]byte{}, a...), b...)
	u := f.create(t, "alice", "io001/commit.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, a)
	r := f.sendChunk(t, "alice", u.UID, int64(len(a)), b)

	_, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r.Revision})
	wantUploadCode(t, err, errs.CodeServerBusy)

	s := f.get(t, "alice", u.UID)
	if s.State != UploadStateActive {
		t.Fatalf("state = %s, want ACTIVE (retryable, nothing published)", s.State)
	}
	if s.PublishIntent {
		t.Fatal("the publish receipt survived a pre-rename fsync failure")
	}
	if _, err := os.Lstat(f.targetPath("io001/commit.bin")); !os.IsNotExist(err) {
		t.Fatalf("target published despite the fsync failure: %v", err)
	}
	if st, serr := os.Lstat(f.stagingFile(u.UID)); serr != nil || st.Size() != int64(len(content)) {
		t.Fatalf("staging lost after the fsync failure: %v", serr)
	}
	// Resumable: the same commit succeeds once the fsync works again.
	res, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: s.Revision})
	if err != nil {
		t.Fatalf("retry commit: %v", err)
	}
	if res.State != UploadStateCommitted {
		t.Fatalf("retry commit state = %s", res.State)
	}
}

func TestIO001RenameFailureNeverPublishes(t *testing.T) {
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{
		Rename: func(string, string) error { return syscall.EIO },
	}})
	ctx := context.Background()
	content := []byte("rename-must-succeed")
	u := f.create(t, "alice", "io001/rename.bin", content)
	r := f.sendChunk(t, "alice", u.UID, 0, content)

	_, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r.Revision})
	wantUploadCode(t, err, errs.CodeServerBusy)

	s := f.get(t, "alice", u.UID)
	if s.State != UploadStateActive || s.PublishIntent {
		t.Fatalf("state = %+v, want ACTIVE with no publish receipt", s)
	}
	if s.LastCode != CodeIOError {
		t.Fatalf("last_code = %q, want %s", s.LastCode, CodeIOError)
	}
	if _, err := os.Lstat(f.targetPath("io001/rename.bin")); !os.IsNotExist(err) {
		t.Fatalf("target published despite the rename failure")
	}
	if b, rerr := os.ReadFile(f.stagingFile(u.UID)); rerr != nil || string(b) != string(content) {
		t.Fatalf("staging bytes damaged by the failed rename: %q err=%v", b, rerr)
	}
}

func TestIO001ParentFsyncFailureAfterRenameIsCommitUncertain(t *testing.T) {
	// fsync seam: call 1 = staging directory (before rename, succeeds),
	// call 2 = destination parent (after rename, fails). The destination
	// IS visible… …but never reported durable: COMMIT_UNCERTAIN.
	inj := &fsyncInjector{failOn: 2, err: syscall.EIO}
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{SyncDir: inj.hook}})
	ctx := context.Background()
	content := []byte("visible-but-not-provably-durable")
	u := f.create(t, "alice", "io001/parent.bin", content)
	r := f.sendChunk(t, "alice", u.UID, 0, content)

	res, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r.Revision})
	wantUploadCode(t, err, errs.CodeOperationUncertain)
	if res.State != UploadStateCommitUncertain || !res.Uncertain {
		t.Fatalf("commit result = %+v, want COMMIT_UNCERTAIN/uncertain", res)
	}
	// The destination IS visible with the right bytes…
	if got := f.readFile("io001/parent.bin"); got != string(content) {
		t.Fatalf("published bytes = %q", got)
	}
	// …and the session state is the first-class uncertain state.
	s := f.get(t, "alice", u.UID)
	if s.State != UploadStateCommitUncertain || s.LastCode != "COMMIT_UNCERTAIN" {
		t.Fatalf("session = %+v, want COMMIT_UNCERTAIN", s)
	}
	// 不二次覆盖: a second commit refuses; the published object is
	// untouched (same inode, same bytes).
	before, oerr := os.Lstat(f.targetPath("io001/parent.bin"))
	if oerr != nil {
		t.Fatal(oerr)
	}
	if _, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: s.Revision}); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("re-commit of a COMMIT_UNCERTAIN session accepted: %v", err)
	}
	after, oerr := os.Lstat(f.targetPath("io001/parent.bin"))
	if oerr != nil || !os.SameFile(before, after) {
		t.Fatalf("the published object was replaced after COMMIT_UNCERTAIN: %v", oerr)
	}
	// Adjudication CONFIRM (human/poll path): re-derive the effect.
	up, err := f.svc.Adjudicate(ctx, "alice", u.UID, AdjudicationConfirm)
	if err != nil {
		t.Fatalf("adjudicate: %v", err)
	}
	if up.State != UploadStateCommitted {
		t.Fatalf("after confirm: state = %s", up.State)
	}
	confirmedAgain, err := f.svc.Adjudicate(ctx, "alice", u.UID, AdjudicationConfirm)
	if err != nil || confirmedAgain.State != UploadStateCommitted {
		t.Fatalf("repeat confirm = %+v err=%v, want idempotent COMMITTED readback", confirmedAgain, err)
	}
	if got := f.readFile("io001/parent.bin"); got != string(content) {
		t.Fatalf("content changed through adjudication: %q", got)
	}
	after2, oerr := os.Lstat(f.targetPath("io001/parent.bin"))
	if oerr != nil || !os.SameFile(before, after2) {
		t.Fatalf("adjudication replaced the published object: %v", oerr)
	}
}

// errCrashWindow is the sentinel a simulated process death returns at
// the exact crash point (after all fsyncs, before the ack).
var errCrashWindow = errors.New("simulated crash after the publish rename, before the ack")

// TestIO001PublishWindowCrashSurfacesCommitUncertain is the acceptance
// leg (task 验收): every durability act completed, the rename succeeded,
// and the process died BEFORE the ack. After "restart" (a fresh service
// over the same durable state), reconcile presents COMMIT_UNCERTAIN as a
// FIRST-CLASS state with evidence, and both adjudication channels are
// exercised: re-sending the final chunk re-derives the lost ack, and the
// target object is never re-written (same inode throughout).
func TestIO001PublishWindowCrashSurfacesCommitUncertain(t *testing.T) {
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{
		BeforeCommitAck: func(string) error { return errCrashWindow },
	}})
	ctx := context.Background()
	a, b := []byte("first-half-bytes"), []byte("second-half-byt3")
	content := append(append([]byte{}, a...), b...)
	u := f.create(t, "alice", "io001/window.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, a)
	f.sendChunk(t, "alice", u.UID, int64(len(a)), b)

	// The crash: the rename happened, the ack never did.
	_, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: 3})
	if !errors.Is(err, errCrashWindow) {
		t.Fatalf("commit swallowed the crash sentinel: %v", err)
	}
	// Durable facts as a crashing process leaves them: target visible,
	// session ACTIVE with the publish receipt, no ack.
	if got := f.readFile("io001/window.bin"); got != string(content) {
		t.Fatalf("target bytes = %q", got)
	}
	s := f.get(t, "alice", u.UID)
	if s.State != UploadStateActive || !s.PublishIntent {
		t.Fatalf("post-crash session = %+v, want ACTIVE + publish receipt", s)
	}
	before, oerr := os.Lstat(f.targetPath("io001/window.bin"))
	if oerr != nil {
		t.Fatal(oerr)
	}
	// Quota is still RESERVED (unresolved: not consumed, not released).
	if q, _, _ := newUploadLedger(f.db).Quota(ctx, "alice"); q.ReservedBytes != int64(len(content)) || q.UsedBytes != 0 {
		t.Fatalf("quota during the window: %+v", q)
	}

	// --- restart ---
	svc2, err := NewUploadServiceOn(f.db, UploadConfig{Roots: mapRootResolver{testRootID: f.root}, Authorizer: allowAllAuthorizer{}})
	if err != nil {
		t.Fatal(err)
	}
	settled, err := svc2.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if settled != 1 {
		t.Fatalf("reconcile settled %d sessions, want 1", settled)
	}
	// First-class presentation: typed state + evidence, not a bug state.
	s2, err := svc2.Get(ctx, "alice", u.UID)
	if err != nil {
		t.Fatal(err)
	}
	if s2.State != UploadStateCommitUncertain {
		t.Fatalf("after restart state = %s, want COMMIT_UNCERTAIN", s2.State)
	}
	if s2.LastCode != "COMMIT_UNCERTAIN" || s2.LastReason == "" {
		t.Fatalf("missing evidence on the uncertain session: %+v", s2)
	}
	if !s2.HasTargetIdentity {
		t.Fatal("the target identity receipt was not recorded")
	}

	// Adjudication channel 1 — re-send the final chunk, re-derive the
	// ack: the server re-verifies the published object against the
	// declared digest and re-issues the commit itself.
	res, err := svc2.Chunk(ctx, ChunkRequest{Principal: "alice", UID: u.UID,
		Offset: int64(len(content) - len(b)), Digest: sha256hexBytes(b), Body: b})
	if err != nil {
		t.Fatalf("re-send final chunk: %v", err)
	}
	if res.State != UploadStateCommitted {
		t.Fatalf("re-derivation state = %s, want COMMITTED", res.State)
	}
	after, oerr := os.Lstat(f.targetPath("io001/window.bin"))
	if oerr != nil || !os.SameFile(before, after) {
		t.Fatalf("the published object was re-written during adjudication: %v", oerr)
	}
	if got := f.readFile("io001/window.bin"); got != string(content) {
		t.Fatalf("content changed during adjudication: %q", got)
	}
	// Quota consumed exactly once.
	if q, _, _ := newUploadLedger(f.db).Quota(ctx, "alice"); q.ReservedBytes != 0 || q.UsedBytes != int64(len(content)) {
		t.Fatalf("quota after adjudicated commit: %+v", q)
	}
	// Staging cleaned up by the settlement.
	if _, err := os.Lstat(f.stagingFile(u.UID)); !os.IsNotExist(err) {
		t.Fatalf("staging survived the settlement")
	}
}

func TestIO001AdjudicateAbandonKeepsTargetAndReleasesQuota(t *testing.T) {
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{
		BeforeCommitAck: func(string) error { return errCrashWindow },
	}})
	ctx := context.Background()
	content := []byte("abandoned-window")
	u := f.create(t, "alice", "io001/abandon.bin", content)
	r := f.sendChunk(t, "alice", u.UID, 0, content)
	if _, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r.Revision}); !errors.Is(err, errCrashWindow) {
		t.Fatalf("commit: %v", err)
	}
	svc2, _ := NewUploadServiceOn(f.db, UploadConfig{Roots: mapRootResolver{testRootID: f.root}, Authorizer: allowAllAuthorizer{}})
	if _, err := svc2.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	// Human channel: ABANDON gives up attribution — the session closes,
	// the quota is released, and the visible object is NEVER touched.
	up, err := svc2.Adjudicate(ctx, "alice", u.UID, AdjudicationAbandon)
	if err != nil {
		t.Fatalf("adjudicate abandon: %v", err)
	}
	if up.State != UploadStateAborted {
		t.Fatalf("state = %s, want ABORTED", up.State)
	}
	if got := f.readFile("io001/abandon.bin"); got != string(content) {
		t.Fatalf("ABANDON touched the published object: %q", got)
	}
	if q, _, _ := newUploadLedger(f.db).Quota(ctx, "alice"); q.ReservedBytes != 0 || q.UsedBytes != 0 {
		t.Fatalf("ABANDON did not release the reservation: %+v", q)
	}
	// Adjudicating a decided session is a typed conflict.
	if _, err := svc2.Adjudicate(ctx, "alice", u.UID, AdjudicationConfirm); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("adjudication on a decided session accepted: %v", err)
	}
}

// TestIO001ReconcileWithoutEffectRollsBackTheReceipt pins the third
// reconcile branch: the crash happened BEFORE the rename survived — the
// destination is absent, so the session stays ACTIVE/resumable and the
// publish receipt is cleared (no phantom COMMIT_UNCERTAIN).
func TestIO001ReconcileWithoutEffectRollsBackTheReceipt(t *testing.T) {
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{
		Rename: func(string, string) error { return syscall.EIO },
	}})
	ctx := context.Background()
	content := []byte("never-renamed")
	u := f.create(t, "alice", "io001/rollback.bin", content)
	r := f.sendChunk(t, "alice", u.UID, 0, content)
	if _, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r.Revision}); !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("rename failure: %v", err)
	}
	// Force the crash-window shape: a durable receipt with no effect
	// (the hand-built state a pre-rename crash leaves behind).
	s0 := f.get(t, "alice", u.UID)
	if _, won, err := f.svc.ledger.BeginPublish(ctx, u.UID, s0.Revision, "2026-01-01T00:00:00.000000000Z"); err != nil || !won {
		t.Fatalf("seed publish receipt: won=%v err=%v", won, err)
	}
	svc2, _ := NewUploadServiceOn(f.db, UploadConfig{Roots: mapRootResolver{testRootID: f.root}, Authorizer: allowAllAuthorizer{}})
	settled, err := svc2.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settled != 0 {
		t.Fatalf("reconcile settled %d sessions, want 0 (no effect to attribute)", settled)
	}
	s, err := svc2.Get(ctx, "alice", u.UID)
	if err != nil {
		t.Fatal(err)
	}
	if s.State != UploadStateActive || s.PublishIntent {
		t.Fatalf("session after reconcile = %+v, want ACTIVE with the receipt rolled back", s)
	}
	// Resumable: the transfer can commit once the filesystem cooperates.
	f.svc.cfg.Hooks.Rename = nil
	r2 := f.sendChunk(t, "alice", u.UID, 0, content) // idempotent replay
	if r2.Frontier != int64(len(content)) {
		t.Fatalf("replay frontier = %d", r2.Frontier)
	}
	res, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: s.Revision})
	if err != nil || res.State != UploadStateCommitted {
		t.Fatalf("post-rollback commit: %+v err=%v", res, err)
	}
}

// TestReceiptFailureThenRetryRecoversResume — naslo-b78w 钉测:独占创建后
// SetStagingIdentity 瞬态失败,留下「无回执的 0 字节 upload.bin」;重发同
// offset chunk 必须恢复续传(收编自己的 0 字节产物),而不是把本会话
// 自己的空壳当成外来对象钉死 STAGING_DRIFTED——瞬态失败被转换成永不
// 自愈形状正是纪律 6 禁止的缺陷(修前红:重试腿 O_EXCL 撞 EEXIST →
// STAGING_DRIFTED,会话永久不可续传)。
func TestReceiptFailureThenRetryRecoversResume(t *testing.T) {
	inj := &fsyncInjector{failOn: 1, err: syscall.EIO}
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{SetStagingIdentity: inj.hook}})
	ctx := context.Background()
	content := []byte("receipt-transient-must-not-drift")
	u := f.create(t, "alice", "b78w/resume.bin", content)

	// First chunk: the EXCL creation succeeds, the receipt write fails —
	// nothing is confirmed (frontier stays 0, no receipt).
	_, err := f.svc.Chunk(ctx, ChunkRequest{Principal: "alice", UID: u.UID,
		Offset: 0, Digest: sha256hexBytes(content), Body: content})
	if err == nil {
		t.Fatal("the injected receipt failure must surface")
	}
	s := f.get(t, "alice", u.UID)
	if s.Frontier != 0 || s.StagingIno != 0 {
		t.Fatalf("nothing was confirmed on the failed leg: %+v", s)
	}
	// The failure leg left exactly the session's own 0-byte shell behind.
	if fi, ferr := os.Stat(f.stagingFile(u.UID)); ferr != nil || fi.Size() != 0 {
		t.Fatalf("staging shell after the failed leg: size=%d err=%v (want the own 0-byte artifact)", fi.Size(), ferr)
	}

	// RED LINE (修前): the retry hits its own shell with O_CREAT|O_EXCL →
	// EEXIST → STAGING_DRIFTED, permanently. 修后:空文件+无回执+无已确认
	// chunk 的三证收编——重发同 offset 恢复续传。
	res := f.sendChunk(t, "alice", u.UID, 0, content)
	if res.Frontier != int64(len(content)) {
		t.Fatalf("retry frontier = %d, want %d", res.Frontier, len(content))
	}
	got := f.get(t, "alice", u.UID)
	if got.StagingIno == 0 {
		t.Fatal("the adoption must record the inode receipt (收编即独占)")
	}
	b, rerr := os.ReadFile(f.stagingFile(u.UID))
	if rerr != nil || string(b) != string(content) {
		t.Fatalf("staged bytes after retry: %q err=%v", b, rerr)
	}
	// And the session continues to a full commit.
	res2, cerr := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: got.Revision})
	if cerr != nil || res2.State != UploadStateCommitted {
		t.Fatalf("commit after recovery: %+v err=%v", res2, cerr)
	}
	if f.readFile("b78w/resume.bin") != string(content) {
		t.Fatal("published bytes differ from the chunked content")
	}
}
