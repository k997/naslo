package contentcore

// managerproxy_test.go — Core 侧代理协调面的钉测(naslo-cztn Phase 2,
// 验收 B.4):未登录 401;普通用户 403;管理员+Manager 在线 → 透传且带
// 核实头;客户端伪造 X-Naslo-* 被剥净不能提权;Manager 停 → typed 503;
// arity 门;探活的短 TTL 缓存语义。

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/errs"
)

// fakeSessionResolver 是代理门的会话事实源(测试钉:令牌→主体)。
type fakeSessionResolver struct{}

func (fakeSessionResolver) ResolveSession(rawToken string, _ time.Time) (api.SessionPrincipal, error) {
	switch rawToken {
	case "admin-session":
		return api.SessionPrincipal{UID: "usr-admin"}, nil
	case "user-session":
		return api.SessionPrincipal{UID: "usr-alice"}, nil
	}
	return api.SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "session not found")
}

// fakeRoleOf 是角色事实源(测试钉:usr-admin=ADMIN,usr-alice=USER)。
func fakeRoleOf(_ context.Context, uid string) (string, bool, error) {
	switch uid {
	case "usr-admin":
		return "ADMIN", true, nil
	case "usr-alice":
		return "USER", true, nil
	}
	return "", false, nil
}

// proxyHarness 构造代理 + 可控的上游(Manager 替身),返回处理器与上游
// 观察到的最后一份请求。
func proxyHarness(t *testing.T, wiring *ManagerProxyWiring) (http.Handler, *upstreamObservation) {
	t.Helper()
	obs := &upstreamObservation{}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		obs.mu.Lock()
		obs.path = r.URL.Path
		obs.method = r.Method
		obs.token = r.Header.Get(ManagerServiceTokenHeader)
		obs.actorUID = r.Header.Get(ManagerActorUIDHeader)
		obs.actorRole = r.Header.Get(ManagerActorRoleHeader)
		obs.cookie = r.Header.Get("Cookie")
		obs.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(backend.Close)
	if wiring == nil {
		wiring = mustProxyWiring(t, backend.URL)
	}
	h := newManagerProxy(wiring, fakeSessionResolver{}, fakeRoleOf, time.Now)
	return h, obs
}

type upstreamObservation struct {
	mu        sync.Mutex
	path      string
	method    string
	token     string
	actorUID  string
	actorRole string
	cookie    string
}

func doProxy(h http.Handler, method, path, sessionCookie string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if sessionCookie != "" {
		req.Header.Set("Cookie", api.SessionCookieName+"="+sessionCookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func mustProxyWiring(t *testing.T, rawURL string) *ManagerProxyWiring {
	t.Helper()
	w, err := ManagerProxyFromFlags(rawURL, "shared-token")
	if err != nil {
		t.Fatalf("wiring %q: %v", rawURL, err)
	}
	return w
}

func requireProxyCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code errs.Code) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope %q: %v", rec.Body.String(), err)
	}
	if got := env.Error.Code; string(got) != string(code) {
		t.Fatalf("error code = %q, want %q", got, code)
	}
}

