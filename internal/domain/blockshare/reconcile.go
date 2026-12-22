package blockshare

// reconcile.go — 控制库记录与后端读回的对账域函数（naslo-5rqx）。
//
// 为什么要对账：targetcli/nvmet 的效应经 saveconfig.json 持久、内核态
// 重启重建，产品记录落控制库——两个事实源之间没有事务，漂移可能真实
// 存在（后端腿落了、记录腿没落，或反之；外部手工在宿主上直接改了
// LIO 配置）。装配时装载记录（LoadModel）后与后端读回对账，把漂移逐
// 条 typed 呈现，不静默收敛——收敛动作（重放撤销链、采纳外部配置、
// 拒绝装配）是装配/服务票的显式裁决，对账只负责把事实摆全（诚实
// 降级，拒绝 fail-open）。
//
// 输入形态：records 是 LoadTargets 的装载序；facts 是 Provider 读面
// （LIO 侧即 saveconfig.json 快照的解析产物，nvmet 侧即 configfs 观
// 察）给出的全部 target 观察快照。纯函数、零 IO、同输入恒同输出
// （sharing.ConflictWarnings 同款裁决）。
//
// 比对口径与动词读回证实（model.go confirm*）一致：target 以名字定
// 位、LUN 只结算单元号是否映射（不深度比对 backing 词形——后端会规范
// 化路径，逐字比对会伪报警）、ACL 只比 initiator 名。destroyed 墓碑行
// 参与对账（后端仍显示 = 撤销未生效的残留事实），缺席后端是它的正确
// 终态，不产漂移。

// 对账漂移词汇（Drift.Kind，机器可分支词形，codes.go 的 reason token
// 同型）。每个词都是「两边事实源各执一词」的一腿，不是错误码。
const (
	// DriftTargetMissing：非 destroyed 记录在后端读回里没有该名字的
	// target——记录腿领先于效应腿（或后端配置丢失）。
	DriftTargetMissing = "BLOCKSHARE_TARGET_MISSING_ON_BACKEND"
	// DriftTargetLingering：记录是 destroyed 墓碑而后端读回仍显示该
	// target——销毁腿未生效或 saveconfig 是销毁前快照。
	DriftTargetLingering = "BLOCKSHARE_TARGET_LINGERING_ON_BACKEND"
	// DriftLUNMissing：记录声明该单元号有映射，后端读回没有。
	DriftLUNMissing = "BLOCKSHARE_LUN_MISSING_ON_BACKEND"
	// DriftLUNUnexpected：后端读回有该单元号映射，记录没有声明。
	DriftLUNUnexpected = "BLOCKSHARE_LUN_UNEXPECTED_ON_BACKEND"
	// DriftACLMissing：记录声明该 initiator 已授权，后端读回没有。
	DriftACLMissing = "BLOCKSHARE_ACL_MISSING_ON_BACKEND"
	// DriftACLUnexpected：后端读回有该 initiator 授权，记录没有声明。
	DriftACLUnexpected = "BLOCKSHARE_ACL_UNEXPECTED_ON_BACKEND"
	// DriftUnmanaged：后端读回有该 target，控制库没有任何记录（含墓
	// 墓碑）——外部创建或遗留配置，不在产品管理面内。
	DriftUnmanaged = "BLOCKSHARE_TARGET_UNMANAGED_ON_BACKEND"
)

// Drift 是一条对账漂移：哪个 target（uid 空串=后端侧无记录可指）、
// 哪种词、LUN/ACL 腿时携带单元号或 initiator 名。
type Drift struct {
	Kind      string
	UID       string // 记录身份；DriftUnmanaged 为空串
	Name      string
	LUN       LUNID  // DriftLUN* 携带
	Initiator string // DriftACL* 携带
}

// ReconcileRecords 对账控制库记录与后端读回，逐腿产出漂移。确定性输
// 出序：记录按输入序（LoadTargets 的 created_at,id 序），记录内 LUN
// 按记录升序/事实升序，ACL 按字典序，后端独有 target 按名字字典序收
// 尾。零漂移返回 nil。
func ReconcileRecords(records []Target, facts []TargetFacts) []Drift {
	factsByName := make(map[string]TargetFacts, len(facts))
	for _, f := range facts {
		factsByName[f.Name] = f
	}
	recordsByName := make(map[string]Target, len(records))
	for _, t := range records {
		recordsByName[t.Name] = t
	}

	var out []Drift
	for _, t := range records {
		f, seen := factsByName[t.Name]
		if t.State == StateDestroyed {
			if seen && f.Present {
				out = append(out, Drift{Kind: DriftTargetLingering, UID: t.UID, Name: t.Name})
			}
			continue
		}
		if !seen || !f.Present {
			out = append(out, Drift{Kind: DriftTargetMissing, UID: t.UID, Name: t.Name})
			continue
		}
		// LUN 腿：记录升序报缺失，读回升序报多出（集合比对，不比词形）。
		for _, e := range t.LUNs {
			if !f.HasLUN(e.LUN) {
				out = append(out, Drift{Kind: DriftLUNMissing, UID: t.UID, Name: t.Name, LUN: e.LUN})
			}
		}
		for _, l := range sortedFactLUNs(f) {
			if !t.hasLUN(l) {
				out = append(out, Drift{Kind: DriftLUNUnexpected, UID: t.UID, Name: t.Name, LUN: l})
			}
		}
		// ACL 腿：同形。
		for _, a := range t.ACLs {
			if !f.HasInitiator(a.Initiator) {
				out = append(out, Drift{Kind: DriftACLMissing, UID: t.UID, Name: t.Name, Initiator: a.Initiator})
			}
		}
		for _, i := range sortedFactInitiators(f) {
			if !t.hasACL(i) {
				out = append(out, Drift{Kind: DriftACLUnexpected, UID: t.UID, Name: t.Name, Initiator: i})
			}
		}
	}
	// 后端独有 target：读回里存在、控制库无任何记录（含墓碑）。名字
	// 字典序收尾，输出确定性。
	var unmanaged []string
	for name, f := range factsByName {
		if _, ok := recordsByName[name]; !ok && f.Present {
			unmanaged = append(unmanaged, name)
		}
	}
	sortStrings(unmanaged)
	for _, name := range unmanaged {
		out = append(out, Drift{Kind: DriftUnmanaged, Name: name})
	}
	return out
}

// hasLUN / hasACL 是记录侧的集合成员判定（记录集合的序不变量由
// validateRecord 钉死，这里是装载序之外的防御性线性查）。
func (t Target) hasLUN(id LUNID) bool {
	for _, e := range t.LUNs {
		if e.LUN == id {
			return true
		}
	}
	return false
}

func (t Target) hasACL(initiator string) bool {
	for _, a := range t.ACLs {
		if a.Initiator == initiator {
			return true
		}
	}
	return false
}

// sortedFactLUNs / sortedFactInitiators 把读回集合按可比序取出（输入
// facts 的内部序属 Provider，不参与对账输出序）。
func sortedFactLUNs(f TargetFacts) []LUNID {
	ids := make([]LUNID, 0, len(f.LUNs))
	for _, l := range f.LUNs {
		ids = append(ids, l.LUN)
	}
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j] < ids[j-1]; j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
	return ids
}

func sortedFactInitiators(f TargetFacts) []string {
	names := append([]string(nil), f.ACLs...)
	for i := 1; i < len(names); i++ {
		for j := i; j > 0 && names[j] < names[j-1]; j-- {
			names[j], names[j-1] = names[j-1], names[j]
		}
	}
	return names
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
