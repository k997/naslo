package storage

// 目标导向创建的方案展示面(naslo-d3z.1,architecture.md §5.1):普通创建
// 先选择「单盘、容量优先、单盘故障保护、双盘故障保护、已有目录、远程挂载」,
// 再展示本机支持的实际方案、容量与风险。远程挂载分支的后端实现是
// internal/providers/remotemount(naslo-d3z.4)。
//
// 职责边界:本文件是纯展示判定——它只把「用户目标 × 本机真实能力 × 最新
// 一次设备观察」折叠成方案清单,从不创建资源、从不授权任何动作、从不
// 替用户选择方案(§4.1:发现是只读建议)。执行在 create_disk.go,两者
// 之间隔着执行时的安全重核(闸对最新观察重新判定,方案面不是授权)。
//
// 诚实降级纪律(纪律 5/7):
//   - 只有 COMPLETE 扫描上的 ELIGIBLE 判定能成为"空白盘"方案候选——
//     PARTIAL/FAILED 扫描证明不了空盘,本机此刻"看不全"就如实说看不全
//     (ReasonGoalObservationIncomplete),绝不拿半张清单冒充完整;
//   - 冗余目标(mdadm/btrfs/ZFS 级单盘/双盘故障保护)在本构建没有可用的
//     后端 Provider,方案面签字声明不支持(ReasonGoalNoRedundantBackend),
//     不伪装容量承诺;容量优先不代表有冗余(RiskNoRedundancy 逐项携带),
//     冗余不代替备份;
//   - 能力声明(BackendCapabilities)由装配层供给:零值 = 什么都没装配,
//     全部目标如实不支持——能力不完整就声明,不静默降级(纪律 7);
//   - 格式化能力(HostFSFormats,naslo-98hg)是执行端动作族实际注册集
//     的同源声明:声明集吃不下单盘选项的拟格式化文件系统时,选项如实
//     缺席并签字 GOAL_FORMAT_CAPABILITY_ABSENT——方案面不出执行必拒
//     的选项,执行端 typed 拒绝语义不变(纪律 5)。探测通道失灵(naslo-
//     6rak)是另一件事:声明集为空但探测不可用(FormatProbeUnavailable)
//     时签字 GOAL_FORMAT_PROBE_UNAVAILABLE——「判不了」不是「判了没有」,
//     探测失灵永不折成本机不支持(三态纪律)。
//
// 零 IO:输入只有能力声明与一笔已结算扫描(新鲜度是调用方经
// DeviceScanCoordinator.EnsureFresh 的预算),输出只有方案事实。

import (
	"slices"
	"sort"

	"naslo/internal/errs"
)

// CreationGoal 是普通创建的产品目标(§5.1 目标词表,冻结字符串)。
type CreationGoal string

const (
	GoalSingleDisk        CreationGoal = "SINGLE_DISK"            // 单盘存储
	GoalCapacityFirst     CreationGoal = "CAPACITY_FIRST"         // 最大化容量
	GoalSingleProtection  CreationGoal = "SINGLE_DISK_PROTECTION" // 单盘故障保护
	GoalDualProtection    CreationGoal = "DUAL_DISK_PROTECTION"   // 双盘故障保护
	GoalExistingDirectory CreationGoal = "EXISTING_DIRECTORY"     // 使用已有目录
	GoalRemoteMount       CreationGoal = "REMOTE_MOUNT"           // 远程挂载导入(naslo-d3z.4)
)

// goalVocabulary 冻结目标词表;未知值 typed SCHEMA_INVALID。
var goalVocabulary = map[CreationGoal]bool{
	GoalSingleDisk: true, GoalCapacityFirst: true,
	GoalSingleProtection: true, GoalDualProtection: true,
	GoalExistingDirectory: true, GoalRemoteMount: true,
}

// 方案种类(CreationOption.Kind,冻结字符串)。
const (
	// PlanKindSingleDiskHostFS:单盘空间,宿主文件系统与挂载能力
	// (§5.1「创建单盘空间时使用宿主文件系统与挂载能力」;执行面
	// create_disk.go)。
	PlanKindSingleDiskHostFS = "SINGLE_DISK_HOST_FS"
	// PlanKindImportDirectory:已有目录导入(既有 fslocal 导入面,
	// 不移动、不重格式化、不重挂载)。
	PlanKindImportDirectory = "IMPORT_DIRECTORY"
	// PlanKindRemoteMountImport:远程挂载导入(naslo-d3z.4,§5.1
	// 「NFS/CIFS 等远程挂载:使用宿主挂载机制与凭据;远端身份、断连和
	// 重连单独观察」;执行面 internal/providers/remotemount,本机不建
	// 磁盘、不格式化任何东西)。
	PlanKindRemoteMountImport = "IMPORT_REMOTE_MOUNT"
)

