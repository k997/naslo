package contentcore

// serviceintegrations_test.go — 官方集成协调窄面的 Core 侧 wire 钉测
// (naslo-27se 登记;naslo-z7qd 注销):真实门链(newServiceFace 服务令牌门 →
// newServiceIntegrationsOverlay)上钉住 Manager 通道消费的形状——路径、
// 信封、基址准入(回环纪律)、就绪轮询的 SERVER_BUSY 收口、ALREADY_EXISTS
// 逐字透传、未装配集成的 typed 拒绝、方法分派与委托边界;注销腿另钉
// token 门、未知实例的 typed NOT_FOUND、happy path。
//
// 集成服务以消费者侧小接口的 fake 注入(面不依赖具体装配形状);健康
// 端点由 httptest 真端点回答( curated CheckHealth 的词形契约:Jellyfin
// /health = 200 + "Healthy",Immich /api/server/ping = 200 +
// {"res":"pong"})——轮询腿因此跑真实 HTTP,不是睡眠替身。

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
	immichint "naslo/internal/integrations/immich"
	jellyfinint "naslo/internal/integrations/jellyfin"
)

const integrationsWireToken = "integrations-wire-token"

// fakeJellyfinInitializer / fakeImmichInitializer 记录调用并按程序化
// 结果应答(协调窄面的消费者侧小接口 fake:登记腿 + 注销腿)。
type fakeJellyfinInitializer struct {
	mu      sync.Mutex
	gotUID  []string
	gotURL  []string
	dregUID []string
	st      jellyfinint.InstanceState
	fail    error
	dregErr error
}

func (f *fakeJellyfinInitializer) InitializeInstance(_ context.Context, appInstanceUID, baseURL string) (jellyfinint.InstanceState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gotUID = append(f.gotUID, appInstanceUID)
	f.gotURL = append(f.gotURL, baseURL)
	if f.fail != nil {
		return jellyfinint.InstanceState{}, f.fail
	}
	return f.st, nil
}

func (f *fakeJellyfinInitializer) DeregisterInstance(_ context.Context, appInstanceUID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dregUID = append(f.dregUID, appInstanceUID)
	return f.dregErr
}

type fakeImmichInitializer struct {
	mu      sync.Mutex
	gotUID  []string
	gotURL  []string
	dregUID []string
	st      immichint.InstanceState
	fail    error
	dregErr error
}

func (f *fakeImmichInitializer) InitializeInstance(_ context.Context, appInstanceUID, baseURL string) (immichint.InstanceState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gotUID = append(f.gotUID, appInstanceUID)
	f.gotURL = append(f.gotURL, baseURL)
	if f.fail != nil {
		return immichint.InstanceState{}, f.fail
	}
	return f.st, nil
}

func (f *fakeImmichInitializer) DeregisterInstance(_ context.Context, appInstanceUID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dregUID = append(f.dregUID, appInstanceUID)
	return f.dregErr
}

// healthyUpstream 按 kind 回答零凭据健康端点( curated CheckHealth 的
// 钉死词形);unready 时回答启动期形状(Jellyfin 的 loading 体词/Immich
// 的迁移中 503),钉轮询的瞬态容忍。
func healthyUpstream(t *testing.T, kind string, ready *bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch kind {
		case "jellyfin":
			if !*ready {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte("Jellyfin Server is loading. Please try again shortly."))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Healthy"))
		case "immich":
			if !*ready {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"res":"starting"}`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"res":"pong"}`))
		default:
			t.Fatalf("unknown kind %q", kind)
		}
	}))
}

