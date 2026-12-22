package api

// bundle_test.go — 支持包传输面钉测:授权门、一次性下载在传输边缘的
// 强制、actor 绑定反枚举、token 卫生(应答只在首刻携带 token)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/support"
)

type fakeBundleSessions struct {
	tokens map[string]BundlePrincipal
}

func (f *fakeBundleSessions) ResolveSession(rawToken string, now time.Time) (BundlePrincipal, error) {
	p, ok := f.tokens[rawToken]
	if !ok {
		return BundlePrincipal{}, errs.E(errs.CodeUnauthorized, "support: invalid session")
	}
	return p, nil
}

type bundleFixture struct {
	svc      *BundleService
	exporter *support.Exporter
	sessions *fakeBundleSessions
	denied   *bool
}

func newBundleFixture(t *testing.T) *bundleFixture {
	t.Helper()
	builder := support.NewBuilder()
	builder.Register("build", func(context.Context, support.Level) (support.Content, error) {
		return support.Content{"version": "1.2.3"}, nil
	})
	exporter, err := support.NewExporter(t.TempDir(), time.Now)
	if err != nil {
		t.Fatalf("exporter: %v", err)
	}
	sessions := &fakeBundleSessions{tokens: map[string]BundlePrincipal{
		"sess-alice": {UID: "usr-alice", Name: "alice"},
		"sess-bob":   {UID: "usr-bob", Name: "bob"},
	}}
	f := &bundleFixture{exporter: exporter, sessions: sessions}
	f.svc, err = NewBundleService(BundleDeps{
		Builder:  builder,
		Exporter: exporter,
		Sessions: sessions,
		Authorize: func(p BundlePrincipal) error {
			if f.denied != nil && *f.denied {
				return errs.E(errs.CodePermissionDenied, "support: export requires the admin role")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("bundle service: %v", err)
	}
	return f
}

func (f *bundleFixture) get(t *testing.T, session, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	f.svc.Handler().ServeHTTP(rec, req)
	return rec
}

func (f *bundleFixture) post(t *testing.T, session, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	f.svc.Handler().ServeHTTP(rec, req)
	return rec
}

func TestBundleRequiresSessionAndAuthorization(t *testing.T) {
	f := newBundleFixture(t)
	if rec := f.post(t, "", "/api/v1/support/bundles", `{"level":"basic"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session status = %d, want 401", rec.Code)
	}
	if rec := f.get(t, "", "/api/v1/support/bundles/sbg-x"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session status status = %d, want 401", rec.Code)
	}
	denied := true
	f.denied = &denied
	rec := f.post(t, "sess-alice", "/api/v1/support/bundles", `{"level":"basic"}`)
	if rec.Code != errs.CodePermissionDenied.HTTPStatus() {
		t.Fatalf("denied export status = %d, want %d", rec.Code, errs.CodePermissionDenied.HTTPStatus())
	}
	if !strings.Contains(rec.Body.String(), "PERMISSION_DENIED") {
		t.Fatalf("denied export body = %s", rec.Body.String())
	}
}

func TestBundleExportReturnsTokenOnce(t *testing.T) {
	f := newBundleFixture(t)
	rec := f.post(t, "sess-alice", "/api/v1/support/bundles", `{"level":"basic"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("export status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp exportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Token) != 64 || resp.ID == "" || resp.Status != "available" {
		t.Fatalf("export response = %+v", resp)
	}
	// token 卫生:后续应答不再携带 token 原文(status 无 token 字段)。
	stRec := f.get(t, "sess-alice", "/api/v1/support/bundles/"+resp.ID)
	if strings.Contains(stRec.Body.String(), resp.Token) {
		t.Fatalf("status response leaks the raw token: %s", stRec.Body.String())
	}
	if strings.Contains(stRec.Body.String(), `"token"`) {
		t.Fatalf("status response carries a token field: %s", stRec.Body.String())
	}
}

func TestBundleDownloadIsOneShotAtTransportEdge(t *testing.T) {
	f := newBundleFixture(t)
	rec := f.post(t, "sess-alice", "/api/v1/support/bundles", `{"level":"basic"}`)
	var resp exportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	dl := f.get(t, "sess-alice", "/api/v1/support/bundles/"+resp.ID+"/download?token="+resp.Token)
	if dl.Code != http.StatusOK {
		t.Fatalf("download status = %d body=%s", dl.Code, dl.Body.String())
	}
	if !strings.Contains(dl.Body.String(), `"version":"1.2.3"`) {
		t.Fatalf("download body = %s", dl.Body.String())
	}
	if cd := dl.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Fatalf("content-disposition = %q", cd)
	}
	// 诊断内容按私密下载面拒绝中间层缓存(naslo-s1wgb)。
	if cc := dl.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("download cache-control = %q", cc)
	}
	// 第二次下载:同 token → 410 CONSUMED(类型化事实,不冒充 expired)。
	dl2 := f.get(t, "sess-alice", "/api/v1/support/bundles/"+resp.ID+"/download?token="+resp.Token)
	if dl2.Code != http.StatusGone || !strings.Contains(dl2.Body.String(), "SUPPORT_GRANT_CONSUMED") {
		t.Fatalf("second download = %d %s, want 410 SUPPORT_GRANT_CONSUMED", dl2.Code, dl2.Body.String())
	}
	// 状态读面:consumed。
	st := f.get(t, "sess-alice", "/api/v1/support/bundles/"+resp.ID)
	if !strings.Contains(st.Body.String(), `"status":"consumed"`) {
		t.Fatalf("status = %s", st.Body.String())
	}
}

func TestBundleDownloadWrongTokenShapeAndValue(t *testing.T) {
	f := newBundleFixture(t)
	rec := f.post(t, "sess-alice", "/api/v1/support/bundles", `{"level":"basic"}`)
	var resp exportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	// 形状不对:422,不惊动 store。
	short := f.get(t, "sess-alice", "/api/v1/support/bundles/"+resp.ID+"/download?token=abc")
	if short.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad token shape = %d, want 422", short.Code)
	}
	// 形状对、值不对:401,grant 不被消费。
	wrong := f.get(t, "sess-alice", "/api/v1/support/bundles/"+resp.ID+"/download?token="+strings.Repeat("0", 64))
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d, want 401", wrong.Code)
	}
	st := f.get(t, "sess-alice", "/api/v1/support/bundles/"+resp.ID)
	if !strings.Contains(st.Body.String(), `"status":"available"`) {
		t.Fatalf("wrong token consumed the grant: %s", st.Body.String())
	}
}

func TestBundleActorBindingAntiEnumeration(t *testing.T) {
	f := newBundleFixture(t)
	rec := f.post(t, "sess-alice", "/api/v1/support/bundles", `{"level":"basic"}`)
	var resp exportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	// bob 对 alice 的 grant:status 与 download 都是同一 404。
	st := f.get(t, "sess-bob", "/api/v1/support/bundles/"+resp.ID)
	dl := f.get(t, "sess-bob", "/api/v1/support/bundles/"+resp.ID+"/download?token="+resp.Token)
	if st.Code != http.StatusNotFound || dl.Code != http.StatusNotFound {
		t.Fatalf("foreign actor status/download = %d/%d, want 404/404", st.Code, dl.Code)
	}
	if st.Body.String() != f.get(t, "sess-bob", "/api/v1/support/bundles/sbg-absent").Body.String() {
		t.Fatal("foreign and unknown id answers differ (enumeration oracle)")
	}
	// alice 的 grant 未被 bob 的尝试触碰:仍 available 且可下载。
	st2 := f.get(t, "sess-alice", "/api/v1/support/bundles/"+resp.ID)
	if !strings.Contains(st2.Body.String(), `"status":"available"`) {
		t.Fatalf("foreign attempts disturbed the grant: %s", st2.Body.String())
	}
}

func TestBundleExportLevelValidation(t *testing.T) {
	f := newBundleFixture(t)
	if rec := f.post(t, "sess-alice", "/api/v1/support/bundles", `{"level":"verbose"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad level = %d, want 422", rec.Code)
	}
	if rec := f.post(t, "sess-alice", "/api/v1/support/bundles", `{"level":"basic","extra":1}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field = %d, want 422 (strict decode)", rec.Code)
	}
}

func TestNewBundleServiceRequiresAllDeps(t *testing.T) {
	builder := support.NewBuilder()
	exporter, err := support.NewExporter(t.TempDir(), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	sessions := &fakeBundleSessions{tokens: map[string]BundlePrincipal{}}
	cases := []BundleDeps{
		{Exporter: exporter, Sessions: sessions, Authorize: func(BundlePrincipal) error { return nil }},
		{Builder: builder, Sessions: sessions, Authorize: func(BundlePrincipal) error { return nil }},
		{Builder: builder, Exporter: exporter, Authorize: func(BundlePrincipal) error { return nil }},
		{Builder: builder, Exporter: exporter, Sessions: sessions},
	}
	for i, deps := range cases {
		if _, err := NewBundleService(deps); !errs.Is(err, errs.CodeInternal) {
			t.Errorf("case %d: err = %v, want INTERNAL (missing dep must fail construction)", i, err)
		}
	}
	// cases[3] 即 nil Authorizer:fail-open 禁止——nil 门不是「人人可
	// 导出」,是装配错误,构造必须失败。
}
