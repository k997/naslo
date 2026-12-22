package content

// content_test.go — 生命周期红绿(naslo-d9x.7 修前红钉子):开启→索引
// 进→查询命中;关闭→不命中;索引丢失可重建;周期扫描修复漏项(增量
// upsert + 删除清腿);扫描窗口诚实截断。fixture 全程 t.TempDir + 每
// 测试一个 bootstrap 控制库(v030 链),无 sleep。

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// openControlDB boots a throwaway control database on the full migration
// chain (v030 included — the FTS5 virtual table is migration-proven).
func openControlDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// mapRoots is the FolderRoots fake: folder uid → real directory.
type mapRoots map[string]string

func (m mapRoots) ResolveFolderRoot(_ context.Context, folderUID string) (string, error) {
	root, ok := m[folderUID]
	if !ok {
		return "", errs.E(errs.CodeNotFound, "content: fixture has no root for folder", "folderUid", folderUID)
	}
	return root, nil
}

// funcAuthorizer is the Authorizer fake: deny lists (principal, path) pairs;
// everything else is allowed. deniesWith records the last asked action/path
// for contract pins.
type funcAuthorizer struct {
	deny        map[string]bool // key: principal + "\x00" + path
	failAll     bool
	lastAction  string
	lastPath    string
	lastSubject string
}

func (a *funcAuthorizer) Authorize(_ context.Context, principal, action, path string) error {
	a.lastAction, a.lastPath, a.lastSubject = action, path, principal
	if a.failAll {
		return errs.E(errs.CodePermissionDenied, "fixture: authorization unavailable")
	}
	if a.deny[principal+"\x00"+path] {
		return errs.E(errs.CodePermissionDenied, "fixture: denied")
	}
	return nil
}

// newFixture builds a service over one folder with its root directory.
func newFixture(t *testing.T, cfg Config) (*Service, *funcAuthorizer, string, string) {
	t.Helper()
	root := t.TempDir()
	folderUID := "shf-test"
	db := openControlDB(t)
	authz := &funcAuthorizer{deny: map[string]bool{}}
	svc, err := NewService(db, mapRoots{folderUID: root}, authz, txAuditEmitter{}, cfg)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return svc, authz, folderUID, root
}

func writeFile(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", rel, err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func searchMust(t *testing.T, svc *Service, principal, raw string) SearchResult {
	t.Helper()
	res, err := svc.Search(context.Background(), Query{Principal: principal, Raw: raw})
	if err != nil {
		t.Fatalf("search %q: %v", raw, err)
	}
	return res
}

func hitRels(res SearchResult) map[string]bool {
	out := map[string]bool{}
	for _, h := range res.Hits {
		out[h.Rel] = true
	}
	return out
}

