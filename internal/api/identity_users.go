package api

// identity_users.go — 本地用户发现与外部身份导入面(naslo-hm4.4;
// architecture.md §4.1/§6.1、02-requirements §7/§20)。三动词:
//
//	GET  /api/v1/identity/host-users                  观察(只读宿主账户,
//	                                                   includeSystem=true
//	                                                   才含系统账户——
//	                                                   「默认不出现在普通
//	                                                   用户列表,高级页面
//	                                                   可查看」)
//	GET  /api/v1/identity/host-users/import-suggestions 建议(普通用户候选
//	                                                   + 已导入标注;系统
//	                                                   账户永不出现)
//	POST /api/v1/identity/host-users/import           导入(显式动词;发现
//	                                                   ≠ 导入,导入永远
//	                                                   由用户决定——服务
//	                                                   端没有任何自动导入
//	                                                   路径,本面是唯一
//	                                                   入口)
//
// 授权:会话门 + 管理员门(audit.go 同款)。宿主账户枚举是系统管理事实,
// 非管理员 403;角色逐次读 principal_roles 不缓存(support/audit 同裁决)。
//
// 依赖方向(archtest (b)/(e),audit.go 同款):本文件只 import 标准库与
// internal/{errs,jsonx};域事实经消费者小接口(ExternalIdentitySurface)
// 进入,装配层(internal/assembly ExternalIdentityAdapter)投影域类型;
// typed 拒绝逐字透传(观察通道失效=INTERNAL,名字缺席=NOT_FOUND,系统
// 账户=UNSUPPORTED,重复导入=ALREADY_EXISTS,角色词汇=SCHEMA_INVALID),
// 错误一律 errs 信封(writeError);CSRF 由装配层既有 CSRFMiddleware 统一
// 包裹。

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	// MaxIdentityUsersBodyBytes 是导入请求体预算(通用 64 KiB 档)。
	MaxIdentityUsersBodyBytes = 64 << 10
	// MaxHostUserNameBytes 是导入名字的字节上限(Linux 登录名上限
	// LOGIN_NAME_MAX 256 的本面镜像;域侧仍有 trim/非空裁决,这里是形状
	// 边:一个不可能存在的宿主账户名在 schema 边拒绝,不进观察)。
	MaxHostUserNameBytes = 256
)

// Host user class vocabulary mirrors the domain's classes
// (identity.HostUserClassNormal/System;词汇单点在域,本面只持过滤/测试
// 用的镜像字面量,wire 上原样透传不改写)。
const (
	HostUserClassNormal = "NORMAL"
	HostUserClassSystem = "SYSTEM"
)

// HostUserView is one observed OS account (domain HostUser 的 wire 投影,
// 逐字段;class 是域的 NORMAL|SYSTEM 词汇,原样呈现,不改写)。
type HostUserView struct {
	Name  string `json:"name"`
	UID   int64  `json:"uid"`
	GID   int64  `json:"gid"`
	Home  string `json:"home,omitempty"`
	Shell string `json:"shell,omitempty"`
	Class string `json:"class"`
}

// ImportSuggestionView is one suggestion row (domain ImportSuggestion 投影):
// imported=true 的行不是建议,是「已导入」的观察事实(principalUid 指向
// 已导入主体);导入动作永远由用户显式发起。
type ImportSuggestionView struct {
	Name         string `json:"name"`
	UID          int64  `json:"uid"`
	GID          int64  `json:"gid"`
	Home         string `json:"home,omitempty"`
	Shell        string `json:"shell,omitempty"`
	Class        string `json:"class"`
	Imported     bool   `json:"imported"`
	PrincipalUID string `json:"principalUid,omitempty"`
}

// ImportedPrincipalView is the import verb's answer: the fresh principals
// row, field-for-field(createdAt 定宽 jsonx UTC)。source 恒 LINUX_LOCAL
// ——导入即登记为外部来源身份,不冒充 NAS-managed。
type ImportedPrincipalView struct {
	UID       string `json:"uid"`
	Source    string `json:"source"`
	Type      string `json:"type"`
	Name      string `json:"name"`
	State     string `json:"state"`
	CreatedAt string `json:"createdAt"`
}

// CoordinatedReauthEvidence is the split-deployment step-up evidence slot:
// the one-time ticket token, carried in the request body because the core's
// proxy strips X-Naslo-* headers before anything reaches the manager. The
// value shape is the X-Naslo-Reauth header token's (nasd 同词);operation/
// target/intent 不携带——它们在写入点被端点钉死或从动词自身字段投影
// (nasd 消费语义),客户端声称值不是可验输入。
type CoordinatedReauthEvidence struct {
	Ticket string `json:"ticket"`
}

