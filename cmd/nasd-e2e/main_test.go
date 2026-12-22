//go:build linux

package main

// main_test.go — harness 真后端自证(naslo-53j.3 验收竖切,go test 直接跑,
// 不依赖 Node):冷启动装配 → POST bootstrap(带 token)→ GET setup →
// 向导各步(canned 设备)→ complete → files list/stat/read(测试直接往
// viewRoot 写真实文件)→ 上传竖切(tus creation 声明长度+SHA-256 元数据 →
// PATCH 内联发布)→ GET /api/v1/events 订阅 → 触发第二次上传 → 断言收到
// files.changed 帧。真实 sqlite、真实 auth store、真域 datapath/upload
// 服务——只有存储观察用罐头设备。httptest(明文)驱动 Handler;会话
// /CSRF 双 cookie 逐请求手带(Secure cookie 在 http 上由浏览器拒收,Go
// 客户端同理,手工携带与浏览器行为同构,naslo-f10:unsafe 方法回显
// naslo_csrf)。故障注入面单独一条竖切钉死;密码登录腿(naslo-3oc)
// 单独一条竖切钉死。

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/errs"
	"naslo/internal/testutil"
)

// harnessPassword 满足新密码策略(auth: ≥12 runes)。
const harnessPassword = "e2e-harness-password"

func newTestHarness(t *testing.T, faults bool) (*Harness, *httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	// 竖切会话标记(naslo-d64h):托管实例腿的 compose working_dir 都在
	// dir 之下;被杀会话遗留的栈凭标记可证明回收(随 TempDir 收尾消失)。
	// 非 compose 腿只多写一个几字节文件。
	testutil.MarkVerticalSession(t, dir)
	h, err := newHarness(HarnessConfig{DataDir: dir, Faults: faults})
	if err != nil {
		t.Fatalf("newHarness: %v", err)
	}
	t.Cleanup(func() { _ = h.Close() })
	srv := httptest.NewServer(h.Handler)
	t.Cleanup(srv.Close)
	return h, srv, dir
}

// harnessCreds 携带 bootstrap 签发的双 cookie:会话 token 与 CSRF 回显值
// (naslo-f10)。CSRF 门要求带会话 cookie 的 unsafe 请求回显 naslo_csrf,
// 本结构与浏览器客户端(web/src/api/client.ts buildRequest)同构:unsafe
// 方法上回显、GET/HEAD 不带;零值 creds 的匿名请求(bootstrap/healthz/
// /e2e/faults)天然在门外。
type harnessCreds struct {
	session string
	csrf    string
}

// csrfUnsafeMethod 与 internal/api 的门同集合(POST/PUT/PATCH/DELETE)。
func csrfUnsafeMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// harnessRequest issues one JSON (or raw) request, optionally carrying the
// session/CSRF cookie pair; the response body is returned unread.
func harnessRequest(t *testing.T, srv *httptest.Server, method, path, body string, creds harnessCreds) (*http.Response, string) {
	return harnessRequestH(t, srv, method, path, body, creds, nil)
}

// harnessRequestH is harnessRequest with extra headers (tus legs:
// Tus-Resumable, Upload-Length/Offset/Metadata, Content-Type overrides).
func harnessRequestH(t *testing.T, srv *httptest.Server, method, path, body string, creds harnessCreds, headers map[string]string) (*http.Response, string) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	// 双 cookie 都进 Cookie 头(浏览器 cookie jar 的同构:naslo_session
	// 之外,回显半环还要求 naslo_csrf 本体随请求携带——只有头没有 cookie
	// 是负例形状,会被门拒绝)。
	var cookie string
	if creds.session != "" {
		cookie = api.SessionCookieName + "=" + creds.session
	}
	if creds.csrf != "" {
		if cookie != "" {
			cookie += "; "
		}
		cookie += api.CSRFCookieName + "=" + creds.csrf
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	// unsafe 方法回显(client.ts buildRequest 同构;GET/HEAD 不带)。
	if creds.csrf != "" && csrfUnsafeMethod(method) {
		req.Header.Set(api.CSRFHeaderName, creds.csrf)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(b)
}

// harnessJSON is harnessRequest for JSON bodies with envelope decoding on
// failure.
func harnessJSON(t *testing.T, srv *httptest.Server, method, path, body string, creds harnessCreds, wantStatus int) map[string]any {
	t.Helper()
	resp, raw := harnessRequest(t, srv, method, path, body, creds)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s status = %d, want %d (body %s)", method, path, resp.StatusCode, wantStatus, raw)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("%s %s body not JSON: %q", method, path, raw)
	}
	return m
}

