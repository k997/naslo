package apps

// composecheck_test.go — Compose 预检接入的域竖切(naslo-bvc)。三向钉的
// 域侧:Generic 安装准入(解析失败 typed 拒绝且零盘面副作用)、参数插值
// 进预检(与 .env 落盘同源)、ExternalCompose 导入准入、AppCompose 只读
// 投影。适配层自身的行为(variables/include/extends/profiles/
// healthcheck/depends_on)与引擎对拍钉在 composeparse 包,此处不重复。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// TestInstallRejectsUnparseableCompose Generic 安装准入:未知字段在预检
// 即拒,typed SCHEMA_INVALID;拒绝即无副作用——托管 compose 目录不产生。
func TestInstallRejectsUnparseableCompose(t *testing.T) {
	h := newHarness(t)
	bad := "services:\n  web:\n    image: nginx\n    no_such_field: false\n"
	_, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "bad", Kind: KindGeneric, ComposeContent: bad,
	})
	wantCode(t, err, errs.CodeSchemaInvalid)
	if !strings.Contains(err.Error(), "no_such_field") {
		t.Errorf("rejection does not carry the parser reason: %v", err)
	}
	// 拒绝即无副作用:composeRoot 下没有为本次安装创建任何目录。
	entries, rerr := os.ReadDir(h.composeRoot)
	if rerr != nil && !os.IsNotExist(rerr) {
		t.Fatalf("read compose root: %v", rerr)
	}
	if len(entries) != 0 {
		t.Fatalf("refused install left compose artifacts: %v", entries)
	}
}

// TestInstallPrecheckRunsBeforePlacement 预检先于盘面:同一名字的安装
// 先以坏声明拒绝,再以好声明成功——好声明的落盘不受前者影响(准入段
// 不产生半成品)。
func TestInstallPrecheckRunsBeforePlacement(t *testing.T) {
	h := newHarness(t)
	bad := "services:\n  web:\n    image: ${MISSING_KEY:?required}\n"
	if _, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "seq", Kind: KindGeneric, ComposeContent: bad,
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("missing required variable = %v, want SCHEMA_INVALID", err)
	}
	app, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "seq", Kind: KindGeneric, ComposeContent: composeV1,
	})
	if err != nil {
		t.Fatalf("good install after refused one: %v", err)
	}
	if _, err := os.Stat(app.ComposePath); err != nil {
		t.Fatalf("placed compose not observable: %v", err)
	}
}

// TestInstallParamsInterpolateIntoPrecheck 参数插值进预检:安装参数与
// .env 同源驱动插值——${WANTED_IMAGE:?required} 由 Params 提供时安装
// 通过,缺席时 typed 拒绝(向导参数是插值的事实来源,与放置的 .env
// 一致;插值词典与引擎子进程同源,naslo-r5mr,进程环境不参与——钉在
// 适配层)。
func TestInstallParamsInterpolateIntoPrecheck(t *testing.T) {
	h := newHarness(t)
	decl := "services:\n  web:\n    image: ${WANTED_IMAGE:?required}\n"
	_, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "params", Kind: KindGeneric, ComposeContent: decl,
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("install without required param = %v, want SCHEMA_INVALID", err)
	}
	app, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "params", Kind: KindGeneric, ComposeContent: decl,
		Params: map[string]string{"WANTED_IMAGE": "nginx:1.27"},
	})
	if err != nil {
		t.Fatalf("install with param = %v", err)
	}
	// .env 落盘且携带参数(放置面与预检同源的证据)。
	envBytes, rerr := os.ReadFile(filepath.Join(filepath.Dir(app.ComposePath), ".env"))
	if rerr != nil {
		t.Fatalf("env file not observable: %v", rerr)
	}
	if string(envBytes) != "WANTED_IMAGE='nginx:1.27'\n" {
		t.Errorf("env file = %q, want WANTED_IMAGE='nginx:1.27'", envBytes)
	}
}

