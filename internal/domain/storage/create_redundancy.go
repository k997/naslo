package storage

// 冗余后端规划面(naslo-d3z.3,architecture.md §5.1「方案展示是纯呈现判定:
// 目标 × 本机已装配能力 × 最新一次完整设备观察」)。
//
// d3z.1 的 PlanCreation 对单盘故障保护/双盘故障保护两个目标只签字不支持
// (GOAL_NO_REDUNDANT_BACKEND / GOAL_REDUNDANT_PLANNER_UNAVAILABLE)。本
// 文件是这两个报告点的后端实现:每个冗余后端 Provider(mdadm/LVM/Btrfs/
// mergerfs,见 internal/providers/ 各包)以 RedundancyPlanner 端口向本面
// 提供自己的布局语义,本面把它们折叠进 CreationPlan。
//
// 纪律(与 create_goals.go 同一法系,全部继续适用):
//   - 纯呈现判定:零 IO、不创建资源、不授权动作。方案不是授权——执行面
//     (create_redundant.go)对最新观察逐成员重核四拒腿;
//   - 不做统一抽象:RedundancyPlanner 是消费侧窄端口,每个后端在 Provider
//     侧各自实现布局语义(容量算术、最小盘数、风险词表),域不假设后端
//     之间可互相推导(§5.1「能力面按各后端语义分别观察」);
//   - 诚实降级:后端在册而无规划器仍报 GOAL_REDUNDANT_PLANNER_UNAVAILABLE;
//     规划器在册而布局为空(成员不足等)= 目标被支持但没有可用对象,
//     以空 Options 如实呈现,不造假方案;
//   - 成员盘身份钉扎:方案携带每个成员的 boot 期 major:minor;执行面按
//     期望身份逐成员过闸(GateFormat),四拒任一命中零效应。
//
// Btrfs 例外与 SPACE 快照语义差异的呈现(用户指示,2026-10-06):mdadm/
// LVM 方案是块设备——快照能力(若有)来自其上层文件系统,不在阵列层
// (RiskSnapshotOnFSLayer);Btrfs 快照是原生的,但 RAID56 不作为保护
// 布局提供(Btrfs wiki 长期标记 raid56 不稳定,风险如实呈现为不提供),
// 且其容量承诺是分配语义上的近似(RiskCapacityApproximate)。ZFS 布局词
// 归 naslo-0t4.3(拓扑白名单见布局词表注释;执行编排归 Provider 面的
// 原生动词,不走 RedundantSpaceCreator 的 fstab 链——zfs 在盲挂词表内)。

import (
	"fmt"
	"sort"

	"naslo/internal/errs"
)

// 冗余后端身份(BackendCapabilities.RedundantBackends 与绑定 Provider 共用
// 同一拼写空间;ProviderSingleDisk 是单盘家族的既有身份)。ZFS 归
// naslo-0t4.3:原生结构及身份(architecture.md §5.1「Btrfs/ZFS:使用原生
// 结构及身份;快照、scrub、替盘、配额等按真实能力提供」)。
const (
	BackendMDADM    = "mdadm"
	BackendLVM      = "lvm"
	BackendBtrfs    = "btrfs"
	BackendMergerfs = "mergerfs"
	BackendZFS      = "zfs"
)

// 冗余方案种类(CreationOption.Kind 扩充,冻结字符串;与单盘家族
// PlanKindSingleDiskHostFS / PlanKindImportDirectory / PlanKindRemoteMountImport
// 同一拼写空间)。
const (
	// PlanKindMDADMArray:mdadm 阵列——聚合出块设备,其上再格式化+挂载。
	PlanKindMDADMArray = "MDADM_ARRAY"
	// PlanKindLVMVolume:LVM 卷组/逻辑卷——线性聚合出块设备,同上。
	PlanKindLVMVolume = "LVM_VOLUME"
	// PlanKindBtrfsFS:Btrfs 原生多盘文件系统——mkfs 即格式化,快照原生。
	PlanKindBtrfsFS = "BTRFS_FILESYSTEM"
	// PlanKindMergerfsMount:mergerfs 聚合既有目录为空间——不建盘、不
	// 格式化任何成员(§5.1「后端先聚合文件树,再作为空间使用」)。
	PlanKindMergerfsMount = "MERGERFS_MOUNT"
	// PlanKindZFSPool:OpenZFS 池——原生结构与身份(池 GUID),快照/scrub/
	// 配额原生(naslo-0t4.3)。zfs 类型在盲挂词表(helper.BlindMountFSTypes)
	// 内:其空间挂载走后端原生动词,不走 fstab 面——执行编排归 Provider 面
	// (internal/providers/zfs),不进 RedundantSpaceCreator 的 fstab 链。
	PlanKindZFSPool = "ZFS_POOL"
)

