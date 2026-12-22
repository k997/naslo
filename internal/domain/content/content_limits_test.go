package content

// content_limits_test.go — 资源上限钉测(naslo-d9x.7):单文件字节上限
// (超限跳过 + 绝不多读)、查询词数/词长/总长上限、结果硬帽、候选预算、
// ingest 批处理、构造期配置校验。全部用小数值让钉测确定化。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// TestOversizeFileSkippedWithoutFullRead pins the per-file byte cap: a file
// bigger than MaxFileBytes is skipped and counted — its content never
// becomes searchable, not even the head bytes.
func TestOversizeFileSkippedWithoutFullRead(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{MaxFileBytes: 16})
	ctx := context.Background()
	big := strings.Repeat("A", 16) + strings.Repeat("B", 64) // 80 bytes
	writeFile(t, root, "big.txt", big)
	writeFile(t, root, "small.txt", "tiny body fits")

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	pass, err := svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass: %v", err)
	}
	fp := pass.Folders[0]
	if fp.SkippedOversize != 1 || fp.Indexed != 1 || fp.Error != "" {
		t.Fatalf("pass = %+v, want 1 oversize skip and 1 indexed", fp)
	}
	// Neither the skipped tail nor the head bytes are searchable.
	for _, term := range []string{"BBBB", "AAAA"} {
		if res := searchMust(t, svc, "u1", term); len(res.Hits) != 0 {
			t.Fatalf("hits for %q = %d, want 0 (oversize content must not be indexed)", term, len(res.Hits))
		}
	}
	if res := searchMust(t, svc, "u1", "tiny"); len(res.Hits) != 1 {
		t.Fatalf("hits for small file = %d, want 1", len(res.Hits))
	}

	// Shrinking the file back under the cap lets the next pass pick it up.
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte("now fits caps"), 0o644); err != nil {
		t.Fatalf("shrink: %v", err)
	}
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if fp = pass.Folders[0]; fp.Indexed != 1 || fp.SkippedOversize != 0 {
		t.Fatalf("second pass = %+v, want the shrunk file indexed", fp)
	}
	if res := searchMust(t, svc, "u1", "caps"); len(res.Hits) != 1 {
		t.Fatalf("hits after shrink = %d, want 1", len(res.Hits))
	}
}

// TestQueryResourceCaps pins the query-side wordlist caps: over-limit
// queries are typed refusals, never silently truncated into a DIFFERENT
// query.
func TestQueryResourceCaps(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{
		MaxQueryTerms:     2,
		MaxQueryTermBytes: 8,
		MaxQueryBytes:     32,
	})
	ctx := context.Background()
	writeFile(t, root, "a.txt", "cap content")
	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := svc.RunPass(ctx); err != nil {
		t.Fatalf("pass: %v", err)
	}

	cases := []struct {
		name string
		raw  string
		code errs.Code
	}{
		{"empty", "   ", errs.CodeSchemaInvalid},
		{"too many terms", "a b c", errs.CodeSchemaInvalid},
		{"term too long", strings.Repeat("x", 9), errs.CodeSchemaInvalid},
		{"raw too long", strings.Repeat("w ", 17), errs.CodeSchemaInvalid},
		{"bare star", "*", errs.CodeSchemaInvalid},
	}
	for _, tc := range cases {
		_, err := svc.Search(ctx, Query{Principal: "u1", Raw: tc.raw})
		if errs.Is(err, tc.code) == false {
			t.Fatalf("%s: err = %v, want %s", tc.name, err, tc.code)
		}
	}

	// A quote is escaped, not executed: the term `a"b` searches for the
	// literal characters and matches nothing (no FTS syntax error, no
	// injection surface). An injection-shaped multi-term blob is rejected
	// by the term cap — either way it never executes as syntax.
	if res, err := svc.Search(ctx, Query{Principal: "u1", Raw: `a"b`}); err != nil {
		t.Fatalf("quote term must be escaped, not rejected as syntax: %v", err)
	} else if len(res.Hits) != 0 {
		t.Fatalf("escaped quote term hit %d docs, want 0", len(res.Hits))
	}
	if _, err := svc.Search(ctx, Query{Principal: "u1", Raw: `content" OR body MATCH`}); errs.Is(err, errs.CodeSchemaInvalid) == false {
		t.Fatalf("injection-shaped blob: err = %v, want SCHEMA_INVALID (term cap)", err)
	}
	if res := searchMust(t, svc, "u1", "content"); len(res.Hits) != 1 {
		t.Fatalf("plain hits = %d, want 1", len(res.Hits))
	}
}