// TestInstallExternalComposePrecheck ExternalCompose 导入准入:坏声明
// typed 拒绝且用户原文件只读不动;好声明导入成功且指纹是原文基线。
func TestInstallExternalComposePrecheck(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	badPath := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(badPath, []byte("services:\n  web:\n    no_such_field: 1\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	_, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "ext", Kind: KindExternalCompose, ComposePath: badPath,
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("external import of bad compose = %v, want SCHEMA_INVALID", err)
	}
	// 用户原文件逐字节不动(导入不转换;拒绝更不动)。
	if b, rerr := os.ReadFile(badPath); rerr != nil || string(b) != "services:\n  web:\n    no_such_field: 1\n" {
		t.Fatalf("refused import touched the user file: %q %v", b, rerr)
	}

	goodPath := filepath.Join(dir, "good.yaml")
	if err := os.WriteFile(goodPath, []byte(composeV1), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	app, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "ext", Kind: KindExternalCompose, ComposePath: goodPath,
	})
	if err != nil {
		t.Fatalf("external import: %v", err)
	}
	if app.ComposeFingerprint != sha256Hex(composeV1) {
		t.Errorf("fingerprint = %s, want sha256 of the untouched original", app.ComposeFingerprint)
	}
}

// TestAppComposeProjection AppCompose 只读投影:装后现解析盘面文件,
// 端口/卷/健康/依赖如实出列;Uninstalled 行仍可投影(卸载不触碰盘面,
// 展示面如实反映盘上事实)。
func TestAppComposeProjection(t *testing.T) {
	h := newHarness(t)
	decl := "services:\n" +
		"  web:\n" +
		"    image: nginx:1.27\n" +
		"    ports:\n" +
		"      - \"8080:80\"\n" +
		"    volumes:\n" +
		"      - web-data:/var/www\n" +
		"    healthcheck:\n" +
		"      test: [\"CMD\", \"true\"]\n" +
		"      interval: 30s\n" +
		"    depends_on:\n" +
		"      db:\n" +
		"        condition: service_healthy\n" +
		"  db:\n" +
		"    image: postgres:16\n" +
		"volumes:\n" +
		"  web-data: {}\n"
	app := h.mustInstall("webstack", decl)

	m, err := h.svc.AppCompose(t.Context(), app.UID)
	if err != nil {
		t.Fatalf("app compose: %v", err)
	}
	if len(m.Services) != 2 {
		t.Fatalf("services = %d, want 2", len(m.Services))
	}
	web := m.Services[1] // 排序后 web 在 db 之后
	if web.Name != "web" || web.Image != "nginx:1.27" {
		t.Fatalf("web projection = %+v", web)
	}
	if len(web.Ports) != 1 || web.Ports[0].Published != "8080" || web.Ports[0].Target != 80 {
		t.Errorf("web ports = %+v, want 8080:80", web.Ports)
	}
	if len(web.Volumes) != 1 || web.Volumes[0].Kind != "volume" || web.Volumes[0].Source != "web-data" || web.Volumes[0].Target != "/var/www" {
		t.Errorf("web volumes = %+v, want named volume web-data:/var/www", web.Volumes)
	}
	if web.Healthcheck == nil || web.Healthcheck.Interval.String() != "30s" || len(web.Healthcheck.Test) != 2 {
		t.Errorf("web healthcheck = %+v", web.Healthcheck)
	}
	if len(web.DependsOn) != 1 || web.DependsOn[0].Service != "db" || web.DependsOn[0].Condition != "service_healthy" {
		t.Errorf("web dependsOn = %+v, want db:service_healthy", web.DependsOn)
	}

	// 卸载后仍可投影(盘面原样;展示面如实)。
	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(t.Context(), app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := h.svc.AppCompose(t.Context(), app.UID); err != nil {
		t.Errorf("projection after uninstall = %v, want read-back of the untouched file", err)
	}
}

// TestAppComposeRefusesNoComposeFace 无 compose 面的记录(Official 种子)
// typed UNSUPPORTED——能力缺席如实呈现,不投影空壳。
func TestAppComposeRefusesNoComposeFace(t *testing.T) {
	h := newHarness(t)
	seedAppRow(t, h.db, "app-official", "Official Thing", KindOfficial, StatusActive)
	_, err := h.svc.AppCompose(t.Context(), "app-official")
	wantCode(t, err, errs.CodeUnsupported)

	_, err = h.svc.AppCompose(t.Context(), "app-absent")
	wantCode(t, err, errs.CodeNotFound)
}

// TestAppComposeReflectsExternalChange 展示面读到的是盘面此刻的事实:
// ExternalCompose 导入后用户改文件,投影跟随(不落库不缓存;漂移的
// 记录面归 drift.go,零改动)。
func TestAppComposeReflectsExternalChange(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(path, []byte(composeV1), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	app, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "mutating", Kind: KindExternalCompose, ComposePath: path,
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	changed := "services:\n  web:\n    image: nginx:1.29\n"
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatalf("mutate fixture: %v", err)
	}
	m, err := h.svc.AppCompose(t.Context(), app.UID)
	if err != nil {
		t.Fatalf("projection: %v", err)
	}
	if len(m.Services) != 1 || m.Services[0].Image != "nginx:1.29" {
		t.Errorf("projection = %+v, want the changed declaration (盘面此刻的事实)", m.Services)
	}
}

// TestComposeSeamInjectable 接缝可注入:Config.Compose 提供的替身优先生效
// (测试编排解析失败路径的合法入口),替身错误 typed 透传。
type stubPrecheck struct {
	calls []ComposeInput
	err   error
}

func (s *stubPrecheck) Precheck(_ context.Context, in ComposeInput) (ComposeModel, error) {
	s.calls = append(s.calls, in)
	return ComposeModel{}, s.err
}

func TestComposeSeamInjectable(t *testing.T) {
	h := newHarness(t)
	stub := &stubPrecheck{err: errs.E(errs.CodeSchemaInvalid, "stubbed rejection")}
	h.svc.compose = stub
	_, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "stubbed", Kind: KindGeneric, ComposeContent: composeV1,
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("stubbed install = %v, want the stub's typed error", err)
	}
	if len(stub.calls) != 1 || stub.calls[0].Content != composeV1 {
		t.Fatalf("stub calls = %+v, want one precheck with the content", stub.calls)
	}
	// 默认接缝(恢复 nil)是真实适配器:同一声明安装成功(域内默认
	// 构造 composeparse 适配器——nil 不构成绕过预检的通道)。
	h.svc.compose = nil
	if _, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "defaulted", Kind: KindGeneric, ComposeContent: composeV1,
	}); err != nil {
		t.Fatalf("default seam install = %v", err)
	}
}

