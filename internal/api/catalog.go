package api

// catalog.go — App catalog HTTP 面(naslo-6xx.3,architecture.md §7):
// 源列表/添加/移除、目录条目(向导第 1 步:选条目、看真实声明)、安装
// 向导(第 2 步:普通模式少量参数 / 高级模式 compose 原文透传)、应用
// 列表。
//
// 依赖方向(bundle.go/status.go 同款,archtest 规则 (b)/(e)):api 是
// 公共设施,不 import 业务领域;域事实经本文件的消费者侧小接口
// (CatalogSurface / CatalogAppsLister)进入,视图是本文件的投影类型
// (装配适配器从 internal/domain/apps 投影;typed 拒绝逐字透传)。
//
// §7 词汇面:「官方与第三方源在同一界面展示来源;不发明 Verified/
// Community 认证等级」——kind 是来源标注(provenance),本面只透出
// 域给的标注词;添加源请求**没有 kind 字段**(严格解码:带 kind 的
// 请求体 422,自封 Official 的入口在协议面就不存在,域层再兜一层)。
//
// 入口 URL:条目 thin metadata 声明 scheme/port/path,host 取请求的
// Host(去端口;IPv6 补方括号)——Core 返回连接信息(§7),不做通用
// 反代,不猜外部主机名。
//
// 面内纪律(identity-security.md §4):读面复用会话门;添加/移除源与安装
// 是管理写面,会话后必过 NAS Admin 角色门;JSON 严格解码(unknown
// field/重复键=422);
// 请求体预算:源 16 KiB、安装 = compose 域预算(1 MiB)+ 64 KiB(高级
// 模式透传 compose 原文,域层预算仍是权威,本面先行同向兜底);错误
// 一律 errs 信封;CSRF 由装配层既有 CSRFMiddleware 包裹本 mux(与
// bundle/files 同姿势,不在此重复)。
//
// 安装幂等键(naslo-6p6,sync.go 先例的第 5 面):POST install 必带
// Idempotency-Key 头——缺席 428 PRECONDITION_REQUIRED(upload commit 的
// If-Match 必填先例)、超 MaxIdempotencyKeyBytes 422 SCHEMA_INVALID(键
// 是账本键列值的传输预算,非语义判断)。键的绑定判断在域的安装账本
// (internal/domain/apps/catalog_ledger.go):同键 + sourceUid+entryId+
// params+customDataDir 的 canonical 形状 → 重放接回原 app 行(响应丢失
// 后的重试与首次执行同一 200 应答);同键异形状 → 409
// IDEMPOTENCY_KEY_REUSED。本面职责只是键门与逐字转发——键经请求视图的
// 传输专用字段(json:"-",绝不进 wire 体;带该名字段的请求体被严格解码
// 422)交给消费面,不复制任何账本语义。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
)

// 传输面预算。
const (
	// MaxCatalogSourceBodyBytes:源订阅请求体预算(name/url 两个字段)。
	MaxCatalogSourceBodyBytes = 16 << 10
	// MaxCatalogInstallBodyBytes:安装请求体预算(高级模式透传 compose
	// 原文 → compose 域预算 1 MiB + 参数/字段开销 64 KiB)。
	MaxCatalogInstallBodyBytes = (1 << 20) + (64 << 10)
)

