package apps

// app_test.go — App 记录与卸载验收钉测(naslo-6xx.2):
//   - 安装三段(校验→事务外盘面→单写事务)的形状与写后观察;
//   - 导入不转换:ExternalCompose 的用户原文件字节不动(盘面);
//   - 卸载默认保留数据:数据目录、compose 文件原样在盘上(验收第二条
//     "卸载保留数据盘面断言");
//   - RowsAffected 两段式与 CAS 纪律:撞名 ALREADY_EXISTS 且不留半成品;
//     重复卸载 DEPENDENCY_BLOCKED;stale 版本 RESOURCE_VERSION_CONFLICT
//     回传当前版本(§4.3)。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

const composeV1 = "services:\n  web:\n    image: nginx:1.27\n"

// TestInstallDiskFaceModesAreRestricted 钉住 naslo-d1a 项14 的收紧裁决:
// compose 目录、compose.yaml 与 .env 都是凭据载体面(.env 携带用户参数,
// 常为口令/API key;compose 内联环境也常见敏感值)——托管盘面统一
// 0700/0600,与 Immich 集成路径的既有 0600 .env 先例同规
// (internal/domain/apps/immich.go:198)。此前 compose 目录 0755、两个
// 文件 0644(world-readable)是缺口。
//
// naslo-cm0a 把 NAS 创建的数据目录并入同一裁决(prepareDataDir 0755 →
// 0700):应用自有数据面同样是敏感载体(jellyfin config 自身令牌、immich
// 用户照片库),0755 的 others r-x 就是宿主本地用户的遍历/读取面。容器
// 可达性按实机钉死(immich 各服务缺省 uid 0 / PG entrypoint root chown;
// jellyfin 失配声明 uid 对 0755 本就无写权),证据见票 notes。
func TestInstallDiskFaceModesAreRestricted(t *testing.T) {
	h := newHarness(t)
	app, err := h.svc.Install(context.Background(), InstallSpec{
		Name: "generic", Kind: KindGeneric, ComposeContent: composeV1,
		Params: map[string]string{"API_KEY": "sekret"}, // 有参数才有 .env 落盘
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	dir := filepath.Join(h.composeRoot, app.UID)
	if info, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	} else if info.Mode().Perm() != 0o700 {
		t.Fatalf("compose dir mode = %s, want 0700", info.Mode().Perm())
	}
	if info, err := os.Stat(app.ComposePath); err != nil {
		t.Fatal(err)
	} else if info.Mode().Perm() != 0o600 {
		t.Fatalf("compose.yaml mode = %s, want 0600", info.Mode().Perm())
	}
	if info, err := os.Stat(filepath.Join(dir, envFileName)); err != nil {
		t.Fatal(err)
	} else if info.Mode().Perm() != 0o600 {
		t.Fatalf(".env mode = %s, want 0600", info.Mode().Perm())
	}
	if info, err := os.Stat(app.DataDir); err != nil {
		t.Fatal(err)
	} else if info.Mode().Perm() != 0o700 {
		t.Fatalf("data dir mode = %s, want 0700 (naslo-cm0a)", info.Mode().Perm())
	}
}

func TestInstallGenericPlacesComposeAndDataDir(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	app, err := h.svc.Install(ctx, InstallSpec{Name: "jellyfin", Kind: KindGeneric, ComposeContent: composeV1})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if len(app.UID) <= len("app-") || app.UID[:4] != "app-" {
		t.Fatalf("app uid = %q, want the app- prefix", app.UID)
	}
	if app.Status != StatusActive || app.Kind != KindGeneric {
		t.Fatalf("status/kind = %s/%s, want Active/Generic", app.Status, app.Kind)
	}
	if app.EntityVersion != 1 {
		t.Fatalf("entity_version = %d, want 1", app.EntityVersion)
	}
	// 盘面:compose 文件按原文落盘(字节一致,绝不改写)。
	got, err := os.ReadFile(app.ComposePath)
	if err != nil {
		t.Fatalf("read compose file: %v", err)
	}
	if string(got) != composeV1 {
		t.Fatalf("compose file drifted from the installed content")
	}
	if want := filepath.Join(h.composeRoot, app.UID, "compose.yaml"); app.ComposePath != want {
		t.Fatalf("compose path = %q, want the managed layout %q", app.ComposePath, want)
	}
	// 盘面:默认数据目录已创建且可观察。
	if app.DataDir != filepath.Join(h.dataRoot, app.UID) {
		t.Fatalf("data dir = %q, want the default layout %q", app.DataDir, filepath.Join(h.dataRoot, app.UID))
	}
	if info, err := os.Stat(app.DataDir); err != nil || !info.IsDir() {
		t.Fatalf("data dir %s not observable after install: %v", app.DataDir, err)
	}
	// 指纹基线 = 安装内容的 sha256。
	if want := sha256Hex(composeV1); app.ComposeFingerprint != want {
		t.Fatalf("fingerprint = %s, want %s", app.ComposeFingerprint, want)
	}
	// 记录往返一致(写后重读,不以返回值为证据;时间戳比时刻不比壁钟
	// 形状——落库是定宽 UTC,往返不改时刻)。
	reread, err := h.svc.GetApp(ctx, app.UID)
	if err != nil {
		t.Fatalf("get app: %v", err)
	}
	if !sameApp(reread, app) {
		t.Fatalf("reread = %+v, want %+v", reread, app)
	}
}

// sameApp compares two App rows field-wise (times by instant).
func sameApp(a, b App) bool {
	return a.UID == b.UID && a.Name == b.Name && a.Kind == b.Kind && a.Status == b.Status &&
		a.ComposePath == b.ComposePath && a.ComposeFingerprint == b.ComposeFingerprint &&
		a.DataDir == b.DataDir && a.CustomDataDir == b.CustomDataDir &&
		a.DataDestroyedAt.Equal(b.DataDestroyedAt) && a.EntityVersion == b.EntityVersion &&
		a.CreatedAt.Equal(b.CreatedAt) && a.UpdatedAt.Equal(b.UpdatedAt)
}

func TestInstallExternalComposeImportsWithoutConversion(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	external := filepath.Join(t.TempDir(), "stack", "docker-compose.yml")
	writeFile(t, external, composeV1)

	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "home-stack", Kind: KindExternalCompose, ComposePath: external,
	})
	if err != nil {
		t.Fatalf("import external compose: %v", err)
	}
	if app.Kind != KindExternalCompose || app.Status != StatusActive {
		t.Fatalf("kind/status = %s/%s, want ExternalCompose/Active", app.Kind, app.Status)
	}
	// 盘面:用户原文件字节不动(导入不转换,§7)。
	got, err := os.ReadFile(external)
	if err != nil {
		t.Fatalf("read external compose after import: %v", err)
	}
	if string(got) != composeV1 {
		t.Fatalf("external compose file was modified by the import")
	}
	if app.ComposePath != external {
		t.Fatalf("compose path = %q, want the user's own path %q", app.ComposePath, external)
	}
	if app.ComposeFingerprint != sha256Hex(composeV1) {
		t.Fatalf("baseline fingerprint = %s, want sha256 of the imported content", app.ComposeFingerprint)
	}
	if app.DataDir != "" || app.CustomDataDir {
		t.Fatalf("external import recorded a data dir it did not create: %q", app.DataDir)
	}
}