// TestQueryLimitHardCap pins the result ceiling: a caller asking for more
// than the cap gets the cap, and the cap is observable on a big corpus.
func TestQueryLimitHardCap(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()
	for i := 0; i < MaxQueryResultsCap+20; i++ {
		writeFile(t, root, fmt.Sprintf("f%03d.txt", i), "commonword everywhere")
	}
	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := svc.RunPass(ctx); err != nil {
		t.Fatalf("pass: %v", err)
	}
	res, err := svc.Search(ctx, Query{Principal: "u1", Raw: "commonword", Limit: 100000})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Hits) != MaxQueryResultsCap {
		t.Fatalf("hits = %d, want hard cap %d", len(res.Hits), MaxQueryResultsCap)
	}
}

// TestIngestBatching pins that batching never loses documents (every
// batch's payload is bounded; the corpus still lands completely).
func TestIngestBatching(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{IngestBatch: 1})
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		writeFile(t, root, fmt.Sprintf("b%d.txt", i), fmt.Sprintf("batched number %d", i))
	}
	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	pass, err := svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass: %v", err)
	}
	if fp := pass.Folders[0]; fp.Indexed != 5 {
		t.Fatalf("pass = %+v, want 5 indexed", fp)
	}
	for i := 0; i < 5; i++ {
		res := searchMust(t, svc, "u1", fmt.Sprintf("number %d", i))
		if len(res.Hits) != 1 {
			t.Fatalf("hits for doc %d = %d, want 1", i, len(res.Hits))
		}
	}
}

// TestConfigValidation pins the construction gate: nonsense limits are
// typed refusals, never silent defaults in one direction and crashes in
// the other.
func TestConfigValidation(t *testing.T) {
	db := openControlDB(t)
	root := t.TempDir()
	authz := &funcAuthorizer{deny: map[string]bool{}}
	bad := []Config{
		{MaxFilesPerPass: -1},
		{MaxWalkEntriesPerPass: -1},
		{MaxFileBytes: -1},
		{IngestBatch: -1},
		{InventoryBudget: -1},
		{MaxQueryResults: -1},
		{MaxQueryTerms: -1},
		{MaxQueryTermBytes: -1},
		{MaxQueryBytes: -1},
	}
	for i, cfg := range bad {
		if _, err := NewService(db, mapRoots{"f": root}, authz, txAuditEmitter{}, cfg); errs.Is(err, errs.CodeInternal) == false {
			t.Fatalf("config %d: err = %v, want INTERNAL", i, err)
		}
	}
	// Missing ports are construction refusals, never defaults.
	if _, err := NewService(db, nil, authz, txAuditEmitter{}, Config{}); err == nil {
		t.Fatal("nil FolderRoots must be refused")
	}
	if _, err := NewService(db, mapRoots{"f": root}, nil, txAuditEmitter{}, Config{}); err == nil {
		t.Fatal("nil Authorizer must be refused")
	}
	if _, err := NewService(nil, mapRoots{"f": root}, authz, txAuditEmitter{}, Config{}); err == nil {
		t.Fatal("nil database must be refused")
	}
	// 审计发射接缝同样构造期拒绝 nil(naslo-9v42):静默无审计不是降级形态。
	if _, err := NewService(db, mapRoots{"f": root}, authz, nil, Config{}); err == nil {
		t.Fatal("nil AuditEmitter must be refused")
	}
}

