package api

// storage_migrations 传输面钉测(naslo-d3z.2):路由存在性(Migration
// surface 注入才有)、会话门、严格解码、typed 透传(MIGRATION_WRITE_
// WINDOW_OPEN / MIGRATION_VERIFY_FAILED / MIGRATION_NOT_ADJUDICABLE)、
// 空集是 [] 不是 null。域语义(三态状态机、失败不丢源)在
// internal/domain/storage 钉死;本面只钉传输投影。

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// fakeMigrationSurface 是 StorageMigrationSurface 替身。
type fakeMigrationSurface struct {
	migrateReq      StorageMigrateRequest
	migrateActor    string
	migrateUID      string
	adjudicateActor string
	views           []StorageMigrationView
	view            StorageMigrationView
	err             error
}

func (f *fakeMigrationSurface) Migrate(_ context.Context, actor string, spaceUID string, req StorageMigrateRequest) (StorageMigrationView, error) {
	f.migrateActor = actor
	f.migrateUID = spaceUID
	f.migrateReq = req
	if f.err != nil {
		return StorageMigrationView{}, f.err
	}
	return f.view, nil
}

func (f *fakeMigrationSurface) ListMigrations(_ context.Context, _ string) ([]StorageMigrationView, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.views, nil
}

func (f *fakeMigrationSurface) GetMigration(_ context.Context, uid string) (StorageMigrationView, error) {
	f.migrateUID = uid
	if f.err != nil {
		return StorageMigrationView{}, f.err
	}
	return f.view, nil
}

func (f *fakeMigrationSurface) Adjudicate(_ context.Context, actor string, uid string) (StorageMigrationView, error) {
	f.adjudicateActor = actor
	f.migrateUID = uid
	if f.err != nil {
		return StorageMigrationView{}, f.err
	}
	return f.view, nil
}

func newMigrationAPITest(t *testing.T, withMigration bool) (*httptest.Server, *fakeStorageSurface, *fakeMigrationSurface, *http.Client) {
	t.Helper()
	surface := &fakeStorageSurface{}
	migration := &fakeMigrationSurface{}
	deps := StorageSpacesDeps{
		Surface:            surface,
		Sessions:           storageSpacesTestSession{principal: SessionPrincipal{UID: "usr-1", Name: "admin"}},
		Authorize:          func(SessionPrincipal) error { return nil },
		MigrationAuthorize: func(SessionPrincipal) error { return nil }, // 迁移执行门放行(naslo-7pn 钉测另设)
	}
	if withMigration {
		deps.Migration = migration
	}
	svc, err := NewStorageSpacesService(deps)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	server := httptest.NewServer(svc.Handler())
	t.Cleanup(server.Close)
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(server.URL)
	jar.SetCookies(u, []*http.Cookie{{Name: SessionCookieName, Value: "storage-test-token"}})
	return server, surface, migration, &http.Client{Jar: jar}
}

// 迁移路由只在 Migration surface 注入时存在(nil = 面缺席,404;既有
// 创建/销毁/配额装配不受影响)。
func TestMigrationRoutesPresenceFollowsDependency(t *testing.T) {
	server, surface, _, client := newMigrationAPITest(t, false)
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/migrate", `{"fsType":"ext4"}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("absent surface: status = %d, want 404", resp.StatusCode)
	}
	// 既有面照常工作。
	surface.planView = StoragePlanView{Goal: "SINGLE_DISK", Coverage: "NONE"}
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/plan", `{"goal":"SINGLE_DISK"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("existing plan face broken: status = %d", resp.StatusCode)
	}

	server2, _, _, client2 := newMigrationAPITest(t, true)
	resp = storagePost(t, client2, server2.URL+"/api/v1/storage/spaces/spc-1/migrate", `{"fsType":"ext4"}`)
	if resp.StatusCode == http.StatusNotFound {
		t.Fatalf("injected surface: migrate route must exist")
	}
}

