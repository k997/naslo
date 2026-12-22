package files

// recovery_nx0376_test.go — NX-0376 恢复 21 场景的形状测试移植
// (旧仓 internal/domains/files/recovery_redrive_test.go 的 21 个钉测,逐场景
// 构造崩溃点 + 断言恢复后状态;文件级操作用真临时目录真文件)。
//
// 场景 → naslo 落位映射(旧 action 词汇 → naslo 三类批 kind):
//
//	 1 CopyDestDurableRecordedAsDone   → ①  (copy 补记:DEST_DURABLE 收据)
//	 2 SameFsMoveProvenByInode         → ②  (move 补记:同 FS inode 锚)
//	 3 SameFsMoveForeignDestination    → ③  (move 未决:目的端异主 inode)
//	 4 SameFsMoveNotExecutedResumes    → ④  (move 续做:锚定源仍在)
//	 5 ResumeRefusedByCurrentAuthz     → ⑤  (当前授权拒绝续做 → 未决挂起)
//	 6 CopyNotExecutedResumes          → ⑥  (copy 续做:完整协议从头执行)
//	 7 DestStagedPublishResumes        → ⑦  (copy 续做:staged 发布窗口)
//	 8 DestStagedPresentStaysUncertain → ⑧  (REPLACE 非豁免:未知发布不覆盖)
//	 9 RenameStaysUndecided            → ⑨  (无锚 item 不可判 → 未决)
//	10 TrashRecoveredAlongIntent       → ⑩  (delete 沿证据续做)
//	11 TrashMovePendingStaysUndecided  → ⑪  (无证据 delete 源失踪 → 未决)
//	12 MkdirResumesAlongEEXIST         → ⑫  (补记:目标已存在且 digest 匹配)
//	13 SourceDeleteResumed             → ⑬  (move 删源分支 a:续做条件删)
//	14 DeleteUnstartedResumed          → ⑭  (同分支:DEST_DURABLE 起步)
//	15 SourceReplacedKeepsStandIn      → ⑮  (删前重证失败:保留源+未决)
//	16 SourceAbsentStaysUndecided      → ⑯  (源失踪归属不可证 → 未决)
//	17 TaskAggregatesPartial            → ⑰ (混合结果如实投影,不造成功)
//	18 RecoveryIsIdempotent             → ⑱ (二次 pass 零变化,未决保持未决)
//	19 CrossFsStagedPublishResumes      → ⑲ (跨 FS copy 形:staged→publish→删源)
//	20 MidRunSourceTamperKeepsSource    → ⑳ (move 中篡改源 mtime:保留源+未决)
//	21 VerifyCoversOnlyAcceptedItems    → 㑑 (verify 只查 DONE 项,不扫树)
//
// 四分支(architecture.md §9 恢复表)在断言里的对应:补记 = 断言 DONE 且
// 文件字节零变更;续做 = 断言 DONE 且效果由恢复执行;未决 = 断言
// UNRESOLVED + COMMIT_UNCERTAIN/具体码 + 文件未被触碰。

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func itemsOf(t *testing.T, f *filesFixture, batch string) []ItemRecord {
	t.Helper()
	items, err := f.svc.Ledger().Items(t.Context(), batch)
	if err != nil {
		t.Fatalf("load items: %v", err)
	}
	return items
}

func redrive(t *testing.T, f *filesFixture, batch string) (Result, error) {
	t.Helper()
	return f.svc.RedriveBatch(t.Context(), batch)
}

func requireUnresolved(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, errUnresolved) {
		t.Fatalf("err = %v, want errUnresolved", err)
	}
}

// ---------------------------------------------------------------------------
// ① TestRecoveryCopyDestDurableRecordedAsDone — 补记
// 崩溃落在 DEST_DURABLE 回执之后、DONE CAS 之前:visible+durable+发布身份
// 全部持久,恢复只补记真实结果,不产生文件变更。
// ---------------------------------------------------------------------------

