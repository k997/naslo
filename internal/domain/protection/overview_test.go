package protection

// overview_test.go — 四分区聚合读面钉测(naslo-dpt.3):缺席/在场矩阵
// 逐格钉词(snapshot 引擎缺席 = SNAPSHOT_ENGINE_NOT_WIRED、探测失败不折
// 叠成不支持、引擎词逐字;backup NO_BACKUP_TASKS/NO_BACKUP_HISTORY/
// NO_BACKUP_COVERAGE;sync SYNC_SURFACE_NOT_WIRED/NO_SYNC_JOBS/
// NO_SYNC_COVERAGE;version history 逐来源词 = dpt.2 sources 门原样)、
// 最近活动事实('' = 从未运行,不造零值)、folder 关联语义(锚下段边界
// 重叠 = sharing/delete_guard 既有判定;sync 端点空间 + scope 覆盖;
// 字符级前缀不相交)、folder 寻址语法(canonical 化、".." 拒绝、锚形状)、
// 聚合是读投影(不写任何表:应答前后账本行数不变)。

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// stubSyncJobs 是 SyncJobsSource 的测试替身:返回固定事实集。
type stubSyncJobs struct {
	facts []SyncJobFact
	err   error
}

func (s stubSyncJobs) ListSyncJobFacts(context.Context) ([]SyncJobFact, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.facts, nil
}

func syncFacts(jobs ...SyncJobFact) SyncJobsSource {
	return stubSyncJobs{facts: jobs}
}

// overviewFixture 是 newVersionsFixture(可选快照引擎同域服务)加一个
// 断言助手。
type overviewFixture struct {
	*fixture
	snap *fakeSnapshotEngine
}

func newOverviewFixture(t *testing.T, snapEngine SnapshotEngine) overviewFixture {
	t.Helper()
	f := overviewFixture{fixture: newVersionsFixture(t, snapEngine)}
	if se, ok := snapEngine.(*fakeSnapshotEngine); ok {
		f.snap = se
	}
	return f
}

// seedOverviewPoint 在任务账本里种一行接受点(捕获时刻即最近活动事实)。
func seedOverviewPoint(t *testing.T, f overviewFixture, task BackupTask, capturedAt time.Time) {
	t.Helper()
	_, err := RecordAccepted(f.t.Context(), f.db, AcceptedPoint{
		TaskUID:        task.UID,
		RunKey:         "rk-" + task.UID + "-" + capturedAt.Format("150405"),
		SnapshotID:     strings.Repeat("a", 64),
		ManifestRoot:   task.Source,
		ManifestDigest: strings.Repeat("b", 64),
		ReceiptJSON:    `{"snapshotId":"x"}`,
		CapturedAt:     capturedAt,
	})
	if err != nil {
		t.Fatalf("seedOverviewPoint: %v", err)
	}
}

