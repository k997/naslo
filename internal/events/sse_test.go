package events

// SSE-level tests over real HTTP (httptest): framing + hello, Last-Event-ID
// resume (header and query), pre-stream typed refusals, slow-client overflow
// resync, the write deadline against a stalled client, session revocation,
// heartbeats and per-connection panic containment.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

// sseFrame is one parsed SSE frame.
type sseFrame struct {
	ID      string
	Event   string
	Data    string
	Comment string
}

// sseClient streams one SSE response in a parse goroutine. Disconnect goes
// through the request context — never a concurrent Body.Close while the
// parser is parked in Read.
type sseClient struct {
	resp   *http.Response
	frames chan sseFrame
	done   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
}

// newServer starts the hub over HTTP. The server's cleanup is registered
// BEFORE any client is opened, so the LIFO cleanup order disconnects
// clients first — an SSE stream never pins httptest.Server.Close.
func newServer(t *testing.T, hub *Hub) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(hub)
	t.Cleanup(srv.Close)
	return srv
}

func openStream(t *testing.T, srv *httptest.Server, headerID, query, session string) *sseClient {
	t.Helper()
	url := srv.URL
	if query != "" {
		url += "?" + query
	}
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		cancel()
		t.Fatalf("build request: %v", err)
	}
	if headerID != "" {
		req.Header.Set("Last-Event-ID", headerID)
	}
	if session != "" {
		req.Header.Set("X-Session-ID", session)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatalf("open stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		cancel()
		t.Fatalf("stream status = %d body %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %q, want text/event-stream", ct)
	}
	c := &sseClient{
		resp:   resp,
		frames: make(chan sseFrame, 128),
		done:   make(chan struct{}),
		ctx:    ctx,
		cancel: cancel,
	}
	go c.parse()
	t.Cleanup(func() { c.close(t) })
	return c
}

func (c *sseClient) parse() {
	defer close(c.done)
	defer close(c.frames)
	sc := bufio.NewScanner(c.resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var fr sseFrame
	set := false
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, ":"):
			fr.Comment, set = strings.TrimPrefix(line, ":"), true
		case strings.HasPrefix(line, "id: "):
			fr.ID, set = strings.TrimPrefix(line, "id: "), true
		case strings.HasPrefix(line, "event: "):
			fr.Event, set = strings.TrimPrefix(line, "event: "), true
		case strings.HasPrefix(line, "data: "):
			if fr.Data != "" {
				fr.Data += "\n" // SSE reassembly of multi-line data
			}
			fr.Data += strings.TrimPrefix(line, "data: ")
			set = true
		case line == "":
			if set {
				// Abortable: a stalled consumer must never wedge the
				// parser (and through it, the connection teardown).
				select {
				case c.frames <- fr:
				case <-c.ctx.Done():
					return
				}
			}
			fr, set = sseFrame{}, false
		}
	}
}

// abort disconnects; the parse goroutine unwinds itself.
func (c *sseClient) abort() { c.once.Do(func() { c.cancel() }) }

// close disconnects and waits (bounded) for the parser to finish before
// the body is closed, so Close never races an in-flight Read.
func (c *sseClient) close(t *testing.T) {
	t.Helper()
	c.abort()
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		t.Error("sse client did not unwind after abort")
	}
	_ = c.resp.Body.Close()
}

// next returns the next frame or fails after d; a closed stream fails.
func (c *sseClient) next(t *testing.T, d time.Duration) sseFrame {
	t.Helper()
	select {
	case fr, ok := <-c.frames:
		if !ok {
			t.Fatal("stream ended before the expected frame")
		}
		return fr
	case <-time.After(d):
		t.Fatal("timed out waiting for a frame")
		return sseFrame{}
	}
}

// waitEnd waits for the stream to end (EOF closes the frames channel).
func (c *sseClient) waitEnd(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case _, ok := <-c.frames:
		if ok {
			t.Fatal("expected stream end, got another frame")
		}
	case <-time.After(d):
		t.Fatal("timed out waiting for stream end")
	}
}

// nextData returns the next non-comment frame within a bounded wall-clock
// budget: on a heartbeating stream the interleaved ": ping" comment frames
// are skipped (per-frame budgets would be endlessly renewed by the 20ms
// heartbeat, so the total wait is capped by the wall clock).
func (c *sseClient) nextData(t *testing.T, within time.Duration) sseFrame {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		fr := c.next(t, time.Until(deadline))
		if fr.Comment == "" {
			return fr
		}
	}
	t.Fatal("timed out waiting for a data frame (only heartbeats arrived)")
	return sseFrame{}
}

