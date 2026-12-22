package apps

// audit_tx.go keeps application management events in the app write
// transaction. The apps domain deliberately does not import the audit
// domain; action literals are pinned to its vocabulary by audit_tx_test.go.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// AuditContext carries the authenticated caller from an API surface into
// the database transaction. Empty values are reserved for direct internal
// callers whose source is genuinely unknown.
type AuditContext struct {
	Source  string
	ActorID string
}

const (
	auditSourceAPI       = "API"
	auditSourceUnknown   = "UNKNOWN"
	auditResultOK        = "OK"
	auditResultDenied    = "DENIED"
	auditResultFailed    = "FAILED"
	auditResultUncertain = "UNCERTAIN"

	auditActionAppCatalogSourceAdd    = "app.catalog.source.add"
	auditActionAppCatalogSourceRemove = "app.catalog.source.remove"
	auditActionAppInstall             = "app.install"
	auditActionAppStart               = "app.start"
	auditActionAppStop                = "app.stop"
	auditActionAppUpgrade             = "app.upgrade"
	auditActionAppUninstall           = "app.uninstall"
	auditActionAppDataDelete          = "app.data.delete"
	auditActionAppComposeImport       = "app.compose.import"
	auditActionAppComposeTakeover     = "app.compose.takeover"    // naslo-q8s4p 显式接管
	auditActionAppComposeAcknowledge  = "app.compose.acknowledge" // naslo-w4rzk 漂移确认
)

var appsAuditDetailKeys = map[string]map[string]bool{
	auditActionAppCatalogSourceAdd: {
		"source_kind": true, "source_origin": true,
	},
	auditActionAppCatalogSourceRemove: {
		"source_kind": true, "source_origin": true,
	},
	auditActionAppInstall: {
		"source_ref": true, "app_kind": true, "target_version": true, "installed_version": true,
		// naslo-41uf1:被显式豁免的高危安全姿态清单("service:词形" 分号
		// 连接;无秘密,是准入裁决的接受证据)。
		"security_deviations": true,
	},
	auditActionAppStart: {
		"desired_state": true, "observed_state": true,
	},
	auditActionAppStop: {
		"desired_state": true, "observed_state": true,
	},
	auditActionAppUpgrade: {
		"prior_version": true, "target_version": true, "observed_version": true, "observed_state": true,
		// naslo-vpve:跨版本升级的 journal 事实(cqi3「审计记录请求人、旧/新
		// digest、支持契约、观察结果和恢复资格,不记录凭据」)。全部是无秘
		// 密的事实词:布局世代与契约线是支持登记,相位/资格/结算是 journal
		// 行的投影。
		"layout_generation": true, "contract_line": true,
		"journal_id": true, "journal_phase": true,
		"recovery_eligibility": true, "settled_outcome": true,
	},
	auditActionAppUninstall: {
		"expected_version": true, "observed_version": true, "teardown_state": true, "data_preserved": true,
	},
	auditActionAppDataDelete: {
		"expected_version": true, "data_scope_digest": true, "data_absent": true, "observed_version": true,
		// naslo-mcod 如实登记腿:结算读回证明的引擎命名卷残余(卷名清单,
		// 有界;count 是精确总数——清单超出审计值预算被截断时以 count 兜
		// 底,不静默丢名)。residual_volumes 的 "unknown" 词 = 读回不可证
		// (读不了就不能说没有);data_absent 是「应用自有数据全量缺席」的
		// 复合断言——卷残余在场时为 false,不可证时缺省不写。
		"residual_volumes": true, "residual_volume_count": true,
	},
	auditActionAppComposeImport: {
		"project_ref": true, "source_kind": true, "declaration_digest": true,
		"security_deviations": true, // naslo-41uf1 同上
	},
	// naslo-q8s4p 显式接管的裁决证据(project/compose_path 是接管后引擎
	// 寻址的两个锚,declaration_digest 是接管时现解析的结构摘要;
	// security_deviations 是被显式豁免的高危姿态清单,41uf1 同款)。
	auditActionAppComposeTakeover: {
		"project": true, "compose_path": true, "declaration_digest": true,
		"security_deviations": true,
	},
	// naslo-w4rzk 漂移基线确认的裁决证据:prior_fingerprint/fingerprint
	// 是确认前后的 compose 文件指纹(新基线的身份,非秘密);被豁免的
	// 高危姿态清单与 install/import/takeover 同款——豁免入基线必须有
	// 留痕,取证面才能回答「谁在何时接受了什么」(41uf1『调用方据此落
	// 审计』裁决在本路径的履行)。
	auditActionAppComposeAcknowledge: {
		"prior_fingerprint": true, "fingerprint": true,
		"security_deviations": true,
	},
}

var appsAuditPublicDetailKeys = map[string]bool{
	"phase": true, "reason": true, "intent_id": true, "operation_id": true,
	"initiator_id": true, "confirmed_by": true,
}

func appsAuditCaller(contexts []AuditContext) AuditContext {
	if len(contexts) == 0 {
		return AuditContext{Source: auditSourceUnknown}
	}
	caller := contexts[0]
	if caller.Source == "" {
		caller.Source = auditSourceUnknown
	}
	return caller
}

