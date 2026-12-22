package contentcore

// resticengine_test.go — 生产适配器装配钉(naslo-nhjh/naslo-a7nf)。
// 域内 fixture/vertical 替身按端口契约包装 ErrReadbackRefuted,只证明
// 域逻辑;生产 resticEngine 的翻译路径此前零测试——本文件把它钉死:
//
//   - 读回否决族(provider 的 RESTIC_HISTORY_UNKNOWN/OBSERVATION_STALE)
//     被适配器 join protection.ErrReadbackRefuted(port.go 契约),域的
//     verify 面据此把否决升级 FAILED 证据行+integrity→DAMAGED,versions
//     面披露 ANCHOR_DRIFT;机制失败不升级(nhjh);
//   - AcceptCapture 在索引 snap.Paths 前拒绝零/多路径快照(零路径在
//     [0] 上 panic 崩整个进程,多路径静默取首条等于锚定半个清单,a7nf)。
//
// 纯翻译腿(无二进制依赖)始终跑;真二进制腿缺席 restic 时 skip 带注记
//(真二进制纪律)。

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/protection"
	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/providers/restic"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// needResticTest skips the real-binary legs with a note when the engine
// binary is not provisioned (protection/vertical_test.go 同款)。
func needResticTest(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic binary not available (真二进制装配腿缺席:纯翻译腿已由 TestReadbackRefutedTranslationFamilies 覆盖)")
	}
}

