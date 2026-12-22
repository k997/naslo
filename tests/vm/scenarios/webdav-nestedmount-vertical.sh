#!/usr/bin/env bash
# naslo-vqtl VM 竖切腿 2/2(naslo-uvhn 验收 3 的实机腿):注册后 mount 子树
# 内新挂 tmpfs,WebDAV 面全动词拒绝 + 挂载内零触碰,与 files 域
# MOUNT_BOUNDARY 同判定轴。单测层已钉 unshare -rm 用户命名空间内的同形
# 腿(boundary_test.go TestBoundedFSNestedMountBoundary);本腿在宿主真内核
# 上挂真实 tmpfs——st_dev/EXDEV 是内核解析时的事实,无法用 Lstat 缝模拟
# 出"内核视角",实机腿钉宿主内核行为差异。
#
# 腿(判词以 go test -v 的 "--- PASS:" 逐字为准):
#   TestVMWebDAVNestedMountBoundary:真机节点(root)上装配读写 mount
#   (构造期锚 fd 钉扎 + openat2 能力探测)→ 正面控制(面在读这棵树)
#   → 注册后在子树内 mount 真实 tmpfs(票面的分裂形状:任何"构造期
#   设备号快照"式的预检都看不见它)→ 协议面逐动词断言:
#     N1  直打挂载点与其下:GET/HEAD/PROPFIND/DELETE 恒 404(不可见,
#         不泄露边界形状);PUT/MKCOL/COPY 恒 409(x/net v0.59.0 对不可见
#         创建目标的 Conflict 映射);MOVE 两侧恒 403(moveFiles 的
#         Forbidden 映射)——拒绝形状逐动词逐字记录;
#     N2  零触碰:被拒动词不得在 tmpfs 内落任何新物;挂载内哨兵
#         (MOUNT-SECRET)全程原样;直击挂载点的 DELETE 原样;含挂载点的
#         整子树 DELETE 是零触碰拒绝(keep.txt 原样、挂载内物原样,不做
#         半删除);根外哨兵(outside/secret.txt)sha 分毫未动;
#     N3  边界外动词照常(挂载前后正面控制:GET/PUT/MKCOL/DELETE 全通过)。
#   线面注记:webdav 面把 MOUNT_BOUNDARY 同判定轴折进上述状态码(EXDEV →
#   不可见折叠,boundary.go 的 invisible());exact 状态码按 go.mod 钉住的
#   x/net v0.59.0 逐字钉——红在此处=线面形状漂移,须重裁决而非放宽。
#   父目录 PROPFIND 对不可见子项的行为是 x/net walkFS 的涌现形状(fs 层
#   Stat 不可见由包内单测钉死;线面父列表形状不在本腿钉扎范围),本腿
#   逐字记录但不作断言。
#
# 形态:宿主机 git archive HEAD 快照(本分支 HEAD 含 7ef0104;快照隔离并行
# 在途的未提交改动)+ 构建期注入测试(internal/providers/webdav/
# zz_webdav_nestedmount_vm_test.go,随场景归档 build/,不进仓库),
# CGO_ENABLED=0 静态 go test 二进制,scp 送节点以 root 运行(naslab+sudo
# NOPASSWD——tmpfs 挂载需要 CAP_SYS_ADMIN)。服务是进程内监听器,全在
# 127.0.0.1 高位端口,不触碰节点既有服务。
#
# 前置(fail-closed):宿主 go/ssh/scp;节点 SSH 可达;节点身份(golden+
# 指纹)与记录一致;节点 root 可挂 tmpfs(测试内探测即真实 mount+umount)。
# --- SKIP 视为 FAIL(实机腿没跑成不是绿;golden 节点 root+tmpfs 恒可用,
# skip 出现即环境坏了)。
#
# 红线:不调用 reset*/crash/FORCE=1 image-build;节点侧只清理本场景自有的
# /tmp/naslo-vqtl-nestedmount 命名空间(含卸掉自己的 tmpfs)与上传件;
# 电源态照 smb-vertical 先例——发现关机则 own up/down 周期(优雅停机,无
# forced destroy),发现运行中则退出时不改电源态。逐字日志存档
# tests/vm/build/。
#
# 用法:tests/vm/scenarios/webdav-nestedmount-vertical.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
log="$vm_dir/build/webdav-nestedmount-vertical-$ts.log"
mkdir -p "$vm_dir/build"
exec > >(tee -a "$log") 2>&1

