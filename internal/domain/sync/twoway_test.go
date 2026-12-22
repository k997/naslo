package sync

// 双向同步引擎钉测(naslo-rd6.2)——§8.2 七行真值表逐行一钉 + 删除传播
// 显式启用语义 + 暂停条件 + 词汇转正放行钉(rd6.1 关闭臂改写,无死词汇)
// + 能力门控与运行形状一致。冲突真值表全部用内存 fake transport 钉死
// (引擎纯逻辑与传输解耦;真传输竖切状态见票面报告)。
//
// 行对照(planTwoWay 逐行实现,断言逐行钉住):
//
//	行1 双方未变 → 保持(零写,头复现)
//	行2 仅一侧变化 → 传播变更,写前重验对侧(正向围栏/反向围栏/反向窗口漂移)
//	行3 双方变化但内容一致 → 更新基线,无需重复传输(零传输;摘要缺席 fail closed)
//	行4 双方变化且内容不同 → 保留双方,记录冲突,不自动覆盖
//	行5 一侧删除,另一侧未变 → 按已明确启用的删除传播规则执行(默认保留/启用删除/声明未授权/龄窗延后/方向对称)
//	行6 一侧删除,另一侧已修改 → 保留修改内容(双侧方向)
//	行7 枚举不完整、端点失联或身份不可信 → 暂停该轮,不把缺失当删除

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// ---------------------------------------------------------------------------
// fixture 助手
// ---------------------------------------------------------------------------

// createTwoWayJob 经域内准入创建一个双向任务(naslo-rd6.2 放行组合:
// TWO_WAY + FAIL + KEEP_REMOTE/MIRROR)。
func (f *engineFixture) createTwoWayJob(name, srcScope, dstScope, deletePolicy string) string {
	f.t.Helper()
	store := NewStore(f.db)
	job, err := store.CreateJob(context.Background(), "job-"+name, Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: srcScope},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: dstScope},
		Direction:      DirectionTWO_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   deletePolicy,
		FilterRevision: 1,
	})
	if err != nil {
		f.t.Fatalf("create two-way job %s: %v", name, err)
	}
	f.job = job.UID
	return job.UID
}

// twowayRun 执行一轮双向 pass(不带 legacy fixture 的零删除断言——行5 的
// 已启用轮次合法产生删除;SERVER_BUSY 瞬态同 passTransient 纪律)。
func (f *engineFixture) twowayRun(jobUID string) RunResult {
	f.t.Helper()
	res, err := passTransient(f.t, "RunSync(twoway)", func() (RunResult, error) {
		return f.eng.RunSync(context.Background(), jobUID)
	})
	if err != nil {
		f.t.Fatalf("RunSync(twoway): %v", err)
	}
	return res
}

// establishTwoWay 让双侧同内容并显式建立基线(双向的首轮故事:Rebaseline
// 是 §8.2「要求重新确认基线」的显式确认面;之后每一轮都是增量比较)。
func (f *engineFixture) establishTwoWay(jobUID, rel, content string) {
	f.t.Helper()
	f.ft.src.put(rel, content)
	f.ft.dst.put(rel, content)
	rb, err := f.eng.Rebaseline(context.Background(), jobUID)
	if err != nil {
		f.t.Fatalf("rebaseline: %v", err)
	}
	if rb.Accepted != 1 {
		f.t.Fatalf("rebaseline accepted %d objects, want 1", rb.Accepted)
	}
}

// ---------------------------------------------------------------------------
// 七行真值表(逐行一钉)
// ---------------------------------------------------------------------------

// 行1:双方未变 → 保持。零传输;没有可信事实变化,头不得假装有。
func TestTwoWayRow1BothUnchangedKeeps(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row1", "data", "mirror", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "a.txt", "alpha")

	p1 := f.twowayRun(job)
	if p1.State != RunCompleted || p1.Coverage.Kept != 1 ||
		p1.Coverage.Created+p1.Coverage.Updated != 0 || p1.Coverage.Conflicts != 0 {
		t.Fatalf("row1 run = %s %+v, want COMPLETED kept=1 zero propagation", p1.State, p1.Coverage)
	}
	if writes := f.writesTotal(); writes != 0 {
		t.Fatalf("row1 must keep without any transport write, got %d", writes)
	}
	p2 := f.twowayRun(job)
	if p2.State != RunCompleted || p2.Coverage.Kept != 1 || p2.BaselineHead != p1.BaselineHead {
		t.Fatalf("row1 replay = %s head %q, want COMPLETED with reproduced head %q",
			p2.State, p2.BaselineHead, p1.BaselineHead)
	}
}

