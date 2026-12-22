//go:build linux

package files

// extract_test.go — 归档解压写面钉测(naslo-d9x.9,architecture.md §6.2
// 「归档解压同样拒绝路径逃逸和超出授权范围的内容」)。每样恶意样例一枚
// 红→绿钉测:钉 typed 拒绝码,并钉"零树效果"——拒绝前后视图根快照逐字
// 相等(拒绝先于效果,zip-slip 样例永远到不了 openat)。
//
// 样例字节全部在测试内用真实 zip 字节构造(archive/zip writer;谎报头的
// 样例走 CreateRaw,central directory 按声明值原样落地)。

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// extractAuthorizer records judgments so tests can pin the authorization
// order and the action words.
type extractAuthorizer struct {
	refuse          bool
	refuseWriteOnly bool
	seen            []string
}

func (a *extractAuthorizer) Authorize(_ context.Context, principal, action, rootID, path string) error {
	a.seen = append(a.seen, principal+"|"+action+"|"+rootID+"|"+path)
	if a.refuse || (a.refuseWriteOnly && action == ExtractWriteAction) {
		return errs.E(errs.CodePermissionDenied, "extract-test: refused by policy")
	}
	return nil
}

func (a *extractAuthorizer) AuthorizeRoot(_ context.Context, principal, action, rootID string) error {
	return a.Authorize(context.Background(), principal, action, rootID, "")
}

func newExtractFixture(t *testing.T) (*ExtractService, string, *extractAuthorizer) {
	t.Helper()
	root := t.TempDir()
	auth := &extractAuthorizer{}
	svc, err := NewExtractService(mapRootResolver{testRootID: root}, auth, ExtractConfig{})
	if err != nil {
		t.Fatalf("NewExtractService: %v", err)
	}
	return svc, root, auth
}

