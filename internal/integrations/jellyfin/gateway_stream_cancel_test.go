package jellyfin

// gateway_stream_cancel_test.go — naslo-hy2a 竖切钉:ServeResource 的在途
// 流在请求 context 取消时同步断开——上游请求 context 被取消(上游 handler
// 在自己的 r.Context().Done() 观测)、客户端响应结束(io.Copy 返回)、
// 已写出的头字节保留、未写出的尾字节不出发。本测钉「无绕过 context 的
// 裸拷贝」:上游请求与 body 拷贝全程由传入 ctx 驱动,装配侧注册表取消
// 派生 context 即传导到上游。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

func TestGatewayStreamCancelPropagatesUpstream(t *testing.T) {
	var mu sync.Mutex
	var upstreamCtxErr error
	headFlushed := make(chan struct{})
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "head")
		w.(http.Flusher).Flush()
		close(headFlushed)
		select {
		case <-r.Context().Done():
			mu.Lock()
			upstreamCtxErr = r.Context().Err()
			mu.Unlock()
			return
		case <-release:
			_, _ = io.WriteString(w, "tail")
		}
	}))
	defer up.Close()
	t.Cleanup(func() { close(release) }) // 兜底:测试自身取消路径已覆盖传导

	identity := clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "gw-cancel", Version: "0.1.0"}
	g := NewGateway(identity,
		func(ctx context.Context, sessionID, principalUID, instanceUID string) (string, error) {
			return "user-token", nil
		},
		func(ctx context.Context, instanceUID string) (string, *http.Client, error) {
			return up.URL, up.Client(), nil
		})
	id, err := g.IssueTicket(PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/x/stream"}, "sess-1", "p-1", "app-1", "ref-1")
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}

	// 派生 context 即注册表取消缝:ServeResource 在 goroutine 里阻塞于
	// io.Copy,取消它模拟撤销联动(生产由 api 层登记的派生 context 驱动)。
	// recorder 只被 ServeResource 的 goroutine 写,取消后读(final);中途
	// 进度以上游 flush 信号观测,不并发读 recorder(-race 纪律)。
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
	rec := httptest.NewRecorder()
	served := make(chan error, 1)
	go func() { served <- g.ServeResource(ctx, rec, req, "sess-1", "p-1") }()

	select {
	case <-headFlushed:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream never flushed the head bytes")
	}
	// 让拷贝侧把 head 拉进 recorder(只 sleep 推进,不并发读 recorder)。
	time.Sleep(100 * time.Millisecond)
	cancel()

	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("ServeResource returned typed error on cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ServeResource never returned after context cancellation")
	}
	// 上游 handler 在自己的连接断开处被唤醒:等它落账(调度异步)。
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		observed := upstreamCtxErr
		mu.Unlock()
		if observed != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("upstream request context was not cancelled; the copy bypasses the request context")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Contains(rec.Body.String(), "tail") {
		t.Fatal("cancelled stream emitted bytes past the cancellation point")
	}
}

// TestGatewayStreamCancelBeforeUpstreamDoesNotLeak 是反向腿:取消先于上游
// 响应时,client.Do 立刻失败,typed DEPENDENCY_BLOCKED 上抛(流从未开始,
// 不写响应头)。
func TestGatewayStreamCancelBeforeUpstreamDoesNotLeak(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // 上游永远不给响应
	}))
	defer up.Close()
	identity := clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "gw-cancel2", Version: "0.1.0"}
	g := NewGateway(identity,
		func(ctx context.Context, sessionID, principalUID, instanceUID string) (string, error) {
			return "user-token", nil
		},
		func(ctx context.Context, instanceUID string) (string, *http.Client, error) {
			return up.URL, up.Client(), nil
		})
	id, err := g.IssueTicket(PlaybackDecision{Method: "DirectPlay", UpstreamPath: "/Videos/x/stream"}, "sess-1", "p-1", "app-1", "ref-1")
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
	err = g.ServeResource(ctx, httptest.NewRecorder(), req, "sess-1", "p-1")
	if !isCode(err, errs.CodeDependencyBlocked) {
		t.Fatalf("pre-cancelled stream error = %v, want DEPENDENCY_BLOCKED", err)
	}
}
