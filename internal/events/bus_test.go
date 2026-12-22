package events

// Bus-level acceptance tests: exactly-once ordered delivery under
// concurrent publish pressure, slow watcher never pins history, and the
// seamless List→Watch seam. Plus the targeted resync/refusal semantics.

import (
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

const (
	topicA Topic = "test.a"
	topicB Topic = "test.b"
)

// recv reads n deliveries from sub, failing the test if any single read
// exceeds d (guards against a lost wakeup turning the test into a hang).
func recv(t *testing.T, sub *Subscription, n int, d time.Duration) []Delivery {
	t.Helper()
	out := make([]Delivery, 0, n)
	for len(out) < n {
		select {
		case del, ok := <-sub.Deliveries():
			if !ok {
				t.Fatalf("subscription ended after %d/%d deliveries", len(out), n)
			}
			out = append(out, del)
		case <-time.After(d):
			t.Fatalf("timed out after %d/%d deliveries", len(out), n)
		}
	}
	return out
}

// tryRecv reports whether another delivery is immediately available.
func tryRecv(sub *Subscription) (Delivery, bool) {
	select {
	case del, ok := <-sub.Deliveries():
		return del, ok
	default:
		return Delivery{}, false
	}
}

// TestConcurrentPublishExactlyOnceOrdered is the exactly-once acceptance
// test: heavy concurrent publishing, every subscriber sees a strictly
// seq-ordered, gapless, duplicate-free stream.
func TestConcurrentPublishExactlyOnceOrdered(t *testing.T) {
	b := NewBus(BusOptions{})
	// The queue bound must cover the whole storm: nobody drains while the
	// publishers run, and a poisoned queue is the slow-watcher path (tested
	// on its own in TestSlowWatcherDoesNotPinHistory), not this test.
	all := mustSubscribe(t, b, SubOptions{Buffer: 4096})
	onlyB := mustSubscribe(t, b, SubOptions{Topics: []Topic{topicB}, Buffer: 4096})

	const (
		publishers = 8
		perPub     = 250
	)
	var wg sync.WaitGroup
	for p := 0; p < publishers; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perPub; i++ {
				topic := topicA
				if i%2 == 1 {
					topic = topicB
				}
				b.Publish(topic, "changed", nil)
			}
		}()
	}
	wg.Wait() // Publish fans out synchronously: everything is queued by now

	total := publishers * perPub
	got := recv(t, all, total, 10*time.Second)
	if len(got) != total {
		t.Fatalf("deliveries = %d, want %d", len(got), total)
	}
	// The filtered subscriber's expected stream is derived from the
	// complete ordered stream — the exact global tB order.
	var bWant []Delivery
	for _, del := range got {
		if del.Event.Topic == topicB {
			bWant = append(bWant, del)
		}
	}
	for i, del := range got {
		if del.Kind != DeliveryEvent {
			t.Fatalf("delivery %d: kind = %v, want DeliveryEvent", i, del.Kind)
		}
		if want := uint64(i + 1); del.Event.Seq != want {
			t.Fatalf("delivery %d: seq = %d, want %d (order/gap/dup violation)", i, del.Event.Seq, want)
		}
	}
	if del, ok := tryRecv(all); ok {
		t.Fatalf("unexpected extra delivery seq %d", del.Event.Seq)
	}

	bGot := recv(t, onlyB, len(bWant), 10*time.Second)
	for i, del := range bGot {
		if del.Event.Topic != topicB {
			t.Fatalf("filtered delivery %d: topic = %s", i, del.Event.Topic)
		}
		if del.Event.Seq != bWant[i].Event.Seq {
			t.Fatalf("filtered delivery %d: seq = %d, want %d (order violation)", i, del.Event.Seq, bWant[i].Event.Seq)
		}
	}
	if n := b.subscriberCount(); n != 2 {
		t.Fatalf("SubscriberCount = %d, want 2", n)
	}
}

