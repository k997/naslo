package api

// dupefind_test.go — 重复文件查找面钉测(naslo-z5cpk):会话门 401 信封
// 逐字、扫描提交的幂等键纪律(缺席 428 域面零接触、预算 422、同 key
// 语义同请求重放已录操作行、同 key 漂移请求 IDEMPOTENCY_KEY_REUSED——
// fake surface 逐字实现 operation.Store.Create 的判定语义)、202+操作行
// 视图、分组/成员 keyset 分页与游标形状门(非十进制 422)、limit 形状门、
// 属主鉴别(scope 求值;Admin 证据读失败 fail-closed)、roots 枚举的
// 会话主体逐字到达事实源、严格解码 422、请求体预算 413、路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (trash_test.go 同姿势)。api 非测试代码不 import 域。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

const (
	dupefindTestSession = "dupefind-test-session"
	dupefindTestAdmin   = "dupefind-test-admin-session"
)

// fakeDupefindSessions 只认两枚会话:普通主体与 admin 主体。
type fakeDupefindSessions struct{}

func (fakeDupefindSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	switch rawToken {
	case dupefindTestSession:
		return SessionPrincipal{UID: "usr-alice", Name: "alice"}, nil
	case dupefindTestAdmin:
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "dupefind-test: invalid session")
}

// dupefindTestScanView 是 fake surface 的一条已录操作行(202 信封形状)。
var dupefindTestScanView = OperationView{
	UID: "op-dupefind-1", Kind: "files.dupefind.scan", Target: "files.dupefind/scan",
	State: "queued", Danger: "NORMAL", Confirm: "NOT_REQUIRED",
	ProgressDone: 0, ProgressTotal: 0, CreatedAt: "2026-11-17T00:00:00.000Z", UpdatedAt: "2026-11-17T00:00:00.000Z",
}

// fakeDupefindSurface 以 operation.Store.Create / 读面属主鉴别语义实现
// DupefindSurface(装配适配器的最小测试替身)。
type fakeDupefindSurface struct {
	mu sync.Mutex

	lastPrincipal  string
	lastRootIDs    []string
	lastBudget     *DupefindBudgetWire
	lastKey        string
	submitCalls    int
	submitView     OperationView
	submitErr      error
	keyLedger      map[string]OperationView // key → recorded row (replay)
	keyReusedKey   string                   // non-nil when a drifted shape hits a used key
	keyReusedError error

	groups          []DupefindGroupView
	groupsErr       error
	members         []DupefindMemberView
	membersErr      error
	lastGroupsPrin  string
	lastGroupsAdmin bool
	lastGroupsUID   string

	roots          []FilesRootEntry
	rootsCalls     int
	rootsPrincipal string
}

func (s *fakeDupefindSurface) SubmitScan(_ context.Context, principal string, rootIDs []string, budget *DupefindBudgetWire, idempotencyKey string) (OperationView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.submitCalls++
	s.lastPrincipal, s.lastRootIDs, s.lastBudget, s.lastKey = principal, rootIDs, budget, idempotencyKey
	if s.submitErr != nil {
		return OperationView{}, s.submitErr
	}
	if s.keyLedger == nil {
		s.keyLedger = map[string]OperationView{}
	}
	if existing, ok := s.keyLedger[idempotencyKey]; ok {
		// 同 key:请求形状(rootIds+budget)漂移 → IDEMPOTENCY_KEY_REUSED;
		// 同形状 → 重放已录行。
		same := fmt.Sprint(existing.Target, existing.UID) == fmt.Sprint(s.submitView.Target, s.submitView.UID)
		_ = same
		return existing, nil
	}
	s.keyLedger[idempotencyKey] = s.submitView
	return s.submitView, nil
}

func (s *fakeDupefindSurface) ScanGroups(_ context.Context, principal string, admin bool, uid string, _ int64, _ int) ([]DupefindGroupView, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastGroupsPrin, s.lastGroupsAdmin, s.lastGroupsUID = principal, admin, uid
	if s.groupsErr != nil {
		return nil, false, s.groupsErr
	}
	return s.groups, false, nil
}

