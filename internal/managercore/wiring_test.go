package managercore

// wiring_test.go — nas-manager 装配的验收测试(naslo-cztn Phase 2):
// 身份契约(服务令牌门 + Core 注入身份头)、既有 api 面经合成 cookie 原样
// 工作、健康探针免令牌、管理写后 Manager 库的内容面表恒零行(无双写证
// 明)。真实 sqlite(完整迁移链)、真实域服务——不掺假;helper 腿(smart/
// native 启停/journal)不在本文件打真实命令面(装配钉测只钉门与路由,
// 与 nasd 的 *_wiring_test 同姿势)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/system"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

const testServiceToken = "manager-test-service-token-0123456789abcdef"

// deadCoreURL 返回一个本轮确定无监听的 loopback 基址(naslo-bwuqx 诊断
// 收口):httptest 领一个 OS 分派的临时端口后立即关闭,端口已释放、拨号
// 必败——face_storage_test.go TestManagerLedgerChannelTriStates 的既有
// 手法。此前硬编码 127.0.0.1:8091 当「死端口」,开发机上恰好跑着真
// contentd(生产拓扑正听 8091,deploy_write_root_test.go 钉的部署事实)
// 时,假死端口变活对端,unreachable-core 钉测确定性翻红(2026-10-25
// bd 记忆同案);死端口必须是本轮自证的,不能是对环境布局的假定。
func deadCoreURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close()
	return srv.URL
}

// assembleManager 构造完整 Manager 装配(真实自持库)。CoreURL 指向不存
// 在的对端:既有钉测不触台账协调路径,通道只在请求时拨号。UPS 观察源与
// 停止腿都显式注入替身(naslo-d6cch):缺省装配会拨本机 3493 并绑定真实
// 关机,测试绝不承担这两种副作用。
func assembleManager(t *testing.T) (*Assembly, string) {
	t.Helper()
	return assembleManagerAtCore(t, deadCoreURL(t))
}

