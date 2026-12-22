#!/usr/bin/env bash
# naslo-4fbu VM 验收：Storage 授权必须同步到真实 SMB 数据面。
# 用法：tests/vm/scenarios/storage-grants-smb-vertical.sh [nas-a]
#
# naslo-pdfy 两进程重锚(2026-10-23):该面在两进程形态拆为 Core 授权行/派生
# 投影(contentcore/servicecredentials.go 的 service sharing 子树——派生单点:
# USER 臂 admin 无条件发射 + storage.EffectiveStorageRW;PROTOCOL 臂按供给
# 事实)与 Manager SMB 面(managercore/sharingwiring_smb.go:渲染输入 = Core
# folder 事实 × Core 协议授权行通道 × Manager 台账)。VM 腿按两进程装配重
# 设计:同一测试进程内装配真 managercore.Build + 真 contentcore.Build(两块
# 独立 sqlite 库,授权行派生读面经 loopback HTTP + 服务令牌通道),被测编排:
#
#	身份导入(域 ImportExternalUser,宿主 useradd 真账号)
#	  → 目录资源登记 + 共享 folder(Core 生产 API)
#	  → SMB binding 挂接(Manager 面经 Core 同源代理;首落盘 = provably-
#	    dead 三态如实,域事实不回滚)
#	  → 隔离 smbd 经生产控制面起停(smb.Control,spec 与 Manager 装配同源)
#	  → Storage 授权写/撤(Core 生产 API:/api/v1/roots/{uid}/grants)→
#	    幂等 enable 驱动 Manager 重渲染 → smb.conf valid users 逐字读回
#	  → 真 SMB3 smbclient 逐主体读写/拒绝(NT_STATUS_ACCESS_DENIED)+
#	    Files 侧 EffectiveStorageRW 双向核验
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# 跨检出运行(单 lab 绑定主检出,同 smb-vertical/disk-init 先例):lab 属于
# 持有它的 tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/storage-grants-smb-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"
exec > >(tee -a "$log") 2>&1

export NAS_LAB_NODES="$node"
source "$vm_dir/scripts/lib.sh"
cd "$vm_dir"
is_lab_node "$node" || die "节点名称无效：$node"
# Keep lib.sh helpers and any child ./vm command scoped to this single node, even
# when the caller's shell has a broader NAS_LAB_NODES value.
NAS_LAB_NODES="$node"
_CFG_NODES="$node"
read -ra NODES <<<"$node"

was_down=0
node_started=0
uploaded=0
helper_started=0
run_id="$(date +%Y%m%d%H%M%S)"
test_bin="$vm_dir/build/storage-grants-smb-acceptance.test"
helper_bin="$vm_dir/build/nas-helper-sgs-$run_id"
remote_bin="/tmp/naslo-storage-grants-smb-acceptance.test"
remote_helper="/tmp/naslo-helper-sgs-$run_id"
remote_root="/var/lib/naslo-smb/naslo-4fbu-$(date +%Y%m%d%H%M%S)"  # naslo-b26o: root 属主实例树下的隔离沙箱

