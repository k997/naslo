package sync

// 冲突决议面钉测(naslo-d2j)。逐测对应旧仓 resolve_test.go 的 11 测电池
// (docs/audit/nexora/reports/sync.md:166「resolve_test.go(11 测,可整体
// 迁移)」),逐字还原三层契约的钉扎形状;旧仓 TestResolveIdempotencyBindsBody
// 不迁移:naslo 域内不自建幂等账本(包注释:复用 internal/operation,装配
// 接线)——请求体绑定归 HTTP/装配票。naslo 新增:决议同事务崩溃窗注入、
// 三 wire 码信封形状逐字钉、未决路径下一轮照旧冲突的负例。
//
// 修前红基线:rd6.1 报告「冲突决议面(resolve.go 三层契约未移植,OPEN
// 冲突待显式决议票)」——本电池交付前 resolve/conflict-resolutions 命令
// 全仓零命中,以下断言全部以「缺席」为红。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// ---------------------------------------------------------------------------
// fixture helper:制造一条已落账的 OPEN 冲突并取出其呈现
// ---------------------------------------------------------------------------

// conflictedFiles 建一个任务,目的端独立改写所指文件,跑记录冲突的 FAIL
// pass,返回 job uid 与 OPEN ConflictView——决议 Plan 钉住的呈现本身。
func conflictedFiles(t *testing.T, f *engineFixture, files ...string) (string, []ConflictView) {
	t.Helper()
	for _, rel := range files {
		f.ft.src.put(rel, "src-of-"+rel)
	}
	job := f.createJob("resolve", "mirror", "mirror")
	f.run(job) // 基线 run(CREATE 全集,COMPLETED)
	for _, rel := range files {
		dest := f.ft.dst.Files[rel]
		dest.Content = []byte("dest-edit-of-" + rel)
		f.ft.dst.VersionSeq++
		dest.Version = fmt.Sprintf("v-user-%s-%d", rel, f.ft.dst.VersionSeq)
	}
	res := f.run(job)
	if res.State != RunConflicted {
		t.Fatalf("setup run = %s, want CONFLICTED", res.State)
	}
	views, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil {
		t.Fatalf("list conflicts: %v", err)
	}
	if len(views) != len(files) {
		t.Fatalf("open conflicts = %d, want %d", len(views), len(files))
	}
	return job, views
}

// viewByPath 按 pathKey 取呈现。
func viewByPath(t *testing.T, views []ConflictView, pathKey string) ConflictView {
	t.Helper()
	for _, v := range views {
		if v.PathKey == pathKey {
			return v
		}
	}
	t.Fatalf("no conflict view for %s in %+v", pathKey, views)
	return ConflictView{}
}

// selection 把呈现事实钉进一条决议(层 2:请求体就是选集 Plan)。
func selection(v ConflictView, decision string) ConflictSelection {
	return ConflictSelection{
		ConflictUID:   v.UID,
		Decision:      decision,
		SourceVersion: v.Source["version"],
		SourceDigest:  v.Source["digest"],
		DestVersion:   v.Dest["version"],
		DestDigest:    v.Dest["digest"],
	}
}

// conflictState 读一行冲突的 state/resolution(含已决行——ListConflicts
// 只列 OPEN)。
func conflictState(t *testing.T, f *engineFixture, jobUID, uid string) (string, string) {
	t.Helper()
	rows, err := listConflictRows(context.Background(), f.db, jobUID)
	if err != nil {
		t.Fatalf("load conflicts: %v", err)
	}
	for _, r := range rows {
		if r.UID == uid {
			return r.State, r.Resolution
		}
	}
	t.Fatalf("conflict %s vanished", uid)
	return "", ""
}

// conflictRowCount 返回任务冲突行总数与 OPEN 数。
func conflictRowCount(t *testing.T, f *engineFixture, jobUID string) (int, int) {
	t.Helper()
	rows, err := listConflictRows(context.Background(), f.db, jobUID)
	if err != nil {
		t.Fatal(err)
	}
	open := 0
	for _, r := range rows {
		if r.State == conflictStateOpen {
			open++
		}
	}
	return len(rows), open
}

// wireStatus 是 typed 错误的 wire status(errs 固定映射)。
func wireStatus(t *testing.T, err error) int {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("non-typed error: %v", err)
	}
	return e.Code.HTTPStatus()
}

// ---------------------------------------------------------------------------
// 层 1:词汇层
// ---------------------------------------------------------------------------

// TestResolveVocabularyHasNoSourceWinsWord:红线做结构断言——交付的决定
// 词汇不含 WIN 词,任何决议请求都点不到自动/全局赢者通道(sync.md §1:
// 不得借人工决议隐式开放全局 SOURCE_WINS;workflow §11:单向模式从不反
// 写源)。
func TestResolveVocabularyHasNoSourceWinsWord(t *testing.T) {
	for _, word := range []string{ResolutionKeepRemote, ResolutionKeepBoth, ResolutionManual} {
		if strings.Contains(word, "SOURCE_WINS") || strings.Contains(word, "DESTINATION_WINS") {
			t.Fatalf("decision vocabulary word %q carries a WIN channel", word)
		}
	}
}

