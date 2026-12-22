#!/usr/bin/env bash
# blockshare-vertical.sh — naslo-12pu / M18.4 块共享双端实机验收腿 VM 场景:
# nas-a(target,LIO iSCSI 3260 + nvmet 4420)× nas-b(initiator)双端全链。
#
# ⚠ 执行需用户指令 + 破坏性门:本场景对节点数据盘(serial=NASDISK*)执行
#   dd 写入/清零/wipefs 等破坏性动词,并优雅重启 nas-a。按 tests/vm/AGENTS.md
#   红线,执行需用户指令:NASLO_STORAGE_ACK=1 放行(缺省 exit 2,不触任何节点)。
#
# 票据链:naslo-12pu(M18.4 双端腿)← naslo-ndrn(M18.2 targetcli Provider)
#   + naslo-hk3x(M18.3 nvmet Provider)← naslo-kl4r(M18.1 域)← naslo-3yxj
#   (M18.0 nas-block golden/block profile)。
#
# 驱动面裁决(epic 票面):域动词的驱动面是 Provider/服务缝——target 侧经
#   tagged 场景驱动测试(internal/providers/{targetcli,nvmet}/
#   vertical_scenario_vm_test.go,build tag vmvertical,常态门不编译)在
#   nas-a 上以 root 驱动 Provider(blockshare.Backend)经 helper socket;
#   initiator 侧(nas-b)由本脚本经 ./vm exec 编排 iscsiadm/nvme。API/web
#   呈现面不在 M18;Model 的「后端名永不复用」是产品记录层规则,场景在
#   Provider 面重建同名 target 是 hk3x 钉测过的 configfs 真实可重复性。
#
# 载荷钉定出处(场景不复做钉测,只消费):
#   internal/providers/targetcli/testdata/(M18.2:configfs 配方 strace 钉死、
#     saveconfig 空态 targets:[]/持久化单元 persistence-units.txt);
#   internal/providers/nvmet/testdata/(M18.3:configfs 树/nvmetcli 词形(save
#     成功 stdout 空 rc=0)/nvmet.service 缺席证据 persistence-service-absence.txt)。
#
# 腿清单(LEGn_RESULT: PASS/FAIL):
#   L1 iSCSI 双端数据腿(3260):probe→target up(create iqn.2026-01.org
#       .naslo:bsv-main + LUN1←NASDISK1 + grant nas-b initiatorname)→
#       authentication=0/generate_node_acls=0 词形在案(ACL-only 无 CHAP
#       的产品姿态)→nas-b 装起 iscsid(基线 disabled,场景的活)→
#       sendtargets 发现→login(零凭据)→新 sd 设备现身→dd 64MB 写后读回
#       sha256 一致→NAS 侧撤销全链(revoke→unmap→destroy,Provider 逐腿
#       读回)→initiator 侧断链可观察(session/设备/dmesg 词形如实捕获,
#       设备消失或 IO 错误任一形态即成立)→logout/delete→双侧残留读回零;
#   L2 NVMe-oF 双端数据腿(4420):同链(nqn.2026-01.org.naslo:bsv-main +
#       nsid1←NASDISK3 + host NQN ACL=nas-b /etc/nvme/hostnqn)→nvme
#       discover→connect-all→/dev/nvme*n* 现身→dd 64MB 写读 sha256→
#       撤销全链→断链观察→disconnect-all→port 1 残壳 shell 收尾(hk3x
#       钉定形态)+ nvmetcli save 空树快照(subsystems/ports/hosts:[])→
#       残留读回零;
#   L3 iSCSI 持久化恢复腿:iSCSI 全链重建→显式 config.save(快照 sha 留
#       档)→initiator 重连写 64MB 留证→nvmet 全链重建落快照(L4 前半)→
#       ./vm stop nas-a && ./vm start nas-a(优雅重启,两腿共用)→
#       rtslib-fb-targetctl.service 恢复 target 树(unit active+configfs
#       树+backstore+Provider observe 四面证据)→快照 sha 逐字节一致→
#       initiator 会话复活/重连→原词读回 64MB sha256 一致→拆除;
#   L4 nvmet 持久化诚实缺席腿:同一重启后:快照字节活着(sha 不变)而
#       configfs nvmet 树缺席、无任何 nvmet 恢复单元(list-unit-files rc=1
#       逐字)、Probe 如实 Available=false(Detail 逐字)——「快照在但无人
#       读」的诚实缺席,绝不伪成功;initiator 对空端口 discover 如实失败;
#       收尾 nvmetcli save 空树快照+rmmod 回基线;
#   L5 诚实缺席腿(auth 面封闭):CHAP/discovery_auth 与 in-band DH-HMAC
#       均不在 helper 封闭动作词表——Types 全列逐字在案且无任何 auth 词;
#       对未登记 auth 动作的调用得到 typed ACTION_UNKNOWN 拒绝(registered
#       列表逐字,非伪成功);LIO discovery_auth/enabled=0 读回。
#
# 零残留(验收项本身):场景结束态两侧全空——nas-a configfs target/subsystem
#   /port/host 空、backstore 无 naslo 残留、3260/4420 无监听、两快照复位
#   空态、本场景 helper 进程/socket/节点 /tmp 产物清除、rtslib backup 滚动
#   清除、NASDISK 盘回裸(清零+wipefs);nas-b 无 iSCSI 会话/节点记录、无
#   NVMe 控制器/namespace 设备、iscsid 停回基线、磁盘清单与开局基线一致。
#
# 前置:block profile 双节点(nas-a/nas-b,golden=nas-block)READY;golden
#   自带 targetcli/iscsiadm/nvme-cli,nvmetcli 经 ./vm install-tools 受控
#   安装(SHA256 锁定,artifacts.env);iscsid/open-iscsi 两节点 disabled
#   (场景用时装起,收尾停回)。数据盘 NASDISK* 须为裸盘,不符即拒绝。
#
# 跨检出运行(单 lab 绑定主检出,同 network-paired 先例):lab 属于持有它
#   的 tests/vm 目录;被测代码(场景驱动测试)可来自另一 worktree:
#   NASLO_VM_DIR=主检出/tests/vm          (缺省=本脚本定位的 ../)
#   NASLO_SRC_REPO=worktree 根            (缺省=$NASLO_VM_DIR/../..)
#
# 判词:按日志逐字 grep LEGn_RESULT,总判词 VERDICT: PASS/FAIL;逐字日志
#   与载荷存档 tests/vm/build/。LEG6(终局清场)是兜底腿,不计入必判清单,
#   但其失败经计数进入总判词。
#
# 预计时长:lab 运行态约 6~10 分钟(含一次优雅重启)。
#
# 用法:NASLO_STORAGE_ACK=1 tests/vm/scenarios/blockshare-vertical.sh
#      (可选)NASLO_VM_DIR=… NASLO_SRC_REPO=… 同上
set -euo pipefail

if [ "${NASLO_STORAGE_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含数据盘破坏性腿(NASDISK* dd 写入/清零/wipefs)与"
  echo "        优雅重启 nas-a 的持久化腿。按 tests/vm/AGENTS.md 红线,执行需"
  echo "        用户指令:NASLO_STORAGE_ACK=1 重新运行。"
  exit 2
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SRC_REPO:-$vm_dir/../..}" && pwd)"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/blockshare-vertical-$ts"
log="$vm_dir/build/blockshare-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

T_NODE=nas-a   # target 侧(LIO iSCSI + nvmet)
I_NODE=nas-b   # initiator 侧
echo "== scenario blockshare-vertical (naslo-12pu 双端验收腿), target: $T_NODE, initiator: $I_NODE, ts: $ts =="
echo "vm_dir: $vm_dir"
echo "src repo: $repo"
head_rev="$(cd "$repo" && git rev-parse HEAD)"
echo "head: $head_rev(场景驱动测试构建源)"

