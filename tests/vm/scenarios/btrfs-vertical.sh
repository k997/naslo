#!/usr/bin/env bash
# btrfs-vertical.sh — naslo-yao / naslo-d3z.3 Btrfs Provider 真机执行腿 VM 场景
# (可执行验收合同;编写轮不执行)。
#
# ⚠ 执行需用户指令 + 破坏性门:本场景对节点数据盘(NASDISK1/2/3)执行
#   mkfs.btrfs/wipefs/device replace 等破坏性动词。按 tests/vm/AGENTS.md 红线,
#   仅在本轮任务确有需要、且用户明确指示时执行;脚本内显式门:
#   NASLO_STORAGE_ACK=1 放行(缺省 exit 2,不触任何节点)。
#
# doc.go 承诺出处(internal/providers/btrfs/doc.go):
#   「mkfs.btrfs 多盘创建、替换/删除设备、快照等真实效应动词归 tests/vm 腿
#   (清单见任务报告)」——本场景即该承诺的登记载体。
#
# 解析面已钉(引用既有 golden,本场景不复做解析钉死;testdata/ 2026-10-06):
#   internal/providers/btrfs/testdata/btrfs-show-raw.txt     (show --raw 多 FS 连续列出)
#   internal/providers/btrfs/testdata/btrfs-show-bydev.txt   (单设备查询只返回所属 FS)
#   internal/providers/btrfs/testdata/btrfs-usage-raw.txt    (Overall 全键+Data,RAID1 段+逐设备+Unallocated)
#   internal/providers/btrfs/testdata/btrfs-df-raw.txt       (「Data, RAID1: total=…, used=…」逗号形态)
#   internal/providers/btrfs/testdata/btrfs-subvol-list.txt  (「ID 256 gen 9 top level 5 path sv0」)
#
# 实现一腿登一腿:本脚本是可执行的验收合同,不是占位注释——每条腿的判词与
# 命令形状是「实现时逐字能跑」的形状。Provider 执行面(产品代码)每落地一腿,
# 执行轮即按本合同逐字核对并登一腿;判词不为未实现的腿打折。执行面产品代码
# 落地后可叠加 smb-vertical 式编译验收二进制,本合同先钉系统层效应。
#
# 布局词表出处(storage.Planner,Btrfs 分支):BTRFS_RAID1=单盘故障保护
# (2+ 盘);BTRFS_SINGLE=容量优先(2+ 盘,NO_REDUNDANCY)。腿2/腿4 与词表
# 一一对应;双盘故障保护不出布局(doc.go 裁决,本场景不测不存在的布局)。
#
# 前置:
#   - golden nas-core(自带 btrfs-progs;缺则先按 tests/vm/README.md 构建,
#     10~25 分钟,不在本脚本预算内)。
#   - 节点数据盘 NASDISK1/2/3 为裸盘(golden 初始态;已被其它场景写过 →
#     载荷范围闸拒绝,是否 `./vm reset storage` 由用户指令决定,本脚本不代跑)。
#   - 内存/磁盘预飞:`./vm up` 自带内存预飞(<1.2× MemAvailable 即拒绝,
#     不设 NAS_LAB_MEM_OVERRIDE 绕过);本场景只触上述三块 VM 数据盘
#     (8G qcow2,serial=NASDISK1..3,by-id 稳定引用)。
#
# 腿清单(6 腿,逐腿 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与范围闸:btrfs 在册(版本逐字)、三盘 by-id 发现且裸盘;
#   腿2 BTRFS_RAID1 建盘:mkfs -d raid1 -m raid1 → show --raw 两成员 →
#       lsblk 成员身份闭环(fstype=btrfs+同一 FS uuid;doc.go udev 冻结向量);
#   腿3 挂载·写入读回·usage/df 观察(解析 golden 形态对照);
#   腿4 BTRFS_SINGLE 建盘(容量优先):-d single -m single → df「Data, single」
#       → 挂载写入读回;
#   腿5 subvolume 与快照:subvolume list 键族(=btrfs-subvol-list.txt)→
#       snapshot → 快照时间点读回(快照=原生语义,doc.go);
#   腿6 设备维护:replace start(D3 接替 devid1)→ status finished →
#       device remove/add → show 成员账实一致(替换/删除设备=doc.go 承诺动词);
#   teardown(trap,不计判词):umount + wipefs + 裸盘复核(写后必观察)。
#
# 判词:宿主侧仅按日志逐字 grep LEGn_RESULT(不转述;取证纪律:无证据不
# 归因),总判词 VERDICT: PASS/FAIL;载荷与日志逐字存档 tests/vm/build/。
#
# 预计时长:lab 已运行约 5~10 分钟(8G 裸盘 mkfs/replace 为主);lab 关机态
# 另加 ./vm up(已建 golden 约 1 分钟)。
#
# 用法:NASLO_STORAGE_ACK=1 tests/vm/scenarios/btrfs-vertical.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/btrfs-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

