package api

// events_test.go — SSE 事件端点钉测(naslo-53j.3 B 流)。
//
// 钉三件事:无 cookie/无效会话 401 信封;有效会话订阅后只收到 files、
// sharing、photos 与 notify 产品通道的事件(他通道事件被订阅过滤挡住);
// changed 帧的数据形状与预编码契约一致。总线发布是同步扇出(Publish 返回时帧已入
// 每个订阅者队列),读侧靠 scanner 阻塞取帧,不 sleep;请求带 ctx 超时,
// 断流/卡死时以明确失败收场而不是挂死。

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/events"
)

const eventsTestSession = "events-session-token"

type eventsStubSessions struct{}

func (eventsStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == eventsTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "events-test: invalid session")
}

// eventsAliveSessionProbe 是测试会话存续探针(stub:恒存活——生产装配接
// SessionStore 哈希行的只读存续判定,cmd/nasd 的 sseSessionProbe;键词
// 与订阅打标同源,即 TokenHash(cookie))。
func eventsAliveSessionProbe(string) error { return nil }

// sseFrame is one parsed text/event-stream frame (single data line — the
// payloads here are single-line JSON by the Event.Data contract).
type sseFrame struct {
	id    string
	event string
	data  string
}

// readSSEFrame scans frames until one complete frame is seen. Comment-only
// frames (heartbeats) are skipped; ok=false means the stream ended.
func readSSEFrame(t *testing.T, sc *bufio.Scanner) (sseFrame, bool) {
	t.Helper()
	fr := sseFrame{}
	saw := false
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if saw {
				return fr, true
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue // heartbeat comment frame
		}
		saw = true
		switch {
		case strings.HasPrefix(line, "id: "):
			fr.id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			fr.event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			fr.data = strings.TrimPrefix(line, "data: ")
		default:
			t.Fatalf("unexpected SSE line %q", line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("sse stream read: %v", err)
	}
	return fr, false
}

// eventsAdmitAllCoverage 是测试可见性门:覆盖本组钉测使用的全部 rootId
// 词汇(main/spc-secret;既有钉测不涉真实授权,可见性自身的钉测注入各自
// 的门)。
func eventsAdmitAllCoverage(_ context.Context, principal string) (map[string]struct{}, error) {
	if principal == "" {
		return nil, nil
	}
	return map[string]struct{}{"main": {}, "spc-secret": {}}, nil
}

func newEventsServer(t *testing.T, bus *events.Bus) (*EventsService, *httptest.Server) {
	t.Helper()
	svc, err := NewEventsService(EventsDeps{Bus: bus, Sessions: eventsStubSessions{}, TokenHash: sha256Hex, SessionProbe: eventsAliveSessionProbe,
		StorageCoverage: eventsAdmitAllCoverage})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return svc, srv
}

// TestEventsRequiresSession pins the guard: no cookie and an invalid session
// both answer 401 in the standard envelope (setup.go/files.go guard 同型).
func TestEventsRequiresSession(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	_, srv := newEventsServer(t, bus)

	resp, err := http.Get(srv.URL + "/api/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-cookie status = %d, want 401", resp.StatusCode)
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("body not an envelope: %v", err)
	}
	if env.Error.Code != errs.CodeUnauthorized {
		t.Fatalf("code = %q, want UNAUTHORIZED", env.Error.Code)
	}

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"=not-a-session")
	resp2, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid-session status = %d, want 401", resp2.StatusCode)
	}
}

