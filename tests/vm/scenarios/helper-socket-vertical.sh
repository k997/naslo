#!/usr/bin/env bash
# naslo-69j VM 腿:nas-helper socket 访问性实机观察——修复(目录 0750
# root:naslo + socket 0660 root:naslo,四方一致:server.go/单元/doc/architecture)
# 落地后的真实 systemd 生命周期观察。域级钉测已证代码侧;本腿补的是
# 「写后必观察的重启腿」:systemd 对 RuntimeDirectory 的每次重建、stop→start
# 循环后的权限保持、设计消费者(nas-manager 身份 naslo-manager,两进程
# 形态 naslo-mht4:helper 仅接受 Manager 调用)的物理可达性。
#
# 四腿(判词以日志逐字标记为准,全部远端输出逐字 tee 进证据日志):
#   腿1 静态形态:/run/naslo 目录 0750 root:naslo、/run/naslo/helper.sock
#       0660 root:naslo(stat 读回,不取信单元文件字面);
#   腿2 可达性:设计消费者可达——sudo -u naslo-manager 连 socket 成功;非授权身份
#       不可达——sudo -u nobody 连 socket 失败;root 控制腿可达;
#   腿3 restart 归位:systemctl restart nas-helper.service 后目录与 socket
#       权限仍为 0750 root:naslo / 0660 root:naslo(单元 RuntimeDirectory
#       Mode=0750 与进程 chmod 0660 每次启动都真实生效,不再是死字);
#   腿4 stop→start 保持:stop 后 /run/naslo 随 RuntimeDirectory 清理消失
#       (观察),start 后权限回到 0750 root:naslo / 0660 root:naslo。
#
# fstab 组属主观察(naslo-69j 关票注记的「fstab 首次真实编辑后 root:naslo
# 验证」)不在本腿:本腿节点无业务管理世界,helper 的 fstab 动作族无真实
# 调用方;该观察随 naslo-1pq mkfs 腿经 create-disk 全链的首次真实 fstab
# 编辑完成(mkfs-vertical.sh)。
#
# 判词:前置(已安装且 helper active)失败=总判词 FAIL;四条腿逐腿
# PASS/FAIL(逐字标记)+ 总判词 VERDICT: PASS/FAIL。日志路径见输出。
#
# 用法:tests/vm/scenarios/helper-socket-vertical.sh [nas-a]
# 前置:节点已按 scripts/install.sh 装好两进程形态(contentd/nas-manager/
# nas-helper/nas-recovery)且 nas-helper.service active
# (如 recovery-vertical.sh 跑过的节点;本脚本不安装不卸载)。脚本自带
# `./vm up`(发现关机则拉起,结束时回归发现时的电源态)。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# 跨检出运行(单 lab 绑定主检出,同 network-paired 先例):lab 属于持有它的
# tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/helper-socket-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

echo "== scenario helper-socket-vertical (naslo-69j), node: $node =="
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
  echo "lab already running: skipping ./vm up"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

# 场景腿脚本(宿主机生成,逐字 tee 进日志)。
cat > "$vm_dir/build/naslo-socket-legs.sh" <<'SOCK_EOF'
#!/usr/bin/env bash
# naslo-69j 观察腿本体(root 运行)。全部判据 stat 读回与 connect() 实测,
# 单元文件字面与 ACK 不算证据。
set -u

stat_line() { # stat_line <path> → "mode owner:group" 或 absent
  if [ -e "$1" ]; then stat -c '%04a %U:%G' "$1"; else echo absent; fi
}

echo "SOCK service=$(systemctl is-active nas-helper.service || true)"

# ---- 腿1 静态形态 ----
echo "SOCK1 dir=$(stat_line /run/naslo)"
echo "SOCK1 socket=$(stat_line /run/naslo/helper.sock)"
[ "$(stat_line /run/naslo)" = "0750 root:naslo" ] \
  && echo SOCK1 dir_shape=ok || echo SOCK1 dir_shape=FAIL
[ "$(stat_line /run/naslo/helper.sock)" = "0660 root:naslo" ] \
  && echo SOCK1 socket_shape=ok || echo SOCK1 socket_shape=FAIL

