// service.go — Immich 深度集成编排面(§6.3 实例登记编排
// InitializeInstance 与登记态的消费侧解析、§6.4 用户开通与映射、§6.5
// 用户 session 建立/撤销、Photos 数据面的 session 化包装)。与 jellyfin
// 深度集成同款布局,逐字沿用其纪律、不共享其代码(README §12:一个官
// 方集成 = 一个目录)。
//
// 请求边界(README §2.1 逐字):每个请求按"解析 naslo session → 校验主
// 体 → 解析稳定后端用户映射 → 获取该 session 的后端 session → 调用受支
// 持的上游 API → 转换最小 DTO"处理;不接受请求方提交的后端用户 ID /
// token / 任意 upstream URL 决定访问主体。
//
// 实例解析:Photos 产品路由不带 app id(§6.15/专题总览 §7.2),本服务按
// "恰好一个已登记实例"解析(0 个 = mapping_missing;多于 1 个 = typed
// 冲突,产品需要显式多实例选择时再扩面,不为想象中的需求预建)。
//
// 凭据分层(§2.2/§6.3-§6.5):管理 key(x-api-key)仅控制面(libraries/
// backup/用户开通);映射普通用户密码密封落库(§6.5 登录凭据,与 Jellyfin
// 的"密码即弃"是两条不同开通路径);用户 session accessToken 按 naslo
// session 逐会话密封落库。401/403 不用管理凭据自动重试(README §8)。
package immich

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	immich "naslo/integrations/immich"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/integrations/sessionchange"
)

const maxCachedUserTokens = 128

// ServiceConfig 是装配注入面(全字段 fail-closed:缺任一在构造期拒绝,
// 原则 7)。
type ServiceConfig struct {
	// DB 是协调状态持久面(v031 表)。
	DB ControlDB
	// Sealer 是凭据密封面(identity secret store 的适配,cmd 装配)。
	Sealer CredentialSealer
	// BaseURL 解析一个应用实例的可达基址(装配层从 .env 的 IMMICH_PORT
	// 组装;本包不读 apps 域)。
	BaseURL func(ctx context.Context, appInstanceUID string) (string, *http.Client, error)
	// Now 测试注入;nil = time.Now。
	Now func() time.Time
}

// Service 是深度集成的唯一编排入口。
type Service struct {
	cfg        ServiceConfig
	store      *Store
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
		return nil, errs.E(errs.CodeInternal, "immich: service requires a control db")
	case cfg.Sealer == nil:
		return nil, errs.E(errs.CodeInternal, "immich: service requires a credential sealer")
	case cfg.BaseURL == nil:
		return nil, errs.E(errs.CodeInternal, "immich: service requires an instance base url resolver")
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
	return s, nil
}

// instanceBaseURLOf 以一个已读出的实例状态解析可达基址与客户端(naslo-
// 27se;与 jellyfin 深度集成同款裁决、各自实现):实例行登记的 base_url
// 非空即用(Manager 安装的官方应用其 compose env 在 Manager 数据目录,
// Core 的 BaseURL 解析器读 Core DataDir/apps-compose 不可见——实例行
// 是唯一事实源);为空回落装配注入的 cfg.BaseURL(compose env 兜底,
// harness 路径行为不变)。
func (s *Service) instanceBaseURLOf(ctx context.Context, st InstanceState) (string, *http.Client, error) {
	if st.BaseURL != "" {
		return st.BaseURL, instanceHTTPClient(), nil
	}
	return s.cfg.BaseURL(ctx, st.AppInstanceUID)
}

// instanceBaseURL 按 appInstanceUID 解析可达基址(change 记录只带 UID
// 的形状):先读实例行取登记的 base_url,行缺席/基址为空时回落装配解析
// 器;行不可读是证据失效,typed 上抛而不是当作没有基址(纪律 5)。
func (s *Service) instanceBaseURL(ctx context.Context, appInstanceUID string) (string, *http.Client, error) {
	st, err := s.store.GetInstance(ctx, appInstanceUID)
	if err != nil {
		if !isNotFound(err) {
			return "", nil, err
		}
		return s.cfg.BaseURL(ctx, appInstanceUID)
	}
	return s.instanceBaseURLOf(ctx, st)
}