// TestSlowWatcherDoesNotPinHistory is the slow-watcher acceptance test:
// nobody consumes, publishing keeps succeeding, the window keeps rolling,
// and the slow subscriber is finally cut with a buffer_overflow RESYNC.
func TestSlowWatcherDoesNotPinHistory(t *testing.T) {
	const history = 16
	b := NewBus(BusOptions{History: history})
	slow := mustSubscribe(t, b, SubOptions{Buffer: 4})

	const published = 100
	for i := 0; i < published; i++ {
		if ev := b.Publish(topicA, "changed", nil); ev.Seq != uint64(i+1) {
			t.Fatalf("publish %d: seq = %d, want %d (publisher was blocked or dropped)", i, ev.Seq, i+1)
		}
	}
	if head := b.head(); head != published {
		t.Fatalf("head = %d, want %d", head, published)
	}
	// The window rolled exactly to its bound; nothing pinned it.
	if floor := b.floor(); floor != published-history+1 {
		t.Fatalf("floor = %d, want %d", floor, published-history+1)
	}

	// The slow subscriber got a prefix of live events, then exactly one
	// terminal RESYNC, then closure — and it is gone from the registry.
	var last uint64
	seenResync := false
	for del := range slow.Deliveries() {
		if seenResync {
			t.Fatal("deliveries continued after the terminal resync")
		}
		if del.Kind == DeliveryResync {
			seenResync = true
			if del.Reason != ResyncBufferOverflow {
				t.Fatalf("resync reason = %s, want %s", del.Reason, ResyncBufferOverflow)
			}
			if del.LastSeq != last {
				t.Fatalf("resync LastSeq = %d, want %d", del.LastSeq, last)
			}
			continue
		}
		if del.Event.Seq <= last {
			t.Fatalf("delivery seq %d after %d (order violation)", del.Event.Seq, last)
		}
		last = del.Event.Seq
	}
	if !seenResync {
		t.Fatal("slow subscriber was never marked RESYNC")
	}
	if last > 5 {
		t.Fatalf("slow subscriber buffered %d events, want at most the queue bound", last)
	}
	if n := b.subscriberCount(); n != 0 {
		t.Fatalf("SubscriberCount = %d, want 0 (poisoned subscription was not removed)", n)
	}
	// The bus is still fully alive.
	if ev := b.Publish(topicA, "changed", nil); ev.Seq != published+1 {
		t.Fatalf("post-resync publish seq = %d, want %d", ev.Seq, published+1)
	}
}

// TestListWatchSeamless is the List→Watch acceptance test: anchor on the
// head, subscribe while publishers are running, and every event past the
// anchor arrives exactly once, in order — replay and live hand over
// without a gap or a duplicate.
func TestListWatchSeamless(t *testing.T) {
	b := NewBus(BusOptions{History: 1024})

	// One warmup publish so the anchor is a real cursor. On a fresh bus the
	// head is 0, and ResumeAfter 0 is SubOptions' "no cursor" sentinel: a
	// fresh subscription is live-only, positioned at the head at subscribe
	// time (pinned in TestResumeReplayFromWindow). Anchoring at 0 therefore
	// never engages the replay half of the seam, and every publish that won
	// the race before the mid-storm subscribe was silently skipped — recv
	// then waited 10s for deliveries that had already been dropped
	// (naslo-qua 2026-10-07: "timed out after N/400" exactly when subscribe
	// landed after N skipped publishes; full-tree load only shifted the
	// interleaving, the bus never starved). With anchor ≥ 1 the subscribe
	// replays (anchor, k] from the window and hands over to live — the
	// handover this test exists to pin.
	b.Publish(topicA, "warmup", nil)

	const (
		publishers = 4
		perPub     = 100
	)
	anchor := b.head() // "List" read (== 1)

	var wg sync.WaitGroup
	for p := 0; p < publishers; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perPub; i++ {
				b.Publish(topicA, "changed", nil)
			}
		}()
	}
	// Subscribe at an arbitrary interleaving point of the publish storm.
	// The queue bound covers the full storm: nobody drains until the
	// publishers are done (the seam, not backpressure, is under test).
	sub := mustSubscribe(t, b, SubOptions{ResumeAfter: anchor, Buffer: 1024})
	wg.Wait() // fan-out is synchronous: all events are queued by now

	head := b.head()
	want := int(head - anchor)
	got := recv(t, sub, want, 10*time.Second)
	for i, del := range got {
		if del.Kind != DeliveryEvent {
			t.Fatalf("delivery %d: kind = %v, want DeliveryEvent", i, del.Kind)
		}
		if want := anchor + uint64(i) + 1; del.Event.Seq != want {
			t.Fatalf("delivery %d: seq = %d, want %d (seam gap or duplicate)", i, del.Event.Seq, want)
		}
	}
	if del, ok := tryRecv(sub); ok {
		t.Fatalf("unexpected extra delivery seq %d", del.Event.Seq)
	}
}

