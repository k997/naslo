package managercore

// face_officialapps.go — 官方集成编排面(naslo-27se,GAP-01 安装;naslo-z7qd
// 生命周期):api.OfficialAppsSurface 的 Manager 侧实现。编排全链在
// Manager(§7 部署职责:apps 台账 + Runtime),登记/注销实例行经 Core 服务
// 令牌窄面(coreclient_integrations.go)完成:
//
//	resume-by-name(Active Official 同名在场 → 跳过 Install*)
//	  → InstallJellyfin/InstallImmich(域动词,事务外盘面 + 单写事务)
//	  → StartJellyfin/StartImmich(域动词,引擎把项目拉起来)
//	  → Core 登记(InitializeInstance 写实例行进 Core 库)
//
// 为什么 resume-by-name:安装路由按名续作——崩溃在 install 与 register
// 之间的 admin 重试时,Install* 在名字上恒 ALREADY_EXISTS,没有续作腿
// 就是死局;同名 Active Official 在场即跳过安装直走到启动+登记。
//
// # 生命周期(naslo-z7qd)
//
// 启停/升级/卸载/销毁数据五条腿都以 compose env 的端口键鉴别集成
// (officialKindOf):apps 行没有鉴别列(QNA F10 不预建注册表),env 是
// Manager 自己的盘面事实,与 installOrResume 同源。鉴别不了的(无 env /
// 无任何官方端口键)= typed NOT_FOUND,不猜、不按名字猜。
//
// 卸载的两段次序(硬裁决):**先 deregister Core 实例行,再卸载 apps 行**。
// 反过来(先拆应用再摘行)会把一个已拆除的容器继续留在能力探针前:
// Media/Photos 面仍报"已登记"并朝它寻址。deregister 失败 = typed 上抛,
// apps 行不动(仍 Active),admin 重试;本编排绝不带着一个仍被声明的实例
// 去拆应用。deregister 应答 NOT_FOUND = 目标态(未声明)已达成——上一次
// 调用已成功摘行,按幂等收敛继续卸载;不这样做的话,"deregister 成功而
// 卸载失败"的重试会死在「行已缺席」上,卸载永无完成日。apps 卸载随后失败
// 时行保持 Active,admin 重试(此时 deregister 已在上一轮达成,重试走
// NOT_FOUND 收敛腿)。
//
// 三态回执如实(runtime.go 契约):Start*/Stop*/Upgrade* 的失败(确定失败/
// 不可证降级)由域动词逐字上抛,本面不翻译、不折算、绝不重驱——
// UNCERTAIN 的 typed 词就是诚实报告,重试是 admin 的显式动作。
//
// v1 范围(诚实缺席):Jellyfin 容器身份取 Manager 进程 uid:gid
// (cmd/nasd-e2e/media.go 同先例;升级同此,不在 wire 上);Immich
// DBPassword 安装时由本面 crypto/rand 铸造(immich.go 的调用方契约:高熵
// 随机值由调用方生成,域只准入形状),升级时**读回现有 .env 原值重声明**
// (officialImmichDBPassword 的理由);MediaMounts/External libraries 是
// 可选声明(naslo-l52m ① 的 picker UI 传它们)。
//
// naslo-1m6iy(操作员回退入口):RecoveryRollback 把 parked 升级 journal
// 的显式结算动词挂进本面——鉴别前置与启停同纪律(env 端口键;鉴别不了
// 不触达域动词),回退机械是 kind 无关的单一域动词(声明还原 + 观察回执),
// 资格词门(journal 原词逐字)与确认门在域。面形态与资格词校验矩阵的裁决
// 见域动词文件头(internal/domain/apps/rollbackofficial.go)。
//
// naslo-sqfed(运行时观察读面):ObserveRuntime 把域 verbPs 观察动词
// (ObserveImmich/ObserveJellyfin,实现早已完整)挂进本面——Manager 侧被
// 托管容器/服务的实际运行状态,与 Core 侧上游健康观察两轴不合并。鉴别
// 前置与启停同纪律;三值收据如实投影(projectRuntimeReceipt),零翻译
// 零重驱;观察不是管理写动作,零审计。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"naslo/integrations/immich"
	"naslo/integrations/jellyfin"
	"naslo/internal/api"
	"naslo/internal/domain/apps"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// officialAppsDomain 是编排面消费的 apps 域动词子集(生产由
