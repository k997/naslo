package content

// content_sweep_cursor_test.go — 超窗 folder 的删除清腿钉测家族(naslo-shoo0):
// 文本候选数超过 DefaultMaxFilesPerPass 的 folder,周期扫描在名序断点续走
// 游标下轮转覆盖全树,删除清腿按「本拍走查范围」界定执行,绝不越范围判
// 缺席。修前红:删除一个已索引文件,现状实现恒不清 = 红(FAIL 逐字存档)。

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestOverWindowFolderDeletionSweepRotates is the red pin (naslo-shoo0): a
// folder whose text-candidate count exceeds the default read window must
// still repair DELETIONS through the periodic leg. The target is indexed
// while the folder fits the window; the folder then grows beyond the window
// and the target is deleted — from then on every pass exhausts the window
// before reaching the target's walk position, and the stale row must still
// be swept instead of being permanently skipped.
func TestOverWindowFolderDeletionSweepRotates(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()

	// Phase 1: 4000 rotating files + the deletion target = 4001 candidates,
	// inside the default window (4096) — the whole folder indexes in one
	// pass, target included (works under the old and the new walk alike).
	for i := 0; i < 4000; i++ {
		writeFile(t, root, fmt.Sprintf("f-%04d.txt", i), fmt.Sprintf("rotbody %d", i))
	}
	writeFile(t, root, "z-target.txt", "ztargetbody deletion witness")

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	pass, err := svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("first pass: %v", err)
	}
	if fp := pass.Folders[0]; fp.Indexed != 4001 || fp.Error != "" {
		t.Fatalf("first pass = %+v, want all 4001 candidates indexed", fp)
	}
	if res := searchMust(t, svc, "u1", "ztargetbody"); len(res.Hits) != 1 {
		t.Fatalf("target hits before deletion = %d, want 1 (target must be indexed)", len(res.Hits))
	}

	// Phase 2: grow the folder beyond the default window. The target sorts
	// LAST (z- after f- and g-), so from now on every pass exhausts the
	// window long before reaching its position.
	for i := 0; i < 200; i++ {
		writeFile(t, root, fmt.Sprintf("g-%04d.txt", i), fmt.Sprintf("growbody %d", i))
	}
	if err := os.Remove(filepath.Join(root, "z-target.txt")); err != nil {
		t.Fatalf("remove target: %v", err)
	}

	// Rotation: the walk must carry past the first window on later passes
	// and the deletion sweep must clear the target's row once its range is
	// covered; the grown tail beyond the first window must be indexed too
	// (「下一拍可继续」变真).
	removedTotal := 0
	for i := 0; i < 6; i++ {
		pass, err = svc.RunPass(ctx)
		if err != nil {
			t.Fatalf("rotation pass %d: %v", i, err)
		}
		removedTotal += pass.Folders[0].Removed
	}
	if removedTotal < 1 {
		t.Fatalf("deletion sweep never ran across 6 rotation passes: removedTotal=0 — the stale row of a deleted file in an over-window folder is permanently skipped")
	}
	if res := searchMust(t, svc, "u1", "ztargetbody"); len(res.Hits) != 0 {
		t.Fatalf("deleted target still searchable after 6 rotation passes: hits=%d — stale index entry never swept", len(res.Hits))
	}
	if res := searchMust(t, svc, "u1", "growbody 150"); len(res.Hits) != 1 {
		t.Fatalf("grown tail beyond the first window never indexed across rotation passes: hits=%d, want 1", len(res.Hits))
	}
}

