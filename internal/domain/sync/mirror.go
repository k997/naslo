package sync

// mirror.go — 单向镜像两模式(naslo-dpt.6,docs/architecture.md §8.2:
// 「单向任务区分『仅更新』与『镜像含删除』。第一次运行先预览差异,含删除
// 需要明确授权;已授权自动任务每轮仍冻结本轮范围并重验,不要求用户逐文件
// 审批」)。
//
// 与 rd6.1 引擎(KEEP/UPDATE/CONFLICT 冲突面)的互补判定(票 naslo-dpt.6
// 验收 4):镜像模式不走冲突面——单向无冲突语义,源是唯一权威,目的端向
// 源收敛;「保留双方并记录冲突」的双向保护由**差异预览替代**(授权决策
// 面向将发生的 CREATE/UPDATE/DELETE 全集,而不是逐冲突决议)。因此镜像
// 计划器结构性不产生 CONFLICT 动作、不写 sync_conflicts 行;传输期竞态
// (目的端在扫描与写/删之间被并发改动)按 §8.2「源或目标在传输期间变化
// 则保留双方并报告冲突」处置为**跳过+如实入账**(coverage 失败投影),
// 绝不覆盖、绝不反写,下一轮从新鲜扫描重新判定。
//
// 两个模式只差删除传播:
//   - MIRROR_UPDATE(仅更新):目的端独有对象一律 KEPT_REMOTE,永不删
//     (DELETE 候选集恒空);
//   - MIRROR_MIRROR(镜像含删除):目的端独有对象是删除候选,但执行被
//     两道门把守——
//     1. 作业级显式授权(AuthorizeMirrorDeletion 落 sync_jobs.
//        delete_authorized_at,v035 列;授权是显式动作,不是模式词的
//        隐含默认;未授权轮次候选按 KEEP_REMOTE 处置保留并计入
//        DeletionsPendingAuthorization,预览面如实标注「已授权才删」);
//     2. 逐轮冻结基线重验(下条)。
//
// 每轮冻结基线重验(票 naslo-dpt.6 验收 3):一轮 run 的完整扫描就是本轮
// 冻结范围;每个删除候选在执行前逐项重验冻结事实——目的端仍在计划钉扎的
// 版本上、源端仍缺失该路径(探针读,姿势同 resolve.go verifySelectionPins
// 的源缺失钉)。任一事实漂移 = 该项跳过 + 如实入账(DeletionsSkipped +
// 失败投影 DELETE_* 原因词),绝不盲删——三态纪律:跳过不是成功也不是
// 失败执行,是「冻结前提不再成立」的诚实第三态(Nexora 教训 6:区分
// 确定性前提失效与可自愈瞬态,漂移项交下一轮重新观察,永不盲重试)。
// 计划期已可判定的漂移(可信基线在但扫描版本离开它——「一侧删除,另一
// 侧已修改」)在计划期就保留+延后计数(DeletionsDeferred,与龄窗延后
// 同一词族),不进执行面;它不计失败,否则 run 恒 PARTIAL、头不刷新,
// 下一轮龄窗会把全部删除候选连坐延后(naslo-0jac8①)。
//
// 删除候选资格与 §8.2 的基线停用门:「端点身份重建、完整扫描失败或基线
// 丢失时停止删除传播」由 run 的既有头判定(身份漂移/过滤代次/头无效 →
// HISTORY_UNKNOWN,枚举根本不发生)与完整扫描要求(不完整 = BLOCKED)
// 承担;走到镜像计划器的轮次,头要么 VALID 要么不存在(首轮)。无基线行
// 的目的端独有对象(首轮存量/外部新增)是合法候选,钉扎取本轮扫描版本
// ——首轮镜像 establishment 的删除面正是「第一次运行先预览差异,含删除
// 需要明确授权」所授权的集合。