cleanup() {
  local rc=$?
  local cleanup_rc=0
  trap - EXIT
  set +e
  if [ "$uploaded" -eq 1 ]; then
    ./vm exec "$node" "rm -f $remote_bin" || true
  fi
  if [ "$helper_started" -eq 1 ]; then
    ./vm exec "$node" "sudo systemctl stop '$helper_unit' 2>/dev/null; sudo systemctl reset-failed '$helper_unit' 2>/dev/null; rm -f $remote_helper" || true
  fi
  ./vm exec "$node" "sudo rm -rf '$remote_root' /run/naslo; sudo rmdir /var/lib/naslo-smb 2>/dev/null || true" >/dev/null 2>&1 || true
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

echo "== scenario storage-grants-smb-vertical (naslo-4fbu, 两进程重锚 naslo-pdfy), node: $node =="
echo "log: $log"

echo "-- VM host preflight: ./vm check --"
if ./vm check; then
  :
else
  check_rc=$?
  echo "BLOCKED: ./vm check exited $check_rc; no VM lifecycle command was run"
  exit "$check_rc"
fi

echo "-- current VM and image state --"
status="$(./vm status)"
printf '%s\n' "$status"
./vm image-status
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
  ./vm image-status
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

echo "-- wait for $node SSH and role readiness --"
wait_node "$node" || die "$node did not become ready within ${NODE_WAIT_TIMEOUT}s"
verify_node_identity "after start"

echo "-- isolated host preflight --"
./vm exec "$node" 'test -x /usr/sbin/smbd && test -x /usr/bin/smbpasswd && test -x /usr/bin/pdbedit && test -x /usr/bin/smbclient && test -x /usr/bin/testparm && echo 4FBU_TOOLS=present'
./vm exec "$node" 'for u in contentd.service nas-manager.service nas-helper.service; do systemctl is-active "$u" >/dev/null 2>&1 && { echo "4FBU_UNIT_ACTIVE=$u"; exit 1; } || true; done; test ! -e /run/naslo && echo 4FBU_NASLO_STATE=absent'

echo "-- build static two-process acceptance binary + helper (HEAD 快照 + 注入测试) --"
helper_unit="naslo-sgs-helper-$run_id"
snapshot="$vm_dir/build/storage-grants-src-$run_id"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
cat > "$snapshot/internal/contentcore/zz_storage_grants_smb_vm_test.go" <<'VMLEGS_EOF'
package contentcore

// zz_storage_grants_smb_vm_test.go — naslo-4fbu VM 腿的注入测试(naslo-pdfy
// 两进程重锚;由 tests/vm/scenarios/storage-grants-smb-vertical.sh 构建期
// 写入 HEAD 快照的 internal/contentcore/;本文件不进仓库,运行副本与逐字
// 日志归档 tests/vm/build/)。
//
// 被测链(两进程装配;真 contentcore 装配 + 真 managercore 装配 + 真 smbd
// 数据面,两块独立 sqlite 库,授权行派生经 loopback HTTP + 服务令牌通道):
//
//	Storage 授权行(Core 库;生产 API /api/v1/roots/{uid}/grants 写/撤)
//	  → 派生单点(Core service sharing 子树 protocolAccessRows:
//	    USER 臂 admin 无条件发射 + EffectiveStorageRW;账号形状门)
//	  → Manager SMB 渲染输入(renderInputSMB:Core folder 事实 × 授权行
//	    通道 × Manager 台账;经 Core 同源代理驱动的挂接/启停动词)
//	  → 真 smb.conf valid users 逐字读回 + 真 SMB3 smbclient 逐主体
//	    读写/拒绝 + Files 侧 EffectiveStorageRW 双向核验。
//
// 断言逐字同 nasd 时代(TestStorageGrantSMBDataPlaneVM):valid users 精确
// 集合、拒绝腿 NT_STATUS_ACCESS_DENIED + 盘面零文件、撤权后既有授权写保
// 留。装配次序纪律同 zz_protocol_account_split_vm_test.go(命令类注册并
// 集先于任一 Build;managercore 先 Seal,contentcore 后 Build)。

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/managercore"
	"naslo/internal/providers/restic"
	"naslo/internal/providers/smb"
)

// sgsWorld 是两进程竖切的一份组合。
type sgsWorld struct {
	core  *Assembly
	mgr   *managercore.Assembly
	ctl   *smb.Control
	spec  smb.Spec
	mgrLn net.Listener
}

func sgsAssemble(t *testing.T, dataRoot string) *sgsWorld {
	t.Helper()
	if os.Getenv("NASLO_STORAGE_GRANTS_SMB_VM") != "1" {
		t.Skip("requires explicit VM acceptance opt-in: NASLO_STORAGE_GRANTS_SMB_VM=1")
	}
	if os.Geteuid() != 0 {
		t.Skip("the VM leg needs root to create disposable OS/Samba accounts and run isolated smbd")
	}
	for _, c := range []string{smb.ClassTestparm, smb.ClassReload, smb.ClassDaemon, smb.ClassStatus, smb.ClassShutdown} {
		if _, ok := executil.Lookup(c); !ok {
			t.Fatalf("smb command class %q is not registered on this host: the vertical chain needs real tooling", c)
		}
	}
	mgrDir := filepath.Join(dataRoot, "manager")
	coreDir := filepath.Join(dataRoot, "core")
	for _, d := range []string{mgrDir, coreDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatalf("prepare %s: %v", d, err)
		}
	}
	token := "sgs-vm-" + fmt.Sprintf("%d", time.Now().UnixNano())

	// 命令类注册并集先于任一 Build(单进程双组合根;详见
	// zz_protocol_account_split_vm_test.go 的次序纪律)。
	if resticBin, err := exec.LookPath("restic"); err == nil {
		restic.RegisterClasses(resticBin)
	}
	coreLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve core listener: %v", err)
	}
	coreURL := "http://" + coreLn.Addr().String()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free smb port: %v", err)
	}
	smbPort := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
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
	mux := http.NewServeMux()
	mux.Handle("/", mgr.Handler)
	mgrSrv := &http.Server{Handler: mux}
	mgrLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("serve manager: %v", err)
	}
	go func() { _ = mgrSrv.Serve(mgrLn) }()
	t.Cleanup(func() { _ = mgrSrv.Close() })
	base, err := url.Parse("http://" + mgrLn.Addr().String())
	if err != nil {
		t.Fatalf("parse manager base URL: %v", err)
	}
	core, err := buildForTest(t, AssemblyConfig{
		DataDir: coreDir,
		Version: "test-core",
		Manager: &ManagerProxyWiring{BaseURL: base, Token: token},
	})
	if err != nil {
		t.Fatalf("contentcore.Build: %v", err)
	}
	t.Cleanup(func() { _ = core.Close() })
	coreSrv := &http.Server{Handler: core.Handler}
	go func() { _ = coreSrv.Serve(coreLn) }()
	t.Cleanup(func() { _ = coreSrv.Close() })
	return &sgsWorld{
		core: core, mgr: mgr,
		ctl: smb.NewControl(),
		spec: smb.Spec{
			Address: "127.0.0.1", Port: smbPort,
			ConfigPath: filepath.Join(dataRoot, "smb.conf"),
			LogBase:    filepath.Join(dataRoot, "log"),
		},
		mgrLn: mgrLn,
	}
}

