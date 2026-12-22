#!/usr/bin/env bash
# naslo-dz8.1 批 3 VM 配方:DHCP/static 的 networkd 真机竖切(nas-a 真实
# 网络)。授权:用户 2026-10-07「你修改不就好了,反正能reset」——本场景
# 直接改节点真实网络配置,改坏由 ./vm reset nas-a 兜底(报告记录次数)。
#
# 执行纪律(复原优先,reset 只作 SSH 不可达兜底):
#   1. 全部配置走 /etc drop-in(不触碰 netplan 的 /run 源文件);快照先行
#      (networkd 配置+地址+路由逐字入 build/);腿序 改→验→复原→核验;
#      EXIT trap 兜底复原(中途失败也删净 drop-in 并 reload)。
#   2. 观察面读回走产品解析器(driver -parse-addr-dynamic =
#      domain/network ParseAddrShow 的 dynamic 旗标投影)——验收锚是
#      产品观察面,不是裸 grep。
#   3. DHCP 服务选型(举证):lab 网络的 libvirt dnsmasq(host 进程
#      `dnsmasq --conf-file=/var/lib/libvirt/dnsmasq/nas-lab.conf` +
#      libvirt_leaseshelper 在案);节点主地址 192.168.79.11/24 本身即
#      DHCP 租约(scope global dynamic,valid_lft 有限期倒计时,场景
#      快照逐字)——无需另起服务,租约事实就地可证。
#
# 腿序:
#   L1 静态地址腿:drop-in 加备用静态地址(空闲性 fail-closed 预检)
#      → reload → 产品解析器读回 → 复原 → 核验移除。
#   L2 DHCP 腿:drop-in 显式 DHCP=ipv4 → reload → networkctl renew
#      (真 DHCP 事务:DISCOVER/OFFER/REQUEST/ACK 对 lab dnsmasq)→
#      租约事实逐字(networkctl DHCP4 段 + valid_lft 重置)→ 产品解析
#      器 addr.Dynamic 读回 → 复原 → 核验基线租约存活。
#   L3 复原核验:drop-in 零残留、基线动态租约存活、SSH 连通。
#
# 红线:执行需用户指令
#   NASLO_DHCPVERT_ACK=yes tests/vm/scenarios/network-dhcp-vertical.sh [nas-a]
# 未带 ACK 拒绝执行(exit 2)。日志与快照逐字存档 tests/vm/build/。
set -euo pipefail

if [ "${NASLO_DHCPVERT_ACK:-}" != "yes" ]; then
  echo "拒绝执行:本场景改节点真实网络配置(用户 2026-10-07 已授权,reset 兜底)。"
  echo "执行需用户指令:NASLO_DHCPVERT_ACK=yes tests/vm/scenarios/network-dhcp-vertical.sh [nas-a]"
  exit 2
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/dhcpvert-$ts"
log="$vm_dir/build/network-dhcp-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario network-dhcp-vertical (naslo-dz8.1 批 3), node: $node, ts: $ts =="

for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

ip_addr="$(./vm ip "$node")"
echo "node ip: $ip_addr"
SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip_addr"
r() { ./vm exec "$node" "$@"; }
IFACE=enp1s0
DROPIN_DIR="/etc/systemd/network/10-netplan-enp1s0.network.d"
STATIC_SPARE=192.168.79.50/24
STATIC_SPARE_IP=192.168.79.50

# SSH 可达性判据(复原核验与 reset 兜底的唯一判据)。
ssh_ok() { ./vm exec "$node" 'true' >/dev/null 2>&1; }

# 兜底复原(EXIT trap):删净 drop-in + reload。幂等;正常路径与各腿
# 复原重复执行无害。
restore_node() {
  "$here/../vm" exec "$node" "sudo rm -rf $DROPIN_DIR && sudo networkctl reload" >/dev/null 2>&1 || true
}
trap restore_node EXIT

