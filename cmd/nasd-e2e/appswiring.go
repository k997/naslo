package main

// appswiring.go — e2e harness 的 apps 面装配(naslo-ufl,与 cmd/nasd 生产
// 装配同形状:composeSpecRegistry/appsSurface 复制纪律,见 harness.go 文件
// 头「类型投影适配器」节)。container.Provider 适配 apps.Runtime 端口 +
// apps.NewIsolationRuntime 拒启联动(§7「不能确认隔离时拒绝启动」)注入
// apps.Config.Runtime。ensure 读回项目归属、bridge driver 与 IPAM 子网;
// 真实 Docker 的跨 bridge 隔离契约由 integration RealDocker 网络测试
// 覆盖。不可确认时 Start 以 typed DEPENDENCY_BLOCKED 诚实拒启(compose
// Up 已照常执行,容器事实与拒启事实同回执呈报)。
//
// 门与环境:NASLO_E2E_APPS=1 显式开启;开启时装配 fail-closed——docker
// 二进制缺席即红(媒体模式同款硬前提:托管实例腿需要真引擎)。未开启 =
// 不挂载,web/e2e 的 apps 腿以 404 门自行跳过。catalog 面(源订阅,远端
// 拉取)不在 harness 范围:托管实例腿经域 Install 直装(安装向导的产品
// 面钉测在 internal/api 与 catalog 域竖切,不重复)。

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"naslo/internal/api"
	"naslo/internal/domain/apps"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/jsonx"
	"naslo/internal/providers/container"
	"naslo/internal/providers/container/appsruntime"
	"naslo/internal/sqlite"
)

// e2eAppsEnv 是 apps 模式的环境门(媒体模式同款)。
const e2eAppsEnv = "NASLO_E2E_APPS"

// appsModeEnabled 报告 apps 模式(NASLO_E2E_APPS=1)。
func appsModeEnabled() bool { return os.Getenv(e2eAppsEnv) == "1" }

// appsAssembly 是 harness 的应用装配(域服务 + 生命周期面)。
type appsAssembly struct {
	svc     *apps.Service
	handler http.Handler
}

// newAppsAssembly 组装 apps 面(docker 缺席 = 装配错误,开启即红)。
// dir 先取绝对形(apps.Config 的布局根必须绝对;playwright webServer 以
// 相对 -data-dir 启动,域的 fail-closed 形状门在此处收口,而不是把相对
// 路径伪装成布局根)。
func newAppsAssembly(db *sqlite.DB, dir string, sessions api.SessionResolver) (*appsAssembly, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: apps mode data dir: %w", err)
	}
	dir = absDir
	dockerBin, err := exec.LookPath("docker")
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: apps mode requires docker: %w", err)
	}
	// 类注册在 providers/container 包 init(LookPath docker 成功时,先于
	// 一切 Seal);在场核对是装配姿势的显式 fail-closed,缺席 = 装配红。
	if _, ok := executil.Lookup(container.ClassComposeUp); !ok {
		return nil, fmt.Errorf("nasd-e2e: apps mode requires the container classes (bin %s on PATH at import time?)", dockerBin)
	}

	registry := &harnessComposeRegistry{}
	provider, err := container.New(container.Config{Bin: dockerBin, Registry: registry})
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: container provider: %w", err)
	}
	ensure := func(ctx context.Context, appID string) error {
		_, err := provider.AppNetworkSubnets(ctx, appID)
		return err
	}
	gated, err := apps.NewIsolationRuntime(appsruntime.New(provider), ensure)
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: apps isolation runtime: %w", err)
	}
	svc, err := apps.NewService(db, apps.Config{
		DataRoot:    dir + "/apps-data",
		ComposeRoot: dir + "/apps-compose",
		Runtime:     gated,
	})
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: apps service: %w", err)
	}
	registry.bind(svc)
	lifecycle, err := api.NewAppsService(api.AppsDeps{
		Lifecycle: harnessAppsSurface{svc: svc},
		// 发现/导入缝与生命周期同源(域 Service 投影,cmd/nasd appsSurface
		// 同款):AppsDeps 两面 fail-closed,缺席即装配拒——6xx.15 契约
		// 收紧后 harness 腿必须同形跟进。
		Discovery: harnessAppsSurface{svc: svc},
		Sessions:  sessions,
		// 测试装配也逐次读取 bootstrap 主体角色,与生产 nasd 装配同门。
		Authorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"apps: app lifecycle and external import require the admin role", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: apps lifecycle api: %w", err)
	}
	return &appsAssembly{svc: svc, handler: lifecycle.Handler()}, nil
}