// TestEventsDeliversProductTopics pins the server-selected products:
// files, sharing and Photos. A caller-supplied topic filter is ignored.
func TestEventsDeliversProductTopics(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	_, srv := newEventsServer(t, bus)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+eventsTestSession)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %q, want text/event-stream", ct)
	}

	sc := bufio.NewScanner(resp.Body)
	hello, ok := readSSEFrame(t, sc)
	if !ok || hello.event != "hello" || hello.data == "" {
		t.Fatalf("first frame = %+v ok=%v, want hello", hello, ok)
	}

	// 他通道事件(发布在前)必须被 topic 过滤挡住;files 事件经传输面同款
	// 发布器(NewBusPublisher)发布,钉发布器与端点的词汇一致性;sharing
	// 事件按域侧词汇(internal/domain/sharing/events.go 的 topic/事件名字
	// 面)发布,钉端点扩通道后的投递(naslo-rc2 ②)。
	bus.Publish(events.Topic("operation"), "operation.updated", []byte(`{}`))
	pub, err := NewBusPublisher(bus)
	if err != nil {
		t.Fatal(err)
	}
	pub.PublishFileChanged("main", "docs")
	bus.Publish(TopicSharing, "sharing.folder.created", []byte(`{"folderUid":"shf-1"}`))
	photosPub, err := NewBusPhotosChangedPublisher(bus)
	if err != nil {
		t.Fatal(err)
	}
	photosPub.PublishPhotosChanged()

	fr, ok := readSSEFrame(t, sc)
	if !ok {
		t.Fatal("stream ended before the files.changed frame")
	}
	if fr.event != filesChangedEventName {
		t.Fatalf("event = %q, want %q (a foreign-topic frame leaked)", fr.event, filesChangedEventName)
	}
	if fr.id == "" {
		t.Fatalf("files.changed frame carries no id (client resume would break): %+v", fr)
	}
	var got FileChangedEvent
	if err := json.Unmarshal([]byte(fr.data), &got); err != nil {
		t.Fatalf("files.changed data %q is not JSON: %v", fr.data, err)
	}
	if got.RootID != "main" || got.Path != "docs" {
		t.Fatalf("files.changed payload = %+v, want {main docs}", got)
	}

	sr, ok := readSSEFrame(t, sc)
	if !ok {
		t.Fatal("stream ended before the sharing.folder.created frame")
	}
	if sr.event != "sharing.folder.created" {
		t.Fatalf("event = %q, want %q (the sharing topic frame leaked)", sr.event, "sharing.folder.created")
	}
	if sr.id == "" {
		t.Fatalf("sharing frame carries no id (client resume would break): %+v", sr)
	}
	if got, want := sr.data, `{"folderUid":"shf-1"}`; got != want {
		t.Fatalf("sharing payload = %s, want %s", got, want)
	}

	pr, ok := readSSEFrame(t, sc)
	if !ok || pr.event != photosChangedEventName {
		t.Fatalf("Photos frame = %+v ok=%v, want %s", pr, ok, photosChangedEventName)
	}
	if pr.id == "" || pr.data != `{}` {
		t.Fatalf("Photos frame = %+v, want id + empty-object invalidation payload", pr)
	}
}

// TestEncodeFileChangedShape pins the pre-encoded payload: single line,
// canonical key order, root path spelled "".
func TestEncodeFileChangedShape(t *testing.T) {
	b := encodeFileChanged("main", "")
	if strings.ContainsAny(string(b), "\n") {
		t.Fatalf("payload must be single-line: %q", b)
	}
	if want := `{"rootId":"main","path":""}`; string(b) != want {
		t.Fatalf("payload = %s, want %s", b, want)
	}
}

func TestEncodePhotosChangedShape(t *testing.T) {
	b := encodePhotosChanged()
	if strings.ContainsAny(string(b), "\n") {
		t.Fatalf("payload must be single-line: %q", b)
	}
	if got, want := string(b), `{}`; got != want {
		t.Fatalf("payload = %s, want %s", got, want)
	}
}

// gateSync 是慢求值注入的确定性门闩(naslo-gu7l):布防后第一次求值进入
// 时关闭 entered 并挂起在 release 上(不 sleep——时序断言全靠 channel
// 屏障,无抖动)。连接(订阅前准备腿)在布防前完成,确保挂起的求值属于
// 发布刷新腿或重放腿。
type gateSync struct {
	entered    chan struct{}
	release    chan struct{}
	armed      atomic.Bool
	once       sync.Once
	unlockOnce sync.Once
}

func newGateSync() *gateSync {
	return &gateSync{entered: make(chan struct{}), release: make(chan struct{})}
}

func (g *gateSync) hit() {
	if !g.armed.Load() {
		return
	}
	g.once.Do(func() {
		close(g.entered)
		<-g.release
	})
}

func (g *gateSync) arm() { g.armed.Store(true) }

// unlock 幂等放行挂起的求值(t.Cleanup 兜底,失败路径不泄漏挂起腿)。
func (g *gateSync) unlock() { g.unlockOnce.Do(func() { close(g.release) }) }

// openEventsStream 连接一条已认证 SSE 流并读完 hello 帧。
func openEventsStream(t *testing.T, srv *httptest.Server, cookieValue string) *bufio.Scanner {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookieValue})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	sc := bufio.NewScanner(resp.Body)
	if fr, ok := readSSEFrame(t, sc); !ok || fr.event != "hello" {
		t.Fatalf("hello frame = %+v ok=%v, want hello", fr, ok)
	}
	return sc
}

// publishMustNotStall 断言一次总线发布在 gate 挂起期间仍能完成(naslo-gu7l
// 回归钉:可见性求值停在总线互斥量内时,操作派发/心跳腿全部停顿)。
func publishMustNotStall(t *testing.T, bus *events.Bus, gate *gateSync) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		bus.Publish(events.Topic("operation"), "operation.updated", []byte(`{}`))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a parked visibility evaluation stalled every other publish on the bus (operation dispatch and SSE heartbeats ride the same mutex)")
	}
}

