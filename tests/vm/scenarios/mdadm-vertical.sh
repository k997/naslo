#!/usr/bin/env bash
# mdadm-vertical.sh — naslo-yao / naslo-d3z.3 mdadm Provider 真机执行腿 VM 场景
# (可执行验收合同;编写轮不执行)。
#
# ⚠ 执行需用户指令 + 破坏性门:本场景对节点数据盘(NASDISK1/2/3,可选腿加
#   NASDISK4)执行 mdadm --create/--zero-superblock/wipefs 等破坏性动词。
#   按 tests/vm/AGENTS.md 红线,仅在本轮任务确有需要、且用户明确指示时执行;
#   脚本内显式门:NASLO_STORAGE_ACK=1 放行(缺省 exit 2,不触任何节点)。
#   可选腿6 另需 NASLO_MDADM_4DISK=1(含 ./vm disk plug/unplug disk4 热插,
#   非红线命令但改变节点盘位,单独放行)。
#
# doc.go 承诺出处(internal/providers/mdadm/doc.go):
#   「聚合创建/维护动词的命令类、特权路径与实机竖切归 tests/vm 腿(清单见
#   任务报告)」——本场景即该承诺的登记载体;
#   「写后必观察对聚合设备的 fs 身份裁决在 udev 宿主/VM 上闭环」(腿3);
#   生产观察面只落 /proc/mdstat(非 root 实测结论)——本场景在 root VM 上
#   同时覆盖 mdadm --detail/-E/--scan 的解析形态对照(解析面已钉的系统层复核)。
#
# 解析面已钉(引用既有 golden,本场景不复做解析钉死;testdata/ 2026-10-06):
#   internal/providers/mdadm/testdata/mdstat-raid1-healthy.txt    (阵列行/[2/2] [UU]/resync 进度行)
#   internal/providers/mdadm/testdata/mdstat-raid1-degraded.txt   ([2/1] [U_] + (F) 旗标)
#   internal/providers/mdadm/testdata/mdstat-raid0.txt            (无健康段 + 「512k chunks」)
#   internal/providers/mdadm/testdata/mdadm-detail-raid1.txt      (State/UUID 冒号十六进制/成员表)
#   internal/providers/mdadm/testdata/mdadm-detail-raid1-degraded.txt ("clean, degraded"+faulty/removed 行)
#   internal/providers/mdadm/testdata/mdadm-detail-raid0.txt      (Layout/Chunk Size/Consistency Policy : none)
#   internal/providers/mdadm/testdata/mdadm-examine-member.txt    (超块 Magic/Array UUID/Array State : AA)
#   internal/providers/mdadm/testdata/mdadm-detail-scan.txt       (ARRAY … metadata=1.2 UUID=…)
#
# 实现一腿登一腿:本脚本是可执行的验收合同,不是占位注释——每条腿的判词与
# 命令形状是「实现时逐字能跑」的形状。Provider 执行面(产品代码)每落地一腿,
# 执行轮即按本合同逐字核对并登一腿;判词不为未实现的腿打折。
#
# 布局词表出处(storage.Planner,mdadm 分支):单盘故障保护 = RAID1(2+盘)/
# RAID5(3+盘)/RAID10(4+偶数盘);双盘故障保护 = RAID6(4+盘);容量优先 =
# RAID0(2+盘)。腿2~5 覆盖 RAID1/RAID0 + 降级/回补维护;腿6(可选)覆盖
# RAID5/RAID6/RAID10 的创建竖切。
#
# 前置:
#   - golden nas-core(自带 mdadm;缺则先按 tests/vm/README.md 构建)。
#   - 节点数据盘 NASDISK1/2/3 为裸盘(golden 初始态;/proc/mdstat 无场景阵列;
#     范围闸拒绝时是否 `./vm reset storage` 由用户指令决定,本脚本不代跑)。
#   - 可选腿6:宿主以 `./vm disk plug <node> disk4` 热插第 4 块盘
#     (persistent,README 命令面;脚本代跑,结束 unplug 复位)。
#   - 内存/磁盘预飞:`./vm up` 自带内存预飞;本场景只触 VM 数据盘。
#
# 腿清单(5 腿 + 可选腿6,逐腿 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与范围闸:mdadm 在册(版本逐字)、/proc/mdstat 初始无场景阵列、
#       NASDISK1-3 裸盘;
#   腿2 RAID1 创建与健康链:--create md0 → 等初始 resync 收敛 → mdstat 形态
#       (阵列行/blocks super 1.2/[2/2] [UU])→ --detail(State : clean/UUID/
#       成员表)→ -E 成员超块(Magic a92b4efc/Array State : AA)→ --detail --scan;
#   腿3 挂载·写入读回·udev 聚合身份:mkfs.ext4 → lsblk(md0 type=raid1 带
#       fstype/uuid;成员树形态逐字在案)→ 挂载 → 写读逐字 → 卸载;
#   腿4 降级与恢复维护:--fail/--remove → mdstat [2/1] [U_]+(F) →
#       --detail "clean, degraded" → 降级挂载读/写读回 → --add 回补 →
#       重建进度行形态 → 收敛 [2/2] [UU] → --detail State : clean;
#   腿4b 健康阵列加独立 spare:--add NASDISK3 → --detail 读回 Active 2 /
#       Working 3 / Spare 1 与独立 spare 成员行 → --remove → 读回 Spare 0;
#   腿5 RAID0 容量布局与拆卸:--stop/--zero-superblock(md0 全拆卸复核)→
#       --create md1 level 0 → mdstat 无健康段+「512k chunks」→ 挂载写读回 →
#       --stop/--zero-superblock → -E 无超块复核;
#   腿6(可选,默认 SKIP 不计入总判词)RAID5/RAID6/RAID10 保护布局竖切:
#       RAID5 用 NASDISK1-3;RAID6/RAID10 需热插 NASDISK4;
#   teardown(trap,不计判词):stop 全阵列 + zero-superblock + wipefs + 复核。
#
# 判词:宿主侧仅按日志逐字 grep LEGn_RESULT(不转述),总判词
# VERDICT: PASS/FAIL;载荷与日志逐字存档 tests/vm/build/。
#
# 预计时长:lab 已运行约 8~15 分钟(8G 盘 resync 等待为主);含腿6 约
# 15~25 分钟(RAID5/6/10 三次初始同步);lab 关机态另加 ./vm up(约 1 分钟)。
#
# 用法:NASLO_STORAGE_ACK=1 tests/vm/scenarios/mdadm-vertical.sh [nas-a]
#       NASLO_STORAGE_ACK=1 NASLO_MDADM_4DISK=1 …(含可选腿6)
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
node="${1:-nas-a}"
fourdisk="${NASLO_MDADM_4DISK:-0}"
log="$vm_dir/build/mdadm-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

