package content

// index.go — 索引台账面(content_index_docs + content_index_fts,v030)。
//
// 蓝本纪律(docs/audit/nexora/reports/adapters-b.md,searchindex.go):
//   - doc 行与 FTS 行永远在同一个写事务里成对落、成对删——永不出现
//     "FTS 有、清单无"的混合视图;
//   - ingest 幂等:同 (folder_uid, rel) 的重复 upsert 收敛为一次替换
//     (witness 相同的行在 pass 层已被跳过,这里再以 UNIQUE 键兜底);
//   - 查询字符串永不进 SQL:调用方传入的 match 是 query.go 解析转义后
//     的字面词表达式,本文件原样作为参数绑定;
//   - folder 过滤在 SQL WHERE 里、先于 LIMIT(NX-0507⑦);
//   - snippet 在授权过滤之后才生成(两阶段:候选行 → 授权 → 逐条
//     snippet),本文件只提供两个阶段的原语。
//
// rowid 连接:content_index_docs.rowid_pk 是隐式 rowid 别名,
// content_index_fts.rowid 与它相等;替换一个文档 = 同事务内删旧对、插
// 新对(新 rowid 由 docs 的 INSERT 产出,fts 挂 last rowid)。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// docUp is one document waiting to be ingested (filesystem facts + bounded
// body).
type docUp struct {
	rel     string
	mtimeNs int64
	size    int64
	body    string
}

// docWitness is the stored content witness of one indexed document (the
// same mtime+size witness shape the files domain uses to prove "content
// has not changed").
type docWitness struct {
	mtimeNs int64
	size    int64
}

// deleteFolderIndexTx drops one folder's derived rows (doc+FTS pairs) in
// the caller's transaction. Zero rows is a fine outcome (nothing indexed).
func deleteFolderIndexTx(ctx context.Context, tx *sql.Tx, folderUID string) error {
	q := opdb.New(tx)
	docCount, err := q.CountContentIndexDocsByFolder(ctx, folderUID)
	if err != nil {
		return fmt.Errorf("content: count doc rows before delete: %w", err)
	}
	pairCount, err := q.CountContentIndexPairsByFolder(ctx, folderUID)
	if err != nil {
		return fmt.Errorf("content: count doc/fts pairs before delete: %w", err)
	}
	if pairCount != docCount {
		return fmt.Errorf("content: folder %s has %d docs but %d doc/fts pairs before delete", folderUID, docCount, pairCount)
	}
	deletedFTS, err := q.DeleteContentIndexFTSByFolder(ctx, folderUID)
	if err != nil {
		return fmt.Errorf("content: delete fts rows: %w", err)
	}
	if deletedFTS != docCount {
		return fmt.Errorf("content: folder %s fts delete affected %d rows, want %d", folderUID, deletedFTS, docCount)
	}
	remainingPairs, err := q.CountContentIndexPairsByFolder(ctx, folderUID)
	if err != nil {
		return fmt.Errorf("content: observe deleted fts rows: %w", err)
	}
	if remainingPairs != 0 {
		return fmt.Errorf("content: folder %s still has %d doc/fts pairs after fts delete", folderUID, remainingPairs)
	}
	deletedDocs, err := q.DeleteContentIndexDocsByFolder(ctx, folderUID)
	if err != nil {
		return fmt.Errorf("content: delete doc rows: %w", err)
	}
	if deletedDocs != docCount {
		return fmt.Errorf("content: folder %s doc delete affected %d rows, want %d", folderUID, deletedDocs, docCount)
	}
	remaining, err := q.CountContentIndexDocsByFolder(ctx, folderUID)
	if err != nil {
		return fmt.Errorf("content: observe deleted doc rows: %w", err)
	}
	if remaining != 0 {
		return fmt.Errorf("content: folder %s still has %d docs after delete", folderUID, remaining)
	}
	return nil
}

// ingestUpserts writes one bounded batch of doc+FTS pairs in ONE
// transaction: every pair lands or the whole batch rolls back.
func (s *Service) ingestUpserts(ctx context.Context, folderUID string, ups []docUp) error {
	if len(ups) == 0 {
		return nil
	}
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		for _, up := range ups {
			if err := ingestOneTx(ctx, tx, folderUID, up); err != nil {
				return err
			}
		}
		return nil
	})
}