// TestSSEFramingHelloAndEvents pins the wire shape: headers, the hello
// position frame, event/id/data lines, and the default "message" name.
func TestSSEFramingHelloAndEvents(t *testing.T) {
	b := NewBus(BusOptions{})
	srv := newServer(t, NewHub(b))

	c := openStream(t, srv, "", "", "")
	hello := c.next(t, 5*time.Second)
	if hello.ID != "0" || hello.Event != sseEventHello || hello.Data != `{"seq":0}` {
		t.Fatalf("hello = %+v", hello)
	}

	b.Publish(topicA, "changed", []byte(`{"n":1}`))
	ev := c.next(t, 5*time.Second)
	if ev.ID != "1" || ev.Event != "changed" || ev.Data != `{"n":1}` {
		t.Fatalf("event frame = %+v", ev)
	}

	b.Publish(topicA, "", []byte(`{"n":2}`)) // "" → default message event
	msg := c.next(t, 5*time.Second)
	if msg.ID != "2" || msg.Event != "" || msg.Data != `{"n":2}` {
		t.Fatalf("message frame = %+v (the event line must be omitted for the default name)", msg)
	}
	if cc := c.resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("cache-control = %q", cc)
	}
}

// TestSSEMultiLineDataReassembles: a payload containing newlines is framed
// as multiple data: lines and reassembles byte-exact on the client.
func TestSSEMultiLineDataReassembles(t *testing.T) {
	b := NewBus(BusOptions{})
	srv := newServer(t, NewHub(b))

	c := openStream(t, srv, "", "", "")
	c.next(t, 5*time.Second) // hello

	want := "{\"a\":1}\n\"line2\"\n{\"b\":2}"
	b.Publish(topicA, "changed", []byte(want))
	if got := c.next(t, 5*time.Second).Data; got != want {
		t.Fatalf("reassembled data = %q, want %q", got, want)
	}
}

// TestSSEResumeWithLastEventID: drop a stream, reconnect with the last
// seen id (header on EventSource reconnects, query param on the first
// connect after List) and the window fills the gap exactly.
func TestSSEResumeWithLastEventID(t *testing.T) {
	b := NewBus(BusOptions{})
	srv := newServer(t, NewHub(b))

	for i := 0; i < 5; i++ {
		b.Publish(topicA, "changed", nil)
	}

	c1 := openStream(t, srv, "", "", "")
	if hello := c1.next(t, 5*time.Second); hello.ID != "5" {
		t.Fatalf("fresh hello id = %s, want 5 (head)", hello.ID)
	}
	b.Publish(topicA, "changed", nil) // 6
	b.Publish(topicA, "changed", nil) // 7
	if ev := c1.next(t, 5*time.Second); ev.ID != "6" {
		t.Fatalf("live event id = %s, want 6", ev.ID)
	}
	c1.abort()
	<-c1.done

	// Reconnect claiming only seq 5 (the stream dropped before 6 arrived):
	// the window replays 6,7 exactly once.
	c2 := openStream(t, srv, "5", "", "")
	if hello := c2.next(t, 5*time.Second); hello.ID != "5" {
		t.Fatalf("resume hello id = %s, want 5 (the cursor the client presented)", hello.ID)
	}
	for _, want := range []string{"6", "7"} {
		if ev := c2.next(t, 5*time.Second); ev.ID != want {
			t.Fatalf("replay event id = %s, want %s", ev.ID, want)
		}
	}
	c2.abort()
	<-c2.done

	// Reconnect from the query parameter (first connect after List),
	// already caught up to 7: nothing replayed, live continues at 8.
	c3 := openStream(t, srv, "", "last_event_id=7", "")
	if hello := c3.next(t, 5*time.Second); hello.ID != "7" {
		t.Fatalf("caught-up hello id = %s, want 7", hello.ID)
	}
	b.Publish(topicA, "changed", nil) // 8
	if ev := c3.next(t, 5*time.Second); ev.ID != "8" {
		t.Fatalf("live event id = %s, want 8", ev.ID)
	}
}

