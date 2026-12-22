package immich

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// assets.go / sessions.go 客户端面的钉测:钉的是本包对"钉定契约形状"
// 的纪律(multipart 字段名逐字、bearer 必带、Range 头透传、非 2xx 观测
// 事实进错误、status 如实透传)。真实上游的形状由 apps 的 immich 契约
// 矩阵测试实机钉死。

func TestUploadAssetContract(t *testing.T) {
	var gotCT, gotAuth string
	var gotFields map[string][]string
	var gotFile string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/assets" {
			t.Errorf("hit %q, want /api/assets", r.URL.Path)
		}
		gotCT = r.Header.Get("Content-Type")
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart parse: %v", err)
			w.WriteHeader(400)
			return
		}
		gotFields = r.MultipartForm.Value
		f, _, ferr := r.FormFile("assetData")
		if ferr != nil {
			t.Errorf("assetData part: %v", ferr)
			w.WriteHeader(400)
			return
		}
		raw, _ := io.ReadAll(f)
		_ = f.Close()
		gotFile = string(raw)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"asset-1","status":"created"}`))
	}))
	defer srv.Close()

	up, err := UploadAsset(context.Background(), srv.Client(), srv.URL, "user-token", UploadAssetInput{
		AssetData:      []byte("png-bytes"),
		Filename:       "shot.png",
		FileCreatedAt:  time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC),
		FileModifiedAt: time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if up.ID != "asset-1" || up.Status != "created" {
		t.Fatalf("upload read-back = %+v", up)
	}
	if !strings.HasPrefix(gotAuth, "Bearer user-token") {
		t.Fatalf("upload bearer missing: %q", gotAuth)
	}
	if !strings.HasPrefix(gotCT, "multipart/form-data") {
		t.Fatalf("content type = %q", gotCT)
	}
	if gotFile != "png-bytes" {
		t.Fatalf("asset bytes not forwarded: %q", gotFile)
	}
	for _, k := range []string{"fileCreatedAt", "fileModifiedAt", "filename"} {
		if len(gotFields[k]) != 1 || gotFields[k][0] == "" {
			t.Fatalf("required field %s missing: %v", k, gotFields)
		}
	}
	if gotFields["filename"][0] != "shot.png" {
		t.Fatalf("filename field drifted: %v", gotFields["filename"])
	}

	// 200 = 重复(duplicate):上游如实透传,不折算成 created。
	dup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"asset-1","status":"duplicate"}`))
	}))
	defer dup.Close()
	up, err = UploadAsset(context.Background(), dup.Client(), dup.URL, "user-token", UploadAssetInput{
		AssetData: []byte("x"), FileCreatedAt: time.Now(), FileModifiedAt: time.Now()})
	if err != nil || up.Status != "duplicate" {
		t.Fatalf("duplicate upload = %+v err=%v", up, err)
	}

	// 拒绝面:bearer 缺席 / 空 assetData / 缺时间戳 / 上游 4xx 观测事实。
	if _, err := UploadAsset(context.Background(), srv.Client(), srv.URL, "", UploadAssetInput{
		AssetData: []byte("x"), FileCreatedAt: time.Now(), FileModifiedAt: time.Now()}); err == nil {
		t.Fatal("bearer-less upload accepted")
	}
	if _, err := UploadAsset(context.Background(), srv.Client(), srv.URL, "t", UploadAssetInput{
		FileCreatedAt: time.Now(), FileModifiedAt: time.Now()}); err == nil {
		t.Fatal("empty asset accepted")
	}
	refused := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Unauthorized"}`))
	}))
	defer refused.Close()
	if _, err := UploadAsset(context.Background(), refused.Client(), refused.URL, "t", UploadAssetInput{
		AssetData: []byte("x"), FileCreatedAt: time.Now(), FileModifiedAt: time.Now()}); err == nil ||
		!strings.Contains(err.Error(), "401") {
		t.Fatalf("upstream refusal not surfaced: %v", err)
	}
}

func TestAssetDetailAndSearchContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/assets/"):
			if r.Header.Get("Authorization") != "Bearer user-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"id":"asset-1","originalFileName":"shot.png","type":"IMAGE","ownerId":"u-1","unknownField":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/search/metadata":
			var in struct {
				OriginalFileName string `json:"originalFileName"`
				Filter           struct {
					OriginalFileName struct {
						Eq string `json:"eq"`
					} `json:"originalFileName"`
				} `json:"filter"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			// v3.2.4 契约:文件名过滤走结构化 filter(顶层字段已
			// deprecated,实机不再命中);响应是 {assets:{items}} 嵌套。
			if in.Filter.OriginalFileName.Eq != "shot" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if in.OriginalFileName != "" {
				t.Errorf("deprecated top-level originalFileName sent: %q", in.OriginalFileName)
			}
			_, _ = w.Write([]byte(`{"albums":{"items":[],"total":0},"assets":{"count":1,"items":[{"id":"asset-1","originalFileName":"shot.png","type":"IMAGE","ownerId":"u-1"}],"nextCursor":null},"facets":[]}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	d, err := AssetDetail(context.Background(), srv.Client(), srv.URL, "user-token", "asset-1")
	if err != nil || d.OriginalFileName != "shot.png" || d.Type != "IMAGE" || d.OwnerID != "u-1" {
		t.Fatalf("detail = %+v err=%v", d, err)
	}
	hits, err := SearchAssetsByOriginalFileName(context.Background(), srv.Client(), srv.URL, "user-token", "shot")
	if err != nil || len(hits) != 1 || hits[0].ID != "asset-1" {
		t.Fatalf("search = %+v err=%v", hits, err)
	}
	if _, err := SearchAssetsByOriginalFileName(context.Background(), srv.Client(), srv.URL, "", "shot"); err == nil {
		t.Fatal("bearer-less search accepted")
	}
}

// 资源面:Range 头透传、状态码与应答头如实返回(206 判定是矩阵断言)。
func TestAssetFilePassesThroughRange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-9" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Header.Get("Authorization") != "Bearer user-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Range", "bytes 0-9/100")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer srv.Close()

	code, hdr, body, err := AssetFile(context.Background(), srv.Client(), srv.URL, "user-token",
		"/api/assets/asset-1/original", http.Header{"Range": []string{"bytes=0-9"}})
	if err != nil {
		t.Fatalf("asset file: %v", err)
	}
	if code != http.StatusPartialContent || len(body) != 10 || hdr.Get("Content-Range") == "" {
		t.Fatalf("range read = %d %q %v", code, body, hdr)
	}
	if _, _, _, err := AssetFile(context.Background(), srv.Client(), srv.URL, "", "/api/assets/a/original", nil); err == nil {
		t.Fatal("bearer-less fetch accepted")
	}
}

func TestAssetFileDoesNotFollowSameHostRedirect(t *testing.T) {
	followed := make(chan bool, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/assets/a/original" {
			w.Header().Set("Location", "/api/assets/a/redirect-target")
			w.WriteHeader(http.StatusFound)
			return
		}
		if r.URL.Path == "/api/assets/a/redirect-target" {
			followed <- r.Header.Get("Authorization") == "Bearer session-token"
			_, _ = io.WriteString(w, "redirect target")
			return
		}
		t.Errorf("unexpected upstream path %q", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	code, _, _, err := AssetFile(context.Background(), nil, srv.URL, "session-token",
		"/api/assets/a/original", nil)
	if err != nil {
		t.Fatalf("asset file request: %v", err)
	}
	if code != http.StatusFound {
		t.Fatalf("asset file status = %d, want %d", code, http.StatusFound)
	}
	select {
	case forwarded := <-followed:
		t.Fatalf("same-host redirect target was requested; bearer forwarded=%t", forwarded)
	default:
	}
}

// 全设备撤销(§6.5 逐字):先 DELETE /api/sessions(其他),再 POST
// /api/auth/logout(当前)——顺序钉死;实机钉死上游 deleteAll 保留当前
// session,只调一步不构成"退出所有设备"(修前红存证 naslo-6xx.5.1)。
func TestRevokeAllSessionsContract(t *testing.T) {
	var steps []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer user-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodDelete && r.URL.Path == "/api/sessions":
			steps = append(steps, "delete-all")
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/logout":
			steps = append(steps, "logout-current")
			_, _ = w.Write([]byte(`{"successful":true}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	if err := RevokeAllSessions(context.Background(), srv.Client(), srv.URL, "user-token"); err != nil {
		t.Fatalf("revoke all: %v", err)
	}
	if len(steps) != 2 || steps[0] != "delete-all" || steps[1] != "logout-current" {
		t.Fatalf("revoke sequence drifted: %v (§6.5: others first, then current)", steps)
	}
	if err := RevokeAllSessions(context.Background(), srv.Client(), srv.URL, ""); err == nil {
		t.Fatal("bearer-less revocation accepted")
	}
	// 第一步被上游拒:如实上抛,不继续注销当前(部分撤销是诚实观测)。
	steps = nil
	half := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && r.URL.Path == "/api/sessions" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		t.Errorf("logout attempted after a refused revocation")
		w.WriteHeader(http.StatusNotImplemented)
	}))
	defer half.Close()
	if err := RevokeAllSessions(context.Background(), half.Client(), half.URL, "user-token"); err == nil ||
		!strings.Contains(err.Error(), "401") {
		t.Fatalf("refused first step not surfaced: %v", err)
	}
}