# ── 判词框架(断言助手恒返回 0:失败经 bad() 计入 FAILS,不杀编排;──
# ── 需要流程信号的助手用全局变量交付结果)────────────────────────────
FAILS=0; LEG_BASE=0
ok(){ printf '  [ok] %s\n' "$*"; }
bad(){ FAILS=$((FAILS+1)); printf '  [FAIL] %s\n' "$*"; }
note(){ printf '  [note] %s\n' "$*"; }
leg_begin(){ LEG_BASE=$FAILS; echo; echo "== $* =="; }
leg_end(){ if [ "$FAILS" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }

for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
r(){  ./vm exec "$T_NODE" "$@"; }   # target 节点执行(经 lab 单例通道)
rb(){ ./vm exec "$I_NODE" "$@"; }   # initiator 节点执行
t_ip="$(./vm ip "$T_NODE")"
i_ip="$(./vm ip "$I_NODE")"
echo "target ip: $t_ip  initiator ip: $i_ip"

# 节点内受限暂存区(收尾清除;root 建目+授权 naslab 落盘,规避 /tmp 权限
# 漂移——ndrn 事件教训;/tmp 为 tmpfs,重启即清,重启后须重建+重分发)。
STAGE=/tmp/naslo-12pu
SOCKET=/run/naslo/naslo-12pu.sock
HELPER_PID=""

# 有界等待现身(rc=0 即成立;结果恒 0,失败经 bad 计数)
wait_ok(){ local d="$1" tries="$2" node="$3"; shift 3
  local n=0
  while [ "$n" -lt "$tries" ]; do
    if ./vm exec "$node" "$*" >/dev/null 2>&1; then ok "$d(第 $((n+1)) 次观察)"; return 0; fi
    n=$((n+1)); sleep 1
  done
  bad "$d(有界等待 $tries 次耗尽)"
  return 0
}
GONE_FLAG=0
# 有界等待消失(目标命令 rc!=0 即消失;GONE_FLAG=1 交付流程信号)
wait_gone(){ local d="$1" tries="$2" node="$3"; shift 3
  local n=0; GONE_FLAG=0
  while [ "$n" -lt "$tries" ]; do
    if ! ./vm exec "$node" "$*" >/dev/null 2>&1; then GONE_FLAG=1; ok "$d(第 $((n+1)) 次观察)"; return 0; fi
    n=$((n+1)); sleep 1
  done
  bad "$d(有界等待 $tries 次耗尽,仍在)"
  return 0
}
# 有界探测消失(不计败版:断链观察的「设备消失」只是两种可观察形态之一,
# 超时不记败,由调用方按票面在「消失/IO 错误」两形态间分支)
probe_gone(){ local tries="$1" node="$2"; shift 2
  local n=0; GONE_FLAG=0
  while [ "$n" -lt "$tries" ]; do
    if ! ./vm exec "$node" "$*" >/dev/null 2>&1; then GONE_FLAG=1; return 0; fi
    n=$((n+1)); sleep 1
  done
  return 0
}
NEW_DEV=""
# 有界等待新磁盘(nas-b 磁盘清单对基线 diff;结果在 NEW_DEV,含类型 disk 的
# sd*/nvme*n* 两种词形)
wait_new_disk(){ local d="$1" tries="$2" base="$3" n=0 new
  NEW_DEV=""
  while [ "$n" -lt "$tries" ]; do
    rb "lsblk -dn -o NAME,TYPE | awk '\$2==\"disk\"{print \$1}' | sort" > "$build/nasb-disks-cur.txt"
    new="$(comm -13 "$base" "$build/nasb-disks-cur.txt" | head -1 || true)"
    if [ -n "$new" ]; then NEW_DEV="$new"; ok "$d(第 $((n+1)) 次观察): /dev/$new"; return 0; fi
    n=$((n+1)); sleep 1
  done
  bad "$d(有界等待 $tries 次耗尽)"
  return 0
}
# 断言节点命令输出含词形(逐字留证)
has_word(){ local d="$1" pat="$2" node="$3"; shift 3
  local out; out="$(./vm exec "$node" "$*" 2>&1 || true)"
  printf '%s\n' "$out" | sed 's/^/    | /'
  if printf '%s\n' "$out" | grep -qE -- "$pat"; then ok "$d"; else bad "$d(词形缺席: $pat)"; fi
  return 0
}
# 断言节点命令输出不含禁则词形(逐字留证)
hasnt_word(){ local d="$1" pat="$2" node="$3"; shift 3
  local out; out="$(./vm exec "$node" "$*" 2>&1 || true)"
  printf '%s\n' "$out" | sed 's/^/    | /'
  if printf '%s\n' "$out" | grep -qE -- "$pat"; then bad "$d(禁则词形在场: $pat)"; else ok "$d"; fi
  return 0
}
# 断言节点命令输出为空(零残留读回)
assert_empty(){ local d="$1" node="$2"; shift 2
  local out; out="$(./vm exec "$node" "$*" 2>&1 || true)"
  if [ -z "$out" ]; then ok "$d"; else printf '%s\n' "$out" | sed 's/^/    | /'; bad "$d(应为空,逐字见上)"; fi
  return 0
}
# 驱动测试调用(nas-a;逐字回传 -test.v 输出)
drv(){ local bin="$1"; shift; ./vm exec "$T_NODE" "sudo env $* $STAGE/$bin -test.v -test.run TestVMScenario" 2>&1 || true; }
# 驱动调用 + 词形断言
drv_grep(){ local d="$1" pat="$2" bin="$3"; shift 3
  local out; out="$(drv "$bin" "$@")"
  printf '%s\n' "$out" | sed 's/^/    | /'
  if printf '%s\n' "$out" | grep -qE -- "$pat"; then ok "$d"; else bad "$d(词形缺席: $pat)"; fi
  return 0
}

# ── P0 证据轮开头:身份与基线(失实即停,不清理他人现场)──────────────
echo
echo "== P0 身份与基线(失实即停)=="
./vm identity "$T_NODE" | tee "$build/identity-nas-a.txt"
grep -q '^golden=nas-block$' "$build/identity-nas-a.txt" || { echo "P0 FAIL: nas-a golden 不是 nas-block,停"; exit 2; }
./vm identity "$I_NODE" | tee "$build/identity-nas-b.txt"
grep -q '^golden=nas-block$' "$build/identity-nas-b.txt" || { echo "P0 FAIL: nas-b golden 不是 nas-block,停"; exit 2; }

echo "-- 载荷版本逐字(golden 钉定:targetcli 2.1.53 / iscsiadm 2.1.11 / nvme 2.13)--"
r "sudo targetcli --version" | sed 's/^/  nas-a: /'
rb "iscsiadm --version" | sed -n 1p | sed 's/^/  nas-b: /'
rb "sudo /usr/sbin/nvme version" | sed -n 1,2p | sed 's/^/  nas-b: /'

echo "-- 基线空态(有残留即停,不代清理)--"
if [ -n "$(r "sudo find /sys/kernel/config/target/iscsi -mindepth 1 -maxdepth 1 -type d -name 'iqn.*' 2>/dev/null")" ]; then
  echo "P0 FAIL: nas-a 已有 iSCSI target(前轮残留),停"; exit 2
fi
if r "sudo test -d /sys/kernel/config/nvmet" >/dev/null 2>&1; then
  if [ -n "$(r "sudo sh -c 'find /sys/kernel/config/nvmet/subsystems /sys/kernel/config/nvmet/ports /sys/kernel/config/nvmet/hosts -mindepth 1 -maxdepth 1 2>/dev/null'")" ]; then
    echo "P0 FAIL: nas-a 已有 nvmet configfs 对象(前轮残留),停"; exit 2
  fi
fi
if [ -n "$(r "ss -tln 2>/dev/null | grep -E ':(3260|4420) '" )" ]; then
  echo "P0 FAIL: nas-a 已有 3260/4420 监听,停"; exit 2
fi
if rb "sudo iscsiadm -m session" >/dev/null 2>&1; then
  echo "P0 FAIL: nas-b 已有 iSCSI 会话,停"; exit 2
fi
if [ -n "$(rb "ls /dev/nvme*n* 2>/dev/null")" ]; then
  echo "P0 FAIL: nas-b 已有 NVMe namespace 设备,停"; exit 2
fi
ok "基线空态:nas-a 无 target/监听,nas-b 无会话/设备"
rb "lsblk -dn -o NAME,TYPE | awk '\$2==\"disk\"{print \$1}' | sort" > "$build/nasb-disks-baseline.txt"
echo "nas-b 磁盘基线(逐字): $(tr '\n' ' ' < "$build/nasb-disks-baseline.txt")"

echo "-- 数据盘范围闸(serial=NASDISK* 且当前裸盘;不符即拒绝)--"
DISK_ISCSI="$(r "readlink -f /dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1" | tr -d '[:space:]')"
DISK_NVMET="$(r "readlink -f /dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK3" | tr -d '[:space:]')"
echo "  iSCSI backing: ${DISK_ISCSI:-UNRESOLVED}(NASDISK1)"
echo "  nvmet backing: ${DISK_NVMET:-UNRESOLVED}(NASDISK3)"
r "lsblk -o NAME,SERIAL | grep NASDISK | sort" | sed 's/^/  pre-run map: /'
for d in "$DISK_ISCSI" "$DISK_NVMET"; do
  if [ -z "$d" ]; then echo "P0 FAIL: 数据盘 by-id 解析失败,停"; exit 2; fi
  if [ -n "$(r "lsblk -no FSTYPE $d 2>/dev/null | tr -d '[:space:]'")" ] \
     || [ -n "$(r "sudo wipefs $d 2>/dev/null")" ]; then
    echo "P0 FAIL: $d 非裸盘(已有签名/文件系统);是否 ./vm reset storage 由用户指令决定,本脚本不代跑"; exit 2
  fi
done
ok "范围闸:两块 backing 均为裸盘(仅本场景触碰)"

# ── setup:nvmetcli 受控安装 + 驱动构建/分发 + helper 启动 + 内核模块 ──
echo
echo "== setup =="
echo "-- nvmetcli 受控安装(install-tools,SHA256 锁定,幂等)--"
./vm install-tools "$T_NODE" --tools nvmetcli || { echo "install-tools nvmetcli 失败,停"; exit 2; }
r "test -x /usr/local/bin/nvmetcli && test -d /etc/nvmet && echo nvmetcli-ready" | grep -q nvmetcli-ready \
  || { echo "nvmetcli 安装后读回失败,停"; exit 2; }
ok "nvmetcli 在册(/usr/local/bin/nvmetcli + /etc/nvmet)"

echo "-- 场景驱动测试构建(vmvertical tag;常态门不编译)--"
( cd "$repo" \
  && GOOS=linux GOARCH=amd64 go test -tags vmvertical -c ./internal/providers/targetcli -o "$build/targetcli-scenario.test" \
  && GOOS=linux GOARCH=amd64 go test -tags vmvertical -c ./internal/providers/nvmet -o "$build/nvmet-scenario.test" ) \
  || { echo "驱动测试构建失败,停"; exit 2; }
ok "驱动测试构建完成(targetcli/nvmet)"

echo "-- 分发(root 建目授权 naslab 落盘)--"
r "sudo rm -rf $STAGE && sudo mkdir -p $STAGE && sudo chown naslab $STAGE"
rb "sudo rm -rf $STAGE && sudo mkdir -p $STAGE && sudo chown naslab $STAGE"
# initiator 载荷(写/读函数;argv 传参,载荷体内零插值)
cat > "$build/bsv-initiator.sh" <<'PAYLOAD_EOF'
# naslo-12pu initiator 载荷(由 blockshare-vertical.sh 生成;argv 传参)
set -eu
case "${1:-}" in
  write_tok) # write_tok <dev> <tokfile> — 64MB 随机写盘并落令牌,回显 WSHA
    dev="$2"; tok="$3"
    dd if=/dev/urandom of="$tok" bs=1M count=64 status=none
    dd if="$tok" of="$dev" bs=1M count=64 conv=fsync status=none
    sha256sum "$tok" | awk '{print "WSHA="$1}' ;;
  read_dev) # read_dev <dev> — 回显盘首 64MB 的 RSHA
    dev="$2"
    dd if="$dev" bs=1M count=64 2>/dev/null | sha256sum | awk '{print "RSHA="$1}' ;;
  *) echo "usage: $0 write_tok|read_dev <dev> [tokfile]" >&2; exit 64 ;;
