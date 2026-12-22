package api

// storage_test.go — storage 面钉测(naslo-axg):会话门、空间列表/详情
// (drift 呈现位、绑定如实 null)、基线确认(If-Match 版本门 + typed
// 拒绝透传)、磁盘观察列表(scan null 诚实空答)与按 major:minor 详情、
// 构造期 fail-closed。
//
// stub 全部本文件独立命名(sharing_test.go 同款纪律:不与并行改动中的
// 既有测试文件共享符号)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const storageTestSession = "storage-session-token"

// storageStubSessions 只认 storageTestSession。
type storageStubSessions struct{}

func (storageStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == storageTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "storage-test: invalid session")
}

// storageStubSpaces 是 StorageSpaceSurface 的可编程 stub。
type storageStubSpaces struct {
	spaces    []StorageSpaceView
	details   map[string]StorageSpaceDetailView
	baselines []storageBaselineCall
	releases  []storageReleaseCall
	failWith  error
}

type storageBaselineCall struct {
	uid      string
	expected int64
	actor    string
}

type storageReleaseCall struct {
	uid      string
	expected int64
}

func (s *storageStubSpaces) ListSpaces(context.Context) ([]StorageSpaceView, error) {
	if s.failWith != nil {
		return nil, s.failWith
	}
	return s.spaces, nil
}

func (s *storageStubSpaces) GetSpace(_ context.Context, uid string) (StorageSpaceDetailView, error) {
	if s.failWith != nil {
		return StorageSpaceDetailView{}, s.failWith
	}
	if d, ok := s.details[uid]; ok {
		return d, nil
	}
	return StorageSpaceDetailView{}, errs.E(errs.CodeNotFound, "storage space not found")
}

func (s *storageStubSpaces) Release(_ context.Context, uid string, expectedVersion int64) error {
	if s.failWith != nil {
		return s.failWith
	}
	s.releases = append(s.releases, storageReleaseCall{uid: uid, expected: expectedVersion})
	return nil
}

func (s *storageStubSpaces) ConfirmBaseline(_ context.Context, uid string, expectedVersion int64, actorUID string) error {
	if s.failWith != nil {
		return s.failWith
	}
	s.baselines = append(s.baselines, storageBaselineCall{uid: uid, expected: expectedVersion, actor: actorUID})
	return nil
}

// storageStubDisks 是 StorageDiskSurface 的可编程 stub。
type storageStubDisks struct {
	scan     *StorageScanView
	disks    []StorageDiskView
	gotDisk  string
	failWith error
}

func (s *storageStubDisks) LatestScan(context.Context) (*StorageScanView, []StorageDiskView, error) {
	if s.failWith != nil {
		return nil, nil, s.failWith
	}
	return s.scan, s.disks, nil
}

func (s *storageStubDisks) GetDisk(_ context.Context, majorMinor string) (StorageDiskView, error) {
	if s.failWith != nil {
		return StorageDiskView{}, s.failWith
	}
	s.gotDisk = majorMinor
	for _, d := range s.disks {
		if d.MajorMinor == majorMinor {
			return d, nil
		}
	}
	return StorageDiskView{}, errs.E(errs.CodeNotFound, "storage disk not found in the latest scan")
}

func newStorageServer(t *testing.T, spaces StorageSpaceSurface, disks StorageDiskSurface) *httptest.Server {
	t.Helper()
	svc, err := NewStorageService(StorageDeps{
		Spaces: spaces, Disks: disks, Sessions: storageStubSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func storageDoMatch(t *testing.T, srv *httptest.Server, method, path, session, ifMatch string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func storageReadAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 1024)
	for {
		n, err := resp.Body.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if err != nil {
			break
		}
	}
	return string(buf)
}

type storageEnvelope struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Details map[string]string `json:"details"`
	} `json:"error"`
}

func decodeStorageEnvelope(t *testing.T, resp *http.Response) storageEnvelope {
	t.Helper()
	var e storageEnvelope
	if err := jsonx.DecodeStrict([]byte(storageReadAll(t, resp)), &e); err != nil {
		t.Fatalf("envelope decode: %v", err)
	}
	return e
}

