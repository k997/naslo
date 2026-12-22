//go:build linux

package files

// extract_encoding_test.go — zip 文件名编码建议层接入钉测(naslo-k57p):
// 检测只影响解码方式,清洗/预算/拒绝纪律一律不变。三条腿:
//  1. 遗留编码(cp932 黄金向量)真实归档 → 建议驱动解码,落地的是解码后
//     的 UTF-8 名字;
//  2. 解码先于清洗:遗留字节的 zip-slip 名字,解码成形的 "../../…" 照旧
//     ARCHIVE_ESCAPE 整包拒绝、零树效果——拒绝理由里嵌的是**解码后**
//     的名字(顺序证据);
//  3. 无建议(歧义)→ 原文字节逐字落地,与引入检测层之前的行为逐字一致。
//
// 遗留字节全部由 x/text 编码器机器生成(zipname 包同款纪律:不凭记忆
// 手打字节串),经 writer NonUTF8=true 的真实 zip 字节(0x800 不置位,
// legacy Windows 工具的产物形状)。

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"

	"naslo/internal/errs"
)

// encodeNameAs machines the legacy byte string of name under enc.
func encodeNameAs(t *testing.T, enc encoding.Encoding, name string) string {
	t.Helper()
	s, err := enc.NewEncoder().String(name)
	if err != nil {
		t.Fatalf("encode %q: %v", name, err)
	}
	return s
}

// extractWriteLegacyZip builds a REAL zip whose members carry legacy-encoded
// raw names (the writer is told NonUTF8, so the 0x800 flag stays clear).
func extractWriteLegacyZip(t *testing.T, viewRoot, rel string, members []extractMember) {
	t.Helper()
	p := filepath.Join(viewRoot, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, m := range members {
		fh := &zip.FileHeader{Name: m.name, NonUTF8: true}
		fh.SetMode(0o600)
		w, err := zw.CreateHeader(fh)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(m.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

// 腿 1:cp932 整包建议(kana 证据)驱动解码——落地名字是解码后的
// UTF-8,不是原文字节。
func TestExtractZipLegacyNamesDecodeBeforeCleaning(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	if err := os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"日本語/テスト001.txt", "日本語/テスト002.txt", "日本語/テスト003.txt"}
	members := make([]extractMember, 0, len(names))
	for i, n := range names {
		members = append(members, extractMember{
			name:    encodeNameAs(t, japanese.ShiftJIS, n),
			content: "payload-" + string(rune('0'+i+1)),
		})
	}
	extractWriteLegacyZip(t, viewRoot, "src.zip", members)
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.State != ExtractSucceeded || res.Done != 3 || res.Failed != 0 {
		t.Fatalf("wanted SUCCEEDED/3 done, got %+v", res)
	}
	for _, n := range names {
		p := filepath.Join(viewRoot, "dest", filepath.FromSlash(n))
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			t.Fatalf("decoded name %q missing after extraction: %v", n, rerr)
		}
		if !strings.HasPrefix(string(b), "payload-") {
			t.Fatalf("content drift under %q: %q", n, b)
		}
	}
	// And the raw legacy bytes are NOT the landed names (decode really ran).
	if _, serr := os.Lstat(filepath.Join(viewRoot, "dest",
		filepath.FromSlash(encodeNameAs(t, japanese.ShiftJIS, names[0])))); serr == nil {
		t.Fatal("raw legacy name landed — the suggestion layer did not decode")
	}
}

// 腿 2:解码先于清洗,清洗仍是逃逸的唯一裁决者——遗留字节的 zip-slip
// 名字解码成形后照旧整包拒绝,零树效果,拒绝理由嵌的是解码后的名字。
func TestExtractZipLegacyEscapeStillRefused(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	if err := os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	escapeName := "../../ダメ.txt"
	members := []extractMember{
		{name: encodeNameAs(t, japanese.ShiftJIS, "テスト001.txt"), content: "benign"},
		{name: encodeNameAs(t, japanese.ShiftJIS, "テスト002.txt"), content: "benign"},
		{name: encodeNameAs(t, japanese.ShiftJIS, "テスト003.txt"), content: "benign"},
		{name: encodeNameAs(t, japanese.ShiftJIS, escapeName), content: "slipped"},
	}
	extractWriteLegacyZip(t, viewRoot, "src.zip", members)
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	// The refusal is the cleaning discipline's verdict on the DECODED name:
	// the reason detail must carry the decoded form (decode-before-clean order).
	extractExpectEscape(t, err, "dot/empty segment")
	var e *errs.Error
	if !errors.As(err, &e) || !strings.Contains(e.Details["reason"], "ダメ") {
		t.Fatalf("refusal reason does not carry the decoded name (order regression): %v", err)
	}
	extractAssertZeroEffect(t, viewRoot, before)
	if _, serr := os.Lstat(filepath.Join(viewRoot, "evil.txt")); serr == nil {
		t.Fatal("zip-slip wrote outside the destination scope")
	}
}

// 腿 3:无建议(歧义,如单字节候选互不区分的 cp437 包)→ 原文字节
// 逐字落地——建议层低置信时绝不拒绝、绝不改写,与引入检测层之前的
// 字节行为一致。
func TestExtractZipAmbiguousNamesLandRawBytes(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	if err := os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := encodeNameAs(t, charmap.CodePage437, "café.txt") // ambiguous: no script evidence
	extractWriteLegacyZip(t, viewRoot, "src.zip", []extractMember{{name: raw, content: "x"}})
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("ambiguous archive must extract, not refuse: %v", err)
	}
	if res.State != ExtractSucceeded || res.Done != 1 {
		t.Fatalf("wanted SUCCEEDED/1 done, got %+v", res)
	}
	entries, derr := os.ReadDir(filepath.Join(viewRoot, "dest"))
	if derr != nil || len(entries) != 1 {
		t.Fatalf("dest listing: %v (%d entries)", derr, len(entries))
	}
	if entries[0].Name() != raw {
		t.Fatalf("landed name %q is not the raw byte string %q", entries[0].Name(), raw)
	}
}
