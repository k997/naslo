package api

// apps_discovery.go — 已运行容器发现/导入 HTTP 面(naslo-6xx.15,
// architecture.md §4.1「发现是只读建议」/「导入按"选择候选 → 确认真实
// 身份和范围 → 登记产品引用"进行」):
//
//   - GET /api/v1/apps/external — 管理册之外运行容器的 External 候选
//     只读列表(不自动接管;候选的 importable/notImportableReason 是
//     可导入性的如实标注,导入动词的现场重验才是身份闸);
//   - POST /api/v1/apps/external/import — 用户显式导入动词:请求体
//     携带候选的项目名、声明路径与用户确认的容器 ID 全集(发现应答的
//     逐字回传),域层现场重验身份锚(§3.2 防同名继承)后登记为
//     ExternalCompose 管理实例。零引擎写路径——导入=登记,不选择的
//     候选零触碰。
//
// 词汇与边界(apps.go 同款):发现与导入都是管理面——宿主运行容器枚举
// (名称/镜像/compose 路径/状态)是宿主层管理事实,与 identity host-users
// (OS 用户枚举)、externaldiscovery(系统 crontab/unit 枚举)同族同判
// (naslo-59xg 统一归 admin);两端点先过会话门与 NAS Admin 角色门,
// 导入再做严格 JSON 解码 + 16 KiB 体预算;
// typed 拒绝逐字透传(podman 的 CONTAINER_ENGINE_UNSUPPORTED、观察腿
// 降级、身份重验失败各自如实呈现);路由字面量 /external 精确压过
// {uid} 通配(ServeMux 最长/最具体 pattern 胜出),挂载清单与 openapi
// 同批维护(internal/apidoc 三向钉测纪律)。
//
// 依赖方向:api 不 import 业务领域(bundle.go/catalog.go 同款),域事实
// 经消费者侧小接口(ExternalDiscoverySurface)进入,装配从
// internal/domain/apps.Service 投影。

import (
	"context"
	"net/http"
)

// MaxAppsExternalImportBodyBytes 是导入请求体的预算(四个短字段)。
const MaxAppsExternalImportBodyBytes = 16 << 10

// ExternalCandidateContainerView 是候选里的一个容器(引擎原词)。
type ExternalCandidateContainerView struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image,omitempty"`
	State string `json:"state"`
}

// ExternalCandidateView 是一个 External 候选(呈现 + 可导入性如实标注)。
type ExternalCandidateView struct {
	Project             string                           `json:"project"`
	ComposePath         string                           `json:"composePath,omitempty"`
	MultiFileCompose    bool                             `json:"multiFileCompose,omitempty"`
	Importable          bool                             `json:"importable"`
	NotImportableReason string                           `json:"notImportableReason,omitempty"`
	Containers          []ExternalCandidateContainerView `json:"containers"`
	// ContainerIDs 是身份确认锚(与 containers 同序);导入请求原样回传,
	// 域层对现场精确重验。
	ContainerIDs []string `json:"containerIds"`
}

// ExternalCandidatesView 是发现应答(空列表 = 没有管理册之外的运行容器)。
type ExternalCandidatesView struct {
	Candidates []ExternalCandidateView `json:"candidates"`
}

// ExternalImportRequest 是导入请求体:候选的项目名、声明路径与用户
// 确认的容器 ID 全集(发现应答逐字回传)+ 用户选择的应用名。
type ExternalImportRequest struct {
	Name         string   `json:"name"`
	ComposePath  string   `json:"composePath"`
	Project      string   `json:"project"`
	ContainerIDs []string `json:"containerIds"`
	// AcceptSecurityDeviations 是高危安全姿态的显式豁免开关(naslo-41uf1):
	// 用户原 compose 携带 privileged/敏感 bind 等姿态时,导入默认 typed
	// 拒绝;true = 操作员显式接受,清单落审计。
	AcceptSecurityDeviations bool `json:"acceptSecurityDeviations,omitempty"`
}

// ExternalDiscoverySurface 是发现/导入面的消费者侧小接口(装配从
// internal/domain/apps.Service 投影;typed 拒绝逐字透传)。
type ExternalDiscoverySurface interface {
	DiscoverExternal(ctx context.Context) (ExternalCandidatesView, error)
	ImportRunning(ctx context.Context, actorID string, req ExternalImportRequest) (AppView, error)
}

// registerExternalRoutes 把发现/导入两条路由挂上本面 mux(字面量
// /external 精确压过 {uid} 通配;处理方法读 s.discovery 缝)。发现与
// 导入同挂 admin 门(naslo-59xg:宿主容器枚举是管理事实,与 host-users/
// externaldiscovery 的门分类统一)。
func (s *AppsService) registerExternalRoutes(mux *http.ServeMux, g *sessionGate) {
	mux.Handle("GET /api/v1/apps/external", g.admin(principalAdmin(s.authorize), s.handleDiscoverExternal))
	mux.Handle("POST /api/v1/apps/external/import", g.admin(principalAdmin(s.authorize), s.handleExternalImport))
}

func (s *AppsService) handleDiscoverExternal(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.discovery.DiscoverExternal(r.Context())
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleExternalImport 显式导入动词:确认布尔不设——导入本身是零引擎
// 写路径的登记动作(破坏性面在域的卸载/删除数据动词,不在此);身份
// 闸在域的现场重验(确认锚失配 typed DEPENDENCY_BLOCKED)。
func (s *AppsService) handleExternalImport(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req ExternalImportRequest
	if !decodeJSON(w, r, "apps", &req, MaxAppsExternalImportBodyBytes) {
		return
	}
	app, err := s.discovery.ImportRunning(r.Context(), principal.UID, req)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}
