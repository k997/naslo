package sync

// NX-0569 四腿形状测试(naslo 基建重写;场景自旧仓取证还原:
// docs/audit/nexora/reports/sync.md §5 与旧仓 bf9732b 提交说明——
// "correctness / restart / endpoint-loss / baseline-validity 四腿集成钉测
// 七钉全绿"。进程级钉测承载诚实降级腿(§56 同族);naslo 无 controller/
// condition 体系,腿面收敛到引擎与账本事实)。
//
//   - 腿 1(正确性):字节级内容一致 + 诚实终态词汇——五个终态词全部走
//     到(COMPLETED/PARTIAL/CONFLICTED 本腿,BLOCKED 腿 3,
//     HISTORY_UNKNOWN 腿 4),头只在 COMPLETED 提交全程钉死。
//   - 腿 2(重启):「进程重启」= 同库上新 Engine 实例(无内存状态承重)。
//     崩溃遗留行、基线头必须诚实恢复——不静默收编、不重置。
//   - 腿 3(端点失联):每个失联面先于任何判断答自己的 typed 词;run 行
//     不冒充(读不到的身份不落、没跑的扫描不宣称);失联窗对象绝不删除。
//   - 腿 4(基线有效性):断裂历史 fail closed 且保留原因;显式 Rebaseline
//     是唯一回路;重接纳绝不猜(被篡改对象按现状接纳,绝不静默恢复或
//     覆盖)。

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// ---------------------------------------------------------------------------
// 腿 1 —— 正确性
// ---------------------------------------------------------------------------

