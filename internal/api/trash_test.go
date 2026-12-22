package api

// trash_test.go — 回收站面钉测(naslo-4hs/naslo-6xg):会话门 401 信封
// 逐字、候选列表/入站提交/恢复/策略/清空操作视图信封逐字(canonical
// JSON 全文、空集是 [])、清空幂等键绑定(缺席 428 域面零接触、预算
// 422、同 key 同决策集重放已录操作行、同 key 漂移决策集
// IDEMPOTENCY_KEY_REUSED——fake 账本逐字实现 operation.Store.Create 的
// 判定语义)、域 typed 拒绝逐字透传(TRASH_NOT_ACTIVE/TRASH_UNSETTLED
// 真实流;TRASH_DRIFT/TRASH_DISABLED 钉透传管道对域码零改写;入站另钉
// MOUNT_BOUNDARY/源缺席 NOT_FOUND)、D-13 空回收站拒绝、确认幂等与
// runner 拒绝词汇、请求体预算 413、严格解码 422、CSRF 门(POST 骑
// middleware)、路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (sync_test.go 同姿势)。域 wire 码常量取自 internal/domain/files
// (files_test.go 同款 test-only import;api 非测试代码不 import 域)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	trashTestSession = "trash-test-session"
	trashTestCSRF    = "trash-test-csrf-token"
	// 预置的确认面特殊操作行:终态行与 NORMAL 行(各 refusing 词汇腿)。
	trashTestOpTerminal = "op-cancelled"
	trashTestOpNormal   = "op-normal"
)

// fakeTrashSessions 只认 trashTestSession。
type fakeTrashSessions struct{}

func (fakeTrashSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == trashTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "trash-test: invalid session")
}

// trashTestLedgerEntry 是 fake 账本的一行:决策集 digest + 已录操作行
// (operation.Store.Create 的行形状:同 key 同 digest → 重放,异 digest
// → IDEMPOTENCY_KEY_REUSED)。
type trashTestLedgerEntry struct {
	decisionDigest string
	view           TrashPurgeView
}

// fakeTrashSurface 以 operation.Store.Create / runner.Confirm 的判定语义
// 实现 TrashSurface(装配适配器的最小测试替身)。
type fakeTrashSurface struct {
	mu sync.Mutex

	candidates              []TrashCandidateView
	candidatesErr           error
	lastCandidatesPrincipal string // naslo-jalr:会话主体逐字到达 Surface 的钉

	folders              []FolderView
	foldersErr           error
	foldersCalls         int
	lastFoldersPrincipal string // naslo-atbqu:会话主体逐字到达 Surface 的钉
	lastFoldersRootID    string

	submitEntryCalls int
	lastSubmitEntry  [4]string // principal, folderUID, rootID, path
	submitEntryErr   error

	restoreCalls   int
	lastPrincipal  string
	lastRestoreUID string
	restoreView    TrashEntryView
	restoreErr     error

	enableCalls  int
	lastEnable   [4]string // actor, folderUID, spaceUID, anchorRel
	enableErr    error
	disableCalls int
	lastDisable  [2]string // actor, folderUID
	disableErr   error

	// purge 提交账本:setVersion 变化模拟决策集漂移(新对象进站)。
	ledger              map[string]trashTestLedgerEntry
	confirmOps          map[string]TrashPurgeView
	setVersion          int
	submitCalls         int
	lastSubmitKey       string
	lastSubmitPrincipal string
	submitErr           error

	confirmCalls     int
	lastConfirmUID   string
	lastConfirmActor string
	confirmErr       error

	// 批量入站(naslo-7wqby):转发参数逐字可钉的测试替身腿。
	batchCalls         int
	lastBatchPrincipal string
	lastBatchFolder    string
	lastBatchRoot      string
	lastBatchPaths     []string
	lastBatchKey       string
	batchErr           error
}

func (f *fakeTrashSurface) ExpiryCandidates(_ context.Context, principal string) ([]TrashCandidateView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCandidatesPrincipal = principal
	if f.candidatesErr != nil {
		return nil, f.candidatesErr
	}
	return f.candidates, nil
}

// ActiveEntries 是列表面的测试投影(naslo-5ms8):回预置条目并钉住会话
// 主体逐字到达 Surface。
func (f *fakeTrashSurface) ActiveEntries(_ context.Context, principal string) ([]TrashEntryView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCandidatesPrincipal = principal
	if f.candidatesErr != nil {
		return nil, f.candidatesErr
	}
	out := make([]TrashEntryView, 0, len(f.candidates))
	for _, c := range f.candidates {
		out = append(out, TrashEntryView{
			UID: c.UID, FolderUID: c.FolderUID, RootID: c.RootID,
			Principal: principal, OriginRel: c.OriginRel, State: files.TrashActive,
			DeletedAt: c.DeletedAt, RetentionUntil: c.RetentionUntil,
		})
	}
	return out, nil
}

// TrashFolders 是 folder 解析读的测试投影(naslo-atbqu):回预置清单并钉
// 住会话主体与 rootId 逐字到达 Surface。
func (f *fakeTrashSurface) TrashFolders(_ context.Context, principal, rootID string) ([]FolderView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.foldersCalls++
	f.lastFoldersPrincipal, f.lastFoldersRootID = principal, rootID
	if f.foldersErr != nil {
		return nil, f.foldersErr
	}
	return f.folders, nil
}

// Submit 以域 SubmitTrash 的成功形状回 ACTIVE 入站行(principal 逐字回
// 显:装配适配器把 TrashRequest.Principal 搬进视图)。
func (f *fakeTrashSurface) Submit(_ context.Context, principal, folderUID, rootID, path string) (TrashEntryView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submitEntryCalls++
	f.lastSubmitEntry = [4]string{principal, folderUID, rootID, path}
	if f.submitEntryErr != nil {
		return TrashEntryView{}, f.submitEntryErr
	}
	return TrashEntryView{
		UID:            "tr-new",
		FolderUID:      folderUID,
		RootID:         rootID,
		Principal:      principal,
		OriginRel:      path,
		State:          files.TrashActive,
		DeletedAt:      "2026-10-05T12:00:00.000000000Z",
		RetentionUntil: "2026-11-04T12:00:00.000000000Z",
		UpdatedAt:      "2026-10-05T12:00:00.000000000Z",
	}, nil
}