// CatalogSourceView 是一个目录源的投影(kind = 来源标注,非认证等级)。
type CatalogSourceView struct {
	UID       string `json:"uid"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	URL       string `json:"url"`
	CreatedAt string `json:"createdAt"`
}

// CatalogParamView 是条目声明参数的投影(向导普通模式的表单项)。
type CatalogParamView struct {
	Name        string `json:"name"`
	Default     string `json:"default,omitempty"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// CatalogEntryPointView 是条目声明的访问入口。
type CatalogEntryPointView struct {
	Scheme string `json:"scheme"`
	Port   int    `json:"port"`
	Path   string `json:"path"`
}

// CatalogEntryView 是一个目录条目的投影(thin metadata + compose 原文;
// 高级模式展示的"真实声明"就是 Compose 字段本身)。
type CatalogEntryView struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Description string                  `json:"description,omitempty"`
	Icon        string                  `json:"icon,omitempty"`
	Thumbnail   string                  `json:"thumbnail,omitempty"`
	Screenshots []CatalogScreenshotView `json:"screenshots,omitempty"`
	Version     string                  `json:"version,omitempty"`
	Compose     string                  `json:"compose"`
	Params      []CatalogParamView      `json:"params,omitempty"`
	Entry       *CatalogEntryPointView  `json:"entry,omitempty"`
}

// CatalogScreenshotView is a source-provided, verified raster screenshot.
type CatalogScreenshotView struct {
	URL string `json:"url"`
	Alt string `json:"alt,omitempty"`
}

// AppVolumeMappingRequest 是安装请求里的可选数据映射声明(naslo-0g55d,
// QNA 02 F6=A:Generic 安装时选择 Storage Space/Shared Folder;稳定产品
// 引用而非宿主路径——域 VolumeSpec 同字段,域准入逐条校验、同事务落行;
// 外部 Compose 导入不携带该参数,导入不转换)。
type AppVolumeMappingRequest struct {
	Target  string `json:"target"`
	RefKind string `json:"refKind"`
	RefUID  string `json:"refUid"`
	RefPath string `json:"refPath,omitempty"`
}

// CatalogInstallRequest 是安装向导请求(普通模式:Params;高级模式:
// Compose 覆盖 = 用户透传的真实声明)。没有 kind 字段:向导只装
// Generic 应用。
type CatalogInstallRequest struct {
	SourceUID     string            `json:"sourceUid"`
	EntryID       string            `json:"entryId"`
	Name          string            `json:"name,omitempty"`
	Params        map[string]string `json:"params,omitempty"`
	Compose       string            `json:"compose,omitempty"`
	CustomDataDir string            `json:"customDataDir,omitempty"`
	// Volumes 是可选的数据映射声明批(naslo-0g55d):上限与词形由域
	// 准入 typed 拒绝。
	Volumes []AppVolumeMappingRequest `json:"volumes,omitempty"`
	// AcceptSecurityDeviations 是高级模式 compose 覆盖携带高危安全姿态
	// (privileged/敏感 bind 等)时的显式豁免开关(naslo-41uf1):缺席时
	// 此类声明安装 typed 428,清单在错误 details 里逐条可读。
	AcceptSecurityDeviations bool `json:"acceptSecurityDeviations,omitempty"`
	// IdempotencyKey 是传输专用字段(naslo-6p6):由 handleInstall 从
	// Idempotency-Key 头注入,json:"-" 使它绝不出现在 wire 体——请求体
	// 携带该名字段被严格解码 422(键只属头,不属体)。消费面(装配投影)
	// 把它逐字转入域 CatalogInstallSpec.IdempotencyKey。
	IdempotencyKey string `json:"-"`
	// LocalePreference comes from the standard Accept-Language header, not
	// the request body.
	LocalePreference string `json:"-"`
}

