package protection

// restore_toctou_test.go — 恢复执行面 TOCTOU 的确定性竞态钉测(naslo-o6gl):
// 「gate 通过后、执行前(或执行中)组件被换成 symlink」的受控时序,断言
// 写入不逃出 Storage root。受控时序不经真实并发休眠竞速:
//
//   - 场景 A(受理→执行窗口):admission 冻结计划后、handler 直驱前,
//     目标链组件被换名为 symlink → 锚定 walk 第一次前进即 ELOOP typed
//     拒,零写入(引擎抽取日志为证:从未 spawn)。
//   - 场景 B(抽取→发布窗口):fake 引擎物化完成后、返回前在钩子处停车
//     (channel 同步,无竞速),停车期间换名,释放后执行面 spawn 后复验
//     拒绝 → 零发布、外部零写入。
//
// 红的历史:修复前执行面按路径写入(Lstat/MkdirAll/os.Link 全跟随中间
// symlink),场景 A 的换名让 staging 与发布整体落进 symlink 指向的外部
// 树——红输出存档于票 naslo-o6gl。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
	"naslo/internal/operation"
)

// swapToSymlink renames the real directory at path aside and plants a
// symlink at the same name pointing to outside (the attacker's move: a
// component of the frozen target chain is swapped between gate and
// execution). Returns the renamed-aside real path.
func swapToSymlink(t *testing.T, path, outside string) string {
	t.Helper()
	if err := os.Rename(path, path+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	return path + ".bak"
}

// assertOutsideUntouched asserts the external tree carries NOTHING beyond
// the sentinel: no staged bytes, no published bytes, no scratch.
func assertOutsideUntouched(t *testing.T, outside, sentinel string) {
	t.Helper()
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatalf("external tree unreadable: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "sentinel" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("a write escaped the Storage root: external tree holds %v", names)
	}
	b, err := os.ReadFile(sentinel)
	if err != nil || string(b) != "outside" {
		t.Fatalf("external sentinel disturbed: %q err=%v", b, err)
	}
}

// assertEngineNeverRan asserts the extraction face was never spawned.
func assertEngineNeverRan(t *testing.T, f *fixture) {
	t.Helper()
	if calls := f.engine.restoreCalls(); len(calls) != 0 {
		t.Fatalf("engine ran on a hijacked chain: %v", calls)
	}
}

// TestRestoreTargetSwapRefusedBeforeAnyWrite is scenario A: the plan is
// frozen against a real directory tree; before the executor runs, a
// component of the target chain is swapped to a symlink pointing outside
// the Storage root. The anchored face's first walk refuses typed —
// deterministically, zero writes anywhere.
func TestRestoreTargetSwapRefusedBeforeAnyWrite(t *testing.T) {
	for _, tc := range []struct {
		name      string
		targetRel string
		swapRel   string // the component swapped to a symlink (relative to the root)
	}{
		{"final component", "out", "out"},
		{"mid-chain component", "a/b/out", "a/b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			task := f.createTask("toctou", `{}`, `{}`)
			point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
			place := f.targetPlacement(tc.targetRel)

			// Gate passes: admission freezes the plan against the real tree.
			plan, _, _, err := f.svc.BuildRestorePlan(f.t.Context(), point.UID, place, nil)
			if err != nil {
				t.Fatalf("BuildRestorePlan: %v", err)
			}

			// The swap window: gate passed, execution not yet started.
			outside := t.TempDir()
			sentinel := filepath.Join(outside, "sentinel")
			if err := os.WriteFile(sentinel, []byte("outside"), 0o600); err != nil {
				t.Fatal(err)
			}
			swapToSymlink(t, filepath.Join(f.rootDir, filepath.FromSlash(tc.swapRel)), outside)

			// The executor (driven directly — 分步驱动,确定性时序) must
			// refuse at the first anchored walk, before any write. The
			// kernel answers ENOTDIR for a symlink-to-directory behind
			// O_DIRECTORY|O_NOFOLLOW, so the typed word is NOT_FOUND — the
			// same refusal axis files/datapath.go mapOpenErring pins for
			// the identical kernel fact.
			_, rerr := callRestore(f, plan)
			if !errs.Is(rerr, errs.CodeNotFound) {
				t.Fatalf("swapped-chain restore = %v, want NOT_FOUND (typed refusal)", rerr)
			}
			assertEngineNeverRan(t, f)
			assertOutsideUntouched(t, outside, sentinel)
			// The renamed-aside real tree is untouched too: nothing new
			// inside it — no staging scratch, no published bytes. (For the
			// mid-chain swap the subtree below the swap point stays, of
			// course; the walk asserts no NEW staging/publish entries.)
			bak := filepath.Join(f.rootDir, filepath.FromSlash(tc.swapRel)) + ".bak"
			scrubErr := filepath.WalkDir(bak, func(p string, d os.DirEntry, werr error) error {
				if werr != nil {
					return werr
				}
				if d.IsDir() && d.Name() != filepath.Base(bak) && strings.HasPrefix(d.Name(), stagingDirPrefix) {
					t.Fatalf("staging scratch landed in the real tree: %s", p)
				}
				return nil
			})
			if scrubErr != nil {
				t.Fatal(scrubErr)
			}
			// The symlink itself is intact (never followed, never removed).
			fi, err := os.Lstat(filepath.Join(f.rootDir, filepath.FromSlash(tc.swapRel)))
			if err != nil || fi.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("planted symlink disturbed: %v", err)
			}
			// No ledger rows for a refused plan.
			rows, err := PublishedItems(f.t.Context(), f.db, plan.PlanKey)
			if err != nil || len(rows) != 0 {
				t.Fatalf("published rows landed for a refused plan: %d %v", len(rows), err)
			}
		})
	}
}

