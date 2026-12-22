package events

// The SSE exit (text/event-stream). One HTTP connection == one
// Subscription:
//
//   - Resume: the Last-Event-ID header (native EventSource reconnects) or
//     the last_event_id query parameter (first connect after List, which
//     browsers cannot send as a header) becomes SubOptions.ResumeAfter.
//     Unusable cursors answer a typed HTTP error BEFORE streaming; a
//     cursor the window can no longer honor answers 409 OBSERVATION_STALE
//     so the client re-lists (architecture.md §9).
//   - Hello: the first frame carries the subscription's Position as both
//     id and body, so a plain reconnect without an explicit cursor still
//     resumes from the exact point this stream starts at — never missing
//     what the stream already owed.
//   - Bounded + deadline: per-subscriber bounded queue (bus) and a
//     per-frame write deadline (this file). A slow or stuck client is
//     disconnected; it re-reads state (RESYNC). It can never pin the
//     publisher, the window or a goroutine.
//   - Containment: one panic kills one connection, never the process.
//
// Session revocation: the session id rides on the subscription (X-Session-ID
// by default, overridable by the assembly); CloseSession ends those streams.
// The principal dimension rides alongside (PrincipalOf):
// ClosePrincipalStreams ends every stream of a principal whose sessions all
// died (README §4.3:149 用户禁用立即关闭活动流). There is deliberately no
// session/principal validity check here — revocation is driven by the caller
// (identity OnRevoke → the API layer's CloseSession/ClosePrincipalStreams),
// and this package must not import business domain packages (internal/archtest
// enforces it).
//
// Per-principal visibility (naslo-x61j): a payload can be a path fact (e.g.
// files.changed carries a Storage root id) that not every connected principal
// may see. EventFilter is the injected per-subscription visibility gate —
// keyed by the subscription's PrincipalOf tag, applied to live fan-out AND
// Last-Event-ID replay alike (a resuming subscriber must not receive events
// it could not see live). The gate lives in the assembly because only it can
// evaluate grants; the bus/hub stay domain-free. The gate is split by cost
// (naslo-gu7l): EventFilterPrepare runs here, before Subscribe, outside
// every bus lock, and is where evidence evaluation belongs; EventFilter runs
// under the bus mutex and must be a cheap snapshot lookup.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
)

// Defaults for a zero-value Hub field.
const (
	DefaultWriteTimeout = 5 * time.Second
	DefaultHeartbeat    = 15 * time.Second

	// sseEventHello is the initial position frame; sseEventResync is the
	// terminal "your stream was cut, re-read state" frame.
	sseEventHello  = "hello"
	sseEventResync = "resync"

	// sseResyncSessionExpired is the terminal resync reason when the
	// session-liveness probe (Hub.SessionProbe) finds the session a live
	// stream rides no longer valid (naslo-g9yb) — the lazy-expiry half of
	// the "session revoked" push leg (Bus.CloseSession).
	sseResyncSessionExpired = "session expired"

	// maxLastEventIDLen bounds client input before parsing: a uint64 is at
	// most 20 digits; anything longer is garbage, not a cursor.
	maxLastEventIDLen = 32
)

