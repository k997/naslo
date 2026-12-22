package api

// search.go — 内容搜索 HTTP 面(naslo-d9x.7,architecture.md §6.3「查询、
// 摘要、缩略图和下载均按当前权限检查;索引记录不授予文件访问权」;
// 02-requirements §6 Shared Folder 可独立配置内容索引/全文搜索、§17
// 全局搜索的「已索引文件」入口)。本面只是 internal/domain/content
// 裁决的传输投影,零复制域语义:
//
//	PUT /api/v1/search/policies/{folderUid}
//	    启用一个 SharedFolder 的内容索引(域 EnableIndex;锚改变需重新
//	    启用,域重新钉锚)。与回收站策略同款小定形请求体。
//	DELETE /api/v1/search/policies/{folderUid}
//	    停用并删空派生行(域 DisableIndex:索引是可重建派生内容,禁用
//	    即删空;文件本体不动——与回收站「停用保留条目」语义相反,不
//	    在本面混淆)。
//	POST /api/v1/search/query
//	    全文检索(域 Search)。principal 只取会话;域侧逐候选过当前
//	    授权(files.read),DeniedCount 如实透出。诚实边界:索引是异步
//	    派生面,结果可能过时(滞后 = 扫描间隔 + 扫描时长),本面与域
//	    都不声称新鲜。纯读,无幂等键。
//	POST /api/v1/search/reindex
//	    重建(folderUid 缺省 = 全部启用 folder;域 Reindex:清空 + 重扫,
//	    索引丢失可重建)。同步有界(扫描窗口约束),答 200 + pass 报告。
//
// 依赖方向(trash.go/catalog.go 同款,archtest 规则 (b)/(e)):api 不
// import internal/domain/content;域事实经 SearchSurface 消费者小接口
// 进入,视图是本文件的投影类型(装配适配器逐字段搬运)。
//
// 不投影的域面:RunPass(周期扫描腿)是 cmd 装配的后台循环驱动
// (notifyWorkerLoop 同款:有界 ticker、typed 失败记日志不停摆),
// 不是用户可触发的 scoped 动作,不落路由。
//
// 面内纪律(trash.go 同款):会话门 SessionCookieName + SessionResolver;
// JSON 严格解码(unknown field/重复键=422);请求体预算 16 KiB;错误
// 一律 errs 信封;CSRF 由装配层既有 CSRFMiddleware 包裹本 mux。
// 索引启停与显式重建是目录级管理动作(naslo-pkod,§6.3),仅 NAS Admin
// 可执行:会话门 → 管理角色门 → 形状门。query 是权限过滤的读面,
// 保持会话可用;POST 方法不使查询成为管理写面。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// MaxSearchPolicyBodyBytes 是启用策略请求体预算(spaceUid/anchorRel 两个
// 字段的小定形;bundle 源档)。
const MaxSearchPolicyBodyBytes = 16 << 10

// MaxSearchQueryBodyBytes 是查询请求体预算(query + folderUids + limit 的
// 小定形)。
const MaxSearchQueryBodyBytes = 16 << 10

// SearchHitView 是一条已授权命中的投影(域 Hit 的逐字段镜像)。FolderPath/
// Anchored 是服务端权威折算的锚路径(naslo-rc2 ①):Anchored=true 时
// FolderPath 是该 hit folder 的视根相对锚(启用时钉入策略行),客户端据此
// 直接构建打开目标,不再依赖 sharing 列表快照;Anchored=false 是"折算不到"
// 的如实标记,FolderPath 不可用——客户端丢弃并计数,绝不伪造路径。
type SearchHitView struct {
	FolderUID  string `json:"folderUid"`
	Rel        string `json:"rel"`
	Snippet    string `json:"snippet"`
	FolderPath string `json:"folderPath"`
	Anchored   bool   `json:"anchored"`
}

// SearchResultView 是一次查询的诚实投影(域 SearchResult 逐字段搬运):
// DeniedCount 是当前授权拒掉的候选数;Limited 表示候选预算用尽。
type SearchResultView struct {
	Hits               []SearchHitView `json:"hits"`
	DeniedCount        int             `json:"deniedCount"`
	CandidatesExamined int             `json:"candidatesExamined"`
	Limited            bool            `json:"limited"`
}

// SearchFolderPassView 是一个 folder 扫描腿的投影(域 FolderPass 逐字段
// 镜像;Error 非空 = 该 folder 本轮有保留意见,如实透出)。
// WindowExhausted/WalkCapped 是两道独立预算的诚实 partial 标记(域同款
// 语义:树没有走完,pass 只覆盖断点续走游标之后的段):前者是读窗触顶,
// 后者是走查条目上限触顶,已处理子段已清扫、游标已推进,下一拍续走。
type SearchFolderPassView struct {
	FolderUID       string `json:"folderUid"`
	Indexed         int    `json:"indexed"`
	Unchanged       int    `json:"unchanged"`
	SkippedType     int    `json:"skippedType"`
	SkippedOversize int    `json:"skippedOversize"`
	Removed         int    `json:"removed"`
	Swept           bool   `json:"swept"`
	WindowExhausted bool   `json:"windowExhausted"`
	WalkCapped      bool   `json:"walkCapped"`
	Error           string `json:"error,omitempty"`
}

// SearchReindexView 是一次重建的报告投影。
type SearchReindexView struct {
	Folders      []SearchFolderPassView `json:"folders"`
	AuditWarning string                 `json:"auditWarning,omitempty"`
}

