package audit

// 审计写入面:两个 *sql.Tx 入口(见 doc.go)。词汇与迁移链 DDL 的 CHECK
// 并集一致(v012 铸造,随 v013/v044/v048/v050/v052 各批扩词)——migrations 与
// domain 两侧的一致性由 TestVocabularyMatchesDDL 钉死,任何一侧漂移都
// 会让测试红。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// Action 是被审计的高危/管理事件类型。白名单外的 action 在 AppendTx
// 入口就被 typed 拒绝,普通读写进不了审计;v052 对应扩展 SQLite CHECK。
type Action string

const (
	// —— 破坏性操作:用户数据/后端资源的不可逆动作 ——
	ActionStorageCreate         Action = "storage.create"          // 创建 Storage Space(格式化收据进 details)
	ActionStorageDestroy        Action = "storage.destroy"         // 销毁 Storage Space(擦除/停止管理结算)
	ActionStorageExport         Action = "storage.export"          // zfs 池空间暂时下线(Managed 保持,池从内核导出,naslo-f0sv)
	ActionStorageImportExported Action = "storage.import-exported" // 显式再导入已导出的 zfs 池(EXPORTED→PENDING→MOUNTED,naslo-f0sv)
	ActionSpaceDestroy          Action = "space.destroy"           // 空间(卷/池)销毁
	ActionSnapshotDestroy       Action = "snapshot.destroy"        // 快照销毁
	ActionShareDelete           Action = "share.delete"            // Shared Folder 删除(墓碑)

	// —— 权限:主体、角色、成员、会话的授权面 ——
	ActionPrincipalCreate     Action = "principal.create"
	ActionPrincipalDelete     Action = "principal.delete"
	ActionPrincipalDisable    Action = "principal.disable"
	ActionPrincipalEnable     Action = "principal.enable"
	ActionPrincipalInvalidate Action = "principal.invalidate" // 外部身份标失效(§C14,不删行不清引用)
	ActionRoleGrant           Action = "role.grant"
	ActionRoleRevoke          Action = "role.revoke"
	ActionShareGrant          Action = "share.grant"           // 共享目录授权行建立/覆盖(details.kind=share_folder_grant)
	ActionShareRevoke         Action = "share.revoke"          // 共享目录授权行移除
	ActionStorageGrant        Action = "storage.grant"         // Storage Space 授权行建立/覆盖(storage_grants;details.kind=storage_grant)
	ActionStorageRevoke       Action = "storage.revoke"        // Storage Space 授权行移除
	ActionStorageFolderGrant  Action = "storage.folder.grant"  // 文件夹级 RW/RO 授权覆盖建立/覆盖(folder_storage_grants;details.kind=folder_storage_grant)
	ActionStorageFolderRevoke Action = "storage.folder.revoke" // 文件夹级授权覆盖移除
	ActionGroupMemberAdd      Action = "group.member_add"
	ActionGroupMemberRemove   Action = "group.member_remove"
	ActionSessionRevoke       Action = "session.revoke"

	// —— 凭据:本地口令与登录面 ——
	ActionCredentialSet    Action = "credential.set"    // 建立/轮换口令;第二因子绑定确认
	ActionCredentialReset  Action = "credential.reset"  // 管理员重置他人凭据
	ActionCredentialRemove Action = "credential.remove" // 第二因子解除/移除(TOTP 解绑、passkey 删除)
	ActionLoginLimitClear  Action = "login_limit.clear" // 管理员清空纯 IP 登录限流键(naslo-uig20,反代共享键的恢复路径)

	// ActionAuthLoginFailure 是登录失败的专用 action,只能经
	// RecordLoginFailureTx 写入;AppendTx 对它 typed 拒绝(窄入口钉死,
	// 见 doc.go)。
	ActionAuthLoginFailure Action = "auth.login_failure"

	// —— 系统控制:改变 NAS 运行态的管理动作 ——
	ActionNetworkApply  Action = "network.apply"  // 远程网络配置生效
	ActionSystemPower   Action = "system.power"   // 关机/重启等电源动作
	ActionSystemUpdate  Action = "system.update"  // 安装/升级/回滚
	ActionConfigRestore Action = "config.restore" // 配置导入/恢复

	// —— 受控管理面:architecture.md §12 核准的管理决定 ——
	ActionSharingInstanceScopeGrant    Action = "sharing.instance.scope_grant"
	ActionSharingInstanceScopeRevoke   Action = "sharing.instance.scope_revoke"
	ActionNativesvcStart               Action = "nativesvc.start"
	ActionNativesvcStop                Action = "nativesvc.stop"
	ActionSharingGerberaDeploy         Action = "sharing.gerbera.deploy"
	ActionSharingGerberaStop           Action = "sharing.gerbera.stop"
	ActionNativesvcRegister            Action = "nativesvc.register"
	ActionNativesvcRetire              Action = "nativesvc.retire"
	ActionNativesvcAuthorizationGrant  Action = "nativesvc.authorization.grant"
	ActionNativesvcAuthorizationRevoke Action = "nativesvc.authorization.revoke"
	ActionStorageQuotaSet              Action = "storage.quota.set"
	ActionStorageQuotaRemove           Action = "storage.quota.remove"
	ActionAppCatalogSourceAdd          Action = "app.catalog.source.add"
	ActionAppCatalogSourceRemove       Action = "app.catalog.source.remove"
	ActionSyncEndpointRegister         Action = "sync.endpoint.register"
	ActionSyncEndpointRemove           Action = "sync.endpoint.remove"
	ActionNotifyRuleAdd                Action = "notify.rule.add"
	ActionNotifyRuleRemove             Action = "notify.rule.remove"
	ActionStorageMigrate               Action = "storage.migrate"
	ActionStorageMigrationAdjudicate   Action = "storage.migration.adjudicate"
	ActionStorageBaselineConfirm       Action = "storage.baseline.confirm"
	ActionSearchPolicySet              Action = "search.policy.set"
	ActionSearchReindex                Action = "search.reindex"
	ActionTrashPolicySet               Action = "trash.policy.set"
	ActionSyncJobCreate                Action = "sync.job.create"
	ActionSyncConflictResolve          Action = "sync.conflict.resolve"
	ActionSyncDeletionAuthorize        Action = "sync.deletion.authorize"
	ActionSyncBaselineConfirm          Action = "sync.baseline.confirm"
	ActionSyncJobPause                 Action = "sync.job.pause"
	ActionSyncJobResume                Action = "sync.job.resume"
	ActionCertRotate                   Action = "cert.rotate"
	ActionCertImport                   Action = "cert.import"
	ActionCertRollback                 Action = "cert.rollback"
	ActionAppInstall                   Action = "app.install"
	ActionAppStart                     Action = "app.start"
	ActionAppStop                      Action = "app.stop"
	ActionAppUpgrade                   Action = "app.upgrade"
	ActionAppUninstall                 Action = "app.uninstall"
	ActionAppDataDelete                Action = "app.data.delete"
	ActionAppComposeImport             Action = "app.compose.import"
	ActionAppComposeTakeover           Action = "app.compose.takeover"    // 导入 ExternalCompose 实例的显式生命周期接管(naslo-q8s4p)
	ActionAppComposeAcknowledge        Action = "app.compose.acknowledge" // 外部 compose 漂移的人工基线确认(naslo-w4rzk)
	ActionSharingGerberaPlanApply      Action = "sharing.gerbera.plan_apply"
	ActionSharingS3GatewayPlanApply    Action = "sharing.s3gateway.plan_apply"
	ActionTrashPurge                   Action = "trash.purge"
	ActionProtectionExternalRegister   Action = "protection.external.register"
	ActionProtectionExternalRemove     Action = "protection.external.remove"
	ActionProtectionExternalVerify     Action = "protection.external.verify"
)