// 行2:仅一侧变化,另一侧仍为基线 → 传播变更,写前重验对侧。正向(围栏
// 钉基线目的版本)与反向(applyTwoWayReverse 围栏钉基线源版本)双向钉死;
// 围栏输给并发写 = 保留双方报告冲突,绝不覆盖。
func TestTwoWayRow2OneSideChangedPropagatesWithFence(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row2", "data", "mirror", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "a.txt", "alpha")

	// 正向:源变化 → 条件替换目的端。
	f.ft.src.put("a.txt", "from-source")
	p := f.twowayRun(job)
	if p.State != RunCompleted || p.Coverage.Updated != 1 {
		t.Fatalf("row2 forward = %s %+v, want COMPLETED updated=1", p.State, p.Coverage)
	}
	f.assertDestBytes(map[string]string{"a.txt": "from-source"})
	if f.ft.writesConditional != 1 || f.ft.writesNoReplace != 0 {
		t.Fatalf("row2 forward must be one fenced replace, got noReplace=%d conditional=%d",
			f.ft.writesNoReplace, f.ft.writesConditional)
	}

	// 反向:目的端变化 → 反向传播写源端(基线源版本围栏)。
	f.ft.dst.put("a.txt", "from-destination")
	p = f.twowayRun(job)
	if p.State != RunCompleted || p.Coverage.Updated != 1 {
		t.Fatalf("row2 reverse = %s %+v, want COMPLETED updated=1", p.State, p.Coverage)
	}
	if got := string(f.ft.src.Files["a.txt"].Content); got != "from-destination" {
		t.Fatalf("reverse propagation must land on the source, got %q", got)
	}

	// 收敛后的下一轮回到行1:零写、头复现(双侧基线已记录本轮事实)。
	writes := f.writesTotal()
	p = f.twowayRun(job)
	if p.State != RunCompleted || p.Coverage.Kept != 1 || f.writesTotal() != writes {
		t.Fatalf("converged replay = %s %+v, want a write-free keep", p.State, p.Coverage)
	}
}

// 行2 围栏臂:反向条件替换输给并发源端写 → 保留双方并报告冲突(§8.2:
// 源或目标在传输期间变化则保留双方并报告冲突),被围栏保护的源端内容
// 原样保留。
func TestTwoWayRow2ReverseFenceRefusesConcurrentSourceWrite(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row2fence", "data", "mirror", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "a.txt", "alpha")
	f.ft.dst.put("a.txt", "from-destination")
	f.ft.driftOnWrite["a.txt"] = true // 并发写者抢先 bump 源端版本,围栏拒绝

	p := f.twowayRun(job)
	if p.State != RunConflicted || p.Coverage.Conflicts != 1 {
		t.Fatalf("lost-fence reverse = %s %+v, want CONFLICTED conflicts=1", p.State, p.Coverage)
	}
	if got := string(f.ft.src.Files["a.txt"].Content); got != "alpha" {
		t.Fatalf("fenced source was overwritten: %q", got)
	}
	views, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(views) != 1 || views[0].Reason != ConflictDestRaced {
		t.Fatalf("lost-fence conflict view = %v (err %v), want one %s row", views, err, ConflictDestRaced)
	}
}

// 行2 窗口臂:反向传播的复制源(目的端)在扫描与复制之间再移动 → 窗口
// 重验拒绝(SOURCE_UNSTABLE 族),源端零触碰;NX-0471 abandon 协议在反向
// 路径同样成立(每个打开的窗口恰好确定性关闭一次)。
func TestTwoWayRow2ReverseWindowDriftFailsTheItem(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row2window", "data", "mirror", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "a.txt", "alpha")
	f.ft.dst.put("a.txt", "from-destination")
	f.ft.mutateOnDstRead["a.txt"] = "moved-again" // 复制源在扫描后、读取时再动

	spy := newWindowSpy()
	spy.wire(f.ft)
	p := f.twowayRun(job)
	if p.State != RunPartial || p.Coverage.Failures != 1 ||
		len(p.Coverage.FailedItems) != 1 || p.Coverage.FailedItems[0].Reason != string(CodeSourceUnstable) {
		t.Fatalf("drifted reverse window = %s %+v, want PARTIAL with SOURCE_UNSTABLE", p.State, p.Coverage)
	}
	if got := string(f.ft.src.Files["a.txt"].Content); got != "alpha" {
		t.Fatalf("source written from a drifted window: %q", got)
	}
	spy.assertEveryWindowAbandoned(t)
}

