package storage

// 目标导向创建的方案展示面钉测(naslo-d3z.1,architecture.md §5.1
// 「普通创建先选择单盘、容量优先、单盘故障保护、双盘故障保护、已有目录,
// 再展示本机支持的实际方案、容量与风险」):
//   - 只有 COMPLETE 扫描上的 ELIGIBLE 判定能成为单盘方案候选——部分扫描
//     证明不了空盘(观察不完整不得当成空盘的方案面投影);
//   - 本机不支持的目标签字声明原因,不伪装能力(诚实降级);
//   - 容量优先不代表有冗余:风险 token 逐项携带。

import (
	"testing"

	"naslo/internal/errs"
)

// goalCaps 是单盘+导入能力已装配、格式化动作族健康(默认文件系统在
// 声明集内)、冗余后端缺席的常见形态。
func goalCaps() BackendCapabilities {
	return BackendCapabilities{
		HostFSSingleDisk: true,
		DirectoryImport:  true,
		HostFSFormats:    []string{DefaultSingleDiskFSType},
	}
}

// goalScan 造两块合格盘 + 一块系统盘 + 一块在用盘的 COMPLETE 扫描。
func goalScan() *CommittedScan {
	devices := []ObservedDevice{
		gateObsDevice("8:32", "sdc", "", "W-32", "S-32", "", 2<<40),
		gateObsDevice("8:16", "sdb", "", "W-16", "S-16", "", 1<<40),
		gateObsDevice("254:1", "sda", "", "W-1", "S-1", "", 1<<40),
		{MajorMinor: "254:2", Name: "sda1", ParentMajorMinor: "254:1",
			DeviceType: "part", SizeBytes: 1 << 40, Fstype: "ext4", UUID: "sys-fs"},
		gateObsDevice("8:48", "sdd", "old-data", "W-48", "S-48", "ext4", 4<<40),
	}
	mounts := []ObservedDeviceMount{{Device: "254:2", MountPoint: "/", Fstype: "ext4"}}
	return gateScan(DeviceCoverageComplete, devices, mounts, []string{})
}

