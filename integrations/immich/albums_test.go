package immich

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

const (
	testAlbumID = "00000000-0000-4000-8000-000000000001"
	testAsset1  = "00000000-0000-4000-8000-000000000002"
	testAsset2  = "00000000-0000-4000-8000-000000000003"
	testUserID  = "00000000-0000-4000-8000-000000000004"
)

func TestAlbumAssetMutationsAndMembershipV3_2_4(t *testing.T) {
	var membershipReads int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer user-session" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/albums/"+testAlbumID+"/assets" && r.Method == http.MethodPut:
			var body struct {
				IDs []string `json:"ids"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode add body: %v", err)
			}
			if !reflect.DeepEqual(body.IDs, []string{testAsset1, testAsset2}) {
				t.Errorf("add body = %+v", body)
			}
			_, _ = w.Write([]byte(`[{"id":"` + testAsset1 + `","success":true},{"id":"` + testAsset2 + `","success":false,"error":"duplicate","errorMessage":"already in album"}]`))
		case r.URL.Path == "/api/albums/"+testAlbumID+"/assets" && r.Method == http.MethodDelete:
			var body struct {
				IDs []string `json:"ids"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode remove body: %v", err)
			}
			if !reflect.DeepEqual(body.IDs, []string{testAsset1}) {
				t.Errorf("remove body = %+v", body)
			}
			_, _ = w.Write([]byte(`[{"id":"` + testAsset1 + `","success":true}]`))
		case r.URL.Path == "/api/search/metadata" && r.Method == http.MethodPost:
			var body struct {
				Filter struct {
					AlbumIDs map[string][]string            `json:"albumIds"`
					Or       []map[string]map[string]string `json:"or"`
				} `json:"filter"`
				Size int `json:"size"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode membership body: %v", err)
			}
			if !reflect.DeepEqual(body.Filter.AlbumIDs["any"], []string{testAlbumID}) || body.Size != len(body.Filter.Or) || len(body.Filter.Or) == 0 {
				t.Errorf("membership filter = %+v", body)
			}
			membershipReads++
			_, _ = w.Write([]byte(`{"assets":{"items":[{"id":"` + testAsset1 + `"},{"id":"` + testAsset2 + `"}]}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	add, err := AddAssetsToAlbum(context.Background(), srv.Client(), srv.URL, "user-session", testAlbumID, []string{testAsset1, testAsset2})
	if err != nil {
		t.Fatalf("add assets: %v", err)
	}
	if len(add) != 2 || !add[0].Success || add[1].Success || add[1].Error != "duplicate" || add[1].ID != testAsset2 {
		t.Fatalf("add results = %+v", add)
	}
	membership, err := AlbumAssetMembership(context.Background(), srv.Client(), srv.URL, "user-session", testAlbumID, []string{testAsset1, testAsset2})
	if err != nil {
		t.Fatalf("read add membership: %v", err)
	}
	if !membership[testAsset1] || !membership[testAsset2] {
		t.Fatalf("membership readback = %#v", membership)
	}
	removed, err := RemoveAssetsFromAlbum(context.Background(), srv.Client(), srv.URL, "user-session", testAlbumID, []string{testAsset1})
	if err != nil {
		t.Fatalf("remove asset: %v", err)
	}
	if len(removed) != 1 || !removed[0].Success || membershipReads != 1 {
		t.Fatalf("remove results=%+v membership reads=%d", removed, membershipReads)
	}
}

func TestAlbumShareAndRoleRoutesV3_2_4(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer user-session" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.Method + " " + r.URL.Path {
		case "PUT /api/albums/" + testAlbumID + "/users":
			var body struct {
				AlbumUsers []struct {
					UserID string `json:"userId"`
					Role   string `json:"role"`
				} `json:"albumUsers"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode add users: %v", err)
			}
			if len(body.AlbumUsers) != 1 || body.AlbumUsers[0].UserID != testUserID || body.AlbumUsers[0].Role != "viewer" {
				t.Errorf("add users body = %+v", body)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + testAlbumID + `","albumName":"Family","assetCount":0,"shared":true,"albumUsers":[]}`))
		case "PUT /api/albums/" + testAlbumID + "/user/" + testUserID:
			var body struct {
				Role string `json:"role"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Role != "editor" {
				t.Errorf("role body=%+v err=%v", body, err)
			}
			w.WriteHeader(http.StatusNoContent)
		case "DELETE /api/albums/" + testAlbumID + "/user/" + testUserID:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	if _, err := AddUsersToAlbum(context.Background(), srv.Client(), srv.URL, "user-session", testAlbumID, []AlbumUserAdd{{UserID: testUserID, Role: "viewer"}}); err != nil {
		t.Fatalf("add user: %v", err)
	}
	if err := UpdateAlbumUserRole(context.Background(), srv.Client(), srv.URL, "user-session", testAlbumID, testUserID, "editor"); err != nil {
		t.Fatalf("update role: %v", err)
	}
	if err := RemoveUserFromAlbum(context.Background(), srv.Client(), srv.URL, "user-session", testAlbumID, testUserID); err != nil {
		t.Fatalf("remove user: %v", err)
	}
	if !reflect.DeepEqual(calls, []string{
		"PUT /api/albums/" + testAlbumID + "/users",
		"PUT /api/albums/" + testAlbumID + "/user/" + testUserID,
		"DELETE /api/albums/" + testAlbumID + "/user/" + testUserID,
	}) {
		t.Fatalf("calls = %v", calls)
	}
}