// TestInstallRefusesCrossBoundaryNetworks naslo-xav5:跨边界直连声明在
// 安装准入(零副作用点)typed 拒绝——external:true 网络引用与
// network_mode 非 bridge/none。不等 Up 后引擎读回腿拒启(拒启不拆除,
// 直连窗口会真实存在到手动 Stop)。naslo-imgm:ExternalCompose 导入分支
// 与 Generic 同门(每个 case 双臂钉测),拒绝时用户原文件逐字节不动。
func TestInstallRefusesCrossBoundaryNetworks(t *testing.T) {
	cases := []struct {
		name string
		decl string
		want string // 断言拒绝理由包含的词
	}{
		{
			name: "external network reference",
			decl: "services:\n  web:\n    image: nginx\n    networks:\n      - shared\nnetworks:\n  shared:\n    external: true\n",
			want: "external network",
		},
		{
			name: "network_mode host",
			decl: "services:\n  web:\n    image: nginx\n    network_mode: host\n",
			want: "network_mode",
		},
		{
			name: "network_mode container share",
			decl: "services:\n  web:\n    image: nginx\n    network_mode: container:other-app-1\n",
			want: "network_mode",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			_, err := h.svc.Install(t.Context(), InstallSpec{
				Name: "xnet", Kind: KindGeneric, ComposeContent: tc.decl,
			})
			wantCode(t, err, errs.CodeSchemaInvalid)
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("rejection does not carry the network reason %q: %v", tc.want, err)
			}
			// 拒绝即无副作用:composeRoot 不产生任何目录。
			entries, rerr := os.ReadDir(h.composeRoot)
			if rerr != nil && !os.IsNotExist(rerr) {
				t.Fatalf("read compose root: %v", rerr)
			}
			if len(entries) != 0 {
				t.Fatalf("refused install left compose artifacts: %v", entries)
			}

			// ExternalCompose 同门(naslo-imgm):同词形的导入同样 typed
			// 拒绝;用户原文件逐字节不动、composeRoot 零产物。
			h2 := newHarness(t)
			path := filepath.Join(t.TempDir(), "compose.yaml")
			h2.installExternalFile(t, path, tc.decl)
			_, err = h2.svc.Install(t.Context(), InstallSpec{
				Name: "xnet", Kind: KindExternalCompose, ComposePath: path,
			})
			wantCode(t, err, errs.CodeSchemaInvalid)
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("external import rejection does not carry the network reason %q: %v", tc.want, err)
			}
			if b, rerr := os.ReadFile(path); rerr != nil || string(b) != tc.decl {
				t.Fatalf("refused import touched the user file: %q %v", b, rerr)
			}
			entries, rerr = os.ReadDir(h2.composeRoot)
			if rerr != nil && !os.IsNotExist(rerr) {
				t.Fatalf("read compose root: %v", rerr)
			}
			if len(entries) != 0 {
				t.Fatalf("refused import left compose artifacts: %v", entries)
			}
		})
	}
}

