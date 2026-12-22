package storage

// 冗余规划面钉测(naslo-d3z.3):PlanCreation 对单盘故障保护/双盘故障
// 保护目标折叠在册后端规划器;诚实降级形态逐字保留(无后端/无规划器/
// 观察不完整);成员身份钉扎与风险 token 逐项携带;容量优先目标追加聚合
// 布局(mergerfs 零擦除、逐盘方案不动)。

import (
	"strings"
	"testing"
)

// fakePlanner 是规划端口替身(按词表出固定布局)。
type fakePlanner struct {
	backend    string
	layouts    []RedundantLayout
	calls      int
	lastGoal   CreationGoal
	lastMember []PlanMember
}

// plannerFunc 是函数适配器。
type plannerFunc func(goal CreationGoal, members []PlanMember) []RedundantLayout

func (f plannerFunc) Backend() string { return BackendMDADM }

func (f plannerFunc) Plans(goal CreationGoal, members []PlanMember) []RedundantLayout {
	return f(goal, members)
}

func (f *fakePlanner) Backend() string { return f.backend }

func (f *fakePlanner) Plans(goal CreationGoal, members []PlanMember) []RedundantLayout {
	f.calls++
	f.lastGoal = goal
	f.lastMember = members
	return f.layouts
}

func redundancyScan() *CommittedScan {
	obs := &DeviceObservation{
		ScanID: "devscan-redundancy", Coverage: DeviceCoverageComplete,
		Devices: []ObservedDevice{
			{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 500 << 20},
			{MajorMinor: "8:32", Name: "sdc", DeviceType: "disk", SizeBytes: 300 << 20},
			{MajorMinor: "8:48", Name: "sdd", DeviceType: "disk", SizeBytes: 300 << 20},
		},
	}
	return &CommittedScan{
		ScanID: obs.ScanID, BootID: "boot", Coverage: obs.Coverage,
		Producer: DeviceScanProducer, Judged: JudgeCandidates(obs),
	}
}

func TestRedundantPlanCarriesDomainMinimumForEveryLayout(t *testing.T) {
	want := map[string]int{
		LayoutMDADMRAID0: 2, LayoutMDADMRAID1: 2, LayoutMDADMRAID5: 3,
		LayoutMDADMRAID6: 4, LayoutMDADMRAID10: 4, LayoutLVMLinear: 2,
		LayoutBtrfsRAID1: 2, LayoutBtrfsSingle: 2, LayoutMergerfsAgg: 2,
		LayoutZFSSingle: 1, LayoutZFSMirror: 2, LayoutZFSRAIDZ2: 4,
	}
	for layout, minimum := range want {
		option := redundantOption(RedundantLayout{Layout: layout}, nil)
		if option.MinimumMembers != minimum {
			t.Errorf("layout %s minimumMembers = %d, want %d", layout, option.MinimumMembers, minimum)
		}
	}
}

func TestPlanCreationProtectionGoalFoldsPlanners(t *testing.T) {
	mdadm := &fakePlanner{backend: BackendMDADM, layouts: []RedundantLayout{{
		Backend: BackendMDADM, Layout: LayoutMDADMRAID1,
		UsableBytes: 300 << 20, FaultTolerance: 1,
		Risks: nil,
	}}}
	caps := BackendCapabilities{
		RedundantBackends:  []string{BackendMDADM, BackendBtrfs},
		RedundancyPlanners: []RedundancyPlanner{mdadm},
	}
	plan, err := PlanCreation(GoalSingleProtection, caps, redundancyScan())
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.UnsupportedReason != "" {
		t.Fatalf("supported goal refused: %s", plan.UnsupportedReason)
	}
	if len(plan.Options) != 1 {
		t.Fatalf("options = %+v", plan.Options)
	}
	opt := plan.Options[0]
	if opt.Kind != PlanKindMDADMArray || opt.Backend != BackendMDADM || opt.Layout != LayoutMDADMRAID1 {
		t.Fatalf("option = %+v", opt)
	}
	// 擦除风险由域统一附加;成员身份钉扎逐成员携带(按 major:minor 序)。
	var erased bool
	for _, r := range opt.Risks {
		if r == RiskDataWillBeErased {
			erased = true
		}
	}
	if !erased {
		t.Fatalf("disk-consuming layout must carry DATA_WILL_BE_ERASED: %+v", opt.Risks)
	}
	if strings.Join(opt.MemberMajorMinors, ",") != "8:16,8:32,8:48" {
		t.Fatalf("members = %+v", opt.MemberMajorMinors)
	}
	if len(opt.MemberNames) != 3 || opt.MemberNames[0] != "sdb" {
		t.Fatalf("member names = %+v", opt.MemberNames)
	}
}