// TestResolveRefusesSourceWinsRequests:请求 SOURCE_WINS → 422 点名决定;
// 什么都不被评估(SC-16 触发行)。
func TestResolveRefusesSourceWinsRequests(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt")
	v := viewByPath(t, views, "mirror/a.txt")
	fact := selection(v, ResolutionKeepRemote)
	fact.Decision = "SOURCE_WINS"
	writes := f.writesTotal()

	_, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{Selections: []ConflictSelection{fact}}, ResolveSubmit{})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("SOURCE_WINS decision: want SCHEMA_INVALID, got %v", err)
	}
	if got := wireStatus(t, err); got != 422 {
		t.Fatalf("SOURCE_WINS wire status = %d, want 422", got)
	}
	for _, word := range []string{"DESTINATION_WINS", "PROPAGATE", ""} {
		bad := fact
		bad.Decision = word
		if _, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{Selections: []ConflictSelection{bad}}, ResolveSubmit{}); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("decision %q: want SCHEMA_INVALID, got %v", word, err)
		}
	}
	if state, _ := conflictState(t, f, job, v.UID); state != conflictStateOpen {
		t.Fatalf("refused plan settled the conflict: state %s", state)
	}
	if f.writesTotal() != writes {
		t.Fatal("a refused decision must never write")
	}
}

// TestResolveRefusesUnderpinnedPlans:缺失拒绝——空 Plan、无目的端钉的
// KEEP_REMOTE、无源钉的 KEEP_BOTH、重复冲突 UID 各答 422 并点名字段;
// 零写。
func TestResolveRefusesUnderpinnedPlans(t *testing.T) {
	f := newEngineFixture(t)
	job, _ := conflictedFiles(t, f, "a.txt")
	writes := f.writesTotal()

	if _, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{}, ResolveSubmit{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty plan: want SCHEMA_INVALID, got %v", err)
	}
	noDest := ConflictSelection{ConflictUID: "cfl-x", Decision: ResolutionKeepRemote}
	if _, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{Selections: []ConflictSelection{noDest}}, ResolveSubmit{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("KEEP_REMOTE without destination pin: want SCHEMA_INVALID, got %v", err)
	}
	noSrc := ConflictSelection{ConflictUID: "cfl-x", Decision: ResolutionKeepBoth, DestVersion: "v1"}
	if _, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{Selections: []ConflictSelection{noSrc}}, ResolveSubmit{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("KEEP_BOTH without source pin: want SCHEMA_INVALID, got %v", err)
	}
	dup := ConflictSelection{ConflictUID: "cfl-x", Decision: ResolutionManual}
	if _, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{Selections: []ConflictSelection{dup, dup}}, ResolveSubmit{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("duplicated conflict UID: want SCHEMA_INVALID, got %v", err)
	}
	if f.writesTotal() != writes {
		t.Fatal("refused plans must never write")
	}
}

// ---------------------------------------------------------------------------
// KEEP_REMOTE:保留目标冲突版本,绝不反写源
// ---------------------------------------------------------------------------

