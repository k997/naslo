package instance

// 真实资源冲突判定契约测试(naslo-lim.3 验收;architecture.md §5.2「真实
// 资源冲突与关系验证」)。
//
// 原则 9(后端行为实机钉死):listen 冲突矩阵逐格用本机真 listener 自钉
// ——判定结论必须等于当下 net.Listen 的实际成功/失败;判定与真实 bind
// 分叉即测试红。钉死平台条件:Linux,net.ipv6.bindv6only=0(Linux 默认),
// Go net.Listen 默认 SO_REUSEADDR、无 SO_REUSEPORT。
//
// 2026-10-06 真机实验逐字记录(go1.27.1-X:nodwarf5 linux/amd64,
// bindv6only=0;A 先绑并保持,B 再绑):
//
//	v4wild->v4wild                            | B-LISTEN FAILED (conflict): bind: address already in use
//	v4wild->v4specific(127.0.0.1)             | B-LISTEN FAILED (conflict): bind: address already in use
//	v4specific(127.0.0.1)->v4wild             | B-LISTEN FAILED (conflict): bind: address already in use
//	v4specific(127.0.0.1)->v4specific(127.0.0.1) | B-LISTEN FAILED (conflict): bind: address already in use
//	v4specific(127.0.0.1)->v4specific(127.0.0.2) | B-LISTEN OK (coexist)
//	v6wild->v6wild                            | B-LISTEN FAILED (conflict): bind: address already in use
//	v6wild->v4wild                            | B-LISTEN FAILED (conflict): bind: address already in use
//	v4wild->v6wild                            | B-LISTEN FAILED (conflict): bind: address already in use
//	v6wild->v4specific(127.0.0.1)             | B-LISTEN FAILED (conflict): bind: address already in use
//	v4specific(127.0.0.1)->v6specific([::1])  | B-LISTEN OK (coexist)
//	v6specific([::1])->v4specific(127.0.0.1)  | B-LISTEN OK (coexist)
//	v6specific([::1])->v6wild                 | B-LISTEN FAILED (conflict): bind: address already in use
//	v6wild->v6specific([::1])                 | B-LISTEN FAILED (conflict): bind: address already in use
//	tcp6explicit[v6wild]->v4wild              | B-LISTEN FAILED (conflict): bind: address already in use
//	tcp4explicit[v4wild]->v6wild              | B-LISTEN FAILED (conflict): bind: address already in use
//	diffport A=tcp/127.0.0.1:23480 B=tcp/127.0.0.1:23481 | B-LISTEN OK (coexist)
//	A=[::ffff:127.0.0.1]:23500 B=127.0.0.1:23500 | CONFLICT: bind: address already in use
//	A=[::ffff:127.0.0.1]:23501 B=0.0.0.0:23501   | CONFLICT: bind: address already in use
//	A=[::ffff:127.0.0.2]:23502 B=127.0.0.1:23502 | COEXIST
//	A=[::ffff:0.0.0.0]:23503 B=0.0.0.0:23503     | CONFLICT: bind: address already in use
//
// 网络命名空间边界(2026-10-06 docker 实测,alpine:3.20):宿主
// hostlisten 监听 127.0.0.1:23492 的同时,容器在其自身 network
// namespace 监听同一端口 23492——两者同时成立并各自应答(host/body),
// 宿主 `ss -ltn` 只见宿主 listener,容器 `netstat -ltn` 只见容器
// listener。跨 netns 永不冲突。

import (
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/testutil"
)

// freePort 领一个当下空闲的端口(领完即还;真绑时如遇抢占按 skip 处理)。
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe free port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// realBind 把判定类型的 Listen 变成真 listener(原则 9 的实测腿)。
func realBind(t *testing.T, l Listen) (func(), error) {
	t.Helper()
	addr := net.JoinHostPort(l.Address, strconv.Itoa(l.Port))
	ln, err := net.Listen(l.Network, addr)
	if err != nil {
		return nil, err
	}
	return func() { _ = ln.Close() }, nil
}

