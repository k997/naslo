package apps

// rollbackofficial.go — 操作员显式回退入口(naslo-1m6iy):parked 升级
// journal 的唯一产品结算面。此前 UpgradeTransaction.Rollback 与
// restoreDeclarationFromBackup 在生产零调用(生产 NewUpgradeTransaction 只
// 在 runOfficialUpgrade 内构造且只调 Run),jellyfin/immich 的 RollbackOld
// 钩子如实返回 DEPENDENCY_BLOCKED——本文件接线已被证明安全的回退链:
// 只读观察裁决(Recover)→ 已证备份声明还原(restoreDeclarationFromBackup,
// 逐文件重算 sha256 复核 + 放回读回)→ 新代际不在服务的观察回执 → journal
// 结算 failed + rollback observed。
//
// # 面形态裁决:同步动词 + 显式确认布尔(不是 Operation)
//
// 回退是同步有界动作(声明还原 + 一次观察 + 一次结算),apps 域没有
// operation 行设施;两段 confirm(提交行 + 确认行)需要新的持久形状——
// 无真实需求不引入(工程纪律 10)。确认纪律照 DeleteData 单独确认先例:
// confirmRollback=false 是 typed PRECONDITION_REQUIRED,绝不默认。admin 门
// 在装配面路由注册期钉死(official apps 面同宽)。
//
// 不带 If-Match:回退零 apps 行 CAS 移动(升级失败时基线从未前进,回退把
// 盘面还原到基线),journal 行是唯一被结算的记录,其并发由
// SettleUpgradeJournal 的 WHERE settled_outcome IN ('', 'uncertain') 两段式
// 守卫(n!=1 typed VERSION_CONFLICT)。
//
// # 资格词校验矩阵(裁决:不默认回退旧镜像,architecture.md 同源)
//
// 入口先按 parked 契约做只读观察裁决(Recover:世界可能已漂移,资格词以
// 刷新后的判定为准),然后按刷新词逐字裁决:
//
//	pre-start-rollback   允许——新容器未起、数据未动,恢复 = 纯声明还原
//	                     (旧世界完好或本就停机;PhasePrepared park 与
//	                     PhaseStopped+旧仍在服务 park 两种形态同链)。
//	none                 拒绝——没有盘面效果可撤销(只有本次尝试的 staging
//	                     可清理);journal 行保持 parked。
//	restore-required     拒绝——恢复需要旧声明 + 旧镜像重启腿,本入口不
//	                     服务该腿(诚实缺席;journal 行保持 parked,离线
//	                     处置指引在拒绝词里)。
//	manual-recovery-required 拒绝——新容器已起,数据迁移可能已发生;
//	                     自动回退被「不 downgrade 数据」裁决永久拒绝,
//	                     该资格词永不开放自动回退。
//
// 资格不符的拒绝是 typed DEPENDENCY_BLOCKED,details 逐字携带当前资格词
// (recoveryEligibility)——操作员与 UI 拿到的是 journal 行的原词,不是
// 折算后的近似。观察裁决若把 journal 结算为 succeeded(新代际在服务),
// 回退以 typed VERSION_CONFLICT 拒绝(没有可回退之物,先于资格词判定)。
//
// restore-required 与 manual 两态的完整恢复设计(旧镜像重启 + 旧代际服务
// 证明)需要更大裁决,不在本票硬造——tx.Rollback 的窗口 12 契约(known=
// 恢复已证明)因此仍无生产调用,登记在票注。
//
// # 审计
//
// action 复用 app.upgrade:回退是同一升级事务的恢复结算腿,journal_id /
// journal_phase / recovery_eligibility / settled_outcome 事实链全量入审计
// (§12 白名单既有键,零新词);reason(public 键)携带「rollback observed」
// 使审计行自述为回退。独立 action 词需扩 audit 域 §12 表,不在本票写集,
// 登记遗留。授权审计先于任何盘面效果,拒绝路径走 preflight DENIED
// (recordAppsPreflight 同款)。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// RollbackOfficial 结算一个 parked 升级 journal:只读观察裁决 → 资格词门
// (仅 pre-start-rollback)→ 已证备份声明还原 → 新代际不在服务的观察回执
// → journal 结算 failed + rollback observed(资格词归 none)。成功返回
// 结算后的 journal 行(升级整体 failed 是升级的事实,不是本动词的失败
// ——动词的成功以 journal 结算落库为准,零错误返回)。每一处拒绝都
// typed 逐字,journal 行按各拒绝的语义保持 parked 或如实结算。
func (s *Service) RollbackOfficial(ctx context.Context, uid string, confirmRollback bool, callers ...AuditContext) (UpgradeJournal, error) {
	caller := appsAuditCaller(callers)
	unlock := s.verbs.lock(uid)
	defer unlock()
	// 确认门(DeleteData 同纪律:false 是 typed 428,绝不默认)。
	if !confirmRollback {
		err := errs.E(errs.CodePreconditionRequired,
			"rolling back an upgrade requires the explicit separate confirmation",
			"uid", uid, "confirmRollback", "false")
		return UpgradeJournal{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err, nil))
	}
	// 应用门:Active 的 Official 行(生命周期动词不服务停止管理的应用;
	// 非 Official 是调用方拿错动词类)。
	var a App
	if err := s.db.Read(ctx, func(q sqlite.Querier) error {
		var rerr error
		a, rerr = getApp(ctx, q, uid)
		return rerr
	}); err != nil {
		return UpgradeJournal{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err, nil))
	}
	if a.Status != StatusActive {
		err := errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("app %s is %s; the rollback verb requires an Active app", uid, a.Status),
			"uid", uid, "status", a.Status)
		return UpgradeJournal{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err, nil))
	}
	if a.Kind != KindOfficial {
		err := errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("app %s is %s, not an Official integrated app; the rollback verb serves Official apps only", uid, a.Kind),
			"uid", uid, "kind", a.Kind)
		return UpgradeJournal{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err, nil))
	}
	// journal 门:无活跃 journal(缺席或已终态)= 没有可回退之物。
	probe := NewUpgradeTransaction(s.db, uid, UpgradeEffectLegs{})
	j, err := probe.openJournal(ctx)
	if err != nil {
		return UpgradeJournal{}, err
	}
	if j.ID == "" || j.Settled() {
		err := errs.E(errs.CodeNotFound,
			"no recoverable upgrade journal to roll back", "uid", uid)
		return UpgradeJournal{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err, nil))
	}
	// 只读观察裁决(parked 契约:由下一次显式动作的观察解决)。世界可能
	// 已漂移,资格词以刷新后的判定为准;观察腿按 journal 记录的目标代际
	// 分类服务面。
	composePath := composePathOf(s.composeRoot, uid)
	obsTx := NewUpgradeTransaction(s.db, uid, UpgradeEffectLegs{
		Observe: func(ctx context.Context) (UpgradeObservation, error) {
			return s.observeUpgradeWorld(ctx, uid, composePath, j.ToGeneration)
		},
	})
	adjudicated, _, err := obsTx.Recover(ctx)
	if err != nil {
		return adjudicated, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err,
			map[string]string{"recovery_eligibility": string(j.RecoveryEligibility)}))
	}
	if adjudicated.Settled() {
		err := errs.E(errs.CodeVersionConflict,
			"the parked journal settled by observation (the new generation serves); there is nothing to roll back",
			"uid", uid, "journalId", adjudicated.ID, "settledOutcome", string(adjudicated.SettledOutcome))
		return adjudicated, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err, nil))
	}
	// 资格词门:仅 pre-start-rollback(纯声明还原、数据未动)。不符形态
	// typed 拒绝,details 逐字携带当前资格词;journal 行保持 parked。
	if adjudicated.RecoveryEligibility != RecoveryPreStartRollback {
		err := rollbackEligibilityRefusal(uid, adjudicated)
		return adjudicated, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err,
			map[string]string{"recovery_eligibility": string(adjudicated.RecoveryEligibility)}))
	}
	// 授权审计先于任何盘面效果(升级动词同款)。
	if err := s.recordAppAudit(ctx, caller, auditActionAppUpgrade, uid, auditResultOK, map[string]string{
		"phase": "authorized", "journal_id": adjudicated.ID,
		"journal_phase":        string(adjudicated.Phase),
		"recovery_eligibility": string(adjudicated.RecoveryEligibility),
	}); err != nil {
		return adjudicated, fmt.Errorf("apps: rollback audit authorization failed before the declaration restore: %w", err)
	}
	// 恢复腿(声明材料):已证绑定事实逐文件复核 sha256、放回、读回对账
	// ——证据缺席/篡改在 restore 内 typed 拒绝,journal 保持 parked。
	restored, err := s.restoreDeclarationFromBackup(ctx, uid)
	if err != nil {
		return adjudicated, errors.Join(err, s.recordRollbackOutcomeAudit(ctx, caller, uid, adjudicated, err))
	}
	// 恢复证明(观察回执):新代际不得在服务。还原与观察之间世界漂移
	// (有人起新容器)= 恢复未证明,如实拒绝——不把「结果不明」写成
	// 「已恢复」(原则 4);journal 保持 parked,下一次观察重新裁决。
	obs, err := s.observeUpgradeWorld(ctx, uid, composePath, adjudicated.ToGeneration)
	if err != nil {
		return adjudicated, errors.Join(err, s.recordRollbackOutcomeAudit(ctx, caller, uid, adjudicated, err))
	}
	if obs.NewServing {
		err := errs.E(errs.CodeDependencyBlocked,
			"a new-generation server is serving after the declaration restore; the rollback is not proven, observing instead of claiming recovery",
			"uid", uid, "journalId", adjudicated.ID)
		return adjudicated, errors.Join(err, s.recordRollbackOutcomeAudit(ctx, caller, uid, adjudicated, err))
	}
	// 结算:升级整体 failed + rollback observed(资格词先于 settle 归
	// none——回退已观察,连同终态一并持久化)。
	settled := adjudicated
	settled.RecoveryEligibility = RecoveryNone
	evidence := "rollback observed: " + restored + "; the new generation is not serving"
	final, serr := obsTx.settle(ctx, settled, OutcomeFailed, evidence)
	if serr != nil {
		return settled, serr
	}
	// 完成审计:result=OK(动词成功),reason 自述回退,settled_outcome=
	// failed 是被回退升级的事实。
	if err := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppUpgrade, uid, auditResultOK, map[string]string{
		"phase": "completed", "journal_id": final.ID,
		"journal_phase":        string(final.Phase),
		"recovery_eligibility": string(final.RecoveryEligibility),
		"settled_outcome":      string(final.SettledOutcome),
		"prior_version":        final.FromGeneration, "target_version": final.ToGeneration,
		"reason": "rollback observed: declarations restored from the proven backup",
	}); err != nil {
		return final, errors.Join(err, fmt.Errorf("apps: persist rollback result audit: %w", err))
	}
	return final, nil
}

