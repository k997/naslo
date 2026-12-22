package auth

// audit_tx.go — 凭据面第二因子变更的同事务审计发射(naslo-2ea0 绑定方向,
// naslo-duik 补移除方向;naslo-rgyc 补 details 白名单执法)。
//
// 形状:audit_events 行骑在业务写自己的 Mutate 里(notify.Requeue 同款
// 「§12 审计同事务形状」)——审计 INSERT 失败即整个事务回滚,槽位晋升/
// 凭据行不落;域间零 import(archtest (a)),动作词汇以包内常量承载,
// 字面量由 audit_tx_test.go 逐字钉回 internal/domain/audit 白名单。
//
// details 执法(naslo-rgyc):本域裸 SQL 直写不经 audit.AppendTx 校验,
// 白名单在此镜像自守(notify/audit_tx.go 同款镜像)——键形
// [a-z][a-z0-9_]*、至多 16 键、值单行且 ≤512 字节、秘密形键名拒绝;
// 逐字钉回中央规则,两套纪律漂移即红。
//
// 词汇映射:
//   - TOTP 确认绑定 / passkey 注册完成 → credential.set(2ea0 近义映射:
//     两者都是「建立凭据」——槽位晋升/凭据行与凭据代次提升同一事务,代次
//     提升即会话全灭,与改密同一安全事实族);
//   - TOTP 解除(DisableTOTP)/ passkey 移除(RemovePasskey)→
//     credential.remove(naslo-duik 缺口①:解除是「凭据移除」事实,与
//     建立/管理员重置三词三分;词形跟随家族裸动词形态。details
//     factor/change 与绑定行同词汇:factor=totp|passkey,change=remove;
//     passkey 行另携 credential_id 取证,与注册行同键)。
//
// actor 形状:TOTP/passkey 管理面是纯自助面(api 会话门证明会话主体 ==
// 目标 uid),发射以目标 uid 记 actor;若未来出现管理员第二因子面,必须
// 显式透传 actor,不得沿用本形状。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 动作词汇字面量(钉测逐字对 audit 域白名单常量;漂移即红)。
const (
	auditActionCredentialSet    = "credential.set"
	auditActionCredentialReset  = "credential.reset"
	auditActionCredentialRemove = "credential.remove"
)

// auditSourceHeader 是本域发射的来源词汇(产品面全部骑 /api/v1;字面量
// 同 audit.SourceAPI,钉测同上)。
const auditSourceHeader = "API"

// details 白名单上限——逐字镜像中央 audit 域(audit.go validateDetails/
// validateDetailKey/validateFreeText;漂移由钉测钉死)。
const (
	credentialAuditMaxDetailKeys     = 16
	credentialAuditMaxDetailKeyLen   = 32
	credentialAuditMaxDetailValueLen = 512
)

// credentialAuditSecretKeyParts 是秘密形键名的子串表——逐字镜像中央
// audit 域的 secretKeyParts(域间零 import;钉测逐字钉回)。含任一子串的
// 键名按构造拒绝:秘密材料永不进审计记录。
var credentialAuditSecretKeyParts = []string{
	"password", "passwd", "token", "secret", "credential", "authorization",
	"cookie", "apikey", "api_key", "otp", "totp", "seed", "private_key",
}

// credentialAuditSecretKeyExemptions 在上述子串规则下显式登记两个取证
// 事实键的豁免(键集逐字钉测,扩表必须先补登记理由):
//   - credential_id:identity_passkeys.credential_id 列名的镜像键,值是
//     WebAuthn 凭据的公开句柄(base64url 的认证器公开 ID,对应私钥永不
//     离开认证器)——审计行靠它与被建立/移除的 passkey 行对账;
//   - credential_epoch:identity_credentials.credential_epoch 列名的镜像
//     键,值是公开的凭据代次计数器。
//
// 两键均非秘密材料。键名不改:审计行与控制库列名逐字对账是取证价值,
// 改名会切断既有审计历史与新行的相关性。豁免是精确键匹配——带这些
// 子串的其他键名照拒。
var credentialAuditSecretKeyExemptions = map[string]bool{
	"credential_id":    true,
	"credential_epoch": true,
}

// validateCredentialAuditDetails 是本写入点的 details 准入面(中央
// validateDetails 的镜像,notify 域同款):超 16 键、键形
// [a-z][a-z0-9_]* 之外、秘密形键名、含控制字符或超 512 字节的值——
// 一律 typed SCHEMA_INVALID,一行不落(审计拒绝=业务写同事务回滚)。
func validateCredentialAuditDetails(details map[string]string) error {
	if len(details) > credentialAuditMaxDetailKeys {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("auth: credential audit details has %d keys, max %d: audit records facts, not payloads",
				len(details), credentialAuditMaxDetailKeys))
	}
	for k, v := range details {
		if err := validateCredentialAuditDetailKey(k); err != nil {
			return err
		}
		if err := validateCredentialAuditDetailValue(k, v); err != nil {
			return err
		}
	}
	return nil
}

