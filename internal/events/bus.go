package events

// The in-process publish/subscribe core. One mutex guards seq assignment,
// the bounded history window and the subscription registry; delivery is a
// bounded buffered channel per subscriber fed by NON-BLOCKING sends under
// that mutex. Consequences, by construction:
//
//   - Per-subscriber delivery order == global publish order (publishes
//     serialize on the mutex; each publish finishes its fan-out before the
//     next assigns a seq) — exactly-once, strictly ordered, no gaps.
//   - A slow consumer can never pin the publisher: sends never block; a
//     full queue poisons that one subscriber (terminal RESYNC, disconnect).
//   - The List→Watch seam is atomic: Subscribe takes the same mutex, so
//     "read the head, then subscribe" loses nothing and duplicates nothing
//     — the resume replay is materialized from the window under the lock
//     that also assigns seqs.
//   - No goroutines live here: the fan-out is synchronous inside Publish,
//     so by the time Publish returns the event is already queued for every
//     live subscriber (tests rely on this; shutdown has nothing to leak).
//   - Evidence evaluation happens OUTSIDE the mutex: before the critical
//     section Publish hands the candidate event and the live principal tags
//     to the (optional) AdmissionPrep hook, so gates that need I/O evaluate
//     there — a blocking read delays its own publish, never the bus. Inside
//     the critical section only cheap snapshot lookups remain (naslo-gu7l:
//     a DB-read filter under this mutex once stalled every publish, and
//     with them the operation claim loop's dispatch publishes).
//
// The window is the only "history": bounded, in-memory, gone on restart.
// A resume cursor below the window floor (or above the head — the classic
// mark of a process restart) is refused with a typed error instead of being
// silently ignored: the client must re-read its authorized state (RESYNC),
// never receive a gap it cannot see. See docs/architecture.md §9.

import (
	"log"
	"strconv"
	"sync"

	"naslo/internal/errs"
)

// Topic names one event channel. Consumers declare their own constants
// (e.g. the operation framework: const TopicOperation Topic = "operation");
// there is deliberately no central registry — events are wire-shaped
// change hints, the type boundary lives in the domain services, not here.
type Topic string

// Filter is a subscription predicate. It runs inside Publish and inside
// Subscribe's resume replay under the bus mutex, so it must be cheap and
// side-effect free; a panicking filter never reaches the publisher — it
// poisons only its own subscription (see safeFilter). A nil Filter admits
// every event. Gates that need I/O must not read it here: evaluate the
// evidence in an AdmissionPrep hook (publish path) or before Subscribe
// (the SSE hub's prepare seam) and let the filter consult the snapshot.
type Filter func(Event) bool

// Event is one published state-change hint.
type Event struct {
	// Seq is the process-lifetime monotonic sequence assigned by the bus.
	// Sequences are dense (every publish takes exactly the next value).
	Seq uint64
	// Topic selects the channel; the SSE hub filters on it.
	Topic Topic
	// Name is the SSE event name ("" delivers as the default "message"
	// event). Publishers must use constants without newlines.
	Name string
	// Data is the pre-encoded single-line JSON payload. The window and
	// every subscriber share this slice — publishers must not mutate it
	// after Publish returns (no defensive copy on the hot path).
	Data []byte
}

// Terminal resync reasons carried by Delivery.Reason and the SSE resync
// frame. Clients answer any of them by re-reading their authorized state
// and resubscribing (architecture.md §9: no replay is promised).
const (
	// ResyncBufferOverflow: the subscriber's bounded queue filled up — the
	// client is too slow; it was disconnected to never pin history.
	ResyncBufferOverflow = "buffer_overflow"
	// ResyncFilterPanic: the subscription's filter panicked; the
	// subscription is closed rather than silently delivering a biased
	// event stream (诚实降级: a silent gap is a lie).
	ResyncFilterPanic = "filter_panic"
	// ResyncBusClosed: the bus itself closed (shutdown window) while the
	// subscription was being built — possibly after replay frames were
	// already queued; the terminal frame keeps the closure contract
	// uniform (a bare close mid-replay would read as a silent drop).
	ResyncBusClosed = "bus_closed"
)

