package protection

// versions_test.go — 统一文件历史读面钉测(naslo-dpt.2):入口门两来源
// 诚实缺席词(engine 缺席 = SNAPSHOT_ENGINE_NOT_WIRED;无任务/无点/无
// 覆盖各答其词)、快照腿能力探测三态(支持/引擎词逐字/探测失败不折叠
// 成不支持)、备份腿成员资格只来自锚定读回(缺席捕获零条目是诚实)、
// 轴词/漂移词的披露性非条目(REMOVED/DAMAGED/ANCHOR_DRIFT 不虚构版本)、
// examined 预算截断披露、来源标注与排序、in-place 准入(原位置目标由域
// 派生、拒绝手选;恢复到原位置在路径缺席时走通、占用时 typed
// RESTORE_CONFLICT 绝不覆盖;显式目标对源/仓库的隔离门原样;inPlace
// 计划键的伪造门槛;遗留 rst- 键逐字节兼容)。
//
// 引擎场景注入与 fixture_test.go/snapshot_test.go 同姿势(fake 引擎复
// 用,不另立第二套)。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// newVersionsFixture 是 newFixture 加可选快照引擎(两引擎同域服务,聚合
// 面的真形状)。EnableSnapshots 必须先于 RegisterKinds(域接线纪律),
// 因此不能复用 newFixture 的注册顺序,手动按序构造。
func newVersionsFixture(t *testing.T, snapEngine SnapshotEngine) *fixture {
	t.Helper()
	db := testutil.OpenControlClone(t)
	engine := newFakeEngine()
	// naslo-mjeb:手动装配的夹具同样默认「引擎披露 == 声明」的接线世界
	// (与 newFixtureWithEngine 同规则;fake 零值仍为不披露)。
	engine.repoLocation = fixtureEngineRepo
	svc, err := NewService(db, engine, Config{PollInterval: time.Hour})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if snapEngine != nil {
		if err := svc.EnableSnapshots(snapEngine); err != nil {
			t.Fatalf("EnableSnapshots: %v", err)
		}
	}
	rootDir := t.TempDir()
	if err := svc.EnableRestoreRoots(fakeRestoreRoots{fixtureRootID: rootDir}); err != nil {
		t.Fatalf("EnableRestoreRoots: %v", err)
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
	f := &fixture{t: t, db: db, runner: runner, engine: engine, svc: svc, cancel: cancel, rootDir: rootDir}
	t.Cleanup(func() {
		runner.Stop(context.Background())
		cancel()
		db.Close()
	})
	return f
}

// versionsTask admits a task over a custom capture root.
func versionsTask(t *testing.T, f *fixture, source string) BackupTask {
	t.Helper()
	task, err := CreateTask(f.t.Context(), f.db, TaskSpec{
		Name: "versions", Source: source, Target: "/backup/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	return task
}

// seedVersionsPoint seeds a ledger row whose anchored manifest lives under
// the task's capture root, returning the row.
func seedVersionsPoint(t *testing.T, f *fixture, task BackupTask, runKey string, capturedAt time.Time, items []ManifestItem) RecoveryPoint {
	t.Helper()
	tag := TagFor(PointUIDFor(runKey))
	id := f.engine.seedIDFor(runKey)
	f.engine.seedArtifact(tag, id)
	digest := f.engine.registerManifest(tag, id, task.Source, items)
	point, err := RecordAccepted(f.t.Context(), f.db, AcceptedPoint{
		TaskUID:        task.UID,
		RunKey:         runKey,
		SnapshotID:     id,
		ManifestRoot:   task.Source,
		ManifestDigest: digest,
		ReceiptJSON:    `{"snapshotId":"` + id + `"}`,
		CapturedAt:     capturedAt,
	})
	if err != nil {
		t.Fatalf("seedVersionsPoint: %v", err)
	}
	return point
}

func TestVersionSourcesEntryGate(t *testing.T) {
	// 无引擎 + 无任务:两来源全缺席,各答其词(§6.3 无历史提供者)。
	f := newVersionsFixture(t, nil)
	sources, err := f.svc.VersionSources(t.Context(), nil)
	if err != nil {
		t.Fatalf("VersionSources: %v", err)
	}
	if sources[0].Source != VersionSourceSnapshot || sources[0].Available || sources[0].Reason != ReasonSnapshotNoEngine {
		t.Fatalf("snapshot 缺席词漂移: %+v", sources[0])
	}
	if sources[1].Source != VersionSourceBackup || sources[1].Available || sources[1].Reason != ReasonVersionNoBackupTasks {
		t.Fatalf("backup 缺席词漂移: %+v", sources[1])
	}

	// 有任务无点:NO_BACKUP_HISTORY。
	task := versionsTask(t, f, "/srv/data")
	sources, err = f.svc.VersionSources(t.Context(), nil)
	if err != nil {
		t.Fatalf("VersionSources: %v", err)
	}
	if sources[1].Reason != ReasonVersionNoBackupHistory {
		t.Fatalf("无点缺席词漂移: %+v", sources[1])
	}

	// 有点:backup available;快照腿仍诚实禁用。
	seedVersionsPoint(t, f, task, task.UID+"@manual-r1", time.Now(),
		[]ManifestItem{{RelativePath: "a.txt", Type: "file", Size: 6}})
	sources, err = f.svc.VersionSources(t.Context(), nil)
	if err != nil {
		t.Fatalf("VersionSources: %v", err)
	}
	if !sources[1].Available || sources[1].Reason != "" {
		t.Fatalf("backup 可用形态漂移: %+v", sources[1])
	}
	if sources[0].Reason != ReasonSnapshotNoEngine {
		t.Fatalf("快照腿缺席词漂移: %+v", sources[0])
	}
}

func TestVersionSourcesSnapshotProbeTriState(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.support["spc-unsupported"] = SnapshotSupport{Supported: false, Reason: "BACKEND_NO_SNAPSHOT_SUPPORT"}
	eng.probeErr["spc-broken"] = errors.New("backend unreachable")

	// 支持的空间:available。
	f := newVersionsFixture(t, eng)
	sources, err := f.svc.VersionSources(t.Context(), []string{"spc-ok"})
	if err != nil {
		t.Fatalf("VersionSources: %v", err)
	}
	if !sources[0].Available {
		t.Fatalf("支持空间必须 available: %+v", sources[0])
	}

	// 全空间不支持:引擎 reason 逐字。
	sources, err = f.svc.VersionSources(t.Context(), []string{"spc-unsupported"})
	if err != nil {
		t.Fatalf("VersionSources: %v", err)
	}
	if sources[0].Available || sources[0].Reason != "BACKEND_NO_SNAPSHOT_SUPPORT" {
		t.Fatalf("引擎禁用词未逐字: %+v", sources[0])
	}

	// 探测机制失败:不折叠成不支持(不可观察 ≠ 不支持)。
	sources, err = f.svc.VersionSources(t.Context(), []string{"spc-broken"})
	if err != nil {
		t.Fatalf("VersionSources: %v", err)
	}
	if sources[0].Available || sources[0].Reason != ReasonVersionSnapshotProbeFailed {
		t.Fatalf("探测失败词漂移: %+v", sources[0])
	}

	// 引擎在册但无空间:OBJECT_OUTSIDE_SPACES 形状的入口缺席。
	sources, err = f.svc.VersionSources(t.Context(), nil)
	if err != nil {
		t.Fatalf("VersionSources: %v", err)
	}
	if sources[0].Available || sources[0].Reason != ReasonVersionNoSnapshotSpace {
		t.Fatalf("无空间缺席词漂移: %+v", sources[0])
	}
}

func TestObjectVersionsBackupLeg(t *testing.T) {
	f := newVersionsFixture(t, nil)
	task := versionsTask(t, f, "/srv/data")
	old := seedVersionsPoint(t, f, task, task.UID+"@manual-r1", time.Now().Add(-time.Hour),
		[]ManifestItem{
			{RelativePath: "photos/a.txt", Type: "file", Size: 6},
			{RelativePath: "photos", Type: "dir", Size: 0},
		})
	newest := seedVersionsPoint(t, f, task, task.UID+"@manual-r2", time.Now(),
		[]ManifestItem{ // 该捕获没有 photos/a.txt(对象当时不存在——诚实缺席)
			{RelativePath: "other.txt", Type: "file", Size: 2},
		})

	agg, err := f.svc.ObjectVersions(t.Context(), "/srv/data/photos/a.txt", "", "")
	if err != nil {
		t.Fatalf("ObjectVersions: %v", err)
	}
	if !agg.Sources[1].Available {
		t.Fatalf("backup 来源必须 available: %+v", agg.Sources[1])
	}
	if len(agg.Versions) != 1 {
		t.Fatalf("versions = %d, want 1 (缺席捕获零条目): %+v", len(agg.Versions), agg.Versions)
	}
	v := agg.Versions[0]
	if v.Source != VersionSourceBackup || v.Name != old.UID || v.ItemType != "file" || v.Size != 6 {
		t.Fatalf("版本条目漂移: %+v", v)
	}
	if v.Accessibility != VersionAccessRestorable || v.TaskUID != task.UID || v.TaskName != "versions" {
		t.Fatalf("备份标注漂移: %+v", v)
	}
	if v.SnapshotID != newest.SnapshotID && v.SnapshotID != old.SnapshotID {
		t.Fatalf("引擎 id 标注漂移: %+v", v)
	}
	if v.Time == "" {
		t.Fatal("捕获时刻缺席不可发生(账本必有)")
	}

	// 目录对象:dir 节点条目。
	agg, err = f.svc.ObjectVersions(t.Context(), "/srv/data/photos", "", "")
	if err != nil {
		t.Fatalf("ObjectVersions(dir): %v", err)
	}
	if len(agg.Versions) != 1 || agg.Versions[0].ItemType != "dir" {
		t.Fatalf("dir 条目漂移: %+v", agg.Versions)
	}

	// 无覆盖任务:NO_BACKup_COVERAGE(词)。
	agg, err = f.svc.ObjectVersions(t.Context(), "/elsewhere/x.txt", "", "")
	if err != nil {
		t.Fatalf("ObjectVersions: %v", err)
	}
	if agg.Sources[1].Available || agg.Sources[1].Reason != ReasonVersionNoBackupCoverage {
		t.Fatalf("无覆盖缺席词漂移: %+v", agg.Sources[1])
	}
	if len(agg.Versions) != 0 {
		t.Fatalf("无覆盖不得有条目: %+v", agg.Versions)
	}
}

func TestObjectVersionsSnapshotLeg(t *testing.T) {
	eng := newFakeSnapshotEngine()
	f := newVersionsFixture(t, eng)
	eng.seedSnapshot("spc-1", "snap-old", map[string]string{"photos/a.txt": "hello!"})
	eng.seedSnapshot("spc-1", "snap-new", map[string]string{"photos/b.txt": "xyz"})
	// snap-old 时间更早(种子序即创建序)。
	eng.mu.Lock()
	eng.snapshots["spc-1"][0].CreatedAt = time.Now().Add(-time.Hour)
	eng.mu.Unlock()

	// 引擎在册、空间缺席:OBJECT_OUTSIDE_SPACES,零快照条目。
	agg, err := f.svc.ObjectVersions(t.Context(), "/srv/data/photos/a.txt", "", "")
	if err != nil {
		t.Fatalf("ObjectVersions: %v", err)
	}
	if agg.Sources[0].Available || agg.Sources[0].Reason != ReasonVersionNoSnapshotSpace {
		t.Fatalf("无空间缺席词漂移: %+v", agg.Sources[0])
	}

	// 空间在场:含该对象的快照一条;不含的快照诚实缺席。
	agg, err = f.svc.ObjectVersions(t.Context(), "/srv/data/photos/a.txt", "spc-1", "photos/a.txt")
	if err != nil {
		t.Fatalf("ObjectVersions: %v", err)
	}
	if !agg.Sources[0].Available {
		t.Fatalf("快照来源必须 available: %+v", agg.Sources[0])
	}
	if len(agg.Versions) != 1 || agg.Versions[0].Source != VersionSourceSnapshot ||
		agg.Versions[0].Name != "snap-old" || agg.Versions[0].ItemType != "file" || agg.Versions[0].Size != 6 {
		t.Fatalf("快照条目漂移: %+v", agg.Versions)
	}
	if agg.Versions[0].Accessibility != VersionAccessRestorable {
		t.Fatalf("快照条目可访问性漂移: %+v", agg.Versions[0])
	}

	// 双来源聚合:快照 + 备份同表,来源词区分,时间降序。
	task := versionsTask(t, f, "/srv/data")
	seedVersionsPoint(t, f, task, task.UID+"@manual-r1", time.Now(),
		[]ManifestItem{{RelativePath: "photos/a.txt", Type: "file", Size: 6}})
	agg, err = f.svc.ObjectVersions(t.Context(), "/srv/data/photos/a.txt", "spc-1", "photos/a.txt")
	if err != nil {
		t.Fatalf("ObjectVersions: %v", err)
	}
	if len(agg.Versions) != 2 {
		t.Fatalf("聚合条目 = %d, want 2: %+v", len(agg.Versions), agg.Versions)
	}
	if agg.Versions[0].Time < agg.Versions[1].Time {
		t.Fatalf("版本表必须时间降序: %+v", agg.Versions)
	}

	// 后端未报告时刻的快照排最后(事实缺席不冒充新)。
	eng.seedSnapshot("spc-1", "snap-nd", map[string]string{"photos/a.txt": "hello!"})
	eng.mu.Lock()
	eng.snapshots["spc-1"][2].CreatedAt = time.Time{}
	eng.mu.Unlock()
	agg, err = f.svc.ObjectVersions(t.Context(), "/srv/data/photos/a.txt", "spc-1", "photos/a.txt")
	if err != nil {
		t.Fatalf("ObjectVersions: %v", err)
	}
	if len(agg.Versions) != 3 {
		t.Fatalf("快照条目 = %d, want 3: %+v", len(agg.Versions), agg.Versions)
	}
	if agg.Versions[len(agg.Versions)-1].Name != "snap-nd" || agg.Versions[len(agg.Versions)-1].Time != "" {
		t.Fatalf("未报告时刻必须殿后: %+v", agg.Versions)
	}
}

func TestObjectVersionsNotesDiscloseNonEntries(t *testing.T) {
	f := newVersionsFixture(t, nil)
	task := versionsTask(t, f, "/srv/data")
	items := []ManifestItem{{RelativePath: "a.txt", Type: "file", Size: 6}}
	removed := seedVersionsPoint(t, f, task, task.UID+"@manual-r1", time.Now().Add(-2*time.Hour), items)
	damaged := seedVersionsPoint(t, f, task, task.UID+"@manual-r2", time.Now().Add(-time.Hour), items)
	healthy := seedVersionsPoint(t, f, task, task.UID+"@manual-r3", time.Now(), items)

	// REMOVED(清理事实):不产条目,轴词披露。
	if _, err := MarkRemoved(t.Context(), f.db, task.UID, []string{removed.SnapshotID}); err != nil {
		t.Fatalf("MarkRemoved: %v", err)
	}
	// DAMAGED(完整性轴):不产条目,轴词披露。
	if _, err := MarkIntegrity(t.Context(), f.db, task.UID, damaged.SnapshotID, PointIntegrityDamaged); err != nil {
		t.Fatalf("MarkIntegrity: %v", err)
	}
	// ANCHOR_DRIFT(读回完成但推翻锚):不产条目,漂移词披露。
	drifted := seedVersionsPoint(t, f, task, task.UID+"@manual-r4", time.Now().Add(-time.Hour), items)
	f.engine.swapManifest(drifted.Tag, drifted.SnapshotID,
		[]ManifestItem{{RelativePath: "a.txt", Type: "file", Size: 999}})

	agg, err := f.svc.ObjectVersions(t.Context(), "/srv/data/a.txt", "", "")
	if err != nil {
		t.Fatalf("ObjectVersions: %v", err)
	}
	if len(agg.Versions) != 1 || agg.Versions[0].Name != healthy.UID {
		t.Fatalf("只有活点可成条目: %+v", agg.Versions)
	}
	byRef := map[string]string{}
	for _, n := range agg.Notes {
		byRef[n.Ref] = n.Reason
	}
	if byRef[removed.UID] != VersionNotePointRemoved ||
		byRef[damaged.UID] != VersionNotePointDamaged ||
		byRef[drifted.UID] != VersionNoteAnchorDrift {
		t.Fatalf("披露词漂移: %+v", byRef)
	}
	if len(byRef) != 3 {
		t.Fatalf("披露必须逐点在册(不静默): %d", len(byRef))
	}
}

func TestObjectVersionsTruncationDisclosed(t *testing.T) {
	f := newVersionsFixture(t, nil)
	task := versionsTask(t, f, "/srv/data")
	for i := 0; i <= MaxVersionPoints; i++ { // MaxVersionPoints+1 个点:预算必触
		seedVersionsPoint(t, f, task, fmt.Sprintf("%s@manual-%04d", task.UID, i),
			time.Now().Add(time.Duration(i)*time.Minute),
			[]ManifestItem{{RelativePath: "a.txt", Type: "file", Size: 6}})
	}
	agg, err := f.svc.ObjectVersions(t.Context(), "/srv/data/a.txt", "", "")
	if err != nil {
		t.Fatalf("ObjectVersions: %v", err)
	}
	if !agg.Truncated {
		t.Fatal("预算截断必须披露(绝不静默截断)")
	}
	if len(agg.Versions) != MaxVersionPoints {
		t.Fatalf("examined 条目 = %d, want %d", len(agg.Versions), MaxVersionPoints)
	}
}

func TestObjectVersionsPathGrammar(t *testing.T) {
	f := newVersionsFixture(t, nil)
	for _, path := range []string{"", "relative/path", "/", strings.Repeat("x", 4097)} {
		if _, err := f.svc.ObjectVersions(t.Context(), path, "", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("path %q must be a typed refusal, got %v", path, err)
		}
	}
	// relInSpace 无空间时拒绝(寻址二元组不可拆半)。
	if _, err := f.svc.ObjectVersions(t.Context(), "/srv/data/a.txt", "", "a.txt"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("无空间的 relInSpace must refuse, got %v", err)
	}
}

// --- in-place admission (原位置恢复,naslo-dpt.2 §6.3) ---------------------

func TestRestoreOriginalLocation(t *testing.T) {
	f := newFixture(t)
	// 捕获根在 fixture Storage root 之下(对象寻址 = (rootId, rel) 一致)。
	source := filepath.Join(f.rootDir, "data")
	task := versionsTask(t, f, source)
	point := seedVersionsPoint(t, f, task, task.UID+"@manual-r1", time.Now(),
		[]ManifestItem{
			{RelativePath: "a.txt", Type: "file", Size: 6},
			{RelativePath: "sub/b.txt", Type: "file", Size: 5},
		})
	// 原位置(= 捕获根本身)现在是空的:文件已被删,恢复回原位。
	object := f.placement("data/a.txt")

	preview, err := f.svc.PreviewRestoreObject(t.Context(), point.UID, object, RestorePlacement{}, true)
	if err != nil {
		t.Fatalf("PreviewRestoreObject: %v", err)
	}
	if preview.Target != source || len(preview.Include) != 1 || preview.Include[0] != "a.txt" {
		t.Fatalf("原位置目标必须由域派生: %+v", preview)
	}

	preview, op, err := f.svc.SubmitRestoreObject(t.Context(), "usr-gzhd-restore", point.UID, object, RestorePlacement{}, true)
	if err != nil {
		t.Fatalf("SubmitRestoreObject: %v", err)
	}
	if op.Danger != operation.DangerNormal || op.Confirm != operation.ConfirmNotRequired {
		t.Fatalf("in-place 结构性不可覆盖,NORMAL/NOT_REQUIRED: %+v", op)
	}
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("原位置恢复落 %s: %s", done.State, done.ErrorMessage)
	}
	if _, err := os.Lstat(filepath.Join(source, "a.txt")); err != nil {
		t.Fatalf("写后必观察: 恢复的文件不在原位: %v", err)
	}
	if preview.PlanKey == "" || !strings.HasPrefix(preview.PlanKey, "rst-") {
		t.Fatalf("计划键形状漂移: %q", preview.PlanKey)
	}
	rows, err := PublishedItems(t.Context(), f.db, preview.PlanKey)
	if err != nil || len(rows) != 1 {
		t.Fatalf("发布账本 = %d rows (err %v), want 1", len(rows), err)
	}
}

func TestRestoreOriginalLocationConflictNeverOverwrites(t *testing.T) {
	f := newFixture(t)
	source := filepath.Join(f.rootDir, "data")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	task := versionsTask(t, f, source)
	point := seedVersionsPoint(t, f, task, task.UID+"@manual-r1", time.Now(),
		[]ManifestItem{{RelativePath: "a.txt", Type: "file", Size: 6}})
	// 原位现存的较新内容:冲突 FAIL only,绝不覆盖。
	newer := filepath.Join(source, "a.txt")
	if err := os.WriteFile(newer, []byte("NEWER!"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, op, err := f.svc.SubmitRestoreObject(t.Context(), "usr-gzhd-restore", point.UID, f.placement("data/a.txt"), RestorePlacement{}, true)
	if err != nil {
		t.Fatalf("SubmitRestoreObject: %v", err)
	}
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateFailed {
		t.Fatalf("占用原位必须失败, got %s", done.State)
	}
	if !strings.Contains(done.ErrorMessage, "never overwrites") && !strings.Contains(done.ErrorMessage, "冲突 FAIL only") {
		t.Fatalf("冲突拒绝词漂移: %s", done.ErrorMessage)
	}
	b, err := os.ReadFile(newer)
	if err != nil || string(b) != "NEWER!" {
		t.Fatalf("原位内容被触碰: %q (%v)", b, err)
	}
}

func TestRestoreObjectAdmissionGates(t *testing.T) {
	f := newFixture(t)
	task := versionsTask(t, f, "/srv/data")
	point := seedVersionsPoint(t, f, task, task.UID+"@manual-r1", time.Now(),
		[]ManifestItem{{RelativePath: "a.txt", Type: "file", Size: 6}})

	object := RestorePlacement{RootID: fixtureRootID, Rel: "a.txt", Abs: "/srv/data/a.txt"}
	// 原位置模式拒绝手选目标(目标由域派生,不可注入)。
	if _, _, _, err := f.svc.BuildRestoreObject(t.Context(), point.UID, object,
		RestorePlacement{RootID: fixtureRootID, Rel: "elsewhere", Abs: "/elsewhere"}, true); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("手选目标必须 SCHEMA_INVALID, got %v", err)
	}
	// explicit 模式必须带目标。
	if _, err := f.svc.PreviewRestoreObject(t.Context(), point.UID, object, RestorePlacement{}, false); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("explicit 无目标必须 SCHEMA_INVALID, got %v", err)
	}
	// 对象不在捕获根下:typed 拒绝。
	if _, err := f.svc.PreviewRestoreObject(t.Context(), point.UID,
		RestorePlacement{RootID: fixtureRootID, Rel: "a.txt", Abs: "/other/a.txt"},
		RestorePlacement{RootID: fixtureRootID, Rel: "t1", Abs: "/tmp/t1"}, false); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("越根对象必须 SCHEMA_INVALID, got %v", err)
	}
	// 显式目标仍受源隔离门(原位置豁免只属于 in-place 准入)。
	if _, err := f.svc.PreviewRestoreObject(t.Context(), point.UID, object,
		RestorePlacement{RootID: fixtureRootID, Rel: "out", Abs: "/srv/data/out"}, false); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("显式目标入源必须 SCHEMA_INVALID, got %v", err)
	}
	// 显式目标入仓库:隔离门无条件(任何模式都不恢复进仓库)。
	if _, err := f.svc.PreviewRestoreObject(t.Context(), point.UID, object,
		RestorePlacement{RootID: fixtureRootID, Rel: "repo/inner", Abs: "/backup/repo/inner"}, false); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("显式目标入仓库必须 SCHEMA_INVALID, got %v", err)
	}
}