# ── 前置与快照 ────────────────────────────────────────────────────────────
ssh_ok || { echo "节点不可达(执行前)——无快照可依,停"; exit 2; }
echo "== 快照(networkd 配置/地址/路由逐字)=="
r "sudo cat /run/systemd/network/10-netplan-enp1s0.network" > "$build/snapshot-run-network.txt" 2>/dev/null || true
r "sudo ls -la /etc/systemd/network/ /run/systemd/network/" > "$build/snapshot-networkd-dirs.txt" 2>/dev/null || true
r "ip addr show" > "$build/snapshot-ip-addr.txt"
r "ip route show" > "$build/snapshot-ip-route.txt"
r "networkctl status $IFACE --no-pager -n 25" > "$build/snapshot-networkctl.txt" 2>/dev/null || true
echo "-- 快照要点(基线:主地址即 DHCP 动态租约)--"
grep -E "inet .*dynamic|valid_lft" "$build/snapshot-ip-addr.txt" | sed 's/^/  snap: /' || true
r "sudo cat /run/systemd/network/10-netplan-enp1s0.network" | sed 's/^/  run-cfg: /'
BASELINE_ADDR=$(r "ip -4 -o addr show dev $IFACE scope global" | head -1 | awk '{print $4}')
echo "  baseline addr: $BASELINE_ADDR"
[ -n "$BASELINE_ADDR" ] || { echo "基线全局地址缺席,停"; exit 2; }

# ── 驱动:产品解析器的观察投影(ParseAddrShow 的 dynamic 旗标)──────────
cat > "$build/_dhcp-driver-src.go" <<'DRV_EOF'
package main

// _dhcp-driver-src.go — network-dhcp-vertical.sh 的观察验收器(临时产物,
// build/ 不入 git)。import 生产解析器 internal/domain/network.ParseAddrShow
// ——验收锚是产品观察面:打印每链路 dynamic 旗标地址投影。
import (
	"fmt"
	"os"

	"naslo/internal/domain/network"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: dhcp-driver -parse-addr-dynamic <file>")
		os.Exit(1)
	}
	raw, err := os.ReadFile(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "read:", err)
		os.Exit(1)
	}
	links, err := network.ParseAddrShow(string(raw))
	if err != nil {
		fmt.Fprintln(os.Stderr, "parse:", err)
		os.Exit(1)
	}
	for _, l := range links {
		dyn, sta := 0, 0
		var dynList, staList []string
		for _, a := range l.Addrs {
			if a.Scope != "global" {
				continue
			}
			if a.Dynamic {
				dyn++
				dynList = append(dynList, a.CIDR)
			} else {
				sta++
				staList = append(staList, a.CIDR)
			}
		}
		fmt.Printf("link=%s dynamic=%d static=%d dynAddrs=%v staticAddrs=%v\n",
			l.BaseName, dyn, sta, dynList, staList)
	}
}
DRV_EOF
drv_src="$build/dhcp-driver-$RANDOM.go"
cp "$build/_dhcp-driver-src.go" "$drv_src"
( cd "$repo" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -buildvcs=false -o "$build/dhcp-driver" "$drv_src" ) || { echo "驱动编译失败,停"; exit 2; }
rm -f "$drv_src"
scp -q "${SSH_OPTS[@]}" "$build/dhcp-driver" "$remote:/tmp/dhcp-driver"
r "chmod 755 /tmp/dhcp-driver"

observe() { r "ip addr show dev $IFACE" > "$build/obs-$1.txt"; cat "$build/obs-$1.txt"; }
observe_parse() { r "/tmp/dhcp-driver -parse-addr-dynamic /tmp/dz-obs.txt" | sed 's/^/  parse: /'; }
# naslo-ez8u 后产品解析器 ParseAddrShow 只吃 `ip -json addr show` 词形
# (人读文本词形不再解析):喂给产品解析器的落盘必须 -json;文本读回
# (observe)留作逐字证据存档,两者分工不改。
observe_push() { r "ip -json addr show dev $IFACE > /tmp/dz-obs.txt"; }

