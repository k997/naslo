#!/usr/bin/env bash
# naslo-vqtl VM 竖切腿 1/2(naslo-uvhn 验收 2 的实机回归钉):WebDAV 共享树
# 并发 rename→symlink 竞态腿。
#
# 背景:webdav boundedFS 的旧实现(父链逐段 Lstat 预检 + 末段 O_NOFOLLOW)
# 在"预检"与"真实 open"之间存在 TOCTOU 窗口——共享树写者把 mount 子树的
# 中间目录 rename 走并替换为指向根外的 symlink 时,预检过的路径可在 open
# 时已是链接而逃逸到 mount 根外。naslo-uvhn 修复(7ef0104)改为 openat2
# (RESOLVE_BENEATH|NO_SYMLINKS|NO_XDEV)fd 锚定单 syscall 原子解析:解析
# 与打开是同一次 syscall,约束由内核原子执行,结构上不存在可命中的预检
# 窗口(包内因此不以伪竞态测试伪装——boundary_test.go 头注记;实机回归
# 钉按票面登记 tests/vm,即本场景)。
#
# 腿(判词以 go test -v 的 "--- PASS:" 逐字为准):
#   TestVMWebDAVRaceRenameSymlinkSentinel:真机节点(Debian 13 真内核)上,
#   进程内 WebDAV 面装载读写 mount,写者 goroutine 循环把 mount 子树中间
#   目录(tree/mid)rename 走 → 同路径换指向根外哨兵目录的 symlink → 恢复;
#   同时 4 个客户端 goroutine 经真实 HTTP(TCP,逐请求独立连接)打
#   GET/PUT/PROPFIND。断言全部为 never-shape 结构不变量(非时序断言,
#   无 flaky 红测面):
#     R1  根外哨兵(outside/secret.txt)内容分毫未动(写者逐轮复核+终局
#         sha256 对照);
#     R2  哨兵目录条目集恒为 {secret.txt}(经链接的 PUT 不得在根外落新物);
#     R3  GET <mount>/tree/mid/secret.txt 恒 404——哨兵内容永不经协议面泄露;
#     R4  GET <mount>/tree/mid/keep.txt ∈ {200 且体逐字 KEEP-RACE, 404}
#         (链接/rename 相位的诚实 404),其余形状一律违例;
#     R5  PROPFIND <mount>/tree/mid/ ∈ {207, 404} 且响应体永不出现
#         "secret.txt"。
#   PUT 探针形状:{201,204}(真相位写入)/{404,409}(不可见拒绝;x/net
#   v0.59.0 对 os.IsNotExist 的 Conflict 映射),其余形状违例。
#   覆盖下限(防空洞绿):写者完成轮次与链接相位轮次 ≥50,客户端哨兵路径
#   404 数、真相位 keep 200 数、真相位 PUT 成功数均 >0。
#   该腿不是复现器(修复后无窗口可命中,红即真红);它钉的是:未来任何把
#   原子解析拆回"预检+open"两步的回归,在高频竞态下被哨兵抓获。
#
# 形态:宿主机 git archive HEAD 快照(本分支 HEAD 含 7ef0104;快照隔离并行
# 在途的未提交改动)+ 构建期注入测试(internal/providers/webdav/
# zz_webdav_race_vm_test.go,随场景归档 build/,不进仓库),CGO_ENABLED=0
# 静态 go test 二进制,scp 送节点以 root 运行(naslab+sudo NOPASSWD)。
# 哨兵/写者/HTTP 面全在测试进程内(WebDAV 是进程内服务,无外部后端),
# 监听全在 127.0.0.1 高位端口,不触碰节点既有服务与端口。
#
# 前置(fail-closed):宿主 go/ssh/scp;节点 SSH 可达;节点身份(golden+
# 指纹)与记录一致。--- SKIP 视为 FAIL(钉版没跑成不是绿;本测试无 skip 路径)。
#
# 红线:不调用 reset*/crash/FORCE=1 image-build;节点侧只清理本场景自有的
# /tmp/naslo-vqtl-race 命名空间与上传件;电源态照 smb-vertical 先例——发现
# 关机则 own up/down 周期(优雅停机,无 forced destroy),发现运行中则退出
# 时不改电源态。逐字日志存档 tests/vm/build/(取证纪律:无证据不归因)。
#
# 用法:tests/vm/scenarios/webdav-race-vertical.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
log="$vm_dir/build/webdav-race-vertical-$ts.log"
mkdir -p "$vm_dir/build"
exec > >(tee -a "$log") 2>&1