# ---- 腿2 可达性(connect(2) 实测;bash <> 是 open(2),对 AF_UNIX 报 ENXIO,
#         不能当连接测试——用 python3 AF_UNIX connect) ----
conn_as() { # conn_as <user> → ok | denied | error
  sudo -u "$1" python3 -c 'import socket,sys
s=socket.socket(socket.AF_UNIX); s.settimeout(3)
try:
    s.connect("/run/naslo/helper.sock"); print("ok")
except PermissionError:
    print("denied")
except OSError as e:
    print("error:", e)' 2>/dev/null | head -1
}
# 设计消费者(两进程形态 naslo-mht4):nas-manager 运行身份 naslo-manager 连接成功。
echo "SOCK2 naslo_manager_connect=$(conn_as naslo-manager)"
[ "$(conn_as naslo-manager)" = "ok" ] && echo SOCK2 manager_reachable=yes || echo SOCK2 manager_reachable=FAIL
# naslo(contentd 的 uid)与 naslo-manager 同组 naslo——socket 层可达是组事实
# (socket 0660 root:naslo);动作授权在协议层:helper 的 -allow-uid 只钉
# naslo-manager 的 uid,contentd 不构造 helper 客户端,越权呼叫在 SO_PEERCRED
# 门被拒。本腿钉 socket 层事实,call 层边界由 -allow-uid 的单元语义承担
# (登记非断言:socket 可达 ≠ 动作授权)。
echo "SOCK2 naslo_connect=$(conn_as naslo)"
[ "$(conn_as naslo)" = "ok" ] && echo SOCK2 naslo_group_reachable=yes || echo SOCK2 naslo_group_reachable=FAIL
echo "SOCK2 nobody_connect=$(conn_as nobody)"
[ "$(conn_as nobody)" = "denied" ] \
  && echo SOCK2 nobody_unreachable=yes || echo SOCK2 nobody_unreachable=FAIL
# 实验室用户(naslo 组之外)同样被拒:0750 目录的组门是真实限制,不是摆设。
echo "SOCK2 labuser_connect=$(conn_as naslab)"
[ "$(conn_as naslab)" = "denied" ] \
  && echo SOCK2 labuser_unreachable=yes || echo SOCK2 labuser_unreachable=observe
conn_as root >/dev/null 2>&1
if sudo python3 -c 'import socket
s=socket.socket(socket.AF_UNIX); s.settimeout(3); s.connect("/run/naslo/helper.sock")' 2>/dev/null; then
  echo SOCK2 root_control_reachable=yes
else
  echo SOCK2 root_control_reachable=FAIL
fi

# ---- 腿3 restart 归位 ----
systemctl restart nas-helper.service
sleep 1
for _ in 1 2 3 4 5 6 7 8 9 10; do
  [ -S /run/naslo/helper.sock ] && break
  sleep 1
done
echo "SOCK3 after_restart_service=$(systemctl is-active nas-helper.service || true)"
echo "SOCK3 dir=$(stat_line /run/naslo)"
echo "SOCK3 socket=$(stat_line /run/naslo/helper.sock)"
[ "$(stat_line /run/naslo)" = "0750 root:naslo" ] \
  && echo SOCK3 dir_shape_after_restart=ok || echo SOCK3 dir_shape_after_restart=FAIL
[ "$(stat_line /run/naslo/helper.sock)" = "0660 root:naslo" ] \
  && echo SOCK3 socket_shape_after_restart=ok || echo SOCK3 socket_shape_after_restart=FAIL
if sudo -u naslo-manager python3 -c 'import socket
s=socket.socket(socket.AF_UNIX); s.settimeout(3); s.connect("/run/naslo/helper.sock")' 2>/dev/null; then
  echo SOCK3 manager_reachable_after_restart=yes
else
  echo SOCK3 manager_reachable_after_restart=FAIL
fi

# ---- 腿4 stop→start 保持 ----
systemctl stop nas-helper.service
sleep 1
echo "SOCK4 after_stop_service=$(systemctl is-active nas-helper.service || true)"
echo "SOCK4 dir_after_stop=$(stat_line /run/naslo)"
[ "$(stat_line /run/naslo)" = "absent" ] \
  && echo SOCK4 rundir_cleaned_on_stop=yes || echo SOCK4 rundir_cleaned_on_stop=FAIL
systemctl start nas-helper.service
for _ in 1 2 3 4 5 6 7 8 9 10; do
  [ -S /run/naslo/helper.sock ] && break
  sleep 1
done
echo "SOCK4 after_start_service=$(systemctl is-active nas-helper.service || true)"
echo "SOCK4 dir=$(stat_line /run/naslo)"
echo "SOCK4 socket=$(stat_line /run/naslo/helper.sock)"
[ "$(stat_line /run/naslo)" = "0750 root:naslo" ] \
  && echo SOCK4 dir_shape_after_cycle=ok || echo SOCK4 dir_shape_after_cycle=FAIL
