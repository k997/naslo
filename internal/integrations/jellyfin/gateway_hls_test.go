package jellyfin

// gateway_hls_test.go — naslo-6xx.19:HLS 清单注释行(TAG 行)的子资源再
// ticket 化。AES-128 解密密钥(#EXT-X-KEY / #EXT-X-SESSION-KEY)与字幕
// 子清单(#EXT-X-MEDIA)在 HLS 里恰是注释行,servePlaylist 对 "#" 开头
// 行原样跳过 → 转码命中加密流或外挂字幕时,客户端拿到含上游 ApiKey 的
// 内网 URL(token 泄漏且不可达)。本文件钉:凡带 URI=" 属性的 TAG 行
// (词表不限——RFC 8216 给 EXT-X-MAP §4.3.2.5(fMP4 初始化段)/
// EXT-X-I-FRAME-STREAM-INF §4.3.4.3 / EXT-X-SESSION-DATA §4.3.4.4 等
// 一批 TAG 定义了 URI 属性)走与非注释行同一条边界(同实例 host 校验
// + 子票铸造),行内其余部分逐字保留;无 URI 属性行原样保留;改写后
// 仍残留上游凭据词形的清单整份 typed 拒绝(naslo-zeay:词表外词形不得
// 当安全透传,纪律 5);相对/绝对 URL 两种词形;改写后清单与上游请求
// 均无 ApiKey 残留。
//
// 词形来源(修前观察,纪律:解析不凭记忆——2026-10-08 12.1.0 真容器
// 转码竖切,逐字清单存证 /tmp/6xx19-real-master.m3u8 与
// /tmp/6xx19-real-sub.m3u8,取证脚本 /tmp/6xx19-probe.sh):
//
//   - master 清单字幕面(真容器逐字,ApiKey 值此处以 SECRET 代):
//
//     #EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="English - SUBRIP - External",DEFAULT=YES,FORCED=NO,AUTOSELECT=YES,URI="<itemId>/Subtitles/0/subtitles.m3u8?SegmentLength=30&ApiKey=SECRET",LANGUAGE="eng"
//
//     实测细节:URI 属性住在属性列表中部(其后还有 LANGUAGE),值是相
//     对路径 + 查询串,凭据参数名是 ApiKey=。
//   - 字幕子清单的分片面是真容器逐字:stream.vtt?CopyTimestamps=true&
//     AddVttTimeMap=true&…&ApiKey=…(非注释行,既有改写路径)。
//   - EXT-X-KEY / #EXT-X-SESSION-KEY:12.1.0 转码不产生加密清单
//     (/System/Configuration 无任何加密开关,实证 = 取证日志的配置检
//     索 []),样本按 RFC 8216 属性行文法自签;解析只做"引号外找
//     URI=" 的属性行文法级提取,与 URI 值的词形无关。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// hlsUpstreamBody 是取证样本的上游响应体 + Content-Type(密钥/分片不是
// mpegurl;ServeResource 的 playlist 判定同时看 ticket 后缀与该头)。
type hlsUpstreamBody struct {
	ct   string
	body string
}

func hlsM3U8(body string) hlsUpstreamBody {
	return hlsUpstreamBody{ct: "application/vnd.apple.mpegurl", body: body}
}

// hlsTagLines 取 body 里所有以 prefix 开头的行(改写断言的定位面)。
func hlsTagLines(t *testing.T, body, prefix string) []string {
	t.Helper()
	var out []string
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, prefix) {
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		t.Fatalf("playlist has no %s line:\n%s", prefix, body)
	}
	return out
}

// hlsTagURI 取一行 TAG 的 URI="…" 属性值(改写后应为产品资源 URL)。
func hlsTagURI(t *testing.T, line string) string {
	t.Helper()
	const attr = `URI="`
	i := strings.Index(line, attr)
	if i < 0 {
		t.Fatalf("tag line carries no URI attribute: %q", line)
	}
	rest := line[i+len(attr):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		t.Fatalf("tag line URI attribute unterminated: %q", line)
	}
	return rest[:j]
}

// serveChildTicket 用绑定 session 取一张子票并返回响应体(同 host 校验
// 与每次会话重验都在 ServeResource 内)。
func serveChildTicket(t *testing.T, f *gatewayFixture, productURL string) string {
	t.Helper()
	id := strings.TrimPrefix(productURL, "/api/media/resources/")
	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
	rec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); err != nil {
		t.Fatalf("child ticket %q: %v", productURL, err)
	}
	return rec.Body.String()
}

