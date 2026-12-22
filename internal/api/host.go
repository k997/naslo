package api

// host.go — 宿主主机名读面(naslo-jaq;53j.6 登记的缺口②:setup.nasName
// 是产品名非 hostname,overview 身份块对宿主主机名留空)。观察通道照
// status 面先例:api 经消费者小接口进入,观察源住域
// (internal/domain/system ObserveHostname,uname 级属性读),装配在
// 域源之上适配。
//
// 与 status 面的差异(刻意的,注释即裁决):hostname 读没有采样成本
// 也没有新鲜度窗口——一次 syscall 的即时属性,observe.Cache 只会引入
// 「何时过期」这个不存在的语义(纪律 10:无真实需求的抽象不引入)。
// 因此本面是两态投影:读到 → 200 + {hostname};观察通道失败 → typed
// 拒绝逐字上抛。没有 Unknown 形态可投影,响应不携带 collectedAt——
// 那会冒充一次不存在的采样。
//
// 面内纪律:会话门复用既有模式;GET only;errs 信封;读写管道是本面
// 私有副本(build.go 同款)。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// HostView 是一次宿主主机名读的传输投影。
type HostView struct {
	// Hostname 是内核 hostname(uname nodename);产品名(nasName)是
	// setup 面的事实,不经此面。
	Hostname string `json:"hostname"`
}

// HostReader 是主机名读面的消费者小接口。观察失败 typed 拒绝逐字透
// 传(域源保证不返回空串冒充读数)。
type HostReader interface {
	ReadHost(ctx context.Context) (HostView, error)
}

// HostDeps 是装配注入面。Reader 与 Sessions 必填(构造期 fail-closed)。
type HostDeps struct {
	Reader   HostReader
	Sessions SessionResolver
	Now      func() time.Time // nil → time.Now
	// Authorize 是可选的路由级管理门(nil = 仅会话门;principal 形,
	// StatusDeps.Authorize 同款)。
	Authorize func(SessionPrincipal) error
}

// HostService serves GET /api/v1/host.
type HostService struct {
	reader    HostReader
	sessions  SessionResolver
	now       func() time.Time
	authorize func(SessionPrincipal) error
}

// NewHostService 接线主机名读面。
func NewHostService(deps HostDeps) (*HostService, error) {
	if deps.Reader == nil {
		return nil, errs.E(errs.CodeInternal, "api: host requires a reader")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: host requires a session resolver")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &HostService{reader: deps.Reader, sessions: deps.Sessions, now: now, authorize: deps.Authorize}, nil
}

// Handler builds the routing. GET only; Go's method+path pattern answers
// wrong-method requests with 405.
func (s *HostService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "host")
	hostGate := g.session(s.serveHost)
	if s.authorize != nil {
		gate := func(_ *http.Request, p SessionPrincipal) error { return s.authorize(p) }
		hostGate = g.admin(gate, s.serveHost)
	}
	mux.Handle("GET /api/v1/host", hostGate)
	return mux
}

func (s *HostService) serveHost(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.reader.ReadHost(r.Context())
	if err != nil {
		writeError(w, "host", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
