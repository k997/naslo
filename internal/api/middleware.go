package api

// middleware.go — 路由级会话/管理员中间件(naslo-ru62 样板收敛)。
//
// 收敛前每个服务面持有手写 guard/principal 副本(~45 份),由每个 handler
// 自行在函数体第一行调用——「忘了挂 guard」只能靠钉测兜底。收敛后,认证
// 是路由注册期的结构性必选:每条路由经 sessionGate.session / .admin /
// .public 之一注册,handler 在主体已解析之后才运行(会话门 → 角色门 →
// 请求形状的次序由中间件顺序钉死);handler 需要主体就收 SessionPrincipal
// 参数,不再有「先 guard 后干活」的手写仪式。
//
// wire 逐字不变(见 wire_shape_pin_test.go):401 缺席词逐面保留(face 词
// 表与各面前收敛副本一致;setup 的向导语特例经 authMessage 覆写),
// ResolveSession 的 typed 拒绝逐字透传,角色门的 typed 拒绝逐字透传。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// sessionHandler 是会话门之后的 handler 形状:主体已解析。
type sessionHandler func(w http.ResponseWriter, r *http.Request, p SessionPrincipal)

// adminGate 是路由级管理角色门:会话主体之外还可以看请求(上下文/头)。
type adminGate func(r *http.Request, p SessionPrincipal) error

// principalAdmin 适配 principal-only 的注入门(AppsAuthorizer 形状族)。
func principalAdmin(f func(SessionPrincipal) error) adminGate {
	return func(_ *http.Request, p SessionPrincipal) error { return f(p) }
}

// contextAdmin 适配 ctx+uid 形状的注入门(identity/audit/logs 族)。
func contextAdmin(f func(ctx context.Context, uid string) error) adminGate {
	return func(r *http.Request, p SessionPrincipal) error { return f(r.Context(), p.UID) }
}

// contextPrincipalAdmin 适配 ctx+principal 形状的注入门(selftest)。
func contextPrincipalAdmin(f func(ctx context.Context, p SessionPrincipal) error) adminGate {
	return func(r *http.Request, p SessionPrincipal) error { return f(r.Context(), p) }
}

// sessionGate 是一面的共享认证门。一个服务一个实例(Handler 构造期建),
// 面内全部路由经它注册。
type sessionGate struct {
	resolve SessionResolver
	now     func() time.Time
	face    string // 401 缺席词的词面(逐面历史词,见 wire_shape_pin_test.go)
	authMsg string // 401 消息;缺省 face+": session required"
	// fallbackFace 是 writeError 的 fallback 词:历史上借用 setup 渲染器的
	// 面(auth/audit/logs/account_sessions/identity_*/events)其 fallback
	// 词是 "setup",media/photos 是无前缀——与 401 词解耦逐字保留。
	fallbackFace string
}

// newSessionGate builds the face's gate. face is the face's historical word
// in its "<face>: session required" 401 and its writeError fallback.
func newSessionGate(resolve SessionResolver, now func() time.Time, face string) *sessionGate {
	if resolve == nil {
		// 构造期即红:无会话解析器的门是 fail-open 门,不允许存在
		// (各面 New*Service 的 nil 拒绝同裁决,这里是注册期再钉一道)。
		panic("api: session gate requires a session resolver")
	}
	if now == nil {
		now = time.Now
	}
	return &sessionGate{resolve: resolve, now: now, face: face, authMsg: face + ": session required", fallbackFace: face}
}

// withFallbackFace 覆写非 typed 错误的 fallback 词(历史词逐字保留,见
// fallbackFace 注)。
func (g *sessionGate) withFallbackFace(face string) *sessionGate {
	g.fallbackFace = face
	return g
}

// withAuthMessage 覆写 401 缺席词(setup 的 "setup: wizard session
// required" 特例)。
func (g *sessionGate) withAuthMessage(msg string) *sessionGate {
	g.authMsg = msg
	return g
}

// authenticate 解析会话;失败即已写应答(401 缺席 / typed 透传)。
func (g *sessionGate) authenticate(w http.ResponseWriter, r *http.Request) (SessionPrincipal, bool) {
	c, err := r.Cookie(SessionCookieName)
	if err != nil || c.Value == "" {
		writeError(w, g.face, errs.E(errs.CodeUnauthorized, g.authMsg))
		return SessionPrincipal{}, false
	}
	p, err := g.resolve.ResolveSession(c.Value, g.now())
	if err != nil {
		writeError(w, g.fallbackFace, err)
		return SessionPrincipal{}, false
	}
	return p, true
}

// session registers a session-gated route; the handler runs only after the
// principal is resolved.
func (g *sessionGate) session(next sessionHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := g.authenticate(w, r)
		if !ok {
			return
		}
		next(w, r, p)
	})
}

// admin registers an admin-gated route: session authentication, then the
// role gate, then (inside the handler) the request shape — the order is the
// semantics (admin_gate_test.go 全族钉测的次序裁决)。
func (g *sessionGate) admin(authorize adminGate, next sessionHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := g.authenticate(w, r)
		if !ok {
			return
		}
		if err := authorize(r, p); err != nil {
			writeError(w, g.fallbackFace, err)
			return
		}
		next(w, r, p)
	})
}

// usage registers an app-usage-gated route (naslo-uw6y): session
// authentication, then the face's per-request app usage gate, then the
// handler. The body is admin's — the separate name keeps the route table
// honest about which axis the gate speaks (app usage, architecture.md §7
// 「复验当前 NAS 会话、用户状态和应用授权」的第三项,not app management);
// the typed refusal vocabulary is the gate's own, passed through verbatim.
func (g *sessionGate) usage(authorize adminGate, next sessionHandler) http.Handler {
	return g.admin(authorize, next)
}

// public registers an intentionally unauthenticated route. The tier is an
// explicit word at registration (login/bootstrap/logout idempotency),
// never a default: a handler reachable without a session must say so.
func (g *sessionGate) public(next http.Handler) http.Handler {
	return next
}

// sessionToken returns the raw session cookie value of an authenticated
// request (faces that need the token itself — media/photos 的会话绑定流、
// account_sessions 的当前会话标记——在门之后读取)。
func sessionToken(r *http.Request) string {
	c, err := r.Cookie(SessionCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}