func overviewTask(t *testing.T, f overviewFixture, name, source string) BackupTask {
	t.Helper()
	task, err := CreateTask(f.t.Context(), f.db, TaskSpec{
		Name: name, Source: source, Target: "/backup/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	return task
}

// --- 全域缺席/在场矩阵 ---------------------------------------------------

func TestOverviewGlobalAbsenceMatrix(t *testing.T) {
	t.Run("all four partitions absent: engine unwired, no tasks, no sync port", func(t *testing.T) {
		f := newOverviewFixture(t, nil) // 快照引擎显式不接入(dpt.1 现状)
		out, err := f.svc.ProtectionOverview(f.t.Context(), nil, OverviewQuery{})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if out.Scope != OverviewScopeGlobal {
			t.Errorf("scope = %q, want global", out.Scope)
		}
		// snapshot:引擎缺席词逐字。
		if out.Snapshot.Available || out.Snapshot.Reason != ReasonSnapshotNoEngine {
			t.Errorf("snapshot partition = %+v, want absent %s", out.Snapshot, ReasonSnapshotNoEngine)
		}
		// backup:无任务。
		if out.Backup.Status.Available || out.Backup.Status.Reason != ReasonVersionNoBackupTasks {
			t.Errorf("backup partition = %+v, want absent %s", out.Backup.Status, ReasonVersionNoBackupTasks)
		}
		if out.Backup.LastActivity != "" {
			t.Errorf("backup lastActivity = %q, want empty (never ran)", out.Backup.LastActivity)
		}
		// sync:端口缺席 = 装配事实词。
		if out.Sync.Status.Available || out.Sync.Status.Reason != ReasonOverviewSyncNotWired {
			t.Errorf("sync partition = %+v, want absent %s", out.Sync.Status, ReasonOverviewSyncNotWired)
		}
		// version history:两来源全缺席,逐来源词 = dpt.2 门原样。
		if out.Versions.Status.Available {
			t.Errorf("versions partition available, want false")
		}
		if len(out.Versions.Sources) != 2 {
			t.Fatalf("versions sources = %d, want 2", len(out.Versions.Sources))
		}
		if out.Versions.Sources[0].Reason != ReasonSnapshotNoEngine {
			t.Errorf("versions snapshot source = %+v, want %s", out.Versions.Sources[0], ReasonSnapshotNoEngine)
		}
		if out.Versions.Sources[1].Reason != ReasonVersionNoBackupTasks {
			t.Errorf("versions backup source = %+v, want %s", out.Versions.Sources[1], ReasonVersionNoBackupTasks)
		}
	})

	t.Run("tasks exist but never ran: NO_BACKUP_HISTORY, tasks still listed", func(t *testing.T) {
		f := newOverviewFixture(t, nil)
		overviewTask(t, f, "never-ran", "/data/photos")
		out, err := f.svc.ProtectionOverview(f.t.Context(), nil, OverviewQuery{})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if out.Backup.Status.Available || out.Backup.Status.Reason != ReasonVersionNoBackupHistory {
			t.Errorf("backup partition = %+v, want absent %s", out.Backup.Status, ReasonVersionNoBackupHistory)
		}
		if len(out.Backup.Tasks) != 1 || out.Backup.Tasks[0].Name != "never-ran" {
			t.Errorf("backup tasks = %+v, want the one task listed (缺席是裁决不是藏匿)", out.Backup.Tasks)
		}
		if out.Backup.Tasks[0].LastActivity != "" {
			t.Errorf("task lastActivity = %q, want empty", out.Backup.Tasks[0].LastActivity)
		}
	})

	t.Run("probe failure is not folded into unsupported", func(t *testing.T) {
		snap := newFakeSnapshotEngine()
		snap.probeErr["sp-1"] = context.DeadlineExceeded
		f := newOverviewFixture(t, snap)
		out, err := f.svc.ProtectionOverview(f.t.Context(), syncFacts(), OverviewQuery{SpaceUIDs: []string{"sp-1"}})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if out.Snapshot.Available || out.Snapshot.Reason != ReasonVersionSnapshotProbeFailed {
			t.Errorf("snapshot partition = %+v, want %s (不可观察 ≠ 不支持)", out.Snapshot, ReasonVersionSnapshotProbeFailed)
		}
	})

	t.Run("engine unsupported word carried verbatim", func(t *testing.T) {
		snap := newFakeSnapshotEngine()
		snap.support["sp-1"] = SnapshotSupport{Supported: false, Reason: "PROBE_ENGINE_REASON"}
		f := newOverviewFixture(t, snap)
		out, err := f.svc.ProtectionOverview(f.t.Context(), syncFacts(), OverviewQuery{SpaceUIDs: []string{"sp-1"}})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if out.Snapshot.Available || out.Snapshot.Reason != "PROBE_ENGINE_REASON" {
			t.Errorf("snapshot partition = %+v, want engine word verbatim", out.Snapshot)
		}
	})

	t.Run("supported space: snapshot and versions snapshot source available", func(t *testing.T) {
		snap := newFakeSnapshotEngine() // 缺席空间 = 支持
		f := newOverviewFixture(t, snap)
		out, err := f.svc.ProtectionOverview(f.t.Context(), syncFacts(), OverviewQuery{SpaceUIDs: []string{"sp-1"}})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if !out.Snapshot.Available || out.Snapshot.Reason != "" {
			t.Errorf("snapshot partition = %+v, want available", out.Snapshot)
		}
		if !out.Versions.Status.Available {
			t.Errorf("versions partition available, want true (snapshot source alone)")
		}
		if !out.Versions.Sources[0].Available {
			t.Errorf("versions snapshot source = %+v, want available", out.Versions.Sources[0])
		}
	})
}

// --- backup 分区的在场事实(任务列表 + 最近活动) -------------------------

func TestOverviewBackupPresence(t *testing.T) {
	f := newOverviewFixture(t, nil)
	task := overviewTask(t, f, "photos", "/data/photos")
	seedOverviewPoint(t, f, task, time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC))
	seedOverviewPoint(t, f, task, time.Date(2026, 10, 5, 9, 30, 0, 0, time.UTC)) // 最新

	out, err := f.svc.ProtectionOverview(f.t.Context(), syncFacts(), OverviewQuery{})
	if err != nil {
		t.Fatalf("ProtectionOverview: %v", err)
	}
	if !out.Backup.Status.Available {
		t.Errorf("backup partition = %+v, want available", out.Backup.Status)
	}
	if len(out.Backup.Tasks) != 1 {
		t.Fatalf("backup tasks = %d, want 1", len(out.Backup.Tasks))
	}
	got := out.Backup.Tasks[0]
	if got.UID != task.UID || got.Name != "photos" || got.Source != "/data/photos" || !got.Enabled {
		t.Errorf("backup task fact = %+v", got)
	}
	// 存储定宽布局(jsonx.TimeLayout)原值透传,不做往返转换。
	const wantActivity = "2026-10-05T09:30:00.000000000Z"
	if got.LastActivity != wantActivity {
		t.Errorf("task lastActivity = %q, want newest capture %q", got.LastActivity, wantActivity)
	}
	if out.Backup.LastActivity != wantActivity {
		t.Errorf("partition lastActivity = %q, want newest across tasks", out.Backup.LastActivity)
	}
	// version history 的 backup 来源门同拍(有任务有点 = 可用)。
	if !out.Versions.Sources[1].Available {
		t.Errorf("versions backup source = %+v, want available", out.Versions.Sources[1])
	}
}

// --- sync 分区 -------------------------------------------------------------

func TestOverviewSyncPresence(t *testing.T) {
	jobs := []SyncJobFact{
		{UID: "sj-1", Direction: "PUSH", Mode: "MIRROR_UPDATE",
			SourceSpaceUID: "sp-1", SourceScope: "", DestSpaceUID: "sp-2", DestScope: "mirror"},
		{UID: "sj-2", Direction: "PUSH", Mode: "MIRROR_MIRROR", DeleteAuthorized: true,
			SourceSpaceUID: "sp-2", SourceScope: "docs", DestSpaceUID: "sp-3", DestScope: "docs",
			ActiveRunState: "RUNNING", OpenConflicts: 2},
	}
	t.Run("jobs present: listed with facts verbatim", func(t *testing.T) {
		f := newOverviewFixture(t, nil)
		out, err := f.svc.ProtectionOverview(f.t.Context(), syncFacts(jobs...), OverviewQuery{})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if !out.Sync.Status.Available {
			t.Errorf("sync partition = %+v, want available", out.Sync.Status)
		}
		if len(out.Sync.Jobs) != 2 {
			t.Fatalf("sync jobs = %d, want 2", len(out.Sync.Jobs))
		}
		if out.Sync.Jobs[1].UID != "sj-2" || out.Sync.Jobs[1].ActiveRunState != "RUNNING" ||
			out.Sync.Jobs[1].OpenConflicts != 2 || !out.Sync.Jobs[1].DeleteAuthorized {
			t.Errorf("sync job fact = %+v, want verbatim facts", out.Sync.Jobs[1])
		}
	})

	t.Run("wired but zero jobs: NO_SYNC_JOBS", func(t *testing.T) {
		f := newOverviewFixture(t, nil)
		out, err := f.svc.ProtectionOverview(f.t.Context(), syncFacts(), OverviewQuery{})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if out.Sync.Status.Available || out.Sync.Status.Reason != ReasonOverviewNoSyncJobs {
			t.Errorf("sync partition = %+v, want absent %s", out.Sync.Status, ReasonOverviewNoSyncJobs)
		}
	})

	t.Run("port read failure propagates typed (never folded into absence)", func(t *testing.T) {
		f := newOverviewFixture(t, nil)
		_, err := f.svc.ProtectionOverview(f.t.Context(), stubSyncJobs{err: context.DeadlineExceeded}, OverviewQuery{})
		if err == nil {
			t.Fatalf("ProtectionOverview err = nil, want port failure")
		}
	})
}

// --- folder 问法:关联语义(sharing/delete_guard 既有判定对齐) -------------

func TestOverviewFolderBackupAssociation(t *testing.T) {
	f := newOverviewFixture(t, nil)
	const anchor = "/mnt/data"
	// 关联四态:祖先(folder 在备份树内)、后代(folder 包含备份根)、
	// 本身、无关。
	ancestor := overviewTask(t, f, "covers-folder", anchor)                     // 锚本身 = 覆盖一切
	descendant := overviewTask(t, f, "inside-folder", anchor+"/photos/private") // folder 包含备份根
	unrelated := overviewTask(t, f, "elsewhere", "/mnt/other")                  // 无关,不得入答
	_ = unrelated                                                               // 仅在断言里按名字排除
	scope := FolderScope{SpaceUID: "sp-1", Path: "photos", Anchor: anchor}
	out, err := f.svc.ProtectionOverview(f.t.Context(), nil, OverviewQuery{Folder: &scope})
	if err != nil {
		t.Fatalf("ProtectionOverview: %v", err)
	}
	if out.Scope != OverviewScopeFolder || out.SpaceUID != "sp-1" || out.Path != "photos" {
		t.Errorf("scope echo = %s/%s/%s, want folder/sp-1/photos", out.Scope, out.SpaceUID, out.Path)
	}
	// 任务在、关联在,但一个接受点都没有:NO_BACKUP_HISTORY(配置存在而
	// 从未交付,不是「保护在场」)——但关联任务仍如实列出,缺席是裁决不
	// 是藏匿。
	if out.Backup.Status.Available || out.Backup.Status.Reason != ReasonVersionNoBackupHistory {
		t.Errorf("backup partition = %+v, want absent %s", out.Backup.Status, ReasonVersionNoBackupHistory)
	}
	if len(out.Backup.Tasks) != 2 {
		t.Fatalf("associated tasks = %d, want 2 (ancestor + descendant), got %+v", len(out.Backup.Tasks), out.Backup.Tasks)
	}
	seen := map[string]bool{}
	for _, task := range out.Backup.Tasks {
		seen[task.Name] = true
		if task.Name == "elsewhere" {
			t.Errorf("unrelated task leaked into the folder answer: %+v", task)
		}
	}
	if !seen[ancestor.Name] || !seen[descendant.Name] {
		t.Errorf("associated tasks = %+v, want %q and %q", out.Backup.Tasks, ancestor.Name, descendant.Name)
	}

	t.Run("character-level prefix is not an overlap", func(t *testing.T) {
		f2 := newOverviewFixture(t, nil)
		overviewTask(t, f2, "prefix-trap", anchor+"/photosx")
		scope := FolderScope{SpaceUID: "sp-1", Path: "photos", Anchor: anchor}
		out, err := f2.svc.ProtectionOverview(f2.t.Context(), nil, OverviewQuery{Folder: &scope})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if len(out.Backup.Tasks) != 0 {
			t.Fatalf("tasks = %+v, want none (photosx does not overlap photos)", out.Backup.Tasks)
		}
		if out.Backup.Status.Available || out.Backup.Status.Reason != ReasonVersionNoBackupCoverage {
			t.Errorf("backup partition = %+v, want %s", out.Backup.Status, ReasonVersionNoBackupCoverage)
		}
	})

	t.Run("no tasks at all keeps NO_BACKUP_TASKS in the folder answer", func(t *testing.T) {
		f2 := newOverviewFixture(t, nil)
		scope := FolderScope{SpaceUID: "sp-1", Path: "photos", Anchor: anchor}
		out, err := f2.svc.ProtectionOverview(f2.t.Context(), nil, OverviewQuery{Folder: &scope})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if out.Backup.Status.Reason != ReasonVersionNoBackupTasks {
			t.Errorf("backup partition = %+v, want %s", out.Backup.Status, ReasonVersionNoBackupTasks)
		}
	})
}

func TestOverviewFolderSyncAssociation(t *testing.T) {
	jobs := []SyncJobFact{
		{UID: "covers-root", SourceSpaceUID: "sp-1", SourceScope: ""},                  // 空间根 = 覆盖一切
		{UID: "covers-ancestor", SourceSpaceUID: "sp-1", SourceScope: "photos"},        // scope 是祖先
		{UID: "covered-descendant", DestSpaceUID: "sp-1", DestScope: "photos/private"}, // folder 是祖先(目的端)
		{UID: "prefix-trap", SourceSpaceUID: "sp-1", SourceScope: "photosx"},           // 字符级前缀,不相交
		{UID: "other-space", SourceSpaceUID: "sp-9", SourceScope: "photos"},            // 空间不符
	}
	f := newOverviewFixture(t, nil)
	scope := FolderScope{SpaceUID: "sp-1", Path: "photos", Anchor: "/mnt/data"}
	out, err := f.svc.ProtectionOverview(f.t.Context(), syncFacts(jobs...), OverviewQuery{Folder: &scope})
	if err != nil {
		t.Fatalf("ProtectionOverview: %v", err)
	}
	if !out.Sync.Status.Available {
		t.Errorf("sync partition = %+v, want available", out.Sync.Status)
	}
	got := map[string]bool{}
	for _, job := range out.Sync.Jobs {
		got[job.UID] = true
	}
	for _, want := range []string{"covers-root", "covers-ancestor", "covered-descendant"} {
		if !got[want] {
			t.Errorf("covering job %s missing from %+v", want, got)
		}
	}
	for _, unwanted := range []string{"prefix-trap", "other-space"} {
		if got[unwanted] {
			t.Errorf("non-covering job %s leaked into the folder answer", unwanted)
		}
	}

	t.Run("jobs exist but none covers the folder: NO_SYNC_COVERAGE", func(t *testing.T) {
		f2 := newOverviewFixture(t, nil)
		elsewhere := []SyncJobFact{
			{UID: "other-space-root", SourceSpaceUID: "sp-9", SourceScope: ""}, // 空间不符,scope 再宽也不覆盖
			{UID: "other-scope", DestSpaceUID: "sp-9", DestScope: "photos"},    // 同上
		}
		scope := FolderScope{SpaceUID: "sp-1", Path: "nomatch", Anchor: "/mnt/data"}
		out, err := f2.svc.ProtectionOverview(f2.t.Context(), syncFacts(elsewhere...), OverviewQuery{Folder: &scope})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if out.Sync.Status.Available || out.Sync.Status.Reason != ReasonOverviewNoSyncCoverage {
			t.Errorf("sync partition = %+v, want %s", out.Sync.Status, ReasonOverviewNoSyncCoverage)
		}
	})
}

// --- folder 问法的 version history 腿 ---------------------------------------

func TestOverviewFolderVersionsLeg(t *testing.T) {
	f := newOverviewFixture(t, nil)
	const anchor = "/mnt/data"
	task := overviewTask(t, f, "covers-folder", anchor)
	seedOverviewPoint(t, f, task, time.Date(2026, 10, 5, 9, 30, 0, 0, time.UTC))

	scope := FolderScope{SpaceUID: "sp-1", Path: "photos", Anchor: anchor}
	out, err := f.svc.ProtectionOverview(f.t.Context(), nil, OverviewQuery{Folder: &scope})
	if err != nil {
		t.Fatalf("ProtectionOverview: %v", err)
	}
	// backup 腿按 folder 绝对路径(锚 join 路径):覆盖任务有接受点 = 可用。
	if !out.Versions.Sources[1].Available {
		t.Errorf("versions backup source = %+v, want available (folder path covered with history)", out.Versions.Sources[1])
	}
	if !out.Versions.Status.Available {
		t.Errorf("versions partition = %+v, want available via backup", out.Versions.Status)
	}
	// snapshot 腿:引擎缺席词逐字。
	if out.Versions.Sources[0].Reason != ReasonSnapshotNoEngine {
		t.Errorf("versions snapshot source = %+v, want %s", out.Versions.Sources[0], ReasonSnapshotNoEngine)
	}

	t.Run("uncovered folder path: NO_BACKUP_COVERAGE on the versions leg", func(t *testing.T) {
		f2 := newOverviewFixture(t, nil)
		other := overviewTask(t, f2, "elsewhere", "/mnt/other")
		seedOverviewPoint(t, f2, other, time.Date(2026, 10, 5, 9, 30, 0, 0, time.UTC))
		scope := FolderScope{SpaceUID: "sp-1", Path: "photos", Anchor: "/mnt/data"}
		out, err := f2.svc.ProtectionOverview(f2.t.Context(), nil, OverviewQuery{Folder: &scope})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if out.Versions.Sources[1].Reason != ReasonVersionNoBackupCoverage {
			t.Errorf("versions backup source = %+v, want %s", out.Versions.Sources[1], ReasonVersionNoBackupCoverage)
		}
	})
}

// --- folder 寻址语法 ---------------------------------------------------------

func TestOverviewFolderScopeValidation(t *testing.T) {
	f := newOverviewFixture(t, nil)
	cases := []struct {
		name   string
		scope  FolderScope
		fields []string
	}{
		{"missing space", FolderScope{Path: "photos", Anchor: "/mnt/data"}, []string{"spaceUid"}},
		{"missing anchor", FolderScope{SpaceUID: "sp-1", Path: "photos"}, []string{"anchor"}},
		{"relative anchor", FolderScope{SpaceUID: "sp-1", Path: "photos", Anchor: "mnt/data"}, []string{"anchor"}},
		{"dot-dot escape", FolderScope{SpaceUID: "sp-1", Path: "../escape", Anchor: "/mnt/data"}, []string{"path"}},
		{"empty path", FolderScope{SpaceUID: "sp-1", Path: "", Anchor: "/mnt/data"}, []string{"path"}},
		{"slash-only path", FolderScope{SpaceUID: "sp-1", Path: "///", Anchor: "/mnt/data"}, []string{"path"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.svc.ProtectionOverview(f.t.Context(), nil, OverviewQuery{Folder: &tc.scope})
			if err == nil {
				t.Fatalf("ProtectionOverview err = nil, want typed refusal naming %v", tc.fields)
			}
			var e *errs.Error
			if !errors.As(err, &e) {
				t.Fatalf("err is not typed: %v", err)
			}
			if e.Code != errs.CodeSchemaInvalid {
				t.Errorf("code = %s, want SCHEMA_INVALID", e.Code)
			}
			for _, field := range tc.fields {
				if e.Details["field"] != field {
					t.Errorf("refusal %+v does not name field %s", e.Details, field)
				}
			}
		})
	}

	t.Run("path is canonicalized before matching (collapsed separators)", func(t *testing.T) {
		f2 := newOverviewFixture(t, nil)
		overviewTask(t, f2, "covers", "/mnt/data/photos/nested")
		scope := FolderScope{SpaceUID: "sp-1", Path: "/photos//nested/", Anchor: "/mnt/data"}
		out, err := f2.svc.ProtectionOverview(f2.t.Context(), nil, OverviewQuery{Folder: &scope})
		if err != nil {
			t.Fatalf("ProtectionOverview: %v", err)
		}
		if out.Path != "photos/nested" {
			t.Errorf("path echo = %q, want canonical photos/nested", out.Path)
		}
		if len(out.Backup.Tasks) != 1 {
			t.Errorf("tasks = %+v, want the covering task matched after canonicalization", out.Backup.Tasks)
		}
	})
}

// --- 聚合是读投影 -----------------------------------------------------------

func TestOverviewIsPureRead(t *testing.T) {
	f := newOverviewFixture(t, nil)
	task := overviewTask(t, f, "photos", "/data/photos")
	seedOverviewPoint(t, f, task, time.Date(2026, 10, 5, 9, 30, 0, 0, time.UTC))

	pointsBefore, err := PointsByTask(f.t.Context(), f.db, task.UID)
	if err != nil {
		t.Fatalf("PointsByTask: %v", err)
	}
	scope := FolderScope{SpaceUID: "sp-1", Path: "photos", Anchor: "/data"}
	if _, err := f.svc.ProtectionOverview(f.t.Context(), syncFacts(), OverviewQuery{Folder: &scope}); err != nil {
		t.Fatalf("ProtectionOverview: %v", err)
	}
	if _, err := f.svc.ProtectionOverview(f.t.Context(), syncFacts(), OverviewQuery{}); err != nil {
		t.Fatalf("ProtectionOverview: %v", err)
	}
	pointsAfter, err := PointsByTask(f.t.Context(), f.db, task.UID)
	if err != nil {
		t.Fatalf("PointsByTask: %v", err)
	}
	if len(pointsBefore) != len(pointsAfter) {
		t.Errorf("ledger changed across the aggregate read: %d → %d (聚合是读投影,不写账本)",
			len(pointsBefore), len(pointsAfter))
	}
}
