package protection

// prune.go — 保留清理的 pack 回收阶段(naslo-8dct.21,Pr-5)。裁决
// 2026-10-22:durable post-forget prune stage with recovery——forget-only
// 对个人 NAS 备份产品不可持续(restic 仓库 pack 空间不回收 = 盘满)。
//
// 形态:阶段挂在 runDecidedRemoval 共享删除核心内,恰在引擎 forget 与
// MarkRemoved 账本结算之间——窗口选择是承重墙:
//
//   - prune 失败/不可证明时账本零改动(assertActive 不变量与既有
//     UNCERTAIN forget 腿同向:unproven 阶段绝不改写账本);
//   - 恢复路径自然收敛:Settle→requeue 后重跑,已 forget 的 id 经
//     present 读回成为 provenAbsent(零引擎调用),阶段重试,随后
//     MarkRemoved 一次性结算——不破坏 naslo-7k7x 执行前重推导门
//     (冻结集与账本仍一致,拒绝窗不存在);
//   - run/GC 同一 RecoveryResume 操作、同一 BackupDomain 单活动围栏
//     (restic 仓库级互斥的正确串行),无需新 op kind。
//
// 能力组合门(BatchRestorer 先例):引擎携带 Pruner + RepoHealthChecker
// 两端口才激活本阶段;缺任一 → forget-only GC(诚实缺席,不失败——
// 能力门控阶段,两个世界都保持绿)。
//
// 观察先于重试(验收句「UNCERTAIN is observed or adjudicated before any
// retry」):每次 prune 前先跑结构性 Check——首跑防带伤改写,重试跑
// 就是 UNCERTAIN 的裁决腿。Check 报错数>0 或建议修索引 = typed 拒绝,
// 恢复走操作员/引擎路径,本域不发明自动 index-rebuild(能力不完整就
// 拒绝,纪律 7)。prune 的不可证明结局包 ErrUncertain(provider 契约:
// NOT cancel-safe)→ 封存 interrupted 保留占用,重观察 = Settle 重跑
// 本核心(Check 先行)。
//
// 收据纪律:PruneFacts.CommandSucceeded 只是命令完成词,不证明仓库完
// 整性(§8.1 健康证据独立归 Check);结果块如实携带两边事实。

import (
	"context"
	"errors"
	"strconv"

	"naslo/internal/errs"
)

// gcPruneResult is the prune stage's result block (lands inside gcResult).
type gcPruneResult struct {
	CommandSucceeded bool  `json:"commandSucceeded"`
	DurationMillis   int64 `json:"durationMillis"`
	CheckNumErrors   int64 `json:"checkNumErrors"`
}

// pruneCapable reports whether the engine carries BOTH legs of the
// maintenance capability (the rewrite verb and the health observation).
func (s *Service) pruneCapable() (Pruner, RepoHealthChecker, bool) {
	p, okP := s.engine.(Pruner)
	h, okH := s.engine.(RepoHealthChecker)
	if !okP || !okH {
		return nil, nil, false
	}
	return p, h, true
}

// runPruneStage is the post-forget maintenance core (both GC faces pass
// through runDecidedRemoval, and the stage lives inside it — one fact one
// owner): check-first observation, then the rewrite verb. Eligibility is
// decided by the caller (something actually left the repository this pass
// AND nothing resisted); a pass that removed nothing reclaims nothing and
// skips the stage entirely.
//
// 返回 (result, nil) = 阶段完成;(_, err) = 阶段失败/不可证明。ErrUncertain
// 在这里封存 interrupted;其余 typed 拒绝上抛为操作失败——账本尚未结
// 算(MarkRemaining 在后),重进经 Settle 收敛。
func (s *Service) runPruneStage(ctx context.Context, opID string) (*gcPruneResult, error) {
	pruner, health, ok := s.pruneCapable()
	if !ok {
		// 能力缺席的门控由调用方判定;到达这里 = 双入口演进时单点语义
		// 漂移,内部错误如实上抛。
		return nil, errs.E(errs.CodeInternal,
			"protection: prune stage reached without the engine carrying the Pruner+RepoHealthChecker capability")
	}
	// 观察先于效应:结构性 Check。报错/建议修索引 = typed 拒绝,绝不
	// 带伤改写 pack;操作员/引擎恢复路径收敛后再重进。
	check, err := health.Check(ctx)
	if err != nil {
		return nil, err
	}
	if check.NumErrors > 0 || check.SuggestRepairIndex {
		return nil, errs.E(errs.CodeDependencyBlocked,
			"repository health check refuses the prune stage: structural errors or an index-repair suggestion are facts, not noise; recover the repository (engine/operator path) and resubmit",
			"checkNumErrors", strconv.FormatInt(check.NumErrors, 10), "suggestRepairIndex", strconv.FormatBool(check.SuggestRepairIndex))
	}
	facts, err := pruner.Prune(ctx)
	if err != nil {
		if errors.Is(err, ErrUncertain) {
			if serr := s.sealInterrupted(ctx, opID,
				"prune outcome cannot be proven (interrupted pack rewrite needs index-rebuild recovery); re-observation = settle re-runs the stage with check first: "+err.Error()); serr != nil {
				return nil, serr
			}
			return nil, err
		}
		return nil, err
	}
	return &gcPruneResult{
		CommandSucceeded: facts.CommandSucceeded,
		DurationMillis:   facts.Duration.Milliseconds(),
		CheckNumErrors:   check.NumErrors,
	}, nil
}
