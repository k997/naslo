package api

// csrf.go — 服务端 CSRF double-submit 门(naslo-f10,纪律依据
// docs/lessons/identity-security.md §4)。客户端半环已实装
// (web/src/api/client.ts:UNSAFE_METHODS 在每个 unsafe 方法把 cookie
// naslo_csrf 回显到 X-CSRF-Token 头);本文件是服务端对照半环,两个
// wire 常量与 client.ts 的 CSRF_COOKIE_NAME/CSRF_HEADER_NAME 逐字一致
// (两侧各有一个常量钉住测试,漂移即红)。
//
// 门控语义(§4 逐字):只对 authenticated && viaSession && unsafe method
// 生效。传输层信号 = 请求携带非空 naslo_session cookie——bearer 与匿名
// 请求天然豁免:无会话 cookie 的请求直接放行,认证与授权仍归端点自己
// (无会话答 401,无权答 403,不归本门);bootstrap 等会话建立前端点
// 因此天然豁免。GET/HEAD 永远放行。
//
// 判定只回答一个布尔问题:cookie 与头都非空且相等(常量时间比较)。
// 缺 cookie / 缺头 / 两值不一致给同一个 typed 拒绝——同一个 code、同一句
// message、无 details,不区分失败种类、不回显任何一侧的值(答案形状本身
// 不能成为探测通道)。
//
// 依赖方向(archtest (b),api 是公共设施):本文件只 import 标准库与
// internal/errs,不 import domain/sqlite/providers/platform。

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"

	"naslo/internal/errs"
)

// CSRFCookieName 是双提交的 app-shell 可读伴随 cookie。与
// web/src/api/client.ts 的 CSRF_COOKIE_NAME 逐字一致。
const CSRFCookieName = "naslo_csrf"

// CSRFHeaderName 是 unsafe 方法回显 cookie 值的头。与
// web/src/api/client.ts 的 CSRF_HEADER_NAME 逐字一致。
const CSRFHeaderName = "X-CSRF-Token"

// csrfTokenBytes 是 CSRF token 的熵:32 字节 crypto/rand → 64 个小写 hex
// 字符,与会话 token 同强度——它是本部署唯一的 CSRF 凭据,服务器不存
// 副本,比较只发生在客户端自己的回环上(double-submit)。
const csrfTokenBytes = 32

// csrfUnsafeMethods 是 unsafe 方法集合——与 client.ts 的 UNSAFE_METHODS
// 同一集合;GET/HEAD 是安全方法,永远放行。
var csrfUnsafeMethods = map[string]bool{
	http.MethodPost:   true,
	http.MethodPut:    true,
	http.MethodPatch:  true,
	http.MethodDelete: true,
}

// csrfSessionlessRoutes 是「凭据建立前端点」白名单(naslo-cbfw4):这些
// handler 的存在前提就是调用方还没有会话,它们的请求体自己携带凭据
// (bootstrap token / 登录密码 / passkey 断言),CSRF 的双提交在这里既
// 无回显对象也无保护意义。
//
// 为什么必须按端点豁免、而不是继续按「有没有会话 cookie」推断:会话
// cookie 存在 ≠ 会话有效。浏览器里残留一个已失效的 naslo_session(换
// 数据目录、重装、会话被撤销、或会话自然过期而 naslo_csrf 已被回收)时,
// 旧实现会因此把请求判为「已认证」并要求回显——而凭据建立端点此刻根本
// 没有可回显的 csrf,于是 bootstrap 与登录恒答 403 PERMISSION_DENIED
// 且无任何 UI 出路(HttpOnly cookie,JS 删不掉)。实机复现:带
// `Cookie: naslo_session=stale` 的 POST /setup/bootstrap 与 /login 均
// 403,去掉该头即恢复正常。
//
// 豁免的实质边界:白名单只覆盖「会话建立」这三个端点;其余一切 unsafe
// 请求(含 /account/*、logout、files、媒体面)语义完全不变——带失效会话
// cookie 仍被门拦下(它随后会收到端点的 401,由客户端重新登录)。
// 新增会话建立端点必须同步登记在此,与 IssueCSRFCookie 的签发点纪律
// 同源:签发点在哪儿,白名单就在哪儿。
var csrfSessionlessRoutes = map[string]bool{
	"/api/v1/setup/bootstrap":       true, // 首装令牌
	LoginPath:                       true, // 密码登录
	"/api/v1/login/passkey/options": true, // passkey 仪式挑战半环(naslo-4y7kv)
	"/api/v1/login/passkey/verify":  true, // passkey 断言
}

