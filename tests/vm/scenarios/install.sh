#!/usr/bin/env bash
# naslo-so9.3 VM 腿:安装脚本验收——干净节点上单脚本完成四程序部署+服务
# 注册+首启(写后必观察)+幂等重跑+卸载残留检查(架构 §13;两进程部署形态
# naslo-mht4:contentd+nas-manager 两业务进程+helper+recovery,服务令牌
# /etc/naslo/manager-token)。
#
# 形态:宿主机交叉编译 contentd/nas-manager/nas-helper/nas-recovery
# (CGO_ENABLED=0 -trimpath -buildvcs=false,与 tests/vm/scripts/deploy.sh
# 同一口径),连同 scripts/{install,uninstall}.sh 与 scripts/systemd/*.service
# 打包 scp 进 NAS 节点,以 root(naslab + sudo NOPASSWD)在 VM 内执行:
#   腿1 安装:install.sh 一次成功(退出 0 + `== INSTALL OK ==` 逐字在案)
#   腿2 服务注册与首启:systemd 单元 enabled/active、helper socket 落盘、
#       contentd /healthz 200(8091)+ nas-manager /healthz 200(8092)、
#       nas-recovery 为 static(结构性不可 enable)、令牌文件 0600 在场——
#       全部读回实际状态,ACK 不算证据
#   腿3 失败可重入:原样重跑 install.sh(退出 0 + 第二个 `== INSTALL OK ==`;
#       服务令牌沿用不轮转——两次 token 字节一致逐字在案)
#   腿4 卸载残留检查:uninstall.sh --purge-data(`== UNINSTALL CLEAN ==`)后
#       逐项核对已知安装路径不存在(残留=0)
#
# 判词:四条腿逐腿 PASS/FAIL(以日志逐字为准)+ 总判词 VERDICT: PASS/FAIL。
# 全部远端输出不经转述逐字存档(取证纪律:无证据不归因;日志路径见输出)。
#
# 用法:tests/vm/scenarios/install.sh [nas-a]
# 前置:golden nas-core 已构建(缺则先按 tests/vm/README.md 构建);脚本自带
# `./vm up`,结束时把节点恢复到发现时的电源态(发现关机则 `./vm down`)。
# 腿4 结束时节点已卸载干净(--purge-data 含账号与数据目录);要回 golden
# 初始态用 `./vm reset system`。
#
# 执行纪律:VM 实跑属长耗时红线操作,本场景脚本由后续轮执行(票面登记);
# 本机可验部分(DESTDIR 幂等演练)已在 scripts/install.sh 交付轮完成。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# 跨检出运行(单 lab 绑定主检出,同 network-paired 先例):lab 属于持有它的
# tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/install-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

echo "== scenario install-vertical (naslo-so9.3), node: $node =="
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

echo "build: 交叉编译四程序 (CGO_ENABLED=0 GOOS=linux GOARCH=amd64, deploy.sh 同口径)"
build_targets=(contentd nas-manager nas-helper nas-recovery)
for t in "${build_targets[@]}"; do
  ( cd "$repo" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
      go build -trimpath -buildvcs=false -o "$vm_dir/build/$t" "./cmd/$t" )
done

echo "-- 打包安装件(scripts + systemd 单元 + bin) --"
pkg="$vm_dir/build/naslo-install-pkg"
rm -rf "$pkg"
mkdir -p "$pkg/systemd" "$pkg/bin"
cp "$repo/scripts/install.sh" "$repo/scripts/uninstall.sh" "$pkg/"
cp "$repo/scripts/systemd/"*.service "$pkg/systemd/"
for t in "${build_targets[@]}"; do
  cp "$vm_dir/build/$t" "$pkg/bin/$t"
done
echo "-- 产物指纹(取证) --"
sha256sum "$pkg/bin/"* | tee -a "$log"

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

# 场景自身重入安全:清掉上轮可能残留的远端包(否则 scp -r 会嵌套拷进去)。
./vm exec "$node" "rm -rf /tmp/naslo-install-pkg" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" -r "$pkg" "$remote:/tmp/naslo-install-pkg"

verdict=PASS

echo "-- 腿1 安装 --"
run_logged "sudo bash /tmp/naslo-install-pkg/install.sh --bin-dir /tmp/naslo-install-pkg/bin" || true
if grep -q '^== INSTALL OK ==$' "$log" && grep -q '^remote-rc=0$' "$log"; then
  echo "  腿1 安装一次成功(INSTALL OK 逐字在案): PASS"
else
  echo "  腿1 安装一次成功: FAIL"; verdict=FAIL
fi

