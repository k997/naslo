package api

// media_id_shape_test.go — media 面路径 {id} 词形门钉测(naslo-p26v;
// architecture.md §7「不接受客户端提供任意上游目标」,photos 面
// photosIDShape/photosRequireID 的 naslo-x547 先例同型):Go 1.22 mux 的
// {id} 按转义路径逐段匹配、PathValue 返回解码值,%2F、编码点段、%3F、
// %23 可令 id 携带 /、../、?、# 进入 Jellyfin 合同层的裸 baseURL+path
// 拼接,改写上游路由。本批钉死 media 全部 {id} 路由:畸形 id typed 422
// 且后端面零调用;合法词形 id 逐字透传(不改写、不规范化),应答照旧。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// mediaShapeProbe 是 media 全后端面的调用计数探针:一次实现 MediaBackend
// 与三个可选能力面(collections/egress/shows),每次后端面方法调用追加
// 一行「方法:id」。词形门的验收不看状态码:畸形 id 必须一个后端面方法
// 都进不去(len(calls)==0);合法 id 的逐字透传从同一行观察。
type mediaShapeProbe struct {
	calls []string
}

func (p *mediaShapeProbe) rec(method, id string) {
	p.calls = append(p.calls, method+":"+id)
}

// observed 返回后端面对某方法的最近调用 id(无调用 = 空串)。
func (p *mediaShapeProbe) observed(method string) string {
	for _, c := range p.calls {
		if strings.HasPrefix(c, method+":") {
			return strings.TrimPrefix(c, method+":")
		}
	}
	return ""
}

func (p *mediaShapeProbe) MediaHome(_ context.Context, _ MediaAuth) (MediaHomeView, error) {
	p.rec("MediaHome", "")
	return MediaHomeView{}, nil
}
func (p *mediaShapeProbe) MediaLibraries(_ context.Context, _ MediaAuth) ([]MediaLibraryView, error) {
	p.rec("MediaLibraries", "")
	return nil, nil
}
func (p *mediaShapeProbe) MediaCreateLibrary(_ context.Context, _ MediaAuth, name, collectionType string, _ []MediaLibraryFolder) (MediaLibraryView, error) {
	p.rec("MediaCreateLibrary", name+"/"+collectionType)
	return MediaLibraryView{}, nil
}
func (p *mediaShapeProbe) MediaUpdateLibraryACL(_ context.Context, _ MediaAuth, libraryUID string, _ []string) (MediaLibraryView, error) {
	p.rec("MediaUpdateLibraryACL", libraryUID)
	return MediaLibraryView{}, nil
}
func (p *mediaShapeProbe) MediaDeleteLibrary(_ context.Context, _ MediaAuth, libraryUID string) error {
	p.rec("MediaDeleteLibrary", libraryUID)
	return nil
}
func (p *mediaShapeProbe) MediaScanLibrary(_ context.Context, _ MediaAuth, libraryUID string) (MediaScanState, error) {
	p.rec("MediaScanLibrary", libraryUID)
	return MediaScanState{}, nil
}
func (p *mediaShapeProbe) MediaScanStatus(_ context.Context, _ MediaAuth) (MediaScanState, error) {
	p.rec("MediaScanStatus", "")
	return MediaScanState{}, nil
}
func (p *mediaShapeProbe) MediaItems(_ context.Context, _ MediaAuth, _ MediaItemsFilter) (MediaItemsPage, error) {
	p.rec("MediaItems", "")
	return MediaItemsPage{}, nil
}
func (p *mediaShapeProbe) MediaItem(_ context.Context, _ MediaAuth, itemID string) (MediaItemView, error) {
	p.rec("MediaItem", itemID)
	return MediaItemView{}, nil
}
func (p *mediaShapeProbe) MediaSearch(_ context.Context, _ MediaAuth, _ string) ([]MediaItemView, error) {
	p.rec("MediaSearch", "")
	return nil, nil
}
func (p *mediaShapeProbe) MediaSetFavorite(_ context.Context, _ MediaAuth, itemID string, on bool) (bool, error) {
	p.rec("MediaSetFavorite", itemID)
	return on, nil
}
func (p *mediaShapeProbe) MediaSetPlayed(_ context.Context, _ MediaAuth, itemID string, on bool) (bool, error) {
	p.rec("MediaSetPlayed", itemID)
	return on, nil
}
func (p *mediaShapeProbe) MediaPreparePlayback(_ context.Context, _ MediaAuth, itemID string, _ MediaPlaybackRequest) (MediaPlaybackPlan, error) {
	p.rec("MediaPreparePlayback", itemID)
	return MediaPlaybackPlan{}, nil
}
func (p *mediaShapeProbe) MediaStartPlayback(_ context.Context, _ MediaAuth, itemID string, _ MediaPlaybackReport) error {
	p.rec("MediaStartPlayback", itemID)
	return nil
}
func (p *mediaShapeProbe) MediaPlaybackProgress(_ context.Context, _ MediaAuth, itemID string, _ MediaPlaybackReport) error {
	p.rec("MediaPlaybackProgress", itemID)
	return nil
}
func (p *mediaShapeProbe) MediaStopPlayback(_ context.Context, _ MediaAuth, itemID string, _ MediaPlaybackReport) error {
	p.rec("MediaStopPlayback", itemID)
	return nil
}
func (p *mediaShapeProbe) ServeMediaResource(_ http.ResponseWriter, _ *http.Request, _ MediaAuth, ticket string) error {
	p.rec("ServeMediaResource", ticket)
	return nil
}