// ingestOneTx replaces one document pair inside the caller's transaction:
// delete the old pair (if any), insert the new one, FTS row pinned to the
// fresh doc rowid.
func ingestOneTx(ctx context.Context, tx *sql.Tx, folderUID string, up docUp) error {
	q := opdb.New(tx)
	old, err := q.GetContentIndexDocByFolderRel(ctx, opdb.GetContentIndexDocByFolderRelParams{
		FolderUid: folderUID,
		Rel:       up.rel,
	})
	switch {
	case err == nil:
		// Replacement: drop the stale pair first (fts by rowid, docs by
		// rowid — both receipts of the row we just selected).
		if err := deleteIndexPairTx(ctx, tx, old.RowidPk, fmt.Sprintf("replace %s", up.rel)); err != nil {
			return err
		}
	case err == sql.ErrNoRows:
		// Fresh insert.
	default:
		return fmt.Errorf("content: lookup %s: %w", up.rel, err)
	}

	updatedAt := jsonx.FormatTime(time.Now())
	docsInserted, err := q.InsertContentIndexDoc(ctx, opdb.InsertContentIndexDocParams{
		FolderUid: folderUID,
		Rel:       up.rel,
		MtimeNs:   up.mtimeNs,
		Size:      up.size,
		UpdatedAt: updatedAt,
	})
	if err != nil {
		return fmt.Errorf("content: insert doc %s: %w", up.rel, err)
	}
	if docsInserted != 1 {
		return fmt.Errorf("content: insert doc %s affected %d rows, want 1", up.rel, docsInserted)
	}
	doc, err := q.GetContentIndexDocByFolderRel(ctx, opdb.GetContentIndexDocByFolderRelParams{
		FolderUid: folderUID,
		Rel:       up.rel,
	})
	if err != nil {
		return fmt.Errorf("content: observe inserted doc %s: %w", up.rel, err)
	}
	if doc.FolderUid != folderUID || doc.Rel != up.rel || doc.MtimeNs != up.mtimeNs || doc.Size != up.size || doc.UpdatedAt != updatedAt {
		return fmt.Errorf("content: inserted doc %s did not persist the accepted values", up.rel)
	}
	// sqlc v1.31.1 rejects the FTS5 hidden rowid in this INSERT target
	// ("column rowid does not exist"); keep this fixed FTS5 insert handwritten.
	res, err := tx.ExecContext(ctx, `
INSERT INTO content_index_fts (rowid, body) VALUES (?, ?)`, doc.RowidPk, up.body)
	if err != nil {
		return fmt.Errorf("content: insert fts %s: %w", up.rel, err)
	}
	ftsInserted, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("content: count inserted fts %s: %w", up.rel, err)
	}
	if ftsInserted != 1 {
		return fmt.Errorf("content: insert fts %s affected %d rows, want 1", up.rel, ftsInserted)
	}
	body, err := q.GetContentIndexFTSBody(ctx, doc.RowidPk)
	if err != nil {
		return fmt.Errorf("content: observe inserted fts %s: %w", up.rel, err)
	}
	if body != up.body {
		return fmt.Errorf("content: inserted fts %s did not persist the accepted body", up.rel)
	}
	return nil
}

// deleteIndexPairTx removes and observes one doc/FTS pair inside the caller's
// transaction. The FTS row is deleted first, preserving the existing order.
func deleteIndexPairTx(ctx context.Context, tx *sql.Tx, rowid int64, label string) error {
	q := opdb.New(tx)
	// Keep the FTS row deletion before deleting the docs witness. Its generated
	// query uses the docs primary-key column as a bridge to the FTS hidden rowid.
	deletedFTS, err := q.DeleteContentIndexFTSByRowID(ctx, rowid)
	if err != nil {
		return fmt.Errorf("content: %s: delete fts: %w", label, err)
	}
	if deletedFTS != 1 {
		return fmt.Errorf("content: %s: fts delete affected %d rows, want 1", label, deletedFTS)
	}
	remainingFTS, err := q.CountContentIndexFTSByRowID(ctx, rowid)
	if err != nil {
		return fmt.Errorf("content: %s: observe fts delete: %w", label, err)
	}
	if remainingFTS != 0 {
		return fmt.Errorf("content: %s: fts row %d remains after delete", label, rowid)
	}
	deletedDocs, err := q.DeleteContentIndexDocByRowID(ctx, rowid)
	if err != nil {
		return fmt.Errorf("content: %s: delete doc: %w", label, err)
	}
	if deletedDocs != 1 {
		return fmt.Errorf("content: %s: doc delete affected %d rows, want 1", label, deletedDocs)
	}
	if _, err := q.GetContentIndexDocByRowID(ctx, rowid); err != sql.ErrNoRows {
		if err != nil {
			return fmt.Errorf("content: %s: observe doc delete: %w", label, err)
		}
		return fmt.Errorf("content: %s: doc row %d remains after delete", label, rowid)
	}
	return nil
}

// folderWitness loads the folder's full inventory (rel → witness), bounded
// by the inventory budget. overflow=true means the folder has more indexed
// docs than the budget — unchanged-detection degrades to full re-upsert and
// the deletion sweep is skipped (the pass reports it honestly).
func (s *Service) folderWitness(ctx context.Context, folderUID string) (map[string]docWitness, bool, error) {
	out := map[string]docWitness{}
	overflow := false
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListContentIndexFolderWitness(ctx, opdb.ListContentIndexFolderWitnessParams{
			FolderUid: folderUID,
			RowLimit:  int64(s.cfg.InventoryBudget + 1),
		})
		if err != nil {
			return fmt.Errorf("content: load inventory: %w", err)
		}
		for _, row := range rows {
			if len(out) >= s.cfg.InventoryBudget {
				overflow = true
				break
			}
			out[row.Rel] = docWitness{mtimeNs: row.MtimeNs, size: row.Size}
		}
		return nil
	})
	if err != nil || overflow {
		out = map[string]docWitness{}
	}
	return out, overflow, err
}

