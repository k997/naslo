package api

// officialapps.go — 官方集成(Jellyfin/Immich)的安装管理面(naslo-27se,
// GAP-01):专用 admin 路由 POST /api/v1/apps/official/{kind}/install。
//
// 【裁决(naslo-27se NOTES,不重新裁决)】为什么不是 catalog 面:catalog
// 安装的产物恒为 Generic(jellyfin.go:31-35 OriginSystem 种子处置逐字),
// Official 从不经该路径——官方集成走本专用路由。为什么编排在 Manager:
// §7 Manager 拥有托管部署(apps 台账 + Runtime),安装编排是 Install*
// (域动词)→ Start*(域动词,容器起来)→ 经 Core 服务令牌窄面
// (/api/v1/service/integrations/{kind}/initialize)登记实例行。实例行归
// Core 库(全部读者在 Core),apps 行归 Manager 库,两库不互写
// (architecture.md:22)。本面是这条编排的 HTTP 入口:会话门 → admin
// 角色门 → 请求形状门(次序即语义,catalog.go/apps.go 同款),其余全部
// 在 Manager 侧装配的 OfficialAppsSurface(face_officialapps.go)。
//
// 请求 {"name":"...","hostPort":8096}(端口 1..65535,形状门在本面;
// 名的非空/预算由域动词逐字裁决)。应答 201:
// {"app":{...AppView...},"instance":{"appInstanceUid":...,
// "baseUrl":...,"backendVersion":...,"supportedContract":...}}。
//
// naslo-z7qd(生命周期面):域动词 Start*/Stop*/Upgrade*/Uninstall* 与
// DeleteData 在安装面落地时已实现,但没有 HTTP 面——通用
// /api/v1/apps/{uid}/* 族由域 typed 拒绝(loadActiveApp 对 Official 恒
// NOT_IMPLEMENTED,§7"官方集成归其专用集成代码")。本面补专用 admin 路由:
//
//	POST   /api/v1/apps/official/{uid}/start
//	POST   /api/v1/apps/official/{uid}/stop
//	POST   /api/v1/apps/official/{uid}/upgrade   (If-Match + 重声明体)
//	DELETE /api/v1/apps/official/{uid}           (If-Match;保留数据)
//	POST   /api/v1/apps/official/{uid}/data/delete (If-Match + 确认布尔)
//
// naslo-1m6iy(操作员回退入口):parked 升级 journal 的显式结算动词——
//
//	POST /api/v1/apps/official/{uid}/recovery/rollback (确认布尔,无 If-Match)
//
// 同步 admin 动词 + 显式确认布尔(DeleteData 同纪律);无 If-Match 是因为
// 回退零 apps 行 CAS 移动(journal 行是唯一被结算的记录,其并发由域的
// 两段式结算守卫)。域侧只服务 recovery_eligibility=pre-start-rollback 的
// parked journal(纯声明还原、数据未动);资格不符 typed 409 逐字携带当前
// 资格词,manual-recovery-required 永不开放自动回退(不 downgrade 数据)。
// 面形态裁决(Operation vs 同步动词)见域动词文件头(rollbackofficial.go)。
//
// naslo-sqfed(运行时观察读面):被托管容器/服务的实际运行状态——
//
//	GET /api/v1/apps/official/{uid}/runtime (无 If-Match、无副作用)
//
// 读门按 §7 分类:『应用详情、基本状态』登录会话可读,不套 admin 写门
// (apps.go 的 GET runtime/compose/drift 同门先例)。域动词
// ObserveImmich/ObserveJellyfin(verbPs)实现完整但此前无 HTTP 面——本路由
// 是 Manager 侧观察轴的唯一入口;与 Core 侧上游连接/内容服务健康观察
// (officialconnect/integrations 面)是两轴观察,不合并(2026-11-19 裁决)。
// ps 读回是引擎读回的观察事实:三值如实——确定失败与不可证降级都是 typed
// 逐字上抛,本面不翻译、不折算、绝不重驱;观察不是管理写动作,不落审计
// 也不落库(运行状态不落库,§7 基本状态靠观察呈现)。
//
// 路径里没有 {kind}:哪个集成拥有该应用由 Manager 侧按 compose env 的端口
// 键鉴别(installOrResume 的同源事实,face_officialapps.go),不在 wire 上
// 发明第二个鉴别列。卸载的两段次序(先 deregister Core 实例行、再卸载
// apps 行)在 Manager 编排面裁决,本面只见最终应答或 typed 失败。
//
// v1 范围(诚实缺席,不进本面):MediaMounts/External libraries 是可选声明
// (naslo-l52m ①的 picker UI 传它们,不传 = v1 缺省);Jellyfin 容器身份取
// Manager 进程 uid:gid、Immich DBPassword 由传输层 crypto/rand 铸造——两者
// 都在 Manager 装配的 OfficialAppsSurface 内,不在 wire 上(升级时
// DBPassword 由 Manager 读回现有 .env 重声明,见 face_officialapps.go)。
//
// 依赖方向(bundle.go/catalog.go 同款,archtest 规则 (b)/(e)):api 不
// import 业务领域;编排事实经本文件的消费者侧小接口 OfficialAppsSurface
// 进入,视图是本文件的投影类型(装配适配器从 managercore 投影;typed
// 拒绝逐字透传)。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// MaxOfficialInstallBodyBytes 是安装请求体的预算(name/端口 + 媒体挂载 /
// External 声明集)。
const MaxOfficialInstallBodyBytes = 64 << 10