// 行3:双方变化但内容一致 → 更新基线,无需重复传输。零传输;刷新后的
// 基线让下一轮把它当任何引擎提交行一样判(行1,头复现)。摘要缺席时
// 内容一致推不出证明 → 行4 fail closed(NX-0425 边界不放松)。
func TestTwoWayRow3BothChangedEqualContentRefreshesBaseline(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row3", "data", "mirror", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "a.txt", "alpha")

	f.ft.src.put("a.txt", "converged")
	f.ft.dst.put("a.txt", "converged") // 双侧独立离开基线,内容一致
	writes := f.writesTotal()
	p := f.twowayRun(job)
	if p.State != RunCompleted || p.Coverage.Kept != 1 ||
		p.Coverage.Created+p.Coverage.Updated != 0 {
		t.Fatalf("row3 = %s %+v, want COMPLETED kept=1 zero transfer", p.State, p.Coverage)
	}
	if f.writesTotal() != writes {
		t.Fatalf("row3 must refresh the baseline without re-transferring, writes %d → %d", writes, f.writesTotal())
	}
	p2 := f.twowayRun(job)
	if p2.State != RunCompleted || p2.Coverage.Kept != 1 || p2.BaselineHead != p.BaselineHead {
		t.Fatalf("row3 replay = %s head %q, want a write-free keep on the refreshed baseline (%q)",
			p2.State, p2.BaselineHead, p.BaselineHead)
	}

	// fail-closed 对照:任一侧枚举期产不出摘要 → 行4,绝不把推不出的
	// 一致写成可信基线。
	f2 := newEngineFixture(t)
	job2 := f2.createTwoWayJob("row3omit", "data", "mirror", DeleteKEEP_REMOTE)
	f2.establishTwoWay(job2, "a.txt", "alpha")
	f2.ft.src.put("a.txt", "converged")
	f2.ft.dst.put("a.txt", "converged")
	f2.ft.scanDigestOmit["fs-src:a.txt"] = true
	pf := f2.twowayRun(job2)
	if pf.State != RunConflicted || pf.Coverage.Conflicts != 1 {
		t.Fatalf("row3 without proofs = %s %+v, want CONFLICTED (fail closed)", pf.State, pf.Coverage)
	}
}

// 行4:双方变化且内容不同 → 保留双方,记录冲突,不自动覆盖。零端点写,
// 双侧字节原样,冲突行携带 BOTH_CHANGED_INDEPENDENTLY 与双侧版本。
func TestTwoWayRow4BothChangedDifferentContentKeepsBoth(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row4", "data", "mirror", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "a.txt", "alpha")

	f.ft.src.put("a.txt", "mine")
	f.ft.dst.put("a.txt", "yours")
	writes := f.writesTotal()
	p := f.twowayRun(job)
	if p.State != RunConflicted || p.Coverage.Conflicts != 1 {
		t.Fatalf("row4 = %s %+v, want CONFLICTED conflicts=1", p.State, p.Coverage)
	}
	if f.writesTotal() != writes {
		t.Fatalf("row4 must keep both without writing, writes %d → %d", writes, f.writesTotal())
	}
	if got := string(f.ft.src.Files["a.txt"].Content); got != "mine" {
		t.Fatalf("source side of the conflict was overwritten: %q", got)
	}
	if got := string(f.ft.dst.Files["a.txt"].Content); got != "yours" {
		t.Fatalf("destination side of the conflict was overwritten: %q", got)
	}
	views, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(views) != 1 {
		t.Fatalf("row4 conflict views = %v (err %v), want exactly one", views, err)
	}
	if views[0].Reason != ConflictBothChanged {
		t.Fatalf("row4 conflict reason = %q, want %s", views[0].Reason, ConflictBothChanged)
	}
	if views[0].Source["version"] == "" || views[0].Dest["version"] == "" {
		t.Fatalf("row4 conflict must carry both pinned versions: %+v", views[0])
	}
}

// 行5:一侧删除,另一侧未变 → 按已明确启用的删除传播规则执行。
//
//	a. 默认(未启用):幸存副本保留,零删除,轮次完成;
//	b. DeleteMIRROR + 作业级授权:删除传播,基线行退场,下一轮无判定;
//	c. 声明了 mandate 而未授权:候选保留 + DeletionsPendingAuthorization,
//	   绝不删除;
//	d. 方向对称:目的端删除 → 源端幸存副本被传播删除。
func TestTwoWayRow5DeletionPropagationFollowsExplicitEnablement(t *testing.T) {
	// a. 未启用。
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row5keep", "data", "mirror", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "a.txt", "alpha")
	delete(f.ft.src.Files, "a.txt")
	p := f.twowayRun(job)
	if p.State != RunCompleted || p.Coverage.KeptRemote != 1 || p.Coverage.DeletionsExecuted != 0 {
		t.Fatalf("row5a = %s %+v, want COMPLETED keptRemote=1 zero deletions", p.State, p.Coverage)
	}
	if _, ok := f.ft.dst.Files["a.txt"]; !ok {
		t.Fatal("row5a must keep the surviving copy")
	}

	// b. 显式启用(MIRROR 授权由 AuthorizeMirrorDeletion 落账)。
	f2 := newEngineFixture(t)
	job2 := f2.createTwoWayJob("row5del", "data", "mirror", DeleteMIRROR)
	f2.authorize(job2)
	f2.establishTwoWay(job2, "a.txt", "alpha")
	delete(f2.ft.src.Files, "a.txt")
	p2 := f2.twowayRun(job2)
	if p2.State != RunCompleted || p2.Coverage.DeletionsPlanned != 1 || p2.Coverage.DeletionsExecuted != 1 {
		t.Fatalf("row5b = %s %+v, want COMPLETED with one propagated deletion", p2.State, p2.Coverage)
	}
	if _, ok := f2.ft.dst.Files["a.txt"]; ok {
		t.Fatal("row5b must remove the surviving copy")
	}
	p2b := f2.twowayRun(job2)
	if p2b.State != RunCompleted || p2b.Coverage.SourceItems+p2b.Coverage.DestItems != 0 {
		t.Fatalf("row5b replay = %s %+v, want a quiet round on the retired path", p2b.State, p2b.Coverage)
	}

	// c. mandate 已声明、授权未落:保留 + 如实计数。
	f3 := newEngineFixture(t)
	job3 := f3.createTwoWayJob("row5unauth", "data", "mirror", DeleteMIRROR)
	f3.establishTwoWay(job3, "a.txt", "alpha")
	delete(f3.ft.src.Files, "a.txt")
	p3 := f3.twowayRun(job3)
	if p3.State != RunCompleted || p3.Coverage.KeptRemote != 1 ||
		p3.Coverage.DeletionsPendingAuthorization != 1 || p3.Coverage.DeletionsExecuted != 0 {
		t.Fatalf("row5c = %s %+v, want COMPLETED keptRemote=1 pendingAuthorization=1", p3.State, p3.Coverage)
	}
	if f3.ft.deletesExecuted != 0 {
		t.Fatal("row5c must not delete without the explicit authorization")
	}

	// d. 方向对称:目的端删除 → 源端幸存副本被传播删除(删除目标恒是
	// 幸存副本所在侧)。
	f4 := newEngineFixture(t)
	job4 := f4.createTwoWayJob("row5sym", "data", "mirror", DeleteMIRROR)
	f4.authorize(job4)
	f4.establishTwoWay(job4, "a.txt", "alpha")
	delete(f4.ft.dst.Files, "a.txt")
	p4 := f4.twowayRun(job4)
	if p4.State != RunCompleted || p4.Coverage.DeletionsExecuted != 1 {
		t.Fatalf("row5d = %s %+v, want COMPLETED with one propagated deletion", p4.State, p4.Coverage)
	}
	if _, ok := f4.ft.src.Files["a.txt"]; ok {
		t.Fatal("row5d must remove the surviving source copy")
	}
}