// auditableActions 是 AppendTx 白名单:高危/管理事件全集,不含
// auth.login_failure(窄入口专用)。
var auditableActions = map[Action]bool{
	ActionStorageCreate:                true,
	ActionStorageDestroy:               true,
	ActionStorageExport:                true,
	ActionStorageImportExported:        true,
	ActionSpaceDestroy:                 true,
	ActionSnapshotDestroy:              true,
	ActionShareDelete:                  true,
	ActionPrincipalCreate:              true,
	ActionPrincipalDelete:              true,
	ActionPrincipalDisable:             true,
	ActionPrincipalEnable:              true,
	ActionPrincipalInvalidate:          true,
	ActionRoleGrant:                    true,
	ActionRoleRevoke:                   true,
	ActionShareGrant:                   true,
	ActionShareRevoke:                  true,
	ActionStorageGrant:                 true,
	ActionStorageRevoke:                true,
	ActionStorageFolderGrant:           true,
	ActionStorageFolderRevoke:          true,
	ActionGroupMemberAdd:               true,
	ActionGroupMemberRemove:            true,
	ActionSessionRevoke:                true,
	ActionCredentialSet:                true,
	ActionCredentialReset:              true,
	ActionCredentialRemove:             true,
	ActionLoginLimitClear:              true,
	ActionNetworkApply:                 true,
	ActionSystemPower:                  true,
	ActionSystemUpdate:                 true,
	ActionConfigRestore:                true,
	ActionSharingInstanceScopeGrant:    true,
	ActionSharingInstanceScopeRevoke:   true,
	ActionNativesvcStart:               true,
	ActionNativesvcStop:                true,
	ActionSharingGerberaDeploy:         true,
	ActionSharingGerberaStop:           true,
	ActionNativesvcRegister:            true,
	ActionNativesvcRetire:              true,
	ActionNativesvcAuthorizationGrant:  true,
	ActionNativesvcAuthorizationRevoke: true,
	ActionStorageQuotaSet:              true,
	ActionStorageQuotaRemove:           true,
	ActionAppCatalogSourceAdd:          true,
	ActionAppCatalogSourceRemove:       true,
	ActionSyncEndpointRegister:         true,
	ActionSyncEndpointRemove:           true,
	ActionNotifyRuleAdd:                true,
	ActionNotifyRuleRemove:             true,
	ActionStorageMigrate:               true,
	ActionStorageMigrationAdjudicate:   true,
	ActionStorageBaselineConfirm:       true,
	ActionSearchPolicySet:              true,
	ActionSearchReindex:                true,
	ActionTrashPolicySet:               true,
	ActionSyncJobCreate:                true,
	ActionSyncConflictResolve:          true,
	ActionSyncDeletionAuthorize:        true,
	ActionSyncBaselineConfirm:          true,
	ActionSyncJobPause:                 true,
	ActionSyncJobResume:                true,
	ActionCertRotate:                   true,
	ActionCertImport:                   true,
	ActionCertRollback:                 true,
	ActionAppInstall:                   true,
	ActionAppStart:                     true,
	ActionAppStop:                      true,
	ActionAppUpgrade:                   true,
	ActionAppUninstall:                 true,
	ActionAppDataDelete:                true,
	ActionAppComposeImport:             true,
	ActionAppComposeTakeover:           true,
	ActionAppComposeAcknowledge:        true,
	ActionSharingGerberaPlanApply:      true,
	ActionSharingS3GatewayPlanApply:    true,
	ActionTrashPurge:                   true,
	ActionProtectionExternalRegister:   true,
	ActionProtectionExternalRemove:     true,
	ActionProtectionExternalVerify:     true,
}

