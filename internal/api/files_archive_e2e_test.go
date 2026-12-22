//go:build linux

package api

// files_archive_e2e_test.go — 归档链路 e2e(naslo-ndr9.a)。
//
// 包内既有 files_archive_test.go 逐 handler 打 stub 网关;这里换成真装配
// 姿势:internal/domain/files.ArchiveService + operation.Runner 真跑起来,
// 经与 cmd/nasd filesArchiveGatewayAdapter(surfaces.go)同形状的适配器接
// 进 FilesService,把两条用户可见全链钉在 HTTP 面上:
//
//	提交 → 运行(HEAD 进度/GET typed 409)→ 终态 → 不可变下载(ETag/
//	Content-Disposition/Range);
//	真中断(runner 在飞行中 Stop,不是手搓 interrupted 行)→ HEAD
//	interrupted/GET typed 503 → POST recover(证据不完整 → 重排续做)→
//	运行 → 终态 → 下载。
//
// 「运行中」与「中断」两腿用域 Authorizer 的第 3 次调用(handle 的成员
// 授权,调用序:1=Submit 项、2=freeze 扫描、3=handle 成员、4=writeArchive
// 成员)作确定性停靠点:claim 已提交 running 行,handler 停在生成之前。

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/appstream"
	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// archiveE2EAuthorizer 放行全部判定,但在第 gateAt 次调用停靠:等 release
// 或 ctx 取消。release 关闭 → 放行(handler 继续跑完);ctx 取消 → 返回
// ctx.Err()(runner Stop 的真实中断形状)。
type archiveE2EAuthorizer struct {
	mu      sync.Mutex
	calls   int
	gateAt  int
	entered chan struct{}
	release chan struct{}
}

func (a *archiveE2EAuthorizer) Authorize(ctx context.Context, _, _, _, _ string) error {
	return a.gate(ctx)
}

// AuthorizeRoot 与 Authorize 共享序号(gate 腿骑在根段调用上——naslo-df5ix
// 后归档各面的唯一授权调用是根段)。
func (a *archiveE2EAuthorizer) AuthorizeRoot(ctx context.Context, _, _, _ string) error {
	return a.gate(ctx)
}

