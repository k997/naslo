#!/usr/bin/env bash
# naslo-dz8.2 + naslo-t55k + naslo-ohgd VM 配方:远程网络修改安全流程与 DHCP
# 编排的实机竖切,全部在**生产安装态**上跑(nas-a 真实网络)。
#
# naslo-ohgd(L2 腿按 10-11 btz6/10-12 iikt 配对裁决重设计):纯 dhcp-disable
# 批在存活推演下必被拒(intent.go compensateReloadProjection 把 DHCPDisable
# 批的动态租约逐出投影,无配置面地址的裸批投影地址集空 → CheckAdminPath
# Survival 全灭 → NETWORK_PLAN_DRIFT/intentReason=ADMIN_PATH_LOST)——配对
# 裁决之后的世界。L2 腿因此重构为:(a) 先钉「裸 dhcp-disable → PLAN_DRIFT
# 零效应」typed 断言(与 network-paired 场景的裸词拒同纪律:拒是 PASS 行为);
# (b) disable 改走配对批(static-address 同批先落地,落 networkd 配置面
# Address= drop-in——naslo-iikt:reload 清不掉配置面地址,管理路径迁移到
# 静态地址),enable 腿同批含 addr-remove(配对静态词保存活投影 + 内核删词
# 收尾);drop-in 内容/复原断言保持。RemoteChange 面的配对门(UNPAIRED)由
# network-paired 场景 L2 专属钉定,本场景 L2a 钉的是执行腿(applier)存活
# 推演面的拒因,两层拒绝各归其位。
#
# naslo-t55k 回归形态(与旧版的本质差异——旧版的手工步正是本票缺陷):
#   旧版:场景手工 pkill 后手工拉起一个自定 flags 的 helper、手工 mkdir/
#        chmod 回退根——生产单元不带 -write-root、install.sh 不建回退目录,
#        生产部署上 DHCP apply 与 RemoteChange 恒 ACTION_UNKNOWN/
#        PATH_PARENT_MISSING,e2e 与生产行为分叉。
#   本版:节点上以**生产安装脚本**(scripts/install.sh)装机,helper 以
#        生产 systemd 单元(内含 -write-root /etc/systemd/network 与
#        -write-root /run/systemd/network,naslo-t55k)运行;回退目录由
#        安装创建(root:naslo 0750)且不在 file.write 白名单内
#        (naslo-ktgq:回退脚本内容经 rollback.schedule 词表门由 helper
#        自行落盘,业务进程对回退根零写通道);DHCP drop-in 的 <.network>.d
#        父目录由 file.write 受控创建。场景全程**零手工 helper、零手工
#        建目录**(驱动自己的台账目录由驱动 MkdirAll,与两进程装配同
#        款)。删除这些手工步正是验收本体。两进程形态(naslo-mht4):安装
#        contentd+nas-manager+helper,驱动以 naslo-manager(helper 授权
#        调用方账号,主组 naslo)运行——socket 组可达性来自生产单元拓扑。
#
# naslo-nra9 L3 断联回退臂重设计(2026-10-24,裁决随本提交):断联注入
# 不再走内核级地址外科手术。阶段 2 实证(iikt reload 语义)与裁决依据:
# AddrAdd 词落 networkd 配置面(drop-in),批内 reload 触发 networkd 重配
# 整条链路——内核级 ip addr del 摘掉的租约地址在秒级被复归(复跑日志逐
# 字:.99 配置面存活 + .11 dynamic 回归 valid_lft 3577sec,失联判定 20 探
# 针全 up);dz8.2 时代 add/remove 词都是纯内核词(无 reload),摘除后无
# 复归窗,失联成立。该前提在当前 reload 语义下结构性失效。
#
# 重设计后的 L3:断联注入改用产品自身的配对 dhcp-disable 语义
# (rollback.go checkRemoteDhcpDisablePairing 的用户裁决 2026-10-11:
# "DHCP=no makes networkd drop every address on the netplan layout")——
# RemoteChange 批 [static-address .63 → dhcp-disable] 结算后,租约地址
# (.11,操作员的管理路径)确定性消失,配置面静态 .63 承载宿主存活(配
# 对门的设计意图:宿主不失联,操作员路径失联)。无人确认(操作员路径已
# 死,恰是被钉语义)→ 确认窗耗尽 → helper 定时回退按批反演收尾:
# dhcp-enable(drop-in 覆写)× 移除 .63 drop-in × reload → 租约重取,
# 管理路径复原。断联/回退/复原全链均为产品动词,零手工配置步;回退产
# 物(outcome 标记/台账/脚本)断言逐字保留。
# L3b 世界钉(新):旧内核注入批 [-remove 主地址 + add 错误地址] 的当下
# 结局升格为一等判词——批内配置面增量(addr-add 落 drop-in)驱动的 reload
# 全链重配使 DHCP 客户端重启、内核摘除的租约地址秒级复归,操作员路径全程
# 存活(旧注入前提失效的机制);批后操作员可正常确认(§10 确认语义),
# 台账 confirmed。对照事实同轮钉死(qemu-ga 带外逐字):无配置面增量的裸
# reload 不重配链路,内核级 ip addr del 后裸 reload/renew 均不复归——
# 失效动因是配置面增量驱动的重配,不是 reload 词本身。
#
# naslo-mht4 复跑取证(2026-10-24,nas-a;L1/L2 PASS 在案,L3 臂未竟):
# L3 断联回退臂的注入前提(内核级 ip addr del 摘 DHCP 动态地址 → 管理面失联)
# 在 naslo-iikt 的 reload 语义下不再成立——AddrAdd 词落配置面(drop-in)后,
# 批内 networkctl reload 触发 networkd 重新应用 DHCP 租约地址,内核级摘除的
# .11 在秒级内被 networkd 复归(复跑日志逐字:.99 配置面存活 + .11 dynamic
# 回归 valid_lft 3577sec,失联判定 20 探针全 up)。dz8.2 时代 add 词是内核级
# (无 reload),摘除后无复归窗,失联成立;iikt 之后该注入方法失效——
# naslo-nra9 按当前语义重设计(见上),本注记随重设计拆除。
#
# 授权与兜底(沿用 dz8.2 先例):本场景改节点真实网络配置、登记真实
# systemd timer 并安装产品,执行需用户指令:
#   NASLO_ROLLBACKVERT_ACK=yes tests/vm/scenarios/network-rollback-vertical.sh [nas-a]
# 未带 ACK 拒绝执行(exit 2)。改坏由 ./vm reset nas-a 兜底(报告记录次数)。
#
# 腿序:
#   L0 车辆举证:at 缺席 / systemd-run 在场(宿主定时动作选型事实复钉)。
#   L1 生产安装:install.sh 一次成功 → 安装态自洽观察(单元 ExecStart 带
#      两根、回退目录 0750 root:naslo、helper active、注册动作含
#      file.write)——写后必观察,ACK 不算证据。
#   L2 DHCP apply 腿(产品编排,dz8.1 批3;naslo-ohgd 按配对裁决重设计):
#       域语义下「已有动态租约的链路上 dhcp-enable」是冗余写、预检拒绝——
#       唯一稳定的前提来源是 dhcp-disable(DHCP=no drop-in 受控写 + reload,
#       networkd 确定性释放租约)。L2a 先钉「裸 dhcp-disable → PLAN_DRIFT
#       零效应」(存活推演拒:DHCPDisable 批动态租约被逐出投影,裸批投影地址
#       集空);L2b disable 走配对批(static .50 同批先落配置面 → DHCP=no;
#       结算=租约确定性消失 + .50 配置面存活 + 管理路径迁往 .50;断联窗走
#       qemu-guest-agent 带外驱动,setsid 同纪律:编排不得被断联杀死;
#       NOT_EFFECTIVE 按产品重入路径重试);L2c enable 走同批含 addr-remove
#       的配对批([static .60 → dhcp-enable → addr-remove .50]:.50 已被
#       L2b 观测在场,批内再 add 必被预览判 AlreadyPresent,enable 腿的存活
#       静态必须是新地址;配对静态词保存活投影,reload 重启客户端、真 DHCP
#       事务重取租约,内核删词收尾 L2b 的 .50;结算=租约在场 + .50 内核面
#       缺席)→ drop-in 目录/内容读回(dhcp 词 DHCP=ipv4 + addr 词 Address=
#       两件)→ 复原(删 drop-in + reload;基线 netplan 配置本身启 DHCP)。
#       全程零手工配置步。
#   L3 断联回退臂(dz8.2 L1):RemoteChange apply「移除主地址 + 加错误
#      地址」→ SSH 失联 → 定时回退自动恢复(连通恢复 + 地址/路由复原
#      逐字 + 结局标记 rolled-back failed-lines=0 + 台账 rolled-back)。
#   L4 确认臂(dz8.2 L2):apply 加备用地址 .50 → 从新地址 SSH 发起确认
#      → 定时器撤销(rollback-cancelled/台账 confirmed)→ 到期不回退。
#   L5 复原核验:路由表逐字、无遗留 timer、SSH 连通;按发现态还原装机
#      (装前无产品安装则 uninstall --purge-data 还原裸节点)。
#
# 跨检出运行(单 lab 绑定主检出):lab(runtime/images/keys)属于持有它的
# tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
# 场景从 SRC_REPO 取 HEAD 归档并叠加其工作树的 internal/{domain/network,
# helper}、cmd/nas-helper 与 scripts/(被测代码),从 NASLO_VM_DIR 驱动 lab。
set -euo pipefail