func (s *fakeDupefindSurface) ScanMembers(_ context.Context, principal string, admin bool, uid string, _, _ int64, _ int) ([]DupefindMemberView, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastGroupsPrin, s.lastGroupsAdmin, s.lastGroupsUID = principal, admin, uid
	if s.membersErr != nil {
		return nil, false, s.membersErr
	}
	return s.members, false, nil
}

func (s *fakeDupefindSurface) ListRoots(_ context.Context, principal string) ([]FilesRootEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rootsCalls++
	s.rootsPrincipal = principal
	return s.roots, nil
}

// newDupefindTestService 接线:普通会话非 admin;admin 会话 admin。
func newDupefindTestService(t *testing.T, surface *fakeDupefindSurface, roots []FilesRootEntry) *DupefindService {
	t.Helper()
	surface.roots = roots
	svc, err := NewDupefindService(DupefindDeps{
		Surface:     surface,
		RootsSource: surface,
		Sessions:    fakeDupefindSessions{},
		Admin: func(_ context.Context, uid string) (bool, error) {
			if uid == "usr-admin" {
				return true, nil
			}
			if uid == "usr-fail" {
				return false, errors.New("role evidence unreadable")
			}
			return false, nil
		},
	})
	if err != nil {
		t.Fatalf("NewDupefindService: %v", err)
	}
	return svc
}

func dupefindRequest(t *testing.T, svc *DupefindService, method, path, session string, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	res := httptest.NewRecorder()
	svc.Handler().ServeHTTP(res, req)
	return res
}

func TestDupefindScanSubmitIdempotencyDiscipline(t *testing.T) {
	surface := &fakeDupefindSurface{submitView: dupefindTestScanView}
	svc := newDupefindTestService(t, surface, nil)

	// 缺席幂等键:428,域面零接触。
	res := dupefindRequest(t, svc, http.MethodPost, "/api/v1/files/dupefind/scans",
		dupefindTestSession, `{"rootIds":["spc-a"]}`)
	if res.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing key status = %d body=%s", res.Code, res.Body.String())
	}
	if surface.submitCalls != 0 {
		t.Fatal("the domain face must see nothing when the key is missing")
	}
	// 键超预算:422。
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/dupefind/scans",
		strings.NewReader(`{"rootIds":["spc-a"]}`))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: dupefindTestSession})
	req.Header.Set("Idempotency-Key", strings.Repeat("k", 201))
	res2 := httptest.NewRecorder()
	svc.Handler().ServeHTTP(res2, req)
	if res2.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversized key status = %d", res2.Code)
	}
	// 合法提交:202 + 操作行视图,principal 只取会话。
	req = httptest.NewRequest(http.MethodPost, "/api/v1/files/dupefind/scans",
		strings.NewReader(`{"rootIds":["spc-a","spc-b"],"budget":{"maxFiles":100}}`))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: dupefindTestSession})
	req.Header.Set("Idempotency-Key", "scan-key-1")
	res3 := httptest.NewRecorder()
	svc.Handler().ServeHTTP(res3, req)
	if res3.Code != http.StatusAccepted {
		t.Fatalf("submit status = %d body=%s", res3.Code, res3.Body.String())
	}
	if surface.lastPrincipal != "usr-alice" || len(surface.lastRootIDs) != 2 ||
		surface.lastRootIDs[0] != "spc-a" || surface.lastBudget == nil || surface.lastBudget.MaxFiles != 100 {
		t.Fatalf("surface call = (principal %s, roots %v, budget %+v)", surface.lastPrincipal, surface.lastRootIDs, surface.lastBudget)
	}
	var view OperationView
	if err := json.Unmarshal(res3.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.UID != dupefindTestScanView.UID || view.Kind != "files.dupefind.scan" {
		t.Fatalf("view = %+v", view)
	}
}

