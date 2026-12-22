package api

// admin_gate_test.go — 管理面角色门横向收口钉测(naslo-t80,2026-10-07 api
// P2-1 审查):storage 创建/销毁族、network 变更族、sharing 写族与实例范围
// 授权、externalrepo 登记簿生命周期、sync_endpoints 登记簿、trash purge
// 的 admin 门。每面钉四件事:
//
//  1. 无角色 403 逐字(PERMISSION_DENIED + 与 cmd/nasd 装配逐字一致的
//     message);
//  2. 门放行时动作照常到达域 surface(admin 过);
//  3. 门次序 = 会话门 → 角色门 → 形状门(无会话 401 先于一切;有会话无
//     角色时,坏形状的请求答 403 而不是 422/428——角色门在形状门之前);
//  4. 构造期 nil 门拒绝(fail-open 禁止,certs.go 同裁决)。
//
// 纯读面(plan/topology/网络观察/sharing 读/浏览/列表/个人对象动词)在
// 拒绝门下仍 200——钉「门只收管理写,不顺带走窄读面」的裁决边界。
//
// 二期(naslo-7pn,2026-10-07 裁决):storage quota 写面(PUT/DELETE)、
// 迁移族(migrate/adjudicate)、trash 策略写面(policies PUT/DELETE)、
// sync 任务写面(POST jobs/resolve/authorize-deletion/rebaseline)四族
// 同判 admin-only,四钉同型追加在文件尾。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// t80DenyGate 是可编程门:与 cmd/nasd 装配闭包同构(admin 判定在装配,
// 测试里以同形 typed 拒绝钉信封)。
func t80DenyGate(denied *bool, message string) func(SessionPrincipal) error {
	return func(p SessionPrincipal) error {
		if *denied {
			return errs.E(errs.CodePermissionDenied, message, "principal", p.UID)
		}
		return nil
	}
}

// t80Storage 返回带可编程管理门的 storage spaces 面。
func t80Storage(t *testing.T, denied *bool) (*StorageSpacesService, *fakeStorageSurface) {
	t.Helper()
	surface := &fakeStorageSurface{}
	svc, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:   surface,
		Sessions:  storageSpacesTestSession{principal: SessionPrincipal{UID: "usr-op", Name: "op"}},
		Authorize: StorageSpacesAuthorizer(t80DenyGate(denied, "storage spaces: space creation and destruction require the admin role")),
	})
	if err != nil {
		t.Fatalf("storage spaces service: %v", err)
	}
	return svc, surface
}

func t80Do(t *testing.T, h http.Handler, method, path, body, session string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// t80AssertVerbatim403 钉 403 信封:状态 + PERMISSION_DENIED 码 + message
// 逐字 + principal details(装配闭包的形状)。
func t80AssertVerbatim403(t *testing.T, rec *httptest.ResponseRecorder, message string) {
	t.Helper()
	if rec.Code != errs.CodePermissionDenied.HTTPStatus() {
		t.Fatalf("status = %d body=%s, want %d", rec.Code, rec.Body.String(), errs.CodePermissionDenied.HTTPStatus())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"code":"PERMISSION_DENIED"`) {
		t.Fatalf("body lacks PERMISSION_DENIED code: %s", body)
	}
	if !strings.Contains(body, message) {
		t.Fatalf("body lacks verbatim message %q: %s", message, body)
	}
}

// TestT80StorageSpacesAdminGate:创建/销毁族 admin 门(§5.1/§11.2),
// plan 纯读保持会话门;构造期 nil 门拒绝。
func TestT80StorageSpacesAdminGate(t *testing.T) {
	denied := true
	svc, surface := t80Storage(t, &denied)
	h := svc.Handler()
	const msg = "storage spaces: space creation and destruction require the admin role"
	const sess = "storage-test-token"

	// 会话门先于一切:无会话(门在拒)→ 401,不是 403。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/storage/spaces/create-disk", `{"name":"m"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401 (会话门 → 角色门)", rec.Code)
	}

	// 门次序:会话在、角色拒、形状坏(unknown field 本应 422)→ 403。
	rec := t80Do(t, h, http.MethodPost, "/api/v1/storage/spaces/create-disk", `{"bogus":1}`, sess)
	t80AssertVerbatim403(t, rec, msg)

	// 无角色逐字 403 扫创建/销毁族全端点;域 surface 零触达。
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/storage/spaces/create-disk", `{"name":"m","deviceMajorMinor":"8:0","deviceRef":"/dev/block/8:0","mountPoint":"/srv/m","fsType":"ext4"}`},
		{http.MethodPost, "/api/v1/storage/spaces/create-redundant", `{"name":"r","layout":"BTRFS_SINGLE","members":[],"mountPoint":"/srv/r"}`},
		{http.MethodPost, "/api/v1/storage/spaces/sp-1/destroy-precheck", ""},
		{http.MethodPost, "/api/v1/storage/spaces/sp-1/destroy-plan", ""},
		{http.MethodPost, "/api/v1/storage/spaces/sp-1/destroy", `{"anchor":"a","confirm":true}`},
	} {
		rec := t80Do(t, h, tc.method, tc.path, tc.body, sess)
		t80AssertVerbatim403(t, rec, msg)
	}
	if surface.createReq.Name != "" || surface.redundantReq.Name != "" || surface.precheck != "" || surface.planUID != "" || surface.destroyID != "" {
		t.Fatal("denied write family must not reach the domain surface")
	}

	// 读面在拒绝门下照常(plan 纯读,保持会话门)。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/storage/spaces/plan", `{"goal":"SINGLE_DISK"}`, sess); rec.Code != http.StatusOK {
		t.Fatalf("plan under denied gate = %d, want 200 (读面不收窄)", rec.Code)
	}

	// admin 过:门放行后动作到达域 surface。
	denied = false
	rec = t80Do(t, h, http.MethodPost, "/api/v1/storage/spaces/create-disk",
		`{"name":"m","deviceMajorMinor":"8:0","deviceRef":"/dev/block/8:0","mountPoint":"/srv/m","fsType":"ext4"}`, sess)
	if rec.Code != http.StatusOK || surface.createReq.Name != "m" {
		t.Fatalf("allowed create-disk = %d createReq=%+v, want 200 + surface reached", rec.Code, surface.createReq)
	}

	// 构造期 nil 门拒绝(fail-open 禁止)。
	if _, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:  &fakeStorageSurface{},
		Sessions: storageSpacesTestSession{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil authorizer err = %v, want INTERNAL", err)
	}
}

