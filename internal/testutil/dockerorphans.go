package testutil

// dockerorphans.go — 竖切容器/网络泄漏治理(naslo-d64h):真实 docker 竖
// 切(compose up 腿)的测试进程被杀(SIGKILL/超时)时 t.Cleanup 不运行,
// compose 栈遗留宿主;累积耗尽 docker 地址池,后续竖切
// "all predefined address pools have been fully subnetted" 连环红
// (naslo-d64h 票面实证:24 个 nas-* 网络 + 103 个容器,Immich/Jellyfin
// 全栈 Up 数小时)。
//
// 机制三件套(与既有防线的关系):
//   - 命名约定:compose 项目名本就落在 nas-<16hex> 纯寻址命名空间
//     (internal/providers/container/naming.go,sweep 侧逐字镜像该词法并
//     由 dockerorphans_test.go 钉死等价)——宿主上用户自己的 compose 项目
//     (cloudflared/devspace/…)天然不在清点面,宽 match 禁止;
//   - 测试内 t.Cleanup:各竖切既有 Stop/purge 兜底不动(正常与
//     t.Fatal 路径已覆盖);
//   - 本文件补被 kill 场景:会话标记 + 启动时孤儿清点清扫。
//
// 会话标记合同:每条真实 docker 竖切在其临时根写
// .naslo-vertical-session.json(pid + /proc/<pid>/stat starttime +
// boot_id,MarkVerticalSession 是唯一合法写手);正常收尾随 t.TempDir
// 消失。标记是"属主还活着吗"的可证明证据:pid 消失、starttime 漂移
// (pid 复用)、boot_id 轮转(宿主重启)三者任一即属主已死。
//
// 孤儿裁决(按可证明的恢复条件,拒绝 age/猜测类启发):
//   orphan  标记在且属主已死            → 回收(rm -f 容器 → 网络 → 卷)
//   live    标记在且属主存活            → 不碰(不能排除并行会话持有)
//   unknown 无标记/标记损坏/证据不可读  → 只报告(机制前遗留、产品栈、
//                                         用户栈;无证据不销毁,手工收口)
//
// 标签面(docker 29.2.1 + compose 5.0.2 实测,naslo-d64h):working_dir
// 只落容器(com.docker.compose.project.working_dir),网络/卷只带
// com.docker.compose.project——项目裁决只能从容器的 working_dir 证据出
// 发,网络/卷跟随其项目;零容器项目无证据,一律 unknown 只报告。
// 清扫对 docker 读面失败诚实降级为"只报告,不回收"(不 fail-open)。
//
// 裸容器面(naslo-zb3i):jellyfin 竖切不走 compose,用裸 docker run 起
// 宿主 naslo-jf-<role>-<seq>-<nano> 命名容器(default bridge + bind
// mount,不建网络/卷——泄漏是容器本身,内存面而非地址池面;票面实证:
// 宿主遗留 5 个 Exited jf 容器,8 小时~8 天)。裸容器没有
// working_dir 标签,属主指针由写手在 docker run 时显式挂标签
// VerticalSessionLabelKey=标记根,标记文件与裁决链与 compose 面完全
// 同款(同一 .naslo-vertical-session.json 合同,同一 judgeOwner;不造
// 第二套属主证据)。写手合同单点:BareSessionContainerName +
// StampBareSession(testutil 持有,写手与清点读手同源,无镜像漂移)。
// 无标签(机制前遗留)→ unknown 只报告,手工收口。
//
// 并发收竞态(naslo-43vak):并行测试包各自扫宿主时,两个 sweep 可能
// 选中同一死属主容器;daemon 对第二条 rm 回
// "removal of container <id> is already in progress"。这是并发友军正在
// 处理的正常事实,不是泄漏证据:回收路径对该词形进入有界等待(仅该词形,
// 不扩大任何 timeout),观察容器是否消失;仍在则重试一次 rm,再次
// in-progress 则如实记「并发生收,已让出」,绝不把泄漏断言判红。
//
// 裸容器家族扩展(naslo-6djz):restic s3 竖切(naslo-restic-s3-vt-*)、
// s3gateway 竖切(s3gw-vertical-*)与 instance conflicts netns 腿
// (naslo-lim3-netns-*;--rm 但泄漏的正是活着的 while-true 循环容器,
// --rm 只管死后自净,回收面同样是 rm -f)与 jf 面同泄漏类,纳入同一
// 标记+清点合同。三面写手词形保留各自既有形态,写手侧经 BareSweepCovers
// 钉测钉死与清点读面等价(镜像+钉测替代同包单点,与 orphanProjectRe 对
// naming.go 的先例同款);词形纳入时宿主无三面存量残留(2026-10-19
// docker ps -a 实证),无机制前遗留面。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// verticalSessionMarkerFile 是会话标记在竖切临时根的固定文件名(合同面,
// 钉测直接按名写入/读回)。
const verticalSessionMarkerFile = ".naslo-vertical-session.json"

