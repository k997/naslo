package operation

// query_test.go — ListOperations 只读查询动词的钉测(naslo-z2g;契约:
// internal/api/operations.go OperationsSurface 注释):
//   - 排序与 keyset:(created_at,id) 新→旧,锚是"严格更旧"二元组谓词,
//     同刻行按 id 决胜不跳行,续页恰好衔接且零重叠,遍历可穷尽;
//   - 过滤:kind/state 逐字,state 越界词 typed SCHEMA_INVALID;
//   - limit:0 = 缺省,越界 typed SCHEMA_INVALID;
//   - 锚形状:单边锚与非 canonical 时间戳 typed SCHEMA_INVALID。

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// seedAt 按 (created_at,id) 精确落一行(排序键是钉测的自变量,不能交给
// 时钟)。state 缺省 succeeded(终态行不占占用围栏,行集确定)。
func seedAt(t *testing.T, s *Store, id, kind, state, createdAt string) {
	t.Helper()
	ctx := context.Background()
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO operations (
				id, kind, target, conflict_domains_json, params_json, state, danger, confirm_state,
				progress_done, progress_total, result_json, request_hash, revision, created_at, updated_at)
			 VALUES (?, ?, 'seed-target', '[]', 'null', ?, 'NORMAL', 'NOT_REQUIRED', 0, 0, 'null', 'seed', 1, ?, ?)`,
			id, kind, state, createdAt, createdAt)
		return err
	})
	if err != nil {
		t.Fatalf("seed %s@%s: %v", id, createdAt, err)
	}
}

// newQueryStore 落一个确定的行集(时间跨两刻,t1 同刻三行含 id 决胜):
//
//	t2/op-late        (最新)
//	t1/op-c  t1/op-b  t1/op-a  (同刻,id 升序 = 旧→新)
func newQueryStore(t *testing.T) *Store {
	t.Helper()
	s := openStore(t)
	t1 := jsonx.FormatTime(time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC))
	t2 := jsonx.FormatTime(time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC))
	seedAt(t, s, "op-a", "files.copy", string(StateSucceeded), t1)
	seedAt(t, s, "op-b", "files.copy", string(StateFailed), t1)
	seedAt(t, s, "op-c", "files.delete", string(StateCancelled), t1)
	seedAt(t, s, "op-late", "files.copy", string(StateSucceeded), t2)
	return s
}

func TestListOperationsOrderAndKeyset(t *testing.T) {
	s := newQueryStore(t)
	ctx := context.Background()

	// 全量一页:新→旧,同刻按 id 降序(op-c > op-b > op-a)。
	ops, hasMore, err := s.ListOperations(ctx, ListQuery{Limit: 10})
	if err != nil || hasMore {
		t.Fatalf("full page: hasMore=%v err=%v", hasMore, err)
	}
	var got []string
	for _, op := range ops {
		got = append(got, op.ID)
	}
	want := []string{"op-late", "op-c", "op-b", "op-a"}
	if len(got) != len(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order[%d] = %q, want %q (full %v)", i, got[i], want[i], got)
		}
	}

	// keyset:limit=2 → 恰好前两行 + hasMore;锚=本页最后一行的
	// (created_at,id);续页严格更旧、零重叠;再续一页穷尽。
	seen := map[string]bool{}
	anchorQ := ListQuery{Limit: 2}
	var pages int
	for {
		ops, hasMore, err := s.ListOperations(ctx, anchorQ)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		if len(ops) == 0 && hasMore {
			t.Fatal("empty page claimed hasMore")
		}
		if len(ops) > 2 {
			t.Fatalf("page %d returned %d rows, want at most 2", pages, len(ops))
		}
		for _, op := range ops {
			if seen[op.ID] {
				t.Fatalf("page %d replays %s (keyset jumped)", pages, op.ID)
			}
			seen[op.ID] = true
		}
		pages++
		if !hasMore {
			break
		}
		last := ops[len(ops)-1]
		anchorQ.AfterCreatedAt, anchorQ.AfterID = last.CreatedAt, last.ID
		if pages > 10 {
			t.Fatal("keyset traversal did not terminate")
		}
	}
	if pages != 2 || len(seen) != 4 {
		t.Fatalf("traversal = %d page(s), %d row(s), want 2 pages / 4 rows", pages, len(seen))
	}

	// 穷尽页再续:空页且 Complete。
	lastQ := ListQuery{Limit: 2, AfterCreatedAt: jsonx.FormatTime(time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)), AfterID: "op-a"}
	ops, hasMore, err = s.ListOperations(ctx, lastQ)
	if err != nil || hasMore || len(ops) != 0 {
		t.Fatalf("exhausted continuation: n=%d hasMore=%v err=%v", len(ops), hasMore, err)
	}
}

func TestListOperationsFilters(t *testing.T) {
	s := newQueryStore(t)
	ctx := context.Background()

	// kind 过滤。
	ops, _, err := s.ListOperations(ctx, ListQuery{Kind: "files.copy", Limit: 10})
	if err != nil || len(ops) != 3 {
		t.Fatalf("kind filter: n=%d err=%v", len(ops), err)
	}
	for _, op := range ops {
		if op.Kind != "files.copy" {
			t.Fatalf("kind filter leaked %q", op.Kind)
		}
	}
	// 未知 kind 是诚实空页,不是拒绝。
	if ops, _, err = s.ListOperations(ctx, ListQuery{Kind: "no.such.kind"}); err != nil || len(ops) != 0 {
		t.Fatalf("unknown kind: n=%d err=%v", len(ops), err)
	}
	// state 过滤(词汇内)。
	ops, _, err = s.ListOperations(ctx, ListQuery{State: StateFailed})
	if err != nil || len(ops) != 1 || ops[0].ID != "op-b" {
		t.Fatalf("state filter: n=%d err=%v", len(ops), err)
	}
	// 组合过滤。
	ops, _, err = s.ListOperations(ctx, ListQuery{Kind: "files.copy", State: StateSucceeded})
	if err != nil || len(ops) != 2 {
		t.Fatalf("combined filter: n=%d err=%v", len(ops), err)
	}
}

func TestListOperationsValidationAndDefaults(t *testing.T) {
	s := newQueryStore(t)
	ctx := context.Background()

	// Limit=0 = 缺省页大小(不拒绝)。
	if _, _, err := s.ListOperations(ctx, ListQuery{}); err != nil {
		t.Fatalf("default limit: %v", err)
	}
	// 越界 limit typed SCHEMA_INVALID。
	for _, limit := range []int{-1, ListMaxLimit + 1} {
		if _, _, err := s.ListOperations(ctx, ListQuery{Limit: limit}); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("limit %d: err = %v, want typed SCHEMA_INVALID", limit, err)
		}
	}
	// 越界 state 词 typed SCHEMA_INVALID(不静默当"无此行")。
	if _, _, err := s.ListOperations(ctx, ListQuery{State: State("BOGUS")}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bogus state: err = %v, want typed SCHEMA_INVALID", err)
	}
	// 单边锚 typed SCHEMA_INVALID。
	if _, _, err := s.ListOperations(ctx, ListQuery{AfterID: "op-a"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("one-sided anchor (id): err = %v, want typed SCHEMA_INVALID", err)
	}
	if _, _, err := s.ListOperations(ctx, ListQuery{AfterCreatedAt: "2026-10-05T08:00:00.000Z"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("one-sided anchor (created_at): err = %v, want typed SCHEMA_INVALID", err)
	}
	// 非 canonical 时间戳锚 typed SCHEMA_INVALID。
	if _, _, err := s.ListOperations(ctx, ListQuery{AfterCreatedAt: "not-a-time", AfterID: "op-a"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unparsable anchor: err = %v, want typed SCHEMA_INVALID", err)
	}
}

// seedSubjectAt 落一行显式 subject 的操作行(属主过滤钉测的自变量)。
func seedSubjectAt(t *testing.T, s *Store, id, subject, createdAt string) {
	t.Helper()
	ctx := context.Background()
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO operations (
				id, kind, target, conflict_domains_json, params_json, state, danger, confirm_state,
				progress_done, progress_total, result_json, request_hash, revision, created_at, updated_at, subject)
			 VALUES (?, 'files.copy', 'seed-target', '[]', 'null', 'succeeded', 'NORMAL', 'NOT_REQUIRED',
				0, 0, 'null', 'seed', 1, ?, ?, ?)`,
			id, createdAt, createdAt, subject)
		return err
	})
	if err != nil {
		t.Fatalf("seed %s@%s: %v", id, createdAt, err)
	}
}

