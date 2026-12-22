#!/usr/bin/env bash
# naslo-6fge: canonical Accounts API -> PROTOCOL 供给编排 -> real
# nas-helper -> host NSS/Samba passdb, including a refused identity collision.
#
# naslo-pdfy 两进程重锚(2026-10-23):供给链在两进程形态拆为
# Core(协议账户事实 + 凭据出射编排,contentcore/servicecredentials.go 的
# managerProtocolAccounts/managerSMBAccounts)与 Manager(SMB 账号服务面
# sharingsmbaccounts.go → helper passdb 动作,代次账本 smb_account_gates 归
# Manager 自持库)。VM 腿按两进程装配重设计:同一测试进程内装配真
# managercore.Build + 真 contentcore.Build(两块独立 sqlite 库,Core 经
# loopback HTTP + 服务令牌出射到 Manager——凭据出射通道、proveID 的 NSS
# 占用证明、foldReconcile 的配置收敛全走生产通道),passdb 宿主效应经真
# nas-helper 进程(/run/naslo/helper.sock,宿主级单例位,managercore 钉)。
# reauth 取票舞步保持生产词形(会话 + 口令换票,票随 X-Naslo-Reauth 头
# 消费;票面/意图绑定逐字同 nasd 时代)。
#
# naslo-6idk(宿主 nsswitch files-only 自钉):场景自启的 nas-helper 进程读
# 宿主真实 /etc/nsswitch.conf(golden nas-core 默认 "passwd: files winbind /
# group: files winbind"),helper 的 NSS 门(ReasonNSSBeyondFiles,naslo-ecg1)对
# files 之外的源 fail-closed 拒绝——CGO_ENABLED=0 二进制的缺席证明失效。
# 测试进程侧的 pinNSSScope fixture 只覆盖测试进程,覆盖不了 helper 进程;本
# 场景因此在启动 helper 前把宿主 nsswitch 的 passwd/group 行收窄为 files-only
# (备份→收窄→读回验证→清理还原并验证字节一致,与 pinNSSScope 同纪律:dys9
# 10-23 现场临时收窄做法的场景化)。golden image-builder 同 smbd/nmbd 处置
# winbind(禁启+去 nsswitch 源)会触发 FORCE 重建全部 backing 节点,不作为
# 本票路径;该缺口由场景自钉收敛。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# 跨检出运行(单 lab 绑定主检出,同 smb-vertical/disk-init 先例):lab 属于
# 持有它的 tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
run_id="$(date +%Y%m%d%H%M%S)-$$"
data_root="/var/lib/naslo-smb/naslo-6fge-$run_id"  # naslo-b26o: root 属主实例树根下的隔离沙箱
remote_test="/tmp/naslo-6fge-account-api-$run_id.test"
remote_helper="/tmp/naslo-6fge-helper-$run_id"
unit="naslo-6fge-helper-$run_id"
nss_backup="/etc/nsswitch.conf.naslo-6fge-$run_id.bak" # naslo-6idk:宿主 nsswitch 备份(运行域命名,清理还原后移除)
test_log="$vm_dir/build/protocol-account-api-helper-$run_id.log"
scenario_log="$vm_dir/build/protocol-account-api-helper-scenario-$run_id.log"
mkdir -p "$vm_dir/build"
exec > >(tee -a "$scenario_log") 2>&1

cd "$vm_dir"
export NAS_LAB_NODES="$node"
source "$vm_dir/scripts/lib.sh"
is_lab_node "$node" || die "节点名称无效：$node"

uploaded=0
prepared=0
helper_started=0
nss_pinned=0
verdict=PASS
run_rc=0