func TestRecoveryCopyDestDurableRecordedAsDone(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "durable-receipt-survived-the-crash"
	f.writeRel(t, "work/src.bin", content)
	f.mkdirRel(t, "out")
	f.writeRel(t, "out/src.bin", content) // the crash landed the publish
	srcID := f.identity(t, "work/src.bin")
	destID := f.identity(t, "out/src.bin")

	batch := testBatchUID()
	it := item(KindCopy, "work/src.bin", "out/src.bin")
	it.State = StateDestDurable
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	it.DestIdentity, it.HasDestIdentity = destID, true
	it.Digest = sha256hex(content)
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("proven-durable item after recovery = %+v, want DONE", items)
	}
	if res.Done != 1 || res.Failed != 0 || res.Unresolved != 0 {
		t.Fatalf("result = %+v, want done=1", res)
	}
	if got := f.readRel(t, "out/src.bin"); got != content {
		t.Fatalf("destination disturbed by recovery: %q", got)
	}
	if got := f.readRel(t, "work/src.bin"); got != content {
		t.Fatalf("source disturbed by recovery: %q", got)
	}
}

// ---------------------------------------------------------------------------
// ② TestRecoverySameFsMoveProvenByInode — 补记(inode 锚)
// 崩溃落在 rename 之后、回执之前:同 FS rename 保 inode,目的端 inode ==
// 钉扎的源 inode 即对象同一性证明;恢复只落回执,绝不把对象搬回去。
// ---------------------------------------------------------------------------

func TestRecoverySameFsMoveProvenByInode(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "renamed-before-the-crash-landed"
	f.writeRel(t, "work/move.txt", content)
	f.mkdirRel(t, "out")
	srcID := f.identity(t, "work/move.txt")
	f.renameRel(t, "work/move.txt", "out/move.txt")
	destID := f.identity(t, "out/move.txt")
	if !destID.SameObject(srcID) {
		skipInodeAnchorUnavailable(t) // 逐字同语义的缺席出口 + 聚合登记(naslo-yibjk)
	}

	batch := testBatchUID()
	it := item(KindMove, "work/move.txt", "out/move.txt")
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("proven move after recovery = %+v, want DONE", items)
	}
	if !items[0].HasDestIdentity || !items[0].DestIdentity.SameObject(srcID) {
		t.Fatalf("published identity = %+v, want the pinned inode %v", items[0].DestIdentity, srcID)
	}
	if res.Done != 1 {
		t.Fatalf("result = %+v, want done=1", res)
	}
	if got := f.readRel(t, "out/move.txt"); got != content {
		t.Fatalf("destination disturbed by recovery: %q", got)
	}
	if f.existsRel("work/move.txt") {
		t.Fatal("recovery moved the object back or duplicated it")
	}
	// 二次 pass: 终态事实不被重跑(NX-0376 VF-14 形状)。
	if res2, err := redrive(t, f, batch); err != nil || res2.Done != 1 {
		t.Fatalf("second pass = %+v, %v; want unchanged done=1", res2, err)
	}
}

// ---------------------------------------------------------------------------
// ③ TestRecoverySameFsMoveForeignDestinationStaysUndecided — 未决
// 目的端站着异主对象、钉扎的源 inode 不在那里:归属不可证,永不提升 DONE,
// 也不动那个对象。
// ---------------------------------------------------------------------------

func TestRecoverySameFsMoveForeignDestinationStaysUndecided(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "someone-else-lives-here-now"
	f.writeRel(t, "work/orig.txt", content)
	f.mkdirRel(t, "out")
	f.writeRel(t, "out/orig.txt", "foreign") // a foreign object holds the dest name
	foreignID := f.identity(t, "out/orig.txt")
	f.removeRel(t, "work/orig.txt") // the pinned source is gone

	batch := testBatchUID()
	it := item(KindMove, "work/orig.txt", "out/orig.txt")
	it.SrcIdentity = FileIdentity{Dev: foreignID.Dev, Ino: foreignID.Ino + 9999, MtimeNs: 12345, Size: int64(len(content))}
	it.HasSrcIdentity = true
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	requireUnresolved(t, err)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved {
		t.Fatalf("unjudgeable move after recovery = %+v, want UNRESOLVED", items)
	}
	if items[0].ErrorCode != CodeCommitUncertain {
		t.Fatalf("judgement code = %q, want COMMIT_UNCERTAIN", items[0].ErrorCode)
	}
	if res.Unresolved != 1 || res.Done != 0 {
		t.Fatalf("result = %+v, want unresolved=1", res)
	}
	if got := f.readRel(t, "out/orig.txt"); got != "foreign" {
		t.Fatalf("the foreign object was touched: %q", got)
	}
}