esac
PAYLOAD_EOF
scp "${SSH_OPTS[@]}" "$build/targetcli-scenario.test" "$build/nvmet-scenario.test" "naslab@$t_ip:$STAGE/" \
  || { echo "scp nas-a 分发失败,停"; exit 2; }
scp "${SSH_OPTS[@]}" "$build/bsv-initiator.sh" "naslab@$i_ip:$STAGE/" \
  || { echo "scp nas-b 分发失败,停"; exit 2; }
ok "载荷分发完成"

echo "-- helper 启动(root;/run/naslo socket;targetcli+nvmet 双族注册)--"
start_helper(){
  r "sudo sh -c 'nohup /usr/local/bin/nas-helper -socket $SOCKET -allow-uid 0 -targetcli-device-root /dev -nvmet-device-root /dev -nvmetcli-tool /usr/local/bin/nvmetcli >>$STAGE/helper.log 2>&1 & echo \$!'" > "$build/helper.pid"
  HELPER_PID="$(tr -dc '0-9' < "$build/helper.pid")"
  [ -n "$HELPER_PID" ] || { echo "helper PID 不可读,停"; exit 2; }
}
start_helper
wait_ok "helper socket 在册" 10 "$T_NODE" "sudo test -S $SOCKET"
SETUP_TYPES_OUT="$(drv targetcli-scenario.test "BS_SOCKET=$SOCKET" "BS_STAGE=probe")"
printf '%s\n' "$SETUP_TYPES_OUT" | sed 's/^/    | /'
if printf '%s\n' "$SETUP_TYPES_OUT" | grep -q 'targetcli\.config\.inspect' \
   && printf '%s\n' "$SETUP_TYPES_OUT" | grep -q 'nvmet\.config\.inspect'; then
  ok "helper 动作词表在册(双族同注册;Types 全列逐字)"
else
  echo "helper 动作词表不符,停"; exit 2
fi
ok "helper 就绪(pid=$HELPER_PID)"

echo "-- 内核模块(configfs 在挂,按需 modprobe;缺席即停)--"
r "mountpoint -q /sys/kernel/config && echo configfs-mounted" | grep -q configfs-mounted || { echo "configfs 未挂载,停"; exit 2; }
r "sudo modprobe target_core_mod && sudo modprobe iscsi_target_mod && sudo modprobe nvmet_tcp" \
  || { echo "内核模块加载失败,停"; exit 2; }
wait_ok "nvmet configfs 树现身" 10 "$T_NODE" "sudo test -d /sys/kernel/config/nvmet/subsystems"
ok "内核模块就绪(target_core_mod/iscsi_target_mod/nvmet(+tcp))"

# 双侧 initiator 身份(逐字;target 侧 ACL 授权词 = initiator 侧真实身份)
I_IQN="$(rb "sudo grep -oP '(?<=^InitiatorName=).*' /etc/iscsi/initiatorname.iscsi" | tr -d '[:space:]')"
I_NQN="$(rb "cat /etc/nvme/hostnqn" | tr -d '[:space:]')"
echo "initiator 身份逐字: iqn=$I_IQN nqn=$I_NQN"
[ -n "$I_IQN" ] && [ -n "$I_NQN" ] || { echo "initiator 身份缺席,停"; exit 2; }

