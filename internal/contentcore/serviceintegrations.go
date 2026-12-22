package contentcore

// serviceintegrations.go — 官方集成安装的 Core 侧登记窄面(naslo-27se,
// GAP-01):Manager 的专用 admin 路由 POST /api/v1/apps/official/{kind}/
// install 编排到「启动容器」之后,经本面完成实例登记(InitializeInstance
// 写实例行进 Core 的 naslo 库)。
//
// 【归属裁决(naslo-27se NOTES,不重新裁决)】实例行(jellyfin_instances/
// immich_instances)归 Core 库不变:全部读者在 Core(capabilities 探针、
// media/photos 运行时、appsource 备份投影),唯一写者 InitializeInstance
// 的 Service 在 contentd 装配;apps 行归 Manager 库(§7 部署职责)。两库
// 不互写(architecture.md:22)。安装编排(Install*/Start* 域动词)在
// Manager:本面只承载「登记」这一跳,不做安装、不做启动。
//
// 端点(服务令牌门内,serviceface.go 的通用边缘;与 sharing/alerts 等协
// 调子树同族同门):
//
//	POST /api/v1/service/integrations/jellyfin/initialize
//	POST /api/v1/service/integrations/immich/initialize
//	请求体 {"appInstanceUid":"app-…","baseUrl":"http://127.0.0.1:8096"}
//	应答   {"instance":{"appInstanceUid":…,"baseUrl":…,
//	          "backendVersion":…,"supportedContract":…}}
//
//	POST /api/v1/service/integrations/jellyfin/deregister   (naslo-z7qd)
//	POST /api/v1/service/integrations/immich/deregister
//	请求体 {"appInstanceUid":"app-…"}
//	应答   {"instance":{"appInstanceUid":…}}
//
// deregister 是 initialize 的逆动词:官方应用被卸载时 Manager 先经本面停
// 止对外声明该实例(摘实例行 + 销毁它铸出的密封凭据信封),再卸载 apps
// 行——次序裁决在 Manager 编排面(face_officialapps.go 文件头)。只拆容器
// 不摘行的形态不存在:能力探针仍报"已登记",Media/Photos 面会继续朝一个
// 已拆除的容器寻址。行缺席 = 集成服务的 typed NOT_FOUND 逐字透传
// (Manager 侧按目标态已达成收敛,重进不死局)。
//
// baseUrl 为什么必须由 Manager 给(根因):Manager 安装的官方应用其
// compose env 在 Manager 数据目录(生产 /var/lib/naslo-manager),Core
// 的 BaseURL 解析器读 Core DataDir/apps-compose 看不见——现行装配即便
// 有人调 Install* 也端到端不通。本面把 Manager 侧的发布端口带进
// InitializeInstance,实例行登记该基址(v079 base_url 列),后续控制面/
// 数据面寻址以实例行为准。
//
// 面内纪律:
//   - 授权语义 = 服务令牌对端进程(8rsl 同款裁决):调用方是持有部署秘
//     密的 Manager 进程;终端用户的 admin 角色已由 Manager 侧门逐请求
//     核验,Core 不重复裁决;
//   - baseUrl 形状准入与 ManagerProxyFromFlags 同族同纪律:绝对
//     http(s) + 回环主机(官方应用只发布在回环,非回环基址是配置事实
//     与部署裁决矛盾,typed 拒绝,不静默漂移成对外隧道);
//   - 就绪轮询:Start* 只证明引擎把项目拉起来了,官方应用数据面有自己
//     的启动窗(Jellyfin 的 loading 体词、Immich 的数据库迁移窗口)。
//     30s 预算内 500ms 一次地问候健康端点,超时 typed SERVER_BUSY
//     (上游暂不可用,稍后再试——与「结果不明勿重发」的 UNCERTAIN 语义
//     相反);契约词不符不在本面预判,由 InitializeInstance 的版本探针
//     以 typed 拒绝收口;
//   - 已登记(行存在)= InitializeInstance 的 typed ALREADY_EXISTS 逐字
//     透传(崩溃在 install 与 register 之间的重试不会制造第二份登记);
//   - fail-closed:证据不可读 ≠ 实例未登记(读错误 typed 上抛),集成服务
//     未装配的组装形态 typed 拒绝,不静默降级。

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	immichcurated "naslo/integrations/immich"
	jellyfincurated "naslo/integrations/jellyfin"
	"naslo/internal/errs"
	immichint "naslo/internal/integrations/immich"
	jellyfinint "naslo/internal/integrations/jellyfin"
)