// instanceHTTPClient 是实例行登记基址时的出站客户端形状(与 jellyfin
// contract.go 的 newHTTPClient 同族:30s 墙钟 + 不跟随重定向——上游
// 3xx 不得成为绕过 naslo 的路径)。
func instanceHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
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
			"immich instance base url must be an absolute http(s) URL", "baseUrl", trimmed)
	case u.Scheme != "http" && u.Scheme != "https":
		return "", errs.E(errs.CodeSchemaInvalid,
			"immich instance base url scheme must be http or https", "baseUrl", trimmed)
	}
	return strings.TrimRight(trimmed, "/"), nil
}

// resolveInstance 解析"唯一已登记实例"(§6.15 路由不带 app id)。
func (s *Service) resolveInstance(ctx context.Context) (InstanceState, error) {
	list, err := s.store.ListInstances(ctx)
	if err != nil {
		return InstanceState{}, err
	}
	switch len(list) {
	case 0:
		return InstanceState{}, errs.E(errs.CodeNotFound,
			"no immich integration instance is registered; install the app first",
			photosErrorKey, photosMappingMissing)
	case 1:
		return list[0], nil
	default:
		return InstanceState{}, errs.E(errs.CodeAlreadyExists,
			"the photos product requires exactly one registered immich instance",
			"registered", itoa(len(list)))
	}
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

// sessionContext 是一个 naslo session 的完整后端事实(实例/映射/基址/
// 明文 token)。
type sessionContext struct {
	instance InstanceState
	mapping  UserMapping
	baseURL  string
	client   *http.Client
	token    string
}

// SessionAuth 是 API 装配层从 naslo 会话门逐请求解析出的会话事实
// (naslo-b7nf):SessionID 定位绑定行;PrincipalUID 与绑定行主体交叉
// 比对(§7 应用专用入口逐请求复验)——绑定行只应由 EstablishSession
// 以同会话身份写入,任何未来写入路径出错或 DB 手改使两者不一致时数据
// 面 typed 拒绝,不静默按绑定行主体服务。jellyfin 集成同款纪律(其
// ticket 路径 gateway.ServeResource 亦显式比对主体)。两字段必填:调用
// 面(API 会话门)恒解析二者,缺席是装配错误,fail-closed。
type SessionAuth struct {
	SessionID    string
	PrincipalUID string
}

// sessionContextOf 解析一个 naslo session 的后端事实(§6.5:绑定缺席 =
// mapping_missing 的 typed NOT_FOUND——"还没有照片后端 session"是诚实缺
// 席;绑定指向其他实例 = 陈旧绑定,typed 拒绝)。
func (s *Service) sessionContextOf(ctx context.Context, auth SessionAuth) (sessionContext, error) {
	if auth.SessionID == "" || auth.PrincipalUID == "" {
		return sessionContext{}, errs.E(errs.CodeInternal, "immich: photos calls require a naslo session with its principal")
	}
	instance, err := s.resolveInstance(ctx)
	if err != nil {
		return sessionContext{}, err
	}
	binding, err := s.store.GetSessionBinding(ctx, auth.SessionID)
	if err != nil {
		return sessionContext{}, err
	}
	if binding.AppInstanceUID != instance.AppInstanceUID {
		return sessionContext{}, errs.E(errs.CodeNotFound,
			"this naslo session is bound to a different immich instance; establish the session again",
			photosErrorKey, photosMappingMissing)
	}
	// naslo-b7nf:绑定行主体必须与会话门解析的主体一致(纵深防御,与
	// jellyfin 数据面同形);不一致 = 绑定行陈旧/手改/未来写入路径出错,
	// typed PERMISSION_DENIED,绝不按绑定行主体静默服务。
	if binding.PrincipalUID != auth.PrincipalUID {
		return sessionContext{}, errs.E(errs.CodePermissionDenied,
			"immich: photos session binding belongs to another principal; refused",
			photosErrorKey, photosPermissionDenied)
	}
	// 撤销使用权门(README §4.3:150):事实命中即拒(§9 permission_denied);
	// 未撤销是正常路径,只判命中。
	if err := s.rejectIfAccessRevoked(ctx, binding.AppInstanceUID, binding.PrincipalUID); err != nil {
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
		instance: instance, mapping: mapping,
		baseURL: baseURL, client: client, token: token,
	}, nil
}

// streamClient 派生流式面客户端:装配解析的基址客户端带 JSON 面墙钟
// 预算,而原图/视频/上传是长传输(§11.4)——流式面克隆并摘除墙钟,ctx
// 取消仍逐请求传播(net/http 的 Cancel/Close 行为不变)。
func streamClient(c *http.Client) *http.Client {
	if c == nil {
		return nil
	}
	s := *c
	s.Timeout = 0
	s.CheckRedirect = c.CheckRedirect
	return &s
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

// managementKey 取管理面凭据端(实例状态 → 基址 + 密封的管理 key;§6.12
// libraries 与 §6.14 备份是控制面,owner 显式选择不是映射用户的数据面)。
func (s *Service) managementEndpoint(ctx context.Context) (string, *http.Client, string, error) {
	st, err := s.resolveInstance(ctx)
	if err != nil {
		return "", nil, "", err
	}
	baseURL, client, err := s.instanceBaseURLOf(ctx, st)
	if err != nil {
		return "", nil, "", err
	}
	keyRaw, err := s.cfg.Sealer.Open(ctx, st.ManagementSecretRef, PurposeManagement)
	if err != nil {
		return "", nil, "", err
	}
	return baseURL, client, string(keyRaw), nil
}

// immichAdminEmail / immichAdminName 是 §6.3 初始化管理员声明的内部标识
// (策展事实:email 用 naslo-system@users.invalid 形状的内部标识,不是
// Naslo 人类身份;它只满足上游唯一登录,稳定关联恒在登记行)。
const (
	immichAdminEmail = "naslo-system@users.invalid"
	immichAdminName  = "Naslo System"
)

// InitializeInstance 执行 §6.3(仅未初始化实例;写后读回)。返回登记的
// 实例状态;初始化管理员密码与 scoped 管理 key 已密封落库。与 jellyfin
// 的 InitializeInstance(service.go 同名方法)同形、各自实现,不共享代码
// (README §12):
//
//	版本契约探针(ServerVersion + JudgeContract)→ §6.3 初始化门观测
//	(isInitialized 必须为 false;README §4.1:已初始化或外部导入实例
//	不得执行初始化写入,门在调用面)→ AdminSignUp → 写后观察(门读回
//	true)→ Login(管理员 session,钉 IsAdmin)→ CreateAPIKey(最小权
//	限集 ManagementPermissions,§6.3 不默认 all)→ 密封落库
//	(PurposeBootstrap/PurposeManagement)→ PutInstance(基线 =
//	InitialSetupBaseline(),ConfigFingerprint = 实测指纹)。
//
// 三态如实(原则 4):任何一步失败 typed 上抛;上游已受的写入不回滚——
// AdminSignUp 之后失败 = 后端已初始化而 Naslo 未登记,重跑在 §6.3 门
// typed ALREADY_EXISTS 收口(确定性失败不盲重试,原则 6),恢复走显式
// 受控重开通,不自动重建。
//
// baseURL 是调用方显式给出的实例可达基址(naslo-27se:Manager 安装的
// 官方应用经 Core 窄面把 Manager 数据目录里的发布端口带进来——Core 的
// compose env 解析器看不见它):非空 = 校验形状(绝对 http(s))后使用并
// 登记进实例行;空 = 回落装配注入的 cfg.BaseURL(既有行为)。
// 恰好一个实例策略按"行存在性"裁决(naslo-l52m connect-existing 起,
// 与 jellyfin 深度集成同形):连接路径(connect.go)登记的实例行键与
// apps 行的 UID 不同(外部实例没有 apps 行),若这里只查本
// appInstanceUID,「先连接外部实例、再安装托管实例」会静默产生第二份
// 登记——resolveInstance 随即以"恰好一个实例"拒绝全部 Photos 产品
// 路由,且没有任何产品路径摘除整行,是楔死。按行存在性拒绝使两条路
// 径互相挡住:任一路径已登记,另一条 typed ALREADY_EXISTS(读错误
// fail-closed 上抛,证据不可读 ≠ 未登记)。
func (s *Service) InitializeInstance(ctx context.Context, appInstanceUID, baseURL string) (InstanceState, error) {
	list, err := s.store.ListInstances(ctx)
	if err != nil {
		return InstanceState{}, err
	}
	if len(list) > 0 {
		return InstanceState{}, errs.E(errs.CodeAlreadyExists,
			"an immich integration instance is already registered; initialization runs once",
			"registered", itoa(len(list)))
	}
	// 登记值与本次解析值分离:只有调用方显式给出的基址进实例行(空 =
	// 行不记基址,后续寻址回落装配解析器——harness/存量路径行为不变)。
	registeredBaseURL, err := validateInstanceBaseURL(baseURL)
	if err != nil {
		return InstanceState{}, err
	}
	resolvedBaseURL, client := registeredBaseURL, instanceHTTPClient()
	if registeredBaseURL == "" {
		resolvedBaseURL, client, err = s.cfg.BaseURL(ctx, appInstanceUID)
		if err != nil {
			return InstanceState{}, err
		}
	}

	// §6.1 先读版本:契约线外(跨线/一切 prerelease)typed 拒绝
	// (README §10.1 fail-closed),绝不在契约外上游执行初始化写入。
	v, err := immich.ServerVersion(ctx, client, resolvedBaseURL)
	if err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}
	if err := immich.JudgeContract(v); err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}

	// §6.3 初始化门:只有未初始化实例可执行初始化写入(策展客户端不代替
	// 判断,门是调用方的职责——init.go AdminSignUp 头注逐字)。
	cfgObs, err := immich.ObserveServerConfig(ctx, client, resolvedBaseURL)
	if err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}
	if cfgObs.IsInitialized {
		return InstanceState{}, errs.E(errs.CodeAlreadyExists,
			"immich instance already reports an initialized admin (setup gate closed before registration); initialization runs once on an instance naslo created",
			"observed", "isInitialized=true")
	}

	bootstrap, err := RandomSecret()
	if err != nil {
		return InstanceState{}, err
	}
	if err := immich.AdminSignUp(ctx, client, resolvedBaseURL, immich.AdminSignUpInput{
		Email:    immichAdminEmail,
		Password: bootstrap,
		Name:     immichAdminName,
	}); err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}
	// 写后必观察(原则 1):signup 2xx 不是初始化完成的证据,门读回 true
	// 才是;读回仍 false = 上游受了写而门未动(契约异常),拒绝登记一个
	// 未被观察到的初始化。
	observed, err := immich.ObserveServerConfig(ctx, client, resolvedBaseURL)
	if err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}
	if !observed.IsInitialized {
		return InstanceState{}, errs.E(errs.CodeDependencyBlocked,
			"immich admin sign-up was accepted but the setup gate still reports uninitialized; refusing to register an initialization that is not observed")
	}

	// 临时管理员 session → 长期 scoped 管理 key(§6.3;此后控制面不再依
	// 赖管理员密码)。管理员身份钉定:非 admin 应答是契约形状漂移。
	admin, err := immich.Login(ctx, client, resolvedBaseURL, immichAdminEmail, bootstrap)
	if err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}
	if !admin.IsAdmin {
		return InstanceState{}, errs.E(errs.CodeDependencyBlocked,
			"immich admin login answered a non-admin user (not the pinned contract shape)",
			photosErrorKey, photosBackendContractMismatch)
	}
	key, err := immich.CreateAPIKey(ctx, client, resolvedBaseURL, admin.AccessToken,
		"naslo", immich.ManagementPermissions)
	if err != nil {
		return InstanceState{}, photosUpstreamError(err)
	}

	// 密封落库(不同凭据层不同 purpose/引用,§2.2;jellyfin 同款取舍:
	// PutInstance 失败留下的孤儿密封是微小垃圾)。
	mgmtRef := ids.NewUID("sec-")
	bootRef := ids.NewUID("sec-")
	if err := s.cfg.Sealer.Seal(ctx, mgmtRef, PurposeManagement, []byte(key)); err != nil {
		return InstanceState{}, err
	}
	if err := s.cfg.Sealer.Seal(ctx, bootRef, PurposeBootstrap, []byte(bootstrap)); err != nil {
		return InstanceState{}, err
	}
	now := nowStamp(s.now())
	// 登记即 ConfigFingerprint 的生产写点:naslo 铸造的初始化管理员 UUID
	// 是本实例可观测的稳定身份(本次初始化创建、随实例库存活),指纹 =
	// 契约/版本/身份(§6.3 setup 门是 drift 主判点,EstablishSession 消
	// 费;jellyfin 的 fingerprint 同形、各自实现)。
	st, err := s.store.PutInstance(ctx, InstanceState{
		AppInstanceUID:      appInstanceUID,
		BackendInstanceID:   admin.UserID,
		BackendVersion:      v.String(),
		SupportedContract:   immich.SupportedContract,
		ManagementSecretRef: mgmtRef,
		BootstrapSecretRef:  bootRef,
		AllowSetupBaseline:  InitialSetupBaseline(),
		ConfigFingerprint:   fingerprint(v, admin.UserID),
		BaseURL:             registeredBaseURL,
		CreatedAt:           now,
		UpdatedAt:           now,
	})
	if err != nil {
		return InstanceState{}, err
	}
	return st, nil
}

