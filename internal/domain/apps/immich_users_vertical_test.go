package apps

// immich_users_vertical_test.go — 供给恢复新端点真栈竖切(naslo-8rgi;
// 来源 naslo-c4yr 提交 9ee4bcd 遗留声明)。integrations/immich/users.go
// 的 SearchAdminUsersWithKey(GET /api/admin/users)与
// UpdateUserWithKey(PUT /api/admin/users/{id})在 httptest 契约钉测之外,
// 对固定支持版本 v3.2.4 真 Immich 四服务容器补四项实机钉死(lessons 原
// 则 9:后端行为差异实机钉死,输出逐字存证于 t.Logf):
//
//	§A 全量观测应答形状:UserAdminResponseDto 逐元素 18 属性俱在,
//	   实机 /api/spec.json 的 required 集同证;实机 operationId
//	   searchUsersAdmin 钉死。
//	§B 部分更新缺席字段不动:裸 PUT 只提交 {"name"}(password/
//	   storageLabel 缺席)→ 名字改、标签/邮箱不动、旧口令照常登录——
//	   服务端 {...dto} 展开语义的实机证据,不是文档转述。
//	§C password 即口令重置原语:重置后旧口令登录被拒、新口令可登录、
//	   session 观测回同一 user id(写后必观察,原则 1)。
//	§D deprecated PUT 在 3.2.4 实测可用:实机 spec 钉死 deprecated=true
//	   + operationId updateUserAdmin,PATCH 不在公开契约(排除面同钉),
//	   且裸 PUT 与契约面 PUT 都实答 200。
//
// 门控与 immich_vertical_test 同姿势:docker 二进制 + daemon + 本地已
// 缓存策展镜像(无网主机 t.Skip 登记,竖切纪律:测试不真拉外网镜像;
// alpine 仅用于清理容器以 root 写入的 bind 文件)。容器供给耗时逐字记
// 录于 t.Logf。reference/ 只作行为证据(只读,未复制实现)。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/integrations/immich"
	"naslo/internal/providers/container"
)

// userAdminResponseProps 是 UserAdminResponseDto 的 18 属性(固定版本
// 契约全必填;竖切按实机观测逐元素钉死,出处 integrations/immich/users.go
// 头注与 v3.2.4 OpenAPI)。
var userAdminResponseProps = []string{
	"id", "name", "email", "profileImagePath", "avatarColor", "profileChangedAt",
	"clusterGroupId", "storageLabel", "shouldChangePassword", "isAdmin",
	"createdAt", "deletedAt", "updatedAt", "oauthId",
	"quotaSizeInBytes", "quotaUsageInBytes", "status", "license",
}

func TestImmichRecoveryEndpointsVerticalRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	for _, img := range []string{immich.Image, immich.MLImage, immich.DatabaseImage} {
		needCachedImage(t, img)
	}
	needCachedImage(t, strings.TrimPrefix(immich.RedisImage, "docker.io/"))
	needCachedImage(t, "alpine:3.20") // cleanup purge leg

	h := newHarness(t)
	base := filepath.Dir(h.dataRoot)

	// 容器以镜像缺省身份(root)写 bind 文件:TempDir 清理前先摘除
	// root 属主的数据面与 compose 面(注册序:TempDir 清理之前)。
	purge := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, bin, "run", "--rm", "-v", base+":/purge",
			"alpine:3.20", "rm", "-rf", "/purge/data", "/purge/compose").CombinedOutput()
		if err != nil {
			t.Logf("cleanup purge: %v (%s)", err, out)
		}
	}
	t.Cleanup(purge)

	port1 := mustFreePort(t)
	supplyAt := time.Now()
	app, err := h.svc.InstallImmich(context.Background(), ImmichInstallSpec{
		Name: "Immich", HostPort: port1, DBPassword: "Vt7Qm2wX9rKs4nZe",
	})
	if err != nil {
		t.Fatalf("install immich: %v", err)
	}
	reg := container.NewMapRegistry()
	if err := reg.Register(container.Spec{AppID: app.UID, ComposeFile: app.ComposePath}); err != nil {
		t.Fatalf("register compose spec: %v", err)
	}
	p, err := container.New(container.Config{Bin: bin, Registry: reg})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	h.installRuntime(providerRuntime{p: p})
	// 失败路径不泄漏运行栈(注册序 LIFO:先停栈、后 purge)。
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if _, err := h.svc.StopImmich(ctx, app.UID); err != nil {
			t.Logf("cleanup stop: %v", err)
		}
	})
	if _, err := h.svc.StartImmich(context.Background(), app.UID); err != nil {
		t.Fatalf("start immich: %v", err)
	}
	t.Logf("container supply: install+start wall time %s", time.Since(supplyAt))

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port1)
	// 数据面健康门轮询:server 首启要跑数据库迁移,启动期拒连/超时是
	// 诚实未就绪,短促重问。
	client := &http.Client{Timeout: 10 * time.Second}
	pollImmichHealthy(t, client, baseURL, 12*time.Minute)
	t.Logf("container supply: first healthy data-plane answer %s after start (includes first-boot migrations)", time.Since(supplyAt))

	// 引擎读回存证:逐容器状态逐字记录(数据面已答而 ML healthcheck 尚
	// 在 starting 是启动期的诚实事实;本竖切断言只钉 server 容器运行)。
	rec, err := h.svc.ObserveImmich(context.Background(), app.UID)
	if err != nil || !rec.Known {
		t.Fatalf("observe = %+v err=%v", rec, err)
	}
	serverRunning := false
	for _, s := range rec.Services {
		t.Logf("engine read-back: service=%q image=%q state=%q health=%q exit=%d",
			s.Service, s.Image, s.State, s.Health, s.ExitCode)
		if s.Service == immich.ServiceServer && s.State == "running" {
			serverRunning = true
		}
	}
	if !serverRunning {
		t.Fatalf("server container not running while the data plane answers: %v", rec.Services)
	}

	// §6.3 初始化:admin-sign-up → login → scoped api-key(与
	// immich_vertical_test 同款;恢复端点都吃这把管理 key)。
	if err := immich.AdminSignUp(context.Background(), client, baseURL, immich.AdminSignUpInput{
		Email: "naslo-system@users.invalid", Password: "Nq4Ld8Vw2rJs6mXe", Name: "Naslo System",
	}); err != nil {
		t.Fatalf("admin sign-up: %v", err)
	}
	admin, err := immich.Login(context.Background(), client, baseURL,
		"naslo-system@users.invalid", "Nq4Ld8Vw2rJs6mXe")
	if err != nil || !admin.IsAdmin {
		t.Fatalf("admin login = %+v err=%v, want IsAdmin", admin, err)
	}
	secret, err := immich.CreateAPIKey(context.Background(), client, baseURL,
		admin.AccessToken, "naslo", immich.ManagementPermissions)
	if err != nil || secret == "" {
		t.Fatalf("create api key: secret=%q err=%v", secret, err)
	}

	// §6.4 供给形状(EnsureUser 创建腿同款):内部 email + 稳定短标签 +
	// 随机口令,scoped key(x-api-key)创建,写后读回 UUID。
	const (
		principalUID  = "0f1e2d3c-4b5a-4c6d-8e7f-0a1b2c3d4e5f"
		userEmail     = "naslo-" + principalUID + "@users.invalid"
		userLabel     = "naslo-0a1b2c3d4e5f"
		oldPassword   = "Kq7Ld8Vw2rJs6mXe"
		resetPassword = "Tt3Wn9Ry5pQs8vZu"
	)
	user, err := immich.CreateUserWithKey(context.Background(), client, baseURL, secret,
		immich.CreateUserInput{Email: userEmail, Password: oldPassword, Name: "Vertical User", StorageLabel: userLabel})
	if err != nil || user.ID == "" || user.IsAdmin {
		t.Fatalf("create user = %+v err=%v", user, err)
	}
	if user.Email != userEmail || user.StorageLabel != userLabel {
		t.Fatalf("create read-back drifted: %+v", user)
	}
	if _, err := immich.Login(context.Background(), client, baseURL, userEmail, oldPassword); err != nil {
		t.Fatalf("fresh user cannot log in with the provisioning password: %v", err)
	}

	// §A 全量观测:GET /api/admin/users 应答体逐字存证,逐元素 18 属性
	// 俱在;契约面(SearchAdminUsersWithKey)在同一次观测上按 email 精确
	// 匹配钉回。
	code, searchBody := httpGetWithHeader(t, client, baseURL, "/api/admin/users",
		immich.APIKeyHeaderName, secret)
	if code != http.StatusOK {
		t.Fatalf("GET /api/admin/users = %d %s", code, searchBody)
	}
	t.Logf("§A search verbatim: %s", searchBody)
	var elements []json.RawMessage
	if err := json.Unmarshal([]byte(searchBody), &elements); err != nil {
		t.Fatalf("search body is not a JSON array: %v (body %s)", err, clipVerbatim(searchBody))
	}
	if len(elements) < 2 {
		t.Fatalf("search answered %d elements, want at least admin + provisioned user", len(elements))
	}
	byEmail := map[string]map[string]any{}
	for i, el := range elements {
		var m map[string]any
		if err := json.Unmarshal(el, &m); err != nil {
			t.Fatalf("search element %d is not an object: %v (%s)", i, err, el)
		}
		for _, k := range userAdminResponseProps {
			if _, ok := m[k]; !ok {
				t.Fatalf("search element %d lacks UserAdminResponseDto property %q (verbatim %s)", i, k, el)
			}
		}
		email, _ := m["email"].(string)
		byEmail[email] = m
	}
	m, ok := byEmail[userEmail]
	if !ok || m["id"] != user.ID || m["isAdmin"] != false || m["storageLabel"] != userLabel {
		t.Fatalf("provisioned user not observed verbatim in the search set: %v", m)
	}
	users, err := immich.SearchAdminUsersWithKey(context.Background(), client, baseURL, secret)
	if err != nil {
		t.Fatalf("SearchAdminUsersWithKey: %v", err)
	}
	var found *immich.ImmichUser
	for i := range users {
		if users[i].Email == userEmail {
			found = &users[i]
		}
	}
	if found == nil || found.ID != user.ID || found.StorageLabel != userLabel || found.IsAdmin {
		t.Fatalf("contract-face search read-back drifted: %+v", users)
	}

	// 实机 OpenAPI 文档钉死:operationId、deprecated 标记、18 属性
	// required 集、PATCH 排除面(§A/§D 的文档侧证据,与行为侧互证)。
	specBody := httpGetRaw(t, client, baseURL, "/api/spec.json", 8<<20)
	var spec struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Required []string `json:"required"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal([]byte(specBody), &spec); err != nil {
		t.Fatalf("spec.json is not the pinned OpenAPI document shape: %v (head %s)", err, clipVerbatim(specBody))
	}
	var searchOp, putOp struct {
		OperationID string `json:"operationId"`
		Deprecated  bool   `json:"deprecated"`
	}
	if err := json.Unmarshal(spec.Paths["/admin/users"]["get"], &searchOp); err != nil {
		t.Fatalf("spec GET /admin/users unreadable: %v", err)
	}
	if searchOp.OperationID != "searchUsersAdmin" || searchOp.Deprecated {
		t.Fatalf("spec search operation drifted: %+v", searchOp)
	}
	if err := json.Unmarshal(spec.Paths["/admin/users/{id}"]["put"], &putOp); err != nil {
		t.Fatalf("spec PUT /admin/users/{id} unreadable: %v", err)
	}
	if _, patched := spec.Paths["/admin/users/{id}"]["patch"]; patched {
		t.Fatalf("spec exposes PATCH /admin/users/{id}; the v3 handler must stay outside the public contract")
	}
	required := map[string]bool{}
	for _, p := range spec.Components.Schemas["UserAdminResponseDto"].Required {
		required[p] = true
	}
	if len(required) != len(userAdminResponseProps) {
		t.Fatalf("spec UserAdminResponseDto.required = %v, want the pinned %d-property set", spec.Components.Schemas["UserAdminResponseDto"].Required, len(userAdminResponseProps))
	}
	for _, p := range userAdminResponseProps {
		if !required[p] {
			t.Fatalf("spec UserAdminResponseDto.required lacks %q: %v", p, spec.Components.Schemas["UserAdminResponseDto"].Required)
		}
	}

	// §B 部分更新缺席字段不动:裸 PUT 只提交 {"name"}(password/
	// storageLabel/email 全缺席)——名字改、其余不动、旧口令照常登录。
	renamedBody := "Vertical Rename A"
	code, putBody := httpJSONWithHeader(t, client, baseURL, http.MethodPut,
		"/api/admin/users/"+user.ID, immich.APIKeyHeaderName, secret, map[string]string{"name": renamedBody})
	if code != http.StatusOK {
		t.Fatalf("bare PUT {name} = %d %s", code, putBody)
	}
	t.Logf("§B bare-PUT verbatim answer: %s", clipVerbatim(putBody))
	var putOut map[string]any
	if err := json.Unmarshal([]byte(putBody), &putOut); err != nil {
		t.Fatalf("bare-PUT answer is not an object: %v (%s)", err, putBody)
	}
	for _, k := range userAdminResponseProps {
		if _, ok := putOut[k]; !ok {
			t.Fatalf("bare-PUT answer lacks UserAdminResponseDto property %q (verbatim %s)", k, putBody)
		}
	}
	if putOut["id"] != user.ID || putOut["name"] != renamedBody {
		t.Fatalf("bare-PUT read-back drifted: %s", putBody)
	}
	m = searchUserByEmail(t, client, baseURL, secret, userEmail)
	if m["name"] != renamedBody || m["storageLabel"] != userLabel || m["email"] != userEmail {
		t.Fatalf("bare PUT touched absent fields: %v", m)
	}
	if _, err := immich.Login(context.Background(), client, baseURL, userEmail, oldPassword); err != nil {
		t.Fatalf("password did not survive an update that omitted it: %v", err)
	}

	// §C password 即口令重置原语(契约面,EnsureUser 接管腿同款;标签
	// 缺席提交面 → 不动):旧口令失效、新口令可登录、session 回同一 id。
	updated, err := immich.UpdateUserWithKey(context.Background(), client, baseURL, secret, user.ID,
		immich.AdminUserUpdate{Password: resetPassword, Name: "Vertical Rename B", ShouldChangePassword: false})
	if err != nil || updated.ID != user.ID || updated.Email != userEmail {
		t.Fatalf("reset update = %+v err=%v", updated, err)
	}
	m = searchUserByEmail(t, client, baseURL, secret, userEmail)
	if m["name"] != "Vertical Rename B" || m["storageLabel"] != userLabel {
		t.Fatalf("reset update drifted name/label: %v", m)
	}
	if _, err := immich.Login(context.Background(), client, baseURL, userEmail, oldPassword); err == nil {
		t.Fatalf("stale password still logs in after the admin reset")
	} else {
		t.Logf("§C stale-password login refused verbatim: %v", err)
	}
	sess, err := immich.Login(context.Background(), client, baseURL, userEmail, resetPassword)
	if err != nil || sess.UserID != user.ID || sess.IsAdmin {
		t.Fatalf("post-reset login = %+v err=%v, want own session", sess, err)
	}
	sessUID, err := immich.SessionUserID(context.Background(), client, baseURL, sess.AccessToken)
	if err != nil || sessUID != user.ID {
		t.Fatalf("post-reset session observation = %q err=%v, want %q", sessUID, err, user.ID)
	}

	// §D deprecated PUT 实测可用:裸 PUT 与契约面 PUT 都实答 200(§B/§C),
	// 实机 spec 同钉 deprecated 标记——可用性与标记如实并存。
	t.Logf("§D deprecated PUT answered 200 on both faces; live spec: operationId=%q deprecated=%v patchExcluded=true",
		putOp.OperationID, putOp.Deprecated)
	if !putOp.Deprecated {
		t.Fatalf("live spec does not mark PUT /admin/users/{id} deprecated: %+v", putOp)
	}
}

// searchUserByEmail 全量观测后按内部 email 精确匹配返回其元素(词形同
// EnsureUser 的恢复探测;找不到是竖切自身的失败)。
func searchUserByEmail(t *testing.T, client *http.Client, baseURL, apiKey, email string) map[string]any {
	t.Helper()
	code, body := httpGetWithHeader(t, client, baseURL, "/api/admin/users", immich.APIKeyHeaderName, apiKey)
	if code != http.StatusOK {
		t.Fatalf("GET /api/admin/users = %d %s", code, body)
	}
	var elements []map[string]any
	if err := json.Unmarshal([]byte(body), &elements); err != nil {
		t.Fatalf("search body is not a JSON array: %v", err)
	}
	for _, m := range elements {
		if m["email"] == email {
			return m
		}
	}
	t.Fatalf("user %q vanished from the search set: %s", email, clipVerbatim(body))
	return nil
}

// httpJSONWithHeader 以任意头提交一个 JSON 体并取响应观测(x-api-key 的
// PUT 面;4xx/5xx 是合法观测,由调用方判定)。
func httpJSONWithHeader(t *testing.T, client *http.Client, baseURL, method, path, header, value string, body any) (int, string) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encode %s %s: %v", method, path, err)
	}
	req, err := http.NewRequest(method, strings.TrimRight(baseURL, "/")+path, strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("build %s %s: %v", method, path, err)
	}
	req.Header.Set(header, value)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	read, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	return resp.StatusCode, string(read)
}

// httpGetRaw 取一个端点的响应体逐字(大文档面;非 200 即死)。上限由
// 调用方声明,截断会在解码侧如实暴露,不被折叠。
func httpGetRaw(t *testing.T, client *http.Client, baseURL, path string, limit int64) string {
	t.Helper()
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d %s", path, resp.StatusCode, clipVerbatim(string(raw)))
	}
	return string(raw)
}
