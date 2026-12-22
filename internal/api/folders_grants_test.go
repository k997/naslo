package api

// folders_grants_test.go — 文件夹级授权覆盖传输面钉测(naslo-0fohz;
// storage_grants_test.go 同族形状,roots.go 既有 grants 家族同款门序):
//   - 全族 admin 门:无会话 401、非 admin 403、门拒绝时动作不到域 surface;
//   - wire 形状:清单空集是 []、POST 201 应答库内行(subject 路径段含
//     "group:" 冒号形状逐字透传)、DELETE 204;
//   - typed 拒绝逐字透传(NOT_FOUND/DEPENDENCY_BLOCKED/SCHEMA_INVALID 由
//     域裁定,本面不吞不改);
//   - 形状门:subject/access 缺席本面 422;DENY 词形透传到域(词汇二值
//     的裁定单点在域,本面不预判)。
//
// 域语义(upsert/墓碑/组展开/admin 恒 RW)钉在 internal/domain/storage;
// Manager sharing 家族维持 404 的 pin 在 sharing_test.go(不受本族影响)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// grants 是 foldersStubSurface 的授权覆盖腿(逐动词记账;字段定义在
// folders_test.go 的替身结构上)。
func (s *foldersStubSurface) ListFolderGrants(_ context.Context, rootUID, folderUID string) ([]FolderGrantView, error) {
	s.grants.listCalls = append(s.grants.listCalls, rootUID+"/"+folderUID)
	if s.grants.listErr != nil {
		return nil, s.grants.listErr
	}
	return s.grants.listRows, nil
}

func (s *foldersStubSurface) GrantFolder(_ context.Context, actor, rootUID, folderUID, subject, access string) (FolderGrantView, error) {
	s.grants.grantCalls = append(s.grants.grantCalls, actor+"/"+rootUID+"/"+folderUID+"/"+subject+"/"+access)
	if s.grants.grantErr != nil {
		return FolderGrantView{}, s.grants.grantErr
	}
	return s.grants.grantRow, nil
}

func (s *foldersStubSurface) RevokeFolder(_ context.Context, actor, rootUID, folderUID, subject string) error {
	s.grants.revokeCalls = append(s.grants.revokeCalls, actor+"/"+rootUID+"/"+folderUID+"/"+subject)
	return s.grants.revokeErr
}