// 就绪轮询预算:Start* 之后官方应用数据面的启动窗(实机观测:Jellyfin
// 首启秒级、Immich 四服务栈含数据库迁移可达分钟级——30s 是本面的有界
// 等待,更久由调用方(Manager 安装路由)决定是否重试;重试是显式动作,
// 不是本面的自动循环)。
const (
	// serviceIntegrationReadyInterval 是轮询间隔(启动窗内的问候节律)。
	serviceIntegrationReadyInterval = 500 * time.Millisecond
	// serviceIntegrationProbeTimeout 是单次健康问询的预算(短促问询,
	// 不等长超时;与 curated health.go 的缺省同量级)。
	serviceIntegrationProbeTimeout = 5 * time.Second
)

// serviceIntegrationReadyBudget 是就绪轮询的总预算。var 是测试缝(缩窗
// 钉 SERVER_BUSY 收口,不真等 30s;生产值即此常量)。
var serviceIntegrationReadyBudget = 30 * time.Second

// swapIntegrationReadyBudgetForTest 临时改写就绪预算,返回恢复函数
// (managerproxy.go 的 managerProbeTTL 同款测试缝纪律)。
func swapIntegrationReadyBudgetForTest(d time.Duration) func() {
	prev := serviceIntegrationReadyBudget
	serviceIntegrationReadyBudget = d
	return func() { serviceIntegrationReadyBudget = prev }
}

// newServiceIntegrationsOverlay 把官方集成登记子树叠在既有服务协调面
// 上(servicefolders.go/servicealerts.go 同款包装器形状:最长前缀胜出,
// 其余 /api/v1/service/* 原样委托内层,行为零变化)。入参是两个集成服务
// 的 InitializeInstance 动词(消费者侧小接口;装配传真身,测试传 fake)。
// 方法分派在面内(未注册方法 405,读腿的存在不给写动词开门)。
func newServiceIntegrationsOverlay(jf jellyfinIntegrationFace, im immichIntegrationFace, inner http.Handler) http.Handler {
	mux := http.NewServeMux()
	face := newServiceIntegrationsFace(jf, im)
	mux.Handle("/api/v1/service/integrations/jellyfin/initialize", face)
	mux.Handle("/api/v1/service/integrations/immich/initialize", face)
	mux.Handle("/api/v1/service/integrations/jellyfin/deregister", face)
	mux.Handle("/api/v1/service/integrations/immich/deregister", face)
	mux.Handle("/", inner)
	return mux
}

// newServiceIntegrationsFace 构造登记/注销面(method+path 精确分派)。
func newServiceIntegrationsFace(jf jellyfinIntegrationFace, im immichIntegrationFace) http.Handler {
	mux := http.NewServeMux()
	face := &serviceIntegrationsFace{jellyfin: jf, immich: im}
	mux.HandleFunc("POST /api/v1/service/integrations/jellyfin/initialize", face.initializeJellyfin)
	mux.HandleFunc("POST /api/v1/service/integrations/immich/initialize", face.initializeImmich)
	mux.HandleFunc("POST /api/v1/service/integrations/jellyfin/deregister", face.deregisterJellyfin)
	mux.HandleFunc("POST /api/v1/service/integrations/immich/deregister", face.deregisterImmich)
	return mux
}

// jellyfinIntegrationFace / immichIntegrationFace 是登记窄面的消费者侧
// 组合接口:两个集成服务的 InitializeInstance(登记)与 DeregisterInstance
// (逆动词,naslo-z7qd)满足它。生产由 *jellyfinint.Service /
// *immichint.Service 满足;测试以 fake 注入(面不依赖具体装配形状)。
type jellyfinIntegrationFace interface {
	InitializeInstance(ctx context.Context, appInstanceUID, baseURL string) (jellyfinint.InstanceState, error)
	DeregisterInstance(ctx context.Context, appInstanceUID string) error
}

type immichIntegrationFace interface {
	InitializeInstance(ctx context.Context, appInstanceUID, baseURL string) (immichint.InstanceState, error)
	DeregisterInstance(ctx context.Context, appInstanceUID string) error
}

// jellyfinInstanceInitializer / immichInstanceInitializer 是登记腿的
// 消费者侧小接口(deregister 腿的契约见 jellyfinInstanceDeregistrar)。
type jellyfinInstanceInitializer interface {
	InitializeInstance(ctx context.Context, appInstanceUID, baseURL string) (jellyfinint.InstanceState, error)
}

type immichInstanceInitializer interface {
	InitializeInstance(ctx context.Context, appInstanceUID, baseURL string) (immichint.InstanceState, error)
}

// serviceIntegrationsFace 实现两个官方集成的登记与注销端点(方法+路径
// 精确分派,未注册方法 405)。
type serviceIntegrationsFace struct {
	jellyfin jellyfinIntegrationFace
	immich   immichIntegrationFace
}

