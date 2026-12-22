package sync

// mirror_test.go — 单向镜像两模式钉测(naslo-dpt.6;验收三条逐条有钉)。
// 真实控制库 fixture(fixture_test.go 引擎同款),场景:
//
//   - 验收 1(首轮差异预览呈现):TestMirrorPreviewShape(差异清单 =
//     CREATE/UPDATE/DELETE 投影,授权前后逐项形状)、
//     TestMirrorPreviewRefusalLegs(legacy 作业/残缺扫描 typed 拒绝)。
//   - 验收 2(镜像含删除未授权不删;授权是显式动作):
//     TestMirrorUnauthorizedDoesNotDelete(构造应删项钉「不删」)、
//     TestMirrorAuthorizationGate(词汇/能力准入、幂等重放)。
//   - 验收 3(授权后按每轮冻结重验执行):TestMirrorAuthorizedDeletes
//     WithPlanTimeDriftSkip(计划期基线漂移跳过+入账,不盲删)、
//     TestMirrorDeleteExecutionReverification(执行期三腿:目的端消失/
//     围栏漂移/源端复现——全部跳过,零盲删)。
//   - 验收 4(与双向引擎互补:单向无冲突面):TestMirrorModesHaveNo
//     ConflictFace(镜像轮次零 sync_conflicts 行、零 CONFLICT 终态;
//     传输期竞态是 coverage 投影不是冲突行)。
//   - 仅更新模式零删除:TestMirrorUpdateModeNeverDeletes。
//   - 能力不完整拒绝执行(纪律 7):TestMirrorAuthorizedRunBlockedWithout
//     DeleterCapability。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// stripDeleter 抹去 SyncDeleter 能力(装配缺删除端口的形状;嵌入接口不
// 携带 DeleteConditional,类型断言必然失败)。
type stripDeleter struct{ SyncTransport }

// previewOf 执行一轮预期成功的预览。
func previewOf(t *testing.T, f *engineFixture, jobUID string) SyncPreview {
	t.Helper()
	p, err := f.eng.PreviewSync(context.Background(), jobUID)
	if err != nil {
		t.Fatalf("PreviewSync: %v", err)
	}
	return p
}

// previewItems 把投影按 action 分组(形状断言用)。
func previewItems(t *testing.T, p SyncPreview) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, it := range p.Items {
		out[it.Action] = append(out[it.Action], it.PathKey)
	}
	return out
}

// requireAuthBy 把 DELETE 投影的 requiresAuthorization 收成集合。
func requireAuthBy(t *testing.T, p SyncPreview) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, it := range p.Items {
		if it.Action == ActionDelete {
			out[it.PathKey] = it.RequiresAuthorization
		}
	}
	return out
}

// failureReasons 把本轮 run 失败投影收成 pathKey→reason。
func failureReasons(cov RunCoverage) map[string]string {
	out := map[string]string{}
	for _, fi := range cov.FailedItems {
		out[fi.PathKey] = fi.Reason
	}
	return out
}

// ---------------------------------------------------------------------------
// 验收 1:首轮差异预览
// ---------------------------------------------------------------------------

// TestMirrorPreviewShape:首轮(无基线)预览呈现将要 UPDATE/CREATE/DELETE
// 的差异清单;未授权 MIRROR_MIRROR 的 DELETE 逐项标注 requiresAuthorization;
// 授权后同一集合的标注消失(deleteAuthorized 翻真)。只读:预览不建 run 行。
func TestMirrorPreviewShape(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "src-a")
	f.ft.src.put("b.txt", "src-b")
	f.ft.dst.put("a.txt", "old-a")
	f.ft.dst.put("c.txt", "junk")
	f.ft.dst.put("sub/d.txt", "d")
	job := f.createMirrorJob("mm", "data", "mirror", ModeMirrorMirror)

	p := previewOf(t, f, job)
	if p.JobUID != job || p.Mode != ModeMirrorMirror || !p.Complete {
		t.Fatalf("preview header = %+v", p)
	}
	if p.DeleteAuthorized {
		t.Fatal("unauthorized job must preview deleteAuthorized=false")
	}
	if p.BaselineState != BaselineNone {
		t.Fatalf("first-round baselineState = %q, want NONE", p.BaselineState)
	}
	// 首轮无基线:同名对 a.txt 是 UPDATE(镜像覆盖,预览呈现);b CREATE;
	// 目的端独有 c/sub/d 是 DELETE 候选。
	if p.Creates != 1 || p.Updates != 1 || p.Deletions != 2 || p.KeptRemote != 0 {
		t.Fatalf("preview counts = %+v", p)
	}
	items := previewItems(t, p)
	if len(items[ActionCreate]) != 1 || len(items[ActionUpdate]) != 1 || len(items[ActionDelete]) != 2 {
		t.Fatalf("preview items = %v", items)
	}
	for pk, needAuth := range requireAuthBy(t, p) {
		if !needAuth {
			t.Fatalf("unauthorized preview must mark %q requiresAuthorization", pk)
		}
	}

	// 预览是只读面:零 run 行、零 item 行、零授权事实。
	if runs := f.runsOfJob(job); len(runs) != 0 {
		t.Fatalf("preview must not create run rows, got %d", len(runs))
	}
	if items2, _, _ := f.itemCounts(job); len(items2) != 0 {
		t.Fatalf("preview must not write the item ledger, got %d rows", len(items2))
	}

	// 授权(显式动作)后:同一差异清单,标注翻转。
	f.authorize(job)
	p2 := previewOf(t, f, job)
	if !p2.DeleteAuthorized || p2.Deletions != 2 {
		t.Fatalf("authorized preview = %+v", p2)
	}
	for pk, needAuth := range requireAuthBy(t, p2) {
		if needAuth {
			t.Fatalf("authorized preview must not mark %q requiresAuthorization", pk)
		}
	}

	// 有界投影的上限腿(naslo-dtfh):DELETE 条目同受 MaxPreviewItems 约束
	// ——大清理轮次的预览响应不得无界膨胀;计数永不截断(Deletions 如实
	// 报全量),逐项投影在上限处截断。
	for i := 0; i < 150; i++ {
		f.ft.dst.put(fmt.Sprintf("del%03d.txt", i), "bulk")
	}
	p3 := previewOf(t, f, job)
	if p3.Deletions != 152 {
		t.Fatalf("bulk-cleanup preview deletions = %d, want the untruncated count 152", p3.Deletions)
	}
	if len(p3.Items) != MaxPreviewItems || !p3.ItemsTruncated {
		t.Fatalf("bulk-cleanup projection = %d items truncated=%v, want the bounded %d with the truncation flag",
			len(p3.Items), p3.ItemsTruncated, MaxPreviewItems)
	}
	if deletes := len(previewItems(t, p3)[ActionDelete]); deletes != MaxPreviewItems-2 {
		t.Fatalf("bounded DELETE projection = %d, want %d (the cap minus the CREATE/UPDATE entries)",
			deletes, MaxPreviewItems-2)
	}
}