// Hub serves the SSE exit of a Bus. Create with NewHub and mount as an
// http.Handler (GET only). Zero-value fields take the documented defaults.
type Hub struct {
	// Bus is the event source (required, from NewHub).
	Bus *Bus
	// Buffer overrides the per-subscriber queue bound (0 = bus default).
	Buffer int
	// WriteTimeout bounds every single frame write (headers flushed
	// per frame). On deadline the stream is cut — a slow client must never
	// pin a connection, the window or the publisher. Like the old repo's
	// guard this uses the real clock: it is transport protection against
	// stuck sockets, never business time.
	WriteTimeout time.Duration
	// Heartbeat is the interval of the ": ping" comment frame. Heartbeats
	// carry no id (they never reset a client's Last-Event-ID) and give
	// dead connections a periodic write-deadline checkpoint. 0 = default.
	Heartbeat time.Duration
	// SessionIDOf extracts the session identity a subscription is tagged
	// with (CloseSession's hook). Nil = the X-Session-ID header; M1's
	// session store replaces this without touching the bus.
	SessionIDOf func(*http.Request) string
	// PrincipalOf 提取订阅所属主体(ClosePrincipalStreams 的打标接缝,
	// 与 SessionIDOf 同型;api 装配经会话解析取 UID)。nil = 不打主体标
	// (订阅 PrincipalID 留空,不属于任何主体,主体维度拆不到它)。
	PrincipalOf func(*http.Request) string
	// EventFilter 是逐订阅可见性门(naslo-x61j):以订阅的主体标
	// (PrincipalOf 的解析结果,可为 "")与待投递事件判定可见性。非 nil 时
	// Hub 把它闭包成该订阅的 SubOptions.Filter——活投递与 Last-Event-ID
	// 续传重放同过此门(重放也不得泄露不可见事件)。它在 Publish 与
	// Subscribe 的重放路径上运行于总线互斥量内(bus.Filter 契约):必须
	// 廉价、无副作用、无 I/O——需要 I/O 的求值放在锁外腿(naslo-gu7l:
	// 发布侧经 Bus.SetAdmissionPrep,订阅侧经 EventFilterPrepare),filter
	// 只查快照;判定不了(证据破坏)必须 panic——safeFilter 把它收敛为
	// 本订阅的 filter_panic 终止 resync(fail-closed + 诚实:客户端重读
	// 授权状态后重连),绝不静默吞帧、绝不 fail-open。
	// nil = 无逐主体过滤(设施缺省;可见性判定由装配注入)。
	EventFilter func(principalID string, ev Event) bool
	// EventFilterPrepare 是可见性门的订阅前锁外腿(naslo-gu7l):Hub 在
	// 进入 Bus.Subscribe 之前调用它(不持任何总线锁),装配在此完成该
	// 主体的证据求值(重放判定所需的快照/状态)。失败 = 证据通道失效:
	// 返回非 nil error 时流在订阅前被 typed 拒绝(客户端重读状态/重
	// 试),绝不带半开的门进流、绝不让求值滑进 Subscribe 的互斥量。
	// nil = 无准备腿(纯内存 filter 的既有用法不受影响)。
	EventFilterPrepare func(principalID string) error
	// SessionProbe 复验一条活动流所骑会话的存续(naslo-g9yb;
	// architecture.md §7「NAS 会话失效、退出或用户禁用时关闭对应活动
	// 流」的到期半边)。显式撤销走 CloseSession/ClosePrincipalStreams
	// 的推式腿;会话自然过期在会话域是惰性的——只在下一次 HTTP 请求
	// Resolve 时生效,静默长流永远等不来那次判定。非 nil 时 stream
	// 循环在订阅起点与每个心跳周期上调用它,键是订阅的会话标
	// (SessionIDOf 的解析结果;未打标 = "",是否放行由装配的探针裁
	// 决);返回非 nil error = 会话不再存续,流写终止 RESYNC 帧并返
	// 回(客户端重读状态重新鉴权)。节律钉在心跳周期——min(会话剩余
	// 寿命, 心跳周期)的设施上界:本包不 import 业务域、不知道会话
	// TTL,逐拍向探针要即时裁夺,复验通过后下一拍按当时事实重算(他
	// 处活动推进滑动 idle 窗的会话不误伤)。探针必须只读:复验不得推
	// 进会话的滑动 idle 窗,否则流自身成为续命源。nil = 不加该腿
	// (设施缺省:到期拆除由装配侧的其他机制承担)。
	SessionProbe func(sessionID string) error
}

// NewHub builds a Hub over bus.
func NewHub(bus *Bus) *Hub {
	return &Hub{Bus: bus}
}

