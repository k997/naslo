package managercore

// routeprobe_test.go — nas-manager 路由面探针(naslo-cztn Phase 2;
// contentcore routeprobe_test.go 的模式镜像):已落地模块的前缀必须在
// 场(令牌门答 401,不是 404);缺席模块的前缀必须 typed 404(面不存在,
// 不是无权——401/403 = 装配漂移,即红)。

import (
	"net/http"
	"strings"
	"testing"
)

// TestManagerModuleRoutesPresent 正向钉:优先级 1/2 落地模块的前缀在场。
func TestManagerModuleRoutesPresent(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler
	present := [][2]string{
		// 磁盘/系统观察(healthCache + diskCache + history)。
		{http.MethodGet, "/api/v1/status"},
		{http.MethodGet, "/api/v1/status/history"},
		{http.MethodGet, "/api/v1/build"},
		{http.MethodGet, "/api/v1/host"},
		// logs 面(helper journal 腿)。
		{http.MethodGet, "/api/v1/system-logs"},
		// audit 面(naslo-lbion:uty.7 拆分回归修复,admin 门读面)。
		{http.MethodGet, "/api/v1/audit-events"},
		// native services 面。
		{http.MethodGet, "/api/v1/services"},
		// smart/selftest 面 + maintenance scheduler。
		{http.MethodGet, "/api/v1/system/selftest/schedules"},
		{http.MethodGet, "/api/v1/system/selftest/devices"},
		// network 面(naslo-z6obl:真实路由是 GET /api/v1/network;原探针
		// 打的 /observation 全仓零命中,恒真探针下幻影路径也能过)。
		{http.MethodGet, "/api/v1/network"},
		// certs 面。
		{http.MethodGet, "/api/v1/certs"},
		// apps 生命周期/目录面。
		{http.MethodGet, "/api/v1/apps"},
		{http.MethodGet, "/api/v1/apps/external"},
		// 官方集成专用面(naslo-27se 安装;naslo-z7qd 生命周期):更长前缀
		// 覆盖 /api/v1/apps/ 的生命周期面,五条生命周期动词同前缀在场。
		{http.MethodPost, "/api/v1/apps/official/jellyfin/install"},
		{http.MethodPost, "/api/v1/apps/official/immich/install"},
		{http.MethodPost, "/api/v1/apps/official/app-1/start"},
		{http.MethodPost, "/api/v1/apps/official/app-1/stop"},
		{http.MethodPost, "/api/v1/apps/official/app-1/upgrade"},
		{http.MethodDelete, "/api/v1/apps/official/app-1"},
		{http.MethodPost, "/api/v1/apps/official/app-1/data/delete"},
		// sharing 协议面(naslo-lxg8 挂载:NFS 腿 + Manager 台账;naslo-
		// 7i4z 起加 SMB 腿,folder 事实经 Core 服务令牌通道只读读取;
		// 缺席协议的 UNSUPPORTED 词形钉在 sharingmount_test.go)。
		{http.MethodGet, "/api/v1/sharing/folders"},
		// SMB 账号供给/停用/撤回/对账/证据面(naslo-z6obl 补在场钉:
		// sharingsmbaccounts.go 六条,managercore 注册曾三向钉全盲)。
		{http.MethodGet, "/api/v1/sharing/smb/accounts/gates"},
		{http.MethodPost, "/api/v1/sharing/smb/accounts/establish"},
		// 协议实例面(naslo-ipkw7.2/ipkw7.3 接线):四条面路由与 gerbera/s3
		// 网关前缀在场;未知 UID 走 typed 拒绝而不是路由缺失。naslo-6gtip
		// 增登记实例清单读面(admin 门)。
		{http.MethodGet, "/api/v1/sharing/instances"},
		{http.MethodGet, "/api/v1/sharing/instances/pin-AAAAAAAAAAAAAAAAAAAAAA/impact?action=config.apply"},
		{http.MethodGet, "/api/v1/sharing/ftpsftp/pin-AAAAAAAAAAAAAAAAAAAAAA/observation"},
		{http.MethodGet, "/api/v1/sharing/gerbera/instances/pin-AAAAAAAAAAAAAAAAAAAAAA/observation"},
		{http.MethodGet, "/api/v1/sharing/s3gateway/instances/pin-AAAAAAAAAAAAAAAAAAAAAA/observation"},
		// host-users 面(naslo-milm):观察/建议经 identity 协调通道挂载。
		{http.MethodGet, "/api/v1/identity/host-users"},
		// support bundle 面(naslo-uhpp):本域来源 + Core 域经 support 协
		// 调通道按档收集,出口合并在 Build(servicesupport.go);导出是
		// POST,这里钉前缀在令牌门内(401 形态)。
		{http.MethodPost, "/api/v1/support/bundles"},
	}
	// naslo-z6obl:present 探针带合法令牌形状(adminHeaders 过令牌门进内层
	// mux)——无令牌探针恒撞令牌门 401,分派根本没发生,幻影路径也能过
	//(曾实测 /api/v1/network/observation 全仓零命中仍绿)。带令牌后
	// 在场路由答面自己的判定(2xx/4xx typed),真缺席才答内层 mux 的
	// typed 404。
	for _, r := range present {
		rec := doManager(t, h, r[0], r[1], "", adminHeaders(), "")
		// 404 本身不是缺席证据:探针打的未知 uid 会收到面自己的 typed
		// NOT_FOUND(分派已发生)。真缺席的唯一签名是 Build 兜底 mux 的
		// 「no route is mounted」——以该消息为缺席判据。
		if rec.Code == http.StatusNotFound &&
			strings.Contains(rec.Body.String(), "no route is mounted") {
			t.Fatalf("module route %s %s → the mux fallback 404 (装配漂移;路由没挂;body %s)",
				r[0], r[1], rec.Body.String())
		}
	}
}

