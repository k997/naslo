package apps

// immich_vertical_test.go — 第二个官方集成全链竖切(naslo-6xx.5 验收:
// 安装 → 启动 → 四服务栈健康 → §6.2.1 布局实机钉死 → §6.1 契约基线 →
// §6.3 实例初始化(契约探针→admin-sign-up→login→scoped api-key,写后
// 读回)→ §6.4 普通用户映射 → §6.5 用户 session 与撤销读回 → 升级 →
// 卸载;真 docker + 真 Immich v3.2.4 四服务镜像)。
//
// 门控与 jellyfin_vertical_test 同姿势:docker 二进制 + daemon + 本地
// 已缓存四个策展镜像(无网主机 t.Skip 登记,竖切纪律:测试不真拉外网
// 镜像;alpine 仅用于清理容器以 root 写入的 bind 文件)。
//
// 事实钉法(lessons 原则 9:后端行为差异实机钉死,输出逐字存证于
// t.Logf):/api/server/ping、/version、/config 的实机体词、未初始化
// 实例的 isInitialized=false、初始化后读回 true、server 首启自建的
// §6.2.1 目录、逐容器健康回执——全部以本机真栈观测为准,不凭上游文
// 档转述。上游 401 不换管理凭据重试(撤销读回腿就是 401 本身)。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/integrations/immich"
	"naslo/internal/providers/container"
)

func TestImmichVerticalRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	for _, img := range []string{immich.Image, immich.MLImage, immich.DatabaseImage} {
		needCachedImage(t, img)
	}
	// docker images -q 不认 docker.io/ 前缀(引擎可解析、查询面要剥
	// 前缀);策展常量与引擎面一致,缓存门按查询面文法剥前缀。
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

	port1, port2 := mustFreePort(t), mustFreePort(t)
	app, err := h.svc.InstallImmich(context.Background(), ImmichInstallSpec{
		Name: "Immich", HostPort: port1, DBPassword: "Vt7Qm2wX9rKs4nZe",
	})
	if err != nil {
		t.Fatalf("install immich: %v", err)
	}

	// 真引擎装配:provider 经 Runtime 接缝注入(测试侧适配器同 6xx.3;
	// 生产适配器属装配债)。compose 注册用安装落盘的托管声明文件。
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
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port1)

	// 数据面健康门轮询:server 首启要跑数据库迁移,启动期拒连/超时是
	// 诚实未就绪,短促重问。
	client := &http.Client{Timeout: 3 * time.Second}
	pollImmichHealthy(t, client, baseURL, 12*time.Minute)

	// 引擎读回:四服务栈逐容器健康(策展 redis 健康门 + 上游镜像自带
	// HEALTHCHECK 的 database/ML/server)。数据面 ping 已绿而容器
	// healthcheck 尚在 starting 是启动期的诚实事实——读回轮询至收敛,
	// 不把 starting 折算成健康。
	var byService map[string]ServiceState
	deadline := time.Now().Add(4 * time.Minute)
	for {
		rec, err := h.svc.ObserveImmich(context.Background(), app.UID)
		if err != nil || !rec.Known {
			t.Fatalf("observe = %+v err=%v", rec, err)
		}
		byService = map[string]ServiceState{}
		for _, s := range rec.Services {
			byService[s.Service] = s
			t.Logf("engine read-back: service=%q image=%q state=%q health=%q exit=%d",
				s.Service, s.Image, s.State, s.Health, s.ExitCode)
		}
		converged := true
		for _, svc := range []string{immich.ServiceServer, immich.ServiceML, immich.ServiceDatabase, immich.ServiceRedis} {
			s, ok := byService[svc]
			if !ok || s.State != "running" || s.Health != "healthy" {
				converged = false
			}
		}
		if converged {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("container healths never converged to running+healthy: %v", rec.Services)
		}
		time.Sleep(5 * time.Second)
	}

	// §6.2.1:server 首启在 /data 下自建五目录(app-private 布局由
	// Immich 管理;安装动词没预创建,实机自证)。
	for _, sub := range immich.ManagedLayout {
		fi, err := os.Stat(filepath.Join(app.DataDir, sub))
		if err != nil || !fi.IsDir() {
			t.Fatalf("managed layout subdir %s not observed after first boot: %v", sub, err)
		}
	}
	t.Logf("§6.2.1 layout observed under %s: %v", app.DataDir, immich.ManagedLayout)

	// §6.1 契约基线:实机版本 == 策展固定版本(逐字存证响应体),且
	// fail-closed 判定器接受该版本(naslo-6xx.8:兼容标记只来自契约判定,
	// 不来自健康端点成功)。
	versionBody := httpGetVerbatim(t, client, baseURL, immich.VersionPath)
	var v immich.Version
	if err := json.Unmarshal([]byte(versionBody), &v); err != nil {
		t.Fatalf("version body %q: %v", versionBody, err)
	}
	if err := immich.JudgeContract(v); err != nil {
		t.Fatalf("observed version %s refused by the contract judge: %v", v, err)
	}
	if v.String() != immich.ContractVersion {
		t.Fatalf("observed version %s != pinned contract %s", v, immich.ContractVersion)
	}
	t.Logf("§6.1 version verbatim: %s", versionBody)

	// §6.3 初始化门:新实例 isInitialized=false(体词逐字存证)。
	configBody := httpGetVerbatim(t, client, baseURL, immich.ConfigPath)
	t.Logf("§6.3 config verbatim (fresh): %s", configBody)
	cfg, err := immich.ObserveServerConfig(context.Background(), client, baseURL)
	if err != nil {
		t.Fatalf("fresh config probe: %v", err)
	}
	if cfg.IsInitialized {
		t.Fatalf("fresh instance reports isInitialized=true (body %s)", configBody)
	}

	// §6.3 初始化:admin-sign-up → login → scoped api-key。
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
	// 写后必观察:isInitialized 读回 true;scoped key 能打受控面端点
	// (key 的线上形态是 x-api-key 头——同 secret 用 Bearer 是 401,
	// 实机钉死;权限不足是 403)。
	cfg, err = immich.ObserveServerConfig(context.Background(), client, baseURL)
	if err != nil || !cfg.IsInitialized {
		t.Fatalf("post-init config = %+v err=%v, want initialized", cfg, err)
	}
	aboutCode, aboutBody := httpGetWithHeader(t, client, baseURL, "/api/server/about",
		immich.APIKeyHeaderName, secret)
	if aboutCode != http.StatusOK {
		t.Fatalf("scoped api key refused by /server/about: %d %s", aboutCode, aboutBody)
	}
	t.Logf("§6.3 scoped key accepted; about verbatim: %s", clipVerbatim(aboutBody))
	// 零凭据健康探针在初始化后照常成立(凭据隔离,§7)。
	if err := immich.CheckHealth(context.Background(), client, baseURL); err != nil {
		t.Fatalf("post-init health probe: %v", err)
	}

	// §6.4 普通用户映射:创建 → UUID 读回;§6.5 用户 session 独立、
	// 非 admin,受保护端点以自己的 token 应答。
	user, err := immich.CreateUser(context.Background(), client, baseURL, admin.AccessToken,
		immich.CreateUserInput{
			Email:        "naslo-principal-a@users.invalid",
			Password:     "Uw5Rn8Kx3tYs7mQe",
			Name:         "Principal A",
			StorageLabel: "pa1",
		})
	if err != nil || user.ID == "" || user.IsAdmin {
		t.Fatalf("create user = %+v err=%v", user, err)
	}
	t.Logf("§6.4 user mapping read-back: id=%s email=%s storageLabel=%s", user.ID, user.Email, user.StorageLabel)
	sess, err := immich.Login(context.Background(), client, baseURL,
		"naslo-principal-a@users.invalid", "Uw5Rn8Kx3tYs7mQe")
	if err != nil || sess.IsAdmin || sess.UserID != user.ID {
		t.Fatalf("user login = %+v err=%v, want own non-admin session", sess, err)
	}
	code, body := httpGetWithBearer(t, client, baseURL, "/api/users/me", sess.AccessToken)
	if code != http.StatusOK {
		t.Fatalf("user session refused by /users/me: %d %s", code, body)
	}

	// §6.5 撤销读回:logout 后同一 token 的受保护端点 401——上游 401
	// 不换任何凭据重试(凭据隔离的实证面)。
	if err := immich.Logout(context.Background(), client, baseURL, sess.AccessToken); err != nil {
		t.Fatalf("logout: %v", err)
	}
	code, body = httpGetWithBearer(t, client, baseURL, "/api/users/me", sess.AccessToken)
	if code != http.StatusUnauthorized {
		t.Fatalf("revoked session = %d %s, want 401", code, body)
	}
	t.Logf("§6.5 revoked session verbatim: HTTP %d %s", code, clipVerbatim(body))

	// 升级腿:宿主端口换新 + 引擎收敛;数据面布局跨重建保留(server 写
	// 下的 §6.2.1 目录与新端口应答同证);旧端口拒连。
	if _, _, err := h.svc.UpgradeImmich(context.Background(), app.UID, app.EntityVersion,
		ImmichUpgradeSpec{HostPort: port2, DBPassword: "Vt7Qm2wX9rKs4nZe"}); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	newURL := fmt.Sprintf("http://127.0.0.1:%d", port2)
	pollImmichHealthy(t, client, newURL, 8*time.Minute)
	if _, err := immich.ServerVersion(context.Background(), client, newURL); err != nil {
		t.Fatalf("upgraded instance on the new port: %v", err)
	}
	if err := immich.CheckHealth(context.Background(), client, baseURL); err == nil {
		t.Fatalf("old port still answering after upgrade")
	}
	if _, err := immich.Login(context.Background(), client, newURL,
		"naslo-principal-a@users.invalid", "Uw5Rn8Kx3tYs7mQe"); err != nil {
		t.Fatalf("user mapping did not survive the upgrade: %v", err)
	}

	// 卸载:先证拆除;盘面零触碰(数据目录原样,销毁另走 DeleteData)。
	uninstalled, err := h.svc.UninstallImmich(context.Background(), app.UID, app.EntityVersion+1)
	if err != nil || uninstalled.Status != StatusUninstalled {
		t.Fatalf("uninstall = %+v err=%v", uninstalled, err)
	}
	if _, err := os.Stat(app.DataDir); err != nil {
		t.Fatalf("uninstall touched the data face: %v", err)
	}
}

