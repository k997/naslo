package assembly

// mux_test.go — HTTP 装配面的命名空间兜底验收(naslo-bq0m):
//   - 未挂载的 /api/* 门外前缀(如媒体面未开启时的 /api/media/*)答
//     typed 404 JSON,信封与 internal/api 的 errs.CodeNotFound wire 形状
//     同形,绝不落 SPA HTML 200;
//   - 已注册前缀(/api/v1 门内路由、已挂载 openRoutes、GET /healthz)
//     由更长 pattern 优先命中,行为不变;
//   - 非 /api 页面路径仍落 SPA 兜底;/healthz/* 子路径随命名空间兜底答
//     404(与 BuildMux 文档「spa 仅接管非 API 剩余路径」一致)。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"naslo/internal/errs"
)

// notMountedBody 是 handleNamespaceNotFound 的 wire 字面值:与
// errs.CodeNotFound 信封同形,在这里逐字钉住,漂移即红。
const notMountedBody = `{"error":{"code":"NOT_FOUND","message":"naslo: no route is mounted under this prefix"}}`

// apiV1NotFoundBody 是 /api/v1 子树兜底(handleAPIV1NotFound,naslo-698z)
// 的 wire 字面值:与命名空间兜底同形的 typed 404 信封,逐字钉住。
const apiV1NotFoundBody = `{"error":{"code":"NOT_FOUND","message":"naslo: no route is mounted under /api/v1"}}`

// stubHandler 写一行标记体,用于辨认请求落到了哪个 handler。
func stubHandler(marker string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(marker))
	})
}

// buildTestMux 组一个最小装配:/api/v1/ping 门内路由、/api/media 门外
// 路由(已挂载形态)、标记 SPA。未挂载形态由调用方传 openRoutes=nil。
func buildTestMux(openRoutes []Route) http.Handler {
	return BuildMux(
		[]Route{{Patterns: []string{"/api/v1/ping", "/api/v1/ping/"}, Handler: stubHandler("api-v1-ping")}},
		openRoutes,
		stubHandler("spa"),
	)
}

func doGet(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestUnmountedAPIPrefixReturnsTyped404 钉 naslo-bq0m 验收标准 1:未挂载
// 的 /api/* 前缀答 typed 404 JSON(不是 200 HTML,也不是重定向),对一切
// 方法同一回答。
func TestUnmountedAPIPrefixReturnsTyped404(t *testing.T) {
	mux := buildTestMux(nil) // 媒体面未开启:openRoutes 为空
	for _, tc := range []struct {
		name   string
		method string
		path   string
	}{
		{"media subtree get", http.MethodGet, "/api/media/anything"},
		{"media subtree post", http.MethodPost, "/api/media/anything"},
		{"media root", http.MethodGet, "/api/media"},
		{"api root", http.MethodGet, "/api"},
		{"unknown api prefix", http.MethodGet, "/api/v2/whatever"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404; body = %q", rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Fatalf("Content-Type = %q, want application/json", ct)
			}
			if got := rec.Body.String(); got != notMountedBody {
				t.Fatalf("body = %s, want %s", got, notMountedBody)
			}
			// 信封形状与 errs typed 词汇同源:逐字段对上 CodeNotFound。
			var env errs.Envelope
			if err := json.Unmarshal([]byte(rec.Body.String()), &env); err != nil {
				t.Fatalf("body is not a valid envelope: %v", err)
			}
			if env.Error.Code != errs.CodeNotFound {
				t.Fatalf("code = %q, want %q", env.Error.Code, errs.CodeNotFound)
			}
		})
	}
}

// TestMountedPrefixesUnaffected 钉 naslo-bq0m 验收标准 2 的注册侧:已注册
// 前缀由更长 pattern 优先命中,命名空间兜底不截胡。
func TestMountedPrefixesUnaffected(t *testing.T) {
	mux := buildTestMux([]Route{
		{Patterns: []string{"/api/media", "/api/media/"}, Handler: stubHandler("media-mounted")},
	})
	for _, tc := range []struct {
		name, path, wantBody string
	}{
		{"api v1 route", "/api/v1/ping", "api-v1-ping"},
		{"mounted open route", "/api/media/list", "media-mounted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doGet(t, mux, tc.path)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %q", rec.Code, rec.Body.String())
			}
			if got := rec.Body.String(); got != tc.wantBody {
				t.Fatalf("body = %q, want %q", got, tc.wantBody)
			}
		})
	}
}