// TestEventsSlowVisibilityDoesNotStallPublishes 钉活投递腿(naslo-gu7l):
// files.changed 的可见性求值挂起时,其他 topic 的并发 Publish 不得被拖住
// (claimLoop 派发前同步 publish 操作事件——总线停顿即操作派发停顿);
// 解除挂起后授权帧照常到达(非空转断言)。
func TestEventsSlowVisibilityDoesNotStallPublishes(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	gate := newGateSync()
	svc, err := NewEventsService(EventsDeps{Bus: bus, Sessions: eventsStubSessions{}, TokenHash: sha256Hex, SessionProbe: eventsAliveSessionProbe,
		StorageCoverage: func(_ context.Context, _ string) (map[string]struct{}, error) {
			gate.hit()
			return map[string]struct{}{"main": {}}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	_ = svc
	srv := httptest.NewServer(svc.Handler())
	// cleanup 先关 server 后放行 gate(LIFO):回归情形下挂起的求值持有
	// 总线互斥量,handler 的 sub.Close 等锁——必须先放行 gate 再等 server
	// 排干,否则清理期自死锁,红以全局超时挂死而非干净失败。
	t.Cleanup(srv.Close)
	t.Cleanup(gate.unlock)

	sc := openEventsStream(t, srv, eventsTestSession)

	pub, err := NewBusPublisher(bus)
	if err != nil {
		t.Fatal(err)
	}
	gate.arm()
	go func() { pub.PublishFileChanged("main", "docs") }()
	<-gate.entered // 发布前刷新腿已挂起(旧结构此刻在总线互斥量内求值)

	publishMustNotStall(t, bus, gate)

	gate.unlock()
	if fr, ok := readSSEFrame(t, sc); !ok || fr.event != filesChangedEventName {
		t.Fatalf("authorized stream frame after unlock = %+v ok=%v, want %q", fr, ok, filesChangedEventName)
	}
}

// TestEventsSlowVisibilityDoesNotStallWindowReplay 钉满窗口重放腿
// (naslo-gu7l):Last-Event-ID 续传连接期间并发 Publish 不得被拖住(旧结构
// 在 Subscribe 的互斥量内逐帧求值——满窗口 × 慢求值把总线钉死);解除后
// 重放帧照常到达,且整个满窗口重放零逐帧求值(唯一一次求值属于订阅前
// 准备腿,锁外——门闩 once 在准备腿消费,钉不住重放腿的回归,重放腿的
// 「不进互斥量求值」由本计数断言钉死)。
func TestEventsSlowVisibilityDoesNotStallWindowReplay(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	// 预热窗口:先一条锚点事件,再一批 files.changed(此刻无订阅者,零求值)。
	bus.Publish(events.Topic("operation"), "warm", []byte(`{}`))
	pub, err := NewBusPublisher(bus)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 24; i++ {
		pub.PublishFileChanged("main", fmt.Sprintf("d%d", i))
	}

	gate := newGateSync()
	var evals atomic.Int64
	svc, err := NewEventsService(EventsDeps{Bus: bus, Sessions: eventsStubSessions{}, TokenHash: sha256Hex, SessionProbe: eventsAliveSessionProbe,
		StorageCoverage: func(_ context.Context, _ string) (map[string]struct{}, error) {
			evals.Add(1)
			gate.hit()
			return map[string]struct{}{"main": {}}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	_ = svc
	srv := httptest.NewServer(svc.Handler())
	// cleanup 先关 server 后放行 gate(LIFO):理由同上——回归情形下必须
	// 先放行挂起的求值,server 才排得干,红才能干净落地。
	t.Cleanup(srv.Close)
	t.Cleanup(gate.unlock)

	// 带 Last-Event-ID: 1 续传:重放 seq 2..25。挂起的求值无论落在订阅前
	// 准备腿(新结构,锁外)还是 Subscribe 的互斥量内(旧结构),连接头
	// 都发不出去,必须异步连接。ctx 生命周期归主测试(goroutine 内
	// cancel 会在送出响应后立刻掐断流式 body)。
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	gate.arm()
	respCh := make(chan *http.Response, 1)
	go func() {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
		if err != nil {
			t.Error(err)
			return
		}
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: eventsTestSession})
		req.Header.Set("Last-Event-ID", "1")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		respCh <- resp
	}()
	<-gate.entered // 订阅前准备腿的求值已挂起(新结构它在锁外;旧结构无此腿,挂起的是 Subscribe 互斥量内的重放求值)

	publishMustNotStall(t, bus, gate)

	gate.unlock()
	resp := <-respCh
	defer func() { _ = resp.Body.Close() }()
	sc := bufio.NewScanner(resp.Body)
	if fr, ok := readSSEFrame(t, sc); !ok || fr.event != "hello" || fr.id != "1" {
		t.Fatalf("resume hello = %+v ok=%v, want cursor 1", fr, ok)
	}
	for i := 0; i < 24; i++ {
		if fr, ok := readSSEFrame(t, sc); !ok || fr.event != filesChangedEventName {
			t.Fatalf("replay frame %d = %+v ok=%v, want %q", i, fr, ok, filesChangedEventName)
		}
	}
	// 满窗口重放零逐帧求值:唯一一次求值属于订阅前准备腿(锁外)。旧结构
	// 在 Subscribe 的互斥量内逐帧求值,这里会是 1+24;任何把求值塞回锁内
	// 判定腿的回归都会撞红。
	if n := evals.Load(); n != 1 {
		t.Fatalf("coverage evaluated %d times across connect + full-window replay, want exactly 1 (the out-of-lock prepare leg)", n)
	}
}

// sha256Hex mirrors auth.TokenHashHex for test assembly (composition roots
// inject the real one; the shape is what the tests pin).
func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// TestEventsDeliversNotifyTopic pins the notify product channel
// (naslo-r7kf, architecture.md §11.3): notify.changed hints ride the
// session's stream. The payload is published with the domain-side literal
// (internal/domain/notify/events.go owns topic/event-name constants — the
// events contract pins the two sides via same-literal tests), and the test
// asserts the wire payload's key closed set is EMPTY: §11.3 keeps the
// sensitive-content list (credential material, observation tokens, file
// paths and file names — exactly what notification titles/bodies carry) off
// the SSE outbound face; clients re-read GET /api/v1/notifications for
// facts. A foreign topic stays filtered.
func TestEventsDeliversNotifyTopic(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	_, srv := newEventsServer(t, bus)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+eventsTestSession)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	sc := bufio.NewScanner(resp.Body)
	if fr, ok := readSSEFrame(t, sc); !ok || fr.event != "hello" {
		t.Fatalf("first frame = %+v ok=%v, want hello", fr, ok)
	}

	// 发布形状照 internal/domain/notify/events.go 的发布词汇(同字面量);
	// 一条他通道事件先行,钉 notify 未把端点词汇放宽成全通道。
	bus.Publish(events.Topic("operation"), "operation.updated", []byte(`{}`))
	bus.Publish(TopicNotify, "notify.changed", []byte(`{}`))

	fr, ok := readSSEFrame(t, sc)
	if !ok {
		t.Fatal("stream ended before the notify.changed frame")
	}
	if fr.event != "notify.changed" {
		t.Fatalf("event = %q, want %q (a foreign-topic frame leaked)", fr.event, "notify.changed")
	}
	if fr.id == "" {
		t.Fatalf("notify.changed frame carries no id (client resume would break): %+v", fr)
	}
	// 载荷键闭集 = 空集(§11.3 敏感清单在 SSE 出站面执法):载荷必须恰好
	// 是空对象,任何字段上线都先改这条钉测。
	if got, want := fr.data, `{}`; got != want {
		t.Fatalf("notify.changed payload = %s, want %s", got, want)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(fr.data), &keys); err != nil {
		t.Fatalf("notify.changed payload %q is not JSON: %v", fr.data, err)
	}
	if len(keys) != 0 {
		t.Fatalf("notify.changed payload key set = %v, want the empty set", keys)
	}
}

// TestEventsRevocationClosesStream pins the revocation wiring
// (architecture.md §7: 会话失效拒绝新请求并关闭对应活动流): a live
// stream tagged with the session token hash ends (RESYNC + channel close)
// when CloseSession receives the same hash — the exact call the composition
// root makes from SessionStore.OnRevoke. A different hash closes nothing.
func TestEventsRevocationClosesStream(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	svc, srv := newEventsServer(t, bus)

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: eventsTestSession})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	sc := bufio.NewScanner(resp.Body)
	if fr, ok := readSSEFrame(t, sc); !ok || fr.event != "hello" {
		t.Fatalf("hello frame = %+v ok=%v, want the initial hello", fr, ok)
	}

	// A different session's revocation must not cut this stream.
	if n := svc.CloseSession(sha256Hex("another-session")); n != 0 {
		t.Fatalf("CloseSession(other) closed %d streams, want 0", n)
	}
	// The stream's own token hash closes exactly it: the next frame is the
	// terminal resync notice and the stream ends.
	if n := svc.CloseSession(sha256Hex(eventsTestSession)); n != 1 {
		t.Fatalf("CloseSession(self) closed %d streams, want 1", n)
	}
	fr, ok := readSSEFrame(t, sc)
	if !ok {
		t.Fatalf("stream ended without a terminal resync frame")
	}
	if fr.event != "resync" {
		t.Fatalf("terminal frame event = %q, want resync", fr.event)
	}
	if _, ok := readSSEFrame(t, sc); ok {
		t.Fatalf("stream delivered beyond the terminal resync frame")
	}
}

// eventsOtherSession is the second session token for the two-principal
// stub below.
const eventsOtherSession = "events-other-session-token"

// eventsTwoPrincipalSessions resolves two cookies to two different principal
// UIDs — the minimum to pin "by principal" as distinct from "by session"
// (单主体 stub 无法区分主体维度与会话维度).
type eventsTwoPrincipalSessions struct{}

func (eventsTwoPrincipalSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	switch rawToken {
	case eventsTestSession:
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	case eventsOtherSession:
		return SessionPrincipal{UID: "u-other", Name: "other"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "events-test: invalid session")
}

// TestEventsPrincipalRevocationClosesStreams pins the principal dimension
// (README §4.3:149 用户禁用:立即拒绝全部新请求并关闭活动流;§11.2:308
// 已有流按设计关闭): each live stream rides the principal UID resolved
// from its session cookie; ClosePrincipalStreams(u-admin) — the exact call
// the composition root makes from OnRevoke's empty-tokenHash branch
// (sessions.go:695-698)— cuts that principal's stream (terminal RESYNC +
// close) and only it; the other principal's stream keeps flowing. The
// empty principal is never a wildcard(恒 0).
func TestEventsPrincipalRevocationClosesStreams(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	svc, err := NewEventsService(EventsDeps{Bus: bus, Sessions: eventsTwoPrincipalSessions{}, TokenHash: sha256Hex, SessionProbe: eventsAliveSessionProbe,
		StorageCoverage: eventsAdmitAllCoverage})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)

	open := func(cookieValue string) *bufio.Scanner {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookieValue})
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		sc := bufio.NewScanner(resp.Body)
		if fr, ok := readSSEFrame(t, sc); !ok || fr.event != "hello" {
			t.Fatalf("hello frame = %+v ok=%v, want the initial hello", fr, ok)
		}
		return sc
	}
	admin := open(eventsTestSession)
	other := open(eventsOtherSession)

	// 未知主体与空主体都关闭 0 条:两条流都不受影响。
	if n := svc.ClosePrincipalStreams("u-nobody"); n != 0 {
		t.Fatalf("ClosePrincipalStreams(unknown) = %d, want 0", n)
	}
	if n := svc.ClosePrincipalStreams(""); n != 0 {
		t.Fatalf(`ClosePrincipalStreams("") = %d, want 0`, n)
	}

	if n := svc.ClosePrincipalStreams("u-admin"); n != 1 {
		t.Fatalf("ClosePrincipalStreams(u-admin) = %d, want 1", n)
	}
	if fr, ok := readSSEFrame(t, admin); !ok || fr.event != "resync" {
		t.Fatalf("terminal frame = %+v ok=%v, want resync", fr, ok)
	}
	if _, ok := readSSEFrame(t, admin); ok {
		t.Fatal("revoked principal's stream delivered beyond the terminal resync")
	}
	if n := svc.ClosePrincipalStreams("u-admin"); n != 0 {
		t.Fatalf("second ClosePrincipalStreams(u-admin) = %d, want 0", n)
	}

	// 另一主体的流仍可读:发布一条 files.changed,只有它收到帧。
	pub, err := NewBusPublisher(bus)
	if err != nil {
		t.Fatal(err)
	}
	pub.PublishFileChanged("main", "docs")
	if fr, ok := readSSEFrame(t, other); !ok || fr.event != filesChangedEventName {
		t.Fatalf("surviving stream frame = %+v ok=%v, want %q", fr, ok, filesChangedEventName)
	}
}

