package immich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"naslo/internal/errs"
)

// control_test.go — §6.12/§6.14 管理面(x-api-key)与 §6.7/§6.6 流式面
// 的钉测:凭据词(x-api-key 头,不是 Bearer——轮 1 实钉)、逐码接受
// (201/204 不折算)、流式上传/取回的直穿纪律。

func TestLibrariesManagementPlaneContract(t *testing.T) {
	// naslo-l60k:libraryID 过词形门,面内钉测用词形内 UUID 往返。
	libID := "9f0e6f65-2f4a-4a17-9a12-3b6c8d90e00a"
	var gotKey, gotMethod, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotMethod, gotPath = r.Header.Get("x-api-key"), r.Method, r.URL.Path
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/libraries":
			_, _ = w.Write([]byte(`[{"id":"` + libID + `","name":"Ext","ownerId":"u1","importPaths":["/naslo/photos/external/f1"],` +
				`"exclusionPatterns":["**/@eaDir/**"],"assetCount":7,"createdAt":"c","updatedAt":"u"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/libraries":
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"lib2","name":"New","ownerId":"u1","assetCount":0}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/libraries/"+libID:
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			_, _ = w.Write([]byte(`{"id":"` + libID + `","name":"Renamed","ownerId":"u1","assetCount":7}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/libraries/"+libID:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/libraries/"+libID+"/scan":
			w.WriteHeader(http.StatusNoContent)
		default:
			// 预期拒绝面(缺席 id 等):404 是合法观测,由断言判定。
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	libs, err := Libraries(context.Background(), srv.Client(), srv.URL, "mgmt-key")
	if err != nil || len(libs) != 1 || libs[0].AssetCount != 7 || len(libs[0].ImportPaths) != 1 {
		t.Fatalf("libraries = %+v err=%v", libs, err)
	}
	if gotKey != "mgmt-key" {
		t.Fatalf("management key must travel as x-api-key, got %q", gotKey)
	}
	if ExternalImportPath("f1") != "/naslo/photos/external/f1" {
		t.Fatalf("import path derivation drifted: %s", ExternalImportPath("f1"))
	}

	created, err := CreateLibrary(context.Background(), srv.Client(), srv.URL, "mgmt-key", LibraryCreateInput{
		OwnerID: "u1", Name: "New", ImportPaths: []string{ExternalImportPath("f1")},
		ExclusionPatterns: []string{"**/@eaDir/**"},
	})
	if err != nil || created.ID != "lib2" {
		t.Fatalf("create = %+v err=%v", created, err)
	}
	if gotBody["ownerId"] != "u1" {
		t.Fatalf("create body drifted: %v", gotBody)
	}

	name := "Renamed"
	if _, err := UpdateLibrary(context.Background(), srv.Client(), srv.URL, "mgmt-key", libID, LibraryUpdate{Name: &name}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if gotMethod != http.MethodPut || gotPath != "/api/libraries/"+libID {
		t.Fatalf("update hit %s %s (§6.12: 上游 3.2.4 以 PUT 为准)", gotMethod, gotPath)
	}
	if gotBody["name"] != "Renamed" {
		t.Fatalf("update body drifted: %v", gotBody)
	}

	if err := DeleteLibrary(context.Background(), srv.Client(), srv.URL, "mgmt-key", libID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := ScanLibrary(context.Background(), srv.Client(), srv.URL, "mgmt-key", libID); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if gotPath != "/api/libraries/"+libID+"/scan" {
		t.Fatalf("scan hit %s", gotPath)
	}

	// 拒绝面:管理 key 缺席面内拒;上游 200 冒充 204 逐码拒(原则 1);
	// 词形内的缺席 id 走上游 404 观测(naslo-l60k:词形外面内拒,见
	// TestLibraryIDPathGrammarGate)。
	if _, err := CreateLibrary(context.Background(), srv.Client(), srv.URL, "", LibraryCreateInput{OwnerID: "u1"}); err == nil {
		t.Fatal("key-less create accepted")
	}
	if err := DeleteLibrary(context.Background(), srv.Client(), srv.URL, "mgmt-key", "9f0e6f65-2f4a-4a17-9a12-3b6c8d90e00b"); err == nil {
		t.Fatal("404 delete accepted")
	}
}

// naslo-l60k:libraryID 词形门(albumIDPath 同款 UUID v4 文法 + PathEscape
// 兜底)。词形外的 id(含路径分隔符/上跳段)必须面内 typed SCHEMA_INVALID
// 拒绝,一次上游请求都不发生——api 层 UUID 门之后,本面是这条路径唯一的
// 纵深防御腿,libraryID 不得裸拼进请求路径。
func TestLibraryIDPathGrammarGate(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	name := "x"
	for _, bad := range []string{"not-a-uuid", "../../admin", "lib1/scan", "9f0e6f65-2f4a-1a17-9a12-3b6c8d90e001"} {
		if _, err := UpdateLibrary(context.Background(), srv.Client(), srv.URL, "mgmt-key", bad, LibraryUpdate{Name: &name}); err == nil {
			t.Fatalf("update accepted library id %q", bad)
		} else if !isSchemaInvalidT(err) {
			t.Fatalf("update on library id %q = %v, want typed SCHEMA_INVALID", bad, err)
		}
		if err := DeleteLibrary(context.Background(), srv.Client(), srv.URL, "mgmt-key", bad); err == nil {
			t.Fatalf("delete accepted library id %q", bad)
		} else if !isSchemaInvalidT(err) {
			t.Fatalf("delete on library id %q = %v, want typed SCHEMA_INVALID", bad, err)
		}
		if err := ScanLibrary(context.Background(), srv.Client(), srv.URL, "mgmt-key", bad); err == nil {
			t.Fatalf("scan accepted library id %q", bad)
		} else if !isSchemaInvalidT(err) {
			t.Fatalf("scan on library id %q = %v, want typed SCHEMA_INVALID", bad, err)
		}
	}
	if hits != 0 {
		t.Fatalf("refused library ids reached the upstream (%d hits)", hits)
	}

	// 词形内的 id 照常放行(UUID 命中上游 204)。
	good := "9f0e6f65-2f4a-4a17-9a12-3b6c8d90e002"
	if err := ScanLibrary(context.Background(), srv.Client(), srv.URL, "mgmt-key", good); err != nil {
		t.Fatalf("well-shaped library id refused: %v", err)
	}
	if hits != 1 {
		t.Fatalf("well-shaped id hits = %d, want 1", hits)
	}
}

func isSchemaInvalidT(err error) bool {
	var e *errs.Error
	return errors.As(err, &e) && e.Code == errs.CodeSchemaInvalid
}

func TestBackupPlaneContract(t *testing.T) {
	var gotBody map[string]any
	var status atomic.Int32
	status.Store(204)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/jobs":
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.WriteHeader(int(status.Load()))
		case r.Method == http.MethodGet && r.URL.Path == "/api/admin/database-backups":
			_, _ = w.Write([]byte(`{"backups":[{"filename":"immich-db-2026.sql.gz","filesize":1024,"timezone":"UTC"}]}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	if err := CreateDatabaseBackup(context.Background(), srv.Client(), srv.URL, "mgmt-key"); err != nil {
		t.Fatalf("backup job: %v", err)
	}
	if gotBody["name"] != BackupDatabaseJobName {
		t.Fatalf("job name drifted: %v (§6.14 逐字 backup-database)", gotBody)
	}
	backups, err := ListDatabaseBackups(context.Background(), srv.Client(), srv.URL, "mgmt-key")
	if err != nil || len(backups) != 1 || backups[0].Filename != "immich-db-2026.sql.gz" || backups[0].Filesize != 1024 {
		t.Fatalf("backups = %+v err=%v", backups, err)
	}
	if p := DownloadDatabaseBackupPath("a b.sql.gz"); p != "/api/admin/database-backups/a%20b.sql.gz" {
		t.Fatalf("download path drifted: %s", p)
	}
	// 上游 200 冒充 204:入队面逐码拒。
	status.Store(200)
	if err := CreateDatabaseBackup(context.Background(), srv.Client(), srv.URL, "mgmt-key"); err == nil {
		t.Fatal("200 masquerading as 204 accepted")
	}
}

// 流式上传:multipart 词逐字 + x-immich-checksum 头 + 大体直穿(服务端
// 边收边读,不要求客户端整文件缓冲);上游提前 4xx 时 typed 上抛。
func TestUploadAssetStreamContract(t *testing.T) {
	var gotFields map[string][]string
	var gotFile string
	var gotSum string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSum = r.Header.Get("x-immich-checksum")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		gotFields = r.MultipartForm.Value
		f, _, ferr := r.FormFile("assetData")
		if ferr != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		raw, _ := io.ReadAll(f)
		_ = f.Close()
		gotFile = string(raw)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"asset-9","status":"created"}`))
	}))
	defer srv.Close()

	// 2 MiB 随机体:超出任何"顺手缓冲"的预算面,证明流式直穿。
	big := make([]byte, 2<<20)
	for i := range big {
		big[i] = byte(i)
	}
	up, err := UploadAssetStream(context.Background(), srv.Client(), srv.URL, "tok",
		UploadMeta{Filename: "clip.mp4", FileCreatedAt: "2026-10-06T00:00:00Z",
			FileModifiedAt: "2026-10-06T00:00:00Z", Duration: "00:00:02.000", IsFavorite: true},
		"aa11", "video/mp4", strings.NewReader(string(big)))
	if err != nil {
		t.Fatalf("stream upload: %v", err)
	}
	if up.ID != "asset-9" || up.Status != "created" {
		t.Fatalf("upload read-back = %+v", up)
	}
	if gotSum != "aa11" {
		t.Fatalf("checksum header drifted: %q", gotSum)
	}
	if len(gotFile) != len(big) || gotFile[0] != 0 || gotFile[len(gotFile)-1] != byte(len(big)-1) {
		t.Fatalf("streamed bytes not forwarded verbatim (%d bytes)", len(gotFile))
	}
	for _, k := range []string{"filename", "fileCreatedAt", "fileModifiedAt", "isFavorite", "duration"} {
		if len(gotFields[k]) != 1 || gotFields[k][0] == "" {
			t.Fatalf("field %s missing: %v", k, gotFields)
		}
	}
	if gotFields["isFavorite"][0] != "true" || gotFields["duration"][0] != "00:00:02.000" {
		t.Fatalf("meta fields drifted: %v", gotFields)
	}

	// 拒绝面:上游 4xx(响应先于体读完)typed 上抛。
	refused := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Unauthorized error"` + `}`))
	}))
	defer refused.Close()
	if _, err := UploadAssetStream(context.Background(), refused.Client(), refused.URL, "tok",
		UploadMeta{Filename: "x.png", FileCreatedAt: "2026-10-06T00:00:00Z", FileModifiedAt: "2026-10-06T00:00:00Z"},
		"", "image/png", strings.NewReader("bytes")); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("early upstream refusal not surfaced: %v", err)
	}
	if _, err := UploadAssetStream(context.Background(), srv.Client(), srv.URL, "",
		UploadMeta{Filename: "x"}, "", "", nil); err == nil {
		t.Fatal("bearer-less stream upload accepted")
	}
}