// CloseSession ends every stream whose subscription carried sessionID and
// reports how many were closed. It delegates to the bus — the registry of
// live streams lives there, so a revocation never blocks on I/O.
func (h *Hub) CloseSession(sessionID string) int {
	return h.Bus.CloseSession(sessionID)
}

// ClosePrincipalStreams 结束 principalID 名下的全部活动流并返回关闭数,
// 委托给总线——活动流的注册表在那里,撤销永不阻塞在 I/O 上。空主体恒 0
// 不通配(README §4.3:149 用户禁用关闭活动流;OnRevoke 空 tokenHash 契约,
// sessions.go:695-698:空哈希 = 该主体全部会话消亡)。
func (h *Hub) ClosePrincipalStreams(principalID string) int {
	return h.Bus.ClosePrincipalStreams(principalID)
}

// ServeHTTP serves one SSE stream. Pre-stream failures answer the JSON
// error envelope with a typed code; once streaming started, termination is
// in-band (a resync frame or a cut connection) — clients re-read state
// either way.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Per-connection panic containment: a stream must never take the
	// process down; the connection dies, the hub lives.
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("events: recovered panic serving SSE: %v", rec)
		}
	}()

	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSONError(w, errs.E(errs.CodeMethodNotAllowed, "the event stream requires GET"))
		return
	}
	after, err := parseLastEventID(r)
	if err != nil {
		writeJSONError(w, errs.E(errs.CodeSchemaInvalid, "Last-Event-ID is not a valid event sequence"))
		return
	}

	pid := h.principalID(r)
	// 可见性门的订阅前锁外腿(naslo-gu7l):证据求值在进入 Bus.Subscribe
	// 之前完成——重放路径的逐帧判定因此在 Subscribe 的互斥量内只剩廉价
	// 查表。求值失败 = 证据通道失效:整条流在订阅前被 typed 拒绝(客户
	// 端重读状态/重试),绝不带半开的门进流,也绝不让求值滑进总线锁。
	if h.EventFilterPrepare != nil {
		if err := h.EventFilterPrepare(pid); err != nil {
			writeJSONError(w, err)
			return
		}
	}
	sub, err := h.Bus.Subscribe(SubOptions{
		Topics:      parseTopics(r),
		ResumeAfter: after,
		SessionID:   h.sessionID(r),
		PrincipalID: pid,
		Buffer:      h.Buffer,
		Filter:      h.visibilityFilter(pid),
	})
	if err != nil {
		writeJSONError(w, err)
		return
	}
	defer sub.Close()

	h.stream(w, r, sub)
}

// visibilityFilter closes the hub's EventFilter over this subscription's
// principal tag, producing the per-subscription bus Filter. nil hook (or an
// empty gate result being "visible") keeps the bus's default admission.
func (h *Hub) visibilityFilter(principalID string) Filter {
	if h.EventFilter == nil {
		return nil
	}
	return func(ev Event) bool { return h.EventFilter(principalID, ev) }
}

