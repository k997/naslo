package blockshare

// port.go — 块共享 Provider 缝（naslo-kl4r）。
//
// 分层裁决（architecture.md §2、§5.4）：块共享的真实后端（LIO/targetcli
// 或 Linux nvmet，feature-provider-matrix §12）由 Feature Provider 实现，
// 发现/观察、理解配置、安全变更与验证归 Provider；域认识的是产品事实
// （target/LUN/ACL）与缝合同词汇。域永不 import providers（archtest
// 规则 (a)）；生产装配在 cmd/nasd 把 Provider 适配进来，两 Provider 的
// 实现票是 naslo-55i 拆票 2/4、3/4。
//
// 合同（每一条都被 blocksharetest.RunProviderContract 钉测，Provider
// 竖切复用同一套）：
//
//   - 读回优先（原则 1）：每个动词返回的 TargetFacts 必须来自
//     Provider 自己的观察面（configfs 状态重读），安静的回执不自证
//     成功——「 enact 了」与「观察到生效了」是两个事实，只交付后者；
//   - 哨兵词汇（codes.go）：真实资源冲突包 ErrConflict*（errors.Is
//     可匹配），结局不可证包 ErrUncertain（三态纪律：UNCERTAIN 绝不
//     折叠成伪终态）；哨兵之外动词错误表达「typed 拒绝、零副作用」；
//   - 探测归 Provider：Probe 报告管理面是否可用及其自述（版本/来源
//     词），域不解释细节；端口/设备占用等真实资源冲突的探测发生在
//     Provider 动词内，词汇钉在域层；
//   - 对缺席 target 的动词 typed 拒绝（零副作用），Observe 对缺席
//     target 返回 Present=false——缺席是观察事实，不是拒绝。

import "context"

// LUNFact 是 Provider 观察面读到的一条映射事实。Backing 是后端身份词
// （设备节点/文件路径等，属 Provider 词汇）；域只结算「该单元号是否有
// 映射」，不深度比对 backing 词形（后端会规范化路径——逐字比对会伪
// 报警；Provider 回执的真实性由其竖切与合同测试钉死）。
type LUNFact struct {
	LUN     LUNID
	Backing string
}

// TargetFacts 是一个 target 的 Provider 侧观察快照（Provider 自己的
// 读面，不是回执转述）。
type TargetFacts struct {
	Name    string    // 后端身份词
	Present bool      // target 存在于后端真实配置
	LUNs    []LUNFact // 观察到的映射
	ACLs    []string  // 观察到的 initiator 授权词
}

// HasLUN 报告该单元号是否在观察里。
func (f TargetFacts) HasLUN(id LUNID) bool {
	for _, l := range f.LUNs {
		if l.LUN == id {
			return true
		}
	}
	return false
}

// HasInitiator 报告该 initiator 是否在观察里。
func (f TargetFacts) HasInitiator(name string) bool {
	for _, a := range f.ACLs {
		if a == name {
			return true
		}
	}
	return false
}

// ProbeFacts 是后端资格探测读（探测归 Provider）：管理面是否应答 +
// 自述词（版本/来源，域不解释，供呈现）。探测失败以错误表达，不伪装
// 成 Present=false 的成功观察（unknown ≠ absent，三态纪律）。
type ProbeFacts struct {
	Present bool
	Detail  string
}

// Backend 是块共享 Provider 缝：一个协议后端的管理面适配（LIO 与
// nvmet 各一，同合同）。name 参数统一是域层词形校验过的 target 名
// （iqn./nqn. 词形）；Provider 对名字与后端词形的一致性负责。
type Backend interface {
	// Probe 探测管理面资格（包/二进制/版本/服务存在性——探测归
	// Provider，feature-provider-matrix §16 的 Probe 面）。
	Probe(ctx context.Context) (ProbeFacts, error)

	// CreateTarget 在后端创建空 target。回执必须是创建后的重读：
	// Present=false 的回执不是成功。后端已有同名 target 包
	// ErrConflictTargetExists；监听端口被占包 ErrConflictPortOccupied；
	// 结局不可证包 ErrUncertain。
	CreateTarget(ctx context.Context, name string) (TargetFacts, error)

	// DestroyTarget 从后端移除一个空 target（无映射无 ACL；调用方
	// Model 保证只在清空后调用）。回执是移除后的重读：Present 必须
	// 为 false。
	DestroyTarget(ctx context.Context, name string) (TargetFacts, error)

	// MapLUN 把 backing 映射到 target 的单元号。回执是映射后的重读。
	// backing 被占用包 ErrConflictBackingOccupied；单元号超出协议范围
	// 是 Provider 的 typed 拒绝（协议取值范围归 Provider 钉死）。
	MapLUN(ctx context.Context, name string, lun LUNID, backing ResolvedVolume) (TargetFacts, error)

	// UnmapLUN 摘除 target 的一个单元号映射。回执是摘除后的重读。
	UnmapLUN(ctx context.Context, name string, lun LUNID) (TargetFacts, error)

	// GrantInitiator 给 target 增加 ACL 条目（获准 initiator）。
	// 回执是授权后的重读。
	GrantInitiator(ctx context.Context, name, initiator string) (TargetFacts, error)

	// RevokeInitiator 撤销 target 的一个 ACL 条目。回执是撤销后的重读。
	RevokeInitiator(ctx context.Context, name, initiator string) (TargetFacts, error)

	// Observe 重读后端上该 target 的观察快照：缺席返回 Present=false
	// 的快照（缺席是事实不是拒绝）；观察通道失败以错误表达。
	Observe(ctx context.Context, name string) (TargetFacts, error)
}