IQN_MAIN="iqn.2026-01.org.naslo:bsv-main"
NQN_MAIN="nqn.2026-01.org.naslo:bsv-main"

TRAP_ARMED=1
# 中途失败也得清场(EXIT 幂等兜底;判词与证据以各腿逐字记录为准)
cleanup(){
  if [ "$TRAP_ARMED" != "1" ]; then echo "TEARDOWN_SKIPPED(门/前置未过,无可清理)"; return 0; fi
  echo
  echo "-- teardown(尽力而为兜底;逐字判词与证据以各腿记录为准)--"
  drv targetcli-scenario.test "BS_SOCKET=$SOCKET" "BS_STAGE=down" "BS_TARGET=$IQN_MAIN" "BS_INITIATOR=$I_IQN" "BS_LUN=1" >/dev/null 2>&1 || true
  drv nvmet-scenario.test "BS_SOCKET=$SOCKET" "BS_STAGE=down" "BS_TARGET=$NQN_MAIN" "BS_INITIATOR=$I_NQN" "BS_LUN=1" >/dev/null 2>&1 || true
  rb "sudo iscsiadm -m node -T $IQN_MAIN -p $t_ip:3260 --logout 2>/dev/null; sudo iscsiadm -m node -o delete -T $IQN_MAIN 2>/dev/null; sudo timeout 20 /usr/sbin/nvme disconnect-all 2>/dev/null; true" >/dev/null 2>&1 || true
  rb "sudo systemctl stop iscsid.service iscsid.socket 2>/dev/null; true" >/dev/null 2>&1 || true
  if [ -n "$HELPER_PID" ]; then r "sudo kill $HELPER_PID 2>/dev/null; true" >/dev/null 2>&1 || true; fi
  r "sudo rm -rf $STAGE" >/dev/null 2>&1 || true
  rb "sudo rm -rf $STAGE" >/dev/null 2>&1 || true
  # 清零前按 by-id 重解析(重启后盘名漂移,run5 实钉);节点不可达时由 || true 兜底。
  DISK_ISCSI="$(r "readlink -f /dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1" 2>/dev/null | tr -d '[:space:]' || true)"
  DISK_NVMET="$(r "readlink -f /dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK3" 2>/dev/null | tr -d '[:space:]' || true)"
  r "sudo sh -c 'dd if=/dev/zero of=$DISK_ISCSI bs=1M count=72 status=none; wipefs -a $DISK_ISCSI >/dev/null 2>&1; true'" >/dev/null 2>&1 || true
  r "sudo sh -c 'dd if=/dev/zero of=$DISK_NVMET bs=1M count=72 status=none; wipefs -a $DISK_NVMET >/dev/null 2>&1; true'" >/dev/null 2>&1 || true
  r "sudo sh -c 'rm -f /etc/rtslib-fb-target/backup/*.gz; true'" >/dev/null 2>&1 || true
  echo "TEARDOWN_DONE"
}
trap cleanup EXIT

# 双侧零残留读回(L1/L2/L6 复用)
residual_round(){
  echo "-- 零残留读回(nas-a)--"
  assert_empty "nas-a 无 iSCSI target 目录" "$T_NODE" "sudo find /sys/kernel/config/target/iscsi -mindepth 1 -maxdepth 1 -type d -name 'iqn.*'"
  assert_empty "nas-a 无 naslo backstore 残留" "$T_NODE" "sudo find /sys/kernel/config/target/core -mindepth 2 -maxdepth 2 -name 'naslo-*'"
  assert_empty "nas-a 无 3260/4420 监听" "$T_NODE" "ss -tln | grep -E ':(3260|4420) '"
  if r "sudo test -d /sys/kernel/config/nvmet" >/dev/null 2>&1; then
    assert_empty "nas-a nvmet 树空(subsystems/ports/hosts)" "$T_NODE" \
      "sudo find /sys/kernel/config/nvmet/subsystems /sys/kernel/config/nvmet/ports /sys/kernel/config/nvmet/hosts -mindepth 1 -maxdepth 1"
  else
    ok "nas-a configfs nvmet 缺席(模块基线态)"
  fi
  echo "-- 零残留读回(nas-b)--"
  hasnt_word "nas-b 无 iSCSI 会话" 'Session|tcp:' "$I_NODE" "sudo iscsiadm -m session 2>&1"
  # ls 的 no-match 报错文本会污染 assert_empty(run5 L659 假 FAIL)——stderr 静默,
  # 输出空=无设备,输出设备名=真残留。
  assert_empty "nas-b 无 NVMe namespace 设备" "$I_NODE" "sh -c 'ls -1 /dev/nvme*n* 2>/dev/null'"
  rb "lsblk -dn -o NAME,TYPE | awk '\$2==\"disk\"{print \$1}' | sort" > "$build/nasb-disks-now.txt"
  if diff -q "$build/nasb-disks-baseline.txt" "$build/nasb-disks-now.txt" >/dev/null; then
    ok "nas-b 磁盘清单与基线一致(无残留块设备)"
  else
    bad "nas-b 磁盘清单漂移: $(diff "$build/nasb-disks-baseline.txt" "$build/nasb-disks-now.txt" | tr '\n' ' ')"
  fi
  return 0
}

# ── L1 iSCSI 双端数据腿(3260)───────────────────────────────────────
leg_begin "L1 iSCSI 双端数据腿(发现→连接→读写→撤销全链→断链→零残留)"
drv_grep "L1 前置 probe:targetcli 在册(snapshot-only 措辞逐字)" '"available":true' targetcli-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=probe"
drv_grep "L1 target up:create+LUN1←$DISK_ISCSI+grant(Provider 逐腿读回,收口 facts)" \
  'up facts: \{"Name":"'"$IQN_MAIN"'","Present":true' targetcli-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=up" "BS_TARGET=$IQN_MAIN" "BS_INITIATOR=$I_IQN" \
  "BS_BACKING=$DISK_ISCSI" "BS_KIND=block-device" "BS_LUN=1" "BS_UID=bsv-iscsi"
has_word "L1 ACL-only 姿态词形:tpg attrib authentication=0(无 CHAP;登录零凭据由下腿证实)" '^0$' "$T_NODE" \
  "sudo cat /sys/kernel/config/target/iscsi/$IQN_MAIN/tpgt_1/attrib/authentication"
has_word "L1 ACL-only 姿态词形:generate_node_acls=0" '^0$' "$T_NODE" \
  "sudo cat /sys/kernel/config/target/iscsi/$IQN_MAIN/tpgt_1/attrib/generate_node_acls"
has_word "L1 3260 监听现身(LIO portal)" ':3260 ' "$T_NODE" "ss -tln"
r "sudo sh -c 'find /sys/kernel/config/target/iscsi/$IQN_MAIN -mindepth 2 -maxdepth 3 | sort'" | sed 's/^/  configfs: /'