// TestMirrorPreviewRefusalLegs:预览是镜像模式专属呈现面——legacy Profile
// 的作业 typed UNSUPPORTED(其呈现面是冲突决议视图);残缺扫描 typed 拒绝
// (残缺差异清单绝不能挣授权)。
func TestMirrorPreviewRefusalLegs(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.dst.put("a.txt", "beta")
	legacy := f.createJob("legacy", "data", "mirror")

	_, err := f.eng.PreviewSync(context.Background(), legacy)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeUnsupported {
		t.Fatalf("legacy preview err = %v, want UNSUPPORTED", err)
	}

	mm := f.createMirrorJob("mm", "data2", "mirror2", ModeMirrorMirror)
	f.ft.partialDstScan = true
	if _, err := f.eng.PreviewSync(context.Background(), mm); !errors.As(err, &e) || e.Code != CodeSourceUnstable {
		t.Fatalf("partial-scan preview err = %v, want SOURCE_UNSTABLE", err)
	}
}

// ---------------------------------------------------------------------------
// 验收 2:仅更新零删除 + 未授权不删 + 授权是显式动作
// ---------------------------------------------------------------------------

// TestMirrorUpdateModeNeverDeletes:仅更新模式构造应删项(源删除、目的端
// 独有)钉「不删」——候选一律 KEPT_REMOTE,零删除计划、零授权待决词
// (模式本身没有删除面)。
func TestMirrorUpdateModeNeverDeletes(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createMirrorJob("mu", "data", "mirror", ModeMirrorUpdate)

	p1, err := f.mirrorRun(job)
	if err != nil || p1.State != RunCompleted || p1.Coverage.Created != 1 {
		t.Fatalf("P1 = %s %+v err=%v, want COMPLETED created=1", p1.State, p1.Coverage, err)
	}

	// 构造应删项:源删除 a.txt,目的端再外部新增 junk.txt。
	delete(f.ft.src.Files, "a.txt")
	f.ft.dst.put("junk.txt", "junk")
	p2, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("P2: %v", err)
	}
	if p2.State != RunCompleted {
		t.Fatalf("P2 = %s, want COMPLETED(保留是正常处置,不是失败)", p2.State)
	}
	cov := p2.Coverage
	if cov.DeletionsPlanned != 0 || cov.DeletionsExecuted != 0 {
		t.Fatalf("update-only mode planned/executed deletions: %+v", cov)
	}
	if cov.DeletionsPendingAuthorization != 0 {
		t.Fatalf("update-only mode has no deletion mandate: %+v", cov)
	}
	if cov.KeptRemote != 2 {
		t.Fatalf("KeptRemote = %d, want 2 (a.txt 基线在,junk.txt 无基线)", cov.KeptRemote)
	}
	f.assertDestBytes(map[string]string{"a.txt": "alpha", "junk.txt": "junk"})
}

