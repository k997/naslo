package api

// upload_tus_test.go — tus 桥的协议语义钉测(naslo-y9rm)。
//
// 桥的每一腿按真实 tus wire(HTTP)驱动,钉的是「tus 词到域词」的映射:
//
//	creation POST   → CreateUpload(rootId/path/sha256 元数据、声明长度、配额预留)
//	HEAD            → GetUpload(frontier 权威,offset 逐字投影)
//	PATCH 中间块    → WriteChunk(域 CAS/frontier 纪律不重述)
//	PATCH 最后一块  → 写后读 frontier,内联 CommitUpload(域按声明 digest 核实字节)
//	PATCH UNCERTAIN → 503 + OPERATION_UNCERTAIN 词 + 裁决通道指名
//	DELETE          → AbortUpload(发布窗口由域拒绝)
//	域 typed 拒绝   → 状态逐字(CHUNK_OFFSET_CONFLICT 409 …)
//
// 网关替身是可编程账本(不是域本体):域纪律由域自身的 IO-001 族钉测
// 钉死,这里只钉桥的方向与词形。

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// tusFakeGateway 是可编程 UploadGateway:固定会话行 + 逐调用记录。
type tusFakeGateway struct {
	session   UploadSessionView
	createErr error
	writeErr  error
	commitErr error
	abortErr  error
	// commitRes 是 CommitUpload 的返回值(成功腿与 UNCERTAIN 错误腿都
	// 逐字返回——与真实网关契约一致:UNCERTAIN 的结果体随错误同行)。
	// 零值时成功腿返回默认 COMMITTED 形状。
	commitRes UploadCommitResult

	creates []tusCreateCall
	writes  []tusWriteCall
	commits []tusCommitCall
	aborts  int
}

type tusCreateCall struct {
	principal, rootID, path string
	totalSize               int64
	digest                  string
}
type tusWriteCall struct {
	principal, uid string
	offset         int64
	body           []byte
}
type tusCommitCall struct {
	principal, uid string
	revision       int64
}

func (g *tusFakeGateway) CreateUpload(ctx context.Context, principal, rootID, path string, totalSize int64, digest string) (UploadSessionView, error) {
	g.creates = append(g.creates, tusCreateCall{principal, rootID, path, totalSize, digest})
	if g.createErr != nil {
		return UploadSessionView{}, g.createErr
	}
	g.session.TotalSize = totalSize
	return g.session, nil
}

func (g *tusFakeGateway) WriteChunk(ctx context.Context, principal, uid string, offset int64, digest string, body []byte) (UploadChunkReceipt, error) {
	g.writes = append(g.writes, tusWriteCall{principal, uid, offset, body})
	if g.writeErr != nil {
		return UploadChunkReceipt{}, g.writeErr
	}
	g.session.Frontier = offset + int64(len(body))
	return UploadChunkReceipt{UID: uid, Frontier: g.session.Frontier, State: g.session.State}, nil
}

func (g *tusFakeGateway) CommitUpload(ctx context.Context, principal, uid string, revision int64) (UploadCommitResult, error) {
	g.commits = append(g.commits, tusCommitCall{principal, uid, revision})
	if g.commitErr != nil {
		return g.commitRes, g.commitErr
	}
	if (g.commitRes == UploadCommitResult{}) {
		g.commitRes = UploadCommitResult{UID: uid, State: "COMMITTED", Revision: revision}
	}
	g.session.State = "COMMITTED"
	return g.commitRes, nil
}

func (g *tusFakeGateway) GetUpload(ctx context.Context, principal, uid string) (UploadSessionView, error) {
	return g.session, nil
}

func (g *tusFakeGateway) AbortUpload(ctx context.Context, principal, uid string) (UploadSessionView, error) {
	g.aborts++
	if g.abortErr != nil {
		return UploadSessionView{}, g.abortErr
	}
	g.session.State = "ABORTED"
	return g.session, nil
}

func (g *tusFakeGateway) AdjudicateUpload(ctx context.Context, principal, uid, decision string) (UploadSessionView, error) {
	return g.session, nil
}

// tusHarness 装配会话门 + tus handler 的真实 HTTP 面(无事件缝)。
func tusHarness(t *testing.T, gw *tusFakeGateway) http.Handler {
	t.Helper()
	return tusHarnessWithEvents(t, gw, nil)
}

// tusHarnessWithEvents 同上,注入变更提示接缝(发布时点钉测用)。
func tusHarnessWithEvents(t *testing.T, gw *tusFakeGateway, pub ChangePublisher) http.Handler {
	t.Helper()
	gate := newSessionGate(pinResolver{allow: true}, func() time.Time { return time.Unix(0, 0) }, "upload")
	tusHandler, err := NewTusUploadHandler(TusDeps{Gateway: gw, Events: pub})
	if err != nil {
		t.Fatalf("tus handler: %v", err)
	}
	return WrapTusWithSession(gate, tusHandler)
}