// TestT80NetworkAdminGate:变更族(preview/apply)admin 门(§10/§11.2),
// 观察读面保持会话门。
func TestT80NetworkAdminGate(t *testing.T) {
	denied := true
	svc, err := NewNetworkService(NetworkDeps{
		Facade:    &fakeNetworkFacade{},
		Sessions:  fakeNetworkSessions{},
		Authorize: NetworkAuthorizer(t80DenyGate(&denied, "network: configuration changes require the admin role")),
	})
	if err != nil {
		t.Fatalf("network service: %v", err)
	}
	h := svc.Handler()
	const msg = "network: configuration changes require the admin role"
	const sess = networkTestSession

	// 会话门先于一切。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/network/changes/apply", `{}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	// 门次序:角色拒 + 形状坏 → 403 不是 422。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/network/changes/preview", `{"bogus":1}`, sess), msg)
	// 无角色逐字 403:preview 与 apply。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/network/changes/preview", `{}`, sess), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/network/changes/apply", `{}`, sess), msg)
	// 观察读面在拒绝门下照常。
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/network", "", sess); rec.Code != http.StatusOK {
		t.Fatalf("observe under denied gate = %d, want 200 (读面不收窄)", rec.Code)
	}
	// admin 过。
	denied = false
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/network/changes/preview", `{}`, sess); rec.Code != http.StatusOK {
		t.Fatalf("allowed preview = %d, want 200", rec.Code)
	}
}

// TestT80SharingWriteFamilyAdminGate:folder/binding/授权行写族 admin 门
// (§5.2/§6.1),读面保持会话门。
func TestT80SharingWriteFamilyAdminGate(t *testing.T) {
	denied := true
	svc, err := NewSharingService(SharingDeps{
		Surface:   &sharingStubSurface{},
		Sessions:  sharingStubSessions{},
		Authorize: SharingAuthorizer(t80DenyGate(&denied, "sharing: shared folder management requires the admin role")),
	})
	if err != nil {
		t.Fatalf("sharing service: %v", err)
	}
	h := svc.Handler()
	const msg = "sharing: shared folder management requires the admin role"
	const sess = sharingTestSession

	// 会话门先于一切。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/sharing/folders", `{"name":"d"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	// 门次序:角色拒 + 形状坏 → 403 不是 422。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/sharing/folders", `{"bogus":1}`, sess), msg)

	// 写族全端点无角色逐字 403(If-Match 门在角色门之后:缺席也不改答)。
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/sharing/folders", `{"name":"docs","spaceUid":"spx-1","path":"docs"}`},
		{http.MethodPut, "/api/v1/sharing/folders/shf-1", `{"name":"docs","path":"docs","readOnly":false}`},
		{http.MethodDelete, "/api/v1/sharing/folders/shf-1", ""},
		{http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings", `{"protocol":"SMB","shareName":"docs","accessSemantics":"POSIX_PORTABLE"}`},
		{http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings/shb-1/enable", ""},
		{http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings/shb-1/disable", ""},
	} {
		t80AssertVerbatim403(t, t80Do(t, h, tc.method, tc.path, tc.body, sess), msg)
	}

	// 读面在拒绝门下照常。
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/sharing/folders", "", sess); rec.Code != http.StatusOK {
		t.Fatalf("list folders under denied gate = %d, want 200 (读面不收窄)", rec.Code)
	}

	// admin 过:创建到达 201。
	denied = false
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/sharing/folders", `{"name":"docs","spaceUid":"spx-1","path":"docs"}`, sess); rec.Code != http.StatusCreated {
		t.Fatalf("allowed create folder = %d, want 201", rec.Code)
	}
}