// sgsImportHostUser 建一次性宿主账号(useradd 真账号)并经身份域导入
// (ImportExternalUser 写前重观察——导入锚定在当下观察)。清理 userdel
// 并读回核验(缺席是 UnknownUserError 才算收口)。
func sgsImportHostUser(t *testing.T, ctx context.Context, core *Assembly, role, useradd, userdel string) identity.Principal {
	t.Helper()
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatalf("generate a disposable host user name: %v", err)
	}
	name := "naslo-sg-" + hex.EncodeToString(suffix[:])
	out, err := exec.Command(useradd, "--no-create-home", "--shell", "/usr/sbin/nologin", name).CombinedOutput()
	if err != nil {
		t.Fatalf("useradd %s: %v: %s", name, err, out)
	}
	t.Cleanup(func() {
		out, err := exec.Command(userdel, name).CombinedOutput()
		if err != nil {
			t.Errorf("cleanup userdel %s: %v: %s", name, err, out)
			return
		}
		if _, err := user.Lookup(name); err == nil {
			t.Errorf("cleanup readback: OS user %s still exists after userdel", name)
		} else {
			var missing user.UnknownUserError
			if !errors.As(err, &missing) {
				t.Errorf("cleanup readback for OS user %s is uncertain: %v", name, err)
			}
		}
	})

	p, err := identity.ImportExternalUser(ctx, core.db, identity.PasswdFileSource{}, name, role)
	if err != nil {
		t.Fatalf("import observed host user %s through identity domain: %v", name, err)
	}
	if p.Name != name || p.Source != identity.SourceLinuxLocal || p.Type != identity.TypeUser || p.State != identity.StateActive {
		t.Fatalf("imported identity = %+v, want active LINUX_LOCAL user %s", p, name)
	}
	t.Logf("identity imported from passwd observation: name=%s uid=%s role=%s", p.Name, p.UID, role)
	return p
}

// sgsProvisionSMBAccount 供 passdb 账号(smbpasswd -c <managed config>)+
// pdbedit 读回核验;返回 smbclient 认证文件路径(0600)。
func sgsProvisionSMBAccount(t *testing.T, configPath, username, smbpasswd, pdbedit string) string {
	t.Helper()
	var secret [18]byte
	if _, err := rand.Read(secret[:]); err != nil {
		t.Fatalf("generate temporary SMB credential: %v", err)
	}
	password := "sgvm-" + hex.EncodeToString(secret[:])
	cmd := exec.Command(smbpasswd, "-c", configPath, "-a", "-s", username)
	cmd.Stdin = strings.NewReader(password + "\n" + password + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("smbpasswd provision for %s: %v: %s", username, err, out)
	}
	listed, err := sgsPassdbContains(pdbedit, configPath, username)
	if err != nil {
		t.Fatalf("pdbedit readback for %s: %v", username, err)
	}
	if !listed {
		t.Fatalf("pdbedit readback does not contain provisioned SMB account %s", username)
	}
	authDir := t.TempDir()
	authPath := filepath.Join(authDir, "smbclient.auth")
	if err := os.WriteFile(authPath, []byte(fmt.Sprintf("username = %s\npassword = %s\n", username, password)), 0o600); err != nil {
		t.Fatalf("write temporary smbclient auth file: %v", err)
	}
	t.Logf("SMB account provisioned and enumerated: user=%s passdb=present auth_mode=0600", username)
	return authPath
}

func sgsPassdbContains(pdbedit, configPath, username string) (bool, error) {
	out, err := exec.Command(pdbedit, "-L", "--configfile="+configPath).CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("pdbedit -L: %w: %s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, username+":") || strings.HasPrefix(line, username+" ") || line == username {
			return true, nil
		}
	}
	return false, nil
}

// sgsAssertValidUsers 读回受管 smb.conf 的 valid users 行,与期望集合精确
// 相等(排序后逐字;派生单点在 Core,渲染在 Manager——两侧合一的事实)。
func sgsAssertValidUsers(t *testing.T, configPath string, expected []string) {
	t.Helper()
	body, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read rendered SMB configuration: %v", err)
	}
	var got []string
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(line), "valid users") {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) != 2 {
				t.Fatalf("malformed valid users directive: %q", line)
			}
			got = strings.Fields(strings.TrimSpace(parts[1]))
			break
		}
	}
	sort.Strings(got)
	want := append([]string(nil), expected...)
	sort.Strings(want)
	if len(got) != len(want) {
		t.Fatalf("rendered valid users = %v, want exactly %v:\n%s", got, want, body)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rendered valid users = %v, want exactly %v:\n%s", got, want, body)
		}
	}
	t.Logf("SMB configuration readback: valid users=%s", strings.Join(got, " "))
}

