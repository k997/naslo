#!/usr/bin/env bash
# redundant-vertical.sh — naslo-hsw ④ 冗余空间创建「生产装配路径」VM 场景
# (nasd 真装配 + API 驱动;效应面证据 3f60e18 已由 mdadm-vertical.sh 等四个
#  Provider 直呼场景钉死,本场景不重复直呼——本场景验的是 API→域编排→
#  redundantEffectRouter→真 mdadm 效应→写后必观察→台账/挂载/fstab 结算的
#  生产全链,即 storage_wiring.go 装配在真机上的行为)。
#
# ⚠ 执行需用户指令 + 破坏性门:本场景对节点数据盘(NASDISK1/2)经产品链
#   执行 mdadm --create(聚合效应)、拆卸腿 zero-superblock/wipefs,并经
#   nas-helper 真实编辑 /etc/fstab 与挂载。按 tests/vm/AGENTS.md 红线,
#   NASLO_STORAGE_ACK=1 放行(缺省 exit 2,不触任何节点)。
#
# 生产路径事实(诚实边界,逐字披露):
#   - 被测 nasd 是 HEAD(3b79413 起)git archive 快照的 CGO_ENABLED=0 静态
#     构建,以 root 身份在节点 /tmp 运行(独立端口/数据目录,不碰
#     nasd.service);mdadm 聚合效应在 nasd 进程内以运行身份 exec——root 身份
#     是效应可执行的场景世界事实。生产 systemd 单元今日 User=naslo,该身份
#     下 mdadm 聚合为 typed DEPENDENCY_BLOCKED 的确定性拒绝(mdadm doc.go
#     实测);「mdadm 特权腿归 helper 动作族」是已登记的后续工作,不是本票
#     写集。效应面在特权身份下的词形证据出处 = 3f60e18(23 份 testdata +
#     VM 闭环),本场景的 nasd=root 与其同一特权世界。
#   - nas-helper 用 HEAD 构建、场景自管生命周期:启动前 systemctl stop
#     系统 nas-helper.service(其 -allow-uid 999 不含 uid 0,而 helper 对
#     uid 0 无任何特殊地位,peercred 默认拒——本场景 nasd=root 必须配
#     -allow-uid 0),socket 路径 /run/naslo/helper.sock 是 nasd 装配硬编码,
#     不可改;结束恢复系统单元(含 -allow-uid 999 兼容窗:HEAD helper 以
#     `-allow-uid 0 -allow-uid 999` 并行服务两个调用方,系统 nasd 全程不受
#     影响)。helper-socket-vertical.sh 先例证明 stop/start 循环权限归位。
#
# 腿清单(单后端 mdadm RAID1;判词逐字 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与范围闸:HEAD sha 在案、nasd/nas-helper 传输 sha256 比对、
#       mdadm 在册、/proc/mdstat 初始无场景阵列、三数据盘 NASDISK1/2/3
#       裸盘(serial=NASDISK* 范围闸,同 mdadm-vertical.sh);
#   腿2 真装配上线+首装:HEAD nas-helper(allow-uid 0,999 兼容窗)接管
#       socket → HEAD nasd serve(127.0.0.1:18090,/tmp 数据目录)→
#       /healthz 200 → principals.json 带外 token(0600,不进日志)→
#       POST /api/v1/setup/bootstrap 200 + 会话/CSRF 双 cookie 签发;
#   腿3 成员子集提交走真实 API(naslo-m3f9,naslo-usc6 的生产链竖切):
#       capabilities 声明位先经方案面观察(创建前 plan
#       SINGLE_DISK_PROTECTION 出 MDADM_ARRAY/BTRFS_FS,与产品 UI 同序)
#       → 方案钉扎集逐字提取(MDADM_RAID1 与 BTRFS_RAID1 方案的
#       memberDeviceRefs 归一化后 == 可用盘池全集 {NASDISK1,2,3})→
#       提交钉扎集真子集 {NASDISK1,2}:POST
#       /api/v1/storage/spaces/create-redundant
#       (MDADM_RAID1 × 2/3,fsType ext4)→ 200;收据核算 = members 归一化
#       后逐成员等于提交子集(不是方案全集)+ backend=mdadm +
#       backendIdentity=ARRAY UUID 冒号十六进制 + deviceRef=/dev/mdN +
#       mountState=APPLIED + fsUuid + fstabBackupPath 逐字在案;
#   腿4 写后必观察(域编排的观察半边在真机上复核,独立读回不取信 API
#       回执):mdadm --detail 读回 ARRAY UUID == 收据 backendIdentity、
#       成员表逐行归一化 == 提交子集(未选盘不在阵列)、双成员 active
#       sync;未选盘零效应(NASDISK3 盘面无签名无分区);聚合设备挂载
#       在册(mountpoint)+ fstab 行在册;GET spaces 列表/单空间在册;
#       创建后同一目标 plan 诚实空集(提交子集已被阵列消费,目标仍支持)。
#   腿5 负向一臂:POST create-redundant layout=MERGERFS_AGGREGATE(带分支
#       成员)→ typed UNSUPPORTED(422,code 逐字)——诚实空缺在真装配上
#       可观察;台账零变化(空间的行数不变);
#   腿6 拆卸复原+零残留复核:SIGTERM nasd 优雅退出 → umount → fstab 自
#       备份复原 → mdadm --stop/--zero-superblock/wipefs(三盘)→ HEAD
#       helper 退场 → 系统 nas-helper.service 恢复 active → 逐项零残留
#       (/proc/mdstat、盘面签名、fstab、端口、/tmp 运行件)+ nasd.service
#       全程未受影响。
#
# 子集腿诚实边界(逐字披露,naslo-m3f9):
#   - 本场景一次运行只承载一次破坏性创建:空白盘闸消费台账最新完整观察,
#     场景外动作(手工 wipe)不被台账观察,中途拆卸后二次创建必被闸如实
#     拒——子集效应腿在本场景以 mdadm(场景后端)执行真实效应链;btrfs
#     的成员子集效应面由域单测与 btrfs-vertical.sh(Provider 直呼)钉,
#     本腿钉的是「两后端方案钉扎集 == 可用盘池全集 + 提交真子集 + 收据
#     核算 + 未选盘零效应」的生产全链事实。
#   - 成员词形比对一律 readlink -f 归一化到 /dev/sdX 再作集合相等,不
#     依赖 by-id 词形巧合;判词证据逐字在案。
#
# 凭证纪律:管理员口令节点侧随机生成,只存在于 root-only body 文件与
#   argon2id 库,不进日志、不回传宿主、不入 git(AGENTS.md custody 纪律;
#   场景先例 ftpsftp-vertical 同 posture)。bootstrap token 一次性、15 分钟
#   窗,消费后即烧,不进日志。
#
# 判词:宿主侧仅按日志逐字 grep LEGn_RESULT(不转述),总判词
#   VERDICT: PASS/FAIL;载荷与日志逐字存档 tests/vm/build/。
#
# 红线:不调用 reset*/crash/FORCE=1 image-build;lab 电源态照
#   ftpsftp/mdadm-vertical 先例——发现关机则 own up/down 周期,发现运行中
#   则退出时不改电源态。唯一被授权的服务触碰 = nas-helper.service 的
#   stop→(HEAD helper 接管)→start 复原(见上,复原失败按 FAIL 判)。
#
# 预计时长:lab 已运行约 3~8 分钟(RAID1 初始 resync 与域重观察窗口为主)。
#
# 用法:NASLO_STORAGE_ACK=1 tests/vm/scenarios/redundant-vertical.sh [nas-a]
set -euo pipefail

