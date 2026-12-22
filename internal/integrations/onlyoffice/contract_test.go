package onlyoffice

// contract_test.go — 版本命令探测的钉测(naslo-wsgw7)。fake DS 按
// 实测形状应答(正确密钥 {"error":0,"version":"10.0.0.169"}、错密钥
// {"error":6};HTTP 恒 200),并钉请求形状(POST /command、
// {"c":"version"} 体、Authorization: Bearer 头)。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// fakeDS 是按实测形状应答的假 Document Server(记录请求)。
type fakeDS struct {
	srv        *httptest.Server
	version    string
	errorCode  int
	statusCode int
	seenPath   string
	seenBody   string
	seenAuth   string
}

func newFakeDS(t *testing.T, version string, errorCode int) *fakeDS {
	t.Helper()
	f := &fakeDS{version: version, errorCode: errorCode, statusCode: http.StatusOK}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /command", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.seenPath, f.seenBody, f.seenAuth = r.URL.Path, string(b), r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(f.statusCode)
		if f.errorCode != 0 {
			_, _ = w.Write([]byte(`{"error":` + itoa(f.errorCode) + `}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"error": 0, "version": f.version})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func TestProbeInstancePinnedShapes(t *testing.T) {
	f := newFakeDS(t, "10.0.0.169", 0)
	version, err := ProbeInstance(context.Background(), f.srv.Client(), f.srv.URL, "probe-secret-at-least-16b")
	if err != nil {
		t.Fatalf("ProbeInstance: %v", err)
	}
	if version != "10.0.0.169" {
		t.Fatalf("version: %s", version)
	}
	// 请求形状钉(实机):POST /command + {"c":"version"} + Bearer JWT。
	if f.seenPath != "/command" {
		t.Fatalf("path: %s", f.seenPath)
	}
	if strings.TrimSpace(f.seenBody) != `{"c":"version"}` {
		t.Fatalf("body: %s", f.seenBody)
	}
	if !strings.HasPrefix(f.seenAuth, "Bearer ") {
		t.Fatalf("auth header: %q", f.seenAuth)
	}
	// 探测令牌必须能用同一密钥验回(payload-is-body 形态)。
	tok := strings.TrimPrefix(f.seenAuth, "Bearer ")
	raw, err := VerifyToken([]byte("probe-secret-at-least-16b"), tok)
	if err != nil {
		t.Fatalf("probe token: %v", err)
	}
	if !strings.Contains(string(raw), `"c":"version"`) {
		t.Fatalf("probe token payload: %s", raw)
	}
}

func TestProbeInstanceRefusals(t *testing.T) {
	t.Run("wrongSecret", func(t *testing.T) {
		f := newFakeDS(t, "10.0.0.169", 6)
		_, err := ProbeInstance(context.Background(), f.srv.Client(), f.srv.URL, "probe-secret-at-least-16b")
		if !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("wrong secret: %v", err)
		}
		// 密钥不一致必须点名字段(操作员动作是改密钥,不是查网络)。
		if !strings.Contains(err.Error(), "secret does not match") {
			t.Fatalf("refusal text: %v", err)
		}
	})
	t.Run("otherCommandError", func(t *testing.T) {
		f := newFakeDS(t, "10.0.0.169", 5)
		_, err := ProbeInstance(context.Background(), f.srv.Client(), f.srv.URL, "probe-secret-at-least-16b")
		if !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("command error: %v", err)
		}
	})
	t.Run("outOfContract", func(t *testing.T) {
		f := newFakeDS(t, "7.5.1.23", 0)
		_, err := ProbeInstance(context.Background(), f.srv.Client(), f.srv.URL, "probe-secret-at-least-16b")
		if !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("out-of-contract: %v", err)
		}
		if !strings.Contains(err.Error(), SupportedContract) {
			t.Fatalf("refusal names the contract: %v", err)
		}
	})
	t.Run("badVersionShape", func(t *testing.T) {
		f := newFakeDS(t, "not-a-version", 0)
		if _, err := ProbeInstance(context.Background(), f.srv.Client(), f.srv.URL, "probe-secret-at-least-16b"); !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("bad version: %v", err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		f := newFakeDS(t, "10.0.0.169", 0)
		url := f.srv.URL
		f.srv.Close() // 已停服 = 不可达
		if _, err := ProbeInstance(context.Background(), f.srv.Client(), url, "probe-secret-at-least-16b"); !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("unreachable: %v", err)
		}
	})
	t.Run("badBaseURL", func(t *testing.T) {
		f := newFakeDS(t, "10.0.0.169", 0)
		for _, bad := range []string{"", "ftp://x", "ds.example"} {
			if _, err := ProbeInstance(context.Background(), f.srv.Client(), bad, "probe-secret-at-least-16b"); !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("bad base %q: %v", bad, err)
			}
		}
	})
}

func TestContractCovers(t *testing.T) {
	cases := map[string]bool{
		"10.0.0.169": true,
		"8.1.0":      true,
		"8":          true,
		"7.5.1.23":   false,
		"6.4":        false,
		"junk":       false,
		"":           false,
	}
	for version, want := range cases {
		if got := contractCovers(version); got != want {
			t.Fatalf("contractCovers(%q) = %v, want %v", version, got, want)
		}
	}
}

func TestDocumentTypeForExt(t *testing.T) {
	cases := map[string]string{
		"docx": "word", "doc": "word", "odt": "word", "rtf": "word",
		"xlsx": "cell", "xls": "cell", "xlsm": "cell", "ods": "cell",
		"pptx": "slide", "ppt": "slide", "odp": "slide",
	}
	for ext, want := range cases {
		got, ok := DocumentTypeForExt(ext)
		if !ok || got != want {
			t.Fatalf("DocumentTypeForExt(%q) = %q,%v; want %q", ext, got, ok, want)
		}
	}
	for _, ext := range []string{"txt", "md", "csv", "pdf", "", "png"} {
		if _, ok := DocumentTypeForExt(ext); ok {
			t.Fatalf("DocumentTypeForExt(%q) unexpectedly editable", ext)
		}
	}
}

// TestOutboundClientRefusesRedirects 钉 NewOutboundClient 的重定向拒绝
// (naslo-keg72):注释承诺「不跟随重定向」,CheckRedirect 必须兑现——302
// 应答原样返回,重定向目标零触达。改道目标不受任何登记约束,取数/判定
// 不得来自它。
func TestOutboundClientRefusesRedirects(t *testing.T) {
	targetHits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Redirect(w, &http.Request{Method: http.MethodPost, Header: http.Header{}}, target.URL, http.StatusFound)
	}))
	t.Cleanup(redirector.Close)

	client := NewOutboundClient()
	resp, err := client.Post(redirector.URL, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("post: %v (the 3xx itself must come back, not a transport error)", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want 302 returned as-is (no following)", resp.StatusCode)
	}
	if targetHits != 0 {
		t.Fatalf("the redirect target was hit %d time(s); redirects must be refused", targetHits)
	}
}
