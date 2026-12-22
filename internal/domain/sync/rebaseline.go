package sync

// Rebaseline——显式重新确认基线(§8.2:端点身份重建、完整扫描失败或基线
// 丢失时停止删除传播,要求重新确认基线)。它是 HISTORY_UNKNOWN 之后唯一
// 的回路:把两侧端点的当前对象接纳为新基线(绝不从扫描推断删除),旧头
// 标记不可用、新头落库。绝不经 transport 写用户数据。
//
// 接纳语义(旧仓 commands.go Rebaseline 的语义核心,实现重写):
//   - 摘要来自验证过的重读(每个被接纳文件一个稳定窗口,流式 digest,
//     NX-0507③:定长 chunk 流过 sha256,绝不整驻内存),绝不只信扫描摘要;
//   - 读不出的目的端对象不接纳;聚合语义(naslo-m9amb 裁决):任一在范围
//     内目的端对象的验证过重读失败 = 本次观察不完整,整个重确认 typed
//     拒绝(DEPENDENCY_BLOCKED,世界保持调用前形状)——绝不以部分接纳集
//     落 VALID 头,那会把「读不到」伪装成「已确认」并摧毁被证明过的旧行;
//     零在范围对象(远端真空或过滤全排除)是被证明的空集,空基线头合法;
//   - 源端 Verify digest 与已接纳内容相等才 pin 源 version token
//     (NX-0507②:否则重接纳后首轮会把未变源判为移动,触发全量条件
//     重拷——恢复路径的首要目标是无害+不重复工作);
//   - 基线替换(DELETE 全表 + 逐行 INSERT)与头落库在同一事务:基线
//     替换不可分裂。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"

	"naslo/internal/jsonx"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// RebaselineResult 是一次显式重接纳的结果。
type RebaselineResult struct {
	JobUID string
	// Head 是新落库的 VALID 基线头;SupersededHead 是被标记不可用的旧头。
	Head           string
	SupersededHead string
	// Accepted 是实际接纳(重读验摘要通过)的对象数。接纳完整性(naslo-
	// m9amb):任一在范围内对象重读证明失败时整个重确认 typed 拒绝、不落
	// 头——成功返回即 Accepted == 在范围对象数,不存在部分接纳头。
	Accepted int
	Coverage RunCoverage
	// Divergent(naslo-pyhq4)是「源在场但 digest≠接纳的目的端内容」的
	// 对象数,DivergentSample 是其有界样本(诊断面,不是拒绝面)。这些行
	// 的 sourceVersion 不 pin:下一轮 run 的 fenced 条件刷新会以源覆盖刚被
	// 接纳的目的端内容——无 CONFLICT、无冲突副本、报告只是常规 Updated。
	// 分歧披露让操作员在重确认时就能预知这个去向;分歧行的处置语义
	// (KEPT_REMOTE 或显式选择)属产品裁决,不在最小披露里改。
	Divergent       int
	DivergentSample []string
}

// maxRebaselineReadBytes 界定单个被接纳对象的读流(防御失控对象;远超
// v1 item 形态)。
const maxRebaselineReadBytes = 1 << 30

// maxRebaselineDivergentSample 是 Rebaseline 分歧样本的条目上限(naslo-
// pyhq4):计数是权威数字,样本只是诊断面——按前缀截断,绝不因样本无界
// 撑爆结果/审计。
const maxRebaselineDivergentSample = 8

// rebaselineDigestChunkBytes 是接纳摘要的流式 chunk(NX-0507③):被接纳
// 对象经此定长窗口哈希,绝不在内存里整体缓冲。上限绑在流上而非缓冲上:
// 超限对象摘要被截断 → 相等性失败 → 不接纳,语义不变。
const rebaselineDigestChunkBytes = 1 << 20

// streamDigest 把一个被接纳对象的窗口经定长 chunk 流过 sha256。
func streamDigest(r io.Reader) (string, error) {
	if r == nil {
		return "", io.ErrUnexpectedEOF
	}
	h := sha256.New()
	limited := io.LimitReader(r, maxRebaselineReadBytes)
	buf := make([]byte, rebaselineDigestChunkBytes)
	for {
		n, rerr := limited.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
		}
		if rerr == io.EOF {
			return hex.EncodeToString(h.Sum(nil)), nil
		}
		if rerr != nil {
			return "", rerr
		}
	}
}