func sgsReadWrite(t *testing.T, ctx context.Context, smbclient string, port int, share, shareDir, username, authPath, label string) {
	t.Helper()
	payload := []byte("Storage SMB payload: " + label + "\n")
	localDir := t.TempDir()
	localSource := filepath.Join(localDir, label+".txt")
	localReadback := filepath.Join(localDir, label+"-readback.txt")
	remoteName := label + ".txt"
	if err := os.WriteFile(localSource, payload, 0o600); err != nil {
		t.Fatalf("write smbclient source for %s: %v", label, err)
	}
	commands := fmt.Sprintf("put %s %s; get %s %s", localSource, remoteName, remoteName, localReadback)
	out, err := sgsSmbClient(ctx, smbclient, port, share, authPath, commands)
	if err != nil {
		t.Fatalf("SMB read/write %s as %s: %v\n%s", label, username, err, out)
	}
	got, err := os.ReadFile(localReadback)
	if err != nil {
		t.Fatalf("read smbclient download %s: %v\n%s", label, err, out)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("SMB readback %s = %q, want %q\n%s", label, got, payload, out)
	}
	stored, err := os.ReadFile(filepath.Join(shareDir, remoteName))
	if err != nil || !bytes.Equal(stored, payload) {
		t.Fatalf("host readback %s = %q (%v), want %q", label, stored, err, payload)
	}
	t.Logf("SMB3 read/write/readback PASS: user=%s file=%s output:\n%s", username, remoteName, strings.TrimSpace(string(out)))
}

