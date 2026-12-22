package contentcore

// routeprobe_test.go — contentd 路由面探针(naslo-ujzr Phase 1;cmd/nasd
// apidoc_probe_test.go 的模式改写):管理面前缀在 contentd mux 上必须
// typed 404(BuildMux 的兜底 JSON 信封,不是 401/403——面不存在,不
// 是无权);内容面前缀必须在场(无会话答 4xx 非 404)。

import (
	"net/http"
	"strings"
	"testing"
)

// TestManagementPlaneRoutesAbsent 反向钉:管理面前缀的缺席是路由级缺席
// (typed 404 信封),不是授权拒绝。401/403 = 面存在只是无权 = 装配漂移,
// 即红。
func TestManagementPlaneRoutesAbsent(t *testing.T) {
	asm, _ := assembleCore(t)
	h := asm.Handler
	prefixes := []string{
		// 管理前缀别名面(naslo-rpjx Phase 3):未接线 Manager 的部署
		// 不挂载 /api/v1/manager/*,管理 API 的缺席是路由级缺席。
		"/api/v1/manager",
		"/api/v1/manager/network/links",
		"/api/v1/manager/storage/spaces",
		// storage 管理面(观察 + spaces/disks/migrations/topology/init/grants 写面)
		"/api/v1/storage",
		"/api/v1/storage/spaces/plan",
		"/api/v1/storage/disks/8:0",
		"/api/v1/storage/spaces/spc-x/destroy-precheck",
		"/api/v1/storage/quotas/SHARED_FOLDER/shf-x",
		// sharing 面(含 SMB/NFS/WebDAV/S3gateway/Gerbera 子树)
		"/api/v1/sharing",
		"/api/v1/sharing/folders",
		"/api/v1/sharing/s3gateway/instances/i-1/observation",
		"/api/v1/sharing/gerbera/instances/i-1/plan",
		// network
		"/api/v1/network",
		"/api/v1/network/interfaces",
		// apps 生命周期/目录
		"/api/v1/apps",
		"/api/v1/apps/external",
		"/api/v1/apps/app-1/start",
		// native services
		"/api/v1/services",
		"/api/v1/services/svc-1",
		// certs
		"/api/v1/certs",
		"/api/v1/certs/rotate",
		// system-logs(journal,经 helper)
		"/api/v1/system-logs",
		// audit-events(管理面读;Core 的 audit 视图归 §10 系统设置——
		// naslo-uty.7 的面挂管理树,Core 不含)
		"/api/v1/audit-events",
		// host-users(本地用户发现/导入,helper 面)
		"/api/v1/identity/host-users",
		// smart/selftest(helper smartctl)
		"/api/v1/system/selftest",
		"/api/v1/system/selftest/sch-1",
		// support bundle
		"/api/v1/support",
		"/api/v1/support/bundle",
		// 外部发现(独立 /api/v1/discovery 前缀的缺席;protection 子树下
		// 的发现面随备份装配)
		"/api/v1/discovery",
	}
	for _, p := range prefixes {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			rec := doCore(t, h, method, p, "", nil)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("management route %s %s answered %d (body %s), want typed 404 — the face must not exist in the content core",
					method, p, rec.Code, rec.Body.String())
			}
			if got := strings.TrimSpace(rec.Body.String()); !strings.Contains(got, `"NOT_FOUND"`) {
				t.Fatalf("management route %s %s body %q, want the typed 404 JSON envelope", method, p, got)
			}
		}
	}
}

// TestContentPlaneRoutesPresent 正向钉:内容面前缀在场(无会话答 4xx 且
// 非 404;各面自己的门答 401)。门外挂载(/api/media、/api/photos)同钉。
func TestContentPlaneRoutesPresent(t *testing.T) {
	asm, _ := assembleCore(t)
	h := asm.Handler
	present := [][2]string{
		{http.MethodPost, "/api/v1/login"},
		{http.MethodGet, "/api/v1/files/roots"},
		{http.MethodPost, "/api/v1/files/list"},
		{http.MethodPost, "/api/v1/uploads/"},
		{http.MethodGet, "/api/v1/sync/jobs"},
		// rebaseline 显式腿(naslo-mht4 回归面归并):原 cmd/nasd
		// wiring_capability_test 的挂载钉随合一装配退役,路由级在场证据
		// 由本钉继续持有(sync 子树同一 handler 前缀挂载;未认证 401 即
		// 路由真实工作,404 = SyncDeps.Rebaseline 未接线)。
		{http.MethodPost, "/api/v1/sync/jobs/syn-00000000000000000000000/rebaseline"},
		{http.MethodGet, "/api/v1/notifications"},
		{http.MethodGet, "/api/v1/operations"},
		{http.MethodPost, "/api/v1/search/query"},
		{http.MethodGet, "/api/v1/identity/accounts"},
		{http.MethodGet, "/api/v1/capabilities"},
		{http.MethodGet, "/api/v1/roots"},
		// 官方集成外部实例连接面(naslo-l52m,§4.1 路径 a):会话门 + admin
		// 角色门——未认证 401 即路由真实在场(404 = 装配漂移)。
		{http.MethodPost, "/api/v1/integrations/jellyfin/connect"},
		{http.MethodPost, "/api/v1/integrations/immich/connect"},
		{http.MethodGet, "/api/media/home"},
		{http.MethodGet, "/api/photos/timeline/buckets"},
		{http.MethodGet, "/api/v1/status"},
		{http.MethodGet, "/api/v1/events"},
	}
	for _, r := range present {
		rec := doCore(t, h, r[0], r[1], "", nil)
		if rec.Code == http.StatusNotFound {
			t.Fatalf("content route %s %s → 404 (装配漂移;路由没挂)", r[0], r[1])
		}
		if rec.Code < 400 || rec.Code >= 500 {
			t.Fatalf("content route %s %s → %d, want a 4xx session gate (body %s)",
				r[0], r[1], rec.Code, rec.Body.String())
		}
	}
	// 备份仓库缺席形态:backup/protection 族路由未挂(typed 404 是诚实
	// 缺席——缺省装配没配 -backup-repository)。
	for _, p := range []string{"/api/v1/backup/tasks", "/api/v1/protection/snapshots", "/api/v1/protection/external/repos"} {
		rec := doCore(t, h, http.MethodGet, p, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("backup-family route %s answered %d without backup wiring, want 404", p, rec.Code)
		}
	}
}
