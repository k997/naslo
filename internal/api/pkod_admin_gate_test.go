package api

// naslo-pkod:通知规则、索引配置/重建、空间基线确认的局部管理角色门。
// 同 t80 钉会话→角色→形状的次序、拒绝零域触达、显式放行、读面边界
// 与构造期 fail-closed。角色查询失败是拒绝,不能当作默认放行。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

type pkodGate struct {
	err   error
	calls []SessionPrincipal
}

func (g *pkodGate) authorize(p SessionPrincipal) error {
	g.calls = append(g.calls, p)
	return g.err
}

func pkodRequest(h http.Handler, method, path, body, session, ifMatch string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func pkodAssertError(t *testing.T, rec *httptest.ResponseRecorder, want *errs.Error) {
	t.Helper()
	body, err := jsonx.CanonicalJSON(want.Envelope())
	if err != nil {
		t.Fatalf("encode expected refusal: %v", err)
	}
	if rec.Code != want.Code.HTTPStatus() || rec.Body.String() != string(body) {
		t.Fatalf("refusal = %d %s, want %d %s", rec.Code, rec.Body.String(), want.Code.HTTPStatus(), body)
	}
}

func TestPkodRulesAdminGate(t *testing.T) {
	const msg = "notification rules: rule management requires the admin role"
	denied := errs.E(errs.CodePermissionDenied, msg, "principal", "usr-admin")
	gate := &pkodGate{err: denied}
	store := &fakeRuleStore{}
	svc, err := NewRulesService(RulesDeps{
		Store: store, Sessions: fakeRulesSessions{}, Authorize: gate.authorize,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := svc.Handler()
	for _, session := range []string{"", "invalid"} {
		for _, tc := range []struct{ method, path, body string }{
			{http.MethodPost, "/api/v1/notification-rules", `{"bogus":1}`},
			{http.MethodDelete, "/api/v1/notification-rules/nr-1", ""},
		} {
			if rec := pkodRequest(h, tc.method, tc.path, tc.body, session, ""); rec.Code != http.StatusUnauthorized {
				t.Fatalf("unresolved session = %d %s, want 401", rec.Code, rec.Body.String())
			}
		}
	}
	if len(gate.calls) != 0 {
		t.Fatalf("unresolved sessions queried management role %d times", len(gate.calls))
	}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/notification-rules", `{"bogus":1}`},
		{http.MethodPost, "/api/v1/notification-rules", `{"name":"faults","recipient":"usr-other","channel":"push","selector":{"kinds":["FAULT"]}}`},
		{http.MethodDelete, "/api/v1/notification-rules/nr-other", ""},
	} {
		pkodAssertError(t, pkodRequest(h, tc.method, tc.path, tc.body, rulesTestSession, ""), denied)
	}
	if len(store.added) != 0 || len(store.removed) != 0 {
		t.Fatalf("denied management reached rule store: add=%v remove=%v", store.added, store.removed)
	}
	for _, p := range gate.calls {
		if p.UID != "usr-admin" {
			t.Fatalf("management principal = %+v, want authenticated usr-admin", p)
		}
	}
	gateCalls := len(gate.calls)
	if rec := pkodRequest(h, http.MethodGet, "/api/v1/notification-rules", "", rulesTestSession, ""); rec.Code != http.StatusOK {
		t.Fatalf("rules list under denied role = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if len(gate.calls) != gateCalls {
		t.Fatal("rules list queried management role")
	}
	gate.err = errs.E(errs.CodeObservationStale, "role evidence unavailable", "reason", "ROLE_READ_FAILED")
	pkodAssertError(t, pkodRequest(h, http.MethodDelete, "/api/v1/notification-rules/nr-1", "", rulesTestSession, ""),
		errs.E(errs.CodeObservationStale, "role evidence unavailable", "reason", "ROLE_READ_FAILED"))
	if len(store.removed) != 0 {
		t.Fatal("failed role evidence reached rule store")
	}
	gate.err = nil
	if rec := pkodRequest(h, http.MethodPost, "/api/v1/notification-rules",
		`{"name":"faults","recipient":"usr-other","channel":"push","selector":{"kinds":["FAULT"]}}`, rulesTestSession, ""); rec.Code != http.StatusCreated {
		t.Fatalf("admin add = %d %s, want 201", rec.Code, rec.Body.String())
	}
	if rec := pkodRequest(h, http.MethodDelete, "/api/v1/notification-rules/nr-other", "", rulesTestSession, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("admin remove = %d %s, want 204", rec.Code, rec.Body.String())
	}
	if len(store.added) != 1 || store.added[0].Recipient != "usr-other" || len(store.removed) != 1 || store.removed[0] != "nr-other" {
		t.Fatalf("admin management forwarding = add:%+v remove:%v", store.added, store.removed)
	}
	if _, err := NewRulesService(RulesDeps{Store: store, Sessions: fakeRulesSessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil rules authorizer = %v, want INTERNAL", err)
	}
}

func TestPkodSearchAdminGate(t *testing.T) {
	const msg = "search: index management requires the admin role"
	denied := errs.E(errs.CodePermissionDenied, msg, "principal", "usr-u1")
	gate := &pkodGate{err: denied}
	surface := &fakeSearchSurface{}
	svc, err := NewSearchService(SearchDeps{
		Surface: surface, Sessions: fakeSearchSessions{}, Authorize: gate.authorize,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := svc.Handler()
	writes := []struct{ method, path, body string }{
		{http.MethodPut, "/api/v1/search/policies/shf-1", `{"bogus":1}`},
		{http.MethodPut, "/api/v1/search/policies/shf-1", `{"spaceUid":"spc-1","anchorRel":"docs"}`},
		{http.MethodDelete, "/api/v1/search/policies/shf-1", ""},
		{http.MethodPost, "/api/v1/search/reindex", `{"bogus":1}`},
		{http.MethodPost, "/api/v1/search/reindex", `{}`},
		{http.MethodPost, "/api/v1/search/reindex", `{"folderUid":"shf-1"}`},
	}
	for _, session := range []string{"", "invalid"} {
		for _, tc := range writes {
			if rec := pkodRequest(h, tc.method, tc.path, tc.body, session, ""); rec.Code != http.StatusUnauthorized {
				t.Fatalf("unresolved session = %d %s, want 401", rec.Code, rec.Body.String())
			}
		}
	}
	if len(gate.calls) != 0 {
		t.Fatalf("unresolved sessions queried management role %d times", len(gate.calls))
	}
	for _, tc := range writes {
		pkodAssertError(t, pkodRequest(h, tc.method, tc.path, tc.body, searchTestSession, ""), denied)
	}
	if surface.enableCalls != 0 || surface.disableCalls != 0 || surface.reindexCalls != 0 {
		t.Fatalf("denied management reached search surface: enable=%d disable=%d reindex=%d", surface.enableCalls, surface.disableCalls, surface.reindexCalls)
	}
	for _, p := range gate.calls {
		if p.UID != "usr-u1" {
			t.Fatalf("management principal = %+v, want authenticated usr-u1", p)
		}
	}
	gateCalls := len(gate.calls)
	if rec := pkodRequest(h, http.MethodPost, "/api/v1/search/query", `{"query":"naslo"}`, searchTestSession, ""); rec.Code != http.StatusOK {
		t.Fatalf("query under denied role = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if len(gate.calls) != gateCalls || surface.queryCalls != 1 || surface.lastQuery[0] != "usr-u1" {
		t.Fatalf("query boundary: gate=%d queryCalls=%d principal=%v", len(gate.calls), surface.queryCalls, surface.lastQuery[0])
	}
	gate.err = errs.E(errs.CodeObservationStale, "role evidence unavailable", "reason", "ROLE_READ_FAILED")
	pkodAssertError(t, pkodRequest(h, http.MethodPost, "/api/v1/search/reindex", `{}`, searchTestSession, ""),
		errs.E(errs.CodeObservationStale, "role evidence unavailable", "reason", "ROLE_READ_FAILED"))
	if surface.reindexCalls != 0 {
		t.Fatal("failed role evidence reached search surface")
	}
	gate.err = nil
	for _, tc := range []struct{ method, path, body string }{writes[1], writes[2], writes[4], writes[5]} {
		if rec := pkodRequest(h, tc.method, tc.path, tc.body, searchTestSession, ""); rec.Code != http.StatusOK {
			t.Fatalf("admin %s %s = %d %s, want 200", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
	if surface.enableCalls != 1 || surface.lastEnable != [4]string{"usr-u1", "shf-1", "spc-1", "docs"} || surface.disableCalls != 1 || surface.lastDisable != [2]string{"usr-u1", "shf-1"} || surface.reindexCalls != 2 || surface.lastReindex != [2]string{"usr-u1", "shf-1"} {
		t.Fatalf("admin search forwarding = %+v", surface)
	}
	if _, err := NewSearchService(SearchDeps{Surface: surface, Sessions: fakeSearchSessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil search authorizer = %v, want INTERNAL", err)
	}
}

func TestPkodStorageBaselineAdminGate(t *testing.T) {
	const msg = "storage: baseline confirmation requires the admin role"
	const path = "/api/v1/storage/spaces/spc-1/baseline"
	denied := errs.E(errs.CodePermissionDenied, msg, "principal", "u-admin")
	gate := &pkodGate{err: denied}
	spaces := &storageStubSpaces{details: map[string]StorageSpaceDetailView{"spc-1": {}}}
	disks := &storageStubDisks{disks: []StorageDiskView{{MajorMinor: "8:16"}}}
	svc, err := NewStorageService(StorageDeps{
		Spaces: spaces, Disks: disks, Sessions: storageStubSessions{}, Authorize: gate.authorize,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := svc.Handler()
	for _, session := range []string{"", "invalid"} {
		if rec := pkodRequest(h, http.MethodPost, path, "", session, ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("unresolved session = %d %s, want 401", rec.Code, rec.Body.String())
		}
	}
	if len(gate.calls) != 0 {
		t.Fatalf("unresolved sessions queried management role %d times", len(gate.calls))
	}
	for _, ifMatch := range []string{"", "v6", "6"} {
		pkodAssertError(t, pkodRequest(h, http.MethodPost, path, "", storageTestSession, ifMatch), denied)
	}
	if len(spaces.baselines) != 0 {
		t.Fatalf("denied management reached baseline surface: %+v", spaces.baselines)
	}
	for _, p := range gate.calls {
		if p.UID != "u-admin" {
			t.Fatalf("management principal = %+v, want authenticated u-admin", p)
		}
	}
	gateCalls := len(gate.calls)
	for _, readPath := range []string{"/api/v1/storage/spaces", "/api/v1/storage/spaces/spc-1", "/api/v1/storage/disks", "/api/v1/storage/disks/8:16"} {
		if rec := pkodRequest(h, http.MethodGet, readPath, "", storageTestSession, ""); rec.Code != http.StatusOK {
			t.Fatalf("read %s under denied role = %d %s, want 200", readPath, rec.Code, rec.Body.String())
		}
	}
	if len(gate.calls) != gateCalls {
		t.Fatal("storage read queried management role")
	}
	gate.err = errs.E(errs.CodeObservationStale, "role evidence unavailable", "reason", "ROLE_READ_FAILED")
	pkodAssertError(t, pkodRequest(h, http.MethodPost, path, "", storageTestSession, "6"),
		errs.E(errs.CodeObservationStale, "role evidence unavailable", "reason", "ROLE_READ_FAILED"))
	if len(spaces.baselines) != 0 {
		t.Fatal("failed role evidence reached baseline surface")
	}
	gate.err = nil
	if rec := pkodRequest(h, http.MethodPost, path, "", storageTestSession, "6"); rec.Code != http.StatusOK {
		t.Fatalf("admin baseline = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if len(spaces.baselines) != 1 || spaces.baselines[0] != (storageBaselineCall{uid: "spc-1", expected: 6, actor: "u-admin"}) {
		t.Fatalf("admin baseline forwarding = %+v", spaces.baselines)
	}
	if _, err := NewStorageService(StorageDeps{Spaces: spaces, Disks: disks, Sessions: storageStubSessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil baseline authorizer = %v, want INTERNAL", err)
	}
}
