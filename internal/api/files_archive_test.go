package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"naslo/internal/appstream"
	"naslo/internal/errs"
)

type filesArchiveGatewayStub struct {
	submission FilesArchiveSubmission
	snapshot   FilesArchiveSnapshot
	request    FilesArchiveSubmitRequest
	submits    int

	settled     FilesArchiveSubmission
	settleErr   error
	settleCalls int
	settlePrin  string
	settleUID   string
}

func (g *filesArchiveGatewayStub) SubmitArchive(_ context.Context, req FilesArchiveSubmitRequest) (FilesArchiveSubmission, error) {
	g.request = req
	g.submits++
	return g.submission, nil
}

func (g *filesArchiveGatewayStub) OpenArchive(context.Context, string, string) (FilesArchiveSnapshot, error) {
	return g.snapshot, nil
}

func (g *filesArchiveGatewayStub) SettleArchive(_ context.Context, principal, uid string) (FilesArchiveSubmission, error) {
	g.settleCalls++
	g.settlePrin, g.settleUID = principal, uid
	if g.settleErr != nil {
		return FilesArchiveSubmission{}, g.settleErr
	}
	return g.settled, nil
}

func newFilesArchiveTestService(t *testing.T, gateway *filesArchiveGatewayStub, streams *appstream.Registry) *filesEnv {
	t.Helper()
	e := newFilesEnv(t)
	key := writeKeyFile(t, 0o600)
	if streams == nil {
		streams = appstream.NewRegistry()
	}
	deps := FilesDeps{Gateway: e.gateway, Sessions: filesStubSessions{},
		RootsSource:  filesStubRootsSource{entries: []FilesRootEntry{{ID: "sp1", Name: "Storage 1"}}},
		TokenKeyFile: key, Now: e.clock.Now, Preview: e.preview, ReadAuthorizer: e.auth,
		ArchiveGateway: gateway, Streams: streams}
	if streams != nil {
		deps.TokenHash = func(raw string) string { return "hash:" + raw }
	}
	svc, err := NewFilesService(deps)
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	e.svc, e.handler = svc, svc.Handler()
	return e
}

func TestFilesArchiveCreateBindsSelectionTokenAndIdempotency(t *testing.T) {
	gw := &filesArchiveGatewayStub{submission: FilesArchiveSubmission{UID: "arc-result1234567890123456", OperationID: "op-1", State: "queued"}}
	e := newFilesArchiveTestService(t, gw, nil)
	e.write(t, "docs/a.txt", "alpha")
	info, id, err := e.gateway.StatObject(context.Background(), "sp1", "docs/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	token, err := e.svc.mintObjectToken("sp1", "docs/a.txt",
		ObjectVersion{Dev: id.Dev, Ino: id.Ino, MtimeNs: info.MtimeNs, Size: info.Size}, info.IsDir)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"rootId": "sp1", "items": []any{map[string]any{"path": "docs/a.txt", "objectToken": token}}, "format": "zip", "output": map[string]any{"mode": "download"}})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/archive-create", bytes.NewReader(body))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	req.Header.Set("Idempotency-Key", "archive-key-1")
	res := httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusAccepted {
		t.Fatalf("archive create status=%d body=%s", res.Code, res.Body.String())
	}
	if gw.submits != 1 || gw.request.Principal != "u-admin" || gw.request.RootID != "sp1" || len(gw.request.Items) != 1 || gw.request.Items[0].Path != "docs/a.txt" || gw.request.Items[0].Dev != id.Dev || gw.request.IdempotencyKey != "archive-key-1" {
		t.Fatalf("gateway request = %+v, submits=%d", gw.request, gw.submits)
	}
	var got FilesArchiveSubmission
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.UID != gw.submission.UID || got.OperationID != "op-1" {
		t.Fatalf("response = %+v", got)
	}
}