# ── naslo-mht4 阶段 2 语义注记(不粉饰)────────────────────────────
# │ 场景: redundant-vertical.sh — 冗余创建链(btrfs RAID1/mdadm/LVM/zfs mirror)产品级真机竖切
# │
# │ 被测面(冗余创建链经生产进程驱动 helper storage.agg 特权通道)在两进程形态(naslo-mht4)无生产归属:managercore face_storage.go 文件头钉明销毁/冗余/zfs 族诚实缺席(第二批链动词待落地)
# │ Provider 竖切(宿主层)仍在库;产品级真机腿待链动词挂载后重设计——语义级问题,留注记不粉饰
# │ 处置:静态注记 + 拒绝执行(exit 2)。bash -n 通过;实跑待语义级重设计
# │   落地后解除本守卫(本守卫即登记面,不是静默跳过)。
# └─ REDUNDANT 链两进程缺席(managercore face_storage 文件头);naslo-mht4
echo "SKIP(naslo-mht4 阶段 2): redundant-vertical.sh — 两进程形态下被测面无生产归属,详见脚本头语义注记"
echo "  证据: REDUNDANT 链两进程缺席(managercore face_storage 文件头);naslo-mht4"
exit 2


here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/redundant-vertical-$ts"
log="$vm_dir/build/redundant-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario redundant-vertical (naslo-hsw ④ 生产装配路径), node: $node, ts: $ts =="