// TestSSEPreStreamErrors pins the typed refusals that answer normal HTTP
// errors before any stream byte: unusable cursors (422) and cursors the
// window cannot honor (409 OBSERVATION_STALE — rolled past, or ahead of
// the head, the restart mark). The envelope is the API error shape.
func TestSSEPreStreamErrors(t *testing.T) {
	b := NewBus(BusOptions{History: 8})
	srv := newServer(t, NewHub(b))
	for i := 0; i < 20; i++ {
		b.Publish(topicA, "changed", nil)
	} // window holds 13..20

	cases := []struct {
		name   string
		method string
		id     string
		status int
		code   string
	}{
		{"cursor below window", http.MethodGet, "5", http.StatusConflict, string(errs.CodeObservationStale)},
		{"cursor ahead of head", http.MethodGet, "100", http.StatusConflict, string(errs.CodeObservationStale)},
		{"cursor not a number", http.MethodGet, "garbage", http.StatusUnprocessableEntity, string(errs.CodeSchemaInvalid)},
		{"cursor absurdly long", http.MethodGet, strings.Repeat("9", 33), http.StatusUnprocessableEntity, string(errs.CodeSchemaInvalid)},
		// 405 METHOD_NOT_ALLOWED carries the Allow header: a method-level
		// refusal is not an "unsupported capability" (422).
		{"wrong method", http.MethodPost, "", http.StatusMethodNotAllowed, string(errs.CodeMethodNotAllowed)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, srv.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Last-Event-ID", tc.id)
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatalf("do: %v", err)
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tc.status {
				t.Fatalf("status = %d body %s, want %d", resp.StatusCode, body, tc.status)
			}
			var env struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(body, &env); err != nil {
				t.Fatalf("envelope %s: %v", body, err)
			}
			if env.Error.Code != tc.code {
				t.Fatalf("error code = %q, want %q", env.Error.Code, tc.code)
			}
			if tc.method == http.MethodPost && resp.Header.Get("Allow") != http.MethodGet {
				t.Fatalf("Allow = %q, want GET", resp.Header.Get("Allow"))
			}
		})
	}
	if n := b.subscriberCount(); n != 0 {
		t.Fatalf("SubscriberCount = %d, want 0 (refused streams must not register)", n)
	}
}

// TestSSESlowClientResynced: a subscriber that stops consuming is cut with
// an in-band resync frame while publishing keeps succeeding.
func TestSSESlowClientResynced(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)
	hub.Buffer = 2
	srv := newServer(t, hub)

	c := openStream(t, srv, "", "", "")
	if hello := c.next(t, 5*time.Second); hello.Event != sseEventHello {
		t.Fatalf("first frame = %+v, want hello", hello)
	}

	// The client never reads another frame; the publish storm outruns the
	// bounded queue many times over.
	const published = 10000
	for i := 0; i < published; i++ {
		b.Publish(topicA, "changed", nil)
	}
	if head := b.head(); head != published {
		t.Fatalf("head = %d, want %d (publishing was slowed)", head, published)
	}

	for {
		select {
		case fr, ok := <-c.frames:
			if !ok {
				t.Fatal("stream ended without a resync frame")
			}
			if fr.Event != sseEventResync {
				continue
			}
			if !strings.Contains(fr.Data, `"reason":"`+ResyncBufferOverflow+`"`) {
				t.Fatalf("resync data = %s", fr.Data)
			}
			last, err := strconv.ParseUint(fr.ID, 10, 64)
			if err != nil || last == 0 || last >= published {
				t.Fatalf("resync id = %q (err %v) — must be the exact continuation point", fr.ID, err)
			}
			// The connection closes right after the resync frame.
			c.waitEnd(t, 5*time.Second)
			if n := b.subscriberCount(); n != 0 {
				t.Fatalf("SubscriberCount = %d, want 0 after resync", n)
			}
			return
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for the resync frame")
		}
	}
}

// TestSSEWriteTimeout: a client that reads the hello frame and then stops
// reading must be cut by the per-frame write deadline mid-payload — the
// hub returns, the stream ends, the subscription is released.
func TestSSEWriteTimeout(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)
	hub.WriteTimeout = 200 * time.Millisecond
	srv := newServer(t, hub)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	// Read exactly the hello frame, then stop reading entirely.
	br := bufio.NewReader(resp.Body)
	hello, err := readRawFrame(br)
	if err != nil || !strings.Contains(strings.Join(hello, "\n"), "event: "+sseEventHello) {
		t.Fatalf("hello frame = %v (err %v)", hello, err)
	}

	// One frame far larger than any socket buffer pair: the server write
	// blocks and the deadline must cut it mid-flight.
	payload := bytes.Repeat([]byte("a"), 32<<20)
	b.Publish(topicA, "changed", payload)
	time.Sleep(1 * time.Second) // the 200ms deadline fires while we read nothing

	copied, err := io.Copy(io.Discard, resp.Body)
	if err != nil {
		t.Logf("copy ended with %v (RST after an aborted frame is fine)", err)
	}
	if copied >= int64(len(payload)) {
		t.Fatalf("client drained the whole %d-byte frame; the write deadline never fired", len(payload))
	}
	// naslo-a6b6:io.Copy 返回只证明客户端侧流尽(EOF/RST);服务端 handler
	// goroutine 的 defer sub.Close() 是异步拆除,与本断言没有任何同步边,
	// -race+负载下立即断言会与拆除竞速。改有界 deadline 轮询等待异步拆除
	// 完成——轮询是等待异步完成而非掩盖;断言语义不变:预算内最终必须
	// 归零,不归零(订阅真的泄漏)照常红。
	waitSubscribers(t, b, 0, 2*time.Second, "after the timed-out stream")
}

