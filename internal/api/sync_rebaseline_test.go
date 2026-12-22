package api

// sync_rebaseline_test.go — 重接纳面钉测(naslo-jbx 项13):会话门 401
// 信封逐字、200 信封逐字(canonical JSON 全文)与 principal/jobUid 逐字
// 转发、无字段命令体纪律(空 body 422、unknown field 422、超预算 413
// ——解码拒绝一律不触面)、域 typed 拒绝逐字透传、路由存在性(注入面
// 缺席 = 路由诚实 404;注册后未注册方法 405)、CSRF 门(POST 骑
// middleware,resolve 同姿势)。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (notify_test.go/sync_test.go 同姿势)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

const (
	rbTestSession = "rb-test-session"
	rbTestCSRF    = "rb-test-csrf-token"
	rbTestJobUID  = "syncjob-7"
	rbTestPath    = "/api/v1/sync/jobs/" + rbTestJobUID + "/rebaseline"
)

// fakeRebaselineSessions 只认 rbTestSession。
type fakeRebaselineSessions struct{}

func (fakeRebaselineSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == rbTestSession {
		return SessionPrincipal{UID: "usr-rb-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "rb-test: invalid session")
}

// fakeRebaselineSurface 记录转发形状,回答一枚固定结局。
type fakeRebaselineSurface struct {
	mu        sync.Mutex
	calls     int
	principal string
	jobUID    string
	result    SyncRebaselineResult
	err       error
}

func (f *fakeRebaselineSurface) Rebaseline(_ context.Context, principal, jobUID string) (SyncRebaselineResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.principal, f.jobUID = principal, jobUID
	if f.err != nil {
		return SyncRebaselineResult{}, f.err
	}
	if f.result.Head == "" {
		f.result = SyncRebaselineResult{
			JobUID: jobUID, Head: "head-rb-1", SupersededHead: "head-old-1", Accepted: 3,
			Coverage: SyncRebaselineCoverage{
				ScanIDs: []string{"scan-src", "scan-dst"}, Complete: true,
				SourceItems: 3, DestItems: 3,
			},
		}
	}
	return f.result, nil
}

type rebaselineFixture struct {
	svc     *SyncService
	surface *fakeRebaselineSurface
}

func newRebaselineFixture(t *testing.T) *rebaselineFixture {
	t.Helper()
	f := &rebaselineFixture{surface: &fakeRebaselineSurface{}}
	svc, err := NewSyncService(SyncDeps{
		Surface:       &fakeSyncSurface{},
		Rebaseline:    f.surface,
		Sessions:      fakeRebaselineSessions{},
		TaskAuthorize: func(SessionPrincipal) error { return nil }, // 任务写门放行(naslo-7pn 钉测另设)
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, "2026-10-05T12:00:00Z")
			return n
		},
	})
	if err != nil {
		t.Fatalf("sync service: %v", err)
	}
	f.svc = svc
	return f
}

func (f *rebaselineFixture) do(t *testing.T, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.svc.Handler().ServeHTTP(rec, req)
	return rec
}

func rbTestCookies(csrf bool) []*http.Cookie {
	c := []*http.Cookie{{Name: SessionCookieName, Value: rbTestSession}}
	if csrf {
		c = append(c, &http.Cookie{Name: CSRFCookieName, Value: rbTestCSRF})
	}
	return c
}

func rbTestEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// TestSyncRebaselineRequiresSession 钉会话门:无 cookie → 401 信封逐字;
// 无效会话 → 解析器 typed 401 逐字透传;域面零接触。
func TestSyncRebaselineRequiresSession(t *testing.T) {
	f := newRebaselineFixture(t)

	rec := f.do(t, http.MethodPost, rbTestPath, "{}", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no-session status = %d, want 401 (body %s)", rec.Code, rec.Body.String())
	}
	if env := rbTestEnvelope(t, rec); env.Code != errs.CodeUnauthorized || env.Message != "sync: session required" {
		t.Fatalf("no-session envelope = %v, want UNAUTHORIZED verbatim", env)
	}

	rec = f.do(t, http.MethodPost, rbTestPath, "{}",
		[]*http.Cookie{{Name: SessionCookieName, Value: "bogus"}}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid session status = %d, want 401", rec.Code)
	}
	if env := rbTestEnvelope(t, rec); env.Message != "rb-test: invalid session" {
		t.Fatalf("invalid session message = %q, want verbatim passthrough", env.Message)
	}
	if f.surface.calls != 0 {
		t.Fatal("session-refused rebaseline must not reach the surface")
	}
}