// MaxOfficialUpgradeBodyBytes 是升级请求体的预算(端口 + 重声明的挂载集
// + 跨版本确认布尔;与安装同族同量级)。
const MaxOfficialUpgradeBodyBytes = 64 << 10

// OfficialMediaMountView 是一张 §5.5 媒体挂载声明的投影:一个 Naslo
// Shared Folder 的宿主原目录只读进容器。容器内路径由策展包按稳定 ID 纯
// 派生(jellyfin.MediaTarget)——wire 上只送宿主侧事实,客户端不能指定
// 挂载点(那会让容器内路径变成请求方事实,§5.5"稳定、受控的挂载路径"
// 的纪律就此失效)。
type OfficialMediaMountView struct {
	SharedFolderID string `json:"sharedFolderId"`
	HostPath       string `json:"hostPath"`
}

// OfficialExternalLibraryView 是一张 §6.2.2 External Library 声明的投影
// (与 immich.ExternalLibrary 逐字段对应;容器内路径由
// immich.ExternalTarget 按 ID 派生,同理不上 wire)。
type OfficialExternalLibraryView struct {
	FolderID string `json:"folderId"`
	HostDir  string `json:"hostDir"`
}

// OfficialInstallRequest 是官方集成安装的请求投影(name + 宿主发布
// 端口 + 可选的媒体挂载/External libraries 声明;空集 = v1 缺省)。
// MediaMounts 归 jellyfin 腿、External 归 immich 腿:每条腿的请求体
// 只收自己的字段(异族字段是未知字段,严格解码 422),Manager 侧另有一道
// 同向拒绝——投影携带两个可选集是形状,不是许可跨腿填写。
type OfficialInstallRequest struct {
	Name        string
	HostPort    int
	MediaMounts []OfficialMediaMountView
	External    []OfficialExternalLibraryView
}

// OfficialUpgradeRequest 是官方集成升级的请求投影:用户事实的重新声明
// (宿主端口 + 挂载集 + 跨版本升级的独立确认)。容器身份(jellyfin)与
// 数据库口令(immich)不是请求方事实——两者由 Manager 侧持有(进程身份 /
// 读回现有 .env),不在 wire 上。
type OfficialUpgradeRequest struct {
	HostPort                  int
	MediaMounts               []OfficialMediaMountView
	External                  []OfficialExternalLibraryView
	AcceptNoRollbackGuarantee bool
}

// OfficialUpgradeView 是升级编排的应答:记录(apps 行,基线随 CAS 前进)
// + 收敛腿的观察回执(引擎读回;三值如实)。
type OfficialUpgradeView struct {
	App     AppView        `json:"app"`
	Runtime AppRuntimeView `json:"runtime"`
}