# 破坏性门(红线;见文件头注):执行需用户指令显式放行。
if [ "${NASLO_STORAGE_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含数据盘破坏性腿(mdadm --create/--zero-superblock/wipefs)。"
  echo "        覆盖面: 节点 ${node} 数据盘 NASDISK1/2/3(8G 裸盘;腿6 另含 NASDISK4)。"
  echo "        按 tests/vm/AGENTS.md 红线,执行需用户指令:NASLO_STORAGE_ACK=1 重新运行。"
  echo "        可选腿6(RAID5/6/10)另需 NASLO_MDADM_4DISK=1。"
  echo "        放行也不改变载荷范围闸:仅 serial=NASDISK* 且当前裸盘可触,不符即拒绝。"
  exit 2
fi

cd "$vm_dir"

echo "== scenario mdadm-vertical (naslo-yao / naslo-d3z.3), node: $node =="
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

if [ "$fourdisk" = "1" ]; then
  echo "-- 热插第 4 块数据盘(persistent;腿6 前提,结束后 unplug 复位) --"
  ./vm disk plug "$node" disk4
fi

# 载荷生成:宿主只注入节点名与腿6 放行位两行,其余逐字为载荷本体。
remote_script="$vm_dir/build/mdadm-remote-$(date +%Y%m%d-%H%M%S).sh"
{
  echo "NASLO_NODE='${node}'"
  echo "FOURDISK='${fourdisk}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-yao mdadm 执行腿 — 节点内载荷(由 mdadm-vertical.sh 生成,root 执行)----
# shellcheck shell=bash
# 判词逐字:LEGn_RESULT: PASS/FAIL;每条断言 [ok]/[FAIL] + 逐字证据。
set -u

PASS=0; FAIL=0; LEG_BASE=0
ok(){ PASS=$((PASS+1)); printf '  [ok] %s\n' "$*"; }
no(){ FAIL=$((FAIL+1)); printf '  [FAIL] %s\n' "$*"; }
note(){ printf '  [note] %s\n' "$*"; }

run(){ local d="$1" w="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  [ -n "$out" ] && printf '%s\n' "$out"
  if [ "$rc" -eq "$w" ]; then ok "$d (rc=$rc)"; else no "$d (rc=$rc != want=$w)"; fi
  return 0; }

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

has(){ printf '%s\n' "$2" | grep -qE -- "$1"; }

leg_begin(){ LEG_BASE=$FAIL; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }

# wait_for <desc> <秒> <谓词…>:有界等待(resync/重建收敛;谓词同 shell 函数)。
wait_for(){ local d="$1" t="$2"; shift 2
  local a="$SECONDS"
  while :; do
    if "$@" >/dev/null 2>&1; then ok "$d($((SECONDS-a))s 内达成)"; return 0; fi
    if [ "$((SECONDS-a))" -ge "$t" ]; then no "$d(${t}s 内未达成)"; return 0; fi
    sleep 2
  done; }

# wait_not <desc> <秒> <谓词…>:有界等待谓词消失(resync 进度行收敛)。
wait_not(){ local d="$1" t="$2"; shift 2
  local a="$SECONDS"
  while :; do
    if ! "$@" >/dev/null 2>&1; then ok "$d($((SECONDS-a))s 收敛)"; return 0; fi
    if [ "$((SECONDS-a))" -ge "$t" ]; then no "$d(${t}s 未收敛)"; return 0; fi
    sleep 2
  done; }

# shellcheck disable=SC2329  # 作为 wait_for/wait_not 谓词实参,shellcheck 看不见高阶调用
mdstat_has(){ grep -qF -- "$1" /proc/mdstat 2>/dev/null; }
# shellcheck disable=SC2329  # 同上
mdstat_busy(){ local dev="$1"
  sed -n "/^${dev} :/,/^$/p" /proc/mdstat 2>/dev/null | grep -Eq '(resync|recovery|reshape|check) ='; }

disk_by_id(){ local n="$1" p
  p="/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK$n"
  if [ -e "$p" ]; then printf '%s\n' "$p"; return 0; fi
  for p in /dev/disk/by-id/scsi-*NASDISK"$n"; do
    if [ -e "$p" ]; then note "by-id 形态与预期不同: $p(逐字在案,按实际引用继续)"; printf '%s\n' "$p"; return 0; fi
  done
  return 1; }

kname(){ basename "$(readlink -f "$1" 2>/dev/null)"; }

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
  if grep -Eq "(^|[[:space:]])$(kname "$d")\[" /proc/mdstat 2>/dev/null; then
    no "范围闸拒绝: $d 是活动 MD 阵列成员"; SCOPE_OK=0
  fi
  return 0; }

D1=""; D2=""; D3=""; D4=""
MP=/mnt/md0
# Cleanup owns no devices until every discovered disk passed the complete
# initial scope gate. This stays false on any preflight refusal so EXIT cannot
# wipe signatures from an out-of-scope VM disk.
CLEANUP_ENABLED=0

# shellcheck disable=SC2329  # trap cleanup EXIT 回调,shellcheck 看不见间接调用
cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  if [ "$CLEANUP_ENABLED" != "1" ]; then
    echo "cleanup skipped: preflight did not grant ownership of the data disks"
    return
  fi
  if mountpoint -q "$MP" 2>/dev/null; then umount "$MP" 2>/dev/null || true; fi
  local m d
  for m in /dev/md0 /dev/md1 /dev/md5 /dev/md6 /dev/md10; do
    mdadm --stop "$m" >/dev/null 2>&1 || true
  done
  for d in "$D1" "$D2" "$D3" "$D4"; do
    [ -n "$d" ] || continue
    mdadm --zero-superblock "$d" >/dev/null 2>&1 || true
    wipefs -a "$d" >/dev/null 2>&1 || true
  done
  echo "-- teardown 后写后观察 --"
  echo "-- /proc/mdstat(逐字) --"
  cat /proc/mdstat 2>/dev/null || true
  for d in "$D1" "$D2" "$D3" "$D4"; do
    [ -n "$d" ] || continue
    if lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | grep -q '[^[:space:]]'; then
      echo "  残留签名: $d"
    fi
  done
  echo "TEARDOWN_DONE"
}
trap cleanup EXIT

