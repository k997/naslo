//go:build linux

package api

// files_write_test.go — Files 写面 HTTP 钉测(naslo-tijz)。钉的形状:
//   - 真域 files.Service 的同步写动词经适配器走 HTTP(与 extract/archive
//     e2e 同款竖切:适配器 + 真域在同一测试里跑通,不 mock 写语义);
//   - 会话门 / 虚拟聚合根词形门(401 / 403 先于任何效果);
//   - 同步动词 200 + 生效后重读观察;typed 拒绝逐字透传(ALREADY_EXISTS
//     409 / NOT_FOUND 404 / PERMISSION_DENIED 403 / OPERATION_UNCERTAIN
//     503——"已接纳"绝不报成"已完成");
//   - objectToken 缓存守卫:漂移 → OBJECT_DRIFTED,效果零发生;
//   - move 同根 200 / 跨根 202(Operation 视图),copy/batch 202;
//   - gateway 未接线 → 写路由不存在(无能力不显示入口)。

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// filesWriteAllowAll 是显式放行(域构造期拒绝 nil Authorizer;测试里的放行
// 是看得见的选择)。
type filesWriteAllowAll struct{}

func (filesWriteAllowAll) Authorize(_ context.Context, _ string, _ string, _, _ string) error {
	return nil
}

func (filesWriteAllowAll) AuthorizeRoot(_ context.Context, _ string, _ string, _ string) error {
	return nil
}

// filesWriteDenyAll 拒绝一切(逐请求授权门的红线形状)。
type filesWriteDenyAll struct{}

func (filesWriteDenyAll) Authorize(_ context.Context, principal, action, rootID, rel string) error {
	return errs.E(errs.CodePermissionDenied,
		"files-write-test: denied "+principal+" "+action+" "+rootID+" "+rel)
}

func (filesWriteDenyAll) AuthorizeRoot(_ context.Context, principal, action, rootID string) error {
	return errs.E(errs.CodePermissionDenied,
		"files-write-test: denied "+principal+" "+action+" "+rootID)
}

// filesWriteRoots 是 RootResolver 测试替身(静态 id → 宿主路径)。
type filesWriteRoots map[string]string

func (r filesWriteRoots) RootPath(_ context.Context, rootID string) (string, error) {
	p, ok := r[rootID]
	if !ok || p == "" {
		return "", errs.E(errs.CodeNotFound, "files-write-test: root not found")
	}
	return p, nil
}

func (r filesWriteRoots) RootPaths(context.Context) (map[string]string, error) {
	return map[string]string(r), nil
}

type filesWriteAuditEmitter struct{}

func (filesWriteAuditEmitter) AppendTrashAuditTx(context.Context, *sql.Tx, files.TrashAuditEvent) error {
	return nil
}

