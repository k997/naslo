package api

// account_sessions.go — 当前主体的会话查看/单撤面(naslo-0t4.5.5 Mobile T9;
// architecture.md §12 会话查看/撤销)。Web/Mobile 共用。
//
// 形状纪律(auth.go/logout.go 同款):
//   - 自助范围:两条路由都从会话 cookie 解析当前主体,列表与撤销一律
//     钉死在该主体自己的会话上——够不到别人的会话,也不接受请求方
//     提交的任意主体/会话哈希;选择器是持久化 token 哈希的 12 hex
//     前缀(auth.SessionIDPrefixLen),完整哈希不出面。
//   - GET /api/v1/account/sessions:ACTIVE 会话 oldest-first,逐条带
//     id(前缀)/issuedAt/idleExpiresAt/absoluteExpiresAt/current(是否
//     就是本次请求的会话)。
//   - DELETE /api/v1/account/sessions/{id}:撤销前缀匹配的本主体 ACTIVE
//     会话;撤掉当前会话等同登出那条会话(204)。撤销经注入的 Session-
//     Manager(域面负责持久化与 OnRevoke→SSE 拆流);结果(是否真的
//     撤了)经注入的审计缝落 audit_events(ActionSessionRevoke)。
//   - CSRF:DELETE 属 unsafe,挂 /api/v1 CSRF 树内。
//   - 错误 errs 信封;未知 id 是 NOT_FOUND(不区分"不存在/已失效",
//     不制造枚举差异)。

import (
	"context"
	"net/http"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// accountSessionIDLen 是出面会话 id 的长度(token 哈希 hex 前缀)。
// 与 auth.SessionIDPrefixLen 同值;api 不 import 域(archtest 规则 (e)),
// 域侧改长度时这里必须同步(两侧钉测各在)。
const accountSessionIDLen = 12

// AccountSession 是查看面的一条会话投影。
type AccountSession struct {
	ID              string `json:"id"`
	Current         bool   `json:"current"`
	IssuedAt        string `json:"issuedAt"`
	IdleExpiresAt   string `json:"idleExpiresAt"`
	AbsoluteExpires string `json:"absoluteExpiresAt"`
}

// SessionManager 是本面对会话域的消费者侧投影(装配适配 auth.
// SessionStore 的 ListSessions/RevokeByHashPrefix;解析当前会话复用
// SessionResolver)。
type SessionManager interface {
	ListSessions(principalUID string) ([]SessionView, error)
	RevokeSessionByID(principalUID, idPrefix string) (bool, error)
}

// SessionView 是域侧会话行的最小投影(哈希全量进、由本面截前缀)。
type SessionView struct {
	TokenHash         string
	IssuedAt          time.Time
	IdleExpiresAt     time.Time
	AbsoluteExpiresAt time.Time
}

// SessionRevocationAuditor 是撤销结果的审计缝(装配落 audit_events 的
// ActionSessionRevoke;缺席 = 无审计,但构造期要求显式注入——
// fail-closed 的折中:审计是正确性挂件,不是可选功能)。
type SessionRevocationAuditor interface {
	RecordSessionRevocation(ctx context.Context, actorUID, sessionID string, ok bool, at time.Time)
}

// AccountSessionsDeps 是装配注入面(构造期 fail-closed)。
type AccountSessionsDeps struct {
	Sessions SessionResolver
	Manager  SessionManager
	Audit    SessionRevocationAuditor
	// TokenHash 把原始会话 cookie 值哈希为持久化形态(auth.TokenHashHex
	// 注入;与 EventsDeps.TokenHash 同缝)。"current" 标记靠它比对本次
	// 请求的会话。必填(fail-closed)。
	TokenHash func(raw string) string
	Now       func() time.Time // nil → time.Now
}

// AccountSessionsService 服务查看/单撤两条路由。
type AccountSessionsService struct {
	sessions  SessionResolver
	manager   SessionManager
	audit     SessionRevocationAuditor
	tokenHash func(string) string
	now       func() time.Time
}

// NewAccountSessionsService 接线;三依赖缺一即拒组装。
func NewAccountSessionsService(deps AccountSessionsDeps) (*AccountSessionsService, error) {
	switch {
	case deps.Sessions == nil:
		return nil, errs.E(errs.CodeInternal, "api: account sessions requires a session resolver")
	case deps.Manager == nil:
		return nil, errs.E(errs.CodeInternal, "api: account sessions requires a session manager")
	case deps.Audit == nil:
		return nil, errs.E(errs.CodeInternal, "api: account sessions requires a revocation auditor")
	case deps.TokenHash == nil:
		return nil, errs.E(errs.CodeInternal, "api: account sessions requires a session token-hash")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &AccountSessionsService{sessions: deps.Sessions, manager: deps.Manager, audit: deps.Audit, tokenHash: deps.TokenHash, now: now}, nil
}

// Handler 构建路由;方法+路径分派,405 免费。
func (s *AccountSessionsService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "account").withFallbackFace("setup")
	mux.Handle("GET /api/v1/account/sessions", g.session(s.serveList))
	mux.Handle("DELETE /api/v1/account/sessions/{id}", g.session(s.serveRevoke))
	return mux
}

func (s *AccountSessionsService) serveList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	uid, raw := principal.UID, sessionToken(r)
	rows, err := s.manager.ListSessions(uid)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	own := make([]AccountSession, 0, len(rows))
	for _, row := range rows {
		if len(row.TokenHash) < accountSessionIDLen {
			// 持久化行不该有短哈希;出现即装配/数据破损,typed 拒绝
			// 整个列表,不静默截断单条。
			writeError(w, "setup", errs.E(errs.CodeInternal, "account: stored session row carries a malformed hash"))
			return
		}
		own = append(own, AccountSession{
			ID:              row.TokenHash[:accountSessionIDLen],
			Current:         row.TokenHash == s.tokenHash(raw),
			IssuedAt:        jsonx.FormatTime(row.IssuedAt.UTC()),
			IdleExpiresAt:   jsonx.FormatTime(row.IdleExpiresAt.UTC()),
			AbsoluteExpires: jsonx.FormatTime(row.AbsoluteExpiresAt.UTC()),
		})
	}
	writeJSON(w, http.StatusOK, struct {
		Sessions []AccountSession `json:"sessions"`
	}{own})
}

func (s *AccountSessionsService) serveRevoke(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	uid := principal.UID
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "account: session id is required"))
		return
	}
	revoked, err := s.manager.RevokeSessionByID(uid, id)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	s.audit.RecordSessionRevocation(r.Context(), uid, id, revoked, s.now())
	if !revoked {
		// 未知/已失效会话:同一 NOT_FOUND 答案,不区分两者。
		writeError(w, "setup", errs.E(errs.CodeNotFound, "account: no such session"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
