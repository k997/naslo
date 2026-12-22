package jellyfin

// shows_test.go — Shows 族端点契约钉测(naslo-6xx.35)。参数词表与响应
// 形状全部实钉 reference/openapi/jellyfin-openapi-12.1.0.json:
//   - GET /Shows/NextUp(GetNextUp;响应 BaseItemDtoQueryResult。本面取
//     的参数子集 = userId/Limit/SeriesId/EnableResumable/EnableRewatching;
//     nextUpDateCutoff/startIndex/fields 等其余参数无消费方,不引入——
//     工程纪律 10);
//   - GET /Shows/{seriesId}/Seasons(GetSeasons;fields=ItemCounts 是
//     ItemFields 在册词 → 季条目 ChildCount;UserData.UnplayedItemCount
//     随 userId 默认返回);
//   - GET /Shows/{seriesId}/Episodes(GetEpisodes;SeasonId 可选);
//   - GET /Items/{itemId}/Similar(GetSimilarItems;响应同为
//     BaseItemDtoQueryResult——browse.go 既有 Similar 客户端方法的解码
//     形状在此由死代码转正为活契约)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"naslo/internal/errs"
)

// nextUpUpstreamBody 是上游 NextUp/Seasons/Episodes/Similar 共用的
// BaseItemDtoQueryResult 形状样本:一条 Episode,携带本面投影消费的
// 全部上游字段(含 UserData.UnplayedItemCount 与 ChildCount)。
const nextUpUpstreamBody = `{
	"Items": [{
		"Id": "ep-2", "Name": "The Next One", "Type": "Episode",
		"SeriesId": "ser-1", "SeriesName": "Battlestar", "IndexNumber": 2,
		"ChildCount": 12, "IsFolder": false,
		"UserData": {"Played": false, "UnplayedItemCount": 7, "PlayedPercentage": 0}
	}],
	"TotalRecordCount": 1
}`

func TestNextUpContractPinsQuerySubsetAndProjection(t *testing.T) {
	var gotQuery map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Shows/NextUp" {
			t.Errorf("path = %q, want /Shows/NextUp", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(nextUpUpstreamBody))
	}))
	defer srv.Close()

	e := endpoint{baseURL: srv.URL, client: srv.Client()}
	limit := 12
	resumable := false
	rewatching := true
	page, err := e.NextUp(context.Background(), "user-1", NextUpQuery{
		Limit:            &limit,
		SeriesID:         "ser-1",
		EnableResumable:  &resumable,
		EnableRewatching: &rewatching,
	})
	if err != nil {
		t.Fatalf("NextUp() error = %v", err)
	}
	if got := gotQuery["userId"]; len(got) != 1 || got[0] != "user-1" {
		t.Errorf("userId = %v, want [user-1]", gotQuery["userId"])
	}
	if got := gotQuery["limit"]; len(got) != 1 || got[0] != "12" {
		t.Errorf("limit = %v, want [12]", gotQuery["limit"])
	}
	if got := gotQuery["seriesId"]; len(got) != 1 || got[0] != "ser-1" {
		t.Errorf("seriesId = %v, want [ser-1]", gotQuery["seriesId"])
	}
	if got := gotQuery["enableResumable"]; len(got) != 1 || got[0] != "false" {
		t.Errorf("enableResumable = %v, want [false]", gotQuery["enableResumable"])
	}
	if got := gotQuery["enableRewatching"]; len(got) != 1 || got[0] != "true" {
		t.Errorf("enableRewatching = %v, want [true]", gotQuery["enableRewatching"])
	}
	for _, absent := range []string{"nextUpDateCutoff", "startIndex", "fields", "enableTotalRecordCount"} {
		if _, ok := gotQuery[absent]; ok {
			t.Errorf("unconsumed param %s reached the wire: %v", absent, gotQuery[absent])
		}
	}
	if page.TotalRecordCount != 1 || len(page.Items) != 1 {
		t.Fatalf("page = %+v, want 1 item", page)
	}
	it := page.Items[0]
	if it.ID != "ep-2" || it.Name != "The Next One" || it.Type != "Episode" {
		t.Errorf("item identity = %+v", it)
	}
	if it.SeriesID != "ser-1" || it.SeriesName != "Battlestar" {
		t.Errorf("series fields = %q/%q, want ser-1/Battlestar", it.SeriesID, it.SeriesName)
	}
	if it.IndexNumber == nil || *it.IndexNumber != 2 {
		t.Errorf("IndexNumber = %v, want 2", it.IndexNumber)
	}
	if it.ChildCount == nil || *it.ChildCount != 12 {
		t.Errorf("ChildCount = %v, want 12", it.ChildCount)
	}
	if it.UnplayedItemCount == nil || *it.UnplayedItemCount != 7 {
		t.Errorf("UnplayedItemCount = %v, want 7 (UserData projection)", it.UnplayedItemCount)
	}
}