// TestMirrorUnauthorizedDoesNotDelete:镜像含删除未授权轮次——候选按
// KEEP_REMOTE 处置,「已授权才删」如实入账(DeletionsPendingAuthorization),
// 删除绝不执行。
func TestMirrorUnauthorizedDoesNotDelete(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createMirrorJob("mm", "data", "mirror", ModeMirrorMirror)

	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("P1 = %s, want COMPLETED", p1.State)
	}

	delete(f.ft.src.Files, "a.txt")
	f.ft.dst.put("junk.txt", "junk")
	p2, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("P2: %v", err)
	}
	cov := p2.Coverage
	if cov.DeletionsExecuted != 0 || cov.DeletionsPlanned != 0 {
		t.Fatalf("unauthorized mirror executed/planned deletions: %+v", cov)
	}
	if cov.DeletionsPendingAuthorization != 2 {
		t.Fatalf("DeletionsPendingAuthorization = %d, want 2 (a.txt 基线在,junk.txt 无基线)", cov.DeletionsPendingAuthorization)
	}
	if cov.KeptRemote != 2 {
		t.Fatalf("KeptRemote = %d, want 2", cov.KeptRemote)
	}
	if p2.State != RunCompleted {
		t.Fatalf("P2 = %s, want COMPLETED(未授权保留不是失败)", p2.State)
	}
	// 字节级钉「不删」。
	f.assertDestBytes(map[string]string{"a.txt": "alpha", "junk.txt": "junk"})
	if f.ft.deletesExecuted != 0 {
		t.Fatal("transport delete must never fire in an unauthorized round")
	}
}

// TestMirrorAuthorizationGate:授权是显式动作——只有 MIRROR_MIRROR 作业
// 可授权(给其他模式存授权词是 UNSUPPORTED);transport 缺删除能力时
// typed 拒绝(给执行不了的 mandate 发授权是假授权);已授权作业幂等重放
// 原授权戳(单调事实,绝不二次改写)。
func TestMirrorAuthorizationGate(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	legacy := f.createJob("legacy", "data", "mirror")
	mu := f.createMirrorJob("mu", "data2", "mirror2", ModeMirrorUpdate)
	mm := f.createMirrorJob("mm", "data3", "mirror3", ModeMirrorMirror)

	var e *errs.Error
	for _, tc := range []struct {
		name   string
		jobUID string
	}{
		{"legacy job", legacy},
		{"mirror-update job", mu},
	} {
		if _, err := f.eng.AuthorizeMirrorDeletion(context.Background(), tc.jobUID); !errors.As(err, &e) || e.Code != errs.CodeUnsupported {
			t.Fatalf("%s: authorize err = %v, want UNSUPPORTED", tc.name, err)
		}
	}

	// 能力缺席(transport 未实现 SyncDeleter):授权拒绝。
	capless := NewEngine(EngineDeps{DB: f.db, Transport: stripDeleter{f.ft}})
	if _, err := capless.AuthorizeMirrorDeletion(context.Background(), mm); !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("capless authorize err = %v, want DEPENDENCY_BLOCKED", err)
	}

	// 显式授权落账;重复授权幂等重放原戳。
	first := f.authorize(mm)
	if first.AlreadyAuthorized || first.AuthorizedAt == "" {
		t.Fatalf("first authorize = %+v", first)
	}
	replay := f.authorize(mm)
	if !replay.AlreadyAuthorized || replay.AuthorizedAt != first.AuthorizedAt {
		t.Fatalf("replay authorize = %+v, want original stamp %s", replay, first.AuthorizedAt)
	}
	// 事实可读回(列表投影与运行判据同一事实源)。
	jobs, _, err := NewStore(f.db).ListJobs(context.Background(), JobListQuery{})
	if err != nil || len(jobs) != 3 {
		t.Fatalf("ListJobs: %v, %d jobs", err, len(jobs))
	}
	for _, j := range jobs {
		if j.UID != mm {
			if j.DeleteAuthorized || j.DeleteAuthorizedAt != "" {
				t.Fatalf("%s must stay unauthorized, got %+v", j.UID, j)
			}
			continue
		}
		if !j.DeleteAuthorized || j.DeleteAuthorizedAt != first.AuthorizedAt {
			t.Fatalf("authorized job projection = %+v, want stamp %s", j, first.AuthorizedAt)
		}
	}
}

// ---------------------------------------------------------------------------
// 验收 3:授权后按每轮冻结基线重验执行
// ---------------------------------------------------------------------------

