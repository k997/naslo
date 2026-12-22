package operation

// gengates_test.go — sqlc 切换的门禁与映射验证(naslo-3ny)。
//
//   - TestGeneratedNonTerminalINListsMatchStateMachine:生成的两条非终态
//     IN-list(.sql 里的字面量)必须与状态机 NonTerminalStates() 完全一致
//     ——NX-0554 纪律(清点全部非终态类,绝不手挑子集)在 .sql 成为词汇
//     第三份拷贝后的机械化把守;新增状态漏改查询会在这里红。
//   - TestOperationRowMappingEveryColumn:行→domain 映射逐列验证,双向
//     走真实库(写入经生成的 INSERT,读回经生成的 SELECT):满行
//     (DANGEROUS/确认/进度/结果/幂等键/起止时间)与空行(NULL 列塌缩
//     为 "")各一遍,整个 Operation 结构体逐字段断言。
//   - Get 未命中:生成 :one 的 sql.ErrNoRows 保持 typed NOT_FOUND。

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 编译期断言(pilot naslo-xkn 形态产品化):生成的查询面吃 Mutate 回调的
// *sql.Tx 与读池适配器,两个事务面都不被加宽。
var (
	_ opdb.DBTX = (*sql.Tx)(nil)
	_ opdb.DBTX = sqlite.ReadOnly{}
)

// TestGeneratedNonTerminalINListsMatchStateMachine 钉死 .sql 字面量与状态
// 机的同步:两条非终态查询的 IN-list 恰好是 NonTerminalStates() 的词,
// 不多(没有终态词)、不少(每个非终态词都在)。
func TestGeneratedNonTerminalINListsMatchStateMachine(t *testing.T) {
	body, err := os.ReadFile("../sqlite/queries/operations.sql")
	if err != nil {
		t.Fatalf("read query source: %v", err)
	}
	queries := map[string]string{
		"ListOperationFences":       "",
		"ListNonTerminalOperations": "",
		"ListOperationBlockerIDs":   "",
	}
	src := string(body)
	for name := range queries {
		queries[name] = queryBlock(t, src, name)
	}

	want := NonTerminalStates()
	wantWords := make([]string, len(want))
	for i, st := range want {
		wantWords[i] = string(st)
	}
	sort.Strings(wantWords)

	for name, block := range queries {
		gotWords := quotedWords(block)
		sort.Strings(gotWords)
		if !reflect.DeepEqual(gotWords, wantWords) {
			t.Errorf("%s IN-list words = %v, want exactly NonTerminalStates() %v (NX-0554)",
				name, gotWords, wantWords)
		}
		for _, st := range []State{StateSucceeded, StateFailed, StateCancelled} {
			if strings.Contains(block, "'"+string(st)+"'") {
				t.Errorf("%s references terminal state %q; non-terminal enumeration must not reach it", name, st)
			}
		}
	}
}

// queryBlock extracts one "-- name: X" query's text up to the next
// annotation (or end of file).
func queryBlock(t *testing.T, src, name string) string {
	t.Helper()
	start := strings.Index(src, "-- name: "+name)
	if start < 0 {
		t.Fatalf("query %s not found in operations.sql", name)
	}
	rest := src[start+len("-- name: "+name):]
	if next := strings.Index(rest, "-- name:"); next >= 0 {
		rest = rest[:next]
	}
	return rest
}

var quotedWord = regexp.MustCompile(`'([a-z_]+)'`)

// quotedWords returns every single-quoted lowercase word literal in a query
// block (the IN-list vocabulary; queries here carry no other string
// literals except state/confirm words, and the two gated queries only
// pin the non-terminal set).
func quotedWords(block string) []string {
	matches := quotedWord.FindAllStringSubmatch(block, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m[1])
	}
	return out
}