// *apps.Service 满足;测试以 fake 注入——编排逻辑不依赖域装配形状)。
// DeleteData 是域里对 Official 行原样适用的既有动词(它不经
// loadActiveApp,因而不被 NOT_IMPLEMENTED 拒):卸载后销毁自有数据的唯一
// 入口,本面不为它复制第二个实现。
type officialAppsDomain interface {
	ListApps(ctx context.Context) ([]apps.App, error)
	InstallJellyfin(ctx context.Context, spec apps.JellyfinInstallSpec, callers ...apps.AuditContext) (apps.App, error)
	StartJellyfin(ctx context.Context, uid string, callers ...apps.AuditContext) (apps.RuntimeReceipt, error)
	StopJellyfin(ctx context.Context, uid string, callers ...apps.AuditContext) (apps.RuntimeReceipt, error)
	UpgradeJellyfin(ctx context.Context, uid string, expectedVersion int64, spec apps.JellyfinUpgradeSpec, callers ...apps.AuditContext) (apps.App, apps.RuntimeReceipt, error)
	UninstallJellyfin(ctx context.Context, uid string, expectedVersion int64, callers ...apps.AuditContext) (apps.App, error)
	InstallImmich(ctx context.Context, spec apps.ImmichInstallSpec, callers ...apps.AuditContext) (apps.App, error)
	StartImmich(ctx context.Context, uid string, callers ...apps.AuditContext) (apps.RuntimeReceipt, error)
	StopImmich(ctx context.Context, uid string, callers ...apps.AuditContext) (apps.RuntimeReceipt, error)
	UpgradeImmich(ctx context.Context, uid string, expectedVersion int64, spec apps.ImmichUpgradeSpec, callers ...apps.AuditContext) (apps.App, apps.RuntimeReceipt, error)
	UninstallImmich(ctx context.Context, uid string, expectedVersion int64, callers ...apps.AuditContext) (apps.App, error)
	DeleteData(ctx context.Context, uid string, expectedVersion int64, confirmDataLoss bool, callers ...apps.AuditContext) (apps.DeleteDataResult, error)
	// RollbackOfficial 是操作员显式回退(naslo-1m6iy):结算一个 parked
	// 升级 journal(域侧只服务 pre-start-rollback 资格;资格不符 typed
	// 逐字拒绝)。回退机械是 kind 无关的(声明还原 + 观察回执),单一
	// 域动词服务两个官方集成。
	RollbackOfficial(ctx context.Context, uid string, confirmRollback bool, callers ...apps.AuditContext) (apps.UpgradeJournal, error)
	// ObserveJellyfin / ObserveImmich 是官方集成的只读观察(naslo-sqfed):
	// 域 verbPs 的引擎读回(被托管容器/服务的实际运行状态),RuntimeReceipt
	// 三值如实。零审计(action 为空):观察不是管理写动作。
	ObserveJellyfin(ctx context.Context, uid string) (apps.RuntimeReceipt, error)
	ObserveImmich(ctx context.Context, uid string) (apps.RuntimeReceipt, error)
}

// officialCoreRegistrar 是 Core 窄面的通道子集(生产由 *CoreClient 满足;
// 测试以 fake 注入)。登记/注销(naslo-z7qd):实例行归 Core 库,唯一写者
// 在本面。GetFolder(naslo-yfmxe):挂载声明台账预检的解析面——按 folder
// 稳定 ID 读 Core 登记的宿主路径(coreclient_sharing.go 的既有通道方法)。
type officialCoreRegistrar interface {
	RegisterJellyfinInstance(ctx context.Context, appInstanceUID, baseURL string) (CoreIntegrationInstance, error)
	RegisterImmichInstance(ctx context.Context, appInstanceUID, baseURL string) (CoreIntegrationInstance, error)
	DeregisterJellyfinInstance(ctx context.Context, appInstanceUID string) error
	DeregisterImmichInstance(ctx context.Context, appInstanceUID string) error
	GetFolder(ctx context.Context, uid string) (CoreFolder, error)
	ListRoots(ctx context.Context) ([]CoreRoot, error)
}

// 官方集成的 compose env 端口键(安装动词渲染的唯一插值参数集;
// 读回发布端口的事实源——Manager 自己的盘面,不猜)。同时是集成鉴别:
// apps 行无鉴别列,env 携带哪个集成的端口键就归哪个集成。
const (
	officialJellyfinEnvPortKey = "JELLYFIN_PORT"
	officialImmichEnvPortKey   = "IMMICH_PORT"
)

// 集成鉴别词(内部词汇,不上 wire)。
const (
	officialKindJellyfin = "jellyfin"
	officialKindImmich   = "immich"
)

// officialLifecycleSurface 实现 api.OfficialAppsSurface。
type officialLifecycleSurface struct {
	apps officialAppsDomain
	core officialCoreRegistrar
	// jellyfinUser 是容器身份 uid:gid(Manager 进程身份;实机钉出的权限
	// 事实——镜像缺省 root 会把 root 属主文件写进应用数据目录)。
	jellyfinUser string
	// composeRoot 是 compose 托管布局根(Manager DataDir 下;读回发布
	// 端口/数据库口令的 .env 住在 <composeRoot>/<uid>/.env)。
	composeRoot string
}

