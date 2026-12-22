package apps

// discovery.go — 已运行容器发现面(naslo-6xx.15):引擎全量观察 → 与
// 管理册差集 = External 候选 → 只读呈现。architecture.md §4.1 逐字:
// 「发现是只读建议,不自动改配置、挂载、创建账号或授予管理权限」;
// §3.2:「同一真实实例经不同协议入口发现时复用一份登记」。本面零写
// 路径:不改记录、不发引擎动词、不触碰任何容器——钉测锁定。
//
// # 接缝形状
//
// EngineObserver 是消费者侧小接口(Runtime/ComposePrecheck 同款:接口
// 声明在域,实现由装配注入 appsruntime 适配器;域不 import providers)。
// nil 是诚实缺席:DiscoverExternal/ImportRunning typed DEPENDENCY_
// BLOCKED,与 Runtime nil 的生命周期动词同款纪律(原则 5,拒绝 fail-
// open)。回执三值 Known/Err 逐字透传(podman 判别的 CONTAINER_ENGINE_
// UNSUPPORTED、探测失败的 CONTAINER_RUNTIME_UNAVAILABLE 都在 Err 里
// 如实上抛,域层不翻译不折算)。
//
// # 差集规则(管理册 = Active 且有 compose 面的 App 行)
//
// 一个运行容器归入 External 候选,当且仅当:
//
//   - 它的 compose 项目锚(com.docker.compose.project)不等于任何
//     Active 应用的派生项目名(ProjectName(uid)——管理容器全部带此
//     锚,精确差集);且
//   - 它的 compose 声明锚(config_files)不等于任何 Active 应用的
//     ComposePath(已导入实例的"复用一份登记"关联;否则导入后的应用
//     会在下次发现里再次被列成 External,自相矛盾)。
//
// 候选按项目分组;无可读 compose 锚的容器以"独立容器"呈现:importable
// =false——NAS 经 compose 声明管理应用,收编裸容器等于转换发明声明
// (§7「不发明编排语言」;6xx.2 导入语义「不转换不改写」),如实标不可
// 导入,绝不默默吞掉(发现面呈现全部事实)。多文件/声明证据不一致的
// 项目候选同样如实标不可导入并携带原因。

import (
	"context"
	"sort"

	"naslo/internal/errs"
)

// EngineObserver 是引擎全量观察的消费者侧缝(发现/导入两动词共用)。
// ProjectName 暴露引擎侧派生项目名词汇(生命周期动词运行的同一派生,
// 一条派生一个出处——providers/container/naming.go,经装配适配器进域)。
type EngineObserver interface {
	// EngineContainers 观察引擎全部运行容器(三值合同;Known=false 时
	// Err 携带 typed 降级,容器无定义)。
	EngineContainers(ctx context.Context) EngineContainersReceipt
	// ProjectName 派生一个应用 id 的引擎侧 compose 项目名(与生命周期
	// 动词同一条派生)。
	ProjectName(appID string) string
}

// EngineContainer 是一行引擎观察(引擎原词如实;compose 锚 label 是
// 可读证据,读不出 = 空串,不猜)。
type EngineContainer struct {
	ID    string
	Name  string
	Image string
	State string
	// Project 是 compose 项目锚(com.docker.compose.project;空 = 无
	// 可靠证据)。
	Project string
	// ComposePath 是 compose 声明锚(config_files 单文件形;空 = 无
	// 可靠证据)。
	ComposePath string
	// MultiFileCompose:声明证据记录了多个文件(单路径不可证)。
	MultiFileCompose bool
}

// EngineContainersReceipt 是观察腿的三值回执(Known/Err;settle 事实
// 属 provider 面,发现视图不投影)。
type EngineContainersReceipt struct {
	Known      bool
	Containers []EngineContainer
	Err        error
}

// ExternalCandidateContainer 是候选里的一个容器(引擎原词)。
type ExternalCandidateContainer struct {
	ID    string
	Name  string
	Image string
	State string
}

// ExternalCandidate 是一个 External 候选(呈现 + 可导入性如实标注;
// ContainerIDs 是用户确认身份的回传锚——ImportRunning 以它对现场重验,
// §3.2「确认真实身份」,防同名继承)。
type ExternalCandidate struct {
	// Project 是 compose 项目名("" = 独立容器候选)。
	Project string
	// ComposePath 是声明证据(单文件形;空 = 无可靠证据)。
	ComposePath string
	// MultiFileCompose:声明证据记录了多个文件。
	MultiFileCompose bool
	// Importable=false 时 NotImportableReason 携带诚实原因;导入动词对
	// 不可导入候选一律 typed 拒绝(证据在导入时现场重验,本标注只是
	// 呈现面的同一事实)。
	Importable          bool
	NotImportableReason string
	// Containers 按 ID 排序(确定性呈现);ContainerIDs 同序(ID 全集 =
	// 身份确认锚)。
	Containers   []ExternalCandidateContainer
	ContainerIDs []string
}

// DiscoveryView 是一次发现的只读应答(候选按项目名/容器 ID 确定性排序;
// 空列表 = 没有管理册之外的运行容器,诚实事实)。
type DiscoveryView struct {
	Candidates []ExternalCandidate
}

