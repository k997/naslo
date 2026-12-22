//go:build linux

package main

// manager_namespace_test.go — manager 命名空间形态钉(naslo-mht4,harness
// contentd 化)。退役的 nasd 形态是「合一装配 + 进程内别名腿」:管理面
// 同时以原生 /api/v1/* 与 /api/v1/manager/* 两个前缀在场。退役后
// harness 与产品同形:
//   - 带管理面:管理面只以 /api/v1/manager/* 存在(与 contentd 同源代理
//     的唯一浏览器形状同词汇),原生前缀上没有第二入口;
//   - -no-manager(不起 nas-manager 的单进程替身表达):整个命名空间不
//     挂载,前缀答路由级 typed 404,capabilities 的 manager 行报
//     installed=false(与 contentd 缺省装配同形,naslo-e5td)。
//
// 门与词形与两进程部署对齐:命名空间在 BuildMux 的 /api/v1 会话门内
// (未认证 401 即路由在场),命名空间内缺席面答与根 mux 同一的
// apiV1 兜底信封(assembly.APIV1NotFound 复用)。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/testutil"
)

// newTestHarnessNoManager 是 newTestHarness 的 -no-manager 变体(同一
// TempDir/竖切标记/Close 纪律)。
func newTestHarnessNoManager(t *testing.T) (*Harness, *httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	testutil.MarkVerticalSession(t, dir)
	h, err := newHarness(HarnessConfig{DataDir: dir, NoManager: true})
	if err != nil {
		t.Fatalf("newHarness: %v", err)
	}
	t.Cleanup(func() { _ = h.Close() })
	srv := httptest.NewServer(h.Handler)
	t.Cleanup(srv.Close)
	return h, srv, dir
}

func TestManagerNamespaceWired(t *testing.T) {
	h, srv, _ := newTestHarness(t, false)
	creds := establishSession(t, srv, h.BootstrapToken())

	// 1. 命名空间在场:未认证请求答 401(会话门),不是 404——管理面真实
	// 挂在前缀上(与 contentd 代理挂在 routes 表的同一层级)。
	for _, p := range []string{"/api/v1/manager/sharing/folders", "/api/v1/manager/storage/spaces"} {
		res, body := harnessRequest(t, srv, http.MethodGet, p, "", harnessCreds{})
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("GET %s unauthenticated: %d %s, want 401 (route present under the session gate)", p, res.StatusCode, body)
		}
	}

	// 2. 带会话读通:罐头管理面在命名空间内如实服务。
	res, body := harnessRequest(t, srv, http.MethodGet, "/api/v1/manager/sharing/folders", "", creds)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/manager/sharing/folders: %d %s, want 200", res.StatusCode, body)
	}

	// 3. 原生前缀没有第二入口(nasd 合一语义退役):/api/v1/sharing 路由
	// 级缺席,typed 404 信封,不是会话门的 401。
	res, body = harnessRequest(t, srv, http.MethodGet, "/api/v1/sharing/folders", "", creds)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /api/v1/sharing/folders: %d %s, want typed 404 (no native second entrance)", res.StatusCode, body)
	}
	if !strings.Contains(body, `"NOT_FOUND"`) {
		t.Fatalf("GET /api/v1/sharing/folders body %s, want the typed 404 envelope", body)
	}

	// 4. 命名空间内缺席面:同根 mux 词形的 apiV1 兜底信封(与 contentd
	// 代理不可达 Manager 的路径之外的「面缺席」同形)。
	res, body = harnessRequest(t, srv, http.MethodGet, "/api/v1/manager/network", "", creds)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /api/v1/manager/network: %d %s, want typed 404", res.StatusCode, body)
	}
	if !strings.Contains(body, "naslo: no route is mounted under /api/v1") {
		t.Fatalf("GET /api/v1/manager/network body %s, want the apiV1 fallback envelope", body)
	}
}

func TestManagerNamespaceAbsentOnNoManager(t *testing.T) {
	h, srv, _ := newTestHarnessNoManager(t)
	creds := establishSession(t, srv, h.BootstrapToken())

	// 1. 命名空间整体不挂载:前缀答路由级 typed 404(不带会话门 401——
	// 路由不存在,与 contentd 缺省装配对 /api/v1/manager/* 的回答同形)。
	for _, p := range []string{"/api/v1/manager/sharing/folders", "/api/v1/manager"} {
		res, body := harnessRequest(t, srv, http.MethodGet, p, "", creds)
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s on -no-manager: %d %s, want typed 404 (namespace absent)", p, res.StatusCode, body)
		}
		if !strings.Contains(body, `"NOT_FOUND"`) {
			t.Fatalf("GET %s body %s, want the typed 404 envelope", p, body)
		}
	}

	// 2. capabilities 的 manager 行报 installed=false(管理面缺席的诚实
	// 投影;naslo-e5td:与 contentd 缺省装配逐字同形——行在场而事实为
	// 假,不是省行。前端据此区分「没有 manager 的部署」与「能力不可读」。)
	res, body := harnessRequest(t, srv, http.MethodGet, "/api/v1/capabilities", "", creds)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/capabilities: %d %s, want 200", res.StatusCode, body)
	}
	if !strings.Contains(body, `"manager"`) {
		t.Fatalf("capabilities on -no-manager must report the manager row with installed=false: %s", body)
	}
	if !strings.Contains(body, `"installed":false`) {
		t.Fatalf("capabilities on -no-manager must project installed=false: %s", body)
	}

	// 3. 对照:带管理面的 harness 报 manager 行(命名空间在场 = manager
	// 轴的安装事实)。
	hw, srvw, _ := newTestHarness(t, false)
	credsW := establishSession(t, srvw, hw.BootstrapToken())
	res, body = harnessRequest(t, srvw, http.MethodGet, "/api/v1/capabilities", "", credsW)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"manager"`) {
		t.Fatalf("capabilities with the manager namespace: %d %s, want the manager row", res.StatusCode, body)
	}
}