// TestResolveKeepRemoteRecordsDecidedPair:显式决议 KEEP_REMOTE——目的端
// 冲突版本成为 item 的已决定状态,零端点写,冲突结算;下一轮计划 KEEP
// (新决定使冲突退役)而不是重新升起或覆盖。基线头刻意不动。
func TestResolveKeepRemoteRecordsDecidedPair(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt")
	v := viewByPath(t, views, "mirror/a.txt")
	if v.Source["version"] == "" || v.Dest["version"] == "" {
		t.Fatalf("presentation lost the pinned facts: %+v", v)
	}
	headBefore, _ := f.latestHead(job)

	writes := f.writesTotal()
	res, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, ResolveSubmit{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(res.Applied) != 1 || res.Applied[0].Outcome != OutcomeResolved {
		t.Fatalf("applied = %+v, want one RESOLVED decision", res.Applied)
	}
	if f.writesTotal() != writes {
		t.Fatal("KEEP_REMOTE must not write to either endpoint")
	}
	if state, resolution := conflictState(t, f, job, v.UID); state != conflictStateResolved || resolution != ResolutionKeepRemote {
		t.Fatalf("conflict state=%s resolution=%s, want RESOLVED/KEEP_REMOTE", state, resolution)
	}
	views, err = f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(views) != 0 {
		t.Fatalf("resolved conflict still listed: %v %+v", err, views)
	}

	// item 基线记录被决定的一对(KEPT_REMOTE,双侧版本),下一轮比较
	// 信任它(baselineTrustworthy 按身份钉扎接纳)。
	items, _, _ := f.itemCounts(job)
	it := items["mirror/a.txt"]
	if it.State != ItemKeptRemote || it.SourceVersion != v.Source["version"] || it.DestinationVersion != v.Dest["version"] {
		t.Fatalf("decided item = %+v, want the pinned pair in KEPT_REMOTE", it)
	}

	// 基线头不动:决议不是 Rebaseline,头保持最后完整 run 的收敛证据。
	headAfter, ok := f.latestHead(job)
	if !ok || headAfter.Head != headBefore.Head || headAfter.Validity != HeadValid {
		t.Fatalf("resolution touched the history head: before %+v after %+v", headBefore, headAfter)
	}

	// 下一轮:KEEP,零冲突,零写——分歧已决,既不无声覆盖也不重新升起。
	out := f.run(job)
	if out.State != RunCompleted || out.Coverage.Conflicts != 0 || out.Coverage.Kept != 1 {
		t.Fatalf("post-decision run = %s coverage %+v, want COMPLETED/KEEP", out.State, out.Coverage)
	}
	if f.writesTotal() != writes {
		t.Fatal("the decided item must not be re-written behind the decision")
	}
}

// TestResolveKeepRemoteOnDeletedVsModified:删除侧冲突的源钉是 ABSENT;
// KEEP_REMOTE 把保留副本定为已决定状态,零写;下一轮无声 keep(§8.2:
// 「一侧删除,另一侧已修改→保留修改内容」;D5-S22:保留,不传播删除)。
func TestResolveKeepRemoteOnDeletedVsModified(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("keep.txt", "k")
	f.ft.src.put("gone.txt", "bye")
	job := f.createJob("resolve-dvm", "mirror", "mirror")
	f.run(job)
	delete(f.ft.src.Files, "gone.txt")
	dest := f.ft.dst.Files["gone.txt"]
	dest.Content = []byte("user edited meanwhile")
	f.ft.dst.VersionSeq++
	dest.Version = fmt.Sprintf("v-user-edit-%d", f.ft.dst.VersionSeq)
	if res := f.run(job); res.State != RunConflicted {
		t.Fatalf("setup run = %s, want CONFLICTED", res.State)
	}
	views, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(views) != 1 {
		t.Fatalf("views = %+v err %v", views, err)
	}
	v := views[0]
	if v.Source["version"] != "" {
		t.Fatalf("deleted-side presentation carries a source version: %+v", v)
	}

	// KEEP_BOTH 没有源侧可发布 → 422。
	if _, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepBoth)}}, ResolveSubmit{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("KEEP_BOTH on a deleted-side conflict: want SCHEMA_INVALID, got %v", err)
	}

	res, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, ResolveSubmit{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Applied[0].Outcome != OutcomeResolved {
		t.Fatalf("applied = %+v", res.Applied)
	}
	if string(f.ft.dst.Files["gone.txt"].Content) != "user edited meanwhile" {
		t.Fatal("the retained copy must survive the decision unchanged")
	}
	out := f.run(job)
	if out.State != RunCompleted || out.Coverage.Conflicts != 0 || out.Coverage.KeptRemote != 1 {
		t.Fatalf("post-decision run = %s coverage %+v, want a silent keep", out.State, out.Coverage)
	}
}

// ---------------------------------------------------------------------------
// KEEP_BOTH:稳定冲突名发布,两端原对象均不覆盖,不能无限复制
// ---------------------------------------------------------------------------

// TestResolveKeepBothPublishesStableObject:KEEP_BOTH——源对象以稳定冲突
// 名(no-replace 创建)发布为新的目的端对象,两端原对象都不动;副本核验
// 通过后基线才接纳这一对与副本;下一轮识别该 relation 不重拷(不能无限
// 复制)。
func TestResolveKeepBothPublishesStableObject(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt")
	v := viewByPath(t, views, "mirror/a.txt")

	name := conflictObjectName("a.txt", v.UID)
	if !strings.Contains(name, ".conflict-") || name == "a.txt" {
		t.Fatalf("conflict name %q is not a stable conflict sibling", name)
	}
	if name != conflictObjectName("a.txt", v.UID) {
		t.Fatal("the conflict name must derive deterministically from the conflict id (非墙钟唯一依据)")
	}

	writesNoReplace := f.ft.writesNoReplace
	srcContent := string(f.ft.src.Files["a.txt"].Content)
	dstContent := string(f.ft.dst.Files["a.txt"].Content)

	res, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepBoth)}}, ResolveSubmit{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	applied := res.Applied[0]
	if applied.Outcome != OutcomeResolved || applied.ConflictObject != name {
		t.Fatalf("applied = %+v, want RESOLVED with the stable name", applied)
	}
	// 两端原对象均不覆盖。
	if string(f.ft.src.Files["a.txt"].Content) != srcContent {
		t.Fatal("the source original was modified")
	}
	if string(f.ft.dst.Files["a.txt"].Content) != dstContent {
		t.Fatal("the destination original was overwritten")
	}
	// 副本以稳定名落地,内容是源内容。
	copied, ok := f.ft.dst.Files[name]
	if !ok || string(copied.Content) != srcContent {
		t.Fatalf("conflict object %q = %+v, want the source content", name, copied)
	}
	if f.ft.writesNoReplace != writesNoReplace+1 || f.ft.writesConditional != 0 {
		t.Fatalf("writes no-replace=%d conditional=%d, want exactly one no-replace publish",
			f.ft.writesNoReplace, f.ft.writesConditional)
	}
	// 基线:被决定的一对(原路径 SYNCED)+ 发布的副本(冲突名路径
	// KEPT_REMOTE)。
	items, _, _ := f.itemCounts(job)
	pair := items["mirror/a.txt"]
	copyPathKey := PathKey(EndpointRef{StorageUID: "fs-src", Scope: "mirror"}, name)
	copyRow := items[copyPathKey]
	if pair.State != ItemSynced || pair.SourceVersion != v.Source["version"] || pair.DestinationVersion != v.Dest["version"] {
		t.Fatalf("pair row = %+v, want the decided pair in SYNCED", pair)
	}
	if copyRow.State != ItemKeptRemote || copyRow.DestinationVersion == "" {
		t.Fatalf("copy row = %+v, want KEPT_REMOTE with its destination version", copyRow)
	}
	if state, resolution := conflictState(t, f, job, v.UID); state != conflictStateResolved || resolution != ResolutionKeepBoth {
		t.Fatalf("conflict state=%s resolution=%s", state, resolution)
	}

	// 再次运行识别该 relation:原路径 KEEP + 副本无声 keep,零新写——
	// 不无限复制,不重新升起。
	totalBefore := f.writesTotal()
	out := f.run(job)
	if out.State != RunCompleted || out.Coverage.Conflicts != 0 {
		t.Fatalf("post-resolution run = %s coverage %+v", out.State, out.Coverage)
	}
	if out.Coverage.Kept != 1 || out.Coverage.KeptRemote != 1 {
		t.Fatalf("coverage = %+v, want the pair KEEP and the copy kept-remote", out.Coverage)
	}
	if f.writesTotal() != totalBefore {
		t.Fatalf("writes after the next run = %d, want no re-copy", f.writesTotal())
	}
	total, open := conflictRowCount(t, f, job)
	if total != 1 || open != 0 {
		t.Fatalf("conflict rows = %d open %d, want exactly the resolved one (no re-raise)", total, open)
	}
}