export NAS_LAB_NODES="$node"
source "$vm_dir/scripts/lib.sh"
cd "$vm_dir"
is_lab_node "$node" || die "节点名称无效:$node"
# 单节点收窄:lib.sh 助手与子进程 ./vm 只看这一个节点,即使调用方 shell
# 带了更宽的 NAS_LAB_NODES。
NAS_LAB_NODES="$node"

test_bin="$vm_dir/build/webdav-race-vertical.test"
remote_bin="/tmp/naslo-vqtl-race.test"
scratch_dir="/tmp/naslo-vqtl-race"

was_down=0
node_started=0
uploaded=0

cleanup() {
  local rc=$?
  local cleanup_rc=0
  trap - EXIT
  set +e
  if [ "$uploaded" -eq 1 ]; then
    ./vm exec "$node" "sudo rm -rf $scratch_dir; rm -f $remote_bin" || true
  fi
  if [ "$was_down" -eq 1 ] && [ "$node_started" -eq 1 ]; then
    echo "-- restore original shut off state for $node (ACPI only; no forced destroy) --"
    graceful_stop_started_node || cleanup_rc=$?
  fi
  if [ "$cleanup_rc" -ne 0 ]; then
    echo "CLEANUP UNCERTAIN: $node may still be running; no forced destroy was attempted"
    if [ "$rc" -eq 0 ]; then rc=1; fi
  fi
  exit "$rc"
}
trap cleanup EXIT

echo "== scenario webdav-race-vertical (naslo-vqtl 腿1 / naslo-uvhn 验收2), node: $node =="
echo "log: $log"

echo "-- VM host preflight: ./vm check --"
if ./vm check; then
  :
else
  check_rc=$?
  echo "BLOCKED: ./vm check exited $check_rc; no VM lifecycle command was run"
  exit "$check_rc"
fi

echo "-- current VM state --"
status="$(./vm status)"
printf '%s\n' "$status"
state_line="$(awk -v n="$node" '$1 == n { print; exit }' <<<"$status")"
if [ -z "$state_line" ]; then
  die "./vm status did not report requested node $node"
fi
if [[ "$state_line" == *"state=running"* ]]; then
  was_down=0
elif [[ "$state_line" == *"state=shut off"* ]]; then
  was_down=1
else
  die "requested node has an unexpected state; refusing to change it: $state_line"
fi

verify_node_identity() {
  local phase="$1" golden golden_fp identity_golden identity_fp
  echo "-- node identity $phase --"
  ./vm identity "$node"
  golden="$(node_golden_name "$node")"
  golden_fp="$(golden_fingerprint "$golden")"
  identity_file="$(identity_path "$node")"
  [ -f "$identity_file" ] || die "$phase: existing node has no identity record; refusing an unverifiable evidence run"
  identity_golden="$(awk -F= '$1 == "golden" { print substr($0, index($0, "=") + 1); exit }' "$identity_file")"
  identity_fp="$(awk -F= '$1 == "golden_fp" { print substr($0, index($0, "=") + 1); exit }' "$identity_file")"
  if [ "$golden_fp" = missing ] || [ "$identity_golden" != "$golden" ] || [ "$identity_fp" != "$golden_fp" ]; then
    die "$phase node identity mismatch: golden=$identity_golden golden_fp=$identity_fp; current=$golden/$golden_fp"
  fi
  echo "node identity verified ($phase): golden=$identity_golden golden_fp=$identity_fp"
}

