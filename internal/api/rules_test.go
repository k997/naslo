package api

// rules_test.go — 通知订阅规则 CRUD 面钉测(naslo-04v):会话门 401 信封
// 逐字、注册/列表/撤销信封逐字(canonical JSON)、spec 逐字转发、
// 域 ValidateRule typed 拒绝透传(SCHEMA_INVALID 422)、请求体严格解码
// (unknown field 422、预算 413、Content-Type 415)、DELETE 204/404、
// 路由 405。stub 全部本文件独立命名(与并行改动文件零共享符号)。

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
	rulesTestSession = "rules-test-session"
	rulesTestNow     = "2026-10-05T12:00:00.000000000Z"
	rulesTestUID     = "nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h" // 25 字符(AddRule 铸造形状)
)

// fakeRulesSessions 只认 rulesTestSession。
type fakeRulesSessions struct{}

func (fakeRulesSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == rulesTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "rules-test: invalid session")
}

// fakeRuleStore 记录收到的 principal 与 spec,回放预置规则/错误。
type fakeRuleStore struct {
	mu        sync.Mutex
	rules     []NotificationRule
	added     []NotificationRuleSpec
	actors    []string
	removed   []string
	remActors []string
	addErr    error
	listErr   error
	remErr    error
}

func (f *fakeRuleStore) ListNotificationRules(context.Context) ([]NotificationRule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.rules, nil
}

func (f *fakeRuleStore) AddNotificationRule(_ context.Context, principal string, spec NotificationRuleSpec) (NotificationRule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.addErr != nil {
		return NotificationRule{}, f.addErr
	}
	f.actors = append(f.actors, principal)
	f.added = append(f.added, spec)
	return NotificationRule{
		UID:       rulesTestUID,
		Name:      spec.Name,
		Recipient: spec.Recipient,
		Channel:   spec.Channel,
		Selector:  spec.Selector,
		CreatedAt: rulesTestNow,
		UpdatedAt: rulesTestNow,
	}, nil
}

func (f *fakeRuleStore) RemoveNotificationRule(_ context.Context, principal, uid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.remErr != nil {
		return f.remErr
	}
	f.remActors = append(f.remActors, principal)
	f.removed = append(f.removed, uid)
	return nil
}

type rulesFixture struct {
	svc   *RulesService
	store *fakeRuleStore
}

func newRulesFixture(t *testing.T) *rulesFixture {
	t.Helper()
	f := &rulesFixture{store: &fakeRuleStore{}}
	svc, err := NewRulesService(RulesDeps{
		Store:     f.store,
		Sessions:  fakeRulesSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, rulesTestNow)
			return n
		},
	})
	if err != nil {
		t.Fatalf("rules service: %v", err)
	}
	f.svc = svc
	return f
}