// TestT80ExternalRepoRegistryAdminGate:登记簿生命周期(登记/停止管理/
// 重验证)admin 门(§8.1;登记携 restic 密码);浏览/恢复保持会话门。
func TestT80ExternalRepoRegistryAdminGate(t *testing.T) {
	denied := true
	surface := newFakeExternalSurface()
	svc, err := NewExternalRepoService(ExternalRepoDeps{
		Surface:                surface,
		Sessions:               fakeExternalSessions{},
		Authorize:              ExternalRepoAuthorizer(t80DenyGate(&denied, "external repos: repository registration requires the admin role")),
		AuthorizeRestoreTarget: func(context.Context, string, ExternalRestoreRequest) error { return nil },
		// 两道快照读门构造期必填(naslo-ln7c);本测只钉登记簿 admin 门,
		// 浏览/恢复数据面零触达,放行替身与其余门同款。
		AuthorizeSnapshotRead:      func(context.Context, string, string, string) error { return nil },
		AuthorizeSnapshotPathsRead: func(context.Context, string, []string) error { return nil },
	})
	if err != nil {
		t.Fatalf("external service: %v", err)
	}
	h := svc.Handler()
	const msg = "external repos: repository registration requires the admin role"
	const sess = externalTestSession
	const body = `{"engine":"restic","location":"/srv/repo","password":"pw"}`
	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(HeaderIdempotencyKey, "t80-key")
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: sess})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 会话门先于一切。
	noSess := httptest.NewRequest(http.MethodPost, "/api/v1/protection/external/repos", strings.NewReader(body))
	noSess.Header.Set("Content-Type", "application/json")
	noSess.Header.Set(HeaderIdempotencyKey, "t80-key")
	noSessRec := httptest.NewRecorder()
	h.ServeHTTP(noSessRec, noSess)
	if noSessRec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", noSessRec.Code)
	}
	// 门次序:角色拒 + 幂等键缺席(本应 428)→ 403——角色门在键形状门之前。
	keyless := httptest.NewRequest(http.MethodPost, "/api/v1/protection/external/repos", strings.NewReader(body))
	keyless.Header.Set("Content-Type", "application/json")
	keyless.AddCookie(&http.Cookie{Name: SessionCookieName, Value: sess})
	keylessRec := httptest.NewRecorder()
	h.ServeHTTP(keylessRec, keyless)
	t80AssertVerbatim403(t, keylessRec, msg)
	// 无角色逐字 403:登记/停止管理/重验证;域 surface 零触达(密码不过门)。
	t80AssertVerbatim403(t, post("/api/v1/protection/external/repos", body), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodDelete, "/api/v1/protection/external/repos/xrp-1", "", sess), msg)
	t80AssertVerbatim403(t, post("/api/v1/protection/external/repos/xrp-1/verify", ""), msg)
	if surface.registerCalls != 0 {
		t.Fatal("denied register must not reach the domain (credential never sealed)")
	}
	// 登记簿读面同 admin 门(naslo-5exs):列表/单条直接上线仓库 location
	// (s3:/sftp: URI 含主机/桶/路径),与登记同敏感级;域 surface 零触达。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodGet, "/api/v1/protection/external/repos", "", sess), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodGet, "/api/v1/protection/external/repos/xrp-1", "", sess), msg)
	if surface.listCalls != 0 || surface.getCalls != 0 {
		t.Fatal("denied registry reads must not reach the domain (location never leaves)")
	}
	// 浏览/恢复数据面(naslo-xdp3 的用户数据面)不在登记簿管理门内:会话门
	// + 逐快照捕获根读授权,管理门拒时不收窄。
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/protection/external/repos/xrp-1/snapshots", "", sess); rec.Code != http.StatusOK {
		t.Fatalf("snapshots browse under denied registry gate = %d, want 200 (数据面不收窄)", rec.Code)
	}
	// admin 过:登记到达域 surface。
	denied = false
	if rec := post("/api/v1/protection/external/repos", body); rec.Code != http.StatusCreated || surface.registerCalls != 1 {
		t.Fatalf("allowed register = %d calls=%d, want 201 + surface reached", rec.Code, surface.registerCalls)
	}

	// 构造期 nil 门拒绝。
	if _, err := NewExternalRepoService(ExternalRepoDeps{
		Surface: newFakeExternalSurface(), Sessions: fakeExternalSessions{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil authorizer err = %v, want INTERNAL", err)
	}
}

// TestT80SyncEndpointsRegistryAdminGate:端点登记簿(登记/删除)admin 门
// (§8.2;登记携 SFTP 凭据);列表/能力查询保持会话门。
func TestT80SyncEndpointsRegistryAdminGate(t *testing.T) {
	denied := true
	fake := &fakeSyncEndpoints{create: SyncEndpointView{UID: "sep-1", Name: "off"}}
	svc, err := NewSyncService(SyncDeps{
		Surface:           &fakeSyncSurface{ledger: map[string]syncTestLedgerEntry{}},
		Endpoints:         fake,
		EndpointAuthorize: SyncEndpointAuthorizer(t80DenyGate(&denied, "sync: endpoint registration requires the admin role")),
		TaskAuthorize:     func(SessionPrincipal) error { return nil }, // 任务写门放行(7pn 钉测另设)
		Sessions:          fakeSyncSessions{},
		Now:               func() time.Time { return time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("sync service: %v", err)
	}
	h := svc.Handler()
	const msg = "sync: endpoint registration requires the admin role"
	const sess = syncTestSession
	const body = `{"name":"offsite","host":"nas.local","port":22,"username":"u","authMethod":"PASSWORD","password":"x","hostKeyFingerprint":"SHA256:abc"}`

	// 会话门先于一切。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/sync/endpoints", body, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	// 门次序:角色拒 + 形状坏 → 403 不是 422。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/sync/endpoints", `{"bogus":1}`, sess), msg)
	// 无角色逐字 403:登记与删除;域 surface 零触达(凭据不过门)。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/sync/endpoints", body, sess), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodDelete, "/api/v1/sync/endpoints/sep-1", "", sess), msg)
	if fake.createClls != 0 || fake.deleteCalls != 0 {
		t.Fatal("denied register/delete must not reach the endpoint registry")
	}
	// 读面(列表/能力查询)同 admin 门(naslo-5exs):登记簿行是内网拓扑
	// 事实(host/port/username/hostKeyFingerprint/root),与登记同敏感级;
	// 域 surface 零触达。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodGet, "/api/v1/sync/endpoints", "", sess), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodGet, "/api/v1/sync/endpoints/sep-1/capabilities", "", sess), msg)
	if fake.listCalls != 0 || fake.capsClls != 0 {
		t.Fatal("denied registry reads must not reach the endpoint registry (topology never leaves)")
	}
	// admin 过:登记与读面都到达域 surface。
	denied = false
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/sync/endpoints", body, sess); rec.Code != http.StatusCreated || fake.createClls != 1 {
		t.Fatalf("allowed register = %d calls=%d, want 201 + registry reached", rec.Code, fake.createClls)
	}
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/sync/endpoints", "", sess); rec.Code != http.StatusOK || fake.listCalls != 1 {
		t.Fatalf("allowed list = %d calls=%d, want 200 + registry reached", rec.Code, fake.listCalls)
	}
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/sync/endpoints/sep-1/capabilities", "", sess); rec.Code != http.StatusOK || fake.capsClls != 1 {
		t.Fatalf("allowed capabilities = %d calls=%d, want 200 + probe reached", rec.Code, fake.capsClls)
	}
}

// TestT80TrashPurgeAdminGate:purge 提交/确认 admin 门(§6.3:决策集是
// 全部 ACTIVE 条目,全账本破坏性);个人对象动词保持会话门。
func TestT80TrashPurgeAdminGate(t *testing.T) {
	denied := true
	f := &trashFixture{surface: &fakeTrashSurface{}}
	svc, err := NewTrashService(TrashDeps{
		Surface:         f.surface,
		Sessions:        fakeTrashSessions{},
		Authorize:       TrashAuthorizer(t80DenyGate(&denied, "trash: purge requires the admin role")),
		PolicyAuthorize: func(SessionPrincipal) error { return nil }, // 策略门放行(7pn 钉测另设)
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, "2026-10-05T12:00:00Z")
			return n
		},
	})
	if err != nil {
		t.Fatalf("trash service: %v", err)
	}
	h := svc.Handler()
	const msg = "trash: purge requires the admin role"
	const sess = trashTestSession
	purgeReq := func(path string, withKey bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		if withKey {
			req.Header.Set(HeaderIdempotencyKey, "t80-purge")
		}
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: sess})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 会话门先于一切。
	noSess := httptest.NewRequest(http.MethodPost, "/api/v1/files/trash/purge", nil)
	noSess.Header.Set(HeaderIdempotencyKey, "t80-purge")
	noSessRec := httptest.NewRecorder()
	h.ServeHTTP(noSessRec, noSess)
	if noSessRec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", noSessRec.Code)
	}
	// 门次序:角色拒 + 幂等键缺席(本应 428)→ 403——角色门在键形状门之前。
	t80AssertVerbatim403(t, purgeReq("/api/v1/files/trash/purge", false), msg)
	// 无角色逐字 403:提交与确认;域 surface 零触达。
	t80AssertVerbatim403(t, purgeReq("/api/v1/files/trash/purge", true), msg)
	t80AssertVerbatim403(t, purgeReq("/api/v1/files/trash/purge/op-1/confirm", false), msg)
	if f.surface.submitCalls != 0 || f.surface.confirmCalls != 0 {
		t.Fatal("denied purge must not reach the trash surface")
	}
	// 个人对象动词在拒绝门下照常(域按 OriginRel 判权,门不收窄)。
	submit := httptest.NewRequest(http.MethodPost, "/api/v1/files/trash/submit", strings.NewReader(`{"folderUid":"fol-1","rootId":"sp1","path":"docs/a.txt"}`))
	submit.Header.Set("Content-Type", "application/json")
	submit.AddCookie(&http.Cookie{Name: SessionCookieName, Value: sess})
	submitRec := httptest.NewRecorder()
	h.ServeHTTP(submitRec, submit)
	if submitRec.Code != http.StatusOK || f.surface.submitEntryCalls != 1 {
		t.Fatalf("personal submit under denied gate = %d calls=%d, want 200 (个人动词不收门)",
			submitRec.Code, f.surface.submitEntryCalls)
	}
	// admin 过:提交到达账本面。
	denied = false
	if rec := purgeReq("/api/v1/files/trash/purge", true); rec.Code != http.StatusAccepted || f.surface.submitCalls != 1 {
		t.Fatalf("allowed purge = %d calls=%d, want 202 + surface reached", rec.Code, f.surface.submitCalls)
	}

	// 构造期 nil 门拒绝。
	if _, err := NewTrashService(TrashDeps{Surface: &fakeTrashSurface{}, Sessions: fakeTrashSessions{},
		PolicyAuthorize: func(SessionPrincipal) error { return nil }}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil authorizer err = %v, want INTERNAL", err)
	}
}

