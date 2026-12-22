package apps

// upgradejournal.go — 官方应用升级 journal(naslo-vpve;docs/design 由
// naslo-cqi3 的 13 故障窗口给出,用户 2026-10-24 裁决落地)。
//
// 版本无关的事务机制:本文件的 phase/effect/evidence 状态机不感知任何应用
// 版本语义——Jellyfin/Immich 的版本支持矩阵(源版本→目标版本、布局世代)
// 是集成层数据(integrations/*/upgrade.go),经 UpgradeTransaction 的
// generation 标识注入。机制与兼容性分离,两侧可独立验证。
//
// 相位与效果(每相位一次效果发出,一次证据读回;效果腿由装配层注入,测试
// 注入故障)。拉取为什么在放置之后:引擎的拉取按盘面声明问注册表,目标
// 代际的镜像只在声明里才有名字——先放声明(备份已证明)再拉取,拉取失败
// 的结局才是"声明可从已证明备份恢复、旧世界仍在服务"(窗口 2 的轻清理),
// 而不是把旧世界暴露在"目标镜像根本不可得"的风险里一路走到停旧之后。
//
//	authorized → prepared   放置新声明文件(备份先证明)
//	prepared  → stopped     拉取目标镜像 → 应用一致性数据快照 → 停旧应用
//	stopped   → started     起新应用(新镜像/新声明)
//	started   → verified    契约/隔离/核心读写验证
//	verified  → settled     成功结算
//
// 相位列记录最后完成的相位;parked(uncertain)不是相位,是结算列的值——
// 已停机世界的事实在相位里,parked 的事实在 settled_outcome 里,两个问
// 题不挤同一列。
//
// 恢复资格(裁决:不默认回退旧镜像;四态显式):
//
//	none                    未发出任何盘面效果(或已成功结算)——只有自身
//	                        staging 可清理
//	pre-start-rollback      新容器未起,声明文件可从已证明备份恢复
//	                        (窗口 2/3/6;旧容器仍在服务时停止失败也落此)
//	restore-required        旧容器已停或停态不可证,恢复 = 旧声明 + 旧镜像
//	                        重启(窗口 4/5;需备份一致性证明)
//	manual-recovery-required 新容器已起,数据迁移可能已发生——不能证明
//	                        备份一致性与恢复成功时拒绝自动恢复保证
//	                        (窗口 8/9/12:人工介入,不 downgrade 数据)
//
// 崩溃恢复(AdjudicateRecovery):进程在任一窗口死亡后,下一次动词读取
// journal,按相位 + 只读观察结算——只观察、不盲重试(SH-19);UNCERTAIN
// 保留同目标围栏,由下一次显式动作的观察解决,永不静默重放。