// 行5 候选资格门(naslo-yjedj):空 SourceVersion 基线行是「源端从未持有」
// 的决议/接纳事实(KEEP_REMOTE 的源缺失决定、KEEP_BOTH 的 .conflict-* 副
// 本、Rebaseline 的分歧接纳)——armed 删除传播轮次不得把它当删除事件
// 处置。修前:决议面把行刷新为被保留的 DestinationVersion,恰好使
// dstEntry.Version==base.DestinationVersion 成立,行6 保护被决议自身拆
// 掉,操作员显式保留的内容在下一 armed 轮被删。对照腿(真实源删除,基线
// SourceVersion 非空)由 TestTwoWayRow5DeletionPropagationFollows-
// ExplicitEnablement b/d 钉死,不在此重复。
func TestTwoWayRow5ResolutionProductsAreNotDeletionCandidates(t *testing.T) {
	// a. deleted-vs-modified 冲突的 KEEP_REMOTE 决议:被保留的修改内容在
	// 下一 armed 轮存活。
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row5resremote", "data", "data", DeleteMIRROR)
	f.authorize(job)
	f.establishTwoWay(job, "keep.txt", "bye")
	delete(f.ft.src.Files, "keep.txt")
	dest := f.ft.dst.Files["keep.txt"]
	dest.Content = []byte("user edited meanwhile")
	f.ft.dst.VersionSeq++
	dest.Version = fmt.Sprintf("v-user-edit-%d", f.ft.dst.VersionSeq)
	if res := f.twowayRun(job); res.State != RunConflicted {
		t.Fatalf("a setup run = %s, want CONFLICTED", res.State)
	}
	views, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(views) != 1 {
		t.Fatalf("a views = %+v err %v", views, err)
	}
	if _, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(views[0], ResolutionKeepRemote)}},
		ResolveSubmit{}); err != nil {
		t.Fatalf("a resolve: %v", err)
	}
	out := f.twowayRun(job)
	if out.State != RunCompleted || out.Coverage.DeletionsPlanned != 0 || out.Coverage.DeletionsExecuted != 0 {
		t.Fatalf("a armed round = %s %+v, want COMPLETED with zero deletion candidacy", out.State, out.Coverage)
	}
	if got := f.ft.dst.Files["keep.txt"]; got == nil || string(got.Content) != "user edited meanwhile" {
		t.Fatalf("a the operator-retained edit must survive the armed round: %+v", got)
	}

	// b. BOTH_CHANGED 冲突的 KEEP_BOTH 决议:引擎自己发布的 .conflict-*
	// 副本(基线行 SourceVersion 恒空)在下一 armed 轮存活。
	f2 := newEngineFixture(t)
	job2 := f2.createTwoWayJob("row5resboth", "data", "data", DeleteMIRROR)
	f2.authorize(job2)
	f2.establishTwoWay(job2, "a.txt", "alpha")
	src := f2.ft.src.Files["a.txt"]
	src.Content = []byte("src-edit")
	f2.ft.src.VersionSeq++
	src.Version = fmt.Sprintf("v-src-%d", f2.ft.src.VersionSeq)
	dst := f2.ft.dst.Files["a.txt"]
	dst.Content = []byte("dst-edit")
	f2.ft.dst.VersionSeq++
	dst.Version = fmt.Sprintf("v-dst-%d", f2.ft.dst.VersionSeq)
	if res := f2.twowayRun(job2); res.State != RunConflicted {
		t.Fatalf("b setup run = %s, want CONFLICTED", res.State)
	}
	views2, err := f2.eng.ListConflicts(context.Background(), job2)
	if err != nil || len(views2) != 1 {
		t.Fatalf("b views = %+v err %v", views2, err)
	}
	res, err := f2.eng.ResolveConflicts(context.Background(), job2,
		ResolveInput{Selections: []ConflictSelection{selection(views2[0], ResolutionKeepBoth)}},
		ResolveSubmit{})
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Outcome != OutcomeResolved {
		t.Fatalf("b resolve = %+v err %v", res, err)
	}
	name := res.Applied[0].ConflictObject
	if name == "" || !strings.Contains(name, ".conflict-") {
		t.Fatalf("b conflict object name = %q, want a stable .conflict- sibling", name)
	}
	out2 := f2.twowayRun(job2)
	if out2.State != RunCompleted || out2.Coverage.DeletionsPlanned != 0 ||
		out2.Coverage.DeletionsExecuted != 0 || out2.Coverage.KeptRemote != 1 {
		t.Fatalf("b armed round = %s %+v, want COMPLETED with the copy kept remote", out2.State, out2.Coverage)
	}
	if _, ok := f2.ft.dst.Files[name]; !ok {
		t.Fatalf("b the engine-published conflict copy %s must survive the armed round", name)
	}
}

