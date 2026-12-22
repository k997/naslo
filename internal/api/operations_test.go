package api

// operations_test.go — Operation 读面/取消面钉测(naslo-can):会话门
// 401 信封逐字、列表信封 canonical JSON 全文(六态/进度/错误逐字、
// result 逐字、缺席字段省略、空集是 [])、参数转发与 keyset 续页锚、
// cursor 形状 422、单查 404 唯一未知答案(行无归属列,无差别可枚举)、
// 取消幂等键绑定(缺席 428、预算 422、同 key 同 uid 重放已录行——
// 已取消再取消同答、同 key 异 uid IDEMPOTENCY_KEY_REUSED)、终态拒绝
// 与结果不明 typed 逐字透传、CSRF 门(POST 骑 middleware)、路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (sync_test.go 同姿势)。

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
	opsTestSession = "ops-test-session"
	opsTestCSRF    = "ops-test-csrf-token"
	opsTestUID     = "op-Tt1"
)

// fakeOpsSessions 只认 opsTestSession。
type fakeOpsSessions struct{}

func (fakeOpsSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == opsTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "ops-test: invalid session")
}

// opsLedgerEntry 是 fake 账本的一行:(principal, key) 下已录的请求
// 身份(uid)与已录结局。
type opsLedgerEntry struct {
	uid  string
	view OperationView
}

// fakeOpsSurface 以文件头账本契约实现 OperationsSurface:取消按
// (principal, key) 记已录行——同 key 同 uid 重放已录行(不再执行;
// 裸 Runner.Cancel 重试会撞终态拒绝,这正是账本存在的理由),同 key
// 异 uid typed IDEMPOTENCY_KEY_REUSED。
type fakeOpsSurface struct {
	mu sync.Mutex

	rows      map[string]OperationView
	list      []OperationView
	hasMore   bool
	listErr   error
	getErr    error
	cancelErr error

	ledger       map[string]opsLedgerEntry
	cancelCalls  int
	confirmCalls int
	lastScope    OperationsScope
	lastUID      string
	lastKey      string
	lastQ        OperationListQuery
	listScope    OperationsScope
	getScope     OperationsScope
	cancelScope  OperationsScope
}

func (f *fakeOpsSurface) ListOperations(_ context.Context, scope OperationsScope, q OperationListQuery) ([]OperationView, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastQ = q
	f.listScope = scope
	if f.listErr != nil {
		return nil, false, f.listErr
	}
	return f.list, f.hasMore, nil
}

func (f *fakeOpsSurface) GetOperation(_ context.Context, scope OperationsScope, uid string) (OperationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getScope = scope
	if f.getErr != nil {
		return OperationView{}, f.getErr
	}
	view, ok := f.rows[uid]
	if !ok {
		return OperationView{}, errs.E(errs.CodeNotFound, "ops-test: unknown operation", "uid", uid)
	}
	return view, nil
}

func (f *fakeOpsSurface) ConfirmOperation(_ context.Context, scope OperationsScope, uid string) (OperationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastScope, f.lastUID, f.lastKey = scope, uid, ""
	view, ok := f.rows[uid]
	if !ok {
		return OperationView{}, errs.E(errs.CodeNotFound, "ops-test: unknown operation", "uid", uid)
	}
	f.confirmCalls++
	view.Confirm = "CONFIRMED"
	return view, nil
}

func (f *fakeOpsSurface) CancelOperation(_ context.Context, scope OperationsScope, uid, key string) (OperationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastScope, f.lastUID, f.lastKey = scope, uid, key
	pk := scope.Subject + "\x00" + key
	if e, ok := f.ledger[pk]; ok {
		if e.uid != uid {
			return OperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"ops-test: idempotency key was already used for a different operation request")
		}
		return e.view, nil // 重放:已录行,不再执行
	}
	f.cancelCalls++
	if f.cancelErr != nil {
		return OperationView{}, f.cancelErr
	}
	view, ok := f.rows[uid]
	if !ok {
		return OperationView{}, errs.E(errs.CodeNotFound, "ops-test: unknown operation", "uid", uid)
	}
	if f.ledger == nil {
		f.ledger = map[string]opsLedgerEntry{}
	}
	f.ledger[pk] = opsLedgerEntry{uid: uid, view: view}
	return view, nil
}

type opsFixture struct {
	svc     *OperationsService
	surface *fakeOpsSurface
	admin   bool // Admin 谓词的应答(fake 注入)
}