func sgsDeny(t *testing.T, ctx context.Context, smbclient string, port int, share, shareDir, username, authPath, label string) {
	t.Helper()
	localSource := filepath.Join(t.TempDir(), "denied-source.txt")
	if err := os.WriteFile(localSource, []byte("must not be written\n"), 0o600); err != nil {
		t.Fatalf("write source for denied SMB upload: %v", err)
	}
	localReadback := filepath.Join(t.TempDir(), "denied-readback.txt")
	commands := []string{"ls", "get seed.txt " + localReadback, "put " + localSource + " " + label + ".txt"}
	for _, command := range commands {
		out, err := sgsSmbClient(ctx, smbclient, port, share, authPath, command)
		if err == nil || !strings.Contains(out, "NT_STATUS_ACCESS_DENIED") {
			t.Fatalf("SMB %s as ungranted user %s: err=%v, expected NT_STATUS_ACCESS_DENIED\n%s", command, username, err, out)
		}
		t.Logf("SMB denial PASS: user=%s operation=%q proof=NT_STATUS_ACCESS_DENIED", username, command)
	}
	if _, err := os.Stat(filepath.Join(shareDir, label+".txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("denied SMB upload must leave no file for %s, stat err = %v", username, err)
	}
}

func sgsReadFile(t *testing.T, ctx context.Context, smbclient string, port int, share, username, authPath, remoteName string, expected []byte) {
	t.Helper()
	localReadback := filepath.Join(t.TempDir(), "post-revoke-readback.txt")
	out, err := sgsSmbClient(ctx, smbclient, port, share, authPath, "get "+remoteName+" "+localReadback)
	if err != nil {
		t.Fatalf("SMB readback after revoke as %s for %s: %v\n%s", username, remoteName, err, out)
	}
	got, err := os.ReadFile(localReadback)
	if err != nil {
		t.Fatalf("read SMB download after revoke %s: %v\n%s", remoteName, err, out)
	}
	if !bytes.Equal(got, expected) {
		t.Fatalf("SMB readback after revoke %s = %q, want %q\n%s", remoteName, got, expected, out)
	}
	t.Logf("post-revoke SMB client readback PASS: user=%s file=%s bytes=%d", username, remoteName, len(got))
}

func sgsSmbClient(ctx context.Context, smbclient string, port int, share, authPath, commands string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, smbclient,
		"//127.0.0.1/"+share,
		"-p", fmt.Sprint(port),
		"-A", authPath,
		"-m", "SMB3",
		"-c", commands,
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func sgsVerifyFile(t *testing.T, path string, expected []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("post-revoke readback of existing authorized write %s: %v", path, err)
	}
	if !bytes.Equal(got, expected) {
		t.Fatalf("post-revoke data readback %s = %q, want %q", path, got, expected)
	}
	t.Logf("post-revoke data readback PASS: %s bytes=%d", filepath.Base(path), len(got))
}

// TestStorageGrantSMBDataPlaneVM 是 Storage 授权 → 真实 SMB 数据面的两进
// 程竖切主体(naslo-4fbu 语义,naslo-pdfy 重锚)。
func TestStorageGrantSMBDataPlaneVM(t *testing.T) {
	dataRoot := filepath.Clean(os.Getenv("NASLO_STORAGE_GRANTS_SMB_VM_ROOT"))
	if !strings.HasPrefix(dataRoot, "/var/lib/naslo-smb/") || dataRoot == "/var/lib/naslo-smb" {
		t.Fatalf("VM data root must be an isolated child of /var/lib/naslo-smb (naslo-b26o root-owned instance tree), got %q", dataRoot)
	}
	if st, err := os.Stat(dataRoot); err != nil || !st.IsDir() {
		t.Fatalf("VM data root must be prepared by the scenario: stat=%v err=%v", st, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	w := sgsAssemble(t, dataRoot)
	h := w.core.Handler
	smbclient := sgsVMTool(t, "smbclient")
	useradd := sgsVMTool(t, "useradd")
	smbpasswd := sgsVMTool(t, "smbpasswd")
	pdbedit := sgsVMTool(t, "pdbedit")
	userdel := sgsVMTool(t, "userdel")

	cookies := coreWizard(t, w.core)

	admin := sgsImportHostUser(t, ctx, w.core, identity.RoleAdmin, useradd, userdel)
	granted := sgsImportHostUser(t, ctx, w.core, "", useradd, userdel)
	ungranted := sgsImportHostUser(t, ctx, w.core, "", useradd, userdel)

	// 目录资源登记 + 共享 folder(Core 生产 API;两进程形态的 folder 事实
	// 源——Manager 渲染输入的宿主路径 = Core 资源路径 ⊕ folder 相对路径)。
	shareDir := filepath.Join(dataRoot, "export")
	if err := os.MkdirAll(shareDir, 0o777); err != nil {
		t.Fatalf("prepare the shared export directory: %v", err)
	}
	// MkdirAll 的 mode 过 umask(root 默认 022 → 实落 0755),连接用户的
	// 创建开打会答 ACCESS_DENIED——世界可写必须是显式 chmod(chmod 不经
	// umask)。qm26 断点后此腿首次真正执行,实跑逐字证据在案。
	if err := os.Chmod(shareDir, 0o777); err != nil {
		t.Fatalf("open the shared export directory to the connecting users: %v", err)
	}
	if err := os.Chmod(dataRoot, 0o711); err != nil {
		t.Fatalf("make the temporary Storage root traversable: %v", err)
	}
	recRoot := doCore(t, h, http.MethodPost, "/api/v1/roots",
		fmt.Sprintf(`{"name":"grant-vm","path":%q}`, dataRoot), cookies)
	if recRoot.Code != http.StatusCreated {
		t.Fatalf("register root: status %d body %s", recRoot.Code, recRoot.Body.String())
	}
	var rootView api.RootView
	if err := sgsDecode(recRoot.Body.Bytes(), &rootView); err != nil {
		t.Fatal(err)
	}
	if rootView.UID == "" || !strings.HasPrefix(rootView.UID, "spc-") {
		t.Fatalf("register root view: %+v", rootView)
	}
	recFolder := doCore(t, h, http.MethodPost, "/api/v1/roots/"+rootView.UID+"/folders",
		`{"name":"grant-vm","path":"export"}`, cookies)
	if recFolder.Code != http.StatusCreated {
		t.Fatalf("create folder: status %d body %s", recFolder.Code, recFolder.Body.String())
	}
	var folderView struct {
		UID string `json:"uid"`
	}
	if err := sgsDecode(recFolder.Body.Bytes(), &folderView); err != nil || folderView.UID == "" {
		t.Fatalf("create folder view: %s (%v)", recFolder.Body.String(), err)
	}

	seed := []byte("Storage SMB grant seed\n")
	if err := os.WriteFile(filepath.Join(shareDir, "seed.txt"), seed, 0o644); err != nil {
		t.Fatalf("write the initial share file: %v", err)
	}

	// SMB binding 挂接经 Core 同源代理(生产浏览器路径)。smbd 未启动时
	// 首次 Apply 的交付腿(smbd reload)确证失败——typed 结算如实上抛且
	// 域事实(Enabled binding)不回滚,受管配置首落盘(nasd 时代首
	// Reconcile = provably-dead 的同义两进程形态)。
	bindingUID := sgsCreateBinding(t, h, cookies, folderView.UID)
	if _, err := os.Stat(w.spec.ConfigPath); err != nil {
		t.Fatalf("the first landing must keep the managed config on disk: %v", err)
	}
	sgsAssertValidUsers(t, w.spec.ConfigPath, []string{sgsBootstrapAdminName, admin.Name})
	t.Logf("initial rendered valid users = %s (bootstrap admin + imported admin; smbd down; typed settle on record)",
		strings.Join([]string{sgsBootstrapAdminName, admin.Name}, " "))

	adminAuth := sgsProvisionSMBAccount(t, w.spec.ConfigPath, admin.Name, smbpasswd, pdbedit)
	grantedAuth := sgsProvisionSMBAccount(t, w.spec.ConfigPath, granted.Name, smbpasswd, pdbedit)
	ungrantedAuth := sgsProvisionSMBAccount(t, w.spec.ConfigPath, ungranted.Name, smbpasswd, pdbedit)

	start, err := w.ctl.Start(ctx, w.spec)
	if err != nil {
		t.Fatalf("start isolated smbd: %v", err)
	}
	if start.State != smb.StateServing || start.Port.Outcome != smb.PortServing {
		t.Fatalf("SMB start receipt = %+v, want serving with a port proof", start)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer stopCancel()
		stop, err := w.ctl.Stop(stopCtx, w.spec)
		if err != nil {
			t.Errorf("stop isolated smbd: %v", err)
			return
		}
		if stop.State != smb.StateProvablyDead || stop.Port.Outcome != smb.PortRefused {
			t.Errorf("SMB stop receipt = %+v, want provably-dead with port refusal", stop)
		}
	})
	t.Logf("smbd serving at %s:%d", w.spec.Address, w.spec.Port)

	// 幂等 enable = 生产重渲染触发(域幂等收敛 + 渲染腿照常驱动):
	// 装载 + 观察全链在活 smbd 上结算 serving。
	sgsEnableBinding(t, h, cookies, folderView.UID, bindingUID)
	sgsReadWrite(t, ctx, smbclient, w.spec.Port, bindingShareName, shareDir, admin.Name, adminAuth, "admin-before-grant")
	sgsDeny(t, ctx, smbclient, w.spec.Port, bindingShareName, shareDir, ungranted.Name, ungrantedAuth, "ungranted-before-grant")
	if err := storage.AuthorizeStorageRW(ctx, w.core.db, granted.UID, rootView.UID); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("Files-side access before grant = %v, want PERMISSION_DENIED", err)
	}
	if err := storage.AuthorizeStorageRW(ctx, w.core.db, ungranted.UID, rootView.UID); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("Files-side access for ungranted user = %v, want PERMISSION_DENIED", err)
	}

	// Storage 授权写经 Core 生产面 → 幂等 enable 驱动重渲染 → 派生单点
	// (Core)的新行进 Manager 渲染输入 → valid users 精确集合。
	if code := sgsSetGrant(t, h, cookies, rootView.UID, granted.UID); code != http.StatusCreated {
		t.Fatalf("set Storage grant through the production surface = %d", code)
	}
	if err := storage.AuthorizeStorageRW(ctx, w.core.db, granted.UID, rootView.UID); err != nil {
		t.Fatalf("Files-side access after grant: %v", err)
	}
	if err := storage.AuthorizeStorageRW(ctx, w.core.db, ungranted.UID, rootView.UID); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("Files-side access for ungranted user after another user's grant = %v, want PERMISSION_DENIED", err)
	}
	sgsEnableBinding(t, h, cookies, folderView.UID, bindingUID)
	sgsAssertValidUsers(t, w.spec.ConfigPath, []string{sgsBootstrapAdminName, admin.Name, granted.Name})
	sgsReadWrite(t, ctx, smbclient, w.spec.Port, bindingShareName, shareDir, granted.Name, grantedAuth, "granted-before-revoke")
	sgsDeny(t, ctx, smbclient, w.spec.Port, bindingShareName, shareDir, ungranted.Name, ungrantedAuth, "ungranted-after-grant")
	t.Logf("Storage grant row readback: space=%s subject=%s actor=%s", rootView.UID, granted.UID, admin.UID)

	if code := sgsDeleteGrant(t, h, cookies, rootView.UID, granted.UID); code != http.StatusNoContent {
		t.Fatalf("revoke Storage grant through the production surface = %d", code)
	}
	if err := storage.AuthorizeStorageRW(ctx, w.core.db, granted.UID, rootView.UID); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("Files-side access after revoke = %v, want PERMISSION_DENIED", err)
	}
	sgsEnableBinding(t, h, cookies, folderView.UID, bindingUID)
	sgsAssertValidUsers(t, w.spec.ConfigPath, []string{sgsBootstrapAdminName, admin.Name})
	sgsDeny(t, ctx, smbclient, w.spec.Port, bindingShareName, shareDir, granted.Name, grantedAuth, "granted-after-revoke")
	sgsReadFile(t, ctx, smbclient, w.spec.Port, bindingShareName, admin.Name, adminAuth,
		"granted-before-revoke.txt", []byte("Storage SMB payload: granted-before-revoke\n"))
	if _, err := os.Stat(filepath.Join(shareDir, "granted-after-revoke.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("post-revoke SMB write must leave no file, stat err = %v", err)
	}
	sgsReadWrite(t, ctx, smbclient, w.spec.Port, bindingShareName, shareDir, admin.Name, adminAuth, "admin-after-revoke")
	t.Logf("post-revoke config and data readback verified: revoked=%s, existing grant write preserved", granted.Name)
	t.Log("4FBU_ALL: Storage grant/revoke → Core-derived rows → Manager render → real SMB3 dataplane pinned across the two-process assembly")
}

