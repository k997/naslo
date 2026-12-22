package api

// storage_spaces 配额面钉测(naslo-d3z.5):可选 Quota surface 的路由
// 挂载语义、会话门、严格解码、typed 拒绝逐字透传。三层配额域语义
// (UNSUPPORTED fail-closed、NAS_WRITE_FACE 诚实边界、用量无实时性承诺)
// 在 internal/domain/storage/quota_test.go 钉死;本面只钉传输投影。

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// fakeQuotaSurface 是 QuotaSurface 替身:记录请求,回放视图或 typed 错误。
type fakeQuotaSurface struct {
	setReq    StorageQuotaRequest
	setActor  string
	listLayer string
	listScope string
	delLayer  string
	delSubj   string
	delScope  string
	delVer    int64
	delActor  string

	setView  StorageQuotaView
	listView []StorageQuotaView
	err      error
}

func (f *fakeQuotaSurface) SetQuota(_ context.Context, actor string, req StorageQuotaRequest) (StorageQuotaView, error) {
	f.setActor = actor
	f.setReq = req
	if f.err != nil {
		return StorageQuotaView{}, f.err
	}
	return f.setView, nil
}

func (f *fakeQuotaSurface) ListQuotas(_ context.Context, layer, scopeUID string) ([]StorageQuotaView, error) {
	f.listLayer, f.listScope = layer, scopeUID
	if f.err != nil {
		return nil, f.err
	}
	return f.listView, nil
}

func (f *fakeQuotaSurface) DeleteQuota(_ context.Context, actor string, layer, subjectUID, scopeUID string, expectedVersion int64) error {
	f.delActor = actor
	f.delLayer, f.delSubj, f.delScope, f.delVer = layer, subjectUID, scopeUID, expectedVersion
	return f.err
}

func newQuotaSpacesTest(t *testing.T, quota QuotaSurface) (*httptest.Server, *fakeStorageSurface, *http.Client) {
	t.Helper()
	surface := &fakeStorageSurface{}
	svc, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:        surface,
		Sessions:       storageSpacesTestSession{principal: SessionPrincipal{UID: "usr-1", Name: "admin"}},
		Authorize:      func(SessionPrincipal) error { return nil },
		Quota:          quota,
		QuotaAuthorize: func(SessionPrincipal) error { return nil }, // 配额写门放行(naslo-7pn 钉测另设)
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

func quotaReadAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(raw)
}

// 未装配 Quota surface:配额路由不存在(404),创建/销毁面照常。
func TestQuotaRoutesAbsentWithoutSurface(t *testing.T) {
	server, _, client := newQuotaSpacesTest(t, nil)
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/plan", `{"goal":"SINGLE_DISK"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("plan without quota surface: status = %d, want 200", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPut, server.URL+"/api/v1/storage/quotas",
		strings.NewReader(`{"layer":"USER","subjectUid":"usr-x","limitBytes":1}`))
	req.Header.Set("Content-Type", "application/json")
	resp2, err := client.Do(req)
	if err != nil {
		t.Fatalf("put quotas: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotFound {
		t.Fatalf("unmounted quota route: status = %d, want 404(面缺席,不谎称存在)", resp2.StatusCode)
	}
}

