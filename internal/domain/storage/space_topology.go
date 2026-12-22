package storage

import (
	"sort"
)

// 空间拓扑投影(naslo-d3z.6;architecture.md §3.1「允许嵌套空间及一盘多
// 空间,展示父子关系和重叠警告,不能按容量简单累加重复承载的空间」、
// §5.3「允许嵌套 Storage Space,但要检测父子关系并警告」)。
//
// 纯投影:输入空间行 + 绑定行 + 一次设备观察快照,输出逐空间关系与去重
// 容量聚合。零 SQL——行由调用方经 ListSpaces/ListBindings 与设备扫描台账
// 读出后传入。嵌套判定消费宿主真实路径(每绑定一次 EvalSymlinks,naslo-
// ukf44 腿③,§5.1「父子关系按规范化真实路径的祖先关系确定」:经未解析
// 路径纳管的绑定字面嵌套与真实嵌套可以分叉,授权继承按真实路径求值,投
// 影不得是第二裁判);输出由输入行 + 宿主路径解析事实共同决定,不再宣称
// 与宿主状态无关。
//
// 三类关系判定:
//   - 嵌套(NESTED_UNDER / CARRIES):本空间绑定路径解析后的真实路径严格
//     位于对方真实路径之下(段边界;相等不算——同根两空间分不出父子,
//     只按共享关系报)。跨文件系统的挂载套挂载同样成立(路径事实);此
//     时容量各自独立,聚合不因嵌套去重,因共享文件系统去重。
//   - 共享后端文件系统(SHARED_BACKEND_FS):两绑定携带同一非空 fs_uuid
//     ——同一后端文件系统,内容重复承载(一盘多空间的同盘形态):聚合
//     时该组只计一次,UI 对格式化/销毁/移除呈现跨空间警告。
//   - 共享物理盘(SHARED_DISK):fs_uuid 不同(或一方缺席),而 wwn 或
//     serial 相同——同一物理盘上的不同文件系统(分区形态):容量各自
//     独立可加,但盘级破坏性动作波及同盘全部空间,警告面需要这条关系。
//
// 容量聚合(不重复计数的钉面):按非空 fs_uuid 分组,每组容量取扫描台账
// 上携带该 fs_uuid 的设备容量(代表设备=MajorMinor 字典序第一,确定性;
// 多设备后端如 Btrfs/mdadm 聚合的真实容量语义归后端 Provider,本投影不
// 虚构聚合公式,只取一个代表并如实标注)。扫描缺席的组 Observed=false
// ——缺席不是 0,聚合以 UnobservedFS 如实声明"看不全";无绑定行
// (External)的空间无容量事实(UnboundSpaces),同样不是 0。TotalBytes
// 只累加 Observed 组——重复承载的空间永不二次入账。
//
// 判不了的关系如实不报:真实路径不可证(解析失败)/路径缺席/相等/无强
// 字段重合的绑定点对不产生任何关系行——警告缺席只意味着"无可证关系"
// (现有关系词表没有「不可证」词元,不发明新词),绝不把不可证读成
// "无关系"上屏;破坏性动作的执行闸(destructive_gate/destroy-precheck)
// 独立 fail-closed 重核,不依赖本投影。

// 关系种类词表(冻结 UPPER_SNAKE,逐字上屏/wire,消费方直接渲染)。
const (
	// RelNestedUnder:本空间的绑定路径严格位于对方空间的绑定路径之下
	// (子 → 父方向)。
	RelNestedUnder = "NESTED_UNDER"
	// RelCarries:对方空间的绑定路径严格位于本空间的绑定路径之下
	// (父 → 子方向)。
	RelCarries = "CARRIES"
	// RelSharedBackendFS:对方空间与本空间绑定同一后端文件系统(非空
	// fs_uuid 相同)——容量重复承载,聚合不得二次累加。
	RelSharedBackendFS = "SHARED_BACKEND_FS"
	// RelSharedDisk:对方空间与本空间绑定同一物理盘(wwn 或 serial 相同
	// 且非空,fs_uuid 不同或缺席)——不同文件系统,盘级破坏性动作波及
	// 双方。
	RelSharedDisk = "SHARED_DISK"
)

