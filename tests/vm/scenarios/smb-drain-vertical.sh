#!/usr/bin/env bash
# naslo-hm4.5 撤权会话终止 VM 腿:真实 smbd(root)上钉死"已建立会话被终止"
# 的枚举级证明——
#
#   账号供给(useradd+smbpasswd 真账号链)→ 渲染 v1 → smbd 启动 → 基线连接
#   → 枚举基线(share 零连接)→ 建立保活真 SMB3 会话 → 枚举可见(写后必观察)
#   → DrainShare → drained(After 枚举零连接)→ 撤权规则+reload → 重连
#   NT_STATUS_ACCESS_DENIED(终止不复活)。
#
# 为什么必须 VM/root:Samba 4.25 smbstatus root-only(本机实测,stderr 固定
# 短语,-f 不豁免);非 root 腿(诚实 unknown 降级 + smbd 日志 conn_force_tdis
# 观察)已在单元侧竖切钉死,本场景补枚举级证明的一半。
#
# 形态:宿主机把 internal/providers/smb 的测试二进制编译为静态
# (CGO_ENABLED=0),scp 送进 NAS 节点,以 root(naslab + sudo NOPASSWD)运行
# (smb-vertical.sh 同款)。判词以 go test -v 的 "--- PASS:" 逐字为准;原始
# 输出逐字存档 tests/vm/build/(取证纪律:无证据不归因)。
#
# 用法:tests/vm/scenarios/smb-drain-vertical.sh [nas-a]
# 前置:golden 已构建(缺则先按 README 构建);脚本自带 ./vm up(发现关机
# 态时),结束时把节点恢复到发现时的电源态。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/smb-drain-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

echo "== scenario smb-drain-vertical (naslo-hm4.5), node: $node =="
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

echo "-- samba toolchain presence on the node (root PATH covers /usr/sbin) --"
./vm exec "$node" "sudo which smbd smbcontrol smbstatus smbclient useradd" || {
  echo "samba toolchain missing on $node — aborting (golden mismatch)"
  exit 1
}

echo "build: CGO_ENABLED=0 go test -c ./internal/providers/smb/ (静态测试二进制)"
( cd "$repo" && CGO_ENABLED=0 go test -c -o "$vm_dir/build/smb-drain.test" ./internal/providers/smb/ )

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
scp "${SSH_OPTS[@]}" "$vm_dir/build/smb-drain.test" "$remote:/tmp/naslo-smb-drain.test"

echo "-- run: sudo <test binary> -test.run TestVerticalSessionDrain -test.v --"
set +e
./vm exec "$node" "sudo /tmp/naslo-smb-drain.test -test.run TestVerticalSessionDrain -test.v -test.timeout 420s" 2>&1 | tee "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "rm -f /tmp/naslo-smb-drain.test"

verdict=PASS
if ! grep -q -- "--- PASS: TestVerticalSessionDrain" "$log"; then
  verdict=FAIL
fi
if [ "$run_rc" -ne 0 ]; then
  verdict=FAIL
  echo "  go test 进程退出码 $run_rc != 0 — 总判词按 FAIL"
fi

echo "log: $log"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (session-drain enumeration leg, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

# 现场恢复:发现关机态则回归关机态(单 lab,礼貌让出)。
if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
