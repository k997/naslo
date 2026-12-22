package main

// safemode_test.go — safe-mode 子命令的装配钉测:dependencies 注入替身
// 缝(fakeAppsFor),钉 CLI 出口纪律(成功=rc 0+stdout 正文、拒绝=rc!=0
// +stderr 带码原因)与「拒绝后再断言什么都没变」;缝的调用次数是零效应
// 的证据。域内语义三腿钉测在 internal/domain/recovery/safemode_test.go,
// 这里只钉组合根接线。

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/recovery"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/testutil"
)

// fakeApps 是 AppQuiescer 替身(域测试同形)。
type fakeApps struct {
	facts []recovery.SafeModeAppFact
	err   error
	calls int
}

func (f *fakeApps) QuiesceSafeMode(_ context.Context) ([]recovery.SafeModeAppFact, error) {
	f.calls++
	return f.facts, f.err
}

// fakeAppsFor 是 dependencies.AppsFor 的替身工厂:计数构造次数。
type fakeAppsFor struct {
	apps    *fakeApps
	built   int
	buildEr error
}

func (f *fakeAppsFor) forDir(_ string) (recovery.AppQuiescer, error) {
	f.built++
	return f.apps, f.buildEr
}

func newFakeDeps() (dependencies, *fakeAppsFor) {
	f := &fakeAppsFor{apps: &fakeApps{facts: []recovery.SafeModeAppFact{
		{UID: "app-1", Name: "media", Kind: "Generic", Outcome: recovery.AppStopStopped,
			Stopped: true, AutostartPrevented: true},
		{UID: "app-2", Name: "user-own", Kind: "ExternalCompose", Outcome: recovery.AppStopStopped,
			Stopped: true, TakenOver: true, AutonomousStartRemains: true},
	}}}
	return dependencies{AppsFor: f.forDir}, f
}

