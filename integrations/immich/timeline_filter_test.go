package immich

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// timeline_filter_test.go — 时间线过滤词的钉测(naslo-6xx.18;§6.13
// Favorites/Trash/归档视图的查询词下推)。钉的是:过滤词进查询串的词法
// (isTrashed/visibility/isFavorite/personId/albumId/order)、零过滤 = 裸
// 路径(不猜上游缺省)、词表外面内拒。真实上游的过滤行为(缺省是否含
// 回收站/归档)由真 docker 竖切实钉,本文件不猜。

func TestTimelineFilterQueryContract(t *testing.T) {
	var gotRawQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRawQuery = r.URL.RawQuery
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/timeline/buckets":
			_, _ = w.Write([]byte(`[{"timeBucket":"2026-10-01","count":1}]`))
		case "/api/timeline/bucket":
			// TimeBucketAssetResponseDto 列式形状(v3.2.4 钉定,竖切实机
			// 逐字;最小钉定面:本面只消费 id 列)。
			_, _ = w.Write([]byte(`{"id":["a1"],"isFavorite":[true],"isTrashed":[false],` +
				`"visibility":["timeline"],"ownerId":["u-1"],"duration":[null]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 全词下推:查询词逐字(bool false 也是显式声明,不是缺席)。
	trash, fav := true, true
	buckets, err := TimelineBuckets(context.Background(), srv.Client(), srv.URL, "tok", TimelineFilter{
		IsTrashed: &trash, IsFavorite: &fav, Visibility: "archive",
		PersonID: "p-1", AlbumID: "al-1", Order: "desc",
	})
	if err != nil || len(buckets) != 1 {
		t.Fatalf("filtered buckets = %+v err=%v", buckets, err)
	}
	q := gotRawQuery
	for _, want := range []string{"isTrashed=true", "isFavorite=true", "visibility=archive", "personId=p-1", "albumId=al-1", "order=desc"} {
		if !containsWord(q, want) {
			t.Fatalf("query %q missing %q", q, want)
		}
	}

	// 桶面同词:archived=false → visibility=timeline(取消归档视图)。
	refs, err := TimelineBucketAssets(context.Background(), srv.Client(), srv.URL, "tok", "2026-10-01",
		TimelineFilter{IsTrashed: &trash, Visibility: "timeline"})
	if err != nil || len(refs) != 1 || refs[0].ID != "a1" {
		t.Fatalf("filtered bucket assets = %+v err=%v", refs, err)
	}
	if !containsWord(gotRawQuery, "visibility=timeline") || !containsWord(gotRawQuery, "isTrashed=true") {
		t.Fatalf("bucket query drifted: %q", gotRawQuery)
	}

	// 零过滤 = 裸路径(上游缺省语义是竖切事实,本面不拼默认词)。
	if _, err := TimelineBuckets(context.Background(), srv.Client(), srv.URL, "tok"); err != nil {
		t.Fatalf("unfiltered buckets: %v", err)
	}
	if gotRawQuery != "" {
		t.Fatalf("unfiltered buckets sent a query: %q", gotRawQuery)
	}

	// 词表外面内拒(不打上游:拒绝后 handler 不再被命中)。
	if _, err := TimelineBuckets(context.Background(), srv.Client(), srv.URL, "tok", TimelineFilter{Visibility: "secret"}); err == nil {
		t.Fatal("foreign visibility word accepted")
	}
	if _, err := TimelineBuckets(context.Background(), srv.Client(), srv.URL, "tok", TimelineFilter{Order: "descending"}); err == nil {
		t.Fatal("foreign order word accepted")
	}
	if _, err := TimelineBuckets(context.Background(), srv.Client(), srv.URL, "tok",
		TimelineFilter{}, TimelineFilter{}); err == nil {
		t.Fatal("multiple filters accepted")
	}

	// 形状漂移钉死(naslo-6xx.18 竖切实机修前红):DTO 数组冒充列式对象
	// = not the pinned contract shape,typed 拒绝不吞(v3.2.4 真栈应答是
	// TimeBucketAssetResponseDto 列式对象,数组形状从未对过真栈)。
	drift := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"a1"}]`))
	}))
	defer drift.Close()
	if _, err := TimelineBucketAssets(context.Background(), drift.Client(), drift.URL, "tok", "2026-10-01"); err == nil ||
		!strings.Contains(err.Error(), "not the pinned contract shape") {
		t.Fatalf("array-shaped bucket answer accepted: %v", err)
	}
}

// containsWord 报告查询串是否含有该 k=v 对(顺序无关;url.Values.Encode
// 的键序是字典序,断言按词对不按整串)。
func containsWord(raw, pair string) bool {
	n := len(raw)
	m := len(pair)
	for i := 0; i+m <= n; i++ {
		if raw[i:i+m] != pair {
			continue
		}
		before := i == 0 || raw[i-1] == '&'
		after := i+m == n || raw[i+m] == '&'
		if before && after {
			return true
		}
	}
	return false
}
