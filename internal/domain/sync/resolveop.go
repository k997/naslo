package sync

// resolveop.go — sync.conflict.resolve 的持久 Operation(naslo-i7ou.10 两
// 次裁决的落地:持久 operation intent + aggregate completion)。
//
// 裁决边界逐条落实的位置:
//
//   - 冻结完整请求(不只 digest):resolveRequest 作为 operation 行的
//     params_json 整体持久化——版本、任务身份与逐条完整钉扎(冲突 UID、
//     决定、双侧 version/digest)。digest 只是审计投影
//     (conflictSelectionAuditFacts),不再是恢复依据。
//   - Operation 创建 + 冻结输入 + phase=authorized 聚合 audit 同一短事务
//     (authorizeResolveOperation):经 internal/operation 的可组合事务
//     seam(PrepareNew/LookupByIdempotencyKeyTx/BlockerByKindAndTargetTx/
//     InsertTx/FinishTx)在引擎自己的 Mutate 里组合——禁止「先
//     Store.Create(自开事务)再独立写 audit」。
//   - 端点效果只在授权事务提交后派发(ResolveConflicts 的 drive 阶段);
//     KEEP_BOTH 的 SFTP 发布与读回全部在事务外。
//   - 逐项结算(item 基线行、冲突 CAS、supersede、MANUAL)+ Operation
//     终态/result + phase=completed 聚合 audit 同一 SQLite 事务
//     (settleResolveOperation);计数来自真实逐项结算,不逐文件审计。
//   - 审计事务失败不伪装 endpoint effect failure:结算事务失败上抛
//     INTERNAL 结算失败,已发布的远端效果保持原样,Operation 停在
//     running(可恢复占用)。
//   - 同 key 同请求接回原 Operation(终态重放已录 result,不重复审计;
//     非终态接回并按新鲜端点观察重驱);异请求 typed
//     IDEMPOTENCY_KEY_REUSED。重试/重启恢复:接回的行(重启后被公共
//     boot 清点封存为 interrupted)由领域按 operation_id 与新鲜端点观察
//     继续或收口——能证明的既有目标效果不盲重做(prepareKeepBoth 的恢复
//     观察),不能证明时保留 interrupted 与必要目标占用。
//
// 插入态语义:授权事务提交时行即为 running(本进程同步驱动;started_at
// 随插入落戳)。授权提交与首次效果之间崩溃 → boot 清点按「无法证明是否
// 产生效果」封存 interrupted(必要占用保留),同 key 重试即恢复入口。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// resolveOperationKind 是冲突决议 Operation 的 kind 词汇(operations 表
// 的 kind 是自由词;该 kind 不注册公共 runner handler——执行由 sync 领域
// 在授权事务提交后同步驱动,boot 清点把非终态残留封存 interrupted)。
const resolveOperationKind = "sync.conflict.resolve"

// resolveRequestVersion 是冻结请求的 schema 版本:恢复面按版本解释
// params_json,词汇演化时旧 Operation 按其自身版本恢复,不被新读者误读。
const resolveRequestVersion = 1

// resolveRequest 是冻结的完整请求(operation.params_json 的载荷)。这是
// 恢复面的唯一输入:任务身份寻址端点(job 行仍在控制库),逐条钉扎是
// 应用前重验与恢复观察的证据(足以恢复的身份与观察证据,不只是摘要)。
type resolveRequest struct {
	Version    int                 `json:"version"`
	JobUID     string              `json:"jobUid"`
	Selections []ConflictSelection `json:"selections"`
}

// resolveOperationResult 是 operation.result_json 的载荷:结算报告 +
// 确定性失败的 typed 码词(非空 = FAILED 终态;重放按它复原 typed 错误,
// 结果不明绝不落词——interrupted 行没有 result)。
type resolveOperationResult struct {
	JobUID  string             `json:"jobUid"`
	Applied []ResolvedConflict `json:"applied"`
	// ErrorCode 只在确定性失败终态出现(syncAuditReason 的 typed 码词)。
	ErrorCode string `json:"errorCode,omitempty"`
}

