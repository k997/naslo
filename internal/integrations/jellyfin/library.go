// library.go — §5.5 Shared Folder 与媒体库 + §5.5.1 ACL 映射规则。
//
// 路径契约(§5.5):Jellyfin 只看到稳定、受控的挂载路径;默认只读挂
// 载。挂载面 = 策展 compose 按 Shared Folder 逐个的只读绑定(naslo/
// integrations/jellyfin 的 MediaMount/MediaTarget:容器内路径是 SF 稳定
// ID 的纯派生 /naslo/media/<id>,与 apps 域 Install/Upgrade 动词协同产
// 出);库创建把 Naslo Shared Folder 引用映射为容器内挂载路径,写读回
// 验证。
//
// §5.5.1 ACL 映射规则(逐字):一个 Jellyfin VirtualFolder 中包含的所
// 有 Naslo Shared Folder,必须具有一致的有效媒体访问主体集合;不一致
// 则拆成多个 Jellyfin library,再通过每个用户的 EnabledFolders 显式授
// 权。PlanLibraries 是该规则的唯一判定点(纯函数,竖切专项腿):给定
// 请求把 Shared Folder 归入库的意愿,产出"每库一致主体集"的库计划,
// 无法一致时 typed 拒绝并要求拆分。
//
// 扫描契约(§5.5 逐字):POST /Library/Refresh 仅启动扫描;实际任务状
// 态经 GET /ScheduledTasks 观察("Scan Media Library"),绝不把 204 当
// 成扫描完成。
package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	curated "naslo/integrations/jellyfin"
	"naslo/internal/errs"
)

// SharedFolderRef 是一个受控媒体源:Naslo Shared Folder 的稳定引用与
// 它在本实例容器内的挂载路径(§5.5"稳定、受控的挂载路径")。
type SharedFolderRef struct {
	// ID 是 Naslo Shared Folder 的稳定 ID(如 sf_movies)。
	ID string
	// MountPath 是该引用在容器内的挂载路径(挂载面的收敛映射点:策展
	// compose 按 MediaTarget(ID) 派生绑定落点,本字段必须恰为该派生值
	// ——生产装配两侧同源派生;词形与派生关系在建库口由 mountPathGrammar
	// 与 MediaTarget 等值检查把关,naslo-xvzz)。
	MountPath string
	// AllowedPrincipals 是对该 Shared Folder 有有效媒体访问主体的
	// Naslo principal UID 集合(§5.5.1 的一致性键)。
	AllowedPrincipals []string
}

// LibrarySpec 是创建一个媒体库的请求(产品面已裁剪:不透传上游
// LibraryOptions 的其余字段——§5.10 管理界面按产品范围裁剪,不是上游
// 管理界面复制)。
type LibrarySpec struct {
	// Name 是库的显示名(Jellyfin VirtualFolder name)。
	Name string
	// CollectionType 是 §5.5 的 movies|tvshows|music|... 词表项。
	CollectionType string
	// Folders 是归入本库的 Shared Folder 引用(≥1;§5.5.1 要求主体集
	// 一致,由 PlanLibraries 或 CreateLibrary 前置判定)。
	Folders []SharedFolderRef
}

// virtualFolder 是 GET /Library/VirtualFolders 行的实测投影。
type virtualFolder struct {
	Name           string   `json:"Name"`
	Locations      []string `json:"Locations"`
	CollectionType string   `json:"CollectionType"`
	ItemID         string   `json:"ItemId"`
	RefreshStatus  string   `json:"RefreshStatus"`
}

// PlanLibraries 是 §5.5.1 ACL 映射规则:把一批"Shared Folder → 库"的
// 归属意愿规划成每库主体集一致的库计划。同一库内的所有 Shared Folder
// 有效主体集必须逐元素相同;不一致返回 typed 拒绝并指明冲突的对
// (调用方的诚实出口是拆库,不是静默合并)。
//
// 返回值:每个计划的 Folders 保持输入顺序,主体集与计划内一致。
func PlanLibraries(specs []LibrarySpec) ([]LibrarySpec, error) {
	out := make([]LibrarySpec, 0, len(specs))
	for _, spec := range specs {
		if len(spec.Folders) == 0 {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("library %q has no shared folders", spec.Name))
		}
		want := sortedCopy(spec.Folders[0].AllowedPrincipals)
		for _, f := range spec.Folders[1:] {
			got := sortedCopy(f.AllowedPrincipals)
			if !sameStrings(want, got) {
				return nil, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("library %q mixes shared folders with different media access principals (§5.5.1): split it into one library per principal set", spec.Name),
					"folderA", spec.Folders[0].ID, "folderB", f.ID)
			}
		}
		out = append(out, spec)
	}
	return out, nil
}

