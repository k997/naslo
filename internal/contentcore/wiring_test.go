package contentcore

// wiring_test.go — 独立 Content Core 装配的端到端验收(naslo-ujzr Phase 1):
// 冷启动 Build → 首装向导(bootstrap token,全跳过)→ root registry 登记宿主
// 目录 → Files 根可见 → tus 上传 → 列目录 → 读回内容一致 → 创建普通用户
// (reauth 票)+ 授权 → 该用户可列/读;未授权 root typed 拒绝。真实 sqlite
// (完整迁移链)、真实 auth store、真实 files 域——不掺假。

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/api"
	"naslo/internal/domain/files"
	"naslo/internal/domain/protection"
	"naslo/internal/domain/storage"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
)

const coreTestPassword = "correct horse battery staple"

// buildForTest 构造完整装配并在测试出口拆线装配期钉上的三个包级配额闸
// (cmd/nasd wiring_test.go 的 newAssemblyForTest 同款裁决):Build 把
// files/protection/sync 的包级缝指向本测试的控制库,Close 关库后缝残留指
// 向已关库——同进程后续测试被已关库的闸误拒。先捕获换前值(换 nil 占
// 位,Build 随即装上自己的闸),出口恢复到装配前的值。
func buildForTest(t *testing.T, cfg AssemblyConfig) (*Assembly, error) {
	t.Helper()
	restoreFiles := files.SwapQuotaGateForTest(nil)
	restoreProtection := protection.SwapRestoreQuotaGateForTest(nil)
	restoreSync := domainsync.SwapQuotaGateForTest(nil)
	restoreGates := func() {
		restoreFiles()
		restoreProtection()
		restoreSync()
	}
	asm, err := Build(cfg)
	if err != nil {
		restoreGates()
		return nil, err
	}
	t.Cleanup(restoreGates)
	return asm, nil
}