// ---------------------------------------------------------------------------
// 层 3:双方版本重验,漂移拒绝整个 Plan
// ---------------------------------------------------------------------------

// TestResolveDriftRefusesWholePlan:呈现之后任一端漂移(目的端 bump 或源
// bump)拒绝整个 Plan(typed RESOURCE_VERSION_CONFLICT,409):零写、冲突
// 全部保持 OPEN、基线(含未漂移 item)原样(任何一端变化均重新 Plan;
// SC-16:失配重新批准)。
func TestResolveDriftRefusesWholePlan(t *testing.T) {
	t.Run("destination drifted", func(t *testing.T) {
		f := newEngineFixture(t)
		job, views := conflictedFiles(t, f, "a.txt", "b.txt")
		va := viewByPath(t, views, "mirror/a.txt")
		vb := viewByPath(t, views, "mirror/b.txt")

		// 一侧事实在呈现之后移动。
		f.ft.dst.VersionSeq++
		f.ft.dst.Files["a.txt"].Version = "v-late-writer"
		writes := f.writesTotal()

		_, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{Selections: []ConflictSelection{
			selection(va, ResolutionKeepRemote), selection(vb, ResolutionKeepRemote),
		}}, ResolveSubmit{})
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("drifted plan: want RESOURCE_VERSION_CONFLICT, got %v", err)
		}
		if got := wireStatus(t, err); got != 409 {
			t.Fatalf("drift wire status = %d, want 409", got)
		}
		for _, v := range []ConflictView{va, vb} {
			if state, _ := conflictState(t, f, job, v.UID); state != conflictStateOpen {
				t.Fatalf("conflict %s settled by a refused plan", v.UID)
			}
		}
		if f.writesTotal() != writes {
			t.Fatal("a refused plan must never write")
		}
		items, _, _ := f.itemCounts(job)
		if items["mirror/b.txt"].State == ItemKeptRemote {
			t.Fatal("a refused plan must not commit even the undrifted item (whole-plan refusal)")
		}
	})

	t.Run("source drifted", func(t *testing.T) {
		f := newEngineFixture(t)
		job, views := conflictedFiles(t, f, "a.txt")
		v := viewByPath(t, views, "mirror/a.txt")
		f.ft.src.put("a.txt", "src-moved-late") // 呈现之后 version+content bump
		writes := f.writesTotal()

		_, err := f.eng.ResolveConflicts(context.Background(), job,
			ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepBoth)}}, ResolveSubmit{})
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("drifted source: want RESOURCE_VERSION_CONFLICT, got %v", err)
		}
		if state, _ := conflictState(t, f, job, v.UID); state != conflictStateOpen {
			t.Fatal("a refused plan settled the conflict")
		}
		if f.writesTotal() != writes {
			t.Fatal("a refused plan must never publish the conflict object")
		}
	})
}

// TestResolveIdentityFailuresAreTyped:身份探测与其他 pass 同一 fail-closed
// 姿态——源不可达答 SOURCE_UNSTABLE(503),目的端不可达答
// DESTINATION_CHANGED(409),零写,冲突保持 OPEN。两次尝试是两次独立
// 提交(各自的幂等键):持久 Operation 落 failed 终态后,同键重放已录
// typed 失败(naslo-i7ou.10 幂等语义;新键重新提交才重新执行)。
func TestResolveIdentityFailuresAreTyped(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt")
	v := viewByPath(t, views, "mirror/a.txt")
	writes := f.writesTotal()

	f.ft.identityErr["fs-src"] = errors.New("link down")
	_, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}},
		ResolveSubmit{IdempotencyKey: "id-attempt-1"})
	if !errs.Is(err, CodeSourceUnstable) || wireStatus(t, err) != 503 {
		t.Fatalf("source identity failure: want SOURCE_UNSTABLE/503, got %v (%d)", err, wireStatus(t, err))
	}
	f.ft.identityErr["fs-src"] = nil
	f.ft.identityErr["fs-dst"] = errors.New("link down")
	_, err = f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}},
		ResolveSubmit{IdempotencyKey: "id-attempt-2"})
	if !errs.Is(err, CodeDestinationChanged) || wireStatus(t, err) != 409 {
		t.Fatalf("destination identity failure: want DESTINATION_CHANGED/409, got %v (%d)", err, wireStatus(t, err))
	}
	f.ft.identityErr["fs-dst"] = nil
	if f.writesTotal() != writes {
		t.Fatal("identity-failed resolutions must never write")
	}
	if state, _ := conflictState(t, f, job, v.UID); state != conflictStateOpen {
		t.Fatal("an identity-failed resolution settled the conflict")
	}
}

