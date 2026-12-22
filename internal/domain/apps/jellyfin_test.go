package apps

// jellyfin_test.go — 首个官方集成的形状钉测(恒跑,无 docker 依赖):
// 安装落库/盘面形状、通用路径对 Official 持续拒绝、专用链(启停/升级/
// 卸载/删数据)与失败语义。数据面探针用 httptest 说话者按策展契约作答;
// 真引擎 + 真 Jellyfin 的全链竖切在 jellyfin_vertical_test.go。
//
// "不建 SDK"的结构性事实在本文件落成一个可回查的钉测:官方集成安装后
// catalog 源仍然为空——集成不注册目录源(OriginSystem 接缝处置,见
// jellyfin.go 头注),没有通用集成注册表可被"登记"。

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/integrations/jellyfin"
	"naslo/internal/errs"
)

// mustInstallJellyfin 装一个官方集成应用,失败即测试死亡。media 是 §5.5
// 的逐 SF 只读挂载声明(可空)。
func (h *harness) mustInstallJellyfin(name string, hostPort int, user string, media ...jellyfin.MediaMount) App {
	h.t.Helper()
	app, err := h.svc.InstallJellyfin(context.Background(),
		JellyfinInstallSpec{Name: name, HostPort: hostPort, User: user, MediaMounts: media})
	if err != nil {
		h.t.Fatalf("install jellyfin %s: %v", name, err)
	}
	return app
}

// healthyAppServer is a local speaker of the curated health contract (the
// data-plane probe is proven here without docker; the real app answers the
// same words in the vertical test).
func healthyAppServer(t *testing.T, body string, code int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestInstallJellyfinPersistsOfficialRecord(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	media := filepath.Join(t.TempDir(), "library")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}

	app := h.mustInstallJellyfin("Jellyfin", 18235, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})

	// 产品记录:kind=Official、Active、compose 面与数据面都在托管布局。
	if app.Kind != KindOfficial || app.Status != StatusActive {
		t.Fatalf("app = %+v", app)
	}
	if app.ComposePath != filepath.Join(h.composeRoot, app.UID, "compose.yaml") {
		t.Fatalf("compose path = %q, want the managed layout", app.ComposePath)
	}
	if app.CustomDataDir || app.DataDir != filepath.Join(h.dataRoot, app.UID) {
		t.Fatalf("data dir = %q (custom=%v), want the default layout", app.DataDir, app.CustomDataDir)
	}
	list, err := h.svc.ListApps(ctx)
	if err != nil || len(list) != 1 || list[0].UID != app.UID {
		t.Fatalf("list apps = %+v err=%v", list, err)
	}

	// 盘面:策展声明逐字节在场(镜像/插值端口/存储映射),指纹 = 原文哈希。
	placed, err := os.ReadFile(app.ComposePath)
	if err != nil {
		t.Fatalf("read placed compose: %v", err)
	}
	for _, want := range []string{
		"image: " + jellyfin.Image,
		// naslo-6xx.7(选 C):发布只绑 127.0.0.1 = nasd 私有通路。
		`"127.0.0.1:${JELLYFIN_PORT}:8096"`,
		`"` + filepath.Join(app.DataDir, "config") + `:/config"`,
		`"` + filepath.Join(app.DataDir, "cache") + `:/cache"`,
		// §5.5 逐 SF 挂载:宿主原目录按稳定 ID 挂进容器(只读)。
		`"` + media + `:/naslo/media/sf_movies:ro"`,
	} {
		if !strings.Contains(string(placed), want) {
			t.Fatalf("placed compose missing %q:\n%s", want, placed)
		}
	}
	if app.ComposeFingerprint != sha256Hex(string(placed)) {
		t.Fatalf("baseline fingerprint is not the placed declaration's hash")
	}
	env, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	if string(env) != "JELLYFIN_PORT='18235'\nJELLYFIN_USER='1000:1000'\n" {
		t.Fatalf(".env bytes = %q", env)
	}
	// 存储映射的落地面:config/cache 子目录在场(bind 源先于引擎存在)。
	for _, sub := range []string{"config", "cache"} {
		if info, err := os.Stat(filepath.Join(app.DataDir, sub)); err != nil || !info.IsDir() {
			t.Fatalf("mapping dir %s not observable: %v", sub, err)
		}
	}

	// 集成不注册 catalog 源:目录仍然空(OriginSystem 接缝处置的钉测)。
	cat, err := NewCatalog(CatalogDeps{Service: h.svc})
	if err != nil {
		t.Fatalf("new catalog: %v", err)
	}
	sources, err := cat.ListSources(ctx)
	if err != nil || len(sources) != 0 {
		t.Fatalf("catalog sources after integrated install = %+v err=%v, want none", sources, err)
	}
}

