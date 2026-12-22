package jellyfin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// 预算上限(naslo-ac4p):清扫过期票后活跃票达 maxActiveTickets 时,新
// 铸一律 typed SERVER_BUSY 拒绝——根票(播放/下载/图片)与 playlist 逐
// 行子票同计数(子票住同一 map,清单每次服务都逐行重铸,不计数则持根
// 票重放清单即可无界放大)。既有票照常服务;拒绝的恢复条件是空闲 TTL
// 过期释放预算,非永久。填充走 map 直写(同包特权):每票一次 256-bit
// 随机铸造对预算边界只是噪声。
func TestGatewayTicketBudgetBoundsTotalStore(t *testing.T) {
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Videos/live/stream":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "full")
		case "/videos/x/master.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = io.WriteString(w, "#EXTM3U\nhls1/main/0.ts\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	// 预先铸造的合法票:预算打满后必须照常服务(拒绝只作用于新铸;
	// renew 不新增条目)。
	liveID := f.issue(t, PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/live/stream",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-live"})
	sc := sessionContext{binding: SessionBinding{
		SessionID: "sess-1", PrincipalUID: "p-1", AppInstanceUID: "app-1", BackendSessionRef: "ref-1",
	}}
	imageURL, err := f.g.IssueImageTicket(sc, ImageTicketRequest{ItemID: "item-1", Type: "Primary", Tag: "tag-1"})
	if err != nil {
		t.Fatalf("pre-issue image ticket: %v", err)
	}
	playlistID := f.issue(t, PlaybackDecision{Method: "Transcode", UpstreamPath: "/videos/x/master.m3u8",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-pl", Container: "ts"})

	// 打到预算前一张(cap-1):下一张根票必须仍可铸造(边界含=不含>)。
	base := f.g.now()
	f.g.mu.Lock()
	deadline := base.Add(ticketTTL)
	for i := 0; len(f.g.tickets) < maxActiveTickets-1; i++ {
		f.g.tickets[fmt.Sprintf("fill-%d", i)] = resourceTicket{ExpiresAt: deadline}
	}
	f.g.mu.Unlock()
	if _, err := f.g.IssueTicket(PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/edge/stream",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-edge"}, "sess-1", "p-1", "app-1", "ref-1"); err != nil {
		t.Fatalf("mint at budget-1 rejected: %v", err)
	}

	// 打满后:根票三路新铸 typed SERVER_BUSY,不静默、不淘汰。
	if _, err := f.g.IssueTicket(PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/new/stream",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-new"}, "sess-1", "p-1", "app-1", "ref-1"); !isCode(err, errs.CodeServerBusy) {
		t.Fatalf("playback ticket over budget = %v, want SERVER_BUSY", err)
	}
	if _, err := f.g.IssueDownloadTicket("sess-1", "p-1", "app-1", "ref-1", "item-2"); !isCode(err, errs.CodeServerBusy) {
		t.Fatalf("download ticket over budget = %v, want SERVER_BUSY", err)
	}
	if _, err := f.g.IssueImageTicket(sc, ImageTicketRequest{ItemID: "item-2", Type: "Primary", Tag: "tag-2"}); !isCode(err, errs.CodeServerBusy) {
		t.Fatalf("image ticket over budget = %v, want SERVER_BUSY", err)
	}

	// 图片去重路径:同 key 的有效票直接复用,不新铸、不问预算。
	sameURL, err := f.g.IssueImageTicket(sc, ImageTicketRequest{ItemID: "item-1", Type: "Primary", Tag: "tag-1"})
	if err != nil || sameURL != imageURL {
		t.Fatalf("image dedupe over budget = %q %v, want existing %q", sameURL, err, imageURL)
	}

	// playlist 逐行子票同计数:改写在 WriteHeader 之前完成,预算耗尽 =
	// 整份 typed 拒绝,零字节出发。
	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+playlistID, nil)
	rec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); !isCode(err, errs.CodeServerBusy) {
		t.Fatalf("playlist child mint over budget = %v, want SERVER_BUSY", err)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("budget rejection leaked %d body bytes", rec.Body.Len())
	}

	// 既有票照常服务。
	reqLive := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+liveID, nil)
	recLive := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), recLive, reqLive, "sess-1", "p-1"); err != nil {
		t.Fatalf("existing ticket refused at budget: %v", err)
	}
	if recLive.Body.String() != "full" {
		t.Fatalf("existing ticket body = %q", recLive.Body.String())
	}

	// 总量有界:所有拒绝路径一条未铸。
	f.g.mu.Lock()
	n := len(f.g.tickets)
	f.g.mu.Unlock()
	if n != maxActiveTickets {
		t.Fatalf("store holds %d tickets, want exactly the %d budget", n, maxActiveTickets)
	}

	// 恢复条件可证明:空闲票按 TTL 过期,下一次铸造先清扫释放预算。
	f.g.now = func() time.Time { return base.Add(2 * ticketTTL) }
	if _, err := f.g.IssueTicket(PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/after/stream",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-after"}, "sess-1", "p-1", "app-1", "ref-1"); err != nil {
		t.Fatalf("mint after TTL purge rejected: %v", err)
	}
	f.g.mu.Lock()
	n = len(f.g.tickets)
	f.g.mu.Unlock()
	if n != 1 {
		t.Fatalf("store holds %d tickets after purge, want 1", n)
	}
}