// ---------------------------------------------------------------------------
// ④ TestRecoverySameFsMoveNotExecutedResumes — 续做
// 钉扎对象仍在源、目的端空闲:rename 可证未执行,恢复按当前授权续做同一
// 动作,落 DONE。
// ---------------------------------------------------------------------------

func TestRecoverySameFsMoveNotExecutedResumes(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "never-renamed-before-the-crash"
	f.writeRel(t, "work/pending.txt", content)
	f.mkdirRel(t, "out")
	srcID := f.identity(t, "work/pending.txt")

	batch := testBatchUID()
	it := item(KindMove, "work/pending.txt", "out/pending.txt")
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("resumed move after recovery = %+v, want DONE", items)
	}
	if res.Done != 1 {
		t.Fatalf("result = %+v, want done=1", res)
	}
	if got := f.readRel(t, "out/pending.txt"); got != content {
		t.Fatalf("resumed bytes = %q, want %q", got, content)
	}
	if f.existsRel("work/pending.txt") {
		t.Fatal("the source survived the resumed move")
	}
}

// ---------------------------------------------------------------------------
// ⑤ TestRecoveryResumeRefusedByCurrentAuthorization — 未决挂起
// 可证未执行但当前授权拒绝:续做不获准,一个字节都不动;item 保持 PENDING
// 并留下持久可追溯的拒绝记录,下一轮授权满足时按同一证据行续做。
// ---------------------------------------------------------------------------

func TestRecoveryResumeRefusedByCurrentAuthorization(t *testing.T) {
	f := newFilesFixture(t, Config{Authorizer: refusingAuthorizer{}})
	content := "authorization-no-longer-holds"
	f.writeRel(t, "work/auth.txt", content)
	f.mkdirRel(t, "out")
	srcID := f.identity(t, "work/auth.txt")

	batch := testBatchUID()
	it := item(KindMove, "work/auth.txt", "out/auth.txt")
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	requireUnresolved(t, err)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StatePending {
		t.Fatalf("refused resume left = %+v, want the item undecided (PENDING, nothing executed)", items)
	}
	if items[0].ErrorCode != CodePermissionDenied {
		t.Fatalf("refusal record = %q, want PERMISSION_DENIED", items[0].ErrorCode)
	}
	if res.Unresolved != 1 || res.Pending != 0 || res.Done != 0 {
		// naslo-lg7w: buckets are exclusive — the denied PENDING item counts
		// as Unresolved alone (Total == Done+Failed+Unresolved+Pending).
		t.Fatalf("result = %+v, want unresolved=1 pending=0 done=0", res)
	}
	if f.existsRel("out/auth.txt") {
		t.Fatal("the refused resume executed anyway")
	}
	if got := f.readRel(t, "work/auth.txt"); got != content {
		t.Fatalf("source disturbed: %q", got)
	}
}

// ---------------------------------------------------------------------------
// ⑥ TestRecoveryCopyNotExecutedResumes — 续做(完整协议)
// PENDING copy:源锚定且未动、目的端空闲 → 从头走完整协议(staging→digest
// →publish→fsync→DONE)。
// ---------------------------------------------------------------------------

func TestRecoveryCopyNotExecutedResumes(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "copy-never-started-before-the-crash"
	f.writeRel(t, "work/cp.bin", content)
	f.mkdirRel(t, "out")
	srcID := f.identity(t, "work/cp.bin")

	batch := testBatchUID()
	it := item(KindCopy, "work/cp.bin", "out/cp.bin")
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("resumed copy after recovery = %+v, want DONE", items)
	}
	if res.Done != 1 {
		t.Fatalf("result = %+v, want done=1", res)
	}
	if got := f.readRel(t, "out/cp.bin"); got != content {
		t.Fatalf("published bytes = %q, want %q", got, content)
	}
	if got := f.readRel(t, "work/cp.bin"); got != content {
		t.Fatalf("source disturbed by a copy: %q", got)
	}
	// 执行后不留 staging 残骸。
	if _, err := os.Lstat(f.stagingPath(batch, "part-0.bin")); !os.IsNotExist(err) {
		t.Fatalf("staging survived the finished publish: %v", err)
	}
}

