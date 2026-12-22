package jellyfin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// gatewayFixture 造一个最小网关:上游(upstream)+ 会话解析(返回固定
// 用户 token)+ 实例基址。返回网关与铸造辅助。
type gatewayFixture struct {
	g        *Gateway
	upstream *httptest.Server
	upReqs   int64 // 上游收到的请求计数(凭据隔离实证)
}

func newGatewayFixture(t *testing.T, handler http.Handler) *gatewayFixture {
	t.Helper()
	f := &gatewayFixture{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.upReqs++
		handler.ServeHTTP(w, r)
	}))
	f.upstream = up
	identity := clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "gw-dev", Version: "0.1.0"}
	f.g = NewGateway(identity,
		func(ctx context.Context, sessionID, principalUID, instanceUID string) (string, error) {
			if sessionID != "sess-1" || principalUID != "p-1" || instanceUID != "app-1" {
				return "", errs.E(errs.CodePermissionDenied, "fixture: binding refused")
			}
			return "user-token", nil
		},
		func(ctx context.Context, instanceUID string) (string, *http.Client, error) {
			return up.URL, up.Client(), nil
		})
	return f
}

func (f *gatewayFixture) issue(t *testing.T, dec PlaybackDecision) string {
	t.Helper()
	id, err := f.g.IssueTicket(dec, "sess-1", "p-1", "app-1", "ref-1")
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}
	return id
}

// ticket 绑定:其他 session/主体 = PERMISSION_DENIED;未知与过期 =
// resource_expired 语义(NOT_FOUND + detail),不给探测者区分信息。
func TestGatewayTicketBinding(t *testing.T) {
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "bytes")
	}))
	id := f.issue(t, PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/x/stream", UpstreamQuery: url.Values{"static": []string{"true"}}, PlaySessionID: "ps-1"})

	serve := func(sess, principal string) error {
		req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
		rec := httptest.NewRecorder()
		return f.g.ServeResource(context.Background(), rec, req, sess, principal)
	}
	if err := serve("other", "p-1"); !isCode(err, errs.CodePermissionDenied) {
		t.Fatalf("foreign session not denied: %v", err)
	}
	if err := serve("sess-1", "p-2"); !isCode(err, errs.CodePermissionDenied) {
		t.Fatalf("foreign principal not denied: %v", err)
	}
	if err := serve("sess-1", "p-1"); err != nil {
		t.Fatalf("bound session refused: %v", err)
	}

	// 过期:直接操纵时钟。
	f.g.now = func() time.Time { return time.Now().Add(2 * ticketTTL) }
	if err := serve("sess-1", "p-1"); !isCode(err, errs.CodeNotFound) || errDetails(err)["mediaError"] != "resource_expired" {
		t.Fatalf("expired ticket not resource_expired: %v (%v)", err, errDetails(err))
	}
}

// naslo-ecpcn ①(jellyfin 同形评估):serveStream 的头白名单同样必须原样
// 转发上游缓存策略——上游若以 Cache-Control 声明可缓存性,产品面不得
// 悄悄剥掉(浏览器缓存语义与 immich 流面同一裁决)。
func TestGatewayStreamForwardsUpstreamCacheControl(t *testing.T) {
	const cc = "public, max-age=3600"
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", cc)
		_, _ = io.WriteString(w, "image")
	}))
	id := f.issue(t, PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Items/x/Images/Primary",
		UpstreamQuery: url.Values{"static": []string{"true"}}, PlaySessionID: "ps-1"})
	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
	rec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); err != nil {
		t.Fatalf("image stream: %v", err)
	}
	if got := rec.Header().Get("Cache-Control"); got != cc {
		t.Fatalf("Cache-Control = %q, want the upstream policy verbatim %q", got, cc)
	}
}