// TestManagerAbsentModuleRoutesAbsent 反向钉:缺席模块的前缀必须 typed
// 404(诚实缺席)。storage 前缀已随 naslo-8rsl 部分挂载(观察 + 台账读/
// 生命周期),其缺席子动词的钉测移到 face_storage_test.go;sharing 前缀已
// 随 naslo-lxg8 挂载(NFS 腿 + 台账;naslo-7i4z 起加 SMB 腿与账号服务
// 面),挂载形态的真实形状(缺席协议 UNSUPPORTED/Core 不可达 SERVER_BUSY)
// 钉在 sharingmount_test.go;
// host-users 前缀已随 naslo-milm 挂载(观察/建议读腿),naslo-xhaq 起
// import 写腿同面挂载(无证据 428/对端 typed 透传由 face_identity_test.go
// 钉);support 前缀已随 naslo-uhpp 挂载(导出/状态/下载的真实形状与
// Core 不可达 SERVER_BUSY 词形钉在 face_support_test.go)——装配层 404
// 钉只对从未挂载的模块成立。
func TestManagerAbsentModuleRoutesAbsent(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler
	prefixes := []string{
		// accounts/groups(identity 管理面,naslo-6fge):十三 verbs 协调竖
		// 切不是 milm,整棵子树缺席(host-users 读腿已挂载,见 present)。
		"/api/v1/identity/accounts",
		// appsource(protection 的腿,归 Core)。
		"/api/v1/protection",
		"/api/v1/backup/tasks",
		// 内容面(files/search/sync/notify 归 Core)。
		"/api/v1/files/list",
		"/api/v1/search/query",
		"/api/v1/sync/jobs",
		"/api/v1/notifications",
	}
	for _, p := range prefixes {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			rec := doManager(t, h, method, p, "", adminHeaders(), "")
			if rec.Code != http.StatusNotFound {
				t.Fatalf("absent route %s %s answered %d (body %s), want typed 404 — the face must not exist on the manager",
					method, p, rec.Code, rec.Body.String())
			}
			if got := strings.TrimSpace(rec.Body.String()); !strings.Contains(got, `"NOT_FOUND"`) {
				t.Fatalf("absent route %s %s body %q, want the typed 404 JSON envelope", method, p, got)
			}
		}
	}
}
