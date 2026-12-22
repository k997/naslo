package webhook

// 测试纪律:httptest 服务器钉请求形状(方法/头/canonical JSON 体)、
// 单次 Send = 恰好一次请求(渠道不内置重试)、非 2xx 与超时的失败原因
// 如实、重定向拒绝、端点与载荷的形状门。不真连外网。httptest 都在
// 环回上,本文件的构造一律注入替身客户端(见 testClient);缺省客户端
// 的反 SSRF 校验面在 destination_test.go 钉测。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/jsonx"
)

func testPayload() Payload {
	return Payload{
		IdempotencyKey: "src/1/nr-1",
		Kind:           "ALERT",
		IncidentKey:    "pool-p1-degraded",
		Title:          "storage pool degraded",
		Body:           "RAID6 lost a second device",
		Severity:       "CRITICAL",
		SubjectRef:     "sp-1",
		Recipient:      "usr-admin",
		Occurrences:    3,
	}
}

// testClient 构造注入替身客户端:本文件的渠道行为测试都打 httptest
// (环回)——环回目的在缺省客户端的反 SSRF 校验下会被正确拒绝,渠道
// 行为测试因此走注入 seam(不做目的校验,契约见 Config.Client);校验
// 面本身由 destination_test.go 在缺省路径上直接钉测。
func testClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout}
}

// TestPostShapePinned 钉请求形状:POST、application/json、幂等键头、
// canonical JSON 体逐字段可达。
func TestPostShapePinned(t *testing.T) {
	var gotReq *http.Request
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReq = r
		b, _ := io.ReadAll(r.Body)
		gotBody = b
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	p, err := New(Config{Endpoint: srv.URL + "/notify/hook", Client: testClient(0)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := p.Send(context.Background(), testPayload()); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if gotReq.Method != http.MethodPost {
		t.Errorf("method = %s, want POST", gotReq.Method)
	}
	if gotReq.URL.Path != "/notify/hook" {
		t.Errorf("path = %s, want /notify/hook (configured endpoint path is kept)", gotReq.URL.Path)
	}
	if ct := gotReq.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if k := gotReq.Header.Get("X-Naslo-Idempotency-Key"); k != "src/1/nr-1" {
		t.Errorf("X-Naslo-Idempotency-Key = %q", k)
	}
	var fields map[string]any
	if err := json.Unmarshal(gotBody, &fields); err != nil {
		t.Fatalf("body is not JSON: %v\n%s", err, gotBody)
	}
	for _, key := range []string{"idempotencyKey", "kind", "incidentKey", "title", "body", "severity", "subjectRef", "recipient", "occurrences"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("payload missing %q: %s", key, gotBody)
		}
	}
	// canonical JSON:键序确定。
	want, _ := jsonx.CanonicalJSON(testPayload())
	if string(gotBody) != string(want) {
		t.Errorf("body is not canonical:\n got %s\nwant %s", gotBody, want)
	}
}

// TestSameKeySameBytes:同键重发是字节级相同的请求体(at-least-once
// 的接收端可以按字节缓存去重)。
func TestSameKeySameBytes(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	p, err := New(Config{Endpoint: srv.URL, Client: testClient(0)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	if err := p.Send(ctx, testPayload()); err != nil {
		t.Fatalf("send 1: %v", err)
	}
	if err := p.Send(ctx, testPayload()); err != nil {
		t.Fatalf("send 2: %v", err)
	}
	if len(bodies) != 2 || bodies[0] != bodies[1] {
		t.Fatalf("same key produced different bodies:\n%s\n%s", bodies[0], bodies[1])
	}
}

// TestOmittedEmptyFields:omitempty 字段缺席是形状的一部分(接收端不
// 收到空串字段)。
func TestOmittedEmptyFields(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = b
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	p, err := New(Config{Endpoint: srv.URL, Client: testClient(0)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	pl := testPayload()
	pl.IncidentKey, pl.SubjectRef = "", ""
	if err := p.Send(context.Background(), pl); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if strings.Contains(string(gotBody), "incidentKey") || strings.Contains(string(gotBody), "subjectRef") {
		t.Errorf("empty optional fields must be omitted: %s", gotBody)
	}
}

// TestSingleRequestPerSend:渠道不内置重试——一次 Send 恰好一次请求,
// 有界重试归 notify 域 worker(§11.3)。
func TestSingleRequestPerSend(t *testing.T) {
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		w.WriteHeader(http.StatusInternalServerError) // 一直失败
	}))
	defer srv.Close()

	p, err := New(Config{Endpoint: srv.URL, Client: testClient(0)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := p.Send(context.Background(), testPayload()); err == nil {
		t.Fatal("Send must fail on 500")
	}
	if got := n.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1 (no internal retry in the channel)", got)
	}
}

// TestNon2xxCarriesStatusAndReasonSnippet:非 2xx 的错误携带状态码、
// 端点 host 与响应体前缀(单行化)——「渠道不可用时显示原因」的证据链。
func TestNon2xxCarriesStatusAndReasonSnippet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("relay busy\ntry later\n"))
	}))
	defer srv.Close()

	p, err := New(Config{Endpoint: srv.URL, Client: testClient(0)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	err = p.Send(context.Background(), testPayload())
	if err == nil {
		t.Fatal("Send must fail on 503")
	}
	for _, want := range []string{"503", srv.Listener.Addr().String(), "relay busy try later"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %v", want, err)
		}
	}
}