// DeliveryKind distinguishes regular deliveries from the terminal RESYNC
// notice that always precedes channel closure.
type DeliveryKind uint8

const (
	// DeliveryEvent carries Event.
	DeliveryEvent DeliveryKind = iota
	// DeliveryResync carries Reason/LastSeq and is the LAST delivery ever
	// made on the subscription; the channel closes right after it.
	DeliveryResync
)

// Delivery is one item handed to a subscriber.
type Delivery struct {
	Kind DeliveryKind
	// Event is valid when Kind == DeliveryEvent.
	Event Event
	// Reason is the resync cause; valid when Kind == DeliveryResync.
	Reason string
	// LastSeq is the highest Seq actually delivered to this subscription
	// before the resync. It is the exact continuation point: reconnecting
	// with ResumeAfter == LastSeq replays precisely what was missed or,
	// if the window has since rolled past it, answers the honest
	// OBSERVATION_STALE refusal.
	LastSeq uint64
}

// Defaults for a zero-value BusOptions.
const (
	DefaultHistory = 1024 // events kept in the replay window
	DefaultBuffer  = 64   // events queued per subscriber
	// maxBuffer clamps a subscriber queue: the bound is per subscriber and
	// a mistuned config must not become an allocation bomb. Clamping is
	// documented behavior, not a silent failure (the bound still holds).
	maxBuffer = 65536
)

// BusOptions configures a Bus; zero values take the documented defaults.
type BusOptions struct {
	// History is the replay window size in events. The window is the only
	// history there is; anything older than its floor answers RESYNC.
	History int
	// Buffer is the default per-subscriber queue bound (SubOptions.Buffer
	// overrides per subscription).
	Buffer int
}

// AdmissionPrep is the out-of-critical-section half of a publish-time gate.
// When installed (SetAdmissionPrep), Publish invokes it BEFORE taking the
// bus mutex, handing it the candidate event (Seq not yet assigned) and the
// distinct principal tags among live subscriptions whose topic selection
// admits this event's topic. This is where evidence evaluation belongs:
// blocking reads (DB, pools) delay only their own publish here, never the
// bus — the subscription filters that run inside the critical section must
// stay cheap snapshot lookups (Filter contract).
//
// Admission reports what to do with broken evidence: Poison terminates the
// listed principals' subscriptions with the given terminal-resync reason
// before the fan-out — a gate that cannot decide must neither deliver nor
// silently bias the stream (诚实降级: a one-sided feed is a lie). A
// principal absent from the hook's input (its subscription raced in after
// the collection) is judged by its subscription filter alone; filters must
// fail closed on missing evidence.
type AdmissionPrep func(ev Event, principals []string) Admission

// Admission is an AdmissionPrep result (see AdmissionPrep).
type Admission struct {
	// Poison maps principalID → terminal resync reason; Publish terminates
	// those subscriptions before the fan-out.
	Poison map[string]string
}

// Bus is the in-process event bus. Create with NewBus; all methods are
// safe for concurrent use.
type Bus struct {
	mu      sync.Mutex
	lastSeq uint64
	window  []Event
	history int
	defBuf  int
	subs    map[*Subscription]struct{}
	closed  bool
	prep    AdmissionPrep
}

// NewBus builds a Bus. The bus spawns no goroutines.
func NewBus(opts BusOptions) *Bus {
	history := opts.History
	if history <= 0 {
		history = DefaultHistory
	}
	defBuf := opts.Buffer
	if defBuf <= 0 {
		defBuf = DefaultBuffer
	}
	return &Bus{history: history, defBuf: defBuf, subs: map[*Subscription]struct{}{}}
}

// SetAdmissionPrep installs the publish-time admission preparation hook
// (assembly seam; see AdmissionPrep). It takes the bus mutex, is safe to
// call at any time, and affects subsequent publishes; the intended point is
// composition, before traffic. A nil hook removes the current one.
func (b *Bus) SetAdmissionPrep(hook AdmissionPrep) {
	b.mu.Lock()
	b.prep = hook
	b.mu.Unlock()
}