func assembleCore(t *testing.T) (*Assembly, string) {
	t.Helper()
	dir := t.TempDir()
	asm, err := buildForTest(t, AssemblyConfig{DataDir: dir, Version: "test-core"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	return asm, dir
}

// doCore 是带 CSRF 回显的 HTTP 驱动(nasd doWizard 同款:unsafe 方法把
// cookie 集合里的 naslo_csrf 回显进 X-CSRF-Token)。
func doCore(t *testing.T, h http.Handler, method, path, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		for _, c := range cookies {
			if c.Name == api.CSRFCookieName {
				req.Header.Set(api.CSRFHeaderName, c.Value)
			}
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// coreCookies 从应答取出会话与 CSRF 双 cookie。
func coreCookies(t *testing.T, rec *httptest.ResponseRecorder) []*http.Cookie {
	t.Helper()
	var session, csrf *http.Cookie
	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case api.SessionCookieName:
			session = c
		case api.CSRFCookieName:
			csrf = c
		}
	}
	if session == nil {
		t.Fatalf("no %s cookie in response", api.SessionCookieName)
	}
	if csrf == nil {
		t.Fatalf("no %s cookie in response", api.CSRFCookieName)
	}
	return []*http.Cookie{session, csrf}
}

func decodeCoreError(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

func requireCoreCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code errs.Code) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	if got := decodeCoreError(t, rec).Code; string(got) != string(code) {
		t.Fatalf("error code = %q, want %q", got, code)
	}
}

// coreWizard 完成首装向导并返回 admin 会话 cookie。
func coreWizard(t *testing.T, asm *Assembly) []*http.Cookie {
	t.Helper()
	h := asm.Handler
	token := asm.store.AdminToken()
	rec := doCore(t, h, http.MethodPost, "/api/v1/setup/bootstrap",
		fmt.Sprintf(`{"token":%q,"password":%q}`, token, coreTestPassword), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap: status %d body %s", rec.Code, rec.Body.String())
	}
	cookies := coreCookies(t, rec)
	for _, step := range []struct{ path, body string }{
		{"/api/v1/setup/nas", `{"skip":true}`},
		{"/api/v1/setup/storage", `{"skip":true}`},
	} {
		recStep := doCore(t, h, http.MethodPost, step.path, step.body, cookies)
		if recStep.Code != http.StatusOK {
			t.Fatalf("step %s: status %d body %s", step.path, recStep.Code, recStep.Body.String())
		}
	}
	// naslo-w7pju:manager 形态装配的时区/网络是可答步,测试簿记走一键
	// 默认完成(被裁步骤豁免;已答步骤原样记账),同一 helper 服务两种
	// 部署形态的装配。
	recC := doCore(t, h, http.MethodPost, "/api/v1/setup/complete", `{"applyDefaults":true}`, cookies)
	if recC.Code != http.StatusOK {
		t.Fatalf("complete: status %d body %s", recC.Code, recC.Body.String())
	}
	return cookies
}

// coreReauthTicket 走生产取票面(口令 + operation/target/intent 绑定)。
func coreReauthTicket(t *testing.T, h http.Handler, cookies []*http.Cookie, operation, target string, intent string) string {
	t.Helper()
	body := fmt.Sprintf(`{"password":%q,"operation":%q,"target":%q,"intent":%s}`,
		coreTestPassword, operation, target, intent)
	rec := doCore(t, h, http.MethodPost, "/api/v1/account/reauth", body, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("reauth issue (%s %s): status %d body %s", operation, target, rec.Code, rec.Body.String())
	}
	var ticket struct {
		Ticket string `json:"ticket"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ticket); err != nil || ticket.Ticket == "" {
		t.Fatalf("reauth ticket body: %v %s", err, rec.Body.String())
	}
	return ticket.Ticket
}

// doCoreReauth 发携带一次性重认证票的 unsafe 请求(票绑定 intent,请求体
// 必须与取票 intent 逐字节同形)。
func doCoreReauth(t *testing.T, h http.Handler, method, path, body string, cookies []*http.Cookie, ticket string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for _, c := range cookies {
		if c.Name == api.CSRFCookieName {
			req.Header.Set(api.CSRFHeaderName, c.Value)
		}
	}
	req.Header.Set(api.ReauthHeader, ticket)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// registerRoot 登记一个已存在的宿主目录并返回空间 uid。
func registerRoot(t *testing.T, h http.Handler, cookies []*http.Cookie, name, path string) string {
	t.Helper()
	rec := doCore(t, h, http.MethodPost, "/api/v1/roots",
		fmt.Sprintf(`{"name":%q,"path":%q}`, name, path), cookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register root: status %d body %s", rec.Code, rec.Body.String())
	}
	var view api.RootView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.UID == "" || !strings.HasPrefix(view.UID, "spc-") || view.Path != filepath.Clean(path) {
		t.Fatalf("register root view: %+v", view)
	}
	return view.UID
}

// tusB64/tusMeta 与 internal/api upload_tus_test.go 的编码同形(base64 值
// 对,tus 1.0.0 协议词)。
func tusB64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// tusUpload 走完整 tus 面:creation POST(元数据 rootId/path/sha256)→
// PATCH 全量(最后一块内联 CommitUpload,域按声明 digest 核实字节)。
func tusUpload(t *testing.T, h http.Handler, cookies []*http.Cookie, rootID, rel string, content []byte) {
	t.Helper()
	sum := sha256.Sum256(content)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/uploads/", nil)
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Length", fmt.Sprint(len(content)))
	req.Header.Set("Upload-Metadata", strings.Join([]string{
		"rootId " + tusB64(rootID), "path " + tusB64(rel), "sha256 " + tusB64(hex.EncodeToString(sum[:])),
	}, ","))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for _, c := range cookies {
		if c.Name == api.CSRFCookieName {
			req.Header.Set(api.CSRFHeaderName, c.Value)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("tus creation = %d body %s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if loc == "" {
		t.Fatal("tus creation answered no Location")
	}
	patch := httptest.NewRequest(http.MethodPatch, loc, strings.NewReader(string(content)))
	patch.Header.Set("Tus-Resumable", "1.0.0")
	patch.Header.Set("Upload-Offset", "0")
	patch.Header.Set("Content-Type", "application/offset+octet-stream")
	for _, c := range cookies {
		patch.AddCookie(c)
	}
	for _, c := range cookies {
		if c.Name == api.CSRFCookieName {
			patch.Header.Set(api.CSRFHeaderName, c.Value)
		}
	}
	recPatch := httptest.NewRecorder()
	h.ServeHTTP(recPatch, patch)
	if recPatch.Code != http.StatusNoContent {
		t.Fatalf("tus patch = %d body %s", recPatch.Code, recPatch.Body.String())
	}
}

// TestContentCoreEndToEnd 走 Phase 1 的验收链路(全 HTTP 级断言)。
func TestContentCoreEndToEnd(t *testing.T) {
	asm, dir := assembleCore(t)
	h := asm.Handler

	// (1) 存活探针。
	recH := doCore(t, h, http.MethodGet, "/healthz", "", nil)
	if recH.Code != http.StatusOK || recH.Body.String() != `{"status":"ok"}` {
		t.Fatalf("healthz: status %d body %s", recH.Code, recH.Body.String())
	}

	// (2) 首装向导 → admin 会话。
	cookies := coreWizard(t, asm)

	// (3) 目录资源登记:登记前目录必须真实存在(写前观察)。
	missing := doCore(t, h, http.MethodPost, "/api/v1/roots",
		`{"name":"missing","path":"/nonexistent-root-dir"}`, cookies)
	requireCoreCode(t, missing, http.StatusNotFound, errs.CodeNotFound)

	rootDir := filepath.Join(dir, "content")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rootUID := registerRoot(t, h, cookies, "docs", rootDir)

	// (4) 同路径重复登记 typed 拒绝。
	dup := doCore(t, h, http.MethodPost, "/api/v1/roots",
		fmt.Sprintf(`{"name":"docs2","path":%q}`, rootDir), cookies)
	requireCoreCode(t, dup, http.StatusConflict, errs.CodeAlreadyExists)

	// (5) GET /api/v1/roots 列表可见;Files roots 对 admin 可见同一 uid。
	recList := doCore(t, h, http.MethodGet, "/api/v1/roots", "", cookies)
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), rootUID) {
		t.Fatalf("roots list: status %d body %s", recList.Code, recList.Body.String())
	}
	recRoots := doCore(t, h, http.MethodGet, "/api/v1/files/roots", "", cookies)
	if recRoots.Code != http.StatusOK || !strings.Contains(recRoots.Body.String(), rootUID) {
		t.Fatalf("files roots: status %d body %s", recRoots.Code, recRoots.Body.String())
	}

	// (6) tus 上传 → 列目录 → 读回内容一致。
	content := []byte("content-core end to end payload\n")
	tusUpload(t, h, cookies, rootUID, "hello.txt", content)
	recFiles := doCore(t, h, http.MethodPost, "/api/v1/files/list",
		fmt.Sprintf(`{"rootId":%q}`, rootUID), cookies)
	if recFiles.Code != http.StatusOK || !strings.Contains(recFiles.Body.String(), "hello.txt") {
		t.Fatalf("files list: status %d body %s", recFiles.Code, recFiles.Body.String())
	}
	recRead := doCore(t, h, http.MethodPost, "/api/v1/files/read",
		fmt.Sprintf(`{"rootId":%q,"path":"hello.txt"}`, rootUID), cookies)
	if recRead.Code != http.StatusOK {
		t.Fatalf("files read: status %d body %s", recRead.Code, recRead.Body.String())
	}
	if got := recRead.Body.String(); got != string(content) {
		t.Fatalf("read-back = %q, want %q", got, string(content))
	}
	// 磁盘落点核对(写后必观察):登记目录下的发布文件真实存在。
	if _, err := os.Stat(filepath.Join(rootDir, "hello.txt")); err != nil {
		t.Fatalf("published file on disk: %v", err)
	}

	// (7) 创建普通用户(生产 reauth 票面)→ 建凭据(reauth 票面)→ 登录。
	intent := `{"type":"USER","name":"alice","role":"USER"}`
	ticket := coreReauthTicket(t, h, cookies, api.ReauthOpIdentityAccountCreate, "alice", intent)
	recUser := doCoreReauth(t, h, http.MethodPost, "/api/v1/identity/accounts", intent, cookies, ticket)
	if recUser.Code != http.StatusOK {
		t.Fatalf("create user: status %d body %s", recUser.Code, recUser.Body.String())
	}
	var created api.PrincipalView
	if err := json.Unmarshal(recUser.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.UID == "" || created.Name != "alice" {
		t.Fatalf("created user view: %+v", created)
	}
	userPassword := "alice long enough password"
	credIntent := fmt.Sprintf(`{"password":%q}`, userPassword)
	credTicket := coreReauthTicket(t, h, cookies, api.ReauthOpIdentityCredentialReset, created.UID, credIntent)
	recCred := doCoreReauth(t, h, http.MethodPost,
		"/api/v1/identity/accounts/"+created.UID+"/credential", credIntent, cookies, credTicket)
	if recCred.Code != http.StatusOK {
		t.Fatalf("establish credential: status %d body %s", recCred.Code, recCred.Body.String())
	}
	recLogin := doCore(t, h, http.MethodPost, "/api/v1/login",
		fmt.Sprintf(`{"loginName":"alice","password":%q}`, userPassword), nil)
	if recLogin.Code != http.StatusOK {
		t.Fatalf("alice login: status %d body %s", recLogin.Code, recLogin.Body.String())
	}
	alice := coreCookies(t, recLogin)

	// (8) 未授权:普通用户对已登记 root 的访问 typed 拒绝(根列表空集 +
	// 列目录 403)。
	recAliceRoots := doCore(t, h, http.MethodGet, "/api/v1/files/roots", "", alice)
	if recAliceRoots.Code != http.StatusOK || strings.Contains(recAliceRoots.Body.String(), rootUID) {
		t.Fatalf("alice roots before grant: status %d body %s", recAliceRoots.Code, recAliceRoots.Body.String())
	}
	recAliceList := doCore(t, h, http.MethodPost, "/api/v1/files/list",
		fmt.Sprintf(`{"rootId":%q}`, rootUID), alice)
	requireCoreCode(t, recAliceList, http.StatusForbidden, errs.CodePermissionDenied)

	// (9) root registry 授权 → alice 可列/可读。
	recGrant := doCore(t, h, http.MethodPost, "/api/v1/roots/"+rootUID+"/grants",
		fmt.Sprintf(`{"subject":%q}`, created.UID), cookies)
	if recGrant.Code != http.StatusCreated {
		t.Fatalf("grant: status %d body %s", recGrant.Code, recGrant.Body.String())
	}
	recAliceList2 := doCore(t, h, http.MethodPost, "/api/v1/files/list",
		fmt.Sprintf(`{"rootId":%q}`, rootUID), alice)
	if recAliceList2.Code != http.StatusOK || !strings.Contains(recAliceList2.Body.String(), "hello.txt") {
		t.Fatalf("alice list after grant: status %d body %s", recAliceList2.Code, recAliceList2.Body.String())
	}
	recAliceRead := doCore(t, h, http.MethodPost, "/api/v1/files/read",
		fmt.Sprintf(`{"rootId":%q,"path":"hello.txt"}`, rootUID), alice)
	if recAliceRead.Code != http.StatusOK || recAliceRead.Body.String() != string(content) {
		t.Fatalf("alice read after grant: status %d body %q", recAliceRead.Code, recAliceRead.Body.String())
	}

	// (10) 解除登记 fail-closed:授权残留 → typed DEPENDENCY_BLOCKED,数据
	// 不被级联。
	recDereg := doCore(t, h, http.MethodDelete, "/api/v1/roots/"+rootUID, "", cookies)
	requireCoreCode(t, recDereg, http.StatusConflict, errs.CodeDependencyBlocked)
	if _, err := os.Stat(filepath.Join(rootDir, "hello.txt")); err != nil {
		t.Fatalf("disk content must survive the refused deregistration: %v", err)
	}
	// 撤权后解除登记成功:绑定行删除、磁盘目录原样保留。
	recRevoke := doCore(t, h, http.MethodDelete, "/api/v1/roots/"+rootUID+"/grants/"+created.UID, "", cookies)
	if recRevoke.Code != http.StatusNoContent {
		t.Fatalf("revoke: status %d body %s", recRevoke.Code, recRevoke.Body.String())
	}
	recDereg2 := doCore(t, h, http.MethodDelete, "/api/v1/roots/"+rootUID, "", cookies)
	if recDereg2.Code != http.StatusNoContent {
		t.Fatalf("deregister: status %d body %s", recDereg2.Code, recDereg2.Body.String())
	}
	if _, err := os.Stat(filepath.Join(rootDir, "hello.txt")); err != nil {
		t.Fatalf("disk content must survive deregistration: %v", err)
	}
	if _, err := storage.GetBinding(context.Background(), asm.db, rootUID); err == nil ||
		!errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding row after deregistration: %v (want typed NOT_FOUND)", err)
	}
}

// TestContentCoreCapabilities 钉 capabilities 面:manager 恒缺席;缺省装配
// 的 backup 族如实缺席;内容面模块 installed。
func TestContentCoreCapabilities(t *testing.T) {
	asm, _ := assembleCore(t)
	h := asm.Handler
	cookies := coreWizard(t, asm)

	rec := doCore(t, h, http.MethodGet, "/api/v1/capabilities", "", cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities: status %d body %s", rec.Code, rec.Body.String())
	}
	var view struct {
		Modules []api.CapabilityModule `json:"modules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	byID := map[string]api.CapabilityModule{}
	for _, m := range view.Modules {
		byID[m.ID] = m
	}
	for _, id := range []string{"files", "photos", "media", "sync", "backup", "snapshots",
		"external-backup", "search", "notify", "manager"} {
		if _, ok := byID[id]; !ok {
			t.Fatalf("module %s missing from %v", id, view.Modules)
		}
	}
	// Phase 1 钉死:manager 恒 installed/enabled/available=false(Phase 2
	// 接 Manager 探测后翻)。
	m := byID["manager"]
	if m.Installed || m.Enabled || m.Available {
		t.Fatalf("manager module = %+v, want the honest Phase 1 absence", m)
	}
	// 缺省装配(未配备份仓库)的 backup 族:installed=false(路由未挂)。
	for _, id := range []string{"backup", "snapshots", "external-backup"} {
		if byID[id].Installed {
			t.Fatalf("module %s installed without backup wiring", id)
		}
	}
	// 内容面模块 installed。
	for _, id := range []string{"files", "photos", "media", "sync", "search"} {
		if !byID[id].Installed {
			t.Fatalf("module %s must be installed in the content core", id)
		}
	}
	// 未登录 401。
	requireCoreCode(t, doCore(t, h, http.MethodGet, "/api/v1/capabilities", "", nil),
		http.StatusUnauthorized, errs.CodeUnauthorized)
}
