package api

// office_test.go — ONLYOFFICE 编辑会话面的竖切钉测(naslo-wsgw7):
// 会话形状/判权次序、doc 面的令牌门与版本轴、callback 面的保存腿
// (真实域写通道落盘 + 冲突拒绝)与 DS JWT 两种传输形态。
//
// 引擎侧用 officeStubEngine(会话签发走 onlyoffice 包的真实 SignToken,
// 回调验签走真实 VerifyToken/unwrap 路径——被钉的是本面的形状与分诊,
// DS 侧协议事实由 onlyoffice 包的 fixture 钉测另负其责)。保存腿用
// filesWriteDomainGateway(域 files.Service 直落 tempdir):冲突检测
// 与内容替换都是真实机制,不是 stub 自证。

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/files"
	"naslo/internal/errs"
	onlyofficeint "naslo/internal/integrations/onlyoffice"
	"naslo/internal/testutil"
)

// officeTestSecret 是 stub 引擎的共享密钥(≥16 字节)。
const officeTestSecret = "office-test-secret-0123456789ab"

// officeStubEngine 是 OfficeEngineSurface 的可编程 stub:签发/验签走
// onlyoffice 包的真实机器(密钥固定),Status 可编程。
type officeStubEngine struct {
	statusErr  error
	status     OfficeInstanceView
	signedCfgs []OfficeEditorConfig
	verify     OfficeCallbackBody
	verifyErr  error
}

func (e *officeStubEngine) Status(_ context.Context) (OfficeInstanceView, error) {
	if e.statusErr != nil {
		return OfficeInstanceView{}, e.statusErr
	}
	return e.status, nil
}

func (e *officeStubEngine) SignConfig(_ context.Context, config OfficeEditorConfig) (string, error) {
	e.signedCfgs = append(e.signedCfgs, config)
	return onlyofficeint.SignToken([]byte(officeTestSecret), config)
}

func (e *officeStubEngine) VerifyCallback(_ context.Context, authorization string, body []byte) (OfficeCallbackBody, error) {
	if e.verifyErr != nil {
		return OfficeCallbackBody{}, e.verifyErr
	}
	// 真实验签路径 + 生产适配器同形的 typed 映射(验签失败 =
	// UNAUTHORIZED;connect.go 的 Service.VerifyCallback 逐字同形)。
	cb, err := onlyofficeint.UnwrapCallback([]byte(officeTestSecret), authorization, body)
	if err != nil {
		return OfficeCallbackBody{}, errs.E(errs.CodeUnauthorized,
			"onlyoffice: the callback JWT is not one this service accepts")
	}
	return OfficeCallbackBody{
		Key:         cb.Key,
		Status:      cb.Status,
		URL:         cb.URL,
		ChangesURL:  cb.ChangesURL,
		FileType:    cb.FileType,
		LastSave:    cb.LastSave,
		NotModified: cb.NotModified,
		Users:       cb.Users,
	}, nil
}

func (e *officeStubEngine) DocumentTypeForExt(ext string) (string, bool) {
	return onlyofficeint.DocumentTypeForExt(ext)
}

func (e *officeStubEngine) Formats() []string { return onlyofficeint.EditFormats }

// officeStubWriteAuth 是写判定门的可编程 stub(filesStubReadAuth 同形,
// 独立类型让读/写 refusal 可以分开拨)。
type officeStubWriteAuth struct {
	refuse bool
	seen   []string
}

func (a *officeStubWriteAuth) Authorize(_ context.Context, principal, action, rootID, rel string) error {
	a.seen = append(a.seen, principal+"|"+action+"|"+rootID+"|"+rel)
	if a.refuse {
		return errs.E(errs.CodePermissionDenied, "office-test: write refused")
	}
	return nil
}

// officeTestEnv = filesEnv(真实域根/会话 stub/时钟)+ 真实域写通道 +
// office 面 handler。
type officeTestEnv struct {
	*filesEnv
	domain    *files.Service
	engine    *officeStubEngine
	writeAuth *officeStubWriteAuth
	handler   http.Handler
}

