package protection

// vertical_test.go — 真二进制竖切(真 restic 纪律:解析/验收面必须配真
// 实二进制跑通,缺席 t.Skip 带注记)。真 restic.Repo 经测试内适配器
// 满足本域的 Engine 端口——生产装配(cmd/nasd,naslo-1hp)注入的正是
// 这个形状的适配器;竖切同时钉住:
//
//   - 手动运行全链:任务受理 → 捕获 → tag 重读 + 清单重推导 + digest
//     锚定落账;
//   - 锚定 digest 在后续 VerifyAnchored 重推导中稳定(§8.1"还是那个点");
//   - 保留 GC 全链:决策冻结 → 真 forget → 事后重列 → 账本 REMOVED;
//   - 受损点不充数不成为删除候选(integrity 轴对真仓库的语义)。
//
// adopt/resume 的引擎侧臂已在 service_test 由假驱动覆盖(真二进制的
// 捕获原子性由 restic 自己的锁/journal 语义承担,providers/restic 的
// 竖切已钉)。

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

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/providers/restic"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// resticAdapter is the assembly-shape adapter: restic.Repo → Engine. It is
// the exact shape cmd/nasd will wire (naslo-1hp); living here keeps the
// port honest against the real provider without a production dependency
// from the domain on the provider.
type resticAdapter struct {
	repo *restic.Repo
}

// RepositoryLocation 披露真实仓库位置(naslo-mjeb):竖切与生产 resticEngine
// 同形——provider 的 Location 面原样上端口。
func (a resticAdapter) RepositoryLocation() string { return a.repo.Location() }

func (a resticAdapter) FindByTag(ctx context.Context, tag string) (string, bool, error) {
	snaps, err := a.repo.Snapshots(ctx, []string{tag})
	if err != nil {
		return "", false, err
	}
	var found []restic.Snapshot
	for _, s := range snaps {
		for _, t := range s.Tags {
			if t == tag {
				found = append(found, s)
				break
			}
		}
	}
	switch len(found) {
	case 0:
		return "", false, nil
	case 1:
		return found[0].ID, true, nil
	default:
		return "", false, errs.E(errs.CodeObservationStale,
			"more than one snapshot carries the point tag; the read-back is ambiguous", "tag", tag)
	}
}

func (a resticAdapter) Capture(ctx context.Context, source, tag string) (CaptureFacts, error) {
	receipt, err := a.repo.Backup(ctx, source, []string{tag})
	facts := CaptureFacts{
		SnapshotID:          receipt.SnapshotID,
		FilesNew:            receipt.FilesNew,
		FilesChanged:        receipt.FilesChanged,
		FilesUnmodified:     receipt.FilesUnmodified,
		TotalFilesProcessed: receipt.TotalFilesProcessed,
		TotalBytesProcessed: receipt.TotalBytesProcessed,
		DataAdded:           receipt.DataAdded,
	}
	if err != nil {
		if errors.Is(err, restic.ErrSourceErrors) {
			// 双事实: the receipt is valid AND the source errors travel.
			facts.SourceErrors = true
			return facts, errors.Join(ErrSourceErrors, err)
		}
		return CaptureFacts{}, err
	}
	return facts, nil
}

func (a resticAdapter) AcceptCapture(ctx context.Context, tag, wantID string) (ReadbackFacts, error) {
	snaps, err := a.repo.Snapshots(ctx, []string{tag})
	if err != nil {
		return ReadbackFacts{}, err
	}
	snap, err := restic.SelectSnapshotByTag(snaps, tag, wantID)
	if err != nil {
		return ReadbackFacts{}, err
	}
	entries, err := a.repo.Ls(ctx, snap.ID)
	if err != nil {
		return ReadbackFacts{}, err
	}
	m, err := restic.DeriveManifest(snap.Paths[0], entries)
	if err != nil {
		return ReadbackFacts{}, err
	}
	return ReadbackFacts{SnapshotID: snap.ID, Root: m.Root, ManifestDigest: m.Digest(), Items: len(m.Items)}, nil
}