// CatalogAppView 是一条应用记录的投影(应用列表)。
type CatalogAppView struct {
	UID       string `json:"uid"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	// AutostartWithheldBySafeMode 是安全模式开机门的逐行事实(naslo-0wjy,
	// architecture.md §13:514):仅当安全模式 marker 在场且本行是
	// Generic(NAS 管理的第三方应用)时 true——ExternalCompose 的自主
	// 自启不被假装禁用,Official 的生命周期归专用集成代码,两者不标;
	// omitempty = 缺席即无断言,常态启动零 wire 变化。标注由装配的
	// 开机自动启动门完成(cmd/nasd appswiring.go),本面不 import 恢复域。
	AutostartWithheldBySafeMode bool `json:"autostartWithheldBySafeMode,omitempty"`
}

// CatalogInstallResponse 是安装向导应答:产品记录 + 入口(EntryURL 由
// 本面用请求 host 组装;Entry 为 nil 时无入口可给,如实省略)。
// Compose 是安装结果的 compose 投影(naslo-bvc:端口/卷进展示面;装配
// 在安装完成后对盘面文件现解析,失败如实省略——展示字段的缺席是诚实
// 事实,安装结局以 App 记录为准)。
type CatalogInstallResponse struct {
	App        CatalogAppView         `json:"app"`
	SourceKind string                 `json:"sourceKind"`
	Entry      *CatalogEntryPointView `json:"entry,omitempty"`
	// EntryURL 在应答组装时由本面填充(装配适配器不必知道请求 host)。
	EntryURL string          `json:"entryUrl,omitempty"`
	Compose  *AppComposeView `json:"compose,omitempty"`
}

// CatalogSurface 是 catalog 传输面的消费者侧小接口(装配从
// internal/domain/apps.Catalog 投影;typed 拒绝逐字透传)。
type CatalogSurface interface {
	ListSources(ctx context.Context) ([]CatalogSourceView, error)
	AddSource(ctx context.Context, actorID, name, url string) (CatalogSourceView, error)
	RemoveSource(ctx context.Context, actorID, uid string) error
	ListEntries(ctx context.Context, sourceUID, localePreference string) ([]CatalogEntryView, error)
	Install(ctx context.Context, actorID string, req CatalogInstallRequest) (CatalogInstallResponse, error)
}

// CatalogAppsLister 是应用列表的消费者侧小接口。
type CatalogAppsLister interface {
	ListApps(ctx context.Context) ([]CatalogAppView, error)
}

// CatalogDeps 是装配注入面。四项全部必填——缺会话门、管理角色门或安装路径的
// catalog 面不允许存在(fail-open 禁止)。
type CatalogDeps struct {
	Catalog   CatalogSurface
	Apps      CatalogAppsLister
	Sessions  SessionResolver
	Authorize CatalogAuthorizer // 管理源写入/安装的角色门,必填
	Now       func() time.Time  // nil → time.Now
}

// CatalogAuthorizer 是 catalog 管理写面的授权门(t80:仅 NAS Admin)。
type CatalogAuthorizer func(principal SessionPrincipal) error

// CatalogService 服务 /api/v1/apps(/catalog/…)。
type CatalogService struct {
	catalog   CatalogSurface
	apps      CatalogAppsLister
	sessions  SessionResolver
	authorize CatalogAuthorizer
	now       func() time.Time
}

// NewCatalogService 接线 catalog 面。
func NewCatalogService(deps CatalogDeps) (*CatalogService, error) {
	if deps.Catalog == nil {
		return nil, errs.E(errs.CodeInternal, "api: catalog requires a catalog surface")
	}
	if deps.Apps == nil {
		return nil, errs.E(errs.CodeInternal, "api: catalog requires an app lister")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: catalog requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: catalog requires an admin authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &CatalogService{
		catalog:   deps.Catalog,
		apps:      deps.Apps,
		sessions:  deps.Sessions,
		authorize: deps.Authorize,
		now:       now,
	}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *CatalogService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "apps")
	mux.Handle("GET /api/v1/apps", g.session(s.handleListApps))
	mux.Handle("GET /api/v1/apps/catalog/sources", g.session(s.handleListSources))
	mux.Handle("POST /api/v1/apps/catalog/sources", g.admin(principalAdmin(s.authorize), s.handleAddSource))
	mux.Handle("DELETE /api/v1/apps/catalog/sources/{id}", g.admin(principalAdmin(s.authorize), s.handleRemoveSource))
	mux.Handle("GET /api/v1/apps/catalog/sources/{id}/entries", g.session(s.handleListEntries))
	mux.Handle("POST /api/v1/apps/catalog/install", g.admin(principalAdmin(s.authorize), s.handleInstall))
	return mux
}

type catalogSourcesResponse struct {
	Sources []CatalogSourceView `json:"sources"`
}

func (s *CatalogService) handleListSources(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	sources, err := s.catalog.ListSources(r.Context())
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	if sources == nil {
		sources = []CatalogSourceView{}
	}
	writeJSON(w, http.StatusOK, catalogSourcesResponse{Sources: sources})
}

type catalogAddSourceRequest struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// handleAddSource:请求体没有 kind 字段——来源标注不由调用方提供
// (用户添加的源在域层落 ThirdParty;带 kind 的请求体 422)。
func (s *CatalogService) handleAddSource(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req catalogAddSourceRequest
	if !decodeJSON(w, r, "apps", &req, MaxCatalogSourceBodyBytes) {
		return
	}
	src, err := s.catalog.AddSource(r.Context(), principal.UID, req.Name, req.URL)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, src)
}

func (s *CatalogService) handleRemoveSource(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	if err := s.catalog.RemoveSource(r.Context(), principal.UID, r.PathValue("id")); err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"uid": r.PathValue("id")})
}

type catalogEntriesResponse struct {
	SourceUID string             `json:"sourceUid"`
	Entries   []CatalogEntryView `json:"entries"`
}

func (s *CatalogService) handleListEntries(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	entries, err := s.catalog.ListEntries(r.Context(), r.PathValue("id"), r.Header.Get("Accept-Language"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	if entries == nil {
		entries = []CatalogEntryView{}
	}
	writeJSON(w, http.StatusOK, catalogEntriesResponse{
		SourceUID: r.PathValue("id"),
		Entries:   entries,
	})
}

type catalogAppsResponse struct {
	Apps []CatalogAppView `json:"apps"`
}

func (s *CatalogService) handleListApps(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	apps, err := s.apps.ListApps(r.Context())
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	if apps == nil {
		apps = []CatalogAppView{}
	}
	writeJSON(w, http.StatusOK, catalogAppsResponse{Apps: apps})
}

// handleInstall:安装向导。顺序即语义(sync.go handleResolve 同型):
// 会话门 → 幂等键形状(必填 428、预算 422)→ 请求体严格解码 → 账本面
// (键经传输专用字段逐字转发;绑定与重放判断在域的安装账本)。
// EntryURL 用请求 host 组装(§7 Core 返回连接信息;不做通用反代,不猜
// 外部主机名)。
func (s *CatalogService) handleInstall(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "apps", errs.E(errs.CodePreconditionRequired,
			"apps: install requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "apps", errs.E(errs.CodeSchemaInvalid,
			"apps: Idempotency-Key must be at most 200 bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return
	}
	var req CatalogInstallRequest
	if !decodeJSON(w, r, "apps", &req, MaxCatalogInstallBodyBytes) {
		return
	}
	req.IdempotencyKey = key
	req.LocalePreference = r.Header.Get("Accept-Language")
	res, err := s.catalog.Install(r.Context(), principal.UID, req)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	res.EntryURL = catalogEntryURL(r.Host, res.Entry)
	writeJSON(w, http.StatusOK, res)
}

// catalogEntryURL 从条目声明的入口 + 请求 host 组装访问 URL:Host 去
// 端口(IPv6 字面量补方括号);entry 为 nil 时返回空(无入口声明,
// 如实省略,不猜)。
func catalogEntryURL(host string, entry *CatalogEntryPointView) string {
	if entry == nil {
		return ""
	}
	hostname := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostname = h
	}
	if strings.Contains(hostname, ":") && !strings.HasPrefix(hostname, "[") {
		hostname = "[" + hostname + "]"
	}
	return fmt.Sprintf("%s://%s:%d%s", entry.Scheme, hostname, entry.Port, entry.Path)
}
