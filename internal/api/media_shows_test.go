package api

// media_shows_test.go — Shows 族读面路由钉测(naslo-6xx.35):
//
//	GET /api/media/nextup                 ?limit=&seriesId=  → {items,total}
//	GET /api/media/items/{id}/similar                        → {items,total}
//	GET /api/media/items/{id}/seasons                        → {items,total}
//	GET /api/media/items/{id}/episodes    ?seasonId=         → {items,total}
//
// 接线纪律与 playlist/collection 二期能力面同款(6xx.6.2 先例):四条
// 路由恒在册;装配的后端面不实现 MediaShowsBackend 时 typed
// NOT_IMPLEMENTED(诚实缺席,不 404 不静默);实现时类型断言自动开通。
// limit 缺省 12;limit<1/非数字 typed 422;全部路由在会话门之后。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// showsFake 在基线 fake 之上实现 MediaShowsBackend(记录调用形状)。
type showsFake struct {
	*mediaBackendFake
	lastNextUp       MediaNextUpFilter
	nextUpCalls      int
	lastSimilarID    string
	lastSeasonsID    string
	lastEpisodesID   string
	lastEpisodesSeas string
	episodesCalls    int
}

func (f *showsFake) MediaNextUp(ctx context.Context, auth MediaAuth, flt MediaNextUpFilter) (MediaItemsPage, error) {
	f.lastNextUp = flt
	f.nextUpCalls++
	return MediaItemsPage{Items: []MediaItemView{{
		ID: "ep-2", Name: "The Next One", Type: "Episode", SeriesID: "ser-1", SeriesName: "Battlestar",
		Played: false, IsFavorite: false, IsFolder: false,
	}}, Total: 1}, nil
}

func (f *showsFake) MediaSimilar(ctx context.Context, auth MediaAuth, itemID string) (MediaItemsPage, error) {
	f.lastSimilarID = itemID
	return MediaItemsPage{Items: []MediaItemView{{ID: "mv-9", Name: "Like This", Type: "Movie", Played: false, IsFavorite: false, IsFolder: false}}, Total: 1}, nil
}

func (f *showsFake) MediaSeasons(ctx context.Context, auth MediaAuth, seriesID string) (MediaItemsPage, error) {
	f.lastSeasonsID = seriesID
	child := 12
	unplayed := 7
	return MediaItemsPage{Items: []MediaItemView{{
		ID: "sea-2", Name: "Season 2", Type: "Season", IsFolder: true,
		Played: false, IsFavorite: false,
		ChildCount: &child, UnplayedItemCount: &unplayed,
	}}, Total: 1}, nil
}

func (f *showsFake) MediaEpisodes(ctx context.Context, auth MediaAuth, seriesID, seasonID string) (MediaItemsPage, error) {
	f.lastEpisodesID, f.lastEpisodesSeas = seriesID, seasonID
	f.episodesCalls++
	return MediaItemsPage{Items: []MediaItemView{{ID: "ep-2", Name: "Pilot", Type: "Episode", Played: false, IsFavorite: false, IsFolder: false}}, Total: 1}, nil
}

// baselineOnly 只实现基线 MediaBackend(接口值嵌入:能力面方法不在
// 基线方法集内,类型断言必须失败)——NOT_IMPLEMENTED 负例的载体。
type baselineOnly struct{ MediaBackend }

// showsGet 发一个带会话 cookie 的 GET,返回 status 与读尽的 body。
func showsGet(t *testing.T, srv *httptest.Server, path, cookie string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, string(raw)
}