func TestPlanSingleDiskOffersOnlyEligibleDevices(t *testing.T) {
	plan, err := PlanCreation(GoalSingleDisk, goalCaps(), goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if plan.Goal != GoalSingleDisk || plan.UnsupportedReason != "" {
		t.Fatalf("plan = %+v, want supported", plan)
	}
	if plan.Coverage != string(DeviceCoverageComplete) {
		t.Fatalf("coverage echo = %q, want COMPLETE", plan.Coverage)
	}
	if len(plan.Options) != 2 {
		t.Fatalf("options = %+v, want exactly the two eligible disks", plan.Options)
	}
	// 确定序:major:minor 升序(8:16 在 8:32 前)。
	if plan.Options[0].DeviceMajorMinor != "8:16" || plan.Options[1].DeviceMajorMinor != "8:32" {
		t.Fatalf("option order = %s,%s, want 8:16 then 8:32",
			plan.Options[0].DeviceMajorMinor, plan.Options[1].DeviceMajorMinor)
	}
	opt := plan.Options[0]
	if opt.Kind != PlanKindSingleDiskHostFS || opt.FileSystem != DefaultSingleDiskFSType {
		t.Fatalf("option shape = %+v", opt)
	}
	if opt.CapacityBytes != 1<<40 {
		t.Fatalf("capacity = %d, want the observed size", opt.CapacityBytes)
	}
	hasRisks := map[string]bool{}
	for _, r := range opt.Risks {
		hasRisks[r] = true
	}
	if !hasRisks[RiskDataWillBeErased] || !hasRisks[RiskNoRedundancy] {
		t.Fatalf("risks = %v, want %s and %s", opt.Risks, RiskDataWillBeErased, RiskNoRedundancy)
	}
	// 系统盘(254:1)与在用盘(8:48,ext4 签名)绝不出现在方案里。
	for _, opt := range plan.Options {
		if opt.DeviceMajorMinor == "254:1" || opt.DeviceMajorMinor == "8:48" {
			t.Fatalf("non-eligible device %s leaked into the plan", opt.DeviceMajorMinor)
		}
	}
}

func TestPlanCapacityFirstOrdersBySizeDescending(t *testing.T) {
	plan, err := PlanCreation(GoalCapacityFirst, goalCaps(), goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 2 {
		t.Fatalf("options = %+v, want the two eligible disks", plan.Options)
	}
	if plan.Options[0].DeviceMajorMinor != "8:32" || plan.Options[1].DeviceMajorMinor != "8:16" {
		t.Fatalf("capacity-first order = %s,%s, want biggest first",
			plan.Options[0].DeviceMajorMinor, plan.Options[1].DeviceMajorMinor)
	}
	for _, opt := range plan.Options {
		found := false
		for _, r := range opt.Risks {
			if r == RiskNoRedundancy {
				found = true
			}
		}
		if !found {
			t.Fatalf("capacity-first option %s must carry %s (容量优先不代表有冗余)",
				opt.DeviceMajorMinor, RiskNoRedundancy)
		}
	}
}

// 冗余目标:本机没有冗余后端时如实声明不支持,不伪装。
func TestPlanRedundantGoalsUnsupported(t *testing.T) {
	for _, goal := range []CreationGoal{GoalSingleProtection, GoalDualProtection} {
		plan, err := PlanCreation(goal, goalCaps(), goalScan())
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Options) != 0 {
			t.Fatalf("%s: options = %+v, want none", goal, plan.Options)
		}
		if plan.UnsupportedReason != ReasonGoalNoRedundantBackend {
			t.Fatalf("%s: unsupported reason = %q, want %s", goal, plan.UnsupportedReason, ReasonGoalNoRedundantBackend)
		}
	}
	// 声明了后端但本构建没有组合规划器:同样如实声明,不冒充能排。
	caps := goalCaps()
	caps.RedundantBackends = []string{"mdadm", "btrfs"}
	plan, err := PlanCreation(GoalSingleProtection, caps, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != ReasonGoalPlannerUnavailable {
		t.Fatalf("declared backends: reason = %q, want %s", plan.UnsupportedReason, ReasonGoalPlannerUnavailable)
	}
}

func TestPlanExistingDirectory(t *testing.T) {
	plan, err := PlanCreation(GoalExistingDirectory, goalCaps(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 1 || plan.Options[0].Kind != PlanKindImportDirectory {
		t.Fatalf("options = %+v, want the import-directory option", plan.Options)
	}
	for _, r := range plan.Options[0].Risks {
		if r == RiskDataWillBeErased {
			t.Fatalf("import must not carry an erase risk (导入不移动不格式化)")
		}
	}
	// 能力未装配:如实声明。
	plan, err = PlanCreation(GoalExistingDirectory, BackendCapabilities{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != ReasonGoalNoDirectoryImport || len(plan.Options) != 0 {
		t.Fatalf("plan = %+v, want unsupported with %s", plan, ReasonGoalNoDirectoryImport)
	}
}

// 观察不完整不得当成空盘:PARTIAL/FAILED/nil 扫描下不出任何"空白盘"
// 方案,原因如实(OBSERVATION_INCOMPLETE),系统盘等正向排除照常展示。
func TestPlanRefusesBlankDiskGoalsOnIncompleteObservation(t *testing.T) {
	partial := gateScan(DeviceCoveragePartial, []ObservedDevice{blankTank()}, nil, nil)
	for _, goal := range []CreationGoal{GoalSingleDisk, GoalCapacityFirst} {
		for name, scan := range map[string]*CommittedScan{
			"nil scan":     nil,
			"partial scan": partial,
		} {
			plan, err := PlanCreation(goal, goalCaps(), scan)
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Options) != 0 {
				t.Fatalf("%s/%s: options = %+v, want none from an incomplete observation", goal, name, plan.Options)
			}
			if plan.UnsupportedReason != ReasonGoalObservationIncomplete {
				t.Fatalf("%s/%s: reason = %q, want %s", goal, name, plan.UnsupportedReason, ReasonGoalObservationIncomplete)
			}
		}
	}
	// 能力缺席(未装配单盘后端)同样如实。
	plan, err := PlanCreation(GoalSingleDisk, BackendCapabilities{}, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != ReasonGoalNoSingleDiskBackend {
		t.Fatalf("reason = %q, want %s", plan.UnsupportedReason, ReasonGoalNoSingleDiskBackend)
	}
}

// COMPLETE 扫描但没有合格盘:方案为空、无目标级 unsupported(目标被
// 支持,只是此刻没有可用盘)。
func TestPlanSingleDiskNoEligibleDevices(t *testing.T) {
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"8:16"})
	plan, err := PlanCreation(GoalSingleDisk, goalCaps(), scan)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 0 || plan.UnsupportedReason != "" {
		t.Fatalf("plan = %+v, want empty options with no goal-level unsupported", plan)
	}
}

// 2026-10-21 设备分类裁决:分类是呈现与路由词,不是拒绝条件——高级类
// 设备照常成为单盘方案候选,方案项携带高级授权风险词;标准类不带。
func TestPlanSingleDiskAdvancedDeviceCarriesAuthorizationRisk(t *testing.T) {
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{{
		MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 1 << 40,
		UUID: "", Fstype: "", Transport: "usb", DeviceClass: DeviceClassAdvanced,
	}}, nil, nil)
	plan, err := PlanCreation(GoalSingleDisk, goalCaps(), scan)
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != "" {
		t.Fatalf("plan = %+v, want a supported goal (classification is not a refusal)", plan)
	}
	if len(plan.Options) != 1 {
		t.Fatalf("options = %+v, want the advanced-class disk offered", plan.Options)
	}
	found := false
	for _, r := range plan.Options[0].Risks {
		if r == RiskAdvancedStorageDevice {
			found = true
		}
	}
	if !found {
		t.Fatalf("risks = %v, want %s on the advanced-class option", plan.Options[0].Risks, RiskAdvancedStorageDevice)
	}
}

func TestPlanSingleDiskStandardDeviceCarriesNoAuthorizationRisk(t *testing.T) {
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{{
		MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 1 << 40,
		UUID: "", Fstype: "", Transport: "sata", DeviceClass: DeviceClassStandard,
	}}, nil, nil)
	plan, err := PlanCreation(GoalSingleDisk, goalCaps(), scan)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 1 {
		t.Fatalf("options = %+v, want the standard disk offered", plan.Options)
	}
	for _, r := range plan.Options[0].Risks {
		if r == RiskAdvancedStorageDevice || r == RiskSharedDeviceAccess {
			t.Fatalf("standard-class option carries authorization risk %s: %v", r, plan.Options[0].Risks)
		}
	}
}

// 格式化能力闸(naslo-98hg):本机格式化动作族声明集吃不下单盘选项的
// 拟格式化文件系统时,选项如实缺席并签字 GOAL_FORMAT_CAPABILITY_ABSENT
// ——方案面不出执行必拒的选项;容量优先的聚合布局照常作答(单盘腿缺席
// 不绑架整个目标),没有聚合可答时才以同一原因签字。
func TestPlanFormatCapabilityAbsent(t *testing.T) {
	absent := goalCaps()
	absent.HostFSFormats = nil
	plan, err := PlanCreation(GoalSingleDisk, absent, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 0 || plan.UnsupportedReason != ReasonGoalFormatCapabilityAbsent {
		t.Fatalf("plan = %+v, want empty options with %s", plan, ReasonGoalFormatCapabilityAbsent)
	}
	// 声明集非空但吃不下默认文件系统(只有 xfs):同样缺席。
	partial := goalCaps()
	partial.HostFSFormats = []string{"xfs"}
	plan, err = PlanCreation(GoalSingleDisk, partial, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 0 || plan.UnsupportedReason != ReasonGoalFormatCapabilityAbsent {
		t.Fatalf("plan = %+v, want the same signature when ext4 is not covered", plan)
	}
	// 容量优先:btrfs 聚合照常作答(单盘腿缺席,目标不被绑架)。
	btrfsOnly := absent
	btrfsOnly.RedundantBackends = []string{BackendBtrfs}
	btrfsOnly.RedundancyPlanners = []RedundancyPlanner{&fakePlanner{
		backend: BackendBtrfs,
		layouts: []RedundantLayout{{Backend: BackendBtrfs, Layout: LayoutBtrfsRAID1, FaultTolerance: 1}},
	}}
	plan, err = PlanCreation(GoalCapacityFirst, btrfsOnly, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != "" || len(plan.Options) != 1 || plan.Options[0].Layout != LayoutBtrfsRAID1 {
		t.Fatalf("plan = %+v, want the aggregate answer with no goal-level signature", plan)
	}
	// 容量优先且没有聚合可答:同一原因签字,不冒充"没有可用盘"。
	plan, err = PlanCreation(GoalCapacityFirst, absent, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 0 || plan.UnsupportedReason != ReasonGoalFormatCapabilityAbsent {
		t.Fatalf("plan = %+v, want %s when neither leg can answer", plan, ReasonGoalFormatCapabilityAbsent)
	}
	// 观察不完整的签字优先于能力签字:看不全就是看不全,能力词不遮蔽它。
	plan, err = PlanCreation(GoalSingleDisk, absent, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != ReasonGoalObservationIncomplete {
		t.Fatalf("reason = %q, want %s (incomplete observation stays the signature)", plan.UnsupportedReason, ReasonGoalObservationIncomplete)
	}
}

// 探测失灵与能力缺席分词(naslo-6rak):能力证据通道读取失败时,声明集
// 为空是「判不了」不是「判了没有」——单盘腿签字 GOAL_FORMAT_PROBE_
// UNAVAILABLE(结果不明,等依赖恢复后重观察),绝不折成 GOAL_FORMAT_
// CAPABILITY_ABSENT(对机器事实的确定性否定)。机器工具在位而 helper
// 探测瞬断时,「本机不支持该目标」是假话(纪律 5:typed 拒绝带原因;
// 三态:结果不明先观察)。VM 实机钉(NASDISK 盘 nas-a 2026-10-09):
// helper 停止时单盘方案逐字签字旧 token 且冗余面只剩 btrfs——本测把
// 「判不了」钉在它自己的词上。
func TestPlanFormatProbeUnavailable(t *testing.T) {
	unproven := goalCaps()
	unproven.HostFSFormats = nil
	unproven.FormatProbeUnavailable = true

	// 单盘:签字探测不可用,不是能力缺席。
	plan, err := PlanCreation(GoalSingleDisk, unproven, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 0 || plan.UnsupportedReason != ReasonGoalFormatProbeUnavailable {
		t.Fatalf("plan = %+v, want empty options with %s", plan, ReasonGoalFormatProbeUnavailable)
	}
	// 容量优先且没有聚合可答:同一分词(单盘腿的探测事实不被聚合缺席
	// 顶包)。
	plan, err = PlanCreation(GoalCapacityFirst, unproven, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 0 || plan.UnsupportedReason != ReasonGoalFormatProbeUnavailable {
		t.Fatalf("plan = %+v, want %s when neither leg can answer", plan, ReasonGoalFormatProbeUnavailable)
	}
	// 容量优先且 btrfs 聚合在册:聚合照常作答,探测词不绑架整个目标
	// (与能力缺席同构;VM 实证该形态正是票报现场:冗余面只剩 btrfs)。
	btrfsOnly := unproven
	btrfsOnly.RedundantBackends = []string{BackendBtrfs}
	btrfsOnly.RedundancyPlanners = []RedundancyPlanner{&fakePlanner{
		backend: BackendBtrfs,
		layouts: []RedundantLayout{{Backend: BackendBtrfs, Layout: LayoutBtrfsRAID1, FaultTolerance: 1}},
	}}
	plan, err = PlanCreation(GoalCapacityFirst, btrfsOnly, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != "" || len(plan.Options) != 1 || plan.Options[0].Layout != LayoutBtrfsRAID1 {
		t.Fatalf("plan = %+v, want the aggregate answer with no goal-level signature", plan)
	}
	// 观察不完整仍优先:看不全就是看不全,探测词不遮蔽观察词。
	plan, err = PlanCreation(GoalSingleDisk, unproven, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != ReasonGoalObservationIncomplete {
		t.Fatalf("reason = %q, want %s (incomplete observation stays the signature)",
			plan.UnsupportedReason, ReasonGoalObservationIncomplete)
	}
	// 声明集非空时修饰位失义:探测位不翻转已证明的能力。
	healthy := goalCaps()
	healthy.FormatProbeUnavailable = true
	plan, err = PlanCreation(GoalSingleDisk, healthy, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 2 || plan.UnsupportedReason != "" {
		t.Fatalf("plan = %+v, want the healthy single-disk answer (probe bit never overrides a proven set)", plan)
	}
}

// 探测失灵在冗余腿的分词(naslo-amp8,6rak 裁决在冗余腿兑现):helper
// 探测失败时,装配层 declare 经同一失灵通道把冗余后端整体静默抑制——
// mdadm/lvm 因格式化动作族空、btrfs 因聚合受控类读不出,RedundantBackends
// 全空,caps 只剩 FormatProbeUnavailable 在场。保护目标此刻签「判不了」
// (GOAL_FORMAT_PROBE_UNAVAILABLE),不签「本机没有冗余后端」的确定性
// 否定——仅 mdadm 在册的宿主 helper 停摆时,「单盘故障保护本机不支持」
// 是假话。fail-closed 不变:方案仍为零,通道恢复后方案面如实恢复。
func TestPlanRedundantLegFormatProbeUnavailable(t *testing.T) {
	// 装配层探测失败的真实形状(declare 全抑制):后端与规划器双空集。
	unproven := goalCaps()
	unproven.HostFSFormats = nil
	unproven.FormatProbeUnavailable = true
	for _, goal := range []CreationGoal{GoalSingleProtection, GoalDualProtection} {
		plan, err := PlanCreation(goal, unproven, goalScan())
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Options) != 0 || plan.UnsupportedReason != ReasonGoalFormatProbeUnavailable {
			t.Fatalf("%s: plan = %+v, want empty options with %s, got deterministic negative %q",
				goal, plan, ReasonGoalFormatProbeUnavailable, plan.UnsupportedReason)
		}
	}
	// planRedundancy 的规划器缺席出口同一分词:探测位在场时,「没有规划器
	// 可答」同样不得签成确定性否定(探测失灵永不折成本机不支持)。
	mismatched := unproven
	mismatched.RedundantBackends = []string{BackendMDADM}
	plan, err := PlanCreation(GoalSingleProtection, mismatched, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 0 || plan.UnsupportedReason != ReasonGoalFormatProbeUnavailable {
		t.Fatalf("plan = %+v, want %s over the planner-unavailable negative", plan, ReasonGoalFormatProbeUnavailable)
	}
	// 探测位缺席:两个确定性否定词形原样保留(d3z.1 语义零漂移)。
	proven := goalCaps()
	plan, err = PlanCreation(GoalSingleProtection, proven, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != ReasonGoalNoRedundantBackend {
		t.Fatalf("reason = %q, want %s (bit clear keeps the deterministic negative)",
			plan.UnsupportedReason, ReasonGoalNoRedundantBackend)
	}
	proven.RedundantBackends = []string{BackendMDADM}
	plan, err = PlanCreation(GoalSingleProtection, proven, goalScan())
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != ReasonGoalPlannerUnavailable {
		t.Fatalf("reason = %q, want %s (bit clear keeps d3z.1 semantics)",
			plan.UnsupportedReason, ReasonGoalPlannerUnavailable)
	}
}

func TestPlanGoalVocabulary(t *testing.T) {
	for _, goal := range []CreationGoal{"", "RAID10", "single disk"} {
		if _, err := PlanCreation(goal, goalCaps(), goalScan()); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("goal %q: err = %v, want SCHEMA_INVALID", goal, err)
		}
	}
}

// REMOTE_MOUNT 是词表内产品目标(naslo-d3z.4):未装配=诚实签字
// GOAL_NO_REMOTE_MOUNT_BACKEND,已装配=IMPORT_REMOTE_MOUNT 方案——
// 不得被词表闸掐成 SCHEMA_INVALID(修前红:词表漏项让远程挂载目标
// 死在入口,switch 分支与报错文案自相矛盾)。
func TestPlanRemoteMountGoal(t *testing.T) {
	plan, err := PlanCreation(GoalRemoteMount, goalCaps(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.UnsupportedReason != ReasonGoalNoRemoteMountBackend || len(plan.Options) != 0 {
		t.Fatalf("unwired: plan = %+v, want unsupported with %s", plan, ReasonGoalNoRemoteMountBackend)
	}
	caps := goalCaps()
	caps.RemoteMount = true
	plan, err = PlanCreation(GoalRemoteMount, caps, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 1 || plan.Options[0].Kind != PlanKindRemoteMountImport {
		t.Fatalf("wired: options = %+v, want one %s option", plan.Options, PlanKindRemoteMountImport)
	}
	if len(plan.Options[0].Risks) == 0 {
		t.Fatalf("remote-mount option must carry its risks (远端不可用风险随方案呈现)")
	}
}