// managementDetailKeys is the per-action portion of the architecture.md §12
// details allowlist. The public keys below are shared by every action in this
// map; legacy actions keep their historical free-form detail behavior.
var managementDetailKeys = map[Action]map[string]struct{}{
	// session.revoke(naslo-mfc5):级联撤销的 UNCERTAIN 结算腿是既有写方
	// (cmd/nasd recordUncertainBackendRevocation)——backend/instance/
	// principal 三个作用域键 + 公共键(reason);wiring.go 的 OK/FAILED 腿
	// 零/少 details,登记不回退写方(FAILED 腿带 typed reason)。
	ActionSessionRevoke: detailKeySet("backend", "instance", "principal"),
	// storage.export/import-exported(naslo-f0sv):zfs 池空间生命周期动词,
	// 键形态参照 storage.destroy zfs 腿(backend/pool/pool_guid)——两动词
	// 无 destroy-attempt 台账与成员擦除腿,不携带 attempt/members 键。
	ActionStorageExport:                detailKeySet("backend", "pool", "pool_guid"),
	ActionStorageImportExported:        detailKeySet("backend", "pool", "pool_guid"),
	ActionSharingInstanceScopeGrant:    detailKeySet("scopes", "identity_ref"),
	ActionSharingInstanceScopeRevoke:   detailKeySet("scopes", "identity_ref"),
	ActionNativesvcStart:               detailKeySet("unit", "desired_state", "observed_state", "unit_type"),
	ActionNativesvcStop:                detailKeySet("unit", "desired_state", "observed_state", "unit_type"),
	ActionSharingGerberaDeploy:         detailKeySet("desired_state", "container_state", "face_state"),
	ActionSharingGerberaStop:           detailKeySet("desired_state", "container_state", "face_state"),
	ActionNativesvcRegister:            detailKeySet("unit", "identity_ref"),
	ActionNativesvcRetire:              detailKeySet("unit", "identity_ref", "removed_scopes", "resource_preserved"),
	ActionNativesvcAuthorizationGrant:  detailKeySet("scopes"),
	ActionNativesvcAuthorizationRevoke: detailKeySet("scopes"),
	ActionStorageQuotaSet:              detailKeySet("layer", "subject_uid", "scope_uid", "prior_limit_bytes", "limit_bytes", "enforcement"),
	ActionStorageQuotaRemove:           detailKeySet("layer", "subject_uid", "scope_uid", "prior_limit_bytes", "enforcement"),
	ActionAppCatalogSourceAdd:          detailKeySet("source_kind", "source_origin"),
	ActionAppCatalogSourceRemove:       detailKeySet("source_kind", "source_origin"),
	ActionSyncEndpointRegister:         detailKeySet("endpoint_kind", "host", "port", "host_fingerprint"),
	ActionSyncEndpointRemove:           detailKeySet("endpoint_kind", "host", "port", "host_fingerprint"),
	ActionNotifyRuleAdd:                detailKeySet("recipient_id", "channel", "filter_digest"),
	ActionNotifyRuleRemove:             detailKeySet("recipient_id", "channel", "filter_digest"),
	ActionStorageMigrate:               detailKeySet("migration_id", "source_identity", "target_identity", "scope_digest", "migration_phase", "outcome"),
	ActionStorageMigrationAdjudicate:   detailKeySet("migration_id", "prior_outcome", "outcome", "evidence_reason"),
	ActionStorageBaselineConfirm:       detailKeySet("observed_revision", "prior_confirmed_revision", "confirmed_revision"),
	ActionSearchPolicySet:              detailKeySet("enabled_before", "enabled_after"),
	ActionSearchReindex:                detailKeySet("scope_digest", "folder_count"),
	ActionTrashPolicySet:               detailKeySet("enabled_before", "enabled_after", "entries_preserved"),
	ActionSyncJobCreate:                detailKeySet("source_ref", "target_ref", "direction", "mode", "delete_policy", "schedule", "filter_revision"),
	ActionSyncConflictResolve:          detailKeySet("selection_digest", "selection_count", "decision_summary", "resolved_count", "pending_count", "failed_count", "abandoned_count"),
	ActionSyncDeletionAuthorize:        detailKeySet("mode", "delete_policy", "source_identity", "target_identity", "authorized_at"),
	// naslo-pyhq4:Rebaseline 分歧披露(divergent_count 权威数字 + 有界样本)。
	ActionSyncBaselineConfirm: detailKeySet("source_identity", "target_identity", "baseline_ref", "filter_revision", "deletion_eligible", "divergent_count", "divergent_sample"),
	// naslo-y6b1:调度暂停/恢复是任务级管理决定(停的是未来自动触发,不动
	// 在途 run、不改基线/授权);schedule 是该任务的日程词,paused_before/
	// paused_after 是暂停位的事实对。
	ActionSyncJobPause:  detailKeySet("schedule", "paused_before", "paused_after"),
	ActionSyncJobResume: detailKeySet("schedule", "paused_before", "paused_after"),
	ActionCertRotate:    detailKeySet("prior_generation", "generation", "prior_fingerprint", "fingerprint", "source"),
	ActionCertImport:    detailKeySet("prior_generation", "generation", "prior_fingerprint", "fingerprint", "source"),
	ActionCertRollback:  detailKeySet("selected_generation", "prior_generation", "generation", "prior_fingerprint", "fingerprint", "source"),
	// naslo-41uf1:security_deviations 是被显式豁免的高危姿态清单("service:
	// 词形" 分号连接,无秘密)——准入裁决的接受证据,裁决 C 的审计登记腿。
	ActionAppInstall: detailKeySet("source_ref", "app_kind", "target_version", "installed_version", "security_deviations"),
	ActionAppStart:   detailKeySet("desired_state", "observed_state"),
	ActionAppStop:    detailKeySet("desired_state", "observed_state"),
	// naslo-vpve:跨版本升级的 journal 事实(cqi3「审计记录请求人、旧/新
	// digest、支持契约、观察结果和恢复资格,不记录凭据」)。布局世代与契约
	// 线是版本支持登记,相位/资格/结算是 journal 行的投影——全部无秘密。
	ActionAppUpgrade: detailKeySet("prior_version", "target_version", "observed_version", "observed_state",
		"layout_generation", "contract_line", "journal_id", "journal_phase",
		"recovery_eligibility", "settled_outcome"),
	ActionAppUninstall: detailKeySet("expected_version", "observed_version", "teardown_state", "data_preserved"),
	// residual_volumes/residual_volume_count 是 naslo-mcod 的如实登记腿:
	// 结算读回证明的引擎命名卷残余(卷名清单,有界;count 是精确总数——清单
	// 超出审计值预算被截断时以 count 兜底);"unknown" 词 = 读回不可证。与
	// apps 域私有副本由 TestAppsAuditDetailKeysMatchAuditDomain 钉成一份。
	ActionAppDataDelete:    detailKeySet("expected_version", "data_scope_digest", "data_absent", "observed_version", "residual_volumes", "residual_volume_count"),
	ActionAppComposeImport: detailKeySet("project_ref", "source_kind", "declaration_digest", "security_deviations"),
	// naslo-q8s4p:显式接管的裁决证据——project/compose_path 是被接管实例
	// 的两个锚(此后引擎动词以 project 寻址),declaration_digest 是接管时
	// 现解析声明的结构摘要(导入后再核对的基线);security_deviations 是
	// 被显式豁免的高危姿态清单(naslo-41uf1 同款:接受事实落审计)。
	ActionAppComposeTakeover:         detailKeySet("project", "compose_path", "declaration_digest", "security_deviations"),
	ActionAppComposeAcknowledge:      detailKeySet("prior_fingerprint", "fingerprint", "security_deviations"),
	ActionSharingGerberaPlanApply:    detailKeySet("prior_plan_digest", "prior_config_digest", "plan_digest", "config_digest", "scopes", "affected_digest", "affected_count", "config_state", "restart_pending"),
	ActionSharingS3GatewayPlanApply:  detailKeySet("prior_plan_digest", "plan_digest", "scopes", "affected_digest", "affected_count", "config_state", "generation_state", "serving_state", "load_known"),
	ActionTrashPurge:                 detailKeySet("set_digest", "set_count", "purged_count", "skipped_count", "uncertain_count"),
	ActionProtectionExternalRegister: detailKeySet("engine", "location_origin"),
	ActionProtectionExternalRemove:   detailKeySet("engine", "location_origin"),
	ActionProtectionExternalVerify:   detailKeySet("engine", "location_origin"),
}

