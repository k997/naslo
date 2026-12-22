#!/usr/bin/env bash
# lvm-vertical.sh — naslo-yao / naslo-d3z.3 LVM Provider 真机执行腿 VM 场景
# (可执行验收合同;编写轮不执行)。
#
# ⚠ 执行需用户指令 + 破坏性门:本场景对节点数据盘(NASDISK1/2)执行
#   pvcreate/wipefs 等破坏性动词。按 tests/vm/AGENTS.md 红线,仅在本轮任务
#   确有需要、且用户明确指示时执行;脚本内显式门:NASLO_STORAGE_ACK=1 放行
#   (缺省 exit 2,不触任何节点)。
#
# doc.go 承诺出处(internal/providers/lvm/doc.go):
#   「卷组/逻辑卷的创建动词(pvcreate/vgcreate/lvcreate)与实机竖切归
#   tests/vm 腿(清单见任务报告)」;
#   「镜像/RAID 语义的解析样本与执行竖切归 VM 腿」(容器腿 dm_mirror 未建成);
#   「聚合设备的 fs 身份裁决依赖 udev 宿主,归 VM 腿」(容器无 udev 对照)。
#
# 解析面已钉(引用既有 golden,本场景不复做解析钉死;testdata/ 2026-10-06):
#   internal/providers/lvm/testdata/pvs.json                 (PV×2 形态;--units b 尺寸带 B 后缀)
#   internal/providers/lvm/testdata/vgs.json                 (VG 形态;pv_count/lv_count/vg_attr)
#   internal/providers/lvm/testdata/lvs.json                 (线性 LV;lv_attr "-wi-a-----"/lv_layout "linear")
#   internal/providers/lvm/testdata/pvs-invalidfield.json    (无效 -o 字段=空 report+log 转储,UNVERIFIABLE 面)
#
# 观察面 argv 逐字冻结出处:internal/providers/lvm/commands.go 的
# pvFields/vgFields/lvFields(--reportformat json --units b -o <字段集>)。
# 本场景载荷使用同一冻结向量,报告形态与 golden 直接可比。
#
# 实现一腿登一腿:本脚本是可执行的验收合同,不是占位注释——每条腿的判词与
# 命令形状是「实现时逐字能跑」的形状。Provider 执行面(产品代码)每落地一腿,
# 执行轮即按本合同逐字核对并登一腿;判词不为未实现的腿打折。
#
# 布局词表出处(storage.Planner,LVM 分支):LVM_LINEAR=容量优先(2+ 盘,
# 容量以最小盘口径承诺,NO_REDUNDANCY)。保护目标本轮不出布局(doc.go:
# LVM mirror/RAID 镜像语义未实机钉死)——腿5 只钉实机形态供后续裁决,不改词表。
#
# 前置:
#   - golden nas-core(自带 LVM;缺则先按 tests/vm/README.md 构建)。
#   - golden 初始态无 PV/VG/LV(Debian generic 镜像非 LVM 根;若镜像漂移
#     自带 VG,腿1 红,先核对再放行)。
#   - 节点数据盘 NASDISK1/2 为裸盘(同 btrfs-vertical 前置;范围闸拒绝时
#     是否 `./vm reset storage` 由用户指令决定,本脚本不代跑)。
#   - 内存/磁盘预飞:`./vm up` 自带内存预飞;本场景只触上述两块 VM 数据盘。
#
# 腿清单(4 腿 + 可选腿5,逐腿 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与诚实空集:lvm 在册(版本逐字)、范围闸、初始三报告=exit 0+
#       report 空且 log 空=诚实空集(与「空 report+log 非空=UNVERIFIABLE」
#       的判别面相对照,后者解析已钉,此处钉实机初始态);
#   腿2 创建竖切:pvcreate×2 → pvs(pv_attr "a--"/pv_fmt "lvm2"/B 后缀尺寸)
#       → vgcreate vg0 → vgs(pv_count "2"/vg_attr "wz--n--")→
#       lvcreate --type linear -L 1G -n data → lvs(lv_attr "-wi-a-----"/
#       lv_layout "linear"/lv_path "/dev/vg0/data"/lv_dm_path "/dev/mapper/vg0-data");
#   腿3 udev 聚合身份闭环+写入读回:mkfs.ext4 → lsblk 带 fstype/uuid
#       (容器无 udev 缺席形态的宿主对照)→ 挂载 → 写读逐字 → 卸载;
#   腿4 扩容与拆卸维护:lvextend -L 2G(lv_size 写后必观察=2147483648B)
#       → lvremove/vgremove/pvremove → 三报告回诚实空集 → wipefs 复核裸盘;
#   腿5(可选,默认 SKIP 不计入总判词)镜像 LV 语义竖切:NASLO_LVM_MIRROR_ACK=1
#       放行 → modprobe dm_mirror → lvcreate --type mirror -m1 → lvs 的
#       lv_layout/segtype 逐字在案(解析样本归 VM 的承诺;只钉形态,不出布局)。
#
# 判词:宿主侧仅按日志逐字 grep LEGn_RESULT(不转述),总判词
# VERDICT: PASS/FAIL;载荷与日志逐字存档 tests/vm/build/。
#
# 预计时长:lab 已运行约 3~6 分钟;lab 关机态另加 ./vm up(约 1 分钟)。
#
# 用法:NASLO_STORAGE_ACK=1 tests/vm/scenarios/lvm-vertical.sh [nas-a]
#       NASLO_STORAGE_ACK=1 NASLO_LVM_MIRROR_ACK=1 …(含可选腿5)
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
node="${1:-nas-a}"
mirror_ack="${NASLO_LVM_MIRROR_ACK:-0}"
log="$vm_dir/build/lvm-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

