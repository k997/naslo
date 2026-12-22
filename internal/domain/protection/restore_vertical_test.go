package protection

// restore_vertical_test.go — 恢复/验证的真二进制竖切(真 restic 纪律,
// naslo-lrj.3 验收:restic restore 真跑,恢复到临时目录)。真 restic.Repo
// 经 resticAdapter(vertical_test.go 的装配形状适配器)的扩展方法满足
// 新端口动词;竖切同时钉住(实机观测,0.19.1):
//
//   - restore 布局 = 目标 + 完整绝对源路径(handler 的暂存算术与真引擎
//     一致),--include 精确路径抽取会建全父链;
//   - 真 restore 全链:锚定点 → 计划 → 批抽取(一次 spawn,批量动词
//     naslo-267)+逐 item 发布 → 账本 4 行 → 目标字节与源一致(空目录
//     也在);批 vs 逐项两条路径的最终盘面逐字节等价
//     (TestRestoreBatchEquivalenceRealRestic);
//   - verify 两级在真仓库上:CONTENT_METADATA(锚定重推导)与
//     RESTORE_DRILL(整树抽取+逐 item 读回)都 PASSED,证据落账;
//   - 冲突 FAIL 在真世界成立:向已有内容的目标窄选集重恢复 → typed
//     冲突,目标字节不动;
//   - 快照被 forget 后(锚被反驳)执行面 typed 拒绝,新目标零触碰。
//
// 以下行为在实现前用真 restic 0.19.1 探针钉死(后端行为差异实机钉死):
// restore 对已存在文件静默覆盖且 exit 0;include 匹配不到时安静 exit 0
// 且什么都 不 写——这就是发布面 stat 复核与域前置冲突门存在的理由。

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/operation"
	"naslo/internal/providers/restic"
	"naslo/internal/testutil"
)

type countingResticDumper struct {
	delegate resticAdapter
	paths    []string
}

func (d *countingResticDumper) Dump(ctx context.Context, snapshotID, name string) (DumpStream, error) {
	d.paths = append(d.paths, name)
	return d.delegate.Dump(ctx, snapshotID, name)
}