// 布局词表(CreationOption.Layout 与效应请求的冻结词汇;执行面按它分派
// 后端动词)。mdadm RAID10 只出现在单盘故障保护(它的镜像对保证任意单盘
// 故障可生存,但不保证任意双盘);双盘故障保护只有 RAID6(任意双盘可生
// 存的诚实承诺)。Btrfs 双盘故障保护不出 RAID10(不保证任意双盘)、不出
// RAID56(不稳定):本构建 Btrfs 只交付单盘故障保护,双盘故障保护在只有
// Btrfs 在册时以空 Options 如实呈现。
//
// ZFS 拓扑白名单(naslo-0t4.3):准入 ZFS_SINGLE(单盘池,容量优先,
// NO_REDUNDANCY)/ZFS_MIRROR(2+ 盘镜像,任意单盘故障可生存)/
// ZFS_RAIDZ2(4+ 盘,任意双盘故障可生存)。其余拓扑(raidz1/raidz3/
// dRAID/裸条带 N≥2/spare/log/cache 设备)词表外 typed 拒绝:三个目标
// (单盘故障保护/双盘故障保护/容量优先)各有恰好一个真实布局覆盖,
// raidz1 与 mirror 对同一目标语义重叠且本轮无实机证据(旧仓 M12 前的
// v1 白名单同此取舍,行为证据出处 Nexora createpool.go LayoutMirror2/
// Mirror3/Raidz2——naslo 按目标词表重划,不逐字搬运)。
const (
	LayoutMDADMRAID0  = "MDADM_RAID0"
	LayoutMDADMRAID1  = "MDADM_RAID1"
	LayoutMDADMRAID5  = "MDADM_RAID5"
	LayoutMDADMRAID6  = "MDADM_RAID6"
	LayoutMDADMRAID10 = "MDADM_RAID10"
	LayoutLVMLinear   = "LVM_LINEAR"
	LayoutBtrfsRAID1  = "BTRFS_RAID1"
	LayoutBtrfsSingle = "BTRFS_SINGLE"
	LayoutMergerfsAgg = "MERGERFS_AGGREGATE"
	LayoutZFSSingle   = "ZFS_SINGLE"
	LayoutZFSMirror   = "ZFS_MIRROR"
	LayoutZFSRAIDZ2   = "ZFS_RAIDZ2"
)

// 冗余布局风险 token(Risks 冻结词汇扩充;与 RiskDataWillBeErased /
// RiskNoRedundancy / RiskRemoteUnavailability 同一拼写空间)。
const (
	// RiskParityRebuildExposure:奇偶校验阵列(RAID5/6)降级期间无冗余,
	// 重建窗口即第二故障窗口;大容量盘重建以天计。
	RiskParityRebuildExposure = "PARITY_REBUILD_EXPOSURE"
	// RiskCapacityApproximate:容量承诺是分配语义上的近似(Btrfs 按 chunk
	// 分配、按 profile 复制,可用空间随写入模式浮动;free 估计非上界)。
	RiskCapacityApproximate = "CAPACITY_APPROXIMATE"
	// RiskSnapshotOnFSLayer:块设备阵列(mdadm/LVM)不自带快照语义;快照
	// 能力(若有)来自其上层文件系统,SPACE 层面的快照承诺由上层决定。
	RiskSnapshotOnFSLayer = "SNAPSHOT_ON_FS_LAYER"
)