// DeregisterInstance 是 InitializeInstance 的逆动词(naslo-z7qd;与
// jellyfin 深度集成同款、各自实现不共享代码):官方应用被卸载时停止对外
// 声明该集成实例(摘实例行 + 销毁它铸出的两个密封凭据信封,机制见
// store.DeleteInstance)。
//
// 为什么必须是显式动词:实例行是能力面的事实源(探针"是否已登记"、
// Photos 产品面解析唯一实例都读它)。只拆容器不摘行 = 能力探针仍报已
// 登记,数据面继续朝一个已拆除的容器寻址——卸载因此必须"先停止声明、
// 再停止管理应用"(次序裁决在 Manager 编排面,face_officialapps.go)。
//
// 行缺席 = typed NOT_FOUND(逐字透传给 Manager):这是"该实例本未登记"的
// 诚实事实,不是可静默吞掉的空操作——Manager 侧按目标态(未声明)已达成
// 收敛,重进不死局。上游不接触:本动词只动 Core 侧协调状态,不调用
// Immich 上游(容器可能已被拆,连接层失败不是本动词的输入)。
func (s *Service) DeregisterInstance(ctx context.Context, appInstanceUID string) error {
	if _, err := s.store.GetInstance(ctx, appInstanceUID); err != nil {
		return err
	}
	return s.store.DeleteInstance(ctx, appInstanceUID)
}

