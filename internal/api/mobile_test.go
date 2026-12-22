package api

// mobile_test.go — Mobile API 面审计钉测(naslo-0t4.2):
//
//  1. TestMobileCoverageAudit 把 mobile.go 的覆盖审计表逐行兑现:缺口行
//     必须无端点且有处置;被引端点行经 CSRFMiddleware + 合并路由对 stub
//     服务打真实 HTTP,钉"端点真实存在且按单一 API 面应答"(mux 的
//     text/plain 404/405、装配缺失都在这里红)。
//  2. TestWebOnlyRefusalEnvelope 钉 Web-only 危险操作的规范拒绝信封:
//     501 NOT_IMPLEMENTED、Terminal(确定性失败不重试)、details 的
//     webOnly/operation/reason 结构化词汇逐字。
//  3. TestWebOnlyRefusalIsClientBlind 钉机制裁决的结构面:同一 (op,
//     reason) 产出逐字节相同的信封——拒绝逻辑没有任何客户端输入入口
//     (§11.2 "不把客户端自报来自 Web 当安全依据")。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/events"
)

const (
	mobileTestSession = "mobile-audit-session"
	mobileProbeCSRF   = "mobile-audit-csrf"
	mobileProbeUID    = "upl-mobileprobe0000001"
)

// mobileSessions 只认 mobileTestSession。
type mobileSessions struct{}

func (mobileSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == mobileTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "mobile-test: invalid session")
}

// mobileRevoker 是登出面的最小 stub:撤销总是成功(204 语义)。
type mobileRevoker struct{}

func (mobileRevoker) RevokeSession(rawToken string) (bool, error) { return true, nil }

// mobileFileGateway 是 Files 读面的最小 stub:main 根下 docs/a.txt(3 字节)。
type mobileFileGateway struct{}

func (mobileFileGateway) StatObject(_ context.Context, _, _ string) (ObjectInfo, ObjectIdentity, error) {
	return ObjectInfo{Name: "a.txt", IsDir: false, Size: 3, ModTime: "2026-10-05T08:00:00Z"},
		ObjectIdentity{Dev: 1, Ino: 2}, nil
}

func (mobileFileGateway) OpenObject(_ context.Context, _, _ string) (ObjectHandle, error) {
	return mobileFileHandle{}, nil
}

func (mobileFileGateway) ListDir(_ context.Context, _, _, _ string, _ int) (
	[]DirEntry, string, bool, ObjectIdentity, error) {
	return []DirEntry{{Name: "a.txt", IsDir: false, Size: 3, ModTime: "2026-10-05T08:00:00Z", Dev: 1, Ino: 2}},
		"", true, ObjectIdentity{Dev: 1, Ino: 3}, nil
}

// mobileFileHandle 是打开对象的 stub:内容恒 "abc",身份恒 (1,2)。
type mobileFileHandle struct{}

func (mobileFileHandle) ReadAt(p []byte, _ int64) (int, error) {
	n := copy(p, "abc")
	return n, io.EOF
}
func (mobileFileHandle) Identity() ObjectIdentity { return ObjectIdentity{Dev: 1, Ino: 2} }
func (mobileFileHandle) Observe() (ObjectVersion, error) {
	return ObjectVersion{Dev: 1, Ino: 2, Size: 3}, nil
}
func (mobileFileHandle) Size() (int64, error) { return 3, nil }
func (mobileFileHandle) Close() error         { return nil }

// mobileUploadGateway 是传输面的最小 stub:任意会话皆有效。
type mobileUploadGateway struct {
	sessions map[string]UploadSessionView
}

func (g *mobileUploadGateway) CreateUpload(_ context.Context, _, rootID, path string, totalSize int64, _ string) (UploadSessionView, error) {
	view := UploadSessionView{UID: mobileProbeUID, RootID: rootID, Path: path, TotalSize: totalSize,
		State: "ACTIVE", Frontier: 0, Revision: 1}
	g.sessions[view.UID] = view
	return view, nil
}

