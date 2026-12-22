package jellyfin

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"naslo/internal/errs"
)

// §5.1 统一客户端身份:头形状逐字(实测:缺 DeviceId 上游 500,见包
// 注释"实测钉死");token 空场不出现。
func TestAuthHeaderShape(t *testing.T) {
	got := authHeader("Naslo", "nasd", "dev-1", "0.1.0", "tok-1")
	want := `MediaBrowser Client="Naslo", Device="nasd", DeviceId="dev-1", Version="0.1.0", Token="tok-1"`
	if got != want {
		t.Fatalf("auth header = %q, want %q", got, want)
	}
	anon := authHeader("Naslo", "nasd", "dev-1", "0.1.0", "")
	if strings.Contains(anon, "Token") {
		t.Fatalf("anonymous header leaked a token field: %q", anon)
	}
}

// 版本契约钉:12.1 线内通过;12.2/11.0/13.0 一律 UNSUPPORTED,消息带
// 观测版本(backend_contract_mismatch,README §10.1)。
func TestProbeInstanceVersionContract(t *testing.T) {
	identity := clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/System/Info/Public" {
			t.Errorf("unexpected probe path %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") == "" {
			t.Error("probe without the MediaBrowser identity header")
		}
		_, _ = w.Write([]byte(`{"Version":"12.1.0","Id":"srv-1","StartupWizardCompleted":false}`))
	}))
	defer srv.Close()
	info, err := ProbeInstance(context.Background(), srv.Client(), srv.URL, identity)
	if err != nil {
		t.Fatalf("12.1.0 refused: %v", err)
	}
	if info.ID != "srv-1" || info.StartupWizardCompleted {
		t.Fatalf("probe projection = %+v", info)
	}

	// 12.1 线内同版本不同 patch 通过;跨线与 prerelease 一律 UNSUPPORTED
	// (fail-closed,README §10.1:未知版本不得标记兼容)。
	accepted := []string{"12.1.0", "12.1.3"}
	for _, v := range accepted {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"Version":"` + v + `","Id":"srv-1"}`))
		}))
		if _, err := ProbeInstance(context.Background(), srv.Client(), srv.URL, identity); err != nil {
			srv.Close()
			t.Fatalf("version %s refused: %v", v, err)
		}
		srv.Close()
	}
	// naslo-jd8j:字符串前缀无词边界——12.10.0 以 "12.1" 为前缀且不带
	// "-",修前被误放行为契约内;12.1.0-rc.1(同线 prerelease)与
	// 121.1.0(前缀巧合外的数值越界)一并钉死:契约判定必须是结构化数值
	// 比较,不是子串匹配(真实版本历史 10.9→10.10 证明两位数 minor 必然
	// 出现)。
	for _, v := range []string{"12.2.0", "11.0.0", "13.0.0", "12.1.1-beta.1", "12.10.0", "12.1.0-rc.1", "121.1.0"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"Version":"` + v + `","Id":"srv-1"}`))
		}))
		_, err := ProbeInstance(context.Background(), srv.Client(), srv.URL, identity)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), v) {
			t.Fatalf("version %s not refused with observed version: %v", v, err)
		}
	}
}

// 上游错误归一化(九态映射,naslo-6xx.10):401 → DEPENDENCY_BLOCKED +
// backend_auth_invalid(401 不透传成客户端 401——客户端 naslo 会话本身
// 是好的);403 → PERMISSION_DENIED + permission_denied;404 → NOT_FOUND
// (上游资源缺席,九态外,诚实无词);500 → DEPENDENCY_BLOCKED +
// backend_unavailable。消息携带观测事实且不带管理凭据重试(结构性:本
// 包没有"换 key 再试"的代码路径)。
func TestUpstreamErrorNormalization(t *testing.T) {
	identity := clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}
	cases := []struct {
		status int
		code   string
		state  string
	}{
		{http.StatusUnauthorized, "DEPENDENCY_BLOCKED", "backend_auth_invalid"},
		{http.StatusForbidden, "PERMISSION_DENIED", "permission_denied"},
		{http.StatusNotFound, "NOT_FOUND", ""},
		{http.StatusInternalServerError, "DEPENDENCY_BLOCKED", "backend_unavailable"},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte("observed-fact"))
		}))
		e := userSession(srv.URL, srv.Client(), identity, "user-tok")
		var out map[string]any
		err := e.call(context.Background(), http.MethodGet, "/Items", nil, nil, &out)
		srv.Close()
		if err == nil {
			t.Fatalf("HTTP %d accepted", tc.status)
		}
		if !strings.Contains(err.Error(), tc.code) {
			t.Fatalf("HTTP %d folded to %v, want %s", tc.status, err, tc.code)
		}
		if got := errDetails(err)["mediaError"]; got != tc.state {
			t.Fatalf("HTTP %d carried mediaError %q, want %q", tc.status, got, tc.state)
		}
		if tc.status == http.StatusUnauthorized && errs.CodeDependencyBlocked.HTTPStatus() == http.StatusUnauthorized {
			t.Fatal("backend_auth_invalid must never surface to the client as 401")
		}
	}
}

