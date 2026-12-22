package contentcore

// serviceface.go — Core 侧服务令牌接收门的通用边缘(naslo-8rsl,naslo-pdxc
// 的落地收口):Manager→Core 的进程协调通道此前不存在接收腿——Core 的全
// 部 API 都在会话 cookie 门后,X-Naslo-Service-Token 只在 Core→Manager 的
// 代理方向注入(managerproxy.go)。本文件把反向方向钉住:共享服务令牌的
// 部署(cfg.Manager 在场)在 /api/v1/service/* 挂进程协调命名空间,认证 =
// X-Naslo-Service-Token(managerproxy.go 的 ManagerServiceTokenHeader 同词
// ——任一侧改词即契约破坏),常量时间比较,缺失/不匹配 typed 401。
//
// 裁决与理由:
//   - 门是通用边缘,子树是各协调面的消费者:storage 台账协调(naslo-8rsl)
//     挂 /api/v1/service/storage/*;后续同族协调面按同一形状挂自己的子树,
//     不再各造门。
//   - 凭据 = 与 Manager 代理同值共享的部署令牌(cfg.Manager.Token):一个
//     部署秘密承担两个方向,不新增秘密面。
//   - 挂载在 openRoutes(会话/CSRF 统一门之外):门的凭据是显式令牌头,
//     不是浏览器环境可携带的 cookie,CSRF double-submit 半环不适用——与
//     Manager 侧 serviceTokenGate 的同款裁决。
//   - 网络暴露面依赖 Core 既有 loopback-only 监听门,实证证据链(naslo-
//     8rsl 收尾核验,情形 (a) 成立:Core 生产监听恒 loopback,对外由宿主
//     前置反代承担):contentd 唯一监听点是 cmd/contentd/main.go:261 的
//     srv.ListenAndServe()(Addr 来自 -addr,缺省 127.0.0.1:8091,main.go:
//     131);绑定前启动门 main.go:219 调 ValidatePlainListenAddr,其实现
//     internal/contentcore/wiring.go:1698-1703 强制 net.ParseIP(host) 的
//     ip.IsLoopback(),否则 typed SCHEMA_INVALID 拒绝启动;contentd/
//     contentcore 全树无第二个 net.Listen/tls.Listen(2026-10-23 grep 证据,
//     TLS 监听未落地)。因此本门不做逐请求 RemoteAddr 复查:同宿主反代
//     进入的连接 RemoteAddr 也是 loopback,逐请求复查只增加误伤面、不增
//     加安全;Core 越网暴露在监听门就已被启动期拒绝。若未来 Core 落地
//     非 loopback/TLS 监听,本门必须同票补逐请求来源校验并改写本裁决。
//   - 空/缺令牌 = 恒放行门:构造期 fail-closed 拒绝,不存在这种部署。
//   - 门只认证不授权:子树各自的授权语义(如台账协调的 CAS 与资源存在
//     性)由域函数裁决;调用方是持有部署秘密的对端进程,不是终端用户——
//     终端用户的角色事实由 Manager 侧门逐请求核验后经协调动词携带。

import (
	"crypto/subtle"
	"net/http"

	"naslo/internal/errs"
)

// newServiceFace 构造服务协调命名空间的入口:令牌门(常量时间比较)+
// 子树 mux。空令牌是装配错误(fail-closed:空门=恒放行门,与 Manager 侧
// 同词拒绝)。
func newServiceFace(token string, next http.Handler) http.Handler {
	if token == "" {
		// 构造期 panic 而不是返回 nil:调用点(cfg.Manager != nil)的令牌
		// 来自 ManagerProxyFromFlags 的成对仲裁,空值抵达这里是装配 bug,
		// 进程必须带着这个事实死在启动期,而不是上线一个恒放行门。
		panic("contentd: service face requires the shared service token; an empty token would be an always-open gate")
	}
	return &serviceTokenGate{token: token, next: next}
}

// serviceTokenGate 是服务协调命名空间的边缘门:缺失/不匹配 typed 401,
// 不区分两种失败(不向未持秘密的对端泄露「头存在但值错」之外的事实)。
type serviceTokenGate struct {
	token string
	next  http.Handler
}

func (g *serviceTokenGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	present := r.Header.Get(ManagerServiceTokenHeader)
	// 恒时间比较:长度不等直接拒绝(服务令牌是部署配置,长度不是秘密),
	// 等长走 subtle 的常量时间路径——与 Manager 侧 serviceTokenGate 同款。
	if present == "" ||
		subtle.ConstantTimeCompare([]byte(present), []byte(g.token)) != 1 {
		writeManagerProxyError(w, errs.E(errs.CodeUnauthorized,
			"service: a valid service token is required (this namespace coordinates with the NAS manager only)"))
		return
	}
	g.next.ServeHTTP(w, r)
}
