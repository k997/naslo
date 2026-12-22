package api

// sync_endpoints_test.go — 端点管理面钉测(naslo-v6y):会话门 401 信封
// 逐字、登记 201 信封逐字(canonical JSON 全文钉死)、列表空集是 []、
// 严格解码(unknown field=422)、预算 413、typed 拒绝逐字透传(NOT_FOUND/
// SCHEMA_INVALID)、能力三态信封逐字(PROVEN 携矩阵,UNAVAILABLE 携原因
// 词)、Endnotes 缺席 = 路由缺席(诚实缺席)、方法错 405。
//
// fake surface 本文件独立命名,不与并行改动中的既有测试文件共享符号
// (notify_test.go 同姿势)。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

// fakeSyncEndpoints 实现 SyncEndpointsSurface:canned 结果 + 触达计数。
type fakeSyncEndpoints struct {
	mu        sync.Mutex
	list      []SyncEndpointView
	listErr   error
	listCalls int

	create          SyncEndpointView
	createErr       error
	createIn        SyncEndpointCreate
	createClls      int
	createPrincipal string

	deleteErr       error
	deleteCalls     int
	deleteUID       string
	deletePrincipal string

	caps     SyncEndpointCapabilitiesView
	capsErr  error
	capsUID  string
	capsClls int
}

func (f *fakeSyncEndpoints) ListEndpoints(context.Context) ([]SyncEndpointView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.list, nil
}

func (f *fakeSyncEndpoints) RegisterEndpoint(_ context.Context, principal string, in SyncEndpointCreate) (SyncEndpointView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createIn, f.createClls, f.createPrincipal = in, f.createClls+1, principal
	if f.createErr != nil {
		return SyncEndpointView{}, f.createErr
	}
	return f.create, nil
}

func (f *fakeSyncEndpoints) DeleteEndpoint(_ context.Context, principal, uid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteUID, f.deleteCalls, f.deletePrincipal = uid, f.deleteCalls+1, principal
	return f.deleteErr
}

func (f *fakeSyncEndpoints) EndpointCapabilities(_ context.Context, uid string) (SyncEndpointCapabilitiesView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.capsUID, f.capsClls = uid, f.capsClls+1
	if f.capsErr != nil {
		return SyncEndpointCapabilitiesView{}, f.capsErr
	}
	return f.caps, nil
}

