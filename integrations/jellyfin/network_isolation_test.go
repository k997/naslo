package jellyfin

// network_isolation_test.go — 集成应用网络隔离实证(naslo-6xx.7;
// README §1「是否可被绕过必须以真实部署测试证明」/§11.3 网络验收的
// 网络隔离腿:真实部署策展 compose 后,断言隔离面以引擎实况为准)。
//
// 最小隔离模型(票面范围):每应用一个显式声明的 compose 网络
// (ComposeNetwork="app";docker compose 5.0.2 按顶层 networks 键生成
// 引擎网络名 <project>_app,本机 config 实测钉死),容器只进这张网;
// 对外只有策展声明过的发布端口(jellyfin 恰一条 ${JELLYFIN_PORT}:8096,
// 0.0.0.0 发布是入口契约)。跨应用直达由引擎的跨 bridge 隔离拒绝。
//
// 探测纪律(docker 29.2.1 + compose 5.0.2 + alpine:3.20 busybox 全部
// 实机钉死,lessons 原则 9,不凭文档):
//   - busybox wget 对「已连通但非 HTTP」的端口 exit≠0("error getting
//     response",实测钉出),对「已连通但 HTTP 4xx/5xx」也 exit≠0——
//     否定断言只看 exit code 会把「已连通」误判为「不可达」。故 HTTP
//     面探测按输出文本三分类:exit 0 = 可达;"download timed out"/
//     "can't connect to remote host" = 不可达(引擎跨 bridge 隔离是
//     DROP,实机文本即 download timed out);其余词面 = 已连通 = 隔离
//     被破坏。
//   - 非 HTTP 的 TCP 面(db/redis 类)用 busybox nc -z(open exit 0,
//     closed exit 1,实机钉死),不落 wget 陷阱。
//   - 跨网络否定断言前必须先以同网正探钉目标「确实在听」——否则
//     「不可达」是平凡真,不构成隔离证据。
//
// 隔离被破坏 vs 环境受限(不谎报 PASS):docker 二进制/守护进程/本地
// 缓存镜像缺失 → t.Skip(竖切纪律:测试不真拉外网镜像);探测基础设施
// 起不来 → t.Skip 带原因;探测跑起来且显示跨网络可达 → t.Fatal(隔离
// 被破坏,附探测原文)。宿主方向(bridge→宿主 INPUT)在宿主防火墙整体
// 丢弃的环境里不可裁决(实测:容器→网关 IP 任意端口超时,宿主自拨同
// 端口通)——该方向不构成模型断言:发布面「在听」以宿主侧拨号佐证,
// 容器侧观测 t.Logf 登记为环境事实,不折算成 PASS/FAIL。
//
// rootless Podman 形态(naslo-6xx.7 用户 2026-10-06 裁决:契约测试必须
// 加入 rootless Podman,并保留 Docker 形态覆盖;产品目标运行时,tests/vm
// nas-app 档 D6)TestJellyfinNetworkIsolationRootlessPodman:真实部署
// (引擎无 compose provider 时按策展声明逐面 run 复刻)→ 修前红正探先证
// (rootless 引擎默认跨网可达 = VM 轮腿3 真实产品级发现,探测方法对
// 「已连通」的捕获能力同轮自证)→ internal/platform/appnet 把成对 drop
// 规则集整批投放进实际承载转发的 rootless netns 并读回对账(不能确认
// 隔离 = Fatal,fail-closed 拒启语义的测试面)→ 同网正探仍可达(规则
// 在场下探测仍能捕获连通,否定断言非平凡)→ 跨网矩阵不可达 → 保留面
// 可用(同网在听/宿主 127.0.0.1 私有通路/LAN 面关闭/出网 ICMP)。宿主
// 无 podman 或非 rootless 会话 → t.Skip(宿主形态缺失 ≠ 隔离证据)。

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/platform/appnet"
)

