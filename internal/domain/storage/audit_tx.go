package storage

// audit_tx.go — storage 域写面的同事务审计发射(naslo-2ea0 落缝,
// naslo-duik 把创建链换成 storage.create 专词)。
//
// 形状:audit_events 行骑在业务写自己的 Mutate 里(notify.Requeue 同款
// 「§12 审计同事务形状」)——审计 INSERT 失败即整个事务回滚,业务台账
// 零行;域间零 import(archtest (a)),动作词汇以包内常量承载,字面量由
// audit_tx_test.go 逐字钉回 internal/domain/audit 白名单。
//
// 词汇映射(naslo-duik 修订 2ea0 映射表):
//   - 创建链(CreateSpace,格式化收据)→ storage.create:创建事实本身
//     入账,收据事实(device/fs_uuid/fs_type)进 details——空间行在同一
//     事务里诞生,storage.destroy 对它读作「空间被销毁」的假事实,不再
//     挪用(2ea0 曾以 destroy 词的「格式化」注释半边落创建链);
//   - 销毁链(ReleaseSpace 结算,擦除收据+停止管理)→ storage.destroy
//     (词汇注释收窄回「销毁 Storage Space」单义);「删除资源」动词
//     (DeleteSpace)与「停止管理」(不带擦除的 ReleaseSpace 直调)不是
//     销毁,不落本词(architecture.md §4.1 原则 8)。
//
// 发射是显式可选(WithSpaceAudit):种子/导入等非破坏性台账写不带选项
// 即零发射;系统级无会话动作不发射(无主体无账)。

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

// 动作词汇字面量(钉测逐字对 audit 域白名单常量;漂移即红)。
const (
	auditActionStorageCreate  = "storage.create"
	auditActionStorageDestroy = "storage.destroy"
	// zfs 池空间生命周期动词(naslo-f0sv,export_pool.go 的两产品动词):
	// export=暂时下线(Managed 保持);import-exported=显式再导入。断服务/
	// 拓扑变更面,结算事务内落 §12 审计行。
	auditActionStorageExport              = "storage.export"
	auditActionStorageImportExported      = "storage.import-exported"
	auditActionStorageQuotaSet            = "storage.quota.set"
	auditActionStorageQuotaRemove         = "storage.quota.remove"
	auditActionStorageMigrate             = "storage.migrate"
	auditActionStorageMigrationAdjudicate = "storage.migration.adjudicate"
	auditActionStorageBaselineConfirm     = "storage.baseline.confirm"
	// Storage Space 授权行(naslo-oivm.1,storage_grants)的建立/覆盖与
	// 移除。share.grant/share.revoke 是 Shared Folder 产品访问级行的专词,
	// Storage 授权是另一个域的另一类事实(§5.1 完整 RW、父子继承),
	// 专词比 details 区分更诚实(duik 对 share.grant 的同一裁决)。
	auditActionStorageGrant  = "storage.grant"
	auditActionStorageRevoke = "storage.revoke"
	// 文件夹级 RW/RO 覆盖授权(naslo-0fohz,folder_grants)的建立/覆盖与
	// 移除。与 storage.grant/storage.revoke(空间级完整 RW)是两类事实
	// (§5.2 文件夹覆盖逐主体改写空间底座),专词区分;target 是 folder
	// UID(shf-),details.kind 区分度进一步保底。
	auditActionStorageFolderGrant  = "storage.folder.grant"
	auditActionStorageFolderRevoke = "storage.folder.revoke"
)

// managementActionDetailKeys mirrors only the Storage actions owned by this
// package. The audit domain owns the global vocabulary; this local allowlist
// keeps storage independent from another domain while matching §12 exactly.
var managementActionDetailKeys = map[string]map[string]struct{}{
	// 键形态参照 storage.destroy zfs 腿(backend/pool/pool_guid);两动词无
	// destroy-attempt 台账与成员腿,不携带 attempt/members(naslo-f0sv)。
	auditActionStorageExport:              storageAuditDetailKeySet("backend", "pool", "pool_guid"),
	auditActionStorageImportExported:      storageAuditDetailKeySet("backend", "pool", "pool_guid"),
	auditActionStorageQuotaSet:            storageAuditDetailKeySet("layer", "subject_uid", "scope_uid", "prior_limit_bytes", "limit_bytes", "enforcement"),
	auditActionStorageQuotaRemove:         storageAuditDetailKeySet("layer", "subject_uid", "scope_uid", "prior_limit_bytes", "enforcement"),
	auditActionStorageMigrate:             storageAuditDetailKeySet("migration_id", "source_identity", "target_identity", "scope_digest", "migration_phase", "outcome"),
	auditActionStorageMigrationAdjudicate: storageAuditDetailKeySet("migration_id", "prior_outcome", "outcome", "evidence_reason"),
	auditActionStorageBaselineConfirm:     storageAuditDetailKeySet("observed_revision", "prior_confirmed_revision", "confirmed_revision"),
}

