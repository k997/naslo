package managercore

// config.go — nas-manager 的部署配置(naslo-cztn Phase 2):纯函数形态,
// serve 只做 os.Getenv 与传参;服务令牌只走 env 白名单 NASLO_MANAGER_TOKEN,
// 永不进 argv(与 contentd/nasd 的凭据纪律同款)。监听门是比 nasd 更收紧
// 的裁决:Manager 只接受裸 loopback 字面量(127.0.0.1/[::1]),因为它只
// 有服务令牌认证、没有用户会话与 CSRF 面——任何非 loopback 监听都等于把
// 一个弱认证面暴露到网络,启动即拒(PLT-01 的收紧版)。

import (
	"net"
	"strconv"

	"naslo/internal/errs"
)

// EnvManagerToken 是 Manager 启动必填的服务令牌 env(Core 侧 contentcore
// .EnvManagerToken 同名钉住:两侧同值共享,部署面契约)。
const EnvManagerToken = "NASLO_MANAGER_TOKEN"

// ManagerDBFileName 是 Manager 自持独立库的文件名(<DataDir>/naslo-manager
// .db,§1.1 裁决:Core 独占 naslo.db,Manager 自持独立库,两库不互写)。
const ManagerDBFileName = "naslo-manager.db"

// ValidateLoopbackListenAddr 是建 socket 之前的监听门(nasd
// validatePlainListenAddr 的收紧版):仅接受裸 loopback 字面量
// 127.0.0.1 或 [::1]——nasd 的 ip.IsLoopback 会放过 127.5.4.3 这类环回
// 段任意地址,Manager 面没有用户会话/CSRF,配置面上的任何放宽都必须是
// 操作者看得见的显式字面量。主机名(含 localhost)与通配地址一律 typed
// 拒绝:DNS 视图不是监听门的事实源。
func ValidateLoopbackListenAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			"nas-manager: listen address "+strconv.Quote(addr)+" must be host:port")
	}
	if host != "127.0.0.1" && host != "::1" {
		return errs.E(errs.CodeSchemaInvalid,
			"nas-manager: listen must bind the bare loopback literal 127.0.0.1 or [::1] (the manager is reached only through the core's same-origin proxy)",
			"address", addr)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errs.E(errs.CodeSchemaInvalid,
			"nas-manager: listen port "+strconv.Quote(port)+" is not a number in 1-65535")
	}
	return nil
}
