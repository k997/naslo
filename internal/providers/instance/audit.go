package instance

import (
	"context"
	"database/sql"

	"naslo/internal/domain/audit"
)

// auditSourceUnknown 是零值 AuditContext 的来源词(字面量钉测对
// audit.SourceUnknown)。
const auditSourceUnknown = "UNKNOWN"

// AuditContext 把发起管理动作的已认证主体从 API 面经装配适配带进写事务。
// 零值可用 = 来源未申报(UNKNOWN、无主体)。
type AuditContext struct {
	Source  string
	ActorID string
}

// RegisterAudit 是一次登记写入的可选审计发射(naslo-i7ou.6):装配期的
// 补登/复认(重启重建)不是管理决定,不传即零发射;操作方显式登记(如
// native.Control.Register)传一份,事件与登记行同事务落库。只在实际插入
// 登记行(OutcomeRegistered)时发射——OutcomeReused 的事务没有登记事实
// 可记,发射复认是假事实。
type RegisterAudit struct {
	Caller AuditContext
	// Action 必须是 audit 域白名单内的登记类动作(nativesvc.register);
	// 词外由 audit.AppendTx 按构造拒绝。
	Action string
	// Details 是 action 专属事实(如 unit/identity_ref);键与值由
	// audit.AppendTx 的 §12 白名单按构造把关。
	Details map[string]string
}

// RetireAudit builds the retirement event from the registration observed in
// the same transaction. Historical removed_scopes metadata is preserved;
// new retirements use an empty value because the scope store is retired.
// RetireAudit 是一次退场写入的可选审计发射。Details 闭包在事务内收到只有
// 该事务知道的事实(被退场的登记行),由调用方拼装 action 专属
// details——退场事件记录删除前核实的事实(§12),不由请求回显。
type RetireAudit struct {
	Caller  AuditContext
	Action  string
	Details func(retired Record) map[string]string
}

// appendInstanceAuditTx 在调用方事务内落一条审计行。来源空串归一为
// UNKNOWN(零值上下文 = 来源未申报);词汇、details 白名单、秘密键形、
// 单行/长度预算与 UNKNOWN/EXTERNAL 不得携带 actor 的纪律全部单点在
// audit.AppendTx——INSERT 失败原样上抛,由外层 Mutate 回滚业务写
// (审计失败 = 业务回滚)。
func appendInstanceAuditTx(ctx context.Context, tx *sql.Tx, caller AuditContext,
	action, target string, details map[string]string) error {
	source := caller.Source
	if source == "" {
		source = auditSourceUnknown
	}
	return audit.AppendTx(ctx, tx, audit.Event{
		Source: audit.Source(source), ActorID: caller.ActorID,
		Action: audit.Action(action), Target: target,
		Result: audit.ResultOK, Details: details,
	})
}