func TestFilesArchiveHeadProgressAndImmutableRangeDownload(t *testing.T) {
	data := []byte("immutable archive bytes")
	gw := &filesArchiveGatewayStub{}
	e := newFilesArchiveTestService(t, gw, nil)
	gw.snapshot = FilesArchiveSnapshot{UID: "arc-result1234567890123456", OperationID: "op-2", State: "running", ProgressDone: 2, ProgressTotal: 5, Format: "zip"}
	req := httptest.NewRequest(http.MethodHead, "/api/v1/files/archives/arc-result1234567890123456", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	res := httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusAccepted || res.Body.Len() != 0 || res.Header().Get("X-Archive-State") != "running" || res.Header().Get("X-Operation-Progress-Done") != "2" {
		t.Fatalf("progress HEAD = %d headers=%v body=%q", res.Code, res.Header(), res.Body.String())
	}

	gw.snapshot = FilesArchiveSnapshot{UID: "arc-result1234567890123456", OperationID: "op-2", State: "succeeded", Size: int64(len(data)), ETag: `"sha256-value"`, Format: "zip", Reader: bytes.NewReader(data), Close: func() error { return nil }}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/files/archives/arc-result1234567890123456", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	req.Header.Set("Range", "bytes=2-6")
	res = httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusPartialContent || res.Body.String() != string(data[2:7]) || res.Header().Get("Content-Range") != "bytes 2-6/23" || res.Header().Get("ETag") != `"sha256-value"` || res.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("range GET = %d headers=%v body=%q", res.Code, res.Header(), res.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/files/archives/arc-result1234567890123456", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	req.Header.Set("If-Match", `"wrong"`)
	res = httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusPreconditionFailed {
		t.Fatalf("If-Match mismatch = %d, want 412", res.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/files/archives/arc-result1234567890123456", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	req.Header.Set("Range", "bytes=99-")
	res = httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusRequestedRangeNotSatisfiable || res.Header().Get("Content-Range") != "bytes */23" {
		t.Fatalf("invalid range = %d headers=%v", res.Code, res.Header())
	}
}

func TestFilesArchiveRangeSegmentsReproduceStrongETag(t *testing.T) {
	data := []byte("an immutable archive split into independently requested ranges")
	digest := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(digest[:]) + `"`
	gw := &filesArchiveGatewayStub{snapshot: FilesArchiveSnapshot{UID: "arc-range1234567890123456", OperationID: "op-range", State: "succeeded",
		Size: int64(len(data)), ETag: etag, Format: "zip", Reader: bytes.NewReader(data), Close: func() error { return nil }}}
	e := newFilesArchiveTestService(t, gw, nil)
	var joined []byte
	for _, spec := range []struct{ start, end int }{{0, 10}, {11, len(data) - 1}} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/files/archives/arc-range1234567890123456", nil)
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
		req.Header.Set("Range", "bytes="+strconv.Itoa(spec.start)+"-"+strconv.Itoa(spec.end))
		req.Header.Set("If-Match", etag)
		res := httptest.NewRecorder()
		e.handler.ServeHTTP(res, req)
		if res.Code != http.StatusPartialContent || res.Header().Get("ETag") != etag {
			t.Fatalf("range %d-%d response=%d etag=%q", spec.start, spec.end, res.Code, res.Header().Get("ETag"))
		}
		joined = append(joined, res.Body.Bytes()...)
	}
	joinedHash := sha256.Sum256(joined)
	if !bytes.Equal(joined, data) || hex.EncodeToString(joinedHash[:]) != hex.EncodeToString(digest[:]) {
		t.Fatalf("concatenated ranges do not reproduce the archive ETag: %q", joined)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/files/archives/arc-range1234567890123456", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	req.Header.Set("Range", "bytes=0-1")
	req.Header.Set("If-Range", `"older-etag"`)
	res := httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !bytes.Equal(res.Body.Bytes(), data) {
		t.Fatalf("stale If-Range response=%d body=%q", res.Code, res.Body.Bytes())
	}
}

func TestFilesArchiveStreamIsRegisteredForSessionRevocation(t *testing.T) {
	data := bytes.Repeat([]byte("a"), streamBufferSize+32)
	streams := appstream.NewRegistry()
	gw := &filesArchiveGatewayStub{snapshot: FilesArchiveSnapshot{UID: "arc-result1234567890123456", OperationID: "op-3", State: "succeeded", Size: int64(len(data)), ETag: `"digest"`, Format: "zip", Reader: bytes.NewReader(data), Close: func() error { return nil }}}
	e := newFilesArchiveTestService(t, gw, streams)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/files/archives/arc-result1234567890123456", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	writer := &archiveBlockingWriter{header: make(http.Header), started: make(chan struct{}), release: make(chan struct{})}
	done := make(chan struct{})
	go func() { e.handler.ServeHTTP(writer, req); close(done) }()
	select {
	case <-writer.started:
	case <-time.After(2 * time.Second):
		t.Fatal("archive stream did not start")
	}
	if n := streams.CancelSession("hash:" + filesTestSession); n != 1 {
		t.Fatalf("active stream registrations=%d, want 1", n)
	}
	close(writer.release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("revoked archive stream did not stop")
	}
	if got := writer.bodyLen(); got != streamBufferSize {
		t.Fatalf("bytes written after revocation=%d, want exactly the already-blocked buffer %d", got, streamBufferSize)
	}
	if n := streams.CancelSession("hash:" + filesTestSession); n != 0 {
		t.Fatalf("completed stream registrations=%d, want 0", n)
	}
	if writer.status != http.StatusOK {
		t.Fatalf("stream status=%d", writer.status)
	}
}

type archiveBlockingWriter struct {
	header  http.Header
	started chan struct{}
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	status  int
	body    []byte
}

func (w *archiveBlockingWriter) Header() http.Header    { return w.header }
func (w *archiveBlockingWriter) WriteHeader(status int) { w.status = status }
func (w *archiveBlockingWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started); <-w.release })
	w.mu.Lock()
	defer w.mu.Unlock()
	w.body = append(w.body, p...)
	return len(p), nil
}
func (w *archiveBlockingWriter) bodyLen() int { w.mu.Lock(); defer w.mu.Unlock(); return len(w.body) }

func TestFilesArchiveRouteIsAbsentWithoutGatewayAndRejectsBadTokens(t *testing.T) {
	e := newFilesEnv(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/archive-create", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	res := httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusNotFound {
		t.Fatalf("archive route without gateway=%d, want 404", res.Code)
	}
	gw := &filesArchiveGatewayStub{}
	e = newFilesArchiveTestService(t, gw, nil)
	body := `{"rootId":"sp1","items":[{"path":"missing","objectToken":"invalid"}],"format":"zip","output":{"mode":"download"}}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/files/archive-create", bytes.NewBufferString(body))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	res = httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, res).Code != errs.CodeSchemaInvalid || gw.submits != 0 {
		t.Fatalf("bad archive token = %d %v submits=%d", res.Code, decodeEnvelope(t, res), gw.submits)
	}
}

// naslo-x83t:archive 输出根携带虚拟聚合根一律 typed 403——词形与源根
// 一致(files.go 契约「虚拟聚合根任何动词一律 403,先于授权门」),
// 不得落到域层 NOT_FOUND/PERMISSION_DENIED;网关零提交。
func TestFilesArchiveOutputVirtualRootRefused(t *testing.T) {
	gw := &filesArchiveGatewayStub{}
	e := newFilesArchiveTestService(t, gw, nil)
	body := `{"rootId":"sp1","items":[{"path":"a.txt","objectToken":"invalid"}],"format":"zip","output":{"mode":"save","rootId":"` + FilesVirtualRootID + `","path":"out/a.zip"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/archive-create", bytes.NewBufferString(body))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	res := httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusForbidden || decodeEnvelope(t, res).Code != errs.CodePermissionDenied {
		t.Fatalf("archive output virtual root = %d %v, want 403 PERMISSION_DENIED", res.Code, decodeEnvelope(t, res))
	}
	if gw.submits != 0 {
		t.Fatalf("gateway submissions on virtual output root = %d, want 0", gw.submits)
	}
}

func TestNewFilesServiceRequiresArchiveStreamHashWhenRegistryIsPresent(t *testing.T) {
	e := newFilesEnv(t)
	key := writeKeyFile(t, 0o600)
	_, err := NewFilesService(FilesDeps{Gateway: e.gateway, Sessions: filesStubSessions{}, RootsSource: filesStubRootsSource{}, TokenKeyFile: key, Preview: e.preview, ReadAuthorizer: e.auth, Streams: appstream.NewRegistry()})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("missing token hash error=%v", err)
	}
}

func TestNewFilesServiceRequiresRevocableStreamsWhenArchiveGatewayIsPresent(t *testing.T) {
	e := newFilesEnv(t)
	key := writeKeyFile(t, 0o600)
	_, err := NewFilesService(FilesDeps{
		Gateway: e.gateway, Sessions: filesStubSessions{}, RootsSource: filesStubRootsSource{},
		TokenKeyFile: key, Preview: e.preview, ReadAuthorizer: e.auth, ArchiveGateway: &filesArchiveGatewayStub{},
	})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("missing archive stream registry error=%v", err)
	}
}