func TestListenConflictMatrixPinnedByRealBind(t *testing.T) {
	wild4 := func(net_ string) Listen { return Listen{Network: net_, Address: "0.0.0.0"} }
	wild6 := func(net_ string) Listen { return Listen{Network: net_, Address: "::"} }
	cells := []struct {
		name         string
		a, b         Listen
		wantConflict bool // 上方逐字实验记录的结论
	}{
		{"v4wild x v4wild", wild4("tcp"), wild4("tcp"), true},
		{"v4wild x v4specific", wild4("tcp"), Listen{Network: "tcp", Address: "127.0.0.1"}, true},
		{"v4specific x v4wild", Listen{Network: "tcp", Address: "127.0.0.1"}, wild4("tcp"), true},
		{"v4specific x v4specific same", Listen{Network: "tcp", Address: "127.0.0.1"}, Listen{Network: "tcp", Address: "127.0.0.1"}, true},
		{"v4specific x v4specific diff", Listen{Network: "tcp", Address: "127.0.0.1"}, Listen{Network: "tcp", Address: "127.0.0.2"}, false},
		{"v6wild x v6wild", wild6("tcp"), wild6("tcp"), true},
		{"v6wild x v4wild", wild6("tcp"), wild4("tcp"), true},
		{"v4wild x v6wild", wild4("tcp"), wild6("tcp"), true},
		{"v6wild x v4specific", wild6("tcp"), Listen{Network: "tcp", Address: "127.0.0.1"}, true},
		{"v4specific x v6specific", Listen{Network: "tcp", Address: "127.0.0.1"}, Listen{Network: "tcp", Address: "::1"}, false},
		{"v6specific x v4specific", Listen{Network: "tcp", Address: "::1"}, Listen{Network: "tcp", Address: "127.0.0.1"}, false},
		{"v6specific x v6wild", Listen{Network: "tcp", Address: "::1"}, wild6("tcp"), true},
		{"v6wild x v6specific", wild6("tcp"), Listen{Network: "tcp", Address: "::1"}, true},
		{"tcp6exp v6wild x v4wild", wild6("tcp6"), wild4("tcp"), true},
		{"tcp4exp v4wild x v6wild", wild4("tcp4"), wild6("tcp"), true},
		{"v4mappedspecific x v4specific same", Listen{Network: "tcp", Address: "::ffff:127.0.0.1"}, Listen{Network: "tcp", Address: "127.0.0.1"}, true},
		{"v4mappedspecific x v4wild", Listen{Network: "tcp", Address: "::ffff:127.0.0.1"}, wild4("tcp"), true},
		{"v4mappedspecific x v4specific diff", Listen{Network: "tcp", Address: "::ffff:127.0.0.2"}, Listen{Network: "tcp", Address: "127.0.0.1"}, false},
		{"v4mappedwild x v4wild", Listen{Network: "tcp", Address: "::ffff:0.0.0.0"}, wild4("tcp"), true},
	}
	for _, tc := range cells {
		t.Run(tc.name, func(t *testing.T) {
			port := freePort(t)
			a, b := tc.a, tc.b
			a.Port, b.Port = port, port

			// 判定腿:结论必须与实验记录一致。
			if got := conflictBetween(a, b).hit; got != tc.wantConflict {
				t.Fatalf("judgment = %v, want conflict=%v (pinned matrix 2026-10-06)", got, tc.wantConflict)
			}

			// 实测腿:当下真机重钉。判定与真实 bind 分叉即红(平台条件
			// 漂移不允许静默)。
			releaseA, err := realBind(t, a)
			if err != nil {
				t.Skipf("live re-pin impossible on this host (first bind %s failed: %v); judgment leg still asserted", net.JoinHostPort(a.Address, strconv.Itoa(port)), err)
			}
			defer releaseA()
			releaseB, err := realBind(t, b)
			if tc.wantConflict {
				if err == nil {
					releaseB()
					t.Fatalf("real bind SUCCEEDED but the pinned matrix says conflict: judgment and reality diverge on %s", tc.name)
				}
				return
			}
			if err != nil {
				t.Fatalf("real bind FAILED but the pinned matrix says coexist: judgment and reality diverge on %s: %v", tc.name, err)
			}
			releaseB()
		})
	}
}

