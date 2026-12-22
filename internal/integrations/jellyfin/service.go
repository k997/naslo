// service.go — 深度集成编排面:实例初始化(§5.2)、用户开通与映射
// (§5.3/§4.2)、Quick Connect 用户 session(§5.4)、媒体库(§5.5)、
// 浏览/播放/状态的 session 化包装(§5.6–§5.9)、备份恢复(§5.11)。
//
// 请求边界(README §2.1 逐字):每个请求按"解析 naslo session → 校验
// 主体 → 解析稳定后端用户映射 → 获取该 session 的后端 session → 调用
// 受支持的上游 API → 转换最小 DTO"处理;不接受请求方提交的后端用户
// ID / token / 任意 upstream URL 决定访问主体。
//
// 实例解析:Media 产品路由不带 app id(§5.12),本服务按"恰好一个已
// 登记实例"解析(0 个 = mapping_missing;多于 1 个 = typed 冲突,产品
// 需要显式多实例选择时再扩面,不为想象中的需求预建)。
package jellyfin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/integrations/sessionchange"
)

const maxCachedUserTokens = 128

// The sealed reference records the device identity contract without storing
// credentials or adding a second persisted copy of a derived DeviceID.
const sessionDeviceRefPrefix = "jfs1-"

// ServiceConfig 是装配注入面(全字段 fail-closed:缺任一在构造期拒绝,
// 原则 7)。
type ServiceConfig struct {
	// DB 是协调状态持久面(v025 表)。
	DB ControlDB
	// Sealer 是凭据密封面(identity secret store 的适配,cmd 装配)。
	Sealer CredentialSealer
	// Identity 是安装级管理身份(DeviceID 必须稳定;Version 是 naslo
	// 自身版本)。普通用户会话从此身份派生各自稳定的 DeviceID。
	Identity clientIdentity
	// BaseURL 解析一个应用实例的可达基址(装配层从 app 记录 + .env 组
	// 装;本包不读 apps 域)。
	BaseURL func(ctx context.Context, appInstanceUID string) (string, *http.Client, error)
	// AllowDownload 决定映射用户的 EnableContentDownloading(§5.3:
	// 由 Naslo 产品权限决定)。nil = false。
	AllowDownload func(ctx context.Context, principalUID string) (bool, error)
	// Now 测试注入;nil = time.Now。
	Now func() time.Time
}

// Service 是深度集成的唯一编排入口。
type Service struct {
	cfg        ServiceConfig
	store      *Store
	gw         *Gateway
	now        func() time.Time
	tokMu      sync.Mutex
	tokens     map[string]string // backend_session_ref → 明文 token(进程内缓存;密封面仍在库)
	tokenLRU   []string          // 最旧在首;与 tokens 同步,总量受 maxCachedUserTokens 限制
	tokenEpoch uint64            // 防止失效中的并发 Sealer.Open 把旧 ref 重新缓存
}

