package discovery

// 公告面钉测（naslo-dz8.3）：字节形状（常量体、逐字节不泄露）、方法/路
// 径语义（客户端钉死的 200/405）、地址判定与客户端候选宇宙逐字镜像、
// 对账循环的启停与诚实失败路径。机械面测试用 127.0.0.x 别名真 bind
// （Linux 全 127/8 免 root 可绑定）——AddressSource 注入绕过 RFC1918 判
// 定是测试缝，判定本身在 TestAnnounceAddressMirrorsClientUniverse 钉死。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// freePort 找一个当前空闲的 TCP 端口（经典 listen-then-close；窗口期占用
// 概率可忽略，碰撞时测试自身会红）。
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatalf("freePort close: %v", err)
	}
	return port
}

// staticSource 是固定地址集的罐头 AddressSource。
func staticSource(ips ...string) AddressSource {
	out := make([]net.IP, 0, len(ips))
	for _, s := range ips {
		out = append(out, net.ParseIP(s))
	}
	return func() ([]net.IP, error) { return out, nil }
}

func TestAnnounceAddressMirrorsClientUniverse(t *testing.T) {
	// 判定逐字镜像 mobile/lib/src/lan/lan_discovery.dart
	// subnetCandidatesFromAddresses 的 isPrivate：仅私有 IPv4（10/8、
	// 172.16/12、192.168/16）。客户端只扫这个集合，公告面只覆盖它。
	cases := []struct {
		ip   string
		want bool
	}{
		{"192.168.1.7", true},
		{"192.168.0.1", true},
		{"10.0.0.7", true},
		{"10.255.255.254", true},
		{"172.16.5.7", true},
		{"172.31.255.254", true},
		{"172.32.0.1", false},
		{"172.15.255.254", false},
		{"8.8.8.8", false},
		{"100.64.0.1", false},  // CGNAT，不是 RFC1918
		{"169.254.1.1", false}, // 链路本地
		{"127.0.0.1", false},   // 回环
		{"0.0.0.0", false},
		{"fe80::1", false}, // v6 一律不在（客户端不探测 v6）
		{"::1", false},
	}
	for _, c := range cases {
		if got := AnnounceAddress(net.ParseIP(c.ip)); got != c.want {
			t.Errorf("AnnounceAddress(%s) = %v, want %v", c.ip, got, c.want)
		}
	}
}

func TestProductionAddressesFiltersToClientUniverse(t *testing.T) {
	ips, err := ProductionAddresses()
	if err != nil {
		t.Fatalf("ProductionAddresses: %v", err)
	}
	seen := map[string]bool{}
	for _, ip := range ips {
		if !AnnounceAddress(ip) {
			t.Errorf("ProductionAddresses emitted non-announce address %s", ip)
		}
		if seen[ip.String()] {
			t.Errorf("ProductionAddresses emitted duplicate %s", ip)
		}
		seen[ip.String()] = true
	}
	for i := 1; i < len(ips); i++ {
		if ips[i-1].String() >= ips[i].String() {
			t.Fatalf("ProductionAddresses not sorted: %v < %v", ips[i-1], ips[i])
		}
	}
}

// getAnnouncement 经真实 socket 取一次公告应答的完整字节（状态行之外，
// 头与体逐字）。
func getAnnouncement(t *testing.T, addr string) (int, http.Header, []byte) {
	t.Helper()
	res, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatalf("GET %s/healthz: %v", addr, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read announcement body: %v", err)
	}
	return res.StatusCode, res.Header, body
}

func TestBeaconAnnouncementBytes(t *testing.T) {
	b := NewBeacon(freePort(t), staticSource("127.0.0.55"))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	b.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz: status %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != announceBody {
		t.Fatalf("announcement body = %q, want exactly %q", got, announceBody)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	// 「不泄露」字节级断言：完整应答（头+体）对敏感词表零命中。
	full := rec.Header().Get("Content-Type") + "\x00" + rec.Body.String()
	lexicon := []string{
		"password", "passwd", "secret", "token", "credential", "apikey",
		"api_key", "passphrase", "authorization", "cookie", "session",
		"user", "hostname", "version", "serial", "mac", "key",
	}
	lower := strings.ToLower(full)
	for _, word := range lexicon {
		if strings.Contains(lower, word) {
			t.Errorf("announcement contains forbidden lexeme %q: %q", word, full)
		}
	}
	// 宿主动态事实零进入：真实 hostname 与全部真实接口地址都不得出现。
	if host, err := os.Hostname(); err == nil && host != "" &&
		strings.Contains(full, strings.ToLower(host)) {
		t.Errorf("announcement leaks hostname %q: %q", host, full)
	}
	ifaces, err := net.Interfaces()
	if err == nil {
		for i := range ifaces {
			addrs, err := ifaces[i].Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				if strings.Contains(full, a.String()) {
					t.Errorf("announcement leaks host address %s: %q", a.String(), full)
				}
			}
		}
	}
}