// appsLifecycleMountPatterns 是 harness 管理面命名空间 mux 的挂载
// pattern(naslo-mht4:原生 /api/v1/apps/* 路径词汇——两进程形态里
// apps 是管理面,浏览器经 contentd 的同源代理剥前缀后以原生路径到达,
// 见 harness.go 的 managerPrefixStrip。显式长 pattern 比 {uid} 通配更
// 具体;harness 未挂 catalog 列表面,其余 apps 路径落命名空间兜底
// typed 404——诚实缺席)。
var appsLifecycleMountPatterns = []string{
	// 发现/导入两条路由的字面量精确压过 {uid} 通配(生产
	// registerExternalRoutes 同序同款)。
	"/api/v1/apps/external",
	"/api/v1/apps/external/import",
	"/api/v1/apps/{uid}",
	"/api/v1/apps/{uid}/start",
	"/api/v1/apps/{uid}/stop",
	"/api/v1/apps/{uid}/runtime",
	"/api/v1/apps/{uid}/logs",
	"/api/v1/apps/{uid}/upgrade",
	"/api/v1/apps/{uid}/data/delete",
	// 数据映射三动词 + 运行时确认(naslo-0g55d;生产 Handler 同批路由)。
	"/api/v1/apps/{uid}/volumes",
	"/api/v1/apps/{uid}/volumes/{volumeUid}",
	"/api/v1/apps/{uid}/mounts",
}

// harnessComposeRegistry 把 container.Registry 缝到 apps 域产品记录
// (cmd/nasd composeSpecRegistry 同款;绑定先于 HTTP 监听)。
type harnessComposeRegistry struct {
	mu  sync.RWMutex
	svc *apps.Service
}

func (r *harnessComposeRegistry) bind(svc *apps.Service) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.svc != nil {
		panic("nasd-e2e: apps compose registry is already bound")
	}
	r.svc = svc
}

func (r *harnessComposeRegistry) Lookup(ctx context.Context, appID string) (container.Spec, bool, error) {
	r.mu.RLock()
	svc := r.svc
	r.mu.RUnlock()
	if svc == nil {
		return container.Spec{}, false, nil
	}
	a, err := svc.GetApp(ctx, appID)
	if err != nil {
		return container.Spec{}, false, err
	}
	if a.ComposePath == "" {
		return container.Spec{}, false, nil
	}
	spec := container.Spec{AppID: appID, ComposeFile: a.ComposePath}
	// naslo-q8s4p:已接管实例的寻址词来自行上记录的原项目名(值来源钉在
	// 记录,生产 composeSpecRegistry 同款)。
	if a.Management == apps.ManagementTakenOver && a.ComposeProject != "" {
		spec.ProjectOverride = a.ComposeProject
	}
	return spec, true, nil
}

// harnessAppsSurface 实现 api.AppsLifecycleSurface 与
// api.ExternalDiscoverySurface(cmd/nasd appsSurface 同款投影:typed
// 拒绝逐字透传,回执 Err 折成该面 error)。
type harnessAppsSurface struct {
	svc *apps.Service
}

// DiscoverExternal 投影已运行容器发现(naslo-6xx.15;域候选形状逐字
// 搬运——importable/notImportableReason 是域的诚实标注,本层不改写)。
func (s harnessAppsSurface) DiscoverExternal(ctx context.Context) (api.ExternalCandidatesView, error) {
	v, err := s.svc.DiscoverExternal(ctx)
	if err != nil {
		return api.ExternalCandidatesView{}, err
	}
	out := api.ExternalCandidatesView{Candidates: make([]api.ExternalCandidateView, 0, len(v.Candidates))}
	for _, c := range v.Candidates {
		cand := api.ExternalCandidateView{
			Project:             c.Project,
			ComposePath:         c.ComposePath,
			MultiFileCompose:    c.MultiFileCompose,
			Importable:          c.Importable,
			NotImportableReason: c.NotImportableReason,
			Containers:          make([]api.ExternalCandidateContainerView, 0, len(c.Containers)),
			ContainerIDs:        c.ContainerIDs,
		}
		for _, ct := range c.Containers {
			cand.Containers = append(cand.Containers, api.ExternalCandidateContainerView{
				ID: ct.ID, Name: ct.Name, Image: ct.Image, State: ct.State,
			})
		}
		out.Candidates = append(out.Candidates, cand)
	}
	return out, nil
}

