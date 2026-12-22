#!/usr/bin/env bash
# naslo-ftlq / naslo-iikt VM 配方:btz6 配对 dhcp-disable 计划全流程的真机
# 竖切(nas-a 生产安装态)。把配对词组语义钉到真机:配对门(计划校验期
# typed 拒,零效应)、组合批逐词结算(写后必观察)、有界读回窗、限时回退
# (配置面前提锚 + drop-in 写回/移除反演)、NotEffective 诚实路径。
#
# 真机现实(2026-10-12 nas-a 探钉三轮钉定;naslo-iikt 修复后 R2/R3 由
# 「观察到的失败形态」改为「回归红线」——修复必须让它们成立,本场景
# 到期按红线断言,回退即红):
#   R1  配置变更的 networkctl reload 必清链路上的外来地址(内核级
#       ip addr add 的静态地址,DHCP 仍 yes 时也一样);无配置变更的
#       reload 不动地址。裸 DHCP=no reload 移除一切地址(租约+外来),
#       路由全空——t55k 形态复钉。naslo-iikt 据此把 static-address 词在
#       netplan 布局落 networkd 配置面(Address= drop-in,与 dhcp 词
#       同锚):reload 后静态地址是 networkd 自己的配置而存活。
#   R2  [红线] 配对批 [static-address .50 → dhcp-disable] 落地后:租约
#       确定性消失、静态地址 .50 存活、管理面 SSH 必须存活(经 .50——
#       管理路径迁移,不是原地不动)。修复前 addr-add 词落内核地址,
#       同一批落地即零地址失联(naslo-ftlq 立票事实);本场景把失联
#       判为 L3/L4/L5 的回归红线。
#   R3  [红线] 限时回退到期必须真自愈:前提锚落在配置面证据(本批
#       Address= drop-in 在场——修复前锚在被 reload 清掉的内核地址上,
#       到期 skipped-drift 拦停不能自愈),回退行先恢复 DHCP 再撤静态
#       drop-in;到期宿主执行后结局 rolled-back failed-lines=0、租约
#       恢复、管理面从 .11 回流。
#   R4  systemd-networkd 停机:地址与路由同被清(管理面失联窗),
#       networkctl 以退出码 1 拒连 → 观察面降级(HaveNetworkd=
#       false),配对批在计划期被 fail-closed 拒绝
#       (NETWORK_EVIDENCE_INCOMPLETE,零效应)——诚实降级真路径。
#   R5  NotEffective 的确定性真路径是「上游停答应」:dhcp-enable 需要
#       可证的管理路径(存活推演只认配置面地址,naslo-iikt——内核级
#       桥地址过不了 reload 清算,独词 enable 会被存活门拒),故 enable
#       以配对形态发(static-address 落配置面同批),注入选 virsh
#       net-update --live 摘除本 lab 的 DHCP range(libvirt 重载
#       dnsmasq,链路保持存活;腿内原样加回,持久 XML 不动):enable
#       的 reload 后客户端拿不到应答,有界读回窗(15s)耗尽,
#       NETWORK_INTENT_NOT_EFFECTIVE 如实携带 index+confirmedCount
#       (index=1 confirmedCount=1:配置面静态词是已证前缀)。
#       停 dhcpcd 注入在真机不可达 settle 窗 NotEffective/UNCERTAIN:
#       networkd 即 DHCP 客户端即观察目标,停它得到的是计划期
#       fail-closed 拒(R4)。
#
# 授权与兜底(沿用 dz8.2/t55k 先例):本场景改节点真实网络配置、
# 登记真实 systemd timer、安装产品、virsh net-update --live 瞬态摘除
# 本 lab 的 DHCP range(R5 注入,腿内加回)、停启 systemd-networkd
# (R4 注入,均腿内复原)与临时 dummy 链路(谓词暗态钉定,腿内删除)。
# 执行需用户指令:
#   NASLO_PAIREDHCP_ACK=yes tests/vm/scenarios/network-paired-dhcp-disable-vertical.sh [nas-a]
# 未带 ACK 拒绝执行(exit 2)。改坏由 ./vm reset nas-a 兜底(报告记录)。
#
# 腿序:
#   P0 证据轮开头:节点 identity(指纹/二进制 sha)+ golden 网络栈
#      事实钉定(netplan 布局:生效 .network 在 /run,netplan 源在场
#      且全场景零改动——sha256 前后比对)。golden 不是 netplan 布局
#      则如实停(不 FORCE 重建 golden)。
#   L1 生产安装:install.sh 一次成功(两进程形态:contentd+nas-manager+
#      helper+recovery;naslo-mht4)→ 安装态自洽观察(单元写根、回退目录
#      0750 root:naslo、三常驻服务 active、注册动作含 file.write)
#      ——写后必观察,ACK 不算证据。装前发现态记录(L6 还原判据)。
#      驱动以 naslo-manager(nas-manager 运行身份,helper -allow-uid 的
#      授权调用方账号;主组 naslo)运行——helper socket 0750 root:naslo
#      的组可达性来自生产单元拓扑,场景不自开权限口子。
#   L2 不配对裸词真机 typed 拒(零效应):裸 disable、次序颠倒
#      (disable 在前)各一臂,均 NETWORK_REMOTE_DHCP_DISABLE_UNPAIRED;
#      零效应逐项核验(无地址/drop-in/timer/台账,SSH 存活)。
#   L3 配对批·确认臂(R2 红线):[static .50 → dhcp-disable] 同批先加
#      后关;结算=租约确定性消失(有界读回窗,产品回执 ok + 内核
#      读回一致);真机世界读回(静态 .50 存活、两个 drop-in 逐字、
#      netplan 源未动、Network File 不变);SSH 经 .50 存活(红线);
#      §10「用户从新地址确认」经 .50 SSH 执行 → 定时回退撤销
#      (rollback-cancelled/台账 confirmed/到期不回退)。
#   L4 配对批·回退臂(不确认):到期宿主定时单元执行回退脚本——
#      R3 红线:结局 rolled-back failed-lines=0,回退真自愈(先恢复
#      DHCP 再撤静态 drop-in;租约恢复、管理面从 .11 回流、.50 与
#      addr drop-in 消失);修复前的 skipped-drift 拦停形态即回归。
#      回退脚本字节存档;dhcp_lease_present 谓词行为在真机三态钉定
#      (无地址暗链路=1/lo=1/租约在场=0,谓词字节取自真实渲染脚本)。
#   L5 NotEffective 臂(R5 注入):配对批拿无租约态(确认撤销回退)→
#      摘 lab DHCP range(virsh net-update --live,腿内加回)→ 配对
#      enable([static .60 → dhcp-enable];enable 的 reload 清内核级
#      外来地址 R1,存活推演只认配置面)→ 有界读回窗耗尽 →
#      NETWORK_INTENT_NOT_EFFECTIVE(index 1,confirmedCount 1)→
#      range 恢复 → 租约重取 → 复原。
#   L6 计划期 fail-closed 臂(R4 注入):stop systemd-networkd(地址
#      路由 flush 坐实)→ 配对批 NETWORK_EVIDENCE_INCOMPLETE 零效应
#      拒(无地址/drop-in/timer/台账)→ restart → 租约与管理面复原。
#   L7 复原核验与还原:路由表逐字(renew 收敛窗容忍)、netplan 源
#      sha 逐字、无遗留 timer/drop-in/台账;按发现态还原装机(装前
#      无产品安装则 uninstall --purge-data 还原裸节点)。
#
# 跨检出运行(单 lab 绑定主检出,同 rollback-vertical):lab 属于持有
# 它的 tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
set -euo pipefail

if [ "${NASLO_PAIREDHCP_ACK:-}" != "yes" ]; then
  echo "拒绝执行:本场景改节点真实网络配置、登记真实 systemd timer、安装产品,"
  echo "并短暂断开节点链路与停启 systemd-networkd(均腿内复原)。"
  echo "执行需用户指令:NASLO_PAIREDHCP_ACK=yes tests/vm/scenarios/network-paired-dhcp-disable-vertical.sh [nas-a]"
  exit 2
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/paireddhcp-$ts"
log="$vm_dir/build/network-paired-dhcp-disable-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario network-paired-dhcp-disable (naslo-ftlq / naslo-btz6 真机腿), node: $node, ts: $ts =="
echo "vm_dir: $vm_dir"
echo "src repo: $repo"