// SubOptions shapes one subscription.
type SubOptions struct {
	// Topics restricts delivery to these channels; nil/empty admits all.
	Topics []Topic
	// Filter optionally drops events (see Filter for the contract).
	Filter Filter
	// ResumeAfter replays every event with Seq > ResumeAfter from the
	// window before going live. Zero means a fresh subscription: live
	// events only, positioned at the head (the hello frame carries that
	// position). A cursor below the window floor or above the head is
	// refused with a typed OBSERVATION_STALE error.
	ResumeAfter uint64
	// SessionID tags the subscription for CloseSession — the session
	// revocation seam (assembly wires api.SessionIDOf per request; sessions
	// live in identity/auth, this package stays domain-free).
	SessionID string
	// PrincipalID 打主体标(ClosePrincipalStreams 的拆流键,与会话维度
	// 同型):凭据变更/禁用传播时该主体全部会话消亡(OnRevoke 空
	// tokenHash 契约,sessions.go:695-698),其名下全部活动流一并关闭
	// (README §4.3:149 用户禁用立即关闭活动流)。"" = 未打标(如无
	// PrincipalOf 的旧装配),不属于任何主体。
	PrincipalID string
	// Buffer overrides the per-subscriber queue bound for this
	// subscription (0 = bus default; clamped to maxBuffer). The effective
	// capacity is max(Buffer, replay burst) — a legitimate resume owes the
	// client its window replay, and that replay is still bounded by the
	// history window.
	Buffer int
}

// Subscription is one live subscription. Deliveries are consumed from
// Deliveries() until it closes (after a terminal resync delivery, a
// CloseSession, Bus.Close, or the subscriber's own Close). All methods are
// safe for concurrent use.
type Subscription struct {
	bus      *Bus
	topics   map[Topic]struct{}
	filter   Filter
	ch       chan Delivery
	dataCap  int    // live-queue bound: overflow above this poisons
	position uint64 // the seq this stream starts AT (hello cursor)

	sessionID   string
	principalID string

	// All mutable fields below are touched only under bus.mu.
	closed  bool
	lastSeq uint64 // highest Seq queued for this subscription
}

// Deliveries returns the delivery channel. It closes when the subscription
// ends; a terminal DeliveryResync always precedes closure. Consumers must
// select on this channel (never park in an unbounded read of something
// else) or range it — after closure the loop simply ends.
func (s *Subscription) Deliveries() <-chan Delivery { return s.ch }

// Position is the seq this subscription starts AT: every event with a
// larger Seq is (or has been) delivered on this subscription. It is the
// cursor the SSE hello frame carries, so a reconnect from it can never
// miss events this stream already owed the client.
func (s *Subscription) Position() uint64 { return s.position }

// Close ends the subscription immediately (idempotent). Buffered
// deliveries are discarded.
func (s *Subscription) Close() {
	b := s.bus
	b.mu.Lock()
	defer b.mu.Unlock()
	b.endLocked(s)
}

