package api

// protection_overview_test.go — 四分区聚合面钉测(naslo-dpt.3):构造期
// fail-closed(无 surface / 无会话门的面不允许存在)、会话门 401 信封逐
// 字、全域问法 200 + 投影逐字(缺席词逐字上屏,空集 [] 正规化)、folder
// 问法两寻址参数逐字转发、typed 拒绝逐字透传(单边寻址的 SCHEMA_INVALID
// 裁决在装配,本面零改写)、非 typed 错误 INTERNAL 信封兜底、CSRF 门、
// 路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (versions_test.go 同姿势)。缺席 wire 词是字面量,与域常量无 import
// 关系(api 非测试代码不 import 域;wire 词三向钉的域侧在
// internal/domain/protection/overview_test.go)。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

const overviewTestSession = "overview-test-session"

func overviewTestCookies() []*http.Cookie {
	return []*http.Cookie{{Name: SessionCookieName, Value: overviewTestSession}}
}

func overviewTestEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// fakeOverviewSessions 只认 overviewTestSession(独立命名,不复用
// versions 测试会话——面间零共享符号)。
type fakeOverviewSessions struct{}

func (fakeOverviewSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == overviewTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "overview-test: invalid session")
}

// fakeOverviewSurface 记录寻址转发,回放固定投影与注入错误。
type fakeOverviewSurface struct {
	lastSpaceUID string
	lastPath     string
	calls        int

	view ProtectionOverviewView
	err  error
}

func (f *fakeOverviewSurface) ProtectionOverview(_ context.Context, principal, spaceUid, path string) (ProtectionOverviewView, error) {
	f.calls++
	f.lastSpaceUID, f.lastPath = spaceUid, path
	if f.err != nil {
		return ProtectionOverviewView{}, f.err
	}
	return f.view, nil
}

// overviewTestView 是固定四分区投影:一个全缺席形态(引擎未接线、无备
// 份任务、sync 未接入、版本历史两来源全缺席)——缺席是裁决不是藏匿,
// wire 上逐字可见。
func overviewTestView() ProtectionOverviewView {
	return ProtectionOverviewView{
		Scope: "global",
		Snapshot: ProtectionPartitionView{
			Partition: "snapshot", Reason: "SNAPSHOT_ENGINE_NOT_WIRED",
		},
		Backup: BackupOverviewView{
			Status: ProtectionPartitionView{Partition: "backup", Reason: "NO_BACKUP_TASKS"},
			Tasks:  []BackupTaskFactView{},
		},
		Sync: SyncOverviewView{
			Status: ProtectionPartitionView{Partition: "sync", Reason: "SYNC_SURFACE_NOT_WIRED"},
			Jobs:   []SyncJobFactView{},
		},
		Versions: VersionsOverviewView{
			Status: ProtectionPartitionView{Partition: "versionHistory"},
			Sources: []VersionSourceView{
				{Source: "snapshot", Reason: "SNAPSHOT_ENGINE_NOT_WIRED"},
				{Source: "backup", Reason: "NO_BACKUP_TASKS"},
			},
		},
	}
}

type overviewFixture struct {
	svc     *ProtectionOverviewService
	surface *fakeOverviewSurface
}

func newOverviewAPIFixture(t *testing.T) *overviewFixture {
	t.Helper()
	f := &overviewFixture{surface: &fakeOverviewSurface{}}
	f.surface.view = overviewTestView()
	svc, err := NewProtectionOverviewService(ProtectionOverviewDeps{
		Surface:  f.surface,
		Sessions: fakeOverviewSessions{},
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, "2026-10-05T12:00:00Z")
			return n
		},
	})
	if err != nil {
		t.Fatalf("overview service: %v", err)
	}
	f.svc = svc
	return f
}