// TestEnableIndexSearchDisableLifecycle is the red/green lifecycle pin:
// enable → index → hit; disable → no hit (and no registry work for the
// periodic pass).
func TestEnableIndexSearchDisableLifecycle(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()

	writeFile(t, root, "a.txt", "hello naslo world")
	writeFile(t, root, "b.txt", "naslo quick brown fox")
	writeFile(t, root, "sub/c.md", "other content here entirely")

	// RED leg: with an empty registry the search is honestly empty —
	// nothing is indexed, no error, no hits (关闭前的世界).
	res0, err := svc.Search(ctx, Query{Principal: "u1", Raw: "naslo"})
	if err != nil {
		t.Fatalf("search on never-enabled registry: %v", err)
	}
	if len(res0.Hits) != 0 {
		t.Fatalf("hits on empty registry = %d, want 0", len(res0.Hits))
	}

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	pass, err := svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("run pass: %v", err)
	}
	if len(pass.Folders) != 1 || pass.Folders[0].Indexed != 3 || pass.Folders[0].Error != "" {
		t.Fatalf("pass = %+v, want 1 folder with 3 indexed and no error", pass)
	}

	res := searchMust(t, svc, "u1", "naslo")
	if len(res.Hits) != 2 {
		t.Fatalf("hits = %d (%v), want 2", len(res.Hits), res.Hits)
	}
	rels := hitRels(res)
	if !rels["a.txt"] || !rels["b.txt"] {
		t.Fatalf("hit rels = %v, want a.txt and b.txt", rels)
	}
	for _, h := range res.Hits {
		if h.Snippet == "" {
			t.Fatalf("hit %s has an empty snippet: %+v", h.Rel, h)
		}
		// naslo-rc2 ①:hit 随带锚路径折算。本测试以空锚(整根 folder)
		// 启用——Anchored 如实为 true,FolderPath 如实为 ""(空锚是合法
		// 锚,不是"折算不到";折算不到必须 Anchored=false)。
		if !h.Anchored || h.FolderPath != "" {
			t.Fatalf("hit %s anchor = %q anchored=%v, want \"\"/true", h.Rel, h.FolderPath, h.Anchored)
		}
	}

	// A term that only exists in the nested file.
	res = searchMust(t, svc, "u1", "entirely")
	if rels := hitRels(res); !rels["sub/c.md"] {
		t.Fatalf("hit rels = %v, want sub/c.md", rels)
	}

	// Disable: derived rows drop, the query stops hitting (关闭→不命中),
	// and the periodic pass has nothing left to scan.
	if err := svc.DisableIndex(ctx, folderUID); err != nil {
		t.Fatalf("disable: %v", err)
	}
	res = searchMust(t, svc, "u1", "naslo")
	if len(res.Hits) != 0 {
		t.Fatalf("hits after disable = %d (%v), want 0", len(res.Hits), res.Hits)
	}
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass after disable: %v", err)
	}
	if len(pass.Folders) != 0 {
		t.Fatalf("pass folders after disable = %+v, want empty registry", pass)
	}

	// Re-enable is legal and the index rebuilds on the next pass.
	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("re-enable: %v", err)
	}
	if _, err := svc.RunPass(ctx); err != nil {
		t.Fatalf("pass after re-enable: %v", err)
	}
	if res := searchMust(t, svc, "u1", "naslo"); len(res.Hits) != 2 {
		t.Fatalf("hits after re-enable+pass = %d, want 2", len(res.Hits))
	}
}

// TestIndexIsRebuildable pins 索引丢失可重建: wiping every derived row
// loses nothing — Reindex restores the queryable index from the filesystem.
func TestIndexIsRebuildable(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()
	writeFile(t, root, "a.txt", "rebuildable derived content")
	writeFile(t, root, "b.txt", "second file with content")

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := svc.RunPass(ctx); err != nil {
		t.Fatalf("pass: %v", err)
	}

	// Simulate total index loss (a corrupt/lost derived table content):
	// every derived row is gone, the policy row stays.
	if err := svc.db.Mutate(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM content_index_fts`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM content_index_docs`)
		return err
	}); err != nil {
		t.Fatalf("wipe derived rows: %v", err)
	}
	if res := searchMust(t, svc, "u1", "derived"); len(res.Hits) != 0 {
		t.Fatalf("hits after wipe = %d, want 0", len(res.Hits))
	}

	report, err := svc.Reindex(ctx, folderUID)
	if err != nil {
		t.Fatalf("reindex: %v", err)
	}
	if fp := report.Folders[0]; fp.Indexed != 2 || fp.Error != "" {
		t.Fatalf("reindex pass = %+v, want 2 indexed, no error", fp)
	}
	res := searchMust(t, svc, "u1", "derived")
	if rels := hitRels(res); !rels["a.txt"] {
		t.Fatalf("hit rels = %v, want a.txt after rebuild", rels)
	}

	// Reindex of a never-enabled/disabled folder is typed refused.
	if err := svc.DisableIndex(ctx, folderUID); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := svc.Reindex(ctx, folderUID); errs.Is(err, errs.CodeNotFound) == false {
		t.Fatalf("reindex on disabled folder: err = %v, want NOT_FOUND", err)
	}
}