// TestComposeCuratedNetworkDeclaration 是隔离模型的声明面钉测(无
// docker 也红):策展 compose 显式声明唯一应用网络,服务只进它;不借
// 引擎缺省(default 网络是项目名巧合,不是声明),不声明 external/
// host 网络面。
func TestComposeCuratedNetworkDeclaration(t *testing.T) {
	got, err := Compose("/nas/data/app-x", []MediaMount{{SharedFolderID: "sf_movies", HostPath: "/nas/media/library"}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	serviceNet := "    networks:\n      - " + ComposeNetwork + "\n"
	if !strings.Contains(got, serviceNet) {
		t.Fatalf("service does not join the declared app network %q:\n%s", ComposeNetwork, got)
	}
	if top := strings.Count(got, "\nnetworks:\n"); top != 1 {
		t.Fatalf("top-level networks declared %d times (want exactly 1):\n%s", top, got)
	}
	if !strings.Contains(got, "networks:\n  "+ComposeNetwork+": {}\n") {
		t.Fatalf("top-level app network %q not declared:\n%s", ComposeNetwork, got)
	}
	for _, forbidden := range []string{"default", "external", "network_mode", "host"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("curated network declaration declares forbidden surface %q:\n%s", forbidden, got)
		}
	}
}

// TestJellyfinNetworkIsolationRealDocker 真实部署策展 compose,断言:
// 引擎网络恰为 <project>_app(不是 default)、发布面恰为声明端口、
// 跨网络(应用间)HTTP/TCP 面不可达——否定断言全部以「目标在听」的
// 同网正探为前提。
func TestJellyfinNetworkIsolationRealDocker(t *testing.T) {
	bin := needDockerBinary(t)
	needCachedImage(t, Image)
	needCachedImage(t, probeImage)

	// ===== 部署面:策展 compose + .env(生产装配面同款:compose.yaml
	// 与 .env 同目录,值经 compose 原生插值进入声明)=====
	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	mediaDir := filepath.Join(base, "media")
	for _, d := range []string{
		dataDir, mediaDir,
		filepath.Join(dataDir, "config"), filepath.Join(dataDir, "cache"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	decl, err := Compose(dataDir, []MediaMount{{SharedFolderID: "sf_movies", HostPath: mediaDir}})
	if err != nil {
		t.Fatalf("curated compose: %v", err)
	}
	port := freePort(t)
	proj := testProjectName(t)
	env := fmt.Sprintf("%s=%d\n%s=%d:%d\n", EnvHostPort, port, EnvUser, os.Getuid(), os.Getgid())
	deployCuratedCompose(t, bin, base, proj, decl, env)

	name := proj + "-" + ID + "-1"
	waitRunning(t, bin, name)

	// ===== 断言一:引擎网络恰为 <project>_app(修前红:缺声明时容器
	// 落 <project>_default,本项目级默认网络是巧合隔离,不是声明)=====
	engineNet := proj + "_" + ComposeNetwork
	if out, err := exec.Command(bin, "network", "inspect", engineNet).CombinedOutput(); err != nil {
		t.Fatalf("declared app network %q does not exist in the engine (isolation is accidental, not declared): %v (%s)",
			engineNet, err, out)
	}
	if out, err := exec.Command(bin, "network", "inspect", proj+"_default").CombinedOutput(); err == nil {
		t.Fatalf("project still attached to the default network %q (declared network shadowed): %s", proj+"_default", out)
	}
	networksOf(t, bin, name, engineNet)

	// ===== 断言二:发布面恰为声明的入口端口(声明端口外不可达的
	// 引擎侧事实;面值从引擎读回,不从声明转抄)=====
	publishedPorts(t, bin, name, map[string]string{
		fmt.Sprintf("%d/tcp", ContainerHTTPPort): fmt.Sprintf("%d", port),
	})
	waitHostDial(t, port, "published entry face")

	// ===== 断言三:数据面在听(同网正探,兼作探测方法自证)=====
	ip := containerIP(t, bin, name, engineNet)
	waitProbeHTTP(t, bin, engineNet, ip, ContainerHTTPPort, HealthPath, 5*time.Minute)

	// ===== 断言四:跨网络(应用间)不可达 =====
	// 另一个应用的替身 = 独立 bridge 网络上的真 HTTP 监听面(nc 应答
	// 器;alpine:3.20 的 busybox 无 httpd applet,apk 装包需外网,竖切
	// 纪律禁拉)。先钉它在听,否定断言才非平凡。
	foreignNet := proj + "-foreign"
	mustRun(t, bin, "network", "create", foreignNet)
	t.Cleanup(func() { _ = exec.Command(bin, "network", "rm", foreignNet).Run() })
	foreignIP := startHTTPResponder(t, bin, foreignNet, proj+"-foreign-http", 8096)
	waitProbeHTTP(t, bin, foreignNet, foreignIP, 8096, "/", time.Minute)

	res := probeHTTP(t, bin, engineNet, foreignIP, 8096, "/")
	if res.reached {
		t.Fatalf("cross-network isolation broken: the app network reached a foreign network's HTTP face at %s:8096; probe: %s",
			foreignIP, res.raw)
	}
	res = probeHTTP(t, bin, foreignNet, ip, ContainerHTTPPort, HealthPath)
	if res.reached {
		t.Fatalf("cross-network isolation broken: a foreign network reached the app's HTTP face at %s:%d; probe: %s",
			ip, ContainerHTTPPort, res.raw)
	}

	// ===== 宿主面观测(环境受限处不折算)=====
	gateway := networkGateway(t, bin, engineNet)
	res = probeHTTP(t, bin, engineNet, gateway, port, HealthPath)
	if res.reached {
		// 容器侧宿主面可达的环境里,未发布端口必须仍不可达(否定断言
		// 的污染排查:先从宿主侧证明探测端口上没有别的监听者)。
		spare := freePort(t)
		if dialHost(t, spare) {
			t.Skipf("environment: an unrelated listener holds host port %d; the undeclared-port negative is not adjudicable", spare)
		}
		res := probeHTTP(t, bin, engineNet, gateway, spare, "/")
		if res.reached {
			t.Fatalf("host face exposes an undeclared port: gateway %s:%d answered from inside the app network; probe: %s",
				gateway, spare, res.raw)
		}
		t.Logf("host face observed from inside the app network: declared %d reachable, undeclared %d refused", port, spare)
	} else {
		// 宿主防火墙丢 bridge→宿主方向(本机实测形态):容器侧宿主面
		// 不可裁决。发布面在听已由宿主侧拨号佐证(waitHostDial);此处
		// 只登记环境事实,不折算成模型性质,不谎报 PASS/FAIL。
		t.Logf("environment: bridge-to-host INPUT is dropped by the host firewall (container-side probe of gateway %s timed out; host-side dial of 127.0.0.1:%d succeeded) — container-side host-face assertions are environment-bound here", gateway, port)
	}
}

// ===== 探测与部署机械(本文件局部;两集成各自持有一份,不建共享面)=====

// probeImage 是探测容器镜像(alpine busybox:wget/nc 探针)。
const probeImage = "alpine:3.20"

// probeResult 是一次探测的裁决:reached = 目标面已连通(TCP 层),raw
// 是探测原文(失败取证的唯一事实来源)。
type probeResult struct {
	reached bool
	raw     string
}

func needDockerBinary(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("docker")
	if err != nil {
		t.Skipf("docker binary not found (real-deployment isolation legs skip): %v", err)
	}
	if out, err := exec.Command(bin, "info", "--format", "ok").CombinedOutput(); err != nil {
		t.Skipf("docker daemon unreachable (real-deployment isolation legs skip): %v (%s)", err, out)
	}
	return bin
}

func needCachedImage(t *testing.T, image string) {
	t.Helper()
	out, err := exec.Command("docker", "images", "-q", image).Output()
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		t.Skipf("image %q not cached locally (real-deployment isolation legs skip): %v", image, err)
	}
}

// testProjectName 给出引擎项目名文法内的测试项目名(nas- + 16hex;与
// providers/container 的派生文法同形,引擎网络名即 <project>_<键>)。
func testProjectName(t *testing.T) string {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Skipf("environment: cannot derive a project name: %v", err)
	}
	return "nas-" + hex.EncodeToString(b[:])
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("environment: no free local port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// deployCuratedCompose 落盘策展声明与 .env(0600,凭据载体面同生产
// 规)并以引擎装配,注册 down 清理。
func deployCuratedCompose(t *testing.T, bin, dir, proj, decl, env string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(decl), 0o600); err != nil {
		t.Fatalf("write compose.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	args := []string{"compose", "-f", filepath.Join(dir, "compose.yaml"), "-p", proj, "up", "-d"}
	if out, err := exec.Command(bin, args...).CombinedOutput(); err != nil {
		t.Fatalf("compose up: %v (%s)", err, out)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		down := exec.CommandContext(ctx, bin, "compose", "-f",
			filepath.Join(dir, "compose.yaml"), "-p", proj, "down", "--volumes")
		if out, err := down.CombinedOutput(); err != nil {
			t.Logf("cleanup compose down: %v (%s)", err, out)
		}
	})
}

func waitRunning(t *testing.T, bin, name string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		out, err := exec.Command(bin, "inspect", "-f", "{{.State.Running}}", name).Output()
		if err == nil && strings.TrimSpace(string(out)) == "true" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("container %s never reached running: last=%q err=%v", name, strings.TrimSpace(string(out)), err)
		}
		time.Sleep(2 * time.Second)
	}
}

// networksOf 断言容器恰挂在声明的引擎网络上(多一张网 = 隔离声明被绕
// 过;少一张网 = 声明未生效)。
func networksOf(t *testing.T, bin, name, engineNet string) {
	t.Helper()
	out, err := exec.Command(bin, "inspect", "-f",
		"{{json .NetworkSettings.Networks}}", name).Output()
	if err != nil {
		t.Fatalf("inspect networks of %s: %v", name, err)
	}
	var nets map[string]json.RawMessage
	if err := json.Unmarshal(out, &nets); err != nil {
		t.Fatalf("decode networks of %s: %v (%s)", name, err, out)
	}
	if len(nets) != 1 {
		t.Fatalf("container %s attached to %d networks (want exactly the declared one): %v", name, len(nets), nets)
	}
	if _, ok := nets[engineNet]; !ok {
		t.Fatalf("container %s not on the declared network %q: %v", name, engineNet, nets)
	}
}

// publishedPorts 从引擎读回发布面并逐面比对(声明端口外多一条绑定 =
// 发布面失控;声明面缺席 = 入口契约被破坏)。
func publishedPorts(t *testing.T, bin, name string, want map[string]string) {
	t.Helper()
	out, err := exec.Command(bin, "inspect", "-f", "{{json .NetworkSettings.Ports}}", name).Output()
	if err != nil {
		t.Fatalf("inspect published ports of %s: %v", name, err)
	}
	var ports map[string]json.RawMessage
	if err := json.Unmarshal(out, &ports); err != nil {
		t.Fatalf("decode published ports of %s: %v (%s)", name, err, out)
	}
	// 引擎事实:镜像 EXPOSE 的端口也以 null 绑定值出场(EXPOSE ≠ 发布);
	// 发布面 = 绑定数组非空的 face,其集合必须恰等于声明面。
	published := map[string]json.RawMessage{}
	for face, raw := range ports {
		var binds []struct{ HostPort string }
		if json.Unmarshal(raw, &binds) == nil && len(binds) > 0 {
			published[face] = raw
		}
	}
	if len(published) != len(want) {
		t.Fatalf("container %s publishes %d port faces (want exactly %d): %v", name, len(published), len(want), ports)
	}
	for face, hostPort := range want {
		// 无宿主 IP 的发布是双栈:引擎按 0.0.0.0 与 :: 各记一条绑定
		// (实机钉出)。「恰发布一次」按面集合判(上方 len),绑定值
		// 逐条比对宿主端口。
		var binds []struct{ HostPort string }
		if raw, ok := published[face]; !ok || json.Unmarshal(raw, &binds) != nil || len(binds) == 0 {
			t.Fatalf("declared face %s not published: %v", face, ports)
		}
		for _, b := range binds {
			if b.HostPort != hostPort {
				t.Fatalf("declared face %s bound to host port %s (want %s)", face, b.HostPort, hostPort)
			}
		}
	}
}

func containerIP(t *testing.T, bin, name, net string) string {
	t.Helper()
	out, err := exec.Command(bin, "inspect", "-f",
		`{{(index .NetworkSettings.Networks "`+net+`").IPAddress}}`, name).Output()
	if err != nil {
		t.Fatalf("inspect ip of %s on %s: %v", name, net, err)
	}
	ip := strings.TrimSpace(string(out))
	if ip == "" {
		t.Fatalf("container %s has no address on %s", name, net)
	}
	return ip
}

func networkGateway(t *testing.T, bin, net string) string {
	t.Helper()
	out, err := exec.Command(bin, "network", "inspect", "-f",
		"{{(index .IPAM.Config 0).Gateway}}", net).Output()
	if err != nil {
		t.Fatalf("inspect gateway of %s: %v", net, err)
	}
	return strings.TrimSpace(string(out))
}

func dialHost(t *testing.T, port int) bool {
	t.Helper()
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func waitHostDial(t *testing.T, port int, what string) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for !dialHost(t, port) {
		if time.Now().After(deadline) {
			t.Fatalf("host face (%s) never became dialable on 127.0.0.1:%d", what, port)
		}
		time.Sleep(time.Second)
	}
}

func mustRun(t *testing.T, bin string, args ...string) {
	t.Helper()
	if out, err := exec.Command(bin, args...).CombinedOutput(); err != nil {
		t.Fatalf("docker %s: %v (%s)", strings.Join(args, " "), err, out)
	}
}

// probeHTTP 从指定网络内侧对一个 HTTP 面做一次探测,按实机钉死的词面
// 三分类(见文件头);无法分类的词面是测试缺陷,Fatal 附原文。
func probeHTTP(t *testing.T, bin, network, ip string, port int, path string) probeResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "run", "--rm", "--network", network,
		probeImage, "wget", "-T", "5", "-q", "-O", "-",
		fmt.Sprintf("http://%s:%d%s", ip, port, path)).CombinedOutput()
	raw := strings.TrimSpace(string(out))
	switch {
	case err == nil:
		return probeResult{reached: true, raw: raw}
	case strings.Contains(raw, "download timed out"), strings.Contains(raw, "can't connect to remote host"):
		return probeResult{reached: false, raw: raw}
	case strings.Contains(raw, "error getting response"), strings.Contains(raw, "server returned error"):
		// 已连通(TCP 路径打开)但应答非预期——对否定断言这就是
		// 「可达」,是隔离被破坏的证据,不是「不可达」。
		return probeResult{reached: true, raw: raw}
	default:
		t.Fatalf("probe of %s:%d%s from %s is unclassifiable (probe defect): %v (%s)", ip, port, path, network, err, raw)
		return probeResult{}
	}
}