// extractWriteViewFile seeds a file inside the view root (test-side path
// write: the fixture, not the data plane).
func extractWriteViewFile(t *testing.T, viewRoot, rel, content string) {
	t.Helper()
	p := filepath.Join(viewRoot, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// extractMember is one archive member spec; mode selects dir/symlink/regular.
type extractMember struct {
	name    string
	content string
	mode    fs.FileMode
}

// extractWriteZip builds a REAL zip archive at viewRoot/rel from the members.
func extractWriteZip(t *testing.T, viewRoot, rel string, members []extractMember) {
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
		name := m.name
		fh := &zip.FileHeader{Name: name}
		mode := m.mode
		if mode == 0 {
			mode = 0o600
		}
		fh.SetMode(mode)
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

// extractWriteLyingZip builds a real zip whose single member LIES in the
// central directory: declared size 8, actual stored payload 64 bytes
// (CreateRaw: the writer takes the declared sizes as given).
func extractWriteLyingZip(t *testing.T, viewRoot, rel, name string) {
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
	payload := strings.Repeat("A", 64)
	fh := &zip.FileHeader{Name: name, Method: zip.Store}
	fh.SetMode(0o600)
	// The declared size is the lie (8 vs the 64-byte payload); the CRC is
	// self-consistent so the refusal must come from the budget gate, not a
	// parse failure.
	fh.UncompressedSize64 = 8
	fh.CompressedSize64 = uint64(len(payload))
	fh.CRC32 = crc32.ChecksumIEEE([]byte(payload))
	w, err := zw.CreateRaw(fh)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

// extractSnapshot records every view-root path (the honest full state,
// staging namespace included) so refusals can be pinned zero-effect.
func extractSnapshot(t *testing.T, viewRoot string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(viewRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(viewRoot, p)
		if err != nil {
			return err
		}
		out = append(out, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func extractAssertZeroEffect(t *testing.T, viewRoot string, before []string) {
	t.Helper()
	after := extractSnapshot(t, viewRoot)
	if strings.Join(before, "\n") != strings.Join(after, "\n") {
		t.Fatalf("refusal was not zero-effect:\nbefore: %v\nafter:  %v", before, after)
	}
}

func extractExpectEscape(t *testing.T, err error, wantReason string) {
	t.Helper()
	if err == nil {
		t.Fatalf("wanted ARCHIVE_ESCAPE refusal, got success")
	}
	if !errs.Is(err, CodeArchiveEscape) {
		t.Fatalf("wanted ARCHIVE_ESCAPE, got %v", err)
	}
	if wantReason != "" {
		var e *errs.Error
		if !errors.As(err, &e) || !strings.Contains(e.Details["reason"], wantReason) {
			t.Fatalf("refusal detail reason does not mention %q: %v (%v)", wantReason, err, e)
		}
	}
}

func extractFailureRow(t *testing.T, res ExtractResult, entry string) ExtractEntryFailure {
	t.Helper()
	for _, f := range res.Failures {
		if f.Entry == entry {
			return f
		}
	}
	t.Fatalf("no failure row for entry %q in %+v", entry, res.Failures)
	return ExtractEntryFailure{}
}

func extractRequireCode(t *testing.T, err error, code errs.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("wanted %s refusal, got success", code)
	}
	if !errs.Is(err, code) {
		t.Fatalf("wanted %s, got %v", code, err)
	}
}

// --- 恶意样例钉测:每样拒绝码 + 零树效果 -------------------------------------

// 样例 1:zip-slip(../ 上溯)。
func TestExtractRejectsZipSlip(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	if err := os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "../../evil.txt", content: "slipped"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	extractExpectEscape(t, err, "dot/empty segment")
	extractAssertZeroEffect(t, viewRoot, before)
	if _, serr := os.Lstat(filepath.Join(viewRoot, "evil.txt")); serr == nil {
		t.Fatal("zip-slip wrote outside the destination scope")
	}
}

// 样例 2:绝对路径(/etc/...)。
func TestExtractRejectsAbsolutePath(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "/etc/naslo-evil.conf", content: "absolute"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	extractExpectEscape(t, err, "absolute member name")
	extractAssertZeroEffect(t, viewRoot, before)
}

// 样例 3:盘符 / UNC 形状。
func TestExtractRejectsDriveLetterAndUNC(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	for _, name := range []string{"C:/evil.txt", `\\server\share\x`} {
		extractWriteZip(t, viewRoot, "src.zip", []extractMember{{name: name, content: "x"}})
		before := extractSnapshot(t, viewRoot)
		_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
			Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
		})
		extractExpectEscape(t, err, "drive-letter/UNC")
		extractAssertZeroEffect(t, viewRoot, before)
	}
}

// 样例 4:压缩包内嵌 symlink 条目(指向目标)。整包拒绝:本面不物化
// symlink,同包"先 symlink 后穿写"的链在预检就断(零树效果)。
func TestExtractRejectsSymlinkMemberChain(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "out", content: "../../../../outside", mode: fs.ModeSymlink | 0o777},
		{name: "out/evil.txt", content: "through the link"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodeUnsupported)
	extractAssertZeroEffect(t, viewRoot, before)
	if _, serr := os.Lstat(filepath.Join(viewRoot, "dest", "out")); serr == nil {
		t.Fatal("symlink member was materialized inside the destination")
	}
}

// 样例 5:外部预埋 symlink 穿写(压缩包本身干净,成员路径穿过目标目录
// 里已有的 symlink)。写面逐段 O_NOFOLLOW → ELOOP → typed 拒绝,墙外目标
// 一字不动。
func TestExtractRefusesThroughPlantedSymlink(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	outside := t.TempDir()
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	if err := os.Symlink(outside, filepath.Join(viewRoot, "dest", "out")); err != nil {
		t.Fatal(err)
	}
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "out/evil.txt", content: "through the planted link"},
	})
	before := extractSnapshot(t, viewRoot)
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("per-entry refusal expected, whole-archive refused: %v", err)
	}
	if res.State != ExtractFailed || res.Failed != 1 {
		t.Fatalf("wanted FAILED/1, got %+v", res)
	}
	row := extractFailureRow(t, res, "out/evil.txt")
	// O_NOFOLLOW 拒绝轴:本内核对 symlink 后 O_DIRECTORY|O_NOFOLLOW 答
	// ENOTDIR,mapOpenErring 按既有读面语义映射 NOT_FOUND(datapath.go 注:
	// "Linux answers ENOTDIR for a symlink-to-directory behind
	// O_DIRECTORY|O_NOFOLLOW")——拒绝轴保留,不是跟随。
	if row.Code != string(errs.CodeNotFound) {
		t.Fatalf("wanted the read-face NOT_FOUND refusal axis, got %+v", row)
	}
	if _, serr := os.Lstat(filepath.Join(outside, "evil.txt")); serr == nil {
		t.Fatal("member landed outside the imported space through the planted symlink")
	}
	extractAssertZeroEffect(t, viewRoot, before)
}