// —— 二期能力面(collections/egress)——

func (p *mediaShapeProbe) MediaCreatePlaylist(_ context.Context, _ MediaAuth, _ string, _ []string) (MediaItemView, error) {
	p.rec("MediaCreatePlaylist", "")
	return MediaItemView{}, nil
}
func (p *mediaShapeProbe) MediaUpdatePlaylist(_ context.Context, _ MediaAuth, playlistID, _ string) (MediaItemView, error) {
	p.rec("MediaUpdatePlaylist", playlistID)
	return MediaItemView{}, nil
}
func (p *mediaShapeProbe) MediaDeletePlaylist(_ context.Context, _ MediaAuth, playlistID string) error {
	p.rec("MediaDeletePlaylist", playlistID)
	return nil
}
func (p *mediaShapeProbe) MediaPlaylistItems(_ context.Context, _ MediaAuth, playlistID string) (MediaItemsPage, error) {
	p.rec("MediaPlaylistItems", playlistID)
	return MediaItemsPage{}, nil
}
func (p *mediaShapeProbe) MediaAddPlaylistItems(_ context.Context, _ MediaAuth, playlistID string, _ []string) error {
	p.rec("MediaAddPlaylistItems", playlistID)
	return nil
}
func (p *mediaShapeProbe) MediaRemovePlaylistItems(_ context.Context, _ MediaAuth, playlistID string, _ []string) error {
	p.rec("MediaRemovePlaylistItems", playlistID)
	return nil
}
func (p *mediaShapeProbe) MediaCreateCollection(_ context.Context, _ MediaAuth, _ string, _ []string) (MediaItemView, error) {
	p.rec("MediaCreateCollection", "")
	return MediaItemView{}, nil
}
func (p *mediaShapeProbe) MediaDeleteCollection(_ context.Context, _ MediaAuth, collectionID string) error {
	p.rec("MediaDeleteCollection", collectionID)
	return nil
}
func (p *mediaShapeProbe) MediaAddCollectionItems(_ context.Context, _ MediaAuth, collectionID string, _ []string) error {
	p.rec("MediaAddCollectionItems", collectionID)
	return nil
}
func (p *mediaShapeProbe) MediaRemoveCollectionItems(_ context.Context, _ MediaAuth, collectionID string, _ []string) error {
	p.rec("MediaRemoveCollectionItems", collectionID)
	return nil
}
func (p *mediaShapeProbe) MediaPrepareDownload(_ context.Context, _ MediaAuth, itemID string) (MediaDownloadPlan, error) {
	p.rec("MediaPrepareDownload", itemID)
	return MediaDownloadPlan{}, nil
}

// —— 三期能力面(shows)——

