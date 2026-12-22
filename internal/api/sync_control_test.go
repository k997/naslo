package api

// sync_control_test.go — 任务手动控制 HTTP 面钉测(naslo-y6b1):Run Now
// (202 + 已接纳 Operation;幂等键门;admin 角色门)、调度暂停/恢复(200 +
// 摘要;并发双写 typed 冲突逐字)、run 历史读面(会话门;limit 形状;未知
// uid 同一 NOT_FOUND)。写动词一律 admin——同步任务是部署级事实;读面
// 只过会话门。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

func newSyncControlEnv(t *testing.T, admin bool) (*SyncService, *fakeSyncSurface) {
	t.Helper()
	fake := &fakeSyncSurface{ledger: map[string]syncTestLedgerEntry{}}
	svc, err := NewSyncService(SyncDeps{
		Surface: fake,
		TaskAuthorize: func(p SessionPrincipal) error {
			if !admin {
				return errs.E(errs.CodePermissionDenied,
					"sync: sync task management requires the admin role", "principal", p.UID)
			}
			return nil
		},
		Sessions: fakeSyncSessions{},
		Now:      func() time.Time { return time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("sync service: %v", err)
	}
	return svc, fake
}

func TestSyncRunNowAcceptsOperationWithKey(t *testing.T) {
	svc, fake := newSyncControlEnv(t, true)
	fake.runAccepted = SyncRunAccepted{
		UID: "op-run-1", Kind: "sync.run", Target: "sync/job/syncjob-1",
		State: "queued", Subject: "usr-admin", CreatedAt: "2026-10-24T12:00:00.000000000Z",
	}
	h := svc.Handler()
	// 无会话 → 401。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs/syncjob-1/run", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	// 缺幂等键 → 428(键形状门先于域面)。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs/syncjob-1/run", "", syncTestSession); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing key = %d, want 428", rec.Code)
	}
	if fake.runCalls != 0 {
		t.Fatal("a keyless run reached the surface")
	}
	// 受理 → 202 + Operation 视图;键逐字转发(丢失响应的重试收敛同一行)。
	rec := t80DoKey(t, h, http.MethodPost, "/api/v1/sync/jobs/syncjob-1/run", syncTestSession, "run-key-1")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("run = %d %s, want 202", rec.Code, rec.Body.String())
	}
	if fake.runCalls != 1 || fake.lastRunJobUID != "syncjob-1" || fake.lastRunKey != "run-key-1" {
		t.Fatalf("surface calls = %d job=%q key=%q", fake.runCalls, fake.lastRunJobUID, fake.lastRunKey)
	}
	view := decodeSyncRunAccepted(t, rec)
	if view.UID != "op-run-1" || view.Kind != "sync.run" || view.State != "queued" {
		t.Fatalf("accepted view = %+v", view)
	}
}

func TestSyncRunNowRequiresAdmin(t *testing.T) {
	svc, fake := newSyncControlEnv(t, false)
	h := svc.Handler()
	rec := t80DoKey(t, h, http.MethodPost, "/api/v1/sync/jobs/syncjob-1/run", syncTestSession, "k")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin run = %d, want 403", rec.Code)
	}
	if fake.runCalls != 0 {
		t.Fatal("a non-admin run reached the surface")
	}
}

