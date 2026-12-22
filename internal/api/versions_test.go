package api

// versions_test.go — 文件历史面钉测(naslo-dpt.2):构造期 fail-closed
// (无目标授权门的恢复面不允许存在)、会话门 401 信封逐字、来源门 200
// + 缺席 reason 逐字(全缺席是寻常答案,不是错误)、对象版本聚合信封逐
// 字(空集 [] 正规化、truncated/notes 逐字透传)、preview/restore 的计
// 划逐字转发与 typed 透传管道零改写、目标授权门先于域调用量(two-leg:
// 授权拒绝 PERMISSION_DENIED 时域零触达)、提交幂等键绑定(缺席 428、
// 预算 422、同 key 语义同请求重放已录结局、同 key 语义异请求 409
// IDEMPOTENCY_KEY_REUSED——fake 传输账本逐字实现 versions.go 文件头契
// 约)、preview 无键、请求体预算 413、严格解码 422、CSRF 门、路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (snapshot_test.go 同姿势)。域 wire 常量取自 internal/domain/protection
// (test-only import;api 非测试代码不 import 域)。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/protection"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	versionsTestSession = "versions-test-session"
	versionsTestCSRF    = "versions-test-csrf-token"
)

func versionsTestCookies(csrf bool) []*http.Cookie {
	c := []*http.Cookie{{Name: SessionCookieName, Value: versionsTestSession}}
	if csrf {
		c = append(c, &http.Cookie{Name: CSRFCookieName, Value: versionsTestCSRF})
	}
	return c
}

func versionsTestEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// fakeVersionsSessions 只认 versionsTestSession。
type fakeVersionsSessions struct{}

func (fakeVersionsSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == versionsTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "versions-test: invalid session")
}

// fakeVersionsAuthorizer 记录授权问询(目标写 + 对象源读两个半环);
// 拒绝注入是 typed PERMISSION_DENIED(files 判定链的拒绝形状)。
type fakeVersionsAuthorizer struct {
	mu         sync.Mutex
	calls      int
	readCalls  int
	lastPlan   ObjectRestorePlan
	lastRead   struct{ usr, rootID, rel string }
	lastUsr    string
	refuse     bool
	refuseRead bool
	unwired    error
}

func (a *fakeVersionsAuthorizer) AuthorizeRestoreTarget(_ context.Context, principal string, plan ObjectRestorePlan) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	a.lastUsr, a.lastPlan = principal, plan
	if a.unwired != nil {
		return a.unwired
	}
	if a.refuse {
		return errs.E(errs.CodePermissionDenied,
			"versions-test: the kernel denies the write at the target")
	}
	return nil
}

func (a *fakeVersionsAuthorizer) AuthorizeObjectRead(_ context.Context, principal, rootID, rel string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.readCalls++
	a.lastRead.usr, a.lastRead.rootID, a.lastRead.rel = principal, rootID, rel
	if a.refuseRead {
		return errs.E(errs.CodePermissionDenied,
			"versions-test: the object is not readable by the caller")
	}
	return nil
}

type versionsTestLedgerEntry struct {
	digest     string
	submitView ObjectRestoreSubmitView
}

// fakeVersionsSurface 以 versions.go 文件头幂等契约实现 VersionsSurface。
type fakeVersionsSurface struct {
	mu sync.Mutex

	sources    []VersionSourceView
	sourcesErr error
	sourcesNo  int

	object    ObjectVersionsView
	objectErr error
	objectNo  int
	lastObj   struct{ rootID, rel string }

	previewNo int
	lastPrev  struct {
		principal string
		plan      ObjectRestorePlan
	}
	previewView ObjectRestorePreviewView
	previewErr  error

	submitNo int
	ledger   map[string]versionsTestLedgerEntry
	seq      int
	lastSub  struct {
		principal, key string
		plan           ObjectRestorePlan
	}
	submitErr error
}