// TestT80SyncEndpointsConstructorNilAuthorizer:Endpoints 注入而
// EndpointAuthorize 缺席 = 装配错误(与 sharing InstanceAuthorize 同判)。
func TestT80SyncEndpointsConstructorNilAuthorizer(t *testing.T) {
	if _, err := NewSyncService(SyncDeps{
		Surface:       &fakeSyncSurface{ledger: map[string]syncTestLedgerEntry{}},
		Endpoints:     &fakeSyncEndpoints{},
		TaskAuthorize: func(SessionPrincipal) error { return nil },
		Sessions:      fakeSyncSessions{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil endpoint authorizer err = %v, want INTERNAL", err)
	}
}

// ---- 以下 naslo-7pn 二期(2026-10-07 裁决):四族同型四钉。 ----

// TestT7pnStorageQuotaAdminGate:配额写面(PUT 登记/CAS DELETE 移除)
// admin 门(naslo-7pn:对其他主体设限/解除限制是 §5.1/§6.1 存储管理动作);
// quota 读与拓扑/plan 读保持会话门。
func TestT7pnStorageQuotaAdminGate(t *testing.T) {
	denied := true
	surface := &fakeStorageSurface{}
	quota := &fakeQuotaSurface{}
	svc, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:        surface,
		Sessions:       storageSpacesTestSession{principal: SessionPrincipal{UID: "usr-op", Name: "op"}},
		Authorize:      func(SessionPrincipal) error { return nil },
		Quota:          quota,
		QuotaAuthorize: StorageQuotaAuthorizer(t80DenyGate(&denied, "storage quotas: quota registration and removal require the admin role")),
	})
	if err != nil {
		t.Fatalf("storage spaces service: %v", err)
	}
	h := svc.Handler()
	const msg = "storage quotas: quota registration and removal require the admin role"
	const sess = "storage-test-token"
	const putBody = `{"layer":"USER","subjectUid":"usr-2","scopeUid":"spc-1","limitBytes":1073741824,"expectedVersion":0}`

	// 会话门先于一切。
	if rec := t80Do(t, h, http.MethodPut, "/api/v1/storage/quotas", putBody, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	// 门次序:角色拒 + 形状坏 → 403 不是 422。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPut, "/api/v1/storage/quotas", `{"bogus":1}`, sess), msg)
	// 门次序:角色拒 + expectedVersion 缺席(本应 422)→ 403——角色门在
	// 查询参数形状门之前。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodDelete, "/api/v1/storage/quotas/USER/spc-1/usr-2", "", sess), msg)
	// 无角色逐字 403:登记与移除;域 surface 零触达(限额不落台账)。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPut, "/api/v1/storage/quotas", putBody, sess), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodDelete, "/api/v1/storage/quotas/USER/spc-1/usr-2?expectedVersion=1", "", sess), msg)
	if quota.setReq.SubjectUid != "" || quota.delVer != 0 {
		t.Fatal("denied quota write must not reach the quota surface")
	}
	// 读面在拒绝门下照常(quota 读与 plan 纯读,保持会话门)。
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/storage/quotas/USER/spc-1", "", sess); rec.Code != http.StatusOK {
		t.Fatalf("quota list under denied gate = %d, want 200 (读面不收窄)", rec.Code)
	}
	// admin 过:登记与移除到达域 surface。
	denied = false
	if rec := t80Do(t, h, http.MethodPut, "/api/v1/storage/quotas", putBody, sess); rec.Code != http.StatusOK || quota.setReq.SubjectUid != "usr-2" {
		t.Fatalf("allowed quota set = %d setReq=%+v, want 200 + surface reached", rec.Code, quota.setReq)
	}
	if rec := t80Do(t, h, http.MethodDelete, "/api/v1/storage/quotas/USER/spc-1/usr-2?expectedVersion=1", "", sess); rec.Code != http.StatusNoContent || quota.delVer != 1 {
		t.Fatalf("allowed quota delete = %d delVer=%d, want 204 + surface reached", rec.Code, quota.delVer)
	}

	// 构造期 nil 门拒绝(Quota 注入而 QuotaAuthorize 缺席)。
	if _, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:   &fakeStorageSurface{},
		Sessions:  storageSpacesTestSession{},
		Authorize: func(SessionPrincipal) error { return nil },
		Quota:     &fakeQuotaSurface{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil quota authorizer err = %v, want INTERNAL", err)
	}
}

