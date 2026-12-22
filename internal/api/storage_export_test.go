package api

// storage_export_test.go — naslo-rir3 ZFS export 腿的传输面钉测:export/
// import-exported 路由的存在、会话门→管理角色门→形状门的顺序、域 typed
// 拒绝逐字透传与视图投影。域语义(EXPORTED 态、Unavailable 收据、身份钉
// 导入)在 internal/domain/storage/export_pool_test.go 钉死。

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// TestStorageSpacesExportEndpointsPassthrough:export/import 两端点的门序
// 与投影。
func TestStorageSpacesExportEndpointsPassthrough(t *testing.T) {
	server, surface, client := newStorageSpacesTest(t)

	// 会话门:未认证 401(先于角色门与形状门)。
	bare := &http.Client{}
	for _, path := range []string{
		"/api/v1/storage/spaces/spc-1/export",
		"/api/v1/storage/spaces/spc-1/import-exported",
	} {
		resp := storagePost(t, bare, server.URL+path, "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s = %d, want 401", path, resp.StatusCode)
		}
	}

	// 成功腿:export 收据视图(state=EXPORTED + availability=Unavailable)。
	surface.exportView = StorageZFSExportView{
		SpaceUID: "spc-1", RecordUID: "zfsr-1", PoolName: "nsl-0123456789abcdef",
		PoolGUID: "13584463017994821388", State: "EXPORTED", Availability: "Unavailable",
	}
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/export", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("export = %d: %s", resp.StatusCode, storageSpacesReadAll(t, resp))
	}
	if surface.exportUID != "spc-1" {
		t.Fatalf("surface got uid %q", surface.exportUID)
	}
	// actor 透传(naslo-f0sv:storage.export 审计行随域结算事务落账,主体
	// 来自会话门)。
	if surface.exportActor != "usr-1" {
		t.Fatalf("export actor = %q, want the session principal usr-1", surface.exportActor)
	}
	raw := storageSpacesReadAll(t, resp)
	if !strings.Contains(raw, `"state":"EXPORTED"`) || !strings.Contains(raw, `"availability":"Unavailable"`) {
		t.Fatalf("export projection missing the confirmed-offline facts: %s", raw)
	}

	// 成功腿:import 结算视图(state=MOUNTED + mountPoint)。
	surface.importView = StorageZFSImportView{
		SpaceUID: "spc-1", RecordUID: "zfsr-1", PoolName: "nsl-0123456789abcdef",
		PoolGUID: "13584463017994821388", State: "MOUNTED", MountPoint: "/srv/spaces/tank",
	}
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/import-exported", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import = %d: %s", resp.StatusCode, storageSpacesReadAll(t, resp))
	}
	if surface.importUID != "spc-1" {
		t.Fatalf("surface got uid %q", surface.importUID)
	}
	if surface.importActor != "usr-1" {
		t.Fatalf("import actor = %q, want the session principal usr-1", surface.importActor)
	}
	if raw := storageSpacesReadAll(t, resp); !strings.Contains(raw, `"state":"MOUNTED"`) {
		t.Fatalf("import projection missing the settled state: %s", raw)
	}

	// 域 typed 拒绝逐字透传:已 EXPORTED 行再 export = 生命周期冲突(409)。
	surface.err = errs.E(errs.CodeOperationInProgress,
		"zfs record zfsr-1 is EXPORTED: export expects PENDING|MOUNTED", "uid", "zfsr-1", "state", "EXPORTED")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/export", "")
	if resp.StatusCode != errs.CodeOperationInProgress.HTTPStatus() {
		t.Fatalf("double export = %d, want 409", resp.StatusCode)
	}
	if raw := storageSpacesReadAll(t, resp); !strings.Contains(raw, `"code":"OPERATION_IN_PROGRESS"`) {
		t.Fatalf("lifecycle conflict must pass through verbatim: %s", raw)
	}
}

// TestStorageSpacesExportEndpointsAdminGate:管理角色门先于形状门——非
// admin 主体 403 且面零接触(naslo-t80 家族;export 是池空间的服务编排
// 管理动作)。
func TestStorageSpacesExportEndpointsAdminGate(t *testing.T) {
	surface := &fakeStorageSurface{}
	svc, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:   surface,
		Sessions:  storageSpacesTestSession{principal: SessionPrincipal{UID: "usr-1", Name: "admin"}},
		Authorize: func(SessionPrincipal) error { return errs.E(errs.CodePermissionDenied, "admin only") },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	gated := httptest.NewServer(svc.Handler())
	t.Cleanup(gated.Close)
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(gated.URL)
	jar.SetCookies(u, []*http.Cookie{{Name: SessionCookieName, Value: "storage-test-token"}})
	client := &http.Client{Jar: jar}

	for _, path := range []string{
		"/api/v1/storage/spaces/spc-1/export",
		"/api/v1/storage/spaces/spc-1/import-exported",
	} {
		resp := storagePost(t, client, gated.URL+path, "")
		if resp.StatusCode != errs.CodePermissionDenied.HTTPStatus() {
			t.Fatalf("%s = %d, want 403 (admin gate before shape)", path, resp.StatusCode)
		}
	}
	if surface.exportUID != "" || surface.importUID != "" {
		t.Fatalf("refused requests must not reach the surface (export=%q import=%q)", surface.exportUID, surface.importUID)
	}
}
