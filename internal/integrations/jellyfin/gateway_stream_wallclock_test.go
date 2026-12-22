package jellyfin

// gateway_stream_wallclock_test.go — naslo-lflo 钉测:流式面出站客户端
// 不得携带 JSON 控制面的墙钟 Timeout。Go http.Client.Timeout 覆盖读取
// 响应体全过程——Direct Play/下载的整文件长流会在墙钟处被拦腰截断
// (修前仓外实证:5s 墙钟客户端 + 16s 慢 body → copied 131072 字节后
// context deadline exceeded;生产缺省 30s 墙钟同理)。本测试以注入短墙钟
// 客户端(2s)+ 4s 慢 body 的确定性等价物复现:修前拷贝在墙钟处断
// (recorder 只收到部分 body),修后完整。ctx 取消/撤销断流语义不变
// (gateway_stream_cancel_test.go 已钉,不在本测试重复)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGatewayStreamOutlivesClientWallClock(t *testing.T) {
	// 慢 body 的确定性形态:20 × 32KiB,每 200ms 一块,共 4s——远超注入
	// 的 2s 墙钟;块间 Flush 保证字节按拍到达客户端(无整段缓冲歧义)。
	const chunks = 20
	const chunkBytes = 32 << 10
	const chunkDelay = 200 * time.Millisecond
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusOK)
		buf := make([]byte, chunkBytes)
		flusher, _ := w.(http.Flusher)
		for i := 0; i < chunks; i++ {
			_, _ = w.Write(buf)
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(chunkDelay)
		}
	}))
	defer up.Close()

	// 注入短墙钟客户端:newHTTPClient() 缺省 30s 的缩小等价物。网关的
	// g.base 原样把装配/实例行解析出的客户端交给流式面——修前该墙钟
	// 覆盖 ServeResource 的整个 body 读取。
	wallClock := &http.Client{Timeout: 2 * time.Second}
	identity := clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "gw-dev", Version: "0.1.0"}
	g := NewGateway(identity,
		func(_ context.Context, _, _, _ string) (string, error) { return "user-token", nil },
		func(_ context.Context, _ string) (string, *http.Client, error) {
			return up.URL, wallClock, nil
		})
	id, err := g.IssueTicket(PlaybackDecision{
		Method: "DirectPlay", UpstreamPath: "/Videos/x/stream", PlaySessionID: "ps-1",
	}, "sess-1", "p-1", "app-1", "ref-1")
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+id, nil)
	if err := g.ServeResource(context.Background(), rec, req, "sess-1", "p-1"); err != nil {
		t.Fatalf("serve resource: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("stream status = %d, want 200", rec.Code)
	}
	if want := chunks * chunkBytes; rec.Body.Len() != want {
		t.Fatalf("stream truncated at the client wall clock: copied %d bytes, want %d (naslo-lflo: serveStream io.Copy aborted on the client Timeout mid-body)", rec.Body.Len(), want)
	}
}