func newOfficeTestEnv(t *testing.T) *officeTestEnv {
	t.Helper()
	e := newFilesEnv(t)
	db := testutil.OpenControlClone(t)
	domain, err := files.NewService(db, files.Config{
		Roots:       filesWriteRoots{"sp1": e.dir},
		Authorizer:  filesWriteAllowAll{},
		Auditor:     filesWriteAuditEmitter{},
		YieldWindow: files.DefaultYieldWindow,
	})
	if err != nil {
		t.Fatalf("files.NewService: %v", err)
	}
	engine := &officeStubEngine{status: OfficeInstanceView{
		BaseURL:           "http://ds.example",
		CallbackBaseURL:   "",
		BackendVersion:    "10.0.0.169",
		SupportedContract: "onlyoffice-ds>=8",
	}}
	writeAuth := &officeStubWriteAuth{}
	svc, err := NewOfficeService(OfficeDeps{
		Gateway:         e.gateway,
		Sessions:        filesStubSessions{},
		RootsSource:     filesStubRootsSource{},
		ReadAuthorizer:  e.auth,
		WriteAuthorizer: writeAuth,
		WriteGateway:    filesWriteDomainGateway{svc: domain},
		Engine:          engine,
		TokenKeyFile:    writeKeyFile(t, 0o600),
		Now:             e.clock.Now,
	})
	if err != nil {
		t.Fatalf("NewOfficeService: %v", err)
	}
	return &officeTestEnv{filesEnv: e, domain: domain, engine: engine, writeAuth: writeAuth, handler: svc.Handler()}
}

