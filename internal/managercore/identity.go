package managercore

// identity.go — Manager 的身份契约(naslo-cztn Phase 2 本 Phase 核心,
// architecture.md §1.1 裁决):Manager 不装 identity 域、不持有用户库,
// 请求认证 = 服务令牌 + Core 注入的身份头。三件套:
//
//  1. serviceTokenGate(唯一入口门):校验 X-Naslo-Service-Token
//     (subtle.ConstantTimeCompare;缺失/不匹配 → typed 401)→ 解析
//     X-Naslo-Actor-UID + X-Naslo-Actor-Role(词形门:UID 非空有界,Role
//     ∈ identity 域产品角色词 ADMIN/USER)→ 铸造一次性合成 cookie →
//     放行。门剥净请求携带的一切既有 Cookie:Core 会话 cookie(bearer
//     凭据)与客户端任意 cookie 都不进 Manager 的 api 面。
//
//  2. actorSessionResolver(api.SessionResolver):既有 api.XxxService 的
//     .session/.admin 注册腿读 naslo_session cookie 调 ResolveSession——
//     本解析器只认门铸造的合成 cookie(带 HMAC,密钥=服务令牌;重放窗
//     30s,门与解析同一请求内完成,窗口只挡跨请求重放),验签后返回
//     SessionPrincipal{UID, Name: 角色词}。伪造的 cookie 在签名处死:
//     不知道服务令牌就铸不出合法值——即使未来有路由被错误地挂到门外,
//     解析器也不成为提权通道(fail-closed,纵深防御)。
//
//  3. 授权门适配器(ctx 形/principal 形两族):既有服务的 Authorize 缝在
//     nasd 里读 principal_roles 行;Manager 库没有用户事实(空表),角色
//     事实的唯一来源是 Core 核验后注入的头——经门进 ctx(两族共用同一
//     事实,不猜)。
//
// Name 位承载角色词的裁决:SessionPrincipal{Name} 在 Manager 挂载的全部
// 面(status/build/host/logs/native/network/certs/apps/selftest)只作主体
// 事实传递、从不序列化进应答(nasd 同款投影纪律),用它携带角色词让
// principal 形(无 ctx)的授权缝也能读到逐请求角色;若未来有面把
// Name 投影进 JSON,把该面改用 ctx 形适配器(角色词不是显示名)。

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// 身份契约头(contentcore/managerproxy.go 同词钉住;任一侧改词=契约破坏)。
const (
	serviceTokenHeader = "X-Naslo-Service-Token"
	actorUIDHeader     = "X-Naslo-Actor-UID"
	actorRoleHeader    = "X-Naslo-Actor-Role"
)

// actorCookieShape 词钉住合成 cookie 的代次:解析器只认本词头,老代次/
// 异形状一律 typed 401(显式拒绝,不猜兼容)。
const actorCookieShape = "mgr-actor-v1"

// actorCookieMaxAge 是合成 cookie 的重放窗:门铸造 → 解析器消费在同一请
// 求内完成(微秒级),30s 只挡「把 cookie 拿去另一次请求重放」;老于窗的
// 合法值也拒绝(时钟回拨的重放面按最坏情况算)。
const actorCookieMaxAge = 30 * time.Second

// actorUIDMaxBytes 是注入 UID 的形状上界(防御面:头不是无界存储)。
const actorUIDMaxBytes = 128

// serviceTokenGate 是 Manager API 面的唯一入口门(fail-closed:门后才是
// 既有服务的 sessionGate/adminGate 腿,它们消费门铸造的合成 cookie)。
type serviceTokenGate struct {
	token    string
	resolver *actorSessionResolver
	next     http.Handler
}

