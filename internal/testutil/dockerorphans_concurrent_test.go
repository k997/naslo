package testutil

// dockerorphans_concurrent_test.go — 并发 reap 竞态的钉子(naslo-43vak)。
//
// 缺陷(全仓负载门实证):两个测试并发收同一死属主孤儿容器时,daemon
// 对第二条 docker rm -f 回
//
//	Error response from daemon: removal of container <id> is already in progress
//
// 旧 reap 把它当成回收失败,直接返回;调用方随后的在场检查仍能看到容器
// (另一会话的移除尚未落地),于是断言打出「dead-owner orphan ... survived
// the sweep (leak face not covered by the inventory)」——把并发友军正在
// 处理的正常竞态误判成泄漏面未覆盖。
//
// 修复语义(本文件先红后绿):「removal ... already in progress」是
// 可证明的并发事实,不是泄漏证据——reap 有界等待并重观察容器是否消失;
// 仍在则重试一次 rm;再次 in-progress 则等待后如实报「并发生收,已让出」,
// 不把泄漏断言判红。等待窗有界且仅在该词形下进入(不是扩大 timeout)。
//
// 钉测用可注入的 daemon 替身(临时目录里的假 docker 可执行文件)复现
// 词形,不依赖宿主 docker;真实 docker 腿在 dockerorphans_test.go 保持
// skippable。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeDockerReap 造一个假 docker 可执行文件,仅覆盖清点读面与 rm 面:
//   - compose 项目清点(ps --filter label=com.docker.compose.project)→ 空;
//   - restic s3 竖切家族(name= 预滤)→ present 标记在则报一行(标签列
//     按真实 docker {{.Label}} 语义只出标签值,不是 key=value);
//   - rm -f:前 rmInProgress 次回「removal ... already in progress」,
//     之后成功并清掉 present 标记。
//
// 返回 (bin, stateDir)。
func fakeDockerReap(t *testing.T, name, label string, rmInProgress int) (string, string) {
	t.Helper()
	stateDir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
state=%q
name=%q
label=%q
printf '%%s\n' "$*" >> "$state/calls"
case "$1" in
ps)
  case "$*" in
    *"label=com.docker.compose.project"*) exit 0 ;;
  esac
  case "$*" in
    *"name=naslo-restic-s3-vt-"*)
      if [ -f "$state/present" ]; then
        case "$*" in
          *".Label"*) printf 'f00dfeed\t%%s\t%%s\n' "$name" "$label" ;;
          *) printf '%%s\n' "$name" ;;
        esac
      fi
      ;;
  esac
  exit 0 ;;
rm)
  n=0
  if [ -f "$state/rm-count" ]; then n=$(cat "$state/rm-count"); fi
  n=$((n+1))
  printf '%%s' "$n" > "$state/rm-count"
  if [ "$n" -le %d ]; then
    printf 'Error response from daemon: removal of container f00dfeed is already in progress\n' >&2
    exit 1
  fi
  rm -f "$state/present"
  printf 'f00dfeed\n'
  exit 0 ;;
esac
exit 0
`, stateDir, name, label, rmInProgress)
	bin := filepath.Join(t.TempDir(), "fake-docker")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}
	return bin, stateDir
}

// fakeBarePresent 复读假 daemon 的容器在场面(与生产在场面同词形:
// ps -a --filter name=,客户端按名精确收紧)。
func fakeBarePresent(t *testing.T, bin, name string) bool {
	t.Helper()
	out, err := dockerRun(bin, 30*time.Second, "ps", "-a",
		"--filter", "name="+name, "--format", "{{.Names}}")
	if err != nil {
		t.Fatalf("fake docker ps: %v (%s)", err, out)
	}
	for _, n := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(n) == name {
			return true
		}
	}
	return false
}

// TestReapBareContainerConcurrentRemovalRetried 是票面主腿(修前红:
// first rm 回 already in progress 后 reap 直接失败返回,容器仍在场,断言
// 逐字复现票面 FAIL 行):并发词形触发有界重试,重试成功后容器消失。
func TestReapBareContainerConcurrentRemovalRetried(t *testing.T) {
	deadPID, deadStart := deadChildIdentity(t)
	boot := currentBootID(t)
	root := t.TempDir()
	writeMarker(t, root, verticalSessionMarker{PID: deadPID, StartTicks: deadStart, BootID: boot})

	name := fmt.Sprintf("naslo-restic-s3-vt-%d-%s", time.Now().UnixNano(), "c0ffee01")
	bin, stateDir := fakeDockerReap(t, name, root, 1)
	if err := os.WriteFile(filepath.Join(stateDir, "present"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	ReapOrphanStacks(t, bin)

	if fakeBarePresent(t, bin, name) {
		t.Fatalf("dead-owner restic orphan %s survived the sweep (leak face not covered by the inventory, naslo-6djz)", name)
	}
	// 写后必观察:重试确实发生(rm 调用两次),且没有误碰其他家族。
	calls, err := os.ReadFile(filepath.Join(stateDir, "calls"))
	if err != nil {
		t.Fatalf("read fake docker calls: %v", err)
	}
	if n := strings.Count(string(calls), "rm -f f00dfeed"); n != 2 {
		t.Fatalf("rm calls = %d, want 2 (in-progress answer + one bounded retry); calls:\n%s", n, calls)
	}
}

// TestRemovalInProgressWordShape 钉住词形的精确匹配:只有 daemon 的
// 「removal of container … already in progress」进入并发裁决;其余错误
// (无此容器/损坏/其他拒绝)仍是如实失败。
func TestRemovalInProgressWordShape(t *testing.T) {
	positive := []string{
		"Error response from daemon: removal of container f00d is already in progress",
		"error response from daemon: REMOVAL OF CONTAINER abc IS ALREADY IN PROGRESS",
	}
	for _, msg := range positive {
		if !isRemovalInProgress(msg) {
			t.Fatalf("word shape %q not recognized as concurrent removal", msg)
		}
	}
	negative := []string{
		"Error response from daemon: No such container: f00d",
		"Error response from daemon: removal of container f00d failed",
		"Error response from daemon: container f00d is already in progress",
		"",
	}
	for _, msg := range negative {
		if isRemovalInProgress(msg) {
			t.Fatalf("message %q misclassified as concurrent removal", msg)
		}
	}
}

// fakeDockerAlwaysInProgress 造一个「并发收永不完成」的 daemon 替身:
// 每条 rm 都回 in-progress,在场标记永不清除。
func fakeDockerAlwaysInProgress(t *testing.T) (string, string) {
	t.Helper()
	stateDir := t.TempDir()
	script := `#!/bin/sh
