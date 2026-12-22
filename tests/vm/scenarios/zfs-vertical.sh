#!/usr/bin/env bash
# zfs-vertical.sh — naslo-0t4.3 ZFS Provider 真机全链 VM 场景
# (可执行验收合同;编写轮不执行,执行轮逐字核对并登一腿)。
#
# ⚠ 执行需用户指令 + 破坏性门:本场景对节点数据盘(NASDISK1/2)执行
#   zpool create/destroy、zfs 破坏性动词与 wipefs。按 tests/vm/AGENTS.md
#   红线,仅在本轮任务确有需要、且用户明确指示时执行;脚本内显式门:
#   NASLO_STORAGE_ACK=1 放行(缺省 exit 2,不触任何节点)。lab 归属:
#   单 lab,profile=zfs(golden nas-zfs,5 数据盘);执行前由主会话确认
#   节点槽位空闲(./vm up --profile zfs 由执行轮决定,本脚本不代跑 up)。
#
# 票面验收(naslo-0t4.3 逐字):「VM 实机:建池→共享→快照→scrub→销毁
# (显式确认)全链;zpool 真实键名/quirk 钉测」。
#
# 实现一腿登一腿:每条腿的判词与命令形状是「实现时逐字能跑」的形状;
# Provider 面已落地(internal/providers/zfs:命令类 argv 白名单、解析面、
# 动词编排),本场景在真实 OpenZFS 上逐字复核其 argv/线格式契约。
#
# 钉测捕获(腿2/3/8/9 的 CAPTURE 段):真实键名/quirk 逐字进日志,执行轮
# 回填 internal/providers/zfs/testdata/ 并与本包解析钉测对照——键名漂移
# 以本机捕获为准红测先行(纪律 9)。重点捕获:
#   - zfs version(构建/内核版本逐字);
#   - zpool status -j --json-int(state/scan_stats/trim_stats 真实键名);
#   - zpool/zfs get -H -p -o value(guid 十进制、quota 未设 "-"、
#     mounted yes/no、canmount noauto);
#   - zfs list -H -p 行形态(TAB 分列);
#   - 受控 cachefile 双侧:/etc/zfs/zpool.cache 零受管池条目(quirk:
#     文件可能整个不存在)、产品 cachefile 有条目(NX0190R2-8 教训:进
#     默认缓存的池会被 zfs-import-cache preset 开机自动导回);
#   - zpool import -d 的 -part1 标签节点形态与重复导入错误形态;
#   - 销毁 gone 读失败 stderr 形态;销毁后成员残留 zfs 标签
#     (销毁不承诺擦除——成员再利用前必须重观察);
#   - 拓扑白名单外的 -n 干跑形态(raidz1/裸双盘条带在 CLI 层合法——
#     白名单是产品层 argv 闸,单元钉测在 Go 侧,本场景只留 CLI 证据)。
#
# 前置:
#   - golden nas-zfs(zfs/zpool/ZED 就绪,无池;缺 golden 由执行轮
#     按 tests/vm/README.md 决定构建,本脚本不代跑 image-build)。
#   - 节点数据盘 NASDISK1/2 为裸盘(范围闸拒绝时是否 ./vm reset storage
#     由用户指令决定,本脚本不代跑)。
#   - 串号动态映射(NX-0190 v1 教训:NASDISKn→sdX 跨启动漂移,按 serial
#     现场解析 by-id,不硬编码)。
#
# 腿清单(8 腿,逐腿 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与诚实空集:zfs version 逐字;五盘 by-id 发现;范围闸(裸盘);
#       zpool list/zpool status 诚实空集;导入面诚实空(import -d 空扫描)。
#   腿2 建池(受控 cachefile+拓扑):mirror(NASDISK1+2)按产品 argv 逐字
#       (automation 旋钮钉死+受控 cachefile+池根 fence);GUID 读回;
#       cachefile 双侧;status -j --json-int 捕获;池根 canmount=off/
#       mountpoint=none 读回;白名单外 -n 干跑证据(raidz1/裸条带)。
#   腿3 数据集+挂载+读写:noauto 数据集模板;S8 quirk 反证(占位内容上
#       原生 zfs mount 盲成功,逐字留档——产品侧探针拒绝对应此事实);
#       显式挂载;文件写读逐字;canmount/mountpoint 读回。
#   腿4 SMB 共享:smbd 上临时 guest share(限节点内 445 回环);smbclient
#       写读逐字;收尾恢复 golden 初始态(smbd stopped/disabled)。
#   腿5 快照:zfs snapshot;快照 GUID/creation 读回;时点差异(.zfs 视图
#       读旧值);视图写拒绝(EROFS 逐字)。
#   腿6 scrub 三态:预写数据;scrub 启动即采(status -j:SCANNING 或已在
#       小池上完成的 FINISHED,两形态都留档);轮询至 FINISHED 确认轴;
#       errors=0。
#   腿7 配额:zfs set quota 读回逐字;EDQUOT 负向(超限写失败逐字);
#       quota=none 移除读回 "-"。
#   腿8 导出+导入 fence:export → 诚实空;import -N -o cachefile -d
#       part1 白名单;GUID 认账(与导出前同值);fence 复核(zfs list -r
#       mounted 全 no);重复导入错误形态捕获。
#   腿9 销毁(显式确认):确认 GUID 逐字回带;destroy;gone 读失败捕获;
#       成员 zfs 标签残留捕获(wipefs -n);wipefs 复原裸盘;诚实终态。
#
# 判词:宿主侧仅按日志逐字 grep LEGn_RESULT(不转述),总判词
# VERDICT: PASS/FAIL;载荷与日志逐字存档 tests/vm/build/。
#
# 预计时长:lab 已运行约 4~7 分钟。
#
# 用法:NASLO_STORAGE_ACK=1 tests/vm/scenarios/zfs-vertical.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/zfs-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

