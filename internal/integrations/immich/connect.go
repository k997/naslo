// connect.go — §4.1 路径 (a):连接用户已经运行的外部 Immich 实例
// (connect-existing)。与 InitializeInstance 的 Manager 托管安装路径
// (b) 是两条独立产品路径,互不隐含。与 jellyfin 深度集成的同名动词
// (internal/integrations/jellyfin/connect.go)同形、各自实现,不共享
// 代码(README §12:一个官方集成 = 一个目录)。
//
// 为什么需要本动词(README §4.1 逐字):「Core 可直接连接用户已安装的
// Jellyfin/Immich,并验证实例身份、版本、普通用户映射及 API 契约;连接
// 不要求 Docker、Manager 或重建现有数据」。InitializeInstance 只服务
// 路径 (b):它 BOOTSTRAP 一个 naslo 新建、未初始化的实例
// (AdminSignUp 创建 naslo-system 管理员、写 bootstrap 密码),§4.1
// 逐字禁止对已初始化或外部导入实例执行初始化写入。本动词补路径 (a):
// 零初始化写入——不碰 /api/auth/admin-sign-up、不建管理员、不写
// bootstrap 密码。
//
// 流程(每步失败 typed 上抛,绝不 generic 500;三态如实,原则 4/6):
//
//	恰好一个实例策略(已有任何登记行 = ALREADY_EXISTS;读错误
//	  fail-closed,证据不可读 ≠ 未登记,原则 5)
//	→ 基址形状准入(绝对 http(s),任意主机;见下方安全论证)
//	→ 凭据形状准入(email/password 非空)
//	→ 版本契约探针(ServerVersion + JudgeContract;README §10.1:未知
//	  版本不能仅因健康端点成功就标记兼容)
//	→ §6.3 初始化门观测(ObserveServerConfig;isInitialized == false
//	  = 实例还没初始化完,typed 拒绝并指路:先完成上游设置或用托管安装)
//	→ Login(调用方供给的管理员凭据换临时 session;isAdmin 必须为
//	  true——scoped 管理 key 只能由管理员铸造)
//	→ CreateAPIKey(既有路径:最小权限集 ManagementPermissions,§6.3
//	  不默认 all;secret 只在本次响应出现,即封存)
//	→ 密封落库(PurposeManagement)
//	→ PutInstance(base_url 登记进实例行 v079 列,寻址以实例行为准,
//	  naslo-27se;setup 基线 = closed——观测到的就是初始化已完成、入口
//	  已关的实例,§6.3)
//
// 基址为什么允许任意主机(安全论证,逐条):本动词是 admin 角色门之后的
// 操作员显式动作(路由门在 internal/api/officialconnect.go),URL 是操
// 作员供给的连接意图,不是客户端可枚举的探测面;出站客户端有界
// (instanceHTTPClient:30s 墙钟 + 不跟随重定向,上游 3xx 不得成为绕过
// naslo 的路径)。MANAGED 安装面的回环-only 规则不因此放宽——
// contentcore/serviceintegrations.go 的 validateServiceIntegration
// BaseURL 逐字不动:官方托管应用只发布在回环,那是部署裁决;本面服务
// 的是用户自有实例,主机由用户决定(README §4.1:连接不要求 Docker 或
// Manager)。凭据纪律:password 只进上游请求体,不进日志、不落库、
// 不进任何错误消息或 details(§8/§2.2)。
package immich

import (
	"context"
	"strings"

	immich "naslo/integrations/immich"
	"naslo/internal/errs"
	"naslo/internal/ids"
)

// ExternalConnectSpec 是 connect-existing 的调用方声明。字段名随上游
// 认证词汇(Immich 按 email+password 认证,/api/auth/login 的实测
// 形状);Jellyfin 的对应形状是 username+password(其 connect.go 各自
// 实现)。
type ExternalConnectSpec struct {
	// BaseURL 是用户已运行实例的可达基址(必填:connect 的基址就是调用
	// 方意图,没有"未给出、回落装配解析器"的合法形态)。
	BaseURL string
	// Email 是实例上的管理员账户邮箱(Immich 的登录标识)。
	Email string
	// Password 是该账户的口令(只用于换取长期管理 key,之后不再依赖)。
	Password string
}

// externalConnectInstanceUID 是 connect-existing 登记行的稳定键:外部
// 实例没有 apps 行(apps 台账归 Manager,连接路径不经 Manager,README
// §4.1),实例行是唯一事实源。键取本集成的定值而不是随机 UID——重复/
// 并发连接因此最多收敛到同一行(PutInstance 是主键 upsert),「恰好一
// 个实例」由行键结构性保证,不依赖进程内门;重启稳定,更换被连实例仍
// 走同一行(替换是显式摘除后的动作,不在本动词内)。
const externalConnectInstanceUID = "app-immich-external"

