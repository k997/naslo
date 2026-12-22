package notify

// events_test.go — 站内记录落库的伴生 SSE 提示钉测(naslo-r7kf,
// architecture.md §11.3:"前台使用 SSE……站内持久记录是事实源,Push 是
// 尽力送达提示。……重连后查询站内记录;不以 SSE 代替后台系统推送")。
//
// 钉三件事:
//  1. 词汇:topic "notify"、事件名 "notify.changed"——字面量漂移即红
//     (events 契约:topic 是使用方常量、无注册表,api 侧
//     internal/api/events.go 的同字面量由那边自己的测试钉住)。
//  2. 载荷键闭集 = 空集:§11.3 出站面敏感清单(凭据材料、观察令牌、
//     文件路径与文件名)的词不进 SSE 载荷;标题/正文/对象引用恰是文件
//     路径与文件名的高发地,故提示载荷一个字段都不带,客户端重读站内
//     读面(GET /api/v1/notifications)取事实。
//  3. 发布语义:事件是记录的伴生提示——站内事实(事务提交)先行,仅在
//     可观察状态变化(Created/Merged/Superseded)后发一词;幂等重放
//     (零新副作用)不发;无规则命中(typed 拒绝,未落任何行)不发;
//     nil 总线 = 诚实缺席,落库照常。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/events"
)

// Vocabulary literals are pinned verbatim: the api side
// (internal/api/events.go) subscribes by the same literals, each side
// pinned by its own tests (events contract: topics are user constants,
// there is no registry).
func TestNotifyEventVocabularyLiterals(t *testing.T) {
	if got := string(TopicNotify); got != "notify" {
		t.Fatalf(`TopicNotify = %q, want "notify"`, got)
	}
	if got := EventRecordChanged; got != "notify.changed" {
		t.Fatalf(`EventRecordChanged = %q, want "notify.changed"`, got)
	}
}

// busFx is fx with an event bus: same bootstrap DB, injected clock and
// fake notifier, plus a live subscription on the notify topic to observe
// what Enqueue publishes.
type busFx struct {
	fx
	bus *events.Bus
	sub *events.Subscription
}

func newBusFx(t *testing.T) *busFx {
	t.Helper()
	bus := events.NewBus(events.BusOptions{})
	db := openControlDB(t)
	clock := newFakeClock()
	nb := &fakeNotifier{}
	svc := New(Config{
		DB:             db,
		Clock:          clock.Now,
		Notifiers:      map[string]Notifier{"mem": nb},
		CrashAfterSend: nb.crashFor,
		Bus:            bus,
	})
	b := &busFx{
		fx:  fx{t: t, db: db, clock: clock, nb: nb, svc: svc},
		bus: bus,
	}
	b.addRule(Rule{
		Name:      "ops",
		Recipient: "usr-admin",
		Selector:  Selector{Severities: []string{string(SeverityWarning)}},
		Channel:   "mem",
	})
	sub, err := bus.Subscribe(events.SubOptions{Topics: []events.Topic{TopicNotify}})
	if err != nil {
		t.Fatalf("subscribe notify topic: %v", err)
	}
	b.sub = sub
	t.Cleanup(sub.Close)
	return b
}

// nextHint reads one delivery. Publish fans out synchronously under the bus
// mutex, so by the time Enqueue has returned the hint is already buffered —
// no sleeps anywhere.
func (b *busFx) nextHint() events.Event {
	b.t.Helper()
	select {
	case d, ok := <-b.sub.Deliveries():
		if !ok {
			b.t.Fatal("subscription closed before a hint arrived")
		}
		if d.Kind != events.DeliveryEvent {
			b.t.Fatalf("delivery kind = %d, want DeliveryEvent (resync: %q)", d.Kind, d.Reason)
		}
		return d.Event
	case <-time.After(5 * time.Second):
		b.t.Fatal("timed out waiting for the notify hint")
		return events.Event{}
	}
}