echo "-- 腿2 服务注册与首启(读回实际状态) --"
# socket 目录由 nas-helper 进程持有为 0750 root:naslo（internal/helper/server.go，
# naslo-69j；lab 探测用户不在 naslo 组），落盘观察须以 root 视角（sudo test -S）。
# 两进程各探各的 /healthz（§1.1 无跨单元依赖，不互相充当就绪证据）；
# 令牌文件 0600 root:root 在场（两进程身份契约的部署事实）。
run_logged "systemctl is-enabled contentd.service; systemctl is-enabled nas-manager.service; systemctl is-enabled nas-helper.service; systemctl is-enabled nas-recovery.service || true; systemctl is-active contentd.service nas-manager.service nas-helper.service; sudo test -S /run/naslo/helper.sock && echo LEG2 helper_socket=present; sudo stat -c 'LEG2 token_mode=%04a' /etc/naslo/manager-token; bash -c 'exec 3<>/dev/tcp/127.0.0.1/8091 && printf \"GET /healthz HTTP/1.0\r\n\r\n\" >&3 && head -1 <&3' | grep -q 200 && echo LEG2 healthz_contentd=200 || echo LEG2 healthz_contentd=FAIL; bash -c 'exec 3<>/dev/tcp/127.0.0.1/8092 && printf \"GET /healthz HTTP/1.0\r\n\r\n\" >&3 && head -1 <&3' | grep -q 200 && echo LEG2 healthz_manager=200 || echo LEG2 healthz_manager=FAIL"
if grep -q '^enabled$' "$log" && grep -q '^active$' "$log" \
   && grep -q '^LEG2 helper_socket=present$' "$log" && grep -q '^LEG2 token_mode=0600$' "$log" \
   && grep -q '^LEG2 healthz_contentd=200$' "$log" && grep -q '^LEG2 healthz_manager=200$' "$log" \
   && grep -q '^static$' "$log"; then
  echo "  腿2 注册+首启观察(enabled/active/socket/token=0600/双 healthz=200/recovery=static): PASS"
else
  echo "  腿2 注册+首启观察: FAIL"; verdict=FAIL
fi

echo "-- 腿3 失败可重入(原样重跑安装;令牌沿用不轮转) --"
run_logged "sudo sha256sum /etc/naslo/manager-token; sudo bash /tmp/naslo-install-pkg/install.sh --bin-dir /tmp/naslo-install-pkg/bin; sudo sha256sum /etc/naslo/manager-token" || true
token_shas="$(grep -o '^[0-9a-f]\{64\}  /etc/naslo/manager-token' "$log" | awk '{print $1}' | sort -u | wc -l)"
[ "$token_shas" = "1" ] || { echo "  腿3 服务令牌在重跑间被轮转(期望沿用一组): FAIL"; verdict=FAIL; }
ok_count="$(grep -c '^== INSTALL OK ==$' "$log" || true)"
if [ "$ok_count" -ge 2 ]; then
  echo "  腿3 重跑安全(第 2 个 INSTALL OK 在案,共 $ok_count): PASS"
else
  echo "  腿3 重跑安全: FAIL"; verdict=FAIL
fi

echo "-- 腿4 卸载残留检查 --"
run_logged "sudo bash /tmp/naslo-install-pkg/uninstall.sh --purge-data; echo LEG4 begin-residue-check; for f in /usr/local/bin/contentd /usr/local/bin/nas-manager /usr/local/bin/nas-helper /usr/local/bin/nas-recovery /etc/systemd/system/contentd.service /etc/systemd/system/nas-manager.service /etc/systemd/system/nas-helper.service /etc/systemd/system/nas-recovery.service /etc/naslo /run/naslo /var/lib/naslo-content /var/lib/naslo-manager; do [ ! -e \"\$f\" ] || echo \"LEG4 RESIDUE: \$f\"; done; getent passwd naslo >/dev/null && echo 'LEG4 RESIDUE: user naslo' || true; getent passwd naslo-manager >/dev/null && echo 'LEG4 RESIDUE: user naslo-manager' || true; echo LEG4 residue-check-done"
if grep -q '^== UNINSTALL CLEAN ==$' "$log" && ! grep -q '^LEG4 RESIDUE:' "$log" \
   && grep -q '^LEG4 residue-check-done$' "$log"; then
  echo "  腿4 卸载后无残留(CLEAN + 逐项核对 0 命中): PASS"
else
  echo "  腿4 卸载残留检查: FAIL"; verdict=FAIL
fi

# 现场清理:安装件包下节点;节点已被腿4卸载干净(--purge-data),说明恢复路径。
./vm exec "$node" "rm -rf /tmp/naslo-install-pkg" 2>/dev/null || true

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