// ResolveSubmit 携带 API 调用方的幂等身份进入持久 Operation(naslo-i7ou.10:
// 同 key 同请求接回原 Operation,绑定跨进程持久——不再依赖装配的进程内
// 账本)。零值 = 域内内部调用:身份从请求哈希本身派生,同一计划的重复
// 决议接回同一 Operation,不重复审计。
type ResolveSubmit struct {
	// Principal 是已认证主体(审计 actor_id 的真实传递;域内调用为空)。
	Principal string
	// IdempotencyKey 是调用方幂等键(API 必填头;域内调用为空)。
	IdempotencyKey string
}

// freezeResolveRequest 冻结完整请求并产出 canonical 载荷(请求哈希由
// operation.PrepareNew 按规范形状计算,这里只交付载荷)。
func freezeResolveRequest(jobUID string, in ResolveInput) (string, error) {
	frozen := resolveRequest{
		Version:    resolveRequestVersion,
		JobUID:     jobUID,
		Selections: in.Selections,
	}
	b, err := jsonx.CanonicalJSON(frozen)
	if err != nil {
		return "", fmt.Errorf("sync: canonicalize frozen resolve request: %w", err)
	}
	return string(b), nil
}

// resolveIdempotencyKey 派生持久幂等键:API 调用按 (principal, key) 绑定
// (键跨进程持久);域内调用按请求哈希绑定(同计划重复决议接回原
// Operation)。前缀词形与审计 operation_id 无关——审计 details 携带的
// operation_id 是 operation 行自身的 ID。
func resolveIdempotencyKey(submit ResolveSubmit, requestHash string) string {
	if submit.IdempotencyKey == "" {
		return "sync-resolve-plan:" + requestHash
	}
	sum := sha256.Sum256([]byte(submit.Principal + "\x00" + submit.IdempotencyKey))
	return "sync-resolve:" + hex.EncodeToString(sum[:])
}

// resolveAuditCaller 是决议审计的调用方上下文。OperationID 刻意留空:
// 两阶段审计(authorized/completed)共享 action+target,而
// appendSyncAuditTx 的去重按 (action,target,operation_id) 判重——去重对
// 决议由 Operation 幂等(同 key 接回原 Operation,重放不进授权事务)承担,
// operation_id 经 details 逐字落库。actor/source 逐字透传(AC:真实传递)。
func resolveAuditCaller(caller AuditContext) AuditContext {
	return AuditContext{Source: caller.Source, ActorID: caller.ActorID}
}

// lookupResolveOperation 预检幂等键绑定(只读)。命中异请求在任何领域
// 拒绝之前 typed REUSED(键是外层身份);命中同请求仍要进授权事务做
// 权威判定(预检只是提前失败,绝不替代事务内判定)。
func (e *Engine) lookupResolveOperation(ctx context.Context, key string) (operation.Operation, bool, error) {
	var out operation.Operation
	var found bool
	err := e.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetOperationByIdempotencyKey(ctx,
			sql.NullString{String: key, Valid: key != ""})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("sync: lookup resolve operation: %w", err)
		}
		op, err := mapGeneratedOperation(row)
		if err != nil {
			return err
		}
		out, found = op, true
		return nil
	})
	return out, found, err
}

// mapGeneratedOperation 是 opdb.Operation → operation.Operation 的转调:
// 映射单点在 operation 包(逐列显式),这里不复制第二份。
func mapGeneratedOperation(row opdb.Operation) (operation.Operation, error) {
	return operation.FromGenerated(row)
}