// TestResumeReplayFromWindow covers the Last-Event-ID contract at the bus
// level: the window replays (cursor, head], then hands over to live.
func TestResumeReplayFromWindow(t *testing.T) {
	b := NewBus(BusOptions{})
	for i := 0; i < 20; i++ {
		b.Publish(topicA, "changed", nil)
	}
	sub := mustSubscribe(t, b, SubOptions{ResumeAfter: 5})

	got := recv(t, sub, 15, 5*time.Second)
	for i, del := range got {
		if want := uint64(6 + i); del.Event.Seq != want {
			t.Fatalf("replay %d: seq = %d, want %d", i, del.Event.Seq, want)
		}
	}
	if pos := sub.Position(); pos != 5 {
		t.Fatalf("Position = %d, want 5", pos)
	}
	if ev := b.Publish(topicA, "changed", nil); ev.Seq != 21 {
		t.Fatalf("live publish seq = %d, want 21", ev.Seq)
	}
	if del := recv(t, sub, 1, 5*time.Second)[0]; del.Event.Seq != 21 {
		t.Fatalf("live delivery seq = %d, want 21", del.Event.Seq)
	}
	// A fresh (no-cursor) subscription starts live at the head.
	fresh := mustSubscribe(t, b, SubOptions{})
	if pos := fresh.Position(); pos != 21 {
		t.Fatalf("fresh Position = %d, want 21", pos)
	}
	if del, ok := tryRecv(fresh); ok {
		t.Fatalf("fresh subscription replayed seq %d, want live-only", del.Event.Seq)
	}
}

// TestResumeFullWindowReplayKeepsLiveMargin pins naslo-arvz3: a resume
// whose replay pulse equals the configured buffer (a full-window catch-up)
// must keep the same live-event margin as a fresh subscriber — the very
// next matching publish is delivered, not folded into an immediate
// ResyncBufferOverflow while the consumer is still draining the replay.
func TestResumeFullWindowReplayKeepsLiveMargin(t *testing.T) {
	// History=DefaultBuffer:replay 恰好等于 Buffer 全额(满窗追赶的
	// 最坏形状)。修前 qcap=max(buf,replay) 使活事件余量为 0。
	b := NewBus(BusOptions{History: DefaultBuffer})
	for i := 0; i < DefaultBuffer+8; i++ {
		b.Publish(topicA, "changed", nil)
	}
	// 游标 8(非 0:0 是无游标纯活订阅):回放 seq 9..72 = 64 条全窗。
	sub := mustSubscribe(t, b, SubOptions{ResumeAfter: 8})
	// 回放脉冲 = Buffer 全额,尚未消费。
	if got := len(sub.Deliveries()); got != DefaultBuffer {
		t.Fatalf("replay pulse = %d, want the full %d-event window", got, DefaultBuffer)
	}
	// 回放未消费(仍满队):下一条匹配活事件必须入队而非断流——消费端
	// 依次排空 8 条回放后,第 9 条就是这条活事件(修前:它在发布瞬间
	// 撞上 len(ch)>=dataCap,被折成 ResyncBufferOverflow 断流)。
	ev := b.Publish(topicA, "changed", nil)
	var last Delivery
	for i := 0; i < DefaultBuffer+1; i++ {
		del, ok := tryRecv(sub)
		if !ok {
			t.Fatalf("delivery %d missing after a full-window replay + one live event", i)
		}
		if del.Kind == DeliveryResync {
			t.Fatalf("delivery %d folded into resync: %+v", i, del)
		}
		last = del
	}
	if last.Event.Seq != ev.Seq {
		t.Fatalf("delivered seq = %d, want live %d", last.Event.Seq, ev.Seq)
	}
	// 真慢消费者仍断流:回放已排空,界 = 订阅时钉下的 dataCap(回放
	// 脉冲 + Buffer = 2×DefaultBuffer):第 2×DefaultBuffer+1 条未消费
	// 发布撞界,ResyncBufferOverflow。
	for i := 0; i < 2*DefaultBuffer+1; i++ {
		b.Publish(topicA, "changed", nil)
	}
	var sawResync bool
	for {
		del, ok := tryRecv(sub)
		if !ok {
			break
		}
		if del.Kind == DeliveryResync {
			sawResync = true
		}
	}
	if !sawResync {
		t.Fatal("a genuinely slow consumer must still be disconnected with ResyncBufferOverflow")
	}
}