// RandomSecret 是高熵随机口令材料(32 字节 hex;初始化面自用。与
// jellyfin 的同名助手同形、各自实现,不共享代码)。产物在策展口令文法
// (A-Za-z0-9,≥16 字节)内,AdminSignUp 的准入放行。
func RandomSecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", errs.E(errs.CodeInternal, fmt.Sprintf("immich: random secret: %v", err))
	}
	return hex.EncodeToString(raw), nil
}

// fingerprint 是初始化完成面的观察指纹(契约/版本/管理员身份;信息性
// 基线,drift 主判点在 §6.3 setup 门,不在本指纹的逐字节比对)。
func fingerprint(v immich.Version, adminUserID string) string {
	return immich.SupportedContract + "/" + v.String() + "/" + adminUserID
}

// backendEmail 铸造映射用户的内部登录标识(§6.4:只满足上游唯一登录,
// 不是 Naslo 人类身份主键;稳定关联恒在映射表)。

// backendDisplayName 组装后端显示名:显示名按 rune 截到 32(naslo-nszl,
// 字节切片会把多字节 UTF-8 从中间拆开产生非法用户名),再拼主体尾段。
func backendDisplayName(displayName, principalUID string) string {
	name := displayName
	if runes := []rune(name); len(runes) > 32 {
		name = string(runes[:32])
	}
	return name + "-" + lastSegment(principalUID)
}
func backendEmail(principalUID string) string {
	return "naslo-" + principalUID + "@users.invalid"
}

