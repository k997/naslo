package api

// apps_volumes_test.go — 数据映射面的门钉测与透传钉测(naslo-0g55d):
// List/挂载确认是会话读面(普通会话 200,不触 admin 门);Add/Remove 是
// 管理写面(admin 门先于请求形状;403 时 surface 零调用);域 typed 拒绝
// 逐字透传;wire 形状逐字段钉(surface 收到的请求与客户端发的逐字一致)。

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"naslo/internal/errs"
)

func TestAppsVolumeGates(t *testing.T) {
	authorizeCalls := 0
	svc, lifecycle, _ := uhasApps(t, &authorizeCalls)
	h := svc.Handler()

	// 管理写面:admin 门先于请求形状(缺席/畸形 body 不抢先 422/428)。
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/v1/apps/app-1/volumes", "{"},
		{http.MethodPost, "/api/v1/apps/app-1/volumes", `{"unexpected":true}`},
		{http.MethodDelete, "/api/v1/apps/app-1/volumes/appvol-1", ""},
	} {
		rec := uhasDo(t, h, tc.method, tc.path, tc.body, "", true)
		uhasAssertDenied(t, rec)
	}
	if authorizeCalls != 3 {
		t.Fatalf("authorizer calls = %d, want 3 denied authenticated writes", authorizeCalls)
	}
	if len(lifecycle.addVolumeCalls)+len(lifecycle.removeVolumeCalls) != 0 {
		t.Fatalf("denied volume writes reached lifecycle surface: add=%v remove=%v",
			lifecycle.addVolumeCalls, lifecycle.removeVolumeCalls)
	}

	// 会话读面:普通会话 200,authorizer 零调用(应用详情可读,§7)。
	for _, path := range []string{
		"/api/v1/apps/app-1/volumes",
		"/api/v1/apps/app-1/mounts",
	} {
		rec := uhasDo(t, h, http.MethodGet, path, "", "", true)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s under denied admin gate = %d body=%s, want 200", path, rec.Code, rec.Body.String())
		}
	}
	if authorizeCalls != 3 {
		t.Fatalf("session-only reads reached authorizer: calls=%d, want unchanged 3", authorizeCalls)
	}
	if len(lifecycle.listVolumesCalls) != 1 || len(lifecycle.observeMountsCalls) != 1 {
		t.Fatalf("session-only reads did not reach surfaces: list=%v mounts=%v",
			lifecycle.listVolumesCalls, lifecycle.observeMountsCalls)
	}

	// 匿名请求 401(会话门先于一切)。
	if rec := uhasDo(t, h, http.MethodGet, "/api/v1/apps/app-1/volumes", "", "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous list = %d, want 401", rec.Code)
	}
}

