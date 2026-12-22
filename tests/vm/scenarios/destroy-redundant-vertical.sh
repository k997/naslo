#!/usr/bin/env bash
# destroy-redundant-vertical.sh — naslo-2bot「btrfs 冗余空间销毁/卸载腿的
# 挂载探针成员集接线」VM 场景(red→green 同轮;先红后修)。
#
# ⚠ 执行需用户指令 + 破坏性门:本场景经产品链对节点数据盘(NASDISK1/2)
#   执行 btrfs mkfs(创建腿)与产品销毁链(umount+fstab.remove+wipefs),
#   拆卸腿另有 wipefs;按 tests/vm/AGENTS.md 红线,NASLO_STORAGE_ACK=1 放行
#   (缺省 exit 2,不触任何节点)。破坏性效应只打 serial=NASDISK* 数据盘,
#   系统盘全程只读观察。
#
# 场景世界(与 agg-privileged-vertical.sh 同姿势):
#   - nasd-green 是工作树(HEAD+在途覆盖,git diff --name-only 动态枚举)
#     的 CGO_ENABLED=0 静态构建,以 naslo 身份在节点 /tmp 运行;
#   - nasd-red 是「修复前快照」的构建:NASLO_2BOT_RED_SRC(缺省
#     build/2bot-red-src,修复前 internal+cmd 全部 .go 的逐字快照)覆盖在
#     HEAD 之上。快照缺席时红腿跳过(如实注记),绿腿照跑;
#   - nas-helper 以 root 运行(创建链 agg 受控腿 + 销毁链 mount/fstab/
#     wipe 动作族);控制库(空间/绑定/挂载台账/会话)在场景数据目录,
#     nasd 红/绿进程先后挂同一数据目录——红腿的拒绝/残留状态由绿腿在同一
#     台账上继续处置,世界单一。
#
# 腿清单(判词逐字 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与范围闸:HEAD sha 在案、传输 sha256、NASDISK1/2 属
#       serial=NASDISK* 且当前裸盘、无 MD 阵列/naslo-* VG、naslo 身份;
#   腿2 装配+创建:helper(root)接管 socket → nasd-green(naslo)上线+
#       首装 → BTRFS_RAID1 × NASDISK1/2 走真实 API 创建 200+APPLIED+收据;
#       销毁前盘面/挂载/台账基线逐字在案(mountinfo 行、by-uuid 指向、
#       双成员 blkid/lsblk、空间管理态);
#   腿3 红腿(修复前 nasd):destroy-plan → destroy 逐字应答在案;销毁后
#       状态块(挂载在否、双成员签名、管理态)。判词=「产品销毁链未达成
#       清洁销毁」(typed 拒绝零效应后双成员签名仍在,或链走完而残留);
#   腿4 绿腿(修复后 nasd,同一台账):destroy-plan 200+决策锚 → destroy
#       200 → umount 生效(mountinfo 行缺席)、双成员 btrfs 签名全部缺席
#       (blkid/lsblk 双面)、fstab 管理行退场、空间 released(External);
#   腿5 拆卸复原+零残留(SIGTERM nasd、fstab 复原、wipefs 双盘、系统
#       helper 归位;盘面/fstab/端口/系统服务逐项)。
#
# 凭证纪律:管理员口令节点侧随机生成,不进日志、不回传宿主、不入 git;
#   bootstrap token 一次性。
#
# 红线:不调用 reset*/crash/FORCE=1 image-build;发现 lab 关机则 own
#   up/down 周期,发现运行中则退出时不改电源态。唯一被授权的服务触碰 =
#   nas-helper.service 的 stop→(场景 helper 接管)→start 复原。
#
# 用法:NASLO_STORAGE_ACK=1 tests/vm/scenarios/destroy-redundant-vertical.sh [nas-a]
set -euo pipefail

# ── naslo-mht4 阶段 2 语义注记(不粉饰)────────────────────────────
# │ 场景: destroy-redundant-vertical.sh — 冗余销毁链(预检/预览/执行)真机竖切
# │
# │ 被测面(销毁链 helperDestroyEffect/wipeDeviceRef 经生产进程驱动)在两进程形态(naslo-mht4)无生产归属:managercore storagehost.go 裁剪注记钉明「擦除族不复制——销毁/冗余链在本装配诚实缺席」
# │ 产品级真机腿待销毁链动词挂载后重设计——语义级问题,留注记不粉饰
# │ 处置:静态注记 + 拒绝执行(exit 2)。bash -n 通过;实跑待语义级重设计
# │   落地后解除本守卫(本守卫即登记面,不是静默跳过)。
# └─ DESTROY 链两进程缺席(managercore storagehost 裁剪注记);naslo-mht4
echo "SKIP(naslo-mht4 阶段 2): destroy-redundant-vertical.sh — 两进程形态下被测面无生产归属,详见脚本头语义注记"
echo "  证据: DESTROY 链两进程缺席(managercore storagehost 裁剪注记);naslo-mht4"
exit 2


