package api

// notify_test.go — 站内通知列表面钉测(naslo-9ip):会话门 401 信封、
// 列表信封逐字(canonical JSON 全文钉死)、过滤/分页参数转发与续页锚、
// 参数形状 422、unread 计数信封、read 幂等 204 与 404、CSRF 门(POST
// read 骑 middleware,带回显半环)、路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (bundle_test.go/mobile_test.go 同姿势)。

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
	notifyTestSession = "notify-test-session"
	notifyTestCSRF    = "notify-test-csrf-token"
	notifyTestUID     = "nt-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h" // 25 字符(v013 DDL 形状)
	notifyTestNow     = "2026-10-05T12:00:00.000000000Z"
	// notifyTestOtherSession 解析为 usr-other:个人面转发钉测(naslo-smuz)
	// 用它断言 recipient 跟随会话主体而非任何请求参数。
	notifyTestOtherSession = "notify-test-other-session"
)

// fakeNotifySessions 只认 notifyTestSession(usr-admin)与
// notifyTestOtherSession(usr-other,个人面转发钉测用)。
type fakeNotifySessions struct{}

func (fakeNotifySessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	switch rawToken {
	case notifyTestSession:
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	case notifyTestOtherSession:
		return SessionPrincipal{UID: "usr-other", Name: "other"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "notify-test: invalid session")
}

// fakeNotifyStore 记录收到的查询,回放预置记录/错误。
type fakeNotifyStore struct {
	mu             sync.Mutex
	records        []NotificationRecord
	hasMore        bool
	unread         int
	listErr        error
	readErr        error
	lastQ          NotificationListQuery
	lastRecipient  string
	marked         []string
	markRecipients []string
	readAt         time.Time
}

func (f *fakeNotifyStore) ListNotifications(_ context.Context, recipient string, q NotificationListQuery) ([]NotificationRecord, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastQ = q
	f.lastRecipient = recipient
	if f.listErr != nil {
		return nil, false, f.listErr
	}
	return f.records, f.hasMore, nil
}

func (f *fakeNotifyStore) CountUnreadNotifications(_ context.Context, recipient string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastRecipient = recipient
	return f.unread, nil
}

func (f *fakeNotifyStore) MarkNotificationRead(_ context.Context, uid, recipient string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return f.readErr
	}
	f.marked = append(f.marked, uid)
	f.markRecipients = append(f.markRecipients, recipient)
	f.readAt = at
	return nil
}

type notifyFixture struct {
	svc      *NotificationService
	store    *fakeNotifyStore
	sessions fakeNotifySessions
}

func newNotifyFixture(t *testing.T) *notifyFixture {
	t.Helper()
	f := &notifyFixture{store: &fakeNotifyStore{}}
	svc, err := NewNotificationService(NotificationDeps{
		Store:    f.store,
		Sessions: f.sessions,
		// 重投面(naslo-n6fcc):本文件其余钉测不触发它;门全放行的桩。
		Requeue:   &fakeNotifyRequeueSurface{},
		Authorize: func(context.Context, string) error { return nil },
		Now: func() time.Time {
			n, _ := time.Parse(jsonxTimeLayoutForNotify, notifyTestNow)
			return n
		},
	})
	if err != nil {
		t.Fatalf("notification service: %v", err)
	}
	f.svc = svc
	return f
}

// jsonxTimeLayoutForNotify 与 jsonx.TimeLayout 逐字一致(本地字面量,
// 不跨文件共享非导出引用的纪律不挡公共常量,但钉测要钉字面值)。
const jsonxTimeLayoutForNotify = "2006-01-02T15:04:05.000000000Z07:00"

