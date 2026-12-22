// connect.go — §4.1 路径 (a):连接用户已经运行的外部 Jellyfin 实例
// (connect-existing)。与 InitializeInstance 的 Manager 托管安装路径
// (b) 是两条独立产品路径,互不隐含。
//
// 为什么需要本动词(README §4.1 逐字):「Core 可直接连接用户已安装的
// Jellyfin/Immich,并验证实例身份、版本、普通用户映射及 API 契约;连接
// 不要求 Docker、Manager 或重建现有数据」。InitializeInstance 只服务
// 路径 (b):它 BOOTSTRAP 一个 naslo 新建、未初始化的实例(创建
// naslo-admin 管理员、写 bootstrap 密码),§4.1 逐字禁止对已初始化或
// 外部导入实例执行初始化写入。本动词补路径 (a):零初始化写入——
// 不碰 /Startup/*、不建管理员、不写 bootstrap 密码。
//
// 流程(每步失败 typed 上抛,绝不 generic 500;三态如实,原则 4/6):
//
//	恰好一个实例策略(已有任何登记行 = ALREADY_EXISTS;读错误
//	  fail-closed,证据不可读 ≠ 未登记,原则 5)
//	→ 基址形状准入(绝对 http(s),任意主机;见下方安全论证)
//	→ 凭据形状准入(username/password 非空)
//	→ ProbeInstance(实例身份 + 版本契约钉,README §10.1:未知版本不能
//	  仅因健康端点成功就标记兼容);实测未初始化(StartupWizardCompleted
//	  == false)= typed 拒绝,操作员应先在上游完成设置向导或用托管安装
//	→ AuthenticateByName(调用方供给的管理员凭据换临时 session)
//	→ 管理员分类(GET /Users/{id} + IsAdministrator;管理 key 只能由
//	  管理员铸造,非管理员账户 = 可行动的 typed 拒绝)
//	→ EnsureManagementKey(既有幂等路径:找 AppName=="naslo" 的 key,
//	  没有才创建;创建后列表读回)
//	→ 密封落库(PurposeManagement)
//	→ PutInstance(base_url 登记进实例行 v079 列,寻址以实例行为准,
//	  naslo-27se)
//
// 基址为什么允许任意主机(安全论证,逐条):本动词是 admin 角色门之后的
// 操作员显式动作(路由门在 internal/api/officialconnect.go),URL 是操
// 作员供给的连接意图,不是客户端可枚举的探测面;出站客户端有界
// (newHTTPClient:30s 墙钟 + 不跟随重定向,上游 3xx 不得成为绕过
// naslo 的路径)。MANAGED 安装面的回环-only 规则不因此放宽——
// contentcore/serviceintegrations.go 的 validateServiceIntegration
// BaseURL 逐字不动:官方托管应用只发布在回环,那是部署裁决;本面服务
// 的是用户自有实例,主机由用户决定(README §4.1:连接不要求 Docker 或
// Manager)。凭据纪律:password 只进上游请求体,不进日志、不落库、
// 不进任何错误消息或 details(§8/§2.2)。
package jellyfin

import (
	"context"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/ids"
)

// ExternalConnectSpec 是 connect-existing 的调用方声明。字段名随上游
// 认证词汇(Jellyfin 按 username+password 认证,/Users/Authenticate
// Name 的实测形状);Immich 的对应形状是 email+password(其 connect.go
// 各自实现,README §12:一个官方集成 = 一个目录)。
type ExternalConnectSpec struct {
	// BaseURL 是用户已运行实例的可达基址(必填:connect 的基址就是调用
	// 方意图,没有"未给出、回落装配解析器"的合法形态)。
	BaseURL string
	// Username 是实例上的管理员账户名。
	Username string
	// Password 是该账户的口令(只用于换取长期管理 key,之后不再依赖)。
	Password string
}

// externalConnectInstanceUID 是 connect-existing 登记行的稳定键:外部
// 实例没有 apps 行(apps 台账归 Manager,连接路径不经 Manager,README
// §4.1),实例行是唯一事实源。键取本集成的定值而不是随机 UID——重复/
// 并发连接因此最多收敛到同一行(PutInstance 是主键 upsert),「恰好一
// 个实例」由行键结构性保证,不依赖进程内门;重启稳定,更换被连实例仍
// 走同一行(替换是显式摘除后的动作,不在本动词内)。
const externalConnectInstanceUID = "app-jellyfin-external"