// assertQuiet proves no hint is buffered (deterministic: Publish queues
// synchronously before Enqueue returns, so emptiness after return is final).
func (b *busFx) assertQuiet() {
	b.t.Helper()
	select {
	case d := <-b.sub.Deliveries():
		b.t.Fatalf("unexpected hint delivered: %+v", d)
	default:
	}
}

// assertEmptyObjectHint pins the payload closed set: exactly "{}", single
// line, zero keys. Nothing else may ride the wire.
func assertEmptyObjectHint(t *testing.T, ev events.Event) {
	t.Helper()
	data := string(ev.Data)
	if strings.ContainsAny(data, "\n") {
		t.Fatalf("hint payload must be single-line: %q", data)
	}
	if data != "{}" {
		t.Fatalf("hint payload = %s, want {} (closed set: no fields on the SSE outbound face)", data)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(ev.Data, &keys); err != nil {
		t.Fatalf("hint payload %q is not JSON: %v", data, err)
	}
	if len(keys) != 0 {
		t.Fatalf("hint payload key set = %v, want the empty set", keys)
	}
}

// TestEnqueuePublishesSanitizedRecordHint: a record lands (transaction
// committed) and exactly one notify.changed hint follows — carrying nothing
// but the empty object, even though the message text is full of §11.3-listed
// sensitive vocabulary (file paths, file names).
func TestEnqueuePublishesSanitizedRecordHint(t *testing.T) {
	b := newBusFx(t)
	res := b.publish("alert-1", Message{
		Title:      "backup scan hit /mnt/pool/private/tax_records_2026.txt",
		Body:       "quarantined /mnt/pool/private/family/往返机票扫描件.pdf for review",
		Severity:   SeverityWarning,
		Kind:       KindAlert,
		SubjectRef: "/mnt/pool/private/tax_records_2026.txt",
	})
	if !res.Created || len(res.UIDs) != 1 {
		t.Fatalf("enqueue result = %+v, want one created record", res)
	}
	ev := b.nextHint()
	if ev.Topic != TopicNotify {
		t.Fatalf("hint topic = %q, want %q", ev.Topic, TopicNotify)
	}
	if ev.Name != EventRecordChanged {
		t.Fatalf("hint name = %q, want %q", ev.Name, EventRecordChanged)
	}
	assertEmptyObjectHint(t, ev)
	// Belt and braces on the discipline: none of the sensitive words from
	// the message may have leaked into the wire payload.
	for _, leak := range []string{"/mnt/pool", "tax_records", "机票扫描件"} {
		if strings.Contains(string(ev.Data), leak) {
			t.Fatalf("hint payload %q leaked sensitive vocabulary %q", ev.Data, leak)
		}
	}
	b.assertQuiet() // exactly one hint per observable change
}

// TestEnqueueReplayPublishesNothing: an idempotent replay is the same fact
// arriving twice — it re-attaches to the existing row with zero new side
// effects, so no hint goes out (a hint would claim a change that did not
// happen).
func TestEnqueueReplayPublishesNothing(t *testing.T) {
	b := newBusFx(t)
	b.publish("alert-1", alertMessage())
	b.nextHint() // the create hint

	res, err := b.svc.Enqueue(context.Background(), "alert-1", alertMessage())
	if err != nil {
		t.Fatalf("replay enqueue: %v", err)
	}
	if res.Created || res.Merged || res.Superseded != 0 {
		t.Fatalf("replay result = %+v, want zero new side effects", res)
	}
	if len(res.UIDs) != 1 {
		t.Fatalf("replay must re-attach to the original row, got %+v", res)
	}
	b.assertQuiet()
}

// TestEnqueueMergeAndRecoveryPublishHints: a merged occurrence (record
// content changed: occurrences+1) and a recovery superseding pending alerts
// (record state changed) are both observable changes — each lands as a
// committed fact and publishes exactly one hint.
func TestEnqueueMergeAndRecoveryPublishHints(t *testing.T) {
	b := newBusFx(t)
	first := alertMessage()
	first.IncidentKey = "inc-1"
	b.publish("alert-1", first)
	b.nextHint()

	// 合并窗按注入时钟裁决:同刻到达不走合并(ShouldAlert 的时钟回拨
	// 分支),窗内前移 1 分钟才是合并语义(merge_test.go 同款姿势)。
	b.clock.Advance(time.Minute)
	merged := alertMessage()
	merged.IncidentKey = "inc-1"
	res := b.publish("alert-2", merged)
	if !res.Merged {
		t.Fatalf("second in-window alert = %+v, want Merged", res)
	}
	ev := b.nextHint()
	if ev.Name != EventRecordChanged {
		t.Fatalf("merge hint name = %q, want %q", ev.Name, EventRecordChanged)
	}
	assertEmptyObjectHint(t, ev)

	rec := alertMessage()
	rec.Kind = KindRecovery
	rec.IncidentKey = "inc-1"
	rec.Title = "disk degraded: resolved"
	res = b.publish("recovery-1", rec)
	if res.Superseded != 1 {
		t.Fatalf("recovery result = %+v, want one superseded pending alert", res)
	}
	assertEmptyObjectHint(t, b.nextHint())
	b.assertQuiet()
}

// TestEnqueueNoRuleNoHint: an unmatched message is typed-refused before any
// row lands — no fact, no hint (the hint is the record's companion, never
// an independent fact).
func TestEnqueueNoRuleNoHint(t *testing.T) {
	b := newBusFx(t)
	_, err := b.svc.Enqueue(context.Background(), "info-1", Message{
		Title:    "unsubscribed severity",
		Severity: SeverityInfo,
		Kind:     KindAlert,
	})
	if err == nil {
		t.Fatal("enqueue without a matching rule must be typed-refused")
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeNotFound {
		t.Fatalf("error = %v, want typed NOT_FOUND", err)
	}
	b.assertQuiet()
}

// TestNilBusHonestAbsence: no bus injected (zero-value Config.Bus, the
// pre-existing assembly shape) = honest absence — records land exactly as
// before, no hints, no panic. The write path never depends on the hint face.
func TestNilBusHonestAbsence(t *testing.T) {
	t.Helper()
	db := openControlDB(t)
	clock := newFakeClock()
	nb := &fakeNotifier{}
	svc := New(Config{
		DB:        db,
		Clock:     clock.Now,
		Notifiers: map[string]Notifier{"mem": nb},
	})
	f := &fx{t: t, db: db, clock: clock, nb: nb, svc: svc}
	f.addRule(Rule{
		Name:      "ops",
		Recipient: "usr-admin",
		Selector:  Selector{Severities: []string{string(SeverityWarning)}},
		Channel:   "mem",
	})
	res, err := svc.Enqueue(context.Background(), "alert-1", alertMessage())
	if err != nil {
		t.Fatalf("enqueue with nil bus: %v", err)
	}
	if !res.Created {
		t.Fatalf("enqueue result = %+v, want a created record", res)
	}
	if got := f.rowCount(); got != 1 {
		t.Fatalf("notification rows = %d, want 1 (the fact source stands alone)", got)
	}
}

// TestMarkReadPublishesNothing documents the deliberate scope boundary of
// the hint face (naslo-r7kf): only arrival-side record changes hint. Read
// accounting and redelivery are follow-up tickets; if they ever hint, this
// pin is what must be consciously updated.
func TestMarkReadPublishesNothing(t *testing.T) {
	b := newBusFx(t)
	res := b.publish("alert-1", alertMessage())
	b.nextHint()
	if err := b.svc.MarkRead(context.Background(), res.UIDs[0], fxSelfRecipient, b.clock.Now()); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	b.assertQuiet()
}
