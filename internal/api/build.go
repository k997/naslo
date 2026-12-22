package api

// build.go — NAS 构建信息读面(naslo-jaq;53j.6 登记的缺口①:无
// build/version 端点,overview 身份块留空)。版本事实来源是 cmd/nasd
// 的 version 常量(version 子命令打印的同一事实,单一出处,本面不造
// 第二个来源),经装配注入。
//
// 诚实边界(票据原文「版本=构建信息」):这个字符串是构建期注入的
// 标识(缺省 "0.0.0-dev"),不是运行时自描述的语义版本;面名用
// build 不用 version,就是把这句话钉进契约——wire 上永远同时携带
// goVersion/goos/goarch,呈现方把它当构建信息渲染,不冒充产品版本
// 语义。全部字段是展示用字符串,无行为判断消费它们。
//
// 面内纪律(identity-security.md §4):会话门复用 SessionCookieName +
// SessionResolver 既有模式;GET only;错误一律 errs 信封;读写管道是
// 本面私有副本(status.go/nativesvc.go 同款姿势,不与并行改动中的既
// 有文件共享非导出符号)。

import (
	"net/http"
	"time"

	"naslo/internal/errs"
)

// BuildView 是构建信息的传输投影。四个字段都是构建期事实,全部必填
// (装配缺任何一个就是接线错误,构造期 fail-closed——半份构建信息
// 只会让呈现方发明另一半)。
type BuildView struct {
	// Version 是构建期版本标识(与 nasd version 子命令同源)。
	Version string `json:"version"`
	// GoVersion 是编译本二进制的 Go 运行时标识。
	GoVersion string `json:"goVersion"`
	// GOOS/GOARCH 是目标平台(go tool dist 词汇)。
	GOOS   string `json:"goos"`
	GOARCH string `json:"goarch"`
}

// BuildDeps 是装配注入面。四个构建事实与 Sessions 必填(构造期
// fail-closed);Now 仅供会话门的时间裁决(nil → time.Now)。
type BuildDeps struct {
	Version   string
	GoVersion string
	GOOS      string
	GOARCH    string
	Sessions  SessionResolver
	Now       func() time.Time // nil → time.Now
	// Authorize 是可选的路由级管理门(nil = 仅会话门;principal 形,
	// StatusDeps.Authorize 同款)。
	Authorize func(SessionPrincipal) error
}

// BuildService serves GET /api/v1/build.
type BuildService struct {
	view      BuildView
	sessions  SessionResolver
	now       func() time.Time
	authorize func(SessionPrincipal) error
}

// NewBuildService 接线构建信息读面。空字段是装配错误(没有"不知道
// 自己版本号"的合法构建)。
func NewBuildService(deps BuildDeps) (*BuildService, error) {
	if deps.Version == "" || deps.GoVersion == "" || deps.GOOS == "" || deps.GOARCH == "" {
		return nil, errs.E(errs.CodeInternal, "api: build requires version, goVersion, goos and goarch")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: build requires a session resolver")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &BuildService{
		view: BuildView{
			Version: deps.Version, GoVersion: deps.GoVersion,
			GOOS: deps.GOOS, GOARCH: deps.GOARCH,
		},
		sessions: deps.Sessions, now: now, authorize: deps.Authorize,
	}, nil
}

// Handler builds the routing. GET only; Go's method+path pattern answers
// wrong-method requests with 405.
func (s *BuildService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "build")
	buildGate := g.session(s.serveBuild)
	if s.authorize != nil {
		gate := func(_ *http.Request, p SessionPrincipal) error { return s.authorize(p) }
		buildGate = g.admin(gate, s.serveBuild)
	}
	mux.Handle("GET /api/v1/build", buildGate)
	return mux
}

func (s *BuildService) serveBuild(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	writeJSON(w, http.StatusOK, s.view)
}