func TestListenDifferentPortCoexists(t *testing.T) {
	a := Listen{Network: "tcp", Address: "127.0.0.1", Port: freePort(t)}
	// naslo-o5u9:b 的端口改独立探针领取。原形态用 a.Port+1——邻位从未
	// 被验证空闲,而 freePort 的探针恰把内核 ephemeral 游标推进到 P 的
	// 邻位,多套件并行重载下下一个出站连接即可领走 P+1,realBind(b) 撞
	// EADDRINUSE(2026-10-13 取证:o5u9 注入探针逐字复现 0.00s
	// "real bind failed across different ports … address already in use",
	// /tmp/o5u9-red-pre-fix.log)。被钉属性是「不同端口共存」,邻接不是
	// 属性的一部分;两端口各自当下验证空闲,与 a 腿同 TOCTOU 窗口。
	b := Listen{Network: "tcp", Address: "127.0.0.1", Port: freePort(t)}
	for b.Port == a.Port {
		b.Port = freePort(t)
	}
	if c := conflictBetween(a, b); c.hit {
		t.Fatalf("different ports judged conflict: %+v", c)
	}
	// 实测腿。
	releaseA, err := realBind(t, a)
	if err != nil {
		t.Skipf("live re-pin impossible: %v", err)
	}
	defer releaseA()
	releaseB, err := realBind(t, b)
	if err != nil {
		t.Fatalf("real bind failed across different ports: %v", err)
	}
	releaseB()
}

// TestListenV6SpecificPairUnpinnedOnThisHost 补记录:v6 具体×v6 具体
// 不同地址的「共存」格在本机只有 ::1 一个 IPv6 地址,无法实测钉死
// (原则 9 的诚实边界,不冒充全知);判定按与 v4 相同的内核规则外推。
// 本格只钉判定不钉真机;若平台规则不同,将由同址格的实测腿暴露。
func TestListenV6SpecificPairUnpinnedOnThisHost(t *testing.T) {
	a := Listen{Network: "tcp", Address: "2001:db8::1", Port: freePort(t)}
	b := Listen{Network: "tcp", Address: "2001:db8::2", Port: a.Port}
	if c := conflictBetween(a, b); c.hit {
		t.Fatalf("different specific v6 addresses judged conflict: %+v", c)
	}
	same := Listen{Network: "tcp", Address: "::1", Port: a.Port}
	if c := conflictBetween(same, same); !c.hit {
		t.Fatal("identical specific v6 address judged coexist")
	}
}

