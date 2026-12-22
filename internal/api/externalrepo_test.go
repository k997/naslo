package api

// externalrepo_test.go — 外部备份仓库登记面 HTTP 钉测(naslo-dpt.4):
// 会话门 401 信封逐字、登记幂等键绑定(缺席 428/预算 422)、凭据卫生
// (提交的密码绝不出现在任何响应字节)、typed 透传零改写、浏览/预览/
// 提交信封逐字与空集 [] 正规化、路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (snapshot_test.go 同姿势)。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

const (
	externalTestSession = "external-test-session"
	externalTestRepoUID = "xrp-AAAAAAAAAAAAAAAAAAAAA"
	externalTestSnapID  = "00000000000000000000000000000000000000000000000000000000000000aa"
	externalCanaryPW    = "naslo-api-canary-pw"
)

func externalTestCookies() []*http.Cookie {
	return []*http.Cookie{{Name: SessionCookieName, Value: externalTestSession}}
}

func externalEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

type fakeExternalSessions struct{}

func (fakeExternalSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == externalTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "external-test: invalid session")
}

// fakeExternalSurface 以 externalrepo.go 文件头契约实现消费者小接口
// (装配适配器的最小测试替身);登记/提交幂等键绑定在 (principal, key)
// 传输账本,域不收键。
type fakeExternalSurface struct {
	mu sync.Mutex

	rows                   []ExternalRepoView
	rowsErr                error
	getErr                 error
	verifyErr              error
	deleteErr              error
	lastLifecyclePrincipal string

	registerCalls int
	listCalls     int
	getCalls      int
	registerLog   []struct {
		principal, key, engine, location, password, s3AccessKeyID, s3SecretKey string
	}
	ledger map[string]any
	seq    int

	registerView ExternalRepoView
	registerErr  error

	snaps      []ExternalSnapshotView
	snapsErr   error
	entries    ExternalEntriesView
	entriesErr error
	entryCalls int

	previewView  ExternalRestorePreviewView
	previewErr   error
	previewCalls int

	submitView  ExternalRestoreSubmitView
	submitErr   error
	submitCalls int
	submitLog   []struct {
		principal, key, repoUID, snapshotID, targetRootID, targetRel string
	}
}

func newFakeExternalSurface() *fakeExternalSurface {
	return &fakeExternalSurface{ledger: map[string]any{}}
}

func (s *fakeExternalSurface) ListExternalRepos(context.Context) ([]ExternalRepoView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listCalls++
	if s.rowsErr != nil {
		return nil, s.rowsErr
	}
	return append([]ExternalRepoView(nil), s.rows...), nil
}

func (s *fakeExternalSurface) RegisterExternalRepo(_ context.Context, principal, key, engine, location, password, s3AccessKeyID, s3SecretKey string) (ExternalRepoView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.registerErr != nil {
		return ExternalRepoView{}, s.registerErr
	}
	if prev, ok := s.ledger[principal+"\x00"+key]; ok {
		return prev.(ExternalRepoView), nil
	}
	s.registerCalls++
	s.registerLog = append(s.registerLog, struct {
		principal, key, engine, location, password, s3AccessKeyID, s3SecretKey string
	}{principal, key, engine, location, password, s3AccessKeyID, s3SecretKey})
	s.seq++
	view := s.registerView
	if view.UID == "" {
		view = ExternalRepoView{
			UID: "xrp-test-" + string(rune('a'+s.seq)), Engine: engine, Location: location,
			Observed: ExternalRepoIdentityView{
				RepoID: "aa11", FormatVersion: 2, EngineSeries: "0.19", EngineVersion: "0.19.1", SnapshotCount: 1,
			},
			RegisteredAt: "2026-10-06T00:00:00Z", LastVerifiedAt: "2026-10-06T00:00:00Z",
		}
	}
	s.ledger[principal+"\x00"+key] = view
	return view, nil
}

func (s *fakeExternalSurface) GetExternalRepo(_ context.Context, _ string) (ExternalRepoView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getCalls++
	if s.getErr != nil {
		return ExternalRepoView{}, s.getErr
	}
	return s.registerView, nil
}

func (s *fakeExternalSurface) VerifyExternalRepo(_ context.Context, principal, _ string) (ExternalRepoView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastLifecyclePrincipal = principal
	if s.verifyErr != nil {
		return ExternalRepoView{}, s.verifyErr
	}
	return s.registerView, nil
}

