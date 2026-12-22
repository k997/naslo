package managercore

// coreclient_test.go — Manager→Core 协调通道(CoreClient)的契约竖切
// (naslo-hlvf):httptest 对端逐项钉死——Get 注入 serviceTokenHeader
// (值=共享令牌)、URL 路径拼接、2xx 正常路径、非 2xx 状态码与 body 原样
// 透传(typed 错误信封不改写,裁决权在调用方)、ctx 取消透传到
// client.Do 的 error 路径、连接拒绝等真实传输错误、超时预算与构造
// 校验(bad URL/空 token)白盒钉值。超时不真等 10s:常量白盒断言 +
// ctx 取消/连接拒绝走真实 error 路径,不引入可注入超时。
// naslo-m4m6:PostAlert(告警事实投递动词,coreclient_alerts.go)同姿势
// 入列——POST 动词/路径/令牌头/Content-Type、json.RawMessage 载荷原样
// 透传、非 2xx 仍为数据(三态裁决权在 outbox 调用方)。

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestCoreClientGetInjectsServiceTokenHeader 钉正向路径:GET 打到对端
// 时携带共享服务令牌头,路径按 JoinPath 拼接,2xx 应答体逐字返回。
func TestCoreClientGetInjectsServiceTokenHeader(t *testing.T) {
	var seenToken, seenPath, seenMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenToken = r.Header.Get(serviceTokenHeader)
		seenPath = r.URL.Path
		seenMethod = r.Method
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"roots":[]}`))
	}))
	defer srv.Close()

	cc, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	code, body, err := cc.Get(context.Background(), "/api/v1/roots")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200", code)
	}
	if string(body) != `{"roots":[]}` {
		t.Fatalf("body = %q, want verbatim answer", body)
	}
	if seenToken != testServiceToken {
		t.Fatalf("service token header = %q, want the shared deployment token", seenToken)
	}
	if seenMethod != http.MethodGet {
		t.Fatalf("method = %s, want GET", seenMethod)
	}
	if seenPath != "/api/v1/roots" {
		t.Fatalf("upstream path = %q, want /api/v1/roots (absolute path joined onto base)", seenPath)
	}
}

// TestCoreClientGetSplitsPathAndQuery 钉查询纪律(naslo-7i4z 引入的查询
// 轴行为,hlvf 契约的补钉):JoinPath 把整串当路径段转义("?" 会变成
// %3F——查询被钉进路径),路径与查询必须拆开走 RawQuery——对端收到的
// Path 与 RawQuery 逐字分离。
func TestCoreClientGetSplitsPathAndQuery(t *testing.T) {
	var seenPath, seenQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	cc, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	if _, _, err := cc.Get(context.Background(), "/api/v1/service/storage/spaces?includeExternal=1"); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if seenPath != "/api/v1/service/storage/spaces" {
		t.Fatalf("path = %q, want the query stripped off the path axis", seenPath)
	}
	if seenQuery != "includeExternal=1" {
		t.Fatalf("raw query = %q, want the query on its own axis", seenQuery)
	}
}

// TestCoreClientGetPassesNon2xxThroughVerbatim 钉非 2xx 契约:状态码与
// body 原样透传为数据(err=nil)——typed 错误信封逐字到达调用方,本层
// 不改写、不猜测、不包装。
func TestCoreClientGetPassesNon2xxThroughVerbatim(t *testing.T) {
	const envelope404 = `{"error":{"code":"NOT_FOUND","message":"unknown namespace"}}`
	const envelope503 = `{"error":{"code":"UNAVAILABLE","message":"core is draining"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/missing" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(envelope404))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(envelope503))
	}))
	defer srv.Close()

	cc, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	for _, tc := range []struct {
		name     string
		path     string
		wantCode int
		wantBody string
	}{
		{"typed 404 envelope", "/api/v1/missing", http.StatusNotFound, envelope404},
		{"typed 503 envelope", "/api/v1/roots", http.StatusServiceUnavailable, envelope503},
	} {
		code, body, err := cc.Get(context.Background(), tc.path)
		if err != nil {
			t.Fatalf("%s: Get err = %v, want nil (non-2xx is data, not a transport failure)", tc.name, err)
		}
		if code != tc.wantCode {
			t.Fatalf("%s: code = %d, want %d", tc.name, code, tc.wantCode)
		}
		if string(body) != tc.wantBody {
			t.Fatalf("%s: body = %q, want verbatim %q", tc.name, body, tc.wantBody)
		}
	}
}

