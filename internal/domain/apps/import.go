package apps

// import.go — 已运行容器的显式导入动词(naslo-6xx.15):用户从发现面
// 选择候选 → 登记为管理实例(ExternalCompose,6xx.2 导入语义:不转换
// 不改写——compose_path 指向用户原文件,NAS 从不复制/改写)。§4.1 逐字
// 「导入按"选择候选 → 确认真实身份和范围 → 登记产品引用"进行」;§3.2
// 「导入时按真实容器身份核对防同名继承」:
//
//   - 身份确认锚 = 用户确认的容器 ID 全集(发现面候选的 ContainerIDs
//     原样回传);导入前现场重验(写后必观察的读侧同款:证据取自当前
//     观察,不以发现时刻的旧腿为准)——运行容器集合与确认锚**精确相等**
//     才放行。同名项目被删建、容器换代、多出一个/少一个容器,一律
//     typed 拒绝并要求重新发现确认(「无法重验时拒绝管理写入」)。
//   - 声明核对 = 运行容器的 config_files 证据逐容器与导入路径相等,
//     多文件证据 typed 拒绝(登记的那份声明必须是这些容器跑起来的
//     那份,可证才登记)。
//   - 零引擎写路径:本动词唯一的引擎交互是一条只读观察腿;登记经
//     Install(ExternalCompose) 的既有三段纪律(stat → 预检 → 哈希
//     基线 → 单写事务),用户原文件只读不动。不选择的候选零触碰:
//     没有任何代码路径会为未确认的容器/项目产生引擎动词或记录。
//   - 一实例一登记:目标项目已是某 Active 应用的派生项目名,或导入
//     路径已被某 Active 应用登记,均 typed ALREADY_EXISTS(路径守卫
//     同时钉在 insertApp 写事务内,竞态免疫)。
//
// 残差(诚实登记):验证与登记之间存在固有时窗——容器在重验之后、
// 登记之前停止,记录会描述一个已不在运行的实例;这与既有外部漂移面
// 同类(实例的存续是观察事实,不是记录承诺),发现面下次如实再呈现。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// ImportRunningSpec 是一次显式导入的输入:候选的项目名、声明路径与
// 用户确认的容器 ID 全集(发现应答的逐字回传),外加用户选择的应用名。
type ImportRunningSpec struct {
	// Name 是新管理实例的产品名(Active 名唯一性由 Install 的 partial
	// UNIQUE 把关)。
	Name string
	// ComposePath 是候选的 compose 声明绝对路径(用户原文件;登记后
	// 指纹基线照 6xx.2 建立)。
	ComposePath string
	// Project 是候选的 compose 项目名(引擎词回传)。naslo-q8s4p 升格:
	// 它随登记写入行的 compose_project(接管的前置锚)——接管后引擎寻址
	// 词只从该行事实取值(仍不由调用方发明);未接管实例的生命周期动词
	// 维持导入拒绝语义(naslo-yqg5)。
	Project string
	// ContainerIDs 是用户确认的容器身份锚(ID 全集,现场精确重验)。
	ContainerIDs []string
	// AcceptSecurityDeviations 是高危安全姿态的显式豁免开关(naslo-41uf1,
	// InstallSpec 同名字段同语义):用户原文件的 privileged/敏感 bind 等
	// 姿态默认拒绝导入,显式接受方可登记,清单落审计。
	AcceptSecurityDeviations bool
}

// containerIDRe 钉住确认锚的形状:`docker ps` 在案方言的 12 位短 ID,
// 兼容全量 64 位十六进制(引擎版本差异下的两种在案形态都收)。
var containerIDRe = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

// confirm 锚的预算:候选容器数的 NAS 量级上限(发现面同源观察腿的
// 输出规模);超限形状在域准入即拒,不进入任何观察。
const maxConfirmContainerIDs = 256

