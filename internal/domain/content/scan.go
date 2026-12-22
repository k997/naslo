package content

// scan.go — 有界文件树扫描(索引构建的读取腿)。全部是文件系统只读
// 操作,发生在一切写事务外(persistence.md §2);内存有界:窗口约束
// 候选数,LimitReader 约束单文件读取字节数(超限跳过,绝不整读)。
//
// 语义钉子(naslo-dq6 同款姿态,读侧 lstat 语义):
//   - 符号链接不是索引对象:非 regular 的 DirEntry 一律计入
//     SkippedType(与 files 域「symlink 源是 present 非 regular 对象」
//     同一裁决——索引的内容是本 folder 自己的文件,不是链接目标);
//   - 目录符号链接不被下钻(fs.WalkDir 默认不 follow symlink)——
//     不存在经链接逃逸出 folder 的索引内容;
//   - 类型词表是 v1 冻结词表(textExtensions),扩表属产品决策;
//   - 走查错误(权限不足/IO)中止本 folder 的 pass 且绝不跑删除清腿:
//     一个有洞的走查无法证明"文件不在了",带着洞清删除会把有效行
//     误删(三态纪律:判不了就不判);
//   - 名序断点续走(naslo-shoo0):pass 携带上拍最后一个已处理条目的
//     rel 游标,续走按「标记等值」定位——标记之前的条目整段跳过(不
//     读、不计数、不进 witness),遇到标记条目后从其后继开始正常处理;
//     标记失踪(被删/改名)= 游标作废,清零回退从根(诚实自愈,可
//     接受丢一轮进度)。绝不按顺序比较定位:等值锚点在树形变化下仍
//     是确定的走查序地标;
//   - 走查范围证明:本拍实际处理的条目段(标记之后)每一条都被见过,
//     该段的删除缺席判断才成立;段外(含标记之前的前缀段)的行绝不
//     判缺席(下拍轮转覆盖)。

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// fileEntry is one text-candidate entry the walker yielded.
type fileEntry struct {
	rel     string // slash-normalized, folder-relative
	ext     string // lowercased extension ("" when none)
	mtimeNs int64
	size    int64
}

// walkResult is one bounded walk's outcome.
type walkResult struct {
	entries     []fileEntry // at most the read window
	skippedType int         // non-regular objects + non-text extensions processed this pass
	exhausted   bool        // the read window ran out before the tree ended
	walkCapped  bool        // the walk-entry limit ran out before the tree ended
	// resumed reports that the walk reached its resume point: marker == ""
	// (start from the root) or the marker entry was encountered by equality.
	// false = the marker never showed up — the cursor is stale and the
	// caller must reset it (nothing was processed, nothing is provable).
	resumed bool
	// lastRel is the last processed entry's rel (text candidate OR
	// skipped-type; dirs never count). "" = nothing was processed this pass.
	lastRel string
}

// walkOrderCompare orders two slash-relative paths the way filepath.WalkDir
// visits them: component-wise byte-wise lexical comparison. ReadDir sorts
// each directory's entries by name and the descent into a subdirectory
// happens immediately at that directory's own sorted position, so for two
// leaf paths the first differing component decides the visit order — a
// directory's whole subtree precedes any sibling that sorts after it. Two
// existing leaf paths can never be component-prefixes of each other (one
// path cannot be both a file and a directory prefix), so the length rule
// below is purely defensive; it keeps the order total (shorter first) for
// caller-supplied pairs. The empty path (the walk root itself) sorts first.
func walkOrderCompare(a, b string) int {
	if a == b {
		return 0
	}
	if a == "" {
		return -1
	}
	if b == "" {
		return 1
	}
	i, j := 0, 0 // byte offsets of the current component in a and b
	for {
		ca, cb := compOf(a, i), compOf(b, j)
		if ca != cb {
			return strings.Compare(ca, cb)
		}
		aDone, bDone := i+len(ca) == len(a), j+len(cb) == len(b)
		if aDone && bDone {
			return 0 // unreachable for a != b, kept for totality
		}
		if aDone {
			return -1 // a is a component-prefix of b (defensive)
		}
		if bDone {
			return 1
		}
		i, j = i+len(ca)+1, j+len(cb)+1
	}
}

