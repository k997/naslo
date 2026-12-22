package testutil

// dockerorphans_test.go — 竖切容器/网络泄漏治理的机制钉测(naslo-d64h)。
//
// 泄漏面(naslo-d64h 票面实证):真实 docker 竖切(compose up 腿)的测试
// 进程被杀(SIGKILL/超时)时 t.Cleanup 不运行,compose 栈(容器+网络+卷)
// 遗留宿主;累积耗尽 docker 地址池,后续竖切
// "all predefined address pools have been fully subnetted" 连环红。
//
// 机制合同(先红后修,本文件是红面):
//   1. 会话标记:每条真实 docker 竖切在临时根写 .naslo-vertical-session.json
//      (pid + /proc/<pid>/stat starttime + boot_id);正常收尾随 t.TempDir
//      消失。MarkVerticalSession 是唯一合法写手。
//   2. 孤儿清点清扫:ReapOrphanStacks 清点宿主上 nas-<16hex> 命名空间的
//      compose 项目(naming.go 的纯寻址命名空间,宽 match 禁止——宿主上
//      有大量用户自己的 compose 项目),按可证明的恢复条件裁决:
//        - 标记存在且属主已死(pid 消失/starttime 漂移/boot_id 轮转)
//          → 孤儿,强制回收(容器 rm -f → 网络 rm → 卷 rm,逐字存证);
//        - 标记存在且属主存活 → 不碰(并行会话持有,不能排除);
//        - 无标记(机制前遗留/产品栈/用户栈)→ 只报告,不回收
//          (证据不足不销毁,纪律:无证据不归因、删除资源需授权)。
//   3. 裸容器面(naslo-zb3i):jf 裸 docker run 容器(naslo-jf-<role>-
//      <seq>-<nano>,TestReapOrphanBareSessionContainersRealDocker 是红
//      面)凭 VerticalSessionLabelKey 标签指向的标记按同一裁决回收;
//      无标签(机制前遗留)/标记缺席 → 只报告,手工收口。
//   4. 裸容器家族面(naslo-6djz):restic s3 竖切、s3gateway 竖切与
//      instance conflicts netns 腿(--rm,泄漏的正是活着的 while-true
//      循环容器)三家族纳入同一标记+清点合同,
//      TestReapOrphanBareSessionFamiliesRealDocker 是红面;词形逐字镜像
//      各面写手,写手侧经 BareSweepCovers 钉测钉写手↔读面等价。
//
// 受控构造泄漏:docker create(Created 态,从不运行)+ 网络/卷 create,
// 带真实 compose 标签面(compose 5.0.2/docker 29.2.1 实测:working_dir
// 只落容器,网络/卷只有 project 标签——项目裁决只能从容器的
// working_dir 证据出发)。死属主用真实子进程构造(读其 starttime 后
// 等其退出),不杀任何真实会话。每条腿 t.Cleanup 兜底清理 + 复核零残留
// (清理证据在 log)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/providers/container"
)

// testProject 频出本腿专用的确定性 nas-<16hex> 项目名(哈希域与产品
// derivation 分离,永不与真实应用栈相撞;形状必须落在同一命名空间白
// 名单里——这正是 sweep 的过滤面)。
func testProject(leg string) string {
	sum := sha256.Sum256([]byte("naslo:testutil:dockerorphans:" + leg + "\n"))
	return "nas-" + hex.EncodeToString(sum[:])[:16]
}

// TestDockerOrphansNamespacePinned 钉死本机制过滤面与产品命名空间的等
// 价性:naming.go 改词法而 sweep 不同步时,此钉红(漂移在合并前暴露)。
func TestDockerOrphansNamespacePinned(t *testing.T) {
	if orphanProjectRe.String() != container.ProjectNamePattern.String() {
		t.Fatalf("orphan sweep namespace %q drifted from naming.go %q",
			orphanProjectRe.String(), container.ProjectNamePattern.String())
	}
	if !orphanProjectRe.MatchString(container.ProjectName("app:Alpha/42")) {
		t.Fatalf("sweep namespace refuses a product-derived project name %q",
			container.ProjectName("app:Alpha/42"))
	}
}