// TestRestoreStagingSwapDetectedAtEngineDispatch is scenario B (the
// mid-run window): the extraction COMPLETES into the real staging, the
// fake engine parks on its post-materialization hook (channel-synchronized
// — no sleeps, no racing), the target component is swapped during the
// park, and the release lets the executor's post-spawn staging-path
// verification see the hijacked chain: typed refusal, zero publishes,
// zero external writes. (The engine writes by path; the pre/post-spawn
// verification is the anchoring leg of that dispatch — the residual
// mid-spawn window is documented on verifyEngineStagingPath.)
func TestRestoreStagingSwapDetectedAtEngineDispatch(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("toctou-midrun", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("out")
	plan, _, _, err := f.svc.BuildRestorePlan(f.t.Context(), point.UID, place, nil)
	if err != nil {
		t.Fatalf("BuildRestorePlan: %v", err)
	}

	parked, release := f.engine.setAfterRestore()
	outside := t.TempDir()
	sentinel := filepath.Join(outside, "sentinel")
	if err := os.WriteFile(sentinel, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, rerr := callRestore(f, plan)
		done <- rerr
	}()
	<-parked // the extraction has materialized and the executor is parked

	// The swap, inside the deterministic park window.
	realDir := swapToSymlink(t, place.Abs, outside)
	close(release)

	rerr := <-done
	if !errs.Is(rerr, errs.CodeNotFound) {
		t.Fatalf("post-spawn verification of a hijacked chain = %v, want NOT_FOUND (typed refusal)", rerr)
	}
	assertOutsideUntouched(t, outside, sentinel)
	// Nothing published anywhere: the renamed-aside real tree carries only
	// the staging scratch (the extraction's landing), never a published
	// item.
	entries, err := os.ReadDir(realDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != stagingDirName(plan.PlanKey) {
			t.Fatalf("a publish escaped through the hijacked chain: %s", e.Name())
		}
	}
	rows, err := PublishedItems(f.t.Context(), f.db, plan.PlanKey)
	if err != nil || len(rows) != 0 {
		t.Fatalf("published rows landed for a refused run: %d %v", len(rows), err)
	}
}

func newEngineStagingWorkspace(t *testing.T) (*fixture, *restoreWorkspace, string) {
	t.Helper()
	f := newFixture(t)
	ws, err := openRestoreWorkspace(f.t.Context(), fakeRestoreRoots{fixtureRootID: f.rootDir}, fixtureRootID, "parent/out")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ws.close)
	if err := ws.ensureTargetDir(); err != nil {
		t.Fatal(err)
	}
	stagingName := stagingDirName("engine-path-verification")
	if err := ws.ensureStagingDir(stagingName); err != nil {
		t.Fatal(err)
	}
	return f, ws, stagingName
}

