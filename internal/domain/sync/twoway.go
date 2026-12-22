package sync

// twoway.go — 双向同步引擎(naslo-rd6.2;docs/architecture.md §8.2 双向
// 真值表七行)。词汇自 rd6.1 的 discard 转正:DirectionTWO_WAY 在准入
// (mvpSpecRefusal)与运行守卫双面放行(旧双面关闭钉测改写为放行钉测,
// 无死词汇),本文件是执行体;run 生命周期(worker slot、单 run 卫兵、
// 身份探测、头有效性、完整枚举、终态与头同事务)与 rd6.1 引擎共享
// (engine.go drive),本文件只拥有双向的计划与方向性执行面。
//
// 七行真值表(§8.2 逐字)与实现对照(逐行钉测见 twoway_test.go):
//
//	| 双方未变                         | 保持(行1 KEEP,零写)                    |
//	| 仅一侧变化,另一侧仍为基线       | 传播变更,写前重验对侧(行2:正向 UPDATE 围栏钉基线目的版本;反向 applyTwoWayReverse 围栏钉基线源版本)     |
//	| 双方变化但内容一致               | 更新基线,无需重复传输(行3 KEEP+RefreshBaseline → applyKeepEqualBaseline 双侧重验后刷新)                 |
//	| 双方变化且内容不同               | 保留双方,记录冲突,不自动覆盖(行4 CONFLICT BOTH_CHANGED_INDEPENDENTLY,零写)                            |
//	| 一侧删除,另一侧未变             | 按已明确启用的删除传播规则执行(行5:默认 KEEP_REMOTE 保留幸存副本;DeleteMIRROR+作业级授权的轮次执行条件删除) |
//	| 一侧删除,另一侧已修改           | 删除/修改冲突,保留修改内容(行6 KEPT_REMOTE + DELETED_VS_MODIFIED,修改内容字节级保留)                    |
//	| 枚举不完整、端点失联或身份不可信 | 暂停该轮,不把缺失当删除(行7:run 前置面既有判定——身份失联/枚举不完整 BLOCKED,身份漂移 HISTORY_UNKNOWN)  |
//
// 双侧基线:sync_items 的逐 item 行本就记录双侧 version token+digest
// (rd6.1 形状原样复用),双向判定是「当前观察 vs 本行」的本地比较;判变
// 依据是内容摘要或后端可靠内容版本(§8.2),mtime/size/inode 不进任何
// 判定。基线行的列语义不随传播方向翻转:source_* 恒指 job.Source 端点、
// destination_* 恒指 job.Destination 端点。
//
// 删除传播语义(§8.2 行5):删除传播必须显式启用——作业删除策略
// DeleteMIRROR(声明 mandate)加作业级授权事实(sync_jobs.
// delete_authorized_at,AuthorizeMirrorDeletion 落账),与镜像同门;
// 声明了 mandate 而未授权的轮次候选一律保留并如实计数
// (DeletionsPendingAuthorization)。已启用轮次沿用镜像的执行纪律:
// 逐项冻结重验(删除目标仍钉在扫描版本上、删除侧仍缺失,任一漂移=跳过
// +如实入账,绝不盲删——三态纪律,工程教训 6)与龄窗门槛(naslo-pah④:
// 头超龄的候选延后 DeletionsDeferred,本轮成功刷新头后下一轮自愈)。
// 删除方向对称:任一侧的删除都向另一侧传播,删除目标恒是幸存副本所在侧。
//
// 行7 暂停条件由 run 前置面承担(engine.go 既有判定,双向轮次原样适用):
// 端点失联在身份探测处 BLOCKED(枚举根本不发生);不完整枚举 BLOCKED
// (PARTIAL_SCAN,绝不是 keep/删除判断的依据);端点身份重建/过滤代次
// 变化/头失效 HISTORY_UNKNOWN(停止删除传播,要求重新确认基线,显式
// Rebaseline 是唯一回路)。
//
// 无可信基线的形状(首次运行/新增路径):双向没有模式级权威侧,基线是
// 判定的唯一权威;但「新增内容」的传播是加法(no-replace 创建,绝不
// 覆盖任何对象):
//   - 双方在场、无可信基线 → CONFLICT(与 legacy 单向同一 fail-closed
//     形状:首见同名目标/基线丢失绝不自动覆盖,决议面显式裁决);
//   - 单侧在场、无可信基线 → 从在场侧向缺席侧 no-replace 传播:缺席在
//     无基线下不是删除证据(§8.2 行7 纪律「不把缺失当删除」),加法传播
//     是唯一非破坏解释;真删除的传播必须站在可信基线与显式授权上。
//
// 传输面:原样复用 SyncTransport/SyncDeleter 端口(ports.go),引擎不碰
// transport 实现;围栏写(no-replace/条件替换)与围栏删除是两个方向的
// 传播与删除的唯一写通道——「写前重验对侧」由围栏本身承担。

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// 方向性 item 的写/删目标侧(plannedItem.WriteSide)。"" = legacy/镜像
// item:写面与删除目标恒为 job.Destination;双向 item 显式标侧——行2 的
// 反向传播与行5 的双向删除把源端作为合法写/删目标。
const (
	SideSource      = "SOURCE"
	SideDestination = "DESTINATION"
)