// serviceIntegrationInitializeBody 是 Manager 提交的登记请求(字段缺
// 一即 typed SCHEMA_INVALID:appInstanceUid 寻址实例行,baseUrl 是
// Manager 侧发布的回环基址——Core 的 compose env 解析器看不见它)。
type serviceIntegrationInitializeBody struct {
	AppInstanceUID string `json:"appInstanceUid"`
	BaseURL        string `json:"baseUrl"`
}

// serviceIntegrationDeregisterBody 是 Manager 提交的注销请求(naslo-
// z7qd):只寻址实例行。没有 baseUrl——注销不接触上游(容器可能已被拆),
// 也就不需要、不校验基址(initialize 的回环纪律在这里不适用)。
type serviceIntegrationDeregisterBody struct {
	AppInstanceUID string `json:"appInstanceUid"`
}

// serviceIntegrationInstanceView 是登记结果的投影(Manager 侧经
// CoreClient 消费;字段与实例行的登记事实一一对应)。
type serviceIntegrationInstanceView struct {
	AppInstanceUID    string `json:"appInstanceUid"`
	BaseURL           string `json:"baseUrl"`
	BackendVersion    string `json:"backendVersion"`
	SupportedContract string `json:"supportedContract"`
}

func (h *serviceIntegrationsFace) initializeJellyfin(w http.ResponseWriter, r *http.Request) {
	if h.jellyfin == nil {
		// 能力不完整就拒绝(原则 7):本组装形态没有 jellyfin 集成服务,
		// 不静默降级继续跑。
		writeManagerProxyError(w, errs.E(errs.CodeDependencyBlocked,
			"service: the jellyfin integration service is not wired in this assembly; the initialize verb cannot be served"))
		return
	}
	body, ok := decodeIntegrationInitialize(w, r)
	if !ok {
		return
	}
	baseURL, err := validateServiceIntegrationBaseURL(body.BaseURL)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	if err := pollIntegrationReady(r.Context(), baseURL, jellyfincurated.CheckHealth); err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	st, err := h.jellyfin.InitializeInstance(r.Context(), body.AppInstanceUID, baseURL)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, map[string]any{"instance": serviceIntegrationInstanceView{
		AppInstanceUID:    st.AppInstanceUID,
		BaseURL:           st.BaseURL,
		BackendVersion:    st.BackendVersion,
		SupportedContract: st.SupportedContract,
	}})
}

func (h *serviceIntegrationsFace) initializeImmich(w http.ResponseWriter, r *http.Request) {
	if h.immich == nil {
		writeManagerProxyError(w, errs.E(errs.CodeDependencyBlocked,
			"service: the immich integration service is not wired in this assembly; the initialize verb cannot be served"))
		return
	}
	body, ok := decodeIntegrationInitialize(w, r)
	if !ok {
		return
	}
	baseURL, err := validateServiceIntegrationBaseURL(body.BaseURL)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	if err := pollIntegrationReady(r.Context(), baseURL, immichcurated.CheckHealth); err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	st, err := h.immich.InitializeInstance(r.Context(), body.AppInstanceUID, baseURL)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, map[string]any{"instance": serviceIntegrationInstanceView{
		AppInstanceUID:    st.AppInstanceUID,
		BaseURL:           st.BaseURL,
		BackendVersion:    st.BackendVersion,
		SupportedContract: st.SupportedContract,
	}})
}

// decodeIntegrationInitialize 严格解码登记请求体(unknown field/重复键
// = typed SCHEMA_INVALID;预算 64 KiB——两个字符串字段,超界即不是本面
// 的载荷)。失败已写应答,返回 false。
func decodeIntegrationInitialize(w http.ResponseWriter, r *http.Request) (serviceIntegrationInitializeBody, bool) {
	var body serviceIntegrationInitializeBody
	if !decodeServiceJSON(w, r, &body, 64*1024) {
		return serviceIntegrationInitializeBody{}, false
	}
	if strings.TrimSpace(body.AppInstanceUID) == "" {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the integration initialize request requires an appInstanceUid", "field", "appInstanceUid"))
		return serviceIntegrationInitializeBody{}, false
	}
	return body, true
}

// decodeIntegrationDeregister 严格解码注销请求体(与登记腿同款严格性:
// unknown field/重复键 = typed SCHEMA_INVALID)。失败已写应答,返回 false。
func decodeIntegrationDeregister(w http.ResponseWriter, r *http.Request) (serviceIntegrationDeregisterBody, bool) {
	var body serviceIntegrationDeregisterBody
	if !decodeServiceJSON(w, r, &body, 64*1024) {
		return serviceIntegrationDeregisterBody{}, false
	}
	if strings.TrimSpace(body.AppInstanceUID) == "" {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"service: the integration deregister request requires an appInstanceUid", "field", "appInstanceUid"))
		return serviceIntegrationDeregisterBody{}, false
	}
	return body, true
}