// TestMirrorAuthorizedDeletesWithPlanTimeDriftSkip:授权轮次执行删除mandate
// ——干净候选(目的端仍在可信基线上)执行;计划期已判漂移的候选(「一侧
// 删除,另一侧已修改」)跳过+如实入账,绝不盲删;守恒 Executed+Skipped
// == Planned。
func TestMirrorAuthorizedDeletesWithPlanTimeDriftSkip(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("clean.txt", "tidy")
	job := f.createMirrorJob("mm", "data", "mirror", ModeMirrorMirror)

	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("P1 = %s, want COMPLETED", p1.State)
	}
	f.authorize(job)

	// 源删除两个对象;目的端:a.txt 被独立改动(版本离开基线=计划期漂移),
	// clean.txt 仍在基线上;junk.txt 是外部新增(无基线,扫描版本钉扎)。
	delete(f.ft.src.Files, "a.txt")
	delete(f.ft.src.Files, "clean.txt")
	f.ft.raceLand(f.ft.dst, "a.txt", "", true) // 独立改动:只 bump 版本
	f.ft.dst.put("junk.txt", "junk")

	p2, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("P2: %v", err)
	}
	cov := p2.Coverage
	if cov.DeletionsPlanned != 2 || cov.DeletionsExecuted != 2 || cov.DeletionsSkipped != 0 {
		t.Fatalf("deletion face = planned %d executed %d skipped %d, want 2/2/0",
			cov.DeletionsPlanned, cov.DeletionsExecuted, cov.DeletionsSkipped)
	}
	if cov.KeptRemote != 1 {
		t.Fatalf("KeptRemote = %d, want 1(漂移的 a.txt 保留)", cov.KeptRemote)
	}
	// 计划期漂移按延后计数(naslo-0jac8①):不是失败,run 可完成。
	if cov.DeletionsDeferred != 1 || cov.Failures != 0 {
		t.Fatalf("deferral face = deferred %d failures %d (%v), want 1/0",
			cov.DeletionsDeferred, cov.Failures, cov.FailedItems)
	}
	if p2.State != RunCompleted {
		t.Fatalf("P2 = %s, want COMPLETED(策略性延后不是失败;PARTIAL 会让头永不刷新)", p2.State)
	}
	// a.txt 的独立改动版本原地保留;两个干净候选已删。
	if got := f.ft.dst.Files["a.txt"]; got == nil || got.Content == nil {
		t.Fatal("drifted a.txt must survive")
	}
	if _, ok := f.ft.dst.Files["clean.txt"]; ok {
		t.Fatal("clean.txt should have been deleted (frozen facts held)")
	}
	if _, ok := f.ft.dst.Files["junk.txt"]; ok {
		t.Fatal("unbaselined junk.txt should have been deleted (scan pin held)")
	}
	if f.ft.deletesExecuted != 2 {
		t.Fatalf("transport deletes = %d, want 2", f.ft.deletesExecuted)
	}
	// 漂移项的账本行保持可信基线(跳过不改写「上次可信传输」事实)。
	items, _, _ := f.itemCounts(job)
	if row := items["data/a.txt"]; row.State != ItemSynced {
		t.Fatalf("drifted item ledger = %+v, want untouched SYNCED row", row)
	}
}

// TestMirrorPlanTimeDriftIsDeferralNotFailure(修前红,naslo-0jac8①):计划期
// 基线漂移曾是失败(recordItemFailure)→ run 恒 PARTIAL → 头不刷新 →
// 24h 后全部删除候选被龄窗连坐延后,镜像模式又无冲突决议回路,只剩
// admin Rebaseline。裁决:与 DeletionsDeferred 同款处置——漂移候选按保留
// 延后计数,不计失败。本测钉:
//
//  1. 漂移轮的终态不是 PARTIAL,DeletionsDeferred ≥1、Failures=0,
//     干净候选照常执行,本轮刷新头;
//  2. 把漂移前记录的头拨老 25h(故障形状里它是唯一的最新头;修后本轮
//     已记录新头)——下一轮的删除候选不被龄窗连坐全部延后。
func TestMirrorPlanTimeDriftIsDeferralNotFailure(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("clean.txt", "tidy")
	f.ft.src.put("later.txt", "later-bytes")
	job := f.createMirrorJob("drift-defer", "data", "mirror", ModeMirrorMirror)

	p1 := f.run(job)
	if p1.State != RunCompleted || p1.BaselineHead == "" {
		t.Fatalf("P1 = %s head=%q, want COMPLETED with a recorded head", p1.State, p1.BaselineHead)
	}
	f.authorize(job)

	// 漂移轮:源删除 a.txt(目的端独立改动=计划期漂移)与 clean.txt
	// (目的端仍在基线=干净候选);later.txt 留在双侧为下一轮制造候选。
	delete(f.ft.src.Files, "a.txt")
	delete(f.ft.src.Files, "clean.txt")
	f.ft.raceLand(f.ft.dst, "a.txt", "", true) // 独立改动:只 bump 版本

	p2, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("P2: %v", err)
	}
	cov := p2.Coverage
	if p2.State == RunPartial {
		t.Fatalf("P2 = PARTIAL(计划期漂移被记成失败——头不会刷新,龄窗连坐的入口)")
	}
	if p2.State != RunCompleted {
		t.Fatalf("P2 = %s, want COMPLETED", p2.State)
	}
	if cov.DeletionsDeferred < 1 {
		t.Fatalf("DeletionsDeferred = %d, want >=1(漂移候选按延后计数)", cov.DeletionsDeferred)
	}
	if cov.Failures != 0 {
		t.Fatalf("Failures = %d (%v), want 0(计划期漂移不是失败)", cov.Failures, cov.FailedItems)
	}
	if cov.DeletionsExecuted != 1 {
		t.Fatalf("DeletionsExecuted = %d, want 1(clean.txt 的干净候选照常执行)", cov.DeletionsExecuted)
	}
	if got := f.ft.dst.Files["a.txt"]; got == nil {
		t.Fatal("drifted a.txt must survive (保留,绝不盲删)")
	}
	if _, ok := f.ft.dst.Files["clean.txt"]; ok {
		t.Fatal("clean.txt should have been deleted (frozen facts held)")
	}
	if p2.BaselineHead == "" {
		t.Fatal("a deferred drift round must still record a fresh head (自愈的唯一条件)")
	}

	// 24h 后的形状:故障路径上漂移轮是 PARTIAL,唯一的最新头仍是 P1 记录
	// 的那一个;把它拨老 25h。修后 P2 已记录新头,最新头是新鲜的。
	ageHead(t, f.db, job, p1.BaselineHead)
	if got, ok := f.latestHead(job); !ok || got.Head != p2.BaselineHead || got.Validity != HeadValid {
		t.Fatalf("latest head after the drift round = %+v ok=%v, want the fresh head %s (the deferral round must refresh it)",
			got, ok, p2.BaselineHead)
	}

	// 下一轮:源删除 later.txt。它必须是可执行候选,而不是被龄窗连坐
	// 延后(修前:continuity=false → 全部候选 DeletionsDeferred)。
	delete(f.ft.src.Files, "later.txt")
	p3, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("P3: %v", err)
	}
	if p3.Coverage.DeletionsExecuted < 1 {
		t.Fatalf("P3 executed %d deletions (deferred %d): a fresh head from the drift round must restore the deletion mandate",
			p3.Coverage.DeletionsExecuted, p3.Coverage.DeletionsDeferred)
	}
	if _, ok := f.ft.dst.Files["later.txt"]; ok {
		t.Fatal("later.txt must be deleted on the next round (no age-window collateral deferral)")
	}
	if _, ok := f.ft.dst.Files["a.txt"]; !ok {
		t.Fatal("the drifted a.txt must still survive every round (source is silent; dst modified copy is protected)")
	}
}

