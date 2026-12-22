package sync

// control.go — 任务手动控制与 run 读面(naslo-y6b1,architecture.md §2.5/
// §11):调度暂停/恢复(SetJobPaused)、run 历史读面(ListRuns/GetRun)。
// 手动 Run Now 见 runop.go(sync.run 持久 Operation,与调度共用同一引擎)。
//
// 暂停语义(与备份 enabled、Cancel/Rebaseline 各自独立的四个动作):
//   - 暂停停的是「调度」:自调度循环的工作集(WHERE paused = 0)不再含该
//     任务,未来自动触发停止;在途 run 不被强制中断(其中止只经操作面的
//     协作取消),手动 Run Now 仍然可用(显式用户动作);
//   - 恢复只重开调度门:不重新授权此前被拒的删除传播,不绕过
//     HISTORY_UNKNOWN 等风险状态——下一轮自动运行的准入判定与暂停前
//     完全同一套;
//   - 基线/端点引用/删除传播授权/冲突账本全部原样:暂停位是调度门的一个
//     事实位,不是任务状态机的一部分。

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// SetJobPaused 设置/清除任务的调度暂停位(v076 列)。CAS 自调用方观察到的
// 当前值(expectedPaused):并发双写第二次拿 0 行,typed CONFLICT——暂停位
// 不静默覆盖。审计与 CAS 同一短事务(审计失败 = 业务回滚)。任务不存在
// typed NOT_FOUND。
func (s *Store) SetJobPaused(ctx context.Context, uid string, paused, expectedPaused bool, audit ...AuditContext) (JobRow, error) {
	action := auditActionSyncJobResume
	if paused {
		action = auditActionSyncJobPause
	}
	now := time.Now().UTC()
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		job, err := getJobTx(ctx, tx, uid)
		if err != nil {
			return err
		}
		if job.Paused != expectedPaused {
			return errs.E(errs.CodeVersionConflict,
				"sync: the job's pause state moved concurrently; re-observe and retry",
				"uid", uid, "observedPaused", fmt.Sprintf("%t", job.Paused))
		}
		n, err := opdb.New(tx).SetSyncJobPausedCAS(ctx, opdb.SetSyncJobPausedCASParams{
			Paused: boolToInt(paused), ExpectedPaused: boolToInt(expectedPaused),
			Uid: uid, UpdatedAt: jsonx.FormatTime(now),
		})
		if err != nil {
			return fmt.Errorf("sync: set job paused: %w", err)
		}
		if n != 1 {
			// RowsAffected 两段式:0 行 = 输掉 CAS 竞争或行消失,绝不是成功。
			return errs.E(errs.CodeVersionConflict,
				"sync: the job's pause state moved concurrently; re-observe and retry", "uid", uid)
		}
		scheduleJSON, jerr := jsonx.CanonicalJSON(job.Schedule)
		if jerr != nil {
			return fmt.Errorf("sync: canonicalize job schedule for audit: %w", jerr)
		}
		return appendSyncAuditTx(ctx, tx, syncAuditContext(audit), action, uid, auditResultOK,
			map[string]string{
				"schedule":      string(scheduleJSON),
				"paused_before": fmt.Sprintf("%t", job.Paused),
				"paused_after":  fmt.Sprintf("%t", paused),
			})
	})
	if err != nil {
		return JobRow{}, err
	}
	var out JobRow
	err = s.db.Read(ctx, func(q sqlite.Querier) error {
		out, err = getJobTx(ctx, q, uid)
		return err
	})
	return out, err
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

const (
	// RunListDefaultLimit 是 limit<=0(未指定)时回的 run 行数。
	RunListDefaultLimit = 20
	// RunListMaxLimit 是单页上限;越界 typed SCHEMA_INVALID。
	RunListMaxLimit = 100
)

// RunSummary 是一行 sync_runs 的读面投影(§8.2 状态机词汇原值;
// coverage/baselineHead 是域证据列,wire 形状由 api 层定义)。BLOCKED 的
// typed 原因词只存在于 RunResult(引擎返回值,手动 run 的 Operation
// result 逐字携带)——run 行本身不存原因词,HISTORY_UNKNOWN 的重新准入
// 原因在 Coverage.ReadmissionCause,租约/取消的恢复记账在
// Coverage.RecoveryCause,都是持久事实。
type RunSummary struct {
	UID          string
	JobUID       string
	State        string
	Coverage     RunCoverage
	BaselineHead string
	CreatedAt    string
	UpdatedAt    string
}

// ListRuns 回一个任务的最近 run(新→旧,有界 limit)。limit<=0 用
// RunListDefaultLimit;越界 typed SCHEMA_INVALID(不悄悄钳制)。
func (s *Store) ListRuns(ctx context.Context, jobUID string, limit int) ([]RunSummary, error) {
	if limit == 0 {
		limit = RunListDefaultLimit
	}
	if limit < 1 || limit > RunListMaxLimit {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"sync: run limit must be between 1 and "+strconv.Itoa(RunListMaxLimit),
			"field", "limit", "max", strconv.Itoa(RunListMaxLimit))
	}
	var out []RunSummary
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSyncRunsForJob(ctx, opdb.ListSyncRunsForJobParams{
			JobUid: jobUID, Limit: int64(limit),
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			summary, err := runSummaryOf(row.Uid, row.JobUid, row.State, row.CoverageJson, row.BaselineHead, row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, summary)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []RunSummary{}
	}
	return out, nil
}

// GetRun 回一行 run 的读面投影。未知 uid typed NOT_FOUND(读面不泄露存在性)。
func (s *Store) GetRun(ctx context.Context, runUID string) (RunSummary, error) {
	var out RunSummary
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetSyncRunByUID(ctx, runUID)
		if err != nil {
			if errs.Is(err, errs.CodeNotFound) || err == sql.ErrNoRows {
				return errs.E(errs.CodeNotFound, "sync run "+runUID+" not found")
			}
			return err
		}
		summary, serr := runSummaryOf(row.Uid, row.JobUid, row.State, row.CoverageJson, row.BaselineHead, row.CreatedAt, row.UpdatedAt)
		if serr != nil {
			return serr
		}
		out = summary
		return nil
	})
	return out, err
}

func runSummaryOf(uid, jobUID, state, coverageJSON, baselineHead, createdAt, updatedAt string) (RunSummary, error) {
	var cov RunCoverage
	if coverageJSON != "" {
		if err := json.Unmarshal([]byte(coverageJSON), &cov); err != nil {
			return RunSummary{}, fmt.Errorf("sync: decode run %s coverage: %w", uid, err)
		}
	}
	return RunSummary{
		UID: uid, JobUID: jobUID, State: state, Coverage: cov,
		BaselineHead: baselineHead, CreatedAt: createdAt, UpdatedAt: updatedAt,
	}, nil
}
