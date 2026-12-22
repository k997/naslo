package apps

// discovery_vertical_test.go — 发现/导入全链真引擎竖切(naslo-6xx.15
// 验收「docker 在场真竖切」)。真 docker 子进程全链:
//
//	外部 compose 项目 ×2(docker compose CLI 直接起,不经 NAS)→
//	真 provider + 测试侧适配器注入域 →
//	DiscoverExternal(管理实例排除、外部候选呈现)→ 用户显式导入 A
//	(身份锚回传)→ 登记为 ExternalCompose(A 的容器原样运行 = 导入是
//	登记不是接管)→ 再发现(A 因复用一份登记消失,B 仍在且容器仍在运行
//	= 非选择零触碰)→ 二次导入 ALREADY_EXISTS → 过期身份锚 typed 拒绝。
//
// 门控与镜像纪律同 catalog_vertical_test.go:binary + daemon + 本地缓存
// busybox:latest,无网主机 skip 登记,不真拉外网镜像。依赖方向:本包的
// 测试文件不能 import appsruntime(它 import 本包,test 编译期成环)——
// 适配器同 catalog_vertical_test.go 先例存在于本测试文件;生产适配器
// (appsruntime.NewObserver)由 cmd/nasd 的真引擎装配测试
// (TestAppsRuntimeAssemblyWithRealEngine)回验,编译期钉满足端口。域
// 生产文件零 providers import 的纪律不变(本文件是测试)。

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/providers/container"
)

// verticalExternalCompose 是要经 NAS 登记/安装的外部项目声明(单服务
// busybox 睡眠;服务名带项目区分,便于容器辨认)。默认网络词形(无
// network_mode):naslo-lps5 后 bridge/none 安装准入即拒,经 NAS 的声明
// 必须是项目自有网形态(A 被导入、managed 被安装,都过网络面准入门)。
//
// 地址池代价登记(naslo-ndvs):默认词形 = compose 派生项目自有网,A 与
// managed 各占一个项目子网——这是准入门(应用隔离 scope)本身的代价,
// 不是 fixture 可以用词形规避的形状。两条最小改法均不可行:
//   - A/managed 共享一网:跨项目共享网络须 external:true,准入门按越界
//     附着拒绝(refuseCrossBoundaryNetworks);A/managed 同项目则毁掉
//     「managed 按派生项目锚被排除、extverta 是外部候选」的核心语义;
//   - A/managed 用默认网桥词形:导入路径走 Install 预检(import.go
//     installWithAudit→precheckInstall),bridge 词形即 typed 拒绝——
//     无「合法安装路径」可用(B 的零成本形状只属于绝不经 NAS 的非选择
//     对照)。
//
// 故保留现形状:A/managed 各占一子网(共 2),B 零占用;钉测见
// TestDiscoveryImportVerticalRealDocker 的 fixture 子网数断言。地址池
// 完全子网化主机上 A/managed 的 up 会在网络创建处失败(naslo-1d15 验收
// 对这两栈不再成立的已登记代价)。
func verticalExternalCompose(service string) string {
	return fmt.Sprintf(`services:
  %s:
    image: %s
    command: ["sleep", "600"]
`, service, verticalImage)
}

// verticalAmbientCompose 是非选择对照(B)的声明:network_mode: bridge
// 复用环境默认网桥、不占项目子网(naslo-1d15 地址池纪律)。B 只被发现、
// 绝不经 NAS 登记,不过安装准入门;发现面的可导入标注是证据性的,
// 真实准入在导入动词(该词形真去导入会被 typed 拒绝——正是准入门语义)。
func verticalAmbientCompose(service string) string {
	return fmt.Sprintf(`services:
  %s:
    image: %s
    network_mode: bridge
    command: ["sleep", "600"]
`, service, verticalImage)
}

// upExternalProject 用 docker compose CLI 直接起一个外部项目(不经 NAS;
// -p 显式项目名,标签里的 config_files 指向该文件——发现/导入的采证
// 字节源)。
func upExternalProject(t *testing.T, bin, dir, project, decl string) string {
	t.Helper()
	composePath := filepath.Join(dir, "compose.yaml")
	writeFile(t, composePath, decl)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "compose", "-f", composePath, "-p", project,
		"up", "-d", "--pull", "never").CombinedOutput()
	if err != nil {
		t.Fatalf("up external project %s: %v (%s)", project, err, out)
	}
	return composePath
}

// downExternalProject 拆外部项目(测试清理;失败只记日志,不掩真实断言)。
func downExternalProject(t *testing.T, bin, composePath, project string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, bin, "compose", "-f", composePath, "-p", project,
		"down").CombinedOutput(); err != nil {
		t.Logf("cleanup external project %s: %v (%s)", project, err, out)
	}
}