// harnessJSONH is harnessJSON with extra headers (If-Match legs).
func harnessJSONH(t *testing.T, srv *httptest.Server, method, path, body string, creds harnessCreds, headers map[string]string, wantStatus int) map[string]any {
	t.Helper()
	resp, raw := harnessRequestH(t, srv, method, path, body, creds, headers)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s status = %d, want %d (body %s)", method, path, resp.StatusCode, wantStatus, raw)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("%s %s body not JSON: %q", method, path, raw)
	}
	return m
}

// establishSession 走完 bootstrap + 向导全步 + complete,返回双 cookie
// 凭据(会话 token + CSRF 回显值,naslo-f10)。这是 e2e 客户端的既有
// 路径,不是测试后门。
func establishSession(t *testing.T, srv *httptest.Server, token string) harnessCreds {
	t.Helper()
	if len(token) != 64 {
		t.Fatalf("bootstrap token shape: %d chars, want 64 hex", len(token))
	}
	resp, raw := harnessRequest(t, srv, "POST", "/api/v1/setup/bootstrap",
		fmt.Sprintf(`{"token":%q,"password":%q}`, token, harnessPassword), harnessCreds{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bootstrap status = %d (body %s)", resp.StatusCode, raw)
	}
	var creds harnessCreds
	for _, c := range resp.Cookies() {
		switch c.Name {
		case api.SessionCookieName:
			creds.session = c.Value
		case api.CSRFCookieName:
			creds.csrf = c.Value
		}
	}
	if creds.session == "" {
		t.Fatalf("bootstrap answered without a %s cookie", api.SessionCookieName)
	}
	if creds.csrf == "" {
		t.Fatalf("bootstrap answered without a %s cookie (naslo-f10)", api.CSRFCookieName)
	}

	st := harnessJSON(t, srv, "GET", "/api/v1/setup", "", creds, http.StatusOK)
	if st["bootstrap"] != api.BootstrapStateEstablished {
		t.Fatalf("setup state bootstrap = %v, want ESTABLISHED", st["bootstrap"])
	}

	harnessJSON(t, srv, "POST", "/api/v1/setup/nas", `{"name":"e2e-nas"}`, creds, http.StatusOK)
	// 存储步选罐头设备 254:1(vda)——canned prober 的确定性答案。
	harnessJSON(t, srv, "POST", "/api/v1/setup/storage", `{"device":"254:1"}`, creds, http.StatusOK)
	// naslo-w7pju:manager 形态的时区/网络是可答步,测试簿记走一键默认
	// 完成(被裁步骤豁免;已答步骤原样记账),不为每个用例补两步。
	done := harnessJSON(t, srv, "POST", "/api/v1/setup/complete", `{"applyDefaults":true}`, creds, http.StatusOK)
	state, _ := done["state"].(map[string]any)
	if state == nil || state["completed"] != true {
		t.Fatalf("complete state = %v, want completed", done)
	}
	return creds
}

// uploadOnce runs one full tus transfer (creation with the declared length
// and rootId/path/sha256 metadata → one PATCH that lands the body and
// publishes inline) through the wire and returns the raw PATCH body.
// wantStatus is 204 on the committed leg, 503 on the publish-window leg
// (发布挂在最后一块的同一请求内,naslo-gwd3 单面终态;旧 create/chunk/
// commit 私有词已退役)。
func uploadOnce(t *testing.T, srv *httptest.Server, creds harnessCreds, rel, content string, wantStatus int) string {
	t.Helper()
	sum := sha256.Sum256([]byte(content))
	digest := hex.EncodeToString(sum[:])
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

	createResp, createRaw := harnessRequestH(t, srv, "POST", "/api/v1/uploads/", "", creds, map[string]string{
		"Tus-Resumable": "1.0.0",
		"Upload-Length": strconv.Itoa(len(content)),
		"Upload-Metadata": "rootId " + b64(e2eRootID) +
			",path " + b64(rel) + ",sha256 " + b64(digest),
	})
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("tus creation status = %d, want 201 (body %s)", createResp.StatusCode, createRaw)
	}
	loc := createResp.Header.Get("Location")
	if loc == "" {
		t.Fatal("tus creation answered no Location header")
	}
	resource, err := url.Parse(loc)
	if err != nil || resource.Path == "" {
		t.Fatalf("tus creation Location %q is not a usable resource", loc)
	}

	// tus PATCH 腿:body 是原始字节(content-type 必须是 tus 的
	// offset+octet-stream;harnessRequestH 的缺省 JSON content-type 被同
	// 名头覆盖)。最后一块在同一请求内完成发布——204 即 COMMITTED,
	// 503 即发布窗口(OPERATION_UNCERTAIN,裁决走显式 adjudicate)。
	patchResp, patchRaw := harnessRequestH(t, srv, "PATCH", resource.Path, content, creds, map[string]string{
		"Tus-Resumable": "1.0.0",
		"Upload-Offset": "0",
		"Content-Type":  "application/offset+octet-stream",
	})
	if patchResp.StatusCode != wantStatus {
		t.Fatalf("tus PATCH status = %d, want %d (body %s)", patchResp.StatusCode, wantStatus, patchRaw)
	}
	return patchRaw
}