// NewService 构造服务(构造期 fail-closed)。
func NewService(cfg ServiceConfig) (*Service, error) {
	switch {
	case cfg.DB == nil:
		return nil, errs.E(errs.CodeInternal, "jellyfin: service requires a control db")
	case cfg.Sealer == nil:
		return nil, errs.E(errs.CodeInternal, "jellyfin: service requires a credential sealer")
	case cfg.Identity.Client == "" || cfg.Identity.DeviceID == "" || cfg.Identity.Version == "":
		return nil, errs.E(errs.CodeInternal, "jellyfin: service requires the pinned client identity")
	case cfg.BaseURL == nil:
		return nil, errs.E(errs.CodeInternal, "jellyfin: service requires an instance base url resolver")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	s := &Service{
		cfg:      cfg,
		store:    NewStore(cfg.DB),
		now:      cfg.Now,
		tokens:   make(map[string]string),
		tokenLRU: make([]string, 0, maxCachedUserTokens),
	}
	s.gw = NewGateway(cfg.Identity,
		s.resolveSessionToken, // 网关每次资源请求重新解析(撤销即断流)
		s.instanceBaseURL)     // 基址经实例行优先解析(naslo-27se)
	return s, nil
}

// Gateway 暴露资源网关(api 面挂 GET /api/media/resources/{ticket})。
func (s *Service) Gateway() *Gateway { return s.gw }

// resolveInstance 解析"唯一已登记实例"(§5.12 路由不带 app id)。
func (s *Service) resolveInstance(ctx context.Context) (InstanceState, error) {
	list, err := s.store.ListInstances(ctx)
	if err != nil {
		return InstanceState{}, err
	}
	switch len(list) {
	case 0:
		return InstanceState{}, mediaErr(errs.CodeNotFound, stateMappingMissing,
			"no jellyfin integration instance is registered; install the app first")
	case 1:
		return list[0], nil
	default:
		return InstanceState{}, errs.E(errs.CodeAlreadyExists,
			"the media product requires exactly one registered jellyfin instance",
			"registered", itoa(len(list)))
	}
}

// instanceBaseURLOf 以一个已读出的实例状态解析可达基址与客户端(naslo-
// 27se):实例行登记的 base_url 非空即用(Manager 安装的官方应用其
// compose env 在 Manager 数据目录,Core 的 BaseURL 解析器读 Core
// DataDir/apps-compose 不可见——实例行是唯一事实源);为空回落装配注入
// 的 cfg.BaseURL(compose env 兜底,harness 路径行为不变)。
func (s *Service) instanceBaseURLOf(ctx context.Context, st InstanceState) (string, *http.Client, error) {
	if st.BaseURL != "" {
		return st.BaseURL, newHTTPClient(), nil
	}
	return s.cfg.BaseURL(ctx, st.AppInstanceUID)
}

// instanceBaseURL 按 appInstanceUID 解析可达基址(change 记录只带 UID
// 的形状):先读实例行取登记的 base_url,行缺席/基址为空时回落装配解析
// 器;行不可读是证据失效,typed 上抛而不是当作没有基址(纪律 5)。
func (s *Service) instanceBaseURL(ctx context.Context, appInstanceUID string) (string, *http.Client, error) {
	st, err := s.store.GetInstance(ctx, appInstanceUID)
	if err != nil && !isNotFound(err) {
		return "", nil, err
	}
	if err == nil {
		return s.instanceBaseURLOf(ctx, st)
	}
	return s.cfg.BaseURL(ctx, appInstanceUID)
}

// validateInstanceBaseURL 准入调用方显式给出的实例基址形状(绝对
// http(s) URL;与 ManagerProxyFromFlags 的基址校验同族同纪律)。空串 =
// 调用方未给出,由装配解析器裁决。尾斜杠归一:端点拼装在 TrimRight 之
// 前完成,登记值保持规范形态。
func validateInstanceBaseURL(baseURL string) (string, error) {
	trimmed := strings.TrimSpace(baseURL)
	if trimmed == "" {
		return "", nil
	}
	u, err := url.Parse(trimmed)
	switch {
	case err != nil || u.Scheme == "" || u.Host == "":
		return "", errs.E(errs.CodeSchemaInvalid,
			"jellyfin instance base url must be an absolute http(s) URL", "baseUrl", trimmed)
	case u.Scheme != "http" && u.Scheme != "https":
		return "", errs.E(errs.CodeSchemaInvalid,
			"jellyfin instance base url scheme must be http or https", "baseUrl", trimmed)
	}
	return strings.TrimRight(trimmed, "/"), nil
}

// controlEndpoint 管理面调用端(实例状态 → 基址 + 密封的管理 key)。
func (s *Service) controlEndpoint(ctx context.Context, st InstanceState) (endpoint, error) {
	baseURL, client, err := s.instanceBaseURLOf(ctx, st)
	if err != nil {
		return endpoint{}, err
	}
	keyRaw, err := s.cfg.Sealer.Open(ctx, st.ManagementSecretRef, PurposeManagement)
	if err != nil {
		return endpoint{}, err
	}
	return controlPlane(baseURL, client, s.cfg.Identity, string(keyRaw)), nil
}

// controlEndpointFor 解析唯一实例后取控制面端点。
func (s *Service) controlEndpointFor(ctx context.Context) (endpoint, InstanceState, error) {
	st, err := s.resolveInstance(ctx)
	if err != nil {
		return endpoint{}, InstanceState{}, err
	}
	e, err := s.controlEndpoint(ctx, st)
	return e, st, err
}

// sessionContext 解析一个 naslo session 的完整数据面上下文:绑定 →
// 映射 → 用户 token(密封面开启 + 进程缓存)。每次数据面请求执行一次
// (§2.1;绑定被撤销 → typed 拒绝,活动流即断)。
type sessionContext struct {
	binding  SessionBinding
	mapping  UserMapping
	instance InstanceState
	user     endpoint
}

// SessionAuth 是 API 装配层从 naslo 会话门逐请求解析出的会话事实
// (naslo-b7nf):SessionID 定位绑定行;PrincipalUID 与绑定行主体交叉
// 比对(§7 应用专用入口逐请求复验)——绑定行只应由 EstablishSession
// 以同会话身份写入,任何未来写入路径出错或 DB 手改使两者不一致时数据
// 面 typed 拒绝,不静默按绑定行主体服务。与 ticket 路径 gateway.
// ServeResource 对 t.PrincipalUID 的显式比对同形;immich 集成同款纪律。
// 两字段必填:调用面(API 会话门)恒解析二者,缺席是装配错误,fail-closed。
type SessionAuth struct {
	SessionID    string
	PrincipalUID string
}

func (s *Service) sessionContextOf(ctx context.Context, auth SessionAuth) (sessionContext, error) {
	if auth.SessionID == "" || auth.PrincipalUID == "" {
		return sessionContext{}, errs.E(errs.CodeInternal, "jellyfin: media calls require a naslo session with its principal")
	}
	// 实例解析在前(§5.12 路由不带 app id):0 实例 = mapping_missing,
	// 多实例 = typed 冲突;绑定指向其他实例 = 陈旧绑定,typed 拒绝
	// (实例身份不连续时暂停旧映射,README §3 逐字)。
	instance, err := s.resolveInstance(ctx)
	if err != nil {
		return sessionContext{}, err
	}
	binding, err := s.store.GetSessionBinding(ctx, auth.SessionID)
	if err != nil {
		return sessionContext{}, err
	}
	if binding.AppInstanceUID != instance.AppInstanceUID {
		return sessionContext{}, mediaErr(errs.CodeNotFound, stateMappingMissing,
			"this naslo session is bound to a different jellyfin instance; establish the session again")
	}
	// naslo-b7nf:绑定行主体必须与会话门解析的主体一致(纵深防御,比对
	// 语义对照 gateway.ServeResource 的 ticket 路径);不一致 = 绑定行
	// 陈旧/手改/未来写入路径出错,typed PERMISSION_DENIED,绝不按绑定行
	// 主体静默服务。
	if binding.PrincipalUID != auth.PrincipalUID {
		return sessionContext{}, mediaErr(errs.CodePermissionDenied, statePermissionDenied,
			"jellyfin: media session binding belongs to another principal; refused")
	}
	if !strings.HasPrefix(binding.BackendSessionRef, sessionDeviceRefPrefix) {
		return sessionContext{}, legacyDeviceBindingError()
	}
	// 撤销使用权事实(§4.3:150"关闭该主体对该应用的入口";§11.2:308
	// 新请求立即失败):命中 = typed PERMISSION_DENIED;NOT_FOUND = 未撤销
	// 正常路径。
	if err := s.revokedAccessGate(ctx, binding.AppInstanceUID, binding.PrincipalUID); err != nil {
		return sessionContext{}, err
	}
	mapping, err := s.store.GetUserMapping(ctx, binding.AppInstanceUID, binding.PrincipalUID)
	if err != nil {
		return sessionContext{}, err
	}
	baseURL, client, err := s.instanceBaseURLOf(ctx, instance)
	if err != nil {
		return sessionContext{}, err
	}
	token, err := s.userToken(ctx, binding.BackendSessionRef)
	if err != nil {
		return sessionContext{}, err
	}
	return sessionContext{
		binding: binding, mapping: mapping, instance: instance,
		user: userSession(baseURL, client, sessionIdentity(s.cfg.Identity, binding.AppInstanceUID, auth.SessionID), token),
	}, nil
}

// userToken 取密封的用户 token(进程内缓存;缓存失效即重新开封)。
func (s *Service) userToken(ctx context.Context, ref string) (string, error) {
	s.tokMu.Lock()
	tok, ok := s.tokens[ref]
	if ok {
		s.touchCachedTokenLocked(ref)
		s.tokMu.Unlock()
		return tok, nil
	}
	epoch := s.tokenEpoch
	s.tokMu.Unlock()
	raw, err := s.cfg.Sealer.Open(ctx, ref, PurposeUserSession)
	if err != nil {
		return "", err
	}
	tok = string(raw)
	s.tokMu.Lock()
	defer s.tokMu.Unlock()
	// A rebind/revoke while Open was in flight invalidates this cache fill.
	if epoch != s.tokenEpoch {
		return tok, nil
	}
	if cached, exists := s.tokens[ref]; exists {
		s.touchCachedTokenLocked(ref)
		return cached, nil
	}
	s.tokens[ref] = tok
	s.tokenLRU = append(s.tokenLRU, ref)
	if len(s.tokenLRU) > maxCachedUserTokens {
		oldest := s.tokenLRU[0]
		delete(s.tokens, oldest)
		copy(s.tokenLRU, s.tokenLRU[1:])
		s.tokenLRU[len(s.tokenLRU)-1] = ""
		s.tokenLRU = s.tokenLRU[:len(s.tokenLRU)-1]
	}
	return tok, nil
}

// forgetCachedUserToken evicts a ref and prevents an in-flight cache miss
// from putting that invalidated ref back into the process cache.
func (s *Service) forgetCachedUserToken(ref string) {
	s.tokMu.Lock()
	defer s.tokMu.Unlock()
	s.tokenEpoch++
	s.removeCachedTokenLocked(ref)
}

func (s *Service) touchCachedTokenLocked(ref string) {
	for i, candidate := range s.tokenLRU {
		if candidate != ref {
			continue
		}
		copy(s.tokenLRU[i:], s.tokenLRU[i+1:])
		s.tokenLRU[len(s.tokenLRU)-1] = ref
		return
	}
}

func (s *Service) removeCachedTokenLocked(ref string) {
	delete(s.tokens, ref)
	for i, candidate := range s.tokenLRU {
		if candidate != ref {
			continue
		}
		copy(s.tokenLRU[i:], s.tokenLRU[i+1:])
		s.tokenLRU[len(s.tokenLRU)-1] = ""
		s.tokenLRU = s.tokenLRU[:len(s.tokenLRU)-1]
		return
	}
}

// resolveSessionToken 是网关的凭据解析钩子(绑定校验内含撤销语义)。
func (s *Service) resolveSessionToken(ctx context.Context, sessionID, principalUID, instanceUID string) (string, error) {
	binding, err := s.store.GetSessionBinding(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if binding.PrincipalUID != principalUID || binding.AppInstanceUID != instanceUID {
		return "", mediaErr(errs.CodePermissionDenied, statePermissionDenied,
			"media session binding does not match the request principal")
	}
	if !strings.HasPrefix(binding.BackendSessionRef, sessionDeviceRefPrefix) {
		return "", legacyDeviceBindingError()
	}
	// 撤销使用权事实(§4.3:150;§11.2:308 撤销即断流):命中 = typed
	// PERMISSION_DENIED;NOT_FOUND = 未撤销正常路径。
	if err := s.revokedAccessGate(ctx, instanceUID, principalUID); err != nil {
		return "", err
	}
	return s.userToken(ctx, binding.BackendSessionRef)
}

// InitializeInstance 执行 §5.2(仅未初始化实例;写后读回)。返回登记
// 的实例状态;bootstrap 密码与管理 key 已密封落库。
//
// baseURL 是调用方显式给出的实例可达基址(naslo-27se:Manager 安装的
// 官方应用经 Core 窄面把 Manager 数据目录里的发布端口带进来——Core 的
// compose env 解析器看不见它):非空 = 校验形状(绝对 http(s))后使用并
// 登记进实例行;空 = 回落装配注入的 cfg.BaseURL(既有行为)。
//
// 恰好一个实例策略按"行存在性"裁决(naslo-l52m connect-existing 起):
// 连接路径(connect.go)登记的实例行键与 apps 行的 UID 不同(外部实例
// 没有 apps 行),若这里只查本 appInstanceUID,「先连接外部实例、再
// 安装托管实例」会静默产生第二份登记——resolveInstance 随即以"恰好
// 一个实例"拒绝全部 Media 产品路由,且没有任何产品路径摘除整行,是
// 楔死。按行存在性拒绝使两条路径互相挡住:任一路径已登记,另一条
// typed ALREADY_EXISTS(读错误 fail-closed 上抛,证据不可读 ≠ 未登
// 记,与 immich 同形)。
func (s *Service) InitializeInstance(ctx context.Context, appInstanceUID, baseURL string) (InstanceState, error) {
	list, err := s.store.ListInstances(ctx)
	if err != nil {
		return InstanceState{}, err
	}
	if len(list) > 0 {
		return InstanceState{}, errs.E(errs.CodeAlreadyExists,
			"a jellyfin integration instance is already registered; initialization runs once",
			"registered", itoa(len(list)))
	}
	// 登记值与本次解析值分离:只有调用方显式给出的基址进实例行(空 =
	// 行不记基址,后续寻址回落装配解析器——harness/存量路径行为不变)。
	registeredBaseURL, err := validateInstanceBaseURL(baseURL)
	if err != nil {
		return InstanceState{}, err
	}
	resolvedBaseURL, client := registeredBaseURL, newHTTPClient()
	if registeredBaseURL == "" {
		resolvedBaseURL, client, err = s.cfg.BaseURL(ctx, appInstanceUID)
		if err != nil {
			return InstanceState{}, err
		}
	}

	// §5.2 先读:实例身份 + 版本契约钉(README §10.1:未知版本不能仅
	// 因健康端点成功就标记兼容)。
	info, err := ProbeInstance(ctx, client, resolvedBaseURL, s.cfg.Identity)
	if err != nil {
		return InstanceState{}, err
	}
	bootstrap, err := RandomSecret()
	if err != nil {
		return InstanceState{}, err
	}
	adminName := "naslo-admin"
	anon := userSession(resolvedBaseURL, client, s.cfg.Identity, "")
	if err := anon.InitializeInstance(ctx, adminName, bootstrap); err != nil {
		return InstanceState{}, err
	}

	// 临时管理员 session → 长期管理 key(§5.2;此后控制面不再依赖
	// 管理员密码)。
	admin := userSession(resolvedBaseURL, client, s.cfg.Identity, "")
	auth, err := admin.AuthenticateByName(ctx, adminName, bootstrap)
	if err != nil {
		return InstanceState{}, err
	}
	adminTok := userSession(resolvedBaseURL, client, s.cfg.Identity, auth.AccessToken)
	key, err := adminTok.EnsureManagementKey(ctx)
	if err != nil {
		return InstanceState{}, err
	}

	// 密封落库(不同凭据层不同 purpose/引用,§2.2)。
	mgmtRef := ids.NewUID("sec-")
	bootRef := ids.NewUID("sec-")
	if err := s.cfg.Sealer.Seal(ctx, mgmtRef, PurposeManagement, []byte(key)); err != nil {
		return InstanceState{}, err
	}
	if err := s.cfg.Sealer.Seal(ctx, bootRef, PurposeBootstrap, []byte(bootstrap)); err != nil {
		return InstanceState{}, err
	}
	now := nowStamp(s.now())
	st, err := s.store.PutInstance(ctx, InstanceState{
		AppInstanceUID:      appInstanceUID,
		BackendInstanceID:   info.ID,
		BackendVersion:      info.Version,
		SupportedContract:   SupportedContract,
		ManagementSecretRef: mgmtRef,
		BootstrapSecretRef:  bootRef,
		ConfigFingerprint:   fingerprint(info),
		BaseURL:             registeredBaseURL,
		CreatedAt:           now,
		UpdatedAt:           now,
	})
	if err != nil {
		return InstanceState{}, err
	}
	return st, nil
}

// DeregisterInstance 是 InitializeInstance 的逆动词(naslo-z7qd):官方
// 应用被卸载时停止对外声明该集成实例(摘实例行 + 销毁它铸出的两个密封
// 凭据信封,机制见 store.DeleteInstance)。
//
// 为什么必须是显式动词:实例行是能力面的事实源(探针"是否已登记"、Media
// 产品面解析唯一实例都读它)。只拆容器不摘行 = 能力探针仍报已登记,
// 数据面继续朝一个已拆除的容器寻址——卸载因此必须"先停止声明、再停止
// 管理应用"(次序裁决在 Manager 编排面,face_officialapps.go)。
//
// 行缺席 = typed NOT_FOUND(逐字透传给 Manager):这是"该实例本未登记"的
// 诚实事实,不是可静默吞掉的空操作——Manager 侧按目标态(未声明)已达成
// 收敛,重进不死局。上游不接触:本动词只动 Core 侧协调状态,不调用
// Jellyfin 上游(容器可能已被拆,连接层失败不是本动词的输入)。
func (s *Service) DeregisterInstance(ctx context.Context, appInstanceUID string) error {
	if _, err := s.store.GetInstance(ctx, appInstanceUID); err != nil {
		return err
	}
	return s.store.DeleteInstance(ctx, appInstanceUID)
}

// VerifyInstance 是实例重验(§5.11 恢复后;README §4.4 drift):实例身
// 份、版本契约、管理 key 有效性逐一观察。观测实例与登记基线不一致 =
// configuration_drift(暂停映射,重新开通是显式动作,不自动重建);
// 管理 key 失效(上游 401)= backend_auth_invalid,码取 DEPENDENCY_
// BLOCKED——不透传 401 给客户端(naslo-6xx.10 映射)。
func (s *Service) VerifyInstance(ctx context.Context, appInstanceUID string) (InstanceState, error) {
	st, err := s.store.GetInstance(ctx, appInstanceUID)
	if err != nil {
		return InstanceState{}, err
	}
	baseURL, client, err := s.instanceBaseURLOf(ctx, st)
	if err != nil {
		return InstanceState{}, err
	}
	info, err := ProbeInstance(ctx, client, baseURL, s.cfg.Identity)
	if err != nil {
		return InstanceState{}, err
	}
	if info.ID != st.BackendInstanceID {
		// 实例身份不连续:观测后端偏离登记基线(configuration_drift,
		// README §3"实例身份不连续时暂停旧映射"的 typed 面)。
		return InstanceState{}, mediaErr(errs.CodeDependencyBlocked, stateConfigurationDrift,
			"jellyfin instance identity changed; the stored mapping is paused pending explicit re-onboarding",
			"observed", info.ID, "recorded", st.BackendInstanceID)
	}
	e, err := s.controlEndpoint(ctx, st)
	if err != nil {
		return InstanceState{}, err
	}
	if _, err := findManagementKey(ctx, e); err != nil {
		return InstanceState{}, err
	}
	if info.Version != st.BackendVersion || st.SupportedContract != SupportedContract {
		// 版本漂移/策展契约前进如实登记(仍在契约线内才可用;ProbeInstance
		// 已钉):backend_version 登记观测值,supported_contract 登记"本
		// 二进制验收的契约"(README §10.1:登记为 supported 是升级路径的
		// 前提;跨线版本进不了这里,ProbeInstance typed 拒)。
		st.BackendVersion = info.Version
		st.SupportedContract = SupportedContract
		st.UpdatedAt = nowStamp(s.now())
		st, err = s.store.PutInstance(ctx, st)
		if err != nil {
			return InstanceState{}, err
		}
	}
	return st, nil
}

// fingerprint 是初始化完成面的观察指纹(信息性基线;drift 主判点在
// 媒体库清单与能力面)。
func fingerprint(info SystemInfoPublic) string {
	return SupportedContract + "/" + info.Version + "/" + info.ID
}

// EnsureUser 开通(或读取)映射普通用户并同步 §5.3 策略(策略 Enabled
// Folders 恒为"该主体有权访问的库绑定集合"——授权的真实执行点)。
//
// 半途失败收敛(naslo-ykch,镜像 immich naslo-c4yr):CreateUser 成功而
// PutUserMapping/SyncUserPolicy 半途失败(或进程死)时,上游已有该内部
// 登录名的用户而本地无映射——旧行为下重试再建同名,上游 12.1.0 对重名
// POST /Users/New 确定性回 HTTP 400(实钉,vertical_test.go),principal
// 楔死无产品路径恢复。收敛语义:映射缺席先按内部登录名探测上游
// (FindUserByName),发现供给孤儿 = 收敛接管(轮换后端口令到新随机材料
// →重写映射→同步策略);管理员占用内部登录名 = 非供给产物,typed 拒绝
// 接管(诚实降级,管理员口令轮换越权)。
//
// 三态结果:上游用户已建立而本地收敛未完(PutUserMapping/SyncUserPolicy
// 失败)= typed OPERATION_UNCERTAIN(operation_uncertain,证据进
// details)——重试收敛,不是楔死;探针/上游面的失败保持原生 typed 码
// (确定性失败不盲重试,原则 6)。映射在场的读取路径同样执行策略同步:
// 它是策略腿半途失败后的重试收敛点,且 §5.3 策略写入幂等(读回全量→
// 只改关键键→回写→读回比对)。
func (s *Service) EnsureUser(ctx context.Context, sessionID, principalUID, displayName string) (UserMapping, error) {
	st, err := s.resolveInstance(ctx)
	if err != nil {
		return UserMapping{}, err
	}
	if existing, err := s.store.GetUserMapping(ctx, st.AppInstanceUID, principalUID); err == nil {
		if err := s.SyncUserPolicy(ctx, st.AppInstanceUID, principalUID); err != nil {
			return UserMapping{}, err
		}
		return existing, nil
	} else if !isNotFound(err) {
		// 证据不可读 ≠ 映射不存在(fail-closed,与 immich 同形)。
		return UserMapping{}, err
	}
	// 供给互斥门(naslo-ykch):恢复路径含上游口令轮换,重叠供给交错会使
	// 映射指向不确定的上游用户;重叠 = 确定的零副作用拒绝。
	release, err := s.beginUserProvisioning(st.AppInstanceUID, principalUID)
	if err != nil {
		return UserMapping{}, err
	}
	defer release()
	// 门后复查:被拒的重叠供给重入时,先行的供给可能已收敛映射。
	if existing, err := s.store.GetUserMapping(ctx, st.AppInstanceUID, principalUID); err == nil {
		if err := s.SyncUserPolicy(ctx, st.AppInstanceUID, principalUID); err != nil {
			return UserMapping{}, err
		}
		return existing, nil
	} else if !isNotFound(err) {
		return UserMapping{}, err
	}
	ctl, err := s.controlEndpoint(ctx, st)
	if err != nil {
		return UserMapping{}, err
	}

	name := backendUserName(displayName, principalUID)
	pw, err := RandomSecret()
	if err != nil {
		return UserMapping{}, err
	}
	// 恢复探测:上游是否已有本 principal 的供给孤儿(内部登录名 = 探测
	// 键;名字带 displayName 段,displayName 中途变更后旧孤儿不在探测面
	// 内——映射恒以 principal 为键,不因此错接,旧孤儿由管理员面处置)。
	userID := ""
	leg := "create"
	if orphan, found, err := ctl.FindUserByName(ctx, name); err != nil {
		return UserMapping{}, err
	} else if found {
		isAdmin, err := classifyOccupyingUser(orphan)
		if err != nil {
			return UserMapping{}, err
		}
		if isAdmin {
			return UserMapping{}, errs.E(errs.CodeAlreadyExists,
				"the jellyfin internal login name for this principal is occupied by an administrator account; refusing to adopt it (manual resolution required)",
				"principalUid", principalUID, "backendName", name, "backendUserID", orphan.ID)
		}
		leg = "adopt"
		if err := ctl.ResetUserPassword(ctx, orphan.ID, pw); err != nil {
			return UserMapping{}, err
		}
		userID = orphan.ID
	} else if userID, err = ctl.CreateUser(ctx, name, pw); err != nil {
		return UserMapping{}, err
	}
	// 用户密码不保存(§2.2/§3:Jellyfin 正常登录不依赖密码,Quick
	// Connect 是唯一开通路径;备用密码登录不在契约内)。
	mapping, err := s.store.PutUserMapping(ctx, UserMapping{
		AppInstanceUID: st.AppInstanceUID,
		PrincipalUID:   principalUID,
		BackendUserID:  userID,
		BackendName:    name,
		UpdatedAt:      nowStamp(s.now()),
	})
	if err != nil {
		return UserMapping{}, provisioningUncertainError(principalUID, name, userID, leg, "mapping")
	}
	if err := s.SyncUserPolicy(ctx, st.AppInstanceUID, principalUID); err != nil {
		return UserMapping{}, provisioningUncertainError(principalUID, name, userID, leg, "policy")
	}
	_ = sessionID
	return mapping, nil
}

// provisioningUncertainError 钉三态语义的 UNCERTAIN 腿(naslo-ykch):上游
// 用户事实与失败阶段进 details,消息明说恢复路径(重试收敛),不报告
// "失败且无副作用"也不报告成功。
func provisioningUncertainError(principalUID, backendName, backendUserID, leg, stage string) error {
	return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
		"jellyfin user provisioning is incomplete: the backend user exists but the naslo mapping or policy is not converged; retry converges (probe by internal login name, adopt, rotate the backend password, rewrite the mapping, sync the policy)",
		"principalUid", principalUID, "backendName", backendName, "backendUserID", backendUserID,
		"leg", leg, "stage", stage)
}

// backendUserName 铸造后端用户名(显示名带映射后缀;名字不是关联键,
// 稳定关联恒在映射表)。截断在 rune 边界收笔且不超 32 字节预算(naslo-
// br69):字节切会把截点落在多字节 rune 中间,上游收到无效 UTF-8,json
// 序列化折 U+FFFD 污染用户名事实。
func backendUserName(displayName, principalUID string) string {
	if len(displayName) > 32 {
		cut := 0
		for _, r := range displayName {
			if cut+len(string(r)) > 32 {
				break
			}
			cut += len(string(r))
		}
		displayName = displayName[:cut]
	}
	return displayName + "-" + lastSegment(principalUID)
}

func lastSegment(s string) string {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '-' {
			return s[i+1:]
		}
	}
	return s
}