func (g *mobileUploadGateway) WriteChunk(_ context.Context, _, uid string, offset int64, _ string, body []byte) (UploadChunkReceipt, error) {
	view := g.sessions[uid]
	view.Frontier = offset + int64(len(body))
	view.State = "ACTIVE"
	g.sessions[uid] = view
	return UploadChunkReceipt{UID: uid, Frontier: view.Frontier,
		State: view.State, Revision: view.Revision}, nil
}

func (g *mobileUploadGateway) CommitUpload(_ context.Context, _, uid string, _ int64) (UploadCommitResult, error) {
	view := g.sessions[uid]
	view.State = "COMMITTED"
	view.Revision++
	g.sessions[uid] = view
	return UploadCommitResult{UID: uid, State: view.State,
		PublishedPath: "photos/IMG_0001.jpg", Revision: view.Revision}, nil
}

func (g *mobileUploadGateway) GetUpload(_ context.Context, _, uid string) (UploadSessionView, error) {
	return g.sessions[uid], nil
}

func (g *mobileUploadGateway) AbortUpload(_ context.Context, _, uid string) (UploadSessionView, error) {
	view := g.sessions[uid]
	view.State = "ABORTED"
	view.Revision++
	g.sessions[uid] = view
	return view, nil
}

func (g *mobileUploadGateway) AdjudicateUpload(_ context.Context, _, uid, _ string) (UploadSessionView, error) {
	view := g.sessions[uid]
	view.State = "COMMITTED"
	view.Revision++
	g.sessions[uid] = view
	return view, nil
}

// mobileStatusReader 恒给新鲜快照(状态行的 200 探测;三态细节在
// status_test.go 钉)。
type mobileStatusReader struct{}

func (mobileStatusReader) ReadStatus(context.Context) (StatusView, bool, error) {
	return StatusView{CollectedAt: "2026-10-05T08:00:00Z", Temps: []TempView{}}, true, nil
}

// newMobileAuditServer builds the single-API mux: every service the audit
// table references, merged under one ServeMux and wrapped in the real
// CSRFMiddleware (assembly posture: the gate wraps /api/v1 once).
func newMobileAuditServer(t *testing.T) *httptest.Server {
	t.Helper()

	keyFile := filepath.Join(t.TempDir(), "token.key")
	if err := os.WriteFile(keyFile, []byte(strings.Repeat("k", 48)), 0o600); err != nil {
		t.Fatal(err)
	}
	filesSvc, err := NewFilesService(FilesDeps{
		Gateway:        mobileFileGateway{},
		Sessions:       mobileSessions{},
		RootsSource:    filesStubRootsSource{},
		TokenKeyFile:   keyFile,
		Preview:        newFilesStubPreview(),
		ReadAuthorizer: &filesStubReadAuth{},
	})
	if err != nil {
		t.Fatal(err)
	}
	uploadGateway := &mobileUploadGateway{sessions: map[string]UploadSessionView{
		mobileProbeUID + "-abort":     {UID: mobileProbeUID + "-abort", TotalSize: 3, State: "ACTIVE", Frontier: 1, Revision: 1},
		mobileProbeUID + "-uncertain": {UID: mobileProbeUID + "-uncertain", TotalSize: 3, State: "COMMIT_UNCERTAIN", Frontier: 3, Revision: 2},
	}}
	uploadsRouter, err := NewUploadsRouter(UploadDeps{Gateway: uploadGateway, Sessions: mobileSessions{}})
	if err != nil {
		t.Fatal(err)
	}
	eventsSvc, err := NewEventsService(EventsDeps{Bus: events.NewBus(events.BusOptions{}), Sessions: mobileSessions{}, TokenHash: sha256Hex,
		SessionProbe: eventsAliveSessionProbe, StorageCoverage: eventsAdmitAllCoverage})
	if err != nil {
		t.Fatal(err)
	}
	// naslo-jaq:History 必填(构造期 fail-closed)——探测装配给空环
	// stub(审计只探端点存在与 401 门,不探历史内容)。
	statusSvc, err := NewStatusService(StatusDeps{
		Reader:   mobileStatusReader{},
		History:  &statusStubHistory{},
		Sessions: mobileSessions{},
	})
	if err != nil {
		t.Fatal(err)
	}
	logoutSvc, err := NewLogoutService(LogoutDeps{Sessions: mobileRevoker{}})
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("/api/v1/files/", filesSvc.Handler())
	mux.Handle("/api/v1/uploads", uploadsRouter)
	mux.Handle("/api/v1/uploads/", uploadsRouter)
	mux.Handle("/api/v1/events", eventsSvc.Handler())
	mux.Handle("/api/v1/status", statusSvc.Handler())
	mux.Handle(LogoutPath, logoutSvc.Handler())

	srv := httptest.NewServer(CSRFMiddleware(mux))
	t.Cleanup(srv.Close)
	return srv
}

