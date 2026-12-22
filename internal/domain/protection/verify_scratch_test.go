package protection

// verify_scratch_test.go — naslo-ty9o 的钉测(protection 侧):
// RESTORE_DRILL 的抽取树落装配注入的 scratch 根、抽取前过空间预算、
// 未接线装配 typed 拒绝(fail-closed);SIGKILL 遗留(创建成功、defer
// RemoveAll 永不执行——崩溃不走优雅退出路径)由 boot 清点按前缀+属主
// 回收。崩溃形状不经真实进程死亡模拟:「抽取树已创建 + 清理不执行」与
// SIGKILL 留下的世界逐字节相同,铸造入口与生产代码同式
// (os.MkdirTemp(scratch, drillScratchPrefix))。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// newBareDrillService 装配一个不接任何 Enable* 端口的 Service + 独立
// runner(未接线装配的最小形状;与 fixture 分库,互不抢排)。
func newBareDrillService(t *testing.T) (*Service, *fakeEngine, *operation.Runner) {
	t.Helper()
	db := testutil.OpenControlClone(t)
	engine := newFakeEngine()
	svc, err := NewService(db, engine, Config{PollInterval: time.Hour})
	if err != nil {
		t.Fatalf("NewService: %v", err)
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
	t.Cleanup(func() {
		runner.Stop(context.Background())
		cancel()
		db.Close()
	})
	return svc, engine, runner
}

// seedDrillablePoint 内联 fixture.seedRestorablePoint 的最小形状(裸
// Service 没有 fixture 方法面)。
func seedDrillablePoint(t *testing.T, ctx context.Context, engine *fakeEngine, db *sqlite.DB, runKey string) RecoveryPoint {
	t.Helper()
	task, err := CreateTask(ctx, db, TaskSpec{
		Name: "drill-scratch", Source: "/srv/data", Target: "/backup/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	tag := TagFor(PointUIDFor(runKey))
	id := engine.seedIDFor(runKey)
	engine.seedArtifact(tag, id)
	digest := engine.registerManifest(tag, id, "/fake/source", defaultRestoreItems())
	point, err := RecordAccepted(ctx, db, AcceptedPoint{
		TaskUID:        task.UID,
		RunKey:         runKey,
		SnapshotID:     id,
		ManifestRoot:   "/fake/source",
		ManifestDigest: digest,
		ReceiptJSON:    `{"snapshotId":"` + id + `"}`,
		CapturedAt:     time.Now(),
	})
	if err != nil {
		t.Fatalf("RecordAccepted: %v", err)
	}
	return point
}

// waitDrillTerminal 轮询到终态。
func waitDrillTerminal(t *testing.T, runner *operation.Runner, opID string) operation.Operation {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		op, err := runner.Get(context.Background(), opID)
		if err != nil {
			t.Fatalf("runner.Get: %v", err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("operation %s never reached a terminal state", opID)
	return operation.Operation{}
}

// TestVerifyDrillRequiresWiredScratch 钉 fail-closed 裁决:未注入 drill
// scratch 根的装配,RESTORE_DRILL typed 拒绝(DRILL_SCRATCH_NOT_WIRED),
// 零抽取(引擎不见任何 drill 调用)。
func TestVerifyDrillRequiresWiredScratch(t *testing.T) {
	svc, engine, runner := newBareDrillService(t)
	ctx := context.Background()
	point := seedDrillablePoint(t, ctx, engine, svc.db, "bpt-drill-ty9o-unwired")

	op, err := svc.SubmitVerify(ctx, "usr-ty9o", point.UID, VerifyLevelRestoreDrill)
	if err != nil {
		t.Fatalf("SubmitVerify: %v", err)
	}
	final := waitDrillTerminal(t, runner, op.ID)
	if final.State != operation.StateFailed {
		t.Fatalf("drill without scratch must fail, got %s (err=%s)", final.State, final.ErrorMessage)
	}
	if !strings.Contains(final.ErrorMessage, ReasonDrillScratchNotWired) {
		t.Fatalf("refusal must carry the wiring fact %s, got %q", ReasonDrillScratchNotWired, final.ErrorMessage)
	}
	if calls := engine.drillCalls(); len(calls) != 0 {
		t.Fatalf("unwired scratch must refuse before any extraction, calls=%v", calls)
	}
}

// TestVerifyDrillBudgetRefusesBeforeExtraction 钉票面验收场景②:覆盖
// 清单字节总和超过 scratch 根空闲空间时,抽取前 typed 拒绝
// (PAYLOAD_TOO_LARGE,files 归档 spool 同款词汇)——不落证据、不动
// integrity(机制性不足不是内容证据)、零抽取。超大尺寸清单(远超任何
// 真实空闲空间)使判定确定性成立,不靠填盘。
func TestVerifyDrillBudgetRefusesBeforeExtraction(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("drill-budget", `{}`, `{}`)
	runKey := task.UID + "@manual-v1"
	tag := TagFor(PointUIDFor(runKey))
	id := f.engine.seedIDFor(runKey)
	f.engine.seedArtifact(tag, id)
	over := []ManifestItem{
		{RelativePath: "huge.bin", Type: "file", Size: int64(1) << 62},
		{RelativePath: "sub", Type: "dir", Size: 0},
	}
	digest := f.engine.registerManifest(tag, id, "/fake/source", over)
	point, err := RecordAccepted(f.t.Context(), f.db, AcceptedPoint{
		TaskUID:        task.UID,
		RunKey:         runKey,
		SnapshotID:     id,
		ManifestRoot:   "/fake/source",
		ManifestDigest: digest,
		ReceiptJSON:    `{"snapshotId":"` + id + `"}`,
		CapturedAt:     time.Now(),
	})
	if err != nil {
		t.Fatalf("RecordAccepted: %v", err)
	}

	done := mustVerify(f, point.UID, VerifyLevelRestoreDrill)
	if done.State != operation.StateFailed {
		t.Fatalf("over-budget drill must fail before extraction, got %s (err=%s)", done.State, done.ErrorMessage)
	}
	if !strings.Contains(done.ErrorMessage, "PAYLOAD_TOO_LARGE") {
		t.Fatalf("refusal must carry PAYLOAD_TOO_LARGE, got %q", done.ErrorMessage)
	}
	if calls := f.engine.drillCalls(); len(calls) != 0 {
		t.Fatalf("over-budget drill must refuse before any extraction, calls=%v", calls)
	}
	// 机制性不足不落证据、不动 integrity(NX-0476 producer 纪律)。
	if _, found, err := LatestVerifyEvidence(f.t.Context(), f.db, point.UID, VerifyLevelRestoreDrill); err != nil || found {
		t.Fatalf("budget refusal must land no evidence row: found=%v err=%v", found, err)
	}
	requireIntegrity(f, point, PointIntegrityHealthy)
}

// TestDrillScratchCrashLeftoverSweptOnBoot 钉票面验收场景①(protection
// 侧):抽取树铸造成功后清理永不执行(崩溃形状),boot 清点按前缀+属主
// 回收,无残留;非本前缀/非常规条目不在清点面内,原样存活。
func TestDrillScratchCrashLeftoverSweptOnBoot(t *testing.T) {
	scratch := t.TempDir()
	// 崩溃形状:与生产 verifyRestoreDrill 同式的铸造入口,此后 defer
	// RemoveAll 永不执行。
	leftover, err := os.MkdirTemp(scratch, drillScratchPrefix)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(filepath.Base(leftover), drillScratchPrefix) || filepath.Dir(leftover) != scratch {
		t.Fatalf("drill tree landed at %s, want directly under %s with prefix %s", leftover, scratch, drillScratchPrefix)
	}
	// 清点面纪律的对照物:异前缀目录、同前缀文件(抽取树按构造恒为目录)
	// 都不归本清点。
	keeper := filepath.Join(scratch, "naslo-other-dir")
	if err := os.Mkdir(keeper, 0o700); err != nil {
		t.Fatal(err)
	}
	prefixFile := filepath.Join(scratch, drillScratchPrefix+"not-a-dir")
	if err := os.WriteFile(prefixFile, []byte("stay"), 0o600); err != nil {
		t.Fatal(err)
	}

	removed, err := SweepDrillScratch(scratch)
	if err != nil {
		t.Fatalf("SweepDrillScratch: %v", err)
	}
	if removed != 1 {
		t.Fatalf("sweep removed %d entries, want exactly the one drill tree", removed)
	}
	if _, err := os.Lstat(leftover); !os.IsNotExist(err) {
		t.Fatalf("drill leftover survived the boot sweep: %v", err)
	}
	if _, err := os.Lstat(keeper); err != nil {
		t.Fatalf("unrelated directory must survive the sweep: %v", err)
	}
	if _, err := os.Lstat(prefixFile); err != nil {
		t.Fatalf("non-directory entry with the prefix is not sweep material and must stay: %v", err)
	}
}

// TestSweepDrillScratchRequiresRoot 钉空根的 typed 拒绝(装配 bug,不是
// 空答案)。
func TestSweepDrillScratchRequiresRoot(t *testing.T) {
	if _, err := SweepDrillScratch(""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty scratch root must refuse typed SCHEMA_INVALID, got %v", err)
	}
}