func newOpsFixture(t *testing.T) *opsFixture {
	t.Helper()
	f := &opsFixture{surface: &fakeOpsSurface{}, admin: false}
	svc, err := NewOperationsService(OperationsDeps{
		Surface:  f.surface,
		Sessions: fakeOpsSessions{},
		Admin: func(_ context.Context, _ string) (bool, error) {
			return f.admin, nil
		},
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, "2026-10-05T12:00:00Z")
			return n
		},
	})
	if err != nil {
		t.Fatalf("operations service: %v", err)
	}
	f.svc = svc
	return f
}

// opsDo 是本文件的请求助手:带 cookies 与手工头。
func (f *opsFixture) opsDo(t *testing.T, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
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

func opsTestCookies(csrf bool) []*http.Cookie {
	c := []*http.Cookie{{Name: SessionCookieName, Value: opsTestSession}}
	if csrf {
		c = append(c, &http.Cookie{Name: CSRFCookieName, Value: opsTestCSRF})
	}
	return c
}

func opsEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// TestOpsRequiresSession 钉会话门:无 cookie → 401 信封逐字;无效会话
// → 解析器的 typed 401 逐字透传。
func TestOpsRequiresSession(t *testing.T) {
	f := newOpsFixture(t)

	for _, tc := range []struct {
		name string
		do   func() *httptest.ResponseRecorder
	}{
		{"list", func() *httptest.ResponseRecorder {
			return f.opsDo(t, http.MethodGet, "/api/v1/operations", "", nil, nil)
		}},
		{"get", func() *httptest.ResponseRecorder {
			return f.opsDo(t, http.MethodGet, "/api/v1/operations/"+opsTestUID, "", nil, nil)
		}},
		{"cancel", func() *httptest.ResponseRecorder {
			return f.opsDo(t, http.MethodPost, "/api/v1/operations/"+opsTestUID+"/cancel", "",
				nil, map[string]string{HeaderIdempotencyKey: "k-1"})
		}},
	} {
		rec := tc.do()
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: no-session status = %d, want 401 (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		env := opsEnvelope(t, rec)
		if env.Code != errs.CodeUnauthorized || env.Message != "operations: session required" {
			t.Fatalf("%s: envelope = %v/%v, want UNAUTHORIZED verbatim", tc.name, env.Code, env.Message)
		}
	}

	// 无效会话:typed 拒绝逐字透传。
	rec := f.opsDo(t, http.MethodGet, "/api/v1/operations", "",
		[]*http.Cookie{{Name: SessionCookieName, Value: "bogus"}}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid session status = %d, want 401", rec.Code)
	}
	if env := opsEnvelope(t, rec); env.Message != "ops-test: invalid session" {
		t.Fatalf("invalid session message = %q, want verbatim passthrough", env.Message)
	}
}

// TestOpsListEnvelopeVerbatim 钉列表信封逐字:canonical JSON 全文(字段
// 序、result 逐字、errorMessage 逐字、缺席字段省略、空集是 [] 不是
// null、complete 钉穷尽边界)、typed 拒绝逐字透传。
func TestOpsListEnvelopeVerbatim(t *testing.T) {
	f := newOpsFixture(t)
	// 终态成功行:progress 保留(不清零)、result 逐字、时间全带。
	f.surface.list = []OperationView{{
		UID: "op-Aa1", Kind: "files.trash.purge", Target: "trash",
		State: "succeeded", Danger: "DANGEROUS", Confirm: "CONFIRMED",
		ProgressDone: 3, ProgressTotal: 3,
		Result:     json.RawMessage(`{"deleted":3}`),
		CreatedAt:  "2026-10-05T08:00:00.000000000Z",
		StartedAt:  "2026-10-05T08:00:01.000000000Z",
		FinishedAt: "2026-10-05T08:00:05.000000000Z",
		UpdatedAt:  "2026-10-05T08:00:05.000000000Z",
	}}
	rec := f.opsDo(t, http.MethodGet, "/api/v1/operations", "", opsTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"operations":[{"uid":"op-Aa1","kind":"files.trash.purge","target":"trash",` +
		`"state":"succeeded","danger":"DANGEROUS","confirm":"CONFIRMED",` +
		`"progressDone":3,"progressTotal":3,"result":{"deleted":3},` +
		`"createdAt":"2026-10-05T08:00:00.000000000Z",` +
		`"startedAt":"2026-10-05T08:00:01.000000000Z",` +
		`"finishedAt":"2026-10-05T08:00:05.000000000Z",` +
		`"updatedAt":"2026-10-05T08:00:05.000000000Z"}],"complete":true}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("list body =\n%s\nwant\n%s", got, want)
	}

	// 非终态运行行:result/finishedAt 事实缺席(省略,不造零值)。
	f.surface.list = []OperationView{{
		UID: "op-Bb2", Kind: "files.copy", Target: "space/docs",
		State: "running", Danger: "NORMAL", Confirm: "NOT_REQUIRED",
		ProgressDone: 1, ProgressTotal: 0,
		CreatedAt: "2026-10-05T09:00:00.000000000Z",
		StartedAt: "2026-10-05T09:00:00.000000000Z",
		UpdatedAt: "2026-10-05T09:00:02.000000000Z",
	}}
	rec = f.opsDo(t, http.MethodGet, "/api/v1/operations", "", opsTestCookies(false), nil)
	want = `{"operations":[{"uid":"op-Bb2","kind":"files.copy","target":"space/docs",` +
		`"state":"running","danger":"NORMAL","confirm":"NOT_REQUIRED",` +
		`"progressDone":1,"progressTotal":0,` +
		`"createdAt":"2026-10-05T09:00:00.000000000Z",` +
		`"startedAt":"2026-10-05T09:00:00.000000000Z",` +
		`"updatedAt":"2026-10-05T09:00:02.000000000Z"}],"complete":true}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("running row body =\n%s\nwant\n%s", got, want)
	}

	// 空集:operations 是 [],不是 null(§12 契约:集合永远可迭代)。
	f.surface.list = nil
	rec = f.opsDo(t, http.MethodGet, "/api/v1/operations", "", opsTestCookies(false), nil)
	if got := rec.Body.String(); got != `{"operations":[],"complete":true}` {
		t.Fatalf("empty list body = %s", got)
	}

	// typed 拒绝(越界 state 词汇,校验单点在域)逐字透传。
	f.surface.listErr = errs.E(errs.CodeSchemaInvalid,
		"ops-test: unknown state filter", "field", "state", "value", "BOGUS")
	rec = f.opsDo(t, http.MethodGet, "/api/v1/operations?state=BOGUS", "", opsTestCookies(false), nil)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("typed refusal status = %d, want %d", rec.Code, errs.CodeSchemaInvalid.HTTPStatus())
	}
	if env := opsEnvelope(t, rec); env.Message != "ops-test: unknown state filter" || env.Details["value"] != "BOGUS" {
		t.Fatalf("typed refusal envelope = %v", env)
	}
}

// TestOpsListParamsForwarded 钉参数转发与续页锚:kind/state 逐字透传,
// limit 整数化,cursor 拆回 (createdAt, uid) 锚;hasMore=true 时
// nextCursor = 本页最后一行的 "<createdAt>|<uid>" 且 complete=false。
func TestOpsListParamsForwarded(t *testing.T) {
	f := newOpsFixture(t)
	f.surface.list = []OperationView{
		{UID: "op-Nn1", Kind: "files.move", Target: "t", State: "queued",
			Danger: "NORMAL", Confirm: "NOT_REQUIRED",
			CreatedAt: "2026-10-05T11:00:00.000000000Z", UpdatedAt: "2026-10-05T11:00:00.000000000Z"},
		{UID: "op-Mm0", Kind: "files.move", Target: "t", State: "queued",
			Danger: "NORMAL", Confirm: "NOT_REQUIRED",
			CreatedAt: "2026-10-05T10:00:00.000000000Z", UpdatedAt: "2026-10-05T10:00:00.000000000Z"},
	}
	f.surface.hasMore = true

	path := "/api/v1/operations?kind=files.move&state=queued&limit=25" +
		"&cursor=2026-10-05T12%3A00%3A00.000000000Z%7Cop-zz9"
	rec := f.opsDo(t, http.MethodGet, path, "", opsTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body %s", rec.Code, rec.Body.String())
	}
	// 转发验证:kind/state 逐字、limit 整数化、cursor 拆回 (createdAt,
	// uid) 二元组锚。
	if q := f.surface.lastQ; q.Kind != "files.move" || q.State != "queued" || q.Limit != 25 ||
		q.AfterCreatedAt != "2026-10-05T12:00:00.000000000Z" || q.AfterID != "op-zz9" {
		t.Fatalf("query forwarded = %+v", q)
	}

	want := `{"operations":[` +
		`{"uid":"op-Nn1","kind":"files.move","target":"t","state":"queued",` +
		`"danger":"NORMAL","confirm":"NOT_REQUIRED","progressDone":0,"progressTotal":0,` +
		`"createdAt":"2026-10-05T11:00:00.000000000Z","updatedAt":"2026-10-05T11:00:00.000000000Z"},` +
		`{"uid":"op-Mm0","kind":"files.move","target":"t","state":"queued",` +
		`"danger":"NORMAL","confirm":"NOT_REQUIRED","progressDone":0,"progressTotal":0,` +
		`"createdAt":"2026-10-05T10:00:00.000000000Z","updatedAt":"2026-10-05T10:00:00.000000000Z"}],` +
		`"nextCursor":"2026-10-05T10:00:00.000000000Z|op-Mm0","complete":false}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("list body =\n%s\nwant\n%s", got, want)
	}

	// 穷尽页:complete=true 不带 nextCursor。
	f.surface.hasMore = false
	rec = f.opsDo(t, http.MethodGet, path, "", opsTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("final page status = %d", rec.Code)
	}
	if env := rec.Body.String(); strings.Contains(env, "nextCursor") {
		t.Fatalf("complete page must not carry a cursor: %s", env)
	}
}