// IdentityCoordinationImport is the split-form import leg (naslo-xhaq): the
// face relays the proxy-verified actor and the presented evidence; ticket
// verification, the domain write, and the one-time settlement happen at the
// coordination endpoint, whose typed answers flow back verbatim.
type IdentityCoordinationImport interface {
	ImportExternalUserCoordinated(ctx context.Context, actor SessionPrincipal, name, role, ticket string) (ImportedPrincipalView, error)
}

// ExternalUserImportIntent projects the import mutation's reauth intent: the
// canonical JSON of exactly the fields the verb executes. The nasd face
// binds decodeJSONCapture's raw body — byte-equal to this projection when
// no evidence field is present; the coordination endpoint binds this
// projection explicitly, so the split form's evidence field can neither
// leak into nor diverge from the authorized intent. role 空串省略:取票
// 侧构造同一投影(显式空串的取票意图在消费面答不匹配,typed 拒绝)。
func ExternalUserImportIntent(name, role string) ([]byte, error) {
	projection := map[string]any{"name": name}
	if role != "" {
		projection["role"] = role
	}
	return jsonx.CanonicalJSON(projection)
}

// ExternalIdentitySurface is the consumer-side view of the identity
// domain's discovery/import verbs(域 ObserveHostUsers 经
// PasswdFileSource、建议/导入经 ExternalUserImportSuggestions/
// ImportExternalUser 收窄)。typed refusals flow through verbatim.
type ExternalIdentitySurface interface {
	ObserveHostUsers(ctx context.Context) ([]HostUserView, error)
	ExternalUserImportSuggestions(ctx context.Context) ([]ImportSuggestionView, error)
	ImportExternalUser(ctx context.Context, name, role string) (ImportedPrincipalView, error)
}

// IdentityUsersDeps carries the injected surfaces; Surface/Sessions/
// Authorize are required (工程纪律 7:没有观察源的发现面不是可部署能力,
// 构造期拒绝组装)。Coordination 非 nil 时本面运行 split 部署形态:import
// 动词经协调通道转发票证据,验票与落地在对端 Core;nil = nasd 形态
// (票凭 X-Naslo-Reauth 头呈现,本地 surface 落地)。
type IdentityUsersDeps struct {
	Surface ExternalIdentitySurface
	// Sessions / Authorize:会话门 + 管理员门(audit.go 同款闭包;宿主
	// 账户枚举是管理事实,无管理员门的发现面在构造期拒绝)。
	Sessions  SessionResolver
	Authorize func(ctx context.Context, uid string) error
	Reauth    ReauthProtector
	// Coordination 是 split 形态的 import 通道(naslo-xhaq);nil = nasd。
	Coordination IdentityCoordinationImport
	Now          func() time.Time // nil = time.Now(测试注入)
}

// IdentityUsersService serves /api/v1/identity/host-users.
type IdentityUsersService struct {
	surface      ExternalIdentitySurface
	sessions     SessionResolver
	authorize    func(ctx context.Context, uid string) error
	reauth       ReauthProtector
	coordination IdentityCoordinationImport
	now          func() time.Time
}

// NewIdentityUsersService wires the discovery/import face.
func NewIdentityUsersService(deps IdentityUsersDeps) (*IdentityUsersService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: identity users requires an external identity surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: identity users requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: identity users requires an authorization gate")
	}
	if deps.Reauth == nil {
		return nil, errs.E(errs.CodeInternal, "api: identity users requires a reauthentication guard")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &IdentityUsersService{
		surface:      deps.Surface,
		sessions:     deps.Sessions,
		authorize:    deps.Authorize,
		reauth:       deps.Reauth,
		coordination: deps.Coordination,
		now:          now,
	}, nil
}

// Handler builds the routing. Go 的 method+path pattern 对其他方法答 405。
func (s *IdentityUsersService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "identity").withFallbackFace("setup")
	mux.Handle("GET /api/v1/identity/host-users", g.admin(contextAdmin(s.authorize), s.handleObserve))
	mux.Handle("GET /api/v1/identity/host-users/import-suggestions", g.admin(contextAdmin(s.authorize), s.handleSuggestions))
	mux.Handle("POST /api/v1/identity/host-users/import", g.admin(contextAdmin(s.authorize), s.handleImport))
	return mux
}