// TestManagerProxyGate 钸门次序:未登录 401 → 普通用户 403 → 管理员放行。
func TestManagerProxyGate(t *testing.T) {
	h, _ := proxyHarness(t, nil)
	requireProxyCode(t, doProxy(h, http.MethodGet, "/api/v1/manager/certs", "", nil),
		http.StatusUnauthorized, errs.CodeUnauthorized)
	requireProxyCode(t, doProxy(h, http.MethodGet, "/api/v1/manager/certs", "user-session", nil),
		http.StatusForbidden, errs.CodePermissionDenied)
	rec := doProxy(h, http.MethodGet, "/api/v1/manager/certs", "admin-session", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"ok":true}` {
		t.Fatalf("admin passthrough: status %d body %s", rec.Code, rec.Body.String())
	}
}

// TestManagerProxyRefusesCoordinationNamespace 钉进程协调命名空间不出代
// 理(naslo-lnddf):Manager 的 /api/v1/service/* 子树(storagehost 效应
// 腿等)在 Manager 侧零授权,设计前提是只有持部署秘密的 Core 进程直连;
// 经代理(会话+admin 门后)转发会让终端用户直达原始效应腿、绕过 Core 侧
// 域闸。admin 会话对 /service、/service/** 一律 typed 404,上游观察不到
// 任何此类请求;相邻产品路径(/services、/sharing)不受影响。
func TestManagerProxyRefusesCoordinationNamespace(t *testing.T) {
	h, obs := proxyHarness(t, nil)
	// unsafe 方法带齐 CSRF 双提交回显,证明拒绝来自命名空间门而不是
	// 更外层的 CSRF 门。
	csrf := map[string]string{api.CSRFHeaderName: "csrf-echo"}
	for _, path := range []string{
		"/api/v1/manager/service",
		"/api/v1/manager/service/",
		"/api/v1/manager/service/storage-host/effects/wipe",
		"/api/v1/manager/service/storage-host/stat",
	} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Cookie", api.SessionCookieName+"=admin-session; "+api.CSRFCookieName+"=csrf-echo")
		req.Header.Set(api.CSRFHeaderName, csrf[api.CSRFHeaderName])
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		requireProxyCode(t, rec, http.StatusNotFound, errs.CodeNotFound)
	}
	if obs.path != "" {
		t.Fatalf("the coordination namespace reached the manager upstream (observed %q)", obs.path)
	}
	// 相邻命名空间不被误伤:/services(产品 native 面)与 /sharing 照常
	// 剥除前缀转发。
	for _, path := range []string{"/api/v1/manager/services", "/api/v1/manager/sharing/smb/accounts/gates"} {
		rec := doProxy(h, http.MethodGet, path, "admin-session", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("adjacent product path %s: status %d body %s", path, rec.Code, rec.Body.String())
		}
	}
}

// TestManagerProxyStripsPrefixAndInjectsIdentity 钸前缀剥除与身份注入:
// /api/v1/manager/x → Manager /api/v1/x;核实头在,客户端的 X-Naslo-* 与
// Cookie 全被剥净。
func TestManagerProxyStripsPrefixAndInjectsIdentity(t *testing.T) {
	h, obs := proxyHarness(t, nil)
	rec := doProxy(h, http.MethodGet, "/api/v1/manager/network/links", "admin-session", map[string]string{
		// 客户端伪造:直接给 Manager 的身份头(必须被剥掉,不能提权)。
		ManagerServiceTokenHeader: "client-forged-token",
		ManagerActorUIDHeader:     "usr-victim",
		ManagerActorRoleHeader:    "ADMIN",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("passthrough: status %d body %s", rec.Code, rec.Body.String())
	}
	obs.mu.Lock()
	defer obs.mu.Unlock()
	if obs.path != "/api/v1/network/links" {
		t.Fatalf("upstream path = %q, want prefix-stripped /api/v1/network/links", obs.path)
	}
	if obs.token != "shared-token" {
		t.Fatalf("upstream service token = %q, want the wiring token (client-forged value must not survive)", obs.token)
	}
	if obs.actorUID != "usr-admin" || obs.actorRole != "ADMIN" {
		t.Fatalf("upstream actor = %q/%q, want the session-verified usr-admin/ADMIN", obs.actorUID, obs.actorRole)
	}
	if obs.cookie != "" {
		t.Fatalf("upstream cookie = %q, want empty (the core session cookie never leaves the core)", obs.cookie)
	}
}

// TestManagerProxyManagerDown 钸 Manager 停 → typed 503(SERVER_BUSY,
// 「稍后再试」语义;NOT_FOUND 会把部署缺席伪装成事实)。
func TestManagerProxyManagerDown(t *testing.T) {
	// 指向一个已关闭的端口:httptest server 先建再关。
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	u := backend.URL
	backend.Close()
	h, _ := proxyHarness(t, mustProxyWiring(t, u))
	requireProxyCode(t, doProxy(h, http.MethodGet, "/api/v1/manager/certs", "admin-session", nil),
		http.StatusServiceUnavailable, errs.CodeServerBusy)
	// 操作类 POST 的连接拒绝同词(naslo-0umt):连接拒绝是「未派发」的
	// 可观察事实——不可达词对读与操作同样诚实,不随方法漂移。
	csrf := map[string]string{api.CSRFHeaderName: "csrf-echo"}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/manager/storage/spaces", nil)
	req.Header.Set("Cookie", api.SessionCookieName+"=admin-session; "+api.CSRFCookieName+"=csrf-echo")
	req.Header.Set(api.CSRFHeaderName, csrf[api.CSRFHeaderName])
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	requireProxyCode(t, rec, http.StatusServiceUnavailable, errs.CodeServerBusy)
}

// TestManagerProxyCSRF 钸代理面的 CSRF 门:会话 cookie 在场时 unsafe 方
// 法必须闭合 double-submit 半环(media/photos 同源 UI 的回显约定)。
func TestManagerProxyCSRF(t *testing.T) {
	h, _ := proxyHarness(t, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/manager/network/apply", nil)
	req.Header.Set("Cookie", api.SessionCookieName+"=admin-session")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	requireProxyCode(t, rec, http.StatusForbidden, errs.CodePermissionDenied)
}

// TestManagerProxyNotMountedWhenUnwired 钸诚实缺席:未接线时
// /api/v1/manager/* 落 BuildMux 的 /api/v1 兜底 typed 404(Build 级;
// 见 managerCapabilitiesTest 的正例)。
func TestManagerProxyNotMountedWhenUnwired(t *testing.T) {
	asm, _ := assembleCore(t)
	rec := doCore(t, asm.Handler, http.MethodGet, "/api/v1/manager/certs", "", nil)
	requireCoreCode(t, rec, http.StatusNotFound, errs.CodeNotFound)
}

// TestManagerProxyFromFlagsArity 钸 arity 门与 loopback 收紧。
func TestManagerProxyFromFlagsArity(t *testing.T) {
	if w, err := ManagerProxyFromFlags("", ""); err != nil || w != nil {
		t.Fatalf("empty inputs: %v %v, want nil,nil (honest absence)", w, err)
	}
	if _, err := ManagerProxyFromFlags("http://127.0.0.1:8092", ""); err == nil {
		t.Fatal("url without token must refuse")
	}
	if _, err := ManagerProxyFromFlags("", "token"); err == nil {
		t.Fatal("token without url must refuse")
	}
	if _, err := ManagerProxyFromFlags("not-a-url", "token"); err == nil {
		t.Fatal("relative garbage url must refuse")
	}
	if _, err := ManagerProxyFromFlags("ftp://127.0.0.1:8092", "token"); err == nil {
		t.Fatal("non-http scheme must refuse")
	}
	if _, err := ManagerProxyFromFlags("http://192.168.1.5:8092", "token"); err == nil {
		t.Fatal("non-loopback manager address must refuse (routing-only-through-core ruling)")
	}
	if w, err := ManagerProxyFromFlags("http://localhost:8092", "token"); err != nil || w == nil {
		t.Fatalf("localhost spelling: %v %v, want accepted", w, err)
	}
	if w, err := ManagerProxyFromFlags("http://127.0.0.1:8092", "token"); err != nil || w == nil || w.Token != "token" {
		t.Fatalf("loopback wiring: %v %v", w, err)
	}
}

// TestManagerHealthProbe 钸探针:上游 200 → true;上游停 → (false, nil)
// ——不可达是回答不是错误(capabilities 的其余模块照常呈现);短 TTL
// 缓存翻转可见。
func TestManagerHealthProbe(t *testing.T) {
	restore := swapManagerProbeTTLForTest(40 * time.Millisecond)
	defer restore()

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	wiring := mustProxyWiring(t, backend.URL)
	probe := newManagerHealthProbe(wiring)
	ctx := context.Background()

	ok, err := probe.probeAvailable(ctx)
	if err != nil || !ok {
		t.Fatalf("probe with backend up = %v %v, want true nil", ok, err)
	}
	backend.Close()
	// TTL 窗内仍是缓存的 true;窗外翻成 false(无错误)。
	ok, err = probe.probeAvailable(ctx)
	if err != nil || !ok {
		t.Fatalf("probe within TTL = %v %v, want cached true", ok, err)
	}
	time.Sleep(80 * time.Millisecond)
	ok, err = probe.probeAvailable(ctx)
	if err != nil || ok {
		t.Fatalf("probe after backend stop = %v %v, want false nil (unreachable is an answer, not an error)", ok, err)
	}
}

// TestManagerProxySlowManagerActionNotCut 钸慢管理动作不被误切(naslo-la9x):
// 修复前 3s 预算被误赋给 ResponseHeaderTimeout——它约束的是请求写完后等
// 待响应头的全部服务端处理时间,于是任何 Manager 同步处理 >3s 的动作
// (应用安装含镜像拉取、SMB 收敛读、存储创建链)一律被误切成 503
// SERVER_BUSY『unreachable』(事实性错误:Manager 正在处理),且 ReverseProxy
// 放弃后 Manager 侧请求继续执行并结算。2s 腿(<3s)修前修后都过(钉
// harness);5s 腿(>3s)修前被切、修后必须正常完成。
func TestManagerProxySlowManagerActionNotCut(t *testing.T) {
	for _, tc := range []struct {
		name  string
		delay time.Duration
	}{
		{"2s action under the old 3s cut", 2 * time.Second},
		{"5s action over the old 3s cut", 5 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				time.Sleep(tc.delay)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"ok":true}`))
			}))
			defer backend.Close()
			h := newManagerProxy(mustProxyWiring(t, backend.URL), fakeSessionResolver{}, fakeRoleOf, time.Now)
			rec := doProxy(h, http.MethodGet, "/api/v1/manager/apps/actions/install", "admin-session", nil)
			if rec.Code != http.StatusOK || rec.Body.String() != `{"ok":true}` {
				t.Fatalf("proxy answered for a slow-but-alive manager: status %d body %s (a >3s synchronous management action must complete normally)", rec.Code, rec.Body.String())
			}
		})
	}
}