// 单盘方案的拟格式化文件系统默认值:fstab 封闭词表内、签名可解释、
// mkfs 工具面 ubiquitous。拟用别的类型由高级模式显式指定(词表闸在
// create_disk.go 的请求校验,helper.FstabFSTypeAllowed + 盲挂词表)。
const DefaultSingleDiskFSType = "ext4"

// ProviderSingleDisk 是 NAS 创建的单盘空间在后端绑定行上的 Provider
// 实例身份(§3.2 后端绑定词汇;与导入面 fslocal 同一拼写空间)。
const ProviderSingleDisk = "single-disk"

// 风险 token(CreationOption.Risks,冻结字符串;逐字上屏)。
const (
	// RiskDataWillBeErased:执行将格式化目标盘,盘上现有数据不可恢复。
	RiskDataWillBeErased = "DATA_WILL_BE_ERASED"
	// RiskNoRedundancy:容量优先不代表有冗余;冗余不代替备份(§5.1)。
	RiskNoRedundancy = "NO_REDUNDANCY"
	// RiskRemoteUnavailability:远程挂载空间随远端与网络可用性起伏,
	// 断连/重连单独观察(§5.1;可用 ≠ 已挂载,已挂载 ≠ 可达)。
	RiskRemoteUnavailability = "REMOTE_UNAVAILABLE"
)

// 目标级不支持原因(CreationPlan.UnsupportedReason,冻结字符串)。
const (
	// ReasonGoalObservationIncomplete:观察不完整(nil/PARTIAL/FAILED
	// 扫描)——空白盘目标如实声明"看不全",不出任何候选。
	ReasonGoalObservationIncomplete = "GOAL_OBSERVATION_INCOMPLETE"
	// ReasonGoalNoSingleDiskBackend:本机未装配单盘(宿主文件系统+挂载)
	// 创建链。
	ReasonGoalNoSingleDiskBackend = "GOAL_NO_SINGLE_DISK_BACKEND"
	// ReasonGoalNoRedundantBackend:本机没有可用的冗余后端 Provider。
	ReasonGoalNoRedundantBackend = "GOAL_NO_REDUNDANT_BACKEND"
	// ReasonGoalPlannerUnavailable:冗余后端在册但本构建没有组合规划器
	// (诚实降级:有后端不等于能排方案)。
	ReasonGoalPlannerUnavailable = "GOAL_REDUNDANT_PLANNER_UNAVAILABLE"
	// ReasonGoalNoDirectoryImport:本机未装配已有目录导入面。
	ReasonGoalNoDirectoryImport = "GOAL_NO_DIRECTORY_IMPORT"
	// ReasonGoalNoRemoteMountBackend:本机未装配远程挂载(NFS/CIFS)
	// Provider(naslo-d3z.4)。
	ReasonGoalNoRemoteMountBackend = "GOAL_NO_REMOTE_MOUNT_BACKEND"
	// ReasonGoalFormatCapabilityAbsent:单盘创建链在册,但本机格式化动作
	// 族此刻证明不了可执行(声明集为空或默认文件系统不在其中)——方案面
	// 不出执行必拒的单盘选项,签字说明格式化能力缺席(naslo-98hg;依赖
	// 恢复后方案面如实恢复,执行端 fail-closed 语义不变)。这是对机器
	// 事实的确定性否定,只用于「探测成功且答案是没有」。
	ReasonGoalFormatCapabilityAbsent = "GOAL_FORMAT_CAPABILITY_ABSENT"
	// ReasonGoalFormatProbeUnavailable:格式化能力证据通道此刻读取失败
	// (能力探测依赖缺席/失联,naslo-6rak)——声明集为空是「判不了」,
	// 不是「判了没有」:绝不定性为机器不支持(三态纪律:探测失灵先
	// 观察,不折成能力否定)。与 GOAL_FORMAT_CAPABILITY_ABSENT 分词是
	// 本票的裁决:工具在位而探测瞬断时,「本机不支持该目标」是假话。
	ReasonGoalFormatProbeUnavailable = "GOAL_FORMAT_PROBE_UNAVAILABLE"
)

