package protection

// external_vertical_test.go — 真二进制竖切(naslo-dpt.4,真 restic 纪律:
// 登记→验证→浏览→恢复全链必须配真实 restic 0.19.1 跑通,缺席 t.Skip 带
// 注记)。对临时真仓库演练:restic init 造仓库 → 错误口令拒绝 → 登记 →
// 重验证 → 浏览 → 恢复到显式目标 → 仓库零触碰证据 → 停止管理后仓库仍
// 归用户。演练产物全在 t.TempDir,测试结束即清理(演练后删)。
//
// 同时钉死真实 restic 0.19.1 的两个行为面(证据在测试输出逐字存证):
//   - `ls --json` 的 path 词形(绝对路径 + 祖先链);
//   - `restore --target` 在目标下重建完整绝对路径层级(前导斜杠裁掉)。
//
// externalResticAdapter 是装配形状的适配器:restic.Repo →
// ExternalRepoEngine/Session。生产装配(cmd/nasd 后续票)注入的正是这个
// 形状;放在测试里保持域对 Provider 的零生产依赖。

import (
	"context"
	"encoding/json"
	"naslo/internal/executil"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/providers/restic"
	"naslo/internal/testutil"
)

// externalResticSession adapts one restic.Repo to the read-only external
// session port.
type externalResticSession struct {
	repo    *restic.Repo
	version restic.Version
}

// translateResticErr renders an observed restic exit (e.g. `cat config`
// exit 12, "Fatal: wrong password or no key found" — pinned verbatim by
// the drill below) as the domain's typed dependency refusal; kills keep
// their executil typing. This translation is the ASSEMBLY's job (the
// adapter is the typed boundary between engine facts and domain words).
func translateResticErr(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := restic.AsExitError(err); ok {
		return errs.E(errs.CodeDependencyBlocked, "the repository refuses to open or read: "+err.Error())
	}
	return err
}

func (s externalResticSession) Verify(ctx context.Context) (ExternalRepoFacts, error) {
	cfg, err := s.repo.Config(ctx)
	if err != nil {
		return ExternalRepoFacts{}, translateResticErr(err)
	}
	snaps, err := s.repo.Snapshots(ctx, nil)
	if err != nil {
		return ExternalRepoFacts{}, translateResticErr(err)
	}
	return ExternalRepoFacts{
		RepoID:        cfg.ID,
		FormatVersion: cfg.Version,
		EngineSeries:  s.version.Series(),
		EngineVersion: s.version.String(),
		SnapshotCount: len(snaps),
	}, nil
}

func (s externalResticSession) ListSnapshots(ctx context.Context) ([]ExternalSnapshot, error) {
	snaps, err := s.repo.Snapshots(ctx, nil)
	if err != nil {
		return nil, translateResticErr(err)
	}
	out := make([]ExternalSnapshot, 0, len(snaps))
	for _, sn := range snaps {
		out = append(out, ExternalSnapshot{
			ID: sn.ID, ShortID: sn.ShortID, Time: sn.Time,
			Paths: sn.Paths, Tags: sn.Tags, Hostname: sn.Hostname, Username: sn.Username,
		})
	}
	return out, nil
}

func (s externalResticSession) Inventory(ctx context.Context, snapshotID string) ([]ExternalNode, error) {
	entries, err := s.repo.Ls(ctx, snapshotID)
	if err != nil {
		return nil, translateResticErr(err)
	}
	out := make([]ExternalNode, 0, len(entries))
	for _, e := range entries {
		out = append(out, ExternalNode{Path: e.Path, Type: e.Type, Size: e.Size, Mode: e.Mode})
	}
	return out, nil
}

func (s externalResticSession) Dump(ctx context.Context, snapshotID, name string) (DumpStream, error) {
	stream, err := s.repo.Dump(ctx, snapshotID, name)
	if err != nil {
		return nil, translateResticErr(err)
	}
	return externalVerticalDumpStream{stream: stream}, nil
}

type externalVerticalDumpStream struct{ stream *executil.Stream }

func (s externalVerticalDumpStream) Read(p []byte) (int, error) { return s.stream.Stdout.Read(p) }
func (s externalVerticalDumpStream) Close() error               { return s.stream.Stdout.Close() }
func (s externalVerticalDumpStream) Wait() error {
	_, err := s.stream.Wait()
	return translateResticErr(err)
}