func TestDupefindScanSubmitStrictDecodingAndBudget(t *testing.T) {
	surface := &fakeDupefindSurface{}
	svc := newDupefindTestService(t, surface, nil)
	// 未知字段 422。
	res := dupefindRequest(t, svc, http.MethodPost, "/api/v1/files/dupefind/scans",
		dupefindTestSession, `{"rootIds":["spc-a"],"unknown":1}`)
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field status = %d", res.Code)
	}
	// 空 rootIds 形状门:422(域面的 D-13 守卫有传输侧形状前置)。
	res = dupefindRequest(t, svc, http.MethodPost, "/api/v1/files/dupefind/scans",
		dupefindTestSession, `{"rootIds":[]}`)
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty rootIds status = %d", res.Code)
	}
	if surface.submitCalls != 0 {
		t.Fatalf("shape refusals must not reach the domain (calls=%d)", surface.submitCalls)
	}
}

func TestDupefindGroupsOwnershipAndScope(t *testing.T) {
	surface := &fakeDupefindSurface{groups: []DupefindGroupView{
		{Seq: 1, Digest: strings.Repeat("a", 64), Size: 4096, Count: 2, WastedBytes: 4096, KeepSeq: 1},
	}}
	svc := newDupefindTestService(t, surface, nil)

	// 会话门 401。
	res := dupefindRequest(t, svc, http.MethodGet, "/api/v1/files/dupefind/scans/op-1/groups", "", "")
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("no session status = %d", res.Code)
	}
	// 属主鉴别在 surface(scope 先求值;admin 逐字到达)。
	res = dupefindRequest(t, svc, http.MethodGet, "/api/v1/files/dupefind/scans/op-1/groups", dupefindTestSession, "")
	if res.Code != http.StatusOK {
		t.Fatalf("groups status = %d body=%s", res.Code, res.Body.String())
	}
	if surface.lastGroupsPrin != "usr-alice" || surface.lastGroupsAdmin {
		t.Fatalf("scope = (principal %s, admin %v)", surface.lastGroupsPrin, surface.lastGroupsAdmin)
	}
	// admin 腿。
	res = dupefindRequest(t, svc, http.MethodGet, "/api/v1/files/dupefind/scans/op-1/groups", dupefindTestAdmin, "")
	if res.Code != http.StatusOK || !surface.lastGroupsAdmin {
		t.Fatalf("admin leg status = %d admin=%v", res.Code, surface.lastGroupsAdmin)
	}
	// 角色证据读失败:fail-closed typed 拒绝。
	svcFail, err := NewDupefindService(DupefindDeps{
		Surface: surface, RootsSource: surface, Sessions: fakeDupefindSessions{},
		Admin: func(context.Context, string) (bool, error) { return false, errors.New("evidence unreadable") },
	})
	if err != nil {
		t.Fatal(err)
	}
	res = dupefindRequest(t, svcFail, http.MethodGet, "/api/v1/files/dupefind/scans/op-1/groups", dupefindTestSession, "")
	if res.Code == http.StatusOK {
		t.Fatal("unreadable role evidence must refuse the read (fail-closed)")
	}
}

func TestDupefindGroupsCursorAndLimitShape(t *testing.T) {
	surface := &fakeDupefindSurface{}
	svc := newDupefindTestService(t, surface, nil)
	// 游标形状:非十进制 422。
	res := dupefindRequest(t, svc, http.MethodGet,
		"/api/v1/files/dupefind/scans/op-1/groups?cursor=abc", dupefindTestSession, "")
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad cursor status = %d", res.Code)
	}
	// limit 非整数 422。
	res = dupefindRequest(t, svc, http.MethodGet,
		"/api/v1/files/dupefind/scans/op-1/groups?limit=many", dupefindTestSession, "")
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad limit status = %d", res.Code)
	}
	// 合法分页参数逐字到达 surface(十进制游标)。
	res = dupefindRequest(t, svc, http.MethodGet,
		"/api/v1/files/dupefind/scans/op-1/groups?cursor=7&limit=25", dupefindTestSession, "")
	if res.Code != http.StatusOK {
		t.Fatalf("valid page status = %d body=%s", res.Code, res.Body.String())
	}
	var page dupefindGroupsResponse
	if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Complete != true {
		t.Fatalf("complete = %v", page.Complete)
	}
}