# 破坏性门(红线;见文件头注):执行需用户指令显式放行。
if [ "${NASLO_STORAGE_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含数据盘破坏性腿(zpool create/destroy、wipefs)。"
  echo "        覆盖面: 节点 ${node} 数据盘 NASDISK1/2(8G 裸盘;zfs profile 另有 3 盘不触碰)。"
  echo "        按 tests/vm/AGENTS.md 红线,执行需用户指令:NASLO_STORAGE_ACK=1 重新运行。"
  echo "        放行也不改变载荷范围闸:仅 serial=NASDISK1/2 且当前裸盘可触,不符即拒绝。"
  exit 2
fi

cd "$vm_dir"

echo "== scenario zfs-vertical (naslo-0t4.3), node: $node =="
echo "lab state check: profile 应已为 zfs(golden nas-zfs);本脚本不代跑 up/reset"
./vm status 2>&1 | sed -n '1,12p'

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

# 载荷生成:宿主只注入节点名一行,其余逐字为载荷本体。
remote_script="$vm_dir/build/zfs-remote-$(date +%Y%m%d-%H%M%S).sh"
{
  echo "NASLO_NODE='${node}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-0t4.3 ZFS 全链 — 节点内载荷(由 zfs-vertical.sh 生成,root 执行)----
# shellcheck shell=bash
# 判词逐字:LEGn_RESULT: PASS/FAIL;每条断言 [ok]/[FAIL] + 逐字证据。
set -u

PASS=0; FAIL=0; LEG_BASE=0
ok(){ PASS=$((PASS+1)); printf '  [ok] %s\n' "$*"; }
no(){ FAIL=$((FAIL+1)); printf '  [FAIL] %s\n' "$*"; }
note(){ printf '  [note] %s\n' "$*"; }
cap(){ printf '  [capture] %s\n' "$*"; }

run(){ local d="$1" w="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  [ -n "$out" ] && printf '%s\n' "$out"
  if [ "$rc" -eq "$w" ]; then ok "$d (rc=$rc)"; else no "$d (rc=$rc != want=$w)"; fi
  return 0; }

has(){ printf '%s\n' "$2" | grep -qE -- "$1"; }

leg_begin(){ LEG_BASE=$FAIL; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }

# 产品命令面(与 internal/providers/zfs 命令类 argv 逐字一致)。
POOL=tank
CF=/var/lib/nasd/zfs/cachefile
pstatus(){ zpool status -j --json-int "$1"; }
pguid(){ zpool get -H -p -o value guid "$1"; }
dget(){ zfs get -H -p -o value "$1" "$2"; }

disk_by_id(){ local n="$1" p
  p="/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK$n"
  if [ -e "$p" ]; then printf '%s\n' "$p"; return 0; fi
  for p in /dev/disk/by-id/scsi-*NASDISK"$n"; do
    if [ -e "$p" ]; then note "by-id 形态与预期不同: $p(逐字在案,按实际引用继续)"; printf '%s\n' "$p"; return 0; fi
  done
  return 1; }

SCOPE_OK=1
scope_gate(){ local d="$1" sig
  case "$d" in
    /dev/disk/by-id/scsi-*NASDISK*) ;;
    *) no "范围闸拒绝: '$d' 非 serial=NASDISK* 数据盘"; SCOPE_OK=0; return 0 ;;
  esac
  sig="$(lsblk -no FSTYPE,MOUNTPOINT "$d" 2>/dev/null | tr -d '[:space:]')"
  if [ -n "$sig" ]; then
    no "范围闸拒绝: $d 已有签名/挂载(是否 ./vm reset storage 由用户指令决定,本脚本不代跑)"; SCOPE_OK=0
  else
    ok "范围闸: $d 裸盘(无签名/未挂载)"
  fi
  return 0; }