func TestMediaShowsRoutesContract(t *testing.T) {
	f := &showsFake{mediaBackendFake: &mediaBackendFake{}}
	_, srv := newMediaServiceHarness(f)

	// nextup:filter 透传(limit 缺省 12;seriesId 透传)。
	status, body := showsGet(t, srv, "/api/media/nextup", "good-session")
	if status != http.StatusOK {
		t.Fatalf("nextup status = %d %s", status, body)
	}
	if f.nextUpCalls != 1 || f.lastNextUp.Limit == nil || *f.lastNextUp.Limit != 12 || f.lastNextUp.SeriesID != "" {
		t.Fatalf("nextup filter = %+v calls %d, want limit 12 empty series", f.lastNextUp, f.nextUpCalls)
	}
	if !strings.Contains(body, `"items"`) || !strings.Contains(body, `"total":1`) {
		t.Fatalf("nextup body = %s", body)
	}

	status, _ = showsGet(t, srv, "/api/media/nextup?limit=7&seriesId=ser-1", "good-session")
	if status != http.StatusOK {
		t.Fatalf("nextup(series) status = %d", status)
	}
	if f.lastNextUp.Limit == nil || *f.lastNextUp.Limit != 7 || f.lastNextUp.SeriesID != "ser-1" {
		t.Fatalf("nextup series filter = %+v", f.lastNextUp)
	}

	// similar:条目 id 从路由来。
	status, body = showsGet(t, srv, "/api/media/items/it-1/similar", "good-session")
	if status != http.StatusOK || f.lastSimilarID != "it-1" || !strings.Contains(body, `"mv-9"`) {
		t.Fatalf("similar = %d %s lastID %q", status, body, f.lastSimilarID)
	}

	// seasons:剧 id 从路由来;季投影携带集数/未看数。
	status, body = showsGet(t, srv, "/api/media/items/ser-1/seasons", "good-session")
	if status != http.StatusOK || f.lastSeasonsID != "ser-1" {
		t.Fatalf("seasons = %d lastID %q", status, f.lastSeasonsID)
	}
	if !strings.Contains(body, `"childCount":12`) || !strings.Contains(body, `"unplayedItemCount":7`) {
		t.Fatalf("seasons body missing the counts projection: %s", body)
	}

	// episodes:seasonId 可选透传;缺席 = 空串。
	status, _ = showsGet(t, srv, "/api/media/items/ser-1/episodes?seasonId=sea-2", "good-session")
	if status != http.StatusOK || f.lastEpisodesID != "ser-1" || f.lastEpisodesSeas != "sea-2" {
		t.Fatalf("episodes(season) = %d %q %q", status, f.lastEpisodesID, f.lastEpisodesSeas)
	}
	status, _ = showsGet(t, srv, "/api/media/items/ser-1/episodes", "good-session")
	if status != http.StatusOK || f.lastEpisodesSeas != "" {
		t.Fatalf("episodes(all) = %d season %q", status, f.lastEpisodesSeas)
	}
}

func TestMediaShowsNextUpLimitValidation(t *testing.T) {
	f := &showsFake{mediaBackendFake: &mediaBackendFake{}}
	_, srv := newMediaServiceHarness(f)

	for _, bad := range []string{"?limit=0", "?limit=-3", "?limit=abc"} {
		status, body := showsGet(t, srv, "/api/media/nextup"+bad, "good-session")
		if status != http.StatusUnprocessableEntity || !strings.Contains(body, string(errs.CodeSchemaInvalid)) {
			t.Fatalf("nextup %s = %d %s, want 422 %s", bad, status, body, errs.CodeSchemaInvalid)
		}
	}
	if f.nextUpCalls != 0 {
		t.Fatalf("invalid limit reached the backend %d times", f.nextUpCalls)
	}
}

func TestMediaShowsRequireSession(t *testing.T) {
	f := &showsFake{mediaBackendFake: &mediaBackendFake{}}
	_, srv := newMediaServiceHarness(f)
	for _, path := range []string{
		"/api/media/nextup",
		"/api/media/items/it-1/similar",
		"/api/media/items/ser-1/seasons",
		"/api/media/items/ser-1/episodes",
	} {
		status, body := showsGet(t, srv, path, "stale-session")
		if status != http.StatusUnauthorized {
			t.Fatalf("%s without a session = %d %s, want 401", path, status, body)
		}
	}
	if f.nextUpCalls != 0 || f.lastSimilarID != "" || f.lastSeasonsID != "" || f.episodesCalls != 0 {
		t.Fatal("a shows read reached the backend without a session")
	}
}

// 能力面缺席(playlist 二期同款):只实现基线的装配 → typed
// NOT_IMPLEMENTED,后端面零调用——诚实缺席,不 404 不静默。
func TestMediaShowsCapabilityGate(t *testing.T) {
	f := &mediaBackendFake{}
	_, srv := newMediaServiceHarness(&baselineOnly{MediaBackend: f})
	for _, path := range []string{
		"/api/media/nextup",
		"/api/media/items/it-1/similar",
		"/api/media/items/ser-1/seasons",
		"/api/media/items/ser-1/episodes",
	} {
		status, body := showsGet(t, srv, path, "good-session")
		if status != http.StatusNotImplemented || !strings.Contains(body, "NOT_IMPLEMENTED") {
			t.Fatalf("%s on a baseline-only assembly = %d %s, want 501 NOT_IMPLEMENTED", path, status, body)
		}
	}
}
