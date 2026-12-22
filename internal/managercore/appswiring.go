package managercore

// appswiring.go — apps.Runtime 装配(naslo-cztn Phase 2;从 cmd/nasd(已退役,naslo-mht4)/
// appswiring.go 过渡复制,改包名,appsSurface/catalogSurface 合并到本文件,
// 纪律说明随码保留)。
//
// 链路(自底向上,全部既有缝的组合,零域改动):
//
//	container.Provider(docker compose 引擎腿,executil 编译期类)
//	  → AppsRuntime()(三值回执逐字段适配,providers/container)
//	  → apps.NewIsolationRuntime(inner, ensure)(拒启联动)
//	  → apps.Config.Runtime(域生命周期动词脱离 typed 拒绝)
//
// docker 二进制缺席 = Runtime 恒 nil:生命周期动词维持 typed 拒绝(apps
// .Config 的诚实降级裁决),路由面照常挂载——面存在、能力如实缺席。
//
// 与 nasd 的差异(§1.1 部署形态):appsource(app 源停写/导出)是
// protection 的腿,归 Core——Manager 不装配;apps 台账(apps 表)住
// Manager 自持库,compose 托管布局根在 Manager DataDir 下(Core 的
// apps-compose 目录与 Manager 的互不相干)。

import (
	"context"
	"fmt"
	"log"
	"sync"

	"naslo/internal/api"
	"naslo/internal/domain/apps"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/container"
	"naslo/internal/providers/container/appsruntime"
)

// resolveDockerBin 返回 docker 二进制绝对路径(缺席 = "";诚实缺席,
// 不猜 PATH 之外的落点)。
func resolveDockerBin() string {
	bin, err := managerLookPath("docker")
	if err != nil {
		return ""
	}
	return bin
}

// registerContainerClasses 把 docker compose 命令类注册进编译期注册表
// (registerAndSealCommandClasses 在 Seal 之前调用;缺席 = 类不注册,
// 使用时 typed EXEC_CLASS_UNREGISTERED——restic 同款诚实缺席)。
func registerContainerClasses(dockerBin string) {
	if dockerBin == "" {
		return
	}
	container.RegisterClasses(dockerBin)
}

// checkContainerClassShape 是 Seal 之后的 builder/policy 双钉自检。
func checkContainerClassShape(dockerBin string) {
	if dockerBin == "" {
		return
	}
	container.CheckClassShape(dockerBin)
}

// composeSpecRegistry 把 container.Registry 的 appID → compose 文件解析
// 缝到 apps 域的产品记录(一条身份一条派生)。服务实例在构造序上晚于
// Runtime,经 bind 在 NewService 之后立即闭合;绑定前 Lookup 如实 !ok。
type composeSpecRegistry struct {
	mu  sync.RWMutex
	svc *apps.Service
}

// bind 闭合服务引用(装配完成点调用一次;重复绑定是装配 bug)。
func (r *composeSpecRegistry) bind(svc *apps.Service) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.svc != nil {
		panic("nas-manager assembly: apps compose registry is already bound")
	}
	r.svc = svc
}

// Lookup 实现 container.Registry。无 compose 面的记录(空 ComposePath)
// 与未知 uid 同答 !ok;GetApp 的读取失败原样上抛(naslo-9ns7s:控制库
// 瞬时故障不得折成 !ok——消费方会把 NOT_FOUND 当确定性 Terminal,而
// 读取失败应当按其真实词形重试/排障)。ctx 由调用方透传,不再无预算。
// 已接管实例(naslo-q8s4p)携带行上记录的原项目名(ProjectOverride):
// 引擎寻址词的值只来自记录,provider 绝不从调用方取项目名。
func (r *composeSpecRegistry) Lookup(ctx context.Context, appID string) (container.Spec, bool, error) {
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
	if a.Management == apps.ManagementTakenOver && a.ComposeProject != "" {
		spec.ProjectOverride = a.ComposeProject
	}
	return spec, true, nil
}