// 行5 龄窗门槛(naslo-pah④):头超龄(无法证明两棵树被连续观察到当下)
// 时删除候选延后保留——策略性延后不是失败,轮次保持可完成,本轮成功
// 刷新头,下一轮连续性自愈。
func TestTwoWayRow5StaleHeadDefersDeletion(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row5stale", "data", "mirror", DeleteMIRROR)
	f.authorize(job)
	f.establishTwoWay(job, "a.txt", "alpha")
	p := f.twowayRun(job)
	if p.State != RunCompleted || p.BaselineHead == "" {
		t.Fatalf("pre-stale run = %s head %q", p.State, p.BaselineHead)
	}
	ageHead(t, f.db, job, p.BaselineHead) // 拨老 25h(mirror_test 同款手法)

	delete(f.ft.src.Files, "a.txt")
	p2 := f.twowayRun(job)
	if p2.State != RunCompleted || p2.Coverage.DeletionsDeferred != 1 || p2.Coverage.KeptRemote != 1 {
		t.Fatalf("stale-head round = %s %+v, want COMPLETED deferred=1 keptRemote=1", p2.State, p2.Coverage)
	}
	if f.ft.deletesExecuted != 0 {
		t.Fatal("stale-head round must not execute the deletion")
	}
	if _, ok := f.ft.dst.Files["a.txt"]; !ok {
		t.Fatal("deferred deletion must keep the surviving copy")
	}
}

// 行6:一侧删除,另一侧已修改 → 删除/修改冲突,保留修改内容。修改内容
// 字节级存活,删除传播(哪怕已授权)绝不触碰它;双侧方向同判。
func TestTwoWayRow6DeletedVsModifiedKeepsModified(t *testing.T) {
	// 目的端删除、源端已修改。
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row6a", "data", "mirror", DeleteMIRROR)
	f.authorize(job) // 行6 的保护与授权无关:修改内容永不被删除传播吃掉
	f.establishTwoWay(job, "a.txt", "alpha")
	delete(f.ft.dst.Files, "a.txt")
	f.ft.src.put("a.txt", "modified-on-source")
	p := f.twowayRun(job)
	if p.State != RunConflicted || p.Coverage.KeptRemote != 1 ||
		p.Coverage.Conflicts != 1 || p.Coverage.DeletionsExecuted != 0 {
		t.Fatalf("row6a = %s %+v, want CONFLICTED keptRemote=1 zero deletions", p.State, p.Coverage)
	}
	if got := string(f.ft.src.Files["a.txt"].Content); got != "modified-on-source" {
		t.Fatalf("modified content did not survive: %q", got)
	}
	views, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(views) != 1 || views[0].Reason != ConflictDeletedVsModified {
		t.Fatalf("row6a conflict view = %v (err %v), want one %s row", views, err, ConflictDeletedVsModified)
	}

	// 镜像方向:源端删除、目的端已修改。
	f2 := newEngineFixture(t)
	job2 := f2.createTwoWayJob("row6b", "data", "mirror", DeleteMIRROR)
	f2.authorize(job2)
	f2.establishTwoWay(job2, "a.txt", "alpha")
	delete(f2.ft.src.Files, "a.txt")
	f2.ft.dst.put("a.txt", "modified-on-destination")
	p2 := f2.twowayRun(job2)
	if p2.State != RunConflicted || p2.Coverage.KeptRemote != 1 || p2.Coverage.Conflicts != 1 {
		t.Fatalf("row6b = %s %+v, want CONFLICTED keptRemote=1", p2.State, p2.Coverage)
	}
	if got := string(f2.ft.dst.Files["a.txt"].Content); got != "modified-on-destination" {
		t.Fatalf("modified destination did not survive: %q", got)
	}
}

