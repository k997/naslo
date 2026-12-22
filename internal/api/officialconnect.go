package api

// officialconnect.go — 官方集成的外部既有实例连接面(naslo-l52m,README
// §4.1 路径 a):专用 admin 路由 POST /api/v1/integrations/{kind}/connect。
//
// 【产品位置(与 officialapps.go 的安装面并列,不重合)】§4.1 有两条产品
// 路径:(a) 连接用户已经运行的实例——不要求 Docker、Manager 或重建现有
// 数据,验证实例身份/版本/契约后用调用方供给的管理员凭据换长期管理
// key,零初始化写入;(b) Manager 编排的托管安装(officialapps.go,
// naslo-27se)。本面是 (a) 的 HTTP 入口:会话门 → admin 角色门 → 请求
// 形状门(次序即语义,catalog.go/officialapps.go 同款),编排在 Core 侧
// 的两个集成包(消费者侧小接口 OfficialConnectSurface 由 contentcore
// 装配传真身;typed 拒绝逐字透传)。
//
// 请求 {"baseUrl":"...","username":"...","password":"..."};应答 201
// {"instance":{...OfficialConnectView...}}。wire 的 username 对两个集成
// 同形——上游词汇差异(Jellyfin 按 username 认证、Immich 按 email 认证)
// 在装配投影层逐字翻译,不在 wire 上发明第二套字段,也不把上游 DTO 泄
// 漏到产品层(§7.3)。
//
// 安全纪律:
//   - password 只进上游请求体:不进日志、不落库、不进任何错误消息或
//     details——本面的形状门拒绝只带字段名,编排面的 typed 拒绝逐字透传
//     但域动词从不把凭据写进错误(两个集成包 connect.go 的凭据纪律逐字);
//   - 请求/应答形状不含密封引用:OfficialConnectView 只有实例行登记事实
//     (uid/基址/版本/契约),管理 key 的密封引用与 bootstrap 引用不出
//     包(§8.1:客户端看不到任何上游 token 或管理 key);
//   - 已登记(任一集成实例行在场)= 域动词的 typed ALREADY_EXISTS 逐字
//     透传(恰好一个实例策略,两条产品路径互相挡)。
//
// 依赖方向(bundle.go/catalog.go/officialapps.go 同款,archtest 规则
// (b)/(e)):api 不 import 业务领域;编排事实经本文件的消费者侧小接口
// 进入,视图是本文件的投影类型。

import (
	"context"
	"net/http"
	"strings"
	"time"

	"naslo/internal/errs"
)

// MaxOfficialConnectBodyBytes 是连接请求体的预算(baseUrl/username/
// password 三个字段)。
const MaxOfficialConnectBodyBytes = 16 << 10

// OfficialConnectRequest 是连接请求的投影(操作员供给的连接意图:基址 +
// 该实例上的管理员凭据)。
type OfficialConnectRequest struct {
	BaseURL  string
	Username string
	Password string
}

// OfficialConnectView 是连接结果的实例投影(实例行登记事实,字段与
// officialapps.go 的 OfficialInstanceView 一一对应;无密封引用、无凭据)。
type OfficialConnectView struct {
	AppInstanceUID    string `json:"appInstanceUid"`
	BaseURL           string `json:"baseUrl"`
	BackendVersion    string `json:"backendVersion"`
	SupportedContract string `json:"supportedContract"`
}

// OfficialConnectSurface 是连接面的消费者侧小接口(装配从集成服务的
// ConnectExternalInstance 动词投影;typed 拒绝逐字透传)。actorID 不
// 在签名里:域动词不记 actor,连接事实以实例行与审计域的既有入口为准,
// 不预造无消费者的参数(纪律 10)。office 三动词(naslo-wsgw7)与
// jellyfin/immich 的 connect 同面:同一个 integrations 命名空间,同一
// admin 门;凭据词汇不同(共享 JWT 密钥,没有账号可换 key)。
type OfficialConnectSurface interface {
	ConnectJellyfin(ctx context.Context, req OfficialConnectRequest) (OfficialConnectView, error)
	ConnectImmich(ctx context.Context, req OfficialConnectRequest) (OfficialConnectView, error)
	// ConnectOnlyOffice 连接独立部署的 DS(探测三证后登记);
	// DisconnectOnlyOffice 摘除登记(缺席 = typed NOT_FOUND);
	// OnlyOfficeStatus 回答连接状态(未连接 = connected:false,不是错误)。
	ConnectOnlyOffice(ctx context.Context, req OfficeConnectRequest) (OfficeConnectView, error)
	DisconnectOnlyOffice(ctx context.Context) error
	OnlyOfficeStatus(ctx context.Context) (OfficeStatusView, error)
}