func versionsTestDigest(plan ObjectRestorePlan) string {
	b, err := jsonx.CanonicalJSON(plan)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func (f *fakeVersionsSurface) VersionSources(_ context.Context) ([]VersionSourceView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sourcesNo++
	if f.sourcesErr != nil {
		return nil, f.sourcesErr
	}
	return f.sources, nil
}

func (f *fakeVersionsSurface) ObjectVersions(_ context.Context, rootID, rel string) (ObjectVersionsView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objectNo++
	f.lastObj.rootID, f.lastObj.rel = rootID, rel
	if f.objectErr != nil {
		return ObjectVersionsView{}, f.objectErr
	}
	return f.object, nil
}

func (f *fakeVersionsSurface) PreviewObjectRestore(_ context.Context, principal string, plan ObjectRestorePlan) (ObjectRestorePreviewView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.previewNo++
	f.lastPrev.principal, f.lastPrev.plan = principal, plan
	if f.previewErr != nil {
		return ObjectRestorePreviewView{}, f.previewErr
	}
	return f.previewView, nil
}

func (f *fakeVersionsSurface) SubmitObjectRestore(_ context.Context, principal string, plan ObjectRestorePlan, key string) (ObjectRestoreSubmitView, error) {
	f.mu.Lock()
	digest := versionsTestDigest(plan)
	if e, ok := f.ledger[key]; ok {
		f.mu.Unlock()
		if e.digest != digest {
			return ObjectRestoreSubmitView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"versions-test: idempotency key was already used for a different restore plan")
		}
		return e.submitView, nil // 重放:已录结局,不再提交
	}
	f.lastSub.principal, f.lastSub.key, f.lastSub.plan = principal, key, plan
	if f.submitErr != nil {
		f.mu.Unlock()
		return ObjectRestoreSubmitView{}, f.submitErr
	}
	f.submitNo++
	f.seq++
	view := ObjectRestoreSubmitView{
		Operation: BackupOperationView{
			UID: "vop-" + string(rune('0'+f.seq)), Kind: protection.KindRestoreRun,
			Target: plan.PointUID, State: "queued", Danger: "NORMAL", Confirm: "NOT_REQUIRED",
		},
		Preview: f.previewView,
	}
	if f.ledger == nil {
		f.ledger = map[string]versionsTestLedgerEntry{}
	}
	f.ledger[key] = versionsTestLedgerEntry{digest: digest, submitView: view}
	f.mu.Unlock()
	return view, nil
}

type versionsFixture struct {
	svc        *VersionsService
	surface    *fakeVersionsSurface
	authorizer *fakeVersionsAuthorizer
}

func newVersionsAPIFixture(t *testing.T) *versionsFixture {
	t.Helper()
	f := &versionsFixture{surface: &fakeVersionsSurface{}, authorizer: &fakeVersionsAuthorizer{}}
	f.surface.previewView = versionsTestBackupPreview()
	svc, err := NewVersionsService(VersionsDeps{
		Surface:           f.surface,
		Sessions:          fakeVersionsSessions{},
		RestoreAuthorizer: f.authorizer,
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, "2026-10-05T12:00:00Z")
			return n
		},
	})
	if err != nil {
		t.Fatalf("versions service: %v", err)
	}
	f.svc = svc
	return f
}

// versionsTestBackupPreview 是固定 backup 展示(覆盖两项)。
func versionsTestBackupPreview() ObjectRestorePreviewView {
	return ObjectRestorePreviewView{
		Source:   protection.VersionSourceBackup,
		Original: true,
		Backup: &RestorePreviewView{
			TaskUID: "bkt-1", TaskName: "photos", PointUID: "bpt-1",
			SnapshotID: strings.Repeat("11", 32), CapturedAt: "2026-10-04T00:00:00Z",
			Source: "/srv/data", Repository: "/backup/repo", Target: "/srv/data",
			Coverage: []BackupManifestItemView{
				{RelativePath: "a.txt", Type: "file", Size: 6},
				{RelativePath: "sub", Type: "dir", Size: 0},
			},
			CoverageDigest: strings.Repeat("cc", 32),
			Include:        []string{"a.txt"},
			PlanKey:        "rst-0123456789abcdef0123",
		},
	}
}

