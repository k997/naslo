package api

// sync_test.go — 同步面钉测(naslo-4lo):会话门 401 信封逐字、冲突视图
// 信封逐字(canonical JSON 全文钉死、空集是 [])、决议幂等键绑定(缺席
// 428、预算 422、同 key 同体重放已录结局、同 key 异体 IDEMPOTENCY_KEY_
// REUSED——旧仓 TestResolveIdempotencyBindsBody 的 api 层对应物,fake
// 账本逐字实现 operation.Store.Create 的判定语义)、typed 拒绝逐字透传、
// 任务创建 201 信封与域准入拒绝透传、请求体预算 413、CSRF 门(POST 骑
// middleware)、路由 405。naslo-0t4.5.2 增补任务列表读面钉测(会话门、
// 信封逐字、分页锚转发与推导、参数形状 422、typed 透传)。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (notify_test.go 同姿势)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	syncTestSession = "sync-test-session"
	syncTestCSRF    = "sync-test-csrf-token"
)

// fakeSyncSessions 只认 syncTestSession。
type fakeSyncSessions struct{}

func (fakeSyncSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == syncTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "sync-test: invalid session")
}

// syncTestLedgerEntry 是 fake 账本的一行:请求 hash + 已录结局
// (operation.Store.Create 的行形状:同 key 同 hash → 重放,异 hash →
// IDEMPOTENCY_KEY_REUSED)。
type syncTestLedgerEntry struct {
	requestHash string
	result      SyncResolveResult
}

// fakeSyncSurface 以 operation.Store.Create 的判定语义实现 SyncSurface:
// 幂等账本在 (principal 无关的最小形状下) 按 key 记已录结局。
type fakeSyncSurface struct {
	mu        sync.Mutex
	conflicts []SyncConflictView
	listErr   error

	ledger        map[string]syncTestLedgerEntry
	resolveCalls  int
	lastKey       string
	lastJobUID    string
	lastPrincipal string
	lastInput     SyncResolveInput
	resolveErr    error

	createCalls     int
	createPrincipal string
	lastSpec        SyncJobSpec
	createErr       error

	// 镜像面腿(naslo-dpt.6):preview/authorize 的 canned 结果、typed
	// 拒绝注入与触达计数。
	preview                SyncPreview
	previewErr             error
	previewCalls           int
	lastPreviewJobUID      string
	authorizeReplay        bool
	authorizeErr           error
	authorizeCalls         int
	lastAuthorizeJobUID    string
	lastAuthorizePrincipal string

	// 列表腿(naslo-0t4.5.2):jobs 是预置页;listJobsErr 是 typed 拒绝
	// 注入面;listCalls 数域面触达(形状 422 不得触面);lastListQuery 钉
	// 解析后的转发形状;readPrincipal 系列钉主体逐字转发(naslo-awqh)。
	jobs             []SyncJobSummary
	listHasMore      bool
	listJobsErr      error
	listCalls        int
	lastListQuery    SyncJobListQuery
	readPrincipal    string
	conflictsCalls   int
	previewPrincipal string

	// 任务手动控制腿(naslo-y6b1):run/pause/resume/runs 的 canned 结果、
	// typed 拒绝注入与触达计数。
	runAccepted   SyncRunAccepted
	runErr        error
	runCalls      int
	lastRunKey    string
	lastRunJobUID string

	pauseSummary    SyncJobSummary
	pauseErr        error
	pauseCalls      int
	resumeCalls     int
	lastPauseJobUID string

	runs            []SyncRunView
	runsErr         error
	runsCalls       int
	lastRunsLimit   int
	lastRunsJobUID  string
	runsPrincipal   string
	getRun          SyncRunView
	getRunErr       error
	getRunCalls     int
	lastRunUID      string
	getRunPrincipal string
}

func (f *fakeSyncSurface) RunJob(_ context.Context, _, jobUID, key string) (SyncRunAccepted, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runCalls++
	f.lastRunJobUID, f.lastRunKey = jobUID, key
	if f.runErr != nil {
		return SyncRunAccepted{}, f.runErr
	}
	return f.runAccepted, nil
}

func (f *fakeSyncSurface) PauseJob(_ context.Context, _, jobUID string) (SyncJobSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pauseCalls++
	f.lastPauseJobUID = jobUID
	if f.pauseErr != nil {
		return SyncJobSummary{}, f.pauseErr
	}
	out := f.pauseSummary
	out.Paused = true
	return out, nil
}

func (f *fakeSyncSurface) ResumeJob(_ context.Context, _, jobUID string) (SyncJobSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resumeCalls++
	f.lastPauseJobUID = jobUID
	if f.pauseErr != nil {
		return SyncJobSummary{}, f.pauseErr
	}
	out := f.pauseSummary
	out.Paused = false
	return out, nil
}

func (f *fakeSyncSurface) ListRuns(_ context.Context, principal, jobUID string, limit int) ([]SyncRunView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runsCalls++
	f.lastRunsLimit = limit
	f.lastRunsJobUID = jobUID
	f.runsPrincipal = principal
	if f.runsErr != nil {
		return nil, f.runsErr
	}
	return f.runs, nil
}

func (f *fakeSyncSurface) GetRun(_ context.Context, principal, runUID string) (SyncRunView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getRunCalls++
	f.lastRunUID = runUID
	f.getRunPrincipal = principal
	if f.getRunErr != nil {
		return SyncRunView{}, f.getRunErr
	}
	return f.getRun, nil
}

func (f *fakeSyncSurface) ListJobs(_ context.Context, principal string, q SyncJobListQuery) ([]SyncJobSummary, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	f.lastListQuery = q
	f.readPrincipal = principal
	if f.listJobsErr != nil {
		return nil, false, f.listJobsErr
	}
	return f.jobs, f.listHasMore, nil
}

func (f *fakeSyncSurface) ListConflicts(_ context.Context, principal, jobUID string) ([]SyncConflictView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.conflictsCalls++
	f.readPrincipal = principal
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.conflicts, nil
}