// post 会话面请求(cookie "" = 匿名)。
func (e *officeTestEnv) post(path, body, cookie string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// get doc 面请求。
func (e *officeTestEnv) get(path string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// createSession 打一个编辑会话并返回应答(写文件由调用方先做)。
func (e *officeTestEnv) createSession(t *testing.T, rel string) officeSessionResponse {
	t.Helper()
	rec := e.post("/api/v1/office/session",
		`{"rootId":"sp1","path":"`+rel+`","lang":"zh-CN"}`, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("session %s: http %d: %s", rel, rec.Code, rec.Body.String())
	}
	var res officeSessionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("session response: %v", err)
	}
	return res
}

// otOf 从会话应答的 callbackUrl 提取 ot 令牌(doc/callback 共用同一令牌)。
func (e *officeTestEnv) otOf(t *testing.T, res officeSessionResponse) string {
	t.Helper()
	u, err := url.Parse(res.Editor.EditorConfig.CallbackURL)
	if err != nil {
		t.Fatalf("callbackUrl parse: %v", err)
	}
	ot := u.Query().Get("ot")
	if ot == "" {
		t.Fatal("callbackUrl carries no ot token")
	}
	return ot
}

// dsFileServer 起一个假 DS 缓存文件服务(回调 url 的下载端)。
func dsFileServer(t *testing.T, content []byte) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(content)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// --- session face -------------------------------------------------------------

func TestOfficeSessionRequiresSession(t *testing.T) {
	env := newOfficeTestEnv(t)
	env.write(t, "test.docx", "hello")
	rec := env.post("/api/v1/office/session", `{"rootId":"sp1","path":"test.docx"}`, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous session: http %d", rec.Code)
	}
}

func TestOfficeSessionShapeAndAuthOrder(t *testing.T) {
	env := newOfficeTestEnv(t)
	env.write(t, "test.docx", "hello")
	res := env.createSession(t, "test.docx")

	// 形状钉:api.js 地址、documentType、两个 URL、token 可验。
	if res.ApiScriptUrl != "http://ds.example/web-apps/apps/api/documents/api.js" {
		t.Fatalf("apiScriptUrl: %s", res.ApiScriptUrl)
	}
	if res.Editor.DocumentType != "word" {
		t.Fatalf("documentType: %s", res.Editor.DocumentType)
	}
	if res.Editor.Document.FileType != "docx" || res.Editor.Document.Title != "test.docx" {
		t.Fatalf("document facts: %+v", res.Editor.Document)
	}
	docURL, cbURL := res.Editor.Document.URL, res.Editor.EditorConfig.CallbackURL
	if !strings.Contains(docURL, "/api/v1/office/doc?ot=") {
		t.Fatalf("document.url: %s", docURL)
	}
	if !strings.Contains(cbURL, "/api/v1/office/callback?ot=") {
		t.Fatalf("callbackUrl: %s", cbURL)
	}
	if res.DocumentServerVersion != "10.0.0.169" {
		t.Fatalf("documentServerVersion: %s", res.DocumentServerVersion)
	}
	if _, err := onlyofficeint.VerifyToken([]byte(officeTestSecret), res.Token); err != nil {
		t.Fatalf("session token does not verify: %v", err)
	}
	// 判定次序钉:读与写都按 files.read/files.write 词形带 root+rel。
	seenRead := false
	seenWrite := false
	for _, s := range env.auth.seen {
		if s == "u-admin|"+FilesReadAction+"|sp1|test.docx" {
			seenRead = true
		}
	}
	for _, s := range env.writeAuth.seen {
		if s == "u-admin|"+FilesWriteAction+"|sp1|test.docx" {
			seenWrite = true
		}
	}
	if !seenRead || !seenWrite {
		t.Fatalf("auth judgments: read=%v write=%v", env.auth.seen, env.writeAuth.seen)
	}
}

func TestOfficeSessionRefusals(t *testing.T) {
	t.Run("engineNotConnected", func(t *testing.T) {
		env := newOfficeTestEnv(t)
		env.write(t, "test.docx", "hello")
		env.engine.statusErr = errs.E(errs.CodeNotFound, "onlyoffice-test: absent")
		rec := env.post("/api/v1/office/session", `{"rootId":"sp1","path":"test.docx"}`, env.sess())
		if rec.Code != errs.CodeDependencyBlocked.HTTPStatus() {
			t.Fatalf("unconnected: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("unsupportedFormat", func(t *testing.T) {
		env := newOfficeTestEnv(t)
		env.write(t, "notes.txt", "hello")
		rec := env.post("/api/v1/office/session", `{"rootId":"sp1","path":"notes.txt"}`, env.sess())
		if rec.Code != errs.CodeUnsupported.HTTPStatus() {
			t.Fatalf("txt session: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("writeRefused", func(t *testing.T) {
		env := newOfficeTestEnv(t)
		env.write(t, "test.docx", "hello")
		env.writeAuth.refuse = true
		rec := env.post("/api/v1/office/session", `{"rootId":"sp1","path":"test.docx"}`, env.sess())
		if rec.Code != errs.CodePermissionDenied.HTTPStatus() {
			t.Fatalf("write refused: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("missingFile", func(t *testing.T) {
		env := newOfficeTestEnv(t)
		rec := env.post("/api/v1/office/session", `{"rootId":"sp1","path":"absent.docx"}`, env.sess())
		if rec.Code != errs.CodeNotFound.HTTPStatus() {
			t.Fatalf("absent file: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("aggregateRoot", func(t *testing.T) {
		env := newOfficeTestEnv(t)
		rec := env.post("/api/v1/office/session", `{"rootId":"`+FilesVirtualRootID+`","path":"test.docx"}`, env.sess())
		if rec.Code != errs.CodePermissionDenied.HTTPStatus() {
			t.Fatalf("aggregate root: http %d body %s", rec.Code, rec.Body.String())
		}
	})
}

// --- doc face -----------------------------------------------------------------

func TestOfficeDocServesPinnedVersion(t *testing.T) {
	env := newOfficeTestEnv(t)
	env.write(t, "test.docx", "hello-doc")
	res := env.createSession(t, "test.docx")
	ot := env.otOf(t, res)

	rec := env.get("/api/v1/office/doc?ot=" + url.QueryEscape(ot))
	if rec.Code != http.StatusOK {
		t.Fatalf("doc: http %d body %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "hello-doc" {
		t.Fatalf("doc body: %q", got)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("doc: nosniff missing")
	}
	if rec.Header().Get("ETag") == "" {
		t.Fatal("doc: ETag missing")
	}
}

func TestOfficeDocTokenGates(t *testing.T) {
	t.Run("badToken", func(t *testing.T) {
		env := newOfficeTestEnv(t)
		rec := env.get("/api/v1/office/doc?ot=garbage")
		if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
			t.Fatalf("garbage token: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("missingToken", func(t *testing.T) {
		env := newOfficeTestEnv(t)
		rec := env.get("/api/v1/office/doc")
		if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
			t.Fatalf("no token: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("expiredToken", func(t *testing.T) {
		env := newOfficeTestEnv(t)
		env.write(t, "test.docx", "hello")
		res := env.createSession(t, "test.docx")
		ot := env.otOf(t, res)
		env.clock.advance(25 * time.Hour)
		rec := env.get("/api/v1/office/doc?ot=" + url.QueryEscape(ot))
		if rec.Code != CodeObjectTokenExpired.HTTPStatus() {
			t.Fatalf("expired: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("driftedToken", func(t *testing.T) {
		env := newOfficeTestEnv(t)
		env.write(t, "test.docx", "hello")
		res := env.createSession(t, "test.docx")
		ot := env.otOf(t, res)
		// 会话后的改写 = 另一个版本(观察窗内漂移即失效,令牌引用的
		// 是它观察到的那个版本)。
		env.write(t, "test.docx", "rewritten-elsewhere")
		rec := env.get("/api/v1/office/doc?ot=" + url.QueryEscape(ot))
		if rec.Code != CodeObjectDrifted.HTTPStatus() {
			t.Fatalf("drifted: http %d body %s", rec.Code, rec.Body.String())
		}
	})
}

// --- callback face ------------------------------------------------------------

// doCallback 发一次回调(status 体按 body 注入;transport = "header" 走
// Authorization: Bearer,"body" 走体内 token 字段)。
func (e *officeTestEnv) doCallback(t *testing.T, ot string, body map[string]any, transport, secret string) *httptest.ResponseRecorder {
	t.Helper()
	token := signCallbackWith(t, body, secret)
	wire := map[string]any{}
	for k, v := range body {
		wire[k] = v
	}
	var req *http.Request
	switch transport {
	case "header":
		wire["token"] = token // 实机:体内也带同一 token
		b, _ := json.Marshal(wire)
		req = httptest.NewRequest("POST", "/api/v1/office/callback?ot="+url.QueryEscape(ot), strings.NewReader(string(b)))
		req.Header.Set("Authorization", "Bearer "+token)
	case "body":
		wire["token"] = token
		b, _ := json.Marshal(wire)
		req = httptest.NewRequest("POST", "/api/v1/office/callback?ot="+url.QueryEscape(ot), strings.NewReader(string(b)))
	default:
		t.Fatalf("transport %q", transport)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func signCallbackWith(t *testing.T, body map[string]any, secret string) string {
	t.Helper()
	now := time.Now().Unix()
	payload := map[string]any{"payload": body, "operation": "callback", "iat": now, "exp": now + 300}
	token, err := onlyofficeint.SignToken([]byte(secret), payload)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return token
}

func callbackError(t *testing.T, rec *httptest.ResponseRecorder) int {
	t.Helper()
	var res struct {
		Error int `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("callback response: %v (%s)", err, rec.Body.String())
	}
	return res.Error
}

func TestOfficeCallbackSaveReadyWritesThroughDomain(t *testing.T) {
	env := newOfficeTestEnv(t)
	env.write(t, "test.docx", "original")
	res := env.createSession(t, "test.docx")
	ot := env.otOf(t, res)
	key := res.Editor.Document.Key

	edited := "edited-by-ds"
	dsURL := dsFileServer(t, []byte(edited))
	env.engine.status.BaseURL = dsURL // 登记 host 与缓存服务同机(腿⑥②的合法形态)
	rec := env.doCallback(t, ot, map[string]any{
		"key": key, "status": 2, "url": dsURL + "/cache/output.docx", "filetype": "docx",
	}, "header", officeTestSecret)
	if rec.Code != http.StatusOK || callbackError(t, rec) != 0 {
		t.Fatalf("callback: http %d body %s", rec.Code, rec.Body.String())
	}
	// 写后必观察:文件真的是新内容(域通道落盘,不是应答自证)。
	got, err := testutilReadFile(t, filepath.Join(env.dir, "test.docx"))
	if err != nil || got != edited {
		t.Fatalf("file after save: %q err %v", got, err)
	}
	// 保存主体是会话创建者(域判权与审计的事实)。
	if !writeSeenHas(env.writeAuth.seen, "u-admin|"+FilesWriteAction+"|sp1|test.docx") {
		t.Fatalf("write judgments: %v", env.writeAuth.seen)
	}
}

func TestOfficeCallbackDriftRefusesSave(t *testing.T) {
	env := newOfficeTestEnv(t)
	env.write(t, "test.docx", "original")
	res := env.createSession(t, "test.docx")
	ot := env.otOf(t, res)
	key := res.Editor.Document.Key

	// 会话后的并发改写:保存必须被条件写拒绝,底稿保持并发版本。
	env.write(t, "test.docx", "concurrent-edit")
	dsURL := dsFileServer(t, []byte("edited-by-ds"))
	env.engine.status.BaseURL = dsURL // 登记 host 与缓存服务同机(腿⑥②的合法形态)
	rec := env.doCallback(t, ot, map[string]any{
		"key": key, "status": 2, "url": dsURL + "/cache/output.docx", "filetype": "docx",
	}, "header", officeTestSecret)
	if rec.Code != http.StatusOK || callbackError(t, rec) != 1 {
		t.Fatalf("drifted callback: http %d body %s", rec.Code, rec.Body.String())
	}
	got, err := testutilReadFile(t, filepath.Join(env.dir, "test.docx"))
	if err != nil || got != "concurrent-edit" {
		t.Fatalf("file after refused save: %q err %v", got, err)
	}
}

func TestOfficeCallbackTransportAndGates(t *testing.T) {
	newEnv := func(t *testing.T) (*officeTestEnv, string, string) {
		env := newOfficeTestEnv(t)
		env.write(t, "test.docx", "original")
		res := env.createSession(t, "test.docx")
		return env, env.otOf(t, res), res.Editor.Document.Key
	}
	t.Run("bodyTokenFallback", func(t *testing.T) {
		env, ot, key := newEnv(t)
		dsURL := dsFileServer(t, []byte("edited"))
		env.engine.status.BaseURL = dsURL // 登记 host 与缓存服务同机(腿⑥②的合法形态)
		rec := env.doCallback(t, ot, map[string]any{
			"key": key, "status": 2, "url": dsURL + "/o.docx",
		}, "body", officeTestSecret)
		if rec.Code != http.StatusOK || callbackError(t, rec) != 0 {
			t.Fatalf("body transport: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("wrongSecret", func(t *testing.T) {
		env, ot, key := newEnv(t)
		dsURL := dsFileServer(t, []byte("edited"))
		rec := env.doCallback(t, ot, map[string]any{
			"key": key, "status": 2, "url": dsURL + "/o.docx",
		}, "header", "a-completely-different-secret!")
		if rec.Code != errs.CodeUnauthorized.HTTPStatus() {
			t.Fatalf("wrong secret: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("foreignKey", func(t *testing.T) {
		env, ot, _ := newEnv(t)
		dsURL := dsFileServer(t, []byte("edited"))
		rec := env.doCallback(t, ot, map[string]any{
			"key": "some-other-session-key", "status": 2, "url": dsURL + "/o.docx",
		}, "header", officeTestSecret)
		if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
			t.Fatalf("foreign key: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("statusClosedIsNoop", func(t *testing.T) {
		env, ot, key := newEnv(t)
		// 基线 = 会话创建自身的写判定(handleSession 的 files.write 前置门);
		// 回调不得新增任何判定。
		baseline := len(env.writeAuth.seen)
		rec := env.doCallback(t, ot, map[string]any{"key": key, "status": 4}, "header", officeTestSecret)
		if rec.Code != http.StatusOK || callbackError(t, rec) != 0 {
			t.Fatalf("closed: http %d body %s", rec.Code, rec.Body.String())
		}
		if len(env.writeAuth.seen) != baseline {
			t.Fatalf("closed triggered write judgments: %v", env.writeAuth.seen)
		}
	})
	t.Run("statusEditingIsNoop", func(t *testing.T) {
		env, ot, key := newEnv(t)
		rec := env.doCallback(t, ot, map[string]any{"key": key, "status": 1}, "header", officeTestSecret)
		if rec.Code != http.StatusOK || callbackError(t, rec) != 0 {
			t.Fatalf("editing: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("unknownStatusRefused", func(t *testing.T) {
		env, ot, key := newEnv(t)
		rec := env.doCallback(t, ot, map[string]any{"key": key, "status": 99}, "header", officeTestSecret)
		if rec.Code != http.StatusOK || callbackError(t, rec) != 1 {
			t.Fatalf("unknown status: http %d body %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("saveAfterWriteRevocationRefused", func(t *testing.T) {
		env, ot, key := newEnv(t)
		dsURL := dsFileServer(t, []byte("edited"))
		env.writeAuth.refuse = true // 会话创建后被撤销(逐请求重判)
		rec := env.doCallback(t, ot, map[string]any{
			"key": key, "status": 2, "url": dsURL + "/o.docx",
		}, "header", officeTestSecret)
		if rec.Code != http.StatusOK || callbackError(t, rec) != 1 {
			t.Fatalf("revoked save: http %d body %s", rec.Code, rec.Body.String())
		}
		got, err := testutilReadFile(t, filepath.Join(env.dir, "test.docx"))
		if err != nil || got != "original" {
			t.Fatalf("file after revoked save: %q err %v", got, err)
		}
	})
}

func TestOfficeDocumentKeyTracksVersion(t *testing.T) {
	env := newOfficeTestEnv(t)
	env.write(t, "test.docx", "v1")
	res1 := env.createSession(t, "test.docx")
	env.write(t, "test.docx", "v2")
	res2 := env.createSession(t, "test.docx")
	if res1.Editor.Document.Key == "" || res2.Editor.Document.Key == "" {
		t.Fatal("document keys empty")
	}
	if res1.Editor.Document.Key == res2.Editor.Document.Key {
		t.Fatal("document key did not rotate with the version")
	}
	// 同一版本重开会话:键稳定(DS 缓存/协作会话连续)。
	res3 := env.createSession(t, "test.docx")
	if res3.Editor.Document.Key != res2.Editor.Document.Key {
		t.Fatal("same version produced a different document key")
	}
}

// --- capability report office 轴 ------------------------------------------------

type officeStubCaps struct {
	caps OfficeCaps
	err  error
}

func (c officeStubCaps) Capabilities(context.Context) (OfficeCaps, error) {
	return c.caps, c.err
}

func TestPreviewCapabilitiesOfficeSection(t *testing.T) {
	t.Run("notAssembled", func(t *testing.T) {
		e := newFilesEnv(t)
		rec := e.post("/api/v1/files/preview/capabilities", nil, e.sess())
		if rec.Code != http.StatusOK {
			t.Fatalf("caps: http %d", rec.Code)
		}
		var caps PreviewCapabilities
		if err := json.Unmarshal(rec.Body.Bytes(), &caps); err != nil {
			t.Fatal(err)
		}
		if caps.Office.Available || caps.Office.Formats == nil || len(caps.Office.Formats) != 0 {
			t.Fatalf("unassembled office axis: %+v", caps.Office)
		}
	})
	t.Run("connected", func(t *testing.T) {
		e := newFilesEnv(t)
		e.svc.officeCaps = officeStubCaps{caps: OfficeCaps{Available: true,
			Formats: []string{"docx", "xlsx"}}}
		rec := e.post("/api/v1/files/preview/capabilities", nil, e.sess())
		var caps PreviewCapabilities
		if err := json.Unmarshal(rec.Body.Bytes(), &caps); err != nil {
			t.Fatal(err)
		}
		if !caps.Office.Available || len(caps.Office.Formats) != 2 {
			t.Fatalf("connected office axis: %+v", caps.Office)
		}
	})
	t.Run("registryReadErrorPropagates", func(t *testing.T) {
		e := newFilesEnv(t)
		e.svc.officeCaps = officeStubCaps{err: errs.E(errs.CodeInternal, "office-test: registry unreadable")}
		rec := e.post("/api/v1/files/preview/capabilities", nil, e.sess())
		if rec.Code == http.StatusOK {
			t.Fatalf("registry error answered 200: %s", rec.Body.String())
		}
	})
}

// --- 小工具 ---------------------------------------------------------------------

func testutilReadFile(t *testing.T, path string) (string, error) {
	t.Helper()
	b, err := os.ReadFile(path)
	return string(b), err
}

func writeSeenHas(seen []string, want string) bool {
	for _, s := range seen {
		if s == want {
			return true
		}
	}
	return false
}

// TestOfficeCallbackDownloadRefusesRedirects 钉保存回调取数腿的重定向
// 拒绝(naslo-keg72):cb.URL 的 DS 答 302 时不得改道取数——回调失败如实
// error 1,底稿原样(取数字节只来自登记的回调 URL 本身)。
func TestOfficeCallbackDownloadRefusesRedirects(t *testing.T) {
	env := newOfficeTestEnv(t)
	env.write(t, "test.docx", "original")
	res := env.createSession(t, "test.docx")
	ot := env.otOf(t, res)
	key := res.Editor.Document.Key

	targetHits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits++
		_, _ = w.Write([]byte("redirected-payload"))
	}))
	t.Cleanup(target.Close)
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	t.Cleanup(redirector.Close)
	// 登记 host = 重定向者(腿⑥②的合法形态):被钉的是「cb.URL 的应答
	// 302 不得改道取数」这一机制本身,不是 host 拒绝。
	env.engine.status.BaseURL = redirector.URL

	rec := env.doCallback(t, ot, map[string]any{
		"key": key, "status": 2, "url": redirector.URL + "/cache/output.docx", "filetype": "docx",
	}, "header", officeTestSecret)
	if rec.Code != http.StatusOK || callbackError(t, rec) != 1 {
		t.Fatalf("redirected download: http %d body %s, want callback error 1", rec.Code, rec.Body.String())
	}
	if targetHits != 0 {
		t.Fatalf("redirect target hit %d time(s); the save leg must not fetch from a redirect", targetHits)
	}
	got, err := testutilReadFile(t, filepath.Join(env.dir, "test.docx"))
	if err != nil || got != "original" {
		t.Fatalf("file after refused download: %q err %v", got, err)
	}
}

// TestOfficeSessionDerivesSchemeFromRequestTransport 钉腿⑥①:回调基址
// 缺省推导协议化——r.TLS 在场(TLS 部署形态)推导 https 基址,DS 的
// 拉取/回调 URL 不再被硬编码钉死在 http;登记的 callback_base_url 仍然
// 优先(显式操作员事实压过传输面推导)。
func TestOfficeSessionDerivesSchemeFromRequestTransport(t *testing.T) {
	env := newOfficeTestEnv(t)
	env.write(t, "test.docx", "hello")
	req := httptest.NewRequest("POST", "/api/v1/office/session",
		strings.NewReader(`{"rootId":"sp1","path":"test.docx"}`))
	req.Header.Set("Content-Type", "application/json")
	req.TLS = &tls.ConnectionState{} // https 部署形态(终结在 Naslo)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: env.sess()})
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("tls session: %d %s", rec.Code, rec.Body.String())
	}
	var res officeSessionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("tls session response: %v", err)
	}
	if !strings.HasPrefix(res.Editor.Document.URL, "https://") ||
		!strings.HasPrefix(res.Editor.EditorConfig.CallbackURL, "https://") {
		t.Fatalf("tls request derived non-https URLs: doc %q callback %q",
			res.Editor.Document.URL, res.Editor.EditorConfig.CallbackURL)
	}

	// 登记 callback_base_url 在场时压过传输面推导(DS 网络视图与浏览器
	// 不同时的显式操作员事实,既有语义不因协议化改变)。
	env2 := newOfficeTestEnv(t)
	env2.engine.status.CallbackBaseURL = "http://callback-registered.example"
	env2.write(t, "test.docx", "hello")
	req2 := httptest.NewRequest("POST", "/api/v1/office/session",
		strings.NewReader(`{"rootId":"sp1","path":"test.docx"}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.TLS = &tls.ConnectionState{}
	req2.AddCookie(&http.Cookie{Name: SessionCookieName, Value: env2.sess()})
	rec2 := httptest.NewRecorder()
	env2.handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("registered-base session: %d %s", rec2.Code, rec2.Body.String())
	}
	var res2 officeSessionResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &res2); err != nil {
		t.Fatalf("registered-base session response: %v", err)
	}
	if !strings.HasPrefix(res2.Editor.Document.URL, "http://callback-registered.example/") ||
		!strings.HasPrefix(res2.Editor.EditorConfig.CallbackURL, "http://callback-registered.example/") {
		t.Fatalf("registered callback base overridden by transport derivation: doc %q callback %q",
			res2.Editor.Document.URL, res2.Editor.EditorConfig.CallbackURL)
	}
}

// TestOfficeCallbackSavePinsRegisteredDSHost 钉腿⑥②:保存回调的下载
// URL host 不在登记实例 BaseURL 的主机上 = 别的网络位置,即使 DS 共享
// 密 JWT 验签通过(JWT 是主门,host 钉是纵深防御)也拒绝出站取数——
// {"error":1},缓存服务零命中,底稿原样。
func TestOfficeCallbackSavePinsRegisteredDSHost(t *testing.T) {
	env := newOfficeTestEnv(t) // 登记事实:BaseURL = http://ds.example
	env.write(t, "test.docx", "original")
	res := env.createSession(t, "test.docx")
	ot := env.otOf(t, res)
	key := res.Editor.Document.Key

	hits := 0
	offHost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write([]byte("payload-from-elsewhere"))
	}))
	t.Cleanup(offHost.Close)

	rec := env.doCallback(t, ot, map[string]any{
		"key": key, "status": 2, "url": offHost.URL + "/cache/output.docx", "filetype": "docx",
	}, "header", officeTestSecret)
	if rec.Code != http.StatusOK || callbackError(t, rec) != 1 {
		t.Fatalf("off-host callback: http %d body %s, want callback error 1", rec.Code, rec.Body.String())
	}
	if hits != 0 {
		t.Fatalf("off-host cache server hit %d time(s); the save leg must not fetch off the registered host", hits)
	}
	got, err := testutilReadFile(t, filepath.Join(env.dir, "test.docx"))
	if err != nil || got != "original" {
		t.Fatalf("file after off-host callback: %q err %v", got, err)
	}
}