// ImportRunning 投影显式导入动词(请求体逐字下沉域 spec;身份重验在域,
// 登记经 Install 的既有纪律;返回登记后的产品记录)。actorID 来自 api
// 层 adminGuard 解出的会话主体,照实透传进审计(i7ou.4;生产 appsSurface
// 同款:Source 固定 "API",主体语义不在此伪造)。
func (s harnessAppsSurface) ImportRunning(ctx context.Context, actorID string, req api.ExternalImportRequest) (api.AppView, error) {
	app, err := s.svc.ImportRunning(ctx, apps.ImportRunningSpec{
		Name:         req.Name,
		ComposePath:  req.ComposePath,
		Project:      req.Project,
		ContainerIDs: req.ContainerIDs,
	}, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppView{}, err
	}
	return projectHarnessApp(app), nil
}

func (s harnessAppsSurface) GetApp(ctx context.Context, uid string) (api.AppView, error) {
	a, err := s.svc.GetApp(ctx, uid)
	if err != nil {
		return api.AppView{}, err
	}
	return projectHarnessApp(a), nil
}

// AppCompose 投影 compose 只读(naslo-bvc:装后展示面,端口/数据映射;
// cmd/nasd appsSurface 同款:域面现读盘面文件、现解析、不落库,typed
// 拒绝逐字透传;投影是 projectCompose 的 harness 复制纪律)。dataMappings
// (naslo-0g55d)从映射表投影,与 compose 解析双源如实(生产同款)。
func (s harnessAppsSurface) AppCompose(ctx context.Context, uid string) (api.AppComposeView, error) {
	m, err := s.svc.AppCompose(ctx, uid)
	if err != nil {
		return api.AppComposeView{}, err
	}
	view := projectCompose(m, uid)
	mappings, err := s.svc.ListVolumes(ctx, uid)
	if err != nil {
		return api.AppComposeView{}, err
	}
	view.DataMappings = func(rows []apps.Volume) []api.AppDataMappingView {
		out := make([]api.AppDataMappingView, 0, len(rows))
		for _, v := range rows {
			out = append(out, projectHarnessDataMapping(v))
		}
		return out
	}(mappings)
	return *view, nil
}

// ObserveComposeDrift 投影 compose 漂移观察(naslo-qwbcp;域三词
// Clean|Changed|Missing 与指纹逐字搬运)。
func (s harnessAppsSurface) ObserveComposeDrift(ctx context.Context, uid string) (api.AppDriftView, error) {
	d, err := s.svc.ObserveCompose(ctx, uid)
	if err != nil {
		return api.AppDriftView{}, err
	}
	return api.AppDriftView{UID: d.AppUID, State: d.State, Baseline: d.Baseline, Current: d.Current}, nil
}

// AcknowledgeCompose 投影基线确认(naslo-qwbcp;域姿态门/网络门/CAS 逐字)。
func (s harnessAppsSurface) AcknowledgeCompose(ctx context.Context, actorID, uid string, expectedVersion int64, acceptSecurityDeviations bool) (api.AppView, error) {
	a, err := s.svc.AcknowledgeCompose(ctx, uid, expectedVersion, acceptSecurityDeviations)
	if err != nil {
		return api.AppView{}, err
	}
	return projectHarnessApp(a), nil
}