# 破坏性门(红线;同 mdadm-vertical.sh):执行需用户指令显式放行。
if [ "${NASLO_STORAGE_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含数据盘破坏性腿(经产品链 mdadm --create;拆卸腿 zero-superblock/wipefs)与真实 fstab/挂载效应。"
  echo "        覆盖面: 节点 ${node} 数据盘 NASDISK1/2(8G 裸盘,经产品链创建)+ /etc/fstab 一行(自备份复原);NASDISK3 为未选盘,全程只读观察。"
  echo "        按 tests/vm/AGENTS.md 红线,执行需用户指令:NASLO_STORAGE_ACK=1 重新运行。"
  echo "        放行也不改变载荷范围闸:仅 serial=NASDISK* 且当前裸盘可触,不符即拒绝。"
  exit 2
fi

for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

head_rev="$(cd "$repo" && git rev-parse HEAD)"
echo "head: $head_rev(git archive 快照构建;快照隔离并行在途改动)"

# ── lab 电源态(ftpsftp/mdadm-vertical 先例:运行中则不动电源)──────────
was_down=0
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi
if [ "$was_down" -eq 1 ]; then
  ./vm up || { echo "./vm up 被拒(内存预飞/golden 缺失等)— 不绕过,场景留给资源可用时再跑"; exit 2; }
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity(证据轮开头身份登记)--"
./vm identity "$node" || true

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
r() { ./vm exec "$node" "$@"; }

# ── 构建:HEAD 快照 → 静态 nasd + nas-helper ─────────────────────────────
# OVERLAY 清空(naslo-m3f9 轮核对:历次在途修复——redundantFormatEffect、
# 聚合器候选、成员查重等——均已落 HEAD,逐字见 git log;快照回归纯 HEAD,
# 不再携带在途覆盖)。
OVERLAY=()

echo "build: git archive HEAD 快照 → CGO_ENABLED=0 nasd/nas-helper"
snapshot="$build/src-head"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
if [ "${#OVERLAY[@]}" -gt 0 ]; then
  echo "build: HEAD 快照 + 本票在途覆盖(逐字;落账后清空回归纯 HEAD):"
  for f in "${OVERLAY[@]}"; do
    cp -f "$repo/$f" "$snapshot/$f"
    echo "  overlay: $f"
  done
fi
( cd "$snapshot" \
  && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$build/nasd" ./cmd/nasd \
  && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$build/nas-helper" ./cmd/nas-helper ) \
  || { echo "构建失败,停"; exit 2; }
nasd_sha="$(sha256sum "$build/nasd" | awk '{print $1}')"
helper_sha="$(sha256sum "$build/nas-helper" | awk '{print $1}')"
echo "build: nasd sha256=$nasd_sha"
echo "build: nas-helper sha256=$helper_sha"
cp -f "$0" "$build/redundant-vertical.sh.archive"

# ── 上节点 ────────────────────────────────────────────────────────────────
r 'rm -rf /tmp/naslo-redundant && mkdir -p /tmp/naslo-redundant'
scp -q "${SSH_OPTS[@]}" "$build/nasd" "$remote:/tmp/naslo-redundant/nasd"
scp -q "${SSH_OPTS[@]}" "$build/nas-helper" "$remote:/tmp/naslo-redundant/nas-helper"
r 'chmod 755 /tmp/naslo-redundant/nasd /tmp/naslo-redundant/nas-helper'

# 载荷生成:宿主只注入 HEAD sha 一行,其余逐字为载荷本体。
remote_script="$build/redundant-remote-$ts.sh"
{
  echo "HEAD_REV='${head_rev}'"
  echo "NASD_SHA='${nasd_sha}'"
  echo "HELPER_SHA='${helper_sha}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-hsw ④ 生产装配路径腿 — 节点内载荷(由 redundant-vertical.sh 生成,root 执行)----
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
has(){ printf '%s\n' "$2" | grep -qE -- "$1"; }
leg_begin(){ LEG_BASE=$FAIL; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }
wait_for(){ local d="$1" t="$2"; shift 2
  local a="$SECONDS"
  while :; do
    if "$@" >/dev/null 2>&1; then ok "$d($((SECONDS-a))s 内达成)"; return 0; fi
    if [ "$((SECONDS-a))" -ge "$t" ]; then no "$d(${t}s 内未达成)"; return 0; fi
    sleep 2
  done; }

BIN=/tmp/naslo-redundant
DATA=/tmp/naslo-redundant-data
PORT=18090
BASE="http://127.0.0.1:$PORT"
# 挂载点在产品空间挂载根内(naslo-fe1p:创建面挂载点钉根,
# DefaultSpacesMountRoot=/srv/spaces,mountpersist.go;disk-init-vertical.sh
# 先例同词形。20261013-095159 轮逐字证伪 /mnt 词形被产品创建面 typed
# SCHEMA_INVALID 拒:「mount point "/mnt/naslo-redundant" must stay strictly
# inside the spaces mount root /srv/spaces」——场景词形随产品契约更新)。
MP=/srv/spaces/naslo-redundant
JAR=/tmp/naslo-redundant/cookies.jar
NASD_PID=""; HELPER_PID=""
FSTAB_BAK=""
SPACE_COUNT_BEFORE=""
SCOPE_OK=1

disk_by_id(){ local n="$1" p
  p="/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK$n"
  if [ -e "$p" ]; then printf '%s\n' "$p"; return 0; fi
  for p in /dev/disk/by-id/scsi-*NASDISK"$n"; do
    if [ -e "$p" ]; then note "by-id 形态与预期不同: $p(逐字在案,按实际引用继续)"; printf '%s\n' "$p"; return 0; fi
  done
  return 1; }

# api <method> <path> <bodyfile|->:带会话/CSRF 门的产品请求(csrf 回显同
# web 客户端 buildRequest 姿势;GET 不带 body;-c 持罐:bootstrap 签发的
# 双 cookie 由同一 curl 落罐)。输出逐字,状态码存 RC,typed 码存 API_CODE。
api(){ local m="$1" p="$2" bf="$3"
  local csrf="" args=(-sS --max-time 120 -X "$m" -c "$JAR" -b "$JAR")
  if [ "$m" != GET ] && [ -f "$JAR" ]; then
    csrf="$(awk '$6=="naslo_csrf"{print $7}' "$JAR" | tail -1)"
    [ -n "$csrf" ] && args+=(-H "X-CSRF-Token: $csrf")
  fi
  if [ "$bf" != "-" ]; then args+=(-H "Content-Type: application/json" --data-binary @"$bf"); fi
  API_OUT="$(curl "${args[@]}" "$BASE$p" 2>&1)"; API_RC=$?
  API_CODE="$(printf '%s' "$API_OUT" | grep -o '"code":"[A-Z_]*"' | head -1 | cut -d'"' -f4)"
  return 0; }

# stop_scenario_arrays 停掉 /proc/mdstat 在册的全部 md 阵列(范围闸已证
# 进入时零阵列——退出时在册的阵列只能是本场景产品链落下的效应;腿3 中途
# 拒绝时收据缺席,摘要循环兜这个缺口)。
stop_scenario_arrays(){ local m
  for m in $(awk '/^md[0-9]+ :/{print $1}' /proc/mdstat 2>/dev/null); do
    mdadm --stop "/dev/$m" >/dev/null 2>&1 || true
  done; }

# norm_list 是成员词形归一化(naslo-m3f9):by-id/by-path 逐行 readlink -f
# 到内核名(/dev/sdX)后排序——集合比对不依赖 by-id 词形巧合,未解析的
# 引用按原词保留(判词证据逐字在案,不静默吞)。read 习语带 || [ -n ]:
# tr/$() 产物的末行无换行符,裸 while-read 会静默丢掉最后一员
# (20261013-100241 轮逐字证伪:RCPT_SET 只剩首成员)。
norm_list(){ while IFS= read -r r || [ -n "$r" ]; do
  [ -n "$r" ] || continue
  rl="$(readlink -f "$r" 2>/dev/null || printf '%s' "$r")"
  printf '%s\n' "$rl"
done | sort; }

# refs_from_plan <layout>:最近一次 plan 应答里该布局方案的
# memberDeviceRefs(逐行;方案钉扎集的 wire 词形)。
refs_from_plan(){ printf '%s' "$API_OUT" | python3 -c '
import json, sys
want = sys.argv[1]
d = json.load(sys.stdin)
for o in d.get("options", []):
    if o.get("layout") == want:
        for r in o.get("memberDeviceRefs", []):
            print(r)
        break
' "$1"; }

# shellcheck disable=SC2329  # trap cleanup EXIT 回调,shellcheck 看不见间接调用
cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  [ -n "$NASD_PID" ] && kill -TERM "$NASD_PID" 2>/dev/null && wait "$NASD_PID" 2>/dev/null || true
  mountpoint -q "$MP" 2>/dev/null && umount "$MP" 2>/dev/null || true
  rmdir --ignore-fail-on-non-empty "$MP" 2>/dev/null || true
  if [ -n "$FSTAB_BAK" ] && [ -f "$FSTAB_BAK" ]; then
    cp -f "$FSTAB_BAK" /etc/fstab 2>/dev/null || true
  fi
  stop_scenario_arrays
  for d in "$D1" "$D2" "$D3"; do
    [ -n "$d" ] || continue
    mdadm --zero-superblock "$d" >/dev/null 2>&1 || true
    wipefs -a "$d" >/dev/null 2>&1 || true
  done
  [ -n "$HELPER_PID" ] && kill -TERM "$HELPER_PID" 2>/dev/null && wait "$HELPER_PID" 2>/dev/null || true
  systemctl start nas-helper.service >/dev/null 2>&1 || true
  rm -rf "$DATA"
  echo "-- teardown 后零残留复核(逐字) --"
  echo "-- /proc/mdstat --"; cat /proc/mdstat 2>/dev/null || true
  for d in "$D1" "$D2" "$D3"; do
    [ -n "$d" ] || continue
    echo "  $d fstype=[$(lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')]"
  done
  echo "  fstab-naslo-rows=[$(grep -c "$MP" /etc/fstab 2>/dev/null || true)]"
  echo "  helper=$(systemctl is-active nas-helper.service 2>/dev/null || true)"
  echo "  system-nasd=$(systemctl is-active nasd.service 2>/dev/null || true)"
  echo "  port-listen=[$(ss -ltn 2>/dev/null | grep -c ":$PORT" || true)]"
  echo "TEARDOWN_DONE"
  return 0; }
trap cleanup EXIT

D1=""; D2=""; D3=""
D1="$(disk_by_id 1 || true)"
D2="$(disk_by_id 2 || true)"
D3="$(disk_by_id 3 || true)"

# ---------------- 腿1:前置与范围闸 ----------------
leg_begin "腿1 前置与范围闸(HEAD sha/传输 sha256/mdadm 在册/mdstat 无阵列/裸盘)"
run "HEAD 逐字在案" 0 printf '%s\n' "$HEAD_REV"
node_nasd_sha="$(sha256sum "$BIN/nasd" | awk '{print $1}')"
node_helper_sha="$(sha256sum "$BIN/nas-helper" | awk '{print $1}')"
printf '    nasd      host=%s node=%s\n' "$NASD_SHA" "$node_nasd_sha"
printf '    nas-helper host=%s node=%s\n' "$HELPER_SHA" "$node_helper_sha"
if [ "$node_nasd_sha" = "$NASD_SHA" ] && [ "$node_helper_sha" = "$HELPER_SHA" ]; then
  ok "传输 sha256 与宿主构建件一致"
else
  no "传输损坏:节点二进制 sha 与宿主不符"
  SCOPE_OK=0
fi
run "mdadm 在册(版本逐字)" 0 mdadm --version
echo "-- /proc/mdstat(初始,逐字) --"
cat /proc/mdstat
if has '^md[0-9]+ :' "$(cat /proc/mdstat)"; then
  no "初始已有 MD 阵列(golden 初始态应为无;是否 ./vm reset storage 由用户指令决定)"
  SCOPE_OK=0
else
  ok "初始无 MD 阵列"
fi
printf '    D1=%s\n    D2=%s\n    D3=%s\n' "$D1" "$D2" "$D3"
if [ -n "$D1" ] && [ -n "$D2" ] && [ -n "$D3" ]; then
  ok "三数据盘 by-id 发现(NASDISK1/2/3;子集腿的可用盘池)"
else
  no "数据盘 by-id 发现不全(子集腿需要三盘池)"; SCOPE_OK=0
fi
for d in "$D1" "$D2" "$D3"; do
  [ -n "$d" ] || continue
  case "$d" in
    /dev/disk/by-id/scsi-*NASDISK*) ok "范围闸: $d 属 serial=NASDISK* 数据盘" ;;
    *) no "范围闸拒绝: '$d' 非 NASDISK* 数据盘"; SCOPE_OK=0 ;;
  esac
  sig="$(lsblk -no FSTYPE,MOUNTPOINT "$d" 2>/dev/null | tr -d '[:space:]')"
  if [ -n "$sig" ]; then
    no "范围闸拒绝: $d 已有签名/挂载(是否 ./vm reset storage 由用户指令决定,本脚本不代跑)"; SCOPE_OK=0
  else
    ok "范围闸: $d 裸盘(无签名/未挂载)"
  fi