// mobileProbe issues one authenticated probe against the audit server.
// Session + CSRF double-submit always ride along (the transport discipline
// every mobile client owes on unsafe methods); extra headers carry the
// endpoint-specific expectations (offset/digest/If-Match).
func mobileProbe(t *testing.T, srv *httptest.Server, method, path, body string, hdr map[string]string) *http.Response {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie",
		SessionCookieName+"="+mobileTestSession+"; "+CSRFCookieName+"="+mobileProbeCSRF)
	if !(method == http.MethodGet || method == http.MethodHead) {
		req.Header.Set(CSRFHeaderName, mobileProbeCSRF)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

var mobileProbes = map[string]func(*testing.T, *httptest.Server){
	"auth.logout": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodPost, LogoutPath, "", nil)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("logout = %d, want 204", resp.StatusCode)
		}
		// 携带 Max-Age=0 删除属性的 cookie 被 net/http 解析为 MaxAge==-1
		// (naslo-9ytb)。
		var expired bool
		for _, c := range resp.Cookies() {
			if c.Name == SessionCookieName && c.MaxAge == -1 {
				expired = true
			}
		}
		if !expired {
			t.Fatalf("logout did not expire the session cookie")
		}
	},
	"files.list": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodPost, "/api/v1/files/list",
			`{"rootId":"main","path":""}`, nil)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("files/list = %d, want 200", resp.StatusCode)
		}
	},
	"files.stat": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodPost, "/api/v1/files/stat",
			`{"rootId":"main","path":"docs/a.txt"}`, nil)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("files/stat = %d, want 200", resp.StatusCode)
		}
	},
	"files.read": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodPost, "/api/v1/files/read",
			`{"rootId":"main","path":"docs/a.txt"}`, nil)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("files/read = %d, want 200", resp.StatusCode)
		}
		// 断点续传能力头是下载用例的承重词汇(QNA A12),顺手钉住。
		if resp.Header.Get("Accept-Ranges") != "bytes" {
			t.Fatalf("Accept-Ranges = %q, want bytes", resp.Header.Get("Accept-Ranges"))
		}
		got, _ := io.ReadAll(resp.Body)
		if string(got) != "abc" {
			t.Fatalf("read body = %q, want abc", got)
		}
	},
	"upload.create": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
			"Tus-Resumable": "1.0.0", "Upload-Length": "6",
			"Upload-Metadata": tusEncodeMetadata(map[string]string{
				"rootId": "spc-mobile", "path": "photos/IMG_0001.jpg", "sha256": strings.Repeat("a", 64),
			}),
		})
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("uploads create = %d, want 201", resp.StatusCode)
		}
	},
	"upload.chunk": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodPatch,
			"/api/v1/uploads/"+mobileProbeUID, "abc", map[string]string{
				"Tus-Resumable": "1.0.0", "Upload-Offset": "0",
				"Content-Type": "application/offset+octet-stream",
			})
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("uploads chunk = %d, want 204", resp.StatusCode)
		}
	},
	"upload.commit": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodPatch,
			"/api/v1/uploads/"+mobileProbeUID, "def", map[string]string{
				"Tus-Resumable": "1.0.0", "Upload-Offset": "3",
				"Content-Type": "application/offset+octet-stream",
			})
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("uploads publish = %d, want 204", resp.StatusCode)
		}
	},
	"upload.get": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodHead,
			"/api/v1/uploads/"+mobileProbeUID, "", map[string]string{"Tus-Resumable": "1.0.0"})
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("uploads HEAD = %d, want 200", resp.StatusCode)
		}
		if resp.Header.Get("Upload-Offset") != "6" || resp.Header.Get("Upload-Length") != "6" {
			t.Fatalf("uploads HEAD offset/length = %q/%q, want 6/6", resp.Header.Get("Upload-Offset"), resp.Header.Get("Upload-Length"))
		}
	},
	"upload.terminate": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodDelete,
			"/api/v1/uploads/"+mobileProbeUID+"-abort", "", map[string]string{"Tus-Resumable": "1.0.0"})
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("uploads termination = %d, want 204", resp.StatusCode)
		}
	},
	"upload.adjudicate": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodPost,
			"/api/v1/uploads/"+mobileProbeUID+"-uncertain/adjudicate", `{"decision":"CONFIRM"}`, nil)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("uploads adjudicate = %d, want 200", resp.StatusCode)
		}
	},
	"events.sse": func(t *testing.T, srv *httptest.Server) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", SessionCookieName+"="+mobileTestSession)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("events = %d, want 200", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
			t.Fatalf("content-type = %q, want text/event-stream", ct)
		}
	},
	"status.read": func(t *testing.T, srv *httptest.Server) {
		resp := mobileProbe(t, srv, http.MethodGet, "/api/v1/status", "", nil)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
	},
}

