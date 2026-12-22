package audit

// read_test.go — 审计读取面钉测(naslo-uty.7):keyset 分页、时间窗、
// 词汇过滤、形状拒绝、坏行损坏的 typed INTERNAL、actor NULL 呈现。

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

func readDB(t *testing.T) *sqlite.DB {
	t.Helper()
	return mustOpenDB(t)
}

func TestMapAuditEventRowColumns(t *testing.T) {
	row := opdb.ListAuditEventsRow{
		ID: "ae-test", At: "2026-10-10T12:00:00.000000000Z", Source: "WEB",
		ActorID: "usr-admin", Action: "principal.disable", Target: "usr-7",
		Result: "OK", DetailsJson: `{"reason":"requested"}`,
		CreatedAt: "2026-10-10T12:00:01.000000000Z",
	}
	got, err := mapAuditEventRow(row)
	if err != nil {
		t.Fatalf("mapAuditEventRow: %v", err)
	}
	if got.ID != row.ID || got.At != row.At || got.Source != row.Source ||
		got.ActorID != row.ActorID || got.Action != row.Action || got.Target != row.Target ||
		got.Result != row.Result || got.CreatedAt != row.CreatedAt {
		t.Fatalf("mapped scalar columns = %+v, want row values %+v", got, row)
	}
	if len(got.Details) != 1 || got.Details["reason"] != "requested" {
		t.Fatalf("mapped details = %#v, want reason=requested", got.Details)
	}
}

func mustAppendEvent(t *testing.T, db *sqlite.DB, ev Event) {
	t.Helper()
	ctx := context.Background()
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		return AppendTx(ctx, tx, ev)
	})
	if err != nil {
		t.Fatalf("AppendTx(%s): %v", ev.Action, err)
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := jsonx.ParseTime(s)
	if err != nil {
		t.Fatalf("fixture time %q: %v", s, err)
	}
	return v
}

func insertLoginFailure(t *testing.T, db *sqlite.DB, loginName, reason, at string) {
	t.Helper()
	ctx := context.Background()
	atT, err := jsonx.ParseTime(at)
	if err != nil {
		t.Fatalf("fixture time: %v", err)
	}
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		return RecordLoginFailureTx(ctx, tx, LoginFailure{
			Source: SourceWeb, LoginName: loginName, Reason: reason, At: atT,
		})
	})
	if err != nil {
		t.Fatalf("RecordLoginFailureTx: %v", err)
	}
}

func TestListPagesKeysetOrder(t *testing.T) {
	db := readDB(t)
	ctx := context.Background()
	// 同一秒内两条 + 递增时刻:at 定宽,at 相同时按 id 全序。
	base := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	for i := range 5 {
		mustAppendEvent(t, db, Event{
			Source: SourceAPI, ActorID: "usr-admin", Action: ActionStorageDestroy,
			Target: "st-" + string(rune('a'+i)), Result: ResultOK,
			At: base.Add(time.Duration(i/2) * time.Hour),
		})
	}
	var seen []string
	var seenKeys []string
	var afterAt, afterID string
	pages := 0
	for {
		recs, hasMore, err := List(ctx, db, Query{AfterAt: afterAt, AfterID: afterID, Limit: 2})
		if err != nil {
			t.Fatalf("List page %d: %v", pages, err)
		}
		for _, r := range recs {
			seen = append(seen, r.Action+"/"+r.Target)
			seenKeys = append(seenKeys, r.At+"\x00"+r.ID)
		}
		if len(recs) == 0 {
			t.Fatalf("List returned an empty page with more to go (pages=%d)", pages)
		}
		pages++
		if !hasMore {
			break
		}
		afterAt, afterID = recs[len(recs)-1].At, recs[len(recs)-1].ID
		if pages > 10 {
			t.Fatal("keyset pagination did not terminate")
		}
	}
	if len(seen) != 5 {
		t.Fatalf("collected %d rows across pages, want 5", len(seen))
	}
	// 键集契约是 (at, id) 全序(注释:at 相同时按 id 全序),不是 target
	// 字母序——同 at 对内 id 随机,跨 at 段才由 at 决定。断言两件事:游标
	// 单调(任一行 (at,id) 不得早于前一行,逐字对钉 List 的 ORDER BY at, id)
	// 与五条目标不重不漏。
	got := map[string]bool{}
	for _, s := range seen {
		got[s[len("storage.destroy/"):]] = true
	}
	for _, want := range []string{"st-a", "st-b", "st-c", "st-d", "st-e"} {
		if !got[want] {
			t.Fatalf("target %s missing from keyset walk: %v", want, seen)
		}
	}
	for i := 1; i < len(seenKeys); i++ {
		if seenKeys[i-1] > seenKeys[i] {
			t.Fatalf("keyset order violated at row %d: %v vs %v", i, seenKeys[i-1], seenKeys[i])
		}
	}
}

