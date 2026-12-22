package btrfs

// 冗余规划面(实现 storage.RedundancyPlanner)。Btrfs 例外如实呈现
// (doc.go):保护目标只出 RAID1;RAID56 不稳定不出,RAID10 不保证任意
// 双盘不出——双盘故障保护在本后端以空集如实呈现。

import (
	storage "naslo/internal/domain/storage"
)

// Planner 是 Btrfs 的冗余规划器(无状态,零 IO)。
type Planner struct{}

// Backend 实现存储规划端口。
func (Planner) Backend() string { return storage.BackendBtrfs }

// Plans 实现存储规划端口。
func (Planner) Plans(goal storage.CreationGoal, members []storage.PlanMember) []storage.RedundantLayout {
	n := len(members)
	if n < 2 {
		return nil
	}
	min := minMemberBytes(members)
	if min <= 0 {
		return nil
	}
	switch goal {
	case storage.GoalSingleProtection:
		// RAID1:每 chunk 镜像一次,等盘可用容量 ≈ 总量/2(以最小盘口径)。
		// 快照是 Btrfs 原生语义(无 SNAPSHOT_ON_FS_LAYER 风险);容量承诺
		// 是分配近似(CAPACITY_APPROXIMATE)。
		return []storage.RedundantLayout{{
			Backend:        storage.BackendBtrfs,
			Layout:         storage.LayoutBtrfsRAID1,
			UsableBytes:    min * int64(n) / 2,
			FaultTolerance: 1,
			Risks:          []string{storage.RiskCapacityApproximate},
		}}
	case storage.GoalCapacityFirst:
		// single profile:数据跨盘分布、无镜像——容量优先的另一形态。
		return []storage.RedundantLayout{{
			Backend:        storage.BackendBtrfs,
			Layout:         storage.LayoutBtrfsSingle,
			UsableBytes:    min * int64(n),
			FaultTolerance: 0,
			Risks:          []string{storage.RiskNoRedundancy, storage.RiskCapacityApproximate},
		}}
	}
	// 双盘故障保护:不出布局(RAID56/RAID10 的诚实边界,doc.go)。
	return nil
}

func minMemberBytes(members []storage.PlanMember) int64 {
	min := int64(0)
	for _, m := range members {
		if m.SizeBytes > 0 && (min == 0 || m.SizeBytes < min) {
			min = m.SizeBytes
		}
	}
	return min
}