// bindingShareName 是本竖切的 share 名(binding 创建体的同一字面)。
const bindingShareName = "grant-vm-share"

// sgsBootstrapAdminName 是首装向导铸造的 bootstrap 管理员登录名
// (internal/domain/identity/auth/store.go 的首装记录:SourceLocal USER,
// 认领后 EnsureAdmin 补 ADMIN 产品角色)。naslo-qm26 通道归位后渲染输入
// 真正抵达派生单点,USER 臂对每个 ACTIVE RoleAdmin 无条件发射(§6.1 能
// 力矩阵)——bootstrap 管理员是 valid users 的合法成员。nasd 时代的断言
// 逐字搬运时没有它(旧竖切不经向导建账),本常量是断言集合的单点;产品
// 改名即红(精确集合钉的本意)。
const sgsBootstrapAdminName = "admin"

func sgsVMTool(t *testing.T, name string) string {
	t.Helper()
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/bin", "/bin"} {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return path
		}
	}
	t.Skipf("required VM command %q is absent", name)
	return ""
}

// sgsCreateBinding 经 Core 同源代理挂接 SMB binding。smbd 未启动时交付腿
// 确证失败,typed 结算如实上抛(≥400)且域事实落库——两种形态(201 或
// typed 失败)都读台账核验 Enabled 行,不猜应答。
func sgsCreateBinding(t *testing.T, h http.Handler, cookies []*http.Cookie, folderUID string) string {
	t.Helper()
	body := `{"protocol":"smb","shareName":"` + bindingShareName + `","accessSemantics":"NATIVE","config":{"guest":false,"browseable":true}}`
	rec := doCore(t, h, http.MethodPost, "/api/v1/manager/sharing/folders/"+folderUID+"/bindings", body, cookies)
	if rec.Code == http.StatusCreated {
		var doc struct {
			Binding struct {
				UID string `json:"uid"`
			} `json:"binding"`
		}
		if err := sgsDecode(rec.Body.Bytes(), &doc); err != nil || doc.Binding.UID == "" {
			t.Fatalf("create binding view: %s (%v)", rec.Body.String(), err)
		}
		t.Logf("binding create answered 201 (serving first landing): uid=%s", doc.Binding.UID)
		return doc.Binding.UID
	}
	if rec.Code < 400 {
		t.Fatalf("create binding: unexpected status %d body %s", rec.Code, rec.Body.String())
	}
	t.Logf("binding create answered the typed apply settle (%d, smbd down; body %s) — the domain fact must still be landed", rec.Code, rec.Body.String())
	uid, _ := sgsBindingUIDFromLedger(t, h, cookies, folderUID)
	return uid
}

