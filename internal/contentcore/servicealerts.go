package contentcore

// servicealerts.go — 管理面告警事实摄入子树(/api/v1/service/alerts,
// naslo-m4m6 用户裁决:「Manager 产生告警,Core 统一通知与推送」)。
// Manager 观察/判定系统异常,经既有服务令牌门(loopback-only,凭据为
// 显式令牌头)把告警事实 POST 到这里;收件人、渠道、已读状态全归 Core:
// 规则订阅照常 fan-out,零规则时按管理员底线策略落纯站内行——严重系统
// 告警不因外部渠道未配置而丢失(§11.3 职责三分,2026-10-25)。
//
// 挂载条件与全族一致:部署服务令牌在场才挂(cfg.Manager);令牌缺席的
// 部署(未装可选 Manager)/api/v1/service/* 落兜底 typed 404,诚实缺席。
// Core 自身的离线 Manager 探测告警走 notify.Service 直摄,不经 HTTP。

import (
	"context"
	"net/http"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/notify"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// newServiceAlertsOverlay 把 alerts 摄入子树叠挂到服务协调面(最长前缀
// 胜出;其余 /api/v1/service/* 原样委托内层,servicefolders.go 同款)。
func newServiceAlertsOverlay(db *sqlite.DB, svc *notify.Service, inner http.Handler) http.Handler {
	mux := http.NewServeMux()
	alertsFace := &serviceAlertsFace{db: db, notify: svc}
	mux.Handle("POST /api/v1/service/alerts", alertsFace)
	mux.Handle("/", inner)
	return mux
}

// serviceAlertsFace 实现 alerts 摄入端点。db 只用于解析活跃管理员
// (底线收件人);判读与落库全在 notify 域。
type serviceAlertsFace struct {
	db     *sqlite.DB
	notify *notify.Service
}

// serviceAlertPayload 是 Manager 提交的告警事实形状(裁决原文;字段缺
// 一即 400,EventID 幂等)。
type serviceAlertPayload struct {
	EventID     string `json:"eventId"`
	IncidentKey string `json:"incidentKey"`
	Kind        string `json:"kind"`
	Severity    string `json:"severity"`
	SubjectRef  string `json:"subjectRef"`
	Reason      string `json:"reason"`
	Summary     string `json:"summary"`
}

func (h *serviceAlertsFace) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var p serviceAlertPayload
	if !decodeServiceJSON(w, r, &p, 64*1024) {
		return
	}
	fact := notify.ManagementFact{
		EventID:     p.EventID,
		Producer:    "manager",
		IncidentKey: p.IncidentKey,
		Kind:        notify.Kind(p.Kind),
		Severity:    notify.Severity(p.Severity),
		SubjectRef:  p.SubjectRef,
		Reason:      p.Reason,
		Summary:     p.Summary,
	}
	admins, err := activeAdminUIDs(r.Context(), h.db)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	res, err := h.notify.IngestManagementFact(r.Context(), fact, admins)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusAccepted, map[string]any{
		"accepted": true,
		"uids":     res.UIDs,
		"created":  res.Created,
		"merged":   res.Merged,
		// suppressed 是按角色收紧的留痕(naslo-rgaty):命中规则里指向非
		// 管理员收件人而被跳过的条数。计数进回执,发布方/审计可断言
		// 「少投了几条」,不是静默丢弃。
		"suppressed": res.Suppressed,
	})
}

// activeAdminUIDs 解析活跃管理员的主体 UID(底线收件人;裁决:管理告警
// 默认仅面向管理员,Core 负责最终收件人范围)。
func activeAdminUIDs(ctx context.Context, db *sqlite.DB) ([]string, error) {
	principals, err := identity.ListPrincipals(ctx, db)
	if err != nil {
		return nil, errs.E(errs.CodeInternal, "alerts: enumerate principals", "cause", err.Error())
	}
	var uids []string
	for _, p := range principals {
		if p.State != identity.StateActive {
			continue
		}
		role, ok, err := identity.PrincipalRole(ctx, db, p.UID)
		if err != nil {
			return nil, errs.E(errs.CodeInternal, "alerts: read role", "cause", err.Error())
		}
		if ok && role == identity.RoleAdmin {
			uids = append(uids, p.UID)
		}
	}
	return uids, nil
}