var publicManagementDetailKeys = detailKeySet("phase", "reason", "intent_id", "operation_id", "initiator_id", "confirmed_by")

// ManagementDetailKeys returns the per-action portion of the §12 details
// allowlist for action, and whether action is §12-scoped at all. Domains that
// keep a private copy of their own actions' key sets (archtest (a) forbids a
// production import of this package) pin those copies against this single
// source in their audit tests — a unilateral extension on either side goes red
// there (naslo-5s1l: the apps copy once grew residual_volumes keys the central
// copy never saw). The returned set is a copy: callers cannot widen the live
// allowlist.
func ManagementDetailKeys(action Action) (map[string]struct{}, bool) {
	keys, scoped := managementDetailKeys[action]
	if !scoped {
		return nil, false
	}
	out := make(map[string]struct{}, len(keys))
	for key := range keys {
		out[key] = struct{}{}
	}
	return out, true
}

// PublicManagementDetailKeys returns the public portion of the §12 details
// allowlist shared by every scoped action (a copy; see ManagementDetailKeys).
func PublicManagementDetailKeys() map[string]struct{} {
	out := make(map[string]struct{}, len(publicManagementDetailKeys))
	for key := range publicManagementDetailKeys {
		out[key] = struct{}{}
	}
	return out
}

func detailKeySet(keys ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		set[key] = struct{}{}
	}
	return set
}

