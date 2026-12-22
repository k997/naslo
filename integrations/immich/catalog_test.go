package immich

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"
)

// catalog_test.go — §6.6/§6.8/§6.9/§6.10 客户端面的钉测:钉的是钉定契约
// 形状与词表(structured filter 词、owner 提取、分页词、恢复体 {ids}),
// 真实上游的形状由 apps 的 immich 契约矩阵实机钉死。

func TestSearchAssetsFilterContract(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"albums":{"items":[],"total":0},"assets":{"count":1,"items":[` +
			`{"id":"a1","type":"IMAGE","originalFileName":"x.png","exifInfo":{"city":"Oslo"}}],"nextCursor":null}}`))
	}))
	defer srv.Close()

	fav := true
	res, err := SearchAssets(context.Background(), srv.Client(), srv.URL, "tok", SearchInput{
		PersonID: "p1", AlbumID: "al1", Type: "IMAGE", City: "Oslo", Country: "NO",
		TakenAfter: "2026-01-01T00:00:00Z", TakenBefore: "2026-12-31T23:59:59Z",
		Favorite: &fav, WithArchived: false, Limit: 25,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if gotPath != "/api/search/metadata" {
		t.Fatalf("structured search hit %q", gotPath)
	}
	f, ok := gotBody["filter"].(map[string]any)
	if !ok {
		t.Fatalf("filter missing: %v", gotBody)
	}
	for key, want := range map[string]string{
		"type": "IMAGE", "city": "Oslo", "country": "NO",
	} {
		w := f[key].(map[string]any)
		if w["eq"] != want {
			t.Fatalf("filter %s = %v, want eq %q", key, w, want)
		}
	}
	if anyIDs := f["personIds"].(map[string]any)["any"].([]any); len(anyIDs) != 1 || anyIDs[0] != "p1" {
		t.Fatalf("personIds filter = %v", f["personIds"])
	}
	if anyIDs := f["albumIds"].(map[string]any)["any"].([]any); len(anyIDs) != 1 || anyIDs[0] != "al1" {
		t.Fatalf("albumIds filter = %v", f["albumIds"])
	}
	taken := f["takenAt"].(map[string]any)
	if taken["gte"] != "2026-01-01T00:00:00Z" || taken["lte"] != "2026-12-31T23:59:59Z" {
		t.Fatalf("takenAt filter = %v", taken)
	}
	if f["isFavorite"].(map[string]any)["eq"] != true {
		t.Fatalf("isFavorite filter = %v", f["isFavorite"])
	}
	if got := f["visibility"].(map[string]any)["notIn"].([]any); !reflect.DeepEqual(got, []any{"locked", "archive"}) {
		t.Fatalf("visibility filter = %v (WithArchived=false excludes locked and archive)", f["visibility"])
	}
	if gotBody["withExif"] != true || gotBody["size"] != float64(25) {
		t.Fatalf("body envelopes drifted: %v", gotBody)
	}
	if len(res.Items) != 1 || res.Items[0].ID != "a1" || res.Items[0].City != "Oslo" {
		t.Fatalf("search projection = %+v", res.Items)
	}

	// WithArchived=true:archive 保留,但 locked 仍须从普通用户搜索中排除。
	if _, err := SearchAssets(context.Background(), srv.Client(), srv.URL, "tok", SearchInput{WithArchived: true}); err != nil {
		t.Fatal(err)
	}
	if got := gotBody["filter"].(map[string]any)["visibility"].(map[string]any)["notIn"].([]any); !reflect.DeepEqual(got, []any{"locked"}) {
		t.Fatalf("WithArchived=true visibility filter = %v (must only exclude locked)", gotBody["filter"].(map[string]any)["visibility"])
	}

	// Term 走语义面(query 词),结构化词同带。
	if _, err := SearchAssets(context.Background(), srv.Client(), srv.URL, "tok", SearchInput{Term: "sunset", City: "Oslo"}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/search/smart" || gotBody["query"] != "sunset" {
		t.Fatalf("smart search = %s %v", gotPath, gotBody)
	}
}

func TestTimelineContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/timeline/buckets":
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`[{"timeBucket":"2026-10-01","count":3},{"timeBucket":"2026-09-01","count":1}]`))
		case r.URL.Path == "/api/timeline/bucket":
			if r.URL.Query().Get("timeBucket") != "2026-10-01" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// TimeBucketAssetResponseDto 列式形状(v3.2.4 OpenAPI 钉定;
			// 修前红:此处原 stub 服务 DTO 数组形状,真栈应答是列式对象
			// ——assets_mutation_vertical_test.go 竖切实机逐字钉出)。
			_, _ = w.Write([]byte(`{"id":["a1","a2"],"isFavorite":[false,false],"isTrashed":[false,false],` +
				`"visibility":["timeline","timeline"],"ownerId":["u1","u1"],"duration":[null,null]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	buckets, err := TimelineBuckets(context.Background(), srv.Client(), srv.URL, "tok")
	if err != nil || len(buckets) != 2 || buckets[0].TimeBucket != "2026-10-01" || buckets[0].Count != 3 {
		t.Fatalf("buckets = %+v err=%v", buckets, err)
	}
	refs, err := TimelineBucketAssets(context.Background(), srv.Client(), srv.URL, "tok", "2026-10-01")
	if err != nil || len(refs) != 2 || refs[1].ID != "a2" {
		t.Fatalf("bucket assets = %+v err=%v", refs, err)
	}
	if _, err := TimelineBucketAssets(context.Background(), srv.Client(), srv.URL, "tok", ""); err == nil {
		t.Fatal("empty timeBucket accepted")
	}
}

