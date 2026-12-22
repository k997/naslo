package api

// wire_shape_pin_test.go — naslo-ru62 样板收敛的"现状形状"对照钉测。
//
// 收敛(33 份 WriteJSON/WriteError 私有副本 → 包级共享 helper;22 份解码腿
// → 共享 decode helper;~45 份手写 guard → 路由级会话/管理员中间件)的
// 机械证明。承诺契约与取证面的分界(naslo-p65m 裁决,2026-10-20:错误码→
// HTTP 映射与信封形状是承诺契约;逐面 message 措辞是取证面——web 客户端
// 只断言 verbatim 透传、不消费具体词形,故词形不立在 wire 层钉死):
//
//	承诺契约(本矩阵钉死):
//	401 腿    无会话 cookie 的拒绝:401/UNAUTHORIZED + 信封形状
//	          (词形只钉存在性与非空);
//	fallback 腿 会话解析器返回非 typed 错误时折叠成 INTERNAL:500/INTERNAL,
//	          且非 typed 文本不得泄漏上 wire(词形只钉存在性与非空);
//	typed 腿  会话解析器的 typed UNAUTHORIZED 逐字透传(期望值由同一
//	          fixture 错误独立构造——透传本身是契约);
//	403 腿    会话门 → 角色门次序 + details 形状;注入门的 typed 拒绝
//	          逐字透传(期望值由同一注入门独立构造);
//	解码腿    415(非 JSON Content-Type)/413(超预算,details.limitBytes
//	          = 该面预算,预算值是契约)/422(未知字段,期望值由同一输入
//	          喂 DecodeStrict 独立得出——透传是契约);
//	头        全部 JSON 应答的 Content-Type: application/json;
//	信封形状  顶层仅 "error" 键;error 内 code/message 恒在且 message
//	          非空;details 仅在携带 detail 的腿出现。
//
//	取证面(降级,不钉词形):401 缺席词、fallback 词、415/413 词的逐面
//	历史台账见 respond.go 与 middleware.go 文件头;有取证价值的词形钉在
//	各 handler 测试(setup_test.go 的向导 401 词是当前唯一搬家取证钉)。
//
// 期望值不抄实现:透传腿的信封用 errs.Envelope 独立构造、经
// jsonx.CanonicalJSON 渲染作 oracle(渲染器不在重构面内);422 的消息取自
// 同一输入喂 jsonx.DecodeStrict 的既有 typed 错误(解码器不在重构面内)。
//
// 域面替身全部触达即 panic:本矩阵的每条腿都在会话门或解码门内结束,
// 域面被触达即说明形状变了,立刻红。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/events"
	"naslo/internal/jsonx"
	"naslo/internal/support"
)

// --- programmable fixtures -----------------------------------------------------

// pinResolver 是可编程会话解析器:allow=false 时原样返回 raw(可以是
// 非 typed 错误——fallback 腿的触发器)。
type pinResolver struct {
	allow bool
	raw   error
}

func (p pinResolver) ResolveSession(string, time.Time) (SessionPrincipal, error) {
	if !p.allow {
		return SessionPrincipal{}, p.raw
	}
	return SessionPrincipal{UID: "usr-pin", Name: "pin"}, nil
}

var (
	pinOK     = pinResolver{allow: true}
	pinAbsent = pinResolver{raw: errs.E(errs.CodeUnauthorized, "session not found")}
	pinBoom   = pinResolver{raw: errors.New("boom: untyped plumbing failure")}
)

// pinDeny 是管理角色门的可编程拒绝门(与 cmd/nasd 装配闭包同构)。
func pinDeny(word string) func(SessionPrincipal) error {
	return func(p SessionPrincipal) error {
		return errs.E(errs.CodePermissionDenied, word+": pinned deny", "principal", p.UID)
	}
}

func pinAllow(SessionPrincipal) error { return nil }

func pinDenyCtx(word string) func(context.Context, string) error {
	return func(_ context.Context, uid string) error {
		return errs.E(errs.CodePermissionDenied, word+": pinned deny", "principal", uid)
	}
}

func pinAllowCtx(context.Context, string) error { return nil }

// pinBundleResolver 适配 BundleSessions 形状的会话解析。
type pinBundleResolver struct{ inner pinResolver }

func (b pinBundleResolver) ResolveSession(raw string, now time.Time) (BundlePrincipal, error) {
	p, err := b.inner.ResolveSession(raw, now)
	return BundlePrincipal{UID: p.UID, Name: p.Name}, err
}

// --- oracle ---------------------------------------------------------------------