// authorizeResolveOperation 在一个短 SQLite 事务内完成(顺序即语义,
// architecture.md §9:重放先于占用):
//
//  1. 幂等接回:同 key 同请求——终态行返回(重放已录 result,不重复
//     审计);非终态行接回(重驱 = 恢复)。
//  2. 同 key 异请求:typed IDEMPOTENCY_KEY_REUSED(点名既有 Operation)。
//  3. 占用围栏:同 kind 同 job 的非终态 Operation(interrupted 计入持有)
//     → typed OPERATION_IN_PROGRESS(必要目标占用)。
//  4. 插入 Operation(state=running,冻结完整请求)+ phase=authorized
//     聚合 audit——同一事务,提交前不发生任何端点效果。
func (e *Engine) authorizeResolveOperation(ctx context.Context, prepared operation.Prepared,
	caller AuditContext, digest, summary string,
) (op operation.Operation, replayed bool, err error) {
	auditCaller := resolveAuditCaller(caller)
	err = e.db.Mutate(ctx, func(tx *sql.Tx) error {
		existing, ok, err := operation.LookupByIdempotencyKeyTx(ctx, tx, prepared.IdempotencyKey)
		if err != nil {
			return err
		}
		if ok {
			if existing.RequestHash != prepared.RequestHash {
				return errs.E(errs.CodeIdempotencyKeyReused,
					"sync: idempotency key was already used for a different resolve plan",
					"operation", existing.ID)
			}
			op = existing
			replayed = existing.State.Terminal()
			return nil // 接回:不重复审计(非终态接回后由领域重驱收口)
		}
		blocker, err := operation.BlockerByKindAndTargetTx(ctx, tx, resolveOperationKind, prepared.Target)
		if err != nil {
			return err
		}
		if blocker != "" {
			return errs.E(errs.CodeOperationInProgress,
				"sync: another conflict resolution holds this job; retry when it settles",
				"operation", blocker)
		}
		op, err = operation.InsertTx(ctx, tx, prepared, operation.StateRunning)
		if err != nil {
			return err
		}
		return appendSyncAuditTx(ctx, tx, auditCaller, auditActionSyncConflictResolve, prepared.Target,
			auditResultOK, map[string]string{
				"phase":            "authorized",
				"selection_digest": digest,
				"selection_count":  fmt.Sprintf("%d", selectionCountOf(prepared)),
				"decision_summary": summary,
				"operation_id":     op.ID,
			})
	})
	if err != nil {
		return operation.Operation{}, false, err
	}
	return op, replayed, nil
}

// selectionCountOf 从冻结载荷读回选集数(授权审计的 selection_count 与
// 冻结请求逐字一致,不另算一份)。
func selectionCountOf(prepared operation.Prepared) int {
	var frozen resolveRequest
	_ = json.Unmarshal([]byte(prepared.ParamsCanonical), &frozen)
	return len(frozen.Selections)
}

// replayResolveOperation 复原终态 Operation 的已录结局:succeeded 重放
// result;failed 重放 result 并按落账码词复原 typed 错误(同请求重试接回
// 原结果——瞬态恢复走新键重新提交,这是幂等键的标准语义)。
// cancelled/无 result 的终态是域不变量破坏,typed INTERNAL。
func replayResolveOperation(op operation.Operation) (ResolveResult, error) {
	var payload resolveOperationResult
	if err := json.Unmarshal([]byte(op.Result), &payload); err != nil {
		return ResolveResult{}, errs.E(errs.CodeInternal,
			"sync: resolve operation "+op.ID+" carries an unreadable result: "+err.Error())
	}
	out := ResolveResult{JobUID: payload.JobUID, Applied: payload.Applied}
	switch op.State {
	case operation.StateSucceeded:
		return out, nil
	case operation.StateFailed:
		if payload.ErrorCode == "" {
			return out, errs.E(errs.CodeInternal,
				"sync: failed resolve operation "+op.ID+" carries no typed outcome code")
		}
		return out, typedOf(errs.Code(payload.ErrorCode), op.ErrorMessage)
	default:
		return ResolveResult{}, errs.E(errs.CodeInternal,
			"sync: resolve operation "+op.ID+" is terminal "+string(op.State)+" without a result")
	}
}