// deletionMandateOf 报告作业规格是否声明删除传播面(MIRROR_MIRROR 模式,
// 或删除策略为 MIRROR 的双向任务)。声明 ≠ 执行:逐轮执行仍被作业级授权
// 事实(job.DeletionAuthorized)把守,未授权轮次候选按 KEEP_REMOTE 处置。
func deletionMandateOf(job JobRow) bool {
	return job.Mode == ModeMirrorMirror ||
		(job.Direction == DirectionTWO_WAY && job.DeletePolicy == DeleteMIRROR)
}

// planTwoWay 按 §8.2 双向真值表对照双侧基线计划一轮 pass(deletionPropagation
// = mandate 声明且作业级授权成立;deletionContinuity = 头在 historyMaxAge
// 内可证「连续观察到当下」,删除传播的龄窗门槛,naslo-pah④ 同镜像)。
//
// 计划是纯本地比较:双侧完整扫描(不完整在 run 前置面已 BLOCKED)对基线
// 账本,按 pathKey 排序产出确定性 apply 顺序;无基线读远端历史,无
// mtime/size 判定。行7 不在本计划器出现——触发暂停条件的轮次在前置面
// 已经 BLOCKED/HISTORY_UNKNOWN,计划器只见完整可信的双侧枚举。
func (e *Engine) planTwoWay(job JobRow, srcScan, dstScan TreeScan, baseline map[string]ItemRow,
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
	// mandate 声明而授权未落:行5 候选如实计入「已授权才删」(预览/报告
	// 面同一词),处置仍是保留——授权改变执行面,不改变保留事实。
	pendingAuthorization := deletionMandateOf(job) && !deletionPropagation

	// 第一遍:源端在场的路径。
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
		if inDst {
			item.DestVersion = dstEntry.Version
			item.DestDigest = dstEntry.Digest
			item.DestSize = dstEntry.Size
		}
		base, hasBase := baseline[item.PathKey]
		item.BaselineExists = hasBase
		if hasBase {
			item.BaseState = base.State
		}

		switch {
		case !inDst:
			if hasBase && baselineTrustworthy(base, srcID, dstID) {
				// 可信基线在而目的端缺席:目的端删除事件(§8.2 行5/行6)。
				// 绝不是 CREATE——可信基线下的缺席是删除证据,处置走删除
				// 传播语义(planTwoWayDeletionSide;源端已修改是行6,由
				// 本 switch 前置)。
				if srcEntry.Version != base.SourceVersion {
					// 行6:目的端删除、源端已修改 → 保留修改内容。
					item.Action = ActionKeptRemote
					item.Conflict = ConflictDeletedVsModified
				} else {
					// 行5:源端仍在基线上 → 按已明确启用的删除传播规则处置。
					planTwoWayDeletionSide(&item, &coverage,
						deletionPropagation, deletionContinuity, pendingAuthorization)
					if item.Action == ActionDelete {
						// 删除目标 = 幸存的源端副本:围栏钉其扫描版本。
						item.WriteSide = SideSource
						item.DestVersion = srcEntry.Version
						coverage.DeletionsPlanned++
					}
				}
			} else {
				// 无可信基线的单侧在场:加法传播(缺席不是删除证据,
				// no-replace 创建,绝不覆盖;见文件头)。
				item.Action = ActionCreate
			}
		case !hasBase || !baselineTrustworthy(base, srcID, dstID):
			// 双方在场但无可信基线:首见同名目标/基线丢失 → CONFLICT
			// (绝不自动覆盖;原因词随账本事实:无行 HISTORY_MISSING、
			// 在途 ITEM_PREPARED_UNRESOLVED)。
			item.Action = ActionConflict
		default:
			// 可信基线:七行矩阵的行1–行4(行5/行6 的双侧在场形状不可能
			// ——删除事件的缺席侧不进本分支)。
			srcMoved := base.SourceVersion != srcEntry.Version
			dstMoved := base.DestinationVersion != dstEntry.Version
			switch {
			case !srcMoved && !dstMoved:
				// 行1:双方未变 → 保持。
				item.Action = ActionKeep
			case srcMoved && !dstMoved:
				// 行2 正向:源变化、目的端仍为基线 → 传播,围栏钉基线
				// 目的版本(写前重验对侧)。
				item.Action = ActionUpdate
				item.ExpectedDestV = base.DestinationVersion
			case !srcMoved && dstMoved:
				// 行2 反向:目的端变化、源端仍为基线 → 反向传播(写源侧),
				// 围栏钉基线源版本。
				item.Action = ActionUpdate
				item.WriteSide = SideSource
				item.ExpectedSrcV = base.SourceVersion
			case srcEntry.Digest != "" && srcEntry.Digest == dstEntry.Digest:
				// 行3:双方变化但内容一致 → 更新基线,无需重复传输。摘要
				// 缺席时内容一致推不出证明 → 落行4 fail closed(NX-0425
				// 边界不放松)。
				item.Action = ActionKeep
				item.RefreshBaseline = true
			default:
				// 行4:双方变化且内容不同 → 保留双方,记录冲突,不自动
				// 覆盖(零端点写;决议面显式裁决)。
				item.Action = ActionConflict
				item.Conflict = ConflictBothChanged
			}
		}
		plan = append(plan, item)
	}

	// 第二遍:目的端独有(源端缺席)的路径。
	for rel, dstEntry := range dstIndex {
		if _, inSrc := srcIndex[rel]; inSrc {
			continue
		}
		if !filterMatch(job.Source.Filters, rel) {
			continue
		}
		pathKey := PathKey(job.Source, rel)
		base, hasBase := baseline[pathKey]
		item := plannedItem{
			Rel: rel, PathKey: pathKey,
			DestVersion: dstEntry.Version, DestDigest: dstEntry.Digest,
			// DestSize 是写面配额闸的声明量来源(反向 CREATE 的复制源是
			// 目的端;漏带 = 以 0 字节申报绕过闸,naslo-7dqe)。
			DestSize:       dstEntry.Size,
			BaselineExists: hasBase,
		}
		if hasBase {
			item.BaseState = base.State
		}
		if hasBase && baselineTrustworthy(base, srcID, dstID) {
			// 源端删除事件(§8.2 行5/行6),幸存副本在目的端。
			switch {
			case dstEntry.Version != base.DestinationVersion:
				// 行6:删除/修改冲突,保留修改内容。
				item.Action = ActionKeptRemote
				item.Conflict = ConflictDeletedVsModified
			case base.SourceVersion == "" && base.State == ItemKeptRemote:
				// 候选资格门(naslo-yjedj):行5 的删除候选资格要求基线
				// 证明源端曾持有该对象。KeptRemote+空 SourceVersion 行是
				// 决议面的「源端从未持有」保留事实——KEEP_REMOTE 的源缺失
				// 决定、KEEP_BOTH 的 .conflict-* 副本:内容是操作员显式
				// 保留的,删除传播无权把它当删除事件处置(修前:决议把行
				// 刷新为被保留的 DestinationVersion,恰好使行6 保护失效,
				// 决议产物在下一 armed 轮被删)。恒保留,也不计
				// DeletionsPendingAuthorization(这不是等待授权的删除,是
				// 无资格的删除);apply 面按 KeptRemote 计数并把行保持在
				// KeptRemote 态。对照:Rebaseline 接纳的 dst-only 行是
				// Synced 态——那是删除传播「重新武装」的既定回路(row7c),
				// 不在本门内;未授权 row5 的暂留行虽是 KeptRemote 态但
				// 保留原非空 SourceVersion,后续授权照常候选。
				item.Action = ActionKeptRemote
			default:
				// 行5:源端仍在基线上 → 按已明确启用的删除传播规则处置。
				planTwoWayDeletionSide(&item, &coverage,
					deletionPropagation, deletionContinuity, pendingAuthorization)
				if item.Action == ActionDelete {
					// 删除目标 = 幸存的目的端副本(围栏钉其扫描版本)。
					item.WriteSide = SideDestination
					coverage.DeletionsPlanned++
				}
			}
		} else {
			// 无可信基线的目的端独有对象:加法反向传播(no-replace 创建
			// 到源端;缺席不是删除证据,见文件头)。
			item.Action = ActionCreate
			item.WriteSide = SideSource
		}
		plan = append(plan, item)
	}

	// armed 轮次的删除预算 = 冻结的候选集(执行面守恒:Executed+Skipped
	// == Planned;与镜像同一不变量)。
	if deletionPropagation {
		coverage.DeletionBudgetLeft = coverage.DeletionsPlanned
	}

	sort.Slice(plan, func(i, j int) bool { return plan[i].PathKey < plan[j].PathKey })
	return plan, coverage
}