// sgsBindingUIDFromLedger 读 Manager 台账(SMB binding 唯一在册行)。
func sgsBindingUIDFromLedger(t *testing.T, h http.Handler, cookies []*http.Cookie, folderUID string) (uid, entityVersion string) {
	t.Helper()
	rec := doCore(t, h, http.MethodGet, "/api/v1/manager/sharing/folders/"+folderUID+"/bindings", "", cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("bindings list: %d %s", rec.Code, rec.Body.String())
	}
	var doc struct {
		Bindings []struct {
			UID           string `json:"uid"`
			Protocol      string `json:"protocol"`
			Status        string `json:"status"`
			EntityVersion int64  `json:"entityVersion"`
		} `json:"bindings"`
	}
	if err := sgsDecode(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode bindings list: %v (%s)", err, rec.Body.String())
	}
	for _, b := range doc.Bindings {
		if b.Protocol == "SMB" && b.Status == "Enabled" {
			return b.UID, strconvI64toa(b.EntityVersion)
		}
	}
	t.Fatalf("no Enabled SMB binding in the manager ledger: %s", rec.Body.String())
	return "", ""
}

func sgsEnableBinding(t *testing.T, h http.Handler, cookies []*http.Cookie, folderUID, bindingUID string) {
	t.Helper()
	_, version := sgsBindingUIDFromLedger(t, h, cookies, folderUID)
	rec := sgsDoIfMatch(t, h, http.MethodPost,
		"/api/v1/manager/sharing/folders/"+folderUID+"/bindings/"+bindingUID+"/enable",
		"{}", cookies, version)
	if rec.Code != http.StatusOK {
		t.Fatalf("idempotent enable (render trigger): %d %s", rec.Code, rec.Body.String())
	}
}

func sgsSetGrant(t *testing.T, h http.Handler, cookies []*http.Cookie, spaceUID, subject string) int {
	t.Helper()
	// Core 生产路由(naslo-ujzr):授权写是 POST /api/v1/roots/{uid}/grants
	// 体携 subject(201 Created)——nasd 时代的 PUT …/grants/{subject} 词形
	// 不存在,答 405(qm26 断点后本腿首次执行,逐字证据在案)。
	rec := doCore(t, h, http.MethodPost, "/api/v1/roots/"+spaceUID+"/grants",
		fmt.Sprintf(`{"subject":%q}`, subject), cookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("set grant: %d %s", rec.Code, rec.Body.String())
	}
	return rec.Code
}

func sgsDeleteGrant(t *testing.T, h http.Handler, cookies []*http.Cookie, spaceUID, subject string) int {
	t.Helper()
	rec := doCore(t, h, http.MethodDelete, "/api/v1/roots/"+spaceUID+"/grants/"+subject, "", cookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete grant: %d %s", rec.Code, rec.Body.String())
	}
	return rec.Code
}

// sgsDoIfMatch 是 doCore 的带 If-Match 头变体(启停动词的乐观并发形状:
// If-Match 携带调用方读到的 entityVersion,缺席 428 面零接触)。
func sgsDoIfMatch(t *testing.T, h http.Handler, method, path, body string, cookies []*http.Cookie, ifMatch string) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete {
		for _, c := range cookies {
			if c.Name == api.CSRFCookieName {
				req.Header.Set(api.CSRFHeaderName, c.Value)
			}
		}
	}
	req.Header.Set("If-Match", ifMatch)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