// TestOperationRowMappingEveryColumn verifies the row→domain mapping column
// by column through the real database: the write path is the generated
// INSERT/CAS updates, the read path the generated SELECTs — a full struct
// comparison pins every one of the 19 columns, populated and NULL alike.
func TestOperationRowMappingEveryColumn(t *testing.T) {
	s := openStore(t)
	ctx := newTest(t)

	// 满行:DANGEROUS + 确认 + 冲突域 + 参数 + 幂等键 → 认领(起时) →
	// 进度 → 终态(结果 + 结束时)。
	created, err := s.Create(ctx, New{
		Kind:           "files.copy",
		Target:         "poolM.vol1",
		Domains:        []string{"poolM.vol1.backup"},
		Params:         jsonRaw(`{"mode":"copy","items":[2,1]}`),
		Danger:         DangerDangerous,
		IdempotencyKey: "map-key-1",
		Subject:        "usr-op-test",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Confirm != ConfirmPending {
		t.Fatalf("confirm = %q, want PENDING", created.Confirm)
	}
	// DANGEROUS 行停在 PENDING,claim 拒绝派发——先记录确认事实再认领。
	if _, changed, err := s.Confirm(ctx, created.ID); err != nil || !changed {
		t.Fatalf("confirm: changed=%v err=%v", changed, err)
	}
	claimedOp, claimed, err := s.claimNext(ctx, nil)
	if err != nil || !claimed {
		t.Fatalf("claim: claimed=%v err=%v", claimed, err)
	}
	if won, err := s.SetProgress(ctx, created.ID, claimedOp.ClaimEpoch, 3, 10); err != nil || !won {
		t.Fatalf("progress: won=%v err=%v", won, err)
	}
	finished, won, err := s.FinishFromRunningAtClaimEpoch(ctx, created.ID, claimedOp.ClaimEpoch,
		StateSucceeded, jsonRaw(`{"copied":3}`), "")
	if err != nil || !won {
		t.Fatalf("finish: won=%v err=%v", won, err)
	}

	full, err := s.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !reflect.DeepEqual(full, finished) {
		t.Fatalf("Get != finish return:\n got %+v\nwant %+v", full, finished)
	}

	// 逐列:所有 19 列在 domain 形状上各归各位。
	if full.ID == "" || !strings.HasPrefix(full.ID, "op-") {
		t.Errorf("ID = %q, want op- prefixed uid", full.ID)
	}
	if full.Kind != "files.copy" || full.Target != "poolM.vol1" {
		t.Errorf("Kind/Target = %q/%q, want files.copy/poolM.vol1", full.Kind, full.Target)
	}
	if !reflect.DeepEqual(full.Domains, []string{"poolM.vol1.backup"}) {
		t.Errorf("Domains = %v, want [poolM.vol1.backup] (conflict_domains_json decoded)", full.Domains)
	}
	// Create 落库前对 params 做规范化(jsonx canonical:键序归一),读回
	// 逐字节等于库内 params_json。
	if string(full.Params) != `{"items":[2,1],"mode":"copy"}` {
		t.Errorf("Params = %s, want canonical params_json", full.Params)
	}
	if full.State != StateSucceeded || full.Danger != DangerDangerous || full.Confirm != ConfirmConfirmed {
		t.Errorf("State/Danger/Confirm = %q/%q/%q, want succeeded/DANGEROUS/CONFIRMED",
			full.State, full.Danger, full.Confirm)
	}
	if full.ProgressDone != 3 || full.ProgressTotal != 10 {
		t.Errorf("Progress = %d/%d, want 3/10", full.ProgressDone, full.ProgressTotal)
	}
	if string(full.Result) != `{"copied":3}` {
		t.Errorf("Result = %s, want {\"copied\":3} (result_json)", full.Result)
	}
	if full.ErrorMessage != "" {
		t.Errorf("ErrorMessage = %q, want \"\" (empty message keeps existing NULL)", full.ErrorMessage)
	}
	if full.IdempotencyKey != "map-key-1" {
		t.Errorf("IdempotencyKey = %q, want map-key-1 (NULL→\"\" collapse is covered below)", full.IdempotencyKey)
	}
	if len(full.RequestHash) != 64 {
		t.Errorf("RequestHash = %q, want 64-hex sha256", full.RequestHash)
	}
	if full.Revision != 5 {
		t.Errorf("Revision = %d, want 5 (insert + confirm + claim + progress + finish)", full.Revision)
	}
	for name, ts := range map[string]string{"CreatedAt": full.CreatedAt, "UpdatedAt": full.UpdatedAt, "StartedAt": full.StartedAt, "FinishedAt": full.FinishedAt} {
		if len(ts) != 30 {
			t.Errorf("%s = %q, want 30-char canonical jsonx timestamp", name, ts)
		}
	}
	if _, err := jsonx.ParseTime(full.CreatedAt); err != nil {
		t.Errorf("CreatedAt %q is not canonical: %v", full.CreatedAt, err)
	}

	// 空行:NULL 列(error_message/idempotency_key/started_at/finished_at)
	// 读回塌缩为 "",与切换前手写 scan 完全同形(persistence.md §3:NULL
	// 是"尚未发生",不是静默空串值——塌缩点只在读出侧)。
	if _, err := s.Create(ctx, New{Kind: "files.move", Target: "poolM.vol2", Subject: "usr-op-test"}); err != nil {
		t.Fatalf("create bare: %v", err)
	}
	bare, hasMore, err := s.ListOperations(ctx, ListQuery{Kind: "files.move"})
	if err != nil || len(bare) != 1 || hasMore {
		t.Fatalf("list bare: n=%d hasMore=%v err=%v", len(bare), hasMore, err)
	}
	b := bare[0]
	if b.ErrorMessage != "" || b.IdempotencyKey != "" || b.StartedAt != "" || b.FinishedAt != "" {
		t.Errorf("NULL columns = %q/%q/%q/%q, want all \"\"",
			b.ErrorMessage, b.IdempotencyKey, b.StartedAt, b.FinishedAt)
	}
	if string(b.Result) != "null" {
		t.Errorf("Result = %s, want literal null (insert default)", b.Result)
	}
	if !reflect.DeepEqual(b.Domains, []string{}) {
		t.Errorf("Domains = %v, want empty (non-nil) slice from '[]' json", b.Domains)
	}
	if b.Danger != DangerNormal || b.Confirm != ConfirmNotRequired {
		t.Errorf("Danger/Confirm = %q/%q, want NORMAL/NOT_REQUIRED", b.Danger, b.Confirm)
	}

	// 映射防御分支:坏 conflict_domains_json 报文原样保留(与切换前
	// scan 同文),mapRow 单元级验证。
	if _, err := mapRow(opdb.Operation{ID: "op-x", ConflictDomainsJson: "[1]"}); err == nil ||
		!strings.Contains(err.Error(), "conflict_domains_json is not a string array") {
		t.Errorf("mapRow bad domains err = %v, want not-a-string-array error", err)
	}
	d, err := mapRow(opdb.Operation{ID: "op-y"})
	if err != nil || d.Domains != nil {
		t.Errorf("mapRow empty domains = %v, %v; want nil, nil", d.Domains, err)
	}
}

// TestGetUnknownIDIsTypedNotFound keeps the :one sql.ErrNoRows → typed
// NOT_FOUND translation on the generated query path.
func TestGetUnknownIDIsTypedNotFound(t *testing.T) {
	s := openStore(t)
	if _, err := s.Get(context.Background(), "op-missing"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("get missing: err = %v, want typed NOT_FOUND", err)
	}
}

func jsonRaw(s string) json.RawMessage { return json.RawMessage(s) }
