package apps

// immich_test.go — Immich 官方集成的形状钉测(恒跑,无 docker 依赖):
// 多服务栈安装落库/盘面形状(四服务 compose、0600 .env、三张宿主面)、
// 专用链(启停/升级/卸载)与失败语义、External Library 重声明。数据面
// 探针用 httptest 说话者按策展契约作答;真引擎 + 真 Immich 四服务栈的
// 全链竖切在 immich_vertical_test.go。

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/integrations/immich"
	"naslo/internal/errs"
)

const testDBPassword = "aB3c9d2eaB3c9d2e"

// mustInstallImmich 装一个 Immich 官方集成应用,失败即测试死亡。
func (h *harness) mustInstallImmich(name string, hostPort int, external []immich.ExternalLibrary) App {
	h.t.Helper()
	app, err := h.svc.InstallImmich(context.Background(),
		ImmichInstallSpec{Name: name, HostPort: hostPort, DBPassword: testDBPassword, External: external})
	if err != nil {
		h.t.Fatalf("install immich %s: %v", name, err)
	}
	return app
}

func TestInstallImmichPersistsOfficialRecord(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	app := h.mustInstallImmich("Immich", 18283, nil)

	// 产品记录:kind=Official、Active、compose 面与数据面都在托管布局。
	if app.Kind != KindOfficial || app.Status != StatusActive {
		t.Fatalf("app = %+v", app)
	}
	if app.ComposePath != filepath.Join(h.composeRoot, app.UID, "compose.yaml") {
		t.Fatalf("compose path = %q, want the managed layout", app.ComposePath)
	}
	if app.DataDir != filepath.Join(h.dataRoot, app.UID) {
		t.Fatalf("data dir = %q, want the default layout", app.DataDir)
	}
	list, err := h.svc.ListApps(ctx)
	if err != nil || len(list) != 1 || list[0].UID != app.UID {
		t.Fatalf("list apps = %+v err=%v", list, err)
	}

	// 盘面:四服务栈逐字节在场(服务名是 server 内建发现默认值的一部分;
	// 端口与口令只以插值在场,口令永不进 compose 字节)。
	placed, err := os.ReadFile(app.ComposePath)
	if err != nil {
		t.Fatalf("read placed compose: %v", err)
	}
	for _, want := range []string{
		"  " + immich.ServiceServer + ":\n",
		"    image: " + immich.Image,
		"  " + immich.ServiceML + ":\n",
		"    image: " + immich.MLImage,
		"  " + immich.ServiceRedis + ":\n",
		"    image: " + immich.RedisImage,
		"  " + immich.ServiceDatabase + ":\n",
		"    image: " + immich.DatabaseImage,
		// naslo-6xx.7(选 C):发布只绑 127.0.0.1 = nasd 私有通路。
		`"127.0.0.1:${IMMICH_PORT}:2283"`,
		`DB_PASSWORD: "${IMMICH_DB_PASSWORD:?`,
		`"` + app.DataDir + `:/data"`,
		`"` + filepath.Join(app.DataDir, "database") + `:/var/lib/postgresql/data"`,
		`"` + filepath.Join(app.DataDir, "model-cache") + `:/cache"`,
	} {
		if !strings.Contains(string(placed), want) {
			t.Fatalf("placed compose missing %q:\n%s", want, placed)
		}
	}
	if strings.Contains(string(placed), testDBPassword) {
		t.Fatalf("the database credential leaked into the compose bytes")
	}
	if app.ComposeFingerprint != sha256Hex(string(placed)) {
		t.Fatalf("baseline fingerprint is not the placed declaration's hash")
	}

	// .env:插值值逐字在场;凭据面 0600(口令是凭据,不是普通参数)。
	envPath := filepath.Join(h.composeRoot, app.UID, envFileName)
	env, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	if string(env) != "IMMICH_DB_PASSWORD='"+testDBPassword+"'\nIMMICH_PORT='18283'\n" {
		t.Fatalf(".env bytes = %q", env)
	}
	info, err := os.Stat(envPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf(".env mode = %v err=%v, want 0600", info.Mode().Perm(), err)
	}

	// 宿主面:database/model-cache 在场(bind 源先于引擎存在);
	// §6.2.1 的五个布局子目录不在安装面(server 首启自建,不预创建)。
	for _, sub := range []string{"database", "model-cache"} {
		if fi, err := os.Stat(filepath.Join(app.DataDir, sub)); err != nil || !fi.IsDir() {
			t.Fatalf("mapping dir %s not observable: %v", sub, err)
		}
	}
	for _, sub := range immich.ManagedLayout {
		if _, err := os.Stat(filepath.Join(app.DataDir, sub)); !os.IsNotExist(err) {
			t.Fatalf("managed layout subdir %s pre-created by the installer (server owns it): %v", sub, err)
		}
	}
}

