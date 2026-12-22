package api

// account_prefs_test.go — 外观偏好自助面钉测(naslo-6sw6):会话门 401
// 信封逐字;无落库记录答产品默认值(200,不补行);PUT 部分更新 upsert
// 的合并语义(缺席字段保持现值;无记录以产品默认为基);词汇外 locale
// 与形状越界 theme → SCHEMA_INVALID 422(theme 形状 ^[a-z][a-z0-9-]{0,31}$,
// qna/07 §J:服务端不拥有主题目录,目录外合法 id 照常存储);严格解码
// (unknown field 422、预算 413、Content-Type 415);store typed 拒绝逐字
// 透传;路由 405;构造 fail-closed。stub 全部本文件独立命名(与并行改动
// 文件零共享符号,push_devices_test.go 同纪律)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

const (
	prefsTestSession = "prefs-test-session"
	prefsTestNow     = "2026-10-08T08:00:00.000000000Z"
)

// fakePrefsSessions 只认 prefsTestSession,UID 恒 usr-admin。
type fakePrefsSessions struct{}

func (fakePrefsSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == prefsTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "prefs-test: invalid session")
}

// fakePrefsStore 回放预置行/错误,记录 PUT 收到的完整投影。
type fakePrefsStore struct {
	mu       sync.Mutex
	stored   map[string]AccountPrefs
	recorded []AccountPrefs
	getErr   error
	putErr   error
}

func (f *fakePrefsStore) Preferences(_ context.Context, principal string) (AccountPrefs, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return AccountPrefs{}, false, f.getErr
	}
	p, ok := f.stored[principal]
	return p, ok, nil
}

func (f *fakePrefsStore) PutPreferences(_ context.Context, principal string, p AccountPrefs, at time.Time) (AccountPrefs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.putErr != nil {
		return AccountPrefs{}, f.putErr
	}
	if f.stored == nil {
		f.stored = map[string]AccountPrefs{}
	}
	f.stored[principal] = p
	f.recorded = append(f.recorded, p)
	_ = at
	return p, nil
}

type prefsFixture struct {
	svc   *AccountPrefsService
	store *fakePrefsStore
}

func newPrefsFixture(t *testing.T) *prefsFixture {
	t.Helper()
	f := &prefsFixture{store: &fakePrefsStore{}}
	svc, err := NewAccountPrefsService(AccountPrefsDeps{
		Store:    f.store,
		Sessions: fakePrefsSessions{},
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, prefsTestNow)
			return n
		},
	})
	if err != nil {
		t.Fatalf("account prefs service: %v", err)
	}
	f.svc = svc
	return f
}

func (f *prefsFixture) do(t *testing.T, method, body string, sessionCookie string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/account/preferences", strings.NewReader(body))
	if sessionCookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: sessionCookie})
	}
	rec := httptest.NewRecorder()
	f.svc.Handler().ServeHTTP(rec, req)
	return rec
}

func prefsCookie() string { return prefsTestSession }

func TestAccountPrefsGetRequiresSession(t *testing.T) {
	f := newPrefsFixture(t)
	rec := f.do(t, "GET", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET without session: status = %d, want 401, body %s", rec.Code, rec.Body.String())
	}
	// 会话门信封逐字(account_sessions 同句)。
	if got := rec.Body.String(); got != `{"error":{"code":"UNAUTHORIZED","message":"account: session required"}}` {
		t.Fatalf("GET without session: body = %s", got)
	}
}