// engineProjectContainerIDs 以引擎自己的 ps 面读回一个项目的运行容器
// ID(竖切的写后观察面;不经被测代码)。
func engineProjectContainerIDs(t *testing.T, bin, project string) []string {
	t.Helper()
	out, err := exec.Command(bin, "ps", "--format", "json",
		"--filter", "label=com.docker.compose.project="+project).Output()
	if err != nil {
		t.Fatalf("engine ps for %s: %v", project, err)
	}
	var ids []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		var row struct {
			ID string `json:"ID"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("engine ps line %q: %v", line, err)
		}
		ids = append(ids, row.ID)
	}
	return ids
}

// testEngineObserver 是测试侧的 EngineObserver 适配器(container.Provider
// → apps.EngineObserver;与 catalog_vertical_test.go 的 providerRuntime
// 同款先例:字段逐字搬运,零折算)。
type testEngineObserver struct{ p *container.Provider }

func (a testEngineObserver) EngineContainers(ctx context.Context) EngineContainersReceipt {
	r, err := a.p.EngineContainers(ctx)
	out := EngineContainersReceipt{Known: r.Known, Err: r.Err}
	if out.Err == nil && err != nil {
		out.Err = err
	}
	for _, c := range r.Observed {
		out.Containers = append(out.Containers, EngineContainer{
			ID: c.ID, Name: c.Name, Image: c.Image, State: c.State,
			Project: c.Project, ComposePath: c.ComposePath, MultiFileCompose: c.MultiFileCompose,
		})
	}
	return out
}

func (a testEngineObserver) ProjectName(appID string) string {
	return container.ProjectName(appID)
}

// engineProjectNetworkCount 以引擎自己的 network 面读回一个 compose 项目
// 占用的网络数(naslo-ndvs 钉测的观察面;不经被测代码)。默认词形项目各
// 占一张(<project>_default);network_mode: bridge 的项目零占用(复用
// 环境默认网桥,不建项目网)。docker 29.2.1 实机钉死:label 值过滤精确
// 匹配项目,缺席项目为 0。
func engineProjectNetworkCount(t *testing.T, bin, project string) int {
	t.Helper()
	out, err := exec.Command(bin, "network", "ls", "--format", "{{.Name}}",
		"--filter", "label=com.docker.compose.project="+project).Output()
	if err != nil {
		t.Fatalf("engine network ls for %s: %v", project, err)
	}
	return len(strings.Fields(string(out)))
}

func TestDiscoveryImportVerticalRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	h := newHarness(t)
	ctx := context.Background()

	// 外部世界:两个 compose 项目(A 将被用户选择导入;B 是非选择的对照,
	// 复用环境默认网桥不占项目子网)。A 用默认词形——导入要过安装准入门
	//(A/managed 各占一子网的地址池代价登记在 verticalExternalCompose
	// 注释,naslo-ndvs)。
	extDir := t.TempDir()
	composeA := upExternalProject(t, bin, filepath.Join(extDir, "a"), "extverta",
		verticalExternalCompose("sleeper-a"))
	t.Cleanup(func() { downExternalProject(t, bin, composeA, "extverta") })
	composeB := upExternalProject(t, bin, filepath.Join(extDir, "b"), "extvertb",
		verticalAmbientCompose("sleeper-b"))
	t.Cleanup(func() { downExternalProject(t, bin, composeB, "extvertb") })

	// 管理册:naslo 自己的应用(真引擎 up;容器带派生项目锚)。
	managed, err := h.svc.Install(ctx, InstallSpec{
		Name: "managed-vert", Kind: KindGeneric, ComposeContent: verticalExternalCompose("managed"),
	})
	if err != nil {
		t.Fatalf("install managed: %v", err)
	}
	reg := container.NewMapRegistry()
	if err := reg.Register(container.Spec{AppID: managed.UID, ComposeFile: managed.ComposePath}); err != nil {
		t.Fatal(err)
	}
	p, err := container.New(container.Config{Bin: bin, Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	// 适配器经真引擎回验:Runtime(生命周期)+ Observer(发现/导入)
	// 是同一 provider 的两个投影(观察腿首次调用同时完成引擎身份探测)。
	h.installRuntime(providerRuntime{p: p})
	if _, err := h.svc.Start(ctx, managed.UID); err != nil {
		t.Fatalf("start managed: %v", err)
	}
	h.svc.observer = testEngineObserver{p: p}
	t.Cleanup(func() {
		if _, err := h.svc.Stop(ctx, managed.UID); err != nil {
			t.Logf("cleanup managed stop: %v", err)
		}
	})

	// fixture 子网数钉测(naslo-ndvs):三栈起齐后按引擎自己的 network 面
	// 清点——A/managed 各占恰好一张项目网(准入门的必然代价,见
	// verticalExternalCompose 注释的登记),B 复用环境默认网桥零占用
	//(naslo-1d15 纪律的存活部分)。地址池足迹合计 2,防 fixture 无意识
	// 膨胀(新栈/词形回退都要有意识地过这条断言)。
	if n := engineProjectNetworkCount(t, bin, "extverta"); n != 1 {
		t.Fatalf("external A occupies %d project network(s), want exactly 1", n)
	}
	if n := engineProjectNetworkCount(t, bin, "extvertb"); n != 0 {
		t.Fatalf("ambient B occupies %d project network(s), want 0 (default-bridge reuse, naslo-1d15)", n)
	}
	if n := engineProjectNetworkCount(t, bin, container.ProjectName(managed.UID)); n != 1 {
		t.Fatalf("managed occupies %d project network(s), want exactly 1", n)
	}

	// 发现:外部候选呈现(不自动接管;管理实例按派生项目锚排除)。
	v, err := h.svc.DiscoverExternal(ctx)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	byProject := map[string]ExternalCandidate{}
	for _, c := range v.Candidates {
		byProject[c.Project] = c
	}
	managedAnchor := container.ProjectName(managed.UID)
	if _, leak := byProject[managedAnchor]; leak {
		t.Fatalf("managed project %s leaked into candidates", managedAnchor)
	}
	candA, ok := byProject["extverta"]
	if !ok || !candA.Importable || candA.ComposePath != composeA || len(candA.ContainerIDs) == 0 {
		t.Fatalf("candidate A = %+v (want importable with evidence)", candA)
	}
	candB, ok := byProject["extvertb"]
	if !ok || !candB.Importable {
		t.Fatalf("candidate B = %+v (want present and importable, 非选择的对照)", candB)
	}

	// 用户显式导入 A:身份锚 = 候选回传的容器 ID 全集。
	imported, err := h.svc.ImportRunning(ctx, ImportRunningSpec{
		Name: "imported-a", ComposePath: candA.ComposePath, Project: candA.Project,
		ContainerIDs: candA.ContainerIDs,
	})
	if err != nil {
		t.Fatalf("import A: %v", err)
	}
	if imported.Kind != KindExternalCompose || imported.ComposePath != composeA {
		t.Fatalf("imported = %+v", imported)
	}
	// 导入是登记不是接管:A 的容器原样运行(引擎自己的 ps 面读回)。
	if ids := engineProjectContainerIDs(t, bin, "extverta"); len(ids) != len(candA.ContainerIDs) {
		t.Fatalf("candidate A containers after import = %v, want untouched %v", ids, candA.ContainerIDs)
	}

	// 二次导入同一实例:一实例一登记,ALREADY_EXISTS。
	_, err = h.svc.ImportRunning(ctx, ImportRunningSpec{
		Name: "imported-a-again", ComposePath: composeA, Project: "extverta",
		ContainerIDs: candA.ContainerIDs,
	})
	wantCode(t, err, errs.CodeAlreadyExists)

	// 再发现:A 因复用一份登记不再列为候选;B(非选择)仍在且容器仍在
	// 运行——导入零波及,非选择零触碰。
	v2, err := h.svc.DiscoverExternal(ctx)
	if err != nil {
		t.Fatalf("rediscover: %v", err)
	}
	foundB := false
	for _, c := range v2.Candidates {
		if c.Project == "extverta" {
			t.Fatalf("imported instance A listed as external again: %+v", v2.Candidates)
		}
		if c.Project == "extvertb" {
			foundB = true
		}
	}
	if !foundB {
		t.Fatalf("unselected candidate B vanished after importing A: %+v (非选择零触碰被破坏)", v2.Candidates)
	}
	if ids := engineProjectContainerIDs(t, bin, "extvertb"); len(ids) == 0 {
		t.Fatal("candidate B containers no longer running: the import touched an unselected project")
	}

	// 身份锚防同名继承:确认锚不匹配运行容器 → typed 拒绝,零行。
	bad := ImportRunningSpec{
		Name: "adopt-ghost", ComposePath: composeB, Project: "extvertb",
		ContainerIDs: []string{"000000000000"},
	}
	if _, err := h.svc.ImportRunning(ctx, bad); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("stale identity anchor = %v, want typed DEPENDENCY_BLOCKED", err)
	}
}