// TestManagerProxyOperationBudgetWiderThanReadBudget 钸长链预算裁决
// (naslo-0umt ②):操作面(unsafe)与读面是同一个 ResponseHeaderTimeout
// 旋钮的两档值——操作面更宽,让真盘分钟级链(md/lvm/zfs mirror,单链
// 30-60s+)尽量不被代理先放弃;读面维持挂死防护档。缝注入读面 200ms、
// 操作面 1.5s,上游处理 700ms(读面预算外、操作面预算内):读面腿被切
// (504 TIMEOUT),操作面腿完整完成(200)——同一条链、同一个上游,差别
// 只能来自按方法选择的预算。
func TestManagerProxyOperationBudgetWiderThanReadBudget(t *testing.T) {
	restoreRead := swapManagerProxyResponseHeaderBudgetForTest(200 * time.Millisecond)
	defer restoreRead()
	restoreOp := swapManagerProxyOperationHeaderBudgetForTest(1500 * time.Millisecond)
	defer restoreOp()

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(700 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer backend.Close()
	h := newManagerProxy(mustProxyWiring(t, backend.URL), fakeSessionResolver{}, fakeRoleOf, time.Now)

	rec := doProxy(h, http.MethodGet, "/api/v1/manager/storage/spaces", "admin-session", nil)
	requireProxyCode(t, rec, http.StatusGatewayTimeout, errs.CodeTimeout)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/manager/storage/spaces", nil)
	req.Header.Set("Cookie", api.SessionCookieName+"=admin-session; "+api.CSRFCookieName+"=csrf-echo")
	req.Header.Set(api.CSRFHeaderName, "csrf-echo")
	opRec := httptest.NewRecorder()
	h.ServeHTTP(opRec, req)
	if opRec.Code != http.StatusOK || opRec.Body.String() != `{"ok":true}` {
		t.Fatalf("operation leg within the operation budget = %d %s, want 200 (the wider operation budget must carry a minute-scale chain; only the read budget may cut)", opRec.Code, opRec.Body.String())
	}
}

// TestManagerProxyTimeoutAnswer 钸读面超时语境应答(naslo-la9x/0umt):
// GET 等读面请求在响应头预算耗尽时代理放弃等待——读无副作用,重试安全,
// 答 TIMEOUT(504)语境文案,绝不是 SERVER_BUSY『unreachable』(那是连
// 接拒绝的事实,超时不是),也不是 OPERATION_UNCERTAIN(结果不明语义只
// 适用于已派发的副作用,读没有)。挂死上游(响应头永不到达)触发响应头
// 预算超时;预算经测试缝注入短值(真实 180s 读面预算下本场景是慢动作完
// 成腿,见 TestManagerProxySlowManagerActionNotCut)。操作面(POST)预算
// 耗尽的 UNCERTAIN 应答由
// TestManagerProxySlowHeaderTimeoutAnswersUncertain 钉。
func TestManagerProxyTimeoutAnswer(t *testing.T) {
	restore := swapManagerProxyResponseHeaderBudgetForTest(300 * time.Millisecond)
	defer restore()
	release := make(chan struct{})
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release // 挂死上游:响应头永不到达
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(func() { close(release); backend.Close() })
	h := newManagerProxy(mustProxyWiring(t, backend.URL), fakeSessionResolver{}, fakeRoleOf, time.Now)
	rec := doProxy(h, http.MethodGet, "/api/v1/manager/apps/actions/install", "admin-session", nil)
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope %q: %v", rec.Body.String(), err)
	}
	if rec.Code != http.StatusGatewayTimeout || env.Error.Code != errs.CodeTimeout {
		t.Fatalf("hung manager answer = %d %q, want 504 TIMEOUT (a timeout is not an unreachable fact; the action may still settle)", rec.Code, env.Error.Code)
	}
	if strings.Contains(env.Error.Message, "unreachable") {
		t.Fatalf("timeout copy must not claim unreachable: %q", env.Error.Message)
	}
}