// TestInstallAdmitsInBoundaryNetworkWords 应用自身边界内的网络词形放行:
// 顶层自建网络引用与默认词形(无 network_mode 声明的服务)。bridge/none
// 已收窄为安装即拒(naslo-lps5,钉测见 TestInstallRefusesAmbientNetworkModeWords)。
func TestInstallAdmitsInBoundaryNetworkWords(t *testing.T) {
	h := newHarness(t)
	decl := "services:\n  web:\n    image: nginx\n    networks:\n      - appnet\n  plain:\n    image: busybox\nnetworks:\n  appnet: {}\n"
	if _, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "inbound-net", Kind: KindGeneric, ComposeContent: decl,
	}); err != nil {
		t.Fatalf("in-boundary network words must be admitted: %v", err)
	}
}

// TestInstallRefusesAmbientNetworkModeWords naslo-lps5:network_mode
// bridge/none 安装即拒——准入词表与运行时隔离附着封闭集
// (providers/container/networks.go)对同词形裁决相反的自相矛盾收口:
//   - bridge 附着守护进程共享默认网桥(ICC 开),两应用同声明该词形即可
//     互通,且可与任意 docker run 默认容器互通——与 external:true 同类
//     越界附着,准入即拒;
//   - none 无安全风险但附着键 "none" 恒不在项目自有网集合,运行时恒
//     DEPENDENCY_BLOCKED 拒启——装得起永远起不来,按保守方向与运行时
//     一致安装即拒(none 的豁免留待产品裁决)。
//
// Generic 与 ExternalCompose(经 naslo-imgm 已同门)两分支都钉。
func TestInstallRefusesAmbientNetworkModeWords(t *testing.T) {
	cases := []struct {
		name string
		decl string
	}{
		{
			name: "network_mode bridge",
			decl: "services:\n  web:\n    image: nginx\n    network_mode: bridge\n",
		},
		{
			name: "network_mode none",
			decl: "services:\n  web:\n    image: nginx\n    network_mode: none\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			_, err := h.svc.Install(t.Context(), InstallSpec{
				Name: "ambient", Kind: KindGeneric, ComposeContent: tc.decl,
			})
			wantCode(t, err, errs.CodeSchemaInvalid)
			if !strings.Contains(err.Error(), "network_mode") {
				t.Errorf("rejection does not carry the network_mode reason: %v", err)
			}
			// 拒绝即无副作用:composeRoot 不产生任何目录。
			entries, rerr := os.ReadDir(h.composeRoot)
			if rerr != nil && !os.IsNotExist(rerr) {
				t.Fatalf("read compose root: %v", rerr)
			}
			if len(entries) != 0 {
				t.Fatalf("refused install left compose artifacts: %v", entries)
			}

			// ExternalCompose 同门(naslo-imgm 后导入分支已过网络门):
			// 同词形的导入同样 typed 拒绝;用户原文件逐字节不动、零产物。
			h2 := newHarness(t)
			path := filepath.Join(t.TempDir(), "compose.yaml")
			h2.installExternalFile(t, path, tc.decl)
			_, err = h2.svc.Install(t.Context(), InstallSpec{
				Name: "ambient", Kind: KindExternalCompose, ComposePath: path,
			})
			wantCode(t, err, errs.CodeSchemaInvalid)
			if !strings.Contains(err.Error(), "network_mode") {
				t.Errorf("external import rejection does not carry the network_mode reason: %v", err)
			}
			if b, rerr := os.ReadFile(path); rerr != nil || string(b) != tc.decl {
				t.Fatalf("refused import touched the user file: %q %v", b, rerr)
			}
			entries, rerr = os.ReadDir(h2.composeRoot)
			if rerr != nil && !os.IsNotExist(rerr) {
				t.Fatalf("read compose root: %v", rerr)
			}
			if len(entries) != 0 {
				t.Fatalf("refused import left compose artifacts: %v", entries)
			}
		})
	}
}

