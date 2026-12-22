//go:build linux

package files

// extract_tar_test.go — tar.gz 解压面钉测(naslo-vkvt,zip 面两段式纪律的
// tar 移植)。每样恶意样例一枚红→绿钉测:钉 typed 拒绝码,并钉"零树效
// 果"——拒绝前后视图根快照逐字相等(拒绝先于效果,tar-slip 样例永远到
// 不了 openat)。
//
// 样例字节全部在测试内用真实 tar/gzip 字节构造(archive/tar +
// compress/gzip writer;谎报头样例走对已写出 tar 的 size 字段打补丁再
// 重包 gzip——stdlib tar writer 不写谎)。

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// tarMember is one tar fixture member spec (typeflag selects dir/reg/
// symlink/hardlink/special/global-header; 0 defaults to reg).
type tarMember struct {
	name     string
	content  string
	typeflag byte
	linkname string
	pax      map[string]string
}

// extractWriteTar builds a REAL tar archive at viewRoot/rel (gz wraps it in
// a real gzip layer).
func extractWriteTar(t *testing.T, viewRoot, rel string, gz bool, members []tarMember) {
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
	var w io.Writer = f
	if gz {
		zw := gzip.NewWriter(w)
		defer zw.Close()
		w = zw
	}
	tw := tar.NewWriter(w)
	for _, m := range members {
		h := &tar.Header{
			Name:       m.name,
			Typeflag:   m.typeflag,
			Linkname:   m.linkname,
			PAXRecords: m.pax,
		}
		if h.Typeflag == tar.TypeChar || h.Typeflag == tar.TypeBlock {
			h.Devmajor, h.Devminor = 1, 3
		}
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
		}
		h.Size = int64(len(m.content))
		if h.Typeflag == tar.TypeDir || h.Typeflag == tar.TypeSymlink ||
			h.Typeflag == tar.TypeLink || h.Typeflag == tar.TypeFifo ||
			h.Typeflag == tar.TypeChar || h.Typeflag == tar.TypeBlock ||
			h.Typeflag == tar.TypeXGlobalHeader {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			if _, err := tw.Write([]byte(m.content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
}

// --- 行为钉测:落地 ----------------------------------------------------------

func TestExtractTarGzHappyPath(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "docs/", typeflag: tar.TypeDir},
		{name: "docs/readme.md", content: "# hello"},
		{name: "docs/deep/nested/leaf.txt", content: "leaf"},
		{name: "top.bin", content: "top"},
	})
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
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
		if got := extractReadFile(t, viewRoot, rel); got != want {
			t.Fatalf("%s content drift: %q", rel, got)
		}
	}
}

// 主流生产面形状:`tar czf x .` 写 "./"-前缀成员名,首成员是归档根本身
// ("./")。前导 "./" 是词法无操作被剥除;归档根目录成员不落地也不计条目
// (目标目录已存在,落地是无操作)。
func TestExtractTarAcceptsDotSlashPrefix(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "./", typeflag: tar.TypeDir},
		{name: "./sub/", typeflag: tar.TypeDir},
		{name: "./sub/file.txt", content: "five"},
		{name: "./top.bin", content: "top"},
	})
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.State != ExtractSucceeded || res.Total != 3 || res.Done != 3 {
		t.Fatalf("wanted SUCCEEDED with 3 counted members (root member skipped), got %+v", res)
	}
	if got := extractReadFile(t, viewRoot, "dest/sub/file.txt"); got != "five" {
		t.Fatalf("dest/sub/file.txt content drift: %q", got)
	}
	if got := extractReadFile(t, viewRoot, "dest/top.bin"); got != "top" {
		t.Fatalf("dest/top.bin content drift: %q", got)
	}
}