// 布局最小成员数与磁盘擦除语义(域侧冻结表;Provider 规划器不得偏离)。
// mergerfs 聚合既有目录,不触碰任何磁盘——这是它无 DATA_WILL_BE_ERASED
// 风险的原因,也是它无冗余保护的原因。
var layoutMinimumMembers = map[string]int{
	LayoutMDADMRAID0:  2,
	LayoutMDADMRAID1:  2,
	LayoutMDADMRAID5:  3,
	LayoutMDADMRAID6:  4,
	LayoutMDADMRAID10: 4,
	LayoutLVMLinear:   2,
	LayoutBtrfsRAID1:  2,
	LayoutBtrfsSingle: 2,
	LayoutMergerfsAgg: 2,
	LayoutZFSSingle:   1,
	LayoutZFSMirror:   2,
	LayoutZFSRAIDZ2:   4,
}

// LayoutBackend 返回布局词所属的后端身份(词表外 = 空 + false)。
func LayoutBackend(layout string) (string, bool) {
	switch layout {
	case LayoutMDADMRAID0, LayoutMDADMRAID1, LayoutMDADMRAID5, LayoutMDADMRAID6, LayoutMDADMRAID10:
		return BackendMDADM, true
	case LayoutLVMLinear:
		return BackendLVM, true
	case LayoutBtrfsRAID1, LayoutBtrfsSingle:
		return BackendBtrfs, true
	case LayoutMergerfsAgg:
		return BackendMergerfs, true
	case LayoutZFSSingle, LayoutZFSMirror, LayoutZFSRAIDZ2:
		return BackendZFS, true
	}
	return "", false
}

// LayoutErasesMembers 报告布局是否格式化成员盘(风险呈现与执行闸动词的
// 依据;mergerfs 不擦除任何东西)。
func LayoutErasesMembers(layout string) bool {
	return layout != LayoutMergerfsAgg
}

// PlanMember 是规划器视角的候选成员:boot 期内核身份与观察到的容量。
// 只来自已结算扫描的 ELIGIBLE 判定(空白盘才能当成员;执行面闸重核)。
// Transport 携带传输层证据词,供方案项追加高级/共享授权风险词
// (deviceclass.go,2026-10-21 设备分类裁决)。
type PlanMember struct {
	MajorMinor string
	Name       string
	SizeBytes  int64
	Transport  string
}

// RedundantLayout 是一个后端对给定成员集交付的一种布局:容量、容错与风险。
type RedundantLayout struct {
	// Backend / Layout 是冻结词表身份。
	Backend string
	Layout  string
	// UsableBytes 是该布局在给定成员集上的可用容量承诺(等盘算术,以
	// 最小盘为准;Btrfs 携带 CAPACITY_APPROXIMATE 风险)。mergerfs 聚合
	// 既有目录,容量取决于执行时选定的分支,方案面承诺 0(不冒充)。
	UsableBytes int64
	// FaultTolerance 是该布局保证可容忍的同时故障成员数(1 = 单盘故障
	// 保护,2 = 双盘故障保护)。这是承诺,不是典型值:不保证任意 N 盘
	// 故障的布局如实报 1(Btrfs RAID10)或不提供(本词表外)。
	FaultTolerance int
	// Risks 是布局级风险 token(不含 DATA_WILL_BE_ERASED——擦除由域按
	// LayoutErasesMembers 统一附加)。
	Risks []string
}

// RedundancyPlanner 是单个冗余后端的规划端口(消费侧;实现由各 Provider
// 包注入装配层)。纯函数契约:零 IO,同输入恒同输出。
type RedundancyPlanner interface {
	// Backend 是本规划器的后端身份(冻结词表;必须出现在
	// BackendCapabilities.RedundantBackends 里才被采纳——能力声明与规划
	// 器双确认,装配错配 typed 拒绝)。
	Backend() string
	// Plans 对候选成员集返回该后端在该目标下可交付的布局(确定序)。
	// nil = 该后端对此目标/成员集没有可用布局(成员不足、目标不支持、
	// 或后端语义根本不覆盖该目标)。
	Plans(goal CreationGoal, members []PlanMember) []RedundantLayout
}