// 流式取回:206/Content-Range 原样转发,3xx 不跟随,非 2xx typed 上抛。
func TestStreamAssetFileContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Range") {
		case "bytes=0-9":
			w.Header().Set("Content-Range", "bytes 0-9/100")
			w.Header().Set("Accept-Ranges", "bytes")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("0123456789"))
		case "": // 整文件
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("fullbody"))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	rec := httptest.NewRecorder()
	err := StreamAssetFile(context.Background(), srv.Client(), srv.URL, "tok", "/api/assets/a/original",
		http.Header{"Range": []string{"bytes=0-9"}}, rec)
	if err != nil {
		t.Fatalf("range stream: %v", err)
	}
	if rec.Code != http.StatusPartialContent || rec.Body.Len() != 10 || rec.Header().Get("Content-Range") == "" {
		t.Fatalf("range forward = %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	// naslo-zp23:流面字节响应一律 nosniff(jellyfin gateway 同款)。
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("206 stream missing nosniff: %q", got)
	}

	rec = httptest.NewRecorder()
	if err := StreamAssetFile(context.Background(), srv.Client(), srv.URL, "tok", "/api/assets/a/video", nil, rec); err != nil {
		t.Fatalf("full stream: %v", err)
	}
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "video/mp4" || rec.Body.String() != "fullbody" {
		t.Fatalf("full forward = %d %q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("200 stream missing nosniff: %q", got)
	}

	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusFound)
	}))
	defer redir.Close()
	rec = httptest.NewRecorder()
	if err := StreamAssetFile(context.Background(), redir.Client(), redir.URL, "tok", "/api/assets/a/original", nil, rec); err == nil ||
		!strings.Contains(err.Error(), "redirect") {
		t.Fatalf("redirect not refused: %v", err)
	}
}