D1=""; D2=""
MP=/srv/nas/leaf0
DS=$POOL/leaf0

# shellcheck disable=SC2329  # trap cleanup EXIT 回调,shellcheck 看不见间接调用
cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  systemctl stop smbd 2>/dev/null || true
  sed -i '/smb.conf.naslo-zfs-vertical/d' /etc/samba/smb.conf 2>/dev/null || true
  rm -f /etc/samba/smb.conf.naslo-zfs-vertical
  zfs unmount "$DS" 2>/dev/null || true
  zfs destroy "$DS@bak1" 2>/dev/null || true
  zfs destroy "$DS" 2>/dev/null || true
  zpool export "$POOL" 2>/dev/null || true
  zpool destroy "$POOL" 2>/dev/null || true
  # 挂载点收尾(nfsv4 同构:守卫卸载 + 删自有路径):卸载后 $MP 是普通目录,
  # 可能还遮着既往中断轮留下的明文残留(实测 S8 盲挂会遮蔽旧文件),rm -rf 才闭环。
  if mountpoint -q "$MP" 2>/dev/null; then
    umount "$MP" 2>/dev/null || umount -l "$MP" 2>/dev/null || true
  fi
  rm -rf "$MP" /srv/nas 2>/dev/null || true
  for d in "$D1" "$D2"; do
    [ -n "$d" ] || continue
    wipefs -a "$d" >/dev/null 2>&1 || true
  done
  rm -rf /var/lib/nasd/zfs 2>/dev/null || true
  rmdir /var/lib/nasd 2>/dev/null || true
  echo "-- teardown 后写后观察 --"
  zpool list 2>&1 || true
  echo "TEARDOWN_DONE"
}
trap cleanup EXIT

echo "== 节点环境(逐字) =="
echo "kernel: $(uname -r)"
echo "node: ${NASLO_NODE}"

# ---------------- 腿1:前置与诚实空集 ----------------
leg_begin "腿1 前置与诚实空集(zfs 在册/范围闸/无池初始态)"
cap "zfs version: $(zfs version 2>&1 | tr '\n' ' ')"
zfs version >/dev/null 2>&1 && ok "zfs 在册(zfs version 逐字已捕获)" || no "zfs version 失败"
ZPOOL_V="$(zpool version 2>&1 | head -1)"
cap "zpool version: $ZPOOL_V"
D1="$(disk_by_id 1 || true)"
D2="$(disk_by_id 2 || true)"
printf '    D1=%s\n    D2=%s\n' "$D1" "$D2"
if [ -n "$D1" ] && [ -n "$D2" ]; then
  ok "两块数据盘 by-id 发现(串号动态映射)"
else
  no "数据盘 by-id 发现不全"
  SCOPE_OK=0
