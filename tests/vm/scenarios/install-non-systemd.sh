#!/usr/bin/env bash
# naslo-2ch6 VM 腿：在 OpenRC / runit 节点上验证安装侧服务注册、首启、幂等
# 重跑与卸载。每个 init 单独运行一次：nas-openrc 或 nas-runit。
#
# 安全门：节点必须已运行，且不得已有 naslo 账号、数据目录或同名服务定义。
# 场景结束用 --purge-data 清除本轮刚创建的安装数据；运行前要求显式设置
# NASLO_INSTALL_NON_SYSTEMD_ACK=1。脚本不启动/关闭/重置 VM，不覆盖已有安装。
#
# 用法:
#   NASLO_INSTALL_NON_SYSTEMD_ACK=1 tests/vm/scenarios/install-non-systemd.sh nas-openrc
#   NASLO_INSTALL_NON_SYSTEMD_ACK=1 tests/vm/scenarios/install-non-systemd.sh nas-runit
#
# 判词：安装成功、init 注册状态读回、服务 active、helper socket、healthz 200、
# 原样重跑及卸载后零残留全部逐字在日志中；OpenRC 与 runit 均需独立 PASS。
set -euo pipefail

if [ "${NASLO_INSTALL_NON_SYSTEMD_ACK:-}" != 1 ]; then
  echo "拒绝运行：本场景会在专用 VM 写入安装路径与服务状态，并清除本轮创建的 /var/lib/naslo；需 NASLO_INSTALL_NON_SYSTEMD_ACK=1"
  exit 2
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-}"
case "$node" in
  nas-openrc) init=openrc ;;
  nas-runit) init=runit ;;
  *) echo "用法: $0 nas-openrc|nas-runit"; exit 2 ;;
esac

log="$vm_dir/build/install-non-systemd-$node-$(date +%Y%m%d-%H%M%S).log"
pkg="$vm_dir/build/naslo-install-non-systemd-pkg"
mkdir -p "$vm_dir/build"
cd "$vm_dir"

echo "== scenario install-non-systemd (naslo-2ch6), node: $node init: $init =="
# status defaults to the normal profile's node list. Scope it explicitly to the
# dedicated target so it checks the naslo-prefixed domain selected by config.env.
if ! NAS_LAB_NODES="$node" ./vm status 2>/dev/null | awk -v n="$node" '$1==n && /state=running/ {found=1} END {exit !found}'; then
  echo "== PRECONDITION FAILED: $node 必须已运行；本场景不改变 VM 电源态 =="
  exit 1
fi
ip="$(./vm ip "$node")"
echo "node ip: $ip"
./vm identity "$node"
if ! ./vm exec "$node" true >/dev/null; then
  echo "== PRECONDITION FAILED: $node 必须可通过 SSH 执行命令；本场景不改变 VM 电源态 =="
  exit 1
fi
echo "SSH reachable: $node"

echo "-- build 交叉编译四程序(两进程形态 naslo-mht4)--"
build_targets=(contentd nas-manager nas-helper nas-recovery)
for t in "${build_targets[@]}"; do
  ( cd "$repo" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
      go build -trimpath -buildvcs=false -o "$vm_dir/build/$t" "./cmd/$t" )
done

echo "-- package 安装脚本与两类 init 模板 --"
rm -rf "$pkg"
mkdir -p "$pkg/openrc/init.d" "$pkg/openrc/conf.d" \
  "$pkg/runit/contentd" "$pkg/runit/nas-manager" "$pkg/runit/nas-helper" "$pkg/bin"