func (a *archiveE2EAuthorizer) gate(ctx context.Context) error {
	a.mu.Lock()
	a.calls++
	n := a.calls
	a.mu.Unlock()
	if a.gateAt > 0 && n == a.gateAt {
		close(a.entered)
		select {
		case <-a.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// archiveE2ERoots 是域写面 RootResolver(读面仍走 filesStubGateway,同一
// 目录)。
type archiveE2ERoots struct{ path string }

func (r archiveE2ERoots) RootPath(context.Context, string) (string, error) { return r.path, nil }
func (r archiveE2ERoots) RootPaths(context.Context) (map[string]string, error) {
	return map[string]string{"sp1": r.path}, nil
}

// filesArchiveDomainGateway 与 cmd/nasd 的 filesArchiveGatewayAdapter
// (surfaces.go)同形状:真域服务投影到 FilesArchiveGateway 端口。
type filesArchiveDomainGateway struct{ svc *files.ArchiveService }

func (g filesArchiveDomainGateway) SubmitArchive(ctx context.Context, req FilesArchiveSubmitRequest) (FilesArchiveSubmission, error) {
	items := make([]files.ArchiveItem, len(req.Items))
	for i, item := range req.Items {
		items[i] = files.ArchiveItem{Path: item.Path, Dev: item.Dev, Ino: item.Ino, IsDir: item.IsDir}
	}
	op, uid, err := g.svc.Submit(ctx, files.ArchiveRequest{
		Principal: req.Principal, RootID: req.RootID, Items: items, Format: req.Format,
		Output:         files.ArchiveOutput{Mode: req.OutputMode, RootID: req.OutputRootID, Path: req.OutputPath},
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return FilesArchiveSubmission{}, err
	}
	return FilesArchiveSubmission{UID: uid, OperationID: op.ID, State: string(op.State),
		ProgressDone: op.ProgressDone, ProgressTotal: op.ProgressTotal}, nil
}

func (g filesArchiveDomainGateway) OpenArchive(ctx context.Context, principal, uid string) (FilesArchiveSnapshot, error) {
	snapshot, err := g.svc.OpenArchive(ctx, principal, uid)
	if err != nil {
		return FilesArchiveSnapshot{}, err
	}
	return FilesArchiveSnapshot{UID: snapshot.UID, OperationID: snapshot.OperationID, State: snapshot.State,
		ProgressDone: snapshot.Done, ProgressTotal: snapshot.Total, Size: snapshot.Size, ETag: snapshot.ETag,
		Format: snapshot.Format, OutputMode: snapshot.OutputMode, SavedPath: snapshot.SavedPath,
		Reader: snapshot.Reader, Close: snapshot.Close}, nil
}

func (g filesArchiveDomainGateway) SettleArchive(ctx context.Context, principal, uid string) (FilesArchiveSubmission, error) {
	op, err := g.svc.SettleArchive(ctx, principal, uid)
	if err != nil {
		return FilesArchiveSubmission{}, err
	}
	return FilesArchiveSubmission{UID: uid, OperationID: op.ID, State: string(op.State),
		ProgressDone: op.ProgressDone, ProgressTotal: op.ProgressTotal}, nil
}

type archiveE2EEnv struct {
	*filesEnv
	runner   *operation.Runner
	archives *files.ArchiveService
}

func newArchiveE2EEnv(t *testing.T, auth *archiveE2EAuthorizer) *archiveE2EEnv {
	t.Helper()
	auth.entered, auth.release = make(chan struct{}), make(chan struct{})
	e := newFilesEnv(t)
	e.write(t, "docs/report.txt", "archive e2e payload")
	db := testutil.OpenControlClone(t)
	archives, err := files.NewArchiveService(db, files.ArchiveConfig{
		Roots:      archiveE2ERoots{path: e.dir},
		Authorizer: auth,
		SpoolRoot:  filepath.Join(t.TempDir(), "archive-spool"),
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := archives.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	streams := appstream.NewRegistry()
	deps := FilesDeps{Gateway: e.gateway, Sessions: filesStubSessions{},
		RootsSource:  filesStubRootsSource{entries: []FilesRootEntry{{ID: "sp1", Name: "Storage 1"}}},
		TokenKeyFile: writeKeyFile(t, 0o600), Now: e.clock.Now, Preview: e.preview, ReadAuthorizer: e.auth,
		ArchiveGateway: filesArchiveDomainGateway{svc: archives}, Streams: streams,
		TokenHash: func(raw string) string { return "hash:" + raw }}
	svc, err := NewFilesService(deps)
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	e.svc, e.handler = svc, svc.Handler()
	return &archiveE2EEnv{filesEnv: e, runner: runner, archives: archives}
}

// submitArchive 走 HTTP 面提交一条 docs/report.txt 的 zip 归档。
func (e *archiveE2EEnv) submitArchive(t *testing.T, idempotencyKey string) FilesArchiveSubmission {
	t.Helper()
	info, id, err := e.gateway.StatObject(context.Background(), "sp1", "docs/report.txt")
	if err != nil {
		t.Fatal(err)
	}
	token, err := e.svc.mintObjectToken("sp1", "docs/report.txt",
		ObjectVersion{Dev: id.Dev, Ino: id.Ino, MtimeNs: info.MtimeNs, Size: info.Size}, info.IsDir)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"rootId": "sp1",
		"items":  []any{map[string]any{"path": "docs/report.txt", "objectToken": token}},
		"format": "zip", "output": map[string]any{"mode": "download"}})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/archive-create", bytes.NewReader(body))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	req.Header.Set("Idempotency-Key", idempotencyKey)
	res := httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	if res.Code != http.StatusAccepted {
		t.Fatalf("archive create = %d body=%s", res.Code, res.Body.String())
	}
	var submission FilesArchiveSubmission
	if err := json.Unmarshal(res.Body.Bytes(), &submission); err != nil {
		t.Fatal(err)
	}
	return submission
}

func (e *archiveE2EEnv) archiveRequest(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	res := httptest.NewRecorder()
	e.handler.ServeHTTP(res, req)
	return res
}

// waitArchiveState 轮询 HEAD 直到终态(超时 5s,10ms 步进——真生成在毫秒
// 级,这里只等 runner 派发)。
func (e *archiveE2EEnv) waitArchiveTerminal(t *testing.T, uid string) *httptest.ResponseRecorder {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		res := e.archiveRequest(t, http.MethodHead, "/api/v1/files/archives/"+uid)
		if res.Code == http.StatusOK {
			return res
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("archive %s did not reach a terminal HEAD within 5s", uid)
	return nil
}

// TestFilesArchiveE2ESubmitRunningTerminalDownload — 提交 → 运行 → 终态 →
// 不可变下载全链:运行中 HEAD 202 带状态/进度头、GET typed 409
// OPERATION_IN_PROGRESS;终态后 GET 200 回真 zip 字节(成员内容、ETag=
// 内容摘要、Content-Disposition、进度收口 done=total);Range 分段与全量
// 拼回同一摘要。
func TestFilesArchiveE2ESubmitRunningTerminalDownload(t *testing.T) {
	auth := &archiveE2EAuthorizer{gateAt: 3}
	e := newArchiveE2EEnv(t, auth)
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := e.runner.Start(runCtx); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	t.Cleanup(func() { e.runner.Stop(context.Background()) })

	submission := e.submitArchive(t, "e2e-running-key")
	if submission.State != "queued" || submission.UID == "" || submission.OperationID == "" {
		t.Fatalf("submission = %+v, want queued with uid and operationId", submission)
	}

	// 停靠点:handler 已在 running 行内、生成之前。
	select {
	case <-auth.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("archive handler never reached the in-flight gate")
	}
	running := e.archiveRequest(t, http.MethodHead, "/api/v1/files/archives/"+submission.UID)
	if running.Code != http.StatusAccepted || running.Header().Get("X-Archive-State") != "running" ||
		running.Header().Get("X-Archive-Operation-Id") != submission.OperationID ||
		running.Header().Get("X-Operation-Progress-Done") != "0" || running.Header().Get("X-Operation-Progress-Total") != "0" {
		t.Fatalf("running HEAD = %d headers=%v", running.Code, running.Header())
	}
	inProgress := e.archiveRequest(t, http.MethodGet, "/api/v1/files/archives/"+submission.UID)
	if inProgress.Code != http.StatusConflict || decodeEnvelope(t, inProgress).Code != errs.CodeOperationInProgress {
		t.Fatalf("running GET = %d %v, want 409 OPERATION_IN_PROGRESS", inProgress.Code, decodeEnvelope(t, inProgress))
	}

	close(auth.release) // 放行生成
	done := e.waitArchiveTerminal(t, submission.UID)
	if done.Header().Get("X-Archive-State") != "succeeded" || done.Header().Get("X-Operation-Progress-Done") != "1" ||
		done.Header().Get("X-Operation-Progress-Total") != "1" {
		t.Fatalf("terminal HEAD headers=%v", done.Header())
	}

	full := e.archiveRequest(t, http.MethodGet, "/api/v1/files/archives/"+submission.UID)
	if full.Code != http.StatusOK || full.Header().Get("Content-Type") != "application/zip" ||
		full.Header().Get("Content-Disposition") != fmt.Sprintf(`attachment; filename="archive-%s.zip"`, submission.UID) {
		t.Fatalf("download = %d headers=%v", full.Code, full.Header())
	}
	digest := sha256.Sum256(full.Body.Bytes())
	if full.Header().Get("ETag") != `"`+hex.EncodeToString(digest[:])+`"` {
		t.Fatalf("ETag=%q does not match the served bytes", full.Header().Get("ETag"))
	}
	zr, err := zip.NewReader(bytes.NewReader(full.Body.Bytes()), int64(full.Body.Len()))
	if err != nil {
		t.Fatalf("served body is not a zip: %v", err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "report.txt" {
		t.Fatalf("zip members = %v", zr.File)
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	member, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(member) != "archive e2e payload" {
		t.Fatalf("zip member = %q", member)
	}

	// Range 分段拼回全量(不可变下载面)。
	if full.Body.Len() < 2 {
		t.Fatal("archive body too short for a range leg")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/files/archives/"+submission.UID, nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	req.Header.Set("Range", fmt.Sprintf("bytes=1-%d", full.Body.Len()-1))
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || !bytes.Equal(rec.Body.Bytes(), full.Body.Bytes()[1:]) {
		t.Fatalf("range GET = %d body-prefix-match=%v", rec.Code, bytes.Equal(rec.Body.Bytes(), full.Body.Bytes()[1:]))
	}
}

// TestFilesArchiveE2EInterruptedRecoversAndSucceeds — 真中断 → 恢复 → 终态
// 全链:runner 在飞行中 Stop(handler 停在成员授权)落地 interrupted;HTTP
// 面 HEAD 202 interrupted、GET typed 503 OPERATION_UNCERTAIN(需要恢复
// 观察);POST recover 对证据不完整的行按声明恢复能力重排(200 回 queued
// 行视图,不是编造终态);重排的 handle 续做至 succeeded,GET 回真字节。
func TestFilesArchiveE2EInterruptedRecoversAndSucceeds(t *testing.T) {
	auth := &archiveE2EAuthorizer{gateAt: 3}
	e := newArchiveE2EEnv(t, auth)
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := e.runner.Start(runCtx); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	submission := e.submitArchive(t, "e2e-recover-key")
	select {
	case <-auth.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("archive handler never reached the in-flight gate")
	}

	// 真实中断:Stop 取消 runCtx,停靠的成员授权返回 ctx 错,execute 按
	// 「runner stopped while handler was in flight」落 interrupted。Stop
	// 等在途 handler,返回即中断已落行。
	e.runner.Stop(context.Background())

	interrupted := e.archiveRequest(t, http.MethodHead, "/api/v1/files/archives/"+submission.UID)
	if interrupted.Code != http.StatusAccepted || interrupted.Header().Get("X-Archive-State") != "interrupted" {
		t.Fatalf("interrupted HEAD = %d headers=%v", interrupted.Code, interrupted.Header())
	}
	uncertain := e.archiveRequest(t, http.MethodGet, "/api/v1/files/archives/"+submission.UID)
	if uncertain.Code != http.StatusServiceUnavailable || decodeEnvelope(t, uncertain).Code != errs.CodeOperationUncertain {
		t.Fatalf("interrupted GET = %d %v, want 503 OPERATION_UNCERTAIN", uncertain.Code, decodeEnvelope(t, uncertain))
	}

	// 重启 runner:boot 清点保留 interrupted(退出权在领域恢复入口),
	// 恢复重排后由 claim loop 派发。
	if err := e.runner.Start(runCtx); err != nil {
		t.Fatalf("runner restart: %v", err)
	}
	t.Cleanup(func() { e.runner.Stop(context.Background()) })
	recoverRes := e.archiveRequest(t, http.MethodPost, "/api/v1/files/archives/"+submission.UID+"/recover")
	if recoverRes.Code != http.StatusOK {
		t.Fatalf("recover = %d body=%s", recoverRes.Code, recoverRes.Body.String())
	}
	var recovered FilesArchiveSubmission
	if err := json.Unmarshal(recoverRes.Body.Bytes(), &recovered); err != nil {
		t.Fatal(err)
	}
	// 证据不完整(生成从未开始):诚实答案是重排续做,不是伪造终态。
	if recovered.UID != submission.UID || recovered.OperationID != submission.OperationID || recovered.State != "queued" {
		t.Fatalf("recover response = %+v, want requeued row for the same operation", recovered)
	}

	done := e.waitArchiveTerminal(t, submission.UID)
	if done.Header().Get("X-Archive-State") != "succeeded" {
		t.Fatalf("post-recover state = %q", done.Header().Get("X-Archive-State"))
	}
	full := e.archiveRequest(t, http.MethodGet, "/api/v1/files/archives/"+submission.UID)
	if full.Code != http.StatusOK || !strings.Contains(full.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("post-recover download = %d headers=%v", full.Code, full.Header())
	}
	zr, err := zip.NewReader(bytes.NewReader(full.Body.Bytes()), int64(full.Body.Len()))
	if err != nil {
		t.Fatalf("served body is not a zip: %v", err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "report.txt" {
		t.Fatalf("zip members = %v", zr.File)
	}
}