// TestResumeCursorRefusals pins the honest-resync boundary. The window
// holds 13..20 after 20 publishes with history 8: a cursor below the floor
// (11: needs 12, which is reclaimed) or above the head (100: a cursor from
// a dead process) is a typed refusal; the exact boundary value 12 (needs
// 13 == floor) is honored.
func TestResumeCursorRefusals(t *testing.T) {
	const history = 8
	b := NewBus(BusOptions{History: history})
	for i := 0; i < 20; i++ {
		b.Publish(topicA, "changed", nil)
	}
	if floor := b.floor(); floor != 13 {
		t.Fatalf("floor = %d, want 13", floor)
	}
	for _, cursor := range []uint64{11, 100} {
		_, err := b.Subscribe(SubOptions{ResumeAfter: cursor})
		if !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("ResumeAfter %d: err = %v, want OBSERVATION_STALE", cursor, err)
		}
	}
	sub, err := b.Subscribe(SubOptions{ResumeAfter: 12})
	if err != nil {
		t.Fatalf("ResumeAfter 12 refused: %v", err)
	}
	got := recv(t, sub, 8, 5*time.Second)
	if got[0].Event.Seq != 13 || got[len(got)-1].Event.Seq != 20 {
		t.Fatalf("boundary replay = %d..%d, want 13..20", got[0].Event.Seq, got[len(got)-1].Event.Seq)
	}
}

// TestFilterPanicPoisonsOnlyItsSubscriber: a panicking filter never
// reaches the publisher or other subscribers — its own subscription is
// terminated with an explicit RESYNC, never a silent biased stream.
func TestFilterPanicPoisonsOnlyItsSubscriber(t *testing.T) {
	b := NewBus(BusOptions{})
	boom := mustSubscribe(t, b, SubOptions{Filter: func(Event) bool { panic("filter boom") }})
	healthy := mustSubscribe(t, b, SubOptions{})

	b.Publish(topicA, "changed", nil) // must not panic the caller

	del := recv(t, boom, 1, 5*time.Second)[0]
	if del.Kind != DeliveryResync || del.Reason != ResyncFilterPanic {
		t.Fatalf("delivery = %+v, want resync %s", del, ResyncFilterPanic)
	}
	if _, ok := <-boom.Deliveries(); ok {
		t.Fatal("poisoned subscription channel is not closed")
	}
	got := recv(t, healthy, 1, 5*time.Second)[0]
	if got.Kind != DeliveryEvent || got.Event.Seq != 1 {
		t.Fatalf("healthy subscriber got %+v, want event seq 1", got)
	}
	b.Publish(topicA, "changed", nil)
	if got := recv(t, healthy, 1, 5*time.Second)[0]; got.Event.Seq != 2 {
		t.Fatalf("healthy subscriber got seq %d, want 2", got.Event.Seq)
	}
	if n := b.subscriberCount(); n != 1 {
		t.Fatalf("SubscriberCount = %d, want 1", n)
	}

	// Same containment when the panic happens during resume replay.
	resumeBoom, err := b.Subscribe(SubOptions{ResumeAfter: 1, Filter: func(Event) bool { panic("replay boom") }})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if del := recv(t, resumeBoom, 1, 5*time.Second)[0]; del.Kind != DeliveryResync || del.Reason != ResyncFilterPanic {
		t.Fatalf("replay delivery = %+v, want resync %s", del, ResyncFilterPanic)
	}
}