cleanup() {
  local rc=$? cleanup_failed=0
  trap - EXIT
  set +e
  # naslo-6idk:宿主 nsswitch 复原(先于其他清理——helper 进程已停,还原不再
  # 有竞争读面)。备份缺失/还原后字节不一致 = CLEANUP UNCERTAIN,不静默。
  if [ "$nss_pinned" -eq 1 ]; then
    if ./vm exec "$node" "sudo test -f '$nss_backup'" >/dev/null 2>&1; then
      ./vm exec "$node" "sudo cp -f '$nss_backup' /etc/nsswitch.conf" >/dev/null 2>&1 || cleanup_failed=1
      local nss_sums nss_cur nss_bak
      nss_sums="$(./vm exec "$node" "sudo sha256sum /etc/nsswitch.conf '$nss_backup'" 2>/dev/null)"
      nss_cur="$(awk -v p=/etc/nsswitch.conf '$2 == p { print $1 }' <<<"$nss_sums")"
      nss_bak="$(awk -v p="$nss_backup" '$2 == p { print $1 }' <<<"$nss_sums")"
      if [ -n "$nss_cur" ] && [ "$nss_cur" = "$nss_bak" ]; then
        ./vm exec "$node" "sudo rm -f '$nss_backup'" >/dev/null 2>&1 || true
        echo "nsswitch restored and verified: sha256=$nss_cur (backup removed)"
      else
        echo "NSSWITCH RESTORE UNCERTAIN: current=$nss_cur backup=$nss_bak; backup kept at $nss_backup on $node"
        cleanup_failed=1
      fi
    else
      echo "NSSWITCH BACKUP MISSING: $nss_backup absent on $node; /etc/nsswitch.conf left narrowed — inspect manually"
      cleanup_failed=1
    fi
  fi
  if [ "$prepared" -eq 1 ]; then
    local conf="$data_root/manager/smb/smb.conf"
    ./vm exec "$node" "sudo /usr/bin/smbcontrol smbd shutdown --configfile=$conf >/dev/null 2>&1 || true" >/dev/null 2>&1
    if [ "$helper_started" -eq 1 ]; then
      ./vm exec "$node" "sudo systemctl stop '$unit.service'" >/dev/null 2>&1 || cleanup_failed=1
      ./vm exec "$node" "sudo systemctl reset-failed '$unit.service'" >/dev/null 2>&1 || true
    fi
    if [ -f "$test_log" ]; then
      local name
      local -a cleanup_names=()
      mapfile -t cleanup_names < <(sed -n 's/.*6FGE_CLEANUP_ACCOUNT unixName=\([^ ]*\).*/\1/p; s/.*6FGE_CLEANUP_GROUP name=\([^ ]*\).*/\1/p' "$test_log" | sort -u)
      for name in "${cleanup_names[@]}"; do
        [[ "$name" =~ ^[A-Za-z_][A-Za-z0-9._-]{0,31}$ ]] || continue
        ./vm exec "$node" "set -eu; if [ -f '$conf' ] && sudo /usr/bin/pdbedit -L --configfile='$conf' | /usr/bin/cut -d: -f1 | /usr/bin/grep -Fxq '$name'; then sudo /usr/bin/pdbedit -x -u '$name' --configfile='$conf'; fi; if getent passwd '$name' >/dev/null 2>&1; then sudo /usr/sbin/userdel '$name'; fi; if getent group '$name' >/dev/null 2>&1; then sudo /usr/sbin/groupdel '$name'; fi; ! getent passwd '$name' >/dev/null 2>&1; ! getent group '$name' >/dev/null 2>&1; if [ -f '$conf' ]; then ! sudo /usr/bin/pdbedit -L --configfile='$conf' | /usr/bin/cut -d: -f1 | /usr/bin/grep -Fxq '$name'; fi; echo 6FGE_CLEANUP_VERIFIED name='$name'" </dev/null || cleanup_failed=1
      done
    fi
    ./vm exec "$node" "sudo rm -rf '$data_root' '$remote_test' '$remote_helper' /run/naslo; sudo rmdir /var/lib/naslo-smb 2>/dev/null || true" >/dev/null 2>&1 || cleanup_failed=1
  elif [ "$uploaded" -eq 1 ]; then
    ./vm exec "$node" "sudo rm -f '$remote_test' '$remote_helper'" >/dev/null 2>&1 || cleanup_failed=1
  fi
  if [ "$cleanup_failed" -ne 0 ]; then
    echo "CLEANUP UNCERTAIN: inspect $node paths /run/naslo, $data_root, $remote_test, $remote_helper and unit $unit.service"
    [ "$rc" -ne 0 ] || rc=1
  fi
  if [ "$run_rc" -ne 0 ]; then rc=1; fi
  echo "scenario-log=$scenario_log"
  [ "$rc" -eq 0 ] || verdict=FAIL
  echo "== VERDICT: $verdict (node=$node) =="
  exit "$rc"
}
trap cleanup EXIT

echo "== scenario protocol-account-api-helper-vertical (naslo-6fge, 两进程重锚 naslo-pdfy), node=$node =="
echo "scenario-log=$scenario_log"
echo "-- VM host preflight --"
./vm check
status="$(./vm status)"
printf '%s\n' "$status"
state_line="$(awk -v n="$node" '$1 == n { print; exit }' <<<"$status")"
[[ "$state_line" == *"state=running"* ]] || die "节点必须已运行；本场景不启动或重置 VM: $state_line"

echo "-- node identity and golden fingerprint --"
identity_out="$(./vm identity "$node")"
printf '%s\n' "$identity_out"
./vm image-status
identity_golden="$(awk -F= '$1 == "golden" { print substr($0, index($0, "=") + 1); exit }' <<<"$identity_out")"
identity_fp="$(awk -F= '$1 == "golden_fp" { print substr($0, index($0, "=") + 1); exit }' <<<"$identity_out")"
golden="$(cat "$RUNTIME_DIR/$node/golden" 2>/dev/null || true)"
[[ " $GOLDEN_TARGETS " == *" $golden "* ]] || die "node runtime metadata has no supported golden: node=$node golden=$golden"
golden_fp="$(golden_fingerprint "$golden")"
[[ "$identity_golden" == "$golden" && "$identity_fp" == "$golden_fp" && "$golden_fp" != missing ]] \
  || die "node identity does not match current golden: node=$identity_golden/$identity_fp current=$golden/$golden_fp"

