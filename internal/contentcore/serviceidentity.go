package contentcore

// serviceidentity.go — identity 协调子树(/api/v1/service/identity,naslo-
// milm 读腿;naslo-xhaq 起 import 写腿经本子树落地):host-users 的观察/
// 建议两读腿与 import 写腿经服务令牌通道供给 Manager 的 host-users 面
// (face_identity.go)。§1.1:Linux 用户管理归 Manager,身份事实(principals
// /principal_roles)归 Core 库——观察源(/etc/passwd,宿主本地权威事实)、
// 主体交叉读与导入落库都在 Core 侧经既有域函数完成,Manager 经通道取投
// 影、转发步升证据,零业务复制(与 storageledger.go 同款纪律:全部是
// identity 域既有函数,本面只做传输投影)。
//
// 认证在服务门,授权语义 = 服务令牌对端进程(8rsl 同款裁决):终端用户的
// 管理角色由 Manager 侧门逐请求核验(host-users 面的 admin 门),Core 不
// 重复裁决角色;import 写腿的步升守卫不依赖角色转述——验票把协调请求的
// actor 绑到票属主与票会话属主,绕过 Manager 门的服务内调用同样过不了
// 验票。
//
// ── import 写腿的步升证据通道(naslo-xhaq,取代 milm 的缺席裁决)──────
//
// nasd 形态的 import 是 §12 敏感写:api 面先过 reauth 一次性票守卫,票
// 绑定(会话 token 哈希, 主体, 操作, 目标, 意图摘要)落 Core 的 reauth
// 台账,凭 X-Naslo-Reauth 头呈现。两进程形态的通道裁决:
//
//  1. 证据只单向走请求体。Core→Manager 代理的头卫生(managerproxy.go)剥
//     净一切 X-Naslo-*/Cookie——会话凭据永不出 Core;浏览器在请求体携带
//     票 token,代理逐字透传,Manager 经协调请求体转发,票只消费一次。
//  2. 意图摘要在写入点自验证。台账行的 IntentDigest 以「会话 token 的
//     持久哈希」为 HMAC 钥(naslo-xhaq 对 reauthIntentDigest 的 rekey 裁
//     决:nasd 面判定逐字等价——会话绑定本就由行内 SessionTokenHash 六字
//     段承担;钥料从不出库,持久哈希之外无人可算),写入点凭行即可重算
//     摘要:操作钉端点常量、目标取动词自身 name 字段、意图取动词字段的
//     规范投影(api.ExternalUserImportIntent)——客户端声称的 operation/
//     target/intent 不进通道,它们不是可验输入。
//  3. 会话腿按台账对账。呈现方是服务令牌对端进程,无会话 cookie 可解;
//     票会话必须 ACTIVE、在双生命周期窗内、且属主 = 协调请求的 actor
//     (auth.SessionStore.SessionAliveForPrincipal)。
//  4. 消费语义与 nasd 同款:六字段 ACTIVE→RESERVED(失配分支逐词同源)、
//     成功 → CONSUMED、可证无效应的 typed 拒绝 → CONSUMED + 逐字透传、
//     其余失败 → UNCERTAIN(留观,observe-before-retry)。审计与 nasd 面
//     同源:identity.ImportExternalUser 是唯一写入口,无第二套记账。
//
// ── 其余两条缺席裁决(milm 立,本票不触及)────────────────────────────
//
//  1. protocol accounts 的 PROTOCOL 供给腿(identity_protocol_credentials
//     出射)缺席。供给是多腿宿主效应编排(passdb establish → 控制面记账
//     → SMB 配置收敛 → 逐项读回,cmd/nasd(已退役,naslo-mht4)/protocol_accounts.go),其
//     SMB 渲染面在 Manager 按 lxg8 第 4 条继续诚实缺席——没有 SMB 面的
//     供给不服务任何人(lessons 原则 10:没有真实消费者不发明供给抽象);
//     供给腿随 SMB 协议面落地重新裁决,凭证出射/编排缝的安全设计自成票
//     (lxg8 第 3 条预留)。
//  2. support bundle 跨域收集缺席。窄合并(Manager 收本域 + 通道收 Core
//     域 + 出口合并)卡在档位维度:support.Builder 的 SourceFunc 不携带
//     level,RedactedField 的按档渲染是脱敏 choke 点——Core 侧预渲染
//     需要档位跨通道,而修复它要改 shared builder 契约;绕开它的三条
//     近路(固定档位碎片 / 整包文档字符串嵌入 / 档位盲合并)在来源引入
//     RedactedField 时全部 fail-open,或破坏「Build 是唯一合成点」。
//     干净合并随 support 契约的档位通道设计自成票。
//
// 端点(Manager 侧消费者:managercore 的 coreclient_identity.go):
//
//	GET /api/v1/service/identity/host-users            完整宿主观察
//	                                                    (含系统账户;列
//	                                                    表过滤是 Manager
//	                                                    api 面的呈现规
//	                                                    则,通道给全量
//	                                                    ——surface 契约
//	                                                    无参数)
//	GET /api/v1/service/identity/host-users/import-suggestions
//	                                                    导入建议(域
//	                                                    ExternalUserImport
//	                                                    Suggestions:普
//	                                                    通类宿主用户 +
//	                                                    已导入标注)
//	POST /api/v1/service/identity/host-users/import    导入落地(服务令
//	                                                    牌门 → 验票 →
//	                                                    域 ImportExternal
//	                                                    User → 一次性结
//	                                                    算;审计与 nasd
//	                                                    面同源)
//	GET /api/v1/service/identity/principal-unix-binding
//	                                                    单主体 Unix 绑定
//	                                                    窄查询(naslo-
//	                                                    u9m6c:Manager
//	                                                    SMB 账号出射面的
//	                                                    目标资格核验读腿
//	                                                    ——出射请求自带的
//	                                                    unixName/uid/gid
//	                                                    不得被信任,Manager
//	                                                    经本端点对台账独立
//	                                                    核验;只读,零身份
//	                                                    写)

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// newServiceCoordinationFace 组合服务令牌门下的协调子树(naslo-milm 的组
// 合点):服务门原是单消费者直挂(storage 台账面),本票起按子树前缀分派
// storage/identity 两面。naslo-ca0d 起 storage 面带 Manager 接线(链动词
// 的宿主腿客户端),由装配侧构造好传入——构造失败在装配处 fail-closed。
// storage 子树行为零变化:两面各自的 mux 仍按全路径 method+path 精确分
// 派,父 mux 只按前缀路由(无尾斜径的精确登记保住了既有 404 词形,不引
// 入 301 重定向);未登记前缀照旧落 Go mux 的兜底 404。后续同族协调面在
// 此加一行前缀分派,不再各造门。reauth 是 identity 写腿的验票权威
// (naslo-xhaq;nil 恒为装配缺席,端点 typed 拒绝)。
func newServiceCoordinationFace(db *sqlite.DB, storageFace http.Handler, identitySource identity.HostUserSource, reauth *api.ReauthService) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/v1/service/storage", storageFace)
	mux.Handle("/api/v1/service/storage/", storageFace)
	mux.Handle("/api/v1/service/identity", newServiceIdentityFace(db, identitySource, reauth))
	mux.Handle("/api/v1/service/identity/", newServiceIdentityFace(db, identitySource, reauth))
	// 协调验票面(naslo-ipkw7.1,servicereauth.go):Manager 进程执行的敏感
	// 写面在自己的进程里落地,票的验票权威(台账/会话存续/摘要重算)留在
	// 这里——reserve 置 RESERVED,settle 按结局消费或挂起。
	mux.Handle("/api/v1/service/reauth", newServiceReauthFace(reauth))
	mux.Handle("/api/v1/service/reauth/", newServiceReauthFace(reauth))
	return mux
}