// TestEventsRequiresSessionProbe 钉装配 fail-closed(naslo-g9yb):会话存续
// 复验缝缺席 = 装配错误——过期会话的活动流拆不掉是 §7 违例,缺缝的面
// 拒绝存在(TokenHash/StorageCoverage 同裁决)。
func TestEventsRequiresSessionProbe(t *testing.T) {
	if _, err := NewEventsService(EventsDeps{
		Bus:             events.NewBus(events.BusOptions{}),
		Sessions:        eventsStubSessions{},
		TokenHash:       sha256Hex,
		StorageCoverage: eventsAdmitAllCoverage,
	}); !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), "session probe") {
		t.Fatalf("missing session probe = %v, want typed internal refusal", err)
	}
}

// TestEventsSessionProbeEndsStream 钉缝的接线与词汇(naslo-g9yb):
// NewEventsService 把 SessionProbe 连到 Hub(探针以订阅打标词——TokenHash
// 后的会话哈希——被调),探针拒绝 → 流在 hello 后立即收终止 resync 帧并
// 关闭(订阅起点的复验;节律腿的行为钉在 internal/events 的
// TestSSESessionProbeEndsExpiredStream);探针放行 → 流照常投递。
func TestEventsSessionProbeEndsStream(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	var probed []string
	svc, err := NewEventsService(EventsDeps{
		Bus:       bus,
		Sessions:  eventsStubSessions{},
		TokenHash: sha256Hex,
		SessionProbe: func(sessionID string) error {
			probed = append(probed, sessionID)
			return errs.E(errs.CodeUnauthorized, "events-test: session expired")
		},
		StorageCoverage: eventsAdmitAllCoverage,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: eventsTestSession})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	sc := bufio.NewScanner(resp.Body)
	if fr, ok := readSSEFrame(t, sc); !ok || fr.event != "hello" {
		t.Fatalf("hello frame = %+v ok=%v, want the initial hello", fr, ok)
	}
	// 订阅起点复验:探针以会话哈希被调,流随即收终止 resync 并结束。
	if fr, ok := readSSEFrame(t, sc); !ok || fr.event != "resync" {
		t.Fatalf("terminal frame = %+v ok=%v, want resync", fr, ok)
	}
	if _, ok := readSSEFrame(t, sc); ok {
		t.Fatal("stream delivered beyond the terminal resync frame")
	}
	if len(probed) == 0 || probed[0] != sha256Hex(eventsTestSession) {
		t.Fatalf("probe keyed by %v, want the token hash of the session cookie", probed)
	}

	// 探针放行的流照常投递(同一缝,裁决翻转)。
	svc2, err := NewEventsService(EventsDeps{
		Bus:       bus,
		Sessions:  eventsStubSessions{},
		TokenHash: sha256Hex,
		SessionProbe: func(string) error {
			return nil
		},
		StorageCoverage: eventsAdmitAllCoverage,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv2 := httptest.NewServer(svc2.Handler())
	t.Cleanup(srv2.Close)
	req2, _ := http.NewRequest(http.MethodGet, srv2.URL+"/api/v1/events", nil)
	req2.AddCookie(&http.Cookie{Name: SessionCookieName, Value: eventsTestSession})
	resp2, err := srv2.Client().Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp2.Body.Close() }()
	sc2 := bufio.NewScanner(resp2.Body)
	if fr, ok := readSSEFrame(t, sc2); !ok || fr.event != "hello" {
		t.Fatalf("alive hello = %+v ok=%v", fr, ok)
	}
	pub, err := NewBusPublisher(bus)
	if err != nil {
		t.Fatal(err)
	}
	pub.PublishFileChanged("main", "docs")
	if fr, ok := readSSEFrame(t, sc2); !ok || fr.event != filesChangedEventName {
		t.Fatalf("alive stream frame = %+v ok=%v, want %q (probe pass must not cut the stream)", fr, ok, filesChangedEventName)
	}
}

// TestEventsFilesChangedVisibleToAuthorizedPrincipalOnly 是 naslo-x61j 的
// 回归钉:两会话其一未授权——commit 形状的 files.changed 发布后,未授权
// 流收不到该 rootId 的帧(投递前丢弃,不是延迟:后续的通道直通帧按发布
// 序到达),授权流照常收到;对任何人都不可见的 rootId 谁也收不到。
func TestEventsFilesChangedVisibleToAuthorizedPrincipalOnly(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	// 门:u-admin 仅对 "main" 可见;u-other 与 "spc-secret" 对谁都不可见。
	coverage := func(_ context.Context, principal string) (map[string]struct{}, error) {
		if principal == "u-admin" {
			return map[string]struct{}{"main": {}}, nil
		}
		return nil, nil
	}
	svc, err := NewEventsService(EventsDeps{Bus: bus, Sessions: eventsTwoPrincipalSessions{}, TokenHash: sha256Hex, SessionProbe: eventsAliveSessionProbe,
		StorageCoverage: coverage})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)

	open := func(cookieValue string) (*bufio.Scanner, context.CancelFunc) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookieValue})
		resp, err := srv.Client().Do(req)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		sc := bufio.NewScanner(resp.Body)
		if fr, ok := readSSEFrame(t, sc); !ok || fr.event != "hello" {
			t.Fatalf("hello frame = %+v ok=%v, want the initial hello", fr, ok)
		}
		return sc, cancel
	}
	admin, cancelAdmin := open(eventsTestSession)
	defer cancelAdmin()
	other, cancelOther := open(eventsOtherSession)
	defer cancelOther()

	pub, err := NewBusPublisher(bus)
	if err != nil {
		t.Fatal(err)
	}
	photosPub, err := NewBusPhotosChangedPublisher(bus)
	if err != nil {
		t.Fatal(err)
	}
	pub.PublishFileChanged("main", "docs")       // 仅 u-admin 可见
	pub.PublishFileChanged("spc-secret", "docs") // 无人可见
	photosPub.PublishPhotosChanged()             // 通道直通(无逐主体事实)

	// 授权流:files.changed(main) → photos.changed;secret 帧被丢弃。
	fr, ok := readSSEFrame(t, admin)
	if !ok || fr.event != filesChangedEventName {
		t.Fatalf("authorized stream frame = %+v ok=%v, want %q", fr, ok, filesChangedEventName)
	}
	var got FileChangedEvent
	if err := json.Unmarshal([]byte(fr.data), &got); err != nil || got.RootID != "main" {
		t.Fatalf("authorized payload = %+v err=%v, want {main …}", got, err)
	}
	if fr, ok := readSSEFrame(t, admin); !ok || fr.event != photosChangedEventName {
		t.Fatalf("authorized next frame = %+v ok=%v, want %q (the invisible frame must be dropped, not delayed)", fr, ok, photosChangedEventName)
	}

	// 未授权流:两条 files.changed 都收不到,下一帧是 photos.changed。
	if fr, ok := readSSEFrame(t, other); !ok || fr.event != photosChangedEventName {
		t.Fatalf("unauthorized stream frame = %+v ok=%v, want %q (x61j: path facts of an unauthorized root must not reach this stream)", fr, ok, photosChangedEventName)
	}
}