func (f *fakeTrashSurface) Restore(_ context.Context, principal, uid string) (TrashEntryView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restoreCalls++
	f.lastPrincipal, f.lastRestoreUID = principal, uid
	if f.restoreErr != nil {
		return TrashEntryView{}, f.restoreErr
	}
	return TrashEntryView{
		UID:            uid,
		FolderUID:      "fol-1",
		RootID:         "sp1",
		Principal:      principal,
		OriginRel:      "docs/a.txt",
		State:          files.TrashRestored,
		DeletedAt:      "2026-09-05T08:00:00.000000000Z",
		RetentionUntil: "2026-10-05T08:00:00.000000000Z",
		UpdatedAt:      "2026-10-05T12:00:00.000000000Z",
	}, nil
}

func (f *fakeTrashSurface) EnablePolicy(_ context.Context, actor, folderUID, spaceUID, anchorRel string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enableCalls++
	f.lastEnable = [4]string{actor, folderUID, spaceUID, anchorRel}
	return f.enableErr
}

func (f *fakeTrashSurface) DisablePolicy(_ context.Context, actor, folderUID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disableCalls++
	f.lastDisable = [2]string{actor, folderUID}
	return f.disableErr
}

// trashTestDecisionSet 是 fake 的冻结决策集;setVersion>0 表示确认后有
// 新对象进站(digest 漂移的异请求腿)。
func (f *fakeTrashSurface) trashTestDecisionSet() []string {
	set := []string{"tr-1", "tr-2"}
	if f.setVersion > 0 {
		set = append(set, "tr-3-newcomer")
	}
	return set
}

func (f *fakeTrashSurface) trashTestDigest() string {
	b, err := jsonx.CanonicalJSON(f.trashTestDecisionSet())
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (f *fakeTrashSurface) SubmitPurge(_ context.Context, principal, key string) (TrashPurgeView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastSubmitPrincipal, f.lastSubmitKey = principal, key
	digest := f.trashTestDigest()
	if e, ok := f.ledger[key]; ok {
		if e.decisionDigest != digest {
			return TrashPurgeView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"trash-test: idempotency key was already used for a different purge decision set")
		}
		return e.view, nil // 重放:已录操作行,不再提交
	}
	if f.submitErr != nil {
		return TrashPurgeView{}, f.submitErr
	}
	f.submitCalls++
	view := TrashPurgeView{
		UID:     fmt.Sprintf("op-%d", f.submitCalls),
		Kind:    "files.trash.purge",
		Target:  "files/trash/purge",
		State:   "queued",
		Danger:  "DANGEROUS",
		Confirm: "PENDING",
	}
	if f.ledger == nil {
		f.ledger = map[string]trashTestLedgerEntry{}
	}
	f.ledger[key] = trashTestLedgerEntry{decisionDigest: digest, view: view}
	if f.confirmOps == nil {
		f.confirmOps = map[string]TrashPurgeView{}
	}
	f.confirmOps[view.UID] = view
	return view, nil
}

// ConfirmPurge 以 runner.Confirm 的拒绝词汇实现:终态行
// DEPENDENCY_BLOCKED、NORMAL 行 SCHEMA_INVALID、未知 uid NOT_FOUND、
// 已确认行幂等重放同答。
func (f *fakeTrashSurface) ConfirmPurge(_ context.Context, actor, uid string) (TrashPurgeView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.confirmCalls++
	f.lastConfirmActor = actor
	f.lastConfirmUID = uid
	op, ok := f.confirmOps[uid]
	if !ok {
		if f.confirmErr != nil {
			return TrashPurgeView{}, f.confirmErr
		}
		return TrashPurgeView{}, errs.E(errs.CodeNotFound, "operation "+uid+" not found")
	}
	switch uid {
	case trashTestOpTerminal:
		return TrashPurgeView{}, errs.E(errs.CodeDependencyBlocked,
			"operation "+uid+" is terminal (cancelled); confirmation refused")
	case trashTestOpNormal:
		return TrashPurgeView{}, errs.E(errs.CodeSchemaInvalid,
			"operation "+uid+" is NORMAL; confirmation does not apply")
	}
	op.Confirm = "CONFIRMED"
	f.confirmOps[uid] = op
	return op, nil
}

type trashFixture struct {
	svc     *TrashService
	surface *fakeTrashSurface
}

func newTrashFixture(t *testing.T) *trashFixture {
	t.Helper()
	f := &trashFixture{surface: &fakeTrashSurface{}}
	svc, err := NewTrashService(TrashDeps{
		Surface:         f.surface,
		Sessions:        fakeTrashSessions{},
		Authorize:       func(SessionPrincipal) error { return nil }, // 角色门放行(naslo-t80 钉测另设)
		PolicyAuthorize: func(SessionPrincipal) error { return nil }, // 策略门放行(naslo-7pn 钉测另设)
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, "2026-10-05T12:00:00Z")
			return n
		},
	})
	if err != nil {
		t.Fatalf("trash service: %v", err)
	}
	f.svc = svc
	return f
}