// OfficeConnectRequest 是 DS 连接请求的投影(操作员供给的连接意图:
// DS 基址 + 共享 JWT 密钥 + 可选的 DS→Naslo 基址)。JWTSecret 只进
// 上游密封面与探测请求——不进日志、不落库(明文)、不进任何错误
// 消息或 details(§8,jellyfin 的 password 同纪律)。
type OfficeConnectRequest struct {
	BaseURL         string
	JWTSecret       string
	CallbackBaseURL string
}

// OfficeConnectView 是连接结果的实例投影(实例行登记事实;无密封引用、
// 无密钥——§8.1 客户端看不到任何密钥材料)。
type OfficeConnectView struct {
	AppInstanceUID    string `json:"appInstanceUid"`
	BaseURL           string `json:"baseUrl"`
	CallbackBaseURL   string `json:"callbackBaseUrl"`
	BackendVersion    string `json:"backendVersion"`
	SupportedContract string `json:"supportedContract"`
}

// OfficeStatusView 是 GET status 的应答(设置面据此画连接态/断开按钮;
// connected:false 时 instance 缺席——诚实的缺席,不是占位对象)。
type OfficeStatusView struct {
	Connected bool               `json:"connected"`
	Instance  *OfficeConnectView `json:"instance,omitempty"`
}

// OfficialConnectAuthorizer 是连接管理写面的授权门(t80:仅 NAS Admin;
// 与 apps/catalog 的管理门同宽)。
type OfficialConnectAuthorizer func(principal SessionPrincipal) error

// OfficialConnectDeps 是装配注入面。三项全部必填——缺会话门、连接面或
// 管理角色门的连接面不允许存在(fail-open 禁止,原则 7)。
type OfficialConnectDeps struct {
	Surface   OfficialConnectSurface
	Sessions  SessionResolver
	Authorize OfficialConnectAuthorizer
	Now       func() time.Time // nil → time.Now
}

// OfficialConnectService 服务 /api/v1/integrations/{kind}/connect。
type OfficialConnectService struct {
	surface   OfficialConnectSurface
	sessions  SessionResolver
	authorize OfficialConnectAuthorizer
	now       func() time.Time
}

// NewOfficialConnectService 接线外部实例连接面。
func NewOfficialConnectService(deps OfficialConnectDeps) (*OfficialConnectService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: official integrations connect requires a connect surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: official integrations connect requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: official integrations connect requires an admin authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &OfficialConnectService{surface: deps.Surface, sessions: deps.Sessions,
		authorize: deps.Authorize, now: now}, nil
}

// Handler 构建本面路由(方法+路径模式让未注册方法一律 405)。会话门 →
// 角色门在路由注册期钉死("次序即语义")。
func (s *OfficialConnectService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "integrations")
	mux.Handle("POST /api/v1/integrations/jellyfin/connect", g.admin(principalAdmin(s.authorize), s.handleConnectJellyfin))
	mux.Handle("POST /api/v1/integrations/immich/connect", g.admin(principalAdmin(s.authorize), s.handleConnectImmich))
	// ONLYOFFICE DS(naslo-wsgw7):connect/disconnect/status 同面同门
	// (管理写面;status 也是 admin——设置面的 office 段只对 admin 画)。
	mux.Handle("POST /api/v1/integrations/onlyoffice/connect", g.admin(principalAdmin(s.authorize), s.handleConnectOnlyOffice))
	mux.Handle("POST /api/v1/integrations/onlyoffice/disconnect", g.admin(principalAdmin(s.authorize), s.handleDisconnectOnlyOffice))
	mux.Handle("GET /api/v1/integrations/onlyoffice/status", g.admin(principalAdmin(s.authorize), s.handleOnlyOfficeStatus))
	return mux
}