// TestSyncRebaselineEnvelopeVerbatim 钉 200 信封逐字(canonical JSON:
// 字段序、omitempty 腿)与逐字转发(principal + 路径段 jobUid)。
func TestSyncRebaselineEnvelopeVerbatim(t *testing.T) {
	f := newRebaselineFixture(t)
	rec := f.do(t, http.MethodPost, rbTestPath, "{}", rbTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("rebaseline status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"jobUid":"syncjob-7","head":"head-rb-1","supersededHead":"head-old-1",` +
		`"accepted":3,"coverage":{"scanIds":["scan-src","scan-dst"],"complete":true,` +
		`"sourceItems":3,"destItems":3}}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("rebaseline body =\n%s\nwant\n%s", got, want)
	}
	if f.surface.calls != 1 || f.surface.principal != "usr-rb-admin" || f.surface.jobUID != rbTestJobUID {
		t.Fatalf("forwarded shape = calls %d principal %q job %q",
			f.surface.calls, f.surface.principal, f.surface.jobUID)
	}

	// 首次基线化:没有旧头(supersededHead 省略)。
	f.surface.result = SyncRebaselineResult{JobUID: rbTestJobUID, Head: "head-fresh", Accepted: 2}
	rec = f.do(t, http.MethodPost, rbTestPath, "{}", rbTestCookies(false), nil)
	want = `{"jobUid":"syncjob-7","head":"head-fresh","accepted":2,` +
		`"coverage":{"complete":false,"sourceItems":0,"destItems":0}}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("first-baseline body =\n%s\nwant\n%s", got, want)
	}
}

// TestSyncRebaselineBodyDiscipline 钉无字段命令体纪律:空 body 422
// (DecodeStrict,setup.go completeRequest 先例)、unknown field 422、
// 超预算 413——解码拒绝一律不触面。
func TestSyncRebaselineBodyDiscipline(t *testing.T) {
	f := newRebaselineFixture(t)

	rec := f.do(t, http.MethodPost, rbTestPath, "", rbTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("empty body status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodPost, rbTestPath, `{"jobUid":"evil"}`, rbTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}

	big := `{}` + strings.Repeat("a", MaxSyncRebaselineBodyBytes)
	rec = f.do(t, http.MethodPost, rbTestPath, big, rbTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize body status = %d, want 413", rec.Code)
	}
	if env := rbTestEnvelope(t, rec); env.Details["limitBytes"] != "512" {
		t.Fatalf("oversize envelope = %v, want the 512-byte shape budget", env)
	}

	if f.surface.calls != 0 {
		t.Fatal("decode-refused rebaseline must not reach the surface")
	}
}

// TestSyncRebaselineTypedRefusalPassthrough 钉域 typed 拒绝逐字透传
// (端点失联/漂移族在域 fail closed,本面零复制)。
func TestSyncRebaselineTypedRefusalPassthrough(t *testing.T) {
	f := newRebaselineFixture(t)
	f.surface.err = errs.E(errs.CodeVersionConflict,
		"rb-test: endpoint facts drifted before the re-admission", "jobUid", rbTestJobUID)

	rec := f.do(t, http.MethodPost, rbTestPath, "{}", rbTestCookies(false), nil)
	if rec.Code != errs.CodeVersionConflict.HTTPStatus() {
		t.Fatalf("typed refusal status = %d, want %d", rec.Code, errs.CodeVersionConflict.HTTPStatus())
	}
	env := rbTestEnvelope(t, rec)
	if env.Code != errs.CodeVersionConflict || env.Message != "rb-test: endpoint facts drifted before the re-admission" ||
		env.Details["jobUid"] != rbTestJobUID {
		t.Fatalf("typed refusal envelope = %v", env)
	}
}

// TestSyncRebaselineRoutePresence 钉路由存在性:注入面缺席 = 路由诚实
// 404(没有实现的面不冒充 503);注册后未注册方法 405。
func TestSyncRebaselineRoutePresence(t *testing.T) {
	bare, err := NewSyncService(SyncDeps{
		Surface:       &fakeSyncSurface{},
		Sessions:      fakeRebaselineSessions{},
		TaskAuthorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatalf("bare sync service: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, rbTestPath, strings.NewReader("{}"))
	rec := httptest.NewRecorder()
	bare.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unwired rebaseline status = %d, want 404 (honest absence)", rec.Code)
	}

	f := newRebaselineFixture(t)
	rec = f.do(t, http.MethodGet, rbTestPath, "", rbTestCookies(false), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET rebaseline status = %d, want 405", rec.Code)
	}
}

// TestSyncRebaselineBehindCSRF 钉 CSRF 双提交半环:POST 无回显 → 403 门
// 答案逐字、域面零接触;回显一致 → 200。
func TestSyncRebaselineBehindCSRF(t *testing.T) {
	f := newRebaselineFixture(t)
	h := CSRFMiddleware(f.svc.Handler())

	do := func(headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, rbTestPath, strings.NewReader("{}"))
		for _, c := range rbTestCookies(true) {
			req.AddCookie(c)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	rec := do(nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("csrf-less POST status = %d, want 403", rec.Code)
	}
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Code != errs.CodePermissionDenied || env.Error.Message != "api: CSRF validation failed" {
		t.Fatalf("csrf refusal envelope = %v", env.Error)
	}
	if f.surface.calls != 0 {
		t.Fatal("CSRF-refused rebaseline must not reach the surface")
	}

	rec = do(map[string]string{CSRFHeaderName: rbTestCSRF})
	if rec.Code != http.StatusOK {
		t.Fatalf("csrf echo POST status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.calls != 1 {
		t.Fatalf("rebaseline calls = %d, want 1", f.surface.calls)
	}
}
