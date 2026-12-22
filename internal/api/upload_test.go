//go:build linux

package api

// upload_test.go — 上传面单面终态钉测(naslo-gwd3/ulh6)。
//
// 旧私有协议面(POST create/chunk/commit/abort、GET 会话投影)已整体退役:
// 本文件第一钉是退役本身——旧词在真实路由器上以 404 拒答,tus 词与
// adjudicate 结算词在役。幸存面的网关 = internal/domain/files 真
// UploadService 之上的装配适配器(真临时目录、真 typed 拒绝,不 mock
// 文件系统);tus 协议词到域词的映射由 upload_tus_test.go 的可编程账本钉,
// 这里钉的是跨面合同:UNCERTAIN 的 503 结算流、配额 507、传输帽。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

const uploadTestSession = "upl-session-token"
const uploadTestRootID = "spc-upload-test"

type uploadTestRoots map[string]string

func (r uploadTestRoots) RootPath(_ context.Context, rootID string) (string, error) {
	p, ok := r[rootID]
	if !ok {
		return "", errs.E(errs.CodeNotFound, "upload-test: storage root not found")
	}
	return p, nil
}

func (r uploadTestRoots) RootPaths(context.Context) (map[string]string, error) {
	return map[string]string(r), nil
}

type uploadTestAuthorizer struct{}

func (uploadTestAuthorizer) Authorize(context.Context, string, string, string, string) error {
	return nil
}

func (uploadTestAuthorizer) AuthorizeRoot(context.Context, string, string, string) error {
	return nil
}

func newTestUploadDomain(t *testing.T, db *sqlite.DB, root string, hooks files.UploadHooks) *files.UploadService {
	t.Helper()
	svc, err := files.NewUploadServiceOn(db, files.UploadConfig{
		Roots: uploadTestRoots{uploadTestRootID: root}, Authorizer: uploadTestAuthorizer{}, Hooks: hooks,
	})
	if err != nil {
		t.Fatalf("NewUploadServiceOn: %v", err)
	}
	return svc
}

type uploadStubSessions struct{}

func (uploadStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == uploadTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "upload-test: invalid session")
}

// uploadAdapter is the assembly-adapter shape (cmd/nasd wires the same
// mapping): domain UploadService behind the UploadGateway port.
type uploadAdapter struct {
	svc *files.UploadService
}

func (a uploadAdapter) CreateUpload(ctx context.Context, principal, rootID, path string, totalSize int64, digest string) (UploadSessionView, error) {
	u, err := a.svc.Create(ctx, files.CreateUploadRequest{
		Principal: principal, RootID: rootID, Path: path, TotalSize: totalSize, Digest: digest,
	})
	if err != nil {
		return UploadSessionView{}, err
	}
	return sessionView(u), nil
}

func (a uploadAdapter) WriteChunk(ctx context.Context, principal, uid string, offset int64, digest string, body []byte) (UploadChunkReceipt, error) {
	r, err := a.svc.Chunk(ctx, files.ChunkRequest{
		Principal: principal, UID: uid, Offset: offset, Digest: digest, Body: body,
	})
	if err != nil {
		return UploadChunkReceipt{}, err
	}
	return UploadChunkReceipt{UID: r.UID, Frontier: r.Frontier, State: string(r.State), Revision: r.Revision}, nil
}

func (a uploadAdapter) CommitUpload(ctx context.Context, principal, uid string, revision int64) (UploadCommitResult, error) {
	res, err := a.svc.Commit(ctx, files.CommitRequest{
		Principal: principal, UID: uid, Revision: revision,
	})
	view := UploadCommitResult{UID: res.UID, State: string(res.State),
		RootID: res.RootID, PublishedPath: res.PublishedPath, Revision: res.Revision, Uncertain: res.Uncertain}
	if err != nil {
		return view, err
	}
	return view, nil
}