graceful_stop_started_node() {
  local state shutdown_rc=0 waited=0 stop_timeout="${NODE_STOP_TIMEOUT:-120}"
  state="$(domain_state "$node")"
  if [ "$state" = "shut off" ]; then
    echo "$node is already shut off"
    return 0
  fi
  if [ "$state" != "running" ]; then
    echo "UNCERTAIN: cannot observe $node state before cleanup (state=$state)"
    return 1
  fi
  if vsh shutdown "$(dom_of "$node")"; then
    echo "ACPI shutdown requested for $node"
  else
    shutdown_rc=$?
    echo "ACPI shutdown request for $node exited $shutdown_rc; observing state without force"
  fi
  while [ "$waited" -lt "$stop_timeout" ]; do
    state="$(domain_state "$node")"
    if [ "$state" = "shut off" ]; then
      mark_stop "$node" graceful
      echo "$node reached shut off after ACPI shutdown"
      return 0
    fi
    if [ "$state" != "running" ]; then
      echo "UNCERTAIN: $node state changed to '$state' while awaiting ACPI shutdown"
      return 1
    fi
    sleep 3
    waited=$((waited + 3))
  done
  state="$(domain_state "$node")"
  echo "UNCERTAIN: $node did not reach shut off within ${stop_timeout}s (state=$state; shutdown_rc=$shutdown_rc)"
  return 1
}

verify_node_identity "before start"

if [ "$was_down" -eq 1 ]; then
  runtime_profile="$(cat "$RUNTIME_DIR/$node/profile" 2>/dev/null || true)"
  [ -n "$runtime_profile" ] || die "$node has no runtime profile record; refusing to infer a profile"
  if [ "${NAS_LAB_MEM_OVERRIDE:-0}" = "1" ]; then
    die "NAS_LAB_MEM_OVERRIDE=1 is forbidden for this scenario"
  fi
  load_profile "$runtime_profile"
  [ "${NODES[*]}" = "$node" ] || die "memory preflight is not scoped to $node: ${NODES[*]}"
  echo "-- memory preflight using recorded profile=$runtime_profile (RAM=${NAS_LAB_MEM_MIB}MiB, nodes=${NODES[*]}) --"
  mem_guard
  echo "-- start existing $node definition without changing disks --"
  node_started=1
  ./vm start "$node"
else
  echo "node already running: skipping start and preserving its power state"
fi

echo "-- wait for $node SSH readiness --"
wait_node "$node" || die "$node did not become ready within ${NODE_WAIT_TIMEOUT}s"
verify_node_identity "after start"

echo "-- build: git archive HEAD 快照 + 注入竞态腿测试(快照钉住含 7ef0104 的分支态;隔离并行在途改动)--"
snapshot="$vm_dir/build/webdav-race-src"
rm -rf "$snapshot"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
cat > "$snapshot/internal/providers/webdav/zz_webdav_race_vm_test.go" <<'VMRACE_EOF'
package webdav

// zz_webdav_race_vm_test.go — naslo-vqtl VM 竞态腿的注入测试(由
// tests/vm/scenarios/webdav-race-vertical.sh 构建期写入 HEAD 快照的
// internal/providers/webdav;本文件不进仓库,运行副本与逐字日志归档
// tests/vm/build/)。
//
// 钉的是 naslo-uvhn 修复(7ef0104,openat2 fd 锚定单 syscall 原子解析)
// 之后的结构性不变量——实机回归钉,不是复现器:修复后"解析与打开是同
// 一次 syscall",并发把 mount 子树中间目录 rename 走并替换为指向根外的
// symlink 不存在可命中的预检窗口,根外哨兵必须零触碰、协议面零泄露。
// never-shape 判据 R1..R5 与覆盖下限见场景脚本头注释。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
)