func tusReq(t *testing.T, h http.Handler, method, path string, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "tok"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// tusEncodeMetadata 按 tus 规范编码 Upload-Metadata(逗号分隔的
// "key base64value" 对;空值可省 base64 段)。
func tusEncodeMetadata(kv map[string]string) string {
	parts := make([]string, 0, len(kv))
	for k, v := range kv {
		if v == "" {
			parts = append(parts, k)
			continue
		}
		parts = append(parts, k+" "+tusB64(v))
	}
	return strings.Join(parts, ",")
}

func tusB64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestTusCreationBridgesMetadataAndQuota(t *testing.T) {
	gw := &tusFakeGateway{session: UploadSessionView{UID: "up-1", State: "PENDING"}}
	h := tusHarness(t, gw)

	rec := tusReq(t, h, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
		"Tus-Resumable": "1.0.0",
		"Upload-Length": "4096",
		"Upload-Metadata": tusEncodeMetadata(map[string]string{
			"rootId": "spc-1", "path": "docs/a.bin", "sha256": strings.Repeat("ab", 32),
		}),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("creation = %d body=%s, want 201", rec.Code, rec.Body.String())
	}
	if len(gw.creates) != 1 {
		t.Fatalf("creates = %d, want 1", len(gw.creates))
	}
	c := gw.creates[0]
	if c.principal != "usr-pin" || c.rootID != "spc-1" || c.path != "docs/a.bin" || c.totalSize != 4096 || c.digest != strings.Repeat("ab", 32) {
		t.Fatalf("create call = %+v, want metadata bridged verbatim", c)
	}
	if rec.Header().Get("Location") == "" {
		t.Fatal("creation must answer a Location resource")
	}

	// 域 typed 拒绝逐字:QUOTA_EXCEEDED → 507。
	gw2 := &tusFakeGateway{createErr: errs.E(errs.Code("QUOTA_EXCEEDED"), "upload: quota exceeded")}
	rec = tusReq(t, h, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Length": "1", "Upload-Metadata": "rootId",
	})
	_ = gw2
	h2 := tusHarness(t, gw2)
	rec = tusReq(t, h2, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Length": "1", "Upload-Metadata": "rootId",
	})
	if rec.Code != errs.Code("QUOTA_EXCEEDED").HTTPStatus() {
		t.Fatalf("quota refusal = %d, want %d", rec.Code, errs.Code("QUOTA_EXCEEDED").HTTPStatus())
	}
	if !strings.Contains(rec.Body.String(), "QUOTA_EXCEEDED") {
		t.Fatalf("refusal body lacks verbatim word: %s", rec.Body.String())
	}
}

func TestTusZeroByteUncertainCreationRetainsResourceLocation(t *testing.T) {
	gw := &tusFakeGateway{
		session:   UploadSessionView{UID: "up-zero", State: "PENDING"},
		commitErr: errs.E(errs.CodeOperationUncertain, "upload: publish effect is visible but unproven"),
	}
	h := tusHarness(t, gw)
	rec := tusReq(t, h, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Length": "0", "Upload-Metadata": "rootId c3BjLTE=",
	})
	if rec.Code != errs.CodeOperationUncertain.HTTPStatus() {
		t.Fatalf("zero-byte creation = %d body=%s, want 503", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != TusUploadsBasePath+"up-zero" {
		t.Fatalf("uncertain creation Location = %q, want %q", got, TusUploadsBasePath+"up-zero")
	}
	if !strings.Contains(rec.Body.String(), "COMMIT_UNCERTAIN") || !strings.Contains(rec.Body.String(), "adjudicate") {
		t.Fatalf("zero-byte uncertainty body lacks explicit adjudication: %s", rec.Body.String())
	}
}

func TestTusHeadProjectsFrontier(t *testing.T) {
	gw := &tusFakeGateway{session: UploadSessionView{UID: "up-1", State: "ACTIVE", TotalSize: 100, Frontier: 64}}
	h := tusHarness(t, gw)
	rec := tusReq(t, h, http.MethodHead, "/api/v1/uploads/up-1", "", map[string]string{"Tus-Resumable": "1.0.0"})
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Upload-Offset"); got != "64" {
		t.Fatalf("Upload-Offset = %q, want 64 (frontier 权威)", got)
	}
	if got := rec.Header().Get("Upload-Length"); got != "100" {
		t.Fatalf("Upload-Length = %q, want 100", got)
	}
}