func TestStorageRequiresSession(t *testing.T) {
	srv := newStorageServer(t, &storageStubSpaces{}, &storageStubDisks{})
	for _, path := range []string{
		"/api/v1/storage/spaces",
		"/api/v1/storage/spaces/spc-1",
		"/api/v1/storage/disks",
		"/api/v1/storage/disks/8:0",
	} {
		resp := storageDoMatch(t, srv, http.MethodGet, path, "", "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s without session = %d, want 401", path, resp.StatusCode)
		}
		if e := decodeStorageEnvelope(t, resp); e.Error.Code != "UNAUTHORIZED" {
			t.Fatalf("code = %q, want UNAUTHORIZED", e.Error.Code)
		}
	}
	resp := storageDoMatch(t, srv, http.MethodPost, "/api/v1/storage/spaces/spc-1/baseline", "wrong-token", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token = %d, want 401", resp.StatusCode)
	}
}

// TestStorageSpacesListAndDetail 钉空间投影:drift 呈现位随行、详情的
// 绑定在 Managed 空间在场、External 空间如实 null。
func TestStorageSpacesListAndDetail(t *testing.T) {
	spaces := &storageStubSpaces{spaces: []StorageSpaceView{
		{UID: "spc-1", Name: "pool-a", Management: "Managed", Availability: "Available",
			ConfirmedRevision: 3, ObservedRevision: 5, EntityVersion: 6, Drift: true,
			CreatedAt: "c", UpdatedAt: "u"},
		{UID: "spc-2", Name: "import-b", Management: "External", Availability: "Unknown",
			ConfirmedRevision: 0, ObservedRevision: 2, EntityVersion: 2, Drift: false,
			CreatedAt: "c", UpdatedAt: "u"},
	}}
	srv := newStorageServer(t, spaces, &storageStubDisks{})

	resp := storageDoMatch(t, srv, http.MethodGet, "/api/v1/storage/spaces", storageTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("spaces = %d, want 200", resp.StatusCode)
	}
	body := storageReadAll(t, resp)
	for _, want := range []string{
		`"management":"Managed"`, `"availability":"Unknown"`,
		`"confirmedRevision":3`, `"observedRevision":5`, `"drift":true`, `"drift":false`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("spaces body missing %s: %s", want, body)
		}
	}

	spaces.details = map[string]StorageSpaceDetailView{
		"spc-1": {
			StorageSpaceView: spaces.spaces[0],
			Binding: &StorageSpaceBindingView{
				UID: "sbnd-1", SpaceUID: "spc-1", Provider: "fslocal",
				FsUUID: "uuid-a", Serial: "SER-9", Path: "/mnt/pool-a", CreatedAt: "c",
			},
		},
		"spc-2": {StorageSpaceView: spaces.spaces[1]},
	}
	resp = storageDoMatch(t, srv, http.MethodGet, "/api/v1/storage/spaces/spc-1", storageTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("detail = %d, want 200", resp.StatusCode)
	}
	body = storageReadAll(t, resp)
	if !strings.Contains(body, `"binding":{"uid":"sbnd-1"`) ||
		!strings.Contains(body, `"fsUuid":"uuid-a"`) || !strings.Contains(body, `"path":"/mnt/pool-a"`) {
		t.Fatalf("detail binding projection unexpected: %s", body)
	}

	// External 空间:binding 如实 null。
	resp = storageDoMatch(t, srv, http.MethodGet, "/api/v1/storage/spaces/spc-2", storageTestSession, "")
	if body = storageReadAll(t, resp); !strings.Contains(body, `"binding":null`) {
		t.Fatalf("unbound space binding must render null: %s", body)
	}

	// 未知空间:typed NOT_FOUND 逐字透传。
	resp = storageDoMatch(t, srv, http.MethodGet, "/api/v1/storage/spaces/spc-404", storageTestSession, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown space = %d, want 404", resp.StatusCode)
	}
	if e := decodeStorageEnvelope(t, resp); e.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", e.Error.Code)
	}
}

