package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// mediaBackendFake 是 MediaBackend 的假实现(路由契约钉测用;装配层
// 的真实现是 internal/integrations/jellyfin.Service 的适配)。
type mediaBackendFake struct {
	home        MediaHomeView
	libs        []MediaLibraryView
	page        MediaItemsPage
	item        MediaItemView
	search      []MediaItemView
	plan        MediaPlaybackPlan
	scan        MediaScanState
	scanStarts  int
	scanReads   int
	scanLibrary string
	homeReads   int
	lastFilter  MediaItemsFilter
	lastCreate  struct {
		name, collectionType string
		folders              []MediaLibraryFolder
	}
	lastPatch struct {
		id         string
		principals []string
	}
	favState    bool
	playedState bool
	lastReport  MediaPlaybackReport
	lastEvent   string
	// lastPrepare 是 prepare 面的透传观察(naslo-w2uw:版本/轨道选择
	// 参数的逐字投影与缺省零值钉测)。
	lastPrepare MediaPlaybackRequest
	resourceErr error
	servedPath  string
}

// mediaWriteFake 在基线 fake 之上实现二期可选能力面(playlist/collection
// 写面 + 下载出口)。刻意的分层:基线 mediaBackendFake 只实现一期
// MediaBackend——能力门负例(TestMediaCapabilityGates)要求的正是“只
// 实现基线的装配”,与方法同体则负例恒假。
type mediaWriteFake struct {
	*mediaBackendFake
	downloadPlan MediaDownloadPlan
	lastPlCreate struct {
		name    string
		itemIDs []string
	}
	lastPlUpdate struct {
		id, name string
	}
	lastPlItems struct {
		id      string
		itemIDs []string
		verb    string
	}
	lastCollCreate struct {
		name    string
		itemIDs []string
	}
	lastCollItems struct {
		id      string
		itemIDs []string
		verb    string
	}
	lastDownloadID string
}

