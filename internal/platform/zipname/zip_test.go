// Package zipname 测试——黄金向量纪律(naslo-k57p):所有遗留编码字节一律
// 由 x/text 编码器机器生成、经真实 zip 归档(writer NonUTF8=true 清
// 0x800 标志,reader 走 central directory)读回,不凭记忆手打任何字节串
// (docs/audit/golang-x-text-evaluation.md A.1:手打 CP437 表首打 3/256
// 错——工程纪律 9 的活例)。提取自 filebrowser zip_test.go 的测试随包
// 移植,黄金向量组为本仓新增(票面验收:cp932/gb18030/big5/euc-kr/cp437)。
package zipname

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"reflect"
	"testing"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// encodeAs produces the legacy byte string of name under enc — the machine
// authority every golden vector below is built from (encoder output, never
// hand-typed bytes).
func encodeAs(t *testing.T, enc encoding.Encoding, name string) string {
	t.Helper()
	s, err := enc.NewEncoder().String(name)
	if err != nil {
		t.Fatalf("encode %q: %v", name, err)
	}
	return s
}

// legacyZipBytes builds a REAL zip archive whose entries carry the given raw
// (legacy-encoded) names: the writer is told NonUTF8 so the 0x800 flag stays
// clear — exactly the shape legacy Windows tools produce. The reader side then
// answers these entries from the parsed central directory.
func legacyZipBytes(t *testing.T, names []string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range names {
		fh := &zip.FileHeader{Name: name, NonUTF8: true}
		w, err := zw.CreateHeader(fh)
		if err != nil {
			t.Fatalf("create %q: %v", name, err)
		}
		if _, err := w.Write(nil); err != nil {
			t.Fatalf("write %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

// legacyZip builds the real archive and answers its parsed entries.
func legacyZip(t *testing.T, names []string) []*zip.File {
	t.Helper()
	b := legacyZipBytes(t, names)
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	return zr.File
}

func entry(name string) *zip.File { return &zip.File{FileHeader: zip.FileHeader{Name: name}} }

// TestCp932GoldenVector — cp932 黄金向量:kana 证据整包建议 + 解码往返。
func TestCp932GoldenVector(t *testing.T) {
	t.Parallel()
	want := []string{
		"日本語/テスト001.txt",
		"日本語/テスト002.txt",
		"日本語/テスト003.txt",
	}
	raw := make([]string, len(want))
	for i, n := range want {
		raw[i] = encodeAs(t, japanese.ShiftJIS, n)
	}
	files := legacyZip(t, raw)
	for _, f := range files {
		if f.Flags&0x800 != 0 {
			t.Fatalf("fixture hygiene: entry %q carries the UTF-8 flag", f.Name)
		}
	}
	preview := Inspect(files)
	if preview.Suggested != "cp932" {
		t.Fatalf("suggestion: %+v", preview)
	}
	names, err := DecodeNames(files, preview.Suggested)
	if err != nil || !reflect.DeepEqual(names, want) {
		t.Fatalf("names=%q err=%v", names, err)
	}
	for _, c := range preview.Candidates {
		if c.Encoding == preview.Suggested && !reflect.DeepEqual(c.Names, names) {
			t.Fatalf("preview mismatch: %q", c.Names)
		}
	}
}

// TestEUCKRGoldenVector — euc-kr 黄金向量:谚文证据整包建议 + 解码往返。
func TestEUCKRGoldenVector(t *testing.T) {
	t.Parallel()
	want := []string{
		"한글/파일001.txt",
		"한글/파일002.txt",
		"한글/파일003.txt",
	}
	raw := make([]string, len(want))
	for i, n := range want {
		raw[i] = encodeAs(t, korean.EUCKR, n)
	}
	files := legacyZip(t, raw)
	preview := Inspect(files)
	if preview.Suggested != "euc-kr" {
		t.Fatalf("suggestion: %+v", preview)
	}
	names, err := DecodeNames(files, preview.Suggested)
	if err != nil || !reflect.DeepEqual(names, want) {
		t.Fatalf("names=%q err=%v", names, err)
	}
}

// TestGB18030GoldenVector — gb18030 黄金向量:汉字不是文字证据(不区分
// 日/简/繁),显式选择 gb18030 解码往返是硬契约。建议面钉的是诚实现状:
// 本向量的简体字节全部落在 EUC-KR 形状内(isEUCKR 通过)且解出 ≥3 个
// 谚文假证据——启发式建议了 euc-kr。这不是缺陷修复票:上游契约就是
// "建议从不保证正确"(Preview 注释),Preview 展示候选 + 显式选择才是
// 中文包的正路;本测试把这个已知误建议作为确定性行为钉死,防止未来
// 表升级悄悄翻转语义。
func TestGB18030GoldenVector(t *testing.T) {
	t.Parallel()
	want := []string{"简体中文/文件001.txt", "简体中文/文件002.txt", "简体中文/文件003.txt"}
	raw := make([]string, len(want))
	for i, n := range want {
		raw[i] = encodeAs(t, simplifiedchinese.GB18030, n)
	}
	files := legacyZip(t, raw)
	if p := Inspect(files); p.Suggested != "euc-kr" || !Supported(p.Suggested) {
		t.Fatalf("suggestion drifted from the pinned heuristic answer: %+v", p)
	}
	names, err := DecodeNames(files, "gb18030")
	if err != nil || !reflect.DeepEqual(names, want) {
		t.Fatalf("names=%q err=%v", names, err)
	}
	// 空建议才拒绝自动解码;有(哪怕错误的)建议就是一次正常解码——
	// 建议质量是启发式契约,不是本层契约。
	if _, err := DecodeNames(files, ""); err != nil {
		t.Fatalf("auto decode with a suggestion present: %v", err)
	}
}

// TestBig5GoldenVector — big5 黄金向量:同 gb18030,繁体汉字包歧义、
// 显式选择解码往返。
func TestBig5GoldenVector(t *testing.T) {
	t.Parallel()
	want := []string{"繁體中文/檔案001.txt", "繁體中文/檔案002.txt", "繁體中文/檔案003.txt"}
	raw := make([]string, len(want))
	for i, n := range want {
		raw[i] = encodeAs(t, traditionalchinese.Big5, n)
	}
	files := legacyZip(t, raw)
	if p := Inspect(files); p.Suggested != "" {
		t.Fatalf("Chinese-only archive was guessed: %+v", p)
	}
	names, err := DecodeNames(files, "big5")
	if err != nil || !reflect.DeepEqual(names, want) {
		t.Fatalf("names=%q err=%v", names, err)
	}
}

// TestCp437GoldenVector — cp437 黄金向量:单字节候选互不区分,建议必空;
// 显式选择解码往返(字节全部由编码器生成,含 0xB0-0xB2 明暗块——评估票
// 手打错位的那三个字节)。
func TestCp437GoldenVector(t *testing.T) {
	t.Parallel()
	want := []string{"café.txt", "░▒▓blocks.txt"}
	raw := []string{
		encodeAs(t, charmap.CodePage437, want[0]),
		encodeAs(t, charmap.CodePage437, want[1]),
	}
	files := legacyZip(t, raw)
	if p := Inspect(files); p.Suggested != "" {
		t.Fatalf("ambiguous name was guessed: %+v", p)
	}
	names, err := DecodeNames(files, "cp437")
	if err != nil || !reflect.DeepEqual(names, want) {
		t.Fatalf("names=%q err=%v", names, err)
	}
	for _, c := range []string{"utf-8", "unknown"} {
		if _, err = DecodeNames(files, c); err == nil {
			t.Fatalf("invalid encoding accepted: %s", c)
		}
	}
}

// TestWindows1252GoldenVector — windows-1252(第 7 候选)显式解码往返。
func TestWindows1252GoldenVector(t *testing.T) {
	t.Parallel()
	want := "naïve résumé.txt"
	files := legacyZip(t, []string{encodeAs(t, charmap.Windows1252, want)})
	names, err := DecodeNames(files, "windows-1252")
	if err != nil || !reflect.DeepEqual(names, []string{want}) {
		t.Fatalf("names=%q err=%v", names, err)
	}
}

// TestCP932BytesNeverSuggestKorean — CP949 排除语义:cp932 假名字节在
// EUCKR(CP949)解码器下合法且常解出谚文(假证据),isEUCKR 把这类
// 扩展字节排除在韩语证据外——建议必须是 cp932,绝不是 euc-kr。
func TestCP932BytesNeverSuggestKorean(t *testing.T) {
	t.Parallel()
	want := []string{"テスト.txt", "メモ帳.txt", "コピー.txt"}
	raw := make([]string, len(want))
	for i, n := range want {
		raw[i] = encodeAs(t, japanese.ShiftJIS, n)
	}
	files := legacyZip(t, raw)
	p := Inspect(files)
	if p.Suggested != "cp932" {
		t.Fatalf("suggestion: %+v", p)
	}
	for _, c := range p.Candidates {
		if c.Encoding == "euc-kr" && p.Suggested == "euc-kr" {
			t.Fatalf("CP949 extension bytes became Korean evidence: %+v", p)
		}
	}
}

// TestUTF8FlaggedArchiveThroughRealZip — Go writer 产物(实测钉死:含
// 多字节 rune 的名字置 0x800,纯 ASCII 名字不置——stdlib writer 只在
// 名字"需要"UTF-8 时置位):建议 utf-8、名字原样通过。这既是既有解压
// 测试夹具(writer 默认路径)的行为零变化钉,也钉住 ASCII 无标志条目
// 走同一 utf-8 建议、逐字返回。
func TestUTF8FlaggedArchiveThroughRealZip(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"readme.txt", "日本語/テスト.txt"} {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: n}); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Flags&0x800 == 0 && !isASCII(f.Name) {
			t.Fatalf("fixture hygiene: multi-byte entry %q lacks the UTF-8 flag", f.Name)
		}
	}
	if p := Inspect(zr.File); p.Suggested != "utf-8" {
		t.Fatalf("expected utf-8: %+v", p)
	}
	names, err := DecodeNames(zr.File, "")
	if err != nil || !reflect.DeepEqual(names, []string{"readme.txt", "日本語/テスト.txt"}) {
		t.Fatalf("names=%q err=%v", names, err)
	}
}

// TestDecodeNameAPI — 新增单条目接口的选择裁决:"" 与未知编码名 typed
// 拒绝(无建议的直通决定属于调用方,本包绝不静默默认);显式 Unicode
// 元数据压过选定编码;非法声明 UTF-8 拒绝。
func TestDecodeNameAPI(t *testing.T) {
	t.Parallel()
	f := entry(encodeAs(t, japanese.ShiftJIS, "テスト.txt"))
	for _, charset := range []string{"", "latin-1", "utf-8 "} {
		if _, err := DecodeName(f, charset); !errors.Is(err, ErrEncoding) {
			t.Fatalf("charset %q accepted: %v", charset, err)
		}
	}
	name, err := DecodeName(f, "cp932")
	if err != nil || name != "テスト.txt" {
		t.Fatalf("name=%q err=%v", name, err)
	}
	if !Supported("cp932") || Supported("latin-1") || Supported("") {
		t.Fatal("Supported disagrees with the codec table")
	}
	flagged := entry("日本語.txt")
	flagged.Flags = 0x800
	if name, err = DecodeName(flagged, "cp437"); err != nil || name != "日本語.txt" {
		t.Fatalf("metadata must win: name=%q err=%v", name, err)
	}
}

func unicodeExtra(raw, name string) []byte {
	payload := append([]byte{1, 0, 0, 0, 0}, []byte(name)...)
	binary.LittleEndian.PutUint32(payload[1:], crc32.ChecksumIEEE([]byte(raw)))
	extra := []byte{0x75, 0x70, 0, 0}
	binary.LittleEndian.PutUint16(extra[2:], uint16(len(payload)))
	return append(extra, payload...)
}

func TestUnicodeMetadataTakesPrecedence(t *testing.T) {
	t.Parallel()
	flagged := entry("日本語.txt")
	flagged.Flags = 0x800
	extra := entry("legacy.txt")
	extra.Extra = unicodeExtra(extra.Name, "別の名前.txt")
	names, err := DecodeNames([]*zip.File{flagged, extra}, "cp437")
	if err != nil || !reflect.DeepEqual(names, []string{"日本語.txt", "別の名前.txt"}) {
		t.Fatalf("names=%q err=%v", names, err)
	}
	extra.Extra[5] ^= 1
	names, err = DecodeNames([]*zip.File{extra}, "cp437")
	if err != nil || names[0] != "legacy.txt" {
		t.Fatalf("names=%q err=%v", names, err)
	}
}

func TestInvalidUnicodeMetadata(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"bad\xff.txt", "bad\x00.txt"} {
		f := entry(raw)
		f.Flags = 0x800
		if _, err := DecodeNames([]*zip.File{f}, "cp932"); err == nil {
			t.Fatalf("invalid declared UTF-8 accepted: %q", raw)
		}
	}
	f := entry("ok.txt")
	f.Extra = []byte{0x75, 0x70, 0xff, 0xff}
	if _, err := DecodeNames([]*zip.File{f}, "utf-8"); err != nil {
		t.Fatal(err)
	}
}

func TestUTF8AndASCIIArchives(t *testing.T) {
	t.Parallel()
	for _, files := range [][]*zip.File{nil, {entry("readme.txt")}, {entry("日本語.txt")}} {
		if p := Inspect(files); p.Suggested != "utf-8" {
			t.Fatalf("expected UTF-8: %+v", p)
		}
	}
}

func TestPreviewBoundAndAllNamesValidated(t *testing.T) {
	t.Parallel()
	files := make([]*zip.File, 20)
	for i := range files {
		files[i] = entry("readme.txt")
	}
	files = append(files, entry("invalid\xff.txt"))
	for _, c := range Inspect(files).Candidates {
		if len(c.Names) > 5 {
			t.Fatal("unbounded preview")
		}
		if c.Encoding == "utf-8" {
			t.Fatal("entry beyond preview was not validated")
		}
	}
}