// 样例 6:保留命名空间段(.naslo-staging / .zfs/snapshot)。
func TestExtractRejectsReservedNamespaces(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	for _, name := range []string{".naslo-staging/x", "sub/.zfs/snapshot/y", ".naslo-trash/x"} {
		extractWriteZip(t, viewRoot, "src.zip", []extractMember{{name: name, content: "x"}})
		before := extractSnapshot(t, viewRoot)
		_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
			Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
		})
		extractExpectEscape(t, err, "reserved namespace")
		extractAssertZeroEffect(t, viewRoot, before)
	}
}

// --- 资源上限钉测(照 preview.go 炸弹门纪律) ---------------------------------

// 上限:条目数。
func TestExtractRejectsTooManyEntries(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	svc.cfg.MaxEntries = 2
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "a.txt", content: "a"}, {name: "b.txt", content: "b"}, {name: "c.txt", content: "c"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodePayloadTooLarge)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 上限:总解压字节(按 central directory 声明值求和,任何解压前拒绝)。
func TestExtractRejectsOverBudgetExpansion(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	svc.cfg.MaxTotalBytes = 16
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "a.bin", content: strings.Repeat("0", 10)},
		{name: "b.bin", content: strings.Repeat("0", 10)},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodePayloadTooLarge)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 上限:单成员尺寸。
func TestExtractRejectsOversizeMember(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	svc.cfg.MaxEntryBytes = 8
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "big.bin", content: strings.Repeat("0", 64)},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodePayloadTooLarge)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 上限:归档源本身(打开句柄 fstat,读一个字节之前拒绝)。
func TestExtractRejectsOversizeArchive(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	svc.cfg.MaxArchiveBytes = 4
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{{name: "a.txt", content: "hello"}})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodePayloadTooLarge)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 上限:嵌套深度(深嵌套炸弹形状)。
func TestExtractRejectsDeepNesting(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	svc.cfg.MaxEntryDepth = 2
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "a/b/c/d/f.txt", content: "deep"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodePayloadTooLarge)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 谎报头:声明 8 字节、实际 64 字节的成员。实测(2026-10-07,go.mod 工具链):
// stdlib zip 读面对 declared<actual 的成员在首次读即 ErrFormat 拒绝(Store 与
// Deflate 同),所以本钉钉的是"谎报成员逐条目拒绝、目标树不出现该成员、
// staging 清扫干净"——拒绝码携带 stdlib 逐字原因(IO_ERROR 族;实现里另有
// PAYLOAD_TOO_LARGE 有界复制腿作未来 stdlib 行为漂移的保险)。
func TestExtractRefusesLyingHeader(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteLyingZip(t, viewRoot, "src.zip", "liar.bin")
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("per-entry refusal expected, whole-archive refused: %v", err)
	}
	if res.State != ExtractFailed || res.Failed != 1 {
		t.Fatalf("wanted FAILED/1, got %+v", res)
	}
	row := extractFailureRow(t, res, "liar.bin")
	if row.Code != CodeIOError || !strings.Contains(row.Reason, "not a valid zip file") {
		t.Fatalf("wanted IO_ERROR with the verbatim stdlib reason, got %+v", row)
	}
	if _, serr := os.Lstat(filepath.Join(viewRoot, "dest", "liar.bin")); serr == nil {
		t.Fatal("the lying member's bytes landed in the view tree")
	}
	// staging 清扫同规:解压结束后不留残料。
	entries, rerr := os.ReadDir(filepath.Join(viewRoot, stagingNamespace))
	if rerr != nil {
		t.Fatal(rerr)
	}
	if len(entries) != 0 {
		t.Fatalf("staging residue after extraction: %v", entries)
	}
}

// --- 行为钉测:落地、不覆盖、三态、授权顺序 ----------------------------------