if [ "${NASLO_ROLLBACKVERT_ACK:-}" != "yes" ]; then
  echo "拒绝执行:本场景改节点真实网络配置、登记真实 systemd timer 并安装产品。"
  echo "执行需用户指令:NASLO_ROLLBACKVERT_ACK=yes tests/vm/scenarios/network-rollback-vertical.sh [nas-a]"
  exit 2
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/rollbackvert-$ts"
log="$vm_dir/build/network-rollback-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario network-rollback-vertical (naslo-dz8.2 + naslo-t55k), node: $node, ts: $ts =="
echo "vm_dir: $vm_dir"
echo "src repo: $repo"

for t in go ssh scp python3 virsh; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true
SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=4 -o BatchMode=yes)
remote="naslab@$ip"
r() { ./vm exec "$node" "$@"; }
IFACE=enp1s0
BASE_ADDR=192.168.79.11/24
SPARE_CONFIRM=192.168.79.50/24   # L4 确认臂的新地址
WRONG_ADDR=192.168.79.99/24      # L3 的「错误地址」
DELAY_BREAK=40                   # 断联臂确认窗(秒)
DELAY_SPARE=45                   # 备用地址臂确认窗
# 生产安装态的固定面(install.sh/unit 的部署裁决,not 场景自定):
HELPER_SOCK=/run/naslo/helper.sock
# naslo-2lq3 布局裁决:回退产物根在 root 属主祖先链下,不进业务进程状态目录;
# 旧布局根(/var/lib/naslo/net-rollback)由 install.sh 迁移摘除,L1 钉其缺席。
ROLLBACK_ROOT=/var/lib/naslo-net-rollback
LEGACY_ROLLBACK_ROOT=/var/lib/naslo/net-rollback
DROPIN_DIR="/run/systemd/network/10-netplan-enp1s0.network.d" # 贴着生效 .network(netplan 布局常驻 /run;naslo-t55k 实机重钉)
STATE_DIR=/var/lib/naslo-manager/dz82-state # 驱动台账目录(驱动自建 MkdirAll;两进程拓扑下网络域归 nas-manager,目录取其数据目录同形状)
# naslo-ohgd:L2 配对批的静态词(.50 disable 腿/.60 enable 腿——批内 addr-add
# 对已观测在场的地址会被预览判 AlreadyPresent,enable 腿的存活静态必须是新
# 地址)与配置面 drop-in 文件名(addrDropInWith 同形:每 CIDR 独立 sha256 文件
# 名)和管理路径地址。
SPARE_HOST="${SPARE_CONFIRM%/*}"
STATIC_ADDR_60=192.168.79.60/24   # L2c 配对 enable 的存活静态词(配对批形状同 network-paired L5)
STATIC_HOST_60="${STATIC_ADDR_60%/*}"
addr_dropin_path() {
  local cidr="$1" digest
  digest="$(printf '%s' "$cidr" | sha256sum | awk '{print $1}')"
  printf '%s/naslo-addr-%s.conf' "$DROPIN_DIR" "$digest"
}

# SSH 可达性判据(host→node;断联臂的失联/恢复证据)。timeout 包死:
# 地址删除会让「恰在其前建联」的 ssh 探测挂在死传输上等 TCP 重传
# (dz8.2 实测定长 ~108s)——探测必须限时,悬挂即不可达。
ssh_ok() { timeout 8 ./vm exec "$node" 'true' >/dev/null 2>&1; }

# SSH 经指定地址的可达性(naslo-ohgd L2b/L2c 管理路径判据:配对批后 .11
# 租约面确定性消失,管理路径迁往配置面静态地址;host 与静态地址同 lab
# 子网直连可达)。
ssh_host_ok() { timeout 8 ssh -i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes "naslab@$1" 'true' >/dev/null 2>&1; }

# ga_exec <命令> [超时秒] — qemu-guest-agent 带外执行(golden 预配 agent,
# 根身份;DHCP 腿断联窗的唯一通道,dz82 L1「编排不得被断联杀死」的带外
# 等价物)。stdout+stderr 合并返回,exit code 透传 guest 侧。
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

# 兜底复原(EXIT trap):补回主地址、清理备用地址、停遗留 timer、删 DHCP
# drop-in。幂等;reset 之后的残余重复执行无害。失败现场(/tmp/dz82-*、
# 台账、结局标记)刻意保留给取证——成功路径才清场。
cleanup_node() {
  "$vm_dir/vm" exec "$node" "sudo ip addr show dev $IFACE | grep -q ' $BASE_ADDR ' || sudo ip addr add $BASE_ADDR dev $IFACE" >/dev/null 2>&1 || true
  "$vm_dir/vm" exec "$node" "sudo ip addr del $SPARE_CONFIRM dev $IFACE 2>/dev/null; sudo ip addr del ${STATIC_ADDR_60%/*} dev $IFACE 2>/dev/null; sudo ip addr del $WRONG_ADDR dev $IFACE 2>/dev/null; sudo systemctl stop 'naslo-net-rollback-*' 2>/dev/null; sudo rm -rf $DROPIN_DIR; sudo networkctl reload 2>/dev/null; true" >/dev/null 2>&1 || true
  # SSH 死窗(DHCP 腿失联)兜底:带外摘本域 drop-in 并 reload,不把失联态留给下一轮。
  ga_exec "rm -rf $DROPIN_DIR && networkctl reload" 45 >/dev/null 2>&1 || true
}
trap cleanup_node EXIT

# ── 前置与基线快照 ────────────────────────────────────────────────────────
ssh_ok || { echo "节点不可达(执行前)——无快照可依,停"; exit 2; }
echo "== 基线快照(地址/路由/networkd 逐字)=="
r "ip addr show" > "$build/baseline-ip-addr.txt"
r "ip route show" > "$build/baseline-ip-route.txt"
r "networkctl status $IFACE --no-pager -n 20" > "$build/baseline-networkctl.txt" 2>/dev/null || true
grep -E "inet .*global" "$build/baseline-ip-addr.txt" | sed 's/^/  snap: /'
grep -q " $BASE_ADDR " "$build/baseline-ip-addr.txt" || { echo "基线缺主地址 $BASE_ADDR,停"; exit 2; }
# naslo-ohgd:L2 配对批的存活静态词只在这条布局上成立——netplan 生成器布局
# (/run 常驻 .network)的 addr-add 落配置面 Address= drop-in,reload 清不掉;
# 非该布局配对批在计划期就会被存活推演拒(PLAN_DRIFT),先钉布局再跑腿。
NET_FILE_LINE=$(r "networkctl status $IFACE --no-pager" | grep "Network File:" || true)
echo "  cfg: $NET_FILE_LINE"
[[ "$NET_FILE_LINE" == *"/run/systemd/network/10-netplan-$IFACE.network"* ]] \
  || { echo "基线 FAIL: 生效 .network 不是 netplan 布局($NET_FILE_LINE)——L2 配对批的配置面落地前提不成立,停"; exit 2; }

