package apps

// catalog_ledger_test.go — 安装幂等账本钉测(naslo-6p6)。
//
// 票面验收逐条:
//   - 响应丢失后带同键重试接回原 app 行(不是第二个应用)——改名重试
//     也接回(canonical 形状不含展示名);
//   - 同键不同 canonical 形状 typed IDEMPOTENCY_KEY_REUSED,零执行;
//   - 重放的事实来源是账本行:目录源服务器下线照样重放(entry 快照,
//     不回源);
//   - 名字被占 ≠ 已装成:无账本证据时占用逐字透传,绝不冒认重放
//     (三态诚实);键检查先于执行;
//   - customDataDir 的 canonical 形状经 filepath.Clean(尾斜杠同形);
//   - 空键 = 无键直装(operation.New 同语义),账本零行。
//
// 夹具复用 harness_test.go / catalog_test.go(真实控制库 + httptest TLS
// 目录源;测试侧符号不与本文件外新增符号冲突)。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

func TestCatalogInstallReplayReconnectsSameApp(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()

	first, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", Name: "My Alpha",
		Params:         map[string]string{"ALPHA_PORT": "8200", "TZ": "Asia/Shanghai"},
		IdempotencyKey: "k-replay",
	})
	if err != nil {
		t.Fatalf("first install: %v", err)
	}
	firstAudit := readAppsAuditEvents(t, h)
	if got := countAppsAuditAction(firstAudit, auditActionAppInstall); got != 2 {
		t.Fatalf("first catalog install audit rows = %d, want authorization and completion", got)
	}

	// 响应丢失后的重试:同键同形状,展示名也换了——必须接回原行,
	// 绝不装出第二个应用(票面核心场景)。
	retry, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", Name: "My Alpha Renamed",
		Params:         map[string]string{"TZ": "Asia/Shanghai", "ALPHA_PORT": "8200"},
		IdempotencyKey: "k-replay",
	})
	if err != nil {
		t.Fatalf("replay install: %v", err)
	}
	if retry.App.UID != first.App.UID {
		t.Fatalf("replay installed a second app: retry uid = %s, want the original %s", retry.App.UID, first.App.UID)
	}
	if retry.App.Name != "My Alpha" {
		t.Fatalf("replay app name = %q, want the original %q", retry.App.Name, "My Alpha")
	}
	if retry.Source.UID != src.UID || retry.Source.Kind != SourceThirdParty {
		t.Fatalf("replay source annotation = %+v, want the recorded facts", retry.Source)
	}
	if retry.Entry.ID != "alpha-app" || retry.Entry.Entry == nil || retry.Entry.Entry.Port != 8080 {
		t.Fatalf("replay entry snapshot = %+v, want the recorded alpha-app entry", retry.Entry)
	}

	// 产品面只有一个应用。
	list, err := h.svc.ListApps(ctx)
	if err != nil {
		t.Fatalf("list apps: %v", err)
	}
	if len(list) != 1 || list[0].UID != first.App.UID {
		t.Fatalf("apps after replay = %+v, want exactly the original row", list)
	}

	// 重放不回源:目录源下线后同键同形状照样重放(账本快照是事实
	// 来源,源头漂移/不可达不得改写已录结局;形状含参数,逐字带齐)。
	srv.Close()
	again, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app",
		Params:         map[string]string{"ALPHA_PORT": "8200", "TZ": "Asia/Shanghai"},
		IdempotencyKey: "k-replay",
	})
	if err != nil {
		t.Fatalf("replay with source down: %v", err)
	}
	if again.App.UID != first.App.UID {
		t.Fatalf("replay with source down uid = %s, want %s", again.App.UID, first.App.UID)
	}
	if got := countAppsAuditAction(readAppsAuditEvents(t, h), auditActionAppInstall); got != 2 {
		t.Fatalf("idempotent replay added duplicate install audit rows: got %d, want 2", got)
	}
}

func TestCatalogInstallKeyReusedDifferentShape(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()

	first, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app",
		Params:         map[string]string{"ALPHA_PORT": "8200"},
		IdempotencyKey: "k-shape",
	})
	if err != nil {
		t.Fatalf("first install: %v", err)
	}

	// 同键异参数:409 IDEMPOTENCY_KEY_REUSED,零执行。
	_, err = c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app",
		Params:         map[string]string{"ALPHA_PORT": "8201"},
		IdempotencyKey: "k-shape",
	})
	wantCode(t, err, errs.CodeIdempotencyKeyReused)

	// 同键异条目:同拒。
	_, err = c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "zeta-app", IdempotencyKey: "k-shape",
	})
	wantCode(t, err, errs.CodeIdempotencyKeyReused)

	// 同键异源:同拒。
	_, err = c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: "appsrc-other", EntryID: "alpha-app", IdempotencyKey: "k-shape",
	})
	wantCode(t, err, errs.CodeIdempotencyKeyReused)

	// 三次拒绝都没有扩大影响:仍只有首次那行,首次的 .env 仍是 8200。
	list, err := h.svc.ListApps(ctx)
	if err != nil {
		t.Fatalf("list apps: %v", err)
	}
	if len(list) != 1 || list[0].UID != first.App.UID {
		t.Fatalf("apps after reuses = %+v, want exactly the first install", list)
	}
	envBytes := readAppEnvFile(t, h, first.App.UID)
	if string(envBytes) != "ALPHA_PORT='8200'\n" {
		t.Fatalf("first install .env rewritten by rejected reuse: %q", envBytes)
	}
}

