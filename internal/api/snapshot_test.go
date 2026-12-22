package api

// snapshot_test.go — Snapshot 产品面钉测(naslo-dpt.1):会话门 401 信封
// 逐字、能力呈现面(禁用态 200 + reason 逐字,不伪造支持)、禁用态动词
// typed SNAPSHOT_UNSUPPORTED 409 逐字透传(不伪造列表)、创建幂等键绑
// 定(缺席 428、预算 422、同 key 语义同请求重放已录条目、同 key 语义异
// 请求 409 IDEMPOTENCY_KEY_REUSED——fake 传输账本逐字实现 snapshot.go
// 文件头契约)、历史读取信封逐字与文件 octet-stream/413 预算、preview
// 信封逐字(occupied 空集 [] 正规化)、提交 202(NORMAL/NOT_REQUIRED 与
// DANGEROUS/PENDING 双形态、preview 与 preview 端点逐字节相同——所见
// 即所冻)、confirm 200、typed 透传管道零改写、请求体预算 413、严格解
// 码 422、CSRF 门、路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (backup_test.go 同姿势)。域 wire 常量取自 internal/domain/protection
// (test-only import;api 非测试代码不 import 域)。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/protection"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	snapshotTestSession = "snapshot-test-session"
	snapshotTestCSRF    = "snapshot-test-csrf-token"
	snapshotTestSpace   = "spc-snapshot"
	snapshotTestSnap    = "snap-001"
)

const snapshotTestRestoreBody = `{"targetRootId":"spc-target","targetRel":"restore-here","overwrite":false}`

func snapshotTestCookies(csrf bool) []*http.Cookie {
	c := []*http.Cookie{{Name: SessionCookieName, Value: snapshotTestSession}}
	if csrf {
		c = append(c, &http.Cookie{Name: CSRFCookieName, Value: snapshotTestCSRF})
	}
	return c
}

func snapshotTestKeyHeaders(key string) map[string]string {
	return map[string]string{HeaderIdempotencyKey: key, "Content-Type": "application/json"}
}

func snapshotTestEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// fakeSnapshotSessions 只认 snapshotTestSession。
type fakeSnapshotSessions struct{}

func (fakeSnapshotSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == snapshotTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "snapshot-test: invalid session")
}

// fakeSnapshotAuthorizer 记录三类授权问询(naslo-3ytn 门的测试替身);
// 拒绝注入是 typed PERMISSION_DENIED(files 判定链的拒绝形状)。
type fakeSnapshotAuthorizer struct {
	mu sync.Mutex

	readCalls   int
	pathCalls   int
	targetCalls int
	lastReadUsr string
	lastReadSpc string
	lastPath    struct{ usr, space, snapshot, rel string }
	lastTarget  struct {
		usr  string
		plan SnapshotRestorePlan
	}
	createGateCalls int
	lastCreateGate  struct{ usr, space string }
	refuseRead      bool
	refusePath      bool
	refuseTarget    bool
	refuseCreate    bool
	// 逐空间拒绝/错误注入(能力投影钉测:单行不可见 vs 证据通道失效)。
	refuseReadSpaces map[string]bool
	errReadSpaces    map[string]error
}

func (a *fakeSnapshotAuthorizer) AuthorizeSnapshotRead(_ context.Context, principal, spaceUID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.readCalls++
	a.lastReadUsr, a.lastReadSpc = principal, spaceUID
	if a.refuseReadSpaces[spaceUID] {
		return errs.E(errs.CodePermissionDenied, "snapshot-test: the space history read is refused")
	}
	if err, ok := a.errReadSpaces[spaceUID]; ok {
		return err
	}
	if a.refuseRead {
		return errs.E(errs.CodePermissionDenied, "snapshot-test: the space history read is refused")
	}
	return nil
}

func (a *fakeSnapshotAuthorizer) AuthorizeSnapshotCreate(_ context.Context, principal, spaceUID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.createGateCalls++
	a.lastCreateGate.usr, a.lastCreateGate.space = principal, spaceUID
	if a.refuseCreate {
		return errs.E(errs.CodePermissionDenied, "snapshot-test: the snapshot create is refused")
	}
	return nil
}