// assembleOfficialAppsFace 接线官方编排面(resolver 与授权缝沿用
// 身份契约 identity.go:管理写面 admin 门,角色事实 = Core 注入并核验
// 的身份头)。composeRoot 由装配给(Manager 自己的 apps-compose 布局)。
func assembleOfficialAppsFace(resolver *actorSessionResolver, core *CoreClient, appsSvc officialAppsDomain, composeRoot string) (*api.OfficialAppsService, error) {
	if resolver == nil || core == nil || appsSvc == nil {
		return nil, errs.E(errs.CodeInternal,
			"nas-manager: official apps face requires the session resolver, the core client and the apps domain")
	}
	svc, err := api.NewOfficialAppsService(api.OfficialAppsDeps{
		Surface: officialLifecycleSurface{
			apps:         appsSvc,
			core:         core,
			jellyfinUser: fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
			composeRoot:  composeRoot,
		},
		Sessions:  resolver,
		Authorize: api.OfficialAppsAuthorizer(managerPrincipalAdmin("apps")),
	})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: official apps api: %w", err)
	}
	return svc, nil
}

func (s officialLifecycleSurface) InstallJellyfin(ctx context.Context, actorID string, req api.OfficialInstallRequest) (api.OfficialInstallResponse, error) {
	// 异族腿的声明在此同向拒绝(wire 侧严格解码已把 external 判为未知
	// 字段;这里是编排面的第二道,防未来 wire 放宽后静默丢弃)。
	if len(req.External) > 0 {
		return api.OfficialInstallResponse{}, errs.E(errs.CodeSchemaInvalid,
			"apps: the jellyfin install leg refuses external libraries; the immich leg owns that declaration",
			"field", "external")
	}
	if err := s.verifyMountDeclarations(ctx, "mediaMounts", mediaMountDeclarations(req.MediaMounts)); err != nil {
		return api.OfficialInstallResponse{}, err
	}
	audit := apps.AuditContext{Source: "API", ActorID: actorID}
	app, err := s.installOrResume(ctx, officialKindJellyfin, officialJellyfinEnvPortKey, req.Name, func(ctx context.Context) (apps.App, error) {
		return s.apps.InstallJellyfin(ctx, apps.JellyfinInstallSpec{
			Name:        req.Name,
			HostPort:    req.HostPort,
			User:        s.jellyfinUser,
			MediaMounts: jellyfinMediaMounts(req.MediaMounts),
		}, audit)
	})
	if err != nil {
		return api.OfficialInstallResponse{}, err
	}
	// Start*(域动词):三值回执如实上抛——确定失败与不可证降级都是
	// typed 错误(域已拒绝伪造),本面不翻译、不折算、绝不重驱。
	if _, err := s.apps.StartJellyfin(ctx, app.UID, audit); err != nil {
		return api.OfficialInstallResponse{}, err
	}
	baseURL, err := s.publishedBaseURL(app.UID, officialJellyfinEnvPortKey)
	if err != nil {
		return api.OfficialInstallResponse{}, err
	}
	inst, err := s.core.RegisterJellyfinInstance(ctx, app.UID, baseURL)
	if err != nil {
		return api.OfficialInstallResponse{}, err
	}
	return api.OfficialInstallResponse{App: projectAppRecord(app), Instance: projectOfficialInstance(inst)}, nil
}

func (s officialLifecycleSurface) InstallImmich(ctx context.Context, actorID string, req api.OfficialInstallRequest) (api.OfficialInstallResponse, error) {
	if len(req.MediaMounts) > 0 {
		return api.OfficialInstallResponse{}, errs.E(errs.CodeSchemaInvalid,
			"apps: the immich install leg refuses media mounts; the jellyfin leg owns that declaration",
			"field", "mediaMounts")
	}
	if err := s.verifyMountDeclarations(ctx, "external", externalLibraryDeclarations(req.External)); err != nil {
		return api.OfficialInstallResponse{}, err
	}
	audit := apps.AuditContext{Source: "API", ActorID: actorID}
	app, err := s.installOrResume(ctx, officialKindImmich, officialImmichEnvPortKey, req.Name, func(ctx context.Context) (apps.App, error) {
		password, err := mintImmichDBPassword()
		if err != nil {
			return apps.App{}, err
		}
		return s.apps.InstallImmich(ctx, apps.ImmichInstallSpec{
			Name:       req.Name,
			HostPort:   req.HostPort,
			DBPassword: password,
			External:   immichExternalLibraries(req.External),
		}, audit)
	})
	if err != nil {
		return api.OfficialInstallResponse{}, err
	}
	// Start*(域动词):三值回执如实上抛(同 jellyfin 腿,不重驱)。
	if _, err := s.apps.StartImmich(ctx, app.UID, audit); err != nil {
		return api.OfficialInstallResponse{}, err
	}
	baseURL, err := s.publishedBaseURL(app.UID, officialImmichEnvPortKey)
	if err != nil {
		return api.OfficialInstallResponse{}, err
	}
	inst, err := s.core.RegisterImmichInstance(ctx, app.UID, baseURL)
	if err != nil {
		return api.OfficialInstallResponse{}, err
	}
	return api.OfficialInstallResponse{App: projectAppRecord(app), Instance: projectOfficialInstance(inst)}, nil
}