func integrationsRequest(t *testing.T, h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set(ManagerServiceTokenHeader, token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeIntegrationEnvelope(t *testing.T, rec *httptest.ResponseRecorder) (status int, flat string) {
	t.Helper()
	var env struct {
		Instance struct {
			AppInstanceUID    string `json:"appInstanceUid"`
			BaseURL           string `json:"baseUrl"`
			BackendVersion    string `json:"backendVersion"`
			SupportedContract string `json:"supportedContract"`
		} `json:"instance"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("envelope decode: %v (%s)", err, rec.Body.String())
	}
	return rec.Code, env.Error.Code + "|" + env.Error.Message +
		"|" + env.Instance.AppInstanceUID + "|" + env.Instance.BaseURL +
		"|" + env.Instance.BackendVersion + "|" + env.Instance.SupportedContract
}

// TestServiceIntegrationsFaceWirePins:两个 initialize 端点的完整 wire
// 形状(真实门链 + fake 登记动词 + 真健康端点)。
func TestServiceIntegrationsFaceWirePins(t *testing.T) {
	for _, kind := range []string{"jellyfin", "immich"} {
		t.Run(kind, func(t *testing.T) {
			ready := true
			up := healthyUpstream(t, kind, &ready)
			t.Cleanup(up.Close)
			jf := &fakeJellyfinInitializer{st: jellyfinint.InstanceState{
				AppInstanceUID: "app-1", BaseURL: up.URL, BackendVersion: "12.1.0", SupportedContract: "jellyfin-12.1",
			}}
			im := &fakeImmichInitializer{st: immichint.InstanceState{
				AppInstanceUID: "app-1", BaseURL: up.URL, BackendVersion: "3.2.4", SupportedContract: "immich-3.2",
			}}
			innerHits := 0
			inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				innerHits++
				_, _ = w.Write([]byte("inner"))
			})
			h := newServiceFace(integrationsWireToken, newServiceIntegrationsOverlay(jf, im, inner))

			path := "/api/v1/service/integrations/" + kind + "/initialize"
			body := `{"appInstanceUid":"app-1","baseUrl":"` + up.URL + `"}`
			rec := integrationsRequest(t, h, http.MethodPost, path, integrationsWireToken, body)
			if rec.Code != http.StatusOK {
				t.Fatalf("initialize: status %d body %s", rec.Code, rec.Body.String())
			}
			status, flat := decodeIntegrationEnvelope(t, rec)
			if status != http.StatusOK || !strings.Contains(flat, "app-1") || !strings.Contains(flat, up.URL) {
				t.Fatalf("envelope status=%d flat=%s, want the instance projection with the registered base url", status, flat)
			}
			if kind == "jellyfin" {
				if !strings.Contains(flat, "12.1.0") || !strings.Contains(flat, "jellyfin-12.1") {
					t.Fatalf("jellyfin projection = %s", flat)
				}
				if len(jf.gotUID) != 1 || jf.gotUID[0] != "app-1" || jf.gotURL[0] != up.URL {
					t.Fatalf("jellyfin initialize calls = %+v", jf)
				}
				if len(im.gotUID) != 0 {
					t.Fatalf("immich initialize must not be called: %+v", im.gotUID)
				}
			} else {
				if !strings.Contains(flat, "3.2.4") || !strings.Contains(flat, "immich-3.2") {
					t.Fatalf("immich projection = %s", flat)
				}
				if len(im.gotUID) != 1 || im.gotUID[0] != "app-1" || im.gotURL[0] != up.URL {
					t.Fatalf("immich initialize calls = %+v", im)
				}
			}

			// 尾斜杠归一:登记与转发都取规范形态。
			rec = integrationsRequest(t, h, http.MethodPost, path, integrationsWireToken,
				`{"appInstanceUid":"app-1","baseUrl":"`+up.URL+`/"}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("trailing-slash initialize: status %d body %s", rec.Code, rec.Body.String())
			}
			if kind == "jellyfin" {
				if jf.gotURL[len(jf.gotURL)-1] != up.URL {
					t.Fatalf("normalized base url = %q, want %q", jf.gotURL[len(jf.gotURL)-1], up.URL)
				}
			} else if im.gotURL[len(im.gotURL)-1] != up.URL {
				t.Fatalf("normalized base url = %q, want %q", im.gotURL[len(im.gotURL)-1], up.URL)
			}

			// 门 401:缺头/错值(serviceface.go 的钉死词形)。
			rec = integrationsRequest(t, h, http.MethodPost, path, "", body)
			if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "UNAUTHORIZED") ||
				!strings.Contains(rec.Body.String(), "a valid service token is required") {
				t.Fatalf("missing token: status %d body %s", rec.Code, rec.Body.String())
			}
			rec = integrationsRequest(t, h, http.MethodPost, path, "wrong-token", body)
			if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "UNAUTHORIZED") {
				t.Fatalf("wrong token: status %d body %s", rec.Code, rec.Body.String())
			}

			// 方法分派:GET 落 405。
			rec = integrationsRequest(t, h, http.MethodGet, path, integrationsWireToken, "")
			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("GET initialize: status %d body %s, want 405", rec.Code, rec.Body.String())
			}

			// 委托边界:其余 /api/v1/service/* 原样落内层。
			rec = integrationsRequest(t, h, http.MethodGet, "/api/v1/service/sharing/roots", integrationsWireToken, "")
			if rec.Code != http.StatusOK || rec.Body.String() != "inner" || innerHits != 1 {
				t.Fatalf("delegation broken: status %d body %q innerHits=%d", rec.Code, rec.Body.String(), innerHits)
			}
		})
	}
}

