package protection

// appsource_test.go — 官方应用恢复点编排面的钉测(naslo-bshq,
// architecture.md §8.1「官方应用执行对应后端支持的停写/导出或一致快照,
// 恢复点包含相互匹配的数据库、配置、原始数据及版本信息」+ immich.md
// §6.14 可恢复 Photos 恢复点组成与备份顺序)。
//
// 钉面:
//   - 应用源词法(app:<kind>:<uid>)与受理门(validateSource 双形状);
//   - §6.14 备份顺序的时序约束:应用停写/导出(事实面)→ 一致读视图
//     获取 → 原始数据捕获——顺序错了不成恢复点;
//   - 「版本信息相互匹配」的校验语义:产物自报版本 vs 集成元数据记录
//     版本,不匹配 typed 拒绝(确定性失败,不重试,重跑收敛);
//   - 组合入账形状:recovery_points 行的 receipt 文档新增 app 块(应用
//     备份产物引用 + 密封凭据引用 + 原始数据源 + external 依赖的既有保
//     护状态),账本零加列零迁移;
//   - 恢复方向的半边语义:预览披露组合与 app 腿还原能力词;
//   - adopt 腿对应用任务的诚实拒绝(顺序不可证明 → 拒绝采纳,不伪造)。
//
// 全部走假引擎/假应用源/假视图解析器(域词汇与门序的钉);真 docker
// 事实面竖切已在两个集成包(matrix #16/17、jellyfin 竖切),不在此重复。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// validAppUID 是 app- + 22 base64url 字符的合法形状(ids.NewUID("app-"))。
const validAppUID = "app-ABCDEFGHIJKLMNOPQRSTUV"

// --- 词法 ----------------------------------------------------------------

func TestAppSourceWordGrammar(t *testing.T) {
	// 合法词:两种官方 kind。
	for _, kind := range []string{AppSourceKindJellyfin, AppSourceKindImmich} {
		word, err := AppSourceWord(kind, validAppUID)
		if err != nil {
			t.Fatalf("AppSourceWord(%s): %v", kind, err)
		}
		if word != "app:"+kind+":"+validAppUID {
			t.Fatalf("AppSourceWord(%s) = %q", kind, word)
		}
		gotKind, gotUID, ok, err := ParseAppSource(word)
		if err != nil || !ok {
			t.Fatalf("ParseAppSource(%q): ok=%v err=%v", word, ok, err)
		}
		if gotKind != kind || gotUID != validAppUID {
			t.Fatalf("ParseAppSource roundtrip = (%q,%q)", gotKind, gotUID)
		}
	}
	// 路径词不是应用源(寻常事实,不是错误)。
	if _, _, ok, err := ParseAppSource("/srv/data"); err != nil || ok {
		t.Fatalf("ParseAppSource(path): ok=%v err=%v, want ok=false nil", ok, err)
	}
	// 非法词:typed SCHEMA_INVALID(带 app: 前缀但不合文法)。
	for _, bad := range []string{
		"app:",                    // 无 kind
		"app:jellyfin",            // 无 uid
		"app:plex:" + validAppUID, // kind 出词汇表
		"app::" + validAppUID,     // 空 kind
		"app:jellyfin:",           // 空 uid
		"app:jellyfin:bkt-abcd",   // uid 前缀不是 app-
		"app:jellyfin:app-short",  // uid 形状不合(长度)
		"app:jellyfin:app-" + strings.Repeat("A", 23), // uid 过长
		"app:jellyfin:app-AAAAAAAAAAAAAAAAAAAA:extra", // 多段
		"app:jellyfin:app-AAAAAAAAAAAAAAAAAAAA/..",    // 路径形状
	} {
		if _, _, ok, err := ParseAppSource(bad); err == nil {
			t.Fatalf("ParseAppSource(%q): want typed refusal", bad)
		} else if ok {
			t.Fatalf("ParseAppSource(%q): ok=true with error", bad)
		} else if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("ParseAppSource(%q): err code = %v, want SCHEMA_INVALID", bad, err)
		}
	}
}