// writeTypedError 渲染 typed 错误信封(managercore 不能用 api 包的私有
// writeJSON;信封形状与 internal/api/respond.go 同形)。
func writeTypedError(w http.ResponseWriter, face string, e *errs.Error) {
	if e == nil {
		e = errs.E(errs.CodeInternal, face+": internal error")
	}
	data, err := jsonx.CanonicalJSON(e.Envelope())
	if err != nil {
		http.Error(w, `{"error":{"code":"INTERNAL","message":"response encoding failed"}}`,
			http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.Code.HTTPStatus())
	_, _ = w.Write(data)
}

// ServeHTTP:令牌门(常量时间比较)→ 身份头形状门 → 合成 cookie 铸造 →
// ctx 携带主体 → 放行。
func (g *serviceTokenGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 恒时间比较:比较长度差异本身不让提前退出泄露信息(subtle 对等长
	// 比较;长度不等直接拒绝——服务令牌是部署配置,长度不是秘密)。
	present := r.Header.Get(serviceTokenHeader)
	if present == "" ||
		subtle.ConstantTimeCompare([]byte(present), []byte(g.token)) != 1 {
		writeTypedError(w, "manager", errs.E(errs.CodeUnauthorized,
			"manager: a valid service token is required (requests reach the manager only through the core's proxy)"))
		return
	}
	uid := strings.TrimSpace(r.Header.Get(actorUIDHeader))
	if uid == "" || len(uid) > actorUIDMaxBytes || strings.ContainsAny(uid, "\x00\r\n") {
		writeTypedError(w, "manager", errs.E(errs.CodeUnauthorized,
			"manager: the actor identity header is missing or malformed"))
		return
	}
	role := strings.TrimSpace(r.Header.Get(actorRoleHeader))
	switch role {
	case identity.RoleAdmin, identity.RoleUser:
	default:
		writeTypedError(w, "manager", errs.E(errs.CodeUnauthorized,
			"manager: the actor role header is missing or outside the vocabulary",
			"role", role))
		return
	}
	// 铸造一次性合成 cookie 并剥净一切既有 Cookie:Manager 的 api 面只看
	// 得见门铸造的这一枚。
	cookie, err := g.resolver.mint(uid, role, time.Now())
	if err != nil {
		writeTypedError(w, "manager", errs.E(errs.CodeInternal,
			"manager: actor cookie minting failed"))
		return
	}
	r.Header.Set("Cookie", api.SessionCookieName+"="+cookie)
	ctx := context.WithValue(r.Context(), actorContextKey{}, managerActor{UID: uid, Role: role})
	g.next.ServeHTTP(w, r.WithContext(ctx))
}

// managerActor 是门核验后的主体事实。
type managerActor struct {
	UID  string
	Role string
}

type actorContextKey struct{}

// actorFromContext 读门核验的主体(门后恒在场;缺席是装配 bug——拒绝,
// 不给空主体继续)。
func actorFromContext(ctx context.Context) (managerActor, error) {
	actor, ok := ctx.Value(actorContextKey{}).(managerActor)
	if !ok || actor.UID == "" || actor.Role == "" {
		return managerActor{}, errs.E(errs.CodeInternal,
			"manager: the request reached a manager face without a verified actor (mounting bug: the face is outside the service token gate)")
	}
	return actor, nil
}

// actorSessionResolver 实现 api.SessionResolver:只认门铸造的合成 cookie。
type actorSessionResolver struct {
	token []byte
}

var _ api.SessionResolver = (*actorSessionResolver)(nil)

// mint 铸造合成 cookie 值:base64url(payload) + "." + base64url(HMAC)。
// payload = "mgr-actor-v1\n<uid>\n<role>\n<unix 秒>";MAC 密钥 = 服务令牌
// (部署秘密的双职:HMAC 密钥派生不需要独立秘密面,令牌本身不出进程)。
func (a *actorSessionResolver) mint(uid, role string, now time.Time) (string, error) {
	payload := fmt.Sprintf("%s\n%s\n%s\n%d", actorCookieShape, uid, role, now.Unix())
	mac := hmac.New(sha256.New, a.token)
	mac.Write([]byte(payload))
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(payload)) + "." + enc.EncodeToString(mac.Sum(nil)), nil
}

// ResolveSession 验签并解析合成 cookie;任何形状/签名/重放窗失败都是
// typed 401(fail-closed:解析器不区分「门没跑」与「值是伪造」,同一拒
// 绝)。Name 位携带角色词(principal 形授权缝的消费面,见文件头裁决)。
func (a *actorSessionResolver) ResolveSession(rawToken string, now time.Time) (api.SessionPrincipal, error) {
	body, sig, ok := strings.Cut(rawToken, ".")
	if !ok {
		return api.SessionPrincipal{}, errs.E(errs.CodeUnauthorized,
			"manager: session could not be resolved")
	}
	payload, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return api.SessionPrincipal{}, errs.E(errs.CodeUnauthorized,
			"manager: session could not be resolved")
	}
	mac, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return api.SessionPrincipal{}, errs.E(errs.CodeUnauthorized,
			"manager: session could not be resolved")
	}
	want := hmac.New(sha256.New, a.token)
	want.Write(payload)
	if subtle.ConstantTimeCompare(mac, want.Sum(nil)) != 1 {
		return api.SessionPrincipal{}, errs.E(errs.CodeUnauthorized,
			"manager: session could not be resolved")
	}
	parts := strings.Split(string(payload), "\n")
	if len(parts) != 4 || parts[0] != actorCookieShape {
		return api.SessionPrincipal{}, errs.E(errs.CodeUnauthorized,
			"manager: session could not be resolved")
	}
	issued, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || now.Sub(time.Unix(issued, 0)) > actorCookieMaxAge {
		return api.SessionPrincipal{}, errs.E(errs.CodeUnauthorized,
			"manager: session could not be resolved")
	}
	switch parts[2] {
	case identity.RoleAdmin, identity.RoleUser:
	default:
		return api.SessionPrincipal{}, errs.E(errs.CodeUnauthorized,
			"manager: session could not be resolved")
	}
	return api.SessionPrincipal{UID: parts[1], Name: parts[2]}, nil
}