// 候选不可导入的诚实原因(呈现词汇;导入动词的拒绝以现场重验为准)。
const (
	reasonNoComposeEvidence = "no readable compose-project evidence on the container; naslo manages applications through compose declarations and adopting a bare container would be a conversion (导入不转换)"
	reasonMultiFile         = "the compose evidence records multiple config files; the single declaration these containers run from cannot be proven"
	reasonDisagreement      = "the project's containers disagree on the compose-file evidence; the declaration cannot be correlated"
)

// DiscoverExternal 发现本机已运行、但不在管理册的容器(只读;§4.1)。
// 门序:observer 未接线 DEPENDENCY_BLOCKED(诚实缺席)→ 观察腿三值
// 逐字(podman/探测失败如实)→ 差集分组。零记录写入、零引擎动词。
func (s *Service) DiscoverExternal(ctx context.Context) (DiscoveryView, error) {
	if s.observer == nil {
		return DiscoveryView{}, errs.E(errs.CodeDependencyBlocked,
			"no container engine observer is wired; running-container discovery cannot be served")
	}
	r := s.observer.EngineContainers(ctx)
	if !r.Known {
		if r.Err == nil {
			// Port contract defense(lifecycle.drive 同款):不可证回执
			// 没有 typed 降级是适配器违约,绝不是全清。
			return DiscoveryView{}, errsInternal("apps: engine observer returned an unprovable listing with no error")
		}
		return DiscoveryView{}, r.Err
	}
	active, err := s.ListApps(ctx)
	if err != nil {
		return DiscoveryView{}, err
	}
	managedProjects := map[string]string{} // 派生项目名 → 应用 uid
	importedPaths := map[string]string{}   // 已导入声明路径 → 应用 uid
	for _, a := range active {
		if a.ComposePath == "" {
			continue // Official 等无 compose 面的记录在本观察面没有容器锚
		}
		managedProjects[s.observer.ProjectName(a.UID)] = a.UID
		importedPaths[a.ComposePath] = a.UID
	}

	type group struct {
		cand     ExternalCandidate
		disagree bool
	}
	groups := map[string]*group{}
	var standalones []ExternalCandidate
	add := func(c EngineContainer) *group {
		g := groups[c.Project]
		if g == nil {
			g = &group{cand: ExternalCandidate{Project: c.Project}}
			groups[c.Project] = g
		}
		g.cand.Containers = append(g.cand.Containers, ExternalCandidateContainer{
			ID: c.ID, Name: c.Name, Image: c.Image, State: c.State,
		})
		g.cand.ContainerIDs = append(g.cand.ContainerIDs, c.ID)
		switch {
		case g.cand.ComposePath == "":
			g.cand.ComposePath = c.ComposePath
			g.cand.MultiFileCompose = c.MultiFileCompose
		case c.ComposePath != g.cand.ComposePath || c.MultiFileCompose != g.cand.MultiFileCompose:
			g.disagree = true
		}
		return g
	}

	for _, c := range r.Containers {
		if c.Project != "" {
			if _, managed := managedProjects[c.Project]; managed {
				continue // 管理实例自己的容器(派生项目锚精确差集)
			}
		}
		if c.ComposePath != "" && !c.MultiFileCompose {
			if _, imported := importedPaths[c.ComposePath]; imported {
				continue // 已导入实例(§3.2 复用一份登记,不重复建议)
			}
		}
		if c.Project == "" {
			// 独立容器候选:项目锚读不出,但可读的声明证据仍如实呈现
			// (发现面不丢可读事实;不可导入的判定不变——无项目锚的容器
			// 无法按项目核对声明,导入动词的现场重验也会拒绝)。
			standalones = append(standalones, ExternalCandidate{
				ComposePath:         c.ComposePath,
				MultiFileCompose:    c.MultiFileCompose,
				Importable:          false,
				NotImportableReason: reasonNoComposeEvidence,
				Containers:          []ExternalCandidateContainer{{ID: c.ID, Name: c.Name, Image: c.Image, State: c.State}},
				ContainerIDs:        []string{c.ID},
			})
			continue
		}
		add(c)
	}

	out := DiscoveryView{Candidates: []ExternalCandidate{}}
	for _, g := range groups {
		cand := g.cand
		sortCandidateContainers(&cand)
		switch {
		case g.disagree:
			cand.Importable, cand.NotImportableReason = false, reasonDisagreement
		case cand.ComposePath == "":
			cand.Importable, cand.NotImportableReason = false, reasonNoComposeEvidence
		case cand.MultiFileCompose:
			cand.Importable, cand.NotImportableReason = false, reasonMultiFile
		default:
			cand.Importable = true
		}
		out.Candidates = append(out.Candidates, cand)
	}
	sort.Slice(out.Candidates, func(i, j int) bool {
		return out.Candidates[i].Project < out.Candidates[j].Project
	})
	sort.Slice(standalones, func(i, j int) bool {
		return standalones[i].ContainerIDs[0] < standalones[j].ContainerIDs[0]
	})
	out.Candidates = append(out.Candidates, standalones...)
	return out, nil
}

// sortCandidateContainers 把候选内容器按 ID 确定性排序(IDs 同步排序,
// 两者始终同序——身份锚与呈现一体;两列表由同一构造路径产生)。
func sortCandidateContainers(cand *ExternalCandidate) {
	sort.Slice(cand.Containers, func(i, j int) bool {
		return cand.Containers[i].ID < cand.Containers[j].ID
	})
	sorted := make([]string, len(cand.Containers))
	for i, c := range cand.Containers {
		sorted[i] = c.ID
	}
	cand.ContainerIDs = sorted
}