// TestMobileCoverageAudit 兑现 mobileCoverage:每个被引端点真实存在
// (真实 HTTP,经 CSRFMiddleware),每个缺口行如实无端点且有处置。
func TestMobileCoverageAudit(t *testing.T) {
	srv := newMobileAuditServer(t)

	seen := map[string]bool{}
	probed := 0
	gapped := 0
	for _, row := range mobileCoverage {
		if seen[row.Face+"\x00"+row.UseCase] {
			t.Errorf("duplicate audit row: %s/%s", row.Face, row.UseCase)
		}
		seen[row.Face+"\x00"+row.UseCase] = true

		if row.Path == "" {
			// 缺口行:无端点可探测,但处置必须落字(缺口的诚实记录是
			// 这张表的存在意义——空处置=把缺口装作覆盖)。
			gapped++
			if row.Method != "" || row.ID != "" {
				t.Errorf("gap row %s/%s must carry no endpoint", row.Face, row.UseCase)
			}
			if strings.TrimSpace(row.Coverage) == "" {
				t.Errorf("gap row %s/%s has no disposition", row.Face, row.UseCase)
			}
			continue
		}
		probed++
		if row.ID == "" {
			t.Errorf("probed row %s/%s missing probe ID", row.Face, row.UseCase)
			continue
		}
		if !strings.HasPrefix(row.Path, "/api/v1/") {
			t.Errorf("row %s escapes the single /api/v1 namespace: %s", row.ID, row.Path)
		}
		probe := mobileProbes[row.ID]
		if probe == nil {
			t.Errorf("row %s has no registered probe", row.ID)
			continue
		}
		t.Run(row.ID, func(t *testing.T) { probe(t, srv) })
	}
	if probed == 0 || gapped == 0 {
		t.Fatalf("audit table degenerate: %d probed, %d gap rows", probed, gapped)
	}
}