// CreateLibrary 创建媒体库并读回(§5.5 路由形状:查询参数 name /
// collectionType / paths / refreshLibrary=false;实测 204)。paths 是
// 每个文件夹的容器内挂载路径,且必须恰为 MediaTarget(ID) 的纯派生
// (§5.5 挂载不变量,naslo-xvzz:非派生值与 `..` 段 typed 拒绝;§5.5
// 多 SF 挂载:一库多路径合法;两个 Shared Folder 同一路径 = 静默混数
// 据,typed 拒绝)。
func (e endpoint) CreateLibrary(ctx context.Context, spec LibrarySpec) (virtualFolder, error) {
	paths := make([]string, 0, len(spec.Folders))
	seen := make(map[string]bool, len(spec.Folders))
	for _, f := range spec.Folders {
		if err := mountPathGrammar(f.MountPath); err != nil {
			return virtualFolder{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("shared folder %s mount path is outside the grammar: %v", f.ID, err),
				"field", "mountPath")
		}
		// §5.5 挂载不变量(naslo-xvzz):容器内路径是 MediaTarget(ID) 的
		// 纯派生——策展 compose 只挂 /naslo/media/<sf-id>:ro,客户端声明
		// 的 mountPath 与 f.ID 脱钩(如 /config)= 绑定行 SharedFolders 与
		// 实际挂载数据脱锚、非策展容器路径可被索引。要求恰等(不做前缀
		// 放宽),不改写不规范化:等值成立才逐字透传。
		if want := curated.MediaTarget(f.ID); f.MountPath != want {
			return virtualFolder{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("shared folder %s mount path %q is not the curated container mount %q (§5.5 MediaTarget derivation)",
					f.ID, f.MountPath, want),
				"field", "mountPath")
		}
		if seen[f.MountPath] {
			return virtualFolder{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("shared folders %q share one mount path %q; one controlled mount carries one source",
					f.ID, f.MountPath), "field", "mountPath")
		}
		seen[f.MountPath] = true
		paths = append(paths, f.MountPath)
	}
	q := url.Values{}
	q.Set("name", spec.Name)
	q.Set("collectionType", spec.CollectionType)
	q.Set("refreshLibrary", "false")
	for _, p := range paths {
		q.Add("paths", p)
	}
	if err := e.call(ctx, http.MethodPost, "/Library/VirtualFolders", q, nil, nil); err != nil {
		return virtualFolder{}, err
	}
	// 写后读回:按名字定位并核对 Locations(原则 1)。
	got, found, err := e.FindLibrary(ctx, spec.Name)
	if err != nil {
		return virtualFolder{}, err
	}
	if !found {
		return virtualFolder{}, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin accepted library creation for %q but it is not listed afterwards", spec.Name))
	}
	if got.CollectionType != spec.CollectionType {
		return virtualFolder{}, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin library %q read-back has collection type %q, want %q",
				spec.Name, got.CollectionType, spec.CollectionType))
	}
	if !sameStrings(got.Locations, paths) {
		return virtualFolder{}, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin library %q read-back has locations %v, want %v", spec.Name, got.Locations, paths))
	}
	return got, nil
}

// FindLibrary 按名字读回一个媒体库(幂等创建与 drift 观察共用)。
func (e endpoint) FindLibrary(ctx context.Context, name string) (virtualFolder, bool, error) {
	list, err := e.ListLibraries(ctx)
	if err != nil {
		return virtualFolder{}, false, err
	}
	for _, v := range list {
		if v.Name == name {
			return v, true, nil
		}
	}
	return virtualFolder{}, false, nil
}