here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/destroy-redundant-vertical-$ts"
log="$vm_dir/build/destroy-redundant-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario destroy-redundant-vertical (naslo-2bot 销毁/卸载腿成员集接线), node: $node, ts: $ts =="

if [ "${NASLO_STORAGE_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含数据盘破坏性腿(经产品链 btrfs mkfs 与销毁链 umount/fstab.remove/wipefs;"
  echo "        拆卸腿 wipefs)。按 tests/vm/AGENTS.md 红线,执行需用户指令:NASLO_STORAGE_ACK=1 重新运行。"
  echo "        放行也不改变载荷范围闸:仅 serial=NASDISK* 且当前裸盘可触,不符即拒绝。"
  exit 2
fi

for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

head_rev="$(cd "$repo" && git rev-parse HEAD)"
echo "head: $head_rev(git archive 快照构建;快照隔离并行在途改动)"

red_src="${NASLO_2BOT_RED_SRC:-$vm_dir/build/_2bot-red-src}"
have_red=no
if [ -d "$red_src" ] && [ -n "$(find "$red_src" -name '*.go' -print -quit 2>/dev/null)" ]; then
  have_red=yes
fi
echo "red snapshot: $red_src (present=$have_red;缺席时红腿跳过,绿腿照跑)"

# ── lab 电源态(运行中则不动电源)────────────────────────────────────
was_down=0
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi
if [ "$was_down" -eq 1 ]; then
  ./vm up || { echo "./vm up 被拒(内存预飞/golden 缺失等)— 不绕过"; exit 2; }
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity(证据轮开头身份登记)--"
./vm identity "$node" || true

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
r() { ./vm exec "$node" "$@"; }

# ── 构建:nasd-green(工作树)= git archive HEAD + 在途 .go 覆盖;
#    nasd-red(修复前快照)= git archive HEAD + NASLO_2BOT_RED_SRC 覆盖 ──
# 在途枚举含未跟踪新文件(git ls-files --others):tr4p 的
# internal/helper/actions_agg.go 等是 HEAD 之外的新源,漏枚举即编译断裂。
mapfile -t overlay_files < <(cd "$repo" && { git diff --name-only HEAD -- internal cmd; git ls-files --others --exclude-standard internal cmd; } | grep '\.go$' | sort -u || true)

build_green() { # <dir>
  local snapshot="$build/src-$1"
  mkdir -p "$snapshot"
  ( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
  echo "build($1): HEAD 快照 + 工作树在途覆盖(动态枚举 ${#overlay_files[@]} 个 .go):"
  for f in "${overlay_files[@]}"; do
    if [ -f "$repo/$f" ]; then
      cp -f "$repo/$f" "$snapshot/$f"
      echo "  overlay: $f"
    fi
  done
  ( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$build/nasd-$1" ./cmd/nasd ) \
    || { echo "构建失败($1),停"; exit 2; }
}

build_red() { # <dir>
  local snapshot="$build/src-$1"
  mkdir -p "$snapshot"
  ( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
  echo "build($1): HEAD 快照 + 修复前快照覆盖($red_src):"
  ( cd "$red_src" && tar cf - . ) | ( cd "$snapshot" && tar xf - )
  ( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$build/nasd-$1" ./cmd/nasd ) \
    || { echo "构建失败($1),停"; exit 2; }
}

build_green green
( cd "$build/src-green" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$build/nas-helper-green" ./cmd/nas-helper ) \
  || { echo "构建失败(helper),停"; exit 2; }
if [ "$have_red" = yes ]; then
  build_red red
else
  echo "build(red): 快照缺席 — 红腿将跳过"
fi
nasd_green_sha="$(sha256sum "$build/nasd-green" | awk '{print $1}')"
helper_green_sha="$(sha256sum "$build/nas-helper-green" | awk '{print $1}')"
echo "build: nasd-green(工作树) sha256=$nasd_green_sha"
echo "build: nas-helper-green(工作树) sha256=$helper_green_sha"
if [ "$have_red" = yes ]; then
  echo "build: nasd-red(修复前快照) sha256=$(sha256sum "$build/nasd-red" | awk '{print $1}')"
fi
cp -f "$here/$(basename "${BASH_SOURCE[0]}")" "$build/destroy-redundant-vertical.sh.archive"

# ── 上节点 ────────────────────────────────────────────────────────────────
r 'rm -rf /tmp/naslo-2bot && mkdir -p /tmp/naslo-2bot'
scp -q "${SSH_OPTS[@]}" "$build/nasd-green" "$remote:/tmp/naslo-2bot/nasd-green"
scp -q "${SSH_OPTS[@]}" "$build/nas-helper-green" "$remote:/tmp/naslo-2bot/nas-helper-green"
if [ "$have_red" = yes ]; then
  scp -q "${SSH_OPTS[@]}" "$build/nasd-red" "$remote:/tmp/naslo-2bot/nasd-red"
fi
r 'chmod 755 /tmp/naslo-2bot/nasd-green /tmp/naslo-2bot/nas-helper-green'
[ "$have_red" = yes ] && r 'chmod 755 /tmp/naslo-2bot/nasd-red' || true

remote_script="$build/destroy-remote-$ts.sh"
{
  echo "HEAD_REV='${head_rev}'"
  echo "NASD_GREEN_SHA='${nasd_green_sha}'"
  echo "HELPER_GREEN_SHA='${helper_green_sha}'"
  echo "HAVE_RED='${have_red}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-2bot 销毁/卸载腿成员集接线 — 节点内载荷(root 执行)----
# shellcheck shell=bash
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

BIN=/tmp/naslo-2bot
DATA=/tmp/naslo-2bot-data
BASE="http://127.0.0.1:18090"
JAR=/tmp/naslo-2bot/cookies.jar
NASD_PID=""; HELPER_PID=""
FSTAB_SNAP=/tmp/naslo-2bot/fstab.orig
MP=/mnt/naslo-2bot
SCOPE_OK=1
FSUUID=""; SPACEUID=""

disk_by_id(){ local n="$1" p
  p="/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK$n"
  if [ -e "$p" ]; then printf '%s\n' "$p"; return 0; fi
  for p in /dev/disk/by-id/scsi-*NASDISK"$n"; do
    if [ -e "$p" ]; then note "by-id 形态与预期不同: $p(逐字在案,按实际引用继续)"; printf '%s\n' "$p"; return 0; fi
  done
  return 1; }

api(){ local m="$1" p="$2" bf="$3"
  local csrf="" args=(-sS --max-time 180 -X "$m" -c "$JAR" -b "$JAR")
  if [ "$m" != GET ] && [ -f "$JAR" ]; then
    csrf="$(awk '$6=="naslo_csrf"{print $7}' "$JAR" | tail -1)"
    [ -n "$csrf" ] && args+=(-H "X-CSRF-Token: $csrf")
  fi
  if [ "$bf" != "-" ]; then args+=(-H "Content-Type: application/json" --data-binary @"$bf"); fi
  API_OUT="$(curl "${args[@]}" "$BASE$p" 2>&1)"; API_RC=$?
  API_HTTP="$(printf '%s' "$API_OUT" | grep -o '"code":"[A-Z_]*"' | head -1 | cut -d'"' -f4)"
  return 0; }

bootstrap_and_session(){ # <datadir>
  local datadir="$1"
  wait_for "nasd /healthz 200($BASE)" 30 bash -c "curl -sS -o /dev/null -w '%{http_code}' '$BASE/healthz' | grep -q 200"
  local token
  token="$(python3 -c "import json;print(json.load(open('$datadir/principals.json'))['principals'][0]['token'])")"
  if [ -n "$token" ]; then ok "带外 bootstrap token 在册(0600 窗口文件;值不进日志)"; else no "principals.json 无 token"; return 1; fi
  local pw boot="/tmp/naslo-2bot/boot.json"
  pw="$(head -c 24 /dev/urandom | base64 | tr -d '/+=')"
  printf '{"token":"%s","password":"%s"}' "$token" "$pw" > "$boot"
  chmod 600 "$boot"
  rm -f "$JAR"
  api POST /api/v1/setup/bootstrap "$boot"
  printf '    bootstrap: http body=%s\n' "$API_OUT"
  if printf '%s' "$API_OUT" | grep -q '"uid"'; then ok "bootstrap 200 + 管理员 principal 建档(token 已消费,不进日志)"; else no "bootstrap 未建档"; return 1; fi
  local s c
  s="$(awk '$6=="naslo_session"{print $7}' "$JAR" | tail -1)"
  c="$(awk '$6=="naslo_csrf"{print $7}' "$JAR" | tail -1)"
  [ -n "$s" ] && [ -n "$c" ] && ok "会话/CSRF 双 cookie 签发在册(值不进日志;会话行在控制库,跨 nasd 进程复用)" || { no "双 cookie 缺席"; return 1; }
  rm -f "$boot"
  return 0; }

start_nasd(){ # <bin> <log>
  nohup setpriv --reuid naslo --regid naslo --clear-groups \
    "$1" serve -addr 127.0.0.1:18090 -data-dir "$DATA" >"$2" 2>&1 &
  NASD_PID=$!
  wait_for "nasd($1)/healthz 200" 30 bash -c "curl -sS -o /dev/null -w '%{http_code}' '$BASE/healthz' | grep -q 200"
}

stop_nasd(){ [ -n "$NASD_PID" ] || return 0
  kill -TERM "$NASD_PID" 2>/dev/null || true
  wait "$NASD_PID" 2>/dev/null || true
  NASD_PID=""
  wait_for "nasd 退出(端口关闭)" 20 bash -c "! ss -ltn | grep -q ':18090'"; }

# 盘面基线块:双成员的 lsblk/blkid 逐字(销毁前后的对照证据)。
disk_state(){ local label="$1"
  echo "-- $label(逐字) --"
  local d
  for d in "$D1" "$D2"; do
    echo "  $d"
    echo "    lsblk FSTYPE=[$(lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')]"
    echo "    lsblk MOUNTPOINT=[$(lsblk -no MOUNTPOINT "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')]"
    local bout brc
    bout="$(blkid -p -o export "$d" 2>&1)"; brc=$?
    echo "    blkid(rc=$brc): $(printf '%s' "$bout" | tr '\n' ' ')"
  done
  echo "  mountinfo(naslo-2bot 行): [$(grep 'naslo-2bot' /proc/self/mountinfo 2>/dev/null || true)]"
  echo "  mountpoint $MP=$(mountpoint -q "$MP" 2>/dev/null && echo present || echo absent)"
  echo "  fstab-naslo-rows=[$(grep -c 'naslo-2bot' /etc/fstab 2>/dev/null || true)]"
  return 0; }

members_signed(){ local d n=0
  for d in "$D1" "$D2"; do
    [ "$(lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')" = "btrfs" ] && n=$((n+1))
  done
  printf '%s' "$n"; }

# shellcheck disable=SC2329
cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  [ -n "$NASD_PID" ] && kill -TERM "$NASD_PID" 2>/dev/null && wait "$NASD_PID" 2>/dev/null || true
  mountpoint -q "$MP" 2>/dev/null && umount "$MP" 2>/dev/null || true
  rmdir --ignore-fail-on-non-empty "$MP" 2>/dev/null || true
  [ -f "$FSTAB_SNAP" ] && cp -f "$FSTAB_SNAP" /etc/fstab 2>/dev/null || true
  local d
  for d in "$D1" "$D2"; do
    [ -n "$d" ] || continue
    wipefs -a "$d" >/dev/null 2>&1 || true
  done
  [ -n "$HELPER_PID" ] && kill -TERM "$HELPER_PID" 2>/dev/null && wait "$HELPER_PID" 2>/dev/null || true
  systemctl start nas-helper.service >/dev/null 2>&1 || true
  rm -rf "$DATA"
  echo "-- teardown 后零残留复核(逐字) --"
  echo "-- /proc/mdstat --"; cat /proc/mdstat 2>/dev/null || true
  for d in "$D1" "$D2"; do
    [ -n "$d" ] || continue
    echo "  $d fstype=[$(lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')]"
  done
  echo "  fstab-naslo-rows=[$(grep -c 'naslo-2bot' /etc/fstab 2>/dev/null || true)]"
  echo "  helper=$(systemctl is-active nas-helper.service 2>/dev/null || true)"
  echo "  system-nasd=$(systemctl is-active nasd.service 2>/dev/null || true)"
  echo "  port-listen=[$(ss -ltn 2>/dev/null | grep -cE ':18090' || true)]"
  echo "TEARDOWN_DONE"
  return 0; }
trap cleanup EXIT

D1="$(disk_by_id 1 || true)"; D2="$(disk_by_id 2 || true)"

# ---------------- 腿1:前置与范围闸 ----------------
leg_begin "腿1 前置与范围闸(sha/工具/双盘裸盘/naslo 身份)"
run "HEAD 逐字在案" 0 printf '%s\n' "$HEAD_REV"
for pair in "nasd-green:$NASD_GREEN_SHA" "nas-helper-green:$HELPER_GREEN_SHA"; do
  bin="${pair%%:*}"; want="${pair#*:}"
  got="$(sha256sum "$BIN/$bin" | awk '{print $1}')"
  [ "$got" = "$want" ] && ok "传输 sha256 一致: $bin" || { no "传输损坏: $bin"; SCOPE_OK=0; }
done
[ "$HAVE_RED" = yes ] && { [ -x "$BIN/nasd-red" ] && ok "nasd-red(修复前快照)在册" || { no "nasd-red 缺席"; SCOPE_OK=0; }; } \
  || note "红腿跳过(修复前快照缺席;本轮只验绿腿)"
mkfs.btrfs --version 2>&1 | head -1 | while IFS= read -r line; do note "btrfs-progs: $line"; done
echo "-- /proc/mdstat(初始,逐字) --"
cat /proc/mdstat
if has '^md[0-9]+ :' "$(cat /proc/mdstat)"; then
  no "初始已有 MD 阵列(golden 初始态应为无)"; SCOPE_OK=0
else
  ok "初始无 MD 阵列"
fi
if vgs --noheadings 2>/dev/null | grep -q naslo-; then
  no "初始已有 naslo-* VG"; SCOPE_OK=0
else
  ok "初始无 naslo-* VG"
fi
for i in 1 2; do
  eval "d=\$D$i"
  [ -n "$d" ] || { no "数据盘 NASDISK$i by-id 发现缺失"; SCOPE_OK=0; continue; }
  case "$d" in
    /dev/disk/by-id/scsi-*NASDISK*) ok "范围闸: NASDISK$i 属 serial=NASDISK*" ;;
    *) no "范围闸拒绝: NASDISK$i 词形 $d"; SCOPE_OK=0 ;;
  esac
  sig="$(lsblk -no FSTYPE,MOUNTPOINT "$d" 2>/dev/null | tr -d '[:space:]')"
  [ -z "$sig" ] && ok "范围闸: NASDISK$i 裸盘(无签名/未挂载)" || { no "NASDISK$i 已有签名/挂载($sig)"; SCOPE_OK=0; }
done
echo "-- naslo 身份事实(生产执行身份;逐字) --"
id naslo || { no "naslo 账户缺席"; SCOPE_OK=0; }
printf '    D1=%s\n    D2=%s\n' "$D1" "$D2"
SYSTEM_HELPER_WAS_ACTIVE="$(systemctl is-active nas-helper.service 2>/dev/null || true)"
note "系统 nas-helper.service 进入时状态: $SYSTEM_HELPER_WAS_ACTIVE(退出时复原)"
SYSTEM_NASD_WAS_ACTIVE="$(systemctl is-active nasd.service 2>/dev/null || true)"
note "系统 nasd.service 进入时状态: $SYSTEM_NASD_WAS_ACTIVE(全程只读观察)"
leg_end "LEG1_RESULT:"
if [ "$SCOPE_OK" != "1" ]; then
  echo; echo "范围闸未通过 — 生产路径腿(2~5)全部不执行(fail closed)"
  for n in 2 3 4 5; do echo "LEG${n}_RESULT: FAIL(范围闸未通过)"; done
  exit 0
fi

# ---------------- 腿2:装配 + BTRFS_RAID1 创建(销毁基线世界)─────────
leg_begin "腿2 装配+创建:helper 接管 + nasd-green(naslo)上线 + BTRFS_RAID1 × NASDISK1/2 200+APPLIED"
systemctl stop nas-helper.service >/dev/null 2>&1 || true
HELPER_STATE="$(systemctl is-active nas-helper.service 2>/dev/null || true)"
[ "$HELPER_STATE" != "active" ] && ok "系统 nas-helper 已停(socket 让位)[$HELPER_STATE]" || no "系统 nas-helper 仍在运行"
# -mount-root /srv/spaces（naslo-fb5q）：销毁链的卸载腿经 helper
# mount.remove,目标=产品空间挂载根下的空间挂载点;围栏缺根 = 动作不注册。
nohup "$BIN/nas-helper-green" -socket /run/naslo/helper.sock -allow-uid 0 -allow-uid 999 -fstab-root /etc -mount-root /srv/spaces \
  >/tmp/naslo-2bot/helper.log 2>&1 &
HELPER_PID=$!
wait_for "nas-helper socket 在册" 20 bash -c '[ -S /run/naslo/helper.sock ]'
run "目录/socket 组属主归位(chgrp naslo,生产 Group= 姿态)" 0 chgrp naslo /run/naslo /run/naslo/helper.sock
mkdir -p "$DATA"
chown naslo:naslo "$DATA"
chmod 755 "$DATA"
start_nasd "$BIN/nasd-green" /tmp/naslo-2bot/nasd.log
if bootstrap_and_session "$DATA"; then
  ok "nasd-green(naslo 身份)上线 + 首装完成"
else
  no "nasd-green 首装失败"
  echo "-- nasd log(逐字) --"; cat /tmp/naslo-2bot/nasd.log || true
  echo "LEG2_RESULT: FAIL"
  for n in 3 4 5; do echo "LEG${n}_RESULT: FAIL(装配未上线)"; done
  exit 0
fi
M1="$(lsblk -ndo MAJ:MIN "$D1" | tr -d '[:space:]')"; M2="$(lsblk -ndo MAJ:MIN "$D2" | tr -d '[:space:]')"
cp -f /etc/fstab "$FSTAB_SNAP"
printf '{"name":"destroy-vm","layout":"BTRFS_RAID1","members":[
  {"deviceMajorMinor":"%s","deviceRef":"%s"},{"deviceMajorMinor":"%s","deviceRef":"%s"}],
  "mountPoint":"%s"}' "$M1" "$D1" "$M2" "$D2" "$MP" | tr -d '\n' > /tmp/naslo-2bot/create-btrfs.json
chmod 600 /tmp/naslo-2bot/create-btrfs.json
run "挂载点目录就绪 $MP" 0 mkdir -p "$MP"
api POST /api/v1/storage/spaces/create-redundant /tmp/naslo-2bot/create-btrfs.json
echo "-- create-redundant 应答(逐字) --"
printf '%s\n' "$API_OUT"
rm -f /tmp/naslo-2bot/create-btrfs.json
jget(){ printf '%s' "$API_OUT" | python3 -c "import json,sys; d=json.load(sys.stdin); print(d.get('$1',''))"; }
R_BACKEND="$(jget backend)"; R_STATE="$(jget mountState)"; R_FSUUID="$(jget fsUuid)"; R_SPACEUID="$(jget spaceUid)"
[ "$R_BACKEND" = "btrfs" ] && ok "收据 backend=btrfs" || no "收据 backend=$R_BACKEND"
[ "$R_STATE" = "APPLIED" ] && ok "mountState=APPLIED(挂载结算生效)" || no "mountState=$R_STATE"
[ -n "$R_FSUUID" ] && ok "fsUuid 在册($R_FSUUID)" || no "fsUuid 缺席"
[ -n "$R_SPACEUID" ] && ok "spaceUid 在册($R_SPACEUID)" || no "spaceUid 缺席"
if [ -z "$R_SPACEUID" ]; then
  no "创建链未结算(无 spaceUid)— 销毁腿无法执行"
  echo "LEG2_RESULT: FAIL"
  for n in 3 4 5; do echo "LEG${n}_RESULT: FAIL(创建未结算)"; done
  exit 0
fi
FSUUID="$R_FSUUID"; SPACEUID="$R_SPACEUID"
mountpoint -q "$MP" && ok "聚合设备真实挂载在册($MP)" || no "$MP 未挂载"
grep -qF "$MP" /etc/fstab && ok "fstab 管理行在册" || no "fstab 管理行缺席"
fb="$(members_signed)"
[ "$fb" = "2" ] && ok "成员盘 lsblk fstype=btrfs 双盘在册(创建腿写后必观察)" || no "成员盘 fstype=btrfs 计数=$fb"
echo "-- by-uuid 引用此刻指向(udev 事件序;逐字) --"
echo "  /dev/disk/by-uuid/$FSUUID -> $(readlink -f "/dev/disk/by-uuid/$FSUUID" 2>/dev/null || echo '(缺席)')"
mp_state=before disk_state "销毁前基线(创建腿结算后)"
leg_end "LEG2_RESULT:"

# ---------------- 腿3:红腿(修复前 nasd 的产品销毁链)────────────────
leg_begin "腿3 红腿:修复前 nasd 的产品销毁链(destroy-plan → destroy → 销毁后状态块)"
if [ "$HAVE_RED" != yes ]; then
  note "修复前快照缺席 — 红腿跳过(如实注记,不计 FAIL)"
  echo "LEG3_RESULT: PASS(跳过)"
else
  stop_nasd
  start_nasd "$BIN/nasd-red" /tmp/naslo-2bot/nasd-red.log
  ok "nasd-red(修复前快照,同一数据目录/台账)上线"
  api POST "/api/v1/storage/spaces/$SPACEUID/destroy-plan" -
  echo "-- destroy-plan 应答(逐字) --"
  printf '%s\n' "$API_OUT"
  ANCHOR="$(jget anchor)"
  if [ -n "$ANCHOR" ]; then
    printf '{"anchor":"%s","confirm":true}' "$ANCHOR" > /tmp/naslo-2bot/destroy.json
  else
    note "destroy-plan 未产出决策锚(预检 typed 拒绝)——destroy 以哑锚记录拒绝词形"
    printf '{"anchor":"red-leg-no-anchor","confirm":true}' > /tmp/naslo-2bot/destroy.json
  fi
  chmod 600 /tmp/naslo-2bot/destroy.json
  api POST "/api/v1/storage/spaces/$SPACEUID/destroy" /tmp/naslo-2bot/destroy.json
  echo "-- destroy 应答(逐字) --"
  printf '%s\n' "$API_OUT"
  rm -f /tmp/naslo-2bot/destroy.json
  mp_state=after-red disk_state "红腿销毁后状态"
  api GET /api/v1/storage/spaces -
  echo "-- GET spaces(红腿销毁后;逐字) --"
  printf '%s\n' "$API_OUT"
  RED_MGMT="$(printf '%s' "$API_OUT" | python3 -c "import json,sys
d=json.load(sys.stdin)
for s in d.get('spaces',[]):
    if s.get('uid')=='$SPACEUID': print(s.get('management',''))" 2>/dev/null || true)"
  note "红腿后空间管理态: ${RED_MGMT:-<无行>}"
  mounted_now=0; mountpoint -q "$MP" 2>/dev/null && mounted_now=1
  signed_now="$(members_signed)"
  if [ "$mounted_now" = "1" ] || [ "$signed_now" != "0" ] || [ "$RED_MGMT" = "Managed" ]; then
    ok "红腿词形在案:产品销毁链未达成清洁销毁(挂载在册=$mounted_now, btrfs 签名成员数=$signed_now, 管理态=${RED_MGMT:-无行})"
  else
    no "红腿未复现缺陷(挂载退场/签名缺席/空间 released — 修复前链不该清洁销毁)"
  fi
fi
leg_end "LEG3_RESULT:"

# ---------------- 腿4:绿腿(修复后 nasd 的产品销毁链,同一台账)──────
leg_begin "腿4 绿腿:修复后 nasd 的产品销毁链(plan 锚 → destroy → umount 生效+双成员签名缺席+released)"
stop_nasd
start_nasd "$BIN/nasd-green" /tmp/naslo-2bot/nasd.log
ok "nasd-green(工作树,同一数据目录/台账)上线"
api POST "/api/v1/storage/spaces/$SPACEUID/destroy-plan" -
echo "-- destroy-plan 应答(逐字) --"
printf '%s\n' "$API_OUT"
ANCHOR="$(jget anchor)"
if [ -z "$ANCHOR" ]; then
  no "绿腿 destroy-plan 未产出决策锚(预检拒绝,销毁链无法继续)"
else
  printf '{"anchor":"%s","confirm":true}' "$ANCHOR" > /tmp/naslo-2bot/destroy.json
  chmod 600 /tmp/naslo-2bot/destroy.json
  api POST "/api/v1/storage/spaces/$SPACEUID/destroy" /tmp/naslo-2bot/destroy.json
  echo "-- destroy 应答(逐字) --"
  printf '%s\n' "$API_OUT"
  rm -f /tmp/naslo-2bot/destroy.json
  DEST_CODE="$(printf '%s' "$API_OUT" | grep -o '"code":"[A-Z_]*"' | head -1 | cut -d'"' -f4)"
  if [ -z "$DEST_CODE" ]; then ok "destroy 200(结算应答在册)"; else no "destroy typed 拒绝: $DEST_CODE"; fi
  mp_state=after-green disk_state "绿腿销毁后状态"
  api GET /api/v1/storage/spaces -
  echo "-- GET spaces(绿腿销毁后;逐字) --"
  printf '%s\n' "$API_OUT"
  GREEN_MGMT="$(printf '%s' "$API_OUT" | python3 -c "import json,sys
d=json.load(sys.stdin)
for s in d.get('spaces',[]):
    if s.get('uid')=='$SPACEUID': print(s.get('management',''))" 2>/dev/null || true)"
  mounted_now=0; mountpoint -q "$MP" 2>/dev/null && mounted_now=1
  mi_row="$(grep 'naslo-2bot' /proc/self/mountinfo 2>/dev/null || true)"
  [ "$mounted_now" = "0" ] && ok "umount 生效(挂载点退场)" || no "挂载点仍在册(mountpoint=$MP)"
  [ -z "$mi_row" ] && ok "mountinfo 零 naslo-2bot 行(挂载证据缺席)" || no "mountinfo 仍有行: $mi_row"
  signed_now="$(members_signed)"
  [ "$signed_now" = "0" ] && ok "双成员 btrfs 签名全部缺席(lsblk 面)" || no "btrfs 签名成员数=$signed_now(应为 0)"
  blk_left=0
  for d in "$D1" "$D2"; do
    blkid -p -o export "$d" >/dev/null 2>&1 && { no "blkid 仍见签名: $d"; blk_left=1; }
  done
  [ "$blk_left" = "0" ] && ok "双成员 blkid 零签名(读回面)"
  [ "$(grep -c 'naslo-2bot' /etc/fstab 2>/dev/null || true)" = "0" ] && ok "fstab 管理行退场(撤条生效)" || no "fstab 仍有管理行"
  [ "$GREEN_MGMT" = "External" ] && ok "空间 released(管理态 Managed→External)" || no "空间管理态=${GREEN_MGMT:-<无行>}(期望 External)"
fi
leg_end "LEG4_RESULT:"

# ---------------- 腿5:拆卸复原+零残留 ----------------
leg_begin "腿5 拆卸复原+零残留(系统 helper 归位/盘面/fstab/端口)"
stop_nasd
mountpoint -q "$MP" 2>/dev/null && run "umount $MP" 0 umount "$MP"
rmdir --ignore-fail-on-non-empty "$MP" 2>/dev/null || true
run "fstab 复原(场景前快照)" 0 cp -f "$FSTAB_SNAP" /etc/fstab
res=0
for d in "$D1" "$D2"; do
  run "wipefs -a $d" 0 wipefs -a "$d" || res=1
done
kill -TERM "$HELPER_PID" 2>/dev/null && wait "$HELPER_PID" 2>/dev/null || true; HELPER_PID=""
if [ "$SYSTEM_HELPER_WAS_ACTIVE" = "active" ]; then
  run "系统 nas-helper.service 复原(start)" 0 systemctl start nas-helper.service
  wait_for "系统 nas-helper socket 归位" 20 bash -c '[ -S /run/naslo/helper.sock ]'
else
  note "系统 nas-helper 进入时非 active:按发现态保持"
  wait_for "场景 helper socket 退场" 20 bash -c '[ ! -S /run/naslo/helper.sock ]'
fi
if has '^md[0-9]+ :' "$(cat /proc/mdstat)"; then no "/proc/mdstat 仍见阵列"; else ok "/proc/mdstat 零阵列残留"; fi
res_sig=0
for d in "$D1" "$D2"; do
  s="$(lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')"
  [ -n "$s" ] && { no "盘面残留签名: $d ($s)"; res_sig=1; }
done
[ "$res_sig" = "0" ] && ok "NASDISK1/2 盘面零签名残留"
[ "$(grep -c 'naslo-2bot' /etc/fstab)" = "0" ] && ok "fstab 零管理行残留" || no "fstab 仍有 naslo-2bot 行"
[ "$(ss -ltn | grep -c ':18090')" = "0" ] && ok "场景端口零监听残留" || no "场景端口仍被监听"
SYSTEM_NASD_NOW="$(systemctl is-active nasd.service 2>/dev/null || true)"
[ "$SYSTEM_NASD_NOW" = "$SYSTEM_NASD_WAS_ACTIVE" ] \
  && ok "系统 nasd.service 复核:与进入时一致($SYSTEM_NASD_NOW,全程未受影响)" \
  || no "系统 nasd.service 状态漂移:$SYSTEM_NASD_WAS_ACTIVE → $SYSTEM_NASD_NOW"
leg_end "LEG5_RESULT:"

echo
echo "remote summary: ok=$PASS fail=$FAIL"
exit 0
REMOTE_PAYLOAD_EOF
} > "$remote_script"
chmod 755 "$remote_script"

node_python="$(r 'command -v python3 >/dev/null 2>&1 && echo yes || echo no')"
if [ "$node_python" != "yes" ]; then
  echo "node: python3 缺席,按先例安装(判定解析依赖)"
  r 'sudo apt-get update -qq && sudo apt-get install -y python3' || { echo "python3 安装失败,停"; exit 2; }
fi
node_setpriv="$(r 'command -v setpriv >/dev/null 2>&1 && echo yes || echo no')"
if [ "$node_setpriv" != "yes" ]; then
  echo "node: setpriv 缺席(Debian 13 util-linux 自带;缺席即停,不换姿势)"
  exit 2
fi

scp -q "${SSH_OPTS[@]}" "$remote_script" "$remote:/tmp/naslo-2bot/remote.sh"

echo "-- run: sudo bash /tmp/naslo-2bot/remote.sh --"
set +e
./vm exec "$node" "sudo bash /tmp/naslo-2bot/remote.sh" 2>&1 | tee -a "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "sudo rm -rf /tmp/naslo-2bot /tmp/naslo-2bot-data" 2>/dev/null || true

verdict=PASS
declare -a legs=(
  "LEG1_RESULT:|腿1 前置与范围闸"
  "LEG2_RESULT:|腿2 装配+BTRFS_RAID1 创建 200+APPLIED(销毁基线世界)"
  "LEG3_RESULT:|腿3 红腿:修复前销毁链未达成清洁销毁(逐字在案)"
  "LEG4_RESULT:|腿4 绿腿:修复后销毁链 umount 生效+双成员签名缺席+released"
  "LEG5_RESULT:|腿5 拆卸复原+零残留"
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
echo "evidence: $build/(HEAD/快照+二进制+sha256+场景载荷归档) head=$head_rev"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (5/5 legs, node=$node ip=$ip, head=$head_rev) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上;红轮 FAIL 即先红证据) =="
fi

if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