func TestExtractHappyPath(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "docs/", content: "", mode: fs.ModeDir},
		{name: "docs/readme.md", content: "# hello"},
		{name: "docs/deep/nested/leaf.txt", content: "leaf"},
		{name: "top.bin", content: "top"},
	})
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.State != ExtractSucceeded || res.Done != 4 || res.Failed != 0 {
		t.Fatalf("wanted SUCCEEDED/4 done, got %+v", res)
	}
	for rel, want := range map[string]string{
		"dest/docs/readme.md":            "# hello",
		"dest/docs/deep/nested/leaf.txt": "leaf",
		"dest/top.bin":                   "top",
	} {
		b, rerr := os.ReadFile(filepath.Join(viewRoot, filepath.FromSlash(rel)))
		if rerr != nil {
			t.Fatalf("%s missing after extraction: %v", rel, rerr)
		}
		if string(b) != want {
			t.Fatalf("%s content drift: %q", rel, b)
		}
	}
}

// 解压绝不覆盖在位对象(§6.2 覆盖必须重新检查目标版本——本面一律
// NOREPLACE,冲突逐条目 TARGET_OCCUPIED)。
func TestExtractNeverOverwrites(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteViewFile(t, viewRoot, "dest/incumbent.txt", "incumbent")
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "incumbent.txt", content: "hostile replacement"},
	})
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.State != ExtractFailed || res.Failed != 1 {
		t.Fatalf("wanted FAILED/1, got %+v", res)
	}
	row := extractFailureRow(t, res, "incumbent.txt")
	if row.Code != CodeTargetOccupied {
		t.Fatalf("wanted TARGET_OCCUPIED, got %+v", row)
	}
	if got := extractReadFile(t, viewRoot, "dest/incumbent.txt"); got != "incumbent" {
		t.Fatalf("incumbent was overwritten: %q", got)
	}
}

func extractReadFile(t *testing.T, viewRoot, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(viewRoot, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 目标目录门:不存在 → NOT_FOUND;是文件 → SCHEMA_INVALID;保留命名空间
// → SCHEMA_INVALID;空 destDir → SCHEMA_INVALID。
func TestExtractDestinationGates(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{{name: "a.txt", content: "a"}})
	extractWriteViewFile(t, viewRoot, "plain.txt", "file")

	if _, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID, Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "missing"}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing destination: wanted NOT_FOUND, got %v", err)
	}
	if _, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID, Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "plain.txt"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("file destination: wanted SCHEMA_INVALID, got %v", err)
	}
	if _, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID, Principal: "alice", ArchiveRel: "src.zip", DestDirRel: stagingNamespace}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("reserved destination: wanted SCHEMA_INVALID, got %v", err)
	}
	if _, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID, Principal: "alice", ArchiveRel: "src.zip", DestDirRel: ""}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty destination: wanted SCHEMA_INVALID, got %v", err)
	}
	if _, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID, Principal: "alice", ArchiveRel: stagingNamespace + "/x", DestDirRel: "d"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("reserved archive source: wanted SCHEMA_INVALID, got %v", err)
	}
}

// 授权顺序即语义:第一个判定永远是归档源的 files.read,第二个是目标范围的
// files.write;写授权拒绝时归档从未被打开(不存在的归档路径也答
// PERMISSION_DENIED 而不是 NOT_FOUND——存在性不泄露)。
func TestExtractAuthorizationBeforeExistence(t *testing.T) {
	svc, viewRoot, auth := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	auth.refuse = true
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "ghost.zip", DestDirRel: "dest",
	})
	if !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("wanted PERMISSION_DENIED before any existence answer, got %v", err)
	}
	if len(auth.seen) != 1 || auth.seen[0] != "alice|"+ExtractReadAction+"|"+testRootID+"|ghost.zip" {
		t.Fatalf("the first judged action must be the archive read: %v", auth.seen)
	}

	// 只拒写:读授权通过、写授权拒绝——顺序钉死,且 ghost.zip 从未被打开
	// (它不存在;若是先开归档,答的会是 NOT_FOUND)。
	auth.refuse = false
	auth.refuseWriteOnly = true
	_, err = svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "ghost.zip", DestDirRel: "dest",
	})
	if !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("wanted PERMISSION_DENIED on the write leg, got %v", err)
	}
	if len(auth.seen) != 3 ||
		auth.seen[1] != "alice|"+ExtractReadAction+"|"+testRootID+"|ghost.zip" ||
		auth.seen[2] != "alice|"+ExtractWriteAction+"|"+testRootID+"|dest" {
		t.Fatalf("authorization order broken: %v", auth.seen)
	}
}

