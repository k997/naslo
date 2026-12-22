package immich

// assets_stream_cancel_test.go — naslo-hy2a 竖切钉:StreamAssetFile 的在途
// 流在请求 context 取消时同步断开——上游请求 context 被取消(上游 handler
// 在自己的 r.Context().Done() 观测)、拷贝中止函数返回、已写出的头字节
// 保留、尾字节不出发。本测钉「无绕过 context 的裸拷贝」:上游请求与
// body 拷贝全程由传入 ctx 驱动(§11.4 流面无墙钟预算、ctx 取消传播),
// 装配侧注册表取消派生 context 即传导到上游。recorder 只被流 goroutine
// 写,取消后终读(-race 纪律,进度以 flush 信号观测)。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStreamAssetFileCancelPropagatesUpstream(t *testing.T) {
	var mu sync.Mutex
	var upstreamCtxErr error
	headFlushed := make(chan struct{})
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer user-tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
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
	t.Cleanup(func() { close(release) })

	rec := httptest.NewRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- StreamAssetFile(ctx, up.Client(), up.URL, "user-tok",
			"/assets/a/original", http.Header{}, rec)
	}()

	select {
	case <-headFlushed:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream never flushed the head bytes")
	}
	// 让拷贝侧把 head 拉进 recorder,然后模拟撤销联动取消派生 context。
	time.Sleep(100 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		// 流已开始(头已写),取消的收尾是 io.Copy 的写侧失败,函数不报
		// typed 错(net/http 关断连接)——nil 或 io 错误都算断流;断言面
		// 在「返回了」与「尾字节没出发」。
		if err != nil && !strings.Contains(err.Error(), "immich") {
			t.Fatalf("unexpected error shape: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("StreamAssetFile never returned after context cancellation")
	}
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

// TestStreamAssetFileCancelBeforeUpstream 反向腿:取消先于上游响应,请求
// 以 context 错误失败、typed DEPENDENCY_BLOCKED 上抛(流从未开始)。
func TestStreamAssetFileCancelBeforeUpstream(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer up.Close()
	rec := httptest.NewRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := StreamAssetFile(ctx, up.Client(), up.URL, "user-tok",
		"/assets/a/original", http.Header{}, rec)
	if err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("pre-cancelled stream error = %v, want dependency-blocked unreachable", err)
	}
	if rec.Body.String() != "" {
		t.Fatalf("headers written for a stream that never started: %q", rec.Body.String())
	}
}