// TestSSEWriteTimeoutCountWaitsForTeardown pins the naslo-a6b6 race with
// controlled sequencing instead of racing the real 200ms window under
// -race+load: the client-side end of a timed-out stream (all that io.Copy
// returning proves) has no ordering edge with the serving goroutine's
// deferred sub.Close(). cutWriter substitutes the deadline cut (the same
// os.ErrDeadlineExceeded a SetWriteDeadline expiry yields) and parks the
// handler at the "cut delivered, teardown not started" anchor, so the old
// assert-immediately shape fails deterministically — the bounded poll the
// fix ships waits for the async teardown without masking anything.
func TestSSEWriteTimeoutCountWaitsForTeardown(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)

	cut := make(chan error)
	anchored := make(chan struct{})
	proceed := make(chan struct{})
	w := &cutWriter{cut: cut, anchored: anchored, proceed: proceed}

	served := make(chan struct{})
	go func() {
		defer close(served)
		hub.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/events", nil))
	}()

	// hello 出站后 handler 停在下一帧 Write 的割断点上,订阅在册。
	waitSubscribers(t, b, 1, 5*time.Second, "while the stream is parked on the cut")

	// 发布一帧,让 handler 立刻走到数据帧 Write;帧体大小与窗口无关——
	// 割断是注入的(与 200ms 真实竞速解耦),不是概率复现。
	b.Publish(topicA, "changed", bytes.Repeat([]byte("a"), 1<<20))

	// 写超时等价的割断指令;handler 吃下错误后停在锚点——此刻客户端侧
	// 必然已见流尽(票面:io.Copy 返回只证明客户端侧 EOF/RST),而服务端
	// 拆除(sub.Close → 注销)尚未开始。
	cut <- os.ErrDeadlineExceeded
	<-anchored

	// naslo-a6b6 红锚点(修复前实录,逐字):旧形状在 <-anchored 后立即
	// 断言 SubscriberCount == 0,与未完成的异步拆除竞速——订阅仍在册,
	// -race 与非 -race 下各 5/5 确定性红。修复形状:放行真实拆除后有界
	// 轮询,断言语义不变——预算内最终必须归零。
	close(proceed)
	waitSubscribers(t, b, 0, 2*time.Second, "after the timed-out stream")

	select {
	case <-served:
	case <-time.After(5 * time.Second):
		t.Fatal("ServeHTTP did not return after the cut was released")
	}
}