// PlanCreation 冗余分支(替代 d3z.1 的 planner-unavailable 死端):折叠
// 「保护目标 × 在册后端的规划器 × 完整扫描的合格盘」为方案清单。
func planRedundancy(goal CreationGoal, caps BackendCapabilities, scan *CommittedScan, plan *CreationPlan) {
	eligible := eligibleDevices(scan)
	if eligible == nil {
		// nil 扫描或覆盖不完整:成员盘集合证明不了空白,方案面如实说看不全。
		plan.UnsupportedReason = ReasonGoalObservationIncomplete
		return
	}
	members := planMembers(eligible)
	planned := false
	for _, p := range caps.RedundancyPlanners {
		if p == nil || !declaredRedundantBackend(caps.RedundantBackends, p.Backend()) {
			continue // 未声明能力的规划器不采纳(装配错配不静默放行)
		}
		for _, l := range p.Plans(goal, members) {
			plan.Options = append(plan.Options, redundantOption(l, members))
			planned = true
		}
	}
	if !planned {
		// 后端在册但没有任何规划器可答(或答了空集且从没有规划器运行):
		// 保持 d3z.1 的诚实签字。至少一个规划器运行过而布局为空时,空
		// Options 是"目标被支持、本机此刻没有可用对象"的如实呈现。
		// 分词(naslo-amp8):探测位在场时「没有规划器可答」可能是通道
		// 失灵遮蔽的声明,签 GOAL_FORMAT_PROBE_UNAVAILABLE(判不了);
		// 探测位缺席才签 d3z.1 的确定性否定(语义零漂移)。
		if !anyPlannerDeclared(caps) {
			if caps.FormatProbeUnavailable {
				plan.UnsupportedReason = ReasonGoalFormatProbeUnavailable
			} else {
				plan.UnsupportedReason = ReasonGoalPlannerUnavailable
			}
		}
		return
	}
	sortRedundantOptions(plan.Options)
}

// anyPlannerDeclared 报告是否至少有一个规划器对在册后端声明了身份。
func anyPlannerDeclared(caps BackendCapabilities) bool {
	for _, p := range caps.RedundancyPlanners {
		if p != nil && declaredRedundantBackend(caps.RedundantBackends, p.Backend()) {
			return true
		}
	}
	return false
}

// declaredRedundantBackend 判定身份是否在能力声明的在册后端里。
func declaredRedundantBackend(backends []string, backend string) bool {
	for _, b := range backends {
		if b == backend {
			return true
		}
	}
	return false
}

// planMembers 把合格盘折叠成规划成员:按 major:minor 升序去重,零容量
// (观察缺席)的盘不当成员——容量承诺不能建立在没观察到的尺寸上。
func planMembers(eligible []JudgedDevice) []PlanMember {
	seen := map[string]bool{}
	members := make([]PlanMember, 0, len(eligible))
	for _, j := range eligible {
		d := j.Device
		if d.SizeBytes <= 0 || seen[d.MajorMinor] {
			continue
		}
		seen[d.MajorMinor] = true
		members = append(members, PlanMember{MajorMinor: d.MajorMinor, Name: d.Name, SizeBytes: d.SizeBytes, Transport: d.Transport})
	}
	sort.SliceStable(members, func(i, j int) bool { return members[i].MajorMinor < members[j].MajorMinor })
	return members
}

// redundantOption 把布局折叠成方案项:风险呈现(擦除由域按布局语义统一
// 附加)与成员身份钉扎(boot 期 major:minor 逐成员;只在布局消费磁盘时
// 钉——mergerfs 聚合既有目录,不碰盘,方案项不携带盘身份)。消费磁盘的
// 布局按成员分类事实追加高级/共享授权风险词(deviceclass.go,2026-10-21
// 设备分类裁决第2/4/8条)。
func redundantOption(l RedundantLayout, members []PlanMember) CreationOption {
	opt := CreationOption{
		Kind:           layoutPlanKind(l.Layout),
		Backend:        l.Backend,
		Layout:         l.Layout,
		UsableBytes:    l.UsableBytes,
		MinimumMembers: layoutMinimumMembers[l.Layout],
		Risks:          append([]string(nil), l.Risks...),
	}
	if LayoutErasesMembers(l.Layout) {
		opt.Risks = append(opt.Risks, RiskDataWillBeErased)
		opt.MemberMajorMinors = make([]string, 0, len(members))
		opt.MemberNames = make([]string, 0, len(members))
		for _, m := range members {
			opt.MemberMajorMinors = append(opt.MemberMajorMinors, m.MajorMinor)
			opt.MemberNames = append(opt.MemberNames, m.Name)
			opt.Risks = appendDeviceClassRisks(opt.Risks, ObservedDevice{Transport: m.Transport})
		}
	}
	return opt
}