// foldersGrantsDo 是带体请求的驱动(doFolders 不带体;授权族需要体)。
func foldersGrantsDo(t *testing.T, h http.Handler, method, path, body, session string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestFolderGrantsListWire(t *testing.T) {
	surface := &foldersStubSurface{}
	surface.grants.listRows = []FolderGrantView{{
		UID: "spc-1", FolderUID: "shf-1", Subject: "usr-alice", Access: "RO",
		CreatedAt: "2026-11-12T00:00:00.000Z", UpdatedAt: "2026-11-12T00:00:00.000Z",
	}}
	h := newFoldersService(t, surface).Handler()

	rec := foldersGrantsDo(t, h, http.MethodGet, "/api/v1/roots/spc-1/folders/shf-1/grants", "", "folders-admin")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if len(surface.grants.listCalls) != 1 || surface.grants.listCalls[0] != "spc-1/shf-1" {
		t.Fatalf("surface got %v, want spc-1/shf-1", surface.grants.listCalls)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"grants":[`,
		`"uid":"spc-1"`,
		`"folderUid":"shf-1"`,
		`"subject":"usr-alice"`,
		`"access":"RO"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %s: %s", want, body)
		}
	}

	// 空集是 [] 不是 null(roots grants 家族同一 wire 纪律)。
	rec = foldersGrantsDo(t, newFoldersService(t, &foldersStubSurface{}).Handler(),
		http.MethodGet, "/api/v1/roots/spc-1/folders/shf-1/grants", "", "folders-admin")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"grants":[]`) {
		t.Fatalf("empty list = %d %s, want 200 with grants:[]", rec.Code, rec.Body.String())
	}
}

func TestFolderGrantsSetAndRevokeWire(t *testing.T) {
	surface := &foldersStubSurface{}
	surface.grants.grantRow = FolderGrantView{
		UID: "spc-1", FolderUID: "shf-1", Subject: "group:media", Access: "RO",
		CreatedAt: "2026-11-12T00:00:00.000Z", UpdatedAt: "2026-11-12T00:00:00.000Z",
	}
	h := newFoldersService(t, surface).Handler()

	// 形状门先行:无体请求 422 且不到域。
	rec := foldersGrantsDo(t, h, http.MethodPost, "/api/v1/roots/spc-1/folders/shf-1/grants", "", "folders-admin")
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("empty body = %d %s, want the shape refusal", rec.Code, rec.Body.String())
	}
	if len(surface.grants.grantCalls) != 0 {
		t.Fatalf("refused body reached the domain: %v", surface.grants.grantCalls)
	}

	// POST {subject, access} → 201 + 库内行;subject 路径段的 "group:" 冒
	// 号形状逐字透传;actor 是会话主体。
	rec = foldersGrantsDo(t, h, http.MethodPost, "/api/v1/roots/spc-1/folders/shf-1/grants",
		`{"subject":"group:media","access":"RO"}`, "folders-admin")
	if rec.Code != http.StatusCreated {
		t.Fatalf("grant status = %d body=%s, want 201", rec.Code, rec.Body.String())
	}
	if len(surface.grants.grantCalls) != 1 || surface.grants.grantCalls[0] != "u-admin/spc-1/shf-1/group:media/RO" {
		t.Fatalf("surface got %v", surface.grants.grantCalls)
	}
	if !strings.Contains(rec.Body.String(), `"subject":"group:media"`) || !strings.Contains(rec.Body.String(), `"access":"RO"`) {
		t.Fatalf("grant body = %s, want the stored row", rec.Body.String())
	}

	// DELETE → 204;路径段 %3A 解码回 "group:"。
	rec = foldersGrantsDo(t, h, http.MethodDelete, "/api/v1/roots/spc-1/folders/shf-1/grants/group%3Amedia", "", "folders-admin")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke status = %d body=%s, want 204", rec.Code, rec.Body.String())
	}
	if len(surface.grants.revokeCalls) != 1 || surface.grants.revokeCalls[0] != "u-admin/spc-1/shf-1/group:media" {
		t.Fatalf("surface got %v", surface.grants.revokeCalls)
	}
}

func TestFolderGrantsTypedRefusalsPassThrough(t *testing.T) {
	surface := &foldersStubSurface{}
	surface.grants.listErr = errs.E(errs.CodeNotFound, "folders: folder shf-1 does not belong to root spc-x", "folderUid", "rootUid")
	surface.grants.grantErr = errs.E(errs.CodeDependencyBlocked, "shared folder shf-1 is deleted (tombstone in place)")
	surface.grants.revokeErr = errs.E(errs.CodeNotFound, "folder grant row not found")
	h := newFoldersService(t, surface).Handler()

	rec := foldersGrantsDo(t, h, http.MethodPost, "/api/v1/roots/spc-x/folders/shf-1/grants",
		`{"subject":"usr-alice","access":"RO"}`, "folders-admin")
	if rec.Code != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("grant on tombstone = %d, want %d", rec.Code, errs.CodeDependencyBlocked.HTTPStatus())
	}
	rec = foldersGrantsDo(t, h, http.MethodDelete, "/api/v1/roots/spc-x/folders/shf-1/grants/usr-alice", "", "folders-admin")
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("revoke missing row = %d, want %d", rec.Code, errs.CodeNotFound.HTTPStatus())
	}
	rec = foldersGrantsDo(t, h, http.MethodGet, "/api/v1/roots/spc-x/folders/shf-1/grants", "", "folders-admin")
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("list with refused folder = %d, want %d", rec.Code, errs.CodeNotFound.HTTPStatus())
	}
}

// 全族 admin 门:无会话 401 先于一切;非 admin 403;门拒绝时动作不到域。
func TestFolderGrantsAdminGate(t *testing.T) {
	surface := &foldersStubSurface{}
	h := newFoldersService(t, surface).Handler()

	rec := foldersGrantsDo(t, h, http.MethodGet, "/api/v1/roots/spc-1/folders/shf-1/grants", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no-session status = %d, want 401", rec.Code)
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/roots/spc-1/folders/shf-1/grants"},
		{http.MethodPost, "/api/v1/roots/spc-1/folders/shf-1/grants"},
		{http.MethodDelete, "/api/v1/roots/spc-1/folders/shf-1/grants/usr-alice"},
	} {
		rec := foldersGrantsDo(t, h, tc.method, tc.path, `{"subject":"usr-alice","access":"RO"}`, "folders-user")
		t80AssertVerbatim403(t, rec, "folders: admin role required")
	}
	if len(surface.grants.grantCalls)+len(surface.grants.revokeCalls)+len(surface.grants.listCalls) != 0 {
		t.Fatal("denied requests must never reach the domain surface")
	}
}

// 形状门:subject/access 缺席在本面 422;DENY 词形透传到域(词汇二值裁
// 决的裁定单点在域,DENY 在域入口 typed 422,本面不预判)。
func TestFolderGrantsShapeGate(t *testing.T) {
	surface := &foldersStubSurface{}
	h := newFoldersService(t, surface).Handler()

	for _, body := range []string{
		`{"subject":"usr-alice"}`,
		`{"access":"RO"}`,
		`{}`,
	} {
		rec := foldersGrantsDo(t, h, http.MethodPost, "/api/v1/roots/spc-1/folders/shf-1/grants", body, "folders-admin")
		if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
			t.Fatalf("body %s = %d, want the shape refusal", body, rec.Code)
		}
	}
	if len(surface.grants.grantCalls) != 0 {
		t.Fatalf("shape-refused bodies reached the domain: %v", surface.grants.grantCalls)
	}
	// DENY 词形透传到域(域裁定 422;stub 回 422 形)。
	surface.grants.grantErr = errs.E(errs.CodeSchemaInvalid, `folder grant access must be "RW" or "RO"`)
	rec := foldersGrantsDo(t, h, http.MethodPost, "/api/v1/roots/spc-1/folders/shf-1/grants",
		`{"subject":"usr-alice","access":"DENY"}`, "folders-admin")
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() || !strings.Contains(rec.Body.String(), "SCHEMA_INVALID") {
		t.Fatalf("DENY grant = %d %s, want the domain's typed vocabulary refusal", rec.Code, rec.Body.String())
	}
	if len(surface.grants.grantCalls) != 1 {
		t.Fatalf("DENY must be adjudicated by the domain, got %d calls", len(surface.grants.grantCalls))
	}
}