fi
[ -n "$D1" ] && scope_gate "$D1"
[ -n "$D2" ] && scope_gate "$D2"
echo "-- zpool list(初始,逐字) --"
zpool list 2>&1
rc=$?
if [ $rc -eq 0 ]; then
  L="$(zpool list -H -p -o name,guid,size,free 2>&1)"
  if [ -z "$(printf '%s' "$L" | tr -d '[:space:]')" ]; then
    ok "zpool list -H 诚实空集"
  else
    no "zpool list -H 非空(golden 初始态应为无池): $L"
  fi
else
  note "zpool list rc=$rc(无池时各版本行为不同,逐字在案)"
  ok "zpool list 无池形态逐字在案(rc=$rc)"
fi
echo "-- zpool import(导入面诚实空,逐字) --"
IMP="$(zpool import 2>&1)"; rc=$?
printf '%s\n' "$IMP"
if printf '%s' "$IMP" | grep -qi "no pools"; then
  ok "导入面诚实空(no pools 逐字在案)"
else
  note "zpool import 形态与预期不同(rc=$rc)"
fi
leg_end "LEG1_RESULT:"

if [ "$SCOPE_OK" != "1" ]; then
  echo
  echo "范围闸未通过 — 破坏性腿(2~9)全部不执行(fail closed)"
  for n in 2 3 4 5 6 7 8 9; do echo "LEG${n}_RESULT: FAIL(范围闸未通过)"; done
  exit 0
fi

# ---------------- 腿2:建池(受控 cachefile + 拓扑) ----------------
leg_begin "腿2 建池(产品 argv 逐字:旋钮+受控 cachefile+池根 fence;mirror NASDISK1+2)"
# 产品状态目录(受控 cachefile 的装配常量)。语义注记(naslo-mht4 阶段 2):
# /var/lib/nasd/zfs 是退役合一装配(cmd/nasd,c42332e)的捕获常量;zfs 族
# (导出/导入/盘台账)在两进程形态归 nas-manager 第二批链动词(诚实缺席,
# managercore face_storage.go 文件头),届时装配常量随链动词裁决落位。本
# 场景的受控 cachefile 腿保留该字面量作为「产品 argv 契约捕获」(zpool
# -o cachefile= 词形与双侧 quirk 行为不随装配宿主变化);teardown 段已有
# rm -rf /var/lib/nasd/zfs 复原,零残留闭环。场景按 nfsv4 先例
# (nfsv4-vertical.sh 代建 /etc/exports.d)代建该路径,写后必观察。
mkdir -p /var/lib/nasd/zfs
if [ -d /var/lib/nasd/zfs ]; then
  ok "产品状态目录 /var/lib/nasd/zfs 就绪(nasd 时代捕获常量;两进程归属随第二批链动词裁决,写后必观察)"
else
  no "产品状态目录创建失败"
fi
# 拓扑白名单外形态(CLI 层合法 = 产品层 argv 闸的对照证据;-n 干跑零效应)。
# 必须先于真建池采集:建池后 D1/D2 即池成员,干跑被 "in use" 诚实拒绝,
# 采不到 "CLI 接受 raidz1/裸条带" 的证据。
run "zpool create -n raidz1(干跑)" 0 zpool create -n x1 raidz1 "$D1" "$D2" || true
run "zpool create -n 裸双盘条带(干跑)" 0 zpool create -n x2 "$D1" "$D2" || true
note "干跑成功 = CLI 接受 raidz1/裸条带;白名单拒绝在产品 argv 策略层(单元钉测),不出效应"
run "zpool create(产品模板逐字)" 0 zpool create \
  -o autoexpand=off -o autoreplace=off -o autotrim=off \
  -o cachefile=$CF \
  -O canmount=off -O mountpoint=none \
  "$POOL" mirror "$D1" "$D2"
echo "-- 池 GUID 读回(逐字) --"
G="$(pguid "$POOL" 2>&1)"; rc=$?
printf '    guid=%s (rc=%d)\n' "$G" "$rc"
if [ $rc -eq 0 ] && printf '%s' "$G" | grep -qE '^[0-9]{1,20}$'; then
  ok "池 GUID 读回(十进制串,身份事实)"
else
  no "池 GUID 读回失败"
