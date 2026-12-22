package webdav

// 真实 e2e 竖切(naslo-0t4.4;形状照 smb vertical_test.go:全部腿打真实
// 面,本机可验的腿全验)。WebDAV 的形态是进程内标准实现——没有外部二进
// 制,没有 root 域,竖切因此可以全链路真打:
//
//	真实 HTTP 客户端(标准库,零包内 helper)→ 真实监听器 → 真实
//	x/net/webdav handler → 真实 boundedFS → 真实文件系统
//
// 覆盖腿(§5.2 最低契约的实际效果验证):
//   - 读写面:PUT/GET 往返、PROPFIND 枚举、MKCOL/DELETE;
//   - 只读面:写族全动词 403,OPTIONS 只宣告 Class 1(DAV: "1"),读写
//     面如实宣告 Class 2(DAV: "1, 2");
//   - 数据面边界:symlink 条目对协议面不可见(404 不泄露形状)、穿透
//     symlink 的写被拒且目标不受伤、URL 穿越形状不逃逸;
//   - 非 ASCII mount 名端到端(URL 转义是传输细节,名字是合法数据);
//   - 控制管线:Apply → serving → 换代 → 旧代身份相悖 → Stop → 端口
//     refused。
//
// 本机实测钉死(2026-10-05 探测记录,vertical 头注释对齐 nfs):wsgidav
// 等第三方 WebDAV 服务不在本形态——进程内即服务,无外部工具缺席问题;
// 测试不依赖 root,不依赖任何系统服务。

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// --- 真实客户端(标准库;每请求独立连接,与观察面同纪律) ---------------

func verticalClient() *http.Client {
	return &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
}

// verticalUser/verticalPassword 是竖切测试的通用主体(startVertical 给
// 每个 mount 挂它的 RW 授权行;授权面落地后所有协议腿都过 Basic 门)。
const (
	verticalUser     = "probe"
	verticalPassword = "probe-竖切-口令"
)

// dav 发一个带竖切主体凭据的 WebDAV 方法,返回状态码与体。body 为 nil
// 时不发送。
func dav(t *testing.T, method, url string, body []byte) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(verticalUser, verticalPassword)
	if method == "PROPFIND" {
		req.Header.Set("Depth", "1")
	}
	resp, err := verticalClient().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, string(data)
}

func mustStatus(t *testing.T, method, url string, body []byte, want int) string {
	t.Helper()
	got, respBody := dav(t, method, url, body)
	if got != want {
		t.Fatalf("%s %s = %d (%s), want %d", method, url, got, oneLine(respBody), want)
	}
	return respBody
}

func oneLine(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
}

// startVertical 起一个 rw mount(可自定义名),返回 Control、输入与 base URL。
func startVertical(t *testing.T, name string, readOnly bool) (*Control, RenderInput, string, string) {
	t.Helper()
	dir := t.TempDir()
	mountDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(mountDir, 0o755); err != nil {
		t.Fatal(err)
	}
	c := NewControl()
	c.Credentials = testCreds{verticalUser: verticalPassword}
	c.Probe = ProbeCredential{Principal: verticalUser, Password: verticalPassword}
	in := RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: 0},
		Mounts: []MountSpec{{Name: name, Path: mountDir, ReadOnly: readOnly,
			Access: []PrincipalAccess{{Principal: verticalUser, Access: rights.DisplayReadWrite}}}},
	}
	for attempt := 0; attempt < 5; attempt++ {
		in.Endpoint.Port = freePort(t)
		r, err := c.Apply(context.Background(), in)
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if r.State == StateProvablyDead && isBindFailure(r.Err) {
			continue
		}
		if r.State != StateServing {
			t.Fatalf("receipt = %+v, want serving", r)
		}
		return c, in, "http://" + r.Addr, mountDir
	}
	t.Fatal("no free port after 5 attempts")
	return nil, RenderInput{}, "", ""
}

