package notify

// 规则管理审计验收(naslo-i7ou.8,§12 notify.rule.add/remove):
//   - 增加/删除事件在同一事务内读回真实业务事实(recipient/channel/
//     filter 摘要;删除事件先读后删);
//   - filter 摘要只投影 severity/category/对象引用范围,对 name(自由
//     文本)与轴登记顺序不敏感,凭据与正文无处可入;
//   - 同事务形状:审计失败回滚规则写入/删除;
//   - 词汇钉死:action 字面量与 audit 域词表逐字一致(_test 引用合法);
//     非 OK 事件 typed reason 完整。

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

func TestNotifyRuleAuditActionVocabularyMatchesAuditDomain(t *testing.T) {
	if got, want := auditActionNotifyRuleAdd, string(audit.ActionNotifyRuleAdd); got != want {
		t.Fatalf("add action = %q, audit domain has %q", got, want)
	}
	if got, want := auditActionNotifyRuleRemove, string(audit.ActionNotifyRuleRemove); got != want {
		t.Fatalf("remove action = %q, audit domain has %q", got, want)
	}
	// §12 action 专属键:两个 action 同表,且只有这两个 action。
	if len(notifyAuditDetailKeys) != 2 {
		t.Fatalf("notify audit actions = %d, want exactly add and remove", len(notifyAuditDetailKeys))
	}
	for action, keys := range notifyAuditDetailKeys {
		for _, key := range []string{"recipient_id", "channel", "filter_digest"} {
			if !keys[key] {
				t.Fatalf("%s whitelist misses %q", action, key)
			}
		}
		if len(keys) != 3 {
			t.Fatalf("%s whitelist = %v, want exactly recipient_id/channel/filter_digest", action, keys)
		}
	}
}

// TestNotifyAuditDetailKeysMatchAuditDomain 把本域私有 per-action details 白
// 名单(与公共键副本)钉到 audit 域导出的单一事实源:逐 action 键集全等,
// 任一侧单方面扩键/缩键即红(naslo-5s1l)。
func TestNotifyAuditDetailKeysMatchAuditDomain(t *testing.T) {
	for action, keys := range notifyAuditDetailKeys {
		want, scoped := audit.ManagementDetailKeys(audit.Action(action))
		if !scoped {
			t.Fatalf("notify audits %q, but the audit domain has no §12 entry for it", action)
		}
		for key := range keys {
			if _, ok := want[key]; !ok {
				t.Errorf("notify action %s allows key %q outside the audit domain §12 allowlist", action, key)
			}
		}
		for key := range want {
			if !keys[key] {
				t.Errorf("notify action %s is missing §12 allowlist key %q pinned by the audit domain", action, key)
			}
		}
	}
	public := audit.PublicManagementDetailKeys()
	for key := range notifyAuditPublicDetailKeys {
		if _, ok := public[key]; !ok {
			t.Errorf("notify public detail key %q is outside the audit domain public set", key)
		}
	}
	for key := range public {
		if !notifyAuditPublicDetailKeys[key] {
			t.Errorf("notify public detail key set is missing audit domain public key %q", key)
		}
	}
}

// newAuditSvc 装配一个无预置规则的 Service(fixture 默认规则不带审计
// 调用方,会落 UNKNOWN 事件;本文件的读回断言要干净的事件流)。
func newAuditSvc(t *testing.T) (*Service, *sqlite.DB) {
	t.Helper()
	db := openControlDB(t)
	ck := newFakeClock()
	nb := &fakeNotifier{}
	return New(Config{DB: db, Clock: ck.Now, Notifiers: map[string]Notifier{"mem": nb}}), db
}

type ruleAuditEvent struct {
	Source  string
	Actor   string
	Action  string
	Result  string
	Target  string
	Details map[string]string
}

func readRuleAuditEvents(t *testing.T, db *sqlite.DB) []ruleAuditEvent {
	t.Helper()
	var events []ruleAuditEvent
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(), `SELECT source, actor_id, action, result, target, details_json
			FROM audit_events WHERE action IN ('notify.rule.add','notify.rule.remove') ORDER BY rowid`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var event ruleAuditEvent
			var actor sql.NullString
			var details string
			if err := rows.Scan(&event.Source, &actor, &event.Action, &event.Result, &event.Target, &details); err != nil {
				return err
			}
			if actor.Valid {
				event.Actor = actor.String
			}
			if err := json.Unmarshal([]byte(details), &event.Details); err != nil {
				return err
			}
			events = append(events, event)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read rule audit events: %v", err)
	}
	return events
}