for t in go ssh scp python3 virsh sha256sum; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity(证据轮开头,指纹与二进制 sha 留档比对)--"
./vm identity "$node" | tee "$build/identity-start.txt"
grep -q '^golden=nas-core$' "$build/identity-start.txt" || { echo "P0 FAIL: 节点 golden 不是 nas-core,停"; exit 2; }
grep -q '^golden_fp=.\+' "$build/identity-start.txt" || { echo "P0 FAIL: golden 指纹缺席,停"; exit 2; }

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=4 -o BatchMode=yes)
remote="naslab@$ip"
r() { ./vm exec "$node" "$@"; }
IFACE=enp1s0
NODE_MAC=52:54:00:77:00:11        # nas-a 的 MAC(config/network.xml.tpl 同源)
BASE_ADDR=192.168.79.11/24
STATIC_ADDR=192.168.79.50/24     # 配对批的静态词(与域单测同址)
STATIC_HOST="${STATIC_ADDR%/*}"  # 配对批后的管理路径(naslo-iikt R2 红线)
STATIC_ADDR_60=192.168.79.60/24  # L5 配对 enable 的静态词
STATIC_HOST_60="${STATIC_ADDR_60%/*}"
DELAY_CONFIRM=45                 # 确认臂窗(秒)
DELAY_ROLLBACK=40                # 回退臂窗(秒)
WR_WINDOW=15                     # networkd 介导结算窗(域内 netdSettleWindow,只作注释;等待以腿内探测定)
# 生产安装态的固定面(install.sh/unit 的部署裁决,not 场景自定):
HELPER_SOCK=/run/naslo/helper.sock
ROLLBACK_ROOT=/var/lib/naslo-net-rollback # naslo-2lq3:root 属主祖先链下,不进业务进程持属主的状态目录
LEGACY_ROLLBACK_ROOT=/var/lib/naslo/net-rollback # 旧布局根(naslo-2lq3 迁移面:L1 钉其缺席)
DROPIN_DIR="/run/systemd/network/10-netplan-enp1s0.network.d"
DROPIN_FILE="$DROPIN_DIR/naslo-dhcp.conf"
addr_dropin_path() {
  local cidr="$1" digest
  digest="$(printf '%s' "$cidr" | sha256sum | awk '{print $1}')"
  printf '%s/naslo-addr-%s.conf' "$DROPIN_DIR" "$digest"
}
ADDR_DROPIN_FILE="$(addr_dropin_path "$STATIC_ADDR")"
ADDR_DROPIN_FILE_60="$(addr_dropin_path "$STATIC_ADDR_60")"
NET_FILE_EXPECT="/run/systemd/network/10-netplan-enp1s0.network"
STATE_DIR=/var/lib/naslo-manager/ftlq-state # 驱动台账目录(驱动自建 MkdirAll;两进程拓扑下网络域归 nas-manager,目录取其数据目录同形状)
NETPLAN_YAML=/etc/netplan/50-cloud-init.yaml
# L5 注入面:lab 网络的 DHCP range(取值与 config/network.xml.tpl 同源;
# 仅 --live 摘除/恢复,持久 XML 不动)。
[ -f "$vm_dir/config.env" ] && . "$vm_dir/config.env"
LAB_NET="${NAS_LAB_NET_NAME:-naslo-lab}"
LAB_DHCP_START="${NAS_LAB_NET_PREFIX:-192.168.79}.100"
LAB_DHCP_END="${NAS_LAB_NET_PREFIX:-192.168.79}.200"

# SSH 可达性判据(host→node;断联窗的失联/恢复证据)。限时包死:
# 地址被清后挂在死传输上的探测要等 TCP 重传(dz8.2 实测定长悬挂)。
ssh_ok() { timeout 8 ./vm exec "$node" 'true' >/dev/null 2>&1; }

# SSH 经静态地址的可达性(naslo-iikt R2 红线判据:配对批后管理
# 路径迁移到配置面静态地址,host 与静态地址同 lab 子网直连可达)。
ssh_static_ok() { timeout 8 ssh "${SSH_OPTS[@]}" "naslab@$STATIC_HOST" 'true' >/dev/null 2>&1; }
ssh60_ok() { timeout 8 ssh "${SSH_OPTS[@]}" "naslab@$STATIC_HOST_60" 'true' >/dev/null 2>&1; }
# 经 .50 的远程执行(§10「用户从新地址确认」的执行路径)。
r50() { timeout 30 ssh "${SSH_OPTS[@]}" "naslab@$STATIC_HOST" "$@"; }

# ga_exec <命令> [超时秒] — qemu-guest-agent 带外执行(golden 预配 agent,
# 根身份;断联窗的唯一编排通道,t55k/dz8.2 同纪律:编排不得被断联杀死)。
ga_exec() {
  local cmd="$1" tmo="${2:-60}"
  GA_CMD="$cmd" GA_TMO="$tmo" GA_DOM="naslo-$node" python3 - <<'PY'
import json, os, subprocess, sys, base64, time
cmd = os.environ["GA_CMD"]; tmo = int(os.environ["GA_TMO"]); dom = os.environ["GA_DOM"]
def ga(payload):
    r = subprocess.run(["virsh", "-c", "qemu:///system", "qemu-agent-command", dom,
                        json.dumps(payload)], capture_output=True, text=True)
    if r.returncode != 0:
        sys.stderr.write("ga error: %s%s" % (r.stdout, r.stderr)); sys.exit(3)
    return json.loads(r.stdout)
pid = ga({"execute": "guest-exec",
          "arguments": {"path": "/bin/sh", "arg": ["-c", cmd], "capture-output": True}})["return"]["pid"]
deadline = time.time() + tmo
while time.time() < deadline:
    st = ga({"execute": "guest-exec-status", "arguments": {"pid": pid}})["return"]
    if st.get("exited"):
        out = base64.b64decode(st.get("out-data", "")).decode(errors="replace")
        err = base64.b64decode(st.get("err-data", "")).decode(errors="replace")
        sys.stdout.write(out + err)
        sys.exit(st.get("exitcode", 1))
    time.sleep(1)
sys.stderr.write("ga_exec: timeout after %ss\n" % tmo)
sys.exit(124)
PY
}

# 带外等待租约(dhcp 词复原后租约重取需要真 DHCP 事务时间)。
ga_wait_lease() { ga_exec "for i in \$(seq 1 40); do ip -4 -o addr show dev $IFACE 2>/dev/null | grep -q dynamic && exit 0; sleep 1; done; exit 1" 60; }

# L5 注入的兜底:lab DHCP range + nas-a 的 host 预留的幂等恢复(仅 live;
# 持久 XML 全程不动)。两者都必须恢复:MAC 预留不依赖池即可应答——只删
# range 挡不住预留地址的应答(实测钉定)。
ensure_lab_dhcp() {
  if ! virsh -c qemu:///system net-dumpxml "$LAB_NET" 2>/dev/null | grep -q "range start='$LAB_DHCP_START'"; then
    virsh -c qemu:///system net-update "$LAB_NET" add ip-dhcp-range \
      --xml "<range start='$LAB_DHCP_START' end='$LAB_DHCP_END'/>" --live >/dev/null 2>&1 || true
  fi
  if ! virsh -c qemu:///system net-dumpxml "$LAB_NET" 2>/dev/null | grep -q "mac='$NODE_MAC'"; then
    virsh -c qemu:///system net-update "$LAB_NET" add ip-dhcp-host \
      --xml "<host mac='$NODE_MAC' name='nas-a' ip='${LAB_DHCP_START%.*}.11'/>" --live >/dev/null 2>&1 || true
  fi
}

# 兜底复原(EXIT trap;幂等):lab DHCP range 恢复、补主地址、清理
# drop-in(dhcp+addr 两件都在 $DROPIN_DIR 下)、停遗留 timer、networkd
# 拉起、链路接回。失败现场(/tmp/ftlq-*、台账、结局标记)刻意保留给
# 取证——成功路径才清场。
cleanup_node() {
  ensure_lab_dhcp
  ./vm net connect "$node" >/dev/null 2>&1 || true
  ga_exec "systemctl is-active --quiet systemd-networkd || systemctl start systemd-networkd.socket systemd-networkd; true" 45 >/dev/null 2>&1 || true
  ga_exec "rm -rf $DROPIN_DIR && networkctl reload" 45 >/dev/null 2>&1 || true
  "$vm_dir/vm" exec "$node" "sudo ip addr show dev $IFACE | grep -q ' $BASE_ADDR ' || sudo ip addr add $BASE_ADDR dev $IFACE" >/dev/null 2>&1 || true
  "$vm_dir/vm" exec "$node" "sudo systemctl stop 'naslo-net-rollback-*' 2>/dev/null; sudo ip addr del $STATIC_ADDR dev $IFACE 2>/dev/null; sudo ip addr del ${STATIC_ADDR_60%/*} dev $IFACE 2>/dev/null; sudo networkctl reload 2>/dev/null; true" >/dev/null 2>&1 || true
}
trap cleanup_node EXIT