// TestVerifyEngineStagingPathMatchesPinnedIdentity pins the normal path
// case: the complete absolute dispatch path resolves to the same directory
// object the workspace holds open.
func TestVerifyEngineStagingPathMatchesPinnedIdentity(t *testing.T) {
	f, ws, _ := newEngineStagingWorkspace(t)
	if err := ws.verifyEngineStagingPath(); err != nil {
		t.Fatalf("verify normal engine staging path: %v", err)
	}
	var st unix.Stat_t
	if err := unix.Stat(ws.engineStagingPath(), &st); err != nil {
		t.Fatalf("stat engine staging path: %v", err)
	}
	if uint64(st.Dev) != ws.staging.dev || uint64(st.Ino) != ws.staging.ino {
		t.Fatalf("dispatch path identity = %d:%d, pinned = %d:%d",
			st.Dev, st.Ino, ws.staging.dev, ws.staging.ino)
	}
	assertEngineNeverRan(t, f)
	if calls := f.engine.batchSpawns(); calls != 0 {
		t.Fatalf("fake engine batch calls = %d, want 0", calls)
	}
}

// TestVerifyEngineStagingPathRejectsIntermediateReplacement checks both
// symlink traversal and same-shape rename replacement. In the symlink case
// the replacement points back to the renamed original tree, so the final
// path still names the pinned staging inode: checking only the final
// dev/ino would incorrectly accept it.
func TestVerifyEngineStagingPathRejectsIntermediateReplacement(t *testing.T) {
	cases := []struct {
		name     string
		install  func(t *testing.T, f *fixture, ws *restoreWorkspace, stagingName, parent, moved string)
		wantCode errs.Code
	}{
		{
			name: "symlink to renamed original",
			install: func(t *testing.T, _ *fixture, ws *restoreWorkspace, _, parent, moved string) {
				if err := os.Rename(parent, moved); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(moved, parent); err != nil {
					t.Fatal(err)
				}
				var st unix.Stat_t
				if err := unix.Stat(ws.engineStagingPath(), &st); err != nil {
					t.Fatalf("dispatch path should still resolve through the intermediate symlink: %v", err)
				}
				if uint64(st.Dev) != ws.staging.dev || uint64(st.Ino) != ws.staging.ino {
					t.Fatalf("renamed path no longer reaches pinned staging: got %d:%d, pinned %d:%d",
						st.Dev, st.Ino, ws.staging.dev, ws.staging.ino)
				}
			},
			wantCode: errs.CodeNotFound,
		},
		{
			name: "same-shape directory replacement",
			install: func(t *testing.T, _ *fixture, _ *restoreWorkspace, stagingName, parent, moved string) {
				if err := os.Rename(parent, moved); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Join(parent, "out", stagingName), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: errs.CodeObservationStale,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, ws, stagingName := newEngineStagingWorkspace(t)
			parent := filepath.Join(f.rootDir, "parent")
			moved := parent + ".renamed"
			tc.install(t, f, ws, stagingName, parent, moved)

			err := ws.verifyEngineStagingPath()
			if !errs.Is(err, tc.wantCode) {
				t.Fatalf("verify replaced engine staging path = %v, want %s", err, tc.wantCode)
			}
			assertEngineNeverRan(t, f)
			if calls := f.engine.batchSpawns(); calls != 0 {
				t.Fatalf("fake engine batch calls = %d, want 0", calls)
			}
		})
	}
}