done
SYSTEM_HELPER_WAS_ACTIVE="$(systemctl is-active nas-helper.service 2>/dev/null || true)"
note "系统 nas-helper.service 进入时状态: $SYSTEM_HELPER_WAS_ACTIVE(退出时复原)"
SYSTEM_NASD_WAS_ACTIVE="$(systemctl is-active nasd.service 2>/dev/null || true)"
note "系统 nasd.service 进入时状态: $SYSTEM_NASD_WAS_ACTIVE(全程只读观察,退出按发现态复核)"
leg_end "LEG1_RESULT:"

if [ "$SCOPE_OK" != "1" ]; then
  echo
  echo "范围闸未通过 — 生产路径腿(2~5)全部不执行(fail closed)"
  echo "LEG2_RESULT: FAIL(范围闸未通过)"
  echo "LEG3_RESULT: FAIL(范围闸未通过)"
  echo "LEG4_RESULT: FAIL(范围闸未通过)"
  echo "LEG5_RESULT: FAIL(范围闸未通过)"
  exit 0
fi

# ---------------- 腿2:真装配上线 + 首装(bootstrap+会话) ----------------
leg_begin "腿2 HEAD nas-helper 接管 socket + HEAD nasd 真装配上线 + bootstrap/会话"
systemctl stop nas-helper.service >/dev/null 2>&1 || true
HELPER_STATE="$(systemctl is-active nas-helper.service 2>/dev/null || true)"
if [ "$HELPER_STATE" != "active" ]; then
  ok "系统 nas-helper 已停(socket 让位)[$HELPER_STATE]"
else
  no "系统 nas-helper 仍在运行,socket 未让位"
fi
nohup "$BIN/nas-helper" -socket /run/naslo/helper.sock -allow-uid 0 -allow-uid 999 -fstab-root /etc \
  >/tmp/naslo-redundant/helper.log 2>&1 &
HELPER_PID=$!
wait_for "HEAD nas-helper socket 在册" 20 bash -c '[ -S /run/naslo/helper.sock ]'
echo "-- nas-helper boot log(逐字) --"; cat /tmp/naslo-redundant/helper.log
nohup "$BIN/nasd" serve -addr "127.0.0.1:$PORT" -data-dir "$DATA" \
  >/tmp/naslo-redundant/nasd.log 2>&1 &