// TestStorageConfirmBaselineIfMatchGate 钉基线确认(§4.3「接受 B 只更新
// 基线」):If-Match 缺席/非整数 → 428 且面零接触;合法值逐字到面;typed
// RESOURCE_VERSION_CONFLICT(携带当前版本)逐字透传——三栏语义的传输侧。
func TestStorageConfirmBaselineIfMatchGate(t *testing.T) {
	spaces := &storageStubSpaces{}
	srv := newStorageServer(t, spaces, &storageStubDisks{})

	resp := storageDoMatch(t, srv, http.MethodPost, "/api/v1/storage/spaces/spc-1/baseline", storageTestSession, "")
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing If-Match = %d, want 428 (body %s)", resp.StatusCode, storageReadAll(t, resp))
	}
	env := decodeStorageEnvelope(t, resp)
	if env.Error.Code != "PRECONDITION_REQUIRED" || env.Error.Details["field"] != "If-Match" {
		t.Fatalf("missing If-Match envelope = %+v", env.Error)
	}
	resp = storageDoMatch(t, srv, http.MethodPost, "/api/v1/storage/spaces/spc-1/baseline", storageTestSession, "v6")
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("non-integer If-Match = %d, want 428", resp.StatusCode)
	}
	if len(spaces.baselines) != 0 {
		t.Fatalf("refused baselines must not reach the surface, calls = %d", len(spaces.baselines))
	}

	resp = storageDoMatch(t, srv, http.MethodPost, "/api/v1/storage/spaces/spc-1/baseline", storageTestSession, "6")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("baseline = %d, want 200: %s", resp.StatusCode, storageReadAll(t, resp))
	}
	if len(spaces.baselines) != 1 || spaces.baselines[0].uid != "spc-1" || spaces.baselines[0].expected != 6 {
		t.Fatalf("baseline call = %+v", spaces.baselines)
	}
	if spaces.baselines[0].actor != "u-admin" {
		t.Fatalf("baseline actor = %q, want authenticated session u-admin", spaces.baselines[0].actor)
	}
	if body := storageReadAll(t, resp); !strings.Contains(body, `"uid":"spc-1"`) {
		t.Fatalf("baseline ack unexpected: %s", body)
	}

	// stale 提交:拒绝旧提交并回传当前版本(§4.3),逐字透传。
	spaces.failWith = errs.E(errs.CodeVersionConflict,
		"storage space spc-1 changed under the caller: expected entity_version 6, current 9",
		"uid", "spc-1", "expectedVersion", "6", "currentVersion", "9")
	resp = storageDoMatch(t, srv, http.MethodPost, "/api/v1/storage/spaces/spc-1/baseline", storageTestSession, "6")
	if resp.StatusCode != errs.CodeVersionConflict.HTTPStatus() {
		t.Fatalf("stale baseline = %d, want 409", resp.StatusCode)
	}
	env = decodeStorageEnvelope(t, resp)
	if env.Error.Code != "RESOURCE_VERSION_CONFLICT" || env.Error.Details["currentVersion"] != "9" {
		t.Fatalf("stale baseline envelope = %+v", env.Error)
	}
}