// TestWalkOrderCompareMatchesWalkDir pins the resume-order primitive against
// the real filepath.WalkDir visit order (naslo-shoo0 不变量 7): ReadDir
// sorts each directory's entries by name and the descent into a
// subdirectory happens at that directory's own sorted position, so the
// component-wise lexical order MUST reproduce the exact visit sequence of
// a mixed tree (files, sibling dir/file name pairs like a vs a-b.txt,
// digits/dots/dashes/uppercase, a nested dir and a symlink leaf).
func TestWalkOrderCompareMatchesWalkDir(t *testing.T) {
	root := t.TempDir()
	// A deliberately nasty tree: sibling names where prefix, dash, dot and
	// digit ordering all interact, plus nested dirs and a symlink leaf.
	names := []string{
		"a.txt", "a-b.txt", "a.b.txt", "a0.txt", "A.txt", "z.txt",
		"a/x.txt", "a/y.txt", "a/sub/deep.txt",
		"a-b/w.txt",
		"0num/9.txt",
		"2dir/1.txt",
	}
	for _, rel := range names {
		writeFile(t, root, rel, "walk order fixture")
	}
	// mid/ has no regular file of its own; the symlink is its only leaf
	// (non-regular entries are leaves in the same name order as files).
	if err := os.MkdirAll(filepath.Join(root, "mid"), 0o755); err != nil {
		t.Fatalf("mkdir mid: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "A.txt"), filepath.Join(root, "mid", "sym.txt")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	// Collect the real WalkDir visit sequence of all non-dir entries.
	var visited []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		visited = append(visited, relOf(root, p))
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if len(visited) < 10 {
		t.Fatalf("visited %d leaves, fixture tree is broken", len(visited))
	}

	// The comparator must reproduce the exact visit sequence (total order
	// over the leaves = WalkDir order).
	sorted := append([]string(nil), visited...)
	sort.SliceStable(sorted, func(i, j int) bool { return walkOrderCompare(sorted[i], sorted[j]) < 0 })
	for i := range visited {
		if visited[i] != sorted[i] {
			t.Fatalf("walkOrderCompare disagrees with WalkDir at position %d: walk visited %q, comparator put %q\nfull walk order: %v\ncomparator order: %v",
				i, visited[i], sorted[i], visited, sorted)
		}
	}

	// Explicit pins for the tricky shapes (文档化语义,不只依赖排序对照).
	pins := []struct {
		a, b string
		want int // sign only
	}{
		// A directory's whole subtree precedes any sibling sorting after it:
		// "a" < "a-b.txt", so a/x.txt is visited BEFORE the sibling file.
		{"a/x.txt", "a-b.txt", -1},
		{"a.txt", "a/x.txt", 1},
		// Component-wise, not whole-string bytewise: "a.b.txt" vs "a0.txt"
		// decides at the first component ('.' < '0'), not at the '/' byte.
		{"a.b.txt", "a0.txt", -1},
		// Digits before uppercase before lowercase (bytewise names).
		{"0num/9.txt", "A.txt", -1},
		{"A.txt", "a/x.txt", -1},
		// Deeper vs shallower under one directory decides at the differing
		// component ("sub" < "y").
		{"a/sub/deep.txt", "a/y.txt", -1},
		// Root sorts before everything; equal paths are equal.
		{"", "z.txt", -1},
		{"a/x.txt", "a/x.txt", 0},
		// Defensive prefix rule (cannot occur for two real leaves: one path
		// cannot be both a file and a directory prefix).
		{"a", "a/b", -1},
	}
	for _, p := range pins {
		got := walkOrderCompare(p.a, p.b)
		if sign(got) != p.want {
			t.Fatalf("walkOrderCompare(%q, %q) = %d, want sign %d", p.a, p.b, got, p.want)
		}
		// Antisymmetry.
		if sign(walkOrderCompare(p.b, p.a)) != -p.want {
			t.Fatalf("walkOrderCompare(%q, %q) not antisymmetric", p.b, p.a)
		}
	}
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	default:
		return 0
	}
}

// walkLimitFixture writes five distinct one-word files a.txt..e.txt; the
// walk order is exactly a, b, c, d, e.
func walkLimitFixture(t *testing.T, root string) {
	t.Helper()
	bodies := map[string]string{
		"a.txt": "abody alpha", "b.txt": "bbody beta", "c.txt": "cbody gamma",
		"d.txt": "dbody delta", "e.txt": "ebody epsilon",
	}
	for rel, body := range bodies {
		writeFile(t, root, rel, body)
	}
}

// TestWalkLimitCapsSegmentAndSweepsSubsegment pins 不变量 4:the walk-entry
// limit (skipped-type included) stops a pass as an honest partial, the
// processed sub-segment is STILL swept (its range proof holds), the cursor
// advances past it, and rows beyond the stop point are never judged. Every
// pass makes progress; rotation covers the whole tree.
func TestWalkLimitCapsSegmentAndSweepsSubsegment(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{MaxFilesPerPass: 100, MaxWalkEntriesPerPass: 2})
	ctx := context.Background()
	walkLimitFixture(t, root)

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	// Passes 1-3 walk two entries each, then complete the tree and wrap:
	// [a,b] capped, [c,d] capped, [e] complete.
	pass, err := svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 1: %v", err)
	}
	if fp := pass.Folders[0]; fp.Indexed != 2 || !fp.WalkCapped || fp.WindowExhausted || fp.Error != "" {
		t.Fatalf("pass 1 = %+v, want a,b indexed with a walk cap", fp)
	}
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 2: %v", err)
	}
	if fp := pass.Folders[0]; fp.Indexed != 2 || !fp.WalkCapped || fp.Error != "" {
		t.Fatalf("pass 2 = %+v, want c,d indexed with a walk cap", fp)
	}
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 3: %v", err)
	}
	if fp := pass.Folders[0]; fp.Indexed != 1 || fp.WalkCapped || fp.Error != "" {
		t.Fatalf("pass 3 = %+v, want e indexed, walk complete", fp)
	}
	for _, term := range []string{"abody", "bbody", "cbody", "dbody", "ebody"} {
		if res := searchMust(t, svc, "u1", term); len(res.Hits) != 1 {
			t.Fatalf("hits for %q = %d, want 1 (rotation must have indexed all five)", term, len(res.Hits))
		}
	}

	// Delete b.txt: the next pass from the ROOT caps after a,c — the capped
	// sub-segment [root, c] is fully seen, so b's stale row (inside the
	// range) IS swept, while d,e (beyond the stop point) are not judged.
	if err := os.Remove(filepath.Join(root, "b.txt")); err != nil {
		t.Fatalf("remove b.txt: %v", err)
	}
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 4: %v", err)
	}
	fp := pass.Folders[0]
	if !fp.WalkCapped || fp.Removed != 1 || fp.Error != "" {
		t.Fatalf("pass 4 = %+v, want capped pass sweeping b's stale row inside its sub-segment", fp)
	}
	if res := searchMust(t, svc, "u1", "bbody"); len(res.Hits) != 0 {
		t.Fatalf("b's stale row survived a capped pass whose range covered it: hits=%d", len(res.Hits))
	}
	for _, term := range []string{"dbody", "ebody"} {
		if res := searchMust(t, svc, "u1", term); len(res.Hits) != 1 {
			t.Fatalf("hits for %q = %d, want 1 (beyond the capped stop point must not be judged)", term, len(res.Hits))
		}
	}

	// The cursor advanced past c: the next pass finishes the tail and wraps.
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 5: %v", err)
	}
	if fp = pass.Folders[0]; fp.WalkCapped || fp.Removed != 0 || fp.Unchanged != 2 || fp.Error != "" {
		t.Fatalf("pass 5 = %+v, want completed tail (d,e unchanged) and wrap", fp)
	}
}