// symlink 归档源:读面 O_NOFOLLOW 拒绝,绝不跟出导入空间。
func TestExtractRefusesSymlinkArchive(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	outside := t.TempDir()
	src := filepath.Join(outside, "real.zip")
	if err := os.WriteFile(src, []byte("not even a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src, filepath.Join(viewRoot, "link.zip")); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "link.zip", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodeUnsupported)
}

// 构造门:nil Authorizer 与负数上限都拒绝(0 取缺省,preview.go 同款)。
func TestExtractConstructionGates(t *testing.T) {
	root := t.TempDir()
	roots := mapRootResolver{testRootID: root}
	if _, err := NewExtractService(roots, nil, ExtractConfig{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil authorizer accepted: %v", err)
	}
	if _, err := NewExtractService(nil, allowAllAuthorizer{}, ExtractConfig{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil roots accepted: %v", err)
	}
	if _, err := NewExtractService(roots, allowAllAuthorizer{}, ExtractConfig{MaxTotalBytes: -1}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("negative cap accepted: %v", err)
	}
	svc, err := NewExtractService(roots, allowAllAuthorizer{}, ExtractConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if svc.cfg.MaxTotalBytes != DefaultMaxExtractTotalBytes || svc.cfg.MaxEntries != DefaultMaxExtractEntries {
		t.Fatalf("zero config did not take defaults: %+v", svc.cfg)
	}
}

// 三态:落地后的目录名 durability 腿失败 → UNCERTAIN(名字可见、持久性
// 未证,绝不记 FAILED 谎报未发生)。
func TestExtractUncertainOnDurabilityLoss(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "d/", content: "", mode: fs.ModeDir},
	})
	realFsync := fsyncFdFn
	t.Cleanup(func() { fsyncFdFn = realFsync })
	fsyncFdFn = func(int) error { return errors.New("extract-test: fsync lost") }
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.State != ExtractUncertain {
		t.Fatalf("wanted UNCERTAIN after a lost durability proof, got %+v", res)
	}
	if len(res.Errors) == 0 {
		t.Fatal("the lost durability proof left no evidence row")
	}
	if _, serr := os.Lstat(filepath.Join(viewRoot, "dest", "d")); serr != nil {
		t.Fatal("the landed directory vanished")
	}
}

// 崩溃/拒绝同规:任何出口 staging 残料都被有界清扫。
func TestExtractStagingSweptOnPerEntryFailure(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteViewFile(t, viewRoot, "dest/occupied.txt", "incumbent")
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "occupied.txt", content: "conflict"},
		{name: "fresh.txt", content: "fresh"},
	})
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.State != ExtractFailed || res.Done != 1 || res.Failed != 1 {
		t.Fatalf("wanted FAILED with 1 done + 1 failed, got %+v", res)
	}
	entries, rerr := os.ReadDir(filepath.Join(viewRoot, stagingNamespace))
	if rerr != nil {
		t.Fatal(rerr)
	}
	if len(entries) != 0 {
		t.Fatalf("staging residue: %v", entries)
	}
	if got := extractReadFile(t, viewRoot, "dest/fresh.txt"); got != "fresh" {
		t.Fatalf("the non-conflicting member did not land: %q", got)
	}
}

// 非法 zip:typed SCHEMA_INVALID,零树效果。
func TestExtractRefusesNonArchive(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteViewFile(t, viewRoot, "src.zip", "this is not a zip")
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodeSchemaInvalid)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 编译期钉住三态词汇(报告词表的事实来源)。
func TestExtractStateVocabulary(t *testing.T) {
	if ExtractSucceeded != "SUCCEEDED" || ExtractFailed != "FAILED" || ExtractUncertain != "UNCERTAIN" {
		t.Fatal("extraction state vocabulary drifted")
	}
	if CodeArchiveEscape != "ARCHIVE_ESCAPE" {
		t.Fatal("escape wire code drifted")
	}
}

// --- 取消与预算(naslo-upaog)-------------------------------------------------
//
// 断连/预算到点的 pass 必须停在下一次可观察的边界:已落地成员保留事实,
// 未触达成员如实按「未执行」入账(TIMEOUT),目标锁随 return 释放——
// 绝不无限持有 keyedLocks 的不可取消锁。