state=` + stateDir + `
printf '%s\n' "$*" >> "$state/calls"
if [ "$1" = rm ]; then
  printf 'Error response from daemon: removal of container f00dfeed is already in progress\n' >&2
  exit 1
fi
exit 0
`
	bin := filepath.Join(t.TempDir(), "fake-docker")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}
	return bin, stateDir
}

// TestRemoveContainersBoundedCedesAfterRetry:并发收在短窗与重试后仍未
// 完成 → cede(如实让出),绝不虚报 removed、绝不判泄漏;重试恰一次
// (共两次 rm,不用无限重试或扩大 timeout 掩盖)。
func TestRemoveContainersBoundedCedesAfterRetry(t *testing.T) {
	bin, stateDir := fakeDockerAlwaysInProgress(t)
	outcome, detail := removeContainersBounded(t, bin, []string{"f00dfeed"}, func() bool { return true })
	if outcome != removalCeded {
		t.Fatalf("outcome = %v (%s), want ceded (a concurrent sweep holding the removal is not a leak)", outcome, detail)
	}
	calls, err := os.ReadFile(filepath.Join(stateDir, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(calls), "rm -f f00dfeed"); n != 2 {
		t.Fatalf("rm calls = %d, want exactly 2 (initial + one bounded retry); calls:\n%s", n, calls)
	}
}

// TestRemoveContainersBoundedNoSuchContainerWhenGone:rm 回「No such
// container」且观察证实容器缺席 = 并发 sweep 已完成 → removed(不把
// 竞态的另一半当失败)。
func TestRemoveContainersBoundedNoSuchContainerWhenGone(t *testing.T) {
	stateDir := t.TempDir()
	script := `#!/bin/sh
printf '%s\n' "$*" >> ` + stateDir + `/calls
if [ "$1" = rm ]; then
  printf 'Error response from daemon: No such container: f00dfeed\n' >&2
  exit 1
fi
exit 0
`
	bin := filepath.Join(t.TempDir(), "fake-docker")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}
	outcome, detail := removeContainersBounded(t, bin, []string{"f00dfeed"}, func() bool { return false })
	if outcome != removalRemoved {
		t.Fatalf("outcome = %v (%s), want removed (the container is provably gone)", outcome, detail)
	}
}

// TestRemoveContainersBoundedPropagatesOtherErrors:非并发词形且容器仍在
// 场 = 真实失败,如实上报(不吞成 removed/ceded)。
func TestRemoveContainersBoundedPropagatesOtherErrors(t *testing.T) {
	stateDir := t.TempDir()
	script := `#!/bin/sh
printf '%s\n' "$*" >> ` + stateDir + `/calls
if [ "$1" = rm ]; then
  printf 'Error response from daemon: cannot remove container: device or resource busy\n' >&2
  exit 1
fi
exit 0
`
	bin := filepath.Join(t.TempDir(), "fake-docker")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}
	outcome, detail := removeContainersBounded(t, bin, []string{"f00dfeed"}, func() bool { return true })
	if outcome != removalFailed {
		t.Fatalf("outcome = %v (%s), want failed (a real refusal must stay a failure)", outcome, detail)
	}
	if !strings.Contains(detail, "device or resource busy") {
		t.Fatalf("failure detail %q must carry the engine's verbatim refusal", detail)
	}
}