// 2026-10-21 设备分类裁决:保护目标的冗余方案对高级类成员一视同仁出
// 方案,成员集含共享访问类设备时方案项携带共享归属确认风险词。
func TestPlanCreationProtectionSharedMemberCarriesOwnershipRisk(t *testing.T) {
	planner := &fakePlanner{backend: BackendMDADM, layouts: []RedundantLayout{{
		Backend: BackendMDADM, Layout: LayoutMDADMRAID1, UsableBytes: 1 << 40,
	}}}
	caps := BackendCapabilities{
		RedundantBackends:  []string{BackendMDADM},
		RedundancyPlanners: []RedundancyPlanner{planner},
	}
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{{
		MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 1 << 40,
		Transport: "iscsi", DeviceClass: DeviceClassAdvanced, SharedAccess: true,
	}, {
		MajorMinor: "8:32", Name: "sdc", DeviceType: "disk", SizeBytes: 1 << 40,
		Transport: "iscsi", DeviceClass: DeviceClassAdvanced, SharedAccess: true,
	}}, nil, nil)
	plan, err := PlanCreation(GoalSingleProtection, caps, scan)
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != "" {
		t.Fatalf("plan = %+v, want a supported goal (classification is not a refusal)", plan)
	}
	if len(plan.Options) != 1 {
		t.Fatalf("options = %+v, want the shared-member option offered", plan.Options)
	}
	hasAdvanced, hasShared := false, false
	for _, r := range plan.Options[0].Risks {
		if r == RiskAdvancedStorageDevice {
			hasAdvanced = true
		}
		if r == RiskSharedDeviceAccess {
			hasShared = true
		}
	}
	if !hasAdvanced || !hasShared {
		t.Fatalf("risks = %v, want both %s and %s", plan.Options[0].Risks,
			RiskAdvancedStorageDevice, RiskSharedDeviceAccess)
	}
}

func TestPlanCreationPlannerUnverifiedBackendIgnored(t *testing.T) {
	// 规划器身份不在 RedundantBackends 里 = 装配错配,不采纳;没有别的
	// 规划器可答 → 保持 GOAL_REDUNDANT_PLANNER_UNAVAILABLE 的诚实签字。
	rogue := &fakePlanner{backend: "zfs", layouts: []RedundantLayout{{
		Backend: "zfs", Layout: "ZFS_MIRROR", UsableBytes: 1, FaultTolerance: 1,
	}}}
	caps := BackendCapabilities{
		RedundantBackends:  []string{BackendMDADM},
		RedundancyPlanners: []RedundancyPlanner{rogue},
	}
	plan, err := PlanCreation(GoalSingleProtection, caps, redundancyScan())
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.UnsupportedReason != ReasonGoalPlannerUnavailable || len(plan.Options) != 0 {
		t.Fatalf("plan = reason %q options %+v", plan.UnsupportedReason, plan.Options)
	}
	if rogue.calls != 0 {
		t.Fatal("undeclared planner must not be consulted")
	}
}