// ---------------------------------------------------------------------------
// 重复决议:接回同一 action;已决冲突换决定拒绝
// ---------------------------------------------------------------------------

// TestResolveRepeatedDecisionReplaysSameOutcome:重复决议接回同一 action
// ——同决定同钉扎重放已录结局,零新效果;已决冲突上的不同决定 409 拒绝
// (重复不扩影响)。
func TestResolveRepeatedDecisionReplaysSameOutcome(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt")
	v := viewByPath(t, views, "mirror/a.txt")

	first, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, ResolveSubmit{})
	if err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	writes := f.writesTotal()

	again, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, ResolveSubmit{})
	if err != nil {
		t.Fatalf("repeated resolve: %v", err)
	}
	if again.Applied[0].Outcome != first.Applied[0].Outcome || again.Applied[0].ConflictUID != first.Applied[0].ConflictUID {
		t.Fatalf("replay = %+v, want the recorded %+v", again.Applied, first.Applied)
	}
	if f.writesTotal() != writes {
		t.Fatal("a repeated decision must not expand effects")
	}

	// 已决行上的不同决定在任何效果之前拒绝。
	writes = f.writesTotal()
	_, secondErr := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepBoth)}}, ResolveSubmit{})
	if !errs.Is(secondErr, errs.CodeDependencyBlocked) {
		t.Fatalf("second decision on a settled conflict: want DEPENDENCY_BLOCKED, got %v", secondErr)
	}
	if got := wireStatus(t, secondErr); got != 409 {
		t.Fatalf("second decision wire status = %d, want 409", got)
	}
	if f.writesTotal() != writes {
		t.Fatal("a refused second decision must never write")
	}
}

// ---------------------------------------------------------------------------
// MANUAL:未发布决议
// ---------------------------------------------------------------------------

// TestResolveManualKeepsPendingWithoutEffects:MANUAL 将候选保留为未发布
// 决议——决定记在行上,冲突保持 OPEN,零写、基线不动;视图仍列出它并带
// 未发布词;之后真正的决定仍然可能(候选是 pending,不是 settled)。
func TestResolveManualKeepsPendingWithoutEffects(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt")
	v := viewByPath(t, views, "mirror/a.txt")
	writes := f.writesTotal()

	res, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionManual)}}, ResolveSubmit{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Applied[0].Outcome != OutcomePending {
		t.Fatalf("applied = %+v, want PENDING", res.Applied)
	}
	if state, resolution := conflictState(t, f, job, v.UID); state != conflictStateOpen || resolution != ResolutionManual {
		t.Fatalf("conflict state=%s resolution=%s, want OPEN/MANUAL (未发布决议)", state, resolution)
	}
	listed, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil || len(listed) != 1 || listed[0].Detail["resolutionRecordedAt"] == "" {
		t.Fatalf("listed = %+v err %v, want the pending conflict still visible with its record stamp", listed, err)
	}
	if f.writesTotal() != writes {
		t.Fatal("MANUAL must not write")
	}
	items, _, _ := f.itemCounts(job)
	if it := items["mirror/a.txt"]; it.State == ItemKeptRemote || it.State == ItemSynced {
		t.Fatalf("MANUAL must not touch the baseline: %+v", it)
	}
	// 之后真正的决定仍可能。
	if _, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, ResolveSubmit{}); err != nil {
		t.Fatalf("decision after MANUAL: %v", err)
	}
	if state, _ := conflictState(t, f, job, v.UID); state != conflictStateResolved {
		t.Fatalf("post-decision state = %s", state)
	}
}

// ---------------------------------------------------------------------------
// 基线只更新成功项 + 未决路径负例
// ---------------------------------------------------------------------------