// ---------------------------------------------------------------------------
// ⑦ TestRecoveryDestStagedPublishResumes — 续做(发布窗口)
// 崩溃落在发布窗口内:staging 完好、目的端未发布。恢复沿原协议完成发布
// (digest 核证 + 源一致性 + 原子 publish),落 DEST_DURABLE → DONE。
// ---------------------------------------------------------------------------

func TestRecoveryDestStagedPublishResumes(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "staged-but-never-renamed-into-place"
	f.writeRel(t, "work/staged.bin", content)
	f.mkdirRel(t, "out")
	srcID := f.identity(t, "work/staged.bin")

	batch := testBatchUID()
	f.writeStaging(t, batch, "part-0.bin", content)
	it := item(KindCopy, "work/staged.bin", "out/staged.bin")
	it.State = StateStaged
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	it.Digest = sha256hex(content)
	it.StagingDir, it.StagingFile = batch, "part-0.bin"
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("resumed publish after recovery = %+v, want DONE", items)
	}
	if res.Done != 1 {
		t.Fatalf("result = %+v, want done=1", res)
	}
	if got := f.readRel(t, "out/staged.bin"); got != content {
		t.Fatalf("published bytes = %q, want %q", got, content)
	}
	if _, err := os.Lstat(f.stagingPath(batch, "part-0.bin")); !os.IsNotExist(err) {
		t.Fatal("the item's staging survived the finished publish")
	}
}

// ---------------------------------------------------------------------------
// ⑧ TestRecoveryDestStagedPresentStaysUncertain — 未决(REPLACE 非豁免)
// 目的端被某对象占据而 item 处于 STAGED:本次发布是否落地不可证;REPLACE
// 的"重新 pin / 自家发布"不豁免,未知发布绝不再次覆盖 —— 保持未决。
// ---------------------------------------------------------------------------

func TestRecoveryDestStagedPresentStaysUncertain(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "replace-target-content"
	f.writeRel(t, "work/rp.bin", content)
	f.mkdirRel(t, "out")
	f.writeRel(t, "out/rp.bin", "occupied") // unattributable occupant

	batch := testBatchUID()
	f.writeStaging(t, batch, "part-0.bin", content)
	it := item(KindCopy, "work/rp.bin", "out/rp.bin")
	it.State = StateStaged
	it.SrcIdentity, it.HasSrcIdentity = f.identity(t, "work/rp.bin"), true
	it.Digest = sha256hex(content)
	it.StagingDir, it.StagingFile = batch, "part-0.bin"
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	requireUnresolved(t, err)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved {
		t.Fatalf("unjudgeable publish after recovery = %+v, want UNRESOLVED", items)
	}
	if items[0].ErrorCode != CodeCommitUncertain {
		t.Fatalf("judgement code = %q, want COMMIT_UNCERTAIN", items[0].ErrorCode)
	}
	if res.Unresolved != 1 {
		t.Fatalf("result = %+v, want unresolved=1", res)
	}
	if got := f.readRel(t, "out/rp.bin"); got != "occupied" {
		t.Fatalf("the occupying entry was overwritten: %q", got)
	}
	if got := f.readRel(t, "work/rp.bin"); got != content {
		t.Fatalf("source disturbed: %q", got)
	}
}

// ---------------------------------------------------------------------------
// ⑨ TestRecoveryUnanchoredMoveStaysUndecided — 未决(无锚)
// rename 形状:证据行没钉任何对象身份(dev/ino 缺席)→ 效果与未执行都不可
// 证。不重执行、不补造 —— 未决 + COMMIT_UNCERTAIN。
// ---------------------------------------------------------------------------

func TestRecoveryUnanchoredMoveStaysUndecided(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "renamed-where-no-anchor-was-pinned"
	f.writeRel(t, "work/ren.txt", content)
	f.mkdirRel(t, "out")
	f.renameRel(t, "work/ren.txt", "out/ren.txt") // crash window: already renamed

	batch := testBatchUID()
	it := item(KindMove, "work/ren.txt", "out/ren.txt")
	// No HasSrcIdentity: the rename protocol records none before its DONE.
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	requireUnresolved(t, err)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved {
		t.Fatalf("unanchored move after recovery = %+v, want UNRESOLVED", items)
	}
	if items[0].ErrorCode != CodeCommitUncertain {
		t.Fatalf("judgement code = %q, want COMMIT_UNCERTAIN", items[0].ErrorCode)
	}
	if res.Unresolved != 1 {
		t.Fatalf("result = %+v, want unresolved=1", res)
	}
	if got := f.readRel(t, "out/ren.txt"); got != content {
		t.Fatalf("destination disturbed: %q", got)
	}
}