func needDockerBin(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("docker")
	if err != nil {
		t.Skipf("docker binary not available (mechanism legs skip): %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, bin, "version", "--format", "{{.Server.Version}}").CombinedOutput(); err != nil {
		t.Skipf("docker daemon not reachable (mechanism legs skip): %v (%s)", err, out)
	}
	return bin
}

// needCachedBusybox 门控合成栈的镜像前提(竖切纪律:不真拉外网镜像)。
func needCachedBusybox(t *testing.T, bin string) {
	t.Helper()
	out, err := exec.Command(bin, "images", "-q", "busybox:latest").Output()
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		t.Skipf("image busybox:latest not cached locally (mechanism legs skip): %v", err)
	}
}

// deadChildIdentity 构造一个确定已死的真实进程并带回其生前 starttime:
// 起真子进程 → 趁活读 /proc/<pid>/stat starttime → 等其退出。返回的
// (pid, start) 组合在死亡后保持可查询判死(pid 消失或 starttime 对不上
// 即死),不杀任何真实会话。
func deadChildIdentity(t *testing.T) (int, string) {
	t.Helper()
	cmd := exec.Command("/bin/sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatalf("spawn child for dead-owner marker: %v", err)
	}
	pid := cmd.Process.Pid
	start, err := readProcStartTicks(pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		t.Fatalf("read child starttime (pid %d): %v", pid, err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill own child (pid %d): %v", pid, err)
	}
	_, _ = cmd.Process.Wait()
	// 写后必观察:子进程确已死(/proc 条目消失),死亡的证明属于本腿证据。
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := readProcStartTicks(pid); err != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("child pid %d still alive after kill — cannot build dead-owner evidence", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return pid, start
}

// syntheticStack 受控构造一个带真实 compose 标签面的"栈":Created 态
// 容器(从不运行)+ 网络 + 可选卷,项目名落在 nas- 命名空间,working_dir
// 指向 legRoot 下的模拟竖切布局。返回的资源由调用方 t.Cleanup 兜底。
func syntheticStack(t *testing.T, bin, project, legRoot string, withVolume bool) {
	t.Helper()
	wd := filepath.Join(legRoot, "001", "compose", "app-synth")
	if err := os.MkdirAll(wd, 0o755); err != nil {
		t.Fatal(err)
	}
	name := project + "-probe-1"
	run := func(args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput(); err != nil {
			t.Fatalf("docker %s: %v (%s)", strings.Join(args, " "), err, out)
		}
	}
	run("create", "--name", name,
		"--label", "com.docker.compose.project="+project,
		"--label", "com.docker.compose.project.working_dir="+wd,
		"--label", "com.docker.compose.service=probe",
		"busybox:latest", "true")
	run("network", "create",
		"--label", "com.docker.compose.project="+project,
		project+"_default")
	if withVolume {
		run("volume", "create",
			"--label", "com.docker.compose.project="+project,
			project+"_probevol")
	}
	// 写后必观察:三面资源确实在场(构造失败即红,不带病断言)。
	if !stackPresent(t, bin, project) {
		t.Fatalf("synthetic stack %s not observed after creation", project)
	}
}

// stackPresent 复读引擎实际状态:项目下是否仍有任何容器或网络在场。
func stackPresent(t *testing.T, bin, project string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "ps", "-a", "--filter",
		"label=com.docker.compose.project="+project, "-q").Output()
	if err != nil {
		t.Fatalf("list containers of %s: %v", project, err)
	}
	if len(strings.TrimSpace(string(out))) > 0 {
		return true
	}
	out, err = exec.CommandContext(ctx, bin, "network", "ls", "--filter",
		"label=com.docker.compose.project="+project, "-q").Output()
	if err != nil {
		t.Fatalf("list networks of %s: %v", project, err)
	}
	return len(strings.TrimSpace(string(out))) > 0
}

// cleanupStack 兜底拆除(每条腿注册;正常路径多数资源已被 sweep 回收,
// rm 对已不存在资源的失败按"已回收"放行,残余逐字报错)。
func cleanupStack(t *testing.T, bin, project string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, bin, "rm", "-f", project+"-probe-1").CombinedOutput(); err != nil {
		t.Logf("cleanup rm %s: %v (%s)", project+"-probe-1", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.CommandContext(ctx, bin, "network", "rm", project+"_default").CombinedOutput(); err != nil {
		t.Logf("cleanup network rm %s: %v (%s)", project+"_default", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.CommandContext(ctx, bin, "volume", "rm", "-f", project+"_probevol").CombinedOutput(); err != nil {
		t.Logf("cleanup volume rm %s: %v (%s)", project+"_probevol", err, strings.TrimSpace(string(out)))
	}
	if stackPresent(t, bin, project) {
		t.Errorf("cleanup left residue in project %s", project)
	}
}

// writeMarker 按标记合同手写一份会话标记(模拟另一会话——写手合同本
// 身由 live 腿经 MarkVerticalSession 走真写手覆盖)。
func writeMarker(t *testing.T, root string, m verticalSessionMarker) {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, verticalSessionMarkerFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReapOrphanStacksRealDocker(t *testing.T) {
	bin := needDockerBin(t)
	needCachedBusybox(t, bin)

	deadPID, deadStart := deadChildIdentity(t)

	// 腿 1:属主已死(pid 消失)→ 必须回收容器+网络+卷。
	orphanRoot := filepath.Join(t.TempDir(), "TestFakeVertical1111111111")
	writeMarker(t, orphanRoot, verticalSessionMarker{PID: deadPID, StartTicks: deadStart, BootID: currentBootID(t)})
	orphanProj := testProject("orphan-dead-pid")
	syntheticStack(t, bin, orphanProj, orphanRoot, true)
	t.Cleanup(func() { cleanupStack(t, bin, orphanProj) })

	// 腿 2:boot_id 轮转(标记来自上次开机)→ 属主必已死,必须回收。
	rebootRoot := filepath.Join(t.TempDir(), "TestFakeVertical2222222222")
	writeMarker(t, rebootRoot, verticalSessionMarker{PID: os.Getpid(), StartTicks: ownStartTicks(t), BootID: "00000000-0000-0000-0000-000000000000"})
	rebootProj := testProject("orphan-rebooted-boot")
	syntheticStack(t, bin, rebootProj, rebootRoot, false)
	t.Cleanup(func() { cleanupStack(t, bin, rebootProj) })

	// 腿 3:属主存活(本测试进程自己)→ 不得触碰(并行会话持有面)。
	// 标记走真写手 MarkVerticalSession(写手→读手全链同钉)。
	liveRoot := filepath.Join(t.TempDir(), "TestFakeVertical3333333333")
	MarkVerticalSession(t, liveRoot)
	liveProj := testProject("live-owner-guard")
	syntheticStack(t, bin, liveProj, liveRoot, false)
	t.Cleanup(func() { cleanupStack(t, bin, liveProj) })

	// 腿 4:无标记(机制前遗留/非测试栈)→ 只报告不回收(无证据不销毁)。
	legacyRoot := filepath.Join(t.TempDir(), "TestFakeVertical4444444444")
	legacyProj := testProject("unmarked-report-only")
	syntheticStack(t, bin, legacyProj, legacyRoot, false)
	t.Cleanup(func() { cleanupStack(t, bin, legacyProj) })

	// 一次清点,四种裁决各自独立成立。
	ReapOrphanStacks(t, bin)

	if stackPresent(t, bin, orphanProj) {
		t.Fatalf("dead-owner orphan %s survived the sweep (leak-detection mechanism red)", orphanProj)
	}
	if stackPresent(t, bin, rebootProj) {
		t.Fatalf("boot-rotated orphan %s survived the sweep", rebootProj)
	}
	if !stackPresent(t, bin, liveProj) {
		t.Fatalf("live-owner stack %s was reaped — sweep must never touch a provably live session", liveProj)
	}
	if !stackPresent(t, bin, legacyProj) {
		t.Fatalf("unmarked stack %s was reaped — evidence-less destruction is forbidden (report-only contract)", legacyProj)
	}
	t.Logf("sweep verdicts observed: orphan(%s) reaped, reboot(%s) reaped, live(%s) untouched, unmarked(%s) untouched",
		orphanProj, rebootProj, liveProj, legacyProj)
}

// ownStartTicks 读本测试进程的 /proc starttime(活属主标记的原料)。
func ownStartTicks(t *testing.T) string {
	t.Helper()
	s, err := readProcStartTicks(os.Getpid())
	if err != nil {
		t.Fatalf("read own starttime: %v", err)
	}
	return s
}

// runBareSessionContainer 受控构造一个真实 `docker run -d` 裸容器(真
// run 词形,Running 态,与 jellyfin 竖切写手同形;镜像 busybox,用后即
// 清)。labelArg 为空 = 模拟机制前遗留(无标签);否则传
// VerticalSessionLabelKey=<root> 或 StampBareSession 的返回词形。
func runBareSessionContainer(t *testing.T, bin, name, labelArg string) {
	t.Helper()
	runBareSessionContainerCmd(t, bin, name, labelArg, nil, "sleep", "300")
}

// runBareSessionContainerCmd 同上,extraArgs 追加在镜像前的 run 旗标区
// (--rm 等家族真实词形旗标,naslo-6djz),cmd 为容器命令。
func runBareSessionContainerCmd(t *testing.T, bin, name, labelArg string, extraArgs []string, cmd ...string) {
	t.Helper()
	args := []string{"run", "-d", "--name", name}
	if labelArg != "" {
		args = append(args, "--label", labelArg)
	}
	args = append(args, extraArgs...)
	args = append(args, "busybox:latest")
	args = append(args, cmd...)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput(); err != nil {
		t.Fatalf("docker run %s: %v (%s)", name, err, out)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, bin, "rm", "-f", name).CombinedOutput(); err != nil {
			t.Logf("cleanup rm %s: %v (%s)", name, err, strings.TrimSpace(string(out)))
		}
	})
	// 写后必观察:容器确实在场,断言不带病起跑。
	if !bareContainerPresent(t, bin, name) {
		t.Fatalf("bare container %s not observed after docker run", name)
	}
}

// bareContainerPresent 复读引擎实际状态:该名字的容器是否仍在场
// (ps -a,含 Exited/Created;清点回收的容器从此消失)。
func bareContainerPresent(t *testing.T, bin, name string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "ps", "-a",
		"--filter", "name="+name, "--format", "{{.Names}}").Output()
	if err != nil {
		t.Fatalf("list container %s: %v", name, err)
	}
	for _, n := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(n) == name {
			return true
		}
	}
	return false
}

// TestReapOrphanBareSessionContainersRealDocker 裸容器面的机制钉测
// (naslo-zb3i,红面):jf 裸 docker run 容器被杀会话遗留时,清点凭
// 会话标签指向的标记按同一裁决回收。四种裁决一次清点各自独立成立:
//   - 属主已死(真实子进程构造)→ 必须回收;
//   - 属主存活(真写手 StampBareSession,本进程)→ 不得触碰;
//   - 无标签(机制前遗留,票面宿主实证的 5 个 Exited jf 容器即此态)
//     → 只报告不回收(无证据不销毁);
//   - 有标签但标记缺席(根被清/损坏)→ unknown 只报告。
//
// 合成容器是 busybox(never jellyfin 镜像):机制面按名字+标签+标记裁
// 决,与镜像无关;真实 jellyfin 词形由 jellyfin 包竖切自身覆盖。
func TestReapOrphanBareSessionContainersRealDocker(t *testing.T) {
	bin := needDockerBin(t)
	needCachedBusybox(t, bin)

	deadPID, deadStart := deadChildIdentity(t)

	// 腿 1:属主已死(pid 消失)→ 必须回收。
	orphanRoot := t.TempDir()
	writeMarker(t, orphanRoot, verticalSessionMarker{PID: deadPID, StartTicks: deadStart, BootID: currentBootID(t)})
	orphanName := BareSessionContainerName("reapred", 1)
	runBareSessionContainer(t, bin, orphanName, VerticalSessionLabelKey+"="+orphanRoot)

	// 腿 2:属主存活(本测试进程)→ 不得触碰。标签走真写手
	// StampBareSession(写手→读手全链同钉)。
	liveName := BareSessionContainerName("liveguard", 2)
	runBareSessionContainer(t, bin, liveName, StampBareSession(t, t.TempDir()))

	// 腿 3:无标签(机制前遗留)→ 只报告不回收。
	unmarkedName := BareSessionContainerName("unmarked", 3)
	runBareSessionContainer(t, bin, unmarkedName, "")

	// 腿 4:有标签但标记根为空目录 → unknown 只报告(证据缺失不销毁;
	// TempDir 兄弟根互不串证:上溯链上无任何标记)。
	staleName := BareSessionContainerName("stalemark", 4)
	staleRoot := t.TempDir()
	runBareSessionContainer(t, bin, staleName, VerticalSessionLabelKey+"="+staleRoot)

	// 一次清点,四种裁决各自独立成立。
	ReapOrphanStacks(t, bin)

	if bareContainerPresent(t, bin, orphanName) {
		t.Fatalf("dead-owner bare orphan %s survived the sweep (leak-detection mechanism red, naslo-zb3i)", orphanName)
	}
	if !bareContainerPresent(t, bin, liveName) {
		t.Fatalf("live-owner bare container %s was reaped — sweep must never touch a provably live session", liveName)
	}
	if !bareContainerPresent(t, bin, unmarkedName) {
		t.Fatalf("unlabeled bare container %s was reaped — evidence-less destruction is forbidden (report-only contract)", unmarkedName)
	}
	if !bareContainerPresent(t, bin, staleName) {
		t.Fatalf("stale-label bare container %s was reaped — marker-missing is unknown, report-only", staleName)
	}
	t.Logf("bare sweep verdicts observed: orphan(%s) reaped, live(%s) untouched, unmarked(%s) untouched, stale(%s) untouched",
		orphanName, liveName, unmarkedName, staleName)
}

// TestReapOrphanBareSessionFamiliesRealDocker 同泄漏类三家族裸容器面的
// 机制钉测(naslo-6djz,红面):restic s3 竖切、s3gateway 竖切与
// instance conflicts netns 腿的裸 docker run 容器与 jf 面同病(被杀会
// 话遗留,t.Cleanup 不运行),清点读面必须覆盖三面真实词形并按同一裁决
// 回收。容器名词形逐字镜像各面写手(镜像+钉测;写手侧钉测随本票落在
// 各面测试文件,经 BareSweepCovers 钉写手↔读面等价)。腿:
//   - 三家族各一条死属主腿(真实子进程构造,真实词形 docker run)
//     → 必须回收;
//   - netns 腿带 --rm 与 while-true 循环(该面真实词形:循环容器不死,
//     被杀会话遗留的是活着的循环容器;--rm 只管死后自净,回收面同样是
//     rm -f)→ rm -f 同判回收;
//   - 一条活属主腿(s3gw 家族词形,真写手 StampBareSession)→ 不得触碰。
//
// 合成容器是 busybox(never minio/versitygw/alpine 镜像):机制面按名字+
// 标签+标记裁决,与镜像无关;三面真实词形由各面竖切与写手钉测覆盖。
func TestReapOrphanBareSessionFamiliesRealDocker(t *testing.T) {
	bin := needDockerBin(t)
	needCachedBusybox(t, bin)

	deadPID, deadStart := deadChildIdentity(t)
	boot := currentBootID(t)

	// 腿 1:restic s3 竖切词形 naslo-restic-s3-vt-<nano>-<8hex>
	// (restic/s3_vertical_test.go startS3Server 逐字镜像)。
	resticRoot := t.TempDir()
	writeMarker(t, resticRoot, verticalSessionMarker{PID: deadPID, StartTicks: deadStart, BootID: boot})
	resticName := fmt.Sprintf("naslo-restic-s3-vt-%d-%s", time.Now().UnixNano(), "6d2accf1")
	runBareSessionContainer(t, bin, resticName, VerticalSessionLabelKey+"="+resticRoot)

	// 腿 2:s3gateway 竖切词形 s3gw-vertical-<port>
	// (s3gateway/vertical_docker_test.go startVerticalGatewayWithDelay
	// 逐字镜像;port 段保留取证语义)。
	s3gwRoot := t.TempDir()
	writeMarker(t, s3gwRoot, verticalSessionMarker{PID: deadPID, StartTicks: deadStart, BootID: boot})
	s3gwName := "s3gw-vertical-" + strconv.Itoa(probeFreePort(t))
	runBareSessionContainer(t, bin, s3gwName, VerticalSessionLabelKey+"="+s3gwRoot)

	// 腿 3:instance conflicts netns 腿词形 naslo-lim3-netns-<nano>,
	// --rm + while-true 循环(instance/conflicts_test.go 逐字镜像)。
	lim3Root := t.TempDir()
	writeMarker(t, lim3Root, verticalSessionMarker{PID: deadPID, StartTicks: deadStart, BootID: boot})
	lim3Name := fmt.Sprintf("naslo-lim3-netns-%d", time.Now().UnixNano())
	runBareSessionContainerCmd(t, bin, lim3Name, VerticalSessionLabelKey+"="+lim3Root,
		[]string{"--rm"}, "sh", "-c", "while true; do sleep 5; done")

	// 腿 4:活属主(s3gw 家族词形,真写手 StampBareSession)→ 不得触碰。
	liveName := "s3gw-vertical-" + strconv.Itoa(probeFreePort(t))
	runBareSessionContainer(t, bin, liveName, StampBareSession(t, t.TempDir()))

	// 一次清点,裁决各自独立成立。
	ReapOrphanStacks(t, bin)

	if bareContainerPresent(t, bin, resticName) {
		t.Fatalf("dead-owner restic orphan %s survived the sweep (leak face not covered by the inventory, naslo-6djz)", resticName)
	}
	if bareContainerPresent(t, bin, s3gwName) {
		t.Fatalf("dead-owner s3gateway orphan %s survived the sweep (leak face not covered by the inventory, naslo-6djz)", s3gwName)
	}
	if bareContainerPresent(t, bin, lim3Name) {
		t.Fatalf("dead-owner netns orphan %s survived the sweep (leak face not covered; the leak IS the living while-true --rm container and must be rm -f'd, naslo-6djz)", lim3Name)
	}
	if !bareContainerPresent(t, bin, liveName) {
		t.Fatalf("live-owner bare container %s was reaped — sweep must never touch a provably live session", liveName)
	}
	t.Logf("family sweep verdicts observed: restic(%s) reaped, s3gw(%s) reaped, lim3(%s, --rm) reaped, live(%s) untouched",
		resticName, s3gwName, lim3Name, liveName)
}

// probeFreePort 领一个当下空闲的端口(s3gw 家族词形的 port 段原料;
// 领完即还)。
func probeFreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe free port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// TestBareSessionContainerNamePinned 钉死裸容器命名空间合同:生成器产出
// 恒落清点面正则内(同一包同源,本钉防两处词形各自漂移)。纯单元,无
// docker 前提。
func TestBareSessionContainerNamePinned(t *testing.T) {
	for _, role := range []string{"vert", "matrix", "pin2", "mfe2probe", "device", "integsess", "reapred"} {
		name := BareSessionContainerName(role, 7)
		if !orphanBareContainerRe.MatchString(name) {
			t.Fatalf("generated bare session name %q (role %s) outside sweep namespace %s", name, role, orphanBareContainerRe.String())
		}
	}
	// 6djz 三家族的规范词形(逐字镜像各自写手;写手侧 BareSweepCovers
	// 钉测另钉读面全链)。
	for _, canon := range []string{
		"naslo-restic-s3-vt-1730000000000000001-01234567", // restic s3 竖切
		"s3gw-vertical-34567",                             // s3gateway 竖切
		"naslo-lim3-netns-1730000000000000002",            // netns 腿
	} {
		if !orphanBareContainerRe.MatchString(canon) {
			t.Fatalf("canonical family name %q outside sweep namespace %s", canon, orphanBareContainerRe.String())
		}
	}
	for _, off := range []string{
		"naslo-jf-vert-7-x",              // nano 段非数字
		"naslo-jf--7-123",                // 空 role
		"naslo-jf-vert-with-dash-7-123",  // role 段越词形
		"mynaslo-jf-vert-7-123",          // 前缀挂靠
		"naslo-jf-vert-7-123-extra",      // 尾部挂靠
		"naslo-restic-s3-vt-7-x",         // 6djz restic:nano 段非数字
		"naslo-restic-s3-vt-7-abc",       // 6djz restic:hex 尾段词形越界
		"naslo-restic-s3-vtx-7-01234567", // 6djz restic:家族 literal 挂靠
		"s3gw-vertical-abc",              // 6djz s3gw:port 段非数字
		"s3gw-vertical-7-extra",          // 6djz s3gw:尾部挂靠
		"naslo-lim3-netns-7-x",           // 6djz lim3:nano 段非数字
		"naslo-lim3-netns-7-extra",       // 6djz lim3:尾部挂靠
	} {
		if orphanBareContainerRe.MatchString(off) {
			t.Fatalf("sweep namespace wrongly admits %q (wide match forbidden)", off)
		}
	}
}