// TestNX0569Leg1CorrectnessAdmittedCombinationHonestStates:ONE_WAY + FAIL +
// KEEP_REMOTE 端到端——CREATE/UPDATE 字节级一致,KEEP 零写,目的端独立
// 漂移是 CONFLICT(FAIL 绝不覆盖、绝不反写源),基础设施写故障是诚实的
// PARTIAL(typed 逐 item 投影),FAILED 项后续轮 fail-closed,源删除按
// KEEP_REMOTE 留存副本用其本名,基线头只在 COMPLETED 提交。
func TestNX0569Leg1CorrectnessAdmittedCombinationHonestStates(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("sub/b.txt", "beta")
	job := f.createJob("mirror", "data", "mirror")

	// P1:首轮——两个对象的原子 no-replace CREATE;每个被基线化 item
	// 携带实际传输字节的摘要。
	p1 := f.run(job)
	if p1.State != RunCompleted || p1.Coverage.Created != 2 {
		t.Fatalf("P1 = %s %+v, want COMPLETED created=2", p1.State, p1.Coverage)
	}
	f.assertDestBytes(map[string]string{"a.txt": "alpha", "sub/b.txt": "beta"})
	head1 := p1.BaselineHead
	if head1 == "" {
		t.Fatal("P1 must commit a baseline head")
	}
	items, _, open := f.itemCounts(job)
	if open != 0 {
		t.Fatalf("P1 must leave no OPEN conflict, got %d", open)
	}
	if got := items["data/a.txt"]; got.State != ItemSynced ||
		got.LastTransferredHash != fakeDigest([]byte("alpha")) {
		t.Fatalf("P1 a.txt not honestly baselined: %+v", got)
	}
	if got := items["data/sub/b.txt"]; got.State != ItemSynced ||
		got.LastTransferredHash != fakeDigest([]byte("beta")) {
		t.Fatalf("P1 sub/b.txt not honestly baselined: %+v", got)
	}

	// P2:源移动、目的端仍坐可信基线——一次条件 UPDATE,字节一致,新头。
	f.ft.src.put("a.txt", "alpha-2")
	p2 := f.run(job)
	if p2.State != RunCompleted || p2.Coverage.Updated != 1 {
		t.Fatalf("P2 = %s %+v, want COMPLETED updated=1", p2.State, p2.Coverage)
	}
	f.assertDestBytes(map[string]string{"a.txt": "alpha-2", "sub/b.txt": "beta"})
	head2 := p2.BaselineHead
	if head2 == "" || head2 == head1 {
		t.Fatalf("P2 head %q must differ from the P1 head %q", head2, head1)
	}

	// P3:树未变——纯 KEEP,零写,头复现(头标识可信集;相同树复现它)。
	writesBefore := f.writesTotal()
	p3 := f.run(job)
	if p3.State != RunCompleted || p3.Coverage.Kept != 2 {
		t.Fatalf("P3 = %s %+v, want COMPLETED kept=2", p3.State, p3.Coverage)
	}
	if f.writesTotal() != writesBefore {
		t.Fatal("KEEP must not write")
	}
	if p3.BaselineHead != head2 {
		t.Fatalf("P3 head %q must reproduce %q", p3.BaselineHead, head2)
	}

	// P4:目的端独立变化(内容与版本都变)——CONFLICT:FAIL 记录事实,
	// 绝不覆盖目的端、绝不反写源;头停在最后完全可信基线,恰好一条 OPEN
	// 冲突留给显式决议面。
	f.ft.dst.put("a.txt", "hijacked-independently")
	p4 := f.run(job)
	if p4.State != RunConflicted || p4.Coverage.Conflicts != 1 {
		t.Fatalf("P4 = %s %+v, want CONFLICTED conflicts=1", p4.State, p4.Coverage)
	}
	f.assertDestBytes(map[string]string{"a.txt": "hijacked-independently", "sub/b.txt": "beta"})
	if got := string(f.ft.src.Files["a.txt"].Content); got != "alpha-2" {
		t.Fatalf("P4 must never reverse-write the source, got %q", got)
	}
	if p4.BaselineHead != "" {
		t.Fatal("a CONFLICTED run must not commit a head")
	}
	if head, _ := f.latestHead(job); head.Head != head2 {
		t.Fatalf("latest head after P4 = %q, want the P2 head %q (only COMPLETED advances)", head.Head, head2)
	}
	_, _, open = f.itemCounts(job)
	if open != 1 {
		t.Fatalf("P4 must leave exactly one OPEN conflict, got %d", open)
	}

	// P5(独立 fixture):基础设施写故障是诚实的 PARTIAL——item 结算
	// FAILED 且 typed 投影有界,目的端保留故障前字节,头不动直至
	// COMPLETED;故障消除后 FAILED 行不是可信基线——下一轮 fail-closed
	// CONFLICT,引擎绝不静默重试该写。
	fB := newEngineFixture(t)
	fB.ft.src.put("x.txt", "xxx")
	jobB := fB.createJob("docs-mirror", "docs", "docs")
	pb1 := fB.run(jobB)
	if pb1.State != RunCompleted {
		t.Fatalf("P5 baseline = %s", pb1.State)
	}
	headB := pb1.BaselineHead
	fB.ft.src.put("x.txt", "xxx-2")
	fB.ft.writeErr["x.txt"] = errors.New("simulated durable-write fault")
	pb2, err := passTransient(t, "RunSync (write fault)", func() (RunResult, error) {
		return fB.eng.RunSync(context.Background(), jobB)
	})
	if err != nil {
		t.Fatalf("P5 run: %v", err)
	}
	if pb2.State != RunPartial || pb2.Coverage.Failures != 1 {
		t.Fatalf("P5 = %s %+v, want PARTIAL failures=1", pb2.State, pb2.Coverage)
	}
	if got := string(fB.ft.dst.Files["x.txt"].Content); got != "xxx" {
		t.Fatalf("P5 destination must keep its pre-fault bytes, got %q", got)
	}
	if len(pb2.Coverage.FailedItems) != 1 || pb2.Coverage.FailedItems[0].PathKey != "docs/x.txt" ||
		pb2.Coverage.FailedItems[0].Reason == "" {
		t.Fatalf("P5 failedItems projection = %+v, want the typed per-item fact", pb2.Coverage.FailedItems)
	}
	if pb2.BaselineHead != "" {
		t.Fatal("a PARTIAL run must not commit a head")
	}
	if head, _ := fB.latestHead(jobB); head.Head != headB {
		t.Fatalf("P5 latest head = %q, want the unchanged %q", head.Head, headB)
	}
	delete(fB.ft.writeErr, "x.txt")
	pb3 := fB.run(jobB)
	if pb3.State != RunConflicted || pb3.Coverage.Conflicts != 1 {
		t.Fatalf("P5 follow-up = %s %+v, want CONFLICTED conflicts=1 (the failed item stays fail-closed)", pb3.State, pb3.Coverage)
	}
	if got := string(fB.ft.dst.Files["x.txt"].Content); got != "xxx" {
		t.Fatalf("P5 follow-up must not write over the divergence, got %q", got)
	}
	if head, _ := fB.latestHead(jobB); head.Head != headB {
		t.Fatalf("P5 follow-up head = %q, want the unchanged %q", head.Head, headB)
	}

	// P6(独立 fixture):源删除按 KEEP_REMOTE——副本以其本名留存,run
	// COMPLETED,结算集(SYNCED + KEPT_REMOTE 行)产出新头;保留不改变
	// 任何可信内容事实,头逐字复现。
	fC := newEngineFixture(t)
	fC.ft.src.put("y.txt", "yyy")
	jobC := fC.createJob("keep-mirror", "keep", "keep")
	pc1 := fC.run(jobC)
	if pc1.State != RunCompleted {
		t.Fatalf("P6 baseline = %s", pc1.State)
	}
	delete(fC.ft.src.Files, "y.txt")
	pc2 := fC.run(jobC)
	if pc2.State != RunCompleted || pc2.Coverage.KeptRemote != 1 {
		t.Fatalf("P6 = %s %+v, want COMPLETED keptRemote=1", pc2.State, pc2.Coverage)
	}
	fC.assertDestBytes(map[string]string{"y.txt": "yyy"})
	itemsC, _, _ := fC.itemCounts(jobC)
	if row := itemsC["keep/y.txt"]; row.State != ItemKeptRemote {
		t.Fatalf("P6 item state = %s, want KEPT_REMOTE", row.State)
	}
	if pc2.BaselineHead == "" || pc2.BaselineHead != pc1.BaselineHead {
		t.Fatalf("P6 head = %q, want the reproduced %q (a retention is not a content change)", pc2.BaselineHead, pc1.BaselineHead)
	}
	if head, _ := fC.latestHead(jobC); head.Validity != HeadValid {
		t.Fatalf("P6 head validity = %s, want VALID", head.Validity)
	}
}