func (s *fakeExternalSurface) DeleteExternalRepo(_ context.Context, principal, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastLifecyclePrincipal = principal
	return s.deleteErr
}

func (s *fakeExternalSurface) ListExternalSnapshots(context.Context, string) ([]ExternalSnapshotView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapsErr != nil {
		return nil, s.snapsErr
	}
	return append([]ExternalSnapshotView(nil), s.snaps...), nil
}

func (s *fakeExternalSurface) ReadExternalEntries(_ context.Context, repoUID, snapshotID, dir string) (ExternalEntriesView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entryCalls++
	if s.entriesErr != nil {
		return ExternalEntriesView{}, s.entriesErr
	}
	out := s.entries
	out.RepoUID, out.SnapshotID, out.Path = repoUID, snapshotID, dir
	return out, nil
}

func (s *fakeExternalSurface) PreviewExternalRestore(context.Context, string, string, string, string) (ExternalRestorePreviewView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.previewCalls++
	if s.previewErr != nil {
		return ExternalRestorePreviewView{}, s.previewErr
	}
	return s.previewView, nil
}

func (s *fakeExternalSurface) SubmitExternalRestore(_ context.Context, principal, key, repoUID, snapshotID, targetRootID, targetRel string) (ExternalRestoreSubmitView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.submitCalls++
	if s.submitErr != nil {
		return ExternalRestoreSubmitView{}, s.submitErr
	}
	if prev, ok := s.ledger[principal+"\x00restore\x00"+key]; ok {
		return prev.(ExternalRestoreSubmitView), nil
	}
	s.submitLog = append(s.submitLog, struct {
		principal, key, repoUID, snapshotID, targetRootID, targetRel string
	}{principal, key, repoUID, snapshotID, targetRootID, targetRel})
	s.ledger[principal+"\x00restore\x00"+key] = s.submitView
	return s.submitView, nil
}

func externalService(t *testing.T) (*ExternalRepoService, *fakeExternalSurface) {
	t.Helper()
	surface := newFakeExternalSurface()
	svc, err := NewExternalRepoService(ExternalRepoDeps{
		Surface: surface, Sessions: fakeExternalSessions{},
		Authorize:              func(SessionPrincipal) error { return nil }, // 角色门放行(naslo-t80 钉测另设)
		AuthorizeRestoreTarget: func(context.Context, string, ExternalRestoreRequest) error { return nil },
		// 快照读侧授权门放行(naslo-xdp3 钉测另设)。
		AuthorizeSnapshotRead:      func(context.Context, string, string, string) error { return nil },
		AuthorizeSnapshotPathsRead: func(context.Context, string, []string) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewExternalRepoService: %v", err)
	}
	return svc, surface
}

func externalDo(t *testing.T, svc *ExternalRepoService, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	return rec
}

func externalJSONHeaders() map[string]string {
	return map[string]string{"Content-Type": "application/json"}
}

func TestExternalRepoHandlerSessionGate(t *testing.T) {
	svc, _ := externalService(t)
	rec := externalDo(t, svc, "GET", "/api/v1/protection/external/repos", "", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no cookie = %d, want 401", rec.Code)
	}
	if env := externalEnvelope(t, rec); env.Code != "UNAUTHORIZED" {
		t.Fatalf("envelope code = %s, want UNAUTHORIZED", env.Code)
	}
	bad := externalDo(t, svc, "GET", "/api/v1/protection/external/repos", "", []*http.Cookie{{Name: SessionCookieName, Value: "nope"}}, nil)
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("bad cookie = %d, want 401", bad.Code)
	}
}