// SyncUserPolicy 把 §5.3 策略写给一个映射用户(EnabledFolders = 库绑定
// 中 AllowedPrincipals 含该主体的集合;EnableContentDownloading 由注入
// 的产品权限面决定)。
func (s *Service) SyncUserPolicy(ctx context.Context, appInstanceUID, principalUID string) error {
	st, err := s.store.GetInstance(ctx, appInstanceUID)
	if err != nil {
		return err
	}
	mapping, err := s.store.GetUserMapping(ctx, appInstanceUID, principalUID)
	if err != nil {
		return err
	}
	libs, err := s.store.ListLibraryBindings(ctx, appInstanceUID)
	if err != nil {
		return err
	}
	allowed := []string{}
	for _, lib := range libs {
		for _, p := range lib.AllowedPrincipals {
			if p == principalUID {
				allowed = append(allowed, lib.JellyfinLibraryID)
				break
			}
		}
	}
	download := false
	if s.cfg.AllowDownload != nil {
		if download, err = s.cfg.AllowDownload(ctx, principalUID); err != nil {
			return err
		}
	}
	ctl, err := s.controlEndpoint(ctx, st)
	if err != nil {
		return err
	}
	return ctl.WriteMediaPolicy(ctx, mapping.BackendUserID, MediaPolicy{
		EnabledFolderIDs: allowed,
		AllowDownload:    download,
	})
}