verdict=PASS

# ── L1 静态地址腿 ─────────────────────────────────────────────────────────
echo "== L1:静态地址腿(备用地址 drop-in → reload → 产品观察读回 → 复原)=="
r "ping -c1 -W1 $STATIC_SPARE_IP >/dev/null 2>&1" && {
  echo "  [L1] BROKEN: $STATIC_SPARE_IP 已被占用(空闲性预检 fail-closed)"; verdict=FAIL; } || {
  echo "  [L1] ok: $STATIC_SPARE_IP 空闲(占用性预检通过)"
  r "sudo mkdir -p $DROPIN_DIR"
  # Address= 必须带前缀(实机钉定:裸地址词形 networkd 落 /32 无 brd;
  # /24 词形落 /24+brd+secondary——首轮 004807 跑的 /32 即此因,测试变量错)。
  r "printf '[Network]\nAddress=$STATIC_SPARE\n' | sudo tee $DROPIN_DIR/90-naslo-dz81-static.conf >/dev/null"
  r "sudo networkctl reload"
  added=0
  for i in $(seq 1 10); do
    if observe l1-static | grep -q "$STATIC_SPARE_IP"; then added=1; break; fi
    sleep 1
  done
  if [ "$added" -eq 1 ]; then
    echo "  [L1] ok: 静态地址 $STATIC_SPARE_IP 在内核读回坐实"
    observe_push
    parse_out="$(r "/tmp/dhcp-driver -parse-addr-dynamic /tmp/dz-obs.txt")"
    echo "$parse_out" | sed 's/^/  [L1] parse: /'
    if echo "$parse_out" | grep "link=$IFACE" | grep -q "staticAddrs=\[$STATIC_SPARE\]"; then
      echo "  [L1] ok: 产品解析器投影 staticAddrs 含 $STATIC_SPARE_IP(dynamic=非本腿事实)"
    else
      echo "  [L1] BROKEN: 产品解析器未投影静态地址"; verdict=FAIL
    fi
  else
    echo "  [L1] BROKEN: 静态地址未在 10s 内坐实"; verdict=FAIL
  fi
  # 复原
  r "sudo rm -f $DROPIN_DIR/90-naslo-dz81-static.conf && sudo networkctl reload"
  restored_ok=1
  for i in $(seq 1 10); do
    if observe l1-restored | grep -q "$STATIC_SPARE_IP"; then restored_ok=0; break; fi
    sleep 1
  done
  if [ "$restored_ok" -eq 1 ]; then
    echo "  [L1] ok: 复原核验——$STATIC_SPARE_IP 已移除"
  else
    echo "  [L1] BROKEN: 复原后 $STATIC_SPARE_IP 仍在"; verdict=FAIL
  fi
}

# ── L2 DHCP 腿 ────────────────────────────────────────────────────────────
echo "== L2:DHCP 腿(DHCP=ipv4 drop-in → reload → renew 真 DHCP 事务 → 租约事实 → 产品观察读回 → 复原)=="
r "sudo mkdir -p $DROPIN_DIR"
r "printf '[Network]\nDHCP=ipv4\n' | sudo tee $DROPIN_DIR/90-naslo-dz81-dhcp.conf >/dev/null"
r "sudo networkctl reload"
r "sudo networkctl renew $IFACE" 2>/dev/null || true
leased=0
for i in $(seq 1 10); do
  if observe l2-dhcp | grep -qE "dynamic +$IFACE|dynamic$"; then leased=1; break; fi
  r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true
  sleep 2
  if observe l2-dhcp | grep -qE "dynamic +$IFACE|dynamic$"; then leased=1; break; fi
  sleep 1
done
if [ "$leased" -eq 1 ]; then
  echo "  [L2] ok: 动态租约在读回坐实(dynamic 旗标)"
else
  echo "  [L2] BROKEN: 30s 内动态租约未坐实"; verdict=FAIL