# 破坏性门(红线;见文件头注):执行需用户指令显式放行。
if [ "${NASLO_STORAGE_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含数据盘破坏性腿(mkfs.btrfs/wipefs/device replace)。"
  echo "        覆盖面: 节点 ${node} 数据盘 NASDISK1/2/3(8G 裸盘)。"
  echo "        按 tests/vm/AGENTS.md 红线,执行需用户指令:NASLO_STORAGE_ACK=1 重新运行。"
  echo "        放行也不改变载荷范围闸:仅 serial=NASDISK* 且当前裸盘可触,不符即拒绝。"
  exit 2
fi

cd "$vm_dir"

echo "== scenario btrfs-vertical (naslo-yao / naslo-d3z.3), node: $node =="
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
  # 单 lab 纪律:lab 已在运行就不再 ./vm up(同 smb-vertical.sh)。
  echo "lab already running: skipping ./vm up"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

# 载荷生成:宿主只注入节点名一行,其余逐字为载荷本体,原样存档 build/
# (节点内到底跑了什么,证据可回查)。
remote_script="$vm_dir/build/btrfs-remote-$(date +%Y%m%d-%H%M%S).sh"
{
  echo "NASLO_NODE='${node}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-yao Btrfs 执行腿 — 节点内载荷(由 btrfs-vertical.sh 生成,root 执行)----
# shellcheck shell=bash
# 判词逐字:LEGn_RESULT: PASS/FAIL;每条断言 [ok]/[FAIL] + 逐字证据。
set -u

PASS=0; FAIL=0; LEG_BASE=0
ok(){ PASS=$((PASS+1)); printf '  [ok] %s\n' "$*"; }
no(){ FAIL=$((FAIL+1)); printf '  [FAIL] %s\n' "$*"; }
note(){ printf '  [note] %s\n' "$*"; }

# run <desc> <want_rc> <cmd…>:执行并逐字存档输出,rc 与期望一致才算过。
run(){ local d="$1" w="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  [ -n "$out" ] && printf '%s\n' "$out"
  if [ "$rc" -eq "$w" ]; then ok "$d (rc=$rc)"; else no "$d (rc=$rc != want=$w)"; fi
  return 0; }

# expect_stdout <desc> <want> <cmd…>:stdout 逐字等值断言(写后必观察)。
expect_stdout(){ local d="$1" want="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  printf '    输出(逐字): %s\n' "$out"
  if [ "$rc" -eq 0 ] && [ "$out" = "$want" ]; then ok "$d"; else no "$d (rc=$rc 或内容不符)"; fi
  return 0; }

write_through(){ local d="$1" path="$2" tok="$3"
  printf '%s\n' "$tok" > "$path"; local rc=$?
  if [ "$rc" -eq 0 ]; then ok "$d"; else no "$d (rc=$rc)"; fi
  return 0; }

# has <ERE> <文本>:文本含该形态才算过(golden 形态对照的底座)。
has(){ printf '%s\n' "$2" | grep -qE -- "$1"; }

leg_begin(){ LEG_BASE=$FAIL; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }

# wait_for <desc> <秒> <谓词cmd…>:有界等待(replace/成员收敛)。
wait_for(){ local d="$1" t="$2"; shift 2
  local a="$SECONDS"
  while :; do
    if "$@" >/dev/null 2>&1; then ok "$d($((SECONDS-a))s 内达成)"; return 0; fi
    if [ "$((SECONDS-a))" -ge "$t" ]; then no "$d(${t}s 内未达成)"; return 0; fi
    sleep 2
  done; }

# disk_by_id <N>:VM 序号盘稳定引用(udev 由 serial=NASDISKN 生成 by-id)。
disk_by_id(){ local n="$1" p
  p="/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK$n"
  if [ -e "$p" ]; then printf '%s\n' "$p"; return 0; fi
  for p in /dev/disk/by-id/scsi-*NASDISK"$n"; do
    if [ -e "$p" ]; then note "by-id 形态与预期不同: $p(逐字在案,按实际引用继续)"; printf '%s\n' "$p"; return 0; fi
  done
  return 1; }

# 破坏性范围闸:仅接受 serial=NASDISK* 且当前裸盘(无任何签名/挂载;lsblk
# 的 FSTYPE 列同现 btrfs/LVM2_member/linux_raid_member 等签名)。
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

D1=""; D2=""; D3=""
MP=/mnt/bt

# shellcheck disable=SC2329  # trap cleanup EXIT 回调,shellcheck 看不见间接调用
cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  if mountpoint -q "$MP" 2>/dev/null; then umount "$MP" 2>/dev/null || true; fi
  local d
  for d in "$D1" "$D2" "$D3"; do
    if [ -n "$d" ]; then wipefs -a "$d" >/dev/null 2>&1 || true; fi
  done
  echo "-- teardown 后写后观察 --"
  for d in "$D1" "$D2" "$D3"; do
    [ -n "$d" ] || continue
    if lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | grep -q '[^[:space:]]'; then
      echo "  残留签名: $d"
    fi
  done
  echo "-- btrfs filesystem show(teardown 后,应为空或无本场景 FS) --"
  btrfs filesystem show 2>/dev/null || true
  echo "TEARDOWN_DONE"
}
trap cleanup EXIT

echo "== 节点环境(逐字) =="
echo "kernel: $(uname -r)"
echo "node: ${NASLO_NODE}"

# ---------------- 腿1:前置与范围闸 ----------------
leg_begin "腿1 前置与范围闸(btrfs 在册/NASDISK1-3 裸盘)"
run "btrfs-progs 在册(版本逐字)" 0 btrfs --version
run "内核 btrfs 模块在册" 0 modprobe btrfs
D1="$(disk_by_id 1 || true)"
D2="$(disk_by_id 2 || true)"
D3="$(disk_by_id 3 || true)"
printf '    D1=%s\n    D2=%s\n    D3=%s\n' "$D1" "$D2" "$D3"
if [ -n "$D1" ] && [ -n "$D2" ] && [ -n "$D3" ]; then
  ok "三块数据盘 by-id 发现"
else
  no "数据盘 by-id 发现不全(golden 默认 3 块数据盘)"
  SCOPE_OK=0
fi
[ -n "$D1" ] && scope_gate "$D1"
[ -n "$D2" ] && scope_gate "$D2"
[ -n "$D3" ] && scope_gate "$D3"
leg_end "LEG1_RESULT:"

if [ "$SCOPE_OK" != "1" ]; then
  echo
  echo "范围闸未通过 — 破坏性腿(2~6)全部不执行(fail closed)"
  echo "LEG2_RESULT: FAIL(范围闸未通过)"
  echo "LEG3_RESULT: FAIL(范围闸未通过)"
  echo "LEG4_RESULT: FAIL(范围闸未通过)"
  echo "LEG5_RESULT: FAIL(范围闸未通过)"
  echo "LEG6_RESULT: FAIL(范围闸未通过)"
  exit 0
fi

# ---------------- 腿2:BTRFS_RAID1 建盘 + udev 成员身份闭环 ----------------
leg_begin "腿2 BTRFS_RAID1 建盘(单盘故障保护布局;mkfs 多盘=doc.go 承诺动词)"
run "mkfs.btrfs -d raid1 -m raid1 两盘(-f 幂等重入安全)" 0 mkfs.btrfs -f -d raid1 -m raid1 -L bvm1 "$D1" "$D2"
udevadm settle
echo "-- btrfs filesystem show --raw <D1>(逐字;单设备查询形态=testdata/btrfs-show-bydev.txt) --"
SHOW="$(btrfs filesystem show --raw "$D1" 2>&1)"
printf '%s\n' "$SHOW"
uuid="$(printf '%s\n' "$SHOW" | sed -n "s/.*uuid: \([0-9a-f-]*\)$/\1/p" | head -1)"
printf '    FS uuid: %s\n' "$uuid"
if has "^Label: 'bvm1'" "$SHOW" && [ -n "$uuid" ]; then
  ok "Label/uuid 行形态在案(=btrfs-show-bydev.txt 键族)"
else
  no "Label/uuid 行形态不符"
fi
if has 'Total devices 2' "$SHOW"; then ok "Total devices 2"; else no "Total devices 非 2"; fi
if [ "$(printf '%s\n' "$SHOW" | grep -c 'devid')" = "2" ]; then
  ok "devid 成员行两行(Total devices 1 行 + devid 2 行)"
else
  no "devid 成员行数不符"
fi
if has "$(basename "$(readlink -f "$D1")")" "$SHOW" && has "$(basename "$(readlink -f "$D2")")" "$SHOW"; then
  ok "两成员路径在列(账实一致)"
else
  no "成员路径缺失"
fi
echo "-- lsblk 成员身份(doc.go udev 冻结向量:每成员 fstype=btrfs+同一 FS uuid) --"
f1="$(lsblk -no FSTYPE "$(readlink -f "$D1")" 2>/dev/null)"
f2="$(lsblk -no FSTYPE "$(readlink -f "$D2")" 2>/dev/null)"
u1="$(lsblk -no UUID "$(readlink -f "$D1")" 2>/dev/null)"
u2="$(lsblk -no UUID "$(readlink -f "$D2")" 2>/dev/null)"
printf '    D1: fstype=%s uuid=%s\n    D2: fstype=%s uuid=%s\n' "$f1" "$u1" "$f2" "$u2"
if [ "$f1" = "btrfs" ] && [ "$f2" = "btrfs" ] && [ -n "$u1" ] && [ "$u1" = "$u2" ]; then
  ok "成员身份闭环: fstype=btrfs 且 uuid 一致(执行面写后必观察的裁决依据)"
else
  no "成员身份不符(fstype/uuid 见上)"
fi
leg_end "LEG2_RESULT:"

# ---------------- 腿3:挂载·写入读回·usage/df 观察 ----------------
leg_begin "腿3 挂载·写入读回·usage/df 观察(解析 golden 形态对照)"
mkdir -p "$MP"
run "挂载 raid1(D1 路径)" 0 mount -t btrfs "$D1" "$MP"
write_through "写入(写后必观察的写侧)" "$MP/evidence.txt" "naslo-btrfs-raid1-evidence"
expect_stdout "回读逐字一致" "naslo-btrfs-raid1-evidence" cat "$MP/evidence.txt"
echo "-- btrfs filesystem usage --raw(逐字;形态=testdata/btrfs-usage-raw.txt) --"
U="$(btrfs filesystem usage --raw "$MP" 2>&1)"
printf '%s\n' "$U"
declare -a upats=(
  'Overall:'
  'Device size:'
  'Device allocated:'
  'Device unallocated:'
  'Device missing:'
  'Used:'
  'Free \(estimated\):'
  'Free \(statfs, df\):'
  'Data ratio:'
  'Metadata ratio:'
  'Global reserve:'
  'Multiple profiles:'
  '^Data,RAID1: Size:[0-9]+, Used:[0-9]+'
  '^Metadata,RAID1: Size:[0-9]+, Used:[0-9]+'
  '^System,RAID1: Size:[0-9]+, Used:[0-9]+'
  '^Unallocated:'
  '^[[:space:]]*/dev/'
)
for p in "${upats[@]}"; do
  if has "$p" "$U"; then ok "usage 形态在案: $p"; else no "usage 缺形态: $p"; fi
done
if has 'Data ratio:[[:space:]]*2\.00' "$U"; then
  ok "Data ratio 2.00(raid1 双副本口径)"
else
  no "Data ratio 非 2.00"
fi
echo "-- btrfs filesystem df --raw(逐字;形态=testdata/btrfs-df-raw.txt,逗号后带空格) --"
DF="$(btrfs filesystem df --raw "$MP" 2>&1)"
printf '%s\n' "$DF"
if has '^Data, RAID1: total=[0-9]+, used=[0-9]+$' "$DF"; then
  ok "df 逗号形态在案(与 usage 差一个空格,两形都吃 — doc.go)"
else
  no "df「Data, RAID1: total=…, used=…」形态不符"
fi
run "umount(腿3 拆卸)" 0 umount "$MP"
leg_end "LEG3_RESULT:"

# ---------------- 腿4:BTRFS_SINGLE 容量布局 ----------------
leg_begin "腿4 BTRFS_SINGLE 建盘(容量优先布局,NO_REDUNDANCY)"
run "拆 raid1:wipefs D1" 0 wipefs -a "$D1"
run "拆 raid1:wipefs D2" 0 wipefs -a "$D2"
run "mkfs.btrfs -d single -m single 两盘" 0 mkfs.btrfs -f -d single -m single -L bvm0 "$D1" "$D2"
run "挂载 single" 0 mount -t btrfs "$D1" "$MP"
echo "-- btrfs filesystem df --raw(逐字;应见 Data/Metadata,single 段) --"
DFS="$(btrfs filesystem df --raw "$MP" 2>&1)"
printf '%s\n' "$DFS"
if has '^Data, single: total=[0-9]+, used=[0-9]+$' "$DFS" && has '^Metadata, single: total=[0-9]+, used=[0-9]+$' "$DFS"; then
  ok "single profile 段在案(容量优先布局的观察事实)"
else
  no "df 未见 Data/Metadata,single 段"
fi
write_through "single 写入" "$MP/single.txt" "naslo-btrfs-single-evidence"
expect_stdout "single 回读逐字一致" "naslo-btrfs-single-evidence" cat "$MP/single.txt"
run "umount" 0 umount "$MP"
leg_end "LEG4_RESULT:"

# ---------------- 腿5:subvolume 与快照 ----------------
leg_begin "腿5 subvolume 与快照(原生语义=doc.go 承诺)"
run "重挂 bvm0" 0 mount -t btrfs "$D1" "$MP"
run "subvolume create sv0" 0 btrfs subvolume create "$MP/sv0"
echo "-- btrfs subvolume list(逐字;键族=testdata/btrfs-subvol-list.txt) --"
SV="$(btrfs subvolume list "$MP" 2>&1)"
printf '%s\n' "$SV"
if has '^ID [0-9]+ gen [0-9]+ top level [0-9]+ path sv0$' "$SV"; then
  ok "subvolume list 行形态在案(ID/gen/top level/path)"
else
  no "subvolume list 行形态不符"
fi
write_through "快照前写入 sv0" "$MP/sv0/pre.txt" "naslo-btrfs-pre-snap"
run "subvolume snapshot sv0 → sv0-snap" 0 btrfs subvolume snapshot "$MP/sv0" "$MP/sv0-snap"
write_through "快照后写入 sv0" "$MP/sv0/post.txt" "naslo-btrfs-post-snap"
expect_stdout "快照时间点读回: sv0-snap 有 pre" "naslo-btrfs-pre-snap" cat "$MP/sv0-snap/pre.txt"
run "快照不含快照后写入(cat rc!=0)" 1 cat "$MP/sv0-snap/post.txt"
SV2="$(btrfs subvolume list "$MP" 2>&1)"
if has 'path sv0$' "$SV2" && has 'path sv0-snap$' "$SV2"; then
  ok "subvolume list 列出 sv0 与 sv0-snap"
else
  no "subvolume list 未列全(见上)"
fi
run "umount" 0 umount "$MP"
leg_end "LEG5_RESULT:"

# ---------------- 腿6:设备维护(replace/remove/add) ----------------
leg_begin "腿6 设备维护:replace/remove/add(doc.go 承诺动词,账实一致)"
run "重建 raid1(bvm2)" 0 mkfs.btrfs -f -d raid1 -m raid1 -L bvm2 "$D1" "$D2"
run "挂载 bvm2" 0 mount -t btrfs "$D1" "$MP"
write_through "replace 前写入" "$MP/replace-evidence.txt" "naslo-btrfs-replace"
run "btrfs replace start 1 → D3(替换动词)" 0 btrfs replace start 1 "$D3" "$MP"
# shellcheck disable=SC2329  # 作为 wait_for 谓词实参,shellcheck 看不见高阶调用
replace_finished(){ btrfs replace status "$MP" 2>&1 | grep -q 'finished'; }
wait_for "replace 收敛(status: finished)" 300 replace_finished
echo "-- btrfs filesystem show --raw <D2>(replace 后,逐字) --"
S="$(btrfs filesystem show --raw "$D2" 2>&1)"
printf '%s\n' "$S"
if has "$(basename "$(readlink -f "$D3")")" "$S" && ! has "$(basename "$(readlink -f "$D1")")" "$S"; then
  ok "成员账实一致: D3 已接替 D1"
else
  no "replace 后成员表不符"
fi
# device remove 的诚实拒绝钉死(2026-10-07 nas-b 实跑):replace 后
# FS = raid1 × 2 设备,内核拒绝降到单设备(rc=1「unable to go below two
# devices on raid1」)——约束拒绝是内核的诚实回答,永不强制(产品效应面
# DeleteDevice 把它折叠 DEPENDENCY_BLOCKED,argv 层亦无强制旗标渲染路径)。
RMOUT="$(btrfs device remove "$D3" "$MP" 2>&1)"; RMRC=$?
printf '%s\n' "$RMOUT"
if [ "$RMRC" -ne 0 ] && printf '%s\n' "$RMOUT" | grep -q "unable to go below two devices on raid1"; then
  ok "btrfs device remove D3 被 raid1 下限拒绝(rc=$RMRC,逐字形态在案=诚实不强制)"
else
  no "btrfs device remove D3 期望内核下限拒绝(rc=$RMRC)"
fi
run "btrfs device add D1 回补(add 动词;3 设备 raid1 = 任意一盘可生存)" 0 btrfs device add "$D1" "$MP"
S3="$(btrfs filesystem show --raw "$D2" 2>&1)"
printf '%s\n' "$S3"
if has 'Total devices 3' "$S3"; then ok "add 后 Total devices 3(D1 回补在册)"; else no "add 后 Total devices 非 3"; fi
expect_stdout "维护后回读逐字一致" "naslo-btrfs-replace" cat "$MP/replace-evidence.txt"
run "umount" 0 umount "$MP"
leg_end "LEG6_RESULT:"

echo
echo "remote summary: ok=$PASS fail=$FAIL"
exit 0
REMOTE_PAYLOAD_EOF
} > "$remote_script"

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
scp "${SSH_OPTS[@]}" "$remote_script" "$remote:/tmp/naslo-btrfs-remote.sh"

echo "-- run: sudo bash /tmp/naslo-btrfs-remote.sh --"
set +e
./vm exec "$node" "sudo bash /tmp/naslo-btrfs-remote.sh" 2>&1 | tee "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "rm -f /tmp/naslo-btrfs-remote.sh"

# 判词:逐字 grep LEGn_RESULT(载荷 echo 于行首,格式固定;必判清单)。
verdict=PASS
declare -a legs=(
  "LEG1_RESULT:|腿1 前置与范围闸(btrfs 在册/NASDISK1-3 裸盘)"
  "LEG2_RESULT:|腿2 BTRFS_RAID1 建盘 + udev 成员身份闭环"
  "LEG3_RESULT:|腿3 挂载·写入读回·usage/df 观察"
  "LEG4_RESULT:|腿4 BTRFS_SINGLE 容量布局"
  "LEG5_RESULT:|腿5 subvolume 与快照"
  "LEG6_RESULT:|腿6 设备维护(replace/remove/add)"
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
  echo "== VERDICT: PASS (6/6 legs, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

# 现场恢复:发现关机态则回归关机态(单 lab,礼貌让出)。
if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