// rollbackEligibilityRefusal 按刷新后的资格词构造逐字拒绝(四态矩阵的
// 拒绝臂;词形进 details,操作员与 UI 拿到 journal 行的原词)。
func rollbackEligibilityRefusal(uid string, j UpgradeJournal) error {
	switch j.RecoveryEligibility {
	case RecoveryNone:
		return errs.E(errs.CodeDependencyBlocked,
			"the parked journal records no recovery eligibility: no effect reached the declaration face, there is nothing to roll back",
			"uid", uid, "journalId", j.ID, "recoveryEligibility", string(j.RecoveryEligibility))
	case RecoveryRestoreRequired:
		return errs.E(errs.CodeDependencyBlocked,
			"the parked journal is restore-required: recovery needs the old declaration and the old generation restarted, which the rollback entry does not serve; dispose per the journal evidence",
			"uid", uid, "journalId", j.ID, "recoveryEligibility", string(j.RecoveryEligibility))
	case RecoveryManualRecoveryRequired:
		return errs.E(errs.CodeDependencyBlocked,
			"the parked journal is manual-recovery-required: the new generation started and data migration may have begun; automatic rollback is refused by the no-data-downgrade ruling",
			"uid", uid, "journalId", j.ID, "recoveryEligibility", string(j.RecoveryEligibility))
	default:
		return errs.E(errs.CodeSchemaInvalid,
			"the parked journal carries a recovery eligibility outside the four-word vocabulary",
			"uid", uid, "journalId", j.ID, "recoveryEligibility", string(j.RecoveryEligibility))
	}
}