// TAG 行再 ticket 化主腿:master(两条真词形 EXT-X-MEDIA + EXT-X-SESSION-
// KEY + 无 URI 属性的 STREAM-INF 行)→ 字幕子清单(真词形 vtt 分片)→
// 分片;变体清单按真容器词形(#EXTINF 带 nodesc 描述)并注入 EXT-X-KEY
// (RFC 8216 文法,见头注)、词表外带 URI 的标准 TAG EXT-X-MAP(RFC
// 8216 §4.3.2.5,URI 内嵌 ApiKey——票面指认的泄漏向量本体)与 EXT-X-
// PART、无 URI 属性的 EXT-X-PROGRAM-DATE-TIME;每级子票同 session
// 可达,上游请求与改写清单均无凭据残留。
func TestGatewayPlaylistRewritesTagLineResources(t *testing.T) {
	const (
		iv = "IV=0x9c7db8778570d05c3177c349fd9236aa"
		// 真容器词形:URI 属性在中部(实测 EXT-X-MEDIA 行形如
		// TYPE=…,GROUP-ID="subs",NAME=…,DEFAULT=YES,FORCED=NO,
		// AUTOSELECT=YES,URI="…",LANGUAGE="eng";两条 MEDIA 行只差
		// NAME,判据用公共前缀 + URI 交接 + LANGUAGE 尾巴)。
		mediaPfx = `#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",`
		mediaSfx = `LANGUAGE="eng"`
		// 两条真词形 MEDIA 行(逐字,仅 ApiKey 值以 SECRET 代)。
		mediaLineRel1 = `#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="English - SUBRIP - External",DEFAULT=YES,FORCED=NO,AUTOSELECT=YES,URI="x1234/Subtitles/0/subtitles.m3u8?SegmentLength=30&ApiKey=SECRET",LANGUAGE="eng"`
		mediaLineRel2 = `#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="English - Default - MOV_TEXT",DEFAULT=NO,FORCED=NO,AUTOSELECT=YES,URI="x1234/Subtitles/4/subtitles.m3u8?SegmentLength=30&ApiKey=SECRET",LANGUAGE="eng"`
		// 词表外带 URI 属性的标准 TAG(EXT-X-MAP 按 RFC 8216 §4.3.2.5 文
		// 法,ApiKey= 是上游实测词形)与 EXT-X-PART;DATE-TIME 是无 URI
		// 属性的词表外 TAG(原样透传腿)。
		mapLine  = `#EXT-X-MAP:URI="hls1/init.mp4?ApiKey=SECRET"`
		partLine = `#EXT-X-PART:URI="hls1/main/1.part.ts?PlaySessionId=ps-1",DURATION=4.000`
		dateLine = `#EXT-X-PROGRAM-DATE-TIME:2026-10-09T00:00:00.000+00:00`
	)
	streamInf := `#EXT-X-STREAM-INF:BANDWIDTH=323944,AVERAGE-BANDWIDTH=323944,VIDEO-RANGE=SDR,CODECS="avc1.64000C,mp4a.40.2",RESOLUTION=320x240,FRAME-RATE=10,SUBTITLES="subs"`
	bodies := map[string]hlsUpstreamBody{
		"/videos/x/master.m3u8": hlsM3U8(strings.Join([]string{
			"#EXTM3U",
			mediaLineRel1,
			mediaLineRel2,
			`#EXT-X-SESSION-KEY:METHOD=AES-128,URI="session.key?PlaySessionId=ps-1&ApiKey=SECRET",` + iv,
			streamInf,
			"main.m3u8?PlaySessionId=ps-1&ApiKey=SECRET",
			"",
		}, "\n")),
		"/videos/x/main.m3u8": hlsM3U8(strings.Join([]string{
			"#EXTM3U",
			"#EXT-X-PLAYLIST-TYPE:VOD",
			"#EXT-X-VERSION:3",
			"#EXT-X-TARGETDURATION:6",
			"#EXT-X-MEDIA-SEQUENCE:0",
			`#EXT-X-KEY:METHOD=AES-128,URI="hls1/key/1?PlaySessionId=ps-1&ApiKey=SECRET",` + iv,
			mapLine,
			partLine,
			dateLine,
			"#EXTINF:6.000000, nodesc",
			"hls1/main/0.ts?PlaySessionId=ps-1&ApiKey=SECRET",
			"#EXT-X-ENDLIST",
			"",
		}, "\n")),
		"/videos/x/x1234/Subtitles/0/subtitles.m3u8": hlsM3U8(strings.Join([]string{
			"#EXTM3U",
			"#EXT-X-TARGETDURATION:30",
			"#EXT-X-VERSION:3",
			"#EXT-X-MEDIA-SEQUENCE:0",
			"#EXT-X-PLAYLIST-TYPE:VOD",
			"#EXTINF:30,",
			"stream.vtt?CopyTimestamps=true&AddVttTimeMap=true&StartPositionTicks=0&EndPositionTicks=300000000&ApiKey=SECRET",
			"#EXT-X-ENDLIST",
			"",
		}, "\n")),
		"/videos/x/x1234/Subtitles/0/stream.vtt": {ct: "text/vtt", body: "WEBVTT\n\n00:00:00.000 --> 00:00:30.000\ncue\n"},
		"/videos/x/hls1/key/1":                   {ct: "application/octet-stream", body: "key-bytes"},
		"/videos/x/hls1/main/0.ts":               {ct: "video/mp2t", body: "segment-bytes"},
		"/videos/x/hls1/init.mp4":                {ct: "video/mp4", body: "init-bytes"},
		"/videos/x/hls1/main/1.part.ts":          {ct: "video/mp2t", body: "part-bytes"},
		"/videos/x/session.key":                  {ct: "application/octet-stream", body: "session-key-bytes"},
	}
	seen := map[string]int{}
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen[r.URL.Path]++
		// 泄漏词逐字断言:上游在查询串里看不到凭据(凭据只在 Authorization)。
		for _, k := range []string{"ApiKey", "api_key"} {
			if v := r.URL.Query().Get(k); v != "" {
				t.Errorf("upstream saw leaked %s on %s: %q", k, r.URL.Path, v)
			}
		}
		b, ok := bodies[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", b.ct)
		_, _ = io.WriteString(w, b.body)
	}))

	// 绝对 URL 词形腿:同实例绝对 URL 的 EXT-X-MEDIA(属性词形同真容器;
	// host 是登记实例 → 放行并再 ticket 化)。
	bodies["/videos/abs/master.m3u8"] = hlsM3U8(strings.Join([]string{
		"#EXTM3U",
		mediaPfx + `NAME="English - SUBRIP - External",DEFAULT=YES,FORCED=NO,AUTOSELECT=YES,URI="` +
			f.upstream.URL + `/videos/x/x1234/Subtitles/0/subtitles.m3u8?SegmentLength=30&ApiKey=SECRET",` + mediaSfx,
		"#EXT-X-STREAM-INF:BANDWIDTH=323944",
		"main.m3u8?PlaySessionId=ps-1&ApiKey=SECRET",
		"",
	}, "\n"))

	serve := func(t *testing.T, root string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+root, nil)
		rec := httptest.NewRecorder()
		if err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); err != nil {
			t.Fatalf("serve %s: %v", root, err)
		}
		return rec.Body.String()
	}

	root := f.issue(t, PlaybackDecision{Method: "Transcode", UpstreamPath: "/videos/x/master.m3u8",
		UpstreamQuery: url.Values{"ApiKey": []string{"SECRET"}}, PlaySessionID: "ps-1", Container: "ts"})
	master := serve(t, root)

	// 红点:改写后的清单不得残留上游凭据(逐字泄漏词)。
	if strings.Contains(master, "SECRET") {
		t.Fatalf("rewritten master playlist still carries the upstream credential:\n%s", master)
	}
	// EXT-X-MEDIA(两条):其余属性逐字保留(含 URI 之后的 LANGUAGE),
	// URI 变产品票。
	mediaLines := hlsTagLines(t, master, "#EXT-X-MEDIA")
	if len(mediaLines) != 2 {
		t.Fatalf("master EXT-X-MEDIA lines = %d, want 2:\n%s", len(mediaLines), master)
	}
	for _, ml := range mediaLines {
		// 属性行逐字保留的判据:公共前缀、URI 交接(AUTOSELECT=YES,直
		// 接接产品票)与 LANGUAGE 尾巴原样,只有 URI 值被换掉。
		if !strings.HasPrefix(ml, mediaPfx) || !strings.HasSuffix(ml, ","+mediaSfx) ||
			!strings.Contains(ml, `AUTOSELECT=YES,URI="/api/media/resources/`) {
			t.Fatalf("EXT-X-MEDIA line lost verbatim attributes: %q", ml)
		}
		if u := hlsTagURI(t, ml); !strings.HasPrefix(u, "/api/media/resources/") {
			t.Fatalf("EXT-X-MEDIA URI not ticketed: %q", u)
		}
	}
	subURL := hlsTagURI(t, mediaLines[0])
	// #EXT-X-SESSION-KEY 同款(同一边界)。
	skURL := hlsTagURI(t, hlsTagLines(t, master, "#EXT-X-SESSION-KEY")[0])
	if !strings.HasPrefix(skURL, "/api/media/resources/") {
		t.Fatalf("EXT-X-SESSION-KEY URI not ticketed: %q", skURL)
	}
	// 无 URI 属性的 TAG 行逐字保留。
	if got := hlsTagLines(t, master, "#EXT-X-STREAM-INF")[0]; got != streamInf {
		t.Fatalf("URI-less tag line must be preserved verbatim:\n got %q\nwant %q", got, streamInf)
	}
	// 非注释行照常 ticket 化(既有行为回归)。
	if lines := nonCommentLines(master); len(lines) != 1 || !strings.HasPrefix(lines[0], "/api/media/resources/") {
		t.Fatalf("non-comment child line not ticketed: %q", lines)
	}

	// 子票可达:字幕子清单(同 session、同边界),其内无凭据残留。
	subBody := serveChildTicket(t, f, subURL)
	if strings.Contains(subBody, "SECRET") {
		t.Fatalf("rewritten subtitle playlist still carries the upstream credential:\n%s", subBody)
	}
	if vtt := serveChildTicket(t, f, nonCommentLines(subBody)[0]); !strings.Contains(vtt, "WEBVTT") {
		t.Fatalf("subtitle segment = %q", vtt)
	}
	// 会话密钥子票:字节原样到达客户端。
	if got := serveChildTicket(t, f, skURL); got != "session-key-bytes" {
		t.Fatalf("session key bytes = %q", got)
	}

	// 变体清单(master 非注释行):#EXT-X-KEY 的 URI 再 ticket 化,IV 与
	// METHOD 等其余属性逐字保留;词表外带 URI 的标准 TAG(EXT-X-MAP)与
	// EXT-X-PART 同路再 ticket 化,其余属性逐字保留;无 URI 属性的
	// EXT-X-PROGRAM-DATE-TIME 原样透传。
	variant := serveChildTicket(t, f, nonCommentLines(master)[0])
	if strings.Contains(variant, "SECRET") {
		t.Fatalf("rewritten variant playlist still carries the upstream credential:\n%s", variant)
	}
	keyLine := hlsTagLines(t, variant, "#EXT-X-KEY")[0]
	if !strings.HasPrefix(keyLine, `#EXT-X-KEY:METHOD=AES-128,URI="`) || !strings.Contains(keyLine, iv) {
		t.Fatalf("EXT-X-KEY line lost verbatim attributes: %q", keyLine)
	}
	keyURL := hlsTagURI(t, keyLine)
	if !strings.HasPrefix(keyURL, "/api/media/resources/") {
		t.Fatalf("EXT-X-KEY URI not ticketed: %q", keyURL)
	}
	// EXT-X-MAP:词表外带 URI TAG 的泄漏向量本体——URI 必须走同一边界。
	mapGot := hlsTagLines(t, variant, "#EXT-X-MAP")[0]
	if !strings.HasPrefix(mapGot, `#EXT-X-MAP:URI="`) {
		t.Fatalf("EXT-X-MAP line lost verbatim attributes: %q", mapGot)
	}
	mapURL := hlsTagURI(t, mapGot)
	if !strings.HasPrefix(mapURL, "/api/media/resources/") {
		t.Fatalf("EXT-X-MAP URI not ticketed: %q", mapURL)
	}
	if got := serveChildTicket(t, f, mapURL); got != "init-bytes" {
		t.Fatalf("init segment bytes = %q", got)
	}
	// EXT-X-PART 同款(LL-HLS 词形的带 URI TAG):URI 票化,DURATION 逐字保留。
	partGot := hlsTagLines(t, variant, "#EXT-X-PART")[0]
	if !strings.HasPrefix(partGot, `#EXT-X-PART:URI="`) || !strings.HasSuffix(partGot, ",DURATION=4.000") {
		t.Fatalf("EXT-X-PART line lost verbatim attributes: %q", partGot)
	}
	partURL := hlsTagURI(t, partGot)
	if !strings.HasPrefix(partURL, "/api/media/resources/") {
		t.Fatalf("EXT-X-PART URI not ticketed: %q", partURL)
	}
	if got := serveChildTicket(t, f, partURL); got != "part-bytes" {
		t.Fatalf("part segment bytes = %q", got)
	}
	// 无 URI 属性的 TAG 行逐字透传。
	if got := hlsTagLines(t, variant, "#EXT-X-PROGRAM-DATE-TIME")[0]; got != dateLine {
		t.Fatalf("URI-less tag line must be preserved verbatim:\n got %q\nwant %q", got, dateLine)
	}
	// 密钥与分片子票可达(上游路径命中 + 字节原样)。
	if got := serveChildTicket(t, f, keyURL); got != "key-bytes" {
		t.Fatalf("decryption key bytes = %q", got)
	}
	if got := serveChildTicket(t, f, nonCommentLines(variant)[0]); got != "segment-bytes" {
		t.Fatalf("segment bytes = %q", got)
	}

	// 绝对 URL 词形:同实例绝对 URI 的 EXT-X-MEDIA 照样改写且子票可达。
	absRoot := f.issue(t, PlaybackDecision{Method: "Transcode", UpstreamPath: "/videos/abs/master.m3u8",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-2", Container: "ts"})
	absMaster := serve(t, absRoot)
	if strings.Contains(absMaster, "SECRET") {
		t.Fatalf("absolute-form EXT-X-MEDIA still carries the upstream credential:\n%s", absMaster)
	}
	if sub := serveChildTicket(t, f, hlsTagURI(t, hlsTagLines(t, absMaster, "#EXT-X-MEDIA")[0])); !strings.Contains(sub, "#EXTM3U") {
		t.Fatalf("absolute-form subtitle playlist unreachable: %q", sub)
	}

	// 上游命中计数:改写不只发生在文本面,子票真的解析回同一上游路径。
	for path, want := range map[string]int{
		"/videos/x/x1234/Subtitles/0/subtitles.m3u8": 2, // 相对词形 + 绝对词形各一次
		"/videos/x/x1234/Subtitles/0/stream.vtt":     1,
		"/videos/x/hls1/key/1":                       1,
		"/videos/x/hls1/main/0.ts":                   1,
		"/videos/x/hls1/init.mp4":                    1,
		"/videos/x/hls1/main/1.part.ts":              1,
		"/videos/x/session.key":                      1,
	} {
		if seen[path] != want {
			t.Fatalf("upstream hits on %s = %d, want %d", path, seen[path], want)
		}
	}
}

// 异主机 URI 在 TAG 行里同样 typed 拒绝(边界与非注释行的异主机引用一致,
// 不因住在注释行而放宽)。
func TestGatewayPlaylistTagLineForeignHostRefused(t *testing.T) {
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "#EXTM3U\n"+mediaTagForeignLine+"\n")
	}))
	root := f.issue(t, PlaybackDecision{Method: "Transcode", UpstreamPath: "/videos/evil/master.m3u8",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-3", Container: "ts"})
	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+root, nil)
	rec := httptest.NewRecorder()
	err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1")
	if !isCode(err, errs.CodeDependencyBlocked) || errDetails(err)["mediaError"] != stateBackendContractMismatch {
		t.Fatalf("foreign host in tag line not refused typed: %v (%v)", err, errDetails(err))
	}
}