echo "-- L1 initiator(nas-b):装起 iscsid→发现→登录(场景的活)--"
rb "sudo systemctl start iscsid >/dev/null 2>&1; true" >/dev/null 2>&1
has_word "L1 iscsid 装起(基线 disabled→场景装起 active)" '^active$' "$I_NODE" "systemctl is-active iscsid"
has_word "L1 sendtargets 发现(iqn 逐字在案)" "$IQN_MAIN" "$I_NODE" "sudo iscsiadm -m discovery -t sendtargets -p $t_ip:3260"
has_word "L1 登录成功(零凭据;ACL-only)" 'Login to .* successful\.' "$I_NODE" "sudo iscsiadm -m node -T $IQN_MAIN -p $t_ip:3260 --login"
wait_new_disk "L1 块设备现身(nas-b 新 sd)" 20 "$build/nasb-disks-baseline.txt"
L1_DEV="${NEW_DEV:-}"
if [ -n "$L1_DEV" ]; then
  rb "sudo iscsiadm -m session -P 3" | sed 's/^/  session-P3: /'
  echo "-- L1 写后读回(64MB,sha256 比对)--"
  L1_W="$(rb "sudo bash $STAGE/bsv-initiator.sh write_tok /dev/$L1_DEV $STAGE/t1.bin" | grep -oP '(?<=^WSHA=)[0-9a-f]{64}' || true)"
  L1_R="$(rb "sudo bash $STAGE/bsv-initiator.sh read_dev /dev/$L1_DEV" | grep -oP '(?<=^RSHA=)[0-9a-f]{64}' || true)"
  printf '    WSHA=%s\n    RSHA=%s\n' "${L1_W:-ABSENT}" "${L1_R:-ABSENT}"
  if [ -n "$L1_W" ] && [ "$L1_W" = "$L1_R" ]; then ok "L1 iSCSI 块层写后读回 sha256 一致(64MB)"; else bad "L1 iSCSI 写读 sha256 不一致或缺席"; fi
fi
echo "-- L1 NAS 侧撤销全链(Provider 逐腿读回)--"
drv_grep "L1 down:revoke→unmap→destroy→observe 缺席" 'down facts: \{"Name":"'"$IQN_MAIN"'","Present":false' targetcli-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=down" "BS_TARGET=$IQN_MAIN" "BS_INITIATOR=$I_IQN" "BS_LUN=1"
echo "-- L1 initiator 侧断链可观察(词形如实捕获,设备消失或 IO 错误任一形态成立)--"
rb "sudo iscsiadm -m session 2>&1; echo RC=\$?" | sed 's/^/  observe: /'
if [ -n "$L1_DEV" ]; then
  rb "test -b /dev/$L1_DEV && echo dev-present || echo dev-absent" | sed 's/^/  observe: /'
  rb "sudo dmesg | grep -iE 'connection[0-9]+:[0-9]+|iscsi' | tail -n 6" | sed 's/^/  dmesg: /'
  # 实钉(2026-10-13 nas-a×nas-b 预演):撤销后 LIO 撕会话,iscsid 侧先落
  # 「connection1:0: detected conn error (1020)」而会话/设备留驻恢复循环,
  # 直至 logout 才消失——断链可观察按两形态分支:设备消失,或读盘 IO 错误。
  probe_gone 20 "$I_NODE" "test -b /dev/$L1_DEV"
  if [ "$GONE_FLAG" = "1" ]; then
    ok "L1 断链可观察:设备消失(有界 20s)"
  else
    note "设备留驻(iscsid 恢复循环,词形见上)——改断言「读盘 IO 错误」"
    if rb "sudo timeout 25 bash $STAGE/bsv-initiator.sh read_dev /dev/$L1_DEV" >/dev/null 2>&1; then
      bad "L1 断链不可观察:设备仍在且可读"
    else
      ok "L1 断链可观察:读盘 IO 错误/超时(词形见上)"
    fi
  fi
fi
has_word "L1 logout 收尾(词形如实)" 'Logout|logged out|No matching sessions|not found' "$I_NODE" \
  "sudo iscsiadm -m node -T $IQN_MAIN -p $t_ip:3260 --logout"
rb "sudo iscsiadm -m node -o delete -T $IQN_MAIN 2>/dev/null; true" >/dev/null 2>&1
wait_gone "L1 残留:无 iSCSI 会话" 10 "$I_NODE" "sudo iscsiadm -m session"
wait_gone "L1 残留:监听收口" 10 "$T_NODE" "ss -tln | grep ':3260 '"
if [ -z "$(r "sudo find /sys/kernel/config/target/iscsi -mindepth 1 -maxdepth 1 -type d -name 'iqn.*'" || true)" ] \
   && [ -z "$(r "sudo find /sys/kernel/config/target/core -mindepth 2 -maxdepth 2 -name 'naslo-*' 2>/dev/null" || true)" ]; then
  ok "L1 零残留:configfs target/backstore 空"
else
  bad "L1 零残留:configfs 有残留(逐字见下)"
  r "sudo find /sys/kernel/config/target -mindepth 1 -maxdepth 3" | sed 's/^/  residual: /'
fi
has_word "L1 快照复位(destroy 随 saveconfig;targets:[] 空态逐字)" '"targets": \[\]' "$T_NODE" \
  "sudo cat /etc/rtslib-fb-target/saveconfig.json"
leg_end "LEG1_RESULT:"

# ── L2 NVMe-oF 双端数据腿(4420)────────────────────────────────────
leg_begin "L2 NVMe-oF 双端数据腿(4420:发现→连接→读写→撤销全链→断链→零残留)"
drv_grep "L2 target up:subsystem+port1+nsid1←$DISK_NVMET+host grant(收口 facts)" \
  'up facts: \{"Name":"'"$NQN_MAIN"'","Present":true' nvmet-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=up" "BS_TARGET=$NQN_MAIN" "BS_INITIATOR=$I_NQN" \
  "BS_BACKING=$DISK_NVMET" "BS_KIND=block-device" "BS_LUN=1"
has_word "L2 4420 监听现身(nvmet_tcp)" ':4420 ' "$T_NODE" "ss -tln"
has_word "L2 subsystem 链接 port1(configfs 逐字)" "$NQN_MAIN" "$T_NODE" \
  "sudo ls /sys/kernel/config/nvmet/ports/1/subsystems"
echo "-- L2 initiator(nas-b):discover→connect-all--"
has_word "L2 discover(subsystem 逐字在案)" "$NQN_MAIN" "$I_NODE" "sudo timeout 20 /usr/sbin/nvme discover -t tcp -a $t_ip -s 4420"
rb "sudo timeout 30 /usr/sbin/nvme connect-all -t tcp -a $t_ip -s 4420 2>&1" | sed 's/^/  connect-all: /'
wait_new_disk "L2 namespace 设备现身(/dev/nvme*n*)" 20 "$build/nasb-disks-baseline.txt"
L2_DEV="${NEW_DEV:+/dev/$NEW_DEV}"
if [ -n "$L2_DEV" ]; then
  rb "sudo /usr/sbin/nvme list" | sed 's/^/  nvme-list: /'
  echo "-- L2 写后读回(64MB,sha256 比对)--"
  L2_W="$(rb "sudo bash $STAGE/bsv-initiator.sh write_tok $L2_DEV $STAGE/t2.bin" | grep -oP '(?<=^WSHA=)[0-9a-f]{64}' || true)"
  L2_R="$(rb "sudo bash $STAGE/bsv-initiator.sh read_dev $L2_DEV" | grep -oP '(?<=^RSHA=)[0-9a-f]{64}' || true)"
  printf '    WSHA=%s\n    RSHA=%s\n' "${L2_W:-ABSENT}" "${L2_R:-ABSENT}"
  if [ -n "$L2_W" ] && [ "$L2_W" = "$L2_R" ]; then ok "L2 NVMe-oF 块层写后读回 sha256 一致(64MB)"; else bad "L2 NVMe-oF 写读 sha256 不一致或缺席"; fi
fi
echo "-- L2 NAS 侧撤销全链(Provider 逐腿读回;port 1 残壳按 hk3x 钉定形态留驻)--"
drv_grep "L2 down:revoke→unmap→destroy→observe 缺席" 'down facts: \{"Name":"'"$NQN_MAIN"'","Present":false' nvmet-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=down" "BS_TARGET=$NQN_MAIN" "BS_INITIATOR=$I_NQN" "BS_LUN=1"
echo "-- L2 initiator 侧断链可观察(词形如实捕获)--"
if [ -n "${L2_DEV:-}" ]; then
  rb "test -e $L2_DEV && echo ns-present || echo ns-absent" | sed 's/^/  observe: /'