// 未压缩 tar 同链支持(嗅探腿:ustar 魔数在 257)。
func TestExtractPlainTarHappyPath(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar", false, []tarMember{
		{name: "d/", typeflag: tar.TypeDir},
		{name: "d/f.txt", content: "plain"},
	})
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.State != ExtractSucceeded || res.Done != 2 {
		t.Fatalf("wanted SUCCEEDED/2, got %+v", res)
	}
	if got := extractReadFile(t, viewRoot, "dest/d/f.txt"); got != "plain" {
		t.Fatalf("dest/d/f.txt content drift: %q", got)
	}
}

// PAX 全局头('g')是元数据不是成员:跳过、不计条目、不阻断。
func TestExtractTarSkipsGlobalHeader(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "global", typeflag: tar.TypeXGlobalHeader, pax: map[string]string{"comment": "meta"}},
		{name: "real.txt", content: "real"},
	})
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.State != ExtractSucceeded || res.Total != 1 || res.Done != 1 {
		t.Fatalf("wanted SUCCEEDED with the global header not counted, got %+v", res)
	}
	if got := extractReadFile(t, viewRoot, "dest/real.txt"); got != "real" {
		t.Fatalf("dest/real.txt content drift: %q", got)
	}
}

// --- 恶意样例钉测:每样拒绝码 + 零树效果 -----------------------------------

// 样例 1:tar-slip(zip-slip 同款攻击移植到 tar 面,../ 上溯)。
func TestExtractTarRejectsTarSlip(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "docs/", typeflag: tar.TypeDir},
		{name: "docs/../../evil.txt", content: "slipped"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractExpectEscape(t, err, "dot/empty segment")
	extractAssertZeroEffect(t, viewRoot, before)
	if _, serr := os.Lstat(filepath.Join(viewRoot, "evil.txt")); serr == nil {
		t.Fatal("tar-slip wrote outside the destination scope")
	}
}

// 样例 2:绝对路径(/etc/...)。
func TestExtractTarRejectsAbsolutePath(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "/etc/naslo-evil.conf", content: "absolute"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractExpectEscape(t, err, "absolute member name")
	extractAssertZeroEffect(t, viewRoot, before)
}

// 样例 3:symlink 成员链(先 symlink 后穿写)。整包 UNSUPPORTED 拒绝:
// 本面不物化 symlink,链在预检就断(零树效果)。tar 的硬链接经 FileInfo
// 报告为 IsRegular,类型闸以 typeflag 为唯一轴——单独钉。
func TestExtractTarRejectsSymlinkMemberChain(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "out", typeflag: tar.TypeSymlink, linkname: "../../../../outside"},
		{name: "out/evil.txt", content: "through the link"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodeUnsupported)
	extractAssertZeroEffect(t, viewRoot, before)
	if _, serr := os.Lstat(filepath.Join(viewRoot, "dest", "out")); serr == nil {
		t.Fatal("symlink member was materialized inside the destination")
	}
}

// 样例 4:硬链接成员(FileInfo 轴是 IsRegular 的假象)。
func TestExtractTarRejectsHardlinkMember(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "top.bin", content: "top"},
		{name: "hard", typeflag: tar.TypeLink, linkname: "top.bin"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodeUnsupported)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 样例 5:特殊成员(fifo/字符设备/块设备)。
func TestExtractTarRejectsSpecialMembers(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	for _, m := range []tarMember{
		{name: "pipe", typeflag: tar.TypeFifo},
		{name: "chr", typeflag: tar.TypeChar},
		{name: "blk", typeflag: tar.TypeBlock},
	} {
		extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{m})
		before := extractSnapshot(t, viewRoot)
		_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
			Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
		})
		extractRequireCode(t, err, errs.CodeUnsupported)
		extractAssertZeroEffect(t, viewRoot, before)
	}
}

// --- 资源上限钉测(四项预算闸,超限必拒且零部分落盘) -----------------------

