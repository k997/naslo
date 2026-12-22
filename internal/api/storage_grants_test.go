package api

// storage_grants_test.go — Storage 授权行传输面钉测(naslo-oivm.1):
//   - 全族 admin 门:无会话 401、无角色 403(t80DenyGate 同构)、门放行
//     时动作到达域 surface、构造期 nil 门拒绝;
//   - wire 形状:授权视图(直接行 + 继承来源标注,空集是 [])、PUT 无体
//     upsert 应答库内行、DELETE 应答定位事实;
//   - typed 拒绝逐字透传(NOT_FOUND/DEPENDENCY_BLOCKED 由域裁定,本面
//     不吞不改)。
//
// 域语义(求值三形状/upsert/审计)钉在 internal/domain/storage;本文件
// 只钉传输投影与门次序。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

type fakeStorageGrantsSurface struct {
	listView  StorageGrantsView
	listErr   error
	setRow    StorageGrantView
	setErr    error
	deleteErr error

	listSpaceUID string
	setSpaceUID  string
	setSubject   string
	setActor     string
	delSpaceUID  string
	delSubject   string
	delActor     string
}

func (f *fakeStorageGrantsSurface) ListGrants(ctx context.Context, spaceUID string) (StorageGrantsView, error) {
	f.listSpaceUID = spaceUID
	return f.listView, f.listErr
}

func (f *fakeStorageGrantsSurface) SetGrant(ctx context.Context, spaceUID, subject, actor string) (StorageGrantView, error) {
	f.setSpaceUID, f.setSubject, f.setActor = spaceUID, subject, actor
	return f.setRow, f.setErr
}

func (f *fakeStorageGrantsSurface) DeleteGrant(ctx context.Context, spaceUID, subject, actor string) error {
	f.delSpaceUID, f.delSubject, f.delActor = spaceUID, subject, actor
	return f.deleteErr
}

type storageGrantsTestSession struct{ principal SessionPrincipal }

func (s storageGrantsTestSession) ResolveSession(token string, _ time.Time) (SessionPrincipal, error) {
	if token == "storage-grants-test-token" {
		return s.principal, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "session not found")
}