NASD_PID=$!
wait_for "HEAD nasd /healthz 200" 30 bash -c "curl -sS -o /dev/null -w '%{http_code}' '$BASE/healthz' | grep -q 200"
echo "-- nasd boot log(逐字) --"; cat /tmp/naslo-redundant/nasd.log
wait_for "principals.json 在册(缩进 JSON;token 字段带空格冒号)" 15 bash -c "[ -s '$DATA/principals.json' ]"
TOKEN="$(python3 -c "import json;print(json.load(open('$DATA/principals.json'))['principals'][0]['token'])")"
if [ -n "$TOKEN" ]; then ok "带外 bootstrap token 在册(0600 窗口文件;值不进日志)"; else no "principals.json 无 token"; fi
PW="$(head -c 24 /dev/urandom | base64 | tr -d '/+=')"
printf '{"token":"%s","password":"%s"}' "$TOKEN" "$PW" > /tmp/naslo-redundant/boot.json
chmod 600 /tmp/naslo-redundant/boot.json
api POST /api/v1/setup/bootstrap /tmp/naslo-redundant/boot.json
printf '    bootstrap: rc=%d body=%s\n' "$API_RC" "$API_OUT"
if [ "$API_RC" -eq 0 ] && printf '%s' "$API_OUT" | grep -q '"uid"'; then
  ok "bootstrap 200 + 管理员 principal 建档(token 已消费,不进日志)"
else
  no "bootstrap 未建档(rc=$API_RC)"
fi
has_ses="$(awk '$6=="naslo_session"{print $7}' "$JAR" | tail -1)"
has_csr="$(awk '$6=="naslo_csrf"{print $7}' "$JAR" | tail -1)"
if [ -n "$has_ses" ] && [ -n "$has_csr" ]; then
  ok "会话/CSRF 双 cookie 签发在册(值不进日志)"
else
  no "会话/CSRF 双 cookie 缺席"
fi
rm -f /tmp/naslo-redundant/boot.json
leg_end "LEG2_RESULT:"

# ---------------- 腿3:成员子集提交走真实 API(naslo-m3f9) ----------------
leg_begin "腿3 成员子集提交(方案钉扎集真子集 2/3)→ 真实 mdadm 效应 + 收据核算 + 未选盘零效应"
M1="$(lsblk -ndo MAJ:MIN "$D1" | tr -d '[:space:]')"; M2="$(lsblk -ndo MAJ:MIN "$D2" | tr -d '[:space:]')"
# 挂载点供给是产品姿态(helper mount.add 不建目录,挂载点由挂载意图方
# 供给;mkfs-vertical.sh 先例同姿势):场景就是意图方。
run "挂载点目录就绪" 0 mkdir -p "$MP"
# capabilities 声明位可观察(创建前:成员盘仍空白,plan→create 与产品 UI
# 同序):SINGLE_DISK_PROTECTION 出 MDADM/Btrfs 冗余方案——RedundantBackends
# 与规划器双确认的装配事实,方案面按「目标 × 在册后端 × 最新完整观察」。
printf '{"goal":"SINGLE_DISK_PROTECTION"}' > /tmp/naslo-redundant/plan.json
api POST /api/v1/storage/spaces/plan /tmp/naslo-redundant/plan.json
echo "-- plan SINGLE_DISK_PROTECTION(创建前,成员盘空白;逐字) --"
printf '%s\n' "$API_OUT"
# 方案 wire 词形是 kind(StorageOptionView 无 layout 列;MDADM_ARRAY 出现 =
# mdadm 规划器经 caps 双确认被采纳的装配事实)。
if printf '%s' "$API_OUT" | grep -qF '"kind":"MDADM_ARRAY"'; then
  ok "capabilities 声明位可观察:保护目标出 MDADM_ARRAY 方案(RedundantBackends+规划器双确认)"
else
  no "plan 未出 MDADM_ARRAY 方案(caps 声明位不可观察)"
fi
# 方案钉扎集逐字提取(naslo-m3f9):MDADM_RAID1 与 BTRFS_RAID1 方案的
# memberDeviceRefs 归一化后都必须 == 可用盘池全集 {NASDISK1,2,3}——这就是
# 「提交勾选子集且必在方案钉扎集内」(naslo-usc6)的钉扎集本体;两后端
# 同集,子集契约与后端无关。
PIN_MDADM="$(refs_from_plan MDADM_RAID1 | norm_list)"
PIN_BTRFS="$(refs_from_plan BTRFS_RAID1 | norm_list)"
POOL_SET="$(printf '%s\n' "$D1" "$D2" "$D3" | norm_list)"
echo "-- 方案钉扎集与盘池(归一化到内核名;逐字) --"
printf '  MDADM_RAID1 钉扎集: %s\n' "$(printf '%s' "$PIN_MDADM" | tr '\n' ' ')"
printf '  BTRFS_RAID1 钉扎集: %s\n' "$(printf '%s' "$PIN_BTRFS" | tr '\n' ' ')"
printf '  可用盘池全集:       %s\n' "$(printf '%s' "$POOL_SET" | tr '\n' ' ')"
if [ -n "$PIN_MDADM" ] && [ "$PIN_MDADM" = "$POOL_SET" ]; then
  ok "方案钉扎集(mdadm)= 可用盘池全集(3/3 逐成员归一化相等)"
else
  no "方案钉扎集(mdadm)≠ 可用盘池全集"
fi
if [ -n "$PIN_BTRFS" ] && [ "$PIN_BTRFS" = "$POOL_SET" ]; then
  ok "方案钉扎集(btrfs)= 可用盘池全集(3/3 逐成员归一化相等;子集契约与后端无关)"
else
  no "方案钉扎集(btrfs)≠ 可用盘池全集"