func (f *versionsFixture) do(t *testing.T, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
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

func versionsTestKeyHeaders(key string) map[string]string {
	return map[string]string{HeaderIdempotencyKey: key, "Content-Type": "application/json"}
}

func TestVersionsConstructorFailClosed(t *testing.T) {
	surface := &fakeVersionsSurface{}
	if _, err := NewVersionsService(VersionsDeps{Sessions: fakeVersionsSessions{}, RestoreAuthorizer: &fakeVersionsAuthorizer{}}); err == nil {
		t.Fatal("surface 缺席必须构造拒绝")
	}
	if _, err := NewVersionsService(VersionsDeps{Surface: surface, RestoreAuthorizer: &fakeVersionsAuthorizer{}}); err == nil {
		t.Fatal("sessions 缺席必须构造拒绝")
	}
	_, err := NewVersionsService(VersionsDeps{Surface: surface, Sessions: fakeVersionsSessions{}})
	if err == nil {
		t.Fatal("restore authorizer 缺席必须构造拒绝(写位置无授权门的恢复面不允许存在)")
	}
	if !strings.Contains(err.Error(), "restore target authorizer") {
		t.Fatalf("拒绝理由不符: %v", err)
	}
}

func TestVersionsSessionGuard(t *testing.T) {
	f := newVersionsAPIFixture(t)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/protection/versions/sources"},
		{"GET", "/api/v1/protection/versions/object?rootId=spc-1&rel=a.txt"},
		{"POST", "/api/v1/protection/versions/restore/preview"},
		{"POST", "/api/v1/protection/versions/restore"},
	} {
		rec := f.do(t, tc.method, tc.path, "{}", nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s: status = %d, want 401", tc.method, tc.path, rec.Code)
		}
		env := versionsTestEnvelope(t, rec)
		if env.Message != "versions: session required" {
			t.Fatalf("401 信封逐字漂移: %q", env.Message)
		}
	}
}

func TestVersionsSourcesEntryGate(t *testing.T) {
	f := newVersionsAPIFixture(t)
	f.surface.sources = []VersionSourceView{
		{Source: protection.VersionSourceSnapshot, Reason: "SNAPSHOT_ENGINE_NOT_WIRED"},
		{Source: protection.VersionSourceBackup, Available: true},
	}
	rec := f.do(t, "GET", "/api/v1/protection/versions/sources", "", versionsTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var resp versionsSourcesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Sources) != 2 {
		t.Fatalf("sources = %d, want 2", len(resp.Sources))
	}
	if resp.Sources[0].Source != "snapshot" || resp.Sources[0].Available || resp.Sources[0].Reason != "SNAPSHOT_ENGINE_NOT_WIRED" {
		t.Fatalf("snapshot 缺席词逐字漂移: %+v", resp.Sources[0])
	}
	if resp.Sources[1].Source != "backup" || !resp.Sources[1].Available || resp.Sources[1].Reason != "" {
		t.Fatalf("backup 可用形态漂移: %+v", resp.Sources[1])
	}

	// 全缺席也是 200 的寻常答案(隐藏入口是客户端动作)。
	f2 := newVersionsAPIFixture(t)
	f2.surface.sources = []VersionSourceView{
		{Source: protection.VersionSourceSnapshot, Reason: "SNAPSHOT_ENGINE_NOT_WIRED"},
		{Source: protection.VersionSourceBackup, Reason: "NO_BACKUP_TASKS"},
	}
	rec = f2.do(t, "GET", "/api/v1/protection/versions/sources", "", versionsTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("全缺席 status = %d, want 200", rec.Code)
	}
	// surface 返回 nil → [] 正规化。
	f3 := newVersionsAPIFixture(t)
	rec = f3.do(t, "GET", "/api/v1/protection/versions/sources", "", versionsTestCookies(false), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sources":[]`) {
		t.Fatalf("nil sources 未 [] 化: %d %s", rec.Code, rec.Body.String())
	}
}