func TestVerticalReadWriteLifecycle(t *testing.T) {
	_, _, base, mountDir := startVertical(t, "影视库", false)

	// PUT → GET 往返(非 ASCII mount 名是合法数据,URL 转义是传输细节)。
	payload := []byte("视频文件 001.mp4")
	u := base + "/%E5%BD%B1%E8%A7%86%E5%BA%93/" + "%E8%A7%86%E9%A2%91.mp4"
	mustStatus(t, "PUT", u, payload, 201)
	got := mustStatus(t, "GET", u, nil, 200)
	if got != string(payload) {
		t.Fatalf("GET roundtrip = %q, want %q", got, payload)
	}

	// PROPFIND 枚举(非 ASCII 名原样出现在 href)。
	prop := mustStatus(t, "PROPFIND", base+"/影视库/", nil, 207)
	if !strings.Contains(prop, "%E8%A7%86%E9%A2%91.mp4") && !strings.Contains(prop, "视频.mp4") {
		t.Fatalf("PROPFIND does not carry the file href: %s", oneLine(prop))
	}

	// MKCOL + 子目录内 PUT。
	mustStatus(t, "MKCOL", base+"/影视库/电影/", nil, 201)
	mustStatus(t, "PUT", base+"/影视库/电影/a.mkv", []byte("MKV"), 201)

	// DELETE 收尾。
	mustStatus(t, "DELETE", base+"/影视库/电影/a.mkv", nil, 204)

	// 目录块照常访问。
	if err := os.WriteFile(filepath.Join(mountDir, "本地直写.txt"), []byte("LOCAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := mustStatus(t, "GET", base+"/影视库/本地直写.txt", nil, 200); got != "LOCAL" {
		t.Fatalf("direct-write file readback = %q", got)
	}
}

func TestVerticalReadOnlyEnforcement(t *testing.T) {
	_, _, base, mountDir := startVertical(t, "docs", true)
	secret := filepath.Join(filepath.Dir(mountDir), "secret.txt")
	if err := os.WriteFile(secret, []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mountDir, "readme.txt"), []byte("README"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 写族全动词 403(在触达 fs 之前拒绝;磁盘上什么都没发生)。
	for _, tc := range []struct {
		method string
		url    string
		body   []byte
	}{
		{"PUT", base + "/docs/evil.txt", []byte("nope")},
		{"MKCOL", base + "/docs/room/", nil},
		{"DELETE", base + "/docs/readme.txt", nil},
		{"COPY", base + "/docs/readme.txt", nil},
		{"MOVE", base + "/docs/readme.txt", nil},
		{"PROPPATCH", base + "/docs/", []byte("<propertyupdate xmlns=\"DAV:\"/>")},
		{"LOCK", base + "/docs/readme.txt", nil},
		{"UNLOCK", base + "/docs/readme.txt", nil},
		{"POST", base + "/docs/readme.txt", []byte("nope")},
	} {
		req, err := http.NewRequest(tc.method, tc.url, bytes.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		req.SetBasicAuth(verticalUser, verticalPassword)
		req.Header.Set("Destination", base+"/docs/evil-dest.txt")
		req.Header.Set("Lock-Token", "opaquelocktoken:probe")
		resp, err := verticalClient().Do(req)
		if err != nil {
			t.Fatalf("%s: %v", tc.method, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s on a read-only mount = %d, want 403", tc.method, resp.StatusCode)
		}
	}

	// 磁盘证词:403 是先于 fs 的拒绝,不是 fs 之后的补偿。
	if _, err := os.Stat(filepath.Join(mountDir, "evil.txt")); !os.IsNotExist(err) {
		t.Fatal("a write reached the data plane of a read-only mount")
	}
	if data, err := os.ReadFile(filepath.Join(mountDir, "readme.txt")); err != nil || string(data) != "README" {
		t.Fatalf("read-only mount mutated on disk: %q, %v", data, err)
	}

	// 读动词照常:GET 200。
	if got := mustStatus(t, "GET", base+"/docs/readme.txt", nil, 200); got != "README" {
		t.Fatalf("read mount GET = %q", got)
	}
	mustStatus(t, "PROPFIND", base+"/docs/", nil, 207)

	// OPTIONS 只如实宣告 Class 1(锁是写面能力,只读面不虚标)。
	req, _ := http.NewRequest("OPTIONS", base+"/docs/", nil)
	req.SetBasicAuth(verticalUser, verticalPassword)
	resp, err := verticalClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if davHdr := resp.Header.Get("DAV"); davHdr != "1" {
		t.Fatalf("read-only OPTIONS DAV = %q, want \"1\"", davHdr)
	}
	if allow := resp.Header.Get("Allow"); strings.Contains(allow, "PUT") || strings.Contains(allow, "LOCK") {
		t.Fatalf("read-only OPTIONS Allow advertises write verbs: %q", allow)
	}
}

func TestVerticalReadWriteOptionsAdvertisesClass2(t *testing.T) {
	_, _, base, _ := startVertical(t, "影视库", false)
	req, _ := http.NewRequest("OPTIONS", base+"/影视库/", nil)
	req.SetBasicAuth(verticalUser, verticalPassword)
	resp, err := verticalClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if davHdr := resp.Header.Get("DAV"); davHdr != "1, 2" {
		t.Fatalf("rw OPTIONS DAV = %q, want \"1, 2\"", davHdr)
	}
}

func TestVerticalSymlinkEscapeRefused(t *testing.T) {
	_, _, base, mountDir := startVertical(t, "docs", false)
	outside := filepath.Join(filepath.Dir(mountDir), "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretPath, filepath.Join(mountDir, "lurk")); err != nil {
		t.Fatal(err)
	}

	// symlink 条目对协议面不可见:GET/PROPFIND/PUT 全部 404 形状,目标
	// 内容永不通过协议面泄露。
	code, body := dav(t, "GET", base+"/docs/lurk", nil)
	if code != http.StatusNotFound {
		t.Fatalf("GET of a symlink entry = %d (%s), want 404 (invisible, not an error that leaks the boundary shape)", code, oneLine(body))
	}
	mustStatus(t, "PROPFIND", base+"/docs/lurk", nil, 404)
	code, body = dav(t, "PUT", base+"/docs/lurk", []byte("OVERWRITE"))
	if code == http.StatusOK || code == http.StatusCreated || code == http.StatusNoContent {
		t.Fatalf("PUT through a symlink = %d, want a refusal", code)
	}
	if data, err := os.ReadFile(secretPath); err != nil || string(data) != "SECRET" {
		t.Fatalf("target readback = %q, %v; want SECRET untouched", data, err)
	}

	// 链中 symlink(目录条目)不可见,嵌套逃逸被同一堵法挡住。
	if err := os.Symlink(outside, filepath.Join(mountDir, "door")); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, "GET", base+"/docs/door/secret.txt", nil, 404)
	mustStatus(t, "PROPFIND", base+"/docs/door/secret.txt", nil, 404)

	// URL 穿越形状:受限命名空间内归一化,门外内容不可达。
	for _, escape := range []string{
		base + "/docs/../outside/secret.txt",
		base + "/docs/%2e%2e/outside/secret.txt",
		base + "/docs/..%2foutside/secret.txt",
	} {
		code, body := dav(t, "GET", escape, nil)
		if code == http.StatusOK || strings.Contains(body, "SECRET") {
			t.Fatalf("GET %s = %d (%q), want no escape", escape, code, oneLine(body))
		}
	}

	// 不可见条目在任何动词下都不可达(含 DELETE——看不见即够不着):
	// 链接条目本身与目标都不受伤;陈旧链接的清理属 fs 侧(files 域),
	// 不是协议面的动词。
	mustStatus(t, "DELETE", base+"/docs/lurk", nil, 404)
	if _, err := os.Lstat(filepath.Join(mountDir, "lurk")); err != nil {
		t.Fatalf("the link entry must survive untouched: %v", err)
	}
	if data, err := os.ReadFile(secretPath); err != nil || string(data) != "SECRET" {
		t.Fatalf("target readback = %q, %v; want SECRET untouched", data, err)
	}
}

// TestVerticalControlPipeline:控制管线全链路真打——Apply serving → 换代
// (旧代身份确证相悖)→ Stop(端口重观察确证)。
func TestVerticalControlPipeline(t *testing.T) {
	c, in, base, mountDir := startVertical(t, "影视库", false)
	_ = base
	_ = mountDir

	// 换代:同端口,加一个 ro mount(新 mount 自带授权行)。
	in2 := in
	in2.Mounts = append(in2.Mounts, MountSpec{Name: "docs", Path: t.TempDir(), ReadOnly: true,
		Access: []PrincipalAccess{{Principal: verticalUser, Access: rights.DisplayReadWrite}}})
	r, err := c.Apply(context.Background(), in2)
	if err != nil {
		t.Fatal(err)
	}
	if r.State != StateServing || !strings.Contains(r.Detail, "previous generation was stopped") {
		t.Fatalf("swap receipt = %+v, want serving with the swap cost", r)
	}
	// 旧代输入现在身份相悖:实际效果验证的负向腿。
	oldObs, err := c.Observe(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if oldObs.Loaded.Outcome != GenerationAbsent || oldObs.Plan.Outcome != PlanDrift {
		t.Fatalf("old-generation observe = %+v, want Absent + Drift", oldObs)
	}
	if oldObs.Availability != storage.AvailabilityUnavailable {
		t.Fatalf("availability = %s, want Unavailable", oldObs.Availability)
	}

	// 无效输入:typed 422,面上没有半个字节变化。
	// (深拷贝 Mounts:.bad 与 in2 不共享底层数组,污染不得外溢。)
	bad := in2
	bad.Mounts = append([]MountSpec(nil), in2.Mounts...)
	bad.Mounts[0].Name = "a/b"
	if _, err := c.Apply(context.Background(), bad); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("invalid apply = %v, want typed 422", err)
	}
	still, err := c.Observe(context.Background(), in2)
	if err != nil {
		t.Fatal(err)
	}
	if still.Availability != storage.AvailabilityAvailable {
		t.Fatalf("after a 422 the face must be untouched: %+v", still)
	}

	// Stop:端口重观察确证(HOST-010 同族)。
	stop, err := c.Stop(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stop.State != StateProvablyDead || stop.Port.Outcome != PortRefused {
		t.Fatalf("stop receipt = %+v, want the proven goal state", stop)
	}
	after, err := c.Observe(context.Background(), in2)
	if err != nil {
		t.Fatal(err)
	}
	if after.Loaded.Outcome != GenerationAbsent || after.Face.Outcome != FaceNotServed {
		t.Fatalf("post-stop observe = %+v, want Absent/NotServed", after)
	}
}

// TestVerticalMountRootMissingIsHonest:mount 根目录消失(装配之后被外力
// 删除)——协议面对该 mount 如实 404,观察面确证负,绝不伪装健康。
func TestVerticalMountRootMissingIsHonest(t *testing.T) {
	c, in, base, mountDir := startVertical(t, "docs", false)
	if err := os.Remove(mountDir); err != nil {
		t.Fatal(err)
	}
	code, _ := dav(t, "PROPFIND", base+"/docs/", nil)
	if code != http.StatusNotFound {
		t.Fatalf("PROPFIND on a vanished mount root = %d, want 404", code)
	}
	obs, err := c.Observe(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if obs.Face.Outcome != FaceNotServed || obs.Availability != storage.AvailabilityUnavailable {
		t.Fatalf("observe = %+v, want the confirmed negative", obs)
	}
}

// TestVerticalRootProtectionsThroughProtocol:挂载根本身不是协议面对象
// (不可建/不可删),读写面 MKCOL 根 = 405(x/net 的 ErrExist 映射),
// DELETE 根 = 404/405 拒绝形状——根保护在协议面成立。
func TestVerticalRootProtectionsThroughProtocol(t *testing.T) {
	_, _, base, mountDir := startVertical(t, "影视库", false)
	_ = mountDir
	code, _ := dav(t, "MKCOL", base+"/影视库", nil)
	if code != http.StatusMethodNotAllowed && code != http.StatusForbidden {
		t.Fatalf("MKCOL on the mount root = %d, want 405/403 (the root is not a creatable object)", code)
	}
	code, _ = dav(t, "DELETE", base+"/影视库", nil)
	if code == http.StatusNoContent {
		t.Fatal("DELETE on the mount root must not succeed")
	}
	if fi, err := os.Stat(mountDir); err != nil || !fi.IsDir() {
		t.Fatalf("mount root survived check: %v", err)
	}
}