// TestT7pnStorageMigrationAdminGate:迁移族(migrate/adjudicate)admin 门
// (naslo-7pn:替盘执行含格式化目标盘,UNCERTAIN 行恢复判定不可逆,
// §5.1);迁移史/台账行读面保持会话门。
func TestT7pnStorageMigrationAdminGate(t *testing.T) {
	denied := true
	migration := &fakeMigrationSurface{}
	svc, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:            &fakeStorageSurface{},
		Sessions:           storageSpacesTestSession{principal: SessionPrincipal{UID: "usr-op", Name: "op"}},
		Authorize:          func(SessionPrincipal) error { return nil },
		Migration:          migration,
		MigrationAuthorize: StorageMigrationAuthorizer(t80DenyGate(&denied, "storage migrations: space migration requires the admin role")),
	})
	if err != nil {
		t.Fatalf("storage spaces service: %v", err)
	}
	h := svc.Handler()
	const msg = "storage migrations: space migration requires the admin role"
	const sess = "storage-test-token"
	const migrateBody = `{"deviceMajorMinor":"8:1","deviceRef":"/dev/block/8:1","fsType":"ext4","stagingMountPoint":"/srv/stage"}`

	// 会话门先于一切。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-1/migrate", migrateBody, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	// 门次序:角色拒 + 形状坏 → 403 不是 422。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-1/migrate", `{"bogus":1}`, sess), msg)
	// 无角色逐字 403:执行与恢复判定;域 surface 零触达(替盘不启动)。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-1/migrate", migrateBody, sess), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/storage/migrations/mig-1/adjudicate", "", sess), msg)
	if migration.migrateUID != "" {
		t.Fatal("denied migrate/adjudicate must not reach the migration surface")
	}
	// 读面在拒绝门下照常(迁移史/台账行,保持会话门)。
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/storage/spaces/spc-1/migrations", "", sess); rec.Code != http.StatusOK {
		t.Fatalf("migration history under denied gate = %d, want 200 (读面不收窄)", rec.Code)
	}
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/storage/migrations/mig-1", "", sess); rec.Code != http.StatusOK {
		t.Fatalf("migration row under denied gate = %d, want 200 (读面不收窄)", rec.Code)
	}
	// admin 过:执行与判定到达域 surface。
	denied = false
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-1/migrate", migrateBody, sess); rec.Code != http.StatusOK || migration.migrateUID != "spc-1" {
		t.Fatalf("allowed migrate = %d uid=%q, want 200 + surface reached", rec.Code, migration.migrateUID)
	}
	migration.migrateUID = ""
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/storage/migrations/mig-1/adjudicate", "", sess); rec.Code != http.StatusOK || migration.migrateUID != "mig-1" {
		t.Fatalf("allowed adjudicate = %d uid=%q, want 200 + surface reached", rec.Code, migration.migrateUID)
	}

	// 构造期 nil 门拒绝(Migration 注入而 MigrationAuthorize 缺席)。
	if _, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:   &fakeStorageSurface{},
		Sessions:  storageSpacesTestSession{},
		Authorize: func(SessionPrincipal) error { return nil },
		Migration: &fakeMigrationSurface{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil migration authorizer err = %v, want INTERNAL", err)
	}
}