func TestPlanCreationHonestDegradationForms(t *testing.T) {
	scan := redundancyScan()
	// 无在册后端(d3z.1 形态保留)。
	plan, err := PlanCreation(GoalSingleProtection, BackendCapabilities{}, scan)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.UnsupportedReason != ReasonGoalNoRedundantBackend {
		t.Fatalf("no-backend reason = %q", plan.UnsupportedReason)
	}
	// 在册后端、无规划器(d3z.1 形态保留)。
	plan, err = PlanCreation(GoalSingleProtection,
		BackendCapabilities{RedundantBackends: []string{BackendMDADM}}, scan)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.UnsupportedReason != ReasonGoalPlannerUnavailable {
		t.Fatalf("no-planner reason = %q", plan.UnsupportedReason)
	}
	// 规划器在册但观察不完整:不出方案,签字看不全。
	empty := &fakePlanner{backend: BackendMDADM, layouts: nil}
	plan, err = PlanCreation(GoalSingleProtection,
		BackendCapabilities{RedundantBackends: []string{BackendMDADM},
			RedundancyPlanners: []RedundancyPlanner{empty}},
		&CommittedScan{ScanID: "p", Coverage: DeviceCoveragePartial})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.UnsupportedReason != ReasonGoalObservationIncomplete {
		t.Fatalf("incomplete reason = %q", plan.UnsupportedReason)
	}
	if empty.calls != 0 {
		t.Fatal("incomplete observation must not consult planners")
	}
	// 规划器运行了但布局为空(成员不足):目标被支持、无可用对象——空
	// Options 且不签字不支持。
	plan, err = PlanCreation(GoalSingleProtection,
		BackendCapabilities{RedundantBackends: []string{BackendMDADM},
			RedundancyPlanners: []RedundancyPlanner{empty}},
		&CommittedScan{ScanID: "c", Coverage: DeviceCoverageComplete})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.UnsupportedReason != "" || len(plan.Options) != 0 {
		t.Fatalf("planner ran: reason %q options %+v", plan.UnsupportedReason, plan.Options)
	}
}

func TestPlanCreationPlannerSeesMemberSizes(t *testing.T) {
	var seen []PlanMember
	p := plannerFunc(func(goal CreationGoal, members []PlanMember) []RedundantLayout {
		seen = members
		return nil
	})
	_, err := PlanCreation(GoalDualProtection,
		BackendCapabilities{RedundantBackends: []string{BackendMDADM},
			RedundancyPlanners: []RedundancyPlanner{p}},
		redundancyScan())
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(seen) != 3 || seen[0].SizeBytes != 500<<20 {
		t.Fatalf("members = %+v", seen)
	}
}

func TestPlanCreationCapacityFirstAppendsAggregate(t *testing.T) {
	mfs := &fakePlanner{backend: BackendMergerfs, layouts: []RedundantLayout{{
		Backend: BackendMergerfs, Layout: LayoutMergerfsAgg,
		UsableBytes: 0, FaultTolerance: 0, Risks: []string{RiskNoRedundancy},
	}}}
	caps := BackendCapabilities{
		HostFSSingleDisk: true,
		// 格式化动作族健康(naslo-98hg):本测试钉聚合追加,单盘腿照常出。
		HostFSFormats:      []string{DefaultSingleDiskFSType},
		RedundantBackends:  []string{BackendMergerfs},
		RedundancyPlanners: []RedundancyPlanner{mfs},
	}
	plan, err := PlanCreation(GoalCapacityFirst, caps, redundancyScan())
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Options) != 4 { // 三块逐盘方案 + 一条聚合
		t.Fatalf("options = %+v", plan.Options)
	}
	agg := plan.Options[3]
	if agg.Kind != PlanKindMergerfsMount || agg.Layout != LayoutMergerfsAgg {
		t.Fatalf("aggregate = %+v", agg)
	}
	// 零擦除:mergerfs 不携带 DATA_WILL_BE_ERASED,也不钉成员盘。
	for _, r := range agg.Risks {
		if r == RiskDataWillBeErased {
			t.Fatalf("mergerfs erases nothing: %+v", agg.Risks)
		}
	}
	if len(agg.MemberMajorMinors) != 0 {
		t.Fatalf("mergerfs must not pin member disks: %+v", agg.MemberMajorMinors)
	}
	var noRedundancy bool
	for _, r := range agg.Risks {
		if r == RiskNoRedundancy {
			noRedundancy = true
		}
	}
	if !noRedundancy {
		t.Fatalf("aggregate must carry NO_REDUNDANCY: %+v", agg.Risks)
	}
	// 逐盘方案不被聚合影响(单盘字段钉扎仍在)。
	if plan.Options[0].DeviceMajorMinor != "8:16" {
		t.Fatalf("per-disk options must keep their pinning: %+v", plan.Options[0])
	}
}