func TestQuotaSetProjectionAndPassthrough(t *testing.T) {
	quota := &fakeQuotaSurface{setView: StorageQuotaView{
		Uid: "qta-1", Layer: "SHARED_FOLDER", SubjectUid: "shf-1", ScopeUid: "spc-1",
		LimitBytes: 5000, Enforcement: "NAS_WRITE_FACE", EntityVersion: 1,
	}}
	server, _, client := newQuotaSpacesTest(t, quota)
	req, _ := http.NewRequest(http.MethodPut, server.URL+"/api/v1/storage/quotas",
		strings.NewReader(`{"layer":"SHARED_FOLDER","subjectUid":"shf-1","limitBytes":5000,"expectedVersion":0}`))
	req.Header.Set("Content-Type", "application/json")
	resp2, err := client.Do(req)
	if err != nil {
		t.Fatalf("put quota: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp2.StatusCode)
	}
	if quota.setReq.Layer != "SHARED_FOLDER" || quota.setReq.SubjectUid != "shf-1" || quota.setReq.ExpectedVersion != 0 {
		t.Fatalf("surface request = %+v", quota.setReq)
	}
	if quota.setActor != "usr-1" {
		t.Fatalf("quota actor = %q, want authenticated session usr-1", quota.setActor)
	}
	raw := quotaReadAll(t, resp2)
	// 诚实边界逐字上屏:NAS_WRITE_FACE 执行范围与 usage 缺席(从未观察)。
	if !strings.Contains(raw, `"enforcement":"NAS_WRITE_FACE"`) {
		t.Fatalf("enforcement must be carried verbatim, got: %s", raw)
	}
	if strings.Contains(raw, `"usage"`) {
		t.Fatalf("never-observed usage must be omitted, got: %s", raw)
	}

	// 域 typed 拒绝逐字透传:空间层后端不支持 = UNSUPPORTED(422)。
	quota2 := &fakeQuotaSurface{err: errs.E(errs.CodeUnsupported,
		"backend \"single-disk\" does not enforce space-layer quota on this host")}
	server2, _, client2 := newQuotaSpacesTest(t, quota2)
	req3, _ := http.NewRequest(http.MethodPut, server2.URL+"/api/v1/storage/quotas",
		strings.NewReader(`{"layer":"SPACE","subjectUid":"spc-1","limitBytes":1000}`))
	req3.Header.Set("Content-Type", "application/json")
	resp3, err := client2.Do(req3)
	if err != nil {
		t.Fatalf("put space quota: %v", err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unsupported space quota: status = %d, want 422", resp3.StatusCode)
	}
	if body := quotaReadAll(t, resp3); !strings.Contains(body, `"UNSUPPORTED"`) {
		t.Fatalf("body must carry the typed code verbatim: %s", body)
	}
}

func TestQuotaListProjection(t *testing.T) {
	quota := &fakeQuotaSurface{listView: []StorageQuotaView{{
		Uid: "qta-1", Layer: "USER", SubjectUid: "usr-9", ScopeUid: "spc-1",
		LimitBytes: 7000, Enforcement: "NAS_WRITE_FACE", EntityVersion: 2,
		Usage: &StorageQuotaUsageView{Bytes: 1234, ObservedAt: "2026-10-05T00:00:00.000000000Z"},
	}}}
	server, _, client := newQuotaSpacesTest(t, quota)
	resp, err := client.Get(server.URL + "/api/v1/storage/quotas/USER/spc-1")
	if err != nil {
		t.Fatalf("get quotas: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if quota.listLayer != "USER" || quota.listScope != "spc-1" {
		t.Fatalf("surface list args = %s/%s", quota.listLayer, quota.listScope)
	}
	raw := quotaReadAll(t, resp)
	// 用量数字带 observedAt(无实时性承诺;新鲜度归消费方裁决)。
	if !strings.Contains(raw, `"observedAt":"2026-10-05T00:00:00.000000000Z"`) {
		t.Fatalf("usage observation time must be carried, got: %s", raw)
	}
}

func TestQuotaDeleteCAS(t *testing.T) {
	quota := &fakeQuotaSurface{}
	server, _, client := newQuotaSpacesTest(t, quota)

	// 缺 expectedVersion:SCHEMA_INVALID(没有版本声明的删除不接受)。
	req, _ := http.NewRequest(http.MethodDelete,
		server.URL+"/api/v1/storage/quotas/SHARED_FOLDER/spc-1/shf-1", nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("delete without version: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("missing expectedVersion: status = %d, want 422", resp.StatusCode)
	}

	req2, _ := http.NewRequest(http.MethodDelete,
		server.URL+"/api/v1/storage/quotas/SHARED_FOLDER/spc-1/shf-1?expectedVersion=3", nil)
	resp2, err := client.Do(req2)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: status = %d, want 204", resp2.StatusCode)
	}
	if quota.delLayer != "SHARED_FOLDER" || quota.delSubj != "shf-1" || quota.delScope != "spc-1" || quota.delVer != 3 {
		t.Fatalf("surface delete args = %s/%s/%s v%d", quota.delLayer, quota.delSubj, quota.delScope, quota.delVer)
	}
	if quota.delActor != "usr-1" {
		t.Fatalf("quota delete actor = %q, want authenticated session usr-1", quota.delActor)
	}
}

func TestQuotaGuardRequiresSession(t *testing.T) {
	server, _, _ := newQuotaSpacesTest(t, &fakeQuotaSurface{})
	bare := &http.Client{}
	req, _ := http.NewRequest(http.MethodPut, server.URL+"/api/v1/storage/quotas",
		strings.NewReader(`{"layer":"USER","subjectUid":"usr-1","limitBytes":1}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := bare.Do(req)
	if err != nil {
		t.Fatalf("put without session: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (会话门)", resp.StatusCode)
	}
}
