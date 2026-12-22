package api

// storage_spaces 拓扑投影面钉测(naslo-d3z.6):路由缺席语义(nil = 不
// 挂载,不谎称存在)/会话门先于一切/投影逐字(空集是 [] 不是 null)/
// typed 透传。关系与聚合语义在 internal/domain/storage 的 space_topology
// 纯函数钉死;本面只钉传输形状。

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// fakeTopologySurface 是 SpaceTopologySurface 替身:回放视图或 typed 错误。
type fakeTopologySurface struct {
	calls int
	view  StorageSpaceTopologyView
	err   error
}

func (f *fakeTopologySurface) Topology(_ context.Context) (StorageSpaceTopologyView, error) {
	f.calls++
	if f.err != nil {
		return StorageSpaceTopologyView{}, f.err
	}
	return f.view, nil
}

func newTopologySpacesTest(t *testing.T, topo SpaceTopologySurface) (*httptest.Server, *http.Client) {
	t.Helper()
	svc, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:   &fakeStorageSurface{},
		Sessions:  storageSpacesTestSession{principal: SessionPrincipal{UID: "usr-1", Name: "admin"}},
		Authorize: func(SessionPrincipal) error { return nil },
		Topology:  topo,
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	server := httptest.NewServer(svc.Handler())
	t.Cleanup(server.Close)
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(server.URL)
	jar.SetCookies(u, []*http.Cookie{{Name: SessionCookieName, Value: "storage-test-token"}})
	return server, &http.Client{Jar: jar}
}

func topologyGet(t *testing.T, client *http.Client, url string) (*http.Response, string) {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("get %s: %v", url, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, string(raw)
}

// 未装配 Topology surface:拓扑路由不存在(404),既有路由照常。
func TestTopologyRoutesAbsentWithoutSurface(t *testing.T) {
	server, _, _ := newStorageSpacesTest(t)
	bare := &http.Client{}
	resp, body := topologyGet(t, bare, server.URL+"/api/v1/storage/topology")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unmounted topology route: status = %d, want 404 (面缺席,不谎称存在), body %s",
			resp.StatusCode, body)
	}
}

func TestTopologyGuardRequiresSession(t *testing.T) {
	server, _ := newTopologySpacesTest(t, &fakeTopologySurface{})
	// 无 cookie 客户端:会话门答 401 typed 信封,先于一切形状/语义。
	bare := &http.Client{}
	resp, body := topologyGet(t, bare, server.URL+"/api/v1/storage/topology")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated topology: status = %d, want 401, body %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"code":"UNAUTHORIZED"`) {
		t.Fatalf("body = %s, want typed UNAUTHORIZED envelope", body)
	}
}

func TestTopologyProjectionVerbatim(t *testing.T) {
	topo := &fakeTopologySurface{view: StorageSpaceTopologyView{
		Spaces: []StorageSpaceTopologyEntryView{
			{SpaceUID: "spc-a", Relations: []StorageSpaceRelationView{
				{OtherSpaceUID: "spc-b", Kind: "CARRIES"},
				{OtherSpaceUID: "spc-b", Kind: "SHARED_BACKEND_FS"},
			}},
			{SpaceUID: "spc-b", Relations: []StorageSpaceRelationView{
				{OtherSpaceUID: "spc-a", Kind: "NESTED_UNDER"},
				{OtherSpaceUID: "spc-a", Kind: "SHARED_BACKEND_FS"},
			}},
			{SpaceUID: "spc-c"}, // Relations nil → 必须落成 []
		},
		Aggregate: StorageCapacityAggregateView{
			BackendFSCount: 1,
			Groups: []StorageBackendFSCapacityView{
				{FsUUID: "uuid-x", SpaceUIDs: []string{"spc-a", "spc-b"}, BytesTotal: 1000, Observed: true},
				{FsUUID: "uuid-z", SpaceUIDs: []string{"spc-c"}, BytesTotal: 0, Observed: false},
			},
			TotalBytes:    1000,
			UnobservedFS:  1,
			UnboundSpaces: 0,
		},
	}}
	server, client := newTopologySpacesTest(t, topo)

	resp, body := topologyGet(t, client, server.URL+"/api/v1/storage/topology")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200, body %s", resp.StatusCode, body)
	}
	if topo.calls != 1 {
		t.Fatalf("surface calls = %d, want 1", topo.calls)
	}
	// 关系词表逐字上屏(wire 不改写 token)。
	for _, token := range []string{`"kind":"CARRIES"`, `"kind":"NESTED_UNDER"`, `"kind":"SHARED_BACKEND_FS"`} {
		if !strings.Contains(body, token) {
			t.Fatalf("body = %s, want %s verbatim", body, token)
		}
	}
	// 去重容量事实逐字:总数 1000(同组不重复累加),未观察组如实
	// observed:false(不冒充 0 也不隐瞒 bytesTotal 字段位)。
	if !strings.Contains(body, `"totalBytes":1000`) || !strings.Contains(body, `"unobservedFs":1`) {
		t.Fatalf("body = %s, want deduped aggregate facts", body)
	}
	if !strings.Contains(body, `"observed":false`) {
		t.Fatalf("body = %s, want unobserved group declared", body)
	}
	// 空集是 [] 不是 null:无关系空间的关系位、空集语义。
	if !strings.Contains(body, `"spaceUid":"spc-c","relations":[]`) {
		t.Fatalf("body = %s, want nil relations rendered as []", body)
	}
}

func TestTopologyEmptyProjectionIsHonestEmpty(t *testing.T) {
	topo := &fakeTopologySurface{}
	server, client := newTopologySpacesTest(t, topo)
	resp, body := topologyGet(t, client, server.URL+"/api/v1/storage/topology")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	// 零值视图:spaces/groups/relations 三层都落 [] 不是 null。
	if !strings.Contains(body, `"spaces":[]`) || !strings.Contains(body, `"groups":[]`) {
		t.Fatalf("body = %s, want empty slices rendered as []", body)
	}
}

func TestTopologyErrorPassthrough(t *testing.T) {
	topo := &fakeTopologySurface{err: errs.E(errs.CodeInternal, "topology read failed")}
	server, client := newTopologySpacesTest(t, topo)
	resp, body := topologyGet(t, client, server.URL+"/api/v1/storage/topology")
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (typed passthrough)", resp.StatusCode)
	}
	if !strings.Contains(body, `"code":"INTERNAL"`) {
		t.Fatalf("body = %s, want typed envelope", body)
	}
}

func TestTopologyMethodNotAllowed(t *testing.T) {
	server, client := newTopologySpacesTest(t, &fakeTopologySurface{})
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/storage/topology",
		strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("post topology: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("post topology: status = %d, want 405 (方法+路径模式,未注册方法一律 405)", resp.StatusCode)
	}
}
