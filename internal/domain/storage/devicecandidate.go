// 设备候选的五级判定(可复用清单 #7/#8:旧仓 devicecandidate.go 的判定面,
// Evaluate 决策表纪律——纯函数、零依赖、问题累加从不坍缩成单一标签)。
//
// 词汇契约(architecture.md §4.1:发现是只读建议;导入按"选择候选 → 确认
// 真实身份和范围"进行):ELIGIBLE / IN_USE / SYSTEM / AMBIGUOUS / UNKNOWN 是
// 候选判定——它们从不授予管理权、从不创建资源、从不批准任何动作。判定
// 输出只是后续导入流程的一个必要条件。
//
// 判定规则(排除集的逐条落地:排除 root/boot/EFI/swap/控制面设备及其父
// 设备、已挂载、md/LVM/dm holder、其他池成员、未知签名;扫描不完整、桥接
// 设备稳定身份不足即不可为空盘):
//
//   - SYSTEM 压过一切:相关闭包(自身、全部后代、全部祖先)中出现 root
//     挂载、boot/EFI 挂载、swap 签名或控制面设备的宿主关键盘——闭包的
//     祖先方向正是"及其父设备"规则。
//   - IN_USE:闭包内任何(非 root/boot)挂载;闭包内任何 md/LVM/dm/LUKS
//     holder(盘是另一子系统的成员或路径——未归并的多路径读作
//     HOLDER_DM);盘上或盘下的 zfs 池成员签名。
//   - AMBIGUOUS:同一文件系统 UUID 出现在两个不同候选盘之下——别名/克隆
//     冲突。zfs_member 的同 UUID 是一个池各成员共载的池 GUID——是成员
//     证据,从不进克隆判定(反例:mirror 成员盘各持同 GUID,必须判
//     IN_USE 而非 AMBIGUOUS)。
//   - UNKNOWN:一切无法证明两边的事实——有数据签名但未挂载(初始化会
//     毁数据,永不为 ELIGIBLE)、不可解释的签名、观察不到的容量、冒充
//     type disk 的宿主伪设备(zram/ram/nbd/fd 名字词形与 loop TYPE 词形)、
//     不完整的扫描覆盖(部分扫描无法证明排除的缺席,只有它观察到的正向
//     排除成立)。设备分类(standard/advanced)不进判定——它是呈现与准入
//     路由词,不是安全判定(2026-10-21 设备分类裁决第5/11条)。
//   - ELIGIBLE:以上皆无且 COMPLETE 覆盖——完整扫描上的空白盘。标准类
//     与高级类(usb/iscsi/nvme-fabric)设备一视同仁地可判 ELIGIBLE;高级
//     类的破坏性准入由执行闸的请求级授权腿把关(裁决第4/5条),不在此
//     处预拒。身份证据的告诫写进 reasons:观察向量未携带 WWN/serial 时,
//     身份只是 boot 期 maj:min,导入链在自己的事务里重新核实真实设备。
package storage

import (
	"regexp"
	"strings"
)

// DeviceJudgement 是候选判定词汇——冻结字符串。
type DeviceJudgement string

const (
	DeviceEligible  DeviceJudgement = "ELIGIBLE"
	DeviceInUse     DeviceJudgement = "IN_USE"
	DeviceSystem    DeviceJudgement = "SYSTEM"
	DeviceAmbiguous DeviceJudgement = "AMBIGUOUS"
	DeviceUnknown   DeviceJudgement = "UNKNOWN"
)

