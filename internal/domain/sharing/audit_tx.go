package sharing

// audit_tx.go — sharing 域写面的同事务审计发射(naslo-2ea0)。
//
// 形状:audit_events 行骑在业务写自己的 Mutate 里(notify.Requeue 同款
// 「§12 审计同事务形状」)——审计 INSERT 失败即整个事务回滚,墓碑/授权
// 行不落;域间零 import(archtest (a)),动作词汇以包内常量承载,字面量
// 由 audit_tx_test.go 逐字钉回 internal/domain/audit 白名单。
//
// 词汇映射(naslo-duik 修订 2ea0 映射表):
//   - DeleteFolder → share.delete(词汇注释「Shared Folder 删除(墓碑)」
//     逐字直配)。
//
// share.grant/share.revoke(Shared Folder 逐主体授权行的建立/移除发射词)
// 随该行模型整体退役(naslo-oivm.4:NAS 用户的数据权限由 Storage 授权管
// 理,不在 Shared Folder 上重复配置,§5.1/§5.2;发射点已删,词汇仍留在
// audit_events.action 的 CHECK 白名单——白名单无害,历史行的词面不受影
// 响)。Storage 授权的建立/移除发射 storage.grant/storage.revoke
// (internal/domain/storage/audit_tx.go,同一事务形状)。
//
// 发射随显式 actor 参数走:actor 非空才落行(会话主体由 api 会话门透传;
// 系统级无会话调用方传空 = 不发射,无主体无账)。

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// 动作词汇字面量(钉测逐字对 audit 域白名单常量;漂移即红)。
const (
	auditActionShareDelete = "share.delete"
)

// auditSourceHeader 是本域发射的来源词汇(产品面全部骑 /api/v1 管理面;
// 字面量同 audit.SourceAPI,钉测同上)。
const auditSourceHeader = "API"

// appendSharingAuditTx 在调用方事务内落一条审计行。INSERT 失败原样上抛,
// 由外层 Mutate 回滚业务写(审计失败=业务回滚);actor 空串写 NULL;details
// 以 canonical JSON 落库(键序确定)。
func appendSharingAuditTx(ctx context.Context, tx *sql.Tx, actor, action, target string, details map[string]string) error {
	now := jsonx.FormatTime(time.Now())
	detailsJSON, err := jsonx.CanonicalJSON(details)
	if err != nil {
		return err
	}
	var actorArg sql.NullString
	if actor != "" {
		actorArg = sql.NullString{String: actor, Valid: true}
	}
	n, err := opdb.New(tx).InsertAuditEvent(ctx, opdb.InsertAuditEventParams{
		ID: ids.NewUID("ae-"), At: now, Source: auditSourceHeader,
		ActorID: actorArg, Action: action, Result: "OK", Target: target,
		DetailsJson: string(detailsJSON), CreatedAt: now,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errsInternal(fmt.Sprintf("sharing: audit event affected %d rows, want 1", n))
	}
	return nil
}