func TestRuleAddRemoveAuditRecordsReadBackFacts(t *testing.T) {
	svc, db := newAuditSvc(t)
	ctx := context.Background()
	caller := AuditContext{Source: AuditSourceAPI, ActorID: "usr-admin"}
	// name 是自由文本:它必须不出现在事件里,用显眼片段钉死。
	added, err := svc.AddRule(ctx, Rule{
		Name: "private-unaudited-label", Recipient: "usr-ops",
		Selector: Selector{Severities: []string{"ERROR", "WARNING"}, Kinds: []string{"ALERT"}},
		Channel:  "mem",
	}, caller)
	if err != nil {
		t.Fatalf("add rule: %v", err)
	}
	if err := svc.RemoveRule(ctx, added.UID, caller); err != nil {
		t.Fatalf("remove rule: %v", err)
	}
	if rules, err := svc.ListRules(ctx); err != nil || len(rules) != 0 {
		t.Fatalf("rules after remove = %v, %v; want empty", rules, err)
	}

	events := readRuleAuditEvents(t, db)
	if len(events) != 2 {
		t.Fatalf("rule audit events = %d, want add and remove", len(events))
	}
	digests := map[string]string{}
	for i, action := range []string{auditActionNotifyRuleAdd, auditActionNotifyRuleRemove} {
		event := events[i]
		if event.Action != action {
			t.Fatalf("event %d action = %q, want %q", i, event.Action, action)
		}
		if event.Source != AuditSourceAPI || event.Actor != caller.ActorID ||
			event.Result != auditResultOK || event.Target != added.UID {
			t.Fatalf("%s event identity = %+v", action, event)
		}
		// details 键集合钉死:OK 事件恰为 phase + 三个 action 专属键,
		// 凭据/正文/自由文本在结构上进不来。
		if len(event.Details) != 4 {
			t.Fatalf("%s details keys = %v, want exactly phase/recipient_id/channel/filter_digest", action, event.Details)
		}
		if event.Details["phase"] != "completed" ||
			event.Details["recipient_id"] != "usr-ops" || event.Details["channel"] != "mem" {
			t.Fatalf("%s details = %+v, want read-back facts", action, event.Details)
		}
		raw, err := json.Marshal(event.Details)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "private-unaudited-label") {
			t.Fatalf("%s event leaked the free-text rule name: %s", action, raw)
		}
		digest := event.Details["filter_digest"]
		if _, err := hex.DecodeString(digest); err != nil || len(digest) != 64 {
			t.Fatalf("%s filter_digest = %q, want a 64-char sha256 hex projection", action, digest)
		}
		digests[action] = digest
	}
	// 删除事件的摘要是删除前读回的同一过滤器:两事件逐字相等。
	if digests[auditActionNotifyRuleAdd] != digests[auditActionNotifyRuleRemove] {
		t.Fatalf("remove digest %q differs from add digest %q",
			digests[auditActionNotifyRuleRemove], digests[auditActionNotifyRuleAdd])
	}
}

func TestNotifyFilterDigestIgnoresNameAndAxisOrder(t *testing.T) {
	base := Selector{Severities: []string{"WARNING", "ERROR"}, Kinds: []string{"ALERT"}, SubjectPrefix: "st-"}
	shuffled := Selector{Severities: []string{"ERROR", "WARNING"}, Kinds: []string{"ALERT"}, SubjectPrefix: "st-"}
	duped := Selector{Severities: []string{"ERROR", "ERROR", "WARNING"}, Kinds: []string{"ALERT"}, SubjectPrefix: "st-"}
	first, err := notifyFilterDigest(base)
	if err != nil {
		t.Fatal(err)
	}
	// 摘要属于订阅集合,不属于登记顺序或重复登记。
	for _, variant := range []Selector{shuffled, duped} {
		got, err := notifyFilterDigest(variant)
		if err != nil {
			t.Fatal(err)
		}
		if got != first {
			t.Fatalf("digest(%+v) = %q, want %q (order/duplicate independent)", variant, got, first)
		}
	}
	// 轴事实变化必须可见:同一规则改一档 severity,摘要必须变。
	narrowed, err := notifyFilterDigest(Selector{Severities: []string{"WARNING"}, Kinds: []string{"ALERT"}, SubjectPrefix: "st-"})
	if err != nil {
		t.Fatal(err)
	}
	if narrowed == first {
		t.Fatal("digest ignored a severity axis change")
	}
	// 自由文本不在投影入参里:Selector 没有 name 字段,编译期已排除;
	// 这里钉的是空轴与 prefix 缺席的形状稳定性。
	empty, err := notifyFilterDigest(Selector{})
	if err != nil {
		t.Fatal(err)
	}
	if empty == first {
		t.Fatal("digest ignored the subject prefix axis")
	}
}