// SearchSurface 是搜索传输面的消费者侧小接口(装配在
// internal/domain/content 之上实现;typed 拒绝逐字透传)。
type SearchSurface interface {
	// EnablePolicy / DisablePolicy 是 SharedFolder 启用开关的写面(域
	// EnableIndex/DisableIndex 的投影;停用删空派生行)。
	EnablePolicy(ctx context.Context, actor, folderUID, spaceUID, anchorRel string) error
	DisablePolicy(ctx context.Context, actor, folderUID string) error
	// Query 是权限过滤的全文检索(域 Search 的投影;principal 逐字转发)。
	Query(ctx context.Context, principal, raw string, folderUIDs []string, limit int) (SearchResultView, error)
	// Reindex 是重建腿(域 Reindex 的投影;folderUID "" = 全部启用)。
	Reindex(ctx context.Context, actor, folderUID string) (SearchReindexView, error)
}

// SearchAuthorizer 是目录级索引配置/重建的管理角色门(naslo-pkod)。
// 装配逐请求读取当前角色;typed 拒绝由本面逐字透传。
type SearchAuthorizer func(principal SessionPrincipal) error

// SearchDeps 是装配注入面。Surface、Sessions 与 Authorize 必填(构造期
// fail-closed:没有会话或管理角色门的搜索面不允许存在)。
type SearchDeps struct {
	Surface   SearchSurface
	Sessions  SessionResolver
	Authorize SearchAuthorizer
	Now       func() time.Time // nil → time.Now
}

// SearchService 服务 /api/v1/search。
type SearchService struct {
	surface   SearchSurface
	sessions  SessionResolver
	authorize SearchAuthorizer
	now       func() time.Time
}

// NewSearchService 接线搜索面。
func NewSearchService(deps SearchDeps) (*SearchService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: search requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: search requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: search requires a management authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &SearchService{surface: deps.Surface, sessions: deps.Sessions, authorize: deps.Authorize, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *SearchService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "search")
	mux.Handle("PUT /api/v1/search/policies/{folderUid}", g.admin(principalAdmin(s.authorize), s.handleEnablePolicy))
	mux.Handle("DELETE /api/v1/search/policies/{folderUid}", g.admin(principalAdmin(s.authorize), s.handleDisablePolicy))
	mux.Handle("POST /api/v1/search/query", g.session(s.handleQuery))
	mux.Handle("POST /api/v1/search/reindex", g.admin(principalAdmin(s.authorize), s.handleReindex))
	return mux
}

type searchPolicyRequest struct {
	SpaceUID  string `json:"spaceUid"`
	AnchorRel string `json:"anchorRel,omitempty"`
}

type searchPolicyResponse struct {
	FolderUID string `json:"folderUid"`
	Enabled   bool   `json:"enabled"`
}

// handleEnablePolicy 启用一个 SharedFolder 的内容索引(域 EnableIndex 的
// 投影;准入语义全部在域,本面零复制)。
func (s *SearchService) handleEnablePolicy(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req searchPolicyRequest
	if !decodeJSON(w, r, "search", &req, MaxSearchPolicyBodyBytes) {
		return
	}
	folderUID := r.PathValue("folderUid")
	if err := s.surface.EnablePolicy(r.Context(), principal.UID, folderUID, req.SpaceUID, req.AnchorRel); err != nil {
		writeError(w, "search", err)
		return
	}
	writeJSON(w, http.StatusOK, searchPolicyResponse{FolderUID: folderUID, Enabled: true})
}

// handleDisablePolicy 停用一个 SharedFolder 的内容索引。派生行删空(域
// 裁决:索引是可重建派生内容;文件本体不动)。
func (s *SearchService) handleDisablePolicy(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	folderUID := r.PathValue("folderUid")
	if err := s.surface.DisablePolicy(r.Context(), principal.UID, folderUID); err != nil {
		writeError(w, "search", err)
		return
	}
	writeJSON(w, http.StatusOK, searchPolicyResponse{FolderUID: folderUID, Enabled: false})
}

type searchQueryRequest struct {
	Query      string   `json:"query"`
	FolderUIDs []string `json:"folderUids,omitempty"`
	Limit      int      `json:"limit,omitempty"`
}

// handleQuery 全文检索(域 Search 的投影)。principal 只取会话,绝不取
// 请求体(身份判定不在 wire 上);逐候选授权与资源上限全部在域。
func (s *SearchService) handleQuery(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req searchQueryRequest
	if !decodeJSON(w, r, "search", &req, MaxSearchQueryBodyBytes) {
		return
	}
	res, err := s.surface.Query(r.Context(), principal.UID, req.Query, req.FolderUIDs, req.Limit)
	if err != nil {
		writeError(w, "search", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type searchReindexRequest struct {
	FolderUID string `json:"folderUid,omitempty"`
}

// handleReindex 重建(域 Reindex 的投影;同步有界,200 + pass 报告)。
// folderUid 缺省 = 全部启用 folder。
func (s *SearchService) handleReindex(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req searchReindexRequest
	if !decodeJSON(w, r, "search", &req, MaxSearchPolicyBodyBytes) {
		return
	}
	res, err := s.surface.Reindex(r.Context(), principal.UID, req.FolderUID)
	if err != nil {
		writeError(w, "search", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