// ConnectExternalInstance 连接一个用户已运行的外部 Immich 实例并登记
// 集成状态(README §4.1 路径 a):验证实例版本/契约与初始化门,用调用方
// 供给的管理员凭据取得长期 scoped 管理 key 并密封落库,零初始化写入。
// 返回登记后读回的实例状态(原则 1:写后必观察)。
func (s *Service) ConnectExternalInstance(ctx context.Context, spec ExternalConnectSpec) (InstanceState, error) {
	// 恰好一个实例策略:已有任何登记行即拒绝(与 resolveInstance 的
	// ALREADY_EXISTS 同策略;读错误原样上抛——证据不可读 ≠ 未登记)。
	list, err := s.store.ListInstances(ctx)
	if err != nil {
		return InstanceState{}, err
	}
	if len(list) > 0 {
		return InstanceState{}, errs.E(errs.CodeAlreadyExists,
			"an immich integration instance is already registered; the photos product resolves exactly one instance, so connecting another one is refused",
			"registered", itoa(len(list)))
	}
	// 形状准入在任何网络调用之前:坏形状零副作用(原则 6:确定性失败不
	// 盲重试,也不先打上游再拒绝)。
	baseURL, err := externalConnectBaseURL(spec.BaseURL)
	if err != nil {
		return InstanceState{}, err
	}
	if strings.TrimSpace(spec.Email) == "" || spec.Password == "" {
		return InstanceState{}, errs.E(errs.CodeSchemaInvalid,
			"immich connect requires the instance administrator email and password",
			"field", "username/password")
	}

	client := instanceHTTPClient()
	// §6.1 版本契约探针(观测与判定分离:JudgeContract 对照 Supported
	// Contract 判定,健康成功本身不构成兼容证据,README §10.1)。
	v, err := immich.ServerVersion(ctx, client, baseURL)
	if err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}
	if err := immich.JudgeContract(v); err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}
	// §6.3 初始化门观测(无凭据契约探针):isInitialized == false = 实例
	// 还没有管理员账户,登录必然失败。如实说明并指路(完成上游设置向
	// 导,或让 Manager 新建托管实例),不把"未就绪"假装成"凭据错误"。
	cfgObs, err := immich.ObserveServerConfig(ctx, client, baseURL)
	if err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}
	if !cfgObs.IsInitialized {
		return InstanceState{}, errs.E(errs.CodeDependencyBlocked,
			"immich instance reports its setup is not complete (no administrator exists yet); finish the upstream setup (or install a managed instance through the Manager) before connecting",
			photosErrorKey, photosBackendUnavailable,
			"observed", "isInitialized=false")
	}

	// 调用方凭据 → 临时管理员 session(口令只进这一跳的请求体)。
	admin, err := immich.Login(ctx, client, baseURL, spec.Email, spec.Password)
	if err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}
	// 管理员身份钉定:scoped 管理 key 只能由管理员铸造(§6.3)。非管理员
	// 账户是可行动的 typed 拒绝(换个管理员账户)——账户能登录但不具备
	// 管理面资格,归 backend_auth_invalid 词(凭据不足以持有管理 key),
	// 不透传成客户端 401/403(README §8)。
	if !admin.IsAdmin {
		return InstanceState{}, errs.E(errs.CodeDependencyBlocked,
			"the supplied immich account authenticated but is not an administrator; connecting requires an administrator account because naslo mints a scoped management key",
			photosErrorKey, photosBackendAuthInvalid,
			"observed", "isAdmin=false")
	}

	// 长期 scoped 管理 key(既有路径;最小权限集,§6.3 不默认 all;
	// secret 只在本次响应出现,即封存,上游不再可读)。
	key, err := immich.CreateAPIKey(ctx, client, baseURL, admin.AccessToken,
		"naslo", immich.ManagementPermissions)
	if err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}

	// 密封落库(§2.2 凭据分层:管理 key 归 PurposeManagement;Bootstrap
	// SecretRef 留空——外部实例没有 naslo 铸造的恢复凭据,connect 不写
	// bootstrap 密码)。
	mgmtRef := ids.NewUID("sec-")
	if err := s.cfg.Sealer.Seal(ctx, mgmtRef, PurposeManagement, []byte(key)); err != nil {
		return InstanceState{}, err
	}
	now := nowStamp(s.now())
	// 登记事实:后端身份 = 观测到的管理员用户 ID(实例可观测的稳定身份,
	// 与 InitializeInstance 同形);setup 基线 = closed(观测到的初始化门
	// 即"已完成、入口已关";若实例日后被重置到门重开,EstablishSession
	// 的 SetupGateDrift 以 configuration_drift 拒绝,README §4.4)。
	st, err := s.store.PutInstance(ctx, InstanceState{
		AppInstanceUID:      externalConnectInstanceUID,
		BackendInstanceID:   admin.UserID,
		BackendVersion:      v.String(),
		SupportedContract:   immich.SupportedContract,
		ManagementSecretRef: mgmtRef,
		AllowSetupBaseline:  InitialSetupBaseline(),
		ConfigFingerprint:   fingerprint(v, admin.UserID),
		BaseURL:             baseURL,
		CreatedAt:           now,
		UpdatedAt:           now,
	})
	if err != nil {
		return InstanceState{}, err
	}
	return st, nil
}

// externalConnectBaseURL 准入 connect 动词显式给出的基址:复用实例基址
// 校验器(绝对 http(s),任意主机——安全论证见文件头),但拒绝空串
// (InitializeInstance 的"空 = 回落装配解析器"语义在本动词不存在:
// 连接一个用户指定的实例,基址就是意图本身)。
func externalConnectBaseURL(baseURL string) (string, error) {
	normalized, err := validateInstanceBaseURL(baseURL)
	if err != nil {
		return "", err
	}
	if normalized == "" {
		return "", errs.E(errs.CodeSchemaInvalid,
			"immich connect requires the instance base url (an absolute http(s) URL)",
			"field", "baseUrl", "observed", strings.TrimSpace(baseURL))
	}
	return normalized, nil
}
