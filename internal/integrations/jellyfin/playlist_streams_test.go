package jellyfin

// playlist_streams_test.go — naslo-6xx.6.2 三面(playlist 写路由/streams
// 投影/下载出口)的真 docker 合同竖切。姿势与 matrix_test.go 同:docker
// 二进制 + daemon + 本地已缓存策展镜像即跑,否则 t.Skip 登记(竖切纪律:
// 测试不真拉外网镜像)。
//
// 素材命名钉(naslo-gm9d,与 matrix_test.go/vertical_test.go 同款修法,
// 修前红在案):明文 "Feature"/"Second" 在有网环境被上游 12.1.0 远程
// 元数据命中改名索引(2026-10-09 naslo-6xx.35 验收红 216s:Late Night
// Double Feature / The Lego Movie 2: The Second Part);文件名带随机
// 后缀 = 远程匹配确定性失败,上游回退文件名,Name 恒等于基名。下文
// 观察轮样本中的 "Feature" 字样为当时素材名的历史存证,非现夹具名。
//
// 实机钉死(2026-10-06,12.1.0 真容器,证据 = 本文件断言;观察轮原始
// 样本逐字存证于票 naslo-6xx.6.2 报告):
//   - streams:GET /Items/{id}?fields=MediaStreams → 顶层 MediaStreams
//     数组;每流携带 Index/Type/Codec/Language/DisplayTitle/IsDefault/
//     IsExternal,音频另有 Channels/Title(12.1.0 原始样本节选:{"Codec":
//     "aac","Language":"eng",...,"Channels":1,...,"Type":"Audio",
//     "Index":2,...,"IsExternal":false} / {"Codec":"subrip",...,"Type":
//     "Subtitle","Index":0,"IsExternal":true,"Path":"/media/Feature.en.srt"});
//     缺 fields 时上游把流嵌在 MediaSources[0].MediaStreams(本集成不取)。
//   - playlist:POST /Playlists?Name&Ids&UserId → 200 {"Id"};空 Ids 也
//     200;GET /Playlists/{id}/Items → {Items,TotalRecordCount};POST/
//     DELETE /Playlists/{id}/Items?Ids&userId → 204;改名 = 用户面 POST
//     /Playlists/{id} 体 {"Name"} → 204 读回生效;删除 = 用户面 DELETE
//     /Items/{playlistId} → 204 读回 404(对照死路:DELETE /Playlists/
//     {id} 405、用户面 POST /Items/{id} 403、控制面全量 RMW 400)。
//   - collection:普通用户 POST /Collections 上游 403(管理动词);控制
//     面 POST /Collections?Name&Ids → 200 {"Id"};POST/DELETE
//     /Collections/{id}/Items?Ids → 204;内容读面 = GET /Items?ParentId
//     (GET /Items/{id}/Items 上游 404);删除 = 控制面 DELETE /Items/
//     {id} → 204 读回 404(对照死路:DELETE /Collections/{id} 404、
//     DELETE /Collections?Ids= 405)。删除的用户面缺席是抖动式异步传播
//     (2026-10-06 实测:管理面立即缺席,用户面单次 404 后紧邻读仍可
//     撞回 200;playlist.go waitForAbsence 以连续两次缺席结算,本测试
//     的删后 NOT_FOUND 断言钉的是该收口契约)。
//   - download:EnableContentDownloading=false → GET /Items/{id}/Download
//     上游 403;=true → 200 原文件流,响应头钉死:Content-Type: video/mp4、
//     Content-Disposition: attachment; filename=Feature.mp4、Accept-Ranges:
//     bytes;Range: bytes=0-99 → 206 + Content-Range: bytes 0-99/<size>。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	curated "naslo/integrations/jellyfin"
	"naslo/internal/errs"
)

// rawProbe 用一个数据面 endpoint 直发请求并返回逐字(status/body/headers),
// 不经 call() 的错误折叠——原始形状的断言腿要看上游原话。
type rawProbe struct {
	e endpoint
}

func (p rawProbe) do(t *testing.T, method, path string, queryKV ...string) (int, string, http.Header) {
	t.Helper()
	q := urlValues(queryKV...)
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return p.raw(t, method, path, nil)
}

func (p rawProbe) doBody(t *testing.T, method, path string, body []byte) (int, string, http.Header) {
	t.Helper()
	return p.raw(t, method, path, body)
}