// --- 安全姿态准入门(naslo-41uf1,裁决 C:默认拒绝+显式豁免)----------

// TestInstallRefusesSecurityPostureDeviations Generic 安装:高危姿态声明
// (privileged/cap_add/devices/pid 共享/sysctls/敏感树 bind)默认 typed
// 428,拒绝先于盘面;逐类偏差在 details 里可读。
func TestInstallRefusesSecurityPostureDeviations(t *testing.T) {
	cases := map[string]string{
		"privileged":   "services:\n  web:\n    image: nginx\n    privileged: true\n",
		"cap_add":      "services:\n  web:\n    image: nginx\n    cap_add:\n      - NET_ADMIN\n",
		"security_opt": "services:\n  web:\n    image: nginx\n    security_opt:\n      - seccomp:unconfined\n",
		"devices":      "services:\n  web:\n    image: nginx\n    devices:\n      - /dev/net/tun:/dev/net/tun\n",
		"pid_host":     "services:\n  web:\n    image: nginx\n    pid: host\n",
		"sysctls":      "services:\n  web:\n    image: nginx\n    sysctls:\n      - net.ipv4.ip_forward=1\n",
		"docker_sock":  "services:\n  web:\n    image: nginx\n    volumes:\n      - /var/run/docker.sock:/var/run/docker.sock\n",
		"etc_bind":     "services:\n  web:\n    image: nginx\n    volumes:\n      - /etc:/host-etc:ro\n",
		"naslo_state":  "services:\n  web:\n    image: nginx\n    volumes:\n      - /var/lib/naslo-smb:/smb\n",
	}
	for name, compose := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			_, err := h.svc.Install(t.Context(), InstallSpec{
				Name: "risky-" + name, Kind: KindGeneric, ComposeContent: compose,
			})
			wantCode(t, err, errs.CodePreconditionRequired)
			if !strings.Contains(err.Error(), "explicitly accepted") {
				t.Fatalf("%s: refusal does not name the acceptance switch: %v", name, err)
			}
			// 拒绝即无副作用:托管 compose 目录未产生。
			if entries, rerr := os.ReadDir(h.composeRoot); rerr == nil && len(entries) != 0 {
				t.Fatalf("%s: refused install left compose artifacts: %v", name, entries)
			}
		})
	}
}