// naslo-ecpcn ①:流面应答头白名单必须原样透传上游的缓存策略(缩略图
// 24h 硬缓存是上游实钉事实;白名单丢 Cache-Control 会让浏览器退启发
// 式,放大回源流量——photos.go 注释宣称「由流面应答头白名单原样透传」
// 只有把该头列进白名单才成立)。
func TestStreamAssetFileForwardsUpstreamCacheControl(t *testing.T) {
	const cc = "private, max-age=86400, no-transform, stale-while-revalidate=2592000, stale-if-error=2592000"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", cc)
		w.Header().Set("ETag", `"thumb-1"`)
		_, _ = w.Write([]byte("thumbbytes"))
	}))
	defer srv.Close()
	rec := httptest.NewRecorder()
	if err := StreamAssetFile(context.Background(), srv.Client(), srv.URL, "tok", "/api/assets/a/thumbnail", nil, rec); err != nil {
		t.Fatalf("thumbnail stream: %v", err)
	}
	if got := rec.Header().Get("Cache-Control"); got != cc {
		t.Fatalf("Cache-Control = %q, want the upstream policy verbatim %q", got, cc)
	}
}

func TestStreamAssetFileDoesNotFollowSameHostRedirect(t *testing.T) {
	var followed atomic.Bool
	var forwardedBearer atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/assets/a/original" {
			w.Header().Set("Location", "/api/assets/a/redirect-target")
			w.WriteHeader(http.StatusFound)
			return
		}
		if r.URL.Path == "/api/assets/a/redirect-target" {
			followed.Store(true)
			forwardedBearer.Store(r.Header.Get("Authorization") == "Bearer session-token")
			_, _ = io.WriteString(w, "redirect target")
			return
		}
		t.Errorf("unexpected upstream path %q", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	rec := httptest.NewRecorder()
	err := StreamAssetFile(context.Background(), nil, srv.URL, "session-token",
		"/api/assets/a/original", nil, rec)
	if err == nil {
		t.Fatal("same-host redirect was followed and accepted")
	}
	if followed.Load() {
		t.Fatalf("same-host redirect target was requested; bearer forwarded=%t", forwardedBearer.Load())
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("redirect target body reached client: %q", rec.Body.String())
	}
}