// TestEventsFilesChangedGateLegs 白盒钉可见性门拆腿后的全部语义
// (naslo-gu7l):他通道直通且不求值;快照缺席(未准备/证据失效)没有
// 授权词形(fail-closed);订阅前准备一次求值入快照;锁内判定只查表
// (重复判定不求值);发布前刷新逐主体一次求值;求值失败——订阅前腿
// typed 拒绝、发布前腿 Poison 该主体并使快照失效(绝不以旧证据投递);
// 载荷不可解码 panic——由总线的 safeFilter 收敛为本订阅的 filter_panic
// 终止 resync,绝不投递、绝不静默吞。
func TestEventsFilesChangedGateLegs(t *testing.T) {
	var calls int
	coverage := func(_ context.Context, principal string) (map[string]struct{}, error) {
		calls++
		switch {
		case principal == "u-err":
			return nil, errs.E(errs.CodeInternal, "visibility evidence channel broken")
		case principal == "u-admin":
			return map[string]struct{}{"main": {}}, nil
		}
		return nil, nil
	}
	svc, err := NewEventsService(EventsDeps{
		Bus:             events.NewBus(events.BusOptions{}),
		Sessions:        eventsStubSessions{},
		TokenHash:       sha256Hex,
		SessionProbe:    eventsAliveSessionProbe,
		StorageCoverage: coverage,
	})
	if err != nil {
		t.Fatal(err)
	}
	filesFrame := events.Event{Topic: TopicFiles, Name: filesChangedEventName, Data: []byte(`{"rootId":"main","path":"docs"}`)}
	secretFrame := events.Event{Topic: TopicFiles, Name: filesChangedEventName, Data: []byte(`{"rootId":"spc-secret","path":""}`)}
	emptyRootFrame := events.Event{Topic: TopicFiles, Name: filesChangedEventName, Data: []byte(`{}`)}
	badDataFrame := events.Event{Topic: TopicFiles, Name: filesChangedEventName, Data: []byte(`not-json`)}

	// 他通道直通,不求值(载荷无逐主体事实)。
	if !svc.fileChangedVisible("u-anyone", events.Event{Topic: TopicSharing, Name: "sharing.folder.created", Data: []byte(`{}`)}) {
		t.Fatal("foreign-topic frame must pass the gate untouched")
	}
	// 快照缺席:未准备的主体没有授权词形,fail-closed 且不求值。
	if svc.fileChangedVisible("u-nobody", filesFrame) {
		t.Fatal("a principal with no prepared evidence must not receive files.changed")
	}
	// 订阅前准备:一次求值入快照。
	if err := svc.prepareVisibility("u-admin"); err != nil {
		t.Fatalf("prepareVisibility(u-admin) = %v, want nil", err)
	}
	if calls != 1 {
		t.Fatalf("coverage evaluator called %d times after prepare, want 1", calls)
	}
	if !svc.fileChangedVisible("u-admin", filesFrame) || svc.fileChangedVisible("u-admin", secretFrame) {
		t.Fatal("per-root visibility verdict is wrong")
	}
	// 未打标主体:无授权词形,fail-closed 且不求值。
	if svc.fileChangedVisible("", filesFrame) {
		t.Fatal("untagged principal must never receive files.changed")
	}
	// 空 rootId:无授权词形,fail-closed 且不求值。
	if svc.fileChangedVisible("u-admin", emptyRootFrame) {
		t.Fatal("a rootless files.changed frame has no authorization word and must be dropped")
	}
	// 锁内判定只查表:重复判定不触发求值。
	_ = svc.fileChangedVisible("u-admin", filesFrame)
	if calls != 1 {
		t.Fatalf("in-lock verdict consulted the evaluator (%d calls, want 1)", calls)
	}
	// 发布前刷新:逐非空主体一次求值(去重在总线侧,这里钉逐主体语义)。
	_ = svc.refreshVisibility(filesFrame, []string{"u-admin", "u-other", ""})
	if calls != 3 {
		t.Fatalf("refresh evaluated %d times, want 3 (once per non-empty principal)", calls)
	}
	// 发布前求值失败:Poison 该主体 + 快照失效——绝不以旧证据投递。
	res := svc.refreshVisibility(filesFrame, []string{"u-err"})
	if res.Poison["u-err"] != visibilityGateResyncReason {
		t.Fatalf("refresh poison = %q, want %q", res.Poison["u-err"], visibilityGateResyncReason)
	}
	if svc.fileChangedVisible("u-err", filesFrame) {
		t.Fatal("a dropped snapshot must not keep serving stale coverage")
	}
	// 订阅前求值失败:typed 拒绝(流在订阅前被拒,绝不带半开的门进流)。
	if err := svc.prepareVisibility("u-err"); err == nil {
		t.Fatal("a broken evidence channel must refuse the subscription (never stream half-admitted)")
	}
	// 载荷不可解码:panic = 订阅终止 resync(诚实),绝不投递。
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("an undecodable payload must terminate the subscription (never deliver, never silently drop)")
			}
		}()
		svc.fileChangedVisible("u-admin", badDataFrame)
	}()
}