// ---------------------------------------------------------------------------
// 腿 2 —— 重启
// ---------------------------------------------------------------------------

// TestNX0569Leg2RestartJobAndBaselineHonestRecovery:崩溃把 run 滞留在
// mid-apply;重启(同库上新引擎)必须诚实恢复每个事实——滞留行归档
// BLOCKED/STALE_RUN(绝不静默收编),崩溃 pass 的已落盘副本留在目的端
// 但不被静默基线化(未核清 ITEM_PREPARED 是 fail-closed 冲突),基线头
// 原样幸存。
func TestNX0569Leg2RestartJobAndBaselineHonestRecovery(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("sub/b.txt", "beta")
	job := f.createJob("restart", "data", "mirror")

	// 可信基线。
	p1 := f.run(job)
	if p1.State != RunCompleted || p1.BaselineHead == "" {
		t.Fatalf("baseline run = %s head=%q", p1.State, p1.BaselineHead)
	}
	head1 := p1.BaselineHead

	// 崩溃:源移动;崩溃 pass 的唯一 durable 写(sub/b.txt)落在目的端,
	// 然后上下文死于基线提交之前——run 行滞留 APPLYING,带着未核清的
	// ITEM_PREPARED 意图。
	f.ft.src.put("sub/b.txt", "beta-2")
	ctx, cancel := context.WithCancel(context.Background())
	f.ft.cancelPass = cancel
	if _, err := f.eng.RunSync(ctx, job); err == nil {
		cancel()
		t.Fatal("the interrupted pass must surface its fault")
	}
	cancel()
	stranded, ok := f.activeRunRow(job)
	if !ok || stranded.State != RunApplying {
		t.Fatalf("post-crash active run = %+v found=%v, want the stranded APPLYING row", stranded, ok)
	}
	if got := string(f.ft.dst.Files["sub/b.txt"].Content); got != "beta-2" {
		t.Fatalf("the crashed pass's durable copy must be on the destination, got %q", got)
	}

	// 租约之内锁定是诚实的:OPERATION_IN_PROGRESS。
	if _, err := f.eng.RunSync(context.Background(), job); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("pre-lease retry = %v, want OPERATION_IN_PROGRESS", err)
	}

	// --- 重启边界:同库上新引擎实例(无内存状态承重)-----------------------
	f.backdateActiveRun(job, time.Hour)
	eng2 := NewEngine(EngineDeps{DB: f.db, Transport: f.ft})

	// 新引擎的恢复 pass:归档滞留行 BLOCKED/STALE_RUN,然后按 item 账本
	// 继续。崩溃 pass 的已提交副本留在目的端,但其未核清意图被计划为
	// fail-closed CONFLICT——绝不静默收编进基线。
	writesBefore := f.writesTotal()
	p2, err := passTransient(t, "RunSync (recovery)", func() (RunResult, error) {
		return eng2.RunSync(context.Background(), job)
	})
	if err != nil {
		t.Fatalf("recovery run: %v", err)
	}
	if p2.State != RunConflicted || p2.Coverage.Conflicts != 1 {
		t.Fatalf("recovery run = %s %+v, want CONFLICTED conflicts=1 (the prepared intent stays fail-closed)", p2.State, p2.Coverage)
	}
	if p2.Coverage.Kept != 1 || p2.Coverage.Created != 0 || p2.Coverage.Updated != 0 {
		t.Fatalf("recovery coverage = %+v, want kept=1 (a.txt) and no silent re-apply", p2.Coverage)
	}
	if f.writesTotal() != writesBefore {
		t.Fatal("the recovery pass must not write (no double-apply, no guess)")
	}
	if got := string(f.ft.dst.Files["sub/b.txt"].Content); got != "beta-2" {
		t.Fatalf("the durable copy must survive recovery untouched, got %q", got)
	}
	// 头没有动:CONFLICTED run 保持最后完全可信基线——崩溃 pass 的副本是
	// 盘上事实,不是历史事实。
	if head, _ := f.latestHead(job); head.Head != head1 {
		t.Fatalf("recovery must keep the pre-crash head %q, got %q", head1, head.Head)
	}
	items, _, open := f.itemCounts(job)
	if items["data/sub/b.txt"].State != ItemConflict || open != 1 {
		t.Fatalf("prepared intent after recovery: state=%s open=%d, want the fail-closed conflict report",
			items["data/sub/b.txt"].State, open)
	}
	// 滞留行以恢复原因归档在冻结词旁——且绝不携带重新准入原因(基础设施
	// 故障绝不是历史判定)。
	var archived RunRow
	for _, r := range f.runsOfJob(job) {
		if r.UID == stranded.UID {
			archived = r
		}
	}
	if archived.State != RunBlocked || archived.Coverage.RecoveryCause != RecoveryCauseStaleRun {
		t.Fatalf("archived stranded row = %s/%s, want BLOCKED/%s",
			archived.State, archived.Coverage.RecoveryCause, RecoveryCauseStaleRun)
	}
	if archived.Coverage.ReadmissionCause != "" {
		t.Fatalf("archived row carries a re-admission cause %q — an infrastructure fault must never be one",
			archived.Coverage.ReadmissionCause)
	}
}