import (
	"context"
	"database/sql"
	"errors"
	"sort"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// BaselineState 是预览面的基线投影词(预览是只读信息面,不重复 run 的
// 头 fail-closed 判定,只如实呈现「下轮 run 将站在什么基线上」)。
const (
	// BaselineNone:从未记录基线头(首轮)。
	BaselineNone = "NONE"
)

// MaxPreviewItems 是差异预览的有界投影上限(计数永不截断,MaxReportedItemFailures
// 同纪律;投影是给授权决策看的样本与形状,不是全量回放面)。
const MaxPreviewItems = 100

// SyncPreviewItem 是差异预览里的一条投影:将发生 CREATE/UPDATE/DELETE
// 的路径。KEEP/KEPT_REMOTE 只进计数(镜像轮的常态,逐项无授权价值)。
type SyncPreviewItem struct {
	PathKey string `json:"pathKey"`
	Action  string `json:"action"`
	// RequiresAuthorization:DELETE 专属——作业未授权时为 true,预览里
	// 如实标注「已授权才删」(§8.2;票 naslo-dpt.6 验收 2)。授权后该词
	// 消失,同一集合变成将要执行的删除。
	RequiresAuthorization bool `json:"requiresAuthorization,omitempty"`
}

// SyncPreview 是一轮镜像差异的只读投影(「将要 UPDATE/CREATE/DELETE 的
// 差异清单」)。它不做任何写、不建 run 行、不占 worker slot;扫描失败与
// 不完整扫描 typed 拒绝——残缺的差异清单绝不能挣授权,也不能误导授权
// (§8.2:不完整枚举暂停该轮)。
type SyncPreview struct {
	JobUID string `json:"jobUid"`
	Mode   string `json:"mode"`
	// DeleteAuthorized 是作业级授权事实(v035 列;预览、run 与授权面共
	// 用同一事实源,呈现永不与执行判据漂移)。
	DeleteAuthorized bool `json:"deleteAuthorized"`
	// BaselineState 是下轮 run 将站的基线:BaselineNone(首轮)/
	// HeadValid / HeadHistoryUnknown。HISTORY_UNKNOWN 时下轮 run 会先
	// fail-closed 要求重新确认基线(Rebaseline 唯一回路)——预览照常
	// 呈现差异,但如实携带这个事实。
	BaselineState string `json:"baselineState"`
	Complete      bool   `json:"complete"`
	SourceItems   int    `json:"sourceItems"`
	DestItems     int    `json:"destItems"`
	Creates       int    `json:"creates"`
	Updates       int    `json:"updates"`
	Keeps         int    `json:"keeps"`
	// KeptRemote 是本轮将保留的目的端独有对象数(含计划期已判漂移的
	// 删除延后项——它们同样保留;延后集合的计数在 run coverage 的
	// DeletionsDeferred,预览是计数面)。
	KeptRemote int `json:"keptRemote"`
	// Deletions 是镜像mandate下将执行的删除数(MIRROR_MIRROR 专属;
	// MIRROR_UPDATE 恒 0)。
	Deletions int `json:"deletions"`
	// Items 是有界投影(DeleteBaselineDrift 等计划期延后项不投影——它们
	// 保留原状,无授权价值;计数在 run coverage 的 DeletionsDeferred)。
	// ItemsTruncated
	// =true 且 Deletions>0 时,删除授权确认必须显式回传本计数(计数回执,
	// api 面 authorize-deletion 的 deletionsExpected 字段,服务端与本投影
	// 核对;呈现面只有样本,回执钉住决策证据的量级,naslo-kwppx)。
	Items          []SyncPreviewItem `json:"items"`
	ItemsTruncated bool              `json:"itemsTruncated,omitempty"`
}

// MirrorDeletionAuthorization 是一次显式授权的结果。AlreadyAuthorized
// =true 是幂等重放(单调事实:已授权的作业重复授权接回原授权戳,绝不
// 二次改写——重复不扩影响)。
type MirrorDeletionAuthorization struct {
	JobUID            string
	AuthorizedAt      string
	AlreadyAuthorized bool
}

// ---------------------------------------------------------------------------
// 计划(镜像矩阵)
// ---------------------------------------------------------------------------

// planMirror 按 §8.2 单向段计划一轮镜像 pass(deletionPropagation=false
// = 仅更新语义,或未授权的 MIRROR_MIRROR 轮次:候选按 KEEP_REMOTE 处置;
// true = 已授权的镜像轮次:候选进 DELETE 执行面)。预览面以 true 投影
// mandate(授权状态由预览投影标注,不改变差异清单本身)。
// deletionContinuity = 头在 historyMaxAge 内可证「连续观察到当下」
// (false 含无头/记录时刻不可证):删除传播的龄窗门槛——超龄轮的删除
// 候选保留+入账(ReasonDeleteHistoryStale),内容变化照常裁决,本轮
// 成功刷新头,下一轮连续性自愈后删除恢复资格(naslo-pah④)。
//
// 与引擎 plan(legacy 冲突面矩阵)刻意分形:这里没有 CONFLICT 分支
// (互补判定见文件头),UPDATE 的围栏钉扫描观察到的目的端版本——镜像按
// 当前观察覆盖目的端漂移(预览已呈现),围栏只拒绝传输窗口内的并发改动。
func (e *Engine) planMirror(job JobRow, srcScan, dstScan TreeScan, baseline map[string]ItemRow,
	srcID, dstID EndpointIdentity, deletionPropagation, deletionContinuity bool,
) ([]plannedItem, RunCoverage) {
	srcIndex := map[string]FileEntry{}
	for _, entry := range srcScan.Entries {
		srcIndex[entry.Rel] = entry
	}
	dstIndex := map[string]FileEntry{}
	for _, entry := range dstScan.Entries {
		dstIndex[entry.Rel] = entry
	}

	var plan []plannedItem
	coverage := RunCoverage{
		SourceItems:        len(srcScan.Entries),
		DestItems:          len(dstScan.Entries),
		Complete:           true,
		DeletionsPlanned:   0,
		DeletionsExecuted:  0,
		DeletionBudgetLeft: DeletionBudget,
	}

	for rel, srcEntry := range srcIndex {
		if !filterMatch(job.Source.Filters, rel) {
			continue // 比较范围之外:不产生任何判定
		}
		item := plannedItem{
			Rel:        rel,
			PathKey:    PathKey(job.Source, rel),
			SrcVersion: srcEntry.Version,
			SrcDigest:  srcEntry.Digest,
			SrcSize:    srcEntry.Size,
		}
		dstEntry, inDst := dstIndex[rel]
		base, hasBase := baseline[item.PathKey]
		if inDst {
			item.DestVersion = dstEntry.Version
			item.DestDigest = dstEntry.Digest
			item.DestSize = dstEntry.Size
		}
		item.BaselineExists = hasBase
		if hasBase {
			item.BaseState = base.State
		}

		switch {
		case !inDst:
			// 源存在,目的端可证缺失(完整扫描):原子 no-replace 创建。
			item.Action = ActionCreate
		case hasBase && baselineTrustworthy(base, srcID, dstID) &&
			base.SourceVersion == srcEntry.Version && base.DestinationVersion == dstEntry.Version:
			// 双方都等于上次可信传输:保持。
			item.Action = ActionKeep
		case hasBase && baselineTrustworthy(base, srcID, dstID) &&
			base.SourceVersion != srcEntry.Version && base.DestinationVersion != dstEntry.Version &&
			srcEntry.Digest != "" && srcEntry.Digest == dstEntry.Digest:
			// §8.2 行3 的镜像同款:双方独立离开基线但内容摘要相等——无
			// 传输,apply 阶段双侧重验通过后基线刷新(摘要缺席推不出证明,
			// 落 default 镜像覆盖,fail closed 边界与 legacy 一致)。
			item.Action = ActionKeep
			item.RefreshBaseline = true
		default:
			// 镜像mandate:源是权威,目的端向源收敛(目的端独立漂移不是
			// 冲突——差异预览已呈现该覆盖;单向无冲突语义,票 naslo-dpt.6
			// 验收 4)。围栏钉扫描版本:只拒绝传输窗口内的并发改动
			// (§8.2:传输期间变化则保留双方并报告冲突——镜像的报告面是
			// coverage 失败投影,不是冲突行)。
			item.Action = ActionUpdate
			item.ExpectedDestV = dstEntry.Version
		}
		plan = append(plan, item)
	}

	// 目的端独有对象:两模式的分岔点(仅更新 vs 镜像含删除)。
	for rel, dstEntry := range dstIndex {
		if _, inSrc := srcIndex[rel]; inSrc {
			continue
		}
		if !filterMatch(job.Source.Filters, rel) {
			continue
		}
		pathKey := PathKey(job.Source, rel)
		base, hasBase := baseline[pathKey]
		trusted := hasBase && baselineTrustworthy(base, srcID, dstID)
		if !deletionPropagation {
			// 仅更新语义(或未授权的镜像轮次):保留,永不删。未授权
			// MIRROR_MIRROR 如实计入「已授权才删」的候选数。
			if job.Mode == ModeMirrorMirror && (!trusted || dstEntry.Version == base.DestinationVersion) {
				coverage.DeletionsPendingAuthorization++
			}
			plan = append(plan, plannedItem{
				Rel: rel, PathKey: pathKey, Action: ActionKeptRemote,
				DestVersion: dstEntry.Version, DestDigest: dstEntry.Digest,
				BaselineExists: hasBase,
				BaseState:      base.State, // 零值行(!hasBase)即空词,不冒充事实
			})
			continue
		}
		// 龄窗门槛(naslo-pah④,ports.go historyMaxAge 承诺的兑现):删除
		// 传播要求已建立的头证明「两棵树被连续观察到现在」——超龄(或
		// 记录时刻不可证)时删除候选一律保留,绝不执行。内容变化照常裁决
		// (2026-10-05 裁决:超龄不作废基线内容事实),延后计入
		// DeletionsDeferred 而非 Failures:本轮成功即刷新头,下一轮自愈;
		// 计失败落 PARTIAL 会让头永不刷新,「源有删除挂起」的超龄任务
		// 死锁在延后上。不走 blockRun,同理。
		if !deletionContinuity {
			coverage.DeletionsDeferred++
			plan = append(plan, plannedItem{
				Rel: rel, PathKey: pathKey, Action: ActionKeptRemote,
				DestVersion: dstEntry.Version, DestDigest: dstEntry.Digest,
				BaselineExists: hasBase,
				BaseState:      base.State, // 零值行(!hasBase)即空词,不冒充事实
			})
			continue
		}
		// 已授权镜像轮次:候选资格 = 目的端仍在可信基线上(漂移=「一侧
		// 删除,另一侧已修改」的保护面,计划期跳过+入账,不盲删),或
		// 从未基线化/基线行不可信(首轮存量/外部新增/上轮失败遗留——钉扎
		// 取本轮扫描版本,执行前仍逐项重验)。
		if !trusted || dstEntry.Version == base.DestinationVersion {
			plan = append(plan, plannedItem{
				Rel: rel, PathKey: pathKey, Action: ActionDelete,
				DestVersion: dstEntry.Version, DestDigest: dstEntry.Digest,
				BaselineExists: hasBase,
				BaseState:      base.State,
			})
			coverage.DeletionsPlanned++
			continue
		}
		// 计划期基线漂移:跳过+如实入账(不盲删;下一轮从新鲜扫描重新
		// 判定)。该候选从未进入删除执行面,不计入 DeletionsPlanned/
		// DeletionsSkipped(那对计数只关于执行面,守恒:Executed+Skipped
		// == Planned);保留事实由 KeptRemote 与延后计数 DeletionsDeferred
		// 承载。账本行保持不动——它仍是「上次可信传输」的事实。
		//
		// 计失败(naslo-0jac8① 修前形状)会让 run 恒 PARTIAL → 头永不
		// 刷新 → 下一轮龄窗把全部删除候选连坐延后;镜像模式没有冲突面
		// 也没有决议回路,唯一出路只剩 admin Rebaseline。与龄窗延后
		// (DeletionsDeferred 的设计理由,vocab.go)同款:漂移是「本轮
		// 保留、下轮从新鲜事实重判」的策略性延后,不是失败。
		coverage.KeptRemote++
		coverage.DeletionsDeferred++
	}

	// armed 轮次的删除预算 = 冻结的候选集(执行面守恒:Executed+Skipped
	// == Planned;预算不是策略数字,是本轮范围本身)。
	if deletionPropagation {
		coverage.DeletionBudgetLeft = coverage.DeletionsPlanned
	}

	sort.Slice(plan, func(i, j int) bool { return plan[i].PathKey < plan[j].PathKey })
	return plan, coverage
}

// ---------------------------------------------------------------------------
// 删除执行(逐项三段式:重验 → 条件删除 → 基线退场)
// ---------------------------------------------------------------------------

// applyDeleteItem 执行一个 DELETE 计划项。accepted=true 表示删除已执行
// (verify 阶段做缺席复核);跳过(冻结事实漂移/源端复现/端点故障)返回
// accepted=false,候选按保留处置并如实入账——绝不盲删。
func (e *Engine) applyDeleteItem(ctx context.Context, job JobRow, runUID string,
	src, dst EndpointSelector, item plannedItem, coverage *RunCoverage,
) (bool, error) {
	// 第一段:目的端冻结事实重验(§8.2:已授权自动任务每轮仍冻结本轮
	// 范围并重验)。对象必须仍在计划钉扎的版本上。
	observed, err := e.transport.Verify(ctx, dst, item.Rel)
	switch {
	case err == nil && observed.Version == item.DestVersion:
		// 冻结事实成立,继续。
	case err == nil:
		skipDeletion(coverage, item.PathKey, ReasonDeleteBaselineDrift)
		return false, nil
	case errors.Is(err, ErrDestinationMissing):
		// 对象已在扫描与删除之间消失:冻结事实不再成立(它不是「已删除」
		// ——删除没执行,是世界先变了),跳过+入账。
		skipDeletion(coverage, item.PathKey, ReasonDeleteBaselineDrift)
		return false, nil
	default:
		skipDeletion(coverage, item.PathKey, failureReasonOf(err))
		return false, nil
	}

	// 源端缺失重验(存在性探针;姿势同 resolve.go verifySelectionPins 的
	// 源缺失钉):Probe 是轻量存在性原语(naslo-08ceh②)——nil = 源端
	// 重新出现,「源已删除」前提失效,镜像mandate对该对象解除;零数据流
	// (修前此处走 Read:整个源文件先全量下载进读窗再确定性放弃,NX-0471
	// 只保证丢弃不泄漏,挡不住带宽与 scratch 被无谓的全量读灌满)。缺席
	// 证据只认 typed ErrSourceAbsent:其余错误(权限/网络/盘故障/链接
	// 换靶)区分不了缺失与不可读,§8.2 末行「端点失联…不把缺失当删除」
	// ——跳过+如实入账,下一轮重判(2026-10-07 审查 P2-1;修前读错误被
	// 当作缺席,端点中途失联时删除面全数误执行)。
	err = e.transport.Probe(ctx, src, item.Rel)
	switch {
	case err == nil:
		skipDeletion(coverage, item.PathKey, ReasonDeleteSourceReappeared)
		return false, nil
	case errors.Is(err, ErrSourceAbsent):
		// 可证缺席:删除前提成立,继续条件删除。
	default:
		skipDeletion(coverage, item.PathKey, failureReasonOf(err))
		return false, nil
	}

	// 第二段:条件删除(围栏 = 冻结版本;绝不盲删)。漂移/已消失是跳过
	// 不是成功——三态纪律(删除没执行,如实入账交下一轮重新观察)。
	err = e.deleter.DeleteConditional(ctx, dst, item.Rel, item.DestVersion)
	switch {
	case err == nil:
	case errors.Is(err, ErrDestinationChanged), errors.Is(err, ErrDestinationMissing):
		skipDeletion(coverage, item.PathKey, ReasonDeleteBaselineDrift)
		return false, nil
	default:
		skipDeletion(coverage, item.PathKey, failureReasonOf(err))
		return false, nil
	}

	// 第三段:该路径退出 tracked 基线(源与目的端都无对象,无可比较
	// 事实;0 行合法——无基线候选本就没有行)。崩溃窗(删除 durable 而
	// 基线行未退场)无害:路径从双侧扫描消失,下轮计划器看不见它,行是
	// 诚实的「上次可信传输」历史,绝不再产生判定。
	if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
		return deleteBaselineItemTx(tx, job.UID, item.PathKey)
	}); err != nil {
		return false, err
	}
	coverage.DeletionsExecuted++
	return true, nil
}