// assembleManagerAtCore 构造指向给定 CoreURL 的完整装配(返回装配与数据
// 目录):协调通道读腿(apps 数据映射引用存在性 naslo-afde3、sharing
// folder 事实等)需要活跃对端(fakeCorePlane 的 httptest 服务)的用例走
// 本变体;默认装配仍指向不存在的 Core(deadCoreURL),通道只在请求时
// 拨号。face_storage_test.go 的同名近亲变体(罐头 lsblk 观察源)与本
// 变体(UPS 守卫覆写)各服务各的用例族。
func assembleManagerAtCore(t *testing.T, coreURL string) (*Assembly, string) {
	t.Helper()
	dir := t.TempDir()
	asm, err := Build(AssemblyConfig{
		DataDir: dir, Version: "test-manager", ServiceToken: testServiceToken,
		CoreURL: coreURL,
		UPS:     managerTestUPSObserver{},
		OnGuardStop: func(system.Observation, string) {
			t.Errorf("manager test assembly fired the host stop leg unexpectedly")
		},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	return asm, dir
}

// managerTestUPSObserver 是测试装配的 UPS 观察源:恒 typed UNKNOWN(宿主
// 无 UPS 的诚实形状),Guard 因此永不判定 critical,不触发停止腿。
type managerTestUPSObserver struct{}

func (managerTestUPSObserver) Observe(context.Context) system.Observation {
	return system.Observation{
		Condition: system.ConditionUnknown, Reason: "test assembly: no UPS observation source",
		ObservedAt: time.Now(),
	}
}

// doManager 是 Manager 面的 HTTP 驱动:extraHeaders 直接注入(身份契约头
// 是显式头,不是环境 cookie——客户端无法跨站携带,无 CSRF 面)。
func doManager(t *testing.T, h http.Handler, method, path, body string, headers map[string]string, rawCookie string) *httptest.ResponseRecorder {
	t.Helper()
	var r = httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	if rawCookie != "" {
		r.Header.Set("Cookie", rawCookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// adminHeaders 是合法 Core 代理请求形状:令牌 + admin 主体。
func adminHeaders() map[string]string {
	return map[string]string{
		serviceTokenHeader: testServiceToken,
		actorUIDHeader:     "usr-admin123",
		actorRoleHeader:    "ADMIN",
	}
}

func userHeaders() map[string]string {
	return map[string]string{
		serviceTokenHeader: testServiceToken,
		actorUIDHeader:     "usr-alice456",
		actorRoleHeader:    "USER",
	}
}

// TestManagerBuildRequiresServiceToken 钉 fail-closed:空令牌 = 恒放行门,
// 拒绝装配。
func TestManagerBuildRequiresServiceToken(t *testing.T) {
	_, err := Build(AssemblyConfig{DataDir: t.TempDir(), ServiceToken: "", CoreURL: "http://127.0.0.1:8091"})
	if err == nil || !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("empty token Build err = %v, want typed INTERNAL refusal", err)
	}
	if _, err := Build(AssemblyConfig{DataDir: "", CoreURL: "http://127.0.0.1:8091"}); err == nil {
		t.Fatal("missing data dir must refuse")
	}
	// CoreURL 是装配前置条件(fail-closed:没有 Core 的 Manager 不是可
	// 部署形态;畸形基址在启动期 typed 拒绝,不是首次台账请求才发作)。
	_, err = Build(AssemblyConfig{DataDir: t.TempDir(), ServiceToken: testServiceToken, CoreURL: ""})
	if err == nil || !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("empty core URL Build err = %v, want typed INTERNAL refusal", err)
	}
	_, err = Build(AssemblyConfig{DataDir: t.TempDir(), ServiceToken: testServiceToken, CoreURL: "not-a-url"})
	if err == nil || !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("malformed core URL Build err = %v, want typed INTERNAL refusal", err)
	}
}

// TestManagerHealthzExemptFromToken 探活面免令牌(Core 的探活腿不持部署
// 秘密;非 GET 405)。
func TestManagerHealthzExemptFromToken(t *testing.T) {
	asm, _ := assembleManager(t)
	rec := doManager(t, asm.Handler, http.MethodGet, "/healthz", "", nil, "")
	if rec.Code != http.StatusOK || rec.Body.String() != `{"status":"ok"}` {
		t.Fatalf("healthz: status %d body %s", rec.Code, rec.Body.String())
	}
	recM := doManager(t, asm.Handler, http.MethodPost, "/healthz", "", nil, "")
	if recM.Code != http.StatusMethodNotAllowed {
		t.Fatalf("healthz non-GET: status %d", recM.Code)
	}
}

// TestManagerTokenGate 是身份契约的正反钉测:无令牌/错令牌 401;伪造身
// 份头在令牌缺失时不构成提权;合法令牌+admin 头 200;合法令牌+USER 头
// 对管理面 403;客户端自带 cookie(含伪造 naslo_session)被门剥净。
func TestManagerTokenGate(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler

	// 无令牌 → 401(即使携带伪造的 admin 身份头)。
	recNoTok := doManager(t, h, http.MethodGet, "/api/v1/certs", "", map[string]string{
		actorUIDHeader:  "usr-admin123",
		actorRoleHeader: "ADMIN",
	}, "")
	requireManagerCode(t, recNoTok, http.StatusUnauthorized, errs.CodeUnauthorized)

	// 错令牌 → 401。
	recBadTok := doManager(t, h, http.MethodGet, "/api/v1/certs", "", map[string]string{
		serviceTokenHeader: "wrong-token-entirely",
		actorUIDHeader:     "usr-admin123",
		actorRoleHeader:    "ADMIN",
	}, "")
	requireManagerCode(t, recBadTok, http.StatusUnauthorized, errs.CodeUnauthorized)

	// 合法令牌 + admin 头 → certs 管理读面 200(既有 admin 腿经合成
	// cookie 原样工作)。
	recAdmin := doManager(t, h, http.MethodGet, "/api/v1/certs", "", adminHeaders(), "")
	if recAdmin.Code != http.StatusOK {
		t.Fatalf("admin certs: status %d body %s", recAdmin.Code, recAdmin.Body.String())
	}

	// 合法令牌 + USER 头 → 管理面 403(逐请求独立鉴权)。
	recUser := doManager(t, h, http.MethodGet, "/api/v1/certs", "", userHeaders(), "")
	requireManagerCode(t, recUser, http.StatusForbidden, errs.CodePermissionDenied)

	// 角色词形门外(既非 ADMIN 也非 USER)→ 401。
	recBadRole := doManager(t, h, http.MethodGet, "/api/v1/certs", "", map[string]string{
		serviceTokenHeader: testServiceToken,
		actorUIDHeader:     "usr-admin123",
		actorRoleHeader:    "SUPERUSER",
	}, "")
	requireManagerCode(t, recBadRole, http.StatusUnauthorized, errs.CodeUnauthorized)

	// UID 缺席 → 401。
	recNoUID := doManager(t, h, http.MethodGet, "/api/v1/certs", "", map[string]string{
		serviceTokenHeader: testServiceToken,
		actorRoleHeader:    "ADMIN",
	}, "")
	requireManagerCode(t, recNoUID, http.StatusUnauthorized, errs.CodeUnauthorized)

	// 客户端自带 cookie(伪造会话)不构成认证:无令牌时 401……
	recForgedCookie := doManager(t, h, http.MethodGet, "/api/v1/certs", "",
		map[string]string{actorUIDHeader: "usr-admin123", actorRoleHeader: "ADMIN"},
		"naslo_session=anything-the-client-minted")
	requireManagerCode(t, recForgedCookie, http.StatusUnauthorized, errs.CodeUnauthorized)

	// ……有令牌时合法通过(门剥净客户端 cookie、注入自己的合成值——
	// 客户端 cookie 不进入 Manager 的 api 面)。
	recWithGarbageCookie := doManager(t, h, http.MethodGet, "/api/v1/certs", "",
		adminHeaders(), "naslo_session=garbage-client-cookie")
	if recWithGarbageCookie.Code != http.StatusOK {
		t.Fatalf("admin certs with client cookie: status %d body %s", recWithGarbageCookie.Code, recWithGarbageCookie.Body.String())
	}
}

// TestManagerStatusBuildHostFacesRequireAdmin 钉三读面的独立 admin 角色门
// (naslo-7z3y0):服务令牌门核验的是「持部署秘密的调用方」,角色事实在
// 合成 cookie 里——USER 主体到达这三面必须 403(§1.1「Manager 每个 API
// 仍独立鉴权」;ptcm B 裁决下代理对 USER 全挡,本腿是纵深),admin 照常
// 可读。旧钉(USER 可读 build)随本收紧改判。
func TestManagerStatusBuildHostFacesRequireAdmin(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler
	for _, path := range []string{"/api/v1/status", "/api/v1/status/history", "/api/v1/build", "/api/v1/host"} {
		requireManagerCode(t, doManager(t, h, http.MethodGet, path, "", userHeaders(), ""),
			http.StatusForbidden, errs.CodePermissionDenied)
		// admin 腿:build/host 答 200;status/status-history 在无新鲜
		// 健康观察时答 409 OBSERVATION_STALE(诚实新鲜度,角色门已过)。
		rec := doManager(t, h, http.MethodGet, path, "", adminHeaders(), "")
		if rec.Code != http.StatusOK &&
			!(strings.Contains(path, "status") && rec.Code == http.StatusConflict) {
			t.Fatalf("admin %s: status %d body %s", path, rec.Code, rec.Body.String())
		}
	}
	// 未挂载命名空间:typed 404,不以 HTML 伪装。/ui 同列:naslo-rpjx
	// Phase 3 单一 Web 构建裁决后 Manager 不再服务任何 Web 静态面
	// (manager 模块是主 dist 内的懒加载 chunk,由 Core 唯一托管),
	// /ui/* 与其他未知命名空间一样答 typed 404。
	recUnknown := doManager(t, h, http.MethodGet, "/manager-ui/x", "", adminHeaders(), "")
	requireManagerCode(t, recUnknown, http.StatusNotFound, errs.CodeNotFound)
	recUI := doManager(t, h, http.MethodGet, "/ui/manager-entry.js", "", adminHeaders(), "")
	requireManagerCode(t, recUI, http.StatusNotFound, errs.CodeNotFound)
}

// TestManagerManagementWriteLeavesContentPlaneTablesEmpty 是无双写证明:
// 走管理写动词(自检日程登记,管理面事实)后,Manager 自持库的内容面表
// (storage/files/protection/sync/content——§1.1 归 Core 库的表)恒零行。
// sharing 例外(naslo-lxg8 挂载):share_bindings 是 Manager 自有台账表,
// 挂载的 sharing 面可写,不在恒零清单(归属钉在
// sharingmount_test.go);shared_folders/share_folder_grants 仍恒零
// (folder/grant 事实归 Core,无双写证明在挂载形态下保持)。
func TestManagerManagementWriteLeavesContentPlaneTablesEmpty(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler

	// 管理写动词:自检日程登记(POST /api/v1/system/selftest/schedules,
	// admin 门)——落在 Manager 库的 maintenance_tasks(管理面表)。
	recAdd := doManager(t, h, http.MethodPost, "/api/v1/system/selftest/schedules",
		`{"name":"nightly","dailyAtUTC":"02:30"}`, adminHeaders(), "")
	if recAdd.Code != http.StatusCreated && recAdd.Code != http.StatusOK {
		t.Fatalf("selftest schedule add: status %d body %s", recAdd.Code, recAdd.Body.String())
	}
	// 写后必观察:列表读回登记行。
	recList := doManager(t, h, http.MethodGet, "/api/v1/system/selftest/schedules", "", adminHeaders(), "")
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), "nightly") {
		t.Fatalf("selftest schedules: status %d body %s", recList.Code, recList.Body.String())
	}

	// 无双写断言:内容面表全部零行(经装配持有的同一控制库连接读——
	// 表存在(完整迁移链)但 Manager 的任何装配与动词不写它们)。
	ctx := context.Background()
	contentTables := []string{
		// storage/space 台账(§1.1:归 Core 库)。
		"storage_spaces", "space_bindings", "storage_grants",
		// sharing 的 folder/grant 事实(§1.1:归 Core 库;share_bindings
		// 不在列——Manager 自有台账表,naslo-lxg8 挂载起可写)。
		// smb_account_gates 同样不在列:它是 SMB 账号供给的代次运营账本
		// (naslo-7i4z 裁决——「查门→宿主写→记账」窗须与宿主效应同进
		// 程),归 Manager 库;身份事实(principals/identity_protocol_
		// credentials)仍恒零(identity_support_absent_test.go 另钉)。
		"shared_folders", "share_folder_grants",
		// files/回收站/传输面。
		"file_op_items", "file_trash_items", "file_trash_policies",
		"upload_sessions", "upload_chunks",
		// protection/sync/content 面。
		"backup_tasks", "sync_jobs", "sync_endpoints", "sync_runs",
		"content_index_policies", "content_index_docs",
		"quota_usage", "quota_limits",
		// 集成面(media/photos 归 Core)。
		"jellyfin_instances", "immich_instances",
	}
	for _, table := range contentTables {
		assertTableEmpty(t, ctx, asm.db, table)
	}
}

