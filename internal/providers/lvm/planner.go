package lvm

// 冗余规划面(实现 storage.RedundancyPlanner)。LVM 的诚实边界(2026-10-06
// 实测边界,doc.go):镜像/RAID 语义未在实机钉死,本轮只交付容量优先的
// 线性聚合——保护目标如实不出布局(mdadm/Btrfs 覆盖保护目标)。

import (
	storage "naslo/internal/domain/storage"
)

// Planner 是 LVM 的冗余规划器(无状态,零 IO)。
type Planner struct{}

// Backend 实现存储规划端口。
func (Planner) Backend() string { return storage.BackendLVM }

// Plans 实现存储规划端口:容量优先 = 线性聚合(2+ 盘);保护目标不出布局。
func (Planner) Plans(goal storage.CreationGoal, members []storage.PlanMember) []storage.RedundantLayout {
	if goal != storage.GoalCapacityFirst || len(members) < 2 {
		return nil
	}
	min := minMemberBytes(members)
	if min <= 0 {
		return nil
	}
	return []storage.RedundantLayout{{
		Backend:     storage.BackendLVM,
		Layout:      storage.LayoutLVMLinear,
		UsableBytes: min * int64(len(members)),
		// 线性聚合无冗余;跨盘条带(任一盘故障即全卷不可用)与 NO_REDUNDANCY
		// 同一承诺口径,不另发明 token。
		FaultTolerance: 0,
		Risks:          []string{storage.RiskNoRedundancy, storage.RiskSnapshotOnFSLayer},
	}}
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