// OfficialRecoveryView 是回退结算后的升级 journal 行投影(naslo-1m6iy):
// 升级整体 failed(settledOutcome)是「被回退的那个升级」的事实,不是本
// 动词的失败——动词成功即 200 + 本视图。recoveryEligibility 结算后恒为
// none(回退已观察);evidence 携带 rollback observed 与备份目录指针,
// 是操作员离线核查的事实链。
type OfficialRecoveryView struct {
	JournalID           string `json:"journalId"`
	Phase               string `json:"phase"`
	SettledOutcome      string `json:"settledOutcome"`
	RecoveryEligibility string `json:"recoveryEligibility"`
	FromGeneration      string `json:"fromGeneration"`
	ToGeneration        string `json:"toGeneration"`
	Evidence            string `json:"evidence"`
	UpdatedAt           string `json:"updatedAt"`
}

// OfficialInstanceView 是登记实例的投影(Manager 经 Core 窄面登记后的
// 实例行事实;字段与 Core 侧 serviceIntegrationInstanceView 一一对应)。
type OfficialInstanceView struct {
	AppInstanceUID    string `json:"appInstanceUid"`
	BaseURL           string `json:"baseUrl"`
	BackendVersion    string `json:"backendVersion"`
	SupportedContract string `json:"supportedContract"`
}

// OfficialInstallResponse 是安装编排的应答:产品记录(apps 行,Manager
// 库)+ 登记实例(实例行,Core 库)。
type OfficialInstallResponse struct {
	App      AppView              `json:"app"`
	Instance OfficialInstanceView `json:"instance"`
}

// OfficialAppsSurface 是官方集成管理面的消费者侧小接口(装配从 managercore
// 的 officialLifecycleSurface 投影;typed 拒绝逐字透传)。编排全链
// (resume-by-name → Install* → Start* → 登记;以及 naslo-z7qd 的生命周期
// 族:启停、升级、卸载时先 deregister 再卸载)在 Manager 侧,本面只见最终
// 应答或 typed 失败。三值回执的 Err 由 Manager 侧如实上抛——本面不翻译、
// 不折算、绝不重驱一个确定失败。
type OfficialAppsSurface interface {
	InstallJellyfin(ctx context.Context, actorID string, req OfficialInstallRequest) (OfficialInstallResponse, error)
	InstallImmich(ctx context.Context, actorID string, req OfficialInstallRequest) (OfficialInstallResponse, error)
	// Start/Stop 是官方集成的启停(域动词 Start*/Stop*;回执是引擎读回)。
	Start(ctx context.Context, actorID, uid string) (AppRuntimeView, error)
	Stop(ctx context.Context, actorID, uid string) (AppRuntimeView, error)
	// Upgrade 是用户事实的重声明(端口/挂载集 + 跨版本确认);expectedVersion
	// 由调用方读到的 entityVersion 经 If-Match 带入。
	Upgrade(ctx context.Context, actorID, uid string, expectedVersion int64, req OfficialUpgradeRequest) (OfficialUpgradeView, error)
	// Uninstall 停止管理(§7 默认保留数据);Manager 侧先 deregister Core
	// 实例行再卸载 apps 行(文件头次序裁决)。
	Uninstall(ctx context.Context, actorID, uid string, expectedVersion int64) (AppView, error)
	// DeleteData 销毁已卸载应用的自有数据(§7 单独确认;域动词对 Official
	// 行原样适用,confirmDataLoss 是显式确认布尔)。
	DeleteData(ctx context.Context, actorID, uid string, expectedVersion int64, confirmDataLoss bool) (AppView, error)
	// RecoveryRollback 是操作员显式回退(naslo-1m6iy):结算一个 parked
	// 升级 journal(仅 pre-start-rollback 资格;资格不符 typed 409 逐字
	// 带当前资格词)。confirmRollback 是显式确认布尔(false/缺席由域层
	// typed 428);journal 并发由域的结算两段式守卫,无 If-Match。
	RecoveryRollback(ctx context.Context, actorID, uid string, confirmRollback bool) (OfficialRecoveryView, error)
	// ObserveRuntime 是官方集成的只读观察(naslo-sqfed):域动词
	// ObserveImmich/ObserveJellyfin(verbPs)的引擎读回——被托管容器/服务
	// 的实际运行状态,与 Core 侧上游健康观察两轴不合并。三值如实:成功
	// 应答是 Known 收据的投影;确定失败与不可证降级都是 typed 逐字上抛
	// (本面不翻译、不折算、绝不重驱)。
	ObserveRuntime(ctx context.Context, uid string) (AppRuntimeView, error)
}

