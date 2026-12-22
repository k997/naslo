package restic

// 真实字节钉测(naslo-9bh3,纪律 9:后端行为差异实机钉死):解析测试吃
// 本包 testdata/ 的真机捕获文件,样本出处/版本/采集命令见该目录 README.md。
// 捕获:2026-10-13,VM 节点 nas-b,restic 0.19.0(./vm install-tools 锁定
// SHA256 安装),`./vm exec` 场景同款通道。无二进制环境的真机竖切腿
// (resticBin 门,vertical_test.go)语义不变;本文件全部为纯逻辑,恒跑。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// mustFixture 读一个 testdata 文件(逐字节)。
func mustFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return raw
}

// 捕获轮的逐字快照 id(testdata/README.md 逐字登记)。
const (
	fixtureSnapClean      = "7c305ae12a12f8939c13091871d1da09fb4473447012c110542455f541399e1c"
	fixtureSnapUnreadable = "6f54d3937fda491e346762a983a5ad30034abb481bbc02f8b9888f61c505628f"
	fixtureSnapRoot000    = "51118a2a04c75ce3940f9320b5d715f3e72db2f2101efced639af79fe1499536"
)

// fixtureTag 是采集演练的确定性 tag(tagGrammar 词形内)。
const fixtureTag = "naslo:drill"

// TestParseVersionOutputRealBanner 用真机 `restic version` 逐字横幅钉
// 版本探测与系列锁(0.19.0 ∈ 认证系列)。
func TestParseVersionOutputRealBanner(t *testing.T) {
	v, err := ParseVersionOutput(mustFixture(t, "restic-version.txt"))
	if err != nil {
		t.Fatalf("real banner: %v", err)
	}
	if v.String() != "0.19.0" || v.Series() != PinnedSeries {
		t.Fatalf("parsed %s (series %s), want 0.19.0 (series %s)", v.String(), v.Series(), PinnedSeries)
	}
	if err := LockSeries(v, PinnedSeries); err != nil {
		t.Fatalf("certified series must pass the lock: %v", err)
	}
}

// TestParseBackupSummaryRealCaptures 钉真机 backup --json 两面:exit 0
// 清洁轮与 exit 3(部分源不可读)轮的 summary 都在 stdout 且都能解析出
// 快照 id;exit-3 的 error/exit_error 方言在 stderr(逐字节保存),stderr
// 永不读成成功。
func TestParseBackupSummaryRealCaptures(t *testing.T) {
	rec, err := ParseBackupSummary(mustFixture(t, "restic-backup.ndjson"))
	if err != nil {
		t.Fatalf("clean backup: %v", err)
	}
	if id, err := rec.SnapshotIDResolved(); err != nil || id != fixtureSnapClean {
		t.Fatalf("clean snapshot id = %q %v, want %s", id, err, fixtureSnapClean)
	}
	if rec.TotalFilesProcessed != 2 {
		t.Fatalf("clean receipt total_files_processed = %d, want 2 (real bytes)", rec.TotalFilesProcessed)
	}

	rec, err = ParseBackupSummary(mustFixture(t, "restic-backup-unreadable.ndjson"))
	if err != nil {
		t.Fatalf("exit-3 backup still carries a stdout summary: %v", err)
	}
	if id, err := rec.SnapshotIDResolved(); err != nil || id != fixtureSnapUnreadable {
		t.Fatalf("exit-3 snapshot id = %q %v, want %s", id, err, fixtureSnapUnreadable)
	}

	// stderr 面(真实字节):error 行 + exit_error code 3 方言在场;它
	// 永不携带 summary,解析必须 typed 拒绝而不是读成成功。
	stderr := mustFixture(t, "restic-backup-unreadable.err")
	for _, word := range []string{`"message_type":"error"`, `"exit_error"`, `"code":3`} {
		if !strings.Contains(string(stderr), word) {
			t.Fatalf("real exit-3 stderr face drifted: %q not in captured stderr", word)
		}
	}
	if _, err := ParseBackupSummary(stderr); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("stderr-only stream must refuse typed, got %v", err)
	}
}