func (f *overviewFixture) do(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	for _, c := range overviewTestCookies() {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.svc.Handler().ServeHTTP(rec, req)
	return rec
}

func TestOverviewConstructorFailClosed(t *testing.T) {
	_, err := NewProtectionOverviewService(ProtectionOverviewDeps{
		Sessions: fakeOverviewSessions{},
	})
	if err == nil {
		t.Fatal("no-surface construction must fail (fail-closed)")
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeInternal {
		t.Fatalf("err = %v, want typed INTERNAL", err)
	}
	_, err = NewProtectionOverviewService(ProtectionOverviewDeps{
		Surface: &fakeOverviewSurface{},
	})
	if err == nil {
		t.Fatal("no-sessions construction must fail (会话门缺席的保护面不允许存在)")
	}
	if !errors.As(err, &e) || e.Code != errs.CodeInternal {
		t.Fatalf("err = %v, want typed INTERNAL", err)
	}
}

func TestOverviewSessionGuard(t *testing.T) {
	f := newOverviewAPIFixture(t)
	// 无 cookie 的裸请求(do 恒带测试会话,此处手工构造)。
	rec := httptest.NewRecorder()
	f.svc.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/protection/overview", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no-cookie status = %d, want 401", rec.Code)
	}
	if env := overviewTestEnvelope(t, rec); env.Message != "overview: session required" {
		t.Fatalf("401 信封逐字漂移: %q", env.Message)
	}
	if f.surface.calls != 0 {
		t.Fatal("会话拒绝后 surface 绝不被触达")
	}
	// 坏会话:typed 401 逐字透传。
	req := httptest.NewRequest("GET", "/api/v1/protection/overview", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "stale-token"})
	rec2 := httptest.NewRecorder()
	f.svc.Handler().ServeHTTP(rec2, req)
	if rec2.Code != http.StatusUnauthorized {
		t.Fatalf("bad-session status = %d, want 401", rec2.Code)
	}
	if env := overviewTestEnvelope(t, rec2); env.Message != "overview-test: invalid session" {
		t.Fatalf("typed 401 未逐字透传: %+v", env)
	}
}

func TestOverviewGlobalWire(t *testing.T) {
	f := newOverviewAPIFixture(t)
	rec := f.do(t, "GET", "/api/v1/protection/overview")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.lastSpaceUID != "" || f.surface.lastPath != "" {
		t.Fatalf("global query forwarded addressing = %q/%q, want empty", f.surface.lastSpaceUID, f.surface.lastPath)
	}
	var view ProtectionOverviewView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if view.Scope != "global" || view.SpaceUID != "" || view.Path != "" {
		t.Fatalf("scope echo = %s/%s/%s, want global with no folder addressing", view.Scope, view.SpaceUID, view.Path)
	}
	// 缺席词逐字上屏(不伪造「一切正常」)。
	if view.Snapshot.Available || view.Snapshot.Reason != "SNAPSHOT_ENGINE_NOT_WIRED" {
		t.Fatalf("snapshot = %+v, want absent verbatim", view.Snapshot)
	}
	if view.Backup.Status.Reason != "NO_BACKUP_TASKS" || view.Sync.Status.Reason != "SYNC_SURFACE_NOT_WIRED" {
		t.Fatalf("backup/sync = %+v / %+v, want absence words verbatim", view.Backup.Status, view.Sync.Status)
	}
	if view.Versions.Status.Partition != "versionHistory" || len(view.Versions.Sources) != 2 {
		t.Fatalf("versions = %+v, want two sources", view.Versions)
	}
	// 空集 [] 不是 null(canonical wire 上可见)。
	if !strings.Contains(rec.Body.String(), `"tasks":[]`) || !strings.Contains(rec.Body.String(), `"jobs":[]`) {
		t.Fatalf("empty sets not normalized: %s", rec.Body.String())
	}
}

