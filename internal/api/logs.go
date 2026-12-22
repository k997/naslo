package api

// logs.go — NAS 运行日志在线查看面（naslo-uty.11，qna/03 §B4「System
// Logs → NAS 自身 + 已纳管 Provider/Managed App 关键日志，必要时高级
// 查看宿主日志」）。uty.7 交付的是 audit-events 审计读面；NAS 自身运行
// 日志（journal）在本面落点。
//
// 端点：
//
//	GET /api/v1/system-logs
//	    journal 尾部读取：scope（nas/managed 封闭词表）、unit 过滤、
//	    level（journal 优先级，上限语义）、时间窗（from）与游标
//	    （until，向前一页末行独占边界）、limit 预算。响应 SystemLogPage：
//	    entries（最新在前）+ hasMore + nextUntil（喂下一拍）+ partial
//	    （helper stdout 预算截断的诚实声明）。
//
// 纪律：
//   - 词汇单点在域：scope/level 词表、unit 会员、时间格式、limit 边界
//     全部由 logs.Reader 裁决（helper journal 族词形门的域侧镜像），
//     本面零复制——transport 只解查询形状；
//   - 授权：会话门 + 管理员门。宿主 journal 含服务内部诊断（路径、
//     账户操作痕迹），是管理事实；非管理员 403；角色逐次读
//     principal_roles 不缓存（audit/bundle 同裁决）；
//   - 敏感字段：呈现 = 事实的逐字段投影。journal 行不转写、不追加推测；
//     非 UTF-8 字节保持 "base64:" 显式编码（helper 投影纪律）；
//   - web 页面消费归 53j 管理页批次；本面先落 API 契约
//     （manifest/openapi 三向钉）。

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// MaxLogsQueryLimit mirrors the domain's MaxLimit (the transport refuses
// beyond the domain's bound before the store sees the query — the domain
// re-checks verbatim; 域是单点，本面只是提前拒绝的便利)。
const MaxLogsQueryLimit = 200

// SystemLogEntry is the transport projection of one journal line (domain
// logs.Entry, field-for-field; At rendered as the domain's canonical UTC).
type SystemLogEntry struct {
	At      string `json:"at"`
	Message string `json:"message"`
}

// SystemLogsQuery is the parsed request shape (transport vocabulary
// validation is the domain's job — this layer only decodes shape).
type SystemLogsQuery struct {
	Scope string
	Unit  string
	Level string
	From  string
	Until string
	Limit int
}

// SystemLogPage is the list response: one page plus the cursor that
// resumes backwards in time (empty when hasMore=false). Partial=true
// declares the page itself incomplete (helper capture budget).
type SystemLogPage struct {
	Scope     string           `json:"scope"`
	Unit      string           `json:"unit,omitempty"`
	Entries   []SystemLogEntry `json:"entries"`
	HasMore   bool             `json:"hasMore"`
	NextUntil string           `json:"nextUntil,omitempty"`
	Partial   bool             `json:"partial"`
}

// SystemLogsStore is the consumer-side view of the journal read face. The
// assembly implements it over the domain logs.Reader: typed refusals
// (SCHEMA_INVALID shape/vocabulary, NOT_FOUND unlisted units,
// DEPENDENCY_BLOCKED absent managed source, helper wire decisions)
// flow through verbatim.
type SystemLogsStore interface {
	ListSystemLogs(ctx context.Context, q SystemLogsQuery) (SystemLogPage, error)
}

// SystemLogsDeps carries the injected surfaces. Store, Sessions, and
// Authorize are required (fail-closed at construction: a journal read
// surface without an admin gate would leak host service internals).
type SystemLogsDeps struct {
	Store    SystemLogsStore
	Sessions SessionResolver
	// Authorize gates the read surface: non-nil error short-circuits
	// with a typed refusal (assembly implements the ADMIN role check
	// over principal_roles; audit/bundle 同裁决).
	Authorize func(ctx context.Context, uid string) error
	Now       func() time.Time
}

// SystemLogsService serves /api/v1/system-logs.
type SystemLogsService struct {
	store     SystemLogsStore
	sessions  SessionResolver
	authorize func(ctx context.Context, uid string) error
	now       func() time.Time
}

// NewSystemLogsService wires the journal read surface.
func NewSystemLogsService(deps SystemLogsDeps) (*SystemLogsService, error) {
	if deps.Store == nil {
		return nil, errs.E(errs.CodeInternal, "api: system logs requires a store")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: system logs requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: system logs requires an authorization gate")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &SystemLogsService{store: deps.Store, sessions: deps.Sessions, authorize: deps.Authorize, now: now}, nil
}

// Handler builds the routing.
func (s *SystemLogsService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "system logs").withFallbackFace("setup")
	mux.Handle("GET /api/v1/system-logs", g.admin(contextAdmin(s.authorize), s.handleList))
	return mux
}

func (s *SystemLogsService) handleList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	if err := s.authorize(r.Context(), principal.UID); err != nil {
		writeError(w, "setup", err)
		return
	}
	q, err := parseSystemLogsQuery(r)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	page, err := s.store.ListSystemLogs(r.Context(), q)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	if page.Entries == nil {
		page.Entries = []SystemLogEntry{}
	}
	writeJSON(w, http.StatusOK, page)
}

// parseSystemLogsQuery decodes query-parameter shape only: limit must be
// a positive integer within MaxLogsQueryLimit; every other parameter is
// passed through for the domain to judge scope/level vocabulary, unit
// membership and time format (single-point discipline — the transport
// never re-lists the journal vocabulary).
func parseSystemLogsQuery(r *http.Request) (SystemLogsQuery, error) {
	q := SystemLogsQuery{
		Scope: r.URL.Query().Get("scope"),
		Unit:  r.URL.Query().Get("unit"),
		Level: r.URL.Query().Get("level"),
		From:  r.URL.Query().Get("from"),
		Until: r.URL.Query().Get("until"),
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxLogsQueryLimit {
			return q, errs.E(errs.CodeSchemaInvalid,
				"system logs: limit must be an integer in [1,200]", "limit", v)
		}
		q.Limit = n
	}
	return q, nil
}