echo "-- pin host nsswitch to files-only (naslo-6idk: helper NSS gate reads the host file) --"
# 场景自启的 nas-helper 进程(CGO_ENABLED=0)读宿主 /etc/nsswitch.conf;files
# 之外的 passwd/group 源(winbind/sss/ldap/mymachines/systemd)使缺席证明失效,
# 前置门 fail-closed 拒(ReasonNSSBeyondFiles,naslo-ecg1)。测试进程侧的
# pinNSSScope fixture 覆盖不到 helper 进程——宿主面在此自钉:备份→收窄→读回
# 验证,清理还原并验证字节一致(写后必观察;与测试进程 fixture 同纪律)。
if ./vm exec "$node" "sudo test -e /etc/nsswitch.conf" >/dev/null 2>&1; then
  ./vm exec "$node" "sudo sed -n 's/^[[:space:]]*\(passwd\|group\):.*/\1/p' /etc/nsswitch.conf" | sed 's/^/  pre-pin: /'
  ./vm exec "$node" "sudo test ! -e '$nss_backup'" || die "nsswitch backup path already present on $node: $nss_backup (stale run residue)"
  ./vm exec "$node" "sudo cp -a /etc/nsswitch.conf '$nss_backup'" || die "nsswitch backup failed"
  nss_pinned=1   # 备份成功即挂还原责任:其后任一步失败,清理都从备份复原并移除备份件
  # 收窄:passwd/group 行改写为 files-only(sed -i 以 root 建临时件换原文件;
  # 行缺席按 glibc 默认 files 计,无需增写——与 gate 的 ReadNSSScope 缺席语义
  # 一致;其余行(netgroup/hosts/services…)原样不动)。
  ./vm exec "$node" "sudo sed -i -e 's/^[[:space:]]*passwd:.*/passwd: files/' -e 's/^[[:space:]]*group:.*/group: files/' /etc/nsswitch.conf" \
    || die "nsswitch narrowing failed"
  # 写后必观察:读回按 gate 同一解析(每库行的全部源词,跳过 [动作] 词)断言
  # files-only;观测不到即拒,不猜「当作 files」。
  nss_scope="$(./vm exec "$node" "sudo awk '{ if (\$0 ~ /^[[:space:]]*passwd:/ || \$0 ~ /^[[:space:]]*group:/) print }' /etc/nsswitch.conf")"
  printf '%s\n' "$nss_scope" | sed 's/^/  post-pin: /'
  # 源词集 = 两行去掉库名与 [动作] 词后的全部词;行缺席(空集)按 glibc 默认
  # files 计,与 gate 的 ReadNSSScope 缺席语义一致——空集与 {files} 均放行。
  nss_words="$(printf '%s\n' "$nss_scope" | tr -d '\r' | tr ' ' '\n' | sed 's/^passwd:$//; s/^group:$//' | grep -v '^\[.*\]$' | grep -v '^$' | sort -u | tr '\n' ' ')"
  [ "$(printf '%s' "$nss_words" | tr -d ' ')" = "files" ] || [ -z "$(printf '%s' "$nss_words" | tr -d ' ')" ] \
    || die "host nsswitch did not narrow to files-only: sources=[$nss_words] (restore runs in cleanup)"
  echo "  6IDK_NSS_PINNED=files-only (helper gate will observe the same world as the test fixture)"
else
  echo "  6IDK_NSS_ABSENT: /etc/nsswitch.conf not present — glibc defaults both databases to files; the gate's ReadNSSScope treats absence as files, no pin needed"
fi

echo "-- isolated host preflight --"
./vm exec "$node" 'test -x /usr/sbin/smbd && test -x /usr/bin/smbpasswd && test -x /usr/bin/pdbedit && test -x /usr/bin/smbclient && test -x /usr/bin/testparm && test -x /usr/bin/smbcontrol && echo 6FGE_TOOLS=present'
# 两进程重锚前置:被测节点不得带生产安装态(/helper socket 与单元是场景自启
# 面的位;部署态在场会抢 /run/naslo/helper.sock)。
./vm exec "$node" 'for u in contentd.service nas-manager.service nas-helper.service; do systemctl is-active "$u" >/dev/null 2>&1 && { echo "6FGE_UNIT_ACTIVE=$u"; exit 1; } || true; done; test ! -e /run/naslo && echo 6FGE_NASLO_STATE=absent'
./vm exec "$node" 'getent group 12000 >/dev/null 2>&1 && exit 1 || true; getent group 12099 >/dev/null 2>&1 && exit 1 || true; echo 6FGE_TEST_GID_RANGE=clear'

echo "-- build static test and helper binaries --"
test_bin="$vm_dir/build/protocol-account-api-$run_id.test"
helper_bin="$vm_dir/build/nas-helper-$run_id"
snapshot="$vm_dir/build/protocol-account-src-$run_id"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
cat > "$snapshot/internal/contentcore/zz_protocol_account_split_vm_test.go" <<'VMLEGS_EOF'
package contentcore

