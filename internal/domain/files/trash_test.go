//go:build linux

package files

// trash_test.go — 回收站测试(naslo-d9x.6)。两块:
//
//  1. 六状态矩阵:词汇(PREPARED/ACTIVE/RETIRING/RESTORED/PURGED/
//     ABANDONED)与分类列(可恢复/可决定/终态/到期成候选)表驱动钉死,
//     并与 v018 DDL CHECK 的六词逐字核对。矩阵还原出处:旧仓
//     internal/domains/files/mf009_trash_intent_test.go(MF-009,ef49000,
//     audit 出处 docs/audit/nexora/reports/files.md §4.10/§5.5)+ 旧仓
//     model.go Trash* 常量六词 + purge.go 头注「RETIRING is never entered
//     by retention expiry: expiry only ever forms candidates」。
//
//  2. MF-009 场景移植:crash window 沿 intent 双端核对(inode 锚)、永不
//     对重建的原名再搬、源未动保持未决、slot 内容不可证即保留、无 intent
//     的 slot 只报告、原 intent 沿再提交续做(不铸第二个 intent)。
//     真盘面竖切:真临时目录、真 rename/unlink/fsync(fixture_test.go 基建
//     + testutil 控制库克隆)。

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"context"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/migrations"
	"naslo/internal/testutil"
)

// ---------------------------------------------------------------------------
// Fixture:service + operation runner on the cloned control database.
// ---------------------------------------------------------------------------

type trashFixture struct {
	t        *testing.T
	db       *sqlite.DB
	svc      *Service
	svcClean *Service // same db/root, no crash-injection hooks
	root     string
	runner   *operation.Runner
}

func newTrashFixture(t *testing.T, cfg Config) *trashFixture {
	t.Helper()
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	// The fixture writes its files under root, so its root resolver must
	// address that same directory even when a test supplied other config.
	cfg.Roots = mapRootResolver{testRootID: root}
	if cfg.Authorizer == nil {
		cfg.Authorizer = allowAllAuthorizer{}
	}
	if cfg.Auditor == nil {
		cfg.Auditor = txAuditEmitter{}
	}
	svc, err := newService(db, cfg)
	if err != nil {
		t.Fatalf("newService: %v", err)
	}
	f := &trashFixture{t: t, db: db, svc: svc, root: root}
	// A clean companion service over the same database/root: recovery,
	// re-submission and clean-side submissions must not inherit the
	// crash-injection hooks or the refusing authorizer of the service under
	// test.
	svcClean, err := newService(db, Config{Roots: cfg.Roots, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{}})
	if err != nil {
		t.Fatalf("newService(clean): %v", err)
	}
	f.svcClean = svcClean
	return f
}

// withRunner registers the kinds and starts the real runner (the purge
// confirm-wiring tests need the claim loop).
func (f *trashFixture) withRunner() *trashFixture {
	f.t.Helper()
	f.runner = operation.NewRunner(f.db, nil)
	if err := f.svc.RegisterKinds(f.runner); err != nil {
		f.t.Fatalf("RegisterKinds: %v", err)
	}
	if err := f.runner.Start(f.t.Context()); err != nil {
		f.t.Fatalf("runner start: %v", err)
	}
	f.t.Cleanup(func() { f.runner.Stop(context.WithoutCancel(f.t.Context())) })
	return f
}

func (f *trashFixture) enable(folder string) {
	f.t.Helper()
	if err := f.svc.EnableTrash(f.t.Context(), folder, testRootID, ""); err != nil {
		f.t.Fatalf("EnableTrash: %v", err)
	}
}

// Disk helpers (same shape as filesFixture's, scoped to the trash fixture's
// view root).
func (f *trashFixture) writeRel(rel, content string) {
	f.t.Helper()
	p := filepath.Join(f.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *trashFixture) removeRel(rel string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.root, filepath.FromSlash(rel))); err != nil {
		f.t.Fatal(err)
	}
}