// TestRedirectRefused:钉死的端点不悄悄改道——3xx 不跟随,以失败上抛,
// 目标路径一次都没被请求。
func TestRedirectRefused(t *testing.T) {
	var shadow atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			shadow.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()

	p, err := New(Config{Endpoint: srv.URL + "/hook", Client: testClient(0)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	err = p.Send(context.Background(), testPayload())
	if err == nil {
		t.Fatal("Send must refuse a redirect")
	}
	if !strings.Contains(err.Error(), "redirected") {
		t.Errorf("error should name the refusal, got: %v", err)
	}
	if got := shadow.Load(); got != 0 {
		t.Fatalf("redirect target was followed %d times, want 0", got)
	}
}

// TestTimeoutIsHonestFailure:接收端沉默时按时限失败;超时不被解读为
// 成功或"未送达"(结果不明语义归 worker)。
func TestTimeoutIsHonestFailure(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	defer close(release) //nolint:revive // 让挂起的处理器随测试退出

	p, err := New(Config{Endpoint: srv.URL, Timeout: 80 * time.Millisecond, Client: testClient(80 * time.Millisecond)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	start := time.Now()
	err = p.Send(context.Background(), testPayload())
	if err == nil {
		t.Fatal("Send must fail on a silent endpoint")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Send ignored the configured timeout: took %v", elapsed)
	}
	if !strings.Contains(err.Error(), srv.Listener.Addr().String()) {
		t.Errorf("transport failure should carry the endpoint host, got: %v", err)
	}
}

func TestEndpointValidation(t *testing.T) {
	cases := []struct {
		name     string
		endpoint string
	}{
		{"empty", ""},
		{"bad url", "://nope"},
		{"wrong scheme", "ftp://relay.test/hook"},
		{"no host", "http:///hook"},
		{"userinfo", "https://user:pass@relay.test/hook"},
	}
	for _, tc := range cases {
		if _, err := New(Config{Endpoint: tc.endpoint}); err == nil {
			t.Errorf("%s: endpoint must be rejected", tc.name)
		}
	}
	if _, err := New(Config{Endpoint: "https://relay.test/hook", Timeout: -time.Second}); err == nil {
		t.Error("negative timeout must be rejected")
	}
}

func TestPayloadValidation(t *testing.T) {
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	p, err := New(Config{Endpoint: srv.URL, Client: testClient(0)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	cases := []struct {
		name string
		mut  func(*Payload)
	}{
		{"empty key", func(pl *Payload) { pl.IdempotencyKey = "" }},
		{"oversized key", func(pl *Payload) { pl.IdempotencyKey = strings.Repeat("k", 257) }},
		{"multiline key", func(pl *Payload) { pl.IdempotencyKey = "a\r\nb" }},
		{"empty title", func(pl *Payload) { pl.Title = "" }},
	}
	for _, tc := range cases {
		pl := testPayload()
		tc.mut(&pl)
		if err := p.Send(context.Background(), pl); err == nil {
			t.Errorf("%s: payload must be rejected", tc.name)
		}
	}
	if got := n.Load(); got != 0 {
		t.Fatalf("requests = %d, want 0 (shape refusals never hit the wire)", got)
	}
}
