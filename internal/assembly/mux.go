package assembly

// mux.go — HTTP 装配面(naslo-qko 收敛,cmd/nasd(已退役,naslo-mht4)/wiring.go 与
// cmd/nasd-e2e/harness.go 的两份 buildMux/handleHealthz/spaHandler 在此
// 同源):路由表驱动的 mux 组装是生产与 harness 共用的唯一形状,harness
// 的挂载差异(条件面/门外挂载)一律经路由表表达,不再各写一份组装逻辑。

import (
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"path"
	"runtime/debug"
	"strings"

	"naslo/internal/api"
	"naslo/internal/web"
)

// Route 是一个服务在 apiMux 上的挂载项(Patterns → 同一 Handler;装配
// 专有形状,不是领域抽象)。一到两个 pattern:精确路径与 "/" 后缀注册
// 同一 handler,保持既有 404 语义——否则 ServeMux 会对子树根做隐式 301
// 重定向。
type Route struct {
	Patterns []string
	Handler  http.Handler
}

// BuildMux 组装 nasd / nasd-e2e 共用的 HTTP 面。routes 挂进 /api/v1 门内
// 的 apiMux;openRoutes 是会话/CSRF 统一门之外的挂载(media 面同挂 CSRF
// 门由调用方逐项包好——门在路由项上,不在本函数)。/api/v1 子树先汇入
// apiMux,再整体过一层 CSRF double-submit 门(naslo-f10)——一处挂载,
// 不逐服务重复,已挂进 apiMux 的服务自动受门覆盖;方法分派与 405 语义
// 仍归 api 层自己的 mux(门只看会话 cookie 与 CSRF 回显,不认识路由表)。
// GET /healthz 是最小存活探针:既有代码没有探针约定(docs/audit 旧仓
// webui 有 healthz/readyz 先例),本装配按先例立 GET /healthz,只读、不
// 扩面;它不在 /api/v1 内,不过 CSRF 门,非 GET 答 405(方法语义不落
// SPA)。spa 是内嵌 Web 的兜底(naslo-z2g):仅接管非 API 的剩余页面
// 路径,未知 /api/v1 路径由 apiMux 答 404;未挂载的 /api/*、/healthz/*
// 命名空间由 mux 兜底答 typed 404 JSON(handleNamespaceNotFound,
// naslo-bq0m)——缺席不以 SPA HTML 200 伪装成功,绝不落 HTML。
func BuildMux(routes []Route, openRoutes []Route, spa http.Handler) http.Handler {
	apiMux := http.NewServeMux()
	for _, r := range routes {
		for _, p := range r.Patterns {
			apiMux.Handle(p, r.Handler)
		}
	}
	// /api/v1 子树兜底(naslo-698z):/api/v1 已挂载,其下未知路径此前落
	// Go 默认纯文本 404("404 page not found"),JSON 客户端把它折叠成
	// INTERNAL——未接线的 capability 面(如备份引擎缺席时的 protection
	// 族)对调用方必须是「诚实的路由缺席」信封,不是内部错误。状态码维持
	// 404(装配探针按状态钉 Unwired/NeedsBackupWiring 条目的缺席),只换
	// 信封形状;兜底只对未匹配任何注册 pattern 的路径生效,已注册路由与
	// 门外挂载不受影响。
	apiMux.Handle("/", http.HandlerFunc(handleAPIV1NotFound))
	csrf := api.CSRFMiddleware(apiMux)
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		handleHealthz(w, req)
	})
	mux.Handle("/api/v1", csrf)
	mux.Handle("/api/v1/", csrf)
	// 门外挂载(openRoutes):每项自带门(如 media 面同挂 CSRF),挂载点
	// 与 /api/v1 同级,更长 pattern 优先于 SPA 兜底。
	for _, r := range openRoutes {
		for _, p := range r.Patterns {
			mux.Handle(p, r.Handler)
		}
	}
	// 命名空间兜底(naslo-bq0m):未挂载的 /api/* 前缀(如媒体面未开启时
	// 的 /api/media/*)与 /healthz/* 子路径不落 SPA——「能力面未装配」若
	// 以 SPA HTML 200 回答,JSON 客户端(如 web/e2e 的 404 门)拿到
	// 200 HTML 解析即炸,缺席被伪装成成功。已注册前缀(/api/v1、已挂载
	// openRoutes、/healthz)由更长 pattern 优先命中,不受本兜底影响;
	// spa 缺席时本兜底同样生效(命名空间语义不依赖 SPA 是否存在)。
	// /api 与 /api/ 同时注册,避免 ServeMux 对子树根的隐式 301(与
	// Route 注释的既有约定同理由)。
	notMounted := http.HandlerFunc(handleNamespaceNotFound)
	mux.Handle("/api", notMounted)
	mux.Handle("/api/", notMounted)
	mux.Handle("/healthz/", notMounted)
	if spa != nil {
		mux.Handle("/", spa)
	}
	return recoverToEnvelope(mux)
}

