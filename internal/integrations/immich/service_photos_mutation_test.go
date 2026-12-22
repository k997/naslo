package immich

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	immich "naslo/integrations/immich"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// service_photos_mutation_test.go — Photos 资产写动词与上传去重语义的服
// 务面钉测(naslo-6xx.18/6xx.20)。自带上游 stub(数据面端点;不动
// service_test.go 的既有 stub):钉的是请求边界(bearer 用户 session、
// 路径/体词)、写读回投影、上传 status 如实透传、上游 413 typed 词的透
// 传分类。真实上游行为由 curated 包的真 docker 竖切实钉。

// photosMutUpstream 是写动词测试的按路径分派上游 stub。
type photosMutUpstream struct {
	srv *httptest.Server

	mu           sync.Mutex
	lastAuth     map[string]string // path → Authorization/x-api-key 头原词
	lastMethod   map[string]string
	lastBody     map[string]string
	lastQuery    map[string]string
	uploadStatus int // POST /api/assets 的应答码(200/201/413 可编排)
}

func mutBoolPtr(b bool) *bool    { return &b }
func mutStrPtr(s string) *string { return &s }

func (s *photosMutUpstream) auth(path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastAuth[path]
}

func (s *photosMutUpstream) body(path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastBody[path]
}

func newPhotosMutUpstream(t *testing.T) *photosMutUpstream {
	t.Helper()
	u := &photosMutUpstream{
		lastAuth:   map[string]string{},
		lastMethod: map[string]string{},
		lastBody:   map[string]string{},
		lastQuery:  map[string]string{},
	}
	mux := http.NewServeMux()
	// 登记面(EnsureUser/EstablishSession 的既有钉定形状,同 service_test;
	// naslo-c4yr 起 EnsureUser 映射缺席时先 GET 观测再创建)。
	mux.HandleFunc("/api/admin/users", func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.lastAuth[r.URL.Path] = r.Header.Get("x-api-key")
		u.mu.Unlock()
		if r.Method == http.MethodGet {
			// 恢复探测面:空观测集(无孤儿 → 正常创建路径)。
			_, _ = w.Write([]byte(`[]`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"u-uuid-1","email":"naslo-prn-1@users.invalid","name":"Principal","storageLabel":"naslo-prn-1","isAdmin":false}`))
	})
	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"accessToken":"tok-session-1","userId":"u-uuid-1","isAdmin":false}`))
	})
	mux.HandleFunc("/api/users/me", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"id":"u-uuid-1"}`)) })
	// §6.3 初始化门探针(EstablishSession 的基线运行时比对门,naslo-6xx.13;
	// closed 基线 + 已初始化常态,同 service_test stub 形状)。
	mux.HandleFunc("/api/server/config", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"externalDomain":"","isInitialized":true,"isOnboarded":true,` +
			`"loginPageMessage":"","maintenanceMode":false,` +
			`"mapDarkStyleUrl":"https://map.immich.app/dark/style.json",` +
			`"mapLightStyleUrl":"https://map.immich.app/light/style.json",` +
			`"minFaces":1,"oauthAccountManagementUrl":"","oauthButtonText":"",` +
			`"publicUsers":true,"trashDays":30,"userDeleteDelay":7}`))
	})
	// 数据面:时间线(过滤词观察)、资产写三动词、上传双面、check、
	// 详情/OCR(单资产写读回投影)、trash 双腿。
	mux.HandleFunc("/api/timeline/buckets", func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.lastAuth[r.URL.Path] = r.Header.Get("Authorization")
		u.lastQuery[r.URL.Path] = r.URL.RawQuery
		u.mu.Unlock()
		_, _ = w.Write([]byte(`[{"timeBucket":"2026-10-01","count":1}]`))
	})
	mux.HandleFunc("/api/assets/bulk-upload-check", func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.lastAuth[r.URL.Path] = r.Header.Get("Authorization")
		u.lastBody[r.URL.Path] = readAllMut(r)
		u.mu.Unlock()
		_, _ = w.Write([]byte(`{"results":[{"id":"c1","action":"reject","reason":"duplicate","assetId":"asset-1","isTrashed":true}]}`))
	})
	mux.HandleFunc("/api/assets", func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.lastAuth[r.URL.Path] = r.Header.Get("Authorization")
		u.lastMethod[r.URL.Path] = r.Method
		u.lastBody[r.URL.Path] = readAllMut(r)
		u.mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodPost:
			u.mu.Lock()
			code := u.uploadStatus
			u.mu.Unlock()
			w.WriteHeader(code)
			if code == http.StatusOK {
				_, _ = w.Write([]byte(`{"id":"asset-1","status":"duplicate"}`))
			} else {
				_, _ = w.Write([]byte(`{"id":"asset-9","status":"created"}`))
			}
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/assets/asset-1", func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.lastAuth[r.URL.Path] = r.Header.Get("Authorization")
		u.lastMethod[r.URL.Path] = r.Method
		u.lastBody[r.URL.Path] = readAllMut(r)
		u.mu.Unlock()
		if r.Method == http.MethodPut {
			_, _ = w.Write([]byte(`{"id":"asset-1","type":"IMAGE","isFavorite":true,"isTrashed":false,` +
				`"isArchived":false,"visibility":"timeline","exifInfo":{"description":"beach day"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"asset-1","type":"IMAGE","isFavorite":false,"isTrashed":true,"isArchived":true,` +
			`"visibility":"archive","exifInfo":{"dateTimeOriginal":"2026-10-01T00:00:00.000Z"}}`))
	})
	mux.HandleFunc("/api/assets/asset-1/ocr", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"text":"ocr-line"}]`))
	})
	mux.HandleFunc("/api/trash/restore/assets", func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.lastAuth[r.URL.Path] = r.Header.Get("Authorization")
		u.lastBody[r.URL.Path] = readAllMut(r)
		u.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"count":1}`))
	})
	mux.HandleFunc("/api/trash/empty", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"count":0}`))
	})
	u.srv = httptest.NewServer(mux)
	t.Cleanup(u.srv.Close)
	return u
}

func readAllMut(r *http.Request) string {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	return string(raw)
}

// newPhotosMutService 是 newTestService 的写动词变体(自带上游 stub;登
// 记/密封/映射/session 走既有生产路径)。
func newPhotosMutService(t *testing.T) (*Service, *photosMutUpstream) {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	up := newPhotosMutUpstream(t)
	sealer := newFakeSealer()
	if err := sealer.Seal(context.Background(), "sec-mgmt", PurposeManagement, []byte("mgmt-key")); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(ServiceConfig{
		DB:      db,
		Sealer:  sealer,
		BaseURL: func(context.Context, string) (string, *http.Client, error) { return up.srv.URL, up.srv.Client(), nil },
		Now:     func() time.Time { return time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	if _, err := NewStore(db).PutInstance(context.Background(), sampleInstance("app-1")); err != nil {
		t.Fatalf("put instance: %v", err)
	}
	if _, err := svc.EnsureUser(context.Background(), "prn-1", "Principal"); err != nil {
		t.Fatalf("ensure user: %v", err)
	}
	if err := svc.EstablishSession(context.Background(), "naslo-sess-1", "prn-1"); err != nil {
		t.Fatalf("establish session: %v", err)
	}
	return svc, up
}

func TestServicePhotosAssetMutation(t *testing.T) {
	svc, up := newPhotosMutService(t)
	ctx := context.Background()

	// 批量收藏:数据面恒用户 session bearer;体词逐字(ids*)。
	if err := svc.PhotosUpdateAssets(ctx, sessAuth("naslo-sess-1"), []string{"asset-1"},
		immich.AssetPatch{IsFavorite: mutBoolPtr(true)}); err != nil {
		t.Fatalf("bulk favorite: %v", err)
	}
	if up.auth("/api/assets") != "Bearer tok-session-1" {
		t.Fatalf("bulk credential drifted: %q", up.auth("/api/assets"))
	}
	var bulk struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal([]byte(up.body("/api/assets")), &bulk); err != nil || len(bulk.IDs) != 1 {
		t.Fatalf("bulk body drifted: %s err=%v", up.body("/api/assets"), err)
	}

	// 单资产写并读回:上游 200 应答即投影(写后观察零成本)。
	view, err := svc.PhotosUpdateAsset(ctx, sessAuth("naslo-sess-1"), "asset-1",
		immich.AssetPatch{Description: mutStrPtr("beach day")})
	if err != nil {
		t.Fatalf("single update: %v", err)
	}
	if view.ID != "asset-1" || !view.IsFavorite || view.Description != "beach day" {
		t.Fatalf("update read-back = %+v", view)
	}

	// 删除入回收站:体词 force:false。
	if err := svc.PhotosTrashAssets(ctx, sessAuth("naslo-sess-1"), []string{"asset-1"}); err != nil {
		t.Fatalf("trash assets: %v", err)
	}
	if !strings.Contains(up.body("/api/assets"), `"force":false`) {
		t.Fatalf("trash body drifted: %s (force=false = 回收站语义)", up.body("/api/assets"))
	}

	// 时间线过滤词下推:服务面透传客户端过滤词。
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1"), immich.TimelineFilter{
		IsFavorite: mutBoolPtr(true), IsTrashed: mutBoolPtr(false),
	}); err != nil {
		t.Fatalf("filtered buckets: %v", err)
	}
	q := up.lastQuery["/api/timeline/buckets"]
	if !strings.Contains(q, "isFavorite=true") || !strings.Contains(q, "isTrashed=false") {
		t.Fatalf("filter query drifted: %q", q)
	}
	// 零过滤 = 裸路径(上游缺省是竖切事实,服务面不造默认词)。
	if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("unfiltered buckets: %v", err)
	}
	if up.lastQuery["/api/timeline/buckets"] != "" {
		t.Fatalf("unfiltered buckets sent a query: %q", up.lastQuery["/api/timeline/buckets"])
	}
}

// 上传去重语义(6xx.20):status 如实透传不再丢弃;check 结论词逐字;
// 上游 413 typed 词穿过统一咽喉不折算。
func TestServicePhotosUploadSemantics(t *testing.T) {
	svc, up := newPhotosMutService(t)
	ctx := context.Background()

	// 上传:200 = duplicate,status 原样上浮(修前红:服务面即丢弃)。
	up.mu.Lock()
	up.uploadStatus = http.StatusOK
	up.mu.Unlock()
	upRes, err := svc.PhotosUpload(ctx, sessAuth("naslo-sess-1"), immich.UploadMeta{
		Filename: "a.jpg", FileCreatedAt: "2026-10-08T00:00:00Z", FileModifiedAt: "2026-10-08T00:00:00Z",
	}, "", "image/jpeg", strings.NewReader("JPEGBYTES"))
	if err != nil {
		t.Fatalf("duplicate upload: %v", err)
	}
	if upRes.ID != "asset-1" || upRes.Status != "duplicate" {
		t.Fatalf("duplicate upload = %+v (naslo-6xx.20 修前红:status 丢弃)", upRes)
	}
	// 201 = created。
	up.mu.Lock()
	up.uploadStatus = http.StatusCreated
	up.mu.Unlock()
	upRes, err = svc.PhotosUpload(ctx, sessAuth("naslo-sess-1"), immich.UploadMeta{
		Filename: "b.jpg", FileCreatedAt: "2026-10-08T00:00:00Z", FileModifiedAt: "2026-10-08T00:00:00Z",
	}, "", "image/jpeg", strings.NewReader("JPEGBYTES"))
	if err != nil || upRes.Status != "created" {
		t.Fatalf("created upload = %+v err=%v", upRes, err)
	}

	// check:上游结论词(assetId/isTrashed/reason)逐字透传。
	results, err := svc.PhotosUploadCheck(ctx, sessAuth("naslo-sess-1"), []immich.UploadCheckItem{
		{ID: "c1", Checksum: "deadbeef"},
	})
	if err != nil || len(results) != 1 {
		t.Fatalf("check = %+v err=%v", results, err)
	}
	r := results[0]
	if r.ID != "c1" || r.Action != "reject" || r.Reason != "duplicate" || r.AssetID != "asset-1" || !r.IsTrashed {
		t.Fatalf("check result drifted: %+v", r)
	}

	// 上游 413:typed PAYLOAD_TOO_LARGE 穿过 photosUpstreamError 不折算
	// (修前红:无差别 DEPENDENCY_BLOCKED)。
	up.mu.Lock()
	up.uploadStatus = http.StatusRequestEntityTooLarge
	up.mu.Unlock()
	_, err = svc.PhotosUpload(ctx, sessAuth("naslo-sess-1"), immich.UploadMeta{
		Filename: "c.jpg", FileCreatedAt: "2026-10-08T00:00:00Z", FileModifiedAt: "2026-10-08T00:00:00Z",
	}, "", "image/jpeg", strings.NewReader("JPEGBYTES"))
	if !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("quota-full upload = %v, want typed PAYLOAD_TOO_LARGE", err)
	}
}

// TestServePhotosThumbnailSizeVocabulary 钉 naslo-kpsd0:size 词表门在
// 集成层重复(api 层准入不再是唯一防线):词表外 size(注入形)在拼进
// 上游 query 前 typed 拒绝、零上游触达。
func TestServePhotosThumbnailSizeVocabulary(t *testing.T) {
	svc := &Service{} // 词表门先于任何会话/上游触达
	for _, size := range []string{"", "thumbnail?x=1", "../../original", "Original"} {
		err := svc.ServePhotosThumbnail(context.Background(), SessionAuth{},
			httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil),
			"1712f33d-1452-4a76-94b7-cb84d9260878", size)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("size %q = %v, want SCHEMA_INVALID before any upstream reach", size, err)
		}
	}
}
