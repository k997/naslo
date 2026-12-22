package restic

// N-0568 read-back legs (纯逻辑,真子进程无关——always run): tag 重读
// 唯一性、清单重推导的祖先链跳过、真逃逸 fail-closed、digest 锚定
// 与 no-false-completion。移植自旧仓 protection engine_test 的
// TestEngineCaptureManifest* 族。

import (
	"strings"
	"testing"

	"naslo/internal/errs"
)

func snap(id string, paths []string, tags ...string) Snapshot {
	return Snapshot{ID: id, ShortID: id[:6], Paths: paths, Tags: tags}
}

func modePtr(mode uint32) *uint32 { return &mode }

const (
	idA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	idB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// TestDeriveManifestAbsoluteRootAncestorChain (N-0568 R2 场景): an
// absolute capture source re-roots the snapshot tree at "/", so the
// first ls entries are the root's ANCESTOR CHAIN ("/srv", then the
// root "/srv/docs" itself). Chain nodes are tree structure, not
// content: skipped, never projected — and the projection is exactly
// the root-scope contents, deterministically ordered.
func TestDeriveManifestAbsoluteRootAncestorChain(t *testing.T) {
	root := "/srv/docs"
	entries := []LsEntry{
		{Name: "srv", Path: "/srv", Type: "dir"},
		{Name: "docs", Path: "/srv/docs", Type: "dir"},
		{Name: "a.txt", Path: "/srv/docs/a.txt", Type: "file", Size: 3, Mode: modePtr(0o4751)},
		{Name: "sub", Path: "/srv/docs/sub", Type: "dir"},
		{Name: "b.txt", Path: "/srv/docs/sub/b.txt", Type: "file", Size: 6},
	}
	m, err := DeriveManifest(root, entries)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	var rels []string
	for _, it := range m.Items {
		rels = append(rels, it.RelativePath)
	}
	want := []string{"a.txt", "sub", "sub/b.txt"}
	if strings.Join(rels, ",") != strings.Join(want, ",") {
		t.Fatalf("manifest rels = %v, want exactly the root-scope contents %v", rels, want)
	}
	for _, it := range m.Items {
		if it.RelativePath == "a.txt" && (it.Mode == nil || *it.Mode != 0o751) {
			t.Fatalf("manifest a.txt mode = %v, want sanitized 0751", it.Mode)
		}
	}
	for _, chain := range []string{"srv", "docs"} {
		for _, rel := range rels {
			if rel == chain {
				t.Fatalf("ancestor-chain entry %q projected into the manifest", chain)
			}
		}
	}
	// Determinism: shuffling the engine's entry order cannot move the
	// digest (the anchor must be order-independent).
	shuffled := []LsEntry{entries[3], entries[0], entries[4], entries[2], entries[1]}
	m2, err := DeriveManifest(root, shuffled)
	if err != nil {
		t.Fatal(err)
	}
	if m2.Digest() != m.Digest() {
		t.Fatalf("digest moved with entry order: %s vs %s", m.Digest(), m2.Digest())
	}
}

// TestDeriveManifestTrueEscapeRefuses: an entry that is neither under
// the root nor on its ancestor lineage refuses the WHOLE derivation
// typed (the refusal narrow is chain-only, never a general skip).
func TestDeriveManifestTrueEscapeRefuses(t *testing.T) {
	entries := []LsEntry{
		{Name: "srv", Path: "/srv", Type: "dir"},
		{Name: "docs", Path: "/srv/docs", Type: "dir"},
		{Name: "a.txt", Path: "/srv/docs/a.txt", Type: "file", Size: 3},
		{Name: "elsewhere", Path: "/etc/elsewhere", Type: "file", Size: 1},
	}
	_, err := DeriveManifest("/srv/docs", entries)
	if !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("a true escape must refuse typed, got %v", err)
	}
}

func TestDeriveManifestRejectsEscapingRelatives(t *testing.T) {
	for _, path := range []string{"/srv/docs/../etc/x", "/srv/docs/../../x", "/srv/docs/.."} {
		_, err := DeriveManifest("/srv/docs", []LsEntry{{Path: path, Type: "file"}})
		if !errs.Is(err, CodeHistoryUnknown) {
			t.Fatalf("relative escape %q must refuse typed, got %v", path, err)
		}
	}
	if _, err := DeriveManifest("", nil); err == nil {
		t.Fatal("an empty capture root must refuse")
	}
	if _, err := DeriveManifest("/", nil); err == nil {
		t.Fatal("the filesystem root as capture scope must refuse")
	}
}

