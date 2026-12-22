package files

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestReasonVocabularyUpperSnapshot pins §4.2: typed reason vocabulary keeps
// one spelling only (UPPER_SNAKE). errs.Validate 同精神 — the check is
// mechanical, not review-dependent: every `"reason", "…"` string literal in
// this package must be UPPER_SNAKE, and the emitted set must equal the
// snapshot below, so a new token (or a backslid lowercase spelling) fails
// here instead of drifting onto the wire. Literals only: a reason passed as
// a variable (extract.go escape()) is outside this snapshot by construction.
func TestReasonVocabularyUpperSnapshot(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package dir: %v", err)
	}
	re := regexp.MustCompile(`"reason",\s*"([^"]*)"`)
	upper := regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	emitted := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(".", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			tok := m[1]
			if !upper.MatchString(tok) {
				t.Errorf("%s: reason token %q is not UPPER_SNAKE (§4.2: one spelling only)", name, tok)
			}
			emitted[tok] = true
		}
	}
	// Snapshot: vocabulary growth must be conscious (Declare/Define 同精神
	// — an accidental synonym or spelling variant cannot slip in silently).
	// naslo-vkvt: tar 面 typeflag 闸新增 SYMLINK_MEMBER / HARDLINK_MEMBER /
	// SPECIAL_MEMBER(zip 面 NON_REGULAR 的 tar 细分)。
	// naslo-k57p: zip 编码建议层新增 NAME_ENCODING(条目名在检测到的
	// 归档编码下不可解码——belt-and-braces 腿,见 decodeZipEntryName)。
	// naslo-axse: 上传恢复腿新增 CLAIM_RESUME_FAILED(滞留 .pub-<uid> 的
	// staged 对象按 token 重导出失败——占名未撤走的可重试 503)。
	// naslo-krxqe: 上传分块体写新增 CHUNK_WRITE_FAILED(写未完整落盘——
	// 错误与短写同罪,零确认零 ACK,同 offset 可重试)。
	want := []string{"CHUNK_WRITE_FAILED", "CLAIM_RESUME_FAILED", "FSYNC_FAILED", "HARDLINK_MEMBER", "NAME_ENCODING", "NON_REGULAR", "RENAME_FAILED", "SPECIAL_MEMBER", "SYMLINK", "SYMLINK_MEMBER"}
	got := make([]string, 0, len(emitted))
	for tok := range emitted {
		got = append(got, tok)
	}
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("reason vocabulary snapshot drift:\n got %v\nwant %v\n(update the snapshot only when a token is consciously added or retired)", got, want)
	}
}