// 通用路径对 Official 持续拒绝(专用动词是唯一入口),而漂移面对官方
// 集成的 compose 面原样适用(用户改配置 = 呈现事实,QNA F11)。
func TestGenericPathsStayRefusedForJellyfin(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstallJellyfin("Jellyfin", 18236, "1000:1000")

	if _, err := h.svc.Start(ctx, app.UID); !errs.Is(err, errs.CodeNotImplemented) {
		t.Fatalf("generic start = %v, want NOT_IMPLEMENTED", err)
	}
	if _, err := h.svc.Stop(ctx, app.UID); !errs.Is(err, errs.CodeNotImplemented) {
		t.Fatalf("generic stop = %v, want NOT_IMPLEMENTED", err)
	}
	if _, err := h.svc.ObserveRuntime(ctx, app.UID); !errs.Is(err, errs.CodeNotImplemented) {
		t.Fatalf("generic observe = %v, want NOT_IMPLEMENTED", err)
	}
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); !errs.Is(err, errs.CodeNotImplemented) {
		t.Fatalf("generic uninstall = %v, want NOT_IMPLEMENTED", err)
	}

	// 漂移面:外部改动呈现 Changed,确认基线后 Clean(不回写,不自动恢复)。
	writeFile(t, app.ComposePath, "services: {}\n")
	drift, err := h.svc.ObserveCompose(ctx, app.UID)
	if err != nil || drift.State != DriftChanged {
		t.Fatalf("external drift = %+v err=%v, want Changed", drift, err)
	}
	if _, err := h.svc.AcknowledgeCompose(ctx, app.UID, app.EntityVersion, false); err != nil {
		t.Fatalf("acknowledge: %v", err)
	}
	if drift, err = h.svc.ObserveCompose(ctx, app.UID); err != nil || drift.State != DriftClean {
		t.Fatalf("post-ack drift = %+v err=%v, want Clean", drift, err)
	}
}