func TestRuleAuditFailureRollsBackRuleWrite(t *testing.T) {
	svc, db := newAuditSvc(t)
	ctx := context.Background()
	// API 来源不带认证主体:事件在事务内被拒绝,规则插入随之回滚。
	_, err := svc.AddRule(ctx, Rule{
		Name: "doomed", Recipient: "usr-ops",
		Selector: Selector{Kinds: []string{"ALERT"}}, Channel: "mem",
	}, AuditContext{Source: AuditSourceAPI})
	if err == nil {
		t.Fatal("add without actor unexpectedly succeeded")
	}
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("add without actor = %v, want typed SCHEMA_INVALID", err)
	}
	rules, err := svc.ListRules(ctx)
	if err != nil || len(rules) != 0 {
		t.Fatalf("rules after refused add = %v, %v; want the rule rolled back", rules, err)
	}
	if events := readRuleAuditEvents(t, db); len(events) != 0 {
		t.Fatalf("refused add left %d audit events", len(events))
	}

	// 删除面同形状:先落一条合法规则,再用坏调用方删——删除已执行、
	// 审计被拒,整个事务必须回到删除前。
	good, err := svc.AddRule(ctx, Rule{
		Name: "kept", Recipient: "usr-ops",
		Selector: Selector{Kinds: []string{"ALERT"}}, Channel: "mem",
	}, AuditContext{Source: AuditSourceAPI, ActorID: "usr-admin"})
	if err != nil {
		t.Fatalf("add kept rule: %v", err)
	}
	if err := svc.RemoveRule(ctx, good.UID, AuditContext{Source: AuditSourceAPI}); err == nil {
		t.Fatal("remove without actor unexpectedly succeeded")
	}
	rules, err = svc.ListRules(ctx)
	if err != nil || len(rules) != 1 || rules[0].UID != good.UID {
		t.Fatalf("rules after refused remove = %v, %v; want the rule restored", rules, err)
	}
	events := readRuleAuditEvents(t, db)
	if len(events) != 1 || events[0].Action != auditActionNotifyRuleAdd {
		t.Fatalf("events after refused remove = %+v, want only the add event", events)
	}

	// 来源词表外的调用方同样拒绝(域不发明来源)。
	if _, err := svc.AddRule(ctx, Rule{
		Name: "bad-source", Recipient: "usr-ops",
		Selector: Selector{Kinds: []string{"ALERT"}}, Channel: "mem",
	}, AuditContext{Source: "TELEPORT", ActorID: "usr-admin"}); err == nil {
		t.Fatal("add with an out-of-vocabulary source unexpectedly succeeded")
	}
}

func runAppendNotifyAuditTx(t *testing.T, db *sqlite.DB, caller AuditContext, action, target, result string, details map[string]string) error {
	t.Helper()
	return db.Mutate(context.Background(), func(tx *sql.Tx) error {
		return appendNotifyAuditTx(context.Background(), tx, caller, action, target, result, details)
	})
}