echo "== 节点环境(逐字) =="
echo "kernel: $(uname -r)"
echo "node: ${NASLO_NODE}"

# ---------------- 腿1:前置与范围闸 ----------------
leg_begin "腿1 前置与范围闸(mdadm 在册/mdstat 初始无场景阵列/NASDISK1-3 裸盘)"
run "mdadm 在册(版本逐字)" 0 mdadm --version
echo "-- /proc/mdstat(初始,逐字) --"
cat /proc/mdstat
if has '^md[0-9]+ :' "$(cat /proc/mdstat)"; then
  no "初始已有 MD 阵列(golden 初始态应为无;是否 ./vm reset storage 由用户指令决定)"
  SCOPE_OK=0
else
  ok "初始无 MD 阵列"
fi
D1="$(disk_by_id 1 || true)"
D2="$(disk_by_id 2 || true)"
D3="$(disk_by_id 3 || true)"
D4="$(disk_by_id 4 || true)"
printf '    D1=%s\n    D2=%s\n    D3=%s\n' "$D1" "$D2" "$D3"
if [ -n "$D4" ]; then printf '    D4=%s(腿6 前提已备)\n' "$D4"; else note "D4 未接入(仅腿6 需要)"; fi
if [ -n "$D1" ] && [ -n "$D2" ] && [ -n "$D3" ]; then
  ok "三块数据盘 by-id 发现"