// TestStorageDisksListAndDetail 钉磁盘观察投影:该世代还没有扫描时 scan
// 如实 null + disks [];扫描在场时判定证据逐字上屏;model/temperature/
// SMART 无域字段位,投影不得发明;详情按 major:minor 寻址,缺席 typed
// NOT_FOUND。
func TestStorageDisksListAndDetail(t *testing.T) {
	disks := &storageStubDisks{}
	srv := newStorageServer(t, &storageStubSpaces{}, disks)

	// 没有任何已落账扫描:scan null、disks [](新 boot 不继承旧世代)。
	resp := storageDoMatch(t, srv, http.MethodGet, "/api/v1/storage/disks", storageTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disks = %d, want 200", resp.StatusCode)
	}
	if body := storageReadAll(t, resp); !strings.Contains(body, `"scan":null`) || !strings.Contains(body, `"disks":[]`) {
		t.Fatalf("absent scan must render null/[]: %s", body)
	}

	ioErrs := int64(4)
	disks.scan = &StorageScanView{
		ScanID: "devscan-1", BootID: "boot-7", Coverage: "PARTIAL", Fresh: false,
		StartedAt: "s", CollectedAt: "co", CommittedAt: "cm",
		SourceErrs: []string{"LSBLK: timeout"},
	}
	disks.disks = []StorageDiskView{
		{MajorMinor: "8:0", Name: "sda", DeviceType: "disk", SizeBytes: 500107862016,
			Serial: "WD-123", WWN: "0x5", UUID: "u-1", Fstype: "ext4", Label: "data",
			IOErrCount: &ioErrs, Judgement: "IN_USE", Reasons: []string{"DEVICE_MOUNTED", "HOLDER_MD"}},
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 500107862016,
			Judgement: "ELIGIBLE", Reasons: []string{"IDENTITY_WWN_SERIAL"}},
	}
	resp = storageDoMatch(t, srv, http.MethodGet, "/api/v1/storage/disks", storageTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disks 2 = %d, want 200", resp.StatusCode)
	}
	body := storageReadAll(t, resp)
	for _, want := range []string{
		`"scanId":"devscan-1"`, `"coverage":"PARTIAL"`, `"fresh":false`,
		`"majorMinor":"8:0"`, `"serial":"WD-123"`, `"ioErrCount":4`,
		`"judgement":"IN_USE"`, `"reasons":["DEVICE_MOUNTED","HOLDER_MD"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("disks body missing %s: %s", want, body)
		}
	}
	// 判定证据是「用途」的诚实投影:第二块盘无挂载证据,无用途字段可编
	// ——视图只有 judgement/reasons,没有发明 mounts/model/temperature。
	if strings.Contains(strings.ToLower(body), "model") || strings.Contains(strings.ToLower(body), "temperature") ||
		strings.Contains(strings.ToLower(body), "smart") || strings.Contains(body, `"mounts"`) {
		t.Fatalf("invented health/model vocabulary leaked into the projection: %s", body)
	}
	// IOErrCount 缺席的盘:nil 如实缺席(Unknown,不填零)。
	if !strings.Contains(body, `"majorMinor":"8:16"`) ||
		strings.Contains(body, `"ioErrCount":0`) {
		t.Fatalf("absent ioErrCount must stay omitted: %s", body)
	}

	// 详情:major:minor 寻址(boot 期身份;设备名是别名,不当寻址键)。
	resp = storageDoMatch(t, srv, http.MethodGet, "/api/v1/storage/disks/8:0", storageTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disk detail = %d, want 200", resp.StatusCode)
	}
	if disks.gotDisk != "8:0" {
		t.Fatalf("detail lookup key = %q, want 8:0", disks.gotDisk)
	}
	resp = storageDoMatch(t, srv, http.MethodGet, "/api/v1/storage/disks/9:9", storageTestSession, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown disk = %d, want 404", resp.StatusCode)
	}
	if e := decodeStorageEnvelope(t, resp); e.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", e.Error.Code)
	}
}

func TestStorageMethodNotAllowed(t *testing.T) {
	srv := newStorageServer(t, &storageStubSpaces{}, &storageStubDisks{})
	resp := storageDoMatch(t, srv, http.MethodDelete, "/api/v1/storage/spaces/spc-1", storageTestSession, "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE space = %d, want 405", resp.StatusCode)
	}
	resp = storageDoMatch(t, srv, http.MethodPost, "/api/v1/storage/disks", storageTestSession, "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST disks = %d, want 405", resp.StatusCode)
	}
}

// 构造期 fail-closed:两个注入面、会话门与基线管理角色门缺一不可。
func TestStorageServiceConstructionFailClosed(t *testing.T) {
	spaces := &storageStubSpaces{}
	disks := &storageStubDisks{}
	if _, err := NewStorageService(StorageDeps{Disks: disks, Sessions: storageStubSessions{}, Authorize: func(SessionPrincipal) error { return nil }}); err == nil {
		t.Fatal("missing space surface accepted")
	}
	if _, err := NewStorageService(StorageDeps{Spaces: spaces, Sessions: storageStubSessions{}, Authorize: func(SessionPrincipal) error { return nil }}); err == nil {
		t.Fatal("missing disk surface accepted")
	}
	if _, err := NewStorageService(StorageDeps{Spaces: spaces, Disks: disks, Authorize: func(SessionPrincipal) error { return nil }}); err == nil {
		t.Fatal("missing session resolver accepted")
	}
}