// installOrResume 是按名续作的裁决点:同名 Active Official 在场(且其
// compose env 携带本集成的端口键)时跳过 install(崩溃在 install 与
// register 之间的重进不走死局),否则执行安装动词。异族同名(另一个官方
// 集成占了名字)= typed 冲突:不把 Jellyfin 应用登记成 Immich 实例。
func (s officialLifecycleSurface) installOrResume(ctx context.Context, kind, envKey, name string,
	install func(context.Context) (apps.App, error)) (apps.App, error) {
	rows, err := s.apps.ListApps(ctx)
	if err != nil {
		return apps.App{}, err
	}
	for _, a := range rows {
		if a.Kind != apps.KindOfficial || a.Name != name {
			continue
		}
		// ListApps 只列 Active;同名 Official 在场即续作候选。env 的端口键
		// 是集成鉴别(apps 行无鉴别列,QNA F10 不预建注册表;env 是 Manager
		// 自己的盘面事实)。
		raw, ok, err := officialComposeEnv(s.composeRoot, a.UID)
		if err != nil {
			return apps.App{}, err
		}
		if occupant, known := officialKindFromEnv(raw); !ok || !known || occupant != kind {
			return apps.App{}, errs.E(errs.CodeAlreadyExists,
				fmt.Sprintf("apps: an Active Official app named %q exists but belongs to the other integration; the %s install verb refuses to adopt it", name, kind),
				"name", name, "uid", a.UID, "kind", kind)
		}
		return a, nil
	}
	return install(ctx)
}

/* --- 生命周期(naslo-z7qd) --------------------------------------------- */

// Start / Stop:官方集成的启停(§7 生命周期归专用集成代码;通用 verbs 对
// Official 恒 NOT_IMPLEMENTED)。鉴别前置:env 鉴别不了的 uid 连域动词都
// 不触达(typed NOT_FOUND,不猜集成)。
func (s officialLifecycleSurface) Start(ctx context.Context, actorID, uid string) (api.AppRuntimeView, error) {
	kind, err := officialKindOf(s.composeRoot, uid)
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	audit := apps.AuditContext{Source: "API", ActorID: actorID}
	var r apps.RuntimeReceipt
	switch kind {
	case officialKindJellyfin:
		r, err = s.apps.StartJellyfin(ctx, uid, audit)
	case officialKindImmich:
		r, err = s.apps.StartImmich(ctx, uid, audit)
	}
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return projectRuntimeReceipt(r), nil
}

func (s officialLifecycleSurface) Stop(ctx context.Context, actorID, uid string) (api.AppRuntimeView, error) {
	kind, err := officialKindOf(s.composeRoot, uid)
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	audit := apps.AuditContext{Source: "API", ActorID: actorID}
	var r apps.RuntimeReceipt
	switch kind {
	case officialKindJellyfin:
		r, err = s.apps.StopJellyfin(ctx, uid, audit)
	case officialKindImmich:
		r, err = s.apps.StopImmich(ctx, uid, audit)
	}
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return projectRuntimeReceipt(r), nil
}