// backendStorageLabel 铸造稳定短 ID(§6.4:storageLabel = 稳定短 ID;
// 取主体 UID 的末段,词法 [A-Za-z0-9_-] 随 UID 文法天然成立)。
func backendStorageLabel(principalUID string) string {
	return "naslo-" + lastSegment(principalUID)
}

func lastSegment(s string) string {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '-' {
			return s[i+1:]
		}
	}
	return s
}

// EnsureUser 确保一个 principal 的映射 Immich 普通用户(§6.4;幂等):
// 创建用户(随机口令,§6.4 逐字)→ 口令密封落库(PurposeUserPassword——
// 与 Jellyfin 的关键差异:§6.5 登录依赖可开封的口令,不是丢弃材料)→
// 映射行写后读回。管理面凭据是 scoped 管理 key(x-api-key,轮 1 实钉)。
//
// 半途失败恢复(naslo-c4yr):上游 CreateUserWithKey 成功而 Seal/
// PutUserMapping 失败(或进程死)时,上游已有该内部 email 的用户而本地
// 无映射——旧行为下重试以确定 email 再建,撞上游 email 唯一约束
// (v3.2.4 钉死 400 "Email is not available")确定性失败,无产品路径恢
// 复。恢复语义:映射缺席时先按内部 email 观测上游(searchUsersAdmin
// 全量 + 精确匹配),发现孤儿 = 失败侧口令材料已丢失(未密封),以管理
// 面重置口令到新的随机材料(v3.2.4 updateUserAdmin 部分更新)→ 重新密
// 封 → 映射收敛;未发现 = 正常创建路径。admin 用户占住内部 email 不是
// 供给孤儿,typed 拒绝接管(诚实降级;admin 口令重置越权)。
//
// 三态结果:上游用户已建立而本地映射未落 = typed OPERATION_UNCERTAIN
// (operation_uncertain;证据进 details)——重试收敛,不是楔死;探针/
// 上游面的失败保持原生 typed 码(确定性失败不盲重试,原则 6)。
func (s *Service) EnsureUser(ctx context.Context, principalUID, displayName string) (UserMapping, error) {
	if principalUID == "" {
		return UserMapping{}, errs.E(errs.CodeInternal, "immich: user provisioning requires a principal uid")
	}
	st, err := s.resolveInstance(ctx)
	if err != nil {
		return UserMapping{}, err
	}
	if existing, err := s.store.GetUserMapping(ctx, st.AppInstanceUID, principalUID); err == nil {
		return existing, nil
	} else if !isNotFound(err) {
		return UserMapping{}, err
	}
	// 供给互斥门(naslo-c4yr):恢复路径含上游口令重置,重叠供给交错会使
	// 密封口令与上游口令脱钩;重叠 = 确定的零副作用拒绝。
	release, err := s.beginUserProvisioning(st.AppInstanceUID, principalUID)
	if err != nil {
		return UserMapping{}, err
	}
	defer release()
	// 门后复查:被拒的重叠供给重入时,先行的供给可能已收敛映射。
	if existing, err := s.store.GetUserMapping(ctx, st.AppInstanceUID, principalUID); err == nil {
		return existing, nil
	} else if !isNotFound(err) {
		return UserMapping{}, err
	}
	baseURL, client, apiKey, err := s.managementEndpoint(ctx)
	if err != nil {
		return UserMapping{}, err
	}
	email := backendEmail(principalUID)
	name := backendDisplayName(displayName, principalUID)
	pw := ids.NewHex(12) // 24 hex 字符:A-Za-z0-9 文法内,≥16 字节下限

	// 恢复探测:上游是否已有本 principal 的供给孤儿。
	users, err := immich.SearchAdminUsersWithKey(ctx, client, baseURL, apiKey)
	if err != nil {
		return UserMapping{}, photosUpstreamError(err)
	}
	if orphan, found := adminUserByEmail(users, email); found {
		return s.adoptProvisionedUser(ctx, st.AppInstanceUID, principalUID, orphan, baseURL, client, apiKey, name, pw)
	}

	user, err := immich.CreateUserWithKey(ctx, client, baseURL, apiKey, immich.CreateUserInput{
		Email:        email,
		Password:     pw,
		Name:         name,
		StorageLabel: backendStorageLabel(principalUID),
	})
	if err != nil {
		return UserMapping{}, photosUpstreamError(err)
	}
	return s.sealAndMapUser(ctx, st.AppInstanceUID, principalUID, user, pw, "create")
}