// ConnectExternalInstance 连接一个用户已运行的外部 Jellyfin 实例并登
// 记集成状态(README §4.1 路径 a):验证实例身份/版本/契约,用调用方
// 供给的管理员凭据取得长期管理 key 并密封落库,零初始化写入。返回登记
// 后读回的实例状态(原则 1:写后必观察)。
func (s *Service) ConnectExternalInstance(ctx context.Context, spec ExternalConnectSpec) (InstanceState, error) {
	// 恰好一个实例策略:已有任何登记行即拒绝(与 resolveInstance 的
	// ALREADY_EXISTS 同策略;读错误原样上抛——证据不可读 ≠ 未登记)。
	list, err := s.store.ListInstances(ctx)
	if err != nil {
		return InstanceState{}, err
	}
	if len(list) > 0 {
		return InstanceState{}, errs.E(errs.CodeAlreadyExists,
			"a jellyfin integration instance is already registered; the media product resolves exactly one instance, so connecting another one is refused",
			"registered", itoa(len(list)))
	}
	// 形状准入在任何网络调用之前:坏形状零副作用(原则 6:确定性失败不
	// 盲重试,也不先打上游再拒绝)。
	baseURL, err := externalConnectBaseURL(spec.BaseURL)
	if err != nil {
		return InstanceState{}, err
	}
	if strings.TrimSpace(spec.Username) == "" || spec.Password == "" {
		return InstanceState{}, errs.E(errs.CodeSchemaInvalid,
			"jellyfin connect requires the instance administrator username and password",
			"field", "username/password")
	}

	client := newHTTPClient()
	// §5.2 先读:实例身份 + 版本契约钉(README §10.1 逐字)。
	info, err := ProbeInstance(ctx, client, baseURL, s.cfg.Identity)
	if err != nil {
		return InstanceState{}, err
	}
	if !info.StartupWizardCompleted {
		// 诚实降级(原则 5):实例活着但没初始化完——没有任何用户存在,
		// 认证必然失败。如实说明,并给可行动方向(完成上游设置向导,或
		// 让 Manager 新建托管实例),不把"未就绪"假装成"凭据错误"。
		return InstanceState{}, mediaErr(errs.CodeDependencyBlocked, stateBackendUnavailable,
			"jellyfin instance reports its startup wizard is not complete; finish the upstream setup (or install a managed instance through the Manager) before connecting",
			"observed", "startupWizardCompleted=false")
	}

	// 调用方凭据 → 临时管理员 session(匿名面起手,与 InitializeInstance
	// 同一 session 机制;口令只进这一跳的请求体)。
	anon := userSession(baseURL, client, s.cfg.Identity, "")
	auth, err := anon.AuthenticateByName(ctx, spec.Username, spec.Password)
	if err != nil {
		return InstanceState{}, err
	}
	// 身份连续性:登记的后端身份必须与持 key 的 session 所属实例同一
	//(README §3:实例身份不连续时暂停旧映射,禁止按同名自动认领新实例;
	//否则登记的 BackendInstanceID 不是我们持 key 的那个实例)。
	if auth.ServerID != info.ID {
		return InstanceState{}, mediaErr(errs.CodeDependencyBlocked, stateConfigurationDrift,
			"jellyfin authentication answered for a different server identity than the probe observed; refusing to register an identity naslo does not hold a key for",
			"observed", auth.ServerID, "probed", info.ID)
	}
	adminTok := userSession(baseURL, client, s.cfg.Identity, auth.AccessToken)
	// 管理员分类:管理 key(/Auth/Keys)只能由管理员铸造。非管理员账户
	// 是可行动的 typed 拒绝(换个管理员账户),不是 generic 失败;策略行
	// 不可读 = 证据失效,fail-closed(classifyOccupyingUser 逐字)。
	user, err := adminTok.GetUser(ctx, auth.User.ID)
	if err != nil {
		return InstanceState{}, err
	}
	isAdmin, err := classifyOccupyingUser(user)
	if err != nil {
		return InstanceState{}, err
	}
	if !isAdmin {
		return InstanceState{}, mediaErr(errs.CodeDependencyBlocked, stateBackendAuthInvalid,
			"the supplied jellyfin account authenticated but is not an administrator; connecting requires an administrator account because naslo mints a long-term management key",
			"observed", "isAdministrator=false")
	}

	// 长期管理 key(既有幂等路径;此后控制面不再依赖该口令)。
	key, err := adminTok.EnsureManagementKey(ctx)
	if err != nil {
		return InstanceState{}, err
	}

	// 密封落库(§2.2 凭据分层:管理 key 归 PurposeManagement;Bootstrap
	// SecretRef 留空——外部实例没有 naslo 铸造的恢复凭据,connect 不写
	// bootstrap 密码)。
	mgmtRef := ids.NewUID("sec-")
	if err := s.cfg.Sealer.Seal(ctx, mgmtRef, PurposeManagement, []byte(key)); err != nil {
		return InstanceState{}, err
	}
	now := nowStamp(s.now())
	st, err := s.store.PutInstance(ctx, InstanceState{
		AppInstanceUID:      externalConnectInstanceUID,
		BackendInstanceID:   info.ID,
		BackendVersion:      info.Version,
		SupportedContract:   SupportedContract,
		ManagementSecretRef: mgmtRef,
		ConfigFingerprint:   fingerprint(info),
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
			"jellyfin connect requires the instance base url (an absolute http(s) URL)",
			"field", "baseUrl", "observed", strings.TrimSpace(baseURL))
	}
	return normalized, nil
}