fi
# 提交 = 钉扎集真子集 {NASDISK1,2}(2/3):两成员都在钉扎集内且钉扎集
# 更大——提交形状与产品 UI 的勾选子集同构。
SUB_SET="$(printf '%s\n' "$D1" "$D2" | norm_list)"
SUB_IN_PIN=1
SUB_SEEN=0
while IFS= read -r r || [ -n "$r" ]; do
  [ -n "$r" ] || continue
  SUB_SEEN=$((SUB_SEEN + 1))
  printf '%s\n' "$PIN_MDADM" | grep -qFx "$r" || SUB_IN_PIN=0
done <<SUBSET_EOF
$SUB_SET
SUBSET_EOF
if [ "$SUB_IN_PIN" = "1" ] && [ "$SUB_SEEN" = "2" ] && [ "$(printf '%s\n' "$PIN_MDADM" | grep -c .)" -gt "$(printf '%s\n' "$SUB_SET" | grep -c .)" ]; then
  ok "提交集 {NASDISK1,2} ⊊ 方案钉扎集(真子集,2/3;逐成员在册)"
else
  no "提交集不是方案钉扎集的真子集(seen=$SUB_SEEN)"
fi
rm -f /tmp/naslo-redundant/plan.json
printf '{"name":"vault-vm","layout":"MDADM_RAID1","members":[
  {"deviceMajorMinor":"%s","deviceRef":"%s"},
  {"deviceMajorMinor":"%s","deviceRef":"%s"}],
  "mountPoint":"%s","fsType":"ext4"}' "$M1" "$D1" "$M2" "$D2" "$MP" \
  | tr -d '\n' > /tmp/naslo-redundant/create.json
chmod 600 /tmp/naslo-redundant/create.json
api POST /api/v1/storage/spaces/create-redundant /tmp/naslo-redundant/create.json
echo "-- create-redundant 应答(逐字) --"
printf '%s\n' "$API_OUT"
jget(){ printf '%s' "$API_OUT" | python3 -c "import json,sys; d=json.load(sys.stdin); print(d.get('$1',''))"; }
if [ "$API_RC" -ne 0 ]; then
  no "创建请求传输失败(rc=$API_RC)"; leg_end "LEG3_RESULT:"
  SPACE_COUNT_BEFORE=0
  exit 0
fi
R_BACKEND="$(jget backend)"; R_LAYOUT="$(jget layout)"; R_BIDENT="$(jget backendIdentity)"
R_REF="$(jget deviceRef)"; R_FSUUID="$(jget fsUuid)"; R_STATE="$(jget mountState)"
R_BAK="$(jget fstabBackupPath)"; R_SPACEUID="$(jget spaceUid)"
R_MEMBERS="$(printf '%s' "$API_OUT" | python3 -c 'import json,sys; print(",".join(json.load(sys.stdin).get("members",[])))')"
[ "$R_BACKEND" = "mdadm" ] && ok "收据 backend=mdadm" || no "收据 backend=$R_BACKEND"
[ "$R_LAYOUT" = "MDADM_RAID1" ] && ok "收据 layout=MDADM_RAID1" || no "收据 layout=$R_LAYOUT"
if has '^[0-9a-f]{8}(:[0-9a-f]{8}){3}$' "$R_BIDENT"; then
  ok "收据 backendIdentity=ARRAY UUID 冒号十六进制($R_BIDENT)"
else
  no "收据 backendIdentity 形态不符($R_BIDENT)"
fi
has '^/dev/md[0-9]+$' "$R_REF" && ok "收据 deviceRef=$R_REF" || no "收据 deviceRef=$R_REF 形态不符"
# 收据核算(naslo-m3f9):members 归一化后逐成员 == 提交子集(不是方案
# 全集),未选盘 NASDISK3 不在收据成员里。
RCPT_SET="$(printf '%s' "$R_MEMBERS" | tr ',' '\n' | norm_list)"
echo "-- 收据 members(归一化;逐字) --"
printf '%s\n' "$RCPT_SET" | sed 's/^/  /'
if [ -n "$RCPT_SET" ] && [ "$RCPT_SET" = "$SUB_SET" ]; then
  ok "收据 members 核算=提交子集(2/3,逐成员归一化相等)"
else
  no "收据 members ≠ 提交子集"
fi
if printf '%s\n' "$RCPT_SET" | grep -qFx "$(readlink -f "$D3")"; then
  no "未选盘混入收据成员(NASDISK3 在册)"
else
  ok "收据 members 不含未选盘(NASDISK3 不在册)"
fi
[ "$R_STATE" = "APPLIED" ] && ok "mountState=APPLIED(挂载结算生效)" || no "mountState=$R_STATE"
[ -n "$R_FSUUID" ] && ok "fsUuid 在册(上层文件系统身份)" || no "fsUuid 缺席"
[ -n "$R_BAK" ] && { ok "fstabBackupPath 在册($R_BAK)"; FSTAB_BAK="$R_BAK"; } || no "fstabBackupPath 缺席"
[ -n "$R_SPACEUID" ] && ok "spaceUid 在册($R_SPACEUID)" || no "spaceUid 缺席"
rm -f /tmp/naslo-redundant/create.json
leg_end "LEG3_RESULT:"

# ---------------- 腿4:写后必观察(真机复核) ----------------
leg_begin "腿4 写后必观察:--detail 读回认账 + 台账/挂载/fstab + capabilities 声明位"
DET="$(mdadm --detail "$R_REF" 2>&1)"; printf '%s\n' "$DET"
if printf '%s' "$DET" | grep -qi "UUID : $R_BIDENT"; then
  ok "mdadm --detail 读回 UUID 与收据 backendIdentity 逐字一致"
else
  no "--detail UUID 与收据不符(见上)"
fi
if [ "$(printf '%s\n' "$DET" | grep -c 'active sync')" = "2" ]; then
  ok "成员表两行 active sync(成员覆盖读回)"
else
  no "成员表 active sync 行数非 2"
fi
# 成员表独立读回(naslo-m3f9):--detail 成员设备逐行归一化 == 提交子集
# ——效应半边不取信 API 回执,未选盘不在阵列。
DET_MEMBERS="$(printf '%s\n' "$DET" | awk '$1 ~ /^[0-9]+$/ && $NF ~ /^\// {print $NF}' | sort)"
echo "-- mdadm --detail 成员设备(独立读回;逐字) --"
printf '%s\n' "$DET_MEMBERS" | sed 's/^/  /'
if [ -n "$DET_MEMBERS" ] && [ "$DET_MEMBERS" = "$SUB_SET" ]; then
  ok "阵列成员表独立读回 == 提交子集(效应恰好落在提交的 2/3 上)"