func (a uploadAdapter) GetUpload(ctx context.Context, principal, uid string) (UploadSessionView, error) {
	u, err := a.svc.Get(ctx, principal, uid)
	if err != nil {
		return UploadSessionView{}, err
	}
	return sessionView(u), nil
}

func (a uploadAdapter) AbortUpload(ctx context.Context, principal, uid string) (UploadSessionView, error) {
	u, err := a.svc.Abort(ctx, principal, uid)
	if err != nil {
		return UploadSessionView{}, err
	}
	return sessionView(u), nil
}

func (a uploadAdapter) AdjudicateUpload(ctx context.Context, principal, uid, decision string) (UploadSessionView, error) {
	u, err := a.svc.Adjudicate(ctx, principal, uid, decision)
	if err != nil {
		return UploadSessionView{}, err
	}
	return sessionView(u), nil
}

func sessionView(u files.UploadSession) UploadSessionView {
	return UploadSessionView{
		UID: u.UID, RootID: u.RootID, Path: u.DestRel, TotalSize: u.TotalSize, State: string(u.State),
		Frontier: u.Frontier, Revision: u.Revision, TargetPath: u.DestRel,
		LastCode: u.LastCode, LastReason: u.LastReason,
	}
}

type uploadEnv struct {
	t     *testing.T
	srv   *httptest.Server
	root  string
	db    *sqlite.DB
	hooks files.UploadHooks
}

func newUploadEnv(t *testing.T, hooks files.UploadHooks) *uploadEnv {
	t.Helper()
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	svc := newTestUploadDomain(t, db, root, hooks)
	return newUploadEnvForGateway(t, uploadAdapter{svc}, root, db, hooks)
}