func (f *trashFixture) readRel(rel string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(rel)))
	if err != nil {
		f.t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func (f *trashFixture) existsRel(rel string) bool {
	_, err := os.Lstat(filepath.Join(f.root, filepath.FromSlash(rel)))
	return err == nil
}

func (f *trashFixture) identity(rel string) FileIdentity {
	f.t.Helper()
	st, err := os.Lstat(filepath.Join(f.root, filepath.FromSlash(rel)))
	if err != nil {
		f.t.Fatalf("lstat %s: %v", rel, err)
	}
	return identityOf(st)
}

// trash moves one file into the quarantine and pins the ACTIVE outcome.
func (f *trashFixture) trash(folder, rel, content string) TrashRecord {
	f.t.Helper()
	f.writeRel(rel, content)
	rec, err := f.svc.SubmitTrash(f.t.Context(), TrashRequest{RootID: testRootID, Principal: "alice", FolderUID: folder, Path: rel})
	if err != nil {
		f.t.Fatalf("SubmitTrash %s: %v", rel, err)
	}
	if rec.State != TrashActive {
		f.t.Fatalf("trash %s = %s, want ACTIVE", rel, rec.State)
	}
	return rec
}

func (f *trashFixture) row(uid string) TrashRecord {
	f.t.Helper()
	rec, found, err := f.svc.trash.GetTrash(f.t.Context(), uid)
	if err != nil || !found {
		f.t.Fatalf("load trash row %s: found=%v err=%v", uid, found, err)
	}
	return rec
}

func (f *trashFixture) rowsInState(state string) []TrashRecord {
	f.t.Helper()
	rows, err := f.svc.trash.ListTrashByState(f.t.Context(), state)
	if err != nil {
		f.t.Fatalf("list %s: %v", state, err)
	}
	return rows
}

func (f *trashFixture) slotPath(slot string) string {
	return filepath.Join(f.root, trashNamespace, slot)
}

// fileIno reports one path's inode.
func fileIno(t *testing.T, path string) int64 {
	t.Helper()
	st, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	return identityOf(st).Ino
}

// writeOrphan hand-crafts a PREPARED intent row + optional on-disk state
// (the crash-window construction: the ledger row is the starting point).
func (f *trashFixture) writeIntent(folder, rel string, srcID FileIdentity) (TrashRecord, string) {
	f.t.Helper()
	uid := ids.NewUID("tr-")
	slot := "slot-" + uid[len("tr-"):]
	slotDir := f.slotPath(slot)
	if err := os.MkdirAll(slotDir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	st, err := os.Lstat(slotDir)
	if err != nil {
		f.t.Fatal(err)
	}
	now := jsonx.FormatTime(time.Now().UTC())
	rec := TrashRecord{
		UID: uid, FolderUID: folder, Principal: "alice", RootID: testRootID, OriginRel: rel,
		SlotName: slot, SlotIno: identityOf(st).Ino, ObjectName: trashSlotObject,
		ObjectIdentity: srcID,
		DeletedAt:      now, RetentionUntil: now, State: TrashPrepared, UpdatedAt: now,
	}
	if err := f.svc.trash.InsertTrash(f.t.Context(), rec); err != nil {
		f.t.Fatalf("insert intent: %v", err)
	}
	return rec, slotDir
}

// ---------------------------------------------------------------------------
// 1. The six-state matrix (还原证据见文件头).
// ---------------------------------------------------------------------------

func TestTrashSixStateMatrix(t *testing.T) {
	// The matrix: one row per state, every classification column pinned.
	// unsettled = 未决(保留占用,可被恢复判定推进);candidate = 到期形成
	// 清理候选;decidable = 可被清空 CAS 为 RETIRING;restorable = 可恢复。
	type col struct {
		terminal, restorable, decidable, candidate bool
	}
	matrix := map[string]col{
		TrashPrepared:  {terminal: false, restorable: false, decidable: false, candidate: false},
		TrashActive:    {terminal: false, restorable: true, decidable: true, candidate: true},
		TrashRetiring:  {terminal: false, restorable: false, decidable: false, candidate: false},
		TrashRestored:  {terminal: true, restorable: false, decidable: false, candidate: false},
		TrashPurged:    {terminal: true, restorable: false, decidable: false, candidate: false},
		TrashAbandoned: {terminal: true, restorable: false, decidable: false, candidate: false},
	}
	if len(matrix) != 6 {
		t.Fatalf("matrix has %d states, want 6", len(matrix))
	}
	states := []string{TrashPrepared, TrashActive, TrashRetiring, TrashRestored, TrashPurged, TrashAbandoned}
	seen := map[string]bool{}
	for _, s := range states {
		if seen[s] {
			t.Fatalf("duplicate state %s in the vocabulary", s)
		}
		seen[s] = true
		want := matrix[s]
		if got := trashTerminal(s); got != want.terminal {
			t.Fatalf("state %s terminal = %v, want %v", s, got, want.terminal)
		}
		if got := trashRestorable(s); got != want.restorable {
			t.Fatalf("state %s restorable = %v, want %v", s, got, want.restorable)
		}
		if got := trashDecidable(s); got != want.decidable {
			t.Fatalf("state %s decidable = %v, want %v", s, got, want.decidable)
		}
		if got := trashCandidate(TrashRecord{State: s, RetentionUntil: "2000-01-01T00:00:00.000000000Z"}, "2100-01-01T00:00:00.000000000Z"); got != want.candidate {
			t.Fatalf("state %s candidate = %v, want %v", s, got, want.candidate)
		}
	}
	// A live (non-expired) ACTIVE entry never forms a candidate either.
	if trashCandidate(TrashRecord{State: TrashActive, RetentionUntil: "2900-01-01T00:00:00.000000000Z"}, "2100-01-01T00:00:00.000000000Z") {
		t.Fatal("a live ACTIVE entry forms a purge candidate; expiry forms candidates only for elapsed retention")
	}

	// The v018 DDL CHECK pins the same six words, verbatim.
	var ddl string
	for _, m := range migrations.Chain() {
		if m.Version == 18 {
			ddl = m.SQL
		}
	}
	if ddl == "" {
		t.Fatal("migration v18 is not registered")
	}
	for _, s := range states {
		if !strings.Contains(ddl, "'"+s+"'") {
			t.Fatalf("v18 DDL CHECK does not pin the state word %s", s)
		}
	}
}

// ---------------------------------------------------------------------------
// 2. MF-009 scenario ports (真盘面竖切).
// ---------------------------------------------------------------------------

// TestMF009TrashCrashWindowRecoveredAlongIntent is THE crash-window test:
// the quarantine rename happened, the durable ACTIVE receipt did not. The
// write-ahead intent survives, recovery reconciles BOTH ends and the entry
// stays restorable (旧仓 TestMF009TrashCrashWindowRecoveredAlongIntent).
func TestMF009TrashCrashWindowRecoveredAlongIntent(t *testing.T) {
	content := "mf009-crash-window"
	crash := errors.New("crash: rename landed, the receipt did not")
	f := newTrashFixture(t, Config{
		Roots: mapRootResolver{testRootID: t.TempDir()},
		Hooks: Hooks{AfterTrashRename: func(string) error { return crash }},
	})
	f.enable("folder-a")

	f.writeRel("work/a.bin", content)
	srcIno := fileIno(t, filepath.Join(f.root, "work/a.bin"))
	_, err := f.svc.SubmitTrash(t.Context(), TrashRequest{RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "work/a.bin"})
	if !errors.Is(err, crash) {
		t.Fatalf("submit err = %v, want the injected crash", err)
	}
	if f.existsRel("work/a.bin") {
		t.Fatal("source still at the origin after the interrupted trash")
	}
	rows := f.rowsInState(TrashPrepared)
	if len(rows) != 1 {
		t.Fatalf("PREPARED rows after the crash window = %d, want 1 (the write-ahead intent)", len(rows))
	}
	intent := rows[0]
	if len(f.rowsInState(TrashActive)) != 0 {
		t.Fatal("an unsettled intent is listed as ACTIVE before recovery")
	}
	// The object is in the quarantine slot named by the intent.
	if got := fileIno(t, filepath.Join(f.slotPath(intent.SlotName), intent.ObjectName)); got != srcIno {
		t.Fatalf("slot object ino = %d, want the pinned %d", got, srcIno)
	}

	rep, err := f.svcClean.RecoverTrash(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Settled) != 1 || rep.Settled[0] != intent.UID {
		t.Fatalf("recovery settled = %v, want [%s]", rep.Settled, intent.UID)
	}
	if len(rep.Uncertain) != 0 || len(rep.Intact) != 0 {
		t.Fatalf("recovery misclassified the intent: %+v", rep)
	}
	if row := f.row(intent.UID); row.State != TrashActive {
		t.Fatalf("intent state after recovery = %s, want ACTIVE (move proven along the intent)", row.State)
	}
	if f.existsRel("work/a.bin") {
		t.Fatal("recovery resurrected the source path")
	}

	// The settled entry is a REAL restorable result: byte-identical restore
	// through the authorized flow, inode preserved by the same-FS rename.
	rec, err := f.svcClean.RestoreTrash(t.Context(), "alice", intent.UID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.State != TrashRestored {
		t.Fatalf("restored row state = %s, want RESTORED", rec.State)
	}
	if got := f.readRel("work/a.bin"); got != content {
		t.Fatalf("restored bytes = %q, want %q", got, content)
	}
	if got := fileIno(t, filepath.Join(f.root, "work/a.bin")); got != srcIno {
		t.Fatalf("restored ino = %d, want the original %d (same-FS rename preserves the object)", got, srcIno)
	}
}

// TestMF009TrashIntentSettlesAlongBothEnds reconstructs the window by hand:
// intent PREPARED, the move already happened (slot object inode equals the
// pinned source inode, source end free). Recovery settles and the entry
// becomes restorable (旧仓 TestMF009TrashIntentSettlesAlongBothEnds).
func TestMF009TrashIntentSettlesAlongBothEnds(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.enable("folder-a")

	content := "moved-by-the-interrupted-attempt"
	f.writeRel("work/m.txt", content)
	srcID := f.identity("work/m.txt")
	rec, slotDir := f.writeIntent("folder-a", "work/m.txt", srcID)
	if err := os.Rename(filepath.Join(f.root, "work/m.txt"), filepath.Join(slotDir, trashSlotObject)); err != nil {
		t.Fatal(err)
	}

	rep, err := f.svc.RecoverTrash(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Settled) != 1 || rep.Settled[0] != rec.UID {
		t.Fatalf("recovery settled = %v, want [%s]", rep.Settled, rec.UID)
	}
	row := f.row(rec.UID)
	if row.State != TrashActive {
		t.Fatalf("intent state after recovery = %s, want ACTIVE", row.State)
	}
	if row.ObjectIdentity.Ino != srcID.Ino {
		t.Fatalf("settled object ino = %d, want the pinned %d", row.ObjectIdentity.Ino, srcID.Ino)
	}
	// The quarantined object was never disturbed by recovery.
	if got := fileIno(t, filepath.Join(slotDir, trashSlotObject)); got != srcID.Ino {
		t.Fatal("recovery disturbed the quarantined object")
	}
	if _, err := f.svc.RestoreTrash(t.Context(), "alice", rec.UID); err != nil {
		t.Fatal(err)
	}
	if got := f.readRel("work/m.txt"); got != content {
		t.Fatalf("restored bytes = %q", got)
	}
}

// TestMF009TrashIntentNeverReMovesRebuiltSource: a source name rebuilt by
// someone else while the intent sat unsettled is NEVER re-moved — recovery
// settles the proven move and leaves the new object alone.
func TestMF009TrashIntentNeverReMovesRebuiltSource(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.enable("folder-a")

	f.writeRel("work/r.txt", "original-object")
	srcID := f.identity("work/r.txt")
	rec, slotDir := f.writeIntent("folder-a", "work/r.txt", srcID)
	if err := os.Rename(filepath.Join(f.root, "work/r.txt"), filepath.Join(slotDir, trashSlotObject)); err != nil {
		t.Fatal(err)
	}
	// Someone rebuilds the name while the intent sits unsettled.
	f.writeRel("work/r.txt", "newer-writer")
	rebuiltIno := fileIno(t, filepath.Join(f.root, "work/r.txt"))

	rep, err := f.svc.RecoverTrash(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Settled) != 1 || rep.Settled[0] != rec.UID {
		t.Fatalf("recovery settled = %v, want [%s]", rep.Settled, rec.UID)
	}
	if row := f.row(rec.UID); row.State != TrashActive {
		t.Fatalf("intent state after recovery = %s, want ACTIVE (the original move is proven)", row.State)
	}
	if got := f.readRel("work/r.txt"); got != "newer-writer" {
		t.Fatalf("recovery moved the rebuilt source object: %q", got)
	}
	if got := fileIno(t, filepath.Join(f.root, "work/r.txt")); got != rebuiltIno {
		t.Fatal("the rebuilt object was disturbed")
	}
	if got := fileIno(t, filepath.Join(slotDir, trashSlotObject)); got != srcID.Ino {
		t.Fatal("the quarantined original was disturbed")
	}
}

// TestMF009TrashIntentSourceIntactKeepsUnsettled: the intent exists but the
// move never happened (the pinned object still sits at the source). Recovery
// must NOT settle it, NOT execute it and NOT clean the slot — the intent
// stays unsettled, the object stays at its origin, and an expired intent
// never forms a purge candidate.
func TestMF009TrashIntentSourceIntactKeepsUnsettled(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.enable("folder-a")

	f.writeRel("work/i.txt", "never-moved")
	srcID := f.identity("work/i.txt")
	rec, slotDir := f.writeIntent("folder-a", "work/i.txt", srcID)

	rep, err := f.svc.RecoverTrash(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Intact) != 1 || rep.Intact[0] != rec.UID {
		t.Fatalf("recovery intact = %v, want [%s]", rep.Intact, rec.UID)
	}
	if row := f.row(rec.UID); row.State != TrashPrepared {
		t.Fatalf("intent state after recovery = %s, want PREPARED (nothing was moved)", row.State)
	}
	if got := f.readRel("work/i.txt"); got != "never-moved" {
		t.Fatalf("recovery executed or disturbed the un-moved object: %q", got)
	}
	if _, err := os.Stat(slotDir); err != nil {
		t.Fatalf("unsettled slot was cleaned: %v", err)
	}
	if len(f.rowsInState(TrashActive)) != 0 {
		t.Fatal("unsettled intent listed as active")
	}
	// Not a purge candidate either — expired retention of an unsettled
	// intent forms nothing (到期只形成候选,且仅限 ACTIVE).
	cands, err := f.svc.ExpiryCandidates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 0 {
		t.Fatalf("unsettled intent formed an expiry candidate: %+v", cands)
	}
}

// TestMF009TrashIntentUncertainKeepsQuarantine: the slot holds SOMEONE's
// object (identity does not match the pinned source inode). Recovery keeps
// the intent unsettled and the quarantined content intact — no settle, no
// cleanup, no retention path.
func TestMF009TrashIntentUncertainKeepsQuarantine(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.enable("folder-a")

	f.writeRel("work/u.txt", "never-moved")
	slotDir := f.slotPath("slot-orphan-uncertain")
	if err := os.MkdirAll(slotDir, 0o700); err != nil {
		t.Fatal(err)
	}
	uid := ids.NewUID("tr-")
	now := jsonx.FormatTime(time.Now().UTC())
	rec := TrashRecord{
		UID: uid, FolderUID: "folder-a", Principal: "alice", RootID: testRootID, OriginRel: "work/u.txt",
		SlotName: "slot-orphan-uncertain", SlotIno: fileIno(t, slotDir), ObjectName: trashSlotObject,
		ObjectIdentity: FileIdentity{Dev: 1, Ino: 999999},
		DeletedAt:      now, RetentionUntil: now, State: TrashPrepared, UpdatedAt: now,
	}
	if err := f.svc.trash.InsertTrash(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(slotDir, trashSlotObject), []byte("whose-object"), 0o600); err != nil {
		t.Fatal(err)
	}

	rep, err := f.svc.RecoverTrash(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Uncertain) != 1 || rep.Uncertain[0] != uid {
		t.Fatalf("recovery uncertain = %v, want [%s]", rep.Uncertain, uid)
	}
	if row := f.row(uid); row.State != TrashPrepared {
		t.Fatalf("intent state after recovery = %s, want PREPARED (identity unprovable)", row.State)
	}
	b, err := os.ReadFile(filepath.Join(slotDir, trashSlotObject))
	if err != nil || string(b) != "whose-object" {
		t.Fatalf("quarantined content disturbed: %q %v", b, err)
	}
}

// TestMF009QuarantineOrphanKeptAndReported: a quarantine slot with NO ledger
// intent is kept and reported (never deleted, never adopted).
func TestMF009QuarantineOrphanKeptAndReported(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.enable("folder-a")

	orphan := filepath.Join(f.slotPath("slot-orphan"), trashSlotObject)
	if err := os.MkdirAll(orphan, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphan, "blob"), []byte("no-intent"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := f.svc.RecoverTrash(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, name := range rep.Orphans {
		if name == testRootID+"/slot-orphan" {
			found = true
		}
	}
	if !found {
		t.Fatalf("orphan quarantine slot not reported: %+v", rep.Orphans)
	}
	if _, err := os.Stat(filepath.Join(orphan, "blob")); err != nil {
		t.Fatalf("orphan quarantine object was deleted without intent evidence: %v", err)
	}
}

// TestMF009TrashIntentResumedAlongOriginalOperation: a crashed attempt left
// a PREPARED intent whose source never moved; the re-submission adopts THE
// SAME intent (same uid, same slot) — a path never owns a second intent.
func TestMF009TrashIntentResumedAlongOriginalOperation(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.enable("folder-a")

	content := "resume-along-intent"
	f.writeRel("work/res.txt", content)
	srcID := f.identity("work/res.txt")
	rec, slotDir := f.writeIntent("folder-a", "work/res.txt", srcID)

	got, err := f.svcClean.SubmitTrash(t.Context(), TrashRequest{RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "work/res.txt"})
	if err != nil {
		t.Fatalf("resubmit: %v", err)
	}
	if got.UID != rec.UID {
		t.Fatalf("resubmission minted a second intent %s; want the original %s adopted", got.UID, rec.UID)
	}
	if got.State != TrashActive {
		t.Fatalf("resumed intent state = %s, want ACTIVE", got.State)
	}
	if rows := f.rowsInState(TrashPrepared); len(rows) != 0 {
		t.Fatalf("PREPARED rows after resume: %+v", rows)
	}
	if total, err := f.svc.trash.ListTrashSlots(t.Context()); err != nil || len(total) != 1 {
		t.Fatalf("trash rows after resume = %d, want 1 (the original intent): %v", len(total), err)
	}
	if f.existsRel("work/res.txt") {
		t.Fatal("the resumed trash left the source at the origin")
	}
	if _, err := os.Stat(filepath.Join(slotDir, trashSlotObject)); err != nil {
		t.Fatalf("the resumed move did not land in the ORIGINAL slot: %v", err)
	}
}

// TestMF009TrashIntentUnadoptableRefuses: a PREPARED intent that is NOT
// provably un-executed (foreign object in the slot) refuses a stacked
// submission instead of minting a second intent.
func TestMF009TrashIntentUnadoptableRefuses(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.enable("folder-a")

	f.writeRel("work/x.txt", "original")
	srcID := f.identity("work/x.txt")
	rec, slotDir := f.writeIntent("folder-a", "work/x.txt", srcID)
	// The slot already holds an object (someone's, or a partial move).
	if err := os.WriteFile(filepath.Join(slotDir, trashSlotObject), []byte("whose"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := f.svcClean.SubmitTrash(t.Context(), TrashRequest{RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "work/x.txt"})
	if !errs.Is(err, CodeTrashUnsettled) {
		t.Fatalf("resubmit err = %v, want TRASH_UNSETTLED", err)
	}
	if row := f.row(rec.UID); row.State != TrashPrepared {
		t.Fatalf("intent state = %s, want PREPARED", row.State)
	}
	if got := f.readRel("work/x.txt"); got != "original" {
		t.Fatalf("the refused submission disturbed the source: %q", got)
	}
}

// TestTrashRenameFailureSettlesAbandoned: a rename failure is authoritative
// — nothing moved — and settles the intent ABANDONED with the slot removed
// and the source still at its origin.
func TestTrashRenameFailureSettlesAbandoned(t *testing.T) {
	fail := errors.New("injected rename failure")
	f := newTrashFixture(t, Config{
		Roots: mapRootResolver{testRootID: t.TempDir()},
		Hooks: Hooks{BeforeTrashRename: func(string) error { return fail }},
	})
	f.enable("folder-a")

	f.writeRel("work/gone.txt", "stays-here")
	_, err := f.svc.SubmitTrash(t.Context(), TrashRequest{RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "work/gone.txt"})
	if err == nil || !strings.Contains(err.Error(), "ABANDONED") {
		t.Fatalf("submit err = %v, want the ABANDONED wrap", err)
	}
	rows := f.rowsInState(TrashAbandoned)
	if len(rows) != 1 {
		t.Fatalf("ABANDONED rows = %d, want 1", len(rows))
	}
	if rows[0].ErrorCode != CodeIOError {
		t.Fatalf("ABANDONED code = %s, want %s", rows[0].ErrorCode, CodeIOError)
	}
	if got := f.readRel("work/gone.txt"); got != "stays-here" {
		t.Fatalf("the source moved despite the authoritative failure: %q", got)
	}
	if _, err := os.Stat(f.slotPath(rows[0].SlotName)); !os.IsNotExist(err) {
		t.Fatalf("the failed slot survived: %v", err)
	}
}

// TestRestoreRefusesNonActiveAndOccupied: the state matrix's restore column
// against live rows, and the name-conflict handling (§6.3: 恢复时处理名称
// 冲突 — no-replace refusal, entry stays ACTIVE, object intact).
func TestRestoreRefusesNonActiveAndOccupied(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.enable("folder-a")

	rec := f.trash("folder-a", "work/live.txt", "quarantined")

	// Occupied destination: typed refusal, entry stays ACTIVE, quarantined
	// object untouched.
	f.writeRel("work/live.txt", "new-occupant")
	_, err := f.svc.RestoreTrash(t.Context(), "alice", rec.UID)
	if !errs.Is(err, CodeTargetOccupied) {
		t.Fatalf("restore err = %v, want TARGET_OCCUPIED", err)
	}
	if row := f.row(rec.UID); row.State != TrashActive {
		t.Fatalf("entry state after occupied restore = %s, want ACTIVE", row.State)
	}
	if got := f.readRel("work/live.txt"); got != "new-occupant" {
		t.Fatal("restore overwrote the occupant")
	}
	b, err := os.ReadFile(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject))
	if err != nil || string(b) != "quarantined" {
		t.Fatalf("quarantined object disturbed: %q %v", b, err)
	}

	// Free the name: the restore succeeds and closes the row (RESTORED).
	f.removeRel("work/live.txt")
	if _, err := f.svc.RestoreTrash(t.Context(), "alice", rec.UID); err != nil {
		t.Fatal(err)
	}
	if row := f.row(rec.UID); row.State != TrashRestored {
		t.Fatalf("restored state = %s, want RESTORED", row.State)
	}
	// A terminal row refuses a second restore.
	_, err = f.svc.RestoreTrash(t.Context(), "alice", rec.UID)
	if !errs.Is(err, CodeTrashNotActive) {
		t.Fatalf("second restore err = %v, want TRASH_NOT_ACTIVE", err)
	}

	// A PREPARED intent is not a restorable entry.
	intent, _ := f.writeIntent("folder-a", "work/intent.txt", FileIdentity{Dev: 1, Ino: 4242})
	_, err = f.svc.RestoreTrash(t.Context(), "alice", intent.UID)
	if !errs.Is(err, CodeTrashUnsettled) {
		t.Fatalf("PREPARED restore err = %v, want TRASH_UNSETTLED", err)
	}
}

// TestRestoreCrashWindowSettlesRestoredAlongBothEnds: the restore rename
// happened, the RESTORED receipt did not. Recovery re-derives the fact from
// the dual-end evidence (slot empty + source carries the full pinned anchor)
// and books it — 补记已证事实,零文件变更.
func TestRestoreCrashWindowSettlesRestoredAlongBothEnds(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.enable("folder-a")

	rec := f.trash("folder-a", "work/back.txt", "restore-crash")
	srcIno := fileIno(t, filepath.Join(f.slotPath(rec.SlotName), trashSlotObject))
	// Simulate the interrupted restore: the rename took effect, nothing else.
	if err := os.Rename(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject), filepath.Join(f.root, "work/back.txt")); err != nil {
		t.Fatal(err)
	}

	rep, err := f.svc.RecoverTrash(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.RestoredEquiv) != 1 || rep.RestoredEquiv[0] != rec.UID {
		t.Fatalf("recovery restored-equiv = %v, want [%s]", rep.RestoredEquiv, rec.UID)
	}
	if row := f.row(rec.UID); row.State != TrashRestored {
		t.Fatalf("row state = %s, want RESTORED (补记)", row.State)
	}
	if got := f.readRel("work/back.txt"); got != "restore-crash" {
		t.Fatalf("source content = %q", got)
	}
	if got := fileIno(t, filepath.Join(f.root, "work/back.txt")); got != srcIno {
		t.Fatal("recovery disturbed the restored object")
	}
}

// TestExpiryFormsCandidatesOnly: elapsed retention reports candidates and
// deletes NOTHING (到期只形成候选;删除范围只由确认的清空 Operation 授权).
func TestExpiryFormsCandidatesOnly(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}, TrashRetention: -time.Second}) // already expired
	f.enable("folder-a")

	a := f.trash("folder-a", "work/old-a.txt", "expired-a")
	b := f.trash("folder-a", "work/old-b.txt", "expired-b")

	cands, err := f.svc.ExpiryCandidates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	uids := map[string]bool{}
	for _, c := range cands {
		uids[c.UID] = true
	}
	if !uids[a.UID] || !uids[b.UID] {
		t.Fatalf("expiry candidates = %+v, want both entries", cands)
	}
	// Nothing was deleted: the rows are ACTIVE, the objects sit in their
	// slots, the sources stay gone.
	for _, rec := range []TrashRecord{a, b} {
		if row := f.row(rec.UID); row.State != TrashActive {
			t.Fatalf("expired entry %s = %s, want ACTIVE (no auto-delete)", rec.UID, row.State)
		}
		if _, err := os.Stat(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject)); err != nil {
			t.Fatalf("expired entry's object was removed: %v", err)
		}
	}

	// Fresh retention: no candidates at all.
	f2 := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}, TrashRetention: time.Hour})
	f2.enable("folder-a")
	f2.trash("folder-a", "work/fresh.txt", "fresh")
	cands, err = f2.svc.ExpiryCandidates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 0 {
		t.Fatalf("live retention produced candidates: %+v", cands)
	}
}