// TestEventsVisibilityFailureResyncsPrincipalStreams 钉端到端 fail-closed
// 传播(naslo-gu7l 拆腿后的等价语义):流建立后证据通道失效——发布前的
// 刷新失败终止该主体(对 files 通道有订阅的)全部订阅,terminal resync
// 的 reason 是 visibility gate unavailable;另一主体的求值通道健全,同
// 一次发布照常收到帧。
func TestEventsVisibilityFailureResyncsPrincipalStreams(t *testing.T) {
	var broken atomic.Bool
	coverage := func(_ context.Context, principal string) (map[string]struct{}, error) {
		if principal == "u-admin" && broken.Load() {
			return nil, errs.E(errs.CodeInternal, "evidence channel broke mid-stream")
		}
		return map[string]struct{}{"main": {}}, nil
	}
	bus := events.NewBus(events.BusOptions{})
	svc, err := NewEventsService(EventsDeps{Bus: bus, Sessions: eventsTwoPrincipalSessions{}, TokenHash: sha256Hex, SessionProbe: eventsAliveSessionProbe,
		StorageCoverage: coverage})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)

	admin := openEventsStream(t, srv, eventsTestSession)
	other := openEventsStream(t, srv, eventsOtherSession)

	broken.Store(true)
	pub, err := NewBusPublisher(bus)
	if err != nil {
		t.Fatal(err)
	}
	pub.PublishFileChanged("main", "docs")

	// 证据失效主体的流:terminal resync(reason 带可见性门)后关闭。
	fr, ok := readSSEFrame(t, admin)
	if !ok || fr.event != "resync" {
		t.Fatalf("broken-evidence stream frame = %+v ok=%v, want resync", fr, ok)
	}
	if !strings.Contains(fr.data, visibilityGateResyncReason) {
		t.Fatalf("resync reason = %q, want it to name %q", fr.data, visibilityGateResyncReason)
	}
	if _, ok := readSSEFrame(t, admin); ok {
		t.Fatal("stream delivered beyond the terminal resync frame")
	}
	// 通道健全的主体:同一次发布照常到达。
	if fr, ok := readSSEFrame(t, other); !ok || fr.event != filesChangedEventName {
		t.Fatalf("healthy stream frame = %+v ok=%v, want %q", fr, ok, filesChangedEventName)
	}
}