// TestUpstreamStatusErrorEnvelopeCarriesNoUpstreamRouteOrBody 钉 naslo-9n2z0:
// 客户端信封(message 与 details)不携带上游路由与响应体片段——被妥协的
// 上游不得借错误信封获得客户端可见文本通道(integrated-apps README §7
// 「后端具体 Jellyfin/Immich DTO 和路径不泄漏到客户端」;同域
// revocation.go 已按更严规则执行:「响应体不进 wire 细节」)。观测状态码
// 与 typed 码保留;上游 path 与体片段只进服务端日志(运维可观测性在本断
// 言内钉死)。第二腿钉形状漂移解码失败(同一文件另一 body 载体):分诊
// 回退措辞族 "not the pinned contract shape" 必须保留在消息里(photos 九
// 态分诊回退轨,dependencyWord 只认自有措辞族,从不读上游体词)。
func TestUpstreamStatusErrorEnvelopeCarriesNoUpstreamRouteOrBody(t *testing.T) {
	const route = "/api/secret-route"
	const bodyMark = "immich-internal-body-fragment"
	var logBuf bytes.Buffer
	oldW := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(oldW)

	err := upstreamStatusError(route, http.StatusForbidden, []byte(bodyMark))
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("non-typed upstream refusal: %v", err)
	}
	if e.Code != errs.CodePermissionDenied {
		t.Fatalf("code = %s, want PERMISSION_DENIED (the typed code must survive)", e.Code)
	}
	if strings.Contains(e.Message, route) || strings.Contains(e.Message, bodyMark) {
		t.Fatalf("client message carries the upstream route/body: %q", e.Message)
	}
	for k, v := range e.Details {
		if strings.Contains(v, route) || strings.Contains(v, bodyMark) {
			t.Fatalf("client detail %q carries the upstream route/body: %q", k, v)
		}
	}
	if !strings.Contains(logBuf.String(), route) || !strings.Contains(logBuf.String(), bodyMark) {
		t.Fatalf("server log lost the upstream route/body: %q", logBuf.String())
	}

	// 生产路径第二腿:apiKeyDoJSON 的形状漂移解码腿(控制面真实咽喉)。
	dec := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[1,2]`))
	}))
	defer dec.Close()
	var out struct {
		ID string `json:"id"`
	}
	derr := apiKeyDoJSON(context.Background(), dec.Client(), dec.URL, http.MethodGet,
		"/api/whatever", "mgmt-key", nil, ok2xx, &out)
	if derr == nil {
		t.Fatal("array body accepted where the object shape was pinned")
	}
	if !strings.Contains(derr.Error(), "not the pinned contract shape") {
		t.Fatalf("triage fallback family wording lost: %v", derr)
	}
	var de *errs.Error
	if !errors.As(derr, &de) {
		t.Fatalf("non-typed decode refusal: %v", derr)
	}
	if strings.Contains(de.Message, "/api/whatever") || strings.Contains(de.Message, "1,2") {
		t.Fatalf("client message carries the upstream route/body: %q", de.Message)
	}
	if !strings.Contains(logBuf.String(), "/api/whatever") || !strings.Contains(logBuf.String(), "1,2") {
		t.Fatalf("server log lost the route/body on the decode leg: %q", logBuf.String())
	}
}

// rtFunc 是拨号失败注入的最小 RoundTripper(误差文本完全可控,host:port
// 标记确定出现)。
type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestTransportRefusalEnvelopeCarriesNoTransportTextOrRoute 钉 naslo-9n2z0
// 腿②:传输面的客户端信封不携带传输错文本(%v 可含上游 host:port,§12
// 宿主敏感)也不携带上游路由(README §7)——两者只进服务端日志(可观测
// 性在本断言内钉死);typed 码与分诊措辞族保留("is unreachable" = 拨号
// 失败 → backend_unavailable,"not the declared endpoint" = 预算外端点 →
// backend_contract_mismatch,photos 九态分诊回退轨依赖这两族,丢失即分
// 诊回归)。预算腿与拨号腿同姿势。
func TestTransportRefusalEnvelopeCarriesNoTransportTextOrRoute(t *testing.T) {
	const route = "/api/whatever"
	var logBuf bytes.Buffer
	oldW := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(oldW)

	var out struct {
		ID string `json:"id"`
	}
	// 拨号失败腿:误差文本携带可辨识 host:port 标记。
	marker := "dial tcp 10.0.0.5:2283: connect: connection refused"
	client := &http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New(marker)
	})}
	err := apiKeyDoJSON(context.Background(), client, "http://immich.invalid",
		http.MethodGet, route, "mgmt-key", nil, ok2xx, &out)
	var ee *errs.Error
	if !errors.As(err, &ee) {
		t.Fatalf("non-typed transport refusal: %v", err)
	}
	if ee.Code != errs.CodeDependencyBlocked {
		t.Fatalf("code = %s, want DEPENDENCY_BLOCKED (typed code kept)", ee.Code)
	}
	if !strings.Contains(ee.Message, "is unreachable") {
		t.Fatalf("dial-failure wording family lost (triage regression): %q", ee.Message)
	}
	if strings.Contains(ee.Message, marker) {
		t.Fatalf("client message carries the transport error text (host:port, §12): %q", ee.Message)
	}
	if strings.Contains(ee.Message, route) {
		t.Fatalf("client message carries the upstream route: %q", ee.Message)
	}

	// 预算腿:超预算体的固定措辞保留 "not the declared endpoint",路由进日志。
	budget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), MaxProbeBodyBytes+1))
	}))
	defer budget.Close()
	berr := apiKeyDoJSON(context.Background(), budget.Client(), budget.URL,
		http.MethodGet, route, "mgmt-key", nil, ok2xx, &out)
	var be *errs.Error
	if !errors.As(berr, &be) {
		t.Fatalf("non-typed budget refusal: %v", berr)
	}
	if be.Code != errs.CodeDependencyBlocked {
		t.Fatalf("budget code = %s, want DEPENDENCY_BLOCKED", be.Code)
	}
	if !strings.Contains(be.Message, "not the declared endpoint") {
		t.Fatalf("budget wording family lost (triage regression): %q", be.Message)
	}
	if strings.Contains(be.Message, route) {
		t.Fatalf("client message carries the upstream route: %q", be.Message)
	}

	// 运维可观测性:路由与传输错文本都在服务端日志。
	if !strings.Contains(logBuf.String(), marker) || !strings.Contains(logBuf.String(), route) {
		t.Fatalf("server log lost the route/transport text: %q", logBuf.String())
	}
}