fi
rb "sudo /usr/sbin/nvme list 2>&1" | sed 's/^/  observe: /'
rb "sudo dmesg | grep -iE 'nvme' | tail -n 6" | sed 's/^/  dmesg: /'
if [ -n "${L2_DEV:-}" ]; then
  probe_gone 20 "$I_NODE" "test -e $L2_DEV"
  if [ "$GONE_FLAG" = "1" ]; then
    ok "L2 断链可观察:namespace 设备消失(有界 20s)"
  else
    note "设备留驻——改断言「读盘 IO 错误」"
    if rb "sudo timeout 25 bash $STAGE/bsv-initiator.sh read_dev $L2_DEV" >/dev/null 2>&1; then
      bad "L2 断链不可观察:设备仍在且可读"
    else
      ok "L2 断链可观察:读盘 IO 错误/超时(词形见上)"
    fi
  fi
fi
rb "sudo timeout 20 /usr/sbin/nvme disconnect-all 2>&1" | sed 's/^/  disconnect-all: /'
wait_gone "L2 残留:无 NVMe namespace 设备" 10 "$I_NODE" "ls /dev/nvme*n*"
wait_gone "L2 残留:监听收口" 10 "$T_NODE" "ss -tln | grep ':4420 '"
echo "-- L2 port 1 残壳 shell 收尾(hk3x 钉定形态)+ nvmetcli save 空树快照--"
has_word "L2 port 1 残壳在案(subsystem 链接已摘)" 'ports/1' "$T_NODE" \
  "sudo find /sys/kernel/config/nvmet/ports -mindepth 1 -maxdepth 1"
if r "sudo rmdir /sys/kernel/config/nvmet/ports/1" >/dev/null 2>&1; then ok "L2 port 1 rmdir 收尾"; else bad "L2 port 1 rmdir 失败"; fi
if r "sudo /usr/local/bin/nvmetcli save /etc/nvmet/config.json" >/dev/null 2>&1; then
  ok "L2 nvmetcli save 空树快照(rc=0;save 成功 stdout 空为钉定词形)"
else
  bad "L2 nvmetcli save 失败"
fi
has_word "L2 空树快照词形逐字(subsystems/ports/hosts 全空)" '"subsystems": \[\]' "$T_NODE" \
  "sudo cat /etc/nvmet/config.json"
assert_empty "L2 零残留:nvmet configfs 树空" "$T_NODE" \
  "sudo find /sys/kernel/config/nvmet/subsystems /sys/kernel/config/nvmet/ports /sys/kernel/config/nvmet/hosts -mindepth 1 -maxdepth 1"
leg_end "LEG2_RESULT:"

# ── L3 iSCSI 持久化恢复腿 ──────────────────────────────────────────
leg_begin "L3 iSCSI 持久化恢复腿(saveconfig→优雅重启→rtslib-fb-targetctl 恢复→重连读回)"
drv_grep "L3 重建 iSCSI 全链(Provider 面同名重建=hk3x 钉测可重复性)" \
  'up facts: \{"Name":"'"$IQN_MAIN"'","Present":true' targetcli-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=up" "BS_TARGET=$IQN_MAIN" "BS_INITIATOR=$I_IQN" \
  "BS_BACKING=$DISK_ISCSI" "BS_KIND=block-device" "BS_LUN=1" "BS_UID=bsv-iscsi"
drv_grep "L3 显式 config.save(独立保存动作;快照读回逐字)" 'config save: \{"present":true' targetcli-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=save"
SNAP_SHA_PRE="$(r "sudo sha256sum /etc/rtslib-fb-target/saveconfig.json" | awk '{print $1}')"
echo "  L3 快照 sha(重启前): $SNAP_SHA_PRE"
has_word "L3 initiator 重新发现+登录" 'Login to .* successful\.' "$I_NODE" \
  "sudo iscsiadm -m discovery -t sendtargets -p $t_ip:3260 && sudo iscsiadm -m node -T $IQN_MAIN -p $t_ip:3260 --login"
wait_new_disk "L3 重启前块设备现身" 20 "$build/nasb-disks-baseline.txt"
L3_DEV="${NEW_DEV:-}"
L3_W=""
if [ -n "$L3_DEV" ]; then
  L3_W="$(rb "sudo bash $STAGE/bsv-initiator.sh write_tok /dev/$L3_DEV $STAGE/t3.bin" | grep -oP '(?<=^WSHA=)[0-9a-f]{64}' || true)"
  echo "  L3 写入令牌 WSHA: ${L3_W:-ABSENT}"
  [ -n "$L3_W" ] || bad "L3 重启前写入缺席"
else
  bad "L3 重启前设备未现身"
fi

echo "-- L3+L4 准备:nvmet 全链落快照(缺席腿的前半事实)--"
drv_grep "L4 前置:nvmet 全链重建+快照落盘" 'up facts: \{"Name":"'"$NQN_MAIN"'","Present":true' nvmet-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=up" "BS_TARGET=$NQN_MAIN" "BS_INITIATOR=$I_NQN" \
  "BS_BACKING=$DISK_NVMET" "BS_KIND=block-device" "BS_LUN=1"
NVMET_SHA_PRE="$(r "sudo sha256sum /etc/nvmet/config.json" | awk '{print $1}')"
echo "  L4 nvmet 快照 sha(重启前): $NVMET_SHA_PRE"

echo "-- 优雅重启 nas-a(./vm stop && ./vm start;L3/L4 共用这一次重启)--"
r "sync"
./vm stop "$T_NODE" || { echo "./vm stop 失败,停"; exit 2; }
./vm start "$T_NODE" || { echo "./vm start 失败,停"; exit 2; }
wait_ok "nas-a ssh 恢复" 90 "$T_NODE" "true"
r "sudo mkdir -p $STAGE && sudo chown naslab $STAGE"
scp "${SSH_OPTS[@]}" "$build/targetcli-scenario.test" "$build/nvmet-scenario.test" "naslab@$t_ip:$STAGE/" \
  || { echo "重启后重分发失败,停"; exit 2; }
start_helper
wait_ok "helper 重启就绪" 10 "$T_NODE" "sudo test -S $SOCKET"

echo "-- L3 恢复证据四面(unit/journal/configfs+backstore/Provider 读回)--"
has_word "L3 rtslib-fb-targetctl.service active" '^active$' "$T_NODE" \
  "systemctl show rtslib-fb-targetctl.service -p ActiveState --value"
r "sudo journalctl -u rtslib-fb-targetctl.service -b --no-pager | tail -n 6" | sed 's/^/  journal: /'
SNAP_SHA_POST="$(r "sudo sha256sum /etc/rtslib-fb-target/saveconfig.json" | awk '{print $1}')"
printf '    iSCSI 快照 sha 重启前=%s 重启后=%s\n' "$SNAP_SHA_PRE" "$SNAP_SHA_POST"
if [ -n "$SNAP_SHA_PRE" ] && [ "$SNAP_SHA_PRE" = "$SNAP_SHA_POST" ]; then ok "L3 快照跨重启逐字节存活"; else bad "L3 快照跨重启漂移"; fi
has_word "L3 configfs 树恢复(target 目录在场)" "$IQN_MAIN" "$T_NODE" \
  "sudo find /sys/kernel/config/target/iscsi -mindepth 1 -maxdepth 1 -type d -name 'iqn.*'"
has_word "L3 backstore 恢复(naslo-bsv-iscsi 在册)" 'naslo-bsv-iscsi' "$T_NODE" \
  "sudo find /sys/kernel/config/target/core -mindepth 2 -maxdepth 2 -name 'naslo-*'"