// TestEventsVisibilityPrepareFailureRefusesStream 钉订阅前腿的 fail-closed:
// 证据通道在连接时即失效——流在订阅前被 typed 拒绝(信封 INTERNAL/500),
// 绝不带半开的门进流、绝不让求值滑进 Subscribe 的互斥量。
func TestEventsVisibilityPrepareFailureRefusesStream(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	svc, err := NewEventsService(EventsDeps{Bus: bus, Sessions: eventsStubSessions{}, TokenHash: sha256Hex, SessionProbe: eventsAliveSessionProbe,
		StorageCoverage: func(context.Context, string) (map[string]struct{}, error) {
			return nil, errs.E(errs.CodeInternal, "gate down")
		}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: eventsTestSession})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (typed pre-stream refusal)", resp.StatusCode)
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("body not an envelope: %v", err)
	}
	if env.Error.Code != errs.CodeInternal {
		t.Fatalf("code = %q, want INTERNAL", env.Error.Code)
	}
	// 内部错误原文与主体 UID 不出网(naslo-oy87m):信封 message 是固定
	// 词,不携带 gate down 的底层文本,也不携带主体标识。
	if strings.Contains(env.Error.Message, "gate down") || strings.Contains(env.Error.Message, "principal") {
		t.Fatalf("envelope message leaks internals: %q", env.Error.Message)
	}
}