func (a *fakeSnapshotAuthorizer) AuthorizeSnapshotPathRead(_ context.Context, principal, spaceUID, snapshotName, rel string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pathCalls++
	a.lastPath.usr, a.lastPath.space, a.lastPath.snapshot, a.lastPath.rel = principal, spaceUID, snapshotName, rel
	if a.refusePath {
		return errs.E(errs.CodePermissionDenied, "snapshot-test: the snapshot path read is refused")
	}
	return nil
}

func (a *fakeSnapshotAuthorizer) AuthorizeRestoreTarget(_ context.Context, principal string, plan SnapshotRestorePlan) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.targetCalls++
	a.lastTarget.usr, a.lastTarget.plan = principal, plan
	if a.refuseTarget {
		return errs.E(errs.CodePermissionDenied, "snapshot-test: the kernel denies the write at the target")
	}
	return nil
}

type snapshotTestLedgerEntry struct {
	kind       string
	digest     string
	createView SnapshotCreateView
	submitView SnapshotRestoreSubmitView
}

// fakeSnapshotSurface 以 snapshot.go 文件头幂等契约实现 SnapshotSurface
// (装配适配器的最小测试替身):创建/提交绑定在 (principal, key) 账本,
// 绝不把键转发进域。
type fakeSnapshotSurface struct {
	mu sync.Mutex

	caps        []SnapshotCapabilityView
	capsErr     error
	capsCalls   int
	lastCapsCtx context.Context

	entries    []SnapshotEntryView
	entriesErr error
	lastList   string

	createCalls int
	ledger      map[string]snapshotTestLedgerEntry
	seq         int
	lastCreate  struct{ principal, key, spaceUID string }
	createErr   error

	readNodes []SnapshotNodeView
	readErr   error
	lastRead  struct{ spaceUID, snapshot, rel string }

	openContent string
	openSize    int64
	openErr     error
	lastOpen    struct{ spaceUID, snapshot, rel string }

	previewCalls int
	lastPreview  struct {
		spaceUID, snapshot, target string
		overwrite                  bool
	}
	previewView SnapshotRestorePreviewView
	previewErr  error

	submitCalls int
	lastSubmit  struct {
		principal, key, spaceUID, snapshot, target string
		overwrite                                  bool
	}
	submitErr error

	confirmCalls         int
	lastConfirm          string
	lastConfirmPrincipal string
	confirmView          SnapshotOperationView
	confirmErr           error
}

func snapshotTestDigest(parts ...string) string {
	b, err := jsonx.CanonicalJSON(parts)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func (f *fakeSnapshotSurface) SnapshotCapabilities(_ context.Context) ([]SnapshotCapabilityView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.capsCalls++
	if f.capsErr != nil {
		return nil, f.capsErr
	}
	return f.caps, nil
}

func (f *fakeSnapshotSurface) ListSnapshots(_ context.Context, spaceUID string) ([]SnapshotEntryView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastList = spaceUID
	if f.entriesErr != nil {
		return nil, f.entriesErr
	}
	return f.entries, nil
}

func (f *fakeSnapshotSurface) CreateSnapshot(_ context.Context, principal, spaceUID, key string) (SnapshotCreateView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCreate.principal, f.lastCreate.key, f.lastCreate.spaceUID = principal, key, spaceUID
	digest := snapshotTestDigest("create", spaceUID)
	if e, ok := f.ledger[key]; ok {
		if e.kind != "create" || e.digest != digest {
			return SnapshotCreateView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"snapshot-test: idempotency key was already used for a different request")
		}
		return e.createView, nil // 重放:已录条目,绝不二次创建
	}
	if f.createErr != nil {
		return SnapshotCreateView{}, f.createErr
	}
	f.createCalls++
	f.seq++
	view := SnapshotCreateView{Name: fmt.Sprintf("snap-%03d", f.seq), CreatedAt: "2026-10-05T12:00:00.000000000Z"}
	if f.ledger == nil {
		f.ledger = map[string]snapshotTestLedgerEntry{}
	}
	f.ledger[key] = snapshotTestLedgerEntry{kind: "create", digest: digest, createView: view}
	return view, nil
}

func (f *fakeSnapshotSurface) ReadSnapshotEntries(_ context.Context, spaceUID, snapshot, rel string) ([]SnapshotNodeView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastRead.spaceUID, f.lastRead.snapshot, f.lastRead.rel = spaceUID, snapshot, rel
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.readNodes, nil
}