// TestTopicFilter covers the filtered-subscription delivery set exactly.
func TestTopicFilter(t *testing.T) {
	b := NewBus(BusOptions{})
	sub := mustSubscribe(t, b, SubOptions{Topics: []Topic{topicB, Topic("test.c")}})
	b.Publish(topicA, "changed", nil)
	b.Publish(topicB, "changed", nil)
	b.Publish(topicA, "changed", nil)
	b.Publish(Topic("test.c"), "changed", nil)

	got := recv(t, sub, 2, 5*time.Second)
	if got[0].Event.Topic != topicB || got[1].Event.Topic != Topic("test.c") {
		t.Fatalf("filtered delivery topics = %s,%s", got[0].Event.Topic, got[1].Event.Topic)
	}
	if del, ok := tryRecv(sub); ok {
		t.Fatalf("filtered subscription received topic %s", del.Event.Topic)
	}
}

// TestCloseSessionClosesItsStreams: CloseSession ends exactly the
// subscriptions carrying the session id.
func TestCloseSessionClosesItsStreams(t *testing.T) {
	b := NewBus(BusOptions{})
	s1a := mustSubscribe(t, b, SubOptions{SessionID: "s1"})
	s1b := mustSubscribe(t, b, SubOptions{SessionID: "s1"})
	s2 := mustSubscribe(t, b, SubOptions{SessionID: "s2"})

	if n := b.CloseSession("s1"); n != 2 {
		t.Fatalf("CloseSession(s1) = %d, want 2", n)
	}
	// 2026-10-06 契约修正:CloseSession 走 poisonLocked——每条被拆流的
	// 订阅先收到终止 DeliveryResync(Reason=session revoked),通道随后
	// 关闭(Deliveries 注:关闭前必有终止 resync)。
	for name, sub := range map[string]*Subscription{"s1a": s1a, "s1b": s1b} {
		del, ok := <-sub.Deliveries()
		if !ok {
			t.Fatalf("%s closed without the terminal resync delivery", name)
		}
		if del.Kind != DeliveryResync || del.Reason != "session revoked" {
			t.Fatalf("%s terminal delivery = %+v, want resync(session revoked)", name, del)
		}
		if _, ok := <-sub.Deliveries(); ok {
			t.Fatalf("%s still delivers after the terminal resync", name)
		}
	}
	if n := b.CloseSession("s1"); n != 0 {
		t.Fatalf("second CloseSession(s1) = %d, want 0 (idempotent)", n)
	}
	b.Publish(topicA, "changed", nil)
	if del := recv(t, s2, 1, 5*time.Second)[0]; del.Event.Seq != 1 {
		t.Fatalf("untouched session got %+v", del)
	}
	if n := b.subscriberCount(); n != 1 {
		t.Fatalf("SubscriberCount = %d, want 1", n)
	}
}