func TestResticDumpGroupedSelectionRealRestic(t *testing.T) {
	needRestic(t)
	ctx := context.Background()
	dir := t.TempDir()
	source := filepath.Join(dir, "data")
	for rel, content := range map[string]string{
		"a.txt":            "alpha",
		"b.txt":            "bravo",
		"nested/other.txt": "not selected",
		"nested/one.txt":   "one",
		"nested/two.txt":   "two",
	} {
		name := filepath.Join(source, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if rel == "a.txt" {
			if err := os.Chmod(name, 0o751); err != nil {
				t.Fatal(err)
			}
		}
	}

	repo, err := restic.New(restic.Config{Location: filepath.Join(dir, "repo"), Password: "naslo-dump-grouped-password"})
	if err != nil {
		t.Fatalf("restic.New: %v", err)
	}
	if _, err := repo.LockVersion(ctx); err != nil {
		t.Fatalf("LockVersion: %v", err)
	}
	if _, err := repo.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}
	backup, err := repo.Backup(ctx, source, []string{"dump-grouped-selection"})
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	snapshotID, err := backup.SnapshotIDResolved()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := repo.Ls(ctx, snapshotID)
	if err != nil {
		t.Fatalf("Ls: %v", err)
	}
	manifest, err := restic.DeriveManifest(source, entries)
	if err != nil {
		t.Fatalf("DeriveManifest: %v", err)
	}
	coverage := make([]ManifestItem, 0, len(manifest.Items))
	var wanted []ManifestItem
	for _, item := range manifest.Items {
		converted := ManifestItem{RelativePath: item.RelativePath, Type: item.Type, Size: item.Size, Mode: item.Mode}
		coverage = append(coverage, converted)
		if converted.RelativePath == "a.txt" || converted.RelativePath == "b.txt" {
			wanted = append(wanted, converted)
		}
	}
	if len(wanted) != 2 {
		t.Fatalf("selected root siblings = %d, want 2 (coverage=%+v)", len(wanted), coverage)
	}
	ws := newDumpWorkspace(t)
	dumper := &countingResticDumper{delegate: resticAdapter{repo: repo}}
	started := time.Now()
	if err := extractManifestDump(ctx, dumper, snapshotID, source, coverage, wanted, ws); err != nil {
		t.Fatalf("extract grouped real-restic selection: %v", err)
	}
	t.Logf("real restic grouped selection: dump calls=%d paths=%v elapsed=%s", len(dumper.paths), dumper.paths, time.Since(started))
	if len(dumper.paths) != 1 || dumper.paths[0] != source {
		t.Fatalf("real restic dump calls = %v, want one parent-directory spawn at %q", dumper.paths, source)
	}
	for rel, want := range map[string]string{"a.txt": "alpha", "b.txt": "bravo"} {
		stagedRel, err := anchorStagedRel(source, rel)
		if err != nil {
			t.Fatalf("anchor selected %s: %v", rel, err)
		}
		fd, _, err := ws.openStaged(stagedRel)
		if err != nil {
			t.Fatalf("open selected %s: %v", rel, err)
		}
		file := os.NewFile(uintptr(fd), rel)
		got, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil || string(got) != want {
			t.Fatalf("selected %s = %q err=%v, want %q", rel, got, err, want)
		}
	}
	unselectedRel, err := anchorStagedRel(source, "nested/other.txt")
	if err != nil {
		t.Fatalf("anchor unselected path: %v", err)
	}
	if st, err := ws.probeStaged(unselectedRel); st.Present || (err != nil && !errs.Is(err, errs.CodeNotFound)) {
		t.Fatalf("unselected descendant was materialized or could not be checked: %+v err=%v", st, err)
	}

	var rawItem ManifestItem
	for _, it := range coverage {
		if it.RelativePath == "a.txt" {
			rawItem = it
			break
		}
	}
	if rawItem.Mode == nil || *rawItem.Mode != 0o751 {
		t.Fatalf("real restic manifest a.txt mode = %v, want 0751", rawItem.Mode)
	}
	rawWS := newDumpWorkspace(t)
	rawDumper := &countingResticDumper{delegate: resticAdapter{repo: repo}}
	if err := extractManifestDump(ctx, rawDumper, snapshotID, source, coverage, []ManifestItem{rawItem}, rawWS); err != nil {
		t.Fatalf("extract real raw single-file selection: %v", err)
	}
	wantRawPath := dumpPath(source, "a.txt")
	if len(rawDumper.paths) != 1 || rawDumper.paths[0] != wantRawPath {
		t.Fatalf("real raw dump calls = %v, want one exact-file dump at %q", rawDumper.paths, wantRawPath)
	}
	rawStagedRel, err := anchorStagedRel(source, rawItem.RelativePath)
	if err != nil {
		t.Fatalf("anchor raw selected file: %v", err)
	}
	fd, rawStat, err := rawWS.openStaged(rawStagedRel)
	if err != nil {
		t.Fatalf("open raw selected staging: %v", err)
	}
	file := os.NewFile(uintptr(fd), "a.txt")
	got, readErr := io.ReadAll(file)
	if readErr != nil || string(got) != "alpha" {
		_ = file.Close()
		t.Fatalf("real raw dump content = %q err=%v", got, readErr)
	}
	if rawStat.Perm != 0o600 || rawWS.stagedPublishPerm(rawStagedRel, rawStat.Perm) != 0o751 {
		_ = file.Close()
		t.Fatalf("raw staged/publish modes = %#o/%#o, want private 0600 / anchored 0751", rawStat.Perm, rawWS.stagedPublishPerm(rawStagedRel, rawStat.Perm))
	}
	if err := rawWS.chmodStaged(fd, *rawItem.Mode); err != nil {
		_ = file.Close()
		t.Fatalf("apply anchored raw mode: %v", err)
	}
	_ = file.Close()
	if err := rawWS.publishLinkedFile(rawStagedRel, "a.txt", rawStat); err != nil {
		t.Fatalf("publish raw selected file: %v", err)
	}
	if published, err := rawWS.probeTargetRel("a.txt"); err != nil || !published.Present || published.Perm != 0o751 {
		t.Fatalf("published raw mode = %+v err=%v, want 0751", published, err)
	}

	var nestedWanted []ManifestItem
	var nestedDir ManifestItem
	for _, it := range coverage {
		switch it.RelativePath {
		case "nested/one.txt", "nested/two.txt":
			nestedWanted = append(nestedWanted, it)
		case "nested":
			nestedDir = it
		}
	}
	if len(nestedWanted) != 2 || nestedDir.RelativePath != "nested" {
		t.Fatalf("nested selection facts: wanted=%+v dir=%+v", nestedWanted, nestedDir)
	}
	nestedWS := newDumpWorkspace(t)
	nestedDumper := &countingResticDumper{delegate: resticAdapter{repo: repo}}
	if err := extractManifestDump(ctx, nestedDumper, snapshotID, source, coverage, nestedWanted, nestedWS); err != nil {
		t.Fatalf("extract real nested sibling selection: %v", err)
	}
	wantNestedPath := dumpPath(source, "nested")
	if len(nestedDumper.paths) != 1 || nestedDumper.paths[0] != wantNestedPath {
		t.Fatalf("real nested grouped dump calls = %v, want one parent-directory dump at %q", nestedDumper.paths, wantNestedPath)
	}
	for rel, want := range map[string]string{"nested/one.txt": "one", "nested/two.txt": "two"} {
		stagedRel, err := anchorStagedRel(source, rel)
		if err != nil {
			t.Fatalf("anchor nested selection %s: %v", rel, err)
		}
		fd, _, err := nestedWS.openStaged(stagedRel)
		if err != nil {
			t.Fatalf("open nested selected %s: %v", rel, err)
		}
		file := os.NewFile(uintptr(fd), rel)
		got, err := io.ReadAll(file)
		closeErr := file.Close()
		if err != nil || closeErr != nil || string(got) != want {
			t.Fatalf("nested selected %s = %q readErr=%v closeErr=%v, want %q", rel, got, err, closeErr, want)
		}
	}
	// An exact directory-only choice creates the directory name and does not
	// recursively materialize its descendants or start a dump process.
	dirWS := newDumpWorkspace(t)
	dirDumper := &countingResticDumper{delegate: resticAdapter{repo: repo}}
	if err := extractManifestDump(ctx, dirDumper, snapshotID, source, coverage, []ManifestItem{nestedDir}, dirWS); err != nil {
		t.Fatalf("extract real directory-only selection: %v", err)
	}
	if len(dirDumper.paths) != 0 {
		t.Fatalf("directory-only selection spawned dumps for %v, want none", dirDumper.paths)
	}
	nestedDirRel, err := anchorStagedRel(source, "nested")
	if err != nil {
		t.Fatal(err)
	}
	if st, err := dirWS.probeStaged(nestedDirRel); err != nil || !st.Present || !st.IsDir {
		t.Fatalf("directory-only staged item = %+v err=%v, want directory", st, err)
	}
	firstChildRel, err := anchorStagedRel(source, "nested/one.txt")
	if err != nil {
		t.Fatal(err)
	}
	if st, err := dirWS.probeStaged(firstChildRel); st.Present || (err != nil && !errs.Is(err, errs.CodeNotFound)) {
		t.Fatalf("directory-only selection materialized a descendant: %+v err=%v", st, err)
	}
}