// pinEnvelope 用独立构造的信封渲染期望字节(渲染器不在重构面内)。
func pinEnvelope(t *testing.T, e errs.Envelope) string {
	t.Helper()
	b, err := jsonx.CanonicalJSON(e)
	if err != nil {
		t.Fatalf("oracle render: %v", err)
	}
	return string(b)
}

func pinBody(t *testing.T, code errs.Code, message string, details ...string) string {
	t.Helper()
	e := errs.E(code, message, details...)
	return pinEnvelope(t, e.Envelope())
}

// pin422 的期望消息取自同一输入喂 DecodeStrict 的既有 typed 错误(解码器
// 不在重构面内;失败形状属于共享解码纪律的钉死面)。
func pin422(t *testing.T) string {
	t.Helper()
	var v struct {
		A int `json:"a"`
	}
	err := jsonx.DecodeStrict([]byte(`{"bogus":1}`), &v)
	if err == nil {
		t.Fatal("decode strict oracle: expected unknown-field refusal")
	}
	return pinEnvelope(t, err.(*errs.Error).Envelope())
}

// --- probe harness ----------------------------------------------------------------

type pinProbe struct {
	method string
	path   string
	body   string            // "" = 无请求体
	ct     string            // 请求 Content-Type(覆盖默认 application/json)
	token  string            // 会话 cookie 值("" = 无 cookie)
	hdr    map[string]string // 附加头(If-Match / Idempotency-Key 等形状门前置门)
}

func pinDo(t *testing.T, h http.Handler, p pinProbe) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(p.method, p.path, strings.NewReader(p.body))
	if p.body != "" || p.ct != "" {
		if p.ct == "" {
			p.ct = "application/json"
		}
		req.Header.Set("Content-Type", p.ct)
	}
	for k, v := range p.hdr {
		req.Header.Set(k, v)
	}
	if p.token != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: p.token})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// pinCheck 断言状态 + 逐字节 body + Content-Type。
func pinCheck(t *testing.T, id string, rec *httptest.ResponseRecorder, wantStatus int, wantBody string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("%s: status = %d body=%s, want %d", id, rec.Code, rec.Body.String(), wantStatus)
	}
	if got := rec.Body.String(); got != wantBody {
		t.Fatalf("%s: body mismatch\n got: %q\nwant: %q", id, got, wantBody)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("%s: content-type = %q, want application/json", id, got)
	}
}

// pinEnvelopeCheck 断言降级腿(naslo-p65m)的承诺契约面:码→HTTP 状态、
// Content-Type: application/json、错误码、信封形状(顶层仅 "error" 键;
// error 内 code/message 恒在且 message 非空;wantDetails 给出时 details
// 逐对相等,未给出时不得出现)。message 词形不钉(取证面);返回解码出的
// body 供腿内追加取证断言(如 fallback 的不泄漏)。
func pinEnvelopeCheck(t *testing.T, id string, rec *httptest.ResponseRecorder, wantCode errs.Code, wantDetails map[string]string) errs.Body {
	t.Helper()
	if wantStatus := wantCode.HTTPStatus(); rec.Code != wantStatus {
		t.Fatalf("%s: status = %d body=%s, want %d", id, rec.Code, rec.Body.String(), wantStatus)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("%s: content-type = %q, want application/json", id, got)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatalf("%s: body is not a JSON object: %v (body=%s)", id, err, rec.Body.String())
	}
	if len(top) != 1 || top["error"] == nil {
		t.Fatalf("%s: envelope must carry exactly one top-level %q key, got %v", id, "error", top)
	}
	var member map[string]json.RawMessage
	if err := json.Unmarshal(top["error"], &member); err != nil {
		t.Fatalf("%s: error member is not an object: %v", id, err)
	}
	wantKeys := map[string]bool{"code": true, "message": true}
	if wantDetails != nil {
		wantKeys["details"] = true
	}
	if len(member) != len(wantKeys) {
		t.Fatalf("%s: error member keys = %v, want exactly %v", id, member, wantKeys)
	}
	for k := range wantKeys {
		if member[k] == nil {
			t.Fatalf("%s: error member missing %q, got %v", id, k, member)
		}
	}
	var body errs.Body
	if err := json.Unmarshal(top["error"], &body); err != nil {
		t.Fatalf("%s: decode error member: %v", id, err)
	}
	if body.Code != wantCode {
		t.Fatalf("%s: code = %q, want %q", id, body.Code, wantCode)
	}
	if body.Message == "" {
		t.Fatalf("%s: message is empty (信封形状:message 恒在且非空)", id)
	}
	if wantDetails == nil {
		if len(body.Details) != 0 {
			t.Fatalf("%s: details = %v, want none", id, body.Details)
		}
		return body
	}
	if len(body.Details) != len(wantDetails) {
		t.Fatalf("%s: details = %v, want %v", id, body.Details, wantDetails)
	}
	for k, v := range wantDetails {
		if body.Details[k] != v {
			t.Fatalf("%s: details[%q] = %q, want %q", id, k, body.Details[k], v)
		}
	}
	return body
}