// assertTableEmpty 断言表存在且零行;表缺席(表名漂移)是测试自身的过
// 时,显式红。
func assertTableEmpty(t *testing.T, ctx context.Context, db *sqlite.DB, table string) {
	t.Helper()
	var name string
	err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT name FROM sqlite_master WHERE type='table' AND name = ?", table).Scan(&name)
	})
	if err == sql.ErrNoRows {
		t.Fatalf("table %s does not exist in the manager db (migration chain changed? update the pinned list)", table)
	}
	if err != nil {
		t.Fatalf("lookup table %s: %v", table, err)
	}
	var n int
	err = db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	if n != 0 {
		t.Fatalf("content-plane table %s has %d row(s) after a management write — the manager must never write the core's tables", table, n)
	}
}

func requireManagerCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code errs.Code) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	if got := env.Error.Code; string(got) != string(code) {
		t.Fatalf("error code = %q, want %q", got, code)
	}
}

// TestManagerLifecycle 是 Start/Close 生命周期钉测:观察循环组启停幂等、
// 双重 Start typed 拒绝。
func TestManagerLifecycle(t *testing.T) {
	asm, _ := assembleManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := asm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := asm.Start(ctx); err == nil || !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("double Start err = %v, want typed INTERNAL", err)
	}
	// Close 幂等(第二轮零值路径不炸)。
	if err := asm.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