func TestSyncPauseResumeAdminGatedAndSummary(t *testing.T) {
	svc, fake := newSyncControlEnv(t, true)
	fake.pauseSummary = SyncJobSummary{UID: "syncjob-1", ConflictPolicy: "FAIL"}
	h := svc.Handler()
	// 暂停 → 200 + 摘要(Paused=true,事实来自域读回)。
	rec := t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs/syncjob-1/pause", "", syncTestSession)
	if rec.Code != http.StatusOK {
		t.Fatalf("pause = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got == "" || !containsJSONField(got, `"paused":true`) {
		t.Fatalf("pause body = %s, want paused:true", got)
	}
	// 恢复 → 200 + 摘要(Paused=false)。
	rec = t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs/syncjob-1/resume", "", syncTestSession)
	if rec.Code != http.StatusOK {
		t.Fatalf("resume = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); !containsJSONField(got, `"paused":false`) {
		t.Fatalf("resume body = %s, want paused:false", got)
	}
	if fake.pauseCalls != 1 || fake.resumeCalls != 1 || fake.lastPauseJobUID != "syncjob-1" {
		t.Fatalf("surface calls = %d/%d job=%q", fake.pauseCalls, fake.resumeCalls, fake.lastPauseJobUID)
	}
	// 非 admin:两个动词都 403 且零触达。
	svc2, fake2 := newSyncControlEnv(t, false)
	h2 := svc2.Handler()
	for _, path := range []string{"/api/v1/sync/jobs/syncjob-1/pause", "/api/v1/sync/jobs/syncjob-1/resume"} {
		if rec := t80Do(t, h2, http.MethodPost, path, "", syncTestSession); rec.Code != http.StatusForbidden {
			t.Fatalf("non-admin %s = %d, want 403", path, rec.Code)
		}
	}
	if fake2.pauseCalls != 0 || fake2.resumeCalls != 0 {
		t.Fatal("a non-admin pause/resume reached the surface")
	}
}

func TestSyncPauseConflictPassthrough(t *testing.T) {
	svc, fake := newSyncControlEnv(t, true)
	fake.pauseErr = errs.E(errs.CodeVersionConflict,
		"sync: the job's pause state moved concurrently; re-observe and retry", "uid", "syncjob-1")
	h := svc.Handler()
	rec := t80Do(t, h, http.MethodPost, "/api/v1/sync/jobs/syncjob-1/pause", "", syncTestSession)
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflicted pause = %d, want 409", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != errs.Code("RESOURCE_VERSION_CONFLICT") {
		t.Fatalf("want the typed conflict verbatim, got %+v", env)
	}
}

func TestSyncRunsReadFace(t *testing.T) {
	svc, fake := newSyncControlEnv(t, false) // 读面:会话门即可
	fake.runs = []SyncRunView{{
		UID: "run-1", JobUID: "syncjob-1", State: "COMPLETED", Complete: true,
		Created: 1, CreatedAt: "2026-10-24T11:00:00.000000000Z",
	}}
	fake.getRun = fake.runs[0]
	h := svc.Handler()
	// 列表:会话门,默认 limit 由域裁决(0 直传);主体与 jobUid 逐字
	// 转发(naslo-awqh:装配面据此过滤)。
	rec := t80Do(t, h, http.MethodGet, "/api/v1/sync/jobs/syncjob-1/runs", "", syncTestSession)
	if rec.Code != http.StatusOK {
		t.Fatalf("runs = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if fake.runsCalls != 1 || fake.lastRunsLimit != 0 {
		t.Fatalf("runs calls = %d limit = %d", fake.runsCalls, fake.lastRunsLimit)
	}
	if fake.runsPrincipal != "usr-admin" || fake.lastRunsJobUID != "syncjob-1" {
		t.Fatalf("runs forwarded = %q/%q, want usr-admin/syncjob-1", fake.runsPrincipal, fake.lastRunsJobUID)
	}
	// limit 非整数 → 422(传输侧形状,不触面)。
	rec = t80Do(t, h, http.MethodGet, "/api/v1/sync/jobs/syncjob-1/runs?limit=abc", "", syncTestSession)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad limit = %d, want 422", rec.Code)
	}
	if fake.runsCalls != 1 {
		t.Fatal("a malformed limit reached the surface")
	}
	// 单查:会话门;未知 uid 同一 typed NOT_FOUND。
	rec = t80Do(t, h, http.MethodGet, "/api/v1/sync/jobs/syncjob-1/runs/run-1", "", syncTestSession)
	if rec.Code != http.StatusOK {
		t.Fatalf("get run = %d, want 200", rec.Code)
	}
	if fake.getRunCalls != 1 || fake.lastRunUID != "run-1" {
		t.Fatalf("get run calls = %d uid = %q", fake.getRunCalls, fake.lastRunUID)
	}
	if fake.getRunPrincipal != "usr-admin" {
		t.Fatalf("get run principal = %q, want usr-admin forwarded (naslo-awqh)", fake.getRunPrincipal)
	}
	fake.getRunErr = errs.E(errs.CodeNotFound, "sync run run-nope not found")
	rec = t80Do(t, h, http.MethodGet, "/api/v1/sync/jobs/syncjob-1/runs/run-nope", "", syncTestSession)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown run = %d, want 404", rec.Code)
	}
	// 无会话 → 401。
	if rec := t80Do(t, h, http.MethodGet, "/api/v1/sync/jobs/syncjob-1/runs", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
}

// t80DoKey issues one POST with the session cookie and an Idempotency-Key
// header (the manual-run face's required handle).
func t80DoKey(t *testing.T, h http.Handler, method, path, session, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(""))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	req.Header.Set(HeaderIdempotencyKey, key)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeSyncRunAccepted(t *testing.T, rec *httptest.ResponseRecorder) SyncRunAccepted {
	t.Helper()
	var view SyncRunAccepted
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode accepted view %q: %v", rec.Body.String(), err)
	}
	return view
}

func containsJSONField(body, field string) bool {
	return strings.Contains(body, field)
}