// ---------------------------------------------------------------------------
// 腿 3 —— 端点失联
// ---------------------------------------------------------------------------

// TestNX0569Leg3EndpointLossTypedWordsNeverImpersonate:每个失联面——
// 身份不可读、枚举不可读、部分枚举——先于任何判断以自己的 typed 词终结
// run;run 行不记录它读不到的身份、不宣称没跑过的扫描;失联窗内出现在
// 目的端的对象被诚实留存(绝不是删除证据)。
func TestNX0569Leg3EndpointLossTypedWordsNeverImpersonate(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("loss", "data", "mirror")

	p1 := f.run(job)
	if p1.State != RunCompleted {
		t.Fatalf("baseline run = %s", p1.State)
	}
	head1 := p1.BaselineHead

	// 面 1:目的端身份不可读(403/超时面)。run 从 IDLE 阻塞——先于任何
	// 枚举——且行不冒充:无身份记录,无 coverage 宣称。
	f.ft.identityErr["fs-dst"] = errors.New("smb: tree connect denied")
	outage, err := passTransient(t, "RunSync (identity loss)", func() (RunResult, error) {
		return f.eng.RunSync(context.Background(), job)
	})
	if err != nil {
		t.Fatalf("identity-loss run: %v", err)
	}
	if outage.State != RunBlocked || outage.BlockedReason != BlockedEndpointUnavailable {
		t.Fatalf("identity-loss run = %s/%s, want BLOCKED/%s", outage.State, outage.BlockedReason, BlockedEndpointUnavailable)
	}
	var row RunRow
	for _, r := range f.runsOfJob(job) {
		if r.UID == outage.RunUID {
			row = r
		}
	}
	if row.State != RunBlocked {
		t.Fatalf("identity-loss row state = %s", row.State)
	}
	if row.SourceIdentity != "" || row.DestinationIdentity != "" {
		t.Fatalf("identity-loss row recorded identities it could not read: src=%q dst=%q",
			row.SourceIdentity, row.DestinationIdentity)
	}
	if row.Coverage.Complete || row.Coverage.SourceItems != 0 || row.Coverage.DestItems != 0 ||
		row.Coverage.Created != 0 || row.Coverage.Kept != 0 || row.Coverage.Conflicts != 0 {
		t.Fatalf("identity-loss row coverage claims facts no scan produced: %+v", row.Coverage)
	}
	f.assertDestBytes(map[string]string{"a.txt": "alpha"})

	// 面 2–4:身份恢复可读,枚举面。各答各的 typed 词,零写,零判断。
	delete(f.ft.identityErr, "fs-dst")
	f.ft.scanErr["fs-src"] = errors.New("source walk failed")
	srcScanLoss := f.run(job)
	if srcScanLoss.State != RunBlocked || srcScanLoss.BlockedReason != BlockedSourceUnstable {
		t.Fatalf("source scan loss = %s/%s, want BLOCKED/%s", srcScanLoss.State, srcScanLoss.BlockedReason, BlockedSourceUnstable)
	}
	delete(f.ft.scanErr, "fs-src")
	f.ft.scanErr["fs-dst"] = errors.New("destination walk failed")
	dstScanLoss := f.run(job)
	if dstScanLoss.State != RunBlocked || dstScanLoss.BlockedReason != BlockedDestUnavailable {
		t.Fatalf("destination scan loss = %s/%s, want BLOCKED/%s", dstScanLoss.State, dstScanLoss.BlockedReason, BlockedDestUnavailable)
	}
	delete(f.ft.scanErr, "fs-dst")
	f.ft.partialDstScan = true
	partialScan := f.run(job)
	if partialScan.State != RunBlocked || partialScan.BlockedReason != BlockedPartialScan {
		t.Fatalf("partial scan = %s/%s, want BLOCKED/%s", partialScan.State, partialScan.BlockedReason, BlockedPartialScan)
	}
	f.ft.partialDstScan = false
	for _, r := range []RunResult{srcScanLoss, dstScanLoss, partialScan} {
		for _, row := range f.runsOfJob(job) {
			if row.UID == r.RunUID && row.Coverage.Complete {
				t.Fatalf("run %s claims a complete scan it never finished", r.RunUID)
			}
		}
	}
	if f.writesTotal() != 1 { // 只有基线 run 的单次 CREATE
		t.Fatalf("the loss faces must never write, writes=%d", f.writesTotal())
	}

	// 失联窗内目的端多了一个对象(远端自己的数据)。端点恢复:对象没有
	// 基线行,目的端侧遍历按 fail-closed CONFLICT 计划(基线丢失——绝不
	// 是删除候选,也绝不是无声 keep):run 诚实报告事实、留存对象、零
	// 删除,最后可信基线保持为头。对象是什么(keep/merge/drop)归显式
	// 决议面,不猜。
	f.ft.dst.put("outage-obj.txt", "remote-only")
	recovered := f.run(job)
	if recovered.State != RunConflicted || recovered.Coverage.Conflicts != 1 || recovered.Coverage.Kept != 1 {
		t.Fatalf("recovery run = %s %+v, want CONFLICTED conflicts=1 kept=1 (the untracked outage-window object is reported, never judged away)", recovered.State, recovered.Coverage)
	}
	f.assertDestBytes(map[string]string{"a.txt": "alpha", "outage-obj.txt": "remote-only"})
	if head, _ := f.latestHead(job); head.Head != head1 || head.Validity != HeadValid {
		t.Fatalf("recovery head = %+v, want the unchanged VALID %q (a CONFLICTED run keeps the last trusted baseline)", head, head1)
	}
}