// AnchoredItems is the item-returning read-back leg over the REAL
// repository (the provider's VerifyReadback gates the digest).
func (a resticAdapter) AnchoredItems(ctx context.Context, tag, wantID, anchorDigest string) (AnchoredManifest, error) {
	m, err := a.repo.Readback(ctx, tag, wantID, anchorDigest)
	if err != nil {
		return AnchoredManifest{}, err
	}
	items := make([]ManifestItem, 0, len(m.Items))
	for _, it := range m.Items {
		items = append(items, ManifestItem{RelativePath: it.RelativePath, Type: it.Type, Size: it.Size, Mode: it.Mode})
	}
	return AnchoredManifest{Root: m.Root, Items: items}, nil
}

// RestoreItem extracts ONE manifest path over the REAL engine.
func (a resticAdapter) RestoreItem(ctx context.Context, snapshotID, stagingDir, include string) (RestoreFacts, error) {
	receipt, err := a.repo.Restore(ctx, snapshotID, stagingDir, []string{include})
	return RestoreFacts{
		FilesRestored: receipt.FilesRestored,
		TotalFiles:    receipt.TotalFiles,
		BytesRestored: receipt.BytesRestored,
		TotalBytes:    receipt.TotalBytes,
	}, err
}

// RestoreItems extracts MANY manifest paths in ONE engine spawn over the
// REAL engine (naslo-267: the union semantics are pinned by
// TestRestoreMultiIncludeProbeRealRestic — one repo.Restore call IS one
// `restic restore` spawn). An empty include set is a zero-spawn no-op,
// never a whole-snapshot restore.
func (a resticAdapter) RestoreItems(ctx context.Context, snapshotID, stagingDir string, includes []string) (RestoreFacts, error) {
	if len(includes) == 0 {
		return RestoreFacts{}, nil
	}
	receipt, err := a.repo.Restore(ctx, snapshotID, stagingDir, includes)
	return RestoreFacts{
		FilesRestored: receipt.FilesRestored,
		TotalFiles:    receipt.TotalFiles,
		BytesRestored: receipt.BytesRestored,
		TotalBytes:    receipt.TotalBytes,
	}, err
}

