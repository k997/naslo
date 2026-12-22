package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// photosBackendFake 是 PhotosBackend 的假实现(路由契约钉测用;装配层
// 的真实现是 internal/integrations/immich 服务面的适配,随客户端面票收口)。
type photosBackendFake struct {
	buckets          []PhotosTimelineBucketView
	bucket           PhotosTimelineBucketView
	asset            PhotosAssetView
	album            PhotosAlbumView
	albums           []PhotosAlbumView
	person           PhotosPersonView
	people           []PhotosPersonView
	memories         []PhotosMemoryView
	markers          []PhotosMapMarkerView
	library          PhotosLibraryView
	libs             []PhotosLibraryView
	scan             PhotosScanState
	search           []PhotosAssetView
	searchNextCursor string
	check            PhotosUploadCheckResult
	upload           PhotosUploadResult

	lastAuth       PhotosAuth
	lastTimeBucket string
	lastFilter     PhotosTimelineFilter
	lastAssetID    string
	lastThumbSize  string
	lastCheck      PhotosUploadCheckRequest
	lastUpload     struct {
		meta        PhotosUploadMeta
		contentType string
		body        string
	}
	lastAssetsUpdate struct {
		ids []string
		u   PhotosAssetUpdate
	}
	lastAssetUpdate struct {
		id string
		u  PhotosAssetUpdate
	}
	lastAssetsTrash []string
	lastCreateAlbum struct{ name, description string }
	lastAlbumPatch  struct {
		id                string
		name, description *string
	}
	lastAlbumID     string
	lastPersonID    string
	lastLibDeleteID string
	lastAlbumAssets struct {
		id       string
		assetIDs []string
		remove   bool
	}
	lastAlbumShare   struct{ id, userID, role string }
	lastAlbumUnshare struct{ id, userID string }
	shareUsers       []PhotosAlbumShareUserView
	assetResults     []PhotosAlbumAssetResultView
	shareStatus      string
	lastSearch       PhotosSearchFilter
	lastLibCreate    PhotosLibraryCreate
	lastLibPatch     struct {
		id  string
		req PhotosLibraryUpdate
	}
	lastScanID       string
	lastTrashRestore []string
	streamErr        error
	mutationErr      error
}

type recordingPhotosChangedPublisher struct {
	calls int
}

func (p *recordingPhotosChangedPublisher) PublishPhotosChanged() {
	p.calls++
}

func (f *photosBackendFake) PhotosTimelineBuckets(ctx context.Context, auth PhotosAuth, filter PhotosTimelineFilter) ([]PhotosTimelineBucketView, error) {
	f.lastAuth, f.lastFilter = auth, filter
	return f.buckets, nil
}

func (f *photosBackendFake) PhotosTimelineBucket(ctx context.Context, auth PhotosAuth, timeBucket string, filter PhotosTimelineFilter) (PhotosTimelineBucketView, error) {
	f.lastAuth, f.lastTimeBucket, f.lastFilter = auth, timeBucket, filter
	return f.bucket, nil
}

func (f *photosBackendFake) PhotosAsset(ctx context.Context, auth PhotosAuth, assetID string) (PhotosAssetView, error) {
	f.lastAuth, f.lastAssetID = auth, assetID
	return f.asset, nil
}