// TestParseSnapshotsRealCaptures 钉真机 snapshots --json:单快照捕获上
// tag 重读唯一命中;三轮同 tag 的多快照捕获重读歧义 typed 拒绝。
func TestParseSnapshotsRealCaptures(t *testing.T) {
	snaps, err := ParseSnapshotsJSON(mustFixture(t, "restic-snapshots.json"))
	if err != nil {
		t.Fatalf("single-capture snapshots: %v", err)
	}
	if len(snaps) != 1 || snaps[0].ID != fixtureSnapClean {
		t.Fatalf("parsed %+v, want exactly the clean capture", snaps)
	}
	if snaps[0].ProgramVersion != "restic 0.19.0" {
		t.Fatalf("program_version = %q, want the capturing binary's own banner word", snaps[0].ProgramVersion)
	}
	got, err := SelectSnapshotByTag(snaps, fixtureTag, fixtureSnapClean)
	if err != nil || got.Paths[0] != "/tmp/naslo-restic-drill/src" {
		t.Fatalf("unique tag re-read: %v %+v", err, got)
	}

	all, err := ParseSnapshotsJSON(mustFixture(t, "restic-snapshots-all.json"))
	if err != nil {
		t.Fatalf("all-capture snapshots: %v", err)
	}
	if len(all) != 4 {
		t.Fatalf("parsed %d snapshots, want the 4 drill rounds (README: 不可读轮续跑重放过一次)", len(all))
	}
	if _, err := SelectSnapshotByTag(all, fixtureTag, fixtureSnapClean); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("four snapshots share the drill tag; the re-read must refuse typed, got %v", err)
	}
}

// TestParseLsNDJSONRealCaptures 钉真机 ls --json 方言:首行 snapshot
// 对象、祖先链(/tmp → 演练目录 → 根)在作用内容之前、mode/permissions
// 双源逐字一致、Go FileMode 数值含 sticky/类型位;root 轮捕获钉 mode-000
// 节点的 omit-mode/permissions-only 词形。
func TestParseLsNDJSONRealCaptures(t *testing.T) {
	entries, err := ParseLsNDJSON(mustFixture(t, "restic-ls.ndjson"))
	if err != nil {
		t.Fatalf("clean ls: %v", err)
	}
	wantPaths := []string{
		"/tmp", "/tmp/naslo-restic-drill", "/tmp/naslo-restic-drill/src",
		"/tmp/naslo-restic-drill/src/a.txt", "/tmp/naslo-restic-drill/src/sub",
		"/tmp/naslo-restic-drill/src/sub/b.bin",
	}
	if len(entries) != len(wantPaths) {
		t.Fatalf("parsed %d nodes, want %d (real capture)", len(entries), len(wantPaths))
	}
	for i, w := range wantPaths {
		if entries[i].Path != w {
			t.Fatalf("node %d path = %q, want %q (chain-before-content order)", i, entries[i].Path, w)
		}
	}
	// 祖先链首节点是 sticky /tmp:dtrwxrwxrwx = Go FileMode 位数值逐字。
	if got := *entries[0].Mode; got != 2148532735 {
		t.Fatalf("sticky /tmp mode = %d, want the captured Go FileMode value 2148532735", got)
	}
	// 0640 常规文件数值面。
	if got := *entries[3].Mode; got != 416 || entries[3].Size != 18 {
		t.Fatalf("a.txt mode/size = %d/%d, want 416/18", got, entries[3].Size)
	}

	// 清单重推导:祖先链与根本身不投影,作用内容恰好三项,权限数值
	// 落回普通 rwx 位。
	m, err := DeriveManifest("/tmp/naslo-restic-drill/src", entries)
	if err != nil {
		t.Fatalf("derive over real chain: %v", err)
	}
	var rels []string
	for _, it := range m.Items {
		rels = append(rels, it.RelativePath)
	}
	if rels[0] != "a.txt" || rels[1] != "sub" || rels[2] != "sub/b.bin" {
		t.Fatalf("manifest rels = %v, want [a.txt sub sub/b.bin]", rels)
	}
	if *m.Items[0].Mode != 0o640 || *m.Items[1].Mode != 0o770 || *m.Items[2].Mode != 0o664 {
		t.Fatalf("sanitized modes = %v %v %v, want 0640 0770 0664",
			*m.Items[0].Mode, *m.Items[1].Mode, *m.Items[2].Mode)
	}

	// root 轮:mode-000 节点 mode 键缺席,由 permissions "----------"
	// 证明 0(lessons 双源词形的实机字节)。
	zero, err := ParseLsNDJSON(mustFixture(t, "restic-ls-mode000.ndjson"))
	if err != nil {
		t.Fatalf("mode000 ls: %v", err)
	}
	var found *LsEntry
	for i := range zero {
		if zero[i].Name == "mode000.bin" {
			found = &zero[i]
		}
	}
	if found == nil {
		t.Fatalf("mode-000 node absent from the root-round read-back: %+v", zero)
	}
	if found.Mode == nil || *found.Mode != 0 || found.Permissions != "----------" || found.Size != 0 {
		t.Fatalf("mode-000 node = %+v, want mode-proven-0 via permissions \"----------\"", found)
	}
}