// zz_protocol_account_split_vm_test.go — naslo-6fge VM 腿的注入测试
// (naslo-pdfy 两进程重锚;由 tests/vm/scenarios/protocol-account-api-helper-
// vertical.sh 构建期写入 HEAD 快照的 internal/contentcore/;本文件不进仓
// 库,运行副本与逐字日志归档 tests/vm/build/)。
//
// 被测链(两进程装配,同一测试进程内两个真装配 + 两块独立 sqlite 库):
//
//	Accounts API(Core 直面,会话+admin+reauth 票)
//	  → PROTOCOL 供给编排(managerProtocolAccounts:身份域事实归 Core 库)
//	    → 凭据出射(managerSMBAccounts:loopback HTTP + 服务令牌 + 服务级
//	      actor 头;单账号动词,无列表出射)
//	      → Manager SMB 账号服务面(sharingsmbaccounts.go:代次账本归
//	        Manager 自持库;宿主动作经既有 helper 动作族)
//	        → 真 nas-helper 进程(/run/naslo/helper.sock):NSS 门 →
//	          useradd/groupadd/pdbedit(宿主 passdb 事实)
//	  → 配置收敛(foldReconcile → Manager /api/v1/sharing/smb/reconcile
//	    → smbFace.Reconcile 全链:渲染/装载/观察)
//
// 断言逐字同 nasd 时代(TestProtocolAccountHTTPThroughHelperVM):拒绝腿
// 的 typed 码、零宿主效应(无 Unix 账号/无 passdb 行/无代次账本行)、供
// 给腿三态、重置代次推进、响应零材料泄漏。装配方式差异:managercore 先
// Build(注册 system/network/native 命令类并 Seal),contentcore 后 Build
// (restic 类先由本测试注册,幂等共存;executil 注册表是进程级编译期表
// 面——单进程承载两个组合根的注册并集,Seal 前完成)。

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/managercore"
	"naslo/internal/providers/restic"
	"naslo/internal/providers/smb"
)

// splitVMDataRoot 是场景准备的两进程数据根(隔离子树;manager/core 两块
// 库与 Manager 的 SMB 受控目录都在其下)。
var splitVMDataRoot string

// requireSplitSMBClasses 是竖切的宿主门槛(命令类由 providers/smb 的包
// init 注册;缺席 = 工具缺席,链在预检处 typed 拒绝——钉版没跑成不是绿)。
func requireSplitSMBClasses(t *testing.T, classes ...string) {
	t.Helper()
	for _, c := range classes {
		if _, ok := executil.Lookup(c); !ok {
			t.Fatalf("smb command class %q is not registered on this host: the vertical chain needs real tooling", c)
		}
	}
}

// splitVMFreePort 领一个 127.0.0.1 空闲高位端口(领后即还)。
func splitVMFreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// splitVMAssemblies 是两进程装配的一份组合(两个真 Build + 两个真
// loopback HTTP 面 + 两块独立 sqlite 库)。
type splitVMAssemblies struct {
	core *Assembly
	mgr  *managercore.Assembly
	// mgrSMBConfigPath 是 Manager SMB 受控配置的宿主路径(naslo-b26o:
	// root 属主实例树根下的钉死文件名 smb.conf;与 helper 的
	// -smb-config-root 同根)。
	mgrSMBConfigPath string
	// mgrSMBLogBase 与监听 pin(测试选择,进渲染基线)。
	mgrSMBLogBase string
	smbPort       int

	coreSrv *http.Server
	coreLn  net.Listener
	mgrURL  string
}

func splitVMAssemble(t *testing.T) *splitVMAssemblies {
	t.Helper()
	if os.Getenv("NASLO_PROTOCOL_ACCOUNT_SPLIT_VM") != "1" {
		t.Skip("set NASLO_PROTOCOL_ACCOUNT_SPLIT_VM=1 in the isolated VM scenario")
	}
	if os.Geteuid() != 0 {
		t.Fatal("the VM scenario must run the test process as root so the real smbd control path is available")
	}
	requireSplitSMBClasses(t,
		smb.ClassTestparm, smb.ClassReload, smb.ClassDaemon,
		smb.ClassShutdown, smb.ClassPasswdList)
	dataRoot := filepath.Clean(os.Getenv("NASLO_PROTOCOL_ACCOUNT_VM_DATA_ROOT"))
	if !strings.HasPrefix(dataRoot, "/var/lib/naslo-smb/") || dataRoot == "/var/lib/naslo-smb" {
		t.Fatalf("VM data root must be an isolated child of /var/lib/naslo-smb (naslo-b26o root-owned instance tree), got %q", dataRoot)
	}
	if st, err := os.Stat(dataRoot); err != nil || !st.IsDir() {
		t.Fatalf("VM data root must be prepared by the scenario: stat=%v err=%v", st, err)
	}
	splitVMDataRoot = dataRoot
	mgrDir := filepath.Join(dataRoot, "manager")
	coreDir := filepath.Join(dataRoot, "core")
	for _, d := range []string{mgrDir, coreDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatalf("prepare %s: %v", d, err)
		}
	}
	token := "split-vm-" + fmt.Sprintf("%d", time.Now().UnixNano())

	// 命令类注册并集(单进程两个组合根):restic 类先注册(幂等共存,
	// RegisterClasses 按 Lookup 查重);随后 managercore.Build 注册
	// system/network/native 族并 Seal;contentcore.Build 的 restic 注册
	// 查重跳过、Seal 幂等。任一方向反序都会撞「Seal 后注册」的编译期
	// 注册表 panic——并集先行的次序是单进程双组合根的唯一合法形态。
	if resticBin, err := exec.LookPath("restic"); err == nil {
		restic.RegisterClasses(resticBin)
	}

	// Manager 先 Build(CoreURL 指向预留的 Core 监听;通道按请求拨号,
	// 装配不拨号)。Manager 的命令类注册 + Seal 在此完成。
	coreLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve core listener: %v", err)
	}
	coreURL := "http://" + coreLn.Addr().String()
	smbPort := splitVMFreePort(t)
	mgr, err := managercore.Build(managercore.AssemblyConfig{
		DataDir:      mgrDir,
		Version:      "test-manager",
		ServiceToken: token,
		CoreURL:      coreURL,
		SMB:          &managercore.SMBConfig{Address: "127.0.0.1", Port: smbPort, Root: dataRoot},
	})
	if err != nil {
		t.Fatalf("managercore.Build: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	mgrSrv := &http.Server{Handler: mgr.Handler}
	mgrLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("serve manager: %v", err)
	}
	go func() { _ = mgrSrv.Serve(mgrLn) }()
	t.Cleanup(func() { _ = mgrSrv.Close() })
	mgrURL := "http://" + mgrLn.Addr().String()

	// Core 后 Build:Manager 接线在场(同源代理 + 服务令牌)——PROTOCOL
	// 供给面/服务协调面/出射客户端全部随行挂载。
	core, err := contentCoreBuildForVM(t, coreDir, mgrURL, token)
	if err != nil {
		t.Fatalf("contentcore.Build: %v", err)
	}
	coreSrv := &http.Server{Handler: core.Handler}
	go func() { _ = coreSrv.Serve(coreLn) }()
	t.Cleanup(func() { _ = coreSrv.Close() })

	return &splitVMAssemblies{
		core: core, mgr: mgr,
		mgrSMBConfigPath: filepath.Join(dataRoot, "smb.conf"),
		mgrSMBLogBase:    filepath.Join(dataRoot, "log"),
		smbPort:          smbPort,
		coreSrv:          coreSrv, coreLn: coreLn, mgrURL: mgrURL,
	}
}