// OfficialAppsAuthorizer 是官方安装管理写面的授权门(t80:仅 NAS Admin;
// 与 apps/catalog 的管理门同宽)。
type OfficialAppsAuthorizer func(principal SessionPrincipal) error

// OfficialAppsDeps 是装配注入面。三项全部必填——缺会话门、编排面或管
// 理角色门的官方安装面不允许存在(fail-open 禁止,原则 7)。
type OfficialAppsDeps struct {
	Surface   OfficialAppsSurface
	Sessions  SessionResolver
	Authorize OfficialAppsAuthorizer
	Now       func() time.Time // nil → time.Now
}

// OfficialAppsService 服务 /api/v1/apps/official/{kind}/install。
type OfficialAppsService struct {
	surface   OfficialAppsSurface
	sessions  SessionResolver
	authorize OfficialAppsAuthorizer
	now       func() time.Time
}

// NewOfficialAppsService 接线官方安装面。
func NewOfficialAppsService(deps OfficialAppsDeps) (*OfficialAppsService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: official apps requires an install surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: official apps requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: official apps requires an admin authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &OfficialAppsService{surface: deps.Surface, sessions: deps.Sessions,
		authorize: deps.Authorize, now: now}, nil
}

// Handler 构建本面路由(方法+路径模式让未注册方法一律 405)。挂载由
// 装配以比 /api/v1/apps/ 更长的 pattern 完成(Go mux 最长匹配胜出)。
// {kind}/install 是字面量段,{uid}/… 是通配段:Go mux 的字面量段优先,
// 安装路由不被生命周期通配抢走。
func (s *OfficialAppsService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "apps")
	mux.Handle("POST /api/v1/apps/official/jellyfin/install", g.admin(principalAdmin(s.authorize), s.handleInstallJellyfin))
	mux.Handle("POST /api/v1/apps/official/immich/install", g.admin(principalAdmin(s.authorize), s.handleInstallImmich))
	mux.Handle("POST /api/v1/apps/official/{uid}/start", g.admin(principalAdmin(s.authorize), s.handleStart))
	mux.Handle("POST /api/v1/apps/official/{uid}/stop", g.admin(principalAdmin(s.authorize), s.handleStop))
	mux.Handle("POST /api/v1/apps/official/{uid}/upgrade", g.admin(principalAdmin(s.authorize), s.handleUpgrade))
	mux.Handle("DELETE /api/v1/apps/official/{uid}", g.admin(principalAdmin(s.authorize), s.handleUninstall))
	mux.Handle("POST /api/v1/apps/official/{uid}/data/delete", g.admin(principalAdmin(s.authorize), s.handleDeleteData))
	mux.Handle("POST /api/v1/apps/official/{uid}/recovery/rollback", g.admin(principalAdmin(s.authorize), s.handleRecoveryRollback))
	// naslo-sqfed(运行时观察读面):§7『应用详情、基本状态』的会话读面,
	// 不套 admin 写门(apps.go GET runtime 同门先例)。
	mux.Handle("GET /api/v1/apps/official/{uid}/runtime", g.session(s.handleObserveRuntime))
	return mux
}

// officialJellyfinInstallBody / officialImmichInstallBody 是两条腿各自
// 的请求体:严格解码把异族字段判为未知字段(422)——immich 腿收不到
// mediaMounts,jellyfin 腿收不到 external,声明不会静默跨腿。
type officialJellyfinInstallBody struct {
	Name        string                   `json:"name"`
	HostPort    int                      `json:"hostPort"`
	MediaMounts []officialMediaMountBody `json:"mediaMounts"`
}