// Source 是事件的真实来源类型(audit_events.source)。actor 解析失败时
// source 照记真实值——"谁"不可靠不连累"从哪来"这个事实(§12:外部修改
// 能识别则记录 unknown/external)。
type Source string

const (
	SourceWeb       Source = "WEB"       // 管理 Web 界面请求
	SourceAPI       Source = "API"       // 官方 API/用户脚本请求
	SourceCLI       Source = "CLI"       // 本机命令行入口
	SourceService   Source = "SERVICE"   // 进程内领域服务(带 sys-/svc- 身份)
	SourceSystem    Source = "SYSTEM"    // nasd 自身维护动作(迁移、恢复)
	SourceScheduler Source = "SCHEDULER" // 内部日程触发的管理任务
	SourceExternal  Source = "EXTERNAL"  // NAS 外部对宿主/后端的修改
	SourceUnknown   Source = "UNKNOWN"   // 来源本身不可知
)

var sourceVocabulary = map[Source]bool{
	SourceWeb:       true,
	SourceAPI:       true,
	SourceCLI:       true,
	SourceService:   true,
	SourceSystem:    true,
	SourceScheduler: true,
	SourceExternal:  true,
	SourceUnknown:   true,
}

// Result 是事件结果(audit_events.result)。DENIED=授权/认证拒绝,
// FAILED=获准执行但执行失败；UNCERTAIN 仅用于副作用已进入执行而效果无法
// 证明的管理操作,不得用于未派发、拒绝或确定失败。
type Result string