// TestT7pnTrashPolicyAdminGate:回收站策略写面(policies PUT/DELETE)
// admin 门(naslo-7pn:SharedFolder 级启停是目录级管理决定,与 sharing
// folder 写族同权威);个人对象动词与 candidates 读保持会话门。
func TestT7pnTrashPolicyAdminGate(t *testing.T) {
	denied := true
	surface := &fakeTrashSurface{}
	svc, err := NewTrashService(TrashDeps{
		Surface:         surface,
		Sessions:        fakeTrashSessions{},
		Authorize:       func(SessionPrincipal) error { return nil },
		PolicyAuthorize: TrashPolicyAuthorizer(t80DenyGate(&denied, "trash: trash policy management requires the admin role")),
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, "2026-10-05T12:00:00Z")
			return n
		},
	})
	if err != nil {
		t.Fatalf("trash service: %v", err)
	}
	h := svc.Handler()
	const msg = "trash: trash policy management requires the admin role"
	const sess = trashTestSession
	const putPath = "/api/v1/files/trash/policies/fol-1"

	// 会话门先于一切。
	if rec := t80Do(t, h, http.MethodPut, putPath, `{"spaceUid":"sp-1"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	// 门次序:角色拒 + 形状坏 → 403 不是 422。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPut, putPath, `{"bogus":1}`, sess), msg)
	// 无角色逐字 403:启用与停用;域 surface 零触达(锚不重钉、不停用)。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPut, putPath, `{"spaceUid":"sp-1","anchorRel":"docs"}`, sess), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodDelete, putPath, "", sess), msg)
	if surface.enableCalls != 0 || surface.disableCalls != 0 {
		t.Fatal("denied policy write must not reach the trash surface")
	}
	// 个人对象动词与 candidates 读在拒绝门下照常(域按 OriginRel 判权)。
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/files/trash/candidates", "", sess); rec.Code != http.StatusOK {
		t.Fatalf("candidates under denied gate = %d, want 200 (读面不收窄)", rec.Code)
	}
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/files/trash/submit", `{"folderUid":"fol-1","rootId":"sp1","path":"docs/a.txt"}`, sess); rec.Code != http.StatusOK || surface.submitEntryCalls != 1 {
		t.Fatalf("personal submit under denied gate = %d calls=%d, want 200 (个人动词不收门)", rec.Code, surface.submitEntryCalls)
	}
	// admin 过:启用与停用到达域 surface。
	denied = false
	if rec := t80Do(t, h, http.MethodPut, putPath, `{"spaceUid":"sp-1","anchorRel":"docs"}`, sess); rec.Code != http.StatusOK || surface.enableCalls != 1 {
		t.Fatalf("allowed enable = %d calls=%d, want 200 + surface reached", rec.Code, surface.enableCalls)
	}
	if rec := t80Do(t, h, http.MethodDelete, putPath, "", sess); rec.Code != http.StatusOK || surface.disableCalls != 1 {
		t.Fatalf("allowed disable = %d calls=%d, want 200 + surface reached", rec.Code, surface.disableCalls)
	}

	// 构造期 nil 门拒绝。
	if _, err := NewTrashService(TrashDeps{
		Surface:   &fakeTrashSurface{},
		Sessions:  fakeTrashSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil policy authorizer err = %v, want INTERNAL", err)
	}
}

// TestT7pnSyncTaskAdminGate:任务写面(POST jobs/resolve/
// authorize-deletion/rebaseline)admin 门(naslo-7pn:凭据投入运行/全域
// 数据胜负/删除传播授权半边,§8.2);任务列表/冲突/预览读面保持会话门。
func TestT7pnSyncTaskAdminGate(t *testing.T) {
	denied := true
	rebaseline := &fakeRebaselineSurface{}
	svc, err := NewSyncService(SyncDeps{
		Surface:       &fakeSyncSurface{ledger: map[string]syncTestLedgerEntry{}},
		Rebaseline:    rebaseline,
		TaskAuthorize: SyncTaskAuthorizer(t80DenyGate(&denied, "sync: sync task management requires the admin role")),
		Sessions:      fakeSyncSessions{},
		Now:           func() time.Time { return time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("sync service: %v", err)
	}
	h := svc.Handler()
	const msg = "sync: sync task management requires the admin role"
	const sess = syncTestSession
	const jobBody = `{"source":{"storageUid":"s1"},"destination":{"storageUid":"s2"},"direction":"ONE_WAY","conflictPolicy":"FAIL","deletePolicy":"KEEP","filterRevision":0}`
	// resolve 请求体带一条选集(fakeSyncSurface.ResolveConflicts 索引
	// Selections[0];空集选集是域 422 面,不进本钉)。
	const resolveBody = `{"selections":[{"conflictUid":"cfl-1","decision":"KEEP_REMOTE","sourceVersion":"src-v1","destinationVersion":"dst-v1"}]}`
	surface := svc.surface.(*fakeSyncSurface)

	// 会话门先于一切。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs", jobBody, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	// 门次序:角色拒 + 形状坏 → 403 不是 422。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs", `{"bogus":1}`, sess), msg)
	// 门次序:角色拒 + 幂等键缺席(本应 428)→ 403——角色门在键形状门之前。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs/job-1/conflicts/resolve", resolveBody, sess), msg)
	// 无角色逐字 403:四动词;域 surface 零触达(凭据不投入、数据不裁决、
	// 删除不授权、基线不重确认)。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs", jobBody, sess), msg)
	keyed := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(HeaderIdempotencyKey, "t7pn-key")
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: sess})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	t80AssertVerbatim403(t, keyed(http.MethodPost, "/api/v1/sync/jobs/job-1/conflicts/resolve", resolveBody), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs/job-1/authorize-deletion", "", sess), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs/job-1/rebaseline", `{}`, sess), msg)
	if surface.createCalls != 0 || surface.resolveCalls != 0 || surface.authorizeCalls != 0 || rebaseline.calls != 0 {
		t.Fatal("denied task writes must not reach the sync surfaces")
	}
	// 读面在拒绝门下照常(任务列表/冲突/预览,保持会话门)。
	for _, path := range []string{
		"/api/v1/sync/jobs",
		"/api/v1/sync/jobs/job-1/conflicts",
		"/api/v1/sync/jobs/job-1/preview",
	} {
		if rec := t80Do(t, h, http.MethodGet, path, "", sess); rec.Code != http.StatusOK {
			t.Fatalf("GET %s under denied gate = %d, want 200 (读面不收窄)", path, rec.Code)
		}
	}
	// admin 过:四动词到达域 surface。
	denied = false
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs", jobBody, sess); rec.Code != http.StatusCreated || surface.createCalls != 1 {
		t.Fatalf("allowed create = %d calls=%d, want 201 + surface reached", rec.Code, surface.createCalls)
	}
	if rec := keyed(http.MethodPost, "/api/v1/sync/jobs/job-1/conflicts/resolve", resolveBody); rec.Code != http.StatusOK || surface.resolveCalls != 1 {
		t.Fatalf("allowed resolve = %d calls=%d, want 200 + surface reached", rec.Code, surface.resolveCalls)
	}
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs/job-1/authorize-deletion", "", sess); rec.Code != http.StatusOK || surface.authorizeCalls != 1 {
		t.Fatalf("allowed authorize-deletion = %d calls=%d, want 200 + surface reached", rec.Code, surface.authorizeCalls)
	}
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs/job-1/rebaseline", `{}`, sess); rec.Code != http.StatusOK || rebaseline.calls != 1 {
		t.Fatalf("allowed rebaseline = %d calls=%d, want 200 + surface reached", rec.Code, rebaseline.calls)
	}

	// 构造期 nil 门拒绝。
	if _, err := NewSyncService(SyncDeps{
		Surface:  &fakeSyncSurface{ledger: map[string]syncTestLedgerEntry{}},
		Sessions: fakeSyncSessions{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil task authorizer err = %v, want INTERNAL", err)
	}
}

// TestT80NativeServicesAdminGate:原生服务登记、启停与撤管仅由 Admin
// 管理；旧 authorization 路由已退役，观察/影响面保持会话门。
func TestT80NativeServicesAdminGate(t *testing.T) {
	denied := true
	surface := &fakeNativeSurface{}
	svc, err := NewNativeServicesService(NativeServicesDeps{AuditLifecycleRejection: discardLifecycleRejection,
		Surface:   surface,
		Sessions:  nativeStubSessions{},
		Authorize: NativeServiceAuthorizer(t80DenyGate(&denied, "native services: service management requires the admin role")),
	})
	if err != nil {
		t.Fatalf("native services: %v", err)
	}
	h := svc.Handler()
	const msg = "native services: service management requires the admin role"
	const sess = nativeTestSession
	const uid = "pin-aaaaaaaaaaaaaaaaaaaaaa"

	// 会话门先于一切。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/services", `{"unit":"mpd.service"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	// 门次序:角色拒 + 形状坏 → 403 不是 422。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/services", `{"bogus":1}`, sess), msg)
	// 无角色逐字 403:登记/启停/撤管;域 surface 零触达。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/services", `{"unit":"mpd.service"}`, sess), msg)
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodDelete, "/api/v1/services/"+uid, "", sess), msg)
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/services/"+uid+"/authorization", `{"scopes":["Process"]}`, sess); rec.Code != http.StatusNotFound {
		t.Fatalf("retired grant route = %d, want 404", rec.Code)
	}
	if rec := t80Do(t, h, http.MethodDelete, "/api/v1/services/"+uid+"/authorization", `{"scopes":["Process"]}`, sess); rec.Code != http.StatusNotFound {
		t.Fatalf("retired revoke route = %d, want 404", rec.Code)
	}
	if surface.lastUnit != "" {
		t.Fatal("denied write family must not reach the native surface")
	}
	// 观察与影响面在拒绝管理角色门下仍可读取。
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/services"},
		{http.MethodGet, "/api/v1/services/" + uid},
		{http.MethodGet, "/api/v1/services/" + uid + "/impact?action=process.start"},
	} {
		if rec := t80Do(t, h, tc.method, tc.path, "", sess); rec.Code != http.StatusOK {
			t.Fatalf("%s %s under denied gate = %d, want 200 (读面不收窄)", tc.method, tc.path, rec.Code)
		}
	}
	for _, verb := range []string{"start", "stop"} {
		t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/services/"+uid+"/"+verb, "", sess), msg)
		if rec := t80Do(t, h, http.MethodPost, "/api/v1/services/"+uid+"/"+verb, "", ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("no session: %d", rec.Code)
		}
	}
	// Admin 过:登记、启停与撤管到达域 surface；HTTP 权限门不读旧 Process grant。
	denied = false
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/services", `{"unit":"mpd.service"}`, sess); rec.Code != http.StatusOK || surface.lastUnit != "mpd.service" {
		t.Fatalf("allowed register = %d unit=%q, want 200 + surface reached", rec.Code, surface.lastUnit)
	}
	for _, verb := range []string{"start", "stop"} {
		if rec := t80Do(t, h, http.MethodPost, "/api/v1/services/"+uid+"/"+verb, "", sess); rec.Code != http.StatusOK || surface.lastActor != "u-admin" {
			t.Fatalf("allowed %s = %d actor=%q, want 200 + surface reached", verb, rec.Code, surface.lastActor)
		}
	}
	if rec := t80Do(t, h, http.MethodDelete, "/api/v1/services/"+uid, "", sess); rec.Code != http.StatusOK {
		t.Fatalf("allowed retire = %d, want 200", rec.Code)
	}

	// 构造期 nil 门拒绝。
	if _, err := NewNativeServicesService(NativeServicesDeps{AuditLifecycleRejection: discardLifecycleRejection,
		Surface:  &fakeNativeSurface{},
		Sessions: nativeStubSessions{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil authorizer err = %v, want INTERNAL", err)
	}
}

// TestT80SharingFTPSFTPAdminGate(naslo-89e3,三期):FTP/SFTP 协议账号面
// (users 读回 + 供给/撤回)的 admin 门——§6.1「共享协议管理只归 NAS
// Admin」:供给凭据就是打开协议门的产品动词,实例级范围委托(SharedUsers/
// SharedConfig)不携带操作者角色证据;观察面是纯读证据轴,保持会话门。
func TestT80SharingFTPSFTPAdminGate(t *testing.T) {
	denied := true
	stub := &sharingFTPSFTPStubSurface{}
	svc, err := NewSharingService(SharingDeps{
		Surface: &sharingStubSurface{},
		FTPSFTP: stub,
		FTPSFTPAuthorize: SharingFTPSFTPAuthorizer(t80DenyGate(&denied,
			"sharing: ftpsftp protocol account supply requires the admin role")),
		// 步升守卫(naslo-ipkw7.1)放行:本测钉的是门次序与拒绝词,票语义
		// 在 sharing_ftpsftp_test.go 的 reauth 腿钉测。
		FTPSFTPReauth: reauthTestProtector{},
		Sessions:      sharingFTPSFTPStubSessions{},
		Authorize:     func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatalf("sharing service: %v", err)
	}
	h := svc.Handler()
	const msg = "sharing: ftpsftp protocol account supply requires the admin role"
	const sess = sharingFTPSFTPTestSession
	const supply = `{"password":"a-long-enough-password-42"}`

	// 会话门先于一切:无会话(门在拒)→ 401,不是 403。
	if rec := t80Do(t, h, http.MethodPut, "/api/v1/sharing/ftpsftp/pin-a/users/alu", supply, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401 (会话门 → 角色门)", rec.Code)
	}
	// 门次序:会话在、角色拒、形状坏(unknown field 本应 422)→ 403。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPut, "/api/v1/sharing/ftpsftp/pin-a/users/alu", `{"bogus":1}`, sess), msg)

	// 无角色逐字 403 扫协议账号面三端点;协议面 stub 零触达。
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/sharing/ftpsftp/pin-a/users", ""},
		{http.MethodPut, "/api/v1/sharing/ftpsftp/pin-a/users/alu", supply},
		{http.MethodDelete, "/api/v1/sharing/ftpsftp/pin-a/users/alu", ""},
	} {
		t80AssertVerbatim403(t, t80Do(t, h, tc.method, tc.path, tc.body, sess), msg)
	}
	if len(stub.usersCalls)+len(stub.setCalls)+len(stub.clearCalls) != 0 {
		t.Fatal("denied protocol-account face must not reach the provider surface")
	}
	// 观察面是纯读证据轴:门在拒时仍 200(门只收协议账号管理,不顺带走
	// 窄观察)。
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/sharing/ftpsftp/pin-a/observation", "", sess); rec.Code != http.StatusOK {
		t.Fatalf("observation under denied gate = %d, want 200 (读面不收窄)", rec.Code)
	}

	// 门放行:供给与读回照常到达协议面 stub。
	denied = false
	if rec := t80Do(t, h, http.MethodPut, "/api/v1/sharing/ftpsftp/pin-a/users/alu", supply, sess); rec.Code != http.StatusOK || len(stub.setCalls) != 1 {
		t.Fatalf("allowed supply = %d setCalls=%v, want 200 + surface reached", rec.Code, stub.setCalls)
	}
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/sharing/ftpsftp/pin-a/users", "", sess); rec.Code != http.StatusOK || len(stub.usersCalls) != 1 {
		t.Fatalf("allowed users read = %d usersCalls=%v, want 200 + surface reached", rec.Code, stub.usersCalls)
	}

	// 构造期 nil 门拒绝(fail-open 禁止,InstanceAuthorize 同款)。
	if _, err := NewSharingService(SharingDeps{
		Surface:   &sharingStubSurface{},
		FTPSFTP:   &sharingFTPSFTPStubSurface{},
		Sessions:  sharingFTPSFTPStubSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil ftpsftp authorizer err = %v, want INTERNAL", err)
	}
}