// trashDo 是本文件的请求助手:带 cookies 与手工头。
func (f *trashFixture) trashDo(t *testing.T, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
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

func trashTestCookies(csrf bool) []*http.Cookie {
	c := []*http.Cookie{{Name: SessionCookieName, Value: trashTestSession}}
	if csrf {
		c = append(c, &http.Cookie{Name: CSRFCookieName, Value: trashTestCSRF})
	}
	return c
}

func trashTestEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// trashTestSameDetails 是信封 details 的整表比较(逐字钉 details 键值;
// 两侧皆空——含 nil 对空表——也算同)。
func trashTestSameDetails(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// trashTestPurgeHeaders 是带 Content-Type 的幂等键头集(提交端点无请求
// 体,头仍逐字转发)。
func trashTestPurgeHeaders(key string) map[string]string {
	return map[string]string{HeaderIdempotencyKey: key, "Content-Type": "application/json"}
}

// seedTerminalOps 预置确认面的终态行与 NORMAL 行。
func (f *fakeTrashSurface) seedTerminalOps() {
	f.confirmOps = map[string]TrashPurgeView{
		trashTestOpTerminal: {UID: trashTestOpTerminal, Kind: "files.trash.purge",
			Target: "files/trash/purge", State: "cancelled", Danger: "DANGEROUS", Confirm: "PENDING"},
		trashTestOpNormal: {UID: trashTestOpNormal, Kind: "files.batch",
			Target: "files/batch", State: "queued", Danger: "NORMAL", Confirm: "NOT_REQUIRED"},
	}
}

// TestTrashRequiresSession 钉会话门:无 cookie → 401 信封逐字(全部七
// 端点);无效会话 → 解析器的 typed 401 逐字透传。
func TestTrashRequiresSession(t *testing.T) {
	f := newTrashFixture(t)

	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
		keys   map[string]string
	}{
		{"candidates", http.MethodGet, "/api/v1/files/trash/candidates", "", nil},
		{"trash folders", http.MethodGet, "/api/v1/files/trash/folders?rootId=sp1", "", nil},
		{"trash submit", http.MethodPost, "/api/v1/files/trash/submit", `{"folderUid":"fol-1","rootId":"sp1","path":"docs/a.txt"}`, nil},
		{"restore", http.MethodPost, "/api/v1/files/trash/tr-1/restore", "", nil},
		{"enable policy", http.MethodPut, "/api/v1/files/trash/policies/fol-1", `{"spaceUid":"sp-1"}`, nil},
		{"disable policy", http.MethodDelete, "/api/v1/files/trash/policies/fol-1", "", nil},
		{"purge submit", http.MethodPost, "/api/v1/files/trash/purge", "", map[string]string{HeaderIdempotencyKey: "k-1"}},
		{"purge confirm", http.MethodPost, "/api/v1/files/trash/purge/op-1/confirm", "", nil},
	} {
		rec := f.trashDo(t, tc.method, tc.path, tc.body, nil, tc.keys)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: no-session status = %d, want 401 (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		env := trashTestEnvelope(t, rec)
		if env.Code != errs.CodeUnauthorized || env.Message != "trash: session required" {
			t.Fatalf("%s: envelope = %v/%v, want UNAUTHORIZED verbatim", tc.name, env.Code, env.Message)
		}
	}

	// 无效会话:typed 拒绝逐字透传。
	rec := f.trashDo(t, http.MethodGet, "/api/v1/files/trash/candidates", "",
		[]*http.Cookie{{Name: SessionCookieName, Value: "bogus"}}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid session status = %d, want 401", rec.Code)
	}
	if env := trashTestEnvelope(t, rec); env.Message != "trash-test: invalid session" {
		t.Fatalf("invalid session message = %q, want verbatim passthrough", env.Message)
	}
}

// TestTrashListCandidatesEnvelopeVerbatim 钉候选列表:canonical JSON 全
// 文(域 ExpiryCandidate 的逐字段镜像)、空集是 [] 不是 null、typed 拒
// 绝逐字透传。
func TestTrashListCandidatesEnvelopeVerbatim(t *testing.T) {
	f := newTrashFixture(t)
	f.surface.candidates = []TrashCandidateView{{
		UID: "tr-1", FolderUID: "fol-1", RootID: "sp1", OriginRel: "docs/a.txt",
		DeletedAt: "2026-09-05T08:00:00.000000000Z", RetentionUntil: "2026-10-05T08:00:00.000000000Z",
	}}
	rec := f.trashDo(t, http.MethodGet, "/api/v1/files/trash/candidates", "", trashTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"candidates":[{"uid":"tr-1","folderUid":"fol-1","rootId":"sp1","originRel":"docs/a.txt",` +
		`"deletedAt":"2026-09-05T08:00:00.000000000Z","retentionUntil":"2026-10-05T08:00:00.000000000Z"}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("candidates body =\n%s\nwant\n%s", got, want)
	}
	// naslo-jalr:会话主体逐字到达 Surface(判定在装配,身份绝不在 wire 上)。
	if got := f.surface.lastCandidatesPrincipal; got != "usr-admin" {
		t.Fatalf("candidates principal = %q, want the session subject verbatim", got)
	}

	// 空集:candidates 是 [],不是 null。
	f.surface.candidates = nil
	rec = f.trashDo(t, http.MethodGet, "/api/v1/files/trash/candidates", "", trashTestCookies(false), nil)
	if got := rec.Body.String(); got != `{"candidates":[]}` {
		t.Fatalf("empty candidates body = %s", got)
	}

	// typed 拒绝逐字透传。
	f.surface.candidatesErr = errs.E(errs.CodeNotFound, "trash-test: ledger unreadable")
	rec = f.trashDo(t, http.MethodGet, "/api/v1/files/trash/candidates", "", trashTestCookies(false), nil)
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("typed refusal status = %d, want %d", rec.Code, errs.CodeNotFound.HTTPStatus())
	}
	if env := trashTestEnvelope(t, rec); env.Message != "trash-test: ledger unreadable" {
		t.Fatalf("typed refusal envelope = %v", env)
	}
}

// TestTrashListEntriesEnvelopeVerbatim 钉列表面(naslo-5ms8):200 信封
// 逐字(账本行的客户端投影,ACTIVE)、principal 只取会话、空集 [] 不是
// null、typed 拒绝逐字透传。
func TestTrashListEntriesEnvelopeVerbatim(t *testing.T) {
	f := newTrashFixture(t)
	f.surface.candidates = []TrashCandidateView{{
		UID: "tr-1", FolderUID: "fol-1", RootID: "sp1", OriginRel: "docs/a.txt",
		DeletedAt: "2026-09-05T08:00:00.000000000Z", RetentionUntil: "2026-10-05T08:00:00.000000000Z",
	}}
	rec := f.trashDo(t, http.MethodGet, "/api/v1/files/trash/entries", "", trashTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("entries status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"entries":[{"uid":"tr-1","folderUid":"fol-1","rootId":"sp1","principal":"usr-admin",` +
		`"originRel":"docs/a.txt","state":"ACTIVE","deletedAt":"2026-09-05T08:00:00.000000000Z",` +
		`"retentionUntil":"2026-10-05T08:00:00.000000000Z"}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("entries body =\n%s\nwant\n%s", got, want)
	}
	if got := f.surface.lastCandidatesPrincipal; got != "usr-admin" {
		t.Fatalf("entries principal = %q, want the session subject verbatim", got)
	}

	f.surface.candidates = nil
	rec = f.trashDo(t, http.MethodGet, "/api/v1/files/trash/entries", "", trashTestCookies(false), nil)
	if got := rec.Body.String(); got != `{"entries":[]}` {
		t.Fatalf("empty entries body = %s", got)
	}

	f.surface.candidatesErr = errs.E(errs.CodeNotFound, "trash-test: ledger unreadable")
	rec = f.trashDo(t, http.MethodGet, "/api/v1/files/trash/entries", "", trashTestCookies(false), nil)
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("typed refusal status = %d, want %d", rec.Code, errs.CodeNotFound.HTTPStatus())
	}
}

// TestTrashListFoldersEnvelopeVerbatim 钉 folder 解析读(naslo-atbqu,
// 35lga 裁决票 A):200 信封与 roots/{uid}/folders 条目投影同形逐字
// (FolderView 全字段)、principal/rootId 逐字转发、rootId 缺席 422 形
// 状门逐字(域面零接触)、空集 [] 不是 null、typed 拒绝逐字透传
// (PERMISSION_DENIED 存在而未授权 / NOT_FOUND 空间缺席——装配
// AuthorizeStorageRW 拒绝族原词)。
func TestTrashListFoldersEnvelopeVerbatim(t *testing.T) {
	f := newTrashFixture(t)
	f.surface.folders = []FolderView{{
		UID: "shf-1", RootUID: "spc-1", Name: "docs", Path: "docs",
		ReadOnly: true, ProtocolHidden: false, UIHidden: false,
		EntityVersion: 3,
		CreatedAt:     "2026-10-05T08:00:00.000000000Z",
		UpdatedAt:     "2026-10-05T09:00:00.000000000Z",
	}}
	rec := f.trashDo(t, http.MethodGet, "/api/v1/files/trash/folders?rootId=spc-1", "", trashTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("trash folders status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"folders":[{"uid":"shf-1","rootUid":"spc-1","name":"docs","path":"docs",` +
		`"readOnly":true,"protocolHidden":false,"uiHidden":false,"entityVersion":3,` +
		`"createdAt":"2026-10-05T08:00:00.000000000Z","updatedAt":"2026-10-05T09:00:00.000000000Z"}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("trash folders body =\n%s\nwant\n%s", got, want)
	}
	if got := f.surface.lastFoldersPrincipal; got != "usr-admin" {
		t.Fatalf("trash folders principal = %q, want the session subject verbatim", got)
	}
	if got := f.surface.lastFoldersRootID; got != "spc-1" {
		t.Fatalf("trash folders rootId = %q, want the query parameter verbatim", got)
	}

	// 空集:folders 是 [],不是 null(该空间没有任何启用回收站的目录是
	// 诚实答案,不是错误)。
	f.surface.folders = nil
	rec = f.trashDo(t, http.MethodGet, "/api/v1/files/trash/folders?rootId=spc-1", "", trashTestCookies(false), nil)
	if got := rec.Body.String(); got != `{"folders":[]}` {
		t.Fatalf("empty trash folders body = %s", got)
	}

	// rootId 缺席:422 形状门逐字,域面零接触。
	f.surface.foldersCalls = 0
	rec = f.trashDo(t, http.MethodGet, "/api/v1/files/trash/folders", "", trashTestCookies(false), nil)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("missing rootId status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if env := trashTestEnvelope(t, rec); env.Message != "trash: root id is required" || env.Details["field"] != "rootId" {
		t.Fatalf("missing rootId envelope = %v", env)
	}
	if f.surface.foldersCalls != 0 {
		t.Fatal("shape-refused trash folders must not reach the surface")
	}

	// typed 拒绝逐字透传(装配授权门词形;状态取 errs 固定映射)。
	for _, tc := range []struct {
		name string
		err  error
	}{
		{
			name: "unauthorized space",
			err:  errs.E(errs.CodePermissionDenied, "principal usr-admin holds no storage grant covering space spc-1", "principal", "usr-admin", "uid", "spc-1"),
		},
		{
			name: "missing space",
			err:  errs.E(errs.CodeNotFound, "storage space not found"),
		},
	} {
		f.surface.foldersErr = tc.err
		rec := f.trashDo(t, http.MethodGet, "/api/v1/files/trash/folders?rootId=spc-1", "", trashTestCookies(false), nil)
		var e *errs.Error
		if !errors.As(tc.err, &e) {
			t.Fatal("test bug: refusal must be typed")
		}
		if rec.Code != e.Code.HTTPStatus() {
			t.Fatalf("%s: status = %d, want %d (body %s)", tc.name, rec.Code, e.Code.HTTPStatus(), rec.Body.String())
		}
		env := trashTestEnvelope(t, rec)
		if env.Code != e.Code || env.Message != e.Message || !trashTestSameDetails(env.Details, e.Envelope().Error.Details) {
			t.Fatalf("%s: envelope = %v, want verbatim %v", tc.name, env, e.Envelope().Error)
		}
	}
}

// TestTrashSubmit 钉入站(naslo-6xg):200 信封逐字(入站后重读的账本
// 行投影,ACTIVE)、principal 只取会话 + folderUid/path 逐字转发、严格
// 解码(unknown field 422 域面零接触)、预算 413、域 typed 拒绝逐字透传
// (TRASH_DISABLED 准入、TRASH_UNSETTLED 拒叠放、MOUNT_BOUNDARY 跨
// dev、源缺席 NOT_FOUND——状态映射全取域 Define 固定值)。
func TestTrashSubmit(t *testing.T) {
	f := newTrashFixture(t)
	path := "/api/v1/files/trash/submit"
	head := map[string]string{"Content-Type": "application/json"}
	body := `{"folderUid":"fol-1","rootId":"sp1","path":"docs/a.txt"}`

	rec := f.trashDo(t, http.MethodPost, path, body, trashTestCookies(false), head)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"uid":"tr-new","folderUid":"fol-1","rootId":"sp1","principal":"usr-admin","originRel":"docs/a.txt",` +
		`"state":"ACTIVE","deletedAt":"2026-10-05T12:00:00.000000000Z",` +
		`"retentionUntil":"2026-11-04T12:00:00.000000000Z","updatedAt":"2026-10-05T12:00:00.000000000Z"}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("submit body =\n%s\nwant\n%s", got, want)
	}
	if got := f.surface.lastSubmitEntry; got != [4]string{"usr-admin", "fol-1", "sp1", "docs/a.txt"} {
		t.Fatalf("submit forwarded = %v", got)
	}

	// 严格解码:unknown field 422,域面零接触。
	rec = f.trashDo(t, http.MethodPost, path, `{"folderUid":"fol-1","path":"docs/a.txt","evil":true}`,
		trashTestCookies(false), head)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.submitEntryCalls != 1 {
		t.Fatal("decode-refused submit must not reach the surface")
	}

	// 预算 413,域面零接触。
	big := `{"folderUid":"fol-1","path":"` + strings.Repeat("a", MaxTrashSubmitBodyBytes) + `"}`
	rec = f.trashDo(t, http.MethodPost, path, big, trashTestCookies(false), head)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize submit status = %d, want 413", rec.Code)
	}
	if env := trashTestEnvelope(t, rec); env.Details["limitBytes"] != "16384" {
		t.Fatalf("oversize submit envelope = %v", env)
	}
	if f.surface.submitEntryCalls != 1 {
		t.Fatal("oversize submit must not reach the surface")
	}

	// 域 typed 拒绝逐字透传(消息与 details 全表逐字;状态取域 Define
	// 固定映射)。
	for _, tc := range []struct {
		name string
		err  error
	}{
		{
			name: "trash disabled",
			err:  errs.E(files.CodeTrashDisabled, "trash: the shared folder does not have the trash enabled", "folderUid", "fol-1"),
		},
		{
			name: "unsettled intent",
			err:  errs.E(files.CodeTrashUnsettled, "trash: an unsettled intent names this path; it is settled along recovery, never stacked over", "path", "docs/a.txt"),
		},
		{
			name: "mount boundary",
			err:  errs.E(files.CodeMountBoundary, "trash: the quarantine slot does not share the source's device; cross-device trash is not taken"),
		},
		{
			name: "missing source",
			err:  errs.E(errs.CodeNotFound, "trash: source does not exist: docs/a.txt", "path", "docs/a.txt"),
		},
	} {
		f.surface.submitEntryErr = tc.err
		rec := f.trashDo(t, http.MethodPost, path, body, trashTestCookies(false), head)
		var e *errs.Error
		if !errors.As(tc.err, &e) {
			t.Fatal("test bug: refusal must be typed")
		}
		if rec.Code != e.Code.HTTPStatus() {
			t.Fatalf("%s: status = %d, want %d (body %s)", tc.name, rec.Code, e.Code.HTTPStatus(), rec.Body.String())
		}
		env := trashTestEnvelope(t, rec)
		if env.Code != e.Code || env.Message != e.Message || !trashTestSameDetails(env.Details, e.Envelope().Error.Details) {
			t.Fatalf("%s: envelope = %v, want verbatim %v", tc.name, env, e.Envelope().Error)
		}
	}
}

// TestTrashSubmitBehindCSRF 钉入站 POST 骑 CSRFMiddleware:有会话无回显
// → 403 门答案逐字、域面零接触;回显一致 → 200。
func TestTrashSubmitBehindCSRF(t *testing.T) {
	f := newTrashFixture(t)
	h := CSRFMiddleware(f.svc.Handler())

	do := func(cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/files/trash/submit",
			strings.NewReader(`{"folderUid":"fol-1","rootId":"sp1","path":"docs/a.txt"}`))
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

	rec := do(trashTestCookies(true), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("csrf-less submit status = %d, want 403", rec.Code)
	}
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Code != errs.CodePermissionDenied || env.Error.Message != "api: CSRF validation failed" {
		t.Fatalf("csrf refusal envelope = %v", env.Error)
	}
	if f.surface.submitEntryCalls != 0 {
		t.Fatal("CSRF-refused submit must not reach the surface")
	}

	rec = do(trashTestCookies(true), map[string]string{CSRFHeaderName: trashTestCSRF, "Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("csrf echo submit status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.submitEntryCalls != 1 {
		t.Fatalf("submitEntryCalls = %d, want 1", f.surface.submitEntryCalls)
	}
}

// TestTrashRestore 钉恢复:200 信封逐字(恢复后账本行投影,RESTORED)、
// principal/uid 逐字转发、域 typed 拒绝(TRASH_NOT_ACTIVE/TRASH_UNSETTLED
// /NOT_FOUND,皆 409/404 固定映射)逐字透传。
func TestTrashRestore(t *testing.T) {
	f := newTrashFixture(t)
	path := "/api/v1/files/trash/tr-1/restore"

	rec := f.trashDo(t, http.MethodPost, path, "", trashTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"uid":"tr-1","folderUid":"fol-1","rootId":"sp1","principal":"usr-admin","originRel":"docs/a.txt",` +
		`"state":"RESTORED","deletedAt":"2026-09-05T08:00:00.000000000Z",` +
		`"retentionUntil":"2026-10-05T08:00:00.000000000Z","updatedAt":"2026-10-05T12:00:00.000000000Z"}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("restore body =\n%s\nwant\n%s", got, want)
	}
	if f.surface.lastPrincipal != "usr-admin" || f.surface.lastRestoreUID != "tr-1" {
		t.Fatalf("forwarded principal/uid = %q/%q", f.surface.lastPrincipal, f.surface.lastRestoreUID)
	}

	// 域 typed 拒绝逐字透传:非 ACTIVE(状态词进消息)、未决 intent、
	// 未知 uid。状态映射取域 Define 的固定值。
	for _, tc := range []struct {
		name string
		err  error
	}{
		{
			name: "not active",
			err:  errs.E(files.CodeTrashNotActive, "trash: restore refuses any non-ACTIVE state (PURGED)", "uid", "tr-1"),
		},
		{
			name: "unsettled intent",
			err:  errs.E(files.CodeTrashUnsettled, "trash: the entry is an unsettled intent, not a restorable entry", "uid", "tr-1"),
		},
		{
			name: "unknown uid",
			err:  errs.E(errs.CodeNotFound, "trash: no such entry: tr-404", "uid", "tr-404"),
		},
	} {
		f.surface.restoreErr = tc.err
		rec := f.trashDo(t, http.MethodPost, path, "", trashTestCookies(false), nil)
		var e *errs.Error
		if !errors.As(tc.err, &e) {
			t.Fatal("test bug: refusal must be typed")
		}
		if rec.Code != e.Code.HTTPStatus() {
			t.Fatalf("%s: status = %d, want %d (body %s)", tc.name, rec.Code, e.Code.HTTPStatus(), rec.Body.String())
		}
		env := trashTestEnvelope(t, rec)
		if env.Code != e.Code || env.Message != e.Message || env.Details["uid"] != e.Details["uid"] {
			t.Fatalf("%s: envelope = %v, want verbatim %v", tc.name, env, e.Envelope().Error)
		}
	}
}

// TestTrashPolicies 钉策略写面:启用 200 信封逐字 + spaceUid/anchorRel
// 逐字转发、停用 200(既有条目保留是域裁决,信封只回 enabled:false)、
// 严格解码(unknown field 422 域面零接触)、预算 413、域码透传管道
// (TRASH_DISABLED 逐字:code/message/details 不改写)。
func TestTrashPolicies(t *testing.T) {
	f := newTrashFixture(t)
	path := "/api/v1/files/trash/policies/fol-1"

	rec := f.trashDo(t, http.MethodPut, path, `{"spaceUid":"sp-1","anchorRel":"docs"}`,
		trashTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("enable status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != `{"folderUid":"fol-1","enabled":true}` {
		t.Fatalf("enable body = %s", got)
	}
	if got := f.surface.lastEnable; got != [4]string{"usr-admin", "fol-1", "sp-1", "docs"} {
		t.Fatalf("enable forwarded = %v", got)
	}

	rec = f.trashDo(t, http.MethodDelete, path, "", trashTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != `{"folderUid":"fol-1","enabled":false}` {
		t.Fatalf("disable body = %s", got)
	}
	if f.surface.lastDisable != [2]string{"usr-admin", "fol-1"} {
		t.Fatalf("disable forwarded = %q", f.surface.lastDisable)
	}

	// 严格解码:unknown field 422,域面零接触。
	f.surface.enableCalls = 0
	rec = f.trashDo(t, http.MethodPut, path, `{"spaceUid":"sp-1","evil":true}`,
		trashTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.enableCalls != 0 {
		t.Fatal("decode-refused enable must not reach the surface")
	}

	// 预算 413,域面零接触。
	big := `{"spaceUid":"sp-1"}` + strings.Repeat("a", MaxTrashPolicyBodyBytes)
	rec = f.trashDo(t, http.MethodPut, path, big, trashTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize policy status = %d, want 413", rec.Code)
	}
	if env := trashTestEnvelope(t, rec); env.Details["limitBytes"] != "16384" {
		t.Fatalf("oversize policy envelope = %v", env)
	}
	if f.surface.enableCalls != 0 {
		t.Fatal("oversize policy must not reach the surface")
	}

	// 域码透传管道:TRASH_DISABLED(409 BLOCKED)逐字——本面对域码零
	// 改写(code/message/details 逐字、状态取域固定映射)。
	f.surface.enableErr = errs.E(files.CodeTrashDisabled,
		"trash: the shared folder does not have the trash enabled", "folderUid", "fol-1")
	rec = f.trashDo(t, http.MethodPut, path, `{"spaceUid":"sp-1"}`,
		trashTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.Code(files.CodeTrashDisabled).HTTPStatus() {
		t.Fatalf("trash-disabled status = %d, want %d", rec.Code, errs.Code(files.CodeTrashDisabled).HTTPStatus())
	}
	env := trashTestEnvelope(t, rec)
	if env.Code != files.CodeTrashDisabled ||
		env.Message != "trash: the shared folder does not have the trash enabled" ||
		env.Details["folderUid"] != "fol-1" {
		t.Fatalf("trash-disabled envelope = %v", env)
	}
}

// TestTrashPurgeSubmitIdempotencyBinding 钉清空提交的幂等键绑定:
//   - 缺席 → 428 PRECONDITION_REQUIRED 信封逐字,域面零接触;
//   - 超预算键 → 422;
//   - 首次提交 → 202 + 操作视图信封逐字(DANGEROUS 停 queued/PENDING);
//   - 同 key 同决策集 → 重放已录操作行:两次 202 逐字节相同,只提交一次;
//   - 同 key + 决策集漂移 → 409 IDEMPOTENCY_KEY_REUSED 信封逐字,不提交;
//   - 异 key → 新提交;
//   - 域受理拒绝(D-13 空回收站)与域码透传管道(TRASH_DRIFT)逐字。
func TestTrashPurgeSubmitIdempotencyBinding(t *testing.T) {
	f := newTrashFixture(t)
	path := "/api/v1/files/trash/purge"
	do := func(key string) *httptest.ResponseRecorder {
		return f.trashDo(t, http.MethodPost, path, "", trashTestCookies(false), trashTestPurgeHeaders(key))
	}

	// 缺席键:428,面零接触。
	rec := f.trashDo(t, http.MethodPost, path, "", trashTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing key status = %d, want %d (body %s)", rec.Code, errs.CodePreconditionRequired.HTTPStatus(), rec.Body.String())
	}
	env := trashTestEnvelope(t, rec)
	if env.Code != errs.CodePreconditionRequired ||
		env.Message != "trash: purge requires an Idempotency-Key header" ||
		env.Details["field"] != HeaderIdempotencyKey {
		t.Fatalf("missing key envelope = %v", env)
	}
	if f.surface.submitCalls != 0 || f.surface.lastSubmitKey != "" {
		t.Fatal("missing key must not reach the surface")
	}

	// 超预算键:422。
	rec = do(strings.Repeat("k", 201))
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("oversized key status = %d, want 422", rec.Code)
	}
	if env := trashTestEnvelope(t, rec); env.Message != "trash: Idempotency-Key must be at most 200 bytes" {
		t.Fatalf("oversized key envelope = %v", env)
	}

	// 首次提交:202 + 操作视图信封逐字(DANGEROUS 停 queued/PENDING,
	// 等确认)。
	rec = do("k-1")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("first submit status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	first := rec.Body.String()
	want := `{"uid":"op-1","kind":"files.trash.purge","target":"files/trash/purge",` +
		`"state":"queued","danger":"DANGEROUS","confirm":"PENDING"}`
	if first != want {
		t.Fatalf("first submit body =\n%s\nwant\n%s", first, want)
	}
	if f.surface.lastSubmitPrincipal != "usr-admin" || f.surface.lastSubmitKey != "k-1" {
		t.Fatalf("forwarded principal/key = %q/%q", f.surface.lastSubmitPrincipal, f.surface.lastSubmitKey)
	}

	// 同 key 同决策集:重放已录操作行——逐字节相同,不再提交。
	rec = do("k-1")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("replay status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != first {
		t.Fatalf("replay body =\n%s\nwant the recorded operation\n%s", got, first)
	}
	if f.surface.submitCalls != 1 {
		t.Fatalf("replay must not re-submit, calls = %d", f.surface.submitCalls)
	}

	// 同 key + 决策集漂移(确认后新对象进站):409 REUSED,不提交。
	f.surface.setVersion = 1
	rec = do("k-1")
	if rec.Code != errs.CodeIdempotencyKeyReused.HTTPStatus() {
		t.Fatalf("reused key status = %d, want %d (body %s)", rec.Code, errs.CodeIdempotencyKeyReused.HTTPStatus(), rec.Body.String())
	}
	env = trashTestEnvelope(t, rec)
	if env.Code != errs.CodeIdempotencyKeyReused ||
		env.Message != "trash-test: idempotency key was already used for a different purge decision set" {
		t.Fatalf("reused key envelope = %v", env)
	}
	if f.surface.submitCalls != 1 {
		t.Fatalf("reused key must not submit, calls = %d", f.surface.submitCalls)
	}

	// 异 key:新提交(op-2)。
	rec = do("k-2")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("new key status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.submitCalls != 2 {
		t.Fatalf("new key must submit, calls = %d", f.surface.submitCalls)
	}

	// 域受理拒绝(D-13 零步骤守卫,SCHEMA_INVALID)逐字透传。
	f.surface.submitErr = errs.E(errs.CodeSchemaInvalid,
		"trash: the trash holds no active entries to purge (D-13 零步骤守卫)")
	rec = do("k-3")
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("empty trash status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if env := trashTestEnvelope(t, rec); env.Message != "trash: the trash holds no active entries to purge (D-13 零步骤守卫)" {
		t.Fatalf("empty trash envelope = %v", env)
	}

	// 域码透传管道:TRASH_DRIFT(409 REPLAN,执行期域码)逐字——本面
	// 对域码零改写(code/message/details 逐字、状态取域固定映射)。
	f.surface.submitErr = errs.E(files.CodeTrashDrift,
		"trash: the purge decision set drifted after confirmation (the re-derived decision set digest differs from the confirmed one); nothing was deleted — re-observe and re-confirm",
		"digest", "abc123")
	rec = do("k-4")
	if rec.Code != errs.Code(files.CodeTrashDrift).HTTPStatus() {
		t.Fatalf("drift status = %d, want %d (body %s)", rec.Code, errs.Code(files.CodeTrashDrift).HTTPStatus(), rec.Body.String())
	}
	env = trashTestEnvelope(t, rec)
	if env.Code != files.CodeTrashDrift || env.Details["digest"] != "abc123" {
		t.Fatalf("drift envelope = %v", env)
	}
}

// TestTrashPurgeConfirm 钉确认:200 信封逐字(CONFIRMED)、确认幂等
// (重放同答逐字节相同)、runner 拒绝词汇逐字透传(终态
// DEPENDENCY_BLOCKED、NORMAL SCHEMA_INVALID、未知 uid NOT_FOUND)。
func TestTrashPurgeConfirm(t *testing.T) {
	f := newTrashFixture(t)
	f.surface.seedTerminalOps()
	if rec := f.trashDo(t, http.MethodPost, "/api/v1/files/trash/purge", "", trashTestCookies(false), trashTestPurgeHeaders("k-1")); rec.Code != http.StatusAccepted {
		t.Fatalf("seed submit status = %d (body %s)", rec.Code, rec.Body.String())
	}

	path := "/api/v1/files/trash/purge/op-1/confirm"
	rec := f.trashDo(t, http.MethodPost, path, "", trashTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	first := rec.Body.String()
	want := `{"uid":"op-1","kind":"files.trash.purge","target":"files/trash/purge",` +
		`"state":"queued","danger":"DANGEROUS","confirm":"CONFIRMED"}`
	if first != want {
		t.Fatalf("confirm body =\n%s\nwant\n%s", first, want)
	}
	if f.surface.lastConfirmActor != "usr-admin" {
		t.Fatalf("confirmed actor = %q, want authenticated principal usr-admin", f.surface.lastConfirmActor)
	}

	// 确认幂等:重放同答逐字节相同。
	rec = f.trashDo(t, http.MethodPost, path, "", trashTestCookies(false), nil)
	if rec.Code != http.StatusOK || rec.Body.String() != first {
		t.Fatalf("replay confirm = %d/%s, want 200/%s", rec.Code, rec.Body.String(), first)
	}

	// 终态行:DEPENDENCY_BLOCKED 逐字。
	rec = f.trashDo(t, http.MethodPost, "/api/v1/files/trash/purge/"+trashTestOpTerminal+"/confirm", "", trashTestCookies(false), nil)
	if rec.Code != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("terminal confirm status = %d, want %d (body %s)", rec.Code, errs.CodeDependencyBlocked.HTTPStatus(), rec.Body.String())
	}
	if env := trashTestEnvelope(t, rec); env.Message != "operation op-cancelled is terminal (cancelled); confirmation refused" {
		t.Fatalf("terminal confirm envelope = %v", env)
	}

	// NORMAL 行:SCHEMA_INVALID 逐字(确认不适用于普通操作)。
	rec = f.trashDo(t, http.MethodPost, "/api/v1/files/trash/purge/"+trashTestOpNormal+"/confirm", "", trashTestCookies(false), nil)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("normal confirm status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if env := trashTestEnvelope(t, rec); env.Message != "operation op-normal is NORMAL; confirmation does not apply" {
		t.Fatalf("normal confirm envelope = %v", env)
	}

	// 未知 uid:NOT_FOUND 逐字。
	rec = f.trashDo(t, http.MethodPost, "/api/v1/files/trash/purge/op-404/confirm", "", trashTestCookies(false), nil)
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("unknown uid status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
	}
	if env := trashTestEnvelope(t, rec); env.Message != "operation op-404 not found" {
		t.Fatalf("unknown uid envelope = %v", env)
	}
}

// TestTrashRoutesRejectWrongMethod 钉方法分派:未注册方法由 mux 答 405
// (路由先于一切业务语义)。
func TestTrashRoutesRejectWrongMethod(t *testing.T) {
	f := newTrashFixture(t)
	for _, tc := range []struct {
		name, method, path string
	}{
		{"POST on candidates", http.MethodPost, "/api/v1/files/trash/candidates"},
		{"POST on trash folders", http.MethodPost, "/api/v1/files/trash/folders?rootId=sp1"},
		{"DELETE on trash folders", http.MethodDelete, "/api/v1/files/trash/folders?rootId=sp1"},
		{"GET on trash submit", http.MethodGet, "/api/v1/files/trash/submit"},
		{"PUT on trash submit", http.MethodPut, "/api/v1/files/trash/submit"},
		{"GET on purge submit", http.MethodGet, "/api/v1/files/trash/purge"},
		{"DELETE on purge submit", http.MethodDelete, "/api/v1/files/trash/purge"},
		{"PUT on restore", http.MethodPut, "/api/v1/files/trash/tr-1/restore"},
		{"POST on policies", http.MethodPost, "/api/v1/files/trash/policies/fol-1"},
		{"GET on policies", http.MethodGet, "/api/v1/files/trash/policies/fol-1"},
		{"GET on confirm", http.MethodGet, "/api/v1/files/trash/purge/op-1/confirm"},
	} {
		rec := f.trashDo(t, tc.method, tc.path, "", trashTestCookies(false), nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: status = %d, want 405", tc.name, rec.Code)
		}
	}
}

// TestTrashPurgeBehindCSRF 钉 CSRF 双提交半环:POST purge 骑
// CSRFMiddleware——有会话无回显 → 403 门答案逐字、域面零接触;回显一致
// → 202;GET candidates 是安全方法,带会话不要求回显。
func TestTrashPurgeBehindCSRF(t *testing.T) {
	f := newTrashFixture(t)
	h := CSRFMiddleware(f.svc.Handler())

	do := func(method, path string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(""))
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

	path := "/api/v1/files/trash/purge"
	rec := do(http.MethodPost, path, trashTestCookies(true), trashTestPurgeHeaders("k-1"))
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
	if f.surface.submitCalls != 0 {
		t.Fatal("CSRF-refused purge must not reach the surface")
	}

	rec = do(http.MethodPost, path, trashTestCookies(true),
		map[string]string{HeaderIdempotencyKey: "k-1", CSRFHeaderName: trashTestCSRF})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("csrf echo POST status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.submitCalls != 1 {
		t.Fatalf("submitCalls = %d, want 1", f.surface.submitCalls)
	}

	rec = do(http.MethodGet, "/api/v1/files/trash/candidates", trashTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET without csrf echo status = %d, want 200", rec.Code)
	}
}