// RestoreExtract extracts the whole snapshot over the REAL engine.
func (a resticAdapter) RestoreExtract(ctx context.Context, snapshotID, stagingDir string) (RestoreFacts, error) {
	receipt, err := a.repo.Restore(ctx, snapshotID, stagingDir, nil)
	return RestoreFacts{
		FilesRestored: receipt.FilesRestored,
		TotalFiles:    receipt.TotalFiles,
		BytesRestored: receipt.BytesRestored,
		TotalBytes:    receipt.TotalBytes,
	}, err
}

func (a resticAdapter) Dump(ctx context.Context, snapshotID, name string) (DumpStream, error) {
	stream, err := a.repo.Dump(ctx, snapshotID, name)
	if err != nil {
		return nil, err
	}
	return verticalDumpStream{stream: stream}, nil
}

type verticalDumpStream struct{ stream *executil.Stream }

func (s verticalDumpStream) Read(p []byte) (int, error) { return s.stream.Stdout.Read(p) }
func (s verticalDumpStream) Close() error               { return s.stream.Stdout.Close() }
func (s verticalDumpStream) Wait() error {
	_, err := s.stream.Wait()
	return err
}

// verticalRootID is the Storage root uid the vertical resolver serves.
const verticalRootID = "spc-vertical"

// verticalPlacement builds a Storage placement for a root-relative rel
// under the vertical test's fixture root dir (naslo-o6gl anchored face).
func verticalPlacement(dir, rel string) RestorePlacement {
	return RestorePlacement{RootID: verticalRootID, Rel: rel, Abs: filepath.Join(dir, filepath.FromSlash(rel))}
}