// TestClosePrincipalStreamsClosesItsStreams: ClosePrincipalStreams ends
// exactly the subscriptions of the principal — every one of their sessions
// at once(OnRevoke 空 tokenHash 契约,sessions.go:695-698)— and never the
// untagged ones; the empty principal is never a wildcard(恒 0),and
// CloseSession keeps its session-scoped semantics on dual-tagged
// subscriptions(两维度互不越界)。
func TestClosePrincipalStreamsClosesItsStreams(t *testing.T) {
	b := NewBus(BusOptions{})
	p1s1 := mustSubscribe(t, b, SubOptions{PrincipalID: "p1", SessionID: "s1"})
	p1s2 := mustSubscribe(t, b, SubOptions{PrincipalID: "p1", SessionID: "s2"})
	p2 := mustSubscribe(t, b, SubOptions{PrincipalID: "p2"})
	untagged := mustSubscribe(t, b, SubOptions{})

	// 空主体恒 0:未打标订阅不属于任何主体,"空"绝不是全关闭。
	if n := b.ClosePrincipalStreams(""); n != 0 {
		t.Fatalf(`ClosePrincipalStreams("") = %d, want 0`, n)
	}
	if n := b.subscriberCount(); n != 4 {
		t.Fatalf("SubscriberCount after the empty-principal close = %d, want 4", n)
	}

	if n := b.ClosePrincipalStreams("p1"); n != 2 {
		t.Fatalf("ClosePrincipalStreams(p1) = %d, want 2 (both sessions)", n)
	}
	// 与 CloseSession 同款 poisonLocked 契约:先终止 resync(reason
	// "principal revoked")再关通道。
	for name, sub := range map[string]*Subscription{"p1s1": p1s1, "p1s2": p1s2} {
		del, ok := <-sub.Deliveries()
		if !ok {
			t.Fatalf("%s closed without the terminal resync delivery", name)
		}
		if del.Kind != DeliveryResync || del.Reason != "principal revoked" {
			t.Fatalf("%s terminal delivery = %+v, want resync(principal revoked)", name, del)
		}
		if _, ok := <-sub.Deliveries(); ok {
			t.Fatalf("%s still delivers after the terminal resync", name)
		}
	}
	if n := b.ClosePrincipalStreams("p1"); n != 0 {
		t.Fatalf("second ClosePrincipalStreams(p1) = %d, want 0 (idempotent)", n)
	}

	// 其他主体与未打标订阅继续投递,互不波及。
	b.Publish(topicA, "changed", nil)
	if del := recv(t, p2, 1, 5*time.Second)[0]; del.Kind != DeliveryEvent || del.Event.Seq != 1 {
		t.Fatalf("other principal's stream got %+v", del)
	}
	if del := recv(t, untagged, 1, 5*time.Second)[0]; del.Kind != DeliveryEvent || del.Event.Seq != 1 {
		t.Fatalf("untagged stream got %+v", del)
	}
	if n := b.subscriberCount(); n != 2 {
		t.Fatalf("SubscriberCount = %d, want 2", n)
	}

	// 会话维度不回归:双重标(主体+会话)的订阅仍能被 CloseSession 单独
	// 拆掉,且终止投递仍是会话语义("session revoked"),主体关闭波及不
	// 到别人的会话拆流语义。
	p2s3 := mustSubscribe(t, b, SubOptions{PrincipalID: "p2", SessionID: "s3"})
	if n := b.CloseSession("s3"); n != 1 {
		t.Fatalf("CloseSession(s3) = %d, want 1", n)
	}
	if del, ok := <-p2s3.Deliveries(); !ok || del.Kind != DeliveryResync || del.Reason != "session revoked" {
		t.Fatalf("dual-tagged sub terminal delivery = %+v ok=%v, want resync(session revoked)", del, ok)
	}
	if n := b.subscriberCount(); n != 2 {
		t.Fatalf("SubscriberCount after CloseSession(s3) = %d, want 2", n)
	}
}