fi
echo "-- cachefile 双侧(NX0190R2-8 教验) --"
if [ -e /etc/zfs/zpool.cache ]; then
  if grep -q "$POOL" /etc/zfs/zpool.cache 2>/dev/null; then
    no "受管池泄漏进系统全局 zpool.cache(preset 开机自动导回风险)"
  else
    ok "系统全局缓存零受管池条目"
  fi
else
  ok "系统全局 zpool.cache 不存在(quirk 逐字在案:文件可缺席)"
fi
if [ -e "$CF" ] && grep -q "$POOL" "$CF"; then
  ok "产品受控 cachefile 在册且含池条目"
else
  no "产品受控 cachefile 缺池条目"
fi
echo "-- zpool status -j --json-int(逐字捕获;真实键名钉测原料) --"
S="$(pstatus "$POOL" 2>&1)"; printf '%s\n' "$S"
if printf '%s' "$S" | grep -q '"state"'; then
  ok "池对象携带 state 键(2.3 真实面;health 是文档词)"
else
  no "status -j 未见 state 键——键名漂移,以本机捕获为准"
fi
if printf '%s' "$S" | grep -q 'scan_stats'; then
  cap "scan_stats 键在册(逐行已捕获)"
else
  note "scan_stats 键缺席(quirk 在案:缺席≠无扫描)"
fi
echo "-- 池根 fence 读回 --"
CM="$(dget canmount "$POOL" 2>&1)"
MPV="$(dget mountpoint "$POOL" 2>&1)"
if [ "$CM" = "off" ] && [ "$MPV" = "none" ]; then
  ok "池根 canmount=off mountpoint=none(fence 落盘)"
else
  no "池根 fence 读回: canmount=$CM mountpoint=$MPV"
fi
leg_end "LEG2_RESULT:"

# ---------------- 腿3:数据集 + 挂载 + 读写 ----------------
leg_begin "腿3 noauto 数据集 + 显式挂载 + 读写(S8 quirk 反证)"
run "zfs create(noauto 模板逐字)" 0 zfs create \
  -o canmount=noauto -o mountpoint=$MP \
  -o sharenfs=off -o sharesmb=off -o devices=off \
  -o setuid=off -o acltype=posix -o xattr=sa \
  "$DS"
CM="$(dget canmount "$DS" 2>&1)"
if [ "$CM" = "noauto" ]; then ok "数据集 canmount=noauto(fence 落盘)"; else no "canmount=$CM"; fi
echo "-- S8 quirk 反证:占位内容上原生 zfs mount 盲成功(产品侧探针拒绝对应此事实) --"
mkdir -p "$MP"
echo placeholder > "$MP/placeholder.txt"
if zfs mount "$DS" >/dev/null 2>&1; then
  ok "原生 zfs mount 盲挂成功(遮蔽占位内容无回退——逐字在案的行为证据)"
  zfs unmount "$DS" >/dev/null 2>&1 || true
else
  note "本构建 zfs mount 对非空目标拒绝(形态变化,逐字在案也成立)"
fi
rm -f "$MP/placeholder.txt"
run "zfs mount(显式挂载)" 0 zfs mount "$DS"
mnt="$(findmnt -n -o TARGET "$MP" 2>/dev/null)"
if [ "$mnt" = "$MP" ]; then ok "findmnt 确认挂载在 $MP"; else no "findmnt 未确认: '$mnt'"; fi
printf '%s\n' "naslo-zfs-evidence" > "$MP/evidence.txt"
if [ "$(cat "$MP/evidence.txt")" = "naslo-zfs-evidence" ]; then
  ok "数据集写入读回逐字一致"
else
  no "写入读回不一致"
fi
leg_end "LEG3_RESULT:"

# ---------------- 腿4:SMB 共享(节点内 445 回环) ----------------
leg_begin "腿4 SMB 共享(golden smbd + 临时 guest share;收尾复原初始态)"
systemctl start smbd >/dev/null 2>&1
chmod 0777 "$MP"
cat > /etc/samba/smb.conf.naslo-zfs-vertical <<SMBCONF
[global]
   map to guest = Bad User
[naslo-zfs]
   path = $MP
   read only = no
   guest ok = yes
   force user = root