// ---------------------------------------------------------------------------
// ⑩ TestRecoveryDeleteAlongEvidenceResumes — 续做(delete)
// PENDING delete,锚定源还在:沿证据续做删除(unlink + 父目录 fsync)→ DONE。
// ---------------------------------------------------------------------------

func TestRecoveryDeleteAlongEvidenceResumes(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "delete-resumed-along-the-evidence"
	f.writeRel(t, "work/t.txt", content)
	srcID := f.identity(t, "work/t.txt")

	batch := testBatchUID()
	it := item(KindDelete, "work/t.txt", "")
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("delete item after recovery = %+v, want DONE", items)
	}
	if res.Done != 1 {
		t.Fatalf("result = %+v, want done=1", res)
	}
	if f.existsRel("work/t.txt") {
		t.Fatal("the resumed delete did not run")
	}
}

// ---------------------------------------------------------------------------
// ⑪ TestRecoveryDeleteWithoutEvidenceStaysUndecided — 未决
// 源已不在,删除归属不可证:不凭 absence 判 DONE —— 未决 + COMMIT_UNCERTAIN。
// ---------------------------------------------------------------------------

func TestRecoveryDeleteWithoutEvidenceStaysUndecided(t *testing.T) {
	f := newFilesFixture(t, Config{})
	f.writeRel(t, "work/nointent.txt", "no-intent-no-resume")
	srcID := f.identity(t, "work/nointent.txt")
	f.removeRel(t, "work/nointent.txt") // the crash left no attributable state

	batch := testBatchUID()
	it := item(KindDelete, "work/nointent.txt", "")
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	requireUnresolved(t, err)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved {
		t.Fatalf("unattributable delete after recovery = %+v, want UNRESOLVED", items)
	}
	if items[0].ErrorCode != CodeCommitUncertain {
		t.Fatalf("judgement code = %q, want COMMIT_UNCERTAIN", items[0].ErrorCode)
	}
	if res.Unresolved != 1 {
		t.Fatalf("result = %+v, want unresolved=1", res)
	}
}

// ---------------------------------------------------------------------------
// ⑫ TestRecoveryIdempotentResumeProvesExistingDest — 补记(目标已存在)
// 崩溃已把内容写到目的端:STAGED item 的 staging 丢了,但目的端存在且
// digest 与 staged 证据一致 → 可证完成,补记 DONE,零文件变更。
// ---------------------------------------------------------------------------

func TestRecoveryIdempotentResumeProvesExistingDest(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "crash-already-created-the-destination"
	f.writeRel(t, "work/mk.bin", content)
	f.mkdirRel(t, "out")
	f.writeRel(t, "out/mk.bin", content) // created by the crash, content matches

	batch := testBatchUID()
	it := item(KindCopy, "work/mk.bin", "out/mk.bin")
	it.State = StateStaged
	it.SrcIdentity, it.HasSrcIdentity = f.identity(t, "work/mk.bin"), true
	it.Digest = sha256hex(content)
	it.StagingDir, it.StagingFile = batch, "part-0.bin" // staging dir never created
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("proven-existing-destination item after recovery = %+v, want DONE", items)
	}
	if res.Done != 1 {
		t.Fatalf("result = %+v, want done=1", res)
	}
	if got := f.readRel(t, "out/mk.bin"); got != content {
		t.Fatalf("destination content disturbed: %q", got)
	}
}

// ---------------------------------------------------------------------------
// ⑬⑭ TestRecoverySourceDeleteResumed / DeleteUnstartedResumed — 删源分支 a
// 目的 durable 已证 + 同一源仍在 + 授权:条件删源续做(unlink + 父 fsync)
// → DONE。DEST_DURABLE(delete 未开始)与 DELETE_PENDING(窗口已开)同分支。
// ---------------------------------------------------------------------------