// 专用链全形(假回执):启动 → 升级(place→CAS→收敛;版本冲突不部分生效;
// 中断语义 = 漂移 Changed)→ 停止 → 卸载(盘面零触碰)→ 删数据(既有
// 动词对 Official 原样适用)。数据面探针按策展契约对本地说话者直连。
func TestJellyfinDedicatedChainWithFakeRuntime(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	media1 := filepath.Join(t.TempDir(), "media-1")
	media2 := filepath.Join(t.TempDir(), "media-2")
	for _, m := range []string{media1, media2} {
		if err := os.MkdirAll(m, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", m, err)
		}
	}
	rt := h.installOkDownRuntime()

	app := h.mustInstallJellyfin("Jellyfin", 18237, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media1})

	// 数据面直连:探针对按契约作答的实例返回 nil;对启动期体词如实拒绝。
	healthy := healthyAppServer(t, "Healthy", http.StatusOK)
	if err := jellyfin.CheckHealth(ctx, healthy.Client(), healthy.URL); err != nil {
		t.Fatalf("probe healthy speaker: %v", err)
	}
	loading := healthyAppServer(t, "Degraded", http.StatusOK)
	if err := jellyfin.CheckHealth(ctx, loading.Client(), loading.URL); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("probe starting speaker = %v, want DEPENDENCY_BLOCKED", err)
	}

	// 启动:三值回执如实,专用动词不落运行状态。
	rec, err := h.svc.StartJellyfin(ctx, app.UID)
	if err != nil || !rec.Known || rec.Command != "up" {
		t.Fatalf("start = %+v err=%v", rec, err)
	}
	obs, err := h.svc.ObserveJellyfin(ctx, app.UID)
	if err != nil || !obs.Known || obs.Command != "ps" {
		t.Fatalf("observe = %+v err=%v", obs, err)
	}

	// 升级:用户事实重声明(端口+媒体挂载),策展事实由代码携带。
	updated, upRec, err := h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: 18238, User: "1000:1000",
			MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media2}}})
	if err != nil || !upRec.Known {
		t.Fatalf("upgrade = %+v err=%v", upRec, err)
	}
	if updated.EntityVersion != app.EntityVersion+1 {
		t.Fatalf("upgrade version = %d, want +1", updated.EntityVersion)
	}
	placed, err := os.ReadFile(updated.ComposePath)
	if err != nil {
		t.Fatalf("read upgraded compose: %v", err)
	}
	if !strings.Contains(string(placed), media2) || strings.Contains(string(placed), media1) {
		t.Fatalf("upgraded compose did not re-declare the media mapping:\n%s", placed)
	}
	env, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil || string(env) != "JELLYFIN_PORT='18238'\nJELLYFIN_USER='1000:1000'\n" {
		t.Fatalf("upgraded .env = %q err=%v", env, err)
	}
	if drift, derr := h.svc.ObserveCompose(ctx, app.UID); derr != nil || drift.State != DriftClean {
		t.Fatalf("post-upgrade drift = %+v err=%v, want Clean", drift, derr)
	}

	// 版本冲突:旧 expectedVersion typed 拒;事前版本锚(naslo-doa37)使
	// 拒绝发生在任何盘面写之前——compose 与 .env 字节逐字节不变,记录
	// 不部分生效(版本/指纹留在上一立场),漂移面仍 Clean。(place 后
	// CAS 前死 = 漂移 Changed 的中断语义不变:那是读-执行窗口内的事故,
	// 由事后 CAS 兜底;本腿是事前拒绝,零写入,两腿由此可区分。)
	media3 := filepath.Join(t.TempDir(), "media-3")
	if err := os.MkdirAll(media3, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", media3, err)
	}
	staleFp := updated.ComposeFingerprint
	composeBefore, err := os.ReadFile(app.ComposePath)
	if err != nil {
		t.Fatalf("read compose before stale upgrade: %v", err)
	}
	envBefore, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil {
		t.Fatalf("read .env before stale upgrade: %v", err)
	}
	_, _, err = h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion, // 过期版本
		JellyfinUpgradeSpec{HostPort: 18239, User: "1000:1000",
			MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media3}}})
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale upgrade = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	composeAfter, err := os.ReadFile(app.ComposePath)
	if err != nil || string(composeAfter) != string(composeBefore) {
		t.Fatalf("refused upgrade touched the declaration (err=%v)", err)
	}
	envAfter, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil || string(envAfter) != string(envBefore) {
		t.Fatalf("refused upgrade touched the .env (err=%v)", err)
	}
	cur, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || cur.EntityVersion != updated.EntityVersion || cur.ComposeFingerprint != staleFp {
		t.Fatalf("record moved on refused upgrade: %+v gerr=%v", cur, gerr)
	}
	if drift, derr := h.svc.ObserveCompose(ctx, app.UID); derr != nil || drift.State != DriftClean {
		t.Fatalf("post-refusal drift = %+v err=%v, want Clean (refusal precedes place)", drift, derr)
	}

	// 卸载:先证拆除、CAS 墓碑;盘面零触碰(声明与数据原样保留)。
	uninstalled, err := h.svc.UninstallJellyfin(ctx, app.UID, cur.EntityVersion)
	if err != nil || uninstalled.Status != StatusUninstalled {
		t.Fatalf("uninstall = %+v err=%v", uninstalled, err)
	}
	if len(rt.calls) == 0 || rt.calls[len(rt.calls)-1] != "down:"+app.UID {
		t.Fatalf("runtime calls = %v, want a final down", rt.calls)
	}
	if _, err := os.Stat(uninstalled.ComposePath); err != nil {
		t.Fatalf("compose declaration did not survive uninstall: %v", err)
	}
	if _, err := os.Stat(uninstalled.DataDir); err != nil {
		t.Fatalf("data dir did not survive uninstall: %v", err)
	}

	// 删数据:单独确认后销毁(既有 DeleteData 对 Official 原样适用)。
	destroyed, err := h.svc.DeleteData(ctx, app.UID, uninstalled.EntityVersion, true)
	if err != nil {
		t.Fatalf("delete data: %v", err)
	}
	if destroyed.App.DataDestroyedAt.IsZero() {
		t.Fatalf("data_destroyed_at not recorded")
	}
	if _, serr := os.Stat(uninstalled.DataDir); !errors.Is(serr, fs.ErrNotExist) {
		t.Fatalf("data dir still present after confirmed deletion (stat err=%v)", serr)
	}

	// 卸载后的生命周期动词:DEPENDENCY_BLOCKED(不服务已停止管理的应用)。
	_, err = h.svc.StartJellyfin(ctx, app.UID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("start after uninstall = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// naslo-2uf ②(用户裁决:typed 拒绝)预检钉测:§5.5 媒体挂载的宿主源
// 必须已存在且为目录——缺席 NOT_FOUND、是文件 SCHEMA_INVALID、是目录过;
// 语义照域既有路径纪律(指向目录的符号链接过、悬空链接按缺席拒);
// Install 与 Upgrade 的拒绝都发生在任何渲染/盘面步骤之前——被拒安装
// 零盘面制品,被拒升级的声明与 .env 字节原样、基线未动(漂移仍 Clean,
// 区别于 place 后才拒的版本冲突腿)。
func TestJellyfinMediaMountsPrecheck(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	base := t.TempDir()
	missing := filepath.Join(base, "absent-media")
	dir := filepath.Join(base, "real-media")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	file := filepath.Join(base, "plain-file")
	if err := os.WriteFile(file, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	linkToDir := filepath.Join(base, "link-to-dir")
	if err := os.Symlink(dir, linkToDir); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	dangling := filepath.Join(base, "dangling-link")
	if err := os.Symlink(filepath.Join(base, "never-existed"), dangling); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	install := func(name, hostPath string) error {
		_, err := h.svc.InstallJellyfin(ctx, JellyfinInstallSpec{Name: name, HostPort: 8096,
			User:        "1000:1000",
			MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: hostPath}}})
		return err
	}

	if err := install("Jellyfin", missing); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent host path = %v, want NOT_FOUND", err)
	}
	if err := install("Jellyfin", dangling); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("dangling-symlink host path = %v, want NOT_FOUND (os.Stat follows links)", err)
	}
	if err := install("Jellyfin", file); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("file host path = %v, want SCHEMA_INVALID", err)
	}
	// 形状前提:非绝对路径 SCHEMA_INVALID(app.go 既有形状门复用;绝不对
	// CWD 相关的相对路径 stat,拒绝码与进程工作目录无关)。
	if err := install("Jellyfin", "relative/media"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative host path = %v, want SCHEMA_INVALID", err)
	}
	// 被拒安装零盘面制品(预检在任何盘面步骤之前;布局根惰性创建,
	// 不存在 = 同样干净)。
	for _, root := range []string{h.composeRoot, h.dataRoot} {
		entries, err := os.ReadDir(root)
		if err != nil && !os.IsNotExist(err) {
			t.Fatalf("read %s: %v", root, err)
		}
		if err == nil && len(entries) != 0 {
			t.Fatalf("refused installs left artifacts in %s: %+v", root, entries)
		}
	}
	// 是目录过(直接目录与指向目录的符号链接同判;成功安装占用名字,
	// 各给专名)。
	if err := install("Jellyfin-dir", dir); err != nil {
		t.Fatalf("directory host path refused: %v", err)
	}
	if err := install("Jellyfin-link", linkToDir); err != nil {
		t.Fatalf("symlink-to-directory host path refused: %v", err)
	}

	// 升级腿:同款预检,拒绝发生在 place 之前——声明与 .env 字节原样,
	// 基线未动(漂移仍 Clean;版本错配腿经事前版本锚同样零写入,
	// naslo-doa37)。
	rt := h.installOkDownRuntime()
	_ = rt
	app := h.mustInstallJellyfin("Jellyfin", 18242, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: dir})
	before, err := os.ReadFile(app.ComposePath)
	if err != nil {
		t.Fatalf("read compose: %v", err)
	}
	envBefore, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil {
		t.Fatalf("read env: %v", err)
	}
	_, _, err = h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: 18243, User: "1000:1000",
			MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: missing}}})
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("upgrade with absent host path = %v, want NOT_FOUND", err)
	}
	after, err := os.ReadFile(app.ComposePath)
	if err != nil || string(after) != string(before) {
		t.Fatalf("refused upgrade touched the declaration (err=%v)", err)
	}
	envAfter, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil || string(envAfter) != string(envBefore) {
		t.Fatalf("refused upgrade touched the .env (err=%v)", err)
	}
	cur, err := h.svc.GetApp(ctx, app.UID)
	if err != nil || cur.EntityVersion != app.EntityVersion {
		t.Fatalf("record moved on refused upgrade: %+v err=%v", cur, err)
	}
	if drift, derr := h.svc.ObserveCompose(ctx, app.UID); derr != nil || drift.State != DriftClean {
		t.Fatalf("post-refusal drift = %+v err=%v, want Clean (refusal precedes place)", drift, derr)
	}
}

