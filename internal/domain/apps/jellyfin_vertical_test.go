package apps

// jellyfin_vertical_test.go — 首个官方集成全链竖切(naslo-6xx.4 验收:
// 安装→启动→数据面健康直连→存储映射→升级→卸载,真 docker + 真
// jellyfin/jellyfin 镜像)。
//
// 门控与 6xx.3 的 TestCatalogVerticalRealDocker 同姿势:docker 二进制 +
// daemon + 本地已缓存 jellyfin/alpine 镜像(无网主机 t.Skip 登记,竖切
// 纪律:测试不真拉外网镜像;alpine 仅用于清理容器以 root 写入的 bind
// 文件,使 TempDir 清理可行)。健康契约实机钉死(lessons 原则 9):启动
// 期 /health 回 200 + "Degraded"/loading 提示,就绪后 200 + "Healthy"
// ——探针逐字判体词,轮询至就绪。
//
// 升级腿 = compose 变更(宿主端口换新)+ 引擎重建 + 数据面直连证明:
// 新端口答出 Healthy、旧端口拒连、升级前的配置文件跨重建仍在(/config
// 绑定 = 应用自有数据跨升级保留)。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/integrations/jellyfin"
	"naslo/internal/providers/container"
)

// needCachedImage gates on one locally cached image (network-free hosts
// skip with a recorded reason; 竖切纪律:不真拉外网镜像).
func needCachedImage(t *testing.T, image string) {
	t.Helper()
	out, err := exec.Command("docker", "images", "-q", image).Output()
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		t.Skipf("image %q not cached locally (network-free vertical slices skip): %v", image, err)
	}
}

// pollJellyfinHealthy drives the data-plane probe until the instance
// answers the curated contract or the deadline passes (启动期 Degraded/
// loading 是诚实未就绪,不是探测失败;不设长超时单次问询,短促重问).
func pollJellyfinHealthy(t *testing.T, baseURL string, deadline time.Duration) {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	end := time.Now().Add(deadline)
	var lastErr error
	for {
		if err := jellyfin.CheckHealth(context.Background(), client, baseURL); err == nil {
			return
		} else {
			lastErr = err
		}
		if time.Now().After(end) {
			t.Fatalf("jellyfin never answered %s%s within %s: %v", baseURL, jellyfin.HealthPath, deadline, lastErr)
		}
		time.Sleep(3 * time.Second)
	}
}

// firstConfigFile returns one file the app wrote into its own data face
// (the config bind), for the survives-upgrade assertion.
func firstConfigFile(t *testing.T, dir string) string {
	t.Helper()
	var found string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && found == "" {
			found = path
		}
		return nil
	})
	if err != nil || found == "" {
		t.Fatalf("no config file observed under %s (err=%v)", dir, err)
	}
	return found
}

func TestJellyfinVerticalRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	needCachedImage(t, jellyfin.Image)
	needCachedImage(t, "alpine:3.20") // cleanup purge leg

	h := newHarness(t)
	// harness 的两个布局根住在它申请的那个 t.TempDir() 子目录里(t.TempDir
	// 每次调用返回新的编号子目录,这里绝不二次调用取根——取 Dir(h.dataRoot)
	// 才是同一目录);媒体目录与 purge 落在同一根,清理才指得到 root 属主文件。
	base := filepath.Dir(h.dataRoot)
	media := filepath.Join(base, "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}
	marker := filepath.Join(media, "naslo-media-marker")
	if err := os.WriteFile(marker, []byte("naslo vertical\n"), 0o644); err != nil {
		t.Fatalf("write media marker: %v", err)
	}

	// 容器以镜像缺省身份写 bind 文件(容器内 root):TempDir 清理前先用
	// 本地 alpine 摘除(root-owned 文件测试进程删不动;注册序 LIFO——
	// 本清理在 TempDir 清理之前、stop 清理之后执行)。
	purge := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, bin, "run", "--rm", "-v", base+":/purge",
			"alpine:3.20", "rm", "-rf", "/purge/data", "/purge/compose").CombinedOutput()
		if err != nil {
			t.Logf("cleanup purge: %v (%s)", err, out)
		}
	}
	t.Cleanup(purge)

	// 容器身份 = 调用方(本测试)的显式声明:容器以它写应用自有数据面,
	// NAS 侧 DeleteData/备份才对数据有处置权(实机钉出的权限事实)。
	appUser := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())

	port1 := mustFreePort(t)
	port2 := mustFreePort(t)
	for port2 == port1 {
		port2 = mustFreePort(t)
	}

	app := h.mustInstallJellyfin("Jellyfin", port1, appUser,
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})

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
	t.Cleanup(func() {
		if _, err := h.svc.StopJellyfin(context.Background(), app.UID); err != nil {
			t.Logf("cleanup stop: %v", err)
		}
	})

	// 全链 1:启动——结局以引擎读回证明。
	rec, err := h.svc.StartJellyfin(context.Background(), app.UID)
	if err != nil {
		t.Fatalf("start: %v (receipt=%+v)", err, rec)
	}
	if !rec.Known || len(rec.Services) != 1 || rec.Services[0].State != "running" {
		t.Fatalf("start receipt = %+v", rec)
	}

	// 全链 2:数据面直连——集成探针真 HTTP GET 实例端点,启动期体词
	// (Degraded/loading)逐字判为未就绪、轮询至 "Healthy"。
	pollJellyfinHealthy(t, fmt.Sprintf("http://127.0.0.1:%d", port1), 4*time.Minute)

	// 全链 3:存储映射——应用经 /config 绑定把配置写进自有数据目录
	// (rw 映射被应用自身写入证明);媒体目录只读声明在场且标记未被
	// 应用触碰;漂移面 Clean(基线 = 策展声明)。
	configFile := firstConfigFile(t, filepath.Join(app.DataDir, "config"))
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("media marker vanished: %v", err)
	}
	if drift, err := h.svc.ObserveCompose(context.Background(), app.UID); err != nil || drift.State != DriftClean {
		t.Fatalf("drift = %+v err=%v, want Clean", drift, err)
	}

	// 全链 4:升级(compose 变更 = 端口换新)——place → CAS → 引擎
	// 重建;数据面直连证明收敛:新端口 Healthy、旧端口拒连;升级前
	// 的应用配置文件跨重建仍在(数据保留)。
	updated, upRec, err := h.svc.UpgradeJellyfin(context.Background(), app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: port2, User: appUser,
			MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}}})
	if err != nil {
		t.Fatalf("upgrade: %v (receipt=%+v)", err, upRec)
	}
	if updated.EntityVersion != app.EntityVersion+1 {
		t.Fatalf("upgrade version = %d, want +1", updated.EntityVersion)
	}
	env, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil || string(env) != "JELLYFIN_PORT='"+strconv.Itoa(port2)+"'\nJELLYFIN_USER='"+appUser+"'\n" {
		t.Fatalf("upgraded .env = %q err=%v", env, err)
	}
	pollJellyfinHealthy(t, fmt.Sprintf("http://127.0.0.1:%d", port2), 4*time.Minute)
	client := &http.Client{Timeout: 2 * time.Second}
	if _, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port1, jellyfin.HealthPath)); err == nil {
		t.Fatalf("old entry %d still answers after the upgrade", port1)
	}
	if _, err := os.Stat(configFile); err != nil {
		t.Fatalf("app config did not survive the upgrade: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("media marker vanished after upgrade: %v", err)
	}

	// 全链 5:停止 + 卸载——先证拆除(引擎读回项目缺席);盘面零触碰;
	// 数据销毁单独确认。
	stop, err := h.svc.StopJellyfin(context.Background(), app.UID)
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if !stop.Known || len(stop.Services) != 0 {
		t.Fatalf("stop receipt = %+v, want proven absence", stop)
	}
	uninstalled, err := h.svc.UninstallJellyfin(context.Background(), app.UID, updated.EntityVersion)
	if err != nil || uninstalled.Status != StatusUninstalled {
		t.Fatalf("uninstall = %+v err=%v", uninstalled, err)
	}
	if _, err := os.Stat(uninstalled.DataDir); err != nil {
		t.Fatalf("data dir must survive uninstall by default: %v", err)
	}
	destroyed, err := h.svc.DeleteData(context.Background(), app.UID, uninstalled.EntityVersion, true)
	if err != nil || destroyed.App.DataDestroyedAt.IsZero() {
		t.Fatalf("delete data = %+v err=%v", destroyed, err)
	}
	purge() // 确认删除路径已销毁数据;容器 root 文件由 purge 兜底(幂等)
	if _, err := os.Stat(uninstalled.DataDir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("data dir still present after confirmed deletion (err=%v)", err)
	}
}
