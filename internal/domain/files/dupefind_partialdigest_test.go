package files

// dupefind_partialdigest_test.go — 部分哈希腿钉测(naslo-20gmi):
// dupefindPartialDigestFile 从 sha256 换 zeebo/xxh3.Sum64(64KiB 定长输
// 入),全量腿维持 SHA-256 不动。四枚钉:
//
//   - 词形:xxh3.Hash 是 uint64(v1.1.0 API:Sum64 已更名 Hash) → 16 hex 定宽(sha256 词形是 64 hex;
//     红测用它区分两代实现);
//   - 同内容同摘要;
//   - 异内容异摘要;
//   - ≥1 MiB 文件同头异尾 → 异摘要(尾窗进入部分摘要,词形换库不改语义)。
//
// 期望值不经被测函数:直接用 xxh3 对同一输入算 Sum64 独立构造(库即
// 事实源;被测函数只许换缓冲组装姿势,不许换语义)。

import (
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/zeebo/xxh3"
)

// partialDigestFixture 建一个 size 字节、内容为 pattern 平铺的临时文件。
func partialDigestFixture(t *testing.T, dir, name string, size int64, fill byte) *os.File {
	t.Helper()
	path := filepath.Join(dir, name)
	buf := make([]byte, size)
	for i := range buf {
		buf[i] = fill
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(buf); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io_SeekStart); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

const io_SeekStart = 0

// TestDupefindPartialDigestIsXXH3WordForm 钉词形与库一致性:16 hex 定宽,
// 且逐字节等于 xxh3.Hash(head) 的 big-endian 编码。
func TestDupefindPartialDigestIsXXH3WordForm(t *testing.T) {
	dir := t.TempDir()
	const size = int64(dupefindHeadWindow) // 恰一窗,无尾腿
	f := partialDigestFixture(t, dir, "head.bin", size, 0xAB)

	digest, cost, err := dupefindPartialDigestFile(f, size)
	if err != nil {
		t.Fatal(err)
	}
	if cost != size {
		t.Fatalf("cost = %d, want %d", cost, size)
	}
	if len(digest) != 16 {
		t.Fatalf("partial digest word form = %q (%d chars), want 16 hex chars (xxh3 uint64; sha256 was 64)",
			digest, len(digest))
	}
	head := make([]byte, size)
	if _, err := f.ReadAt(head, 0); err != nil {
		t.Fatal(err)
	}
	want := hex.EncodeToString(binary.BigEndian.AppendUint64(nil, xxh3.Hash(head)))
	if digest != want {
		t.Fatalf("partial digest = %s, want xxh3 word %s", digest, want)
	}
}

// TestDupefindPartialDigestStableAndSeparating 同内容同摘要;异内容异摘要。
func TestDupefindPartialDigestStableAndSeparating(t *testing.T) {
	dir := t.TempDir()
	const size = int64(dupefindHeadWindow)

	f1 := partialDigestFixture(t, dir, "a1.bin", size, 0x01)
	d1, _, err := dupefindPartialDigestFile(f1, size)
	if err != nil {
		t.Fatal(err)
	}
	f1again := partialDigestFixture(t, dir, "a2.bin", size, 0x01)
	d1b, _, err := dupefindPartialDigestFile(f1again, size)
	if err != nil {
		t.Fatal(err)
	}
	if d1 != d1b {
		t.Fatalf("same content produced different digests: %s vs %s", d1, d1b)
	}

	f2 := partialDigestFixture(t, dir, "b.bin", size, 0x02)
	d2, _, err := dupefindPartialDigestFile(f2, size)
	if err != nil {
		t.Fatal(err)
	}
	if d1 == d2 {
		t.Fatalf("different content produced the same digest %s", d1)
	}
}

// TestDupefindPartialDigestTailWindowEntersDigest ≥1 MiB 文件:同头异尾
// 必须异摘要(尾窗进入部分摘要的既有语义,词形换库不改)。
func TestDupefindPartialDigestTailWindowEntersDigest(t *testing.T) {
	dir := t.TempDir()
	const size = int64(dupefindTailThreshold) // ≥1 MiB:头+尾两窗

	fa := partialDigestFixture(t, dir, "ta.bin", size, 0x10)
	da, cost, err := dupefindPartialDigestFile(fa, size)
	if err != nil {
		t.Fatal(err)
	}
	if cost != dupefindHeadWindow+dupefindTailWindow {
		t.Fatalf("cost = %d, want head+tail = %d", cost, dupefindHeadWindow+dupefindTailWindow)
	}

	// 同头(前 64 KiB 全 0x10)、异尾(最后一个字节翻转)。
	fb := partialDigestFixture(t, dir, "tb.bin", size, 0x10)
	if _, err := fb.WriteAt([]byte{0x11}, size-1); err != nil {
		t.Fatal(err)
	}
	if _, err := fb.Seek(0, io_SeekStart); err != nil {
		t.Fatal(err)
	}
	db, _, err := dupefindPartialDigestFile(fb, size)
	if err != nil {
		t.Fatal(err)
	}
	if da == db {
		t.Fatalf("same-head different-tail files produced the same partial digest %s (tail window left the digest)", da)
	}
}