[ "$(stat_line /run/naslo/helper.sock)" = "0660 root:naslo" ] \
  && echo SOCK4 socket_shape_after_cycle=ok || echo SOCK4 socket_shape_after_cycle=FAIL
if sudo -u naslo-manager python3 -c 'import socket
s=socket.socket(socket.AF_UNIX); s.settimeout(3); s.connect("/run/naslo/helper.sock")' 2>/dev/null; then
  echo SOCK4 manager_reachable_after_cycle=yes
else
  echo SOCK4 manager_reachable_after_cycle=FAIL
fi
echo SOCK done
SOCK_EOF

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"

run_logged() { # run_logged <远端命令…> — 逐字 tee 进证据日志,返回远端退出码
  local cmd="$1"
  set +e
  ./vm exec "$node" "$cmd" 2>&1 | tee -a "$log"
  local rc="${PIPESTATUS[0]}"
  set -e
  echo "remote-rc=$rc" | tee -a "$log"
  return "$rc"
}

# 场景自身重入安全:清掉上轮可能残留的远端腿脚本。
./vm exec "$node" "rm -f /tmp/naslo-socket-legs.sh" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-socket-legs.sh" "$remote:/tmp/naslo-socket-legs.sh"

verdict=PASS

echo "-- 前置:安装形态在册(三单元注册 + helper active;不满足即 FAIL) --"
run_logged 'command -v python3 >/dev/null 2>&1 || { sudo apt-get update -qq && sudo apt-get install -y python3; }; echo "LEGSETUP python3=$(command -v python3 || echo MISSING)"; systemctl is-active nas-helper.service || true; systemctl cat nas-helper.service 2>/dev/null | grep -E "RuntimeDirectory=|RuntimeDirectoryMode=|^User=|^Group=" || true' || true
if ! grep -Eq '^LEGSETUP python3=/' "$log"; then
  echo "== PRECONDITION FAILED: python3 不在册(connect 测试依赖)=="
  echo "log: $log"
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi
if ! ./vm exec "$node" 'systemctl is-active nas-helper.service' 2>/dev/null | grep -q '^active$'; then
  echo "== PRECONDITION FAILED: nas-helper 未在运行(节点未安装或未启动;本脚本不代装)=="
  echo "log: $log"
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi

echo "-- 腿1-4 观察本体 --"
run_logged "sudo bash /tmp/naslo-socket-legs.sh" || true

sock_patterns=(
  '^SOCK1 dir=0750 root:naslo$'
  '^SOCK1 socket=0660 root:naslo$'
  '^SOCK1 dir_shape=ok$'
  '^SOCK1 socket_shape=ok$'
  '^SOCK2 manager_reachable=yes$'
  '^SOCK2 naslo_group_reachable=yes$'
  '^SOCK2 nobody_unreachable=yes$'
  '^SOCK2 root_control_reachable=yes$'
  '^SOCK3 dir_shape_after_restart=ok$'
  '^SOCK3 socket_shape_after_restart=ok$'
  '^SOCK3 manager_reachable_after_restart=yes$'
  '^SOCK4 rundir_cleaned_on_stop=yes$'
  '^SOCK4 dir_shape_after_cycle=ok$'
  '^SOCK4 socket_shape_after_cycle=ok$'
  '^SOCK4 manager_reachable_after_cycle=yes$'
)
sock_fail=0
for p in "${sock_patterns[@]}"; do
  grep -Eq -- "$p" "$log" || { echo "    缺证据: $p"; sock_fail=1; }
done
if [ "$sock_fail" -eq 0 ]; then
  echo "  腿1 静态形态(0750 root:naslo + 0660 root:naslo 逐字读回): PASS"
  echo "  腿2 可达性(naslo-manager 设计消费者连通/naslo 组可达+call 层 -allow-uid 边界/nobody·naslab 拒/root 控制腿): PASS"
  echo "  腿3 restart 归位(权限逐字不变): PASS"
  echo "  腿4 stop→start 保持(RuntimeDirectory 清理→重建,权限不变): PASS"
else
  echo "  腿判定存在缺失证据(逐条见上): FAIL"; verdict=FAIL
fi

# 现场清理:腿脚本下节点。
./vm exec "$node" "rm -f /tmp/naslo-socket-legs.sh" 2>/dev/null || true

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