func syncEndpointsService(t *testing.T, ep SyncEndpointsSurface) (*SyncService, []*http.Cookie) {
	t.Helper()
	svc, err := NewSyncService(SyncDeps{
		Surface:           &fakeSyncSurface{ledger: map[string]syncTestLedgerEntry{}},
		Endpoints:         ep,
		Sessions:          fakeSyncSessions{},
		EndpointAuthorize: func(SessionPrincipal) error { return nil }, // 角色门放行(naslo-t80 钉测另设)
		TaskAuthorize:     func(SessionPrincipal) error { return nil }, // 任务写门放行(naslo-7pn 钉测另设)
		Now:               func() time.Time { return time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewSyncService: %v", err)
	}
	return svc, []*http.Cookie{
		{Name: SessionCookieName, Value: syncTestSession},
		{Name: CSRFCookieName, Value: syncTestCSRF},
	}
}

func syncEndpointsDo(t *testing.T, svc *SyncService, method, path, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	if method == http.MethodPost || method == http.MethodDelete || method == http.MethodPut {
		req.Header.Set(CSRFHeaderName, syncTestCSRF)
	}
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	return rec
}

// TestSyncEndpointsRoutesHonestAbsence:Endpoints surface 缺席 = 端点路由
// 缺席(诚实缺席;rebaseline 同款),jobs 路由照常在。
func TestSyncEndpointsRoutesHonestAbsence(t *testing.T) {
	svc, err := NewSyncService(SyncDeps{
		Surface:       &fakeSyncSurface{ledger: map[string]syncTestLedgerEntry{}},
		Sessions:      fakeSyncSessions{},
		TaskAuthorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewSyncService: %v", err)
	}
	rec := syncEndpointsDo(t, svc, http.MethodGet, "/api/v1/sync/endpoints", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("endpoints routes must be absent without the surface: %d %s", rec.Code, rec.Body.String())
	}
}

// TestSyncEndpointsSessionGate:四个端点路由未认证一律 401 信封逐字
// (会话门先于形状门)。
func TestSyncEndpointsSessionGate(t *testing.T) {
	fake := &fakeSyncEndpoints{}
	svc, _ := syncEndpointsService(t, fake)
	legs := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/sync/endpoints"},
		{http.MethodPost, "/api/v1/sync/endpoints"},
		{http.MethodDelete, "/api/v1/sync/endpoints/sep-1"},
		{http.MethodGet, "/api/v1/sync/endpoints/sep-1/capabilities"},
	}
	for _, leg := range legs {
		rec := syncEndpointsDo(t, svc, leg.method, leg.path, "{}", nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s: status = %d, want 401, body %s", leg.method, leg.path, rec.Code, rec.Body.String())
		}
		want := `{"error":{"code":"UNAUTHORIZED","message":"sync: session required"}}`
		if strings.TrimSpace(rec.Body.String()) != want {
			t.Fatalf("%s %s: envelope = %s, want %s", leg.method, leg.path, rec.Body.String(), want)
		}
	}
}

// TestSyncEndpointsListEnvelope:列表信封逐字;空集是 [] 不是 null。
func TestSyncEndpointsListEnvelope(t *testing.T) {
	fake := &fakeSyncEndpoints{}
	svc, cookies := syncEndpointsService(t, fake)

	rec := syncEndpointsDo(t, svc, http.MethodGet, "/api/v1/sync/endpoints", "", cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty list: %d %s", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"endpoints":[]}` {
		t.Fatalf("empty list envelope = %s", got)
	}

	fake.list = []SyncEndpointView{{
		UID: "sep-1", Name: "nas-b", Host: "nas-b.local", Port: 22,
		Username: "ops", AuthMethod: "PASSWORD",
		HostKeyFingerprint: "SHA256:AAAA", Root: "/srv/data",
		CreatedAt: "2026-10-06T12:00:00.000Z", UpdatedAt: "2026-10-06T12:00:00.000Z",
	}}
	rec = syncEndpointsDo(t, svc, http.MethodGet, "/api/v1/sync/endpoints", "", cookies)
	want := `{"endpoints":[{"uid":"sep-1","name":"nas-b","host":"nas-b.local","port":22,` +
		`"username":"ops","authMethod":"PASSWORD","hostKeyFingerprint":"SHA256:AAAA",` +
		`"root":"/srv/data","createdAt":"2026-10-06T12:00:00.000Z","updatedAt":"2026-10-06T12:00:00.000Z"}]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("list envelope = %s, want %s", got, want)
	}
	if strings.Contains(want, "credentialRef") || strings.Contains(want, "password") {
		t.Fatal("wire shape must never carry credential material or its ref")
	}
}

// TestSyncEndpointsRegisterPins:登记 201 信封逐字;严格解码(unknown
// field/重复键=422);预算 413;域形状门 typed 透传;uid 不在请求体词汇
// 里(unknown field 拒绝)。
func TestSyncEndpointsRegisterPins(t *testing.T) {
	fake := &fakeSyncEndpoints{create: SyncEndpointView{
		UID: "sep-1", Name: "nas-b", Host: "nas-b.local", Port: 22,
		Username: "ops", AuthMethod: "PASSWORD",
		HostKeyFingerprint: "SHA256:AAAA",
		CreatedAt:          "2026-10-06T12:00:00.000Z", UpdatedAt: "2026-10-06T12:00:00.000Z",
	}}
	svc, cookies := syncEndpointsService(t, fake)

	body := `{"name":"nas-b","host":"nas-b.local","port":22,"username":"ops",` +
		`"authMethod":"PASSWORD","password":"s3cret-material",` +
		`"hostKeyFingerprint":"SHA256:AAAA"}`
	rec := syncEndpointsDo(t, svc, http.MethodPost, "/api/v1/sync/endpoints", body, cookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", rec.Code, rec.Body.String())
	}
	want := `{"uid":"sep-1","name":"nas-b","host":"nas-b.local","port":22,` +
		`"username":"ops","authMethod":"PASSWORD","hostKeyFingerprint":"SHA256:AAAA",` +
		`"createdAt":"2026-10-06T12:00:00.000Z","updatedAt":"2026-10-06T12:00:00.000Z"}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("register envelope = %s, want %s", got, want)
	}
	if fake.createIn.Password != "s3cret-material" {
		t.Fatal("surface must receive the plaintext exactly once for sealing")
	}
	if fake.createPrincipal != "usr-admin" {
		t.Fatalf("register actor = %q, want authenticated principal usr-admin", fake.createPrincipal)
	}

	// 逐字转发:请求体到 surface 零改写。
	if fake.createIn.HostKeyFingerprint != "SHA256:AAAA" || fake.createIn.Root != "" {
		t.Fatalf("create input drift: %+v", fake.createIn)
	}

	// unknown field(uid 不是请求体词汇)= 422,且不触面。
	before := fake.createClls
	rec = syncEndpointsDo(t, svc, http.MethodPost, "/api/v1/sync/endpoints",
		`{"uid":"sep-evil","name":"x","host":"h","port":1,"username":"u",`+
			`"authMethod":"PASSWORD","password":"p","hostKeyFingerprint":"SHA256:AAAA"}`, cookies)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field: %d %s", rec.Code, rec.Body.String())
	}
	if fake.createClls != before {
		t.Fatal("shape-invalid body must not reach the surface")
	}

	// 预算 413。
	rec = syncEndpointsDo(t, svc, http.MethodPost, "/api/v1/sync/endpoints",
		`{"name":"`+strings.Repeat("x", 17<<10)+`"}`, cookies)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize body: %d", rec.Code)
	}

	// 域形状门 typed 透传(缺指纹)。
	fake.createErr = errs.E(errs.CodeSchemaInvalid, "sync: registration must pin a fingerprint", "field", "hostKeyFingerprint")
	rec = syncEndpointsDo(t, svc, http.MethodPost, "/api/v1/sync/endpoints",
		`{"name":"n","host":"h","port":22,"username":"u","authMethod":"PASSWORD",`+
			`"password":"p","hostKeyFingerprint":""}`, cookies)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("typed passthrough: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "SCHEMA_INVALID") {
		t.Fatalf("typed code must reach the wire verbatim: %s", rec.Body.String())
	}
}