// notifDo 是本文件的请求助手:带 cookies 与手工头。
func (f *notifyFixture) notifDo(t *testing.T, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body != "" {
		rd = strings.NewReader(body)
	} else {
		rd = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, rd)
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

func sessionCookies(csrf bool) []*http.Cookie {
	c := []*http.Cookie{{Name: SessionCookieName, Value: notifyTestSession}}
	if csrf {
		c = append(c, &http.Cookie{Name: CSRFCookieName, Value: notifyTestCSRF})
	}
	return c
}

func notifEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// TestNotifRequiresSession 钉会话门:无 cookie → 401 信封逐字;无效
// 会话 → 解析器的 typed 401 逐字透传(不折叠成别的回答)。
func TestNotifRequiresSession(t *testing.T) {
	f := newNotifyFixture(t)

	for _, tc := range []struct {
		name string
		do   func() *httptest.ResponseRecorder
	}{
		{"list", func() *httptest.ResponseRecorder {
			return f.notifDo(t, http.MethodGet, "/api/v1/notifications", "", nil, nil)
		}},
		{"unread-count", func() *httptest.ResponseRecorder {
			return f.notifDo(t, http.MethodGet, "/api/v1/notifications/unread-count", "", nil, nil)
		}},
		{"mark-read", func() *httptest.ResponseRecorder {
			return f.notifDo(t, http.MethodPost, "/api/v1/notifications/"+notifyTestUID+"/read", "", nil, nil)
		}},
	} {
		rec := tc.do()
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: no-session status = %d, want 401 (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		env := notifEnvelope(t, rec)
		if env.Code != errs.CodeUnauthorized || env.Message != "notifications: session required" {
			t.Fatalf("%s: envelope = %v/%v, want UNAUTHORIZED verbatim", tc.name, env.Code, env.Message)
		}
	}

	// 无效会话:typed 拒绝逐字透传。
	rec := f.notifDo(t, http.MethodGet, "/api/v1/notifications", "",
		[]*http.Cookie{{Name: SessionCookieName, Value: "bogus"}}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid session status = %d, want 401", rec.Code)
	}
	if env := notifEnvelope(t, rec); env.Message != "notify-test: invalid session" {
		t.Fatalf("invalid session message = %q, want verbatim passthrough", env.Message)
	}
}

// TestNotifListEnvelopeVerbatim 钉列表信封逐字:canonical JSON 全文
// (字段名、时间布局、lastError 逐字、occurrences 照实、缺席字段省略、
// 空集是 [] 不是 null、complete 钉边界)。
func TestNotifListEnvelopeVerbatim(t *testing.T) {
	f := newNotifyFixture(t)
	f.store.records = []NotificationRecord{{
		Seq: 41, UID: notifyTestUID, Kind: "ALERT", IncidentKey: "inc/disk-1",
		Title:    "disk degraded",
		Body:     "SMART reports reallocated sectors",
		Severity: "WARNING", SubjectRef: "st-1", Recipient: "usr-admin", Channel: "email-1",
		State: "FAILED", Attempts: 2, Occurrences: 3,
		LastError: "webhook: 503 service unavailable",
		ReadAt:    "", SentAt: "", // 未读、未发送:事实缺席
		CreatedAt: "2026-10-05T08:00:00.000000000Z",
		UpdatedAt: "2026-10-05T08:05:00.000000000Z",
	}}
	rec := f.notifDo(t, http.MethodGet, "/api/v1/notifications", "", sessionCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	// canonical JSON(结构体字段按声明序)逐字钉死:lastError 原文透传
	// (uty.6),readAt/sentAt 缺席不造零值,seq 不外泄。
	want := `{"notifications":[{"uid":"nt-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h",` +
		`"kind":"ALERT","incidentKey":"inc/disk-1","title":"disk degraded",` +
		`"body":"SMART reports reallocated sectors","severity":"WARNING",` +
		`"subjectRef":"st-1","recipient":"usr-admin","channel":"email-1",` +
		`"state":"FAILED","attempts":2,"occurrences":3,` +
		`"lastError":"webhook: 503 service unavailable",` +
		`"createdAt":"2026-10-05T08:00:00.000000000Z",` +
		`"updatedAt":"2026-10-05T08:05:00.000000000Z"}],"complete":true}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("list body =\n%s\nwant\n%s", got, want)
	}
	// 空表:notifications 是 [],不是 null(§12 契约:集合永远可迭代)。
	f.store.records = nil
	rec = f.notifDo(t, http.MethodGet, "/api/v1/notifications", "", sessionCookies(false), nil)
	if got := rec.Body.String(); got != `{"notifications":[],"complete":true}` {
		t.Fatalf("empty list body = %s", got)
	}
}

// TestNotifListParamsForwarded 钉参数转发与续页锚:state/severity 逐字
// 透传(词汇校验单点在域),limit/cursor 数值化,hasMore=true 时
// nextCursor = 本页最后一行的 seq 且 complete=false。
func TestNotifListParamsForwarded(t *testing.T) {
	f := newNotifyFixture(t)
	f.store.records = []NotificationRecord{
		{Seq: 99, UID: "nt-Newer00000000000000001", State: "FAILED", Title: "newer"},
		{Seq: 77, UID: "nt-Oldest0000000000000002", State: "FAILED", Title: "older"},
	}
	f.store.hasMore = true

	rec := f.notifDo(t, http.MethodGet,
		"/api/v1/notifications?state=FAILED&severity=CRITICAL&limit=25&cursor=120",
		"", sessionCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body %s", rec.Code, rec.Body.String())
	}
	q := f.store.lastQ
	if q.State != "FAILED" || q.Severity != "CRITICAL" || q.Limit != 25 || q.AfterSeq != 120 {
		t.Fatalf("query forwarded = %+v", q)
	}
	want := `{"notifications":[{"uid":"nt-Newer00000000000000001","kind":"","title":"newer",` +
		`"body":"","severity":"","state":"FAILED","attempts":0,"occurrences":0,` +
		`"createdAt":"","updatedAt":""},` +
		`{"uid":"nt-Oldest0000000000000002","kind":"","title":"older",` +
		`"body":"","severity":"","state":"FAILED","attempts":0,"occurrences":0,` +
		`"createdAt":"","updatedAt":""}],` +
		`"nextCursor":"77","complete":false}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("list body =\n%s\nwant\n%s", got, want)
	}
}

// TestNotifListParamValidation 钉参数形状 422 与 typed 透传:非整数
// limit、非 seq 的 cursor 在 schema 边界拒绝;域的词汇拒绝逐字透传。
func TestNotifListParamValidation(t *testing.T) {
	f := newNotifyFixture(t)
	cookies := sessionCookies(false)

	for _, tc := range []struct {
		name, query, field string
	}{
		{"limit not integer", "limit=abc", "limit"},
		{"cursor not integer", "cursor=xyz", "cursor"},
		{"cursor zero", "cursor=0", "cursor"},
		{"cursor negative", "cursor=-5", "cursor"},
	} {
		rec := f.notifDo(t, http.MethodGet, "/api/v1/notifications?"+tc.query, "", cookies, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d, want 422 (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		env := notifEnvelope(t, rec)
		if env.Code != errs.CodeSchemaInvalid {
			t.Fatalf("%s: code = %v, want SCHEMA_INVALID", tc.name, env.Code)
		}
		if env.Details["field"] != tc.field {
			t.Fatalf("%s: details field = %v", tc.name, env.Details["field"])
		}
	}

	// 域 typed 拒绝(越界词汇)逐字透传:api 不复制词汇知识。
	f.store.listErr = errs.E(errs.CodeSchemaInvalid,
		"notify: unknown state filter", "field", "state", "value", "BOGUS")
	rec := f.notifDo(t, http.MethodGet, "/api/v1/notifications?state=BOGUS", "", cookies, nil)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("domain refusal status = %d, want %d", rec.Code, errs.CodeSchemaInvalid.HTTPStatus())
	}
	env := notifEnvelope(t, rec)
	if env.Message != "notify: unknown state filter" || env.Details["value"] != "BOGUS" {
		t.Fatalf("domain refusal envelope = %v", env)
	}
}

// TestNotifUnreadCount 钉计数信封逐字。
func TestNotifUnreadCount(t *testing.T) {
	f := newNotifyFixture(t)
	f.store.unread = 7
	rec := f.notifDo(t, http.MethodGet, "/api/v1/notifications/unread-count", "", sessionCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unread-count status = %d", rec.Code)
	}
	if got := rec.Body.String(); got != `{"unread":7}` {
		t.Fatalf("unread-count body = %s", got)
	}
}

// TestNotifMarkReadIdempotent 钉 read:204 无体、重放同答、uid 与注入
// 时刻到达域面、未知 uid 404 信封逐字。
func TestNotifMarkReadIdempotent(t *testing.T) {
	f := newNotifyFixture(t)
	path := "/api/v1/notifications/" + notifyTestUID + "/read"
	for i := 0; i < 2; i++ {
		rec := f.notifDo(t, http.MethodPost, path, "", sessionCookies(false), nil)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("read #%d status = %d, want 204 (body %s)", i+1, rec.Code, rec.Body.String())
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("read #%d must have no body, got %q", i+1, rec.Body.String())
		}
	}
	if got := f.store.marked; len(got) != 2 || got[0] != notifyTestUID || got[1] != notifyTestUID {
		t.Fatalf("marked = %v", got)
	}
	now, _ := time.Parse(jsonxTimeLayoutForNotify, notifyTestNow)
	if !f.store.readAt.Equal(now) {
		t.Fatalf("read at = %v, want injected now %v", f.store.readAt, now)
	}

	// 未知 uid:typed NOT_FOUND 逐字。
	f.store.readErr = errs.E(errs.CodeNotFound, "notify: notification not found", "uid", "nt-Zz90000000000000000000")
	rec := f.notifDo(t, http.MethodPost, "/api/v1/notifications/nt-Zz90000000000000000000/read", "", sessionCookies(false), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown uid status = %d, want 404", rec.Code)
	}
	env := notifEnvelope(t, rec)
	if env.Code != errs.CodeNotFound || env.Message != "notify: notification not found" {
		t.Fatalf("unknown uid envelope = %v", env)
	}
}

// TestNotifMarkReadBehindCSRF 钉 CSRF 双提交半环:POST read 骑
// CSRFMiddleware——有会话无回显 → 403 门答案逐字;回显一致 → 204;
// GET 是安全方法,带会话不要求回显。
func TestNotifMarkReadBehindCSRF(t *testing.T) {
	f := newNotifyFixture(t)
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

	path := "/api/v1/notifications/" + notifyTestUID + "/read"
	// 门拒绝:三种失败同一个答案(缺头即可代表形状——csrf_test.go 钉全三态)。
	rec := do(http.MethodPost, path, sessionCookies(true), nil)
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
	if len(f.store.marked) != 0 {
		t.Fatal("CSRF-refused read must not reach the store")
	}

	// 回显一致 → 门放行,204。
	rec = do(http.MethodPost, path, sessionCookies(true),
		map[string]string{CSRFHeaderName: notifyTestCSRF})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("csrf echo POST status = %d, want 204 (body %s)", rec.Code, rec.Body.String())
	}
	if len(f.store.marked) != 1 {
		t.Fatalf("marked = %v, want exactly one read", f.store.marked)
	}

	// GET 免回显。
	rec = do(http.MethodGet, "/api/v1/notifications", sessionCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET without csrf echo status = %d, want 200", rec.Code)
	}
}

// TestNotifRoutesRejectWrongMethod 钉方法分派:POST-only 模式上的 GET
// 由 mux 答 405(路由先于一切业务语义)。
func TestNotifRoutesRejectWrongMethod(t *testing.T) {
	f := newNotifyFixture(t)
	rec := f.notifDo(t, http.MethodGet, "/api/v1/notifications/"+notifyTestUID+"/read", "", sessionCookies(false), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET on read endpoint status = %d, want 405", rec.Code)
	}
	rec = f.notifDo(t, http.MethodPost, "/api/v1/notifications", "", sessionCookies(false), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST on list endpoint status = %d, want 405", rec.Code)
	}
}

// TestNotifPersonalScopeForwardsPrincipal 钉个人面转发(naslo-smuz,pkod
// 裁决):列表/未读计数/已读的 recipient 一律取会话主体 UID,不是查询
// 参数——伪造 recipient 参数不改变范围,两个会话各自到达各自的主体。
func TestNotifPersonalScopeForwardsPrincipal(t *testing.T) {
	f := newNotifyFixture(t)
	adminCookies := sessionCookies(false)
	otherCookies := []*http.Cookie{{Name: SessionCookieName, Value: notifyTestOtherSession}}

	// 伪造的 recipient 查询参数被忽略:转发的是会话主体。
	rec := f.notifDo(t, http.MethodGet, "/api/v1/notifications?recipient=usr-victim", "", adminCookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body %s", rec.Code, rec.Body.String())
	}
	if f.store.lastRecipient != "usr-admin" {
		t.Fatalf("list recipient = %q, want session principal usr-admin", f.store.lastRecipient)
	}

	// 未读计数:同一服务面按会话主体到达。
	if _, err := f.store.CountUnreadNotifications(context.Background(), ""); err == nil {
		// 走 HTTP 而非直调:计数 recipient 也必须跟随会话。
	}
	rec = f.notifDo(t, http.MethodGet, "/api/v1/notifications/unread-count", "", otherCookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unread-count status = %d", rec.Code)
	}
	if f.store.lastRecipient != "usr-other" {
		t.Fatalf("unread-count recipient = %q, want session principal usr-other", f.store.lastRecipient)
	}

	// 已读:另一会话对任意 uid 的标读也落在自己的主体名下(域侧 CAS
	// 双条件负责拒绝越标,API 面钉的是"recipient 永远来自会话")。
	rec = f.notifDo(t, http.MethodPost, "/api/v1/notifications/"+notifyTestUID+"/read", "", otherCookies, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("read status = %d, body %s", rec.Code, rec.Body.String())
	}
	if got := f.store.markRecipients[len(f.store.markRecipients)-1]; got != "usr-other" {
		t.Fatalf("read recipient = %q, want session principal usr-other", got)
	}
}
