package webhook

// 反 SSRF 目的校验钉测:高危段 typed 拒绝(缺省客户端路径,literal
// 目的不经 DNS,不触网)、合法公网放行、拨号期 Control 复核、hostname
// 解析路径(替身解析器)、注入 seam 契约。不真连外网。

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"naslo/internal/errs"
)

// TestDestinationRefusedBeforeDial:缺省客户端(无注入)对环回/私网/
// CGNAT/链路本地/多播/未指定/广播/zone 目的一律 typed 拒绝——literal
// 目的在拨号前就被拒(端口 9 无人监听,若真拨号只会得到传输错误)。
func TestDestinationRefusedBeforeDial(t *testing.T) {
	cases := []struct {
		name     string
		endpoint string
		wantSub  string // 拒绝原因关键词
	}{
		{"loopback v4", "http://127.0.0.1:9/hook", "loopback"},
		{"loopback v6", "http://[::1]:9/hook", "loopback"},
		{"private 10/8", "http://10.0.0.1:9/hook", "private"},
		{"private 172.16/12", "http://172.16.0.1:9/hook", "private"},
		{"private 192.168/16", "http://192.168.1.1:9/hook", "private"},
		{"private fc00::/7", "http://[fc00::1]:9/hook", "private"},
		{"cgnat 100.64/10 low", "http://100.64.0.1:9/hook", "cgnat"},
		{"cgnat 100.64/10 high", "http://100.127.255.255:9/hook", "cgnat"},
		{"link-local v4 (metadata)", "http://169.254.169.254:9/hook", "link-local"},
		{"link-local v6", "http://[fe80::1]:9/hook", "link-local"},
		{"unspecified v4", "http://0.0.0.0:9/hook", "unspecified"},
		{"unspecified v6", "http://[::]:9/hook", "unspecified"},
		{"broadcast", "http://255.255.255.255:9/hook", "broadcast"},
		{"multicast v4 (SSDP)", "http://239.255.255.250:9/hook", "multicast"},
		{"link-local multicast v4 (all-hosts)", "http://224.0.0.1:9/hook", "link-local"},
		{"multicast v6", "http://[ff05::1]:9/hook", "multicast"},
		{"scoped v6 zone", "http://[fe80::1%25eth0]:9/hook", "scoped"},
		{"v4-mapped loopback", "http://[::ffff:127.0.0.1]:9/hook", "loopback"},
		// 保留段三腿与 smtpmail 同款(naslo-j7rj 裁决的两渠道同清单):
		// 修前 IsUnspecified 只精确匹配 0.0.0.0,0/8 其余、240/4 与
		// RFC 5737 文档网段全部被判"公网放行"。
		{"this-network 0/8 rest", "http://0.1.2.3:9/hook", "this-network"},
		{"reserved 240/4", "http://250.1.2.3:9/hook", "reserved"},
		{"documentation 192.0.2/24", "http://192.0.2.1:9/hook", "documentation"},
		{"documentation 198.51.100/24", "http://198.51.100.1:9/hook", "documentation"},
		{"documentation 203.0.113/24", "http://203.0.113.1:9/hook", "documentation"},
	}
	for _, tc := range cases {
		p, err := New(Config{Endpoint: tc.endpoint}) // 无注入 = 缺省校验客户端
		if err != nil {
			t.Fatalf("%s: New: %v", tc.name, err)
		}
		err = p.Send(context.Background(), testPayload())
		if err == nil {
			t.Errorf("%s: Send must refuse the destination", tc.name)
			continue
		}
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: refusal must be typed SCHEMA_INVALID, got: %v", tc.name, err)
		}
		var refused *DestinationRefused
		if !errors.As(err, &refused) || !refused.Permanent() {
			t.Errorf("%s: refusal must be a permanent DestinationRefused, got: %v", tc.name, err)
		}
		for _, want := range []string{tc.wantSub, "refused"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error missing %q: %v", tc.name, want, err)
			}
		}
	}
}

// TestControlDialAddress:拨号期 Control 复核对即将 connect 的地址执行
// 同一份清单——校验的地址就是实际连接的地址在这一层成立。
func TestControlDialAddress(t *testing.T) {
	refused := []string{
		"127.0.0.1:443", "[::1]:80", "10.1.2.3:80", "172.16.9.9:443",
		"192.168.0.1:443", "100.64.0.1:80", "100.127.255.255:80",
		"169.254.169.254:80", "[fe80::1]:443", "[fc00::1]:443",
		"0.0.0.0:80", "[::]:80", "255.255.255.255:80", "224.0.0.1:80",
		"[ff02::1]:80", "[::ffff:192.168.1.1]:80",
	}
	for _, addr := range refused {
		if err := controlDialAddress("tcp", addr, nil); err == nil {
			t.Errorf("controlDialAddress(%q) must refuse", addr)
		}
	}
	allowed := []string{
		"8.8.8.8:443", "1.1.1.1:80", "100.63.255.254:80", "100.128.0.1:80",
		"[2606:4700:4700::1111]:443", "[::ffff:8.8.8.8]:80",
	}
	for _, addr := range allowed {
		if err := controlDialAddress("tcp", addr, nil); err != nil {
			t.Errorf("controlDialAddress(%q) must allow: %v", addr, err)
		}
	}
	if err := controlDialAddress("tcp", "not-an-addr", nil); err == nil {
		t.Error("unparseable dial address must be refused")
	}
}