// validate 冻结输入形状:名字非空(Install 细化);声明路径是绝对路径
// (app.go 同款形状门);项目名非空、无 NUL、有界(它只作匹配键,从不
// 进入 argv——词法由现场重验的相等性兜底);确认锚 1..256 个合法容器
// ID,去重后返回(集合语义)。
func (s ImportRunningSpec) validate() (ImportRunningSpec, error) {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		return s, errs.E(errs.CodeSchemaInvalid, "app name must not be empty", "field", "name")
	}
	if err := validateAbsPath(s.ComposePath, "composePath"); err != nil {
		return s, err
	}
	switch {
	case s.Project == "":
		return s, errs.E(errs.CodeSchemaInvalid, "the candidate's compose project is required", "field", "project")
	case strings.ContainsRune(s.Project, 0):
		return s, errs.E(errs.CodeSchemaInvalid, "project must not contain NUL", "field", "project")
	case len(s.Project) > 255:
		return s, errs.E(errs.CodeSchemaInvalid, "project exceeds the 255-byte budget", "field", "project")
	}
	if len(s.ContainerIDs) == 0 {
		return s, errs.E(errs.CodeSchemaInvalid,
			"the confirmed container identity set is required (the discovery candidate's containerIds)", "field", "containerIds")
	}
	if len(s.ContainerIDs) > maxConfirmContainerIDs {
		return s, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("the confirmed container identity set exceeds the %d-entry budget", maxConfirmContainerIDs),
			"field", "containerIds")
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(s.ContainerIDs))
	for _, id := range s.ContainerIDs {
		if !containerIDRe.MatchString(id) {
			return s, errs.E(errs.CodeSchemaInvalid,
				"container id is outside the engine id shape (lowercase hex, 12..64 chars)",
				"field", "containerIds", "id", id)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	s.ContainerIDs = ids
	return s, nil
}

// ImportRunning 导入一个用户选择的运行候选:现场重验身份锚(§3.2)后
// 经 Install(ExternalCompose) 登记进管理册。门序:
//
//	形状门 → observer 接线门 → 观察腿三值逐字 → 已管理/已登记 ALREADY_
//	EXISTS → 现场 ID 精确重验 DEPENDENCY_BLOCKED → 声明证据核对
//	DEPENDENCY_BLOCKED → Install(NOT_FOUND/预检/名冲突照旧逐字)。
func (s *Service) ImportRunning(ctx context.Context, spec ImportRunningSpec, callers ...AuditContext) (App, error) {
	spec, err := spec.validate()
	if err != nil {
		return App{}, err
	}
	if s.observer == nil {
		return App{}, errs.E(errs.CodeDependencyBlocked,
			"no container engine observer is wired; running-container import cannot be served")
	}
	r := s.observer.EngineContainers(ctx)
	if !r.Known {
		if r.Err == nil {
			// Port contract defense(discovery.go 同款)。
			return App{}, errsInternal("apps: engine observer returned an unprovable listing with no error")
		}
		return App{}, r.Err
	}

	// 一实例一登记(§3.2/§4.1):目标项目已是管理实例的派生项目名,或
	// 声明路径已在册,都是对同一真实实例的重复登记。
	active, err := s.ListApps(ctx)
	if err != nil {
		return App{}, err
	}
	for _, a := range active {
		if a.ComposePath == "" {
			continue
		}
		if s.observer.ProjectName(a.UID) == spec.Project {
			return App{}, errs.E(errs.CodeAlreadyExists,
				fmt.Sprintf("compose project %s is already managed as app %s; one registration per real instance",
					spec.Project, a.UID),
				"project", spec.Project, "uid", a.UID)
		}
		if a.ComposePath == spec.ComposePath {
			return App{}, errs.E(errs.CodeAlreadyExists,
				fmt.Sprintf("compose file %s is already imported as app %s; one registration per real instance",
					spec.ComposePath, a.UID),
				"composePath", spec.ComposePath, "uid", a.UID)
		}
	}

	// 现场身份重验(§3.2 防同名继承):项目下的运行容器 ID 全集必须与
	// 确认锚精确相等;声明证据逐容器核对。
	var live []EngineContainer
	for _, c := range r.Containers {
		if c.Project == spec.Project {
			live = append(live, c)
		}
	}
	if len(live) == 0 {
		return App{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("no running container carries compose project %s; re-run discovery and re-confirm", spec.Project),
			"project", spec.Project)
	}
	liveIDs := make([]string, 0, len(live))
	for _, c := range live {
		liveIDs = append(liveIDs, c.ID)
	}
	if !sameIDSet(liveIDs, spec.ContainerIDs) {
		return App{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("the confirmed container identities no longer match running project %s (%d confirmed, %d running): the candidate moved under the caller; re-run discovery and re-confirm",
				spec.Project, len(spec.ContainerIDs), len(liveIDs)),
			"project", spec.Project,
			"confirmed", fmt.Sprint(spec.ContainerIDs), "running", fmt.Sprint(liveIDs))
	}
	for _, c := range live {
		if c.MultiFileCompose {
			return App{}, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("container %s records multiple compose config files; the single declaration cannot be proven", c.ID),
				"containerId", c.ID)
		}
		if c.ComposePath != spec.ComposePath {
			return App{}, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("container %s runs from compose file %q, not the confirmed %q; the declaration evidence disagrees",
					c.ID, c.ComposePath, spec.ComposePath),
				"containerId", c.ID, "evidence", c.ComposePath, "confirmed", spec.ComposePath)
		}
	}

	// 登记:6xx.2 的既有导入路径(预检/stat/哈希/单写事务;用户原文件
	// 只读不动)。名冲突/文件缺席/声明解析失败在此逐字上抛。
	audit := appInstallAudit{
		caller: appsAuditCaller(callers),
		action: auditActionAppComposeImport,
		details: map[string]string{
			"project_ref": spec.Project,
			"source_kind": "running_compose",
		},
	}
	return s.installWithAudit(ctx, InstallSpec{
		Name:                     spec.Name,
		Kind:                     KindExternalCompose,
		ComposePath:              spec.ComposePath,
		ComposeProject:           spec.Project, // naslo-q8s4p:原项目名升格为行事实(接管前置锚)
		AcceptSecurityDeviations: spec.AcceptSecurityDeviations,
	}, audit)
}

