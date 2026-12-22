package managercore

// lifecycleaudit.go — 生命周期审计的事实缝(naslo-cztn Phase 2;从
// cmd/nasd(已退役,naslo-mht4)/lifecycleaudit.go + gerberawiring.go 的 planApplyAuditReason
// 过渡复制,改包名,纪律说明随码保留):宿主副作用已经发生之后,结局
// 事实单独落 audit_events——审计写失败 loudly 记日志,不吞、不伪装动作
// 失败、不重试效果(sessionRevocationAuditor 同款)。

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"

	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/providers/instance"
)

// appendLifecycleAudit records outcome facts separately from the host effect.
// Audit failure is reported without changing the result or retrying the effect.
func appendLifecycleAudit(ctx context.Context, db instance.DB, actor, target string, action audit.Action, entered bool, result audit.Result, details map[string]string, cause error) {
	if actor == "" {
		return
	}
	if !entered {
		result = audit.ResultFailed
		var typed *errs.Error
		if errors.As(cause, &typed) && (typed.Code.HTTPStatus() == http.StatusForbidden || lifecycleSafetyRefusal(typed.Code)) {
			result = audit.ResultDenied
		}
		details["phase"] = "preflight"
	} else {
		details["phase"] = "completed"
	}
	if result != audit.ResultOK {
		details["reason"] = planApplyAuditReason(cause, "UNSETTLED_OUTCOME")
	}
	// Caller cancellation must not erase an already observed lifecycle fact.
	if err := db.Mutate(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
		return audit.AppendTx(context.WithoutCancel(ctx), tx, audit.Event{Source: audit.SourceAPI, ActorID: actor, Target: target, Action: action, Result: result, Details: details})
	}); err != nil {
		log.Printf("nas-manager: lifecycle audit write failed (action=%s target=%s result=%s): %v", action, target, result, err)
	}
}

// managerLifecycleRejectionAuditor 是拒绝审计腿(api.LifecycleRejectionAuditor
// 的装配适配):nasd lifecycleRejectionAuditor 的 Manager 形。
func managerLifecycleRejectionAuditor(db instance.DB) func(context.Context, string, string, string, error) {
	return func(ctx context.Context, actor, target, action string, cause error) {
		desired := "started"
		switch audit.Action(action) {
		case audit.ActionNativesvcStop:
			desired = "stopped"
		case audit.ActionSharingGerberaDeploy:
			desired = "deployed"
		case audit.ActionSharingGerberaStop:
			desired = "absent"
		}
		appendLifecycleAudit(ctx, db, actor, target, audit.Action(action), false, audit.ResultFailed, map[string]string{"desired_state": desired}, cause)
	}
}

// lifecycleSafetyRefusal 报告某 typed 码是否生命周期预检的安全拒绝(与
// nasd 同表:实例身份/词形门/环境门的确定性拒绝词)。
func lifecycleSafetyRefusal(code errs.Code) bool {
	switch code {
	case instance.CodeIdentityUnverified, instance.CodeIdentityChanged, instance.CodeIdentityDisputed, helper.CodeHelperGateRefused, helper.CodeHelperIdentityRefused, executil.CodeArgvRejected, executil.CodeEnvRejected:
		return true
	default:
		return false
	}
}

// planApplyAuditReason 是非 OK 事件的 typed reason:typed 错误带词表码,
// 其余按结算语义给稳定词(单行,进 details["reason"])。
func planApplyAuditReason(err error, fallback string) string {
	var typed *errs.Error
	if err != nil && errors.As(err, &typed) {
		return string(typed.Code)
	}
	return fallback
}