// TestAppendNotifyAuditTxRejectsVocabularyViolations 钉事件发射路径的
// 全部拒绝模式,包括拒绝/失败事件 typed reason 完整(§12)。
func TestAppendNotifyAuditTxRejectsVocabularyViolations(t *testing.T) {
	caller := AuditContext{Source: AuditSourceAPI, ActorID: "usr-admin"}
	okDetails := map[string]string{
		"phase": "completed", "recipient_id": "usr-ops", "channel": "mem",
		"filter_digest": strings.Repeat("a", 64),
	}
	cases := []struct {
		name    string
		caller  AuditContext
		action  string
		target  string
		result  string
		details map[string]string
		wantErr bool
	}{
		{"ok completion", caller, auditActionNotifyRuleAdd, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultOK, okDetails, false},
		{"action outside vocabulary", caller, "notify.rule.mutate", "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultOK, okDetails, true},
		{"result outside vocabulary", caller, auditActionNotifyRuleRemove, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", "MAYBE", okDetails, true},
		{"source outside vocabulary", AuditContext{Source: "TELEPORT", ActorID: "usr-admin"}, auditActionNotifyRuleAdd, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultOK, okDetails, true},
		{"unknown source with actor", AuditContext{Source: auditSourceUnknown, ActorID: "usr-admin"}, auditActionNotifyRuleAdd, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultOK, okDetails, true},
		{"api source without actor", AuditContext{Source: AuditSourceAPI}, auditActionNotifyRuleAdd, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultOK, okDetails, true},
		{"empty target", caller, auditActionNotifyRuleRemove, "", auditResultOK, okDetails, true},
		{"failed without typed reason", caller, auditActionNotifyRuleRemove, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultFailed, okDetails, true},
		{"denied with typed reason", caller, auditActionNotifyRuleRemove, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultDenied, map[string]string{
			"phase": "preflight", "reason": "PERMISSION_DENIED", "recipient_id": "usr-ops",
			"channel": "mem", "filter_digest": strings.Repeat("a", 64),
		}, false},
		{"invalid phase", caller, auditActionNotifyRuleAdd, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultOK, map[string]string{
			"phase": "almost", "recipient_id": "usr-ops", "channel": "mem", "filter_digest": strings.Repeat("a", 64),
		}, true},
		{"free-text key not allowlisted", caller, auditActionNotifyRuleAdd, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultOK, map[string]string{
			"phase": "completed", "recipient_id": "usr-ops", "channel": "mem",
			"filter_digest": strings.Repeat("a", 64), "name": "free text is not a fact",
		}, true},
		{"secret-shaped key", caller, auditActionNotifyRuleAdd, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultOK, map[string]string{
			"phase": "completed", "recipient_id": "usr-ops", "channel": "mem",
			"filter_digest": strings.Repeat("a", 64), "channel_secret": "x",
		}, true},
		{"non-snake key", caller, auditActionNotifyRuleAdd, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultOK, map[string]string{
			"phase": "completed", "RecipientID": "usr-ops", "channel": "mem",
			"filter_digest": strings.Repeat("a", 64),
		}, true},
		{"control character in value", caller, auditActionNotifyRuleAdd, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultOK, map[string]string{
			"phase": "completed", "recipient_id": "usr\nops", "channel": "mem",
			"filter_digest": strings.Repeat("a", 64),
		}, true},
	}
	for _, tc := range cases {
		db := openControlDB(t)
		err := runAppendNotifyAuditTx(t, db, tc.caller, tc.action, tc.target, tc.result, tc.details)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s: append accepted, want typed refusal", tc.name)
			} else if !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Errorf("%s: err = %v, want SCHEMA_INVALID", tc.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: append refused: %v", tc.name, err)
		}
	}
}

// TestNotifyRuleAuditRollsBackWithWriteAlreadyCovered 的补充:合法 FAILED
// 事件(reason=RETRY_LIMIT)在事务内落库后可逐字读回——非 OK 词汇与
// reason 一起成为持久事实。
func TestNotifyRuleAuditPersistsTypedReasonOnNonOK(t *testing.T) {
	db := openControlDB(t)
	err := runAppendNotifyAuditTx(t, db, AuditContext{Source: AuditSourceAPI, ActorID: "usr-admin"},
		auditActionNotifyRuleAdd, "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h", auditResultFailed, map[string]string{
			"phase": "completed", "reason": "RETENTION_LIMIT", "recipient_id": "usr-ops",
			"channel": "mem", "filter_digest": strings.Repeat("b", 64),
		})
	if err != nil {
		t.Fatalf("failed event with typed reason: %v", err)
	}
	events := readRuleAuditEvents(t, db)
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	event := events[0]
	if event.Result != auditResultFailed || event.Details["reason"] != "RETENTION_LIMIT" ||
		event.Details["phase"] != "completed" {
		t.Fatalf("persisted non-OK event = %+v", event)
	}
}