// SpaceRelation 是一条跨空间关系:Kind 是冻结词表 token,OtherSpaceUID
// 指向关系另一方(展示名由消费方按空间行解析,本投影不复制名称)。
type SpaceRelation struct {
	OtherSpaceUID string
	Kind          string
}

// BackendFSCapacity 是一个后端文件系统组的容量事实:FsUUID 是组键,
// SpaceUIDs 是绑定其上的全部空间(空间输入序,确定性);BytesTotal 是
// 代表设备容量,Observed=false 表示扫描台账没有携带该 fs_uuid 的设备
// ——无观察事实,不得读成 0。
type BackendFSCapacity struct {
	FsUUID     string
	SpaceUIDs  []string
	BytesTotal int64
	Observed   bool
}

// CapacityAggregate 是去重容量聚合:每个不同后端文件系统只计一次。
type CapacityAggregate struct {
	// BackendFSCount 是非空 fs_uuid 的不同后端文件系统组数。
	BackendFSCount int
	// Groups 是逐组容量事实(fs_uuid 字典序,确定性)。
	Groups []BackendFSCapacity
	// TotalBytes 只累加 Observed 组的 BytesTotal——同组多空间不重复
	// 累加,未观察组不冒充 0。
	TotalBytes int64
	// UnobservedFS 是无扫描容量事实的组数(看不全的如实声明)。
	UnobservedFS int
	// UnboundSpaces 是无绑定行空间数(External 常态;无容量事实)。
	UnboundSpaces int
}

// SpaceTopologyEntry 是一个空间的拓扑行:该空间与同批次其他空间的全部
// 可证关系(Kind,OtherSpaceUID 字典序,确定性)。
type SpaceTopologyEntry struct {
	SpaceUID  string
	Relations []SpaceRelation
}

// SpaceTopology 是一次拓扑投影:逐空间关系 + 去重容量聚合。
type SpaceTopology struct {
	Spaces    []SpaceTopologyEntry
	Aggregate CapacityAggregate
}

// BuildSpaceTopology 计算空间拓扑投影。spaces 是呈现顺序(ListSpaces 的
// name,id 序);bindings 是绑定行(ListBindings 序,space_id UNIQUE 约束
// 下每空间至多一行,重复输入取首行);devices 是一次设备观察快照(最新
// 已结算扫描的判定集,顺序不限——代表设备挑选是确定性的)。绑定路径的
// 真实路径解析每空间恰一次(解析失败 = 嵌套判定不可证,如实不报关系)。
func BuildSpaceTopology(spaces []Space, bindings []Binding, devices []ObservedDevice) SpaceTopology {
	out := SpaceTopology{}
	bindingOf := make(map[string]Binding, len(bindings))
	for _, b := range bindings {
		if _, seen := bindingOf[b.SpaceUID]; !seen {
			bindingOf[b.SpaceUID] = b
		}
	}
	// 真实路径解析(每空间一次;§5.1,naslo-ukf44 腿③):解析失败的条目
	// proven=false——嵌套判定 fail-closed,不可证的真实路径不构成可证祖
	// 先关系(投影不报关系,绝不回落字面比较)。
	realOf := make(map[string]resolvedBindingPath, len(bindingOf))
	for uid, b := range bindingOf {
		real, ok := resolveBindingPath(b.Path)
		realOf[uid] = resolvedBindingPath{real: real, proven: ok}
	}

	// 逐空间关系:点对判定只在两空间都有绑定时进行。
	for _, s := range spaces {
		entry := SpaceTopologyEntry{SpaceUID: s.UID}
		b1, ok := bindingOf[s.UID]
		if !ok {
			out.Aggregate.UnboundSpaces++
			out.Spaces = append(out.Spaces, entry)
			continue
		}
		for _, other := range spaces {
			if other.UID == s.UID {
				continue
			}
			b2, ok := bindingOf[other.UID]
			if !ok {
				continue
			}
			for _, kind := range pairRelations(b1, b2, realOf[s.UID], realOf[other.UID]) {
				entry.Relations = append(entry.Relations, SpaceRelation{OtherSpaceUID: other.UID, Kind: kind})
			}
		}
		sortRelations(entry.Relations)
		out.Spaces = append(out.Spaces, entry)
	}

	// 容量聚合:按非空 fs_uuid 分组,每组只计一次。
	groupOrder := make([]string, 0, len(bindings))
	groupMembers := make(map[string][]string)
	for _, s := range spaces {
		b, ok := bindingOf[s.UID]
		if !ok || b.FsUUID == "" {
			continue
		}
		if _, seen := groupMembers[b.FsUUID]; !seen {
			groupOrder = append(groupOrder, b.FsUUID)
		}
		groupMembers[b.FsUUID] = append(groupMembers[b.FsUUID], s.UID)
	}
	sort.SliceStable(groupOrder, func(i, j int) bool { return groupOrder[i] < groupOrder[j] })
	agg := CapacityAggregate{BackendFSCount: len(groupOrder)}
	for _, fsUUID := range groupOrder {
		group := BackendFSCapacity{FsUUID: fsUUID, SpaceUIDs: groupMembers[fsUUID]}
		if dev, ok := representativeDevice(devices, fsUUID); ok {
			group.Observed = true
			group.BytesTotal = dev.SizeBytes
			agg.TotalBytes += dev.SizeBytes
		} else {
			agg.UnobservedFS++
		}
		agg.Groups = append(agg.Groups, group)
	}
	out.Aggregate.Groups = agg.Groups
	out.Aggregate.BackendFSCount = agg.BackendFSCount
	out.Aggregate.TotalBytes = agg.TotalBytes
	out.Aggregate.UnobservedFS = agg.UnobservedFS
	return out
}