func moveDeleteFixture(t *testing.T, batch, itemState string) (*filesFixture, FileIdentity, FileIdentity, string) {
	t.Helper()
	f := newFilesFixture(t, Config{})
	content := "destination-durable-source-pending"
	f.writeRel(t, "work/src.txt", content)
	f.mkdirRel(t, "out")
	f.writeRel(t, "out/src.txt", content)
	srcID := f.identity(t, "work/src.txt")
	destID := f.identity(t, "out/src.txt")

	it := item(KindMove, "work/src.txt", "out/src.txt")
	it.State = itemState
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	it.DestIdentity, it.HasDestIdentity = destID, true
	it.Digest = sha256hex(content)
	insertCrash(t, f, batch, it)
	return f, srcID, destID, content
}

func TestRecoverySourceDeleteResumed(t *testing.T) {
	batch := testBatchUID()
	f, _, _, content := moveDeleteFixture(t, batch, StateDeletePending)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("resumed delete after recovery = %+v, want DONE", items)
	}
	if res.Done != 1 {
		t.Fatalf("result = %+v, want done=1", res)
	}
	if f.existsRel("work/src.txt") {
		t.Fatal("the conditional delete did not run")
	}
	if got := f.readRel(t, "out/src.txt"); got != content {
		t.Fatal("the durable destination vanished")
	}
}

func TestRecoveryDeleteUnstartedResumed(t *testing.T) {
	batch := testBatchUID()
	f, _, _, content := moveDeleteFixture(t, batch, StateDestDurable)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("delete-never-started item after recovery = %+v, want DONE", items)
	}
	if res.Done != 1 {
		t.Fatalf("result = %+v, want done=1", res)
	}
	if f.existsRel("work/src.txt") {
		t.Fatal("the conditional delete did not run")
	}
	if got := f.readRel(t, "out/src.txt"); got != content {
		t.Fatal("the durable destination vanished")
	}
}

// ---------------------------------------------------------------------------
// ⑮ TestRecoverySourceReplacedKeepsStandIn — 删前重证(inode)
// 源名字下站着替换对象(新 inode):重证失败 → 保留替代对象,item 未决
// (SOURCE_CHANGED),绝不盲删。
// ---------------------------------------------------------------------------

func TestRecoverySourceReplacedKeepsStandIn(t *testing.T) {
	batch := testBatchUID()
	f, _, _, _ := moveDeleteFixture(t, batch, StateDeletePending)
	// Replace the source with a stand-in object (remove + create = new inode).
	f.removeRel(t, "work/src.txt")
	f.writeRel(t, "work/src.txt", "stand-in")

	res, err := redrive(t, f, batch)
	requireUnresolved(t, err)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved {
		t.Fatalf("source-replaced delete after recovery = %+v, want UNRESOLVED (source retained)", items)
	}
	if items[0].ErrorCode != CodeSourceChanged {
		t.Fatalf("judgement code = %q, want SOURCE_CHANGED", items[0].ErrorCode)
	}
	if got := f.readRel(t, "work/src.txt"); got != "stand-in" {
		t.Fatalf("the stand-in object was deleted: %q", got)
	}
	if res.Unresolved != 1 {
		t.Fatalf("result = %+v, want unresolved=1", res)
	}
}

// ---------------------------------------------------------------------------
// ⑯ TestRecoverySourceAbsentStaysUndecided — 未决(删源归属)
// 源不在且删除归属不可证:不凭 absence 判 DONE,也不声称源仍被保留。
// item 持久 UNRESOLVED(COMMIT_UNCERTAIN),目的端 durable 副本保留。
// ---------------------------------------------------------------------------

func TestRecoverySourceAbsentStaysUndecided(t *testing.T) {
	batch := testBatchUID()
	f, _, _, content := moveDeleteFixture(t, batch, StateDeletePending)
	f.removeRel(t, "work/src.txt") // external deletion, attribution unprovable

	res, err := redrive(t, f, batch)
	requireUnresolved(t, err)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved {
		t.Fatalf("absent-source item after recovery = %+v, want UNRESOLVED", items)
	}
	if items[0].ErrorCode != CodeCommitUncertain {
		t.Fatalf("judgement code = %q, want COMMIT_UNCERTAIN", items[0].ErrorCode)
	}
	if res.Unresolved != 1 {
		t.Fatalf("result = %+v, want unresolved=1", res)
	}
	if got := f.readRel(t, "out/src.txt"); got != content {
		t.Fatal("the durable destination vanished")
	}
}

