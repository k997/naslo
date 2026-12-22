package api

// folders_test.go — 共享目录事实面的钉测(naslo-cztn Phase 2;roots_test
// 同模式):构造期 fail-closed、门序(401 未登录/403 非 admin)、If-Match
// 形状门(428)、typed 拒绝透传、surface 直通投影。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

type foldersStubSessions struct{}

func (foldersStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	switch rawToken {
	case "folders-admin":
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	case "folders-user":
		return SessionPrincipal{UID: "u-alice", Name: "alice"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "folders: invalid session")
}

// foldersStubSurface 逐动词记账的替身(typed 拒绝逐字透传)。
type foldersStubSurface struct {
	created []string
	updated []string
	deleted []string
	// grants 是文件夹级授权覆盖腿的记账与注入(folders_grants_test.go;
	// naslo-0fohz)。
	grants struct {
		listRows    []FolderGrantView
		listErr     error
		grantRow    FolderGrantView
		grantErr    error
		revokeErr   error
		grantCalls  []string
		revokeCalls []string
		listCalls   []string
	}
}

func (s *foldersStubSurface) ListRootFolders(_ context.Context, rootUID string) ([]FolderView, error) {
	if rootUID == "spc-missing" {
		return nil, errs.E(errs.CodeNotFound, "folders: the referenced directory resource does not exist")
	}
	return []FolderView{{UID: "shf-1", RootUID: rootUID, Name: "Documents", Path: "documents", EntityVersion: 3}}, nil
}

func (s *foldersStubSurface) CreateRootFolder(_ context.Context, actor, rootUID string, req FolderCreateRequest) (FolderView, error) {
	s.created = append(s.created, actor+"/"+rootUID+"/"+req.Name+"/"+req.Path+"/"+
		fmt.Sprintf("%t/%t/%t", req.ReadOnly, req.ProtocolHidden, req.UIHidden))
	if strings.Contains(req.Path, "..") {
		return FolderView{}, errs.E(errs.CodeSchemaInvalid, "folders: stub refuses the path")
	}
	return FolderView{UID: "shf-2", RootUID: rootUID, Name: req.Name, Path: req.Path,
		ReadOnly: req.ReadOnly, ProtocolHidden: req.ProtocolHidden, UIHidden: req.UIHidden,
		EntityVersion: 1}, nil
}

func (s *foldersStubSurface) UpdateRootFolder(_ context.Context, actor, rootUID, folderUID string, req FolderUpdateRequest, expectedVersion int64) (FolderView, error) {
	s.updated = append(s.updated, actor+"/"+rootUID+"/"+folderUID+"/"+req.Name+"/"+req.Path+"/"+
		fmt.Sprintf("%t/%t/%t", req.ReadOnly, req.ProtocolHidden, req.UIHidden)+"/v"+strconv.FormatInt(expectedVersion, 10))
	if folderUID == "shf-tombstoned" {
		return FolderView{}, errs.E(errs.CodeDependencyBlocked,
			"folders: folder shf-tombstoned is a tombstone; updates cannot cross the CAS into it")
	}
	if expectedVersion != 3 {
		return FolderView{}, errs.E(errs.CodeVersionConflict,
			"folders: stale entity version", "current", "3")
	}
	return FolderView{UID: folderUID, RootUID: rootUID, Name: req.Name, Path: req.Path,
		ReadOnly: req.ReadOnly, ProtocolHidden: req.ProtocolHidden, UIHidden: req.UIHidden,
		EntityVersion: expectedVersion + 1}, nil
}

func (s *foldersStubSurface) DeleteRootFolder(_ context.Context, actor, rootUID, folderUID string, expectedVersion int64) error {
	s.deleted = append(s.deleted, actor+"/"+rootUID+"/"+folderUID+"/v"+string(rune('0'+expectedVersion)))
	if folderUID == "shf-indexed" {
		return errs.E(errs.CodeDependencyBlocked,
			"folders: folder shf-indexed has an enabled content index policy; disable indexing before deleting")
	}
	return nil
}

func newFoldersService(t *testing.T, surface RootsFoldersSurface) *RootsFoldersService {
	t.Helper()
	svc, err := NewRootsFoldersService(RootsFoldersDeps{
		Surface:  surface,
		Sessions: foldersStubSessions{},
		Authorize: func(p SessionPrincipal) error {
			if p.UID != "u-admin" {
				return errs.E(errs.CodePermissionDenied, "folders: admin role required", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// doFolders 是带会话 cookie 的请求驱动。
func doFolders(h http.Handler, method, path, session string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(""))
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRootsFoldersConstructionFailClosed(t *testing.T) {
	deps := RootsFoldersDeps{Surface: &foldersStubSurface{}, Sessions: foldersStubSessions{}, Authorize: func(SessionPrincipal) error { return nil }}
	if _, err := NewRootsFoldersService(RootsFoldersDeps{Sessions: deps.Sessions, Authorize: deps.Authorize}); err == nil {
		t.Fatal("missing surface must refuse")
	}
	if _, err := NewRootsFoldersService(RootsFoldersDeps{Surface: deps.Surface, Authorize: deps.Authorize}); err == nil {
		t.Fatal("missing sessions must refuse")
	}
	if _, err := NewRootsFoldersService(RootsFoldersDeps{Surface: deps.Surface, Sessions: deps.Sessions}); err == nil {
		t.Fatal("missing authorize must refuse")
	}
}

func TestRootsFoldersGateOrder(t *testing.T) {
	h := newFoldersService(t, &foldersStubSurface{}).Handler()
	// 未登录 401(先认证)。
	if rec := doFolders(h, http.MethodGet, "/api/v1/roots/spc-1/folders", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list = %d, want 401", rec.Code)
	}
	// 非 admin 403(后授权)。
	if rec := doFolders(h, http.MethodGet, "/api/v1/roots/spc-1/folders", "folders-user"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin list = %d, want 403", rec.Code)
	}
	// admin 200 + 投影直通。
	rec := doFolders(h, http.MethodGet, "/api/v1/roots/spc-1/folders", "folders-admin")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "shf-1") {
		t.Fatalf("admin list = %d body %s", rec.Code, rec.Body.String())
	}
	// typed NOT_FOUND 透传(未知 root)。
	recMissing := doFolders(h, http.MethodGet, "/api/v1/roots/spc-missing/folders", "folders-admin")
	if recMissing.Code != http.StatusNotFound || !strings.Contains(recMissing.Body.String(), "NOT_FOUND") {
		t.Fatalf("missing root = %d body %s, want typed 404", recMissing.Code, recMissing.Body.String())
	}
}

func TestRootsFoldersCreateAndDelete(t *testing.T) {
	surface := &foldersStubSurface{}
	h := newFoldersService(t, surface).Handler()

	// 创建:admin 201,投影直通。
	req := httptest.NewRequest(http.MethodPost, "/api/v1/roots/spc-1/folders",
		strings.NewReader(`{"name":"Photos","path":"photos","readOnly":true,"protocolHidden":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "folders-admin"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "shf-2") {
		t.Fatalf("create = %d body %s", rec.Code, rec.Body.String())
	}
	if len(surface.created) != 1 || surface.created[0] != "u-admin/spc-1/Photos/photos/true/true/false" {
		t.Fatalf("surface calls: %v", surface.created)
	}
	if !strings.Contains(rec.Body.String(), `"readOnly":true`) ||
		!strings.Contains(rec.Body.String(), `"protocolHidden":true`) {
		t.Fatalf("create must project the product bits verbatim: %s", rec.Body.String())
	}
	// 形状缺字段 422。
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/roots/spc-1/folders",
		strings.NewReader(`{"name":"x"}`))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "folders-admin"})
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("partial create body = %d, want 422", recBad.Code)
	}

	// 删除:If-Match 缺席 428;在场 204 且动词携带版本;阻塞透传 409。
	del := func(path, ifMatch string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodDelete, path, nil)
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "folders-admin"})
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := del("/api/v1/roots/spc-1/folders/shf-1", ""); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("delete without If-Match = %d, want 428", rec.Code)
	}
	if rec := del("/api/v1/roots/spc-1/folders/shf-1", "3"); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d body %s", rec.Code, rec.Body.String())
	}
	if len(surface.deleted) != 1 || surface.deleted[0] != "u-admin/spc-1/shf-1/v3" {
		t.Fatalf("delete surface calls: %v", surface.deleted)
	}
	if rec := del("/api/v1/roots/spc-1/folders/shf-indexed", "1"); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "DEPENDENCY_BLOCKED") {
		t.Fatalf("blocked delete = %d body %s, want typed 409", rec.Code, rec.Body.String())
	}
}

// TestRootsFoldersUpdate 钉 PUT 更新腿(naslo-rmmf):If-Match 形状门
// (428)、全量替换投影、版本冲突与墓碑 typed 透传。
func TestRootsFoldersUpdate(t *testing.T) {
	surface := &foldersStubSurface{}
	h := newFoldersService(t, surface).Handler()

	put := func(body, ifMatch string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/roots/spc-1/folders/shf-1",
			strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "folders-admin"})
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	// If-Match 缺席 428(先读再改的形状门,与 delete 同门)。
	if rec := put(`{"name":"N","path":"p"}`, ""); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("update without If-Match = %d, want 428", rec.Code)
	}
	// admin 200 + 产品位三元组直通 + surface 记账(版本随动词)。
	rec := put(`{"name":"Photos","path":"media","readOnly":true,"uiHidden":true}`, "3")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"readOnly":true`) ||
		!strings.Contains(rec.Body.String(), `"uiHidden":true`) {
		t.Fatalf("update = %d body %s", rec.Code, rec.Body.String())
	}
	if len(surface.updated) != 1 || surface.updated[0] != "u-admin/spc-1/shf-1/Photos/media/true/false/true/v3" {
		t.Fatalf("update surface calls: %v", surface.updated)
	}
	// 形状缺字段 422。
	if rec := put(`{"name":"x"}`, "3"); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("partial update body = %d, want 422", rec.Code)
	}
	// 版本冲突 typed 透传(409 族)。
	if rec := put(`{"name":"N","path":"p"}`, "2"); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "RESOURCE_VERSION_CONFLICT") {
		t.Fatalf("stale update = %d body %s, want typed conflict", rec.Code, rec.Body.String())
	}
	// 墓碑更新 typed 透传(墓碑冻结,更新不能穿过 CAS 触及它)。
	reqTomb := httptest.NewRequest(http.MethodPut, "/api/v1/roots/spc-1/folders/shf-tombstoned",
		strings.NewReader(`{"name":"N","path":"p"}`))
	reqTomb.Header.Set("Content-Type", "application/json")
	reqTomb.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "folders-admin"})
	reqTomb.Header.Set("If-Match", "3")
	recTomb := httptest.NewRecorder()
	h.ServeHTTP(recTomb, reqTomb)
	if recTomb.Code != http.StatusConflict ||
		!strings.Contains(recTomb.Body.String(), "DEPENDENCY_BLOCKED") {
		t.Fatalf("tombstoned update = %d body %s, want typed 409", recTomb.Code, recTomb.Body.String())
	}
}