else
  no "数据盘 by-id 发现不全"
  SCOPE_OK=0
fi
[ -n "$D1" ] && scope_gate "$D1"
[ -n "$D2" ] && scope_gate "$D2"
[ -n "$D3" ] && scope_gate "$D3"
[ -n "$D4" ] && scope_gate "$D4"
leg_end "LEG1_RESULT:"

if [ "$SCOPE_OK" != "1" ]; then
  echo
  echo "范围闸未通过 — 破坏性腿(2~6)全部不执行(fail closed)"
  echo "LEG2_RESULT: FAIL(范围闸未通过)"
  echo "LEG3_RESULT: FAIL(范围闸未通过)"
  echo "LEG4_RESULT: FAIL(范围闸未通过)"
  echo "LEG4B_RESULT: FAIL(范围闸未通过)"
  echo "LEG5_RESULT: FAIL(范围闸未通过)"
  echo "LEG6_RESULT: FAIL(范围闸未通过)"
  exit 0
fi

# The run may now clean up only the data disks that passed the preflight.
CLEANUP_ENABLED=1

# ---------------- 腿2:RAID1 创建与健康链 ----------------
leg_begin "腿2 RAID1 创建与健康链(单盘故障保护布局;--create=doc.go 承诺动词)"
run "mdadm --create /dev/md0 --level 1 --raid-devices 2(--run 非交互)" 0 \
  mdadm --create /dev/md0 --run --metadata 1.2 --level 1 --raid-devices 2 "$D1" "$D2"
wait_for "健康位 [2/2] [UU]" 300 mdstat_has "[2/2] [UU]"
wait_not "md0 初始 resync 收敛(无进度行)" 600 mdstat_busy md0
note "初始 resync 收敛判断: 以上 wait 逐字在案;后续 detail 断言 State : clean"
echo "-- /proc/mdstat(逐字;形态=testdata/mdstat-raid1-healthy.txt) --"
MS="$(cat /proc/mdstat)"; printf '%s\n' "$MS"
if has "^md0 : active raid1 .*$(kname "$D1")\[[0-9]+\] .*$(kname "$D2")\[[0-9]+\]" "$MS" \
   || has "^md0 : active raid1 .*$(kname "$D2")\[[0-9]+\] .*$(kname "$D1")\[[0-9]+\]" "$MS"; then
  ok "阵列行形态在案(md0 : active raid1 + 成员名[槽位])"
else
  no "阵列行形态不符"
fi
if has '^ +[0-9]+ blocks super 1\.2 \[2/2\] \[UU\]' "$MS"; then
  ok "统计行形态在案(blocks super 1.2 [2/2] [UU])"
else
  no "统计行形态不符"
fi
if has '^\[raid1\]' "$MS" || has '\[raid1\]' "$MS"; then
  ok "Personalities 含 [raid1]"
else
  no "Personalities 无 [raid1]"
fi
echo "-- mdadm --detail /dev/md0(逐字;形态=testdata/mdadm-detail-raid1.txt) --"
DET="$(mdadm --detail /dev/md0 2>&1)"; printf '%s\n' "$DET"
if has '^ *State : clean *$' "$DET"; then ok "State : clean(resync 完成后)"; else no "State 非 clean"; fi
if has 'UUID : [0-9a-f]{8}(:[0-9a-f]{8}){3}' "$DET"; then ok "UUID 冒号十六进制形态"; else no "UUID 形态不符"; fi
if has 'Raid Level : raid1' "$DET" && has 'Consistency Policy : resync' "$DET"; then
  ok "Raid Level/Consistency Policy 在案"
else
  no "Raid Level/Consistency Policy 不符"
fi
if [ "$(printf '%s\n' "$DET" | grep -c 'active sync')" = "2" ]; then
  ok "成员表两行 active sync"
else
  no "成员表 active sync 行数非 2"