// Subscribe registers a subscription (see SubOptions). The returned error
// is a typed *errs.Error: CodeObservationStale when the resume cursor can
// no longer be honored (window rolled past it, or it lies ahead of the
// head — a restarted process). Subscribing after Bus.Close returns a
// subscription that is already closed.
func (b *Bus) Subscribe(opts SubOptions) (*Subscription, error) {
	buf := opts.Buffer
	if buf <= 0 {
		buf = b.defBuf
	}
	if buf > maxBuffer {
		buf = maxBuffer
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if opts.ResumeAfter != 0 {
		floor := b.floorLocked()
		// Refuse rather than guess: below the floor means the needed
		// events are gone; above the head means the cursor predates this
		// process (seqs restart at 0). Either way the only honest answer
		// is "re-read state", never a partial replay.
		if opts.ResumeAfter+1 < floor || opts.ResumeAfter > b.lastSeq {
			return nil, errs.E(errs.CodeObservationStale,
				"event history no longer covers the requested cursor; re-read the current state and resubscribe",
				"cursor", strconv.FormatUint(opts.ResumeAfter, 10),
				"floor", strconv.FormatUint(floor, 10),
				"head", strconv.FormatUint(b.lastSeq, 10))
		}
	}

	s := &Subscription{
		bus:         b,
		topics:      topicSet(opts.Topics),
		filter:      opts.Filter,
		sessionID:   opts.SessionID,
		principalID: opts.PrincipalID,
		position:    opts.ResumeAfter,
	}
	if s.position == 0 {
		s.position = b.lastSeq
	}

	// Materialize the resume replay under the same lock that assigns
	// seqs: everything published before this instant with Seq > cursor
	// is queued here, everything after arrives live — no gap, no dup.
	filterPanicked := false
	var replay []Event
	if opts.ResumeAfter != 0 {
		for i := range b.window {
			ev := b.window[i]
			if ev.Seq <= opts.ResumeAfter {
				continue
			}
			if len(s.topics) > 0 {
				if _, ok := s.topics[ev.Topic]; !ok {
					continue
				}
			}
			if s.filter != nil {
				keep, ok := safeFilter(s.filter, ev)
				if !ok {
					filterPanicked = true
					break
				}
				if !keep {
					continue
				}
			}
			replay = append(replay, ev)
		}
	}

	// 溢出界按「回放脉冲 + 全额活事件余量」计(naslo-arvz3):回放占满
	// 队列后,订阅者对订阅后活事件的容忍度必须与新订阅者同额(buf)——
	// 修前 qcap=max(buf,len(replay)) 使满窗回放的订阅者活事件余量为 0,
	// 消费端还在排空回放时下一条匹配发布即被 ResyncBufferOverflow 提前
	// 断流。len(ch) 以回放为基线起步,活事件净积累仍由同一把尺裁决。
	qcap := buf + len(replay)
	s.ch = make(chan Delivery, qcap+1) // +1: a reserved slot for the terminal resync
	s.dataCap = qcap
	for _, ev := range replay {
		s.ch <- Delivery{Kind: DeliveryEvent, Event: ev}
		s.lastSeq = ev.Seq
	}

	switch {
	case b.closed:
		// 与 Subscription.Deliveries 的契约一致(「关闭前必有终态
		// Resync」):先灌入的回放帧不得以裸通道关闭收尾——消费者会把
		// 中途裸关误读为静默断流而非「重读状态」信号。poisonLocked 与
		// 其余所有关闭路径同款,以 in-band resync 终帧收口(naslo-c0vev)。
		b.poisonLocked(s, ResyncBusClosed)
	case filterPanicked:
		b.poisonLocked(s, ResyncFilterPanic)
	default:
		b.subs[s] = struct{}{}
	}
	return s, nil
}

// Publish records the event (assigning its Seq), appends it to the window
// and fans it out to every matching subscriber without ever blocking. It
// returns the Event with Seq assigned. Publish never fails: events are
// hints, and a publish with no subscribers (or after Close) is simply
// recorded in the window. Before the critical section the installed
// AdmissionPrep hook runs outside the mutex (see AdmissionPrep) — its
// blocking evidence reads delay this publish only.
func (b *Bus) Publish(topic Topic, name string, data []byte) Event {
	b.prepAdmission(topic, name, data)
	b.mu.Lock()
	defer b.mu.Unlock()

	b.lastSeq++
	ev := Event{Seq: b.lastSeq, Topic: topic, Name: name, Data: data}

	if len(b.window) >= b.history {
		b.window = b.window[1:]
	}
	b.window = append(b.window, ev)

	for s := range b.subs {
		if len(s.topics) > 0 {
			if _, ok := s.topics[ev.Topic]; !ok {
				continue
			}
		}
		if s.filter != nil {
			keep, ok := safeFilter(s.filter, ev)
			if !ok {
				// The panicking subscription dies; the publisher and every
				// other subscriber continue untouched.
				b.poisonLocked(s, ResyncFilterPanic)
				continue
			}
			if !keep {
				continue
			}
		}
		if len(s.ch) >= s.dataCap {
			// Slow watcher: disconnect it, never block here, never let it
			// pin the window (concurrency.md §9 / architecture.md §9).
			b.poisonLocked(s, ResyncBufferOverflow)
			continue
		}
		s.ch <- Delivery{Kind: DeliveryEvent, Event: ev}
		s.lastSeq = ev.Seq
	}
	return ev
}

// prepAdmission runs the installed AdmissionPrep hook outside the bus mutex
// and applies its Poison list under it. The principal collection snapshots
// the live registry (distinct tags, restricted to subscriptions whose topic
// selection admits this event's topic — a verdict nobody can consume is not
// worth an evidence read); a subscription registered after the snapshot is
// not handed to the hook and is judged by its own filter (fail closed).
// The hook may block; that is its point: blocking happens HERE, never under
// b.mu. A panicking hook is contained (fail-closed no-op + log) — it never
// reaches the publisher.
func (b *Bus) prepAdmission(topic Topic, name string, data []byte) {
	b.mu.Lock()
	hook := b.prep
	if hook == nil || len(b.subs) == 0 || b.closed {
		b.mu.Unlock()
		return
	}
	distinct := make([]string, 0, len(b.subs))
	seen := make(map[string]struct{}, len(b.subs))
	for s := range b.subs {
		if len(s.topics) > 0 {
			if _, ok := s.topics[topic]; !ok {
				continue
			}
		}
		if _, ok := seen[s.principalID]; ok {
			continue
		}
		seen[s.principalID] = struct{}{}
		distinct = append(distinct, s.principalID)
	}
	b.mu.Unlock()
	if len(distinct) == 0 {
		return
	}

	res := safeAdmissionPrep(hook, Event{Topic: topic, Name: name, Data: data}, distinct)
	if len(res.Poison) == 0 {
		return
	}
	b.mu.Lock()
	for pid, reason := range res.Poison {
		for s := range b.subs {
			if s.principalID != pid {
				continue
			}
			if len(s.topics) > 0 {
				if _, ok := s.topics[topic]; !ok {
					// The gate broke for this event's channel; subscriptions
					// that cannot receive it keep flowing on their own
					// channels (mirrors the filter-panic scope).
					continue
				}
			}
			b.poisonLocked(s, reason)
		}
	}
	b.mu.Unlock()
}

// safeAdmissionPrep runs the admission-prep hook with containment: a panic
// collapses to a no-op admission (fail-closed — the filters decide alone and
// must fail closed on missing evidence) and never reaches the publisher.
func safeAdmissionPrep(hook AdmissionPrep, ev Event, principals []string) (res Admission) {
	defer func() {
		if r := recover(); r != nil {
			res = Admission{}
			log.Printf("events: admission prep panicked: %v", r)
		}
	}()
	return hook(ev, principals)
}

// head is the current head sequence: every event published so far has
// Seq <= head. The List→Watch flow anchors on it (read the head / serve
// the list, then subscribe with ResumeAfter == head). Unexported
// (naslo-c0vev: 包外零消费——观察面只被包内钉测使用,导出面会诱导未来
// 调用方绕开 List→Watch 的 hello 锚;恢复导出须先指出真实需求)。
func (b *Bus) head() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lastSeq
}