func (p rawProbe) raw(t *testing.T, method, path string, body []byte) (int, string, http.Header) {
	t.Helper()
	u := strings.TrimRight(p.e.baseURL, "/") + path
	req, err := http.NewRequestWithContext(context.Background(), method, u, nil)
	if err != nil {
		t.Fatalf("probe request build %s %s: %v", method, path, err)
	}
	req.Header.Set("Authorization", p.e.auth)
	_ = body
	resp, err := p.e.client.Do(req)
	if err != nil {
		t.Fatalf("probe request %s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp.StatusCode, sb.String(), resp.Header
}

func urlValues(kv ...string) url.Values {
	out := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = append(out[kv[i]], kv[i+1])
	}
	return out
}

// genMultiStreamMedia 造一个双音轨 + 内嵌字幕的 mp4 和一个外挂 .srt
// (streams 钉腿素材;文件名不含 "sample"——该词被上游解析器忽略,
// vertical_test 同一批实测钉出;外挂字幕按 <视频基名>.en.srt 命名约定
// 挂载,故跟随调用方传入的随机基名,素材命名钉见文件头)。
func genMultiStreamMedia(t *testing.T, mediaDir, featureBase, secondBase string) {
	t.Helper()
	srt := "1\n00:00:00,000 --> 00:00:05,000\nHello from the probe\n\n2\n00:00:05,000 --> 00:00:10,000\nSecond cue\n"
	if err := os.WriteFile(filepath.Join(mediaDir, featureBase+".en.srt"), []byte(srt), 0o644); err != nil {
		t.Fatalf("write srt: %v", err)
	}
	feature := filepath.Join(mediaDir, featureBase+".mp4")
	gen := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=60:size=320x240:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=60",
		"-f", "lavfi", "-i", "sine=frequency=880:duration=60",
		"-i", filepath.Join(mediaDir, featureBase+".en.srt"),
		"-map", "0:v", "-map", "1:a", "-map", "2:a", "-map", "3:s",
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "48k",
		"-c:s", "mov_text",
		"-metadata:s:a:0", "language=eng", "-metadata:s:a:0", "title=English Stereo",
		"-metadata:s:a:1", "language=jpn", "-metadata:s:a:1", "title=Japanese Mono",
		"-metadata:s:s:0", "language=eng",
		"-movflags", "+faststart", feature)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate %s: %v (%s)", featureBase+".mp4", err, out)
	}
	second := filepath.Join(mediaDir, secondBase+".mp4")
	gen2 := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=30:size=320x240:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=30",
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "48k", "-shortest", "-movflags", "+faststart", second)
	if out, err := gen2.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate %s: %v (%s)", secondBase+".mp4", err, out)
	}
}

