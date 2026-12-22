package apps

// import_test.go — 显式导入动词钉测(naslo-6xx.15):身份锚现场精确重验
// (§3.2 防同名继承:ID 全集多/少/换都拒)、声明证据核对、一实例一登记
// (派生项目锚与声明路径双向)、登记走 6xx.2 的 Install 纪律(指纹基线/
// 盘面零触碰)、输入形状门。发现面的差集/零写钉在 discovery_test.go。

import (
	"context"
	"os"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// importSpec 组一个默认合法的导入输入(各钉测按需改字段)。
func importSpec(name, composePath, project string, ids ...string) ImportRunningSpec {
	return ImportRunningSpec{Name: name, ComposePath: composePath, Project: project, ContainerIDs: ids}
}

func TestImportRunningRegistersExternalCompose(t *testing.T) {
	extRoot := t.TempDir()
	h := newHarness(t)
	externalFile := extRoot + "/tunnel.yaml"
	content := "services:\n  tunnel:\n    image: busybox\n"
	h.installExternalFile(t, externalFile, content)
	h.svc.observer = okObserver(
		EngineContainer{ID: "bbbbbbbbbbbb", Name: "tunnel-1", Image: "cloudflare/cloudflared",
			State: "running", Project: "cloudflared", ComposePath: externalFile},
	)

	app, err := h.svc.ImportRunning(context.Background(),
		importSpec("tunnel", externalFile, "cloudflared", "bbbbbbbbbbbb"))
	if err != nil {
		t.Fatalf("import: %v", err)
	}

	// 登记 = 6xx.2 的 ExternalCompose 行:原文件路径、内容指纹基线、
	// 无数据目录(导入不创建盘面)。
	if app.Kind != KindExternalCompose || app.Status != StatusActive {
		t.Fatalf("imported app = %+v", app)
	}
	if app.ComposePath != externalFile {
		t.Fatalf("compose path = %q, want the user's original file", app.ComposePath)
	}
	if app.ComposeFingerprint != sha256Hex(content) {
		t.Fatalf("fingerprint = %q, want sha256 of the declared content", app.ComposeFingerprint)
	}
	if app.DataDir != "" {
		t.Fatalf("import created a data dir it does not own: %q", app.DataDir)
	}
	// 用户原文件零触碰(字节级)。
	if got, rerr := os.ReadFile(externalFile); rerr != nil || string(got) != content {
		t.Fatalf("external file modified by import (err=%v)", rerr)
	}
	// 观察腿恰好一次:导入唯一的引擎交互是一条只读腿(零引擎写路径)。
	if h.svc.observer.(*fakeObserver).calls != 1 {
		t.Fatalf("observer calls = %d, want exactly 1 read leg", h.svc.observer.(*fakeObserver).calls)
	}
}

func TestImportRunningIdentityAnchorExact(t *testing.T) {
	extRoot := t.TempDir()
	h := newHarness(t)
	externalFile := extRoot + "/app.yaml"
	h.installExternalFile(t, externalFile, "services:\n  app:\n    image: busybox\n")

	cases := []struct {
		name    string
		listing []EngineContainer
		confirm []string
	}{
		{
			name:    "container replaced under the same project (同名重建)",
			listing: []EngineContainer{{ID: "ffffffffffff", State: "running", Project: "p", ComposePath: externalFile}},
			confirm: []string{"aaaaaaaaaaaa"},
		},
		{
			name: "one extra container joined",
			listing: []EngineContainer{
				{ID: "aaaaaaaaaaaa", State: "running", Project: "p", ComposePath: externalFile},
				{ID: "bbbbbbbbbbbb", State: "running", Project: "p", ComposePath: externalFile},
			},
			confirm: []string{"aaaaaaaaaaaa"},
		},
		{
			name:    "confirmed container no longer running",
			listing: []EngineContainer{{ID: "aaaaaaaaaaaa", State: "running", Project: "p", ComposePath: externalFile}},
			confirm: []string{"aaaaaaaaaaaa", "bbbbbbbbbbbb"},
		},
	}
	for _, tc := range cases {
		h2 := newHarness(t)
		h2.svc.observer = okObserver(tc.listing...)
		_, err := h2.svc.ImportRunning(context.Background(),
			importSpec("app", externalFile, "p", tc.confirm...))
		wantCode(t, err, errs.CodeDependencyBlocked)
		apps, lerr := h2.svc.ListApps(context.Background())
		if lerr != nil || len(apps) != 0 {
			t.Fatalf("%s: refused import left rows: %+v err=%v", tc.name, apps, lerr)
		}
	}
}

func TestImportRunningProjectVanished(t *testing.T) {
	h := newHarness(t)
	h.svc.observer = okObserver()
	_, err := h.svc.ImportRunning(context.Background(),
		importSpec("app", "/srv/x/compose.yaml", "gone", "aaaaaaaaaaaa"))
	wantCode(t, err, errs.CodeNotFound)
}

func TestImportRunningEvidenceCorroboration(t *testing.T) {
	extRoot := t.TempDir()
	h := newHarness(t)
	externalFile := extRoot + "/one.yaml"
	h.installExternalFile(t, externalFile, "services:\n  a:\n    image: busybox\n")
	other := extRoot + "/two.yaml"
	h.installExternalFile(t, other, "services:\n  b:\n    image: busybox\n")

	// 容器实际跑的声明与确认路径不一致:拒绝登记。
	h.svc.observer = okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", State: "running", Project: "p", ComposePath: other},
	)
	_, err := h.svc.ImportRunning(context.Background(),
		importSpec("app", externalFile, "p", "aaaaaaaaaaaa"))
	wantCode(t, err, errs.CodeDependencyBlocked)

	// 多文件证据:单声明不可证,拒绝登记。
	h.svc.observer = okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", State: "running", Project: "p",
			ComposePath: externalFile, MultiFileCompose: true},
	)
	_, err = h.svc.ImportRunning(context.Background(),
		importSpec("app", externalFile, "p", "aaaaaaaaaaaa"))
	wantCode(t, err, errs.CodeDependencyBlocked)
}