// 缺省面:未设的可选参数一个都不上 wire(上游默认词生效——
// EnableResumable 默认 true / EnableRewatching 默认 false,12.1.0
// OpenAPI 实钉)。
func TestNextUpOmitsUnsetQueryParams(t *testing.T) {
	var gotQuery map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{"Items":[],"TotalRecordCount":0}`))
	}))
	defer srv.Close()

	e := endpoint{baseURL: srv.URL, client: srv.Client()}
	if _, err := e.NextUp(context.Background(), "user-1", NextUpQuery{}); err != nil {
		t.Fatalf("NextUp() error = %v", err)
	}
	for _, absent := range []string{"limit", "seriesId", "enableResumable", "enableRewatching"} {
		if _, ok := gotQuery[absent]; ok {
			t.Errorf("param %s reached the wire without a caller-set value: %v", absent, gotQuery[absent])
		}
	}
}

func TestNextUpRejectsNonPositiveLimitBeforeUpstream(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"Items":[],"TotalRecordCount":0}`))
	}))
	defer srv.Close()

	zero := 0
	e := endpoint{baseURL: srv.URL, client: srv.Client()}
	_, err := e.NextUp(context.Background(), "user-1", NextUpQuery{Limit: &zero})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("NextUp(limit=0) error = %v, want typed %s", err, errs.CodeSchemaInvalid)
	}
	if errDetails(err)["field"] != "limit" {
		t.Fatalf("error field = %v, want limit", errDetails(err)["field"])
	}
	if calls != 0 {
		t.Fatalf("invalid limit reached upstream %d times", calls)
	}
}

func TestSeasonsContractCarriesItemCountsField(t *testing.T) {
	var gotQuery map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Shows/ser-1/Seasons" {
			t.Errorf("path = %q, want /Shows/ser-1/Seasons", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(nextUpUpstreamBody))
	}))
	defer srv.Close()

	e := endpoint{baseURL: srv.URL, client: srv.Client()}
	page, err := e.Seasons(context.Background(), "user-1", "ser-1")
	if err != nil {
		t.Fatalf("Seasons() error = %v", err)
	}
	if got := gotQuery["userId"]; len(got) != 1 || got[0] != "user-1" {
		t.Errorf("userId = %v, want [user-1]", gotQuery["userId"])
	}
	if got := gotQuery["fields"]; len(got) != 1 || got[0] != "ItemCounts" {
		t.Fatalf("Fields = %v, want [ItemCounts] (12.1.0 ItemFields 在册词;集数/未看数如实呈现的来源)", gotQuery["Fields"])
	}
	if len(page.Items) != 1 || page.Items[0].ChildCount == nil || *page.Items[0].ChildCount != 12 {
		t.Fatalf("season projection = %+v", page.Items)
	}
}

func TestEpisodesContractWithAndWithoutSeasonID(t *testing.T) {
	var gotQuery map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Shows/ser-1/Episodes" {
			t.Errorf("path = %q, want /Shows/ser-1/Episodes", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(nextUpUpstreamBody))
	}))
	defer srv.Close()

	e := endpoint{baseURL: srv.URL, client: srv.Client()}
	if _, err := e.Episodes(context.Background(), "user-1", "ser-1", "sea-2"); err != nil {
		t.Fatalf("Episodes(season) error = %v", err)
	}
	if got := gotQuery["seasonId"]; len(got) != 1 || got[0] != "sea-2" {
		t.Errorf("seasonId = %v, want [sea-2]", gotQuery["seasonId"])
	}
	if _, err := e.Episodes(context.Background(), "user-1", "ser-1", ""); err != nil {
		t.Fatalf("Episodes(all) error = %v", err)
	}
	if _, ok := gotQuery["seasonId"]; ok {
		t.Errorf("empty seasonId reached the wire: %v", gotQuery["seasonId"])
	}
	if got := gotQuery["userId"]; len(got) != 1 || got[0] != "user-1" {
		t.Errorf("userId = %v, want [user-1]", gotQuery["userId"])
	}
}