// TestResolveKeepBothOccupiedNameFailsItemOnly:稳定名被占用时 no-replace
// 发布拒绝,该 item 诚实失败(冲突保持 OPEN,无基线),Plan 其余决议照常
// 提交;下一轮未决路径照旧冲突(fail-closed 负例:未决议行绝不自动放行),
// 且绝不写该路径。
func TestResolveKeepBothOccupiedNameFailsItemOnly(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt", "b.txt")
	va := viewByPath(t, views, "mirror/a.txt")
	vb := viewByPath(t, views, "mirror/b.txt")

	// 占用者已握住 a.txt KEEP_BOTH 的稳定名。
	squatterName := conflictObjectName("a.txt", va.UID)
	f.ft.dst.put(squatterName, "squatter")

	res, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{Selections: []ConflictSelection{
		selection(va, ResolutionKeepBoth), selection(vb, ResolutionKeepRemote),
	}}, ResolveSubmit{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	byUID := map[string]ResolvedConflict{}
	for _, a := range res.Applied {
		byUID[a.ConflictUID] = a
	}
	if got := byUID[va.UID]; got.Outcome != OutcomeFailed || got.Detail == "" {
		t.Fatalf("occupied-name item = %+v, want FAILED with a reason", got)
	}
	if got := byUID[vb.UID]; got.Outcome != OutcomeResolved {
		t.Fatalf("undrifted sibling = %+v, want RESOLVED (基线只更新成功项)", got)
	}
	if string(f.ft.dst.Files[squatterName].Content) != "squatter" {
		t.Fatal("the publish must never overwrite the occupied name")
	}
	if state, _ := conflictState(t, f, job, va.UID); state != conflictStateOpen {
		t.Fatal("the failed item's conflict must stay open")
	}
	items, _, _ := f.itemCounts(job)
	if items["mirror/a.txt"].State == ItemSynced {
		t.Fatal("a failed publish must not baseline the pair")
	}

	// 负例:未决路径(a.txt)下一轮照旧 fail-closed CONFLICT,绝不自动
	// 放行;同一版本的冲突保留原 OPEN 行,占位对象是新的目的端事实,
	// 因而只新增一条冲突行,全程零写。
	writes := f.writesTotal()
	out := f.run(job)
	if out.State != RunConflicted || out.Coverage.Conflicts != 2 {
		t.Fatalf("next run = %s coverage %+v, want the undecided path and the untracked squatter to conflict", out.State, out.Coverage)
	}
	if f.writesTotal() != writes {
		t.Fatal("the undecided path must not be written behind the failed decision")
	}
	fresh, err := f.eng.ListConflicts(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	raised := map[string]bool{}
	for _, view := range fresh {
		raised[view.PathKey] = true
	}
	if !raised["mirror/a.txt"] {
		t.Fatalf("the undecided path did not re-raise: %+v", fresh)
	}
	for _, view := range fresh {
		if view.PathKey == "mirror/a.txt" && (view.UID != va.UID || view.RunUID != va.RunUID) {
			t.Fatalf("same observation replaced its existing OPEN conflict: got %+v, want %+v", view, va)
		}
	}
	if raised["mirror/b.txt"] {
		t.Fatalf("the decided path re-raised: %+v", fresh)
	}
	total, open := conflictRowCount(t, f, job)
	// 3 行 = 已决的 vb(RESOLVED)+ 原样保留的 va(OPEN)+ 占位对象新 OPEN。
	if total != 3 || open != 2 {
		t.Fatalf("conflict rows = %d open %d, want one resolved row and two OPEN facts", total, open)
	}
	if string(f.ft.dst.Files["a.txt"].Content) != "dest-edit-of-a.txt" {
		t.Fatal("the undecided path's destination copy was mutated")
	}
}

// ---------------------------------------------------------------------------
// 寻址
// ---------------------------------------------------------------------------

// TestResolveUnknownConflictOrJobRefused:命名未知冲突、或别的任务的冲突
// 的决议,在任何事情发生之前 404。
func TestResolveUnknownConflictOrJobRefused(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt")
	v := viewByPath(t, views, "mirror/a.txt")

	_, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{{ConflictUID: "cfl-nowhere", Decision: ResolutionManual}}}, ResolveSubmit{})
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown conflict: want NOT_FOUND, got %v", err)
	}

	f.ft.src.put("other.txt", "o")
	job2 := f.createJob("resolve-other", "mirror2", "mirror2")
	_, err = f.eng.ResolveConflicts(context.Background(), job2,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionManual)}}, ResolveSubmit{})
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("foreign job's conflict: want NOT_FOUND, got %v", err)
	}
	if got := wireStatus(t, err); got != 404 {
		t.Fatalf("not-found wire status = %d, want 404", got)
	}
}

// ---------------------------------------------------------------------------
// 决议同事务(崩溃窗注入)
// ---------------------------------------------------------------------------

// crashBeforeCommitDB 在调用方事务的全部写完成之后、提交之前注入崩溃:
// SQLite 回滚整个事务——模拟「写完了但 commit 没到」的崩溃窗。决议的
// 基线写与冲突结算若不在同一事务,这个窗口会留下半套账。
type crashBeforeCommitDB struct {
	DB
	failNext bool
}

func (d *crashBeforeCommitDB) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return d.DB.Mutate(ctx, func(tx *sql.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		if d.failNext {
			return errors.New("injected crash before commit")
		}
		return nil
	})
}