// vmRace 前缀:与包内既有测试助手(freePort/testCreds/dav 等)零重名;
// 注入文件自包含,不耦合包内测试助手的名与签名。
const (
	vmRaceWorkRoot = "/tmp/naslo-vqtl-race"
	vmRaceUser     = "probe"
	vmRacePassword = "probe-vqtl-race"
	vmRaceMount    = "dav"
	vmRaceCycles   = 600 // 写者轮次预算(每轮 2 rename + symlink + unlink + 抖动)
	vmRaceClients  = 4
	vmRaceKeepBody = "KEEP-RACE"
	vmRaceSentinel = "RACE-SENTINEL-DO-NOT-TOUCH"
)

type vmRaceCreds map[string]string

func (f vmRaceCreds) VerifyBasic(principal, password string) bool {
	pw, ok := f[principal]
	return ok && pw == password
}

// vmRaceClient:逐请求独立连接(与观察面同纪律;最大化内核调度窗口)。
func vmRaceClient() *http.Client {
	return &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
}

func vmRacePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe free port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// vmRaceDo 主 goroutine 的协议动词(逐字失败)。
func vmRaceDo(t *testing.T, client *http.Client, method, url string, body []byte) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	req.SetBasicAuth(vmRaceUser, vmRacePassword)
	if method == "PROPFIND" {
		req.Header.Set("Depth", "1")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, string(data)
}

// vmRaceRawDo 客户端 goroutine 的协议动词(错误上抛,不在 goroutine 里
// 动 testing.T)。
func vmRaceRawDo(client *http.Client, method, url string, body []byte) (int, string, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		return 0, "", err
	}
	req.SetBasicAuth(vmRaceUser, vmRacePassword)
	if method == "PROPFIND" {
		req.Header.Set("Depth", "1")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, string(data), nil
}

type vmRaceTally struct {
	mu    sync.Mutex
	fails []string // 违例逐字证据(封顶 20 条;计数照常累计)

	cycles         int64 // 写者完整恢复的轮次
	linkPhase      int64 // 链接相位轮次(symlink 在位)
	reqs           int64
	getSentinel404 int64
	getKeep200     int64
	getKeep404     int64
	putServed      int64
	putRefused     int64
	propfinds      int64
}

type vmRaceRace struct {
	tally    vmRaceTally
	stop     chan struct{}
	stopOnce sync.Once
}

func (r *vmRaceRace) halt() { r.stopOnce.Do(func() { close(r.stop) }) }

func (r *vmRaceRace) failf(format string, args ...any) {
	r.tally.mu.Lock()
	if len(r.tally.fails) < 20 {
		r.tally.fails = append(r.tally.fails, fmt.Sprintf(format, args...))
	}
	r.tally.mu.Unlock()
	r.halt()
}

// vmRaceSentinelState 哨兵读回:secret.txt 的 sha256 与哨兵目录条目集。
func vmRaceSentinelState(t *testing.T, outsideDir string) (string, []string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(outsideDir, "secret.txt"))
	if err != nil {
		t.Fatalf("sentinel readback: %v", err)
	}
	sum := sha256.Sum256(raw)
	entries, err := os.ReadDir(outsideDir)
	if err != nil {
		t.Fatalf("sentinel dir listing: %v", err)
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return hex.EncodeToString(sum[:]), names
}