func TestInstallExternalComposeWithCustomDataDir(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	external := filepath.Join(t.TempDir(), "existing-compose.yml")
	writeFile(t, external, composeV1)
	custom := filepath.Join(t.TempDir(), "already-there")

	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "stack", Kind: KindExternalCompose, ComposePath: external, CustomDataDir: custom,
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !app.CustomDataDir || app.DataDir != filepath.Clean(custom) {
		t.Fatalf("custom data dir = %q (custom=%v), want the user-chosen path", app.DataDir, app.CustomDataDir)
	}
	if info, err := os.Stat(custom); err != nil || !info.IsDir() {
		t.Fatalf("custom data dir not observable: %v", err)
	}
}

func TestInstallRefusesOfficialKind(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.Install(context.Background(), InstallSpec{
		Name: "official-thing", Kind: KindOfficial, ComposeContent: composeV1,
	})
	wantCode(t, err, "NOT_IMPLEMENTED")
}

func TestInstallRefusesBadShapes(t *testing.T) {
	h := newHarness(t)
	missing := filepath.Join(t.TempDir(), "nope.yml")
	ctx := context.Background()

	cases := []struct {
		name string
		spec InstallSpec
		code string
	}{
		{"empty name", InstallSpec{Name: "  ", Kind: KindGeneric, ComposeContent: composeV1}, "SCHEMA_INVALID"},
		{"generic without content", InstallSpec{Name: "a", Kind: KindGeneric}, "SCHEMA_INVALID"},
		{"generic with external path", InstallSpec{Name: "a", Kind: KindGeneric, ComposeContent: composeV1, ComposePath: "/tmp/x.yml"}, "SCHEMA_INVALID"},
		{"external with content", InstallSpec{Name: "a", Kind: KindExternalCompose, ComposeContent: composeV1, ComposePath: "/tmp/x.yml"}, "SCHEMA_INVALID"},
		{"external relative path", InstallSpec{Name: "a", Kind: KindExternalCompose, ComposePath: "rel/compose.yml"}, "SCHEMA_INVALID"},
		{"external flag path", InstallSpec{Name: "a", Kind: KindExternalCompose, ComposePath: "-foo"}, "SCHEMA_INVALID"},
		{"external missing file", InstallSpec{Name: "a", Kind: KindExternalCompose, ComposePath: missing}, "NOT_FOUND"},
		{"unknown kind", InstallSpec{Name: "a", Kind: "Compose"}, "SCHEMA_INVALID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := h.svc.Install(ctx, tc.spec)
			wantCode(t, err, errs.Code(tc.code))
		})
	}
	// 缺席文件没有被制造出来(拒绝即无副作用)。
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("refused install touched the missing external path")
	}
}