fi
echo "-- mdadm -E 成员超块(逐字;形态=testdata/mdadm-examine-member.txt) --"
EX="$(mdadm -E "$D1" 2>&1)"; printf '%s\n' "$EX"
if has 'Magic : a92b4efc' "$EX"; then ok "超块 Magic a92b4efc"; else no "超块 Magic 不符"; fi
if has 'Array UUID : ' "$EX"; then ok "Array UUID 键在案"; else no "Array UUID 缺席"; fi
if has "Array State : AA " "$EX"; then ok "Array State : AA(双成员均 active)"; else no "Array State 非 AA"; fi
echo "-- mdadm --detail --scan(逐字;形态=testdata/mdadm-detail-scan.txt) --"
SCAN="$(mdadm --detail --scan 2>&1)"; printf '%s\n' "$SCAN"
if has '^ARRAY /dev/md0 metadata=1\.2 UUID=[0-9a-f:]+' "$SCAN"; then
  ok "ARRAY 行形态在案(metadata=1.2 + UUID=)"
else
  no "ARRAY 行形态不符"
fi
leg_end "LEG2_RESULT:"

# ---------------- 腿3:挂载·写入读回·udev 聚合身份 ----------------
leg_begin "腿3 挂载·写入读回·udev 聚合身份(doc.go:fs 身份裁决在 udev 宿主闭环)"
run "mkfs.ext4 /dev/md0" 0 mkfs.ext4 -F /dev/md0
udevadm settle
echo "-- lsblk(逐字;md0 type=raid1 带 fstype/uuid;成员树形态一并存档) --"
lsblk -o NAME,TYPE,FSTYPE,UUID "$(readlink -f "$D1")" 2>/dev/null || true
ftyp="$(lsblk -no TYPE /dev/md0 2>/dev/null)"
f="$(lsblk -no FSTYPE /dev/md0 2>/dev/null)"
u="$(lsblk -no UUID /dev/md0 2>/dev/null)"
printf '    /dev/md0: type=%s fstype=%s uuid=%s\n' "$ftyp" "$f" "$u"
if [ "$ftyp" = "raid1" ] && [ "$f" = "ext4" ] && [ -n "$u" ]; then
  ok "聚合设备身份闭环: md0 type=raid1 带 fstype/uuid(容器 fstype/uuid null 形态的宿主对照)"
else
  no "md0 身份列不符(type/fstype/uuid 见上)"
fi
mkdir -p "$MP"
run "挂载 md0" 0 mount /dev/md0 "$MP"
write_through "写入" "$MP/evidence.txt" "naslo-mdadm-evidence"
expect_stdout "回读逐字一致" "naslo-mdadm-evidence" cat "$MP/evidence.txt"
run "umount" 0 umount "$MP"
leg_end "LEG3_RESULT:"

# ---------------- 腿4:降级与恢复维护 ----------------
leg_begin "腿4 降级与恢复维护(--fail/--remove/--add=维护承诺,账实一致)"
run "mdadm /dev/md0 --fail D2" 0 mdadm /dev/md0 --fail "$(readlink -f "$D2")"
run "mdadm /dev/md0 --remove D2" 0 mdadm /dev/md0 --remove "$(readlink -f "$D2")"
wait_for "降级位 [2/1] [U_](形态=testdata/mdstat-raid1-degraded.txt)" 60 mdstat_has "[2/1] [U_]"
echo "-- /proc/mdstat(降级,逐字) --"
MS2="$(cat /proc/mdstat)"; printf '%s\n' "$MS2"
# --fail→--remove 的时序双形态(2026-10-07 nas-b 真机实跑钉死,对照
# 2026-10-06 容器腿):remove 立即成功(真机无 resync 占用)时成员从
# mdstat/detail 整行消失(降级证据 = [2/1] [U_] + State degraded +
# Active 1/Failed 0);remove 被 resync 占用拒绝时(容器腿形态
# testdata/mdadm-effect-fail-remove-add.txt)成员以 (F)/faulty 在阵。
# 两形都是真,(F) 不是降级的必要证据——降级的裁决在健康位与 State。
if has '^md0 : active raid1 .*\[[0-9]+\]\(F\)' "$MS2"; then
  ok "降级 (F) 旗标在案(成员仍 in-array 形态)"
elif has '^md0 : active raid1 .*sda\[0\]$' "$MS2" || ! has '\(F\)' "$MS2"; then
  ok "降级形态(成员已移除:mdstat 仅剩单成员,无 (F) 行)"
else
  no "mdstat 降级形态不符"
fi
echo "-- mdadm --detail /dev/md0(降级,逐字;形态=testdata/mdadm-detail-raid1-degraded.txt) --"
DET2="$(mdadm --detail /dev/md0 2>&1)"; printf '%s\n' "$DET2"
if has 'degraded' "$DET2"; then ok "State 携带 degraded"; else no "State 非 degraded"; fi
if has 'Failed Devices : 1' "$DET2" || { has 'Active Devices : 1' "$DET2" && has 'Failed Devices : 0' "$DET2"; }; then
  ok "降级账实在案(faulty 在阵=Failed 1;已移除=Active 1/Failed 0)"