func TestAlbumsContract(t *testing.T) {
	var method, path string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/albums":
			_, _ = w.Write([]byte(`[{"id":"al1","albumName":"Trip","description":"d","assetCount":2,` +
				`"shared":true,"albumUsers":[{"role":"owner","user":{"id":"u1","name":"Alice"}},` +
				`{"role":"viewer","user":{"id":"u2","name":"Bob"}}],"createdAt":"c","updatedAt":"u"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/albums":
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"al2","albumName":"New","assetCount":0,"albumUsers":[{"role":"owner","user":{"id":"u1","name":"Alice"}}]}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/albums/al1":
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(`{"id":"al1","albumName":"Renamed","assetCount":2}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/albums/al1":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	albums, err := Albums(context.Background(), srv.Client(), srv.URL, "tok")
	if err != nil || len(albums) != 1 {
		t.Fatalf("albums = %+v err=%v", albums, err)
	}
	if albums[0].OwnerID != "u1" || albums[0].OwnerName != "Alice" || !albums[0].Shared || albums[0].AssetCount != 2 {
		t.Fatalf("owner projection drifted: %+v", albums[0])
	}
	if len(albums[0].AlbumUsers) != 2 || albums[0].AlbumUsers[1].Role != "viewer" {
		t.Fatalf("album users drifted: %+v", albums[0].AlbumUsers)
	}

	created, err := CreateAlbum(context.Background(), srv.Client(), srv.URL, "tok", "New", "")
	if err != nil || created.ID != "al2" || created.OwnerName != "Alice" {
		t.Fatalf("create = %+v err=%v", created, err)
	}
	if body["albumName"] != "New" {
		t.Fatalf("create body word drifted: %v", body)
	}

	name := "Renamed"
	updated, err := UpdateAlbum(context.Background(), srv.Client(), srv.URL, "tok", "al1", AlbumUpdate{Name: &name})
	if err != nil || updated.Name != "Renamed" {
		t.Fatalf("update = %+v err=%v", updated, err)
	}
	if _, has := body["description"]; has {
		t.Fatalf("nil description must be absent from the PATCH body: %v", body)
	}

	if err := DeleteAlbum(context.Background(), srv.Client(), srv.URL, "tok", "al1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if method != http.MethodDelete || path != "/api/albums/al1" {
		t.Fatalf("delete hit %s %s", method, path)
	}

	// 拒绝面:空名、全 nil 更新。
	if _, err := CreateAlbum(context.Background(), srv.Client(), srv.URL, "tok", "", ""); err == nil {
		t.Fatal("empty album name accepted")
	}
	if _, err := UpdateAlbum(context.Background(), srv.Client(), srv.URL, "tok", "al1", AlbumUpdate{}); err == nil {
		t.Fatal("no-op album update accepted")
	}
}

func TestPeoplePaginationContract(t *testing.T) {
	page := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/people":
			page++
			if r.URL.Query().Get("page") != strconv.Itoa(page) {
				t.Errorf("page param = %q", r.URL.RawQuery)
			}
			if page == 1 {
				_, _ = w.Write([]byte(`{"people":[{"id":"p1","name":"A"}],"total":2,"hasNextPage":true,"hidden":0}`))
				return
			}
			_, _ = w.Write([]byte(`{"people":[{"id":"p2","name":"B"}],"total":2,"hasNextPage":false,"hidden":1}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/people/p2":
			_, _ = w.Write([]byte(`{"id":"p2","name":"B","isHidden":false}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	people, err := People(context.Background(), srv.Client(), srv.URL, "tok")
	if err != nil || len(people) != 2 || people[0].ID != "p1" || people[1].ID != "p2" {
		t.Fatalf("people = %+v err=%v", people, err)
	}
	p, err := Person(context.Background(), srv.Client(), srv.URL, "tok", "p2")
	if err != nil || p.Name != "B" {
		t.Fatalf("person = %+v err=%v", p, err)
	}
}

func TestMemoriesMapTrashContract(t *testing.T) {
	var trashBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/memories":
			_, _ = w.Write([]byte(`[{"id":"m1","type":"onThisDay","data":{"year":2019},"assets":[{"id":"a1"}]}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/map/markers":
			_, _ = w.Write([]byte(`[{"id":"a1","lat":59.9,"lon":10.7,"city":"Oslo","country":"NO","state":null}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/trash/restore/assets":
			_ = json.NewDecoder(r.Body).Decode(&trashBody)
			_, _ = w.Write([]byte(`{"count":2}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/trash/empty":
			_, _ = w.Write([]byte(`{"count":0}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	mem, err := Memories(context.Background(), srv.Client(), srv.URL, "tok")
	if err != nil || len(mem) != 1 || mem[0].Year != 2019 || len(mem[0].Assets) != 1 {
		t.Fatalf("memories = %+v err=%v", mem, err)
	}
	marks, err := MapMarkers(context.Background(), srv.Client(), srv.URL, "tok")
	if err != nil || len(marks) != 1 || marks[0].AssetID != "a1" || marks[0].Lon != 10.7 {
		t.Fatalf("markers = %+v err=%v", marks, err)
	}
	if err := TrashRestoreAssets(context.Background(), srv.Client(), srv.URL, "tok", []string{"a1", "a2"}); err != nil {
		t.Fatalf("trash restore: %v", err)
	}
	ids := trashBody["ids"].([]any)
	if len(ids) != 2 || ids[0] != "a1" {
		t.Fatalf("restore body drifted: %v", trashBody)
	}
	if err := TrashEmpty(context.Background(), srv.Client(), srv.URL, "tok"); err != nil {
		t.Fatalf("trash empty: %v", err)
	}
	if err := TrashRestoreAssets(context.Background(), srv.Client(), srv.URL, "tok", nil); err == nil {
		t.Fatal("empty restore list accepted")
	}
}