func (a resticAdapter) VerifyAnchored(ctx context.Context, tag, wantID, anchorDigest string) error {
	_, err := a.repo.Readback(ctx, tag, wantID, anchorDigest)
	if err != nil {
		// A completed read-back that refuted the anchor (absent/ambiguous
		// tag re-list, digest drift) is the CONCRETE-evidence class the
		// verify flow upgrades; everything else stays a mechanism failure.
		// The provider marks the refuted class RESTIC_HISTORY_UNKNOWN /
		// OBSERVATION_STALE (lrj.3 classification).
		if errs.Is(err, restic.CodeHistoryUnknown) || errs.Is(err, errs.CodeObservationStale) {
			return errors.Join(ErrReadbackRefuted, err)
		}
		return err
	}
	return err
}

func (a resticAdapter) PresentSnapshots(ctx context.Context) (map[string]bool, error) {
	snaps, err := a.repo.Snapshots(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(snaps))
	for _, s := range snaps {
		out[s.ID] = true
	}
	return out, nil
}

func (a resticAdapter) Remove(ctx context.Context, ids []string) (RemovalReceipt, error) {
	receipt, err := a.repo.Forget(ctx, ids)
	if err != nil {
		// A killed forget is EXEC_UNCERTAIN-typed in the provider; the
		// assembly adapter must translate it to ErrUncertain (the contract
		// the interrupted seal consumes). The vertical never scripts a kill;
		// other failures pass through typed.
		return RemovalReceipt{}, err
	}
	return RemovalReceipt{Removed: receipt.Removed, StillPresent: receipt.StillPresent}, nil
}

// needRestic skips the real-binary legs with a note (真二进制纪律).
func needRestic(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic binary not available (真二进制竖切缺席:解析/验收面已由 providers/restic 竖切与假驱动表覆盖)")
	}
}