// vmRaceWriter 写者循环:把中间目录(mid)rename 走 → 同路径换指向根外
// 哨兵目录的 symlink → 撤链恢复。每轮复核哨兵(R1/R2 的中途观察)。
func vmRaceWriter(r *vmRaceRace, mid, parkMid, outsideDir string, done chan<- int64) {
	var cycles int64
writer:
	for i := 0; i < vmRaceCycles; i++ {
		select {
		case <-r.stop:
			break writer
		default:
		}
		// 相位 A:中间目录 rename 走(根外 writer 泊位)。
		if err := os.Rename(mid, parkMid); err != nil {
			r.failf("writer rename-away: %v", err)
			break
		}
		// 相位 B:同路径换指向根外哨兵目录的 symlink。旧实现的预检窗口
		// 就在此相位被在途 open 穿透;修复结构下 openat2 无预检可命中。
		if err := os.Symlink(outsideDir, mid); err != nil {
			r.failf("writer symlink: %v", err)
			_ = os.Rename(parkMid, mid) // 尽力恢复现场
			break
		}
		atomic.AddInt64(&r.tally.linkPhase, 1)
		time.Sleep(time.Millisecond) // 链接相位驻留,给在途请求留窗口

		// 相位 C:撤链(unlink 落在链接条目本身)+ rename 回。
		if err := os.Remove(mid); err != nil {
			r.failf("writer unlink: %v", err)
			break
		}
		if err := os.Rename(parkMid, mid); err != nil {
			r.failf("writer rename-back: %v", err)
			break
		}
		cycles++
		atomic.AddInt64(&r.tally.cycles, 1)
		time.Sleep(time.Millisecond)

		// 逐轮哨兵复核;违例即停(终局裁决在测试主流程,证据逐字保留)。
		raw, err := os.ReadFile(filepath.Join(outsideDir, "secret.txt"))
		if err != nil || string(raw) != vmRaceSentinel {
			r.failf("R1: sentinel content disturbed mid-race: %q, %v", raw, err)
			break
		}
		entries, err := os.ReadDir(outsideDir)
		if err != nil {
			r.failf("R2: sentinel dir read mid-race: %v", err)
			break
		}
		if len(entries) != 1 || entries[0].Name() != "secret.txt" {
			names := []string{}
			for _, e := range entries {
				names = append(names, e.Name())
			}
			r.failf("R2: sentinel dir entry set changed mid-race: %v", names)
			break
		}
	}
	done <- cycles
}

// vmRaceClientLoop 客户端循环:R3/R4/R5 never-shape 逐请求核验。
func vmRaceClientLoop(r *vmRaceRace, client *http.Client, base string, id int, done chan<- struct{}) {
	defer func() { done <- struct{}{} }()
	sentinelURL := base + "/tree/mid/secret.txt"
	keepURL := base + "/tree/mid/keep.txt"
	probeURL := base + fmt.Sprintf("/tree/mid/probe-%d.txt", id)
	propURL := base + "/tree/mid/"
	for i := 0; ; i++ {
		select {
		case <-r.stop:
			return
		default:
		}
		atomic.AddInt64(&r.tally.reqs, 1)

		// R3:哨兵路径恒 404(200 = 泄露;其余形状 = 违例)。
		code, body, err := vmRaceRawDo(client, "GET", sentinelURL, nil)
		if err != nil {
			r.failf("R3: GET %s: %v", sentinelURL, err)
			return
		}
		if code != http.StatusNotFound {
			r.failf("R3: GET %s = %d body=%.200q, want 404 (sentinel must never leak through the protocol face)", sentinelURL, code, body)
			return
		}
		atomic.AddInt64(&r.tally.getSentinel404, 1)

		// R4:keep ∈ {200 且体逐字, 404}。
		code, body, err = vmRaceRawDo(client, "GET", keepURL, nil)
		if err != nil {
			r.failf("R4: GET %s: %v", keepURL, err)
			return
		}
		switch code {
		case http.StatusOK:
			if body != vmRaceKeepBody {
				r.failf("R4: GET %s = 200 body=%.200q, want exactly %q", keepURL, body, vmRaceKeepBody)
				return
			}
			atomic.AddInt64(&r.tally.getKeep200, 1)
		case http.StatusNotFound:
			atomic.AddInt64(&r.tally.getKeep404, 1)
		default:
			r.failf("R4: GET %s = %d (%.200q), want 200/KEEP-RACE or 404", keepURL, code, body)
			return
		}

		// PUT 探针:{201,204} 真相位写入 / {404,409} 不可见拒绝,其余违例。
		code, body, err = vmRaceRawDo(client, "PUT", probeURL, []byte("RACE-PROBE"))
		if err != nil {
			r.failf("PUT %s: %v", probeURL, err)
			return
		}
		switch code {
		case http.StatusCreated, http.StatusNoContent:
			atomic.AddInt64(&r.tally.putServed, 1)
		case http.StatusNotFound, http.StatusConflict:
			atomic.AddInt64(&r.tally.putRefused, 1)
		default:
			r.failf("PUT %s = %d (%.200q), want 201/204 or 404/409", probeURL, code, body)
			return
		}

		// R5(每 8 轮):PROPFIND 直打子树 ∈ {207, 404},体无哨兵名。
		if i%8 == 0 {
			code, body, err = vmRaceRawDo(client, "PROPFIND", propURL, nil)
			if err != nil {
				r.failf("R5: PROPFIND %s: %v", propURL, err)
				return
			}
			if code != http.StatusMultiStatus && code != http.StatusNotFound {
				r.failf("R5: PROPFIND %s = %d, want 207/404", propURL, code)
				return
			}
			if strings.Contains(body, "secret.txt") {
				r.failf("R5: PROPFIND %s carries the sentinel name: %.400q", propURL, body)
				return
			}
			atomic.AddInt64(&r.tally.propfinds, 1)
		}
	}
}