func TestListFiltersAndTimeWindow(t *testing.T) {
	db := readDB(t)
	ctx := context.Background()
	t1 := jsonx.FormatTime(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	t2 := jsonx.FormatTime(time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC))
	t3 := jsonx.FormatTime(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC))
	insertLoginFailure(t, db, "alice", "invalid_password", t1)
	insertLoginFailure(t, db, "root", "unknown_login_name", t3)
	mustAppendEvent(t, db, Event{Source: SourceService, Action: ActionRoleGrant,
		Target: "usr-alice", Result: ResultOK, At: mustTime(t, t2)})

	// 时间窗:闭区间。
	recs, _, err := List(ctx, db, Query{From: t2, To: t3})
	if err != nil {
		t.Fatalf("window: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("window rows = %d, want 2", len(recs))
	}
	// action 精确过滤:登录窄入口行必须可按 auth.login_failure 筛出。
	recs, _, err = List(ctx, db, Query{Action: "auth.login_failure"})
	if err != nil {
		t.Fatalf("action filter: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("login_failure rows = %d, want 2", len(recs))
	}
	for _, r := range recs {
		if r.Result != "DENIED" || r.ActorID != "" {
			t.Fatalf("login failure row not narrow-entry shape: %+v", r)
		}
	}
	// source + result 组合。
	recs, _, err = List(ctx, db, Query{Source: "SERVICE", Result: "OK"})
	if err != nil {
		t.Fatalf("source/result filter: %v", err)
	}
	if len(recs) != 1 || recs[0].Action != string(ActionRoleGrant) {
		t.Fatalf("source/result filter rows = %+v", recs)
	}
	// 读侧词汇完整:legacy.record 可读不可写。
	if !readableActions[ActionLegacyRecord] {
		t.Fatal("legacy.record must be a readable action")
	}
	if auditableActions[ActionLegacyRecord] {
		t.Fatal("legacy.record must NOT be a writable action")
	}
}

func TestListShapeAndVocabularyRejections(t *testing.T) {
	db := readDB(t)
	ctx := context.Background()
	bad := []Query{
		{Limit: -1},
		{Limit: MaxQueryLimit + 1},
		{AfterAt: "2026-10-01T00:00:00.000000000Z"}, // cursor 半边
		{AfterID: "ae-x"},
		{From: "2026-10-01"}, // 非定宽 jsonx UTC
		{To: "2026-13-99T00:00:00.000000000Z"},
		{Action: "file.write"}, // 写侧白名单外,读侧同样拒绝
		{Action: "not-a-thing"},
		{Source: "ROUTER"},
		{Result: "MAYBE"},
	}
	for i, q := range bad {
		if _, _, err := List(ctx, db, q); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("bad query %d (%+v): err = %v, want SCHEMA_INVALID", i, q, err)
		}
	}
}

func TestListCorruptDetailsIsTypedInternal(t *testing.T) {
	db := readDB(t)
	ctx := context.Background()
	insertLoginFailure(t, db, "alice", "invalid_password",
		jsonx.FormatTime(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)))
	// 绕过写面直改 details_json 为合法 JSON、非法 map(过 CHECK,
	// 过不了 map[string]string 解码):模拟存储事实损坏。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE audit_events SET details_json = '[1,2]'`)
		return err
	}); err != nil {
		t.Fatalf("corrupt row: %v", err)
	}
	_, _, err := List(ctx, db, Query{})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("corrupt details: err = %v, want typed INTERNAL", err)
	}
}

func TestListEmptyStoreAndZeroLimitDefault(t *testing.T) {
	db := readDB(t)
	ctx := context.Background()
	recs, hasMore, err := List(ctx, db, Query{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(recs) != 0 || hasMore {
		t.Fatalf("empty store: recs=%d hasMore=%v", len(recs), hasMore)
	}
}
