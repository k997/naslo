package sharing

// 路径纯函数测试:自旧仓 Nexora internal/domains/sharing/sharing_test.go
// 与 reserved_path_test.go 逐场景移植(naslo-f7k.1;docs/reusable-code.md
// #19)。旧断言经 resource.Is(err, ErrSchemaInvalid),本仓词汇为
// errs.CodeSchemaInvalid,场景与期望逐一保持不变。

import (
	"strings"
	"testing"

	"naslo/internal/errs"
)

// TestNormalizePath 移植旧仓 sharing_test.go/TestNormalizePath。
func TestNormalizePath(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"a/b/c", "a/b/c"},
		{"/a/b/", "a/b"},
		{"a//b/./c", "a/b/c"},
		{"//x///y/.", "x/y"},
		{"single", "single"},
	}
	for _, c := range cases {
		got, err := NormalizePath(c.in)
		if err != nil {
			t.Errorf("NormalizePath(%q): %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("NormalizePath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"", "/", ".", "./", "a/../b", "../x", "a/.."} {
		if _, err := NormalizePath(bad); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("NormalizePath(%q): err = %v, want SCHEMA_INVALID", bad, err)
		}
	}
}

// TestNormalizePathLimits 移植旧仓 TestNormalizePathLimits(conventions
// §1.1 边界):255 字节段、256 段、4095/4096 字节全文必须通过;256 字节
// 段、257 段、超 4096、NUL 必须拒。
func TestNormalizePathLimits(t *testing.T) {
	segs255 := make([]string, MaxRelativePathSegments) // 256 × 1 byte = 511 bytes total
	for i := range segs255 {
		segs255[i] = "s"
	}
	segs4095 := make([]string, 16) // 16 × 255 + 15 separators = 4095
	for i := range segs4095 {
		segs4095[i] = strings.Repeat("a", MaxRelativePathSegmentBytes)
	}
	segs4096 := make([]string, 17) // 17 × 240 + 16 separators = 4096
	for i := range segs4096 {
		segs4096[i] = strings.Repeat("b", 240)
	}
	for _, c := range []struct {
		name string
		in   string
	}{{"255-byte segment", strings.Repeat("a", MaxRelativePathSegmentBytes)},
		{"256 segments", strings.Join(segs255, "/")},
		{"4095 bytes total", strings.Join(segs4095, "/")},
		{"4096 bytes total", strings.Join(segs4096, "/")}} {
		if _, err := NormalizePath(c.in); err != nil {
			t.Errorf("%s: err = %v, want nil", c.name, err)
		}
	}

	segs257 := make([]string, MaxRelativePathSegments+1) // 257 × 1 byte
	for i := range segs257 {
		segs257[i] = "s"
	}
	overTotal := make([]string, 17) // 17 × 241 + 16 separators = 4113 bytes
	for i := range overTotal {
		overTotal[i] = strings.Repeat("c", MaxRelativePathSegmentBytes-14)
	}
	for _, bad := range []struct{ name, in string }{
		{"256-byte segment", strings.Repeat("a", MaxRelativePathSegmentBytes+1)},
		{"257 segments", strings.Join(segs257, "/")},
		{"over 4096 bytes total", strings.Join(overTotal, "/")},
		{"NUL byte", "a\x00b"},
		{"NUL in later segment", "ok/\x00"},
	} {
		if _, err := NormalizePath(bad.in); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", bad.name, err)
		}
	}
}

// TestOverlaps 移植旧仓 TestOverlaps:段边界重叠,字符级前缀不是重叠。
func TestOverlaps(t *testing.T) {
	cases := []struct {
		a, b     string
		overlaps bool
	}{
		{"a/b", "a/b", true},
		{"a", "a/b", true},
		{"a/b", "a/b/c", true},
		{"a/b", "a/bc", false}, // prefix at character level, not segment level
		{"a/b", "c/d", false},
		{"ab", "a/b", false},
	}
	for _, c := range cases {
		if got := overlaps(c.a, c.b); got != c.overlaps {
			t.Errorf("overlaps(%q, %q) = %v, want %v", c.a, c.b, got, c.overlaps)
		}
	}
}

// TestNormalizePathReservedComponents 移植旧仓 reserved_path_test.go
// /TestNormalizePathReservedComponents(前缀换 .naslo-):保留命名空间在
// 根、深度、任意段都拒;普通点文件段合法。
func TestNormalizePathReservedComponents(t *testing.T) {
	for _, p := range []string{".naslo-staging", ".naslo-trash/x", "a/.naslo-staging/b", "/.naslo-staging/"} {
		if _, err := NormalizePath(p); err == nil {
			t.Fatalf("NormalizePath(%q) must refuse the reserved .naslo- namespace", p)
		}
	}
	ok, err := NormalizePath("media/.staging") // non-reserved dotfile stays legal
	if err != nil || ok != "media/.staging" {
		t.Fatalf("NormalizePath(media/.staging) = %q, %v; want no refusal", ok, err)
	}
}