func TestBeaconMethodAndPathSemantics(t *testing.T) {
	// 客户端钉死的方法语义（healthzProbe 注释："200 = alive, 405 = wrong
	// method"）；公告面不是 API 面，未知路径 404，绝不落 /api/v1。
	b := NewBeacon(freePort(t), staticSource("127.0.0.55"))
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodHead} {
		rec := httptest.NewRecorder()
		b.Handler().ServeHTTP(rec, httptest.NewRequest(method, "/healthz", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s /healthz: status %d, want 405", method, rec.Code)
		}
	}
	for _, path := range []string{"/", "/api/v1/status", "/healthz/extra", "/other"} {
		rec := httptest.NewRecorder()
		b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want 404", path, rec.Code)
		}
	}
}

func TestBeaconAnnouncementConstantAcrossAddressSets(t *testing.T) {
	// 公告内容与实例状态零相关：换一整套地址集，应答字节逐字不变
	// （公告不携带任何 per-instance 事实的结构性证明）。
	port := freePort(t)
	first := NewBeacon(port, staticSource("127.0.0.55", "192.168.1.23"))
	second := NewBeacon(port, staticSource("10.99.0.1"))
	bodies := make([]string, 2)
	for i, b := range []*Beacon{first, second} {
		rec := httptest.NewRecorder()
		b.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		bodies[i] = rec.Body.String()
	}
	if bodies[0] != bodies[1] || bodies[0] != announceBody {
		t.Fatalf("announcement varies with address set: %q vs %q", bodies[0], bodies[1])
	}
}