else
  no "降级账实不符"
fi
if has 'faulty' "$DET2" || has 'removed' "$DET2" || { has 'Total Devices : 1' "$DET2" && has 'Working Devices : 1' "$DET2"; }; then
  ok "成员表 faulty/removed 行或已移除单成员形态(双形态)"
else
  no "成员表形态不符"
fi
run "降级挂载" 0 mount /dev/md0 "$MP"
expect_stdout "降级读回: 原文件逐字一致" "naslo-mdadm-evidence" cat "$MP/evidence.txt"
write_through "降级写入" "$MP/degraded.txt" "naslo-mdadm-degraded-write"
expect_stdout "降级写后必观察" "naslo-mdadm-degraded-write" cat "$MP/degraded.txt"
run "umount" 0 umount "$MP"
run "mdadm /dev/md0 --add D2 回补" 0 mdadm /dev/md0 --add "$D2"
echo "-- /proc/mdstat(--add 后,逐字;重建进度行形态=testdata/mdstat-raid1-healthy.txt 第三行) --"
MS3="$(cat /proc/mdstat)"; printf '%s\n' "$MS3"
if has '(resync|recovery) = [0-9.]+%' "$MS3"; then
  ok "重建进度行形态在案(resync/recovery = N%,等号两侧带空格 token)"
else
  note "重建在本轮节奏瞬时完成(进度行未捕获);以健康位收敛为准"
fi
wait_for "重建收敛 [2/2] [UU]" 600 mdstat_has "[2/2] [UU]"
wait_not "md0 重建进度行收敛" 600 mdstat_busy md0
DET3="$(mdadm --detail /dev/md0 2>&1)"
printf '%s\n' "$DET3"
if has '^ *State : clean *$' "$DET3"; then ok "回补后 State : clean"; else no "回补后 State 非 clean"; fi
leg_end "LEG4_RESULT:"

# ---------------- 腿4b:健康阵列添加与移除独立 spare ----------------
leg_begin "腿4b 健康 RAID1 独立 spare(--add 后必须由 --detail 读回认账)"
detail_has_idle_spare(){
  local d disk
  disk="$(kname "$D3")"
  d="$(mdadm --detail /dev/md0 2>/dev/null)" || return 1
  has '^ *State : clean *$' "$d" &&
    has '^ *Active Devices : 2$' "$d" &&
    has '^ *Working Devices : 3$' "$d" &&
    has '^ *Failed Devices : 0$' "$d" &&
    has '^ *Spare Devices : 1$' "$d" &&
    printf '%s\n' "$d" | awk -v disk="$disk" '$4 == "-" && $5 == "spare" && $6 == "/dev/" disk { found=1 } END { exit !found }'
}
detail_has_no_spare(){
  local d disk
  disk="$(kname "$D3")"
  d="$(mdadm --detail /dev/md0 2>/dev/null)" || return 1
  has '^ *Active Devices : 2$' "$d" &&
    has '^ *Working Devices : 2$' "$d" &&
    has '^ *Failed Devices : 0$' "$d" &&
    has '^ *Spare Devices : 0$' "$d" &&
    ! printf '%s\n' "$d" | awk -v disk="$disk" '$4 == "-" && $5 == "spare" && $6 == "/dev/" disk { found=1 } END { exit !found }'
}
run "mdadm /dev/md0 --add D3 as spare" 0 mdadm /dev/md0 --add "$(readlink -f "$D3")"
wait_for "--detail 读回独立 spare(计数与成员行)" 60 detail_has_idle_spare
DETSP="$(mdadm --detail /dev/md0 2>&1)"; printf '%s\n' "$DETSP"
if has '^ *Total Devices : 3$' "$DETSP" && has '^ *Spare Devices : 1$' "$DETSP"; then
  ok "spare 写后读回:Total 3 / Spare 1"
else
  no "spare 计数读回不符"
fi
run "mdadm /dev/md0 --remove D3 spare" 0 mdadm /dev/md0 --remove "$(readlink -f "$D3")"
wait_for "--detail 读回 spare 已移除" 60 detail_has_no_spare
DETSP2="$(mdadm --detail /dev/md0 2>&1)"; printf '%s\n' "$DETSP2"
run "mdadm --zero-superblock D3 spare teardown" 0 mdadm --zero-superblock "$D3"
EXSP="$(mdadm -E "$D3" 2>&1)"; printf '%s\n' "$EXSP"
if has 'No md superblock detected' "$EXSP"; then ok "D3 spare 超块清除读回"; else no "D3 spare 超块仍在"; fi
leg_end "LEG4B_RESULT:"