// 行7:枚举不完整、端点失联或身份不可信 → 暂停该轮,不把缺失当删除。
// 三个暂停条件各一臂,删除候选在队时也绝不执行;身份重建后显式
// Rebaseline 是唯一回路。
func TestTwoWayRow7PauseConditionsNeverTreatMissingAsDeletion(t *testing.T) {
	ctx := context.Background()

	// a. 端点失联:身份探测处 BLOCKED,零枚举、零删除。
	f := newEngineFixture(t)
	job := f.createTwoWayJob("row7a", "data", "mirror", DeleteMIRROR)
	f.authorize(job)
	f.establishTwoWay(job, "a.txt", "alpha")
	delete(f.ft.src.Files, "a.txt") // 删除候选在队
	f.ft.identityErr["fs-src"] = errors.New("dial timeout")
	scansBefore := len(f.ft.scans) // 计数跨 fixture 累计(Rebaseline 也扫描)
	p := f.twowayRun(job)
	if p.State != RunBlocked || p.BlockedReason != BlockedEndpointUnavailable {
		t.Fatalf("row7a = %s/%s, want BLOCKED(%s)", p.State, p.BlockedReason, BlockedEndpointUnavailable)
	}
	if len(f.ft.scans) != scansBefore || f.ft.deletesExecuted != 0 {
		t.Fatalf("row7a must pause before enumeration: scans %d → %d, deletes=%d",
			scansBefore, len(f.ft.scans), f.ft.deletesExecuted)
	}

	// b. 枚举不完整:BLOCKED(PARTIAL_SCAN),缺失绝不进删除判断。
	f2 := newEngineFixture(t)
	job2 := f2.createTwoWayJob("row7b", "data", "mirror", DeleteMIRROR)
	f2.authorize(job2)
	f2.establishTwoWay(job2, "a.txt", "alpha")
	delete(f2.ft.src.Files, "a.txt")
	f2.ft.partialSrcScan = true
	p2 := f2.twowayRun(job2)
	if p2.State != RunBlocked || p2.BlockedReason != BlockedPartialScan {
		t.Fatalf("row7b = %s/%s, want BLOCKED(%s)", p2.State, p2.BlockedReason, BlockedPartialScan)
	}
	if f2.ft.deletesExecuted != 0 {
		t.Fatal("row7b must not treat the missing side as a deletion")
	}

	// c. 身份不可信(端点身份重建):HISTORY_UNKNOWN,枚举根本不发生,
	// 删除传播停止,要求重新确认基线;显式 Rebaseline 是唯一回路。
	f3 := newEngineFixture(t)
	job3 := f3.createTwoWayJob("row7c", "data", "mirror", DeleteMIRROR)
	f3.authorize(job3)
	f3.establishTwoWay(job3, "a.txt", "alpha")
	delete(f3.ft.src.Files, "a.txt")
	f3.ft.src.Incarnation = 2
	f3.ft.src.Identity = "src-ident-2"
	scansBefore3 := len(f3.ft.scans)
	p3 := f3.twowayRun(job3)
	if p3.State != RunHistoryUnknown || p3.ReadmissionCause != string(ReadmissionCauseIdentityDrift) {
		t.Fatalf("row7c = %s cause %q, want HISTORY_UNKNOWN(%s)",
			p3.State, p3.ReadmissionCause, ReadmissionCauseIdentityDrift)
	}
	if len(f3.ft.scans) != scansBefore3 || f3.ft.deletesExecuted != 0 {
		t.Fatalf("row7c must not enumerate or delete: scans %d → %d, deletes=%d",
			scansBefore3, len(f3.ft.scans), f3.ft.deletesExecuted)
	}
	if _, err := f3.eng.Rebaseline(ctx, job3); err != nil {
		t.Fatalf("row7c rebaseline: %v", err)
	}
	p3b := f3.twowayRun(job3)
	if p3b.State != RunCompleted || p3b.Coverage.DeletionsExecuted != 1 {
		t.Fatalf("row7c recovery = %s %+v, want COMPLETED with the now-confirmed deletion propagated",
			p3b.State, p3b.Coverage)
	}
}

// ---------------------------------------------------------------------------
// 基线形状(无基线判定的 fail-closed 边界与加法传播)
// ---------------------------------------------------------------------------