// TestSelectSnapshotByTag: the tag re-read leg's three honest outcomes
// (0 = absent, 1 = the receipt's, >1 = ambiguous), plus the
// id-mismatch refusal — no silent pick, no false completion.
func TestSelectSnapshotByTag(t *testing.T) {
	tag := "naslo:point:pt-1"
	// Absent: the engine receipt alone never proves the capture.
	if _, err := SelectSnapshotByTag(nil, tag, idA); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("absent tagged snapshot must refuse typed, got %v", err)
	}
	ok := snap(idA, []string{"/srv/docs"}, tag)
	got, err := SelectSnapshotByTag([]Snapshot{ok, snap(idB, []string{"/other"})}, tag, idA)
	if err != nil || got.ID != idA {
		t.Fatalf("unique tagged snapshot: %v %+v", err, got)
	}
	// Ambiguous: two snapshots carry the point tag.
	if _, err := SelectSnapshotByTag([]Snapshot{ok, snap(idB, []string{"/srv/docs"}, tag)},
		tag, idA); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("ambiguous tag must refuse typed, got %v", err)
	}
	// Id mismatch: the tagged snapshot is a DIFFERENT object.
	if _, err := SelectSnapshotByTag([]Snapshot{ok}, tag, idB); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("id mismatch must refuse typed, got %v", err)
	}
	// Input shapes are pinned too.
	if _, err := SelectSnapshotByTag(nil, "-x", idA); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("flag-shaped tag must refuse schema, got %v", err)
	}
	if _, err := SelectSnapshotByTag(nil, tag, "short"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("prefix id must refuse schema, got %v", err)
	}
}

// TestVerifyReadbackDigestAnchor: the full acceptance composition over
// fixtures — the anchored digest passes, any drift (flipped manifest,
// absent tag, multi-path snapshot) refuses typed.
func TestVerifyReadbackDigestAnchor(t *testing.T) {
	tag := "naslo:point:pt-1"
	entries := []LsEntry{
		{Path: "/srv", Type: "dir"},
		{Path: "/srv/docs", Type: "dir"},
		{Path: "/srv/docs/a.txt", Type: "file", Size: 8, Mode: modePtr(0o640)},
	}
	m, err := DeriveManifest("/srv/docs", entries)
	if err != nil {
		t.Fatal(err)
	}
	anchor := m.Digest()
	snaps := []Snapshot{snap(idA, []string{"/srv/docs"}, tag)}

	got, err := VerifyReadback(snaps, tag, idA, entries, anchor)
	if err != nil || got.Digest() != anchor {
		t.Fatalf("anchored read-back: %v %+v", err, got)
	}
	// The no-false-completion leg: the receipt exists (wantID set)
	// but the read-back carries no tagged snapshot.
	if _, err := VerifyReadback(nil, tag, idA, entries, anchor); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("empty read-back must refuse typed, got %v", err)
	}
	// Digest drift on re-derivation (the inventory changed) refuses.
	drifted := append(append([]LsEntry{}, entries...), LsEntry{Path: "/srv/docs/extra.bin", Type: "file", Size: 1})
	if _, err := VerifyReadback(snaps, tag, idA, drifted, anchor); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("digest drift must refuse typed, got %v", err)
	}
	// A snapshot recording zero / two source paths has one root by
	// construction — both refuse schema.
	if _, err := VerifyReadback([]Snapshot{snap(idA, nil, tag)}, tag, idA, entries, anchor); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("zero-path snapshot must refuse schema, got %v", err)
	}
	multi := snap(idA, []string{"/srv/docs", "/srv/more"}, tag)
	if _, err := VerifyReadback([]Snapshot{multi}, tag, idA, entries, anchor); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("multi-root snapshot must refuse schema, got %v", err)
	}
}

// TestParseLsNDJSON: node collection + the no-node-face refusal (an
// unparsable stream is never read as an empty inventory). Unparsable
// lines are typed-refused at the line they occur (naslo-tr3so②, pinned by
// TestParseLsNDJSONRefusesUnparsableLinesEverywhere) — this happy path
// carries only well-formed lines.
func TestParseLsNDJSON(t *testing.T) {
	raw := `{"message_type":"snapshot","id":"x"}
{"message_type":"node","name":"a","path":"/srv/docs/a.txt","type":"file","size":8,"mode":416}
{"message_type":"status","percent_done":1}
{"message_type":"node","name":"sub","path":"/srv/docs/sub","type":"dir","mode":2147484141}
`
	entries, err := ParseLsNDJSON([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Path != "/srv/docs/a.txt" || entries[0].Size != 8 ||
		entries[1].Type != "dir" || entries[0].Mode == nil || *entries[0].Mode != 0o640 {
		t.Fatalf("parsed %+v", entries)
	}
	_, err = ParseLsNDJSON([]byte(`{"message_type":"node","path":"/srv/docs/a.txt","type":"file","size":1}`))
	if !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("node without mode must refuse typed, got %v", err)
	}
	zero, err := ParseLsNDJSON([]byte(`{"message_type":"node","path":"/srv/docs/private","type":"file","permissions":"----------"}`))
	if err != nil || len(zero) != 1 || zero[0].Mode == nil || *zero[0].Mode != 0 {
		t.Fatalf("permission string must prove omitted mode=000, entries=%+v err=%v", zero, err)
	}
	for _, raw := range []string{
		`{"message_type":"node","path":"/srv/docs/private","type":"file","mode":416,"permissions":"----------"}`,
		`{"message_type":"node","path":"/srv/docs/private","type":"file","permissions":"----------x"}`,
		`{"message_type":"node","path":"/srv/docs/private","type":"file","mode":2147484064,"permissions":"drw-r-----"}`,
	} {
		if _, err := ParseLsNDJSON([]byte(raw)); !errs.Is(err, CodeHistoryUnknown) {
			t.Fatalf("ambiguous or type-inconsistent node must refuse typed, raw=%s err=%v", raw, err)
		}
	}
	stickyDir, err := ParseLsNDJSON([]byte(`{"message_type":"node","path":"/tmp","type":"dir","mode":2148532735,"permissions":"dtrwxrwxrwx"}`))
	if err != nil || len(stickyDir) != 1 || stickyDir[0].Mode == nil || *stickyDir[0].Mode != 2148532735 {
		t.Fatalf("Go FileMode flags must parse exactly, entries=%+v err=%v", stickyDir, err)
	}
	_, err = ParseLsNDJSON([]byte(`{"message_type":"summary","num_errors":0}`))
	if !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("a stream with no node face must refuse typed, got %v", err)
	}
}