// TestManagerProxySlowHeaderTimeoutAnswersUncertain 钸真盘长链形态
// (naslo-0umt):Manager 同步处理超过响应头预算(VM 证据:冗余创建链
// 30-60s+ 跨过预算窗)——代理放弃等响应头时,Manager 侧链仍在执行并可能
// 结算。这是操作类动作(POST):请求已完整派发、结果不明,按三态纪律必须
// 答 typed UNCERTAIN 语义(errs 词汇表的 OPERATION_UNCERTAIN,Uncertain
// 类 = poll, never re-dispatch),文案携带「效果可能已落地,先观察结果
// 再决定」的收口语义,绝不是 SERVER_BUSY『unreachable』(不可达词暗示可
// 安全重发,场景自动重试器据此盲重发会二次格式化)——也不得是 TIMEOUT
// (RetryRead 类,同样邀请盲重试)。预算经测试缝缩到 300ms,上游 sleep 2s
// (预算 < 上游处理 < 测试上限);net/http 对该形态抛的 timeoutError
// (Timeout()=true)必须被接住。本测与 TestManagerProxyTimeoutAnswer 互
// 补:那条钉读面(GET)的 TIMEOUT 语境,这条钉操作面(POST)的
// UNCERTAIN 语境,并钉代理应答后上游链继续落地的孤儿链事实。
func TestManagerProxySlowHeaderTimeoutAnswersUncertain(t *testing.T) {
	// 操作面(POST)预算缝:POST 走 managerProxyOperationHeaderBudget,
	// 读面预算缝不作用于它。
	restore := swapManagerProxyOperationHeaderBudgetForTest(300 * time.Millisecond)
	defer restore()

	upstreamDone := make(chan struct{})
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(2 * time.Second) // 长链:代理放弃后仍在执行
		w.WriteHeader(http.StatusOK)
		close(upstreamDone)
	}))
	defer backend.Close()
	h := newManagerProxy(mustProxyWiring(t, backend.URL), fakeSessionResolver{}, fakeRoleOf, time.Now)

	start := time.Now()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/manager/storage/spaces", nil)
	req.Header.Set("Cookie", api.SessionCookieName+"=admin-session; "+api.CSRFCookieName+"=csrf-echo")
	req.Header.Set(api.CSRFHeaderName, "csrf-echo")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	took := time.Since(start)

	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope %q: %v", rec.Body.String(), err)
	}
	if rec.Code != http.StatusServiceUnavailable || env.Error.Code != errs.CodeOperationUncertain {
		t.Fatalf("slow chain answer = %d %q, want 503 OPERATION_UNCERTAIN (the operation was dispatched and its fate is unknown; the chain may still settle)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(env.Error.Message, "the effect may have landed") || !strings.Contains(env.Error.Message, "observe the resulting state") {
		t.Fatalf("uncertain copy must carry the observe-close-out wording (the effect may have landed; observe before resubmitting), got %q", env.Error.Message)
	}
	if strings.Contains(env.Error.Message, "unreachable") {
		t.Fatalf("uncertain copy must not claim unreachable: %q", env.Error.Message)
	}
	if took >= time.Second {
		t.Fatalf("proxy waited %v for a 300ms response-header budget; the abort must come from the budget, not the upstream finishing", took)
	}
	// 孤儿链事实:代理已应答,Manager 侧链不被取消、继续执行并结算——
	// 这正是 OPERATION_UNCERTAIN(先观察再决定)而不是「不可达、可安全
	// 重发」的动因。
	select {
	case <-upstreamDone:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream chain did not continue after the proxy answered; the UNCERTAIN answer exists precisely because it does")
	}
}