// 无可信基线的形状:双侧新增碰撞 → CONFLICT(绝不自动覆盖,含内容相等
// 的首见同名——与 legacy 单向同一 fail-closed 形状,显式 Rebaseline 才是
// 接纳路径);单侧新增 → 加法传播(no-replace,反向 CREATE 走
// applyTwoWayReverse);缺席在无基线下不是删除证据。
func TestTwoWayRepeatedUnbaselinedCollisionKeepsOneOpenConflict(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("repeat-conflict", "data", "mirror", DeleteKEEP_REMOTE)
	f.ft.src.put("b.txt", "src-version")
	f.ft.dst.put("b.txt", "dst-version")

	p := f.twowayRun(job)
	if p.State != RunConflicted || p.Coverage.Conflicts != 1 {
		t.Fatalf("first run = %s %+v, want one reported conflict", p.State, p.Coverage)
	}
	first, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(first) != 1 {
		t.Fatalf("first conflict views = %v (err %v), want one OPEN row", first, err)
	}
	p = f.twowayRun(job)
	if p.State != RunConflicted || p.Coverage.Conflicts != 1 {
		t.Fatalf("second run = %s %+v, want one reported conflict", p.State, p.Coverage)
	}
	views, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(views) != 1 {
		t.Fatalf("repeated conflict views = %v (err %v), want one OPEN row", views, err)
	}
	if views[0].UID != first[0].UID || views[0].RunUID != first[0].RunUID || views[0].CreatedAt != first[0].CreatedAt {
		t.Fatalf("unchanged observation replaced its conflict identity: first=%+v second=%+v", first[0], views[0])
	}
}

func TestTwoWayMovedUnbaselinedCollisionSupersedesOldConflict(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("moved-conflict", "data", "mirror", DeleteKEEP_REMOTE)
	f.ft.src.put("b.txt", "src-version-1")
	f.ft.dst.put("b.txt", "dst-version-1")
	if p := f.twowayRun(job); p.State != RunConflicted || p.Coverage.Conflicts != 1 {
		t.Fatalf("first run = %s %+v, want one reported conflict", p.State, p.Coverage)
	}
	first, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(first) != 1 {
		t.Fatalf("first conflict views = %v (err %v), want one OPEN row", first, err)
	}
	f.ft.src.put("b.txt", "src-version-2")
	if p := f.twowayRun(job); p.State != RunConflicted || p.Coverage.Conflicts != 1 {
		t.Fatalf("second run = %s %+v, want one reported conflict", p.State, p.Coverage)
	}
	views, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(views) != 1 || views[0].UID == first[0].UID {
		t.Fatalf("moved observation conflicts = %v (err %v), want one new OPEN row", views, err)
	}
	oldState, _ := conflictState(t, f, job, first[0].UID)
	if oldState != conflictStateResolved {
		t.Fatalf("old conflict state = %q, want RESOLVED as superseded history", oldState)
	}
	rows, err := listConflictRows(context.Background(), f.db, job)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.UID == first[0].UID && row.Detail["supersededBy"] != views[0].UID {
			t.Fatalf("old conflict supersededBy = %q, want %q", row.Detail["supersededBy"], views[0].UID)
		}
	}
}

func TestTwoWayUnbaselinedShapesFailClosedOrPropagateAdditively(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("unbaselined", "data", "mirror", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "a.txt", "alpha") // 基线只覆盖 a.txt

	f.ft.src.put("b.txt", "src-version")
	f.ft.dst.put("b.txt", "dst-version") // 双侧新增碰撞,内容不同
	f.ft.src.put("e.txt", "same")
	f.ft.dst.put("e.txt", "same") // 双侧新增碰撞,内容相等:照样 fail closed
	f.ft.src.put("c.txt", "new-on-source")
	f.ft.dst.put("d.txt", "new-on-destination") // 单侧新增:加法传播

	p := f.twowayRun(job)
	if p.State != RunConflicted || p.Coverage.Conflicts != 2 {
		t.Fatalf("unbaselined collisions = %s %+v, want CONFLICTED conflicts=2", p.State, p.Coverage)
	}
	if p.Coverage.Created != 2 {
		t.Fatalf("unbaselined single-side additions = %+v, want two additive creates", p.Coverage)
	}
	if got := string(f.ft.src.Files["b.txt"].Content); got != "src-version" ||
		string(f.ft.dst.Files["b.txt"].Content) != "dst-version" {
		t.Fatal("collision must keep both sides untouched")
	}
	if got := string(f.ft.dst.Files["c.txt"].Content); got != "new-on-source" {
		t.Fatalf("additive forward propagation missing: %q", got)
	}
	if got := string(f.ft.src.Files["d.txt"].Content); got != "new-on-destination" {
		t.Fatalf("additive reverse propagation missing: %q", got)
	}
	views, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(views) != 2 {
		t.Fatalf("conflict views = %v (err %v), want two", views, err)
	}
	for _, v := range views {
		if v.Reason != ConflictHistoryMissing {
			t.Fatalf("unbaselined collision reason = %q, want %s", v.Reason, ConflictHistoryMissing)
		}
	}
}

// ---------------------------------------------------------------------------
// 词汇转正放行钉(rd6.1 双面关闭臂的改写;无死词汇)
// ---------------------------------------------------------------------------