// TestT80GerberaPlanAdminGate(naslo-89e3,三期):DLNA serving plan 提交的
// admin 门——内容源授权集就是 plan 本身,决定匿名 LAN 面向全网段曝露哪
// 些目录；deploy/stop 同为 Admin 管理动作。
func TestT80GerberaPlanAdminGate(t *testing.T) {
	denied := true
	surface := &fakeGerberaSurface{}
	svc, err := NewGerberaService(GerberaDeps{AuditLifecycleRejection: discardLifecycleRejection,
		Surface:  surface,
		Sessions: fakeGerberaSessions{},
		Authorize: GerberaAuthorizer(t80DenyGate(&denied,
			"gerbera: serving plan submission requires the admin role")),
	})
	if err != nil {
		t.Fatalf("gerbera service: %v", err)
	}
	h := svc.Handler()
	const msg = "gerbera: serving plan submission requires the admin role"
	const sess = "sess-ok"
	const uid = "pin-abcdefghijklmnopqrstuv"
	const plan = `{"friendlyName":"naslo","port":49500,"image":"gerbera/gerbera","sources":[{"folderUid":"shf-1","name":"media"}]}`

	// 会话门先于一切。
	if rec := t80Do(t, h, http.MethodPut, "/api/v1/sharing/gerbera/instances/"+uid+"/plan", plan, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401 (会话门 → 角色门)", rec.Code)
	}
	// 门次序:会话在、角色拒、形状坏(unknown field 本应 422)→ 403。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPut, "/api/v1/sharing/gerbera/instances/"+uid+"/plan", `{"bogus":1}`, sess), msg)
	// 无角色逐字 403;surface 零触达(源声明没进缝,折算发生在门后)。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPut, "/api/v1/sharing/gerbera/instances/"+uid+"/plan", plan, sess), msg)
	if surface.lastPlan.FriendlyName != "" || surface.lastUID != "" {
		t.Fatal("denied plan submission must not reach the provider surface")
	}
	for _, path := range []string{"/deploy", "/stop"} {
		t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/sharing/gerbera/instances/"+uid+path, "", sess), msg)
		if rec := t80Do(t, h, http.MethodPost, "/api/v1/sharing/gerbera/instances/"+uid+path, "", ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("no session: %d", rec.Code)
		}
	}

	// 门放行:plan 提交照常到达 surface。
	denied = false
	if rec := t80Do(t, h, http.MethodPut, "/api/v1/sharing/gerbera/instances/"+uid+"/plan", plan, sess); rec.Code != http.StatusOK || surface.lastPlan.FriendlyName != "naslo" {
		t.Fatalf("allowed plan = %d lastPlan=%+v, want 200 + surface reached", rec.Code, surface.lastPlan)
	}

	// 构造期 nil 门拒绝(fail-open 禁止)。
	if _, err := NewGerberaService(GerberaDeps{AuditLifecycleRejection: discardLifecycleRejection, Surface: &fakeGerberaSurface{}, Sessions: fakeGerberaSessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil plan authorizer err = %v, want INTERNAL", err)
	}
}

// TestTptcmSelftestReadFaceAdminGate(naslo-ptcm A):selftest 读面
// (devices/log/schedules)按宿主硬件枚举分类提 admin——SMART 序列号/
// 型号是宿主硬件枚举,与 naslo-59xg 家族(host-users/apps external 容器
// 枚举)同判;提门后全面六端点统一 admin 门,四钉照家族形状(401 次序/
// 角色门先于形状门/无角色逐字 403 且域面零触达/admin 过到达域面)。
func TestTptcmSelftestReadFaceAdminGate(t *testing.T) {
	denied := true
	surface := &fakeSelftestSurface{}
	const msg = "selftest: this action requires the admin role"
	svc, err := NewSelftestService(SelftestDeps{
		Surface:  surface,
		Sessions: &fakeSelftestSessions{},
		Authorize: SelftestAuthorizer(func(_ context.Context, p SessionPrincipal) error {
			return t80DenyGate(&denied, msg)(p)
		}),
	})
	if err != nil {
		t.Fatalf("selftest service: %v", err)
	}
	h := svc.Handler()
	const sess = "sess-ok"
	reads := []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/system/selftest/devices", ""},
		{http.MethodGet, "/api/v1/system/selftest/log?device=%2Fdev%2Fsda", ""},
		{http.MethodGet, "/api/v1/system/selftest/schedules", ""},
	}

	// 会话门先于一切:无会话(门在拒)→ 401,不是 403。
	for _, tc := range reads {
		if rec := t80Do(t, h, tc.method, tc.path, tc.body, ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: no session = %d, want 401 (会话门 → 角色门)", tc.path, rec.Code)
		}
	}
	// 门次序:角色拒 + 形状坏(log 缺 device 本应 422)→ 403——角色门在
	// 形状门之前。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodGet, "/api/v1/system/selftest/log", "", sess), msg)
	// 无角色逐字 403 扫三读面;域 surface 零触达(宿主硬件枚举不出门)。
	before := len(surface.calls)
	for _, tc := range reads {
		t80AssertVerbatim403(t, t80Do(t, h, tc.method, tc.path, tc.body, sess), msg)
	}
	if len(surface.calls) != before {
		t.Fatal("denied read face must not reach the domain surface")
	}
	// admin 过:三读面照常到达域 surface。
	denied = false
	for _, tc := range reads {
		if rec := t80Do(t, h, tc.method, tc.path, tc.body, sess); rec.Code != http.StatusOK {
			t.Fatalf("%s under allowed gate = %d body=%s, want 200", tc.path, rec.Code, rec.Body.String())
		}
	}
}