func TestRestoreVerticalRealRestic(t *testing.T) {
	needRestic(t)
	ctx := context.Background()
	dir := t.TempDir()

	// Real source tree: a root file, a subtree file, an empty directory.
	source := filepath.Join(dir, "data")
	for _, spec := range []struct{ rel, content string }{
		{"a.txt", "alpha-6"},
		{"sub/b.txt", "bravo-5"},
	} {
		p := filepath.Join(source, filepath.FromSlash(spec.rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(spec.content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(source, "sub", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	repoDir := filepath.Join(dir, "repo")
	repo, err := restic.New(restic.Config{Location: repoDir, Password: "naslo-vertical-password"})
	if err != nil {
		t.Fatalf("restic.New: %v", err)
	}
	if _, err := repo.LockVersion(ctx); err != nil {
		t.Fatalf("LockVersion: %v", err)
	}
	if _, err := repo.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}
	adapter := resticAdapter{repo: repo}

	db := testutil.OpenControlClone(t)
	defer db.Close()
	svc, err := NewService(db, adapter, Config{})
	if err != nil {
		t.Fatal(err)
	}
	// 恢复执行面的根解析端口(naslo-o6gl):竖切以临时目录闭合(生产装配
	// 以 storage.GetBinding 闭合);必须先于 RegisterKinds。
	if err := svc.EnableRestoreRoots(fakeRestoreRoots{verticalRootID: dir}); err != nil {
		t.Fatal(err)
	}
	// RESTORE_DRILL 的 scratch 根(naslo-ty9o):竖切以临时目录闭合(生产
	// 装配落 <data-dir>/scratch);必须先于 RegisterKinds。
	if err := svc.EnableDrillScratch(t.TempDir()); err != nil {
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
		Name: "restore-vertical", Source: source, Target: repoDir,
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Capture a REAL recovery point through the backup run face.
	run, err := svc.SubmitRun(ctx, "usr-gzhd-vertical", task.UID)
	if err != nil {
		t.Fatalf("SubmitRun: %v", err)
	}
	done := waitVerticalTerminal(t, runner, run.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("backup run landed %s (%s)", done.State, done.ErrorMessage)
	}
	point, found, err := PointByRunKey(ctx, db, pointRunKeyOf(done, runResult{}))
	if err != nil || !found {
		t.Fatalf("ledger row: found=%v err=%v", found, err)
	}
	// The real manifest: exactly the anchored coverage.
	manifest, err := adapter.AnchoredItems(ctx, point.Tag, point.SnapshotID, point.ManifestDigest)
	if err != nil {
		t.Fatalf("AnchoredItems on the real repo: %v", err)
	}
	if manifest.Root != source || len(manifest.Items) != 4 {
		t.Fatalf("real manifest = root %s items %d, want root %s items 4", manifest.Root, len(manifest.Items), source)
	}

	// 恢复前展示: source / repository / coverage, from the same derivation
	// the submission freezes. The preview never touches the target.
	place := verticalPlacement(dir, "restored")
	target := place.Abs
	preview, err := svc.PreviewRestore(ctx, point.UID, place, nil)
	if err != nil {
		t.Fatalf("PreviewRestore: %v", err)
	}
	if preview.Source != source || preview.Repository != repoDir || preview.Target != target || len(preview.Coverage) != 4 {
		t.Fatalf("preview wrong: %+v", preview)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("preview touched the target directory: %v", err)
	}

	// The REAL restore: per-item extraction + publication into the target.
	_, op, err := svc.SubmitRestore(ctx, "usr-gzhd-vertical", point.UID, place, nil)
	if err != nil {
		t.Fatalf("SubmitRestore: %v", err)
	}
	done = waitVerticalTerminal(t, runner, op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("restore landed %s (%s)", done.State, done.ErrorMessage)
	}
	assertFileContent(t, filepath.Join(target, "a.txt"), "alpha-6")
	assertFileContent(t, filepath.Join(target, "sub", "b.txt"), "bravo-5")
	if fi, err := os.Lstat(filepath.Join(target, "sub", "empty")); err != nil || !fi.IsDir() {
		t.Fatalf("empty directory item not published: %v", err)
	}
	rows, err := PublishedItems(ctx, db, preview.PlanKey)
	if err != nil || len(rows) != 4 {
		t.Fatalf("published ledger = %d rows err=%v, want 4", len(rows), err)
	}
	// The staging scratch is gone; only the published tree remains.
	if _, err := os.Lstat(filepath.Join(target, stagingDirName(preview.PlanKey))); !os.IsNotExist(err) {
		t.Fatalf("staging scratch left behind: %v", err)
	}

	// Verify BOTH levels on the real repository; evidence lands per level.
	for _, level := range []string{VerifyLevelContentMetadata, VerifyLevelRestoreDrill} {
		vop, err := svc.SubmitVerify(ctx, "usr-gzhd-vertical", point.UID, level)
		if err != nil {
			t.Fatalf("SubmitVerify %s: %v", level, err)
		}
		done = waitVerticalTerminal(t, runner, vop.ID)
		if done.State != operation.StateSucceeded {
			t.Fatalf("verify %s landed %s (%s)", level, done.State, done.ErrorMessage)
		}
		ev, found, err := LatestVerifyEvidence(ctx, db, point.UID, level)
		if err != nil || !found || ev.Outcome != VerifyOutcomePassed {
			t.Fatalf("verify evidence %s: found=%v outcome=%s err=%v", level, found, ev.Outcome, err)
		}
	}

	// 冲突 FAIL only, real world: a narrowed selection is a NEW plan (new
	// planKey → no published rows) restoring into the now-populated target.
	_, op2, err := svc.SubmitRestore(ctx, "usr-gzhd-vertical", point.UID, place, []string{"a.txt"})
	if err != nil {
		t.Fatalf("SubmitRestore narrowed: %v", err)
	}
	done = waitVerticalTerminal(t, runner, op2.ID)
	if done.State != operation.StateFailed || !strings.Contains(done.ErrorMessage, "never overwrites") {
		t.Fatalf("conflict restore landed %s (%s)", done.State, done.ErrorMessage)
	}
	assertFileContent(t, filepath.Join(target, "a.txt"), "alpha-6") // untouched

	// Isolation shape gate against REAL absolute paths: the source itself.
	if _, _, _, err := svc.BuildRestorePlan(ctx, point.UID, verticalPlacement(dir, "data"), nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("restore into the live source = %v, want SCHEMA_INVALID", err)
	}

	// The anchor refuted in the real world: forget the snapshot, then the
	// read-back faces must refuse (the admission face refuses the plan
	// submission itself — the anchor of record no longer derives).
	if _, err := repo.Forget(ctx, []string{point.SnapshotID}); err != nil {
		t.Fatalf("Forget: %v", err)
	}
	place2 := verticalPlacement(dir, "restored-2")
	if _, _, _, err := svc.BuildRestorePlan(ctx, point.UID, place2, nil); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("plan over a forgotten snapshot = %v, want OBSERVATION_STALE", err)
	}
	if _, _, err := svc.SubmitRestore(ctx, "usr-gzhd-vertical", point.UID, place2, nil); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("SubmitRestore over a forgotten snapshot = %v, want OBSERVATION_STALE", err)
	}
	if entries, err := os.ReadDir(place2.Abs); err == nil && len(entries) != 0 {
		t.Fatalf("refused plan touched the fresh target: %d entries", len(entries))
	}
	// And the CONTENT_METADATA verify on the same refuted anchor fails
	// with the concrete evidence + the integrity axis moves.
	vop, err := svc.SubmitVerify(ctx, "usr-gzhd-vertical", point.UID, VerifyLevelContentMetadata)
	if err != nil {
		t.Fatalf("SubmitVerify after forget: %v", err)
	}
	done = waitVerticalTerminal(t, runner, vop.ID)
	if done.State != operation.StateSucceeded || !strings.Contains(string(done.Result), `"outcome":"FAILED"`) {
		t.Fatalf("verify after forget landed %s (%s)", done.State, done.ErrorMessage)
	}
	row, _, err := PointByUID(ctx, db, point.UID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Integrity != PointIntegrityDamaged {
		t.Fatalf("integrity after refuted anchor = %s, want DAMAGED", row.Integrity)
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(b) != want {
		t.Fatalf("%s = %q, want %q", path, b, want)
	}
}

// TestRestoreMultiIncludeProbeRealRestic:批 include 语义实机探针
// (naslo-267 前置钉测,实现前先钉,原则 9;restic 0.19.1)。单 include 三
// 行为(精确路径建全父链/空目录可恢复/匹配不到安静 exit 0)已由
// lrj.3 钉死;本探针钉多路径前提:一次 spawn 多 --include 是并集抽取、
// 嵌套 include 建全父链、空目录在并集中恢复、部分不匹配不影响其余且
// 整体 exit 0、全不匹配安静 exit 0 零写入——批抽取优化(N spawn → 1)
// 的全部行为前提。
func TestRestoreMultiIncludeProbeRealRestic(t *testing.T) {
	needRestic(t)
	ctx := context.Background()
	dir := t.TempDir()

	source := filepath.Join(dir, "data")
	for rel, content := range map[string]string{
		"a.txt":          "alpha-6",
		"sub/b.txt":      "bravo-5",
		"sub/deep/c.txt": "charlie-7",
		"other/d.txt":    "delta-5",
	} {
		p := filepath.Join(source, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(source, "sub", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	repoDir := filepath.Join(dir, "repo")
	repo, err := restic.New(restic.Config{Location: repoDir, Password: "naslo-vertical-password"})
	if err != nil {
		t.Fatalf("restic.New: %v", err)
	}
	if _, err := repo.LockVersion(ctx); err != nil {
		t.Fatalf("LockVersion: %v", err)
	}
	if _, err := repo.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}
	receipt, err := repo.Backup(ctx, source, []string{"probe-multi-include"})
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	snap := receipt.SnapshotID

	// 一次 spawn 多 include:并集 + 嵌套父链 + 空目录 + 一个匹配不到。
	staging := filepath.Join(dir, "union")
	includes := []string{
		source + "/a.txt",
		source + "/sub/deep/c.txt",
		source + "/sub/empty",
		source + "/never-existed.txt",
	}
	if _, err := repo.Restore(ctx, snap, staging, includes); err != nil {
		t.Fatalf("multi-include restore: %v (部分不匹配必须不毒化整体)", err)
	}
	assertFileContent(t, filepath.Join(staging, source, "a.txt"), "alpha-6")
	assertFileContent(t, filepath.Join(staging, source, "sub", "deep", "c.txt"), "charlie-7")
	if fi, err := os.Lstat(filepath.Join(staging, source, "sub", "empty")); err != nil || !fi.IsDir() {
		t.Fatalf("空目录在并集中未恢复: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(staging, source, "sub", "b.txt")); !os.IsNotExist(err) {
		t.Fatal("未包含的文件泄漏进了并集抽取")
	}
	if _, err := os.Lstat(filepath.Join(staging, source, "other")); !os.IsNotExist(err) {
		t.Fatal("未包含的子树泄漏进了并集抽取")
	}

	// 全不匹配:安静 exit 0,零内容写入。
	staging2 := filepath.Join(dir, "matchless")
	if _, err := repo.Restore(ctx, snap, staging2, []string{source + "/nope-1", source + "/nope-2"}); err != nil {
		t.Fatalf("all-matchless multi-include restore: %v, want quiet exit 0", err)
	}
	entries, rerr := os.ReadDir(staging2)
	if rerr != nil && !os.IsNotExist(rerr) {
		t.Fatalf("read matchless staging: %v", rerr)
	}
	if len(entries) != 0 {
		t.Fatalf("全不匹配恢复写入了 %d 个条目,想要零写入", len(entries))
	}
}

// treeEntry is one snapshot entry of a target tree (盘面读回).
type treeEntry struct {
	isDir bool
	perm  os.FileMode
	data  []byte
}

// treeSnapshot reads a whole directory tree back (写后必观察: the disk,
// not the receipt, is the equivalence witness).
func treeSnapshot(t *testing.T, root string) map[string]treeEntry {
	t.Helper()
	out := map[string]treeEntry{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		if rel == "." {
			return nil
		}
		fi, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		e := treeEntry{isDir: fi.IsDir(), perm: fi.Mode().Perm()}
		if !fi.IsDir() {
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return rerr
			}
			e.data = b
		}
		out[filepath.ToSlash(rel)] = e
		return nil
	})
	if err != nil {
		t.Fatalf("tree read-back of %s: %v", root, err)
	}
	return out
}

// assertTreesEqual asserts two read-back trees are byte-for-byte
// equivalent: identical entry sets, identical types, identical permission
// bits, identical file bytes.
func assertTreesEqual(t *testing.T, label string, want, got map[string]treeEntry) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("%s: entry count %d, want %d", label, len(got), len(want))
	}
	for rel, we := range want {
		ge, ok := got[rel]
		if !ok {
			t.Fatalf("%s: entry %s missing", label, rel)
		}
		if we.isDir != ge.isDir {
			t.Fatalf("%s: entry %s type differs (dir=%v vs dir=%v)", label, rel, ge.isDir, we.isDir)
		}
		if we.perm != ge.perm {
			t.Fatalf("%s: entry %s perm %o, want %o", label, rel, ge.perm, we.perm)
		}
		if !bytes.Equal(we.data, ge.data) {
			t.Fatalf("%s: entry %s bytes differ (got %d bytes, want %d)", label, rel, len(ge.data), len(we.data))
		}
	}
}

// TestRestoreBatchEquivalenceRealRestic is the naslo-267 acceptance
// vertical: ONE real capture, the service restores it twice — through the
// batch path (one spawn extracting the whole coverage) and through the
// per-item path (the batch verb hidden, N spawns) — and the two FINAL
// targets are byte-for-byte equivalent to each other AND to the source
// tree (entry set, file bytes, permission bits). The publish discipline is
// per item on both paths; only the extraction spawn count differs.
func TestRestoreBatchEquivalenceRealRestic(t *testing.T) {
	needRestic(t)
	ctx := context.Background()
	dir := t.TempDir()

	source := filepath.Join(dir, "data")
	for rel, content := range map[string]string{
		"a.txt":          "alpha-6",
		"sub/b.txt":      "bravo-5",
		"sub/deep/c.txt": "charlie-7",
		"other/d.txt":    "delta-5",
	} {
		p := filepath.Join(source, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(source, "sub", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	repoDir := filepath.Join(dir, "repo")
	repo, err := restic.New(restic.Config{Location: repoDir, Password: "naslo-vertical-password"})
	if err != nil {
		t.Fatalf("restic.New: %v", err)
	}
	if _, err := repo.LockVersion(ctx); err != nil {
		t.Fatalf("LockVersion: %v", err)
	}
	if _, err := repo.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}
	adapter := resticAdapter{repo: repo}

	db := testutil.OpenControlClone(t)
	defer db.Close()
	svc, err := NewService(db, adapter, Config{})
	if err != nil {
		t.Fatal(err)
	}
	// 恢复执行面的根解析端口(naslo-o6gl):竖切以临时目录闭合(生产装配
	// 以 storage.GetBinding 闭合);必须先于 RegisterKinds。
	if err := svc.EnableRestoreRoots(fakeRestoreRoots{verticalRootID: dir}); err != nil {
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
		Name: "batch-equivalence", Source: source, Target: repoDir,
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := svc.SubmitRun(ctx, "usr-gzhd-vertical", task.UID)
	if err != nil {
		t.Fatalf("SubmitRun: %v", err)
	}
	done := waitVerticalTerminal(t, runner, run.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("capture landed %s (%s)", done.State, done.ErrorMessage)
	}
	point, found, err := PointByRunKey(ctx, db, pointRunKeyOf(done, runResult{}))
	if err != nil || !found {
		t.Fatalf("ledger row: found=%v err=%v", found, err)
	}

	// Batch leg: the adapter carries RestoreItems → ONE extraction spawn.
	placeB := verticalPlacement(dir, "restored-batch")
	targetB := placeB.Abs
	_, opB, err := svc.SubmitRestore(ctx, "usr-gzhd-vertical", point.UID, placeB, nil)
	if err != nil {
		t.Fatalf("SubmitRestore batch: %v", err)
	}
	done = waitVerticalTerminal(t, runner, opB.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("batch restore landed %s (%s)", done.State, done.ErrorMessage)
	}

	// Per-item leg: hide the batch verb (the exact fallback shape an
	// Engine-only view produces), same service, serial submissions.
	svc.engine = perItemEngine{adapter}
	placeP := verticalPlacement(dir, "restored-peritem")
	targetP := placeP.Abs
	_, opP, err := svc.SubmitRestore(ctx, "usr-gzhd-vertical", point.UID, placeP, nil)
	if err != nil {
		t.Fatalf("SubmitRestore per-item: %v", err)
	}
	done = waitVerticalTerminal(t, runner, opP.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("per-item restore landed %s (%s)", done.State, done.ErrorMessage)
	}

	// The final盘面 verdict: batch ≡ per-item ≡ source, byte for byte.
	src := treeSnapshot(t, source)
	tgtB := treeSnapshot(t, targetB)
	tgtP := treeSnapshot(t, targetP)
	assertTreesEqual(t, "batch target vs source", src, tgtB)
	assertTreesEqual(t, "per-item target vs batch target", tgtB, tgtP)
}