// TestUpstreamErrorEnvelopeCarriesNoUpstreamRouteOrBody 钉 naslo-9n2z0:
// 客户端信封(message 与 details)不携带上游路由与响应体片段——被妥协的
// 上游不得借错误信封获得客户端可见文本通道(integrated-apps README §7
// 「后端具体 Jellyfin/Immich DTO 和路径不泄漏到客户端」;architecture.md
// §12 底层错误不泄露宿主敏感信息)。typed 码与九态词保留;上游 path 与
// 体片段只进服务端日志(运维可观测性在本断言内钉死)。
func TestUpstreamErrorEnvelopeCarriesNoUpstreamRouteOrBody(t *testing.T) {
	identity := clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}
	const route = "/System/SecretRoute"
	const bodyMark = "upstream-internal-body-fragment"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(bodyMark + " leaked"))
	}))
	defer srv.Close()

	var logBuf bytes.Buffer
	oldW := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(oldW)

	e := userSession(srv.URL, srv.Client(), identity, "user-tok")
	var out map[string]any
	err := e.call(context.Background(), http.MethodGet, route, nil, nil, &out)
	if err == nil {
		t.Fatal("HTTP 403 accepted")
	}
	var ee *errs.Error
	if !errors.As(err, &ee) {
		t.Fatalf("non-typed upstream refusal: %v", err)
	}
	// typed 码与九态词保留(归一化语义不变,只换载体)。
	if ee.Code != errs.CodePermissionDenied {
		t.Fatalf("code = %s, want PERMISSION_DENIED", ee.Code)
	}
	if got := ee.Details["mediaError"]; got != statePermissionDenied {
		t.Fatalf("mediaError = %q, want %q (the nine-state word must survive)", got, statePermissionDenied)
	}
	// 信封零上游路由/正文:message 与 details 都不携带。
	if strings.Contains(ee.Message, route) || strings.Contains(ee.Message, bodyMark) {
		t.Fatalf("client message carries the upstream route/body: %q", ee.Message)
	}
	for k, v := range ee.Details {
		if strings.Contains(v, route) || strings.Contains(v, bodyMark) {
			t.Fatalf("client detail %q carries the upstream route/body: %q", k, v)
		}
	}
	// 运维可观测性保留:路由与体片段必须落在服务端日志。
	if !strings.Contains(logBuf.String(), route) || !strings.Contains(logBuf.String(), bodyMark) {
		t.Fatalf("server log lost the upstream route/body: %q", logBuf.String())
	}
}

func TestNewHTTPClientDoesNotFollowSameHostRedirect(t *testing.T) {
	var followed atomic.Bool
	var forwardedToken atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Items" {
			w.Header().Set("Location", "/redirect-target")
			w.WriteHeader(http.StatusFound)
			return
		}
		if r.URL.Path == "/redirect-target" {
			followed.Store(true)
			forwardedToken.Store(strings.Contains(r.Header.Get("Authorization"), `Token="session-token"`))
			_, _ = w.Write([]byte(`{"Items":[]}`))
			return
		}
		t.Errorf("unexpected upstream path %q", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	identity := clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}
	endpoint := userSession(srv.URL, newHTTPClient(), identity, "session-token")
	var out map[string]any
	err := endpoint.call(context.Background(), http.MethodGet, "/Items", nil, nil, &out)
	if err == nil {
		t.Fatal("same-host redirect was followed and accepted")
	}
	if followed.Load() {
		t.Fatalf("same-host redirect target was requested; session token forwarded=%t", forwardedToken.Load())
	}
}