// TestRangeSweepNeverJudgesUnwalkedPrefix is the KEY anti-false-delete pin
// (naslo-shoo0 不变量 1):a stale row that sorts BEFORE the resume marker
// sits in a segment this pass did not walk — it must survive untouched even
// though it is absent from this pass's seen-set. A naive witness-minus-seen
// sweep would false-delete it.
func TestRangeSweepNeverJudgesUnwalkedPrefix(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{MaxFilesPerPass: 100, MaxWalkEntriesPerPass: 2})
	ctx := context.Background()
	walkLimitFixture(t, root)

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	pass, err := svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 1: %v", err)
	}
	if fp := pass.Folders[0]; fp.Indexed != 2 || !fp.WalkCapped || fp.Error != "" {
		t.Fatalf("pass 1 = %+v, want a,b indexed with a walk cap", fp)
	}

	// Delete a.txt — an indexed row strictly BEFORE the marker b.txt. The
	// next pass walks (b, …] only: a's segment is not covered.
	if err := os.Remove(filepath.Join(root, "a.txt")); err != nil {
		t.Fatalf("remove a.txt: %v", err)
	}
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 2: %v", err)
	}
	fp := pass.Folders[0]
	if fp.Removed != 0 || fp.Error != "" {
		t.Fatalf("pass 2 = %+v, want zero removals (a is outside the walked range)", fp)
	}
	if res := searchMust(t, svc, "u1", "abody"); len(res.Hits) != 1 {
		t.Fatalf("FALSE DELETE: a's stale row was swept by a pass that never walked a's segment (hits=%d, want 1 — the row must survive until rotation covers its range)", len(res.Hits))
	}

	// The next pass completes the tree and wraps; a's row is still out of
	// every range judged so far.
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 3: %v", err)
	}
	if res := searchMust(t, svc, "u1", "abody"); len(res.Hits) != 1 {
		t.Fatalf("a's row must survive the tail pass too: hits=%d, want 1", len(res.Hits))
	}

	// Rotation wraps to the root: NOW a's segment is covered and the stale
	// row is swept exactly there.
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 4: %v", err)
	}
	if fp = pass.Folders[0]; fp.Removed != 1 || fp.Error != "" {
		t.Fatalf("pass 4 = %+v, want a's stale row swept once the wrapped walk covers its range", fp)
	}
	if res := searchMust(t, svc, "u1", "abody"); len(res.Hits) != 0 {
		t.Fatalf("a's stale row survived its own range coverage: hits=%d, want 0", len(res.Hits))
	}
}