func (f *mediaBackendFake) MediaHome(ctx context.Context, auth MediaAuth) (MediaHomeView, error) {
	f.homeReads++
	return f.home, nil
}
func (f *mediaBackendFake) MediaLibraries(ctx context.Context, auth MediaAuth) ([]MediaLibraryView, error) {
	return f.libs, nil
}
func (f *mediaBackendFake) MediaCreateLibrary(ctx context.Context, auth MediaAuth, name, collectionType string, folders []MediaLibraryFolder) (MediaLibraryView, error) {
	f.lastCreate.name, f.lastCreate.collectionType, f.lastCreate.folders = name, collectionType, folders
	return MediaLibraryView{LibraryUID: "lib-1", Name: name, CollectionType: collectionType}, nil
}
func (f *mediaBackendFake) MediaUpdateLibraryACL(ctx context.Context, auth MediaAuth, libraryUID string, allowedPrincipals []string) (MediaLibraryView, error) {
	f.lastPatch.id, f.lastPatch.principals = libraryUID, allowedPrincipals
	return MediaLibraryView{LibraryUID: libraryUID, AllowedPrincipals: allowedPrincipals}, nil
}
func (f *mediaBackendFake) MediaDeleteLibrary(ctx context.Context, auth MediaAuth, libraryUID string) error {
	return nil
}
func (f *mediaBackendFake) MediaScanLibrary(ctx context.Context, auth MediaAuth, libraryUID string) (MediaScanState, error) {
	f.scanStarts++
	f.scanLibrary = libraryUID
	return f.scan, nil
}
func (f *mediaBackendFake) MediaScanStatus(ctx context.Context, auth MediaAuth) (MediaScanState, error) {
	f.scanReads++
	return f.scan, nil
}
func (f *mediaBackendFake) MediaItems(ctx context.Context, auth MediaAuth, flt MediaItemsFilter) (MediaItemsPage, error) {
	f.lastFilter = flt
	return f.page, nil
}
func (f *mediaBackendFake) MediaItem(ctx context.Context, auth MediaAuth, itemID string) (MediaItemView, error) {
	return f.item, nil
}
func (f *mediaBackendFake) MediaSearch(ctx context.Context, auth MediaAuth, term string) ([]MediaItemView, error) {
	return f.search, nil
}
func (f *mediaBackendFake) MediaSetFavorite(ctx context.Context, auth MediaAuth, itemID string, on bool) (bool, error) {
	f.favState = on
	return on, nil
}
func (f *mediaBackendFake) MediaSetPlayed(ctx context.Context, auth MediaAuth, itemID string, on bool) (bool, error) {
	f.playedState = on
	return on, nil
}
func (f *mediaBackendFake) MediaPreparePlayback(ctx context.Context, auth MediaAuth, itemID string, req MediaPlaybackRequest) (MediaPlaybackPlan, error) {
	f.lastPrepare = req
	return f.plan, nil
}
func (f *mediaBackendFake) MediaStartPlayback(ctx context.Context, auth MediaAuth, itemID string, r MediaPlaybackReport) error {
	f.lastEvent, f.lastReport = "start", r
	return nil
}
func (f *mediaBackendFake) MediaPlaybackProgress(ctx context.Context, auth MediaAuth, itemID string, r MediaPlaybackReport) error {
	f.lastEvent, f.lastReport = "progress", r
	return nil
}
func (f *mediaBackendFake) MediaStopPlayback(ctx context.Context, auth MediaAuth, itemID string, r MediaPlaybackReport) error {
	f.lastEvent, f.lastReport = "stop", r
	return nil
}
func (f *mediaBackendFake) ServeMediaResource(w http.ResponseWriter, r *http.Request, auth MediaAuth, ticket string) error {
	f.servedPath = r.URL.Path
	if f.resourceErr != nil {
		return f.resourceErr
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write([]byte("chunk"))
	return nil
}

// --- 二期能力面方法(6xx.6.2;接收者是 mediaWriteFake,见其类型注)。

func (f *mediaWriteFake) MediaCreatePlaylist(ctx context.Context, auth MediaAuth, name string, itemIDs []string) (MediaItemView, error) {
	f.lastPlCreate.name, f.lastPlCreate.itemIDs = name, itemIDs
	return MediaItemView{ID: "pl-1", Name: name, Type: "PlaylistFolder", IsFolder: true}, nil
}

func (f *mediaWriteFake) MediaUpdatePlaylist(ctx context.Context, auth MediaAuth, playlistID, name string) (MediaItemView, error) {
	f.lastPlUpdate.id, f.lastPlUpdate.name = playlistID, name
	return MediaItemView{ID: playlistID, Name: name, Type: "PlaylistFolder", IsFolder: true}, nil
}

func (f *mediaWriteFake) MediaDeletePlaylist(ctx context.Context, auth MediaAuth, playlistID string) error {
	f.lastPlUpdate.id = playlistID
	return nil
}

func (f *mediaWriteFake) MediaPlaylistItems(ctx context.Context, auth MediaAuth, playlistID string) (MediaItemsPage, error) {
	f.lastPlItems.id, f.lastPlItems.verb = playlistID, "list"
	return f.page, nil
}

func (f *mediaWriteFake) MediaAddPlaylistItems(ctx context.Context, auth MediaAuth, playlistID string, itemIDs []string) error {
	f.lastPlItems.id, f.lastPlItems.itemIDs, f.lastPlItems.verb = playlistID, itemIDs, "add"
	return nil
}

func (f *mediaWriteFake) MediaRemovePlaylistItems(ctx context.Context, auth MediaAuth, playlistID string, itemIDs []string) error {
	f.lastPlItems.id, f.lastPlItems.itemIDs, f.lastPlItems.verb = playlistID, itemIDs, "remove"
	return nil
}

func (f *mediaWriteFake) MediaCreateCollection(ctx context.Context, auth MediaAuth, name string, itemIDs []string) (MediaItemView, error) {
	f.lastCollCreate.name, f.lastCollCreate.itemIDs = name, itemIDs
	return MediaItemView{ID: "coll-1", Name: name, Type: "BoxSet", IsFolder: true}, nil
}

func (f *mediaWriteFake) MediaDeleteCollection(ctx context.Context, auth MediaAuth, collectionID string) error {
	f.lastCollItems.id, f.lastCollItems.verb = collectionID, "delete"
	return nil
}

func (f *mediaWriteFake) MediaAddCollectionItems(ctx context.Context, auth MediaAuth, collectionID string, itemIDs []string) error {
	f.lastCollItems.id, f.lastCollItems.itemIDs, f.lastCollItems.verb = collectionID, itemIDs, "add"
	return nil
}

func (f *mediaWriteFake) MediaRemoveCollectionItems(ctx context.Context, auth MediaAuth, collectionID string, itemIDs []string) error {
	f.lastCollItems.id, f.lastCollItems.itemIDs, f.lastCollItems.verb = collectionID, itemIDs, "remove"
	return nil
}

func (f *mediaWriteFake) MediaPrepareDownload(ctx context.Context, auth MediaAuth, itemID string) (MediaDownloadPlan, error) {
	f.lastDownloadID = itemID
	if f.downloadPlan.ResourceURL == "" {
		return MediaDownloadPlan{ID: itemID, ResourceURL: "/api/media/resources/dl-" + itemID}, nil
	}
	return f.downloadPlan, nil
}

type sessionResolverFake struct{ uid string }

func (s sessionResolverFake) ResolveSession(rawToken string, now time.Time) (SessionPrincipal, error) {
	if rawToken == "good-session" {
		return SessionPrincipal{UID: s.uid, Name: "alice"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "session invalid")
}

func newMediaHarness(f *mediaBackendFake) (*MediaService, *httptest.Server) {
	return newMediaServiceHarness(f)
}

// newMediaServiceHarness 是装配助手(基线与二期 fake 共用)。
func newMediaServiceHarness(backend MediaBackend) (*MediaService, *httptest.Server) {
	svc, err := NewMediaService(MediaDeps{
		Backend:      backend,
		Sessions:     sessionResolverFake{uid: "principal-1"},
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-1"),
	})
	if err != nil {
		panic(err)
	}
	srv := httptest.NewServer(svc.Handler())
	return svc, srv
}

// mediaAdminGateFake 是测试装配的媒体应用管理授权门 fake(真实门在
// cmd/nasd 装配接 identity 权利事实:持 rights.RightManageMedia 的主体;
// 当前产品词汇下与 audit/bundle 的 admin 门同宽)。uid==adminUID 放行,
// 其余 typed PERMISSION_DENIED 逐字透传——登录会话本身不是授权
// (naslo-6xx.11)。
func mediaAdminGateFake(adminUID string) func(context.Context, string) error {
	return func(_ context.Context, uid string) error {
		if uid == adminUID {
			return nil
		}
		return errs.E(errs.CodePermissionDenied,
			"media: library management requires the media app management right", "principal", uid)
	}
}

// mediaUsageGateFake 是测试装配的媒体应用使用权门 fake(真实门在 cmd/nasd
// 装配接 identity 权利事实:rights.RightUseMedia,当前产品词汇下 = 持产品
// 角色的 NAS 用户主体)。uid==holderUID 放行,其余 typed PERMISSION_DENIED
// 逐字透传。
func mediaUsageGateFake(holderUID string) func(context.Context, string) error {
	return func(_ context.Context, uid string) error {
		if uid == holderUID {
			return nil
		}
		return errs.E(errs.CodePermissionDenied,
			"media: using the media app requires the app usage right", "principal", uid)
	}
}

// 管理授权门(naslo-6xx.11;architecture.md §6.1:官方应用的管理权与用户
// 内容权分开授权,登录会话本身不够):非持权主体的库管理写动词一律
// typed 403 且后端面零调用(门在形状门之前——垃圾体也到不了解码);
// 持权主体(admin)照常直达后端面。读/浏览/播放与个人内容写不经本门
// (TestMediaUserContentUngated)。
func TestMediaManagementGate(t *testing.T) {
	f := &mediaBackendFake{scan: MediaScanState{Running: true, ProgressPercentage: floatPtr(42.5)}}
	svc, err := NewMediaService(MediaDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-2"}, // good-session → 非持权主体
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	// 建库:403 + PERMISSION_DENIED 信封,后端面零调用。
	resp := mediaPost(srv.Client(), srv.URL+"/api/media/libraries", "good-session",
		`{"name":"Movies","collectionType":"movies","folders":[{"id":"sf_movies","mountPath":"/media"}]}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("create as non-holder = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.lastCreate.name != "" {
		t.Fatalf("create reached the backend despite the gate: %+v", f.lastCreate)
	}

	// ACL 保存(PATCH):同拒,后端零调用。
	resp = mediaPatch(srv.Client(), srv.URL+"/api/media/libraries/lib-1", "good-session", `{"allowedPrincipals":["p2"]}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("patch ACL as non-holder = %d %s", resp.StatusCode, body)
	}
	if f.lastPatch.id != "" {
		t.Fatalf("patch reached the backend despite the gate: %+v", f.lastPatch)
	}

	// 删库:403。
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/media/libraries/lib-1", nil)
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
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/libraries/lib-1/scan", "good-session", ``)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("scan trigger as non-holder = %d, want 403", resp.StatusCode)
	}
	// 扫描状态读(naslo-f6jy 起归使用权门,不经管理门):本 harness 的
	// 主体两权皆无,仍 403——钉的是该路由不放会话门裸行;持使用权面的
	// 200 钉在 TestMediaUsageGate。
	resp = mediaGet(srv.Client(), srv.URL+"/api/media/scan", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || f.scanReads != 0 {
		t.Fatalf("scan observation as non-holder = %d, backend reads %d; want 403 and zero reads", resp.StatusCode, f.scanReads)
	}

	// 门先于形状门:垃圾体在拒绝门下是 403,不是 422(授权先于解码裁决)。
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/libraries", "good-session", `{"bogus`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("garbage body under deny gate = %d, want 403 (gate precedes decode)", resp.StatusCode)
	}

	// 持权主体(admin)过门:动词直达后端面。
	svc2, err := NewMediaService(MediaDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-1"},
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv2 := httptest.NewServer(svc2.Handler())
	defer srv2.Close()
	resp = mediaPost(srv2.Client(), srv2.URL+"/api/media/libraries", "good-session",
		`{"name":"Movies","collectionType":"movies","folders":[{"id":"sf_movies","mountPath":"/media"}]}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || f.lastCreate.name != "Movies" {
		t.Fatalf("create as admin = %d %s %+v", resp.StatusCode, body, f.lastCreate)
	}
}

// 应用使用权门(naslo-uw6y;architecture.md §7「nasd 内的应用专用 API 入口
// 在每次请求中复验当前 NAS 会话、用户状态和应用授权」):读面在会话门
// 之外逐请求复验应用授权——无权主体 typed 403 且后端面零调用;持权主体
// 直达;个人内容写面自 naslo-33us 起同挂本门(无权主体拒绝钉在
// TestMediaUsageGateUserContentWrites;持权主体直达钉在
// TestMediaUserContentUngated);管理写动词仍归管理门(持使用权而无管
// 理权的主体照旧 403)。
// 扫描状态读归本门(naslo-f6jy:只读进度面是「使用媒体」的伴随事实——
// 扫描的是用户可见的媒体库;触发扫描的写动词仍在管理门)。
func TestMediaUsageGate(t *testing.T) {
	f := &mediaBackendFake{}
	// 会话主体 principal-2:持使用权、不持管理权(普通用户的产品形状)。
	svc, err := NewMediaService(MediaDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-2"},
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	// 持使用权主体:读面直达后端面。
	resp := mediaGet(srv.Client(), srv.URL+"/api/media/home", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("home as usage holder = %d, want 200", resp.StatusCode)
	}

	// 扫描状态读(naslo-f6jy):持使用权而无管理权的主体照常 200,后端
	// 面恰好一次读——只读进度面不是管理动词。
	f.scan = MediaScanState{Running: true, ProgressPercentage: floatPtr(42.5)}
	holderReads := f.scanReads
	resp = mediaGet(srv.Client(), srv.URL+"/api/media/scan", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"running":true`) {
		t.Fatalf("scan status as usage holder = %d %s, want 200 (usage gate; naslo-f6jy)", resp.StatusCode, body)
	}
	if f.scanReads != holderReads+1 {
		t.Fatalf("scan status backend reads = %d, want %d", f.scanReads, holderReads+1)
	}

	// 无使用权主体(会话有效、应用授权缺席):403 typed,后端面零调用。
	svcDenied, err := NewMediaService(MediaDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-9"},
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srvDenied := httptest.NewServer(svcDenied.Handler())
	defer srvDenied.Close()
	before := f.homeReads
	resp = mediaGet(srvDenied.Client(), srvDenied.URL+"/api/media/home", "good-session")
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("home without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.homeReads != before {
		t.Fatalf("usage-denied home reached the backend %d times, want 0", f.homeReads-before)
	}

	// 无使用权主体读扫描状态(naslo-f6jy):同拒,后端零调用——扫描状
	// 态读与读面同门,不是会话门裸放。
	before = f.scanReads
	resp = mediaGet(srvDenied.Client(), srvDenied.URL+"/api/media/scan", "good-session")
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("scan status without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.scanReads != before {
		t.Fatalf("usage-denied scan status reached the backend %d times, want 0", f.scanReads-before)
	}

	// 管理写动词不因持使用权而放行:仍归管理门(403,后端零调用)。
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/libraries", "good-session",
		`{"name":"Movies","collectionType":"movies","folders":[{"id":"sf_movies","mountPath":"/media"}]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || f.lastCreate.name != "" {
		t.Fatalf("create as usage-holder-without-manage = %d, want 403 and zero backend calls", resp.StatusCode)
	}

	// 个人内容写同挂使用权门(naslo-33us):持使用权主体照常过(favorite,
	// 200)——钉的是不回归;无权主体的拒绝钉在
	// TestMediaUsageGateUserContentWrites。
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/items/i1/favorite", "good-session", ``)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"isFavorite":true`) {
		t.Fatalf("favorite as usage holder = %d %s, want 200", resp.StatusCode, body)
	}
}

// 个人内容写面同挂使用权门(naslo-33us;architecture.md §7「每次请求中
// 复验……应用授权」收口):favorite/played、播放四动词、playlist/collection
// 全 CRUD 与下载铸票面从会话门换 g.usage——无使用权主体(会话有效、应用
// 授权缺席)typed 403 且后端面零调用(铸票面尤其如此:per-app usage
// grants 落地日不得留下绕过点);持权主体照常直达(不回归)。
func TestMediaUsageGateUserContentWrites(t *testing.T) {
	f := &mediaWriteFake{mediaBackendFake: &mediaBackendFake{}}
	svcDenied, err := NewMediaService(MediaDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-9"}, // good-session → 无使用权主体
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srvDenied := httptest.NewServer(svcDenied.Handler())
	defer srvDenied.Close()

	// POST playlists:403 PERMISSION_DENIED,后端面零调用(门先于形状门,
	// 垃圾体也到不了解码)。
	resp := mediaPost(srvDenied.Client(), srvDenied.URL+"/api/media/playlists", "good-session",
		`{"name":"Trip","itemIds":["i1"]}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("playlist create without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.lastPlCreate.name != "" {
		t.Fatalf("usage-denied playlist create reached the backend: %+v", f.lastPlCreate)
	}

	// POST items/{id}/download(下载铸票面):同拒,铸票零调用。
	resp = mediaPost(srvDenied.Client(), srvDenied.URL+"/api/media/items/i1/download", "good-session", ``)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("download mint without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.lastDownloadID != "" {
		t.Fatalf("usage-denied download reached the backend: %s", f.lastDownloadID)
	}

	// favorite(个人内容写动词):同拒,后端零调用。
	resp = mediaPost(srvDenied.Client(), srvDenied.URL+"/api/media/items/i1/favorite", "good-session", ``)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("favorite without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	if f.favState {
		t.Fatalf("usage-denied favorite reached the backend: fav=%v", f.favState)
	}

	// 播放动词(prepare)与 playlist 条目写:同拒。
	resp = mediaPost(srvDenied.Client(), srvDenied.URL+"/api/media/playback/i1/prepare", "good-session", `{}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "PERMISSION_DENIED") {
		t.Fatalf("playback prepare without usage right = %d %s, want 403 PERMISSION_DENIED", resp.StatusCode, body)
	}
	resp = mediaPost(srvDenied.Client(), srvDenied.URL+"/api/media/playlists/pl1/items", "good-session",
		`{"itemIds":["i1"]}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || f.lastPlItems.verb != "" {
		t.Fatalf("playlist items add without usage right = %d %s (backend verb %q), want 403 and zero backend calls",
			resp.StatusCode, body, f.lastPlItems.verb)
	}

	// 持使用权主体(principal-2):写面照常直达——创建 201、铸票 200、
	// favorite 200,不回归。
	svc, err := NewMediaService(MediaDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-2"},
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playlists", "good-session",
		`{"name":"Trip","itemIds":["i1"]}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || f.lastPlCreate.name != "Trip" {
		t.Fatalf("playlist create as usage holder = %d %s, want 201 (no regression)", resp.StatusCode, body)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/items/i1/download", "good-session", ``)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"resourceUrl":"/api/media/resources/dl-i1"`) {
		t.Fatalf("download mint as usage holder = %d %s, want 200 (no regression)", resp.StatusCode, body)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/items/i1/favorite", "good-session", ``)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"isFavorite":true`) {
		t.Fatalf("favorite as usage holder = %d %s, want 200 (no regression)", resp.StatusCode, body)
	}
}

// 使用权门缺席 = 装配错误(naslo-uw6y fail-closed;Authorize 同裁决)。
func TestMediaUsageGateRequiredAtConstruction(t *testing.T) {
	if _, err := NewMediaService(MediaDeps{
		Backend:   &mediaBackendFake{},
		Sessions:  sessionResolverFake{uid: "principal-1"},
		Authorize: mediaAdminGateFake("principal-1"),
	}); !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), "usage authorizer") {
		t.Fatalf("missing usage authorizer = %v, want typed internal refusal", err)
	}
}

// 用户内容权不经过管理门(naslo-6xx.11 验收:普通用户个人浏览、播放状
// 态等依其主体映射和媒体库 ACL 继续授权——那是上游身份 + 库 ACL 的另一
// 条线):同一持使用权而无管理权的主体,读面 200(读面经 naslo-uw6y 的
// 使用权门,不经管理门),favorite/played/播放 prepare 照常到达后端面
// (naslo-33us 起这些写面也过使用权门,本主体持使用权,不回归)。
func TestMediaUserContentUngated(t *testing.T) {
	f := &mediaBackendFake{
		home: MediaHomeView{Resume: []MediaItemView{{ID: "i0", Name: "Feature", Type: "Movie"}}},
		page: MediaItemsPage{Items: []MediaItemView{{ID: "i1", Name: "Feature", Type: "Movie"}}, Total: 1},
		item: MediaItemView{ID: "i1", Name: "Feature", Type: "Movie"},
		plan: MediaPlaybackPlan{PlaySessionID: "ps-1", Method: "DirectPlay", ResourceURL: "/api/media/resources/tkt-1"},
	}
	svc, err := NewMediaService(MediaDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-2"},
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	// 读/浏览面:home、libraries、items、item、search 全部照常 200。
	for _, path := range []string{
		"/api/media/home",
		"/api/media/libraries",
		"/api/media/items?parentId=lib1",
		"/api/media/items/i1",
		"/api/media/search?q=fea",
	} {
		resp := mediaGet(srv.Client(), srv.URL+path, "good-session")
		body := readAll(t, resp)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s as usage holder = %d %s, want 200 (read surface rides the usage gate, not manage)", path, resp.StatusCode, body)
		}
	}

	// 个人内容写:favorite / played / 播放 prepare——非管理动词,照常。
	resp := mediaPost(srv.Client(), srv.URL+"/api/media/items/i1/favorite", "good-session", ``)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !f.favState {
		t.Fatalf("favorite as non-holder = %d fav=%v, want 200 (user-content writes stay ungated)", resp.StatusCode, f.favState)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/items/i1/played", "good-session", ``)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !f.playedState {
		t.Fatalf("played as non-holder = %d played=%v, want 200", resp.StatusCode, f.playedState)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playback/i1/prepare", "good-session",
		`{"containers":["mp4"],"videoCodecs":["h264"],"hls":true,"maxBitrate":1000,"startTimeTicks":0}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"resourceUrl":"/api/media/resources/tkt-1"`) {
		t.Fatalf("playback prepare as non-holder = %d %s", resp.StatusCode, body)
	}
}

func mediaGet(client *http.Client, url, cookie string) *http.Response {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	}
	resp, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	return resp
}

// 会话门:无 cookie / 无效 session 一律 401;有效 session 的主体 UID
// 交给后端面(访问主体由服务端会话决定,§2.1)。
func TestMediaSessionGuard(t *testing.T) {
	_, srv := newMediaHarness(&mediaBackendFake{})
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/media/home", "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-cookie status = %d, want 401", resp.StatusCode)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/media/home", "bogus")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bogus-session status = %d, want 401", resp.StatusCode)
	}
	ok := mediaGet(srv.Client(), srv.URL+"/api/media/home", "good-session")
	ok.Body.Close()
	if ok.StatusCode != http.StatusOK {
		t.Fatalf("good-session status = %d", ok.StatusCode)
	}
}

// 读面契约:home 聚合三读;items 过滤参数逐字透传;search 缺 q = 422。
func TestMediaReadRoutes(t *testing.T) {
	f := &mediaBackendFake{
		home: MediaHomeView{Libraries: []MediaItemView{{ID: "lib1", Name: "Movies", Type: "CollectionFolder", IsFolder: true}}},
		page: MediaItemsPage{Items: []MediaItemView{{ID: "i1", Name: "Feature", Type: "Movie"}}, Total: 1},
		item: MediaItemView{ID: "i1", Name: "Feature", Type: "Movie"},
	}
	_, srv := newMediaHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/media/home", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"resume"`) || !strings.Contains(body, "Movies") {
		t.Fatalf("home = %d %s", resp.StatusCode, body)
	}

	resp = mediaGet(srv.Client(), srv.URL+"/api/media/items?parentId=lib1&recursive=true&types=Movie&limit=5&searchTerm=feat", "good-session")
	body = readAll(t, resp)
	if !strings.Contains(body, `"total":1`) || !strings.Contains(body, `"Feature"`) {
		t.Fatalf("items = %d %s", resp.StatusCode, body)
	}
	if f.lastFilter.ParentID != "lib1" || !f.lastFilter.Recursive || f.lastFilter.IncludeItemTypes != "Movie" ||
		f.lastFilter.SearchTerm != "feat" || f.lastFilter.Limit == nil || *f.lastFilter.Limit != 5 {
		t.Fatalf("filter mapping = %+v", f.lastFilter)
	}

	resp = mediaGet(srv.Client(), srv.URL+"/api/media/items/i1?x=1", "good-session")
	body = readAll(t, resp)
	if !strings.Contains(body, `"id":"i1"`) {
		t.Fatalf("item = %d %s", resp.StatusCode, body)
	}

	resp = mediaGet(srv.Client(), srv.URL+"/api/media/search", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("search without q = %d, want 422", resp.StatusCode)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/media/search?q=fea", "good-session")
	body = readAll(t, resp)
	if !strings.Contains(body, `"items"`) {
		t.Fatalf("search = %d %s", resp.StatusCode, body)
	}

	resp = mediaGet(srv.Client(), srv.URL+"/api/media/items?limit=bogus", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bogus limit = %d, want 422", resp.StatusCode)
	}

	// 页大封顶(naslo-0nr3q):limit 逐字透传上游查询,上限+1 必须在传输
	// 边界被拒且不得到达 backend。
	resp = mediaGet(srv.Client(), srv.URL+"/api/media/items?limit="+strconv.Itoa(MaxMediaListLimit+1), "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("over-cap limit = %d, want 422 (cap %d)", resp.StatusCode, MaxMediaListLimit)
	}
	if f.lastFilter.Limit != nil && *f.lastFilter.Limit > MaxMediaListLimit {
		t.Fatalf("over-cap limit reached the backend: %+v", f.lastFilter)
	}
}

// 库管理契约:POST 201 + 请求体形状;PATCH 只改授权主体;DELETE 204;
// scan 返回真实任务观察。
func TestMediaLibraryRoutes(t *testing.T) {
	f := &mediaBackendFake{scan: MediaScanState{Running: true, ProgressPercentage: floatPtr(42.5)}}
	_, srv := newMediaHarness(f)
	defer srv.Close()

	resp := mediaPost(srv.Client(), srv.URL+"/api/media/libraries", "good-session",
		`{"name":"Movies","collectionType":"movies","folders":[{"id":"sf_movies","mountPath":"/media","allowedPrincipals":["p1"]}]}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || !strings.Contains(body, `"libraryUid":"lib-1"`) {
		t.Fatalf("create = %d %s", resp.StatusCode, body)
	}
	if f.lastCreate.name != "Movies" || len(f.lastCreate.folders) != 1 || f.lastCreate.folders[0].ID != "sf_movies" {
		t.Fatalf("create payload = %+v", f.lastCreate)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/media/libraries", "good-session", `{"name":"NoFolders","collectionType":"movies"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("create without folders = %d, want 422", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodPatch, srv.URL+"/api/media/libraries/lib-1", strings.NewReader(`{"allowedPrincipals":["p2","p3"]}`))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp2, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, resp2)
	if resp2.StatusCode != http.StatusOK || !strings.Contains(body, `"p2"`) {
		t.Fatalf("patch = %d %s", resp2.StatusCode, body)
	}
	if f.lastPatch.id != "lib-1" || len(f.lastPatch.principals) != 2 {
		t.Fatalf("patch payload = %+v", f.lastPatch)
	}

	req, _ = http.NewRequest(http.MethodDelete, srv.URL+"/api/media/libraries/lib-1", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp3, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d", resp3.StatusCode)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/media/libraries/lib-1/scan", "good-session", ``)
	body = readAll(t, resp)
	if !strings.Contains(body, `"running":true`) {
		t.Fatalf("scan = %d %s", resp.StatusCode, body)
	}
	if f.scanStarts != 1 || f.scanLibrary != "lib-1" {
		t.Fatalf("scan trigger = starts %d library %q", f.scanStarts, f.scanLibrary)
	}

	resp = mediaGet(srv.Client(), srv.URL+"/api/media/scan", "good-session")
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"running":true`) {
		t.Fatalf("scan status = %d %s", resp.StatusCode, body)
	}
	if f.scanStarts != 1 || f.scanReads != 1 {
		t.Fatalf("status GET retriggered scan: starts %d reads %d", f.scanStarts, f.scanReads)
	}
}

// 播放契约:prepare 透传能力并回票面 plan;start/progress/stop 校验
// playSessionId 且 204;resources 流式透传 + typed 错误信封。
func TestMediaPlaybackAndResourceRoutes(t *testing.T) {
	f := &mediaBackendFake{plan: MediaPlaybackPlan{PlaySessionID: "ps-1", Method: "DirectPlay",
		ResourceURL: "/api/media/resources/tkt-1"}}
	_, srv := newMediaHarness(f)
	defer srv.Close()

	resp := mediaPost(srv.Client(), srv.URL+"/api/media/playback/i1/prepare", "good-session",
		`{"containers":["mp4"],"videoCodecs":["h264"],"hls":true,"maxBitrate":1000,"startTimeTicks":0}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"resourceUrl":"/api/media/resources/tkt-1"`) {
		t.Fatalf("prepare = %d %s", resp.StatusCode, body)
	}

	// 未知字段 = 422(严格解码)。
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playback/i1/start", "good-session",
		`{"playSessionId":"ps-1","bogusField":1}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field = %d, want 422", resp.StatusCode)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playback/i1/start", "good-session",
		`{"playSessionId":"ps-1","positionTicks":10,"isPaused":false,"playMethod":"DirectPlay"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || f.lastEvent != "start" || f.lastReport.PlaySessionID != "ps-1" {
		t.Fatalf("start = %d event=%s report=%+v", resp.StatusCode, f.lastEvent, f.lastReport)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playback/i1/progress", "good-session", `{"playSessionId":"ps-1"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || f.lastEvent != "progress" {
		t.Fatalf("progress = %d event=%s", resp.StatusCode, f.lastEvent)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playback/i1/stop", "good-session", `{"playSessionId":"ps-1"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || f.lastEvent != "stop" {
		t.Fatalf("stop = %d event=%s", resp.StatusCode, f.lastEvent)
	}

	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playback/i1/stop", "good-session", `{}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("stop without playSessionId = %d, want 422", resp.StatusCode)
	}

	// resources:200/206 透传;typed 错误信封(mediaError detail)。
	f.resourceErr = nil
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/media/resources/tkt-9", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp2, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, resp2)
	if resp2.StatusCode != http.StatusPartialContent || body != "chunk" || resp2.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("resource = %d %q %q", resp2.StatusCode, body, resp2.Header.Get("Content-Type"))
	}
	if f.servedPath != "/api/media/resources/tkt-9" {
		t.Fatalf("backend saw path %q", f.servedPath)
	}

	f.resourceErr = errs.E(errs.CodeNotFound, "media resource ticket is unknown or expired", "mediaError", "resource_expired")
	resp2, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, resp2)
	if resp2.StatusCode != http.StatusNotFound || !strings.Contains(body, "resource_expired") {
		t.Fatalf("resource error = %d %s", resp2.StatusCode, body)
	}

	// 上游 403 typed 透传(绝不在 API 层换凭据——本面无凭据知识)。
	f.resourceErr = errs.E(errs.CodePermissionDenied, "jellyfin denied the request")
	resp2, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusForbidden {
		t.Fatalf("resource 403 = %d", resp2.StatusCode)
	}
}

func mediaPost(client *http.Client, url, cookie, body string) *http.Response {
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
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

// mediaPatch/mediaDelete 是 unsafe 方法的请求助手(PATCH/DELETE 面)。
func mediaPatch(client *http.Client, url, cookie, body string) *http.Response {
	req, _ := http.NewRequest(http.MethodPatch, url, strings.NewReader(body))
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

func mediaDeleteBody(client *http.Client, url, cookie, body string) *http.Response {
	req, _ := http.NewRequest(http.MethodDelete, url, strings.NewReader(body))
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

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	// fail loud(naslo-5omdh):读体错误不得与 EOF 同待遇——静默截断体会
	// 以解析失败或宽松断言仍绿,掩盖短体/连接掐断。
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func floatPtr(v float64) *float64 { return &v }

// ===== 二期路由(6xx.6.2):playlist/collection 写面、streams 投影、
// 下载出口。契约纪律与一期同:会话门前置、errs 信封、向后兼容增量
// (既有 17 路由与 wire 字段不动)。=====

// playlist/collection 写面:创建 201 + 名字必填;改名 PATCH;增删条目
// 204 + itemIds 必填;条目读面 {items,total};删除 204。
func TestMediaPlaylistAndCollectionRoutes(t *testing.T) {
	f := &mediaWriteFake{mediaBackendFake: &mediaBackendFake{
		page: MediaItemsPage{Items: []MediaItemView{{ID: "i1", Name: "Feature", Type: "Episode"}}, Total: 1}}}
	_, srv := newMediaServiceHarness(f)
	defer srv.Close()

	// 创建 playlist(201,携带 itemIds)。
	resp := mediaPost(srv.Client(), srv.URL+"/api/media/playlists", "good-session",
		`{"name":"Alpha","itemIds":["i1","i2"]}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || !strings.Contains(body, `"id":"pl-1"`) || !strings.Contains(body, `"type":"PlaylistFolder"`) {
		t.Fatalf("playlist create = %d %s", resp.StatusCode, body)
	}
	if f.lastPlCreate.name != "Alpha" || len(f.lastPlCreate.itemIDs) != 2 {
		t.Fatalf("playlist create payload = %+v", f.lastPlCreate)
	}
	// 名字缺失 = 422。
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playlists", "good-session", `{"itemIds":["i1"]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("playlist create without name = %d, want 422", resp.StatusCode)
	}

	// 改名(PATCH 读-改-写回语义在集成面;本面只透传名字)。
	resp = mediaPatch(srv.Client(), srv.URL+"/api/media/playlists/pl-1", "good-session", `{"name":"Beta"}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"name":"Beta"`) {
		t.Fatalf("playlist patch = %d %s", resp.StatusCode, body)
	}
	if f.lastPlUpdate.id != "pl-1" || f.lastPlUpdate.name != "Beta" {
		t.Fatalf("playlist patch payload = %+v", f.lastPlUpdate)
	}
	resp = mediaPatch(srv.Client(), srv.URL+"/api/media/playlists/pl-1", "good-session", `{"name":"  "}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("playlist patch blank name = %d, want 422", resp.StatusCode)
	}

	// 增条目(204)。
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playlists/pl-1/items", "good-session", `{"itemIds":["i2"]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || f.lastPlItems.verb != "add" || f.lastPlItems.id != "pl-1" ||
		len(f.lastPlItems.itemIDs) != 1 || f.lastPlItems.itemIDs[0] != "i2" {
		t.Fatalf("playlist add = %d %+v", resp.StatusCode, f.lastPlItems)
	}
	// 空 itemIds = 422。
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playlists/pl-1/items", "good-session", `{"itemIds":[]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("playlist add empty itemIds = %d, want 422", resp.StatusCode)
	}

	// 条目读面(GET /playlists/{id}/items → {items,total})。
	resp = mediaGet(srv.Client(), srv.URL+"/api/media/playlists/pl-1/items", "good-session")
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"total":1`) || f.lastPlItems.verb != "list" {
		t.Fatalf("playlist items = %d %s verb=%s", resp.StatusCode, body, f.lastPlItems.verb)
	}

	// 删条目(DELETE 带 body,204)。
	resp = mediaDeleteBody(srv.Client(), srv.URL+"/api/media/playlists/pl-1/items", "good-session", `{"itemIds":["i2"]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || f.lastPlItems.verb != "remove" || len(f.lastPlItems.itemIDs) != 1 {
		t.Fatalf("playlist remove = %d %+v", resp.StatusCode, f.lastPlItems)
	}

	// 删 playlist(204)。
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/media/playlists/pl-1", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp2, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("playlist delete = %d", resp2.StatusCode)
	}

	// collection 同族:创建/增删条目/删除。
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/collections", "good-session",
		`{"name":"Coll","itemIds":["i1"]}`)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusCreated || !strings.Contains(body, `"type":"BoxSet"`) {
		t.Fatalf("collection create = %d %s", resp.StatusCode, body)
	}
	if f.lastCollCreate.name != "Coll" || len(f.lastCollCreate.itemIDs) != 1 {
		t.Fatalf("collection create payload = %+v", f.lastCollCreate)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/collections/coll-1/items", "good-session", `{"itemIds":["i2"]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || f.lastCollItems.verb != "add" || f.lastCollItems.id != "coll-1" {
		t.Fatalf("collection add = %d %+v", resp.StatusCode, f.lastCollItems)
	}
	resp = mediaDeleteBody(srv.Client(), srv.URL+"/api/media/collections/coll-1/items", "good-session", `{"itemIds":["i2"]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || f.lastCollItems.verb != "remove" {
		t.Fatalf("collection remove = %d %+v", resp.StatusCode, f.lastCollItems)
	}
	req, _ = http.NewRequest(http.MethodDelete, srv.URL+"/api/media/collections/coll-1", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp2, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("collection delete = %d", resp2.StatusCode)
	}

	// 会话门:无 cookie 一律 401(写路由与一期同门)。
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playlists", "", `{"name":"X"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("playlist create no session = %d, want 401", resp.StatusCode)
	}
}

// streams 投影:MediaItemView 的 streams 字段位是可选增量(item 详情带
// 清单,列表不带也不破既有消费方);字段形状逐字(§5.6 选择器词汇)。
func TestMediaStreamsProjection(t *testing.T) {
	f := &mediaBackendFake{
		item: MediaItemView{ID: "i1", Name: "Feature", Type: "Movie", Streams: []MediaStreamView{
			{Index: 0, Type: "Video", Codec: "h264"},
			{Index: 1, Type: "Audio", Codec: "aac", Language: "eng", DisplayTitle: "English Stereo", IsDefault: true, Channels: intPtr(2)},
			{Index: 2, Type: "Subtitle", Codec: "mov_text", Language: "eng", IsExternal: true},
		}},
	}
	_, srv := newMediaHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/media/items/i1", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("item = %d", resp.StatusCode)
	}
	for _, want := range []string{
		`"streams":[`,
		`"index":0`, `"type":"Video"`, `"codec":"h264"`,
		`"type":"Audio"`, `"language":"eng"`, `"displayTitle":"English Stereo"`, `"isDefault":true`, `"channels":2`,
		`"type":"Subtitle"`, `"isExternal":true`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("streams wire shape missing %s in %s", want, body)
		}
	}
	// 无 streams 的条目:字段位省略(向后兼容,既有消费方零变化)。
	f.item = MediaItemView{ID: "i2", Name: "Folder", Type: "CollectionFolder", IsFolder: true}
	resp = mediaGet(srv.Client(), srv.URL+"/api/media/items/i2", "good-session")
	body = readAll(t, resp)
	if strings.Contains(body, "streams") {
		t.Fatalf("streams key must be omitted when absent: %s", body)
	}
}

// 版本/轨道选择参数透传(naslo-w2uw):prepare 面新增三个可选字段,逐字
// 投影到后端面(媒体源的 typed 拒绝在集成面,本面只搬运);缺省(不带
// 新字段的既有请求体)= 零值——历史请求路径逐字节保持。
func TestMediaPlaybackPrepareSelectionParams(t *testing.T) {
	f := &mediaBackendFake{plan: MediaPlaybackPlan{PlaySessionID: "ps-1", Method: "DirectPlay",
		ResourceURL: "/api/media/resources/tkt-1"}}
	_, srv := newMediaHarness(f)
	defer srv.Close()

	// 带选择参数:逐字透传(字幕 -1 是上游"关"词汇,合法取值)。
	resp := mediaPost(srv.Client(), srv.URL+"/api/media/playback/i1/prepare", "good-session",
		`{"containers":["mp4"],"hls":true,"startTimeTicks":0,"mediaSourceId":"src-9","audioStreamIndex":2,"subtitleStreamIndex":-1}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"resourceUrl":"/api/media/resources/tkt-1"`) {
		t.Fatalf("prepare with selection = %d %s", resp.StatusCode, body)
	}
	got := f.lastPrepare
	if got.MediaSourceID != "src-9" || got.AudioStreamIndex == nil || *got.AudioStreamIndex != 2 ||
		got.SubtitleStreamIndex == nil || *got.SubtitleStreamIndex != -1 {
		t.Fatalf("selection params = %+v, want src-9/2/-1 verbatim", got)
	}

	// 缺省(既有请求体,无新字段)= 零值:历史行为逐字节保持。
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/playback/i1/prepare", "good-session",
		`{"containers":["mp4"],"hls":true,"startTimeTicks":0}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("default prepare = %d", resp.StatusCode)
	}
	got = f.lastPrepare
	if got.MediaSourceID != "" || got.AudioStreamIndex != nil || got.SubtitleStreamIndex != nil {
		t.Fatalf("default prepare must keep zero selection params: %+v", got)
	}
}

// MediaSources 投影(naslo-w2uw):多版本条目的详情 wire 面透出
// mediaSources(id/name/container/runtimeTicks;name 是版本名);缺席时
// 字段位省略——与 streams 增量同款向后兼容纪律。
func TestMediaMediaSourcesProjection(t *testing.T) {
	runtime := int64(7_200_000_000_00)
	f := &mediaBackendFake{
		item: MediaItemView{ID: "i1", Name: "Feature", Type: "Movie", MediaSources: []MediaSourceView{
			{ID: "src-1", Name: "1080p", Container: "mp4", RuntimeTicks: &runtime},
			{ID: "src-2", Name: "4K REMUX", Container: "mkv"},
		}},
	}
	_, srv := newMediaHarness(f)
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/media/items/i1", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("item = %d", resp.StatusCode)
	}
	for _, want := range []string{
		`"mediaSources":[`,
		`"id":"src-1"`, `"name":"1080p"`, `"container":"mp4"`, `"runtimeTicks":720000000000`,
		`"id":"src-2"`, `"name":"4K REMUX"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("mediaSources wire shape missing %s in %s", want, body)
		}
	}
	// 缺席 = 字段位省略(既有消费方零变化)。
	f.item = MediaItemView{ID: "i2", Name: "Single", Type: "Movie"}
	resp = mediaGet(srv.Client(), srv.URL+"/api/media/items/i2", "good-session")
	body = readAll(t, resp)
	if strings.Contains(body, "mediaSources") {
		t.Fatalf("mediaSources key must be omitted when absent: %s", body)
	}
}

// 下载出口:POST /items/{id}/download 回票面资源路由(§5.8 网关同机制,
// 无上游 URL/token);上游越权 403 typed 透传。
func TestMediaDownloadRoute(t *testing.T) {
	f := &mediaWriteFake{mediaBackendFake: &mediaBackendFake{}}
	_, srv := newMediaServiceHarness(f)
	defer srv.Close()

	resp := mediaPost(srv.Client(), srv.URL+"/api/media/items/i1/download", "good-session", ``)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"id":"i1"`) ||
		!strings.Contains(body, `"resourceUrl":"/api/media/resources/dl-i1"`) {
		t.Fatalf("download = %d %s", resp.StatusCode, body)
	}
	if f.lastDownloadID != "i1" {
		t.Fatalf("download item id = %q", f.lastDownloadID)
	}
	if strings.Contains(body, "http://") || strings.Contains(body, "upstream") {
		t.Fatalf("download plan must not leak an upstream URL: %s", body)
	}

	// 上游权限拒绝(EnableContentDownloading=false 的 typed 403)透传:
	// MediaPrepareDownload 的拒绝变体 fake。
	f2 := &denyingDownloadFake{}
	svc, err := NewMediaService(MediaDeps{Backend: f2, Sessions: sessionResolverFake{uid: "principal-1"},
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-1")})
	if err != nil {
		t.Fatal(err)
	}
	srv2 := httptest.NewServer(svc.Handler())
	defer srv2.Close()
	resp = mediaPost(srv2.Client(), srv2.URL+"/api/media/items/i1/download", "good-session", ``)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "jellyfin denied the request") {
		t.Fatalf("download denial = %d %s", resp.StatusCode, body)
	}
}

// 能力缺席(旧装配只实现基线 MediaBackend):二期路由在,typed
// NOT_IMPLEMENTED 拒绝——不 404、不静默、编译不破旧装配(装配交接)。
func TestMediaCapabilityGates(t *testing.T) {
	svc, err := NewMediaService(MediaDeps{
		Backend:      &mediaBackendFake{},
		Sessions:     sessionResolverFake{uid: "principal-1"},
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	resp := mediaPost(srv.Client(), srv.URL+"/api/media/playlists", "good-session", `{"name":"X"}`)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusNotImplemented || !strings.Contains(body, "NOT_IMPLEMENTED") {
		t.Fatalf("playlist create on writeless backend = %d %s", resp.StatusCode, body)
	}
	resp = mediaGet(srv.Client(), srv.URL+"/api/media/playlists/pl-1/items", "good-session")
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("playlist items on writeless backend = %d %s", resp.StatusCode, body)
	}
	resp = mediaPost(srv.Client(), srv.URL+"/api/media/items/i1/download", "good-session", ``)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("download on egress-less backend = %d %s", resp.StatusCode, body)
	}
	// 基线读面不受能力面缺席影响。
	resp = mediaGet(srv.Client(), srv.URL+"/api/media/home", "good-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("home on writeless backend = %d", resp.StatusCode)
	}
}

func intPtr(v int) *int { return &v }

// denyingDownloadFake 是 MediaPrepareDownload 的 typed 拒绝变体(上游
// EnableContentDownloading=false 的 403 透传钉)。
type denyingDownloadFake struct{ *mediaBackendFake }

func (f *denyingDownloadFake) MediaPrepareDownload(ctx context.Context, auth MediaAuth, itemID string) (MediaDownloadPlan, error) {
	return MediaDownloadPlan{}, errs.E(errs.CodePermissionDenied, "jellyfin denied the request")
}

// TestMediaLibrariesListStripsAdminShapeForNonAdmin 钉住库列表读面的管理
// 形态字段裁剪(naslo-qom4):列表本身是使用权伴随事实(home 视图 join
// collectionType),但 MountPath/SharedFolders/AllowedPrincipals 是管理配
// 置——非管理主体拿到的是完整管理拓扑侦察面;§11.1『主体无权知道的
// 路径/入口不泄漏』。管理员照常全字段。
func TestMediaLibrariesListStripsAdminShapeForNonAdmin(t *testing.T) {
	f := &mediaBackendFake{libs: []MediaLibraryView{{
		LibraryUID: "lib-1", Name: "Movies", CollectionType: "movies",
		MountPath: "/srv/spaces/media/movies", SharedFolders: []string{"folder-1"},
		AllowedPrincipals: []string{"usr-a", "usr-b"},
	}}}
	// principal-1 = 管理员;principal-2 = 仅使用权(naslo-6xx.11 面先例)。
	svc, err := NewMediaService(MediaDeps{
		Backend:      f,
		Sessions:     sessionResolverFake{uid: "principal-2"},
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	resp := mediaGet(srv.Client(), srv.URL+"/api/media/libraries", "good-session")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET libraries as usage holder = %d %s, want 200", resp.StatusCode, body)
	}
	for _, leak := range []string{"/srv/spaces/media/movies", "folder-1", "usr-a", "usr-b"} {
		if strings.Contains(body, leak) {
			t.Fatalf("non-admin libraries list leaks admin-shape fact %q: %s", leak, body)
		}
	}
	// 键名是公开 wire 契约(apidoc),不是资源事实;钉住值被清空。
	for _, emptied := range []string{
		`"mountPath":""`,
		`"sharedFolders":null`,
		`"allowedPrincipals":null`,
	} {
		if !strings.Contains(body, emptied) {
			t.Fatalf("non-admin libraries list must carry emptied admin-shape fields, want %s in %s", emptied, body)
		}
	}
	if !strings.Contains(body, "lib-1") || !strings.Contains(body, "movies") {
		t.Fatalf("non-admin libraries list lost usage facts: %s", body)
	}

	// 管理员同一读面:全字段(home join 语义与管理视图都不回退)。
	// 新 fake:非管理腿的就地裁剪已改写上一个 fake 的底层数组。
	adminF := &mediaBackendFake{libs: []MediaLibraryView{{
		LibraryUID: "lib-1", Name: "Movies", CollectionType: "movies",
		MountPath: "/srv/spaces/media/movies", SharedFolders: []string{"folder-1"},
		AllowedPrincipals: []string{"usr-a", "usr-b"},
	}}}
	adminSvc, err := NewMediaService(MediaDeps{
		Backend:      adminF,
		Sessions:     sessionResolverFake{uid: "principal-1"},
		Authorize:    mediaAdminGateFake("principal-1"),
		AuthorizeUse: mediaUsageGateFake("principal-1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	adminSrv := httptest.NewServer(adminSvc.Handler())
	defer adminSrv.Close()
	resp = mediaGet(adminSrv.Client(), adminSrv.URL+"/api/media/libraries", "good-session")
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "/srv/spaces/media/movies") || !strings.Contains(body, "usr-a") {
		t.Fatalf("admin libraries list lost admin facts: %d %s", resp.StatusCode, body)
	}
}