// 上限:条目数(流式逐头计数,zip 面同语义)。
func TestExtractTarRejectsTooManyEntries(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	svc.cfg.MaxEntries = 2
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "a.txt", content: "a"}, {name: "b.txt", content: "b"}, {name: "c.txt", content: "c"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodePayloadTooLarge)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 上限:总解压字节(按头声明值求和,任何解压前拒绝)。
func TestExtractTarRejectsOverBudgetExpansion(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	svc.cfg.MaxTotalBytes = 16
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "a.bin", content: strings.Repeat("0", 10)},
		{name: "b.bin", content: strings.Repeat("0", 10)},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodePayloadTooLarge)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 上限:单成员尺寸。
func TestExtractTarRejectsOversizeMember(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	svc.cfg.MaxEntryBytes = 8
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "big.bin", content: strings.Repeat("0", 64)},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodePayloadTooLarge)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 上限:嵌套深度(深嵌套炸弹形状)。
func TestExtractTarRejectsDeepNesting(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	svc.cfg.MaxEntryDepth = 2
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "a/b/c/d/f.txt", content: "deep"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodePayloadTooLarge)
	extractAssertZeroEffect(t, viewRoot, before)
}

// --- 落地行为与残料 ---------------------------------------------------------

// 绝不覆盖在位对象;非冲突成员照常落地;staging 残料有界清扫。
func TestExtractTarNeverOverwrites(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteViewFile(t, viewRoot, "dest/incumbent.txt", "incumbent")
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "incumbent.txt", content: "hostile replacement"},
		{name: "fresh.txt", content: "fresh"},
	})
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.State != ExtractFailed || res.Done != 1 || res.Failed != 1 {
		t.Fatalf("wanted FAILED with 1 done + 1 failed, got %+v", res)
	}
	row := extractFailureRow(t, res, "incumbent.txt")
	if row.Code != CodeTargetOccupied {
		t.Fatalf("wanted TARGET_OCCUPIED, got %+v", row)
	}
	if got := extractReadFile(t, viewRoot, "dest/incumbent.txt"); got != "incumbent" {
		t.Fatalf("incumbent was overwritten: %q", got)
	}
	if got := extractReadFile(t, viewRoot, "dest/fresh.txt"); got != "fresh" {
		t.Fatalf("the non-conflicting member did not land: %q", got)
	}
	entries, rerr := os.ReadDir(filepath.Join(viewRoot, stagingNamespace))
	if rerr != nil {
		t.Fatal(rerr)
	}
	if len(entries) != 0 {
		t.Fatalf("staging residue: %v", entries)
	}
}

// --- 解析面钉测 -------------------------------------------------------------

// 非归档字节:gzip 魔数但流损坏、无任何魔数的垃圾 → SCHEMA_INVALID,
// 零树效果。
func TestExtractTarRefusesNonArchive(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	for rel, content := range map[string]string{
		"broken.tar.gz": "\x1f\x8b this is not a gzip stream at all",
		"garbage.bin":   "plain garbage with no archive magic whatsoever",
	} {
		extractWriteViewFile(t, viewRoot, rel, content)
		before := extractSnapshot(t, viewRoot)
		_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
			Principal: "alice", ArchiveRel: rel, DestDirRel: "dest",
		})
		extractRequireCode(t, err, errs.CodeSchemaInvalid)
		extractAssertZeroEffect(t, viewRoot, before)
	}
}

// 截断流:合法 tar.gz 砍尾 → 扫描腿流错误 → 整包 SCHEMA_INVALID,零树效果
// (tar 无 central directory,截断在第一遍头扫描就暴露,等价于 zip 的
// EOCD 解析失败)。
func TestExtractTarRefusesTruncatedStream(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "a.txt", content: "hello tar"},
		{name: "b.txt", content: "second member"},
	})
	p := filepath.Join(viewRoot, "src.tar.gz")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b[:len(b)*2/3], 0o600); err != nil {
		t.Fatal(err)
	}
	before := extractSnapshot(t, viewRoot)
	_, err = svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodeSchemaInvalid)
	extractAssertZeroEffect(t, viewRoot, before)
}