# ---------------- 腿5:RAID0 容量布局与拆卸 ----------------
leg_begin "腿5 RAID0 容量布局与拆卸(--stop/--zero-superblock=拆卸承诺)"
run "mdadm --stop /dev/md0" 0 mdadm --stop /dev/md0
run "mdadm --zero-superblock D1" 0 mdadm --zero-superblock "$D1"
run "mdadm --zero-superblock D2" 0 mdadm --zero-superblock "$D2"
if has '^md0 :' "$(cat /proc/mdstat)"; then
  no "拆卸后 /proc/mdstat 仍见 md0"
else
  ok "拆卸后 /proc/mdstat 无 md0"
fi
EX2="$(mdadm -E "$D1" 2>&1)"; printf '%s\n' "$EX2"
if has 'No md superblock detected' "$EX2"; then ok "-E 复核: 超块已清"; else no "-E 仍见超块"; fi
run "mdadm --create /dev/md1 --level 0 --chunk 512(容量优先 RAID0)" 0 \
  mdadm --create /dev/md1 --run --metadata 1.2 --level 0 --raid-devices 2 --chunk 512 "$D1" "$D2"
echo "-- /proc/mdstat(逐字;形态=testdata/mdstat-raid0.txt:无健康段、有 chunks 段) --"
MS4="$(cat /proc/mdstat)"; printf '%s\n' "$MS4"
if has '^md1 : active raid0 ' "$MS4"; then ok "raid0 阵列行在案"; else no "raid0 阵列行缺席"; fi
if has '^ +[0-9]+ blocks super 1\.2 512k chunks' "$MS4"; then
  ok "统计行「512k chunks」在案(显式 --chunk 512 钉死词形)"
else
  no "统计行 chunks 形态不符"
fi
if ! has '\[[0-9]+/[0-9]+\]' "$MS4"; then
  ok "raid0 无 [d/t] 健康段(缺席,不是零 — doc.go)"
else
  no "raid0 不应携带健康段"
fi
run "mkfs.ext4 /dev/md1" 0 mkfs.ext4 -F /dev/md1
run "挂载 md1" 0 mount /dev/md1 "$MP"
write_through "raid0 写入" "$MP/raid0.txt" "naslo-mdadm-raid0-write"
expect_stdout "raid0 回读逐字一致" "naslo-mdadm-raid0-write" cat "$MP/raid0.txt"
run "umount" 0 umount "$MP"
run "mdadm --stop /dev/md1" 0 mdadm --stop /dev/md1
run "mdadm --zero-superblock D1" 0 mdadm --zero-superblock "$D1"
run "mdadm --zero-superblock D2" 0 mdadm --zero-superblock "$D2"
EX3="$(mdadm -E "$D2" 2>&1)"
if has 'No md superblock detected' "$EX3"; then ok "md1 拆卸后 -E 复核无超块"; else no "md1 成员仍带超块"; fi
leg_end "LEG5_RESULT:"