// TestAnchorFaceRefusesSymlinkShapes pins the anchor primitives' refusal
// matrix without any timing at all: a symlinked root, a symlinked chain
// component, a symlinked probe leaf — every one a typed refusal (or the
// honest no-follow observation), never a follow.
func TestAnchorFaceRefusesSymlinkShapes(t *testing.T) {
	f := newFixture(t)
	root := f.rootDir
	outside := t.TempDir()

	// A symlinked ROOT is refused at the pin (ELOOP → typed).
	if err := os.Symlink(outside, filepath.Join(root, "linked-root")); err != nil {
		t.Fatal(err)
	}
	if _, err := openRestoreRoot(filepath.Join(root, "linked-root")); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("symlinked root = %v, want NOT_FOUND (ENOTDIR behind O_DIRECTORY|O_NOFOLLOW)", err)
	}

	// A symlinked chain component refuses the walk (typed).
	if err := os.Symlink(outside, filepath.Join(root, "jump")); err != nil {
		t.Fatal(err)
	}
	ws, err := openRestoreWorkspace(f.t.Context(), fakeRestoreRoots{fixtureRootID: root}, fixtureRootID, "")
	if err != nil {
		t.Fatal(err)
	}
	defer ws.close()
	if _, err := ws.root.walkOrMkdirFrom(&ws.root.dir, []string{"jump", "deeper"}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("symlinked chain component = %v, want NOT_FOUND (typed refusal)", err)
	}
	// ...and the probe observes the leaf AS a symlink (never follows it).
	st, err := ws.probeRootRel("jump")
	if err != nil {
		t.Fatal(err)
	}
	if !st.Present || !st.IsLink {
		t.Fatalf("probe of a symlink leaf = %+v, want present symlink", st)
	}
	// An escaped ".." segment and a non-plain name refuse before any walk.
	if _, err := ws.root.walkOrMkdirFrom(&ws.root.dir, []string{".."}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("traversal segment = %v, want SCHEMA_INVALID", err)
	}
	// The external tree is untouched by every refusal above.
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("external tree touched: %v %v", entries, err)
	}
}

// TestRestorePlanWithoutAnchorRefused pins the fail-closed leg for plans
// frozen before the anchored execution face: no Storage root anchor in the
// params → typed refusal, zero writes, zero engine spawns (re-plan, never
// a path-based fallback).
func TestRestorePlanWithoutAnchorRefused(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("toctou-legacy", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("out")
	plan, _, _, err := f.svc.BuildRestorePlan(f.t.Context(), point.UID, place, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan.TargetRootID = "" // the pre-anchor params shape
	params, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	op := operation.Operation{ID: "op-legacy", Params: params}
	if _, err := f.svc.handleRestore(f.t.Context(), op); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("anchor-less plan = %v, want SCHEMA_INVALID", err)
	}
	assertEngineNeverRan(t, f)
}

// TestSnapshotRestoreTargetSwapRefused is scenario A over the snapshot
// restore face: the frozen (rootId, rel) target chain is swapped to a
// symlink before execution — the anchored occupied re-scan refuses before
// any write.
func TestSnapshotRestoreTargetSwapRefused(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()
	place := f.targetPlacement("out")

	plan, _, err := f.svc.BuildSnapshotRestorePlan(ctx, snapshotTestSpace, "snap-001", place, false)
	if err != nil {
		t.Fatalf("BuildSnapshotRestorePlan: %v", err)
	}

	outside := t.TempDir()
	sentinel := filepath.Join(outside, "sentinel")
	if err := os.WriteFile(sentinel, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	swapToSymlink(t, place.Abs, outside)

	params, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.handleSnapshotRestore(ctx, operation.Operation{ID: "op-swap", Params: params}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("swapped-chain snapshot restore = %v, want NOT_FOUND (typed refusal)", err)
	}
	assertOutsideUntouched(t, outside, sentinel)
}