const (
	ResultOK        Result = "OK"
	ResultDenied    Result = "DENIED"
	ResultFailed    Result = "FAILED"
	ResultUncertain Result = "UNCERTAIN"
)

var resultVocabulary = map[Result]bool{
	ResultOK:        true,
	ResultDenied:    true,
	ResultFailed:    true,
	ResultUncertain: true,
}

// loginFailureSources 是窄入口允许的来源:登录是对外请求面的事件,
// SERVICE/SYSTEM/SCHEDULER 不"登录"。
var loginFailureSources = map[Source]bool{
	SourceWeb: true,
	SourceAPI: true,
	SourceCLI: true,
}

// Event 是一条待审计的高危/管理事实。字段全部直接落 audit_events 行:
// actor_id 由 ActorID 提供(空 → NULL,即 "unknown"),created_at 由写入
// 时刻补齐,at 用 At(零值 → 写入时刻)。
type Event struct {
	// Source 是真实来源类型,必填(见 Source 词汇)。
	Source Source
	// ActorID 是解析出的行为主体身份(principal UID、service 名)。
	// 空 = 解析不出,照常落库(actor_id NULL)。Source 为 EXTERNAL/UNKNOWN
	// 时必须为空:外部/不可知来源没有 NAS 身份,可识别的外部身份写进
	// Details,不伪装成 actor_id。
	ActorID string
	// Action 是白名单事件类型;白名单外 typed 拒绝。
	Action Action
	// Target 是作用对象(UID/路径/名称),可空(无目标的事件)。
	Target string
	// Result 是事件结果。
	Result Result
	// Details 是结构化补充事实。密钥类键名与含控制字符的值被按构造
	// 拒绝;上限 16 键。
	Details map[string]string
	// At 是事件发生时刻;零值取写入时刻。
	At time.Time
}

// AppendTx 在调用方事务内落一条审计行。它只接受 *sql.Tx——同事务形状由
// 签名钉死:没有 *sql.DB 变体,审计无法与业务变更分家(见 doc.go)。
//
// 参数校验失败返回 typed SCHEMA_INVALID(拒绝审计路径),不落任何行;
// INSERT 失败原样返回,由外层 Mutate 回滚业务写(验收:审计失败=业务
// 回滚)。
func AppendTx(ctx context.Context, tx *sql.Tx, ev Event) error {
	if err := validateEvent(ev); err != nil {
		return err
	}
	if tx == nil {
		return internalNilTx("append")
	}
	return insertEvent(ctx, tx, ev.Source, ev.ActorID, ev.Action, ev.Target, ev.Result, ev.Details, ev.At)
}

// LoginFailure 是一次登录失败事实。窄入口不收 actor 字段:登录失败发生在
// 认证之前,没有 actor 可填,结构上杜绝"登录失败被记成某人的行为"。
type LoginFailure struct {
	// Source 是请求来源,限 WEB/API/CLI。
	Source Source
	// LoginName 是被尝试的登录名,可空(攻击者乱试无名账号也是事实)。
	LoginName string
	// Reason 是结构化拒绝原因(如 "invalid_password"、"locked"),
	// 必填、单行;密码、令牌、原始报文永不入审计。
	Reason string
	// At 是失败时刻;零值取写入时刻。
	At time.Time
}

