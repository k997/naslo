package network

// 管理面存活预检(票面验收:「配置变更不得锁死管理面」,fail-closed)。
//
// 管理路径的判定只消费观察事实:一条链路是管理路径载体,当且仅当——
//   - 不是回环(回环永远不可远程到达,不构成管理路径);
//   - 不在任何 master 之下(master 成员是转发 fabric 的收编端口,
//     不是管理端点;样本里 veth@桥 成员即此形态);
//   - 标志集含 UP 且 operstate 是 UP 或 UNKNOWN(UNKNOWN 是设备类型不
//     报状态的诚实形态:tun/ppp 类链路 flags UP 即可用,样本里
//     tailscale0 是活证据);operstate DOWN(如 NO-CARRIER 的 bridge)
//     不算,哪怕它带着全局地址;
//   - 携带至少一个全局作用域地址。
//
// 残余风险如实声明:预检之后、执行之前链路状态可能独立变化——这层
// 残余由 architecture.md §10 钉死的远程修改流程兜底(应用前安排限时
// 回退,naslo-dz8.2);预检的责任是把「按当前证据可证明会锁死」的
// 组合全部挡下。
//
// 证据缺口 fail-closed:链路不在观察里、状态未知标志不明、地址集缺失
// ——一律按「不构成存活路径」处理(诚实降级,拒绝把拿不准当安全)。

// AdminPath 是一条当前可用的远程管理路径。
type AdminPath struct {
	Link string // 载体链路名
	Addr string // 该链路上的一个全局地址(CIDR)
}

// adminPathEligible 判定链路是否为管理路径载体(只看观察事实)。
func adminPathEligible(l Link) bool {
	if l.LinkKind == "loopback" || l.Name == "lo" {
		return false
	}
	if l.Master != "" {
		return false // master 成员是转发 fabric,不是管理端点
	}
	up := false
	for _, f := range l.Flags {
		if f == "UP" {
			up = true
			break
		}
	}
	if !up {
		return false
	}
	switch l.OperState {
	case "UP", "UNKNOWN":
		return true
	default:
		// DOWN/""(未知)/其他:证据不足以证明可达,不算。
		return false
	}
}

// AdminPaths 列出观察里当前可用的全部管理路径。
func AdminPaths(obs Observation) []AdminPath {
	var paths []AdminPath
	for _, l := range obs.Links {
		if !adminPathEligible(l) {
			continue
		}
		for _, a := range l.Addrs {
			if a.Scope == "global" {
				paths = append(paths, AdminPath{Link: l.Name, Addr: a.CIDR})
			}
		}
	}
	return paths
}

// CheckAdminPathSurvival 把投影后的每链路全局地址集(projected;未触及
// 链路的集合 = 观察原样)过一遍存活判定:至少一条管理路径存活才放行。
// 返回存活路径;空集 = 变更会锁死管理面。
func CheckAdminPathSurvival(obs Observation, projectedGlobal map[string]map[string]bool) (bool, []AdminPath) {
	var surviving []AdminPath
	for _, l := range obs.Links {
		if !adminPathEligible(l) {
			continue
		}
		addrs, ok := projectedGlobal[l.Name]
		if !ok {
			// 投影缺口:该链路不在投影里。证据缺口按不存活处理——
			// 但未触及链路的投影由 PreviewApply 全量铺底,缺口只可能
			// 是调用方构造错误,这里不猜补。
			continue
		}
		for addr := range addrs {
			surviving = append(surviving, AdminPath{Link: l.Name, Addr: addr})
		}
	}
	return len(surviving) > 0, surviving
}