// Rebaseline 执行显式重接纳。重接纳与 run 同为重任务,共享全局 worker
// slot;前置核清超租约的孤儿 run(与 run 准入同一个保守判定)。单轮
// 整体预算与 RunSync 同一道防线(naslo-tu32):逐接纳对象的会话数量
// 不限量,预算 ctx 到点后逐对象检查点退出,worker slot 至多被占用一个
// 预算期。
func (e *Engine) Rebaseline(ctx context.Context, jobUID string, audit ...AuditContext) (RebaselineResult, error) {
	if e.transport == nil {
		return RebaselineResult{}, errInternal("no sync transport wired; the engine refuses to run (fail closed)")
	}
	releaseWorker, ok := e.tryWorker()
	if !ok {
		return RebaselineResult{}, errs.E(errs.CodeOperationInProgress,
			"another sync pass holds the global worker; retry when it finishes")
	}
	defer releaseWorker()
	ctx, cancelBudget := context.WithTimeout(ctx, e.runBudget)
	defer cancelBudget()

	// NX-0501 前核清:超租约的孤儿非终态 run 在重建基线前归档 BLOCKED,
	// 卡死的 run 不能污染任务的恢复路径(租约内的新鲜行原样保留)。
	if err := clearStaleActiveRun(ctx, e.db, jobUID); err != nil {
		return RebaselineResult{}, err
	}
	var job JobRow
	if err := e.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		job, err = getJobTx(ctx, q, jobUID)
		return err
	}); err != nil {
		return RebaselineResult{}, err
	}

	src := SelectorOf(job.Source)
	dst := SelectorOf(job.Destination)
	srcID, err := e.transport.Identity(ctx, src)
	if err != nil {
		return RebaselineResult{}, typedOf(CodeSourceUnstable, "source identity: "+err.Error())
	}
	dstID, err := e.transport.Identity(ctx, dst)
	if err != nil {
		return RebaselineResult{}, typedOf(CodeDestinationChanged, "destination identity: "+err.Error())
	}
	srcScan, err := e.transport.Scan(ctx, src)
	if err != nil {
		return RebaselineResult{}, typedOf(CodeSourceUnstable, "source scan: "+err.Error())
	}
	dstScan, err := e.transport.Scan(ctx, dst)
	if err != nil {
		return RebaselineResult{}, typedOf(CodeDestinationChanged, "destination scan: "+err.Error())
	}
	if !srcScan.Complete || !dstScan.Complete {
		// 不完整扫描不能建立基线(§8.2:完整扫描失败…要求重新确认基线
		// ——确认的前提是两棵树都被完整看见)。
		return RebaselineResult{}, typedOf(CodeSourceUnstable,
			"a partial scan cannot establish a baseline; re-scan before rebaselining")
	}

	// 接纳目的端当前对象;摘要来自验证过的重读,绝不只信扫描摘要。
	srcIndex := map[string]FileEntry{}
	for _, entry := range srcScan.Entries {
		srcIndex[entry.Rel] = entry
	}
	baseline := map[string]ItemRow{}
	accepted := 0
	// 接纳完整性计数(naslo-m9amb):inScope = 范围内目的端对象数;
	// unproven = 验证过重读失败的对象数。digest 只在证明成立时赋值,
	// 空串恰是失败集(sha256 十六进制永不为空,窗口摘要为空也过不了
	// 相等性)。
	inScope, unproven := 0, 0
	var firstUnprovenErr error
	// 分歧披露计数(naslo-pyhq4):divergent = 源在场但 digest≠接纳内容的
	// 对象数;divergentSample 是有界样本(诊断面)。
	divergent := 0
	var divergentSample []string
	for _, entry := range dstScan.Entries {
		// 逐对象检查点(naslo-tu32):预算到点在两个接纳对象之间退出——
		// 挂起远端上每个对象的会话各烧一次 idle 预算,没有检查点的循环
		// 聚合无界。重接纳没有中间结算面(基线替换是全有全无的单事务),
		// 直接携带 ctx 错误返回,世界保持调用前形状。
		if err := ctx.Err(); err != nil {
			return RebaselineResult{}, err
		}
		if !filterMatch(job.Source.Filters, entry.Rel) {
			continue
		}
		inScope++
		var digest string
		window, rerr := e.transport.Read(ctx, dst, entry.Rel)
		// firstUnprovenErr 只记第一次失败(诊断样本;拒绝消息引用它)。
		keepFirstUnproven := func(err error) {
			if firstUnprovenErr == nil {
				firstUnprovenErr = err
			}
		}
		if rerr == nil {
			d, derr := streamDigest(window.Content)
			// abandon 协议(NX-0471):耗尽通常在 EOF 自关闭,短读错误也
			// 必须经同一确定性 abandon 离开——放在循环体内,没有窗口的
			// 释放会等到函数结束。
			abandonWindow(window)
			switch {
			case derr == nil && d == window.Digest:
				digest = window.Digest
			case derr != nil:
				keepFirstUnproven(derr)
			default:
				// 窗口自证失败(内容流与窗口摘要不符):Read 端口契约的
				// SOURCE_UNSTABLE 形状——窗口证明不了稳定,绝不接纳。
				keepFirstUnproven(ErrSourceUnstable)
			}
		} else {
			keepFirstUnproven(rerr)
		}
		if digest == "" {
			// 验证过重读失败(读错误/流错误/摘要不符):对象不被接纳。
			// 聚合处置在循环后(naslo-m9amb):任一失败 = 观察不完整,
			// 整个重确认 typed 拒绝,绝不以部分接纳集落头。
			unproven++
			continue
		}
		// 源端 Verify digest 与已接纳(已证)内容相等才 pin 源当前
		// version token:重接纳后的首轮比较因此是 KEEP 而不是对整个接纳
		// 集的全量条件重拷。与已接纳内容分歧的源——或读不出的源——保持
		// 不 pin:fenced 条件刷新(钉在已接纳的目的端版本上)仍是该行
		// 首轮的处置。目的端独有对象没有可验证的源,绝不声称有。
		var sourceVersion string
		if _, inSrc := srcIndex[entry.Rel]; inSrc {
			if obs, verr := e.transport.Verify(ctx, src, entry.Rel); verr == nil {
				if obs.Digest == digest {
					sourceVersion = obs.Version
				} else {
					// 分歧披露(naslo-pyhq4):源在场但 digest≠接纳的目的端
					// 内容。接纳语义不动(最小披露,KEPT_REMOTE 改造属产品
					// 裁决),但重确认必须如实携带分歧事实:这些行的下一轮
					// run 以源覆盖刚被接纳的目的端内容(无冲突无副本),
					// 结果与审计的 divergentCount(+样本)是操作员的预警面。
					divergent++
					if len(divergentSample) < maxRebaselineDivergentSample {
						divergentSample = append(divergentSample, entry.Rel)
					}
				}
			}
		}
		pk := PathKey(job.Source, entry.Rel)
		baseline[pk] = ItemRow{
			JobUID: job.UID, PathKey: pk,
			SourceIdentity:      srcID.IdentityDigest,
			SourceVersion:       sourceVersion,
			DestinationIdentity: dstID.IdentityDigest,
			DestinationVersion:  entry.Version,
			LastTransferredHash: digest,
			State:               ItemSynced,
		}
		accepted++
	}

	// 接纳完整性闸(naslo-m9amb 裁决):重确认的证据是「每个在范围内目的
	// 端对象的验证过重读」。任一证明失败时本次观察不完整——以部分接纳集
	// 落 VALID 头等于把「读不到」伪装成「已确认」:旧基线中被证明过的行
	// 会被全表替换摧毁(一次瞬态故障 → 下一轮 N 条假冲突,run 侧 verify
	// 重读失败推不出「副本坏」的同一教训),且删除传播的唯一回路会在未证
	// 明的观察上重新武装(§8.2:确认的前提是两棵树被完整看见——完整枚举
	// 只是前提的一半,接纳证据的另一半是逐对象验证过重读)。fail-closed:
	// typed 拒绝,世界保持调用前形状(旧头/旧基线原样),端点恢复后重试;
	// 确认不了的对象可经源过滤词裁出范围。远端真空(零在范围对象——枚举
	// 为空或全部被过滤)不是失败:零读零失败是被证明的空集,空基线头合法。
	// 与 run 侧姿势一致:任一 verify 失败的 run 终态 PARTIAL、头不刷新
	// (engine.go 终态事务)——重确认的门槛不低于增量 run。
	if unproven > 0 {
		return RebaselineResult{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("rebaseline refused: %d of %d destination objects could not be re-verified (%v); the previous baseline and head are untouched", unproven, inScope, firstUnprovenErr))
	}

	// §5 tracking 上限(与 run 计划面同一纪律,engine.go checkTrackedItemLimit):
	// 接纳集超限 typed 拒绝——超大树的重接纳是「DELETE 全表 + 逐行 INSERT」
	// 的无界单写事务(NX-0537 修的写面饥饿形态);上限是 §5 资源预算,与
	// 「重确认前提是两棵树被完整看见」的语义无关。拒绝先于任何写事务:
	// 旧基线/头未被触动,用户裁剪过滤词后重试(naslo-6wts)。
	if err := checkTrackedItemLimit(len(baseline), 0, e.trackedItemLimit); err != nil {
		return RebaselineResult{}, err
	}

	var oldHead string
	if head, hasHead, err := e.history.LatestHead(ctx, job.UID); err != nil {
		return RebaselineResult{}, err
	} else if hasHead {
		oldHead = head.Head
	}
	headDigest := newHeadDigest(job.UID, srcID, dstID, job.FilterRevision, baselineDigestOf(baseline))
	deletionEligible := deletionMandateOf(job) && job.DeletionAuthorized() && e.deleter != nil &&
		srcID.IdentityDigest != "" && dstID.IdentityDigest != "" && srcScan.Complete && dstScan.Complete
	caller := syncAuditContext(audit)
	err = e.db.Mutate(ctx, func(tx *sql.Tx) error {
		if oldHead != "" {
			if err := e.history.MarkHeadUnknownTx(tx, job.UID, oldHead, nowUTC()); err != nil {
				return err
			}
		}
		// 用接纳集合替换 tracked 基线:接纳集之外的行被移除,下一轮比较
		// 只信任本次重接纳真正证明过的东西。替换与头落库同事务,不可分裂。
		if err := replaceBaselineTx(tx, job.UID, baseline, nowUTC()); err != nil {
			return err
		}
		if err := e.history.RecordHeadTx(tx, HeadRecord{
			JobUID: job.UID,
			Head:   headDigest,
			EndpointIncarnations: []EndpointIncarnation{
				{StorageUID: srcID.StorageUID, Incarnation: srcID.Incarnation, IdentityDigest: srcID.IdentityDigest},
				{StorageUID: dstID.StorageUID, Incarnation: dstID.Incarnation, IdentityDigest: dstID.IdentityDigest},
			},
			FilterRevision: job.FilterRevision,
			Validity:       HeadValid,
			RecordedAt:     nowUTC(),
		}); err != nil {
			return err
		}
		return appendSyncAuditTx(ctx, tx, caller, auditActionSyncBaselineConfirm, job.UID, auditResultOK,
			map[string]string{
				"phase":             "completed",
				"source_identity":   srcID.IdentityDigest,
				"target_identity":   dstID.IdentityDigest,
				"baseline_ref":      headDigest,
				"filter_revision":   strconv.FormatInt(job.FilterRevision, 10),
				"deletion_eligible": strconv.FormatBool(deletionEligible),
				"divergent_count":   strconv.Itoa(divergent),
				"divergent_sample":  divergentSampleDetail(divergentSample),
			})
	})
	if err != nil {
		return RebaselineResult{}, err
	}
	return RebaselineResult{
		JobUID: job.UID, Head: headDigest, SupersededHead: oldHead,
		Accepted: accepted,
		Coverage: RunCoverage{
			ScanIDs: []string{srcScan.ScanID, dstScan.ScanID}, Complete: true,
			SourceItems: len(srcScan.Entries), DestItems: len(dstScan.Entries),
			DeletionBudgetLeft: DeletionBudget,
		},
		Divergent:       divergent,
		DivergentSample: divergentSample,
	}, nil
}

// divergentSampleDetail 把分歧样本编码成审计 detail 词:JSON 数组(控制
// 字符经转义,值校验安全;文件名不可信),按前缀截断——计数是权威数字,
// 样本超预算时以省略元素如实表达「不止这些」。
func divergentSampleDetail(sample []string) string {
	const budget = 384
	if len(sample) == 0 {
		return ""
	}
	for end := len(sample); end >= 1; end-- {
		enc, err := jsonx.CanonicalJSON(sample[:end])
		if err != nil {
			return ""
		}
		if len(enc) > budget {
			continue
		}
		if end == len(sample) {
			return string(enc)
		}
		truncated := make([]string, 0, end+1)
		truncated = append(truncated, sample[:end]...)
		truncated = append(truncated, "…")
		if full, err := jsonx.CanonicalJSON(truncated); err == nil && len(full) <= 512 {
			return string(full)
		}
		return string(enc)
	}
	return ""
}

// typedOf 构造 transport 结果词的 typed 错误(不进 errs 注册表:它们是
// 域报告词;API 面落地时统一接线)。
func typedOf(code errs.Code, msg string) error {
	return &errs.Error{Code: code, Message: msg}
}