// BackendCapabilities 是装配层声明"本机真实可用"的能力面。零值 =
// 什么都没装配(全部目标如实不支持);RedundantBackends 只列真实存在
// 的后端 Provider(mdadm/btrfs/ZFS),它声明能力,不冒充实现。
type BackendCapabilities struct {
	// HostFSSingleDisk:单盘创建链(格式化效应端口 + 挂载面)已装配。
	HostFSSingleDisk bool
	// DirectoryImport:已有目录导入面(fslocal)已装配。
	DirectoryImport bool
	// RedundantBackends 列出本机真实可用的冗余后端身份("mdadm"、"lvm"、
	// "btrfs"、"mergerfs";naslo-d3z.3 起有后端实现)。空集 = 全部冗余
	// 目标如实 GOAL_NO_REDUNDANT_BACKEND。
	RedundantBackends []string
	// RedundancyPlanners 是在册后端的规划器(naslo-d3z.3,create_redundancy.go)。
	// 规划器身份必须同时出现在 RedundantBackends 里才被采纳——能力声明与
	// 规划器双确认。空 = 后端在册而 GOAL_REDUNDANT_PLANNER_UNAVAILABLE(d3z.1
	// 语义保留)。
	RedundancyPlanners []RedundancyPlanner
	// RemoteMount:远程挂载导入面(internal/providers/remotemount 的
	// mount.nfs/mount.cifs 命令类)已装配(naslo-d3z.4)。
	RemoteMount bool
	// HostFSFormats 列出本机格式化动作族(helper disk.format.<fs>)此刻
	// 实际注册的文件系统集(naslo-98hg):mkfs/blkid 工具缺席的动作在
	// helper 侧根本不注册,因此不在集合里——空集 = 格式化能力缺席,如实
	// 声明,不冒充 mkfs 在位。单盘方案只出 FileSystem 落在本集合内的
	// 选项;块设备冗余后端(mdadm/LVM)的上层格式化走同一动作族,集合为
	// 空时它们的创建链必拒,装配层对它们的声明随之缺席。声明事实与执行
	// 端实际注册同源(装配层经 helper 内省面现取),执行端 typed 拒绝
	// 语义不变(纪律 5:fail-closed 不降)。
	HostFSFormats []string
	// FormatProbeUnavailable 是 HostFSFormats 的三态修饰(naslo-6rak):
	// 真 = 能力探测通道此刻读取失败,声明集为空是「判不了」而不是
	// 「判了没有」。方案面据此把单盘腿的签字从 GOAL_FORMAT_CAPABILITY_
	// ABSENT(确定性否定)换成 GOAL_FORMAT_PROBE_UNAVAILABLE(结果不明,
	// 等依赖恢复后重观察)——探测失灵永不读成机器不支持。冗余后端的
	// 抑制语义不变:mdadm/LVM 的创建链此刻经同一失灵通道,仍不出执行
	// 必拒的方案;通道恢复后方案面如实恢复。
	FormatProbeUnavailable bool
}

// CreationOption 是方案清单里的一项实际可用方案:技术结构、容量、风险。
type CreationOption struct {
	// Kind 是方案种类(PlanKind* 冻结词汇)。
	Kind string `json:"kind"`
	// DeviceMajorMinor / DeviceName 是候选盘的 boot 期内核身份与名字
	// (名字是别名,仅展示;执行面按 MajorMinor+强字段重核)。
	DeviceMajorMinor string `json:"deviceMajorMinor,omitempty"`
	DeviceName       string `json:"deviceName,omitempty"`
	// CapacityBytes 是观察到的盘容量(未观察到容量的盘判 UNKNOWN,
	// 永不出现在候选里)。
	CapacityBytes int64 `json:"capacityBytes,omitempty"`
	// FileSystem 是拟格式化文件系统(单盘方案;fstab 封闭词表内)。
	FileSystem string `json:"fileSystem,omitempty"`
	// Risks 是逐项风险 token(Risk* 冻结词汇)。
	Risks []string `json:"risks,omitempty"`
	// Backend / Layout / UsableBytes 是冗余方案字段(naslo-d3z.3;
	// create_redundancy.go 词表)。UsableBytes=0 = 方案面不承诺容量
	// (mergerfs 聚合:容量取决于执行时选定的分支,不冒充)。
	Backend     string `json:"backend,omitempty"`
	Layout      string `json:"layout,omitempty"`
	UsableBytes int64  `json:"usableBytes,omitempty"`
	// MinimumMembers is the domain's layout gate, carried with the plan so
	// clients can mirror the exact server decision without maintaining a
	// second layout-count table.
	MinimumMembers int `json:"minimumMembers,omitempty"`
	// MemberMajorMinors / MemberNames 是成员盘身份钉扎(boot 期内核身份
	// 逐成员;只在布局消费磁盘时携带——mergerfs 聚合既有目录,不钉盘)。
	MemberMajorMinors []string `json:"memberMajorMinors,omitempty"`
	MemberNames       []string `json:"memberNames,omitempty"`
}