// RecordLoginFailureTx 在登录路径自己的事务内落一条登录失败审计行:
// 同表(audit_events)、同词汇(action=auth.login_failure、result=DENIED
// 由函数钉死,调用方无从伪造),actor 结构上为空(actor_id NULL)。
// 这是登录失败的唯一审计入口——AppendTx 拒绝 auth.login_failure,
// 两个入口在词汇上互斥,验收"空 actor 走登录窄入口成功"钉在这里。
func RecordLoginFailureTx(ctx context.Context, tx *sql.Tx, f LoginFailure) error {
	if tx == nil {
		return internalNilTx("record login failure")
	}
	if !loginFailureSources[f.Source] {
		return vocabErr("login failure source", string(f.Source),
			"login failures are request-surface events (WEB, API, CLI)")
	}
	if err := validateFreeText("login name", f.LoginName, 128, false); err != nil {
		return err
	}
	if err := validateFreeText("login failure reason", f.Reason, 256, true); err != nil {
		return err
	}
	return insertEvent(ctx, tx, f.Source, "", ActionAuthLoginFailure, f.LoginName,
		ResultDenied, map[string]string{"reason": f.Reason}, f.At)
}

// validateEvent 是 AppendTx 的准入面,全部失败模式都是 typed
// SCHEMA_INVALID:白名单外的 action(含 auth.login_failure——它属于
// 窄入口)、词汇外的 source/result、EXTERNAL/UNKNOWN 携带 actor_id、
// 超限或含控制字符的自由文本、密钥类 details 键名、超 16 键及新增管理
// action 的 details 白名单/非 OK reason 约束。
func validateEvent(ev Event) error {
	if !auditableActions[ev.Action] {
		if ev.Action == ActionAuthLoginFailure {
			return errs.E(errs.CodeSchemaInvalid,
				`audit: action "auth.login_failure" is written only by RecordLoginFailureTx`)
		}
		return vocabErr("action", string(ev.Action),
			"only high-risk/admin actions are auditable; extend the Go whitelist and SQLite CHECK vocabulary together")
	}
	if !sourceVocabulary[ev.Source] {
		return vocabErr("source", string(ev.Source), "not in the audit source vocabulary")
	}
	if !resultVocabulary[ev.Result] {
		return vocabErr("result", string(ev.Result), "not in the audit result vocabulary")
	}
	if (ev.Source == SourceExternal || ev.Source == SourceUnknown) && ev.ActorID != "" {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("audit: source %s carries actor_id %q: external/unknown actors have no NAS identity, record an identified external actor in details",
				ev.Source, ev.ActorID))
	}
	if err := validateFreeText("actor id", ev.ActorID, 128, false); err != nil {
		return err
	}
	if err := validateFreeText("target", ev.Target, 512, false); err != nil {
		return err
	}
	if err := validateDetails(ev.Details); err != nil {
		return err
	}
	if _, scoped := managementDetailKeys[ev.Action]; !scoped {
		return nil
	}
	return validateManagementDetails(ev)
}

func validateManagementDetails(ev Event) error {
	if ev.Result != ResultOK {
		reason, ok := ev.Details["reason"]
		if !ok || strings.TrimSpace(reason) == "" {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("audit: action %q with result %q requires a typed reason in details", ev.Action, ev.Result))
		}
	}
	if phase, ok := ev.Details["phase"]; ok && phase != "authorized" && phase != "completed" && phase != "preflight" {
		return vocabErr("management audit phase", phase, "must be authorized, completed, or preflight")
	}

	actionKeys := managementDetailKeys[ev.Action]
	for key := range ev.Details {
		if _, ok := publicManagementDetailKeys[key]; ok {
			continue
		}
		if _, ok := actionKeys[key]; !ok {
			return vocabErr("detail key for action "+string(ev.Action), key,
				"key is not in the architecture.md §12 public or per-action allowlist")
		}
	}
	return nil
}