// EstablishSession 执行 §5.4 全流程(initiate → authorize → authenticate
// → 绑定落库 + 读回)。code/secret 与目标用户全部由 nasd 内部生成与选
// 择(§5.4 逐字);Quick Connect 能力关闭 = typed drift 拒绝,绝不回退
// 管理员会话。
func (s *Service) EstablishSession(ctx context.Context, nasloSessionID, principalUID, displayName string) error {
	release, err := s.beginSessionOperation(nasloSessionID)
	if err != nil {
		return err
	}
	defer release()
	previous, previousErr := s.store.GetSessionBinding(ctx, nasloSessionID)
	if previousErr != nil && !isNotFound(previousErr) {
		return previousErr
	}
	journal := s.sessionJournal()
	if pending, err := journal.Get(ctx, nasloSessionID); err == nil {
		if pending.PrincipalUid != principalUID {
			return errs.E(errs.CodePermissionDenied, "pending credential change belongs to another principal")
		}
		return s.finishSessionRebind(ctx, pending)
	} else if !isNotFound(err) {
		return err
	}
	st, err := s.resolveInstance(ctx)
	if err != nil {
		return err
	}
	// 撤销使用权事实(§4.3:150 入口关闭):撤销后不得重建立会话(§11.2:
	// 308;恢复授权是未定义产品面,不做)。
	if err := s.revokedAccessGate(ctx, st.AppInstanceUID, principalUID); err != nil {
		return err
	}
	ctl, err := s.controlEndpoint(ctx, st)
	if err != nil {
		return err
	}
	enabled, err := ctl.QuickConnectEnabled(ctx)
	if err != nil {
		return err
	}
	if !enabled {
		return mediaErr(errs.CodeDependencyBlocked, stateConfigurationDrift,
			"jellyfin Quick Connect is disabled on the instance (configuration drift); re-enable it instead of falling back to an administrator session")
	}

	mapping, err := s.EnsureUser(ctx, nasloSessionID, principalUID, displayName)
	if err != nil {
		return err
	}

	baseURL, client, err := s.instanceBaseURLOf(ctx, st)
	if err != nil {
		return err
	}
	identity := sessionIdentity(s.cfg.Identity, st.AppInstanceUID, nasloSessionID)
	anon := userSession(baseURL, client, identity, "")
	code, secret, err := anon.QuickConnectInitiate(ctx)
	if err != nil {
		return err
	}
	change := sessionchange.Change{Kind: "jellyfin", SessionID: nasloSessionID, OperationUid: ids.NewUID("jsc-"), AppInstanceUid: st.AppInstanceUID, PrincipalUid: principalUID, BackendUserID: mapping.BackendUserID, NewRef: ids.NewUID(sessionDeviceRefPrefix), Phase: "LOGIN_STARTED", UpdatedAt: nowStamp(s.now())}
	if previousErr == nil {
		if previous.AppInstanceUID != st.AppInstanceUID || previous.PrincipalUID != principalUID {
			return errs.E(errs.CodePermissionDenied, "previous session binding identity differs")
		}
		change.OldRef = previous.BackendSessionRef
	}
	if err := journal.Start(ctx, change); err != nil {
		return s.sessionChangeUncertain(change, err)
	}
	// 目标用户 ID 来自映射表(§5.4:不接受浏览器指定其他用户)。
	key, err := s.cfg.Sealer.Open(ctx, st.ManagementSecretRef, PurposeManagement)
	if err != nil {
		return s.sessionChangeUncertain(change, err)
	}
	authorize := controlPlane(baseURL, client, identity, string(key))
	if err := authorize.QuickConnectAuthorize(ctx, code, mapping.BackendUserID); err != nil {
		return s.loginFailureAfterJournalStart(ctx, change, err)
	}
	auth, err := anon.AuthenticateWithQuickConnect(ctx, secret)
	if err != nil {
		return s.loginFailureAfterJournalStart(ctx, change, err)
	}
	if err := s.cfg.Sealer.Seal(ctx, change.NewRef, PurposeUserSession, []byte(auth.AccessToken)); err != nil {
		return s.sessionChangeUncertain(change, err)
	}
	if _, err := journal.Phase(ctx, change, "CREATED"); err != nil {
		return s.sessionChangeUncertain(change, err)
	}
	change.Phase = "CREATED"
	return s.finishSessionRebind(ctx, change)
}