type officialImmichInstallBody struct {
	Name     string                 `json:"name"`
	HostPort int                    `json:"hostPort"`
	External []officialExternalBody `json:"external"`
}

// officialMediaMountBody / officialExternalBody 是挂载声明的 wire 形状:
// 只承载宿主侧事实(稳定 ID + 宿主路径),容器内路径由策展包按 ID 派生,
// 客户端无从指定。
type officialMediaMountBody struct {
	SharedFolderID string `json:"sharedFolderId"`
	HostPath       string `json:"hostPath"`
}

type officialExternalBody struct {
	FolderID string `json:"folderId"`
	HostDir  string `json:"hostDir"`
}

// officialUpgradeBody 是升级的重声明体(两条腿共用形状:各自的挂载集是
// 可选字段,异族字段同样按未知字段拒绝)。
type officialUpgradeBody struct {
	HostPort                  int                      `json:"hostPort"`
	MediaMounts               []officialMediaMountBody `json:"mediaMounts"`
	External                  []officialExternalBody   `json:"external"`
	AcceptNoRollbackGuarantee bool                     `json:"acceptNoRollbackGuarantee"`
}

// officialDeleteDataBody 是销毁数据的确认体(与 apps.go 的
// appsDeleteDataRequest 同词同形:显式确认布尔,false/缺席由域层逐字裁决)。
type officialDeleteDataBody struct {
	ConfirmDataLoss bool `json:"confirmDataLoss"`
}

// officialRollbackBody 是回退的确认体(DeleteData 同纪律:显式确认布尔,
// false/缺席由域层 typed 428 逐字裁决——放弃本次升级尝试并还原已证备份
// 声明的独立确认)。
type officialRollbackBody struct {
	ConfirmRollback bool `json:"confirmRollback"`
}