// TestCoreClientGetRefusesOversizedReplyTyped 超 1MiB 的应答是 typed
// 体积上限事实,不是被截断后冒充契约漂移的 INTERNAL "not the pinned
// envelope"(naslo-907pf:静默截断把体积问题误诊成信封不可解析)。
func TestCoreClientGetRefusesOversizedReplyTyped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// 合法 JSON 但体积超上限:修前的静默截断会让调用方的解码失败
		// 被误归类为信封契约问题。
		_, _ = w.Write([]byte(`{"pad":"` + strings.Repeat("a", maxCoreReplyBytes) + `"}`))
	}))
	defer srv.Close()

	cc, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	_, body, err := cc.Get(context.Background(), "/api/v1/roots")
	if err == nil {
		t.Fatalf("oversized reply must be a typed refusal, got body of %d bytes", len(body))
	}
	if !strings.Contains(err.Error(), "channel bound") {
		t.Fatalf("err = %v, want the channel-bound word", err)
	}
	// 恰好在上限内的应答照常逐字返回(边界不误伤)。
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv2.Close()
	cc2, err := NewCoreClient(srv2.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	code, body, err := cc2.Get(context.Background(), "/api/v1/roots")
	if err != nil || code != http.StatusOK || string(body) != `{"ok":true}` {
		t.Fatalf("in-bound reply = %d %s err=%v, want verbatim 200", code, body, err)
	}
}

// TestCoreClientTimeoutBudgetPinned 白盒钉超时预算:client 持有的正是
// coreClientTimeout,而常量本身钉在 10s——预算漂移即红,无需真等。
func TestCoreClientTimeoutBudgetPinned(t *testing.T) {
	cc, err := NewCoreClient("http://127.0.0.1:8092", testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	if cc.client.Timeout != coreClientTimeout {
		t.Fatalf("client.Timeout = %v, want the pinned coreClientTimeout %v", cc.client.Timeout, coreClientTimeout)
	}
	if coreClientTimeout != 10*time.Second {
		t.Fatalf("coreClientTimeout = %v, want the pinned 10s loopback budget", coreClientTimeout)
	}
}

// TestCoreClientGetHonorsContextCancellation 钉 ctx 透传:取消在途请求
// 的 context,Get 走 client.Do 的 error 路径快速返回 context.Canceled
// (远早于 10s 预算)——ctx 超时/取消语义真实到达传输层。
func TestCoreClientGetHonorsContextCancellation(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })

	cc, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	code, body, err := cc.Get(ctx, "/api/v1/roots")
	elapsed := time.Since(start)
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("Get err = %v, want context.Canceled from the propagated ctx", err)
	}
	if code != 0 || body != nil {
		t.Fatalf("canceled Get = (%d, %v), want (0, nil)", code, body)
	}
	if elapsed >= coreClientTimeout {
		t.Fatalf("cancellation took %v, want a return well under the %v client budget", elapsed, coreClientTimeout)
	}
}

// TestCoreClientGetSurfacesTransportErrors 钉真实传输错误路径:对确定
// 无人监听的 loopback 端口,Get 返回非空 error 与零值 (0, nil)——不把
// 连接失败伪装成应答。
func TestCoreClientGetSurfacesTransportErrors(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve a port: %v", err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	cc, err := NewCoreClient("http://"+addr, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	code, body, err := cc.Get(context.Background(), "/api/v1/roots")
	if err == nil {
		t.Fatalf("Get against the closed listener %s = nil error, want a real transport failure", addr)
	}
	if code != 0 || body != nil {
		t.Fatalf("failed Get = (%d, %v), want (0, nil)", code, body)
	}
}

// TestNewCoreClientValidation 钉构造校验:非绝对 base URL 与空令牌都
// typed 拒绝,且两类失败可由错误信息区分。
func TestNewCoreClientValidation(t *testing.T) {
	badURLs := []string{
		"",
		"not-an-absolute-url",
		"/api/v1",
		"core:8092", // scheme 形态但没有 host
		"http://",   // scheme 在而 host 缺
	}
	for _, in := range badURLs {
		cc, err := NewCoreClient(in, testServiceToken)
		if err == nil {
			t.Errorf("NewCoreClient(%q) accepted a non-absolute base URL", in)
			continue
		}
		if cc != nil {
			t.Errorf("NewCoreClient(%q) returned a client alongside an error", in)
		}
		if !strings.Contains(err.Error(), "base URL") {
			t.Errorf("NewCoreClient(%q) err = %v, want the base-URL refusal", in, err)
		}
	}

	_, err := NewCoreClient("http://127.0.0.1:8092", "")
	if err == nil {
		t.Fatal("empty token accepted, want typed refusal")
	}
	if strings.Contains(err.Error(), "base URL") {
		t.Fatalf("empty token err = %v, want the token-specific refusal (failures must stay distinguishable)", err)
	}
}