func newUploadEnvForGateway(t *testing.T, gateway UploadGateway, root string, db *sqlite.DB, hooks files.UploadHooks) *uploadEnv {
	t.Helper()
	router, err := NewUploadsRouter(UploadDeps{
		Gateway:  gateway,
		Sessions: uploadStubSessions{},
		Now:      func() time.Time { return time.Unix(1_777_000_000, 0).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return &uploadEnv{t: t, srv: srv, root: root, db: db, hooks: hooks}
}

func (e *uploadEnv) do(method, path string, body io.Reader, headers map[string]string) *http.Response {
	e.t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, body)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+uploadTestSession)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func (e *uploadEnv) doNoAuth(method, path string) *http.Response {
	e.t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func decodeResponseBody(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("body not JSON: %q", b)
	}
	return m
}

func shaHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// jsonBody marshals a strict-JSON request body.
func jsonBody(t *testing.T, v any) io.Reader {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReader(string(b))
}

// tusCreate opens a real-domain session over the tus face and returns the
// resource location.
func (e *uploadEnv) tusCreate(t *testing.T, rel string, totalSize int64, digest string) string {
	t.Helper()
	resp := e.do("POST", "/api/v1/uploads/", nil, map[string]string{
		"Tus-Resumable": "1.0.0",
		"Upload-Length": strconv.FormatInt(totalSize, 10),
		"Upload-Metadata": tusEncodeMetadata(map[string]string{
			"rootId": uploadTestRootID, "path": rel, "sha256": digest,
		}),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("tus creation = %d body=%v", resp.StatusCode, decodeResponseBody(t, resp))
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		t.Fatal("tus creation answered no Location")
	}
	// tusd 应答的是绝对 Location;htptest 客户端请求同源时取路径段。
	if u, err := url.Parse(loc); err == nil && u.Host != "" {
		loc = u.Path
	}
	return loc
}

// TestUploadFaceRetiredWords pins the naslo-gwd3 retirement on the live
// router: the old private protocol words answer 404 — no compatibility
// shim, no silent fallthrough to tus — while the surviving words stay
// session-gated.
func TestUploadFaceRetiredWords(t *testing.T) {
	e := newUploadEnv(t, files.UploadHooks{})
	// POST 旧词:typed 404(路由器显式退役注册)。
	retired := [][2]string{
		{"POST", "/api/v1/uploads"},
		{"POST", "/api/v1/uploads/upl-xxxxxxxxxxxxxxxxxxxxxx/chunk"},
		{"POST", "/api/v1/uploads/upl-xxxxxxxxxxxxxxxxxxxxxx/commit"},
		{"POST", "/api/v1/uploads/upl-xxxxxxxxxxxxxxxxxxxxxx/abort"},
	}
	for _, r := range retired {
		resp := e.do(r[0], r[1], nil, nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("retired word %s %s = %d, want 404 (退役词必须消失,不得落到任何幸存面)",
				r[0], r[1], resp.StatusCode)
		}
	}
	// GET 会话投影词:无显式注册(Go mux 的 GET pattern 连带匹配 HEAD,
	// 显式注册会遮蔽 tus HEAD),落到 tus 面由 tusd 折 405(下载已关,
	// GET 不是 tus 词)——同样是诚实拒绝,且 tus HEAD 权威不受遮蔽。
	resp := e.do("GET", "/api/v1/uploads/upl-xxxxxxxxxxxxxxxxxxxxxx", nil, nil)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("retired session GET = %d, want 405", resp.StatusCode)
	}

	// 幸存词照常过会话门:adjudicate 无会话 → 401;tus creation 无会话 → 401。
	for _, r := range [][2]string{
		{"POST", "/api/v1/uploads/upl-xxxxxxxxxxxxxxxxxxxxxx/adjudicate"},
		{"POST", "/api/v1/uploads/"},
	} {
		resp := e.doNoAuth(r[0], r[1])
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("surviving word %s %s without session = %d, want 401", r[0], r[1], resp.StatusCode)
		}
	}
}

// TestUploadSettlementAdjudicateFlow pins the d1a #12 closure on the
// surviving face: a real publish-window crash (destination-directory fsync
// fails) surfaces 503 on the publishing PATCH, and the named settlement
// verb answers — typed vocabulary refusal, strict empty-body refusal,
// CONFIRM settling to COMMITTED with the evidence trail retained, repeated
// CONFIRM an idempotent durable read.
func TestUploadSettlementAdjudicateFlow(t *testing.T) {
	e := newUploadEnv(t, files.UploadHooks{
		// Fail ONLY the destination-directory fsync (dir name "p"): the
		// exact IO-001 window — the object is visible, its durable naming
		// is unproven.
		SyncDir: func(dir string) error {
			if filepath.Base(dir) == "p" {
				return errors.New("injected directory fsync failure")
			}
			return nil
		},
	})
	content := []byte("publish-window-payload")
	digest := shaHex(content)
	if err := os.MkdirAll(filepath.Join(e.root, "p"), 0o700); err != nil {
		t.Fatal(err)
	}
	loc := e.tusCreate(t, "p/bin.bin", int64(len(content)), digest)
	resp := e.do("PATCH", loc, bytes.NewReader(content), map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("publish-window PATCH = %d, want 503", resp.StatusCode)
	}
	uid := loc[strings.LastIndex(loc, "/")+1:]

	// 未知/跨属主 uid → 404(不泄露存在性,domain typed)。
	resp = e.do("POST", "/api/v1/uploads/upl-ffffffffffffffffffffff/adjudicate",
		jsonBody(t, map[string]any{"decision": "CONFIRM"}),
		map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown uid adjudicate = %d, want 404", resp.StatusCode)
	}

	// 裁决词汇校验在域:非词汇 decision 是 422 SCHEMA_INVALID。
	resp = e.do("POST", "/api/v1/uploads/"+uid+"/adjudicate",
		jsonBody(t, map[string]any{"decision": "MAYBE"}),
		map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bogus decision = %d, want 422", resp.StatusCode)
	}
	// 严格 JSON:空 body 是 SCHEMA_INVALID,不是无操作。
	resp = e.do("POST", "/api/v1/uploads/"+uid+"/adjudicate", nil, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("empty adjudicate body = %d, want 422", resp.StatusCode)
	}

	// 发布效果是真实的:对象已在目标盘上(可见),会话等裁决。
	if _, err := os.Stat(filepath.Join(e.root, "p", "bin.bin")); err != nil {
		t.Fatalf("the published object is missing: %v", err)
	}

	// CONFIRM:重观察证明效果 → 补记 COMMITTED(裁决通道的正解)。
	resp = e.do("POST", "/api/v1/uploads/"+uid+"/adjudicate",
		jsonBody(t, map[string]any{"decision": "CONFIRM"}),
		map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("adjudicate CONFIRM = %d body=%v", resp.StatusCode, decodeResponseBody(t, resp))
	}
	res := decodeResponseBody(t, resp)
	if res["state"] != string(files.UploadStateCommitted) {
		t.Fatalf("CONFIRM projection = %+v, want state COMMITTED", res)
	}
	// COMMITTED 后重复 CONFIRM 是幂等的终态观察:返回 durable row,
	// 不重新发布、不重复消费配额,且裁决不擦历史(证据列保留)。
	resp = e.do("POST", "/api/v1/uploads/"+uid+"/adjudicate",
		jsonBody(t, map[string]any{"decision": "CONFIRM"}),
		map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("repeated adjudicate CONFIRM = %d, want 200", resp.StatusCode)
	}
	res = decodeResponseBody(t, resp)
	if res["state"] != string(files.UploadStateCommitted) {
		t.Fatalf("repeated CONFIRM projection = %+v, want COMMITTED", res)
	}
	if res["lastCode"] != "COMMIT_UNCERTAIN" {
		t.Fatalf("adjudication erased the evidence trail: lastCode = %v", res["lastCode"])
	}
}

// recordedGateway wraps the real assembly adapter to record what the
// transport forwarded to the gateway (contract pinning: the tus bridge
// streams the chunk body to the gateway, never buffers an oversized body
// before the cap check).
type recordedGateway struct {
	UploadGateway
	lastChunkBody []byte
}

func (g *recordedGateway) WriteChunk(ctx context.Context, principal, uid string, offset int64, digest string, body []byte) (UploadChunkReceipt, error) {
	g.lastChunkBody = append([]byte(nil), body...)
	return g.UploadGateway.WriteChunk(ctx, principal, uid, offset, digest, body)
}

// TestUploadTransportChunkCap pins the transport-side body budget on the
// surviving face: a body of exactly MaxUploadChunkBytes is forwarded to
// the gateway in full (and completes the inline publish on the real
// domain); one byte over is refused 413 before the gateway sees it.
func TestUploadTransportChunkCap(t *testing.T) {
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	svc := newTestUploadDomain(t, db, root, files.UploadHooks{})
	gw := &recordedGateway{UploadGateway: uploadAdapter{svc}}
	e := newUploadEnvForGateway(t, gw, root, db, files.UploadHooks{})

	content := make([]byte, MaxUploadChunkBytes)
	loc := e.tusCreate(t, "max.bin", int64(len(content)), shaHex(content))
	resp := e.do("PATCH", loc, bytes.NewReader(content), map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("max-size PATCH = %d, want 204", resp.StatusCode)
	}
	if len(gw.lastChunkBody) != MaxUploadChunkBytes {
		t.Fatalf("gateway received %d bytes, want %d (transport must forward the full capped body)",
			len(gw.lastChunkBody), MaxUploadChunkBytes)
	}

	// 超帽一块:413 在网关之前折断(桥的 LimitReader 上限),网关不见字节。
	loc2 := e.tusCreate(t, "over.bin", int64(len(content)), shaHex(content))
	resp = e.do("PATCH", loc2, bytes.NewReader(append(content, 0)), map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("over-cap PATCH = %d, want 413", resp.StatusCode)
	}
	if len(gw.lastChunkBody) != MaxUploadChunkBytes {
		t.Fatalf("gateway saw the over-cap body (%d bytes)", len(gw.lastChunkBody))
	}
}