func TestInstallNameConflictCleansUpManagedArtifacts(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	first := h.mustInstall("jellyfin", composeV1)
	_, err := h.svc.Install(ctx, InstallSpec{Name: "jellyfin", Kind: KindGeneric, ComposeContent: composeV1})
	wantCode(t, err, "ALREADY_EXISTS")

	// 半成品补偿:托管根里只有第一个应用的目录与数据目录。
	composeDirs, err := os.ReadDir(h.composeRoot)
	if err != nil {
		t.Fatalf("read compose root: %v", err)
	}
	if len(composeDirs) != 1 || composeDirs[0].Name() != first.UID {
		t.Fatalf("compose root holds %d dirs, want exactly the first app's", len(composeDirs))
	}
	dataDirs, err := os.ReadDir(h.dataRoot)
	if err != nil {
		t.Fatalf("read data root: %v", err)
	}
	if len(dataDirs) != 1 || dataDirs[0].Name() != first.UID {
		t.Fatalf("data root holds %d dirs, want exactly the first app's", len(dataDirs))
	}
}

func TestUninstallPreservesDiskSurface(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	app := h.mustInstall("jellyfin", composeV1)
	// 应用数据:真实写入数据目录(盘面断言的对象)。
	writeFile(t, filepath.Join(app.DataDir, "config", "app.conf"), "data=precious\n")

	extApp, err := h.svc.Install(ctx, InstallSpec{
		Name: "home-stack", Kind: KindExternalCompose,
		ComposePath: func() string {
			p := filepath.Join(t.TempDir(), "stack.yml")
			writeFile(t, p, composeV1)
			return p
		}(),
	})
	if err != nil {
		t.Fatalf("install external: %v", err)
	}
	h.installOkDownRuntime()

	updated, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion)
	if err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if updated.Status != StatusUninstalled || updated.EntityVersion != app.EntityVersion+1 {
		t.Fatalf("uninstalled row = %s v%d, want Uninstalled v%d", updated.Status, updated.EntityVersion, app.EntityVersion+1)
	}
	if !updated.DataDestroyedAt.IsZero() {
		t.Fatalf("uninstall recorded a data destruction: %v", updated.DataDestroyedAt)
	}

	// 盘面断言(验收:卸载保留数据)——数据、compose、外部原文件全部原样。
	b, err := os.ReadFile(filepath.Join(app.DataDir, "config", "app.conf"))
	if err != nil || string(b) != "data=precious\n" {
		t.Fatalf("app data did not survive uninstall: %v (%q)", err, string(b))
	}
	if b, err := os.ReadFile(app.ComposePath); err != nil || string(b) != composeV1 {
		t.Fatalf("compose file did not survive uninstall: %v", err)
	}
	if b, err := os.ReadFile(extApp.ComposePath); err != nil || string(b) != composeV1 {
		t.Fatalf("external compose file was touched by an unrelated uninstall: %v", err)
	}

	// 记录面:墓碑可读、列表只看 Active。
	if _, err := h.svc.GetApp(ctx, app.UID); err != nil {
		t.Fatalf("uninstalled row unreadable: %v", err)
	}
	list, err := h.svc.ListApps(ctx)
	if err != nil {
		t.Fatalf("list apps: %v", err)
	}
	if len(list) != 1 || list[0].UID != extApp.UID {
		t.Fatalf("active list = %d rows, want only the external app", len(list))
	}
}

