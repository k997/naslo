package mdadm

// 冗余规划面(实现 storage.RedundancyPlanner,纯函数语义)。布局词表、
// 风险 token 与最小成员数由域侧冻结(create_redundancy.go);本文件只做
// mdadm 自己的容量算术与布局选择,不越词表一步。
//
// 容量口径:等盘算术、以最小盘为承诺(异构盘的整列聚合是 LVM/mergerfs
// 的语义,mdadm 阵列受最小盘约束——RAID 家族的诚实承诺)。
//   RAID1: min*1;RAID5: min*(n-1);RAID6: min*(n-2);RAID10: min*(n/2);
//   RAID0: min*n(无冗余,容量优先)。
//
// 容错承诺:RAID1/5/10 保证任意单盘故障可生存(FaultTolerance=1);
// 只有 RAID6 保证任意双盘故障可生存(=2)。RAID10 不出双盘故障保护
// (近对布局不保证任意双盘),ZFS/Btrfs 例外见域侧注释。

import (
	storage "naslo/internal/domain/storage"
)

// Planner 是 mdadm 的冗余规划器(无状态,零 IO)。
type Planner struct{}

// Backend 实现存储规划端口。
func (Planner) Backend() string { return storage.BackendMDADM }

// Plans 实现存储规划端口:目标 × 成员集 → 布局(确定序:单保护
// RAID1/RAID5/RAID10,双保护 RAID6,容量优先 RAID0)。
func (Planner) Plans(goal storage.CreationGoal, members []storage.PlanMember) []storage.RedundantLayout {
	n := len(members)
	if n < 2 {
		return nil
	}
	min := minMemberBytes(members)
	if min <= 0 {
		return nil
	}
	layout := func(l string, usable int64, ft int, risks ...string) storage.RedundantLayout {
		return storage.RedundantLayout{
			Backend: storage.BackendMDADM, Layout: l,
			UsableBytes: usable, FaultTolerance: ft, Risks: risks,
		}
	}
	switch goal {
	case storage.GoalSingleProtection:
		out := []storage.RedundantLayout{
			layout(storage.LayoutMDADMRAID1, min, 1),
		}
		if n >= 3 {
			out = append(out, layout(storage.LayoutMDADMRAID5, min*int64(n-1), 1,
				storage.RiskParityRebuildExposure))
		}
		if n >= 4 && n%2 == 0 {
			out = append(out, layout(storage.LayoutMDADMRAID10, min*int64(n/2), 1))
		}
		return out
	case storage.GoalDualProtection:
		if n < 4 {
			return nil // RAID6 是本后端唯一任意双盘可生存的布局
		}
		return []storage.RedundantLayout{
			layout(storage.LayoutMDADMRAID6, min*int64(n-2), 2,
				storage.RiskParityRebuildExposure),
		}
	case storage.GoalCapacityFirst:
		// RAID0:条带聚合,无冗余(RiskNoRedundancy;容量优先不代表有冗余)。
		return []storage.RedundantLayout{
			layout(storage.LayoutMDADMRAID0, min*int64(n), 0, storage.RiskNoRedundancy),
		}
	}
	return nil
}

// minMemberBytes 取成员集的最小观察容量。
func minMemberBytes(members []storage.PlanMember) int64 {
	min := int64(0)
	for _, m := range members {
		if m.SizeBytes > 0 && (min == 0 || m.SizeBytes < min) {
			min = m.SizeBytes
		}
	}
	return min
}