// fakeNetTimeoutError 是合成的 net.Error 超时形态(Timeout()=true,非
// OpError——模拟 net/http 对响应头预算耗尽抛出的 timeoutError 形状;
// stdlib 该类型不导出,真形态由 TestManagerProxySlowHeaderTimeoutAnswers
// Uncertain 以真实上游钉)。
type fakeNetTimeoutError struct{}

func (fakeNetTimeoutError) Error() string   { return "fake: timeout awaiting response headers" }
func (fakeNetTimeoutError) Timeout() bool   { return true }
func (fakeNetTimeoutError) Temporary() bool { return true }

// TestManagerProxyTimeoutLegClassification 钸 answerManagerProxyTimeout 的
// 折叠腿分类(naslo-0umt):同一 Timeout() 形态按「是否已派发」分腿——
// 拨号超时(*net.OpError{Op:"dial"},连接未建立、请求字节从未出 Core)
// 两类方法都维持 TIMEOUT 且文案写明未派发;响应头预算耗尽(非 OpError
// 的 Timeout() 形态)按方法分腿,操作类(POST/PUT/PATCH/DELETE)答
// OPERATION_UNCERTAIN,读面维持 TIMEOUT。合成形态直接打折叠函数,不真
// 等预算。
func TestManagerProxyTimeoutLegClassification(t *testing.T) {
	answer := func(t *testing.T, method string, err error) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/manager/storage/spaces", nil)
		rec := httptest.NewRecorder()
		answerManagerProxyTimeout(rec, req, err)
		return rec
	}
	decode := func(t *testing.T, rec *httptest.ResponseRecorder) (errs.Code, string) {
		t.Helper()
		var env struct {
			Error errs.Body `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode envelope %q: %v", rec.Body.String(), err)
		}
		return env.Error.Code, env.Error.Message
	}

	t.Run("dial timeout never dispatched keeps TIMEOUT for both faces", func(t *testing.T) {
		dial := &net.OpError{Op: "dial", Err: fakeNetTimeoutError{}}
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			rec := answer(t, method, dial)
			code, msg := decode(t, rec)
			if rec.Code != http.StatusGatewayTimeout || code != errs.CodeTimeout {
				t.Fatalf("%s dial timeout = %d %q, want 504 TIMEOUT (the request never left core; retry is safe)", method, rec.Code, msg)
			}
			if !strings.Contains(msg, "was not dispatched") {
				t.Fatalf("%s dial copy must state non-dispatch: %q", method, msg)
			}
		}
	})

	t.Run("operation budget exhaustion answers OPERATION_UNCERTAIN", func(t *testing.T) {
		rec := answer(t, http.MethodPost, fakeNetTimeoutError{})
		code, msg := decode(t, rec)
		if rec.Code != http.StatusServiceUnavailable || code != errs.CodeOperationUncertain {
			t.Fatalf("operation budget exhaustion = %d %q, want 503 OPERATION_UNCERTAIN (dispatched, fate unknown)", rec.Code, msg)
		}
		if !strings.Contains(msg, "the effect may have landed") || !strings.Contains(msg, "observe the resulting state") {
			t.Fatalf("uncertain copy must carry the observe-close-out wording: %q", msg)
		}
		if strings.Contains(msg, "unreachable") {
			t.Fatalf("uncertain copy must not claim unreachable: %q", msg)
		}
	})

	t.Run("read budget exhaustion keeps TIMEOUT", func(t *testing.T) {
		rec := answer(t, http.MethodGet, fakeNetTimeoutError{})
		code, msg := decode(t, rec)
		if rec.Code != http.StatusGatewayTimeout || code != errs.CodeTimeout {
			t.Fatalf("read budget exhaustion = %d %q, want 504 TIMEOUT (a read has no side effect; retry is safe)", rec.Code, msg)
		}
	})

	t.Run("put patch delete share the operation leg", func(t *testing.T) {
		for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
			rec := answer(t, method, fakeNetTimeoutError{})
			code, _ := decode(t, rec)
			if code != errs.CodeOperationUncertain {
				t.Fatalf("%s budget exhaustion code = %q, want OPERATION_UNCERTAIN (same dispatched-operation class as POST)", method, code)
			}
		}
	})
}

// TestManagerProxyClientDisconnectPropagatesUncertain 钸客户端断连传播
// (naslo-0umt ③):客户端放弃(断连/服务关停取消在飞请求)后,出站请求
// 随即中止——代理不坐满响应头预算;Manager 侧链不被断连取消(意图保留,
// 孤儿链继续落地)。已派发后命运未知 → UNCERTAIN(TIMEOUT)语境;绝不是
// SERVER_BUSY『unreachable』——Manager 的可达性没有因客户端离开而改变,
// context.Canceled 不实现 net.Error,不得落进不可达分支。
func TestManagerProxyClientDisconnectPropagatesUncertain(t *testing.T) {
	restore := swapManagerProxyResponseHeaderBudgetForTest(10 * time.Second)
	defer restore()

	upstreamDone := make(chan struct{})
	// naslo-f7d6r:上游收据——等出站请求确定到达上游后再 cancel,替代
	// 100ms 固定 sleep 的墙钟假设(宿主调度停顿使 cancel 先于派发时,尾
	// 部守卫会以误导文案假红)。收据只证明到达,不改变被测时序语义。
	upstreamArrived := make(chan struct{})
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case <-upstreamArrived:
		default:
			close(upstreamArrived)
		}
		time.Sleep(1500 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		close(upstreamDone)
	}))
	defer backend.Close()
	h := newManagerProxy(mustProxyWiring(t, backend.URL), fakeSessionResolver{}, fakeRoleOf, time.Now)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/manager/storage/spaces", nil).WithContext(ctx)
	req.Header.Set("Cookie", api.SessionCookieName+"=admin-session")
	rec := httptest.NewRecorder()

	type answered struct {
		status int
		body   string
	}
	resCh := make(chan answered, 1)
	go func() {
		h.ServeHTTP(rec, req)
		resCh <- answered{rec.Code, rec.Body.String()}
	}()
	select {
	case <-upstreamArrived:
	case <-time.After(5 * time.Second):
		t.Fatal("the outbound request never reached the upstream; cannot construct the disconnect scenario")
	}
	cancel() // 客户端断连:服务端随即取消在飞请求的 ctx

	select {
	case got := <-resCh:
		var env struct {
			Error errs.Body `json:"error"`
		}
		if err := json.Unmarshal([]byte(got.body), &env); err != nil {
			t.Fatalf("decode envelope %q: %v", got.body, err)
		}
		if got.status == http.StatusServiceUnavailable || env.Error.Code == errs.CodeServerBusy {
			t.Fatalf("abandoned request answered %d %q — a client disconnect says nothing about manager reachability; want the TIMEOUT/UNCERTAIN context", got.status, got.body)
		}
		if strings.Contains(env.Error.Message, "unreachable") {
			t.Fatalf("abandoned copy must not claim unreachable: %q", env.Error.Message)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("proxy did not return after client cancellation; the disconnect must propagate and abort the wait (budget is 10s, upstream answers in 1.5s)")
	}
	// 意图保留:断连不取消 Manager 侧链——上游 handler 继续执行完毕。
	select {
	case <-upstreamDone:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream chain was canceled by the client disconnect; the manager-side intent must survive the proxy giving up")
	}
}

// TestManagerProxyDispatchedOperationConnectionBrokeAnswersUncertain 钸
// naslo-snpdg 残余腿:已派发操作撞上 Manager 进程重启/被杀——脚本化上游
// handler 读完请求体后 panic(http.ErrAbortHandler) 关闭连接不回包(stdlib
// 形状:静默中止、连接关闭无响应,Go client 读响应状态行得裸 io.EOF,
// 与 dial 拒绝的 *net.OpError{Op:"dial"} 形态截然不同)。请求字节已完整
// 写出 = 已派发,Manager 侧效果可能已落地、命运未知:操作类 POST 必须
// OPERATION_UNCERTAIN(修前折叠 SERVER_BUSY『unreachable』——不诚实且
// 机器可读语义邀请盲重发),文案携带「效果可能已落地,经理面/操作面观察
// 收口」。同一上游的 GET 腿维持 SERVER_BUSY(读面裁决:reset/EOF 对读
// 无害、读可安全重试,结果不明语义不适用——维持现状只动 unsafe 方法腿,
// 与 adafcd9 的方法分类一致)。dial-refused→SERVER_BUSY 不回归由
// TestManagerProxyManagerDown 的 POST 腿与本文件合成钉测共同承担。
func TestManagerProxyDispatchedOperationConnectionBrokeAnswersUncertain(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // 读完请求体:派发事实在先
		panic(http.ErrAbortHandler)        // Manager 进程重启形态:连接关闭、无响应
	}))
	t.Cleanup(backend.Close)
	h := newManagerProxy(mustProxyWiring(t, backend.URL), fakeSessionResolver{}, fakeRoleOf, time.Now)

	decode := func(t *testing.T, rec *httptest.ResponseRecorder) (errs.Code, string) {
		t.Helper()
		var env struct {
			Error errs.Body `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode envelope %q: %v", rec.Body.String(), err)
		}
		return env.Error.Code, env.Error.Message
	}

	t.Run("post dispatched then connection closed answers uncertain", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/manager/storage/spaces", strings.NewReader(`{"size_mib":1024}`))
		req.Header.Set("Cookie", api.SessionCookieName+"=admin-session; "+api.CSRFCookieName+"=csrf-echo")
		req.Header.Set(api.CSRFHeaderName, "csrf-echo")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		code, msg := decode(t, rec)
		if rec.Code != http.StatusServiceUnavailable || code != errs.CodeOperationUncertain {
			t.Fatalf("dispatched-then-connection-closed answer = %d %q, want 503 OPERATION_UNCERTAIN (the request was dispatched; its fate is unknown after the manager died)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(msg, "the effect may have landed") || !strings.Contains(msg, "observe the resulting state") {
			t.Fatalf("uncertain copy must carry the observe-close-out wording (the effect may have landed; observe before resubmitting), got %q", msg)
		}
		if strings.Contains(msg, "unreachable") {
			t.Fatalf("uncertain copy must not claim unreachable: %q", msg)
		}
	})

	t.Run("get on the same dead connection keeps server busy", func(t *testing.T) {
		rec := doProxy(h, http.MethodGet, "/api/v1/manager/storage/spaces", "admin-session", nil)
		requireProxyCode(t, rec, http.StatusServiceUnavailable, errs.CodeServerBusy)
	})
}