func TestJellyfinPlaylistStreamsDownloadRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	needFFmpeg(t)
	// 三条真容器腿容器互不相通,并行收总时长(naslo-fs1e;预算形态见
	// vertical_test.go 文件头)。
	t.Parallel()

	ctx := context.Background()
	base := t.TempDir()
	dataDir := filepath.Join(base, "appdata")
	mediaDir := filepath.Join(base, "media")
	for _, d := range []string{dataDir, mediaDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	// 素材命名钉(naslo-gm9d,与 matrix_test.go 同款修法,修前红在案):
	// 明文 "Feature"/"Second" 在有网环境被上游 12.1.0 远程元数据命中改
	// 名索引(2026-10-09 naslo-6xx.35 验收红 216s:waitIndexed 超时,
	// 条目被改名 Late Night Double Feature / The Lego Movie 2: The
	// Second Part——TMDb 按 "Feature"/"Second" 检索命中的真实影片,环
	// 境依赖,非改动面)。文件名带随机后缀 = 远程匹配确定性失败,上游
	// 回退文件名,Name 恒等于基名。"sample" 一词仍回避(被上游解析器
	// 忽略,12.1.0 实机钉出)。本夹具无本地海报供给;外挂 .srt 按视频
	// 基名跟随。
	featureBase := fmt.Sprintf("NasloFeature%d", time.Now().UnixNano())
	secondBase := fmt.Sprintf("NasloSecond%d", time.Now().UnixNano())
	genMultiStreamMedia(t, mediaDir, featureBase, secondBase)

	// naslo-xvzz:容器内挂载落点与库创建 paths 同为策展 MediaTarget 纯
	// 派生(§5.5 两侧同源,建库口已钉恰等)。
	baseURL, _ := startJellyfinContainer(t, bin, "pin2",
		dataDir+":/config", mediaDir+":"+curated.MediaTarget("sf_movies")+":ro")
	waitHealthy(t, baseURL, 5*time.Minute)

	fx := newVerticalFixture(t, baseURL)
	if _, err := fx.svc.InitializeInstance(ctx, "app-1", ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish alice: %v", err)
	}
	lv, err := fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
		Name: "PinMovies", CollectionType: "movies",
		Folders: []SharedFolderRef{{ID: "sf_movies", MountPath: curated.MediaTarget("sf_movies"), AllowedPrincipals: []string{"principal-1"}}},
	})
	if err != nil {
		t.Fatalf("create library: %v", err)
	}
	if _, err := fx.svc.MediaScanLibrary(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("scan: %v", err)
	}
	waitScanIdle(t, fx.mustControl(), 4*time.Minute)

	ids := waitIndexed(t, fx, featureBase, secondBase)
	featureID, secondID := ids[0], ids[1]
	m1, err := fx.store.GetUserMapping(ctx, "app-1", "principal-1")
	if err != nil {
		t.Fatalf("mapping: %v", err)
	}
	tok, err := fx.sealer.Open(ctx, fx.bindingRef("naslo-sess-1"), PurposeUserSession)
	if err != nil {
		t.Fatalf("open user token: %v", err)
	}
	user := rawProbe{e: userSession(fx.base, &http.Client{Timeout: 60 * time.Second},
		clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "naslo-pin2", Version: "0.1.0"}, string(tok))}
	ctl := fx.mustControl()

	// ===== 1. streams 投影(服务面;上游原始形态见文件头钉死表)=====
	detail, err := fx.svc.MediaItem(ctx, sessAuth("naslo-sess-1"), featureID)
	if err != nil {
		t.Fatalf("item detail: %v", err)
	}
	if len(detail.Streams) < 4 {
		t.Fatalf("streams projection = %+v, want video+2 audio+subtitle", detail.Streams)
	}
	var video, subExternal, subEmbedded int
	var audioLangs []string
	for _, s := range detail.Streams {
		switch {
		case s.Type == "Video" && s.Codec == "h264":
			video++
		case s.Type == "Audio" && s.Codec == "aac":
			audioLangs = append(audioLangs, s.Language)
			if s.Channels == nil {
				t.Fatalf("audio stream %d carries no Channels (pinned upstream field)", s.Index)
			}
		case s.Type == "Subtitle" && s.Codec == "subrip" && s.IsExternal:
			subExternal++
		case s.Type == "Subtitle" && s.Codec == "mov_text" && !s.IsExternal:
			subEmbedded++
		}
		if s.DisplayTitle == "" {
			t.Fatalf("stream %d (%s) carries no DisplayTitle (pinned upstream field)", s.Index, s.Type)
		}
	}
	if video != 1 || len(audioLangs) != 2 || subExternal != 1 || subEmbedded != 1 {
		t.Fatalf("stream census video=%d audio=%v subExt=%d subEmb=%d, want 1/2/1/1", video, audioLangs, subExternal, subEmbedded)
	}
	// 列表面不请求 streams(载荷有界;投影增量只进详情面)。
	listPage, err := fx.svc.MediaItems(ctx, sessAuth("naslo-sess-1"), ItemsQuery{Recursive: true, IncludeItemTypes: "Movie"})
	if err != nil {
		t.Fatalf("items list: %v", err)
	}
	for _, it := range listPage.Items {
		if it.Streams != nil {
			t.Fatalf("list face must not carry streams (payload discipline): %+v", it.Streams)
		}
	}

	// ===== 2. playlist 写面(服务面全生命周期)=====
	pl, err := fx.svc.MediaCreatePlaylist(ctx, sessAuth("naslo-sess-1"), "Alpha", []string{featureID, secondID})
	if err != nil {
		t.Fatalf("playlist create: %v", err)
	}
	if pl.Type != "Playlist" || !pl.IsFolder {
		t.Fatalf("playlist read-back = %+v, want type Playlist", pl)
	}
	// 空 itemIds 创建(实测上游 200 {"Id"};类型读回在 CreatePlaylist 内)。
	if _, err := fx.svc.MediaCreatePlaylist(ctx, sessAuth("naslo-sess-1"), "EmptyPlaylist", nil); err != nil {
		t.Fatalf("empty playlist create: %v", err)
	}
	page, err := fx.svc.MediaPlaylistItems(ctx, sessAuth("naslo-sess-1"), pl.ID)
	if err != nil || page.TotalRecordCount != 2 {
		t.Fatalf("playlist items = %+v err=%v, want 2", page, err)
	}
	if err := fx.svc.MediaRemovePlaylistItems(ctx, sessAuth("naslo-sess-1"), pl.ID, []string{secondID}); err != nil {
		t.Fatalf("playlist remove item: %v", err)
	}
	page, err = fx.svc.MediaPlaylistItems(ctx, sessAuth("naslo-sess-1"), pl.ID)
	if err != nil || page.TotalRecordCount != 1 {
		t.Fatalf("playlist items after remove = %+v err=%v, want 1", page, err)
	}
	if err := fx.svc.MediaAddPlaylistItems(ctx, sessAuth("naslo-sess-1"), pl.ID, []string{secondID}); err != nil {
		t.Fatalf("playlist re-add item: %v", err)
	}
	if _, err := fx.svc.MediaUpdatePlaylist(ctx, sessAuth("naslo-sess-1"), pl.ID, "Beta"); err != nil {
		t.Fatalf("playlist rename: %v", err)
	}
	// 改名后条目必须幸存(POST /Playlists/{id} 不是清空动作;补钉)。
	page, err = fx.svc.MediaPlaylistItems(ctx, sessAuth("naslo-sess-1"), pl.ID)
	if err != nil || page.TotalRecordCount != 2 {
		t.Fatalf("playlist items after rename = %+v err=%v, want 2 (rename must not wipe)", page, err)
	}
	if err := fx.svc.MediaDeletePlaylist(ctx, sessAuth("naslo-sess-1"), pl.ID); err != nil {
		t.Fatalf("playlist delete: %v", err)
	}
	if _, err := fx.svc.MediaPlaylistItems(ctx, sessAuth("naslo-sess-1"), pl.ID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("playlist after delete = %v, want typed NOT_FOUND", err)
	}

	// ===== 3. collection 写面(管理动词;用户面创建 403 钉死)=====
	st, body, _ := user.do(t, http.MethodPost, "/Collections", "Name", "UserColl", "Ids", featureID)
	if st != http.StatusForbidden {
		t.Fatalf("user-face POST /Collections = %d body=%s, want 403 (management verb, pinned)", st, clip(body, 256))
	}
	coll, err := fx.svc.MediaCreateCollection(ctx, sessAuth("naslo-sess-1"), "PinColl", []string{featureID})
	if err != nil {
		t.Fatalf("collection create: %v", err)
	}
	if coll.Type != "BoxSet" || !coll.IsFolder {
		t.Fatalf("collection read-back = %+v, want type BoxSet", coll)
	}
	if err := fx.svc.MediaAddCollectionItems(ctx, sessAuth("naslo-sess-1"), coll.ID, []string{secondID}); err != nil {
		t.Fatalf("collection add: %v", err)
	}
	// 内容读面 = ParentId 浏览(实测钉死;GET /Items/{id}/Items 是 404 死路)。
	if st, body, _ = user.do(t, http.MethodGet, "/Items/"+coll.ID+"/Items", "userId", m1.BackendUserID); st != http.StatusNotFound {
		t.Fatalf("GET /Items/{collId}/Items = %d body=%s, want 404 (dead route, pinned)", st, clip(body, 256))
	}
	collPage, err := fx.svc.MediaItems(ctx, sessAuth("naslo-sess-1"), ItemsQuery{ParentID: coll.ID})
	if err != nil || collPage.TotalRecordCount != 2 {
		t.Fatalf("collection contents = %+v err=%v, want 2", collPage, err)
	}
	if err := fx.svc.MediaRemoveCollectionItems(ctx, sessAuth("naslo-sess-1"), coll.ID, []string{secondID}); err != nil {
		t.Fatalf("collection remove: %v", err)
	}
	if err := fx.svc.MediaDeleteCollection(ctx, sessAuth("naslo-sess-1"), coll.ID); err != nil {
		t.Fatalf("collection delete: %v", err)
	}
	if _, err := fx.svc.MediaItem(ctx, sessAuth("naslo-sess-1"), coll.ID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("collection after delete = %v, want typed NOT_FOUND", err)
	}

	// ===== 4. 下载出口(策略真实执行 + 网关全链)=====
	// 4a. 缺省策略(EnableContentDownloading=false)→ 网关 typed 403。
	if err := ctl.WriteMediaPolicy(ctx, m1.BackendUserID, MediaPolicy{EnabledFolderIDs: []string{lv.UpstreamID}, AllowDownload: false}); err != nil {
		t.Fatalf("write download-off policy: %v", err)
	}
	tk, err := fx.svc.MediaPrepareDownload(ctx, sessAuth("naslo-sess-1"), featureID)
	if err != nil {
		t.Fatalf("download prepare: %v", err)
	}
	if tk.ResourceURL == "" || !strings.HasPrefix(tk.ResourceURL, "/api/media/resources/") {
		t.Fatalf("download ticket = %+v, want product resource route", tk)
	}
	denied := gatewayServe(t, fx, tk.ResourceURL, nil)
	if denied.err == nil {
		t.Fatalf("policy-off download = %d %q, want typed refusal", denied.code, clip(denied.body, 256))
	}
	if !errs.Is(denied.err, errs.CodePermissionDenied) {
		t.Fatalf("policy-off download err = %v, want typed PERMISSION_DENIED", denied.err)
	}
	// 4b. 打开下载权限(真实写 UserPolicy)→ 200 原文件 + 钉死头。
	if err := ctl.WriteMediaPolicy(ctx, m1.BackendUserID, MediaPolicy{EnabledFolderIDs: []string{lv.UpstreamID}, AllowDownload: true}); err != nil {
		t.Fatalf("write download-on policy: %v", err)
	}
	// 上游对用户会话策略的传播是异步的(同文件头部记录的抖动式传播前
	// 科);有界收敛轮询(playlist.go waitForSettled 的测试同形)代替固定
	// sleep——窗口内反复 prepare+download 直到 200,超时以最后错误收口
	// (naslo-s4am:竞速会伪装成 flaky,typed 结论才进断言)。
	var ok gatewayResult
	deadline := time.Now().Add(30 * time.Second)
	for {
		tk, err = fx.svc.MediaPrepareDownload(ctx, sessAuth("naslo-sess-1"), featureID)
		if err != nil {
			t.Fatalf("download prepare (policy on): %v", err)
		}
		ok = gatewayServe(t, fx, tk.ResourceURL, nil)
		if ok.err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if ok.err != nil {
		t.Fatalf("policy-on download = %v (not 200 within the settle window), want 200 stream", ok.err)
	}
	if got := ok.hdr.Get("Content-Type"); !strings.HasPrefix(got, "video/mp4") {
		t.Fatalf("download Content-Type = %q, want video/mp4 (pinned)", got)
	}
	if cd := ok.hdr.Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, featureBase+".mp4") {
		t.Fatalf("download Content-Disposition = %q, want attachment; filename=%s (pinned)", cd, featureBase+".mp4")
	}
	if !strings.Contains(ok.body, "ftyp") {
		t.Fatalf("download body is not the original mp4 (no ftyp box): %q", clip(ok.body, 64))
	}
	// 4c. Range 透传(§5.8 网关免费得到;下载面同享)。
	rng := gatewayServe(t, fx, tk.ResourceURL, http.Header{"Range": []string{"bytes=0-99"}})
	if rng.err != nil || rng.code != http.StatusPartialContent || rng.hdr.Get("Content-Range") == "" {
		t.Fatalf("download range = err=%v code=%d hdr=%v, want 206 with Content-Range", rng.err, rng.code, rng.hdr)
	}
}