func TestAppsVolumeCRUDPassthrough(t *testing.T) {
	lifecycle := &appsStubLifecycle{
		mappings: []AppDataMappingView{{
			UID: "appvol-1", Target: "/data", RefKind: "Space", RefUID: "spc-a",
			RefPath: "app/data", CreatedAt: "2026-11-20T08:00:00Z",
		}},
		mountsView: AppVolumeMountsView{
			UID: "app-1",
			Mounts: []AppContainerMountsView{{
				Container: "nas-abc_web-1",
				Mounts: []AppContainerMountView{{
					Type: "bind", Source: "/srv/spaces/disk-a/app/data",
					Destination: "/data", RW: true,
				}},
			}},
			Check: []AppVolumeMountCheckView{{
				VolumeUID: "appvol-1", Target: "/data", Mounted: true,
				ObservedSource: "/srv/spaces/disk-a/app/data",
			}},
		},
	}
	srv := newAppsServer(t, lifecycle)

	// List:清单逐字投影。
	rec := appsDo(t, srv, http.MethodGet, "/api/v1/apps/app-1/volumes", appsTestSession, "", "")
	if rec.StatusCode != http.StatusOK {
		t.Fatalf("list = %d body=%s", rec.StatusCode, appsReadAll(t, rec))
	}
	wantBody := `{"uid":"app-1","mappings":[{"uid":"appvol-1","target":"/data","refKind":"Space","refUid":"spc-a","refPath":"app/data","createdAt":"2026-11-20T08:00:00Z"}]}`
	if got := appsReadAll(t, rec); got != wantBody {
		t.Fatalf("list body = %s, want %s", got, wantBody)
	}

	// Add:请求体逐字下沉 surface;应答是落定行。
	body := `{"target":"/data","refKind":"Space","refUid":"spc-a","refPath":"app/data"}`
	rec = appsDo(t, srv, http.MethodPost, "/api/v1/apps/app-1/volumes", appsTestSession, "", body)
	if rec.StatusCode != http.StatusOK {
		t.Fatalf("add = %d body=%s", rec.StatusCode, appsReadAll(t, rec))
	}
	if len(lifecycle.addVolumeCalls) != 1 {
		t.Fatalf("add calls = %d, want 1", len(lifecycle.addVolumeCalls))
	}
	call := lifecycle.addVolumeCalls[0]
	if call.actor != "u-admin" || call.uid != "app-1" ||
		call.req.Target != "/data" || call.req.RefKind != "Space" ||
		call.req.RefUID != "spc-a" || call.req.RefPath != "app/data" {
		t.Fatalf("add call = %+v", call)
	}

	// Remove:204,surface 收到 (actor, uid, volumeUid) 逐字。
	rec = appsDo(t, srv, http.MethodDelete, "/api/v1/apps/app-1/volumes/appvol-9", appsTestSession, "", "")
	if rec.StatusCode != http.StatusNoContent {
		t.Fatalf("remove = %d body=%s, want 204", rec.StatusCode, appsReadAll(t, rec))
	}
	if len(lifecycle.removeVolumeCalls) != 1 || lifecycle.removeVolumeCalls[0].volumeUID != "appvol-9" {
		t.Fatalf("remove calls = %+v", lifecycle.removeVolumeCalls)
	}

	// Mounts:双源收据逐字投影。
	rec = appsDo(t, srv, http.MethodGet, "/api/v1/apps/app-1/mounts", appsTestSession, "", "")
	if rec.StatusCode != http.StatusOK {
		t.Fatalf("mounts = %d body=%s", rec.StatusCode, appsReadAll(t, rec))
	}
	wantMounts := `{"uid":"app-1","mounts":[{"container":"nas-abc_web-1","mounts":[{"type":"bind","source":"/srv/spaces/disk-a/app/data","destination":"/data","rw":true}]}],"check":[{"volumeUid":"appvol-1","target":"/data","mounted":true,"observedSource":"/srv/spaces/disk-a/app/data"}]}`
	if got := appsReadAll(t, rec); got != wantMounts {
		t.Fatalf("mounts body = %s, want %s", got, wantMounts)
	}
}

func TestAppsVolumeTypedRefusalsPassThrough(t *testing.T) {
	notFound := errs.E(errs.CodeNotFound, "referenced storage space does not exist", "refUid", "spc-none")
	schema := errs.E(errs.CodeSchemaInvalid, "the observation leg degraded (scripted)", "verb", "mounts")

	lifecycle := &appsStubLifecycle{
		addVolumeF:     notFound,
		removeVolumeF:  notFound,
		listVolumesF:   notFound,
		observeMountsF: schema,
	}
	srv := newAppsServer(t, lifecycle)

	cases := []struct {
		method, path, body string
		want               errs.Code
	}{
		{http.MethodPost, "/api/v1/apps/app-1/volumes", `{"target":"/data","refKind":"Space","refUid":"spc-none"}`, errs.CodeNotFound},
		{http.MethodDelete, "/api/v1/apps/app-1/volumes/appvol-1", "", errs.CodeNotFound},
		{http.MethodGet, "/api/v1/apps/app-none/volumes", "", errs.CodeNotFound},
		{http.MethodGet, "/api/v1/apps/app-1/mounts", "", errs.CodeSchemaInvalid},
	}
	for _, tc := range cases {
		rec := appsDo(t, srv, tc.method, tc.path, appsTestSession, "", tc.body)
		if rec.StatusCode != tc.want.HTTPStatus() {
			t.Fatalf("%s %s = %d body=%s, want %d", tc.method, tc.path, rec.StatusCode, appsReadAll(t, rec), tc.want.HTTPStatus())
		}
		var env appsEnvelope
		if err := json.Unmarshal([]byte(appsReadAll(t, rec)), &env); err != nil {
			t.Fatalf("%s %s envelope: %v", tc.method, tc.path, err)
		}
		if env.Error.Code != string(tc.want) {
			t.Fatalf("%s %s envelope code = %s, want %s", tc.method, tc.path, env.Error.Code, tc.want)
		}
	}
}

func appsReadAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return string(b)
}