// TestExtractCanceledBeforeScan:入口即取消——扫描腿(零树效果)typed 拒
// TIMEOUT,文件树一字不动,锁表回收。
func TestExtractCanceledBeforeScan(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "docs/readme.md", content: "# hello"},
		{name: "top.bin", content: "top"},
	})
	before := extractSnapshot(t, viewRoot)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := svc.Extract(ctx, ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodeTimeout)
	extractAssertZeroEffect(t, viewRoot, before)
	if len(svc.locks.locks) != 0 {
		t.Fatalf("destination lock not released after the refused pass: %v", svc.locks.locks)
	}
}

// cancelOnReserveQuotaGate 在受理腿(扫描后、落地前)取消父 ctx:取消
// 落点由此确定性地钉在 pass-2 起点之前——成员界检查点必须在第一个成
// 员前观察到它(naslo-upaog;时序触发(timer+大档案)在满树负载下会
// 漂进扫描腿,不采用)。
type cancelOnReserveQuotaGate struct {
	cancel context.CancelFunc
}

func (g *cancelOnReserveQuotaGate) EvaluateWrite(context.Context, QuotaWrite) error { return nil }
func (g *cancelOnReserveQuotaGate) RecordWriteUsage(context.Context, QuotaWrite)    {}
func (g *cancelOnReserveQuotaGate) ReserveWrite(context.Context, QuotaWrite) error {
	g.cancel()
	return nil
}
func (g *cancelOnReserveQuotaGate) ReleaseWrite(QuotaWrite) {}

// TestExtractCancelMidPass:落地起点取消(确定性经 quota 受理缝触发)——
// 不变量:零成员落地、全部成员 TIMEOUT 如实入账、绝不全绿、锁随
// return 释放、staging 清扫零残留。
func TestExtractCancelMidPass(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "first.bin", content: "first bytes"},
		{name: "second.bin", content: "second bytes"},
	})

	ctx, cancel := context.WithCancel(t.Context())
	restore := SwapQuotaGateForTest(&cancelOnReserveQuotaGate{cancel: cancel})
	defer restore()
	res, err := svc.Extract(ctx, ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("a canceled pass settles in-band, not as an error: %v", err)
	}
	if res.Total != 2 || res.Done != 0 || res.Failed != 2 || res.Unresolved != 0 {
		t.Fatalf("settlement = total %d done %d failed %d unresolved %d; want 2/0/2/0",
			res.Total, res.Done, res.Failed, res.Unresolved)
	}
	if res.State != ExtractFailed {
		t.Fatalf("state = %s, want FAILED after the canceled pass", res.State)
	}
	for _, fail := range res.Failures {
		if fail.Code != string(errs.CodeTimeout) {
			t.Fatalf("failure code %q (%s) is outside the cancel settlement vocabulary", fail.Code, fail.Entry)
		}
	}
	if len(svc.locks.locks) != 0 {
		t.Fatalf("destination lock not released after the canceled pass: %v", svc.locks.locks)
	}
	stagingPath := filepath.Join(viewRoot, stagingNamespace)
	if entries, derr := os.ReadDir(stagingPath); derr == nil && len(entries) > 0 {
		t.Fatalf("staging sweep left material behind: %v", entries)
	}
}

// cancelingReader 的首次 Read 先触发取消再返回一块数据:下一轮块界
// 的 ctx 检查必须以 ctx 错误收场。
type cancelingReader struct {
	cancel context.CancelFunc
	done   bool
}

func (r *cancelingReader) Read(b []byte) (int, error) {
	if !r.done {
		r.cancel()
		r.done = true
		return copy(b, "0123456789"), nil
	}
	return 0, io.EOF
}

// TestCopyMemberBoundedObservesCtx:逐块拷贝腿的取消观察——入口已取消零
// 字节写出;流中途取消返回部分计数+错误,绝不假装完成。
func TestCopyMemberBoundedObservesCtx(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var sb strings.Builder
	n, err := copyMemberBounded(ctx, &sb, strings.NewReader("payload"))
	if err == nil || n != 0 || sb.Len() != 0 {
		t.Fatalf("pre-canceled copy = (%d,%v,%q), want (0,err,\"\")", n, err, sb.String())
	}

	ctx2, cancel2 := context.WithCancel(t.Context())
	src := &cancelingReader{cancel: cancel2}
	var out bytes.Buffer
	n2, err2 := copyMemberBounded(ctx2, &out, src)
	if err2 == nil || n2 != 10 || out.Len() != 10 {
		t.Fatalf("mid-stream cancel = (%d,%v,%d bytes), want (10,err,10)", n2, err2, out.Len())
	}
}