else
  no "阵列成员表 ≠ 提交子集"
fi
# 未选盘零效应(独立读回):NASDISK3 盘面无签名、无分区表、无 md 超块。
D3_SIG="$(lsblk -no FSTYPE "$(readlink -f "$D3")" 2>/dev/null | tr -d '[:space:]')"
D3_PARTS="$(lsblk -lno NAME "$(readlink -f "$D3")" 2>/dev/null | tail -n +2 | tr -d '[:space:]')"
D3_MD="$(mdadm --examine "$(readlink -f "$D3")" 2>&1 | grep -c 'magic' || true)"
if [ -z "$D3_SIG" ] && [ -z "$D3_PARTS" ] && [ "${D3_MD:-0}" = "0" ]; then
  ok "未选盘零效应:NASDISK3 盘面无签名/无分区/无 md 超块(独立读回)"
else
  no "未选盘出现效应痕迹: fstype=[$D3_SIG] parts=[$D3_PARTS] md-examine=[$D3_MD]"
fi
mountpoint -q "$MP" && ok "聚合设备真实挂载在册($MP)" || no "$MP 未挂载"
run "fstab 管理行在册" 0 grep -F "$MP" /etc/fstab
api GET "/api/v1/storage/spaces" -
if [ -n "$R_SPACEUID" ] && printf '%s' "$API_OUT" | grep -qF "$R_SPACEUID"; then
  ok "GET spaces 列表在册(空间行,写后必观察的台账半边)"
else
  no "GET spaces 无 $R_SPACEUID"
fi
if [ -n "$R_SPACEUID" ]; then
  api GET "/api/v1/storage/spaces/$R_SPACEUID" -
  printf '%s' "$API_OUT" | grep -qF '"name":"vault-vm"' && ok "GET spaces/{uid} 读回(name=vault-vm)" || no "GET spaces/{uid} 不符:$API_OUT"
else
  no "GET spaces/{uid} 跳过(spaceUid 缺席,腿3 未结算)"
fi
# 创建后同一目标的方案展示是诚实空集(两成员已是阵列成员,无合格盘;
# 目标仍被支持——没有 unsupportedReason 签字):「方案依据最新一次完整
# 设备观察」的呈现面纪律在真装配上的正面证据。
printf '{"goal":"SINGLE_DISK_PROTECTION"}' > /tmp/naslo-redundant/plan.json
api POST /api/v1/storage/spaces/plan /tmp/naslo-redundant/plan.json
echo "-- plan SINGLE_DISK_PROTECTION(创建后;逐字) --"
printf '%s\n' "$API_OUT"
if printf '%s' "$API_OUT" | grep -qF '"options":[]' && ! printf '%s' "$API_OUT" | grep -qF 'unsupportedReason'; then
  ok "创建后方案诚实空集(目标仍支持,成员已被阵列消费,无可用对象)"
else
  no "创建后方案展示不符(应空集且无 unsupported 签字)"
fi
rm -f /tmp/naslo-redundant/plan.json
leg_end "LEG4_RESULT:"

# ---------------- 腿5:负向一臂(mergerfs typed UNSUPPORTED) ----------------
leg_begin "腿5 mergerfs 布局 typed UNSUPPORTED(诚实空缺在真装配上可观察)+ 台账零变化"
api GET "/api/v1/storage/spaces" -
SPACE_COUNT_BEFORE="$(printf '%s' "$API_OUT" | python3 -c 'import json,sys; print(len(json.load(sys.stdin).get("spaces",[])))')"
printf '{"name":"agg-vm","layout":"MERGERFS_AGGREGATE","members":[
  {"deviceMajorMinor":"%s","deviceRef":"%s"},
  {"deviceMajorMinor":"%s","deviceRef":"%s"}],
  "mountPoint":"/srv/spaces/naslo-agg"}' "$M1" "$D1" "$M2" "$D2" | tr -d '\n' > /tmp/naslo-redundant/agg.json
api POST /api/v1/storage/spaces/create-redundant /tmp/naslo-redundant/agg.json
echo "-- mergerfs create-redundant 应答(逐字) --"
printf '%s\n' "$API_OUT"
if [ "$API_CODE" = "UNSUPPORTED" ]; then
  ok "typed UNSUPPORTED 逐字在案(422 族;mergerfs 创建腿未交付,不冒充)"
else
  no "期望 typed UNSUPPORTED,得到 code=$API_CODE"
fi
api GET "/api/v1/storage/spaces" -
SPACE_COUNT_AFTER="$(printf '%s' "$API_OUT" | python3 -c 'import json,sys; print(len(json.load(sys.stdin).get("spaces",[])))')"
if [ "$SPACE_COUNT_BEFORE" = "$SPACE_COUNT_AFTER" ]; then
  ok "拒绝即零写:台账行数不变($SPACE_COUNT_BEFORE)"
else
  no "台账行数漂移:$SPACE_COUNT_BEFORE → $SPACE_COUNT_AFTER"
fi
rm -f /tmp/naslo-redundant/agg.json
leg_end "LEG5_RESULT:"

# ---------------- 腿6:拆卸复原 + 零残留复核 ----------------
leg_begin "腿6 拆卸复原(优雅退出/卸载/fstab 复原/阵列拆卸/系统 helper 归位)+ 零残留"
kill -TERM "$NASD_PID"; wait "$NASD_PID" 2>/dev/null; NASD_PID=""
wait_for "nasd 优雅退出(端口关闭)" 20 bash -c "! ss -ltn | grep -q ':$PORT'"
echo "-- nasd 退出日志尾(逐字) --"; tail -3 /tmp/naslo-redundant/nasd.log
if [ "$R_STATE" = "APPLIED" ]; then
  run "umount $MP" 0 umount "$MP"
  if [ -n "$FSTAB_BAK" ] && [ -f "$FSTAB_BAK" ]; then
    run "fstab 自管理备份复原(helper 结算前快照)" 0 cp -f "$FSTAB_BAK" /etc/fstab
    rm -f "$FSTAB_BAK"
  else
    no "fstab 备份缺席,无法复原"
  fi
