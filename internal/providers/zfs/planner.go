package zfs

// 冗余规划面(实现 storage.RedundancyPlanner,纯函数语义,零 IO)。
//
// 拓扑白名单与容量算术(等盘口径,以最小盘为承诺——ZFS 池受最小成员盘
// 约束,异构盘的整列聚合不是 ZFS 的语义):
//   ZFS_SINGLE: min*1,容错 0(NO_REDUNDANCY——单盘池,容量优先目标);
//   ZFS_MIRROR: min*1,任意单盘故障可生存(承诺 1;n 路镜像的 n-1 真值
//   大于承诺,方案面按目标语义报 1,不夸大);
//   ZFS_RAIDZ2: min*(n-2),任意双盘故障可生存(承诺 2;
//   PARITY_REBUILD_EXPOSURE——降级窗口无冗余,重建窗口即第二故障窗口)。
//
// 词表外拓扑(raidz1/raidz3/dRAID/裸条带 N≥2)不出方案;目标不覆盖
// (nil)= 该后端对此目标没有可用布局,如实空集。
//
// 参见 storage.create_redundancy.go 的白名单注释(naslo-0t4.3)。

import (
	storage "naslo/internal/domain/storage"
)

// Planner 是 zfs 的冗余规划器(无状态,零 IO)。
type Planner struct{}

// Backend 实现存储规划端口。
func (Planner) Backend() string { return storage.BackendZFS }

// Plans 实现存储规划端口:目标 × 成员集 → 布局(确定序)。
func (Planner) Plans(goal storage.CreationGoal, members []storage.PlanMember) []storage.RedundantLayout {
	n := len(members)
	if n < 1 {
		return nil
	}
	min := minMemberBytes(members)
	if min <= 0 {
		return nil
	}
	layout := func(l string, usable int64, ft int, risks ...string) storage.RedundantLayout {
		return storage.RedundantLayout{
			Backend: storage.BackendZFS, Layout: l,
			UsableBytes: usable, FaultTolerance: ft, Risks: risks,
		}
	}
	switch goal {
	case storage.GoalSingleProtection:
		if n < 2 {
			return nil // 单盘故障保护至少两块盘;单盘池没有保护语义
		}
		return []storage.RedundantLayout{
			layout(storage.LayoutZFSMirror, min, 1),
		}
	case storage.GoalDualProtection:
		if n < 4 {
			return nil // RAIDZ2 是本后端唯一任意双盘可生存的布局
		}
		return []storage.RedundantLayout{
			layout(storage.LayoutZFSRAIDZ2, min*int64(n-2), 2,
				storage.RiskParityRebuildExposure),
		}
	case storage.GoalCapacityFirst:
		// 单盘池:无冗余(NO_REDUNDANCY;容量优先不代表有冗余)。
		// ZFS 没有跨 vdev 的加宽条带白名单拓扑——N≥2 的容量优先聚合
		// 不在本后端白名单内(词表外 typed 拒绝,见包注释)。
		if n != 1 {
			return nil
		}
		return []storage.RedundantLayout{
			layout(storage.LayoutZFSSingle, min, 0, storage.RiskNoRedundancy),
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