// floor is the oldest sequence still replayable from the window. An empty
// window (or a fresh process) reports head+1 — nothing to replay.
func (b *Bus) floor() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.floorLocked()
}

// subscriberCount reports live subscriptions (observability/tests only,
// same unexported rationale as head/floor).
func (b *Bus) subscriberCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs)
}

// CloseSession ends every subscription carrying sessionID (the hook the
// session store will call on revocation in M1) and reports how many were
// closed. It never blocks and takes no lock but the bus's own, so it is
// safe to call from any request path.
func (b *Bus) CloseSession(sessionID string) int {
	b.mu.Lock()
	var targets []*Subscription
	for s := range b.subs {
		if s.sessionID == sessionID {
			targets = append(targets, s)
		}
	}
	for _, s := range targets {
		// 终止走 poisonLocked 而不是裸 endLocked:订阅通道的契约是
		// 关闭前必有终止 DeliveryResync(Deliveries 注)——撤销拆流时
		// 客户端还连着,in-band 的 resync 帧让它在重读状态重新鉴权,
		// 而不是把撤销误读成网络抖动后盲目重连。
		b.poisonLocked(s, "session revoked")
	}
	b.mu.Unlock()
	return len(targets)
}

// ClosePrincipalStreams 关闭 principalID 名下的全部活动订阅(跨其所有
// 会话:README §4.3:149「用户禁用:立即……关闭活动流」;OnRevoke 空
// tokenHash = 主体全部会话消亡,sessions.go:695-698),返回关闭数。
// principalID == "" 永不通配、恒返回 0——空主体不是"全部",未打标订阅
// 不属于任何主体,绝不能被它误伤。终止走 poisonLocked(reason "principal
// revoked"),与 CloseSession 同款:客户端先收到 in-band resync 帧重读
// 状态重新鉴权,不把撤销误读成网络抖动后盲目重连。永不阻塞、只取总线
// 自身锁,可在任意请求路径直接调用。
func (b *Bus) ClosePrincipalStreams(principalID string) int {
	if principalID == "" {
		return 0
	}
	b.mu.Lock()
	var targets []*Subscription
	for s := range b.subs {
		if s.principalID == principalID {
			targets = append(targets, s)
		}
	}
	for _, s := range targets {
		b.poisonLocked(s, "principal revoked")
	}
	b.mu.Unlock()
	return len(targets)
}