// waitSubscribers 有界轮询 subscriberCount(naslo-a6b6):服务端拆除在
// handler goroutine 的 defer sub.Close() 里异步完成,客户端侧流尽(EOF/RST)
// 与它没有任何同步边。轮询是等待异步完成而非掩盖;预算耗尽仍不就位 =
// 拆除真的丢失,照常红,绝不放行泄漏的订阅。
func waitSubscribers(t *testing.T, b *Bus, want int, within time.Duration, context string) {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		if n := b.subscriberCount(); n == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("SubscriberCount = %d, want %d %s (waited %s for the async teardown)",
				b.subscriberCount(), want, context, within)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// cutWriter 替身(naslo-a6b6 红):hello 帧照常出站;下一帧 Write 在测试的
// 割断指令上停车——先吃下 deadline 等价错误,在「错误已定、拆除未始」的
// 锚点向测试发信号,测试断言完才放行。被替身的是被写超时割断的那次帧写:
// 割断注入后,「客户端侧流已尽、服务端拆除未完成」的窗口由调度概率变成
// 受控定序。
type cutWriter struct {
	cut       <-chan error    // 测试注入的割断(与 SetWriteDeadline 到期同款错误)
	anchored  chan<- struct{} // 已吃下割断、停在被放行前
	proceed   <-chan struct{} // 测试放行:Write 返回割断错误,handler 进入真实拆除
	helloDone bool            // 仅由服务 goroutine 触碰
}

func (w *cutWriter) Header() http.Header { return http.Header{} }
func (w *cutWriter) WriteHeader(int)     {}
func (w *cutWriter) Flush()              {} // http.Flusher:ResponseController.Flush 需要它
// cutWriter 替身的是真实 TCP 连接(deadline 能力健全,割断发生在 Write 上),
// 所以 SetWriteDeadline 必须成功臂装——naslo-1h86 起 deadline 臂装失败即终流,
// 无 deadline 能力的替身会在 hello 帧前被拒绝,替身就不再替到目标行为。
func (w *cutWriter) SetWriteDeadline(time.Time) error { return nil }
func (w *cutWriter) Write(p []byte) (int, error) {
	if !w.helloDone {
		w.helloDone = true
		return len(p), nil // hello 帧照常出站
	}
	err := <-w.cut
	w.anchored <- struct{}{}
	<-w.proceed
	return 0, err
}

// TestSSESessionCloseEndsStream: the stream tagged with a session id ends
// when CloseSession fires (the M1 hook), others keep flowing.
func TestSSESessionCloseEndsStream(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)
	srv := newServer(t, hub)

	c := openStream(t, srv, "", "", "sess-42")
	c.next(t, 5*time.Second) // hello
	other := openStream(t, srv, "", "", "sess-other")
	other.next(t, 5*time.Second) // hello

	if n := hub.CloseSession("sess-42"); n != 1 {
		t.Fatalf("CloseSession = %d, want 1", n)
	}
	// 2026-10-06 契约修正:拆流先给 in-band 的 resync 帧再关连接
	// (客户端据此重读状态重新鉴权,不盲连)。
	if fr := c.next(t, 5*time.Second); fr.Event != "resync" {
		t.Fatalf("terminal frame = %+v, want resync", fr)
	}
	c.waitEnd(t, 5*time.Second)
	if n := hub.CloseSession("sess-42"); n != 0 {
		t.Fatalf("second CloseSession = %d, want 0", n)
	}
	b.Publish(topicA, "changed", nil)
	if fr := other.next(t, 5*time.Second); fr.ID != "1" {
		t.Fatalf("untouched session got frame %+v", fr)
	}
}

// TestSSEPrincipalCloseEndsStream: with PrincipalOf set, each stream rides
// its principal id; ClosePrincipalStreams ends the principal's stream
// (in-band resync + close — the session dimension's exact contract) while
// other principals' and untagged streams keep flowing(README §4.3:149
// 用户禁用立即关闭活动流)。The empty principal is never a wildcard.
func TestSSEPrincipalCloseEndsStream(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)
	hub.PrincipalOf = func(r *http.Request) string { return r.URL.Query().Get("principal") }
	srv := newServer(t, hub)

	c := openStream(t, srv, "", "principal=p1", "")
	c.next(t, 5*time.Second) // hello
	other := openStream(t, srv, "", "principal=p2", "")
	other.next(t, 5*time.Second) // hello
	untagged := openStream(t, srv, "", "", "")
	untagged.next(t, 5*time.Second) // hello — query 缺 principal → 未打标

	if n := hub.ClosePrincipalStreams(""); n != 0 {
		t.Fatalf(`ClosePrincipalStreams("") = %d, want 0`, n)
	}

	if n := hub.ClosePrincipalStreams("p1"); n != 1 {
		t.Fatalf("ClosePrincipalStreams(p1) = %d, want 1", n)
	}
	// 拆流先给 in-band 的 resync 帧再关连接(与会话维度同款契约)。
	if fr := c.next(t, 5*time.Second); fr.Event != "resync" {
		t.Fatalf("terminal frame = %+v, want resync", fr)
	}
	c.waitEnd(t, 5*time.Second)
	if n := hub.ClosePrincipalStreams("p1"); n != 0 {
		t.Fatalf("second ClosePrincipalStreams(p1) = %d, want 0", n)
	}
	b.Publish(topicA, "changed", nil)
	if fr := other.next(t, 5*time.Second); fr.ID != "1" {
		t.Fatalf("other principal's stream got frame %+v", fr)
	}
	if fr := untagged.next(t, 5*time.Second); fr.ID != "1" {
		t.Fatalf("untagged stream got frame %+v", fr)
	}
}

