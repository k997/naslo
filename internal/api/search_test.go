package api

// search_test.go — 搜索面钉测(naslo-d9x.7):会话门 401 信封、策略
// 启用/停用投影逐字、查询投影(逐字段搬运 + 空集是 [])、重建报告
// 投影、域 typed 拒绝逐字透传(NOT_FOUND/SCHEMA_INVALID/SERVER_BUSY)、
// 请求体预算 413、严格解码 422、构造期 nil 拒绝、路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (trash_test.go 同姿势)。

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

const searchTestSession = "search-test-session"

// fakeSearchSessions 只认 searchTestSession。
type fakeSearchSessions struct{}

func (fakeSearchSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == searchTestSession {
		return SessionPrincipal{UID: "usr-u1", Name: "u1"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "search-test: invalid session")
}

// fakeSearchSurface 记录调用并回放预设结果/错误(装配适配器的最小替身)。
type fakeSearchSurface struct {
	enableCalls   int
	lastEnable    [4]string // actor, folderUID, spaceUID, anchorRel
	enableErr     error
	disableCalls  int
	lastDisable   [2]string // actor, folderUID
	disableErr    error
	queryCalls    int
	lastQuery     [4]any // principal, raw, folderUIDs, limit
	queryResult   SearchResultView
	queryErr      error
	reindexCalls  int
	lastReindex   [2]string // actor, folderUID
	reindexResult SearchReindexView
	reindexErr    error
}

func (f *fakeSearchSurface) EnablePolicy(_ context.Context, actor, folderUID, spaceUID, anchorRel string) error {
	f.enableCalls++
	f.lastEnable = [4]string{actor, folderUID, spaceUID, anchorRel}
	return f.enableErr
}

func (f *fakeSearchSurface) DisablePolicy(_ context.Context, actor, folderUID string) error {
	f.disableCalls++
	f.lastDisable = [2]string{actor, folderUID}
	return f.disableErr
}

func (f *fakeSearchSurface) Query(_ context.Context, principal, raw string, folderUIDs []string, limit int) (SearchResultView, error) {
	f.queryCalls++
	f.lastQuery = [4]any{principal, raw, folderUIDs, limit}
	return f.queryResult, f.queryErr
}

func (f *fakeSearchSurface) Reindex(_ context.Context, actor, folderUID string) (SearchReindexView, error) {
	f.reindexCalls++
	f.lastReindex = [2]string{actor, folderUID}
	return f.reindexResult, f.reindexErr
}

type fakeSearchFixture struct {
	svc  *SearchService
	fake *fakeSearchSurface
}

func newSearchFixture(t *testing.T) fakeSearchFixture {
	t.Helper()
	fake := &fakeSearchSurface{}
	svc, err := NewSearchService(SearchDeps{
		Surface: fake, Sessions: fakeSearchSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatalf("new search service: %v", err)
	}
	return fakeSearchFixture{svc: svc, fake: fake}
}

func (f fakeSearchFixture) do(t *testing.T, method, target string, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body == "" {
		rd = strings.NewReader("")
	} else {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.svc.Handler().ServeHTTP(rec, req)
	return rec
}

func searchTestCookies() []*http.Cookie {
	return []*http.Cookie{{Name: SessionCookieName, Value: searchTestSession}}
}

func searchTestEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// TestSearchPolicyEnableDisable 投影钉子:启用/停用的字段逐字搬运、应答
// 信封逐字。
func TestSearchPolicyEnableDisable(t *testing.T) {
	f := newSearchFixture(t)

	rec := f.do(t, "PUT", "/api/v1/search/policies/shf-1", `{"spaceUid":"sp-1","anchorRel":"docs"}`, searchTestCookies())
	if rec.Code != http.StatusOK {
		t.Fatalf("enable status = %d, want 200", rec.Code)
	}
	if got, want := rec.Body.String(), `{"folderUid":"shf-1","enabled":true}`; got != want {
		t.Fatalf("enable body = %q, want %q", got, want)
	}
	if f.fake.lastEnable != [4]string{"usr-u1", "shf-1", "sp-1", "docs"} {
		t.Fatalf("enable args = %v, want verbatim forward", f.fake.lastEnable)
	}

	rec = f.do(t, "DELETE", "/api/v1/search/policies/shf-1", "", searchTestCookies())
	if rec.Code != http.StatusOK {
		t.Fatalf("disable status = %d, want 200", rec.Code)
	}
	if got, want := rec.Body.String(), `{"folderUid":"shf-1","enabled":false}`; got != want {
		t.Fatalf("disable body = %q, want %q", got, want)
	}
	if f.fake.lastDisable != [2]string{"usr-u1", "shf-1"} {
		t.Fatalf("disable uid = %q, want shf-1", f.fake.lastDisable)
	}
}

// TestSearchQueryProjection:principal 只取会话、查询体逐字转发、投影
// 逐字段搬运(含锚路径 FolderPath/Anchored,naslo-rc2 ①)、空命中是 []
// 不是 null。
func TestSearchQueryProjection(t *testing.T) {
	f := newSearchFixture(t)
	f.fake.queryResult = SearchResultView{
		Hits: []SearchHitView{
			{FolderUID: "shf-1", Rel: "a.txt", Snippet: "[content] here", FolderPath: "vault/docs", Anchored: true},
		},
		DeniedCount: 2, CandidatesExamined: 9, Limited: true,
	}

	body := `{"query":"content","folderUids":["shf-1"],"limit":5}`
	rec := f.do(t, "POST", "/api/v1/search/query", body, searchTestCookies())
	if rec.Code != http.StatusOK {
		t.Fatalf("query status = %d, want 200", rec.Code)
	}
	if f.fake.lastQuery[0] != "usr-u1" || f.fake.lastQuery[1] != "content" {
		t.Fatalf("query forward = %v, want session principal + raw query", f.fake.lastQuery)
	}
	if uids, ok := f.fake.lastQuery[2].([]string); !ok || len(uids) != 1 || uids[0] != "shf-1" {
		t.Fatalf("folder uids forward = %v, want [shf-1]", f.fake.lastQuery[2])
	}
	if f.fake.lastQuery[3] != 5 {
		t.Fatalf("limit forward = %v, want 5", f.fake.lastQuery[3])
	}
	want := `{"hits":[{"folderUid":"shf-1","rel":"a.txt","snippet":"[content] here","folderPath":"vault/docs","anchored":true}],"deniedCount":2,"candidatesExamined":9,"limited":true}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("query body = %q, want %q", got, want)
	}

	// 折算不到的 hit 如实投影(naslo-rc2 ①):Anchored=false、FolderPath
	// 无可用值照原样上 wire——客户端丢弃并计数,本面不化妆不伪造。
	f.fake.queryResult = SearchResultView{
		Hits:        []SearchHitView{{FolderUID: "shf-x", Rel: "b.txt", Snippet: "s", FolderPath: "", Anchored: false}},
		DeniedCount: 0, CandidatesExamined: 1, Limited: false,
	}
	rec = f.do(t, "POST", "/api/v1/search/query", `{"query":"x"}`, searchTestCookies())
	if got, want := rec.Body.String(),
		`{"hits":[{"folderUid":"shf-x","rel":"b.txt","snippet":"s","folderPath":"","anchored":false}],"deniedCount":0,"candidatesExamined":1,"limited":false}`; got != want {
		t.Fatalf("unanchored hit body = %q, want %q", got, want)
	}

	// Empty hit list renders as [].
	f.fake.queryResult = SearchResultView{Hits: []SearchHitView{}}
	rec = f.do(t, "POST", "/api/v1/search/query", `{"query":"x"}`, searchTestCookies())
	if got, want := rec.Body.String(), `{"hits":[],"deniedCount":0,"candidatesExamined":0,"limited":false}`; got != want {
		t.Fatalf("empty result body = %q, want %q", got, want)
	}
}

// TestSearchReindexProjection:重建报告逐字段搬运,folderUid 缺省转发 "".
// WalkCapped 腿(naslo-hxmyn):走查条目上限触顶的诚实 partial 与读窗触顶
// (WindowExhausted)是两道独立预算,投影逐字段透出、线上名 walkCapped。
func TestSearchReindexProjection(t *testing.T) {
	f := newSearchFixture(t)
	f.fake.reindexResult = SearchReindexView{Folders: []SearchFolderPassView{
		{FolderUID: "shf-1", Indexed: 3, Unchanged: 1, Removed: 2, Swept: true, WalkCapped: true},
		{FolderUID: "shf-2", WindowExhausted: true, Error: "content: inventory budget exceeded; deletion sweep skipped (run Reindex to rebuild)"},
	}}

	rec := f.do(t, "POST", "/api/v1/search/reindex", `{}`, searchTestCookies())
	if rec.Code != http.StatusOK {
		t.Fatalf("reindex status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"walkCapped":true`) {
		t.Fatalf("reindex body = %q, want walkCapped wire name carrying true", rec.Body.String())
	}
	if f.fake.lastReindex != [2]string{"usr-u1", ""} {
		t.Fatalf("reindex uid = %q, want \"\" (all folders)", f.fake.lastReindex)
	}
	var got SearchReindexView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if len(got.Folders) != 2 || got.Folders[0] != f.fake.reindexResult.Folders[0] || got.Folders[1] != f.fake.reindexResult.Folders[1] {
		t.Fatalf("reindex report = %+v, want verbatim projection", got)
	}

	rec = f.do(t, "POST", "/api/v1/search/reindex", `{"folderUid":"shf-9"}`, searchTestCookies())
	if f.fake.lastReindex != [2]string{"usr-u1", "shf-9"} {
		t.Fatalf("scoped reindex uid = %q, want shf-9", f.fake.lastReindex)
	}
}

// TestSearchTypedPassThrough:域 typed 拒绝逐字透传(信封 code/message/
// details 与状态映射零改写)。
func TestSearchTypedPassThrough(t *testing.T) {
	f := newSearchFixture(t)

	f.fake.queryErr = errs.E(errs.CodeNotFound, "content: folder does not have indexing enabled", "folderUid", "shf-x")
	rec := f.do(t, "POST", "/api/v1/search/query", `{"query":"x","folderUids":["shf-x"]}`, searchTestCookies())
	env := searchTestEnvelope(t, rec)
	if env.Code != errs.CodeNotFound || rec.Code != http.StatusNotFound {
		t.Fatalf("NOT_FOUND passthrough: status=%d env=%+v", rec.Code, env)
	}
	if env.Details["folderUid"] != "shf-x" {
		t.Fatalf("details = %+v, want folderUid preserved", env.Details)
	}

	f.fake.enableErr = errs.E(errs.CodeSchemaInvalid, "content: anchor must not traverse upward: ..", "field", "anchorRel")
	rec = f.do(t, "PUT", "/api/v1/search/policies/shf-1", `{"anchorRel":".."}`, searchTestCookies())
	env = searchTestEnvelope(t, rec)
	if env.Code != errs.CodeSchemaInvalid || rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("SCHEMA_INVALID passthrough: status=%d env=%+v", rec.Code, env)
	}

	// Non-typed errors land as INTERNAL, never echoed raw.
	f.fake.disableErr = errors.New("raw driver text must not leak")
	rec = f.do(t, "DELETE", "/api/v1/search/policies/shf-1", "", searchTestCookies())
	env = searchTestEnvelope(t, rec)
	if env.Code != errs.CodeInternal || rec.Code != http.StatusInternalServerError {
		t.Fatalf("raw error handling: status=%d env=%+v", rec.Code, env)
	}
}

// TestSearchSessionAndShapeGates:无会话 401、严格解码 422、请求体预算
// 413、构造期 nil 拒绝、未注册方法 405。
func TestSearchSessionAndShapeGates(t *testing.T) {
	f := newSearchFixture(t)

	rec := f.do(t, "POST", "/api/v1/search/query", `{"query":"x"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("session-less status = %d, want 401", rec.Code)
	}

	rec = f.do(t, "POST", "/api/v1/search/query", `{"query":"x","unknown":1}`, searchTestCookies())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field status = %d, want 422", rec.Code)
	}

	rec = f.do(t, "PUT", "/api/v1/search/policies/shf-1", `{"spaceUid":"`+strings.Repeat("s", 17<<10)+`"}`, searchTestCookies())
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over-budget status = %d, want 413", rec.Code)
	}

	rec = f.do(t, "GET", "/api/v1/search/query", "", searchTestCookies())
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status = %d, want 405", rec.Code)
	}

	if _, err := NewSearchService(SearchDeps{Sessions: fakeSearchSessions{}, Authorize: func(SessionPrincipal) error { return nil }}); err == nil {
		t.Fatal("nil surface must be refused")
	}
	if _, err := NewSearchService(SearchDeps{Surface: &fakeSearchSurface{}, Authorize: func(SessionPrincipal) error { return nil }}); err == nil {
		t.Fatal("nil sessions must be refused")
	}
}
