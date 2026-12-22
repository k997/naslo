package api

// logout.go — 自助登出端点 POST /api/v1/logout(naslo-0t4.5.1 Mobile T1;
// architecture.md §6.1「撤销 NAS 会话可在本机即时生效」的本人会话腿)。
//
// 形状纪律(auth.go 同款):
//   - 会话门:从 SessionCookieName 取当前会话;没有会话不是错误——登出
//     幂等,直接答 204 并清 cookie(客户端的本机清理契约不依赖服务端
//     状态;验收:响应后客户端能清理本机 NAS 凭据与缓存)。
//   - 撤销经注入的 SessionRevoker(SessionStore.Revoke 的消费者侧投影):
//     撤销成功即触发 SessionStore 的 OnRevoke 观察者——SSE 活动流随撤销
//     收到终止 RESYNC 帧并关闭(events 面 2026-10-06 接线),本面不重复
//     拆流。
//   - 响应:204 No Content + 双 cookie 过期(会话 cookie 属性与签发逐字
//     同形,Max-Age=0;naslo_csrf 同清——它是随会话签发的服务器状态,
//     留着只是一个失效残片)。raw token 永不出现在响应里。
//   - CSRF:POST 属 unsafe 方法,/api/v1 子树的双提交门(CSRFMiddleware)
//     覆盖本端点;客户端凭 naslo_csrf 回显过门,与登录面同纪律。
//   - 错误一律 errs 信封(writeError);存储撤销失败是 typed INTERNAL,
//     绝不把失败当成功答 204(写后必观察:撤销只有 Revoke 返回 true 才
//     发生了)。

import (
	"net/http"

	"naslo/internal/errs"
)

// LogoutPath 是登出端点的路径(与 LoginPath 同区)。
const LogoutPath = "/api/v1/logout"

// SessionRevoker 是登出面对会话存储的消费者侧投影:撤销一条原始 token
// 对应的会话,返回是否真的撤销了(false = 本就不存在/已失效,不是错误)。
// 装配适配 SessionStore.Revoke(它负责持久化与 OnRevoke 通知)。
type SessionRevoker interface {
	RevokeSession(rawToken string) (bool, error)
}

// LogoutDeps 携带注入面;装配必须给全(构造期 fail-closed)。
type LogoutDeps struct {
	Sessions SessionRevoker
}

// LogoutService 服务 POST /api/v1/logout。
type LogoutService struct {
	sessions SessionRevoker
}

// NewLogoutService 接线登出面;缺会话面即拒组装(启动期红)。
func NewLogoutService(deps LogoutDeps) (*LogoutService, error) {
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: logout requires a session revoker")
	}
	return &LogoutService{sessions: deps.Sessions}, nil
}

// Handler 构建登出路由。Go 的 method+path pattern 对其他方法答 405。
func (s *LogoutService) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle(http.MethodPost+" "+LogoutPath, http.HandlerFunc(s.handleLogout))
	return mux
}

// clearSessionCookies 把会话 cookie 与 naslo_csrf 一并置为过期(属性与
// 各自签发面逐字同形,仅值为空、Max-Age=0——MaxAge 取 -1 才发出删除
// 属性(Go 语义 MaxAge==0 是「未指定」,不写属性;naslo-9ytb)。浏览器
// 据此立即删除;非浏览器客户端(Mobile)以本响应为信号清理本机凭据
// 与缓存。
func clearSessionCookies(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/api",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:   CSRFCookieName,
		Value:  "",
		Path:   "/",
		MaxAge: -1,
	})
}

func (s *LogoutService) handleLogout(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(SessionCookieName)
	if err != nil || c.Value == "" {
		// 没有会话:登出幂等——答 204,不制造会话枚举面。不下发删除
		// Set-Cookie(naslo-efjly):无 cookie 呈现时删除是 no-op,唯一可见
		// 效果是攻击者页面的跨站顶层表单 POST(SameSite=Strict 使请求不
		// 携带 cookie、CSRF 门天然放行)强迫已登录受害者的浏览器清掉
		// 会话与 CSRF cookie——响应 Set-Cookie 不受 SameSite 约束。服务端
		// 会话行未被触碰(无 cookie 呈现走不到撤销),纯骚扰面,关门。
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if _, err := s.sessions.RevokeSession(c.Value); err != nil {
		// 撤销失败是 typed 拒绝,不答 204(会话可能仍有效,客户端不该
		// 清掉唯一凭据)。
		writeError(w, "setup", err)
		return
	}
	clearSessionCookies(w)
	w.WriteHeader(http.StatusNoContent)
}