// Range 透传与合法头保留:上游 206 的 Content-Range/ETag/Last-Modified
// 原样到达客户端;200/206 之外 typed 上抛(401 不换凭据重试——请求计
// 数恒为 1,结构性无管理 key 路径)。
func TestGatewayStreamRangeAndAuthIsolation(t *testing.T) {
	sawRange := ""
	sawAuth := ""
	sawKey := ""
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawRange = r.Header.Get("Range")
		sawAuth = r.Header.Get("Authorization")
		sawKey = r.URL.Query().Get("api_key")
		if r.URL.Query().Get("static") != "true" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Range") == "bytes=0-99" {
			w.Header().Set("Content-Range", "bytes 0-99/80467")
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("ETag", "etag-1")
			w.Header().Set("Content-Type", "video/mp4")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, strings.Repeat("x", 100))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "full")
	}))
	id := f.issue(t, PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/x/stream",
		UpstreamQuery: url.Values{"static": []string{"true"}, "api_key": []string{"LEAKED-USER-TOKEN"}}, PlaySessionID: "ps-1"})

	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
	req.Header.Set("Range", "bytes=0-99")
	rec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); err != nil {
		t.Fatalf("range request: %v", err)
	}
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("range status = %d, want 206", rec.Code)
	}
	if rec.Header().Get("Content-Range") != "bytes 0-99/80467" || rec.Header().Get("ETag") != "etag-1" ||
		rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("legal headers dropped: %v", rec.Header())
	}
	// naslo-zp23:流面字节响应一律 nosniff(files_preview.go 同款纪律)。
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("stream response missing nosniff: %q", got)
	}
	if sawRange != "bytes=0-99" {
		t.Fatalf("range not forwarded: %q", sawRange)
	}
	if !strings.Contains(sawAuth, `Token="user-token"`) {
		t.Fatalf("upstream credential is not the user session: %q", sawAuth)
	}
	if sawKey != "" {
		t.Fatalf("upstream saw a leaked api_key query: %q", sawKey)
	}

	// 上游 404:一次请求,typed 上抛,零重试(计数恒 1;结构性无管理
	// key 路径,401 同路径)。
	f.upReqs = 0
	id401 := f.issue(t, PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/dead/stream",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-2"})
	req2 := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id401, nil)
	rec2 := httptest.NewRecorder()
	err := f.g.ServeResource(context.Background(), rec2, req2, "sess-1", "p-1")
	if !isCode(err, errs.CodeNotFound) {
		t.Fatalf("upstream 404 not typed: %v", err)
	}
	if f.upReqs != 1 {
		t.Fatalf("upstream saw %d requests for one resource call; retry path exists", f.upReqs)
	}
}