// skipDeletion 结算一个被跳过的删除候选:候选按保留处置(KeptRemote),
// 跳过计数 + 失败投影(typed 原因词)如实入账。三态:既不是执行成功,
// 也不是普通失败——是「冻结前提不再成立」的诚实第三态,交下一轮重新
// 观察(绝不盲删、绝不盲重试,Nexora 教训 6)。账本行不动:可信基线行
// 仍是「上次可信传输」的事实,跳过不改写它。
func skipDeletion(coverage *RunCoverage, pathKey, reason string) bool {
	coverage.DeletionsSkipped++
	coverage.KeptRemote++
	recordItemFailure(coverage, pathKey, reason)
	return false
}

// ---------------------------------------------------------------------------
// 差异预览(只读面)
// ---------------------------------------------------------------------------

// PreviewSync 投影一轮镜像差异(将要 UPDATE/CREATE/DELETE 的清单)。只读:
// 不建 run 行、不写任何表、不占 worker slot。它是镜像模式的授权呈现面——
// legacy Profile 的呈现面是冲突决议视图,两者互斥(互补判定见文件头)。
func (e *Engine) PreviewSync(ctx context.Context, jobUID string) (SyncPreview, error) {
	if e.transport == nil || e.db == nil {
		return SyncPreview{}, errInternal("no sync transport/database wired; the engine refuses to preview (fail closed)")
	}
	var job JobRow
	if err := e.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		job, err = getJobTx(ctx, q, jobUID)
		return err
	}); err != nil {
		return SyncPreview{}, err
	}
	if job.Mode == "" {
		// 预览是镜像模式的授权呈现面;legacy Profile 的对应呈现是冲突
		// 决议视图(ListConflicts)。单向无冲突语义 ⇔ 镜像无冲突面,同一
		// 判定的两面(票 naslo-dpt.6 验收 4)。
		return SyncPreview{}, errs.E(errs.CodeUnsupported,
			"diff preview is the mirror-mode surface; this job runs the legacy conflict profile",
			"job", jobUID, "mode", job.Mode)
	}

	src := SelectorOf(job.Source)
	dst := SelectorOf(job.Destination)
	srcID, err := e.transport.Identity(ctx, src)
	if err != nil {
		return SyncPreview{}, typedOf(CodeSourceUnstable, "source identity: "+err.Error())
	}
	dstID, err := e.transport.Identity(ctx, dst)
	if err != nil {
		return SyncPreview{}, typedOf(CodeDestinationChanged, "destination identity: "+err.Error())
	}
	srcScan, err := e.transport.Scan(ctx, src)
	if err != nil {
		return SyncPreview{}, typedOf(CodeSourceUnstable, "source scan: "+err.Error())
	}
	dstScan, err := e.transport.Scan(ctx, dst)
	if err != nil {
		return SyncPreview{}, typedOf(CodeDestinationChanged, "destination scan: "+err.Error())
	}
	if !srcScan.Complete || !dstScan.Complete {
		// 残缺的差异清单绝不能挣授权,也不能误导授权(§8.2:不完整枚举
		// 暂停该轮)。
		return SyncPreview{}, typedOf(CodeSourceUnstable,
			"a partial scan cannot produce a diff preview; re-scan before previewing")
	}

	var baseline map[string]ItemRow
	if err := e.db.Read(ctx, func(q sqlite.Querier) error {
		var perr error
		baseline, perr = listItemsTx(ctx, q, job.UID)
		return perr
	}); err != nil {
		return SyncPreview{}, err
	}

	baselineState := BaselineNone
	// 与执行轮同一把龄窗尺(naslo-pah④):无头(首轮)不设限,已建立的
	// 头超龄则预览的删除面如实投影为保留+失败原因,不预演一轮不会发生
	// 的删除。
	deletionContinuity := true
	if head, hasHead, err := e.history.LatestHead(ctx, job.UID); err != nil {
		return SyncPreview{}, err
	} else if hasHead {
		baselineState = head.Validity
		// 与执行轮同一把龄窗尺(naslo-s42sv 单一归属;零值头按保守
		// 方向视为不连续——预览不再把不会执行的删除面投影为将执行)。
		deletionContinuity = deletionContinuityOf(true, head.RecordedAt, nowUTC())
	}

	// mandate 投影:删除候选照常进清单,授权状态由逐项
	// RequiresAuthorization 标注(预览里如实列出「已授权才删」)——授权
	// 与否改变执行面,不改变差异事实本身。MIRROR_UPDATE 的mandate没有
	// 删除面,投影 propagation=false(清单里 DELETE 恒空)。
	propagation := job.Mode == ModeMirrorMirror
	plan, coverage := e.planMirror(job, srcScan, dstScan, baseline, srcID, dstID, propagation, deletionContinuity)

	out := SyncPreview{
		JobUID:           job.UID,
		Mode:             job.Mode,
		DeleteAuthorized: job.DeletionAuthorized(),
		BaselineState:    baselineState,
		Complete:         true,
		SourceItems:      coverage.SourceItems,
		DestItems:        coverage.DestItems,
		KeptRemote:       coverage.KeptRemote,
		Deletions:        coverage.DeletionsPlanned,
		Items:            make([]SyncPreviewItem, 0, len(plan)),
	}
	for _, item := range plan {
		var proj SyncPreviewItem
		switch item.Action {
		case ActionCreate, ActionUpdate, ActionKeep:
			// 计数进对应字段;有界投影按上限收。
			switch item.Action {
			case ActionCreate:
				out.Creates++
			case ActionUpdate:
				out.Updates++
			case ActionKeep:
				out.Keeps++
			}
			proj = SyncPreviewItem{PathKey: item.PathKey, Action: item.Action}
		case ActionDelete:
			// DELETE 条目同受 MaxPreviewItems 约束(常量注释承诺「有界
			// 投影」;大清理轮次的预览响应不得无界膨胀,naslo-dtfh)。
			proj = SyncPreviewItem{
				PathKey: item.PathKey, Action: ActionDelete,
				RequiresAuthorization: !out.DeleteAuthorized,
			}
		default:
			// KEPT_REMOTE 等保留处置只进计数(KeptRemote 已在 coverage),
			// 保留无授权价值,不逐项投影。
			continue
		}
		if len(out.Items) < MaxPreviewItems {
			out.Items = append(out.Items, proj)
			continue
		}
		out.ItemsTruncated = true
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// 删除传播授权(显式动作)
// ---------------------------------------------------------------------------

// AuthorizeMirrorDeletion 落作业级删除传播授权(v035 列;§8.2「含删除
// 需要明确授权」)。授权是显式动作,不是创建 MIRROR_MIRROR 模式词的隐含
// 默认;单调事实,幂等重放(已授权作业重复授权接回原授权戳,绝不二次
// 改写),v1 无撤销(撤销后的下一轮比较自会重新呈现差异)。
//
// 两道准入(能力与词汇先于事实写):
//   - 只有 MIRROR_MIRROR 作业可授权——给其他模式存授权词,是存一个无
//     解释者的词(S2 通道);
//   - 装配的 transport 必须实现 SyncDeleter——给执行不了的mandate发
//     授权是假授权(能力不完整就拒绝,工程纪律 7)。
//
// 不要求「先预览过」:预览是只读面,不落任何状态(票面裁决:差异预览
// 是投影,不是状态轴);授权动作自身即同意事实,预览流程(预览→授权→
// 运行)是产品语义,不是引擎强制序列。呈现面的完整性半边由 API 面承担
// (naslo-kwppx):预览被截断且有计划删除时,授权确认请求必须携带本投影
// 下发的 Deletions 计数回执并在确认时刻与本投影核对——投影无状态,核对
// 事实源即确认时刻的同一路径重新物化(PreviewSync),漂移 typed 拒绝
// 强制重新预览;本域函数不重复该传输面核对,词汇/能力准入语义不变。
func (e *Engine) AuthorizeMirrorDeletion(ctx context.Context, jobUID string, audit ...AuditContext) (MirrorDeletionAuthorization, error) {
	if e.db == nil {
		return MirrorDeletionAuthorization{}, errInternal("no sync database wired; the engine refuses to authorize (fail closed)")
	}
	var observedJob JobRow
	if err := e.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		observedJob, err = getJobTx(ctx, q, jobUID)
		return err
	}); err != nil {
		return MirrorDeletionAuthorization{}, err
	}
	if !deletionMandateOf(observedJob) {
		return MirrorDeletionAuthorization{}, errs.E(errs.CodeUnsupported,
			"deletion propagation authorization applies only to jobs with an enabled deletion-propagation mandate",
			"job", jobUID, "mode", observedJob.Mode, "direction", observedJob.Direction, "deletePolicy", observedJob.DeletePolicy)
	}
	if e.deleter == nil {
		return MirrorDeletionAuthorization{}, errs.E(errs.CodeDependencyBlocked,
			"the wired sync transport cannot execute deletion propagation (SyncDeleter not implemented)", "job", jobUID)
	}
	if observedJob.DeletionAuthorized() {
		return MirrorDeletionAuthorization{JobUID: jobUID,
			AuthorizedAt: jsonx.FormatTime(observedJob.DeleteAuthorizedAt), AlreadyAuthorized: true}, nil
	}
	if e.transport == nil {
		return MirrorDeletionAuthorization{}, errInternal("no sync transport wired; the engine refuses to authorize (fail closed)")
	}
	srcID, err := e.transport.Identity(ctx, SelectorOf(observedJob.Source))
	if err != nil {
		return MirrorDeletionAuthorization{}, typedOf(CodeSourceUnstable, "source identity: "+err.Error())
	}
	dstID, err := e.transport.Identity(ctx, SelectorOf(observedJob.Destination))
	if err != nil {
		return MirrorDeletionAuthorization{}, typedOf(CodeDestinationChanged, "destination identity: "+err.Error())
	}
	if srcID.IdentityDigest == "" || dstID.IdentityDigest == "" {
		return MirrorDeletionAuthorization{}, typedOf(CodeSourceUnstable, "endpoint identity is missing a stable digest")
	}
	caller := syncAuditContext(audit)
	var out MirrorDeletionAuthorization
	err = e.db.Mutate(ctx, func(tx *sql.Tx) error {
		job, err := getJobTx(ctx, tx, jobUID)
		if err != nil {
			return err
		}
		if !deletionMandateOf(job) {
			// mandate 词面判定(naslo-rd6.2 起双向共用同门):MIRROR_MIRROR
			// 模式,或删除策略 MIRROR 的双向作业。给没有删除面的模式/策略
			// 存授权词,是存一个无解释者的词(S2 通道)。
			return errs.E(errs.CodeUnsupported,
				"deletion propagation authorization applies only to jobs with an enabled deletion-propagation mandate",
				"job", jobUID, "mode", job.Mode, "direction", job.Direction, "deletePolicy", job.DeletePolicy)
		}
		if e.deleter == nil {
			return errs.E(errs.CodeDependencyBlocked,
				"the wired sync transport cannot execute deletion propagation (SyncDeleter not implemented)",
				"job", jobUID)
		}
		if job.DeletionAuthorized() {
			out = MirrorDeletionAuthorization{JobUID: jobUID,
				AuthorizedAt:      jsonx.FormatTime(job.DeleteAuthorizedAt),
				AlreadyAuthorized: true}
			return nil
		}
		stamp := nowUTC()
		authorizedAt := jsonx.FormatTime(stamp)
		n, err := opdb.New(tx).AuthorizeSyncJobDeletionCAS(ctx, opdb.AuthorizeSyncJobDeletionCASParams{
			DeleteAuthorizedAt: authorizedAt, UpdatedAt: jsonx.FormatTime(nowUTC()), Uid: jobUID,
		})
		if err != nil {
			return err
		}
		// RowsAffected 两段式:本事务刚读得未授权且单写面串行,n != 1
		// 是行在脚下移动的恒久故障,typed 上抛,绝不当作已授权。
		if err := rowsAffectedOne(n, "sync job deletion authorization", jobUID); err != nil {
			return err
		}
		stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetSyncJob(ctx, jobUID)
		if err != nil {
			return err
		}
		if stored.DeleteAuthorizedAt != authorizedAt {
			return errs.E(errs.CodeInternal, "sync: deletion authorization differs from its transactional readback", "job", jobUID)
		}
		out = MirrorDeletionAuthorization{JobUID: jobUID, AuthorizedAt: stored.DeleteAuthorizedAt}
		return appendSyncAuditTx(ctx, tx, caller, auditActionSyncDeletionAuth, jobUID, auditResultOK,
			map[string]string{
				"phase":           "authorized",
				"mode":            job.Mode,
				"delete_policy":   job.DeletePolicy,
				"source_identity": srcID.IdentityDigest,
				"target_identity": dstID.IdentityDigest,
				"authorized_at":   stored.DeleteAuthorizedAt,
			})
	})
	if err != nil {
		return MirrorDeletionAuthorization{}, err
	}
	return out, nil
}