func (f *fakeSyncSurface) ResolveConflicts(_ context.Context, principal, jobUID, key string, in SyncResolveInput) (SyncResolveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastKey, f.lastJobUID, f.lastInput, f.lastPrincipal = key, jobUID, in, principal
	hash := syncTestRequestHash(in)
	if e, ok := f.ledger[key]; ok {
		if e.requestHash != hash {
			return SyncResolveResult{}, errs.E(errs.CodeIdempotencyKeyReused,
				"sync-test: idempotency key was already used for a different resolve request")
		}
		return e.result, nil // 重放:已录结局,不再执行
	}
	f.resolveCalls++
	if f.resolveErr != nil {
		return SyncResolveResult{}, f.resolveErr
	}
	res := SyncResolveResult{JobUID: jobUID, Applied: []SyncResolvedConflict{{
		ConflictUID: in.Selections[0].ConflictUID,
		PathKey:     "docs/a.txt",
		Decision:    in.Selections[0].Decision,
		Outcome:     "RESOLVED",
	}}}
	if f.ledger == nil {
		f.ledger = map[string]syncTestLedgerEntry{}
	}
	f.ledger[key] = syncTestLedgerEntry{requestHash: hash, result: res}
	return res, nil
}

func (f *fakeSyncSurface) CreateJob(_ context.Context, principal string, in SyncJobSpec) (SyncJobView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createCalls++
	f.lastSpec, f.createPrincipal = in, principal
	if f.createErr != nil {
		return SyncJobView{}, f.createErr
	}
	return SyncJobView{
		UID:            "syncjob-9",
		Source:         in.Source,
		Destination:    in.Destination,
		Direction:      in.Direction,
		Mode:           in.Mode,
		ConflictPolicy: in.ConflictPolicy,
		DeletePolicy:   in.DeletePolicy,
		FilterRevision: in.FilterRevision,
	}, nil
}

// 镜像面(naslo-dpt.6)的最小 fake 腿:previewErr/authorizeErr 是 typed
// 拒绝注入面;previewCalls/authorizeCalls 数域面触达;lastPreviewJobUID/
// lastAuthorizeJobUID 钉路径段转发。
func (f *fakeSyncSurface) PreviewSync(_ context.Context, principal, jobUID string) (SyncPreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.previewCalls++
	f.lastPreviewJobUID = jobUID
	f.previewPrincipal = principal
	if f.previewErr != nil {
		return SyncPreview{}, f.previewErr
	}
	return f.preview, nil
}

func (f *fakeSyncSurface) AuthorizeDeletion(_ context.Context, principal, jobUID string) (SyncAuthorizeDeletionResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.authorizeCalls++
	f.lastAuthorizeJobUID, f.lastAuthorizePrincipal = jobUID, principal
	if f.authorizeErr != nil {
		return SyncAuthorizeDeletionResult{}, f.authorizeErr
	}
	return SyncAuthorizeDeletionResult{JobUID: jobUID,
		AuthorizedAt:      "2026-10-06T08:00:00.000000000Z",
		AlreadyAuthorized: f.authorizeReplay}, nil
}