func (p *mediaShapeProbe) MediaNextUp(_ context.Context, _ MediaAuth, _ MediaNextUpFilter) (MediaItemsPage, error) {
	p.rec("MediaNextUp", "")
	return MediaItemsPage{}, nil
}
func (p *mediaShapeProbe) MediaSimilar(_ context.Context, _ MediaAuth, itemID string) (MediaItemsPage, error) {
	p.rec("MediaSimilar", itemID)
	return MediaItemsPage{}, nil
}
func (p *mediaShapeProbe) MediaSeasons(_ context.Context, _ MediaAuth, seriesID string) (MediaItemsPage, error) {
	p.rec("MediaSeasons", seriesID)
	return MediaItemsPage{}, nil
}
func (p *mediaShapeProbe) MediaEpisodes(_ context.Context, _ MediaAuth, seriesID, _ string) (MediaItemsPage, error) {
	// seasonId 是 query 词,不在路径 id 词形门范围;观察词只记路径 id。
	p.rec("MediaEpisodes", seriesID)
	return MediaItemsPage{}, nil
}

// mediaShapeRequest 发一个带会话 cookie 的 media 请求并读回体。
func mediaShapeRequest(t *testing.T, srv *httptest.Server, method, target, body string) (*http.Response, string) {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+target, rdr)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp, readAll(t, resp)
}