type composeAuditPort struct {
	Target   int    `json:"target"`
	Protocol string `json:"protocol,omitempty"`
}

type composeAuditVolume struct {
	Kind     string `json:"kind"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly"`
}

type composeAuditService struct {
	Name    string               `json:"name"`
	Ports   []composeAuditPort   `json:"ports,omitempty"`
	Volumes []composeAuditVolume `json:"volumes,omitempty"`
}

// composeDeclarationDigest hashes only the public structural projection:
// service identities, container-side port targets, and volume kind/target/
// access mode. It deliberately excludes env, credentials, host paths, image
// refs, labels, commands, and the raw Compose document.
func composeDeclarationDigest(model ComposeModel) (string, error) {
	projection := make([]composeAuditService, 0, len(model.Services))
	for _, service := range model.Services {
		item := composeAuditService{Name: service.Name}
		for _, port := range service.Ports {
			item.Ports = append(item.Ports, composeAuditPort{Target: port.Target, Protocol: port.Protocol})
		}
		sort.Slice(item.Ports, func(i, j int) bool {
			if item.Ports[i].Target != item.Ports[j].Target {
				return item.Ports[i].Target < item.Ports[j].Target
			}
			return item.Ports[i].Protocol < item.Ports[j].Protocol
		})
		for _, volume := range service.Volumes {
			item.Volumes = append(item.Volumes, composeAuditVolume{
				Kind: volume.Kind, Target: volume.Target, ReadOnly: volume.ReadOnly,
			})
		}
		sort.Slice(item.Volumes, func(i, j int) bool {
			a, b := item.Volumes[i], item.Volumes[j]
			if a.Kind != b.Kind {
				return a.Kind < b.Kind
			}
			if a.Target != b.Target {
				return a.Target < b.Target
			}
			return !a.ReadOnly && b.ReadOnly
		})
		projection = append(projection, item)
	}
	sort.Slice(projection, func(i, j int) bool { return projection[i].Name < projection[j].Name })
	encoded, err := jsonx.CanonicalJSON(projection)
	if err != nil {
		return "", fmt.Errorf("apps: encode compose audit projection: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

// sameIDSet 报告两个容器 ID 列表作为集合是否相等(精确集合语义:多一
// 个、少一个、换一个都算失配——防同名继承的锚是 ID 全集)。
func sameIDSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]int, len(a))
	for _, id := range a {
		set[id]++
	}
	for _, id := range b {
		set[id]--
		if set[id] < 0 {
			return false
		}
	}
	return true
}