// TestUnknownAPIv1PathStillAPI404 钉 /api/v1 子树内的未知路径语义
// (naslo-698z):由 apiMux 的 typed 兜底答 404 信封(与命名空间兜底同
// 形),不落 SPA HTML、不是 Go 默认纯文本——JSON 客户端按
// errs.CodeNotFound 词表诚实渲染「路由缺席」,不再折叠成 INTERNAL。
func TestUnknownAPIv1PathStillAPI404(t *testing.T) {
	mux := buildTestMux(nil)
	rec := doGet(t, mux, "/api/v1/definitely-not-a-route")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %q", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got == "spa" {
		t.Fatal("unknown /api/v1 path fell through to SPA")
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if got := rec.Body.String(); got != apiV1NotFoundBody {
		t.Fatalf("body = %s, want %s", got, apiV1NotFoundBody)
	}
	var env errs.Envelope
	if err := json.Unmarshal([]byte(rec.Body.String()), &env); err != nil {
		t.Fatalf("body is not a valid envelope: %v", err)
	}
	if env.Error.Code != errs.CodeNotFound {
		t.Fatalf("code = %q, want %q", env.Error.Code, errs.CodeNotFound)
	}
}

// TestNonAPIPathsFallToSPA 钉 naslo-bq0m 验收标准 2 的 SPA 侧:非 /api、
// 非 /healthz 的页面路径仍落 SPA 兜底,行为不变。
func TestNonAPIPathsFallToSPA(t *testing.T) {
	mux := buildTestMux(nil)
	for _, path := range []string{"/", "/login", "/settings/general"} {
		rec := doGet(t, mux, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200; body = %q", path, rec.Code, rec.Body.String())
		}
		if got := rec.Body.String(); got != "spa" {
			t.Fatalf("GET %s: body = %q, want SPA marker", path, got)
		}
	}
}

// TestHealthzSemanticsUnchanged 钉探针既有语义不变:GET /healthz 精确
// 命中 200 存活体,非 GET 答 405;/healthz/* 子路径随命名空间兜底答
// typed 404(此前落 SPA 200 HTML,与本文件文档不一致,naslo-bq0m 一并
// 收敛)。
func TestHealthzSemanticsUnchanged(t *testing.T) {
	mux := buildTestMux(nil)

	rec := doGet(t, mux, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz: status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != `{"status":"ok"}` {
		t.Fatalf("GET /healthz: body = %q, want ok probe body", got)
	}

	req := httptest.NewRequest(http.MethodPost, "/healthz", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz: status = %d, want 405", rec.Code)
	}

	rec = doGet(t, mux, "/healthz/deep")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /healthz/deep: status = %d, want 404; body = %q", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != notMountedBody {
		t.Fatalf("GET /healthz/deep: body = %s, want %s", got, notMountedBody)
	}
}

// TestNamespaceFallbackWithoutSPA 钉命名空间兜底不依赖 SPA 是否存在:
// spa=nil 时未挂载的 /api/* 仍是 typed 404 JSON(而非 ServeMux 默认的
// plain 404)。
func TestNamespaceFallbackWithoutSPA(t *testing.T) {
	mux := BuildMux(
		[]Route{{Patterns: []string{"/api/v1/ping"}, Handler: stubHandler("api-v1-ping")}},
		nil,
		nil,
	)
	rec := doGet(t, mux, "/api/media/anything")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %q", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != notMountedBody {
		t.Fatalf("body = %s, want %s", got, notMountedBody)
	}
}

// TestSPAIndexNoCache 钉 SPA 入口的缓存纪律(naslo-h2bj):index.html 恒
// no-cache——入口无校验器(embed FS 零 mtime),启发式缓存会让重部署后的
// 浏览器滞留旧入口、引用已删除的旧 bundle;assets 是内容哈希名,不在此
// 断言范围。
func TestSPAIndexNoCache(t *testing.T) {
	h, err := SPAHandler()
	if err != nil {
		t.Fatalf("SPAHandler: %v", err)
	}
	rec := doGet(t, h, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("index Cache-Control = %q, want no-cache", cc)
	}
}