// planTwoWayDeletionSide 结算行5 的处置分岔(幸存副本仍在基线版本上的
// 删除事件;「幸存侧已修改」的行6 形状由调用方前置排除):未启用/未授权
// → 保留(候选如实计数);龄窗门槛未过 → 延后保留(DeletionsDeferred,
// 本轮成功刷新头,下一轮自愈);已启用 → 条件删除候选(执行面的逐项
// 冻结重验在 applyDeleteItem)。
func planTwoWayDeletionSide(item *plannedItem, coverage *RunCoverage,
	deletionPropagation, deletionContinuity, pendingAuthorization bool,
) {
	switch {
	case !deletionPropagation:
		item.Action = ActionKeptRemote
		if pendingAuthorization {
			coverage.DeletionsPendingAuthorization++
		}
	case !deletionContinuity:
		// 龄窗门槛(naslo-pah④):超龄头无法证明两棵树被连续观察到当下,
		// 删除候选一律延后保留——策略性延后不是失败(计失败落 PARTIAL 会让
		// 头永不刷新,删除挂起死锁;镜像同款裁决)。
		item.Action = ActionKeptRemote
		coverage.DeletionsDeferred++
	default:
		item.Action = ActionDelete
	}
}

// applyTwoWayReverse 执行反向传播 item(行2 反向 UPDATE 与单侧在场的反向
// CREATE;WriteSide=SideSource):复制源是目的端,写面是源端。三段式与
// 正向同构(engine.go applyItem):复制源读窗口成功后 ITEM_PREPARED 意图
// 先行(naslo-0qsbp)→ 围栏 durable 写 → 基线提交;崩溃窗口下意图行不可信
// (baselineTrustworthy 拒绝 ITEM_PREPARED),下一轮 fail-closed CONFLICT
// 交显式决议,绝不自动重写。
//
// 围栏语义(行2「写前重验对侧」):UPDATE 的围栏钉基线源版本——源端在
// 扫描与写之间被并发改动时 ErrDestinationChanged,settleRacedItem 保留
// 双方并报告冲突,绝不覆盖;CREATE 的 no-replace 被占用同理。
func (e *Engine) applyTwoWayReverse(ctx context.Context, job JobRow, runUID string,
	src, dst EndpointSelector, srcID, dstID EndpointIdentity,
	item plannedItem, coverage *RunCoverage,
) (accepted bool, copiedDigest string, err error) {
	// 复制源读窗口先行(naslo-0qsbp,与正向同款):读目的端(方向翻转)
	// 的失败发生在一切账本与端点效果之前——世界零变化,旧基线仍真,任何
	// Read 失败都不是对行的内容证据(im2w 同款分类:读不到证据 ≠ 证据
	// 不存在)——行保持原状态,仅计 run 级失败(终态 PARTIAL),下一轮
	// 重新观察。窗口纪律与正向同一 abandon 协议(NX-0471);意图行后置到
	// 读窗口成功之后(它把目的端观察预写进账本,纯读失败不得留在途意图)。
	window, err := e.transport.Read(ctx, dst, item.Rel)
	if err != nil {
		recordItemFailure(coverage, item.PathKey, failureReasonOf(err))
		return false, "", nil
	}
	defer abandonWindow(window)

	// 第一段:意图行先行(双向行记录双侧事实——目的端当前观察与必须复制
	// 的内容摘要;源端版本留待写后提交,绝不预写未发生的版本;naslo-0qsbp:
	// 读窗口成功之后落账,理由同正向)。
	if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
		return upsertTwoWayPreparedTx(tx, job.UID, item.PathKey, e.newID("syncact-"),
			srcID.IdentityDigest, dstID.IdentityDigest, item.DestVersion,
			item.DestDigest, nowUTC())
	}); err != nil {
		return false, "", err
	}
	// 稳定窗口重验:复制源(目的端)在扫描与复制之间不得移动。枚举期产
	// 不出摘要的 transport 按契约留空(ports.go:身份 pin + Read 自身的
	// 稳定性证明承担连续性;NX-0425 已登记边界同正向)。
	if (item.DestDigest != "" && window.Digest != item.DestDigest) ||
		(window.Version != "" && item.DestVersion != "" && window.Version != item.DestVersion) {
		recordItemFailure(coverage, item.PathKey, string(CodeSourceUnstable))
		return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
			return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
		})
	}

	// 第二段:durable 写到源端(no-replace / 条件替换带基线源版本围栏)。
	var write DestWriteResult
	switch item.Action {
	case ActionCreate:
		write, err = e.transport.WriteNoReplace(ctx, src, item.Rel, window)
		if errors.Is(err, ErrDestinationOccupied) {
			// 目的地在扫描与写之间出现(源端并发新增):绝不替换(§8.2:
			// 源或目标在传输期间变化则保留双方并报告冲突)。
			return false, "", e.settleRacedItem(ctx, job, runUID, item, coverage)
		}
	case ActionUpdate:
		write, err = e.transport.WriteConditionalReplace(ctx, src, item.Rel, item.ExpectedSrcV, window)
		if errors.Is(err, ErrDestinationChanged) {
			// 围栏输给并发源端写:绝不覆盖(同一行)。
			return false, "", e.settleRacedItem(ctx, job, runUID, item, coverage)
		}
	default:
		return false, "", errInternal("unexpected two-way reverse action " + item.Action)
	}
	if err != nil {
		recordItemFailure(coverage, item.PathKey, failureReasonOf(err))
		return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
			return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
		})
	}
	// 持久写必须产出钉扎窗口的字节(与正向同一 digest 收口)。
	if write.Digest != window.Digest {
		recordItemFailure(coverage, item.PathKey, ReasonDigestMismatch)
		return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
			return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
		})
	}

	// 第三段:基线提交(列语义不翻转:source_version 记写后的源端事实,
	// destination_version 保持目的端已证观察;LastTransferredHash 是本轮
	// 实际传输内容的摘要——来自目的端窗口)。
	if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
		return commitTwoWayItemTx(tx, job.UID, item.PathKey, write.Version,
			item.DestVersion, window.Digest, runUID, nowUTC())
	}); err != nil {
		return false, "", err
	}
	if item.Action == ActionCreate {
		coverage.Created++
	} else {
		coverage.Updated++
	}
	return true, window.Digest, nil
}