// postWithKey issues one files POST with the test session and an
// Idempotency-Key header (the batch face's required handle).
func (e *filesWriteEnv) postWithKey(path string, body map[string]any, cookie, key string) *httptest.ResponseRecorder {
	e.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		e.t.Fatal(err)
	}
	req := httptest.NewRequest("POST", path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// filesWriteEnv 是写面 e2e 环境:真域 Service + 真 operation runner(启动),
// 经适配器挂进 FilesService。other 是第二个根(跨根腿)。
type filesWriteEnv struct {
	*filesEnv
	runner *operation.Runner
	domain *files.Service
	other  string
}

// newFilesWriteEnv 构造写面环境;auth  nil → allow-all。
func newFilesWriteEnv(t *testing.T, auth files.Authorizer) *filesWriteEnv {
	t.Helper()
	return newFilesWriteEnvWithEvents(t, auth, nil)
}

// newFilesWriteEnvWithEvents 是带变更提示接缝的写面环境变体
// (naslo-nro6f 发布矩阵测试;pub nil = 不接线,发布缝缺席合法)。
func newFilesWriteEnvWithEvents(t *testing.T, auth files.Authorizer, pub *recordingPublisher) *filesWriteEnv {
	t.Helper()
	e := newFilesEnv(t)
	other := t.TempDir()
	db := testutil.OpenControlClone(t)
	domain, err := files.NewService(db, files.Config{
		Roots:       filesWriteRoots{"sp1": e.dir, "sp2": other},
		Authorizer:  auth,
		Auditor:     filesWriteAuditEmitter{},
		YieldWindow: files.DefaultYieldWindow,
	})
	if err != nil {
		t.Fatalf("files.NewService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := domain.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	if err := runner.Start(t.Context()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	t.Cleanup(func() { runner.Stop(t.Context()) })
	var events ChangePublisher
	if pub != nil {
		events = pub
	}
	svc, err := NewFilesService(FilesDeps{
		Gateway:        e.gateway,
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{entries: []FilesRootEntry{{ID: "sp1", Name: "Storage 1"}, {ID: "sp2", Name: "Storage 2"}}},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Now:            e.clock.Now,
		Preview:        e.preview,
		ReadAuthorizer: e.auth,
		WriteGateway:   filesWriteDomainGateway{svc: domain},
		BatchGateway:   filesBatchDomainGateway{svc: domain},
		Events:         events,
	})
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	e.svc, e.handler = svc, svc.Handler()
	return &filesWriteEnv{filesEnv: e, runner: runner, domain: domain, other: other}
}

// filesWriteDomainGateway / filesBatchDomainGateway 是装配同形状的适配器
// (cmd 装配在 contentcore/surfaces.go;测试内联同形状)。
type filesWriteDomainGateway struct{ svc *files.Service }

func (a filesWriteDomainGateway) Mkdir(ctx context.Context, principal, rootID, rel string) (FilesWriteResult, error) {
	res, err := a.svc.Mkdir(ctx, principal, rootID, rel)
	return FilesWriteResult{RootID: res.RootID, Path: res.Path, SrcPath: res.SrcPath, IsDir: res.IsDir, Size: res.Size}, err
}

func (a filesWriteDomainGateway) CreateFile(ctx context.Context, principal, rootID, rel string) (FilesWriteResult, error) {
	res, err := a.svc.CreateFile(ctx, principal, rootID, rel)
	return FilesWriteResult{RootID: res.RootID, Path: res.Path, SrcPath: res.SrcPath, IsDir: res.IsDir, Size: res.Size}, err
}

func (a filesWriteDomainGateway) Rename(ctx context.Context, principal, rootID, srcRel, dstRel string) (FilesWriteResult, error) {
	res, err := a.svc.Rename(ctx, principal, rootID, srcRel, dstRel)
	return FilesWriteResult{RootID: res.RootID, Path: res.Path, SrcPath: res.SrcPath, IsDir: res.IsDir, Size: res.Size}, err
}

func (a filesWriteDomainGateway) Delete(ctx context.Context, principal, rootID, rel string) (FilesWriteResult, error) {
	res, err := a.svc.Delete(ctx, principal, rootID, rel)
	return FilesWriteResult{RootID: res.RootID, Path: res.Path, SrcPath: res.SrcPath, IsDir: res.IsDir, Size: res.Size}, err
}

func (a filesWriteDomainGateway) UpdateFile(ctx context.Context, principal, rootID, rel string, content []byte, expect *ObjectVersion) (FilesUpdateResult, error) {
	var domainExpect *files.FileIdentity
	if expect != nil {
		v := files.FileIdentity{Dev: expect.Dev, Ino: expect.Ino, MtimeNs: expect.MtimeNs, Size: expect.Size}
		domainExpect = &v
	}
	res, err := a.svc.UpdateFile(ctx, principal, rootID, rel, content, domainExpect)
	if err != nil {
		return FilesUpdateResult{}, err
	}
	return FilesUpdateResult{RootID: res.RootID, Path: res.Path, Size: res.Size,
		Version: ObjectVersion{Dev: res.Version.Dev, Ino: res.Version.Ino, MtimeNs: res.Version.MtimeNs, Size: res.Version.Size}}, err
}

type filesBatchDomainGateway struct{ svc *files.Service }

func (a filesBatchDomainGateway) SubmitBatch(ctx context.Context, principal string, req FilesBatchSubmitRequest) (OperationView, error) {
	items := make([]files.Item, len(req.Items))
	for i, item := range req.Items {
		items[i] = files.Item{Src: item.Src, Dst: item.Dst}
	}
	op, err := a.svc.Submit(ctx, files.BatchRequest{
		Kind: req.Kind, Principal: principal, RootID: req.RootID, DstRootID: req.DstRootID,
		Items: items, IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return OperationView{}, err
	}
	return OperationView{UID: op.ID, Kind: op.Kind, Target: op.Target, State: string(op.State),
		Danger: string(op.Danger), Confirm: string(op.Confirm), CreatedAt: op.CreatedAt}, nil
}

func (e *filesWriteEnv) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(e.dir, filepath.FromSlash(rel)))
	return err == nil
}

func (e *filesWriteEnv) read(rel string) string {
	b, err := os.ReadFile(filepath.Join(e.dir, filepath.FromSlash(rel)))
	if err != nil {
		e.t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func TestFilesMkdirEndpointCreatesDirectory(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	rec := env.post("/api/v1/files/mkdir", map[string]any{"rootId": "sp1", "path": "docs"}, env.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("mkdir = %d %s", rec.Code, rec.Body.String())
	}
	var res FilesWriteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Path != "docs" || !res.IsDir || res.RootID != "sp1" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !env.exists("docs") {
		t.Fatal("the directory was not created on disk")
	}
	// 占用拒绝逐字透传(409 ALREADY_EXISTS)。
	rec = env.post("/api/v1/files/mkdir", map[string]any{"rootId": "sp1", "path": "docs"}, env.sess())
	if rec.Code != http.StatusConflict {
		t.Fatalf("second mkdir = %d, want 409", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != errs.Code("ALREADY_EXISTS") {
		t.Fatalf("want ALREADY_EXISTS verbatim, got %+v", env)
	}
}

func TestFilesWriteEndpointsRequireSessionAndRealRoot(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	// 无会话 → 401。
	rec := env.post("/api/v1/files/mkdir", map[string]any{"rootId": "sp1", "path": "docs"}, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous mkdir = %d, want 401", rec.Code)
	}
	// 虚拟聚合根 → 403(先于授权门与任何效果)。
	rec = env.post("/api/v1/files/mkdir", map[string]any{"rootId": FilesVirtualRootID, "path": "docs"}, env.sess())
	if rec.Code != http.StatusForbidden {
		t.Fatalf("aggregate-root mkdir = %d, want 403", rec.Code)
	}
	// 保留命名空间 → 422。
	rec = env.post("/api/v1/files/mkdir", map[string]any{"rootId": "sp1", "path": ".naslo-trash/x"}, env.sess())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("reserved-namespace mkdir = %d, want 422", rec.Code)
	}
	if env.exists(".naslo-trash") {
		t.Fatal("a refused mkdir touched the reserved namespace")
	}
}

func TestFilesWriteEndpointsUnauthorizedRefuseWithZeroEffect(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteDenyAll{})
	for _, path := range []string{"/api/v1/files/mkdir", "/api/v1/files/create", "/api/v1/files/delete"} {
		rec := env.post(path, map[string]any{"rootId": "sp1", "path": "docs"}, env.sess())
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s = %d, want 403", path, rec.Code)
		}
	}
	env.write(t, "src.txt", "payload")
	rec := env.post("/api/v1/files/rename", map[string]any{"rootId": "sp1", "src": "src.txt", "dst": "dst.txt"}, env.sess())
	if rec.Code != http.StatusForbidden {
		t.Fatalf("rename = %d, want 403", rec.Code)
	}
	if !env.exists("src.txt") || env.exists("dst.txt") {
		t.Fatal("a refused rename moved the object")
	}
}

func TestFilesCreateFileAtomicOverExisting(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	if err := os.MkdirAll(filepath.Join(env.dir, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := env.post("/api/v1/files/create", map[string]any{"rootId": "sp1", "path": "notes/todo.txt"}, env.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if got := env.read("notes/todo.txt"); got != "" {
		t.Fatalf("created file is not empty: %q", got)
	}
	// 已存在 → 409,既有内容不被截断。
	env.write(t, "notes/todo.txt", "precious")
	rec = env.post("/api/v1/files/create", map[string]any{"rootId": "sp1", "path": "notes/todo.txt"}, env.sess())
	if rec.Code != http.StatusConflict {
		t.Fatalf("second create = %d, want 409", rec.Code)
	}
	if got := env.read("notes/todo.txt"); got != "precious" {
		t.Fatalf("existing content was disturbed: %q", got)
	}
}

func TestFilesRenameEndpointAndTokenGuard(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	env.write(t, "old.txt", "payload")
	rec := env.post("/api/v1/files/rename", map[string]any{"rootId": "sp1", "src": "old.txt", "dst": "new.txt"}, env.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("rename = %d %s", rec.Code, rec.Body.String())
	}
	var res FilesWriteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Path != "new.txt" || res.SrcPath != "old.txt" {
		t.Fatalf("unexpected rename result: %+v", res)
	}
	if !env.exists("new.txt") || env.exists("old.txt") {
		t.Fatal("the rename did not take effect")
	}
	// objectToken 缓存守卫:令牌是旧观察 → OBJECT_DRIFTED,效果零发生。
	env.write(t, "guard.txt", "v1")
	info, id, err := env.gateway.StatObject(context.Background(), "sp1", "guard.txt")
	if err != nil {
		t.Fatal(err)
	}
	token, err := env.svc.mintObjectToken("sp1", "guard.txt",
		ObjectVersion{Dev: id.Dev, Ino: id.Ino, MtimeNs: info.MtimeNs, Size: info.Size}, false)
	if err != nil {
		t.Fatal(err)
	}
	env.write(t, "guard.txt", "v2-longer")
	rec = env.post("/api/v1/files/rename", map[string]any{"rootId": "sp1", "src": "guard.txt", "dst": "guarded.txt", "objectToken": token}, env.sess())
	if rec.Code != http.StatusGone {
		t.Fatalf("drifted rename = %d, want 410", rec.Code)
	}
	if e := decodeEnvelope(t, rec); e.Code != errs.Code("OBJECT_DRIFTED") {
		t.Fatalf("want OBJECT_DRIFTED verbatim, got %+v", e)
	}
	if !env.exists("guard.txt") || env.exists("guarded.txt") {
		t.Fatal("a drifted rename moved the object")
	}
}

func TestFilesDeleteEndpoint(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	env.write(t, "gone.txt", "bye")
	rec := env.post("/api/v1/files/delete", map[string]any{"rootId": "sp1", "path": "gone.txt"}, env.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if env.exists("gone.txt") {
		t.Fatal("the file was not deleted")
	}
	// 已缺失 → 404(不冒充幂等成功)。
	rec = env.post("/api/v1/files/delete", map[string]any{"rootId": "sp1", "path": "gone.txt"}, env.sess())
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", rec.Code)
	}
	// 目录树删除(多步效果,有界)。
	env.write(t, "tree/a/b.txt", "deep")
	rec = env.post("/api/v1/files/delete", map[string]any{"rootId": "sp1", "path": "tree"}, env.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("tree delete = %d %s", rec.Code, rec.Body.String())
	}
	if env.exists("tree") {
		t.Fatal("the tree was not deleted")
	}
}

func TestFilesMoveSameRootSyncCrossRootAsync(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	if err := os.MkdirAll(filepath.Join(env.dir, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	env.write(t, "work/x.bin", "same-root-move")
	// 同根:同步 200。
	rec := env.post("/api/v1/files/move", map[string]any{"rootId": "sp1", "src": "work/x.bin", "dst": "out/x.bin"}, env.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("same-root move = %d %s", rec.Code, rec.Body.String())
	}
	if !env.exists("out/x.bin") || env.exists("work/x.bin") {
		t.Fatal("the same-root move did not take effect")
	}
	// 跨根:202 + Operation 视图(已接纳不等于已完成)。
	env.write(t, "work/y.bin", "cross-root-move")
	if err := os.MkdirAll(filepath.Join(env.other, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec = env.post("/api/v1/files/move", map[string]any{"rootId": "sp1", "dstRootId": "sp2", "src": "work/y.bin", "dst": "out/y.bin"}, env.sess())
	if rec.Code != http.StatusAccepted {
		t.Fatalf("cross-root move = %d %s", rec.Code, rec.Body.String())
	}
	var view OperationView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Kind != "files.move" || view.UID == "" || view.State != "queued" {
		t.Fatalf("unexpected operation view: %+v", view)
	}
}

func TestFilesCopyAndBatchEndpoints(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	env.write(t, "in/a.bin", "copy-payload")
	if err := os.MkdirAll(filepath.Join(env.dir, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	// copy → 202。
	rec := env.post("/api/v1/files/copy", map[string]any{"rootId": "sp1", "src": "in/a.bin", "dst": "out/a.bin"}, env.sess())
	if rec.Code != http.StatusAccepted {
		t.Fatalf("copy = %d %s", rec.Code, rec.Body.String())
	}
	// batch 缺 Idempotency-Key → 428。
	rec = env.post("/api/v1/files/batch", map[string]any{
		"kind": "files.copy", "rootId": "sp1", "dstRootId": "sp1",
		"items": []any{map[string]any{"src": "in/a.bin", "dst": "out/b.bin"}},
	}, env.sess())
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("batch without key = %d, want 428", rec.Code)
	}
	// batch 非法 kind → 422。
	req := env.postWithKey("/api/v1/files/batch", map[string]any{
		"kind": "files.wibble", "rootId": "sp1", "dstRootId": "sp1",
		"items": []any{map[string]any{"src": "in/a.bin", "dst": "out/c.bin"}},
	}, env.sess(), "key-1")
	if req.Code != http.StatusUnprocessableEntity {
		t.Fatalf("batch bad kind = %d, want 422", req.Code)
	}
	// batch 合法 → 202(与前面的 copy 用互不重叠的源:占用栅栏对在途批的
	// 相交路径答 OPERATION_IN_PROGRESS,本测试不依赖时序)。
	env.write(t, "in/c.bin", "batch-payload")
	req = env.postWithKey("/api/v1/files/batch", map[string]any{
		"kind": "files.copy", "rootId": "sp1", "dstRootId": "sp1",
		"items": []any{map[string]any{"src": "in/c.bin", "dst": "out/c.bin"}},
	}, env.sess(), "key-2")
	if req.Code != http.StatusAccepted {
		t.Fatalf("batch = %d %s", req.Code, req.Body.String())
	}
	// delete 批是 DANGEROUS:queued/PENDING,等确认。
	env.write(t, "trash/d.bin", "delete-me")
	req = env.postWithKey("/api/v1/files/batch", map[string]any{
		"kind": "files.delete", "rootId": "sp1",
		"items": []any{map[string]any{"src": "trash/d.bin"}},
	}, env.sess(), "key-3")
	if req.Code != http.StatusAccepted {
		t.Fatalf("delete batch = %d %s", req.Code, req.Body.String())
	}
	var view OperationView
	if err := json.Unmarshal(req.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Danger != "DANGEROUS" || view.Confirm != "PENDING" {
		t.Fatalf("delete batch view = %+v, want DANGEROUS/PENDING", view)
	}
	if !env.exists("trash/d.bin") {
		t.Fatal("an unconfirmed delete batch executed")
	}
}

func TestFilesWriteRoutesAbsentWhenUnwired(t *testing.T) {
	// 写 gateway 未接线:写路由不存在(404 才是诚实缺席,不是必然失败的口)。
	e := newFilesEnv(t)
	for _, path := range []string{"/api/v1/files/mkdir", "/api/v1/files/create",
		"/api/v1/files/rename", "/api/v1/files/delete", "/api/v1/files/move",
		"/api/v1/files/copy", "/api/v1/files/batch"} {
		rec := e.post(path, map[string]any{"rootId": "sp1", "path": "x"}, e.sess())
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s unwired = %d, want 404", path, rec.Code)
		}
	}
}

// TestFilesWriteTokenProbeOracleClosed 钉 naslo-a62nq:伪造 token 的探测
// 不得区分对象存在与缺席——修复前 checkWriteToken 先 StatObject 后验签,
// 「存在 → 验签失败 / 缺席 → OBJECT_GONE」两个可区分答案构成跨主体存在
// 性 oracle(StatObject 无授权判定,写面授权在其后)。修复后验签与 claims
// 绑定先于任何文件系统触碰,两路径同一 SCHEMA_INVALID;OBJECT_GONE 只回
// 答给持有合法且路径匹配 token 的调用方。
func TestFilesWriteTokenProbeOracleClosed(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	env.write(t, "exists.txt", "v1")
	for _, probe := range []string{"exists.txt", "no-such.txt"} {
		rec := env.post("/api/v1/files/rename", map[string]any{
			"rootId": "sp1", "src": probe, "dst": "renamed.txt", "objectToken": "forged-token",
		}, env.sess())
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("probe %q = %d %s, want 422 (the forged token is refused before any stat)", probe, rec.Code, rec.Body.String())
		}
		if e := decodeEnvelope(t, rec); e.Code != errs.CodeSchemaInvalid {
			t.Fatalf("probe %q: want SCHEMA_INVALID verbatim, got %+v", probe, e)
		}
	}
	if env.exists("renamed.txt") || !env.exists("exists.txt") {
		t.Fatal("a forged-token probe renamed the object")
	}
	// 对照:合法且路径匹配的 token + 对象缺席 → OBJECT_GONE 保留(持有观
	// 察证据的调用方的诚实词形)。
	token, err := env.svc.mintObjectToken("sp1", "vanished.txt",
		ObjectVersion{Dev: 1, Ino: 2, MtimeNs: 3, Size: 4}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec := env.post("/api/v1/files/rename", map[string]any{
		"rootId": "sp1", "src": "vanished.txt", "dst": "renamed.txt", "objectToken": token,
	}, env.sess())
	if rec.Code != http.StatusGone {
		t.Fatalf("vanished-object rename = %d, want 410", rec.Code)
	}
	if e := decodeEnvelope(t, rec); e.Code != errs.Code("OBJECT_GONE") {
		t.Fatalf("want OBJECT_GONE verbatim, got %+v", e)
	}
}

// TestFilesWriteTokenRevokedReadGatesStat 钉 naslo-xcvtn:读权限撤销后,
// TTL 窗口内合法 token 不得经「成功 vs OBJECT_GONE vs OBJECT_DRIFTED」
// 三分答案泄露对象存在性与版本——修复前 checkWriteToken 的 StatObject
// 先于授权判定,签发时合法的 token 在撤销后仍可分辨对象在否,之后才吃
// 域的 PERMISSION_DENIED。修复后 stat 前先过与 handleStat/handleRead
// 同款的 authorizeRead,在场/缺席两路径同一 403。
func TestFilesWriteTokenRevokedReadGatesStat(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	env.write(t, "secret.txt", "v1")
	info, id, err := env.gateway.StatObject(context.Background(), "sp1", "secret.txt")
	if err != nil {
		t.Fatal(err)
	}
	live, err := env.svc.mintObjectToken("sp1", "secret.txt",
		ObjectVersion{Dev: id.Dev, Ino: id.Ino, MtimeNs: info.MtimeNs, Size: info.Size}, false)
	if err != nil {
		t.Fatal(err)
	}
	// 缺席对象的合法 token(签发后对象被外部删除):修复前该路径答
	// OBJECT_GONE,与在场路径的成功答案共同构成存在性 oracle。
	gone, err := env.svc.mintObjectToken("sp1", "vanished.txt",
		ObjectVersion{Dev: 1, Ino: 2, MtimeNs: 3, Size: 4}, false)
	if err != nil {
		t.Fatal(err)
	}
	// 读权限撤销(refuse):TTL 窗口内 token 验签仍合法,但文件系统观察
	// 必须先过授权门。
	env.auth.refuse = true
	for _, tc := range []struct{ src, token string }{
		{"secret.txt", live},
		{"vanished.txt", gone},
	} {
		rec := env.post("/api/v1/files/rename", map[string]any{
			"rootId": "sp1", "src": tc.src, "dst": "exfil.txt", "objectToken": tc.token,
		}, env.sess())
		if rec.Code != http.StatusForbidden {
			t.Fatalf("revoked-read rename %q = %d %s, want 403 before any stat", tc.src, rec.Code, rec.Body.String())
		}
		if e := decodeEnvelope(t, rec); e.Code != errs.CodePermissionDenied {
			t.Fatalf("revoked-read rename %q: want PERMISSION_DENIED verbatim, got %+v", tc.src, e)
		}
	}
	if !env.exists("secret.txt") || env.exists("exfil.txt") {
		t.Fatal("a revoked-read probe touched the tree")
	}
}

// TestSingleShotBatchVerbsForwardIdempotencyKey — naslo-o37rq 钉测:跨根
// move/copy 的幂等键与批端点同一形状门(超长 422);同键重放接回同一
// batchUid(键不再被静默忽略)。
func TestSingleShotBatchVerbsForwardIdempotencyKey(t *testing.T) {
	e := newFilesWriteEnv(t, filesWriteAllowAll{})
	e.write(t, "a.txt", "body")
	tooLong := strings.Repeat("k", MaxIdempotencyKeyBytes+1)
	moveBody := func(src string) map[string]any {
		return map[string]any{"rootId": "sp1", "dstRootId": "sp2", "src": src, "dst": "out/" + src}
	}

	// 超长键:与批端点同一 422 形状门。
	rec := e.postWithKey("/api/v1/files/move", moveBody("a.txt"), e.sess(), tooLong)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversized key: status %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}

	// 同键两次跨根 move:第二次接回同一 batchUid(幂等重放,非重复批;
	// 修前键被静默忽略,每次铸造新批)。
	post := func() string {
		rec := e.postWithKey("/api/v1/files/move", moveBody("a.txt"), e.sess(), "idem-o37rq")
		if rec.Code != http.StatusAccepted {
			e.t.Fatalf("move: status %d body %s", rec.Code, rec.Body.String())
		}
		var view OperationView
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			e.t.Fatalf("decode: %v", err)
		}
		return view.UID
	}
	first := post()
	second := post()
	if first != second {
		t.Fatalf("same-key replay minted a second batch: %s vs %s", first, second)
	}
}