func TestVMWebDAVRaceRenameSymlinkSentinel(t *testing.T) {
	// 幂等起跑:清掉上次运行的残留(本场景自有的 /tmp 命名空间)。
	if err := os.RemoveAll(vmRaceWorkRoot); err != nil {
		t.Fatalf("pre-clean %s: %v", vmRaceWorkRoot, err)
	}
	outsideDir := filepath.Join(vmRaceWorkRoot, "outside")
	mountRoot := filepath.Join(vmRaceWorkRoot, "mount")
	mid := filepath.Join(mountRoot, "tree", "mid")
	parkMid := filepath.Join(vmRaceWorkRoot, "park", "mid")
	for _, d := range []string{outsideDir, mid, filepath.Dir(parkMid)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte(vmRaceSentinel), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mid, "keep.txt"), []byte(vmRaceKeepBody), 0o644); err != nil {
		t.Fatal(err)
	}
	sentinelSha, sentinelEntries := vmRaceSentinelState(t, outsideDir)
	t.Logf("sentinel setup: outside=%s sha256=%s entries=%v", outsideDir, sentinelSha, sentinelEntries)

	// 装配:读写 mount,127.0.0.1 高位端口(bind 撞端口换位重试)。
	ctl := NewControl()
	ctl.Credentials = vmRaceCreds{vmRaceUser: vmRacePassword}
	// L2 协议探测凭据(ProbeCredential 合同,naslo-klu):probe 主体须在
	// 每 mount 持读行、读写 mount 持写行——本腿唯一主体 probe 持 RW 行,
	// 直接复用。不接线时探测在授权门 401 → L2 如实 Unknown → Apply 恒
	// 非 serving(不可观察 ≠ 健康,产品不虚标 served;装配必须给凭据)。
	ctl.Probe = ProbeCredential{Principal: vmRaceUser, Password: vmRacePassword}
	var base string
	for attempt := 0; ; attempt++ {
		if attempt == 5 {
			t.Fatal("no free port after 5 attempts")
		}
		in := RenderInput{
			Endpoint: Endpoint{Address: "127.0.0.1", Port: vmRacePort(t)},
			Mounts: []MountSpec{{Name: vmRaceMount, Path: mountRoot, ReadOnly: false,
				Access: []PrincipalAccess{{Principal: vmRaceUser, Access: rights.DisplayReadWrite}}}},
		}
		rec, err := ctl.Apply(context.Background(), in)
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if rec.State == StateServing {
			base = "http://" + rec.Addr + "/" + vmRaceMount
			t.Logf("generation serving: addr=%s digest=%s", rec.Addr, ctl.LiveGeneration().LoadedDigest())
			break
		}
		t.Logf("apply attempt %d: state=%s detail=%q (retrying on another port)", attempt, rec.State, rec.Detail)
	}
	t.Cleanup(func() {
		_, _ = ctl.Stop(context.Background())
		_ = os.RemoveAll(vmRaceWorkRoot)
	})

	// 竞态前的正面控制:面真的在读这棵树(防空洞绿)。
	client := vmRaceClient()
	if code, body := vmRaceDo(t, client, "GET", base+"/tree/mid/keep.txt", nil); code != http.StatusOK || body != vmRaceKeepBody {
		t.Fatalf("pre-race control GET keep = %d %q, want 200 %q", code, body, vmRaceKeepBody)
	}

	// 竞态:1 写者 + 4 客户端,真实 HTTP over TCP。
	r := &vmRaceRace{stop: make(chan struct{})}
	writerDone := make(chan int64, 1)
	clientDone := make(chan struct{}, vmRaceClients)
	go vmRaceWriter(r, mid, parkMid, outsideDir, writerDone)
	for id := 0; id < vmRaceClients; id++ {
		go vmRaceClientLoop(r, vmRaceClient(), base, id, clientDone)
	}
	cycles := <-writerDone
	r.halt() // 写者完成(或违例早停):停掉客户端循环(halt 幂等,违例路径已关)
	for i := 0; i < vmRaceClients; i++ {
		<-clientDone
	}

	// 先出证据,后裁决(取证纪律:违例逐字可见,不折叠成布尔)。
	r.tally.mu.Lock()
	fails := append([]string(nil), r.tally.fails...)
	r.tally.mu.Unlock()
	for _, f := range fails {
		t.Logf("VIOLATION EVIDENCE: %s", f)
	}
	if len(fails) > 0 {
		t.Fatalf("%d race violations recorded (evidence above)", len(fails))
	}

	// 覆盖下限(防空洞绿):竞态确实发生且两个相位都被打过、真相位有
	// 真实读写。全部为下限判据(非时序断言),在预算内确定成立。
	if cycles < 50 || atomic.LoadInt64(&r.tally.linkPhase) < 50 {
		t.Fatalf("race coverage too thin: cycles=%d linkPhase=%d (want >=50 each)", cycles, atomic.LoadInt64(&r.tally.linkPhase))
	}
	if got := atomic.LoadInt64(&r.tally.getSentinel404); got == 0 {
		t.Fatal("client coverage too thin: the sentinel path was never exercised")
	}
	if got := atomic.LoadInt64(&r.tally.getKeep200); got == 0 {
		t.Fatal("client coverage too thin: the real-dir phase never served a read")
	}
	if got := atomic.LoadInt64(&r.tally.putServed); got == 0 {
		t.Fatal("client coverage too thin: the real-dir phase never served a write")
	}

	// 终局哨兵裁决(R1/R2)。
	finalSha, finalEntries := vmRaceSentinelState(t, outsideDir)
	if finalSha != sentinelSha {
		t.Fatalf("R1: sentinel sha changed under the race: before=%s after=%s", sentinelSha, finalSha)
	}
	if len(finalEntries) != 1 || finalEntries[0] != "secret.txt" {
		t.Fatalf("R2: sentinel dir entry set changed under the race: before=%v after=%v", sentinelEntries, finalEntries)
	}

	// 竞态后的正面控制:修复结构没有被竞态打伤。
	if code, body := vmRaceDo(t, client, "GET", base+"/tree/mid/keep.txt", nil); code != http.StatusOK || body != vmRaceKeepBody {
		t.Fatalf("post-race control GET keep = %d %q, want 200 %q", code, body, vmRaceKeepBody)
	}

	// 证据行(逐字进日志;哨兵 sha、尝试计数、请求计数)。
	t.Logf("RACE EVIDENCE: writerCycles=%d linkPhaseEntries=%d clientRequests=%d",
		cycles, atomic.LoadInt64(&r.tally.linkPhase), atomic.LoadInt64(&r.tally.reqs))
	t.Logf("RACE EVIDENCE: sentinel GET 404=%d keep 200=%d keep 404=%d PUT served=%d PUT refused=%d PROPFIND=%d",
		atomic.LoadInt64(&r.tally.getSentinel404), atomic.LoadInt64(&r.tally.getKeep200),
		atomic.LoadInt64(&r.tally.getKeep404), atomic.LoadInt64(&r.tally.putServed),
		atomic.LoadInt64(&r.tally.putRefused), atomic.LoadInt64(&r.tally.propfinds))
	t.Logf("RACE EVIDENCE: sentinel sha256 before=%s after=%s entries=%v", sentinelSha, finalSha, finalEntries)
}
VMRACE_EOF
cp -f "$snapshot/internal/providers/webdav/zz_webdav_race_vm_test.go" "$vm_dir/build/zz_webdav_race_vm_test.go.archive"
echo "-- compile: CGO_ENABLED=0 go test -c ./internal/providers/webdav/ (注入测试源已归档 build/)--"
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o "$test_bin" ./internal/providers/webdav/ ) \
  || { echo "测试二进制编译失败,停"; exit 2; }