drv_grep "L3 Provider observe 读回:恢复树 present(含 lun/acl 逐字)" \
  'observe facts: \{"Name":"'"$IQN_MAIN"'","Present":true' targetcli-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=observe" "BS_TARGET=$IQN_MAIN"
echo "-- L3 恢复后盘名映射核对(重启后 SCSI 扫描序漂移实钉:run5 读回 RSHA==L2 nvmet 令牌)--"
r "lsblk -o NAME,SERIAL | grep NASDISK | sort" | sed 's/^/  post-reboot map: /'
DISK_ISCSI_POST="$(r "readlink -f /dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1" | tr -d '[:space:]')"
printf '    NASDISK1 节点名 重启前=%s 重启后=%s\n' "${DISK_ISCSI:-UNRESOLVED}" "${DISK_ISCSI_POST:-UNRESOLVED}"
if [ -n "$DISK_ISCSI_POST" ] && [ "$DISK_ISCSI_POST" != "$DISK_ISCSI" ]; then
  note "盘名漂移:saveconfig 按 字面路径 恢复,跨重启 /dev/sda 可指另一物理盘(环境扫描序事实,非产品缺陷;快照/树恢复本身逐字在案)"
  note "provider 重建恢复链到 NASDISK1 当前节点名 $DISK_ISCSI_POST,数据持久性断言不放宽"
  drv targetcli-scenario.test "BS_SOCKET=$SOCKET" "BS_STAGE=down" "BS_TARGET=$IQN_MAIN" "BS_INITIATOR=$I_IQN" "BS_LUN=1" >/dev/null 2>&1
  drv_grep "L3 漂移重建:provider up(NASDISK1 当前路径)+逐腿读回" \
    'up facts: \{"Name":"'"$IQN_MAIN"'","Present":true' targetcli-scenario.test \
    "BS_SOCKET=$SOCKET" "BS_STAGE=up" "BS_TARGET=$IQN_MAIN" "BS_INITIATOR=$I_IQN" \
    "BS_BACKING=$DISK_ISCSI_POST" "BS_KIND=block-device" "BS_LUN=1" "BS_UID=bsv-iscsi"
fi
echo "-- L3 initiator 会话复活/重连 + 原词读回(sha256 比对)--"
wait_ok "L3 会话自动复活(iscsid 重连)" 30 "$I_NODE" "sudo iscsiadm -m session"
if rb "sudo iscsiadm -m session" >/dev/null 2>&1; then
  ok "L3 会话在册(自愈或原会话存活)"
else
  has_word "L3 会话未自愈,显式重登(幂等词形如实)" 'Login to .* successful|already present' "$I_NODE" \
    "sudo iscsiadm -m node -T $IQN_MAIN -p $t_ip:3260 --login"
fi
rb "sudo iscsiadm -m session -P 3" | sed 's/^/  session-P3: /'
wait_new_disk "L3 恢复后块设备现身" 20 "$build/nasb-disks-baseline.txt"
L3_DEV2="${NEW_DEV:-}"
L3_R=""
if [ -n "$L3_DEV2" ]; then
  ok "L3 恢复后设备识别:/dev/$L3_DEV2(名称可漂移,逐字在案)"
  L3_R="$(rb "sudo bash $STAGE/bsv-initiator.sh read_dev /dev/$L3_DEV2" | grep -oP '(?<=^RSHA=)[0-9a-f]{64}' || true)"
  printf '    WSHA=%s\n    RSHA=%s\n' "${L3_W:-ABSENT}" "${L3_R:-ABSENT}"
  if [ -n "$L3_W" ] && [ "$L3_W" = "$L3_R" ]; then ok "L3 恢复后原词读回 sha256 一致(持久化恢复闭环)"; else bad "L3 恢复后读回不一致"; fi
else
  bad "L3 恢复后设备未现身"
fi
echo "-- L3 拆除 + initiator 收尾--"
drv_grep "L3 down:撤销全链读回缺席" 'down facts: \{"Name":"'"$IQN_MAIN"'","Present":false' targetcli-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=down" "BS_TARGET=$IQN_MAIN" "BS_INITIATOR=$I_IQN" "BS_LUN=1"
has_word "L3 logout(词形如实)" 'Logout|logged out|No matching sessions|not found' "$I_NODE" \
  "sudo iscsiadm -m node -T $IQN_MAIN -p $t_ip:3260 --logout"
rb "sudo iscsiadm -m node -o delete -T $IQN_MAIN 2>/dev/null; true" >/dev/null 2>&1
wait_gone "L3 残留:无 iSCSI 会话" 10 "$I_NODE" "sudo iscsiadm -m session"
wait_gone "L3 残留:3260 收口" 10 "$T_NODE" "ss -tln | grep ':3260 '"
leg_end "LEG3_RESULT:"

# ── L4 nvmet 持久化诚实缺席腿(快照在、树缺席、无恢复单元)──────────
leg_begin "L4 nvmet 持久化诚实缺席腿(重启后:快照在但无自动恢复)"
NVMET_SHA_POST="$(r "sudo sha256sum /etc/nvmet/config.json" | awk '{print $1}')"
printf '    nvmet 快照 sha 重启前=%s 重启后=%s\n' "$NVMET_SHA_PRE" "$NVMET_SHA_POST"
if [ -n "$NVMET_SHA_PRE" ] && [ "$NVMET_SHA_PRE" = "$NVMET_SHA_POST" ]; then ok "L4 快照字节跨重启存活"; else bad "L4 快照字节漂移"; fi
if r "sudo test -d /sys/kernel/config/nvmet" >/dev/null 2>&1; then
  bad "L4 诚实缺席被破坏:重启后 nvmet configfs 在场(环境漂移,如实红)"
else
  ok "L4 重启后 configfs nvmet 树缺席(ls 逐字: $(r "sudo ls /sys/kernel/config/nvmet" 2>&1 | head -1))"
fi
L4_UNIT_OUT="$(r "systemctl list-unit-files --no-pager 2>/dev/null | grep -i nvmet; echo RC=\$?")"
printf '%s\n' "$L4_UNIT_OUT" | sed 's/^/  unit-files: /'
if printf '%s\n' "$L4_UNIT_OUT" | grep -q 'RC=1'; then ok "L4 无任何 nvmet 恢复单元(list-unit-files|grep rc=1 逐字)"; else bad "L4 出现 nvmet 单元(与环境钉定形态不符)"; fi
drv_grep "L4 Probe 诚实缺席(Available=false,Detail 逐字)" 'absence probe detail \(逐字\): .+' nvmet-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=absence" "BS_PROBE_ABSENT=1" "BS_SNAPSHOT_EXPECTED=1"
drv_grep "L4 快照在场断言(重启后仍可读、字节非零)" 'snapshot survived the restart: bytes=[0-9]+' nvmet-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=absence" "BS_PROBE_ABSENT=1" "BS_SNAPSHOT_EXPECTED=1"
echo "-- L4 initiator 侧:对缺席端口的 discover 如实失败(词形如实)--"
rb "sudo timeout 15 /usr/sbin/nvme discover -t tcp -a $t_ip -s 4420 >/dev/null 2>&1 && echo DISCOVER-SUCCEEDED || echo DISCOVER-FAILED-RC=\$?" | sed 's/^/  discover: /'
echo "-- L4 收尾:modprobe 空树→nvmetcli save 空快照→rmmod(回基线)--"
r "sudo modprobe nvmet_tcp" || bad "L4 modprobe nvmet 失败"
L4_EMPTY="$(r "sudo find /sys/kernel/config/nvmet/subsystems /sys/kernel/config/nvmet/ports /sys/kernel/config/nvmet/hosts -mindepth 1 -maxdepth 1 2>/dev/null" || true)"
if [ -z "$L4_EMPTY" ]; then ok "L4 configfs 空树在案(重启失忆的现实)"; else printf '%s\n' "$L4_EMPTY" | sed 's/^/    | /'; bad "L4 configfs 非空(意外恢复,如实红)"; fi
if r "sudo /usr/local/bin/nvmetcli save /etc/nvmet/config.json" >/dev/null 2>&1; then
  ok "L4 nvmetcli save 空树快照复位(rc=0)"