// newTestRepo opens a real initialized repository over one fresh source
// tree (the vertical harness shape) and returns the production engine.
func newTestRepo(t *testing.T) (dir, source string, repo *restic.Repo, engine resticEngine) {
	t.Helper()
	dir = t.TempDir()
	source = filepath.Join(dir, "data")
	if err := os.MkdirAll(filepath.Join(source, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "a.txt"), []byte("content-a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "sub", "b.txt"), []byte("content-b"), 0o600); err != nil {
		t.Fatal(err)
	}
	repoDir := filepath.Join(dir, "repo")
	r, err := restic.New(restic.Config{Location: repoDir, Password: "naslo-resticengine-test"})
	if err != nil {
		t.Fatalf("restic.New: %v", err)
	}
	ctx := t.Context()
	if _, err := r.LockVersion(ctx); err != nil {
		t.Fatalf("LockVersion: %v", err)
	}
	if _, err := r.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return dir, source, r, resticEngine{repo: r}
}

// TestReadbackRefutedTranslationFamilies 钉翻译的纯腿(无二进制依赖):
// provider 纯函数产出的真否决族要包 ErrReadbackRefuted;机制失败类
// (观察到的非零退出、普通错误)原样透传;nil 传递 nil。
func TestReadbackRefutedTranslationFamilies(t *testing.T) {
	const tag = "naslo:point:bpt-refuted-translation"
	wantID := strings.Repeat("ab", 32)

	// tag 重读缺席(provider 纯函数的真实 CodeHistoryUnknown)。
	_, absentErr := restic.SelectSnapshotByTag(nil, tag, wantID)
	if absentErr == nil || !errs.Is(absentErr, restic.CodeHistoryUnknown) {
		t.Fatalf("fixture: SelectSnapshotByTag(nil) = %v, want RESTIC_HISTORY_UNKNOWN", absentErr)
	}
	wrapped := readbackRefuted(absentErr)
	if !errors.Is(wrapped, protection.ErrReadbackRefuted) {
		t.Fatalf("absent tag re-list must carry ErrReadbackRefuted, got %v", wrapped)
	}
	if !errs.Is(wrapped, restic.CodeHistoryUnknown) {
		t.Fatalf("join must keep the provider fact inspectable, got %v", wrapped)
	}

	// digest 漂移臂:完整纯管线重推导,锚不符 → 同族升级。
	_, driftErr := restic.VerifyReadback(
		[]restic.Snapshot{{ID: wantID, Tags: []string{tag}, Paths: []string{"/srv/data"}}},
		tag, wantID,
		[]restic.LsEntry{{Path: "/srv/data/a.txt", Name: "a.txt", Type: "file", Size: 9}},
		strings.Repeat("0", 64))
	if driftErr == nil || !errs.Is(driftErr, restic.CodeHistoryUnknown) {
		t.Fatalf("fixture: drifted VerifyReadback = %v, want RESTIC_HISTORY_UNKNOWN", driftErr)
	}
	if wrapped := readbackRefuted(driftErr); !errors.Is(wrapped, protection.ErrReadbackRefuted) {
		t.Fatalf("digest drift must carry ErrReadbackRefuted, got %v", wrapped)
	}

	// OBSERVATION_STALE 同属否决族(lrj.3 分类)。
	stale := errs.E(errs.CodeObservationStale, "probe: read-back stale")
	if wrapped := readbackRefuted(stale); !errors.Is(wrapped, protection.ErrReadbackRefuted) {
		t.Fatalf("OBSERVATION_STALE must carry ErrReadbackRefuted, got %v", wrapped)
	}

	// 机制失败不升级:观察到的非零退出与普通错误原样透传。
	exitObserved := &restic.ExitError{Class: "restic.ls", Code: 1, Stderr: "engine leg failed"}
	if got := readbackRefuted(exitObserved); !errors.Is(got, exitObserved) || errors.Is(got, protection.ErrReadbackRefuted) {
		t.Fatalf("observed non-zero exit must pass through unwrapped, got %v", got)
	}
	plain := errors.New("mechanism: io broke")
	if got := readbackRefuted(plain); got != plain {
		t.Fatalf("plain mechanism error must pass through, got %v", got)
	}
	if got := readbackRefuted(nil); got != nil {
		t.Fatalf("nil must stay nil, got %v", got)
	}
}

// TestResticEngineReadbackRefutedWrapsAnchor(nhjh 红测):漂移锚上的
// 生产引擎读回必须以 ErrReadbackRefuted 证据类返回——修前生产适配器
// 原样透传 provider 的 CodeHistoryUnknown,域一切否决按机制失败处理。
func TestResticEngineReadbackRefutedWrapsAnchor(t *testing.T) {
	needResticTest(t)
	_, source, _, engine := newTestRepo(t)
	ctx := t.Context()
	tag := "naslo:point:bpt-nhjh-anchor"

	facts, err := engine.Capture(ctx, source, tag)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	readback, err := engine.AcceptCapture(ctx, tag, facts.SnapshotID)
	if err != nil {
		t.Fatalf("AcceptCapture: %v", err)
	}

	// 漂移锚:重推导会完成但 digest 与验收锚不符。
	driftedAnchor := strings.Repeat("0", 64)
	verr := engine.VerifyAnchored(ctx, tag, facts.SnapshotID, driftedAnchor)
	if !errors.Is(verr, protection.ErrReadbackRefuted) {
		t.Fatalf("VerifyAnchored over a drifted anchor must carry ErrReadbackRefuted, got %v", verr)
	}
	if !errs.Is(verr, restic.CodeHistoryUnknown) {
		t.Fatalf("the provider refutation fact must stay inspectable, got %v", verr)
	}
	_, aerr := engine.AnchoredItems(ctx, tag, facts.SnapshotID, driftedAnchor)
	if !errors.Is(aerr, protection.ErrReadbackRefuted) {
		t.Fatalf("AnchoredItems over a drifted anchor must carry ErrReadbackRefuted, got %v", aerr)
	}

	// 对照臂:真锚静默通过(升级只发生在否决上)。
	if err := engine.VerifyAnchored(ctx, tag, facts.SnapshotID, readback.ManifestDigest); err != nil {
		t.Fatalf("VerifyAnchored over the real anchor: %v", err)
	}
}

// TestAcceptCaptureRefusesMultiPathSnapshot(a7nf 红测):手工塞多源备份
// 的仓库读回出多路径快照时,验收清单没有唯一捕获根——typed 拒绝,绝不
// 静默取首条当根。零路径(读回 JSON paths 空数组)走同一长度门,不再
// 索引 panic。修前:AcceptCapture 无门,静默派生 over snap.Paths[0]。
func TestAcceptCaptureRefusesMultiPathSnapshot(t *testing.T) {
	needResticTest(t)
	dir, _, repo, engine := newTestRepo(t)
	ctx := t.Context()
	tag := "naslo:point:bpt-a7nf-multi"

	// 直接驱真二进制制造一个双源快照(多源 backup 是 restic 原生形态;
	// provider 的 Backup 面只收单源,这个仓库形状只能来自手工操作——
	// 恰是票面场景)。
	srcA := filepath.Join(dir, "multi-a")
	srcB := filepath.Join(dir, "multi-b")
	for _, p := range []struct{ dir, name string }{{srcA, "a.txt"}, {srcB, "b.txt"}} {
		if err := os.MkdirAll(p.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.dir, p.name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	resticPath, err := exec.LookPath("restic")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, resticPath, "-r", repo.Location(), "--tag", tag, "backup", srcA, srcB)
	cmd.Env = append(os.Environ(), "RESTIC_PASSWORD=naslo-resticengine-test")
	if out, cerr := cmd.CombinedOutput(); cerr != nil {
		t.Fatalf("stage multi-source snapshot: %v (%s)", cerr, out)
	}

	snaps, err := repo.Snapshots(ctx, []string{tag})
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 || len(snaps[0].Paths) != 2 {
		t.Fatalf("fixture: tagged snapshots = %+v, want exactly one 2-path snapshot", snaps)
	}
	if _, err := engine.AcceptCapture(ctx, tag, snaps[0].ID); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("AcceptCapture over a %d-path snapshot = %v, want typed SCHEMA_INVALID (清单在唯一捕获根上派生)", len(snaps[0].Paths), err)
	}
}

// ---- 全链装配钉:生产适配器否决 → 域升级(nhjh) --------------------------

// newProtectionAssembly wires the REAL production engine into the domain
// service over a real repository (protection/vertical_test.go 的装配形状,
// 引擎换成生产 resticEngine 本体)。
func newProtectionAssembly(t *testing.T) (*restic.Repo, *protection.Service, *operation.Runner, *sqlite.DB, string) {
	t.Helper()
	_, source, repo, engine := newTestRepo(t)
	db := testutil.OpenControlClone(t)
	t.Cleanup(func() { db.Close() })
	svc, err := protection.NewService(db, engine, protection.Config{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		runner.Stop(context.Background())
		cancel()
	})
	if err := runner.Start(ctx); err != nil {
		t.Fatalf("runner.Start: %v", err)
	}
	return repo, svc, runner, db, source
}

// waitAssemblyTerminal polls the runner until the operation is terminal.
func waitAssemblyTerminal(t *testing.T, runner *operation.Runner, opID string) operation.Operation {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		op, err := runner.Get(context.Background(), opID)
		if err != nil {
			t.Fatalf("runner.Get: %v", err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("operation %s never reached a terminal state", opID)
	return operation.Operation{}
}

// runPointOf extracts the ledger row of one manual run.
func runPointOf(t *testing.T, db *sqlite.DB, op operation.Operation) protection.RecoveryPoint {
	t.Helper()
	var p struct {
		RunKey string `json:"runKey"`
	}
	if err := json.Unmarshal(op.Params, &p); err != nil {
		t.Fatal(err)
	}
	point, found, err := protection.PointByRunKey(context.Background(), db, p.RunKey)
	if err != nil || !found {
		t.Fatalf("point for run %s: found=%v err=%v", p.RunKey, found, err)
	}
	return point
}

// captureOneRun drives one full production capture (submit → capture →
// read-back acceptance → anchored ledger row).
func captureOneRun(t *testing.T, svc *protection.Service, runner *operation.Runner, db *sqlite.DB, taskUID string) protection.RecoveryPoint {
	t.Helper()
	op, err := svc.SubmitRun(context.Background(), "usr-nhjh-assembly", taskUID)
	if err != nil {
		t.Fatalf("SubmitRun: %v", err)
	}
	done := waitAssemblyTerminal(t, runner, op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("run landed %s (%s)", done.State, done.ErrorMessage)
	}
	return runPointOf(t, db, done)
}

// TestProductionEngineRefutationUpgradesDamaged(nhjh 装配钉):快照被
// 外部删除后跑 CONTENT_METADATA 验证——生产适配器的否决必须被域升级为
// FAILED 证据行 + integrity→DAMAGED。修前:否决按机制失败处理,操作
// 整体 FAILED、证据行不落、integrity 永不动。
func TestProductionEngineRefutationUpgradesDamaged(t *testing.T) {
	needResticTest(t)
	repo, svc, runner, db, source := newProtectionAssembly(t)
	ctx := t.Context()
	task, err := protection.CreateTask(ctx, db, protection.TaskSpec{
		Name: "nhjh-assembly", Source: source, Target: repo.Location(),
		ScheduleJSON:  []byte(`{}`),
		RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	point := captureOneRun(t, svc, runner, db, task.UID)

	// 外部消失:绕过域 GC 直接 forget(用户在 Naslo 外手删的形状)。
	if _, err := repo.Forget(ctx, []string{point.SnapshotID}); err != nil {
		t.Fatalf("external forget: %v", err)
	}

	vop, err := svc.SubmitVerify(ctx, "usr-nhjh-assembly", point.UID, protection.VerifyLevelContentMetadata)
	if err != nil {
		t.Fatalf("SubmitVerify: %v", err)
	}
	done := waitAssemblyTerminal(t, runner, vop.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("refuted verify landed %s (%s); the read-back COMPLETED and concluded — a fabricated mechanism crash hides concrete evidence", done.State, done.ErrorMessage)
	}
	var result struct {
		Outcome       string `json:"outcome"`
		IntegrityNote string `json:"integrityNote"`
		Reason        string `json:"reason"`
	}
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Outcome != protection.VerifyOutcomeFailed {
		t.Fatalf("verify outcome = %q, want FAILED", result.Outcome)
	}
	if !strings.Contains(result.IntegrityNote, "DAMAGED") {
		t.Fatalf("integrity note = %q, want the DAMAGED upgrade disclosed", result.IntegrityNote)
	}
	ev, found, err := protection.LatestVerifyEvidence(ctx, db, point.UID, protection.VerifyLevelContentMetadata)
	if err != nil || !found || ev.Outcome != protection.VerifyOutcomeFailed {
		t.Fatalf("verify evidence: found=%v outcome=%s err=%v (want the FAILED evidence row)", found, ev.Outcome, err)
	}
	after, found, err := protection.PointByRunKey(ctx, db, point.RunKey)
	if err != nil || !found {
		t.Fatalf("re-read point: found=%v err=%v", found, err)
	}
	if after.Integrity != protection.PointIntegrityDamaged {
		t.Fatalf("point integrity = %s, want DAMAGED", after.Integrity)
	}
}

// TestProductionEngineRefutationDisclosesAnchorDrift(nhjh 装配钉,
// versions 面):外部消失的点在统一文件历史上按 ANCHOR_DRIFT 披露为
// 非条目,而不是把整个版本历史查询打失败。修前:AnchoredItems 的否决
// 不带 ErrReadbackRefuted,versions.go 把它折成硬错误。
func TestProductionEngineRefutationDisclosesAnchorDrift(t *testing.T) {
	needResticTest(t)
	repo, svc, runner, db, source := newProtectionAssembly(t)
	ctx := t.Context()
	task, err := protection.CreateTask(ctx, db, protection.TaskSpec{
		Name: "nhjh-versions", Source: source, Target: repo.Location(),
		ScheduleJSON:  []byte(`{}`),
		RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	point := captureOneRun(t, svc, runner, db, task.UID)

	if _, err := repo.Forget(ctx, []string{point.SnapshotID}); err != nil {
		t.Fatalf("external forget: %v", err)
	}

	versions, err := svc.ObjectVersions(ctx, filepath.Join(source, "a.txt"), "", "")
	if err != nil {
		t.Fatalf("ObjectVersions over an externally deleted point must disclose, not fail: %v", err)
	}
	drift := false
	for _, n := range versions.Notes {
		if n.Ref == point.UID && n.Reason == protection.VersionNoteAnchorDrift {
			drift = true
		}
	}
	if !drift {
		t.Fatalf("notes = %+v, want the point disclosed as ANCHOR_DRIFT", versions.Notes)
	}
	for _, v := range versions.Versions {
		if v.Name == point.UID {
			t.Fatalf("a refuted point must not produce a version entry: %+v", v)
		}
	}
}