// TestMarkerMissingResetsToRoot pins 不变量 5's fallback: resume positioning
// is by MARKER EQUALITY — when the marker entry itself is gone, the cursor
// is stale, the pass processes nothing (an order-comparison implementation
// would have processed the tail) and the cursor resets to the root, from
// where the next pass re-proves everything and sweeps the stale marker row.
func TestMarkerMissingResetsToRoot(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{MaxFilesPerPass: 2, MaxWalkEntriesPerPass: 100})
	ctx := context.Background()
	walkLimitFixture(t, root)

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	pass, err := svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 1: %v", err)
	}
	if fp := pass.Folders[0]; fp.Indexed != 2 || !fp.WindowExhausted || fp.Error != "" {
		t.Fatalf("pass 1 = %+v, want a,b indexed with the read window exhausted", fp)
	}

	// Delete the MARKER (b.txt — the last entry pass 1 processed).
	if err := os.Remove(filepath.Join(root, "b.txt")); err != nil {
		t.Fatalf("remove b.txt: %v", err)
	}
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 2: %v", err)
	}
	fp := pass.Folders[0]
	// Nothing processed, nothing swept, no error: the walk found no b.txt
	// landmark, so the whole pass is an honest no-op (equality anchoring,
	// not order positioning — c,d,e are NOT processed here).
	if fp.Indexed != 0 || fp.Unchanged != 0 || fp.SkippedType != 0 || fp.Swept || fp.WindowExhausted || fp.WalkCapped || fp.Error != "" {
		t.Fatalf("pass 2 = %+v, want a full no-op pass after the marker went missing", fp)
	}

	// The reset cursor makes pass 3 walk from the root: a is unchanged, the
	// new-read budget admits c, and the sweep judges the covered range —
	// b's stale row is inside it.
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 3: %v", err)
	}
	if fp = pass.Folders[0]; fp.Indexed != 1 || fp.Unchanged != 1 || fp.Removed != 1 || fp.Error != "" {
		t.Fatalf("pass 3 = %+v, want from-root walk indexing c and sweeping b's stale row", fp)
	}
	if res := searchMust(t, svc, "u1", "bbody"); len(res.Hits) != 0 {
		t.Fatalf("b's stale row survived the from-root re-walk: hits=%d", len(res.Hits))
	}

	// The cursor now sits after c; the tail (d,e) is picked up next pass.
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass 4: %v", err)
	}
	if fp = pass.Folders[0]; fp.Indexed != 2 || fp.WindowExhausted || fp.Error != "" {
		t.Fatalf("pass 4 = %+v, want d,e indexed from the resumed cursor", fp)
	}
	for _, term := range []string{"abody", "cbody", "dbody", "ebody"} {
		if res := searchMust(t, svc, "u1", term); len(res.Hits) != 1 {
			t.Fatalf("hits for %q = %d, want 1 (full recovery after marker reset)", term, len(res.Hits))
		}
	}
}