func TestAccountPrefsGetAnswersProductDefaultsWhenNoRecord(t *testing.T) {
	f := newPrefsFixture(t)
	rec := f.do(t, "GET", "", prefsCookie())
	if rec.Code != http.StatusOK {
		t.Fatalf("GET no record: status = %d, want 200, body %s", rec.Code, rec.Body.String())
	}
	want := `{"locale":"en","theme":"light","shortcutsEnabled":true}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("GET no record: body = %s, want %s (struct declaration key order)", got, want)
	}
	// 无记录不补行:store 仍无该主体的落库行。
	if _, ok := f.store.stored["usr-admin"]; ok {
		t.Fatalf("GET must not persist a defaults row")
	}
}

func TestAccountPrefsGetReturnsStoredRecord(t *testing.T) {
	f := newPrefsFixture(t)
	f.store.stored = map[string]AccountPrefs{
		"usr-admin": {Locale: "zh", Theme: "dark", ShortcutsEnabled: false},
	}
	rec := f.do(t, "GET", "", prefsCookie())
	if rec.Code != http.StatusOK {
		t.Fatalf("GET stored: status = %d, body %s", rec.Code, rec.Body.String())
	}
	want := `{"locale":"zh","theme":"dark","shortcutsEnabled":false}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("GET stored: body = %s, want %s", got, want)
	}
}

func TestAccountPrefsPutMergesPartialOverBase(t *testing.T) {
	f := newPrefsFixture(t)
	// 既有落库记录:PUT 只改 theme,其余保持现值。
	f.store.stored = map[string]AccountPrefs{
		"usr-admin": {Locale: "zh", Theme: "light", ShortcutsEnabled: true},
	}
	rec := f.do(t, "PUT", `{"theme":"dark"}`, prefsCookie())
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT partial: status = %d, body %s", rec.Code, rec.Body.String())
	}
	want := `{"locale":"zh","theme":"dark","shortcutsEnabled":true}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("PUT partial: body = %s, want %s (merged stored projection)", got, want)
	}
}

func TestAccountPrefsPutMergesOverDefaultsWhenNoRecord(t *testing.T) {
	f := newPrefsFixture(t)
	rec := f.do(t, "PUT", `{"locale":"zh"}`, prefsCookie())
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT first write: status = %d, body %s", rec.Code, rec.Body.String())
	}
	// 以产品默认为基:只提交 locale,theme/shortcutsEnabled 落默认值。
	want := `{"locale":"zh","theme":"light","shortcutsEnabled":true}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("PUT first write: body = %s, want %s", got, want)
	}
}

