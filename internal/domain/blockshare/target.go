package blockshare

// target.go — 块共享产品对象与显式状态机（naslo-kl4r）。
//
// Target 是产品事实聚合：一个 iSCSI target 或 NVMe-oF subsystem 的 NAS
// 侧身份（UID + 后端名字 + 派生协议）、生命周期状态、LUN 映射集与 ACL
// 集。状态机表达「这块 target 此刻配置成什么样」：
//
//	created    已创建，无映射无 ACL——不对外服务任何东西；
//	mapped     ≥1 条 LUN 映射，无 ACL——存储已挂上，尚无 initiator 获准；
//	published  ≥1 条映射且有 ACL——对获准的 initiator 服务；
//	destroyed  已撤销（终态墓碑，读回可见）。
//
// 转移沿生命周期链：正向 创建→映射→ACL；撤销沿反向链 撤 ACL→撤映射→
// 销毁（先断后撤：对仍在连接的 initiator 抽走 LUN 是对外 I/O 错误源，
// sharing 撤权「先断后删」同款裁决）。转移表显式枚举（legalFrom），
// 表外转移 typed 拒绝（codes.go 的 reason token 给出具体链序原因）。
//
// 排序不变量：LUNs 按 LUN id 升序、ACLs 按 initiator 名字典序维护，
// 动词插入时保持，读回快照原样携带（确定性呈现，不靠读的时候排序）。

import "fmt"

// LUNID 是 target 内的块单元号（iSCSI 的 LUN 号 / NVMe-oF 的 namespace
// id 的产品统一词）。域内只钉非负；协议相关取值范围（LIO 的 lun 上限、
// nvmet 的 nsid 0 保留）归 Provider 竖切钉死。
type LUNID int

// LUNMap 是一条卷映射：target 内的单元号 → 卷引用。
type LUNMap struct {
	LUN     LUNID
	Backing VolumeRef
}

// ACL 是一条 initiator 授权：获准连接本 target 的 initiator 名
// （词形随 target 协议族：iSCSI→IQN，NVMe-oF→NQN）。
type ACL struct {
	Initiator string
}

// TargetState 是 target 生命周期状态词（wire 可见的封闭词表）。
type TargetState string

const (
	StateCreated   TargetState = "created"
	StateMapped    TargetState = "mapped"
	StatePublished TargetState = "published"
	StateDestroyed TargetState = "destroyed"
)

// Target 是块共享 target 的产品事实聚合（读回快照；动词返回克隆，
// 调用方拿到的切片与 Model 内部状态不共享底层数组）。
type Target struct {
	UID      string      // NAS 侧稳定身份（ids.NewUID("bs-")）
	Name     string      // 后端身份词（iqn./nqn. 词形，ValidateTargetName 钉形）
	Protocol Protocol    // 从名字前缀派生，与名字不可漂移
	State    TargetState // 显式状态机状态
	LUNs     []LUNMap    // LUN id 升序
	ACLs     []ACL       // initiator 名字典序
}

// verb 是生命周期动词词（状态机表的键；域内词汇）。
type verb string

const (
	verbMapVolume       verb = "map-volume"
	verbUnmapVolume     verb = "unmap-volume"
	verbGrantInitiator  verb = "grant-initiator"
	verbRevokeInitiator verb = "revoke-initiator"
	verbTearDown        verb = "tear-down"
)

// legalFrom 是显式状态机转移表：每个动词接受的源状态枚举。CreateTarget
// 不在表内（无源状态，∅→created）。表外转移一律 typed 拒绝；每个非法
// 源状态的具体链序原因由动词在拒绝时给出（ReasonTargetDestroyed /
// ReasonMapVolumeFirst / ReasonRevokeACLsFirst）。
//
//	verb            created  mapped  published  destroyed
//	map-volume        ✓        ✓        ✓          ✗
//	unmap-volume      ✗        ✓        ✗          ✗
//	grant-initiator   ✗        ✓        ✓          ✗
//	revoke-initiator  ✗        ✗        ✓          ✗
//	tear-down         ✓        ✓        ✓          ✗
var legalFrom = map[verb][]TargetState{
	verbMapVolume:       {StateCreated, StateMapped, StatePublished},
	verbUnmapVolume:     {StateMapped},
	verbGrantInitiator:  {StateMapped, StatePublished},
	verbRevokeInitiator: {StatePublished},
	verbTearDown:        {StateCreated, StateMapped, StatePublished},
}

// transitionAllowed 报告 (v, s) 是否在转移表内。
func transitionAllowed(v verb, s TargetState) bool {
	for _, from := range legalFrom[v] {
		if from == s {
			return true
		}
	}
	return false
}

// clone 返回深拷贝快照（切片不共享底层数组）。
func (t Target) clone() Target {
	out := t
	if len(t.LUNs) > 0 {
		out.LUNs = make([]LUNMap, len(t.LUNs))
		copy(out.LUNs, t.LUNs)
	}
	if len(t.ACLs) > 0 {
		out.ACLs = make([]ACL, len(t.ACLs))
		copy(out.ACLs, t.ACLs)
	}
	return out
}

// upsertLUN 按 LUN id 升序插入一条映射；id 已存在时 panic（调用方在
// 准入处 typed 拒绝过重复映射，这里是排序不变量的最后防线）。
func (t *Target) upsertLUN(m LUNMap) {
	for i, e := range t.LUNs {
		if e.LUN == m.LUN {
			panic(fmt.Sprintf("blockshare: duplicate lun %d reached the record invariant", m.LUN))
		}
		if e.LUN > m.LUN {
			t.LUNs = append(t.LUNs[:i], append([]LUNMap{m}, t.LUNs[i:]...)...)
			return
		}
	}
	t.LUNs = append(t.LUNs, m)
}

// dropLUN 移除指定 id 的映射，报告是否命中。
func (t *Target) dropLUN(id LUNID) bool {
	for i, e := range t.LUNs {
		if e.LUN == id {
			t.LUNs = append(t.LUNs[:i], t.LUNs[i+1:]...)
			return true
		}
	}
	return false
}

// upsertACL 按 initiator 名字典序插入一条授权；已存在时 panic（同上，
// 准入处已 typed 拒绝）。
func (t *Target) upsertACL(a ACL) {
	for i, e := range t.ACLs {
		if e.Initiator == a.Initiator {
			panic(fmt.Sprintf("blockshare: duplicate initiator %q reached the record invariant", a.Initiator))
		}
		if e.Initiator > a.Initiator {
			t.ACLs = append(t.ACLs[:i], append([]ACL{a}, t.ACLs[i:]...)...)
			return
		}
	}
	t.ACLs = append(t.ACLs, a)
}

// dropACL 移除指定 initiator 的授权，报告是否命中。
func (t *Target) dropACL(initiator string) bool {
	for i, e := range t.ACLs {
		if e.Initiator == initiator {
			t.ACLs = append(t.ACLs[:i], t.ACLs[i+1:]...)
			return true
		}
	}
	return false
}