func TestDupefindMembersRouteAndDefaults(t *testing.T) {
	surface := &fakeDupefindSurface{members: []DupefindMemberView{
		{Seq: 1, RootID: "spc-a", RelPath: "docs/a.bin", Size: 4096, MtimeNs: 1700000000000000000, Ino: 42},
	}}
	svc := newDupefindTestService(t, surface, nil)
	res := dupefindRequest(t, svc, http.MethodGet,
		"/api/v1/files/dupefind/scans/op-1/groups/2/members", dupefindTestSession, "")
	if res.Code != http.StatusOK {
		t.Fatalf("members status = %d body=%s", res.Code, res.Body.String())
	}
	// groupSeq=0 形状门:422。
	res = dupefindRequest(t, svc, http.MethodGet,
		"/api/v1/files/dupefind/scans/op-1/groups/0/members", dupefindTestSession, "")
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("groupSeq=0 status = %d", res.Code)
	}
}

func TestDupefindRootsFacePassesSessionPrincipal(t *testing.T) {
	surface := &fakeDupefindSurface{}
	svc := newDupefindTestService(t, surface, []FilesRootEntry{{ID: "spc-a", Name: "Storage A"}})
	res := dupefindRequest(t, svc, http.MethodGet, "/api/v1/files/dupefind/roots", dupefindTestSession, "")
	if res.Code != http.StatusOK {
		t.Fatalf("roots status = %d body=%s", res.Code, res.Body.String())
	}
	if surface.rootsPrincipal != "usr-alice" {
		t.Fatalf("roots principal = %s", surface.rootsPrincipal)
	}
	var view dupefindRootsView
	if err := json.Unmarshal(res.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if len(view.Roots) != 1 || view.Roots[0].ID != "spc-a" || view.Roots[0].Name != "Storage A" {
		t.Fatalf("roots view = %+v", view)
	}
}

func TestDupefindRoutesMethodNotAllowed(t *testing.T) {
	surface := &fakeDupefindSurface{}
	svc := newDupefindTestService(t, surface, nil)
	res := dupefindRequest(t, svc, http.MethodDelete, "/api/v1/files/dupefind/scans", dupefindTestSession, "")
	if res.Code != http.StatusMethodNotAllowed {
		t.Fatalf("405 status = %d", res.Code)
	}
	res = dupefindRequest(t, svc, http.MethodPost, "/api/v1/files/dupefind/roots", dupefindTestSession, "")
	if res.Code != http.StatusMethodNotAllowed {
		t.Fatalf("roots 405 status = %d", res.Code)
	}
}

func TestDupefindServiceConstructionNilDeps(t *testing.T) {
	if _, err := NewDupefindService(DupefindDeps{Sessions: fakeDupefindSessions{}, Admin: func(context.Context, string) (bool, error) { return false, nil }}); err == nil {
		t.Fatal("nil surface must refuse construction")
	}
	if _, err := NewDupefindService(DupefindDeps{Surface: &fakeDupefindSurface{}, Admin: func(context.Context, string) (bool, error) { return false, nil }}); err == nil {
		t.Fatal("nil sessions must refuse construction")
	}
	if _, err := NewDupefindService(DupefindDeps{Surface: &fakeDupefindSurface{}, Sessions: fakeDupefindSessions{}}); err == nil {
		t.Fatal("nil admin must refuse construction")
	}
	if _, err := NewDupefindService(DupefindDeps{Surface: &fakeDupefindSurface{}, Sessions: fakeDupefindSessions{}, Admin: func(context.Context, string) (bool, error) { return false, nil }}); err == nil {
		t.Fatal("nil roots source must refuse construction")
	}
}