// TestTrashPolicyGate: SharedFolder enablement is fail-closed — no policy
// row, a disabled row, or a path outside the anchor all refuse typed
// (启用开关存 Files 域 file_trash_policies,裁决见 trash.go 头注).
func TestTrashPolicyGate(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.writeRel("docs/a.txt", "content")
	req := TrashRequest{RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "docs/a.txt"}

	// No policy row = not enabled.
	if _, err := f.svc.SubmitTrash(t.Context(), req); !errs.Is(err, CodeTrashDisabled) {
		t.Fatalf("no-policy err = %v, want TRASH_DISABLED", err)
	}
	// Explicitly disabled.
	if err := f.svc.DisableTrash(t.Context(), "folder-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitTrash(t.Context(), req); !errs.Is(err, CodeTrashDisabled) {
		t.Fatalf("disabled err = %v, want TRASH_DISABLED", err)
	}
	// Enabled with an anchor: outside paths refuse, inside paths pass.
	if err := f.svc.EnableTrash(t.Context(), "folder-a", testRootID, "docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitTrash(t.Context(), TrashRequest{RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "other/b.txt"}); !errs.Is(err, CodeTrashDisabled) {
		t.Fatalf("outside-anchor err = %v, want TRASH_DISABLED", err)
	}
	f.writeRel("docs/b.txt", "inside")
	rec, err := f.svc.SubmitTrash(t.Context(), TrashRequest{RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "docs/b.txt"})
	if err != nil || rec.State != TrashActive {
		t.Fatalf("inside-anchor submit = %v/%s, want ACTIVE", err, rec.State)
	}
}