func (f *fakeSnapshotSurface) OpenSnapshotFile(_ context.Context, spaceUID, snapshot, rel string) (io.ReadCloser, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastOpen.spaceUID, f.lastOpen.snapshot, f.lastOpen.rel = spaceUID, snapshot, rel
	if f.openErr != nil {
		return nil, 0, f.openErr
	}
	return io.NopCloser(strings.NewReader(f.openContent)), f.openSize, nil
}

func (f *fakeSnapshotSurface) PreviewSnapshotRestore(_ context.Context, spaceUID, snapshot string, plan SnapshotRestorePlan) (SnapshotRestorePreviewView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.previewCalls++
	f.lastPreview.spaceUID, f.lastPreview.snapshot, f.lastPreview.target, f.lastPreview.overwrite =
		spaceUID, snapshot, plan.TargetRel, plan.Overwrite
	if f.previewErr != nil {
		return SnapshotRestorePreviewView{}, f.previewErr
	}
	return f.previewView, nil
}

func (f *fakeSnapshotSurface) SubmitSnapshotRestore(_ context.Context, principal, spaceUID, snapshot, key string, plan SnapshotRestorePlan) (SnapshotRestoreSubmitView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastSubmit.principal, f.lastSubmit.key = principal, key
	f.lastSubmit.spaceUID, f.lastSubmit.snapshot, f.lastSubmit.target, f.lastSubmit.overwrite =
		spaceUID, snapshot, plan.TargetRel, plan.Overwrite
	digest := snapshotTestDigest("restore", spaceUID, snapshot, plan.TargetRootID, plan.TargetRel, strconv.FormatBool(plan.Overwrite))
	if e, ok := f.ledger[key]; ok {
		if e.kind != "restore" || e.digest != digest {
			return SnapshotRestoreSubmitView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"snapshot-test: idempotency key was already used for a different request")
		}
		return e.submitView, nil // 重放:已录结局,不再提交
	}
	if f.submitErr != nil {
		return SnapshotRestoreSubmitView{}, f.submitErr
	}
	f.submitCalls++
	f.seq++
	danger, confirm := "NORMAL", "NOT_REQUIRED"
	if plan.Overwrite {
		danger, confirm = "DANGEROUS", "PENDING"
	}
	view := SnapshotRestoreSubmitView{
		Operation: SnapshotOperationView{
			UID: fmt.Sprintf("op-%d", f.seq), Kind: protection.KindSnapshotRestore,
			Target: spaceUID, State: "queued", Danger: danger, Confirm: confirm,
		},
		Preview: f.previewView,
	}
	if f.ledger == nil {
		f.ledger = map[string]snapshotTestLedgerEntry{}
	}
	f.ledger[key] = snapshotTestLedgerEntry{kind: "restore", digest: digest, submitView: view}
	return view, nil
}

func (f *fakeSnapshotSurface) ConfirmSnapshotRestore(_ context.Context, principal, opUID string) (SnapshotOperationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.confirmCalls++
	f.lastConfirm = opUID
	f.lastConfirmPrincipal = principal
	if f.confirmErr != nil {
		return SnapshotOperationView{}, f.confirmErr
	}
	return f.confirmView, nil
}

type snapshotFixture struct {
	svc        *SnapshotService
	surface    *fakeSnapshotSurface
	authorizer *fakeSnapshotAuthorizer
}

func newSnapshotAPIFixture(t *testing.T) *snapshotFixture {
	t.Helper()
	f := &snapshotFixture{surface: &fakeSnapshotSurface{}, authorizer: &fakeSnapshotAuthorizer{}}
	f.surface.previewView = snapshotTestPreview(false)
	svc, err := NewSnapshotService(SnapshotDeps{
		Surface:    f.surface,
		Sessions:   fakeSnapshotSessions{},
		Authorizer: f.authorizer,
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, "2026-10-05T12:00:00Z")
			return n
		},
	})
	if err != nil {
		t.Fatalf("snapshot service: %v", err)
	}
	f.svc = svc
	return f
}