// TestMirrorDeleteExecutionReverification:执行前逐项对当轮冻结事实重验——
// 三条漂移腿全部跳过+入账,零盲删(三态纪律:删除没执行,绝不冒充成功)。
//
//	腿 1:目的端在扫描→重验窗消失(冻结事实「对象在」失效);
//	腿 2:条件删除围栏输给并发写(冻结版本失效);
//	腿 3:源端在扫描→探针窗重新出现(「源已删除」前提失效)。
func TestMirrorDeleteExecutionReverification(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createMirrorJob("mm", "data", "mirror", ModeMirrorMirror)

	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("P1 = %s, want COMPLETED", p1.State)
	}
	f.authorize(job)

	// a.txt:源删除 + 执行窗对象消失(腿 1)。
	delete(f.ft.src.Files, "a.txt")
	f.ft.vanishOnVerify["a.txt"] = true
	// b.txt/c.txt:外部新增的删除候选。
	f.ft.dst.put("b.txt", "junk-b")
	f.ft.dst.put("c.txt", "junk-c")
	f.ft.driftOnDelete["b.txt"] = true          // 腿 2:围栏漂移
	f.ft.reappearOnProbe["fs-src:c.txt"] = true // 腿 3:源端复现(探针窗)

	p2, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("P2: %v", err)
	}
	cov := p2.Coverage
	if cov.DeletionsPlanned != 3 || cov.DeletionsExecuted != 0 || cov.DeletionsSkipped != 3 {
		t.Fatalf("deletion face = planned %d executed %d skipped %d, want 3/0/3",
			cov.DeletionsPlanned, cov.DeletionsExecuted, cov.DeletionsSkipped)
	}
	if cov.KeptRemote != 3 {
		t.Fatalf("KeptRemote = %d, want 3(三腿全保留)", cov.KeptRemote)
	}
	reasons := failureReasons(cov)
	if reasons["data/a.txt"] != ReasonDeleteBaselineDrift {
		t.Fatalf("vanish leg reason = %q", reasons["data/a.txt"])
	}
	if reasons["data/b.txt"] != ReasonDeleteBaselineDrift {
		t.Fatalf("fence leg reason = %q", reasons["data/b.txt"])
	}
	if reasons["data/c.txt"] != ReasonDeleteSourceReappeared {
		t.Fatalf("source-reappeared leg reason = %q", reasons["data/c.txt"])
	}
	if p2.State != RunPartial {
		t.Fatalf("P2 = %s, want PARTIAL", p2.State)
	}
	// 零盲删:引擎没有亲手删掉任何对象(a.txt 的消失是注入的世界变化,
	// transport 计数钉死)。
	if f.ft.deletesExecuted != 0 {
		t.Fatalf("transport deletes = %d, want 0 (drift must skip, never delete)", f.ft.deletesExecuted)
	}
	if _, ok := f.ft.dst.Files["b.txt"]; !ok {
		t.Fatal("b.txt must survive the fence-drift skip")
	}
	if _, ok := f.ft.dst.Files["c.txt"]; !ok {
		t.Fatal("c.txt must survive the source-reappeared skip")
	}
	// 下一轮自愈:腿 2/3 的世界重新观察后按新事实判定(b/c 已被腿 3 的
	// 源端复现/围栏事实覆盖,这里只钉 drift 注入清掉后的干净轮;腿 3 的
	// 复现在探针时刻已真实落进源端世界,清钩子不撤销它)。
	f.ft.driftOnDelete = map[string]bool{}
	f.ft.vanishOnVerify = map[string]bool{}
	f.ft.mutateOnRead = map[string]string{}
	f.ft.reappearOnProbe = map[string]bool{}
	p3, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("P3: %v", err)
	}
	if p3.Coverage.DeletionsExecuted < 1 || f.ft.deletesExecuted < 1 {
		t.Fatalf("P3 must execute deletions once the world is re-observed: %+v", p3.Coverage)
	}
}