# ── P0 golden 网络栈事实钉定 + 基线快照 ──────────────────────────────────
ssh_ok || { echo "节点不可达(执行前)——无快照可依,停"; exit 2; }
echo "== P0 golden 网络栈事实(netplan 布局判据)=="
r "networkctl list --no-pager" | sed 's/^/  list: /'
P0_NET_FILE="$(r "networkctl status $IFACE --no-pager" | grep 'Network File:' | awk '{print $3}' || true)"
echo "  Network File: $P0_NET_FILE"
[ "$P0_NET_FILE" = "$NET_FILE_EXPECT" ] || { echo "P0 FAIL: 生效 .network 不是 $NET_FILE_EXPECT(golden 网络栈与 t55k/btz6 钉定形态不符),停"; exit 2; }
P0_NETPLAN_N="$(r "ls /etc/netplan/*.yaml 2>/dev/null | wc -l")"
[ "$P0_NETPLAN_N" -ge 1 ] || { echo "P0 FAIL: /etc/netplan 无 yaml(netplan 布局不成立),停"; exit 2; }
r "sudo test ! -e $DROPIN_DIR && echo '  precheck: drop-in dir absent(装机态)' || echo '  precheck: drop-in dir 存在(前轮残留;L1 装机后由复原段清理)' || true"
r "sudo test ! -e $STATE_DIR/pending-rollback.json && echo '  precheck: 台账缺席(装机态)' || echo '  precheck: 台账存在(前轮残留;L1 清理)' || true"

echo "== 基线快照(地址/路由/networkd 逐字 + netplan 源 sha)=="
r "ip addr show" > "$build/baseline-ip-addr.txt"
r "ip route show" > "$build/baseline-ip-route.txt"
r "networkctl status $IFACE --no-pager" > "$build/baseline-networkctl.txt" 2>/dev/null || true
grep -E "inet .*global" "$build/baseline-ip-addr.txt" | sed 's/^/  snap: /'
grep -q " $BASE_ADDR " "$build/baseline-ip-addr.txt" || { echo "基线缺主地址 $BASE_ADDR,停"; exit 2; }
BASELINE_ROUTE_SHA="$(sha256sum "$build/baseline-ip-route.txt" | awk '{print $1}')"
NETPLAN_SHA0="$(r "sudo sha256sum $NETPLAN_YAML" | awk '{print $1}')"
echo "  netplan yaml sha256: $NETPLAN_SHA0"

# DHCP 租约续满(满窗起点;dhcvert/rollbackvert 先例)。
echo "== renew 租约(满窗)=="
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true
sleep 2
r "ip addr show dev $IFACE" > "$build/after-renew-addr.txt"
grep -q " $BASE_ADDR " "$build/after-renew-addr.txt" || { echo "renew 后主地址缺席,停"; exit 2; }
grep -q "dynamic" "$build/after-renew-addr.txt" || { echo "renew 后租约(dynamic 旗标)缺席,停"; exit 2; }

# 装前发现态(L7 还原判据):装前节点是否已有产品安装(两进程形态以
# contentd.service 为准;uninstall 面对称覆盖全部四单元)。
PRE_INSTALLED=$(r "systemctl cat contentd.service >/dev/null 2>&1 && echo yes || echo no")
echo "pre-install: contentd.service present=$PRE_INSTALLED"

# ── 构建:SRC_REPO HEAD 快照 + 被测写集整目录叠加,编译三程序 + 驱动 ─────
echo "build: git archive HEAD 快照 + 网络写集叠加(domain/network、helper、"
echo "       nas-helper 主、scripts/ 全树——被测代码一律取自 $repo;两进程部署"
echo "       形态(naslo-mht4)按 install.sh 装 contentd+nas-manager+helper)"
snapshot="$vm_dir/build/src-head-ftlq"
rm -rf "$snapshot"; mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
for d in internal/domain/network internal/helper cmd/nas-helper; do
  rm -rf "$snapshot/$d"
  mkdir -p "$snapshot/$d"
  cp "$repo/$d/"*.go "$snapshot/$d/" 2>/dev/null || true
  # 子目录(testdata 等)不进构建;非 Go 产物不进。
done
rm -rf "$snapshot/scripts"
cp -r "$repo/scripts" "$snapshot/scripts"
if [ -f "$repo/go.mod" ] && ! cmp -s "$repo/go.mod" "$snapshot/go.mod"; then
  cp "$repo/go.mod" "$snapshot/go.mod"; cp "$repo/go.sum" "$snapshot/go.sum"
fi
cat > "$build/_ftlq-driver-src.go" <<'DRV_EOF'
package main

// _ftlq-driver-src.go — network-paired-dhcp-disable-vertical.sh 的域编排
// 驱动(临时产物,build/ 不入 git;_ 前缀 go 工具不收录,运行前复制为
// 无前缀临时名再 go build)。import 生产代码的导出面,是产品逻辑的测试
// 侧消费(同 dz82-driver):
//   internal/domain/network.RemoteChange            — 远程修改安全流程(被测:配对门/台账/限时回退)
//   internal/domain/network.HelperApplier           — 执行腿(dhcp 词直发:L5/复原)
//   internal/domain/network.HelperRollbackScheduler — helper 介导定时回退
//   internal/helper.Client                          — helper 协议真客户端
// 用法:
//   ftlq-driver -mode apply   -socket S -state D -root R -delay N -link L [-add-addr C] [-dhcp disable|enable] [-dhcp-first]
//   ftlq-driver -mode dhcp    -socket S -state D -link L [-dhcp enable|disable] [-add-addr C]
//   ftlq-driver -mode confirm -socket S -state D -root R -digest HEX
//   ftlq-driver -mode pending -socket S -state D -root R
// 输出一行 JSON:{"ok":..,"error":{"code","reason","index","confirmedCount"},"receipt":..}
//
// 台账目录由驱动自建(os.MkdirAll 0700,两进程装配同款)——场景不代
// 建目录(naslo-t55k:手工建目录正是被删除的缺陷步)。
import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"naslo/internal/domain/network"
	"naslo/internal/errs"
	"naslo/internal/helper"
)

func main() {
	mode := flag.String("mode", "", "apply|dhcp|confirm|pending")
	socket := flag.String("socket", "", "helper socket 路径")
	state := flag.String("state", "", "台账目录")
	root := flag.String("root", "", "回退产物根")
	delay := flag.Int("delay", 45, "确认窗秒")
	link := flag.String("link", "enp1s0", "目标链路")
	addAddr := flag.String("add-addr", "", "要添加的静态地址(CIDR)")
	dhcpWord := flag.String("dhcp", "enable", "dhcp 意图词:enable|disable")
	dhcpFirst := flag.Bool("dhcp-first", false, "apply 批内把 dhcp 词排在地址前(次序颠倒臂)")
	digest := flag.String("digest", "", "确认的 plan digest")
	flag.Parse()

	// 观察命令类注册(HostSource 的证据通道;进程内一次)。
	network.RegisterCommandClasses(network.DefaultTools())
	client := helper.NewClient(*socket)
	if err := os.MkdirAll(*state, 0o700); err != nil {
		die(err)
	}

	applier, err := network.NewHelperApplier(network.HelperApplierDeps{Caller: client, Source: network.HostSource{}})
	if err != nil {
		die(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	switch *mode {
	case "apply":
		sched, err := network.NewHelperRollbackScheduler(client, *root)
		if err != nil {
			die(err)
		}
		records, err := network.NewFileRollbackRecordStore(filepath.Join(*state, "pending-rollback.json"))
		if err != nil {
			die(err)
		}
		rc, err := network.NewRemoteChange(network.RemoteChangeDeps{
			Applier: applier, Scheduler: sched, Source: network.HostSource{}, Records: records,
			DelaySeconds: *delay,
			ScriptPath:   func(d string) string { return helper.RollbackScriptPath(*root, d) },
			OutcomePath:  func(d string) string { return helper.RollbackOutcomePath(*root, d) },
		})
		if err != nil {
			die(err)
		}
		var intents []network.Intent
		mkDisable := network.Intent{Kind: network.IntentKindDHCPDisable, Link: *link}
		mkEnable := network.Intent{Kind: network.IntentKindDHCPEnable, Link: *link}
		mkAdd := network.Intent{Kind: network.IntentKindAddrAdd, Link: *link, Addr: *addAddr}
		switch {
		case *dhcpWord == "disable" && *addAddr != "" && *dhcpFirst:
			intents = []network.Intent{mkDisable, mkAdd}
		case *dhcpWord == "disable" && *addAddr != "":
			intents = []network.Intent{mkAdd, mkDisable}
		case *dhcpWord == "disable":
			intents = []network.Intent{mkDisable}
		// enable 的配对形(R5;naslo-iikt):enable 的 reload 清内核级
		// 外来地址,存活推演只认配置面——独词 enable 在只有内核静态
		// 管理地址的链路上会被存活门拒,配对 static-address 同批落地。
		case *dhcpWord == "enable" && *addAddr != "":
			intents = []network.Intent{mkAdd, mkEnable}
		case *addAddr != "":
			intents = []network.Intent{mkAdd}
		default:
			die(fmt.Errorf("apply mode requires -add-addr and/or -dhcp disable"))
		}
		rec, aerr := rc.Apply(ctx, intents, true)
		if aerr != nil {
			emitTyped(aerr)
			return
		}
		emit(true, nil, rec)
	case "dhcp":
		kind := network.IntentKindDHCPEnable
		if *dhcpWord == "disable" {
			kind = network.IntentKindDHCPDisable
		}
		var intents []network.Intent
		if *addAddr != "" {
			// 配对形(执行腿直发,不经 RemoteChange 台账——R5 的
			// NotEffective 臂要的就是无台账的诚实三态)。
			intents = []network.Intent{
				{Kind: network.IntentKindAddrAdd, Link: *link, Addr: *addAddr},
				{Kind: kind, Link: *link},
			}
		} else {
			intents = []network.Intent{{Kind: kind, Link: *link}}
		}
		plan := network.ApplyPlan{Intents: intents, PlanDigest: network.PlanDigest(intents)}
		rec, aerr := applier.Apply(ctx, plan)
		if aerr != nil {
			emitTyped(aerr)
			return
		}
		emit(true, nil, rec)
	case "confirm":
		sched, err := network.NewHelperRollbackScheduler(client, *root)
		if err != nil {
			die(err)
		}
		records, err := network.NewFileRollbackRecordStore(filepath.Join(*state, "pending-rollback.json"))
		if err != nil {
			die(err)
		}
		rc, err := network.NewRemoteChange(network.RemoteChangeDeps{
			Applier: applier, Scheduler: sched, Source: network.HostSource{}, Records: records,
			ScriptPath:  func(d string) string { return helper.RollbackScriptPath(*root, d) },
			OutcomePath: func(d string) string { return helper.RollbackOutcomePath(*root, d) },
		})
		if err != nil {
			die(err)
		}
		got, cerr := rc.Confirm(ctx, *digest)
		if cerr != nil {
			emitTyped(cerr)
			return
		}
		emit(true, nil, got)
	case "pending":
		sched, err := network.NewHelperRollbackScheduler(client, *root)
		if err != nil {
			die(err)
		}
		records, err := network.NewFileRollbackRecordStore(filepath.Join(*state, "pending-rollback.json"))
		if err != nil {
			die(err)
		}
		rc, err := network.NewRemoteChange(network.RemoteChangeDeps{
			Applier: applier, Scheduler: sched, Source: network.HostSource{}, Records: records,
			ScriptPath:  func(d string) string { return helper.RollbackScriptPath(*root, d) },
			OutcomePath: func(d string) string { return helper.RollbackOutcomePath(*root, d) },
		})
		if err != nil {
			die(err)
		}
		got, perr := rc.Pending(ctx)
		if perr != nil {
			emitTyped(perr)
			return
		}
		emit(true, nil, got)
	default:
		die(fmt.Errorf("unknown mode %q", *mode))
	}
}

func die(err error) {
	emitTyped(err)
	os.Exit(1)
}

// emitTyped 把 typed 错误折成一行 JSON(code/reason/index/confirmedCount
// 机器可 grep;组合词批的诚实结算携带下标与已确认前缀)。naslo-ynh2:
// Schedule 失败的底层 typed 拒绝(causeCode/causeReason,rollback.go
// wrapScheduleFailure 透传)一并折入——修前 wire 只剩
// NETWORK_ROLLBACK_SCHEDULE_UNCONFIRMED 一个字,实机归因无证据面。
func emitTyped(err error) {
	var e *errs.Error
	if errors.As(err, &e) {
		d := map[string]string{"code": string(e.Code)}
		if v := e.Details["reason"]; v != "" {
			d["reason"] = v
		}
		if v := e.Details["index"]; v != "" {
			d["index"] = v
		}
		if v := e.Details["confirmedCount"]; v != "" {
			d["confirmedCount"] = v
		}
		if v := e.Details["causeCode"]; v != "" {
			d["causeCode"] = v
		}
		if v := e.Details["causeReason"]; v != "" {
			d["causeReason"] = v
		}
		emit(false, d, nil)
		return
	}
	emit(false, map[string]string{"code": "UNCLASSIFIED", "reason": err.Error()}, nil)
}

func emit(ok bool, errInfo map[string]string, receipt any) {
	out := map[string]any{"ok": ok, "error": errInfo, "receipt": receipt}
	blob, merr := json.Marshal(out)
	if merr != nil {
		fmt.Println(`{"ok":false,"error":{"code":"MARSHAL","reason":"marshal failed"}}`)
		return
	}
	fmt.Println(string(blob))
}
DRV_EOF

drv_src="$snapshot/ftlq-driver-main.go"
cp "$build/_ftlq-driver-src.go" "$drv_src"
# 驱动源复制进快照模块树内编译(internal 包规则只放行模块内代码)。
(
  cd "$snapshot"
  go build -trimpath -buildvcs=false -o "$build/ftlq-driver" ./ftlq-driver-main.go
) || { echo "驱动编译失败,停"; exit 2; }
(
  cd "$snapshot"
  go build -trimpath -buildvcs=false -o "$build/bin/" ./cmd/contentd ./cmd/nas-manager ./cmd/nas-helper ./cmd/nas-recovery
) || { echo "四程序编译失败,停"; exit 2; }
rm -f "$drv_src"
echo "build: ok"

# ── L1 生产安装 + 安装态自洽观察 ──────────────────────────────────────────
echo "== L1 生产安装(install.sh;helper 以生产单元 flags 运行,零手工步)=="
# 轮前重置:驱动产物/临时安装包/驱动台账;回退根上的上轮 settled 脚本与
# 结局标记一并清(naslo-riqx 的同 digest 冲突门保护 pending 登记不跨轮
# 继承——前轮 L3/L4 的 settled 残留若不清,本轮同批同 digest 重登记必吃
# typed SCRIPT_CONFLICT)。L2 的零效应断言(无 timer/台账)不受影响。
r "sudo rm -rf /tmp/ftlq-driver /tmp/ftlq-l*.json /tmp/naslo-install-pkg $STATE_DIR" 2>/dev/null || true
r "sudo sh -c 'rm -f $ROLLBACK_ROOT/*.outcome $ROLLBACK_ROOT/*.sh'" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" "$build/ftlq-driver" "$remote:/tmp/ftlq-driver"
r 'chmod 755 /tmp/ftlq-driver'
# 安装包(scripts/ 全树 + 三程序)宿主侧打包、scp 单文件上节点。
( cd "$snapshot" && tar -czf "$build/naslo-install-pkg.tgz" -C "$snapshot" scripts -C "$build" bin )
scp -q "${SSH_OPTS[@]}" "$build/naslo-install-pkg.tgz" "$remote:/tmp/naslo-install-pkg.tgz"
r "sudo rm -rf /tmp/naslo-install-pkg && sudo mkdir -p /tmp/naslo-install-pkg && sudo tar -C /tmp/naslo-install-pkg -xzf /tmp/naslo-install-pkg.tgz"
r "sudo bash /tmp/naslo-install-pkg/scripts/install.sh --bin-dir /tmp/naslo-install-pkg/bin" \
  || { echo "L1 FAIL: install.sh 非零退出"; exit 2; }

echo "-- L1 安装态自洽观察(写后必观察,ACK 不算证据)--"
UNIT_EXEC=$(r "systemctl cat nas-helper.service --no-pager" | grep '^ExecStart=' || true)
echo "  ExecStart: $UNIT_EXEC"
echo "$UNIT_EXEC" | grep -q -- "-write-root /etc/systemd/network" || { echo "L1 FAIL: 生产单元缺 DHCP drop-in 写根"; exit 2; }
# naslo-ktgq:回退产物根必须是**非**写根(脚本内容经 rollback.schedule
# 词表门由 helper 自行落盘)。
if echo "$UNIT_EXEC" | grep -q -- "-write-root $ROLLBACK_ROOT"; then
  echo "L1 FAIL: 回退产物根 $ROLLBACK_ROOT 不得再是 file.write 写根(naslo-ktgq)"; exit 2
fi
RB_STAT=$(r "sudo stat -c '%04a %U:%G' $ROLLBACK_ROOT" 2>/dev/null || true)
echo "  rollback dir: $ROLLBACK_ROOT → $RB_STAT"
[ "$RB_STAT" = "0750 root:naslo" ] || { echo "L1 FAIL: 回退目录观察值异常: $RB_STAT（期望 0750 root:naslo）"; exit 2; }
# naslo-2lq3:回退根在 root 属主祖先链下——schedule 写门的祖先属主纪律
# (naslo-gd7h)要求链上级属主 ∈ {root, helper euid};把根放进业务 uid 持
# 属主的服务状态目录(StateDirectory)每次 Schedule 恒 ROOT_UNPROTECTED。
# 这里钉实机祖先形状与旧根缺席(迁移已摘除,不双读)。
VARLIB_STAT=$(r "sudo stat -c '%04a %U:%G' /var/lib" 2>/dev/null || true)
echo "  rollback ancestor: /var/lib → $VARLIB_STAT"
[ "$VARLIB_STAT" = "0755 root:root" ] || { echo "L1 FAIL: 回退根祖先 /var/lib 观察值异常: $VARLIB_STAT（期望 0755 root:root,naslo-2lq3 布局裁决）"; exit 2; }
r "sudo test ! -e $LEGACY_ROLLBACK_ROOT" || { echo "L1 FAIL: 旧布局回退根 $LEGACY_ROLLBACK_ROOT 仍在(naslo-2lq3 迁移未摘除)"; exit 2; }
echo "  旧布局回退根缺席(迁移面干净)"
ACTIVE=$(r "systemctl is-active nas-helper.service contentd.service nas-manager.service; true" | tr '\n' ' ')
echo "  active: $ACTIVE"
echo "$ACTIVE" | grep -q "active" || { echo "L1 FAIL: 服务未 active"; exit 2; }
FW=$(r "sudo journalctl -u nas-helper.service -n 30 --no-pager | grep -o 'file.write' | head -1" || true)
[ "$FW" = "file.write" ] || { echo "L1 FAIL: helper 注册动作不含 file.write（生产面仍无受控写）"; exit 2; }
echo "  helper 注册动作含 file.write（journal 逐字在案）"
echo "L1 PASS"

# ── L2 不配对裸词真机 typed 拒(零效应)──────────────────────────────────
echo "== L2 不配对 dhcp-disable:计划校验期 typed 拒(零效应)=="
reject_arm() {
  local label="$1"; shift
  local got
  got=$(r "sudo -u naslo-manager /tmp/ftlq-driver -mode apply -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -delay $DELAY_CONFIRM -link $IFACE $*" 2>&1)
  echo "  L2 $label: $got"
  echo "$got" | grep -q '"ok":false' || { echo "L2 FAIL($label): 未被拒绝: $got"; exit 2; }
  echo "$got" | grep -q '"code":"NETWORK_APPLY_BLOCKED"' || { echo "L2 FAIL($label): 码不是 NETWORK_APPLY_BLOCKED: $got"; exit 2; }
  echo "$got" | grep -q '"reason":"NETWORK_REMOTE_DHCP_DISABLE_UNPAIRED"' || { echo "L2 FAIL($label): reason 不是 NETWORK_REMOTE_DHCP_DISABLE_UNPAIRED: $got"; exit 2; }
  echo "$got" | grep -q '"index":"0"' || { echo "L2 FAIL($label): 拒绝未携带 index=0: $got"; exit 2; }
}
reject_arm "裸词" "-dhcp disable"
reject_arm "次序颠倒" "-dhcp disable -add-addr $STATIC_ADDR -dhcp-first"
echo "-- L2 零效应逐项核验(拒绝零网络效应,逐项坐实)--"
r "ip -4 -o addr show dev $IFACE | grep -q ' $STATIC_ADDR ' && exit 1 || exit 0" || { echo "L2 FAIL: 静态地址落了(拒绝带效应)"; exit 2; }
r "sudo test ! -e $DROPIN_DIR" || { echo "L2 FAIL: drop-in 目录被写(拒绝带效应)"; exit 2; }
[ "$(r "systemctl list-timers --all --no-pager | grep -c naslo-net-rollback || true")" = "0" ] || { echo "L2 FAIL: 遗留回退 timer"; exit 2; }
r "sudo test ! -e $STATE_DIR/pending-rollback.json" || { echo "L2 FAIL: 台账被写(拒绝带效应)"; exit 2; }
ssh_ok || { echo "L2 FAIL: 管理面失联(拒绝带效应)"; exit 2; }
echo "  L2: 无地址/drop-in/timer/台账,SSH 存活——零效应可证"
echo "L2 PASS"

# ── L3 配对批·确认臂(naslo-iikt R2 红线:配置面静态存活,SSH 全程在线)──
echo "== L3 配对批确认臂:[static $STATIC_ADDR → dhcp-disable],窗 ${DELAY_CONFIRM}s =="
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true; sleep 2
# naslo-ynh2:journal 取证基线——apply 前的 helper/nas-manager journal 游标落盘,
# 失败复钉时窗口内逐字可查(修前 qbp6 轮 journal 随节点重装丢失,归因无证据)。
L3_JCURSOR=$(r "date '+%Y-%m-%d %H:%M:%S'" || true)
echo "  L3 journal cursor(before apply): $L3_JCURSOR"
echo "-- 发起 apply(setsid 脱离 SSH 会话;disable 落地时租约地址 .11 被移除,"
echo "   会话按设计中断,编排不得被杀;管理路径迁往配置面静态 .50)--"
r "sudo sh -c 'sudo -u naslo-manager setsid nohup /tmp/ftlq-driver -mode apply -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -delay $DELAY_CONFIRM -link $IFACE -add-addr $STATIC_ADDR -dhcp disable > /tmp/ftlq-l3.json 2>&1 & echo driver-started'" >/dev/null
L3R=""
for i in $(seq 1 60); do
  L3R=$(ga_exec "cat /tmp/ftlq-l3.json 2>/dev/null" 30 || true)
  printf '%s' "$L3R" | grep -q '"ok"' && break
  sleep 2
done
echo "  L3 apply: $L3R"
if ! printf '%s' "$L3R" | grep -q '"ok":true'; then
  # 失败面取证(naslo-ynh2):apply 窗口内的 helper/nas-manager journal 逐字入证——
  # Schedule 拒绝的底层 reason(词表门/冲突/query 非 pending)在 helper 侧。
  echo "  L3 FAIL journal window (helper, since $L3_JCURSOR):"
  r "sudo journalctl -u nas-helper.service --since '$L3_JCURSOR' --no-pager | tail -40" || true
  echo "  L3 FAIL journal window (nas-manager, since $L3_JCURSOR):"
  r "sudo journalctl -u nas-manager.service --since '$L3_JCURSOR' --no-pager | grep -iE 'rollback|network' | tail -20" || true
  echo "L3 FAIL: 配对批未成功结算: $L3R"; exit 2
fi
L3_DIGEST=$(echo "$L3R" | grep -o '"planDigest":"[0-9a-f]*"' | head -1 | cut -d'"' -f4)
[ -n "$L3_DIGEST" ] || { echo "L3 FAIL: 回执缺 digest"; exit 2; }
echo "  L3 digest: $L3_DIGEST"
L3PEND=$(ga_exec "sudo -u naslo-manager /tmp/ftlq-driver -mode pending -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT" 60 || true)
echo "  L3 pending(apply 后): $L3PEND"
echo "$L3PEND" | grep -q '"state":"scheduled"' || { echo "L3 FAIL: 台账不在 scheduled"; exit 2; }
echo "-- 结算读回(写后必观察;R2 红线世界逐项坐实)--"
DYN=$(ga_exec "ip -4 -o addr show dev $IFACE" 30 || true)
if echo "$DYN" | grep -q " dynamic"; then echo "L3 FAIL: 结算后动态租约仍在"; exit 2; fi
echo "  L3: 动态租约确定性消失(有界读回窗结算;产品回执 ok 与内核读回一致)"
L3ADDR=$(ga_exec "ip -4 -o addr show dev $IFACE | grep -c inet || true" 30)
L3ADDR=$(echo "$L3ADDR" | tr -d '[:space:]')
echo "  L3: 链路 inet 地址数 = $L3ADDR(R2 红线:配置面静态存活——reload 清的只是内核级外来地址)"
[ "$L3ADDR" = "1" ] || { echo "L3 FAIL: 链路地址数非 1(R2 红线:配对静态必须存活)"; exit 2; }
ga_exec "ip -4 -o addr show dev $IFACE | grep -q ' $STATIC_HOST/24 '" 30 || { echo "L3 FAIL: 配对静态 .50 读回缺席"; exit 2; }
DROPIN_CONTENT=$(ga_exec "sudo cat $DROPIN_FILE" 30 || true)
echo "  L3 dhcp drop-in: $(echo "$DROPIN_CONTENT" | tr '\n' '|')"
[ "$DROPIN_CONTENT" = "[Network]
DHCP=no" ] || { echo "L3 FAIL: dhcp drop-in 内容不是 [Network]/DHCP=no: $DROPIN_CONTENT"; exit 2; }
ADDR_DROPIN_CONTENT=$(ga_exec "sudo cat $ADDR_DROPIN_FILE" 30 || true)
echo "  L3 addr drop-in: $(echo "$ADDR_DROPIN_CONTENT" | tr '\n' '|')"
[ "$ADDR_DROPIN_CONTENT" = "[Network]
Address=$STATIC_ADDR" ] || { echo "L3 FAIL: addr drop-in 内容不是 Address=$STATIC_ADDR: $ADDR_DROPIN_CONTENT"; exit 2; }
L3_NET_FILE=$(ga_exec "networkctl status $IFACE --no-pager | grep 'Network File:' | awk '{print \$3}'" 30 || true)
[ "$L3_NET_FILE" = "$NET_FILE_EXPECT" ] || { echo "L3 FAIL: Network File 漂移: $L3_NET_FILE"; exit 2; }
L3_NETPLAN_SHA=$(ga_exec "sha256sum $NETPLAN_YAML 2>/dev/null; true" 30 | awk '{print $1}')
[ "$L3_NETPLAN_SHA" = "$NETPLAN_SHA0" ] || { echo "L3 FAIL: netplan 源被改($NETPLAN_SHA0 → $L3_NETPLAN_SHA)"; exit 2; }
echo "  L3: 两个 drop-in 逐字 + Network File 不变 + netplan 源 sha 逐字(产品只写 drop-in 面)"
ssh_static_ok || { echo "L3 FAIL: SSH 经 .50 不通(R2 红线回归:配置面静态未存活,管理连续性不成立)"; exit 2; }
echo "  L3: SSH 经 $STATIC_HOST 存活(R2 红线——管理路径迁移到配置面静态)"
echo "-- 确认(§10「用户从新地址确认」,经 .50 之路逐字执行)--"
L3CONFIRM=$(r50 "sudo -u naslo-manager /tmp/ftlq-driver -mode confirm -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -digest $L3_DIGEST" || true)
echo "  L3 confirm: $L3CONFIRM"
echo "$L3CONFIRM" | grep -q '"outcome":"rollback-cancelled"' || { echo "L3 FAIL: 确认结局不是 rollback-cancelled: $L3CONFIRM"; exit 2; }
L3PEND2=$(r50 "sudo -u naslo-manager /tmp/ftlq-driver -mode pending -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT" || true)
echo "  L3 pending(confirm 后): $L3PEND2"
echo "$L3PEND2" | grep -q '"state":"confirmed"' || { echo "L3 FAIL: 台账未结算 confirmed"; exit 2; }
echo "-- 到期观察(不回退)--"
sleep $((DELAY_CONFIRM + 10))
T3=$(ga_exec "systemctl list-timers --all --no-pager | grep -c naslo-net-rollback || true" 30)
[ "$(echo "$T3" | tr -d '[:space:]')" = "0" ] || { echo "L3 FAIL: 确认后定时回退仍在"; exit 2; }
D3=$(ga_exec "sudo cat $DROPIN_FILE" 30 || true)
echo "$D3" | grep -q '^DHCP=no$' || { echo "L3 FAIL: 确认后 dhcp drop-in 被回退改动"; exit 2; }
D3A=$(ga_exec "sudo cat $ADDR_DROPIN_FILE" 30 || true)
echo "$D3A" | grep -q "^Address=$STATIC_ADDR\$" || { echo "L3 FAIL: 确认后 addr drop-in 被回退改动"; exit 2; }
echo "  L3: 确认撤销定时回退,到期不回退,变更成立"
echo "-- 复原:带外摘 drop-in(dhcp+addr)→ reload → 租约重取(带外通道,"
echo "   reload 撤 .50 会掐断 SSH 会话本身;dz8.2 同款编排纪律)--"
ga_exec "rm -rf $DROPIN_DIR && networkctl reload" 45 || { echo "L3 FAIL: 带外摘 drop-in 失败"; exit 2; }
ga_wait_lease || { echo "L3 FAIL: 复原后租约未重取"; exit 2; }
ssh_back=""
for i in $(seq 1 30); do
  if ssh_ok; then ssh_back="yes"; break; fi
  sleep 1
done
[ -n "$ssh_back" ] || { echo "L3 FAIL: 复原后管理面未回归"; exit 2; }
echo "  L3: 租约重取 + 管理面回归(.11)"
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true; sleep 2
r "sudo rm -f $STATE_DIR/pending-rollback.json"
r "ip -4 -o addr show dev $IFACE scope global" | grep -q " $BASE_ADDR " || { echo "L3 FAIL: 复原后主地址未回来"; exit 2; }
r "ip -4 -o addr show dev $IFACE scope global" | grep -q "dynamic" || { echo "L3 FAIL: 复原后租约旗标缺席"; exit 2; }
echo "L3 PASS"

# ── L4 配对批·回退臂(不确认:到期宿主定时单元执行;R3 红线:真自愈)──
echo "== L4 配对批回退臂:不确认,窗 ${DELAY_ROLLBACK}s,到期宿主执行回退脚本 =="
# naslo-riqx 漂移修正:L3 臂的登记已结算(confirmed,timer 已撤销),其脚本/
# 结局标记是 settled 残留;riqx 的同 digest 冲突门保护的是**pending**登记
# 不被换写——本臂用同一计划 digest 重新登记新确认窗(新 deadline = 新脚本
# 字节),settled 残留在场必吃 typed SCRIPT_CONFLICT。与 L5 前置清理同款
# 卫生:清根上产物与台账,登记面回到 pristine,再发 L4 批。
r "sudo sh -c 'rm -f $ROLLBACK_ROOT/*.outcome $ROLLBACK_ROOT/*.sh; rm -f $STATE_DIR/pending-rollback.json'"
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true; sleep 2
r "ip -4 -o addr show dev $IFACE" | grep -q dynamic || { echo "L4 前置: 租约缺席,停"; exit 2; }
r "sudo sh -c 'sudo -u naslo-manager setsid nohup /tmp/ftlq-driver -mode apply -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -delay $DELAY_ROLLBACK -link $IFACE -add-addr $STATIC_ADDR -dhcp disable > /tmp/ftlq-l4.json 2>&1 & echo driver-started'" >/dev/null
L4_JCURSOR=$(r "date '+%Y-%m-%d %H:%M:%S'" || true)
echo "  L4 journal cursor(before apply): $L4_JCURSOR"
L4R=""
for i in $(seq 1 60); do
  L4R=$(ga_exec "cat /tmp/ftlq-l4.json 2>/dev/null" 30 || true)
  printf '%s' "$L4R" | grep -q '"ok"' && break
  sleep 2
done
echo "  L4 apply: $L4R"
if ! printf '%s' "$L4R" | grep -q '"ok":true'; then
  # 失败面取证(naslo-ynh2 同款):helper/nas-manager journal 窗口逐字入证。
  echo "  L4 FAIL journal window (helper, since $L4_JCURSOR):"
  r "sudo journalctl -u nas-helper.service --since '$L4_JCURSOR' --no-pager | tail -40" || true
  echo "  L4 FAIL journal window (nas-manager, since $L4_JCURSOR):"
  r "sudo journalctl -u nas-manager.service --since '$L4_JCURSOR' --no-pager | grep -iE 'rollback|network' | tail -20" || true
  echo "L4 FAIL: 配对批未成功结算: $L4R"; exit 2
fi
ga_exec "cat $ROLLBACK_ROOT/*.sh" 30 > "$build/l4-rollback-script.sh" || { echo "L4 FAIL: 回退脚本缺席"; exit 2; }
echo "  L4 回退脚本已存档($build/l4-rollback-script.sh,期中截取)"
echo "-- 脚本字节核验(R3 的锚重推:前提在配置面,不在内核地址)--"
grep -Fq "test -f \"$ADDR_DROPIN_FILE\"" "$build/l4-rollback-script.sh" \
  || { echo "L4 FAIL: 前提锚不在配置面 drop-in(naslo-iikt R3)"; exit 2; }
grep -Fq "rm -f \"$ADDR_DROPIN_FILE\"" "$build/l4-rollback-script.sh" \
  || { echo "L4 FAIL: 回退行不含静态 drop-in 撤销"; exit 2; }
grep -q 'drift "0:addr-present' "$build/l4-rollback-script.sh" \
  && { echo "L4 FAIL: 内核地址前提回潮(ftlq R3 的失效锚)"; exit 2; } || true
echo "  L4: 前提=test -f 配置面 drop-in;回退行=恢复 DHCP + rm drop-in + reload"
echo "-- R2 红线复验(批后世界:SSH 经 .50 存活)--"
ssh_static_ok || { echo "L4 FAIL: SSH 经 .50 不通(R2 红线回归)"; exit 2; }
echo "  L4: SSH 经 $STATIC_HOST 存活"
echo "-- 到期等待(窗 ${DELAY_ROLLBACK}s + 余量;宿主定时单元独立于连接存活)--"
sleep $((DELAY_ROLLBACK + 25))
L4PEND=$(ga_exec "sudo -u naslo-manager /tmp/ftlq-driver -mode pending -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT" 60 || true)
echo "  L4 pending(到期后): $L4PEND"
echo "$L4PEND" | grep -q '"state":"rolled-back"' \
  || { echo "L4 FAIL(R3 红线): 台账未结算 rolled-back: $L4PEND"; exit 2; }
L4OUTCOME=$(ga_exec "cat $ROLLBACK_ROOT/*.outcome" 30 || true)
echo "  L4 outcome marker: $L4OUTCOME"
echo "$L4OUTCOME" | grep -q '^rolled-back failed-lines=0$' \
  || { echo "L4 FAIL(R3 红线): 回退未整体成功(期望 rolled-back failed-lines=0): $L4OUTCOME"; exit 2; }
echo "  L4: 到期宿主执行,回退行全成功(R3 红线:不再是 skipped-drift 拦停)"
echo "-- 真自愈读回(租约恢复、.50 与 addr drop-in 消失、管理面回流)--"
ga_wait_lease || { echo "L4 FAIL(R3 红线): 回退后租约未恢复"; exit 2; }
ga_exec "ip -4 -o addr show dev $IFACE | grep -q ' $STATIC_HOST/24' && exit 1 || exit 0" 30 \
  || { echo "L4 FAIL(R3 红线): 静态 .50 未被撤销"; exit 2; }
ga_exec "sudo test ! -e $ADDR_DROPIN_FILE" 30 \
  || { echo "L4 FAIL(R3 红线): addr drop-in 未被移除"; exit 2; }
ga_exec "sudo cat $DROPIN_FILE" 30 | grep -q '^DHCP=ipv4$' \
  || { echo "L4 FAIL(R3 红线): dhcp drop-in 未恢复 DHCP=ipv4"; exit 2; }
ssh_back=""
for i in $(seq 1 30); do
  if ssh_ok; then ssh_back="yes"; break; fi
  sleep 1
done
[ -n "$ssh_back" ] || { echo "L4 FAIL(R3 红线): 管理面未从 .11 回流"; exit 2; }
echo "  L4: 租约恢复 + .50 撤销 + 管理面回流——真自愈坐实(R3 红线)"
echo "-- dhcp_lease_present 谓词真机三态钉定(谓词字节取自真实渲染脚本)--"
ga_exec "sed -n '/^dhcp_lease_present() {/,/^}/p' $ROLLBACK_ROOT/*.sh > /tmp/ftlq-pred.sh && printf 'pred() { dhcp_lease_present \"\$1\"; }\n' >> /tmp/ftlq-pred.sh; test -s /tmp/ftlq-pred.sh" 30 \
  || { echo "L4 FAIL: 谓词提取失败"; exit 2; }
grep -q "dhcp_lease_present" "$build/l4-rollback-script.sh" || { echo "L4 FAIL: 存档脚本无 dhcp_lease_present 谓词"; exit 2; }
grep -q '"global"' "$build/l4-rollback-script.sh" && grep -q '"dynamic"' "$build/l4-rollback-script.sh" \
  || { echo "L4 FAIL: 谓词锚不是 global+dynamic 双旗标"; exit 2; }
ga_exec "ip link add ftlq-dark type dummy 2>/dev/null; ip link show ftlq-dark >/dev/null 2>&1" 30 \
  || { echo "L4 FAIL: 谓词暗态注入(dummy 链路)失败"; exit 2; }
P_DARK=$(ga_exec "sh -c '. /tmp/ftlq-pred.sh; pred ftlq-dark' >/dev/null 2>&1; echo \$?" 30)
[ "$P_DARK" = "1" ] || { echo "L4 FAIL: 无地址暗链路谓词未判假(exit=$P_DARK)"; exit 2; }
ga_exec "ip link del ftlq-dark" 30 || true
echo "  L4 谓词[无地址暗链路]: exit 1(假,disable 承诺事实成立面)"
P_LO=$(ga_exec "sh -c '. /tmp/ftlq-pred.sh; pred lo' >/dev/null 2>&1; echo \$?" 30)
[ "$P_LO" = "1" ] || { echo "L4 FAIL: lo 谓词未判假(exit=$P_LO)"; exit 2; }
echo "  L4 谓词[lo 无全局地址]: exit 1(假)"
P_UP=$(r "sh -c '. /tmp/ftlq-pred.sh; pred $IFACE' >/dev/null 2>&1; echo \$?")
P_UP=$(echo "$P_UP" | tr -d '[:space:]')
[ "$P_UP" = "0" ] || { echo "L4 FAIL: 有租约态谓词未判真(exit=$P_UP)"; exit 2; }
echo "  L4 谓词[租约在场]: exit 0(真,enable 承诺事实成立面)——谓词与域内 linkHasDynamicAddr 同锚的真机一致性钉定"
echo "-- 复原:摘 drop-in + reload → 租约与基线形态 --"
ga_exec "rm -rf $DROPIN_DIR && networkctl reload" 45 >/dev/null || { echo "L4 FAIL: 带外复原失败"; exit 2; }
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true; sleep 2
r "sudo sh -c 'rm -f $ROLLBACK_ROOT/*.outcome $ROLLBACK_ROOT/*.sh; rm -f $STATE_DIR/pending-rollback.json'"
echo "L4 PASS"

# ── L5 NotEffective 臂(R5:断上游,有界读回窗耗尽的诚实结算)──────────────
# 注入形态(实测钉定):载波断开会触发存活推演拒绝(链路 operational 非
# UP 不算管理路径),enable 到不了结算窗——「断上游」的正确注入是让上游
# DHCP 服务停回答而链路保持 UP:宿主侧摘 lab DHCP range(virsh
# net-update --live)。enable 以配对形发(naslo-iikt:enable 的 reload 清
# 内核级外来地址,存活推演只认配置面——配对 static-address 落配置面)。
echo "== L5 NotEffective 臂:配对 disable 拿无租约态 → 上游停答应 → 配对 enable 窗耗尽 =="
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true; sleep 2
L5R=""
r "sudo rm -f /tmp/ftlq-l5.json" 2>/dev/null || true
r "sudo sh -c 'sudo -u naslo-manager setsid nohup /tmp/ftlq-driver -mode apply -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -delay $DELAY_CONFIRM -link $IFACE -add-addr $STATIC_ADDR -dhcp disable > /tmp/ftlq-l5.json 2>&1 & echo driver-started'" >/dev/null
for i in $(seq 1 60); do
  L5R=$(ga_exec "cat /tmp/ftlq-l5.json 2>/dev/null" 30 || true)
  printf '%s' "$L5R" | grep -q '"ok"' && break
  sleep 2
done
echo "  L5 disable(配对批): $L5R"
echo "$L5R" | grep -q '"ok":true' || { echo "L5 FAIL: 配对 disable 未成功: $L5R"; exit 2; }
L5_DIGEST=$(echo "$L5R" | grep -o '"planDigest":"[0-9a-f]*"' | head -1 | cut -d'"' -f4)
L5CONF=$(r50 "sudo -u naslo-manager /tmp/ftlq-driver -mode confirm -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -digest $L5_DIGEST" || true)
echo "  L5 confirm(撤销回退,无租约态稳定): $L5CONF"
echo "$L5CONF" | grep -q '"outcome":"rollback-cancelled"' || { echo "L5 FAIL: 配对 disable 未确认: $L5CONF"; exit 2; }
ssh_static_ok || { echo "L5 FAIL: SSH 经 .50 不通(R2 红线回归)"; exit 2; }
echo "  L5: 无租约态成立(enable 前提;SSH 经 .50 存活)"
echo "-- 注入:virsh net-update --live 摘除 lab DHCP range 与 nas-a 的 MAC 预留"
echo "   (上游停答应;链路存活;libvirt 重载 dnsmasq,腿内原样加回,trap 兜底。"
echo "   只删 range 挡不住预留应答——run 实测钉定)--"
L5_RANGE_BEFORE="$(virsh -c qemu:///system net-dumpxml "$LAB_NET" | grep -c "range start='$LAB_DHCP_START'" || true)"
L5_HOST_BEFORE="$(virsh -c qemu:///system net-dumpxml "$LAB_NET" | grep -c "mac='$NODE_MAC'" || true)"
[ "$L5_RANGE_BEFORE" -ge 1 ] && [ "$L5_HOST_BEFORE" -ge 1 ] || { echo "L5 FAIL: lab DHCP 形状不在预期(range=$L5_RANGE_BEFORE host=$L5_HOST_BEFORE),停"; exit 2; }
virsh -c qemu:///system net-update "$LAB_NET" delete ip-dhcp-range \
  --xml "<range start='$LAB_DHCP_START' end='$LAB_DHCP_END'/>" --live >/dev/null \
  || { echo "L5 FAIL: DHCP range 摘除失败,停"; ensure_lab_dhcp; exit 2; }
virsh -c qemu:///system net-update "$LAB_NET" delete ip-dhcp-host \
  --xml "<host mac='$NODE_MAC' name='nas-a' ip='${LAB_DHCP_START%.*}.11'/>" --live >/dev/null \
  || { echo "L5 FAIL: host 预留摘除失败,停"; ensure_lab_dhcp; exit 2; }
echo "  L5: lab DHCP range + nas-a 预留已摘除(live)"
L5EN=$(ga_exec "sudo -u naslo-manager /tmp/ftlq-driver -mode dhcp -socket $HELPER_SOCK -state $STATE_DIR -link $IFACE -add-addr ${STATIC_ADDR_60} -dhcp enable" 120 || true)
echo "  L5 enable(配对 .60): $L5EN"
ensure_lab_dhcp
echo "  L5: lab DHCP 已恢复(live;幂等)"
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true
echo "$L5EN" | grep -q '"ok":false' || { echo "L5 FAIL: enable 未如实失败: $L5EN"; exit 2; }
echo "$L5EN" | grep -q '"code":"NETWORK_APPLY_BLOCKED"' || { echo "L5 FAIL: 码不是 NETWORK_APPLY_BLOCKED: $L5EN"; exit 2; }
echo "$L5EN" | grep -q '"reason":"NETWORK_INTENT_NOT_EFFECTIVE"' || { echo "L5 FAIL: reason 不是 NETWORK_INTENT_NOT_EFFECTIVE: $L5EN"; exit 2; }
echo "$L5EN" | grep -q '"index":"1"' || { echo "L5 FAIL: 未携带 index=1(配置面静态词是已证前缀): $L5EN"; exit 2; }
echo "$L5EN" | grep -q '"confirmedCount":"1"' || { echo "L5 FAIL: 未携带 confirmedCount=1: $L5EN"; exit 2; }
echo "  L5: 有界读回窗(${WR_WINDOW}s)耗尽,NOT_EFFECTIVE 诚实携带 index=1+confirmedCount=1(纪律 4:不盲重试)"
ga_exec "sudo cat $ADDR_DROPIN_FILE_60" 30 | grep -q "^Address=$STATIC_ADDR_60\$" \
  || { echo "L5 FAIL: 部分落地的配置面前缀(.60 drop-in)缺席"; exit 2; }
# 每个 CIDR 有独立配置面 drop-in;后续 .60 必须保留之前已确认的 .50。
# 这同时验证 per-address 文件名没有覆盖旧地址,且 reload 后两条地址都可用。
ga_exec "sudo cat $ADDR_DROPIN_FILE" 30 | grep -q "^Address=$STATIC_ADDR\$" \
  || { echo "L5 FAIL: 既有 .50 配置面前缀被后续 .60 覆写"; exit 2; }
ga_exec "ip -4 -o addr show dev $IFACE | grep -q ' $STATIC_HOST/24 '" 30 \
  || { echo "L5 FAIL: 后续 .60 reload 移除了既有 .50 地址"; exit 2; }
ssh60_ok || { echo "L5 FAIL: SSH 经 .60 不通(部分落地前缀应保住管理路径)"; exit 2; }
ssh_static_ok || { echo "L5 FAIL: SSH 经既有 .50 不通(前缀应保持)"; exit 2; }
echo "  L5: .50/.60 两个配置面前缀均在场,两条管理路径都存活"
echo "-- 复原:上游应答恢复 → 摘 drop-in → 真 DHCP 事务重取租约 --"
ga_exec "rm -rf $DROPIN_DIR && networkctl reload" 45 >/dev/null || { echo "L5 FAIL: 复原摘 drop-in 失败"; exit 2; }
ga_wait_lease || { echo "L5 FAIL: 复原后租约未重取"; exit 2; }
ssh_back=""
for i in $(seq 1 30); do
  if ssh_ok; then ssh_back="yes"; break; fi
  sleep 1
done
[ -n "$ssh_back" ] || { echo "L5 FAIL: 接回后管理面未回归"; exit 2; }
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true; sleep 2
r "sudo rm -rf $DROPIN_DIR && sudo networkctl reload" 2>/dev/null || true
r "sudo rm -f $STATE_DIR/pending-rollback.json"
r "ip -4 -o addr show dev $IFACE" | grep -q dynamic || { echo "L5 FAIL: 复原后租约缺席"; exit 2; }
r "ip -4 -o addr show dev $IFACE" | grep -q " $BASE_ADDR " || { echo "L5 FAIL: 复原后主地址缺席"; exit 2; }
echo "L5 PASS"

# ── L6 计划期 fail-closed 臂(R4:networkd 停机,证据面降级)───────────────
# 配对批的静态词用 .51(与基线/前置臂地址不撞)。networkd 停机时观察面
# 降级(HaveNetworkd=false),disable 词在预检被证据闸拒;配对静态词的
# 配置面落地判定同需台账——批内 .51 是存活推演的配置面地址(此时不可
# 证,但拒绝在 disable 的证据闸先发生,拒绝理由到达
# NETWORK_EVIDENCE_INCOMPLETE 而非 ADMIN_PATH 兜底)。
echo "== L6 计划期 fail-closed:stop systemd-networkd → 配对批零效应拒 =="
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true; sleep 2
echo "-- 注入:stop systemd-networkd(地址路由 flush 是已钉副作用,腿内 start 复原)--"
ga_exec "systemctl stop systemd-networkd.socket systemd-networkd.service" 45 || { echo "L6 FAIL: networkd 停止失败"; exit 2; }
L6ADDR=$(ga_exec "ip -4 -o addr show dev $IFACE | grep -c inet || true" 30)
L6ADDR=$(echo "$L6ADDR" | tr -d '[:space:]')
echo "  L6: networkd inactive,链路 inet 地址数 = $L6ADDR(R4:停机 flush 坐实)"
ga_exec "networkctl status $IFACE --no-pager >/dev/null 2>&1; echo \$?" 30 | grep -q '^1$' \
  || { echo "L6 FAIL: networkctl 停机态未以退出码 1 拒连(与 R4 探钉不符)"; exit 2; }
echo "  L6: networkctl 拒连坐实(观察面降级 → HaveNetworkd=false 的实机来源)"
L6R=$(ga_exec "sudo -u naslo-manager /tmp/ftlq-driver -mode apply -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -delay $DELAY_CONFIRM -link $IFACE -add-addr 192.168.79.51/24 -dhcp disable" 90 || true)
echo "  L6 apply: $L6R"
echo "$L6R" | grep -q '"ok":false' || { echo "L6 FAIL: 未被拒绝: $L6R"; exit 2; }
echo "$L6R" | grep -q '"code":"NETWORK_APPLY_BLOCKED"' || { echo "L6 FAIL: 码不是 NETWORK_APPLY_BLOCKED: $L6R"; exit 2; }
echo "$L6R" | grep -q '"reason":"NETWORK_EVIDENCE_INCOMPLETE"' || { echo "L6 FAIL: reason 不是 NETWORK_EVIDENCE_INCOMPLETE: $L6R"; exit 2; }
echo "-- L6 零效应逐项核验(计划期拒绝,零网络效应)--"
L6S51=$(ga_exec "ip -4 -o addr show dev $IFACE | grep -c ' 192.168.79.51/' || true" 30)
L6S51=$(echo "$L6S51" | tr -d '[:space:]')
[ "$L6S51" = "0" ] || { echo "L6 FAIL: 批内静态地址落了(拒绝带效应)"; exit 2; }
ga_exec "sudo test ! -e $DROPIN_DIR" 30 >/dev/null || { echo "L6 FAIL: drop-in 被写(拒绝带效应)"; exit 2; }
T6=$(ga_exec "systemctl list-timers --all --no-pager | grep -c naslo-net-rollback || true" 30)
[ "$(echo "$T6" | tr -d '[:space:]')" = "0" ] || { echo "L6 FAIL: 遗留回退 timer"; exit 2; }
L6PEND=$(ga_exec "sudo -u naslo-manager /tmp/ftlq-driver -mode pending -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT" 60 || true)
echo "$L6PEND" | grep -q '"receipt":null' || { echo "L6 FAIL: 台账被写: $L6PEND"; exit 2; }
echo "  L6: 无地址/drop-in/timer/台账——诚实降级(纪律 5),fail-closed 拒绝面零效应可证"
echo "-- 复原:start systemd-networkd → 租约与管理面回归 --"
ga_exec "systemctl start systemd-networkd.socket systemd-networkd.service" 45 || { echo "L6 FAIL: networkd 启动失败"; exit 2; }
ga_wait_lease || { echo "L6 FAIL: 复原后租约未重取"; exit 2; }
ssh_back=""
for i in $(seq 1 30); do
  if ssh_ok; then ssh_back="yes"; break; fi
  sleep 1
done
[ -n "$ssh_back" ] || { echo "L6 FAIL: 复原后管理面未回归"; exit 2; }
echo "L6 PASS"

# ── L7 复原核验与还原 ─────────────────────────────────────────────────────
echo "== L7 复原核验 =="
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true
sleep 5
r "ip route show" > "$build/final-ip-route.txt"
if diff "$build/baseline-ip-route.txt" "$build/final-ip-route.txt" >/dev/null; then
  echo "  L7: 路由表逐字复原"
else
  echo "L7 FAIL: 路由表漂移"; diff "$build/baseline-ip-route.txt" "$build/final-ip-route.txt"; exit 2
fi
FINAL_NETPLAN_SHA=$(r "sudo sha256sum $NETPLAN_YAML" | awk '{print $1}')
[ "$FINAL_NETPLAN_SHA" = "$NETPLAN_SHA0" ] || { echo "L7 FAIL: netplan 源漂移($NETPLAN_SHA0 → $FINAL_NETPLAN_SHA)"; exit 2; }
echo "  L7: netplan 源 sha 逐字(全场景零改动)"
LEFT_TIMERS=$(r "systemctl list-timers --all --no-pager | grep -c naslo-net-rollback || true")
[ "$LEFT_TIMERS" = "0" ] || { echo "L7 FAIL: 遗留回退 timer $LEFT_TIMERS 条"; exit 2; }
r "sudo test ! -e $DROPIN_DIR && echo '  L7: drop-in 零残留(dhcp+addr)'" || { echo "L7 FAIL: drop-in 残留"; exit 2; }
r "ip -4 -o addr show dev $IFACE | grep -v ' $BASE_ADDR ' | grep -q 'inet .*global' && { echo 'L7 FAIL: 残留外来地址'; exit 2; } || echo '  L7: 无残留外来地址'"
ssh_ok || { echo "L7 FAIL: 节点不可达"; exit 2; }
echo "  L7: 无遗留 timer,SSH 连通,场景完成"
# 装机还原:装前无产品安装 → 卸载回裸节点(发现态还原);装前已有 → 保留。
if [ "$PRE_INSTALLED" = "no" ]; then
  echo "  L7: 装前无 contentd 服务——uninstall --purge-data 还原裸节点"
  r "sudo bash /tmp/naslo-install-pkg/scripts/uninstall.sh --purge-data" \
    || { echo "L7 FAIL: uninstall --purge-data 未成功"; exit 2; }
else
  echo "  L7: 装前已有产品安装——保留生产安装态"
fi
# 成功路径清场(失败现场保留给取证)——卸载之后清驱动残留。
r "sudo rm -rf $STATE_DIR /tmp/ftlq-driver /tmp/ftlq-l*.json /tmp/ftlq-pred.sh /tmp/naslo-install-pkg /tmp/naslo-install-pkg.tgz" || true
./vm identity "$node" | tee "$build/identity-end.txt" >/dev/null
echo "== VERDICT: PASS (P0+L1-L7 全绿;R1 钉定/R2-R3 红线成立/R4-R5 诚实路径在案;证据在 $build 与 $log) =="
echo "== 真机现实摘要(R1 配置变更 reload 清内核级外来地址→static-address 词落配置面/R2 红线:配对批后 .50 存活 SSH 在线/R3 红线:到期回退真自愈 rolled-back failed-lines=0/R4 networkd 停机 flush+计划期 fail-closed/R5 断上游致 enable 窗耗尽 NOT_EFFECTIVE index=1 confirmedCount=1)=="