// newServiceIdentityFace 构造 identity 协调子树。source 是宿主观察源注入
// 缝:nil = 生产观察源(identity.PasswdFileSource,读 /etc/passwd——Core
// 与 Manager 同宿主,passwd(5) 是宿主本地权威事实,ExternalIdentityAdapter
// 的 source 收敛同款缺席纪律)。reauth 是 import 写腿的验票权威
// (naslo-xhaq):nil 不是静默缺席,端点 typed INTERNAL 拒绝(工程纪律 7:
// 能拒绝的能力位不允许静默放行)。路由用 method+path 精确分派。
func newServiceIdentityFace(db *sqlite.DB, source identity.HostUserSource, reauth *api.ReauthService) http.Handler {
	if source == nil {
		source = identity.PasswdFileSource{}
	}
	h := &serviceIdentityFace{db: db, source: source, reauth: reauth}
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/service/identity/host-users", http.HandlerFunc(h.observeHostUsers))
	mux.Handle("GET /api/v1/service/identity/host-users/import-suggestions", http.HandlerFunc(h.importSuggestions))
	mux.Handle("POST /api/v1/service/identity/host-users/import", http.HandlerFunc(h.importHostUser))
	mux.Handle("GET /api/v1/service/identity/principal-unix-binding", http.HandlerFunc(h.principalUnixBinding))
	return mux
}