// officialConnectRequestBody 是 wire 形状(username 对两个集成同形;上游
// 词汇差异在装配投影层翻译)。
type officialConnectRequestBody struct {
	BaseURL  string `json:"baseUrl"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// officialConnectResponse 是连接应答(实例投影;与官方安装面/服务登记
// 窄面同键)。
type officialConnectResponse struct {
	Instance OfficialConnectView `json:"instance"`
}

// handleConnectJellyfin / handleConnectImmich:顺序即语义(会话门 → 角色
// 门在路由注册期钉死)→ 请求体严格解码 → 形状门(必填三字段,拒绝只带
// 字段名)→ 连接面(typed 拒绝逐字透传)→ 201 投影。
func (s *OfficialConnectService) handleConnectJellyfin(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	req, ok := decodeOfficialConnect(w, r)
	if !ok {
		return
	}
	view, err := s.surface.ConnectJellyfin(r.Context(), req)
	if err != nil {
		writeError(w, "integrations", err)
		return
	}
	writeJSON(w, http.StatusCreated, officialConnectResponse{Instance: view})
}

func (s *OfficialConnectService) handleConnectImmich(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	req, ok := decodeOfficialConnect(w, r)
	if !ok {
		return
	}
	view, err := s.surface.ConnectImmich(r.Context(), req)
	if err != nil {
		writeError(w, "integrations", err)
		return
	}
	writeJSON(w, http.StatusCreated, officialConnectResponse{Instance: view})
}

// decodeOfficialConnect 严格解码(unknown field/重复键=422)并做必填形状
// 门(域词汇逐字同向兜底,域层仍是权威)。拒绝只带字段名——password 是
// 凭据,绝不进错误信封的任何位置(§8);值由域动词与上游裁决。
func decodeOfficialConnect(w http.ResponseWriter, r *http.Request) (OfficialConnectRequest, bool) {
	var body officialConnectRequestBody
	if !decodeJSON(w, r, "integrations", &body, MaxOfficialConnectBodyBytes) {
		return OfficialConnectRequest{}, false
	}
	switch {
	case strings.TrimSpace(body.BaseURL) == "":
		writeError(w, "integrations", errs.E(errs.CodeSchemaInvalid,
			"integrations: connect requires the instance base url", "field", "baseUrl"))
		return OfficialConnectRequest{}, false
	case strings.TrimSpace(body.Username) == "":
		writeError(w, "integrations", errs.E(errs.CodeSchemaInvalid,
			"integrations: connect requires the instance account", "field", "username"))
		return OfficialConnectRequest{}, false
	case body.Password == "":
		writeError(w, "integrations", errs.E(errs.CodeSchemaInvalid,
			"integrations: connect requires the instance account password", "field", "password"))
		return OfficialConnectRequest{}, false
	}
	return OfficialConnectRequest{BaseURL: body.BaseURL, Username: body.Username, Password: body.Password}, true
}

// --- ONLYOFFICE DS (naslo-wsgw7) ---------------------------------------------

// onlyOfficeConnectRequestBody 是 DS 连接请求的 wire 形状(没有账号
// 词汇——DS 的凭据是共享 JWT 密钥;callbackBaseUrl 可选,空 = 会话期
// 按请求 Host 推导)。
type onlyOfficeConnectRequestBody struct {
	BaseURL         string `json:"baseUrl"`
	JWTSecret       string `json:"jwtSecret"`
	CallbackBaseURL string `json:"callbackBaseUrl,omitempty"`
}

// officeConnectResponse 是连接应答(实例投影,与 jellyfin/immich 的
// connect 应答同键形)。
type officeConnectResponse struct {
	Instance OfficeConnectView `json:"instance"`
}

// officeDisconnectResponse 是断开应答(显式终态;写后必观察的读回
// 投影:行已删 = connected:false)。
type officeDisconnectResponse struct {
	Connected bool `json:"connected"`
}

func (s *OfficialConnectService) handleConnectOnlyOffice(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	var body onlyOfficeConnectRequestBody
	if !decodeJSON(w, r, "integrations", &body, MaxOfficialConnectBodyBytes) {
		return
	}
	switch {
	case strings.TrimSpace(body.BaseURL) == "":
		writeError(w, "integrations", errs.E(errs.CodeSchemaInvalid,
			"integrations: connect requires the document server base url", "field", "baseUrl"))
		return
	case body.JWTSecret == "":
		// 密钥是凭据:拒绝只带字段名,值不出现在任何错误里(§8)。
		writeError(w, "integrations", errs.E(errs.CodeSchemaInvalid,
			"integrations: connect requires the shared JWT secret", "field", "jwtSecret"))
		return
	}
	view, err := s.surface.ConnectOnlyOffice(r.Context(), OfficeConnectRequest{
		BaseURL:         body.BaseURL,
		JWTSecret:       body.JWTSecret,
		CallbackBaseURL: body.CallbackBaseURL,
	})
	if err != nil {
		writeError(w, "integrations", err)
		return
	}
	writeJSON(w, http.StatusCreated, officeConnectResponse{Instance: view})
}

func (s *OfficialConnectService) handleDisconnectOnlyOffice(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	if err := s.surface.DisconnectOnlyOffice(r.Context()); err != nil {
		writeError(w, "integrations", err)
		return
	}
	writeJSON(w, http.StatusOK, officeDisconnectResponse{Connected: false})
}

func (s *OfficialConnectService) handleOnlyOfficeStatus(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.surface.OnlyOfficeStatus(r.Context())
	if err != nil {
		writeError(w, "integrations", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
