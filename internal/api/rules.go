package api

// rules.go — 通知订阅规则 CRUD 面(naslo-04v,architecture.md §11.3:
// 规则是产品配置事实,发布链的规则半边)。此前规则只住域内内存注册表
// (921)与持久面(rules_store.go,v022)——本文件补传输半边:注册表没有
// 入口,配置就写不进去,Enqueue 的 fan-out 永远对着空注册表 typed
// NOT_FOUND。
//
// 端点:
//
//	GET    /api/v1/notification-rules
//	    全量规则,注册顺序(seq);空注册表回 [] 不是 null。
//	POST   /api/v1/notification-rules
//	    注册一条规则:请求体 NotificationRuleSpec,服务端铸造 uid 与
//	    created/updated(提交体不带 uid/时间,域 ValidateRule 裁决)。
//	    成功 201 + 规则投影;词汇/形状违规由域 ValidateRule 单点拒绝,
//	    typed SCHEMA_INVALID 逐字透传,本面零复制词汇知识。
//	DELETE /api/v1/notification-rules/{uid}
//	    撤销订阅(产品配置的删除,非账本 tombstone:既有投递记录是已落
//	    事实,不随规则删除回滚)。204 无体;未知 uid 404 NOT_FOUND 透传。
//
// 依赖方向(archtest 规则 (e),notify.go/sync.go 同模式):api 是公共
// 设施,不 import internal/domain/notify;域规则面经 RuleStore 消费者
// 小接口进入,装配(cmd/nasd)在 notify.Service 之上实现它,把域 Rule
// 逐字段投影为这里的 DTO(时间渲染 jsonx.FormatTime,零值 → 空串)。
// typed 拒绝逐字透传,响应只走 errs 信封。
//
// 授权裁决(naslo-pkod,architecture.md §11.3):规则注册表是部署级
// 产品配置,注册/撤销仅 NAS Admin 可执行;recipient 是投递目标,不是
// 所有权。写面顺序 = 会话门 → 管理角色门 → 形状门;全量列表保持会话
// 可读。角色判定由装配注入,构造期 nil 拒绝(t80 同款),本面不发明
// 域没有的主体所有权。CSRF 由装配层 CSRFMiddleware 把守。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// MaxRuleBodyBytes 是规则注册请求体预算(小定形:name/recipient/channel
// 三个 ≤128/≤256 字段 + 两个小词汇数组,8 KiB 远够)。
const MaxRuleBodyBytes = 8 << 10

// NotificationRuleSelector 是订阅过滤条件的投影(域 Selector 的镜像):
// 每个非空轴都必须命中,空轴 = 通配;至少一个条件(域裁决)。词汇校验
// 单点在域 ValidateRule,本面只搬运。
type NotificationRuleSelector struct {
	Severities    []string `json:"severities,omitempty"`
	Kinds         []string `json:"kinds,omitempty"`
	SubjectPrefix string   `json:"subjectPrefix,omitempty"`
}

// NotificationRuleSpec 是规则注册请求体:提交面形状(无 uid、无时间)。
type NotificationRuleSpec struct {
	Name      string                   `json:"name"`
	Recipient string                   `json:"recipient"`
	Channel   string                   `json:"channel"`
	Selector  NotificationRuleSelector `json:"selector"`
}

// NotificationRule 是一条已注册规则的投影(域 Rule 的逐字段镜像)。
// CreatedAt/UpdatedAt 为 jsonx 布局字符串,零值时间渲染空串(事实缺席,
// 不是零值化妆)。
type NotificationRule struct {
	UID       string                   `json:"uid"`
	Name      string                   `json:"name"`
	Recipient string                   `json:"recipient"`
	Channel   string                   `json:"channel"`
	Selector  NotificationRuleSelector `json:"selector"`
	CreatedAt string                   `json:"createdAt"`
	UpdatedAt string                   `json:"updatedAt"`
}

// RuleStore 是规则面的消费者小接口(装配在 internal/domain/notify 的
// rules_store.go 动词之上实现,typed 拒绝逐字透传):
//   - ListNotificationRules:注册顺序(seq)全量;空注册表 = 空切片;
//   - AddNotificationRule:校验+铸造+持久+审计一步;违规 typed
//     SCHEMA_INVALID;principal 是已认证会话主体 UID,装配据此登记
//     notify.rule.add 审计的 actor(§12,naslo-i7ou.8);
//   - RemoveNotificationRule:按 uid 撤销;未知 uid typed NOT_FOUND;
//     principal 同上,登记 notify.rule.remove 审计的 actor。
type RuleStore interface {
	ListNotificationRules(ctx context.Context) ([]NotificationRule, error)
	AddNotificationRule(ctx context.Context, principal string, spec NotificationRuleSpec) (NotificationRule, error)
	RemoveNotificationRule(ctx context.Context, principal, uid string) error
}

// RulesAuthorizer 是部署级通知规则写面的管理角色门(naslo-pkod)。
// 装配逐请求读取当前角色;typed 拒绝由本面逐字透传。
type RulesAuthorizer func(principal SessionPrincipal) error

// RulesDeps 是装配注入面。Store、Sessions 与 Authorize 必填(构造期
// fail-closed:没有会话或管理角色门的规则面不允许存在)。
type RulesDeps struct {
	Store     RuleStore
	Sessions  SessionResolver
	Authorize RulesAuthorizer
	Now       func() time.Time // nil → time.Now
}

// RulesService 服务 /api/v1/notification-rules。
type RulesService struct {
	store     RuleStore
	sessions  SessionResolver
	authorize RulesAuthorizer
	now       func() time.Time
}

// NewRulesService 接线规则 CRUD 面。
func NewRulesService(deps RulesDeps) (*RulesService, error) {
	if deps.Store == nil {
		return nil, errs.E(errs.CodeInternal, "api: notification rules require a store")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: notification rules require a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: notification rules require a management authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &RulesService{store: deps.Store, sessions: deps.Sessions, authorize: deps.Authorize, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *RulesService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "notification rules")
	mux.Handle("GET /api/v1/notification-rules", g.session(s.handleList))
	mux.Handle("POST /api/v1/notification-rules", g.admin(principalAdmin(s.authorize), s.handleAdd))
	mux.Handle("DELETE /api/v1/notification-rules/{uid}", g.admin(principalAdmin(s.authorize), s.handleRemove))
	return mux
}

// handleList 回注册表全量(注册顺序)。空集是 [] 不是 null(集合契约)。
func (s *RulesService) handleList(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	rules, err := s.store.ListNotificationRules(r.Context())
	if err != nil {
		writeError(w, "notification rules", err)
		return
	}
	if rules == nil {
		rules = []NotificationRule{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

// handleAdd 受理规则注册:会话门 → 管理角色门 → 严格解码(unknown field/重复键/
// 预算)→ 域(ValidateRule 单点校验、uid/时间服务端铸造、同事务审计)。
// 成功 201。
func (s *RulesService) handleAdd(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var spec NotificationRuleSpec
	if !decodeJSON(w, r, "notification rules", &spec, MaxRuleBodyBytes) {
		return
	}
	rule, err := s.store.AddNotificationRule(r.Context(), principal.UID, spec)
	if err != nil {
		writeError(w, "notification rules", err)
		return
	}
	writeJSON(w, http.StatusCreated, rule)
}

// handleRemove 撤销一条订阅。幂等边界由域裁决:未知 uid 404 透传。
func (s *RulesService) handleRemove(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	uid := r.PathValue("uid")
	if err := s.store.RemoveNotificationRule(r.Context(), principal.UID, uid); err != nil {
		writeError(w, "notification rules", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