func storageAuditDetailKeySet(keys ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		set[key] = struct{}{}
	}
	return set
}

// managementPublicDetailKeys mirrors the §12 public detail keys shared by
// every scoped action; pinned to the audit domain's exported copy by
// audit_tx_test.go (single source, zero drift — naslo-5s1l).
var managementPublicDetailKeys = map[string]struct{}{
	"phase": {}, "reason": {}, "intent_id": {}, "operation_id": {},
	"initiator_id": {}, "confirmed_by": {},
}

// ManagementAuditActor carries the authenticated actor from the API boundary
// into the Storage transaction. An empty UID stays NULL; the domain does not
// invent a principal. Storage management routes are API-originated, so source
// is fixed to the truthful API surface here.
type ManagementAuditActor struct{ ActorUID string }

// appendStorageManagementAuditTx writes one §12 Storage management event in
// the caller's transaction and reads it back before the transaction can
// commit. It duplicates the narrow audit-row mechanics rather than importing
// the audit domain: architecture dependency rule (a) keeps domain packages
// independent. Action and detail allowlists are pinned against audit in tests.
func appendStorageManagementAuditTx(ctx context.Context, tx *sql.Tx, actor ManagementAuditActor,
	action, result, target string, details map[string]string) error {
	keys, ok := managementActionDetailKeys[action]
	if !ok {
		return errs.E(errs.CodeSchemaInvalid, "storage: management audit action is not in the local allowlist")
	}
	if result != "OK" && result != "DENIED" && result != "FAILED" && result != "UNCERTAIN" {
		return errs.E(errs.CodeSchemaInvalid, "storage: management audit result is not in the vocabulary")
	}
	if result != "OK" && strings.TrimSpace(details["reason"]) == "" {
		return errs.E(errs.CodeSchemaInvalid, "storage: non-OK management audit requires a typed reason")
	}
	if len(details) > 16 {
		return errs.E(errs.CodeSchemaInvalid, "storage: management audit details exceed 16 keys")
	}
	if len(actor.ActorUID) > 128 || strings.ContainsAny(actor.ActorUID, "\r\n\x00") || len(target) > 512 || strings.ContainsAny(target, "\r\n\x00") {
		return errs.E(errs.CodeSchemaInvalid, "storage: management audit actor or target is outside the bounded single-line shape")
	}
	for key, value := range details {
		if _, public := managementPublicDetailKeys[key]; !public {
			if _, allowed := keys[key]; !allowed {
				return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("storage: management audit detail %q is not allowed for %s", key, action))
			}
		}
		if key == "phase" && value != "authorized" && value != "completed" && value != "preflight" {
			return errs.E(errs.CodeSchemaInvalid, "storage: management audit phase is not in the vocabulary")
		}
		if key == "" || len(key) > 32 || len(value) > 512 || strings.ContainsAny(value, "\r\n\x00") {
			return errs.E(errs.CodeSchemaInvalid, "storage: management audit detail is outside the bounded single-line shape")
		}
	}
	if tx == nil {
		return errs.E(errs.CodeInternal, "storage: management audit requires the caller transaction")
	}
	detailsJSON, err := jsonx.CanonicalJSON(details)
	if err != nil {
		return err
	}
	now := jsonx.FormatTime(time.Now())
	var actorArg sql.NullString
	if actor.ActorUID != "" {
		actorArg = sql.NullString{String: actor.ActorUID, Valid: true}
	}
	id := ids.NewUID("ae-")
	n, err := opdb.New(tx).InsertAuditEvent(ctx, opdb.InsertAuditEventParams{
		ID: id, At: now, Source: auditSourceHeader, ActorID: actorArg,
		Action: action, Result: result, Target: target,
		DetailsJson: string(detailsJSON), CreatedAt: now,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errsInternal(fmt.Sprintf("storage: insert management audit event affected %d rows, want 1", n))
	}
	stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetStorageAuditEvent(ctx, id)
	if err != nil {
		return fmt.Errorf("storage: observe management audit event: %w", err)
	}
	if stored.ID != id || stored.At != now || stored.Source != auditSourceHeader || stored.Actor != actor.ActorUID ||
		stored.Action != action || stored.Result != result || stored.Target != target ||
		stored.DetailsJson != string(detailsJSON) || stored.CreatedAt != now {
		return errsInternal(fmt.Sprintf("storage: management audit event %s did not persist the accepted values", id))
	}
	return nil
}