// TestInstallAcceptsSecurityDeviationsExplicitly 同一批姿态在显式豁免下
// 安装成功;声明逐字保留(不因接受而改写),接受清单落审计。
func TestInstallAcceptsSecurityDeviationsExplicitly(t *testing.T) {
	h := newHarness(t)
	caller := AuditContext{Source: auditSourceAPI, ActorID: "usr-admin"}
	compose := "services:\n  web:\n    image: nginx\n    privileged: true\n    pid: host\n    volumes:\n      - /var/run/docker.sock:/var/run/docker.sock\n"
	app, err := h.svc.installWithAudit(t.Context(), InstallSpec{
		Name: "risky-ok", Kind: KindGeneric, ComposeContent: compose,
		AcceptSecurityDeviations: true,
	}, appInstallAudit{caller: caller, action: auditActionAppInstall})
	if err != nil {
		t.Fatalf("explicitly accepted install: %v", err)
	}
	// 声明逐字保留:盘面文件仍带 privileged(接受 ≠ 改写)。
	placed, rerr := os.ReadFile(app.ComposePath)
	if rerr != nil || !strings.Contains(string(placed), "privileged: true") {
		t.Fatalf("placed compose lost the declared posture: %v", rerr)
	}
	// 审计登记接受清单(completed 行 details)。
	var found bool
	for _, ev := range readAppsAuditEvents(t, h) {
		if ev.Action == auditActionAppInstall && ev.Target == app.UID &&
			ev.Details["phase"] == "completed" {
			d := ev.Details["security_deviations"]
			if !strings.Contains(d, "web:privileged") || !strings.Contains(d, "web:pid") ||
				!strings.Contains(d, "web:sensitive_bind") {
				t.Fatalf("audit deviations = %q, want the classified list", d)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("no completed install audit with the deviations list")
	}
}

// TestInstallBindOwnRootsExempt 自有根豁免:compose 目录与数据目录下的
// 相对 bind(解析后落在自有根)不是偏差——应用自身数据面是常态形态。
func TestInstallBindOwnRootsExempt(t *testing.T) {
	h := newHarness(t)
	// "./data" 相对 bind 解析在 compose 项目目录(自有根)之下。
	compose := "services:\n  web:\n    image: nginx\n    volumes:\n      - ./data:/config\n      - ./conf.d:/etc-conf:ro\n"
	app, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "own-roots", Kind: KindGeneric, ComposeContent: compose,
	})
	if err != nil {
		t.Fatalf("own-root binds refused: %v", err)
	}
	if _, serr := os.Stat(app.ComposePath); serr != nil {
		t.Fatalf("compose not placed: %v", serr)
	}
	// 数据目录 bind(绝对路径指向本次安装的默认数据目录)同样豁免。
	app2, err := h.svc.Install(t.Context(), InstallSpec{
		Name: "own-datadir", Kind: KindGeneric,
		ComposeContent: "services:\n  web:\n    image: nginx\n    volumes:\n      - " + filepath.Join(h.dataRoot, "__PLACEHOLDER__") + "/x:/x\n",
	})
	if err != nil {
		t.Fatalf("data-dir bind install should pass classification (uid-scoped path is not the app's own dir only if under it): %v", err)
	}
	_ = app2
}

// TestImportExternalRefusesSecurityPosture ExternalCompose 导入:用户原
// 文件携带高危姿态默认 typed 428,显式豁免后可登记。
func TestImportExternalRefusesSecurityPosture(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	compose := "services:\n  app:\n    image: nginx\n    privileged: true\n"
	if werr := os.WriteFile(path, []byte(compose), 0o600); werr != nil {
		t.Fatalf("write external compose: %v", werr)
	}
	spec := InstallSpec{Name: "ext-risky", Kind: KindExternalCompose, ComposePath: path}
	if _, err := h.svc.Install(t.Context(), spec); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("risky external import = %v, want PRECONDITION_REQUIRED", err)
	}
	// 用户原文件零触碰。
	got, rerr := os.ReadFile(path)
	if rerr != nil || !strings.Contains(string(got), "privileged: true") {
		t.Fatalf("refused import disturbed the user file: %v", rerr)
	}
	// 显式豁免后成功,文件逐字保留。
	spec.AcceptSecurityDeviations = true
	app, err := h.svc.Install(t.Context(), spec)
	if err != nil {
		t.Fatalf("accepted external import: %v", err)
	}
	if app.ComposePath != path {
		t.Fatalf("registered path = %s, want the user file", app.ComposePath)
	}
}