// TestResolveDecisionCommitsAtomically:决议账本写与冲突结算同一事务——
// 提交前注入崩溃,两边一起回滚(绝不出现「item 已定而冲突仍 OPEN」或
// 「冲突已结而基线未记」);恢复后同一决议原样成功。
func TestResolveDecisionCommitsAtomically(t *testing.T) {
	t.Run("keep remote", func(t *testing.T) {
		f := newEngineFixture(t)
		job, views := conflictedFiles(t, f, "a.txt")
		v := viewByPath(t, views, "mirror/a.txt")
		crashy := &crashBeforeCommitDB{DB: f.db, failNext: true}
		eng := NewEngine(EngineDeps{DB: crashy, Transport: f.ft})

		_, err := eng.ResolveConflicts(context.Background(), job,
			ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, ResolveSubmit{})
		if err == nil {
			t.Fatal("injected crash did not surface")
		}
		items, _, _ := f.itemCounts(job)
		if it := items["mirror/a.txt"]; it.State == ItemKeptRemote {
			t.Fatal("crashed decision left the item decided (baseline committed without the settle)")
		}
		if state, _ := conflictState(t, f, job, v.UID); state != conflictStateOpen {
			t.Fatalf("crashed decision settled the conflict: %s", state)
		}

		// 恢复:同一决议(同钉扎)原样成功。
		crashy.failNext = false
		res, err := eng.ResolveConflicts(context.Background(), job,
			ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, ResolveSubmit{})
		if err != nil || res.Applied[0].Outcome != OutcomeResolved {
			t.Fatalf("retry after crash: %+v %v", res, err)
		}
		if state, resolution := conflictState(t, f, job, v.UID); state != conflictStateResolved || resolution != ResolutionKeepRemote {
			t.Fatalf("post-crash state=%s resolution=%s", state, resolution)
		}
	})

	t.Run("keep both", func(t *testing.T) {
		f := newEngineFixture(t)
		job, views := conflictedFiles(t, f, "a.txt")
		v := viewByPath(t, views, "mirror/a.txt")
		name := conflictObjectName("a.txt", v.UID)
		crashy := &crashBeforeCommitDB{DB: f.db, failNext: true}
		eng := NewEngine(EngineDeps{DB: crashy, Transport: f.ft})

		_, err := eng.ResolveConflicts(context.Background(), job,
			ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepBoth)}}, ResolveSubmit{})
		if err == nil {
			t.Fatal("injected crash did not surface")
		}
		// 发布已发生(durable 目的端写),但三行账——一对、副本、结算——
		// 必须一个都没落;副本保持为未跟踪对象,下一轮作为新冲突呈现,
		// 绝不是半套账。
		if state, _ := conflictState(t, f, job, v.UID); state != conflictStateOpen {
			t.Fatalf("crashed decision settled the conflict: %s", state)
		}
		items, _, _ := f.itemCounts(job)
		if _, decided := items["mirror/a.txt"]; decided && items["mirror/a.txt"].State == ItemSynced {
			t.Fatal("crashed decision left the decided pair baselined")
		}
		if copyRow, baselined := items[PathKey(EndpointRef{StorageUID: "fs-src", Scope: "mirror"}, name)]; baselined && copyRow.State == ItemKeptRemote {
			t.Fatal("crashed decision left the copy row baselined")
		}
	})
}

// ---------------------------------------------------------------------------
// errs wire 接线(三码信封形状逐字钉)
// ---------------------------------------------------------------------------

// TestTransportResultCodesWireEnvelope:rd6.1 的三个域报告词经本票 init
// 接线后,信封形状与 status/retry 逐字钉死(status 漂移 = API 契约漂移):
// DESTINATION_CHANGED/DESTINATION_MISSING → 409 REPLAN,SOURCE_UNSTABLE →
// 503 RETRY_READ(旧仓 errors.go httpStatus 裁决);Validate 保证声明即有
// 映射,掉行的合并不可能以误导性 500 上线。
func TestTransportResultCodesWireEnvelope(t *testing.T) {
	cases := []struct {
		code   errs.Code
		status int
		retry  errs.RetryClass
	}{
		{CodeDestinationChanged, 409, errs.Replan},
		{CodeDestinationMissing, 409, errs.Replan},
		{CodeSourceUnstable, 503, errs.RetryRead},
	}
	for _, c := range cases {
		var e *errs.Error
		if !errors.As(typedOf(c.code, "probe"), &e) {
			t.Fatalf("%s: typedOf produced a non-typed error", c.code)
		}
		if got := e.Code.HTTPStatus(); got != c.status {
			t.Errorf("HTTPStatus(%s) = %d, want %d", c.code, got, c.status)
		}
		if got := e.Code.RetryClass(); got != c.retry {
			t.Errorf("RetryClass(%s) = %q, want %q", c.code, got, c.retry)
		}
		b, err := json.Marshal(e.Envelope())
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf(`{"error":{"code":%q,"message":"probe"}}`, string(c.code))
		if string(b) != want {
			t.Errorf("envelope(%s) = %s, want %s", c.code, b, want)
		}
	}
	if err := errs.Validate(); err != nil {
		t.Fatalf("declared codes without mapping after sync wiring: %v", err)
	}
	// sentinel(适配器 wrap 面)与 Declare 的码同字面量:errors.Is 匹配。
	if !errs.Is(ErrDestinationChanged, CodeDestinationChanged) ||
		!errs.Is(ErrSourceUnstable, CodeSourceUnstable) ||
		!errs.Is(ErrDestinationMissing, CodeDestinationMissing) {
		t.Fatal("transport sentinels lost their wire codes")
	}
}

