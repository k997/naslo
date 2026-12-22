package zfs

import (
	"testing"

	storage "naslo/internal/domain/storage"
)

func members(n int, size int64) []storage.PlanMember {
	out := make([]storage.PlanMember, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, storage.PlanMember{MajorMinor: fmtSprint(i), Name: "d", SizeBytes: size})
	}
	return out
}

func fmtSprint(i int) string {
	return string(rune('0' + i))
}

func TestPlannerBackendIdentity(t *testing.T) {
	if got := (Planner{}).Backend(); got != storage.BackendZFS {
		t.Fatalf("Backend() = %q; want %q", got, storage.BackendZFS)
	}
}

func TestPlannerWhitelistedTopologies(t *testing.T) {
	p := Planner{}
	single := p.Plans(storage.GoalCapacityFirst, members(1, 8<<30))
	if len(single) != 1 || single[0].Layout != storage.LayoutZFSSingle ||
		single[0].FaultTolerance != 0 || single[0].UsableBytes != 8<<30 {
		t.Fatalf("capacity-first on one member = %+v", single)
	}
	for _, r := range single[0].Risks {
		if r != storage.RiskNoRedundancy {
			t.Fatalf("single pool risks = %+v; want NO_REDUNDANCY", single[0].Risks)
		}
	}

	mirror := p.Plans(storage.GoalSingleProtection, members(2, 8<<30))
	if len(mirror) != 1 || mirror[0].Layout != storage.LayoutZFSMirror ||
		mirror[0].FaultTolerance != 1 || mirror[0].UsableBytes != 8<<30 {
		t.Fatalf("single-protection on two members = %+v", mirror)
	}

	raidz2 := p.Plans(storage.GoalDualProtection, members(4, 8<<30))
	if len(raidz2) != 1 || raidz2[0].Layout != storage.LayoutZFSRAIDZ2 ||
		raidz2[0].FaultTolerance != 2 || raidz2[0].UsableBytes != 16<<30 {
		t.Fatalf("dual-protection on four members = %+v", raidz2)
	}
	hasParity := false
	for _, r := range raidz2[0].Risks {
		if r == storage.RiskParityRebuildExposure {
			hasParity = true
		}
	}
	if !hasParity {
		t.Fatalf("raidz2 risks = %+v; want PARITY_REBUILD_EXPOSURE", raidz2[0].Risks)
	}
}

func TestPlannerHonestEmptySets(t *testing.T) {
	p := Planner{}
	// 单盘不出保护布局;三盘不出双盘保护;多盘不出容量优先条带(白名单外)。
	if got := p.Plans(storage.GoalSingleProtection, members(1, 8<<30)); got != nil {
		t.Fatalf("single-protection on one member = %+v; want nil", got)
	}
	if got := p.Plans(storage.GoalDualProtection, members(3, 8<<30)); got != nil {
		t.Fatalf("dual-protection on three members = %+v; want nil", got)
	}
	if got := p.Plans(storage.GoalCapacityFirst, members(2, 8<<30)); got != nil {
		t.Fatalf("capacity-first on two members = %+v; want nil (striped pools are outside the topology whitelist)", got)
	}
	if got := p.Plans(storage.GoalCapacityFirst, members(0, 8<<30)); got != nil {
		t.Fatalf("capacity-first on zero members = %+v; want nil", got)
	}
	// 异构盘:容量以最小盘为承诺。
	hybrid := []storage.PlanMember{
		{MajorMinor: "8:0", SizeBytes: 4 << 30},
		{MajorMinor: "8:16", SizeBytes: 9 << 30},
	}
	got := p.Plans(storage.GoalSingleProtection, hybrid)
	if len(got) != 1 || got[0].UsableBytes != 4<<30 {
		t.Fatalf("heterogeneous mirror usable = %+v; want min-size promise", got)
	}
}