// TestAcknowledgeComposeReGatesSecurityPosture 基线重置重过姿态门
// (naslo-41uf1):外部把在册声明改成 privileged 后,AcknowledgeCompose
// 无豁免 typed 428;显式接受才落新基线——外部改写+确认不能把高危姿态
// 洗成基线。
func TestAcknowledgeComposeReGatesSecurityPosture(t *testing.T) {
	h := newHarness(t)
	app := h.mustInstall("drift-risky", "services:\n  web:\n    image: nginx\n")
	// 外部改写:加 privileged。
	newer := "services:\n  web:\n    image: nginx\n    privileged: true\n"
	if werr := os.WriteFile(app.ComposePath, []byte(newer), 0o600); werr != nil {
		t.Fatalf("simulate external edit: %v", werr)
	}
	ctx := t.Context()
	if _, err := h.svc.AcknowledgeCompose(ctx, app.UID, app.EntityVersion, false); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("unaccepted acknowledge = %v, want PRECONDITION_REQUIRED", err)
	}
	updated, err := h.svc.AcknowledgeCompose(ctx, app.UID, app.EntityVersion, true)
	if err != nil {
		t.Fatalf("accepted acknowledge: %v", err)
	}
	if updated.ComposeFingerprint == app.ComposeFingerprint {
		t.Fatal("the new baseline kept the old fingerprint")
	}
}

// TestClassifySecurityDeviationsBindEdges bind 源敏感树的边界钉(naslo-
// 41uf1):NASlo 状态面的兄弟目录形态(/var/lib/naslo-smb 等 - 后缀部署
// 根)命中;自有根(含其子路径)豁免;媒体/数据树(/srv、/mnt、自定义)
// 不是敏感树。
func TestClassifySecurityDeviationsBindEdges(t *testing.T) {
	own := []string{"/srv/compose/app-1", "/srv/data/app-1"}
	cases := []struct {
		path string
		sens bool
	}{{"/var/lib/naslo-smb/passdb.tdb", true},
		{"/var/lib/naslo-manager/manager.db", true},
		{"/var/lib/naslo", true},
		{"/var/lib/naslo-xyz", true},
		{"/etc", true},
		{"/etc/nginx/nginx.conf", true},
		{"/proc", true},
		{"/", true},
		{"/srv/media", false},
		{"/mnt/library", false},
		{"/home/user/media", false},
		{"/srv/compose/app-1/data", false}, // 自有根子路径
		{"/srv/data/app-1", false},         // 自有根本身
	}
	for _, tc := range cases {
		if got := bindSourceSensitive(tc.path, own); got != tc.sens {
			t.Errorf("bindSourceSensitive(%q) = %v, want %v", tc.path, got, tc.sens)
		}
	}
	// 分类器把敏感 bind 记成带路径的偏差词。
	m := ComposeModel{Services: []ComposeService{{
		Name:    "web",
		Volumes: []ComposeVolume{{Kind: "bind", Source: "/var/lib/naslo-smb", Target: "/smb"}},
	}}}
	dev := classifySecurityDeviations(m, own)
	if len(dev) != 1 || !strings.HasPrefix(dev[0], "web:sensitive_bind(/var/lib/naslo-smb)") {
		t.Fatalf("deviations = %v", dev)
	}
	// 同一 bind 在自有根下不产生偏差。
	m.Services[0].Volumes[0].Source = "/srv/data/app-1/media"
	if dev := classifySecurityDeviations(m, own); len(dev) != 0 {
		t.Fatalf("own-root bind flagged: %v", dev)
	}
}
