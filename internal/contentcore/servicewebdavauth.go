package contentcore

// servicewebdavauth.go — WebDAV Basic 凭据核验端点(/api/v1/service/
// identity/webdav-auth,naslo-ha7bc):Manager 进程内的 WebDAV serving 面
// 逐请求经协调通道核验 Basic 凭据对,口令事实归 Core(§1.1)——本端点是
// identity 口令面(auth.Store.AuthenticatePassword,login 链的核验函数)
// 在服务令牌门内的最小出射缝:请求体 {username,password} → 核验 → 三态
// 应答。
//
// 应答词汇(通道契约,Manager 侧 coreclient_webdav.go 同词钉住):
//   - 200 {"authenticated":true}      核验正面(主体/口令对成立)
//   - 401 UNAUTHORIZED typed 信封     核验负面:未知主体/坏口令/停用主体/
//                                     无凭据行全部同形(authenticate 部分
//                                     的反枚举纪律——登录面同一条拒绝路径,
//                                     本端点不再区分,也不在信封/日志里
//                                     回显主体或口令)
//   - 503 SERVER_BUSY typed 信封      身份凭据面缺席(store 未挂载/未就绪)
//                                     ——核验无法裁决,通道按「核验服务暂
//                                     不可用」fail-closed;Manager 侧对一
//                                     切非正面结局拒 绝放行(纪律 5)
//
// 主体集与授权行派生同一事实(servicecredentials.go protocolAccessRows):
// AuthenticatePassword 只认登录主体(USER login 面);WEBDAV 的 PROTOCOL
// 臂结构上恒空集(identity 记录面词表只有 SMB),发射集 = USER 臂。
//
// 安全边界:
//   - 端点在 /api/v1/service/* 服务令牌门内(serviceface.go;挂载在
//     newServiceWebdavAuthOverlay,装配缺位时端点不存在)。
//   - 请求体是凭据材料:错误信封与日志零回显(本文件不 log 主体/口令;
//     body 字节不进任何错误消息)。
//   - 布尔出射:本端点只回答「这对凭据成立与否」,不携带主体 UID/角色/
//     会话——Manager 的授权面由渲染进 plan 的授权行承担(逐字节主体名
//     匹配),核验缝与授权面互不越界。
//
// 挂载(naslo-ha7bc):wiring.go 服务协调链内加一行
// newServiceWebdavAuthOverlay(store, …)(store 是 Build 既构造的
// auth.Store;挂载行由主会话统一注入,与并行票规避 wiring.go 冲突)。

import (
	"net/http"
	"strings"

	"naslo/internal/api"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/errs"
)

// serviceWebdavAuthPath 是本端点的精确挂载词(Manager 侧客户端
// coreclient_webdav.go 同词钉住,任一侧漂移即契约破坏)。
const serviceWebdavAuthPath = "/api/v1/service/identity/webdav-auth"

// serviceWebdavAuthBodyBytes 是请求体预算(username + password 的凭据对;
// 登录面凭据量级远小于 identity 列表预算,64 KiB 同档只挡滥用)。
const serviceWebdavAuthBodyBytes = api.MaxIdentityUsersBodyBytes

// serviceWebdavAuthRequest 是核验请求体。
type serviceWebdavAuthRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// newServiceWebdavAuthFace 构造 WebDAV Basic 凭据核验端点(method+path
// 精确分派)。store 为 nil 不是静默放行:端点 typed SERVER_BUSY 拒绝
// (fail-closed——核验面缺席时绝不让任何请求被「当作通过」)。
func newServiceWebdavAuthFace(store *auth.Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+serviceWebdavAuthPath, func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			writeManagerProxyError(w, errs.E(errs.CodeServerBusy,
				"identity: the webdav credential face is unavailable (the identity store is not mounted); verification is refused fail-closed"))
			return
		}
		var req serviceWebdavAuthRequest
		if !decodeServiceJSON(w, r, &req, serviceWebdavAuthBodyBytes) {
			return
		}
		username := req.Username
		switch {
		case username == "" || len(username) > 128:
			writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
				"identity: the webdav credential pair requires a username (1-128 bytes)", "field", "username"))
			return
		case strings.ContainsAny(username, "\x00\r\n"):
			writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
				"identity: the webdav credential username carries line-structure characters", "field", "username"))
			return
		case req.Password == "" || len(req.Password) > 4096:
			writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
				"identity: the webdav credential pair requires a password (1-4096 bytes)", "field", "password"))
			return
		}
		// 核验 = login 链的口令面(auth.Store.AuthenticatePassword):未知
		// 主体/坏口令/停用主体/无凭据行在域内同形拒绝(反枚举),本端点把
		// 一切负面折成同一 typed 401 信封,不回显主体。核验成功也只出布尔
		// 事实,不携带主体细节。
		if _, _, ok := store.AuthenticatePassword(r.Context(), username, req.Password); !ok {
			writeManagerProxyError(w, errs.E(errs.CodeUnauthorized,
				"identity: the webdav credential pair was not accepted"))
			return
		}
		writeLedgerJSON(w, http.StatusOK, map[string]any{"authenticated": true})
	})
	return mux
}

// newServiceWebdavAuthOverlay 把 webdav-auth 端点叠在服务协调面前(naslo-
// ha7bc;newServiceSharingOverlay 同款包装器形状,最长前缀胜出):本端点
// 归 identity 命名空间,其余 /api/v1/service/* 原样委托内层协调面,内层
// 各子树行为零变化。
func newServiceWebdavAuthOverlay(store *auth.Store, inner http.Handler) http.Handler {
	mux := http.NewServeMux()
	authFace := newServiceWebdavAuthFace(store)
	mux.Handle(serviceWebdavAuthPath, authFace)
	mux.Handle(serviceWebdavAuthPath+"/", authFace)
	mux.Handle("/api/v1/service/", inner)
	return mux
}