func TestOverviewFolderWire(t *testing.T) {
	f := newOverviewAPIFixture(t)
	f.surface.view = ProtectionOverviewView{
		Scope:    "folder",
		SpaceUID: "spc-1",
		Path:     "photos",
		Snapshot: ProtectionPartitionView{Partition: "snapshot", Reason: "SNAPSHOT_ENGINE_NOT_WIRED"},
		Backup: BackupOverviewView{
			Status: ProtectionPartitionView{Partition: "backup", Reason: "NO_BACKUP_COVERAGE"},
			Tasks:  []BackupTaskFactView{},
		},
		Sync: SyncOverviewView{
			Status: ProtectionPartitionView{Partition: "sync", Reason: "NO_SYNC_COVERAGE"},
			Jobs:   []SyncJobFactView{},
		},
		Versions: VersionsOverviewView{
			Status: ProtectionPartitionView{Partition: "versionHistory"},
			Sources: []VersionSourceView{
				{Source: "snapshot", Reason: "SNAPSHOT_ENGINE_NOT_WIRED"},
				{Source: "backup", Reason: "NO_BACKUP_COVERAGE"},
			},
		},
	}
	rec := f.do(t, "GET", "/api/v1/protection/overview?spaceUid=spc-1&path=photos")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	// 两寻址参数逐字转发(所见即所问)。
	if f.surface.lastSpaceUID != "spc-1" || f.surface.lastPath != "photos" {
		t.Fatalf("forwarded = %q/%q, want spc-1/photos verbatim", f.surface.lastSpaceUID, f.surface.lastPath)
	}
	var view ProtectionOverviewView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if view.Scope != "folder" || view.SpaceUID != "spc-1" || view.Path != "photos" {
		t.Fatalf("folder echo = %s/%s/%s", view.Scope, view.SpaceUID, view.Path)
	}
	// folder 问法的覆盖缺席词逐字(本面新铸的 sync 词在 wire 上可见)。
	if view.Sync.Status.Reason != "NO_SYNC_COVERAGE" || view.Backup.Status.Reason != "NO_BACKUP_COVERAGE" {
		t.Fatalf("coverage words drifted: %+v / %+v", view.Backup.Status, view.Sync.Status)
	}

	// 在场任务事实逐字段透传(backup 任务 + sync 任务)。
	f2 := newOverviewAPIFixture(t)
	f2.surface.view = ProtectionOverviewView{
		Scope: "folder", SpaceUID: "spc-1", Path: "photos",
		Snapshot: ProtectionPartitionView{Partition: "snapshot", Available: true},
		Backup: BackupOverviewView{
			Status: ProtectionPartitionView{Partition: "backup", Available: true},
			Tasks: []BackupTaskFactView{{
				UID: "bkt-1", Name: "photos", Source: "/mnt/data/photos", Enabled: true,
				LastActivity: "2026-10-05T09:30:00.000000000Z",
			}},
		},
		Sync: SyncOverviewView{
			Status: ProtectionPartitionView{Partition: "sync", Available: true},
			Jobs: []SyncJobFactView{{
				UID: "sj-1", Direction: "PUSH", Mode: "MIRROR_MIRROR",
				SourceSpaceUID: "spc-1", SourceScope: "photos",
				DestSpaceUID: "spc-2", DestScope: "mirror",
				ActiveRunState: "RUNNING", OpenConflicts: 0, DeleteAuthorized: true,
			}},
		},
		Versions: VersionsOverviewView{
			Status: ProtectionPartitionView{Partition: "versionHistory", Available: true},
			Sources: []VersionSourceView{
				{Source: "snapshot", Available: true},
				{Source: "backup", Available: true},
			},
		},
	}
	rec = f2.do(t, "GET", "/api/v1/protection/overview?spaceUid=spc-1&path=photos")
	if rec.Code != http.StatusOK {
		t.Fatalf("presence status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"uid":"bkt-1"`, `"lastActivity":"2026-10-05T09:30:00.000000000Z"`,
		`"uid":"sj-1"`, `"deleteAuthorized":true`, `"activeRunState":"RUNNING"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("presence wire missing %s in %s", want, body)
		}
	}
}

func TestOverviewTypedPassthrough(t *testing.T) {
	f := newOverviewAPIFixture(t)
	// 单边寻址的 SCHEMA_INVALID 裁决在装配,本面逐字透传(零改写)。
	f.surface.err = errs.E(errs.CodeSchemaInvalid,
		"protection: spaceUid and path must be provided together", "field", "path")
	rec := f.do(t, "GET", "/api/v1/protection/overview?spaceUid=spc-1")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("one-sided addressing status = %d, want 422", rec.Code)
	}
	env := overviewTestEnvelope(t, rec)
	if env.Code != "SCHEMA_INVALID" || env.Message != "protection: spaceUid and path must be provided together" {
		t.Fatalf("typed refusal drifted: %+v", env)
	}
	if f.surface.lastSpaceUID != "spc-1" || f.surface.lastPath != "" {
		t.Fatalf("refused query still forwarded verbatim = %q/%q", f.surface.lastSpaceUID, f.surface.lastPath)
	}

	// 非 typed 错误:INTERNAL 信封兜底。
	f2 := newOverviewAPIFixture(t)
	f2.surface.err = errors.New("boom")
	rec = f2.do(t, "GET", "/api/v1/protection/overview")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("non-typed status = %d, want 500", rec.Code)
	}
	if env := overviewTestEnvelope(t, rec); env.Code != "INTERNAL" {
		t.Fatalf("INTERNAL envelope drifted: %+v", env)
	}
}

func TestOverviewBehindCSRF(t *testing.T) {
	// 本面只有 GET(纯读,无请求体,无可重放结局):CSRF 门只对 unsafe
	// 方法生效,装配层包裹本 mux 后 GET 照常受理——结构性地不存在可被
	// CSRF 的路由(versions/snapshot 的写端点才有 403 腿)。
	f := newOverviewAPIFixture(t)
	h := CSRFMiddleware(f.svc.Handler())
	req := httptest.NewRequest("GET", "/api/v1/protection/overview", nil)
	for _, c := range overviewTestCookies() {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET behind CSRF middleware status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.calls != 1 {
		t.Fatalf("surface calls = %d, want 1", f.surface.calls)
	}
}

func TestOverviewRoutes405(t *testing.T) {
	f := newOverviewAPIFixture(t)
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		req := httptest.NewRequest(method, "/api/v1/protection/overview", nil)
		for _, c := range overviewTestCookies() {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		f.svc.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s status = %d, want 405", method, rec.Code)
		}
	}
}