func TestInstallImmichExternalLibraries(t *testing.T) {
	h := newHarness(t)
	ext1 := filepath.Join(t.TempDir(), "family-photos")
	ext2 := filepath.Join(t.TempDir(), "archive")
	for _, m := range []string{ext1, ext2} {
		if err := os.MkdirAll(m, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", m, err)
		}
	}
	app := h.mustInstallImmich("Immich", 18284, []immich.ExternalLibrary{
		{FolderID: "sf-photos", HostDir: ext1},
		{FolderID: "sf-archive", HostDir: ext2},
	})
	placed, err := os.ReadFile(app.ComposePath)
	if err != nil {
		t.Fatalf("read compose: %v", err)
	}
	// §6.2.2:原目录只读进容器,目标由稳定 ID 派生;声明顺序不影响字节。
	for _, want := range []string{
		`"` + ext1 + `:/naslo/photos/external/sf-photos:ro"`,
		`"` + ext2 + `:/naslo/photos/external/sf-archive:ro"`,
	} {
		if !strings.Contains(string(placed), want) {
			t.Fatalf("placed compose missing external bind %q:\n%s", want, placed)
		}
	}
}

// naslo-2uf ②(用户裁决:typed 拒绝)预检钉测:§6.2.2 External Library
// 的宿主源必须已存在且为目录——缺席 NOT_FOUND、是文件 SCHEMA_INVALID、
// 是目录过;语义照域既有路径纪律(指向目录的符号链接过、悬空链接按
// 缺席拒)。Install 与 Upgrade 的拒绝都发生在任何渲染/盘面步骤之前——
// 被拒安装零盘面制品,被拒升级的声明与 .env 字节原样、基线未动。词汇
// 与行为与 jellyfin validateMediaMounts 同批同款(同一裁决)。
func TestImmichExternalLibraryPrecheck(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	base := t.TempDir()
	missing := filepath.Join(base, "absent-photos")
	dir := filepath.Join(base, "real-photos")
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

	install := func(name, hostDir string) error {
		_, err := h.svc.InstallImmich(ctx, ImmichInstallSpec{Name: name, HostPort: 18291,
			DBPassword: testDBPassword,
			External:   []immich.ExternalLibrary{{FolderID: "sf-photos", HostDir: hostDir}}})
		return err
	}

	if err := install("Immich", missing); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent host dir = %v, want NOT_FOUND", err)
	}
	if err := install("Immich", dangling); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("dangling-symlink host dir = %v, want NOT_FOUND (os.Stat follows links)", err)
	}
	if err := install("Immich", file); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("file host dir = %v, want SCHEMA_INVALID", err)
	}
	// 形状前提:非绝对路径 SCHEMA_INVALID(app.go 既有形状门复用;绝不对
	// CWD 相关的相对路径 stat,拒绝码与进程工作目录无关)。
	if err := install("Immich", "relative/photos"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative host dir = %v, want SCHEMA_INVALID", err)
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
	if err := install("Immich-dir", dir); err != nil {
		t.Fatalf("directory host dir refused: %v", err)
	}
	if err := install("Immich-link", linkToDir); err != nil {
		t.Fatalf("symlink-to-directory host dir refused: %v", err)
	}

	// 升级腿:同款预检,拒绝发生在 place 之前——声明与 .env 字节原样,
	// 基线未动。
	rt := h.installOkDownRuntime()
	_ = rt
	app := h.mustInstallImmich("Immich", 18292, []immich.ExternalLibrary{{FolderID: "sf-photos", HostDir: dir}})
	before, err := os.ReadFile(app.ComposePath)
	if err != nil {
		t.Fatalf("read compose: %v", err)
	}
	envBefore, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil {
		t.Fatalf("read env: %v", err)
	}
	_, _, err = h.svc.UpgradeImmich(ctx, app.UID, app.EntityVersion,
		ImmichUpgradeSpec{HostPort: 18293, DBPassword: testDBPassword,
			External: []immich.ExternalLibrary{{FolderID: "sf-photos", HostDir: missing}}})
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("upgrade with absent host dir = %v, want NOT_FOUND", err)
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

func TestInstallImmichRefusals(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		name string
		spec ImmichInstallSpec
		code errs.Code
	}{
		{"empty name", ImmichInstallSpec{Name: " ", HostPort: 18283, DBPassword: testDBPassword}, errs.CodeSchemaInvalid},
		{"bad port", ImmichInstallSpec{Name: "Immich", HostPort: 0, DBPassword: testDBPassword}, errs.CodeSchemaInvalid},
		{"weak password", ImmichInstallSpec{Name: "Immich", HostPort: 18283, DBPassword: "short"}, errs.CodeSchemaInvalid},
		{"password charset", ImmichInstallSpec{Name: "Immich", HostPort: 18283, DBPassword: "p@ssw0rdp@ssw0rd"}, errs.CodeSchemaInvalid},
		{"missing password", ImmichInstallSpec{Name: "Immich", HostPort: 18283, DBPassword: ""}, errs.CodeSchemaInvalid},
	} {
		if _, err := h.svc.InstallImmich(context.Background(), tc.spec); !errs.Is(err, tc.code) {
			t.Fatalf("%s: err = %v, want %s", tc.name, err, tc.code)
		}
	}
	// 拒绝零盘面:两次失败安装不留下任何托管目录(dataRoot 惰性创建,
	// 不存在 = 同样干净)。
	entries, err := os.ReadDir(h.dataRoot)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read data root: %v", err)
	}
	if err == nil && len(entries) != 0 {
		t.Fatalf("data root not clean after refusals: %+v", entries)
	}
	// External Library 的文法拒绝发生在任何盘面步骤之前。HostDir 取真实
	// 存在目录:存在性预检(naslo-2uf ②)先行,这里被拒的唯一可能来源
	// 是 FolderID 文法——钉的是文法腿本身。
	if _, err := h.svc.InstallImmich(context.Background(), ImmichInstallSpec{
		Name: "Immich", HostPort: 18283, DBPassword: testDBPassword,
		External: []immich.ExternalLibrary{{FolderID: "../escape", HostDir: t.TempDir()}},
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad external library accepted: %v", err)
	}
}