// panicBody 是 recoverToEnvelope 的 INTERNAL 信封 wire 字面值(naslo-utgzi
// ④):与 internal/api writeErrorFallback 空 face 形逐字同源,在这里逐字
// 钉住,漂移即红。
const panicBody = `{"error":{"code":"INTERNAL","message":"internal error"}}`

// TestHandlerPanicAnswersInternalEnvelope 钳 naslo-utgzi ④ 验收:handler
// panic 不再以裸连接重置收场——未提交响应头的 panic 答 errs INTERNAL 500
// 信封,JSON 调用方拿到可归因的错误面而不是网络层故障。
func TestHandlerPanicAnswersInternalEnvelope(t *testing.T) {
	mux := BuildMux(
		[]Route{{Patterns: []string{"/api/v1/boom"}, Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("boom: handler defect")
		})}},
		nil,
		nil,
	)
	rec := doGet(t, mux, "/api/v1/boom")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body = %q", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != panicBody {
		t.Fatalf("body = %s, want %s", got, panicBody)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
}

// TestHandlerPanicAfterCommitKeepsPartialBody 钳流式语义:响应头/字节已
// 提交后发生的 panic 无法换信封——已发字节如实保留(不试图追加 JSON 破坏
// 流),连接随 handler 返回自然收尾。
func TestHandlerPanicAfterCommitKeepsPartialBody(t *testing.T) {
	mux := BuildMux(
		[]Route{{Patterns: []string{"/api/v1/stream"}, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("partial"))
			panic("mid-stream defect")
		})}},
		nil,
		nil,
	)
	rec := doGet(t, mux, "/api/v1/stream")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (headers already committed)", rec.Code)
	}
	if got := rec.Body.String(); got != "partial" {
		t.Fatalf("body = %q, want committed prefix %q only", got, "partial")
	}
}

// TestPanicGuardUnwrapPreservesResponseController 钳包装不破坏流式能力:
// SSE 生产面经 http.NewResponseController(w).Flush 刷帧,panicGuard 必须
// 经 Unwrap 把 Flusher 透出——包装缺席 Flusher 会让 rc.Flush 恒错。
func TestPanicGuardUnwrapPreservesResponseController(t *testing.T) {
	var sawFlusher bool
	mux := BuildMux(
		[]Route{{Patterns: []string{"/api/v1/sse"}, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			rc := http.NewResponseController(w)
			sawFlusher = rc.Flush() == nil
			w.WriteHeader(http.StatusOK)
		})}},
		nil,
		nil,
	)
	rec := doGet(t, mux, "/api/v1/sse")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !sawFlusher {
		t.Fatal("ResponseController.Flush failed through panicGuard wrapper: Flusher not reachable via Unwrap")
	}
}

// TestPanicGuardRethrowsErrAbortHandler 钳显式中止语义:http.ErrAbortHandler
// 是调用方的中止意图(hijacked 连接的标准退出路径),recoverToEnvelope 不得
// 伪装修复——原样重抛交还 net/http 的静默中止。测试面以「同值再 panic 且
// 未写 INTERNAL 信封」观察:httptest.Recorder 不是 net/http conn,rethrow
// 在测试进程里表现为本测试 goroutine 的 panic,按 defer 捕获核对。
func TestPanicGuardRethrowsErrAbortHandler(t *testing.T) {
	mux := BuildMux(
		[]Route{{Patterns: []string{"/api/v1/abort"}, Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic(http.ErrAbortHandler)
		})}},
		nil,
		nil,
	)
	rec := httptest.NewRecorder()
	func() {
		defer func() {
			v := recover()
			if v == nil {
				t.Fatal("http.ErrAbortHandler must be re-thrown, not swallowed")
			}
			if v != http.ErrAbortHandler {
				t.Fatalf("re-thrown panic value = %v, want http.ErrAbortHandler", v)
			}
		}()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/abort", nil)
		mux.ServeHTTP(rec, req)
	}()
	if got := rec.Body.String(); got == panicBody {
		t.Fatal("abort path must not answer the INTERNAL envelope")
	}
}
