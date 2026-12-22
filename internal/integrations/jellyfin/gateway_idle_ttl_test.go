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

func TestGatewayResourceTicketRenewsSlidingIdleWindow(t *testing.T) {
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, "range")
	}))
	now := time.Date(2026, time.October, 8, 12, 0, 0, 0, time.UTC)
	f.g.now = func() time.Time { return now }
	id := f.issue(t, PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/x/stream",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-1"})

	serve := func() error {
		req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
		req.Header.Set("Range", "bytes=100-199")
		return f.g.ServeResource(context.Background(), httptest.NewRecorder(), req, "sess-1", "p-1")
	}

	// 首次 Range 在 9 分钟空闲后仍有效,并从成功 session 复验时滑动
	// 出新的 10 分钟窗口。
	now = now.Add(9 * time.Minute)
	if err := serve(); err != nil {
		t.Fatalf("first range after 9 minutes: %v", err)
	}
	ticket, ok := f.g.lookup(id)
	if !ok || !ticket.ExpiresAt.Equal(now.Add(ticketTTL)) {
		t.Fatalf("ticket expiry after authorized range = %v, want %v (found=%t)", ticket.ExpiresAt, now.Add(ticketTTL), ok)
	}

	// 总播放时间已超过原始 10 分钟签发窗口,连续 Range 仍能通过。
	now = now.Add(2 * time.Minute)
	if err := serve(); err != nil {
		t.Fatalf("range after 11 minutes of playback: %v", err)
	}
}

func TestGatewayRevokedSessionCannotRenewResourceTicket(t *testing.T) {
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, "range")
	}))
	now := time.Date(2026, time.October, 8, 12, 0, 0, 0, time.UTC)
	f.g.now = func() time.Time { return now }
	active := true
	f.g.resolve = func(context.Context, string, string, string) (string, error) {
		if !active {
			return "", errs.E(errs.CodePermissionDenied, "fixture: session revoked")
		}
		return "user-token", nil
	}
	id := f.issue(t, PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/x/stream",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-1"})
	request := func() error {
		req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
		return f.g.ServeResource(context.Background(), httptest.NewRecorder(), req, "sess-1", "p-1")
	}

	if err := request(); err != nil {
		t.Fatalf("active session request: %v", err)
	}
	before, ok := f.g.lookup(id)
	if !ok {
		t.Fatal("ticket disappeared after active request")
	}

	active = false // 模拟会话撤销/用户禁用后的下一请求。
	now = now.Add(time.Minute)
	if err := request(); !isCode(err, errs.CodePermissionDenied) {
		t.Fatalf("revoked session request error = %v, want permission denied", err)
	}
	after, ok := f.g.lookup(id)
	if !ok || !after.ExpiresAt.Equal(before.ExpiresAt) {
		t.Fatalf("revoked session changed expiry: before=%v after=%v found=%t", before.ExpiresAt, after.ExpiresAt, ok)
	}
	if f.upReqs != 1 {
		t.Fatalf("upstream received %d requests after revoke; want only the first request", f.upReqs)
	}
}

func TestGatewayPlaylistChildGetsFreshIdleWindow(t *testing.T) {
	now := time.Date(2026, time.October, 8, 12, 0, 0, 0, time.UTC)
	f := newGatewayFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Videos/x/master.m3u8" {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = io.WriteString(w, "#EXTM3U\nsegment.ts\n")
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "segment")
	}))
	f.g.now = func() time.Time { return now }
	base := f.g.base
	f.g.base = func(ctx context.Context, instanceUID string) (string, *http.Client, error) {
		// 模拟父票续期后到子票铸造之间经过两分钟。
		baseURL, client, err := base(ctx, instanceUID)
		now = now.Add(2 * time.Minute)
		return baseURL, client, err
	}
	parentID := f.issue(t, PlaybackDecision{Method: "Transcode", UpstreamPath: "/Videos/x/master.m3u8",
		UpstreamQuery: url.Values{}, PlaySessionID: "ps-1", Container: "m3u8"})
	now = now.Add(9 * time.Minute)
	parentReq := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+parentID, nil)
	parentRec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), parentRec, parentReq, "sess-1", "p-1"); err != nil {
		t.Fatalf("parent playlist request: %v", err)
	}
	children := nonCommentLines(parentRec.Body.String())
	if len(children) != 1 {
		t.Fatalf("rewritten child lines = %q, want one child URL", children)
	}
	childID := strings.TrimPrefix(children[0], "/api/media/resources/")
	child, ok := f.g.lookup(childID)
	if !ok {
		t.Fatal("new child ticket is missing")
	}
	parent, ok := f.g.lookup(parentID)
	if !ok {
		t.Fatal("renewed parent ticket is missing")
	}
	if !child.ExpiresAt.Equal(now.Add(ticketTTL)) || !child.ExpiresAt.After(parent.ExpiresAt) {
		t.Fatalf("child expiry = %v, parent expiry = %v, now = %v; want child to own a fresh 10-minute window", child.ExpiresAt, parent.ExpiresAt, now)
	}

	// 此时 parent 已过期,child 仍在自身窗口内;且 child 请求仍通过
	// session 复验并可继续取回分片。
	now = parent.ExpiresAt.Add(time.Minute)
	childReq := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+childID, nil)
	childRec := httptest.NewRecorder()
	if err := f.g.ServeResource(context.Background(), childRec, childReq, "sess-1", "p-1"); err != nil {
		t.Fatalf("child request after parent expiry: %v", err)
	}
	if childRec.Body.String() != "segment" {
		t.Fatalf("child body = %q, want segment", childRec.Body.String())
	}
}