// TestSSESessionProbeEndsExpiredStream pins the session-liveness leg
// (naslo-g9yb): expiry in the session domain is lazy — only the next HTTP
// request's Resolve would observe it, so a stream that goes quiet must
// still die with its session. With SessionProbe injected, a probe refusal
// ends the stream with the terminal resync frame (reason "session
// expired", id = the exact continuation point of what this socket already
// wrote) while a probe-passing stream on the same hub keeps flowing; the
// probe is keyed by the subscription's session tag. A probe that cannot
// decide yet (returns nil) keeps the stream — the cadence retries.
func TestSSESessionProbeEndsExpiredStream(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)
	hub.Heartbeat = 20 * time.Millisecond
	var probeMu sync.Mutex
	probed := map[string]int{}
	expired := false // sess-dead 的会话在流中途到期(惰性判定由探针发现)
	hub.SessionProbe = func(sessionID string) error {
		probeMu.Lock()
		probed[sessionID]++
		dead := sessionID == "sess-dead" && expired
		probeMu.Unlock()
		if dead {
			return errs.E(errs.CodeUnauthorized, "session expired")
		}
		return nil
	}
	srv := newServer(t, hub)

	dead := openStream(t, srv, "", "", "sess-dead")
	if hello := dead.next(t, 5*time.Second); hello.Event != sseEventHello {
		t.Fatalf("dead-session hello = %+v", hello)
	}
	live := openStream(t, srv, "", "", "sess-live")
	if hello := live.next(t, 5*time.Second); hello.Event != sseEventHello {
		t.Fatalf("live-session hello = %+v", hello)
	}

	// 到期前事件先到:续传点必须钉在已写出的最后一帧,不回卷。
	b.Publish(topicA, "changed", []byte(`{"n":1}`))
	if fr := dead.nextData(t, 5*time.Second); fr.ID != "1" {
		t.Fatalf("dead stream pre-expiry frame = %+v, want event 1", fr)
	}

	// 会话到期(探针翻脸):有界墙钟预算内等终止 resync 帧(心跳注释帧
	// 由 nextData 跳过),随后连接关闭;存活会话的流不受牵连,照常收帧。
	probeMu.Lock()
	expired = true
	probeMu.Unlock()
	terminal := dead.nextData(t, 5*time.Second)
	if terminal.Event != sseEventResync {
		t.Fatalf("frame after expiry = %+v, want terminal resync", terminal)
	}
	if !strings.Contains(terminal.Data, `"reason":"session expired"`) {
		t.Fatalf("resync data = %s, want reason \"session expired\"", terminal.Data)
	}
	if terminal.ID != "1" {
		t.Fatalf("resync id = %q, want 1 (the exact continuation point)", terminal.ID)
	}
	dead.waitEnd(t, 5*time.Second)
	waitSubscribers(t, b, 1, 2*time.Second, "after the expired-session stream")

	probeMu.Lock()
	deadProbes, liveProbes := probed["sess-dead"], probed["sess-live"]
	probeMu.Unlock()
	if deadProbes == 0 || liveProbes == 0 {
		t.Fatalf("probe keyed by %v, want both subscription session tags probed", probed)
	}

	b.Publish(topicA, "changed", []byte(`{"n":2}`))
	// live 流先补读到期的 event 1,再收 event 2(探针拒绝不跨会话泄漏)。
	if fr := live.nextData(t, 5*time.Second); fr.ID != "1" {
		t.Fatalf("live stream catch-up frame = %+v, want event 1", fr)
	}
	if fr := live.nextData(t, 5*time.Second); fr.ID != "2" {
		t.Fatalf("live stream frame = %+v, want event 2 (probe refusal must not leak across sessions)", fr)
	}
	if n := hub.CloseSession("sess-live"); n != 1 {
		t.Fatalf("CloseSession(live) = %d, want 1", n)
	}
	if fr := live.nextData(t, 5*time.Second); fr.Event != sseEventResync {
		t.Fatalf("live stream terminal = %+v, want resync (revocation leg intact)", fr)
	}
}

// TestSSEHeartbeat: idle streams emit id-less comment frames so dead
// sockets meet the write deadline and intermediaries stay open.
func TestSSEHeartbeat(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)
	hub.Heartbeat = 20 * time.Millisecond
	srv := newServer(t, hub)

	c := openStream(t, srv, "", "", "")
	pings := 0
	deadline := time.After(2 * time.Second)
	for pings < 3 {
		select {
		case fr, ok := <-c.frames:
			if !ok {
				t.Fatal("stream ended unexpectedly")
			}
			if fr.Comment != "" {
				pings++
				if fr.ID != "" || fr.Event != "" || fr.Data != "" {
					t.Fatalf("heartbeat frame carries other fields: %+v", fr)
				}
			}
		case <-deadline:
			t.Fatalf("got %d heartbeats in 2s, want >=3", pings)
		}
	}
}