// 通用路径对 Official 持续拒绝(专用动词是唯一入口);漂移面对官方
// compose 面原样适用。
func TestGenericPathsStayRefusedForImmich(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstallImmich("Immich", 18285, nil)

	if _, err := h.svc.Start(ctx, app.UID); !errs.Is(err, errs.CodeNotImplemented) {
		t.Fatalf("generic start = %v, want NOT_IMPLEMENTED", err)
	}
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); !errs.Is(err, errs.CodeNotImplemented) {
		t.Fatalf("generic uninstall = %v, want NOT_IMPLEMENTED", err)
	}

	writeFile(t, app.ComposePath, "services: {}\n")
	drift, err := h.svc.ObserveCompose(ctx, app.UID)
	if err != nil || drift.State != DriftChanged {
		t.Fatalf("external drift = %+v err=%v, want Changed", drift, err)
	}
	if _, err := h.svc.AcknowledgeCompose(ctx, app.UID, app.EntityVersion, false); err != nil {
		t.Fatalf("acknowledge: %v", err)
	}
}

func TestImmichDedicatedChainWithFakeRuntime(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	rt := h.installOkDownRuntime()

	ext1 := filepath.Join(t.TempDir(), "photos-1")
	ext2 := filepath.Join(t.TempDir(), "photos-2")
	for _, m := range []string{ext1, ext2} {
		if err := os.MkdirAll(m, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", m, err)
		}
	}

	app := h.mustInstallImmich("Immich", 18286, []immich.ExternalLibrary{{FolderID: "sf-1", HostDir: ext1}})

	// 数据面直连:探针对按契约作答的实例返回 nil;对错误体词/非 200 如实拒绝。
	healthy := healthyAppServer(t, `{"res":"pong"}`, http.StatusOK)
	if err := immich.CheckHealth(ctx, healthy.Client(), healthy.URL); err != nil {
		t.Fatalf("probe healthy speaker: %v", err)
	}
	sick := healthyAppServer(t, `{"res":"nope"}`, http.StatusOK)
	if err := immich.CheckHealth(ctx, sick.Client(), sick.URL); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("probe wrong-word speaker = %v, want DEPENDENCY_BLOCKED", err)
	}

	// 启停观察:三值回执如实,不落运行状态。
	rec, err := h.svc.StartImmich(ctx, app.UID)
	if err != nil || !rec.Known || rec.Command != "up" {
		t.Fatalf("start = %+v err=%v", rec, err)
	}
	obs, err := h.svc.ObserveImmich(ctx, app.UID)
	if err != nil || !obs.Known || obs.Command != "ps" {
		t.Fatalf("observe = %+v err=%v", obs, err)
	}

	// 升级:用户事实重声明(端口/口令/External Library),数据面布局不动。
	updated, upRec, err := h.svc.UpgradeImmich(ctx, app.UID, app.EntityVersion,
		ImmichUpgradeSpec{HostPort: 18287, DBPassword: testDBPassword,
			External: []immich.ExternalLibrary{{FolderID: "sf-2", HostDir: ext2}}})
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
	if !strings.Contains(string(placed), ext2) || strings.Contains(string(placed), ext1) {
		t.Fatalf("upgraded compose did not re-declare the external mapping:\n%s", placed)
	}
	if updated.DataDir != app.DataDir {
		t.Fatalf("upgrade moved the data face: %q -> %q", app.DataDir, updated.DataDir)
	}
	if drift, derr := h.svc.ObserveCompose(ctx, app.UID); derr != nil || drift.State != DriftClean {
		t.Fatalf("post-upgrade drift = %+v err=%v, want Clean", drift, derr)
	}

	// 版本冲突:旧 expectedVersion typed 拒;事前版本锚(naslo-doa37)使
	// 拒绝发生在任何盘面写之前——compose 与 .env(含 DBPassword)字节
	// 逐字节不变,行不动,漂移面仍 Clean。
	envBefore, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil {
		t.Fatalf("read .env before stale upgrade: %v", err)
	}
	_, _, err = h.svc.UpgradeImmich(ctx, app.UID, app.EntityVersion,
		ImmichUpgradeSpec{HostPort: 18288, DBPassword: testDBPassword,
			External: []immich.ExternalLibrary{{FolderID: "sf-1", HostDir: ext1}}})
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale upgrade = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	envAfter, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil || string(envAfter) != string(envBefore) {
		t.Fatalf("refused upgrade touched the .env (err=%v)", err)
	}
	cur, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || cur.EntityVersion != updated.EntityVersion || cur.ComposeFingerprint != updated.ComposeFingerprint {
		t.Fatalf("record moved on the version-conflicted upgrade: %+v gerr=%v", cur, gerr)
	}
	if drift, derr := h.svc.ObserveCompose(ctx, app.UID); derr != nil || drift.State != DriftClean {
		t.Fatalf("post-refusal drift = %+v err=%v, want Clean (refusal precedes place)", drift, derr)
	}

	// 卸载:先证拆除再 CAS;盘面零触碰(数据目录原样)。
	uninstalled, err := h.svc.UninstallImmich(ctx, app.UID, cur.EntityVersion)
	if err != nil || uninstalled.Status != StatusUninstalled {
		t.Fatalf("uninstall = %+v err=%v", uninstalled, err)
	}
	if _, err := os.Stat(app.DataDir); err != nil {
		t.Fatalf("uninstall touched the data face: %v", err)
	}
	// 已卸载再卸 = DEPENDENCY_BLOCKED(重复卸载不是可重复授予)。
	if _, err := h.svc.UninstallImmich(ctx, app.UID, uninstalled.EntityVersion); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("double uninstall = %v, want DEPENDENCY_BLOCKED", err)
	}
	_ = rt
}