// TestAppsQuiescerAdapter 钉生产适配缝的诚实形状(docker 缺席 = Runtime
// nil 的诚实缺席臂,hermetic):真控制库 + 种三行(Official/External/
// Generic)+ 一行 Uninstalled(不在册,不进事实);Generic/External 落
// failed(Runtime 缺席的 typed DEPENDENCY_BLOCKED),Official 落
// withheld——绝不折算成全绿。
func TestAppsQuiescerAdapter(t *testing.T) {
	dir := t.TempDir()
	db := testutil.OpenControlCloneAt(t, filepath.Join(dir, recovery.ControlDBFileName))
	ctx := context.Background()
	now := jsonx.FormatTime(time.Now())
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		for _, row := range []struct{ id, name, kind, status string }{
			{"app-official", "official-one", "Official", "Active"},
			{"app-external", "user-own", "ExternalCompose", "Active"},
			{"app-generic", "media", "Generic", "Active"},
			{"app-gone", "uninstalled", "Generic", "Uninstalled"},
		} {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO apps (id, name, kind, status, compose_path, compose_fingerprint,
				    data_dir, custom_data_dir, data_destroyed_at, entity_version, created_at, updated_at)
				 VALUES (?, ?, ?, ?, '', '', '', 0, '', 1, ?, ?)`,
				row.id, row.name, row.kind, row.status, now, now); err != nil {
				return err
			}
		}
		// naslo-q8s4p: a TAKEN-OVER import (management='TakenOver' + the
		// recorded compose_project anchor) is inside the generic stop
		// authority — its fact rides the stop attempt (runtime nil here:
		// the honest failed arm).
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO apps (id, name, kind, status, compose_path, compose_fingerprint,
			    compose_project, management, data_dir, custom_data_dir, data_destroyed_at,
			    entity_version, created_at, updated_at)
			 VALUES ('app-takenover', 'taken-stack', 'ExternalCompose', 'Active', '/tmp/user-compose.yaml', '', 'takenstack', 'TakenOver', '', 0, '', 1, ?, ?)`,
			now, now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed apps: %v", err)
	}
	// 种豆句柄干净关闭后再构造适配缝:单实例护栏(naslo-89cn)拒绝同库
	// 双活控制句柄——生产形状里 nas-recovery 独持库开启;测试的种豆句柄
	// 必须先退(干净关闭落 WAL,种下的事实随库走)。
	if err := db.Close(); err != nil {
		t.Fatalf("close seeding handle: %v", err)
	}

	q, err := newAppsQuiescerFor(dir, "")
	if err != nil {
		t.Fatalf("newAppsQuiescerFor: %v", err)
	}
	facts, err := q.QuiesceSafeMode(ctx)
	if err != nil {
		t.Fatalf("QuiesceSafeMode: %v", err)
	}
	if len(facts) != 4 {
		t.Fatalf("facts = %+v, want 4 (Uninstalled rows are out of the managed set)", facts)
	}
	byUID := map[string]recovery.SafeModeAppFact{}
	for _, f := range facts {
		byUID[f.UID] = f
	}
	if f := byUID["app-official"]; f.Outcome != recovery.AppStopWithheld || f.Stopped {
		t.Fatalf("official fact = %+v, want withheld", f)
	}
	// Generic 走通用停止路径且诚实失败;未接管 ExternalCompose 不再伪造
	// 一次「失败的尝试」——停止权威在它之外,withheld 是诚实词(Official
	// 同词;naslo-q8s4p 重裁),自主自启恒在的事实维持(域内不变量同钉)。
	if f := byUID["app-generic"]; f.Outcome != recovery.AppStopFailed || f.Stopped {
		t.Fatalf("generic fact = %+v, want honest failed (no runtime wired)", f)
	} else if !strings.Contains(f.Detail, "no container runtime is wired") {
		t.Fatalf("generic detail = %q, want the typed refusal text", f.Detail)
	}
	ef := byUID["app-external"]
	if ef.Outcome != recovery.AppStopWithheld || ef.Stopped || ef.TakenOver {
		t.Fatalf("un-taken-over external fact = %+v, want withheld outside the stop authority", ef)
	}
	if !strings.Contains(ef.Detail, "require the explicit takeover") {
		t.Fatalf("external detail = %q, want the takeover-required text", ef.Detail)
	}
	if ef.AutostartPrevented || !ef.AutonomousStartRemains {
		t.Fatalf("external fact = %+v, autonomous start must remain", ef)
	}
	// 已接管实例在停止权威之内:事实跟停止尝试走(Runtime 缺席 = 诚实
	// failed);停下的也是实例、不是自启能力(策略仍在用户原文件)。
	tf := byUID["app-takenover"]
	if tf.Outcome != recovery.AppStopFailed || tf.Stopped || !tf.TakenOver {
		t.Fatalf("taken-over external fact = %+v, want honest failed carrying the takeover fact", tf)
	}
	if !strings.Contains(tf.Detail, "no container runtime is wired") {
		t.Fatalf("taken-over detail = %q, want the typed refusal text", tf.Detail)
	}
	if tf.AutostartPrevented || !tf.AutonomousStartRemains {
		t.Fatalf("taken-over fact = %+v, restart policy remains and must say so", tf)
	}
	// 域内不变量过一遍:这些事实必须能进安全模式(进入 = marker 落盘)。
	if _, err := recovery.EnterSafeMode(ctx, dir, recovery.SafeModeOptions{
		Confirm: true, Apps: q,
	}); err != nil {
		t.Fatalf("enter with adapter facts: %v", err)
	}
}