func newStorageGrantsTest(t *testing.T, surface *fakeStorageGrantsSurface, deny bool) *StorageSpacesService {
	t.Helper()
	svc, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:   &fakeStorageSurface{},
		Sessions:  storageGrantsTestSession{principal: SessionPrincipal{UID: "usr-op", Name: "op"}},
		Authorize: func(SessionPrincipal) error { return nil },
		Grants:    surface,
		GrantsAuthorize: func(p SessionPrincipal) error {
			if deny {
				return errs.E(errs.CodePermissionDenied,
					"storage grants: storage authorization management requires the admin role", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("storage spaces service: %v", err)
	}
	return svc
}

func grantsDo(t *testing.T, h http.Handler, method, path, session string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestStorageGrantsListWire(t *testing.T) {
	surface := &fakeStorageGrantsSurface{listView: StorageGrantsView{
		SpaceUID: "spc-1",
		Grants: []StorageGrantView{{
			SpaceUID: "spc-1", Subject: "usr-alice",
			CreatedAt: "2026-10-10T00:00:00.000Z", UpdatedAt: "2026-10-10T00:00:00.000Z",
		}},
		Inherited: []StorageGrantInheritanceView{{
			Subject: "group:media", SourceSpaceUID: "spc-parent",
			SourceSpaceName: "srv", SourceSpacePath: "/srv/export",
		}},
	}}
	svc := newStorageGrantsTest(t, surface, false)
	rec := grantsDo(t, svc.Handler(), "GET", "/api/v1/storage/spaces/spc-1/grants", "storage-grants-test-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if surface.listSpaceUID != "spc-1" {
		t.Fatalf("surface got spaceUID %q, want spc-1", surface.listSpaceUID)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"spaceUid":"spc-1"`,
		`"subject":"usr-alice"`,
		`"inherited":[{"subject":"group:media","sourceSpaceUid":"spc-parent","sourceSpaceName":"srv","sourceSpacePath":"/srv/export"}]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %s: %s", want, body)
		}
	}
}

func TestStorageGrantsEmptySetsAreArrays(t *testing.T) {
	svc := newStorageGrantsTest(t, &fakeStorageGrantsSurface{listView: StorageGrantsView{SpaceUID: "spc-1"}}, false)
	rec := grantsDo(t, svc.Handler(), "GET", "/api/v1/storage/spaces/spc-1/grants", "storage-grants-test-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"grants":[]`) || !strings.Contains(body, `"inherited":[]`) {
		t.Fatalf("empty sets must serialize as [] not null: %s", body)
	}
}

func TestStorageGrantsSetAndDeleteWire(t *testing.T) {
	surface := &fakeStorageGrantsSurface{setRow: StorageGrantView{
		SpaceUID: "spc-1", Subject: "group:media",
		CreatedAt: "2026-10-10T00:00:00.000Z", UpdatedAt: "2026-10-10T00:00:00.000Z",
	}}
	svc := newStorageGrantsTest(t, surface, false)
	h := svc.Handler()

	// PUT 无体 upsert;subject 路径段逐字透传(含 "group:" 冒号形状);
	// actor 是会话主体。
	rec := grantsDo(t, h, "PUT", "/api/v1/storage/spaces/spc-1/grants/group%3Amedia", "storage-grants-test-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("put status = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if surface.setSpaceUID != "spc-1" || surface.setSubject != "group:media" || surface.setActor != "usr-op" {
		t.Fatalf("surface got space=%q subject=%q actor=%q", surface.setSpaceUID, surface.setSubject, surface.setActor)
	}
	if !strings.Contains(rec.Body.String(), `"subject":"group:media"`) {
		t.Fatalf("put body = %s, want the stored row", rec.Body.String())
	}

	// DELETE 应答定位事实。
	rec = grantsDo(t, h, "DELETE", "/api/v1/storage/spaces/spc-1/grants/usr-alice", "storage-grants-test-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if surface.delSubject != "usr-alice" || surface.delActor != "usr-op" {
		t.Fatalf("surface got subject=%q actor=%q", surface.delSubject, surface.delActor)
	}
	if !strings.Contains(rec.Body.String(), `{"spaceUid":"spc-1","subject":"usr-alice"}`) {
		t.Fatalf("delete body = %s", rec.Body.String())
	}
}

func TestStorageGrantsTypedRefusalsPassThrough(t *testing.T) {
	svc := newStorageGrantsTest(t, &fakeStorageGrantsSurface{
		listErr:   errs.E(errs.CodeNotFound, "storage: space not found", "uid", "spc-x"),
		setErr:    errs.E(errs.CodeDependencyBlocked, "storage space spc-x carries no bound path: grants attach to an addressable space only", "uid", "spc-x"),
		deleteErr: errs.E(errs.CodeNotFound, "grant row not found", "spaceUid", "spc-x", "subject", "usr-alice"),
	}, false)
	h := svc.Handler()

	rec := grantsDo(t, h, "GET", "/api/v1/storage/spaces/spc-x/grants", "storage-grants-test-token")
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("list status = %d, want %d", rec.Code, errs.CodeNotFound.HTTPStatus())
	}
	rec = grantsDo(t, h, "PUT", "/api/v1/storage/spaces/spc-x/grants/usr-alice", "storage-grants-test-token")
	if rec.Code != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("put status = %d, want %d", rec.Code, errs.CodeDependencyBlocked.HTTPStatus())
	}
	rec = grantsDo(t, h, "DELETE", "/api/v1/storage/spaces/spc-x/grants/usr-alice", "storage-grants-test-token")
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("delete status = %d, want %d", rec.Code, errs.CodeNotFound.HTTPStatus())
	}
}

// 全族 admin 门:无会话 401 先于一切;有会话无角色 403 逐字(信封形状
// 与 cmd/nasd 装配闭包一致)。
func TestStorageGrantsAdminGate(t *testing.T) {
	surface := &fakeStorageGrantsSurface{}
	svc := newStorageGrantsTest(t, surface, true)
	h := svc.Handler()

	rec := grantsDo(t, h, "GET", "/api/v1/storage/spaces/spc-1/grants", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no-session status = %d, want 401", rec.Code)
	}
	rec = grantsDo(t, h, "GET", "/api/v1/storage/spaces/spc-1/grants", "storage-grants-test-token")
	t80AssertVerbatim403(t, rec, "storage grants: storage authorization management requires the admin role")
	rec = grantsDo(t, h, "PUT", "/api/v1/storage/spaces/spc-1/grants/usr-alice", "storage-grants-test-token")
	t80AssertVerbatim403(t, rec, "storage grants: storage authorization management requires the admin role")
	rec = grantsDo(t, h, "DELETE", "/api/v1/storage/spaces/spc-1/grants/usr-alice", "storage-grants-test-token")
	t80AssertVerbatim403(t, rec, "storage grants: storage authorization management requires the admin role")
	// 门拒绝时动作不到域 surface。
	if surface.listSpaceUID != "" || surface.setSpaceUID != "" || surface.delSpaceUID != "" {
		t.Fatal("denied requests must never reach the domain surface")
	}
}

// 注入门缺失即构造拒绝(fail-open 禁止,quota/migration 同款:授权面
// 注入时 GrantsAuthorize 必填;面缺席 = 路由缺席,不谎称存在)。
func TestStorageGrantsNilGateRefused(t *testing.T) {
	if _, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:   &fakeStorageSurface{},
		Sessions:  storageGrantsTestSession{},
		Authorize: func(SessionPrincipal) error { return nil },
		Grants:    &fakeStorageGrantsSurface{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("grants surface without gate: err = %v, want typed INTERNAL", err)
	}
}