// settleResolveOperation 在一个 SQLite 事务内提交:逐项结算(基线行、
// 冲突 CAS、supersede、MANUAL 记录)+ Operation 终态/result + phase=
// completed 聚合 audit。任何一步失败回滚全部:已派发的远端效果保持原样
// (绝不伪装成效果失败),Operation 停在非终态(可恢复占用),同 key
// 重试按新鲜端点观察重驱收口。
//
// 终态词:确定性失败(planErr != nil)落 failed 并携带 typed 码词;正常
// 跑完落 succeeded——逐 item 的诚实失败是 result 里的业务事实(审计结果
// 词独立按 FAILED/item_failure 记录,与今日同一逻辑)。
func (e *Engine) settleResolveOperation(ctx context.Context, job JobRow, op operation.Operation,
	produced []resolveSettlement, selectionCount int, planErr error,
	caller AuditContext, digest, summary string,
) (ResolveResult, error) {
	out := ResolveResult{JobUID: job.UID, Applied: make([]ResolvedConflict, 0, len(produced))}
	for _, s := range produced {
		out.Applied = append(out.Applied, s.outcome)
	}
	resolved, pending, failed, abandoned := conflictOutcomeCounts(out.Applied, selectionCount)

	terminal := operation.StateSucceeded
	message := ""
	payload := resolveOperationResult{JobUID: job.UID, Applied: out.Applied}
	auditResult := auditResultOK
	details := map[string]string{
		"phase":            "completed",
		"selection_digest": digest,
		"selection_count":  fmt.Sprintf("%d", selectionCount),
		"decision_summary": summary,
		"resolved_count":   fmt.Sprintf("%d", resolved),
		"pending_count":    fmt.Sprintf("%d", pending),
		"failed_count":     fmt.Sprintf("%d", failed),
		"abandoned_count":  fmt.Sprintf("%d", abandoned),
		"operation_id":     op.ID,
	}
	if planErr != nil {
		terminal = operation.StateFailed
		payload.ErrorCode = syncAuditReason(planErr)
		message = payload.ErrorCode
		auditResult = "FAILED"
		details["reason"] = payload.ErrorCode
	} else if failed > 0 {
		auditResult = "FAILED"
		details["reason"] = "item_failure"
	}
	resultJSON, err := jsonx.CanonicalJSON(payload)
	if err != nil {
		return ResolveResult{}, errs.E(errs.CodeInternal,
			"sync: conflict outcomes could not be encoded for settlement")
	}

	auditCaller := resolveAuditCaller(caller)
	if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
		now := nowUTC()
		for _, s := range produced {
			switch {
			case s.replayOnly:
				// 已决行的重放:结局逐字来自冲突行,零新账。
			case s.outcome.Outcome == OutcomeFailed:
				// 逐 item 诚实拒绝:冲突保持 OPEN、基线不动——只有报告,
				// 没有账本写(基线只更新成功项)。
			case s.manual:
				if err := markConflictManualTx(tx, s.uid, now); err != nil {
					return err
				}
			default:
				for _, item := range s.items {
					if err := upsertResolvedItemTx(tx, item, now); err != nil {
						return err
					}
				}
				if err := markConflictResolvedTx(tx, s.uid, s.resolution, s.detail, now); err != nil {
					return err
				}
				// 同路径幽灵 OPEN 行的结算骑在本事务里:supersede 失败回滚
				// 全部结算,Operation 保持可恢复,重试幂等重跑(NX-0507⑥ 的
				// 可重放性不变,原子边界更紧)。
				if err := supersedeOpenConflictsTx(tx, job.UID, s.pathKey, s.uid, now); err != nil {
					return err
				}
			}
		}
		// Operation 终态与 result(同一事务)。先按 running CAS;跨重启接回
		// 的行被 boot 清点封存为 interrupted,从这里按恢复证据收口。
		updated, won, err := operation.FinishTx(ctx, tx, op.ID, operation.StateRunning, terminal, resultJSON, message)
		if err != nil {
			return err
		}
		if !won {
			updated, won, err = operation.FinishTx(ctx, tx, op.ID, operation.StateInterrupted, terminal, resultJSON, message)
			if err != nil {
				return err
			}
		}
		if !won {
			return errs.E(errs.CodeVersionConflict,
				"sync: resolve operation moved underneath its settlement", "operation", op.ID)
		}
		// 写后必观察:终态行读回与本次落账逐字一致。
		if updated.State != terminal || string(updated.Result) != string(resultJSON) {
			return errs.E(errs.CodeInternal,
				"sync: resolve operation differs from its transactional readback", "operation", op.ID)
		}
		return appendSyncAuditTx(ctx, tx, auditCaller, auditActionSyncConflictResolve, job.UID, auditResult, details)
	}); err != nil {
		details := []string{"settlementFailure", syncAuditReason(err)}
		if planErr != nil {
			details = append(details, "reason", syncAuditReason(planErr))
		}
		return ResolveResult{}, errs.E(errs.CodeInternal,
			"sync: conflict outcomes were produced but their settlement could not be committed; "+
				"published endpoint effects stand and the operation stays recoverable", details...)
	}
	return out, nil
}