// Close ends every subscription (orderly shutdown). Publish stays safe
// afterwards: events are still sequenced into the window, nothing is
// delivered.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for s := range b.subs {
		b.endLocked(s)
	}
}

// floorLocked is the oldest replayable seq (callers hold b.mu).
func (b *Bus) floorLocked() uint64 {
	if len(b.window) > 0 {
		return b.window[0].Seq
	}
	return b.lastSeq + 1
}

// endLocked closes the subscription cleanly: unregister + close, no
// terminal delivery (the consumer just sees the channel end). Callers hold
// b.mu; closing under the same mutex the fan-out sends under makes a
// send-on-closed channel impossible.
func (b *Bus) endLocked(s *Subscription) {
	if s.closed {
		return
	}
	s.closed = true
	delete(b.subs, s)
	close(s.ch)
}

// poisonLocked terminates one subscription with a terminal RESYNC delivery
// and closes it. The channel was sized dataCap+1 precisely so this
// reserved-slot send always succeeds while data sends are gated at
// dataCap — and the mutex serializes poison against fan-out, so the slot
// cannot be contested. Callers hold b.mu.
func (b *Bus) poisonLocked(s *Subscription, reason string) {
	if s.closed {
		return
	}
	s.closed = true
	delete(b.subs, s)
	s.ch <- Delivery{Kind: DeliveryResync, Reason: reason, LastSeq: s.lastSeq}
	close(s.ch)
	log.Printf("events: subscription resync (%s) at seq %d", reason, s.lastSeq)
}

// safeFilter runs a subscription filter with containment: a panic poisons
// only the owning subscription and never reaches the publisher or other
// subscribers. ok=false means the filter panicked (treat as poison, never
// as a silent drop — a biased stream would be a lie).
func safeFilter(f Filter, ev Event) (keep, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			keep, ok = false, false
			log.Printf("events: subscription filter panicked: %v", r)
		}
	}()
	return f(ev), true
}

// topicSet builds the membership set (nil set = all topics).
func topicSet(topics []Topic) map[Topic]struct{} {
	if len(topics) == 0 {
		return nil
	}
	set := make(map[Topic]struct{}, len(topics))
	for _, t := range topics {
		set[t] = struct{}{}
	}
	return set
}