// RevokeSession 撤销一个 naslo session 的后端 session(§4.3:调用方先
// 撤 naslo session,再关活动流,最后这里)。上游撤销应答凭据失效
// (backend_auth_invalid 词,上游 401 的归态)= 该后端 session 已失效,
// 同样视为撤销完成(幂等;绑定行摘除并读回缺席)。
func (s *Service) RevokeSession(ctx context.Context, nasloSessionID string) error {
	release, err := s.beginSessionOperation(nasloSessionID)
	if err != nil {
		return err
	}
	defer release()
	return s.revokeSessionChange(ctx, nasloSessionID)
}

// sessionIdentity derives a restart-stable opaque identity from the installation,
// app instance and internal session identifier (a token hash, never a bearer token).
func sessionIdentity(installation clientIdentity, instanceUID, sessionID string) clientIdentity {
	raw, _ := json.Marshal([]string{"naslo-jellyfin-session-v1", installation.DeviceID, instanceUID, sessionID})
	sum := sha256.Sum256(raw)
	installation.DeviceID = "naslo-session-" + hex.EncodeToString(sum[:])
	return installation
}

func legacyDeviceBindingError() error {
	return mediaErr(errs.CodeNotFound, stateMappingMissing,
		"jellyfin session uses a legacy shared device identity; establish an isolated session")
}

// isNotFound / isCode 是 typed 判定助手。
func isNotFound(err error) bool { return isCode(err, errs.CodeNotFound) }

func isCode(err error, code errs.Code) bool {
	var e *errs.Error
	if errors.As(err, &e) {
		return e.Code == code
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