// pinFace 是一面的钉测定义:builder 用给定的会话解析器与管理门构建真实
// Handler;auth/admin/decode 是该面的探针路由。
type pinFace struct {
	name string
	// denyWord 是 builder 注入的拒绝门消息词(缺席时任取 "admin"):403 腿
	// 断言的是注入门 typed 拒绝的逐字透传,期望值由同一注入词独立构造,
	// 词形来自 fixture 而非面的 wire 常量。
	denyWord string
	// build 组装真实服务;resolve/admin 由矩阵逐腿替换。
	build func(t *testing.T, resolve SessionResolver, admin func(SessionPrincipal) error) http.Handler
	// auth 探针:该面任一受会话门保护的路由。
	auth pinProbe
	// admin 探针(可空):管理角色门路由(403 腿)。
	admin *pinProbe
	// decode 探针(可空):带请求体预算的路由(415/413/422 腿)。
	decode *pinProbe
	budget int
}

func pinPtr(p pinProbe) *pinProbe { return &p }

// --- the matrix --------------------------------------------------------------------

func TestWireShapeMatrix(t *testing.T) {
	pin422Body := pin422(t)

	faces := []pinFace{
		{
			name: "account_prefs",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewAccountPrefsService(AccountPrefsDeps{Store: pinAccountPrefsStore{}, Sessions: r})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodPut, path: "/api/v1/account/preferences", body: `{}`},
			decode: pinPtr(pinProbe{method: http.MethodPut, path: "/api/v1/account/preferences", body: `{}`}),
			budget: MaxAccountPrefsBodyBytes,
		},
		{
			name: "account_password",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewAccountPasswordService(AccountPasswordDeps{
					Passwords: pinPasswordAuthenticator{}, Rotate: pinAccountPasswordRotator{},
					Sessions: r, Limiter: pinLoginLimiter{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodPost, path: "/api/v1/account/password", body: `{}`},
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/account/password", body: `{}`}),
			budget: MaxAccountPasswordBodyBytes,
		},
		{
			name: "account_sessions",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewAccountSessionsService(AccountSessionsDeps{
					Sessions: r, Manager: pinSessionManager{}, Audit: pinSessionRevocationAuditor{},
					TokenHash: func(string) string { return "hashed" },
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/v1/account/sessions"},
		},
		{
			name: "apps",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewAppsService(AppsDeps{
					Lifecycle: pinAppsLifecycle{}, Discovery: pinExternalDiscovery{},
					Sessions: r, Authorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/apps/u1"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/apps/u1/start"}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/apps/u1/upgrade", body: `{}`, hdr: map[string]string{"If-Match": "7"}}),
			budget: MaxAppsDataDeleteBodyBytes,
		},
		{
			name: "audit",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewAuditService(AuditDeps{
					Store: pinAuditStore{}, Sessions: r,
					Authorize: func(_ context.Context, uid string) error { return admin(SessionPrincipal{UID: uid}) },
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:  pinProbe{method: http.MethodGet, path: "/api/v1/audit-events"},
			admin: pinPtr(pinProbe{method: http.MethodGet, path: "/api/v1/audit-events"}),
		},
		{
			name: "backup",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewBackupService(BackupDeps{Surface: pinBackupSurface{}, Sessions: r,
					Authorizer: pinBackupAuthorizer{}, AdminAuthorize: func(SessionPrincipal) error { return nil }})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/backup/tasks"},
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/backup/points/p1/restore/preview", body: `{}`}),
			budget: MaxBackupPlanBodyBytes,
		},
		{
			name: "build",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewBuildService(BuildDeps{Version: "v1", GoVersion: "go1", GOOS: "linux", GOARCH: "amd64", Sessions: r})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/v1/build"},
		},
		{
			name: "bundle",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				exporter, err := support.NewExporter(t.TempDir(), time.Now)
				if err != nil {
					t.Fatal(err)
				}
				svc, err := NewBundleService(BundleDeps{
					Builder: support.NewBuilder(), Exporter: exporter,
					Sessions:  pinBundleResolver{inner: r.(pinResolver)},
					Authorize: func(p BundlePrincipal) error { return admin(SessionPrincipal{UID: p.UID}) },
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:  pinProbe{method: http.MethodPost, path: "/api/v1/support/bundles"},
			admin: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/support/bundles"}),
		},
		{
			name: "catalog",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewCatalogService(CatalogDeps{
					Catalog: pinCatalogSurface{}, Apps: pinCatalogAppsLister{},
					Sessions: r, Authorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/apps"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/apps/catalog/install", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/apps/catalog/install", body: `{}`, hdr: map[string]string{"Idempotency-Key": "k"}}),
			budget: MaxCatalogInstallBodyBytes,
		},
		{
			name: "certs",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewCertService(CertDeps{Store: pinCertStore{}, Sessions: r, Authorize: admin})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/certs"},
			admin:  pinPtr(pinProbe{method: http.MethodGet, path: "/api/v1/certs"}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/certs/import", body: `{}`}),
			budget: MaxCertsBodyBytes,
		},
		{
			name: "events",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewEventsService(EventsDeps{
					Bus: events.NewBus(events.BusOptions{}), Sessions: r,
					TokenHash:       func(string) string { return "hashed" },
					SessionProbe:    func(string) error { return nil },
					StorageCoverage: StorageCoverage(func(context.Context, string) (map[string]struct{}, error) { return nil, nil }),
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/v1/events"},
		},
		{
			name: "externaldiscovery",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewExternalBackupDiscoveryService(ExternalBackupDiscoveryDeps{
					Surface: pinExternalBackupDiscoverySurface{}, Sessions: r, Authorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/protection/external/discoveries"},
			admin:  pinPtr(pinProbe{method: http.MethodGet, path: "/api/v1/protection/external/discoveries"}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/protection/external/discoveries/d1/import", body: `{}`}),
			budget: MaxExternalDiscoveryImportBodyBytes,
		},
		{
			name: "externalrepo",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewExternalRepoService(ExternalRepoDeps{
					Surface: pinExternalSurface{}, Sessions: r, Authorize: admin,
					AuthorizeRestoreTarget: func(context.Context, string, ExternalRestoreRequest) error { return nil },
					// 两道快照读门构造期必填(naslo-ln7c);本矩阵每条腿都
					// 在会话/角色/形状门内结束,门被触达即说明形状变了——
					// 与域面替身同纪律,触达即 panic。
					AuthorizeSnapshotRead: func(context.Context, string, string, string) error {
						panic("wire pin: externalrepo snapshot read gate must not be reached")
					},
					AuthorizeSnapshotPathsRead: func(context.Context, string, []string) error {
						panic("wire pin: externalrepo snapshot paths read gate must not be reached")
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/protection/external/repos"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/protection/external/repos", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/protection/external/repos", body: `{}`, hdr: map[string]string{"Idempotency-Key": "k"}}),
			budget: MaxExternalRegisterBodyBytes,
		},
		{
			name: "files",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewFilesService(FilesDeps{
					Gateway: pinFileGateway{}, Sessions: r, RootsSource: pinFilesRootsSource{},
					TokenKeyFile: writeKeyFile(t, 0o600),
					Preview:      pinPreviewSurface{}, ReadAuthorizer: pinFilesReadAuthorizer{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/files/roots"},
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/files/list", body: `{}`}),
			budget: MaxFilesBodyBytes,
		},
		{
			name: "files_preview",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewFilesService(FilesDeps{
					Gateway: pinFileGateway{}, Sessions: r, RootsSource: pinFilesRootsSource{},
					TokenKeyFile: writeKeyFile(t, 0o600),
					Preview:      pinPreviewSurface{}, ReadAuthorizer: pinFilesReadAuthorizer{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodPost, path: "/api/v1/files/preview", body: `{}`},
		},
		{
			name: "host",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewHostService(HostDeps{Reader: pinHostReader{}, Sessions: r})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/v1/host"},
		},
		{
			name: "identity_admin",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewIdentityAdminService(IdentityAdminDeps{
					Surface: pinIdentityAdminSurface{}, Protocol: pinProtocolAccountAdmin{},
					Credentials: pinCredentialAdmin{}, Sessions: r,
					Authorize: func(_ context.Context, uid string) error { return admin(SessionPrincipal{UID: uid}) },
					Reauth:    reauthTestProtector{}, Audit: pinIdentityActionAuditor{},
					LoginLimitClear: &clearSpyLimiter{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:  pinProbe{method: http.MethodGet, path: "/api/v1/identity/accounts"},
			admin: pinPtr(pinProbe{method: http.MethodGet, path: "/api/v1/identity/accounts"}),
		},
		{
			name: "identity_users",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewIdentityUsersService(IdentityUsersDeps{
					Surface: pinExternalIdentity{}, Sessions: r,
					Authorize: func(_ context.Context, uid string) error { return admin(SessionPrincipal{UID: uid}) },
					Reauth:    reauthTestProtector{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:  pinProbe{method: http.MethodGet, path: "/api/v1/identity/host-users"},
			admin: pinPtr(pinProbe{method: http.MethodGet, path: "/api/v1/identity/host-users"}),
		},
		{
			name: "logs",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewSystemLogsService(SystemLogsDeps{
					Store: pinSystemLogsStore{}, Sessions: r,
					Authorize: func(_ context.Context, uid string) error { return admin(SessionPrincipal{UID: uid}) },
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:  pinProbe{method: http.MethodGet, path: "/api/v1/system-logs"},
			admin: pinPtr(pinProbe{method: http.MethodGet, path: "/api/v1/system-logs"}),
		},
		{
			name: "media",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewMediaService(MediaDeps{
					Backend: pinMediaBackend{}, Sessions: r,
					Authorize:    func(_ context.Context, uid string) error { return admin(SessionPrincipal{UID: uid}) },
					AuthorizeUse: func(_ context.Context, uid string) error { return admin(SessionPrincipal{UID: uid}) },
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/media/home"},
		},
		{
			name: "nativesvc",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewNativeServicesService(NativeServicesDeps{AuditLifecycleRejection: discardLifecycleRejection,
					Surface: pinNativeSurface{}, Sessions: r, Authorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/services"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/services", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/services", body: `{}`}),
			budget: MaxNativeServiceBodyBytes,
		},
		{
			name: "network",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewNetworkService(NetworkDeps{
					Facade: pinNetworkFacade{}, Sessions: r, Authorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/network"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/network/changes/preview", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/network/changes/preview", body: `{}`}),
			budget: MaxNetworkBodyBytes,
		},
		{
			name:     "notify",
			denyWord: "notifications",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewNotificationService(NotificationDeps{
					Store: pinNotificationStore{}, Sessions: r,
					Requeue: pinNotificationRequeue{},
					Authorize: func(_ context.Context, uid string) error {
						return admin(SessionPrincipal{UID: uid})
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:  pinProbe{method: http.MethodGet, path: "/api/v1/notifications"},
			admin: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/notifications/nt-x/requeue"}),
		},
		{
			name: "notify_channels",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewNotificationChannelsService(NotificationChannelsDeps{
					Registry: pinNotificationChannelRegistry{}, Sessions: r,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/v1/notification-channels"},
		},
		{
			name: "operations",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewOperationsService(OperationsDeps{
					Surface:  pinOperationsSurface{},
					Sessions: r,
					Admin: func(context.Context, string) (bool, error) {
						return false, nil
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/v1/operations"},
		},
		{
			name: "passkey",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewPasskeyService(PasskeyDeps{
					Manager: pinPasskeyManager{}, Login: pinPasskeyLoginVerifier{}, Sessions: r,
					Issuer: pinLoginIssuer{}, Limiter: pinLoginLimiter{}, Reauth: reauthTestProtector{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/account/passkeys"},
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/account/passkey/enable", body: `{}`}),
			budget: MaxLoginBodyBytes,
		},
		{
			name: "photos",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewPhotosService(PhotosDeps{
					Backend: pinPhotosBackend{}, Sessions: r,
					Authorize:    func(_ context.Context, uid string) error { return admin(SessionPrincipal{UID: uid}) },
					AuthorizeUse: func(_ context.Context, uid string) error { return admin(SessionPrincipal{UID: uid}) },
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/photos/assets/a1"},
		},
		{
			name: "protection_overview",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewProtectionOverviewService(ProtectionOverviewDeps{
					Surface: pinProtectionOverviewSurface{}, Sessions: r,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/v1/protection/overview"},
		},
		{
			name: "push_devices",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewPushDevicesService(PushDevicesDeps{Store: pinPushDeviceStore{}, Sessions: r})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/push-devices"},
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/push-devices", body: `{}`}),
			budget: MaxPushDeviceBodyBytes,
		},
		{
			name: "rules",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewRulesService(RulesDeps{Store: pinRuleStore{}, Sessions: r, Authorize: admin})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/notification-rules"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/notification-rules", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/notification-rules", body: `{}`}),
			budget: MaxRuleBodyBytes,
		},
		{
			name: "s3gateway",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewS3GatewayService(S3GatewayDeps{
					Surface: pinS3GatewaySurface{}, Sessions: r, Authorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/sharing/s3gateway/instances/i1/observation"},
			admin:  pinPtr(pinProbe{method: http.MethodPut, path: "/api/v1/sharing/s3gateway/instances/i1/plan", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPut, path: "/api/v1/sharing/s3gateway/instances/i1/plan", body: `{}`}),
			budget: MaxS3GatewayPlanBodyBytes,
		},
		{
			name: "search",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewSearchService(SearchDeps{
					Surface: pinSearchSurface{}, Sessions: r, Authorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodPost, path: "/api/v1/search/query", body: `{}`},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/search/reindex", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/search/query", body: `{}`}),
			budget: MaxSearchQueryBodyBytes,
		},
		{
			name: "selftest",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewSelftestService(SelftestDeps{
					Surface: pinSelftestSurface{}, Sessions: r,
					Authorize: func(_ context.Context, p SessionPrincipal) error { return admin(p) },
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/system/selftest/devices"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/system/selftest/trigger", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/system/selftest/schedules", body: `{}`}),
			budget: MaxSelftestBodyBytes,
		},
		{
			name: "setup",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewSetupService(SetupDeps{
					Bootstrap: pinBootstrapIssuer{}, Sessions: r,
					AdminRole: func(context.Context, string) (bool, error) { return false, nil },
					Dir:       t.TempDir(),
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/v1/setup"},
		},
		{
			name: "sharing",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewSharingService(SharingDeps{
					Surface: pinSharingSurface{}, Sessions: r, Authorize: admin,
					Instances:        pinSharingInstances{},
					FTPSFTP:          pinSharingFTPSFTP{},
					FTPSFTPAuthorize: pinDeny("sharing ftpsftp"),
					FTPSFTPReauth:    reauthTestProtector{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/sharing/folders"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/sharing/folders", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/sharing/folders", body: `{}`}),
			budget: MaxSharingFolderBodyBytes,
		},
		{
			name:     "sharing_ftpsftp",
			denyWord: "sharing ftpsftp",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewSharingService(SharingDeps{
					Surface: pinSharingSurface{}, Sessions: r, Authorize: admin,
					FTPSFTP:          pinSharingFTPSFTP{},
					FTPSFTPAuthorize: pinDeny("sharing ftpsftp"),
					FTPSFTPReauth:    reauthTestProtector{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:  pinProbe{method: http.MethodGet, path: "/api/v1/sharing/ftpsftp/i1/observation"},
			admin: pinPtr(pinProbe{method: http.MethodPut, path: "/api/v1/sharing/ftpsftp/i1/users/u1", body: `{}`}),
		},
		{
			name:     "sharing_instances",
			denyWord: "sharing instances",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewSharingService(SharingDeps{
					Surface: pinSharingSurface{}, Sessions: r, Authorize: admin,
					Instances: pinSharingInstances{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/v1/sharing/instances/i1/impact"},
		},
		{
			name: "gerbera",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewGerberaService(GerberaDeps{AuditLifecycleRejection: discardLifecycleRejection,
					Surface: pinGerberaSurface{}, Sessions: r, Authorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/sharing/gerbera/instances/i1/observation"},
			admin:  pinPtr(pinProbe{method: http.MethodPut, path: "/api/v1/sharing/gerbera/instances/i1/plan", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPut, path: "/api/v1/sharing/gerbera/instances/i1/plan", body: `{}`}),
			budget: MaxGerberaPlanBodyBytes,
		},
		{
			name: "snapshot",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewSnapshotService(SnapshotDeps{
					Surface: pinSnapshotSurface{}, Sessions: r, Authorizer: pinSnapshotAuthorizer{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/protection/snapshots/capabilities"},
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/protection/spaces/s1/snapshots/n1/restore/preview", body: `{}`}),
			budget: MaxSnapshotPlanBodyBytes,
		},
		{
			name: "status",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewStatusService(StatusDeps{Reader: pinStatusReader{}, History: pinStatusHistoryReader{}, Sessions: r})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth: pinProbe{method: http.MethodGet, path: "/api/v1/status"},
		},
		{
			name: "storage",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewStorageService(StorageDeps{
					Spaces: pinStorageSpaceSurface{}, Disks: pinStorageDiskSurface{},
					Sessions: r, Authorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:  pinProbe{method: http.MethodGet, path: "/api/v1/storage/spaces"},
			admin: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/storage/spaces/sp1/baseline", body: `{}`}),
		},
		{
			name: "storage_spaces",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewStorageSpacesService(StorageSpacesDeps{
					Surface: pinStorageSpacesSurface{}, Sessions: r, Authorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodPost, path: "/api/v1/storage/spaces/plan", body: `{}`},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/storage/spaces/create-disk", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/storage/spaces/plan", body: `{}`}),
			budget: MaxStorageSpacesBodyBytes,
		},
		{
			name:     "storage_spaces_quota",
			denyWord: "storage quotas",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewStorageSpacesService(StorageSpacesDeps{
					Surface: pinStorageSpacesSurface{}, Sessions: r, Authorize: admin,
					Quota:          pinQuotaSurface{},
					QuotaAuthorize: pinDeny("storage quotas"),
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:  pinProbe{method: http.MethodPut, path: "/api/v1/storage/quotas", body: `{}`},
			admin: pinPtr(pinProbe{method: http.MethodPut, path: "/api/v1/storage/quotas", body: `{}`}),
		},
		{
			name:     "storage_spaces_grants",
			denyWord: "storage grants",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewStorageSpacesService(StorageSpacesDeps{
					Surface: pinStorageSpacesSurface{}, Sessions: r, Authorize: admin,
					Grants:          pinStorageGrantsSurface{},
					GrantsAuthorize: pinDeny("storage grants"),
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:  pinProbe{method: http.MethodPut, path: "/api/v1/storage/spaces/sp1/grants/usr-x", body: `{}`},
			admin: pinPtr(pinProbe{method: http.MethodPut, path: "/api/v1/storage/spaces/sp1/grants/usr-x", body: `{}`}),
		},
		{
			name: "sync",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewSyncService(SyncDeps{
					Surface: pinSyncSurface{}, Sessions: r,
					TaskAuthorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/sync/jobs"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/sync/jobs", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/sync/jobs", body: `{}`}),
			budget: MaxSyncJobBodyBytes,
		},
		{
			name:     "sync_endpoints",
			denyWord: "sync endpoints",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewSyncService(SyncDeps{
					Surface: pinSyncSurface{}, Sessions: r,
					TaskAuthorize:     admin,
					Endpoints:         pinSyncEndpoints{},
					EndpointAuthorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/sync/endpoints"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/sync/endpoints", body: `{}`}),
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/sync/endpoints", body: `{}`}),
			budget: MaxSyncEndpointBodyBytes,
		},
		{
			name: "totp",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewTOTPService(TOTPDeps{Manager: pinTOTPManager{}, Judge: pinFactorJudge{}, Sessions: r, Reauth: reauthTestProtector{}, Status: fakeTOTPStatus{}})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodPost, path: "/api/v1/account/totp/setup"},
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/account/totp/disable", body: `{}`}),
			budget: MaxLoginBodyBytes,
		},
		{
			name: "trash",
			build: func(t *testing.T, r SessionResolver, admin func(SessionPrincipal) error) http.Handler {
				svc, err := NewTrashService(TrashDeps{
					Surface: pinTrashSurface{}, Sessions: r,
					Authorize: admin, PolicyAuthorize: admin,
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/files/trash/candidates"},
			admin:  pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/files/trash/purge"}),
			decode: pinPtr(pinProbe{method: http.MethodPut, path: "/api/v1/files/trash/policies/f1", body: `{}`}),
			budget: MaxTrashPolicyBodyBytes,
		},
		{
			name: "upload",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				router, err := NewUploadsRouter(UploadDeps{Gateway: pinUploadGateway{}, Sessions: r})
				if err != nil {
					t.Fatal(err)
				}
				return router
			},
			auth:   pinProbe{method: http.MethodPost, path: "/api/v1/uploads/{uid}/adjudicate", body: `{}`},
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/uploads/{uid}/adjudicate", body: `{}`}),
			budget: MaxUploadBodyBytes,
		},
		{
			name: "versions",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewVersionsService(VersionsDeps{
					Surface: pinVersionsSurface{}, Sessions: r, RestoreAuthorizer: pinVersionsAuthorizer{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			auth:   pinProbe{method: http.MethodGet, path: "/api/v1/protection/versions/sources"},
			decode: pinPtr(pinProbe{method: http.MethodPost, path: "/api/v1/protection/versions/restore", body: `{}`, hdr: map[string]string{"Idempotency-Key": "k"}}),
			budget: MaxVersionsPlanBodyBytes,
		},
		{
			name: "login_public",
			build: func(t *testing.T, r SessionResolver, _ func(SessionPrincipal) error) http.Handler {
				svc, err := NewLoginService(LoginDeps{
					Credentials: pinPasswordAuthenticator{}, Sessions: pinLoginIssuer{}, Limiter: pinLoginLimiter{},
				})
				if err != nil {
					t.Fatal(err)
				}
				return svc.Handler()
			},
			decode: pinPtr(pinProbe{method: http.MethodPost, path: LoginPath, body: `{"loginName":"u","password":"p"}`}),
			budget: MaxLoginBodyBytes,
		},
	}

	for _, f := range faces {
		f := f
		t.Run(f.name, func(t *testing.T) {
			// 401 腿:无会话 cookie → 401/UNAUTHORIZED + 信封形状。词形是
			// 取证面,只钉 message 存在且非空(向导词形的取证钉在
			// setup_test.go);角色门在本腿不可达,注入词任取。
			if f.auth.method != "" {
				h := f.build(t, pinAbsent, pinDeny("unreached"))
				pinEnvelopeCheck(t, f.name+"/401", pinDo(t, h, f.auth), errs.CodeUnauthorized, nil)
			}

			// fallback 腿:会话解析器的非 typed 错误折叠成 INTERNAL
			// (码→500 是契约),且非 typed 文本不得泄漏上 wire。携带任意
			// cookie 让会话门进入解析器(非 typed 错误的触发器)。
			if f.auth.method != "" {
				h := f.build(t, pinBoom, pinDeny("unreached"))
				boom := pinProbe{method: f.auth.method, path: f.auth.path, body: f.auth.body, token: "tok"}
				rec := pinDo(t, h, boom)
				pinEnvelopeCheck(t, f.name+"/fallback500", rec, errs.CodeInternal, nil)
				if strings.Contains(rec.Body.String(), "boom") {
					t.Fatalf("%s/fallback500: untyped plumbing error leaked onto the wire: %s", f.name, rec.Body.String())
				}
			}

			// typed 腿:解析器的 typed UNAUTHORIZED 逐字透传(期望值由
			// 同一 fixture 错误独立构造——透传是契约)。
			if f.auth.method != "" {
				h := f.build(t, pinAbsent, pinDeny("unreached"))
				want := pinBody(t, errs.CodeUnauthorized, "session not found")
				typed := pinProbe{method: f.auth.method, path: f.auth.path, body: f.auth.body, token: "tok"}
				pinCheck(t, f.name+"/typed401", pinDo(t, h, typed), errs.CodeUnauthorized.HTTPStatus(), want)
			}

			// 403 腿:会话在、角色拒——角色门在形状门之前;注入门的 typed
			// 拒绝逐字透传(期望值由同一注入词独立构造)。
			if f.admin != nil {
				denyWord := f.denyWord
				if denyWord == "" {
					denyWord = "admin"
				}
				h := f.build(t, pinOK, pinDeny(denyWord))
				denyMsg := denyWord + ": pinned deny"
				req := *f.admin
				req.token = "tok"
				want := pinBody(t, errs.CodePermissionDenied, denyMsg, "principal", "usr-pin")
				pinCheck(t, f.name+"/403", pinDo(t, h, req), errs.CodePermissionDenied.HTTPStatus(), want)
			}

			// 解码腿:415 / 413 / 422(有效会话;解码门先于域面)。415/413
			// 的词形是取证面——只钉码 + 信封形状;413 另钉 limitBytes 预算
			// 值(预算是契约)。422 的期望值由同一输入喂 DecodeStrict 独立
			// 得出(透传是契约)。
			if f.decode != nil {
				h := f.build(t, pinOK, pinAllow)

				ct := *f.decode
				ct.token = "tok"
				ct.ct = "text/plain"
				pinEnvelopeCheck(t, f.name+"/415", pinDo(t, h, ct), errs.CodeUnsupportedMediaType, nil)

				big := *f.decode
				big.token = "tok"
				big.body = strings.Repeat("a", f.budget+1)
				pinEnvelopeCheck(t, f.name+"/413", pinDo(t, h, big), errs.CodePayloadTooLarge,
					map[string]string{"limitBytes": fmt.Sprint(f.budget)})

				bad := *f.decode
				bad.token = "tok"
				bad.body = `{"bogus":1}`
				pinCheck(t, f.name+"/422", pinDo(t, h, bad), errs.CodeSchemaInvalid.HTTPStatus(), pin422Body)
			}
		})
	}
}
