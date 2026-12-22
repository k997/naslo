// media_sources_test.go — 多版本条目的详情投影钉测(naslo-w2uw):item
// 详情面请求 fields=MediaStreams,MediaSources(12.1.0 OpenAPI 实钉:
// ItemFields 词表含 MediaSources;与 6xx.6.2 的 MediaStreams 同参数),
// 并把应答 MediaSources 投影为 MediaItem.MediaSources 的最小版本词汇
// (Id/Name/Container/RunTimeTicks;MediaSourceInfo.Name 是版本名)。
// 列表面不请求该 fields——载荷有界纪律同 streams(详情面专用)。
package jellyfin

import (
	"context"
	"net/http"
	"sync"
	"testing"
)

type mediaSourcesFixture struct {
	fx *serviceFixture

	mu        sync.Mutex
	sawFields string
	answer    map[string]any
}

func newMediaSourcesFixture(t *testing.T) *mediaSourcesFixture {
	t.Helper()
	f := &mediaSourcesFixture{fx: newServiceFixture(t)}
	ctx := context.Background()
	if _, err := f.fx.svc.InitializeInstance(ctx, f.fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	f.fx.up.qcEnabled = true
	if err := f.fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	// 实测 MediaSourceInfo 形状的最小投影样本:两个版本源(版本名在 Name)。
	f.answer = map[string]any{
		"Id": "item-1", "Name": "Feature", "Type": "Movie", "MediaType": "Video", "IsFolder": false,
		"MediaSources": []map[string]any{
			{"Id": "src-1", "Name": "1080p", "Container": "mp4", "RunTimeTicks": 7_200_000_000_00},
			{"Id": "src-2", "Name": "4K REMUX", "Container": "mkv"},
		},
	}
	base := f.fx.up.srv.Config.Handler
	f.fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Items/item-1" && r.Method == http.MethodGet {
			f.mu.Lock()
			f.sawFields = r.URL.Query().Get("fields")
			answer := f.answer
			f.mu.Unlock()
			f.fx.up.writeJSON(w, answer)
			return
		}
		base.ServeHTTP(w, r)
	})
	t.Cleanup(f.fx.up.srv.Close)
	return f
}

func (f *mediaSourcesFixture) item(t *testing.T) (MediaItem, error) {
	t.Helper()
	sc, err := f.fx.svc.sessionContextOf(context.Background(), sessAuth("naslo-sess-1"))
	if err != nil {
		t.Fatalf("session context: %v", err)
	}
	return sc.user.Item(context.Background(), sc.mapping.BackendUserID, "item-1")
}

// 详情面请求 fields=MediaStreams,MediaSources,并把 MediaSources 投影为
// 版本词汇(id/name/container/runtimeTicks);缺 RunTimeTicks 的源照实
// 投影为 nil。
func TestItemDetailProjectsMediaSources(t *testing.T) {
	f := newMediaSourcesFixture(t)

	it, err := f.item(t)
	if err != nil {
		t.Fatalf("item: %v", err)
	}
	f.mu.Lock()
	gotFields := f.sawFields
	f.mu.Unlock()
	if gotFields != "MediaStreams,MediaSources" {
		t.Fatalf("item detail fields = %q, want MediaStreams,MediaSources", gotFields)
	}
	if len(it.MediaSources) != 2 {
		t.Fatalf("MediaSources = %+v, want 2 projected sources", it.MediaSources)
	}
	first, second := it.MediaSources[0], it.MediaSources[1]
	if first.ID != "src-1" || first.Name != "1080p" || first.Container != "mp4" ||
		first.RunTimeTicks == nil || *first.RunTimeTicks != 7_200_000_000_00 {
		t.Fatalf("MediaSources[0] = %+v, want src-1/1080p/mp4 with runtime", first)
	}
	if second.ID != "src-2" || second.Name != "4K REMUX" || second.Container != "mkv" || second.RunTimeTicks != nil {
		t.Fatalf("MediaSources[1] = %+v, want src-2/4K REMUX/mkv with nil runtime", second)
	}
}

// 无 MediaSources 的应答(单版本/列表形状)= 字段位 nil——既有消费方零变化。
func TestItemDetailWithoutMediaSourcesKeepsNilField(t *testing.T) {
	f := newMediaSourcesFixture(t)
	f.mu.Lock()
	f.answer = map[string]any{
		"Id": "item-1", "Name": "Feature", "Type": "Movie", "MediaType": "Video", "IsFolder": false,
	}
	f.mu.Unlock()

	it, err := f.item(t)
	if err != nil {
		t.Fatalf("item: %v", err)
	}
	if it.MediaSources != nil {
		t.Fatalf("MediaSources = %+v, want nil when the upstream answer carries none", it.MediaSources)
	}
}