// serviceIdentityFace 实现 identity 协调子树(消费侧形状与 api 面一致,
// wire 复用 api.HostUserView/api.ImportSuggestionView/api.ImportedPrincipal
// View——两侧二进制同构建,词形同源,storageledger 的同款裁决)。
type serviceIdentityFace struct {
	db     *sqlite.DB
	source identity.HostUserSource
	reauth *api.ReauthService
}

// observeHostUsers serves GET /api/v1/service/identity/host-users:完整宿
// 主观察(含系统账户)。域 ObserveHostUsers 的 typed 拒绝(证据通道失效
// = INTERNAL)逐字透传;列表过滤(includeSystem)是 Manager api 面的呈现
// 规则,通道给全量。
func (h *serviceIdentityFace) observeHostUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.source.ObserveHostUsers(r.Context())
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	out := make([]api.HostUserView, 0, len(users))
	for _, u := range users {
		out = append(out, projectServiceHostUser(u))
	}
	writeLedgerJSON(w, http.StatusOK, map[string]any{"users": out})
}

// importSuggestions serves GET /api/v1/service/identity/host-users/import-
// suggestions:域 ExternalUserImportSuggestions(观察 + principals 交叉,
// 建议面零写)。typed 拒绝逐字透传。
func (h *serviceIdentityFace) importSuggestions(w http.ResponseWriter, r *http.Request) {
	suggestions, err := identity.ExternalUserImportSuggestions(r.Context(), h.db, h.source)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	out := make([]api.ImportSuggestionView, 0, len(suggestions))
	for _, s := range suggestions {
		out = append(out, api.ImportSuggestionView{
			Name:         s.User.Name,
			UID:          s.User.UID,
			GID:          s.User.GID,
			Home:         s.User.Home,
			Shell:        s.User.Shell,
			Class:        s.User.Class,
			Imported:     s.Imported,
			PrincipalUID: s.PrincipalUID,
		})
	}
	writeLedgerJSON(w, http.StatusOK, map[string]any{"suggestions": out})
}

// serviceCoordinatedImportRequest 是 import 写腿的协调请求体(naslo-xhaq):
// actorUid 是 Manager 门核验后的身份契约主体事实(信任根 = 服务令牌门;
// 绑定裁决在验票——actor 必须是票属主且票会话属主,转述错误过不了验票);
// reauth.ticket 是浏览器经请求体单向携带的一次性票 token。operation/
// target/intent 不携带:端点钉操作常量(nasd 面把常量传守卫的同款语义)、
// 目标 = 动词自身的 name 字段、意图 = 动词字段的规范投影,详见文件头。
type serviceCoordinatedImportRequest struct {
	ActorUID string `json:"actorUid"`
	Name     string `json:"name"`
	Role     string `json:"role,omitempty"`
	Reauth   *struct {
		Ticket string `json:"ticket"`
	} `json:"reauth,omitempty"`
}

// importHostUser serves POST /api/v1/service/identity/host-users/import:
// 形状边(nasd 同词)→ 一次性验票+预订 → 域 ImportExternalUser(nasd 面的
// 唯一写入口,审计同源)→ 结算语义与 nasd 逐词同款(成功 CONSUMED;可证
// 无效应的 typed 拒绝 CONSUMED+逐字透传;其余 UNCERTAIN 留观)。票 token
// 是已呈现凭据:错误信封与日志不带票形值。
func (h *serviceIdentityFace) importHostUser(w http.ResponseWriter, r *http.Request) {
	if h.reauth == nil {
		writeManagerProxyError(w, errs.E(errs.CodeInternal,
			"identity: the coordination import endpoint requires the reauth authority (mounting bug)"))
		return
	}
	var req serviceCoordinatedImportRequest
	if !decodeServiceJSON(w, r, &req, api.MaxIdentityUsersBodyBytes) {
		return
	}
	if req.ActorUID == "" || len(req.ActorUID) > 128 {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"identity: the coordination actor is required (1-128 bytes)", "field", "actorUid"))
		return
	}
	if !api.HostUserNameWithin(req.Name) {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"identity: name must be 1-256 bytes without control characters", "field", "name"))
		return
	}
	ticket := ""
	if req.Reauth != nil {
		ticket = req.Reauth.Ticket
	}
	intent, err := api.ExternalUserImportIntent(req.Name, req.Role)
	if err != nil {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"identity: the import intent could not be canonicalized"))
		return
	}
	reservation, err := h.reauth.ReserveCoordinatedReauth(r.Context(), req.ActorUID, ticket,
		api.ReauthOpIdentityAccountImport, req.Name, intent)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	p, err := identity.ImportExternalUser(r.Context(), h.db, h.source, req.Name, req.Role)
	if err != nil {
		if settleErr := h.reauth.SettleCoordinatedError(r.Context(), reservation, err); settleErr != nil {
			writeManagerProxyError(w, asTypedErr(settleErr))
			return
		}
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	if err := h.reauth.SettleCoordinatedSuccess(r.Context(), reservation); err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, projectServiceImportedPrincipal(p))
}