// ListLibraries 读回全部媒体库。
func (e endpoint) ListLibraries(ctx context.Context) ([]virtualFolder, error) {
	var out []virtualFolder
	if err := e.call(ctx, http.MethodGet, "/Library/VirtualFolders", nil, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteLibrary 删除媒体库(实测 DELETE 查询 name + refreshLibrary;
// 204 之后读回确认缺席,原则 1)。
func (e endpoint) DeleteLibrary(ctx context.Context, name string) error {
	q := url.Values{"name": []string{name}, "refreshLibrary": []string{"false"}}
	if err := e.call(ctx, http.MethodDelete, "/Library/VirtualFolders", q, nil, nil); err != nil {
		return err
	}
	if _, found, err := e.FindLibrary(ctx, name); err != nil {
		return err
	} else if found {
		return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin accepted library deletion for %q but it is still listed afterwards", name))
	}
	return nil
}

// RefreshLibrary 启动 Jellyfin 实例全局扫描(12.1.0 无按库刷新路由;
// §5.5:仅启动,完成与否看 ScanStatus)。
func (e endpoint) RefreshLibrary(ctx context.Context) error {
	return e.call(ctx, http.MethodPost, "/Library/Refresh", nil, nil, nil)
}

// ScanState 是 Jellyfin 实例全局扫描的观察(§5.5:管理界面通过
// ScheduledTasks 观察实际任务状态)。
type ScanState struct {
	// Running 是"Scan Media Library"任务此刻是否在跑。
	Running bool
	// ProgressPercentage 是运行中任务的进度(上游 CurrentProgressPercentage)。
	ProgressPercentage *float64
}

// ScanStatus 观察"Scan Media Library"任务的实际状态(§5.5 契约:不把
// 204 当扫描完成)。
func (e endpoint) ScanStatus(ctx context.Context) (ScanState, error) {
	raw, err := e.callBody(ctx, http.MethodGet, "/ScheduledTasks")
	if err != nil {
		return ScanState{}, err
	}
	var tasks []struct {
		Name                      string   `json:"Name"`
		State                     string   `json:"State"`
		CurrentProgressPercentage *float64 `json:"CurrentProgressPercentage"`
	}
	if err := json.Unmarshal(raw, &tasks); err != nil {
		return ScanState{}, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin scheduled tasks are not the pinned contract JSON: %v", err))
	}
	for _, t := range tasks {
		if t.Name == "Scan Media Library" {
			return ScanState{Running: t.State != "Idle", ProgressPercentage: t.CurrentProgressPercentage}, nil
		}
	}
	return ScanState{}, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
		"jellyfin does not list the Scan Media Library task; the scan contract is not observable")
}

// mountPathGrammar 钉容器内挂载路径的形状(绝对、有界、无控制字节、
// 无 `..` 段)。`..` 段显式拒绝(naslo-xvzz):MediaTarget 等值检查会被
// ID 内嵌 `..` 绕过——那时派生值自身含 `..`,受控挂载根 /naslo/media
// 经 ID 段逃逸,词形门必须独立兜底。
func mountPathGrammar(p string) error {
	switch {
	case p == "":
		return fmt.Errorf("path is empty")
	case !strings.HasPrefix(p, "/"):
		return fmt.Errorf("path must be absolute")
	case len(p) > 4096:
		return fmt.Errorf("path exceeds the 4096-byte budget")
	case strings.ContainsAny(p, "\x00\r\n"):
		return fmt.Errorf("path contains a control byte")
	case hasDotDotSegment(p):
		return fmt.Errorf("path contains a '..' segment")
	}
	return nil
}

// hasDotDotSegment 报告路径是否含 `..` 段(逐段比较,子串不误伤)。
func hasDotDotSegment(p string) bool {
	for len(p) > 0 {
		seg := p
		if i := strings.IndexByte(p, '/'); i >= 0 {
			seg, p = p[:i], p[i+1:]
		} else {
			p = ""
		}
		if seg == ".." {
			return true
		}
	}
	return false
}

// sortedCopy 是主体集比较的稳定形态(§5.5.1:集合等价,与顺序无关)。
func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