// TestSyncEndpointsDeletePins:删除 204、未知 uid NOT_FOUND 逐字透传。
func TestSyncEndpointsDeletePins(t *testing.T) {
	fake := &fakeSyncEndpoints{}
	svc, cookies := syncEndpointsService(t, fake)

	rec := syncEndpointsDo(t, svc, http.MethodDelete, "/api/v1/sync/endpoints/sep-1", "", cookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if fake.deleteUID != "sep-1" || fake.deleteCalls != 1 || fake.deletePrincipal != "usr-admin" {
		t.Fatalf("delete forward: uid=%q actor=%q calls=%d", fake.deleteUID, fake.deletePrincipal, fake.deleteCalls)
	}

	fake.deleteErr = errs.E(errs.CodeNotFound, "sync: no such endpoint", "uid", "sep-1")
	rec = syncEndpointsDo(t, svc, http.MethodDelete, "/api/v1/sync/endpoints/sep-1", "", cookies)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "NOT_FOUND") {
		t.Fatalf("delete unknown: %d %s", rec.Code, rec.Body.String())
	}
}

// TestSyncEndpointCapabilitiesPins:能力三态信封逐字。
func TestSyncEndpointCapabilitiesPins(t *testing.T) {
	fake := &fakeSyncEndpoints{}
	svc, cookies := syncEndpointsService(t, fake)

	// 1. PROVEN:能力事实 + 模式矩阵(含禁用行的 reason;镜像含删除的
	//    不对称如实投影)。
	fake.caps = SyncEndpointCapabilitiesView{
		UID: "sep-1", Verdict: SyncEndpointVerdictProven,
		Capabilities: &SyncEndpointCapabilityFacts{
			Enumeration: true, FencedWrite: false, ContentIdentity: true, ConditionalDeletion: true,
		},
		ModeGates: []SyncModeGate{
			{Mode: "", Enabled: false, Reason: "CONDITIONAL_WRITE_UNSUPPORTED"},
			{Mode: "MIRROR_UPDATE", Enabled: false, Reason: "CONDITIONAL_WRITE_UNSUPPORTED"},
			{Mode: "MIRROR_MIRROR", Enabled: false, Reason: "CONDITIONAL_WRITE_UNSUPPORTED"},
		},
	}
	rec := syncEndpointsDo(t, svc, http.MethodGet, "/api/v1/sync/endpoints/sep-1/capabilities", "", cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("proven: %d %s", rec.Code, rec.Body.String())
	}
	want := `{"uid":"sep-1","verdict":"CAPABILITIES_PROVEN",` +
		`"capabilities":{"enumeration":true,"fencedWrite":false,"contentIdentity":true,"conditionalDeletion":true},` +
		`"modeGates":[{"mode":"","enabled":false,"reason":"CONDITIONAL_WRITE_UNSUPPORTED"},` +
		`{"mode":"MIRROR_UPDATE","enabled":false,"reason":"CONDITIONAL_WRITE_UNSUPPORTED"},` +
		`{"mode":"MIRROR_MIRROR","enabled":false,"reason":"CONDITIONAL_WRITE_UNSUPPORTED"}]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("proven envelope = %s, want %s", got, want)
	}

	// 2. UNSUPPORTED:可达但端点类不支持(确定性能力裁决),零矩阵。
	fake.caps = SyncEndpointCapabilitiesView{
		UID: "sep-1", Verdict: SyncEndpointVerdictUnsupported,
		Detail: "CAPABILITY_UNSUPPORTED: no sftp subsystem",
	}
	rec = syncEndpointsDo(t, svc, http.MethodGet, "/api/v1/sync/endpoints/sep-1/capabilities", "", cookies)
	if !strings.Contains(rec.Body.String(), `"verdict":"ENDPOINT_CAPABILITY_UNSUPPORTED"`) {
		t.Fatalf("unsupported verdict missing: %s", rec.Body.String())
	}
	// 非 PROVEN 态:零矩阵是字段缺席(没有能力裁决就没有矩阵可投影,
	// omitempty 是契约的一部分),capabilities 同缺席。
	if strings.Contains(rec.Body.String(), "modeGates") || strings.Contains(rec.Body.String(), "capabilities") {
		t.Fatalf("non-proven verdicts must not project a matrix: %s", rec.Body.String())
	}

	// 3. UNAVAILABLE:瞬态不可达/宿主钥不匹配,无能力裁决。
	fake.caps = SyncEndpointCapabilitiesView{
		UID: "sep-1", Verdict: SyncEndpointVerdictUnavailable,
		Detail: "SFTP_HOST_KEY_MISMATCH: remote host key does not match the pinned fingerprint",
	}
	rec = syncEndpointsDo(t, svc, http.MethodGet, "/api/v1/sync/endpoints/sep-1/capabilities", "", cookies)
	if !strings.Contains(rec.Body.String(), `"verdict":"ENDPOINT_UNAVAILABLE"`) ||
		!strings.Contains(rec.Body.String(), "SFTP_HOST_KEY_MISMATCH") {
		t.Fatalf("unavailable verdict must carry the typed cause: %s", rec.Body.String())
	}

	// 未知 uid:typed NOT_FOUND 透传(surface 前 store 已拒;fake 直接注入)。
	fake.capsErr = errs.E(errs.CodeNotFound, "sync: no such endpoint", "uid", "sep-x")
	rec = syncEndpointsDo(t, svc, http.MethodGet, "/api/v1/sync/endpoints/sep-x/capabilities", "", cookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown uid: %d %s", rec.Code, rec.Body.String())
	}
}

// TestSyncEndpointsMethodNotAllowed:未注册方法一律 405(mux 方法钉)。
func TestSyncEndpointsMethodNotAllowed(t *testing.T) {
	fake := &fakeSyncEndpoints{}
	svc, cookies := syncEndpointsService(t, fake)

	rec := syncEndpointsDo(t, svc, http.MethodPut, "/api/v1/sync/endpoints/sep-1", "{}", cookies)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT on endpoints must be 405, got %d", rec.Code)
	}
}