// TestListOperationsSubjectFilter 钉属主过滤(naslo-gzhd):Subject="" 是
// 全量腿(Admin——含 SYSTEM 行);Subject=<uid> 只回该主体的行,SYSTEM
// 行不随属主腿可见;读回行携带 subject 逐字。
func TestListOperationsSubjectFilter(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	t1 := jsonx.FormatTime(time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC))
	seedSubjectAt(t, s, "op-own1", "usr-alice", t1)
	seedSubjectAt(t, s, "op-own2", "usr-alice", t1)
	seedSubjectAt(t, s, "op-other", "usr-bob", t1)
	seedSubjectAt(t, s, "op-sys", SubjectSystem, t1)

	// 属主腿:只见自己的两行,同刻按 id 降序。
	ops, _, err := s.ListOperations(ctx, ListQuery{Subject: "usr-alice", Limit: 10})
	if err != nil {
		t.Fatalf("owner leg: %v", err)
	}
	var got []string
	for _, op := range ops {
		got = append(got, op.ID)
		if op.Subject != "usr-alice" {
			t.Fatalf("row %s subject = %q, want usr-alice", op.ID, op.Subject)
		}
	}
	if len(got) != 2 || got[0] != "op-own2" || got[1] != "op-own1" {
		t.Fatalf("owner leg rows = %v, want [op-own2 op-own1]", got)
	}

	// 全量腿:四行全回(含 SYSTEM 行)。
	ops, _, err = s.ListOperations(ctx, ListQuery{Limit: 10})
	if err != nil {
		t.Fatalf("admin leg: %v", err)
	}
	if len(ops) != 4 {
		t.Fatalf("admin leg rows = %d, want 4", len(ops))
	}
	for _, op := range ops {
		switch op.ID {
		case "op-other":
			if op.Subject != "usr-bob" {
				t.Fatalf("op-other subject = %q", op.Subject)
			}
		case "op-sys":
			if op.Subject != SubjectSystem {
				t.Fatalf("op-sys subject = %q, want SYSTEM", op.Subject)
			}
		}
	}

	// 属主腿与其他过滤词合取:kind 收窄在 subject 之内。
	ops, _, err = s.ListOperations(ctx, ListQuery{Subject: "usr-alice", Kind: "files.copy", State: StateSucceeded, Limit: 10})
	if err != nil || len(ops) != 2 {
		t.Fatalf("owner leg with filters: n=%d err=%v", len(ops), err)
	}
}