import (
	"context"
	"database/sql"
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

// UpgradePhase 是升级事务的相位(词形与迁移 v075 的 CHECK 一致)。
type UpgradePhase string

const (
	// PhaseAuthorized:授权与版本契约冻结(窗口 1 的拒绝面在此前;镜像
	// 拉取也记在本相位内——拉取不碰盘面声明)。
	PhaseAuthorized UpgradePhase = "authorized"
	// PhasePrepared:新声明文件已放置且备份已证明(混合代际面,窗口 6)。
	PhasePrepared UpgradePhase = "prepared"
	// PhaseStopped:旧应用已停(窗口 4/5)。
	PhaseStopped UpgradePhase = "stopped"
	// PhaseStarted:新应用已起(窗口 8/9——数据迁移可能已发生)。
	PhaseStarted UpgradePhase = "started"
	// PhaseVerified:契约/隔离/核心读写验证通过(窗口 10)。
	PhaseVerified UpgradePhase = "verified"
	// PhaseSettled:终态相位(结算完成)。
	PhaseSettled UpgradePhase = "settled"
	// PhaseRecoveryPending:保留词形(迁移 CHECK 在册)。parked 状态由
	// settled_outcome='uncertain' 承载、相位仍记最后完成相位——本值只
	// 用于"相位不可判读"的预留,现有裁决不产生该行。
	PhaseRecoveryPending UpgradePhase = "recovery-pending"
)

// RecoveryEligibility 是恢复资格四态(裁决:不默认回退旧镜像)。
type RecoveryEligibility string

const (
	// RecoveryNone:无恢复资格(尚未发出任何盘面效果,或已成功结算)。
	RecoveryNone RecoveryEligibility = "none"
	// RecoveryPreStartRollback:新容器未起,声明文件可从已证明备份恢复。
	RecoveryPreStartRollback RecoveryEligibility = "pre-start-rollback"
	// RecoveryRestoreRequired:需恢复旧声明+旧镜像(数据未迁移或停态不可证)。
	RecoveryRestoreRequired RecoveryEligibility = "restore-required"
	// RecoveryManualRecoveryRequired:人工介入;不自动回退、不 downgrade 数据。
	RecoveryManualRecoveryRequired RecoveryEligibility = "manual-recovery-required"
)

// UpgradeOutcome 是升级的三态结算。
type UpgradeOutcome string

const (
	OutcomeSucceeded UpgradeOutcome = "succeeded"
	OutcomeFailed    UpgradeOutcome = "failed"
	OutcomeUncertain UpgradeOutcome = "uncertain"
)

// UpgradeOptions 是升级事务的调用方选项(动词层从规格装配)。
type UpgradeOptions struct {
	// RollbackGuaranteeAccepted 声明调用方已确认:无证明一致的数据
	// 快照时,升级不可自动回退(cqi3 窗口 5 的"独立确认或阻断")。
	RollbackGuaranteeAccepted bool
}

// journalDB 是 journal 持久化的最小依赖(域 ControlDB 的同型缝;生产
// 经 Service.db 传入,测试传 *sqlite.DB——同一形状,两条路径)。
type journalDB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// UpgradeJournal 是一条升级事务的持久记录(phase/effect/evidence 本体 +
// 恢复资格 + 结算)。字段与迁移 v075 逐列对应。
type UpgradeJournal struct {
	ID                  string
	AppUID              string
	Phase               UpgradePhase
	EffectIssued        string
	Evidence            string
	RecoveryEligibility RecoveryEligibility
	SettledOutcome      UpgradeOutcome
	FromGeneration      string
	ToGeneration        string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Settled 报告 journal 是否已到终态(succeeded/failed)。uncertain 是
// parked 不是终态:它保留同目标围栏,等待下一次显式观察。
func (j UpgradeJournal) Settled() bool {
	return j.SettledOutcome == OutcomeSucceeded || j.SettledOutcome == OutcomeFailed
}

// Parked 报告 journal 是否停在 uncertain(等观察,不盲重试)。
func (j UpgradeJournal) Parked() bool { return j.SettledOutcome == OutcomeUncertain }

// UpgradeEffectLegs 是升级事务的效果通道(装配层注入;测试注入故障)。
// 三值腿的语义统一:
//
//	known=true,  err=nil  效果确证完成
//	known=true,  err!=nil 确证失败或 typed 拒绝(前提门/备份未证明等)
//	known=false, err=nil  结局不可观察(ACK/回执丢失)——parked,只观察
//
// known=false 且 err!=nil 不存在:不可观察必须携带原因,否则调用方无法
// 归因(不造"静默的不可证")。
type UpgradeEffectLegs struct {
	// PullImages 拉取目标镜像(cqi3 窗口 2:拉取中失败只清理自身
	// staging,旧世界零触碰;拉取 ACK 不代表容器升级)。
	PullImages func(ctx context.Context) error
	// PlaceFiles 放置新声明文件(compose+.env);已放置内容的备份由本腿
	// 先行证明并返回 backupProven。窗口 3:备份未绑定/未读回 = 拒绝前进;
	// 窗口 6:半套新文件落盘时本腿必须返回可判定的结局。
	PlaceFiles func(ctx context.Context) (backupProven bool, err error)
	// SnapshotData 取应用一致性数据快照并验证(窗口 5:文件备份不等于
	// 数据回滚资格;快照未证明 = 拒绝停旧应用)。
	SnapshotData func(ctx context.Context) (proven bool, err error)
	// StopOld 停旧应用(窗口 4:ACK 丢失时 known=false,不得盲重发)。
	StopOld func(ctx context.Context) (known bool, err error)
	// StartNew 起新应用(窗口 8:部分服务半新半旧由 VerifyNew 枚举,
	// 本腿只对"起"这一动作的三态负责)。
	StartNew func(ctx context.Context) (known bool, err error)
	// VerifyNew 验证新应用(契约/隔离/核心读写;窗口 10 全齐才 verified)。
	VerifyNew func(ctx context.Context) (evidence string, err error)
	// RollbackOld 执行恢复(窗口 12:旧声明+旧镜像重启并验证旧代际重新
	// 服务;恢复失败不得报道已恢复,不可证 = UNCERTAIN)。
	RollbackOld func(ctx context.Context) (known bool, err error)
	// Observe 是崩溃恢复与重试续跑的只读观察面(当前世界事实)。
	Observe func(ctx context.Context) (UpgradeObservation, error)
}

// UpgradeObservation 是恢复裁决的世界事实(只读腿的回执)。
type UpgradeObservation struct {
	// NewServing:新代际容器在服务且契约验证通过。
	NewServing bool
	// OldServing:旧代际容器在服务。
	OldServing bool
	// FilesAreNewGeneration:盘面声明文件等于新代际(备份未恢复)。
	FilesAreNewGeneration bool
	// DataMigrationPossible:新容器是否可能已迁移数据(启动即可能)。
	DataMigrationPossible bool
}

// UpgradeTransaction 驱动一次升级事务(journal 持久 + 效果腿 + 观察
// 结算)。零持久幻想:每个相位推进都是 err 先上抛、n!=1 typed 冲突的
// 两段式(RowsAffected 纪律),journal 行是事务唯一真相。
type UpgradeTransaction struct {
	db      journalDB
	appUID  string
	legs    UpgradeEffectLegs
	now     func() time.Time
	mintUID func() string
	// notes 是装配层拥有的行内证据指针(拉取腿的钉值核对事实等);nil =
	// 无附加事实。
	notes transactionNotes
}

// transactionNotes 是事务推进中由腿写入、advance 读回追加的证据槽。
type transactionNotes struct {
	pull  *string
	place *string
}

// NewUpgradeTransaction 构造事务驱动器。
func NewUpgradeTransaction(db journalDB, appUID string, legs UpgradeEffectLegs) *UpgradeTransaction {
	return &UpgradeTransaction{
		db:      db,
		appUID:  appUID,
		legs:    legs,
		now:     time.Now,
		mintUID: func() string { return ids.NewUID("upgj-") },
	}
}

// WithNotes 装配行内证据槽(拉取腿的钉值核对事实、放置腿的备份绑定
// 事实);返回自身以便链式注入。nil 槽 = 无附加事实。
func (t *UpgradeTransaction) WithNotes(notes transactionNotes) *UpgradeTransaction {
	t.notes = notes
	return t
}

// Run 执行升级事务:begin → 拉取 → prepared → 快照 → stopped → started
// → verified → settled。任一脚确证失败按相位结算 failed(资格见相位);
// 结局不可观察结算 uncertain 并 parked 同目标围栏。已存在活跃 journal
// 时:终态拒绝双开;parked 拒绝盲续跑(先 Recover 观察);未结算的同相位
// journal 以观察门续跑(幂等重试,不重放已证效果)。
func (t *UpgradeTransaction) Run(ctx context.Context, fromGeneration, toGeneration string) (UpgradeJournal, error) {
	j, err := t.openJournal(ctx)
	if err != nil {
		return UpgradeJournal{}, err
	}
	switch {
	case j.ID == "":
		j, err = t.begin(ctx, fromGeneration, toGeneration)
		if err != nil {
			return UpgradeJournal{}, err
		}
	case j.Settled():
		return UpgradeJournal{}, errs.E(errs.CodeVersionConflict,
			"an upgrade journal for this app is already settled; start a new transaction",
			"appUid", t.appUID, "journalId", j.ID, "settledOutcome", string(j.SettledOutcome))
	case j.Parked():
		// naslo-97y7t:parked journal 先走只读恢复裁决(Recover 的核心,
		// 生产接线此前缺席):崩溃在 verify 后、settle 前的世界由观察
		// 自动结算为 succeeded——调用方重试即开新事务;其余形态刷新
		// 资格词后仍 parked,typed uncertain 如实上抛(资格词进 details,
		// 操作员回退入口见票内范围记录)。
		settled, _, rerr := t.Recover(ctx)
		if rerr != nil {
			return UpgradeJournal{}, rerr
		}
		if settled.Settled() {
			return UpgradeJournal{}, errs.E(errs.CodeVersionConflict,
				"the previous upgrade attempt settled by observation (the new generation serves); start a new transaction",
				"appUid", t.appUID, "journalId", settled.ID, "settledOutcome", string(settled.SettledOutcome))
		}
		return UpgradeJournal{}, errs.E(errs.CodeOperationUncertain,
			"the previous upgrade attempt is parked with an uncertain outcome; it needs an explicit recovery decision before another upgrade",
			"appUid", t.appUID, "journalId", settled.ID, "phase", string(settled.Phase),
			"recoveryEligibility", string(settled.RecoveryEligibility))
	}
	// 续跑门(幂等重试):相位领先 authorized 时,先只读观察世界,确认盘面
	// 与 journal 记录一致才继续——矛盾即 typed 拒绝(drift),绝不盲重放。
	obs, err := t.observe(ctx)
	if err != nil {
		return j, err
	}
	if cerr := t.resumeGate(j, obs); cerr != nil {
		return j, cerr
	}
	return t.drive(ctx, j)
}

// legSpec 是一个相位推进步骤:效果腿 + 该步骤的相位(from → to)与效果
// 词,以及两种失败结局各自的恢复资格(确证失败 vs 不可观察——停旧腿两者
// 资格不同,见窗口 4)。from==to 的步骤(拉取/快照)不推进相位,凭
// effectIssued 防重放。
type legSpec struct {
	from                 UpgradePhase
	to                   UpgradePhase
	effect               string
	evidence             string
	eligibility          RecoveryEligibility // 确证失败
	uncertainEligibility RecoveryEligibility // 不可观察
	leg                  func() (known bool, err error)
	// note 是可选的行内证据指针:腿在成功路上发现的运行时事实(例如快照
	// 一致性不可证明)由腿写入、advance 在读回时追加——证据是观察,不是
	// 调用方的意图陈述。
	note *string
}

// drive 按相位推进剩余效果。每个腿失败即结算(见 runLeg),相位停留在
// 最后完成处。
func (t *UpgradeTransaction) drive(ctx context.Context, j UpgradeJournal) (UpgradeJournal, error) {
	// snapshotNote 是快照腿在成功路上写下的资格事实(见 legSpec.note)。
	snapshotNote := ""
	steps := []legSpec{
		{
			from: PhaseAuthorized, to: PhasePrepared, effect: "place-files",
			evidence:    "compose+.env placed; backup proven before the first new byte",
			eligibility: RecoveryPreStartRollback, uncertainEligibility: RecoveryPreStartRollback,
			// place 槽携带放置腿的备份绑定事实(备份目录 + 逐文件
			// name:sha256:size:mode)——恢复腿的对账材料进证据链。
			note: t.notes.place,
			leg: func() (bool, error) {
				proven, perr := t.legs.PlaceFiles(ctx)
				if perr != nil {
					return false, perr
				}
				if !proven {
					return false, errs.E(errs.CodeInternal,
						"upgrade: the new declaration files were placed but the backup was not proven; refusing to treat the mixed generation as recoverable")
				}
				return true, nil
			},
		},
		{
			from: PhasePrepared, to: PhasePrepared, effect: "pull-images",
			evidence:    "target images pulled per the new declaration; the pull is not the upgrade",
			eligibility: RecoveryPreStartRollback, uncertainEligibility: RecoveryPreStartRollback,
			note: t.notes.pull,
			leg: func() (bool, error) {
				if t.legs.PullImages == nil {
					return false, errs.E(errs.CodeDependencyBlocked,
						"upgrade: no image pull leg is wired; the target image cannot be proven present",
						"appUid", t.appUID)
				}
				return true, t.legs.PullImages(ctx)
			},
		},
		{
			from: PhasePrepared, to: PhasePrepared, effect: "snapshot-data",
			evidence:    "application-consistent data snapshot taken and verified",
			eligibility: RecoveryPreStartRollback, uncertainEligibility: RecoveryPreStartRollback,
			note: &snapshotNote,
			leg: func() (bool, error) {
				if t.legs.SnapshotData == nil {
					return false, errs.E(errs.CodeDependencyBlocked,
						"upgrade: no data snapshot leg is wired; a file backup is not data rollback eligibility",
						"appUid", t.appUID)
				}
				// proven=false 不是事务失败:一致性不可证明是应用事实(cqi3
				// 窗口 5),是否阻断由装配层按调用方的独立确认裁决(腿返回
				// typed 拒绝即阻断)。事务只如实记录资格事实。
				proven, serr := t.legs.SnapshotData(ctx)
				if serr != nil {
					return false, serr
				}
				if !proven {
					snapshotNote = "data snapshot present but consistency unproven; automatic data restore refused (rollback guarantee refused)"
				}
				return true, nil
			},
		},
		{
			from: PhasePrepared, to: PhaseStopped, effect: "stop-old",
			evidence:    "old containers stopped; rollback = restore files + old images",
			eligibility: RecoveryPreStartRollback, uncertainEligibility: RecoveryRestoreRequired,
			leg: func() (bool, error) {
				known, serr := t.legs.StopOld(ctx)
				if serr != nil {
					return false, serr
				}
				return known, nil
			},
		},
		{
			from: PhaseStopped, to: PhaseStarted, effect: "start-new",
			evidence:    "new containers started; data migration may have begun",
			eligibility: RecoveryManualRecoveryRequired, uncertainEligibility: RecoveryManualRecoveryRequired,
			leg: func() (bool, error) {
				known, serr := t.legs.StartNew(ctx)
				if serr != nil {
					return false, serr
				}
				return known, nil
			},
		},
		{
			from: PhaseStarted, to: PhaseVerified, effect: "verify-new",
			evidence:    "contract/isolation/core read-write verified",
			eligibility: RecoveryManualRecoveryRequired, uncertainEligibility: RecoveryManualRecoveryRequired,
			leg: func() (bool, error) {
				evidence, verr := t.legs.VerifyNew(ctx)
				if verr != nil {
					return false, verr
				}
				j.Evidence = joinEvidence(j.Evidence, evidence)
				return true, nil
			},
		},
	}
	for _, step := range steps {
		var err error
		j, err = t.runLeg(ctx, j, step)
		if err != nil {
			return j, err
		}
	}
	// settled:成功结算(窗口 11 的结算失败由 Recover 只读重观察)。成功
	// 的 journal 没有恢复面——资格词置 none 随终态落库,不遗留最后一腿
	// 的「若失败则…」旧词(naslo-txjm7)。
	j.RecoveryEligibility = RecoveryNone
	return t.settle(ctx, j, OutcomeSucceeded, "upgrade settled after observation")
}

// runLeg 执行一个相位推进:先发效果,成功才持久化相位。失败按三态结算:
// 不可观察(parked uncertain,资格 uncertainEligibility)或确证失败
// (failed,资格 eligibility)。幂等:重入时已完成步骤跳过——from!=当前
// 相位,或同相位步骤的效果词已在册(不重放已证效果,SH-19)。
func (t *UpgradeTransaction) runLeg(ctx context.Context, j UpgradeJournal, step legSpec) (UpgradeJournal, error) {
	if j.Settled() {
		return j, errs.E(errs.CodeVersionConflict, "journal is already settled", "journalId", j.ID)
	}
	if step.from != j.Phase {
		return j, nil
	}
	if step.to == step.from && hasEffect(j.EffectIssued, step.effect) {
		return j, nil
	}
	known, lerr := step.leg()
	if lerr != nil {
		// 腿错误自带三态:CodeOperationUncertain = 结局不可观察(带回
		// 原因的 parked);其余 = 确证失败或 typed 拒绝(前提门/备份未
		// 证明/确定性契约拒绝)。调用方拿到的是腿错误的原码——升级为什
		// 么失败由腿说,不折算成结算码。
		uncertain := errs.Is(lerr, errs.CodeOperationUncertain)
		eligibility := step.eligibility
		if uncertain {
			eligibility = step.uncertainEligibility
		}
		settled, serr := t.failAt(ctx, j, uncertain, eligibility, legFailureReason(lerr))
		if serr != nil {
			return settled, errors.Join(lerr, serr)
		}
		return settled, lerr
	}
	if !known {
		settled, serr := t.failAt(ctx, j, true, step.uncertainEligibility,
			fmt.Sprintf("effect %q ended unobservable (no ACK/receipt); observing instead of re-issuing", step.effect))
		if serr != nil {
			return settled, serr
		}
		return settled, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("effect %q ended unobservable (no ACK/receipt); observing instead of re-issuing", step.effect),
			"appUid", t.appUID, "journalId", j.ID, "phase", string(j.Phase),
			"recoveryEligibility", string(step.uncertainEligibility))
	}
	return t.advance(ctx, j, step)
}

// failAt 按资格结算失败:uncertain=true → parked(uncertain,保留同目标
// 围栏等观察);false → failed。资格由步骤声明(裁决:不默认回退旧镜像)。
// 返回的错误只是持久化错误——调用方把腿错误/不可观察词形自己带给上层
// (升级为什么失败由腿说,不折算成结算码)。
func (t *UpgradeTransaction) failAt(ctx context.Context, j UpgradeJournal, uncertain bool, eligibility RecoveryEligibility, reason string) (UpgradeJournal, error) {
	outcome := OutcomeFailed
	if uncertain {
		outcome = OutcomeUncertain
	}
	// 资格词先于 settle 落在 journal 上——SettleUpgradeJournal 连同终态
	// 一并持久化(naslo-txjm7:此前只改内存,行读回的是上一次 advance
	// 的旧词)。
	j.RecoveryEligibility = eligibility
	return t.settle(ctx, j, outcome, reason)
}

// outcomeError 把结算结果翻译成调用方的 typed 错误(uncertain 用
// OPERATION_UNCERTAIN:调用方只观察,不重试)。
func outcomeError(appUID string, j UpgradeJournal, uncertain bool, reason string) error {
	if uncertain {
		return errs.E(errs.CodeOperationUncertain, reason,
			"appUid", appUID, "journalId", j.ID, "phase", string(j.Phase),
			"recoveryEligibility", string(j.RecoveryEligibility))
	}
	return errs.E(errs.CodeInternal, reason,
		"appUid", appUID, "journalId", j.ID, "phase", string(j.Phase),
		"recoveryEligibility", string(j.RecoveryEligibility))
}

// resumeGate 是幂等重试的观察门:journal 相位领先 authorized 时,只读
// 观察必须与记录一致——盘面是新代际、旧代际状态与相位相符。矛盾 =
// typed 拒绝(drift/不可证),调用方走 Recover,不盲重放(SH-19)。
func (t *UpgradeTransaction) resumeGate(j UpgradeJournal, obs UpgradeObservation) error {
	switch j.Phase {
	case PhaseAuthorized:
		return nil
	case PhasePrepared:
		// 声明文件必须已是新代际(place 效果的落盘事实);新代际服务在
		// 场 = 效果历史不完整,交人工。
		if obs.NewServing {
			return errs.E(errs.CodeOperationUncertain,
				"resume refused: a new-generation server is serving before the recorded start effect; the effect history is incomplete",
				"appUid", t.appUID, "journalId", j.ID, "phase", string(j.Phase))
		}
		if !obs.FilesAreNewGeneration {
			return errs.E(errs.CodeOperationUncertain,
				"resume refused: the declaration files are not the generation this journal placed; external drift must be observed first",
				"appUid", t.appUID, "journalId", j.ID, "phase", string(j.Phase))
		}
		return nil
	case PhaseStopped:
		// 旧代际必须确实不在服务(停旧效果的落盘事实)。
		if obs.OldServing {
			return errs.E(errs.CodeOperationUncertain,
				"resume refused: the old generation still serves although the journal records it stopped; observe before continuing",
				"appUid", t.appUID, "journalId", j.ID, "phase", string(j.Phase))
		}
		return nil
	case PhaseStarted, PhaseVerified:
		// 起新之后的续跑只允许"观察后结算",不重发 up:新代际不在服务
		// = 人工恢复资格,直接拒绝续跑。
		if !obs.NewServing {
			return errs.E(errs.CodeOperationUncertain,
				"resume refused: the new generation is not serving after the recorded start; manual recovery, no blind re-start",
				"appUid", t.appUID, "journalId", j.ID, "phase", string(j.Phase))
		}
		return nil
	default:
		return errs.E(errs.CodeSchemaInvalid,
			"journal phase is outside the drive vocabulary", "journalId", j.ID, "phase", string(j.Phase))
	}
}

// AdjudicateRecovery 是崩溃恢复裁决(纯函数):进程在任一窗口死亡后,按
// journal 相位 + 只读观察结算。规则(绝不默认回退旧镜像):
//   - authorized 且无新服务:资格 none——未碰盘面,只清自身 staging;
//   - prepared 且盘面是新代际、新未服务:pre-start-rollback 成立——
//     调用方从已证明备份恢复文件(本函数只裁决,不执行效果);
//   - stopped 且旧未服务:restore-required;旧仍在服务(停止未生效):
//     pre-start-rollback(旧世界完好);
//   - started 之后(含 started/verified):manual-recovery-required——
//     数据迁移可能已发生,拒绝自动恢复保证;
//   - verified 且观察新在服务:直接结算 succeeded(不重放任何效果);
//   - 其余不可判读:uncertain,保留同目标围栏。
func AdjudicateRecovery(j UpgradeJournal, obs UpgradeObservation) (UpgradeJournal, error) {
	if j.Settled() {
		return j, errs.E(errs.CodeVersionConflict,
			"journal is already settled", "journalId", j.ID)
	}
	switch j.Phase {
	case PhaseVerified:
		if obs.NewServing {
			j.Phase = PhaseSettled
			j.SettledOutcome = OutcomeSucceeded
			j.Evidence = joinEvidence(j.Evidence, "recovery observation: the new generation serves; settled by observation")
			return j, nil
		}
		return parkRecovery(j, RecoveryManualRecoveryRequired,
			"recovery observation: the new generation does not serve; rollback eligibility is manual (data may have migrated)"), nil
	case PhaseStarted:
		// 新容器已起:数据迁移可能已发生——人工资格,不自动回退。
		if obs.NewServing {
			return parkRecovery(j, RecoveryManualRecoveryRequired,
				"recovery observation: the new generation serves but the upgrade never reached verified; settle by an explicit verify pass"), nil
		}
		return parkRecovery(j, RecoveryManualRecoveryRequired,
			"recovery observation: the new generation does not serve; manual recovery required (no automatic rollback to the old image)"), nil
	case PhaseStopped:
		if obs.NewServing {
			// 新代际在服务(journal 停在 stopped 而 start 效果已先行落地,
			// 数据迁移可能已开始):与 PhaseStarted 同判——manual,绝不给
			// restore-required 误导操作员对可能已迁移的数据做旧镜像恢复
			//(naslo-tlnx5;文件头 35-37 裁决:started 之后 manual、不
			// downgrade 数据)。
			return parkRecovery(j, RecoveryManualRecoveryRequired,
				"recovery observation: the new generation serves before the recorded start effect settled; treat as manual (data may have migrated)"), nil
		}
		if obs.OldServing {
			// 旧容器仍在服务(停止未生效):旧世界完好,恢复资格最轻。
			return parkRecovery(j, RecoveryPreStartRollback,
				"recovery observation: the old generation still serves; the new declaration can be rolled back from the proven backup"), nil
		}
		return parkRecovery(j, RecoveryRestoreRequired,
			"recovery observation: neither generation serves; restore the old declaration and images (restore-required)"), nil
	case PhasePrepared, PhaseAuthorized:
		if obs.NewServing {
			return parkRecovery(j, RecoveryManualRecoveryRequired,
				"recovery observation: a new-generation server is up before the recorded start effect; treat as manual (the effect history is incomplete)"), nil
		}
		if j.Phase == PhasePrepared || obs.FilesAreNewGeneration {
			// 声明文件已落在盘面(place 效果的事实,即使相位词还停在
			// authorized):从已证明备份恢复整套,再读回。
			return parkRecovery(j, RecoveryPreStartRollback,
				"recovery observation: no new server; roll back the declaration files from the proven backup (pre-start-rollback)"), nil
		}
		return parkRecovery(j, RecoveryNone,
			"recovery observation: no effect reached the declaration face; only this attempt's staging is reclaimable"), nil
	default:
		return j, errs.E(errs.CodeSchemaInvalid,
			"journal phase is outside the recovery vocabulary", "journalId", j.ID, "phase", string(j.Phase))
	}
}

// parkRecovery 把 journal 置为 parked(uncertain)并记恢复资格与证据
// (相位不动:最后完成的相位是停机世界的事实)。
func parkRecovery(j UpgradeJournal, eligibility RecoveryEligibility, evidence string) UpgradeJournal {
	j.SettledOutcome = OutcomeUncertain
	j.RecoveryEligibility = eligibility
	j.Evidence = joinEvidence(j.Evidence, evidence)
	return j
}

// Recover 读取活跃 journal 并以只读观察结算(崩溃恢复入口)。不执行
// 任何效果腿;UNCERTAIN 的 journal 保留同目标围栏,由下一次显式动作
// 观察解决。
func (t *UpgradeTransaction) Recover(ctx context.Context) (UpgradeJournal, UpgradeObservation, error) {
	j, err := t.openJournal(ctx)
	if err != nil {
		return UpgradeJournal{}, UpgradeObservation{}, err
	}
	if j.ID == "" || j.Settled() {
		return UpgradeJournal{}, UpgradeObservation{}, errs.E(errs.CodeNotFound,
			"no recoverable upgrade journal", "appUid", t.appUID)
	}
	obs, err := t.observe(ctx)
	if err != nil {
		return j, UpgradeObservation{}, err
	}
	settled, aerr := AdjudicateRecovery(j, obs)
	if aerr != nil {
		return j, obs, aerr
	}
	persisted, err := t.persistRecovery(ctx, settled)
	if err != nil {
		return j, obs, err
	}
	return persisted, obs, nil
}

// Rollback 执行恢复腿并结算(窗口 8/12:恢复开始也必须 journal;恢复
// 失败不得报道已恢复)。恢复腿必须证明旧代际重新服务(known=true);
// 不可证 = parked uncertain,保留备份与占用供人工恢复,绝不把"结果
// 不明"写成"已恢复"(原则 4)。
func (t *UpgradeTransaction) Rollback(ctx context.Context) (UpgradeJournal, error) {
	j, err := t.openJournal(ctx)
	if err != nil {
		return UpgradeJournal{}, err
	}
	if j.ID == "" || j.Settled() {
		return UpgradeJournal{}, errs.E(errs.CodeNotFound,
			"no recoverable upgrade journal to roll back", "appUid", t.appUID)
	}
	if t.legs.RollbackOld == nil {
		return UpgradeJournal{}, errs.E(errs.CodeDependencyBlocked,
			"upgrade: no rollback leg is wired; recovery cannot be proven", "appUid", t.appUID)
	}
	known, rerr := t.legs.RollbackOld(ctx)
	if rerr != nil {
		return j, rerr
	}
	if !known {
		reason := "rollback outcome is unobservable; the backup and occupancy are retained for manual recovery"
		settled, serr := t.failAt(ctx, j, true, RecoveryManualRecoveryRequired, reason)
		if serr != nil {
			return settled, serr
		}
		return settled, outcomeError(t.appUID, settled, true, reason)
	}
	// 恢复验证成功:本次升级整体 FAILED + rollback_observed(窗口 12)。
	// 资格词先于 settle 置 none——回退已观察,不再有恢复资格,连同终态
	// 一并持久化(naslo-txjm7)。
	j.RecoveryEligibility = RecoveryNone
	settled, serr := t.settle(ctx, j, OutcomeFailed,
		"rollback observed: the old generation serves again after recovery; the upgrade itself failed")
	if serr != nil {
		return j, serr
	}
	return settled, outcomeError(t.appUID, settled, false,
		"the upgrade failed and the rollback was observed; the app serves the old generation again")
}

// --- 持久化与相位推进 -------------------------------------------------------

func (t *UpgradeTransaction) openJournal(ctx context.Context) (UpgradeJournal, error) {
	var row opdb.AppUpgradeJournal
	err := t.db.Read(ctx, func(q sqlite.Querier) error {
		var rerr error
		row, rerr = opdb.New(sqlite.ReadOnly{Querier: q}).GetActiveUpgradeJournalByApp(ctx, t.appUID)
		return rerr
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return UpgradeJournal{}, nil
		}
		return UpgradeJournal{}, err
	}
	j, jerr := journalFromRow(row)
	if jerr != nil {
		return UpgradeJournal{}, jerr
	}
	return j, nil
}

func (t *UpgradeTransaction) begin(ctx context.Context, fromGeneration, toGeneration string) (UpgradeJournal, error) {
	if fromGeneration == "" || toGeneration == "" {
		return UpgradeJournal{}, errs.E(errs.CodeSchemaInvalid,
			"upgrade journal requires both generation identities", "appUid", t.appUID)
	}
	now := t.now()
	j := UpgradeJournal{
		ID:                  t.mintUID(),
		AppUID:              t.appUID,
		Phase:               PhaseAuthorized,
		EffectIssued:        "authorize",
		Evidence:            "version contract frozen; no effect issued",
		RecoveryEligibility: RecoveryNone,
		FromGeneration:      fromGeneration,
		ToGeneration:        toGeneration,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	var n int64
	err := t.db.Mutate(ctx, func(tx *sql.Tx) error {
		var ierr error
		n, ierr = opdb.New(tx).InsertUpgradeJournal(ctx, opdb.InsertUpgradeJournalParams{
			ID: j.ID, AppUid: j.AppUID, Phase: string(j.Phase), EffectIssued: j.EffectIssued,
			Evidence: j.Evidence, RecoveryEligibility: string(j.RecoveryEligibility),
			SettledOutcome: "", FromGeneration: j.FromGeneration, ToGeneration: j.ToGeneration,
			CreatedAt: jsonx.FormatTime(j.CreatedAt), UpdatedAt: jsonx.FormatTime(j.UpdatedAt),
		})
		return ierr
	})
	if err != nil {
		return UpgradeJournal{}, err
	}
	if n != 1 {
		return UpgradeJournal{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("upgrade journal insert affected %d rows, want 1", n))
	}
	return j, nil
}

// advance 持久化一个相位的推进(效果已由 runLeg 确证完成)。两段式:
// err 先上抛、n!=1 typed 冲突(n==0 = journal 被并发移动,UNCERTAIN 而
// 非成功,纪律 2)。
func (t *UpgradeTransaction) advance(ctx context.Context, j UpgradeJournal, step legSpec) (UpgradeJournal, error) {
	j.Phase = step.to
	if step.from == step.to && j.EffectIssued != "" {
		j.EffectIssued = appendEffect(j.EffectIssued, step.effect)
	} else {
		j.EffectIssued = step.effect
	}
	evidence := step.evidence
	if step.note != nil && *step.note != "" {
		evidence = joinEvidence(evidence, *step.note)
	}
	j.Evidence = joinEvidence(j.Evidence, evidence)
	j.RecoveryEligibility = step.eligibility
	j.UpdatedAt = t.now()
	var n int64
	err := t.db.Mutate(ctx, func(tx *sql.Tx) error {
		var uerr error
		n, uerr = opdb.New(tx).AdvanceUpgradeJournalPhase(ctx, opdb.AdvanceUpgradeJournalPhaseParams{
			Phase: string(j.Phase), EffectIssued: j.EffectIssued, Evidence: j.Evidence,
			RecoveryEligibility: string(j.RecoveryEligibility),
			UpdatedAt:           jsonx.FormatTime(j.UpdatedAt), ID: j.ID,
		})
		return uerr
	})
	if err != nil {
		return j, err
	}
	if n != 1 {
		return j, errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("upgrade journal phase advance affected %d rows, want 1; the journal moved concurrently", n),
			"journalId", j.ID)
	}
	return j, nil
}

// appendEffect 把同一相位内已完成的效果词追加进 effect_issued(有界:
// 只有同相位步骤累积,跨相位推进时重置,单相位的词表在 64 字预算内)。
// 重入时按成员判定跳过已证效果——不重放(SH-19)。
func appendEffect(list, effect string) string {
	if hasEffect(list, effect) {
		return list
	}
	if list == "" {
		return effect
	}
	return list + "," + effect
}

// hasEffect 报告效果词是否已在册(单步相位直接等值,多步相位按逗号切分)。
func hasEffect(list, effect string) bool {
	for _, item := range strings.Split(list, ",") {
		if item == effect {
			return true
		}
	}
	return false
}

// legFailureReason 从腿错误提炼一行失败证据(秘密不入证据/审计:腿错误
// 只带 typed 码与无秘密 details)。
func legFailureReason(err error) string {
	if err == nil {
		return ""
	}
	return "effect leg failed: " + err.Error()
}

func (t *UpgradeTransaction) settle(ctx context.Context, j UpgradeJournal, outcome UpgradeOutcome, evidence string) (UpgradeJournal, error) {
	if j.Settled() {
		return j, errs.E(errs.CodeVersionConflict, "journal is already settled", "journalId", j.ID)
	}
	// 相位只记最后完成的相位:成功才写 settled;failed/parked 停在原处
	// ——恢复裁决(AdjudicateRecovery)与续跑门都按相位读停机世界的事实,
	// 把 failed 行的相位抹成 settled 会烧掉那个事实。
	if outcome == OutcomeSucceeded {
		j.Phase = PhaseSettled
	}
	j.SettledOutcome = outcome
	j.Evidence = joinEvidence(j.Evidence, evidence)
	j.UpdatedAt = t.now()
	return t.persistSettle(ctx, j)
}

func (t *UpgradeTransaction) persistRecovery(ctx context.Context, j UpgradeJournal) (UpgradeJournal, error) {
	j.UpdatedAt = t.now()
	return t.persistSettle(ctx, j)
}

func (t *UpgradeTransaction) persistSettle(ctx context.Context, j UpgradeJournal) (UpgradeJournal, error) {
	var n int64
	err := t.db.Mutate(ctx, func(tx *sql.Tx) error {
		var uerr error
		// recovery_eligibility 随终态一并落库(naslo-txjm7):journal 行是
		// 恢复资格的持久真相——此前该列只在 advance 时写,失败/回退/
		// 崩溃恢复结算后行读回的是旧词。
		n, uerr = opdb.New(tx).SettleUpgradeJournal(ctx, opdb.SettleUpgradeJournalParams{
			Phase: string(j.Phase), Evidence: j.Evidence, SettledOutcome: string(j.SettledOutcome),
			RecoveryEligibility: string(j.RecoveryEligibility),
			UpdatedAt:           jsonx.FormatTime(j.UpdatedAt), ID: j.ID,
		})
		return uerr
	})
	if err != nil {
		return j, err
	}
	if n != 1 {
		return j, errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("upgrade journal settle affected %d rows, want 1; the journal moved concurrently", n),
			"journalId", j.ID)
	}
	return j, nil
}