// Upgrade:用户事实的重新声明(端口 + 挂载集 + 跨版本确认)。域动词的
// place → CAS → converge 顺序与三态语义原样生效;本面只做鉴别、把
// Manager 侧持有的事实(容器身份/数据库口令)补进 spec。
func (s officialLifecycleSurface) Upgrade(ctx context.Context, actorID, uid string, expectedVersion int64,
	req api.OfficialUpgradeRequest) (api.OfficialUpgradeView, error) {
	kind, err := officialKindOf(s.composeRoot, uid)
	if err != nil {
		return api.OfficialUpgradeView{}, err
	}
	audit := apps.AuditContext{Source: "API", ActorID: actorID}
	switch kind {
	case officialKindJellyfin:
		if len(req.External) > 0 {
			return api.OfficialUpgradeView{}, errs.E(errs.CodeSchemaInvalid,
				"apps: the jellyfin upgrade leg refuses external libraries; the immich leg owns that declaration",
				"field", "external")
		}
		if err := s.verifyMountDeclarations(ctx, "mediaMounts", mediaMountDeclarations(req.MediaMounts)); err != nil {
			return api.OfficialUpgradeView{}, err
		}
		app, r, err := s.apps.UpgradeJellyfin(ctx, uid, expectedVersion, apps.JellyfinUpgradeSpec{
			HostPort:                  req.HostPort,
			User:                      s.jellyfinUser,
			MediaMounts:               jellyfinMediaMounts(req.MediaMounts),
			AcceptNoRollbackGuarantee: req.AcceptNoRollbackGuarantee,
		}, audit)
		if err != nil {
			return api.OfficialUpgradeView{}, err
		}
		return api.OfficialUpgradeView{App: projectAppRecord(app), Runtime: projectRuntimeReceipt(r)}, nil
	case officialKindImmich:
		if len(req.MediaMounts) > 0 {
			return api.OfficialUpgradeView{}, errs.E(errs.CodeSchemaInvalid,
				"apps: the immich upgrade leg refuses media mounts; the jellyfin leg owns that declaration",
				"field", "mediaMounts")
		}
		if err := s.verifyMountDeclarations(ctx, "external", externalLibraryDeclarations(req.External)); err != nil {
			return api.OfficialUpgradeView{}, err
		}
		// 数据库口令读回现有 .env 原值重声明(不重新铸造的理由见
		// officialImmichDBPassword 头注)。
		password, err := officialImmichDBPassword(s.composeRoot, uid)
		if err != nil {
			return api.OfficialUpgradeView{}, err
		}
		app, r, err := s.apps.UpgradeImmich(ctx, uid, expectedVersion, apps.ImmichUpgradeSpec{
			HostPort:                  req.HostPort,
			DBPassword:                password,
			External:                  immichExternalLibraries(req.External),
			AcceptNoRollbackGuarantee: req.AcceptNoRollbackGuarantee,
		}, audit)
		if err != nil {
			return api.OfficialUpgradeView{}, err
		}
		return api.OfficialUpgradeView{App: projectAppRecord(app), Runtime: projectRuntimeReceipt(r)}, nil
	}
	return api.OfficialUpgradeView{}, errs.E(errs.CodeInternal,
		fmt.Sprintf("nas-manager: official upgrade reached no leg for kind %q", kind), "uid", uid)
}

// Uninstall:停止管理(§7 默认保留数据;数据销毁走 DeleteData 单独确认)。
// 次序硬裁决见文件头:先 deregister Core 实例行,再卸载 apps 行。
func (s officialLifecycleSurface) Uninstall(ctx context.Context, actorID, uid string, expectedVersion int64) (api.AppView, error) {
	kind, err := officialKindOf(s.composeRoot, uid)
	if err != nil {
		return api.AppView{}, err
	}
	audit := apps.AuditContext{Source: "API", ActorID: actorID}
	switch kind {
	case officialKindJellyfin:
		if err := s.deregisterJellyfin(ctx, uid); err != nil {
			return api.AppView{}, err
		}
		app, err := s.apps.UninstallJellyfin(ctx, uid, expectedVersion, audit)
		if err != nil {
			return api.AppView{}, err
		}
		return projectAppRecord(app), nil
	case officialKindImmich:
		if err := s.deregisterImmich(ctx, uid); err != nil {
			return api.AppView{}, err
		}
		app, err := s.apps.UninstallImmich(ctx, uid, expectedVersion, audit)
		if err != nil {
			return api.AppView{}, err
		}
		return projectAppRecord(app), nil
	}
	return api.AppView{}, errs.E(errs.CodeInternal,
		fmt.Sprintf("nas-manager: official uninstall reached no leg for kind %q", kind), "uid", uid)
}

// DeleteData:销毁已卸载官方应用的自有数据(§7 单独确认)。域动词
// (DeleteData)对 Official 行原样适用——它不经 loadActiveApp,因而不被
// NOT_IMPLEMENTED 拒;confirmDataLoss 与 expectedVersion 两个门都由域层
// 裁决,本面只补鉴别(非官方 uid = typed NOT_FOUND,本面不替别的 kind
// 服务)。
func (s officialLifecycleSurface) DeleteData(ctx context.Context, actorID, uid string, expectedVersion int64,
	confirmDataLoss bool) (api.AppView, error) {
	if _, err := officialKindOf(s.composeRoot, uid); err != nil {
		return api.AppView{}, err
	}
	res, err := s.apps.DeleteData(ctx, uid, expectedVersion, confirmDataLoss,
		apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.AppView{}, err
	}
	return projectAppRecord(res.App), nil
}

// deregisterJellyfin / deregisterImmich:摘除 Core 侧实例行,并把「行本已
// 缺席」(NOT_FOUND)按目标态(未声明)已达成收敛——上一次调用已成功摘行,
// 幂等;其余 typed 拒绝逐字上抛(不盲重试,纪律 6)。
func (s officialLifecycleSurface) deregisterJellyfin(ctx context.Context, uid string) error {
	err := s.core.DeregisterJellyfinInstance(ctx, uid)
	if err != nil && !errs.Is(err, errs.CodeNotFound) {
		return err
	}
	return nil
}

func (s officialLifecycleSurface) deregisterImmich(ctx context.Context, uid string) error {
	err := s.core.DeregisterImmichInstance(ctx, uid)
	if err != nil && !errs.Is(err, errs.CodeNotFound) {
		return err
	}
	return nil
}

