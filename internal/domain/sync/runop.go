package sync

// runop.go — sync.run 手动运行 Operation(naslo-y6b1,architecture.md §2.5/
// §11:与定时触发共用同一执行引擎,单 run 卫兵防重复并发)。
//
// 形状(与 protection.backup.run 同族):
//   - SubmitRun 受理:任务存在性校验 + 冻结请求{jobUid} 进 operation 行
//     (subject=提交主体,幂等键按 (principal,key) 派生——API 必填键,丢失
//     响应的重试收敛到同一行);
//   - 执行由公共 operation runner 派发(RegisterKinds,RecoveryResume):
//     handler 调 Engine.RunSync——与调度器 pollJob 同一入口、同一全局
//     worker slot、同一单 run 卫兵。手动与定时撞车时第二个 typed
//     OPERATION_IN_PROGRESS(确定性问题,不排队不重试);
//   - 结局:RunResult 投影进 operation.result_json。BLOCKED/
//     HISTORY_UNKNOWN 是引擎的合法终局(预检拒绝/基线失效)——操作行
//     succeeded 携带 run 的真实状态与 typed 原因词,UI 读 run 状态而不
//     是操作状态下结论;
//   - 崩溃恢复:boot 清点把非终态操作行封存 interrupted;同键重试接回原
//     行并按引擎自己的证据(run 行租约 + item 账本)继续或重开一轮——
//     引擎侧恢复是 recovery.go 的职责,本文件不自建第二套。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

// KindSyncRun 是手动运行 Operation 的 kind 词汇(operations 表 kind 自由
// 词;执行由公共 runner 派发到 Engine.RunSync)。
const KindSyncRun = "sync.run"

// runRequestVersion 是冻结请求的 schema 版本。
const runRequestVersion = 1

// runParams 是 operation.params_json 的载荷:冻结的完整请求(任务身份寻址
// run 行;引擎的准入/卫兵在执行期重判,恢复不依赖本载荷之外的隐式状态)。
type runParams struct {
	Version int    `json:"version"`
	JobUID  string `json:"jobUid"`
}

// runOperationResult 是 operation.result_json 的载荷:run 行的业务事实
// 投影(§8.2 状态机词汇原值 + typed 原因词 + 覆盖计数 + 基线头)。
type runOperationResult struct {
	JobUID           string      `json:"jobUid"`
	RunUID           string      `json:"runUid"`
	State            string      `json:"state"`
	BlockedReason    string      `json:"blockedReason,omitempty"`
	Coverage         RunCoverage `json:"coverage"`
	BaselineHead     string      `json:"baselineHead,omitempty"`
	ReadmissionCause string      `json:"readmissionCause,omitempty"`
}

// RegisterKinds registers the sync.run kind on the operation runner
// (RecoveryResume: the handler re-drives through the engine, whose own
// persisted evidence — the run row lease and the item ledger — carries the
// crash recovery). Idempotent for the same runner; a second runner is a
// wiring error.
func (e *Engine) RegisterKinds(r *operation.Runner) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.runner != nil {
		if e.runner == r {
			return nil
		}
		return errs.E(errs.CodeInternal, "sync: engine is already registered on another runner")
	}
	r.Register(KindSyncRun, operation.RecoveryResume, e.handleRun)
	e.runner = r
	return nil
}

// SubmitRun 受理一次任务的手动运行。submitter 是触发主体(审计 actor 的
// 真实传递;空 = 域内内部调用,subject 记 SYSTEM)。idempotencyKey 是调用
// 方幂等键(API 必填头;空 = 每次提交都是新请求,键随机派生)。
//
// 受理门:任务存在(NOT_FOUND 逐字)、引擎 registered(内部错误)、随后
// runner.Submit 的占用围栏——同一任务第二个在途 run typed
// OPERATION_IN_PROGRESS(与定时触发互斥的同一道卫兵)。
func (e *Engine) SubmitRun(ctx context.Context, submitter, jobUID, idempotencyKey string) (operation.Operation, error) {
	e.mu.Lock()
	runner := e.runner
	e.mu.Unlock()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal,
			"sync: engine is not registered on an operation runner")
	}
	if err := e.db.Read(ctx, func(q sqlite.Querier) error {
		_, err := getJobTx(ctx, q, jobUID)
		return err
	}); err != nil {
		return operation.Operation{}, err
	}
	params, err := json.Marshal(runParams{Version: runRequestVersion, JobUID: jobUID})
	if err != nil {
		return operation.Operation{}, fmt.Errorf("sync: encode run params: %w", err)
	}
	subject := submitter
	if subject == "" {
		subject = operation.SubjectSystem
	}
	return runner.Submit(ctx, operation.New{
		Kind:           KindSyncRun,
		Target:         "sync/job/" + jobUID,
		Domains:        []string{"sync/job/" + jobUID},
		Params:         params,
		Danger:         operation.DangerNormal,
		IdempotencyKey: runIdempotencyKey(submitter, idempotencyKey),
		Subject:        subject,
	})
}

// runIdempotencyKey 派生持久幂等键:API 调用按 (principal, key) 绑定(丢
// 失响应的重试接回同一行);域内调用随机(每次手动触发都是新请求)。
func runIdempotencyKey(principal, key string) string {
	if key == "" {
		return "sync:run:" + ids.NewHex(16)
	}
	sum := sha256.Sum256([]byte(principal + "\x00" + key))
	return "sync:run:" + hex.EncodeToString(sum[:])
}

// handleRun is the operation Handler: it resolves the frozen job uid and
// drives one pass through the engine (the same entry the scheduler uses).
func (e *Engine) handleRun(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p runParams
	if err := json.Unmarshal(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "sync: operation params are not a run request")
	}
	if p.JobUID == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "sync: run request carries no job uid")
	}
	res, err := e.RunSync(ctx, p.JobUID)
	if err != nil {
		// Deterministic refusals (busy / not found / preflight INTERNAL)
		// settle the row failed with the typed message verbatim — never a
		// fabricated success.
		return nil, err
	}
	data, merr := json.Marshal(runOperationResult{
		JobUID: p.JobUID, RunUID: res.RunUID, State: res.State,
		BlockedReason: res.BlockedReason, Coverage: res.Coverage,
		BaselineHead: res.BaselineHead, ReadmissionCause: res.ReadmissionCause,
	})
	if merr != nil {
		return nil, fmt.Errorf("sync: encode run result: %w", merr)
	}
	return data, nil
}