func TestUninstallTwiceIsTypedConflict(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("jellyfin", composeV1)
	h.installOkDownRuntime()

	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("first uninstall: %v", err)
	}
	_, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion+1)
	wantCode(t, err, "DEPENDENCY_BLOCKED")
}

func TestUninstallStaleVersionReturnsCurrentFacts(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("jellyfin", composeV1)
	h.installOkDownRuntime()

	_, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion+7)
	wantCode(t, err, "RESOURCE_VERSION_CONFLICT")
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("error is not a typed errs.Error: %v", err)
	}
	if e.Details["currentVersion"] != "1" {
		t.Fatalf("currentVersion detail = %q, want the actual row version 1", e.Details["currentVersion"])
	}
	// 行未被改动。
	reread, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || reread.Status != StatusActive || reread.EntityVersion != 1 {
		t.Fatalf("refused uninstall mutated the row: %+v (%v)", reread, gerr)
	}
}

func TestGetAppMissingIsTypedNotFound(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.GetApp(context.Background(), "app-does-not-exist")
	wantCode(t, err, "NOT_FOUND")
}

// TestLifecycleVerbsSerializePerApp:§9 冲突动作串行——Uninstall 的
// 「Down 证明→记录 CAS」窗口内,并发 Start 必须等待而不是交错落成
// 「项目被重新拉起 + 记录已 Uninstalled」的孤儿运行项目
// (2026-10-05 审查裁决)。Down 挂起期间 Start 不得返回;释放后 Uninstall
// 完成,Start 再进时按已卸载记录 typed 拒绝。
func TestLifecycleVerbsSerializePerApp(t *testing.T) {
	h := newHarness(t)
	rt := h.installOkDownRuntime()
	app := h.mustInstall("serial-app", composeV1)
	ctx := context.Background()

	parked := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var downCalled bool
	rt.down = func(appID string) RuntimeReceipt {
		mu.Lock()
		downCalled = true
		mu.Unlock()
		close(parked)
		<-release
		return okReceipt(verbDown, appID)
	}

	uninstallDone := make(chan struct{})
	go func() {
		defer close(uninstallDone)
		_, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion)
		if err != nil {
			t.Errorf("uninstall: %v", err)
		}
	}()

	<-parked // Uninstall 正持有 per-uid 锁,停在 Down 里

	startDone := make(chan error, 1)
	go func() {
		_, err := h.svc.Start(ctx, app.UID)
		startDone <- err
	}()

	// 串行化断言:Start 在 Uninstall 持锁期间不得完成。
	select {
	case err := <-startDone:
		t.Fatalf("Start interleaved with the parked Uninstall (err=%v); the verb pair must serialize", err)
	case <-time.After(150 * time.Millisecond):
	}

	close(release)
	<-uninstallDone

	// Uninstall 落定后,Start 按已卸载记录 typed 拒绝(不再是孤儿)。
	if err := <-startDone; !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("post-uninstall Start = %v, want DEPENDENCY_BLOCKED", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !downCalled {
		t.Fatal("fixture invariant: the gated Down never ran")
	}
}
