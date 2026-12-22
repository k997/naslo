#!/usr/bin/env bash
# naslo-f7k.5 纵向切片验收 VM 腿:导入已有目录→SharedFolder→SMB binding→
# 真实 smbd 下 SMB3 客户端读写 + RO 用户(独立 OS 账号)写被拒 + drift 检测。
#
# 形态:宿主机把 internal/providers/smb 的验收测试编译为静态二进制
# (CGO_ENABLED=0;modernc sqlite 纯 Go,无 cgo 依赖),经 scp 送进 NAS
# 节点,以 root(naslab + sudo NOPASSWD)在 VM 内运行。VM 的 golden
# (nas-core)自带 Samba 工具链与真实 root 特权,验收测试的 euid 0 分支
# 走真账号供给链(useradd + smbpasswd,tdbsam)——本机非 root 跑不了的
# 独立账号腿在 VM 上成立。
#
# 判词:四条腿逐腿 PASS/FAIL(以 go test -v 的 "--- PASS:" 逐字为准)+
# 总判词 VERDICT: PASS/FAIL。go test 原始输出不经转述逐字存档(取证纪律:
# 无证据不归因;日志路径见脚本输出)。
#
# 用法:tests/vm/scenarios/smb-vertical.sh [nas-a]
# 前置:golden nas-core 已构建(缺则先按 README 构建);脚本自带
# `./vm up`,结束时把节点恢复到发现时的电源态(发现关机则 `./vm down`)。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# 跨检出运行(单 lab 绑定主检出,同 network-paired 先例):lab 属于持有它的
# tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/smb-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

echo "== scenario smb-vertical (naslo-f7k.5), node: $node =="
was_down=0
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi

if [ "$was_down" -eq 1 ]; then
  ./vm up
else
  # 单 lab 纪律:lab 已在运行就不再 ./vm up(对运行中的域重复 up 会撞
  # "Domain is already active",且属主守卫可能动运行中节点的盘文件)。
  echo "lab already running: skipping ./vm up"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

echo "build: CGO_ENABLED=0 go test -c ./internal/providers/smb/ (静态验收二进制)"
( cd "$repo" && CGO_ENABLED=0 go test -c -o "$vm_dir/build/smb-acceptance.test" ./internal/providers/smb/ )

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
scp "${SSH_OPTS[@]}" "$vm_dir/build/smb-acceptance.test" "$remote:/tmp/naslo-smb-acceptance.test"

echo "-- run: sudo <acceptance binary> -test.run TestVerticalAcceptance -test.v --"
set +e
./vm exec "$node" "sudo /tmp/naslo-smb-acceptance.test -test.run TestVerticalAcceptance -test.v -test.timeout 420s" 2>&1 | tee "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "rm -f /tmp/naslo-smb-acceptance.test"

verdict=PASS
declare -a legs=(
  "TestVerticalAcceptanceChainImportFolderBinding|腿1 导入→SharedFolder→SMB binding(API+盘面双证)"
  "TestVerticalAcceptanceSMB3ReadWrite|腿2 SMB3 客户端读+写(写后必观察)"
  "TestVerticalAcceptanceROFaceDenied|腿3 RO 用户写被拒(NT_STATUS_ACCESS_DENIED+盘面零文件)"
  "TestVerticalAcceptanceDriftDetectedNotSilent|腿4 drift:手改 smb.conf 检测并提示(不覆盖不静默)"
)
for leg in "${legs[@]}"; do
  name="${leg%%|*}"; label="${leg#*|}"
  if grep -q -- "--- PASS: $name" "$log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  %s: %s\n' "$label" "$s"
done
if [ "$run_rc" -ne 0 ]; then
  verdict=FAIL
  echo "  go test 进程退出码 $run_rc != 0 — 总判词按 FAIL"
fi

echo "log: $log"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (4/4 legs, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

# 现场恢复:发现关机态则回归关机态(单 lab,礼貌让出)。
if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