// CSRFMiddleware 包装一个 HTTP handler,对 unsafe method 且携带非空会话
// cookie 的请求执行 double-submit 校验。装配层在 /api/v1 子树统一挂一层
// (cmd/nasd(已退役,naslo-mht4)/wiring.go 与 cmd/nasd-e2e/harness.go 的 buildMux),不逐服务
// 重复;它不认识路由表——方法分派与 405 语义仍归被包装的 api mux。
func CSRFMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if csrfUnsafeMethods[r.Method] && !csrfSessionlessRoutes[r.URL.Path] {
			// viaSession 传输层信号:非空会话 cookie 才进判定(§4 只对
			// authenticated && viaSession 生效)。会话 cookie 是否有效
			// 由端点的 guard 回答;本门只看回显半环是否闭合。
			if sess, err := r.Cookie(SessionCookieName); err == nil && sess.Value != "" {
				tokenCookie, terr := r.Cookie(CSRFCookieName)
				headerValue := r.Header.Get(CSRFHeaderName)
				if terr != nil || tokenCookie.Value == "" || headerValue == "" ||
					subtle.ConstantTimeCompare([]byte(tokenCookie.Value), []byte(headerValue)) != 1 {
					// 三种失败(缺 cookie/缺头/不一致)同一个答案:
					// typed PERMISSION_DENIED,无 details,不回显值。
					writeError(w, "setup", errs.E(errs.CodePermissionDenied,
						"api: CSRF validation failed"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// IssueCSRFCookie 铸造并签发 naslo_csrf cookie:32 字节 crypto/rand 的
// hex(64 字符)、SameSite=Strict、Secure、非 HttpOnly——非 HttpOnly 是
// 双提交回显半环的硬要求(app shell 必须能读它,identity-security.md §4
// 「session HttpOnly / csrf 可读」,也是它与 session cookie 唯一的属性差),
// MaxAge 与 naslo_session 相同(12h;服务端会话生命周期仍是权威)。
// Path=/:SPA 的 shell 挂在 "/",document.cookie 只暴露 path 匹配当前文档
// 的 cookie(RFC 6265 §5.4)——Path=/api/v1 会让客户端在 "/" 读不到
// token,回显半环断裂(浏览器全部 unsafe 调用 403;naslo-f10 票面初稿
// 写了 Path=/api/v1,Playwright 正例回归实测红后按票面自己的「JS 必须
// 可读」意图改定,证据见票)。
//
// 签发点纪律:会话 cookie 在哪里建立,naslo_csrf 就必须同时在哪里签发。
// 当前建立点三处:setup.go handleBootstrap(首装)、auth.go 密码登录、
// passkey.go 断言登录;未来新增会话建立端点必须同样调用本函数,否则该
// 端点签发的会话无法通过 CSRF 门(所有 unsafe 调用 403,向导/产品不可用)。
//
// 铸造失败返回 typed INTERNAL:调用方必须整体放弃本次会话建立,绝不签发
// "有会话、无 CSRF cookie"的死锁态(fail-closed,不静默降级)。
func IssueCSRFCookie(w http.ResponseWriter) error {
	b := make([]byte, csrfTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return errs.E(errs.CodeInternal, "api: CSRF token randomness unavailable")
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CSRFCookieName,
		Value:    hex.EncodeToString(b),
		Path:     "/",
		MaxAge:   int(cookieMaxAge.Seconds()),
		HttpOnly: false,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	return nil
}