// recordRollbackOutcomeAudit 是授权之后、结算之前的失败审计腿(观察腿
// 失败/恢复腿拒绝/世界漂移):journal 保持 parked(uncertain),审计
// UNCERTAIN 登记——结局不明不是失败也不是成功(原则 4);restore 腿的
// 确证拒绝同样在此登记 FAILED 原因。
func (s *Service) recordRollbackOutcomeAudit(ctx context.Context, caller AuditContext, uid string, j UpgradeJournal, cause error) error {
	result := auditResultFailed
	if errs.Is(cause, errs.CodeOperationUncertain) {
		result = auditResultUncertain
	}
	details := map[string]string{
		"phase": "completed", "reason": auditReason(cause), "journal_id": j.ID,
		"journal_phase":        string(j.Phase),
		"recovery_eligibility": string(j.RecoveryEligibility),
		"settled_outcome":      string(j.SettledOutcome),
	}
	if err := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppUpgrade, uid, result, details); err != nil {
		return fmt.Errorf("apps: persist rollback outcome audit: %w", err)
	}
	return nil
}

// composePathOf 是应用的 compose 声明盘面路径(runOfficialUpgrade 的同一
// 布局事实)。
func composePathOf(composeRoot, uid string) string {
	return filepath.Join(composeRoot, uid, composeFileName)
}