// TestManagerProxyTransportFailureLegClassification 钸非超时传输失败的折叠
// 腿分类(naslo-snpdg):同一「非超时」传输错误按「请求字节是否已出 Core」
// 的派发证据分腿。合成形态直接打折叠函数;EOF 真形态(裸 io.EOF)由
// TestManagerProxyDispatchedOperationConnectionBrokeAnswersUncertain 以
// 真实上游钉(panic(http.ErrAbortHandler) → 读完请求后关闭连接不回包)。
//
// 判别依据 = Go http client 的错误形状(stdlib 在出 transport 前剥掉
// nothingWrittenError/transportReadFromServerError 包装,transport.go):
//   - 裸 io.EOF / io.ErrUnexpectedEOF:远端读完请求后关闭连接不回包
//     (进程重启/被杀的干净关闭)——请求字节已写出 = 已派发;
//   - *net.OpError{Op 非 "dial"}:连接已建立(拨号已成功)后在途被重置
//     (Op:"read" 包 ECONNRESET)或写破(Op:"write")——请求至少处于在途;
//   - *net.OpError{Op:"dial"} 包 ECONNREFUSED:连接未建立、请求字节从未出
//     Core = 确认未派发,维持 SERVER_BUSY 不可达词(诚实)。
//
// write 形态的零写/半写从外部不可区分(stdlib 的 nothingWrittenError 包装
// 在 Transport.roundTrip 出口被剥),按保守侧折叠:UNCERTAIN 的多余一次
// 观察无害,SERVER_BUSY 的盲重发有害(部分写出时二次效应风险)。
// 读面(GET/HEAD/OPTIONS)维持 SERVER_BUSY:读无副作用、重试安全,结果不
// 明语义不适用(裁决记录:维持现状只动 unsafe 方法腿,与 adafcd9 的方法
// 分类一致;死闲连接的 errServerClosedIdle 形态同样维持不可达词)。
func TestManagerProxyTransportFailureLegClassification(t *testing.T) {
	answer := func(t *testing.T, method string, err error) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/manager/storage/spaces", nil)
		rec := httptest.NewRecorder()
		answerManagerProxyTransportFailure(rec, req, err)
		return rec
	}
	decode := func(t *testing.T, rec *httptest.ResponseRecorder) (errs.Code, string) {
		t.Helper()
		var env struct {
			Error errs.Body `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode envelope %q: %v", rec.Body.String(), err)
		}
		return env.Error.Code, env.Error.Message
	}
	requireUncertain := func(t *testing.T, method string, err error) {
		t.Helper()
		rec := answer(t, method, err)
		code, msg := decode(t, rec)
		if rec.Code != http.StatusServiceUnavailable || code != errs.CodeOperationUncertain {
			t.Fatalf("%s %v = %d %q, want 503 OPERATION_UNCERTAIN (dispatched; fate unknown)", method, err, rec.Code, msg)
		}
		if !strings.Contains(msg, "the effect may have landed") || !strings.Contains(msg, "observe the resulting state") {
			t.Fatalf("%s uncertain copy must carry the observe-close-out wording: %q", method, msg)
		}
		if strings.Contains(msg, "unreachable") {
			t.Fatalf("%s uncertain copy must not claim unreachable: %q", method, msg)
		}
	}
	requireServerBusy := func(t *testing.T, method string, err error) {
		t.Helper()
		rec := answer(t, method, err)
		code, msg := decode(t, rec)
		if rec.Code != http.StatusServiceUnavailable || code != errs.CodeServerBusy {
			t.Fatalf("%s %v = %d %q, want 503 SERVER_BUSY (dispatch evidence says not dispatched)", method, err, rec.Code, msg)
		}
		if !strings.Contains(msg, "unreachable") {
			t.Fatalf("%s server-busy copy must keep the unreachable fact: %q", method, msg)
		}
	}

	t.Run("eof after dispatch answers uncertain for unsafe methods", func(t *testing.T) {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			requireUncertain(t, method, io.EOF)
		}
	})

	t.Run("unexpected eof answers uncertain for unsafe methods", func(t *testing.T) {
		requireUncertain(t, http.MethodPost, io.ErrUnexpectedEOF)
	})

	t.Run("in-flight reset answers uncertain for unsafe methods", func(t *testing.T) {
		requireUncertain(t, http.MethodPost, &net.OpError{Op: "read", Err: syscall.ECONNRESET})
	})

	t.Run("broken write mid-body answers uncertain for unsafe methods", func(t *testing.T) {
		// 零写/半写从外部不可区分(stdlib 出口剥包装);保守侧 = UNCERTAIN。
		requireUncertain(t, http.MethodPost, &net.OpError{Op: "write", Err: syscall.EPIPE})
	})

	t.Run("dial refused stays server busy for both faces", func(t *testing.T) {
		refused := &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			requireServerBusy(t, method, refused)
		}
	})

	t.Run("read face keeps server busy on eof", func(t *testing.T) {
		// 读面裁决:读可安全重试,UNCERTAIN 语义不适用,维持现状。
		requireServerBusy(t, http.MethodGet, io.EOF)
	})
}

// TestManagerProxyExactPrefixFoldsToAPIRoot 钸管理段剥除的边界:精确挂载
// 路径 /api/v1/manager 折到 Manager 的 /api/v1 根(补头规则),深路径
// 逐段保留——nasm-rpjx Phase 3 前缀裁决(原 /manager/ui 透传腿随单一
// Web 构建裁决移除:Manager 不再服务任何 Web)。
func TestManagerProxyExactPrefixFoldsToAPIRoot(t *testing.T) {
	h, obs := proxyHarness(t, nil)
	rec := doProxy(h, http.MethodGet, "/api/v1/manager", "admin-session", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("exact prefix passthrough: status %d", rec.Code)
	}
	obs.mu.Lock()
	defer obs.mu.Unlock()
	if obs.path != "/api/v1" {
		t.Fatalf("upstream path = %q, want the folded /api/v1 root", obs.path)
	}
}