// 迁移端点投影与 typed 透传:写入窗口拒绝保留源(MIGRATION_WRITE_WINDOW_
// OPEN,409)、摘要不一致拒绝(MIGRATION_VERIFY_FAILED)、UNCERTAIN 以
// 200 + outcome 如实投影(结果不明不是 5xx)。
func TestMigrationMigratePassthrough(t *testing.T) {
	server, _, migration, client := newMigrationAPITest(t, true)
	migration.view = StorageMigrationView{
		UID: "smig-1", SpaceUID: "spc-1", Phase: "VALIDATE", Outcome: "SUCCEEDED",
		TargetMajorMinor: "8:32", TargetFsUUID: "fresh-tgt",
		SourceFsUUID: "pool-fs", SourceDigest: "aa", TargetDigest: "aa",
		Note: "paused:smb",
	}
	body := `{"deviceMajorMinor":"8:32","deviceRef":"/dev/disk/by-id/wwn-W-32",
		"expectedWwn":"W-32","fsType":"ext4","stagingMountPoint":"/mnt/stage"}`
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/migrate", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if migration.migrateUID != "spc-1" || migration.migrateReq.DeviceRef != "/dev/disk/by-id/wwn-W-32" ||
		migration.migrateReq.StagingMountPoint != "/mnt/stage" {
		t.Fatalf("surface req = uid %s req %+v", migration.migrateUID, migration.migrateReq)
	}
	if migration.migrateActor != "usr-1" {
		t.Fatalf("migration actor = %q, want authenticated session usr-1", migration.migrateActor)
	}
	raw := storageSpacesReadAll(t, resp)
	if !strings.Contains(raw, `"outcome":"SUCCEEDED"`) {
		t.Fatalf("projection missing outcome: %s", raw)
	}

	// 写入窗口不能证明外部写停止:保留源,409 + 码逐字透传。
	migration.err = errs.E(storage.CodeMigrationWriteWindowOpen, "cannot prove writes stopped")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/migrate", body)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("write-window status = %d, want 409", resp.StatusCode)
	}
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"MIGRATION_WRITE_WINDOW_OPEN"`) {
		t.Fatalf("write-window code must pass through verbatim")
	}

	// 摘要不一致:MIGRATION_VERIFY_FAILED。
	migration.err = errs.E(storage.CodeMigrationVerifyFailed, "digest divergence")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/migrate", body)
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"MIGRATION_VERIFY_FAILED"`) {
		t.Fatalf("verify-failed code must pass through verbatim")
	}

	// UNCERTAIN 是 200 + 如实行投影(交恢复判定,不是传输错误)。
	migration.err = nil
	migration.view = StorageMigrationView{UID: "smig-2", SpaceUID: "spc-1",
		Phase: "PREPARE", Outcome: "UNCERTAIN",
		FailCode: "OPERATION_UNCERTAIN", FailReason: "PREPARE_EFFECT_UNPROVEN"}
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/migrate", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("uncertain status = %d, want 200 (结果不明以事实应答)", resp.StatusCode)
	}
	if !strings.Contains(storageSpacesReadAll(t, resp), `"outcome":"UNCERTAIN"`) {
		t.Fatalf("uncertain projection missing outcome")
	}

	// 严格解码:unknown field = 422。
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/migrate", `{"fsType":"ext4","nope":1}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field status = %d, want 422", resp.StatusCode)
	}
}

// 列表/读行/恢复判定:空集是 [] 不是 null;NOT_ADJUDICABLE 逐字透传。
func TestMigrationListGetAdjudicate(t *testing.T) {
	server, _, migration, client := newMigrationAPITest(t, true)
	at := time.Now().UTC().Format(time.RFC3339)
	migration.views = []StorageMigrationView{{UID: "smig-1", SpaceUID: "spc-1",
		Phase: "SWITCH", Outcome: "FAILED", FailReason: "SWITCH_NOT_LANDED",
		CreatedAt: at, UpdatedAt: at}}
	resp, err := client.Get(server.URL + "/api/v1/storage/spaces/spc-1/migrations")
	if err != nil {
		t.Fatalf("get list: %v", err)
	}
	raw := storageSpacesReadAll(t, resp)
	if !strings.Contains(raw, `"outcome":"FAILED"`) || strings.Contains(raw, `"migrations":null`) {
		t.Fatalf("list projection = %s", raw)
	}

	// 空集是 [] 不是 null。
	migration.views = nil
	resp, err = client.Get(server.URL + "/api/v1/storage/spaces/spc-empty/migrations")
	if err != nil {
		t.Fatalf("get empty list: %v", err)
	}
	if strings.Contains(storageSpacesReadAll(t, resp), "null") {
		t.Fatalf("empty history must serialize as []")
	}

	// 恢复判定:终态行 typed 拒绝逐字透传(终态不复活)。
	migration.err = errs.E(storage.CodeMigrationNotAdjudicable, "terminal rows are evidence, never revived")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/migrations/smig-1/adjudicate", `{}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("adjudicate status = %d, want 409", resp.StatusCode)
	}
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"MIGRATION_NOT_ADJUDICABLE"`) {
		t.Fatalf("not-adjudicable code must pass through verbatim")
	}

	// 结算成功:200 + 行投影。
	migration.err = nil
	migration.view = StorageMigrationView{UID: "smig-1", SpaceUID: "spc-1",
		Phase: "VALIDATE", Outcome: "SUCCEEDED"}
	resp = storagePost(t, client, server.URL+"/api/v1/storage/migrations/smig-1/adjudicate", `{}`)
	if resp.StatusCode != http.StatusOK || !strings.Contains(storageSpacesReadAll(t, resp), `"outcome":"SUCCEEDED"`) {
		t.Fatalf("adjudicate success projection failed")
	}
	if migration.adjudicateActor != "usr-1" {
		t.Fatalf("adjudication actor = %q, want authenticated session usr-1", migration.adjudicateActor)
	}

	// 读行 404 透传。
	migration.err = errs.E(errs.CodeNotFound, "migration attempt not found")
	resp, err = client.Get(server.URL + "/api/v1/storage/migrations/smig-missing")
	if err != nil {
		t.Fatalf("get migration: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing row status = %d, want 404", resp.StatusCode)
	}
}

// 会话门同样覆盖迁移端点。
func TestMigrationGuardRequiresSession(t *testing.T) {
	server, _, _, _ := newMigrationAPITest(t, true)
	bare := &http.Client{}
	resp := storagePost(t, bare, server.URL+"/api/v1/storage/spaces/spc-1/migrate", `{"fsType":"ext4"}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (会话门)", resp.StatusCode)
	}
}