// deregisterJellyfin / deregisterImmich:initialize 的逆动词(naslo-z7qd)。
// 面内纪律与 initialize 同族:能力不完整就拒绝(nil 集成服务 =
// DEPENDENCY_BLOCKED)→ 请求体严格解码 → 集成服务的 typed 拒绝逐字透传
// (行缺席 = NOT_FOUND;Manager 侧按目标态已达成收敛)。不轮询就绪、不校验
// 基址——注销不接触上游。应答只回声 appInstanceUid:行已不在场,其余
// 实例字段没有可如实投影的事实(不编造版本/契约词)。
func (h *serviceIntegrationsFace) deregisterJellyfin(w http.ResponseWriter, r *http.Request) {
	if h.jellyfin == nil {
		// 能力不完整就拒绝(原则 7):本组装形态没有 jellyfin 集成服务,
		// 不静默降级继续跑。
		writeManagerProxyError(w, errs.E(errs.CodeDependencyBlocked,
			"service: the jellyfin integration service is not wired in this assembly; the deregister verb cannot be served"))
		return
	}
	body, ok := decodeIntegrationDeregister(w, r)
	if !ok {
		return
	}
	if err := h.jellyfin.DeregisterInstance(r.Context(), body.AppInstanceUID); err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, map[string]any{"instance": serviceIntegrationInstanceView{
		AppInstanceUID: body.AppInstanceUID,
	}})
}

func (h *serviceIntegrationsFace) deregisterImmich(w http.ResponseWriter, r *http.Request) {
	if h.immich == nil {
		writeManagerProxyError(w, errs.E(errs.CodeDependencyBlocked,
			"service: the immich integration service is not wired in this assembly; the deregister verb cannot be served"))
		return
	}
	body, ok := decodeIntegrationDeregister(w, r)
	if !ok {
		return
	}
	if err := h.immich.DeregisterInstance(r.Context(), body.AppInstanceUID); err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, map[string]any{"instance": serviceIntegrationInstanceView{
		AppInstanceUID: body.AppInstanceUID,
	}})
}

// validateServiceIntegrationBaseURL 准入 Manager 提交的实例基址
// (ManagerProxyFromFlags 的同族纪律:官方应用只发布在回环,基址指到非
// 回环主机不是「允许」的问题,是配置事实与部署裁决矛盾——typed 拒绝,
// 不静默漂移成绕过同源路由的隧道)。返回归一化值(尾斜杠去除)。
func validateServiceIntegrationBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errs.E(errs.CodeSchemaInvalid,
			"service: the integration initialize request requires a baseUrl", "field", "baseUrl")
	}
	u, err := url.Parse(trimmed)
	switch {
	case err != nil || u.Scheme == "" || u.Host == "":
		return "", errs.E(errs.CodeSchemaInvalid,
			"service: the integration baseUrl must be an absolute http(s) URL", "field", "baseUrl")
	case u.Scheme != "http" && u.Scheme != "https":
		return "", errs.E(errs.CodeSchemaInvalid,
			"service: the integration baseUrl scheme must be http or https", "field", "baseUrl")
	}
	host := u.Hostname()
	if host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost") {
		return "", errs.E(errs.CodeSchemaInvalid,
			"service: the integration baseUrl must address the loopback upstream (127.0.0.1/[::1]/localhost)",
			"field", "baseUrl", "host", host)
	}
	return strings.TrimRight(trimmed, "/"), nil
}

// pollIntegrationReady 轮询上游健康端点直到就绪或预算耗尽(瞬态容忍):
// 每次问询的失败(连接层拒绝/启动期体词/非 2xx)都是「此刻未就绪」的诚
// 实呈现,轮询至预算耗尽;契约词不符不在本面预判(InitializeInstance
// 的版本探针以 typed 拒绝收口——这里只做「等它起来」的有界等待)。
// checkHealth 是两个策展包的 CheckHealth(同形 (ctx, client, baseURL)
// error,零凭据探针)。
func pollIntegrationReady(ctx context.Context, baseURL string,
	checkHealth func(context.Context, *http.Client, string) error) error {
	client := &http.Client{Timeout: serviceIntegrationProbeTimeout}
	deadline := time.Now().Add(serviceIntegrationReadyBudget)
	var lastErr error
	for {
		if err := checkHealth(ctx, client, baseURL); err != nil {
			lastErr = err
		} else {
			return nil
		}
		if !time.Now().Before(deadline) {
			return errs.E(errs.CodeServerBusy,
				fmt.Sprintf("service: the official app upstream did not become ready within %s (last observation: %v)",
					serviceIntegrationReadyBudget, lastErr),
				"baseUrl", baseURL)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(serviceIntegrationReadyInterval):
		}
	}
}