// pollImmichHealthy 驱动数据面探针至策展契约应答或超时(启动期未就绪
// 是诚实事实,短促重问)。
func pollImmichHealthy(t *testing.T, client *http.Client, baseURL string, deadline time.Duration) {
	t.Helper()
	end := time.Now().Add(deadline)
	var lastErr error
	for {
		if err := immich.CheckHealth(context.Background(), client, baseURL); err == nil {
			return
		} else {
			lastErr = err
		}
		if time.Now().After(end) {
			t.Fatalf("immich never answered %s%s within %s: %v", baseURL, immich.PingPath, deadline, lastErr)
		}
		time.Sleep(3 * time.Second)
	}
}

// httpGetVerbatim 取一个公开端点的响应体逐字(存证面;非 200 即死)。
func httpGetVerbatim(t *testing.T, client *http.Client, baseURL, path string) string {
	t.Helper()
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d %s", path, resp.StatusCode, raw)
	}
	return string(raw)
}

// httpGetWithBearer 取一个受保护端点的观测(Authorization: Bearer 面;
// 状态码 + 体;401 是合法观测,由调用方判定)。
func httpGetWithBearer(t *testing.T, client *http.Client, baseURL, path, token string) (int, string) {
	t.Helper()
	return httpGetWithHeader(t, client, baseURL, path, "Authorization", "Bearer "+token)
}

// httpGetWithHeader 以任意头取一个端点的观测(x-api-key 面与 Bearer 面
// 同用;401/403 是合法观测,由调用方判定)。
func httpGetWithHeader(t *testing.T, client *http.Client, baseURL, path, header, value string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(baseURL, "/")+path, nil)
	if err != nil {
		t.Fatalf("build %s: %v", path, err)
	}
	req.Header.Set(header, value)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return resp.StatusCode, string(raw)
}

// clipVerbatim clips an observed body for the log line only.
func clipVerbatim(s string) string {
	if len(s) > 256 {
		return s[:256]
	}
	return s
}