// TestProtocolAccountSplitSupplyVM 是两进程形态的供给生命周期端到端:
// 拒绝的身份冲突 → 新鲜供给 → 口令重置,passdb/Unix 账号/统一视图逐项
// 读回(写后必观察;凭据材料零泄漏钉)。
func TestProtocolAccountSplitSupplyVM(t *testing.T) {
	asms := splitVMAssemble(t)
	h := asms.core.Handler
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()

	// 生产 helper 面(naslo-6idk:nsswitch 已被场景钉 files-only——helper
	// 的 NSS 门读同一宿主文件)。
	helperClient := helper.NewClient("/run/naslo/helper.sock")
	if _, err := helperClient.Types(ctx); err != nil {
		t.Fatalf("production helper socket is unavailable: %v", err)
	}
	cookies := coreWizard(t, asms.core)

	// Manager 的配置收敛动词经 Core 同源代理驱动(生产浏览器路径:会话
	// +CSRF → Core 核验会话/角色 → 服务令牌 + 身份头 → Manager)。smbd
	// 未启动时的首次收敛 = 配置首落盘 + provably-dead 三态如实(与 nasd
	// 时代 w.Reconcile 首落盘同义)。
	reconcile := func() (state, status string) {
		t.Helper()
		rec := doCore(t, h, http.MethodPost, "/api/v1/manager/sharing/smb/reconcile", "{}", cookies)
		if rec.Code != http.StatusOK {
			t.Fatalf("manager smb reconcile: %d %s", rec.Code, rec.Body.String())
		}
		var doc struct {
			Reconcile struct {
				State  string `json:"state"`
				Status string `json:"status"`
			} `json:"reconcile"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("decode reconcile receipt: %v (%s)", err, rec.Body.String())
		}
		return doc.Reconcile.State, doc.Reconcile.Status
	}
	firstState, _ := reconcile()
	if firstState != "provably-dead" {
		t.Fatalf("first manager reconcile before smbd start = %q, want provably-dead", firstState)
	}
	t.Log("initial manager reconcile landed the managed config (provably-dead before daemon start)")

	// 隔离 smbd 实例经生产控制面起停(spec 与 Manager 装配同源:配置路径
	// /日志基/监听 pin)——nasd 时代 w.ctl.Start 的同一生产动词。
	ctl := smb.NewControl()
	spec := smb.Spec{
		Address: "127.0.0.1", Port: asms.smbPort,
		ConfigPath: asms.mgrSMBConfigPath, LogBase: asms.mgrSMBLogBase,
	}
	start, err := ctl.Start(ctx, spec)
	if err != nil {
		t.Fatalf("start isolated smbd: %v", err)
	}
	if start.State != smb.StateServing || start.Port.Outcome != smb.PortServing {
		t.Fatalf("SMB start receipt = %+v, want serving with a port proof", start)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer stopCancel()
		stop, stopErr := ctl.Stop(stopCtx, spec)
		if stopErr != nil || stop.State != smb.StateProvablyDead || stop.Port.Outcome != smb.PortRefused {
			t.Errorf("stop isolated smbd: receipt=%+v err=%v", stop, stopErr)
		}
	})
	t.Logf("smbd serving at %s:%d", spec.Address, spec.Port)
	if state, _ := reconcile(); state != string(smb.StateServing) {
		t.Fatalf("verify initial config on live smbd: state=%q, want serving", state)
	}

	firstName := fmt.Sprintf("nas6fge%x", uint64(time.Now().UnixNano())&0xffffff)
	conflictAccount := splitVMCreateProtocolAccount(t, h, cookies, firstName)
	conflictBinding, err := identity.GetProtocolUnixBinding(ctx, asms.core.db, conflictAccount.UID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("6FGE_CLEANUP_ACCOUNT unixName=%s unixUID=%d unixGID=%d", conflictBinding.UnixName, conflictBinding.UnixUID, conflictBinding.UnixGID)
	splitVMAssertAccountListed(t, h, cookies, conflictAccount.UID, false, "")

	conflictGID := splitVMFreeTestGID(t)
	t.Logf("6FGE_CLEANUP_GROUP name=%s gid=%d", conflictBinding.UnixName, conflictGID)
	if _, err := helperClient.Call(ctx, helper.ActionSMBUnixGroupAdd,
		helper.SMBUnixGroupPayload{Name: conflictBinding.UnixName, GID: conflictGID}); err != nil {
		t.Fatalf("inject a real Unix group name/GID conflict through nas-helper: %v", err)
	}
	conflictPassword := fmt.Sprintf("6fge-%x-Conflict!", uint64(time.Now().UnixNano()))
	conflictBody := fmt.Sprintf(`{"password":%q}`, conflictPassword)
	conflictTicket := coreReauthTicket(t, h, cookies, api.ReauthOpSMBCredentialSupply, conflictAccount.UID, conflictBody)
	conflictResponse := doCoreReauth(t, h, http.MethodPost,
		"/api/v1/identity/accounts/"+conflictAccount.UID+"/smb/credential",
		conflictBody, cookies, conflictTicket)
	if conflictResponse.Code != http.StatusConflict || decodeSplitVMError(t, conflictResponse.Body.Bytes()) != errs.CodeVersionConflict {
		t.Fatalf("conflicting SMB supply = %d %s, want typed RESOURCE_VERSION_CONFLICT", conflictResponse.Code, conflictResponse.Body.String())
	}
	if strings.Contains(conflictResponse.Body.String(), conflictPassword) {
		t.Fatal("conflict response leaked the supplied password")
	}
	if _, err := user.Lookup(conflictBinding.UnixName); err == nil {
		t.Fatal("a refused identity conflict created the protocol Unix user")
	} else if _, unknown := err.(user.UnknownUserError); !unknown {
		t.Fatalf("could not observe protocol Unix user after conflict: %v", err)
	}
	if names := splitVMReadPassdb(t, ctx, helperClient, asms.mgrSMBConfigPath); containsSplitString(names, conflictBinding.UnixName) {
		t.Fatal("a refused identity conflict created a Samba passdb entry")
	}
	splitVMAssertAccountListed(t, asms.core.Handler, cookies, conflictAccount.UID, false, "")
	t.Log("refused conflict: no Unix user, no passdb entry, no gate row — typed 409 without material")

	secondName := firstName + "ok"
	account := splitVMCreateProtocolAccount(t, h, cookies, secondName)
	binding, err := identity.GetProtocolUnixBinding(ctx, asms.core.db, account.UID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("6FGE_CLEANUP_ACCOUNT unixName=%s unixUID=%d unixGID=%d", binding.UnixName, binding.UnixUID, binding.UnixGID)
	for _, id := range []int64{binding.UnixUID, binding.UnixGID} {
		value := strconv.FormatInt(id, 10)
		if _, err := user.LookupId(value); err == nil {
			t.Fatalf("allocated protocol ID %d already belongs to a host user", id)
		} else if _, unknown := err.(user.UnknownUserIdError); !unknown {
			t.Fatalf("could not observe protocol UID %d: %v", id, err)
		}
		if _, err := user.LookupGroupId(value); err == nil {
			t.Fatalf("allocated protocol ID %d already belongs to a host group", id)
		} else if _, unknown := err.(user.UnknownGroupIdError); !unknown {
			t.Fatalf("could not observe protocol GID %d: %v", id, err)
		}
	}
	password := fmt.Sprintf("6fge-%x-Supply!", uint64(time.Now().UnixNano()))
	supplyBody := fmt.Sprintf(`{"password":%q}`, password)
	supplyTicket := coreReauthTicket(t, h, cookies, api.ReauthOpSMBCredentialSupply, account.UID, supplyBody)
	supplyResponse := doCoreReauth(t, h, http.MethodPost,
		"/api/v1/identity/accounts/"+account.UID+"/smb/credential",
		supplyBody, cookies, supplyTicket)
	if supplyResponse.Code != http.StatusOK {
		t.Fatalf("fresh SMB supply = %d %s", supplyResponse.Code, supplyResponse.Body.String())
	}
	var supply api.SMBAccountEffectView
	if err := json.Unmarshal(supplyResponse.Body.Bytes(), &supply); err != nil {
		t.Fatal(err)
	}
	if supply.Operation != "SUPPLY" || supply.Outcome != "SUCCEEDED" || supply.SupplyOutcome != "SUCCEEDED" || supply.ConfigurationOutcome != "SUCCEEDED" {
		t.Fatalf("fresh API supply receipt = %+v, want SUPPLY and both host/configuration stages SUCCEEDED", supply)
	}
	if strings.Contains(supplyResponse.Body.String(), password) {
		t.Fatal("fresh supply response leaked the supplied password")
	}
	if names := splitVMReadPassdb(t, ctx, helperClient, asms.mgrSMBConfigPath); !containsSplitString(names, binding.UnixName) {
		t.Fatal("helper readback did not observe the fresh Samba passdb account")
	}
	createdUser, err := user.Lookup(binding.UnixName)
	if err != nil || createdUser.Uid != strconv.FormatInt(binding.UnixUID, 10) || createdUser.Gid != strconv.FormatInt(binding.UnixGID, 10) {
		t.Fatalf("Unix account readback = %+v err=%v, want the persisted UID/GID binding", createdUser, err)
	}
	splitVMAssertAccountListed(t, h, cookies, account.UID, true, "established")
	t.Logf("fresh supply via the two-process ejection channel settled: gate=established generation=%d", supply.Generation)

	resetPassword := fmt.Sprintf("6fge-%x-Reset!", uint64(time.Now().UnixNano()))
	resetBody := fmt.Sprintf(`{"password":%q}`, resetPassword)
	resetTicket := coreReauthTicket(t, h, cookies, api.ReauthOpSMBCredentialSupply, account.UID, resetBody)
	resetResponse := doCoreReauth(t, h, http.MethodPost,
		"/api/v1/identity/accounts/"+account.UID+"/smb/credential",
		resetBody, cookies, resetTicket)
	if resetResponse.Code != http.StatusOK {
		t.Fatalf("SMB password reset = %d %s", resetResponse.Code, resetResponse.Body.String())
	}
	var reset api.SMBAccountEffectView
	if err := json.Unmarshal(resetResponse.Body.Bytes(), &reset); err != nil {
		t.Fatal(err)
	}
	if reset.Operation != "RESET" || reset.Outcome != "SUCCEEDED" || reset.SupplyOutcome != "SUCCEEDED" || reset.ConfigurationOutcome != "SUCCEEDED" {
		t.Fatalf("API reset receipt = %+v, want RESET and both host/configuration stages SUCCEEDED", reset)
	}
	if strings.Contains(resetResponse.Body.String(), resetPassword) {
		t.Fatal("reset response leaked the supplied password")
	}
	if reset.Generation <= supply.Generation {
		t.Fatalf("reset generation = %d, want a later generation than supply (%d)", reset.Generation, supply.Generation)
	}
	t.Logf("6FGE_ALL: supply+reset lifecycle pinned across the two-process ejection channel (generations %d -> %d)", supply.Generation, reset.Generation)
}

// splitVMCreateProtocolAccount 走生产创建面(会话 + admin + reauth 票)。
// split 部署下 PROTOCOL 创建经出射通道向 Manager 取数字 ID 的宿主占用
// 证明(naslo-ecg1 split 形态)。
func splitVMCreateProtocolAccount(t *testing.T, h http.Handler, cookies []*http.Cookie, name string) api.PrincipalView {
	t.Helper()
	body := fmt.Sprintf(`{"type":"PROTOCOL","name":%q}`, name)
	ticket := coreReauthTicket(t, h, cookies, api.ReauthOpIdentityAccountCreate, name, body)
	response := doCoreReauth(t, h, http.MethodPost, "/api/v1/identity/accounts", body, cookies, ticket)
	if response.Code != http.StatusOK {
		t.Fatalf("create PROTOCOL account %q = %d %s", name, response.Code, response.Body.String())
	}
	var account api.PrincipalView
	if err := json.Unmarshal(response.Body.Bytes(), &account); err != nil {
		t.Fatal(err)
	}
	if account.UID == "" || account.Type != identity.TypeProtocol || account.Name != name {
		t.Fatalf("created protocol account response = %+v", account)
	}
	return account
}

// splitVMAssertAccountListed 断言统一账户视图的供给投影(smbSupplied 与
// Manager 代次门态经 gates 通道合流——视图缺列即门态缺席)。
func splitVMAssertAccountListed(t *testing.T, h http.Handler, cookies []*http.Cookie, uid string, supplied bool, gateState string) {
	t.Helper()
	response := doCore(t, h, http.MethodGet, "/api/v1/identity/accounts", "", cookies)
	if response.Code != http.StatusOK {
		t.Fatalf("list canonical identity accounts = %d %s", response.Code, response.Body.String())
	}
	var body struct {
		Accounts []api.UserAccountView `json:"accounts"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, account := range body.Accounts {
		if account.UID == uid {
			if account.Type != identity.TypeProtocol || account.SMBSupplied != supplied {
				t.Fatalf("protocol account projection = %+v, want PROTOCOL/smbSupplied=%t", account, supplied)
			}
			if account.SMBGateState != gateState {
				t.Fatalf("protocol account gate state = %q, want %q (manager ledger merged via the gates channel)", account.SMBGateState, gateState)
			}
			return
		}
	}
	t.Fatalf("canonical identity account list omitted protocol account %s", uid)
}

func decodeSplitVMError(t *testing.T, raw []byte) errs.Code {
	t.Helper()
	var body struct {
		Error struct {
			Code errs.Code `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode API error: %v: %s", err, raw)
	}
	return body.Error.Code
}

func splitVMFreeTestGID(t *testing.T) int64 {
	t.Helper()
	for gid := int64(12000); gid < 12100; gid++ {
		if _, err := user.LookupGroupId(strconv.FormatInt(gid, 10)); err == nil {
			continue
		} else if _, unknown := err.(user.UnknownGroupIdError); unknown {
			return gid
		} else {
			t.Fatalf("could not observe candidate test GID %d: %v", gid, err)
		}
	}
	t.Fatal("no free group ID in isolated VM test range 12000-12099")
	return 0
}

func splitVMReadPassdb(t *testing.T, ctx context.Context, client *helper.Client, configPath string) []string {
	t.Helper()
	raw, err := client.Call(ctx, helper.ActionSMBPasswdList, helper.SMBPasswdListPayload{ConfigPath: configPath})
	if err != nil {
		t.Fatalf("read SMB passdb through nas-helper: %v", err)
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		t.Fatalf("decode SMB passdb helper readback: %v", err)
	}
	return names
}

func containsSplitString(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}
VMLEGS_EOF
# contentCoreBuildForVM 是测试文件对 buildForTest 的间接调用点:测试文件
# 在包内可见 buildForTest(配额闸拆线缝),上面以包装名引用以免与包内既有
# 测试助手冲突。此包装定义随注入文件一同写入。
cat >> "$snapshot/internal/contentcore/zz_protocol_account_split_vm_test.go" <<'VMLEGS2_EOF'

// contentCoreBuildForVM 把包内 buildForTest 包装成注入测试的装配入口
// (配额闸拆线缝与 nasd newAssemblyForTest 同款)。
func contentCoreBuildForVM(t *testing.T, dataDir, managerURL, token string) (*Assembly, error) {
	return buildForTest(t, AssemblyConfig{
		DataDir: dataDir,
		Version: "test-core",
		Manager: &ManagerProxyWiring{BaseURL: mustParseURL(t, managerURL), Token: token},
	})
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		t.Fatalf("parse manager base URL %q: %v", raw, err)
	}
	return u
}
VMLEGS2_EOF
cp -f "$snapshot/internal/contentcore/zz_protocol_account_split_vm_test.go" "$vm_dir/build/zz_protocol_account_split_vm_test.go.archive"
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o "$test_bin" ./internal/contentcore/ ) \
  || { echo "测试二进制编译失败,停"; exit 2; }
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o "$helper_bin" ./cmd/nas-helper ) \
  || { echo "helper 二进制编译失败,停"; exit 2; }
sha256sum "$test_bin" "$helper_bin"

echo "-- prepare isolated paths and upload --"
./vm exec "$node" "sudo install -d -m 0700 /var/lib/naslo-smb '$data_root'"
prepared=1
scp -q "${SSH_OPTS[@]}" "$test_bin" "$NAS_LAB_SSH_USER@$(node_ip "$node"):$remote_test"
scp -q "${SSH_OPTS[@]}" "$helper_bin" "$NAS_LAB_SSH_USER@$(node_ip "$node"):$remote_helper"
uploaded=1
./vm exec "$node" "sudo chmod 0755 '$remote_test' '$remote_helper'"
host_test_sha="$(sha256sum "$test_bin" | awk '{print $1}')"
host_helper_sha="$(sha256sum "$helper_bin" | awk '{print $1}')"
remote_sha="$(./vm exec "$node" "sha256sum '$remote_test' '$remote_helper'")"
remote_test_sha="$(awk -v p="$remote_test" '$2 == p { print $1 }' <<<"$remote_sha")"
remote_helper_sha="$(awk -v p="$remote_helper" '$2 == p { print $1 }' <<<"$remote_sha")"
[[ "$remote_test_sha" == "$host_test_sha" && "$remote_helper_sha" == "$host_helper_sha" ]] \
  || die "uploaded binary checksum mismatch: test=$remote_test_sha/$host_test_sha helper=$remote_helper_sha/$host_helper_sha"
echo "uploaded sha256 verified: test=$remote_test_sha helper=$remote_helper_sha"

echo "-- start an isolated production helper process --"
helper_started=1
./vm exec "$node" "sudo systemd-run --quiet --collect --unit='$unit' --property=Type=simple --property=User=root --property=Group=root '$remote_helper' -socket /run/naslo/helper.sock -allow-uid 0 -smb-config-root '$data_root'"
ready=0
for _ in $(seq 1 30); do
  if ./vm exec "$node" 'sudo test -S /run/naslo/helper.sock' >/dev/null 2>&1; then ready=1; break; fi
  sleep 1
done
[ "$ready" -eq 1 ] || die "isolated nas-helper socket did not appear"
./vm exec "$node" "sudo systemctl is-active '$unit.service'"

echo "-- run split two-process supply lifecycle acceptance --"
set +e
./vm exec "$node" "sudo env NASLO_PROTOCOL_ACCOUNT_SPLIT_VM=1 NASLO_PROTOCOL_ACCOUNT_VM_DATA_ROOT='$data_root' '$remote_test' -test.run '^TestProtocolAccountSplitSupplyVM$' -test.v -test.timeout 300s" 2>&1 | tee "$test_log"
run_rc="${PIPESTATUS[0]}"
set -e
echo "go-test-exit=$run_rc"
if [ "$run_rc" -ne 0 ]; then verdict=FAIL; fi
grep -q -- '--- PASS: TestProtocolAccountSplitSupplyVM' "$test_log" || verdict=FAIL
# 显式 skip 在本场景=FAIL(前置缺席显式登记,不是静默绿)。
if grep -q -- '--- SKIP:' "$test_log"; then
  echo "  skip 检查: 检出 --- SKIP(skip 在本场景=FAIL)"
  grep -- '--- SKIP:' "$test_log" | sed 's/^/    /'
  verdict=FAIL
fi

echo "test-log=$test_log"
[ "$verdict" = PASS ] || exit 1