// VerticalSessionLabelKey 是裸 docker run 竖切容器携带属主指针的标签键
// (naslo-zb3i)。值 = 标记所在根目录(写手经 StampBareSession 生成,清
// 点读手按同款 findSessionMarker→judgeOwner 链裁决)。
const VerticalSessionLabelKey = "naslo.vertical-session"

// BareSessionContainerName 生成裸 docker run 竖切容器的规范名:
// naslo-jf-<role>-<seq>-<unixnano>。这是 jf 裸容器命名空间合同的单点写
// 手——清点面 orphanBareContainerRe 与之同包同源,漂移类不存在;role
// 段保留 docker ps 取证语义(vert/matrix/pin2/…,仅限 [0-9a-z]+),seq
// 段保进程内并行腿名确定性唯一,nano 段保跨进程唯一。导出给各 jf 裸容
// 器写手(integrations/jellyfin 竖切、cmd/nasd integsess 竖切),jf 写
// 手不得自拼名字绕开本合同。6djz 三家族(restic s3/s3gateway/netns)词
// 形保留各自写手,写手侧经 BareSweepCovers 钉测与清点读面钉死。
func BareSessionContainerName(role string, seq int64) string {
	return fmt.Sprintf("naslo-jf-%s-%d-%d", role, seq, time.Now().UnixNano())
}

// StampBareSession 在 root 写属主标记并返回裸容器的完整标签词形
// (<key>=<root>)。root 即标记所在根(写手传 t.TempDir():被杀会话留下
// 根与标记,清点凭标签可证明回收;正常收尾随 TempDir 消失,容器同轮被
// t.Cleanup 拆除)。标记写手仍是 MarkVerticalSession,属主证据合同单一。
func StampBareSession(t *testing.T, root string) string {
	t.Helper()
	MarkVerticalSession(t, root)
	return VerticalSessionLabelKey + "=" + root
}

// verticalSessionMarker 是标记的线上形态。StartTicks 取 /proc/<pid>/stat
// 的第 22 字段(十进制滴答;comm 后第 19 字段,偏移经实机核对)——字符串
// 承载,比较走逐字相等,不做数值换算。
type verticalSessionMarker struct {
	PID        int    `json:"pid"`
	StartTicks string `json:"start_ticks"`
	BootID     string `json:"boot_id"`
	Created    string `json:"created,omitempty"`
}

