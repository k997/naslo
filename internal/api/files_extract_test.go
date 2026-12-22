//go:build linux

package api

// files_extract_test.go — Files 归档解压 HTTP 面钉测(naslo-d9x.9)。钉的形状:
//   - gateway 未接线 → 路由不存在(无能力不显示入口,不是必然失败的口);
//   - 会话门 / 根注册面与读面同款(401 / 404 形状);
//   - 真 zip 字节走真域 ExtractService(filesPreviewRealEngineSurface 同款
//     竖切:适配器 + 真域在同一测试里跑通,不 mock 解压语义);
//   - 恶意样例的 typed 拒绝逐字透传(zip-slip → 403 ARCHIVE_ESCAPE 信封);
//   - 缺 path/destDir 的传输侧形状拒绝。

import (
	"archive/zip"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/domain/files"
	"naslo/internal/errs"
)

// filesExtractAllowAll is the visible allow-all choice (the domain refuses a
// nil Authorizer at construction — the test's allow is explicit, never a
// default).
type filesExtractAllowAll struct{}

func (filesExtractAllowAll) Authorize(_ context.Context, _ string, _ string, rootID, _ string) error {
	if rootID != "sp1" {
		return errs.E(errs.CodePermissionDenied, "files-extract-test: root is not authorized")
	}
	return nil
}

func (filesExtractAllowAll) AuthorizeRoot(_ context.Context, _ string, _ string, rootID string) error {
	return filesExtractAllowAll{}.Authorize(context.Background(), "", "", rootID, "")
}

type filesExtractRoots map[string]string

func (r filesExtractRoots) RootPath(_ context.Context, rootID string) (string, error) {
	path, ok := r[rootID]
	if !ok {
		return "", errs.E(errs.CodeNotFound, "files-extract-test: root not found")
	}
	return path, nil
}

func (r filesExtractRoots) RootPaths(context.Context) (map[string]string, error) {
	return map[string]string(r), nil
}

// filesExtractGatewayAdapter maps the domain extraction face onto the api
// gateway port (the same shape the cmd assembly will install).
type filesExtractGatewayAdapter struct{ svc *files.ExtractService }

func (a filesExtractGatewayAdapter) Extract(ctx context.Context, principal, rootID, archiveRel, destRootID, destDir string) (FilesExtractResult, error) {
	res, err := a.svc.Extract(ctx, files.ExtractRequest{
		Principal: principal, RootID: rootID, ArchiveRel: archiveRel,
		DestRootID: destRootID, DestDirRel: destDir,
	})
	out := FilesExtractResult{
		UID: res.UID, State: res.State, Total: res.Total, Done: res.Done,
		Failed: res.Failed, Unresolved: res.Unresolved,
		FailuresTruncated: res.FailuresTruncated, Errors: res.Errors,
	}
	for _, f := range res.Failures {
		out.Failures = append(out.Failures, FilesExtractFailure{Entry: f.Entry, Code: f.Code, Reason: f.Reason})
	}
	if err != nil {
		// 部分结果随 typed 拒绝带过(与 contentcore 装配适配器同形状,
		// naslo-nro6f):预检腿零值照旧零值,中断腿的已落地成员可观察。
		return out, err
	}
	return out, nil
}

// newFilesExtractEnv is newFilesEnv with the extract gateway wired to the
// REAL domain ExtractService over the same temp view root.
func newFilesExtractEnv(t *testing.T) *filesEnv {
	t.Helper()
	e := newFilesEnv(t)
	svc, err := files.NewExtractService(filesExtractRoots{"sp1": e.dir}, filesExtractAllowAll{}, files.ExtractConfig{})
	if err != nil {
		t.Fatalf("files.NewExtractService: %v", err)
	}
	e.svc.extract = filesExtractGatewayAdapter{svc: svc}
	e.handler = e.svc.Handler()
	return e
}

// writeZip seeds a REAL zip archive inside the view root (test-side path
// write: the fixture, not the data plane).
func (e *filesEnv) writeZip(t *testing.T, rel string, members map[string]string) {
	t.Helper()
	p := filepath.Join(e.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range members {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFilesExtractRouteAbsentWithoutGateway(t *testing.T) {
	e := newFilesEnv(t) // no ExtractGateway wired
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "src.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unwired extract route = %d, want the mux's 404 (route must not exist)", rec.Code)
	}
}

func TestFilesExtractSessionAndRootGates(t *testing.T) {
	e := newFilesExtractEnv(t)
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "src.zip", "destDir": "dest"}, "")
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec).Code != errs.CodeUnauthorized {
		t.Fatalf("unauthenticated extract = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
	rec = e.post("/api/v1/files/extract",
		map[string]any{"rootId": "ghost", "path": "src.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusForbidden || decodeEnvelope(t, rec).Code != errs.CodePermissionDenied {
		t.Fatalf("unregistered root = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
	rec = e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeSchemaInvalid {
		t.Fatalf("missing path = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
	rec = e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "src.zip"}, e.sess())
	if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeSchemaInvalid {
		t.Fatalf("missing destDir = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
}

func TestFilesExtractHappyPathOverRealDomain(t *testing.T) {
	e := newFilesExtractEnv(t)
	e.write(t, "dest/.keep", "")
	e.writeZip(t, "src.zip", map[string]string{
		"docs/readme.md": "# hello",
		"top.bin":        "top",
	})
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "src.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("extract = %d %s", rec.Code, rec.Body.String())
	}
	var res FilesExtractResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.State != "SUCCEEDED" || res.Done != 2 || res.Failed != 0 {
		t.Fatalf("wanted SUCCEEDED/2 done, got %+v", res)
	}
	b, err := os.ReadFile(filepath.Join(e.dir, "dest", "docs", "readme.md"))
	if err != nil || string(b) != "# hello" {
		t.Fatalf("landed member wrong: %q err=%v", b, err)
	}
}

// 恶意样例走 HTTP:域的 ARCHIVE_ESCAPE 逐字透传成 403 信封,树零效果。
func TestFilesExtractZipSlipVerbatim(t *testing.T) {
	e := newFilesExtractEnv(t)
	e.write(t, "dest/.keep", "")
	e.writeZip(t, "src.zip", map[string]string{"../../evil.txt": "slipped"})
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "src.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusForbidden {
		t.Fatalf("zip-slip = %d %s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != errs.Code("ARCHIVE_ESCAPE") {
		t.Fatalf("wanted ARCHIVE_ESCAPE verbatim, got %+v", env)
	}
	if _, err := os.Lstat(filepath.Join(e.dir, "evil.txt")); err == nil {
		t.Fatal("zip-slip wrote outside the destination scope")
	}
	if _, err := os.Lstat(filepath.Join(e.dir, "dest", "evil.txt")); err == nil {
		t.Fatal("zip-slip wrote inside the destination scope")
	}
}

// 域 typed 拒绝逐字透传:把目录当归档源答 UNSUPPORTED(读面
// non-regular 拒绝轴),传输层不改写任何拒绝码。
func TestFilesExtractRefusalsPassThroughVerbatim(t *testing.T) {
	e := newFilesExtractEnv(t)
	e.write(t, "dest/.keep", "")
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "dest", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeUnsupported {
		t.Fatalf("directory-as-archive = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
}