// TestTwoWayAdmittedAtAdmissionAndRunGuard:两个放行组合在准入面受理;
// 绕过准入直插的双向行在运行守卫面照常运行——词汇是活的,不是休眠面
// (rd6.1 期同一形状的行被双面拒绝;转正后旧钉测的关闭臂改写为放行臂)。
func TestTwoWayAdmittedAtAdmissionAndRunGuard(t *testing.T) {
	f := newEngineFixture(t)
	store := NewStore(f.db)
	ctx := context.Background()

	for _, policy := range []string{DeleteKEEP_REMOTE, DeleteMIRROR} {
		if _, err := store.CreateJob(ctx, "", Spec{
			Source:         EndpointRef{StorageUID: "fs-src", Scope: "docs"},
			Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
			Direction:      DirectionTWO_WAY,
			ConflictPolicy: ConflictFAIL,
			DeletePolicy:   policy,
			FilterRevision: 1,
		}); err != nil {
			t.Fatalf("two-way with deletePolicy %s must be admitted since rd6.2: %v", policy, err)
		}
	}

	// 直插双向行(模拟绕过准入的存量):运行守卫放行,run 真实执行。
	if err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		return insertJobTx(tx, JobRow{UID: "job-two-way-live"}, Spec{
			Source:         EndpointRef{StorageUID: "fs-src", Scope: "data"},
			Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
			Direction:      DirectionTWO_WAY,
			ConflictPolicy: ConflictFAIL,
			DeletePolicy:   DeleteKEEP_REMOTE,
			FilterRevision: 1,
		}, nowUTC())
	}); err != nil {
		t.Fatal(err)
	}
	f.ft.src.put("a.txt", "alpha")
	res, err := passTransient(t, "RunSync(live two-way)", func() (RunResult, error) {
		return f.eng.RunSync(ctx, "job-two-way-live")
	})
	if err != nil {
		t.Fatalf("live two-way run: %v", err)
	}
	if res.State != RunCompleted || res.Coverage.Created != 1 {
		t.Fatalf("live two-way run = %s %+v, want a real propagation pass", res.State, res.Coverage)
	}
	if got := string(f.ft.dst.Files["a.txt"].Content); got != "alpha" {
		t.Fatalf("live two-way run did not propagate: %q", got)
	}
	// 拒绝消息已随转正更名:仍关闭的组合引用新 Profile 词(无死词汇的
	// 消息面)。
	_, err = store.CreateJob(ctx, "", Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: "docs"},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
		Direction:      DirectionTWO_WAY,
		ConflictPolicy: "SOURCE_WINS",
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("two-way SOURCE_WINS = %v, want typed UNSUPPORTED", err)
	}
}

// ---------------------------------------------------------------------------
// 能力门控与运行形状一致(§8.2「没有可靠枚举/条件写等必要能力的端点
// 明确限制相应模式」;双向双侧都是合法写面)
// ---------------------------------------------------------------------------

func TestTwoWayCapabilityGateMatchesTheRunShape(t *testing.T) {
	// a. 目的端缺围栏写:双向禁用(与单向同词,轴序不变)。
	f := newEngineFixture(t)
	f.ft.caps = map[string]EndpointCapabilities{
		"fs-dst": {Enumeration: true, ContentIdentity: true},
	}
	job := f.createTwoWayJob("capsdst", "data", "mirror", DeleteKEEP_REMOTE)
	f.assertCapabilityBlocked(job, BlockedCapabilityConditionalWrite)

	// b. 源端缺围栏写:单向照常可跑(源只读),双向禁用——双向的源端是
	// 合法写面,能力门控必须与运行形状一致。
	f2 := newEngineFixture(t)
	f2.ft.caps = map[string]EndpointCapabilities{
		"fs-src": {Enumeration: true, ContentIdentity: true},
	}
	job2 := f2.createTwoWayJob("capssrc", "data", "mirror", DeleteKEEP_REMOTE)
	f2.assertCapabilityBlocked(job2, BlockedCapabilityConditionalWrite)
	f2b := newEngineFixture(t)
	f2b.ft.caps = f2.ft.caps
	job2b := f2b.createJob("one-way-readonly-src", "docs", "docs")
	f2b.ft.src.put("a.txt", "hello")
	if res := f2b.run(job2b); res.State != RunCompleted {
		t.Fatalf("one-way must run with a write-less source, got %s (%s)", res.State, res.BlockedReason)
	}

	// c. 删除轴与策略一致:KEEP_REMOTE 的双向在无条件删除能力的端点照常
	// 可跑;DeleteMIRROR 的双向要求双侧条件删除(删除可落在任一侧)。
	noDel := EndpointCapabilities{Enumeration: true, FencedWrite: true, ContentIdentity: true}
	f3 := newEngineFixture(t)
	f3.ft.caps = map[string]EndpointCapabilities{"fs-src": noDel, "fs-dst": noDel}
	job3 := f3.createTwoWayJob("capskeep", "data", "mirror", DeleteKEEP_REMOTE)
	f3.establishTwoWay(job3, "a.txt", "alpha")
	if res := f3.twowayRun(job3); res.State != RunCompleted {
		t.Fatalf("two-way keep-remote must run without deletion capability, got %s (%s)",
			res.State, res.BlockedReason)
	}
	f4 := newEngineFixture(t)
	f4.ft.caps = map[string]EndpointCapabilities{"fs-src": noDel, "fs-dst": noDel}
	job4 := f4.createTwoWayJob("capsmirror", "data", "mirror", DeleteMIRROR)
	f4.assertCapabilityBlocked(job4, BlockedDeletionUnsupported)
}