func TestBeaconReconcileBindCeaseAndHonestFailure(t *testing.T) {
	port := freePort(t)
	// 可变源：各臂之间翻转地址集/错误。
	var mu sync.Mutex
	current := staticSource("127.0.0.55", "127.0.0.56")
	source := func() ([]net.IP, error) {
		mu.Lock()
		defer mu.Unlock()
		return current()
	}
	setSource := func(s AddressSource) {
		mu.Lock()
		defer mu.Unlock()
		current = s
	}

	b := NewBeacon(port, source)

	// 臂 1：两个地址都绑定并公告，真 socket 应答 200 + 常量体。
	if err := b.Reconcile(); err != nil {
		t.Fatalf("reconcile 1: %v", err)
	}
	snap := b.Snapshot()
	if want := []string{
		net.JoinHostPort("127.0.0.55", fmt.Sprint(port)),
		net.JoinHostPort("127.0.0.56", fmt.Sprint(port)),
	}; fmt.Sprint(snap.Announcing) != fmt.Sprint(want) {
		t.Fatalf("announcing = %v, want %v", snap.Announcing, want)
	}
	if len(snap.Failures) != 0 {
		t.Fatalf("unexpected failures: %v", snap.Failures)
	}
	status, _, body := getAnnouncement(t, snap.Announcing[0])
	if status != http.StatusOK || string(body) != announceBody {
		t.Fatalf("live GET: status %d body %q, want 200 %q", status, body, announceBody)
	}

	// 臂 2：地址集收缩 → 消失地址停公告（真 socket 拒绝），保留地址不受扰。
	setSource(staticSource("127.0.0.55"))
	if err := b.Reconcile(); err != nil {
		t.Fatalf("reconcile 2: %v", err)
	}
	snap = b.Snapshot()
	if len(snap.Announcing) != 1 || !strings.HasSuffix(snap.Announcing[0], fmt.Sprint(port)) ||
		!strings.HasPrefix(snap.Announcing[0], "127.0.0.55:") {
		t.Fatalf("announcing after shrink = %v, want only 127.0.0.55", snap.Announcing)
	}
	if _, err := http.Get("http://" + net.JoinHostPort("127.0.0.56", fmt.Sprint(port)) + "/healthz"); err == nil {
		t.Fatal("ceased address still answers; beacon did not close the listener")
	}

	// 臂 3：枚举失败是观察失败——typed 上抛且既有公告原样保持
	//（「读不到」不被化妆成「没有地址」）。
	setSource(func() ([]net.IP, error) { return nil, errors.New("iflist boom") })
	err := b.Reconcile()
	if err == nil || !strings.Contains(err.Error(), "enumerate announce addresses") {
		t.Fatalf("reconcile 3 error = %v, want typed enumeration failure", err)
	}
	snap = b.Snapshot()
	if len(snap.Announcing) != 1 {
		t.Fatalf("announcing after enumeration failure = %v, want previous set kept", snap.Announcing)
	}
	if status, _, body := getAnnouncement(t, snap.Announcing[0]); status != http.StatusOK || string(body) != announceBody {
		t.Fatalf("kept announcement degraded: status %d body %q", status, body)
	}

	// 臂 4：逐地址 bind 失败（端口被占）typed 留痕，其余地址照常公告
	//——部分覆盖是如实的观察事实，不是一个别名拔掉整个公告面的理由。
	setSource(staticSource("127.0.0.55", "127.0.0.56"))
	occupier, err := net.Listen("tcp", net.JoinHostPort("127.0.0.56", fmt.Sprint(port)))
	if err != nil {
		t.Fatalf("occupy 127.0.0.56: %v", err)
	}
	defer occupier.Close()
	if err := b.Reconcile(); err != nil {
		t.Fatalf("reconcile 4: %v", err)
	}
	snap = b.Snapshot()
	if len(snap.Failures) != 1 || !strings.HasPrefix(snap.Failures[0], "127.0.0.56:") {
		t.Fatalf("failures = %v, want exactly the occupied 127.0.0.56", snap.Failures)
	}
	if len(snap.Announcing) != 1 || !strings.HasPrefix(snap.Announcing[0], "127.0.0.55:") {
		t.Fatalf("announcing = %v, want 127.0.0.55 unaffected", snap.Announcing)
	}

	// 收尾：Close 关停全部监听（幂等），公告面不再应答。
	b.Close()
	b.Close()
	snap = b.Snapshot()
	if len(snap.Announcing) != 0 || len(snap.Failures) != 0 {
		t.Fatalf("snapshot after Close = %+v, want empty", snap)
	}
	if _, err := http.Get("http://" + net.JoinHostPort("127.0.0.55", fmt.Sprint(port)) + "/healthz"); err == nil {
		t.Fatal("beacon still answers after Close")
	}
}

func TestBeaconRunFollowsSourceAndStopsOnCtx(t *testing.T) {
	port := freePort(t)
	var mu sync.Mutex
	current := staticSource("127.0.0.61")
	source := func() ([]net.IP, error) {
		mu.Lock()
		defer mu.Unlock()
		return current()
	}
	setSource := func(s AddressSource) {
		mu.Lock()
		defer mu.Unlock()
		current = s
	}

	b := NewBeacon(port, source)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		b.Run(ctx, 15*time.Millisecond)
		close(done)
	}()

	waitForSnap := func(want int) Snapshot {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			snap := b.Snapshot()
			if len(snap.Announcing) == want {
				return snap
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("announce set never reached %d element(s): %+v", want, b.Snapshot())
		return Snapshot{}
	}

	waitForSnap(1)
	setSource(staticSource("127.0.0.61", "127.0.0.62"))
	snap := waitForSnap(2)
	status, _, body := getAnnouncement(t, snap.Announcing[1])
	if status != http.StatusOK || string(body) != announceBody {
		t.Fatalf("newly announced address: status %d body %q", status, body)
	}
	// 空地址集（宿主没有可公告地址的形态）：全部停公告，诚实缺席。
	setSource(staticSource())
	waitForSnap(0)

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after ctx cancel")
	}
	if _, err := http.Get("http://" + net.JoinHostPort("127.0.0.61", fmt.Sprint(port)) + "/healthz"); err == nil {
		t.Fatal("beacon still answers after Run exit")
	}
}

func TestBeaconConstructorRejectsBrokenAssembly(t *testing.T) {
	mustPanic := func(name string, f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: NewBeacon did not panic", name)
			}
		}()
		f()
	}
	mustPanic("nil source", func() { _ = NewBeacon(AnnouncePort, nil) })
	mustPanic("zero port", func() { _ = NewBeacon(0, staticSource("127.0.0.55")) })
	mustPanic("negative port", func() { _ = NewBeacon(-1, staticSource("127.0.0.55")) })
}
