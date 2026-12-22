package mergerfs

// 冗余规划面(实现 storage.RedundancyPlanner)。mergerfs 没有冗余语义
// (§5.1「不承诺冗余保护」):只答容量优先(聚合既有目录,零擦除),
// 保护目标如实空集。方案面不承诺容量字节——容量取决于执行时选定的分支,
// 以 0(不承诺)如实呈现。

import (
	storage "naslo/internal/domain/storage"
)

// Planner 是 mergerfs 的冗余规划器(无状态,零 IO)。
type Planner struct{}

// Backend 实现存储规划端口。
func (Planner) Backend() string { return storage.BackendMergerfs }

// Plans 实现存储规划端口。
func (Planner) Plans(goal storage.CreationGoal, members []storage.PlanMember) []storage.RedundantLayout {
	if goal != storage.GoalCapacityFirst {
		return nil
	}
	return []storage.RedundantLayout{{
		Backend:        storage.BackendMergerfs,
		Layout:         storage.LayoutMergerfsAgg,
		UsableBytes:    0, // 分支未定,不冒充容量承诺
		FaultTolerance: 0,
		Risks:          []string{storage.RiskNoRedundancy},
	}}
}