// ListVolumes 投影映射清单(naslo-0g55d 会话读面;域门逐字透传)。
func (s harnessAppsSurface) ListVolumes(ctx context.Context, uid string) ([]api.AppDataMappingView, error) {
	rows, err := s.svc.ListVolumes(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make([]api.AppDataMappingView, 0, len(rows))
	for _, v := range rows {
		out = append(out, projectHarnessDataMapping(v))
	}
	return out, nil
}

// AddVolume 投影映射的管理写动词(naslo-0g55d admin 门;域 Active 门/
// 引用存在性门/UNIQUE 冲突逐字透传)。
func (s harnessAppsSurface) AddVolume(ctx context.Context, actorID, uid string, req api.AppVolumeMappingRequest) (api.AppDataMappingView, error) {
	v, err := s.svc.AddVolume(ctx, uid, apps.VolumeSpec{
		Target: req.Target, RefKind: req.RefKind, RefUID: req.RefUID, RefPath: req.RefPath,
	})
	if err != nil {
		return api.AppDataMappingView{}, err
	}
	return projectHarnessDataMapping(v), nil
}

// RemoveVolume 投影映射删除的管理写动词(naslo-0g55d admin 门;零行
// NOT_FOUND 逐字透传)。
func (s harnessAppsSurface) RemoveVolume(ctx context.Context, actorID, uid, volumeUID string) error {
	return s.svc.RemoveVolume(ctx, uid, volumeUID)
}

// ObserveVolumeMounts 投影数据映射的运行时确认(naslo-0g55d 会话读面;
// 域观察门与引擎不可证降级逐字透传)。
func (s harnessAppsSurface) ObserveVolumeMounts(ctx context.Context, uid string) (api.AppVolumeMountsView, error) {
	report, err := s.svc.ObserveVolumeMounts(ctx, uid)
	if err != nil {
		return api.AppVolumeMountsView{}, err
	}
	out := api.AppVolumeMountsView{
		UID:    uid,
		Mounts: make([]api.AppContainerMountsView, 0, len(report.Mounts)),
		Check:  make([]api.AppVolumeMountCheckView, 0, len(report.Check)),
	}
	for _, mo := range report.Mounts {
		v := api.AppContainerMountsView{Container: mo.Container,
			Mounts: make([]api.AppContainerMountView, 0, len(mo.Mounts))}
		for _, m := range mo.Mounts {
			v.Mounts = append(v.Mounts, api.AppContainerMountView{
				Type: m.Type, Name: m.Name, Source: m.Source, Destination: m.Destination,
				Mode: m.Mode, RW: m.RW, Propagation: m.Propagation,
			})
		}
		out.Mounts = append(out.Mounts, v)
	}
	for _, c := range report.Check {
		out.Check = append(out.Check, api.AppVolumeMountCheckView{
			VolumeUID: c.VolumeUID, Target: c.Target, Mounted: c.Mounted, ObservedSource: c.ObservedSource,
		})
	}
	out.UnmappedTargets = report.UnmappedTargets
	return out, nil
}

// projectHarnessDataMapping 把域映射行投进 api 视图(生产 appsSurface
// projectDataMapping 的 harness 复制纪律)。
func projectHarnessDataMapping(v apps.Volume) api.AppDataMappingView {
	return api.AppDataMappingView{
		UID: v.UID, Target: v.Target, RefKind: v.RefKind, RefUID: v.RefUID,
		RefPath: v.RefPath, CreatedAt: jsonx.FormatTime(v.CreatedAt),
	}
}

// Start/Stop 投影生命周期驱动动词(actorID 来自 api 层调用,照实透传进
// 审计 AuditContext;i7ou.4 后域 Start/Stop 带 callers 变参,生产
// appsSurface 同款内联构造,harnessDrive 只留给无主体的 ObserveRuntime)。
func (s harnessAppsSurface) Start(ctx context.Context, actorID, uid string) (api.AppRuntimeView, error) {
	r, err := s.svc.Start(ctx, uid, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return harnessProjectRuntime(r), nil
}

func (s harnessAppsSurface) Stop(ctx context.Context, actorID, uid string) (api.AppRuntimeView, error) {
	r, err := s.svc.Stop(ctx, uid, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return harnessProjectRuntime(r), nil
}

func (s harnessAppsSurface) ObserveRuntime(ctx context.Context, uid string) (api.AppRuntimeView, error) {
	return harnessDrive(ctx, uid, s.svc.ObserveRuntime)
}

// AppLogs/Upgrade 投影 naslo-4kl 扩口的两动词(cmd/nasd appsSurface 同款:
// typed 拒绝逐字透传,回执 Err 折成该面 error)。
func (s harnessAppsSurface) AppLogs(ctx context.Context, uid, service string, tail int) (api.AppLogsView, error) {
	r, err := s.svc.AppLogs(ctx, uid, service, tail)
	if err != nil {
		return api.AppLogsView{}, err
	}
	return api.AppLogsView{
		Command: r.Command, UID: r.AppID, Service: service, Tail: tail, Text: r.LogText,
		Redriven: r.Redriven, Adjudicated: r.Adjudicated, Parked: r.Parked,
	}, nil
}

// Upgrade 投影用户触发的升级(actorID 来自 api 层调用,照实透传进审计;
// 域确认门/版本锚在域)。
func (s harnessAppsSurface) Upgrade(ctx context.Context, actorID, uid string, expectedVersion int64, confirmUpgrade bool) (api.AppRuntimeView, error) {
	r, err := s.svc.Upgrade(ctx, uid, expectedVersion, confirmUpgrade, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return harnessProjectRuntime(r), nil
}

func harnessDrive(ctx context.Context, uid string,
	verb func(context.Context, string) (apps.RuntimeReceipt, error)) (api.AppRuntimeView, error) {
	r, err := verb(ctx, uid)
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return harnessProjectRuntime(r), nil
}

// harnessProjectRuntime 是回执→观察应答的投影(cmd/nasd
// projectRuntimeReceipt 的 harness 复制纪律)。
func harnessProjectRuntime(r apps.RuntimeReceipt) api.AppRuntimeView {
	out := api.AppRuntimeView{
		Command: r.Command, UID: r.AppID,
		Services: make([]api.AppRuntimeServiceState, 0, len(r.Services)),
		Redriven: r.Redriven, Adjudicated: r.Adjudicated, Parked: r.Parked,
	}
	for _, st := range r.Services {
		out.Services = append(out.Services, api.AppRuntimeServiceState{
			Service: st.Service, Container: st.Container, Image: st.Image,
			State: st.State, Health: st.Health, ExitCode: st.ExitCode,
		})
	}
	return out
}

func (s harnessAppsSurface) Uninstall(ctx context.Context, actorID, uid string, expectedVersion int64) (api.AppView, error) {
	a, err := s.svc.Uninstall(ctx, uid, expectedVersion, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppView{}, err
	}
	return projectHarnessApp(a), nil
}

func (s harnessAppsSurface) DeleteData(ctx context.Context, actorID, uid string, expectedVersion int64, confirmDataLoss bool) (api.AppView, error) {
	res, err := s.svc.DeleteData(ctx, uid, expectedVersion, confirmDataLoss, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppView{}, err
	}
	return projectHarnessApp(res.App), nil
}

// TakeOver 投影显式接管动词(naslo-q8s4p;域确认门/重验门/CAS 在域)。
func (s harnessAppsSurface) TakeOver(ctx context.Context, actorID, uid string, expectedVersion int64, confirmTakeover, acceptSecurityDeviations bool) (api.AppView, error) {
	a, err := s.svc.TakeOver(ctx, uid, expectedVersion, confirmTakeover, acceptSecurityDeviations,
		apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppView{}, err
	}
	return projectHarnessApp(a), nil
}

func projectHarnessApp(a apps.App) api.AppView {
	return api.AppView{
		UID: a.UID, Name: a.Name, Kind: a.Kind, Status: a.Status,
		ComposeProject: a.ComposeProject, Management: a.Management,
		EntityVersion: a.EntityVersion, DataDestroyed: !a.DataDestroyedAt.IsZero(),
		CreatedAt: jsonx.FormatTime(a.CreatedAt), UpdatedAt: jsonx.FormatTime(a.UpdatedAt),
	}
}

// projectCompose 是 ComposeModel → api.AppComposeView 的逐字段投影
// (cmd/nasd projectCompose 的 harness 复制纪律;时长 Go 定宽串)。
func projectCompose(m apps.ComposeModel, uid string) *api.AppComposeView {
	out := &api.AppComposeView{UID: uid, Services: make([]api.AppComposeServiceView, 0, len(m.Services))}
	for _, svc := range m.Services {
		v := api.AppComposeServiceView{
			Name: svc.Name, Image: svc.Image, Profiles: svc.Profiles,
			Ports:     make([]api.AppComposePortView, 0, len(svc.Ports)),
			Volumes:   make([]api.AppComposeVolumeView, 0, len(svc.Volumes)),
			DependsOn: make([]api.AppComposeDependencyView, 0, len(svc.DependsOn)),
		}
		for _, p := range svc.Ports {
			v.Ports = append(v.Ports, api.AppComposePortView{
				Published: p.Published, Target: p.Target, Protocol: p.Protocol, HostIP: p.HostIP,
			})
		}
		for _, vol := range svc.Volumes {
			v.Volumes = append(v.Volumes, api.AppComposeVolumeView{
				Kind: vol.Kind, Source: vol.Source, Target: vol.Target, ReadOnly: vol.ReadOnly,
			})
		}
		for _, d := range svc.DependsOn {
			v.DependsOn = append(v.DependsOn, api.AppComposeDependencyView{
				Service: d.Service, Condition: d.Condition, Required: d.Required,
			})
		}
		if hc := svc.Healthcheck; hc != nil {
			v.Healthcheck = &api.AppComposeHealthcheckView{
				Test: hc.Test, Retries: hc.Retries, Disable: hc.Disable,
			}
			if hc.Interval != 0 {
				v.Healthcheck.Interval = hc.Interval.String()
			}
			if hc.Timeout != 0 {
				v.Healthcheck.Timeout = hc.Timeout.String()
			}
			if hc.StartPeriod != 0 {
				v.Healthcheck.StartPeriod = hc.StartPeriod.String()
			}
		}
		out.Services = append(out.Services, v)
	}
	return out
}