// appendStorageManagementAuditOnceTx is used by migration phase events, whose
// durable migration UID and phase make a safe replay key. An exact existing
// event is verified and reused; conflicting actor/result data is an error.
func appendStorageManagementAuditOnceTx(ctx context.Context, tx *sql.Tx, actor ManagementAuditActor,
	action, result, target string, details map[string]string) error {
	detailsJSON, err := jsonx.CanonicalJSON(details)
	if err != nil {
		return err
	}
	var id string
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM audit_events WHERE source = ? AND action = ? AND target = ? AND details_json = ?`,
		auditSourceHeader, action, target, string(detailsJSON)).Scan(&id)
	if err == nil {
		stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetStorageAuditEvent(ctx, id)
		if err != nil {
			return fmt.Errorf("storage: observe existing management audit event: %w", err)
		}
		if stored.Source != auditSourceHeader || stored.Actor != actor.ActorUID || stored.Action != action ||
			stored.Result != result || stored.Target != target || stored.DetailsJson != string(detailsJSON) {
			return errsInternal(fmt.Sprintf("storage: existing management audit event %s conflicts with replay", id))
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("storage: find management audit replay: %w", err)
	}
	return appendStorageManagementAuditTx(ctx, tx, actor, action, result, target, details)
}

func storageAuditDeviceIdentity(device ObservedDevice) (string, error) {
	if device.MajorMinor == "" {
		return "", errs.E(errs.CodeObservationStale, "storage: observed device identity has no major:minor")
	}
	identity := map[string]string{"major_minor": device.MajorMinor}
	if device.UUID != "" {
		identity["fs_uuid"] = device.UUID
	}
	if device.WWN != "" {
		identity["wwn"] = device.WWN
	}
	if device.Serial != "" {
		identity["serial"] = device.Serial
	}
	if device.SizeBytes > 0 {
		identity["size_bytes"] = fmt.Sprint(device.SizeBytes)
	}
	if device.Fstype != "" {
		identity["fs_type"] = device.Fstype
	}
	encoded, err := jsonx.CanonicalJSON(identity)
	if err != nil {
		return "", err
	}
	if len(encoded) > 512 {
		return "", errs.E(errs.CodeSchemaInvalid, "storage: observed device identity exceeds the audit detail bound")
	}
	return string(encoded), nil
}

func storageMigrationScopeDigest(spaceUID string) string {
	projection, err := jsonx.CanonicalJSON(map[string]string{"kind": "entire_space", "space_uid": spaceUID})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(projection)
	return hex.EncodeToString(sum[:])
}

func auditMigrationOutcome(outcome string) string {
	switch MigrationOutcome(outcome) {
	case MigrationOutcomeSucceeded:
		return "OK"
	case MigrationOutcomeFailed:
		return "FAILED"
	case MigrationOutcomeUncertain, MigrationOutcomeCommitUncertain:
		return "UNCERTAIN"
	default:
		return "FAILED"
	}
}

// auditSourceHeader 是本域发射的来源词汇(产品面全部骑 /api/v1 管理面;
// 字面量同 audit.SourceAPI,钉测同上)。
const auditSourceHeader = "API"

// SpaceAuditFact 携带一次同事务审计发射的事实:actor 是会话主体(空 =
// 调用方无主体,行照落、actor_id NULL),details 是创建/破坏收据的结构化
// 事实(device/fs_uuid 等;值须单行、≤512 字节,与 audit 域自由文本
// 词汇一致)。
type SpaceAuditFact struct {
	Actor   string
	Details map[string]string
}

// spaceWriteOpts 是台账写动词的可选缝载荷。
type spaceWriteOpts struct {
	audit *SpaceAuditFact
	// zfsRecordUID:非空 = 随事务退役该 zfs 池记录行(销毁链收口)。
	zfsRecordUID string
	// destroyAttemptUID:非空 = 随事务把该 storage_destroy_attempts 行
	// 落 SETTLED(销毁链收口,naslo-8dct.13:行与空间 External/绑定删除
	// 原子——行已非 RUNNING 时 typed 冲突回滚,两者永不失配)。
	destroyAttemptUID string
}

// SpaceWriteOption 是 CreateSpace/ReleaseSpace 的可选发射缝。
type SpaceWriteOption func(*spaceWriteOpts)

// WithSpaceAudit 声明本次台账写随事务落一条审计行(创建链=storage.create
// 格式化收据;销毁链=storage.destroy 擦除收据+停止管理结算;动作词由发射
// 点按链给定)。
func WithSpaceAudit(fact SpaceAuditFact) SpaceWriteOption {
	return func(o *spaceWriteOpts) { o.audit = &fact }
}

// WithZFSRecordRemoval 声明本次释放事务同时退役一条 storage_zfs_pool_
// records 行(zfs 销毁链收口,naslo-yoj9:物理池已销毁,记录行与绑定行
// 在同一事务消亡——不留"空间已 External 而记录仍占用挂载点"的半步;
// 行缺席/已删 = RowsAffected 0,typed 冲突,事务回滚)。
func WithZFSRecordRemoval(recordUID string) SpaceWriteOption {
	return func(o *spaceWriteOpts) { o.zfsRecordUID = recordUID }
}

// WithDestroyAttemptSettlement 声明本次释放事务同时把一条
// storage_destroy_attempts 行落 SETTLED(块设备销毁链收口,naslo-8dct.13:
// 尝试行与空间 External、绑定删除三者同一事务——回滚则行保持
// RUNNING、空间保持 Managed;行已非 RUNNING/缺席 = typed 冲突回滚)。
func WithDestroyAttemptSettlement(attemptUID string) SpaceWriteOption {
	return func(o *spaceWriteOpts) { o.destroyAttemptUID = attemptUID }
}

// appendSpaceAuditTx 在调用方事务内落一条 storage 审计行,action 由发射
// 点按链给定(创建链 storage.create,销毁链 storage.destroy)。INSERT
// 失败原样上抛,由外层 Mutate 回滚业务写(审计失败=业务回滚);actor
// 空串写 NULL(没有身份就没有身份,不伪造 actor);details 以 canonical
// JSON 落库(键序确定,审计行是持久事实,编码不随 map 序漂移)。
func appendSpaceAuditTx(ctx context.Context, tx *sql.Tx, fact SpaceAuditFact, action, target string) error {
	now := jsonx.FormatTime(time.Now())
	detailsJSON, err := jsonx.CanonicalJSON(fact.Details)
	if err != nil {
		return err
	}
	var actorArg sql.NullString
	if fact.Actor != "" {
		actorArg = sql.NullString{String: fact.Actor, Valid: true}
	}
	id := ids.NewUID("ae-")
	n, err := opdb.New(tx).InsertAuditEvent(ctx, opdb.InsertAuditEventParams{
		ID: id, At: now, Source: auditSourceHeader, ActorID: actorArg,
		Action: action, Result: "OK", Target: target,
		DetailsJson: string(detailsJSON), CreatedAt: now,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errsInternal(fmt.Sprintf("storage: insert audit event affected %d rows, want 1", n))
	}
	stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetStorageAuditEvent(ctx, id)
	if err != nil {
		return fmt.Errorf("storage: observe audit event: %w", err)
	}
	if stored.ID != id || stored.At != now || stored.Source != auditSourceHeader || stored.Actor != fact.Actor ||
		stored.Action != action || stored.Result != "OK" || stored.Target != target ||
		stored.DetailsJson != string(detailsJSON) || stored.CreatedAt != now {
		return errsInternal(fmt.Sprintf("storage: audit event %s did not persist the accepted values", id))
	}
	return nil
}