// sseFrame is one parsed text/event-stream frame (single data line).
type sseFrame struct {
	id    string
	event string
	data  string
}

func readSSEFrame(t *testing.T, sc *bufio.Scanner) (sseFrame, bool) {
	t.Helper()
	fr := sseFrame{}
	saw := false
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if saw {
				return fr, true
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue // heartbeat comment frame
		}
		saw = true
		switch {
		case strings.HasPrefix(line, "id: "):
			fr.id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			fr.event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			fr.data = strings.TrimPrefix(line, "data: ")
		default:
			t.Fatalf("unexpected SSE line %q", line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("sse stream read: %v", err)
	}
	return fr, false
}

// TestHarnessBackendVerticalSlice 是"真后端"的证据链:全链路 HTTP 级,
// 全部经真实领域实现。
func TestHarnessBackendVerticalSlice(t *testing.T) {
	h, srv, dir := newTestHarness(t, false)

	// (0) healthz 探针。
	resp, raw := harnessRequest(t, srv, "GET", "/healthz", "", harnessCreds{})
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(raw) != `{"status":"ok"}` {
		t.Fatalf("healthz = %d %q", resp.StatusCode, raw)
	}

	// (1) bootstrap + 向导全步 + complete。
	creds := establishSession(t, srv, h.BootstrapToken())

	// (2) files:测试直接往 viewRoot 写真实文件,再走读 API 钉真 datapath。
	viewRoot := filepath.Join(dir, assembly.ViewRootDirName)
	if err := os.MkdirAll(filepath.Join(viewRoot, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(viewRoot, "docs", "hello.txt"), []byte("hello e2e"), 0o600); err != nil {
		t.Fatal(err)
	}
	list := harnessJSON(t, srv, "POST", "/api/v1/files/list", `{"rootId":"spc-e2e","path":""}`, creds, http.StatusOK)
	entries, _ := list["entries"].([]any)
	var sawDocs bool
	for _, e := range entries {
		if m, ok := e.(map[string]any); ok && m["name"] == "docs" && m["isDir"] == true {
			sawDocs = true
		}
	}
	if !sawDocs {
		t.Fatalf("root listing = %v, want a docs dir entry", list)
	}
	stat := harnessJSON(t, srv, "POST", "/api/v1/files/stat",
		`{"rootId":"spc-e2e","path":"docs/hello.txt"}`, creds, http.StatusOK)
	if stat["size"].(float64) != 9 {
		t.Fatalf("stat = %+v, want size 9", stat)
	}
	readResp, readRaw := harnessRequest(t, srv, "POST", "/api/v1/files/read",
		`{"rootId":"spc-e2e","path":"docs/hello.txt"}`, creds)
	if readResp.StatusCode != http.StatusOK || readRaw != "hello e2e" {
		t.Fatalf("read = %d %q, want 200 %q", readResp.StatusCode, readRaw, "hello e2e")
	}

	// (3) 第一次上传(订阅前):tus creation + PATCH 内联发布;发布证据
	// 以落盘字节为准(写后必观察,强于应答体)。
	content := "upload payload #1"
	uploadOnce(t, srv, creds, "docs/up1.bin", content, http.StatusNoContent)
	// 写后必观察:发布文件真实落盘。
	viewRootFile := filepath.Join(viewRoot, "docs", "up1.bin")
	if got, err := os.ReadFile(viewRootFile); err != nil || string(got) != content {
		t.Fatalf("published bytes = %q err=%v, want %q", got, err, content)
	}

	// (4) SSE 订阅(带会话 cookie),hello 帧先到。
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", api.SessionCookieName+"="+creds.session)
	stream, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	if ct := stream.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("events content-type = %q, want text/event-stream", ct)
	}
	sc := bufio.NewScanner(stream.Body)
	hello, ok := readSSEFrame(t, sc)
	if !ok || hello.event != "hello" {
		t.Fatalf("first frame = %+v ok=%v, want hello", hello, ok)
	}

	// (5) 第二次上传发布 → 必须收到 files.changed{spc-e2e,docs}。
	uploadOnce(t, srv, creds, "docs/up2.bin", "upload payload #2", http.StatusNoContent)

	for {
		fr, ok := readSSEFrame(t, sc)
		if !ok {
			t.Fatal("stream ended before files.changed arrived")
		}
		if fr.event != "files.changed" {
			continue
		}
		var ev struct {
			RootID string `json:"rootId"`
			Path   string `json:"path"`
		}
		if err := json.Unmarshal([]byte(fr.data), &ev); err != nil {
			t.Fatalf("files.changed data %q is not JSON: %v", fr.data, err)
		}
		if ev.RootID != "spc-e2e" || ev.Path != "docs" {
			t.Fatalf("files.changed payload = %+v, want {main docs}", ev)
		}
		break
	}
}

// TestHarnessFaultInjection 钉 -faults 面:files_permission_denied(once)
// 一次 403 后自愈;upload_commit_uncertain 经 domain 真 UploadHooks 缝产生
// 真实 COMMIT_UNCERTAIN(文件可见 + 发布 PATCH 503 + 裁决词);DELETE
// 清除后上传回到 204 发布。
func TestHarnessFaultInjection(t *testing.T) {
	h, srv, dir := newTestHarness(t, true)
	creds := establishSession(t, srv, h.BootstrapToken())
	viewRoot := filepath.Join(dir, assembly.ViewRootDirName)
	if err := os.MkdirAll(filepath.Join(viewRoot, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}

	// files_permission_denied:once → 下一次调用 403,再下一次自愈。
	harnessJSON(t, srv, "POST", "/e2e/faults", `{"kind":"files_permission_denied","once":true}`, harnessCreds{}, http.StatusOK)
	denied, raw := harnessRequest(t, srv, "POST", "/api/v1/files/list", `{"rootId":"spc-e2e","path":""}`, creds)
	if denied.StatusCode != http.StatusForbidden {
		t.Fatalf("denied list status = %d, want 403 (body %s)", denied.StatusCode, raw)
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &env); err != nil || env.Error.Code != errs.CodePermissionDenied {
		t.Fatalf("denied envelope = %s (err %v), want PERMISSION_DENIED", raw, err)
	}
	harnessJSON(t, srv, "POST", "/api/v1/files/list", `{"rootId":"spc-e2e","path":""}`, creds, http.StatusOK)

	// upload_commit_uncertain:once → 发布落在真实发布窗口(真缝:rename
	// 成功、目标目录 fsync 被注入失败 → domain markUncertain → 账本
	// COMMIT_UNCERTAIN → 发布 PATCH 折 typed 503)。
	harnessJSON(t, srv, "POST", "/e2e/faults", `{"kind":"upload_commit_uncertain","once":true}`, harnessCreds{}, http.StatusOK)
	content := "publish-window payload"
	uncertainBody := uploadOnce(t, srv, creds, "docs/uncertain.bin", content, http.StatusServiceUnavailable)
	// tus 错误通道是 text/plain:typed 词与裁决通道指名都在正文
	//(OPERATION_UNCERTAIN: COMMIT_UNCERTAIN: adjudicate via ...)。
	if !strings.Contains(uncertainBody, "OPERATION_UNCERTAIN") || !strings.Contains(uncertainBody, "COMMIT_UNCERTAIN") {
		t.Fatalf("uncertain PATCH body = %q, want the typed uncertain words", uncertainBody)
	}
	// 效果真实可见(rename 已发生),账本真实结算(非 wire 级伪造)。
	if _, err := os.Stat(filepath.Join(viewRoot, "docs", "uncertain.bin")); err != nil {
		t.Fatalf("published object missing after COMMIT_UNCERTAIN: %v", err)
	}

	// DELETE 清除 → 下一次上传走正常发布(204)。
	harnessJSON(t, srv, "DELETE", "/e2e/faults", "", harnessCreds{}, http.StatusOK)
	uploadOnce(t, srv, creds, "docs/clear.bin", "post-clear payload", http.StatusNoContent)
}

// TestHarnessLoginLeg 钉密码登录挂载(naslo-3oc):POST /api/v1/login 在
// harness 全链应答——错误密码/未知名同一 401 信封(message 逐字固定
// "login: invalid credentials")、失败腿零 Set-Cookie、失败记账真实落
// dataDir/login_limits.json 持久快照(写后必观察);正确密码 200 双
// cookie,登录签发的会话+csrf 回显能过 CSRF 门做 unsafe 调用(f10
// 签发点纪律:login 是新的会话建立点)。独立 harness 实例(临时
// dataDir),限流账本零共享,不污染其他用例。
func TestHarnessLoginLeg(t *testing.T) {
	h, srv, dir := newTestHarness(t, false)
	establishSession(t, srv, h.BootstrapToken())

	postLogin := func(loginName, password string) (*http.Response, string) {
		return harnessRequest(t, srv, "POST", api.LoginPath,
			fmt.Sprintf(`{"loginName":%q,"password":%q}`, loginName, password), harnessCreds{})
	}

	// (1) 失败腿:错误密码与未知名逐字同信封(反枚举),零 Set-Cookie。
	var first string
	for _, a := range []struct{ name, loginName, password string }{
		{"wrong password", "admin", "definitely-not-" + harnessPassword},
		{"unknown name", "ghost-user", harnessPassword},
	} {
		resp, raw := postLogin(a.loginName, a.password)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s: status = %d, want 401 (body %s)", a.name, resp.StatusCode, raw)
		}
		var env struct {
			Error errs.Body `json:"error"`
		}
		if err := json.Unmarshal([]byte(raw), &env); err != nil ||
			env.Error.Code != errs.CodeUnauthorized || env.Error.Message != "login: invalid credentials" {
			t.Fatalf("%s: envelope = %s (err %v), want verbatim UNAUTHORIZED", a.name, raw, err)
		}
		if n := len(resp.Cookies()); n != 0 {
			t.Fatalf("%s: failure set %d cookies, want none", a.name, n)
		}
		if first == "" {
			first = raw
		} else if raw != first {
			t.Fatalf("%s: answer differs across failure kinds:\n%s\nvs\n%s", a.name, raw, first)
		}
	}

	// 写后必观察:失败记账已落持久快照(数据目录下 login_limits.json)。
	if _, err := os.Stat(filepath.Join(dir, assembly.LoginLimiterFileName)); err != nil {
		t.Fatalf("limiter snapshot after failure: %v", err)
	}

	// (2) 成功腿:200 + uid/name 投影 + 双 cookie,凭据不进响应体。
	resp, raw := postLogin("admin", harnessPassword)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("success: status = %d (body %s)", resp.StatusCode, raw)
	}
	var body struct {
		UID              string `json:"uid"`
		Name             string `json:"name"`
		SessionExpiresAt string `json:"sessionExpiresAt"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil || body.Name != "admin" ||
		body.UID == "" || body.SessionExpiresAt == "" {
		t.Fatalf("success body = %s (err %v), want uid/name/sessionExpiresAt projection", raw, err)
	}
	if strings.Contains(raw, harnessPassword) {
		t.Fatal("password leaked into the response body")
	}
	var loginCreds harnessCreds
	for _, c := range resp.Cookies() {
		switch c.Name {
		case api.SessionCookieName:
			loginCreds.session = c.Value
		case api.CSRFCookieName:
			loginCreds.csrf = c.Value
		}
	}
	if loginCreds.session == "" || loginCreds.csrf == "" {
		t.Fatalf("success cookies = %+v, want session + csrf (f10)", resp.Cookies())
	}

	// (3) 登录签发的会话过 CSRF 门:unsafe 调用带双 cookie+回显 → 200。
	harnessJSON(t, srv, "POST", "/api/v1/files/list", `{"rootId":"spc-e2e","path":""}`, loginCreds, http.StatusOK)
}

// TestHarnessStartupInfoShape 钉启动事实 JSON 形状(stdout 与 info-file 同
// 一字节;token 是 64 hex)。
func TestHarnessStartupInfoShape(t *testing.T) {
	h, _, _ := newTestHarness(t, false)
	token := h.BootstrapToken()
	if len(token) != 64 {
		t.Fatalf("token = %d chars, want 64", len(token))
	}
	line, err := json.Marshal(startupInfo{
		Listening:      "https://127.0.0.1:7431",
		BootstrapToken: token,
		DataDir:        "/tmp/x",
		RootID:         e2eRootID,
	})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"listening", "bootstrapToken", "dataDir", "rootId"} {
		if _, ok := m[key]; !ok {
			t.Fatalf("startup info missing %q: %s", key, line)
		}
	}
	if !bytes.Contains(line, []byte(`"rootId":"spc-e2e"`)) {
		t.Fatalf("startup info rootId wrong: %s", line)
	}
}

func TestStartupInfoPublishedBeforeServe(t *testing.T) {
	var events []string
	err := publishInfoBeforeServe("harness.json", []byte(`{"listening":"https://127.0.0.1:7431"}`),
		func(string, []byte) error {
			events = append(events, "info")
			return nil
		}, func() {
			events = append(events, "serve")
		})
	if err != nil {
		t.Fatalf("publish startup info: %v", err)
	}
	if got := strings.Join(events, ","); got != "info,serve" {
		goroutines := make([]byte, 1<<20)
		n := runtime.Stack(goroutines, true)
		t.Fatalf("FAIL: startup order = [%s], want [info,serve]\ngoroutine dump:\n%s", got, goroutines[:n])
	}
}

func TestStartupInfoFailureDoesNotStartServe(t *testing.T) {
	wantErr := fmt.Errorf("scripted startup info write failure")
	startCalls := 0
	err := publishInfoBeforeServe("harness.json", []byte(`{}`), func(string, []byte) error {
		return wantErr
	}, func() {
		startCalls++
	})
	if err != wantErr || startCalls != 0 {
		t.Fatalf("write error = %v and serve calls = %d, want the write error and zero serve calls", err, startCalls)
	}
}