VMLEGS_EOF
# 小包装(json/strconv)随注入文件补齐,避免与包内既有助手重名。
cat >> "$snapshot/internal/contentcore/zz_storage_grants_smb_vm_test.go" <<'VMLEGS2_EOF'

func sgsDecode(raw []byte, v any) error {
	return json.Unmarshal(raw, v)
}

func strconvI64toa(v int64) string {
	return strconv.FormatInt(v, 10)
}
VMLEGS2_EOF
cp -f "$snapshot/internal/contentcore/zz_storage_grants_smb_vm_test.go" "$vm_dir/build/zz_storage_grants_smb_vm_test.go.archive"
echo "build: CGO_ENABLED=0 go test -c ./internal/contentcore/ (注入两进程竖切测试,源已归档)"
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o "$test_bin" ./internal/contentcore/ ) \
  || { echo "测试二进制编译失败,停"; exit 2; }
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o "$helper_bin" ./cmd/nas-helper ) \
  || { echo "helper 二进制编译失败,停"; exit 2; }
host_sha="$(sha256sum "$test_bin" | awk '{print $1}')"
echo "host acceptance binary sha256=$host_sha"

SSH_OPTS=(-i "$KEYS_DIR/nas-lab" -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="${NAS_LAB_SSH_USER}@$(node_ip "$node")"
scp "${SSH_OPTS[@]}" "$test_bin" "$remote:$remote_bin"
helper_host_sha="$(sha256sum "$helper_bin" | awk '{print $1}')"
scp "${SSH_OPTS[@]}" "$helper_bin" "$remote:$remote_helper"
uploaded=1
remote_sha="$(./vm exec "$node" "sha256sum $remote_bin" | awk '{print $1}')"
if [ "$remote_sha" != "$host_sha" ]; then
  die "acceptance binary checksum mismatch: host=$host_sha VM=$remote_sha"
fi
echo "VM acceptance binary sha256 verified=$remote_sha"
./vm exec "$node" "sudo chmod 0755 $remote_helper"
remote_helper_sha="$(./vm exec "$node" "sha256sum $remote_helper" | awk '{print $1}')"
if [ "$remote_helper_sha" != "$helper_host_sha" ]; then
  die "helper binary checksum mismatch: host=$helper_host_sha VM=$remote_helper_sha"
fi
echo "VM helper binary sha256 verified=$remote_helper_sha"

echo "-- prepare isolated world root and run real SMB Storage grant/revoke acceptance --"
# 祖先链可穿越钉(sessions_vertical_test.go 同款先例:smbd 以认证 Unix 用
# 户的身份执行文件操作,该用户必须对 share 目录的每一层祖先持有 x)——
# /var/lib/naslo 与 /var/lib/naslo/smb 不能是 0700(旧 install -d -m 0700
# 会挡死一切非 root 连接用户的文件开打,NT_STATUS_ACCESS_DENIED);运行根
# 本体保持 0700,由注入测试在渲染前 chmod 0711。mkdir+chmod 显式幂等
# (install -d -m 对已存在目录不改模式,单 lab 复跑不靠上次遗留)。
./vm exec "$node" "sudo mkdir -p /var/lib/naslo-smb '$remote_root' && sudo chmod 0755 /var/lib/naslo-smb && sudo chmod 0700 '$remote_root'"
# naslo-b26o:Manager SMB 面的效果动词(建树/配置写/reload)经 nas-helper 受
# 控通道交付——场景自启一个隔离 helper(配置根 = 沙箱根,-allow-uid 0),
# /run/naslo/helper.sock 即 Managercore 装配使用的宿主级单例位。
./vm exec "$node" "sudo systemd-run --quiet --collect --unit='$helper_unit' --property=Type=simple --property=User=root --property=Group=root '$remote_helper' -socket /run/naslo/helper.sock -allow-uid 0 -smb-config-root '$remote_root'"
helper_started=1
ready=0
for _ in $(seq 1 30); do
  if ./vm exec "$node" 'sudo test -S /run/naslo/helper.sock' >/dev/null 2>&1; then ready=1; break; fi
  sleep 1
done
[ "$ready" -eq 1 ] || die "isolated nas-helper socket did not appear"
./vm exec "$node" "sudo systemctl is-active '$helper_unit'"
run_log="$vm_dir/build/storage-grants-smb-vertical-go-test-$(date +%Y%m%d-%H%M%S).log"
set +e
./vm exec "$node" "sudo env NASLO_STORAGE_GRANTS_SMB_VM=1 NASLO_STORAGE_GRANTS_SMB_VM_ROOT='$remote_root' $remote_bin -test.run '^TestStorageGrantSMBDataPlaneVM$' -test.v -test.timeout 240s" >"$run_log" 2>&1
run_rc=$?
set -e
cat "$run_log"
echo "go test exit code=$run_rc"
if [ "$run_rc" -eq 0 ] && grep -Fq -- '--- PASS: TestStorageGrantSMBDataPlaneVM' "$run_log"; then
  echo "== VERDICT: PASS (Storage grant SMB data plane across the two-process assembly, node=$node) =="
else
  echo "== VERDICT: FAIL (go test exit=$run_rc; see verbatim log $log) =="
  exit 1
fi
