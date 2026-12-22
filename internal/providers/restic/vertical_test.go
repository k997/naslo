package restic

// The REAL-restic vertical slice (N-0568 acceptance, host level):
// version 锁大版本 → init repo → backup 真实临时目录 → tag 写读 →
// snapshots/ls 重读 → manifest digest 锚定 → restore 逐字节 →
// forget 事后重列 → check。Every leg trusts the provider facts READ
// BACK from the repository, never the engine's quiet receipts
// (§8.1: 成功以数据读回复核为准). Gated on the provisioned binary.

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

const verticalTag = "naslo:point:pt-vertical"

func setupResticRepo(t *testing.T, dir string) *Repo {
	t.Helper()
	r, err := New(Config{
		Location: filepath.Join(dir, "repo"),
		Password: "naslo-vertical-password",
		CacheDir: filepath.Join(dir, "cache"),
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	return r
}

func TestResticMode000LsJSONRealBinary(t *testing.T) {
	needRestic(t)
	unshare, err := exec.LookPath("unshare")
	if err != nil {
		t.Skip("unshare is unavailable; cannot create a readable mode-000 source in a user namespace")
	}
	resticBin, err := exec.LookPath("restic")
	if err != nil {
		t.Skip("restic binary unavailable")
	}
	dir := t.TempDir()
	repoDir := filepath.Join(dir, "repo")
	source := filepath.Join(dir, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(source, "private")
	if err := os.WriteFile(private, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(private, 0); err != nil {
		t.Fatal(err)
	}
	const script = `set -eu
restic_bin="$1"
repo="$2"
source="$3"
RESTIC_REPOSITORY="$repo" RESTIC_PASSWORD=mode-zero-vertical "$restic_bin" init >/dev/null
RESTIC_REPOSITORY="$repo" RESTIC_PASSWORD=mode-zero-vertical "$restic_bin" backup "$source" --json >/dev/null
RESTIC_REPOSITORY="$repo" RESTIC_PASSWORD=mode-zero-vertical "$restic_bin" ls --json latest
`
	cmd := exec.CommandContext(t.Context(), unshare, "--user", "--map-root-user", "sh", "-c", script, "restic-mode-zero-vertical", resticBin, repoDir, source)
	stdout, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && strings.Contains(string(exit.Stderr), "Operation not permitted") {
			t.Skipf("user namespaces are disabled here: %s", strings.TrimSpace(string(exit.Stderr)))
		}
		t.Fatalf("restic 0.19.1 mode-000 vertical failed: %v stderr=%s", err, exitStderr(err))
	}
	entries, err := ParseLsNDJSON(stdout)
	if err != nil {
		t.Fatalf("parse actual restic ls output: %v\n%s", err, stdout)
	}
	for _, entry := range entries {
		if entry.Path != private {
			continue
		}
		if entry.Type != "file" || entry.Mode == nil || *entry.Mode != 0 || entry.Permissions != "----------" {
			t.Fatalf("real mode-000 ls node = %+v, want file, mode 000, permissions ----------", entry)
		}
		return
	}
	t.Fatalf("restic ls output omitted source file %q:\n%s", private, stdout)
}

func exitStderr(err error) string {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return strings.TrimSpace(string(exit.Stderr))
	}
	return ""
}

func TestResticVerticalSliceRealBinary(t *testing.T) {
	needRestic(t)
	ctx := t.Context()
	dir := t.TempDir()
	r := setupResticRepo(t, dir)

	// 版本探测 + 锁大版本 (§8.1 资格):the real binary must answer the
	// certified series, typed-refused otherwise.
	v, err := r.LockVersion(ctx)
	if err != nil {
		t.Fatalf("lock version: %v", err)
	}
	if v.Series() != PinnedSeries {
		t.Fatalf("locked series = %q, want %q", v.Series(), PinnedSeries)
	}

	// init: the receipt is the config READ BACK (id + on-disk format).
	initReceipt, err := r.Init(ctx)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	if !hexID.MatchString(initReceipt.RepositoryID) {
		t.Fatalf("repository id %q is not a full 64-hex id", initReceipt.RepositoryID)
	}
	if initReceipt.RepoFormat != 2 {
		t.Fatalf("repo format = %d, want 2", initReceipt.RepoFormat)
	}
	// init on an initialized repository is a typed ALREADY_EXISTS
	// refusal that touches nothing.
	if _, err := r.Init(ctx); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("second init must be ALREADY_EXISTS, got %v", err)
	}

	// The dataset (the file/dir restore legs' decided paths).
	srcDir := filepath.Join(dir, "src")
	files := map[string][]byte{
		"a.txt":     []byte("naslo vertical top-level file\n"),
		"sub/b.txt": []byte("naslo vertical subtree file b\n"),
		"sub/c.txt": []byte("naslo vertical subtree file c\n"),
	}
	for rel, content := range files {
		p := filepath.Join(srcDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// backup: the receipt must carry a snapshot id (no invented facts).
	receipt, err := r.Backup(ctx, srcDir, []string{verticalTag})
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	snapID, err := receipt.SnapshotIDResolved()
	if err != nil {
		t.Fatalf("backup receipt: %v", err)
	}
	if receipt.TotalFilesProcessed != 3 {
		t.Fatalf("backup receipt processed %d files, want 3", receipt.TotalFilesProcessed)
	}

	// tag 重读 + manifest 重推导 + digest 锚定:derive the anchor from
	// the provider's own read-back, then re-derive through Readback —
	// the immutable snapshot must digest identically.
	snaps, err := r.Snapshots(ctx, []string{verticalTag})
	if err != nil {
		t.Fatalf("tag read-back: %v", err)
	}
	snap, err := SelectSnapshotByTag(snaps, verticalTag, snapID)
	if err != nil {
		t.Fatalf("tag selection: %v", err)
	}
	entries, err := r.Ls(ctx, snapID)
	if err != nil {
		t.Fatalf("ls read-back: %v", err)
	}
	m, err := DeriveManifest(snap.Paths[0], entries)
	if err != nil {
		t.Fatalf("manifest derivation: %v", err)
	}
	anchor := m.Digest()
	verified, err := r.Readback(ctx, verticalTag, snapID, anchor)
	if err != nil {
		t.Fatalf("readback verification: %v", err)
	}
	if verified.Digest() != anchor {
		t.Fatalf("re-derived digest moved: %s vs %s", verified.Digest(), anchor)
	}
	// A tampered anchor refuses typed (the digest gate is live).
	if _, err := r.Readback(ctx, verticalTag, snapID, strings.Repeat("0", 64)); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("digest drift must refuse typed, got %v", err)
	}

	// Whole restore: every byte round-trips at the provider layout
	// (<target>/<source-path-trimmed>/…).
	whole := filepath.Join(dir, "restore-whole")
	if err := os.MkdirAll(whole, 0o700); err != nil {
		t.Fatal(err)
	}
	rr, err := r.Restore(ctx, snapID, whole, nil)
	if err != nil {
		t.Fatalf("whole restore: %v", err)
	}
	if rr.TotalFiles < 3 {
		t.Fatalf("restore receipt totals: %+v", rr)
	}
	for rel, content := range files {
		got, err := os.ReadFile(filepath.Join(whole, strings.TrimPrefix(snap.Paths[0], "/"), filepath.FromSlash(rel)))
		if err != nil || !bytes.Equal(got, content) {
			t.Fatalf("restore of %s: %v (%q)", rel, err, got)
		}
	}

	// Directory-include restore: exactly the decided subtree lands.
	dirTarget := filepath.Join(dir, "restore-dir")
	if err := os.MkdirAll(dirTarget, 0o700); err != nil {
		t.Fatal(err)
	}
	root := strings.TrimSuffix(snap.Paths[0], "/")
	if _, err := r.Restore(ctx, snapID, dirTarget, []string{root + "/sub"}); err != nil {
		t.Fatalf("directory restore: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dirTarget, strings.TrimPrefix(root, "/"), "sub", "b.txt")); err != nil {
		t.Fatalf("directory restore missed the subtree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dirTarget, strings.TrimPrefix(root, "/"), "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("directory restore leaked beyond the decided set: %v", err)
	}

	// The retention execution arm: forget removes EXACTLY the approved
	// reference, proven by the post-run read-back (the removal facts
	// come from the repository, never from forget's quiet stdout).
	fr, err := r.Forget(ctx, []string{snapID})
	if err != nil {
		t.Fatalf("forget: %v", err)
	}
	if len(fr.Removed) != 1 || fr.Removed[0] != snapID || len(fr.StillPresent) != 0 {
		t.Fatalf("forget receipt: %+v", fr)
	}
	if after, err := r.Snapshots(ctx, []string{verticalTag}); err != nil || len(after) != 0 {
		t.Fatalf("post-forget read-back must be empty: %v n=%d", err, len(after))
	}

	// PruneReceipt reports command completion only. The separate Check
	// below is the repository-health evidence (§8.1 验证独立).
	prune, err := r.Prune(ctx)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if !prune.CommandSucceeded {
		t.Fatalf("successful prune receipt = %+v", prune)
	}

	// Structural health is its own fact (§8.1 验证独立).
	check, err := r.Check(ctx, false)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if check.NumErrors != 0 {
		t.Fatalf("check receipt: %+v", check)
	}
}

// TestResticCheckCorruptedRepoRealBinary:损坏仓库上 check 的 exit/receipt
// 形态实机钉死(naslo-q7vq,纪律 9;采集形态逐字入库 testdata,解析面由
// realdata_test.go 吃字节)。两种破坏形态各一次,破坏前备份原字节:
//   - 删 pack(结构腿可检):Check(false) 非零退出但收据带 num_errors>0
//     且 err nil —— 结构化「仓库不健康」词可达(prune.go 消费面的真实
//     形态:失败运行折 ExitError 时该词恒不可达);
//   - pack 载荷字节翻转(仅数据腿可检):Check(true) 收据 num_errors>0。
//
// 恢复轮:字节还原后 Check 回到健康全零 —— 损坏收据不是粘住的。
func TestResticCheckCorruptedRepoRealBinary(t *testing.T) {
	needRestic(t)
	ctx := t.Context()
	dir := t.TempDir()
	r := setupResticRepo(t, dir)
	if _, err := r.Init(ctx); err != nil {
		t.Fatalf("init: %v", err)
	}
	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("naslo corrupt-check vertical\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Backup(ctx, srcDir, []string{"naslo:point:pt-check-corrupt"}); err != nil {
		t.Fatalf("backup: %v", err)
	}

	// 破坏形态 1:删一个 pack(先备份原字节)。
	pack := firstDataPack(t, dir)
	orig, err := os.ReadFile(pack)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(pack); err != nil {
		t.Fatal(err)
	}
	// 实机钉死的词形:删 pack 让 check 非零退出,但 stdout 仍带 summary
	// ——收据(不是 exit)必须是调用方拿到的词。
	deleted, err := r.Check(ctx, false)
	if err != nil {
		t.Fatalf("deleted-pack check must surface the STRUCTURED unhealthy receipt, not a folded exit: %v", err)
	}
	if deleted.NumErrors == 0 {
		t.Fatalf("deleted-pack structural check = %+v, want num_errors > 0", deleted)
	}
	if err := os.WriteFile(pack, orig, 0o444); err != nil {
		t.Fatal(err)
	}

	// 破坏形态 2:pack 载荷中部字节翻转(先取回写权限,固定图案保
	// 确定性;不动尾部 pack header)。
	if err := os.Chmod(pack, 0o600); err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, 64)
	for i := range payload {
		payload[i] = 0xff
	}
	f, err := os.OpenFile(pack, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(payload, int64(len(orig)/2)); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	flipped, err := r.Check(ctx, true)
	if err != nil {
		t.Fatalf("flipped-payload check(--read-data) must surface the STRUCTURED unhealthy receipt, not a folded exit: %v", err)
	}
	if flipped.NumErrors == 0 {
		t.Fatalf("flipped-payload check = %+v, want num_errors > 0", flipped)
	}
	if err := os.WriteFile(pack, orig, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(pack, 0o444); err != nil {
		t.Fatal(err)
	}

	// 恢复轮:两形态逐字节还原后健康词回到全零。
	healthy, err := r.Check(ctx, false)
	if err != nil {
		t.Fatalf("restored-repo check must be healthy: %v", err)
	}
	if healthy.NumErrors != 0 {
		t.Fatalf("restored-repo check = %+v, want the clean word", healthy)
	}
}

// firstDataPack picks one data-area pack file (never config/index/keys) —
// the corruption target; the caller backs up the original bytes first.
func firstDataPack(t *testing.T, dir string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "repo", "data", "*", "*"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("no data pack to corrupt: %v %v", matches, err)
	}
	return matches[0]
}

// TestResticBackupExit3DualFactReal: the documented source-read-error
// exit (3) is the DUAL FACT — the snapshot exists (valid receipt) and
// some source data was unreadable (typed surface), never a clean
// success and never a discarded snapshot (docs/lessons/concurrency.md
// §3: restic exit 3 双事实并存).
func TestResticBackupExit3DualFactReal(t *testing.T) {
	needRestic(t)
	if os.Geteuid() == 0 {
		t.Skip("running as root: a 000-mode file is readable, no source error is producible")
	}
	ctx := t.Context()
	dir := t.TempDir()
	r := setupResticRepo(t, dir)
	if _, err := r.Init(ctx); err != nil {
		t.Fatalf("init: %v", err)
	}
	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "readable.txt"), []byte("ok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	unreadable := filepath.Join(srcDir, "locked.bin")
	if err := os.WriteFile(unreadable, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unreadable, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadable, 0o600) })

	receipt, err := r.Backup(ctx, srcDir, []string{"naslo:point:pt-exit3"})
	if !errors.Is(err, ErrSourceErrors) {
		t.Fatalf("exit 3 must surface the dual fact: %v", err)
	}
	if receipt.SnapshotID == "" {
		t.Fatalf("the dual fact keeps the valid receipt, got %+v", receipt)
	}
	// The snapshot REALLY exists in the repository (read-back), and it
	// is tagged (the dual fact is a capture, not a failure).
	snaps, err := r.Snapshots(ctx, []string{"naslo:point:pt-exit3"})
	if err != nil {
		t.Fatalf("tag read-back: %v", err)
	}
	if _, err := SelectSnapshotByTag(snaps, "naslo:point:pt-exit3", receipt.SnapshotID); err != nil {
		t.Fatalf("the exit-3 snapshot must be readable back: %v", err)
	}
}