func TestValidateSourceAcceptsAppWords(t *testing.T) {
	// 合法应用词过受理门;坏应用词在受理门 typed 拒绝;路径词文法不变。
	word, err := AppSourceWord(AppSourceKindImmich, validAppUID)
	if err != nil {
		t.Fatalf("AppSourceWord: %v", err)
	}
	if err := validateSource(word); err != nil {
		t.Fatalf("validateSource(app word): %v", err)
	}
	if err := validateSource("/srv/data"); err != nil {
		t.Fatalf("validateSource(path): %v", err)
	}
	for _, bad := range []string{"app:", "app:plex:" + validAppUID, "app:jellyfin:app-short"} {
		if err := validateSource(bad); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("validateSource(%q): err = %v, want SCHEMA_INVALID", bad, err)
		}
	}
	// CreateTask 受理:应用词落库,路径文法词不受影响。
	f := newFixture(t)
	task, err := CreateTask(f.t.Context(), f.db, TaskSpec{
		Name: "app-backed", Source: word, Target: "/backup/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask(app word): %v", err)
	}
	kind, uid, ok, err := AppSourceOf(task)
	if err != nil || !ok || kind != AppSourceKindImmich || uid != validAppUID {
		t.Fatalf("AppSourceOf(stored task) = (%q,%q,%v,%v)", kind, uid, ok, err)
	}
	// 存量形状:路径任务 ok=false。
	pathTask := f.createTask("pathy", `{}`, `{}`)
	if _, _, ok, err := AppSourceOf(pathTask); err != nil || ok {
		t.Fatalf("AppSourceOf(path task): ok=%v err=%v", ok, err)
	}
}

// --- 版本匹配门 -----------------------------------------------------------

func TestMatchAppVersions(t *testing.T) {
	if err := matchAppVersions("v3.2.4", "v3.2.4"); err != nil {
		t.Fatalf("matchAppVersions(equal): %v", err)
	}
	err := matchAppVersions("v3.2.4", "v3.3.0")
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("matchAppVersions(mismatch): err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != appVersionMismatchWord {
		t.Fatalf("mismatch details missing reason word %q: %+v", appVersionMismatchWord, e)
	}
	if err := matchAppVersions("", "v3.2.4"); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("matchAppVersions(empty artifact): err = %v, want refusal", err)
	}
	if err := matchAppVersions("v3.2.4", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("matchAppVersions(empty recorded): err = %v, want SCHEMA_INVALID", err)
	}
}

// --- 组合文档 ------------------------------------------------------------

func TestAppCompositionReceiptRoundTrip(t *testing.T) {
	comp := &AppComposition{
		Kind:              AppSourceKindImmich,
		AppUID:            validAppUID,
		BackendInstanceID: "inst-1",
		SupportedContract: "immich-3.2",
		ArtifactVersion:   "v3.2.4",
		RecordedVersion:   "v3.2.4",
		Credentials:       []AppCredentialRef{{Purpose: "immich/management", Ref: "sec-1"}},
		RawDataSource:     "/srv/library",
		Artifact:          json.RawMessage(`{"filename":"backup.sql.gz"}`),
	}
	receipt, err := composeReceipt(CaptureFacts{SnapshotID: "abc"}, CaptureConsistency{Source: ConsistencySourceLiveFile, Reason: ReasonCaptureViewNotWired}, comp)
	if err != nil {
		t.Fatalf("composeReceipt(app): %v", err)
	}
	got, err := AppCompositionOf(receipt)
	if err != nil {
		t.Fatalf("appCompositionOf: %v", err)
	}
	if got == nil {
		t.Fatal("appCompositionOf: app block missing")
	}
	if got.Kind != comp.Kind || got.AppUID != comp.AppUID || got.ArtifactVersion != comp.ArtifactVersion ||
		got.RecordedVersion != comp.RecordedVersion || got.RawDataSource != comp.RawDataSource ||
		got.BackendInstanceID != comp.BackendInstanceID || got.SupportedContract != comp.SupportedContract ||
		len(got.Credentials) != 1 || got.Credentials[0] != comp.Credentials[0] {
		t.Fatalf("appCompositionOf roundtrip mismatch: %+v", got)
	}

	// 路径任务的既有 receipt(无 app 块)→ nil,寻常事实。
	legacy, err := composeReceipt(CaptureFacts{SnapshotID: "abc"}, CaptureConsistency{Source: ConsistencySourceSnapshotView}, nil)
	if err != nil {
		t.Fatalf("composeReceipt(nil): %v", err)
	}
	if got, err := AppCompositionOf(legacy); err != nil || got != nil {
		t.Fatalf("AppCompositionOf(legacy) = (%v,%v), want nil,nil", got, err)
	}
	// 更早的存量形状(只有 snapshotId 的历史 receipt)同样 nil,nil。
	if got, err := AppCompositionOf(`{"snapshotId":"abc"}`); err != nil || got != nil {
		t.Fatalf("AppCompositionOf(pre-dpt8 receipt) = (%v,%v), want nil,nil", got, err)
	}
	// app 块畸形的存量行:typed 拒绝(存量词汇外,不静默当路径点)。
	if _, err := AppCompositionOf(`{"app":{}}`); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("AppCompositionOf(malformed app): err = %v, want INTERNAL", err)
	}
}