func TestProtectionVerticalRealRestic(t *testing.T) {
	needRestic(t)
	ctx := context.Background()
	dir := t.TempDir()

	// Real source tree + real repository.
	source := filepath.Join(dir, "data")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"a.txt", "b.txt", "sub/c.txt"} {
		p := filepath.Join(source, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Repeat("content-", i+1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repoDir := filepath.Join(dir, "repo")
	engine, err := restic.New(restic.Config{Location: repoDir, Password: "naslo-vertical-password"})
	if err != nil {
		t.Fatalf("restic.New: %v", err)
	}
	if _, err := engine.LockVersion(ctx); err != nil {
		t.Fatalf("LockVersion: %v", err)
	}
	if _, err := engine.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}
	adapter := resticAdapter{repo: engine}

	// Domain over the REAL engine.
	db := testutil.OpenControlClone(t)
	defer db.Close()
	svc, err := NewService(db, adapter, Config{})
	if err != nil {
		t.Fatal(err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	rctx, rcancel := context.WithCancel(context.Background())
	defer rcancel()
	if err := runner.Start(rctx); err != nil {
		t.Fatal(err)
	}
	defer runner.Stop(context.Background())

	task, err := CreateTask(ctx, db, TaskSpec{
		Name: "vertical", Source: source, Target: repoDir,
		ScheduleJSON:  []byte(`{}`), // manual-only: the run admissions below drive it
		RetentionJSON: []byte(`{"keepLast":1}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Three manual runs: each captures, accepts (read-back derivation) and
	// anchors a recovery point.
	points := make([]RecoveryPoint, 0, 3)
	for i := 0; i < 3; i++ {
		op, err := svc.SubmitRun(ctx, "usr-gzhd-vertical", task.UID)
		if err != nil {
			t.Fatalf("SubmitRun %d: %v", i, err)
		}
		done := waitVerticalTerminal(t, runner, op.ID)
		if done.State != operation.StateSucceeded {
			t.Fatalf("run %d landed %s (%s)", i, done.State, done.ErrorMessage)
		}
		var result runResult
		if err := decodeVerticalResult(done.Result, &result); err != nil {
			t.Fatal(err)
		}
		if result.Adopted || result.AlreadyAccepted || result.SourceErrors {
			t.Fatalf("run %d result flags wrong: %+v", i, result)
		}
		point, found, err := PointByRunKey(ctx, db, pointRunKeyOf(done, result))
		if err != nil || !found {
			t.Fatalf("run %d point: found=%v err=%v", i, found, err)
		}
		points = append(points, point)
		// The anchor is stable against the REAL repository (§8.1 还是最那个点).
		if err := adapter.VerifyAnchored(ctx, point.Tag, point.SnapshotID, point.ManifestDigest); err != nil {
			t.Fatalf("run %d anchored digest does not re-derive: %v", i, err)
		}
	}
	// The three snapshots are all present before retention.
	present, err := adapter.PresentSnapshots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range points {
		if !present[p.SnapshotID] {
			t.Fatalf("point %s missing from the repository before GC", p.SnapshotID)
		}
	}

	// Retention: keepLast=1 → the two oldest points are the decided set.
	gc, err := svc.SubmitGC(ctx, task.UID)
	if err != nil {
		t.Fatalf("SubmitGC: %v", err)
	}
	done := waitVerticalTerminal(t, runner, gc.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("GC landed %s (%s)", done.State, done.ErrorMessage)
	}
	oldest, kept := points[0], points[2]
	assertVerticalRemoved(t, db, oldest.RunKey)
	assertVerticalRemoved(t, db, points[1].RunKey)
	assertVerticalActive(t, db, kept.RunKey)

	// The repository really holds exactly the kept snapshot now.
	present, err = adapter.PresentSnapshots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(present) != 1 || !present[kept.SnapshotID] {
		t.Fatalf("repository end state wrong: %d snapshots", len(present))
	}
	if err := adapter.VerifyAnchored(ctx, kept.Tag, kept.SnapshotID, kept.ManifestDigest); err != nil {
		t.Fatalf("kept point anchor broken: %v", err)
	}

	// 受损点不充数不成为删除候选, real-world semantics: mark the kept point
	// damaged (a check face's fact) — GC must refuse to form candidates.
	if _, err := MarkIntegrity(ctx, db, task.UID, kept.SnapshotID, PointIntegrityDamaged); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SubmitGC(ctx, task.UID); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("SubmitGC over a damaged-only point = %v, want PRECONDITION_REQUIRED", err)
	}
	assertVerticalActive(t, db, kept.RunKey)
}

func waitVerticalTerminal(t *testing.T, runner *operation.Runner, opID string) operation.Operation {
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

func decodeVerticalResult(raw []byte, v *runResult) error {
	return json.Unmarshal(raw, v)
}

func pointRunKeyOf(op operation.Operation, result runResult) string {
	var p runParams
	_ = json.Unmarshal(op.Params, &p)
	return p.RunKey
}

func requireVerticalState(t *testing.T, db *sqlite.DB, runKey, state, accessibility string) {
	t.Helper()
	point, found, err := PointByRunKey(context.Background(), db, runKey)
	if err != nil || !found {
		t.Fatalf("point %s: found=%v err=%v", runKey, found, err)
	}
	if point.State != state || point.Accessibility != accessibility {
		t.Fatalf("point %s axes = %s/%s, want %s/%s", runKey, point.State, point.Accessibility, state, accessibility)
	}
}

func assertVerticalRemoved(t *testing.T, db *sqlite.DB, runKey string) {
	t.Helper()
	requireVerticalState(t, db, runKey, PointStateRemoved, PointAccessibilityMissing)
}

func assertVerticalActive(t *testing.T, db *sqlite.DB, runKey string) {
	t.Helper()
	requireVerticalState(t, db, runKey, PointStateActive, PointAccessibilityPresent)
}