SMBCONF
printf '\ninclude = /etc/samba/smb.conf.naslo-zfs-vertical\n' >> /etc/samba/smb.conf
systemctl restart smbd >/dev/null 2>&1 || systemctl reload smbd >/dev/null 2>&1 || true
sleep 1
testparm -s >/dev/null 2>&1 && ok "testparm 配置可解析(仅解析;真证据=下面读写)" || no "testparm 失败"
printf 'smb-write\n' > /tmp/naslo-smb-payload.txt
if smbclient //127.0.0.1/naslo-zfs -N -c 'put /tmp/naslo-smb-payload.txt smb-evidence.txt' >/dev/null 2>&1 \
   && [ "$(cat "$MP/smb-evidence.txt")" = "smb-write" ]; then
  ok "SMB 写真落盘(445 → 数据集文件)"
else
  no "SMB 写失败"
fi
rm -f "$MP/smb-evidence.txt"
if smbclient //127.0.0.1/naslo-zfs -N -c 'put /tmp/naslo-smb-payload.txt ev2.txt;get ev2.txt /tmp/naslo-smb-back.txt' >/dev/null 2>&1 \
   && [ "$(cat /tmp/naslo-smb-back.txt)" = "smb-write" ]; then
  ok "SMB 写读回路逐字一致"
else
  no "SMB 读回失败"
fi
systemctl stop smbd >/dev/null 2>&1 || true
sed -i '/smb.conf.naslo-zfs-vertical/d' /etc/samba/smb.conf 2>/dev/null || true
rm -f /tmp/naslo-smb-payload.txt /tmp/naslo-smb-back.txt
note "smbd 已停;include 行已移除(golden 初始态复原)"
leg_end "LEG4_RESULT:"

# ---------------- 腿5:快照 ----------------
leg_begin "腿5 快照(创建/GUID 读回/时点差异/只读视图)"
run "zfs snapshot $DS@bak1" 0 zfs snapshot "$DS@bak1"
SG="$(dget guid "$DS@bak1" 2>&1)"
if printf '%s' "$SG" | grep -qE '^[0-9]{1,20}$'; then
  ok "快照 GUID 读回: $SG"
else
  no "快照 GUID 读回失败: $SG"
fi
cap "快照行(逐字): $(zfs list -H -p -t snapshot -o name,guid,creation "$DS" 2>&1 | head -1)"
printf 'mutated\n' > "$MP/evidence.txt"
if [ "$(cat "$MP/.zfs/snapshot/bak1/evidence.txt")" = "naslo-zfs-evidence" ]; then
  ok ".zfs 时点视图读到旧值(时点差异在案)"
else
  no "时点视图与期望不符"
fi
if printf 'x' >> "$MP/.zfs/snapshot/bak1/evidence.txt" 2>/dev/null; then
  no "快照视图意外可写"
else
  ok "快照视图写拒绝(只读,逐字在案)"
fi
printf '%s\n' "naslo-zfs-evidence" > "$MP/evidence.txt"
leg_end "LEG5_RESULT:"

# ---------------- 腿6:scrub 三态 ----------------
leg_begin "腿6 scrub 三态(受理/进行/完成可观察;开始过不冒充完成过)"
dd if=/dev/urandom of="$MP/scrub-data.bin" bs=1M count=300 status=none
sync
run "zpool scrub $POOL(启动)" 0 zpool scrub "$POOL"
S0="$(pstatus "$POOL" 2>&1)"
cap "启动即采 scan_stats: $(printf '%s' "$S0" | grep -o '"scan_stats":{[^}]*}' || echo '(缺席)')"
K0="$(printf '%s' "$S0" | grep -o '"function":"[A-Z]*"' | head -1)"
P0="$(printf '%s' "$S0" | grep -o '"state":"[A-Z]*"' | sed -n 2p)"
note "启动即采 kind=$K0 phase=$P0(SCANNING 或小池即完 FINISHED,两形态都成立)"
DONE=0
for i in $(seq 1 120); do
  SJ="$(pstatus "$POOL" 2>&1)"
  if printf '%s' "$SJ" | grep -q '"function":"SCRUB","state":"FINISHED"'; then
    DONE=1
    cap "完成读回 scan_stats: $(printf '%s' "$SJ" | grep -o '"scan_stats":{[^}]*}')"
    break
  fi
  sleep 1