func TestCatalogInstallCustomDataDirCanonicalClean(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()
	dataDir := filepath.Join(t.TempDir(), "alpha-data")

	first, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", CustomDataDir: dataDir,
		Params:         map[string]string{"ALPHA_PORT": "8200"},
		IdempotencyKey: "k-dir",
	})
	if err != nil {
		t.Fatalf("first install: %v", err)
	}

	// 尾斜杠是同一 canonical 形状(Clean 同形):重放接回原行,不是
	// KEY_REUSED,也不是第二个应用。
	retry, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", CustomDataDir: dataDir + "/",
		Params:         map[string]string{"ALPHA_PORT": "8200"},
		IdempotencyKey: "k-dir",
	})
	if err != nil {
		t.Fatalf("replay with trailing slash: %v", err)
	}
	if retry.App.UID != first.App.UID {
		t.Fatalf("replay uid = %s, want %s", retry.App.UID, first.App.UID)
	}

	// 真正不同的目录(其余逐字相同):typed 拒。
	_, err = c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", CustomDataDir: filepath.Join(t.TempDir(), "elsewhere"),
		Params:         map[string]string{"ALPHA_PORT": "8200"},
		IdempotencyKey: "k-dir",
	})
	wantCode(t, err, errs.CodeIdempotencyKeyReused)
}

func TestCatalogInstallKeyedNameOccupiedHonest(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()

	// 无关应用先占了 "Zeta App"(条目默认名):带键安装同名应用。
	if _, err := h.svc.Install(ctx, InstallSpec{
		Name: "Zeta App", Kind: KindGeneric, ComposeContent: "services: {}\n",
	}); err != nil {
		t.Fatalf("seed occupier: %v", err)
	}

	// 名字被占 ≠ 已装成:无账本证据,占用逐字透传(ALREADY_EXISTS),
	// 账本不记失败结局。
	_, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "zeta-app", IdempotencyKey: "k-occupied",
	})
	wantCode(t, err, errs.CodeAlreadyExists)

	// 同键重试:键下没有任何已录安装,诚实仍是占用——绝不冒认重放
	// (三态:「名字被占」不会被谎报成「已装成」)。
	_, err = c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "zeta-app", IdempotencyKey: "k-occupied",
	})
	wantCode(t, err, errs.CodeAlreadyExists)

	if n := countCatalogInstalls(t, h); n != 0 {
		t.Fatalf("failed installs must not be recorded, ledger rows = %d", n)
	}
}

func TestCatalogInstallReplayAfterUninstallHonest(t *testing.T) {
	h := newHarness(t)
	h.installOkDownRuntime()
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()

	first, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "zeta-app", IdempotencyKey: "k-uninstalled",
	})
	if err != nil {
		t.Fatalf("first install: %v", err)
	}
	if _, err := h.svc.Uninstall(ctx, first.App.UID, first.App.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}

	// 重放接回的是行的当前事实:已卸载的行如实呈现 Uninstalled——
	// 不伪称活跃,也绝不二次安装(重复不扩影响)。
	replay, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "zeta-app", IdempotencyKey: "k-uninstalled",
	})
	if err != nil {
		t.Fatalf("replay after uninstall: %v", err)
	}
	if replay.App.UID != first.App.UID || replay.App.Status != StatusUninstalled {
		t.Fatalf("replay = %+v, want the uninstalled original row", replay.App)
	}
}

func TestCatalogInstallUnkeyedNoLedger(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()

	// 空键 = 无键直装(operation.New 同语义):安装照常,账本零行。
	if _, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "zeta-app",
	}); err != nil {
		t.Fatalf("unkeyed install: %v", err)
	}
	if n := countCatalogInstalls(t, h); n != 0 {
		t.Fatalf("unkeyed install recorded a ledger row, rows = %d", n)
	}
}

// countCatalogInstalls 直数账本行(测试侧白盒)。
func countCatalogInstalls(t *testing.T, h *harness) int {
	t.Helper()
	var n int
	if err := h.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT count(*) FROM app_catalog_installs`).Scan(&n)
	}); err != nil {
		t.Fatalf("count catalog installs: %v", err)
	}
	return n
}

// readAppEnvFile 读回应用的 .env 盘面(写后必观察的测试侧对应物)。
func readAppEnvFile(t *testing.T, h *harness, uid string) []byte {
	t.Helper()
	path := filepath.Join(h.composeRoot, uid, ".env")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read env file %s: %v", path, err)
	}
	return b
}