// --- 授权门适配器(角色事实 = 门核验后注入的头) ------------------------------

// managerContextAdmin 适配 (ctx, uid) 形授权缝(logs/audit 族):角色从 ctx
// 读,并核对 uid 一致(主体事实的两个视图必须是同一次核验)。
func managerContextAdmin(face string) func(ctx context.Context, uid string) error {
	return func(ctx context.Context, uid string) error {
		actor, err := actorFromContext(ctx)
		if err != nil {
			return err
		}
		if actor.UID != uid {
			return errs.E(errs.CodeInternal,
				face+": the session principal and the verified actor disagree (mounting bug)")
		}
		if actor.Role != identity.RoleAdmin {
			return errs.E(errs.CodePermissionDenied,
				face+": this action requires the admin role", "principal", uid)
		}
		return nil
	}
}

// managerPrincipalAdmin 适配 principal-only 形授权缝(certs/network/apps/
// native 族):角色从 SessionPrincipal.Name 读(门铸造的合成 cookie 里的
// 角色词,经解析器验签后到达;见文件头 Name 位裁决)。
func managerPrincipalAdmin(face string) func(p api.SessionPrincipal) error {
	return func(p api.SessionPrincipal) error {
		if p.Name != identity.RoleAdmin {
			return errs.E(errs.CodePermissionDenied,
				face+": this action requires the admin role", "principal", p.UID)
		}
		return nil
	}
}

// managerSelftestAdmin 适配 (ctx, principal) 形授权缝(selftest):ctx 主体
// 与 principal 双核对(nasd selftestAdminAuthorizer 的 Manager 形)。
func managerSelftestAdmin(ctx context.Context, p api.SessionPrincipal) error {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return err
	}
	if actor.UID != p.UID {
		return errs.E(errs.CodeInternal,
			"selftest: the session principal and the verified actor disagree (mounting bug)")
	}
	if actor.Role != identity.RoleAdmin {
		return errs.E(errs.CodePermissionDenied,
			"selftest: this action requires the admin role", "principal", p.UID)
	}
	return nil
}
