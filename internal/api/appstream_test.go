package api

// appstream_test.go — 在途流撤销联动缝的 api 层钉测(naslo-hy2a)。
// 装配级行为(真 SessionStore/真 OnRevoke/到期)在 cmd/nasd 钉;本文件钉
// api 缝本身:
//   - 流式路由(thumbnail/original/video/resources)在字节拷贝前登记,
//     注册表按持久化哈希/主体取消即断流,未匹配流写完;
//   - 流结束(自然完成或被取消)后注销(注销后再取消无人命中);
//   - Streams 与 TokenHash 成对门:注册表在场而哈希缺席 = 构造失败
//     (fail-closed;不打标的面撤销拆不到流,events.go TokenHash 同裁决);
//   - Streams 缺席(隔离测试装配)= 不登记,行为与既有逐请求会话门一致。
// 哈希函数在本文件用可辨的测试投影(缝注入;真词 auth.TokenHashHex 在
// cmd/nasd 生产装配测试用真词)。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/appstream"
	"naslo/internal/errs"
)

type stubAppstreamResolver struct {
	mu       sync.Mutex
	rawToUID map[string]string
}

func (s *stubAppstreamResolver) ResolveSession(raw string, _ time.Time) (SessionPrincipal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	uid, ok := s.rawToUID[raw]
	if !ok {
		return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "appstream test: unknown session")
	}
	return SessionPrincipal{UID: uid, Name: "u-" + uid}, nil
}

// blockingStreamBackend 是两面的公共假后端:写头-阻塞-按取消/放行收尾。
// 嵌入接口补全其余方法零值(本测试只命中流式路由,嵌入值恒 nil)。
type blockingStreamBackend struct {
	MediaBackend
	PhotosBackend
	mu    sync.Mutex
	flows map[string]*asFlow
}

type asFlow struct {
	started   chan struct{}
	release   chan struct{}
	cancelled chan struct{}
	ctxErr    error
}

func newBlockingStreamBackend() *blockingStreamBackend {
	return &blockingStreamBackend{flows: make(map[string]*asFlow)}
}

func (b *blockingStreamBackend) flow(key string) *asFlow {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.flows[key] == nil {
		b.flows[key] = &asFlow{started: make(chan struct{}), release: make(chan struct{}), cancelled: make(chan struct{})}
	}
	return b.flows[key]
}

func (f *asFlow) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "head")
	w.(http.Flusher).Flush()
	close(f.started)
	select {
	case <-r.Context().Done():
		f.ctxErr = r.Context().Err()
		close(f.cancelled)
	case <-f.release:
		_, _ = io.WriteString(w, "tail")
	}
}

func (b *blockingStreamBackend) ServeMediaResource(w http.ResponseWriter, r *http.Request, authZ MediaAuth, ticket string) error {
	b.flow("m:"+authZ.SessionID).serve(w, r)
	return nil
}

func (b *blockingStreamBackend) ServePhotosThumbnail(w http.ResponseWriter, r *http.Request, authZ PhotosAuth, assetID, size string) error {
	b.flow("p-thumb:"+authZ.SessionID).serve(w, r)
	return nil
}

func (b *blockingStreamBackend) ServePhotosOriginal(w http.ResponseWriter, r *http.Request, authZ PhotosAuth, assetID string) error {
	b.flow("p-orig:"+authZ.SessionID).serve(w, r)
	return nil
}

func (b *blockingStreamBackend) ServePhotosVideo(w http.ResponseWriter, r *http.Request, authZ PhotosAuth, assetID string) error {
	b.flow("p-video:"+authZ.SessionID).serve(w, r)
	return nil
}

// hashTestForm 是测试哈希投影:持久化词形 = "hash:"+raw(与原始 token 可辨)。
func hashTestForm(raw string) string { return "hash:" + raw }

func newAppstreamWorld(t *testing.T, registry *appstream.Registry) (*blockingStreamBackend, *httptest.Server, *httptest.Server) {
	t.Helper()
	backend := newBlockingStreamBackend()
	sessions := &stubAppstreamResolver{rawToUID: map[string]string{"sess-a": "uid-a", "sess-b": "uid-b"}}
	mediaSvc, err := NewMediaService(MediaDeps{
		Backend:      backend,
		Sessions:     sessions,
		Authorize:    func(context.Context, string) error { return nil },
		AuthorizeUse: func(context.Context, string) error { return nil },
		Streams:      registry,
		TokenHash:    hashTestForm,
	})
	if err != nil {
		t.Fatalf("media service: %v", err)
	}
	photosSvc, err := NewPhotosService(PhotosDeps{
		Backend:      backend,
		Sessions:     sessions,
		Authorize:    func(context.Context, string) error { return nil },
		AuthorizeUse: func(context.Context, string) error { return nil },
		Streams:      registry,
		TokenHash:    hashTestForm,
	})
	if err != nil {
		t.Fatalf("photos service: %v", err)
	}
	mediaSrv := httptest.NewServer(mediaSvc.Handler())
	photosSrv := httptest.NewServer(photosSvc.Handler())
	t.Cleanup(mediaSrv.Close)
	t.Cleanup(photosSrv.Close)
	return backend, mediaSrv, photosSrv
}

// startAppstreamStream 起一条在途流,返回读余量的通道("tail" = 放行完成,
// "" = 被取消切断)。
func startAppstreamStream(t *testing.T, srv *httptest.Server, rawSession, target string) <-chan string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+target, nil)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: rawSession})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	tail := make(chan string, 1)
	go func() {
		defer cancel()
		h := make([]byte, 4)
		if _, err := io.ReadFull(resp.Body, h); err != nil {
			t.Errorf("read head: %v", err)
			return
		}
		rest, _ := io.ReadAll(resp.Body)
		tail <- string(rest)
	}()
	return tail
}