// Similar 客户端(browse.go,本票从死代码转正)的解码形状:上游响应同
// 为 BaseItemDtoQueryResult——按 {Items} 信封解,不按裸数组猜。
func TestSimilarContractDecodesQueryResultEnvelope(t *testing.T) {
	var gotQuery map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Items/it-1/Similar" {
			t.Errorf("path = %q, want /Items/it-1/Similar", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(nextUpUpstreamBody))
	}))
	defer srv.Close()

	e := endpoint{baseURL: srv.URL, client: srv.Client()}
	items, err := e.Similar(context.Background(), "user-1", "it-1", 12)
	if err != nil {
		t.Fatalf("Similar() error = %v", err)
	}
	if got := gotQuery["limit"]; len(got) != 1 || got[0] != "12" {
		t.Errorf("limit = %v, want [12]", gotQuery["limit"])
	}
	if len(items) != 1 || items[0].ID != "ep-2" {
		t.Fatalf("similar items = %+v", items)
	}
}

// --- service 编排腿:session 化包装把 naslo session 解析为映射用户,
// 上游调用携带的是 BackendUserID,绝不接受请求方身份。---

func TestMediaShowsFacesResolveSessionAndProject(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}

	limit := 1
	page, err := fx.svc.MediaNextUp(ctx, sessAuth("naslo-sess-1"), NextUpQuery{SeriesID: "ser-1", Limit: &limit})
	if err != nil {
		t.Fatalf("MediaNextUp: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].SeriesName != "Battlestar" {
		t.Fatalf("MediaNextUp projection = %+v", page.Items)
	}
	if got := fx.up.lastShowsUserID; got == "" {
		t.Fatal("upstream NextUp call not observed")
	}

	similar, err := fx.svc.MediaSimilar(ctx, sessAuth("naslo-sess-1"), "it-1")
	if err != nil {
		t.Fatalf("MediaSimilar: %v", err)
	}
	if len(similar) != 1 || similar[0].ID != "ep-2" {
		t.Fatalf("MediaSimilar projection = %+v", similar)
	}

	seasons, err := fx.svc.MediaSeasons(ctx, sessAuth("naslo-sess-1"), "ser-1")
	if err != nil {
		t.Fatalf("MediaSeasons: %v", err)
	}
	if len(seasons.Items) != 1 {
		t.Fatalf("MediaSeasons projection = %+v", seasons.Items)
	}

	episodes, err := fx.svc.MediaEpisodes(ctx, sessAuth("naslo-sess-1"), "ser-1", "sea-2")
	if err != nil {
		t.Fatalf("MediaEpisodes: %v", err)
	}
	if len(episodes.Items) != 1 {
		t.Fatalf("MediaEpisodes projection = %+v", episodes.Items)
	}
}

func TestMediaShowsFacesRefuseWithoutSession(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if _, err := fx.svc.MediaNextUp(ctx, sessAuth("no-such-session"), NextUpQuery{}); err == nil {
		t.Fatal("NextUp without a session accepted")
	}
	if _, err := fx.svc.MediaSimilar(ctx, sessAuth("no-such-session"), "it-1"); err == nil {
		t.Fatal("Similar without a session accepted")
	}
	if _, err := fx.svc.MediaSeasons(ctx, sessAuth("no-such-session"), "ser-1"); err == nil {
		t.Fatal("Seasons without a session accepted")
	}
	if _, err := fx.svc.MediaEpisodes(ctx, sessAuth("no-such-session"), "ser-1", ""); err == nil {
		t.Fatal("Episodes without a session accepted")
	}
}