// insertEvent 是唯一的 INSERT 语句——两个入口共用,同表同词汇的落点。
// actor_id 空串写 NULL;At 零值取 now;created_at 恒为落库时刻。
func insertEvent(ctx context.Context, tx *sql.Tx, source Source, actorID string,
	action Action, target string, result Result, details map[string]string, at time.Time) error {
	if at.IsZero() {
		at = time.Now()
	}
	detailsJSON, err := marshalDetails(details)
	if err != nil {
		return err
	}
	var actorArg sql.NullString
	if actorID != "" {
		actorArg = sql.NullString{String: actorID, Valid: true}
	}
	n, err := opdb.New(tx).InsertAuditEvent(ctx, opdb.InsertAuditEventParams{
		ID: ids.NewUID("ae-"), At: jsonx.FormatTime(at), Source: string(source),
		ActorID: actorArg, Action: string(action), Result: string(result),
		Target: target, DetailsJson: detailsJSON, CreatedAt: jsonx.FormatTime(time.Now()),
	})
	if err != nil {
		return err
	}
	// RowsAffected 两段式(纪律 2):err 先上抛;审计行是单行 INSERT,
	// n!=1 的落库不是成功——审计是取证面,半态宁可 typed 失败。
	if n != 1 {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("audit: event insert affected %d rows, want 1", n))
	}
	return nil
}

// marshalDetails renders the structured facts as canonical JSON (keys
// sorted, deterministic — the audit row is a durable fact, its encoding
// must not depend on map iteration order). Empty details is "{}".
func marshalDetails(details map[string]string) (string, error) {
	if len(details) == 0 {
		return "{}", nil
	}
	b, err := jsonx.CanonicalJSON(details)
	if err != nil {
		return "", fmt.Errorf("audit: encode details: %w", err)
	}
	return string(b), nil
}

// validateDetails bounds the details map: at most maxDetailKeys entries,
// keys are lowercase snake identifiers, secret-shaped key names are
// refused by construction, values are single-line.
func validateDetails(details map[string]string) error {
	if len(details) > maxDetailKeys {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("audit: details has %d keys, max %d: audit records facts, not payloads",
				len(details), maxDetailKeys))
	}
	for k, v := range details {
		if err := validateDetailKey(k); err != nil {
			return err
		}
		if err := validateFreeText("details["+k+"]", v, 512, false); err != nil {
			return err
		}
	}
	return nil
}

const maxDetailKeys = 16

// detailKeyFirst/detailKeyRest bound detail keys to [a-z][a-z0-9_]*,
// length 1..32 — machine-readable fact names, not prose.
func validateDetailKey(k string) error {
	if k == "" || len(k) > 32 {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("audit: detail key %q must be 1..32 characters", k))
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		lower := c >= 'a' && c <= 'z'
		if i == 0 && !lower {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("audit: detail key %q must start with a lowercase letter", k))
		}
		if !lower && !(c >= '0' && c <= '9') && c != '_' {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("audit: detail key %q must match [a-z][a-z0-9_]*", k))
		}
	}
	for _, secret := range secretKeyParts {
		if strings.Contains(k, secret) {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("audit: detail key %q is secret-shaped (%q): secrets never enter the audit record",
					k, secret))
		}
	}
	return nil
}

// secretKeyParts rejects secret-bearing keys by construction
// (identity-security.md §4: 秘密不明文进 event/audit/log)。
var secretKeyParts = []string{
	"password", "passwd", "token", "secret", "credential", "authorization",
	"cookie", "apikey", "api_key", "otp", "totp", "seed", "private_key",
}

// validateFreeText bounds one single-line audit string. requireNonEmpty
// marks fields that carry the fact itself (reason); others allow "".
// Control characters (newline, CR, tab, NUL, DEL) are refused: an audit
// field must not smuggle line breaks into log/JSON renderings
// (docs/lessons/failures.md F-04 同族: 插值字符串先证明是单 token)。
func validateFreeText(label, v string, maxLen int, requireNonEmpty bool) error {
	if requireNonEmpty && strings.TrimSpace(v) == "" {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("audit: %s is required", label))
	}
	if len(v) > maxLen {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("audit: %s is %d bytes, max %d", label, len(v), maxLen))
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("audit: %s contains control character %#U: audit fields are single-line", label, r))
		}
	}
	return nil
}

func vocabErr(what, got, why string) error {
	return errs.E(errs.CodeSchemaInvalid,
		fmt.Sprintf("audit: %s %q rejected: %s", what, got, why))
}

func internalNilTx(op string) error {
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("audit: %s requires the caller's *sql.Tx — audit rides the business transaction (same-transaction shape)", op))
}