func TestT80S3GatewayPlanAdminGate(t *testing.T) {
	denied := true
	surface := &fakeS3GatewaySurface{}
	svc, err := NewS3GatewayService(S3GatewayDeps{
		Surface:  surface,
		Sessions: fakeS3GatewaySessions{},
		Authorize: S3GatewayAuthorizer(t80DenyGate(&denied,
			"s3gateway: serving plan submission requires the admin role")),
	})
	if err != nil {
		t.Fatalf("s3gateway service: %v", err)
	}
	h := svc.Handler()
	const msg = "s3gateway: serving plan submission requires the admin role"
	const sess = s3gatewayTestSession
	const uid = "pin-abcdefghijklmnopqrstuv"
	const plan = `{"endpoint":{"address":"127.0.0.1","port":7070},"region":"us-east-1","metadata":"xattr","tls":{},"buckets":[{"name":"media","grants":[{"account":"AKIA01ROETESTKEY","actions":["s3:GetObject"]}]}]}`

	// 会话门先于一切。
	if rec := t80Do(t, h, http.MethodPut, "/api/v1/sharing/s3gateway/instances/"+uid+"/plan", plan, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401 (会话门 → 角色门)", rec.Code)
	}
	// 门次序:会话在、角色拒、形状坏(unknown field 本应 422)→ 403。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPut, "/api/v1/sharing/s3gateway/instances/"+uid+"/plan", `{"bogus":1}`, sess), msg)
	// 无角色逐字 403;provider surface 零触达(授权集声明没进缝)。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPut, "/api/v1/sharing/s3gateway/instances/"+uid+"/plan", plan, sess), msg)
	if len(surface.applied) != 0 {
		t.Fatal("denied plan submission must not reach the provider surface")
	}
	// 观察面是纯读证据轴:门在拒时仍 200(门只收 plan 提交,不顺带走窄
	// 观察)。
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/sharing/s3gateway/instances/"+uid+"/observation", "", sess); rec.Code != http.StatusOK {
		t.Fatalf("observation under denied gate = %d, want 200 (读面不收窄)", rec.Code)
	}

	// 门放行:plan 提交照常到达 surface。
	denied = false
	if rec := t80Do(t, h, http.MethodPut, "/api/v1/sharing/s3gateway/instances/"+uid+"/plan", plan, sess); rec.Code != http.StatusOK || len(surface.applied) != 1 {
		t.Fatalf("allowed plan = %d applied=%v, want 200 + surface reached", rec.Code, surface.applied)
	}

	// 构造期 nil 门拒绝(fail-open 禁止)。
	if _, err := NewS3GatewayService(S3GatewayDeps{Surface: &fakeS3GatewaySurface{}, Sessions: fakeS3GatewaySessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil plan authorizer err = %v, want INTERNAL", err)
	}
}