// mediaTagForeignLine 是异主机的真词形 EXT-X-MEDIA(拒绝面不用 SECRET,
// 与主腿的泄漏词断言互不依赖)。
const mediaTagForeignLine = `#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="English",DEFAULT=YES,FORCED=NO,AUTOSELECT=YES,URI="http://evil.example/sub.m3u8?SegmentLength=30",LANGUAGE="eng"`

// 词表外凭据残留 = 整份 typed 拒绝(naslo-zeay,纪律 5 fail-closed):凭
// 据词形不住在 URI=" 属性里(此处钉 EXT-X-SESSION-DATA 的 VALUE 属性,
// RFC 8216 §4.3.4.4)就没有改写缝可走——未观察的凭据形状不得当安全透
// 传,静默剥除会改写未建模 TAG 的语义,typed 拒绝才诚实;产品资源 URL
// 不含查询串,正常改写不会命中该终检。
func TestGatewayPlaylistResidualCredentialRefused(t *testing.T) {
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = io.WriteString(w, "#EXTM3U\n"+
			`#EXT-X-SESSION-DATA:DATA-ID="com.example.x",VALUE="https://x/y?ApiKey=SECRET"`+"\n"+
			"segment.ts?ApiKey=SECRET\n")
	}))
	root := f.issue(t, PlaybackDecision{Method: "Transcode", UpstreamPath: "/videos/x/master.m3u8",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-4", Container: "ts"})
	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+root, nil)
	rec := httptest.NewRecorder()
	err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1")
	if !isCode(err, errs.CodeDependencyBlocked) || errDetails(err)["mediaError"] != stateBackendContractMismatch {
		t.Fatalf("residual credential not refused typed: %v (%v)", err, errDetails(err))
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("refused playlist body reached the client: %q", rec.Body.String())
	}
}