// adminUserByEmail 在观测集上按内部 email 精确匹配(上游无 email 过滤
// 参数;精确串是我们的生成物,不做大小写折叠——折叠会把变体 email 的
// 外部用户拉进接管面)。
func adminUserByEmail(users []immich.ImmichUser, email string) (immich.ImmichUser, bool) {
	for _, u := range users {
		if u.Email == email {
			return u, true
		}
	}
	return immich.ImmichUser{}, false
}

// adoptProvisionedUser 收敛一个供给孤儿(naslo-c4yr):admin 面重置口令
// 到新随机材料(名字/标签一并收敛到当前策展形状;部分更新只动提交字段)
// → 密封 → 映射写后读回。上游重置失败 = 原生 typed 上抛(映射仍缺、孤
// 儿仍在,状态可恢复;不盲重试);重置后本地失败 = OPERATION_UNCERTAIN
// (重试再探测再收敛,幂等)。
func (s *Service) adoptProvisionedUser(ctx context.Context, appInstanceUID, principalUID string,
	orphan immich.ImmichUser, baseURL string, client *http.Client, apiKey, name, pw string) (UserMapping, error) {
	if orphan.IsAdmin {
		return UserMapping{}, errs.E(errs.CodeAlreadyExists,
			"the immich internal email for this principal is occupied by an admin user; refusing to adopt it (manual resolution required)",
			"principalUid", principalUID, "backendEmail", orphan.Email, "backendUserID", orphan.ID)
	}
	user, err := immich.UpdateUserWithKey(ctx, client, baseURL, apiKey, orphan.ID, immich.AdminUserUpdate{
		Password:             pw,
		Name:                 name,
		StorageLabel:         backendStorageLabel(principalUID),
		ShouldChangePassword: false,
	})
	if err != nil {
		return UserMapping{}, photosUpstreamError(err)
	}
	return s.sealAndMapUser(ctx, appInstanceUID, principalUID, user, pw, "adopt")
}