// sweepMissing removes doc+FTS pairs whose rel is no longer among the
// walked entries (漏项修复的删除腿), bounded to the pass's walked segment:
// only rels strictly AFTER lo (the resume marker, in WalkDir order) and —
// when hi is non-empty — up to and including hi (the last entry processed
// this pass) are judged. The caller has already proven: every tree entry
// inside (lo, hi] was seen by this pass (the range proof), and the
// inventory fit the budget. Rows outside the range are never touched here —
// the walk proves absence only inside the range, the rest is covered by
// later rotation (naslo-shoo0 不变量 1:绝不越范围判缺席,判不了就不判).
// hi "" means the walk reached the tree end (range unbounded above).
func (s *Service) sweepMissing(ctx context.Context, folderUID string, witness map[string]docWitness, seen map[string]bool, lo, hi string) (int, error) {
	var stale []string
	for rel := range witness {
		if seen[rel] {
			continue
		}
		if walkOrderCompare(lo, rel) >= 0 {
			continue // at or before the resume marker: outside this pass's range
		}
		if hi != "" && walkOrderCompare(rel, hi) > 0 {
			continue // beyond the last entry processed this pass: not yet walked
		}
		stale = append(stale, rel)
	}
	if len(stale) == 0 {
		return 0, nil
	}
	removed := 0
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		for _, rel := range stale {
			doc, err := q.GetContentIndexDocByFolderRel(ctx, opdb.GetContentIndexDocByFolderRelParams{
				FolderUid: folderUID,
				Rel:       rel,
			})
			if err == sql.ErrNoRows {
				continue // raced away; target state already reached
			}
			if err != nil {
				return fmt.Errorf("content: sweep lookup %s: %w", rel, err)
			}
			if err := deleteIndexPairTx(ctx, tx, doc.RowidPk, fmt.Sprintf("sweep %s", rel)); err != nil {
				return err
			}
			removed++
		}
		return nil
	})
	return removed, err
}

// candidateRow is one ranked pre-authorization candidate.
type candidateRow struct {
	FolderUID string
	Rel       string
	Rowid     int64
}

// candidates fetches up to budget ranked candidates whose folder is in the
// scope. The folder filter sits in the WHERE of the join — before LIMIT
// (NX-0507⑦: 页不稀疏). Ordering is bm25 (the FTS5 default rank); the
// match expression is the pre-escaped literal-term string from query.go,
// bound as a parameter — the raw user string never reaches this file.
func (s *Service) candidates(ctx context.Context, match string, scopes []folderPolicy, budget int) ([]candidateRow, error) {
	if len(scopes) == 0 {
		return nil, nil
	}
	// sqlc v1.31.1 does not expand a SQLite slice parameter into an IN list.
	// Keep this bounded production scope filter dynamic so it remains in WHERE
	// before LIMIT; only the placeholder count varies and every value is bound.
	marks := make([]string, len(scopes))
	folderArgs := make([]any, 0, len(scopes))
	for i, sc := range scopes {
		marks[i] = "?"
		folderArgs = append(folderArgs, sc.FolderUID)
	}
	query := `SELECT d.folder_uid, d.rel, d.rowid_pk
		FROM content_index_fts
		JOIN content_index_docs AS d ON d.rowid_pk = content_index_fts.rowid
		WHERE body MATCH ?
		  AND d.folder_uid IN (` + strings.Join(marks, ",") + `)
		ORDER BY bm25(content_index_fts)
		LIMIT ?`
	args := make([]any, 0, len(scopes)+2)
	args = append(args, match)
	args = append(args, folderArgs...)
	args = append(args, budget)

	var out []candidateRow
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("content: search candidates: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var c candidateRow
			if err := rows.Scan(&c.FolderUID, &c.Rel, &c.Rowid); err != nil {
				return fmt.Errorf("content: scan candidate: %w", err)
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// snippetFor generates the highlighted snippet for ONE already-authorized
// candidate (阶段 2:授权过滤先于 snippet 生成). A candidate that raced
// away yields an empty snippet — the hit stays with its path, honestly
// un-summarized.
func (s *Service) snippetFor(ctx context.Context, match string, rowid int64) (string, error) {
	var snippet string
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		got, err := opdb.New(sqlite.ReadOnly{Querier: q}).ContentIndexSnippet(ctx, opdb.ContentIndexSnippetParams{
			Match:          match,
			StartMarker:    "[",
			EndMarker:      "]",
			EllipsisMarker: "…",
			Tokens:         16,
			RowidPk:        rowid,
		})
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		snippet = got
		return nil
	})
	return snippet, err
}