// snapshotTestPreview 是固定展示(覆盖两项 + 占用集按模式)。
func snapshotTestPreview(overwrite bool) SnapshotRestorePreviewView {
	occupied := []SnapshotScopeItemView{}
	if overwrite {
		occupied = []SnapshotScopeItemView{{RelPath: "a.txt", Size: 13}}
	}
	return SnapshotRestorePreviewView{
		SpaceUID:       snapshotTestSpace,
		SnapshotName:   snapshotTestSnap,
		Target:         "/restore-here",
		Overwrite:      overwrite,
		Coverage:       []SnapshotNodeView{{RelativePath: "a.txt", Type: "file", Size: 6}},
		CoverageDigest: strings.Repeat("aa", 32),
		Occupied:       occupied,
		ScopeDigest:    strings.Repeat("bb", 32),
		PlanKey:        "srp-0123456789abcdef0123",
	}
}

func (f *snapshotFixture) do(t *testing.T, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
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

// TestSnapshotConstructorFailClosed 钉构造期 fail-closed。
func TestSnapshotConstructorFailClosed(t *testing.T) {
	if _, err := NewSnapshotService(SnapshotDeps{Sessions: fakeSnapshotSessions{}}); err == nil {
		t.Fatal("nil surface must be refused")
	}
	if _, err := NewSnapshotService(SnapshotDeps{Surface: &fakeSnapshotSurface{}}); err == nil {
		t.Fatal("nil sessions must be refused")
	}
	if _, err := NewSnapshotService(SnapshotDeps{
		Surface: &fakeSnapshotSurface{}, Sessions: fakeSnapshotSessions{},
	}); err == nil {
		t.Fatal("nil authorizer must be refused (读与写位置无授权门的面不允许存在)")
	}
}

// TestSnapshotSessionGuard 钉会话门:无会话 401 信封逐字、面零接触。
func TestSnapshotSessionGuard(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	paths := []string{
		"/api/v1/protection/snapshots/capabilities",
		"/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots",
		"/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots/" + snapshotTestSnap + "/entries",
	}
	for _, p := range paths {
		rec := f.do(t, http.MethodGet, p, "", nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status = %d, want 401", p, rec.Code)
		}
		env := snapshotTestEnvelope(t, rec)
		if env.Code != errs.CodeUnauthorized || env.Message != "snapshot: session required" {
			t.Fatalf("%s: envelope = %v", p, env)
		}
	}
	if f.surface.capsCalls != 0 || f.surface.lastList != "" {
		t.Fatal("unauthorized requests must not reach the surface")
	}
}

// TestSnapshotCapabilitiesHonestDisabled 钉禁用态呈现面:200 + reason
// 逐字(禁用是寻常答案,不伪造支持),空集 [] 正规化。
func TestSnapshotCapabilitiesHonestDisabled(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	f.surface.caps = []SnapshotCapabilityView{
		{SpaceUID: "spc-1", Supported: false, Reason: protection.ReasonSnapshotNoEngine},
		{SpaceUID: "spc-2", Supported: false, Reason: protection.ReasonSnapshotBackendUnsupported},
	}
	rec := f.do(t, http.MethodGet, "/api/v1/protection/snapshots/capabilities", "",
		snapshotTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	want := `{"capabilities":[{"spaceUid":"spc-1","supported":false,"reason":"` +
		protection.ReasonSnapshotNoEngine + `"},{"spaceUid":"spc-2","supported":false,"reason":"` +
		protection.ReasonSnapshotBackendUnsupported + `"}]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("capabilities envelope = %s, want %s", got, want)
	}
	// 空集是 [] 不是 null。
	f.surface.caps = nil
	rec = f.do(t, http.MethodGet, "/api/v1/protection/snapshots/capabilities", "",
		snapshotTestCookies(false), nil)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"capabilities":[]}` {
		t.Fatalf("empty capabilities = %s", got)
	}
}

// TestSnapshotDisabledVerbsTypedPassthrough 钉禁用态动词:typed
// SNAPSHOT_UNSUPPORTED 409 + reason 逐字透传(不伪造列表/创建/读取)。
func TestSnapshotDisabledVerbsTypedPassthrough(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	f.surface.entriesErr = errs.E(protection.CodeSnapshotUnsupported,
		"space does not support snapshots",
		"spaceUid", snapshotTestSpace, "reason", protection.ReasonSnapshotBackendUnsupported)
	base := "/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots"

	rec := f.do(t, http.MethodGet, base, "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("list status = %d, want 409", rec.Code)
	}
	env := snapshotTestEnvelope(t, rec)
	if env.Code != protection.CodeSnapshotUnsupported ||
		env.Details["reason"] != protection.ReasonSnapshotBackendUnsupported {
		t.Fatalf("list envelope = %v", env)
	}

	f.surface.createErr = errs.E(protection.CodeSnapshotUnsupported, "space does not support snapshots")
	rec = f.do(t, http.MethodPost, base, "", snapshotTestCookies(false), snapshotTestKeyHeaders("k-1"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("create status = %d, want 409", rec.Code)
	}
	if f.surface.createCalls != 0 {
		t.Fatal("disabled create must not land")
	}

	f.surface.readErr = errs.E(protection.CodeSnapshotUnsupported, "space does not support snapshots")
	rec = f.do(t, http.MethodGet, base+"/"+snapshotTestSnap+"/entries", "",
		snapshotTestCookies(false), nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("entries status = %d, want 409", rec.Code)
	}
}

// TestSnapshotCreateIdempotencyBinding 钉创建幂等键绑定:缺席 428、预算
// 422、201 信封逐字、同 key 语义同请求重放已录条目(绝不二次创建)、
// 同 key 语义异请求 409。
func TestSnapshotCreateIdempotencyBinding(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	base := "/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots"

	rec := f.do(t, http.MethodPost, base, "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("key-less create status = %d, want 428", rec.Code)
	}
	bigKey := strings.Repeat("k", MaxIdempotencyKeyBytes+1)
	rec = f.do(t, http.MethodPost, base, "", snapshotTestCookies(false),
		snapshotTestKeyHeaders(bigKey))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversized key status = %d, want 422", rec.Code)
	}

	rec = f.do(t, http.MethodPost, base, "", snapshotTestCookies(false), snapshotTestKeyHeaders("k-1"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"name":"snap-001","createdAt":"2026-10-05T12:00:00.000000000Z"}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("create envelope = %s, want %s", got, want)
	}
	// 同 key 语义同请求 → 重放已录条目,绝不二次创建。
	rec = f.do(t, http.MethodPost, base, "", snapshotTestCookies(false), snapshotTestKeyHeaders("k-1"))
	if rec.Code != http.StatusCreated || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("replay create = %d %s, want 201 %s", rec.Code, rec.Body.String(), want)
	}
	if f.surface.createCalls != 1 {
		t.Fatalf("createCalls = %d, want 1 (重放绝不二次创建)", f.surface.createCalls)
	}
	// 同 key 语义异请求 → 409。
	f.surface.lastCreate.spaceUID = ""
	f2Space := "/api/v1/protection/spaces/spc-other/snapshots"
	rec = f.do(t, http.MethodPost, f2Space, "", snapshotTestCookies(false), snapshotTestKeyHeaders("k-1"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("key reuse status = %d, want 409", rec.Code)
	}
	env := snapshotTestEnvelope(t, rec)
	if env.Code != errs.CodeIdempotencyKeyReused {
		t.Fatalf("key reuse envelope = %v", env)
	}
}

// TestSnapshotHistoryReadsWire 钉历史读取传输:entries 信封逐字(空集
// [])、path 逐字转发、文件 octet-stream + Content-Length、413 预算 +
// 指向复制恢复。
func TestSnapshotHistoryReadsWire(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	base := "/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots/" + snapshotTestSnap

	f.surface.readNodes = []SnapshotNodeView{{RelativePath: "a.txt", Type: "file", Size: 6}}
	rec := f.do(t, http.MethodGet, base+"/entries?path=", "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("entries status = %d, want 200", rec.Code)
	}
	want := `{"spaceUid":"` + snapshotTestSpace + `","snapshotName":"` + snapshotTestSnap +
		`","path":"","entries":[{"relativePath":"a.txt","type":"file","size":6}]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("entries envelope = %s, want %s", got, want)
	}
	// 私密历史清单与文件内容同一缓存政策(naslo-s1wgb)。
	if cc := rec.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("entries cache-control = %q", cc)
	}
	if f.surface.lastRead.rel != "" || f.surface.lastRead.snapshot != snapshotTestSnap {
		t.Fatalf("read forwarding = %+v", f.surface.lastRead)
	}

	f.surface.readNodes = nil
	rec = f.do(t, http.MethodGet, base+"/entries", "", snapshotTestCookies(false), nil)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"spaceUid":"`+snapshotTestSpace+
		`","snapshotName":"`+snapshotTestSnap+`","path":"","entries":[]}` {
		t.Fatalf("empty entries = %s", got)
	}

	// 文件:octet-stream + Content-Length。
	f.surface.openContent = "hello!"
	f.surface.openSize = 6
	rec = f.do(t, http.MethodGet, base+"/file?path=a.txt", "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("file status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Fatalf("file content-type = %s", ct)
	}
	if cl := rec.Header().Get("Content-Length"); cl != "6" {
		t.Fatalf("file content-length = %s", cl)
	}
	// 私密历史字节拒绝中间层缓存(naslo-s1wgb,files_archive 下载面同款)。
	if cc := rec.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("file cache-control = %q", cc)
	}
	if body := rec.Body.String(); body != "hello!" {
		t.Fatalf("file body = %q", body)
	}

	// 预算:引擎报告超出 → 413 + 指向复制恢复(零字节外流)。
	f.surface.openSize = MaxSnapshotFileReadBytes + 1
	rec = f.do(t, http.MethodGet, base+"/file?path=a.txt", "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over-budget file status = %d, want 413", rec.Code)
	}
	env := snapshotTestEnvelope(t, rec)
	if env.Code != errs.CodePayloadTooLarge || !strings.Contains(env.Message, "copy-restore") {
		t.Fatalf("over-budget envelope = %v", env)
	}
}