// syncTestRequestHash 是 fake 账本的请求签名:Plan 的 canonical JSON 的
// sha256(operation.requestHashOf 的同构最小形状——语义同请求 hash 同,
// 与键序无关)。
func syncTestRequestHash(in SyncResolveInput) string {
	b, err := jsonx.CanonicalJSON(in)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type syncFixture struct {
	svc     *SyncService
	surface *fakeSyncSurface
}

func newSyncFixture(t *testing.T) *syncFixture {
	t.Helper()
	f := &syncFixture{surface: &fakeSyncSurface{}}
	svc, err := NewSyncService(SyncDeps{
		Surface:       f.surface,
		Sessions:      fakeSyncSessions{},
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

// syncDo 是本文件的请求助手:带 cookies 与手工头。
func (f *syncFixture) syncDo(t *testing.T, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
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

func syncTestCookies(csrf bool) []*http.Cookie {
	c := []*http.Cookie{{Name: SessionCookieName, Value: syncTestSession}}
	if csrf {
		c = append(c, &http.Cookie{Name: CSRFCookieName, Value: syncTestCSRF})
	}
	return c
}

func syncTestEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

const (
	syncTestJobUID  = "syncjob-1"
	syncTestBodyOne = `{"selections":[{"conflictUid":"cfl-1","decision":"KEEP_REMOTE",` +
		`"sourceVersion":"src-v1","destinationVersion":"dst-v1","destinationDigest":"dst-d1"}]}`
	// syncTestBodyTwo 与 One 同 key 异体(决定词不同):REUSED 的异请求腿。
	syncTestBodyTwo = `{"selections":[{"conflictUid":"cfl-1","decision":"MANUAL",` +
		`"sourceVersion":"src-v1","destinationVersion":"dst-v1"}]}`
)

// TestSyncRequiresSession 钉会话门:无 cookie → 401 信封逐字;无效
// 会话 → 解析器的 typed 401 逐字透传。
func TestSyncRequiresSession(t *testing.T) {
	f := newSyncFixture(t)

	for _, tc := range []struct {
		name string
		do   func() *httptest.ResponseRecorder
	}{
		{"list conflicts", func() *httptest.ResponseRecorder {
			return f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs/"+syncTestJobUID+"/conflicts", "", nil, nil)
		}},
		{"resolve", func() *httptest.ResponseRecorder {
			return f.syncDo(t, http.MethodPost, "/api/v1/sync/jobs/"+syncTestJobUID+"/conflicts/resolve",
				syncTestBodyOne, nil, map[string]string{HeaderIdempotencyKey: "k-1"})
		}},
		{"create job", func() *httptest.ResponseRecorder {
			return f.syncDo(t, http.MethodPost, "/api/v1/sync/jobs", `{"source":{"storageUid":"st-1"}}`, nil, nil)
		}},
		{"list jobs", func() *httptest.ResponseRecorder {
			return f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs", "", nil, nil)
		}},
		{"mirror preview", func() *httptest.ResponseRecorder {
			return f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs/"+syncTestJobUID+"/preview", "", nil, nil)
		}},
		{"authorize deletion", func() *httptest.ResponseRecorder {
			return f.syncDo(t, http.MethodPost, "/api/v1/sync/jobs/"+syncTestJobUID+"/authorize-deletion", "", nil, nil)
		}},
	} {
		rec := tc.do()
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: no-session status = %d, want 401 (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		env := syncTestEnvelope(t, rec)
		if env.Code != errs.CodeUnauthorized || env.Message != "sync: session required" {
			t.Fatalf("%s: envelope = %v/%v, want UNAUTHORIZED verbatim", tc.name, env.Code, env.Message)
		}
	}

	// 无效会话:typed 拒绝逐字透传。
	rec := f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs/"+syncTestJobUID+"/conflicts", "",
		[]*http.Cookie{{Name: SessionCookieName, Value: "bogus"}}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid session status = %d, want 401", rec.Code)
	}
	if env := syncTestEnvelope(t, rec); env.Message != "sync-test: invalid session" {
		t.Fatalf("invalid session message = %q, want verbatim passthrough", env.Message)
	}
}

// TestSyncListConflictsEnvelopeVerbatim 钉冲突视图信封逐字:canonical
// JSON 全文(字段序、map 键序、缺席字段省略)、空集是 [] 不是 null、
// typed 拒绝逐字透传。
func TestSyncListConflictsEnvelopeVerbatim(t *testing.T) {
	f := newSyncFixture(t)
	f.surface.conflicts = []SyncConflictView{{
		UID: "cfl-1", RunUID: "run-1", PathKey: "docs/a.txt", State: "OPEN",
		Reason: "DESTINATION_CHANGED_INDEPENDENTLY", Policy: "FAIL",
		Source:    map[string]string{"version": "src-v1", "digest": "src-d1"},
		Dest:      map[string]string{"version": "dst-v1", "digest": "dst-d1"},
		Detail:    map[string]string{"reason": "both changed"},
		CreatedAt: "2026-10-05T08:00:00.000000000Z",
	}}
	rec := f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs/"+syncTestJobUID+"/conflicts", "", syncTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	// canonical JSON 逐字:map 键序(digest<version)、detail 保留、
	// jobUid 回显路径段。
	want := `{"jobUid":"syncjob-1","conflicts":[{"uid":"cfl-1","runUid":"run-1",` +
		`"pathKey":"docs/a.txt","state":"OPEN","reason":"DESTINATION_CHANGED_INDEPENDENTLY",` +
		`"policy":"FAIL","source":{"digest":"src-d1","version":"src-v1"},` +
		`"dest":{"digest":"dst-d1","version":"dst-v1"},"detail":{"reason":"both changed"},` +
		`"createdAt":"2026-10-05T08:00:00.000000000Z"}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("list body =\n%s\nwant\n%s", got, want)
	}

	// 主体逐字转发(naslo-awqh:读面携带主体,装配面据此过滤)。
	if f.surface.readPrincipal != "usr-admin" || f.surface.conflictsCalls == 0 {
		t.Fatalf("conflicts principal = %q calls = %d, want usr-admin forwarded", f.surface.readPrincipal, f.surface.conflictsCalls)
	}

	// 空集:conflicts 是 [],不是 null。
	f.surface.conflicts = nil
	rec = f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs/"+syncTestJobUID+"/conflicts", "", syncTestCookies(false), nil)
	if got := rec.Body.String(); got != `{"jobUid":"syncjob-1","conflicts":[]}` {
		t.Fatalf("empty list body = %s", got)
	}

	// typed 拒绝逐字透传。
	f.surface.listErr = errs.E(errs.CodeNotFound, "sync-test: job vanished", "jobUid", syncTestJobUID)
	rec = f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs/"+syncTestJobUID+"/conflicts", "", syncTestCookies(false), nil)
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("typed refusal status = %d, want %d", rec.Code, errs.CodeNotFound.HTTPStatus())
	}
	if env := syncTestEnvelope(t, rec); env.Message != "sync-test: job vanished" || env.Details["jobUid"] != syncTestJobUID {
		t.Fatalf("typed refusal envelope = %v", env)
	}
}

// TestSyncResolveIdempotencyBinding 钉幂等键绑定(旧仓
// TestResolveIdempotencyBindsBody 的 api 层对应物):
//   - 缺席 → 428 PRECONDITION_REQUIRED 信封逐字,域面零接触;
//   - 超预算键 → 422;
//   - 同 key 同体 → 重放已录结局:两次 200 逐字节相同,账本后只执行一次;
//   - 同 key 异体 → 409 IDEMPOTENCY_KEY_REUSED 信封逐字,不执行;
//   - 异 key 同体 → 新执行;
//   - 域 typed 拒绝(双侧漂移)逐字透传。
func TestSyncResolveIdempotencyBinding(t *testing.T) {
	f := newSyncFixture(t)
	path := "/api/v1/sync/jobs/" + syncTestJobUID + "/conflicts/resolve"
	do := func(body, key string) *httptest.ResponseRecorder {
		return f.syncDo(t, http.MethodPost, path, body, syncTestCookies(false),
			map[string]string{HeaderIdempotencyKey: key, "Content-Type": "application/json"})
	}

	// 缺席键:428,面零接触。
	rec := f.syncDo(t, http.MethodPost, path, syncTestBodyOne, syncTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing key status = %d, want %d (body %s)", rec.Code, errs.CodePreconditionRequired.HTTPStatus(), rec.Body.String())
	}
	env := syncTestEnvelope(t, rec)
	if env.Code != errs.CodePreconditionRequired ||
		env.Message != "sync: resolve requires an Idempotency-Key header" ||
		env.Details["field"] != HeaderIdempotencyKey {
		t.Fatalf("missing key envelope = %v", env)
	}
	if f.surface.resolveCalls != 0 {
		t.Fatalf("missing key must not reach the surface, calls = %d", f.surface.resolveCalls)
	}

	// 超预算键:422。
	rec = do(syncTestBodyOne, strings.Repeat("k", 201))
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("oversized key status = %d, want 422", rec.Code)
	}
	if env := syncTestEnvelope(t, rec); env.Message != "sync: Idempotency-Key must be at most 200 bytes" {
		t.Fatalf("oversized key envelope = %v", env)
	}

	// 首次提交:200 信封逐字。
	rec = do(syncTestBodyOne, "k-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("first resolve status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	first := rec.Body.String()
	want := `{"jobUid":"syncjob-1","applied":[{"conflictUid":"cfl-1","pathKey":"docs/a.txt",` +
		`"decision":"KEEP_REMOTE","outcome":"RESOLVED"}]}`
	if first != want {
		t.Fatalf("first resolve body =\n%s\nwant\n%s", first, want)
	}
	if f.surface.lastKey != "k-1" || f.surface.lastJobUID != syncTestJobUID || f.surface.lastPrincipal != "usr-admin" {
		t.Fatalf("forwarded principal/key/job = %q/%q/%q", f.surface.lastPrincipal, f.surface.lastKey, f.surface.lastJobUID)
	}

	// 同 key 同体:重放已录结局——逐字节相同,不再执行。
	rec = do(syncTestBodyOne, "k-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("replay status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != first {
		t.Fatalf("replay body =\n%s\nwant the recorded outcome\n%s", got, first)
	}
	if f.surface.resolveCalls != 1 {
		t.Fatalf("replay must not re-execute, calls = %d", f.surface.resolveCalls)
	}

	// 同 key 异体:409 IDEMPOTENCY_KEY_REUSED 信封逐字,不执行。
	rec = do(syncTestBodyTwo, "k-1")
	if rec.Code != errs.CodeIdempotencyKeyReused.HTTPStatus() {
		t.Fatalf("reused key status = %d, want %d (body %s)", rec.Code, errs.CodeIdempotencyKeyReused.HTTPStatus(), rec.Body.String())
	}
	env = syncTestEnvelope(t, rec)
	if env.Code != errs.CodeIdempotencyKeyReused ||
		env.Message != "sync-test: idempotency key was already used for a different resolve request" {
		t.Fatalf("reused key envelope = %v", env)
	}
	if f.surface.resolveCalls != 1 {
		t.Fatalf("reused key must not execute, calls = %d", f.surface.resolveCalls)
	}

	// 异 key 同体:新执行。
	rec = do(syncTestBodyOne, "k-2")
	if rec.Code != http.StatusOK {
		t.Fatalf("new key status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.resolveCalls != 2 {
		t.Fatalf("new key must execute, calls = %d", f.surface.resolveCalls)
	}

	// 域 typed 拒绝(双侧漂移,RESOURCE_VERSION_CONFLICT 族)逐字透传。
	f.surface.resolveErr = errs.E(errs.CodeVersionConflict,
		"sync-test: endpoint facts drifted since the conflicts were presented",
		"conflictUid", "cfl-1")
	rec = do(syncTestBodyOne, "k-3")
	if rec.Code != errs.CodeVersionConflict.HTTPStatus() {
		t.Fatalf("typed drift status = %d, want %d", rec.Code, errs.CodeVersionConflict.HTTPStatus())
	}
	env = syncTestEnvelope(t, rec)
	if env.Code != errs.CodeVersionConflict || env.Details["conflictUid"] != "cfl-1" {
		t.Fatalf("typed drift envelope = %v", env)
	}
}

// TestSyncResolveBodyBudget 钉 Plan 预算:超 64 KiB 的体 413,域面零接触。
func TestSyncResolveBodyBudget(t *testing.T) {
	f := newSyncFixture(t)
	path := "/api/v1/sync/jobs/" + syncTestJobUID + "/conflicts/resolve"
	big := `{"selections":[]}` + strings.Repeat("a", MaxSyncResolveBodyBytes)
	rec := f.syncDo(t, http.MethodPost, path, big, syncTestCookies(false),
		map[string]string{HeaderIdempotencyKey: "k-1", "Content-Type": "application/json"})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize plan status = %d, want 413", rec.Code)
	}
	env := syncTestEnvelope(t, rec)
	if env.Code != errs.CodePayloadTooLarge || env.Details["limitBytes"] != "65536" {
		t.Fatalf("oversize plan envelope = %v", env)
	}
	if f.surface.resolveCalls != 0 {
		t.Fatal("oversize plan must not reach the surface")
	}
}

// TestSyncResolveBehindCSRF 钉 CSRF 双提交半环:POST resolve 骑
// CSRFMiddleware——有会话无回显 → 403 门答案逐字、域面零接触;回显
// 一致 → 200;GET 是安全方法,带会话不要求回显。
func TestSyncResolveBehindCSRF(t *testing.T) {
	f := newSyncFixture(t)
	h := CSRFMiddleware(f.svc.Handler())

	do := func(method, path string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(syncTestBodyOne))
		for _, c := range cookies {
			req.AddCookie(c)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	path := "/api/v1/sync/jobs/" + syncTestJobUID + "/conflicts/resolve"
	rec := do(http.MethodPost, path, syncTestCookies(true), map[string]string{HeaderIdempotencyKey: "k-1"})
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
	if f.surface.resolveCalls != 0 {
		t.Fatal("CSRF-refused resolve must not reach the surface")
	}

	rec = do(http.MethodPost, path, syncTestCookies(true),
		map[string]string{HeaderIdempotencyKey: "k-1", CSRFHeaderName: syncTestCSRF})
	if rec.Code != http.StatusOK {
		t.Fatalf("csrf echo POST status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.resolveCalls != 1 {
		t.Fatalf("resolveCalls = %d, want 1", f.surface.resolveCalls)
	}

	rec = do(http.MethodGet, "/api/v1/sync/jobs/"+syncTestJobUID+"/conflicts", syncTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET without csrf echo status = %d, want 200", rec.Code)
	}
}

// TestSyncCreateJob 钉任务创建:201 信封逐字、spec 逐字转发、域 MVP
// 准入拒绝(UNSUPPORTED)逐字透传、预算 413、严格解码(unknown field
// 422)。
func TestSyncCreateJob(t *testing.T) {
	f := newSyncFixture(t)
	path := "/api/v1/sync/jobs"
	body := `{"source":{"storageUid":"st-1"},` +
		`"destination":{"storageUid":"st-2","scope":"docs"},` +
		`"direction":"ONE_WAY","conflictPolicy":"FAIL","deletePolicy":"KEEP_REMOTE",` +
		`"filterRevision":1}`

	rec := f.syncDo(t, http.MethodPost, path, body, syncTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"uid":"syncjob-9","source":{"storageUid":"st-1"},` +
		`"destination":{"storageUid":"st-2","scope":"docs"},` +
		`"direction":"ONE_WAY","conflictPolicy":"FAIL","deletePolicy":"KEEP_REMOTE",` +
		`"filterRevision":1}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("create body =\n%s\nwant\n%s", got, want)
	}
	if f.surface.lastSpec.Direction != "ONE_WAY" || f.surface.lastSpec.FilterRevision != 1 ||
		f.surface.lastSpec.Source.StorageUID != "st-1" || f.surface.lastSpec.Destination.Scope != "docs" {
		t.Fatalf("spec forwarded = %+v", f.surface.lastSpec)
	}
	if f.surface.createPrincipal != "usr-admin" {
		t.Fatalf("create actor = %q, want authenticated principal usr-admin", f.surface.createPrincipal)
	}

	// 域 MVP 准入拒绝逐字透传(UNSUPPORTED → 422)。
	f.surface.createErr = errs.E(errs.CodeUnsupported,
		"sync profile is not admitted in nas-local-one-way-v1: direction TWO_WAY is not admitted in nas-local-one-way-v1")
	rec = f.syncDo(t, http.MethodPost, path, body, syncTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeUnsupported.HTTPStatus() {
		t.Fatalf("mvp refusal status = %d, want %d", rec.Code, errs.CodeUnsupported.HTTPStatus())
	}
	if env := syncTestEnvelope(t, rec); env.Code != errs.CodeUnsupported ||
		env.Message != "sync profile is not admitted in nas-local-one-way-v1: direction TWO_WAY is not admitted in nas-local-one-way-v1" {
		t.Fatalf("mvp refusal envelope = %v", env)
	}

	// 预算 413。
	big := `{"source":{"storageUid":"st-1"}}` + strings.Repeat("a", MaxSyncJobBodyBytes)
	rec = f.syncDo(t, http.MethodPost, path, big, syncTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize spec status = %d, want 413", rec.Code)
	}

	// 严格解码:unknown field(uid 不由调用方提供)422。
	rec = f.syncDo(t, http.MethodPost, path,
		`{"uid":"syncjob-evil","source":{"storageUid":"st-1"},"destination":{"storageUid":"st-2"},`+
			`"direction":"ONE_WAY","conflictPolicy":"FAIL","deletePolicy":"KEEP_REMOTE","filterRevision":1}`,
		syncTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	// 1 次成功受理 + 1 次到达域面被准入拒绝;严格解码 422 不得再触面。
	if f.surface.createCalls != 2 {
		t.Fatalf("decode-refused create must not reach the surface, calls = %d", f.surface.createCalls)
	}
}

// TestSyncRoutesRejectWrongMethod 钉方法分派:未注册方法由 mux 答 405
// (路由先于一切业务语义)。
// TestSyncListJobsEnvelopeVerbatim 钉任务列表信封逐字(naslo-0t4.5.2;
// naslo-dpt.6 增补 mode/deleteAuthorized/deleteAuthorizedAt 投影钉):
// canonical JSON 全文(字段序、缺席字段省略——手动任务无 dailyAtUtc、
// 从未消费无 lastScheduledSlot、无在途 run 无 activeRunState、legacy
// 作业无 mode/deleteAuthorizedAt;deleteAuthorized 恒在场,false=未授权)、
// 空页是 [] 不是 null、域 typed 拒绝逐字透传。
func TestSyncListJobsEnvelopeVerbatim(t *testing.T) {
	f := newSyncFixture(t)
	f.surface.jobs = []SyncJobSummary{{
		UID:            "syncjob-2",
		Source:         SyncEndpointRef{StorageUID: "st-1"},
		Destination:    SyncEndpointRef{StorageUID: "st-2", Scope: "docs"},
		Direction:      "ONE_WAY",
		ConflictPolicy: "FAIL",
		DeletePolicy:   "KEEP_REMOTE",
		FilterRevision: 1,
		DailyAtUTC:     "03:30",
		// LastScheduledSlot/ActiveRunState 缺席 = 事实缺席(uty.6)。
		OpenConflicts: 2,
		CreatedAt:     "2026-10-05T08:00:00.000000000Z",
		UpdatedAt:     "2026-10-05T08:00:00.000000000Z",
	}}
	rec := f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs", "", syncTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"jobs":[{"uid":"syncjob-2","source":{"storageUid":"st-1"},` +
		`"destination":{"storageUid":"st-2","scope":"docs"},"direction":"ONE_WAY",` +
		`"conflictPolicy":"FAIL","deletePolicy":"KEEP_REMOTE","filterRevision":1,` +
		`"dailyAtUtc":"03:30","deleteAuthorized":false,"openConflicts":2,"paused":false,` +
		`"createdAt":"2026-10-05T08:00:00.000000000Z",` +
		`"updatedAt":"2026-10-05T08:00:00.000000000Z"}],"complete":true}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("list body =\n%s\nwant\n%s", got, want)
	}

	// 镜像行钉(naslo-dpt.6):mode 在场;已授权作业带授权戳定宽原值。
	f.surface.jobs = []SyncJobSummary{{
		UID:                "syncjob-3",
		Source:             SyncEndpointRef{StorageUID: "st-1"},
		Destination:        SyncEndpointRef{StorageUID: "st-2", Scope: "mirror"},
		Direction:          "ONE_WAY",
		Mode:               "MIRROR_MIRROR",
		DeletePolicy:       "MIRROR",
		FilterRevision:     1,
		DeleteAuthorized:   true,
		DeleteAuthorizedAt: "2026-10-06T08:00:00.000000000Z",
		CreatedAt:          "2026-10-06T07:00:00.000000000Z",
		UpdatedAt:          "2026-10-06T08:00:00.000000000Z",
	}}
	rec = f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs", "", syncTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("mirror row status = %d", rec.Code)
	}
	wantMirror := `{"jobs":[{"uid":"syncjob-3","source":{"storageUid":"st-1"},` +
		`"destination":{"storageUid":"st-2","scope":"mirror"},"direction":"ONE_WAY",` +
		`"mode":"MIRROR_MIRROR","conflictPolicy":"","deletePolicy":"MIRROR",` +
		`"filterRevision":1,"deleteAuthorized":true,` +
		`"deleteAuthorizedAt":"2026-10-06T08:00:00.000000000Z",` +
		`"openConflicts":0,"paused":false,"createdAt":"2026-10-06T07:00:00.000000000Z",` +
		`"updatedAt":"2026-10-06T08:00:00.000000000Z"}],"complete":true}`
	if got := rec.Body.String(); got != wantMirror {
		t.Fatalf("mirror row body =\n%s\nwant\n%s", got, wantMirror)
	}

	// 空页:jobs 是 [],不是 null;complete 钉穷尽。
	f.surface.jobs = nil
	rec = f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs", "", syncTestCookies(false), nil)
	if got := rec.Body.String(); got != `{"jobs":[],"complete":true}` {
		t.Fatalf("empty list body = %s", got)
	}

	// 域 typed 拒绝逐字透传(页大小越界,校验单点在域)。
	f.surface.listJobsErr = errs.E(errs.CodeSchemaInvalid,
		"sync: limit must be between 1 and 500", "field", "limit", "max", "500")
	rec = f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs?limit=501", "", syncTestCookies(false), nil)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("typed refusal status = %d, want %d", rec.Code, errs.CodeSchemaInvalid.HTTPStatus())
	}
	if env := syncTestEnvelope(t, rec); env.Code != errs.CodeSchemaInvalid ||
		env.Message != "sync: limit must be between 1 and 500" {
		t.Fatalf("typed refusal envelope = %v", env)
	}
}

// TestSyncListJobsPagination 钉分页形状:limit 整数化,cursor 拆回
// (createdAt, uid) 锚转发;hasMore=true 时 nextCursor = 本页最后一行的
// "<createdAt>|<uid>" 且 complete=false;穷尽页 complete=true 不带
// nextCursor。
func TestSyncListJobsPagination(t *testing.T) {
	f := newSyncFixture(t)
	f.surface.listHasMore = true
	f.surface.jobs = []SyncJobSummary{
		{UID: "syncjob-1", CreatedAt: "2026-10-05T10:00:00.000000000Z", UpdatedAt: "2026-10-05T10:00:00.000000000Z"},
		{UID: "syncjob-0", CreatedAt: "2026-10-05T09:00:00.000000000Z", UpdatedAt: "2026-10-05T09:00:00.000000000Z"},
	}
	rec := f.syncDo(t, http.MethodGet,
		"/api/v1/sync/jobs?limit=2&cursor=2026-10-05T12%3A00%3A00.000000000Z%7Csyncjob-zz9",
		"", syncTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("page status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	// 转发验证:limit 整数化,cursor 拆回 (createdAt, uid) 锚。
	q := f.surface.lastListQuery
	if q.Limit != 2 || q.AfterCreatedAt != "2026-10-05T12:00:00.000000000Z" || q.AfterUID != "syncjob-zz9" {
		t.Fatalf("forwarded query = %+v", q)
	}
	// hasMore=true:nextCursor = 本页最后一行的锚,complete=false。
	want := `{"jobs":[{"uid":"syncjob-1","source":{"storageUid":""},` +
		`"destination":{"storageUid":""},"direction":"","conflictPolicy":"",` +
		`"deletePolicy":"","filterRevision":0,"deleteAuthorized":false,` +
		`"openConflicts":0,"paused":false,` +
		`"createdAt":"2026-10-05T10:00:00.000000000Z",` +
		`"updatedAt":"2026-10-05T10:00:00.000000000Z"},` +
		`{"uid":"syncjob-0","source":{"storageUid":""},` +
		`"destination":{"storageUid":""},"direction":"","conflictPolicy":"",` +
		`"deletePolicy":"","filterRevision":0,"deleteAuthorized":false,` +
		`"openConflicts":0,"paused":false,` +
		`"createdAt":"2026-10-05T09:00:00.000000000Z",` +
		`"updatedAt":"2026-10-05T09:00:00.000000000Z"}],` +
		`"nextCursor":"2026-10-05T09:00:00.000000000Z|syncjob-0","complete":false}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("page body =\n%s\nwant\n%s", got, want)
	}

	// 穷尽页:complete=true 不带 nextCursor。
	f.surface.listHasMore = false
	rec = f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs", "", syncTestCookies(false), nil)
	if env := rec.Body.String(); strings.Contains(env, "nextCursor") {
		t.Fatalf("complete page must not carry a cursor: %s", env)
	}
	if !strings.Contains(rec.Body.String(), `"complete":true`) {
		t.Fatalf("exhausted page must pin complete: %s", rec.Body.String())
	}
}

// TestSyncListJobsParamValidation 钉参数形状 422(域面零接触):非整数
// limit、坏 cursor(无分隔/半边空/多分隔/时间非 canonical)。
func TestSyncListJobsParamValidation(t *testing.T) {
	f := newSyncFixture(t)
	for _, tc := range []struct {
		name, rawquery string
	}{
		{"limit not an integer", "limit=abc"},
		{"cursor without separator", "cursor=zz"},
		{"cursor empty uid half", "cursor=2026-10-05T12%3A00%3A00.000000000Z%7C"},
		{"cursor empty time half", "cursor=%7Csyncjob-1"},
		{"cursor extra separator", "cursor=2026-10-05T12%3A00%3A00.000000000Z%7Csyncjob-1%7Cx"},
		{"cursor not canonical time", "cursor=not-a-time%7Csyncjob-1"},
	} {
		rec := f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs?"+tc.rawquery, "", syncTestCookies(false), nil)
		if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
			t.Fatalf("%s: status = %d, want 422 (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		if env := syncTestEnvelope(t, rec); env.Details["field"] != "cursor" && env.Details["field"] != "limit" {
			t.Fatalf("%s: envelope = %v, want the offending field named", tc.name, env)
		}
	}
	if f.surface.listCalls != 0 {
		t.Fatalf("shape-refused list must not reach the surface, calls = %d", f.surface.listCalls)
	}

	// 合法 cursor 原样拆锚转发(域收到拆好的二元组;空页诚实答 200)。
	rec := f.syncDo(t, http.MethodGet,
		"/api/v1/sync/jobs?cursor=2026-10-05T12%3A00%3A00.000000000Z%7Csyncjob-zz9",
		"", syncTestCookies(false), nil)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"jobs":[],"complete":true}` {
		t.Fatalf("valid cursor list = %d/%s", rec.Code, rec.Body.String())
	}
	if q := f.surface.lastListQuery; q.AfterCreatedAt != "2026-10-05T12:00:00.000000000Z" || q.AfterUID != "syncjob-zz9" {
		t.Fatalf("forwarded anchors = %+v", q)
	}
}

// TestSyncRoutesRejectWrongMethod 钉方法分派:未注册方法由 mux 答 405
// (路由先于一切业务语义)。
func TestSyncRoutesRejectWrongMethod(t *testing.T) {
	f := newSyncFixture(t)
	for _, tc := range []struct {
		name, method, path string
	}{
		{"GET on resolve", http.MethodGet, "/api/v1/sync/jobs/" + syncTestJobUID + "/conflicts/resolve"},
		{"POST on conflicts", http.MethodPost, "/api/v1/sync/jobs/" + syncTestJobUID + "/conflicts"},
		{"DELETE on jobs", http.MethodDelete, "/api/v1/sync/jobs"},
		{"PUT on job create", http.MethodPut, "/api/v1/sync/jobs"},
		{"POST on preview", http.MethodPost, "/api/v1/sync/jobs/" + syncTestJobUID + "/preview"},
		{"GET on authorize", http.MethodGet, "/api/v1/sync/jobs/" + syncTestJobUID + "/authorize-deletion"},
	} {
		rec := f.syncDo(t, tc.method, tc.path, "", syncTestCookies(false), nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: status = %d, want 405", tc.name, rec.Code)
		}
	}
}

// TestSyncMirrorPreview 钉镜像差异预览面(naslo-dpt.6):会话门之上的
// 只读投影——canonical JSON 信封逐字(DELETE 逐项携带
// requiresAuthorization,未授权镜像的「已授权才删」如实标注;省略字段
// 不冒充零值)、items 空集是 [] 不是 null、域 typed 拒绝逐字透传、路径
// 段转发。
func TestSyncMirrorPreview(t *testing.T) {
	f := newSyncFixture(t)
	f.surface.preview = SyncPreview{
		JobUID: syncTestJobUID, Mode: "MIRROR_MIRROR",
		BaselineState: "VALID", Complete: true,
		SourceItems: 2, DestItems: 3,
		Creates: 1, Updates: 1,
		Deletions: 1,
		Items: []SyncPreviewItem{
			{PathKey: "docs/new.txt", Action: "CREATE"},
			{PathKey: "docs/a.txt", Action: "UPDATE"},
			{PathKey: "docs/old.txt", Action: "DELETE", RequiresAuthorization: true},
		},
	}

	rec := f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs/"+syncTestJobUID+"/preview", "", syncTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"jobUid":"syncjob-1","mode":"MIRROR_MIRROR","deleteAuthorized":false,` +
		`"baselineState":"VALID","complete":true,"sourceItems":2,"destItems":3,` +
		`"creates":1,"updates":1,"keeps":0,"keptRemote":0,"deletions":1,` +
		`"items":[{"pathKey":"docs/new.txt","action":"CREATE"},` +
		`{"pathKey":"docs/a.txt","action":"UPDATE"},` +
		`{"pathKey":"docs/old.txt","action":"DELETE","requiresAuthorization":true}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("preview body =\n%s\nwant\n%s", got, want)
	}
	if f.surface.lastPreviewJobUID != syncTestJobUID {
		t.Fatalf("preview jobUid = %q, want path segment forwarded", f.surface.lastPreviewJobUID)
	}

	// 空差异:items 是 [] 不是 null。
	f.surface.preview = SyncPreview{JobUID: syncTestJobUID, Mode: "MIRROR_UPDATE", Complete: true}
	rec = f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs/"+syncTestJobUID+"/preview", "", syncTestCookies(false), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty preview must carry items:[] (body %s)", rec.Body.String())
	}

	// 域 typed 拒绝逐字透传(legacy Profile 的作业没有预览面)。
	f.surface.previewErr = errs.E(errs.CodeUnsupported,
		"diff preview is the mirror-mode surface; this job runs the legacy conflict profile")
	rec = f.syncDo(t, http.MethodGet, "/api/v1/sync/jobs/"+syncTestJobUID+"/preview", "", syncTestCookies(false), nil)
	if rec.Code != errs.CodeUnsupported.HTTPStatus() {
		t.Fatalf("typed preview refusal status = %d, want %d", rec.Code, errs.CodeUnsupported.HTTPStatus())
	}
	if env := syncTestEnvelope(t, rec); env.Code != errs.CodeUnsupported ||
		env.Message != "diff preview is the mirror-mode surface; this job runs the legacy conflict profile" {
		t.Fatalf("typed preview refusal envelope = %v", env)
	}
}

// TestSyncAuthorizeDeletion 钉显式授权命令(naslo-dpt.6):200 信封逐字
// (authorizedAt + alreadyAuthorized 的幂等重放形状)、域 typed 拒绝
// (非 MIRROR_MIRROR 作业 UNSUPPORTED)逐字透传、CSRF 门(POST 是
// unsafe 方法,无回显 403 且域面零接触)。
func TestSyncAuthorizeDeletion(t *testing.T) {
	f := newSyncFixture(t)
	path := "/api/v1/sync/jobs/" + syncTestJobUID + "/authorize-deletion"

	rec := f.syncDo(t, http.MethodPost, path, "", syncTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("authorize status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"jobUid":"syncjob-1","authorizedAt":"2026-10-06T08:00:00.000000000Z","alreadyAuthorized":false}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("authorize body =\n%s\nwant\n%s", got, want)
	}
	if f.surface.lastAuthorizePrincipal != "usr-admin" {
		t.Fatalf("authorization actor = %q, want authenticated principal usr-admin", f.surface.lastAuthorizePrincipal)
	}

	// 幂等重放形状:单调事实重复授权接回原授权戳。
	f.surface.authorizeReplay = true
	rec = f.syncDo(t, http.MethodPost, path, "", syncTestCookies(false), nil)
	want = `{"jobUid":"syncjob-1","authorizedAt":"2026-10-06T08:00:00.000000000Z","alreadyAuthorized":true}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Fatalf("replay body =\n%s (status %d)\nwant\n%s", rec.Body.String(), rec.Code, want)
	}

	// 域 typed 拒绝逐字透传(给非镜像作业存授权词是 UNSUPPORTED)。
	f.surface.authorizeReplay = false
	f.surface.authorizeErr = errs.E(errs.CodeUnsupported,
		"deletion propagation authorization applies only to MIRROR_MIRROR jobs")
	rec = f.syncDo(t, http.MethodPost, path, "", syncTestCookies(false), nil)
	if rec.Code != errs.CodeUnsupported.HTTPStatus() {
		t.Fatalf("typed authorize refusal status = %d, want %d", rec.Code, errs.CodeUnsupported.HTTPStatus())
	}
	if env := syncTestEnvelope(t, rec); env.Code != errs.CodeUnsupported ||
		env.Message != "deletion propagation authorization applies only to MIRROR_MIRROR jobs" {
		t.Fatalf("typed authorize refusal envelope = %v", env)
	}

	// CSRF 门:有会话无回显 403,域面零接触;回显一致 200。
	// (先清掉上一腿注入的 typed 拒绝,让回显腿到达 200。)
	f.surface.authorizeErr = nil
	h := CSRFMiddleware(f.svc.Handler())
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(""))
	for _, c := range syncTestCookies(true) {
		req.AddCookie(c)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("csrf-less authorize status = %d, want 403", rec.Code)
	}
	if f.surface.authorizeCalls != 3 {
		t.Fatalf("CSRF-refused authorize must not reach the surface, calls = %d", f.surface.authorizeCalls)
	}
	req = httptest.NewRequest(http.MethodPost, path, strings.NewReader(""))
	for _, c := range syncTestCookies(true) {
		req.AddCookie(c)
	}
	req.Header.Set(CSRFHeaderName, syncTestCSRF)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("csrf echo authorize status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
}

// TestSyncAuthorizeDeletionReceipt 钉计数回执门(naslo-kwppx):预览投影
// 被截断且有计划删除时,授权确认必须携带与当前投影一致的 deletionsExpected
// ——缺字段 typed 422 SCHEMA_INVALID(形状缺必带字段),数不符 typed 409
// OBSERVATION_STALE(决策锚:回执必须匹配服务端当前投影,漂移即重预览
// 重确认),对数放行,未截断时空体照常放行(现有授权流不变)。核对拒绝
// 先于域面(拒绝腿 authorizeCalls 不增);预览投影不可得时回执条件无从
// 判定,授权按既有流继续(域面裁决「不要求先预览过」)。
func TestSyncAuthorizeDeletionReceipt(t *testing.T) {
	f := newSyncFixture(t)
	path := "/api/v1/sync/jobs/" + syncTestJobUID + "/authorize-deletion"
	// 截断投影:100 条样本 + Deletions=152 的全量计数(计数永不截断,
	// mirror.go MaxPreviewItems 纪律的投影事实)。
	truncated := SyncPreview{
		JobUID: syncTestJobUID, Mode: "MIRROR_MIRROR", BaselineState: "VALID", Complete: true,
		Deletions: 152, ItemsTruncated: true,
		Items: []SyncPreviewItem{{PathKey: "docs/gone.txt", Action: "DELETE", RequiresAuthorization: true}},
	}

	// 腿 1:截断+缺回执 → typed 422 SCHEMA_INVALID,域面零接触。
	f.surface.preview = truncated
	rec := f.syncDo(t, http.MethodPost, path, "", syncTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("receipt-missing status = %d, want %d (body %s)", rec.Code, errs.CodeSchemaInvalid.HTTPStatus(), rec.Body.String())
	}
	if env := syncTestEnvelope(t, rec); env.Code != errs.CodeSchemaInvalid || env.Details["field"] != "deletionsExpected" ||
		env.Details["deletions"] != "152" {
		t.Fatalf("receipt-missing envelope = %+v", env)
	}
	if f.surface.authorizeCalls != 0 {
		t.Fatalf("receipt-missing refusal must precede the domain face, authorizeCalls = %d", f.surface.authorizeCalls)
	}

	// 腿 2:截断+回执数不符 → typed 409 OBSERVATION_STALE(过期观察),
	// 详情钉住 expected/got,域面零接触。
	rec = f.syncDo(t, http.MethodPost, path, `{"deletionsExpected":100}`, syncTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeObservationStale.HTTPStatus() {
		t.Fatalf("receipt-mismatch status = %d, want %d (body %s)", rec.Code, errs.CodeObservationStale.HTTPStatus(), rec.Body.String())
	}
	if env := syncTestEnvelope(t, rec); env.Code != errs.CodeObservationStale ||
		env.Details["expected"] != "152" || env.Details["got"] != "100" {
		t.Fatalf("receipt-mismatch envelope = %+v", env)
	}
	if f.surface.authorizeCalls != 0 {
		t.Fatalf("receipt-mismatch refusal must precede the domain face, authorizeCalls = %d", f.surface.authorizeCalls)
	}

	// 腿 3:截断+对数 → 放行 200,预览与授权同一 jobUid/principal 逐字转发。
	rec = f.syncDo(t, http.MethodPost, path, `{"deletionsExpected":152}`, syncTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("receipt-exact status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.authorizeCalls != 1 || f.surface.lastAuthorizeJobUID != syncTestJobUID {
		t.Fatalf("exact receipt must reach the domain face (calls=%d job=%q)",
			f.surface.authorizeCalls, f.surface.lastAuthorizeJobUID)
	}
	if f.surface.previewCalls < 1 || f.surface.lastPreviewJobUID != syncTestJobUID || f.surface.previewPrincipal != "usr-admin" {
		t.Fatalf("receipt check must project the same preview face (calls=%d job=%q principal=%q)",
			f.surface.previewCalls, f.surface.lastPreviewJobUID, f.surface.previewPrincipal)
	}

	// 腿 4:未截断+无字段 → 空体照常放行(现有授权流不变)。
	f.surface.preview = SyncPreview{JobUID: syncTestJobUID, Mode: "MIRROR_MIRROR", Complete: true, Deletions: 2}
	rec = f.syncDo(t, http.MethodPost, path, "", syncTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("untruncated empty-body status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.authorizeCalls != 2 {
		t.Fatalf("untruncated flow must reach the domain face, authorizeCalls = %d", f.surface.authorizeCalls)
	}

	// 补腿:未截断但在场回执不符 → 同一 409(在场即核对,不给过期观察放行)。
	rec = f.syncDo(t, http.MethodPost, path, `{"deletionsExpected":3}`, syncTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeObservationStale.HTTPStatus() {
		t.Fatalf("present-but-stale receipt status = %d, want %d", rec.Code, errs.CodeObservationStale.HTTPStatus())
	}

	// 补腿:预览投影不可得(端点失联/残缺扫描 typed 拒绝;注入词取基础
	// 码表,api 测试不 import 域包)→ 回执条件无从判定,空体授权按既有
	// 流继续(域面自己的准入照常运转)。
	f.surface.previewErr = errs.E(errs.CodeServerBusy, "sync-test: source scan unavailable")
	rec = f.syncDo(t, http.MethodPost, path, "", syncTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("projection-unavailable empty-body status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	// 补腿:非空体严格解码——unknown field 422(形状纪律与 decodeJSON 同)。
	f.surface.previewErr = nil
	f.surface.preview = truncated
	rec = f.syncDo(t, http.MethodPost, path, `{"deletionsExpected":152,"extra":1}`, syncTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown-field status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
}