// TestServiceIntegrationsBaseURLAdmission:基址准入(回环纪律,Manager-
// ProxyFromFlags 同族)与请求体形状门——拒绝不触达登记动词。
func TestServiceIntegrationsBaseURLAdmission(t *testing.T) {
	ready := true
	up := healthyUpstream(t, "jellyfin", &ready)
	t.Cleanup(up.Close)
	jf := &fakeJellyfinInitializer{}
	im := &fakeImmichInitializer{}
	h := newServiceFace(integrationsWireToken, newServiceIntegrationsOverlay(jf, im,
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("inner")) })))
	path := "/api/v1/service/integrations/jellyfin/initialize"

	cases := []struct {
		name string
		body string
	}{
		{"missing baseUrl", `{"appInstanceUid":"app-1"}`},
		{"missing appInstanceUid", `{"baseUrl":"` + up.URL + `"}`},
		{"non-loopback host", `{"appInstanceUid":"app-1","baseUrl":"http://nas.example:8096"}`},
		{"non-http scheme", `{"appInstanceUid":"app-1","baseUrl":"ftp://127.0.0.1:8096"}`},
		{"relative url", `{"appInstanceUid":"app-1","baseUrl":"/api"}`},
		{"unknown field", `{"appInstanceUid":"app-1","baseUrl":"` + up.URL + `","kind":"Official"}`},
	}
	for _, tc := range cases {
		rec := integrationsRequest(t, h, http.MethodPost, path, integrationsWireToken, tc.body)
		if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
			t.Fatalf("%s: status %d body %s, want %d", tc.name, rec.Code, rec.Body.String(),
				errs.CodeSchemaInvalid.HTTPStatus())
		}
		if !strings.Contains(rec.Body.String(), "SCHEMA_INVALID") {
			t.Fatalf("%s: body %s, want typed SCHEMA_INVALID", tc.name, rec.Body.String())
		}
	}
	if len(jf.gotUID) != 0 {
		t.Fatalf("refused requests must not reach the initialize verb: %+v", jf.gotUID)
	}
}

// TestServiceIntegrationsReadinessBudget:上游在预算内未就绪 = typed
// SERVER_BUSY(暂不可用,稍后再试),登记动词零接触;预算内就绪则放行。
func TestServiceIntegrationsReadinessBudget(t *testing.T) {
	restore := swapIntegrationReadyBudgetForTest(400 * time.Millisecond)
	t.Cleanup(restore)

	ready := false
	up := healthyUpstream(t, "jellyfin", &ready)
	t.Cleanup(up.Close)
	jf := &fakeJellyfinInitializer{}
	im := &fakeImmichInitializer{}
	h := newServiceFace(integrationsWireToken, newServiceIntegrationsOverlay(jf, im,
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("inner")) })))
	path := "/api/v1/service/integrations/jellyfin/initialize"
	body := `{"appInstanceUid":"app-1","baseUrl":"` + up.URL + `"}`

	rec := integrationsRequest(t, h, http.MethodPost, path, integrationsWireToken, body)
	if rec.Code != errs.CodeServerBusy.HTTPStatus() || !strings.Contains(rec.Body.String(), "SERVER_BUSY") {
		t.Fatalf("unready upstream: status %d body %s, want typed SERVER_BUSY", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "did not become ready") {
		t.Fatalf("busy envelope must carry the readiness observation: %s", rec.Body.String())
	}
	if len(jf.gotUID) != 0 {
		t.Fatalf("an unready upstream must not reach the initialize verb: %+v", jf.gotUID)
	}

	// 预算内翻转就绪:轮询放行,登记发生。
	ready = true
	rec = integrationsRequest(t, h, http.MethodPost, path, integrationsWireToken, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("ready-within-budget: status %d body %s", rec.Code, rec.Body.String())
	}
	if len(jf.gotUID) != 1 {
		t.Fatalf("initialize calls = %+v, want 1", jf.gotUID)
	}
}

// TestServiceIntegrationsTypedPassthrough:登记动词的 typed 拒绝逐字透传
// (已登记 = ALREADY_EXISTS:install 与 register 之间崩溃的重试不制造
// 第二份登记)。
func TestServiceIntegrationsTypedPassthrough(t *testing.T) {
	ready := true
	up := healthyUpstream(t, "immich", &ready)
	t.Cleanup(up.Close)
	jf := &fakeJellyfinInitializer{}
	im := &fakeImmichInitializer{fail: errs.E(errs.CodeAlreadyExists,
		"immich integration state already exists for this app instance; initialization runs once",
		"appInstanceUID", "app-1")}
	h := newServiceFace(integrationsWireToken, newServiceIntegrationsOverlay(jf, im,
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("inner")) })))
	rec := integrationsRequest(t, h, http.MethodPost, "/api/v1/service/integrations/immich/initialize",
		integrationsWireToken, `{"appInstanceUid":"app-1","baseUrl":"`+up.URL+`"}`)
	if rec.Code != errs.CodeAlreadyExists.HTTPStatus() ||
		!strings.Contains(rec.Body.String(), "ALREADY_EXISTS") ||
		!strings.Contains(rec.Body.String(), "initialization runs once") {
		t.Fatalf("already-exists passthrough: status %d body %s", rec.Code, rec.Body.String())
	}
}