# DHCP 租约续满(压缩 networkd 在断联窗内重动主地址的干扰面;dhcvert 先例)。
echo "== renew 租约(满窗)=="
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true
sleep 2
r "ip addr show dev $IFACE" > "$build/after-renew-addr.txt"
grep -q " $BASE_ADDR " "$build/after-renew-addr.txt" || { echo "renew 后主地址缺席,停"; exit 2; }

# 装前发现态(L5 还原判据):装前节点是否已有产品安装(两进程形态以
# contentd.service 为准)。
PRE_INSTALLED=$(r "systemctl cat contentd.service >/dev/null 2>&1 && echo yes || echo no")
echo "pre-install: contentd.service present=$PRE_INSTALLED"

# ── 构建:SRC_REPO HEAD 快照 + 被测写集整目录叠加,编译四程序 + 驱动 ─────
echo "build: git archive HEAD 快照 + 网络写集叠加(domain/network、helper、"
echo "       nas-helper 主、scripts/ 全树——被测代码一律取自 $repo)"
snapshot="$vm_dir/build/src-head-dz82"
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

cat > "$build/_dz82-driver-src.go" <<'DRV_EOF'
package main

// _dz82-driver-src.go — network-rollback-vertical.sh 的域编排驱动(临时
// 产物,build/ 不入 git;_ 前缀 go 工具不收录,运行前复制为无前缀临时名
// 再 go build)。import 生产代码的导出面,是产品逻辑的测试侧消费:
//   internal/domain/network.RemoteChange            — 远程修改安全流程(被测)
//   internal/domain/network.HelperApplier           — 执行腿(DHCP/地址路由)
//   internal/domain/network.HelperRollbackScheduler — helper 介导定时回退
//   internal/helper.Client                          — helper 协议真客户端
// 用法:
//   dz82-driver -mode apply   -socket S -state D -root R -delay N [-remove-addr C] [-add-addr C]
//   dz82-driver -mode dhcp    -socket S -state D -link NAME [-dhcp enable|disable]
//                            [-add-addr C] [-remove-addr C]
//   dz82-driver -mode confirm -socket S -state D -root R -digest HEX
//   dz82-driver -mode pending -socket S -state D -root R
// 输出一行 JSON:{"ok":..,"error":{"code":..,"reason":..,"intentReason":..,"index":..,
// "confirmedCount":..},"receipt":..}
//
// naslo-ohgd:dhcp 模式的配对批词形——-add-addr 与 dhcp 词同批(static-address
// 先落地,存活推演只认配置面地址;裸 disable 批投影地址集空必被 PLAN_DRIFT
// 拒),-remove-addr 排在同批末位(内核删词收尾;drop-in 由场景复原段摘除)。
//
// 台账目录由驱动自建(os.MkdirAll 0700,与两进程装配的形状同款)——场景
// 不代建目录(naslo-t55k:手工建目录正是被删除的缺陷步)。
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
	removeAddr := flag.String("remove-addr", "", "要移除的地址(CIDR)")
	addAddr := flag.String("add-addr", "", "要添加的地址(CIDR)")
	digest := flag.String("digest", "", "确认的 plan digest")
	dhcpWord := flag.String("dhcp", "", "apply 批的随行 dhcp 词(可选:enable|disable;nra9 断联臂用 disable)")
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
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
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
		if *removeAddr != "" {
			intents = append(intents, network.Intent{Kind: network.IntentKindAddrRemove, Link: *link, Addr: *removeAddr})
		}
		if *addAddr != "" {
			intents = append(intents, network.Intent{Kind: network.IntentKindAddrAdd, Link: *link, Addr: *addAddr})
		}
		// naslo-nra9:apply 批的随行 dhcp 词(缺省不发——L4 加址臂不带
		// dhcp 词)。disable 排批尾:配对门(checkRemoteDhcpDisablePairing)
		// 要求 static-address 先于 disable,add 词在前,词序即满足;disable
		// 的反演(dhcp-enable)由回退脚本按批推导。
		switch *dhcpWord {
		case "":
		case "disable":
			intents = append(intents, network.Intent{Kind: network.IntentKindDHCPDisable, Link: *link})
		case "enable":
			intents = append(intents, network.Intent{Kind: network.IntentKindDHCPEnable, Link: *link})
		default:
			die(fmt.Errorf("unknown dhcp word %q", *dhcpWord))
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
		// naslo-ohgd 配对批词形:static-address 先于 dhcp 词落地(netplan
		// 布局落配置面 Address= drop-in——存活推演只认配置面地址;裸
		// disable 批动态租约被逐出投影后投影地址集空,必被拒),addr-remove
		// 排同批末位(内核删词;drop-in 摘除归场景复原段)。
		var intents []network.Intent
		if *addAddr != "" {
			intents = append(intents, network.Intent{Kind: network.IntentKindAddrAdd, Link: *link, Addr: *addAddr})
		}
		intents = append(intents, network.Intent{Kind: kind, Link: *link})
		if *removeAddr != "" {
			intents = append(intents, network.Intent{Kind: network.IntentKindAddrRemove, Link: *link, Addr: *removeAddr})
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

// emitTyped 把 typed 错误折成一行 JSON(code/reason/intentReason/index/
// confirmedCount 机器可 grep;存活推演拒的 intentReason 是归因证据)。
func emitTyped(err error) {
	var e *errs.Error
	if errors.As(err, &e) {
		d := map[string]string{"code": string(e.Code)}
		for _, k := range []string{"reason", "intentReason", "index", "confirmedCount"} {
			if v := e.Details[k]; v != "" {
				d[k] = v
			}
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

drv_src="$snapshot/dz82-driver-main.go"
cp "$build/_dz82-driver-src.go" "$drv_src"
# 驱动源复制进快照模块树内编译(netiso/netvert 同款:internal 包规则只
# 放行模块内代码,树外文件报 use of internal package not allowed)。
(
  cd "$snapshot"
  go build -trimpath -buildvcs=false -o "$build/dz82-driver" ./dz82-driver-main.go
) || { echo "驱动编译失败,停"; exit 2; }
(
  cd "$snapshot"
  go build -trimpath -buildvcs=false -o "$build/bin/" ./cmd/contentd ./cmd/nas-manager ./cmd/nas-helper ./cmd/nas-recovery
) || { echo "四程序编译失败,停"; exit 2; }
rm -f "$drv_src"
echo "build: ok"

# ── L0 车辆举证 ───────────────────────────────────────────────────────────
echo "== L0 定时动作选型举证 =="
r 'command -v at atq atrm 2>/dev/null || echo at-absent' | sed 's/^/  L0: /'
r 'command -v systemd-run && systemctl --version | head -1' | sed 's/^/  L0: /'
if r 'command -v at >/dev/null 2>&1'; then
  echo "L0: golden 出现了 at —— 与选型证据(2026-10-07 实测缺席)不符,停(重新取证)"; exit 2
fi
r 'command -v systemd-run >/dev/null' || { echo "L0: systemd-run 缺席,停"; exit 2; }

# ── L1 生产安装 + 安装态自洽观察 ──────────────────────────────────────────
echo "== L1 生产安装(install.sh;helper 以生产单元 flags 运行,零手工步)=="
r "sudo rm -rf /tmp/dz82-driver /tmp/dz82-l1.json /tmp/naslo-install-pkg $STATE_DIR" 2>/dev/null || true
r "sudo pkill -x dz82-nas-helper 2>/dev/null; true"  # 清掉旧版场景残留的手工 helper(comm 精确匹配,不自杀)
scp -q "${SSH_OPTS[@]}" "$build/dz82-driver" "$remote:/tmp/dz82-driver"
r 'chmod 755 /tmp/dz82-driver'
# 安装包(scripts/ 全树 + 四程序)宿主侧打包、scp 单文件上节点。
# 四程序在 $build/bin(宿主侧 -o 目录),scripts 在快照内——两个 -C 各就各位。
( cd "$snapshot" && tar -czf "$build/naslo-install-pkg.tgz" -C "$snapshot" scripts -C "$build" bin )
scp -q "${SSH_OPTS[@]}" "$build/naslo-install-pkg.tgz" "$remote:/tmp/naslo-install-pkg.tgz"
r "sudo rm -rf /tmp/naslo-install-pkg && sudo mkdir -p /tmp/naslo-install-pkg && sudo tar -C /tmp/naslo-install-pkg -xzf /tmp/naslo-install-pkg.tgz"
r "sudo bash /tmp/naslo-install-pkg/scripts/install.sh --bin-dir /tmp/naslo-install-pkg/bin" \
  || { echo "L1 FAIL: install.sh 非零退出"; exit 2; }

echo "-- L1 安装态自洽观察(写后必观察,ACK 不算证据)--"
UNIT_EXEC=$(r "systemctl cat nas-helper.service --no-pager" | grep '^ExecStart=' || true)
echo "  ExecStart: $UNIT_EXEC"
echo "$UNIT_EXEC" | grep -q -- "-write-root /etc/systemd/network" || { echo "L1 FAIL: 生产单元缺 DHCP drop-in 写根"; exit 2; }
# naslo-ktgq:回退产物根必须是**非**写根——脚本内容只能经
# rollback.schedule 词表门进回退根,file.write 写面不得覆盖它。
if echo "$UNIT_EXEC" | grep -q -- "-write-root $ROLLBACK_ROOT"; then
  echo "L1 FAIL: 回退产物根 $ROLLBACK_ROOT 不得再是 file.write 写根(naslo-ktgq)"; exit 2
fi
RB_STAT=$(r "sudo stat -c '%04a %U:%G' $ROLLBACK_ROOT")
echo "  rollback dir: $ROLLBACK_ROOT → $RB_STAT"
# naslo-2lq3:旧布局回退根必须缺席(迁移已摘除,不双读);祖先 /var/lib 为
# root:root 0755(schedule 写门的祖先属主纪律,naslo-gd7h)。
r "sudo test ! -e $LEGACY_ROLLBACK_ROOT" || { echo "L1 FAIL: 旧布局回退根 $LEGACY_ROLLBACK_ROOT 仍在(naslo-2lq3 迁移未摘除)"; exit 2; }
VARLIB_STAT=$(r "sudo stat -c '%04a %U:%G' /var/lib" 2>/dev/null || true)
echo "  rollback ancestor: /var/lib → $VARLIB_STAT"
[ "$VARLIB_STAT" = "0755 root:root" ] || { echo "L1 FAIL: 回退根祖先 /var/lib 观察值异常: $VARLIB_STAT(naslo-2lq3 布局裁决)"; exit 2; }
[ "$RB_STAT" = "0750 root:naslo" ] || { echo "L1 FAIL: 回退目录观察值异常: $RB_STAT（期望 0750 root:naslo）"; exit 2; }
ACTIVE=$(r "systemctl is-active nas-helper.service contentd.service nas-manager.service" | tr '\n' ' ')
echo "  active: $ACTIVE"
echo "$ACTIVE" | grep -q "active" || { echo "L1 FAIL: 服务未 active"; exit 2; }
FW=$(r "sudo journalctl -u nas-helper.service -n 30 --no-pager | grep -o 'file.write' | head -1")
[ "$FW" = "file.write" ] || { echo "L1 FAIL: helper 注册动作不含 file.write（生产面仍无受控写）"; exit 2; }
echo "  helper 注册动作含 file.write（journal 逐字在案）"
echo "L1 PASS"

# ── L2 DHCP apply 腿(产品编排;naslo-ohgd 配对裁决重设计;断联窗经 qemu-ga 带外驱动)
# 域语义与实机事实(本轮 VM 逐字取证):
#   - 已有动态租约的链路上 dhcp-enable 是冗余写、预检拒绝(ReasonAlready
#     Present);「无动态租约」的前提手工 ip addr del 造不出(networkd 客
#     户端秒级重申)——只有 dhcp-disable 的 DHCP=no drop-in 能确定性拿到。
#   - naslo-ohgd(btz6/iikt 配对裁决后的世界):纯 disable 批必被管理路径
#     存活推演拒——compensateReloadProjection 把 DHCPDisable 批的动态租约
#     逐出投影,无配置面地址的裸批投影地址集空 → PLAN_DRIFT/intentReason=
#     ADMIN_PATH_LOST(计划校验期,零效应)。disable 因此走配对批:static
#     .50 同批先落配置面(Address= drop-in,naslo-iikt——reload 清不掉
#     配置面地址),管理路径迁移到 .50。
#   - enable 腿的存活投影同理只认配置面地址:配对静态词必须与 enable 同批
#     (观测配置面在零执行门槛不 seed,configFace 只继承本批已确认前缀),
#     addr-remove 排同批末位做内核删词收尾(drop-in 摘除归复原段)。
#   - 全新 drop-in 目录的首次 networkctl reload 存在不拾取竞态——NOT_
#     EFFECTIVE 是产品的诚实结算,按其重入路径(re-observe → 重应用,
#     file.write 幂等)重试,上限 3 次。
echo "== L2 DHCP apply 腿(配对批,HelperApplier.Apply 经生产 helper;断联窗带外)=="
r "sudo test ! -e $DROPIN_DIR && echo '  precheck: drop-in dir absent (装机态)'"
echo "-- L2a 裸 dhcp-disable:计划校验期 typed 拒(PLAN_DRIFT,零效应)--"
# 配对裁决后的当前契约:裸 disable 批(无同批 static-address)投影地址集空,
# 存活推演整批拒——拒是 PASS 行为(network-paired 场景 L2 同纪律:那面钉
# RemoteChange 配对门 UNPAIRED,本面钉执行腿存活推演 PLAN_DRIFT,两层各归
# 其位)。拒绝发生在任何执行之前,零效应逐项坐实。
L2A=$(r "sudo -u naslo-manager /tmp/dz82-driver -mode dhcp -dhcp disable -socket $HELPER_SOCK -state $STATE_DIR -link $IFACE" 2>&1)
echo "  L2a bare disable: $L2A"
echo "$L2A" | grep -q '"ok":false' || { echo "L2 FAIL: 裸 disable 未被拒绝(配对裁决后存活推演应拒): $L2A"; exit 2; }
echo "$L2A" | grep -q '"code":"NETWORK_APPLY_BLOCKED"' || { echo "L2 FAIL: 码不是 NETWORK_APPLY_BLOCKED: $L2A"; exit 2; }
echo "$L2A" | grep -q '"reason":"NETWORK_PLAN_DRIFT"' || { echo "L2 FAIL: reason 不是 NETWORK_PLAN_DRIFT: $L2A"; exit 2; }
echo "$L2A" | grep -q '"intentReason":"NETWORK_ADMIN_PATH_LOST"' || { echo "L2 FAIL: intentReason 不是 ADMIN_PATH_LOST(归因不是存活推演): $L2A"; exit 2; }
echo "$L2A" | grep -q '"index":"0"' || { echo "L2 FAIL: 拒绝未携带 index=0: $L2A"; exit 2; }
echo "-- L2a 零效应逐项核验(计划期拒绝,逐项坐实)--"
r "ip -4 -o addr show dev $IFACE | grep -q ' $SPARE_HOST/24 ' && exit 1 || exit 0" || { echo "L2 FAIL: 配对静态地址落了(拒绝带效应)"; exit 2; }
r "sudo test ! -e $DROPIN_DIR" || { echo "L2 FAIL: drop-in 目录被写(拒绝带效应)"; exit 2; }
[ "$(r "systemctl list-timers --all --no-pager | grep -c naslo-net-rollback || true")" = "0" ] || { echo "L2 FAIL: 遗留回退 timer(拒绝带效应)"; exit 2; }
r "sudo test ! -e $STATE_DIR/pending-rollback.json" || { echo "L2 FAIL: 台账被写(拒绝带效应)"; exit 2; }
r "ip -4 -o addr show dev $IFACE scope global" | grep -q " dynamic" || { echo "L2 FAIL: 拒绝动了动态租约(拒绝带效应)"; exit 2; }
ssh_ok || { echo "L2 FAIL: 管理面失联(拒绝带效应)"; exit 2; }
echo "  L2a: 无地址/drop-in/timer/台账,租约与管理面原样——零效应可证(裸 disable 拒为 PASS 行为)"
echo "-- L2b 配对 dhcp-disable:[static <pair> → dhcp-disable](setsid 承受断联;"
echo "   结算=租约确定性消失 + 配对静态配置面存活;管理路径迁往配对静态)--"
# 配对静态梯级:首发 .50;重入时若前次配对静态已迟到落地(批内对已观测在场
# 的地址再 add 必被预览判 AlreadyPresent),按产品重入路径 re-observe →
# re-plan 换梯级新址,不硬闯、不把竞态折成失败。
PAIR_LADDER=("$SPARE_CONFIRM" "$STATIC_ADDR_60" "192.168.79.61/24")
pair_addr=""
disable_ok=""
for attempt in 1 2 3; do
  if ga_exec "ip -4 -o addr show dev $IFACE" | grep -q " dynamic"; then
    : # 租约仍在,需要一次 disable 编排
  else
    echo "  L2b: 动态租约已不在(前次效应迟到落地),事实成立免发"
    disable_ok="yes"
    if [ -z "$pair_addr" ]; then
      # 免发路径也要可断言的配对静态:取梯级首个在场的(前次落地件)。
      pair_addr=""
      for c in "${PAIR_LADDER[@]}"; do
        if ga_exec "ip -4 -o addr show dev $IFACE" | grep -q " ${c%/*}/24 "; then pair_addr="$c"; break; fi
      done
      [ -n "$pair_addr" ] || pair_addr="${PAIR_LADDER[0]}"
    fi
    break
  fi
  pair_addr="${PAIR_LADDER[$((attempt-1))]}"
  if ga_exec "ip -4 -o addr show dev $IFACE" | grep -q " ${pair_addr%/*}/24 "; then
    for c in "${PAIR_LADDER[@]}"; do
      if ! ga_exec "ip -4 -o addr show dev $IFACE" | grep -q " ${c%/*}/24 "; then pair_addr="$c"; break; fi
    done
    echo "  L2b: 前次配对静态已迟到落地——配对静态重规划为 $pair_addr(re-observe → re-plan)"
  fi
  r "sudo rm -f /tmp/dz82-l2b.json"
  r "sudo sh -c 'sudo -u naslo-manager setsid nohup /tmp/dz82-driver -mode dhcp -dhcp disable -add-addr $pair_addr -socket $HELPER_SOCK -state $STATE_DIR -link $IFACE > /tmp/dz82-l2b.json 2>&1 & echo started'" >/dev/null
  L2B=$(ga_exec "for i in \$(seq 1 40); do grep -q '^{\"' /tmp/dz82-l2b.json 2>/dev/null && break; sleep 1; done; cat /tmp/dz82-l2b.json" 60 || true)
  echo "  L2b disable(配对 $pair_addr)[attempt $attempt]: $L2B"
  if echo "$L2B" | grep -q '"ok":true'; then disable_ok="yes"; break; fi
  echo "$L2B" | grep -q 'NETWORK_INTENT_NOT_EFFECTIVE' || { echo "L2 FAIL: dhcp-disable 结局不是诚实结算: $L2B"; exit 2; }
  sleep 2   # 产品的重入路径:re-observe → 重应用(file.write 幂等;目录已在,首次 reload 竞态消除)
done
[ -n "$disable_ok" ] || { echo "L2 FAIL: dhcp-disable 3 次重试仍 NOT_EFFECTIVE"; exit 2; }
[ -n "$pair_addr" ] || pair_addr="$SPARE_CONFIRM"
pair_host="${pair_addr%/*}"
PAIR_DROPIN_FILE="$(addr_dropin_path "$pair_addr")"
DYN=$(ga_exec "ip -4 -o addr show dev $IFACE" || true)
if echo "$DYN" | grep -q " dynamic"; then
  echo "L2 FAIL: 结算后动态租约仍在"; exit 2
fi
echo "  L2b: 动态租约已确定性消失(带外读回坐实)"
ga_exec "ip -4 -o addr show dev $IFACE | grep -q ' $pair_host/24 '" 30   || { echo "L2 FAIL: 配对静态 $pair_host 未存活(配置面 Address= drop-in 应活过 reload)"; exit 2; }
echo "  L2b: 配对静态 $pair_host 配置面存活(reload 清不掉配置面地址——管理路径迁移)"
L2B_DHCP_DROPIN=$(ga_exec "sudo cat $DROPIN_DIR/naslo-dhcp.conf" 30 || true)
echo "  L2b dhcp drop-in: $(echo "$L2B_DHCP_DROPIN" | tr '\n' '|')"
[ "$L2B_DHCP_DROPIN" = "[Network]
DHCP=no" ] || { echo "L2 FAIL: dhcp drop-in 内容不是 [Network]/DHCP=no: $L2B_DHCP_DROPIN"; exit 2; }
L2B_ADDR_DROPIN=$(ga_exec "sudo cat $PAIR_DROPIN_FILE" 30 || true)
echo "  L2b addr drop-in: $(echo "$L2B_ADDR_DROPIN" | tr '\n' '|')"
[ "$L2B_ADDR_DROPIN" = "[Network]
Address=$pair_addr" ] || { echo "L2 FAIL: addr drop-in 内容不是 Address=$pair_addr: $L2B_ADDR_DROPIN"; exit 2; }
ssh_host_ok "$pair_host" || { echo "L2 FAIL: SSH 经 $pair_host 不通(配对批后管理路径未迁移到配置面静态)"; exit 2; }
echo "  L2b: SSH 经 $pair_host 存活(管理路径迁移坐实;.11 租约面已确定性消失)"
echo "-- L2c 配对 dhcp-enable:[static <fresh> → dhcp-enable → addr-remove $pair_addr]"
echo "   (带外;存活静态必须是批后世界上不在场的新址——L2b 配对静态已观测在场,"
echo "    批内再 add 必被预览判 AlreadyPresent;配对静态词保存活投影,reload 重启"
echo "    客户端、真 DHCP 事务重取租约,内核删词收尾 L2b 的配对静态;"
echo "    结算=租约在场 + L2b 配对静态内核面缺席)--"
enable_addr=""
# 带外选新址:L2b 后 .11 租约面已确定性消失,SSH 主路径不可达——候选在场性
# 判据必须走 qemu-ga(写后必观察:失联产生的空输出不是「不在场」证据)。
for c in "$STATIC_ADDR_60" "192.168.79.61/24" "192.168.79.62/24"; do
  if ! ga_exec "ip -4 -o addr show dev $IFACE" | grep -q " ${c%/*}/24 "; then enable_addr="$c"; break; fi
done
[ -n "$enable_addr" ] || { echo "L2 FAIL: 批后世界找不到不在场的存活静态候选(.60/.61/.62 都在场?)"; exit 2; }
enable_host="${enable_addr%/*}"
ENABLE_DROPIN_FILE="$(addr_dropin_path "$enable_addr")"
L2DHCP=$(ga_exec "sudo -u naslo-manager /tmp/dz82-driver -mode dhcp -dhcp enable -add-addr $enable_addr -remove-addr $pair_addr -socket $HELPER_SOCK -state $STATE_DIR -link $IFACE" 90)
echo "  L2c enable(配对批 $enable_addr → enable → remove $pair_addr): $L2DHCP"
echo "$L2DHCP" | grep -q '"ok":true' || { echo "L2 FAIL: DHCP enable 未成功(生产 helper 面分叉?): $L2DHCP"; exit 2; }
ssh_back=""
for i in $(seq 1 30); do
  if ssh_ok; then ssh_back="yes"; break; fi
  sleep 1
done
[ -n "$ssh_back" ] || { echo "L2 FAIL: enable 后管理面未回归"; exit 2; }
if r "ip -4 -o addr show dev $IFACE scope global" | grep -q " dynamic"; then
  echo "  L2c: 动态租约在读回坐实(产品结算 + 内核读回一致)"
else
  echo "  L2 FAIL: 回执 ok 但内核读回无动态租约(域结算与内核读回不一致)"; exit 2
fi
r "ip -4 -o addr show dev $IFACE | grep -q ' $pair_host/24 ' && exit 1 || exit 0"   || { echo "L2 FAIL: 同批 addr-remove 未收尾($pair_host 内核面仍在)"; exit 2; }
echo "  L2c: 同批 addr-remove 收尾坐实($pair_host 内核面缺席;addr drop-in 摘除归复原段)"
r "ip -4 -o addr show dev $IFACE | grep -q ' $enable_host/24 '" \
  || { echo "L2 FAIL: enable 腿的配对静态 $enable_host 未存活(配置面 Address= drop-in 应活过 reload)"; exit 2; }
echo "  L2c: 配对静态 $enable_host 配置面存活(enable 腿的管理路径在批内落地)"
DROPIN_FILE=$(r "sudo ls $DROPIN_DIR/naslo-dhcp.conf")
[ "$DROPIN_FILE" = "$DROPIN_DIR/naslo-dhcp.conf" ] || { echo "L2 FAIL: drop-in 文件缺席: $DROPIN_FILE"; exit 2; }
DROPIN_DIR_STAT=$(r "sudo stat -c '%04a %U:%G' $DROPIN_DIR")
DROPIN_CONTENT=$(r "sudo cat $DROPIN_DIR/naslo-dhcp.conf")
echo "  drop-in dir: $DROPIN_DIR → $DROPIN_DIR_STAT"
echo "  drop-in content: $(echo "$DROPIN_CONTENT" | tr '\n' '|')"
echo "$DROPIN_CONTENT" | grep -q '^DHCP=ipv4$' || { echo "L2 FAIL: drop-in 内容不是 DHCP=ipv4"; exit 2; }
ADDR_DROPIN_READ=$(r "sudo cat $ENABLE_DROPIN_FILE")
echo "  addr drop-in content($enable_addr): $(echo "$ADDR_DROPIN_READ" | tr '\n' '|')"
[ "$ADDR_DROPIN_READ" = "[Network]
Address=$enable_addr" ] || { echo "L2 FAIL: addr drop-in($enable_addr)内容不是 Address=$enable_addr: $ADDR_DROPIN_READ"; exit 2; }
echo "$DROPIN_DIR_STAT" | grep -Eq '^07[0-7][05] ' && ! echo "$DROPIN_DIR_STAT" | grep -Eq '^0[0-7][2367] ' || { echo "L2 FAIL: 受控创建的目录位含组/他者写位(gateWritePath 链保护破坏): $DROPIN_DIR_STAT"; exit 2; }
echo "$DROPIN_DIR_STAT" | grep -Eq '^0755 ' || { echo "L2 FAIL: 受控创建的目录位非 0755(消费方守护进程可读面破坏): $DROPIN_DIR_STAT"; exit 2; }
echo "  L2: 受控父目录创建 + dhcp/addr 双词落盘 + reload + 租约双向结算全绿(生产编排;断联窗带外,零手工配置步)"
# L2 复原:删 drop-in(dhcp + 本腿全部 addr 件)+ reload(基线 netplan 配置本身
# 启 DHCP,dhcvert 先例:移除 naslo drop-in 后 networkd 维持 DHCP 客户端,租约
# 存活)→ 清驱动台账 → 等主地址回来(31s 内;不回则场景失败,不硬闯)。
r "sudo rm -rf $DROPIN_DIR && sudo networkctl reload"
r "sudo rm -f $STATE_DIR/pending-rollback.json"
base_back=""
for i in $(seq 1 30); do
  if r "ip -4 -o addr show dev $IFACE scope global" | grep -q " $BASE_ADDR "; then base_back="yes"; break; fi
  sleep 1
done
[ -n "$base_back" ] || { echo "L2 FAIL: 复原后主地址未回来"; exit 2; }
r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true
sleep 3
r "sudo test ! -e $DROPIN_DIR && echo '  L2 复原核验: drop-in 零残留(dhcp+addr 全部件)'"
for c in "${PAIR_LADDER[@]}" "$STATIC_ADDR_60" "192.168.79.62/24"; do
  r "ip -4 -o addr show dev $IFACE" | grep -q " ${c%/*}/24 " && { echo "L2 FAIL: ${c%/*} 残留"; exit 2; } || echo "  L2 复原核验: ${c%/*} 无残留"
done
r "ip route show" > "$build/l2-restored-route.txt"
if diff "$build/baseline-ip-route.txt" "$build/l2-restored-route.txt" >/dev/null; then
  echo "  L2 复原核验: 路由表逐字"
else
  echo "  L2 复原: 路由表暂漂(renew 收敛窗)——L5 终判"
fi
echo "L2 PASS"

# ── L3 断联回退臂(naslo-nra9 重设计:配对 dhcp-disable 注入)──────────────
L3_PAIR=192.168.79.63/24
L3_PAIR_HOST="${L3_PAIR%/*}"
echo "== L3 断联回退臂:RemoteChange [static $L3_PAIR → dhcp-disable],确认窗 ${DELAY_BREAK}s =="
echo "   (断联=操作员路径 .11 随租约消亡;配置面静态 .63 承载宿主存活——配对门"
echo "    的设计意图;无人确认 → 定时回退按批反演:dhcp-enable × 移除 .63 × reload)"
echo "-- 驱动以 setsid 脱离 SSH 会话发起 apply(操作员路径随租约消亡,编排不得被杀死)--"
r "sudo rm -f /tmp/dz82-l1.json"
r "sudo sh -c 'sudo -u naslo-manager setsid nohup /tmp/dz82-driver -mode apply -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -delay $DELAY_BREAK -link $IFACE -add-addr $L3_PAIR -dhcp disable > /tmp/dz82-l1.json 2>&1 & echo driver-started'"
echo "-- 失联判定(host→node SSH @ $BASE_ADDR,即操作员路径;逐次留痕)--"
broke_at=""
for i in $(seq 1 30); do
  ts="$(date +%H:%M:%S)"
  if ssh_ok; then
    echo "  probe[$i] $ts up"
    sleep 1
  else
    echo "  probe[$i] $ts DOWN(操作员路径失联成立)"
    broke_at="yes"
    break
  fi
done
if [ -z "$broke_at" ]; then
  echo "L3 FAIL: 操作员路径未失联(配对 disable 未生效或未断联)。带外读回当前地址:"
  ga_exec "ip -4 -o addr show dev $IFACE" | sed 's/^/  now(ga): /' || true
  ga_exec "cat /tmp/dz82-l1.json 2>/dev/null" | sed 's/^/  receipt(ga): /' || true
  exit 2
fi
echo "  L3: SSH @ .11 已失联(操作员管理路径不可达成立)"
echo "-- 失联窗世界核验(qemu-ga 带外;配对 disable 的设计形态逐项坐实)--"
GA_ADDR=$(ga_exec "ip -4 -o addr show dev $IFACE" 30 || true)
echo "$GA_ADDR" | grep -q " $L3_PAIR_HOST/24 " || { echo "L3 FAIL: 失联窗内配对静态 $L3_PAIR_HOST 不在场(宿主存活承载缺失)"; exit 2; }
echo "$GA_ADDR" | grep -q " dynamic" && { echo "L3 FAIL: 失联窗内动态租约仍在(disable 未生效)"; exit 2; }
echo "  L3(ga): 配对静态 $L3_PAIR_HOST 在场 + 动态租约确定性消失(宿主活在配置面,操作员路径死)"
GA_TIMER=$(ga_exec "systemctl list-timers --all --no-pager 2>/dev/null | grep -c naslo-net-rollback || true" 30 || true)
[ "${GA_TIMER:-0}" -ge 1 ] || { echo "L3 FAIL: 失联窗内回退 timer 不在册(scheduled 事实缺失): $GA_TIMER"; exit 2; }
echo "  L3(ga): 定时回退 timer 在册($GA_TIMER 条;helper 介导的宿主定时动作)"
echo "-- 等待定时回退(确认窗 ${DELAY_BREAK}s + 余量;无人确认恰是被钉语义)--"
recovered=""
for i in $(seq $((DELAY_BREAK - 10)) $((DELAY_BREAK + 90))); do
  if ssh_ok; then recovered="yes"; break; fi
  sleep 1
done
if [ -z "$recovered" ]; then
  echo "L3 FAIL: 确认窗耗尽仍未恢复(定时回退未把操作员路径带回)——保留现场供取证,退出(reset 兜底由操作员执行)"
  trap - EXIT
  exit 2
fi
echo "  L3: SSH @ .11 已恢复(定时回退把操作员管理路径带回)"
r "ip addr show" > "$build/l3-after-rollback-addr.txt"
r "ip route show" > "$build/l3-after-rollback-route.txt"
grep -q " $BASE_ADDR " "$build/l3-after-rollback-addr.txt" || { echo "L3 FAIL: 主地址未复原"; exit 2; }
r "ip -4 -o addr show dev $IFACE" | grep -q " $L3_PAIR_HOST/24 " && { echo "L3 FAIL: 配对静态仍在(回退未按批反演清除)"; exit 2; }
r "sudo test ! -e $DROPIN_DIR/$(printf '%s' "$L3_PAIR" | sha256sum | awk '{print $1}' | sed 's/^/naslo-addr-/; s/$/.conf/')" \
  || { echo "L3 FAIL: 配对静态的 Address= drop-in 仍在(回退反演未移除配置面词)"; exit 2; }
echo "  L3: 配对静态内核面与配置面(drop-in)双双缺席——回退反演逐字收口"
if diff "$build/baseline-ip-route.txt" "$build/l3-after-rollback-route.txt" >/dev/null; then
  echo "  L3: 路由表逐字复原"
else
  # 已知边界(dz8.2 回退反演词表的诚实形状):反演词只携带地址事实,内核
  # 对人工重加地址派生的直连路由不带 DHCP 装饰;租约未释放,面由 renew 收敛。
  echo "  L3: 回退词表恢复地址事实;DHCP 装饰由 renew 收敛后逐字验收"
  r "sudo networkctl renew $IFACE" >/dev/null 2>&1 || true
  sleep 5
  r "ip route show" > "$build/l3-after-renew-route.txt"
  if diff "$build/baseline-ip-route.txt" "$build/l3-after-renew-route.txt" >/dev/null; then
    echo "  L3: 路由表逐字复原(renew 收敛后)"
  else
    echo "L3 FAIL: renew 后路由表与基线不一致"; diff "$build/baseline-ip-route.txt" "$build/l3-after-renew-route.txt" | head; exit 2
  fi
fi
echo "-- apply 回执 / 台账 / 结局标记 / 回退脚本(恢复后读取)--"
r 'cat /tmp/dz82-l1.json' > "$build/l3-apply-receipt.json" || true
sed 's/^/  L3 receipt: /' "$build/l3-apply-receipt.json" || true
grep -q '"ok":true' "$build/l3-apply-receipt.json" || { echo "L3 FAIL: 驱动回执不是 ok(编排未完成)"; exit 2; }
L3_PENDING=$(r "sudo -u naslo-manager /tmp/dz82-driver -mode pending -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT" 2>&1)
echo "  L3 pending: $L3_PENDING"
echo "$L3_PENDING" | grep -q 'rolled-back' || { echo "L3 FAIL: 台账未结算 rolled-back"; exit 2; }
r "sudo sh -c 'cat $ROLLBACK_ROOT/*.outcome 2>/dev/null | head -1'" > "$build/l3-outcome.txt" || true
echo "  L3 outcome marker: $(cat "$build/l3-outcome.txt")"
grep -q '^rolled-back failed-lines=0$' "$build/l3-outcome.txt" || { echo "L3 FAIL: 结局标记不是 rolled-back failed-lines=0"; exit 2; }
r "sudo sh -c 'ls $ROLLBACK_ROOT/*.sh'" | head -2 | sed 's/^/  L3 script: /' || true
r "sudo sh -c 'cat $ROLLBACK_ROOT/*.sh'" > "$build/l3-rollback-script.sh" 2>/dev/null || true
head -8 "$build/l3-rollback-script.sh" | sed 's/^/  script: /'
grep -q "dhcp" "$build/l3-rollback-script.sh" && echo "  L3 script: 反演词含 dhcp-enable 腿(批反演按词推导,逐字在案)" || true
r "sudo sh -c 'rm -f $ROLLBACK_ROOT/*.outcome $ROLLBACK_ROOT/*.sh; rm -f $STATE_DIR/pending-rollback.json'"
# 复原段:回退反演的 dhcp-enable 词落了 DHCP=ipv4 drop-in(与 L2 复原同款
# 整目录摘除;基线 netplan 配置本身启 DHCP,移除后 networkd 维持租约)——
# 零残留归 L5 终判,不在腿间留词。
r "sudo rm -rf $DROPIN_DIR && sudo networkctl reload"
echo "L3 PASS"

# ── L3b 世界钉(naslo-nra9:内核注入批在当前语义下的真实结局 = 复归)──────
# 旧 dz8.2 断联注入批(RemoteChange [-remove-addr $BASE_ADDR, -add-addr
# $WRONG_ADDR])在 iikt 之后的当下结局,升格为一等判词。复跑实证的机制
# 链(2026-10-24 本机逐字):
#   - 批内 addr-add 落配置面 drop-in → reload 触发 networkd 全链重配
#     (journal 逐字 "Reconfiguring with …")→ DHCP 客户端随重配重启、
#     重申租约 → 内核级摘除的 .11 秒级复归(valid_lft 全新租约);
#   - 对照钉:无配置面增量的裸 reload 不重配链路(无 Reconfiguring 行),
#     DHCP 客户端保持既有租约状态——内核级 ip addr del 摘除租约地址后,
#     裸 reload 不复归、renew 不复归,只有 reconfigure(或带配置增量的
#     reload)才重启客户端复归(qemu-ga 带外逐字在案)。旧注入前提的失效
#     动因是批内配置面增量驱动的重配,不是 reload 词本身。
# 由此:批后操作员路径全程存活 → §10 的确认语义原样成立(从 .11 直接
# 确认)→ 台账 confirmed,定时回退撤销,到期不回退;残余 .99 由复原段
# 摘除(boot 后内核摘除不可持续的对照面同款)。
echo "== L3b 世界钉:旧内核注入批 [-remove $BASE_ADDR + add $WRONG_ADDR] → 复归 + 可确认 =="
L3B_APPLY=$(r "sudo -u naslo-manager /tmp/dz82-driver -mode apply -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -delay $DELAY_SPARE -link $IFACE -remove-addr $BASE_ADDR -add-addr $WRONG_ADDR" 2>&1)
echo "  L3b apply: $L3B_APPLY"
echo "$L3B_APPLY" | grep -q '"ok":true' || { echo "L3b FAIL: apply 未成功: $L3B_APPLY"; exit 2; }
L3B_DIGEST=$(echo "$L3B_APPLY" | grep -o '"planDigest":"[0-9a-f]*"' | head -1 | cut -d'"' -f4)
[ -n "$L3B_DIGEST" ] || { echo "L3b FAIL: 回执缺 digest"; exit 2; }
broke_again=""
for i in $(seq 1 15); do
  if ! ssh_ok; then broke_again="yes(probe[$i])"; break; fi
  sleep 1
done
[ -z "$broke_again" ] || { echo "L3b FAIL: 操作员路径失联($broke_again)——复归钉与实证矛盾,世界又变了,重新取证"; exit 2; }
echo "  L3b: 操作员路径全程存活(批内配置面增量驱动的重配把内核摘除的租约地址复归——旧注入前提失效的机制,一等判词)"
r "ip -4 -o addr show dev $IFACE" | grep -q " $BASE_ADDR " || { echo "L3b FAIL: 主地址未复归"; exit 2; }
r "ip -4 -o addr show dev $IFACE" | grep -q " ${WRONG_ADDR%/*}/24 " || { echo "L3b FAIL: 错误地址未落地(批结算与内核读回不一致)"; exit 2; }
echo "  L3b: .11 复归在场 + .99 配置面落地(内核摘除不可持续 + 变更生效并存)"
L3B_CONFIRM=$(r "sudo -u naslo-manager /tmp/dz82-driver -mode confirm -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -digest $L3B_DIGEST" 2>&1)
echo "  L3b confirm: $L3B_CONFIRM"
echo "$L3B_CONFIRM" | grep -q 'rollback-cancelled' || { echo "L3b FAIL: 确认结局不是 rollback-cancelled"; exit 2; }
L3B_PENDING=$(r "sudo -u naslo-manager /tmp/dz82-driver -mode pending -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT" 2>&1)
echo "$L3B_PENDING" | grep -q 'confirmed' || { echo "L3b FAIL: 台账未结算 confirmed"; exit 2; }
sleep $((DELAY_SPARE + 10))
r "ip -4 -o addr show dev $IFACE" | grep -q " ${WRONG_ADDR%/*}/24 " || { echo "L3b FAIL: 确认后 .99 被回退删除"; exit 2; }
r "ip -4 -o addr show dev $IFACE" | grep -q " $BASE_ADDR " || { echo "L3b FAIL: 主地址丢失"; exit 2; }
echo "  L3b: 确认撤销定时回退,到期不回退(操作员路径存活的批,确认语义原样成立)"
r "sudo ip addr del $WRONG_ADDR dev $IFACE" || true
# 配置面收尾:批内 addr-add 落的 .99 Address= drop-in 随批成立(L3b 撤销回
# 退后配置词不回删)——复原段与 L2/L3 同款整目录摘除,不留残词残目录给 L5。
r "sudo rm -rf $DROPIN_DIR"
r "sudo rm -f $STATE_DIR/pending-rollback.json"
echo "L3b PASS"

# ── L4 确认臂(从新地址确认)─────────────────────────────────────────────
echo "== L4 确认臂:add $SPARE_CONFIRM,确认窗 ${DELAY_SPARE}s =="
L4_APPLY=$(r "sudo -u naslo-manager /tmp/dz82-driver -mode apply -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -delay $DELAY_SPARE -link $IFACE -add-addr $SPARE_CONFIRM" 2>&1)
echo "  L4 apply: $L4_APPLY"
echo "$L4_APPLY" | grep -q '"ok":true' || { echo "L4 FAIL: apply 未成功"; exit 2; }
L4_DIGEST=$(echo "$L4_APPLY" | grep -o '"planDigest":"[0-9a-f]*"' | head -1 | cut -d'"' -f4)
[ -n "$L4_DIGEST" ] || { echo "L4 FAIL: 回执缺 digest"; exit 2; }
echo "  L4 digest: $L4_DIGEST"
echo "-- 从新地址 $SPARE_CONFIRM 发起确认(§10「用户从新地址确认」)--"
L4_CONFIRM=$(ssh -i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
  -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes \
  "naslab@192.168.79.50" \
  "sudo -u naslo-manager /tmp/dz82-driver -mode confirm -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT -digest $L4_DIGEST" 2>&1) || { echo "L4 FAIL: 从 .50 的确认会话失败: $L4_CONFIRM"; exit 2; }
echo "  L4 confirm: $L4_CONFIRM"
echo "$L4_CONFIRM" | grep -q 'rollback-cancelled' || { echo "L4 FAIL: 确认结局不是 rollback-cancelled"; exit 2; }
L4_PENDING=$(r "sudo -u naslo-manager /tmp/dz82-driver -mode pending -socket $HELPER_SOCK -state $STATE_DIR -root $ROLLBACK_ROOT" 2>&1)
echo "  L4 pending: $L4_PENDING"
echo "$L4_PENDING" | grep -q 'confirmed' || { echo "L4 FAIL: 台账未结算 confirmed"; exit 2; }
echo "-- 到期观察(不回退)--"
sleep $((DELAY_SPARE + 15))
r "ip addr show dev $IFACE" > "$build/l4-after-deadline-addr.txt"
grep -q " $SPARE_CONFIRM " "$build/l4-after-deadline-addr.txt" || { echo "L4 FAIL: 确认后地址仍被回退删除"; exit 2; }
grep -q " $BASE_ADDR " "$build/l4-after-deadline-addr.txt" || { echo "L4 FAIL: 主地址丢失"; exit 2; }
echo "  L4: 到期未回退,变更成立(确认撤销定时回退)"
r "sudo ip addr del $SPARE_CONFIRM dev $IFACE" || true
# 配置面收尾(与 L3b 同款):iikt 时代 addr-add 落 Address= drop-in,内核
# 摘词不删配置词——复原段整目录摘除,不留残词残目录给 L5(mht4 轮
# L4/L5 未竟,此残留是本轮 L3b 跑通后暴露的复原段缺口)。
r "sudo rm -rf $DROPIN_DIR"
r "sudo sh -c 'rm -f $STATE_DIR/pending-rollback.json'"
echo "L4 PASS"

# ── L5 复原核验与还原 ─────────────────────────────────────────────────────
echo "== L5 复原核验 =="
r "ip route show" > "$build/final-ip-route.txt"
if diff "$build/baseline-ip-route.txt" "$build/final-ip-route.txt" >/dev/null; then
  echo "  L5: 路由表逐字复原"
else
  echo "L5 FAIL: 路由表漂移"; diff "$build/baseline-ip-route.txt" "$build/final-ip-route.txt"; exit 2
fi
LEFT_TIMERS=$(r "systemctl list-timers --all --no-pager | grep -c naslo-net-rollback || true")
[ "$LEFT_TIMERS" = "0" ] || { echo "L5 FAIL: 遗留回退 timer $LEFT_TIMERS 条"; exit 2; }
if r "sudo test -e $DROPIN_DIR"; then
  echo "L5 FAIL: DHCP drop-in 残留:"; r "sudo ls -la $DROPIN_DIR" | sed 's/^/    /'
  exit 2
fi
echo "  L5: DHCP drop-in 零残留"
ssh_ok || { echo "L5 FAIL: 节点不可达"; exit 2; }
echo "  L5: 无遗留 timer,SSH 连通,场景完成"
# 装机还原:装前无产品安装 → 卸载回裸节点(发现态还原);装前已有 → 保留。
if [ "$PRE_INSTALLED" = "no" ]; then
  echo "  L5: 装前无 contentd 服务——uninstall --purge-data 还原裸节点"
  r "sudo bash /tmp/naslo-install-pkg/scripts/uninstall.sh --purge-data" \
    || { echo "L5 FAIL: uninstall --purge-data 未成功"; exit 2; }
else
  echo "  L5: 装前已有产品安装——保留生产安装态"
fi
# 成功路径清场(失败现场保留给取证)——卸载之后清驱动残留。
r "sudo rm -rf $STATE_DIR /tmp/dz82-driver /tmp/dz82-l1.json /tmp/naslo-install-pkg /tmp/naslo-install-pkg.tgz" || true
echo "== VERDICT: PASS (L0-L5 全绿;生产安装态、零手工 helper/零手工建目录;证据在 $build 与 $log) =="
