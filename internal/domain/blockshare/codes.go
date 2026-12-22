package blockshare

// codes.go — 块共享域的 typed 拒绝词（naslo-kl4r）。
//
// 两层词汇，都在本层定义（冲突判定语义在此层，探测归 Provider）：
//
//  1. 缝级哨兵（Backend 合同词汇）：Provider 的动词用 errors.Is 可匹配
//     的哨兵表达冲突与不可证结局（protection/port.go 同款）。哨兵词是
//     域与未来 LIO/nvmet Provider 之间的合同词汇，探测到什么由 Provider
//     决定，但报上来的词只能是这几个。
//  2. 产品面拒绝 token（Details["reason"]，network/codes.go 同型）：
//     Model 把哨兵与域判定折算成 typed errs 错误时携带的机器可分支词形。
//
// 不新增 wire 错误码：既有 errs 词汇够用的地方用既有码（certs 域同一
// 纪律）——词形非法 SCHEMA_INVALID、重复 ALREADY_EXISTS、缺席 NOT_FOUND、
// 非法转移与腿缺席 DEPENDENCY_BLOCKED、结局不可证 OPERATION_UNCERTAIN；
// 类型特异性全部落在 reason token 与 details 键上。

import "errors"

// 协议监听端口（IANA 注册值，域层钉扎的冲突语义常量）：iSCSI 3260、
// NVMe-oF/TCP 4420。端口是否被占用由 Provider 探测（ErrConflictPortOccupied），
// 端口号本身是产品语义，归本层。
const (
	PortISCSI  = 3260
	PortNVMeOF = 4420
)

// portFor 返回协议的规范监听端口；词表外协议返回 0（不可达分支，
// ProtocolOf 派生的词恒在表内）。
func portFor(p Protocol) int {
	switch p {
	case ProtocolISCSI:
		return PortISCSI
	case ProtocolNVMeOF:
		return PortNVMeOF
	default:
		return 0
	}
}

// 缝级哨兵（Backend 合同词汇）：Provider 动词用 errors.Is 可匹配的哨兵
// 报告真实资源冲突与不可证结局。哨兵之外动词错误表达「typed 拒绝、零
// 副作用」；ErrUncertain 表达「效应已派发、结局拿不到证据」——三态
// 纪律（原则 4），UNCERTAIN 绝不折叠成伪终态，消费方先重观察。
var (
	// ErrConflictTargetExists：同名 target 已存在于后端真实配置
	// （外部创建或残留）。创建一个已存在的事实不是幂等写（network
	// ReasonAlreadyPresent 同款裁决）。
	ErrConflictTargetExists = errors.New("blockshare: target name already exists on the backend")
	// ErrConflictPortOccupied：协议监听端口（iSCSI 3260 / NVMe-oF 4420）
	// 已被占用——占用者是谁、怎么探到的，归 Provider；域只认这个词。
	ErrConflictPortOccupied = errors.New("blockshare: protocol listener port already occupied")
	// ErrConflictBackingOccupied：backing 设备/文件已被本映射之外的
	// 持有方占用（已挂载、别的 target 持有等）。
	ErrConflictBackingOccupied = errors.New("blockshare: backing device is already occupied outside this mapping")
	// ErrUncertain：动词效应不可证（helper 进程被杀、configfs 写入中断
	// 等）。Provider 必须包装此哨兵；消费方不盲重试，先重观察。
	ErrUncertain = errors.New("blockshare: backend outcome cannot be proven (uncertain)")
)

// 产品面拒绝 token（Details["reason"]）：拒绝是决策不是传输错误，
// 每个诚实结局都有机器可分支的词形（network/codes.go 同型）。
const (
	// ReasonTargetDestroyed：动词指向已撤销（destroyed）的 target——
	// 生命周期终态不接受任何动词（含第二次撤销）。
	ReasonTargetDestroyed = "BLOCKSHARE_TARGET_DESTROYED"
	// ReasonMapVolumeFirst：正向链序——created（无映射）的 target 上
	// 不接受 ACL 授权，先映射卷（创建 target→映射卷→ACL 的正向链）。
	ReasonMapVolumeFirst = "BLOCKSHARE_MAP_VOLUME_FIRST"
	// ReasonRevokeACLsFirst：反向链序——published（有 ACL）的 target 上
	// 不撤映射，先撤 ACL（先断后撤：对仍在连接的 initiator 抽走 LUN
	// 是对外的 I/O 错误源；与 sharing 撤权「先断后删」同款裁决）。
	ReasonRevokeACLsFirst = "BLOCKSHARE_REVOKE_ACLS_FIRST"
	// ReasonIntentNotEffective：动作已执行（含 Provider 回执无错）而
	// 强制读回证明意图事实不成立——未生效如实回答，绝不折成成功
	// （写后必观察，原则 1；network ReasonIntentNotEffective 同型）。
	ReasonIntentNotEffective = "BLOCKSHARE_INTENT_NOT_EFFECTIVE"
	// ReasonPortOccupied：端口冲突（ErrConflictPortOccupied 的产品面
	// 词形；details["port"] 携带协议规范端口 3260/4420）。
	ReasonPortOccupied = "BLOCKSHARE_PORT_OCCUPIED"
	// ReasonBackingOccupied：设备冲突（ErrConflictBackingOccupied 的
	// 产品面词形）。
	ReasonBackingOccupied = "BLOCKSHARE_BACKING_OCCUPIED"
	// ReasonBackingInvalid：VolumeSource 缝解析出的 backing 不满足
	// 合同（Kind 词表外、Path 非绝对路径）——装配合同破坏，typed
	// INTERNAL（fail-closed，不把合同破坏折成产品拒绝）。
	ReasonBackingInvalid = "BLOCKSHARE_BACKING_INVALID"
)