// ---------------------------------------------------------------------------
// 腿 4 —— 基线有效性
// ---------------------------------------------------------------------------

// TestNX0569Leg4BaselineValidityReadmissionNoSmartGuess:超连续窗的基线
// fail closed(HISTORY_UNKNOWN + 保留原因);历史断裂期间无人判定(断裂
// 窗内被篡改的目的端对象既不恢复也不覆盖);显式 Rebaseline 是唯一回路,
// 按现状接纳(零猜测、零用户数据写);其后常规增量语义干净复原。
func TestNX0569Leg4BaselineValidityReadmissionNoSmartGuess(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("validity", "data", "mirror")

	p1 := f.run(job)
	if p1.State != RunCompleted || p1.BaselineHead == "" {
		t.Fatalf("baseline run = %s", p1.State)
	}
	head1 := p1.BaselineHead
	writes := f.writesTotal()

	// 触发:头超出 24h 连续窗(dailyAtUtc 日周期与窗等宽,加准入延迟必
	// 超;2026-10-05 审查裁决:龄窗不作废基线、不阻断轮次——超龄轮照常
	// 按 §8.2 矩阵判定,本轮成功即刷新头、连续性自愈)。直接拨老
	// recorded_at(恢复判定读原始时间戳)。
	aged := jsonx.FormatTime(time.Now().UTC().Add(-25 * time.Hour))
	err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			"UPDATE sync_history_heads SET recorded_at = ? WHERE job_uid = ? AND head = ?",
			aged, job, head1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// 超龄轮照常运行:树未变化 → COMPLETED(kept=1),头保持有效并被本
	// 轮成功刷新——连续性自愈,龄窗不再砖死日周期任务。
	agedRun := f.run(job)
	if agedRun.State != RunCompleted || agedRun.Coverage.Kept != 1 {
		t.Fatalf("aged-head run = %s %+v, want COMPLETED kept=1 (the age window must not brick the round)",
			agedRun.State, agedRun.Coverage)
	}
	if f.writesTotal() != writes {
		t.Fatal("the unchanged aged-head run must not write")
	}
	if head, _ := f.latestHead(job); head.Validity != HeadValid {
		t.Fatalf("the aged head stays VALID (the completed round records a fresh one), validity = %s", head.Validity)
	}

	// 断裂窗内被篡改的目的端对象在超龄轮被正常判定并报告为目的端独立
	// 变化 → CONFLICT:不被静默覆盖、也不被静默恢复,零猜测。
	f.ft.dst.put("a.txt", "tampered-during-broken-window")
	tampered := f.run(job)
	if tampered.State != RunConflicted || tampered.Coverage.Conflicts != 1 {
		t.Fatalf("tampered-during-window run = %s %+v, want CONFLICTED conflicts=1",
			tampered.State, tampered.Coverage)
	}
	f.assertDestBytes(map[string]string{"a.txt": "tampered-during-broken-window"})
	writes = f.writesTotal()

	// 真·fail-closed 路径仍是头作废:既有头 HISTORY_UNKNOWN(身份漂移/
	// 过滤代次/失效头的终局)时,枚举根本不发生,任何判断都不产生。
	err = f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			"UPDATE sync_history_heads SET validity = 'HISTORY_UNKNOWN' WHERE job_uid = ? AND head = ?",
			job, head1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	again := f.run(job)
	if again.State != RunHistoryUnknown || again.ReadmissionCause != string(ReadmissionCauseHeadInvalid) {
		t.Fatalf("standing-invalid run = %s cause=%q, want HISTORY_UNKNOWN/%s",
			again.State, again.ReadmissionCause, ReadmissionCauseHeadInvalid)
	}
	if got := string(f.ft.dst.Files["a.txt"].Content); got != "tampered-during-broken-window" {
		t.Fatalf("the broken-history window must judge nothing, destination = %q", got)
	}
	if f.writesTotal() != writes {
		t.Fatal("the standing-invalid run must not write")
	}

	// 唯一的回路:显式重接纳。按对象现状接纳(被篡改的目的端对象也包括
	// 在内——扫描绝不推断删除,绝不改写用户数据)。
	rebas, err := f.eng.Rebaseline(context.Background(), job)
	if err != nil {
		t.Fatalf("Rebaseline: %v", err)
	}
	if rebas.Accepted != 1 {
		t.Fatalf("re-admission accepted = %d, want 1", rebas.Accepted)
	}
	if f.writesTotal() != writes {
		t.Fatal("the re-admission must not write user data")
	}
	head2, _ := f.latestHead(job)
	if head2.Head == head1 || head2.Validity != HeadValid {
		t.Fatalf("post-re-admission head = %+v, want a NEW VALID head", head2)
	}

	// 增量语义复原。重接纳钉了目的端的已接纳版本,但对分歧源不 pin
	// (只有 digest 相等的源才 pin version token),所以首个 pass 是文档
	// 化的 fenced 条件刷新——钉在已接纳目的端版本上的、准入策略下的计划
	// 写,绝不是无声猜测:目的端可证处于钉扎基线,源是 ONE_WAY 权威。
	resumed := f.run(job)
	if resumed.State != RunCompleted || resumed.Coverage.Updated != 1 {
		t.Fatalf("resumed run = %s %+v, want COMPLETED updated=1 (the fenced refresh)", resumed.State, resumed.Coverage)
	}
	f.assertDestBytes(map[string]string{"a.txt": "alpha"})
	// 从此常规比较语义成立:正常源变化 → 条件 UPDATE,字节一致。
	f.ft.src.put("a.txt", "alpha-2")
	updated := f.run(job)
	if updated.State != RunCompleted || updated.Coverage.Updated != 1 {
		t.Fatalf("post-re-admission update = %s %+v, want COMPLETED updated=1", updated.State, updated.Coverage)
	}
	f.assertDestBytes(map[string]string{"a.txt": "alpha-2"})
}

// TestDeletionContinuityPreviewMatchesExecution 钉 naslo-s42sv:预览与执
// 行轮共用同一把龄窗尺(deletionContinuityOf 单一归属)——零值
// RecordedAt 的头(坏数据形态)两侧同判「不连续」,预览不再把不会执行
// 的删除面投影为将执行。
func TestDeletionContinuityPreviewMatchesExecution(t *testing.T) {
	now := nowUTC()
	cases := []struct {
		name    string
		hasHead bool
		rec     func() time.Time
		want    bool
	}{
		{"first round (no head)", false, func() time.Time { return time.Time{} }, true},
		{"fresh head", true, func() time.Time { return now.Add(-time.Hour) }, true},
		{"stale head", true, func() time.Time { return now.Add(-48 * time.Hour) }, false},
		{"zero recorded-at head (bad data, conservative)", true, func() time.Time { return time.Time{} }, false},
	}
	for _, tc := range cases {
		if got := deletionContinuityOf(tc.hasHead, tc.rec(), now); got != tc.want {
			t.Fatalf("%s: continuity = %v, want %v", tc.name, got, tc.want)
		}
	}
}
