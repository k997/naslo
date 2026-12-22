package jellyfin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 探针契约钉测(本地 httptest 说话者):200+"Healthy" 才是健康;实机观测
// 的启动期体词(Degraded / loading 提示)同为 200,必须被逐字判为未就绪,
// 不折算(lessons 原则 9 的持续守护)。
func TestCheckHealthContract(t *testing.T) {
	ctx := context.Background()

	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Healthy"))
	}))
	defer ok.Close()
	if err := CheckHealth(ctx, ok.Client(), ok.URL); err != nil {
		t.Fatalf("healthy instance refused: %v", err)
	}

	starting := []string{"Degraded", "Jellyfin Server is loading. Please try again shortly."}
	for _, body := range starting {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
		}))
		err := CheckHealth(ctx, srv.Client(), srv.URL)
		srv.Close()
		if err == nil {
			t.Fatalf("starting body %q was folded into healthy", body)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	if err := CheckHealth(ctx, srv.Client(), srv.URL); err == nil {
		t.Fatalf("HTTP 503 accepted as healthy")
	}

	if err := CheckHealth(ctx, nil, "http://127.0.0.1:1"); err == nil {
		t.Fatalf("unreachable instance accepted")
	}

	for _, bad := range []string{"", "ftp://x", "http://"} {
		if err := CheckHealth(ctx, nil, bad); err == nil {
			t.Fatalf("base url %q accepted", bad)
		}
	}
}