// ---------------------------------------------------------------------------
// 验收 4:与双向引擎互补——镜像模式无冲突面
// ---------------------------------------------------------------------------

// TestMirrorModesHaveNoConflictFace:镜像轮次零 sync_conflicts 行、零
// CONFLICT 终态;传输期竞态(围栏拒绝)落 coverage 失败投影
// (DESTINATION_RACED),下一轮从新鲜扫描重新判定。差异预览替代冲突呈现
// ——legacy Profile 的同款事实是 sync_conflicts OPEN 行。
func TestMirrorModesHaveNoConflictFace(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createMirrorJob("mm", "data", "mirror", ModeMirrorMirror)

	if p1 := f.run(job); p1.State != RunCompleted || p1.Coverage.Created != 1 {
		t.Fatalf("P1 = %s %+v, want COMPLETED created=1", p1.State, p1.Coverage)
	}

	// 传输期竞态:源新增 new.txt 后,CREATE 被并发目的端占名;源改 a.txt
	// 后,UPDATE 围栏输给并发目的端写。
	f.ft.src.put("new.txt", "brand-new")
	f.ft.src.put("a.txt", "alpha-2")
	f.ft.driftOnWrite["a.txt"] = true
	f.ft.occupyOnWrite["new.txt"] = "raced-in"
	p2, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("P2: %v", err)
	}
	cov := p2.Coverage
	if cov.Conflicts != 0 {
		t.Fatalf("mirror run recorded conflicts: %+v(单向无冲突面)", cov)
	}
	if cov.Failures != 2 {
		t.Fatalf("Failures = %d, want 2(两条竞态如实入账)", cov.Failures)
	}
	reasons := failureReasons(cov)
	if reasons["data/a.txt"] != ConflictDestRaced || reasons["data/new.txt"] != ConflictDestRaced {
		t.Fatalf("race reasons = %v, want DESTINATION_RACED on both", reasons)
	}
	if p2.State != RunPartial {
		t.Fatalf("P2 = %s, want PARTIAL", p2.State)
	}
	items, conflicts, open := f.itemCounts(job)
	if open != 0 || conflicts != 0 {
		t.Fatalf("mirror rounds must leave no conflict rows (open=%d conflicted=%d)", open, conflicts)
	}
	// 字节级:竞态版本原地保留,绝不覆盖、绝不半写。
	f.assertDestBytes(map[string]string{"a.txt": "alpha", "new.txt": "raced-in"})
	// 竞态 item 的账本结局是 FAILED(下一轮镜像按新鲜扫描重新覆盖)。
	if row := items["data/a.txt"]; row.State != ItemFailed {
		t.Fatalf("raced update ledger state = %q, want FAILED", row.State)
	}

	// P3:竞态清除后,镜像按新鲜观察收敛(上一轮的 FAILED 不产生永久
	// 拒判——镜像模式源是唯一权威)。
	f.ft.driftOnWrite = map[string]bool{}
	f.ft.occupyOnWrite = map[string]string{}
	p3, err := f.mirrorRun(job)
	if err != nil || p3.State != RunCompleted {
		t.Fatalf("P3 = %s err=%v, want COMPLETED", p3.State, err)
	}
	f.assertDestBytes(map[string]string{"a.txt": "alpha-2", "new.txt": "brand-new"})
}

// ---------------------------------------------------------------------------
// 能力不完整拒绝执行(工程纪律 7)
// ---------------------------------------------------------------------------

// TestMirrorAuthorizedRunBlockedWithoutDeleterCapability:授权之后 transport
// 被换成缺删除端口的装配——删除轮次 BLOCKED(DELETION_UNSUPPORTED),
// 绝不静默降级为「保留继续跑」。
func TestMirrorAuthorizedRunBlockedWithoutDeleterCapability(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createMirrorJob("mm", "data", "mirror", ModeMirrorMirror)

	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("P1 = %s, want COMPLETED", p1.State)
	}
	f.authorize(job)
	delete(f.ft.src.Files, "a.txt")

	capless := NewEngine(EngineDeps{DB: f.db, Transport: stripDeleter{f.ft}})
	p2, err := capless.RunSync(context.Background(), job)
	if err != nil {
		t.Fatalf("P2: %v", err)
	}
	if p2.State != RunBlocked || p2.BlockedReason != BlockedDeletionUnsupported {
		t.Fatalf("P2 = %s/%s, want BLOCKED/%s", p2.State, p2.BlockedReason, BlockedDeletionUnsupported)
	}
	f.assertDestBytes(map[string]string{"a.txt": "alpha"})
}

