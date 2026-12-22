// deviceclass.go — 设备分类与高级准入路由(2026-10-21「设备类型 UNKNOWN
// 与高级存储设备准入」裁决)。
//
// 职责边界:本文件把观察器的传输层证据词(Transport,硬件事实)折叠成
// 分类呈现词与准入路由事实。分类是呈现与路由——它用于默认候选展示、
// 风险提示与执行闸的授权要求,不构成破坏性拒绝条件,与判定(Judgement,
// 安全事实)分开报告(裁决第2/5/11条):
//
//	standard:常规本机盘(SATA/SAS/NVMe/virtio/mmc)——标准候选路径,
//	          无需任何额外授权(裁决第3条);
//	advanced:高级准入类(USB 等非标准 transport)——进入高级候选路径,
//	          破坏性操作要求请求级显式授权(裁决第4/5条);
//	advanced + shared:共享访问类(iSCSI/NVMe-oF)——另要求管理员归属
//	          确认;系统证明不了其他主机并发写的缺席,从不声称已排除
//	          (裁决第8条);
//	unknown:证据不可分类——按高级准入路由(授权 + 归属确认),不自动
//	          拒绝(裁决第5条)。
//
// 伪设备(loop/zram/ram/nbd/fd)与映射设备(md/LVM/dm/crypt/zvol)不进
// 本分类:它们由候选判定的排除腿按证据处置(伪设备 → HOST_SPECIAL_
// DEVICE,holder/zvol → IN_USE),分类词对它们为空——排除靠证据,不靠
// 把分类标成 UNKNOWN 绕过(裁决第6/7条)。
package storage

// 设备分类呈现词(冻结字符串;同表在 api/web 投影)。
const (
	// DeviceClassStandard:常规本机盘,标准候选路径。
	DeviceClassStandard = "standard"
	// DeviceClassAdvanced:高级准入类,破坏性操作需请求级授权。
	DeviceClassAdvanced = "advanced"
	// DeviceClassUnknown:证据不可分类,按高级准入路由。
	DeviceClassUnknown = "unknown"
)

// 风险 token(CreationOption.Risks,冻结字符串;逐字上屏):高级/共享
// 设备成员的方案项携带,UI 据此渲染高级授权与归属确认(FSTab 无关词表)。
const (
	// RiskAdvancedStorageDevice:方案的成员集含高级准入类设备——执行需
	// 请求级 advancedStorage 授权(裁决第4/5条)。
	RiskAdvancedStorageDevice = "ADVANCED_STORAGE_DEVICE"
	// RiskSharedDeviceAccess:方案的成员集含共享访问类设备(iscsi/
	// nvme-fabric 或不可分类)——执行另需 sharedOwnershipConfirmed 归属
	// 确认;系统不声称已排除其他主机并发写(裁决第8条)。
	RiskSharedDeviceAccess = "SHARED_DEVICE_ACCESS"
)

// DeviceClassification 把传输层证据词折叠成分类呈现词与共享访问事实。
// 纯函数:同输入恒同输出;未识别的 transport 词按 unknown 处置(判不了
// 不是判了没有,三态纪律)。
func DeviceClassification(transport string) (class string, shared bool) {
	switch transport {
	case "sata", "sas", "nvme", "virtio", "mmc":
		return DeviceClassStandard, false
	case "usb":
		return DeviceClassAdvanced, false
	case "iscsi", "nvme-fabric":
		return DeviceClassAdvanced, true
	case "", "none":
		// 观察向量未携带,或无底层设备条目的虚拟块设备——后者由候选
		// 判定的排除腿处置,分类词对它无准入语义,如实空词。
		return "", false
	default:
		return DeviceClassUnknown, true
	}
}

// deviceAuthorizationRequirement 报告一个观测设备的破坏性准入要求(执行
// 闸消费;裁决第5/8条):advanced=需请求级 advancedStorage 授权;shared=
// 另需 sharedOwnershipConfirmed 归属确认。标准类与「无传输层证据」的
// 设备两者皆否——分类无证据不得折成拒绝(裁决第2/11条:安全判定独立
// 于分类成立;无证据的设备要么被候选排除腿按证据处置,要么按自身身份
// 闸放行);仅 "unknown"(有设备条目但不可分类)按高级准入路由,且证明
// 不了非共享、需要归属确认。
func deviceAuthorizationRequirement(d ObservedDevice) (advanced, shared bool) {
	switch d.Transport {
	case "usb":
		return true, false
	case "iscsi", "nvme-fabric":
		return true, true
	case "unknown":
		return true, true
	default:
		// sata/sas/nvme/virtio/mmc(标准)、空(观察向量未携带)、none
		// (虚拟块设备,由排除腿处置)。
		return false, false
	}
}