// TestParseLsNDJSONRefusesUnparsableLinesEverywhere — naslo-tr3so② 修前红:
// 单行解析失败(部分写/编码异常的引擎自身坏行)修前记 lastErr 后 continue,
// nodes>0 即丢弃——子集清单照常返回并会被 digest 锚定为「验证真理」,此后
// 每次重读同样跳过同坏行,digest 自洽通过(「严格子集永不作数」要防的形
// 态)。修复后:任何 node 不可解析即 typed 拒绝,与截断同词
// (RESTIC_HISTORY_UNKNOWN),坏行在中间或在尾都不放行。
func TestParseLsNDJSONRefusesUnparsableLinesEverywhere(t *testing.T) {
	mid := `{"message_type":"node","name":"a","path":"/srv/docs/a.txt","type":"file","size":8,"mode":416}
not-json-at-all
{"message_type":"node","name":"b","path":"/srv/docs/b.txt","type":"file","size":9,"mode":420}
`
	entries, err := ParseLsNDJSON([]byte(mid))
	if err == nil {
		t.Fatalf("RED (naslo-tr3so): a mid-stream unparsable line must refuse typed, got %d entries (the strict-subset inventory was anchored)", len(entries))
	}
	if !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("the unparsable-line refusal must be typed RESTIC_HISTORY_UNKNOWN (the truncation word), got %v", err)
	}
	tail := `{"message_type":"node","name":"a","path":"/srv/docs/a.txt","type":"file","size":8,"mode":416}
{"message_type":"summary","num_errors":0}
trailing garbage that is not json
`
	if _, err := ParseLsNDJSON([]byte(tail)); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("RED (naslo-tr3so): a trailing unparsable line must refuse typed, got %v", err)
	}
}

// TestParseBackupSummary: last-summary-wins + the snapshot-id
// consistency fold (both engine encodings, conflicting ids refused).
func TestParseBackupSummary(t *testing.T) {
	stdout := `{"message_type":"status","percent_done":0.5}
{"message_type":"summary","files_new":3,"total_files_processed":3,"snapshot_id":"` + idA + `"}
`
	rec, err := ParseBackupSummary([]byte(stdout))
	if err != nil {
		t.Fatal(err)
	}
	id, err := rec.SnapshotIDResolved()
	if err != nil || id != idA {
		t.Fatalf("resolved %q %v", id, err)
	}
	if rec.TotalFilesProcessed != 3 {
		t.Fatalf("receipt %+v", rec)
	}
	// The snapshots[] encoding folds to the same id.
	rec2 := BackupReceipt{Snapshots: []struct {
		ID      string `json:"id"`
		ShortID string `json:"short_id"`
	}{{ID: idB, ShortID: idB[:6]}}}
	if id, err := rec2.SnapshotIDResolved(); err != nil || id != idB {
		t.Fatalf("snapshots[] fold: %q %v", id, err)
	}
	// Conflicting encodings refuse (never a silent pick).
	rec3 := BackupReceipt{SnapshotID: idA, Snapshots: []struct {
		ID      string `json:"id"`
		ShortID string `json:"short_id"`
	}{{ID: idB, ShortID: idB[:6]}}}
	if _, err := rec3.SnapshotIDResolved(); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("conflicting ids must refuse typed, got %v", err)
	}
	// No summary at all: the capture is unproven, never invented.
	if _, err := ParseBackupSummary([]byte("")); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("a missing summary must refuse typed, got %v", err)
	}
	// A summary without a snapshot id is a failed capture.
	noID := BackupReceipt{}
	if _, err := noID.SnapshotIDResolved(); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("an empty snapshot id must refuse typed, got %v", err)
	}
}