done
if [ "$DONE" = "1" ]; then
  E="$(printf '%s' "$SJ" | grep -o '"errors":[0-9]*' | head -1 | grep -o '[0-9]*')"
  if [ "$E" = "0" ]; then
    ok "scrub FINISHED 确认轴读回(errors=0)"
  else
    no "scrub errors=$E(非零)"
  fi
else
  no "120s 内未见 FINISHED 确认轴"
fi
run "zpool scrub -s $POOL(无进行中 scrub 的停止=内核诚实拒绝)" 1 zpool scrub -s "$POOL" || true
note "rc=1 形态逐字在案(进行中动词拒绝面)"
leg_end "LEG6_RESULT:"

# ---------------- 腿7:配额 ----------------
leg_begin "腿7 配额(写读回逐字/EDQUOT 负向/移除)"
# 腿6 的 scrub 数据(300M)证据使命已完成,先清——否则存量顶高 quota 下界,
# zfs set 以 "size is less than current used" 拒绝(2.3.9 实机形态)。
rm -f "$MP/scrub-data.bin"
sync
Q_UNSET="$(dget quota "$POOL" 2>&1)"
cap "quota 未设值词面(实采,-p 形态以本机为准;testdata 回填基准): $Q_UNSET"
run "zfs set quota=64M $DS" 0 zfs set quota=67108864 "$DS"
Q="$(dget quota "$DS" 2>&1)"
if [ "$Q" = "67108864" ]; then
  ok "quota 写读回逐字一致(67108864)"
else
  no "quota 读回 = $Q"
fi
# EDQUOT 载荷必须不可压缩(/dev/urandom):golden 默认 compression=on,
# 全零载荷被压到近零、配额永不触及(Nexora 教训「EDQUOT 主动数据强制」)。
if dd if=/dev/urandom of="$MP/over.bin" bs=1M count=80 status=none 2>/tmp/naslo-edquot.txt; then
  no "超限写意外成功(quota 未强制?)"
else
  ok "超限写失败(EDQUOT 强制,逐字形态: $(grep -m1 -i 'quota\|exceed\|space' /tmp/naslo-edquot.txt || head -1 /tmp/naslo-edquot.txt))"
fi
rm -f "$MP/over.bin" /tmp/naslo-edquot.txt
run "zfs set quota=none $DS(移除)" 0 zfs set quota=none "$DS"
Q2="$(dget quota "$DS" 2>&1)"
if [ "$Q2" = "$Q_UNSET" ]; then
  ok "移除读回与未设词面逐字一致($Q2)"
else
  no "移除读回 = $Q2(未设词面实采 = $Q_UNSET)"
fi
leg_end "LEG7_RESULT:"

# ---------------- 腿8:导出 + 导入 fence ----------------
leg_begin "腿8 导出+导入 fence(export → import -N 零自动挂载 → GUID 认账)"
G_PRE="$(pguid "$POOL")"
run "zpool export $POOL" 0 zpool export "$POOL"
L="$(zpool list -H -p -o name,guid 2>&1)"
if [ -z "$(printf '%s' "$L" | tr -d '[:space:]')" ]; then
  ok "导出后 zpool list 诚实空"
else
  no "导出后仍有池: $L"
fi
IMP2="$(zpool import 2>&1)"; cap "导出后 zpool import 可见性(逐字): $(printf '%s' "$IMP2" | head -2 | tr '\n' ' ')"
run "zpool import -N(产品模板逐字:白名单 -d part1 节点)" 0 zpool import \
  -N -o cachefile=$CF \
  -d "$D1-part1" -d "$D2-part1" \
  "$POOL"
G_POST="$(pguid "$POOL" 2>&1)"
if [ "$G_POST" = "$G_PRE" ]; then
  ok "导入后 GUID 认账(与导出前同值:$G_PRE)"
else
  no "导入后 GUID 不符: pre=$G_PRE post=$G_POST"