// ---------------------------------------------------------------------------
// 双向账本助手(twoway 拥有;store.go 不动——先例:resolve.go 自带决议
// 面助手)。写纪律与 store.go 相同:RowsAffected 两段式,err 先上抛。
// ---------------------------------------------------------------------------

// upsertTwoWayPreparedTx 在反向传播之前记录 ITEM_PREPARED 意图行(三段式
// 第一段)。与正向意图行(upsertItemPreparedTx)的差别:双向行同时记录
// 目的端已证观察(destination_version)——反向写只改源端,目的端事实在
// 意图时刻就是终值;source_version 留空待写后提交,绝不预写未发生的版本。
func upsertTwoWayPreparedTx(tx *sql.Tx, jobUID, pathKey, actionID,
	srcIdentity, dstIdentity, dstVersion, wantHash string, now time.Time,
) error {
	return opdb.New(tx).UpsertPreparedTwoWaySyncItem(context.Background(), opdb.UpsertPreparedTwoWaySyncItemParams{
		JobUid: jobUID, PathKey: pathKey, SourceIdentity: srcIdentity,
		DestinationIdentity: dstIdentity, DestinationVersion: dstVersion,
		LastTransferredHash: wantHash, ItemActionID: actionID,
		State: ItemPrepared, UpdatedAt: jsonx.FormatTime(now),
	})
}