// recoverToEnvelope 把 handler panic 收敛为 errs 信封(naslo-utgzi ④):
// net/http 对 panic 的默认处置是记栈后断开连接——客户端看到的是裸连接
// 重置,JSON 调用方把它折叠成网络层故障,拿不到任何可归因的错误面。装配
// 面是全部生产 handler 的单一 choke point,在这里统一 recover:
//   - 未提交响应头的 panic 答 INTERNAL 500 信封(词形与 internal/api
//     writeErrorFallback 的空 face 形逐字同源:不泄露 panic 值与栈,细节
//     只进服务端日志);
//   - 已提交响应头(流式/SSE 中途)的 panic 无法再换信封,如实保留已发
//     字节,连接随 handler 返回自然收尾;
//   - http.ErrAbortHandler 是调用方的显式中止意图,原样重抛交还
//     net/http 的静默中止语义,不伪装修复;
//   - events 总线的 safeFilter 已在本层之前收敛事件滤镜 panic(例外已
//     收敛),能走到这里的 panic 都是 handler 自身缺陷,响亮呈现不静默。
func recoverToEnvelope(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &panicGuardResponseWriter{ResponseWriter: w}
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			log.Printf("assembly: handler panic (%s %s): %v\n%s", r.Method, r.URL.Path, v, debug.Stack())
			if rec.committed {
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"code":"INTERNAL","message":"internal error"}}`))
		}()
		h.ServeHTTP(rec, r)
	})
}

// panicGuardResponseWriter 只记录响应头是否已提交(WriteHeader/Write 任
// 一发生即 committed),自身不改变任何响应字节。Unwrap 让
// http.NewResponseController 穿透到底层 writer(SSE 的 rc.Flush 需要),
// Flusher/Hijacker 等能力不因本包装缺席。
type panicGuardResponseWriter struct {
	http.ResponseWriter
	committed bool
}

func (w *panicGuardResponseWriter) WriteHeader(code int) {
	w.committed = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *panicGuardResponseWriter) Write(b []byte) (int, error) {
	w.committed = true
	return w.ResponseWriter.Write(b)
}

func (w *panicGuardResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// handleAPIV1NotFound 是 /api/v1 已挂载子树内未知路径的兜底(naslo-698z):
// 信封与命名空间兜底(handleNamespaceNotFound,naslo-bq0m)同形 typed 404。
// 诚实缺席:路径没挂载就是没挂载(典型:可选 capability 未接线),绝不以
// 内部错误或 SPA HTML 伪装;本兜底对一切方法同一回答,方法语义(405)仍归
// 已注册 pattern 自己的 mux。
func handleAPIV1NotFound(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"naslo: no route is mounted under /api/v1"}}`))
}

// APIV1NotFound 是 handleAPIV1NotFound 的导出形态:manager 命名空间等
// 以 /api/v1/* 为目标词汇的挂载 mux 复用同一兜底信封(字面值由 mux_test
// apiV1NotFoundBody 钉住;naslo-mht4 起 cmd/nasd-e2e 的 manager 命名
// 空间消费——缺席面在前缀内如实答缺席,词形与根 mux 一致)。
var APIV1NotFound = http.HandlerFunc(handleAPIV1NotFound)

// handleNamespaceNotFound 是未挂载命名空间(/api/*、/healthz/*)的兜底:
// typed 404,信封与 internal/api 的 {"error":{"code","message"}} 同形
// (errs.CodeNotFound 的 wire 形状,字面值由 mux_test 钉住)。诚实缺席:
// 前缀没挂载就是没挂载,不以 200 HTML 伪装成功;方法语义(405)仍归
// 已挂载路由自己的 mux,本兜底对一切方法同一回答。
func handleNamespaceNotFound(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"naslo: no route is mounted under this prefix"}}`))
}

// handleHealthz 是最小存活探针:200 + 常量体。它不读控制库、不观察宿主
// ——liveness 只回答"进程活着并能应答 HTTP",readiness 是未来的独立问题。
func handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// SPAHandler 服务内嵌 dist(internal/web.Dist):静态资源按路径命中,其余
// 路径(桌面路由 /、/login 等)回 index.html 由前端路由接管。已注册的
// 前缀(/api/v1、/healthz、已挂载的门外 openRoutes)由更长的 mux pattern
// 优先命中,不会落到 SPA;未挂载的 /api/* 与 /healthz/* 前缀由 mux 的
// 命名空间兜底答 typed 404(handleNamespaceNotFound,naslo-bq0m),同样
// 不落 SPA——SPA 只接管非 API 的页面路径。dist 缺 index.html(未构建
// 前端)是装配错误,启动即拒绝——诚实缺席,不是空 SPA。
func SPAHandler() (http.Handler, error) {
	dist, err := web.Dist()
	if err != nil {
		return nil, fmt.Errorf("naslo: embedded web dist: %w", err)
	}
	fileServer := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if _, err := fs.Stat(dist, name); err != nil {
			// SPA fallback:未知路径回 index.html(前端路由决定 404 语义)。
			r.URL.Path = "/"
		}
		if r.URL.Path == "/" {
			// SPA 入口恒 no-cache(naslo-h2bj,部署事故面):可缓存性全在
			// 内容哈希的 assets 文件名上,index.html 是唯一入口且无校验器
			// (embed FS 零 mtime)——无 no-cache 时浏览器按启发式滞留旧
			// 入口,旧入口引用重部署后已删除的旧 bundle。每次重验,入口
			// 永远对齐当前部署;assets 不受影响。
			w.Header().Set("Cache-Control", "no-cache")
		}
		fileServer.ServeHTTP(w, r)
	}), nil
}