# 破坏性门(红线;见文件头注):执行需用户指令显式放行。
if [ "${NASLO_STORAGE_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含数据盘破坏性腿(pvcreate/wipefs)。"
  echo "        覆盖面: 节点 ${node} 数据盘 NASDISK1/2(8G 裸盘)。"
  echo "        按 tests/vm/AGENTS.md 红线,执行需用户指令:NASLO_STORAGE_ACK=1 重新运行。"
  echo "        放行也不改变载荷范围闸:仅 serial=NASDISK* 且当前裸盘可触,不符即拒绝。"
  exit 2
fi

cd "$vm_dir"

echo "== scenario lvm-vertical (naslo-yao / naslo-d3z.3), node: $node =="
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

# 载荷生成:宿主只注入节点名与可选腿放行位两行,其余逐字为载荷本体。
remote_script="$vm_dir/build/lvm-remote-$(date +%Y%m%d-%H%M%S).sh"
{
  echo "NASLO_NODE='${node}'"
  echo "MIRROR_ACK='${mirror_ack}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-yao LVM 执行腿 — 节点内载荷(由 lvm-vertical.sh 生成,root 执行)----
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

# 观察面报告:argv 逐字 = internal/providers/lvm/commands.go 冻结字段向量。
pvs_json(){ pvs --reportformat json --units b -o 'pv_name,pv_uuid,vg_name,pv_size,pv_free,pv_attr,pv_fmt,dev_size'; }
vgs_json(){ vgs --reportformat json --units b -o 'vg_name,vg_uuid,vg_size,vg_free,lv_count,pv_count,vg_attr'; }
lvs_json(){ lvs --reportformat json --units b -o 'lv_name,vg_name,lv_uuid,lv_size,lv_attr,lv_layout,segtype,lv_path,lv_dm_path'; }

# honest_empty <输出> <kind前缀> <desc>:report 空且 log 空=诚实空集;
# log 非空=无效字段向量形态(对照 testdata/pvs-invalidfield.json,不该出现)。
honest_empty(){ local out="$1" kind="$2" d="$3"
  if printf '%s\n' "$out" | grep -q "\"${kind}_uuid\""; then
    no "$d: report 非空(golden 初始态应为无 LVM 对象)"
  elif printf '%s\n' "$out" | grep -q 'log_message'; then
    no "$d: report 空但 log 非空(无效字段向量形态 — 解析面已钉;有效向量不该出现)"
  else
    ok "$d: report 空且 log 空 = 诚实空集"
  fi
  return 0; }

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
  if pvs --noheadings -o pv_name "$(readlink -f "$d")" 2>/dev/null | grep -q .; then
    no "范围闸拒绝: $d 已是 PV"; SCOPE_OK=0
  fi
  return 0; }

D1=""; D2=""
MP=/mnt/lv

# shellcheck disable=SC2329  # trap cleanup EXIT 回调,shellcheck 看不见间接调用
cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  if mountpoint -q "$MP" 2>/dev/null; then umount "$MP" 2>/dev/null || true; fi
  lvremove -f vg0/data >/dev/null 2>&1 || true
  lvremove -f vg0/mir >/dev/null 2>&1 || true
  vgremove -f vg0 >/dev/null 2>&1 || true
  local d
  for d in "$D1" "$D2"; do
    [ -n "$d" ] || continue
    pvremove -f "$d" >/dev/null 2>&1 || true
    wipefs -a "$d" >/dev/null 2>&1 || true
  done
  echo "-- teardown 后写后观察 --"
  P="$(pvs_json 2>&1)"; V="$(vgs_json 2>&1)"; L="$(lvs_json 2>&1)"
  if printf '%s\n' "$P" | grep -q 'pv_uuid'; then echo "  残留 PV(逐字): "; printf '%s\n' "$P"; fi
  if printf '%s\n' "$V" | grep -q 'vg_uuid'; then echo "  残留 VG: vg0"; fi
  for d in "$D1" "$D2"; do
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

# ---------------- 腿1:前置与诚实空集 ----------------
leg_begin "腿1 前置与诚实空集(lvm 在册/范围闸/初始三报告)"
run "lvm2 在册(版本逐字)" 0 lvm version
D1="$(disk_by_id 1 || true)"
D2="$(disk_by_id 2 || true)"
printf '    D1=%s\n    D2=%s\n' "$D1" "$D2"
if [ -n "$D1" ] && [ -n "$D2" ]; then
  ok "两块数据盘 by-id 发现"
else
  no "数据盘 by-id 发现不全"
  SCOPE_OK=0
fi
[ -n "$D1" ] && scope_gate "$D1"
[ -n "$D2" ] && scope_gate "$D2"
echo "-- pvs(初始,逐字) --"
P0="$(pvs_json 2>&1)"; printf '%s\n' "$P0"
honest_empty "$P0" pv "pvs 初始"
echo "-- vgs(初始,逐字) --"
V0="$(vgs_json 2>&1)"; printf '%s\n' "$V0"
honest_empty "$V0" vg "vgs 初始"
echo "-- lvs(初始,逐字) --"
L0="$(lvs_json 2>&1)"; printf '%s\n' "$L0"
honest_empty "$L0" lv "lvs 初始"
leg_end "LEG1_RESULT:"

if [ "$SCOPE_OK" != "1" ]; then
  echo
  echo "范围闸未通过 — 破坏性腿(2~5)全部不执行(fail closed)"
  echo "LEG2_RESULT: FAIL(范围闸未通过)"
  echo "LEG3_RESULT: FAIL(范围闸未通过)"
  echo "LEG4_RESULT: FAIL(范围闸未通过)"
  echo "LEG5_RESULT: FAIL(范围闸未通过)"
  exit 0
fi

# ---------------- 腿2:创建竖切 PV×2 + VG + 线性 LV ----------------
leg_begin "腿2 创建竖切(pvcreate/vgcreate/lvcreate=doc.go 承诺动词)"
run "pvcreate 两盘" 0 pvcreate "$D1" "$D2"
echo "-- pvs(逐字;形态=testdata/pvs.json) --"
P="$(pvs_json 2>&1)"; printf '%s\n' "$P"
if [ "$(printf '%s\n' "$P" | grep -c '"pv_name"')" = "2" ]; then
  ok "PV 条目 ×2"
else
  no "PV 条目数非 2"
fi
if has '"pv_uuid":"[A-Za-z0-9]{6}(-[A-Za-z0-9]{4}){5}-[A-Za-z0-9]{6}"' "$P"; then
  ok "pv_uuid 形态在案(6-4-4-4-4-4-6 段)"
else
  no "pv_uuid 形态不符"
fi
# attr 词是状态/版本相关位串,不是常量(2026-10-07 nas-b Debian LVM 实跑
# 钉死的变体,逐字报告存 providers/lvm/testdata/lvm-vm-attr-drift.txt):
#   pv_attr 创建后入组前 = "---"(入组后 = "a--",= Arch golden);
#   vg_attr Debian 渲染 6 位 "wz--n-"(Arch 2.03.43 = 7 位 "wz--n--");
#   lv_attr lvcreate 刚激活瞬间带 open 位 "-wi-ao----"(卸载后 = "-wi-a-----",
#   腿4 实证)。产品解析面 Attr 逐字透传不断言(封存即契约)。
if has '"pv_attr":"---"' "$P" && has '"pv_fmt":"lvm2"' "$P"; then
  ok "pv_attr \"---\"(创建后/入组前)/pv_fmt \"lvm2\" 在案(入组后 a-- 见 pvs.json)"
else
  no "pv_attr/pv_fmt 形态不符"
fi
if has '"pv_size":"[0-9]+B"' "$P" && has '"dev_size":"[0-9]+B"' "$P"; then
  ok "尺寸 B 后缀形态(--units b,解析契约一半)"
else
  no "尺寸 B 后缀形态不符"
fi
run "vgcreate vg0" 0 vgcreate vg0 "$D1" "$D2"
echo "-- vgs(逐字;形态=testdata/vgs.json) --"
V="$(vgs_json 2>&1)"; printf '%s\n' "$V"
if has '"vg_name":"vg0"' "$V" && has '"pv_count":"2"' "$V" && has '"lv_count":"0"' "$V" && has '"vg_attr":"wz--n-"' "$V"; then
  ok "vg_name/pv_count/lv_count/vg_attr 在案(wz--n- 前缀;Arch 7 位 wz--n-- 见 vgs.json)"
else
  no "vgs 形态不符"
fi
# lvcreate 同名重建的真残留签名 abort(2026-10-07 nas-b 实跑钉死,逐字形态
# lvm-vertical-20261007-171412/174235.log + od 取证):上一轮 leg3 的
# mkfs.ext4 写在 LV 起始(D1 1MiB+1080,魔数 53 ef)的签名,pvremove 与
# wipefs -a 均不清理(libblkid 整盘探测不报 1MiB 对齐偏移的 ext4——
# wipefs 空输出 rc=0 的空洞成功);下一轮同名重建时 lvcreate 的零化前
# 签名探测命中真残留 → 交互问询(非 tty 落 [n],-W y 亦绕不开)→
# abort rc=5,LV 未建出(lvs 观察缺席)。恢复:settle 后以 -Zn 重发一次
# (跳过零化/签名探测路径;容器腿钉死的同形工作姿势,providers/lvm/
# doc.go;-Zn 之后 leg3 立即 mkfs 覆盖起始内容,leg4 拆卸,无残留依赖)。
# 产品效应面不加 -Zn:rc=5 折叠 DEPENDENCY_BLOCKED 诚实拒绝,重发是
# 调用方显式再派发。不是盲重试:重发前先 lvs 确认无 LV(纪律 4/6)。
udevadm settle 2>/dev/null || true
LVOUT="$(lvcreate --type linear -L 1G -n data vg0 2>&1)"; LVRC=$?
printf '%s\n' "$LVOUT"
if [ "$LVRC" -eq 0 ]; then
  ok "lvcreate --type linear -L 1G -n data vg0(LVM_LINEAR 布局) (rc=0)"
elif [ "$LVRC" -eq 5 ] && printf '%s\n' "$LVOUT" | grep -q "Failed to wipe start of new LV" \
     && ! lvs_json | grep -q '"lv_name"'; then
  note "lvcreate 签名探测命中上轮 mkfs 残留(ext4@1080,wipefs 不报)rc=5 abort;观察 LV 缺席后以 -Zn 重发一次"
  udevadm settle 2>/dev/null || true; sleep 3
  run "lvcreate -Zn 重发(容器钉死形态,跳过零化/签名探测路径)" 0 lvcreate -Zn --type linear -L 1G -n data vg0
else
  no "lvcreate --type linear -L 1G -n data vg0 (rc=$LVRC != 0)"
fi
echo "-- lvs(逐字;形态=testdata/lvs.json 线性 LV) --"
L="$(lvs_json 2>&1)"; printf '%s\n' "$L"
if has '"lv_name":"data"' "$L" && has '"vg_name":"vg0"' "$L"; then
  ok "lv/vg 名在案"
else
  no "lv/vg 名不符"
fi
if has '"lv_attr":"-wi-a' "$L" || has '"lv_attr":"-wi-ao' "$L"; then
  ok "lv_attr 活动位形态在案(-wi-a-…;刚激活瞬间 open 位 -wi-ao-… 变体在案)"
else
  no "lv_attr 形态不符"
fi
if has '"lv_layout":"linear"' "$L" && has '"segtype":"linear"' "$L"; then
  ok "lv_layout/segtype \"linear\"(=lvs.json)"
else
  no "lv_layout/segtype 形态不符"
fi
if has '"lv_path":"/dev/vg0/data"' "$L" && has '"lv_dm_path":"/dev/mapper/vg0-data"' "$L"; then
  ok "lv_path/lv_dm_path 在案(=lvs.json)"
else
  no "lv_path/lv_dm_path 形态不符"
fi
if has '"lv_size":"1073741824B"' "$L"; then ok "lv_size 1073741824B(1G,B 后缀)"; else no "lv_size 形态不符"; fi
leg_end "LEG2_RESULT:"

# ---------------- 腿3:udev 聚合身份闭环 + 写入读回 ----------------
leg_begin "腿3 udev 聚合设备 fs 身份闭环 + 写入读回(doc.go:裁决依赖 udev 宿主)"
run "mkfs.ext4 /dev/vg0/data" 0 mkfs.ext4 -F /dev/vg0/data
udevadm settle
echo "-- lsblk(udev 闭环:LV 节点带 fstype/uuid;容器无 udev 缺席形态的宿主对照) --"
f="$(lsblk -no FSTYPE /dev/vg0/data 2>/dev/null)"
u="$(lsblk -no UUID /dev/vg0/data 2>/dev/null)"
printf '    /dev/vg0/data: fstype=%s uuid=%s\n' "$f" "$u"
if [ "$f" = "ext4" ] && [ -n "$u" ]; then
  ok "聚合设备 fs 身份在册(fstype=ext4+uuid;写后必观察的裁决依据)"
else
  no "LV 节点 fs 身份缺席"
fi
mkdir -p "$MP"
run "挂载 LV" 0 mount /dev/vg0/data "$MP"
write_through "写入" "$MP/evidence.txt" "naslo-lvm-linear-evidence"
expect_stdout "回读逐字一致" "naslo-lvm-linear-evidence" cat "$MP/evidence.txt"
run "umount" 0 umount "$MP"
leg_end "LEG3_RESULT:"

# ---------------- 腿4:扩容与拆卸维护 ----------------
leg_begin "腿4 扩容与拆卸维护(lvextend/移除链=维护承诺,账实一致)"
run "lvextend -L 2G /dev/vg0/data" 0 lvextend -L 2G /dev/vg0/data
L2="$(lvs_json 2>&1)"
printf '%s\n' "$L2"
if has '"lv_size":"2147483648B"' "$L2"; then
  ok "lv_size 写后必观察 = 2147483648B(2G)"
else
  no "lvextend 后 lv_size 不符"
fi
run "lvremove vg0/data" 0 lvremove -f vg0/data
run "vgremove vg0" 0 vgremove vg0
run "pvremove D1" 0 pvremove -f "$D1"
run "pvremove D2" 0 pvremove -f "$D2"
P3="$(pvs_json 2>&1)"; V3="$(vgs_json 2>&1)"; L3="$(lvs_json 2>&1)"
honest_empty "$P3" pv "pvs 拆卸后"
honest_empty "$V3" vg "vgs 拆卸后"
honest_empty "$L3" lv "lvs 拆卸后"
run "wipefs D1(复核裸)" 0 wipefs -a "$D1"
run "wipefs D2(复核裸)" 0 wipefs -a "$D2"
leg_end "LEG4_RESULT:"

# ---------------- 腿5(可选):镜像 LV 语义竖切 ----------------
if [ "${MIRROR_ACK:-0}" != "1" ]; then
  echo "LEG5_RESULT: SKIPPED(NASLO_LVM_MIRROR_ACK≠1,不计入总判词)"
else
leg_begin "腿5(可选)镜像 LV 语义竖切(解析样本归 VM 的承诺;只钉形态,不出布局)"
  run "modprobe dm_mirror(容器腿缺席模块,实机应可用)" 0 modprobe dm_mirror
  run "重建 PV×2" 0 pvcreate "$D1" "$D2"
  run "重建 vg0" 0 vgcreate vg0 "$D1" "$D2"
  run "lvcreate --type mirror -m1 -L 256M -n mir vg0" 0 lvcreate --type mirror -m1 -L 256M -n mir vg0
  LM="$(lvs_json 2>&1)"
  echo "-- lvs(mirror,逐字;lv_layout/segtype 逐字在案即本腿产物) --"
  printf '%s\n' "$LM"
  if has '"segtype":"mirror"' "$LM"; then
    ok "segtype \"mirror\" 形态在案(实机钉死供后续布局裁决;本轮 planner 不出 LVM 保护布局)"
  else
    no "segtype 非 mirror"
  fi
  if has '"lv_layout":"mirror' "$LM"; then
    ok "lv_layout 以 mirror 开头(形态逐字存档)"
  else
    no "lv_layout 形态不符"
  fi
  run "lvremove mir" 0 lvremove -f vg0/mir
  run "vgremove vg0" 0 vgremove vg0
  run "pvremove D1" 0 pvremove -f "$D1"
  run "pvremove D2" 0 pvremove -f "$D2"
  run "wipefs D1" 0 wipefs -a "$D1"
  run "wipefs D2" 0 wipefs -a "$D2"
leg_end "LEG5_RESULT:"
fi

echo
echo "remote summary: ok=$PASS fail=$FAIL"
exit 0
REMOTE_PAYLOAD_EOF
} > "$remote_script"

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
scp "${SSH_OPTS[@]}" "$remote_script" "$remote:/tmp/naslo-lvm-remote.sh"