// compOf returns path's component starting at offset i (the offset just
// after a '/' or 0), without allocating.
func compOf(p string, i int) string {
	if k := strings.IndexByte(p[i:], '/'); k >= 0 {
		return p[i : i+k]
	}
	return p[i:]
}

// textExtensions is the v1 frozen text-type wordlist (索引类型词表;
// architecture.md §6.3 的资源上限之一——只有词表内的扩展名会被读取).
var textExtensions = map[string]bool{
	".txt": true, ".text": true, ".md": true, ".markdown": true, ".rst": true,
	".log": true, ".csv": true, ".tsv": true,
	".json": true, ".yaml": true, ".yml": true, ".toml": true, ".ini": true,
	".conf": true, ".cfg": true, ".properties": true, ".env": true,
	".xml": true, ".html": true, ".htm": true,
	".srt": true, ".ass": true, ".nfo": true,
	".go": true, ".js": true, ".ts": true, ".py": true, ".sh": true, ".sql": true,
}

// walkFolder walks the folder root within the read window, resuming AFTER
// the given marker (naslo-shoo0): entries strictly before the marker (in
// WalkDir order) are skipped without reading or counting; the marker entry
// itself is located by EQUALITY and processing begins with its successors.
// marker "" walks from the root. Type skips do not consume the read window
// (they never read bytes) but they DO count toward the walk-entry limit —
// every processed entry after the marker is bounded work, not just reads.
// Read window and walk limit each stop the walk as an honest partial; the
// walked sub-segment (marker → lastRel] is fully seen either way.
func walkFolder(ctx context.Context, root, marker string, window, walkLimit int) (walkResult, error) {
	res := walkResult{entries: []fileEntry{}, resumed: marker == ""}
	processed := 0 // entries processed after the resume point
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if d.IsDir() {
			return nil
		}
		rel := relOf(root, p)
		if !res.resumed {
			// Resume positioning is by marker EQUALITY, never by order
			// comparison: the marker entry is a fixed landmark of the
			// previous pass; everything before it is skipped whole. The
			// marker itself is not re-processed (its successors are).
			if rel != marker {
				return nil
			}
			res.resumed = true
			return nil
		}
		if processed >= walkLimit {
			// Walk-entry limit reached and another entry exists: honest
			// partial — the processed sub-segment is complete and proven
			// (every entry in it was seen), the walk stops here.
			res.walkCapped = true
			return fs.SkipAll
		}
		if !d.Type().IsRegular() {
			processed++
			res.lastRel = rel
			res.skippedType++
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if !textExtensions[ext] {
			processed++
			res.lastRel = rel
			res.skippedType++
			return nil
		}
		if len(res.entries) >= window {
			// The window is full and another READ candidate exists: the
			// tree did not fit — honest partial, stop here. The candidate
			// itself is NOT processed (lastRel stays behind it).
			res.exhausted = true
			return fs.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		processed++
		res.lastRel = rel
		res.entries = append(res.entries, fileEntry{
			rel:     rel,
			ext:     ext,
			mtimeNs: info.ModTime().UnixNano(),
			size:    info.Size(),
		})
		return nil
	})
	if err != nil {
		return walkResult{}, err
	}
	return res, nil
}

// relOf renders a walked absolute path as the folder-relative slash path.
func relOf(root, p string) string {
	rel := strings.TrimPrefix(p, root)
	return strings.TrimPrefix(rel, string(os.PathSeparator))
}

// readBounded reads one file's body under the byte cap: the reader never
// pulls more than max+1 bytes into memory; a longer file is reported
// oversize and skipped (资源上限的钉腿:超限文件的存在绝不转化为读入).
//
// 读取是锚定打开(naslo-ghk0):O_NOFOLLOW 拒符号链接(换链窗口在打开边
// 关闭,链接目标绝不进读取),打开后 fstat 复核 S_IFREG 并与 walk 记录的
// mtimeNs/size 对账——不是 walk 看到的那个对象按 OBSERVATION_STALE typed
// 拒绝,绝不把别的对象读进索引(openReadPinned 的平台纪律见其实现文件)。
func readBounded(root string, e fileEntry, max int) (body string, oversize bool, err error) {
	f, err := openReadPinned(filepath.Join(root, filepath.FromSlash(e.rel)), e.rel, e.mtimeNs, e.size)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err != nil {
		return "", false, err
	}
	if len(data) > max {
		return "", true, nil
	}
	return string(data), false, nil
}