// TestNamespaceBoundaryPinnedByDockerIsolation 用真实容器 network
// namespace 钉「容器内监听不算宿主占用」:同一端口在宿主与容器各自成立,
// 宿主 ss 看不见容器 listener;判定面对不同命名空间标识永不判冲突。
// 无 docker 的环境:跳过实测腿,命名空间标识的纯判定由下一格覆盖。
func TestNamespaceBoundaryPinnedByDockerIsolation(t *testing.T) {
	port := freePort(t)

	// 宿主腿:先在宿主 netns 监听。
	releaseHost, err := realBind(t, Listen{Network: "tcp", Address: "127.0.0.1", Port: port})
	if err != nil {
		t.Fatalf("host bind: %v", err)
	}
	defer releaseHost()

	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("docker unavailable on this host: the netns boundary is pinned by the 2026-10-06 manual experiment (see test file header); pure judgment covered by the next test")
	}
	// 起容器前孤儿清点(dockerorphans 公共门合同;读面失败按其自身合同
	// 降级为只报告——本腿随后的 docker run 失败仍走各自 Skipf)。
	testutil.ReapOrphanStacks(t, docker)

	// 容器腿:容器在其自身 netns 监听同一端口。容器携带会话标签
	// (testutil.StampBareSession,词形 naslo-lim3-netns-*):--rm 只管
	// 容器死后自净,被杀会话遗留的正是活着的 while-true 循环容器,由
	// 清扫按属主证据 rm -f 回收(naslo-6djz)。
	name := netnsContainerName()
	container := Listen{Network: "tcp", Address: "0.0.0.0", Port: port, Namespace: "docker:" + name}
	if c := conflictBetween(Listen{Network: "tcp", Address: "127.0.0.1", Port: port}, container); c.hit {
		t.Fatal("judgment claims cross-namespace listen conflict: container netns occupancy must not count against the host (architecture.md §5.2)")
	}

	out, err := exec.Command(docker, "run", "-d", "--rm", "--name", name,
		"--label", testutil.StampBareSession(t, t.TempDir()),
		"alpine:3.20",
		"sh", "-c", fmt.Sprintf("while true; do nc -l -p %d >/dev/null; done", port)).Output()
	if err != nil {
		t.Skipf("docker run failed (daemon present but image/run unavailable): %v", err)
	}
	cid := strings.TrimSpace(string(out))
	t.Cleanup(func() {
		_ = exec.Command(docker, "stop", "-t", "1", cid).Run()
	})

	// 容器 listener 就绪并可达(同端口,跨 netns 同时成立)。
	contIP := ""
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		out, err := exec.Command(docker, "inspect", "-f",
			"{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", cid).Output()
		if err == nil {
			contIP = strings.TrimSpace(string(out))
			if contIP != "" {
				conn, derr := net.DialTimeout("tcp", net.JoinHostPort(contIP, strconv.Itoa(port)), 500*time.Millisecond)
				if derr == nil {
					conn.Close()
					break
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	if contIP == "" {
		t.Fatal("container listener never became reachable on the same port the host holds")
	}

	// 宿主 ss 视角:容器 netns 的监听不出现在宿主 ss 输出(容器 IP 形态
	// 的行不存在),宿主自己的行存在。
	ssOut, err := exec.Command("ss", "-ltn").Output()
	if err == nil {
		if strings.Contains(string(ssOut), contIP+":") {
			t.Fatalf("container netns listener leaked into host ss output:\n%s", ssOut)
		}
		if !strings.Contains(string(ssOut), "127.0.0.1:"+strconv.Itoa(port)) {
			t.Fatalf("host listener missing from ss output:\n%s", ssOut)
		}
	}

	// 宿主腿在容器监听全程保持成立:宿主 listener 一直由 defer 释放前
	// 持有,容器同端口监听同时可达——跨 netns 共存实测完成。
}

// netnsContainerName 生成 netns 腿容器的名字(写手单点,词形
// naslo-lim3-netns-<nano>)。词形与 testutil 裸容器清点读面的等价由
// TestNetnsContainerNameInSweepNamespace 钉死(镜像+钉测;漂移即红,
// naslo-6djz)。
func netnsContainerName() string {
	return fmt.Sprintf("naslo-lim3-netns-%d", time.Now().UnixNano())
}

// TestNetnsContainerNameInSweepNamespace 钉死写手↔清点读面等价:本面
// 写手词形必须落进 dockerorphans 裸容器清点读面(被杀会话遗留的活循环
// 容器才可回收),越界词形必须被拒(宽 match 禁止)。纯单元,无 docker
// 前提。
func TestNetnsContainerNameInSweepNamespace(t *testing.T) {
	name := netnsContainerName()
	if !testutil.BareSweepCovers(name) {
		t.Fatalf("netns leg container name %q outside the orphan sweep read face (writer/reader drift, naslo-6djz)", name)
	}
	for _, off := range []string{
		"naslo-lim3-netns-x",     // nano 段非数字
		"naslo-lim3-netns-123-x", // 尾部挂靠
		"naslo-lim3-netx-123",    // 家族 literal 挂靠
		"mynaslo-lim3-netns-123", // 前缀挂靠
	} {
		if testutil.BareSweepCovers(off) {
			t.Fatalf("sweep read face wrongly admits %q (wide match forbidden)", off)
		}
	}
}

func TestNamespaceLabelsNeverConflict(t *testing.T) {
	port := freePort(t)
	host := Listen{Network: "tcp", Address: "0.0.0.0", Port: port}
	ns1 := Listen{Network: "tcp", Address: "0.0.0.0", Port: port, Namespace: "docker:abc"}
	ns2 := Listen{Network: "tcp", Address: "0.0.0.0", Port: port, Namespace: "docker:def"}
	if c := conflictBetween(host, ns1); c.hit {
		t.Fatalf("host vs container netns judged conflict: %+v", c)
	}
	if c := conflictBetween(ns1, ns2); c.hit {
		t.Fatalf("two distinct container netns judged conflict: %+v", c)
	}
	if c := conflictBetween(ns1, ns1); !c.hit {
		t.Fatal("identical netns wildcard pair judged coexist")
	}
}

// TestUnixSocketConflictPinnedByRealBind:socket path 用临时目录真钉
// ——同 path 二次绑真失败,判定同判;不同 path 真共存。
func TestUnixSocketConflictPinnedByRealBind(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "adm.sock")
	p2 := filepath.Join(dir, "other.sock")

	l1, err := net.Listen("unix", p1)
	if err != nil {
		t.Fatalf("first unix bind: %v", err)
	}
	defer l1.Close()

	if c := conflictBetween(UnixSocket{Path: p1}, UnixSocket{Path: p1}); !c.hit {
		t.Fatal("same unix socket path judged coexist")
	}
	if _, err := net.Listen("unix", p1); err == nil {
		t.Fatal("real second bind on the same unix socket path succeeded: reality contradicts the judgment")
	}
	if c := conflictBetween(UnixSocket{Path: p1}, UnixSocket{Path: p2}); c.hit {
		t.Fatalf("different unix socket paths judged conflict: %+v", c)
	}
	l2, err := net.Listen("unix", p2)
	if err != nil {
		t.Fatalf("real second bind on a different path failed: %v", err)
	}
	l2.Close()

	// 判定 path 归一:尾分隔符与同址形态在归一后同址(先归一再判定,
	// 判定函数只消费归一值)。
	n1, err := NormalizeResource(UnixSocket{Path: p1})
	if err != nil {
		t.Fatalf("normalize socket: %v", err)
	}
	n2, err := NormalizeResource(UnixSocket{Path: p1 + string(filepath.Separator)})
	if err != nil {
		t.Fatalf("normalize socket with trailing separator: %v", err)
	}
	if c := conflictBetween(n1, n2); !c.hit {
		t.Fatal("same path after normalization judged conflict-free")
	}
}

// TestPathUsageMatrix 钉 §5.2 的 path 语义:同一目录被多个协议合法共享
// 不自动构成冲突;排他声明(挂载点/格式化目标等 Claim)与既有占用冲突。
func TestPathUsageMatrix(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "media")
	q := filepath.Join(dir, "other")

	if c := conflictBetween(PathUse{Path: p, Mode: PathServe}, PathUse{Path: p, Mode: PathServe}); c.hit {
		t.Fatalf("two protocol serves of one directory judged conflict (§5.2: legal sharing is not a path conflict): %+v", c)
	}
	if c := conflictBetween(PathUse{Path: p, Mode: PathServe}, PathUse{Path: p, Mode: PathClaim}); !c.hit {
		t.Fatal("claim over a served path judged coexist")
	}
	if c := conflictBetween(PathUse{Path: p, Mode: PathClaim}, PathUse{Path: p, Mode: PathClaim}); !c.hit {
		t.Fatal("two exclusive claims judged coexist")
	}
	if c := conflictBetween(PathUse{Path: p, Mode: PathClaim}, PathUse{Path: q, Mode: PathClaim}); c.hit {
		t.Fatalf("claims on different paths judged conflict: %+v", c)
	}
	// 判定 path 归一:尾分隔符同址(先归一再判定)。
	nServe, err := NormalizeResource(PathUse{Path: p, Mode: PathServe})
	if err != nil {
		t.Fatalf("normalize serve: %v", err)
	}
	nClaim, err := NormalizeResource(PathUse{Path: p + string(filepath.Separator), Mode: PathClaim})
	if err != nil {
		t.Fatalf("normalize claim: %v", err)
	}
	if c := conflictBetween(nServe, nClaim); !c.hit {
		t.Fatal("same path after normalization judged conflict-free")
	}
}