// TestCloseAndLifecycle pins shutdown semantics: subscribers end, later
// subscribes end immediately, Publish stays safe.
func TestCloseAndLifecycle(t *testing.T) {
	b := NewBus(BusOptions{})
	sub := mustSubscribe(t, b, SubOptions{})
	b.Close()
	if _, ok := <-sub.Deliveries(); ok {
		t.Fatal("subscription still delivers after Bus.Close")
	}
	afterClose := mustSubscribe(t, b, SubOptions{})
	// 契约(Deliveries 文档):关闭前必有终态 Resync——关闭窗口内的订阅
	// 不得裸关(naslo-c0vev:修前回放后裸关,消费者会把中途断流误读为
	// 静默丢事件而非「重读状态」信号)。
	d, ok := <-afterClose.Deliveries()
	if !ok || d.Kind != DeliveryResync || d.Reason != ResyncBusClosed {
		t.Fatalf("subscribe after close = (%+v, %v), want the terminal bus_closed resync frame", d, ok)
	}
	if _, ok := <-afterClose.Deliveries(); ok {
		t.Fatal("channel must close after the terminal resync frame")
	}
	ev := b.Publish(topicA, "changed", nil)
	if ev.Seq != 1 {
		t.Fatalf("publish after close seq = %d, want 1", ev.Seq)
	}
	// Subscriber-initiated Close is idempotent and removes the sub.
	b2 := NewBus(BusOptions{})
	s := mustSubscribe(t, b2, SubOptions{})
	s.Close()
	s.Close()
	if n := b2.subscriberCount(); n != 0 {
		t.Fatalf("SubscriberCount = %d, want 0", n)
	}
	b2.Publish(topicA, "changed", nil) // must not panic (no send on closed)
}

// TestConcurrentMixedChurn is a race-detector stress: publishes,
// subscribes, closes, session closes and getters all at once; per-sub
// delivery must survive every interleaving.
//
// Determinism (naslo-8fft1): the soak ends on MECHANISM evidence, not a
// wall-clock window — every Publish bumps the bus head sequence, so the
// barrier waits until head() has advanced past the full publish budget
// (progress lower bound: a Publish that silently drops events can never
// cross it), and the churn leg signals its own completion before the
// subscribers are released, so the churn interleaves with live streams in
// every run instead of only when 300ms of luck allows.
func TestConcurrentMixedChurn(t *testing.T) {
	const publishers, perPublisher = 4, 500
	totalPublishes := uint64(publishers * perPublisher)
	b := NewBus(BusOptions{History: 64})

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for p := 0; p < publishers; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perPublisher; i++ {
				b.Publish(topicA, "changed", nil)
			}
		}()
	}
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sub, err := b.Subscribe(SubOptions{SessionID: "churn", Buffer: 8})
			if err != nil {
				t.Errorf("subscribe: %v", err)
				return
			}
			defer sub.Close()
			for {
				select {
				case <-stop:
					return
				case del, ok := <-sub.Deliveries():
					if !ok {
						return
					}
					if del.Kind == DeliveryEvent && del.Event.Name != "changed" {
						t.Errorf("unexpected event name %q", del.Event.Name)
					}
				}
			}
		}()
	}
	churnDone := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(churnDone)
		for i := 0; i < 50; i++ {
			b.head()
			b.floor()
			b.subscriberCount()
			b.CloseSession("churn")
			time.Sleep(time.Millisecond)
		}
	}()

	// 主线程进度下限断言:全部 Publish 落账(每次 Publish 必推进 Head)。
	// 静默丢事件/丢账的回归在这里红,不再靠浸润窗的零断言假绿。
	deadline := time.Now().Add(5 * time.Second)
	for b.head() < totalPublishes {
		if time.Now().After(deadline) {
			t.Fatalf("bus head = %d after the churn, want >= %d (publishes were dropped or never recorded)", b.head(), totalPublishes)
		}
		time.Sleep(time.Millisecond)
	}
	// churn 腿全部走完(它自己的完成事件),订阅者随后才放行——交错
	// 覆盖靠完成证据,不靠固定浸润时长。
	select {
	case <-churnDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the churn leg (closes/getters) did not finish within its bounded budget")
	}
	close(stop)
	wg.Wait()
	if head := b.head(); head < totalPublishes {
		t.Fatalf("bus head settled at %d, want >= %d", head, totalPublishes)
	}
}