// 每个判定随行的 typed reason 词汇。Reasons 是证据不是散文:每条点名排除
// (或支撑事实),管理面与导入拒绝可以直接渲染,无需重推物理。
const (
	ReasonDeviceMounted            = "DEVICE_MOUNTED"
	ReasonSystemRootDevice         = "SYSTEM_ROOT_DEVICE"
	ReasonSystemBootEFI            = "SYSTEM_BOOT_EFI"
	ReasonSystemSwap               = "SYSTEM_SWAP"
	ReasonSystemControlPlane       = "SYSTEM_CONTROL_PLANE"
	ReasonHolderMD                 = "HOLDER_MD"
	ReasonHolderLVM                = "HOLDER_LVM"
	ReasonHolderDM                 = "HOLDER_DM"
	ReasonHolderCrypt              = "HOLDER_CRYPT"
	ReasonHolderZvol               = "HOLDER_ZVOL"
	ReasonForeignPoolMember        = "FOREIGN_POOL_MEMBER"
	ReasonCloneOrAliasConflict     = "CLONE_OR_ALIAS_CONFLICT"
	ReasonSignaturePresent         = "SIGNATURE_PRESENT_UNMOUNTED"
	ReasonUnknownSignature         = "UNKNOWN_SIGNATURE"
	ReasonDeviceSizeUnobserved     = "DEVICE_SIZE_UNOBSERVED"
	ReasonHostSpecialDevice        = "HOST_SPECIAL_DEVICE"
	ReasonCoverageIncomplete       = "COVERAGE_INCOMPLETE"
	ReasonIdentityBootScopedMajMin = "IDENTITY_BOOT_SCOPED_MAJMIN"
	ReasonIdentityWWNSerial        = "IDENTITY_WWN_SERIAL"
)

// knownDataSignatures 是判定可解释的文件系统签名(存在即意味着盘上有数据)。
// 它刻意宽于导入 profile——为排除而解释不等于导入准入。swap 走自己的
// SYSTEM 规则,zfs_member / crypto_LUKS 走各自的 IN_USE 规则;其余非空值
// 一律 UNKNOWN_SIGNATURE。
var knownDataSignatures = map[string]bool{
	"ext4": true, "xfs": true, "btrfs": true, "vfat": true,
	"fat32": true, "ntfs": true, "exfat": true, "f2fs": true,
}

// holderTypeReason 是让一个设备成为"另一子系统成员/路径"的 lsblk TYPE 值:
// 内核 md 阵列、device-mapper(LVM 与多路径都浮为 dm)与 LUKS。
//
// 词形出处(纪律 9,实机逐字):util-linux ≥2.32 对 md 阵列的 TYPE 列报
// 内核个性化级别拼写("raid1";Debian 13 / util-linux 2.41.5 实测逐字,
// tests/vm/build/mdadm-vertical-20261007-172815.log「sda disk / └─md0
// raid1」),旧拼写 "md" 仍见于现场与文档;device-mapper 族报
// "lvm"/"crypt"/"dm"。级别拼写覆盖内核 md 全部个性化(linear/raid0/1/4/
// 5/6/10,内核 md 文档封闭词表)——观察面看见的是整机世界,先于 naslo
// 存在的外来阵列同样要被诚实地看见并按 holder 排除其成员。
//
// 自身即 holder:聚合器节点(候选,见 JudgeCandidates)对自己的 type 同样
// 命中本表——一个 md/dm 节点按构造就是其他设备的 holder,作为候选恒
// IN_USE(绝不进入导入/规划候选),但它的行携带自己的 fstype/UUID 事实
// (冗余创建链的效应后核验按它解析聚合设备,naslo-hsw)。
var holderTypeReason = map[string]string{
	"md":     ReasonHolderMD,
	"linear": ReasonHolderMD,
	"raid0":  ReasonHolderMD,
	"raid1":  ReasonHolderMD,
	"raid4":  ReasonHolderMD,
	"raid5":  ReasonHolderMD,
	"raid6":  ReasonHolderMD,
	"raid10": ReasonHolderMD,
	"lvm":    ReasonHolderLVM,
	"dm":     ReasonHolderDM,
	"crypt":  ReasonHolderCrypt,
}

// hostPseudoDevice 匹配冒充 type disk 的宿主管理伪设备(产品无从管理的
// 非持久介质):zram、ram、nbd、软驱。
var hostPseudoDevice = regexp.MustCompile(`^(zram|ram|nbd|fd)\d*$`)

// JudgedDevice 是一个候选盘及其 typed 判定与产生它的 reasons。
type JudgedDevice struct {
	Device    ObservedDevice  `json:"device"`
	Judgement DeviceJudgement `json:"judgement"`
	Reasons   []string        `json:"reasons"`
}