// ---------------------------------------------------------------------------
// 运行守卫与调度同源(镜像组合的存量行漂移)
// ---------------------------------------------------------------------------

// TestMirrorSpecVocabularyGuard:模式组合词在准入处冻结(与运行守卫同源,
// 不存在存量漂移通道)。镜像模式无冲突面(ConflictPolicy 必须为空),
// 删除策略按模式分词;未验证组合 typed 拒绝。
func TestMirrorSpecVocabularyGuard(t *testing.T) {
	base := func(mutate func(*Spec)) Spec {
		spec := Spec{
			Source:         EndpointRef{StorageUID: "fs-src", Scope: "data"},
			Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
			Direction:      DirectionONE_WAY,
			FilterRevision: 1,
		}
		mutate(&spec)
		return spec
	}
	cases := []struct {
		name    string
		spec    Spec
		refused bool
	}{
		{"legacy admitted combination", base(func(s *Spec) {
			s.ConflictPolicy = ConflictFAIL
			s.DeletePolicy = DeleteKEEP_REMOTE
		}), false},
		{"mirror-update admitted", base(func(s *Spec) {
			s.Mode = ModeMirrorUpdate
			s.DeletePolicy = DeleteKEEP_REMOTE
		}), false},
		{"mirror-mirror admitted", base(func(s *Spec) {
			s.Mode = ModeMirrorMirror
			s.DeletePolicy = DeleteMIRROR
		}), false},
		{"mirror with a conflict policy word", base(func(s *Spec) {
			s.Mode = ModeMirrorUpdate
			s.ConflictPolicy = ConflictFAIL
			s.DeletePolicy = DeleteKEEP_REMOTE
		}), true},
		{"mirror-mirror with update-only delete policy", base(func(s *Spec) {
			s.Mode = ModeMirrorMirror
			s.DeletePolicy = DeleteKEEP_REMOTE
		}), true},
		{"mirror-update with mirror delete policy", base(func(s *Spec) {
			s.Mode = ModeMirrorUpdate
			s.DeletePolicy = DeleteMIRROR
		}), true},
		{"mirror with two-way direction", base(func(s *Spec) {
			s.Mode = ModeMirrorMirror
			s.DeletePolicy = DeleteMIRROR
			s.Direction = DirectionTWO_WAY
		}), true},
		{"unknown mode", base(func(s *Spec) {
			s.Mode = "MIRROR_EVENTUAL"
			s.DeletePolicy = DeleteMIRROR
		}), true},
	}
	for _, tc := range cases {
		if refusal := mvpSpecRefusal(tc.spec); (refusal != "") != tc.refused {
			t.Fatalf("%s: refusal = %q, want refused=%v", tc.name, refusal, tc.refused)
		}
	}
}

// ageHead 把指定头直接拨老 25h(恢复判定读原始时间戳;dailyAtUtc 日周期
// 与 24h 窗等宽,加准入延迟必超——Leg4 同款手法)。
func ageHead(t *testing.T, db *sqlite.DB, jobUID, head string) {
	t.Helper()
	aged := jsonx.FormatTime(time.Now().UTC().Add(-25 * time.Hour))
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			"UPDATE sync_history_heads SET recorded_at = ? WHERE job_uid = ? AND head = ?",
			aged, jobUID, head)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestAgedHeadDoesNotMaskIdentityDrift(修前红,naslo-pah④):readmission
// 判定次序曾把龄窗排在身份漂移之前——「既超龄又身份重建」的头被报成
// HISTORY_WINDOW(直通轮次)而非 ENDPOINT_IDENTITY_DRIFT(fail closed),
// §8.2「端点身份重建…停止删除传播」在日周期任务上系统性失效。身份
// 重建的严重性不因头的年龄降低:判定次序必须是 有效性→代次→身份→龄窗。
func TestAgedHeadDoesNotMaskIdentityDrift(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createMirrorJob("aged-drift", "data", "mirror", ModeMirrorMirror)
	p1 := f.run(job)
	if p1.State != RunCompleted || p1.BaselineHead == "" {
		t.Fatalf("baseline run = %s, want COMPLETED", p1.State)
	}
	writes := f.writesTotal()

	// 双重失效:源端身份重建(换代)+ 头超龄。
	f.ft.src.Incarnation++
	ageHead(t, f.db, job, p1.BaselineHead)

	res, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("aged+drift run: %v", err)
	}
	if res.State != RunHistoryUnknown || res.ReadmissionCause != string(ReadmissionCauseIdentityDrift) {
		t.Fatalf("aged+drift run = %s/%q, want HISTORY_UNKNOWN/%s (身份漂移不得被龄窗掩盖)",
			res.State, res.ReadmissionCause, ReadmissionCauseIdentityDrift)
	}
	if f.writesTotal() != writes {
		t.Fatal("the drifted run must not write (枚举根本不发生)")
	}
	if got := f.ft.dst.Files["a.txt"]; got == nil || string(got.Content) != "alpha" {
		t.Fatalf("destination = %v, want untouched", got)
	}
}