// CreationPlan 是一次目标方案展示的输出:本机支持的实际方案、容量与
// 风险;目标被本机拒绝时 UnsupportedReason 签字原因。Options 为空且
// UnsupportedReason 为空 = 目标被支持、但最新观察里没有可用对象。
type CreationPlan struct {
	Goal CreationGoal `json:"goal"`
	// Coverage 回显方案依据的扫描覆盖("NONE" = 无扫描输入)。
	Coverage string `json:"coverage"`
	// Options 是本机支持的实际方案(确定序;空集如实呈现)。
	Options []CreationOption `json:"options"`
	// UnsupportedReason 非空 = 本机不支持该目标,原因 token 逐字上屏。
	UnsupportedReason string `json:"unsupportedReason,omitempty"`
}

// PlanCreation 折叠「目标 × 能力 × 最新扫描」为方案展示。纯函数:零 IO,
// 同输入恒同输出;它从不创建资源,方案不是授权(执行面闸重核)。
func PlanCreation(goal CreationGoal, caps BackendCapabilities, scan *CommittedScan) (CreationPlan, error) {
	if !goalVocabulary[goal] {
		return CreationPlan{}, errs.E(errs.CodeSchemaInvalid,
			"creation goal is not in the product vocabulary (SINGLE_DISK/CAPACITY_FIRST/SINGLE_DISK_PROTECTION/DUAL_DISK_PROTECTION/EXISTING_DIRECTORY/REMOTE_MOUNT)",
			"field", "goal", "goal", string(goal))
	}
	plan := CreationPlan{Goal: goal, Coverage: "NONE"}
	if scan != nil {
		plan.Coverage = string(scan.Coverage)
	}
	switch goal {
	case GoalSingleDisk, GoalCapacityFirst:
		if !caps.HostFSSingleDisk {
			plan.UnsupportedReason = ReasonGoalNoSingleDiskBackend
			return plan, nil
		}
		eligible := eligibleDevices(scan)
		if eligible == nil {
			// scan 为 nil 或覆盖不完整:空白盘目标如实声明看不全。
			plan.UnsupportedReason = ReasonGoalObservationIncomplete
			return plan, nil
		}
		// 格式化能力闸(naslo-98hg):单盘选项的拟格式化文件系统不在本机
		// 动作族声明集内时不出——方案面不出执行必拒的选项(纪律 5/7)。
		// 纯单盘目标签字格式化能力缺席;容量优先仍 owed 聚合布局一个答案
		// (btrfs/聚合后端可能照常可交付),单盘腿如实缺席。
		// 签字分词(naslo-6rak):探测通道失灵(判不了)与真实能力缺席
		// (判了没有)是两个事实,各签各的——探测失灵永不读成「本机
		// 不支持」。
		fsCovered := singleDiskFSCovered(caps)
		if fsCovered {
			plan.Options = singleDiskOptions(goal, eligible)
		}
		if goal == GoalCapacityFirst && len(caps.RedundantBackends) > 0 {
			// 容量优先的聚合布局(mergerfs 聚合既有目录等,不擦盘、无冗余):
			// 追加到逐盘方案之后,风险逐项携带(d3z.3)。
			appendAggregateOptions(&plan, caps, scan)
		}
		if !fsCovered && len(plan.Options) == 0 {
			if caps.FormatProbeUnavailable {
				plan.UnsupportedReason = ReasonGoalFormatProbeUnavailable
			} else {
				plan.UnsupportedReason = ReasonGoalFormatCapabilityAbsent
			}
		}
		return plan, nil
	case GoalSingleProtection, GoalDualProtection:
		if len(caps.RedundantBackends) == 0 {
			// 分词在冗余腿兑现(naslo-amp8):探测通道失灵(FormatProbe-
			// Unavailable,naslo-6rak 修饰位)时,装配层 declare 经同一失灵
			// 通道把冗余后端声明整体静默抑制——空集是「判不了」,不是
			// 「判了没有」。签 GOAL_FORMAT_PROBE_UNAVAILABLE,绝不折成
			// GOAL_NO_REDUNDANT_BACKEND 的确定性否定(探测失灵永不读成
			// 机器不支持);通道恢复后方案面如实恢复,fail-closed 不变。
			if caps.FormatProbeUnavailable {
				plan.UnsupportedReason = ReasonGoalFormatProbeUnavailable
			} else {
				plan.UnsupportedReason = ReasonGoalNoRedundantBackend
			}
			return plan, nil
		}
		// 冗余规划面(d3z.3,create_redundancy.go):后端在册而无规划器
		// 时保持 GOAL_REDUNDANT_PLANNER_UNAVAILABLE 的诚实签字。
		planRedundancy(goal, caps, scan, &plan)
		return plan, nil
	case GoalRemoteMount:
		// 远程挂载没有"盘"可观察:方案不依赖设备扫描(远端身份由意图
		// 面在执行时携带,方案面只声明能力与风险)。未装配 = 签字不支持,
		// 与冗余目标同一诚实形态。
		if !caps.RemoteMount {
			plan.UnsupportedReason = ReasonGoalNoRemoteMountBackend
			return plan, nil
		}
		plan.Options = []CreationOption{{
			Kind:  PlanKindRemoteMountImport,
			Risks: []string{RiskRemoteUnavailability},
		}}
		return plan, nil
	default: // GoalExistingDirectory
		if !caps.DirectoryImport {
			plan.UnsupportedReason = ReasonGoalNoDirectoryImport
			return plan, nil
		}
		plan.Options = []CreationOption{{Kind: PlanKindImportDirectory}}
		return plan, nil
	}
}