// TestSSETopicsParam: the topics query parameter scopes a stream.
func TestSSETopicsParam(t *testing.T) {
	b := NewBus(BusOptions{})
	srv := newServer(t, NewHub(b))

	c := openStream(t, srv, "", "topics="+string(topicB), "")
	c.next(t, 5*time.Second) // hello
	b.Publish(topicA, "changed", nil)
	b.Publish(topicB, "changed", nil)
	if fr := c.next(t, 5*time.Second); fr.ID != "2" || fr.Event != "changed" {
		t.Fatalf("first delivered frame = %+v, want only the topicB event (seq 2)", fr)
	}
	select {
	case fr := <-c.frames:
		t.Fatalf("unexpected frame %+v (topicA must not reach a scoped stream)", fr)
	case <-time.After(100 * time.Millisecond):
	}
}

// TestSSEHandlerPanicContained: a panic anywhere in one stream's serving
// path is recovered, ends that connection and releases its subscription —
// the hub and the test goroutine survive.
func TestSSEHandlerPanicContained(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)

	served := make(chan struct{})
	go func() {
		defer close(served)
		hub.ServeHTTP(&panicWriter{}, httptest.NewRequest(http.MethodGet, "/events", nil))
	}()
	select {
	case <-served:
	case <-time.After(5 * time.Second):
		t.Fatal("ServeHTTP did not return — panic was not contained")
	}
	if n := b.subscriberCount(); n != 0 {
		t.Fatalf("SubscriberCount = %d, want 0 (panicked stream left its subscription registered)", n)
	}
	// The hub is still fully usable.
	srv := newServer(t, hub)
	c := openStream(t, srv, "", "", "")
	if hello := c.next(t, 5*time.Second); hello.Event != sseEventHello {
		t.Fatalf("hello = %+v", hello)
	}
}

// panicWriter panics on the first Flush — any unexpected handler panic.
type panicWriter struct{}

func (w *panicWriter) Header() http.Header         { return http.Header{} }
func (w *panicWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *panicWriter) WriteHeader(int)             {}
func (w *panicWriter) Flush()                      { panic("flush boom") }

// readRawFrame reads one SSE frame as raw lines (used where the test must
// control socket reads exactly).
func readRawFrame(br *bufio.Reader) ([]string, error) {
	var lines []string
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return lines, err
		}
		line = strings.TrimRight(line, "\n")
		if line == "" {
			return lines, nil
		}
		lines = append(lines, line)
	}
}

// TestSSEEventFilterGatesPerPrincipal pins the per-subscription visibility
// hook (naslo-x61j): EventFilter is keyed by the subscription's principal
// tag; a filtered-out event reaches neither the live stream of an
// unauthorized subscriber nor its Last-Event-ID replay, while authorized
// subscribers receive it in publish order. The gate decision is the
// assembly's; the hub only routes it per subscription.
func TestSSEEventFilterGatesPerPrincipal(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)
	hub.PrincipalOf = func(r *http.Request) string { return r.URL.Query().Get("principal") }
	// 门:topicA 对 "denied" 不可见,其余可见(含另一通道)。
	hub.EventFilter = func(principalID string, ev Event) bool {
		if ev.Topic == topicA && principalID == "denied" {
			return false
		}
		return true
	}
	srv := newServer(t, hub)

	allowed := openStream(t, srv, "", "principal=allowed", "")
	allowed.next(t, 5*time.Second) // hello
	denied := openStream(t, srv, "", "principal=denied", "")
	denied.next(t, 5*time.Second) // hello

	b.Publish(topicA, "changed", nil) // 1 — denied 不可见
	b.Publish(topicB, "other", nil)   // 2 — 全体可见
	if fr := allowed.next(t, 5*time.Second); fr.ID != "1" {
		t.Fatalf("allowed stream first frame = %+v, want event 1", fr)
	}
	if fr := allowed.next(t, 5*time.Second); fr.ID != "2" {
		t.Fatalf("allowed stream second frame = %+v, want event 2", fr)
	}
	// denied 的下一帧必须是 2:1 被丢弃(不是延迟),顺序仍与发布序一致。
	if fr := denied.next(t, 5*time.Second); fr.ID != "2" {
		t.Fatalf("denied stream first frame = %+v, want event 2 (event 1 must be dropped)", fr)
	}

	// 重放同门:denied 断开后,窗口里它看不见的 topicA 事件不因
	// Last-Event-ID 续传泄露。
	denied.abort()
	<-denied.done
	b.Publish(topicA, "changed", nil) // 3 — denied 不可见
	b.Publish(topicB, "other", nil)   // 4

	denied2 := openStream(t, srv, "2", "principal=denied", "")
	if fr := denied2.next(t, 5*time.Second); fr.ID != "2" {
		t.Fatalf("resume hello = %+v, want cursor 2", fr)
	}
	if fr := denied2.next(t, 5*time.Second); fr.ID != "4" {
		t.Fatalf("resume replay = %+v, want only event 4 (event 3 must not leak through replay)", fr)
	}

	allowed2 := openStream(t, srv, "2", "principal=allowed", "")
	if fr := allowed2.next(t, 5*time.Second); fr.ID != "2" {
		t.Fatalf("resume hello = %+v, want cursor 2", fr)
	}
	if fr := allowed2.next(t, 5*time.Second); fr.ID != "3" {
		t.Fatalf("allowed resume replay = %+v, want event 3", fr)
	}
	if fr := allowed2.next(t, 5*time.Second); fr.ID != "4" {
		t.Fatalf("allowed resume replay = %+v, want event 4", fr)
	}
}