// ---------------------------------------------------------------------------
// ⑰ TestRecoveryMixedOutcomeAggregates — 如实聚合
// 崩溃前一项已 FAILED、一项已证完成:聚合结果如实投影(不造假成功,也不把
// DONE 拖成 FAILED)。
// ---------------------------------------------------------------------------

func TestRecoveryMixedOutcomeAggregates(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "mixed-outcome-task"
	f.writeRel(t, "work/mix.bin", content)
	f.mkdirRel(t, "out")
	f.writeRel(t, "out/mix.bin", content)

	batch := testBatchUID()
	gone := item(KindCopy, "work/gone.bin", "out/gone.bin")
	gone.SrcIdentity = FileIdentity{Dev: 1, Ino: 1, MtimeNs: 1, Size: 1}
	gone.HasSrcIdentity = true // anchored, but the file is absent on disk
	done := item(KindCopy, "work/mix.bin", "out/mix.bin")
	done.State = StateDestDurable
	done.SrcIdentity, done.HasSrcIdentity = f.identity(t, "work/mix.bin"), true
	done.DestIdentity, done.HasDestIdentity = f.identity(t, "out/mix.bin"), true
	insertCrash(t, f, batch, gone, done)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("mixed pass must not report unresolved: %v", err)
	}
	if res.Done != 1 || res.Failed != 1 || res.Total != 2 {
		t.Fatalf("result = %+v, want done=1 failed=1", res)
	}
	if len(res.FailedItems) != 1 || res.FailedItems[0].Code != CodeSourceMissing {
		t.Fatalf("failed projection = %+v, want one SOURCE_MISSING", res.FailedItems)
	}
	items := itemsOf(t, f, batch)
	if items[0].State != StateFailed || items[1].State != StateDone {
		t.Fatalf("item states after recovery = %s, %s", items[0].State, items[1].State)
	}
}

// ---------------------------------------------------------------------------
// ⑱ TestRecoveryRecoveryIsIdempotent — 二次 pass
// 不可判 item(目的端被占、staging 已失):第一 pass 判 UNRESOLVED;第二
// pass 形状完全一致:未决保持未决,零新增副作用(VF-14)。
// ---------------------------------------------------------------------------

func TestRecoveryRecoveryIsIdempotent(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "second-pass-same-boundary"
	f.writeRel(t, "work/idem.bin", content)
	f.mkdirRel(t, "out")
	f.writeRel(t, "out/idem.bin", "occupied")

	batch := testBatchUID()
	it := item(KindCopy, "work/idem.bin", "out/idem.bin")
	it.State = StateStaged
	it.SrcIdentity, it.HasSrcIdentity = f.identity(t, "work/idem.bin"), true
	it.Digest = sha256hex(content)
	it.StagingDir, it.StagingFile = batch, "part-0.bin" // staging never exists on disk
	insertCrash(t, f, batch, it)

	res1, err := redrive(t, f, batch)
	requireUnresolved(t, err)
	if res1.Unresolved != 1 {
		t.Fatalf("first pass = %+v, want unresolved=1", res1)
	}
	res2, err := redrive(t, f, batch)
	requireUnresolved(t, err)
	if res2.Unresolved != 1 {
		t.Fatalf("second pass = %+v, want the same unresolved shape", res2)
	}
	items := itemsOf(t, f, batch)
	if items[0].State != StateUnresolved || items[0].ErrorCode != CodeCommitUncertain {
		t.Fatalf("second pass moved the verdict: %+v", items)
	}
	if got := f.readRel(t, "out/idem.bin"); got != "occupied" {
		t.Fatalf("occupant disturbed by the second pass: %q", got)
	}
}

// ---------------------------------------------------------------------------
// ⑲ TestRecoveryCrossFsStagedPublishResumes — 跨 FS 形状全链续做
// 跨 FS copy/move 的 STAGED 形态(staging 完整):发布 → durable → 删源
// 重证通过 → 删除源 → DONE。(PENDING 的跨 FS 分支在生产以 dev 不同触发;
// 测试以 STAGED 证据直接构造同形,断言逐段收据。)
// ---------------------------------------------------------------------------

