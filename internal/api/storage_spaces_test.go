package api

// storage_spaces 传输面钉测(naslo-d3z.1):路由/会话门/严格解码/typed
// 透传。域语义(四拒腿、零写)在 internal/domain/storage 钉死;本面只
// 钉传输投影:拒绝码逐字透传、方案空集是 [] 不是 null。

import (
	"context"
	"io"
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

// fakeStorageSurface 是 StorageSpacesSurface 替身:记录请求,回放视图或
// typed 错误(用域码构造,验证逐字透传)。
type fakeStorageSurface struct {
	goal         string
	createReq    StorageCreateDiskRequest
	redundantReq StorageCreateRedundantSpaceRequest
	precheck     string
	planUID      string
	destroyID    string
	destroyRq    StorageDestroyRequest
	initReq      StorageDiskInitRequest
	initActor    string
	exportUID    string
	importUID    string
	exportActor  string
	importActor  string

	planView      StoragePlanView
	outcome       StorageSpaceOutcomeView
	redundantView StorageRedundantSpaceOutcomeView
	precheckView  StorageDestroyPrecheckView
	destroyPlan   StorageDestroyPlanView
	destroyed     StorageDestroyOutcomeView
	itemView      StorageDiskInitOutcomeView
	exportView    StorageZFSExportView
	importView    StorageZFSImportView
	err           error
}

func (f *fakeStorageSurface) Plan(_ context.Context, goal string) (StoragePlanView, error) {
	f.goal = goal
	if f.err != nil {
		return StoragePlanView{}, f.err
	}
	return f.planView, nil
}

func (f *fakeStorageSurface) CreateSingleDisk(_ context.Context, req StorageCreateDiskRequest, actor string) (StorageSpaceOutcomeView, error) {
	f.createReq = req
	if f.err != nil {
		return StorageSpaceOutcomeView{}, f.err
	}
	return f.outcome, nil
}

func (f *fakeStorageSurface) CreateRedundantSpace(_ context.Context, req StorageCreateRedundantSpaceRequest, actor string) (StorageRedundantSpaceOutcomeView, error) {
	f.redundantReq = req
	if f.err != nil {
		return StorageRedundantSpaceOutcomeView{}, f.err
	}
	return f.redundantView, nil
}

func (f *fakeStorageSurface) DestroyPrecheck(_ context.Context, spaceUID string) (StorageDestroyPrecheckView, error) {
	f.precheck = spaceUID
	if f.err != nil {
		return StorageDestroyPrecheckView{}, f.err
	}
	return f.precheckView, nil
}

func (f *fakeStorageSurface) DestroyPlan(_ context.Context, spaceUID string) (StorageDestroyPlanView, error) {
	f.planUID = spaceUID
	if f.err != nil {
		return StorageDestroyPlanView{}, f.err
	}
	return f.destroyPlan, nil
}

func (f *fakeStorageSurface) Destroy(_ context.Context, spaceUID string, req StorageDestroyRequest, actor string) (StorageDestroyOutcomeView, error) {
	f.destroyID = spaceUID
	f.destroyRq = req
	if f.err != nil {
		return StorageDestroyOutcomeView{}, f.err
	}
	return f.destroyed, nil
}

func (f *fakeStorageSurface) InitDisk(_ context.Context, req StorageDiskInitRequest, actor string) (StorageDiskInitOutcomeView, error) {
	f.initReq = req
	f.initActor = actor
	if f.err != nil {
		return StorageDiskInitOutcomeView{}, f.err
	}
	return f.itemView, nil
}

func (f *fakeStorageSurface) ExportSpace(_ context.Context, spaceUID, actor string) (StorageZFSExportView, error) {
	f.exportUID = spaceUID
	f.exportActor = actor
	if f.err != nil {
		return StorageZFSExportView{}, f.err
	}
	return f.exportView, nil
}

func (f *fakeStorageSurface) ImportExportedPool(_ context.Context, spaceUID, actor string) (StorageZFSImportView, error) {
	f.importUID = spaceUID
	f.importActor = actor
	if f.err != nil {
		return StorageZFSImportView{}, f.err
	}
	return f.importView, nil
}

// storageTestSession 是 SessionResolver 替身(仅接受固定 token)。
type storageSpacesTestSession struct{ principal SessionPrincipal }

func (s storageSpacesTestSession) ResolveSession(token string, _ time.Time) (SessionPrincipal, error) {
	if token == "storage-test-token" {
		return s.principal, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "session not found")
}

func newStorageSpacesTest(t *testing.T) (*httptest.Server, *fakeStorageSurface, *http.Client) {
	t.Helper()
	surface := &fakeStorageSurface{}
	svc, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:   surface,
		Sessions:  storageSpacesTestSession{principal: SessionPrincipal{UID: "usr-1", Name: "admin"}},
		Authorize: func(SessionPrincipal) error { return nil }, // 管理门放行(naslo-t80 钉测另设)
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	server := httptest.NewServer(svc.Handler())
	t.Cleanup(server.Close)
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(server.URL)
	jar.SetCookies(u, []*http.Cookie{{Name: SessionCookieName, Value: "storage-test-token"}})
	return server, surface, &http.Client{Jar: jar}
}

func storagePost(t *testing.T, client *http.Client, url, body string) *http.Response {
	t.Helper()
	resp, err := client.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("post %s: %v", url, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestStorageSpacesGuardRequiresSession(t *testing.T) {
	server, _, _ := newStorageSpacesTest(t)
	bare := &http.Client{}
	resp := storagePost(t, bare, server.URL+"/api/v1/storage/spaces/plan", `{"goal":"SINGLE_DISK"}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (会话门)", resp.StatusCode)
	}
}

func TestStorageSpacesPlanProjection(t *testing.T) {
	server, surface, client := newStorageSpacesTest(t)
	surface.planView = StoragePlanView{
		Goal: "SINGLE_DISK", Coverage: "COMPLETE",
		Options: []StorageOptionView{{Kind: "SINGLE_DISK_HOST_FS", DeviceMajorMinor: "8:16",
			CapacityBytes: 1 << 40, FileSystem: "ext4", Risks: []string{"DATA_WILL_BE_ERASED"}}},
	}
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/plan", `{"goal":"SINGLE_DISK"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if surface.goal != "SINGLE_DISK" {
		t.Fatalf("surface goal = %q", surface.goal)
	}
	raw := storageSpacesReadAll(t, resp)
	// 空集是 [] 不是 null(方案清单的确定性 wire 形状)。
	if strings.Contains(raw, `"options":null`) {
		t.Fatalf("options must serialize as [], got: %s", raw)
	}
	// 被支持的目标不带 unsupported 签字(omitempty 缺席)。
	if strings.Contains(raw, "unsupportedReason") {
		t.Fatalf("supported plan must not carry an unsupported reason: %s", raw)
	}

	// 域词表拒绝逐字透传(SCHEMA_INVALID,422)。
	surface.err = errs.E(errs.CodeSchemaInvalid, "creation goal is not in the product vocabulary")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/plan", `{"goal":"RAID10"}`)
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("status = %d, want %d", resp.StatusCode, errs.CodeSchemaInvalid.HTTPStatus())
	}
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"SCHEMA_INVALID"`) {
		t.Fatalf("typed code must pass through verbatim")
	}
}

func TestStorageSpacesCreateDiskPassthrough(t *testing.T) {
	server, surface, client := newStorageSpacesTest(t)
	surface.outcome = StorageSpaceOutcomeView{
		SpaceUID: "spc-1", Name: "tank", Management: "Managed",
		BindingUID: "sbnd-1", FsUUID: "fresh-fs", MountUID: "mnt-1", MountState: "APPLIED",
		MountPoint: "/mnt/tank", FstabBackupPath: "/etc/fstab.naslo.bak",
	}
	body := `{"name":"tank","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/wwn-W-16",
		"expectedWwn":"W-16","expectedSizeBytes":1099511627776,
		"mountPoint":"/mnt/tank","fsType":"ext4"}`
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-disk", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if surface.createReq.Name != "tank" || surface.createReq.DeviceMajorMinor != "8:16" {
		t.Fatalf("surface req = %+v", surface.createReq)
	}
	if !strings.Contains(storageSpacesReadAll(t, resp), `"mountState":"APPLIED"`) {
		t.Fatalf("outcome projection missing mount state")
	}

	// 域 typed 拒绝逐字透传:系统盘(409 SYSTEM_DEVICE_PROTECTED)。
	surface.err = errs.E(storage.CodeSystemDeviceProtected, "device carries the system plane")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-disk", body)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"SYSTEM_DEVICE_PROTECTED"`) {
		t.Fatalf("domain code must pass through verbatim")
	}

	// 观察不完整(OBSERVATION_STALE,409)。
	surface.err = errs.E(errs.CodeObservationStale, "no fresh complete device scan")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-disk", body)
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"OBSERVATION_STALE"`) {
		t.Fatalf("observation-stale leg must pass through")
	}

	// 严格解码:unknown field 拒绝(422)。
	surface.err = nil
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-disk",
		`{"name":"tank","evilField":1}`)
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field status = %d, want %d", resp.StatusCode, errs.CodeSchemaInvalid.HTTPStatus())
	}
}

// 冗余创建路由钉(naslo-hsw):投影形状、typed 透传(成员闸 UNSUPPORTED/
// OBSERVATION_STALE)、严格解码、会话门。域语义(逐成员四拒腿/收据核算/
// 效应后重观察)在 internal/domain/storage 钉死,本面只钉传输投影。
func TestStorageSpacesCreateRedundantPassthrough(t *testing.T) {
	server, surface, client := newStorageSpacesTest(t)
	surface.redundantView = StorageRedundantSpaceOutcomeView{
		SpaceUID: "spc-2", Name: "vault", Management: "Managed",
		BindingUID: "sbnd-2", FsUUID: "array-fs", MountUID: "mnt-2", MountState: "APPLIED",
		MountPoint: "/mnt/vault", FstabBackupPath: "/etc/fstab.naslo.bak",
		Backend: "mdadm", Layout: "MDADM_RAID1",
		BackendIdentity: "aa:bb:cc:dd:ee:ff:00:11", DeviceRef: "/dev/md0",
		Members: []string{"/dev/disk/by-id/wwn-W-16", "/dev/disk/by-id/wwn-W-17"},
	}
	body := `{"name":"vault","layout":"MDADM_RAID1",
		"members":[{"deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/wwn-W-16",
			"expectedWwn":"W-16","expectedSizeBytes":1099511627776},
			{"deviceMajorMinor":"8:32","deviceRef":"/dev/disk/by-id/wwn-W-17"}],
		"mountPoint":"/mnt/vault","fsType":"ext4"}`
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-redundant", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if len(surface.redundantReq.Members) != 2 ||
		surface.redundantReq.Members[0].DeviceMajorMinor != "8:16" ||
		surface.redundantReq.Members[1].ExpectedSizeBytes != 0 {
		t.Fatalf("surface req = %+v", surface.redundantReq)
	}
	raw := storageSpacesReadAll(t, resp)
	if !strings.Contains(raw, `"backendIdentity":"aa:bb:cc:dd:ee:ff:00:11"`) ||
		!strings.Contains(raw, `"members":[`) {
		t.Fatalf("outcome projection missing the receipt facts: %s", raw)
	}
	if strings.Contains(raw, `"members":null`) {
		t.Fatalf("members must serialize as [] not null: %s", raw)
	}

	// 成员闸拒绝逐字透传(members 空 = SCHEMA_INVALID,422,零效应)。
	surface.err = errs.E(errs.CodeSchemaInvalid,
		"redundant creation requires member disks", "field", "members")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-redundant",
		`{"name":"vault","layout":"MDADM_RAID1","members":[],"mountPoint":"/mnt/vault"}`)
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("status = %d, want %d", resp.StatusCode, errs.CodeSchemaInvalid.HTTPStatus())
	}

	// 观察不完整(OBSERVATION_STALE,结果不明)逐字透传。
	surface.err = errs.E(errs.CodeObservationStale, "no fresh complete device scan")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-redundant", body)
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"OBSERVATION_STALE"`) {
		t.Fatalf("observation-stale leg must pass through")
	}

	// mergerfs 布局 = 本构建执行面 typed UNSUPPORTED(422)逐字透传。
	surface.err = errs.E(errs.CodeUnsupported,
		"mergerfs aggregation is not executable by this build", "layout", "MERGERFS_AGGREGATE")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-redundant",
		`{"name":"vault","layout":"MERGERFS_AGGREGATE","members":[],
		"mountPoint":"/mnt/vault"}`)
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"UNSUPPORTED"`) {
		t.Fatalf("unsupported layout must pass through verbatim")
	}

	// 严格解码:unknown field 拒绝(422)。
	surface.err = nil
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-redundant",
		`{"name":"vault","evilField":1}`)
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field status = %d, want %d", resp.StatusCode, errs.CodeSchemaInvalid.HTTPStatus())
	}

	// 会话门:未认证请求 401。
	bare := &http.Client{}
	resp = storagePost(t, bare, server.URL+"/api/v1/storage/spaces/create-redundant", body)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (会话门)", resp.StatusCode)
	}
}

func TestStorageSpacesDestroyPrecheckPassthrough(t *testing.T) {
	server, surface, client := newStorageSpacesTest(t)
	surface.precheckView = StorageDestroyPrecheckView{
		SpaceUID: "spc-1", BindingUID: "sbnd-1", DeviceName: "sdb",
		DeviceMajorMinor: "8:16", FsUUID: "pool-fs", Identity: "VERIFIED",
	}
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/destroy-precheck", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if surface.precheck != "spc-1" {
		t.Fatalf("surface got uid %q", surface.precheck)
	}
	if !strings.Contains(storageSpacesReadAll(t, resp), `"identity":"VERIFIED"`) {
		t.Fatalf("precheck projection missing identity")
	}

	// 引用腿逐字透传(409 DEVICE_REFERENCED)。
	surface.err = errs.E(storage.CodeDeviceReferenced, "device is still referenced")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/destroy-precheck", "")
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"DEVICE_REFERENCED"`) {
		t.Fatalf("referenced leg must pass through")
	}

	// 域 NOT_FOUND(空间缺席)映射 404。
	surface.err = errs.E(errs.CodeNotFound, "storage space not found")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-x/destroy-precheck", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

// 销毁预览/执行路由钉(naslo-ljv):投影形状、typed 透传(锚失配 409/
// 无确认 428)、严格解码、会话门。域语义(锚契约/卸载腿/台账)在
// internal/domain/storage 钉死,本面只钉传输投影。
func TestStorageSpacesDestroyPlanPassthrough(t *testing.T) {
	server, surface, client := newStorageSpacesTest(t)
	surface.destroyPlan = StorageDestroyPlanView{
		SpaceUID: "spc-1", BindingUID: "sbnd-1", DeviceName: "sdb",
		DeviceMajorMinor: "8:16", FsUUID: "pool-fs", Identity: "VERIFIED",
		Anchor: "5f1a",
	}
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/destroy-plan", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if surface.planUID != "spc-1" {
		t.Fatalf("surface got uid %q", surface.planUID)
	}
	raw := storageSpacesReadAll(t, resp)
	if !strings.Contains(raw, `"anchor":"5f1a"`) {
		t.Fatalf("plan projection must carry the decision anchor: %s", raw)
	}

	// 引用腿逐字透传(409 DEVICE_REFERENCED)。
	surface.err = errs.E(storage.CodeDeviceReferenced, "device is still referenced")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/destroy-plan", "")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"DEVICE_REFERENCED"`) {
		t.Fatalf("referenced leg must pass through")
	}

	// 域 NOT_FOUND(空间缺席)映射 404。
	surface.err = errs.E(errs.CodeNotFound, "storage space not found")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-x/destroy-plan", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}

	// 会话门:未认证请求 401(销毁预览虽零写入,仍在门内)。
	surface.err = nil
	bare := &http.Client{}
	resp = storagePost(t, bare, server.URL+"/api/v1/storage/spaces/spc-1/destroy-plan", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (会话门)", resp.StatusCode)
	}
}