// TestCheckDestinationAllowed:合法公网目的放行——literal 公网 IP 与
// 全公网解析的 hostname 都放行(CGNAT 段两侧的边界地址也确认在内)。
func TestCheckDestinationAllowed(t *testing.T) {
	public := func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34"), net.ParseIP("2606:2800:220:1:248:1893:25c8:1946")}, nil
	}
	ctx := context.Background()
	for _, host := range []string{"8.8.8.8", "1.0.0.1", "100.63.255.254", "100.128.0.1", "2001:4860:4860::8888", "relay.example.net"} {
		lookup := public
		if net.ParseIP(host) != nil {
			lookup = func(context.Context, string) ([]net.IP, error) {
				t.Fatalf("literal IP %s must not hit DNS", host)
				return nil, nil
			}
		}
		if err := checkDestinationWith(ctx, host, lookup); err != nil {
			t.Errorf("host %s must be allowed: %v", host, err)
		}
	}
}

// TestCheckDestinationMixedRecordsRefused:混合公网/内网解析记录任一命中
// 即拒——不赌 stdlib 拨号挑哪条。
func TestCheckDestinationMixedRecordsRefused(t *testing.T) {
	mixed := func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34"), net.ParseIP("127.0.0.1")}, nil
	}
	err := checkDestinationWith(context.Background(), "relay.example.net", mixed)
	if err == nil {
		t.Fatal("a host resolving into loopback must be refused")
	}
	if !errs.Is(err, errs.CodeSchemaInvalid) || !strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("refusal must be typed and name the offending address, got: %v", err)
	}
}

// TestCheckDestinationResolutionFailure:hostname 解析失败 = 拒绝出站
// (不 fail-open),作为瞬态失败如实携带原因——不是永久拒绝,worker
// 有界重试可以治好解析器故障。
func TestCheckDestinationResolutionFailure(t *testing.T) {
	ctx := context.Background()
	failing := func(context.Context, string) ([]net.IP, error) {
		return nil, errors.New("resolver unreachable")
	}
	err := checkDestinationWith(ctx, "relay.example.net", failing)
	if err == nil {
		t.Fatal("unresolvable host must be refused")
	}
	for _, want := range []string{"does not resolve", "resolver unreachable"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %v", want, err)
		}
	}
	var refused *DestinationRefused
	if errors.As(err, &refused) {
		t.Errorf("resolution failure must not be a permanent refusal: %v", err)
	}
	empty := func(context.Context, string) ([]net.IP, error) { return nil, nil }
	if err := checkDestinationWith(ctx, "relay.example.net", empty); err == nil {
		t.Error("empty resolution must be refused")
	}
}

// TestInjectedClientSeam:注入的 http.Client 是实际使用的传输——请求
// 经注入 RoundTripper 到达(注入路径不做目的校验,契约见 Config.Client;
// 既有 httptest 测试即依赖此路径)。缺省路径对同一环回目的拒绝,对照钉
// 死 seam 只豁免传输面。
func TestInjectedClientSeam(t *testing.T) {
	var hits atomic.Int64
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hits.Add(1)
		if r.Method != http.MethodPost || r.URL.Host != "relay.example.net" {
			t.Errorf("injected transport saw %s %s, want POST relay.example.net", r.Method, r.URL)
		}
		return textResponse(r, http.StatusOK), nil
	})
	p, err := New(Config{Endpoint: "https://relay.example.net/hook", Client: &http.Client{Transport: rt}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := p.Send(context.Background(), testPayload()); err != nil {
		t.Fatalf("Send through the injected client: %v", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("injected transport hits = %d, want 1", got)
	}

	// 对照:同一端点换成环回 literal,缺省客户端(无注入)typed 拒绝,
	// 注入替身照常送达——豁免跟着传输面走,不跟着端点走。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	defaultP, err := New(Config{Endpoint: srv.URL})
	if err != nil {
		t.Fatalf("New(default): %v", err)
	}
	if err := defaultP.Send(context.Background(), testPayload()); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("default client must refuse loopback, got: %v", err)
	}
	sealedP, err := New(Config{Endpoint: srv.URL, Client: testClient(0)})
	if err != nil {
		t.Fatalf("New(injected): %v", err)
	}
	if err := sealedP.Send(context.Background(), testPayload()); err != nil {
		t.Errorf("injected client must deliver to the httptest loopback server: %v", err)
	}
}

// roundTripFunc 让函数值满足 http.RoundTripper(测试替身)。
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// textResponse 构造最小可排干响应。
func textResponse(r *http.Request, code int) *http.Response {
	return &http.Response{
		StatusCode: code,
		Status:     http.StatusText(code),
		Body:       io.NopCloser(strings.NewReader("")),
		Header:     http.Header{},
		Request:    r,
	}
}