// validateCredentialAuditDetailKey 镜像中央 validateDetailKey:1..32 字节、
// [a-z][a-z0-9_]*、秘密形子串拒绝(两个登记豁免的取证事实键除外)。
func validateCredentialAuditDetailKey(k string) error {
	if k == "" || len(k) > credentialAuditMaxDetailKeyLen {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("auth: credential audit detail key %q must be 1..32 characters", k))
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		lower := c >= 'a' && c <= 'z'
		if i == 0 && !lower {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("auth: credential audit detail key %q must start with a lowercase letter", k))
		}
		if !lower && !(c >= '0' && c <= '9') && c != '_' {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("auth: credential audit detail key %q must match [a-z][a-z0-9_]*", k))
		}
	}
	if credentialAuditSecretKeyExemptions[k] {
		return nil
	}
	for _, secret := range credentialAuditSecretKeyParts {
		if strings.Contains(k, secret) {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("auth: credential audit detail key %q is secret-shaped (%q): secrets never enter the audit record",
					k, secret))
		}
	}
	return nil
}

// validateCredentialAuditDetailValue 镜像中央 validateFreeText 的 details
// 腿:单行(控制字符拒绝)、≤512 字节。超限拒绝而不截断——截断的取证
// 事实不可对账(被截断的 credential_id 对不回任何 passkey 行),宁可
// typed 失败。
func validateCredentialAuditDetailValue(k, v string) error {
	if len(v) > credentialAuditMaxDetailValueLen {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("auth: credential audit details[%s] is %d bytes, max %d",
				k, len(v), credentialAuditMaxDetailValueLen))
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("auth: credential audit details[%s] contains control character %#U: audit fields are single-line",
					k, r))
		}
	}
	return nil
}

// appendCredentialAuditTx 在调用方事务内落一条凭据面审计行,action 由
// 调用方按事实方向给(建立=set,移除=remove)。自助面形状:actor=uid(见
// 文件头 actor 形状裁决)。details 白名单在入口执法(naslo-rgyc);INSERT
// 失败原样上抛,由外层 Mutate 回滚业务写(审计失败=业务回滚)。
func appendCredentialAuditTx(ctx context.Context, tx *sql.Tx, uid, action string, details map[string]string) error {
	return appendCredentialAuditTxAs(ctx, tx, auditSourceHeader, uid, uid, action, details)
}

// appendCredentialAuditTxAs 是显式来源/主体/目标形状(管理员重置他人口令,
// naslo-x1ir①):actor 是执行动作的管理员,target 是被建立/重置凭据的
// 主体——两个身份必须分列,不得把被操作者记成行为人。details 白名单在
// 入口执法(naslo-rgyc);INSERT 失败原样上抛,由外层 Mutate 回滚业务写
// (审计失败=业务回滚)。
func appendCredentialAuditTxAs(ctx context.Context, tx *sql.Tx, source, actorID, target, action string, details map[string]string) error {
	if err := validateCredentialAuditDetails(details); err != nil {
		return err
	}
	now := jsonx.FormatTime(time.Now())
	detailsJSON, err := jsonx.CanonicalJSON(details)
	if err != nil {
		return err
	}
	n, err := opdb.New(tx).InsertAuditEvent(ctx, opdb.InsertAuditEventParams{
		ID: ids.NewUID("ae-"), At: now, Source: source,
		ActorID: sql.NullString{String: actorID, Valid: actorID != ""}, Action: action,
		Result: "OK", Target: target, DetailsJson: string(detailsJSON), CreatedAt: now,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errs.E(errs.CodeInternal, fmt.Sprintf("auth: credential audit insert affected %d rows, want 1", n))
	}
	return nil
}

// txControlDB exposes one open write transaction as the consumer-side
// ControlDB shape, so the audited establishment (EstablishDerivedCredential
// Audited) can reuse the store's ControlDB-typed read/write helpers inside
// ITS OWN Mutate: Mutate runs fn on the wrapped tx directly (no nested
// transaction), Read hands the tx out as the query surface. 密封、凭据行与
// 审计行因此同住一个事务——任一失败整支回滚(naslo-x1ir①)。
type txControlDB struct{ tx *sql.Tx }

func (d txControlDB) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return fn(d.tx)
}

func (d txControlDB) Read(ctx context.Context, fn func(q sqlite.Querier) error) error {
	return fn(d.tx)
}