func TestImportRunningOneRegistrationPerInstance(t *testing.T) {
	extRoot := t.TempDir()
	h := newHarness(t)
	externalFile := extRoot + "/dup.yaml"
	h.installExternalFile(t, externalFile, "services:\n  d:\n    image: busybox\n")
	h.svc.observer = okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", State: "running", Project: "dup", ComposePath: externalFile},
	)
	if _, err := h.svc.ImportRunning(context.Background(),
		importSpec("first", externalFile, "dup", "aaaaaaaaaaaa")); err != nil {
		t.Fatalf("first import: %v", err)
	}

	// 同一路径二次导入:写事务内守卫拒绝(一实例一登记)。
	h.svc.observer = okObserver(
		EngineContainer{ID: "bbbbbbbbbbbb", State: "running", Project: "dup2", ComposePath: externalFile},
	)
	_, err := h.svc.ImportRunning(context.Background(),
		importSpec("second", externalFile, "dup2", "bbbbbbbbbbbb"))
	wantCode(t, err, errs.CodeAlreadyExists)

	// 目标项目已是某管理实例的派生项目名:ALREADY_EXISTS。
	managed := h.mustInstall("managed", "services:\n  m:\n    image: busybox\n")
	h.svc.observer = okObserver(
		EngineContainer{ID: "cccccccccccc", State: "running",
			Project: "m-" + managed.UID, ComposePath: externalFile},
	)
	_, err = h.svc.ImportRunning(context.Background(),
		importSpec("third", externalFile, "m-"+managed.UID, "cccccccccccc"))
	wantCode(t, err, errs.CodeAlreadyExists)
}

func TestImportRunningInstallDisciplinePassThrough(t *testing.T) {
	extRoot := t.TempDir()
	h := newHarness(t)
	externalFile := extRoot + "/passthrough.yaml"
	h.installExternalFile(t, externalFile, "services:\n  x:\n    image: busybox\n")
	h.svc.observer = okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", State: "running", Project: "p", ComposePath: externalFile},
	)

	// 名字撞 Active 行:Install 的 partial UNIQUE 逐字上抛。
	if _, err := h.svc.Install(context.Background(), InstallSpec{
		Name: "taken", Kind: KindGeneric, ComposeContent: "services:\n  g:\n    image: busybox\n",
	}); err != nil {
		t.Fatal(err)
	}
	_, err := h.svc.ImportRunning(context.Background(),
		importSpec("taken", externalFile, "p", "aaaaaaaaaaaa"))
	wantCode(t, err, errs.CodeAlreadyExists)

	// 声明文件在重验之后、登记之前消失:Install 的 stat NOT_FOUND 逐字上抛。
	h2 := newHarness(t)
	ghost := h2.dataRoot + "/../ghost.yaml"
	h2.svc.observer = okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", State: "running", Project: "p", ComposePath: ghost},
	)
	_, err = h2.svc.ImportRunning(context.Background(),
		importSpec("app", ghost, "p", "aaaaaaaaaaaa"))
	wantCode(t, err, errs.CodeNotFound)
}