// stream runs the writer loop. It returns when the client disconnects, a
// write fails or times out, the subscription delivers its terminal resync,
// the subscription ends (session revocation, hub shutdown), or the
// session-liveness probe (SessionProbe) refuses the session a live stream
// rides (naslo-g9yb: lazy expiry would otherwise never reach a quiet
// stream).
func (h *Hub) stream(w http.ResponseWriter, r *http.Request, sub *Subscription) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil {
		log.Printf("events: response cannot flush an SSE stream: %v", err)
		return
	}

	// The hello frame pins this stream's exact starting point so a plain
	// reconnect (no explicit cursor) resumes without missing anything
	// this stream already owed the client.
	pos := sub.Position()
	if h.writeFrame(w, rc, strconv.FormatUint(pos, 10), sseEventHello,
		[]byte(fmt.Sprintf(`{"seq":%d}`, pos))) != nil {
		return
	}
	// last is this socket's exact continuation point: the hello cursor,
	// advanced by every event frame actually written. The bus-side terminal
	// resync carries its own LastSeq; a hub-side terminal (the session
	// probe below) reports this one — a reconnect from it can only re-see,
	// never miss, what the stream owed.
	last := pos

	deliveries := sub.Deliveries()
	var heartbeat <-chan time.Time
	if iv := h.heartbeatInterval(); iv > 0 {
		t := time.NewTicker(iv)
		defer t.Stop()
		heartbeat = t.C
	}

	// The session-liveness leg (naslo-g9yb): the subscription authenticated
	// once at entry; session expiry in the session domain is lazy — only
	// the next HTTP request's Resolve would observe it, and a stream that
	// goes quiet never issues one. Probe at the start (closing the
	// gate-to-stream TOCTOU window) and then on every heartbeat-period tick
	// (min(session-remaining, heartbeat) as the facility's bound: this
	// package knows no session TTL, so each tick asks the probe for the
	// verdict of the moment — a session kept alive elsewhere by sliding its
	// idle window simply keeps passing). A refusal ends the stream with the
	// terminal resync frame; the client re-reads state and re-authenticates.
	var probe <-chan time.Time
	if h.SessionProbe != nil {
		if err := h.SessionProbe(sub.sessionID); err != nil {
			log.Printf("events: session probe ended a stream (resync at seq %d): %v", last, err)
			h.writeResyncFrame(w, rc, last, sseResyncSessionExpired)
			return
		}
		t := time.NewTicker(h.heartbeatInterval())
		defer t.Stop()
		probe = t.C
	}

	for {
		select {
		case d, ok := <-deliveries:
			if !ok {
				return // ended: session revoked, hub closed, or after resync
			}
			if d.Kind == DeliveryResync {
				// Best effort: a client too slow to drain may hit the
				// write deadline before this frame leaves the socket —
				// the connection ends either way and it re-reads state.
				h.writeResyncFrame(w, rc, d.LastSeq, d.Reason)
				return
			}
			if h.writeFrame(w, rc, strconv.FormatUint(d.Event.Seq, 10), d.Event.Name, d.Event.Data) != nil {
				return
			}
			last = d.Event.Seq
		case <-heartbeat:
			if h.writeComment(w, rc) != nil {
				return
			}
		case <-probe:
			if err := h.SessionProbe(sub.sessionID); err != nil {
				log.Printf("events: session probe ended a stream (resync at seq %d): %v", last, err)
				h.writeResyncFrame(w, rc, last, sseResyncSessionExpired)
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}

// writeResyncFrame writes the terminal resync frame (id = the exact
// continuation point; reason = the resync cause). Best effort by contract:
// a slow client may hit the write deadline before the frame leaves the
// socket — the connection ends either way and it re-reads state.
func (h *Hub) writeResyncFrame(w io.Writer, rc *http.ResponseController, lastSeq uint64, reason string) {
	id := ""
	if lastSeq > 0 {
		id = strconv.FormatUint(lastSeq, 10)
	}
	data := []byte(fmt.Sprintf(`{"reason":%q,"last":%d}`, reason, lastSeq))
	_ = h.writeFrame(w, rc, id, sseEventResync, data)
}

// writeFrame writes one SSE frame under a fresh write deadline and flushes
// it. The frame is assembled in one buffer and handed to the socket in a
// single write, so the deadline guards the frame as a unit. Data lines are
// split per the SSE grammar, so multi-line payloads reassemble byte-exact
// on the client; a nil Data renders as one empty data line.
func (h *Hub) writeFrame(w io.Writer, rc *http.ResponseController, id, name string, data []byte) error {
	if err := armWriteDeadline(rc, h.writeTimeout()); err != nil {
		return err
	}
	var buf bytes.Buffer
	if id != "" {
		buf.WriteString("id: ")
		buf.WriteString(id)
		buf.WriteByte('\n')
	}
	if name != "" && name != "message" {
		buf.WriteString("event: ")
		buf.WriteString(name)
		buf.WriteByte('\n')
	}
	for _, line := range bytes.Split(data, []byte("\n")) {
		buf.WriteString("data: ")
		buf.Write(line)
		buf.WriteByte('\n')
	}
	buf.WriteByte('\n')
	if _, err := w.Write(buf.Bytes()); err != nil {
		return err
	}
	return rc.Flush()
}

// writeComment emits the heartbeat comment frame (": ping"). Comment
// frames dispatch no event on conforming clients; they exist to keep
// intermediaries open and give dead sockets a deadline checkpoint.
func (h *Hub) writeComment(w io.Writer, rc *http.ResponseController) error {
	if err := armWriteDeadline(rc, h.writeTimeout()); err != nil {
		return err
	}
	if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
		return err
	}
	return rc.Flush()
}

// armWriteDeadline sets the per-frame write deadline. The deadline is the
// "slow client never pins a connection" wall: a writer that cannot honor it
// (an assembly change away from the TCP-backed production shape) makes every
// frame write unbounded, so arming failing is a stream that cannot keep the
// write-timeout contract — logged and returned, the caller ends the
// connection (naslo-1h86); never a silently dropped error.
func armWriteDeadline(rc *http.ResponseController, timeout time.Duration) error {
	if err := rc.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		log.Printf("events: stream writer cannot honor the write deadline (%v); ending the stream", err)
		return err
	}
	return nil
}

