package api

// bundle.go — Support Bundle HTTP 面(naslo-uty.4,architecture.md §12:
// support bundle 只收登记的诊断来源,内容和错误文本均脱敏,导出与下载
// 需要授权)。
//
// 依赖方向(archtest 规则 (b)/(e),与 setup.go/files.go 同模式):api
// 是公共设施,不 import 业务领域;脱敏与 grant 语义都在 internal/support
// 包内,本文件只做传输投影。internal/support 零业务领域 import,授权以
// 调用方呈现的事实进入:会话解析(SessionResolver,setup.go 的既有
// 消费者接口)+ 注入的 Authorize 导出门(装配接 RBAC 事实;包本身不
// 做 RBAC)。
//
// 脱敏三件套在本面的位置:
//   - 内容与错误文本脱敏发生在 internal/support.Build(唯一合成点);
//   - lint 整包门在 Build 与 Export 各跑一遍(字节离开系统的两道闸);
//   - 下载是 enforced one-shot:Open 在响应头写出**之前**消费 grant
//     (下载开始即 consumed + payload 释放;传输失败不可观测,取保守
//     方向,NX-0508②)。
//
// 拒绝词汇:未知/他人 grant 一律 404 同一回答(存在性不外泄);错
// token=401;consumed/expired 各自 410 typed(SUPPORT_GRANT_CONSUMED /
// SUPPORT_GRANT_EXPIRED,三态不互相冒充);容量满=503 SERVER_BUSY;
// lint 拒绝=500 INTERNAL(违规内容不进任何消息)。
//
// 面内纪律(identity-security.md §4):会话 cookie 复用 SessionCookieName,
// JSON 走严格解码(unknown field/重复键=422),body 限 16 KiB(本面
// 只有 level 一个字段),错误一律 errs 信封;CSRF 由装配层既有
// CSRFMiddleware 包裹本 mux(与 setup/files 同姿势,不在此重复)。

import (
	"net/http"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/support"
)

// bundleSessionResolver 适配信包面的 BundleSessions 到共享会话门
// (BundlePrincipal 与 SessionPrincipal 字段同形,直接投影)。
type bundleSessionResolver struct{ inner BundleSessions }

func (b bundleSessionResolver) ResolveSession(raw string, now time.Time) (SessionPrincipal, error) {
	p, err := b.inner.ResolveSession(raw, now)
	return SessionPrincipal{UID: p.UID, Name: p.Name}, err
}

// bundleAuthorizer 适配信包面的 BundlePrincipal 授权门(注入门签名不变,
// 装配零改动)。
func bundleAuthorizer(f func(BundlePrincipal) error) adminGate {
	return func(_ *http.Request, p SessionPrincipal) error {
		return f(BundlePrincipal{UID: p.UID, Name: p.Name})
	}
}

// 传输面常量。
const (
	// MaxBundleBodyBytes:导出请求体预算(16 KiB——level 一个字段的
	// 面,64 KiB 通用档之下再收紧)。
	MaxBundleBodyBytes = 16 << 10
	// DefaultBundleTTL 是导出 grant 的默认有效期:足够跑完一次人工
	// 下载,短于 tombstone 保留期。
	DefaultBundleTTL = 30 * time.Minute
	// downloadTokenQuery 是下载 token 的查询参数名。
	downloadTokenQuery = "token"
)

// BundlePrincipal 是导出/下载动作的已认证 actor(装配从会话解析投影;
// 独立类型,不与 setup.go 的 SessionPrincipal 耦合)。
type BundlePrincipal struct {
	UID  string
	Name string
}

// BundleSessions 是本面的会话解析消费者接口(装配适配器实现;typed
// 拒绝逐字透传)。
type BundleSessions interface {
	ResolveSession(rawToken string, now time.Time) (BundlePrincipal, error)
}

// BundleAuthorizer 是导出授权门:「导出与下载需要授权」的注入半环。
// 装配接 RBAC 事实(如 admin-only);返回 typed 拒绝逐字透传。
// nil 构造参数是装配错误,不默认放行(fail-open 禁止)。
type BundleAuthorizer func(principal BundlePrincipal) error

// BundleDeps 是装配注入面。
type BundleDeps struct {
	Builder     *support.Builder  // 注册好诊断来源的收集器(装配期注册)
	Exporter    *support.Exporter // grant store(dir 由装配定,0700)
	Sessions    BundleSessions
	Authorize   BundleAuthorizer
	Now         func() time.Time // nil → time.Now
	DownloadTTL time.Duration    // 0 → DefaultBundleTTL
}

// BundleService 服务 /api/v1/support。
type BundleService struct {
	builder   *support.Builder
	exporter  *support.Exporter
	sessions  BundleSessions
	authorize BundleAuthorizer
	now       func() time.Time
	ttl       time.Duration
}