// RecoveryRollback:操作员显式回退(naslo-1m6iy)。鉴别前置与启停同纪律
// (env 端口键鉴别不了的 uid 连域动词都不触达,typed NOT_FOUND 不猜集成);
// 域动词的确认门、资格词门与三态结算逐字透传——本面不翻译、不折算
// (SettledOutcome=failed 是被回退升级的事实,投影如实携带)。
func (s officialLifecycleSurface) RecoveryRollback(ctx context.Context, actorID, uid string,
	confirmRollback bool) (api.OfficialRecoveryView, error) {
	if _, err := officialKindOf(s.composeRoot, uid); err != nil {
		return api.OfficialRecoveryView{}, err
	}
	j, err := s.apps.RollbackOfficial(ctx, uid, confirmRollback,
		apps.AuditContext{Source: "API", ActorID: actorID})
	if err != nil {
		return api.OfficialRecoveryView{}, err
	}
	return projectUpgradeJournal(j), nil
}

// ObserveRuntime 是官方集成的只读观察(naslo-sqfed):被托管容器/服务的
// 实际运行状态——与 Core 侧上游连接/内容服务健康观察(integrations 面)
// 是两轴观察,不合并(2026-11-19 裁决)。鉴别前置与启停同纪律(env 端口键
// 鉴别不了的 uid 连域动词都不触达,typed NOT_FOUND 不猜集成——env 文件
// 缺席的「从未安装/盘面被外部清空」与无端口键的「非托管面」同词形);域
// 动词 ObserveImmich/ObserveJellyfin(verbPs)的 ps 读回三值如实:成功是
// Known 收据的投影,确定失败与不可证降级 typed 逐字上抛——本面不翻译、
// 不折算、绝不重驱。观察零审计、零落库(§7 基本状态靠观察呈现)。
func (s officialLifecycleSurface) ObserveRuntime(ctx context.Context, uid string) (api.AppRuntimeView, error) {
	kind, err := officialKindOf(s.composeRoot, uid)
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	var r apps.RuntimeReceipt
	switch kind {
	case officialKindJellyfin:
		r, err = s.apps.ObserveJellyfin(ctx, uid)
	case officialKindImmich:
		r, err = s.apps.ObserveImmich(ctx, uid)
	}
	if err != nil {
		return api.AppRuntimeView{}, err
	}
	return projectRuntimeReceipt(r), nil
}

/* --- 盘面事实 ---------------------------------------------------------- */

// officialComposeEnv 读回应用的 compose .env 字节(Manager 自己的盘面;
// 安装/升级动词渲染的同款文法)。文件缺席 = (nil, false, nil)(调用方裁决
// 是「未安装」还是「已拆除」);读失败 = typed 拒绝(装配事实缺损,不猜)。
func officialComposeEnv(composeRoot, uid string) ([]byte, bool, error) {
	raw, err := os.ReadFile(filepath.Join(composeRoot, uid, ".env"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("nas-manager: read official app compose env of %s: %w", uid, err)
	}
	return raw, true, nil
}

// officialKindFromEnv 按端口键鉴别集成(apps 行无鉴别列,QNA F10;env 是
// Manager 自己的盘面事实)。两个键都不在场 = (,false)——调用方按「鉴别
// 不了」裁决,不按名字猜。
func officialKindFromEnv(raw []byte) (string, bool) {
	if _, ok := officialEnvValue(raw, officialJellyfinEnvPortKey); ok {
		return officialKindJellyfin, true
	}
	if _, ok := officialEnvValue(raw, officialImmichEnvPortKey); ok {
		return officialKindImmich, true
	}
	return "", false
}

// officialKindOf 鉴别一个 Official 应用属于哪个集成。文件缺席 = typed
// NOT_FOUND(从未安装/盘面被外部清空);文件在场但无任何官方端口键 = typed
// NOT_FOUND(既不是 Jellyfin 也不是 Immich 的托管面)——两种都是「鉴别
// 事实缺席」的诚实呈现,不猜、不按名字猜。
func officialKindOf(composeRoot, uid string) (string, error) {
	raw, ok, err := officialComposeEnv(composeRoot, uid)
	if err != nil {
		return "", err
	}
	if kind, known := officialKindFromEnv(raw); ok && known {
		return kind, nil
	}
	return "", errs.E(errs.CodeNotFound,
		fmt.Sprintf("apps: the compose env of app %s records no official integration port key; the lifecycle verbs cannot tell which integration owns it", uid),
		"uid", uid)
}

// officialImmichDBPassword 读回现有 .env 里的数据库口令(升级时原值重声明)。
//
// 为什么不重新铸造:上游 postgres 只在数据目录首初始化时应用
// POSTGRES_PASSWORD;升级换新值会让 server 容器拿新口令连旧库,认证失败
// 是确定性的、永不自愈(纪律 6——不是可重试的瞬态)。重声明因此必须是盘面
// 上那个值。文法由 immich.ValidateDBPassword 在域层准入:安装时铸造的
// 是 hex 词形(buildEnvFile 的单引号字面量对无嵌入单引号的值往返无损,
// officialEnvValue 成对去引号),读回值因此恒在域准入 charset 内。
func officialImmichDBPassword(composeRoot, uid string) (string, error) {
	raw, ok, err := officialComposeEnv(composeRoot, uid)
	if err != nil {
		return "", err
	}
	value, present := "", false
	if ok {
		value, present = officialEnvValue(raw, immich.EnvDBPassword)
	}
	if !present {
		return "", errs.E(errs.CodeNotFound,
			fmt.Sprintf("apps: the compose env of app %s records no %s; the immich upgrade re-declares the existing credential, it does not mint a new one", uid, immich.EnvDBPassword),
			"uid", uid, "field", immich.EnvDBPassword)
	}
	return value, nil
}

// publishedBaseURL 读回应用的发布端口并组装回环基址(写后必观察:安装
// 动词渲染的 .env 是 compose 发布的唯一事实源,端口以盘面读回为准,
// 不以请求参数复述——续作路径的旧安装同样适用)。
func (s officialLifecycleSurface) publishedBaseURL(uid, envKey string) (string, error) {
	port, ok, err := readOfficialEnvPort(s.composeRoot, uid, envKey)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errs.E(errs.CodeNotFound,
			fmt.Sprintf("apps: the %s compose env of app %s records no %s; install the app first", envKey, uid, envKey),
			"uid", uid, "field", envKey)
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port), nil
}