// MarkVerticalSession 把当前测试进程的属主证据写入 root(竖切临时根,
// 即所有 compose working_dir 的公共祖先)。任何一步不可证(无 /proc、
// 读不到自身 starttime)即 t.Fatalf:没有属主证据的竖切栈是下一轮无法
// 回收的面,fail-fast 而非 fail-open。随 t.TempDir 收尾自然消失。
func MarkVerticalSession(t *testing.T, root string) {
	t.Helper()
	start, err := readProcStartTicks(os.Getpid())
	if err != nil {
		t.Fatalf("stamp vertical session: own /proc starttime unreadable (%v) — orphan sweep would be blind", err)
	}
	boot := currentBootID(t)
	m := verticalSessionMarker{
		PID:        os.Getpid(),
		StartTicks: start,
		BootID:     boot,
		Created:    time.Now().UTC().Format(time.RFC3339),
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("stamp vertical session: %v", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("stamp vertical session: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, verticalSessionMarkerFile), b, 0o600); err != nil {
		t.Fatalf("stamp vertical session: %v", err)
	}
}

// orphanVerdict 是一个项目的属主裁决。
type orphanVerdict string

const (
	verdictOrphan  orphanVerdict = "orphan"
	verdictLive    orphanVerdict = "live"
	verdictUnknown orphanVerdict = "unknown"
)

// ReapOrphanStacks 清点宿主上两处竖切孤儿面并按上述裁决回收:compose
// 项目面(nas-<16hex>)与裸容器面(orphanBareContainerRe 的四个家族词
// 形,含其会话标签指向的属主证据;naslo-zb3i/naslo-6djz)。逐项目/逐
// 容器逐字存证于 t.Logf。任何 docker 读面失败降级为报告并整体收手(清
// 扫是机会主义恢复,不阻塞竖切;读不出证据时绝不凭空销毁)。由各真实
// docker 竖切的公共门(needRealDocker/needDaemon 及 6djz 三面各自的
// docker 门)在起栈前调用。
func ReapOrphanStacks(t *testing.T, bin string) {
	t.Helper()
	reapOrphanComposeStacks(t, bin)
	reapOrphanBareContainers(t, bin)
}

// reapOrphanComposeStacks 清点 compose 项目面(naslo-d64h 原语义,逐字
// 未动:项目裁决从容器的 working_dir 证据出发,网络/卷跟随其项目)。
func reapOrphanComposeStacks(t *testing.T, bin string) {
	out, err := dockerRun(bin, 60*time.Second, "ps", "-a",
		"--filter", "label=com.docker.compose.project",
		"--format", `{{.ID}}\t{{.Label "com.docker.compose.project"}}\t{{.Label "com.docker.compose.project.working_dir"}}`)
	if err != nil {
		t.Logf("docker-orphans: sweep unavailable (report-only): %v (%s)", err, out)
		return
	}

	type stack struct {
		containers []string
		workingDir string
	}
	stacks := map[string]*stack{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		id, project, wd := parts[0], parts[1], parts[2]
		if !orphanProjectRe.MatchString(project) {
			continue // 命名空间外(用户栈/产品非 nas-* 栈)不在清点面
		}
		s := stacks[project]
		if s == nil {
			s = &stack{}
			stacks[project] = s
		}
		s.containers = append(s.containers, id)
		if s.workingDir == "" {
			s.workingDir = wd
		}
	}
	if len(stacks) == 0 {
		t.Logf("docker-orphans: no nas-* compose stacks on host")
		return
	}

	boot := currentBootID(t)
	projects := make([]string, 0, len(stacks))
	for p := range stacks {
		projects = append(projects, p)
	}
	sort.Strings(projects)

	for _, p := range projects {
		s := stacks[p]
		verdict, reason := judgeOwner(s.workingDir, boot)
		switch verdict {
		case verdictOrphan:
			t.Logf("docker-orphans: project %s owner=DEAD (%s) — reaping", p, reason)
			reapProject(t, bin, p, s.containers)
		case verdictLive:
			t.Logf("docker-orphans: project %s owner=live (%s) — left untouched (parallel session may hold it)", p, reason)
		default:
			t.Logf("docker-orphans: project %s owner=UNKNOWN (%s) — report-only, manual removal required (no proof, no destruction)", p, reason)
		}
	}
}

// judgeOwner 按 working_dir 证据链裁决属主生死。证据每一步都可回查:
// 标记文件 → JSON → boot_id → /proc/<pid> 存在性 → starttime 逐字比对;
// 任一步证据缺失即 unknown(只报告),绝不滑向销毁。
func judgeOwner(workingDir, currentBoot string) (orphanVerdict, string) {
	if workingDir == "" {
		return verdictUnknown, "no working_dir label on containers"
	}
	markerPath, err := findSessionMarker(workingDir)
	if err != nil {
		return verdictUnknown, err.Error()
	}
	b, err := os.ReadFile(markerPath)
	if err != nil {
		return verdictUnknown, fmt.Sprintf("marker %s unreadable: %v", markerPath, err)
	}
	var m verticalSessionMarker
	if err := json.Unmarshal(b, &m); err != nil || m.PID <= 0 || m.StartTicks == "" || m.BootID == "" {
		return verdictUnknown, fmt.Sprintf("marker %s malformed: %v", markerPath, err)
	}
	if m.BootID != currentBoot {
		return verdictOrphan, fmt.Sprintf("boot_id rotated (marker from boot %s, host now %s)", m.BootID, currentBoot)
	}
	start, err := readProcStartTicks(m.PID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return verdictOrphan, fmt.Sprintf("owner pid %d gone", m.PID)
		}
		return verdictUnknown, fmt.Sprintf("owner pid %d liveness unreadable: %v", m.PID, err)
	}
	if start != m.StartTicks {
		return verdictOrphan, fmt.Sprintf("pid %d reused (starttime %s != stamped %s)", m.PID, start, m.StartTicks)
	}
	return verdictLive, fmt.Sprintf("owner pid %d alive with matching starttime", m.PID)
}

// findSessionMarker 从 compose working_dir 逐级上溯找会话标记(竖切临时
// 根是 working_dir 的公共祖先;界 10 层封顶,越界按无标记处理)。
func findSessionMarker(workingDir string) (string, error) {
	dir := workingDir
	for i := 0; i < 10; i++ {
		candidate := filepath.Join(dir, verticalSessionMarkerFile)
		if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("no session marker above working_dir %s (pre-mechanism leak or non-test stack)", workingDir)
}

// reapProject 回收一个孤儿项目:容器(rm -f)→ 网络 → 卷,顺序固定
// (网络被容器占用、卷被容器占用,先拆容器才拆得动);每步逐字存证,
// 失败如实报告不中断(残余留给下一轮清点,不虚报回收成功)。
func reapProject(t *testing.T, bin, project string, containers []string) {
	if len(containers) > 0 {
		present := func() bool {
			out, err := dockerRun(bin, 30*time.Second, "ps", "-a", "-q",
				"--filter", "label=com.docker.compose.project="+project)
			if err != nil {
				return true // 读面失败:不能证明缺席,按在场(不虚报回收)
			}
			return strings.TrimSpace(out) != ""
		}
		switch outcome, detail := removeContainersBounded(t, bin, containers, present); outcome {
		case removalRemoved:
			t.Logf("docker-orphans: project %s reaped %d container(s): %s", project, len(containers), detail)
		case removalCeded:
			t.Logf("docker-orphans: project %s container removal is being reaped concurrently — ceded (%s); not a leak: a concurrent sweep holds the removal", project, detail)
		default:
			t.Logf("docker-orphans: project %s container reap FAILED: %s", project, detail)
		}
	}
	if out, err := dockerRun(bin, 60*time.Second, "network", "ls",
		"--filter", "label=com.docker.compose.project="+project, "--format", "{{.Name}}"); err != nil {
		t.Logf("docker-orphans: project %s network list FAILED: %v (%s)", project, err, out)
	} else if names := fields(out); len(names) > 0 {
		args := append([]string{"network", "rm"}, names...)
		if out, err := dockerRun(bin, 120*time.Second, args...); err != nil {
			t.Logf("docker-orphans: project %s network reap FAILED: %v (%s)", project, err, out)
		} else {
			t.Logf("docker-orphans: project %s reaped network(s): %s", project, out)
		}
	}
	if out, err := dockerRun(bin, 60*time.Second, "volume", "ls",
		"--filter", "label=com.docker.compose.project="+project, "--format", "{{.Name}}"); err != nil {
		t.Logf("docker-orphans: project %s volume list FAILED: %v (%s)", project, err, out)
	} else if names := fields(out); len(names) > 0 {
		args := append([]string{"volume", "rm"}, names...)
		if out, err := dockerRun(bin, 120*time.Second, args...); err != nil {
			t.Logf("docker-orphans: project %s volume reap FAILED: %v (%s)", project, err, out)
		} else {
			t.Logf("docker-orphans: project %s reaped volume(s): %s", project, out)
		}
	}
}

// dockerRun 是 sweep 的 docker 子进程面:有界超时,输出 TrimSpace 后返回。
func dockerRun(bin string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func fields(out string) []string {
	var res []string
	for _, f := range strings.Fields(out) {
		if f != "" {
			res = append(res, f)
		}
	}
	return res
}

// removalOutcome 是一次容器回收的裁决:removed = 容器已不在场(本趟
// 或并发 sweep 完成的都算);ceded = 并发 sweep 仍持有移除且容器在
// 有界观察窗后仍在(如实让出,不虚报成功也不判泄漏);failed = 其他
// 引擎拒绝。
type removalOutcome int

const (
	removalRemoved removalOutcome = iota
	removalCeded
	removalFailed
)

// 并发收词形下的有界等待(仅该词形进入,不扩大会话/命令预算):
// settle 是重试前的短观察窗(给并发 sweep 的移除一个调度抖动的机会),
// budget 是重试后的完整观察窗(仍在则如实让出)。两者都不掩盖真实抵抗
// ——抵抗会在窗口结束后归入 cede/failed 证据,绝不虚报回收。
const (
	removalSettleWindow  = 500 * time.Millisecond
	removalObserveBudget = 5 * time.Second
	removalObservePoll   = 50 * time.Millisecond
)

// isRemovalInProgress 识别 daemon 的并发收词形(errors.Join 的文本也
// 走同一判定):两者同时出现才是并发事实,单独一半不算。
func isRemovalInProgress(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "removal of container") &&
		strings.Contains(lower, "already in progress")
}

// removeContainersBounded 是容器回收的唯一执行面(compose 项目与裸容器
// 共用):一次 rm -f;in-progress 词形 → 有界重观察 → 仍在则重试一次 →
// 再次 in-progress 则 cede。present 是调用方的在场观察(精确容器名/
// 项目标签,不做宽 match)。
//
// 其他错误先按在场裁决:容器已不在场说明并发 sweep 已经完成(rm 的
// "No such container" 是竞态的另一半),按 removed 收口;在场才如实
// failed。返回值 detail 是逐字证据(命令输出或让出原因)。
func removeContainersBounded(t *testing.T, bin string, ids []string, present func() bool) (removalOutcome, string) {
	t.Helper()
	attempt := func() (string, bool) {
		args := append([]string{"rm", "-f"}, ids...)
		out, err := dockerRun(bin, 120*time.Second, args...)
		if err == nil {
			return out, true
		}
		return fmt.Sprintf("%v (%s)", err, out), false
	}
	goneWithin := func(window time.Duration) bool {
		deadline := time.Now().Add(window)
		for {
			if !present() {
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(removalObservePoll)
		}
	}

	detail, ok := attempt()
	if ok {
		return removalRemoved, detail
	}
	if !isRemovalInProgress(detail) {
		// 并发 sweep 可能已经先完成:缺席是已收口的证据,不是失败。
		if !present() {
			return removalRemoved, "container already gone (concurrent sweep completed: " + detail + ")"
		}
		return removalFailed, detail
	}
	t.Logf("docker-orphans: removal already in progress for %s — a concurrent sweep holds it; short settle window (%s) before one bounded retry", strings.Join(ids, " "), removalSettleWindow)
	if goneWithin(removalSettleWindow) {
		return removalRemoved, "removed by a concurrent sweep (short settle observation)"
	}
	// 另一会话可能已死而 daemon 的移除卡住:有界重试一次 rm -f(幂等)。
	detail2, ok := attempt()
	if ok {
		return removalRemoved, detail2
	}
	if !isRemovalInProgress(detail2) {
		if !present() {
			return removalRemoved, "container gone after retry (" + detail2 + ")"
		}
		return removalFailed, detail2
	}
	if goneWithin(removalObserveBudget) {
		return removalRemoved, "removed by a concurrent sweep after retry"
	}
	return removalCeded, "still in progress after bounded re-observation and one retry: " + detail2
}

// bareContainerNamePresent 精确判定一个裸容器名是否仍在场(ps 的 name
// 过滤是子串匹配,客户端按名逐字收紧)。
func bareContainerNamePresent(t *testing.T, bin, name string) bool {
	t.Helper()
	out, err := dockerRun(bin, 30*time.Second, "ps", "-a",
		"--filter", "name="+name, "--format", "{{.Names}}")
	if err != nil {
		return true // 读面失败:不能证明缺席,按在场(不虚报回收)
	}
	for _, n := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(n) == name {
			return true
		}
	}
	return false
}

// readProcStartTicks 读 /proc/<pid>/stat 的 starttime(第 22 字段)。
// comm 可含空格与括号,按最后一个 ')' 之后切分;偏移经实机核对
// (rest[0]=state … rest[19]=starttime)。/proc 条目不存在返回包
// os.ErrNotExist 的错误(判死证据),其余读面错误原样上抛(不可证)。
func readProcStartTicks(pid int) (string, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", err
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 || i+2 >= len(s) {
		return "", fmt.Errorf("malformed /proc/%d/stat", pid)
	}
	fs := strings.Fields(s[i+2:])
	if len(fs) < 20 {
		return "", fmt.Errorf("short /proc/%d/stat", pid)
	}
	return fs[19], nil
}

// currentBootID 读当前启动世代(标记跨重启判死的锚)。
func currentBootID(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		t.Fatalf("read boot_id: %v", err)
	}
	return strings.TrimSpace(string(b))
}

// orphanProjectRe 与 internal/providers/container/naming.go 的
// ProjectNamePattern 逐字镜像;等价性由 TestDockerOrphansNamespacePinned
// 钉死(公共设施不得依赖业务领域,archtest rule e——镜像+钉测替代 import)。
var orphanProjectRe = regexp.MustCompile(`^nas-[0-9a-f]{16}$`)

// orphanBareContainerRe 是裸 docker run 竖切容器的清点命名空间:逐家族
// literal 交替。jf 家族与 BareSessionContainerName 同包同源(写手唯一,
// 漂移类不存在),由 TestBareSessionContainerNamePinned 钉死;6djz 三家
// 族词形与各自写手逐字镜像,由写手侧 BareSweepCovers 钉测钉死(镜像+
// 钉测,与 orphanProjectRe 对 naming.go 的先例同款)。宽 match 禁止:
// 宿主上存在用户自己的容器(非本机制写手起的名字不进清点面)。
var orphanBareContainerRe = regexp.MustCompile(
	`^(?:naslo-jf-[0-9a-z]+-[0-9]+-[0-9]+` + // jf 家族(naslo-zb3i)
		`|naslo-restic-s3-vt-[0-9]+-[0-9a-f]{8}` + // restic s3 竖切(naslo-6djz)
		`|s3gw-vertical-[0-9]+` + // s3gateway 竖切(naslo-6djz)
		`|naslo-lim3-netns-[0-9]+` + // instance conflicts netns 腿(naslo-6djz)
		`)$`)

// bareSweepPrefilters 是清点读面的 ps 预滤子串(docker ps --filter name=
// 为子串匹配,读面词形按 docker 29.2.1 实机钉死):每家族一条,与
// orphanBareContainerRe 的家族 literal 同文件同源;清点面由正则客户端侧
// 收紧,预滤只降噪。
var bareSweepPrefilters = []string{
	"naslo-jf-",           // jf 家族(naslo-zb3i)
	"naslo-restic-s3-vt-", // restic s3 竖切(naslo-6djz)
	"s3gw-vertical-",      // s3gateway 竖切(naslo-6djz)
	"naslo-lim3-netns-",   // instance conflicts netns 腿(naslo-6djz)
}

// BareSweepCovers 报告一个裸容器名是否落进清点读面(ps 预滤子串命中 +
// orphanBareContainerRe 收紧)。导出给各家族写手做钉测:写手词形改动而
// 清点未同步(或反向)时,写手侧钉测先红——写手与读手不同包但经本钉同
// 源(naslo-6djz)。
func BareSweepCovers(name string) bool {
	for _, p := range bareSweepPrefilters {
		if strings.HasPrefix(name, p) {
			return orphanBareContainerRe.MatchString(name)
		}
	}
	return false
}

// reapOrphanBareContainers 清点裸容器面(naslo-zb3i,家族面扩至
// naslo-6djz 三家族):宿主上 orphanBareContainerRe 命名空间的裸
// docker run 竖切容器,凭 VerticalSessionLabelKey 标签指向的标记根按与
// compose 面同款的 judgeOwner 证据链裁决(同一 pid/starttime/boot_id
// 合同,不造第二套属主证据)。裁决:
//   - 标签在且属主已死 → 回收(裸容器不建网络/卷,default bridge +
//     bind mount,回收面只有容器本身 rm -f——内存面而非地址池面;
//     --rm 容器被 rm -f 时引擎随删,零残留);
//   - 标签在且属主存活 → 不碰(并行会话持有);
//   - 无标签/标记缺失/证据不可读 → 只报告(机制前遗留手工收口;
//     宿主实证:机制落地前有 5 个 Exited jf 容器 8 小时~8 天)。
//
// 读面词形按 docker 29.2.1 实机钉死:name 过滤为子串匹配(逐家族预滤
// bareSweepPrefilters,清点面由 orphanBareContainerRe 客户端侧收紧),
// 无标签容器 {{.Label}} 出空串。
func reapOrphanBareContainers(t *testing.T, bin string) {
	type bare struct {
		id    string
		label string
	}
	bares := map[string]bare{}
	for _, pre := range bareSweepPrefilters {
		out, err := dockerRun(bin, 60*time.Second, "ps", "-a",
			"--filter", "name="+pre,
			"--format", `{{.ID}}\t{{.Names}}\t{{.Label "`+VerticalSessionLabelKey+`"}}`)
		if err != nil {
			t.Logf("docker-orphans: bare-container sweep unavailable (report-only): %v (%s)", err, out)
			return
		}
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			parts := strings.SplitN(line, "\t", 3)
			if len(parts) != 3 {
				continue
			}
			id, name, label := parts[0], parts[1], parts[2]
			if !orphanBareContainerRe.MatchString(name) {
				continue // 命名空间外(用户容器/宽 match 禁止)不在清点面
			}
			bares[name] = bare{id: id, label: label}
		}
	}
	if len(bares) == 0 {
		t.Logf("docker-orphans: no bare vertical containers in the sweep namespaces on host")
		return
	}

	boot := currentBootID(t)
	names := make([]string, 0, len(bares))
	for n := range bares {
		names = append(names, n)
	}
	sort.Strings(names)

	for _, n := range names {
		b := bares[n]
		if b.label == "" {
			t.Logf("docker-orphans: bare container %s owner=UNKNOWN (no session label — pre-mechanism leak) — report-only, manual removal required", n)
			continue
		}
		verdict, reason := judgeOwner(b.label, boot)
		switch verdict {
		case verdictOrphan:
			t.Logf("docker-orphans: bare container %s owner=DEAD (%s) — reaping", n, reason)
			present := func() bool { return bareContainerNamePresent(t, bin, n) }
			switch outcome, detail := removeContainersBounded(t, bin, []string{b.id}, present); outcome {
			case removalRemoved:
				t.Logf("docker-orphans: bare container %s reaped: %s", n, detail)
			case removalCeded:
				t.Logf("docker-orphans: bare container %s removal is being reaped concurrently — ceded (%s); not a leak: a concurrent sweep holds the removal", n, detail)
			default:
				t.Logf("docker-orphans: bare container %s reap FAILED: %s", n, detail)
			}
		case verdictLive:
			t.Logf("docker-orphans: bare container %s owner=live (%s) — left untouched (parallel session may hold it)", n, reason)
		default:
			t.Logf("docker-orphans: bare container %s owner=UNKNOWN (%s) — report-only, manual removal required (no proof, no destruction)", n, reason)
		}
	}
}
