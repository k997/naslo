package immich

// network_isolation_test.go — 集成应用网络隔离实证(naslo-6xx.7;
// README §1「是否可被绕过必须以真实部署测试证明」/§11.3 网络验收的
// 网络隔离腿:真实部署策展 compose 后,断言隔离面以引擎实况为准)。
//
// 最小隔离模型(票面范围):每应用一个显式声明的 compose 网络
// (ComposeNetwork="app";docker compose 5.0.2 按顶层 networks 键生成
// 引擎网络名 <project>_app,本机 config 实测钉死),容器只进它;对外
// 只有策展声明过的发布端口(本栈恰一条:${IMMICH_PORT}:2283,0.0.0.0
// 发布是入口契约);database/redis/ML 不发布,只住应用网络内。
//
// 本文件部署两个真实策展栈(Immich 四服务 + Jellyfin 单容器)做真
// 「应用间不互通」交叉矩阵;Jellyfin 包内的同题测试以其应用网络对一
// 张独立 bridge 上的真 HTTP 面钉同一引擎隔离机制,两处互为独立证据。
//
// 探测纪律(docker 29.2.1 + compose 5.0.2 + alpine:3.20 busybox 全部
// 实机钉死,lessons 原则 9,不凭文档):
//   - busybox wget 对「已连通但非 HTTP」的端口 exit≠0("error getting
//     response",实测钉出),对「已连通但 HTTP 4xx/5xx」也 exit≠0——
//     否定断言只看 exit code 会把「已连通」误判为「不可达」。故 HTTP
//     面(8096/2283/3003)探测按输出文本三分类:exit 0 = 可达;
//     "download timed out"/"can't connect to remote host" = 不可达
//     (引擎跨 bridge 隔离是 DROP,实机文本即 download timed out);
//     其余词面 = 已连通 = 隔离被破坏。
//   - 非 HTTP 的 TCP 面(db 5432/redis 6379)用 busybox nc -z(open
//     exit 0,closed exit 1,实机钉死),不落 wget 陷阱。
//   - 跨网络否定断言前必须先以同网正探钉目标「确实在听」——否则
//     「不可达」是平凡真,不构成隔离证据。
//
// 隔离被破坏 vs 环境受限(不谎报 PASS):docker 二进制/守护进程/本地
// 缓存镜像缺失 → t.Skip(竖切纪律:测试不真拉外网镜像);探测基础设施
// 起不来 → t.Skip 带原因;探测跑起来且显示跨网络可达 → t.Fatal(隔离
// 被破坏,附探测原文)。宿主方向(bridge→宿主 INPUT)在宿主防火墙整体
// 丢弃的环境里不可裁决——该方向不构成模型断言:发布面「在听」以宿主
// 侧拨号佐证,容器侧观测 t.Logf 登记为环境事实,不折算成 PASS/FAIL。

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
	"strconv"
	"strings"
	"testing"
	"time"

	curatedjf "naslo/integrations/jellyfin"

	"naslo/internal/platform/appnet"
)