// 谎报头(zip 谎报头样例的 tar 移植):头声明 8 字节、实际写 600 字节。
// stdlib tar writer 不写谎,样例走补丁:改写第一个头的 size 字段再重包
// gzip。tar 的成员边界由头的 size 定义且按 512 字节块对齐——谎报小尺寸
// 而数据跨块,下一头就落在数据中段,第一遍扫描即框架损坏,整包
// SCHEMA_INVALID 拒绝(零树效果)。这是与 zip 面逐条目拒绝不同的诚实
// 形态:zip 有 central directory 兜底,tar 没有。
func TestExtractTarRefusesLyingHeader(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: "liar.bin", content: strings.Repeat("A", 600)},
	})
	p := filepath.Join(viewRoot, "src.tar.gz")
	gzb, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gzb))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	// The size field is bytes 124..135 of the header block (12-byte octal,
	// NUL-terminated). Patch the true 600 (0o1130) down to 8; the 600-byte
	// payload spans two blocks, so the misdeclared extent lands the next
	// header read mid-payload.
	copy(raw[124:136], []byte(fmt.Sprintf("%011o\x00", 8)))
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := gzip.NewWriter(f)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	before := extractSnapshot(t, viewRoot)
	_, err = svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodeSchemaInvalid)
	extractAssertZeroEffect(t, viewRoot, before)
	if _, serr := os.Lstat(filepath.Join(viewRoot, "dest", "liar.bin")); serr == nil {
		t.Fatal("the lying member's bytes landed in the view tree")
	}
}

// 扫描预算:条目内容预算之外的解流消费(此处用超长 PAX path 记录承载)
// 超过 scanByteBudget → PAYLOAD_TOO_LARGE。gzip 膨胀炸弹在扫描腿被钉死
// 上限,而不是解到预算外才数完头。
func TestExtractTarScanBudgetBoundsDecompression(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	svc.cfg.MaxEntries = 1
	svc.cfg.MaxTotalBytes = 16
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	// One member whose PAX path record alone (~200 KiB) exceeds the scan
	// budget (16 + 1×32 KiB + 64 KiB ≈ 96 KiB): the overrun fires while the
	// stdlib still parses the record, before any name gate sees it.
	extractWriteTar(t, viewRoot, "src.tar.gz", true, []tarMember{
		{name: strings.Repeat("a", 200000), content: "x"},
	})
	before := extractSnapshot(t, viewRoot)
	_, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.tar.gz", DestDirRel: "dest",
	})
	extractRequireCode(t, err, errs.CodePayloadTooLarge)
	extractAssertZeroEffect(t, viewRoot, before)
}

// --- 共享清洗器的 zip 面 delta 钉测 ------------------------------------------

// 前导 "./" 剥除是 zip/tar 共享的 cleanMemberName 行为(一个事实源):
// zip 面同样接受 "./"-前缀成员,落地为剥除后的相对名。
func TestExtractZipAcceptsDotSlashPrefix(t *testing.T) {
	svc, viewRoot, _ := newExtractFixture(t)
	_ = os.MkdirAll(filepath.Join(viewRoot, "dest"), 0o755)
	extractWriteZip(t, viewRoot, "src.zip", []extractMember{
		{name: "./x.txt", content: "dotted"},
	})
	res, err := svc.Extract(t.Context(), ExtractRequest{RootID: testRootID, DestRootID: testRootID,
		Principal: "alice", ArchiveRel: "src.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.State != ExtractSucceeded || res.Done != 1 {
		t.Fatalf("wanted SUCCEEDED/1, got %+v", res)
	}
	if got := extractReadFile(t, viewRoot, "dest/x.txt"); got != "dotted" {
		t.Fatalf("dest/x.txt content drift: %q", got)
	}
}