// principalUnixBinding serves GET /api/v1/service/identity/principal-unix-
// binding?principal=<uid>(naslo-u9m6c):单主体的台账 Unix 绑定窄查询——
// Manager 的 SMB 账号出射面在铸造 passdb 凭据前经本端点独立核验出射目标
// (裁决:目标资格 = 台账内受管协议主体,出射请求自带的 unixName/uid/gid
// 是不可信的调用方转述)。本端点是纯只读投影:主体存在性(getPrincipal)
// 与绑定行(GetProtocolUnixBinding)都从 Core 库经既有域函数读出,缺席
// typed NOT_FOUND 逐字透传(主体不在台账、主体在台账而无绑定行,同折算
// ——两者都不具备铸凭据资格);查询失败 typed 上抛,绝不带半个答案。
// 应答不携带主体类别/状态:资格判定锚在绑定行本身(principals↔绑定的
// 不变量由域写入口保证:只有 PROTOCOL 主体能有绑定行;后续已导入宿主主体
// 走同一绑定事实,无需本面特判)。
func (h *serviceIdentityFace) principalUnixBinding(w http.ResponseWriter, r *http.Request) {
	principal := strings.TrimSpace(r.URL.Query().Get("principal"))
	if principal == "" || len(principal) > 128 {
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"identity: the principal unix binding query requires a principal uid (1-128 bytes)", "field", "principal"))
		return
	}
	p, err := identity.GetPrincipal(r.Context(), h.db, principal)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	b, err := identity.GetProtocolUnixBinding(r.Context(), h.db, principal)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, map[string]any{
		"principalUid": p.UID,
		"unixName":     b.UnixName,
		"unixUid":      b.UnixUID,
		"unixGid":      b.UnixGID,
	})
}

// decodeServiceJSON 是协调子树的传输形状门(与 api 面 decodeJSONCapture 同
// 纪律:Content-Type 门、字节预算、严格解码;DecodeStrict 的拒绝是 typed
// SCHEMA_INVALID,信封逐字透传)。ok=false 时应答已写。
func decodeServiceJSON(w http.ResponseWriter, r *http.Request, v any, budget int) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		writeManagerProxyError(w, errs.E(errs.CodeUnsupportedMediaType,
			"identity: request body must be application/json"))
		return false
	}
	body, err := readBoundedBody(r, budget)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return false
	}
	if err := jsonx.DecodeStrict(body, v); err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return false
	}
	return true
}

func readBoundedBody(r *http.Request, budget int) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, int64(budget)+1))
	if err != nil {
		return nil, errs.E(errs.CodeMalformedBody, "identity: request body unreadable")
	}
	if len(body) > budget {
		return nil, errs.E(errs.CodePayloadTooLarge,
			"identity: request body exceeds the limit", "limitBytes", strconv.Itoa(budget))
	}
	return body, nil
}

// projectServiceImportedPrincipal 是域 Principal → api.ImportedPrincipalView
// 的逐字段投影(时间戳 jsonx 定宽 UTC;assembly 的 ImportedPrincipalViewOf
// 同形,不跨包引装配)。
func projectServiceImportedPrincipal(p identity.Principal) api.ImportedPrincipalView {
	return api.ImportedPrincipalView{
		UID: p.UID, Source: p.Source, Type: p.Type,
		Name: p.Name, State: p.State, CreatedAt: jsonx.FormatTime(p.CreatedAt),
	}
}

// projectServiceHostUser 是域 HostUser → api.HostUserView 的逐字段投影
// (class 词汇原样透传不改写;与 assembly 的 api 面投影同形,不跨包引私
// 有)。
func projectServiceHostUser(u identity.HostUser) api.HostUserView {
	return api.HostUserView{
		Name: u.Name, UID: u.UID, GID: u.GID,
		Home: u.Home, Shell: u.Shell, Class: u.Class,
	}
}