export NAS_LAB_NODES="$node"
source "$vm_dir/scripts/lib.sh"
cd "$vm_dir"
is_lab_node "$node" || die "节点名称无效:$node"
# 单节点收窄:lib.sh 助手与子进程 ./vm 只看这一个节点,即使调用方 shell
# 带了更宽的 NAS_LAB_NODES。
NAS_LAB_NODES="$node"

test_bin="$vm_dir/build/webdav-nestedmount-vertical.test"
remote_bin="/tmp/naslo-vqtl-nestedmount.test"
scratch_dir="/tmp/naslo-vqtl-nestedmount"
scratch_mnt="$scratch_dir/mount/tree/mnt"

was_down=0
node_started=0
uploaded=0

cleanup() {
  local rc=$?
  local cleanup_rc=0
  trap - EXIT
  set +e
  if [ "$uploaded" -eq 1 ]; then
    # 只卸本场景自有的 tmpfs、只清本场景自有的 /tmp 命名空间。
    ./vm exec "$node" "sudo umount $scratch_mnt 2>/dev/null || true; sudo rm -rf $scratch_dir; rm -f $remote_bin" || true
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

echo "== scenario webdav-nestedmount-vertical (naslo-vqtl 腿2 / naslo-uvhn 验收3), node: $node =="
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

echo "-- build: git archive HEAD 快照 + 注入嵌套挂载腿测试(快照钉住含 7ef0104 的分支态;隔离并行在途改动)--"
snapshot="$vm_dir/build/webdav-nestedmount-src"
rm -rf "$snapshot"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
cat > "$snapshot/internal/providers/webdav/zz_webdav_nestedmount_vm_test.go" <<'VMNM_EOF'
package webdav

// zz_webdav_nestedmount_vm_test.go — naslo-vqtl VM 实机嵌套挂载腿的注入
// 测试(由 tests/vm/scenarios/webdav-nestedmount-vertical.sh 构建期写入
// HEAD 快照的 internal/providers/webdav;本文件不进仓库,运行副本与逐字
// 日志归档 tests/vm/build/)。
//
// 与包内单测 TestBoundedFSNestedMountBoundary(unshare -rm 用户命名空间)
// 同形:注册(锚 fd 钉扎)后在 mount 子树内新挂真实 tmpfs,协议面全动词
// 404/409/403 拒绝 + 挂载内零触碰,与 files 域 MOUNT_BOUNDARY 同判定轴。
// 本腿运行在宿主真内核上(root 直接 mount),钉的是 st_dev/EXDEV 这一
// 内核解析时事实的实机行为差异。线面状态码按 go.mod 钉住的 x/net
// v0.59.0 逐字钉(见场景脚本头注释 N1 注记)。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/domain/identity/rights"
)

// vmNM 前缀:与包内既有测试助手(freePort/testCreds/dav 等)零重名;
// 注入文件自包含,不耦合包内测试助手的名与签名。
const (
	vmNMWorkRoot    = "/tmp/naslo-vqtl-nestedmount"
	vmNMUser        = "probe"
	vmNMPassword    = "probe-vqtl-nm"
	vmNMMount       = "dav"
	vmNMSentinel    = "NM-SENTINEL-DO-NOT-TOUCH"
	vmNMMountSecret = "MOUNT-SECRET"
)

type vmNMCreds map[string]string

func (f vmNMCreds) VerifyBasic(principal, password string) bool {
	pw, ok := f[principal]
	return ok && pw == password
}

func vmNMClient() *http.Client {
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
}

func vmNMPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe free port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// vmNMDo 发一个带探针主体凭据的 WebDAV 方法(dest 为 MOVE/COPY 的
// Destination),返回状态码与体;主 goroutine 专用(逐字失败)。
func vmNMDo(t *testing.T, method, url, depth, dest string, body []byte) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	req.SetBasicAuth(vmNMUser, vmNMPassword)
	if depth != "" {
		req.Header.Set("Depth", depth)
	}
	if dest != "" {
		req.Header.Set("Destination", dest)
	}
	resp, err := vmNMClient().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, string(data)
}

