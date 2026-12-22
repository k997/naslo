package assembly

// tus 真域竖切(naslo-ntf1 修前红):NewUploadsRouter 挂真 UploadGatewayAdapter
// (真 files.UploadService,克隆控制库 + 临时根)——API 层 tusFakeGateway 钉不到
// 的桥接↔域 digest 契约在这里现形:tus 无逐块 digest 头,桥接必须自己喂给域
// 一个与 body 一致的 64-hex digest;空 digest 在域 Chunk 的词形门必拒。
// 生产装配(cmd/nasd/wiring.go:1494)正是这个组合,本测就是那条链的最小拷贝。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/testutil"
)

// tusMapRoots 是装配层竖切的最小 RootResolver(单根;与 files 域测试的
// mapRootResolver 同姿势,域内测试类型不导出,此处自带)。
type tusMapRoots map[string]string

func (r tusMapRoots) RootPath(ctx context.Context, rootID string) (string, error) {
	if p, ok := r[rootID]; ok {
		return p, nil
	}
	return "", errs.E(errs.CodeNotFound, "assembly tus vertical: unknown root")
}

func (r tusMapRoots) RootPaths(ctx context.Context) (map[string]string, error) {
	return r, nil
}

// tusAllowAll 是竖切的最小授权桩:本测只钉桥接↔域的 wire 契约,授权门
// 另有域测与 api 钉测。
type tusAllowAll struct{}

func (tusAllowAll) Authorize(ctx context.Context, principal, action, rootID, rel string) error {
	return nil
}

func (tusAllowAll) AuthorizeRoot(ctx context.Context, principal, action, rootID string) error {
	return nil
}

// tusStubSessions 把任意 cookie 解析为同一会话主体(与 identity_audit_test
// 的 stubAdminSessions 同姿势)。
type tusStubSessions struct{}

func (tusStubSessions) ResolveSession(rawToken string, now time.Time) (api.SessionPrincipal, error) {
	return api.SessionPrincipal{UID: "u-tus", Name: "tus"}, nil
}

// TestTusVerticalRealDomainPatchPublishes 走完整 tus 流:creation(声明长度 +
// rootId/path/sha256 元数据)→ PATCH 整个文件 → 同请求内发布;发布结果以
// 目标根上真实出现的文件字节为准(业务实际结果优先于接口返回值)。
func TestTusVerticalRealDomainPatchPublishes(t *testing.T) {
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	svc, err := files.NewUploadServiceOn(db, files.UploadConfig{
		Roots:      tusMapRoots{"spc-test": root},
		Authorizer: tusAllowAll{},
	})
	if err != nil {
		t.Fatalf("NewUploadServiceOn: %v", err)
	}
	router, err := api.NewUploadsRouter(api.UploadDeps{
		Gateway:  UploadGatewayAdapter{Svc: svc},
		Sessions: tusStubSessions{},
	})
	if err != nil {
		t.Fatalf("NewUploadsRouter: %v", err)
	}

	body := []byte("hello naslo")
	sum := sha256.Sum256(body)
	digest := hex.EncodeToString(sum[:])
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

	create := httptest.NewRequest(http.MethodPost, "/api/v1/uploads/", nil)
	create.Header.Set("Cookie", api.SessionCookieName+"=stub-tus-session")
	create.Header.Set("Tus-Resumable", "1.0.0")
	create.Header.Set("Upload-Length", "11")
	create.Header.Set("Upload-Metadata",
		"rootId "+b64("spc-test")+",path "+b64("hello.txt")+",sha256 "+b64(digest))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, create)
	if rec.Code != http.StatusCreated {
		t.Fatalf("tus creation status = %d body=%q (want 201)", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if loc == "" {
		t.Fatalf("tus creation did not answer a Location header")
	}

	patch := httptest.NewRequest(http.MethodPatch, loc, bytes.NewReader(body))
	patch.Header.Set("Cookie", api.SessionCookieName+"=stub-tus-session")
	patch.Header.Set("Tus-Resumable", "1.0.0")
	patch.Header.Set("Upload-Offset", "0")
	patch.Header.Set("Content-Type", "application/offset+octet-stream")
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, patch)
	if rec2.Code != http.StatusNoContent {
		t.Fatalf("tus PATCH status = %d body=%q (want 204; the chunk bridge must hand the domain a 64-hex digest)",
			rec2.Code, rec2.Body.String())
	}

	// 业务结果:发布的文件在目标根上以声明字节出现。
	published, err := os.ReadFile(filepath.Join(root, "hello.txt"))
	if err != nil {
		t.Fatalf("published file missing after a complete tus flow: %v", err)
	}
	if !bytes.Equal(published, body) {
		t.Fatalf("published bytes = %q, want %q", published, body)
	}
}