func TestRestoreInPlacePlanKeyGate(t *testing.T) {
	// 遗留键兼容:isolated 模式与 PlanKeyFor 逐字节一致(在途行跨升级续做)。
	include := []string{"a.txt"}
	legacy, err := PlanKeyFor("bpt-1", "/t", include)
	if err != nil {
		t.Fatal(err)
	}
	moded, err := PlanKeyForMode("bpt-1", "/t", include, false)
	if err != nil {
		t.Fatal(err)
	}
	if legacy != moded || !strings.HasPrefix(legacy, "rst-") {
		t.Fatalf("isolated 键必须逐字节兼容: %s vs %s", legacy, moded)
	}
	// in-place 键与 isolated 键内容不同(模式在摘要里,同前缀不同值)。
	inPlace, err := PlanKeyForMode("bpt-1", "/t", include, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(inPlace, "rst-") || inPlace == legacy {
		t.Fatalf("in-place 键必须 rst- 形状且区分模式: %s", inPlace)
	}

	// 伪造计划:模式翻转过不了执行面 planKey 门(派生链复核)。
	f := newFixture(t)
	task := versionsTask(t, f, "/srv/data")
	point := seedVersionsPoint(t, f, task, task.UID+"@manual-r1", time.Now(),
		[]ManifestItem{{RelativePath: "a.txt", Type: "file", Size: 6}})
	place := f.placement("inplace-target")
	plan, _, _, err := f.svc.BuildRestorePlanMode(t.Context(), point.UID, place, []string{"a.txt"}, true)
	if err != nil {
		t.Fatalf("BuildRestorePlanMode: %v", err)
	}
	forged := plan
	forged.InPlace = false // 翻转模式但保留 in-place 键:伪造
	params, merr := jsonx.CanonicalJSON(forged)
	if merr != nil {
		t.Fatal(merr)
	}
	_ = params
	_, done := submitRestoreAndWaitForPlan(f, forged)
	if done.State != operation.StateFailed {
		t.Fatalf("伪造模式翻转必须失败, got %s", done.State)
	}
	if calls := f.engine.restoreCalls(); len(calls) != 0 {
		t.Fatalf("伪造计划绝不触达引擎: %v", calls)
	}
}