func (h *Hub) writeTimeout() time.Duration {
	if h.WriteTimeout <= 0 {
		return DefaultWriteTimeout
	}
	return h.WriteTimeout
}

func (h *Hub) heartbeatInterval() time.Duration {
	if h.Heartbeat <= 0 {
		return DefaultHeartbeat
	}
	return h.Heartbeat
}

func (h *Hub) sessionID(r *http.Request) string {
	if h.SessionIDOf != nil {
		return h.SessionIDOf(r)
	}
	return r.Header.Get("X-Session-ID")
}

// principalID resolves the subscription's principal tag. Nil PrincipalOf or
// an empty extraction both mean untagged: the subscription belongs to no
// principal, and the empty id is never a wildcard for the close path.
func (h *Hub) principalID(r *http.Request) string {
	if h.PrincipalOf == nil {
		return ""
	}
	return h.PrincipalOf(r)
}

// parseLastEventID resolves the resume cursor: the standard Last-Event-ID
// header first, then the last_event_id query parameter (the first connect
// after List cannot send headers from an EventSource). Absent = fresh.
func parseLastEventID(r *http.Request) (uint64, error) {
	v := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if v == "" {
		v = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}
	if v == "" {
		return 0, nil
	}
	if len(v) > maxLastEventIDLen {
		return 0, fmt.Errorf("last event id too long (%d bytes)", len(v))
	}
	return strconv.ParseUint(v, 10, 64)
}

// parseTopics reads the comma-separated topics filter; absent/empty means
// all topics. Unknown topic names are accepted — a stream on a topic that
// never publishes simply stays empty.
func parseTopics(r *http.Request) []Topic {
	raw := r.URL.Query().Get("topics")
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	topics := make([]Topic, 0, len(parts))
	for _, p := range parts {
		if t := Topic(strings.TrimSpace(p)); t != "" {
			topics = append(topics, t)
		}
	}
	return topics
}

// writeJSONError answers a pre-stream failure with the same error envelope
// the API layer uses ({"error":{code,message,details}}). This package
// cannot import the API layer (facility rules), so the small render is
// repeated here on purpose — the shape comes from errs.Envelope, so it
// cannot drift.
func writeJSONError(w http.ResponseWriter, err error) {
	e := errs.E(errs.CodeInternal, "internal error")
	var typed *errs.Error
	if errors.As(err, &typed) {
		e = typed
	} else {
		log.Printf("events: unhandled pre-stream error: %v", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.Code.HTTPStatus())
	b, merr := json.Marshal(e.Envelope())
	if merr == nil {
		_, _ = w.Write(b)
	}
}