func TestAppCompositionValidate(t *testing.T) {
	base := AppComposition{
		Kind:            AppSourceKindJellyfin,
		AppUID:          validAppUID,
		ArtifactVersion: "12.1.0",
		RecordedVersion: "12.1.0",
		RawDataSource:   "/srv/media",
	}
	if err := base.validate(); err != nil {
		t.Fatalf("validate(base): %v", err)
	}
	bad := []struct {
		name string
		mut  func(*AppComposition)
	}{
		{"kind outside vocabulary", func(c *AppComposition) { c.Kind = "plex" }},
		{"uid malformed", func(c *AppComposition) { c.AppUID = "app-short" }},
		{"artifact version empty", func(c *AppComposition) { c.ArtifactVersion = "" }},
		{"recorded version empty", func(c *AppComposition) { c.RecordedVersion = "" }},
		{"raw data source relative", func(c *AppComposition) { c.RawDataSource = "srv/media" }},
		{"credential ref empty", func(c *AppComposition) {
			c.Credentials = []AppCredentialRef{{Purpose: "p", Ref: ""}}
		}},
		{"artifact doc over budget", func(c *AppComposition) {
			c.Artifact = json.RawMessage(`{"k":"` + strings.Repeat("x", 9000) + `"}`)
		}},
	}
	for _, tc := range bad {
		c := base
		tc.mut(&c)
		if err := c.validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want SCHEMA_INVALID", tc.name, err)
		}
	}
}

// --- external 依赖的既有保护状态 -------------------------------------------

func TestExternalProtectionStates(t *testing.T) {
	f := newFixture(t)
	covered := f.createTaskAt("/srv/photos-external")
	f.seedPoint(covered, covered.UID+"@manual-1", "", time.Now())
	// 同路径第二个任务的更旧点:COVERED 报最新点(观察规则:最新捕获)。
	older := f.createTaskAt("/srv/photos-external/deep")
	f.seedPoint(older, older.UID+"@manual-2", "", time.Now().Add(-time.Hour))

	states, err := f.svc.externalProtectionStates(f.t.Context(), []AppExternalDependency{
		{Name: "covered", Paths: []string{"/srv/photos-external/f1"}},
		{Name: "bare", Paths: []string{"/srv/nowhere"}},
	})
	if err != nil {
		t.Fatalf("externalProtectionStates: %v", err)
	}
	if len(states) != 2 {
		t.Fatalf("states = %d entries, want 2", len(states))
	}
	if states[0].State != AppExternalCovered {
		t.Fatalf("states[0] = %+v, want COVERED", states[0])
	}
	if states[0].PointUID == "" || states[0].TaskUID == "" || states[0].CapturedAt == "" {
		t.Fatalf("COVERED state carries no newest-point facts: %+v", states[0])
	}
	if states[1].State != AppExternalUnprotected {
		t.Fatalf("states[1] = %+v, want UNPROTECTED", states[1])
	}
}

// --- 编排:§6.14 顺序 + 组合落账 -------------------------------------------

// callRecorder is the shared ordered call log the §6.14 order pin reads.
type callRecorder struct {
	mu  sync.Mutex
	log []string
}

func (r *callRecorder) add(event string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.log = append(r.log, event)
}

func (r *callRecorder) has(event string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.log {
		if e == event {
			return true
		}
	}
	return false
}

func (r *callRecorder) indexOf(event string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, e := range r.log {
		if e == event {
			return i
		}
	}
	return -1
}

func (r *callRecorder) events() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.log...)
}

// fakeAppSource 是 AppSource 端口的测试替身:describe/export 词逐字记录
// 进共享 recorder;脚本化的绑定与产物事实供组合断言读取。
type fakeAppSource struct {
	mu       sync.Mutex
	rec      *callRecorder
	binding  AppSourceBinding
	artifact AppBackupArtifact

	describeErr error
	exportErr   error
}

func (f *fakeAppSource) setArtifact(a AppBackupArtifact) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.artifact = a
}