// waitIndexed 等待一批电影被上游索引(返回各自 item id)。
func waitIndexed(t *testing.T, fx *verticalFixture, names ...string) []string {
	t.Helper()
	ctx := context.Background()
	ids := make([]string, len(names))
	deadline := time.Now().Add(3 * time.Minute)
	for anyEmpty(ids) {
		page, err := fx.svc.MediaItems(ctx, sessAuth("naslo-sess-1"), ItemsQuery{Recursive: true, IncludeItemTypes: "Movie"})
		if err != nil {
			t.Fatalf("items: %v", err)
		}
		for i, name := range names {
			for _, it := range page.Items {
				if it.Name == name {
					ids[i] = it.ID
				}
			}
		}
		if !anyEmpty(ids) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("movies never indexed (want %v): %+v", names, page.Items)
		}
		time.Sleep(5 * time.Second)
	}
	return ids
}

func anyEmpty(ids []string) bool {
	for _, id := range ids {
		if id == "" {
			return true
		}
	}
	return false
}

// gatewayResult 是一次网关取流的观察(err != nil = 流开始前的 typed 拒绝)。
type gatewayResult struct {
	code int
	body string
	hdr  http.Header
	err  error
}

// gatewayServe 走一次真网关(会话绑定校验 + 用户 token 流式)。
func gatewayServe(t *testing.T, fx *verticalFixture, path string, hdr http.Header) gatewayResult {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if err := fx.svc.Gateway().ServeResource(context.Background(), rec, req, "naslo-sess-1", "principal-1"); err != nil {
		return gatewayResult{err: err}
	}
	return gatewayResult{code: rec.Code, body: rec.Body.String(), hdr: rec.Header()}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "...(clipped)"
}