// externalResticAdapter opens one session per (location, password); the
// certified-series lock rides the open (the qualification leg).
type externalResticAdapter struct{ cacheDir string }

func (a externalResticAdapter) OpenExternalSession(ctx context.Context, location string, credentials ExternalRepoCredentials) (ExternalRepoSession, error) {
	cfg := restic.Config{Location: location, Password: credentials.Password, CacheDir: a.cacheDir}
	if strings.HasPrefix(location, "s3:") {
		facts, err := restic.ParseS3Location(location)
		if err != nil {
			return nil, translateResticErr(err)
		}
		s3 := &restic.S3Session{
			Endpoint:  facts.Endpoint,
			Bucket:    facts.Bucket,
			Prefix:    facts.Prefix,
			AccessKey: credentials.S3AccessKeyID,
			SecretKey: credentials.S3SecretKey,
			UseTLS:    facts.UseTLS,
		}
		cfg.Location = s3.Location()
		cfg.S3 = s3
	}
	repo, err := restic.New(cfg)
	if err != nil {
		return nil, translateResticErr(err)
	}
	v, err := repo.LockVersion(ctx)
	if err != nil {
		return nil, translateResticErr(err)
	}
	return externalResticSession{repo: repo, version: v}, nil
}

func needExternalRestic(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic binary not available (真二进制竖切缺席:登记/浏览/恢复面已由假驱动表覆盖)")
	}
}