// waitProbeHTTP 轮询同网正探直至目标面应答:否定断言的「目标在听」前提,
// 兼作探测方法自证(方法自身不通时暴露为超时,不冒充隔离证据)。
func waitProbeHTTP(t *testing.T, bin, network, ip string, port int, path string, budget time.Duration) {
	t.Helper()
	deadline := time.Now().Add(budget)
	var last probeResult
	for {
		last = probeHTTP(t, bin, network, ip, port, path)
		if last.reached {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("HTTP face %s:%d%s on %s never answered from its own network: %s", ip, port, path, network, last.raw)
		}
		time.Sleep(3 * time.Second)
	}
}

// startHTTPResponder 在一张网络上起最小 HTTP 应答面(nc 逐连接应答
// 固定 200;alpine:3.20 busybox 无 httpd applet,apk 装包需外网)。返回
// 其网络内地址。
func startHTTPResponder(t *testing.T, bin, network, name string, port int) string {
	t.Helper()
	mustRun(t, bin, "run", "-d", "--name", name, "--network", network, probeImage,
		"sh", "-c",
		fmt.Sprintf("while true; do printf 'HTTP/1.0 200 OK\\r\\nContent-Length: 2\\r\\n\\r\\nok' | nc -l -p %d >/dev/null; done", port))
	t.Cleanup(func() { _ = exec.Command(bin, "rm", "-f", name).Run() })
	deadline := time.Now().Add(time.Minute)
	for {
		out, err := exec.Command(bin, "inspect", "-f",
			`{{(index .NetworkSettings.Networks "`+network+`").IPAddress}}`, name).Output()
		if err == nil {
			if ip := strings.TrimSpace(string(out)); ip != "" {
				return ip
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("responder %s never got an address on %s: %v (%s)", name, network, err, out)
		}
		time.Sleep(time.Second)
	}
}

// ===== rootless Podman 形态(naslo-6xx.7 裁决;机械为本文件局部,不建
// 共享面;argv/env 形状实机钉死:nas-a nas-app 档 podman 5.4.2,2026-10-07)=====

// needRootlessPodman 发现本会话可用的 rootless podman:二进制在场、
// XDG_RUNTIME_DIR 可派生(/run/user/<uid>)且引擎应答。root 会话没有
// 用户级 runtime 目录 → skip(rootless 的"rootless"是本体,不是参数)。
func needRootlessPodman(t *testing.T) (bin, xdgDir string) {
	t.Helper()
	bin, err := exec.LookPath("podman")
	if err != nil {
		t.Skipf("podman binary not found (rootless isolation legs skip): %v", err)
	}
	xdgDir = os.Getenv("XDG_RUNTIME_DIR")
	if xdgDir == "" {
		if u := os.Getuid(); u > 0 {
			xdgDir = fmt.Sprintf("/run/user/%d", u)
		}
	}
	if xdgDir == "" {
		t.Skip("no XDG_RUNTIME_DIR derivable (rootless podman needs a user session); rootless isolation legs skip")
	}
	if out, err := exec.Command(bin, "info", "--format", "ok").CombinedOutput(); err != nil {
		t.Skipf("podman engine unreachable (rootless isolation legs skip): %v (%s)", err, out)
	}
	return bin, xdgDir
}

// needCachedImageEngine 是引擎无关的镜像缓存核对(podman 把官方镜像规范
// 化为全名 docker.io/library/alpine:3.20,与 docker 的短名查询面不同——
// 四形态探测,tests/vm 场景 img_cached 同款纪律)。
func needCachedImageEngine(t *testing.T, bin, image string) {
	t.Helper()
	out, err := exec.Command(bin, "images", "--format", "{{.Repository}}:{{.Tag}}").Output()
	if err != nil {
		t.Skipf("engine image listing failed (rootless isolation legs skip): %v", err)
	}
	listing := string(out)
	for _, form := range []string{image, strings.TrimPrefix(image, "docker.io/"), "docker.io/" + image, "docker.io/library/" + strings.TrimPrefix(image, "docker.io/")} {
		if strings.Contains(listing, form+"\n") || strings.TrimSpace(listing) == form {
			return
		}
	}
	t.Skipf("image %q not cached locally (real-deployment legs never pull; rootless isolation legs skip)", image)
}

// runEngine 执行一条引擎 argv(带 XDG_RUNTIME_DIR env),fatal 于失败;
// 返回 stdout(engineRun 才返回 err)。
func runEngine(t *testing.T, bin, xdgDir string, args ...string) string {
	t.Helper()
	out, err := tryEngine(context.Background(), bin, xdgDir, nil, args...)
	if err != nil {
		t.Fatalf("engine %s %v: %v (%s)", bin, args, err, out)
	}
	return out
}

// tryEngine 是 appnet.RunFunc 的 os/exec 适配(env 白名单 =
// XDG_RUNTIME_DIR;stdin 只投非空批脚本)。
func tryEngine(ctx context.Context, bin, xdgDir string, stdin []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+xdgDir)
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// engineNetSubnet 从引擎读回一张网络的 IPAM 子网(隔离规则的输入;不从
// 声明转抄)。
func engineNetSubnet(t *testing.T, bin, xdgDir, net string) string {
	t.Helper()
	// podman 的 network inspect 是数组且子网字段为 subnets(与 docker 的
	// IPAM.Config 模板方言不同,实机钉死):jq 取首个子网。
	out := runEngine(t, bin, xdgDir, "network", "inspect", net)
	subnet := firstSubnetJSON(t, out)
	if subnet == "" {
		t.Fatalf("engine network %q reports no IPv4 subnet: %s", net, out)
	}
	return subnet
}

// firstSubnetJSON 从引擎网络 inspect 的 subnets JSON 提取首个子网串
// ([[{"subnet":"10.89.0.0/24",...}]] 形状;解析不开 = 空串,由调用方判)。
func firstSubnetJSON(t *testing.T, raw string) string {
	t.Helper()
	var nets []struct {
		Subnets []struct {
			Subnet string `json:"subnet"`
		} `json:"subnets"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &nets); err != nil {
		return ""
	}
	if len(nets) == 0 || len(nets[0].Subnets) == 0 {
		return ""
	}
	return nets[0].Subnets[0].Subnet
}

// TestJellyfinNetworkIsolationRootlessPodman 见文件头 rootless 形态注:
// 正探捕获先证 → appnet 落表读回 → 矩阵 → 保留面。
func TestJellyfinNetworkIsolationRootlessPodman(t *testing.T) {
	bin, xdgDir := needRootlessPodman(t)
	needCachedImageEngine(t, bin, Image)
	needCachedImageEngine(t, bin, probeImage)

	// ===== 部署面:策展声明逐面 run 复刻(引擎无 compose provider 同款;
	// 发布面按策展字节只绑 127.0.0.1 = nasd 私有通路形态)=====
	base := t.TempDir()
	for _, d := range []string{
		filepath.Join(base, "config"), filepath.Join(base, "cache"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	port := freePort(t)
	proj := testProjectName(t)
	appNet := proj + "-app"
	foreignNet := proj + "-foreign"
	mustRunEngine(t, bin, xdgDir, "network", "create", appNet)
	mustRunEngine(t, bin, xdgDir, "network", "create", foreignNet)
	t.Cleanup(func() { _, _ = tryEngine(context.Background(), bin, xdgDir, nil, "network", "rm", appNet, foreignNet) })

	// rootless 身份翻译(实机钉出,tests/vm 场景同款):容器 root 映射到
	// 引擎用户本尊,策展 uid:gid 在 subuid 区不可写数据面。
	name := proj + "-" + ID + "-1"
	runEngine(t, bin, xdgDir, "run", "-d", "--name", name, "--network", appNet,
		"-p", fmt.Sprintf("127.0.0.1:%d:%d", port, ContainerHTTPPort),
		"--user", "0:0",
		"-v", filepath.Join(base, "config")+":/config",
		"-v", filepath.Join(base, "cache")+":/cache",
		Image)
	t.Cleanup(func() { _, _ = tryEngine(context.Background(), bin, xdgDir, nil, "rm", "-f", name) })
	waitRunningEngine(t, bin, xdgDir, name)

	// 替身应用:独立网上的真 HTTP 监听面(与 docker 形态同款 nc 应答器)。
	foreignIP := startHTTPResponderEngine(t, bin, xdgDir, foreignNet, proj+"-foreign-http", 8096)

	appIP := engineContainerIP(t, bin, xdgDir, name, appNet)
	waitProbeHTTPEngine(t, bin, xdgDir, appNet, appIP, ContainerHTTPPort, HealthPath, 5*time.Minute)
	waitProbeHTTPEngine(t, bin, xdgDir, foreignNet, foreignIP, 8096, "/", time.Minute)

	// ===== 修前红正探先证:引擎默认态跨网可达性如实登记(可达 = VM 轮
	// 腿3 同款产品级发现的复现证据;不可达 = 引擎已自带隔离;两种都只是
	// 登记,模型断言在 Ensure 之后)=====
	res := probeHTTPEngine(t, bin, xdgDir, appNet, foreignIP, 8096, "/")
	t.Logf("engine-default cross-net probe (pre-enforcement): reached=%v raw=%q", res.reached, res.raw)

	// ===== 隔离实施:appnet 整批投放 + 读回对账(不能确认 = Fatal,fail-
	// closed 拒启语义)=====
	subnets := []string{
		engineNetSubnet(t, bin, xdgDir, appNet),
		engineNetSubnet(t, bin, xdgDir, foreignNet),
	}
	var prefixes []netip.Prefix
	for _, s := range subnets {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			t.Fatalf("engine subnet %q: %v", s, err)
		}
		prefixes = append(prefixes, p)
	}
	ensureCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := appnet.Ensure(ensureCtx, appnet.Config{
		PodmanBin:  bin,
		RuntimeDir: xdgDir,
		Run: func(ctx context.Context, argv, env []string, stdin []byte) (string, error) {
			if len(argv) == 0 {
				return "", fmt.Errorf("empty argv")
			}
			return tryEngine(ctx, argv[0], xdgDir, stdin, argv[1:]...)
		},
	}, prefixes); err != nil {
		t.Fatalf("isolation could not be confirmed (the lifecycle must refuse to start): %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := tryEngine(ctx, bin, xdgDir, nil, "unshare", "nsenter",
			"--net="+filepath.Join(xdgDir, "containers", "networks", "rootless-netns", "rootless-netns"),
			"/usr/sbin/nft", "delete", "table", "inet", appnet.Table); err != nil {
			t.Logf("cleanup isolation table: %v", err)
		}
	})

	// ===== 正探捕获先证(规则在场):同网正探仍可达 = 探测方法在 enforcement
	// 下仍能捕获连通,后面的否定断言非平凡 =====
	waitProbeHTTPEngine(t, bin, xdgDir, appNet, appIP, ContainerHTTPPort, HealthPath, time.Minute)
	waitProbeHTTPEngine(t, bin, xdgDir, foreignNet, foreignIP, 8096, "/", time.Minute)

	// ===== 跨网矩阵(双向往返)=====
	if res := probeHTTPEngine(t, bin, xdgDir, appNet, foreignIP, 8096, "/"); res.reached {
		t.Fatalf("cross-app isolation broken under enforcement: the app network reached the foreign face at %s:8096; probe: %s",
			foreignIP, res.raw)
	}
	if res := probeHTTPEngine(t, bin, xdgDir, foreignNet, appIP, ContainerHTTPPort, HealthPath); res.reached {
		t.Fatalf("cross-app isolation broken under enforcement: the foreign network reached the app face at %s:%d; probe: %s",
			appIP, ContainerHTTPPort, res.raw)
	}

	// ===== 保留面一:宿主 127.0.0.1 私有通路在听(发布面契约的新形态);
	// LAN 面关闭(0.0.0.0 发布 = 绕过 nasd 的回退形态,声明不兜底)=====
	waitHostDial(t, port, "loopback private path")
	lanIP := primaryLocalIPv4(t)
	if lanIP != "" {
		if c, err := net.DialTimeout("tcp", net.JoinHostPort(lanIP, fmt.Sprint(port)), 2*time.Second); err == nil {
			_ = c.Close()
			t.Fatalf("the backend entry face answers on the LAN address %s:%d — the direct-connect fallback form is present (must be loopback-only)", lanIP, port)
		}
	} else {
		t.Log("environment: no global IPv4 address on this host; the LAN-face negative is not adjudicable")
	}

	// ===== 保留面二:应用出网(目的在应用网外;ICMP 到宿主本机地址,
	// 实机钉出 pasta 经宿主 socket 转发 ICMP)=====
	if host := primaryLocalIPv4(t); host != "" {
		if out, err := tryEngine(context.Background(), bin, xdgDir, nil,
			"run", "--rm", "--network", appNet, probeImage, "ping", "-c", "1", "-W", "3", host); err != nil {
			t.Fatalf("app egress must stay available (ping %s from the app network): %v (%s)", host, err, out)
		}
	}
}

// mustRunEngine / engineContainerIP / waitRunningEngine / probeHTTPEngine /
// waitProbeHTTPEngine / startHTTPResponderEngine / primaryLocalIPv4 是
// rootless 形态的引擎机械(词面三分类与 docker 形态同款,实机钉死注释
// 见文件头;区别只在 env 注入与引擎方言)。

func mustRunEngine(t *testing.T, bin, xdgDir string, args ...string) {
	t.Helper()
	runEngine(t, bin, xdgDir, args...)
}

func engineContainerIP(t *testing.T, bin, xdgDir, name, netName string) string {
	t.Helper()
	out := runEngine(t, bin, xdgDir, "inspect", "-f",
		`{{(index .NetworkSettings.Networks "`+netName+`").IPAddress}}`, name)
	ip := strings.TrimSpace(out)
	if ip == "" {
		t.Fatalf("container %s has no address on %s", name, netName)
	}
	return ip
}

func waitRunningEngine(t *testing.T, bin, xdgDir, name string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		out := runEngine(t, bin, xdgDir, "inspect", "-f", "{{.State.Running}}", name)
		if strings.TrimSpace(out) == "true" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("container %s never reached running", name)
		}
		time.Sleep(2 * time.Second)
	}
}

// probeHTTPEngine 是词面三分类的引擎无关版(分类判据与 docker 形态逐字
// 同款:exit 0 / "download timed out"·"can't connect" / "error getting
// response"·"server returned error";不可分类 = Fatal,不折算)。
func probeHTTPEngine(t *testing.T, bin, xdgDir, netName, ip string, port int, path string) probeResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := tryEngine(ctx, bin, xdgDir, nil,
		"run", "--rm", "--network", netName, probeImage, "wget", "-T", "5", "-q", "-O", "-",
		fmt.Sprintf("http://%s:%d%s", ip, port, path))
	raw := strings.TrimSpace(out)
	switch {
	case err == nil:
		return probeResult{reached: true, raw: raw}
	case strings.Contains(raw, "download timed out"), strings.Contains(raw, "can't connect to remote host"):
		return probeResult{reached: false, raw: raw}
	case strings.Contains(raw, "error getting response"), strings.Contains(raw, "server returned error"):
		return probeResult{reached: true, raw: raw}
	default:
		t.Fatalf("probe of %s:%d%s from %s is unclassifiable (probe defect): %v (%s)", ip, port, path, netName, err, raw)
		return probeResult{}
	}
}

func waitProbeHTTPEngine(t *testing.T, bin, xdgDir, netName, ip string, port int, path string, budget time.Duration) {
	t.Helper()
	deadline := time.Now().Add(budget)
	var last probeResult
	for {
		last = probeHTTPEngine(t, bin, xdgDir, netName, ip, port, path)
		if last.reached {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("HTTP face %s:%d%s on %s never answered from its own network: %s", ip, port, path, netName, last.raw)
		}
		time.Sleep(3 * time.Second)
	}
}

// startHTTPResponderEngine 在一张引擎网络上起最小 HTTP 应答面(nc 逐连接
// 应答固定 200;alpine busybox 无 httpd applet,apk 装包需外网)。
func startHTTPResponderEngine(t *testing.T, bin, xdgDir, netName, name string, port int) string {
	t.Helper()
	runEngine(t, bin, xdgDir, "run", "-d", "--name", name, "--network", netName, probeImage,
		"sh", "-c",
		fmt.Sprintf("while true; do printf 'HTTP/1.0 200 OK\\r\\nContent-Length: 2\\r\\n\\r\\nok' | nc -l -p %d >/dev/null; done", port))
	t.Cleanup(func() { _, _ = tryEngine(context.Background(), bin, xdgDir, nil, "rm", "-f", name) })
	deadline := time.Now().Add(time.Minute)
	for {
		out, err := tryEngine(context.Background(), bin, xdgDir, nil, "inspect", "-f",
			`{{(index .NetworkSettings.Networks "`+netName+`").IPAddress}}`, name)
		if err == nil {
			if ip := strings.TrimSpace(out); ip != "" {
				return ip
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("responder %s never got an address on %s: %v (%s)", name, netName, err, out)
		}
		time.Sleep(time.Second)
	}
}

// primaryLocalIPv4 返回本机首个全局 IPv4(LAN 面负断言与出网正探的宿主
// 地址;缺席 = 空串,调用方按环境受限如实登记,不折算)。
func primaryLocalIPv4(t *testing.T) string {
	t.Helper()
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			// IPv4 地址的 String() 是 IPNet 形("a.b.c.d/24"),IPv6 才是
			// AddrPort 形;两种都要解(netip.ParsePrefix 先行)。
			ip := func() netip.Addr {
				if p, err := netip.ParsePrefix(a.String()); err == nil {
					return p.Addr().Unmap()
				}
				if ipn, err := netip.ParseAddrPort(a.String()); err == nil {
					return ipn.Addr().Unmap()
				}
				return netip.Addr{}
			}()
			if ip.IsValid() && ip.Is4() && ip.IsGlobalUnicast() {
				return ip.String()
			}
		}
	}
	return ""
}