// observe 是只读观察腿的包装(nil 腿 = 观察面缺席,typed 拒绝——没有
// 观察就没有恢复裁决,fail-closed)。
func (t *UpgradeTransaction) observe(ctx context.Context) (UpgradeObservation, error) {
	if t.legs.Observe == nil {
		return UpgradeObservation{}, errs.E(errs.CodeDependencyBlocked,
			"upgrade: no observation leg is wired; the world cannot be observed", "appUid", t.appUID)
	}
	return t.legs.Observe(ctx)
}

func journalFromRow(row opdb.AppUpgradeJournal) (UpgradeJournal, error) {
	j := UpgradeJournal{
		ID:                  row.ID,
		AppUID:              row.AppUid,
		Phase:               UpgradePhase(row.Phase),
		EffectIssued:        row.EffectIssued,
		Evidence:            row.Evidence,
		RecoveryEligibility: RecoveryEligibility(row.RecoveryEligibility),
		SettledOutcome:      UpgradeOutcome(row.SettledOutcome),
		FromGeneration:      row.FromGeneration,
		ToGeneration:        row.ToGeneration,
	}
	var err error
	if j.CreatedAt, err = jsonx.ParseTime(row.CreatedAt); err != nil {
		return UpgradeJournal{}, err
	}
	if j.UpdatedAt, err = jsonx.ParseTime(row.UpdatedAt); err != nil {
		return UpgradeJournal{}, err
	}
	return j, nil
}

// joinEvidence 追加证据行(有界;journal 是事实链,不是日志)。
func joinEvidence(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + " | " + b
}