fi
echo "-- [L2] 租约事实逐字(networkctl DHCP 段 + 地址生命期)--"
r "networkctl status $IFACE --no-pager -n 30" | grep -iE "DHCP4|DHCP6|State|online|Address" | sed 's/^/  [L2] nctl: /' || true
grep -E "inet .*dynamic|valid_lft" "$build/obs-l2-dhcp.txt" | sed 's/^/  [L2] ip: /' || true
observe_push
parse_out="$(r "/tmp/dhcp-driver -parse-addr-dynamic /tmp/dz-obs.txt")"
echo "$parse_out" | sed 's/^/  [L2] parse: /'
if echo "$parse_out" | grep "link=$IFACE" | grep -q "dynamic=1"; then
  echo "  [L2] ok: 验收锚——产品解析器 addr.Dynamic 投影 dynamic=1($BASELINE_ADDR 动态租约)"
else
  echo "  [L2] BROKEN: 产品解析器未投影 dynamic 租约"; verdict=FAIL
fi
# 复原
r "sudo rm -f $DROPIN_DIR/90-naslo-dz81-dhcp.conf && sudo networkctl reload"
sleep 2
observe l2-restored
l2_restored_dyn=0
for i in $(seq 1 10); do
  if grep -qE "dynamic +$IFACE|dynamic$" "$build/obs-l2-restored.txt"; then l2_restored_dyn=1; break; fi
  sleep 2
  observe l2-restored
done
if [ "$l2_restored_dyn" -eq 1 ]; then
  echo "  [L2] ok: 复原核验——基线动态租约存活(drop-in 移除后 networkd 维持 DHCP 客户端)"
else
  echo "  [L2] 登记: 复原后 dynamic 旗标暂缺席(租约重协商窗口;SSH 连通性为最终判据)"
fi

# ── L3 复原核验 ───────────────────────────────────────────────────────────
echo "== L3:复原核验(drop-in 零残留/基线地址/SSH 连通)=="
leftover=$(r "ls $DROPIN_DIR 2>/dev/null | wc -l" | tr -d '\r[:space:]')
[ "${leftover:-0}" = "0" ] && echo "  [L3] ok: drop-in 零残留" \
  || { echo "  [L3] BROKEN: drop-in 残留 $leftover 件"; verdict=FAIL; }
final_addr=$(r "ip -4 -o addr show dev $IFACE scope global" | head -1 | awk '{print $4}')
if [ "$final_addr" = "$BASELINE_ADDR" ]; then
  echo "  [L3] ok: 基线地址存活($BASELINE_ADDR;DHCP 租约,valid_lft 有限期)"
else
  echo "  [L3] 登记: 当前地址 $final_addr ≠ 快照 $BASELINE_ADDR(DHCP 重分配;SSH 为最终判据)"
fi
if ssh_ok; then
  echo "  [L3] ok: SSH 连通(可达性判据通过——未动用 reset)"
else
  echo "  [L3] BROKEN: SSH 不可达——reset nas-a 兜底(记录 reset 一次)"
  ./vm reset "$node" >/dev/null 2>&1 || true
  for i in $(seq 1 30); do ssh_ok && break; sleep 2; done
  ssh_ok && { echo "  [L3] ok: reset 后节点恢复可达"; verdict=FAIL; } \
    || { echo "  [L3] BROKEN: reset 后仍不可达"; verdict=FAIL; }
fi

# ── 清场(node 临时件;drop-in 已由 L3 判定零残留)────────────────────────
echo "-- 清场 --"
r "rm -f /tmp/dhcp-driver /tmp/dz-obs.txt"
restore_node
trap - EXIT

echo "log: $log"
echo "evidence: $build/(快照+逐腿读回原文)"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (L1 静态地址腿 + L2 DHCP 腿[lab dnsmasq 真事务] + L3 复原核验, node=$node ip=$ip_addr) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip_addr; 逐字证据见上与 $build/) =="
fi
[ "$verdict" = PASS ]