// TestFilesArchiveRecoverSettlesViaDomainEntry — naslo-i3wz(b):POST
// /files/archives/{uid}/recover 把会话主体与 uid 逐字交给领域结算入口,
// 200 信封回结算/重排后的操作行视图;typed 拒绝逐字透传(属主外的
// 主体按不存在拒绝,不泄露存在性)。
func TestFilesArchiveRecoverSettlesViaDomainEntry(t *testing.T) {
	gw := &filesArchiveGatewayStub{settled: FilesArchiveSubmission{UID: "arc-recover00000000000000000000aa", OperationID: "op-9", State: "succeeded"}}
	e := newFilesArchiveTestService(t, gw, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/archives/arc-recover00000000000000000000aa/recover", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	res := httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("recover status=%d body=%s", res.Code, res.Body.String())
	}
	if gw.settleCalls != 1 || gw.settlePrin != "u-admin" || gw.settleUID != "arc-recover00000000000000000000aa" {
		t.Fatalf("gateway settle calls=%d principal=%q uid=%q", gw.settleCalls, gw.settlePrin, gw.settleUID)
	}
	var got FilesArchiveSubmission
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.UID != gw.settled.UID || got.OperationID != "op-9" || got.State != "succeeded" {
		t.Fatalf("recover response = %+v", got)
	}
	if res.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("recover cache-control=%q", res.Header().Get("Cache-Control"))
	}

	gw.settleErr = errs.E(errs.CodeOperationUncertain, "files: archive staging evidence is not observable")
	req = httptest.NewRequest(http.MethodPost, "/api/v1/files/archives/arc-recover00000000000000000000aa/recover", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	res = httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusServiceUnavailable || decodeEnvelope(t, res).Code != errs.CodeOperationUncertain {
		t.Fatalf("uncertain recover = %d %v", res.Code, decodeEnvelope(t, res))
	}
}
