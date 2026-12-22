// 路径纯函数(naslo-f7k.1):自旧仓 Nexora internal/domains/sharing/sharing.go
// 搬运 NormalizePath/overlaps/保留前缀(docs/reusable-code.md #19),按 naslo
// 词汇重命名:resource.E(ErrSchemaInvalid) → errs.E(CodeSchemaInvalid);
// 保留前缀 `.nas-` 换新命名 `.naslo-`(reusable-code #19 裁决)。纯函数:零
// IO、零依赖(只 import 标准库与 errs),同输入恒同输出;配套测试为旧仓
// sharing_test.go / reserved_path_test.go 的逐场景移植(场景号见测试注释)。
package sharing

import (
	"strings"

	"naslo/internal/errs"
)

// 路径上限(旧仓 implementation-conventions §1.1,逐字移植):每个组件
// 1—255 字节、不含 '/'、NUL、"." 与 "..";一条路径至多 256 个组件、
// canonical 全文至多 4096 字节。超限拒绝,不截断。
const (
	// MaxRelativePathSegmentBytes caps the byte length of one component.
	MaxRelativePathSegmentBytes = 255
	// MaxRelativePathSegments caps the component count of one path.
	MaxRelativePathSegments = 256
	// MaxRelativePathBytes caps the canonical joined path ("a/b/c",
	// separators included).
	MaxRelativePathBytes = 4096
)

// ReservedFolderPrefix is the sidecar namespace prefix the data plane pins
// under the space's view root (旧仓 files.md §3.1 的 ".nas-",按 naslo 命名
// 换为 ".naslo-";docs/02-requirements-summary.md §6:Shared Folder 只引用
// 真实用户目录)。共享目录(以及由其派生的协议导出)永远不能命名该命名空间
// 内的路径:路径组件以保留前缀开头即在准入处拒绝。
const ReservedFolderPrefix = ".naslo-"

// NormalizePath canonicalizes a shared-folder relative path: split on '/',
// collapse leading/trailing/duplicate slashes and "." segments, reject ".."
// (path escape) and an empty result, and enforce the limits above. NFC
// normalization (and its collision detection) is deliberately out of scope
// (旧仓裁决): components are stored byte-exact, so two spellings of the
// same name stay distinct instead of silently merging.
func NormalizePath(p string) (string, error) {
	trimmed := strings.Trim(p, "/")
	segments := strings.Split(trimmed, "/")
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		switch seg {
		case "", ".":
			continue // collapsed
		case "..":
			return "", errs.E(errs.CodeSchemaInvalid,
				`relative path must not contain ".." segments`, "field", "path")
		default:
			if strings.ContainsRune(seg, '\x00') {
				return "", errs.E(errs.CodeSchemaInvalid,
					"relative path segment must not contain NUL", "field", "path")
			}
			if len(seg) > MaxRelativePathSegmentBytes {
				return "", errs.E(errs.CodeSchemaInvalid,
					"relative path segment exceeds 255 bytes", "field", "path")
			}
			if strings.HasPrefix(seg, ReservedFolderPrefix) {
				return "", errs.E(errs.CodeSchemaInvalid,
					"relative path must not enter the reserved .naslo- service namespace",
					"field", "path")
			}
			out = append(out, seg)
		}
	}
	if len(out) == 0 {
		return "", errs.E(errs.CodeSchemaInvalid,
			"relative path must name at least one segment", "field", "path")
	}
	if len(out) > MaxRelativePathSegments {
		return "", errs.E(errs.CodeSchemaInvalid,
			"relative path exceeds 256 segments", "field", "path")
	}
	if total := len(strings.Join(out, "/")); total > MaxRelativePathBytes {
		return "", errs.E(errs.CodeSchemaInvalid,
			"relative path exceeds 4096 bytes", "field", "path")
	}
	return strings.Join(out, "/"), nil
}

// overlaps reports whether two canonical folder paths conflict: equal paths
// or one being a segment-boundary prefix (ancestor directory) of the other.
// 字符级前缀不是重叠:"a/b" 与 "a/bc" 无冲突(旧仓场景,逐字移植)。
func overlaps(a, b string) bool {
	if a == b {
		return true
	}
	return strings.HasPrefix(b, a+"/") || strings.HasPrefix(a, b+"/")
}