// TestJellyfinPathShapeGate 钉 naslo-kpsd0:上游路径的本层词形门——注入
// 形 id("../x"、"a/b"、含 ?/#/%/空格)在请求构建前拒绝,合法 REST 词与
// GUID 形 id 放行。防注入不再只依赖 api 层词形门(本包被其他调用方复
// 用时注入面在集成层关闭,immich naslo-9bbv 同姿势)。
func TestJellyfinPathShapeGate(t *testing.T) {
	// 注意边界:'/' 进 id 产生的是另一条「形状合法」的上游路由(段级
	// 注入),由各调用点的 id 形状门钉(api 层 media_id_shape_test)——
	// 本门关闭的是 URL 元字符、遍历段与控制字符。
	bad := []string{
		"/Items/../System/Info",
		"/Items/x?y=1",
		"/Items/x#frag",
		"/Items/%41",
		"/Items/a b",
		"Items/abc",
		"/Items//PlaybackInfo",
	}
	for _, p := range bad {
		if jellyfinPathShapeOK(p) {
			t.Fatalf("path %q passed the shape gate", p)
		}
	}
	good := []string{
		"/System/Info",
		"/Items/1712f33d-1452-4a76-94b7-cb84d9260878",
		"/Playlists/abc123/Items",
		"/UserFavoriteItems/0ff1c781-d543-48e4-97d4-07e7aa8fe9e0",
		"/Shows/123/Episodes",
	}
	for _, p := range good {
		if !jellyfinPathShapeOK(p) {
			t.Fatalf("path %q refused by the shape gate", p)
		}
	}
	// 经 e.call 的腿:注入形 path 在拨号前 typed 拒绝(零上游触达——
	// 用一个必然不可达的 base URL,若请求真的发出,错误形态是
	// DEPENDENCY_BLOCKED 而非 SCHEMA_INVALID)。
	e := endpoint{baseURL: "http://127.0.0.1:1", auth: "", client: http.DefaultClient}
	if err := e.call(context.Background(), http.MethodGet, "/Items/../System/Info", nil, nil, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("call with an injected path = %v, want SCHEMA_INVALID before any dial", err)
	}
}

// TestUpstreamEnvelopeCarriesNoRouteOrTransportText 钉 naslo-9n2z0 腿②:
// 传输面的客户端信封(message 与 details)不携带上游路由(Details["path"]
// 族,README §7)也不携带传输错文本(%v 可含上游 host:port,§12 宿主敏
// 感)——路由与传输错只进服务端日志(可观测性在本断言内钉死);typed 码、
// 九态词与拨号失败的 "is unreachable" 措辞族保留。
func TestUpstreamEnvelopeCarriesNoRouteOrTransportText(t *testing.T) {
	identity := clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}
	const route = "/Items"
	var logBuf bytes.Buffer
	oldW := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(oldW)

	// 拨号失败腿:已关闭的 httptest 端口,传输错文本自带可辨识 host:port。
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	e := userSession(deadURL, dead.Client(), identity, "user-tok")
	var out map[string]any
	err := e.call(context.Background(), http.MethodGet, route, nil, nil, &out)
	if err == nil {
		t.Fatal("dial failure accepted")
	}
	var ee *errs.Error
	if !errors.As(err, &ee) {
		t.Fatalf("non-typed transport refusal: %v", err)
	}
	if ee.Code != errs.CodeDependencyBlocked {
		t.Fatalf("code = %s, want DEPENDENCY_BLOCKED (typed code kept)", ee.Code)
	}
	if got := ee.Details["mediaError"]; got != stateBackendUnavailable {
		t.Fatalf("mediaError = %q, want %q (the nine-state word must survive)", got, stateBackendUnavailable)
	}
	if _, has := ee.Details["path"]; has {
		t.Fatalf("client details carry the upstream route key: %v", ee.Details)
	}
	if strings.Contains(ee.Message, route) {
		t.Fatalf("client message carries the upstream route: %q", ee.Message)
	}
	if !strings.Contains(ee.Message, "is unreachable") {
		t.Fatalf("dial-failure wording family lost: %q", ee.Message)
	}
	if strings.Contains(ee.Message, deadURL) {
		t.Fatalf("client message carries the transport error text (host:port, §12): %q", ee.Message)
	}
	if !strings.Contains(logBuf.String(), route) || !strings.Contains(logBuf.String(), deadURL) {
		t.Fatalf("server log lost the route/transport text: %q", logBuf.String())
	}
}