// TestOpsListParamValidation 钉参数形状 422:非整数 limit、坏 cursor
// 形状(缺分隔、空半、多分隔、非 canonical 时间)在 schema 边界拒绝,
// 域面零接触。
func TestOpsListParamValidation(t *testing.T) {
	f := newOpsFixture(t)
	cookies := opsTestCookies(false)

	for _, tc := range []struct {
		name, query, field string
	}{
		{"limit not integer", "limit=abc", "limit"},
		{"cursor without separator", "cursor=zz", "cursor"},
		{"cursor empty id half", "cursor=2026-10-05T12%3A00%3A00.000000000Z%7C", "cursor"},
		{"cursor empty time half", "cursor=%7Cop-1", "cursor"},
		{"cursor extra separator", "cursor=2026-10-05T12%3A00%3A00.000000000Z%7Cop-1%7Cx", "cursor"},
		{"cursor not canonical time", "cursor=not-a-time%7Cop-1", "cursor"},
	} {
		rec := f.opsDo(t, http.MethodGet, "/api/v1/operations?"+tc.query, "", cookies, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d, want 422 (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		env := opsEnvelope(t, rec)
		if env.Code != errs.CodeSchemaInvalid || env.Details["field"] != tc.field {
			t.Fatalf("%s: envelope = %v, want SCHEMA_INVALID field=%s", tc.name, env, tc.field)
		}
	}
	if f.surface.listErr != nil {
		t.Fatal("shape-refused list must not reach the surface")
	}

	// 合法 cursor 原样拆锚转发(域收到拆好的二元组)。
	f.surface.list = nil
	rec := f.opsDo(t, http.MethodGet,
		"/api/v1/operations?cursor=2026-10-05T12%3A00%3A00.000000000Z%7Cop-zz9",
		"", cookies, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"operations":[],"complete":true}` {
		t.Fatalf("valid cursor list = %d/%s", rec.Code, rec.Body.String())
	}
}

// TestOpsGetVerbatimAndNotFound 钉单查:取消行信封逐字(errorMessage
// 取消注记逐字、result 缺席省略);未知 uid 只有一个 typed NOT_FOUND
// 答案(naslo-gzhd:行有归属列,「存在但非属主」在 surface 与未知 uid
// 同答——本面无第二种答案形状,无差别可枚举);cancel 打到未知 uid
// 同答。
func TestOpsGetVerbatimAndNotFound(t *testing.T) {
	f := newOpsFixture(t)
	f.surface.rows = map[string]OperationView{
		opsTestUID: {
			UID: opsTestUID, Kind: "files.trash.purge", Target: "trash",
			State: "cancelled", Danger: "DANGEROUS", Confirm: "CONFIRMED",
			ProgressDone: 2, ProgressTotal: 3,
			ErrorMessage: "cancelled by request",
			CreatedAt:    "2026-10-05T08:00:00.000000000Z",
			StartedAt:    "2026-10-05T08:00:01.000000000Z",
			FinishedAt:   "2026-10-05T08:00:03.000000000Z",
			UpdatedAt:    "2026-10-05T08:00:03.000000000Z",
		},
	}
	rec := f.opsDo(t, http.MethodGet, "/api/v1/operations/"+opsTestUID, "", opsTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"uid":"op-Tt1","kind":"files.trash.purge","target":"trash",` +
		`"state":"cancelled","danger":"DANGEROUS","confirm":"CONFIRMED",` +
		`"progressDone":2,"progressTotal":3,` +
		`"errorMessage":"cancelled by request",` +
		`"createdAt":"2026-10-05T08:00:00.000000000Z",` +
		`"startedAt":"2026-10-05T08:00:01.000000000Z",` +
		`"finishedAt":"2026-10-05T08:00:03.000000000Z",` +
		`"updatedAt":"2026-10-05T08:00:03.000000000Z"}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("get body =\n%s\nwant\n%s", got, want)
	}

	// 未知 uid:唯一答案,typed NOT_FOUND 逐字;不同未知 uid 同一形状。
	for _, uid := range []string{"op-nobody", "op-elsewhere"} {
		rec := f.opsDo(t, http.MethodGet, "/api/v1/operations/"+uid, "", opsTestCookies(false), nil)
		if rec.Code != errs.CodeNotFound.HTTPStatus() {
			t.Fatalf("unknown uid %s status = %d, want 404", uid, rec.Code)
		}
		env := opsEnvelope(t, rec)
		if env.Code != errs.CodeNotFound || env.Message != "ops-test: unknown operation" || env.Details["uid"] != uid {
			t.Fatalf("unknown uid %s envelope = %v", uid, env)
		}
	}
}

// TestOpsScopeForwarding 钉属主鉴别的传输面责任(naslo-gzhd):handler
// 从会话主体 + Admin 谓词求值 scope 逐字转发三腿;角色证据读失败 typed
// 拒绝逐字透传(fail-closed,不折成非 Admin);构造期缺 Admin 判据即红。
func TestOpsScopeForwarding(t *testing.T) {
	f := newOpsFixture(t) // fake Admin → false
	f.surface.rows = map[string]OperationView{opsTestUID: {UID: opsTestUID, Kind: "files.copy"}}

	// 非 Admin:Subject = 会话主体 UID,三腿同一 scope。
	f.opsDo(t, http.MethodGet, "/api/v1/operations", "", opsTestCookies(false), nil)
	if got := f.surface.listScope; got.Admin || got.Subject != "usr-admin" {
		t.Fatalf("non-admin list scope = %+v, want {Admin:false Subject:usr-admin}", got)
	}
	f.opsDo(t, http.MethodGet, "/api/v1/operations/"+opsTestUID, "", opsTestCookies(false), nil)
	if got := f.surface.getScope; got.Admin || got.Subject != "usr-admin" {
		t.Fatalf("non-admin get scope = %+v", got)
	}
	f.opsDo(t, http.MethodPost, "/api/v1/operations/"+opsTestUID+"/cancel", "",
		opsTestCookies(true), map[string]string{HeaderIdempotencyKey: "k-scope"})
	if got := f.surface.lastScope; got.Admin || got.Subject != "usr-admin" {
		t.Fatalf("non-admin cancel scope = %+v", got)
	}

	// Admin:同一 Subject(幂等账本仍按请求主体绑定)+ Admin=true。
	f.admin = true
	f.opsDo(t, http.MethodGet, "/api/v1/operations", "", opsTestCookies(false), nil)
	if got := f.surface.listScope; !got.Admin || got.Subject != "usr-admin" {
		t.Fatalf("admin list scope = %+v", got)
	}

	// 角色证据读失败:typed 拒绝逐字透传(不触 surface)。
	svc, err := NewOperationsService(OperationsDeps{
		Surface:  f.surface,
		Sessions: fakeOpsSessions{},
		Admin: func(context.Context, string) (bool, error) {
			return false, errs.E(errs.CodeInternal, "ops-test: role read failed")
		},
	})
	if err != nil {
		t.Fatalf("operations service: %v", err)
	}
	before := f.surface.cancelCalls
	req := httptest.NewRequest(http.MethodGet, "/api/v1/operations", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: opsTestSession})
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("role read failure status = %d, want typed passthrough (body %s)", rec.Code, rec.Body.String())
	}
	if env := opsEnvelope(t, rec); env.Message != "ops-test: role read failed" {
		t.Fatalf("role read failure message = %q, want verbatim", env.Message)
	}
	if f.surface.cancelCalls != before {
		t.Fatalf("role read failure must not reach the surface")
	}

	// 构造期缺 Admin 判据:fail-closed(没有角色判据的操作面不允许存在)。
	if _, err := NewOperationsService(OperationsDeps{Surface: f.surface, Sessions: fakeOpsSessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("missing admin resolver: err = %v, want typed INTERNAL", err)
	}
}

// TestOpsCancelIdempotencyBinding 钉取消幂等键绑定(sync.go 裁决链的
// 对应物):
//   - 缺席 → 428 PRECONDITION_REQUIRED 信封逐字,域面零接触;
//   - 超预算键 → 422;
//   - 首次取消 → 200 + 操作行视图逐字;
//   - 同 key 同 uid → 重放已录行:两次 200 逐字节相同,不再执行
//     (裸 Runner.Cancel 的重试会撞终态拒绝——账本让「已取消再取消」
//     同答);
//   - 同 key 异 uid → 409 IDEMPOTENCY_KEY_REUSED 信封逐字,不执行;
//   - 异 key 同 uid → 新执行;
//   - 终态拒绝(DEPENDENCY_BLOCKED)与结果不明(OPERATION_UNCERTAIN)
//     typed 逐字透传。
func TestOpsCancelIdempotencyBinding(t *testing.T) {
	f := newOpsFixture(t)
	path := "/api/v1/operations/" + opsTestUID + "/cancel"
	do := func(key, uid string) *httptest.ResponseRecorder {
		return f.opsDo(t, http.MethodPost, "/api/v1/operations/"+uid+"/cancel", "",
			opsTestCookies(false), map[string]string{HeaderIdempotencyKey: key})
	}

	// 已取消行:取消后已录的结局(取消注记逐字)。
	cancelled := OperationView{
		UID: opsTestUID, Kind: "files.trash.purge", Target: "trash",
		State: "cancelled", Danger: "DANGEROUS", Confirm: "PENDING",
		ErrorMessage: "cancelled by request",
		CreatedAt:    "2026-10-05T08:00:00.000000000Z",
		UpdatedAt:    "2026-10-05T08:00:09.000000000Z",
	}
	f.surface.rows = map[string]OperationView{opsTestUID: cancelled}

	// 缺席键:428,域面零接触。
	rec := f.opsDo(t, http.MethodPost, path, "", opsTestCookies(false), nil)
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing key status = %d, want %d (body %s)",
			rec.Code, errs.CodePreconditionRequired.HTTPStatus(), rec.Body.String())
	}
	env := opsEnvelope(t, rec)
	if env.Code != errs.CodePreconditionRequired ||
		env.Message != "operations: cancel requires an Idempotency-Key header" ||
		env.Details["field"] != HeaderIdempotencyKey {
		t.Fatalf("missing key envelope = %v", env)
	}
	if f.surface.cancelCalls != 0 {
		t.Fatalf("missing key must not reach the surface, calls = %d", f.surface.cancelCalls)
	}

	// 超预算键:422。
	rec = do(strings.Repeat("k", 201), opsTestUID)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("oversized key status = %d, want 422", rec.Code)
	}
	if env := opsEnvelope(t, rec); env.Message != "operations: Idempotency-Key must be at most 200 bytes" {
		t.Fatalf("oversized key envelope = %v", env)
	}
	if f.surface.cancelCalls != 0 {
		t.Fatalf("oversized key must not reach the surface, calls = %d", f.surface.cancelCalls)
	}

	// 首次取消:200 + 操作行视图逐字;principal/uid/key 逐字转发。
	rec = do("k-1", opsTestUID)
	if rec.Code != http.StatusOK {
		t.Fatalf("first cancel status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	first := rec.Body.String()
	want := `{"uid":"op-Tt1","kind":"files.trash.purge","target":"trash",` +
		`"state":"cancelled","danger":"DANGEROUS","confirm":"PENDING",` +
		`"progressDone":0,"progressTotal":0,` +
		`"errorMessage":"cancelled by request",` +
		`"createdAt":"2026-10-05T08:00:00.000000000Z",` +
		`"updatedAt":"2026-10-05T08:00:09.000000000Z"}`
	if first != want {
		t.Fatalf("first cancel body =\n%s\nwant\n%s", first, want)
	}
	if f.surface.lastScope.Subject != "usr-admin" || f.surface.lastUID != opsTestUID || f.surface.lastKey != "k-1" {
		t.Fatalf("forwarded scope-subject/uid/key = %q/%q/%q",
			f.surface.lastScope.Subject, f.surface.lastUID, f.surface.lastKey)
	}

	// 同 key 同 uid:重放已录行——逐字节相同,不再执行(已取消再取消
	// 同答;裸动词此时会答终态拒绝,重放语义是账本契约)。
	rec = do("k-1", opsTestUID)
	if rec.Code != http.StatusOK {
		t.Fatalf("replay status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != first {
		t.Fatalf("replay body =\n%s\nwant the recorded row\n%s", got, first)
	}
	if f.surface.cancelCalls != 1 {
		t.Fatalf("replay must not re-execute, calls = %d", f.surface.cancelCalls)
	}

	// 同 key 异 uid:409 IDEMPOTENCY_KEY_REUSED 信封逐字,不执行。
	rec = do("k-1", "op-other")
	if rec.Code != errs.CodeIdempotencyKeyReused.HTTPStatus() {
		t.Fatalf("reused key status = %d, want %d (body %s)",
			rec.Code, errs.CodeIdempotencyKeyReused.HTTPStatus(), rec.Body.String())
	}
	env = opsEnvelope(t, rec)
	if env.Code != errs.CodeIdempotencyKeyReused ||
		env.Message != "ops-test: idempotency key was already used for a different operation request" {
		t.Fatalf("reused key envelope = %v", env)
	}
	if f.surface.cancelCalls != 1 {
		t.Fatalf("reused key must not execute, calls = %d", f.surface.cancelCalls)
	}

	// 异 key 同 uid:新执行。
	rec = do("k-2", opsTestUID)
	if rec.Code != http.StatusOK {
		t.Fatalf("new key status = %d, want 200", rec.Code)
	}
	if f.surface.cancelCalls != 2 {
		t.Fatalf("new key must execute, calls = %d", f.surface.cancelCalls)
	}

	// 终态拒绝:typed DEPENDENCY_BLOCKED 逐字透传(域 runner.Cancel 的
	// 原话形状)。
	f.surface.cancelErr = errs.E(errs.CodeDependencyBlocked,
		"operation "+opsTestUID+" is terminal (succeeded); cancellation refused")
	rec = do("k-term", opsTestUID)
	if rec.Code != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("terminal refusal status = %d, want %d", rec.Code, errs.CodeDependencyBlocked.HTTPStatus())
	}
	env = opsEnvelope(t, rec)
	if env.Code != errs.CodeDependencyBlocked ||
		env.Message != "operation "+opsTestUID+" is terminal (succeeded); cancellation refused" {
		t.Fatalf("terminal refusal envelope = %v", env)
	}

	// 结果不明:running 在本进程之外(rash 崩溃遗留运行行),typed
	// OPERATION_UNCERTAIN 逐字透传(§12 结果不明:轮询,不再派发)。
	f.surface.cancelErr = errs.E(errs.CodeOperationUncertain,
		"operation "+opsTestUID+" is running outside this process; cancellation outcome is unknown")
	rec = do("k-unc", opsTestUID)
	if rec.Code != errs.CodeOperationUncertain.HTTPStatus() {
		t.Fatalf("uncertain status = %d, want %d", rec.Code, errs.CodeOperationUncertain.HTTPStatus())
	}
	if env := opsEnvelope(t, rec); env.Code != errs.CodeOperationUncertain {
		t.Fatalf("uncertain envelope = %v", env)
	}
}

// TestOpsCancelBehindCSRF 钉 CSRF 双提交半环:POST cancel 骑
// CSRFMiddleware——有会话无回显 → 403 门答案逐字、域面零接触;回显一致
// → 200;GET 是安全方法,带会话不要求回显。
func TestOpsCancelBehindCSRF(t *testing.T) {
	f := newOpsFixture(t)
	h := CSRFMiddleware(f.svc.Handler())
	f.surface.rows = map[string]OperationView{
		opsTestUID: {UID: opsTestUID, Kind: "files.move", Target: "t",
			State: "queued", Danger: "NORMAL", Confirm: "NOT_REQUIRED",
			CreatedAt: "2026-10-05T08:00:00.000000000Z",
			UpdatedAt: "2026-10-05T08:00:00.000000000Z"},
	}

	do := func(method, path string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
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

	path := "/api/v1/operations/" + opsTestUID + "/cancel"
	rec := do(http.MethodPost, path, opsTestCookies(true), map[string]string{HeaderIdempotencyKey: "k-1"})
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
	if f.surface.cancelCalls != 0 {
		t.Fatal("CSRF-refused cancel must not reach the surface")
	}

	rec = do(http.MethodPost, path, opsTestCookies(true),
		map[string]string{HeaderIdempotencyKey: "k-1", CSRFHeaderName: opsTestCSRF})
	if rec.Code != http.StatusOK {
		t.Fatalf("csrf echo POST status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.cancelCalls != 1 {
		t.Fatalf("cancelCalls = %d, want 1", f.surface.cancelCalls)
	}

	rec = do(http.MethodGet, "/api/v1/operations", opsTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET without csrf echo status = %d, want 200", rec.Code)
	}
}

// TestOpsRoutesRejectWrongMethod 钉方法分派:未注册方法由 mux 答 405
// (路由先于一切业务语义)。
func TestOpsRoutesRejectWrongMethod(t *testing.T) {
	f := newOpsFixture(t)
	for _, tc := range []struct {
		name, method, path string
	}{
		{"POST on list", http.MethodPost, "/api/v1/operations"},
		{"DELETE on list", http.MethodDelete, "/api/v1/operations"},
		{"PUT on get", http.MethodPut, "/api/v1/operations/" + opsTestUID},
		{"POST on get", http.MethodPost, "/api/v1/operations/" + opsTestUID},
		{"GET on cancel", http.MethodGet, "/api/v1/operations/" + opsTestUID + "/cancel"},
		{"DELETE on cancel", http.MethodDelete, "/api/v1/operations/" + opsTestUID + "/cancel"},
	} {
		rec := f.opsDo(t, tc.method, tc.path, "", opsTestCookies(false), nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: status = %d, want 405", tc.name, rec.Code)
		}
	}
}

// TestOpsConfirmDangerous 钉 DANGEROUS 确认门(naslo-tijz):会话门、
// scope 逐字转发、surface 确认调用与应答行投影;未知 uid 同一 typed
// NOT_FOUND 答案(反枚举)。
func TestOpsConfirmDangerous(t *testing.T) {
	f := newOpsFixture(t)
	f.surface.rows = map[string]OperationView{
		opsTestUID: {
			UID: opsTestUID, Kind: "files.delete", Target: "files/batch/fbatch-1",
			State: "queued", Danger: "DANGEROUS", Confirm: "PENDING",
			CreatedAt: "2026-10-05T08:00:00.000000000Z",
			UpdatedAt: "2026-10-05T08:00:00.000000000Z",
		},
	}
	// 无会话 → 401。
	rec := f.opsDo(t, http.MethodPost, "/api/v1/operations/"+opsTestUID+"/confirm", "", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("confirm without session = %d, want 401", rec.Code)
	}
	// 确认 → 200 + surface 记录的确认事实(CONFIRMED 投影)。
	rec = f.opsDo(t, http.MethodPost, "/api/v1/operations/"+opsTestUID+"/confirm", "", opsTestCookies(true), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.confirmCalls != 1 || f.surface.lastUID != opsTestUID {
		t.Fatalf("surface confirm calls = %d uid = %q, want 1/%s", f.surface.confirmCalls, f.surface.lastUID, opsTestUID)
	}
	if got := f.surface.lastScope; got.Admin || got.Subject != "usr-admin" {
		t.Fatalf("confirm scope = %+v, want {Admin:false Subject:usr-admin}", got)
	}
	var view OperationView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Confirm != "CONFIRMED" || view.Danger != "DANGEROUS" {
		t.Fatalf("confirmed view = %+v, want DANGEROUS/CONFIRMED", view)
	}
	// 未知 uid:同一 typed NOT_FOUND(反枚举,无第二种答案形状)。
	rec = f.opsDo(t, http.MethodPost, "/api/v1/operations/op-nobody/confirm", "", opsTestCookies(true), nil)
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("confirm unknown uid = %d, want 404", rec.Code)
	}
	if env := opsEnvelope(t, rec); env.Code != errs.CodeNotFound {
		t.Fatalf("confirm unknown uid envelope = %v", env)
	}
}