else
  note "腿3 未结算(挂载/结算未生效)——umount/fstab 复原不适用;零残留不变式照常断言"
fi
run "挂载点目录拆除" 0 rmdir --ignore-fail-on-non-empty "$MP"
if [ -n "$R_REF" ]; then
  run "mdadm --stop $R_REF" 0 mdadm --stop "$R_REF"
else
  note "mdadm --stop 按摘要循环兜底(收据 deviceRef 缺席,腿3 未结算;退出时在册阵列只能是本场景效应)"
  stop_scenario_arrays
fi
run "mdadm --zero-superblock D1" 0 mdadm --zero-superblock "$D1"
run "mdadm --zero-superblock D2" 0 mdadm --zero-superblock "$D2"
run "wipefs -a D1" 0 wipefs -a "$D1"
run "wipefs -a D2" 0 wipefs -a "$D2"
note "D3(NASDISK3)未入阵,拆卸腿只做零残留复核,不执行 zero-superblock/wipefs(未选盘零效应的拆卸半边)"
kill -TERM "$HELPER_PID" 2>/dev/null && wait "$HELPER_PID" 2>/dev/null; HELPER_PID=""
if [ "$SYSTEM_HELPER_WAS_ACTIVE" = "active" ]; then
  run "系统 nas-helper.service 复原(start)" 0 systemctl start nas-helper.service
  wait_for "系统 nas-helper socket 归位" 20 bash -c '[ -S /run/naslo/helper.sock ]'
else
  note "系统 nas-helper 进入时非 active:按发现态保持,HEAD helper 退场后 socket 应缺席"
  wait_for "HEAD helper socket 退场(无残留 socket)" 20 bash -c '[ ! -S /run/naslo/helper.sock ]'
fi
if has '^md[0-9]+ :' "$(cat /proc/mdstat)"; then
  no "/proc/mdstat 仍见 MD 阵列"
else
  ok "/proc/mdstat 零阵列残留"
fi
res_sig=0
for d in "$D1" "$D2" "$D3"; do
  s="$(lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')"
  [ -n "$s" ] && { no "盘面残留签名: $d ($s)"; res_sig=1; }
done
[ "$res_sig" -eq 0 ] && ok "NASDISK1/2/3 盘面零签名残留(含未选盘)"
[ "$(grep -cF "$MP" /etc/fstab)" = "0" ] && ok "fstab 零管理行残留" || no "fstab 仍有 $MP 行"
[ "$(ss -ltn | grep -c ":$PORT")" = "0" ] && ok "场景端口零监听残留" || no "端口 $PORT 仍被监听"
[ ! -d "$MP" ] && ok "挂载点目录零残留" || no "$MP 仍存在"
rm -rf "$DATA"
[ ! -d "$DATA" ] && ok "场景数据目录已清" || no "$DATA 仍存在"
SYSTEM_NASD_NOW="$(systemctl is-active nasd.service 2>/dev/null || true)"
if [ "$SYSTEM_NASD_NOW" = "$SYSTEM_NASD_WAS_ACTIVE" ]; then
  ok "系统 nasd.service 复核:与进入时一致($SYSTEM_NASD_NOW,全程未受影响)"
else
  no "系统 nasd.service 状态漂移:$SYSTEM_NASD_WAS_ACTIVE → $SYSTEM_NASD_NOW"
fi
if [ "$SYSTEM_HELPER_WAS_ACTIVE" = "active" ]; then
  run "系统 nas-helper.service 复核(active)" 0 systemctl is-active nas-helper.service
else
  note "系统 nas-helper 复核:进入时 inactive,退出仍 $(systemctl is-active nas-helper.service 2>/dev/null || true)(发现态保持)"
fi
leg_end "LEG6_RESULT:"

echo
echo "remote summary: ok=$PASS fail=$FAIL"
exit 0
REMOTE_PAYLOAD_EOF
} > "$remote_script"
chmod 755 "$remote_script"

node_python="$(r 'command -v python3 >/dev/null 2>&1 && echo yes || echo no')"
if [ "$node_python" != "yes" ]; then
  echo "node: python3 缺席,按 helper-socket-vertical 先例安装(判定解析依赖)"
  r 'sudo apt-get update -qq && sudo apt-get install -y python3' || { echo "python3 安装失败,停"; exit 2; }
fi

scp -q "${SSH_OPTS[@]}" "$remote_script" "$remote:/tmp/naslo-redundant/remote.sh"

echo "-- run: sudo bash /tmp/naslo-redundant/remote.sh --"
set +e
./vm exec "$node" "sudo bash /tmp/naslo-redundant/remote.sh" 2>&1 | tee -a "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "rm -rf /tmp/naslo-redundant /tmp/naslo-redundant-data" 2>/dev/null || true

# 判词:逐字 grep LEGn_RESULT(必判清单)。
verdict=PASS
declare -a legs=(
  "LEG1_RESULT:|腿1 前置与范围闸(sha 比对/mdadm/mdstat/裸盘)"
  "LEG2_RESULT:|腿2 真装配上线+首装(helper 接管/nasd serve/bootstrap/双 cookie)"
  "LEG3_RESULT:|腿3 成员子集提交(钉扎集=盘池全集/提交真子集/收据核算=提交子集/未选盘不在收据)"
  "LEG4_RESULT:|腿4 写后必观察(--detail 认账/成员表=提交子集/未选盘零效应/台账/挂载/caps)"
  "LEG5_RESULT:|腿5 mergerfs typed UNSUPPORTED+台账零变化"
  "LEG6_RESULT:|腿6 拆卸复原+零残留(mdstat/盘面/fstab/端口/系统服务归位)"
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
echo "evidence: $build/(HEAD 快照+二进制+sha256+场景载荷归档) head=$head_rev"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (6/6 legs, node=$node ip=$ip, head=$head_rev) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

# 现场恢复:发现关机态则回归关机态(单 lab,礼貌让出)。
if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
