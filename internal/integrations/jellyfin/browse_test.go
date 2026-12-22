package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"naslo/internal/errs"
)

func TestItemsDefaultsToBoundedPageAndPreservesValidEnums(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Items" {
			t.Errorf("path = %q, want /Items", r.URL.Path)
		}
		q := r.URL.Query()
		if got := q.Get("Limit"); got != "100" {
			t.Errorf("default Limit = %q, want 100", got)
		}
		if got := q.Get("userId"); got != "user-1" {
			t.Errorf("userId = %q, want user-1", got)
		}
		if got := q.Get("SortBy"); got != "DateCreated,SortName" {
			t.Errorf("SortBy = %q", got)
		}
		if got := q.Get("SortOrder"); got != "Descending" {
			t.Errorf("SortOrder = %q", got)
		}
		if got := q.Get("Filters"); got != "IsPlayed,IsFavorite" {
			t.Errorf("Filters = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Items":            []any{},
			"TotalRecordCount": 0,
		})
	}))
	defer srv.Close()

	e := endpoint{baseURL: srv.URL, client: srv.Client()}
	_, err := e.Items(context.Background(), "user-1", ItemsQuery{
		SortBy:    "DateCreated,SortName",
		SortOrder: "Descending",
		Filters:   "IsPlayed,IsFavorite",
	})
	if err != nil {
		t.Fatalf("Items() error = %v", err)
	}
}

func TestItemsRejectsUnknownVocabularyBeforeUpstreamCall(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"Items":[],"TotalRecordCount":0}`))
	}))
	defer srv.Close()

	cases := []struct {
		name  string
		query ItemsQuery
		field string
	}{
		{name: "unknown sort", query: ItemsQuery{SortBy: "NotAnItemSortBy"}, field: "sortBy"},
		{name: "unknown member in sort list", query: ItemsQuery{SortBy: "DateCreated,NotAnItemSortBy"}, field: "sortBy"},
		{name: "unknown sort order", query: ItemsQuery{SortOrder: "Sideways"}, field: "sortOrder"},
		{name: "unknown filter", query: ItemsQuery{Filters: "IsPlayed,NotAnItemFilter"}, field: "filters"},
		{name: "empty list member", query: ItemsQuery{Filters: "IsPlayed,"}, field: "filters"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := endpoint{baseURL: srv.URL, client: srv.Client()}
			_, err := e.Items(context.Background(), "user-1", tc.query)
			if !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("Items() error = %v, want typed %s", err, errs.CodeSchemaInvalid)
			}
			if got := errDetails(err)["field"]; got != tc.field {
				t.Fatalf("error field = %v, want %s", got, tc.field)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("invalid vocabulary reached upstream %d times", calls)
	}
}

func TestListedCollectionItemsReadsEveryPage(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		q := r.URL.Query()
		if got := q.Get("Limit"); got != strconv.Itoa(DefaultItemsPageSize) {
			t.Errorf("request %d Limit = %q", calls, got)
		}
		start, err := strconv.Atoi(q.Get("StartIndex"))
		if err != nil {
			t.Errorf("request %d StartIndex = %q", calls, q.Get("StartIndex"))
		}
		end := start + DefaultItemsPageSize
		if end > 101 {
			end = 101
		}
		items := make([]map[string]string, 0, end-start)
		for i := start; i < end; i++ {
			items = append(items, map[string]string{"Id": fmt.Sprintf("item-%03d", i)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Items":            items,
			"TotalRecordCount": 101,
		})
	}))
	defer srv.Close()

	e := endpoint{baseURL: srv.URL, client: srv.Client()}
	present, err := e.listedCollectionItems(context.Background(), "user-1", "collection-1")
	if err != nil {
		t.Fatalf("listedCollectionItems() error = %v", err)
	}
	if calls != 2 || len(present) != 101 || !present["item-100"] {
		t.Fatalf("calls = %d, members = %d, item-100 = %v", calls, len(present), present["item-100"])
	}
}

func TestItemsProjectsJellyfinImageTagAndBackdropFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Items" {
			t.Errorf("path = %q, want /Items", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"Items":[{"Id":"item-1","ImageTags":{"Primary":"primary-v2","Thumb":"thumb-v3"},"BackdropImageTags":["backdrop-v4","backdrop-v5"],"ParentThumbItemId":"parent-1","ParentThumbImageTag":"parent-thumb-v1","ParentBackdropItemId":"parent-2","ParentBackdropImageTags":["parent-backdrop-v1"]}],"TotalRecordCount":1}`))
	}))
	defer srv.Close()

	e := endpoint{baseURL: srv.URL, client: srv.Client()}
	page, err := e.Items(context.Background(), "user-1", ItemsQuery{})
	if err != nil {
		t.Fatalf("Items() error = %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("Items length = %d, want 1", len(page.Items))
	}
	item := page.Items[0]
	if item.ImageTags["Primary"] != "primary-v2" || item.ImageTags["Thumb"] != "thumb-v3" {
		t.Errorf("ImageTags = %v", item.ImageTags)
	}
	if len(item.BackdropImageTags) != 2 || item.BackdropImageTags[1] != "backdrop-v5" {
		t.Errorf("BackdropImageTags = %v", item.BackdropImageTags)
	}
	if item.ParentThumbItemID != "parent-1" || item.ParentThumbImageTag != "parent-thumb-v1" ||
		item.ParentBackdropItemID != "parent-2" || len(item.ParentBackdropImageTags) != 1 {
		t.Errorf("inherited image fields = %+v", item)
	}
}

func TestImageURLIsLimitedToPinnedItemImagePaths(t *testing.T) {
	path, query := ImageURLAtIndex("item-1", "Backdrop", 0)
	if path != "/Items/item-1/Images/Backdrop" || query.Get("imageIndex") != "0" {
		t.Fatalf("indexed ImageURL = %q %v, want 12.1 image route + query index", path, query)
	}
	for _, tc := range []struct{ id, imageType string }{
		{"", "Primary"}, {"item/other", "Primary"}, {"item-1", "Download"},
	} {
		if got, _ := ImageURL(tc.id, tc.imageType); got != "" {
			t.Errorf("ImageURL(%q,%q) = %q, want rejected", tc.id, tc.imageType, got)
		}
	}
}