func TestExternalRepoRegisterIdempotencyKeyBinding(t *testing.T) {
	svc, surface := externalService(t)
	body := `{"engine":"restic","location":"/srv/repo","password":"` + externalCanaryPW + `"}`

	// Key missing → 428.
	rec := externalDo(t, svc, "POST", "/api/v1/protection/external/repos", body, externalTestCookies(), externalJSONHeaders())
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing key = %d, want 428", rec.Code)
	}
	// Oversized key → 422.
	rec = externalDo(t, svc, "POST", "/api/v1/protection/external/repos", body, externalTestCookies(),
		map[string]string{"Content-Type": "application/json", HeaderIdempotencyKey: strings.Repeat("k", MaxIdempotencyKeyBytes+1)})
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("oversized key = %d, want 422", rec.Code)
	}
	// Keyed request → 201 and the key/principal bind at the ledger.
	rec = externalDo(t, svc, "POST", "/api/v1/protection/external/repos", body, externalTestCookies(),
		map[string]string{"Content-Type": "application/json", HeaderIdempotencyKey: "reg-1"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	// 凭据卫生: the submitted password NEVER appears in any response byte.
	if strings.Contains(rec.Body.String(), externalCanaryPW) {
		t.Fatalf("register response leaks the password: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"secretRef"`) || strings.Contains(rec.Body.String(), "sec-minted") {
		t.Fatalf("register response exposes the internal secret reference: %s", rec.Body.String())
	}
	// Replay (same key) is served from the ledger; a DIFFERENT request body
	// under the same key is the transport's reuse refusal (surface contract).
	rec = externalDo(t, svc, "POST", "/api/v1/protection/external/repos", body, externalTestCookies(),
		map[string]string{"Content-Type": "application/json", HeaderIdempotencyKey: "reg-1"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("replay = %d, want 201", rec.Code)
	}
	if surface.registerCalls != 1 {
		t.Fatalf("register calls = %d, want 1 (重放绝不二次执行)", surface.registerCalls)
	}
}

func TestExternalRepoS3CredentialsAreForwardedButNeverReturned(t *testing.T) {
	svc, surface := externalService(t)
	const accessKey = "naslo-api-s3-access-canary"
	const secretKey = "naslo-api-s3-secret-canary"
	body := `{"engine":"restic","location":"s3:http://fixture:9000/naslo-bucket/prefix","password":"` + externalCanaryPW + `","s3AccessKeyID":"` + accessKey + `","s3SecretAccessKey":"` + secretKey + `"}`
	rec := externalDo(t, svc, "POST", "/api/v1/protection/external/repos", body, externalTestCookies(),
		map[string]string{"Content-Type": "application/json", HeaderIdempotencyKey: "reg-s3-1"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("S3 register = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), accessKey) || strings.Contains(rec.Body.String(), secretKey) || strings.Contains(rec.Body.String(), externalCanaryPW) {
		t.Fatalf("S3 credentials leaked in response: %s", rec.Body.String())
	}
	if len(surface.registerLog) != 1 {
		t.Fatalf("surface register calls = %d, want 1", len(surface.registerLog))
	}
	got := surface.registerLog[0]
	if got.s3AccessKeyID != accessKey || got.s3SecretKey != secretKey || got.password != externalCanaryPW {
		t.Fatal("S3 credentials were not forwarded intact to the registration surface")
	}
}

func TestExternalRepoRegisterTypedPassthrough(t *testing.T) {
	svc, surface := externalService(t)
	surface.registerErr = errs.E(errs.CodeDependencyBlocked, "the repository refuses this password")
	rec := externalDo(t, svc, "POST", "/api/v1/protection/external/repos",
		`{"engine":"restic","location":"/srv/repo","password":"x"}`, externalTestCookies(),
		map[string]string{"Content-Type": "application/json", HeaderIdempotencyKey: "reg-2"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("typed passthrough = %d, want 409", rec.Code)
	}
	if env := externalEnvelope(t, rec); env.Code != "DEPENDENCY_BLOCKED" || env.Message != "the repository refuses this password" {
		t.Fatalf("envelope not verbatim: %+v", env)
	}
}

func TestExternalRepoListGetDeleteVerify(t *testing.T) {
	svc, surface := externalService(t)
	surface.rows = []ExternalRepoView{{
		UID: externalTestRepoUID, Engine: "restic", Location: "/srv/repo",
		Observed: ExternalRepoIdentityView{RepoID: "aa11", SnapshotCount: 2},
	}}

	rec := externalDo(t, svc, "GET", "/api/v1/protection/external/repos", "", externalTestCookies(), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), externalTestRepoUID) {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	rec = externalDo(t, svc, "GET", "/api/v1/protection/external/repos/"+externalTestRepoUID, "", externalTestCookies(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d", rec.Code)
	}
	surface.getErr = errs.E(errs.CodeNotFound, "no such registration")
	rec = externalDo(t, svc, "GET", "/api/v1/protection/external/repos/xrp-MISSING", "", externalTestCookies(), nil)
	if rec.Code != http.StatusNotFound || externalEnvelope(t, rec).Code != "NOT_FOUND" {
		t.Fatalf("get missing = %d", rec.Code)
	}

	rec = externalDo(t, svc, "POST", "/api/v1/protection/external/repos/"+externalTestRepoUID+"/verify", "", externalTestCookies(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify = %d", rec.Code)
	}
	if surface.lastLifecyclePrincipal != "usr-admin" {
		t.Fatalf("verify audit principal = %q, want usr-admin", surface.lastLifecyclePrincipal)
	}
	surface.verifyErr = errs.E(errs.CodeDependencyBlocked, "repository unreachable")
	rec = externalDo(t, svc, "POST", "/api/v1/protection/external/repos/"+externalTestRepoUID+"/verify", "", externalTestCookies(), nil)
	if rec.Code != http.StatusConflict || externalEnvelope(t, rec).Code != "DEPENDENCY_BLOCKED" {
		t.Fatalf("verify typed = %d", rec.Code)
	}

	rec = externalDo(t, svc, "DELETE", "/api/v1/protection/external/repos/"+externalTestRepoUID, "", externalTestCookies(), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed":true`) {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if surface.lastLifecyclePrincipal != "usr-admin" {
		t.Fatalf("delete audit principal = %q, want usr-admin", surface.lastLifecyclePrincipal)
	}
	surface.deleteErr = errs.E(errs.CodeNotFound, "no such registration")
	rec = externalDo(t, svc, "DELETE", "/api/v1/protection/external/repos/"+externalTestRepoUID, "", externalTestCookies(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing = %d", rec.Code)
	}
}

func TestExternalRepoBrowseFaces(t *testing.T) {
	svc, surface := externalService(t)
	surface.snaps = []ExternalSnapshotView{{
		ID: externalTestSnapID, ShortID: externalTestSnapID[:8], Time: "2026-10-06T00:00:00Z",
		Paths: []string{"/srv/data"}, Tags: []string{"user:tag"}, Hostname: "old-host", Username: "user",
	}}
	rec := externalDo(t, svc, "GET", "/api/v1/protection/external/repos/"+externalTestRepoUID+"/snapshots", "", externalTestCookies(), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"snapshots":[{`) {
		t.Fatalf("snapshots = %d %s", rec.Code, rec.Body.String())
	}
	// Empty is [] not null.
	surface.snaps = nil
	rec = externalDo(t, svc, "GET", "/api/v1/protection/external/repos/"+externalTestRepoUID+"/snapshots", "", externalTestCookies(), nil)
	if !strings.Contains(rec.Body.String(), `"snapshots":[]`) {
		t.Fatalf("empty snapshots must render []: %s", rec.Body.String())
	}

	surface.entries = ExternalEntriesView{Entries: []ExternalEntryView{
		{Name: "a.txt", Path: "/srv/data/a.txt", Type: "file", Size: 3},
	}, Skipped: 1}
	rec = externalDo(t, svc, "GET",
		"/api/v1/protection/external/repos/"+externalTestRepoUID+"/snapshots/"+externalTestSnapID+"/entries?path=/srv/data",
		"", externalTestCookies(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("entries = %d", rec.Code)
	}
	var got ExternalEntriesView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Path != "/srv/data" || got.Skipped != 1 || len(got.Entries) != 1 || got.Entries[0].Path != "/srv/data/a.txt" {
		t.Fatalf("entries view wrong: %+v", got)
	}
	surface.entriesErr = errs.E(errs.CodeNotFound, "no such directory")
	rec = externalDo(t, svc, "GET",
		"/api/v1/protection/external/repos/"+externalTestRepoUID+"/snapshots/"+externalTestSnapID+"/entries?path=/absent",
		"", externalTestCookies(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("entries typed = %d", rec.Code)
	}
}

func TestExternalRepoRestorePreviewAndSubmit(t *testing.T) {
	svc, surface := externalService(t)
	surface.previewView = ExternalRestorePreviewView{
		RepoUID: externalTestRepoUID, SnapshotID: externalTestSnapID, Target: "/storage/restore-here",
		TargetRootID: "spc-1", TargetRel: "restore-here",
		Coverage:       []ExternalCoverageItemView{{RelativePath: "srv/data", Type: "dir"}},
		Occupied:       []SnapshotScopeItemView{},
		CoverageDigest: "aa", ScopeDigest: "bb", PlanKey: "xrs-cc",
	}
	body := `{"targetRootId":"spc-1","targetRel":"restore-here"}`

	rec := externalDo(t, svc, "POST",
		"/api/v1/protection/external/repos/"+externalTestRepoUID+"/snapshots/"+externalTestSnapID+"/restore/preview",
		body, externalTestCookies(), externalJSONHeaders())
	if rec.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body.String())
	}
	// Empty occupied normalizes to [] (展示空集是 [] 不是 null).
	if !strings.Contains(rec.Body.String(), `"occupied":[]`) {
		t.Fatalf("preview occupied must be []: %s", rec.Body.String())
	}

	surface.submitView = ExternalRestoreSubmitView{
		Operation: ExternalOperationView{
			UID: "op-1", Kind: "protection.external.restore", Target: externalTestRepoUID,
			State: "queued", Danger: "NORMAL", Confirm: "NOT_REQUIRED",
		},
		Preview: surface.previewView,
	}
	rec = externalDo(t, svc, "POST",
		"/api/v1/protection/external/repos/"+externalTestRepoUID+"/snapshots/"+externalTestSnapID+"/restore",
		body, externalTestCookies(),
		map[string]string{"Content-Type": "application/json", HeaderIdempotencyKey: "res-1"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"danger":"NORMAL"`) {
		t.Fatalf("external restore is always NORMAL (no overwrite word exists): %s", rec.Body.String())
	}
	if len(surface.submitLog) != 1 || surface.submitLog[0].targetRootID != "spc-1" || surface.submitLog[0].targetRel != "restore-here" {
		t.Fatalf("submit log wrong: %+v", surface.submitLog)
	}
	// Missing key → 428.
	rec = externalDo(t, svc, "POST",
		"/api/v1/protection/external/repos/"+externalTestRepoUID+"/snapshots/"+externalTestSnapID+"/restore",
		body, externalTestCookies(), externalJSONHeaders())
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("submit without key = %d, want 428", rec.Code)
	}
}

func TestExternalRestoreTargetAuthorization(t *testing.T) {
	surface := newFakeExternalSurface()
	denied := true
	var authorizedPrincipal string
	var authorizedTarget ExternalRestoreRequest
	svc, err := NewExternalRepoService(ExternalRepoDeps{
		Surface:   surface,
		Sessions:  fakeExternalSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
		AuthorizeRestoreTarget: func(_ context.Context, principal string, target ExternalRestoreRequest) error {
			authorizedPrincipal = principal
			authorizedTarget = target
			if denied {
				return errs.E(errs.CodePermissionDenied, "external repos: restore target requires files.write")
			}
			return nil
		},
		// 快照读侧两门放行:本测钉的是目标写门(naslo-xdp3 钉测另设);
		// 两门构造期必填(naslo-ln7c)。
		AuthorizeSnapshotRead:      func(context.Context, string, string, string) error { return nil },
		AuthorizeSnapshotPathsRead: func(context.Context, string, []string) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewExternalRepoService: %v", err)
	}
	body := `{"targetRootId":"spc-target","targetRel":"restore-here"}`
	previewPath := "/api/v1/protection/external/repos/" + externalTestRepoUID + "/snapshots/" + externalTestSnapID + "/restore/preview"
	submitPath := "/api/v1/protection/external/repos/" + externalTestRepoUID + "/snapshots/" + externalTestSnapID + "/restore"
	submitHeaders := map[string]string{"Content-Type": "application/json", HeaderIdempotencyKey: "target-auth-1"}

	for _, tc := range []struct {
		name, method, path string
		headers            map[string]string
	}{
		{name: "preview", method: http.MethodPost, path: previewPath, headers: externalJSONHeaders()},
		{name: "submit", method: http.MethodPost, path: submitPath, headers: submitHeaders},
	} {
		t.Run(tc.name+" denied", func(t *testing.T) {
			rec := externalDo(t, svc, tc.method, tc.path, body, externalTestCookies(), tc.headers)
			if rec.Code != errs.CodePermissionDenied.HTTPStatus() || externalEnvelope(t, rec).Code != "PERMISSION_DENIED" {
				t.Fatalf("unauthorized target = %d %s, want typed 403", rec.Code, rec.Body.String())
			}
		})
	}
	if surface.previewCalls != 0 || surface.submitCalls != 0 {
		t.Fatalf("denied target reached surface: preview=%d submit=%d", surface.previewCalls, surface.submitCalls)
	}
	if authorizedPrincipal != "usr-admin" || authorizedTarget.TargetRootID != "spc-target" || authorizedTarget.TargetRel != "restore-here" {
		t.Fatalf("authorizer got principal=%q target=%+v", authorizedPrincipal, authorizedTarget)
	}

	denied = false
	if rec := externalDo(t, svc, http.MethodPost, previewPath, body, externalTestCookies(), externalJSONHeaders()); rec.Code != http.StatusOK {
		t.Fatalf("authorized preview = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if rec := externalDo(t, svc, http.MethodPost, submitPath, body, externalTestCookies(), submitHeaders); rec.Code != http.StatusAccepted {
		t.Fatalf("authorized submit = %d %s, want 202", rec.Code, rec.Body.String())
	}
	if surface.previewCalls != 1 || surface.submitCalls != 1 {
		t.Fatalf("authorized surface calls = preview %d submit %d, want one each", surface.previewCalls, surface.submitCalls)
	}
}

func TestExternalRepoStrictDecodeAnd405(t *testing.T) {
	svc, _ := externalService(t)
	// Unknown field → 422 (strict decode).
	rec := externalDo(t, svc, "POST", "/api/v1/protection/external/repos",
		`{"engine":"restic","location":"/srv","password":"x","overwrite":true}`, externalTestCookies(),
		map[string]string{"Content-Type": "application/json", HeaderIdempotencyKey: "k"})
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field = %d, want 422", rec.Code)
	}
	// Wrong media type → 415.
	rec = externalDo(t, svc, "POST", "/api/v1/protection/external/repos", `{"engine":"restic"}`, externalTestCookies(),
		map[string]string{"Content-Type": "text/plain", HeaderIdempotencyKey: "k"})
	if rec.Code != errs.CodeUnsupportedMediaType.HTTPStatus() {
		t.Fatalf("media type = %d, want 415", rec.Code)
	}
	// Method not registered → 405.
	rec = externalDo(t, svc, "PUT", "/api/v1/protection/external/repos/"+externalTestRepoUID, "", externalTestCookies(), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT = %d, want 405", rec.Code)
	}
}

// TestExternalSnapshotReadGates 钉外接快照读侧授权门(naslo-xdp3,backup
// 面 zcpo 恢复点读门同族):entries 与 restore preview/submit 都在域调用
// 之前逐快照过捕获根读授权——拒绝是 typed PERMISSION_DENIED 逐字,域
// surface 零接触;preview/submit 的门序是来源读授权先于目标写授权
// (backup 面 preview 同序);门放行后端点行为零变化。
func TestExternalSnapshotReadGates(t *testing.T) {
	surface := newFakeExternalSurface()
	const denyMsg = "external-test: the snapshot's capture roots are not readable"
	refuse := true
	var gateCalls, targetGateCalls int
	var lastGate struct{ usr, repoUID, snapshotID string }
	svc, err := NewExternalRepoService(ExternalRepoDeps{
		Surface:   surface,
		Sessions:  fakeExternalSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
		AuthorizeRestoreTarget: func(context.Context, string, ExternalRestoreRequest) error {
			targetGateCalls++
			return nil
		},
		AuthorizeSnapshotRead: func(_ context.Context, principal, repoUID, snapshotID string) error {
			gateCalls++
			lastGate.usr, lastGate.repoUID, lastGate.snapshotID = principal, repoUID, snapshotID
			if refuse {
				return errs.E(errs.CodePermissionDenied, denyMsg)
			}
			return nil
		},
		// 列表行读门放行:本测钉的是逐快照读门(列表过滤钉测另设);
		// 两门构造期必填(naslo-ln7c)。
		AuthorizeSnapshotPathsRead: func(context.Context, string, []string) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewExternalRepoService: %v", err)
	}
	surface.entries = ExternalEntriesView{Entries: []ExternalEntryView{
		{Name: "a.txt", Path: "/srv/data/a.txt", Type: "file", Size: 3},
	}}
	body := `{"targetRootId":"spc-target","targetRel":"restore-here"}`
	base := "/api/v1/protection/external/repos/" + externalTestRepoUID + "/snapshots/" + externalTestSnapID
	probes := []struct {
		name    string
		method  string
		path    string
		headers map[string]string
	}{
		{name: "entries", method: http.MethodGet, path: base + "/entries?path=/srv/data", headers: nil},
		{name: "preview", method: http.MethodPost, path: base + "/restore/preview", headers: externalJSONHeaders()},
		{name: "submit", method: http.MethodPost, path: base + "/restore",
			headers: map[string]string{"Content-Type": "application/json", HeaderIdempotencyKey: "snap-auth-1"}},
	}

	// 拒绝矩阵:三端点同答 typed 403 逐字,域 surface 零接触,目标写门
	// 未被触达(来源门先于目标门)。
	for _, p := range probes {
		rec := externalDo(t, svc, p.method, p.path, body, externalTestCookies(), p.headers)
		if rec.Code != errs.CodePermissionDenied.HTTPStatus() {
			t.Fatalf("%s refused = %d (%s), want typed 403", p.name, rec.Code, rec.Body.String())
		}
		if env := externalEnvelope(t, rec); env.Code != "PERMISSION_DENIED" || env.Message != denyMsg {
			t.Fatalf("%s envelope not verbatim: %+v", p.name, env)
		}
	}
	if surface.entryCalls != 0 || surface.previewCalls != 0 || surface.submitCalls != 0 {
		t.Fatalf("refused reads reached surface: entries=%d preview=%d submit=%d",
			surface.entryCalls, surface.previewCalls, surface.submitCalls)
	}
	if targetGateCalls != 0 {
		t.Fatalf("target write gate reached before the source read gate: %d", targetGateCalls)
	}
	if lastGate.usr != "usr-admin" || lastGate.repoUID != externalTestRepoUID || lastGate.snapshotID != externalTestSnapID {
		t.Fatalf("source gate addressing = %+v", lastGate)
	}

	// 放行矩阵:entries 200、preview 200、submit 202 照常;来源门每次
	// 请求都被问询,目标门只存在于 preview/submit。
	refuse = false
	for _, p := range probes {
		rec := externalDo(t, svc, p.method, p.path, body, externalTestCookies(), p.headers)
		want := http.StatusOK
		if p.name == "submit" {
			want = http.StatusAccepted
		}
		if rec.Code != want {
			t.Fatalf("%s allowed = %d (%s), want %d", p.name, rec.Code, rec.Body.String(), want)
		}
	}
	if surface.entryCalls != 1 || surface.previewCalls != 1 || surface.submitCalls != 1 {
		t.Fatalf("allowed surface calls = entries %d preview %d submit %d, want one each",
			surface.entryCalls, surface.previewCalls, surface.submitCalls)
	}
	if gateCalls != 6 || targetGateCalls != 2 {
		t.Fatalf("gate calls = source %d target %d, want 6/2", gateCalls, targetGateCalls)
	}
}

// TestExternalSnapshotListAuthorizationFilter 钉快照列表的逐行授权过滤门
// (naslo-xdp3):列表不再是仅会话门的全量枚举——每一行按引擎读回的
// 捕获根过读授权,无权行整行剔除(id/捕获根零泄露);全不可读是
// 200 + [](诚实空集,不是 403——列表是读面投影);门的其他 typed 错误
// (证据通道失效)如实上抛;引擎空仓库仍是 []。
func TestExternalSnapshotListAuthorizationFilter(t *testing.T) {
	surface := newFakeExternalSurface()
	readable := ExternalSnapshotView{
		ID: externalTestSnapID, ShortID: externalTestSnapID[:8], Time: "2026-10-06T00:00:00Z",
		Paths: []string{"/srv/readable"}, Tags: []string{"user:tag"},
	}
	secret := ExternalSnapshotView{
		ID: "111111111111111111111111111111111111111111111111111111111111bb", ShortID: "11111111",
		Time: "2026-10-06T01:00:00Z", Paths: []string{"/srv/secret"}, Hostname: "old-host",
	}
	surface.snaps = []ExternalSnapshotView{readable, secret}
	refuseFor := map[string]bool{"/srv/secret": true}
	var asks []struct {
		usr   string
		paths []string
	}
	var evidenceErr error
	svc, err := NewExternalRepoService(ExternalRepoDeps{
		Surface:   surface,
		Sessions:  fakeExternalSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
		AuthorizeRestoreTarget: func(context.Context, string, ExternalRestoreRequest) error {
			return nil
		},
		AuthorizeSnapshotRead: func(context.Context, string, string, string) error { return nil },
		AuthorizeSnapshotPathsRead: func(_ context.Context, principal string, paths []string) error {
			if evidenceErr != nil {
				return evidenceErr
			}
			asks = append(asks, struct {
				usr   string
				paths []string
			}{principal, paths})
			for _, p := range paths {
				if refuseFor[p] {
					return errs.E(errs.CodePermissionDenied, "external-test: the capture root is not readable")
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewExternalRepoService: %v", err)
	}
	listPath := "/api/v1/protection/external/repos/" + externalTestRepoUID + "/snapshots"

	rec := externalDo(t, svc, http.MethodGet, listPath, "", externalTestCookies(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered list = %d (%s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if len(asks) != 2 || asks[0].usr != "usr-admin" || len(asks[0].paths) != 1 || asks[0].paths[0] != "/srv/readable" {
		t.Fatalf("row gate addressing = %+v", asks)
	}
	if strings.Contains(body, secret.ID) || strings.Contains(body, "/srv/secret") || strings.Contains(body, "old-host") {
		t.Fatalf("unauthorized snapshot leaked in the listing: %s", body)
	}
	if !strings.Contains(body, `"id":"`+externalTestSnapID+`"`) {
		t.Fatalf("authorized snapshot missing from the listing: %s", body)
	}

	// 全部无权:200 + 诚实空集([] 不是 null,不答 403)。
	refuseFor[readable.Paths[0]] = true
	asks = nil
	rec = externalDo(t, svc, http.MethodGet, listPath, "", externalTestCookies(), nil)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"repoUid":"`+externalTestRepoUID+`","snapshots":[]}` {
		t.Fatalf("fully unauthorized listing = %d %s, want 200 honest empty set", rec.Code, rec.Body.String())
	}
	if len(asks) != 2 {
		t.Fatalf("row gate calls = %d, want one per listed row", len(asks))
	}

	// 证据通道失效(typed INTERNAL):如实上抛,不静默过滤成短清单。
	refuseFor = nil
	evidenceErr = errs.E(errs.CodeInternal, "external-test: attribution evidence channel failed")
	rec = externalDo(t, svc, http.MethodGet, listPath, "", externalTestCookies(), nil)
	if rec.Code != errs.CodeInternal.HTTPStatus() ||
		externalEnvelope(t, rec).Message != "external-test: attribution evidence channel failed" {
		t.Fatalf("evidence-channel failure = %d (%s), want typed INTERNAL passthrough", rec.Code, rec.Body.String())
	}

	// 引擎空仓库:诚实空集照旧。
	evidenceErr = nil
	surface.snaps = nil
	rec = externalDo(t, svc, http.MethodGet, listPath, "", externalTestCookies(), nil)
	if !strings.Contains(rec.Body.String(), `"snapshots":[]`) {
		t.Fatalf("empty repository must render []: %s", rec.Body.String())
	}
}

// TestExternalSnapshotGatesAbsentRefuseClosed 钉门缺席的 fail-closed
// (naslo-xdp3 引入;naslo-ln7c 收口为构造期):快照读侧授权门缺席不是
// 放行——NewExternalRepoService 构造期 typed INTERNAL 拒绝,与其余四
// 依赖字段同惯例;服务根本不存在,域 surface 零接触。
func TestExternalSnapshotGatesAbsentRefuseClosed(t *testing.T) {
	full := ExternalRepoDeps{
		Surface:                    newFakeExternalSurface(),
		Sessions:                   fakeExternalSessions{},
		Authorize:                  func(SessionPrincipal) error { return nil },
		AuthorizeRestoreTarget:     func(context.Context, string, ExternalRestoreRequest) error { return nil },
		AuthorizeSnapshotRead:      func(context.Context, string, string, string) error { return nil },
		AuthorizeSnapshotPathsRead: func(context.Context, string, []string) error { return nil },
	}
	// 六字段齐备是唯一可构造形状。
	if _, err := NewExternalRepoService(full); err != nil {
		t.Fatalf("fully wired service: %v", err)
	}
	// 任一快照读门缺席 = 构造期 typed INTERNAL 拒绝(缺席不放行)。
	for name, drop := range map[string]func(*ExternalRepoDeps){
		"AuthorizeSnapshotRead":      func(d *ExternalRepoDeps) { d.AuthorizeSnapshotRead = nil },
		"AuthorizeSnapshotPathsRead": func(d *ExternalRepoDeps) { d.AuthorizeSnapshotPathsRead = nil },
	} {
		deps := full
		drop(&deps)
		svc, err := NewExternalRepoService(deps)
		if err == nil || !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("%s absent: err = %v, want typed INTERNAL", name, err)
		}
		if svc != nil {
			t.Fatalf("%s absent: service = %v, want nil", name, svc)
		}
	}
}
