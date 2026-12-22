package api

// audit.go — 审计在线查看面(naslo-uty.7,architecture.md §10 系统设置:
// "NAS 相关日志"在线查看;02-requirements §12)。写面(uty.3)已把高危/
// 管理事实钉进 audit_events(v012);本文件补读半边:无读面则审计只进不
// 出,§12 的"管理员可读"落不了地。
//
// 端点:
//
//	GET /api/v1/audit-events
//	    审计事件列表:时间窗(from/to,定宽 jsonx UTC,闭区间)、
//	    action/source/result 精确过滤、(at,id) keyset 分页
//	    (afterAt/afterId 成对游标,正序时间线)。响应 AuditEventPage:
//	    events + hasMore + nextAfterAt/nextAfterId(末行游标,喂下一拍)。
//
// 纪律:
//   - 词汇单点在域:action/source/result 的合法性、时间格式、limit 边界
//     全部由 audit.List 裁决(uty.3 写面词汇表的镜像),本面零复制;
//   - 授权:会话门 + 管理员门。审计行含登录名等安全事实(audit/doc.go:
//     "管理员可读"),非管理员 403;角色事实读 principal_roles 行,
//     逐次读不缓存(support bundle 同裁决);
//   - 敏感字段:呈现 = 存储事实的逐字段投影。details 键名/值在写面
//     已按构造拒绝密钥材料(audit.validateDetails),读面原样透传,
//     不转写、不追加推测;actor_id 缺席渲染空串(缺席纪律,绝不化妆)。

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// MaxAuditQueryLimit mirrors the domain's MaxQueryLimit (the transport
// refuses beyond the domain's bound before the store sees the query —
// the domain re-checks verbatim; 域是单点,本面只是提前拒绝的便利)。
const MaxAuditQueryLimit = 200

// AuditEvent is the transport projection of one audit row (domain
// audit.Record, field-for-field; times rendered as stored — the write
// face already guarantees fixed-width jsonx UTC).
type AuditEvent struct {
	ID        string            `json:"id"`
	At        string            `json:"at"`
	Source    string            `json:"source"`
	ActorID   string            `json:"actorId,omitempty"`
	Action    string            `json:"action"`
	Target    string            `json:"target,omitempty"`
	Result    string            `json:"result"`
	Details   map[string]string `json:"details,omitempty"`
	CreatedAt string            `json:"createdAt"`
}

// AuditListQuery is the parsed request shape (transport vocabulary
// validation is the domain's job — this layer only decodes shape).
type AuditListQuery struct {
	From    string
	To      string
	Action  string
	Source  string
	Result  string
	AfterAt string
	AfterID string
	Limit   int
}

// AuditEventPage is the list response: one page plus the cursor that
// resumes the timeline (empty when hasMore=false).
type AuditEventPage struct {
	Events      []AuditEvent `json:"events"`
	HasMore     bool         `json:"hasMore"`
	NextAfterAt string       `json:"nextAfterAt,omitempty"`
	NextAfterID string       `json:"nextAfterId,omitempty"`
}

// AuditStore is the consumer-side view of the audit read face. The
// assembly implements it over internal/domain/audit.List: typed
// refusals (SCHEMA_INVALID shape/vocabulary, INTERNAL corrupt rows)
// flow through verbatim.
type AuditStore interface {
	ListAuditEvents(ctx context.Context, q AuditListQuery) ([]AuditEvent, bool, error)
}

// AuditDeps carries the injected surfaces. Store, Sessions, and
// Authorize are required (fail-closed at construction: an audit read
// surface without an admin gate would leak login names).
type AuditDeps struct {
	Store    AuditStore
	Sessions SessionResolver
	// Authorize gates the read surface: non-nil error short-circuits
	// with a typed refusal (assembly implements the ADMIN role check
	// over principal_roles; bundle support 同裁决)。
	Authorize func(ctx context.Context, uid string) error
	Now       func() time.Time
}

// AuditService serves /api/v1/audit-events.
type AuditService struct {
	store     AuditStore
	sessions  SessionResolver
	authorize func(ctx context.Context, uid string) error
	now       func() time.Time
}

// NewAuditService wires the audit read surface.
func NewAuditService(deps AuditDeps) (*AuditService, error) {
	if deps.Store == nil {
		return nil, errs.E(errs.CodeInternal, "api: audit requires a store")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: audit requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: audit requires an authorization gate")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &AuditService{store: deps.Store, sessions: deps.Sessions, authorize: deps.Authorize, now: now}, nil
}

// Handler builds the routing.
func (s *AuditService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "audit").withFallbackFace("setup")
	mux.Handle("GET /api/v1/audit-events", g.admin(contextAdmin(s.authorize), s.handleList))
	return mux
}

func (s *AuditService) handleList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	if err := s.authorize(r.Context(), principal.UID); err != nil {
		writeError(w, "setup", err)
		return
	}
	q, err := parseAuditQuery(r)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	events, hasMore, err := s.store.ListAuditEvents(r.Context(), q)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	if events == nil {
		events = []AuditEvent{}
	}
	page := AuditEventPage{Events: events, HasMore: hasMore}
	if hasMore && len(events) > 0 {
		page.NextAfterAt = events[len(events)-1].At
		page.NextAfterID = events[len(events)-1].ID
	}
	writeJSON(w, http.StatusOK, page)
}

// parseAuditQuery decodes query-parameter shape only: limit must be a
// positive integer within MaxAuditQueryLimit; every other parameter is
// passed through for the domain to judge vocabulary and format
// (single-point discipline — the transport never re-lists audit
// vocabulary).
func parseAuditQuery(r *http.Request) (AuditListQuery, error) {
	q := AuditListQuery{
		From:    r.URL.Query().Get("from"),
		To:      r.URL.Query().Get("to"),
		Action:  r.URL.Query().Get("action"),
		Source:  r.URL.Query().Get("source"),
		Result:  r.URL.Query().Get("result"),
		AfterAt: r.URL.Query().Get("afterAt"),
		AfterID: r.URL.Query().Get("afterId"),
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxAuditQueryLimit {
			return q, errs.E(errs.CodeSchemaInvalid,
				"audit: limit must be an integer in [1,200]", "limit", v)
		}
		q.Limit = n
	}
	return q, nil
}