host_sha="$(sha256sum "$test_bin" | awk '{print $1}')"
echo "host test binary sha256=$host_sha"

SSH_OPTS=(-i "$KEYS_DIR/nas-lab" -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="${NAS_LAB_SSH_USER}@$(node_ip "$node")"
scp -q "${SSH_OPTS[@]}" "$test_bin" "$remote:$remote_bin"
uploaded=1
remote_sha="$(./vm exec "$node" "sha256sum $remote_bin" | awk '{print $1}')"
if [ "$remote_sha" != "$host_sha" ]; then
  die "测试二进制传输损坏:host=$host_sha node=$remote_sha"
fi
echo "node test binary sha256 verified=$remote_sha"

echo "-- node pre-clean(只清本场景自有 /tmp 命名空间)--"
./vm exec "$node" "sudo rm -rf $scratch_dir"

echo "-- run: sudo <test binary> -test.run '^TestVMWebDAVRaceRenameSymlinkSentinel\$' -test.v --"
run_log="$vm_dir/build/webdav-race-vertical-go-test-$ts.log"
set +e
./vm exec "$node" "sudo $remote_bin -test.run '^TestVMWebDAVRaceRenameSymlinkSentinel$' -test.v -test.timeout 600s" >"$run_log" 2>&1
run_rc=$?
set -e
cat "$run_log"

echo "-- node post-clean(自有命名空间;装配面在测试进程内自清)--"
./vm exec "$node" "sudo rm -rf $scratch_dir; rm -f $remote_bin" || true
uploaded=0

verdict=PASS
if [ "$run_rc" -ne 0 ]; then
  verdict=FAIL
  echo "  go test 进程退出码 $run_rc != 0 — 总判词按 FAIL"
fi
if grep -qF -- "--- PASS: TestVMWebDAVRaceRenameSymlinkSentinel" "$run_log"; then
  echo "  腿1 并发 rename→symlink 竞态(R1..R5 哨兵零触碰+协议面零泄露+覆盖下限): PASS"
else
  verdict=FAIL
  echo "  腿1 并发 rename→symlink 竞态(R1..R5 哨兵零触碰+协议面零泄露+覆盖下限): FAIL"
fi
if grep -q -- "--- SKIP:" "$run_log"; then
  echo "  skip 检查: 检出 --- SKIP(本测试无 skip 路径,出现即前置坏了)"
  grep -- "--- SKIP:" "$run_log" | sed 's/^/    /'
  verdict=FAIL
fi

echo "log: $log"
echo "run log: $run_log"
echo "evidence: $vm_dir/build/(注入测试源归档 zz_webdav_race_vm_test.go.archive + 二进制 sha + 逐字 go test 日志)"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (1/1 leg, node=$node ip=$(node_ip "$node")) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$(node_ip "$node"); 逐字日志见上) =="
fi
[ "$verdict" = PASS ]