func TestTusPatchBridgesChunkAndCommitsOnCompletion(t *testing.T) {
	gw := &tusFakeGateway{session: UploadSessionView{UID: "up-1", State: "ACTIVE", TotalSize: 8, Frontier: 0}}
	h := tusHarness(t, gw)
	rec := tusReq(t, h, http.MethodPatch, "/api/v1/uploads/up-1", "12345678", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PATCH = %d body=%s, want 204", rec.Code, rec.Body.String())
	}
	if len(gw.writes) != 1 || gw.writes[0].offset != 0 || string(gw.writes[0].body) != "12345678" {
		t.Fatalf("write call = %+v, want body bridged at offset", gw.writes)
	}
	if len(gw.commits) != 1 {
		t.Fatalf("commits = %d, want 1 (最后一块内联发布)", len(gw.commits))
	}
	if gw.commits[0].revision != gw.session.Revision {
		t.Fatalf("commit call = %+v, want fresh revision", gw.commits[0])
	}

	// 中间块不触发发布。
	gw2 := &tusFakeGateway{session: UploadSessionView{UID: "up-2", State: "ACTIVE", TotalSize: 100, Frontier: 0}}
	h2 := tusHarness(t, gw2)
	rec = tusReq(t, h2, http.MethodPatch, "/api/v1/uploads/up-2", "part", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent || len(gw2.commits) != 0 {
		t.Fatalf("mid PATCH = %d commits=%d, want 204/0", rec.Code, len(gw2.commits))
	}

	// 域 offset 冲突逐字:CHUNK_OFFSET_CONFLICT → 409。
	gw3 := &tusFakeGateway{session: UploadSessionView{UID: "up-3", State: "ACTIVE", TotalSize: 100, Frontier: 4}}
	h3 := tusHarness(t, gw3)
	rec = tusReq(t, h3, http.MethodPatch, "/api/v1/uploads/up-3", "x", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "7", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ERR_MISMATCHED_OFFSET") {
		t.Fatalf("offset authority = %d body=%s, want 409 + verbatim tus word", rec.Code, rec.Body.String())
	}
}

func TestTusUncertainSurfaces503WithAdjudicationWord(t *testing.T) {
	gw := &tusFakeGateway{session: UploadSessionView{UID: "up-1", State: "ACTIVE", TotalSize: 4, Frontier: 0},
		commitErr: errs.E(errs.CodeOperationUncertain, "upload: publish effect is visible but unproven")}
	h := tusHarness(t, gw)
	rec := tusReq(t, h, http.MethodPatch, "/api/v1/uploads/up-1", "abcd", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != errs.CodeOperationUncertain.HTTPStatus() {
		t.Fatalf("uncertain PATCH = %d, want 503", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "OPERATION_UNCERTAIN") || !strings.Contains(body, "COMMIT_UNCERTAIN") || !strings.Contains(body, "adjudicate") {
		t.Fatalf("uncertain body lacks the adjudication words: %s", body)
	}
}

func TestTusTerminateBridgesAbort(t *testing.T) {
	gw := &tusFakeGateway{session: UploadSessionView{UID: "up-1", State: "ACTIVE", TotalSize: 10, Frontier: 4}}
	h := tusHarness(t, gw)
	rec := tusReq(t, h, http.MethodDelete, "/api/v1/uploads/up-1", "", map[string]string{"Tus-Resumable": "1.0.0"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d, want 204", rec.Code)
	}
	if gw.aborts != 1 {
		t.Fatalf("aborts = %d, want 1", gw.aborts)
	}
	rec = tusReq(t, h, http.MethodHead, "/api/v1/uploads/up-1", "", map[string]string{"Tus-Resumable": "1.0.0"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("HEAD after termination = %d, want 404", rec.Code)
	}
	rec = tusReq(t, h, http.MethodPatch, "/api/v1/uploads/up-1", "x", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "4", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "ERR_UPLOAD_TERMINATED") {
		t.Fatalf("PATCH after termination = %d body=%q, want 404 + ERR_UPLOAD_TERMINATED", rec.Code, rec.Body.String())
	}

	// 发布窗口 abort 由域拒绝:OPERATION_UNCERTAIN → 503,绝不与发布竞争。
	gw2 := &tusFakeGateway{session: UploadSessionView{UID: "up-2", State: "ACTIVE"},
		abortErr: errs.E(errs.CodeOperationUncertain, "upload: session is in the publish window")}
	h2 := tusHarness(t, gw2)
	rec = tusReq(t, h2, http.MethodDelete, "/api/v1/uploads/up-2", "", map[string]string{"Tus-Resumable": "1.0.0"})
	if rec.Code != errs.CodeOperationUncertain.HTTPStatus() || !strings.Contains(rec.Body.String(), "OPERATION_UNCERTAIN") {
		t.Fatalf("publish-window abort = %d body=%s, want 503 + verbatim word", rec.Code, rec.Body.String())
	}
}

func TestTusSessionGateAnswersBeforeTus(t *testing.T) {
	gw := &tusFakeGateway{session: UploadSessionView{UID: "up-1"}}
	gate := newSessionGate(pinResolver{raw: errors.New("boom")}, func() time.Time { return time.Unix(0, 0) }, "upload").withFallbackFace("setup")
	tusHandler, err := NewTusUploadHandler(TusDeps{Gateway: gw})
	if err != nil {
		t.Fatalf("tus handler: %v", err)
	}
	h := WrapTusWithSession(gate, tusHandler)
	rec := tusReq(t, h, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Length": "1", "Upload-Metadata": "rootId",
	})
	if rec.Code != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("gate fallback = %d, want 500 (setup 词)", rec.Code)
	}
}

func TestUploadsRouterDispatchesByTusWord(t *testing.T) {
	gw := &tusFakeGateway{session: UploadSessionView{UID: "up-1", State: "ACTIVE", TotalSize: 100, Frontier: 4}}
	router, err := NewUploadsRouter(UploadDeps{Gateway: gw, Sessions: pinResolver{allow: true}, Now: func() time.Time { return time.Unix(0, 0) }})
	if err != nil {
		t.Fatalf("router: %v", err)
	}
	// OPTIONS publishes the tus capability contract and must reach the tus
	// handler even though legacy requests do not carry Tus-Resumable.
	rec := tusReq(t, router, http.MethodOptions, "/api/v1/uploads/", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Tus-Version") != "1.0.0" {
		t.Fatalf("tus discovery via router = %d, version=%q, want 200/1.0.0", rec.Code, rec.Header().Get("Tus-Version"))
	}
	if got := rec.Header().Get("Tus-Extension"); !strings.Contains(got, "creation") || !strings.Contains(got, "termination") {
		t.Fatalf("tus extensions via router = %q, want creation and termination", got)
	}
	// The trailing-slash creation route is tus even when the protocol header
	// is missing; it must never fall through to the legacy JSON create route.
	rec = tusReq(t, router, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
		"Upload-Length": "8", "Upload-Metadata": "rootId c3BjLTE=",
	})
	if rec.Code != http.StatusPreconditionFailed || len(gw.creates) != 0 {
		t.Fatalf("headerless tus creation = %d creates=%d, want 412 and no legacy create", rec.Code, len(gw.creates))
	}
	// Tus-Resumable POST → tus 面(creation 腿)。
	rec = tusReq(t, router, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Length": "8", "Upload-Metadata": "rootId c3BjLTE=",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("tus creation via router = %d, want 201", rec.Code)
	}
	// PATCH → tus 面。
	rec = tusReq(t, router, http.MethodPatch, "/api/v1/uploads/up-1", "data", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "4", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("tus patch via router = %d, want 204", rec.Code)
	}
	// 旧私有协议词已退役(naslo-gwd3):分发器把旧词显式折成 404,不落
	// tus 面——旧 create 无斜杠路径与旧 GET 状态都不得到达网关。
	createsBefore := len(gw.creates)
	rec = tusReq(t, router, http.MethodPost, "/api/v1/uploads", `{}`, map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusNotFound || len(gw.creates) != createsBefore {
		t.Fatalf("retired create = %d creates=%d, want 404 and no gateway reach", rec.Code, len(gw.creates))
	}
	rec = tusReq(t, router, http.MethodGet, "/api/v1/uploads/up-1", "", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("retired session GET = %d, want 405 (tusd: GET 不是 tus 词且下载已关)", rec.Code)
	}
}

// TestTusFaceEmitsNoCORSReflection 钉住 tus 面的 CORS 关闭
// (naslo-qbuz):tusd 缺省会反射任意 Origin 并放行宽泛 Methods/Headers;
// 同源 SPA 不参与 CORS 协议——携带 Origin 的预检/实际请求不得取得任何
// Access-Control-* 应答头。
func TestTusFaceEmitsNoCORSReflection(t *testing.T) {
	gw := &tusFakeGateway{session: UploadSessionView{UID: "up-1", State: "PENDING"}}
	h := tusHarness(t, gw)
	req := httptest.NewRequest(http.MethodOptions, TusUploadsBasePath+"/", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Access-Control-Request-Method", http.MethodPatch)
	req.Header.Set("Access-Control-Request-Headers", "tus-resumable,upload-offset,x-csrf-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	for k := range rec.Header() {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Fatalf("tus face reflected a CORS header %q=%v (want CORS disabled)", k, rec.Header().Get(k))
		}
	}
	// 实际 PATCH 请求的 Origin 同样不得换取 ACAO 反射。
	req2 := httptest.NewRequest(http.MethodPost, TusUploadsBasePath+"/", nil)
	req2.Header.Set("Origin", "https://evil.example")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if ao := rec2.Header().Get("Access-Control-Allow-Origin"); ao != "" {
		t.Fatalf("tus face reflected Access-Control-Allow-Origin=%q", ao)
	}
}