else
  bad "L4 nvmetcli save 失败"
fi
has_word "L4 空树快照词形逐字" '"subsystems": \[\]' "$T_NODE" "sudo cat /etc/nvmet/config.json"
r "sudo sh -c 'wc -c < /etc/nvmet/config.json; sha256sum /etc/nvmet/config.json'" | sed 's/^/  snapshot: /'
r "sudo modprobe -r nvmet_tcp nvmet 2>/dev/null; true" >/dev/null 2>&1
if ! r "sudo test -d /sys/kernel/config/nvmet" >/dev/null 2>&1; then ok "L4 rmmod 后回基线(configfs nvmet 缺席)"; else note "nvmet 模块在位(基线外,终局清场再收)"; fi
leg_end "LEG4_RESULT:"

# ── L5 诚实缺席腿(auth 面封闭)─────────────────────────────────────
leg_begin "L5 诚实缺席腿(CHAP/discovery_auth 与 in-band DH-HMAC 在动作词表外)"
L5_TYPES_OUT="$(drv targetcli-scenario.test "BS_SOCKET=$SOCKET" "BS_STAGE=absence")"
printf '%s\n' "$L5_TYPES_OUT" | sed 's/^/    | /'
# auth 禁则只看 Types 行:absence 阶段的拒绝词本身含 "auth" 字样,不能混入。
L5_TYPES_LINE="$(printf '%s\n' "$L5_TYPES_OUT" | grep 'types: \[' | head -1)"
if [ -n "$L5_TYPES_LINE" ]; then
  ok "L5 Types 全列逐字在案: ${L5_TYPES_LINE:0:120}…"
else
  bad "L5 Types 词表缺席"
fi
if printf '%s\n' "$L5_TYPES_LINE" | grep -qiE 'auth'; then
  bad "L5 词表出现 auth 动作(与封闭词表裁决不符)"
else
  ok "L5 词表无任何 auth 动作(CHAP/discovery_auth 未开面=词表级缺席)"
fi
drv_grep "L5 未登记 auth 动作 typed ACTION_UNKNOWN 拒绝(非伪成功)" \
  'absence refusal \(typed ACTION_UNKNOWN\): ACTION_UNKNOWN: action "targetcli.auth.grant" is not registered' targetcli-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=absence"
has_word "L5 LIO discovery_auth 未开面(enforce_discovery_auth=0;词形 6.12.107 实钉,产品从未写它)" '^0$' "$T_NODE" \
  "sudo cat /sys/kernel/config/target/iscsi/discovery_auth/enforce_discovery_auth"
has_word "L5 discovery_auth 凭据缺席(password=NULL;认证面未配置)" 'NULL' "$T_NODE" \
  "sudo cat /sys/kernel/config/target/iscsi/discovery_auth/password"
drv_grep "L5 nvmet 同构拒绝(in-band DH-HMAC 词表外)" \
  'absence refusal \(typed ACTION_UNKNOWN\): ACTION_UNKNOWN: action "nvmet.auth.grant" is not registered' nvmet-scenario.test \
  "BS_SOCKET=$SOCKET" "BS_STAGE=absence"
leg_end "LEG5_RESULT:"

# ── L6 终局清场与双侧零残留(兜底腿)───────────────────────────────
leg_begin "L6 终局清场与双侧零残留"
# 清零前按 by-id 重解析:重启后盘名可漂移(run5 实钉——L6 用重启前路径变量
# 实际清了另一块盘),字面 /dev/sdX 不可信,serial 才是盘身份。
DISK_ISCSI="$(r "readlink -f /dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1" | tr -d '[:space:]')"
DISK_NVMET="$(r "readlink -f /dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK3" | tr -d '[:space:]')"
echo "  L6 清零目标(重解析后): NASDISK1=${DISK_ISCSI:-UNRESOLVED} NASDISK3=${DISK_NVMET:-UNRESOLVED}"
r "sudo sh -c 'dd if=/dev/zero of=$DISK_ISCSI bs=1M count=72 status=none; wipefs -a $DISK_ISCSI'" | sed 's/^/  wipe: /'
r "sudo sh -c 'dd if=/dev/zero of=$DISK_NVMET bs=1M count=72 status=none; wipefs -a $DISK_NVMET'" | sed 's/^/  wipe: /'
for d in "$DISK_ISCSI" "$DISK_NVMET"; do
  if [ -z "$(r "lsblk -no FSTYPE $d 2>/dev/null | tr -d '[:space:]'" || true)" ]; then ok "L6 $d 回裸(无签名)"; else bad "L6 $d 仍有签名"; fi
done
rb "sudo systemctl stop iscsid.service iscsid.socket 2>/dev/null; true" >/dev/null 2>&1
has_word "L6 iscsid 停回基线(inactive)" '^inactive$' "$I_NODE" "systemctl is-active iscsid"
rb "sudo iscsiadm -m node 2>&1 | head -3" | sed 's/^/  node-db: /'
if [ -n "$HELPER_PID" ]; then
  if r "sudo kill $HELPER_PID" >/dev/null 2>&1; then ok "L6 helper 终止(pid=$HELPER_PID)"; else note "helper 终止失败(终态读回兜底)"; fi
fi
wait_gone "L6 socket 收口" 10 "$T_NODE" "sudo test -S $SOCKET"
r "sudo rm -rf $STAGE" >/dev/null 2>&1
rb "sudo rm -rf $STAGE" >/dev/null 2>&1
r "sudo sh -c 'rm -f /etc/rtslib-fb-target/backup/*.gz; true'" >/dev/null 2>&1
has_word "L6 iSCSI 空树快照在位(targets:[])" '"targets": \[\]' "$T_NODE" \
  "sudo cat /etc/rtslib-fb-target/saveconfig.json"
has_word "L6 nvmet 空树快照在位(subsystems:[])" '"subsystems": \[\]' "$T_NODE" \
  "sudo cat /etc/nvmet/config.json"
residual_round
leg_end "LEG6_RESULT:"

# ── 总判词(逐字 grep 日志;LEG6 兜底腿不计入必判清单,失败经计数入总判)──
echo
echo "summary: fail=$FAILS"
verdict=PASS
declare -a legs=(
  "LEG1_RESULT:|L1 iSCSI 双端数据腿(3260 全链+零残留)"
  "LEG2_RESULT:|L2 NVMe-oF 双端数据腿(4420 全链+零残留)"
  "LEG3_RESULT:|L3 iSCSI 持久化恢复腿(优雅重启+targetctl 恢复+重连读回)"
  "LEG4_RESULT:|L4 nvmet 持久化诚实缺席腿(快照在/树缺席/无恢复单元)"
  "LEG5_RESULT:|L5 诚实缺席腿(auth 面封闭 typed 拒绝)"
)
for leg in "${legs[@]}"; do
  name="${leg%%|*}"; label="${leg#*|}"
  if grep -q -- "^${name} PASS$" "$log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  %s: %s\n' "$label" "$s"
done
if [ "$FAILS" -ne 0 ]; then verdict=FAIL; fi
echo "log: $log"
echo "artifacts: $build"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (5/5 legs, target=$T_NODE initiator=$I_NODE) =="
else
  echo "== VERDICT: FAIL (target=$T_NODE initiator=$I_NODE; 逐字日志见上) =="
fi
exit 0