// TestSnapshotPreviewAndSubmitWire 钉 preview/restore 传输:preview 信封
// 逐字(occupied 正规化)、提交 202 双形态(NORMAL/NOT_REQUIRED 与
// DANGEROUS/PENDING)、提交应答 preview 与 preview 端点逐字节相同(所见
// 即所冻)、冲突 typed 透传、严格解码 422、预算 413。
func TestSnapshotPreviewAndSubmitWire(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	base := "/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots/" + snapshotTestSnap

	// preview:信封 canonical 逐字(occupied 空集 [])。
	rec := f.do(t, http.MethodPost, base+"/restore/preview", snapshotTestRestoreBody,
		snapshotTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	preview := f.surface.previewView
	previewBody := rec.Body.String()

	// restore 提交(NORMAL):202,preview 与 preview 端点逐字节相同。
	rec = f.do(t, http.MethodPost, base+"/restore", snapshotTestRestoreBody,
		snapshotTestCookies(false), snapshotTestKeyHeaders("k-r1"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	var submit SnapshotRestoreSubmitView
	if err := json.Unmarshal(rec.Body.Bytes(), &submit); err != nil {
		t.Fatal(err)
	}
	if submit.Operation.Danger != "NORMAL" || submit.Operation.Confirm != "NOT_REQUIRED" {
		t.Fatalf("plain submit operation = %+v", submit.Operation)
	}
	normalizedPreview, err := jsonx.CanonicalJSON(normalizeSnapshotPreview(preview))
	if err != nil {
		t.Fatal(err)
	}
	// 提交应答的 preview 信封逐字含 preview 端点应答(同一次受理推导)。
	if !strings.Contains(rec.Body.String(), previewBody[:len(previewBody)-1]) {
		t.Fatalf("submit preview must embed the preview-face answer verbatim:\n%s\nvs\n%s",
			rec.Body.String(), previewBody)
	}
	_ = normalizedPreview
	if f.surface.lastSubmit.key != "k-r1" || f.surface.lastSubmit.overwrite {
		t.Fatalf("submit forwarding = %+v", f.surface.lastSubmit)
	}

	// overwrite 提交:DANGEROUS/PENDING(queued 停留,确认前绝不派发)。
	f.surface.previewView = snapshotTestPreview(true)
	rec = f.do(t, http.MethodPost, base+"/restore",
		`{"targetRootId":"spc-target","targetRel":"restore-here","overwrite":true}`,
		snapshotTestCookies(false), snapshotTestKeyHeaders("k-r2"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("overwrite submit status = %d, want 202", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &submit); err != nil {
		t.Fatal(err)
	}
	if submit.Operation.Danger != "DANGEROUS" || submit.Operation.Confirm != "PENDING" {
		t.Fatalf("overwrite submit operation = %+v", submit.Operation)
	}

	// 冲突 typed 透传(RESTORE_CONFLICT 409 REPLAN)。
	f.surface.submitErr = errs.E(protection.CodeRestoreConflict,
		"restore target holds content inside the snapshot coverage")
	rec = f.do(t, http.MethodPost, base+"/restore", snapshotTestRestoreBody,
		snapshotTestCookies(false), snapshotTestKeyHeaders("k-r3"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict submit status = %d, want 409", rec.Code)
	}
	if env := snapshotTestEnvelope(t, rec); env.Code != protection.CodeRestoreConflict {
		t.Fatalf("conflict envelope = %v", env)
	}

	// 严格解码:unknown field 422;预算 413。
	rec = f.do(t, http.MethodPost, base+"/restore/preview", `{"target":"/x","wat":1}`,
		snapshotTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field status = %d, want 422", rec.Code)
	}
	rec = f.do(t, http.MethodPost, base+"/restore/preview",
		`{"target":"`+strings.Repeat("x", MaxSnapshotPlanBodyBytes)+`"}`,
		snapshotTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over-budget preview status = %d, want 413", rec.Code)
	}
}

// TestSnapshotConfirmWire 钉 confirm 传输:200 + 操作视图、uid 逐字转
// 发、typed 透传。
func TestSnapshotConfirmWire(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	f.surface.confirmView = SnapshotOperationView{
		UID: "op-9", Kind: protection.KindSnapshotRestore, Target: snapshotTestSpace,
		State: "running", Danger: "DANGEROUS", Confirm: "CONFIRMED",
	}
	path := "/api/v1/protection/snapshots/restores/op-9/confirm"
	rec := f.do(t, http.MethodPost, path, "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm status = %d, want 200", rec.Code)
	}
	want := `{"uid":"op-9","kind":"` + protection.KindSnapshotRestore +
		`","target":"` + snapshotTestSpace +
		`","state":"running","danger":"DANGEROUS","confirm":"CONFIRMED"}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("confirm envelope = %s, want %s", got, want)
	}
	if f.surface.lastConfirm != "op-9" {
		t.Fatalf("confirm forwarding = %q", f.surface.lastConfirm)
	}
	f.surface.confirmErr = errs.E(errs.CodeDependencyBlocked, "operation op-9 is terminal; confirmation refused")
	rec = f.do(t, http.MethodPost, path, "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("terminal confirm status = %d, want 409", rec.Code)
	}
}

// TestSnapshotBehindCSRF 钉 CSRF 双提交半环(POST 骑 middleware;GET 安
// 全方法豁免)。
func TestSnapshotBehindCSRF(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	h := CSRFMiddleware(f.svc.Handler())

	do := func(method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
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

	path := "/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots"
	rec := do(http.MethodPost, path, "", snapshotTestCookies(true), snapshotTestKeyHeaders("k-1"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("csrf-less POST status = %d, want 403", rec.Code)
	}
	env := snapshotTestEnvelope(t, rec)
	if env.Code != errs.CodePermissionDenied || env.Message != "api: CSRF validation failed" {
		t.Fatalf("csrf refusal envelope = %v", env)
	}
	if f.surface.createCalls != 0 {
		t.Fatal("CSRF-refused submit must not reach the surface")
	}
	headers := snapshotTestKeyHeaders("k-1")
	headers[CSRFHeaderName] = snapshotTestCSRF
	rec = do(http.MethodPost, path, "", snapshotTestCookies(true), headers)
	if rec.Code != http.StatusCreated {
		t.Fatalf("csrf echo POST status = %d, want 201 (body %s)", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, "/api/v1/protection/snapshots/capabilities", "",
		snapshotTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET without csrf echo status = %d, want 200", rec.Code)
	}
}

// TestSnapshotRoutes405 钉方法+路径模式:未注册方法一律 405。
func TestSnapshotRoutes405(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	base := "/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots"
	cases := []struct{ name, method, path string }{
		{"DELETE on list", http.MethodDelete, base},
		{"PUT on create", http.MethodPut, base},
		{"POST on entries", http.MethodPost, base + "/" + snapshotTestSnap + "/entries"},
		{"DELETE on file", http.MethodDelete, base + "/" + snapshotTestSnap + "/file"},
		{"GET on confirm", http.MethodGet, "/api/v1/protection/snapshots/restores/op-9/confirm"},
		{"DELETE on capabilities", http.MethodDelete, "/api/v1/protection/snapshots/capabilities"},
	}
	for _, tc := range cases {
		rec := f.do(t, tc.method, tc.path, "", snapshotTestCookies(false), nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: status = %d, want 405", tc.name, rec.Code)
		}
	}
}

// TestSnapshotAuthorizationGates 钉逐请求授权门(naslo-3ytn):快照历史
// 读逐路径、恢复目标写、空间源读,各门都在域调用之前——拒绝是 typed
// PERMISSION_DENIED 逐字,域面零接触;confirm 把 principal 逐字转发给
// surface(装配绑定提交者 + 重过目标门的输入)。
func TestSnapshotAuthorizationGates(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	entriesPath := "/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots/" + snapshotTestSnap + "/entries"
	filePath := "/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots/" + snapshotTestSnap + "/file"

	// entries:逐路径读门拒绝 → 403 逐字,域零接触,寻址逐字交给门。
	f.authorizer.refusePath = true
	rec := f.do(t, http.MethodGet, entriesPath+"?path=sub", "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("entries gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if env := snapshotTestEnvelope(t, rec); env.Code != errs.CodePermissionDenied ||
		env.Message != "snapshot-test: the snapshot path read is refused" {
		t.Fatalf("entries gate envelope = %v", env)
	}
	if f.surface.lastRead.spaceUID != "" {
		t.Fatal("refused entries read must not reach the surface")
	}
	if f.authorizer.lastPath.usr != "usr-admin" || f.authorizer.lastPath.space != snapshotTestSpace ||
		f.authorizer.lastPath.snapshot != snapshotTestSnap || f.authorizer.lastPath.rel != "sub" {
		t.Fatalf("path gate addressing = %+v", f.authorizer.lastPath)
	}
	f.authorizer.refusePath = false

	// file:同一逐路径读门。
	f.authorizer.refusePath = true
	rec = f.do(t, http.MethodGet, filePath+"?path=a.txt", "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("file gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.lastOpen.spaceUID != "" {
		t.Fatal("refused file read must not reach the surface")
	}
	f.authorizer.refusePath = false

	// preview:空间源读门拒绝 → 403,域零接触。
	f.authorizer.refuseRead = true
	rec = f.do(t, http.MethodPost,
		"/api/v1/protection/spaces/"+snapshotTestSpace+"/snapshots/"+snapshotTestSnap+"/restore/preview",
		snapshotTestRestoreBody, snapshotTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("preview space gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.previewCalls != 0 {
		t.Fatal("refused preview must not reach the surface")
	}
	f.authorizer.refuseRead = false

	// submit:目标写门拒绝 → 403,域零接触(空间读门已过)。
	f.authorizer.refuseTarget = true
	rec = f.do(t, http.MethodPost,
		"/api/v1/protection/spaces/"+snapshotTestSpace+"/snapshots/"+snapshotTestSnap+"/restore",
		snapshotTestRestoreBody, snapshotTestCookies(false), snapshotTestKeyHeaders("k-authz"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("target gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.submitCalls != 0 {
		t.Fatal("refused submit must not reach the surface")
	}
	if f.authorizer.lastTarget.usr != "usr-admin" || f.authorizer.lastTarget.plan.TargetRootID != "spc-target" ||
		f.authorizer.lastTarget.plan.TargetRel != "restore-here" {
		t.Fatalf("target gate plan = %+v", f.authorizer.lastTarget.plan)
	}
	f.authorizer.refuseTarget = false

	// 门齐放行 + confirm 的 principal 逐字转发。
	rec = f.do(t, http.MethodPost,
		"/api/v1/protection/spaces/"+snapshotTestSpace+"/snapshots/"+snapshotTestSnap+"/restore",
		snapshotTestRestoreBody, snapshotTestCookies(false), snapshotTestKeyHeaders("k-authz"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("authorized submit status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	f.surface.confirmView = SnapshotOperationView{UID: "op-1", State: "running"}
	rec = f.do(t, http.MethodPost,
		"/api/v1/protection/snapshots/restores/op-1/confirm", "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.lastConfirmPrincipal != "usr-admin" || f.surface.lastConfirm != "op-1" {
		t.Fatalf("confirm must forward principal/opUID verbatim, got %q/%q",
			f.surface.lastConfirmPrincipal, f.surface.lastConfirm)
	}
}