func (f *photosBackendFake) ServePhotosThumbnail(w http.ResponseWriter, r *http.Request, auth PhotosAuth, assetID, size string) error {
	f.lastAuth, f.lastAssetID, f.lastThumbSize = auth, assetID, size
	if f.streamErr != nil {
		return f.streamErr
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write([]byte("thumbbytes"))
	return nil
}

func (f *photosBackendFake) ServePhotosOriginal(w http.ResponseWriter, r *http.Request, auth PhotosAuth, assetID string) error {
	f.lastAuth, f.lastAssetID = auth, assetID
	if f.streamErr != nil {
		return f.streamErr
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("originalbytes"))
	return nil
}

func (f *photosBackendFake) ServePhotosVideo(w http.ResponseWriter, r *http.Request, auth PhotosAuth, assetID string) error {
	f.lastAuth, f.lastAssetID = auth, assetID
	if f.streamErr != nil {
		return f.streamErr
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write([]byte("videochunk"))
	return nil
}

func (f *photosBackendFake) PhotosUpdateAssets(ctx context.Context, auth PhotosAuth, assetIDs []string, u PhotosAssetUpdate) error {
	f.lastAuth = auth
	f.lastAssetsUpdate.ids, f.lastAssetsUpdate.u = assetIDs, u
	return f.mutationErr
}

func (f *photosBackendFake) PhotosUpdateAsset(ctx context.Context, auth PhotosAuth, assetID string, u PhotosAssetUpdate) (PhotosAssetView, error) {
	f.lastAuth = auth
	f.lastAssetUpdate.id, f.lastAssetUpdate.u = assetID, u
	return f.asset, f.mutationErr
}

func (f *photosBackendFake) PhotosTrashAssets(ctx context.Context, auth PhotosAuth, assetIDs []string) error {
	f.lastAuth = auth
	f.lastAssetsTrash = assetIDs
	return f.mutationErr
}

func (f *photosBackendFake) PhotosUploadCheck(ctx context.Context, auth PhotosAuth, req PhotosUploadCheckRequest) (PhotosUploadCheckResult, error) {
	f.lastAuth, f.lastCheck = auth, req
	return f.check, nil
}

func (f *photosBackendFake) PhotosUpload(ctx context.Context, auth PhotosAuth, meta PhotosUploadMeta, contentType string, body io.Reader) (PhotosUploadResult, error) {
	f.lastAuth, f.lastUpload.meta, f.lastUpload.contentType = auth, meta, contentType
	raw, _ := io.ReadAll(body)
	f.lastUpload.body = string(raw)
	return f.upload, f.mutationErr
}

func (f *photosBackendFake) PhotosAlbums(ctx context.Context, auth PhotosAuth) ([]PhotosAlbumView, error) {
	return f.albums, nil
}

func (f *photosBackendFake) PhotosCreateAlbum(ctx context.Context, auth PhotosAuth, name, description string) (PhotosAlbumView, error) {
	f.lastCreateAlbum.name, f.lastCreateAlbum.description = name, description
	return PhotosAlbumView{ID: "album-1", Name: name, Description: description}, f.mutationErr
}

func (f *photosBackendFake) PhotosAlbum(ctx context.Context, auth PhotosAuth, albumID string) (PhotosAlbumView, error) {
	f.lastAlbumID = albumID
	return f.album, nil
}

func (f *photosBackendFake) PhotosUpdateAlbum(ctx context.Context, auth PhotosAuth, albumID string, name, description *string) (PhotosAlbumView, error) {
	f.lastAlbumPatch.id, f.lastAlbumPatch.name, f.lastAlbumPatch.description = albumID, name, description
	return PhotosAlbumView{ID: albumID}, f.mutationErr
}

func (f *photosBackendFake) PhotosDeleteAlbum(ctx context.Context, auth PhotosAuth, albumID string) error {
	f.lastAlbumID = albumID
	return f.mutationErr
}

func (f *photosBackendFake) PhotosAddAlbumAssets(ctx context.Context, auth PhotosAuth, albumID string, assetIDs []string) (PhotosAlbumView, []PhotosAlbumAssetResultView, error) {
	f.lastAuth = auth
	f.lastAlbumAssets.id, f.lastAlbumAssets.assetIDs, f.lastAlbumAssets.remove = albumID, assetIDs, false
	return f.album, f.assetResults, f.mutationErr
}

func (f *photosBackendFake) PhotosRemoveAlbumAssets(ctx context.Context, auth PhotosAuth, albumID string, assetIDs []string) (PhotosAlbumView, []PhotosAlbumAssetResultView, error) {
	f.lastAuth = auth
	f.lastAlbumAssets.id, f.lastAlbumAssets.assetIDs, f.lastAlbumAssets.remove = albumID, assetIDs, true
	return f.album, f.assetResults, f.mutationErr
}

func (f *photosBackendFake) PhotosAlbumShareUsers(ctx context.Context, auth PhotosAuth, albumID string) ([]PhotosAlbumShareUserView, error) {
	f.lastAuth, f.lastAlbumID = auth, albumID
	return f.shareUsers, f.mutationErr
}

func (f *photosBackendFake) PhotosShareAlbum(ctx context.Context, auth PhotosAuth, albumID, userID, role string) (PhotosAlbumView, string, error) {
	f.lastAuth = auth
	f.lastAlbumShare = struct{ id, userID, role string }{albumID, userID, role}
	return f.album, f.shareStatus, f.mutationErr
}

func (f *photosBackendFake) PhotosUnshareAlbum(ctx context.Context, auth PhotosAuth, albumID, userID string) (PhotosAlbumView, string, error) {
	f.lastAuth = auth
	f.lastAlbumUnshare = struct{ id, userID string }{albumID, userID}
	return f.album, f.shareStatus, f.mutationErr
}

func (f *photosBackendFake) PhotosSearch(ctx context.Context, auth PhotosAuth, filter PhotosSearchFilter) (PhotosSearchResult, error) {
	f.lastSearch = filter
	return PhotosSearchResult{Assets: f.search, NextCursor: f.searchNextCursor}, nil
}

func (f *photosBackendFake) PhotosPeople(ctx context.Context, auth PhotosAuth) ([]PhotosPersonView, error) {
	return f.people, nil
}

func (f *photosBackendFake) PhotosPerson(ctx context.Context, auth PhotosAuth, personID string) (PhotosPersonView, error) {
	f.lastPersonID = personID
	return f.person, nil
}

func (f *photosBackendFake) PhotosMemories(ctx context.Context, auth PhotosAuth) ([]PhotosMemoryView, error) {
	return f.memories, nil
}

func (f *photosBackendFake) PhotosMap(ctx context.Context, auth PhotosAuth) ([]PhotosMapMarkerView, error) {
	return f.markers, nil
}

func (f *photosBackendFake) PhotosLibraries(ctx context.Context, auth PhotosAuth) ([]PhotosLibraryView, error) {
	return f.libs, nil
}

func (f *photosBackendFake) PhotosCreateLibrary(ctx context.Context, auth PhotosAuth, req PhotosLibraryCreate) (PhotosLibraryView, error) {
	f.lastLibCreate = req
	// ownerId 是只读投影词(观察事实);建库请求面已无 owner 入参——
	// owner 由后端面取会话映射用户(naslo-6xx.33),fake 回读词照实缺席。
	return PhotosLibraryView{ID: "lib-1", Name: req.Name}, f.mutationErr
}

func (f *photosBackendFake) PhotosUpdateLibrary(ctx context.Context, auth PhotosAuth, libraryID string, req PhotosLibraryUpdate) (PhotosLibraryView, error) {
	f.lastLibPatch.id, f.lastLibPatch.req = libraryID, req
	return PhotosLibraryView{ID: libraryID}, f.mutationErr
}

func (f *photosBackendFake) PhotosDeleteLibrary(ctx context.Context, auth PhotosAuth, libraryID string) error {
	f.lastLibDeleteID = libraryID
	return f.mutationErr
}

func (f *photosBackendFake) PhotosScanLibrary(ctx context.Context, auth PhotosAuth, libraryID string) (PhotosScanState, error) {
	f.lastScanID = libraryID
	return f.scan, f.mutationErr
}

func (f *photosBackendFake) PhotosTrashRestore(ctx context.Context, auth PhotosAuth, assetIDs []string) error {
	f.lastTrashRestore = assetIDs
	return f.mutationErr
}

func (f *photosBackendFake) PhotosTrashEmpty(ctx context.Context, auth PhotosAuth) error {
	return f.mutationErr
}

func newPhotosHarness(f *photosBackendFake, publishers ...PhotosChangePublisher) (*PhotosService, *httptest.Server) {
	var publisher PhotosChangePublisher = &recordingPhotosChangedPublisher{}
	if len(publishers) > 0 {
		publisher = publishers[0]
	}
	svc, err := NewPhotosService(PhotosDeps{
		Backend: f, Sessions: sessionResolverFake{uid: "principal-1"},
		Events: publisher, Authorize: photosAdminGateFake("principal-1"),
		AuthorizeUse: photosUsageGateFake("principal-1"),
	})
	if err != nil {
		panic(err)
	}
	srv := httptest.NewServer(svc.Handler())
	return svc, srv
}

// photosPut 是 PUT 请求助手(mediaPost 同型;资产写动词面)。
func photosPut(client *http.Client, url, cookie, body string) *http.Response {
	req, _ := http.NewRequest(http.MethodPut, url, strings.NewReader(body))
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	return resp
}

// photosAdminGateFake 是测试装配的相册应用管理授权门 fake(mediaAdminGateFake
// 同型;真实门在 cmd/nasd 装配接 identity 权利事实:持
// rights.RightManagePhotos 的主体,当前产品词汇下 = ADMIN 角色)。uid==
// adminUID 放行,其余 typed PERMISSION_DENIED 逐字透传——登录会话本身
// 不是授权(architecture.md §6.1)。
func photosAdminGateFake(adminUID string) func(context.Context, string) error {
	return func(_ context.Context, uid string) error {
		if uid == adminUID {
			return nil
		}
		return errs.E(errs.CodePermissionDenied,
			"photos: library management requires the photos app management right", "principal", uid)
	}
}

// photosUsageGateFake 是测试装配的相册应用使用权门 fake(mediaUsageGateFake
// 同型;真实门在 cmd/nasd 装配接 rights.RightUsePhotos)。uid==holderUID
// 放行,其余 typed PERMISSION_DENIED 逐字透传。
func photosUsageGateFake(holderUID string) func(context.Context, string) error {
	return func(_ context.Context, uid string) error {
		if uid == holderUID {
			return nil
		}
		return errs.E(errs.CodePermissionDenied,
			"photos: using the photos app requires the app usage right", "principal", uid)
	}
}

// 管理授权门(architecture.md §6.1:官方应用的管理权与用户内容权分开
// 授权,登录会话本身不够;media 面 TestMediaManagementGate 同型):非持权
// 主体的库管理写动词一律 typed 403 且后端面零调用(门在形状门之前——
// 垃圾体也到不了解码);持权主体(admin)照常直达后端面。读/浏览/上传/
// 相册/回收站是用户内容权,不经本门(末腿钉死)。
func TestPhotosManagementGate(t *testing.T) {
	f := &photosBackendFake{scan: PhotosScanState{Status: "accepted"}}
	svc, err := NewPhotosService(PhotosDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-2"}, // good-session → 持使用权、无管理权
		Events:       &recordingPhotosChangedPublisher{},
		Authorize:    photosAdminGateFake("principal-1"),
		AuthorizeUse: photosUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	// 建库:403 + PERMISSION_DENIED 信封,后端面零调用。
	resp := mediaPost(srv.Client(), srv.URL+"/api/photos/libraries", "good-session",
		`{"name":"Family","folderId":"sf_photos"}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("create as non-holder = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.lastLibCreate.Name != "" {
		t.Fatalf("create reached the backend despite the gate: %+v", f.lastLibCreate)
	}

	// 配置保存(PATCH):同拒,后端零调用。
	resp = mediaPatch(srv.Client(), srv.URL+"/api/photos/libraries/"+photosTestLibID, "good-session", `{"name":"Family 2"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("patch config as non-holder = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.lastLibPatch.id != "" {
		t.Fatalf("patch reached the backend despite the gate: %+v", f.lastLibPatch)
	}

	// 删库:403。
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/photos/libraries/"+photosTestLibID, nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp2, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusForbidden {
		t.Fatalf("delete as non-holder = %d, want 403", resp2.StatusCode)
	}

	// 扫描触发:403。
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/libraries/"+photosTestLibID+"/scan", "good-session", ``)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("scan trigger as non-holder = %d, want 403", resp.StatusCode)
	}
	if f.lastScanID != "" {
		t.Fatalf("scan reached the backend despite the gate: %s", f.lastScanID)
	}

	// 门先于形状门:垃圾体在拒绝门下是 403,不是 422(授权先于解码裁决)。
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/libraries", "good-session", `{"bogus`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("garbage body under deny gate = %d, want 403 (gate precedes decode)", resp.StatusCode)
	}

	// 用户内容权不经过管理门:同一非持权主体,读面 200,个人相册写面照常
	// 到达后端面(用户内容权由上游身份与库 ACL 裁决,另一条线)。
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/buckets", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline read as non-holder = %d, want 200 (user content is ungated)", resp.StatusCode)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/albums", "good-session", `{"name":"Trip"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || f.lastCreateAlbum.name != "Trip" {
		t.Fatalf("album create as non-holder = %d %s (user content must reach the backend)", resp.StatusCode, body)
	}

	// 持权主体(admin)过门:动词直达后端面。
	svc2, err := NewPhotosService(PhotosDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-1"},
		Events:       &recordingPhotosChangedPublisher{},
		Authorize:    photosAdminGateFake("principal-1"),
		AuthorizeUse: photosUsageGateFake("principal-1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv2 := httptest.NewServer(svc2.Handler())
	defer srv2.Close()
	resp = mediaPost(srv2.Client(), srv2.URL+"/api/photos/libraries", "good-session",
		`{"name":"Family","folderId":"sf_photos"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || f.lastLibCreate.Name != "Family" {
		t.Fatalf("create as admin = %d %s %+v", resp.StatusCode, body, f.lastLibCreate)
	}
}

// 应用使用权门(naslo-uw6y;media 面 TestMediaUsageGate 同型):读面在
// 会话门之外逐请求复验应用授权——无权主体 typed 403 且后端面零调用;
// 持权主体直达;用户内容写面自 naslo-33us 起同挂本门(无权主体拒绝钉
// 在 TestPhotosUsageGateUserContentWrites);库管理写动词仍归管理门。
func TestPhotosUsageGate(t *testing.T) {
	f := &photosBackendFake{}
	// 会话主体 principal-2:持使用权、不持管理权(普通用户的产品形状)。
	svc, err := NewPhotosService(PhotosDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-2"},
		Events:       &recordingPhotosChangedPublisher{},
		Authorize:    photosAdminGateFake("principal-1"),
		AuthorizeUse: photosUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	// 持使用权主体:读面直达后端面。
	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/buckets", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline as usage holder = %d, want 200", resp.StatusCode)
	}

	// 无使用权主体(会话有效、应用授权缺席):403 typed,后端面零调用。
	svcDenied, err := NewPhotosService(PhotosDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-9"},
		Events:       &recordingPhotosChangedPublisher{},
		Authorize:    photosAdminGateFake("principal-1"),
		AuthorizeUse: photosUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srvDenied := httptest.NewServer(svcDenied.Handler())
	defer srvDenied.Close()
	resp = mediaGet(srvDenied.Client(), srvDenied.URL+"/api/photos/timeline/buckets", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("timeline without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}

	// 管理写动词不因持使用权而放行:仍归管理门(403,后端零调用)。
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/libraries", "good-session",
		`{"name":"Family","folderId":"sf_photos"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || f.lastLibCreate.Name != "" {
		t.Fatalf("create as usage-holder-without-manage = %d, want 403 and zero backend calls", resp.StatusCode)
	}

	// 用户内容写同挂使用权门(naslo-33us):持使用权主体照常过(相册创建,
	// 201)——钉的是不回归;无权主体的拒绝钉在
	// TestPhotosUsageGateUserContentWrites。
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/albums", "good-session", `{"name":"Trip"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || f.lastCreateAlbum.name != "Trip" {
		t.Fatalf("album create as usage holder = %d %s, want 201", resp.StatusCode, body)
	}
}

// 用户内容写面同挂使用权门(naslo-33us;architecture.md §7「每次请求中
// 复验……应用授权」收口,media 面 TestMediaUsageGateUserContentWrites 同
// 型):assets 更新/删除、uploads、albums CRUD 与专辑分享从会话门换
// g.usage——无使用权主体 typed 403 且后端面零调用;持权主体照常直达
// (不回归)。
func TestPhotosUsageGateUserContentWrites(t *testing.T) {
	f := &photosBackendFake{}
	svcDenied, err := NewPhotosService(PhotosDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-9"}, // good-session → 无使用权主体
		Events:       &recordingPhotosChangedPublisher{},
		Authorize:    photosAdminGateFake("principal-1"),
		AuthorizeUse: photosUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srvDenied := httptest.NewServer(svcDenied.Handler())
	defer srvDenied.Close()

	// PUT assets(批量资产写):403 PERMISSION_DENIED,后端面零调用(门先
	// 于形状门)。
	resp := photosPut(srvDenied.Client(), srvDenied.URL+"/api/photos/assets", "good-session",
		`{"ids":["00000000-0000-4000-8000-0000000000a1"],"isFavorite":true}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("assets update without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if len(f.lastAssetsUpdate.ids) != 0 {
		t.Fatalf("usage-denied assets update reached the backend: %+v", f.lastAssetsUpdate)
	}

	// POST uploads(上传面):同拒。
	resp = mediaPost(srvDenied.Client(), srvDenied.URL+"/api/photos/uploads?filename=a.jpg", "good-session", ``)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("upload without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.lastUpload.meta.Filename != "" {
		t.Fatalf("usage-denied upload reached the backend: %+v", f.lastUpload.meta)
	}

	// POST albums(相册创建):同拒。
	resp = mediaPost(srvDenied.Client(), srvDenied.URL+"/api/photos/albums", "good-session", `{"name":"Trip"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("album create without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.lastCreateAlbum.name != "" {
		t.Fatalf("usage-denied album create reached the backend: %+v", f.lastCreateAlbum)
	}

	// PUT albums/{id}/users(专辑分享):同拒。
	resp = photosPut(srvDenied.Client(), srvDenied.URL+"/api/photos/albums/"+photosTestAlbumID+"/users", "good-session",
		`{"userId":"usr-2","role":"viewer"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("album share without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.lastAlbumShare.id != "" {
		t.Fatalf("usage-denied album share reached the backend: %+v", f.lastAlbumShare)
	}

	// 持使用权主体(principal-2):写面照常直达——批量写 204、相册创建
	// 201、分享 200,不回归。
	svc, err := NewPhotosService(PhotosDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-2"},
		Events:       &recordingPhotosChangedPublisher{},
		Authorize:    photosAdminGateFake("principal-1"),
		AuthorizeUse: photosUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	resp = photosPut(srv.Client(), srv.URL+"/api/photos/assets", "good-session",
		`{"ids":["00000000-0000-4000-8000-0000000000a1"],"isFavorite":true}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || len(f.lastAssetsUpdate.ids) != 1 {
		t.Fatalf("assets update as usage holder = %d (ids %v), want 204 (no regression)", resp.StatusCode, f.lastAssetsUpdate.ids)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/albums", "good-session", `{"name":"Trip"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || f.lastCreateAlbum.name != "Trip" {
		t.Fatalf("album create as usage holder = %d %s, want 201 (no regression)", resp.StatusCode, body)
	}
	resp = photosPut(srv.Client(), srv.URL+"/api/photos/albums/"+photosTestAlbumID+"/users", "good-session",
		`{"userId":"usr-2","role":"viewer"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || f.lastAlbumShare.id != photosTestAlbumID {
		t.Fatalf("album share as usage holder = %d %s, want 200 (no regression)", resp.StatusCode, body)
	}
}

// 使用权门缺席 = 装配错误(naslo-uw6y fail-closed;Authorize 同裁决)。
func TestPhotosUsageGateRequiredAtConstruction(t *testing.T) {
	if _, err := NewPhotosService(PhotosDeps{
		Backend:   &photosBackendFake{},
		Sessions:  sessionResolverFake{uid: "principal-1"},
		Authorize: photosAdminGateFake("principal-1"),
	}); !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), "usage authorize gate") {
		t.Fatalf("missing usage authorizer = %v, want typed internal refusal", err)
	}
}

// 会话门:无 cookie / 无效 session 一律 401;有效 session 的主体 UID
// 交给后端面(访问主体由服务端会话决定,§2.1)。
func TestPhotosSessionGuard(t *testing.T) {
	_, srv := newPhotosHarness(&photosBackendFake{})
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/buckets", "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-cookie status = %d, want 401", resp.StatusCode)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/buckets", "bogus")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bogus-session status = %d, want 401", resp.StatusCode)
	}
	ok := mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/buckets", "good-session")
	ok.Body.Close()
	if ok.StatusCode != http.StatusOK {
		t.Fatalf("good-session status = %d", ok.StatusCode)
	}
}

// 时间线与资产:buckets 计数面;bucket 缺 timeBucket = 422;资产详情;
// 缩略图 size 词表(thumbnail|preview,缺省 thumbnail,词表外 422)。
func TestPhotosTimelineAndAssetRoutes(t *testing.T) {
	f := &photosBackendFake{
		buckets: []PhotosTimelineBucketView{{TimeBucket: "2026-09", Count: 42}},
		bucket:  PhotosTimelineBucketView{TimeBucket: "2026-09", Count: 1, Assets: []PhotosAssetRef{{ID: "a1"}}},
		asset:   PhotosAssetView{ID: "a1", Type: "IMAGE", OriginalFileName: "beach.jpg", IsFavorite: true, City: "Somewhere"},
	}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/buckets", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"count":42`) {
		t.Fatalf("buckets = %d %s", resp.StatusCode, body)
	}

	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/bucket", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bucket without timeBucket = %d, want 422", resp.StatusCode)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/bucket?timeBucket=2026-09", "good-session")
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || strings.Contains(body, `"assetId"`) || !strings.Contains(body, `"id":"a1"`) {
		t.Fatalf("bucket = %d %s", resp.StatusCode, body)
	}
	if f.lastTimeBucket != "2026-09" {
		t.Fatalf("timeBucket mapping = %q", f.lastTimeBucket)
	}

	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID, "good-session")
	body = readAll(t, resp)
	if !strings.Contains(body, `"originalFileName":"beach.jpg"`) || !strings.Contains(body, `"city":"Somewhere"`) {
		t.Fatalf("asset = %d %s", resp.StatusCode, body)
	}
	if f.lastAssetID != photosTestAssetID {
		t.Fatalf("asset id mapping = %q", f.lastAssetID)
	}

	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID+"/thumbnail?size=huge", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("foreign thumbnail size = %d, want 422", resp.StatusCode)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID+"/thumbnail", "good-session")
	body = readAll(t, resp)
	if !strings.Contains(body, "thumbbytes") || f.lastThumbSize != "thumbnail" {
		t.Fatalf("default thumbnail = %q %q", body, f.lastThumbSize)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID+"/thumbnail?size=preview", "good-session")
	resp.Body.Close()
	if f.lastThumbSize != "preview" {
		t.Fatalf("preview size mapping = %q", f.lastThumbSize)
	}
}

// 缩略图缓存键词(§6.6,naslo-6xx.30):上游缩略图应答是硬缓存(实机
// v3.2.4 逐字:Cache-Control "private, max-age=86400, no-transform,
// stale-while-revalidate=2592000, stale-if-error=2592000",协商缓存兜不
// 了底),官方契约以 c=<thumbhash> 作缩略 URL 缓存键。wire 在详情/搜索
// 投影里逐字携带上游 thumbhash 词(AssetResponseDto 实词,base64),空值
// omitempty = 上游缺席的诚实词形。ref 面(时间线桶/记忆)同样携带该词
// (naslo-p72a:桶面列式解码 + 装配投影两跳已补),空值同款 omitempty。
func TestPhotosAssetViewThumbhashWireWord(t *testing.T) {
	f := &photosBackendFake{
		asset: PhotosAssetView{ID: "a1", Type: "IMAGE", IsFavorite: true, Thumbhash: "GKUFHwx4d3iAeHiHeHiId4iIdwiHh4AH"},
	}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID, "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("asset = %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"thumbhash":"GKUFHwx4d3iAeHiHeHiId4iIdwiHh4AH"`) {
		t.Fatalf("asset wire must carry the thumbhash cache-key word verbatim: %s", body)
	}

	f2 := &photosBackendFake{asset: PhotosAssetView{ID: "a2", Type: "IMAGE"}}
	_, srv2 := newPhotosHarness(f2)
	defer srv2.Close()
	resp = mediaGet(srv2.Client(), srv2.URL+"/api/photos/assets/"+photosTestAssetID2, "good-session")
	body = readAll(t, resp)
	if strings.Contains(body, "thumbhash") {
		t.Fatalf("empty thumbhash must be omitted (honest absence), got: %s", body)
	}
}

// ref 面的缓存键词(naslo-p72a):时间线桶与记忆的 ref 投影逐字携带
// thumbhash(omitempty),装配投影链(timeline.go 桶面列解码 → adapter
// 映射)修前红。空词 ref 的 wire 如实缺席。
func TestPhotosAssetRefThumbhashWireWord(t *testing.T) {
	f := &photosBackendFake{
		bucket: PhotosTimelineBucketView{TimeBucket: "2026-10-01", Count: 2, Assets: []PhotosAssetRef{
			{ID: "a1", Thumbhash: "GKUFHwx4d3iAeHiHeHiId4iIdwiHh4AH"},
			{ID: "a2"},
		}},
	}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/bucket?timeBucket=2026-10-01", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bucket = %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"thumbhash":"GKUFHwx4d3iAeHiHeHiId4iIdwiHh4AH"`) {
		t.Fatalf("bucket ref wire must carry the thumbhash cache-key word verbatim: %s", body)
	}
	// 空词 ref 的词形如实缺席(omitempty;一个词只出现一次)。
	if strings.Count(body, `"thumbhash"`) != 1 {
		t.Fatalf("bare ref must omit the word (honest absence), got: %s", body)
	}

	f2 := &photosBackendFake{
		memories: []PhotosMemoryView{{ID: "m1", Assets: []PhotosAssetRef{
			{ID: "m1-a1", Thumbhash: "QUJD"},
			{ID: "m1-a2"},
		}}},
	}
	_, srv2 := newPhotosHarness(f2)
	defer srv2.Close()
	resp = mediaGet(srv2.Client(), srv2.URL+"/api/photos/memories", "good-session")
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("memories = %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"thumbhash":"QUJD"`) || strings.Count(body, `"thumbhash"`) != 1 {
		t.Fatalf("memory ref wire must carry the word exactly when projected: %s", body)
	}
}

// 上传契约(§6.7):check 体准入(空清单/非 SHA-1 = 422);上传元数据
// 走 Naslo 词表(查询参数 + X-Photos-Checksum 头),字节流直交后端面,
// 201 回稳定引用;本面绝不解析 multipart。
func TestPhotosUploadRoutes(t *testing.T) {
	f := &photosBackendFake{
		check:  PhotosUploadCheckResult{Results: []PhotosUploadCheckEntry{{ID: "c1", Action: "reject", Duplicate: true, ExistingAssetID: "existing-1", Reason: "duplicate"}}},
		upload: PhotosUploadResult{ID: "new-asset-1", Status: "created"},
	}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	resp := mediaPost(srv.Client(), srv.URL+"/api/photos/uploads/check", "good-session", `{"assets":[]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("empty check = %d, want 422", resp.StatusCode)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/uploads/check", "good-session",
		`{"assets":[{"id":"c1","checksum":"nothex"}]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bad checksum = %d, want 422", resp.StatusCode)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/uploads/check", "good-session",
		`{"assets":[{"id":"c1","checksum":"deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"}]}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"duplicate":true`) {
		t.Fatalf("check = %d %s", resp.StatusCode, body)
	}
	if len(f.lastCheck.Assets) != 1 || f.lastCheck.Assets[0].ID != "c1" {
		t.Fatalf("check mapping = %+v", f.lastCheck)
	}

	// 上传:缺 filename = 422;坏 checksum 头 = 422;合法流直交。
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/uploads", "good-session", ``)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("upload without filename = %d, want 422", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/photos/uploads?filename=a.jpg", strings.NewReader("JPEGBYTES"))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	req.Header.Set("X-Photos-Checksum", "zz")
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	resp2, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("upload with bad checksum header = %d, want 422", resp2.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost,
		srv.URL+"/api/photos/uploads?filename=a.jpg&fileCreatedAt=2026-01-02T03:04:05Z&isFavorite=true",
		strings.NewReader("JPEGBYTES"))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	req.Header.Set("X-Photos-Checksum", "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef")
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	resp2, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, resp2)
	if resp2.StatusCode != http.StatusCreated || !strings.Contains(body, `"id":"new-asset-1"`) {
		t.Fatalf("upload = %d %s", resp2.StatusCode, body)
	}
	m := f.lastUpload.meta
	if m.Filename != "a.jpg" || m.FileCreatedAt != "2026-01-02T03:04:05Z" || !m.IsFavorite ||
		m.Checksum != "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef" {
		t.Fatalf("upload meta = %+v", m)
	}
	if f.lastUpload.contentType != "multipart/form-data; boundary=x" || f.lastUpload.body != "JPEGBYTES" {
		t.Fatalf("upload stream = %q %q", f.lastUpload.contentType, f.lastUpload.body)
	}
}

// 相册与搜索:建册名称必需;PATCH 空改动 = 422;搜索无判据 = 422,
// 判据映射逐字;limit 词表;未知字段 = 422(严格解码);cursor 续页词
// 透传,nextCursor 只在有续页时出现(naslo-6xx.38)。
func TestPhotosAlbumAndSearchRoutes(t *testing.T) {
	f := &photosBackendFake{
		albums:           []PhotosAlbumView{{ID: "album-1", Name: "Family", AssetCount: 3}},
		search:           []PhotosAssetView{{ID: "a1", Type: "IMAGE"}},
		searchNextCursor: "eyJvZmZzZXQiOjI1MH0",
	}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/albums", "good-session")
	body := readAll(t, resp)
	if !strings.Contains(body, `"assetCount":3`) {
		t.Fatalf("albums = %d %s", resp.StatusCode, body)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/albums", "good-session", `{"description":"no name"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("create without name = %d, want 422", resp.StatusCode)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/albums", "good-session", `{"name":"Family","description":"d"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || !strings.Contains(body, `"album-1"`) {
		t.Fatalf("create = %d %s", resp.StatusCode, body)
	}
	if f.lastCreateAlbum.name != "Family" {
		t.Fatalf("create mapping = %+v", f.lastCreateAlbum)
	}

	req, _ := http.NewRequest(http.MethodPatch, srv.URL+"/api/photos/albums/"+photosTestAlbumID, strings.NewReader(`{}`))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp2, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("no-op patch = %d, want 422", resp2.StatusCode)
	}
	newName := "Renamed"
	req, _ = http.NewRequest(http.MethodPatch, srv.URL+"/api/photos/albums/"+photosTestAlbumID,
		strings.NewReader(`{"name":"Renamed"}`))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp2, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || f.lastAlbumPatch.id != photosTestAlbumID ||
		f.lastAlbumPatch.name == nil || *f.lastAlbumPatch.name != newName {
		t.Fatalf("patch = %d %+v", resp2.StatusCode, f.lastAlbumPatch)
	}

	req, _ = http.NewRequest(http.MethodDelete, srv.URL+"/api/photos/albums/"+photosTestAlbumID, nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp2, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d", resp2.StatusCode)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/search", "good-session", `{}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("empty search = %d, want 422", resp.StatusCode)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/search", "good-session",
		`{"term":"beach","limit":0,"bogusField":1}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("search bad limit/unknown field = %d, want 422", resp.StatusCode)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/search", "good-session",
		`{"term":"beach","personId":"p1","favorite":true,"limit":10}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"id":"a1"`) {
		t.Fatalf("search = %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"nextCursor":"eyJvZmZzZXQiOjI1MH0"`) {
		t.Fatalf("search with a continuation must carry nextCursor verbatim: %s", body)
	}
	s := f.lastSearch
	if s.Term != "beach" || s.PersonID != "p1" || s.Favorite == nil || !*s.Favorite || s.Limit == nil || *s.Limit != 10 {
		t.Fatalf("search mapping = %+v", s)
	}

	// 续页词(naslo-6xx.38):cursor 是后端面的 opaque token,wire 逐字
	// 透传不解读;无续页时(NextCursor 空)响应不得出现 nextCursor 词。
	f.searchNextCursor = ""
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/search", "good-session",
		`{"type":"IMAGE","cursor":"eyJvZmZzZXQiOjI1MH0"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cursor search = %d %s", resp.StatusCode, body)
	}
	if f.lastSearch.Cursor != "eyJvZmZzZXQiOjI1MH0" {
		t.Fatalf("cursor mapping = %+v, want verbatim passthrough", f.lastSearch)
	}
	if strings.Contains(body, "nextCursor") {
		t.Fatalf("end-of-pages search must not carry nextCursor: %s", body)
	}
}

func TestPhotosAlbumMembershipAndSharingRoutes(t *testing.T) {
	f := &photosBackendFake{
		album: PhotosAlbumView{
			ID: "album-1", Name: "Family", AssetCount: 3,
			Members: []PhotosAlbumMemberView{{UserID: "naslo-owner", Name: "Alice", Role: "owner"}},
		},
		assetResults: []PhotosAlbumAssetResultView{
			{AssetID: "asset-1", Status: "success"},
			{AssetID: "asset-2", Status: "duplicate", Reason: "duplicate"},
		},
		shareUsers:  []PhotosAlbumShareUserView{{ID: "naslo-user-2", Name: "Bobby"}},
		shareStatus: "success",
	}
	publisher := &recordingPhotosChangedPublisher{}
	_, srv := newPhotosHarness(f, publisher)
	defer srv.Close()

	resp := photosPut(srv.Client(), srv.URL+"/api/photos/albums/"+photosTestAlbumID+"/assets", "good-session",
		`{"assetIds":["asset-1","asset-2"]}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"duplicate"`) ||
		!strings.Contains(body, `"userId":"naslo-owner"`) || !strings.Contains(body, `"name":"Alice"`) ||
		f.lastAlbumAssets.id != photosTestAlbumID || f.lastAlbumAssets.remove || len(f.lastAlbumAssets.assetIDs) != 2 {
		t.Fatalf("add album assets = %d %s; recorded=%+v", resp.StatusCode, body, f.lastAlbumAssets)
	}
	if publisher.calls != 1 {
		t.Fatalf("successful add should publish one invalidation, calls=%d", publisher.calls)
	}

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/photos/albums/"+photosTestAlbumID+"/assets", strings.NewReader(`{"assetIds":["asset-1"]}`))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	req.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !f.lastAlbumAssets.remove || f.lastAlbumAssets.id != photosTestAlbumID ||
		!strings.Contains(body, `"assetCount":3`) || publisher.calls != 2 {
		t.Fatalf("remove album assets = %d %s; recorded=%+v events=%d", resp.StatusCode, body, f.lastAlbumAssets, publisher.calls)
	}

	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/albums/"+photosTestAlbumID+"/share-users", "good-session")
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"id":"naslo-user-2"`) || !strings.Contains(body, `"name":"Bobby"`) {
		t.Fatalf("share user choices = %d %s", resp.StatusCode, body)
	}

	resp = photosPut(srv.Client(), srv.URL+"/api/photos/albums/"+photosTestAlbumID+"/users", "good-session",
		`{"userId":"naslo-user-2","role":"viewer"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"success"`) ||
		f.lastAlbumShare != (struct{ id, userID, role string }{photosTestAlbumID, "naslo-user-2", "viewer"}) || publisher.calls != 3 {
		t.Fatalf("share album = %d %s; recorded=%+v events=%d", resp.StatusCode, body, f.lastAlbumShare, publisher.calls)
	}

	resp = photosPut(srv.Client(), srv.URL+"/api/photos/albums/"+photosTestAlbumID+"/users", "good-session",
		`{"userId":"naslo-user-2","role":"owner"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusUnprocessableEntity || strings.Contains(body, `"status":"success"`) {
		t.Fatalf("owner role must be refused by the Naslo sharing API: %d %s", resp.StatusCode, body)
	}

	req, _ = http.NewRequest(http.MethodDelete, srv.URL+"/api/photos/albums/"+photosTestAlbumID+"/users/naslo-user-2", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"success"`) ||
		f.lastAlbumUnshare != (struct{ id, userID string }{photosTestAlbumID, "naslo-user-2"}) || publisher.calls != 4 {
		t.Fatalf("unshare album = %d %s; recorded=%+v events=%d", resp.StatusCode, body, f.lastAlbumUnshare, publisher.calls)
	}
}

// External Library 契约(§6.2.2/§6.12):来源只收 Shared Folder 稳定 ID
// (挂载路径策展派生,不接受任意路径);owner 不在 wire 面(恒为当前会话
// 映射用户,naslo-6xx.33);PATCH 空改动 = 422;scan 是真实任务观察;
// Trash 两腿。
func TestPhotosLibraryAndTrashRoutes(t *testing.T) {
	f := &photosBackendFake{
		libs: []PhotosLibraryView{{ID: "lib-1", Name: "Archive", OwnerID: "uuid-1"}},
		scan: PhotosScanState{Status: "accepted"},
	}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/libraries", "good-session")
	body := readAll(t, resp)
	if !strings.Contains(body, `"ownerId":"uuid-1"`) {
		t.Fatalf("libraries = %d %s", resp.StatusCode, body)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/libraries", "good-session",
		`{"name":"Archive","folderId":"sf-photos","importPaths":["/etc/passwd"]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("create with raw path = %d, want 422 (挂载面是策展事实,不是参数)", resp.StatusCode)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/libraries", "good-session",
		`{"name":"Archive","ownerId":"uuid-1","folderId":"sf-photos"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("create with ownerId = %d, want 422 (owner 恒为当前会话映射用户,不在 wire 面)", resp.StatusCode)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/libraries", "good-session",
		`{"name":"Archive","folderId":"sf-photos","exclusionPatterns":["**/@eaDir/**"]}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || !strings.Contains(body, `"lib-1"`) {
		t.Fatalf("create = %d %s", resp.StatusCode, body)
	}
	if f.lastLibCreate.FolderID != "sf-photos" || len(f.lastLibCreate.ExclusionPatterns) != 1 {
		t.Fatalf("create mapping = %+v", f.lastLibCreate)
	}

	req, _ := http.NewRequest(http.MethodPatch, srv.URL+"/api/photos/libraries/"+photosTestLibID, strings.NewReader(`{}`))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp2, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("no-op library patch = %d, want 422", resp2.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodPatch, srv.URL+"/api/photos/libraries/"+photosTestLibID,
		strings.NewReader(`{"exclusionPatterns":["**/@eaDir/**"]}`))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp2, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || f.lastLibPatch.id != photosTestLibID ||
		f.lastLibPatch.req.ExclusionPatterns == nil {
		t.Fatalf("library patch = %d %+v", resp2.StatusCode, f.lastLibPatch)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/libraries/"+photosTestLibID+"/scan", "good-session", ``)
	body = readAll(t, resp)
	if !strings.Contains(body, `"status":"accepted"`) || strings.Contains(body, `"running"`) || f.lastScanID != photosTestLibID {
		t.Fatalf("scan = %d %s", resp.StatusCode, body)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/trash/restore", "good-session", `{"assetIds":[]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("restore without ids = %d, want 422", resp.StatusCode)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/trash/restore", "good-session",
		`{"assetIds":["a1","a2"]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent ||
		len(f.lastTrashRestore) != 2 || f.lastTrashRestore[0] != "a1" {
		t.Fatalf("restore = %d %+v", resp.StatusCode, f.lastTrashRestore)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/trash/empty", "good-session", ``)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("empty trash = %d", resp.StatusCode)
	}

	// 人物/回忆/地图的列表面形状。
	f.people = []PhotosPersonView{{ID: "p1", Name: "Alice", AssetCount: 7}}
	f.memories = []PhotosMemoryView{{ID: "m1", Title: "On this day", Assets: []PhotosAssetRef{{ID: "a1"}}}}
	f.markers = []PhotosMapMarkerView{{AssetID: "a1", Lat: 31.2, Lng: 121.5, City: "Shanghai"}}
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/people", "good-session")
	body = readAll(t, resp)
	if !strings.Contains(body, `"assetCount":7`) {
		t.Fatalf("people = %d %s", resp.StatusCode, body)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/people/"+photosTestPersonID, "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("person = %d", resp.StatusCode)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/memories", "good-session")
	body = readAll(t, resp)
	if !strings.Contains(body, `"title":"On this day"`) {
		t.Fatalf("memories = %d %s", resp.StatusCode, body)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/map", "good-session")
	body = readAll(t, resp)
	if !strings.Contains(body, `"lat":31.2`) {
		t.Fatalf("map = %d %s", resp.StatusCode, body)
	}
}

// naslo-x547:Photos 使用 asset ID + 固定资源类型,已删除的 ticket 路由
// 不再由 PhotosBackend 提供资源字节。
func TestPhotosTicketRouteRemoved(t *testing.T) {
	f := &photosBackendFake{}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/resources/tkt-9", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("removed ticket route = %d %q, want 404", resp.StatusCode, body)
	}
}

// 原图/视频经固定资源路由直通;每次请求重新校验 session。
// typed 错误在流开始前以信封渲染,本面无后端凭据知识。
func TestPhotosStreamRoutes(t *testing.T) {
	f := &photosBackendFake{}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID+"/original", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || body != "originalbytes" {
		t.Fatalf("original = %d %q", resp.StatusCode, body)
	}
	if f.lastAssetID != photosTestAssetID || f.lastAuth != (PhotosAuth{SessionID: "good-session", PrincipalUID: "principal-1"}) {
		t.Fatalf("original auth = %+v asset = %q", f.lastAuth, f.lastAssetID)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID+"/video", "good-session")
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusPartialContent || body != "videochunk" {
		t.Fatalf("video = %d %q", resp.StatusCode, body)
	}

	for _, kind := range []string{"thumbnail", "original", "video"} {
		t.Run(kind+" refuses invalid sessions", func(t *testing.T) {
			for _, session := range []string{"", "bogus"} {
				f.lastAssetID = ""
				resp := mediaGet(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID+"/"+kind, session)
				body := readAll(t, resp)
				if resp.StatusCode != http.StatusUnauthorized || f.lastAssetID != "" {
					t.Fatalf("session %q = %d %q, backend asset %q", session, resp.StatusCode, body, f.lastAssetID)
				}
			}
		})
		t.Run(kind+" preserves typed refusal", func(t *testing.T) {
			f.streamErr = errs.E(errs.CodePermissionDenied, "immich denied the request", "photosError", "permission_denied")
			resp := mediaGet(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID+"/"+kind, "good-session")
			body := readAll(t, resp)
			if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, `"photosError":"permission_denied"`) {
				t.Fatalf("stream refusal = %d %s", resp.StatusCode, body)
			}
			f.streamErr = nil
		})
	}
}

func TestPhotosServiceRequiresDependencies(t *testing.T) {
	// 构造期 fail-closed:缺后端面/会话面/管理授权门拒绝构造(缺门的面
	// 拒绝存在,绝不默认放行)。
	if _, err := NewPhotosService(PhotosDeps{Sessions: sessionResolverFake{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("deps without backend = %v, want typed INTERNAL", err)
	}
	if _, err := NewPhotosService(PhotosDeps{Backend: &photosBackendFake{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("deps without sessions = %v, want typed INTERNAL", err)
	}
	if _, err := NewPhotosService(PhotosDeps{Backend: &photosBackendFake{}, Sessions: sessionResolverFake{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("deps without authorize gate = %v, want typed INTERNAL", err)
	}
}

// 资产 mutation 面(naslo-6xx.18;§6.13 Favorites/Trash 契约内的产品写
// 闭环):批量收藏/归档写、单资产写(描述)、删除入回收站。全部是用户
// 内容词,不经管理门(非持权主体照常直达后端面,TestMediaUserContentUngated
// 同形)。修前红:路由不存在,ServeMux 以 404/405 应答。
func TestPhotosAssetMutationRoutes(t *testing.T) {
	f := &photosBackendFake{
		asset: PhotosAssetView{ID: "a1", Type: "IMAGE", IsFavorite: true, IsTrashed: false, IsArchived: false,
			TakenAt: "2026-10-01T00:00:00.000Z", Description: "beach day"},
	}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	// 批量写(收藏):204 且到达后端面。
	resp := photosPut(srv.Client(), srv.URL+"/api/photos/assets", "good-session",
		`{"ids":["a1","a2"],"isFavorite":true}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("batch favorite = %d %s, want 204 (naslo-6xx.18 修前红:资产 mutation 路由缺席)", resp.StatusCode, body)
	}
	if len(f.lastAssetsUpdate.ids) != 2 || f.lastAssetsUpdate.ids[1] != "a2" ||
		f.lastAssetsUpdate.u.IsFavorite == nil || !*f.lastAssetsUpdate.u.IsFavorite || f.lastAssetsUpdate.u.Archived != nil {
		t.Fatalf("batch favorite mapping = %+v", f.lastAssetsUpdate)
	}
	// 批量写(取消归档):archived=false → 时间线可见域。
	resp = photosPut(srv.Client(), srv.URL+"/api/photos/assets", "good-session",
		`{"ids":["a1"],"archived":false}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("batch unarchive = %d, want 204", resp.StatusCode)
	}
	if f.lastAssetsUpdate.u.Archived == nil || *f.lastAssetsUpdate.u.Archived {
		t.Fatalf("batch unarchive mapping = %+v", f.lastAssetsUpdate.u)
	}
	// 批量面不收描述(描述是单资产动词):未知字段严格解码 = 422。
	resp = photosPut(srv.Client(), srv.URL+"/api/photos/assets", "good-session",
		`{"ids":["a1"],"description":"x"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("batch with description = %d, want 422", resp.StatusCode)
	}
	// 零变更 = 422;空 ids = 422。
	resp = photosPut(srv.Client(), srv.URL+"/api/photos/assets", "good-session", `{}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("no-op batch = %d, want 422", resp.StatusCode)
	}
	resp = photosPut(srv.Client(), srv.URL+"/api/photos/assets", "good-session", `{"isFavorite":true}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("batch without ids = %d, want 422", resp.StatusCode)
	}

	// 单资产写(描述):200 且应答更新后资产视图。
	resp = photosPut(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID, "good-session",
		`{"description":"beach day"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"description":"beach day"`) ||
		!strings.Contains(body, `"takenAt":"2026-10-01T00:00:00.000Z"`) {
		t.Fatalf("asset description update = %d %s, want 200 + updated view", resp.StatusCode, body)
	}
	if f.lastAssetUpdate.id != photosTestAssetID || f.lastAssetUpdate.u.Description == nil || *f.lastAssetUpdate.u.Description != "beach day" {
		t.Fatalf("asset update mapping = %+v", f.lastAssetUpdate)
	}
	// 零变更 = 422。
	resp = photosPut(srv.Client(), srv.URL+"/api/photos/assets/"+photosTestAssetID, "good-session", `{}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("no-op asset update = %d, want 422", resp.StatusCode)
	}

	// 删除入回收站:204。
	resp = mediaDeleteBody(srv.Client(), srv.URL+"/api/photos/assets", "good-session",
		`{"ids":["a1"]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("trash assets = %d, want 204 (用户没有任何途径把资产放进回收站)", resp.StatusCode)
	}
	if len(f.lastAssetsTrash) != 1 || f.lastAssetsTrash[0] != "a1" {
		t.Fatalf("trash mapping = %+v", f.lastAssetsTrash)
	}
	resp = mediaDeleteBody(srv.Client(), srv.URL+"/api/photos/assets", "good-session", `{"ids":[]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("trash without ids = %d, want 422", resp.StatusCode)
	}
}

func TestPhotosSuccessfulMutationsPublishOneChange(t *testing.T) {
	type mutation struct {
		name, method, path, body, contentType string
		status                                int
	}
	mutations := []mutation{
		{name: "bulk asset update", method: http.MethodPut, path: "/api/photos/assets", body: `{"ids":["a1"],"isFavorite":true}`, contentType: "application/json", status: http.StatusNoContent},
		{name: "asset update", method: http.MethodPut, path: "/api/photos/assets/" + photosTestAssetID, body: `{"description":"trip"}`, contentType: "application/json", status: http.StatusOK},
		{name: "trash assets", method: http.MethodDelete, path: "/api/photos/assets", body: `{"ids":["a1"]}`, contentType: "application/json", status: http.StatusNoContent},
		{name: "upload created", method: http.MethodPost, path: "/api/photos/uploads?filename=a1.jpg", body: "image-bytes", contentType: "application/octet-stream", status: http.StatusCreated},
		{name: "album create", method: http.MethodPost, path: "/api/photos/albums", body: `{"name":"Trip"}`, contentType: "application/json", status: http.StatusCreated},
		{name: "album update", method: http.MethodPatch, path: "/api/photos/albums/" + photosTestAlbumID, body: `{"name":"Trip 2"}`, contentType: "application/json", status: http.StatusOK},
		{name: "album delete", method: http.MethodDelete, path: "/api/photos/albums/" + photosTestAlbumID, status: http.StatusNoContent},
		{name: "library create", method: http.MethodPost, path: "/api/photos/libraries", body: `{"name":"Family","folderId":"sf-1"}`, contentType: "application/json", status: http.StatusCreated},
		{name: "library update", method: http.MethodPatch, path: "/api/photos/libraries/" + photosTestLibID, body: `{"name":"Family 2"}`, contentType: "application/json", status: http.StatusOK},
		{name: "library delete", method: http.MethodDelete, path: "/api/photos/libraries/" + photosTestLibID, status: http.StatusNoContent},
		{name: "library scan", method: http.MethodPost, path: "/api/photos/libraries/" + photosTestLibID + "/scan", status: http.StatusOK},
		{name: "trash restore", method: http.MethodPost, path: "/api/photos/trash/restore", body: `{"assetIds":["a1"]}`, contentType: "application/json", status: http.StatusNoContent},
		{name: "trash empty", method: http.MethodPost, path: "/api/photos/trash/empty", status: http.StatusNoContent},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			publisher := &recordingPhotosChangedPublisher{}
			f := &photosBackendFake{upload: PhotosUploadResult{ID: "a1", Status: "created"}}
			_, srv := newPhotosHarness(f, publisher)
			defer srv.Close()

			req, err := http.NewRequest(tc.method, srv.URL+tc.path, strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.status)
			}
			if publisher.calls != 1 {
				t.Fatalf("photos.changed published %d times, want exactly once", publisher.calls)
			}
		})
	}
}

func TestPhotosMutationFailuresAndDuplicateUploadDoNotPublish(t *testing.T) {
	requests := []struct {
		name, method, path, body, contentType string
	}{
		{name: "bulk asset update", method: http.MethodPut, path: "/api/photos/assets", body: `{"ids":["a1"],"isFavorite":true}`, contentType: "application/json"},
		{name: "asset update", method: http.MethodPut, path: "/api/photos/assets/" + photosTestAssetID, body: `{"description":"trip"}`, contentType: "application/json"},
		{name: "trash assets", method: http.MethodDelete, path: "/api/photos/assets", body: `{"ids":["a1"]}`, contentType: "application/json"},
		{name: "upload", method: http.MethodPost, path: "/api/photos/uploads?filename=a1.jpg", body: "image-bytes", contentType: "application/octet-stream"},
		{name: "album create", method: http.MethodPost, path: "/api/photos/albums", body: `{"name":"Trip"}`, contentType: "application/json"},
		{name: "album update", method: http.MethodPatch, path: "/api/photos/albums/" + photosTestAlbumID, body: `{"name":"Trip 2"}`, contentType: "application/json"},
		{name: "album delete", method: http.MethodDelete, path: "/api/photos/albums/" + photosTestAlbumID},
		{name: "library create", method: http.MethodPost, path: "/api/photos/libraries", body: `{"name":"Family","folderId":"sf-1"}`, contentType: "application/json"},
		{name: "library update", method: http.MethodPatch, path: "/api/photos/libraries/" + photosTestLibID, body: `{"name":"Family 2"}`, contentType: "application/json"},
		{name: "library delete", method: http.MethodDelete, path: "/api/photos/libraries/" + photosTestLibID},
		{name: "library scan", method: http.MethodPost, path: "/api/photos/libraries/" + photosTestLibID + "/scan"},
		{name: "trash restore", method: http.MethodPost, path: "/api/photos/trash/restore", body: `{"assetIds":["a1"]}`, contentType: "application/json"},
		{name: "trash empty", method: http.MethodPost, path: "/api/photos/trash/empty"},
	}
	for _, tc := range requests {
		t.Run(tc.name, func(t *testing.T) {
			publisher := &recordingPhotosChangedPublisher{}
			f := &photosBackendFake{
				upload:      PhotosUploadResult{ID: "a1", Status: "created"},
				mutationErr: errs.E(errs.CodeDependencyBlocked, "backend mutation refused"),
			}
			_, srv := newPhotosHarness(f, publisher)
			defer srv.Close()

			req, err := http.NewRequest(tc.method, srv.URL+tc.path, strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != errs.CodeDependencyBlocked.HTTPStatus() {
				t.Fatalf("status = %d, want typed backend error %d", resp.StatusCode, errs.CodeDependencyBlocked.HTTPStatus())
			}
			if publisher.calls != 0 {
				t.Fatalf("failed write published photos.changed %d times", publisher.calls)
			}
		})
	}

	for _, tc := range []struct {
		name, status string
		wantHTTP     int
	}{
		{name: "duplicate", status: "duplicate", wantHTTP: http.StatusOK},
		{name: "unknown upstream status", status: "surprise", wantHTTP: errs.CodeDependencyBlocked.HTTPStatus()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			publisher := &recordingPhotosChangedPublisher{}
			f := &photosBackendFake{upload: PhotosUploadResult{ID: "existing", Status: tc.status}}
			_, srv := newPhotosHarness(f, publisher)
			defer srv.Close()

			req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/photos/uploads?filename=copy.jpg", strings.NewReader("image-bytes"))
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tc.wantHTTP {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantHTTP)
			}
			if publisher.calls != 0 {
				t.Fatalf("%s upload published photos.changed %d times", tc.name, publisher.calls)
			}
		})
	}
}

// 时间线过滤词(naslo-6xx.18;§6.13 Favorites/Trash/归档视图):查询词
// 严格准入(true/false、asc|desc,词表外 422),零声明 = 不过滤。
func TestPhotosTimelineFilterRoutes(t *testing.T) {
	f := &photosBackendFake{
		buckets: []PhotosTimelineBucketView{{TimeBucket: "2026-10", Count: 1}},
	}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/buckets?favorite=true&trashed=false&archived=false&personId=p1&albumId=al1&order=desc", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("filtered buckets = %d", resp.StatusCode)
	}
	got := f.lastFilter
	if got.Favorite == nil || !*got.Favorite || got.Trashed == nil || *got.Trashed ||
		got.Archived == nil || *got.Archived || got.PersonID != "p1" || got.AlbumID != "al1" || got.Order != "desc" {
		t.Fatalf("timeline filter mapping = %+v", got)
	}

	// 词表外词 = 422(不猜词义)。
	for _, q := range []string{"favorite=yes", "trashed=1", "archived=TRUE", "order=ascending"} {
		resp = mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/buckets?"+q, "good-session")
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("foreign filter word %q = %d, want 422", q, resp.StatusCode)
		}
	}
	// 桶面同词表。
	resp = mediaGet(srv.Client(), srv.URL+"/api/photos/timeline/bucket?timeBucket=2026-10&favorite=true", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || f.lastFilter.Favorite == nil || !*f.lastFilter.Favorite {
		t.Fatalf("bucket filter = %d %+v", resp.StatusCode, f.lastFilter)
	}
}

// 上传去重语义 — check 腿(naslo-6xx.20):check 命中重复须携带上游既有
// 资产 id 与回收站事实,拒绝须带上游理由词。修前红:check 只回显客户端
// id(existingAssetId 永不在应答)。
func TestPhotosUploadCheckSemanticsRoute(t *testing.T) {
	f := &photosBackendFake{
		check: PhotosUploadCheckResult{Results: []PhotosUploadCheckEntry{
			{ID: "c1", Action: "reject", Duplicate: true, ExistingAssetID: "a-1", IsTrashed: true, Reason: "duplicate"},
			{ID: "c2", Action: "reject", Duplicate: false, Reason: "unsupported-format"},
			{ID: "c3", Action: "accept"},
		}},
	}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	resp := mediaPost(srv.Client(), srv.URL+"/api/photos/uploads/check", "good-session",
		`{"assets":[{"id":"c1","checksum":"deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"}]}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"existingAssetId":"a-1"`) {
		t.Fatalf("check duplicate = %d %s, want existingAssetId carried (naslo-6xx.20 修前红:既有 assetId 被丢弃)", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"isTrashed":true`) {
		t.Fatalf("check duplicate = %s, want upstream isTrashed carried", body)
	}
	if len(f.lastCheck.Assets) != 1 || f.lastCheck.Assets[0].ID != "c1" {
		t.Fatalf("check mapping = %+v", f.lastCheck)
	}

	// 拒绝理由词逐字(unsupported-format 不再被压平成 duplicate=false 的
	// "正常可传"假象);action 与 reason 成对出现。
	f.check = PhotosUploadCheckResult{Results: []PhotosUploadCheckEntry{
		{ID: "c2", Action: "reject", Reason: "unsupported-format"},
	}}
	resp = mediaPost(srv.Client(), srv.URL+"/api/photos/uploads/check", "good-session",
		`{"assets":[{"id":"c2","checksum":"deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"}]}`)
	body = readAll(t, resp)
	if !strings.Contains(body, `"action":"reject"`) || !strings.Contains(body, `"reason":"unsupported-format"`) {
		t.Fatalf("check reject = %s, want verbatim action+reason", body)
	}
	if strings.Contains(body, `"duplicate":true`) {
		t.Fatalf("check reject = %s, unsupported-format must not read as duplicate", body)
	}
}

// 上传去重语义 — upload 腿(naslo-6xx.20):上传应答须携带上游去重判定词
// 并按词折算状态码(201 created / 200 duplicate)。修前红:status 在服务
// 面即被丢弃,api 恒 201 {id},重复上传在 UI 显示为"成功"。
func TestPhotosUploadStatusRoute(t *testing.T) {
	f := &photosBackendFake{
		upload: PhotosUploadResult{ID: "a-1", Status: "duplicate"},
	}
	_, srv := newPhotosHarness(f)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost,
		srv.URL+"/api/photos/uploads?filename=a.jpg&fileCreatedAt=2026-01-02T03:04:05Z&fileModifiedAt=2026-01-02T03:04:05Z",
		strings.NewReader("JPEGBYTES"))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	req.Header.Set("X-Photos-Checksum", "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef")
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	resp2, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, resp2)
	if resp2.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"duplicate"`) {
		t.Fatalf("upload duplicate = %d %s, want 200 + status word (naslo-6xx.20 修前红:status 被丢弃,恒 201)", resp2.StatusCode, body)
	}

	// created 词:201 + status 逐字。
	f.upload = PhotosUploadResult{ID: "a-2", Status: "created"}
	req, _ = http.NewRequest(http.MethodPost,
		srv.URL+"/api/photos/uploads?filename=b.jpg&fileCreatedAt=2026-01-02T03:04:05Z&fileModifiedAt=2026-01-02T03:04:05Z",
		strings.NewReader("JPEGBYTES"))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	resp2, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, resp2)
	if resp2.StatusCode != http.StatusCreated || !strings.Contains(body, `"status":"created"`) {
		t.Fatalf("upload created = %d %s, want 201 + status word", resp2.StatusCode, body)
	}

	// 词表外状态 = 依赖的契约漂移,DEPENDENCY_BLOCKED 如实上抛。
	f.upload = PhotosUploadResult{ID: "a-3", Status: ""}
	req, _ = http.NewRequest(http.MethodPost,
		srv.URL+"/api/photos/uploads?filename=c.jpg&fileCreatedAt=2026-01-02T03:04:05Z&fileModifiedAt=2026-01-02T03:04:05Z",
		strings.NewReader("JPEGBYTES"))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	resp2, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, resp2)
	if resp2.StatusCode != http.StatusConflict || !strings.Contains(body, "DEPENDENCY_BLOCKED") {
		t.Fatalf("upload drift status = %d %s, want typed DEPENDENCY_BLOCKED", resp2.StatusCode, body)
	}
}

// —— 路径 id 词形门(naslo-offa;§7 naslo-x547「asset ID 和固定资源类型」)——
// immich 资产/相册/人物/库 id 在钉死版本(契约夹具 integrations/immich/
// albums_test.go 同款词形)是小写 UUID v4。Go 1.22 mux 的 {id} 按转义路径
// 逐段匹配、PathValue 返回解码值:%2F 编码斜杠可令 id 携带 / 与 .. 进入
// 上游路径拼接链(assets 流面直拼、albums/libraries 裸拼)。本批钉死:
// api 面逐路由词形门——畸形 id typed 422 且后端面零调用;合法 id 逐字透
// 传(不改写、不规范化),合法路径照旧。
//
// 词形夹具与钉死版本契约同字面(小写 UUID v4,版本位 4、变体位 8)。
const (
	photosTestAssetID  = "00000000-0000-4000-8000-0000000000a1"
	photosTestAssetID2 = "00000000-0000-4000-8000-0000000000a2"
	photosTestAlbumID  = "00000000-0000-4000-8000-0000000000b1"
	photosTestPersonID = "00000000-0000-4000-8000-0000000000c1"
	photosTestLibID    = "00000000-0000-4000-8000-0000000000d1"
)

// photosIDWordShapeRequest 发一个带会话 cookie 的 photos 请求并读回体。
func photosIDWordShapeRequest(t *testing.T, srv *httptest.Server, method, target, body string) (*http.Response, string) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+target, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp, readAll(t, resp)
}

func TestPhotosPathIDWordShape(t *testing.T) {
	// 全部带路径 id 的路由(与 §6.15 路由表一一对应;userId 是 Naslo
	// principal UID,由服务端 mapping 解析为 Immich UUID,不在钉形范围):
	// recorded 是后端面观察位——词形门必须在前,畸形 id 一个字节都到不
	// 了后端面。
	routes := []struct {
		name     string
		method   string
		path     func(id string) string
		body     string
		validID  string
		wantCode int
		recorded func(f *photosBackendFake) string
	}{
		{"asset detail", http.MethodGet, func(id string) string { return "/api/photos/assets/" + id }, "", photosTestAssetID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAssetID }},
		{"asset thumbnail", http.MethodGet, func(id string) string { return "/api/photos/assets/" + id + "/thumbnail" }, "", photosTestAssetID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAssetID }},
		{"asset original", http.MethodGet, func(id string) string { return "/api/photos/assets/" + id + "/original" }, "", photosTestAssetID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAssetID }},
		{"asset video", http.MethodGet, func(id string) string { return "/api/photos/assets/" + id + "/video" }, "", photosTestAssetID, http.StatusPartialContent,
			func(f *photosBackendFake) string { return f.lastAssetID }},
		{"asset update", http.MethodPut, func(id string) string { return "/api/photos/assets/" + id }, `{"description":"beach day"}`, photosTestAssetID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAssetUpdate.id }},
		{"album detail", http.MethodGet, func(id string) string { return "/api/photos/albums/" + id }, "", photosTestAlbumID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAlbumID }},
		{"album patch", http.MethodPatch, func(id string) string { return "/api/photos/albums/" + id }, `{"name":"Renamed"}`, photosTestAlbumID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAlbumPatch.id }},
		{"album delete", http.MethodDelete, func(id string) string { return "/api/photos/albums/" + id }, "", photosTestAlbumID, http.StatusNoContent,
			func(f *photosBackendFake) string { return f.lastAlbumID }},
		{"album assets add", http.MethodPut, func(id string) string { return "/api/photos/albums/" + id + "/assets" },
			`{"assetIds":["` + photosTestAssetID + `"]}`, photosTestAlbumID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAlbumAssets.id }},
		{"album assets remove", http.MethodDelete, func(id string) string { return "/api/photos/albums/" + id + "/assets" },
			`{"assetIds":["` + photosTestAssetID + `"]}`, photosTestAlbumID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAlbumAssets.id }},
		{"album share users", http.MethodGet, func(id string) string { return "/api/photos/albums/" + id + "/share-users" }, "", photosTestAlbumID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAlbumID }},
		{"album share", http.MethodPut, func(id string) string { return "/api/photos/albums/" + id + "/users" },
			`{"userId":"naslo-user-2","role":"viewer"}`, photosTestAlbumID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAlbumShare.id }},
		{"album unshare", http.MethodDelete, func(id string) string { return "/api/photos/albums/" + id + "/users/naslo-user-2" }, "", photosTestAlbumID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastAlbumUnshare.id }},
		{"person detail", http.MethodGet, func(id string) string { return "/api/photos/people/" + id }, "", photosTestPersonID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastPersonID }},
		{"library patch", http.MethodPatch, func(id string) string { return "/api/photos/libraries/" + id }, `{"name":"Archive 2"}`, photosTestLibID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastLibPatch.id }},
		{"library delete", http.MethodDelete, func(id string) string { return "/api/photos/libraries/" + id }, "", photosTestLibID, http.StatusNoContent,
			func(f *photosBackendFake) string { return f.lastLibDeleteID }},
		{"library scan", http.MethodPost, func(id string) string { return "/api/photos/libraries/" + id + "/scan" }, "", photosTestLibID, http.StatusOK,
			func(f *photosBackendFake) string { return f.lastScanID }},
	}

	// 畸形词形:%2F 编码斜杠、编码点段穿越、超长、UUID 家族但版本位错、
	// 大写——逐路由 422 + SCHEMA_INVALID + 后端面零调用。
	malformed := []struct{ name, id string }{
		{"encoded slash", "a%2Fb"},
		{"dot segments", "a%2F..%2F..%2Fusers"},
		{"oversize", strings.Repeat("f", 300)},
		{"non-v4 zero uuid", "00000000-0000-0000-0000-000000000000"},
		{"uppercase uuid", "00000000-0000-4000-8000-0000000000A1"},
	}
	for _, route := range routes {
		for _, bad := range malformed {
			t.Run(route.name+"/"+bad.name, func(t *testing.T) {
				f := &photosBackendFake{}
				_, srv := newPhotosHarness(f)
				defer srv.Close()

				resp, body := photosIDWordShapeRequest(t, srv, route.method, route.path(bad.id), route.body)
				if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "SCHEMA_INVALID") {
					t.Fatalf("malformed id %q = %d %s, want typed 422 SCHEMA_INVALID", bad.id, resp.StatusCode, body)
				}
				if got := route.recorded(f); got != "" {
					t.Fatalf("malformed id %q reached the backend as %q", bad.id, got)
				}
			})
		}
	}

	// 结构性拒答(Go 1.22 mux:字面 .. 段被清洗、空段匹配不上 {id}),
	// 不达后端面即可——责任在 mux 的路由形状,不在词形门。
	t.Run("structurally impossible segments", func(t *testing.T) {
		for _, tc := range []struct{ name, target string }{
			{"literal dot segment", "/api/photos/assets/.."},
			{"empty segment", "/api/photos/assets/"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := &photosBackendFake{}
				_, srv := newPhotosHarness(f)
				defer srv.Close()

				resp, _ := photosIDWordShapeRequest(t, srv, http.MethodGet, tc.target, "")
				if f.lastAssetID != "" {
					t.Fatalf("%s = %d, backend saw id %q", tc.name, resp.StatusCode, f.lastAssetID)
				}
			})
		}
	})

	// 合法 id 对照:逐路由透传逐字一致(不改写),应答照常。
	for _, route := range routes {
		t.Run(route.name+"/valid id verbatim", func(t *testing.T) {
			f := &photosBackendFake{}
			_, srv := newPhotosHarness(f)
			defer srv.Close()

			resp, _ := photosIDWordShapeRequest(t, srv, route.method, route.path(route.validID), route.body)
			if resp.StatusCode != route.wantCode {
				t.Fatalf("valid id %q = %d, want %d", route.validID, resp.StatusCode, route.wantCode)
			}
			if got := route.recorded(f); got != route.validID {
				t.Fatalf("backend saw %q, want verbatim %q", got, route.validID)
			}
		})
	}
}

// TestPhotosUploadRefusesBodyOverBudget 钉 naslo-utgzi ②:上传面有传输层
// 字节上限——超限读体得到 typed 拒绝,不是无界流式。
func TestPhotosUploadBodyCeilingContract(t *testing.T) {
	// 传输层天花板的产品契约(naslo-utgzi ②):有限、远高于任何相机产物
	// (≥1 GiB)、不荒诞(≤16 GiB)——把无界流式滥用的面上限钉在本地。
	// 真实 4 GiB 触达不可在单测内实现;同一读取路径的 413 判定由
	// TestPhotosUploadCeilingAnswersPayloadTooLarge 以收小的预算钉住
	// (naslo-ecpcn ③:此前直通形态得到的是集成层折叠的 409)。
	if MaxPhotosAssetBytes < 1<<30 || MaxPhotosAssetBytes > 16<<30 {
		t.Fatalf("MaxPhotosAssetBytes = %d, want a finite ceiling between 1GiB and 16GiB", MaxPhotosAssetBytes)
	}
}

// TestPhotosLibrariesNonAdminSeesOnlyOwnLibraries 钉 naslo-ecpcn ②:
// GET /api/photos/libraries 是使用权门后的读面,但库管理事实(OwnerID/
// ImportPaths/资产计数)是管理拓扑——非管理主体不得借使用权看到其他
// 主体的图库。裁决:按会话映射主体过滤,非管理只保留自己 owner 的库;
// 管理主体(同 Authorize 事实)看到全部。对照 media 面 naslo-qom4 的
// 「授权先决定可见集合」。
func TestPhotosLibrariesNonAdminSeesOnlyOwnLibraries(t *testing.T) {
	f := &photosBackendFake{
		libs: []PhotosLibraryView{
			{ID: "lib-mine", Name: "Mine", OwnerID: "principal-2", ImportPaths: []string{"/naslo/photos/external/sf-mine"}, AssetCount: 1},
			{ID: "lib-foreign", Name: "Foreign", OwnerID: "principal-1", ImportPaths: []string{"/naslo/photos/external/sf-foreign"}, AssetCount: 9000},
		},
	}
	svc, err := NewPhotosService(PhotosDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-2"}, // 持使用权、无管理权
		Events:       &recordingPhotosChangedPublisher{},
		Authorize:    photosAdminGateFake("principal-1"),
		AuthorizeUse: photosUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/photos/libraries", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("libraries = %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "lib-mine") {
		t.Fatalf("own library missing: %s", body)
	}
	if strings.Contains(body, "lib-foreign") || strings.Contains(body, "sf-foreign") || strings.Contains(body, "9000") {
		t.Fatalf("non-admin libraries answer leaks another subject's library facts: %s", body)
	}

	// 管理主体对照:同一后端事实面,全部图库照常可见(过滤只收窄非管理)。
	adminSvc, err := NewPhotosService(PhotosDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-1"},
		Events:       &recordingPhotosChangedPublisher{},
		Authorize:    photosAdminGateFake("principal-1"),
		AuthorizeUse: photosUsageGateFake("principal-1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	adminSrv := httptest.NewServer(adminSvc.Handler())
	defer adminSrv.Close()
	resp = mediaGet(adminSrv.Client(), adminSrv.URL+"/api/photos/libraries", "good-session")
	body = readAll(t, resp)
	if !strings.Contains(body, "lib-mine") || !strings.Contains(body, "lib-foreign") {
		t.Fatalf("admin libraries answer must keep the full list: %s", body)
	}
}

// readErrorUploadBackend 复刻生产路径的读侧失败折叠:集成层在 multipart
// 写侧 goroutine 读到读错(4 GiB 触顶的 MaxBytesError 在此形态里)后关闭
// 管道,client.Do 只能看到传输错误,UploadAssetStream 折成 DEPENDENCY_
// BLOCKED "unreachable"——API 层若不自己识别触顶,应答就是 409 而非 413。
type readErrorUploadBackend struct{ *photosBackendFake }

func (b readErrorUploadBackend) PhotosUpload(_ context.Context, _ PhotosAuth, _ PhotosUploadMeta,
	_ string, body io.Reader) (PhotosUploadResult, error) {
	if _, err := io.ReadAll(body); err != nil {
		return PhotosUploadResult{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich asset upload is unreachable: %v", err))
	}
	return PhotosUploadResult{ID: "asset-ceiling", Status: "created"}, nil
}

// TestPhotosUploadCeilingAnswersPayloadTooLarge 钉 naslo-ecpcn ③:传输层
// 字节上限触顶必须在 API 层读侧本地答 413 PAYLOAD_TOO_LARGE(tus 桥
// 同款),不得把写侧读错折成集成层的 409 DEPENDENCY_BLOCKED;上限内的
// 上传照常。
func TestPhotosUploadCeilingAnswersPayloadTooLarge(t *testing.T) {
	f := &photosBackendFake{}
	svc, err := NewPhotosService(PhotosDeps{
		Backend:      readErrorUploadBackend{f},
		Sessions:     sessionResolverFake{uid: "principal-1"},
		Events:       &recordingPhotosChangedPublisher{},
		Authorize:    photosAdminGateFake("principal-1"),
		AuthorizeUse: photosUsageGateFake("principal-1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	// 4 GiB 的触顶不可在单测内发送:上限是服务字段(生产值 =
	// MaxPhotosAssetBytes),测试把同一读取路径的预算收小。
	svc.maxUploadBytes = 16
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	post := func(body string) (*http.Response, string) {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/photos/uploads?filename=x.jpg", strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, rerr := srv.Client().Do(req)
		if rerr != nil {
			t.Fatal(rerr)
		}
		return resp, readAll(t, resp)
	}

	resp, body := post(strings.Repeat("x", 17))
	if resp.StatusCode != http.StatusRequestEntityTooLarge || !strings.Contains(body, "PAYLOAD_TOO_LARGE") {
		t.Fatalf("over-ceiling upload = %d %s, want 413 PAYLOAD_TOO_LARGE", resp.StatusCode, body)
	}
	resp, body = post(strings.Repeat("x", 16))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("under-ceiling upload = %d %s, want 201", resp.StatusCode, body)
	}
}