// TestMirrorDeletionGatedByHistoryWindow(修前红,naslo-pah④):删除传播
// 要求头证明「连续观察到当下」——超龄头(或记录时刻不可证)下的删除
// 候选保留+入账(DELETE_HISTORY_STALE),绝不执行;本轮照常裁决内容
// 变化并刷新头,下一轮连续性自愈后删除恢复资格(不走 blockRun:被拒的
// 轮次不刷新头,「源有删除挂起」的超龄任务会死锁在拒绝上)。
func TestMirrorDeletionGatedByHistoryWindow(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("keep.txt", "kept")
	job := f.createMirrorJob("aged-del", "data", "mirror", ModeMirrorMirror)
	p1 := f.run(job)
	if p1.State != RunCompleted {
		t.Fatalf("baseline run = %s, want COMPLETED", p1.State)
	}
	f.authorize(job)

	delete(f.ft.src.Files, "a.txt")
	ageHead(t, f.db, job, p1.BaselineHead)

	p2, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("aged deletion round: %v", err)
	}
	if p2.Coverage.DeletionsExecuted != 0 || p2.Coverage.DeletionsPlanned != 0 {
		t.Fatalf("aged round deletion face = planned %d executed %d, want 0/0 (the history window gates every deletion candidate)",
			p2.Coverage.DeletionsPlanned, p2.Coverage.DeletionsExecuted)
	}
	if p2.Coverage.DeletionsDeferred != 1 || p2.Coverage.KeptRemote != 1 {
		t.Fatalf("aged round deferral = deferred %d keptRemote %d, want 1/1 (延后如实入账)",
			p2.Coverage.DeletionsDeferred, p2.Coverage.KeptRemote)
	}
	if p2.State != RunCompleted {
		t.Fatalf("aged round state = %s, want COMPLETED (策略性延后不是失败;头必须刷新以自愈)", p2.State)
	}
	if got := f.ft.dst.Files["a.txt"]; got == nil {
		t.Fatal("a.txt must survive the aged round (连续性不可证 ⇒ 删除不执行)")
	}

	// 本轮成功刷新头 → 连续性自愈,下一轮删除恢复资格。
	p3, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("healed round: %v", err)
	}
	if p3.Coverage.DeletionsExecuted != 1 {
		t.Fatalf("healed round deletions executed = %d, want 1 (fresh head restores the deletion mandate)", p3.Coverage.DeletionsExecuted)
	}
	if _, ok := f.ft.dst.Files["a.txt"]; ok {
		t.Fatal("a.txt must be deleted on the healed round")
	}
	if _, ok := f.ft.dst.Files["keep.txt"]; !ok {
		t.Fatal("keep.txt must survive every round")
	}
}

// TestMirrorDeletionProbeReadErrorIsNotAbsence(修前红,naslo-pah 审查
// P2-1):删除候选的源缺失探针(Read)读失败曾被当作缺席证据——run 中途
// 源端点失联(权限/网络/盘故障)时,每个删除候选的探针都报错→全部按
// 缺席处理→删除逐项执行。§8.2 末行:「枚举不完整、端点失联或身份不可信
// |暂停该轮,不把缺失当删除」。修后只有 typed ErrSourceAbsent(确证
// 缺席)才进删除执行面;其余读错误=跳过+如实入账,下一轮重判。
func TestMirrorDeletionProbeReadErrorIsNotAbsence(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createMirrorJob("probe-err", "data", "mirror", ModeMirrorMirror)
	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("baseline run = %s, want COMPLETED", p1.State)
	}
	f.authorize(job)
	delete(f.ft.src.Files, "a.txt")
	// 源端点「失联」:探针读返回基础设施错误(非确证缺席)。
	f.ft.readErr = map[string]error{"fs-src:a.txt": errs.E(errs.CodeInternal,
		"simulated source endpoint IO failure")}

	p2, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("probe-error round: %v", err)
	}
	if p2.Coverage.DeletionsExecuted != 0 {
		t.Fatalf("deletions executed = %d, want 0 (a read error is not an absence proof)", p2.Coverage.DeletionsExecuted)
	}
	if got := f.ft.dst.Files["a.txt"]; got == nil {
		t.Fatal("a.txt must survive: the source probe could not prove absence")
	}
	if reasons := failureReasons(p2.Coverage); reasons["data/a.txt"] != string(errs.CodeInternal) {
		t.Fatalf("skip reason = %v, want the transport failure word for data/a.txt", reasons)
	}

	// 端点恢复(探针可证缺席)后,下一轮删除照常执行。
	f.ft.readErr = nil
	p3, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("recovered round: %v", err)
	}
	if p3.Coverage.DeletionsExecuted != 1 {
		t.Fatalf("recovered round deletions = %d, want 1", p3.Coverage.DeletionsExecuted)
	}
}