func TestStorageSpacesDestroyPassthrough(t *testing.T) {
	server, surface, client := newStorageSpacesTest(t)
	surface.destroyed = StorageDestroyOutcomeView{
		SpaceUID: "spc-1", Name: "tank", Management: "External",
		DeviceRef: "/dev/block/8:16", Cleared: true,
		ClearedFsUUID: "pool-fs", DeviceMajorMinor: "8:16",
	}
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/destroy",
		`{"anchor":"5f1a","confirm":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if surface.destroyID != "spc-1" || surface.destroyRq.Anchor != "5f1a" || !surface.destroyRq.Confirm {
		t.Fatalf("surface req = uid %q req %+v", surface.destroyID, surface.destroyRq)
	}
	raw := storageSpacesReadAll(t, resp)
	if !strings.Contains(raw, `"cleared":true`) || !strings.Contains(raw, `"clearedFsUuid":"pool-fs"`) {
		t.Fatalf("outcome projection missing the receipt facts: %s", raw)
	}

	// 确认门逐字透传:confirm=false → 域 typed 428(零效应)。
	surface.err = errs.E(errs.CodePreconditionRequired,
		"destroy wipes the target disk and requires explicit confirmation", "action", "destroy")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/destroy",
		`{"anchor":"5f1a","confirm":false}`)
	if resp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("status = %d, want 428", resp.StatusCode)
	}
	if !strings.Contains(storageSpacesReadAll(t, resp), `"code":"PRECONDITION_REQUIRED"`) {
		t.Fatalf("confirm gate must pass through verbatim")
	}

	// 锚失配逐字透传:预览后世界变过 → 域 typed 409。
	surface.err = errs.E(errs.CodeVersionConflict,
		"the destroy target changed since the preview was approved; re-preview required")
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/destroy",
		`{"anchor":"stale","confirm":true}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}

	// 严格解码:unknown field 拒绝(422)。
	surface.err = nil
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/spc-1/destroy",
		`{"anchor":"5f1a","confirm":true,"force":true}`)
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field status = %d, want %d", resp.StatusCode, errs.CodeSchemaInvalid.HTTPStatus())
	}

	// 会话门:未认证销毁请求 401。
	bare := &http.Client{}
	resp = storagePost(t, bare, server.URL+"/api/v1/storage/spaces/spc-1/destroy",
		`{"anchor":"5f1a","confirm":true}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (会话门)", resp.StatusCode)
	}
}

func TestNewStorageSpacesServiceFailsClosed(t *testing.T) {
	if _, err := NewStorageSpacesService(StorageSpacesDeps{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil deps: err = %v, want INTERNAL", err)
	}
	if _, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface: &fakeStorageSurface{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil sessions: err = %v, want INTERNAL", err)
	}
}

// readAll 读全响应体(测试辅助)。
func storageSpacesReadAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return string(raw)
}

// 编译期钉:替换身满足本面端口。
var _ StorageSpacesSurface = (*fakeStorageSurface)(nil)

// 2026-10-21 设备分类裁决:高级授权缺席的 typed 428 与新请求字段的
// wire 透传(词形逐字,零改写)。
func TestStorageSpacesDiskInitPassesThroughAdvancedAuthorizationRefusal(t *testing.T) {
	server, surface, client := newStorageSpacesTest(t)
	surface.err = errs.E(errs.CodePreconditionRequired,
		"advanced-class device requires explicit authorization",
		"reason", storage.ReasonGateAdvancedAuthorizationRequired)
	body := `{"deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/wwn-W-16",
		"expectedWwn":"W-16","expectedSerial":"S-16","expectedSizeBytes":1099511627776,
		"table":"GPT","fsType":"ext4","registerSpace":true,"name":"tank",
		"mountPoint":"/srv/spaces/tank","advancedStorage":true,
		"sharedOwnershipConfirmed":true,"confirm":true}`
	resp := storagePost(t, client, server.URL+"/api/v1/storage/disks/init", body)
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("status = %d, want %d", resp.StatusCode, errs.CodePreconditionRequired.HTTPStatus())
	}
	raw := storageSpacesReadAll(t, resp)
	if !strings.Contains(raw, `"code":"PRECONDITION_REQUIRED"`) ||
		!strings.Contains(raw, storage.ReasonGateAdvancedAuthorizationRequired) {
		t.Fatalf("typed advanced-authorization refusal was not passed through: %s", raw)
	}
	if !surface.initReq.AdvancedStorage || !surface.initReq.SharedOwnershipConfirmed {
		t.Fatalf("advanced authorization fields did not reach the domain surface: %+v", surface.initReq)
	}
	if surface.initReq.DeviceMajorMinor != "8:16" || surface.initReq.ExpectedWWN != "W-16" || surface.initActor != "usr-1" {
		t.Fatalf("request did not reach the domain gate with its actor: req=%+v actor=%q", surface.initReq, surface.initActor)
	}

	// 会话门:无 cookie 401。
	bare := &http.Client{}
	resp = storagePost(t, bare, server.URL+"/api/v1/storage/disks/init", body)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bare status = %d, want 401", resp.StatusCode)
	}

	// 管理角色门(naslo-t80 同族):拒绝即 403 逐字透传。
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
	resp = storagePost(t, &http.Client{Jar: jar}, gated.URL+"/api/v1/storage/disks/init", body)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("gated status = %d, want 403", resp.StatusCode)
	}

	// 严格解码:unknown field 拒绝(422)。
	resp = storagePost(t, client, server.URL+"/api/v1/storage/disks/init",
		`{"deviceMajorMinor":"8:16","deviceRef":"/dev/x","table":"GPT","fsType":"ext4","evilField":1}`)
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field status = %d, want %d", resp.StatusCode, errs.CodeSchemaInvalid.HTTPStatus())
	}
}
