package protection

// target_wiring_test.go — naslo-mjeb 的钉测(部署级单仓库:引擎位置是
// 运行准入与恢复隔离的事实源):
//
//   - ①运行准入:引擎披露 A、任务声明 B → SubmitRun/执行面 typed 拒绝,
//     零捕获(导入任务保持登记、诚实不可运行);
//   - ②恢复隔离门:Target=B 的任务提交目标在 A 内的恢复计划 → typed
//     拒绝(修复前放行——本钉测先红后绿,红输出逐字存票 notes);
//   - ③预览依赖呈现:Repository 报引擎真实位置,不报声明值;
//   - ④引擎不披露位置(fake 空串)→ 恢复隔离 fail-closed(受理与执行
//     两个面都拒,绝不放行)。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/operation"
)

// mjebWorld 装配「引擎披露仓库 A(落在 fixture Storage root 下,即票据的
// 已导入 Storage root 形状)、任务声明 B(外部脚本仓库路径,导入词形)」
// 的错配世界,并种一个可恢复点。
func mjebWorld(t *testing.T) (*fixture, BackupTask, RecoveryPoint, string) {
	t.Helper()
	f := newFixture(t)
	engineRepo := filepath.Join(f.rootDir, "engine-repo")
	if err := os.MkdirAll(engineRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	f.engine.repoLocation = engineRepo // A: 引擎真实服务的部署仓库
	task, err := CreateTask(f.t.Context(), f.db, TaskSpec{
		Name: "imported-script-backup", Source: "/srv/data", Target: "/mnt/user-script-repo", // B: 声明仓库
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	return f, task, point, engineRepo
}

// TestRestoreTargetInsideEngineRepositoryRefused 是验收②(先红后绿):
// 恢复目标落在引擎真实仓库内(仓库在已导入 Storage root 下,可经
// (rootId, rel) 寻址)时,受理与执行都必须 typed 拒绝——隔离门的事实源
// 是引擎披露位置,不是任务声明串。
func TestRestoreTargetInsideEngineRepositoryRefused(t *testing.T) {
	f, _, point, engineRepo := mjebWorld(t)

	// Target inside the engine's REAL repository (the write-through shape
	// of the ticket: per-item publication would write into the repository
	// body). The placement is Storage-anchored exactly as a client submits.
	place := RestorePlacement{
		RootID: fixtureRootID,
		Rel:    "engine-repo/keys",
		Abs:    filepath.Join(engineRepo, "keys"),
	}

	// Admission face.
	if _, err := f.svc.PreviewRestore(f.t.Context(), point.UID, place, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("preview into the engine repository = %v, want SCHEMA_INVALID", err)
	}
	// Submission face (受理 typed 拒绝,零 operation 效果).
	_, _, err := f.svc.SubmitRestore(f.t.Context(), "usr-mjeb", point.UID, place, nil)
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("submit into the engine repository = %v, want SCHEMA_INVALID", err)
	}
	if calls := f.engine.restoreCalls(); len(calls) != 0 {
		t.Fatalf("engine extracted despite the repository isolation gate: %v", calls)
	}
	if _, err := os.Lstat(filepath.Join(engineRepo, "keys")); !os.IsNotExist(err) {
		t.Fatalf("repository tree disturbed: %v", err)
	}
}

// TestRunAdmissionEngineRepoMismatch 是验收①运行腿:引擎仓库 A、任务
// Target B → 手动运行受理 typed 拒绝(DEPENDENCY_BLOCKED +
// ENGINE_REPO_MISMATCH),直接提交的执行面同拒,零捕获。
func TestRunAdmissionEngineRepoMismatch(t *testing.T) {
	f, task, _, _ := mjebWorld(t)

	// Manual admission (SubmitRun → admitRun: the shared admission of the
	// manual and the scheduled faces).
	_, err := f.svc.SubmitRun(f.t.Context(), "usr-mjeb", task.UID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("SubmitRun with mismatched target = %v, want DEPENDENCY_BLOCKED", err)
	}
	if !strings.Contains(err.Error(), "wrong repository") {
		t.Fatalf("refusal must say the run would land in the wrong repository: %v", err)
	}

	// The execution face refuses the same world even when an operation row
	// is submitted directly (the boot re-queue path bypasses admission).
	params, _ := json.Marshal(runParams{
		TaskUID: task.UID, RunKey: task.UID + "@manual-direct", Tag: TagFor(PointUIDFor(task.UID + "@manual-direct")),
	})
	op, err := f.runner.Submit(f.t.Context(), operation.New{
		Kind: KindBackupRun, Target: task.UID, Domains: []string{BackupDomain(task.UID)},
		Params: params, IdempotencyKey: "test-mjeb-direct", Subject: "usr-op-test"})
	if err != nil {
		t.Fatal(err)
	}
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateFailed {
		t.Fatalf("mismatched run landed %s, want failed", done.State)
	}
	if !strings.Contains(done.ErrorMessage, "wrong repository") {
		t.Fatalf("refusal message wrong: %s", done.ErrorMessage)
	}
	if f.engine.captureCount() != 0 {
		t.Fatalf("engine captured for a mismatched task: %d attempts", f.engine.captureCount())
	}
}

// TestPreviewRepositoryIsEngineLocation 是验收③:预览的依赖呈现报引擎
// 真实位置(部署级单仓库),绝不把声明仓库当依赖——错配世界(导入任务)
// 与接线世界各钉一腿。
func TestPreviewRepositoryIsEngineLocation(t *testing.T) {
	f, _, point, engineRepo := mjebWorld(t)
	place := f.targetPlacement("isolated-target")

	// The mismatched (imported-task) world: the preview still serves the
	// point (it reads the engine's real repository) and the dependency it
	// presents is the REAL repository, never the declared one.
	preview, err := f.svc.PreviewRestore(f.t.Context(), point.UID, place, nil)
	if err != nil {
		t.Fatalf("PreviewRestore of the mismatched world: %v", err)
	}
	if preview.Repository != engineRepo {
		t.Fatalf("preview repository = %q, want the engine location %q", preview.Repository, engineRepo)
	}

	// The wired world: the declared target and the engine location agree.
	wired, err := CreateTask(f.t.Context(), f.db, TaskSpec{
		Name: "wired", Source: "/srv/data", Target: engineRepo,
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	wiredPoint := f.seedRestorablePoint(wired, wired.UID+"@manual-r1")
	preview, err = f.svc.PreviewRestore(f.t.Context(), wiredPoint.UID, place, nil)
	if err != nil {
		t.Fatalf("PreviewRestore of the wired world: %v", err)
	}
	if preview.Repository != engineRepo {
		t.Fatalf("wired preview repository = %q, want %q", preview.Repository, engineRepo)
	}
}

// TestRestoreIsolationFailClosedOnUndisclosedEngine 是验收④:引擎不披露
// 位置(fake 空串默认)→ 恢复隔离无法证明,受理与执行两个面都 typed
// 拒绝(fail-closed),绝不只比声明值放行。
func TestRestoreIsolationFailClosedOnUndisclosedEngine(t *testing.T) {
	f, _, point, _ := mjebWorld(t)
	place := f.targetPlacement("target")

	// Admission: the undisclosed engine cannot prove isolation — refuse.
	f.engine.repoLocation = ""
	if _, err := f.svc.PreviewRestore(f.t.Context(), point.UID, place, nil); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("preview with undisclosed engine = %v, want DEPENDENCY_BLOCKED", err)
	}

	// Execution: a plan frozen while the engine still disclosed, executed
	// after the disclosure went absent, refuses the same way (受理+执行
	// 各自对账;目标零触碰)。
	f.engine.repoLocation = f.rootDir + "/engine-repo"
	plan, _ := restoreTestPlan(f, point, place, nil)
	target := place.Abs
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	f.engine.repoLocation = ""
	if _, err := callRestore(f, plan); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("execution with undisclosed engine = %v, want DEPENDENCY_BLOCKED", err)
	}
	if calls := f.engine.restoreCalls(); len(calls) != 0 {
		t.Fatalf("engine extracted despite the fail-closed gate: %v", calls)
	}
	assertNoTargetEffect(f, plan, target)
}