// commitTwoWayItemTx 把一个已准备的双向 item 推进到 SYNCED(三段式第三段):
// source_version 是写后源端事实,destination_version 保持目的端已证观察。
// WHERE 不钉状态——意图行是本 run 自己刚写的,行消失是恒久故障不是竞态
// (RowsAffected 两段式上报,commitItemTx 同纪律)。
func commitTwoWayItemTx(tx *sql.Tx, jobUID, pathKey, srcVersion, dstVersion,
	transferredHash, runUID string, now time.Time,
) error {
	updatedAt := jsonx.FormatTime(now)
	n, err := opdb.New(tx).CommitTwoWaySyncItem(context.Background(), opdb.CommitTwoWaySyncItemParams{
		SourceVersion: srcVersion, DestinationVersion: dstVersion,
		LastTransferredHash: transferredHash, LastSuccessRun: runUID,
		State: ItemSynced, UpdatedAt: updatedAt, JobUid: jobUID, PathKey: pathKey,
	})
	if err != nil {
		return err
	}
	if err := rowsAffectedOne(n, "prepared two-way item", pathKey); err != nil {
		return err
	}
	stored, err := opdb.New(tx).GetSyncItem(context.Background(), opdb.GetSyncItemParams{JobUid: jobUID, PathKey: pathKey})
	if err != nil {
		return err
	}
	if stored.SourceVersion != srcVersion || stored.DestinationVersion != dstVersion ||
		stored.LastTransferredHash != transferredHash || stored.LastSuccessRun != runUID ||
		stored.State != ItemSynced || stored.UpdatedAt != updatedAt {
		return errs.E(errs.CodeInternal, "sync: committed two-way item differs from its transactional readback", "job", jobUID, "path", pathKey)
	}
	return nil
}