// newAppsRuntime 组装生产 Runtime + 引擎全量观察缝:provider 适配 + 隔
// 离门控。返回 (nil, nil, nil) = docker 缺席的诚实缺席。
func newAppsRuntime(reg *composeSpecRegistry, dockerBin string) (apps.Runtime, apps.EngineObserver, error) {
	if dockerBin == "" {
		return nil, nil, nil
	}
	// 引擎身份留痕:docker 二进制在场 ≠ 真引擎。一次性只读身份探测;
	// podman shim 判别后照常接线——provider 六动词门逐个答具名 typed
	// CONTAINER_ENGINE_UNSUPPORTED;探测失败(daemon 未起)不挡装配。
	switch id, probeErr := container.ProbeEngineIdentity(context.Background(), dockerBin, nil); {
	case probeErr == nil && id == container.EnginePodman:
		log.Printf("nas-manager assembly: container engine is the PODMAN docker-emulation shim — unsupported; app lifecycle verbs refuse with CONTAINER_ENGINE_UNSUPPORTED; install Docker Engine")
	case probeErr != nil:
		log.Printf("nas-manager assembly: container engine identity probe failed (%v) — wiring anyway, verbs re-probe per call", probeErr)
	}
	provider, err := container.New(container.Config{
		Bin:      dockerBin,
		Registry: reg,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("nas-manager: container provider: %w", err)
	}
	gated, err := apps.NewIsolationRuntime(appsruntime.New(provider), appIsolationEnsure(provider))
	if err != nil {
		return nil, nil, fmt.Errorf("nas-manager: apps isolation runtime: %w", err)
	}
	return gated, appsruntime.NewObserver(provider), nil
}

// appIsolationEnsure 构造 rootful Docker 的只读拒启缝:provider 的
// engineGate 拒绝 Podman shim;AppNetworkSubnets 再确认项目自有 bridge
// 网和引擎读回子网。
func appIsolationEnsure(provider *container.Provider) apps.IsolationEnsure {
	return func(ctx context.Context, appID string) error {
		_, err := provider.AppNetworkSubnets(ctx, appID)
		return err
	}
}

// appsSurface 实现 api.AppsLifecycleSurface 与 api.ExternalDiscoverySurface:
// 域 Service 之上的投影适配(typed 拒绝逐字透传)。
type appsSurface struct {
	svc *apps.Service
}

// DiscoverExternal 投影已运行容器发现(域的候选形状逐字搬运)。
func (s appsSurface) DiscoverExternal(ctx context.Context) (api.ExternalCandidatesView, error) {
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

// ImportRunning 投影显式导入动词(身份重验在域)。
func (s appsSurface) ImportRunning(ctx context.Context, actorID string, req api.ExternalImportRequest) (api.AppView, error) {
	app, err := s.svc.ImportRunning(ctx, apps.ImportRunningSpec{
		Name:                     req.Name,
		ComposePath:              req.ComposePath,
		Project:                  req.Project,
		ContainerIDs:             req.ContainerIDs,
		AcceptSecurityDeviations: req.AcceptSecurityDeviations,
	}, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppView{}, err
	}
	return projectAppRecord(app), nil
}

func (s appsSurface) GetApp(ctx context.Context, uid string) (api.AppView, error) {
	a, err := s.svc.GetApp(ctx, uid)
	if err != nil {
		return api.AppView{}, err
	}
	return projectAppRecord(a), nil
}

// AppCompose 投影 compose 只读(装后展示面,端口/数据映射)。dataMappings
// (naslo-0g55d)从映射表投影,与 compose 文件解析的双源如实:映射行是
// app 级产品引用,compose 行是引擎声明词,互不派生互不改写。无 compose
// 面的记录(Official)AppCompose typed UNSUPPORTED——此时映射面也不投影
// compose,清单读走 ListVolumes;本方法按 UNSUPPORTED 原样透传,不吞。
func (s appsSurface) AppCompose(ctx context.Context, uid string) (api.AppComposeView, error) {
	m, err := s.svc.AppCompose(ctx, uid)
	if err != nil {
		return api.AppComposeView{}, err
	}
	view := projectCompose(m, uid)
	mappings, err := s.svc.ListVolumes(ctx, uid)
	if err != nil {
		return api.AppComposeView{}, err
	}
	view.DataMappings = projectDataMappings(mappings)
	return *view, nil
}

// ListVolumes 投影映射清单(naslo-0g55d 会话读面;域门逐字透传)。
func (s appsSurface) ListVolumes(ctx context.Context, uid string) ([]api.AppDataMappingView, error) {
	rows, err := s.svc.ListVolumes(ctx, uid)
	if err != nil {
		return nil, err
	}
	return projectDataMappings(rows), nil
}

// AddVolume 投影映射的管理写动词(naslo-0g55d admin 门;域 Active 门/
// 引用存在性门/UNIQUE 冲突逐字透传)。映射 CRUD 的域形状(naslo-6xx.2)
// 不携带审计事件(审计词表属 audit 域封闭词汇,本票不扩);调用方主体
// 按面签名接收,透传语义与其他管理写面一致。
func (s appsSurface) AddVolume(ctx context.Context, actorID string, uid string, req api.AppVolumeMappingRequest) (api.AppDataMappingView, error) {
	_ = actorID // 主体词形按面签名接收;域 CRUD 形状不携带审计(见上注)。
	v, err := s.svc.AddVolume(ctx, uid, apps.VolumeSpec{
		Target: req.Target, RefKind: req.RefKind, RefUID: req.RefUID, RefPath: req.RefPath,
	})
	if err != nil {
		return api.AppDataMappingView{}, err
	}
	return projectDataMapping(v), nil
}

// RemoveVolume 投影映射删除的管理写动词(naslo-0g55d admin 门;零行
// NOT_FOUND 逐字透传)。
func (s appsSurface) RemoveVolume(ctx context.Context, actorID, uid, volumeUID string) error {
	_ = actorID
	return s.svc.RemoveVolume(ctx, uid, volumeUID)
}

// ObserveVolumeMounts 投影数据映射的运行时确认(naslo-0g55d 会话读面;
// 域观察门与引擎不可证降级逐字透传)。
func (s appsSurface) ObserveVolumeMounts(ctx context.Context, uid string) (api.AppVolumeMountsView, error) {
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

// projectDataMappings 把域映射行投进 api 视图(逐字段;时间 jsonx 定宽)。
func projectDataMappings(rows []apps.Volume) []api.AppDataMappingView {
	out := make([]api.AppDataMappingView, 0, len(rows))
	for _, v := range rows {
		out = append(out, projectDataMapping(v))
	}
	return out
}

func projectDataMapping(v apps.Volume) api.AppDataMappingView {
	return api.AppDataMappingView{
		UID: v.UID, Target: v.Target, RefKind: v.RefKind, RefUID: v.RefUID,
		RefPath: v.RefPath, CreatedAt: jsonx.FormatTime(v.CreatedAt),
	}
}

// ObserveComposeDrift 投影 compose 漂移观察(naslo-qwbcp):域现算指纹
// 与记录基线比对,三词 Clean|Changed|Missing 与 baseline/current 指纹
// 逐字搬运(typed 拒绝——无 compose 面的记录 NOT_FOUND——逐字透传)。
func (s appsSurface) ObserveComposeDrift(ctx context.Context, uid string) (api.AppDriftView, error) {
	d, err := s.svc.ObserveCompose(ctx, uid)
	if err != nil {
		return api.AppDriftView{}, err
	}
	return projectComposeDrift(d), nil
}

// AcknowledgeCompose 投影基线确认(naslo-qwbcp):域的确认门(安全姿态
// 41uf1 / 网络边界 0v295 / NOT_FOUND / RESOURCE_VERSION_CONFLICT)与 CAS
// 逐字透传,本面只投基线推进后的记录。actorID 进审计上下文(naslo-w4rzk):
// 豁免高危姿态入基线的确认必须留痕「谁在何时接受了什么」。
func (s appsSurface) AcknowledgeCompose(ctx context.Context, actorID, uid string, expectedVersion int64, acceptSecurityDeviations bool) (api.AppView, error) {
	a, err := s.svc.AcknowledgeCompose(ctx, uid, expectedVersion, acceptSecurityDeviations, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppView{}, err
	}
	return projectAppRecord(a), nil
}

// projectComposeDrift 把域 Drift 投进观察面投影(逐字段;State 三词是
// 呈现词汇,不翻译不折算)。
func projectComposeDrift(d apps.Drift) api.AppDriftView {
	return api.AppDriftView{
		UID: d.AppUID, State: d.State, Baseline: d.Baseline, Current: d.Current,
	}
}

func (s appsSurface) Start(ctx context.Context, actorID, uid string) (api.AppRuntimeView, error) {
	r, err := s.svc.Start(ctx, uid, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return projectRuntimeReceipt(r), nil
}

func (s appsSurface) Stop(ctx context.Context, actorID, uid string) (api.AppRuntimeView, error) {
	r, err := s.svc.Stop(ctx, uid, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return projectRuntimeReceipt(r), nil
}

func (s appsSurface) ObserveRuntime(ctx context.Context, uid string) (api.AppRuntimeView, error) {
	return s.drive(ctx, uid, s.svc.ObserveRuntime)
}

// AppLogs 投影有界日志回看。
func (s appsSurface) AppLogs(ctx context.Context, uid, service string, tail int) (api.AppLogsView, error) {
	r, err := s.svc.AppLogs(ctx, uid, service, tail)
	if err != nil {
		return api.AppLogsView{}, err
	}
	return api.AppLogsView{
		Command: r.Command, UID: r.AppID, Service: service, Tail: tail, Text: r.LogText,
		Redriven: r.Redriven, Adjudicated: r.Adjudicated, Parked: r.Parked,
	}, nil
}

// Upgrade 投影用户触发的升级(域确认门/版本锚在域)。
func (s appsSurface) Upgrade(ctx context.Context, actorID, uid string, expectedVersion int64, confirmUpgrade bool) (api.AppRuntimeView, error) {
	r, err := s.svc.Upgrade(ctx, uid, expectedVersion, confirmUpgrade, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return projectRuntimeReceipt(r), nil
}

func (s appsSurface) drive(ctx context.Context, uid string,
	verb func(context.Context, string) (apps.RuntimeReceipt, error)) (api.AppRuntimeView, error) {
	r, err := verb(ctx, uid)
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return projectRuntimeReceipt(r), nil
}

// projectRuntimeReceipt 把域三值回执投进观察应答。
func projectRuntimeReceipt(r apps.RuntimeReceipt) api.AppRuntimeView {
	out := api.AppRuntimeView{
		Command:     r.Command,
		UID:         r.AppID,
		Services:    make([]api.AppRuntimeServiceState, 0, len(r.Services)),
		Redriven:    r.Redriven,
		Adjudicated: r.Adjudicated,
		Parked:      r.Parked,
	}
	for _, st := range r.Services {
		out.Services = append(out.Services, api.AppRuntimeServiceState{
			Service: st.Service, Container: st.Container, Image: st.Image,
			State: st.State, Health: st.Health, ExitCode: st.ExitCode,
		})
	}
	return out
}

func (s appsSurface) Uninstall(ctx context.Context, actorID, uid string, expectedVersion int64) (api.AppView, error) {
	a, err := s.svc.Uninstall(ctx, uid, expectedVersion, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppView{}, err
	}
	return projectAppRecord(a), nil
}

func (s appsSurface) DeleteData(ctx context.Context, actorID, uid string, expectedVersion int64, confirmDataLoss bool) (api.AppView, error) {
	res, err := s.svc.DeleteData(ctx, uid, expectedVersion, confirmDataLoss, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppView{}, err
	}
	return projectAppRecord(res.App), nil
}

// TakeOver 投影显式接管动词(naslo-q8s4p;域确认门/重验门/CAS 在域)。
func (s appsSurface) TakeOver(ctx context.Context, actorID, uid string, expectedVersion int64, confirmTakeover, acceptSecurityDeviations bool) (api.AppView, error) {
	a, err := s.svc.TakeOver(ctx, uid, expectedVersion, confirmTakeover, acceptSecurityDeviations,
		apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppView{}, err
	}
	return projectAppRecord(a), nil
}

// projectAppRecord 把一条 apps 行投进生命周期面的记录视图。
func projectAppRecord(a apps.App) api.AppView {
	return api.AppView{
		UID:            a.UID,
		Name:           a.Name,
		Kind:           a.Kind,
		Status:         a.Status,
		ComposeProject: a.ComposeProject,
		Management:     a.Management,
		EntityVersion:  a.EntityVersion,
		DataDestroyed:  !a.DataDestroyedAt.IsZero(),
		CreatedAt:      jsonx.FormatTime(a.CreatedAt),
		UpdatedAt:      jsonx.FormatTime(a.UpdatedAt),
	}
}

// catalogSurface 实现 api.CatalogSurface(nasd surfaces.go 的 catalog 部分
// 同形逐字复制:域 Catalog/Service 之上的投影)。
type catalogSurface struct {
	catalog *apps.Catalog
	svc     *apps.Service
}

func (s catalogSurface) ListSources(ctx context.Context) ([]api.CatalogSourceView, error) {
	rows, err := s.catalog.ListSources(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.CatalogSourceView, len(rows))
	for i, r := range rows {
		out[i] = api.CatalogSourceView{
			UID: r.UID, Name: r.Name, Kind: r.Kind, URL: r.URL,
			CreatedAt: jsonx.FormatTime(r.CreatedAt),
		}
	}
	return out, nil
}

func (s catalogSurface) AddSource(ctx context.Context, actorID, name, url string) (api.CatalogSourceView, error) {
	// 经用户 API 添加的源恒 OriginUser:kind 强制 ThirdParty。
	src, err := s.catalog.AddSource(ctx, apps.CatalogSourceSpec{Name: name, URL: url}, apps.OriginUser,
		apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.CatalogSourceView{}, err
	}
	return api.CatalogSourceView{
		UID: src.UID, Name: src.Name, Kind: src.Kind, URL: src.URL,
		CreatedAt: jsonx.FormatTime(src.CreatedAt),
	}, nil
}

func (s catalogSurface) RemoveSource(ctx context.Context, actorID, uid string) error {
	return s.catalog.RemoveSourceAudited(ctx, uid, apps.AuditContext{Source: "API", ActorID: actorID})
}

func (s catalogSurface) ListEntries(ctx context.Context, sourceUID, localePreference string) ([]api.CatalogEntryView, error) {
	entries, err := s.catalog.FetchIndexLocale(ctx, sourceUID, localePreference)
	if err != nil {
		return nil, err
	}
	out := make([]api.CatalogEntryView, 0, len(entries))
	for _, e := range entries {
		view := api.CatalogEntryView{
			ID: e.ID, Name: e.Name, Description: e.Description, Icon: e.Icon,
			Thumbnail: e.Thumbnail, Version: e.Version, Compose: e.Compose,
		}
		for _, shot := range e.Screenshots {
			view.Screenshots = append(view.Screenshots, api.CatalogScreenshotView{URL: shot.URL, Alt: shot.Alt})
		}
		for _, p := range e.Params {
			view.Params = append(view.Params, api.CatalogParamView{
				Name: p.Name, Default: p.Default, Description: p.Description, Required: p.Required,
			})
		}
		if e.Entry != nil {
			view.Entry = &api.CatalogEntryPointView{Scheme: e.Entry.Scheme, Port: e.Entry.Port, Path: e.Entry.Path}
		}
		out = append(out, view)
	}
	return out, nil
}

func (s catalogSurface) Install(ctx context.Context, actorID string, req api.CatalogInstallRequest) (api.CatalogInstallResponse, error) {
	res, err := s.catalog.InstallFromCatalog(ctx, apps.CatalogInstallSpec{
		SourceUID: req.SourceUID, EntryID: req.EntryID, Name: req.Name,
		Params: req.Params, Compose: req.Compose, CustomDataDir: req.CustomDataDir,
		Volumes:                  projectInstallVolumes(req.Volumes),
		AcceptSecurityDeviations: req.AcceptSecurityDeviations,
		IdempotencyKey:           req.IdempotencyKey, LocalePreference: req.LocalePreference,
	}, apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.CatalogInstallResponse{}, err
	}
	out := api.CatalogInstallResponse{App: projectCatalogApp(res.App), SourceKind: res.Source.Kind}
	if res.Entry.Entry != nil {
		out.Entry = &api.CatalogEntryPointView{Scheme: res.Entry.Entry.Scheme, Port: res.Entry.Entry.Port, Path: res.Entry.Entry.Path}
	}
	// 安装结果的 compose 投影:安装完成后对盘面文件现解析;解析失败如实
	// 省略该展示字段——安装结局以 App 记录为准。dataMappings(naslo-0g55d)
	// 同批携带:安装时映射批的落定事实,从映射表现读。
	if compose, cerr := s.svc.AppCompose(ctx, res.App.UID); cerr == nil {
		out.Compose = projectCompose(compose, res.App.UID)
		if mappings, merr := s.svc.ListVolumes(ctx, res.App.UID); merr == nil {
			out.Compose.DataMappings = projectDataMappings(mappings)
		}
	}
	return out, nil
}

// projectInstallVolumes 把安装请求的映射声明逐字投进域 spec(装配侧映射,
// api 不 import 业务领域;词形与预算由域准入 typed 拒绝)。
func projectInstallVolumes(views []api.AppVolumeMappingRequest) []apps.VolumeSpec {
	if len(views) == 0 {
		return nil
	}
	out := make([]apps.VolumeSpec, 0, len(views))
	for _, v := range views {
		out = append(out, apps.VolumeSpec{
			Target: v.Target, RefKind: v.RefKind, RefUID: v.RefUID, RefPath: v.RefPath,
		})
	}
	return out
}

func (s catalogSurface) ListApps(ctx context.Context) ([]api.CatalogAppView, error) {
	rows, err := s.svc.ListApps(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.CatalogAppView, len(rows))
	for i, a := range rows {
		out[i] = projectCatalogApp(a)
	}
	return out, nil
}

// projectCatalogApp 是域 App → api.CatalogAppView 的逐字段投影(应用列
// 表;时间为 jsonx 定宽 UTC)。
func projectCatalogApp(a apps.App) api.CatalogAppView {
	return api.CatalogAppView{
		UID: a.UID, Name: a.Name, Kind: a.Kind, Status: a.Status,
		CreatedAt: jsonx.FormatTime(a.CreatedAt), UpdatedAt: jsonx.FormatTime(a.UpdatedAt),
	}
}

// projectCompose 是域 ComposeModel → api.AppComposeView 的逐字段投影
// (nasd surfaces.go projectCompose 同形)。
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

// coreVolumeRefCheck 是 apps 域 VolumeRefCheck 缝的 Manager 装配实现
// (naslo-afde3):映射引用的 Space/Folder 行归 Core 库(本进程自持库的
// storage_spaces/shared_folders 契约恒零行),存在性事实只能来自协调
// 通道。RefSpace 走 space 台账读腿(typed NOT_FOUND 逐字透传);RefFolder
// 走 folder 事实通道(墓碑行在 Core 侧服务面即 typed NOT_FOUND,
// servicefolders.go 同词)。通道失联两腿均 typed SERVER_BUSY
// (fail-closed:证据通道失效不是「引用不存在」,也不是「存在」)。
// 调用发生在 apps 域写事务之外(§9)。
func coreVolumeRefCheck(core *CoreClient) func(ctx context.Context, spec apps.VolumeSpec) error {
	ledger := spaceLedgerClient{core: core}
	return func(ctx context.Context, spec apps.VolumeSpec) error {
		switch spec.RefKind {
		case apps.RefSpace:
			_, err := ledger.getSpace(ctx, spec.RefUID)
			return err
		case apps.RefFolder:
			_, err := core.GetFolder(ctx, spec.RefUID)
			return err
		}
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("apps: unknown volume ref kind %q", spec.RefKind))
	}
}