// readOfficialEnvPort 在应用的 compose .env 里取端口键的值( Manager
// 自己的盘面;KEY=VALUE 行,# 注释)。文件缺席/键缺席 = (0, false, nil)
// (调用方裁决是「未安装」还是「异族」);读失败/值非法 = typed 拒绝
// (装配事实缺损,不猜默认端口——compose 声明不兜底默认值是安装域的既定
// 裁决)。
func readOfficialEnvPort(composeRoot, uid, key string) (int, bool, error) {
	raw, ok, err := officialComposeEnv(composeRoot, uid)
	if err != nil || !ok {
		return 0, false, err
	}
	value, ok := officialEnvValue(raw, key)
	if !ok {
		return 0, false, nil
	}
	port, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || port < 1 || port > 65535 {
		return 0, false, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nas-manager: official app compose env %s is not a port number", key),
			"uid", uid, "field", key, "value", value)
	}
	return port, true, nil
}

// officialEnvValue 是 .env 字节的只读查找(去引号与首尾空白;与 contentcore
// media_wiring.go 的 envValue 同形——Manager 侧自持盘面的读法,两侧各自
// 实现,不跨进程共享代码)。
func officialEnvValue(raw []byte, key string) (string, bool) {
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		return v, true
	}
	return "", false
}

// mintImmichDBPassword 铸造 Immich 数据库口令(immich.go 的调用方契约:
// 高熵随机值由调用方生成并按其生命周期封存,域只准入形状)。hex 词形
// (A-Za-z0-9)满足 immich.ValidateDBPassword 的文法与字节底数。
func mintImmichDBPassword() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", errs.E(errs.CodeInternal, fmt.Sprintf("nas-manager: mint immich db password: %v", err))
	}
	return hex.EncodeToString(raw), nil
}

/* --- 挂载声明台账预检(naslo-yfmxe) ------------------------------------ */

// officialMountDeclaration 是一条挂载声明的规整形:jellyfin mediaMounts
// (sharedFolderId+hostPath)与 immich external(folderId+hostDir)同构
// ——folder 稳定 ID + 声明的宿主路径。
type officialMountDeclaration struct {
	folderID string
	hostPath string
}

func mediaMountDeclarations(views []api.OfficialMediaMountView) []officialMountDeclaration {
	out := make([]officialMountDeclaration, 0, len(views))
	for _, v := range views {
		out = append(out, officialMountDeclaration{folderID: v.SharedFolderID, hostPath: v.HostPath})
	}
	return out
}

func externalLibraryDeclarations(views []api.OfficialExternalLibraryView) []officialMountDeclaration {
	out := make([]officialMountDeclaration, 0, len(views))
	for _, v := range views {
		out = append(out, officialMountDeclaration{folderID: v.FolderID, hostPath: v.HostDir})
	}
	return out
}