func (f *fakeAppSource) DescribeAppSource(_ context.Context, kind, appUID string) (AppSourceBinding, error) {
	f.rec.add("describe")
	if f.describeErr != nil {
		return AppSourceBinding{}, f.describeErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	b := f.binding
	if b.Kind == "" {
		b.Kind = kind
	}
	if b.AppUID == "" {
		b.AppUID = appUID
	}
	return b, nil
}

func (f *fakeAppSource) ExportAppBackup(_ context.Context, _, _ string) (AppBackupArtifact, error) {
	f.rec.add("export")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.exportErr != nil {
		return AppBackupArtifact{}, f.exportErr
	}
	return f.artifact, nil
}

// recordingEngine 把捕获/读回调用记进共享 recorder(顺序钉读它)。
type recordingEngine struct {
	Engine
	rec *callRecorder
}

func (e recordingEngine) Capture(ctx context.Context, source, tag string) (CaptureFacts, error) {
	e.rec.add("capture")
	return e.Engine.Capture(ctx, source, tag)
}

// recordingSnapEngine 把视图创建记进共享 recorder(§6.14 顺序钉)。内嵌
// 具体类型:装饰器继承完整方法集(含 SnapshotViewRelease 释放扩展——
// 接口内嵌会丢掉它,能力组合门会把视图腿关掉)。
type recordingSnapEngine struct {
	*fakeSnapshotEngine
	rec *callRecorder
}

func (e *recordingSnapEngine) CreateSnapshot(ctx context.Context, spaceUID string) (SnapshotEntry, error) {
	e.rec.add("view-create")
	return e.fakeSnapshotEngine.CreateSnapshot(ctx, spaceUID)
}

// newAppFixture 装一个带快照引擎、视图解析器与应用源端口的完整服务
// (接线顺序纪律:全部 Enable* 先于 RegisterKinds)。inner 是测试断言
// 读的假引擎;engine 是服务看见的(可能带装饰)端口。
func newAppFixture(t *testing.T, inner *fakeEngine, engine Engine, snapEngine SnapshotEngine, resolver CaptureViewResolver, src AppSource) *fixture {
	t.Helper()
	// naslo-mjeb:手动装配的夹具同样默认「引擎披露 == 声明」的接线世界
	// (与 newFixtureWithEngine 同规则;fake 零值仍为不披露)。
	if inner.repoLocation == "" {
		inner.repoLocation = fixtureEngineRepo
	}
	db := testutil.OpenControlClone(t)
	svc, err := NewService(db, engine, Config{PollInterval: time.Hour})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if err := svc.EnableSnapshots(snapEngine); err != nil {
		t.Fatalf("EnableSnapshots: %v", err)
	}
	if err := svc.EnableCaptureViews(resolver); err != nil {
		t.Fatalf("EnableCaptureViews: %v", err)
	}
	if err := svc.EnableAppSources(src); err != nil {
		t.Fatalf("EnableAppSources: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(ctx); err != nil {
		cancel()
		t.Fatalf("runner.Start: %v", err)
	}
	f := &fixture{t: t, db: db, runner: runner, engine: inner, svc: svc, cancel: cancel}
	t.Cleanup(func() {
		runner.Stop(context.Background())
		cancel()
		db.Close()
	})
	return f
}

func (f *fixture) createTaskSource(name, source string) BackupTask {
	f.t.Helper()
	task, err := CreateTask(f.t.Context(), f.db, TaskSpec{
		Name: name, Source: source, Target: "/backup/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		f.t.Fatalf("CreateTask: %v", err)
	}
	return task
}

func (f *fixture) runnerOp(id string) operation.Operation {
	f.t.Helper()
	op, err := f.runner.Get(f.t.Context(), id)
	if err != nil {
		f.t.Fatalf("runner.Get: %v", err)
	}
	return op
}

func appSourceBindingFor(kind string) AppSourceBinding {
	return AppSourceBinding{
		Kind:              kind,
		AppUID:            validAppUID,
		BackendInstanceID: "backend-instance-1",
		BackendVersion:    "v3.2.4",
		SupportedContract: "immich-3.2",
		CredentialRefs:    []AppCredentialRef{{Purpose: "immich/management", Ref: "sec-mgmt"}},
		RawDataSource:     "/srv/library",
		External:          []AppExternalDependency{{Name: "ext", Paths: []string{"/srv/nowhere"}}},
	}
}

func TestAppSourceRunCompositionOrderAndReceipt(t *testing.T) {
	rec := &callRecorder{}
	inner := newFakeEngine()
	engine := recordingEngine{Engine: inner, rec: rec}
	snap := &recordingSnapEngine{fakeSnapshotEngine: newFakeSnapshotEngine(), rec: rec}
	// 原始数据源 /srv/library 绑定在快照空间上:视图腿走 SNAPSHOT_VIEW,
	// 捕获源是视图宿主路径(§8.1 稳定读取视图)。
	resolver := fakeViewResolver{prefix: "/srv/library", space: "sp-1", root: "/views"}
	src := &fakeAppSource{
		rec:      rec,
		binding:  appSourceBindingFor(AppSourceKindImmich),
		artifact: AppBackupArtifact{Ref: "backup.sql.gz", Version: "v3.2.4", Receipt: `{"filename":"backup.sql.gz","filesize":10}`},
	}
	f := newAppFixture(t, inner, engine, snap, resolver, src)

	word, err := AppSourceWord(AppSourceKindImmich, validAppUID)
	if err != nil {
		t.Fatalf("AppSourceWord: %v", err)
	}
	task := f.createTaskSource("photos", word)
	runKey := NewManualRunKey(task.UID)
	op := f.admitRunFor(task, runKey, "")
	f.waitTerminal(op.ID)
	if got := f.runnerOp(op.ID); got.State != operation.StateSucceeded {
		t.Fatalf("run landed %s (%s)", got.State, got.ErrorMessage)
	}

	// §6.14 顺序钉:describe → export(停写/导出)→ view create(一致
	// 读视图)→ capture(原始数据)——顺序错了不成恢复点。
	describeAt, exportAt := rec.indexOf("describe"), rec.indexOf("export")
	viewAt, captureAt := rec.indexOf("view-create"), rec.indexOf("capture")
	if describeAt < 0 || exportAt < 0 || viewAt < 0 || captureAt < 0 {
		t.Fatalf("missing events in %v", rec.events())
	}
	if !(describeAt < exportAt && exportAt < viewAt && viewAt < captureAt) {
		t.Fatalf("§6.14 order violated: %v", rec.events())
	}
	// 捕获源是视图宿主路径(§8.1 稳定读取视图),不是应用词、不是活路径。
	sources := inner.captureSourceLog()
	if len(sources) != 1 || !strings.HasPrefix(sources[0], "/views") {
		t.Fatalf("capture sources = %v, want the view host path", sources)
	}

	// 组合落账:receipt 的 app 块携带产物引用/版本相互匹配/密封凭据引用/
	// 原始数据源/external 既有保护状态。
	point := f.requirePoint(runKey)
	comp, err := AppCompositionOf(point.ReceiptJSON)
	if err != nil || comp == nil {
		t.Fatalf("AppCompositionOf(point receipt) = (%v,%v)", comp, err)
	}
	if comp.Kind != AppSourceKindImmich || comp.AppUID != validAppUID {
		t.Fatalf("composition identity = (%q,%q)", comp.Kind, comp.AppUID)
	}
	if comp.ArtifactVersion != "v3.2.4" || comp.RecordedVersion != "v3.2.4" {
		t.Fatalf("composition versions = (%q,%q), want matched", comp.ArtifactVersion, comp.RecordedVersion)
	}
	if comp.RawDataSource != "/srv/library" {
		t.Fatalf("composition raw data source = %q", comp.RawDataSource)
	}
	if len(comp.Credentials) != 1 || comp.Credentials[0].Ref != "sec-mgmt" {
		t.Fatalf("composition credentials = %+v", comp.Credentials)
	}
	if len(comp.External) != 1 || comp.External[0].State != AppExternalUnprotected {
		t.Fatalf("composition external states = %+v, want the UNPROTECTED word", comp.External)
	}
	// 产物引用逐字入文档。
	if !strings.Contains(string(comp.Artifact), `"filename":"backup.sql.gz"`) {
		t.Fatalf("composition artifact doc = %s", comp.Artifact)
	}
}

func TestAppSourceRunVersionMismatchRefusesBeforeStorage(t *testing.T) {
	rec := &callRecorder{}
	inner := newFakeEngine()
	engine := recordingEngine{Engine: inner, rec: rec}
	snap := &recordingSnapEngine{fakeSnapshotEngine: newFakeSnapshotEngine(), rec: rec}
	resolver := fakeViewResolver{prefix: "/srv/library", space: "sp-1", root: "/views"}
	src := &fakeAppSource{
		rec:      rec,
		binding:  appSourceBindingFor(AppSourceKindImmich),
		artifact: AppBackupArtifact{Ref: "backup.sql.gz", Version: "v3.3.0"}, // 与绑定记录版本不匹配
	}
	f := newAppFixture(t, inner, engine, snap, resolver, src)

	word, err := AppSourceWord(AppSourceKindImmich, validAppUID)
	if err != nil {
		t.Fatalf("AppSourceWord: %v", err)
	}
	task := f.createTaskSource("photos", word)
	runKey := NewManualRunKey(task.UID)
	op := f.admitRunFor(task, runKey, "")
	f.waitTerminal(op.ID)
	got := f.runnerOp(op.ID)
	if got.State != operation.StateFailed {
		t.Fatalf("mismatched-version run landed %s, want failed (%s)", got.State, got.ErrorMessage)
	}
	if !strings.Contains(got.ErrorMessage, appVersionMismatchWord) {
		t.Fatalf("failure message lacks the version-mismatch word: %s", got.ErrorMessage)
	}
	// 确定性失败:导出已发生,但视图/捕获从未开始(先证伪组合再触存储);
	// 账本零行(顺序错了不成恢复点)。
	f.requireNoPoint(runKey)
	if rec.has("view-create") || rec.has("capture") {
		t.Fatalf("storage touched after version mismatch: %v", rec.events())
	}
}

func TestAppSourceRunNotWiredRefusal(t *testing.T) {
	// 端口缺席的装配:应用任务运行 typed 拒绝(诚实缺席,不伪造组合)。
	f := newFixture(t)
	word, err := AppSourceWord(AppSourceKindJellyfin, validAppUID)
	if err != nil {
		t.Fatalf("AppSourceWord: %v", err)
	}
	task := f.createTaskSource("media", word)
	runKey := NewManualRunKey(task.UID)
	op := f.admitRunFor(task, runKey, "")
	f.waitTerminal(op.ID)
	got := f.runnerOp(op.ID)
	if got.State != operation.StateFailed {
		t.Fatalf("unwired run landed %s, want failed", got.State)
	}
	if !strings.Contains(got.ErrorMessage, ReasonAppSourceNotWired) {
		t.Fatalf("failure message lacks %s: %s", ReasonAppSourceNotWired, got.ErrorMessage)
	}
	f.requireNoPoint(runKey)
}

// TestAppSourceLegErrorAfterViewReleaseReleasesExactlyOnce (naslo-6loh
// 回归钉):视图腿激活的运行里,捕获成功后释放腿已把临时视图释放
// (ReleaseSnapshot 恰一次);isApp 组合腿的错误路径
// (composeAppComposition 拒绝)不得对已释放的快照名二次 ReleaseSnapshot
// ——二次调用对引擎是多余的一次调用,并把「已证实缺席」的世界谎报成
// 「残留」(releaseLeasedView 折出的 residual note)。组合腿确定性注入:
// 绑定的凭据引用缺 ref,组合文档 validate 门拒绝。
func TestAppSourceLegErrorAfterViewReleaseReleasesExactlyOnce(t *testing.T) {
	rec := &callRecorder{}
	inner := newFakeEngine()
	engine := recordingEngine{Engine: inner, rec: rec}
	snap := &recordingSnapEngine{fakeSnapshotEngine: newFakeSnapshotEngine(), rec: rec}
	resolver := fakeViewResolver{prefix: "/srv/library", space: "sp-1", root: "/views"}
	binding := appSourceBindingFor(AppSourceKindImmich)
	binding.CredentialRefs = []AppCredentialRef{{Purpose: "immich/management", Ref: ""}}
	src := &fakeAppSource{
		rec:      rec,
		binding:  binding,
		artifact: AppBackupArtifact{Ref: "backup.sql.gz", Version: "v3.2.4", Receipt: `{"filename":"backup.sql.gz","filesize":10}`},
	}
	f := newAppFixture(t, inner, engine, snap, resolver, src)

	word, err := AppSourceWord(AppSourceKindImmich, validAppUID)
	if err != nil {
		t.Fatalf("AppSourceWord: %v", err)
	}
	task := f.createTaskSource("photos", word)
	runKey := NewManualRunKey(task.UID)
	op := f.admitRunFor(task, runKey, "")
	f.waitTerminal(op.ID)
	got := f.runnerOp(op.ID)
	if got.State != operation.StateFailed {
		t.Fatalf("run landed %s, want failed (composition refusal): %s", got.State, got.ErrorMessage)
	}
	if !strings.Contains(got.ErrorMessage, "app composition") {
		t.Fatalf("failure is not the composition leg: %s", got.ErrorMessage)
	}
	f.requireNoPoint(runKey)
	// 视图腿确实激活(否则本钉测测的是活路径腿)。
	if !rec.has("view-create") {
		t.Fatalf("view leg did not activate: %v", rec.events())
	}
	// 释放恰好一次:错误路径不再对已释放的视图二次释放。
	if len(snap.releaseLog) != 1 {
		t.Fatalf("ReleaseSnapshot calls = %d (%v), want exactly one", len(snap.releaseLog), snap.releaseLog)
	}
}

func TestAppSourceAdoptLegRefusal(t *testing.T) {
	// 引擎侧产物在场但账本无行(被打断的运行):应用任务拒绝采纳——
	// 组合顺序不可证明,绝不伪造「先导出后捕获」的事实。
	rec := &callRecorder{}
	inner := newFakeEngine()
	engine := recordingEngine{Engine: inner, rec: rec}
	snap := &recordingSnapEngine{fakeSnapshotEngine: newFakeSnapshotEngine(), rec: rec}
	resolver := fakeViewResolver{prefix: "/srv/library", space: "sp-1", root: "/views"}
	src := &fakeAppSource{
		rec:      rec,
		binding:  appSourceBindingFor(AppSourceKindImmich),
		artifact: AppBackupArtifact{Ref: "backup.sql.gz", Version: "v3.2.4"},
	}
	f := newAppFixture(t, inner, engine, snap, resolver, src)

	word, err := AppSourceWord(AppSourceKindImmich, validAppUID)
	if err != nil {
		t.Fatalf("AppSourceWord: %v", err)
	}
	task := f.createTaskSource("photos", word)
	runKey := NewManualRunKey(task.UID)
	tag := TagFor(PointUIDFor(runKey))
	inner.seedArtifact(tag, "adopted-id")

	op := f.admitRunFor(task, runKey, "")
	f.waitTerminal(op.ID)
	got := f.runnerOp(op.ID)
	if got.State != operation.StateFailed {
		t.Fatalf("adopt run landed %s, want failed (%s)", got.State, got.ErrorMessage)
	}
	if !strings.Contains(got.ErrorMessage, ReasonAppAdoptOrderUnprovable) {
		t.Fatalf("failure message lacks %s: %s", ReasonAppAdoptOrderUnprovable, got.ErrorMessage)
	}
	f.requireNoPoint(runKey)
	// 拒绝采纳 = 不做导出不做捕获(组合顺序无法证明,一个动词都不补)。
	if rec.has("export") || rec.has("capture") {
		t.Fatalf("adopt refusal touched the app source: %v", rec.events())
	}
}

func TestAppSourceRunResumeAfterFixedVersion(t *testing.T) {
	// 版本不匹配的失败运行之后(账本零行),修复产物版本 → 新 runKey 的
	// 干净重跑收敛为完整组合(确定性失败不残留半组合;同 runKey 的重复
	// 准入是幂等重放,重放的是已录失败——收敛路径是新 run 的完整编排)。
	rec := &callRecorder{}
	inner := newFakeEngine()
	engine := recordingEngine{Engine: inner, rec: rec}
	snap := &recordingSnapEngine{fakeSnapshotEngine: newFakeSnapshotEngine(), rec: rec}
	resolver := fakeViewResolver{prefix: "/srv/library", space: "sp-1", root: "/views"}
	src := &fakeAppSource{
		rec:      rec,
		binding:  appSourceBindingFor(AppSourceKindImmich),
		artifact: AppBackupArtifact{Ref: "backup.sql.gz", Version: "v3.3.0"},
	}
	f := newAppFixture(t, inner, engine, snap, resolver, src)

	word, err := AppSourceWord(AppSourceKindImmich, validAppUID)
	if err != nil {
		t.Fatalf("AppSourceWord: %v", err)
	}
	task := f.createTaskSource("photos", word)
	runKey := NewManualRunKey(task.UID)
	op := f.admitRunFor(task, runKey, "")
	f.waitTerminal(op.ID)
	if got := f.runnerOp(op.ID); got.State != operation.StateFailed {
		t.Fatalf("first run landed %s, want failed", got.State)
	}
	f.requireNoPoint(runKey)
	// 「修复」:产物版本对齐绑定版本,新 runKey 完整重跑。
	src.setArtifact(AppBackupArtifact{Ref: "backup.sql.gz", Version: "v3.2.4", Receipt: `{"filename":"backup.sql.gz"}`})
	runKey2 := NewManualRunKey(task.UID)
	op2 := f.admitRunFor(task, runKey2, "")
	f.waitTerminal(op2.ID)
	if got := f.runnerOp(op2.ID); got.State != operation.StateSucceeded {
		t.Fatalf("re-run landed %s (%s)", got.State, got.ErrorMessage)
	}
	point := f.requirePoint(runKey2)
	comp, err := AppCompositionOf(point.ReceiptJSON)
	if err != nil || comp == nil || comp.ArtifactVersion != "v3.2.4" {
		t.Fatalf("re-run composition = (%+v,%v)", comp, err)
	}
	// 第一轮(失败)没有留下任何账本行,引擎只有成功那一轮的一次捕获。
	f.requireNoPoint(runKey)
	if sources := inner.captureSourceLog(); len(sources) != 1 {
		t.Fatalf("capture count = %d, want exactly the successful re-run's capture", len(sources))
	}
}

// --- 恢复方向:组合披露与 app 腿能力词 -------------------------------------

func TestRestorePreviewAppComposition(t *testing.T) {
	f := newFixture(t)
	word, err := AppSourceWord(AppSourceKindImmich, validAppUID)
	if err != nil {
		t.Fatalf("AppSourceWord: %v", err)
	}
	appTask := f.createTaskSource("photos", word)
	pathTask := f.createTask("pathy", `{}`, `{}`)

	// 应用点:组合 receipt(恢复方向披露的输入)。
	comp := &AppComposition{
		Kind:            AppSourceKindImmich,
		AppUID:          validAppUID,
		ArtifactVersion: "v3.2.4",
		RecordedVersion: "v3.2.4",
		RawDataSource:   "/srv/library",
	}
	receipt, err := composeReceipt(CaptureFacts{SnapshotID: "abc"}, CaptureConsistency{Source: ConsistencySourceSnapshotView}, comp)
	if err != nil {
		t.Fatalf("composeReceipt: %v", err)
	}
	appPoint := f.seedRestorablePoint(appTask, appTask.UID+"@manual-a")
	if err := f.db.Mutate(f.t.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(f.t.Context(),
			`UPDATE recovery_points SET receipt_json = ? WHERE uid = ?`, receipt, appPoint.UID)
		return err
	}); err != nil {
		t.Fatalf("seed app receipt: %v", err)
	}
	pathPoint := f.seedRestorablePoint(pathTask, pathTask.UID+"@manual-b")

	// 应用点预览:组合披露 + app 腿能力词(immich 事实面无 restore 动词
	// ——诚实缺席)。
	preview, err := f.svc.PreviewRestore(f.t.Context(), appPoint.UID, f.placement("restore-target"), nil)
	if err != nil {
		t.Fatalf("PreviewRestore(app point): %v", err)
	}
	if preview.App == nil || preview.App.Kind != AppSourceKindImmich || preview.App.ArtifactVersion != "v3.2.4" {
		t.Fatalf("app preview composition = %+v", preview.App)
	}
	if preview.AppRestore == nil || preview.AppRestore.Available {
		t.Fatalf("app restore availability = %+v, want unavailable", preview.AppRestore)
	}
	if preview.AppRestore.Reason != ReasonAppRestoreImmichFactAbsent {
		t.Fatalf("app restore reason = %q, want %s", preview.AppRestore.Reason, ReasonAppRestoreImmichFactAbsent)
	}
	// 路径点预览:组合缺席(省略),恢复词缺席。
	pathPreview, err := f.svc.PreviewRestore(f.t.Context(), pathPoint.UID, f.placement("restore-target-2"), nil)
	if err != nil {
		t.Fatalf("PreviewRestore(path point): %v", err)
	}
	if pathPreview.App != nil || pathPreview.AppRestore != nil {
		t.Fatalf("path preview carries app facts: %+v / %+v", pathPreview.App, pathPreview.AppRestore)
	}
	// jellyfin 的能力词:上游 restore 事实在场,编排还原不在本面。
	avail, reason, err := AppRestoreStatus(AppSourceKindJellyfin)
	if err != nil || avail || reason != ReasonAppRestoreJellyfinNotOrchestrated {
		t.Fatalf("AppRestoreStatus(jellyfin) = (%v,%q,%v)", avail, reason, err)
	}
	// immich 的能力词:事实面连 restore 动词都没有(矩阵 #17 是 psql 原语)。
	avail, reason, err = AppRestoreStatus(AppSourceKindImmich)
	if err != nil || avail || reason != ReasonAppRestoreImmichFactAbsent {
		t.Fatalf("AppRestoreStatus(immich) = (%v,%q,%v)", avail, reason, err)
	}
	if _, _, err := AppRestoreStatus("plex"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("AppRestoreStatus(plex): %v, want SCHEMA_INVALID", err)
	}
}

func TestAppSourceLegOneEarlyExitBeforePortCheck(t *testing.T) {
	// leg-one(账本已有锚定点)先于端口缺席检查:已验收的应用恢复点重放
	// 零重做,只读账本——端口后来缺席不翻转已落账的事实。
	f := newFixture(t)
	word, err := AppSourceWord(AppSourceKindImmich, validAppUID)
	if err != nil {
		t.Fatalf("AppSourceWord: %v", err)
	}
	task := f.createTaskSource("photos", word)
	comp := &AppComposition{
		Kind:            AppSourceKindImmich,
		AppUID:          validAppUID,
		ArtifactVersion: "v3.2.4",
		RecordedVersion: "v3.2.4",
		RawDataSource:   "/srv/library",
	}
	receipt, err := composeReceipt(CaptureFacts{SnapshotID: "abc"}, CaptureConsistency{Source: ConsistencySourceAdopted}, comp)
	if err != nil {
		t.Fatalf("composeReceipt: %v", err)
	}
	runKey := NewManualRunKey(task.UID)
	tag := TagFor(PointUIDFor(runKey))
	anchoredID := fmt.Sprintf("%064d", 42)
	f.engine.seedArtifact(tag, anchoredID)
	point, err := RecordAccepted(f.t.Context(), f.db, AcceptedPoint{
		TaskUID:        task.UID,
		RunKey:         runKey,
		SnapshotID:     anchoredID,
		ManifestDigest: f.engine.fakeDigest(tag, anchoredID),
		ReceiptJSON:    receipt,
		CapturedAt:     time.Now(),
	})
	if err != nil {
		t.Fatalf("RecordAccepted: %v", err)
	}
	// 端口缺席(newFixture 未接线):重放必须走账本早退,落成功。
	op := f.admitRunFor(task, runKey, "")
	f.waitTerminal(op.ID)
	got := f.runnerOp(op.ID)
	if got.State != operation.StateSucceeded {
		t.Fatalf("leg-one replay landed %s (%s)", got.State, got.ErrorMessage)
	}
	if _, found, err := PointByRunKey(f.t.Context(), f.db, runKey); err != nil || !found || point.SnapshotID != anchoredID {
		t.Fatalf("leg-one replay disturbed the ledger row (found=%v err=%v)", found, err)
	}
}