// resolvedBindingPath 是一条绑定路径的真实路径解析事实(§5.1):proven
// = 解析成功;不可证时嵌套判定 fail-closed(不构成可证祖先关系)。
type resolvedBindingPath struct {
	real   string
	proven bool
}

// pairRelations 判定两绑定(b1 视角对 b2)的可证关系集合:共享判定对称;
// 嵌套按解析后真实路径的前缀方向定调用方的角色(b2 真实路径在 b1 真实
// 路径之下 = 调用方 CARRIES;b1 在 b2 之下 = 调用方 NESTED_UNDER;相等两
// 向都不成立——RealUnderAncestor 的相等排除)。任一侧真实路径不可证:嵌
// 套判不了就不报(无可证祖先关系,现有关系词表没有「不可证」词元,不
// 发明新词;执行闸独立 fail-closed 重核,不依赖本投影)。
func pairRelations(b1, b2 Binding, r1, r2 resolvedBindingPath) []string {
	var rels []string
	sameFS := b1.FsUUID != "" && b1.FsUUID == b2.FsUUID
	if sameFS {
		rels = append(rels, RelSharedBackendFS)
	} else if (b1.WWN != "" && b1.WWN == b2.WWN) || (b1.Serial != "" && b1.Serial == b2.Serial) {
		// fs 不同或缺席而硬件身份重合:同一物理盘,不同文件系统。
		rels = append(rels, RelSharedDisk)
	}
	if r1.proven && r2.proven {
		switch {
		case RealUnderAncestor(r2.real, r1.real):
			rels = append(rels, RelCarries)
		case RealUnderAncestor(r1.real, r2.real):
			rels = append(rels, RelNestedUnder)
		}
	}
	return rels
}

// representativeDevice 从观察快照里挑携带该 fs_uuid 的代表设备:
// MajorMinor 字典序第一(boot 期内核身份,确定性,与输入顺序无关)。
func representativeDevice(devices []ObservedDevice, fsUUID string) (ObservedDevice, bool) {
	var best ObservedDevice
	found := false
	for _, d := range devices {
		if d.UUID != fsUUID {
			continue
		}
		if !found || d.MajorMinor < best.MajorMinor {
			best = d
			found = true
		}
	}
	return best, found
}

// sortRelations 把关系行排成 (Kind, OtherSpaceUID) 字典序(确定性投影)。
func sortRelations(rels []SpaceRelation) {
	sort.SliceStable(rels, func(i, j int) bool {
		if rels[i].Kind != rels[j].Kind {
			return rels[i].Kind < rels[j].Kind
		}
		return rels[i].OtherSpaceUID < rels[j].OtherSpaceUID
	})
}