fi
MOUNTED_ANY="$(zfs list -H -p -r -o name,mounted,canmount,mountpoint "$POOL" 2>&1 | awk -F'\t' '$2=="yes"' | head -1)"
if [ -z "$MOUNTED_ANY" ]; then
  ok "fence 复核:全部数据集 mounted=no(-N 导入零自动挂载)"
else
  no "fence 击破: $MOUNTED_ANY"
fi
cap "数据集行(逐字): $(zfs list -H -p -r -o name,mounted,canmount,mountpoint "$POOL" 2>&1 | tr '\n' ';')"
IMP3="$(zpool import "$POOL" 2>&1)"; rc=$?
if [ $rc -ne 0 ]; then
  ok "重复导入被拒(内核诚实回答,逐字: $(printf '%s' "$IMP3" | head -1))"
else
  no "重复导入意外成功"
fi
leg_end "LEG8_RESULT:"

# ---------------- 腿9:销毁(显式确认) ----------------
leg_begin "腿9 销毁(显式确认 GUID;gone 复核;销毁不承诺擦除)"
zfs unmount "$DS" >/dev/null 2>&1 || true
G_D="$(pguid "$POOL")"
cap "确认 GUID(预览读回): $G_D"
run "zpool destroy $POOL(无 -f)" 0 zpool destroy "$POOL"
DG="$(pguid "$POOL" 2>&1)"; rc=$?
if [ $rc -ne 0 ]; then
  ok "gone 复核:销毁后身份读失败(逐字: $(printf '%s' "$DG" | head -1))"
else
  no "销毁后池仍在: $DG"
fi
LBL="$(wipefs "$D1" 2>&1)"
cap "成员标签残留(逐字): $(printf '%s' "$LBL" | grep -i zfs | head -1)"
if printf '%s' "$LBL" | grep -qi zfs; then
  ok "成员残留 zfs 标签在案(销毁不承诺擦除;再利用前重观察=产品裁决)"
else
  note "成员未检出 zfs 标签(形态在案: $LBL)"
fi
run "wipefs -a D1(复原裸盘)" 0 wipefs -a "$D1"
run "wipefs -a D2(复原裸盘)" 0 wipefs -a "$D2"
for d in "$D1" "$D2"; do
  sig="$(lsblk -no FSTYPE "$d" 2>/dev/null | tr -d '[:space:]')"
  if [ -z "$sig" ]; then ok "复核裸盘: $d"; else no "$d 仍有签名: $sig"; fi
done
leg_end "LEG9_RESULT:"

echo
echo "remote summary: ok=$PASS fail=$FAIL"
exit 0
REMOTE_PAYLOAD_EOF
} > "$remote_script"

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
scp "${SSH_OPTS[@]}" "$remote_script" "$remote:/tmp/naslo-zfs-remote.sh"

echo "-- run: sudo bash /tmp/naslo-zfs-remote.sh --"
set +e
./vm exec "$node" "sudo bash /tmp/naslo-zfs-remote.sh" 2>&1 | tee "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "rm -f /tmp/naslo-zfs-remote.sh"

# 判词:逐字 grep LEGn_RESULT。
verdict=PASS
legs=(
  "LEG1_RESULT:|腿1 前置与诚实空集"
  "LEG2_RESULT:|腿2 建池(受控 cachefile+拓扑白名单)"
  "LEG3_RESULT:|腿3 noauto 数据集+显式挂载+读写"
  "LEG4_RESULT:|腿4 SMB 共享"
  "LEG5_RESULT:|腿5 快照"
  "LEG6_RESULT:|腿6 scrub 三态"
  "LEG7_RESULT:|腿7 配额"
  "LEG8_RESULT:|腿8 导出+导入 fence"
  "LEG9_RESULT:|腿9 销毁(显式确认)"
)
for leg in "${legs[@]}"; do
  name="${leg%%|*}"; label="${leg#*|}"
  if grep -q -- "^${name} PASS$" "$log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  %s: %s\n' "$label" "$s"
done
if [ "$run_rc" -ne 0 ]; then
  verdict=FAIL
  echo "  节点内载荷退出码 $run_rc != 0 — 总判词按 FAIL"
fi

echo "log: $log"
echo "payload(逐字存档): $remote_script"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (9/9 legs, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

[ "$verdict" = PASS ]