func TestPlanCreationCapacityFirstIncompleteScanNoAggregate(t *testing.T) {
	mfs := &fakePlanner{backend: BackendMergerfs, layouts: []RedundantLayout{{
		Backend: BackendMergerfs, Layout: LayoutMergerfsAgg, Risks: []string{RiskNoRedundancy},
	}}}
	caps := BackendCapabilities{
		HostFSSingleDisk:   true,
		HostFSFormats:      []string{DefaultSingleDiskFSType},
		RedundantBackends:  []string{BackendMergerfs},
		RedundancyPlanners: []RedundancyPlanner{mfs},
	}
	plan, err := PlanCreation(GoalCapacityFirst, caps,
		&CommittedScan{ScanID: "p", Coverage: DeviceCoveragePartial})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Options) != 0 || plan.UnsupportedReason != ReasonGoalObservationIncomplete {
		t.Fatalf("plan = %+v reason %q", plan.Options, plan.UnsupportedReason)
	}
}

func TestValidateRedundantLayoutVocabulary(t *testing.T) {
	if err := ValidateRedundantLayout(LayoutMDADMRAID1, BackendMDADM, 2); err != nil {
		t.Fatalf("valid layout refused: %v", err)
	}
	if err := ValidateRedundantLayout("NOT_A_LAYOUT", BackendMDADM, 2); err == nil {
		t.Fatal("unknown layout must be typed refusal")
	}
	if err := ValidateRedundantLayout(LayoutBtrfsRAID1, BackendMDADM, 2); err == nil {
		t.Fatal("backend/layout mismatch must be typed refusal")
	}
	if err := ValidateRedundantLayout(LayoutMDADMRAID5, BackendMDADM, 2); err == nil {
		t.Fatal("below minimum members must be typed refusal")
	}
	if err := ValidateRedundantLayout(LayoutMDADMRAID10, BackendMDADM, 3); err == nil {
		t.Fatal("odd raid10 member count must be typed refusal")
	}
	if err := ValidateRedundantLayout(LayoutMDADMRAID10, BackendMDADM, 4); err != nil {
		t.Fatalf("raid10 with 4 members refused: %v", err)
	}
}

func TestRedundantOptionOrderingDeterministic(t *testing.T) {
	members := []PlanMember{
		{MajorMinor: "8:16", SizeBytes: 500 << 20},
		{MajorMinor: "8:32", SizeBytes: 300 << 20},
	}
	opts := []CreationOption{
		redundantOption(RedundantLayout{Backend: BackendMDADM, Layout: LayoutMDADMRAID1,
			UsableBytes: 300 << 20, FaultTolerance: 1}, members),
		redundantOption(RedundantLayout{Backend: BackendMDADM, Layout: LayoutMDADMRAID5,
			UsableBytes: 600 << 20, FaultTolerance: 1, Risks: []string{RiskParityRebuildExposure}}, members),
		redundantOption(RedundantLayout{Backend: BackendLVM, Layout: LayoutLVMLinear,
			UsableBytes: 300 << 20, Risks: []string{RiskNoRedundancy}}, members),
	}
	sortRedundantOptions(opts)
	// 容量降序:RAID5(600M)→ RAID1/LVM(300M,布局词决胜 LVM_LINEAR < MDADM_RAID1)。
	if opts[0].Layout != LayoutMDADMRAID5 {
		t.Fatalf("first = %+v", opts[0])
	}
	if opts[1].Layout != LayoutLVMLinear || opts[2].Layout != LayoutMDADMRAID1 {
		t.Fatalf("tie order = %s, %s", opts[1].Layout, opts[2].Layout)
	}
	// RAID5 携带规划器的重建窗口风险 + 域附加的擦除风险。
	var parity, erased bool
	for _, r := range opts[0].Risks {
		switch r {
		case RiskParityRebuildExposure:
			parity = true
		case RiskDataWillBeErased:
			erased = true
		}
	}
	if !parity || !erased {
		t.Fatalf("raid5 risks = %+v", opts[0].Risks)
	}
}