func TestSafeModeEnterExitCLI(t *testing.T) {
	dir := t.TempDir()
	deps, f := newFakeDeps()

	r := runCLI(t, deps, "safe-mode", "-data-dir", dir, "-enter", "-confirm", "-reason", "maintenance")
	if r.rc != 0 {
		t.Fatalf("enter rc = %d, stderr = %s", r.rc, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("enter stderr = %q, want empty", r.stderr)
	}
	if !strings.Contains(r.stdout, "safe mode active") {
		t.Fatalf("enter stdout = %q, want the state report", r.stdout)
	}
	// 诚实呈现腿在 CLI 形状上也要成立:External 不被渲染成已禁用。
	if !strings.Contains(r.stdout, "autonomous start remains") {
		t.Fatalf("enter stdout = %q, want the external autonomy line", r.stdout)
	}
	if f.built != 1 {
		t.Fatalf("AppsFor built = %d, want 1", f.built)
	}

	// 状态子命令重读磁盘(无缝参与)。
	r = runCLI(t, deps, "safe-mode", "-data-dir", dir)
	if r.rc != 0 || !strings.Contains(r.stdout, "safe mode active") {
		t.Fatalf("status rc = %d stdout = %q stderr = %q", r.rc, r.stdout, r.stderr)
	}

	// 退出:确认后 marker 摘除;缝零参与(exit 不碰应用)。
	callsBefore := f.apps.calls
	r = runCLI(t, deps, "safe-mode", "-data-dir", dir, "-exit", "-confirm")
	if r.rc != 0 || !strings.Contains(r.stdout, "safe mode exited") {
		t.Fatalf("exit rc = %d stdout = %q stderr = %q", r.rc, r.stdout, r.stderr)
	}
	if f.apps.calls != callsBefore {
		t.Fatalf("exit touched the quiescer (%d -> %d)", callsBefore, f.apps.calls)
	}
	r = runCLI(t, deps, "safe-mode", "-data-dir", dir)
	if r.rc != 0 || !strings.Contains(r.stdout, "inactive") {
		t.Fatalf("status after exit rc = %d stdout = %q", r.rc, r.stdout)
	}
}

func TestSafeModeCLIRefusals(t *testing.T) {
	t.Run("enter without confirm", func(t *testing.T) {
		dir := t.TempDir()
		deps, f := newFakeDeps()
		r := runCLI(t, deps, "safe-mode", "-data-dir", dir, "-enter")
		if r.rc == 0 {
			t.Fatal("enter without confirm must refuse")
		}
		if !strings.Contains(r.stderr, "PRECONDITION_REQUIRED") {
			t.Fatalf("stderr = %q, want typed PRECONDITION_REQUIRED", r.stderr)
		}
		if f.apps.calls != 0 {
			t.Fatalf("quiescer calls = %d, want 0", f.apps.calls)
		}
		if _, err := recovery.LoadSafeMode(dir); err != nil {
			t.Fatalf("LoadSafeMode: %v", err)
		}
		if m, _ := recovery.LoadSafeMode(dir); m != nil {
			t.Fatalf("marker written on refusal: %+v", m)
		}
	})

	t.Run("exit while inactive", func(t *testing.T) {
		dir := t.TempDir()
		deps, _ := newFakeDeps()
		r := runCLI(t, deps, "safe-mode", "-data-dir", dir, "-exit", "-confirm")
		if r.rc == 0 {
			t.Fatal("exit while inactive must refuse")
		}
		if !strings.Contains(r.stderr, "DEPENDENCY_BLOCKED") {
			t.Fatalf("stderr = %q, want typed refusal", r.stderr)
		}
	})

	t.Run("seam hard failure surfaces typed", func(t *testing.T) {
		dir := t.TempDir()
		deps, f := newFakeDeps()
		f.apps.err = errs.E(errs.CodeDependencyBlocked, "no container runtime is wired")
		r := runCLI(t, deps, "safe-mode", "-data-dir", dir, "-enter", "-confirm")
		if r.rc == 0 {
			t.Fatal("enter must fail when the seam fails")
		}
		if !strings.Contains(r.stderr, "DEPENDENCY_BLOCKED") {
			t.Fatalf("stderr = %q, want the seam's typed refusal", r.stderr)
		}
		if m, _ := recovery.LoadSafeMode(dir); m != nil {
			t.Fatalf("marker written despite seam failure: %+v", m)
		}
	})
}