// TestSSEEventFilterPanicResyncsSubscriber pins the fail-closed failure leg:
// a gate that cannot decide (panics) terminates only its own subscription
// with the terminal filter_panic resync — never a silent drop (a biased
// stream would be a lie), never the publisher or other subscribers.
func TestSSEEventFilterPanicResyncsSubscriber(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)
	hub.PrincipalOf = func(r *http.Request) string { return r.URL.Query().Get("principal") }
	hub.EventFilter = func(principalID string, ev Event) bool {
		if ev.Topic == topicA && principalID == "p1" {
			panic("visibility evidence unavailable")
		}
		return true
	}
	srv := newServer(t, hub)

	c := openStream(t, srv, "", "principal=p1", "")
	c.next(t, 5*time.Second) // hello
	other := openStream(t, srv, "", "principal=p2", "")
	other.next(t, 5*time.Second) // hello

	b.Publish(topicA, "changed", nil)
	if fr := c.next(t, 5*time.Second); fr.Event != sseEventResync {
		t.Fatalf("undecidable gate frame = %+v, want terminal resync (never a silent drop)", fr)
	}
	c.waitEnd(t, 5*time.Second)
	// 其他订阅者不受牵连:同一条发布照常到达。
	if fr := other.next(t, 5*time.Second); fr.ID != "1" {
		t.Fatalf("other subscriber lost the event: %+v", fr)
	}
}

// TestSSEWriteDeadlineUnsupportedEndsStream (naslo-1h86): a writer that
// cannot honor SetWriteDeadline must never be streamed to. The per-frame
// write deadline is the 承重墙 that a slow client never pins a connection;
// on a writer without deadline support, silently dropping the arm error
// makes every w.Write unbounded (production TCP-backed writers are not
// reachable; an assembly change would lose the protection silently). The
// deadline arm failing ends the stream: ServeHTTP returns, the subscription
// is released, and NOT ONE frame is written — streaming proceeds only under
// the write-timeout contract.
func TestSSEWriteDeadlineUnsupportedEndsStream(t *testing.T) {
	b := NewBus(BusOptions{})
	hub := NewHub(b)
	w := &noDeadlineWriter{}
	served := make(chan struct{})
	go func() {
		defer close(served)
		hub.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/events", nil))
	}()
	select {
	case <-served:
	case <-time.After(5 * time.Second):
		t.Fatal("ServeHTTP did not return on a deadline-unsupported writer (the stream must not run without the write-timeout contract)")
	}
	if n := b.subscriberCount(); n != 0 {
		t.Fatalf("SubscriberCount = %d, want 0 (deadline-unsupported stream left its subscription registered)", n)
	}
	if len(w.written) > 0 {
		t.Fatalf("frames were written without a deadline contract: %q", w.written)
	}
}

// noDeadlineWriter is an http.ResponseWriter that flushes fine but carries
// no SetWriteDeadline (http.ResponseController reports ErrNotSupported) —
// the assembly shape whose silent contract loss naslo-1h86 closes. It
// records every byte handed to it so the test can prove nothing streamed.
type noDeadlineWriter struct {
	written []byte // written by the serving goroutine; read after <-served
}

func (w *noDeadlineWriter) Header() http.Header { return http.Header{} }
func (w *noDeadlineWriter) Write(p []byte) (int, error) {
	w.written = append(w.written, p...)
	return len(p), nil
}
func (w *noDeadlineWriter) WriteHeader(int) {}
func (w *noDeadlineWriter) Flush()          {}