// TestParseCheckSummaryRealCaptures 钉真机 check --json 三面(naslo-q7vq,
// 2026-10-30 本机 restic 0.19.1 逐字节,出处见 testdata/README.md):
// 健康轮 exit 0 全零收据;两种损坏轮(载荷字节翻转 + --read-data / 删
// pack 结构腿)restic 非零退出但 stdout 仍带 summary——损坏收据必须能从
// 失败运行的 stdout 解析出来(Check 在非零退出时仍解析 receipt 的承重
// 证据),stderr 是 error 行 + exit_error code 1 方言,永不读成成功。
func TestParseCheckSummaryRealCaptures(t *testing.T) {
	var healthy CheckReceipt
	if err := parseSummaryLine(mustFixture(t, "restic-check-healthy.ndjson"), "check", &healthy); err != nil {
		t.Fatalf("healthy check summary: %v", err)
	}
	if healthy.NumErrors != 0 || healthy.BrokenPacks != nil || healthy.SuggestRepairIndex || healthy.SuggestPrune {
		t.Fatalf("healthy receipt = %+v, want the all-clean real bytes", healthy)
	}

	const flippedPack = "fec056ae2a1941896155b6401bbced1704497441db755e5e4667c232d6ed512b"
	var flip CheckReceipt
	if err := parseSummaryLine(mustFixture(t, "restic-check-corrupt-flip-readdata.ndjson"), "check", &flip); err != nil {
		t.Fatalf("corrupt-check summary must parse from a failed run's stdout: %v", err)
	}
	if flip.NumErrors != 1 {
		t.Fatalf("flip receipt num_errors = %d, want 1 (real bytes)", flip.NumErrors)
	}
	if flip.BrokenPacks == nil || len(flip.BrokenPacks) != 1 || flip.BrokenPacks[0] != flippedPack {
		t.Fatalf("flip receipt broken_packs = %v, want exactly [%s]", flip.BrokenPacks, flippedPack)
	}

	var deleted CheckReceipt
	if err := parseSummaryLine(mustFixture(t, "restic-check-corrupt-deleted.ndjson"), "check", &deleted); err != nil {
		t.Fatalf("deleted-pack summary must parse from a failed run's stdout: %v", err)
	}
	if deleted.NumErrors != 2 {
		t.Fatalf("deleted receipt num_errors = %d, want 2 (real bytes)", deleted.NumErrors)
	}
	if deleted.BrokenPacks != nil {
		t.Fatalf("deleted receipt broken_packs = %v, want null (a missing pack is not a repairable broken pack)", deleted.BrokenPacks)
	}

	// 两轮损坏的 stderr 面(真实字节):error 行方言 + exit_error code 1
	// 收尾("Fatal: repository contains errors");永不携带 summary。
	for _, name := range []string{"restic-check-corrupt-flip-readdata.err", "restic-check-corrupt-deleted.err"} {
		stderr := mustFixture(t, name)
		for _, word := range []string{`"message_type":"error"`, `"exit_error"`, `"code":1`, "Fatal: repository contains errors"} {
			if !strings.Contains(string(stderr), word) {
				t.Fatalf("%s: real corrupt stderr face drifted: %q not in captured stderr", name, word)
			}
		}
		if err := parseSummaryLine(stderr, "check", &CheckReceipt{}); !errs.Is(err, CodeHistoryUnknown) {
			t.Fatalf("%s: stderr-only stream must refuse typed, got %v", name, err)
		}
	}
}

// TestVerifyReadbackRealBytes 全composition(§8.1 三段)吃真实字节:
// snapshots.json(tag 重读)× ls.ndjson(清单重推导)× 当场锚定的
// digest——真实读回必须过锚定门。
func TestVerifyReadbackRealBytes(t *testing.T) {
	snaps, err := ParseSnapshotsJSON(mustFixture(t, "restic-snapshots.json"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := ParseLsNDJSON(mustFixture(t, "restic-ls.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := DeriveManifest("/tmp/naslo-restic-drill/src", entries)
	if err != nil {
		t.Fatal(err)
	}
	got, err := VerifyReadback(snaps, fixtureTag, fixtureSnapClean, entries, m.Digest())
	if err != nil || got.Digest() != m.Digest() {
		t.Fatalf("real read-back must pass its own anchor: %v", err)
	}
	// 锚点漂移(哪怕一字节)在同一真实字节上拒绝。
	if _, err := VerifyReadback(snaps, fixtureTag, fixtureSnapClean, entries, "deadbeef"); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("anchor drift must refuse typed, got %v", err)
	}
}