func TestAccountPrefsPutRejectsVocabularyViolations(t *testing.T) {
	const themeShapeRefusal = `{"error":{"code":"SCHEMA_INVALID","message":"account: preference theme must match [a-z][a-z0-9-]{0,31}"}}`
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"locale outside en/zh", `{"locale":"fr"}`, `{"error":{"code":"SCHEMA_INVALID","message":"account: preference locale must be one of en, zh"}}`},
		// theme 只看形状(qna/07 §J):大写、空串、空格、超长(该串实为
		// 38 字符,同样越过 32 上限)→ 422;目录裁决不发生在 transport 层。
		{"theme uppercase", `{"theme":"LIGHT"}`, themeShapeRefusal},
		{"theme empty", `{"theme":""}`, themeShapeRefusal},
		{"theme has space", `{"theme":"has space"}`, themeShapeRefusal},
		{"theme over 32 chars", `{"theme":"aaaaaaaa-aaaaaaaa-aaaaaaaa-aaaaaaaa-aa"}`, themeShapeRefusal},
		{"unknown field (transport 不收声明身份)", `{"principal":"usr-other"}`, `{"error":{"code":"SCHEMA_INVALID","message":"document rejected: json: unknown field \"principal\""}}`},
		{"empty body", ``, `{"error":{"code":"SCHEMA_INVALID","message":"document is empty"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPrefsFixture(t)
			rec := f.do(t, "PUT", tc.body, prefsCookie())
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("PUT %s: status = %d, want 422, body %s", tc.body, rec.Code, rec.Body.String())
			}
			if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != tc.want {
				t.Fatalf("PUT body = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestAccountPrefsPutAcceptsRegistryExternalThemeIDs:服务端不拥有主题
// 目录(qna/07 §J,用户 2026-10-09 指示)——"system"(旧两态枚举下被
// 拒)与 "ocean-dark" 都是合法形状,PUT 200 落库,GET 读回落库事实;
// 未知 id 由前端回退 light 基调渲染,transport 不做目录裁决。
func TestAccountPrefsPutAcceptsRegistryExternalThemeIDs(t *testing.T) {
	for _, theme := range []string{"ocean-dark", "system"} {
		t.Run(theme, func(t *testing.T) {
			f := newPrefsFixture(t)
			rec := f.do(t, "PUT", `{"theme":"`+theme+`"}`, prefsCookie())
			if rec.Code != http.StatusOK {
				t.Fatalf("PUT %s: status = %d, body %s", theme, rec.Code, rec.Body.String())
			}
			want := `{"locale":"en","theme":"` + theme + `","shortcutsEnabled":true}`
			if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != want {
				t.Fatalf("PUT %s: body = %s, want %s", theme, got, want)
			}
			// 再 GET 读回:落库事实,不是请求回显。
			rec2 := f.do(t, "GET", "", prefsCookie())
			if rec2.Code != http.StatusOK {
				t.Fatalf("GET after PUT %s: status = %d, body %s", theme, rec2.Code, rec2.Body.String())
			}
			if got := strings.TrimSuffix(rec2.Body.String(), "\n"); got != want {
				t.Fatalf("GET after PUT %s: body = %s, want %s", theme, got, want)
			}
		})
	}
}

func TestAccountPrefsPutGuards(t *testing.T) {
	t.Run("session gate before shape", func(t *testing.T) {
		f := newPrefsFixture(t)
		rec := f.do(t, "PUT", `{"locale":"fr"}`, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("PUT without session: status = %d, want 401", rec.Code)
		}
	})
	t.Run("wrong content type", func(t *testing.T) {
		f := newPrefsFixture(t)
		req := httptest.NewRequest("PUT", "/api/v1/account/preferences", strings.NewReader(`{"locale":"zh"}`))
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: prefsTestSession})
		req.Header.Set("Content-Type", "text/plain")
		rec := httptest.NewRecorder()
		f.svc.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("PUT text/plain: status = %d, want 415", rec.Code)
		}
	})
	t.Run("body over budget", func(t *testing.T) {
		f := newPrefsFixture(t)
		big := `{"locale":"` + strings.Repeat("e", MaxAccountPrefsBodyBytes) + `"}`
		rec := f.do(t, "PUT", big, prefsCookie())
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("PUT over budget: status = %d, want 413", rec.Code)
		}
	})
	t.Run("unregistered method is 405", func(t *testing.T) {
		f := newPrefsFixture(t)
		rec := f.do(t, "DELETE", ``, prefsCookie())
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("DELETE preferences: status = %d, want 405", rec.Code)
		}
	})
}

func TestAccountPrefsStoreRefusalsPassThroughVerbatim(t *testing.T) {
	t.Run("read failure", func(t *testing.T) {
		f := newPrefsFixture(t)
		f.store.getErr = errs.E(errs.CodeInternal, "prefs-test: read exploded")
		rec := f.do(t, "GET", "", prefsCookie())
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("GET store failure: status = %d, want 500", rec.Code)
		}
		if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != `{"error":{"code":"INTERNAL","message":"prefs-test: read exploded"}}` {
			t.Fatalf("GET store failure: body = %s (typed refusal must pass through verbatim)", got)
		}
	})
	t.Run("write failure", func(t *testing.T) {
		f := newPrefsFixture(t)
		f.store.putErr = errs.E(errs.CodeInternal, "prefs-test: write exploded")
		rec := f.do(t, "PUT", `{"theme":"dark"}`, prefsCookie())
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("PUT store failure: status = %d, want 500", rec.Code)
		}
		if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != `{"error":{"code":"INTERNAL","message":"prefs-test: write exploded"}}` {
			t.Fatalf("PUT store failure: body = %s", got)
		}
	})
}

func TestNewAccountPrefsServiceFailsClosed(t *testing.T) {
	if _, err := NewAccountPrefsService(AccountPrefsDeps{Sessions: fakePrefsSessions{}}); err == nil {
		t.Fatal("no store: want construction refusal")
	}
	if _, err := NewAccountPrefsService(AccountPrefsDeps{Store: &fakePrefsStore{}}); err == nil {
		t.Fatal("no sessions: want construction refusal")
	}
}