// JudgeCandidates 是五级判定的纯函数入口:对一次观察返回每个候选盘
// (顶层真实磁盘)的判定视图;FAILED 扫描返回 nil——没有可判定集合,
// 调用方只落失败事实,不碰任何候选行。零 IO、零依赖:输入只有观察向量,
// 输出只有判定,同输入恒同输出。
func JudgeCandidates(obs *DeviceObservation) []JudgedDevice {
	if obs == nil || obs.Coverage == DeviceCoverageFailed {
		return nil
	}
	byMM := make(map[string]int, len(obs.Devices))
	for i, d := range obs.Devices {
		byMM[d.MajorMinor] = i
	}
	children := make(map[string][]string, len(obs.Devices))
	for _, d := range obs.Devices {
		if d.ParentMajorMinor != "" {
			children[d.ParentMajorMinor] = append(children[d.ParentMajorMinor], d.MajorMinor)
		}
	}
	// relatedOf 计算"及其父设备"规则需要的闭包:设备自身、全部后代(让它
	// 被挂载/成为系统盘的分区与 holder)与全部祖先(它之上的 holder、其上
	// 容器的挂载)。
	relatedOf := func(mm string) map[string]bool {
		out := map[string]bool{mm: true}
		var walkDown func(string)
		walkDown = func(node string) {
			for _, c := range children[node] {
				if !out[c] {
					out[c] = true
					walkDown(c)
				}
			}
		}
		walkDown(mm)
		node := mm
		for {
			i, ok := byMM[node]
			if !ok || obs.Devices[i].ParentMajorMinor == "" {
				break
			}
			node = obs.Devices[i].ParentMajorMinor
			out[node] = true
		}
		return out
	}

	// 挂载证据按后备设备索引。
	mountsByDevice := make(map[string][]ObservedDeviceMount)
	for _, m := range obs.Mounts {
		mountsByDevice[m.Device] = append(mountsByDevice[m.Device], m)
	}
	isRootMount := func(m ObservedDeviceMount) bool { return m.MountPoint == "/" }
	isBootEFIMount := func(m ObservedDeviceMount) bool {
		if m.Fstype != "vfat" {
			return false
		}
		return m.MountPoint == "/boot/efi" || m.MountPoint == "/boot" ||
			strings.HasPrefix(m.MountPoint, "/boot/")
	}

	// SYSTEM 规则的控制面设备集合。
	controlPlane := make(map[string]bool, len(obs.ControlPlaneDevices))
	for _, mm := range obs.ControlPlaneDevices {
		controlPlane[mm] = true
	}

	// 第一遍:每候选的直系证据。候选集合是顶层真实块设备:disk 形状的
	// 节点与聚合器节点(md/dm 族,holderTypeReason 词表)——聚合器是
	// 真实可挂载可格式化的块设备,按构造 holder(IN_USE,绝不进导入/
	// 规划候选),但其 fstype/UUID 事实必须在台账可见(冗余创建链的效应
	// 后核验解析聚合设备靠它,naslo-hsw;产线词形出处同 holderTypeReason
	// 注记)。冒充 type disk 的宿主伪设备(zram/ram/nbd/fd)留在台账里并
	// 携带 typed UNKNOWN reason:管理面必须看见它们是"不可管的特殊设备",
	// 而不是让它们悄悄缺席;holder/system/mount 事实来自相关闭包。
	var cands []int
	for i, d := range obs.Devices {
		if d.DeviceType == "disk" || holderTypeReason[d.DeviceType] != "" {
			cands = append(cands, i)
		}
	}
	judged := make([]JudgedDevice, 0, len(cands))
	type direct struct {
		reasons   []string
		system    bool
		inUse     bool
		ambiguous bool
		unknowned bool
	}
	sts := make([]direct, len(cands))
	sigSets := make([]map[string]bool, len(cands))
	sigPoolSets := make([]map[string]bool, len(cands))
	closureFsts := make([]map[string]bool, len(cands))
	for k, i := range cands {
		d := obs.Devices[i]
		rel := relatedOf(d.MajorMinor)
		var st direct
		addReason := func(r string) {
			for _, have := range st.reasons {
				if have == r {
					return
				}
			}
			st.reasons = append(st.reasons, r)
		}
		// 自身的伪设备/容量事实(候选本身,不是闭包)。伪设备按证据排除
		// (名字正则 + lsblk TYPE 词形),不按设备分类词排除——分类是呈现
		// 与准入路由词,不是安全判定(2026-10-21 设备分类裁决第6/11条:
		// loop/zram/ramdisk 等内核伪块设备不作原始盘候选,也不能借分类词
		// 绕过排除)。
		if hostPseudoDevice.MatchString(d.Name) || d.DeviceType == "loop" {
			addReason(ReasonHostSpecialDevice)
			st.unknowned = true
		}
		// ZFS zvol(zd*):池内卷,坐在受管或外部池上——不得误认成空白
		// 原始盘(裁决第7条);它的来源/依赖拓扑/销毁语义归 zfs 管理路径。
		if d.DeviceType == "disk" && strings.HasPrefix(d.Name, "zd") &&
			!hostPseudoDevice.MatchString(d.Name) {
			addReason(ReasonHolderZvol)
			st.inUse = true
		}
		if d.SizeBytes <= 0 {
			addReason(ReasonDeviceSizeUnobserved)
			st.unknowned = true
		}
		sigs := map[string]bool{}
		// fsts 收集聚合(自身或之下)携带的全部去重签名,供落账边界的
		// 事实面提升:分区表把成员签名从整盘节点上藏起来(blkid 对整盘
		// 只答 GPT;zfs_member 标签坐在分区上),而候选行承载设备的
		// 用途/签名事实——正是上面判定所消费的同一些事实。空整盘 fstype
		// 会让"IN_USE && fstype==zfs_member"这类消费规则在真实观察上
		// 永不满足(旧仓台账 §43.3-1 的教训)。
		fsts := map[string]bool{}
		// sigIsPoolMember 记录其所属节点带 zfs_member fstype 的签名:
		// zfs_member 的 UUID 是 POOL GUID,一个多设备池的每个成员共载
		// 同一 GUID——池成员证据,从不是克隆/别名事实。
		sigIsPoolMember := map[string]bool{}
		for mm := range rel {
			j, ok := byMM[mm]
			if !ok {
				continue
			}
			node := obs.Devices[j]
			isSelfOrBelow := mm == d.MajorMinor || isDescendant(children, d.MajorMinor, mm)
			// 克隆/别名规则读的是候选自己的数据身份:设备上或其之下观察
			// 到的签名。祖先的 UUID 属于闭包的 holder 排除(上面的 holder
			// reason 已记录)——在这里计入会把每个多盘 holder 的成员盘都
			// 误标 CLONE_OR_ALIAS_CONFLICT。
			if isSelfOrBelow && node.UUID != "" {
				sigs[node.UUID] = true
				if node.Fstype == "zfs_member" {
					sigIsPoolMember[node.UUID] = true
				}
			}
			// SYSTEM:root 挂载、boot/EFI 挂载、swap 签名(自身或之下——
			// 设备之上的 swap 签名说明不了什么)、闭包内任何位置的控制面
			// 设备。
			for _, m := range mountsByDevice[mm] {
				switch {
				case isRootMount(m):
					addReason(ReasonSystemRootDevice)
					st.system = true
				case isBootEFIMount(m):
					addReason(ReasonSystemBootEFI)
					st.system = true
				}
			}
			if isSelfOrBelow && node.Fstype == "swap" {
				addReason(ReasonSystemSwap)
				st.system = true
			}
			if controlPlane[mm] {
				addReason(ReasonSystemControlPlane)
				st.system = true
			}
			// IN_USE:闭包内任何其他挂载(root/boot 挂载已把设备判成
			// SYSTEM——SYSTEM 压过一切,但其余挂载仍是真实的用途证据)、
			// 闭包内任何位置的 holder 类型、设备上或其之下的外部池成员或
			// LUKS 签名。
			for _, m := range mountsByDevice[mm] {
				if !isRootMount(m) && !isBootEFIMount(m) {
					addReason(ReasonDeviceMounted)
					st.inUse = true
				}
			}
			if r, ok := holderTypeReason[node.DeviceType]; ok {
				addReason(r)
				st.inUse = true
			}
			if isSelfOrBelow && node.Fstype == "zfs_member" {
				addReason(ReasonForeignPoolMember)
				st.inUse = true
			}
			if isSelfOrBelow && node.Fstype == "crypto_LUKS" {
				addReason(ReasonHolderCrypt)
				st.inUse = true
			}
			if isSelfOrBelow {
				if node.Fstype != "" {
					fsts[node.Fstype] = true
				}
				switch {
				case node.Fstype == "swap" || node.Fstype == "zfs_member" || node.Fstype == "crypto_LUKS":
					// 上面已归类。
				case knownDataSignatures[node.Fstype]:
					addReason(ReasonSignaturePresent)
					st.unknowned = true
				case node.Fstype != "":
					addReason(ReasonUnknownSignature)
					st.unknowned = true
				}
			}
		}
		sts[k] = st
		sigSets[k] = sigs
		sigPoolSets[k] = sigIsPoolMember
		closureFsts[k] = fsts
		judged = append(judged, JudgedDevice{Device: d})
	}
	// 第二遍:别名/克隆规则——同一文件系统 UUID 出现在两个不同候选之下,
	// 两者皆 AMBIGUOUS。规则只读文件系统身份:共享的 zfs_member UUID 是
	// 一个池的各成员共载同一池 GUID(成员证据,不是克隆;克隆与成员的
	// 区分属于导入/交接时的身份核实,不是候选判定的业务)。
	uuidOwners := make(map[string]int)
	for k := range cands {
		for sig := range sigSets[k] {
			if sigPoolSets[k][sig] {
				continue
			}
			if first, ok := uuidOwners[sig]; ok {
				sts[first].reasons = appendUnique(sts[first].reasons, ReasonCloneOrAliasConflict)
				sts[first].ambiguous = true
				sts[k].reasons = appendUnique(sts[k].reasons, ReasonCloneOrAliasConflict)
				sts[k].ambiguous = true
				continue
			}
			uuidOwners[sig] = k
		}
	}
	for k := range cands {
		st := sts[k]
		j := DeviceUnknown
		switch {
		case st.system:
			j = DeviceSystem
		case st.inUse:
			j = DeviceInUse
		case st.ambiguous:
			j = DeviceAmbiguous
		case st.unknowned:
			j = DeviceUnknown
		default:
			// 未观察到排除。ELIGIBLE 还要求 COMPLETE 覆盖:部分扫描无法
			// 证明排除的缺席,诚实的裁决是 UNKNOWN 并点名覆盖缺口。
			if obs.Coverage != DeviceCoverageComplete {
				j = DeviceUnknown
				st.reasons = appendUnique(st.reasons, ReasonCoverageIncomplete)
			} else {
				j = DeviceEligible
				// 如实的支撑事实:观察向量携带了 WWN/serial 时身份有硬件
				// 锚;否则这只是 boot 期 maj:min——导入链在自己的事务里
				// 重新核实真实设备。
				if judged[k].Device.WWN != "" || judged[k].Device.Serial != "" {
					st.reasons = appendUnique(st.reasons, ReasonIdentityWWNSerial)
				} else {
					st.reasons = appendUnique(st.reasons, ReasonIdentityBootScopedMajMin)
				}
			}
		}
		judged[k].Judgement = j
		judged[k].Reasons = st.reasons
		// 事实面提升:整盘节点自身不带签名(分区表情形)且闭包恰有一种
		// 去重签名时,行记录该签名——正是上面判定已消费的同一事实。判定
		// 面不动(IN_USE 仍是 IN_USE;不提升、不排除);一块盘若闭包里有
		// 两种不同签名则保持空单列事实(不挑拣——它不是模板池成员,
		// reasons 仍逐条点名每个排除)。
		if judged[k].Device.Fstype == "" && len(closureFsts[k]) == 1 {
			for fst := range closureFsts[k] {
				judged[k].Device.Fstype = fst
			}
		}
	}
	return judged
}

// isDescendant 报告 target 是否严格位于 root 之下的 children 森林中。
func isDescendant(children map[string][]string, root, target string) bool {
	stack := []string{root}
	seen := map[string]bool{root: true}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, c := range children[node] {
			if c == target {
				return true
			}
			if !seen[c] {
				seen[c] = true
				stack = append(stack, c)
			}
		}
	}
	return false
}

func appendUnique(list []string, v string) []string {
	for _, have := range list {
		if have == v {
			return list
		}
	}
	return append(list, v)
}
