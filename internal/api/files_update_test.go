//go:build linux

package api

// files_update_test.go — 条件覆盖写面的 HTTP 钉测(naslo-98xy)。钉的形状:
//   - 真域 Service 经适配器走 HTTP(与写面钉测同款竖切,不 mock 写语义);
//   - 200 应答携带更新后对象的新版本证据(objectToken/强 ETag/mtime),
//     与 read 面的 ETag 逐字一致(同一版本 tuple 的两个投影);
//   - objectToken 前置条件:漂移 → 409 RESOURCE_VERSION_CONFLICT 零效应,
//     过期 → 410 OBJECT_TOKEN_EXPIRED,异对象 → OBJECT_DRIFTED;
//   - 形状拒绝:content 字段缺席 422;目录目标 422;无会话 401;
//     不可寻址根 404(不泄露存在性)。

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// updateBody 是 /files/update 的请求体助手(content 走标准 base64,与
// encoding/json 的 []byte 解码词形一致)。
func updateBody(rootID, path, token, content string) map[string]any {
	body := map[string]any{
		"rootId":  rootID,
		"path":    path,
		"content": base64.StdEncoding.EncodeToString([]byte(content)),
	}
	if token != "" {
		body["objectToken"] = token
	}
	return body
}

func statToken(t *testing.T, env *filesWriteEnv, path string) (string, string) {
	t.Helper()
	rec := env.post("/api/v1/files/stat", map[string]any{"rootId": "sp1", "path": path}, env.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("stat %s = %d %s", path, rec.Code, rec.Body.String())
	}
	var res filesStatResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("stat decode: %v", err)
	}
	return res.ObjectToken, res.ModTime
}

func TestFilesUpdateEndpointReplacesContent(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	if err := os.WriteFile(filepath.Join(env.dir, "note.md"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	token, _ := statToken(t, env, "note.md")

	rec := env.post("/api/v1/files/update", updateBody("sp1", "note.md", token, "v2 edited"), env.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
	var res filesUpdateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("update decode: %v", err)
	}
	if res.Path != "note.md" || res.Size != int64(len("v2 edited")) {
		t.Fatalf("unexpected update result: %+v", res)
	}
	if got, err := os.ReadFile(filepath.Join(env.dir, "note.md")); err != nil || string(got) != "v2 edited" {
		t.Fatalf("content on disk = %q err=%v", got, err)
	}
	// 新版本证据是活证据:新 objectToken 过 stat 复验(未被拒绝),
	// 新 ETag 与 read 面对同一对象的强 ETag 逐字一致。
	rec = env.post("/api/v1/files/stat", map[string]any{"rootId": "sp1", "path": "note.md", "objectToken": res.ObjectToken}, env.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("stat with minted token = %d %s", rec.Code, rec.Body.String())
	}
	rec = env.post("/api/v1/files/read", map[string]any{"rootId": "sp1", "path": "note.md"}, env.sess())
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != res.ETag {
		t.Fatalf("read ETag = %q, update ETag = %q (status %d)",
			rec.Header().Get("ETag"), res.ETag, rec.Code)
	}
	if res.ModTime == "" {
		t.Fatal("update response carried no mtime")
	}
	if _, err := time.Parse(time.RFC3339Nano, res.ModTime); err != nil {
		t.Fatalf("modTime is not RFC3339: %q", res.ModTime)
	}
}

func TestFilesUpdateConditionalConflictIsZeroEffect(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	if err := os.WriteFile(filepath.Join(env.dir, "doc.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	stale, _ := statToken(t, env, "doc.txt")
	// 编辑器打开期间文件被外部改写:旧版本前置条件必须 typed 拒绝。
	if err := os.WriteFile(filepath.Join(env.dir, "doc.txt"), []byte("v2 external"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := env.post("/api/v1/files/update", updateBody("sp1", "doc.txt", stale, "my edit"), env.sess())
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale update = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if got, _ := os.ReadFile(filepath.Join(env.dir, "doc.txt")); string(got) != "v2 external" {
		t.Fatalf("the refused update disturbed the file: %q", got)
	}
}

func TestFilesUpdateTokenRefusals(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	if err := os.WriteFile(filepath.Join(env.dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.dir, "b.txt"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	tokenA, _ := statToken(t, env, "a.txt")
	tokenB, _ := statToken(t, env, "b.txt")

	// 异对象的 token:观察与目标不符 → OBJECT_DRIFTED,零效果。
	rec := env.post("/api/v1/files/update", updateBody("sp1", "a.txt", tokenB, "z"), env.sess())
	if rec.Code != http.StatusGone {
		t.Fatalf("cross-object token = %d %s, want 410", rec.Code, rec.Body.String())
	}
	if got, _ := os.ReadFile(filepath.Join(env.dir, "a.txt")); string(got) != "x" {
		t.Fatalf("cross-object update disturbed the file: %q", got)
	}
	// 过期 token:观察有效期(默认 10 分钟)之外的引用 → OBJECT_TOKEN_EXPIRED。
	env.clock.advance(11 * time.Minute)
	rec = env.post("/api/v1/files/update", updateBody("sp1", "a.txt", tokenA, "z"), env.sess())
	if rec.Code != http.StatusGone {
		t.Fatalf("expired token = %d %s, want 410", rec.Code, rec.Body.String())
	}
	var errBody struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil || errBody.Error.Code != string(CodeObjectTokenExpired) {
		t.Fatalf("expired token code = %s (%v)", errBody.Error.Code, err)
	}
}

func TestFilesUpdateSchemaRefusals(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	if err := os.MkdirAll(filepath.Join(env.dir, "adir"), 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		body map[string]any
		want int
	}{
		{"content field absent", map[string]any{"rootId": "sp1", "path": "adir"}, http.StatusUnprocessableEntity},
		{"root itself", updateBody("sp1", "", "", "x"), http.StatusUnprocessableEntity},
		{"directory target", updateBody("sp1", "adir", "", "x"), http.StatusUnprocessableEntity},
		{"missing object", updateBody("sp1", "ghost.txt", "", "x"), http.StatusNotFound},
		{"virtual aggregate root", updateBody(FilesVirtualRootID, "a.txt", "", "x"), http.StatusForbidden},
		{"unaddressable root", updateBody("sp-nope", "a.txt", "", "x"), http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := env.post("/api/v1/files/update", tc.body, env.sess())
			if rec.Code != tc.want {
				t.Fatalf("update = %d %s, want %d", rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
	// 无会话:401 先于任何效果(结构性会话门)。
	rec := env.post("/api/v1/files/update", updateBody("sp1", "adir", "", "x"), "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated update = %d, want 401", rec.Code)
	}
}

func TestFilesUpdateRouteAbsentWhenUnwired(t *testing.T) {
	env := newFilesWriteEnv(t, filesWriteAllowAll{})
	svc, err := NewFilesService(FilesDeps{
		Gateway:        env.gateway,
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{entries: []FilesRootEntry{{ID: "sp1", Name: "Storage 1"}}},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Now:            env.clock.Now,
		Preview:        env.preview,
		ReadAuthorizer: env.auth,
		// WriteGateway 未接线:整族写路由(含 update)不存在。
	})
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	data, err := json.Marshal(updateBody("sp1", "a.txt", "", "x"))
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", "/api/v1/files/update", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: env.sess()})
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unwired update route = %d, want 404", rec.Code)
	}
}