// TestReadBoundedRefusesSymlinkSwap pins naslo-ghk0(修前红):walk 证据是
// lstat 语义(非 regular 一律跳过),读取腿曾用 os.Open 跟随符号链接——
// walk 与读取之间的换对象窗口内,共享树攻击者把已列候选的文本文件换成
// 指向任意进程可读路径的 symlink,链接目标正文就会进 FTS 索引。夹具按
// 攻击序列构造:先放合法文本文件(内容已变、witness 必失配触发重读),
// 再在读取前换入 symlink,断言读取腿拒绝且链接目标正文绝不返回。
func TestReadBoundedRefusesSymlinkSwap(t *testing.T) {
	root := t.TempDir()
	// The legit predecessor: a real text file whose rewrite forces a re-read.
	writeFile(t, root, "swap.txt", "legit body that changed since last pass")
	// The attacker's target: any path the process can read.
	outside := filepath.Join(t.TempDir(), "secret-target.txt")
	if err := os.WriteFile(outside, []byte("root:x:0:0:root:/root:/bin/sh leaked body"), 0o644); err != nil {
		t.Fatalf("write outside target: %v", err)
	}
	if err := os.Remove(filepath.Join(root, "swap.txt")); err != nil {
		t.Fatalf("remove original: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "swap.txt")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	// walk evidence from the ORIGINAL file (values only matter for the
	// revalidation compare, which the symlink never reaches: the open edge
	// refuses first).
	e := fileEntry{rel: "swap.txt", ext: ".txt", mtimeNs: 1, size: 1}
	body, oversize, err := readBounded(root, e, 4096)
	if err == nil {
		t.Fatalf("readBounded followed the swapped-in symlink: err=nil body=%q oversize=%v — the link target must never be read", body, oversize)
	}
	if body != "" || oversize {
		t.Fatalf("readBounded = (%q, %v, %v): refusal must carry no body", body, oversize, err)
	}
}

// TestReadBoundedRefusesObjectSwap pins the adjacent half of the same window:
// the candidate swapped for a DIFFERENT regular file between walk and read.
// The opened object must match the walk evidence (mtimeNs/size) — a different
// object is a stale observation, typed-refused, never silently read.
func TestReadBoundedRefusesObjectSwap(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a.txt", "walked body")
	st, err := os.Stat(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatalf("stat walked file: %v", err)
	}
	// After the walk, a different regular file takes the name (different
	// size guarantees evidence mismatch regardless of mtime granularity).
	if err := os.Remove(filepath.Join(root, "a.txt")); err != nil {
		t.Fatalf("remove walked file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("an entirely different and much longer object"), 0o644); err != nil {
		t.Fatalf("write replacement: %v", err)
	}
	e := fileEntry{rel: "a.txt", ext: ".txt", mtimeNs: st.ModTime().UnixNano(), size: st.Size()}
	body, oversize, err := readBounded(root, e, 4096)
	if err == nil {
		t.Fatalf("readBounded read the swapped-in object: err=nil body=%q — must be refused against the walk evidence", body)
	}
	if body != "" || oversize {
		t.Fatalf("readBounded = (%q, %v, %v): refusal must carry no body", body, oversize, err)
	}
}

// TestNonTextAndSymlinksSkipped pins the read-side type gate: only the
// wordlist types are read; symlinks are not followed (no content escape,
// no index of link targets).
func TestNonTextAndSymlinksSkipped(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()
	writeFile(t, root, "doc.txt", "text content indexed")
	writeFile(t, root, "pic.jpg", "not really jpeg bytes")
	// A symlink pointing OUTSIDE the folder must not index the target.
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside escape content"), 0o644); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.txt")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	pass, err := svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass: %v", err)
	}
	fp := pass.Folders[0]
	if fp.Indexed != 1 || fp.SkippedType != 2 {
		t.Fatalf("pass = %+v, want 1 indexed, 2 type skips (jpg + symlink)", fp)
	}
	if res := searchMust(t, svc, "u1", "escape"); len(res.Hits) != 0 {
		t.Fatalf("symlink target leaked into the index: %v", res.Hits)
	}
	if res := searchMust(t, svc, "u1", "indexed"); len(res.Hits) != 1 {
		t.Fatalf("text hits = %d, want 1", len(res.Hits))
	}
}