// sealAndMapUser 是供给的收敛尾段(创建/接管共用):口令密封落库 → 映射
// 行写后读回(PutUserMapping 内建;原则 1)。此时上游用户已存在——本地
// 失败不是"什么都没发生",是 OPERATION_UNCERTAIN:上游副作用在、Naslo
// 侧未建立,重试按 email 探测收敛(EnsureUser 头注);失败遗留的密封行
// 是微小垃圾(与 InitializeInstance 的孤儿密封同款取舍)。
func (s *Service) sealAndMapUser(ctx context.Context, appInstanceUID, principalUID string, user immich.ImmichUser, pw, leg string) (UserMapping, error) {
	ref := ids.NewUID("sec-")
	if err := s.cfg.Sealer.Seal(ctx, ref, PurposeUserPassword, []byte(pw)); err != nil {
		return UserMapping{}, provisioningUncertainError(principalUID, user, leg, "seal")
	}
	m, err := s.store.PutUserMapping(ctx, UserMapping{
		AppInstanceUID:    appInstanceUID,
		PrincipalUID:      principalUID,
		BackendUserID:     user.ID,
		BackendEmail:      user.Email,
		BackendName:       user.Name,
		PasswordSecretRef: ref,
		UpdatedAt:         nowStamp(s.now()),
	})
	if err != nil {
		return UserMapping{}, provisioningUncertainError(principalUID, user, leg, "mapping")
	}
	return m, nil
}

// provisioningUncertainError 钉三态语义的 UNCERTAIN 腿:上游用户事实与
// 失败阶段进 details,消息明说恢复路径(重试收敛),不报告"失败且无副
// 作用"也不报告成功。
func provisioningUncertainError(principalUID string, user immich.ImmichUser, leg, stage string) error {
	return errs.E(errs.CodeOperationUncertain,
		"immich user provisioning is incomplete: the backend user exists but the naslo mapping is not established; retry converges (probe by internal email, reset the backend password, rewrite the mapping)",
		photosErrorKey, photosOperationUncertain,
		"principalUid", principalUID, "backendUserID", user.ID, "backendEmail", user.Email,
		"leg", leg, "stage", stage)
}