// eligibleDevices 从一笔已结算扫描取 ELIGIBLE 判定的候选盘。返回 nil
// 表示"没有可判定的完整观察"(nil 扫描或覆盖不是 COMPLETE——不完整
// 扫描证明不了空盘,SD-02);非 nil(可能为空)= 完整观察下的合格盘集。
func eligibleDevices(scan *CommittedScan) []JudgedDevice {
	if scan == nil || scan.Coverage != DeviceCoverageComplete {
		return nil
	}
	out := make([]JudgedDevice, 0, len(scan.Judged))
	for _, d := range scan.Judged {
		if d.Judgement == DeviceEligible {
			out = append(out, d)
		}
	}
	return out
}

// singleDiskFSCovered 报告单盘方案的拟格式化文件系统是否在本机格式化
// 动作族声明集内(零值声明 = 格式化能力缺席,如实缺席,不冒充)。
func singleDiskFSCovered(caps BackendCapabilities) bool {
	for _, fs := range caps.HostFSFormats {
		if fs == DefaultSingleDiskFSType {
			return true
		}
	}
	return false
}

// singleDiskOptions 把合格盘折叠成方案(确定序:单盘按 major:minor 升序;
// 容量优先按容量降序、major:minor 决胜)。每项携带格式化抹除与无冗余
// 两条风险 token——容量优先不代表有冗余,冗余不代替备份。成员含高级
// 准入类/共享访问类设备时追加对应授权风险词(2026-10-21 设备分类裁决
// 第2/4/8条:分类用于风险提示;执行闸按授权词把关,方案面不出隐瞒)。
func singleDiskOptions(goal CreationGoal, eligible []JudgedDevice) []CreationOption {
	options := make([]CreationOption, 0, len(eligible))
	for _, d := range eligible {
		risks := []string{RiskDataWillBeErased, RiskNoRedundancy}
		risks = appendDeviceClassRisks(risks, d.Device)
		options = append(options, CreationOption{
			Kind:             PlanKindSingleDiskHostFS,
			DeviceMajorMinor: d.Device.MajorMinor,
			DeviceName:       d.Device.Name,
			CapacityBytes:    d.Device.SizeBytes,
			FileSystem:       DefaultSingleDiskFSType,
			Risks:            risks,
		})
	}
	sort.SliceStable(options, func(i, j int) bool {
		a, b := options[i], options[j]
		if goal == GoalCapacityFirst && a.CapacityBytes != b.CapacityBytes {
			return a.CapacityBytes > b.CapacityBytes
		}
		return a.DeviceMajorMinor < b.DeviceMajorMinor
	})
	return options
}

// appendDeviceClassRisks 按设备的分类事实追加授权风险词:高级准入类追加
// ADVANCED_STORAGE_DEVICE;共享访问类(含证据不可分类——证明不了非共享)
// 追加 SHARED_DEVICE_ACCESS。标准类零追加;词已在场不重复(多成员方案
// 逐成员追加时幂等)。
func appendDeviceClassRisks(risks []string, d ObservedDevice) []string {
	advanced, shared := deviceAuthorizationRequirement(d)
	if advanced && !slices.Contains(risks, RiskAdvancedStorageDevice) {
		risks = append(risks, RiskAdvancedStorageDevice)
	}
	if shared && !slices.Contains(risks, RiskSharedDeviceAccess) {
		risks = append(risks, RiskSharedDeviceAccess)
	}
	return risks
}