// appendAggregateOptions 把容量优先目标下的聚合布局追加进方案:在册后端
// 规划器对容量优先的回答(mergerfs 聚合既有目录、mdadm RAID0、LVM 线性、
// Btrfs single)与逐盘方案并列呈现,风险逐项携带(NO_REDUNDANCY——容量
// 优先不代表有冗余;mergerfs 零擦除,消费磁盘的布局由域统一附加擦除与
// 成员钉扎)。观察不完整时不出方案(方案依据是"最新一次完整设备观察",
// 与空白盘目标同一纪律)。
func appendAggregateOptions(plan *CreationPlan, caps BackendCapabilities, scan *CommittedScan) {
	if scan == nil || scan.Coverage != DeviceCoverageComplete {
		return
	}
	members := planMembers(eligibleDevices(scan))
	for _, p := range caps.RedundancyPlanners {
		if p == nil || !declaredRedundantBackend(caps.RedundantBackends, p.Backend()) {
			continue
		}
		for _, l := range p.Plans(GoalCapacityFirst, members) {
			plan.Options = append(plan.Options, redundantOption(l, members))
		}
	}
}

// layoutPlanKind 返回布局词的方案种类(同表冻结;词表外空串——规划器
// 词表由域测试钉死,Providers 词表外条目在方案面 typed 拒绝)。
func layoutPlanKind(layout string) string {
	switch layout {
	case LayoutMDADMRAID0, LayoutMDADMRAID1, LayoutMDADMRAID5, LayoutMDADMRAID6, LayoutMDADMRAID10:
		return PlanKindMDADMArray
	case LayoutLVMLinear:
		return PlanKindLVMVolume
	case LayoutBtrfsRAID1, LayoutBtrfsSingle:
		return PlanKindBtrfsFS
	case LayoutMergerfsAgg:
		return PlanKindMergerfsMount
	case LayoutZFSSingle, LayoutZFSMirror, LayoutZFSRAIDZ2:
		return PlanKindZFSPool
	}
	return ""
}

// ValidateRedundantLayout 是执行面与规划器共用的布局词表闸:词表内身份、
// 后端一致、最小成员数。返回 typed SCHEMA_INVALID。
func ValidateRedundantLayout(layout, backend string, memberCount int) error {
	owner, ok := LayoutBackend(layout)
	if !ok {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("redundant layout %q is not in the product vocabulary", layout),
			"field", "layout", "layout", layout)
	}
	if owner != backend {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("layout %q belongs to backend %q, not %q", layout, owner, backend),
			"field", "layout", "layout", layout, "backend", backend)
	}
	if min := layoutMinimumMembers[layout]; memberCount < min {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("layout %q requires at least %d members, got %d", layout, min, memberCount),
			"field", "members", "layout", layout, "members", fmt.Sprintf("%d", memberCount))
	}
	if layout == LayoutMDADMRAID10 {
		if memberCount%2 != 0 {
			return errs.E(errs.CodeSchemaInvalid,
				"layout MDADM_RAID10 requires an even member count",
				"field", "members", "members", fmt.Sprintf("%d", memberCount))
		}
		if memberCount < 4 {
			return errs.E(errs.CodeSchemaInvalid,
				"layout MDADM_RAID10 requires at least 4 members",
				"field", "members", "members", fmt.Sprintf("%d", memberCount))
		}
	}
	return nil
}

// sortRedundantOptions 把冗余方案排成确定序:可用容量降序,布局词决胜,
// 成员序列决胜(同输入恒同输出)。
func sortRedundantOptions(options []CreationOption) {
	sort.SliceStable(options, func(i, j int) bool {
		a, b := options[i], options[j]
		if a.UsableBytes != b.UsableBytes {
			return a.UsableBytes > b.UsableBytes
		}
		if a.Layout != b.Layout {
			return a.Layout < b.Layout
		}
		return joinStrings(a.MemberMajorMinors) < joinStrings(b.MemberMajorMinors)
	})
}

func joinStrings(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}