cp -f "$repo/scripts/install.sh" "$repo/scripts/uninstall.sh" "$pkg/"
cp -f "$repo/scripts/openrc/init.d/"* "$pkg/openrc/init.d/"
cp -f "$repo/scripts/openrc/conf.d/"* "$pkg/openrc/conf.d/"
cp -f "$repo/scripts/runit/contentd/run" "$pkg/runit/contentd/run"
cp -f "$repo/scripts/runit/nas-manager/run" "$pkg/runit/nas-manager/run"
cp -f "$repo/scripts/runit/nas-helper/run" "$pkg/runit/nas-helper/run"
for t in "${build_targets[@]}"; do
  cp -f "$vm_dir/build/$t" "$pkg/bin/$t"
done
cat > "$pkg/verify.sh" <<'VERIFY_EOF'
#!/usr/bin/env bash
set -euo pipefail
init="${1:?init required}"
phase="${2:?phase required}"

case "$phase" in
  preflight)
    if getent passwd naslo >/dev/null || getent passwd naslo-manager >/dev/null; then
      echo LEG0_clean_target=naslo-user-present
      exit 1
    fi
    test ! -e /var/lib/naslo-content
    test ! -e /var/lib/naslo-manager
    test ! -e /run/naslo
    for p in /usr/local/bin/contentd /usr/local/bin/nas-manager /usr/local/bin/nas-helper /usr/local/bin/nas-recovery \
      /etc/systemd/system/contentd.service /etc/systemd/system/nas-manager.service /etc/systemd/system/nas-helper.service \
      /etc/systemd/system/nas-recovery.service \
      /etc/init.d/contentd /etc/init.d/nas-manager /etc/init.d/nas-helper \
      /etc/conf.d/contentd /etc/conf.d/nas-manager /etc/conf.d/nas-helper \
      /etc/sv/contentd /etc/sv/nas-manager /etc/sv/nas-helper \
      /var/service/contentd /var/service/nas-manager /var/service/nas-helper; do
      test ! -e "$p" && test ! -L "$p"
    done
    echo LEG0_clean_target=yes
    ;;
  installed)
    case "$init" in
      openrc)
        rc-update show default | grep -qw contentd
        rc-update show default | grep -qw nas-manager
        rc-update show default | grep -qw nas-helper
        rc-service contentd status
        rc-service nas-manager status
        rc-service nas-helper status
        ;;
      runit)
        test "$(readlink /var/service/contentd)" = /etc/sv/contentd
        test "$(readlink /var/service/nas-manager)" = /etc/sv/nas-manager
        test "$(readlink /var/service/nas-helper)" = /etc/sv/nas-helper
        sv status /var/service/contentd
        sv status /var/service/nas-manager
        sv status /var/service/nas-helper
        ;;
      *) exit 2 ;;
    esac
    test -S /run/naslo/helper.sock
    test -r /etc/naslo/manager-token
    bash -c 'exec 3<>/dev/tcp/127.0.0.1/8091 && printf "GET /healthz HTTP/1.0\r\n\r\n" >&3 && head -1 <&3' | grep -q 200
    bash -c 'exec 3<>/dev/tcp/127.0.0.1/8092 && printf "GET /healthz HTTP/1.0\r\n\r\n" >&3 && head -1 <&3' | grep -q 200
    echo "LEG2_registration=$init"
    echo LEG2_contentd=started
    echo LEG2_nas_manager=started
    echo LEG2_helper=started
    echo LEG2_socket=present
    echo LEG2_token=present
    echo LEG2_healthz_contentd=200
    echo LEG2_healthz_manager=200
    ;;
  clean)
    for p in /usr/local/bin/contentd /usr/local/bin/nas-manager /usr/local/bin/nas-helper /usr/local/bin/nas-recovery \
      /var/lib/naslo-content /var/lib/naslo-manager /run/naslo /etc/naslo \
      /etc/init.d/contentd /etc/init.d/nas-manager /etc/init.d/nas-helper \
      /etc/conf.d/contentd /etc/conf.d/nas-manager /etc/conf.d/nas-helper \
      /etc/sv/contentd /etc/sv/nas-manager /etc/sv/nas-helper \
      /var/service/contentd /var/service/nas-manager /var/service/nas-helper; do
      test ! -e "$p" && test ! -L "$p" || echo "LEG4_RESIDUE=$p"
    done
    if getent passwd naslo >/dev/null; then
      echo LEG4_RESIDUE=/etc/passwd:naslo
    fi
    if getent passwd naslo-manager >/dev/null; then
      echo LEG4_RESIDUE=/etc/passwd:naslo-manager
    fi
    ;;
  *) echo "unknown verify phase: $phase" >&2; exit 2 ;;