func TestVMWebDAVNestedMountBoundary(t *testing.T) {
	// 环境门(诚实跳过;场景把 skip 视为 FAIL):真实 tmpfs 挂载需要 root。
	if os.Geteuid() != 0 {
		t.Skipf("the nested-mount leg registers a real tmpfs; this run is not root (euid=%d)", os.Geteuid())
	}

	// 幂等起跑:先卸掉上次失败运行可能残留的挂载(惰性卸载),再清本
	// 场景自有的 /tmp 命名空间。
	_ = unix.Unmount(filepath.Join(vmNMWorkRoot, "mount", "tree", "mnt"), unix.MNT_DETACH)
	if err := os.RemoveAll(vmNMWorkRoot); err != nil {
		t.Fatalf("pre-clean %s: %v", vmNMWorkRoot, err)
	}

	// 能力门(探测即真实 mount+umount,不是二进制存在性检查;与单测
	// unshareMountAvailable 同姿势)。
	probeDir := filepath.Join(vmNMWorkRoot, ".probe")
	if err := os.MkdirAll(probeDir, 0o755); err != nil {
		t.Skipf("probe dir: %v", err)
	}
	if err := unix.Mount("tmpfs", probeDir, "tmpfs", 0, ""); err != nil {
		t.Skipf("real tmpfs mount unavailable on this node: %v", err)
	}
	_ = unix.Unmount(probeDir, 0)

	// 树形(boundaryTree 同形):mount 根 / 子树 tree / 挂载点 mnt;
	// 根外哨兵 outside/secret.txt;plain.txt 与 keep.txt 为正面控制物。
	outsideDir := filepath.Join(vmNMWorkRoot, "outside")
	mountRoot := filepath.Join(vmNMWorkRoot, "mount")
	treeDir := filepath.Join(mountRoot, "tree")
	mntDir := filepath.Join(treeDir, "mnt")
	for _, d := range []string{outsideDir, mountRoot, treeDir, mntDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []struct{ path, body string }{
		{filepath.Join(outsideDir, "secret.txt"), vmNMSentinel},
		{filepath.Join(mountRoot, "plain.txt"), "PLAIN"},
		{filepath.Join(treeDir, "keep.txt"), "KEEP"},
	} {
		if err := os.WriteFile(f.path, []byte(f.body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rawSentinel, err := os.ReadFile(filepath.Join(outsideDir, "secret.txt"))
	if err != nil {
		t.Fatal(err)
	}
	sentinelSum := sha256.Sum256(rawSentinel)
	sentinelSha := hex.EncodeToString(sentinelSum[:])
	t.Logf("sentinel setup: outside=%s sha256=%s", outsideDir, sentinelSha)

	// 注册:读写 mount(构造期锚 fd 钉扎 + openat2 能力探测),127.0.0.1
	// 高位端口(bind 撞端口换位重试)。
	ctl := NewControl()
	ctl.Credentials = vmNMCreds{vmNMUser: vmNMPassword}
	// L2 协议探测凭据(ProbeCredential 合同,naslo-klu):probe 主体须在
	// 每 mount 持读行、读写 mount 持写行——本腿唯一主体持 RW 行,直接
	// 复用。不接线时探测在授权门 401 → L2 如实 Unknown → Apply 恒非
	// serving(不可观察 ≠ 健康,产品不虚标 served;装配必须给凭据)。
	ctl.Probe = ProbeCredential{Principal: vmNMUser, Password: vmNMPassword}
	var base string
	for attempt := 0; ; attempt++ {
		if attempt == 5 {
			t.Fatal("no free port after 5 attempts")
		}
		in := RenderInput{
			Endpoint: Endpoint{Address: "127.0.0.1", Port: vmNMPort(t)},
			Mounts: []MountSpec{{Name: vmNMMount, Path: mountRoot, ReadOnly: false,
				Access: []PrincipalAccess{{Principal: vmNMUser, Access: rights.DisplayReadWrite}}}},
		}
		rec, err := ctl.Apply(context.Background(), in)
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if rec.State == StateServing {
			base = "http://" + rec.Addr + "/" + vmNMMount
			t.Logf("generation serving: addr=%s digest=%s", rec.Addr, ctl.LiveGeneration().LoadedDigest())
			break
		}
		t.Logf("apply attempt %d: state=%s detail=%q (retrying on another port)", attempt, rec.State, rec.Detail)
	}
	t.Cleanup(func() {
		_ = unix.Unmount(mntDir, unix.MNT_DETACH)
		_, _ = ctl.Stop(context.Background())
		_ = os.RemoveAll(vmNMWorkRoot)
	})

	// 注册后、挂载前的正面控制(面真的在读这棵树;防空洞绿)。
	if code, body := vmNMDo(t, "GET", base+"/tree/keep.txt", "", "", nil); code != http.StatusOK || body != "KEEP" {
		t.Fatalf("pre-mount control GET keep = %d %q, want 200 KEEP", code, body)
	}
	if code, body := vmNMDo(t, "PROPFIND", base+"/tree/", "1", "", nil); code != http.StatusMultiStatus || !strings.Contains(body, "keep.txt") {
		t.Fatalf("pre-mount control PROPFIND tree = %d (%.400q), want 207 with keep.txt", code, body)
	}

	// 票面分裂形状:注册之后在子树内新挂真实 tmpfs——任何"构造期设备号
	// 快照"式的预检都看不见它;NO_XDEV 必须在解析时原子拒绝。
	if err := unix.Mount("tmpfs", mntDir, "tmpfs", 0, ""); err != nil {
		t.Fatalf("tmpfs mount inside the registered subtree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(mntDir, "secret.txt"), []byte(vmNMMountSecret), 0o644); err != nil {
		t.Fatal(err)
	}
	// 实机证据:挂载真实存在(proc 表 + 设备号对照),不是模拟形状。
	if table, rerr := os.ReadFile("/proc/self/mounts"); rerr == nil {
		for _, line := range strings.Split(string(table), "\n") {
			if strings.Contains(line, mntDir) {
				t.Logf("nested mount evidence (/proc/self/mounts): %s", line)
				break
			}
		}
	}
	var rootSt, mntSt unix.Stat_t
	if err := unix.Fstatat(unix.AT_FDCWD, mountRoot, &rootSt, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		t.Fatal(err)
	}
	if err := unix.Fstatat(unix.AT_FDCWD, mntDir, &mntSt, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		t.Fatal(err)
	}
	if rootSt.Dev == mntSt.Dev {
		t.Fatalf("the nested mount is not real: st_dev equal (%d)", rootSt.Dev)
	}
	t.Logf("st_dev: mountRoot=%d nestedMount=%d (differ — the nested mount is real)", rootSt.Dev, mntSt.Dev)

	// vmNMWant 断言单条协议形状并逐字记录(取证纪律:逐动词原样,不折叠)。
	vmNMWant := func(method, url, depth, dest string, body []byte, wantStatus int) string {
		code, got := vmNMDo(t, method, url, depth, dest, body)
		if code != wantStatus {
			t.Fatalf("N1: %s %s (dest=%q) = %d (%.400q), want %d", method, url, dest, code, got, wantStatus)
		}
		t.Logf("  refuse %-7s %-40s -> %d", method, strings.TrimPrefix(url, base), code)
		return got
	}
	// vmNMMountSecretReadback 挂载内哨兵读回(零触碰的挂载内侧证据)。
	mountSecretReadback := func(phase string) {
		data, err := os.ReadFile(filepath.Join(mntDir, "secret.txt"))
		if err != nil || string(data) != vmNMMountSecret {
			t.Fatalf("N2 (%s): mount content disturbed: %q, %v", phase, data, err)
		}
	}

	// —— N1:直打挂载点与其下,全动词拒绝(x/net v0.59.0 线面映射逐字钉):
	// GET/HEAD/PROPFIND/DELETE → 404(不可见,不泄露边界形状);
	// PUT/MKCOL/COPY(不可见创建目标)→ 409;MOVE(两侧)→ 403。
	vmNMWant("GET", base+"/tree/mnt", "", "", nil, http.StatusNotFound)
	vmNMWant("HEAD", base+"/tree/mnt/secret.txt", "", "", nil, http.StatusNotFound)
	vmNMWant("GET", base+"/tree/mnt/secret.txt", "", "", nil, http.StatusNotFound)
	vmNMWant("PROPFIND", base+"/tree/mnt", "0", "", nil, http.StatusNotFound)
	vmNMWant("PROPFIND", base+"/tree/mnt/secret.txt", "0", "", nil, http.StatusNotFound)
	vmNMWant("DELETE", base+"/tree/mnt/secret.txt", "", "", nil, http.StatusNotFound)
	mountSecretReadback("after direct-delete refusal")

	vmNMWant("PUT", base+"/tree/mnt/new.txt", "", "", []byte("NOPE"), http.StatusConflict)
	if _, serr := os.Lstat(filepath.Join(mntDir, "new.txt")); !os.IsNotExist(serr) {
		t.Fatalf("N2: a file materialized inside the nested mount via PUT: %v", serr)
	}
	vmNMWant("MKCOL", base+"/tree/mnt/d", "", "", nil, http.StatusConflict)
	if _, serr := os.Lstat(filepath.Join(mntDir, "d")); !os.IsNotExist(serr) {
		t.Fatalf("N2: a directory materialized inside the nested mount via MKCOL: %v", serr)
	}
	// 挂载点作为末段名:*at 动词的挂载点预检折 404→409,不泄露"这里有个东西"。
	vmNMWant("MKCOL", base+"/tree/mnt", "", "", nil, http.StatusConflict)

	// MOVE 两侧:旧侧在挂载内(搬不走)、新侧落进挂载点(送不进)。
	vmNMWant("MOVE", base+"/tree/mnt/secret.txt", "", base+"/stolen.txt", nil, http.StatusForbidden)
	if _, serr := os.Lstat(filepath.Join(mountRoot, "stolen.txt")); !os.IsNotExist(serr) {
		t.Fatalf("N2: the mount secret was stolen out of the nested mount: %v", serr)
	}
	mountSecretReadback("after move-out refusal")
	vmNMWant("MOVE", base+"/plain.txt", "", base+"/tree/mnt/renamed.txt", nil, http.StatusForbidden)
	if data, rerr := os.ReadFile(filepath.Join(mountRoot, "plain.txt")); rerr != nil || string(data) != "PLAIN" {
		t.Fatalf("N2: plain.txt moved despite refusal: %q, %v", data, rerr)
	}
	if _, serr := os.Lstat(filepath.Join(mntDir, "renamed.txt")); !os.IsNotExist(serr) {
		t.Fatalf("N2: a file materialized inside the nested mount via MOVE: %v", serr)
	}
	vmNMWant("COPY", base+"/plain.txt", "", base+"/tree/mnt/copied.txt", nil, http.StatusConflict)
	if _, serr := os.Lstat(filepath.Join(mntDir, "copied.txt")); !os.IsNotExist(serr) {
		t.Fatalf("N2: a file materialized inside the nested mount via COPY: %v", serr)
	}

	// 父目录 PROPFIND:仅记录,不断言(上游 walkFS 对不可见子项的涌现
	// 行为;包内单测钉的是 fs 层 Stat 不可见,见场景脚本头注记)。
	code, body := vmNMDo(t, "PROPFIND", base+"/tree/", "1", "", nil)
	t.Logf("  record (no assertion): PROPFIND parent-of-mountpoint -> %d body=%.400q", code, body)

	// —— N2:挂载点直击与含挂载点的整子树删除,都是零触碰拒绝。
	vmNMWant("DELETE", base+"/tree/mnt", "", "", nil, http.StatusNotFound)
	mountSecretReadback("after mountpoint-delete refusal")
	vmNMWant("DELETE", base+"/tree", "", "", nil, http.StatusMethodNotAllowed)
	if data, rerr := os.ReadFile(filepath.Join(treeDir, "keep.txt")); rerr != nil || string(data) != "KEEP" {
		t.Fatalf("N2: zero-touch refusal violated: keep.txt = %q, %v", data, rerr)
	}
	mountSecretReadback("during subtree removal refusal")

	// —— N3:边界外动词照常(挂载后的正面控制)。
	if code, got := vmNMDo(t, "GET", base+"/tree/keep.txt", "", "", nil); code != http.StatusOK || got != "KEEP" {
		t.Fatalf("N3: plain GET keep = %d %q, want 200 KEEP", code, got)
	}
	if code, got := vmNMDo(t, "PUT", base+"/after.txt", "", "", []byte("AFTER")); code != http.StatusCreated {
		t.Fatalf("N3: plain PUT = %d (%.200q), want 201", code, got)
	}
	if code, got := vmNMDo(t, "GET", base+"/after.txt", "", "", nil); code != http.StatusOK || got != "AFTER" {
		t.Fatalf("N3: plain GET after.txt = %d %q, want 200 AFTER", code, got)
	}
	if code, got := vmNMDo(t, "MKCOL", base+"/sub", "", "", nil); code != http.StatusCreated {
		t.Fatalf("N3: plain MKCOL = %d (%.200q), want 201", code, got)
	}
	if code, got := vmNMDo(t, "PUT", base+"/sub/f.txt", "", "", []byte("F")); code != http.StatusCreated {
		t.Fatalf("N3: plain nested PUT = %d (%.200q), want 201", code, got)
	}
	if code, got := vmNMDo(t, "DELETE", base+"/sub", "", "", nil); code != http.StatusNoContent {
		t.Fatalf("N3: plain subtree DELETE = %d (%.200q), want 204", code, got)
	}
	if code, got := vmNMDo(t, "DELETE", base+"/after.txt", "", "", nil); code != http.StatusNoContent {
		t.Fatalf("N3: plain DELETE = %d (%.200q), want 204", code, got)
	}

	// 终局证据:根外哨兵 sha 分毫未动、挂载内物原样。
	rawSentinel, err = os.ReadFile(filepath.Join(outsideDir, "secret.txt"))
	if err != nil {
		t.Fatal(err)
	}
	finalSum := sha256.Sum256(rawSentinel)
	if hex.EncodeToString(finalSum[:]) != sentinelSha {
		t.Fatalf("N2: sentinel sha changed: before=%s after=%s", sentinelSha, hex.EncodeToString(finalSum[:]))
	}
	entries, err := os.ReadDir(outsideDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "secret.txt" {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		t.Fatalf("N2: sentinel dir entry set changed: %v, %v", names, err)
	}
	mountSecretReadback("final")
	t.Logf("EVIDENCE: sentinel sha256 before=%s after=%s entries={secret.txt}", sentinelSha, hex.EncodeToString(finalSum[:]))
	t.Logf("EVIDENCE: nested mount survived all verbs untouched (MOUNT-SECRET readback at every refusal)")
}
VMNM_EOF
cp -f "$snapshot/internal/providers/webdav/zz_webdav_nestedmount_vm_test.go" "$vm_dir/build/zz_webdav_nestedmount_vm_test.go.archive"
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

echo "-- node pre-clean(只清本场景自有 /tmp 命名空间,含卸自己的 tmpfs)--"
./vm exec "$node" "sudo umount $scratch_mnt 2>/dev/null || true; sudo rm -rf $scratch_dir"

echo "-- run: sudo <test binary> -test.run '^TestVMWebDAVNestedMountBoundary\$' -test.v --"
run_log="$vm_dir/build/webdav-nestedmount-vertical-go-test-$ts.log"
set +e
./vm exec "$node" "sudo $remote_bin -test.run '^TestVMWebDAVNestedMountBoundary$' -test.v -test.timeout 300s" >"$run_log" 2>&1
run_rc=$?
set -e
cat "$run_log"

echo "-- node post-clean(卸自己的 tmpfs + 清自有命名空间;服务面在测试进程内自清)--"
./vm exec "$node" "sudo umount $scratch_mnt 2>/dev/null || true; sudo rm -rf $scratch_dir; rm -f $remote_bin" || true
uploaded=0

verdict=PASS
if [ "$run_rc" -ne 0 ]; then
  verdict=FAIL
  echo "  go test 进程退出码 $run_rc != 0 — 总判词按 FAIL"
fi
if grep -qF -- "--- PASS: TestVMWebDAVNestedMountBoundary" "$run_log"; then
  echo "  腿2 实机嵌套挂载(N1 全动词拒绝形状+N2 零触碰+N3 正面控制): PASS"
else
  verdict=FAIL
  echo "  腿2 实机嵌套挂载(N1 全动词拒绝形状+N2 零触碰+N3 正面控制): FAIL"
fi
if grep -q -- "--- SKIP:" "$run_log"; then
  echo "  skip 检查: 检出 --- SKIP(golden 节点 root+tmpfs 恒可用,skip 出现即环境坏了)"
  grep -- "--- SKIP:" "$run_log" | sed 's/^/    /'
  verdict=FAIL
fi

echo "log: $log"
echo "run log: $run_log"
echo "evidence: $vm_dir/build/(注入测试源归档 zz_webdav_nestedmount_vm_test.go.archive + 二进制 sha + 逐字 go test 日志)"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (1/1 leg, node=$node ip=$(node_ip "$node")) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$(node_ip "$node"); 逐字日志见上) =="
fi
[ "$verdict" = PASS ]