echo "-- run: sudo bash /tmp/naslo-lvm-remote.sh --"
set +e
./vm exec "$node" "sudo bash /tmp/naslo-lvm-remote.sh" 2>&1 | tee "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "rm -f /tmp/naslo-lvm-remote.sh"

# 判词:逐字 grep LEGn_RESULT(必判清单;腿5 默认 SKIP 不计入总判词)。
verdict=PASS
declare -a legs=(
  "LEG1_RESULT:|腿1 前置与诚实空集(lvm 在册/范围闸/初始三报告)"
  "LEG2_RESULT:|腿2 创建竖切(pvcreate/vgcreate/lvcreate + 冻结 argv 报告形态)"
  "LEG3_RESULT:|腿3 udev 聚合设备 fs 身份闭环 + 写入读回"
  "LEG4_RESULT:|腿4 扩容与拆卸维护(lvextend/移除链)"
)
for leg in "${legs[@]}"; do
  name="${leg%%|*}"; label="${leg#*|}"
  if grep -q -- "^${name} PASS$" "$log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  %s: %s\n' "$label" "$s"
done
if [ "$mirror_ack" = "1" ]; then
  if grep -q -- "^LEG5_RESULT: PASS$" "$log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  腿5(可选)镜像 LV 语义竖切: %s\n' "$s"
else
  echo "  腿5(可选): SKIP — NASLO_LVM_MIRROR_ACK≠1,不计入总判词"
fi
if [ "$run_rc" -ne 0 ]; then
  verdict=FAIL
  echo "  节点内载荷退出码 $run_rc != 0 — 总判词按 FAIL"
fi

echo "log: $log"
echo "payload(逐字存档): $remote_script"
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
