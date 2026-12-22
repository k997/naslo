package mdadm

import (
	"fmt"
	"testing"

	storage "naslo/internal/domain/storage"
)

func members(sizes ...int64) []storage.PlanMember {
	out := make([]storage.PlanMember, 0, len(sizes))
	for i, s := range sizes {
		out = append(out, storage.PlanMember{
			MajorMinor: fmt.Sprintf("8:%d", i), Name: fmt.Sprintf("sd%c", 'a'+rune(i)), SizeBytes: s,
		})
	}
	return out
}

func TestPlannerSingleProtection(t *testing.T) {
	var p Planner
	// 两盘:只有 RAID1。
	layouts := p.Plans(storage.GoalSingleProtection, members(500, 300))
	if len(layouts) != 1 || layouts[0].Layout != storage.LayoutMDADMRAID1 {
		t.Fatalf("2-disk layouts = %+v", layouts)
	}
	if layouts[0].UsableBytes != 300 || layouts[0].FaultTolerance != 1 {
		t.Fatalf("raid1 = %+v (capacity must follow the smallest member)", layouts[0])
	}
	// 三盘:RAID1 + RAID5(容量按最小盘×(n-1))。
	layouts = p.Plans(storage.GoalSingleProtection, members(500, 300, 400))
	if len(layouts) != 2 || layouts[1].Layout != storage.LayoutMDADMRAID5 || layouts[1].UsableBytes != 600 {
		t.Fatalf("3-disk layouts = %+v", layouts)
	}
	if layouts[1].FaultTolerance != 1 {
		t.Fatalf("raid5 is single-disk protection: %+v", layouts[1])
	}
	var parityRisk bool
	for _, r := range layouts[1].Risks {
		if r == storage.RiskParityRebuildExposure {
			parityRisk = true
		}
	}
	if !parityRisk {
		t.Fatalf("raid5 must carry the rebuild exposure risk: %+v", layouts[1].Risks)
	}
	// 四盘:RAID1 + RAID5 + RAID10。
	layouts = p.Plans(storage.GoalSingleProtection, members(500, 500, 500, 500))
	if len(layouts) != 3 || layouts[2].Layout != storage.LayoutMDADMRAID10 || layouts[2].UsableBytes != 1000 {
		t.Fatalf("4-disk layouts = %+v", layouts)
	}
	// 五盘:RAID10 不出(非偶数)。
	layouts = p.Plans(storage.GoalSingleProtection, members(500, 500, 500, 500, 500))
	for _, l := range layouts {
		if l.Layout == storage.LayoutMDADMRAID10 {
			t.Fatalf("raid10 must not appear on an odd member count: %+v", layouts)
		}
	}
}

func TestPlannerDualProtectionIsRaid6Only(t *testing.T) {
	var p Planner
	if got := p.Plans(storage.GoalDualProtection, members(500, 500, 500)); got != nil {
		t.Fatalf("3 disks cannot honestly promise dual protection: %+v", got)
	}
	got := p.Plans(storage.GoalDualProtection, members(500, 500, 500, 500, 500))
	if len(got) != 1 || got[0].Layout != storage.LayoutMDADMRAID6 {
		t.Fatalf("5-disk dual layouts = %+v", got)
	}
	if got[0].FaultTolerance != 2 || got[0].UsableBytes != 1500 {
		t.Fatalf("raid6 = %+v", got[0])
	}
}

func TestPlannerCapacityFirstIsRaid0(t *testing.T) {
	var p Planner
	got := p.Plans(storage.GoalCapacityFirst, members(500, 300))
	if len(got) != 1 || got[0].Layout != storage.LayoutMDADMRAID0 || got[0].UsableBytes != 600 {
		t.Fatalf("raid0 = %+v", got)
	}
	var noRedundancy bool
	for _, r := range got[0].Risks {
		if r == storage.RiskNoRedundancy {
			noRedundancy = true
		}
	}
	if !noRedundancy {
		t.Fatalf("raid0 must carry NO_REDUNDANCY: %+v", got[0].Risks)
	}
}

func TestPlannerRefusesTinyMemberSets(t *testing.T) {
	var p Planner
	for _, goal := range []storage.CreationGoal{
		storage.GoalSingleProtection, storage.GoalDualProtection, storage.GoalCapacityFirst,
	} {
		if got := p.Plans(goal, members(500)); got != nil {
			t.Fatalf("%s: single member must plan nothing: %+v", goal, got)
		}
		if got := p.Plans(goal, nil); got != nil {
			t.Fatalf("%s: empty member set must plan nothing: %+v", goal, got)
		}
	}
}