// handleObserve serves GET /api/v1/identity/host-users?includeSystem=.
// 系统账户默认不出现在普通列表(requirements §7):includeSystem=true 是
// 高级观察的显式选择;其它取值 422。响应按观察顺序呈现(passwd 文件序,
// 确定性)。
func (s *IdentityUsersService) handleObserve(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	includeSystem := false
	if v := r.URL.Query().Get("includeSystem"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"identity: includeSystem must be a boolean", "includeSystem", v))
			return
		}
		includeSystem = b
	}
	users, err := s.surface.ObserveHostUsers(r.Context())
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	out := make([]HostUserView, 0, len(users))
	for _, u := range users {
		if !includeSystem && u.Class == HostUserClassSystem {
			continue
		}
		out = append(out, u)
	}
	writeJSON(w, http.StatusOK, map[string][]HostUserView{"users": out})
}

// handleSuggestions serves GET /api/v1/identity/host-users/import-suggestions.
func (s *IdentityUsersService) handleSuggestions(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	suggestions, err := s.surface.ExternalUserImportSuggestions(r.Context())
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	if suggestions == nil {
		suggestions = []ImportSuggestionView{}
	}
	writeJSON(w, http.StatusOK, map[string][]ImportSuggestionView{"suggestions": suggestions})
}

// handleImport serves POST /api/v1/identity/host-users/import. 顺序:会话
// + 管理员门 → 传输形状(严格解码 + 预算)→ 形态分派(split 协调腿,naslo-
// xhaq:证据体位与转发,验票在对端)→ 字段 schema 边 → 域导入(域内:角色
// 词汇先于任何写入;写前重观察;系统账户/缺席 typed 拒绝)。
type importExternalUserRequest struct {
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
	// Reauth 是 split 形态的证据体位(nasd 形态证据走 X-Naslo-Reauth 头,
	// 本位必须缺席——被静默忽略的证据位会让客户端误以为守卫已被满足)。
	Reauth *CoordinatedReauthEvidence `json:"reauth,omitempty"`
}

func (s *IdentityUsersService) handleImport(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	var req importExternalUserRequest
	intent, ok := decodeJSONCapture(w, r, "identity", &req, MaxIdentityUsersBodyBytes)
	if !ok {
		return
	}
	if s.coordination != nil {
		s.handleCoordinatedImport(w, r, actor, req)
		return
	}
	if req.Reauth != nil {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"identity: the body reauth slot belongs to the coordinated deployment form; present the ticket via the X-Naslo-Reauth header"))
		return
	}
	if !HostUserNameWithin(req.Name) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"identity: name must be 1-256 bytes without control characters", "field", "name"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpIdentityAccountImport, req.Name, intent)
	if !ok {
		return
	}
	p, err := s.surface.ImportExternalUser(r.Context(), req.Name, req.Role)
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handleCoordinatedImport is the split-form import verb (naslo-xhaq): the
// schema edge answers with the nasd word, the evidence slot's absence
// answers with the header form's own PRECONDITION_REQUIRED word, and
// everything beyond that — ticket verification, the domain write, the
// one-time settlement — is the coordination endpoint's typed answer,
// relayed verbatim. 本面不复制验票语义:裁决权单点在对端。
func (s *IdentityUsersService) handleCoordinatedImport(w http.ResponseWriter, r *http.Request, actor SessionPrincipal, req importExternalUserRequest) {
	if !HostUserNameWithin(req.Name) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"identity: name must be 1-256 bytes without control characters", "field", "name"))
		return
	}
	if req.Reauth == nil {
		writeError(w, "setup", errs.E(errs.CodePreconditionRequired,
			"reauth: a fresh operation-bound authorization is required"))
		return
	}
	p, err := s.coordination.ImportExternalUserCoordinated(r.Context(), actor, req.Name, req.Role, req.Reauth.Ticket)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// HostUserNameWithin 是导入名字的 schema 边(非空、≤256 字节、无 ASCII
// 控制字符;auth.go loginFieldWithin 同一纪律的本面私有副本转正:同进程
// 的协调端点(contentcore service identity)消费同一边,nasd 面与协调面
// 同词同缘)。
func HostUserNameWithin(name string) bool {
	if name == "" || len(name) > MaxHostUserNameBytes {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < 0x20 || name[i] == 0x7f {
			return false
		}
	}
	return true
}