// NewBundleService 接线支持包面。Builder、Exporter、Sessions、Authorize
// 全部必填——缺授权门的支持包面不允许存在(导出需要授权,arch.
// §12)。
func NewBundleService(deps BundleDeps) (*BundleService, error) {
	if deps.Builder == nil {
		return nil, errs.E(errs.CodeInternal, "api: bundle requires a builder")
	}
	if deps.Exporter == nil {
		return nil, errs.E(errs.CodeInternal, "api: bundle requires an exporter")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: bundle requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: bundle requires an export authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	ttl := deps.DownloadTTL
	if ttl == 0 {
		ttl = DefaultBundleTTL
	}
	return &BundleService{
		builder:   deps.Builder,
		exporter:  deps.Exporter,
		sessions:  deps.Sessions,
		authorize: deps.Authorize,
		now:       now,
		ttl:       ttl,
	}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *BundleService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(bundleSessionResolver{s.sessions}, s.now, "support")
	mux.Handle("POST /api/v1/support/bundles", g.admin(bundleAuthorizer(s.authorize), s.handleExport))
	mux.Handle("GET /api/v1/support/bundles/{id}", g.admin(bundleAuthorizer(s.authorize), s.handleStatus))
	mux.Handle("GET /api/v1/support/bundles/{id}/download", g.admin(bundleAuthorizer(s.authorize), s.handleDownload))
	return mux
}

type exportRequest struct {
	Level string `json:"level"`
}

type exportResponse struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Level     string `json:"level"`
	Token     string `json:"token"`
	ExpiresAt string `json:"expiresAt"`
}

// handleExport:构建(收集+mask+lint)→ 导出(再 lint → grant)。
// token 只在本应答出现一次;store 只落哈希。
func (s *BundleService) handleExport(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	principal := BundlePrincipal{UID: p.UID, Name: p.Name}
	var req exportRequest
	if !decodeJSON(w, r, "support", &req, MaxBundleBodyBytes) {
		return
	}
	level := support.Level(req.Level)
	if !level.Valid() {
		writeError(w, "support", errs.E(errs.CodeSchemaInvalid,
			"support: level must be \"basic\" or \"admin\"", "field", "level"))
		return
	}
	payload, err := s.builder.Build(r.Context(), level)
	if err != nil {
		// lint 拒绝在这里是 typed INTERNAL;违规内容不进任何消息。
		writeError(w, "support", err)
		return
	}
	info, token, err := s.exporter.Export(principal.UID, level, payload, s.ttl)
	if err != nil {
		writeError(w, "support", err)
		return
	}
	writeJSON(w, http.StatusOK, exportResponse{
		ID:        info.ID,
		Status:    string(info.Status),
		Level:     string(info.Level),
		Token:     token,
		ExpiresAt: jsonx.FormatTime(info.ExpiresAt),
	})
}

type statusResponse struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Level     string `json:"level"`
	ExpiresAt string `json:"expiresAt"`
}

// handleStatus:诚实三态读面。陌生 id 与他人 id 同一 404。
func (s *BundleService) handleStatus(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	principal := BundlePrincipal{UID: p.UID, Name: p.Name}
	info, err := s.exporter.Status(principal.UID, r.PathValue("id"))
	if err != nil {
		writeError(w, "support", err)
		return
	}
	writeJSON(w, http.StatusOK, statusResponse{
		ID:        info.ID,
		Status:    string(info.Status),
		Level:     string(info.Level),
		ExpiresAt: jsonx.FormatTime(info.ExpiresAt),
	})
}

// downloadTokenShape 是签发 token 的形态:64 位小写 hex。对不上形态的
// 值不可能是活凭据,在 schema 边界 422(与 setup.go 的 bootstrap token
// 同姿势),不惊动 store。
var downloadTokenShape = func() func(string) bool {
	const hexDigits = "0123456789abcdef"
	return func(s string) bool {
		if len(s) != 64 {
			return false
		}
		for i := 0; i < len(s); i++ {
			if !strings.ContainsRune(hexDigits, rune(s[i])) {
				return false
			}
		}
		return true
	}
}()

// handleDownload:一次性下载的强制点。顺序即语义:认证/授权 → token
// 形状 → exporter.Open(内部消费)→ **然后**才写响应头与字节。Open
// 返回后消费已持久化,写响应失败不可观测,消费不回滚(保守方向)。
func (s *BundleService) handleDownload(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	principal := BundlePrincipal{UID: p.UID, Name: p.Name}
	token := r.URL.Query().Get(downloadTokenQuery)
	if !downloadTokenShape(token) {
		writeError(w, "support", errs.E(errs.CodeSchemaInvalid,
			"support: token must be 64 lowercase hex characters", "field", "token"))
		return
	}
	payload, err := s.exporter.Open(principal.UID, r.PathValue("id"), token)
	if err != nil {
		writeError(w, "support", err)
		return
	}
	// 下载开始(头已写)= 消费已发生。
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=\"naslo-support-bundle.json\"")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// 脱敏诊断内容仍按私密下载面对待,拒绝中间层缓存(files_archive
	// 下载面同款政策,naslo-s1wgb)。
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}