// TestRunPassRepairsMisses pins 周期扫描修复漏项: edits, additions and
// deletions since the last pass are repaired by the next one.
func TestRunPassRepairsMisses(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()
	writeFile(t, root, "a.txt", "alpha original")
	writeFile(t, root, "b.txt", "beta stays")

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := svc.RunPass(ctx); err != nil {
		t.Fatalf("pass: %v", err)
	}

	// External-world changes: rewrite a.txt, add c.txt, delete b.txt.
	writeFile(t, root, "a.txt", "alpha rewritten completely")
	future := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(filepath.Join(root, "a.txt"), future, future); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	writeFile(t, root, "c.txt", "gamma joins the folder")
	if err := os.Remove(filepath.Join(root, "b.txt")); err != nil {
		t.Fatalf("remove b.txt: %v", err)
	}

	pass, err := svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}
	fp := pass.Folders[0]
	if fp.Indexed != 2 || fp.Unchanged != 0 || fp.Removed != 1 || !fp.Swept || fp.Error != "" {
		t.Fatalf("second pass = %+v, want indexed=2 removed=1 swept", fp)
	}

	res := searchMust(t, svc, "u1", "rewritten")
	if rels := hitRels(res); !rels["a.txt"] {
		t.Fatalf("hit rels = %v, want a.txt with new body", rels)
	}
	if res := searchMust(t, svc, "u1", "stays"); len(res.Hits) != 0 {
		t.Fatalf("hits for deleted body = %d, want 0", len(res.Hits))
	}
	if res := searchMust(t, svc, "u1", "gamma"); len(res.Hits) != 1 {
		t.Fatalf("hits for new file = %d, want 1", len(res.Hits))
	}
}

// TestWindowExhaustedIsHonest pins the scan-window resource limit under the
// naslo-shoo0 rotation semantics: a tree bigger than the window is PARTIAL
// by report, never silently complete; the deletion sweep judges ONLY the
// walked segment (the proven range [root → last processed]), never the
// untouched suffix; the cursor sits after the last processed entry and the
// next pass resumes there (「下一拍可继续」由续走游标兑现).
func TestWindowExhaustedIsHonest(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{MaxFilesPerPass: 2})
	ctx := context.Background()
	writeFile(t, root, "1.txt", "window one")
	writeFile(t, root, "2.txt", "window two")
	writeFile(t, root, "3.txt", "window three")

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	pass, err := svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("pass: %v", err)
	}
	fp := pass.Folders[0]
	// The window exhausts after two reads; the range sweep runs on the
	// proven head segment [root → 2.txt] only — the fresh inventory holds
	// nothing stale inside it (naslo-shoo0:范围证明成立,子段照判).
	if !fp.WindowExhausted || fp.Indexed != 2 || !fp.Swept || fp.Removed != 0 || fp.Error != "" {
		t.Fatalf("windowed pass = %+v, want exhausted with 2 indexed and a range-bounded sweep", fp)
	}

	// Deletion beyond the walked segment must NOT be judged by this pass:
	// 3.txt sits after the walk's stop point and was never indexed.
	if err := os.Remove(filepath.Join(root, "3.txt")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("second windowed pass: %v", err)
	}
	// The cursor resumes AFTER 2.txt: the tail segment is empty (3.txt was
	// deleted before ever being indexed), the walk completes and the cursor
	// wraps to the root — the prefix (1.txt, 2.txt) is NOT re-processed.
	if fp = pass.Folders[0]; fp.WindowExhausted || fp.Indexed != 0 || fp.Unchanged != 0 || fp.Removed != 0 || !fp.Swept {
		t.Fatalf("second windowed pass = %+v, want completed empty tail, swept, no removal", fp)
	}

	// A deletion WITHIN the covered prefix is repaired once the wrapped
	// cursor brings the walk back to the root: delete 1.txt (indexed in
	// pass 1).
	if err := os.Remove(filepath.Join(root, "1.txt")); err != nil {
		t.Fatalf("remove 1.txt: %v", err)
	}
	pass, err = svc.RunPass(ctx)
	if err != nil {
		t.Fatalf("third pass: %v", err)
	}
	if fp = pass.Folders[0]; fp.Removed != 1 {
		t.Fatalf("third pass = %+v, want removed=1", fp)
	}
	if res := searchMust(t, svc, "u1", "window one"); len(res.Hits) != 0 {
		t.Fatalf("hits for swept doc = %d, want 0", len(res.Hits))
	}
}