// 清扫摊销(naslo-0r9p):大清单服务(servePlaylist 逐行 put)+ 接近预算
// 的存量票,单次服务的持锁全表清扫次数受插入阈值摊销——每
// purgeInsertBudget 次插入至多一次清扫,时间维度固定(注入时钟不动,
// 时间触发不参与),purgeCount 有界。旧实现(每次铸造必清扫)在此场景
// 做行数×票总量 次持锁迭代,本断言把它钉红。存量票全部未过期:证明摊
// 销不依赖「清扫能删掉东西」,满存储下的服务路径同样有界。
func TestGatewayPlaylistPurgeAmortizedAcrossServe(t *testing.T) {
	const lines = purgeInsertBudget + 256 // 跨过一次插入阈值,再留余量。
	now := time.Date(2026, time.October, 22, 8, 0, 0, 0, time.UTC)
	body := &strings.Builder{}
	body.WriteString("#EXTM3U\n")
	for i := 0; i < lines; i++ {
		fmt.Fprintf(body, "hls1/main/%d.ts\n", i)
	}
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/videos/x/master.m3u8" {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = io.WriteString(w, body.String())
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "seg")
	}))
	f.g.now = func() time.Time { return now }

	// 预填充接近预算的存量票(全部未过期),留出父票+全部子票的预算
	// 余量,整次服务不打到 SERVER_BUSY。
	f.g.mu.Lock()
	deadline := now.Add(ticketTTL)
	for i := 0; len(f.g.tickets) < maxActiveTickets-(lines+2); i++ {
		f.g.tickets[fmt.Sprintf("fill-%d", i)] = resourceTicket{ExpiresAt: deadline}
	}
	// 归零摊销状态:时间触发不参与(时钟固定),只观测插入触发。
	f.g.lastPurgeAt = now
	f.g.insertsSincePurge = 0
	f.g.purgeCount = 0
	f.g.mu.Unlock()

	parent := f.issue(t, PlaybackDecision{Method: "Transcode", UpstreamPath: "/videos/x/master.m3u8",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-pl", Container: "m3u8"})
	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+parent, nil)
	rec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); err != nil {
		t.Fatalf("playlist over a near-full store: %v", err)
	}
	if got := len(nonCommentLines(rec.Body.String())); got != lines {
		t.Fatalf("rewritten lines = %d, want %d", got, lines)
	}

	// 单次服务的清扫有界:父票+lines 子票 = lines+1 次铸造,清扫次数
	// ≤ 铸造数/purgeInsertBudget + 1(旧实现 = lines+1 次,必红)。
	f.g.mu.Lock()
	sweeps := f.g.purgeCount
	f.g.mu.Unlock()
	if sweeps == 0 || sweeps > (lines+1)/purgeInsertBudget+1 {
		t.Fatalf("single playlist serve swept %d times over a near-full store; amortization missing", sweeps)
	}

	// 时间触发仍在场:时钟推进一个 purgeInterval 后的首次铸造必清扫
	// (「预算随空闲票过期释放」的恢复腿,推导见 gateway.go 常量块)。
	now = now.Add(purgeInterval)
	f.g.mu.Lock()
	before := f.g.purgeCount
	f.g.mu.Unlock()
	if _, err := f.g.IssueTicket(PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/late/stream",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-late"}, "sess-1", "p-1", "app-1", "ref-1"); err != nil {
		t.Fatalf("mint after purgeInterval: %v", err)
	}
	f.g.mu.Lock()
	after := f.g.purgeCount
	f.g.mu.Unlock()
	if after != before+1 {
		t.Fatalf("purge after purgeInterval = %d, want exactly one more (before=%d)", after, before)
	}
}