# ---------------- 腿6(可选):RAID5/RAID6/RAID10 保护布局竖切 ----------------
if [ "${FOURDISK:-0}" = "1" ] && [ -n "$D4" ]; then
leg_begin "腿6(可选)RAID5/RAID6/RAID10 保护布局竖切(Planner 词表;RAID6/10 需第 4 盘)"
  run "RAID5 创建(NASDISK1-3,3 盘)" 0 \
    mdadm --create /dev/md5 --run --metadata 1.2 --level 5 --raid-devices 3 --chunk 512 "$D1" "$D2" "$D3"
  echo "-- /proc/mdstat(RAID5,逐字) --"; cat /proc/mdstat
  if has '^md5 : active raid5 ' "$(cat /proc/mdstat)"; then ok "raid5 阵列行在案"; else no "raid5 阵列行缺席"; fi
  wait_for "RAID5 收敛 [3/3] [UUU]" 900 mdstat_has "[3/3] [UUU]"
  wait_not "md5 进度行收敛" 900 mdstat_busy md5
  run "mdadm --stop /dev/md5" 0 mdadm --stop /dev/md5
  mdadm --zero-superblock "$D1" >/dev/null 2>&1 || true
  mdadm --zero-superblock "$D2" >/dev/null 2>&1 || true
  mdadm --zero-superblock "$D3" >/dev/null 2>&1 || true
  run "RAID6 创建(NASDISK1-4,4 盘,任意双盘保护)" 0 \
    mdadm --create /dev/md6 --run --metadata 1.2 --level 6 --raid-devices 4 --chunk 512 "$D1" "$D2" "$D3" "$D4"
  echo "-- /proc/mdstat(RAID6,逐字) --"; cat /proc/mdstat
  if has '^md6 : active raid6 ' "$(cat /proc/mdstat)"; then ok "raid6 阵列行在案"; else no "raid6 阵列行缺席"; fi
  wait_for "RAID6 收敛 [4/4] [UUUU]" 900 mdstat_has "[4/4] [UUUU]"
  wait_not "md6 进度行收敛" 900 mdstat_busy md6
  run "mdadm --stop /dev/md6" 0 mdadm --stop /dev/md6
  mdadm --zero-superblock "$D1" >/dev/null 2>&1
  mdadm --zero-superblock "$D2" >/dev/null 2>&1
  mdadm --zero-superblock "$D3" >/dev/null 2>&1
  mdadm --zero-superblock "$D4" >/dev/null 2>&1
  run "RAID10 创建(NASDISK1-4,4 盘)" 0 \
    mdadm --create /dev/md10 --run --metadata 1.2 --level 10 --raid-devices 4 --chunk 512 "$D1" "$D2" "$D3" "$D4"
  echo "-- /proc/mdstat(RAID10,逐字) --"; cat /proc/mdstat
  if has '^md10 : active raid10 ' "$(cat /proc/mdstat)"; then ok "raid10 阵列行在案"; else no "raid10 阵列行缺席"; fi
  wait_for "RAID10 收敛 [4/4] [UUUU]" 900 mdstat_has "[4/4] [UUUU]"
  wait_not "md10 进度行收敛" 900 mdstat_busy md10
  run "mdadm --stop /dev/md10" 0 mdadm --stop /dev/md10
  mdadm --zero-superblock "$D1" >/dev/null 2>&1
  mdadm --zero-superblock "$D2" >/dev/null 2>&1
  mdadm --zero-superblock "$D3" >/dev/null 2>&1
  mdadm --zero-superblock "$D4" >/dev/null 2>&1
leg_end "LEG6_RESULT:"
else
  echo
  echo "LEG6_RESULT: SKIPPED(NASLO_MDADM_4DISK≠1 或 D4 未接入,不计入总判词)"
fi

echo
echo "remote summary: ok=$PASS fail=$FAIL"
exit 0
REMOTE_PAYLOAD_EOF
} > "$remote_script"

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
scp "${SSH_OPTS[@]}" "$remote_script" "$remote:/tmp/naslo-mdadm-remote.sh"

echo "-- run: sudo bash /tmp/naslo-mdadm-remote.sh --"
set +e
./vm exec "$node" "sudo bash /tmp/naslo-mdadm-remote.sh" 2>&1 | tee "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "rm -f /tmp/naslo-mdadm-remote.sh"

if [ "$fourdisk" = "1" ]; then
  echo "-- 热拔第 4 块数据盘(复位盘位;payload 已清签名) --"
  ./vm disk unplug "$node" disk4
fi

# 判词:逐字 grep LEGn_RESULT(必判清单;腿6 默认 SKIP 不计入总判词)。
verdict=PASS
declare -a legs=(
  "LEG1_RESULT:|腿1 前置与范围闸(mdadm 在册/mdstat 初始无阵列/裸盘)"
  "LEG2_RESULT:|腿2 RAID1 创建与健康链(create/mdstat/detail/-E/--scan)"
  "LEG3_RESULT:|腿3 挂载·写入读回·udev 聚合身份"
  "LEG4_RESULT:|腿4 降级与恢复维护(fail/remove/add)"
  "LEG4B_RESULT:|腿4b 健康阵列添加/移除独立 spare(写后 detail 读回)"
  "LEG5_RESULT:|腿5 RAID0 容量布局与拆卸(stop/zero-superblock)"
)
for leg in "${legs[@]}"; do
  name="${leg%%|*}"; label="${leg#*|}"
  if grep -q -- "^${name} PASS$" "$log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  %s: %s\n' "$label" "$s"
done
if [ "$fourdisk" = "1" ]; then
  if grep -q -- "^LEG6_RESULT: PASS$" "$log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  腿6(可选)RAID5/6/10 保护布局竖切: %s\n' "$s"
else
  echo "  腿6(可选): SKIP — NASLO_MDADM_4DISK≠1,不计入总判词"
fi
if [ "$run_rc" -ne 0 ]; then
  verdict=FAIL
  echo "  节点内载荷退出码 $run_rc != 0 — 总判词按 FAIL"
fi

echo "log: $log"
echo "payload(逐字存档): $remote_script"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (6/6 mandatory legs, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

# 现场恢复:发现关机态则回归关机态(单 lab,礼貌让出)。
if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