func expectTail(t *testing.T, tail <-chan string, within time.Duration, want string, what string) {
	t.Helper()
	select {
	case got := <-tail:
		if got != want {
			t.Fatalf("%s tail = %q, want %q", what, got, want)
		}
	case <-time.After(within):
		t.Fatalf("%s response never ended", what)
	}
}

func TestAppstreamMediaCancelByHash(t *testing.T) {
	registry := appstream.NewRegistry()
	backend, mediaSrv, _ := newAppstreamWorld(t, registry)
	ta := startAppstreamStream(t, mediaSrv, "sess-a", "/api/media/resources/t")
	tb := startAppstreamStream(t, mediaSrv, "sess-b", "/api/media/resources/t")

	// 单会话撤销词 = 持久化哈希:只切 sess-a 的流。
	if n := registry.CancelSession(hashTestForm("sess-a")); n != 1 {
		t.Fatalf("CancelSession(hash a) = %d, want 1", n)
	}
	expectTail(t, ta, 5*time.Second, "", "revoked media stream")
	select {
	case tail := <-tb:
		t.Fatalf("unrelated media stream ended prematurely: %q", tail)
	case <-time.After(500 * time.Millisecond):
	}
	close(backend.flow("m:sess-b").release)
	expectTail(t, tb, 5*time.Second, "tail", "surviving media stream")
}

func TestAppstreamPhotosAllRoutesRegistered(t *testing.T) {
	registry := appstream.NewRegistry()
	backend, _, photosSrv := newAppstreamWorld(t, registry)
	for _, route := range []string{
		"/api/photos/assets/" + photosTestAssetID + "/thumbnail",
		"/api/photos/assets/" + photosTestAssetID + "/original",
		"/api/photos/assets/" + photosTestAssetID + "/video",
	} {
		ta := startAppstreamStream(t, photosSrv, "sess-a", route)
		if n := registry.CancelSession(hashTestForm("sess-a")); n != 1 {
			t.Fatalf("%s: CancelSession = %d, want 1 (route not registered?)", route, n)
		}
		expectTail(t, ta, 5*time.Second, "", route+" after revocation")
	}
	_ = backend
}

func TestAppstreamCancelByPrincipalAndUnregisterAfterCompletion(t *testing.T) {
	registry := appstream.NewRegistry()
	backend, mediaSrv, photosSrv := newAppstreamWorld(t, registry)
	ta := startAppstreamStream(t, mediaSrv, "sess-a", "/api/media/resources/t")
	tb := startAppstreamStream(t, photosSrv, "sess-b", "/api/photos/assets/"+photosTestAssetID+"/original")

	// 主体全撤词 = 空哈希分支的 CancelPrincipal:uid-a 只有一处流。
	if n := registry.CancelPrincipal("uid-a"); n != 1 {
		t.Fatalf("CancelPrincipal(uid-a) = %d, want 1", n)
	}
	expectTail(t, ta, 5*time.Second, "", "media stream of revoked principal")
	select {
	case tail := <-tb:
		t.Fatalf("other principal's photos stream ended prematurely: %q", tail)
	case <-time.After(500 * time.Millisecond):
	}
	// 自然完成路径:放行后注销,注册表无残留(再取消无人命中)。
	close(backend.flow("p-orig:sess-b").release)
	expectTail(t, tb, 5*time.Second, "tail", "photos stream completing naturally")
	if n := registry.CancelSession(hashTestForm("sess-b")); n != 0 {
		t.Fatalf("CancelSession after natural completion = %d, want 0 (unregister missing)", n)
	}
}

func TestAppstreamPairingGateFailsConstruction(t *testing.T) {
	registry := appstream.NewRegistry()
	_, mediaErr := NewMediaService(MediaDeps{
		Backend:      newBlockingStreamBackend(),
		Sessions:     &stubAppstreamResolver{rawToUID: map[string]string{"s": "u"}},
		Authorize:    func(context.Context, string) error { return nil },
		AuthorizeUse: func(context.Context, string) error { return nil },
		Streams:      registry,
		// TokenHash 缺席:流登记了也拆不到,构造必须拒绝。
	})
	if mediaErr == nil || !strings.Contains(mediaErr.Error(), "token-hash") {
		t.Fatalf("media accepted a registry without token-hash: %v", mediaErr)
	}
	_, photosErr := NewPhotosService(PhotosDeps{
		Backend:      newBlockingStreamBackend(),
		Sessions:     &stubAppstreamResolver{rawToUID: map[string]string{"s": "u"}},
		Authorize:    func(context.Context, string) error { return nil },
		AuthorizeUse: func(context.Context, string) error { return nil },
		Streams:      registry,
	})
	if photosErr == nil || !strings.Contains(photosErr.Error(), "token-hash") {
		t.Fatalf("photos accepted a registry without token-hash: %v", photosErr)
	}
}

func TestAppstreamNilRegistryKeepsLegacyBehavior(t *testing.T) {
	// 面未接撤销联动(隔离测试装配):流照常服务、无注册路径、不 panic。
	backend, mediaSrv, photosSrv := newAppstreamWorld(t, nil)
	ta := startAppstreamStream(t, mediaSrv, "sess-a", "/api/media/resources/t")
	tb := startAppstreamStream(t, photosSrv, "sess-a", "/api/photos/assets/"+photosTestAssetID+"/original")
	close(backend.flow("m:sess-a").release)
	close(backend.flow("p-orig:sess-a").release)
	expectTail(t, ta, 5*time.Second, "tail", "media stream without registry")
	expectTail(t, tb, 5*time.Second, "tail", "photos stream without registry")
}