func TestDeviceIdentityConflict(t *testing.T) {
	if c := conflictBetween(Device{ID: "wwn-0x5000cca"}, Device{ID: "wwn-0x5000cca"}); !c.hit {
		t.Fatal("same device judged coexist")
	}
	if c := conflictBetween(Device{ID: "wwn-0x5000cca"}, Device{ID: "wwn-0x5000ccb"}); c.hit {
		t.Fatal("different devices judged conflict")
	}
	// 归一去首尾空白后再比对(空白会让占用分裂成两份)。
	n1, err := NormalizeResource(Device{ID: " dev-1 "})
	if err != nil {
		t.Fatalf("normalize device: %v", err)
	}
	n2, err := NormalizeResource(Device{ID: "dev-1"})
	if err != nil {
		t.Fatalf("normalize device: %v", err)
	}
	if c := conflictBetween(n1, n2); !c.hit {
		t.Fatal("device id not trimmed before comparison: occupancy would split on whitespace")
	}
}

func TestResourceNormalizationRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		r    Resource
	}{
		{"port zero", Listen{Address: "127.0.0.1", Port: 0}},
		{"port overflow", Listen{Address: "127.0.0.1", Port: 65536}},
		{"bad ip", Listen{Address: "999.1.1.1", Port: 1}},
		{"bad network", Listen{Address: "127.0.0.1", Port: 1, Network: "udp"}},
		{"empty socket path", UnixSocket{Path: "  "}},
		{"empty device id", Device{ID: ""}},
		{"oversize device id", Device{ID: strings.Repeat("d", 257)}},
		{"empty path", PathUse{Path: "", Mode: PathServe}},
		{"unknown path mode", PathUse{Path: "/tmp/x", Mode: PathMode("Watch")}},
	}
	for _, tc := range cases {
		if _, err := NormalizeResource(tc.r); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want typed SCHEMA_INVALID", tc.name, err)
		}
	}
	// 未知 Resource 实现是封闭集外的事物:typed 拒绝。
	if _, err := NormalizeResource(unknownResource{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unknown resource type: err = %v, want typed SCHEMA_INVALID", err)
	}
	// 合法形态:缺省网络与空地址归一为 v4 通配;v4-mapped 折叠。
	got, err := NormalizeResource(Listen{Port: 445})
	if err != nil {
		t.Fatalf("normalize minimal listen: %v", err)
	}
	if l := got.(Listen); l.Network != "tcp" || l.Address != "0.0.0.0" {
		t.Fatalf("minimal listen normalized to %+v, want tcp/0.0.0.0 (ss 的 *:port 形态)", l)
	}
	got, err = NormalizeResource(Listen{Address: "::ffff:127.0.0.1", Port: 445})
	if err != nil {
		t.Fatalf("normalize mapped listen: %v", err)
	}
	if l := got.(Listen); l.Address != "127.0.0.1" {
		t.Fatalf("v4-mapped address normalized to %q, want folded 127.0.0.1 (2026-10-06 experiment)", l.Address)
	}
}

type unknownResource struct{}

func (unknownResource) isResource() {}
