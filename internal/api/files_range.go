package api

// files_range.go — Range 语义(naslo-d9x.3):单段 Range → 206/416;
// multi-part Range 回落整读 200(旧仓只支持单段并 422 拒绝多段;naslo 裁决
// 为"回落整读"——多段 Range 是客户端能力探测的常见形态,单连接多段复用
// 不在读面承诺内,完整 200 永远是语义安全的答案)。
//
// resolveRange 的解析形状搬运自旧仓 files_io.go:前缀范围
// (bytes=-N,超界截断)、开尾范围(bytes=a-)、闭区间(end 超界截断)、
// start ≥ size → 416 RANGE_NOT_SATISFIABLE(Content-Range: bytes */size,
// 由调用方落头)。

import (
	"strconv"
	"strings"

	"naslo/internal/errs"
)

type rangeKind int

const (
	rangeNone   rangeKind = iota // no Range: full body, 200
	rangeSingle                  // one byte range: 206 (416 when unsatisfiable)
	rangeMulti                   // comma-separated ranges: fall back to full 200
)

// rangeSpec is a parsed request range. For rangeSingle, start<0 marks a
// suffix range (last -start bytes); end<0 marks an open-ended range.
type rangeSpec struct {
	kind  rangeKind
	start int64
	end   int64
}

// parseRangeSpec parses the request's range string. Malformed shapes are
// deterministic SCHEMA_INVALID refusals (422) — never reinterpreted.
func parseRangeSpec(spec string) (rangeSpec, error) {
	if spec == "" {
		return rangeSpec{kind: rangeNone}, nil
	}
	t := strings.TrimSpace(spec)
	if strings.Contains(t, ",") {
		return rangeSpec{kind: rangeMulti}, nil
	}
	unit, rng, ok := strings.Cut(t, "=")
	if !ok || unit != "bytes" {
		return rangeSpec{}, errs.E(errs.CodeSchemaInvalid,
			"files: range must use the bytes unit (bytes=a-b, bytes=a-, bytes=-N)", "field", "range")
	}
	a, b, ok := strings.Cut(rng, "-")
	if !ok {
		return rangeSpec{}, errs.E(errs.CodeSchemaInvalid,
			"files: range must be bytes=a-b", "field", "range")
	}
	if a == "" {
		// Suffix range: the last N bytes (N>0; N>size clamps).
		n, perr := strconv.ParseInt(b, 10, 64)
		if perr != nil || n <= 0 {
			return rangeSpec{}, errs.E(errs.CodeSchemaInvalid,
				"files: suffix range must be bytes=-N with N > 0", "field", "range")
		}
		return rangeSpec{kind: rangeSingle, start: -n, end: -1}, nil
	}
	start, perr := strconv.ParseInt(a, 10, 64)
	if perr != nil || start < 0 {
		return rangeSpec{}, errs.E(errs.CodeSchemaInvalid,
			"files: range start must be a non-negative integer", "field", "range")
	}
	end := int64(-1)
	if b != "" {
		end, perr = strconv.ParseInt(b, 10, 64)
		if perr != nil {
			return rangeSpec{}, errs.E(errs.CodeSchemaInvalid,
				"files: range end must be an integer", "field", "range")
		}
		if end < start {
			return rangeSpec{}, errs.E(errs.CodeSchemaInvalid,
				"files: range end must be >= range start", "field", "range")
		}
	}
	return rangeSpec{kind: rangeSingle, start: start, end: end}, nil
}

// resolve maps the parsed spec onto an object of the given size. Full reads
// (none/multi) address [0, size-1]; an empty file yields the empty section
// [0, -1] with Content-Length 0 (a 200 body of zero bytes). A single range
// whose start is at/after the end of the object is 416.
func (rs rangeSpec) resolve(size int64) (start, end int64, err error) {
	switch rs.kind {
	case rangeSingle:
		start, end = rs.start, rs.end
		if start < 0 { // suffix: last -start bytes, clamped to the object
			n := -start
			if n > size {
				n = size
			}
			start = size - n
		}
		if end < 0 {
			end = size - 1
		}
		if end >= size {
			end = size - 1
		}
		if start >= size {
			return 0, 0, errs.E(CodeRangeNotSatisfiable,
				"files: range start is beyond the object",
				"size", strconv.FormatInt(size, 10))
		}
		return start, end, nil
	default: // rangeNone, rangeMulti: the whole object (multi = full 200)
		return 0, size - 1, nil
	}
}