func (f *rulesFixture) do(t *testing.T, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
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

func rulesSessionCookies() []*http.Cookie {
	return []*http.Cookie{{Name: SessionCookieName, Value: rulesTestSession}}
}

func rulesEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// TestRulesRequiresSession 钉会话门:GET/POST/DELETE 无 cookie → 401
// 信封逐字;无效会话 → 解析器 typed 401 逐字透传(不折叠成别的回答)。
func TestRulesRequiresSession(t *testing.T) {
	f := newRulesFixture(t)

	for _, tc := range []struct {
		name, method, path string
	}{
		{"list", http.MethodGet, "/api/v1/notification-rules"},
		{"add", http.MethodPost, "/api/v1/notification-rules"},
		{"remove", http.MethodDelete, "/api/v1/notification-rules/" + rulesTestUID},
	} {
		rec := f.do(t, tc.method, tc.path, "", nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: no-session status = %d, want 401 (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		env := rulesEnvelope(t, rec)
		if env.Code != errs.CodeUnauthorized || env.Message != "notification rules: session required" {
			t.Fatalf("%s: envelope = %v/%v, want UNAUTHORIZED verbatim", tc.name, env.Code, env.Message)
		}
	}

	rec := f.do(t, http.MethodGet, "/api/v1/notification-rules", "",
		[]*http.Cookie{{Name: SessionCookieName, Value: "bogus"}}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid session status = %d, want 401", rec.Code)
	}
	if env := rulesEnvelope(t, rec); env.Message != "rules-test: invalid session" {
		t.Fatalf("invalid session message = %q, want verbatim passthrough", env.Message)
	}
}

// TestRulesListEnvelopeVerbatim 钉列表信封逐字:canonical JSON 全文
// (字段声明序、时间布局、空数组省略、空集 [] 不是 null)。
func TestRulesListEnvelopeVerbatim(t *testing.T) {
	f := newRulesFixture(t)
	f.store.rules = []NotificationRule{{
		UID:       rulesTestUID,
		Name:      "disk warnings",
		Recipient: "usr-admin",
		Channel:   "email-1",
		Selector:  NotificationRuleSelector{Severities: []string{"WARNING"}, Kinds: []string{"ALERT"}},
		CreatedAt: "2026-10-05T08:00:00.000000000Z",
		UpdatedAt: "2026-10-05T08:00:00.000000000Z",
	}}
	rec := f.do(t, http.MethodGet, "/api/v1/notification-rules", "", rulesSessionCookies(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"rules":[{"uid":"nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h","name":"disk warnings",` +
		`"recipient":"usr-admin","channel":"email-1",` +
		`"selector":{"severities":["WARNING"],"kinds":["ALERT"]},` +
		`"createdAt":"2026-10-05T08:00:00.000000000Z",` +
		`"updatedAt":"2026-10-05T08:00:00.000000000Z"}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("list body =\n%s\nwant\n%s", got, want)
	}

	f.store.rules = nil
	rec = f.do(t, http.MethodGet, "/api/v1/notification-rules", "", rulesSessionCookies(), nil)
	if got := rec.Body.String(); got != `{"rules":[]}` {
		t.Fatalf("empty list body = %s, want rules:[] not null", got)
	}
}

// TestRulesAddForwardsSpecVerbatim 钉注册:201 + 规则投影逐字;spec
// (含 selector 词汇数组)逐字到达域面;uid/时间由服务端铸造出现在
// 投影里。
func TestRulesAddForwardsSpecVerbatim(t *testing.T) {
	f := newRulesFixture(t)
	body := `{"name":"disk warnings","recipient":"usr-admin","channel":"email-1",` +
		`"selector":{"severities":["WARNING","CRITICAL"],"kinds":["ALERT"],"subjectPrefix":"st-"}}`
	rec := f.do(t, http.MethodPost, "/api/v1/notification-rules", body,
		rulesSessionCookies(), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("add status = %d (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"uid":"nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h","name":"disk warnings",` +
		`"recipient":"usr-admin","channel":"email-1",` +
		`"selector":{"severities":["WARNING","CRITICAL"],"kinds":["ALERT"],"subjectPrefix":"st-"},` +
		`"createdAt":"2026-10-05T12:00:00.000000000Z",` +
		`"updatedAt":"2026-10-05T12:00:00.000000000Z"}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("add body =\n%s\nwant\n%s", got, want)
	}
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	if len(f.store.added) != 1 {
		t.Fatalf("spec not forwarded: %+v", f.store.added)
	}
	// 认证主体逐字到达域面(装配据此登记 notify.rule.add 审计 actor)。
	if len(f.store.actors) != 1 || f.store.actors[0] != "usr-admin" {
		t.Fatalf("principal forwarded = %v, want [usr-admin]", f.store.actors)
	}
	got := f.store.added[0]
	if got.Name != "disk warnings" || got.Recipient != "usr-admin" || got.Channel != "email-1" {
		t.Fatalf("spec forwarded = %+v", got)
	}
	if len(got.Selector.Severities) != 2 || got.Selector.Severities[0] != "WARNING" ||
		got.Selector.Severities[1] != "CRITICAL" ||
		len(got.Selector.Kinds) != 1 || got.Selector.Kinds[0] != "ALERT" ||
		got.Selector.SubjectPrefix != "st-" {
		t.Fatalf("selector forwarded = %+v, want verbatim", got.Selector)
	}
}

// TestRulesAddDomainRefusalPassthrough 钉 ValidateRule typed 拒绝逐字
// 透传:firehose selector(零条件)是域裁决,api 零复制。
func TestRulesAddDomainRefusalPassthrough(t *testing.T) {
	f := newRulesFixture(t)
	f.store.addErr = errs.E(errs.CodeSchemaInvalid,
		"notify: rule rejected: selector must carry at least one criterion")
	rec := f.do(t, http.MethodPost, "/api/v1/notification-rules",
		`{"name":"x","recipient":"u","channel":"c","selector":{}}`,
		rulesSessionCookies(), map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if env := rulesEnvelope(t, rec); env.Code != errs.CodeSchemaInvalid ||
		env.Message != "notify: rule rejected: selector must carry at least one criterion" {
		t.Fatalf("envelope = %v, want domain refusal verbatim", env)
	}
}

// TestRulesAddStrictBody 钉请求体纪律:unknown field 422(SCHEMA_INVALID,
// 消息含 "document rejected")、空体 422、预算 413、Content-Type 415。
func TestRulesAddStrictBody(t *testing.T) {
	f := newRulesFixture(t)
	jsonType := map[string]string{"Content-Type": "application/json"}
	cookies := rulesSessionCookies()

	rec := f.do(t, http.MethodPost, "/api/v1/notification-rules",
		`{"name":"x","recipient":"u","channel":"c","selector":{"kinds":["ALERT"]},"bogus":true}`,
		cookies, jsonType)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown-field status = %d (body %s)", rec.Code, rec.Body.String())
	}
	if env := rulesEnvelope(t, rec); env.Code != errs.CodeSchemaInvalid {
		t.Fatalf("unknown-field code = %v, want SCHEMA_INVALID", env.Code)
	}

	rec = f.do(t, http.MethodPost, "/api/v1/notification-rules", "", cookies, jsonType)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty-body status = %d (body %s)", rec.Code, rec.Body.String())
	}

	oversized := `{"name":"` + strings.Repeat("n", 9000) + `"}`
	rec = f.do(t, http.MethodPost, "/api/v1/notification-rules", oversized, cookies, jsonType)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status = %d, want 413 (body %s)", rec.Code, rec.Body.String())
	}
	if env := rulesEnvelope(t, rec); env.Code != errs.CodePayloadTooLarge {
		t.Fatalf("oversize code = %v, want PAYLOAD_TOO_LARGE", env.Code)
	}

	rec = f.do(t, http.MethodPost, "/api/v1/notification-rules",
		`{"name":"x"}`, cookies, map[string]string{"Content-Type": "text/plain"})
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("content-type status = %d, want 415", rec.Code)
	}
}

// TestRulesRemove 钉撤销:204 无体、uid 逐字到达域面、未知 uid 404
// 信封逐字透传。
func TestRulesRemove(t *testing.T) {
	f := newRulesFixture(t)
	path := "/api/v1/notification-rules/" + rulesTestUID

	rec := f.do(t, http.MethodDelete, path, "", rulesSessionCookies(), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remove status = %d (body %s)", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("204 must carry no body, got %q", rec.Body.String())
	}
	f.store.mu.Lock()
	got := append([]string(nil), f.store.removed...)
	gotActors := append([]string(nil), f.store.remActors...)
	f.store.mu.Unlock()
	if len(got) != 1 || got[0] != rulesTestUID {
		t.Fatalf("uid forwarded = %v, want [%s]", got, rulesTestUID)
	}
	// 认证主体逐字到达域面(notify.rule.remove 审计 actor 的事实源)。
	if len(gotActors) != 1 || gotActors[0] != "usr-admin" {
		t.Fatalf("principal forwarded = %v, want [usr-admin]", gotActors)
	}

	f.store.remErr = errs.E(errs.CodeNotFound, "notify: rule not found", "uid", "nr-missing")
	rec = f.do(t, http.MethodDelete, "/api/v1/notification-rules/nr-missing", "", rulesSessionCookies(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown uid status = %d, want 404", rec.Code)
	}
	if env := rulesEnvelope(t, rec); env.Code != errs.CodeNotFound || env.Message != "notify: rule not found" {
		t.Fatalf("unknown uid envelope = %v, want domain 404 verbatim", env)
	}
}

// TestRulesMethodNotImplemented 钉路由:未注册方法一律 405(方法+路径
// 模式,notify.go/sync.go 同语义)。
func TestRulesMethodNotImplemented(t *testing.T) {
	f := newRulesFixture(t)
	rec := f.do(t, http.MethodPut, "/api/v1/notification-rules", "", rulesSessionCookies(), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT status = %d, want 405", rec.Code)
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/notification-rules/"+rulesTestUID, "", rulesSessionCookies(), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PATCH status = %d, want 405", rec.Code)
	}
}