// TestResolvedSurfaceCompilesAgainstSchema:零迁移钉——v016 的
// sync_conflicts 已带决议所需列(resolution/state OPEN|RESOLVED/
// detail_json);本断言经真实控制库装载+结算一条行,列缺口会在这里炸。
func TestResolvedSurfaceCompilesAgainstSchema(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt")
	v := viewByPath(t, views, "mirror/a.txt")
	if _, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepRemote)}}, ResolveSubmit{}); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	rows, err := listConflictRows(context.Background(), f.db, job)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].State != conflictStateResolved ||
		rows[0].Resolution != ResolutionKeepRemote ||
		rows[0].Detail["resolvedSourceVersion"] != v.Source["version"] ||
		rows[0].Detail["resolvedDestinationVersion"] != v.Dest["version"] {
		t.Fatalf("resolved ledger row = %+v, want RESOLVED/KEEP_REMOTE with the pinned facts", rows)
	}
}

// sqlite import 钉:crashBeforeCommitDB 的事务签名是包内事务面的别名。
var _ interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
} = (*crashBeforeCommitDB)(nil)

// 钉 naslo-lqpb:缺席钉(SourceVersion="")只认 typed ErrSourceAbsent;
// 源端非缺席读错误(权限/网络/盘故障)拒绝整个 Plan(RESOURCE_VERSION_
// CONFLICT),绝不落成「源缺失」基线——修前任意读错误被当缺席证据,
// KEEP_REMOTE 落 SourceVersion="" 基线后,下一轮按「源重新出现」传播
// UPDATE,覆盖用户显式选择保留的目的端版本(与 mirror.go 2026-10-07
// P2-1 同裁决)。
func TestResolveAbsentPinRequiresProvableAbsence(t *testing.T) {
	f := newEngineFixture(t)
	src := EndpointSelector{StorageUID: "fs-src"}
	dst := EndpointSelector{StorageUID: "fs-dst"}
	rel := "mirror/kept.txt"
	dstFile := f.ft.dst.put(rel, "kept-remote-content")
	sel := ConflictSelection{
		ConflictUID: "cfl-absent-pin", Decision: ResolutionKeepRemote,
		DestVersion: dstFile.Version,
	}

	// 源端非缺席读错误:缺席钉不成立 → typed 拒绝,零结算。
	f.ft.readErr["fs-src:"+rel] = errors.New("sftp: connection reset by peer")
	err := f.eng.verifySelectionPins(context.Background(), src, dst, sel, rel)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("unprovable absence err = %v, want RESOURCE_VERSION_CONFLICT refusing the plan", err)
	}
	delete(f.ft.readErr, "fs-src:"+rel)

	// typed 缺席(源文件不在):缺席钉成立,目的端钉吻合 → 验证通过。
	if err := f.eng.verifySelectionPins(context.Background(), src, dst, sel, rel); err != nil {
		t.Fatalf("provable absence must pass the pin check: %v", err)
	}

	// 反向钉:源其实在场(读成功)= 漂移拒绝(既有行为,防回归)。
	srcFile := f.ft.src.put(rel, "source-reappeared")
	_ = srcFile
	err = f.eng.verifySelectionPins(context.Background(), src, dst, sel, rel)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("existing source against absent pin err = %v, want drift refusal", err)
	}
}

// TestResolveKeepBothPostPublishDriftKeepsSettlement 钉 naslo-e1859:副本
// 发布核验成功后原对象漂移的路径,已发生的副本发布不丢账——结算物携带
// 「副本已落 <name>」事实随错误路径返回(冲突保持 OPEN),修复前该路径
// 返回空结算物,已落地副本不进任何账面。
func TestResolveKeepBothPostPublishDriftKeepsSettlement(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt")
	v := viewByPath(t, views, "mirror/a.txt")

	// 注入:KEEP_BOTH 的副本名核验成功交出后,并发写者只 bump 原对象的
	// 版本(「窗口内原对象漂移」确定性复现)。
	// 副本名按端点相对路径构造(pathKey 是账本键,不是端点路径)。
	name := conflictObjectName("a.txt", conflictUIDOf(t, v))
	f.ft.bumpOtherOnVerify[name] = "a.txt"

	res, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(v, ResolutionKeepBoth)}}, ResolveSubmit{})
	if err != nil {
		t.Fatalf("resolve must settle the failed item in-band, got a plan-level error: %v", err)
	}
	if len(res.Applied) != 1 || res.Applied[0].Outcome != OutcomeFailed {
		t.Fatalf("applied = %+v, want one FAILED settlement carrying the published-copy fact", res.Applied)
	}
	// 冲突保持 OPEN(语义正确),但账面如实点名已落副本。
	if state, _ := conflictState(t, f, job, v.UID); state != conflictStateOpen {
		t.Fatalf("conflict state = %s, want OPEN (the drift keeps the conflict open)", state)
	}
	if res.Applied[0].ConflictObject != name {
		t.Fatalf("settlement conflictObject = %q, want the published copy name %q (the landed effect stays on the books)", res.Applied[0].ConflictObject, name)
	}
	// 副本确实已落地(已发生的效应),下一轮作为 dst-only 冲突重新呈现。
	if _, ok := f.ft.dst.Files[name]; !ok {
		t.Fatalf("the published conflict copy %s should exist on the destination", name)
	}
}

// conflictUIDOf 从呈现视图取冲突 UID(测试便利)。
func conflictUIDOf(t *testing.T, v ConflictView) string {
	t.Helper()
	if v.UID == "" {
		t.Fatalf("conflict view carries no UID: %+v", v)
	}
	return v.UID
}
