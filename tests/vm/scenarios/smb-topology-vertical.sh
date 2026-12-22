#!/usr/bin/env bash
# naslo-b26o/x3ko VM 验收：SMB 部署拓扑（独立 systemd 管理域 + root 属主
# 实例树 + helper 受控效果通道 + 六目录迁出 Manager 写面）。
# 用法：tests/vm/scenarios/smb-topology-vertical.sh [nas-a]
#
# 与 provider 级竖切（smb-vertical.sh）和两进程装配竖切（storage-grants）
# 的分界：本场景验证**部署拓扑本身**——真实 install.sh 安装、真实系统单
# 元拉起真实 smbd、真实 Manager（进程内双装配）经真实部署的 nas-helper
# socket 交付全部效果动词、业务 uid 对六目录/配置的零写面（x3ko 的 E1/E2
# 攻击形状稳定失效）、旧树迁移与卸载对称。
#
# 腿：
#   1 部署事实：install.sh 实装 → 树属主（0750 root:naslo + 六目录 0700
#     root:root）+ 单元 installed/enabled/inactive（配置缺席 = 诚实缺席）
#   2 功能链（注入 Go 测试，进程内双装配连部署态 helper）：binding → 首
#     落盘（helper 内容门 + fd 锚定写）→ 单元经 svc.unit.start 拉起真
#     smbd → serving → 真账号供给（helper passdb 族）→ 真 SMB3 读写 →
#     close-share + status（helper 消息总线）→ 二代际重渲染 reload → 单元
#     restart 后凭据仍在（passdb 落 root 属主 private 目录）
#   3 安全边界（业务 uid 视角）：naslo/naslo-manager 对六目录零遍历零写、
#     对配置零写；x3ko 的 E1/E2 符号链接形状稳定失败
#   4 迁移：旧 Manager 属主树（naslo-manager 持 private/passdb.tdb）→
#     root 属主树逐字节搬迁 + 旧根摘除
#   5 卸载：默认保留实例树（凭据库纪律）+ --purge-data 清除；CLEAN 判词
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/smb-topology-vertical-$(date +%Y%m%d-%H%M%S).log"
exec > >(tee -a "$log") 2>&1

export NAS_LAB_NODES="$node"
source "$vm_dir/scripts/lib.sh"
cd "$vm_dir"
is_lab_node "$node" || die "节点名称无效：$node"
NAS_LAB_NODES="$node"
_CFG_NODES="$node"
read -ra NODES <<<"$node"

run_id="$(date +%Y%m%d%H%M%S)"
share_root="/var/lib/naslo-topo-$run_id"      # 共享数据面（中性临时根）
remote_root="/var/lib/naslo-smb/topo-$run_id" # 注入测试的 Manager 库沙箱（root 属主树下）
test_bin="$vm_dir/build/smb-topology-$run_id.test"
helper_bin="$vm_dir/build/nas-helper-topo-$run_id"
bins_dir="$vm_dir/build/topo-bins-$run_id"
snapshot="$vm_dir/build/smb-topology-src-$run_id"
uploaded=0
installed=0
legacy_seeded=0
nss_backup="/etc/nsswitch.conf.naslo-topo-$run_id.bak" # naslo-6idk 同款:宿主 nsswitch 备份

fail_leg() { echo "== LEG FAIL: $* =="; exit 1; }
pass_leg() { echo "== LEG PASS: $* =="; }