func mustSubscribe(t *testing.T, b *Bus, opts SubOptions) *Subscription {
	t.Helper()
	sub, err := b.Subscribe(opts)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	t.Cleanup(sub.Close)
	return sub
}

// TestBusAdmissionPrepRunsOutsideMutex pins the structural contract
// (naslo-gu7l): the admission-prep hook runs BEFORE Publish takes the bus
// mutex — a parked hook delays its own publish only, never another publish.
func TestBusAdmissionPrepRunsOutsideMutex(t *testing.T) {
	b := NewBus(BusOptions{})
	// 钩子只对「有在订主体」的发布求值(无人可投递就无需证据)。
	mustSubscribe(t, b, SubOptions{PrincipalID: "p1"})
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	b.SetAdmissionPrep(func(ev Event, principals []string) Admission {
		if ev.Topic == topicA {
			close(entered)
			<-release
		}
		return Admission{}
	})

	go func() { b.Publish(topicA, "slow", nil) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the admission-prep hook never ran")
	}

	done := make(chan struct{})
	go func() {
		b.Publish(topicB, "fast", nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a parked admission-prep hook stalled another publish — the hook must run outside the bus mutex")
	}
}

// TestBusAdmissionPrepPoisonTerminatesPrincipal pins the poison leg and the
// hook's input contract: principals are the DISTINCT tags among live
// subscriptions whose topic selection admits the event, and Poison terminates
// exactly those subscriptions (before the fan-out: they miss the event, get
// the terminal resync, while everyone else receives it).
func TestBusAdmissionPrepPoisonTerminatesPrincipal(t *testing.T) {
	b := NewBus(BusOptions{})
	var seen []string
	b.SetAdmissionPrep(func(ev Event, principals []string) Admission {
		if ev.Topic != topicA {
			return Admission{}
		}
		seen = append(seen, principals...)
		return Admission{Poison: map[string]string{"p-broken": "gate broken"}}
	})

	okSub := mustSubscribe(t, b, SubOptions{PrincipalID: "p-ok"})
	okSub2 := mustSubscribe(t, b, SubOptions{PrincipalID: "p-ok"}) // same principal, second stream
	broken := mustSubscribe(t, b, SubOptions{PrincipalID: "p-broken"})
	otherTopic := mustSubscribe(t, b, SubOptions{PrincipalID: "p-broken", Topics: []Topic{topicB}})

	ev := b.Publish(topicA, "changed", nil)

	if len(seen) != 2 { // p-ok 去重 + p-broken(topicB-only 订阅不在输入里)
		t.Fatalf("hook principals = %v, want the distinct topic-admitted tags [p-ok p-broken]", seen)
	}

	// 被毒杀主体的 topicA 订阅:terminal resync 且错过本条事件。
	d := <-broken.Deliveries()
	if d.Kind != DeliveryResync || d.Reason != "gate broken" {
		t.Fatalf("poisoned delivery = %+v, want terminal resync (gate broken)", d)
	}
	if _, open := <-broken.Deliveries(); open {
		t.Fatal("poisoned subscription delivered after its terminal resync")
	}
	// 同主体不消费该 topic 的订阅不受牵连:后续 topicB 发布照常到达。
	ev2 := b.Publish(topicB, "other", nil)
	if d := <-otherTopic.Deliveries(); d.Kind != DeliveryEvent || d.Event.Seq != ev2.Seq {
		t.Fatalf("topicB-only subscription was poisoned by a topicA gate: %+v", d)
	}
	// 其他主体照常收到本条事件。
	for _, sub := range []*Subscription{okSub, okSub2} {
		d := <-sub.Deliveries()
		if d.Kind != DeliveryEvent || d.Event.Seq != ev.Seq {
			t.Fatalf("surviving subscription delivery = %+v, want event seq %d", d, ev.Seq)
		}
	}
}