// TestServiceIntegrationsServiceNotWired:集成服务未装配的组装形态
// typed 拒绝(能力不完整就拒绝,原则 7),不静默降级。
func TestServiceIntegrationsServiceNotWired(t *testing.T) {
	ready := true
	up := healthyUpstream(t, "jellyfin", &ready)
	t.Cleanup(up.Close)
	h := newServiceFace(integrationsWireToken, newServiceIntegrationsOverlay(nil, nil,
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("inner")) })))
	for _, path := range []string{
		"/api/v1/service/integrations/jellyfin/initialize",
		"/api/v1/service/integrations/immich/initialize",
	} {
		rec := integrationsRequest(t, h, http.MethodPost, path, integrationsWireToken,
			`{"appInstanceUid":"app-1","baseUrl":"`+up.URL+`"}`)
		if rec.Code != errs.CodeDependencyBlocked.HTTPStatus() ||
			!strings.Contains(rec.Body.String(), "DEPENDENCY_BLOCKED") ||
			!strings.Contains(rec.Body.String(), "not wired") {
			t.Fatalf("%s: status %d body %s, want typed DEPENDENCY_BLOCKED", path, rec.Code, rec.Body.String())
		}
	}
}

// TestServiceIntegrationsDeregisterFace:注销腿的 wire 形状(naslo-z7qd)——
// happy path、token 门、未知实例的 typed NOT_FOUND 逐字透传、方法分派、
// 请求体形状门,以及委托边界不动。
func TestServiceIntegrationsDeregisterFace(t *testing.T) {
	for _, kind := range []string{"jellyfin", "immich"} {
		t.Run(kind, func(t *testing.T) {
			jf := &fakeJellyfinInitializer{}
			im := &fakeImmichInitializer{}
			innerHits := 0
			inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				innerHits++
				_, _ = w.Write([]byte("inner"))
			})
			h := newServiceFace(integrationsWireToken, newServiceIntegrationsOverlay(jf, im, inner))
			path := "/api/v1/service/integrations/" + kind + "/deregister"
			body := `{"appInstanceUid":"app-1"}`

			// happy path:200 + 只回声 appInstanceUid(行已不在场,其余实例
			// 字段没有可如实投影的事实,不编造版本/契约词)。
			rec := integrationsRequest(t, h, http.MethodPost, path, integrationsWireToken, body)
			if rec.Code != http.StatusOK {
				t.Fatalf("deregister: status %d body %s", rec.Code, rec.Body.String())
			}
			var doc struct {
				Instance struct {
					AppInstanceUID    string `json:"appInstanceUid"`
					BaseURL           string `json:"baseUrl"`
					BackendVersion    string `json:"backendVersion"`
					SupportedContract string `json:"supportedContract"`
				} `json:"instance"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
				t.Fatalf("envelope decode: %v (%s)", err, rec.Body.String())
			}
			if doc.Instance.AppInstanceUID != "app-1" || doc.Instance.BackendVersion != "" ||
				doc.Instance.SupportedContract != "" {
				t.Fatalf("deregister envelope = %+v, want only the uid echoed", doc.Instance)
			}
			if kind == "jellyfin" {
				if len(jf.dregUID) != 1 || jf.dregUID[0] != "app-1" {
					t.Fatalf("jellyfin deregister calls = %+v", jf.dregUID)
				}
				if len(im.dregUID) != 0 {
					t.Fatalf("immich deregister must not be called: %+v", im.dregUID)
				}
			} else {
				if len(im.dregUID) != 1 || im.dregUID[0] != "app-1" {
					t.Fatalf("immich deregister calls = %+v", im.dregUID)
				}
				if len(jf.dregUID) != 0 {
					t.Fatalf("jellyfin deregister must not be called: %+v", jf.dregUID)
				}
			}

			// token 门:缺头/错值 401(serviceface.go 的钉死词形)。
			rec = integrationsRequest(t, h, http.MethodPost, path, "", body)
			if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "UNAUTHORIZED") ||
				!strings.Contains(rec.Body.String(), "a valid service token is required") {
				t.Fatalf("missing token: status %d body %s", rec.Code, rec.Body.String())
			}
			rec = integrationsRequest(t, h, http.MethodPost, path, "wrong-token", body)
			if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "UNAUTHORIZED") {
				t.Fatalf("wrong token: status %d body %s", rec.Code, rec.Body.String())
			}

			// 方法分派:GET 落 405。
			rec = integrationsRequest(t, h, http.MethodGet, path, integrationsWireToken, "")
			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("GET deregister: status %d body %s, want 405", rec.Code, rec.Body.String())
			}

			// 请求体形状门:缺 appInstanceUid / 未知字段 / 多余的 baseUrl。
			for _, bad := range []string{
				`{}`,
				`{"baseUrl":"http://127.0.0.1:8096"}`,
				`{"appInstanceUid":"app-1","baseUrl":"http://127.0.0.1:8096"}`,
				`{"appInstanceUid":"app-1","kind":"Official"}`,
			} {
				rec = integrationsRequest(t, h, http.MethodPost, path, integrationsWireToken, bad)
				if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() ||
					!strings.Contains(rec.Body.String(), "SCHEMA_INVALID") {
					t.Fatalf("body %s: status %d body %s, want typed SCHEMA_INVALID", bad, rec.Code, rec.Body.String())
				}
			}

			// 委托边界:其余 /api/v1/service/* 原样落内层。
			rec = integrationsRequest(t, h, http.MethodGet, "/api/v1/service/sharing/roots", integrationsWireToken, "")
			if rec.Code != http.StatusOK || rec.Body.String() != "inner" || innerHits != 1 {
				t.Fatalf("delegation broken: status %d body %q innerHits=%d", rec.Code, rec.Body.String(), innerHits)
			}
		})
	}
}

// TestServiceIntegrationsDeregisterTypedPassthrough:集成服务的 typed 拒绝
// 逐字透传——行缺席 = NOT_FOUND(Manager 侧按目标态已达成收敛,重进不死局)。
func TestServiceIntegrationsDeregisterTypedPassthrough(t *testing.T) {
	jf := &fakeJellyfinInitializer{dregErr: errs.E(errs.CodeNotFound,
		"jellyfin integration state for app instance app-1 is absent")}
	im := &fakeImmichInitializer{dregErr: errs.E(errs.CodeServerBusy,
		"the core is busy")}
	h := newServiceFace(integrationsWireToken, newServiceIntegrationsOverlay(jf, im,
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("inner")) })))
	rec := integrationsRequest(t, h, http.MethodPost, "/api/v1/service/integrations/jellyfin/deregister",
		integrationsWireToken, `{"appInstanceUid":"app-1"}`)
	if rec.Code != errs.CodeNotFound.HTTPStatus() ||
		!strings.Contains(rec.Body.String(), "NOT_FOUND") ||
		!strings.Contains(rec.Body.String(), "is absent") {
		t.Fatalf("not-found passthrough: status %d body %s", rec.Code, rec.Body.String())
	}
	rec = integrationsRequest(t, h, http.MethodPost, "/api/v1/service/integrations/immich/deregister",
		integrationsWireToken, `{"appInstanceUid":"app-1"}`)
	if rec.Code != errs.CodeServerBusy.HTTPStatus() ||
		!strings.Contains(rec.Body.String(), "SERVER_BUSY") {
		t.Fatalf("busy passthrough: status %d body %s", rec.Code, rec.Body.String())
	}
}

// TestServiceIntegrationsDeregisterServiceNotWired:集成服务未装配的组装
// 形态 typed 拒绝(能力不完整就拒绝,原则 7),不静默降级。
func TestServiceIntegrationsDeregisterServiceNotWired(t *testing.T) {
	h := newServiceFace(integrationsWireToken, newServiceIntegrationsOverlay(nil, nil,
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("inner")) })))
	for _, path := range []string{
		"/api/v1/service/integrations/jellyfin/deregister",
		"/api/v1/service/integrations/immich/deregister",
	} {
		rec := integrationsRequest(t, h, http.MethodPost, path, integrationsWireToken, `{"appInstanceUid":"app-1"}`)
		if rec.Code != errs.CodeDependencyBlocked.HTTPStatus() ||
			!strings.Contains(rec.Body.String(), "DEPENDENCY_BLOCKED") ||
			!strings.Contains(rec.Body.String(), "not wired") {
			t.Fatalf("%s: status %d body %s, want typed DEPENDENCY_BLOCKED", path, rec.Code, rec.Body.String())
		}
	}
}