// EstablishSession 以映射口令登录 Immich 并把 accessToken 绑定当前
// naslo session(§6.5 逐字:每个 Naslo session 独立登录;绑定密封落库,
// 明文不落盘)。重绑在持久过渡记录中保留旧、新引用，先验证新凭据，
// 再注销并观察旧凭据失效，最后条件发布并读回绑定。
//
// 登录前先做 §6.3 基线运行时比对(naslo-6xx.13;README §4.4 fail-closed):
// 无凭据契约探针观测初始化门,与登记 setup 基线在域面裁决(baseline.go
// SetupGateDrift)。closed 登记基线下实测门重开 = 后端被重置/换库/指向
// 别一实例 → typed configuration_drift,映射暂停待显式重开通——绝不把
// 重置后端折算成 backend_auth_invalid 诱导盲目重试,也绝不继续对失去
// 登记身份的后端发放 session。探针本身不可达/形状漂移按观测如实 typed
// 拒绝(证据读不到就不继续,原则 5)。恢复窗口(登记基线 open)预期门
// 未就绪,不作此判。
func (s *Service) EstablishSession(ctx context.Context, nasloSessionID, principalUID string) error {
	release, err := s.beginSessionOperation(nasloSessionID)
	if err != nil {
		return err
	}
	defer release()
	if nasloSessionID == "" || principalUID == "" {
		return errs.E(errs.CodeInternal, "immich: session establishment requires a naslo session and principal")
	}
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
	// 撤销使用权门(README §4.3:150):已撤销不得重新建立 session(恢复
	// 授权是未定义产品面,不做)。
	if err := s.rejectIfAccessRevoked(ctx, st.AppInstanceUID, principalUID); err != nil {
		return err
	}
	mapping, err := s.store.GetUserMapping(ctx, st.AppInstanceUID, principalUID)
	if err != nil {
		return err
	}
	baseURL, client, err := s.instanceBaseURLOf(ctx, st)
	if err != nil {
		return err
	}
	// §6.3 基线运行时比对(jellyfin EstablishSession 的 Quick Connect 能
	// 力门同位:观测登录前提依赖的实例状态,偏离登记基线即 typed drift
	// 拒绝,不共享其代码)。
	serverCfg, err := immich.ObserveServerConfig(ctx, client, baseURL)
	if err != nil {
		return photosUpstreamError(err)
	}
	if SetupGateDrift(st.AllowSetupBaseline, serverCfg.IsInitialized) {
		return errs.E(errs.CodeDependencyBlocked,
			"immich instance is not the initialized instance on record (setup gate re-opened against the closed baseline); the stored mapping is paused pending explicit re-onboarding",
			photosErrorKey, photosConfigurationDrift,
			"observed", "isInitialized=false", "recorded", st.AllowSetupBaseline)
	}
	pwRaw, err := s.cfg.Sealer.Open(ctx, mapping.PasswordSecretRef, PurposeUserPassword)
	if err != nil {
		return err
	}
	change := sessionchange.Change{Kind: "immich", SessionID: nasloSessionID, OperationUid: ids.NewUID("isc-"), AppInstanceUid: st.AppInstanceUID, PrincipalUid: principalUID, BackendUserID: mapping.BackendUserID, NewRef: ids.NewUID("sec-"), Phase: "LOGIN_STARTED", UpdatedAt: nowStamp(s.now())}
	if previousErr == nil {
		if previous.AppInstanceUID != st.AppInstanceUID || previous.PrincipalUID != principalUID {
			return errs.E(errs.CodePermissionDenied, "previous session binding identity differs")
		}
		change.OldRef = previous.BackendSessionRef
	}
	if err := journal.Start(ctx, change); err != nil {
		return s.sessionChangeUncertain(change, err)
	}
	sess, err := immich.Login(ctx, client, baseURL, mapping.BackendEmail, string(pwRaw))
	if err != nil {
		if isUnauthorized(err) || isCode(err, errs.CodePermissionDenied) || isCode(err, errs.CodeSchemaInvalid) {
			if clearErr := journal.Complete(ctx, change); clearErr != nil {
				return s.sessionChangeUncertain(change, clearErr)
			}
			return photosUpstreamError(err)
		}
		return s.sessionChangeUncertain(change, err)
	}
	if err := s.cfg.Sealer.Seal(ctx, change.NewRef, PurposeUserSession, []byte(sess.AccessToken)); err != nil {
		return s.sessionChangeUncertain(change, err)
	}
	if _, err := journal.Phase(ctx, change, "CREATED"); err != nil {
		return s.sessionChangeUncertain(change, err)
	}
	change.Phase = "CREATED"
	return s.finishSessionRebind(ctx, change)
}

// RevokeSession 撤销一个 naslo session 的后端 session(§6.5:登出当前
// session;上游 401 = 该后端 session 已失效,同样视为撤销完成,幂等;绑
// 定行摘除并读回缺席)。其余设备的撤销是 RevokeAllSessions 的调用方职
// 责(用户禁用腿,§6.5)。
func (s *Service) RevokeSession(ctx context.Context, nasloSessionID string) error {
	release, err := s.beginSessionOperation(nasloSessionID)
	if err != nil {
		return err
	}
	defer release()
	return s.revokeSessionChange(ctx, nasloSessionID)
}

// isNotFound / isUnauthorized 是 typed 判定助手(jellyfin 同款)。
func isNotFound(err error) bool { return isCode(err, errs.CodeNotFound) }

func isUnauthorized(err error) bool { return isCode(err, errs.CodeUnauthorized) }

func isCode(err error, code errs.Code) bool {
	var e *errs.Error
	if errors.As(err, &e) {
		return e.Code == code
	}
	return false
}