func TestSnapshotRiskVocabularyPinned(t *testing.T) {
	// SPACE 快照语义差异与 Btrfs 例外的风险 token 逐字钉死(用户指示
	// 2026-10-06:风险呈现不省略)。
	if RiskSnapshotOnFSLayer != "SNAPSHOT_ON_FS_LAYER" ||
		RiskCapacityApproximate != "CAPACITY_APPROXIMATE" ||
		RiskParityRebuildExposure != "PARITY_REBUILD_EXPOSURE" {
		t.Fatal("risk token vocabulary drifted")
	}
	if b, _ := LayoutBackend(LayoutBtrfsSingle); b != BackendBtrfs {
		t.Fatal("layout backend table drifted")
	}
	if !LayoutErasesMembers(LayoutBtrfsSingle) || LayoutErasesMembers(LayoutMergerfsAgg) {
		t.Fatal("layout semantics tables drifted")
	}
}

func TestZFSLayoutVocabularyPinned(t *testing.T) {
	// ZFS 拓扑白名单逐字钉死(naslo-0t4.3):准入 single/mirror/raidz2,
	// 其余(raidz1/raidz3/draid 等)词表外 typed 拒绝;成员下界与擦除语义
	// 与词表同表冻结。
	for layout, want := range map[string]string{
		LayoutZFSSingle: BackendZFS,
		LayoutZFSMirror: BackendZFS,
		LayoutZFSRAIDZ2: BackendZFS,
	} {
		if b, ok := LayoutBackend(layout); !ok || b != want {
			t.Fatalf("LayoutBackend(%q) = %q,%v; want %q", layout, b, ok, want)
		}
		if k := layoutPlanKind(layout); k != PlanKindZFSPool {
			t.Fatalf("layoutPlanKind(%q) = %q; want %q", layout, k, PlanKindZFSPool)
		}
	}
	for _, layout := range []string{"ZFS_RAIDZ1", "ZFS_RAIDZ3", "ZFS_DRAID", "ZFS_STRIPE"} {
		if _, ok := LayoutBackend(layout); ok {
			t.Fatalf("layout %q must stay outside the admitted topology whitelist", layout)
		}
	}
	if n := layoutMinimumMembers[LayoutZFSSingle]; n != 1 {
		t.Fatalf("ZFS_SINGLE minimum members = %d; want 1 (single-disk pool, NO_REDUNDANCY)", n)
	}
	if n := layoutMinimumMembers[LayoutZFSMirror]; n != 2 {
		t.Fatalf("ZFS_MIRROR minimum members = %d; want 2", n)
	}
	if n := layoutMinimumMembers[LayoutZFSRAIDZ2]; n != 4 {
		t.Fatalf("ZFS_RAIDZ2 minimum members = %d; want 4", n)
	}
	if !LayoutErasesMembers(LayoutZFSMirror) || !LayoutErasesMembers(LayoutZFSSingle) {
		t.Fatal("zpool create erases its members; the erase semantics table drifted")
	}
	if err := ValidateRedundantLayout(LayoutZFSMirror, BackendZFS, 1); err == nil {
		t.Fatal("mirror with one member must be a typed layout refusal")
	}
	if err := ValidateRedundantLayout(LayoutZFSRAIDZ2, BackendZFS, 3); err == nil {
		t.Fatal("raidz2 with three members must be a typed layout refusal")
	}
	if err := ValidateRedundantLayout(LayoutZFSRAIDZ2, BackendMDADM, 4); err == nil {
		t.Fatal("zfs layout under another backend must be a typed refusal")
	}
	if err := ValidateRedundantLayout(LayoutZFSSingle, BackendZFS, 1); err != nil {
		t.Fatalf("single-disk pool: %v", err)
	}
}