// 拒绝面:输入形状、重复名、拿错动词类、nil Runtime fail-closed(升级
// 无副作用)、不可证拆除(行保持 Active)。
func TestJellyfinRefusals(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	media := filepath.Join(t.TempDir(), "m")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	if _, err := h.svc.InstallJellyfin(ctx, JellyfinInstallSpec{Name: "  ", HostPort: 8096, User: "1000:1000"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty name = %v", err)
	}
	if _, err := h.svc.InstallJellyfin(ctx, JellyfinInstallSpec{Name: "jf", HostPort: 0, User: "1000:1000"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("port 0 = %v", err)
	}
	if _, err := h.svc.InstallJellyfin(ctx, JellyfinInstallSpec{Name: "jf", HostPort: 70000, User: "1000:1000"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("port 70000 = %v", err)
	}
	if _, err := h.svc.InstallJellyfin(ctx, JellyfinInstallSpec{Name: "jf", HostPort: 8096, User: "1000:1000",
		MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: "relative/media"}}}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative media host path = %v", err)
	}
	if _, err := h.svc.InstallJellyfin(ctx, JellyfinInstallSpec{Name: "jf", HostPort: 8096, User: "1000:1000",
		MediaMounts: []jellyfin.MediaMount{
			{SharedFolderID: "sf_x", HostPath: media},
			{SharedFolderID: "sf_x", HostPath: media},
		}}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("duplicate shared folder mount = %v", err)
	}
	if _, err := h.svc.InstallJellyfin(ctx, JellyfinInstallSpec{Name: "jf", HostPort: 8096, User: "1000:1000",
		MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "../etc", HostPath: media}}}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("path-traversal shared folder id = %v", err)
	}
	if _, err := h.svc.InstallJellyfin(ctx, JellyfinInstallSpec{Name: "jf", HostPort: 8096}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("missing user = %v", err)
	}
	if _, err := h.svc.InstallJellyfin(ctx, JellyfinInstallSpec{Name: "jf", HostPort: 8096, User: "jellyfin"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("named user = %v", err)
	}

	app := h.mustInstallJellyfin("Jellyfin", 18240, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	if _, err := h.svc.InstallJellyfin(ctx, JellyfinInstallSpec{Name: "Jellyfin", HostPort: 8096, User: "1000:1000"}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate name = %v, want ALREADY_EXISTS", err)
	}
	// 失败安装的补偿:被拒安装不留制品(托管目录只剩第一份)。
	composeEntries, err := os.ReadDir(h.composeRoot)
	if err != nil || len(composeEntries) != 1 {
		t.Fatalf("compose root after refused install = %d entries err=%v, want 1", len(composeEntries), err)
	}
	dataEntries, err := os.ReadDir(h.dataRoot)
	if err != nil || len(dataEntries) != 1 {
		t.Fatalf("data root after refused install = %d entries err=%v, want 1", len(dataEntries), err)
	}

	// 拿错动词类:专用动词拒绝 Generic 应用。
	generic := h.mustInstall("plain-generic", "services: {}\n")
	if _, err := h.svc.StartJellyfin(ctx, generic.UID); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("start jellyfin on generic = %v, want SCHEMA_INVALID", err)
	}
	if _, _, err := h.svc.UpgradeJellyfin(ctx, generic.UID, generic.EntityVersion, JellyfinUpgradeSpec{HostPort: 1, User: "1000:1000"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("upgrade jellyfin on generic = %v, want SCHEMA_INVALID", err)
	}
	if _, err := h.svc.UninstallJellyfin(ctx, generic.UID, generic.EntityVersion); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("uninstall jellyfin on generic = %v, want SCHEMA_INVALID", err)
	}
	if _, err := h.svc.StartJellyfin(ctx, "app-absent"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("start on missing app = %v, want NOT_FOUND", err)
	}

	// nil Runtime:升级在任何盘面步骤之前拒绝,声明与 .env 原样。
	before, err := os.ReadFile(app.ComposePath)
	if err != nil {
		t.Fatalf("read compose: %v", err)
	}
	_, _, err = h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion, JellyfinUpgradeSpec{HostPort: 18241, User: "1000:1000"})
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("upgrade without runtime = %v, want DEPENDENCY_BLOCKED", err)
	}
	after, err := os.ReadFile(app.ComposePath)
	if err != nil || string(after) != string(before) {
		t.Fatalf("refused upgrade touched the declaration (err=%v)", err)
	}
	if _, err := h.svc.UninstallJellyfin(ctx, app.UID, app.EntityVersion); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("uninstall without runtime = %v, want DEPENDENCY_BLOCKED", err)
	}

	// 不可证拆除:OPERATION_UNCERTAIN,行保持 Active(绝不把结果不明
	// 写成已卸载,原则 4)。
	h.installRuntime(&fakeRuntime{
		up:   func(appID string) RuntimeReceipt { return okReceipt("up", appID) },
		down: func(appID string) RuntimeReceipt { return unknownReceipt("down", appID) },
		ps:   func(appID string) RuntimeReceipt { return okReceipt("ps", appID) },
	})
	if _, err := h.svc.UninstallJellyfin(ctx, app.UID, app.EntityVersion); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("uninstall with unprovable down = %v, want OPERATION_UNCERTAIN", err)
	}
	cur, err := h.svc.GetApp(ctx, app.UID)
	if err != nil || cur.Status != StatusActive {
		t.Fatalf("app moved on unprovable uninstall: %+v err=%v", cur, err)
	}
}