func TestRecoveryCrossFsStagedPublishResumes(t *testing.T) {
	f := newFilesFixture(t, Config{})
	content := "cross-fs-shape-staged-then-delete"
	f.writeRel(t, "work/xfs.bin", content)
	f.mkdirRel(t, "out")
	srcID := f.identity(t, "work/xfs.bin")

	batch := testBatchUID()
	f.writeStaging(t, batch, "part-0.bin", content)
	it := item(KindMove, "work/xfs.bin", "out/xfs.bin")
	it.State = StateStaged
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	it.Digest = sha256hex(content)
	it.StagingDir, it.StagingFile = batch, "part-0.bin"
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("cross-FS staged item after recovery = %+v, want DONE", items)
	}
	if !items[0].HasDestIdentity {
		t.Fatal("the published destination identity receipt is missing")
	}
	if res.Done != 1 {
		t.Fatalf("result = %+v, want done=1", res)
	}
	if got := f.readRel(t, "out/xfs.bin"); got != content {
		t.Fatalf("published bytes = %q, want %q", got, content)
	}
	if f.existsRel("work/xfs.bin") {
		t.Fatal("the conditional delete did not run after the durable publish")
	}
}

// ---------------------------------------------------------------------------
// ⑳ TestRecoveryMidRunSourceTamperKeepsSource — 写前重证(mtime)
// 验收硬指标:move 进行到删源前一刻,外部把源 mtime 篡改(模拟):删前
// 重证比对 dev/ino/mtime/size,mtime 变了 → 不能证 → 保留源 + UNRESOLVED,
// 目的端副本保留、不谎报删除。
// ---------------------------------------------------------------------------

func TestRecoveryMidRunSourceTamperKeepsSource(t *testing.T) {
	var f *filesFixture
	f = newFilesFixture(t, Config{
		Hooks: Hooks{
			BeforeSourceDelete: func(batchUID string, seq int) {
				// External tamper: bump the source mtime in place.
				p := filepath.Join(f.root, "work", "tampered.bin")
				future := time.Now().Add(24 * time.Hour)
				if err := os.Chtimes(p, future, future); err != nil {
					t.Fatalf("tamper source mtime: %v", err)
				}
			},
		},
	})
	content := "tampered-during-the-move-window"
	f.writeRel(t, "work/tampered.bin", content)
	f.mkdirRel(t, "out")
	srcID := f.identity(t, "work/tampered.bin")

	batch := testBatchUID()
	f.writeStaging(t, batch, "part-0.bin", content)
	it := item(KindMove, "work/tampered.bin", "out/tampered.bin")
	it.State = StateStaged
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	it.Digest = sha256hex(content)
	it.StagingDir, it.StagingFile = batch, "part-0.bin"
	insertCrash(t, f, batch, it)

	if _, err := redrive(t, f, batch); err == nil {
		t.Fatal("tampered source must yield an unresolved item, not a clean pass")
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved {
		t.Fatalf("tampered-source item after recovery = %+v, want UNRESOLVED", items)
	}
	if items[0].ErrorCode != CodeSourceChanged {
		t.Fatalf("judgement code = %q, want SOURCE_CHANGED", items[0].ErrorCode)
	}
	if !strings.Contains(items[0].ErrorReason, "source is retained") {
		t.Fatalf("judgement reason = %q, want it to state the source is retained", items[0].ErrorReason)
	}
	// 目的端已复制(报告"已复制"),源必须原样保留:
	if got := f.readRel(t, "out/tampered.bin"); got != content {
		t.Fatalf("destination copy = %q, want the copied content", got)
	}
	if got := f.readRel(t, "work/tampered.bin"); got != content {
		t.Fatalf("source disturbed by the unprovable delete: %q", got)
	}
}

// ---------------------------------------------------------------------------
// 㑑 TestVerifyCoversOnlyAcceptedItems — verify 只查接纳项
// Verify 只复检 DONE 项:stat 探针计数 == DONE 项数,目录里的无关文件一次
// 都不碰(不扫全树,w205 教训:无差别复查把失败计两次)。
// 2026-11-06(naslo-8fl4j):VerifyOperation 无生产接线方,面与钉测一并
// 退役;redrive 的 DONE 结算断言保留在上方各恢复测试中。
// ---------------------------------------------------------------------------