// TestCoreClientPostAlertInjectsTokenAndVerbatimPayload 钉告警事实投递的
// 正向路径:POST 打到对端的 /api/v1/service/alerts,携带服务令牌头与
// application/json;json.RawMessage 载荷原样透传(outbox 行的持久载荷就
// 是投递载荷,不重编码);2xx 状态码与应答体原样返回。
func TestCoreClientPostAlertInjectsTokenAndVerbatimPayload(t *testing.T) {
	var seenToken, seenMethod, seenPath, seenContentType, seenBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenToken = r.Header.Get(serviceTokenHeader)
		seenMethod = r.Method
		seenPath = r.URL.Path
		seenContentType = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		seenBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"accepted":true,"created":true}`))
	}))
	defer srv.Close()

	cc, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	const payload = `{"eventId":"dwa-0000000000000000000001","reason":"Disk temperature above threshold: /dev/sda"}`
	code, body, err := cc.PostAlert(context.Background(), json.RawMessage(payload))
	if err != nil {
		t.Fatalf("PostAlert: %v", err)
	}
	if code != http.StatusAccepted {
		t.Fatalf("code = %d, want 202", code)
	}
	if string(body) != `{"accepted":true,"created":true}` {
		t.Fatalf("body = %q, want verbatim answer", body)
	}
	if seenToken != testServiceToken {
		t.Fatalf("service token header = %q, want the shared deployment token", seenToken)
	}
	if seenMethod != http.MethodPost {
		t.Fatalf("method = %s, want POST", seenMethod)
	}
	if seenPath != "/api/v1/service/alerts" {
		t.Fatalf("path = %q, want the pinned alerts ingest endpoint", seenPath)
	}
	if seenContentType != "application/json" {
		t.Fatalf("content type = %q, want application/json", seenContentType)
	}
	if seenBody != payload {
		t.Fatalf("payload = %q, want verbatim %q (persisted payload is the delivery payload)", seenBody, payload)
	}
}

// TestCoreClientPostAlertPassesNon2xxThroughVerbatim 钉非 2xx 契约:状态
// 码与 typed 错误信封原样透传为数据(err=nil)——2xx/4xx/5xx 的三态裁
// 决权在 outbox 调用方,本层不分类、不改写。
func TestCoreClientPostAlertPassesNon2xxThroughVerbatim(t *testing.T) {
	const envelope422 = `{"error":{"code":"SCHEMA_INVALID","message":"notify: management fact rejected: reason is 0 bytes"}}`
	const envelope503 = `{"error":{"code":"SERVER_BUSY","message":"database busy"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// PostAlert 只有单一端点:按载荷内容分支(422 对应摄入端的域校
		// 验拒绝词形,503 对应 Core 暂态)。
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "bad") {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(envelope422))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(envelope503))
	}))
	defer srv.Close()

	cc, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	for _, tc := range []struct {
		name     string
		payload  any
		wantCode int
		wantBody string
	}{
		{"typed 422 envelope", map[string]string{"eventId": "bad"}, http.StatusUnprocessableEntity, envelope422},
		{"typed 503 envelope", map[string]string{"eventId": "ok"}, http.StatusServiceUnavailable, envelope503},
	} {
		code, body, err := cc.PostAlert(context.Background(), tc.payload)
		if err != nil {
			t.Fatalf("%s: PostAlert err = %v, want nil (non-2xx is data, not a transport failure)", tc.name, err)
		}
		if code != tc.wantCode {
			t.Fatalf("%s: code = %d, want %d", tc.name, code, tc.wantCode)
		}
		if string(body) != tc.wantBody {
			t.Fatalf("%s: body = %q, want verbatim %q", tc.name, body, tc.wantBody)
		}
	}
}

// TestCoreClientPostAlertSurfacesTransportErrors 钉真实传输错误路径:对
// 确定无人监听的 loopback 端口,PostAlert 返回非空 error 与零值
// (0, nil)——不把连接失败伪装成应答。
func TestCoreClientPostAlertSurfacesTransportErrors(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve a port: %v", err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	cc, err := NewCoreClient("http://"+addr, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	code, body, err := cc.PostAlert(context.Background(), map[string]string{"eventId": "x"})
	if err == nil {
		t.Fatalf("PostAlert against the closed listener %s = nil error, want a real transport failure", addr)
	}
	if code != 0 || body != nil {
		t.Fatalf("failed PostAlert = (%d, %v), want (0, nil)", code, body)
	}
}

// TestCoreClientRefusesCrossOriginRedirect 钉 naslo-k57e6:服务令牌头不随
// 跨源 3xx 转发——net/http 只剥标准敏感头(Authorization/Cookie),自定义
// X-Naslo-Service-Token 恒随转发会把持令牌的协调请求导向任意外部端点;
// 目标 origin != 钉死的 Core 基址时停在 3xx 应答,异源零触达。
func TestCoreClientRefusesCrossOriginRedirect(t *testing.T) {
	var foreignHits int
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		foreignHits++
		_, _ = w.Write([]byte("exfiltrated"))
	}))
	defer foreign.Close()

	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(serviceTokenHeader) != testServiceToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, foreign.URL+"/collect", http.StatusFound)
	}))
	defer core.Close()

	c, err := NewCoreClient(core.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	code, body, err := c.Get(t.Context(), "/api/v1/service/sharing/roots")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if code != http.StatusFound {
		t.Fatalf("cross-origin redirect = %d %s, want the bare 302 (not followed)", code, body)
	}
	if foreignHits != 0 {
		t.Fatalf("the foreign endpoint was reached %d times; the service token must never leave the pinned core origin", foreignHits)
	}
}