func waitExternalVerticalTerminal(t *testing.T, runner *operation.Runner, opID string) operation.Operation {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		op, err := runner.Get(context.Background(), opID)
		if err != nil {
			t.Fatalf("runner.Get: %v", err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("operation %s never reached a terminal state", opID)
	return operation.Operation{}
}

func externalVerticalCredentials(location, password string) ExternalRepoCredentials {
	credentials := ExternalRepoCredentials{Password: password}
	if strings.HasPrefix(location, "s3:") {
		credentials.S3AccessKeyID = os.Getenv("AWS_ACCESS_KEY_ID")
		credentials.S3SecretKey = os.Getenv("AWS_SECRET_ACCESS_KEY")
	}
	return credentials
}

func TestExternalRepoVerticalRealRestic(t *testing.T) {
	needExternalRestic(t)
	ctx := context.Background()
	dir := t.TempDir()

	// -- 演练材料:真源树 + restic init 造临时真仓库(演练后删)。 ------
	source := filepath.Join(dir, "data")
	for i, name := range []string{"a.txt", "sub/b.txt"} {
		p := filepath.Join(source, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Repeat("drill-", i+1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repoDir := filepath.Join(dir, "repo")
	const drillPassword = "naslo-external-drill-pw"

	cacheDir := filepath.Join(dir, "restic-cache")
	probe, err := restic.New(restic.Config{Location: repoDir, Password: drillPassword, CacheDir: cacheDir})
	if err != nil {
		t.Fatalf("restic.New: %v", err)
	}
	v, err := probe.LockVersion(ctx)
	if err != nil {
		t.Fatalf("LockVersion: %v", err)
	}
	initReceipt, err := probe.Init(ctx)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	backupReceipt, err := probe.Backup(ctx, source, nil)
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	snapID, err := backupReceipt.SnapshotIDResolved()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("DRILL restic version = %s (series %s)", v, v.Series())
	t.Logf("DRILL restic init receipt: repoID=%s format=%d", initReceipt.RepositoryID, initReceipt.RepoFormat)
	t.Logf("DRILL restic backup receipt: snapshotID=%s filesNew=%d", snapID, backupReceipt.FilesNew)
	// The repo identity the restore face must leave untouched (仓库零触碰
	// 的对比锚:cat config 读回 + 快照计数,登记/浏览/恢复前后一致)。
	cfgBefore, err := probe.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}

	db := testutil.OpenControlClone(t)
	defer db.Close()
	backupEngine := newFakeEngine()
	svc, err := NewService(db, backupEngine, Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.EnableRestoreRoots(fakeRestoreRoots{fixtureRootID: dir}); err != nil {
		t.Fatalf("EnableRestoreRoots: %v", err)
	}
	if err := svc.EnableExternalRepos(externalResticAdapter{cacheDir: cacheDir}, newFakeExternalSecrets(), NewMemoryExternalRepoStore()); err != nil {
		t.Fatalf("EnableExternalRepos: %v", err)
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

	// -- (1) 错误口令:验证先行,登记被拒,零行。 -----------------------
	_, err = svc.RegisterExternalRepoWithCredentials(ctx, ExternalEngineRestic, repoDir, externalVerticalCredentials(repoDir, "wrong-drill-pw"))
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("wrong password register: want DEPENDENCY_BLOCKED, got %v", err)
	}
	t.Logf("DRILL wrong-password register refused verbatim: %v", err)

	// -- (2) 登记:真 snapshots 验证读回,密封引用形状。 ---------------
	entry, err := svc.RegisterExternalRepoWithCredentials(ctx, ExternalEngineRestic, repoDir, externalVerticalCredentials(repoDir, drillPassword))
	if err != nil {
		t.Fatalf("RegisterExternalRepo: %v", err)
	}
	entryJSON, _ := json.Marshal(entry)
	if strings.Contains(string(entryJSON), drillPassword) {
		t.Fatalf("entry JSON leaks the drill password: %s", entryJSON)
	}
	t.Logf("DRILL registered entry = %s", entryJSON)
	if entry.Observed.SnapshotCount != 1 || entry.Observed.RepoID != cfgBefore.ID {
		t.Fatalf("observed facts wrong: %+v", entry.Observed)
	}

	// -- (3) 去重登记。 -----------------------------------------------
	_, err = svc.RegisterExternalRepoWithCredentials(ctx, ExternalEngineRestic, repoDir, externalVerticalCredentials(repoDir, drillPassword))
	if !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate register: want ALREADY_EXISTS, got %v", err)
	}
	t.Logf("DRILL duplicate register refused verbatim: %v", err)

	// -- (4) 重验证(真 snapshots 再跑)。 ------------------------------
	refreshed, err := svc.VerifyExternalRepo(ctx, entry.UID)
	if err != nil {
		t.Fatalf("VerifyExternalRepo: %v", err)
	}
	t.Logf("DRILL re-verified: count=%d series=%s version=%s",
		refreshed.Observed.SnapshotCount, refreshed.Observed.EngineSeries, refreshed.Observed.EngineVersion)

	// -- (5) 浏览:真 ls 读回的树投影。 --------------------------------
	snaps, err := svc.ListExternalSnapshots(ctx, entry.UID)
	if err != nil || len(snaps) != 1 {
		t.Fatalf("ListExternalSnapshots = %v (err %v)", snaps, err)
	}
	t.Logf("DRILL real snapshot read-back: id=%s paths=%v time=%s", snaps[0].ID, snaps[0].Paths, snaps[0].Time)
	for _, d := range []string{"", "/"} {
		entries, skipped, err := svc.ReadExternalEntries(ctx, entry.UID, snapID, d)
		if err != nil {
			t.Fatalf("entries(%q): %v", d, err)
		}
		b, _ := json.Marshal(entries)
		t.Logf("DRILL entries dir=%q skipped=%d = %s", d, skipped, b)
	}
	// The capture root itself (the snapshot's recorded path is the browse
	// address — snapshot-absolute, pinned verbatim by the read-back above).
	entries, skipped, err := svc.ReadExternalEntries(ctx, entry.UID, snapID, source)
	if err != nil {
		t.Fatalf("entries(source): %v", err)
	}
	{
		b, _ := json.Marshal(entries)
		t.Logf("DRILL entries dir=source(%s) skipped=%d = %s", source, skipped, b)
	}
	// A deep directory listing.
	deep := filepath.Join(source, "sub")
	if entriesDeep, _, err := svc.ReadExternalEntries(ctx, entry.UID, snapID, deep); err != nil {
		t.Fatalf("entries(sub): %v", err)
	} else {
		b, _ := json.Marshal(entriesDeep)
		t.Logf("DRILL entries dir=sub skipped=0 = %s", b)
	}

	// -- (6) 恢复:preview(真 ls 清单)→ 提交 → 逐 item 发布。 ---------
	target := RestorePlacement{RootID: fixtureRootID, Rel: "restored", Abs: filepath.Join(dir, "restored")}
	preview, err := svc.PreviewExternalRestore(ctx, entry.UID, snapID, target)
	if err != nil {
		t.Fatalf("PreviewExternalRestore: %v", err)
	}
	pb, _ := json.Marshal(preview)
	if strings.Contains(string(pb), drillPassword) {
		t.Fatalf("preview leaks the drill password")
	}
	t.Logf("DRILL restore preview: coverage=%d occupied=%d planKey=%s digest=%s",
		len(preview.Coverage), len(preview.Occupied), preview.PlanKey, preview.CoverageDigest)
	t.Logf("DRILL restore coverage verbatim: %s", pb)

	_, op, err := svc.SubmitExternalRestore(ctx, "usr-gzhd-vertical", entry.UID, snapID, target)
	if err != nil {
		t.Fatalf("SubmitExternalRestore: %v", err)
	}
	done := waitExternalVerticalTerminal(t, runner, op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("restore landed %s (%s)", done.State, done.ErrorMessage)
	}
	t.Logf("DRILL restore operation %s succeeded: result=%s", op.ID, done.Result)

	// Bytes and ordinary rwx bits come from the anchored inventory; special bits stay cleared.
	drillFile := filepath.Join(target.Abs, strings.TrimPrefix(source, "/"), "a.txt")
	b, err := os.ReadFile(drillFile)
	if err != nil {
		t.Fatalf("restored read-back: %v", err)
	}
	if string(b) != "drill-" {
		t.Fatalf("restored bytes = %q, want %q", b, "drill-")
	}
	if fi, err := os.Stat(drillFile); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("restored mode = %v, err=%v, want anchored 0600", fi, err)
	}
	t.Logf("DRILL restored file read-back ok: %s (%d bytes)", drillFile, len(b))

	// 仓库零触碰:cat config 与快照计数前后一致。
	cfgAfter, err := probe.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snapsAfter, err := probe.Snapshots(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfgAfter != cfgBefore || len(snapsAfter) != 1 {
		t.Fatalf("external repo was touched: config %+v → %+v, snapshots %d", cfgBefore, cfgAfter, len(snapsAfter))
	}
	t.Logf("DRILL repo untouched proven: config id=%s snapshots=%d (before == after)", cfgAfter.ID, len(snapsAfter))

	// -- (7) 冲突:目标里已有覆盖内文件 → 门口 RESTORE_CONFLICT。 -------
	conflictTarget := RestorePlacement{RootID: fixtureRootID, Rel: "conflict", Abs: filepath.Join(dir, "conflict")}
	occupied := filepath.Join(conflictTarget.Abs, strings.TrimPrefix(source, "/"), "a.txt")
	if err := os.MkdirAll(filepath.Dir(occupied), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(occupied, []byte("newer"), 0o600); err != nil {
		t.Fatal(err)
	}
	cpreview, err := svc.PreviewExternalRestore(ctx, entry.UID, snapID, conflictTarget)
	if err != nil {
		t.Fatalf("conflict preview: %v", err)
	}
	t.Logf("DRILL conflict preview occupied = %+v", cpreview.Occupied)
	_, _, err = svc.SubmitExternalRestore(ctx, "usr-gzhd-vertical", entry.UID, snapID, conflictTarget)
	if !errs.Is(err, CodeRestoreConflict) {
		t.Fatalf("conflict submit: want RESTORE_CONFLICT, got %v", err)
	}
	t.Logf("DRILL conflict submit refused verbatim: %v", err)
	if got, _ := os.ReadFile(occupied); string(got) != "newer" {
		t.Fatalf("conflicted file was touched: %q", got)
	}

	// -- (8) 停止管理:登记摘除,仓库仍归用户(独立打开照常)。 ---------
	if err := svc.DeleteExternalRepo(ctx, entry.UID); err != nil {
		t.Fatalf("DeleteExternalRepo: %v", err)
	}
	if _, err := svc.GetExternalRepo(ctx, entry.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("get after delete: want NOT_FOUND, got %v", err)
	}
	standalone, err := restic.New(restic.Config{Location: repoDir, Password: drillPassword, CacheDir: cacheDir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := standalone.Snapshots(ctx, nil); err != nil {
		t.Fatalf("the user's repo must survive unregistration untouched: %v", err)
	}
	t.Logf("DRILL unregistered; standalone repo open + snapshots still ok (仓库本体从未被 NAS 触碰)")
}