esac
VERIFY_EOF
chmod 0755 "$pkg/verify.sh"
sha256sum "$pkg/bin/"* | tee -a "$log"

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
remote_pkg=/tmp/naslo-install-non-systemd-pkg

run_logged() {
  local cmd="$1"
  set +e
  ./vm exec "$node" "$cmd" 2>&1 | tee -a "$log"
  local rc="${PIPESTATUS[0]}"
  set -e
  echo "remote-rc=$rc" | tee -a "$log"
  return "$rc"
}

./vm exec "$node" "rm -rf '$remote_pkg'" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" -r "$pkg" "$remote:$remote_pkg"

verdict=PASS
echo "-- 腿0 前置：系统身份与目标路径必须为空 --"
run_logged "sudo bash $remote_pkg/verify.sh $init preflight" || true
if ! grep -q '^LEG0_clean_target=yes$' "$log"; then
  echo "== PRECONDITION FAILED: 目标已有安装痕迹或 naslo 账号；拒绝覆盖 =="
  ./vm exec "$node" "rm -rf '$remote_pkg'" 2>/dev/null || true
  exit 1
fi

echo "-- 腿1 安装 --"
run_logged "sudo bash $remote_pkg/install.sh --bin-dir $remote_pkg/bin" || true
if grep -q '^== INSTALL OK ==$' "$log"; then
  echo "LEG1_INSTALL=PASS"
else
  echo "LEG1_INSTALL=FAIL"; verdict=FAIL
fi

echo "-- 腿2 服务注册、运行态与业务探针读回 --"
run_logged "sudo bash $remote_pkg/verify.sh $init installed" || true
for marker in LEG2_registration LEG2_contentd LEG2_nas_manager LEG2_helper LEG2_socket LEG2_token LEG2_healthz_contentd LEG2_healthz_manager; do
  if grep -q "^$marker=" "$log"; then
    echo "$marker=PASS"
  else
    echo "$marker=FAIL"; verdict=FAIL
  fi
done

echo "-- 腿3 失败可重入：原样重跑安装 --"
run_logged "sudo bash $remote_pkg/install.sh --bin-dir $remote_pkg/bin" || true
ok_count="$(grep -c '^== INSTALL OK ==$' "$log" || true)"
if [ "$ok_count" -ge 2 ]; then
  echo "LEG3_idempotent=PASS (INSTALL OK count=$ok_count)"
else
  echo "LEG3_idempotent=FAIL (INSTALL OK count=$ok_count)"; verdict=FAIL
fi

echo "-- 腿4 卸载本轮安装并观察残留 --"
run_logged "sudo bash $remote_pkg/uninstall.sh --purge-data" || true
run_logged "sudo bash $remote_pkg/verify.sh $init clean" || true
if grep -q '^== UNINSTALL CLEAN ==$' "$log" \
    && ! grep -q '^LEG4_RESIDUE=' "$log" \
    && grep -q '^remote-rc=0$' "$log"; then
  echo "LEG4_no_residue=PASS"
else
  echo "LEG4_no_residue=FAIL"; verdict=FAIL
fi

./vm exec "$node" "rm -rf '$remote_pkg'" 2>/dev/null || true
echo "log: $log"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (install + registration + idempotence + cleanup, node=$node init=$init) =="
else
  echo "== VERDICT: FAIL (node=$node init=$init; 逐字日志见上) =="
fi
[ "$verdict" = PASS ]