// verifyMountDeclarations 是安装/升级的挂载声明台账预检(naslo-yfmxe):
// 『Shared Folder 稳定 ID 引用真实目录』(architecture.md §2/§3.1)——每条
// 声明经 Core 窄面(GetFolder)按 folderID 解析登记 host path,与声明的
// hostPath 逐一比对;不相等 = typed SCHEMA_INVALID(folderID 从此不是装饰
// 性字段,任意既有宿主目录不能再借错位声明进媒体容器)。行缺席 = Core 的
// typed NOT_FOUND 逐字上抛;台账不可达 = GetFolder 的 typed SERVER_BUSY
// ——证据通道失效不是「无声明可核」,fail-closed(纪律 5;assembly
// RootFoldersSurface 的跨库台账预检同款先例)。零副作用:预检在
// Install*/Upgrade* 域动词之前,拒绝时零 compose 落盘(声明放置在域动词
// 的盘面步骤内)。
func (s officialLifecycleSurface) verifyMountDeclarations(ctx context.Context, field string, decls []officialMountDeclaration) error {
	if len(decls) == 0 {
		return nil
	}
	// folder 视图的 path 是空间相对路径(CoreFolder.Path);宿主路径 =
	// 目录资源的宿主路径 ⊕ folder 相对路径——renderInputSMB 解析 Core
	// folder 事实的同一词(sharingwiring_smb.go filepath.Join(root,
	// f.Path)),不重复发明第二套解析。
	roots, err := s.core.ListRoots(ctx)
	if err != nil {
		return err // 通道 typed 词逐字上抛:证据失效不是「无声明可核」
	}
	rootHost := make(map[string]string, len(roots))
	for _, r := range roots {
		rootHost[r.UID] = r.Path
	}
	for i, d := range decls {
		if d.folderID == "" || d.hostPath == "" {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("apps: %s[%d] must declare both the shared folder id and its host path", field, i),
				"field", field, "index", strconv.Itoa(i))
		}
		folder, err := s.core.GetFolder(ctx, d.folderID)
		if err != nil {
			return err
		}
		host, ok := rootHost[folder.RootUID]
		if !ok {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("apps: %s[%d] references folder %q whose space root %s carries no host path in the core ledger", field, i, d.folderID, folder.RootUID),
				"field", field, "index", strconv.Itoa(i), "folderId", d.folderID, "rootUid", folder.RootUID)
		}
		registered := filepath.Join(host, folder.Path)
		if registered != d.hostPath {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("apps: %s[%d] declares folder %q at host path %q but the core ledger registers it at %q; a mismatched host directory cannot enter a media container",
					field, i, d.folderID, d.hostPath, registered),
				"field", field, "index", strconv.Itoa(i),
				"folderId", d.folderID, "declaredPath", d.hostPath, "registeredPath", registered)
		}
	}
	return nil
}

/* --- 投影 -------------------------------------------------------------- */

// jellyfinMediaMounts / immichExternalLibraries 把 api 面的挂载声明逐字段
// 投进域动词的 spec 类型(api 不 import 业务领域,archtest (b)/(e);映射在
// 装配侧,两侧类型一一对应)。
func jellyfinMediaMounts(views []api.OfficialMediaMountView) []jellyfin.MediaMount {
	if len(views) == 0 {
		return nil
	}
	out := make([]jellyfin.MediaMount, 0, len(views))
	for _, v := range views {
		out = append(out, jellyfin.MediaMount{SharedFolderID: v.SharedFolderID, HostPath: v.HostPath})
	}
	return out
}

func immichExternalLibraries(views []api.OfficialExternalLibraryView) []immich.ExternalLibrary {
	if len(views) == 0 {
		return nil
	}
	out := make([]immich.ExternalLibrary, 0, len(views))
	for _, v := range views {
		out = append(out, immich.ExternalLibrary{FolderID: v.FolderID, HostDir: v.HostDir})
	}
	return out
}

// projectOfficialInstance 把 Core 通道的登记应答投进 api 投影(逐字段)。
func projectOfficialInstance(inst CoreIntegrationInstance) api.OfficialInstanceView {
	return api.OfficialInstanceView{
		AppInstanceUID:    inst.AppInstanceUID,
		BaseURL:           inst.BaseURL,
		BackendVersion:    inst.BackendVersion,
		SupportedContract: inst.SupportedContract,
	}
}

// projectUpgradeJournal 把结算后的升级 journal 行投进 api 投影(naslo-1m6iy
// 回退应答;逐字段,evidence/资格词原样——事实链不折叠)。
func projectUpgradeJournal(j apps.UpgradeJournal) api.OfficialRecoveryView {
	return api.OfficialRecoveryView{
		JournalID:           j.ID,
		Phase:               string(j.Phase),
		SettledOutcome:      string(j.SettledOutcome),
		RecoveryEligibility: string(j.RecoveryEligibility),
		FromGeneration:      j.FromGeneration,
		ToGeneration:        j.ToGeneration,
		Evidence:            j.Evidence,
		UpdatedAt:           jsonx.FormatTime(j.UpdatedAt),
	}
}

// 编译期钉:officialLifecycleSurface 结构性满足 api.OfficialAppsSurface。
var _ api.OfficialAppsSurface = officialLifecycleSurface{}