// TestMediaPathIDWordShape 走真实路由器(httptest + MediaService.Handler)
// 逐路由钉死:畸形 id(%2F 编码斜杠、编码点段、%3F、%23)→ typed 422
// SCHEMA_INVALID 且后端面零调用;合法词形 id 逐字透传、应答照旧。
func TestMediaPathIDWordShape(t *testing.T) {
	// mediaValidID 是词形合法对照(字母大小写/数字/-/_ 全覆盖; Jellyfin
	// item id 词域内),逐字透传断言用它。
	const mediaValidID = "abc-DEF_012"

	routes := []struct {
		name    string
		method  string
		path    func(id string) string
		body    string
		backend string // 后端面方法名(零调用与逐字透传的观察词)
		want    int
	}{
		// 一期(6xx.6):item 读写与播放状态、库管理、播放三事件。
		{"item detail", http.MethodGet, func(id string) string { return "/api/media/items/" + id }, "", "MediaItem", http.StatusOK},
		{"item favorite on", http.MethodPost, func(id string) string { return "/api/media/items/" + id + "/favorite" }, "", "MediaSetFavorite", http.StatusOK},
		{"item favorite off", http.MethodDelete, func(id string) string { return "/api/media/items/" + id + "/favorite" }, "", "MediaSetFavorite", http.StatusOK},
		{"item played on", http.MethodPost, func(id string) string { return "/api/media/items/" + id + "/played" }, "", "MediaSetPlayed", http.StatusOK},
		{"item played off", http.MethodDelete, func(id string) string { return "/api/media/items/" + id + "/played" }, "", "MediaSetPlayed", http.StatusOK},
		{"playback prepare", http.MethodPost, func(id string) string { return "/api/media/playback/" + id + "/prepare" },
			`{"containers":["mp4"],"hls":true,"startTimeTicks":0}`, "MediaPreparePlayback", http.StatusOK},
		{"playback start", http.MethodPost, func(id string) string { return "/api/media/playback/" + id + "/start" },
			`{"playSessionId":"ps-1"}`, "MediaStartPlayback", http.StatusNoContent},
		{"playback progress", http.MethodPost, func(id string) string { return "/api/media/playback/" + id + "/progress" },
			`{"playSessionId":"ps-1"}`, "MediaPlaybackProgress", http.StatusNoContent},
		{"playback stop", http.MethodPost, func(id string) string { return "/api/media/playback/" + id + "/stop" },
			`{"playSessionId":"ps-1"}`, "MediaStopPlayback", http.StatusNoContent},
		{"library ACL patch", http.MethodPatch, func(id string) string { return "/api/media/libraries/" + id },
			`{"allowedPrincipals":["p2"]}`, "MediaUpdateLibraryACL", http.StatusOK},
		{"library delete", http.MethodDelete, func(id string) string { return "/api/media/libraries/" + id }, "", "MediaDeleteLibrary", http.StatusNoContent},
		{"library scan", http.MethodPost, func(id string) string { return "/api/media/libraries/" + id + "/scan" }, "", "MediaScanLibrary", http.StatusOK},
		// 二期(6xx.6.2):playlist/collection 写面 + 下载出口。
		{"playlist rename", http.MethodPatch, func(id string) string { return "/api/media/playlists/" + id }, `{"name":"Beta"}`, "MediaUpdatePlaylist", http.StatusOK},
		{"playlist delete", http.MethodDelete, func(id string) string { return "/api/media/playlists/" + id }, "", "MediaDeletePlaylist", http.StatusNoContent},
		{"playlist items list", http.MethodGet, func(id string) string { return "/api/media/playlists/" + id + "/items" }, "", "MediaPlaylistItems", http.StatusOK},
		{"playlist items add", http.MethodPost, func(id string) string { return "/api/media/playlists/" + id + "/items" },
			`{"itemIds":["it-2"]}`, "MediaAddPlaylistItems", http.StatusNoContent},
		{"playlist items remove", http.MethodDelete, func(id string) string { return "/api/media/playlists/" + id + "/items" },
			`{"itemIds":["it-2"]}`, "MediaRemovePlaylistItems", http.StatusNoContent},
		{"collection delete", http.MethodDelete, func(id string) string { return "/api/media/collections/" + id }, "", "MediaDeleteCollection", http.StatusNoContent},
		{"collection items add", http.MethodPost, func(id string) string { return "/api/media/collections/" + id + "/items" },
			`{"itemIds":["it-2"]}`, "MediaAddCollectionItems", http.StatusNoContent},
		{"collection items remove", http.MethodDelete, func(id string) string { return "/api/media/collections/" + id + "/items" },
			`{"itemIds":["it-2"]}`, "MediaRemoveCollectionItems", http.StatusNoContent},
		{"download", http.MethodPost, func(id string) string { return "/api/media/items/" + id + "/download" }, "", "MediaPrepareDownload", http.StatusOK},
		// 三期(6xx.35):Shows 族读面。
		{"similar", http.MethodGet, func(id string) string { return "/api/media/items/" + id + "/similar" }, "", "MediaSimilar", http.StatusOK},
		{"seasons", http.MethodGet, func(id string) string { return "/api/media/items/" + id + "/seasons" }, "", "MediaSeasons", http.StatusOK},
		{"episodes", http.MethodGet, func(id string) string { return "/api/media/items/" + id + "/episodes" }, "", "MediaEpisodes", http.StatusOK},
	}

	// 畸形词形(PathValue 解码后):%2F 编码斜杠、编码点段穿越、%3F 截
	// 断后续段、%23 截断路径——逐路由 422 + SCHEMA_INVALID + 后端面零调用。
	malformed := []struct{ name, id string }{
		{"encoded slash", "a%2Fb"},
		{"dot segments", "..%2FUsers%2Fx"},
		{"encoded question", "x%3Fy"},
		{"encoded hash", "x%23z"},
	}
	for _, route := range routes {
		for _, bad := range malformed {
			t.Run(route.name+"/"+bad.name, func(t *testing.T) {
				p := &mediaShapeProbe{}
				_, srv := newMediaServiceHarness(p)
				defer srv.Close()

				resp, body := mediaShapeRequest(t, srv, route.method, route.path(bad.id), route.body)
				if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "SCHEMA_INVALID") {
					t.Fatalf("malformed id %q = %d %s, want typed 422 SCHEMA_INVALID", bad.id, resp.StatusCode, body)
				}
				if len(p.calls) != 0 {
					t.Fatalf("malformed id %q reached the backend: %v", bad.id, p.calls)
				}
			})
		}
	}

	// 合法 id 对照:逐路由透传逐字一致(不改写、不规范化),应答照旧。
	for _, route := range routes {
		t.Run(route.name+"/valid id verbatim", func(t *testing.T) {
			p := &mediaShapeProbe{}
			_, srv := newMediaServiceHarness(p)
			defer srv.Close()

			resp, body := mediaShapeRequest(t, srv, route.method, route.path(mediaValidID), route.body)
			if resp.StatusCode != route.want {
				t.Fatalf("valid id %q = %d %s, want %d", mediaValidID, resp.StatusCode, body, route.want)
			}
			if got := p.observed(route.backend); got != mediaValidID {
				t.Fatalf("backend %s saw %q, want verbatim %q", route.backend, got, mediaValidID)
			}
		})
	}
}