// HLS 再 ticket 化:master 清单的子资源行变成产品资源 URL;子 ticket
// 同边界可取;子清单里的分片行同理;上游各级看不到 ApiKey;异主机引
// 用 typed 拒绝。
func TestGatewayPlaylistRewritesNestedResources(t *testing.T) {
	upPath := ""
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upPath = r.URL.Path
		if k := r.URL.Query().Get("ApiKey"); k != "" {
			t.Errorf("upstream saw a leaked ApiKey: %q", k)
		}
		switch r.URL.Path {
		case "/videos/x/master.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=128000\nmain.m3u8?ApiKey=SECRET&PlaySessionId=ps-1\n")
		case "/videos/x/main.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = io.WriteString(w, "#EXTM3U\nhls1/main/0.ts?ApiKey=SECRET\n")
		case "/videos/x/hls1/main/0.ts":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "segment-bytes")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	id := f.issue(t, PlaybackDecision{Method: "Transcode", UpstreamPath: "/videos/x/master.m3u8",
		UpstreamQuery: url.Values{"ApiKey": []string{"SECRET"}}, PlaySessionID: "ps-1", Container: "ts"})

	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
	rec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); err != nil {
		t.Fatalf("master playlist: %v", err)
	}
	body := rec.Body.String()
	if rec.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" || !strings.HasPrefix(body, "#EXTM3U") {
		t.Fatalf("playlist envelope wrong: %q %q", rec.Header().Get("Content-Type"), body)
	}
	// naslo-zp23:改写后的清单同为字节响应,nosniff 照写。
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("playlist response missing nosniff: %q", got)
	}
	lines := nonCommentLines(body)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "/api/media/resources/") {
		t.Fatalf("child URL not ticketed: %q", lines)
	}

	// 子 ticket:同 session 可取,命中子清单。
	child := strings.TrimPrefix(lines[0], "/api/media/resources/")
	req2 := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+child, nil)
	rec2 := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec2, req2, "sess-1", "p-1"); err != nil {
		t.Fatalf("child playlist: %v", err)
	}
	grand := nonCommentLines(rec2.Body.String())
	if len(grand) != 1 || !strings.HasPrefix(grand[0], "/api/media/resources/") {
		t.Fatalf("grandchild URL not ticketed: %q", grand)
	}
	// 分片:字节流原样、ApiKey 已剥。
	gid := strings.TrimPrefix(grand[0], "/api/media/resources/")
	req3 := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+gid, nil)
	rec3 := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec3, req3, "sess-1", "p-1"); err != nil {
		t.Fatalf("segment: %v", err)
	}
	if rec3.Body.String() != "segment-bytes" {
		t.Fatalf("segment bytes = %q", rec3.Body.String())
	}
	if upPath != "/videos/x/hls1/main/0.ts" {
		t.Fatalf("upstream path = %q", upPath)
	}

	// 异主机引用 typed 拒绝。
	foreign := f.issue(t, PlaybackDecision{Method: "Transcode", UpstreamPath: "/videos/evil/master.m3u8",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-3", Container: "ts"})
	// 注入一个异主机子资源行:本地伪造上游响应。
	foreignHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "http://evil.example/seg.ts\n")
	})
	f2 := newGatewayFixture(t, foreignHandler)
	defer f2.upstream.Close()
	fid := f2.issue(t, PlaybackDecision{Method: "Transcode", UpstreamPath: "/videos/evil/master.m3u8",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-3", Container: "ts"})
	req4 := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+fid, nil)
	rec4 := httptest.NewRecorder()
	if err := f2.g.ServeResource(context.Background(), rec4, req4, "sess-1", "p-1"); !isCode(err, errs.CodeDependencyBlocked) {
		t.Fatalf("foreign host not refused: %v", err)
	}
	_ = foreign
}

func TestGatewayRejectsUpstreamRedirectWithoutFollowingIt(t *testing.T) {
	targetRequested := false
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Videos/x/stream" {
			w.Header().Set("Location", "/redirect-target")
			w.WriteHeader(http.StatusFound)
			return
		}
		if r.URL.Path == "/redirect-target" {
			targetRequested = true
			_, _ = io.WriteString(w, "redirect target")
			return
		}
		t.Errorf("unexpected upstream path %q", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	f.g.base = func(context.Context, string) (string, *http.Client, error) {
		return f.upstream.URL, newHTTPClient(), nil
	}
	id := f.issue(t, PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/x/stream",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-redirect"})
	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
	rec := httptest.NewRecorder()
	err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1")
	if !isCode(err, errs.CodeDependencyBlocked) || errDetails(err)["mediaError"] != stateBackendContractMismatch {
		t.Fatalf("redirect response = %v (%v), want typed backend contract mismatch", err, errDetails(err))
	}
	if targetRequested || f.upReqs != 1 {
		t.Fatalf("redirect target was followed: targetRequested=%t upstreamRequests=%d", targetRequested, f.upReqs)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("redirect body reached client: %q", rec.Body.String())
	}
}