// handleInstallJellyfin / handleInstallImmich:顺序即语义(会话门 →
// 角色门在路由注册期钉死)→ 请求体严格解码 → 端口形状门(域词汇逐字)
// → 编排面(typed 拒绝逐字透传)→ 201 投影。
func (s *OfficialAppsService) handleInstallJellyfin(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var body officialJellyfinInstallBody
	if !decodeJSON(w, r, "apps", &body, MaxOfficialInstallBodyBytes) {
		return
	}
	if body.HostPort < 1 || body.HostPort > 65535 {
		writeError(w, "apps", errs.E(errs.CodeSchemaInvalid, "host port must be 1..65535", "field", "hostPort"))
		return
	}
	res, err := s.surface.InstallJellyfin(r.Context(), principal.UID, OfficialInstallRequest{
		Name: body.Name, HostPort: body.HostPort, MediaMounts: mediaMountsOf(body.MediaMounts),
	})
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *OfficialAppsService) handleInstallImmich(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var body officialImmichInstallBody
	if !decodeJSON(w, r, "apps", &body, MaxOfficialInstallBodyBytes) {
		return
	}
	if body.HostPort < 1 || body.HostPort > 65535 {
		writeError(w, "apps", errs.E(errs.CodeSchemaInvalid, "host port must be 1..65535", "field", "hostPort"))
		return
	}
	res, err := s.surface.InstallImmich(r.Context(), principal.UID, OfficialInstallRequest{
		Name: body.Name, HostPort: body.HostPort, External: externalOf(body.External),
	})
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// handleStart / handleStop:官方集成的启停(§7 生命周期归专用集成代码)。
// 回执是引擎读回的观察,三值如实——Err 已由 Manager 侧逐字上抛。
func (s *OfficialAppsService) handleStart(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.Start(r.Context(), principal.UID, r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *OfficialAppsService) handleStop(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.Stop(r.Context(), principal.UID, r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleUpgrade:用户事实的重新声明。If-Match 携带调用方读到的
// entityVersion 作确认锚(缺席/非整数 428;锚漂移由域的 VERSION_CONFLICT
// 逐字透传——重读重决定,不盲重试),端口形状门与安装同向。
func (s *OfficialAppsService) handleUpgrade(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	expected, ok := ifMatchEntityVersion(w, r, "apps")
	if !ok {
		return
	}
	var body officialUpgradeBody
	if !decodeJSON(w, r, "apps", &body, MaxOfficialUpgradeBodyBytes) {
		return
	}
	if body.HostPort < 1 || body.HostPort > 65535 {
		writeError(w, "apps", errs.E(errs.CodeSchemaInvalid, "host port must be 1..65535", "field", "hostPort"))
		return
	}
	view, err := s.surface.Upgrade(r.Context(), principal.UID, r.PathValue("uid"), expected,
		OfficialUpgradeRequest{
			HostPort:                  body.HostPort,
			MediaMounts:               mediaMountsOf(body.MediaMounts),
			External:                  externalOf(body.External),
			AcceptNoRollbackGuarantee: body.AcceptNoRollbackGuarantee,
		})
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleUninstall:停止管理(§7 默认保留数据)。If-Match 是调用方读到的
// entityVersion;Manager 侧先 deregister Core 实例行再卸载 apps 行。
func (s *OfficialAppsService) handleUninstall(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	expected, ok := ifMatchEntityVersion(w, r, "apps")
	if !ok {
		return
	}
	app, err := s.surface.Uninstall(r.Context(), principal.UID, r.PathValue("uid"), expected)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

// handleDeleteData:销毁已卸载应用的自有数据(§7 单独确认)。If-Match +
// 显式确认布尔都必给;域层对 false/重复销毁/在册应用各自 typed 拒绝,本面
// 只做形状门与逐字转发(apps.go handleDeleteData 同款)。
func (s *OfficialAppsService) handleDeleteData(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	expected, ok := ifMatchEntityVersion(w, r, "apps")
	if !ok {
		return
	}
	var body officialDeleteDataBody
	if !decodeJSON(w, r, "apps", &body, MaxAppsDataDeleteBodyBytes) {
		return
	}
	app, err := s.surface.DeleteData(r.Context(), principal.UID, r.PathValue("uid"), expected, body.ConfirmDataLoss)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

// handleRecoveryRollback:操作员显式回退(naslo-1m6iy)。确认布尔逐字转发
// (false/缺席的 typed 428 由域层裁决);资格词门、journal 并发与结算全在
// 域,本面逐字透传。200 应答是结算后的 journal 行视图——settledOutcome=
// failed 是被回退升级的事实,不是本动词的失败。
func (s *OfficialAppsService) handleRecoveryRollback(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var body officialRollbackBody
	if !decodeJSON(w, r, "apps", &body, MaxOfficialUpgradeBodyBytes) {
		return
	}
	view, err := s.surface.RecoveryRollback(r.Context(), principal.UID, r.PathValue("uid"), body.ConfirmRollback)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleObserveRuntime 是官方集成的只读观察(naslo-sqfed):GET,无
// If-Match、无副作用——ps 读回是观测,不是记录;观察不是管理写动作,
// principal 不进编排面(零审计落笔,域动词 verbPs 自身无 action)。域
// typed 拒绝(鉴别 NOT_FOUND/未安装/已卸载/引擎不可证)逐字透传。
func (s *OfficialAppsService) handleObserveRuntime(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.surface.ObserveRuntime(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// mediaMountsOf / externalOf 把 wire 声明逐字段投进面投影(空集 = 无声明,
// 不是省略的事实)。
func mediaMountsOf(body []officialMediaMountBody) []OfficialMediaMountView {
	if len(body) == 0 {
		return nil
	}
	out := make([]OfficialMediaMountView, 0, len(body))
	for _, m := range body {
		out = append(out, OfficialMediaMountView{SharedFolderID: m.SharedFolderID, HostPath: m.HostPath})
	}
	return out
}

func externalOf(body []officialExternalBody) []OfficialExternalLibraryView {
	if len(body) == 0 {
		return nil
	}
	out := make([]OfficialExternalLibraryView, 0, len(body))
	for _, e := range body {
		out = append(out, OfficialExternalLibraryView{FolderID: e.FolderID, HostDir: e.HostDir})
	}
	return out
}