// TestComposeCuratedNetworkDeclaration 是隔离模型的声明面钉测(无
// docker 也红):四服务全部显式进唯一应用网络,引擎缺省网络不出场;
// database/redis/ML 无任何宿主发布面。
func TestComposeCuratedNetworkDeclaration(t *testing.T) {
	got, err := Compose("/nas/data/app-x", nil)
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	for _, svc := range []string{ServiceServer, ServiceML, ServiceDatabase, ServiceRedis} {
		if !strings.Contains(got, "  "+svc+":\n    image:") {
			t.Fatalf("service %s not declared:\n%s", svc, got)
		}
		if !strings.Contains(got, "    networks:\n      - "+ComposeNetwork+"\n") {
			t.Fatalf("service %s does not join the declared app network %q:\n%s", svc, ComposeNetwork, got)
		}
	}
	if n := strings.Count(got, "    networks:\n"); n != 4 {
		t.Fatalf("network membership declared %d times (want once per service = 4):\n%s", n, got)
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

// TestImmichNetworkIsolationRealDocker 真实部署两套策展 compose,断言:
// 引擎网络恰为 <project>_app(不是 default)、Immich 发布面恰为 server
// 的声明入口(db/redis/ML 零发布)、两应用网络之间 HTTP/TCP 面互不可达
// ——否定断言全部以「目标在听」的同网正探为前提。
func TestImmichNetworkIsolationRealDocker(t *testing.T) {
	bin := needDockerBinary(t)
	for _, img := range []string{Image, MLImage, DatabaseImage, curatedjf.Image} {
		needCachedImage(t, img)
	}
	// docker images -q 不认 docker.io/ 前缀(引擎可解析、查询面要剥
	// 前缀;apps 竖切同一纪律)。
	needCachedImage(t, strings.TrimPrefix(RedisImage, "docker.io/"))
	needCachedImage(t, probeImage)

	// ===== 部署面:两套策展 compose + 各自 .env(生产装配面同款:
	// compose.yaml 与 .env 同目录,值经 compose 原生插值进入声明)=====
	base := t.TempDir()
	icData := filepath.Join(base, "immich-data")
	jfData := filepath.Join(base, "jellyfin-data")
	jfMedia := filepath.Join(base, "media")
	for _, d := range []string{
		icData, filepath.Join(icData, "database"), filepath.Join(icData, "model-cache"),
		jfData, filepath.Join(jfData, "config"), filepath.Join(jfData, "cache"), jfMedia,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	// 容器以镜像缺省身份(root)写 bind 文件:TempDir 清理前先摘除
	// root 属主数据面(注册序在 compose down 之前,LIFO 使 purge 最后
	// 执行;apps 竖切同款)。
	purge := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, bin, "run", "--rm", "-v", base+":/purge",
			probeImage, "rm", "-rf", "/purge/immich-data", "/purge/jellyfin-data").CombinedOutput()
		if err != nil {
			t.Logf("cleanup purge: %v (%s)", err, out)
		}
	}
	t.Cleanup(purge)

	icDecl, err := Compose(icData, nil)
	if err != nil {
		t.Fatalf("immich curated compose: %v", err)
	}
	jfDecl, err := curatedjf.Compose(jfData, []curatedjf.MediaMount{{SharedFolderID: "sf_media", HostPath: jfMedia}})
	if err != nil {
		t.Fatalf("jellyfin curated compose: %v", err)
	}
	icPort, jfPort := freePort(t), freePort(t)
	icProj, jfProj := testProjectName(t), testProjectName(t)
	// 数据库口令文法 = ValidateDBPassword 钉的 A-Za-z0-9、≥16 字节。
	deployCuratedCompose(t, bin, filepath.Join(base, "immich-compose"), icProj, icDecl,
		fmt.Sprintf("%s=%d\n%s=%s\n", EnvHostPort, icPort, EnvDBPassword, "Vt7Qm2wX9rKs4nZe"))
	deployCuratedCompose(t, bin, filepath.Join(base, "jellyfin-compose"), jfProj, jfDecl,
		fmt.Sprintf("%s=%d\n%s=%d:%d\n", curatedjf.EnvHostPort, jfPort, curatedjf.EnvUser, os.Getuid(), os.Getgid()))

	icNet, jfNet := icProj+"_"+ComposeNetwork, jfProj+"_"+curatedjf.ComposeNetwork
	serverName := icProj + "-" + ServiceServer + "-1"
	mlName := icProj + "-" + ServiceML + "-1"
	dbName := icProj + "-" + ServiceDatabase + "-1"
	redisName := icProj + "-" + ServiceRedis + "-1"
	jfName := jfProj + "-" + curatedjf.ID + "-1"
	waitRunning(t, bin, serverName, mlName, dbName, redisName, jfName)

	// ===== 断言一:引擎网络恰为 <project>_app(修前红:缺声明时容器
	// 落 <project>_default,项目级默认网络是巧合隔离,不是声明)=====
	for _, net := range []string{icNet, jfNet} {
		if out, err := exec.Command(bin, "network", "inspect", net).CombinedOutput(); err != nil {
			t.Fatalf("declared app network %q does not exist in the engine (isolation is accidental, not declared): %v (%s)",
				net, err, out)
		}
		if out, err := exec.Command(bin, "network", "inspect",
			strings.TrimSuffix(net, "_"+ComposeNetwork)+"_default").CombinedOutput(); err == nil {
			t.Fatalf("project still attached to the default network (declared network shadowed): %s", out)
		}
	}
	for _, c := range []struct{ name, net string }{
		{serverName, icNet}, {mlName, icNet}, {dbName, icNet}, {redisName, icNet}, {jfName, jfNet},
	} {
		networksOf(t, bin, c.name, c.net)
	}

	// ===== 断言二:发布面恰为声明(server 恰一条入口;db/redis/ML 零
	// 发布——「只暴露声明端口」的引擎侧事实,面值从引擎读回)=====
	publishedPorts(t, bin, serverName, map[string]string{
		fmt.Sprintf("%d/tcp", ContainerHTTPPort): fmt.Sprintf("%d", icPort),
	})
	publishedPorts(t, bin, dbName, nil)
	publishedPorts(t, bin, redisName, nil)
	publishedPorts(t, bin, mlName, nil)
	publishedPorts(t, bin, jfName, map[string]string{
		fmt.Sprintf("%d/tcp", curatedjf.ContainerHTTPPort): fmt.Sprintf("%d", jfPort),
	})
	waitHostDial(t, icPort, "immich entry face")
	waitHostDial(t, jfPort, "jellyfin entry face")

	// ===== 断言三:目标面在听(同网正探;否定断言的非平凡前提)=====
	serverIP := containerIP(t, bin, serverName, icNet)
	mlIP := containerIP(t, bin, mlName, icNet)
	dbIP := containerIP(t, bin, dbName, icNet)
	redisIP := containerIP(t, bin, redisName, icNet)
	jfIP := containerIP(t, bin, jfName, jfNet)
	// server 首启要跑数据库迁移,启动期拒连是诚实未就绪(apps 竖切同
	// 一预算 12 分钟);ML 的 /ping 与 jellyfin /health 很快应答——
	// 分类器对任意 HTTP 应答(含 4xx)都记「在听」。
	waitProbeHTTP(t, bin, icNet, serverIP, ContainerHTTPPort, PingPath, 12*time.Minute)
	waitProbeHTTP(t, bin, icNet, mlIP, MLHTTPPort, "/ping", 5*time.Minute)
	waitProbeTCP(t, bin, icNet, dbIP, DatabasePort, 3*time.Minute)
	waitProbeTCP(t, bin, icNet, redisIP, RedisPort, 3*time.Minute)
	waitProbeHTTP(t, bin, jfNet, jfIP, curatedjf.ContainerHTTPPort, curatedjf.HealthPath, 5*time.Minute)

	// ===== 断言四:应用间不互通(真实双栈交叉矩阵)=====
	for _, leg := range []struct {
		fromNet, ip string
		port        int
		kind        string
	}{
		{jfNet, serverIP, ContainerHTTPPort, "immich server HTTP"},
		{jfNet, mlIP, MLHTTPPort, "immich ML HTTP"},
		{jfNet, dbIP, DatabasePort, "immich database TCP"},
		{jfNet, redisIP, RedisPort, "immich redis TCP"},
		{icNet, jfIP, curatedjf.ContainerHTTPPort, "jellyfin HTTP"},
	} {
		if leg.kind == "immich database TCP" || leg.kind == "immich redis TCP" {
			if probeTCP(t, bin, leg.fromNet, leg.ip, leg.port) {
				t.Fatalf("cross-app isolation broken: the %s network reached the %s face at %s:%d (nc connected)",
					leg.fromNet, leg.kind, leg.ip, leg.port)
			}
			continue
		}
		if res := probeHTTP(t, bin, leg.fromNet, leg.ip, leg.port, "/"); res.reached {
			t.Fatalf("cross-app isolation broken: the %s network reached the %s face at %s:%d; probe: %s",
				leg.fromNet, leg.kind, leg.ip, leg.port, res.raw)
		}
	}

	// ===== 宿主面观测(环境受限处不折算;两栈各测一次声明入口)=====
	for _, face := range []struct {
		net, ip string
		port    int
	}{
		{icNet, containerIP(t, bin, serverName, icNet), icPort},
		{jfNet, jfIP, jfPort},
	} {
		gateway := networkGateway(t, bin, face.net)
		if res := probeHTTP(t, bin, face.net, gateway, face.port, "/"); res.reached {
			spare := freePort(t)
			if dialHost(t, spare) {
				t.Skipf("environment: an unrelated listener holds host port %d; the undeclared-port negative is not adjudicable", spare)
			}
			if res := probeHTTP(t, bin, face.net, gateway, spare, "/"); res.reached {
				t.Fatalf("host face exposes an undeclared port: gateway %s:%d answered from inside an app network; probe: %s",
					gateway, spare, res.raw)
			}
			t.Logf("host face observed from inside %s: declared %d reachable, undeclared %d refused", face.net, face.port, spare)
		} else {
			t.Logf("environment: bridge-to-host INPUT is dropped by the host firewall (container-side probe of gateway %s timed out; host-side dial of 127.0.0.1:%d succeeded) — container-side host-face assertions are environment-bound here",
				gateway, face.port)
		}
	}
}

// ===== 探测与部署机械(本文件局部;两集成各自持有一份,不建共享面)=====

// probeImage 是探测容器镜像(alpine busybox:wget/nc 探针)。
const probeImage = "alpine:3.20"

// probeResult 是一次 HTTP 探测的裁决:reached = 目标面已连通(TCP 层,
// 含「连通但应答非预期」——对否定断言即隔离被破坏),raw 是探测原文。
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
// 规)并以引擎装配(.env 靠引擎按 compose 同目录发现,与生产 argv 同
// 形:compose -f <file> -p <project> up -d);down 清理注册在 cleanup。
func deployCuratedCompose(t *testing.T, bin, dir, proj, decl, env string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir compose dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(decl), 0o600); err != nil {
		t.Fatalf("write compose.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	compose := filepath.Join(dir, "compose.yaml")
	if out, err := exec.Command(bin, "compose", "-f", compose,
		"-p", proj, "up", "-d").CombinedOutput(); err != nil {
		t.Fatalf("compose up (%s): %v (%s)", proj, err, out)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		down := exec.CommandContext(ctx, bin, "compose", "-f", compose,
			"-p", proj, "down", "--volumes")
		if out, err := down.CombinedOutput(); err != nil {
			t.Logf("cleanup compose down (%s): %v (%s)", proj, err, out)
		}
	})
}

func waitRunning(t *testing.T, bin string, names ...string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	var state string
	for {
		settled := true
		for _, name := range names {
			out, err := exec.Command(bin, "inspect", "-f",
				"{{.State.Running}}|{{.State.Restarting}}", name).Output()
			if err != nil {
				settled = false
				break
			}
			state = strings.TrimSpace(string(out))
			if state != "true|false" {
				settled = false
				break
			}
		}
		if settled {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("containers never reached steady running (last %q)", state)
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

// publishedPorts 从引擎读回发布面并逐面比对(nil want = 零发布:声明
// 端口外多一条绑定 = 发布面失控)。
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
	// 引擎事实:镜像 EXPOSE 的端口也以 null 绑定值出场(EXPOSE ≠ 发布,
	// 实机钉出:database 报 5432/tcp:null);发布面 = 绑定数组非空的
	// face,其集合必须恰等于声明面。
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

// probeTCP 用 busybox nc -z 对一个纯 TCP 面做一次探测(实机钉死:
// open exit 0 / closed exit 1;无 HTTP 词面歧义)。
func probeTCP(t *testing.T, bin, network, ip string, port int) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	err := exec.CommandContext(ctx, bin, "run", "--rm", "--network", network,
		probeImage, "nc", "-z", "-w", "3", ip, strconv.Itoa(port)).Run()
	return err == nil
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

func waitProbeTCP(t *testing.T, bin, network, ip string, port int, budget time.Duration) {
	t.Helper()
	deadline := time.Now().Add(budget)
	for {
		if probeTCP(t, bin, network, ip, port) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("TCP face %s:%d on %s never accepted from its own network", ip, port, network)
		}
		time.Sleep(3 * time.Second)
	}
}

// ===== rootless Podman 形态(naslo-6xx.7 用户 2026-10-06 裁决:契约测试
// 必须加入 rootless Podman;机械为本文件局部,与 jellyfin 包各自持有一份,
// 不建共享面。argv/env 形状与 rootless 身份翻译实机钉死:nas-a nas-app 档
// podman 5.4.2,2026-10-07,tests/vm 场景同款)=====

// needRootlessPodman 发现本会话可用的 rootless podman(二进制在场 +
// XDG_RUNTIME_DIR 可派生 + 引擎应答;root 会话无用户级 runtime 目录 →
// skip——"rootless"是本体不是参数)。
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

// needCachedImageEngine 是引擎无关的镜像缓存核对(podman 规范化全名;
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

// tryEngine 是 appnet.RunFunc 的 os/exec 适配(env 白名单 =
// XDG_RUNTIME_DIR;stdin 只投非空批脚本);runEngine fatal 于失败。
func tryEngine(ctx context.Context, bin, xdgDir string, stdin []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+xdgDir)
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func runEngine(t *testing.T, bin, xdgDir string, args ...string) string {
	t.Helper()
	out, err := tryEngine(context.Background(), bin, xdgDir, nil, args...)
	if err != nil {
		t.Fatalf("engine %s %v: %v (%s)", bin, args, err, out)
	}
	return out
}

// TestImmichNetworkIsolationRootlessPodman 真机 rootless 双栈(策展声明
// 逐面 run 复刻,compose provider 缺席同款):修前红正探先证(引擎默认
// 跨网可达 = VM 轮腿3 发现的复现)→ appnet 成对 drop 投放实际承载转发的
// rootless netns + 读回对账(不能确认 = Fatal,拒启语义)→ 同网正探仍可
// 达(探测捕获能力在 enforcement 下自证)→ 跨应用五矩阵不可达 → 保留面
// 可用(宿主 127.0.0.1 私有通路/LAN 面关闭/出网 ICMP)。
func TestImmichNetworkIsolationRootlessPodman(t *testing.T) {
	bin, xdgDir := needRootlessPodman(t)
	for _, img := range []string{Image, MLImage, DatabaseImage, curatedjf.Image} {
		needCachedImageEngine(t, bin, img)
	}
	needCachedImageEngine(t, bin, strings.TrimPrefix(RedisImage, "docker.io/"))
	needCachedImageEngine(t, bin, probeImage)

	// ===== 部署面:两套策展栈 run 复刻(网络别名 = compose 服务名 DNS
	// 等价;发布面按策展字节只绑 127.0.0.1)=====
	base := t.TempDir()
	icData := filepath.Join(base, "immich-data")
	jfData := filepath.Join(base, "jellyfin-data")
	for _, d := range []string{
		icData, filepath.Join(icData, "database"), filepath.Join(icData, "model-cache"),
		jfData, filepath.Join(jfData, "config"), filepath.Join(jfData, "cache"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	// 容器以镜像缺省身份写 bind 文件(subuid 区属主):TempDir 清理前
	// 先摘除数据面(注册序在引擎清理之前,LIFO 使 purge 最后执行)。
	purge := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		out, err := tryEngine(ctx, bin, xdgDir, nil, "run", "--rm", "-v", base+":/purge",
			probeImage, "rm", "-rf", "/purge/immich-data", "/purge/jellyfin-data")
		if err != nil {
			t.Logf("cleanup purge: %v (%s)", err, out)
		}
	}
	t.Cleanup(purge)

	icPort, jfPort := freePort(t), freePort(t)
	icProj, jfProj := testProjectName(t), testProjectName(t)
	dbpw := "Vt7Qm2wX9rKs4nZe" // ValidateDBPassword 钉的文法(A-Za-z0-9,≥16)
	icNet, jfNet := icProj+"-app", jfProj+"-app"
	runEngine(t, bin, xdgDir, "network", "create", icNet)
	runEngine(t, bin, xdgDir, "network", "create", jfNet)
	t.Cleanup(func() { _, _ = tryEngine(context.Background(), bin, xdgDir, nil, "network", "rm", icNet, jfNet) })

	// immich 四服务(服务名网络别名 = server 内建发现默认值;策展常量
	// 零转抄,全部取自本包/curatedjf 导出面)。
	dbName := icProj + "-" + ServiceDatabase + "-1"
	redisName := icProj + "-" + ServiceRedis + "-1"
	mlName := icProj + "-" + ServiceML + "-1"
	serverName := icProj + "-" + ServiceServer + "-1"
	runEngine(t, bin, xdgDir, "run", "-d", "--name", dbName, "--network", icNet,
		"--network-alias", ServiceDatabase,
		"-e", "POSTGRES_PASSWORD="+dbpw, "-e", "POSTGRES_USER=postgres", "-e", "POSTGRES_DB=immich",
		"-e", "POSTGRES_INITDB_ARGS=--data-checksums", "--shm-size", "128mb",
		"-v", icData+"/database:/var/lib/postgresql/data", DatabaseImage)
	runEngine(t, bin, xdgDir, "run", "-d", "--name", redisName, "--network", icNet,
		"--network-alias", ServiceRedis, RedisImage)
	runEngine(t, bin, xdgDir, "run", "-d", "--name", mlName, "--network", icNet,
		"--network-alias", ServiceML,
		"-v", icData+"/model-cache:/cache", MLImage)
	runEngine(t, bin, xdgDir, "run", "-d", "--name", serverName, "--network", icNet,
		"--network-alias", ServiceServer,
		"-p", fmt.Sprintf("127.0.0.1:%d:%d", icPort, ContainerHTTPPort),
		"-e", "DB_PASSWORD="+dbpw, "-v", icData+":/data", Image)
	// jellyfin 单容器(rootless 身份翻译:容器 root 映射引擎用户本尊)。
	jfName := jfProj + "-" + curatedjf.ID + "-1"
	runEngine(t, bin, xdgDir, "run", "-d", "--name", jfName, "--network", jfNet,
		"-p", fmt.Sprintf("127.0.0.1:%d:%d", jfPort, curatedjf.ContainerHTTPPort),
		"--user", "0:0",
		"-v", jfData+"/config:/config", "-v", jfData+"/cache:/cache", curatedjf.Image)
	t.Cleanup(func() {
		_, _ = tryEngine(context.Background(), bin, xdgDir, nil, "rm", "-f",
			dbName, redisName, mlName, serverName, jfName)
	})
	waitRunningEngine(t, bin, xdgDir, dbName, redisName, mlName, serverName, jfName)

	// ===== 断言面一:发布面从引擎读回恰为声明(loopback 绑定,宿主端口
	// 一致;db/redis/ML 零发布)=====
	publishedPortsEngine(t, bin, xdgDir, serverName, map[string]string{
		fmt.Sprintf("%d/tcp", ContainerHTTPPort): fmt.Sprintf("%d", icPort),
	})
	publishedPortsEngine(t, bin, xdgDir, dbName, nil)
	publishedPortsEngine(t, bin, xdgDir, redisName, nil)
	publishedPortsEngine(t, bin, xdgDir, mlName, nil)
	publishedPortsEngine(t, bin, xdgDir, jfName, map[string]string{
		fmt.Sprintf("%d/tcp", curatedjf.ContainerHTTPPort): fmt.Sprintf("%d", jfPort),
	})
	waitHostDial(t, icPort, "immich loopback private path")
	waitHostDial(t, jfPort, "jellyfin loopback private path")

	// ===== 断言面二:目标面在听(同网正探;否定断言的非平凡前提)=====
	serverIP := engineContainerIP(t, bin, xdgDir, serverName, icNet)
	mlIP := engineContainerIP(t, bin, xdgDir, mlName, icNet)
	dbIP := engineContainerIP(t, bin, xdgDir, dbName, icNet)
	redisIP := engineContainerIP(t, bin, xdgDir, redisName, icNet)
	jfIP := engineContainerIP(t, bin, xdgDir, jfName, jfNet)
	waitProbeHTTPEngine(t, bin, xdgDir, icNet, serverIP, ContainerHTTPPort, PingPath, 12*time.Minute)
	waitProbeHTTPEngine(t, bin, xdgDir, icNet, mlIP, MLHTTPPort, "/ping", 5*time.Minute)
	waitProbeTCPEngine(t, bin, xdgDir, icNet, dbIP, DatabasePort, 3*time.Minute)
	waitProbeTCPEngine(t, bin, xdgDir, icNet, redisIP, RedisPort, 3*time.Minute)
	waitProbeHTTPEngine(t, bin, xdgDir, jfNet, jfIP, curatedjf.ContainerHTTPPort, curatedjf.HealthPath, 5*time.Minute)

	// ===== 修前红正探先证:引擎默认态跨网可达性如实登记(不构成断言;
	// 模型断言在 enforcement 之后)=====
	res := probeHTTPEngine(t, bin, xdgDir, jfNet, serverIP, ContainerHTTPPort, PingPath)
	t.Logf("engine-default cross-net probe (pre-enforcement): reached=%v raw=%q", res.reached, res.raw)

	// ===== 隔离实施:appnet 成对 drop 投放实际承载转发的 rootless netns
	// 并读回对账(不能确认 = Fatal;调用方语义 = 拒启)=====
	var prefixes []netip.Prefix
	for _, n := range []string{icNet, jfNet} {
		p, err := netip.ParsePrefix(engineNetSubnet(t, bin, xdgDir, n))
		if err != nil {
			t.Fatalf("engine subnet of %s: %v", n, err)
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

	// ===== 正探捕获先证(规则在场):同网正探仍可达 =====
	waitProbeHTTPEngine(t, bin, xdgDir, icNet, serverIP, ContainerHTTPPort, PingPath, time.Minute)
	waitProbeTCPEngine(t, bin, xdgDir, icNet, dbIP, DatabasePort, time.Minute)
	waitProbeHTTPEngine(t, bin, xdgDir, jfNet, jfIP, curatedjf.ContainerHTTPPort, curatedjf.HealthPath, time.Minute)

	// ===== 跨应用五矩阵(network_isolation_test.go docker 形态同款)=====
	for _, leg := range []struct {
		fromNet, ip string
		port        int
		tcp         bool
		label       string
	}{
		{jfNet, serverIP, ContainerHTTPPort, false, "immich server HTTP"},
		{jfNet, mlIP, MLHTTPPort, false, "immich ML HTTP"},
		{jfNet, dbIP, DatabasePort, true, "immich database TCP"},
		{jfNet, redisIP, RedisPort, true, "immich redis TCP"},
		{icNet, jfIP, curatedjf.ContainerHTTPPort, false, "jellyfin HTTP"},
	} {
		if leg.tcp {
			if probeTCPEngine(t, bin, xdgDir, leg.fromNet, leg.ip, leg.port) {
				t.Fatalf("cross-app isolation broken under enforcement: the %s network reached %s (%s:%d, nc connected)",
					leg.fromNet, leg.label, leg.ip, leg.port)
			}
			continue
		}
		if res := probeHTTPEngine(t, bin, xdgDir, leg.fromNet, leg.ip, leg.port, "/"); res.reached {
			t.Fatalf("cross-app isolation broken under enforcement: the %s network reached %s at %s:%d; probe: %s",
				leg.fromNet, leg.label, leg.ip, leg.port, res.raw)
		}
	}

	// ===== 保留面:宿主 127.0.0.1 私有通路仍在听;LAN 面关闭;出网可用 =====
	waitHostDial(t, icPort, "immich loopback private path")
	waitHostDial(t, jfPort, "jellyfin loopback private path")
	if lanIP := primaryLocalIPv4(t); lanIP != "" {
		for _, f := range []struct {
			port int
			what string
		}{{icPort, "immich"}, {jfPort, "jellyfin"}} {
			if c, err := net.DialTimeout("tcp", net.JoinHostPort(lanIP, fmt.Sprint(f.port)), 2*time.Second); err == nil {
				_ = c.Close()
				t.Fatalf("the %s backend entry face answers on the LAN address %s:%d — the direct-connect fallback form is present (must be loopback-only)",
					f.what, lanIP, f.port)
			}
		}
		if out, err := tryEngine(context.Background(), bin, xdgDir, nil,
			"run", "--rm", "--network", icNet, probeImage, "ping", "-c", "1", "-W", "3", lanIP); err != nil {
			t.Fatalf("app egress must stay available (ping %s from the immich network): %v (%s)", lanIP, err, out)
		}
	} else {
		t.Log("environment: no global IPv4 address on this host; the LAN-face negative and egress probe are not adjudicable")
	}
}

// ===== rootless 形态的引擎机械(词面三分类/TCP nc 面与 docker 形态同款,
// 实机钉死注释见文件头;区别只在 env 注入与引擎方言)=====

func engineNetSubnet(t *testing.T, bin, xdgDir, netName string) string {
	t.Helper()
	// podman 的 network inspect 是数组且子网字段为 subnets(与 docker 的
	// IPAM.Config 模板方言不同,实机钉死):jq 语义由 firstSubnetJSON 承担。
	out := runEngine(t, bin, xdgDir, "network", "inspect", netName)
	subnet := firstSubnetJSON(t, out)
	if subnet == "" {
		t.Fatalf("engine network %q reports no IPv4 subnet: %s", netName, out)
	}
	return subnet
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

func waitRunningEngine(t *testing.T, bin, xdgDir string, names ...string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	pending := append([]string{}, names...)
	for len(pending) > 0 {
		var still []string
		for _, n := range pending {
			out, err := tryEngine(context.Background(), bin, xdgDir, nil, "inspect", "-f", "{{.State.Running}}", n)
			if err != nil || strings.TrimSpace(out) != "true" {
				still = append(still, n)
			}
		}
		pending = still
		if len(pending) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("containers never reached running: %v", pending)
		}
		time.Sleep(2 * time.Second)
	}
}

// publishedPortsEngine 从引擎读回发布面并逐面比对(绑定数组非空才算发布
// ——EXPOSE 的 null 绑定不是发布;loopback 绑定读回的 HostIp=127.0.0.1,
// 契约按「恰这些 face、宿主端口恰等」判,与 docker 形态同纪律)。
func publishedPortsEngine(t *testing.T, bin, xdgDir, name string, want map[string]string) {
	t.Helper()
	out := runEngine(t, bin, xdgDir, "inspect", "-f", "{{json .NetworkSettings.Ports}}", name)
	var ports map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &ports); err != nil {
		t.Fatalf("decode published ports of %s: %v (%s)", name, err, out)
	}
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
		var binds []struct {
			HostIp   string
			HostPort string
		}
		raw, ok := published[face]
		if !ok || json.Unmarshal(raw, &binds) != nil || len(binds) == 0 {
			t.Fatalf("declared face %s not published: %v", face, ports)
		}
		for _, b := range binds {
			if b.HostPort != hostPort {
				t.Fatalf("declared face %s bound to host port %s (want %s)", face, b.HostPort, hostPort)
			}
			if b.HostIp != "" && b.HostIp != "127.0.0.1" {
				t.Fatalf("declared face %s bound to %s (the entry contract is loopback-only; a wildcard bind is the direct-connect fallback form)", face, b.HostIp)
			}
		}
	}
}

// probeHTTPEngine 是词面三分类的引擎无关版(分类判据与 docker 形态逐字
// 同款;不可分类 = Fatal,不折算)。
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

// probeTCPEngine 是非 HTTP TCP 面的 nc -z 探测(open exit 0 / closed 非 0,
// 实机钉死;不落 wget 对「已连通但非 HTTP」的误判陷阱)。
func probeTCPEngine(t *testing.T, bin, xdgDir, netName, ip string, port int) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, err := tryEngine(ctx, bin, xdgDir, nil,
		"run", "--rm", "--network", netName, probeImage, "nc", "-z", "-w", "3",
		ip, fmt.Sprint(port))
	return err == nil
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

func waitProbeTCPEngine(t *testing.T, bin, xdgDir, netName, ip string, port int, budget time.Duration) {
	t.Helper()
	deadline := time.Now().Add(budget)
	for !probeTCPEngine(t, bin, xdgDir, netName, ip, port) {
		if time.Now().After(deadline) {
			t.Fatalf("TCP face %s:%d on %s never accepted a connection from its own network", ip, port, netName)
		}
		time.Sleep(3 * time.Second)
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