// 上游 416 连头直写(naslo-6xx.32;头注「200/206/304/416 正确传递」):
// 播放器以越界 Range 探测媒体时长,416+Content-Range: bytes */total 是
// 探测语义本体——折进 upstreamError 会归一成 DEPENDENCY_BLOCKED→客户
// 端 409 信封,探测降级成故障。钉:客户端收到 416 状态与合法头直写,
// ServeResource 无 typed 错误。
func TestGatewayUpstream416Passthrough(t *testing.T) {
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=99999999-" {
			// 实测服务器姿势:416 + Content-Range: bytes */总长(无体)。
			w.Header().Set("Content-Range", "bytes */80467")
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Type", "video/mp4")
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "full")
	}))
	id := f.issue(t, PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/x/stream",
		UpstreamQuery: url.Values{"static": []string{"true"}}, PlaySessionID: "ps-1"})

	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
	req.Header.Set("Range", "bytes=99999999-")
	rec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); err != nil {
		t.Fatalf("upstream 416 surfaced as typed error: %v (%v)", err, errDetails(err))
	}
	if rec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("416 status = %d, want direct 416", rec.Code)
	}
	if rec.Header().Get("Content-Range") != "bytes */80467" || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("416 legal headers dropped: %v", rec.Header())
	}
}

// HEAD 放行(naslo-6xx.32;RFC 9110 §9.3.2:HEAD = GET 的头语义、无
// body)。钉死的分支行为:上游恒收 GET(上游契约只按 GET 钉,不猜上游
// 的 HEAD 差异),Range 照 GET 透传——200/206 状态由上游对同一 GET 的
// 实答决定,与 GET 逐字一致;网关只抑制写给客户端的 body,合法头
// (Content-Length/Content-Range/Content-Type)原样保留(HEAD 的
// Content-Length 语义 = 等价 GET 的体长)。POST 仍 405。
func TestGatewayHeadPassthrough(t *testing.T) {
	sawMethod := ""
	sawRange := ""
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawMethod = r.Method
		sawRange = r.Header.Get("Range")
		if r.Header.Get("Range") == "bytes=0-99" {
			w.Header().Set("Content-Range", "bytes 0-99/80467")
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Type", "video/mp4")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, strings.Repeat("x", 100))
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "full")
	}))
	id := f.issue(t, PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/x/stream",
		UpstreamQuery: url.Values{"static": []string{"true"}}, PlaySessionID: "ps-1"})

	// HEAD 无 Range:200、Content-Length 保留、body 零字节。
	req := httptest.NewRequest(http.MethodHead, "/api/media/resources/"+id, nil)
	rec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); err != nil {
		t.Fatalf("HEAD request: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD status = %d, want 200", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("HEAD body = %d bytes, want 0", rec.Body.Len())
	}
	if rec.Header().Get("Content-Length") != "4" || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("HEAD legal headers dropped: %v", rec.Header())
	}
	if sawMethod != http.MethodGet {
		t.Fatalf("upstream saw %s, want GET (HEAD never leaves the gateway)", sawMethod)
	}

	// HEAD 带 Range:206、Content-Range 保留、body 零字节;Range 照 GET
	// 透传(状态语义与 GET 同源)。
	sawRange = ""
	req2 := httptest.NewRequest(http.MethodHead, "/api/media/resources/"+id, nil)
	req2.Header.Set("Range", "bytes=0-99")
	rec2 := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec2, req2, "sess-1", "p-1"); err != nil {
		t.Fatalf("HEAD range request: %v", err)
	}
	if rec2.Code != http.StatusPartialContent {
		t.Fatalf("HEAD range status = %d, want 206", rec2.Code)
	}
	if rec2.Body.Len() != 0 {
		t.Fatalf("HEAD range body = %d bytes, want 0", rec2.Body.Len())
	}
	if rec2.Header().Get("Content-Range") != "bytes 0-99/80467" {
		t.Fatalf("HEAD range Content-Range dropped: %v", rec2.Header())
	}
	if sawRange != "bytes=0-99" {
		t.Fatalf("HEAD range not forwarded: %q", sawRange)
	}

	// 方法门:其余方法仍 405。
	req3 := httptest.NewRequest(http.MethodPost, "/api/media/resources/"+id, nil)
	rec3 := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec3, req3, "sess-1", "p-1"); !isCode(err, errs.CodeMethodNotAllowed) {
		t.Fatalf("POST not denied: %v", err)
	}
}

func nonCommentLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}