cleanup() {
  local rc=$?
  local cleanup_rc=0
  trap - EXIT
  set +e
  if [ "$uploaded" -eq 1 ]; then
    ./vm exec "$node" "rm -f /tmp/naslo-smb-topology.test" || true
  fi
  # 场景自持安装态：卸载腿未跑完（中断/失败）时兜底拆干净——测试场景
  # 对 golden 的还原义务比「默认保留凭据库」的产品纪律更硬（下一轮
  # preflight 要求 naslo 安装态完全缺席）。
  if [ "$installed" -eq 1 ]; then
    ./vm exec "$node" "sudo bash /tmp/naslo-scripts/uninstall.sh --purge-data >/dev/null 2>&1; true" || true
    ./vm exec "$node" "sudo bash -c 'for u in \$(getent passwd | cut -d: -f1 | grep -E \"^naslo-topo\"); do userdel \"\$u\" 2>/dev/null || true; done; userdel naslo-manager 2>/dev/null; userdel naslo 2>/dev/null; groupdel naslo 2>/dev/null; true'" || true
    ./vm exec "$node" "sudo rm -rf /var/lib/naslo-smb /var/lib/naslo-content /var/lib/naslo-manager /etc/naslo /run/naslo /tmp/naslo-scripts /tmp/naslo-topo-bins" || true
    ./vm exec "$node" "sudo systemctl daemon-reload 2>/dev/null; true" || true
  fi
  ./vm exec "$node" "sudo rm -rf '$share_root' '$remote_root' /run/naslo" >/dev/null 2>&1 || true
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

echo "== scenario smb-topology-vertical (naslo-b26o/x3ko), node: $node =="
echo "log: $log"

echo "-- VM host preflight: ./vm check --"
if ./vm check; then :; else
  check_rc=$?
  echo "BLOCKED: ./vm check exited $check_rc; no VM lifecycle command was run"
  exit "$check_rc"
fi

status="$(./vm status)"
printf '%s\n' "$status"
./vm image-status
state_line="$(awk -v n="$node" '$1 == n { print; exit }' <<<"$status")"
[ -n "$state_line" ] || die "./vm status did not report requested node $node"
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
verify_node_identity "before start"

graceful_stop_started_node() {
  local state shutdown_rc=0 waited=0 stop_timeout="${NODE_STOP_TIMEOUT:-120}"
  state="$(domain_state "$node")"
  if [ "$state" = "shut off" ]; then echo "$node is already shut off"; return 0; fi
  if [ "$state" != "running" ]; then
    echo "UNCERTAIN: cannot observe $node state before cleanup (state=$state)"; return 1
  fi
  if vsh shutdown "$(dom_of "$node")"; then echo "ACPI shutdown requested for $node"; else
    shutdown_rc=$?; echo "ACPI shutdown request exited $shutdown_rc; observing state without force"
  fi
  while [ "$waited" -lt "$stop_timeout" ]; do
    state="$(domain_state "$node")"
    if [ "$state" = "shut off" ]; then mark_stop "$node" graceful; echo "$node reached shut off after ACPI shutdown"; return 0; fi
    if [ "$state" != "running" ]; then echo "UNCERTAIN: $node state changed to '$state'"; return 1; fi
    sleep 3; waited=$((waited + 3))
  done
  echo "UNCERTAIN: $node did not reach shut off within ${stop_timeout}s (state=$state)"; return 1
}

if [ "$was_down" -eq 1 ]; then
  runtime_profile="$(cat "$RUNTIME_DIR/$node/profile" 2>/dev/null || true)"
  [ -n "$runtime_profile" ] || die "$node has no runtime profile record; refusing to infer a profile"
  if [ "${NAS_LAB_MEM_OVERRIDE:-0}" = "1" ]; then die "NAS_LAB_MEM_OVERRIDE=1 is forbidden for this scenario"; fi
  load_profile "$runtime_profile"
  [ "${NODES[*]}" = "$node" ] || die "memory preflight is not scoped to $node: ${NODES[*]}"
  echo "-- memory preflight using recorded profile=$runtime_profile (RAM=${NAS_LAB_MEM_MIB}MiB, nodes=${NODES[*]}) --"
  mem_guard
  node_started=1
  ./vm start "$node"
else
  echo "node already running: skipping start and preserving its power state"
fi

wait_node "$node" || die "$node did not become ready within ${NODE_WAIT_TIMEOUT}s"
verify_node_identity "after start"

echo "-- isolated host preflight: real Samba tooling + no prior naslo install --"
./vm exec "$node" 'for t in /usr/sbin/smbd /usr/bin/smbcontrol /usr/bin/smbstatus /usr/bin/smbpasswd /usr/bin/pdbedit /usr/bin/smbclient /usr/bin/testparm; do test -x "$t" || { echo "TOPO_TOOL_MISSING=$t"; exit 1; }; done; echo TOPO_TOOLS=present'
./vm exec "$node" 'test -x /usr/sbin/runuser || { echo "TOPO_RUNUSER_MISSING"; exit 1; }; echo TOPO_RUNUSER=/usr/sbin/runuser'
./vm exec "$node" 'ss -ltn 2>/dev/null | grep -q ":445 " && { echo "TOPO_PORT445_BUSY"; exit 1; }; echo TOPO_PORT445=free'
./vm exec "$node" 'for u in contentd.service nas-manager.service nas-helper.service; do systemctl is-active "$u" >/dev/null 2>&1 && { echo "TOPO_UNIT_ACTIVE=$u"; exit 1; } || true; done; test ! -e /run/naslo && test ! -e /var/lib/naslo-smb && echo TOPO_STATE=absent'
./vm exec "$node" 'getent passwd naslo >/dev/null 2>&1 && { echo "TOPO_NASLO_USER_PRESENT"; exit 1; }; echo TOPO_ACCOUNTS=absent'
./vm exec "$node" '/usr/sbin/smbd --version | tee /tmp/topo-smbd-version; grep -q "Version" /tmp/topo-smbd-version || exit 1'

echo "-- build deployment binaries from the working tree (naslo-b26o 被测形态) --"
mkdir -p "$bins_dir"
for b in contentd nas-manager nas-helper nas-recovery; do
  ( cd "$repo" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o "$bins_dir/$b" ./cmd/$b ) \
    || fail_leg "build $b from the working tree"
done
ls -la "$bins_dir"

echo "-- build the injected dual-assembly acceptance test --"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
# 工作树未提交改动是本次验收对象：把被测 Go 源同步进快照（git archive 只
# 含 HEAD；b26o 的实现尚未提交，直接用工作树覆盖快照内同路径文件）。同步
# 面 = git 相对 HEAD 的全部改动（已跟踪修改 + 未跟踪新增），自维护——新增
# 被测文件不必回来改本脚本。
changed_files="$(cd "$repo" && git diff --name-only HEAD; cd "$repo" && git ls-files --others --exclude-standard)"
synced=0
while IFS= read -r f; do
  [ -n "$f" ] || continue
  case "$f" in
    *.go|scripts/*.sh|scripts/systemd/*.service|scripts/openrc/*|scripts/runit/*) ;;
    *) continue ;; # 只同步 Go 源与部署面；其余改动不进快照
  esac
  mkdir -p "$snapshot/$(dirname "$f")"
  cp -f "$repo/$f" "$snapshot/$f" || fail_leg "sync working-tree source $f into the snapshot"
  synced=$((synced + 1))
done <<<"$changed_files"
echo "working-tree files synced into the snapshot: $synced"
cat > "$snapshot/internal/contentcore/zz_smb_topology_vm_test.go" <<'VMLEGS_EOF'
package contentcore

// zz_smb_topology_vm_test.go — naslo-b26o/x3ko VM 腿的注入测试(由
// tests/vm/scenarios/smb-topology-vertical.sh 构建期写入快照的
// internal/contentcore/;本文件不进仓库,运行副本与逐字日志归档
// tests/vm/build/)。
//
// 被测链(真实部署态 + 进程内双装配):
//
//	install.sh 实装(树属主/单元/helper 旗标由场景 shell 腿验证)
//	  → 进程内真 contentcore.Build + 真 managercore.Build(SMB 配置不覆写
//	    Root → 部署钉死的 /var/lib/naslo-smb;helper 客户端连**部署态**
//    nas-helper socket)
//	  → binding 挂接 → 首次 Reconcile:建树(helper smb.state.init)→ 配置
//    写(helper smb.config.write:内容门 + fd 锚定原子写)→ reload(helper
//    smb.reload)→ 宿主服务域收敛(svc.unit.start → systemd 拉起真 smbd)
//  → serving 三态 + 真 SMB3 读写(helper passdb 供给的真账号)
//  → close-share/status(helper 消息总线)→ 二代际重渲染 → 单元 restart
//    后凭据仍在(passdb 落 root 属主 private 目录)。
//
// 业务 uid 安全面(E1/E2)由场景 shell 腿以 runuser 执行——root 测试进程
// 内铸不出「非属主尝试」的真实语义。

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
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/managercore"
	"naslo/internal/providers/smb"
)

const (
	topoShareName = "topo-media"
)

type topoWorld struct {
	core *Assembly
	mgr  *managercore.Assembly
	spec smb.Spec
}

// topoAssemble 装配进程内双组合根(与 storage-grants/6fge 场景同款次序
// 纪律:命令类注册并集先行,managercore 先 Build 后 Seal 语义由 Build 自
// 带)。SMB 配置不覆写 Root——部署钉死的 /var/lib/naslo-smb 即被测面。
func topoAssemble(t *testing.T, mgrDir, coreDir, shareDir string) *topoWorld {
	t.Helper()
	if os.Getenv("NASLO_SMB_TOPOLOGY_VM") != "1" {
		t.Skip("requires explicit VM acceptance opt-in: NASLO_SMB_TOPOLOGY_VM=1")
	}
	if os.Geteuid() == 0 {
		t.Fatal("this leg must run as naslo-manager (the deployed helper's allow-uid pins that uid; root would be identity-refused)")
	}
	for _, c := range []string{smb.ClassTestparm, smb.ClassReload, smb.ClassStatus} {
		if _, ok := executil.Lookup(c); !ok {
			t.Fatalf("smb command class %q is not registered on this host: the chain needs real tooling", c)
		}
	}
	for _, d := range []string{mgrDir, coreDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatalf("prepare %s: %v", d, err)
		}
	}
	token := "topo-vm-" + fmt.Sprintf("%d", time.Now().UnixNano())
	coreLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve core listener: %v", err)
	}
	coreURL := "http://" + coreLn.Addr().String()
	mgr, err := managercore.Build(managercore.AssemblyConfig{
		DataDir:      mgrDir,
		Version:      "topo-manager",
		ServiceToken: token,
		CoreURL:      coreURL,
		SMB:          &managercore.SMBConfig{Address: "127.0.0.1", Port: 445},
	})
	if err != nil {
		t.Fatalf("managercore.Build: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	mux := http.NewServeMux()
	mux.Handle("/", mgr.Handler)
	mgrLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("serve manager: %v", err)
	}
	mgrSrv := &http.Server{Handler: mux}
	go func() { _ = mgrSrv.Serve(mgrLn) }()
	t.Cleanup(func() { _ = mgrSrv.Close() })
	base, err := url.Parse("http://" + mgrLn.Addr().String())
	if err != nil {
		t.Fatalf("parse manager base URL: %v", err)
	}
	core, err := buildForTest(t, AssemblyConfig{
		DataDir: coreDir,
		Version: "topo-core",
		Manager: &ManagerProxyWiring{BaseURL: base, Token: token},
	})
	if err != nil {
		t.Fatalf("contentcore.Build: %v", err)
	}
	t.Cleanup(func() { _ = core.Close() })
	coreSrv := &http.Server{Handler: core.Handler}
	go func() { _ = coreSrv.Serve(coreLn) }()
	t.Cleanup(func() { _ = coreSrv.Close() })
	return &topoWorld{
		core: core, mgr: mgr,
		spec: smb.Spec{
			Address: "127.0.0.1", Port: 445,
			ConfigPath: "/var/lib/naslo-smb/smb.conf",
			LogBase:    "/var/lib/naslo-smb/log",
		},
	}
}

func topoDecode(t *testing.T, body []byte, v any) error {
	t.Helper()
	return json.Unmarshal(body, v)
}

// topoDoIfMatch 带 If-Match 的写动词(enable 的乐观并发闸)。
func topoDoIfMatch(t *testing.T, h http.Handler, method, path, body string, cookies []*http.Cookie, ifMatch string) *httptest.ResponseRecorder {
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
	for _, c := range cookies {
		if c.Name == api.CSRFCookieName {
			req.Header.Set(api.CSRFHeaderName, c.Value)
		}
	}
	req.Header.Set("If-Match", ifMatch)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestSMBNasloTopologyVM 是拓扑竖切主体。
func TestSMBNasloTopologyVM(t *testing.T) {
	shareDir := os.Getenv("NASLO_SMB_TOPOLOGY_VM_SHARE_DIR")
	mgrDir := filepath.Join(os.Getenv("NASLO_SMB_TOPOLOGY_VM_ROOT"), "manager")
	coreDir := filepath.Join(os.Getenv("NASLO_SMB_TOPOLOGY_VM_ROOT"), "core")
	if shareDir == "" || mgrDir == "" || coreDir == "" {
		t.Fatal("NASLO_SMB_TOPOLOGY_VM_SHARE_DIR/ROOT must be set by the scenario")
	}
	if st, err := os.Stat(shareDir); err != nil || !st.IsDir() {
		t.Fatalf("share dir must be prepared by the scenario: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	w := topoAssemble(t, mgrDir, coreDir, shareDir)
	h := w.core.Handler

	// 部署态 helper socket(安装态 nas-helper 服务)即效果通道。
	helperClient := helper.NewClient("/run/naslo/helper.sock")
	typesCtx, typesCancel := context.WithTimeout(ctx, 10*time.Second)
	defer typesCancel()
	types, err := helperClient.Types(typesCtx)
	if err != nil {
		t.Fatalf("deployed helper socket: %v", err)
	}
	topoNeedAction(t, types, helper.ActionSMBStateInit)
	topoNeedAction(t, types, helper.ActionSMBConfigWrite)
	topoNeedAction(t, types, helper.ActionSMBReload)
	topoNeedAction(t, types, helper.ActionSMBShareClose)
	topoNeedAction(t, types, helper.ActionSMBStatus)
	topoNeedAction(t, types, helper.ActionSMBPasswdAdd)
	t.Log("deployed helper carries the SMB instance + passdb action families")

	// 部署树词形(安装态事实):root 0750 root:naslo,六目录 0700 root:root。
	topoAssertTreeFacts(t)

	cookies := coreWizard(t, w.core)
	admin := topoImportHostUser(t, ctx, helperClient, w.core, identity.RoleAdmin)
	_ = admin

	recRoot := doCore(t, h, http.MethodPost, "/api/v1/roots",
		fmt.Sprintf(`{"name":"topo-vm","path":%q}`, shareDir), cookies)
	if recRoot.Code != http.StatusCreated {
		t.Fatalf("register root: status %d body %s", recRoot.Code, recRoot.Body.String())
	}
	var rootView api.RootView
	if err := topoDecode(t, recRoot.Body.Bytes(), &rootView); err != nil {
		t.Fatal(err)
	}
	recFolder := doCore(t, h, http.MethodPost, "/api/v1/roots/"+rootView.UID+"/folders",
		`{"name":"topo-vm","path":"export"}`, cookies)
	if recFolder.Code != http.StatusCreated {
		t.Fatalf("create folder: status %d body %s", recFolder.Code, recFolder.Body.String())
	}
	var folderView struct{ UID string }
	if err := topoDecode(t, recFolder.Body.Bytes(), &folderView); err != nil || folderView.UID == "" {
		t.Fatalf("create folder view: %s (%v)", recFolder.Body.String(), err)
	}
	bindingUID := topoCreateBinding(t, h, cookies, folderView.UID)
	t.Logf("binding created: uid=%s folder=%s", bindingUID, folderView.UID)

	// 幂等 enable(binding 收敛触发)+ SMB 协议面收敛动词:建树→配置写
	// →reload→宿主服务域收敛。
	if _, version := topoBindingUIDFromLedger(t, h, cookies, folderView.UID); true {
		rec := topoDoIfMatch(t, h, http.MethodPost,
			"/api/v1/manager/sharing/folders/"+folderView.UID+"/bindings/"+bindingUID+"/enable",
			"{}", cookies, version)
		if rec.Code != http.StatusOK {
			t.Fatalf("idempotent enable: %d %s", rec.Code, rec.Body.String())
		}
	}

	// 受管配置落盘事实(root:naslo 0640;内容含 share 段与实例标记)。
	conf, err := os.ReadFile(w.spec.ConfigPath)
	if err != nil {
		t.Fatalf("the managed config must be on disk after the first reconcile: %v", err)
	}
	if !strings.Contains(string(conf), "["+topoShareName+"]") {
		t.Fatalf("rendered config does not carry the share section:\n%s", conf)
	}
	fi, err := os.Stat(w.spec.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o640 {
		t.Fatalf("managed config mode = %04o, want 0640 root:naslo", fi.Mode().Perm())
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || st.Uid != 0 {
		t.Fatalf("managed config owner is not root (uid=%v)", st)
	}
	backup, err := os.Stat(w.spec.ConfigPath + ".bak")
	if err == nil && backup.Mode().Perm() != 0o600 {
		t.Fatalf("config backup mode = %04o, want 0600", backup.Mode().Perm())
	}

	// 宿主服务域:单元由 Manager 的 svc.unit.start 收敛腿拉起(真实 systemd)。
	// is-active 是无需特权的只读查询(与 Manager 收敛腿同一观察词),测试
	// 进程直接执行。
	unitOut, err := exec.Command("systemctl", "is-active", "naslo-smb.service").CombinedOutput()
	if err != nil || strings.TrimSpace(string(unitOut)) != "active" {
		t.Fatalf("naslo-smb.service is-active = %q (err=%v), want active (the host service domain owns the daemon)", strings.TrimSpace(string(unitOut)), err)
	}
	t.Log("naslo-smb.service active (systemd-managed real smbd)")

	// serving 三态:收敛动词在活总线上跑完整 L1-L3 证据。
	state, status := topoReconcile(t, h, cookies)
	if state != string(smb.StateServing) {
		t.Fatalf("reconcile on the live unit: state=%s status=%s, want serving", state, status)
	}
	t.Logf("reconcile settled serving (state=%s status=%s)", state, status)

	// 真账号供给(helper passdb 族:smbpasswd 以 root 落 root 属主 private
	// 目录)→ 真 SMB3 读写。账号必须是 share 授权行内的身份(导入的
	// admin——Core 派生的 valid users 含它);授权行外账号被拒是正确安全
	// 行为,由 x3ko 安全腿覆盖,不充当功能腿。
	authPath := topoProvisionSMBAccount(t, ctx, helperClient, w.spec.ConfigPath, admin.Name)
	defer func() { _ = os.Remove(authPath) }()
	topoReadWrite(t, ctx, 445, topoShareName, filepath.Join(shareDir, "export"), admin.Name, authPath)

	// close-share + status:消息总线效果腿与只读证明腿都经 helper。
	topoDrainShare(t, ctx, helperClient, w.spec.ConfigPath, topoShareName)

	// 二代际:第二个 share 进渲染输入 → 重渲染 → reload(helper)→ smbclient
	// 枚举看到新 share(旧 share 仍在)。
	secondFolder := doCore(t, h, http.MethodPost, "/api/v1/roots/"+rootView.UID+"/folders",
		`{"name":"topo-vm-2","path":"export2"}`, cookies)
	if secondFolder.Code != http.StatusCreated {
		t.Fatalf("create second folder: status %d body %s", secondFolder.Code, secondFolder.Body.String())
	}
	var folder2 struct{ UID string }
	if err := topoDecode(t, secondFolder.Body.Bytes(), &folder2); err != nil || folder2.UID == "" {
		t.Fatalf("second folder view: %s (%v)", secondFolder.Body.String(), err)
	}
	topoCreateBindingNamed(t, h, cookies, folder2.UID, "topo-second")
	state2, status2 := topoReconcile(t, h, cookies)
	t.Logf("second generation reconcile state=%s status=%s", state2, status2)
	topoAssertShareVisible(t, ctx, 445, admin.Name, authPath, []string{topoShareName, "topo-second"})

	// 单元 restart(svc.unit.restart):凭据与配置跨重启保持(passdb 在 root
	// 属主 private 目录;配置由 Manager 基线管理)。
	restartCtx, restartCancel := context.WithTimeout(ctx, 60*time.Second)
	defer restartCancel()
	if _, err := helperClient.Call(restartCtx, helper.ActionSvcUnitRestart, helper.UnitPayload{Unit: "naslo-smb.service"}); err != nil {
		t.Fatalf("restart the host service unit through the helper: %v", err)
	}
	topoWaitServing(t, 30*time.Second)
	topoReadWrite(t, ctx, 445, topoShareName, filepath.Join(shareDir, "export"), admin.Name, authPath)
	t.Log("unit restart: credentials and shares survived (passdb persisted in the root-owned private dir)")
}

// topoNeedAction 断言部署态 helper 携带指定动作(能力陈述即边界)。
func topoNeedAction(t *testing.T, types []string, action string) {
	t.Helper()
	for _, a := range types {
		if a == action {
			return
		}
	}
	t.Fatalf("deployed helper does not carry action %q (types=%v)", action, types)
}

// topoAssertTreeFacts 核对本进程依赖的部署态读面:实例树根可遍历/组可读
// (0750 root:naslo——Manager 观察通道)。六目录 0700 root:root 的读回归
// 场景 shell 腿(naslo-manager 对它们零遍历,如实不可观察)。
func topoAssertTreeFacts(t *testing.T) {
	t.Helper()
	root := "/var/lib/naslo-smb"
	fi, err := os.Stat(root)
	if err != nil {
		t.Fatalf("stat %s: %v", root, err)
	}
	if fi.Mode().Perm() != 0o750 {
		t.Fatalf("%s mode = %04o, want 0750", root, fi.Mode().Perm())
	}
	if _, err := os.ReadDir(root); err != nil {
		t.Fatalf("the instance root must stay listable for the manager observation channel: %v", err)
	}
}

// topoImportHostUser 经部署态 helper 建一次性宿主账号(生产供给路径:
// group.add + user.add 钉死词形)并经身份域导入。测试进程以 naslo-manager
// 身份运行(部署态 helper 的 allow-uid 只收它)——userdel 清理归场景
// shell 腿(naslo-manager 无删号权)。
func topoImportHostUser(t *testing.T, ctx context.Context, helperClient *helper.Client, core *Assembly, role string) identity.Principal {
	t.Helper()
	var suffix [4]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	name := "naslo-topo-" + hex.EncodeToString(suffix[:])
	gid := int64(42000 + int(suffix[0])%200)
	if _, err := helperClient.Call(ctx, helper.ActionSMBUnixGroupAdd,
		helper.SMBUnixGroupPayload{Name: name, GID: gid}); err != nil {
		t.Fatalf("helper group add for %s: %v", name, err)
	}
	if _, err := helperClient.Call(ctx, helper.ActionSMBUnixUserAdd,
		helper.SMBUnixUserPayload{Name: name, UID: gid, GID: gid}); err != nil {
		t.Fatalf("helper user add for %s: %v", name, err)
	}
	t.Logf("TOPO_CLEANUP_ACCOUNT name=%s", name)
	p, err := identity.ImportExternalUser(ctx, core.db, identity.PasswdFileSource{}, name, role)
	if err != nil {
		t.Fatalf("import %s: %v", name, err)
	}
	t.Logf("identity imported: name=%s role=%s uid=%s", p.Name, role, p.UID)
	return p
}

// topoCreateBinding 经 Core 同源代理(/api/v1/manager/sharing)挂接 SMB
// binding。smbd 未起时首次 Apply 的结算可能是 typed settle——域事实
// (Enabled 行)不回滚,UID 从 Manager 台账读回(storage-grants 同款)。
func topoCreateBinding(t *testing.T, h http.Handler, cookies []*http.Cookie, folderUID string) string {
	t.Helper()
	return topoCreateBindingNamed(t, h, cookies, folderUID, topoShareName)
}

func topoCreateBindingNamed(t *testing.T, h http.Handler, cookies []*http.Cookie, folderUID, share string) string {
	t.Helper()
	body := fmt.Sprintf(`{"protocol":"smb","shareName":%q,"accessSemantics":"NATIVE","config":{"guest":false,"browseable":true}}`, share)
	rec := doCore(t, h, http.MethodPost, "/api/v1/manager/sharing/folders/"+folderUID+"/bindings", body, cookies)
	if rec.Code == http.StatusCreated {
		var doc struct {
			Binding struct {
				UID string `json:"uid"`
			} `json:"binding"`
		}
		if err := topoDecode(t, rec.Body.Bytes(), &doc); err != nil || doc.Binding.UID == "" {
			t.Fatalf("create binding view: %s (%v)", rec.Body.String(), err)
		}
		t.Logf("binding create answered 201: share=%s uid=%s", share, doc.Binding.UID)
		return doc.Binding.UID
	}
	if rec.Code < 400 {
		t.Fatalf("create smb binding %s: unexpected status %d body %s", share, rec.Code, rec.Body.String())
	}
	t.Logf("binding create answered the typed apply settle (%d): the domain fact must still be landed (body %s)", rec.Code, rec.Body.String())
	uid, _ := topoBindingUIDFromLedger(t, h, cookies, folderUID)
	return uid
}

// topoBindingUIDFromLedger 读 Manager 台账(SMB binding 在册行)。
func topoBindingUIDFromLedger(t *testing.T, h http.Handler, cookies []*http.Cookie, folderUID string) (uid, entityVersion string) {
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
	if err := topoDecode(t, rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode bindings list: %v (%s)", err, rec.Body.String())
	}
	for _, b := range doc.Bindings {
		if b.Protocol == "SMB" && b.Status == "Enabled" {
			return b.UID, fmt.Sprint(b.EntityVersion)
		}
	}
	t.Fatalf("no Enabled SMB binding in the manager ledger: %s", rec.Body.String())
	return "", ""
}

// topoReconcile 驱动 SMB 协议面收敛动词(Manager 的 smb/reconcile:全量
// 重渲染 + 装载 + 观察;返回三态与五态结算词)。
func topoReconcile(t *testing.T, h http.Handler, cookies []*http.Cookie) (string, string) {
	t.Helper()
	rec := doCore(t, h, http.MethodPost, "/api/v1/manager/sharing/smb/reconcile", "{}", cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("smb reconcile verb: %d %s", rec.Code, rec.Body.String())
	}
	var doc struct {
		Reconcile struct {
			State  string `json:"state"`
			Status string `json:"status"`
		} `json:"reconcile"`
	}
	if err := topoDecode(t, rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode reconcile receipt: %v (%s)", err, rec.Body.String())
	}
	return doc.Reconcile.State, doc.Reconcile.Status
}

// topoProvisionSMBAccount 经部署态 helper 供给真 SMB 账号(Unix 组/用户 +
// passdb),返回 smbclient 认证文件路径(0600)。
func topoProvisionSMBAccount(t *testing.T, ctx context.Context, helperClient *helper.Client, configPath, username string) string {
	t.Helper()
	var secret [12]byte
	if _, err := rand.Read(secret[:]); err != nil {
		t.Fatal(err)
	}
	password := "topo-" + hex.EncodeToString(secret[:])
	t.Cleanup(func() { _, _ = helperClient.Call(context.Background(), helper.ActionSMBPasswdWithdraw, helper.SMBPasswdPayload{ConfigPath: configPath, Name: username}) })
	passCtx, passCancel := context.WithTimeout(ctx, 60*time.Second)
	defer passCancel()
	if _, err := helperClient.Call(passCtx, helper.ActionSMBPasswdAdd,
		helper.SMBPasswdPayload{ConfigPath: configPath, Name: username, Password: []byte(password)}); err != nil {
		t.Fatalf("helper passdb add: %v", err)
	}
	// 读回核验:passdb 枚举含该账号(写后必观察)。
	listCtx, listCancel := context.WithTimeout(ctx, 30*time.Second)
	defer listCancel()
	raw, err := helperClient.Call(listCtx, helper.ActionSMBPasswdList,
		helper.SMBPasswdListPayload{ConfigPath: configPath})
	if err != nil {
		t.Fatalf("helper passdb list: %v", err)
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		t.Fatalf("decode passdb list: %v (%s)", err, raw)
	}
	found := false
	for _, n := range names {
		if n == username {
			found = true
		}
	}
	if !found {
		t.Fatalf("passdb enumeration does not contain %s: %v", username, names)
	}
	t.Logf("SMB account provisioned through the deployed helper and enumerated: user=%s", username)
	authDir := t.TempDir()
	authPath := filepath.Join(authDir, "smbclient.auth")
	if err := os.WriteFile(authPath, []byte(fmt.Sprintf("username = %s\npassword = %s\n", username, password)), 0o600); err != nil {
		t.Fatal(err)
	}
	return authPath
}

// topoReadWrite 真 SMB3 读写(写后必观察:内容逐字节读回)。
func topoReadWrite(t *testing.T, ctx context.Context, port int, share, shareDir, username, authPath string) {
	t.Helper()
	probe := "naslo-topo-" + fmt.Sprintf("%d", time.Now().UnixNano())
	localProbe := filepath.Join(t.TempDir(), probe)
	payload := []byte("naslo topology probe payload\n")
	if err := os.WriteFile(localProbe, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	put := exec.CommandContext(ctx, "smbclient", fmt.Sprintf("//127.0.0.1/%s", share), "-p", fmt.Sprint(port),
		"-A", authPath, "-c", "put "+localProbe+" "+probe)
	if out, err := put.CombinedOutput(); err != nil {
		t.Fatalf("smbclient put: %v: %s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(shareDir, probe))
	if err != nil {
		t.Fatalf("read back the uploaded probe: %v", err)
	}
	del := exec.CommandContext(ctx, "smbclient", fmt.Sprintf("//127.0.0.1/%s", share), "-p", fmt.Sprint(port),
		"-A", authPath, "-c", "del "+probe)
	del.Dir = shareDir
	if out, err := del.CombinedOutput(); err != nil {
		t.Fatalf("smbclient del: %v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(shareDir, probe)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("probe file still on disk after del (stat err %v)", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("read-back payload = %q, want %q", got, payload)
	}
	t.Logf("SMB3 read/write PASS: share=%s user=%s bytes=%d", share, username, len(got))
}

// topoDrainShare close-share(效果腿)+ status(证明腿)都经部署态 helper。
func topoDrainShare(t *testing.T, ctx context.Context, helperClient *helper.Client, configPath, share string) {
	t.Helper()
	// 先建一条真连接让 status 有话可说。
	connCtx, connCancel := context.WithTimeout(ctx, 20*time.Second)
	defer connCancel()
	conn := exec.CommandContext(connCtx, "smbclient", fmt.Sprintf("//127.0.0.1/%s", share),
		"-p", "445", "-c", "ls")
	_ = conn.Run()
	closeCtx, closeCancel := context.WithTimeout(ctx, 30*time.Second)
	defer closeCancel()
	if _, err := helperClient.Call(closeCtx, helper.ActionSMBShareClose,
		helper.SMBShareClosePayload{Share: share}); err != nil {
		t.Fatalf("helper close-share: %v", err)
	}
	statusCtx, statusCancel := context.WithTimeout(ctx, 30*time.Second)
	defer statusCancel()
	raw, err := helperClient.Call(statusCtx, helper.ActionSMBStatus, helper.SMBStateInitPayload{})
	if err != nil {
		t.Fatalf("helper status: %v", err)
	}
	var res helper.SMBStatusResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("decode status result: %v (%s)", err, raw)
	}
	if !strings.Contains(res.Output, "sessions") && !strings.Contains(res.Output, "{") {
		t.Fatalf("smbstatus output does not look like JSON: %s", res.Output)
	}
	t.Log("close-share delivered and smbstatus enumerated through the deployed helper")
}

// topoAssertShareVisible 枚举 share 清单(真协议面)。
func topoAssertShareVisible(t *testing.T, ctx context.Context, port int, username, authPath string, want []string) {
	t.Helper()
	listCtx, listCancel := context.WithTimeout(ctx, 30*time.Second)
	defer listCancel()
	out, err := exec.CommandContext(listCtx, "smbclient", "-L", "127.0.0.1", "-p", fmt.Sprint(port),
		"-A", authPath, "-g").CombinedOutput()
	if err != nil {
		t.Fatalf("smbclient -L: %v: %s", err, out)
	}
	for _, share := range want {
		if !strings.Contains(string(out), "|"+share+"|") && !strings.Contains(string(out), share) {
			t.Fatalf("share %s not visible in the enumeration: %s", share, out)
		}
	}
	t.Logf("share enumeration carries %v", want)
}

// topoWaitServing 等待端口重观察 serving(单元 restart 后的收敛窗)。
func topoWaitServing(t *testing.T, window time.Duration) {
	t.Helper()
	deadline := time.Now().Add(window)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:445", time.Second)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatal("the unit did not come back serving within the window")
}

var _ = bytes.Equal
var _ = user.Lookup
VMLEGS_EOF
cp -f "$snapshot/internal/contentcore/zz_smb_topology_vm_test.go" "$vm_dir/build/zz_smb_topology_vm_test.go.archive"
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o "$test_bin" ./internal/contentcore/ ) \
  || fail_leg "compile the injected topology test"
host_sha="$(sha256sum "$test_bin" | awk '{print $1}')"
echo "topology test binary sha256=$host_sha"

SSH_OPTS=(-i "$KEYS_DIR/nas-lab" -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="${NAS_LAB_SSH_USER}@$(node_ip "$node")"
scp "${SSH_OPTS[@]}" "$test_bin" "$remote:/tmp/naslo-smb-topology.test"
# install.sh/uninstall.sh 与三族 init 模板同树部署(模板相对脚本定位;
# 拆传会撞「systemd 单元模板缺失」)。
./vm exec "$node" "rm -rf /tmp/naslo-scripts && mkdir -p /tmp/naslo-scripts"
scp -q "${SSH_OPTS[@]}" -r "$repo/scripts/." "$remote:/tmp/naslo-scripts/"
./vm exec "$node" "rm -rf /tmp/naslo-topo-bins && mkdir -p /tmp/naslo-topo-bins"
for b in contentd nas-manager nas-helper nas-recovery; do
  scp "${SSH_OPTS[@]}" "$bins_dir/$b" "$remote:/tmp/naslo-topo-bins/$b"
done
uploaded=1
./vm exec "$node" "sudo chmod 0755 /tmp/naslo-scripts/install.sh /tmp/naslo-scripts/uninstall.sh /tmp/naslo-smb-topology.test /tmp/naslo-topo-bins/*"
remote_sha="$(./vm exec "$node" "sha256sum /tmp/naslo-smb-topology.test" | awk '{print $1}')"
[ "$remote_sha" = "$host_sha" ] || fail_leg "uploaded test binary checksum mismatch: host=$host_sha VM=$remote_sha"
echo "uploaded binaries sha256 verified"

echo "-- LEG 1: real install.sh deployment --"
install_out="$vm_dir/build/smb-topology-install-$run_id.log"
set +e
./vm exec "$node" "sudo /tmp/naslo-scripts/install.sh --bin-dir /tmp/naslo-topo-bins" >"$install_out" 2>&1
install_rc=$?
set -e
cat "$install_out"
[ "$install_rc" -eq 0 ] || fail_leg "install.sh exited $install_rc"
grep -q "== INSTALL OK ==" "$install_out" || fail_leg "install.sh did not report OK"
installed=1
pass_leg "install.sh deployed the two-process form + naslo-smb unit"

echo "-- LEG 1 facts: root-owned tree, conditional unit, helper flag --"
./vm exec "$node" 'stat -c "%04a %U:%G" /var/lib/naslo-smb | grep -qx "0750 root:naslo" || { echo "TOPO_ROOT_FACT_BAD"; stat -c "%04a %U:%G" /var/lib/naslo-smb; exit 1; }; echo TOPO_ROOT_FACT=0750-root:naslo'
./vm exec "$node" 'for s in lock state cache pid private ncalrpc; do sudo stat -c "%04a %U:%G" /var/lib/naslo-smb/state/$s | grep -qx "0700 root:root" || { echo "TOPO_STATE_FACT_BAD=$s"; exit 1; }; done; echo TOPO_STATE_FACTS=0700-root:root'
./vm exec "$node" 'test ! -e /var/lib/naslo-manager/smb || { echo "TOPO_MANAGER_SMB_TREE_PRESENT"; exit 1; }; echo TOPO_MANAGER_TREE=absent'
./vm exec "$node" 'systemctl is-enabled naslo-smb.service | grep -qx enabled || { echo "TOPO_UNIT_NOT_ENABLED"; exit 1; }; echo TOPO_UNIT=enabled'
./vm exec "$node" 'test "$(systemctl is-active naslo-smb.service)" = inactive || { echo "TOPO_UNIT_ACTIVE_WITHOUT_CONFIG"; exit 1; }; echo "TOPO_UNIT_PRECONFIG=inactive(honest absence: no managed config yet)"'
./vm exec "$node" 'grep -o -- "-smb-config-root [^ ]*" /etc/systemd/system/nas-helper.service | grep -qx -- "-smb-config-root /var/lib/naslo-smb" || { echo "TOPO_HELPER_ROOT_BAD"; exit 1; }; echo TOPO_HELPER_ROOT=/var/lib/naslo-smb'
./vm exec "$node" 'for u in contentd nas-manager nas-helper; do systemctl is-active "$u.service" | grep -qx active || { echo "TOPO_SERVICE_DOWN=$u"; exit 1; }; done; sudo test -S /run/naslo/helper.sock || { echo "TOPO_HELPER_SOCKET_ABSENT"; exit 1; }; echo TOPO_SERVICES=active'
pass_leg "deployment facts: tree ownership, conditional unit, helper root flag"

echo "-- pin host nsswitch to files-only (naslo-6idk: the helper NSS gate reads the host file; golden nas-core defaults to files+winbind) --"
./vm exec "$node" "sudo test ! -e '$nss_backup'" || die "nsswitch backup path already present: $nss_backup (stale run residue)"
./vm exec "$node" "sudo cp -a /etc/nsswitch.conf '$nss_backup'" || die "nsswitch backup failed"
./vm exec "$node" "sudo sed -i -e 's/^[[:space:]]*passwd:.*/passwd: files/' -e 's/^[[:space:]]*group:.*/group: files/' /etc/nsswitch.conf"
./vm exec "$node" "grep -E '^[[:space:]]*(passwd|group):' /etc/nsswitch.conf" | sed 's/^/  pinned: /'
./vm exec "$node" "grep -E '^[[:space:]]*passwd:[[:space:]]*files$' /etc/nsswitch.conf >/dev/null && grep -E '^[[:space:]]*group:[[:space:]]*files$' /etc/nsswitch.conf >/dev/null" \
  || die "nsswitch pin read-back failed"

echo "-- prepare the share data root and run the injected dual-assembly test --"
./vm exec "$node" "sudo install -d -m 0711 '$share_root' && sudo install -d -m 0777 '$share_root/export' '$share_root/export2' && sudo install -d -m 0711 '$remote_root' && sudo install -d -m 0700 -o naslo-manager -g naslo '$remote_root/manager' '$remote_root/core'"
# 写后必观察:预备事实读回(测试进程以 naslo-manager 跑,两个库目录必须归它)。
./vm exec "$node" "sudo stat -c '%04a %U:%G' '$remote_root/manager' '$remote_root/core'" | grep -v '^$'
./vm exec "$node" "test \"\$(sudo stat -c '%U' '$remote_root/manager')\" = naslo-manager" || die "manager data dir is not owned by naslo-manager (the injected test runs as that uid)"
run_log="$vm_dir/build/smb-topology-go-test-$run_id.log"
set +e
# 部署态 helper 的 -allow-uid 只收 naslo-manager(§1 授权裁决):测试进程
# 以同一身份运行,特权动作全走 helper 通道(与生产调用方同形)。
./vm exec "$node" "sudo runuser -u naslo-manager -- env PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin NASLO_SMB_TOPOLOGY_VM=1 NASLO_SMB_TOPOLOGY_VM_ROOT='$remote_root' NASLO_SMB_TOPOLOGY_VM_SHARE_DIR='$share_root' /tmp/naslo-smb-topology.test -test.run '^TestSMBNasloTopologyVM$' -test.v -test.timeout 300s" >"$run_log" 2>&1
run_rc=$?
set -e
cat "$run_log"
if [ "$run_rc" -eq 0 ] && grep -Fq -- '--- PASS: TestSMBNasloTopologyVM' "$run_log"; then
  pass_leg "function chain: first landing → unit-managed smbd → serving → real SMB3 RW → drain → second generation → restart"
else
  echo "-- failure forensics: systemd-managed smbd log (verbatim) --"
  ./vm exec "$node" "sudo journalctl -u naslo-smb.service --no-pager -n 60" || true
  ./vm exec "$node" "sudo ls -la /var/lib/naslo-smb/log/ 2>/dev/null; sudo tail -n 60 /var/lib/naslo-smb/log/log.smbd 2>/dev/null || true" || true
  fail_leg "injected topology test failed (exit=$run_rc; verbatim log $run_log)"
fi

echo "-- LEG 2 facts: the managed config landed root-owned via the helper --"
./vm exec "$node" 'sudo stat -c "%04a %U:%G" /var/lib/naslo-smb/smb.conf | grep -qx "0640 root:naslo" || { echo "TOPO_CONFIG_FACT_BAD"; exit 1; }; echo TOPO_CONFIG_FACT=0640-root:naslo'
./vm exec "$node" 'sudo grep -q "lock directory = /var/lib/naslo-smb/state/lock" /var/lib/naslo-smb/smb.conf || { echo "TOPO_CONFIG_SIXDIR_PIN_MISSING"; exit 1; }; echo TOPO_CONFIG_SIXDIR_PIN=present'

echo "-- LEG 3: business-uid security boundary (x3ko E1/E2 must fail) --"
# 业务 uid 视角:naslo-manager(Manager 运行身份)与 naslo(Core 运行身份)对
# 六目录零遍历零写、对受管配置零写;E1/E2 的符号链接形状稳定失败。
topo_bizuid_refused() { # topo_bizuid_refused <uid> <desc> <cmd...>
  local uid="$1" desc="$2"; shift 2
  if ./vm exec "$node" "/usr/sbin/runuser -u $uid -- $*" >/dev/null 2>&1; then
    echo "TOPO_BUSINESS_UID_WRITE_SUCCEEDED uid=$uid desc=$desc"
    return 1
  fi
  echo "TOPO_BIZUID_REFUSED uid=$uid desc=$desc"
}
topo_bizuid_refused naslo-manager "create entry in private" "mkdir /var/lib/naslo-smb/state/private/evil" || fail_leg "naslo-manager created an entry in the six-dir tree"
topo_bizuid_refused naslo-manager "E2: passdb.tdb symlink swap" "ln -s /tmp/evil /var/lib/naslo-smb/state/private/passdb.tdb" || fail_leg "E2 file-level symlink swap succeeded"
topo_bizuid_refused naslo-manager "E1: private dir symlink swap" "ln -s /tmp/evil /var/lib/naslo-smb/state/private" || fail_leg "E1 directory-level symlink swap succeeded"
topo_bizuid_refused naslo-manager "write the managed config" "tee /var/lib/naslo-smb/smb.conf </dev/null" || fail_leg "naslo-manager wrote the managed config"
topo_bizuid_refused naslo-manager "replace the managed config" "mv /var/lib/naslo-smb/smb.conf /var/lib/naslo-smb/smb.conf.x" || fail_leg "naslo-manager replaced the managed config"
topo_bizuid_refused naslo "traverse private" "ls /var/lib/naslo-smb/state/private" || fail_leg "naslo traversed the private dir"
topo_bizuid_refused naslo "create entry in lock" "mkdir /var/lib/naslo-smb/state/lock/evil" || fail_leg "naslo created an entry in the lock dir"
topo_bizuid_refused naslo "write config backup" "tee /var/lib/naslo-smb/smb.conf.bak </dev/null" || fail_leg "naslo wrote the config backup"
# 组读通道(观察面)对 Manager 保持可达:配置可读。
./vm exec "$node" 'sudo /usr/sbin/runuser -u naslo-manager -- test -r /var/lib/naslo-smb/smb.conf || { echo "TOPO_MANAGER_CANNOT_READ_CONFIG"; exit 1; }; echo TOPO_MANAGER_READ=ok'
# root 侧消费可达:passdb 是 root 属主且内容非空(账号供给腿的落点)。
./vm exec "$node" 'sudo stat -c "%04a %U:%G" /var/lib/naslo-smb/state/private/passdb.tdb | grep -qx "0600 root:root" || { echo "TOPO_PASSDB_FACT_BAD"; exit 1; }; echo TOPO_PASSDB_FACT=0600-root:root'
./vm exec "$node" 'sudo test -s /var/lib/naslo-smb/state/private/passdb.tdb || { echo "TOPO_PASSDB_EMPTY"; exit 1; }; echo TOPO_PASSDB_NONEMPTY=ok'
# passdb 账号枚举事实由注入测试内的「provisioned and enumerated」断言覆盖
# (测试出口的 withdraw 清理先于本 shell 腿执行;此处只核文件事实)。
pass_leg "security boundary: business uid has zero write/traverse on the six dirs and the config; root-side passdb consumption stays reachable"

echo "-- LEG 4: legacy Manager-owned tree migration --"
./vm exec "$node" "sudo install -d -m 0700 -o naslo-manager -g naslo /var/lib/naslo-manager/smb/state/private /var/lib/naslo-manager/smb/state/lock /var/lib/naslo-manager/smb/state/state && sudo sh -c 'printf legacy-passdb-bytes > /var/lib/naslo-manager/smb/state/private/passdb.tdb' && sudo sh -c 'printf legacy-lock > /var/lib/naslo-manager/smb/state/lock/mutex.tdb' && sudo sh -c 'printf legacy-state-marker > /var/lib/naslo-manager/smb/state/state/legacy-marker.tdb'"
legacy_seeded=1
./vm exec "$node" "sudo -u naslo-manager -- ln -s /tmp/evil /var/lib/naslo-manager/smb/state/private/passdb.tdb.symlink 2>/dev/null; true"
set +e
./vm exec "$node" "sudo /tmp/naslo-scripts/install.sh --bin-dir /tmp/naslo-topo-bins" >"$install_out" 2>&1
migrate_rc=$?
set -e
tail -5 "$install_out"
[ "$migrate_rc" -eq 0 ] || fail_leg "install.sh (migration run) exited $migrate_rc"
grep -q "旧 SMB 树已迁移并摘除" "$install_out" || fail_leg "the legacy SMB tree migration did not run"
./vm exec "$node" 'test ! -e /var/lib/naslo-manager/smb || { echo "TOPO_LEGACY_ROOT_NOT_REMOVED"; exit 1; }; echo TOPO_LEGACY_ROOT=removed'
# 迁移的字节保真以 install.sh 内部逐文件 sha256 校验为主证据（INSTALL OK 即通过）;场景侧用 smbd 不触碰的标记文件复核（passdb.tdb 会被重启后的 smbd 按 TDB 语义重写,不能作字节断言）。
./vm exec "$node" 'test "$(sudo cat /var/lib/naslo-smb/state/state/legacy-marker.tdb)" = "legacy-state-marker" || { echo "TOPO_LEGACY_MARKER_CONTENT_BAD"; exit 1; }; echo TOPO_LEGACY_MARKER_CONTENT=verified'
./vm exec "$node" 'sudo stat -c "%04a %U:%G" /var/lib/naslo-smb/state/private/passdb.tdb | grep -qx "0600 root:root" || { echo "TOPO_LEGACY_PASSDB_OWNER_BAD"; exit 1; }; echo TOPO_LEGACY_PASSDB_OWNER=0600-root:root'
# lock/cache/pid/ncalrpc 是运行时形状,不随迁:新树 lock 目录里的
# mutex.tdb 是 smbd 自建(内容不得是 legacy 字节)。
./vm exec "$node" 'if sudo test -e /var/lib/naslo-smb/state/lock/mutex.tdb && sudo grep -q legacy-lock /var/lib/naslo-smb/state/lock/mutex.tdb 2>/dev/null; then echo "TOPO_LEGACY_LOCK_MIGRATED"; exit 1; fi; echo TOPO_LEGACY_LOCK_NOT_MIGRATED=runtime-shape-not-carried'
pass_leg "migration: legacy private/ moved byte-verified into the root-owned tree; legacy root removed"

echo "-- LEG 5: uninstall symmetry --"
uninstall_out="$vm_dir/build/smb-topology-uninstall-$run_id.log"
set +e
./vm exec "$node" "sudo /tmp/naslo-scripts/uninstall.sh" >"$uninstall_out" 2>&1
uninstall_rc=$?
set -e
cat "$uninstall_out"
[ "$uninstall_rc" -eq 0 ] || fail_leg "uninstall.sh exited $uninstall_rc"
grep -q "== UNINSTALL CLEAN ==" "$uninstall_out" || fail_leg "uninstall did not report CLEAN"
./vm exec "$node" 'test ! -e /etc/systemd/system/naslo-smb.service || { echo "TOPO_UNIT_RESIDUE"; exit 1; }; echo TOPO_UNIT=removed'
./vm exec "$node" 'test -d /var/lib/naslo-smb || { echo "TOPO_TREE_REMOVED_BY_DEFAULT"; exit 1; }; echo "TOPO_TREE_PRESERVED=default-passdb-is-credential-data-purge-data-to-remove"'
purge_out="$vm_dir/build/smb-topology-purge-$run_id.log"
set +e
./vm exec "$node" "sudo /tmp/naslo-scripts/uninstall.sh --purge-data" >"$purge_out" 2>&1
purge_rc=$?
set -e
grep -q "== UNINSTALL CLEAN ==" "$purge_out" || fail_leg "purge uninstall did not report CLEAN"
./vm exec "$node" 'test ! -e /var/lib/naslo-smb || { echo "TOPO_TREE_RESIDUE_AFTER_PURGE"; exit 1; }; echo "TOPO_TREE_PURGED=ok"'
installed=0
pass_leg "uninstall: default preserves the credential tree; --purge-data removes it; CLEAN both times"

echo
echo "== VERDICT: PASS (SMB deployment topology: independent systemd domain + root-owned instance tree + helper-controlled effects, node=$node) =="