// appendAppsAuditTx inserts one event and reads it back before the caller's
// transaction may commit. Audit failure therefore rolls back app metadata
// writes atomically; it cannot undo host effects performed before the tx.
func appendAppsAuditTx(ctx context.Context, tx *sql.Tx, caller AuditContext,
	action, target, result string, details map[string]string) error {
	if caller.Source == "" {
		caller.Source = auditSourceUnknown
	}
	if !appAuditSourceAllowed(caller.Source) {
		return errs.E(errs.CodeSchemaInvalid, "apps: audit source is outside the audit vocabulary", "source", caller.Source)
	}
	if (caller.Source == "UNKNOWN" || caller.Source == "EXTERNAL") && caller.ActorID != "" {
		return errs.E(errs.CodeSchemaInvalid, "apps: unknown or external audit source cannot carry an actor")
	}
	if caller.Source == auditSourceAPI && caller.ActorID == "" {
		return errs.E(errs.CodeSchemaInvalid, "apps: API audit events require the authenticated actor")
	}
	if len(caller.ActorID) > 128 || strings.ContainsAny(caller.ActorID, "\x00\r\n\t\x7f") {
		return errs.E(errs.CodeSchemaInvalid, "apps: invalid audit actor id")
	}
	if strings.TrimSpace(target) == "" || len(target) > 512 || strings.ContainsAny(target, "\x00\r\n\t\x7f") {
		return errs.E(errs.CodeSchemaInvalid, "apps: invalid audit target")
	}
	allowed, ok := appsAuditDetailKeys[action]
	if !ok {
		return errs.E(errs.CodeSchemaInvalid, "apps: audit action is outside the apps vocabulary", "action", action)
	}
	if result != auditResultOK && result != auditResultDenied && result != auditResultFailed && result != auditResultUncertain {
		return errs.E(errs.CodeSchemaInvalid, "apps: invalid audit result", "result", result)
	}
	if result != auditResultOK && strings.TrimSpace(details["reason"]) == "" {
		return errs.E(errs.CodeSchemaInvalid, "apps: non-OK audit event requires a typed reason")
	}
	if phase := details["phase"]; phase != "" && phase != "authorized" && phase != "completed" && phase != "preflight" {
		return errs.E(errs.CodeSchemaInvalid, "apps: invalid management audit phase", "phase", phase)
	}
	if len(details) > 16 {
		return errs.E(errs.CodeSchemaInvalid, "apps: audit details exceed the 16-key limit")
	}
	for key, value := range details {
		if !allowed[key] && !appsAuditPublicDetailKeys[key] {
			return errs.E(errs.CodeSchemaInvalid, "apps: audit detail key is not allowed for this action", "key", key)
		}
		if key == "" || len(key) > 32 || len(value) > 512 || strings.ContainsAny(value, "\x00\r\n\t\x7f") {
			return errs.E(errs.CodeSchemaInvalid, "apps: invalid audit detail")
		}
		for i, r := range key {
			lower := r >= 'a' && r <= 'z'
			if (i == 0 && !lower) || (i > 0 && !lower && !(r >= '0' && r <= '9') && r != '_') {
				return errs.E(errs.CodeSchemaInvalid, "apps: audit detail keys must be lowercase snake case", "key", key)
			}
		}
		for _, secret := range []string{"password", "passwd", "token", "secret", "credential", "authorization", "cookie", "apikey", "api_key", "otp", "totp", "seed", "private_key"} {
			if strings.Contains(key, secret) {
				return errs.E(errs.CodeSchemaInvalid, "apps: secret-shaped audit detail key is forbidden", "key", key)
			}
		}
	}

	encoded, err := jsonx.CanonicalJSON(details)
	if err != nil {
		return fmt.Errorf("apps: encode audit details: %w", err)
	}
	now := jsonx.FormatTime(time.Now().UTC())
	var actor sql.NullString
	if caller.ActorID != "" {
		actor = sql.NullString{String: caller.ActorID, Valid: true}
	}
	id := ids.NewUID("ae-")
	n, err := opdb.New(tx).InsertAuditEvent(ctx, opdb.InsertAuditEventParams{
		ID: id, At: now, Source: caller.Source, ActorID: actor,
		Action: action, Result: result, Target: target,
		DetailsJson: string(encoded), CreatedAt: now,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errs.E(errs.CodeInternal, fmt.Sprintf("apps: audit insert affected %d rows, want 1", n))
	}
	stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetStorageAuditEvent(ctx, id)
	if err != nil {
		return fmt.Errorf("apps: observe audit event %s: %w", id, err)
	}
	if stored.ID != id || stored.At != now || stored.Source != caller.Source || stored.Actor != caller.ActorID ||
		stored.Action != action || stored.Result != result || stored.Target != target ||
		stored.DetailsJson != string(encoded) || stored.CreatedAt != now {
		return errs.E(errs.CodeInternal, "apps: audit event differs from its transactional read-back", "id", id)
	}
	return nil
}

func appAuditSourceAllowed(source string) bool {
	switch source {
	case "WEB", "API", "CLI", "SERVICE", "SYSTEM", "SCHEDULER", "EXTERNAL", "UNKNOWN":
		return true
	default:
		return false
	}
}

func auditReason(err error) string {
	var typed *errs.Error
	if errors.As(err, &typed) {
		return string(typed.Code)
	}
	return "INTERNAL"
}

func versionFromImageRef(image string) string {
	colon := strings.LastIndexByte(image, ':')
	if colon <= strings.LastIndexByte(image, '/') || colon == len(image)-1 {
		return ""
	}
	tag := image[colon+1:]
	for _, r := range tag {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '.' && r != '_' && r != '+' && r != '-' {
			return ""
		}
	}
	return tag
}

func appDataScopeDigest(app App) string {
	layout := "default"
	if app.CustomDataDir {
		layout = "custom"
	}
	digest := sha256.Sum256([]byte("app-owned-data:v1:" + app.UID + ":" + layout))
	return hex.EncodeToString(digest[:])
}