func TestVersionsObjectVersionsWire(t *testing.T) {
	f := newVersionsAPIFixture(t)
	f.surface.object = ObjectVersionsView{
		RootID: "spc-1", Rel: "photos/a.txt", Path: "/var/lib/nasd/view/photos/a.txt", SpaceUID: "spc-1",
		Sources: []VersionSourceView{
			{Source: protection.VersionSourceSnapshot, Available: true},
			{Source: protection.VersionSourceBackup, Available: true},
		},
		Versions: []ObjectVersionView{
			{Source: "backup", Name: "bpt-2", Time: "2026-10-05T00:00:00Z", ItemType: "file", Size: 7,
				Accessibility: "RESTORABLE", TaskUID: "bkt-1", TaskName: "photos", SnapshotID: strings.Repeat("22", 32)},
			{Source: "snapshot", Name: "snap-001", Time: "2026-10-04T00:00:00Z", ItemType: "dir", Size: 0,
				Accessibility: "RESTORABLE"},
		},
		Notes: []VersionNoteView{{Ref: "bpt-3", Reason: "POINT_REMOVED"}},
	}
	rec := f.do(t, "GET", "/api/v1/protection/versions/object?rootId=spc-1&rel=photos%2Fa.txt", "", versionsTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if f.surface.lastObj.rootID != "spc-1" || f.surface.lastObj.rel != "photos/a.txt" {
		t.Fatalf("寻址逐字转发漂移: %+v", f.surface.lastObj)
	}
	var view ObjectVersionsView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if view.Truncated {
		t.Fatal("truncated 默认 false")
	}
	if len(view.Versions) != 2 || view.Versions[0].Source != "backup" || view.Versions[1].Source != "snapshot" {
		t.Fatalf("版本条目漂移: %+v", view.Versions)
	}
	if view.Notes[0].Reason != "POINT_REMOVED" {
		t.Fatalf("notes 逐字漂移: %+v", view.Notes)
	}

	// typed 透传零改写(域 SCHEMA_INVALID 422)。
	f2 := newVersionsAPIFixture(t)
	f2.surface.objectErr = errs.E(errs.CodeSchemaInvalid, "version history object path must be absolute", "path", "x")
	rec = f2.do(t, "GET", "/api/v1/protection/versions/object?rootId=spc-1&rel=x", "", versionsTestCookies(false), nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("typed 透传 status = %d, want 422", rec.Code)
	}
	if env := versionsTestEnvelope(t, rec); env.Code != "SCHEMA_INVALID" || len(env.Details) == 0 || env.Details["path"] != "x" {
		t.Fatalf("信封逐字漂移: %+v", env)
	}
}

func TestVersionsPreviewAuthorizationGate(t *testing.T) {
	f := newVersionsAPIFixture(t)
	f.authorizer.refuse = true
	body := `{"source":"backup","rootId":"spc-1","rel":"photos/a.txt","pointUid":"bpt-1","targetMode":"original"}`
	rec := f.do(t, "POST", "/api/v1/protection/versions/restore/preview", body, versionsTestCookies(true), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("授权拒绝 status = %d, want 403", rec.Code)
	}
	env := versionsTestEnvelope(t, rec)
	if env.Code != "PERMISSION_DENIED" {
		t.Fatalf("typed 拒绝漂移: %+v", env)
	}
	if f.surface.previewNo != 0 {
		t.Fatal("授权拒绝后域绝不被触达(结构性不旁路)")
	}
	if f.authorizer.lastPlan.TargetMode != "original" {
		t.Fatalf("授权问询携带完整计划: %+v", f.authorizer.lastPlan)
	}

	// 授权通过 → 计划逐字到域。
	f2 := newVersionsAPIFixture(t)
	body2 := `{"source":"backup","rootId":"spc-1","rel":"photos/a.txt","pointUid":"bpt-1","targetMode":"explicit","targetRootId":"spc-1","targetRel":"restored/a.txt"}`
	rec = f2.do(t, "POST", "/api/v1/protection/versions/restore/preview", body2, versionsTestCookies(true), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d: %s", rec.Code, rec.Body.String())
	}
	got := f2.surface.lastPrev.plan
	if got.Source != "backup" || got.TargetMode != "explicit" || got.TargetRel != "restored/a.txt" || got.Overwrite {
		t.Fatalf("计划逐字转发漂移: %+v", got)
	}
	var view ObjectRestorePreviewView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if view.Backup == nil || view.Snapshot != nil || !view.Original || view.Source != "backup" {
		t.Fatalf("preview 投影漂移: %+v", view)
	}
	if view.Backup.PlanKey != "rst-0123456789abcdef0123" || len(view.Backup.Coverage) != 2 {
		t.Fatalf("backup 预览字段漂移: %+v", view.Backup)
	}
}

func TestVersionsSubmitIdempotencyBinding(t *testing.T) {
	f := newVersionsAPIFixture(t)
	body := `{"source":"backup","rootId":"spc-1","rel":"photos/a.txt","pointUid":"bpt-1","targetMode":"original"}`

	// 缺席幂等键 428。
	rec := f.do(t, "POST", "/api/v1/protection/versions/restore", body, versionsTestCookies(true),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("缺席键 status = %d, want 428", rec.Code)
	}
	// 键预算 422。
	rec = f.do(t, "POST", "/api/v1/protection/versions/restore", body, versionsTestCookies(true),
		versionsTestKeyHeaders(strings.Repeat("k", 201)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("超预算键 status = %d, want 422", rec.Code)
	}
	// 提交 + 重放:同 key 语义同请求重放已录结局,绝不二次提交。
	rec = f.do(t, "POST", "/api/v1/protection/versions/restore", body, versionsTestCookies(true), versionsTestKeyHeaders("key-1"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit status = %d: %s", rec.Code, rec.Body.String())
	}
	var first ObjectRestoreSubmitView
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if first.Operation.Confirm != "NOT_REQUIRED" || first.Operation.Danger != "NORMAL" {
		t.Fatalf("backup 恢复 NORMAL/NOT_REQUIRED 形态漂移: %+v", first.Operation)
	}
	rec = f.do(t, "POST", "/api/v1/protection/versions/restore", body, versionsTestCookies(true), versionsTestKeyHeaders("key-1"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("replay status = %d", rec.Code)
	}
	var replay ObjectRestoreSubmitView
	if err := json.Unmarshal(rec.Body.Bytes(), &replay); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if replay.Operation.UID != first.Operation.UID {
		t.Fatalf("重放必须返回已录结局: %s vs %s", replay.Operation.UID, first.Operation.UID)
	}
	if f.surface.submitNo != 1 {
		t.Fatalf("重放后提交次数 = %d, want 1", f.surface.submitNo)
	}
	// 同 key 语义异请求 409。
	other := `{"source":"backup","rootId":"spc-1","rel":"photos/b.txt","pointUid":"bpt-1","targetMode":"original"}`
	rec = f.do(t, "POST", "/api/v1/protection/versions/restore", other, versionsTestCookies(true), versionsTestKeyHeaders("key-1"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("异请求 status = %d, want 409", rec.Code)
	}
	if env := versionsTestEnvelope(t, rec); env.Code != "IDEMPOTENCY_KEY_REUSED" {
		t.Fatalf("REUSED 信封漂移: %+v", env)
	}
}

func TestVersionsSubmitTypedPassthrough(t *testing.T) {
	f := newVersionsAPIFixture(t)
	f.surface.submitErr = errs.E(protection.CodeRestoreConflict,
		"restore target holds content at decided item paths; the run never overwrites (冲突 FAIL only): [a.txt]",
		"count", "1")
	body := `{"source":"backup","rootId":"spc-1","rel":"photos/a.txt","pointUid":"bpt-1","targetMode":"original"}`
	rec := f.do(t, "POST", "/api/v1/protection/versions/restore", body, versionsTestCookies(true), versionsTestKeyHeaders("key-9"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("typed 透传 status = %d, want 409", rec.Code)
	}
	env := versionsTestEnvelope(t, rec)
	if env.Code != "RESTORE_CONFLICT" || env.Details["count"] != "1" {
		t.Fatalf("域码信封零改写漂移: %+v", env)
	}
	// 失败不绑键:重试重新执行(账本无该 key 的已录结局)。
	if len(f.surface.ledger) != 0 {
		t.Fatalf("失败不得绑键: %v", f.surface.ledger)
	}
}

func TestVersionsStrictDecodeAndBudget(t *testing.T) {
	f := newVersionsAPIFixture(t)
	// unknown field 422。
	rec := f.do(t, "POST", "/api/v1/protection/versions/restore/preview",
		`{"source":"backup","bogus":1}`, versionsTestCookies(true), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field status = %d, want 422", rec.Code)
	}
	// 非 JSON Content-Type 415。
	rec = f.do(t, "POST", "/api/v1/protection/versions/restore/preview", `{}`,
		versionsTestCookies(true), map[string]string{"Content-Type": "text/plain"})
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("content-type status = %d, want 415", rec.Code)
	}
	// 预算 413。
	big := `{"source":"backup","filler":"` + strings.Repeat("x", 17<<10) + `"}`
	rec = f.do(t, "POST", "/api/v1/protection/versions/restore/preview", big,
		versionsTestCookies(true), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("预算 status = %d, want 413", rec.Code)
	}
}

func TestVersionsBehindCSRF(t *testing.T) {
	f := newVersionsAPIFixture(t)
	h := CSRFMiddleware(f.svc.Handler())
	body := `{"source":"backup","rootId":"spc-1","rel":"a.txt","pointUid":"bpt-1","targetMode":"original"}`

	do := func(cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/protection/versions/restore", strings.NewReader(body))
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

	rec := do(versionsTestCookies(false), versionsTestKeyHeaders("k"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("CSRF 门 status = %d, want 403", rec.Code)
	}
	if env := versionsTestEnvelope(t, rec); env.Message != "api: CSRF validation failed" {
		t.Fatalf("CSRF 拒绝信封漂移: %+v", env)
	}
	if f.surface.submitNo != 0 {
		t.Fatal("CSRF 拒绝后域绝不被触达")
	}
	// 双提交回显在位:同一请求带 CSRF 头照常受理。
	headers := versionsTestKeyHeaders("k")
	headers[CSRFHeaderName] = versionsTestCSRF
	rec = do(versionsTestCookies(true), headers)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("csrf echo submit status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
}

func TestVersionsRoutes405(t *testing.T) {
	f := newVersionsAPIFixture(t)
	for _, tc := range []struct{ method, path string }{
		{"POST", "/api/v1/protection/versions/sources"},
		{"POST", "/api/v1/protection/versions/object"},
		{"GET", "/api/v1/protection/versions/restore/preview"},
		{"GET", "/api/v1/protection/versions/restore"},
		{"DELETE", "/api/v1/protection/versions/restore"},
	} {
		rec := f.do(t, tc.method, tc.path, "{}", versionsTestCookies(true),
			map[string]string{"Content-Type": "application/json"})
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s: status = %d, want 405", tc.method, tc.path, rec.Code)
		}
	}
}

// 编译期钉:errless 的 surface 错误面必须有 errors 包兜底管道(INTERNAL
// 信封)。直接钉一次非 typed 错误的落点。
func TestVersionsInternalErrorEnvelope(t *testing.T) {
	f := newVersionsAPIFixture(t)
	f.surface.objectErr = errors.New("boom")
	rec := f.do(t, "GET", "/api/v1/protection/versions/object?rootId=spc-1&rel=a", "", versionsTestCookies(false), nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("非 typed 错误 status = %d, want 500", rec.Code)
	}
	if env := versionsTestEnvelope(t, rec); env.Code != "INTERNAL" {
		t.Fatalf("INTERNAL 信封漂移: %+v", env)
	}
}

// TestVersionsObjectReadGate 钉对象源读半环(naslo-1obz 收口):版本聚合
// 与恢复 preview/submit 的源内容读都过对象读门——拒绝是 typed
// PERMISSION_DENIED 逐字,域零接触,寻址逐字交给门;读门先于目标写门。
func TestVersionsObjectReadGate(t *testing.T) {
	f := newVersionsAPIFixture(t)

	// 版本聚合:读门拒绝 → 403 逐字,域零接触,寻址逐字。
	f.authorizer.refuseRead = true
	rec := f.do(t, "GET", "/api/v1/protection/versions/object?rootId=spc-1&rel=photos%2Fa.txt", "",
		versionsTestCookies(false), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("object read gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if env := versionsTestEnvelope(t, rec); env.Code != "PERMISSION_DENIED" ||
		env.Message != "versions-test: the object is not readable by the caller" {
		t.Fatalf("object read gate envelope = %v", env)
	}
	if f.surface.objectNo != 0 {
		t.Fatal("refused object aggregation must not reach the surface")
	}
	if f.authorizer.lastRead.usr != "usr-admin" || f.authorizer.lastRead.rootID != "spc-1" ||
		f.authorizer.lastRead.rel != "photos/a.txt" {
		t.Fatalf("read gate addressing = %+v", f.authorizer.lastRead)
	}
	f.authorizer.refuseRead = false

	// restore preview:读门在目标写门之前(源读拒绝 → 目标门零问询)。
	f.authorizer.refuseRead = true
	body := `{"source":"backup","rootId":"spc-1","rel":"photos/a.txt","pointUid":"bpt-1","targetMode":"original"}`
	rec = f.do(t, "POST", "/api/v1/protection/versions/restore/preview", body,
		versionsTestCookies(true), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("preview source gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if f.authorizer.calls != 0 {
		t.Fatal("source read gate must precede the target gate")
	}
	if f.surface.previewNo != 0 {
		t.Fatal("refused preview must not reach the surface")
	}
	f.authorizer.refuseRead = false

	// restore submit:读门放行 → 照常受理(源读 + 目标写两门齐过;
	// 门计数取增量)。
	readsBefore, targetsBefore := f.authorizer.readCalls, f.authorizer.calls
	rec = f.do(t, "POST", "/api/v1/protection/versions/restore", body,
		versionsTestCookies(true), versionsTestKeyHeaders("k-read"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("authorized submit status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	if f.authorizer.readCalls != readsBefore+1 || f.authorizer.calls != targetsBefore+1 {
		t.Fatalf("gate call delta = read %d / target %d, want 1/1",
			f.authorizer.readCalls-readsBefore, f.authorizer.calls-targetsBefore)
	}
}