func TestImportRunningRefusesCrossBoundaryNetworks(t *testing.T) {
	cases := []struct {
		name string
		decl string
		want string
	}{
		{
			name: "external network reference",
			decl: "services:\n  web:\n    image: busybox\n    networks:\n      - shared\nnetworks:\n  shared:\n    external: true\n",
			want: "external network",
		},
		{
			name: "network_mode host",
			decl: "services:\n  web:\n    image: busybox\n    network_mode: host\n",
			want: "network_mode",
		},
		{
			name: "network_mode container share",
			decl: "services:\n  web:\n    image: busybox\n    network_mode: container:other-app-1\n",
			want: "network_mode",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			extRoot := t.TempDir()
			h := newHarness(t)
			externalFile := extRoot + "/xnet.yaml"
			h.installExternalFile(t, externalFile, tc.decl)
			h.svc.observer = okObserver(
				EngineContainer{ID: "aaaaaaaaaaaa", State: "running", Project: "p", ComposePath: externalFile},
			)

			_, err := h.svc.ImportRunning(context.Background(),
				importSpec("xnet", externalFile, "p", "aaaaaaaaaaaa"))
			wantCode(t, err, errs.CodeSchemaInvalid)
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("rejection does not carry the network reason %q: %v", tc.want, err)
			}
			// 用户原文件逐字节不动(导入不转换;拒绝更不动)。
			if got, rerr := os.ReadFile(externalFile); rerr != nil || string(got) != tc.decl {
				t.Fatalf("refused import touched the user file: %q %v", got, rerr)
			}
			// 拒绝即无登记:管理册零行。
			apps, lerr := h.svc.ListApps(context.Background())
			if lerr != nil || len(apps) != 0 {
				t.Fatalf("refused import left rows: %+v err=%v", apps, lerr)
			}
		})
	}
}

func TestImportRunningNilObserver(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.ImportRunning(context.Background(),
		importSpec("app", "/srv/x/compose.yaml", "p", "aaaaaaaaaaaa"))
	wantCode(t, err, errs.CodeDependencyBlocked)
}

func TestImportRunningThreeValuePassthrough(t *testing.T) {
	h := newHarness(t)
	h.svc.observer = &fakeObserver{known: false}
	_, err := h.svc.ImportRunning(context.Background(),
		importSpec("app", "/srv/x/compose.yaml", "p", "aaaaaaaaaaaa"))
	wantCode(t, err, errs.CodeInternal)

	podman := errs.E(errs.CodeUnsupported, "the podman docker-emulation layer is unsupported")
	h.svc.observer = &fakeObserver{known: false, err: podman}
	_, err = h.svc.ImportRunning(context.Background(),
		importSpec("app", "/srv/x/compose.yaml", "p", "aaaaaaaaaaaa"))
	wantCode(t, err, errs.CodeUnsupported)
}

func TestImportRunningSpecValidation(t *testing.T) {
	extRoot := t.TempDir()
	h := newHarness(t)
	h.svc.observer = okObserver()
	externalFile := extRoot + "/v.yaml"
	h.installExternalFile(t, externalFile, "services:\n  v:\n    image: busybox\n")

	cases := []struct {
		name string
		spec ImportRunningSpec
	}{
		{"empty name", importSpec("  ", externalFile, "p", "aaaaaaaaaaaa")},
		{"relative compose path", importSpec("app", "rel/compose.yaml", "p", "aaaaaaaaaaaa")},
		{"empty project", importSpec("app", externalFile, "", "aaaaaaaaaaaa")},
		{"NUL project", importSpec("app", externalFile, "p\x00q", "aaaaaaaaaaaa")},
		{"no confirmed ids", importSpec("app", externalFile, "p")},
		{"bad id shape", importSpec("app", externalFile, "p", "ABCDEF")},
		{"short id", importSpec("app", externalFile, "p", "abc")},
	}
	for _, tc := range cases {
		_, err := h.svc.ImportRunning(context.Background(), tc.spec)
		wantCode(t, err, errs.CodeSchemaInvalid)
	}

	// 合法形状:重复 ID 去重后接受(集合语义)。
	h.svc.observer = okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", State: "running", Project: "p", ComposePath: externalFile},
	)
	if _, err := h.svc.ImportRunning(context.Background(),
		importSpec("app", externalFile, "p", "aaaaaaaaaaaa", "aaaaaaaaaaaa")); err != nil {
		t.Fatalf("deduped ids refused: %v", err)
	}
}

func TestInstallExternalComposeDuplicatePathGuard(t *testing.T) {
	extRoot := t.TempDir()
	// 写事务内守卫对 6xx.2 的直接 Install 路径同样生效(同一声明路径
	// 不能登记两份;守卫在事务内,竞态免疫)。
	h := newHarness(t)
	externalFile := extRoot + "/guard.yaml"
	h.installExternalFile(t, externalFile, "services:\n  g:\n    image: busybox\n")
	if _, err := h.svc.Install(context.Background(), InstallSpec{
		Name: "first", Kind: KindExternalCompose, ComposePath: externalFile,
	}); err != nil {
		t.Fatalf("first install: %v", err)
	}
	_, err := h.svc.Install(context.Background(), InstallSpec{
		Name: "second", Kind: KindExternalCompose, ComposePath: externalFile,
	})
	wantCode(t, err, errs.CodeAlreadyExists)
}