func TestImmichChainFailureSemantics(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	app := h.mustInstallImmich("Immich", 18289, nil)

	// nil Runtime:启停/升级/卸载一律 typed 拒(fail-closed,不假装)。
	if _, err := h.svc.StartImmich(ctx, app.UID); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("nil-runtime start = %v, want DEPENDENCY_BLOCKED", err)
	}
	if _, _, err := h.svc.UpgradeImmich(ctx, app.UID, app.EntityVersion,
		ImmichUpgradeSpec{HostPort: 18290, DBPassword: testDBPassword}); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("nil-runtime upgrade = %v, want DEPENDENCY_BLOCKED", err)
	}
	if _, err := h.svc.UninstallImmich(ctx, app.UID, app.EntityVersion); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("nil-runtime uninstall = %v, want DEPENDENCY_BLOCKED", err)
	}

	// 不可证拆除 = OPERATION_UNCERTAIN,行保持 Active(不把"结果不明"
	// 写成"已卸载")。
	h.installRuntime(&fakeRuntime{
		up:   func(appID string) RuntimeReceipt { return okReceipt("up", appID) },
		down: func(appID string) RuntimeReceipt { return unknownReceipt("down", appID) },
		ps:   func(appID string) RuntimeReceipt { return okReceipt("ps", appID) },
	})
	if _, err := h.svc.UninstallImmich(ctx, app.UID, app.EntityVersion); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unprovable teardown = %v, want OPERATION_UNCERTAIN", err)
	}
	cur, err := h.svc.GetApp(ctx, app.UID)
	if err != nil || cur.Status != StatusActive {
		t.Fatalf("post-uncertain status = %+v err=%v, want Active", cur, err)
	}

	// 观察到的确定失败如实上抛。
	h.svc.runtime.(*fakeRuntime).down = func(appID string) RuntimeReceipt { return definiteFailure("down", appID) }
	if _, err := h.svc.UninstallImmich(ctx, app.UID, app.EntityVersion); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("definite failure = %v, want typed passthrough", err)
	}

	// 非 Official 应用拿错动词类 = SCHEMA_INVALID。
	generic, err := h.svc.Install(ctx, InstallSpec{Name: "plain", Kind: KindGeneric,
		ComposeContent: "services:\n  web:\n    image: nginx:alpine\n"})
	if err != nil {
		t.Fatalf("install generic: %v", err)
	}
	if _, err := h.svc.StartImmich(ctx, generic.UID); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("generic app via immich verb = %v, want SCHEMA_INVALID", err)
	}
}
