#!/usr/bin/env bash
# agg-privileged-vertical.sh — naslo-0o2m「冗余创建链两进程过缝 + boot 对账
# 实机腿」VM 场景(两进程形态;两段式:A 段创建腿 + 宿主优雅重启,B 段
# zfs boot 对账 + 销毁族缺席契约钉测)。
#
# 形态(naslo-mht4 两进程拓扑):contentd(loopback 8091 API)+ nas-manager
# (8092 服务令牌面)+ nas-helper(root 特权动作)为节点已安装栈
# (install.sh 装四程序,幂等);管理员会话经配置重置+首装向导现场建立。
# 冗余/聚合创建链经 contentd 同源代理 /api/v1/manager/storage/* 以管理员
# 会话驱动:Manager admin 门逐请求核验 → storageforward 转发 Core 的
# chains/create-redundant → Core 域链(RedundantSpaceCreator:串行闸/逐成员
# 四拒腿/收据核算/写后必观察/台账单点)→ storage-host 宿主腿回取观察、
# 经 agg/call 腿的封闭类白名单把创建效应投给 nas-helper 的
# storage.agg.<class> 受控动作族(root 执行)。
#
# ⚠ 执行需用户指令 + 破坏性门:本场景对节点数据盘(NASDISK1..9)经产品链
#   执行 mkfs.btrfs / mdadm --create / pvcreate/vgcreate/lvcreate /
#   zpool create(聚合效应),经 nas-helper 真实编辑 /etc/fstab 与挂载
#   (btrfs/md/lvm/mergerfs 腿),并真实消费九块盘;A/B 两段之间由宿主侧
#   优雅重启节点一次。按 tests/vm/AGENTS.md 红线,NASLO_STORAGE_ACK=1
#   放行(缺省 exit 2,不触任何节点)。
#   重跑(naslo-zq3u 起):场景收尾经产品销毁族删自建空间(块/FUSE 面
#   A 段腿9、zfs 面 B 段腿10),九盘回零签名、零绑定——多轮重跑残留注册
#   零累积,无需 labelclear 清场。异常中止后的清场仍用
#   `zpool labelclear -f <成员盘>`(sudo,节点侧;zfs 成员标签对 lsblk/blkid
#   不可见,zpool create 无 -f 拒绝——产品语义=zfs-vertical leg9)。
#
# 布局登记(九盘;本票裁决,如实陈述取舍):
#   D1/D2 BTRFS_RAID1、D3/D4 MDADM_RAID1(ext4)、D5/D6 LVM_LINEAR(ext4)、
#   D7 ZFS_SINGLE、D8/D9 ZFS_MIRROR、mergerfs 分支在根文件系统。
#   五后端创建腿全保留(原 nasd 时代场景同集):受控安装成本 = mergerfs
#   一包(apt 硬钉 2.40.2-5,mergerfs-vertical 先例;mdadm/btrfs/lvm2/zfs
#   在 zfs 档 golden 在册);ZFS_SINGLE 是相对原场景的新增腿(热插 disk9,
#   布局从 D7/D8 mirror 改为 D7 single + D8/D9 mirror)——票面验收要求
#   ZFS_SINGLE 与 ZFS_MIRROR 双布局覆盖。无静默缩水。
#
# B 段语义(naslo-rtam boot 对账的实机首验 + 本票销毁族缺席契约):
#   重启后 contentd.service 自起,Start boot 清点段驱动 ZFSBootReconciler
#   (naslo-rtam 两进程接线):池跨重启缺席 → 受控 cachefile 导入 →
#   canmount=noauto 数据集显式挂载恢复 → journal 逐字留痕
#   ("zfs boot reconcile restored the drifted mount of … ; the row keeps
#   MOUNTED")。销毁族(destroy-precheck/destroy-plan/destroy)在两进程
#   装配仍是钉死的缺席——501 NOT_IMPLEMENTED,缺席词逐字见 mkfs-vertical
#   腿5 同款契约;本场景 B 段以「501+缺席词形逐字+零变更探针」钉住它
#   (族落地后本段改回真销毁验收,naslo-eh4/yoj9 配方)。
#
# 腿清单(判词逐字 LEGn_RESULT: PASS/FAIL):
#   A 段:
#   腿1 前置与范围闸(含受控安装):HEAD sha/传输 sha256、工具版本逐字
#       (mdadm/btrfs/lvm/zfs)、/var/tmp 非 tmpfs(两段间接力事实存续)、
#       NASDISK1..9 裸盘范围闸、mergerfs+attr apt 受控安装(硬钉
#       2.40.2-5)、mdstat/VG/zpool 诚实空集、三服务进入态;
#   腿2 栈绿 + 会话 + 分类呈现 + 方案面三目标:三服务 active;helper
#       journal 受控腿全集(创建链 16 类 + boot 链独立 2 类);配置重置+向导完成
#       +管理员登录(200);GET disks 分类词逐字(virtio→standard,
#       sharedAccess=false);plan:SINGLE_DISK_PROTECTION 出
#       BTRFS_FILESYSTEM+MDADM_ARRAY+ZFS_MIRROR,CAPACITY_FIRST 出
#       LVM_VOLUME+MERGERFS_MOUNT,DUAL_DISK_PROTECTION 出 ZFS_RAIDZ2
#       (能力声明按 helper 在册动作现取——本票方案面扩声明的实机面);
#   腿3 BTRFS_RAID1 × NASDISK1/2 → 200+APPLIED+收据;btrfs show/lsblk 认账;
#   腿4 MDADM_RAID1 × NASDISK3/4(ext4)→ detail/mdstat/fstab 认账;
#   腿5 LVM_LINEAR × NASDISK5/6(ext4)→ vgs/lvs/pvs 认账;
#   腿6 ZFS_SINGLE × NASDISK7 → 200+MOUNTED+收据(池 GUID;fstab 如实
#       空串);zpool list GUID 同收据;mountinfo fstype=zfs+source=数据集;
#       zfs get mounted=yes/canmount=noauto/mountpoint 逐字;成员
#       zfs_member 词形;写读;台账行(DB 直读);
#   腿7 ZFS_MIRROR × NASDISK8/9 → 同腿6 词形(mirror 组词;成员双盘);
#   腿8 MERGERFS_AGGREGATE(分支=根 fs 两目录)→ 200+APPLIED+收据
#       (fsname);mountinfo fstype=fuse.mergerfs+source=fsname;fstab 行;
#       写读+分支落盘;台账行;
#   腿9 创建后方案诚实呈现 + 复位保留 zfs 世界:八成员全消费后
#       SINGLE_DISK_PROTECTION 空集(无 unsupported 签字);CAPACITY_FIRST
#       仍答 MERGERFS;卸载块/FUSE 挂载、fstab 复原、md/LVM 拆卸、
#       wipefs D1..D6;zfs 世界保留(双池/数据集挂载/cachefile/全局 cache
#       零受管条目/台账与接力事实在册);
#   [宿主] 优雅重启节点(唯一世界漂移源;两进程栈随 systemd 自起);
#   B 段:
#   腿10 boot 对账实机首钉(naslo-rtam)+ 销毁族缺席契约 + 终态:
#       三服务自起 active → journalctl -u contentd 的 zfs boot reconcile
#       逐字留痕(双池 restored the drifted mount … the row keeps
#       MOUNTED)→ zpool 在册+GUID 同台账 → mountinfo fstype=zfs 复钉 →
#       同库口令重登 + GET spaces 双 zfs 空间在册 + DB 直读 MOUNTED →
#       销毁族真销毁验收(naslo-zq3u;mkfs-vertical 腿5 同法):precheck
#       200(池 GUID 身份重验)→ plan 200(锚+成员集)→ 空锚 428/错锚
#       409 零效应 → 双池逐个确认放行 200 External → 池缺席/数据集挂载
#       退场/成员 zfs_member 签名缺席/台账记录行退役 → 数据集写读 →
#       全残留复核(九盘零签名零绑定零在管空间=终态)。
#
# 结束态(如实登记;naslo-zq3u 收尾纪律):零在管空间、零绑定、九盘零
#   签名(块/FUSE 面 A 段腿9 产品销毁+物理复原;zfs 面 B 段腿10 产品销毁
#   池与成员)——多轮重跑残留注册零累积。
#
# 凭证纪律:管理员口令节点侧随机生成,只存在于 root-only 接力文件
#   (/var/tmp/naslo-agg/.admin-pw,0600)与 argon2id 库,不进日志、不回传
#   宿主、不入 git;bootstrap token 一次性。
#
# 红线:不调用 reset*/crash/FORCE=1 image-build(nas-recovery reset 是产品
#   配置面,不是 lab 破坏性命令);lab 电源态照 mkfs-vertical 先例——发现
#   关机则 own up/down 周期,发现运行中则退出时不改电源态。节点档位闸:
#   profile/golden 必须 = zfs/nas-zfs,不符拒绝执行(档位切换是 reset
#   system 级决定,场景不代跑,不代跑 reset --profile zfs)。服务触碰 =
#   零(生产单元全程在位;配置重置经产品路径做一次 contentd 重启)。
#
# 预计时长:lab 已运行约 15~22 分钟(五链创建+一次重启+boot 对账+缺席契约)。
#
# 用法:NASLO_STORAGE_ACK=1 tests/vm/scenarios/agg-privileged-vertical.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/agg-privileged-vertical-$ts"
log="$vm_dir/build/agg-privileged-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario agg-privileged-vertical (naslo-0o2m 两进程), node: $node, ts: $ts =="

test_pass="aggp-$(date +%s)-$RANDOM-$RANDOM"

if [ "${NASLO_STORAGE_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含真实 fstab 编辑、mergerfs FUSE 挂载与九盘消费创建链"
  echo "        (聚合效应经产品链真实落地)。按 tests/vm/AGENTS.md 红线,执行需"
  echo "        用户指令:NASLO_STORAGE_ACK=1 重新运行。放行也不改变载荷范围闸:"
  echo "        仅 serial=NASDISK* 且当前裸盘可触,不符即拒绝。"
  exit 2
fi

for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

head_rev="$(cd "$repo" && git rev-parse HEAD)"
worktree_dirty="$(cd "$repo" && git status --porcelain | wc -l | tr -d ' ')"
echo "head: $head_rev(git archive 快照 + 工作树 Go 叠加;工作树脏行数=$worktree_dirty)"

# ── 档位闸:节点必须在 zfs 档(golden nas-zfs;zfs 工具与五盘打底)──────
node_line="$(./vm status 2>/dev/null | awk -v n="$node" '$1==n{print}')"
echo "node line: $node_line"
printf '%s' "$node_line" | grep -q "profile=zfs" || { echo "节点 $node 不在 zfs 档 — ./vm reset --profile zfs system 是 reset 级决定,场景不代跑;停"; exit 2; }
printf '%s' "$node_line" | grep -q "golden=nas-zfs" || { echo "节点 $node golden ≠ nas-zfs — 档位闸拒绝;停"; exit 2; }

# ── lab 电源态(mkfs-vertical 先例:运行中则不动电源)──────────────────
was_down=0
if printf '%s' "$node_line" | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi
if [ "$was_down" -eq 1 ]; then
  ./vm up --profile zfs || { echo "./vm up 被拒(内存预飞/golden 缺失等)— 不绕过,场景留给资源可用时再跑"; exit 2; }
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity(证据轮开头身份登记)--"
./vm identity "$node" || true

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"

# ── 数据盘 6..9 热插(--persistent;运行时状态,不回落,逐字披露)──────
# zfs 档 profile 打底 5 盘(D1..5);范围闸核验九盘:D1/D2 btrfs、D3/D4
# mdadm、D5/D6 lvm、D7 zfs single、D8/D9 zfs mirror。
echo "-- 数据盘 6..9 热插(幂等) --"
for n in 6 7 8 9; do
  if ./vm exec "$node" "ls /dev/disk/by-id/ 2>/dev/null | grep -q 'NASDISK$n'"; then
    echo "  disk$n: 已在册(跳过)"
  else
    echo "  disk$n: 热插中…"
    ./vm disk plug "$node" "disk$n" || { echo "disk$n 热插失败,停"; exit 2; }
  fi
done
./vm exec "$node" 'lsblk -o NAME,SERIAL | grep -o "NASDISK[0-9]" | sort -u' || true

# ── 构建:HEAD 快照 + 工作树 Go 叠加 → 四程序静态交叉编译 ──────────────
# mkfs-vertical 同口径:HEAD 之上叠加工作树全部在途 Go 状态(命中为零时
# 是空操作);两进程栈四程序同构建,install.sh 幂等装栈。
snapshot="$build/src-head"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
overlaid=0
while IFS= read -r f; do
  [ -n "$f" ] || continue
  case "$f" in
    *.go|go.mod|go.sum) ;;
    *) continue ;;
  esac
  mkdir -p "$snapshot/$(dirname "$f")"
  cp "$repo/$f" "$snapshot/$f"
  overlaid=$((overlaid+1))
done < <(cd "$repo" && git ls-files -om --exclude-standard -- '*.go' go.mod go.sum)
echo "build: HEAD 快照 + 工作树叠加 $overlaid 个 Go 文件(零命中 = 纯 HEAD)"
for t in contentd nas-manager nas-helper nas-recovery; do
  ( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
      go build -trimpath -buildvcs=false -o "$vm_dir/build/$t" "./cmd/$t" ) \
    || { echo "构建失败($t),停"; exit 2; }
done

echo "-- 打包安装件(scripts + systemd 单元 + bin) --"
pkg="$vm_dir/build/naslo-install-pkg"
rm -rf "$pkg"
mkdir -p "$pkg/systemd" "$pkg/bin"
cp "$repo/scripts/install.sh" "$repo/scripts/uninstall.sh" "$pkg/"
cp "$repo/scripts/systemd/"*.service "$pkg/systemd/"
for t in contentd nas-manager nas-helper nas-recovery; do
  cp "$vm_dir/build/$t" "$pkg/bin/$t"
done
echo "-- 产物指纹(取证) --"
sha256sum "$pkg/bin/"* | tee -a "$log"

cat > "$vm_dir/build/naslo-agg-legs.sh" <<'AGG_EOF'
#!/usr/bin/env bash
# naslo-0o2m agg-privileged-vertical 腿本体(两段式;NASLO_PHASE=A|B)。
# 参数:<测试口令>。root 运行。判据全部独立读回:zpool/zfs/mountinfo/
# lsblk/fstab/sqlite3/HTTP 信封逐字,ACK 不算证据。
set -u
PASS="${1:?usage: legs.sh <test-password>}"
PHASE="${NASLO_PHASE:-A}"
BASE=http://127.0.0.1:8091
CORE_DB=/var/lib/naslo-content/naslo.db
PRINCIPALS=/var/lib/naslo-content/principals.json
RELAY=/var/tmp/naslo-agg
mkdir -p "$RELAY" && chmod 700 "$RELAY"   # 接力目录自足创建(0o2m 首轮实机:缺席令全部重定向/体文件失败)
FACTS="$RELAY/facts.env"
PWFILE="$RELAY/.admin-pw"
JAR="$RELAY/cookies.jar"
FSTAB_SNAP="$RELAY/fstab.orig"
SP_ROOT=/srv/spaces
MP_B=$SP_ROOT/agg-btrfs
MP_M=$SP_ROOT/agg-md
MP_L=$SP_ROOT/agg-lvm
MP_Z1=$SP_ROOT/agg-zfs-single
MP_Z2=$SP_ROOT/agg-zfs-mirror
MP_F=$SP_ROOT/agg-mfs
BR1=/srv/agg-b1
BR2=/srv/agg-b2
PASS_COUNT=0; FAIL_COUNT=0; LEG_BASE=0; SCOPE_OK=1

ok(){ PASS_COUNT=$((PASS_COUNT+1)); printf '  [ok] %s\n' "$*"; }
no(){ FAIL_COUNT=$((FAIL_COUNT+1)); printf '  [FAIL] %s\n' "$*"; }
note(){ printf '  [note] %s\n' "$*"; }
run(){ local d="$1" w="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  [ -n "$out" ] && printf '%s\n' "$out"
  if [ "$rc" -eq "$w" ]; then ok "$d (rc=$rc)"; else no "$d (rc=$rc != want=$w)"; fi
  return 0; }
has(){ printf '%s\n' "$2" | grep -qE -- "$1"; }
leg_begin(){ LEG_BASE=$FAIL_COUNT; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL_COUNT" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }
wait_for(){ local d="$1" t="$2"; shift 2
  local a="$SECONDS"
  while :; do
    if "$@" >/dev/null 2>&1; then ok "$d($((SECONDS-a))s 内达成)"; return 0; fi
    if [ "$((SECONDS-a))" -ge "$t" ]; then no "$d(${t}s 内未达成)"; return 0; fi
    sleep 2
  done; }

disk_by_id(){ local n="$1" p
  p="/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK$n"
  if [ -e "$p" ]; then printf '%s\n' "$p"; return 0; fi
  for p in /dev/disk/by-id/scsi-*NASDISK"$n"; do
    if [ -e "$p" ]; then note "by-id 形态与预期不同: $p(逐字在案,按实际引用继续)"; printf '%s\n' "$p"; return 0; fi
  done
  return 1; }

api(){ # api <method> <path> <bodyfile|->  → API_OUT/API_HTTP(两进程:storage
  # 走 contentd 同源代理 /api/v1/manager/*;身份/向导面是 Core 直面)
  local m="$1" pth="$2" bf="$3"
  local csrf="" args=(-sS --max-time 240 -X "$m" -c "$JAR" -b "$JAR")
  if [ "$m" != GET ] && [ -f "$JAR" ]; then
    csrf="$(awk '$6=="naslo_csrf"{print $7}' "$JAR" | tail -1)"
    [ -n "$csrf" ] && args+=(-H "X-CSRF-Token: $csrf")
  fi
  if [ "$bf" != "-" ]; then args+=(-H "Content-Type: application/json" --data-binary @"$bf"); fi
  API_OUT="$(curl "${args[@]}" "$BASE$pth" 2>&1)"; API_RC=$?
  return 0; }

jget(){ printf '%s' "$API_OUT" | python3 -c "import json,sys; d=json.load(sys.stdin); print(d.get('$1',''))"; }

stop_scenario_arrays(){ local m
  for m in $(awk '/^md[0-9]+ :/{print $1}' /proc/mdstat 2>/dev/null); do
    mdadm --stop "/dev/$m" >/dev/null 2>&1 || true
  done; }

stop_scenario_lvm(){ local vg m
  for vg in $(vgs --noheadings -o vg_name 2>/dev/null | tr -d ' '); do
    case "$vg" in naslo-*) vgchange -an "$vg" >/dev/null 2>&1 || true
      wipefs -a "/dev/$vg/data" >/dev/null 2>&1 || true
      for m in $(pvs --noheadings -o pv_name -S "vg_name=$vg" 2>/dev/null | tr -d ' '); do
        dd if=/dev/zero of="$m" bs=1048576 seek=0 count=256 2>/dev/null || true
      done
      lvremove --yes "$vg/data" >/dev/null 2>&1 || true
      vgremove --yes "$vg" >/dev/null 2>&1 || true
      for m in $(pvs --noheadings -o pv_name -S "vg_name=$vg" 2>/dev/null | tr -d ' '); do
        wipefs -a "$m" >/dev/null 2>&1 || true
      done;;
    esac
  done; }

# 通用创建腿:create <bodyfile>(create-redundant 全链;应答逐字,收据
# 字段落 API_OUT;调用方接着做独立读回)。
create_leg(){ # create_leg <bodyfile>
  # SERVER_BUSY(代理层应答头超时折叠词)不重试:创建的命运未知——效应
  # 可能已在宿主落地(实测:zfs 镜像链超时后池仍在生长),盲重发=二次
  # 格式化风险(纪律 4/6)。如实在证后 FAIL,由执行轮观察清理。
  api POST /api/v1/manager/storage/spaces/create-redundant "$1"
  printf '%s' "$API_OUT" | grep -q '"code":"SERVER_BUSY"' \
    && echo "-- create-redundant SERVER_BUSY(代理应答头超时;命运未知不重发)--"
  echo "-- create-redundant 应答(逐字) --"
  printf '%s\n' "$API_OUT"
  if ! printf '%s' "$API_OUT" | grep -q '"backend"'; then
    no "创建未结算(应答无收据)"; return 1
  fi
  return 0; }

# chain_post_retry 是链动词的 SERVER_BUSY 有界重试呼叫(destroy 家族腿
# 共用;未受理词重发安全,typed 拒绝即终)。
chain_post_retry(){ # chain_post_retry <path> <bodyfile-or--> 
  local path="$1" body="$2" attempt
  for attempt in 1 2 3; do
    api POST "$path" "$body"
    printf '%s' "$API_OUT" | grep -q '"code":"SERVER_BUSY"' || break
    echo "-- chain $path SERVER_BUSY(第 ${attempt} 次;有界重试)--"
    sleep 3
  done
}

# fstab 族创建腿的通用验收(收据 + 挂载 + fstab + 台账)。
fstab_family_checks(){ # fstab_family_checks <mountpoint>
  local mp="$1"
  [ "$(jget mountState)" = "APPLIED" ] && ok "mountState=APPLIED(挂载结算生效)" || no "mountState=$(jget mountState)"
  [ -n "$(jget backendIdentity)" ] && ok "收据 backendIdentity=$(jget backendIdentity)" || no "收据 backendIdentity 缺席"
  [ -n "$(jget fsUuid)" ] && ok "fsUuid 在册" || no "fsUuid 缺席"
  [ -n "$(jget spaceUid)" ] && ok "spaceUid 在册" || no "spaceUid 缺席"
  [ -n "$(jget fstabBackupPath)" ] && ok "fstabBackupPath 在册($(jget fstabBackupPath))" || no "fstabBackupPath 缺席"
  mountpoint -q "$mp" && ok "聚合设备真实挂载在册($mp)" || no "$mp 未挂载"
  grep -qF "$mp" /etc/fstab && ok "fstab 管理行在册" || no "fstab 管理行缺席"
  return 0; }

# zfs 创建腿的通用验收(收据词形 + zpool/mountinfo/zfs get 独立读回)。
# 参数 <mountpoint> <expect-members-N>;成员读回另在腿内做。
zfs_family_checks(){ # zfs_family_checks <mountpoint>
  local mp="$1"
  [ "$(jget backend)" = "zfs" ] && ok "收据 backend=zfs" || no "收据 backend=$(jget backend)"
  [ "$(jget mountState)" = "MOUNTED" ] && ok "mountState=MOUNTED(zfs 意图记录结算词;非 fstab APPLIED)" || no "mountState=$(jget mountState)"
  [ -n "$(jget backendIdentity)" ] && ok "收据 backendIdentity=池 GUID($(jget backendIdentity),十进制词形)" || no "池 GUID 缺席"
  [ "$(jget fsUuid)" = "$(jget backendIdentity)" ] && ok "绑定 fsUuid=池 GUID(身份事实同源)" || no "fsUuid≠GUID"
  printf '%s' "$(jget deviceRef)" | grep -qE '^nsl-[0-9a-f]{16}/data$' \
    && ok "收据 deviceRef=数据集词($(jget deviceRef);nsl-16hex/data 产品词形)" \
    || no "deviceRef 词形外: $(jget deviceRef)"
  [ -z "$(jget fstabBackupPath)" ] && ok "fstabBackupPath 如实空串(zfs 不走 fstab,naslo-bene 放行)" || no "fstabBackupPath 非空"
  [ -n "$(jget mountUid)" ] && ok "mountUid 在册(zfs 意图记录)" || no "mountUid 缺席"
  grep -qF "$mp" /etc/fstab && no "fstab 出现 zfs 管理行(词表外不应落盘)" || ok "fstab 零 zfs 行(zfs 在 fstab 词表外)"
  local dataset; dataset="$(jget deviceRef)"
  echo "-- zpool list -H -o name,guid(逐字) --"
  ZP="$(zpool list -H -o name,guid 2>&1)"; printf '%s\n' "$ZP" | sed 's/^/    /'
  if printf '%s' "$ZP" | awk -v g="$(jget backendIdentity)" 'BEGIN{f=0} $2==g{f=1} END{exit f?0:1}'; then
    ok "zpool list 读回 GUID 与收据一致(受控 cachefile 在册证据)"
  else
    no "zpool list 缺收据 GUID"
  fi
  echo "-- /proc/self/mountinfo zfs 条目(逐字;域面 observeZFSMount 消费同表) --"
  MINFO="$(grep -w zfs /proc/self/mountinfo | grep -F "$mp" || true)"
  printf '%s\n' "$MINFO" | sed 's/^/    /'
  if printf '%s' "$MINFO" | grep -qE " - zfs $dataset "; then
    ok "mountinfo fstype=zfs + source=数据集词 逐字在案(挂载点 $mp)"
  else
    no "mountinfo 缺 fstype=zfs 条目(source=数据集)"
  fi
  echo "-- zfs get -H -p -o value mounted/canmount/mountpoint(逐字) --"
  local prop v
  for prop in mounted canmount mountpoint; do
    v="$(zfs get -H -p -o value "$prop" "$dataset" 2>&1)"
    printf '    %s=%s\n' "$prop" "$v"
    case "$prop" in
      mounted)   [ "$v" = "yes" ] && ok "mounted=yes 逐字在案(Provider 写后读回同词)" || no "mounted=$v(期望 yes)" ;;
      canmount)  [ "$v" = "noauto" ] && ok "canmount=noauto(数据集模板 fence;boot 腿恢复动词的前提)" || no "canmount=$v" ;;
      mountpoint)[ "$v" = "$mp" ] && ok "mountpoint=产品挂载点(受控挂载面)" || no "mountpoint=$v" ;;
    esac
  done
  return 0; }

zfs_member_checks(){ # zfs_member_checks <成员盘...>
  local zm=0 d ft
  for d in "$@"; do
    ft="$(lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')"
    echo "    $d fstype=[$ft]"
    [ "$ft" = "zfs_member" ] && zm=$((zm+1))
  done
  [ "$zm" = "$#" ] && ok "成员盘 zfs_member 词形在册($#/$#;扫描面观察的实机同源)" \
    || no "成员 zfs_member 计数=$zm/$#"
  return 0; }

db_scalar(){ # db_scalar <sql>(台账直读;Content Core 库,naslo 属主)
  sudo -u naslo sqlite3 -cmd '.timeout 3000' "$CORE_DB" "$1" 2>/dev/null; }

D1="$(disk_by_id 1 || true)"; D2="$(disk_by_id 2 || true)"; D3="$(disk_by_id 3 || true)"
D4="$(disk_by_id 4 || true)"; D5="$(disk_by_id 5 || true)"; D6="$(disk_by_id 6 || true)"
D7="$(disk_by_id 7 || true)"; D8="$(disk_by_id 8 || true)"; D9="$(disk_by_id 9 || true)"

if [ "$PHASE" = "B" ]; then
  # ══════════════ B 段:腿10 boot 对账 + 销毁族缺席契约 + 终态 ══════════════
  echo "== B 段:重启后世界(逐字) =="
  # shellcheck source=/dev/null
  [ -f "$FACTS" ] && . "$FACTS" || { echo "LEG10_RESULT: FAIL(接力事实缺席)"; exit 0; }
  leg_begin "腿10 boot 对账实机首钉(naslo-rtam)+ 销毁族缺席契约 + 终态"

  echo "-- 三服务自起态(逐字) --"
  for svc in contentd nas-manager nas-helper; do
    st="$(systemctl is-active "$svc.service" 2>/dev/null || true)"
    echo "    $svc=$st"
    [ "$st" = "active" ] && ok "$svc 自起 active(两进程栈随 systemd 复位)" || no "$svc 未自起($st)"
  done
  wait_for "contentd /healthz 200" 60 bash -c "curl -sS -o /dev/null -w '%{http_code}' '$BASE/healthz' | grep -q 200"

  echo "-- contentd journal 的 zfs boot reconcile 行(逐字;naslo-rtam 实机首钉) --"
  BOOT_LOG="$(journalctl -u contentd.service --no-pager --since -10min 2>/dev/null || true)"
  printf '%s\n' "$BOOT_LOG" | grep "zfs boot reconcile" | sed 's/^/    /' || true
  restored=0
  for pool in "$POOL1" "$POOL2"; do
    if printf '%s' "$BOOT_LOG" | grep -F "zfs boot reconcile restored the drifted mount of" | grep -qF "(pool $pool)"; then
      ok "boot 对账 RESTORED 词逐字在案(pool $pool;cachefile 导入+GUID 重验+canmount=noauto 数据集恢复;行保持 MOUNTED)"
      restored=$((restored+1))
    else
      no "boot journal 缺 $pool 的 RESTORED 词(zfs boot reconcile restored the drifted mount … (pool $pool))"
    fi
  done
  [ "$restored" = 2 ] || note "boot journal 全部 reconcile 行已逐字留证(上方);结局词与行状态是契约面"

  echo "-- 重启后 zpool(boot 腿应已按受控 cachefile 导入) --"
  ZPOOL_OUT="$(zpool list -H -o name,guid 2>&1)"; printf '%s\n' "$ZPOOL_OUT" | sed 's/^/    /'
  for pair in "$POOL1:$GUID1" "$POOL2:$GUID2"; do
    pn="${pair%%:*}"; pg="${pair#*:}"
    if printf '%s' "$ZPOOL_OUT" | grep -qF "$pg"; then
      ok "zpool list 池在册且 GUID 与台账一致($pn/$pg;cachefile 导入实机认账)"
    else
      no "zpool list 缺台账 GUID 池($pn/$pg)"
    fi
  done
  echo "-- 重启后 mountinfo zfs 条目(词形复钉;逐字) --"
  MINFO_Z="$(grep -w zfs /proc/self/mountinfo | grep -E "$MP_Z1|$MP_Z2" || true)"
  printf '%s\n' "$MINFO_Z" | sed 's/^/    /'
  for pair in "$MP_Z1:$DATASET1" "$MP_Z2:$DATASET2"; do
    mp="${pair%%:*}"; ds="${pair#*:}"
    row="$(grep -w zfs /proc/self/mountinfo | grep -F "$mp" || true)"
    printf '%s\n' "$row" | sed 's/^/    /'
    if printf '%s' "$row" | grep -qE " - zfs $ds "; then
      ok "mountinfo fstype=zfs + source=数据集词($ds @ $mp;重启后复钉)"
    else
      no "mountinfo 缺 fstype=zfs 条目($ds @ $mp)"
    fi
  done

  echo "-- 同库口令重登 + 台账读回(两进程台账在 Core 库) --"
  b_pw="$(cat "$PWFILE")"
  LOGIN_BODY="$RELAY/login-b.json"
  printf '{"loginName":"admin","password":"%s"}' "$b_pw" > "$LOGIN_BODY"; chmod 600 "$LOGIN_BODY"
  rm -f "$JAR"
  api POST /api/v1/login "$LOGIN_BODY"
  rm -f "$LOGIN_BODY"
  echo "    login: $(printf '%s' "$API_OUT" | head -c 120)…"
  if printf '%s' "$API_OUT" | grep -q '"uid"'; then
    ok "同库口令重登 200(B 段会话建立;值不进日志)"
  else
    no "login 未建档"; echo "LEG10_RESULT: FAIL"; exit 0
  fi
  api GET /api/v1/manager/storage/spaces -
  printf '%s' "$API_OUT" | grep -qF "$SPACE1" && ok "GET spaces 台账含 zfs 空间1($SPACE1;重启后台账存续)" \
    || no "GET spaces 缺 zfs 空间1($SPACE1)"
  printf '%s' "$API_OUT" | grep -qF "$SPACE2" && ok "GET spaces 台账含 zfs 空间2($SPACE2)" \
    || no "GET spaces 缺 zfs 空间2($SPACE2)"
  s1="$(db_scalar "SELECT state FROM storage_zfs_pool_records WHERE pool_guid='$GUID1';")"
  s2="$(db_scalar "SELECT state FROM storage_zfs_pool_records WHERE pool_guid='$GUID2';")"
  echo "    DB zfs records: guid1=$s1 guid2=$s2"
  [ "$s1" = "MOUNTED" ] && [ "$s2" = "MOUNTED" ] \
    && ok "DB 直读双池记录 MOUNTED(CAS 对账词;naslo-rtam 台账面)" \
    || no "DB zfs 记录状态漂移($s1/$s2)"

  echo "-- 数据集写读(恢复后的受管挂载;逐字) --"
  echo "boot-$(date +%s)" > "$MP_Z1/probe-b.txt" 2>/dev/null \
    && grep -q "^boot-" "$MP_Z1/probe-b.txt" && ok "数据集写读逐字一致($MP_Z1/probe-b.txt)" \
    || no "数据集写读失败($MP_Z1)"

  echo "-- 销毁族真销毁验收(naslo-zq3u;mkfs-vertical 腿5 同法,zfs 半边) --"
  # zfs 销毁链:预检=池 GUID 身份重验(zfsDestroyer.Preview),无卸载腿
  # (zpool destroy 自带),成员擦除逐分区 zfs_member 签名缺席。双池逐个
  # 走全链;拒绝臂(空锚/错锚)零效应。
  destroy_zfs_space() { # destroy_zfs_space <space_uid> <guid> <pool> <tag> <suffix>
    local uid="$1" guid="$2" pool="$3" tag="$4" tag_suffix="$5" pre plan anchor ans rc sig
    chain_post_retry "/api/v1/manager/storage/spaces/$uid/destroy-precheck" -
    pre="$API_OUT"
    echo "    $tag precheck=$(printf '%s' "$pre" | head -c 200)…"
    [ "$(printf '%s' "$pre" | grep -o '"code":"[A-Z_]*"' | head -1 | cut -d'"' -f4)" = "" ] \
      && ok "$tag destroy-precheck 200(四拒腿放行)" \
      || { no "$tag destroy-precheck 未放行(逐字见上)"; return 1; }
    printf '%s' "$pre" | grep -qF '"identity":"VERIFIED"' \
      && ok "$tag precheck 身份=VERIFIED(池 GUID 重验同义)" || no "$tag precheck 身份词漂移"
    printf '%s' "$pre" | grep -qF "\"fsUuid\":\"$guid\"" \
      && ok "$tag precheck fsUuid=台账 GUID" || no "$tag precheck fsUuid 失配"
    chain_post_retry "/api/v1/manager/storage/spaces/$uid/destroy-plan" -
    plan="$API_OUT"
    anchor="$(printf '%s' "$plan" | grep -o '"anchor":"[0-9a-f]*"' | head -1 | cut -d'"' -f4)"
    [ "${#anchor}" = 64 ] && ok "$tag plan 决策锚 64hex" || { no "$tag plan 锚词漂移"; return 1; }
    printf '{"anchor":"%s","confirm":false}' "$(printf 'b%.0s' $(seq 64))" > "$RELAY/destroy.json"; chmod 600 "$RELAY/destroy.json"
    api POST "/api/v1/manager/storage/spaces/$uid/destroy" "$RELAY/destroy.json"
    [ "$(printf '%s' "$API_OUT" | grep -o '"code":"[A-Z_]*"' | head -1 | cut -d'"' -f4)" = "PRECONDITION_REQUIRED" ] \
      && ok "$tag unconfirmed 428 PRECONDITION_REQUIRED(确认门零效应)" || no "$tag unconfirmed 词漂移"
    printf '{"anchor":"%s","confirm":true}' "$(printf 'a%.0s' $(seq 64))" > "$RELAY/destroy.json"
    api POST "/api/v1/manager/storage/spaces/$uid/destroy" "$RELAY/destroy.json"
    rm -f "$RELAY/destroy.json"
    [ "$(printf '%s' "$API_OUT" | grep -o '"code":"[A-Z_]*"' | head -1 | cut -d'"' -f4)" = "RESOURCE_VERSION_CONFLICT" ] \
      && ok "$tag 错锚 409 RESOURCE_VERSION_CONFLICT(零效应)" || no "$tag 错锚词漂移"
    local mp_var="MP_Z$tag_suffix" pool_var="POOL$tag_suffix"
    zfs_world_unchanged "$tag refusals" "${!mp_var}" "${!pool_var}"
    printf '{"anchor":"%s","confirm":true}' "$anchor" > "$RELAY/destroy.json"; chmod 600 "$RELAY/destroy.json"
    chain_post_retry "/api/v1/manager/storage/spaces/$uid/destroy" "$RELAY/destroy.json"
    ans="$API_OUT"
    rm -f "$RELAY/destroy.json"
    echo "    $tag destroy=$(printf '%s' "$ans" | head -c 200)…"
    printf '%s' "$ans" | grep -qF '"management":"External"' \
      && ok "$tag 确认放行 200 空间 External" || no "$tag 放行未结算(逐字见上)"
    printf '%s' "$ans" | grep -qF "\"clearedFsUuid\":\"$guid\"" \
      && ok "$tag 收据 clearedFsUuid=池 GUID" || no "$tag 收据词漂移"
    rc=0; zpool list -H -o name 2>/dev/null | grep -qF "$pool" || rc=$?
    [ "$rc" != 0 ] && ok "$tag 池缺席(zpool destroy 落地)" || { no "$tag 池仍在册"; }
    return 0
  }
  zfs_world_unchanged(){ local tag="$1" mp="$2" pool="$3" m z
    grep -w zfs /proc/self/mountinfo | grep -qF "$mp" && m=present || m=absent
    printf '%s' "$(zpool list -H -o name 2>/dev/null)" | grep -qF "$pool" && z=present || z=absent
    echo "    $tag: zfs_mount=$m pool=$z"
    if [ "$m" = present ] && [ "$z" = present ]; then
      echo "${tag}_zero_change=yes"
    else
      echo "${tag}_zero_change=FAIL"; FAIL_COUNT=$((FAIL_COUNT+1))
    fi
  }
  destroy_zfs_space "$SPACE1" "$GUID1" "$POOL1" AGG10-pool1 1
  destroy_zfs_space "$SPACE2" "$GUID2" "$POOL2" AGG10-pool2 2
  echo "-- 双池销毁后世界读回 --"
  grep -w zfs /proc/self/mountinfo | grep -qF "$MP_Z1" \
    && no "数据集1挂载仍在场(池已销毁)" || ok "数据集1挂载退场"
  grep -w zfs /proc/self/mountinfo | grep -qF "$MP_Z2" \
    && no "数据集2挂载仍在场(池已销毁)" || ok "数据集2挂载退场"
  s1="$(db_scalar "SELECT COUNT(*) FROM storage_zfs_pool_records WHERE pool_guid='$GUID1';")"
  s2="$(db_scalar "SELECT COUNT(*) FROM storage_zfs_pool_records WHERE pool_guid='$GUID2';")"
  [ "$s1" = "0" ] && [ "$s2" = "0" ] \
    && ok "DB zfs 记录行退役(结算同事务 WithZFSRecordRemoval)" \
    || no "DB zfs 记录行残留($s1/$s2)"
  nb="$(db_scalar "SELECT COUNT(*) FROM space_bindings;")"
  [ "$nb" = "0" ] && ok "绑定行归零(收尾删自建空间;nova-zq3u 场景纪律)" \
    || no "绑定行残留=$nb"
  rm -f "$RELAY/empty.json"

  echo "-- 全残留复核(九盘零签名零绑定零在管空间=终态;naslo-zq3u 收尾纪律) --"
  echo "-- /proc/mdstat --"; cat /proc/mdstat 2>/dev/null || true
  if has '^md[0-9]+ :' "$(cat /proc/mdstat)"; then no "/proc/mdstat 仍见阵列"; else ok "/proc/mdstat 零阵列残留"; fi
  if vgs --noheadings 2>/dev/null | grep -q naslo-; then no "vgs 仍见 naslo-* VG"; else ok "vgs 零 naslo-* 残留"; fi
  if zpool list -H 2>/dev/null | grep -q .; then no "zpool 仍见受管池"; else ok "zpool 零受管池残留"; fi
  echo "  fstab-agg-rows=[$(grep -c 'agg-' /etc/fstab 2>/dev/null || true)]"
  [ "$(grep -c 'agg-' /etc/fstab 2>/dev/null || true)" = 0 ] && ok "fstab 零管理行残留(A 段腿9 已复原)" || no "fstab 仍有 agg- 行"
  res_sig=0
  for d in "$D1" "$D2" "$D3" "$D4" "$D5" "$D6" "$D7" "$D8" "$D9"; do
    [ -n "$d" ] || continue
    s="$(lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')"
    [ -n "$s" ] && { no "盘面残留签名: $d ($s)"; res_sig=1; }
  done
  [ "$res_sig" = 0 ] && ok "NASDISK1..9 盘面零签名残留(销毁族收尾:成员擦除+物理复原)"
  nsr="$(db_scalar "SELECT COUNT(*) FROM storage_spaces WHERE management != 'External';")"
  [ "$nsr" = "0" ] && ok "台账零在管空间(全部 External 历史)" || no "在管空间残留=$nsr"
  nopen="$(db_scalar "SELECT COUNT(*) FROM storage_destroy_attempts WHERE state != 'SETTLED';")"
  [ "$nopen" = "0" ] && ok "销毁尝试行全 SETTLED(意图保留收口)" || no "开放尝试行=$nopen"
  [ -f /var/lib/naslo-content/zfs/cachefile ] && ok "受控 cachefile 在册(/var/lib/naslo-content/zfs/cachefile;池不进系统全局 cache)" \
    || no "受控 cachefile 缺席"
  leg_end "LEG10_RESULT:"
  echo
  echo "remote summary(B): ok=$PASS_COUNT fail=$FAIL_COUNT"
  exit 0
fi

# ---------------- 腿1:前置与范围闸(含受控安装) ----------------
leg_begin "腿1 前置与范围闸(sha/工具/九盘裸盘/mergerfs 受控安装/持久性)"
for pair in contentd nas-manager nas-helper nas-recovery; do
  [ -x "/usr/local/bin/$pair" ] && ok "传输安装件在册: $pair" || { no "安装件缺席: $pair"; SCOPE_OK=0; }
done
run "mdadm 在册(版本逐字)" 0 mdadm --version
mkfs.btrfs --version 2>&1 | head -1 | while IFS= read -r line; do note "btrfs-progs: $line"; done
lvm version 2>&1 | head -2 | while IFS= read -r line; do note "$line"; done
echo "-- zfs version(逐字;nas-zfs golden 在册证据) --"
ZFS_VER="$(zfs version 2>&1 | head -2)"; printf '%s\n' "$ZFS_VER" | sed 's/^/    /'
if printf '%s' "$ZFS_VER" | grep -qi "zfs"; then ok "zfs 工具面在册"; else no "zfs version 读不出"; SCOPE_OK=0; fi
echo "-- mergerfs 受控安装(不进 golden;mergerfs-vertical 先例) --"
if dpkg-query -W -f='${Status}' mergerfs 2>/dev/null | grep -q "install ok installed"; then
  note "mergerfs 已在册(幂等跳过安装)"
else
  run "apt 索引刷新" 0 apt-get update
  run "mergerfs+attr 安装(Debian trixie 自带)" 0 env DEBIAN_FRONTEND=noninteractive apt-get install -y mergerfs attr
fi
ver="$(dpkg-query -W -f='${Version}' mergerfs 2>/dev/null)"
printf '    mergerfs 包版本(dpkg-query 逐字): %s\n' "$ver"
if [ "$ver" = "2.40.2-5" ]; then
  ok "版本=解析钉死版 2.40.2-5(硬钉;Debian 升版则先复钉解析面再改本判词)"
else
  no "mergerfs 版本漂移: '$ver' ≠ 2.40.2-5(解析 golden 的钉死版)"
fi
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
echo "-- /var/tmp 持久性(两段间接力事实存续;逐字) --"
TMP_FST="$(findmnt -n -o FSTYPE /var/tmp 2>/dev/null | tr -d '[:space:]')"
echo "  findmnt /var/tmp FSTYPE=[$TMP_FST]"
if [ -z "$TMP_FST" ]; then
  ok "/var/tmp 非独立挂载(根文件系统目录;重启存续)"
elif [ "$TMP_FST" = "tmpfs" ]; then
  no "/var/tmp 是 tmpfs — 接力事实跨不过重启,B 段前提不成立"; SCOPE_OK=0
else
  note "/var/tmp 独立挂载 fstype=$TMP_FST(非 tmpfs;按存续前提继续)"
fi
echo "-- zpool 导入面(诚实空集;逐字) --"
ZP0="$(zpool list 2>&1)"; printf '%s\n' "$ZP0" | sed 's/^/    /'
if printf '%s' "$ZP0" | grep -qi "no pools available"; then
  ok "zpool 诚实空集(no pools available)"
else
  no "初始已有池(golden 初始态应为无)"; SCOPE_OK=0
fi
for i in 1 2 3 4 5 6 7 8 9; do
  eval "d=\$D$i"
  [ -n "$d" ] || { no "数据盘 NASDISK$i by-id 发现缺失"; SCOPE_OK=0; continue; }
  case "$d" in
    /dev/disk/by-id/scsi-*NASDISK*) ok "范围闸: NASDISK$i 属 serial=NASDISK*" ;;
    *) no "范围闸拒绝: NASDISK$i 词形 $d"; SCOPE_OK=0 ;;
  esac
  sig="$(lsblk -no FSTYPE,MOUNTPOINT "$d" 2>/dev/null | tr -d '[:space:]')"
  [ -z "$sig" ] && ok "范围闸: NASDISK$i 裸盘(无签名/未挂载)" || { no "NASDISK$i 已有签名/挂载($sig;重跑先 zpool labelclear D7/D8/D9)"; SCOPE_OK=0; }
done
for svc in contentd nas-manager nas-helper; do
  note "系统 $svc.service 进入时状态: $(systemctl is-active "$svc.service" 2>/dev/null || true)(生产单元全程在位)"
done
leg_end "LEG1_RESULT:"
if [ "$SCOPE_OK" != "1" ]; then
  echo; echo "范围闸未通过 — 生产路径腿(2~9)全部不执行(fail closed)"
  for n in 2 3 4 5 6 7 8 9; do echo "LEG${n}_RESULT: FAIL(范围闸未通过)"; done
  exit 0
fi

# ---------------- 腿2:栈绿 + 会话 + 分类呈现 + 方案面三目标 ----------------
leg_begin "腿2 栈绿:三服务 active + helper 受控腿全集 + 重置→向导→管理员会话 + 分类首钉 + 方案面三目标"
for svc in contentd nas-manager nas-helper; do
  st="$(systemctl is-active "$svc.service" 2>/dev/null || true)"
  [ "$st" = "active" ] && ok "$svc.service active(install.sh 栈在位)" || no "$svc.service=$st"
done
echo "-- nas-helper journal 受控腿清单(创建 16 类 + boot 链独立 2 类;逐字) --"
HELPER_ACTIONS="$(journalctl -u nas-helper.service -b --no-pager 2>/dev/null | grep -o 'storage\.agg\.[a-z.]*' | sort -u || true)"
printf '%s\n' "$HELPER_ACTIONS" | sed 's/^/    /'
agg_missing=0
for cls in btrfs.mkfs.fs btrfs.filesystem.show mdadm.create.array mdadm.detail.read \
           lvm.pvcreate.device lvm.vgcreate.group lvm.lvcreate.linear \
           lvm.pvs.report lvm.vgs.report lvm.lvs.report mergerfs.mount.fuse \
           zpool.create.pool zfs.create.dataset zpool.get.read zfs.get.read zfs.mount.dataset \
           zpool.import.pool zfs.list.read; do
  printf '%s' "$HELPER_ACTIONS" | grep -qx "storage.agg.$cls" || { no "helper 受控腿缺席: storage.agg.$cls"; agg_missing=1; }
done
[ "$agg_missing" = 0 ] && ok "helper 受控腿全集在册(创建链 16 类 + boot 链独立 2 类 zpool.import/zfs.list fence;其余 boot 三类与创建链读/挂同表)"

echo "-- 配置重置+向导+管理员会话(mkfs-vertical 同款产品路径) --"
systemctl stop contentd.service
sleep 1
ANCHOR="$(sudo -u naslo /usr/local/bin/nas-recovery reset -preview 2>/dev/null | grep -F 'anchor(决策锚)' | awk '{print $NF}')"
echo "AGG2 reset_anchor=${ANCHOR:0:12}…"
if [ "$ANCHOR" = "absent" ]; then
  echo AGG2 world_already_fresh=yes
else
  sudo -u naslo /usr/local/bin/nas-recovery reset -anchor "$ANCHOR" -confirm > "$RELAY/reset.out" 2>&1 \
    && echo AGG2 reset_rc=0 || echo AGG2 reset_rc=FAIL
  grep -qx 'nas-recovery reset: OK' "$RELAY/reset.out" \
    && echo AGG2 reset_ok=verbatim || echo AGG2 reset_ok=FAIL
fi
systemctl start contentd.service
wait_for "contentd /healthz 200(重置后)" 60 bash -c "curl -sS -o /dev/null -w '%{http_code}' '$BASE/healthz' | grep -q 200"
TOK="$(python3 -c "import json;print(json.load(open('$PRINCIPALS'))['principals'][0]['token'])" 2>/dev/null)"
printf '%s' "$TOK" | grep -qE '^[0-9a-f]{64}$' \
  && echo AGG2 token_shape_ok=yes || { echo AGG2 token_shape_ok=FAIL; }
pw="$(head -c 24 /dev/urandom | base64 | tr -d '/+=')"
printf '%s' "$pw" > "$PWFILE"; chmod 600 "$PWFILE"
BOOT_BODY="$RELAY/boot.json"
printf '{"token":"%s","password":"%s"}' "$TOK" "$pw" > "$BOOT_BODY"; chmod 600 "$BOOT_BODY"
rm -f "$JAR"
api POST /api/v1/setup/bootstrap "$BOOT_BODY"
rm -f "$BOOT_BODY"
echo "AGG2 bootstrap: $(printf '%s' "$API_OUT" | head -c 120)…"
printf '%s' "$API_OUT" | grep -q '"uid"' && ok "bootstrap 200 + 管理员建档(token 已消费)" || no "bootstrap 未建档"
CSRF="$(awk '$6=="naslo_csrf"{print $7}' "$JAR" | tail -1)"
wiz_post() { # wiz_post <path> <json> <tag>(body 落 0600 文件;JSON 不走 argv 拼接)
  printf '%s' "$2" > "$RELAY/wiz.json"; chmod 600 "$RELAY/wiz.json"
  api POST "$1" "$RELAY/wiz.json"
  rm -f "$RELAY/wiz.json"
  echo "AGG2 $3=$(printf '%s' "$API_OUT" | head -c 80)"
}
wiz_post /api/v1/setup/nas '{"name":"agg-vertical"}' nas_code
wiz_post /api/v1/setup/timezone '{"timezone":"UTC"}' timezone_code
wiz_post /api/v1/setup/network '{"skip":true}' network_skip_code
wiz_post /api/v1/setup/storage '{"skip":true}' storage_skip_code
wiz_post /api/v1/setup/complete '{}' complete_code
curl -s -b "$JAR" "$BASE/api/v1/setup" | grep -q '"completed":true' \
  && echo AGG2 wizard_completed=yes || echo AGG2 wizard_completed=FAIL
LOGIN_BODY="$RELAY/login.json"
printf '{"loginName":"admin","password":"%s"}' "$pw" > "$LOGIN_BODY"; chmod 600 "$LOGIN_BODY"
rm -f "$JAR"
api POST /api/v1/login "$LOGIN_BODY"
rm -f "$LOGIN_BODY"
printf '%s' "$API_OUT" | grep -q '"uid"' && echo AGG2 login_code=200 || echo AGG2 login_code=FAIL

echo "-- 设备分类呈现实机首钉(2026-10-21 裁决;GET disks 词形逐字) --"
api GET /api/v1/manager/storage/disks -
printf '%s' "$API_OUT" | python3 -c "
import json,sys
d = json.load(sys.stdin)
for disk in d.get('disks', [])[:2]:
    print('    ', disk.get('name'), 'transport=%s deviceClass=%s sharedAccess=%s' % (
        disk.get('transport'), disk.get('deviceClass'), disk.get('sharedAccess')))
"
cls="$(printf '%s' "$API_OUT" | python3 -c "
import json,sys
d = json.load(sys.stdin)
target = None
for disk in d.get('disks', []):
    if disk.get('serial') == 'NASDISK1':
        target = disk
        break
print('%s|%s|%s' % (target.get('transport',''), target.get('deviceClass',''), target.get('sharedAccess')) if target else 'missing')
")"
t="$(printf '%s' "$cls" | cut -d'|' -f1)"; c="$(printf '%s' "$cls" | cut -d'|' -f2)"; sh="$(printf '%s' "$cls" | cut -d'|' -f3)"
if [ "$t" = "virtio" ] && [ "$c" = "standard" ] && { [ "$sh" = "False" ] || [ "$sh" = "None" ]; }; then
  ok "分类呈现词首钉逐字在案(NASDISK1: virtio→standard sharedAccess=false;零授权进创建链)"
else
  no "分类呈现词与预期不符: transport=[$t] class=[$c] shared=[$sh]"
fi

echo "-- 方案面三目标(能力声明按 helper 在册动作现取;本票扩声明的实机面) --"
plan_check(){ # plan_check <goal> <expected-substring...>
  local goal="$1"; shift
  printf '{"goal":"%s"}' "$goal" > "$RELAY/plan.json"
  api POST /api/v1/manager/storage/spaces/plan "$RELAY/plan.json"
  rm -f "$RELAY/plan.json"
  echo "-- plan $goal(逐字) --"
  printf '%s\n' "$API_OUT"
  for want in "$@"; do
    if printf '%s' "$API_OUT" | grep -qF "$want"; then
      ok "方案面 $goal 含 $want"
    else
      no "方案面 $goal 缺 $want"
    fi
  done
  return 0
}
plan_check SINGLE_DISK_PROTECTION '"kind":"BTRFS_FILESYSTEM"' '"kind":"MDADM_ARRAY"' '"layout":"ZFS_MIRROR"'
plan_check CAPACITY_FIRST '"kind":"LVM_VOLUME"' '"kind":"MERGERFS_MOUNT"'
plan_check DUAL_DISK_PROTECTION '"layout":"ZFS_RAIDZ2"'
cp -f /etc/fstab "$FSTAB_SNAP"
run "mergerfs 分支目录就绪 $BR1 $BR2(mergerfs 聚合挂载的既有目录分支)---" 0 mkdir -p "$BR1" "$BR2"
run "mergerfs 挂载点目录就绪 $MP_F(效应腿是挂载本体,目录须先在)---" 0 mkdir -p "$MP_F"
note "btrfs/md/lvm/zfs 挂载点不预建:fstab 族由链内 mountpoint.ensure 自足建立(naslo-bt4m 回归网),zfs 由数据集挂载自建"
leg_end "LEG2_RESULT:"

# 通用创建请求体铸造:mkbody <outfile> <name> <layout> <mp> <fsType> <mm:ref...>
mkbody(){ local out="$1" name="$2" layout="$3" mp="$4" fs="$5"; shift 5
  local members="[" first=1 mm ref
  for pair in "$@"; do
    mm="${pair%%|*}"; ref="${pair#*|}"
    [ "$first" = 1 ] || members+=","
    members+="{\"deviceMajorMinor\":\"$mm\",\"deviceRef\":\"$ref\"}"
    first=0
  done
  members+="]"
  local fsjson=""
  [ -n "$fs" ] && fsjson=",\"fsType\":\"$fs\""
  printf '{"name":"%s","layout":"%s","members":%s,"mountPoint":"%s"%s}' \
    "$name" "$layout" "$members" "$mp" "$fsjson" > "$out"
  chmod 600 "$out"
  return 0; }

mm_of(){ lsblk -ndo MAJ:MIN "$1" | tr -d '[:space:]'; }

# ---------------- 腿3:BTRFS_RAID1 × NASDISK1/2 ----------------
leg_begin "腿3 BTRFS_RAID1 × NASDISK1/2 → helper 通道 mkfs + show 读回认账"
mkbody "$RELAY/create-btrfs.json" agg-btrfs BTRFS_RAID1 "$MP_B" "" \
  "$(mm_of "$D1")|$D1" "$(mm_of "$D2")|$D2"
if create_leg "$RELAY/create-btrfs.json"; then
  fstab_family_checks "$MP_B"
  BTRFS_UUID="$(jget backendIdentity)"
  SHOW="$(btrfs filesystem show --raw 2>&1)"
  echo "$SHOW"
  if printf '%s' "$SHOW" | grep -qF "$BTRFS_UUID"; then
    ok "btrfs filesystem show 读回 FS UUID 与收据一致($BTRFS_UUID)"
  else
    no "show 读回缺收据 UUID"
  fi
  fb=0
  for d in "$D1" "$D2"; do
    ft="$(lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')"
    [ "$ft" = "btrfs" ] && fb=$((fb+1))
  done
  [ "$fb" = 2 ] && ok "成员盘 lsblk fstype=btrfs 双盘在册(写后必观察盘面半边)" || no "成员盘 fstype=btrfs 计数=$fb"
else
  no "腿3 创建链未结算"
fi
rm -f "$RELAY/create-btrfs.json"
leg_end "LEG3_RESULT:"

# ---------------- 腿4:MDADM_RAID1 × NASDISK3/4 ----------------
leg_begin "腿4 MDADM_RAID1 × NASDISK3/4(ext4)→ helper 通道 create+detail 读回认账"
mkbody "$RELAY/create-md.json" agg-md MDADM_RAID1 "$MP_M" ext4 \
  "$(mm_of "$D3")|$D3" "$(mm_of "$D4")|$D4"
if create_leg "$RELAY/create-md.json"; then
  fstab_family_checks "$MP_M"
  MD_UUID="$(jget backendIdentity)"
  MD_REF="$(jget deviceRef)"
  DET="$(mdadm --detail "$MD_REF" 2>&1)"
  echo "$DET"
  if printf '%s' "$DET" | grep -qiF "UUID : $MD_UUID"; then
    ok "mdadm --detail 读回 UUID 与收据一致($MD_UUID)"
  else
    no "--detail UUID 与收据不符"
  fi
  if has '^md[0-9]+ :' "$(cat /proc/mdstat)"; then ok "/proc/mdstat 阵列在册(mdstat 读回)"; else no "mdstat 无阵列"; fi
  cnt="$(printf '%s\n' "$DET" | grep -c 'active sync' || true)"
  [ "$cnt" = 2 ] && ok "成员表两行 active sync(成员覆盖读回)" || no "active sync 行数=$cnt"
  mft="$(lsblk -no FSTYPE "$MD_REF" 2>/dev/null | tr -d '[:space:]')"
  [ "$mft" = "ext4" ] && ok "聚合设备 fstype=ext4(上层格式化腿读回;聚合产物格式化腿=宿主半现取证据)" || no "聚合设备 fstype=$mft"
else
  no "腿4 创建链未结算"
fi
rm -f "$RELAY/create-md.json"
leg_end "LEG4_RESULT:"

# ---------------- 腿5:LVM_LINEAR × NASDISK5/6 ----------------
leg_begin "腿5 LVM_LINEAR × NASDISK5/6(ext4)→ helper 通道 pv/vg/lvcreate + 三报告读回认账"
mkbody "$RELAY/create-lvm.json" agg-lvm LVM_LINEAR "$MP_L" ext4 \
  "$(mm_of "$D5")|$D5" "$(mm_of "$D6")|$D6"
if create_leg "$RELAY/create-lvm.json"; then
  fstab_family_checks "$MP_L"
  LVM_REF="$(jget deviceRef)"
  echo "-- vgs/lvs/pvs 读回(逐字) --"
  vgs 2>&1; lvs 2>&1; pvs 2>&1
  [ -b "$LVM_REF" ] && ok "LV 块设备在册($LVM_REF)" || no "LV 块设备缺席($LVM_REF)"
  lvm_ft="$(lsblk -no FSTYPE "$LVM_REF" 2>/dev/null | tr -d '[:space:]')"
  [ "$lvm_ft" = "ext4" ] && ok "LV 上层 fstype=ext4(格式化腿读回)" || no "LV fstype=$lvm_ft"
  pv_n="$(pvs --noheadings -o pv_name 2>/dev/null | wc -l)"
  [ "$pv_n" = 2 ] && ok "PV 表覆盖双盘(pv_count=2)" || no "PV 计数=$pv_n"
else
  no "腿5 创建链未结算"
fi
rm -f "$RELAY/create-lvm.json"
leg_end "LEG5_RESULT:"

# ---------------- 腿6:ZFS_SINGLE × NASDISK7 ----------------
leg_begin "腿6 ZFS_SINGLE × NASDISK7 → 收据(池 GUID)+ zpool/mountinfo/zfs get 读回认账"
mkbody "$RELAY/create-z1.json" agg-zfs-single ZFS_SINGLE "$MP_Z1" "" "$(mm_of "$D7")|$D7"
if create_leg "$RELAY/create-z1.json"; then
  zfs_family_checks "$MP_Z1"
  SPACE1="$(jget spaceUid)"; GUID1="$(jget backendIdentity)"
  DATASET1="$(jget deviceRef)"; POOL1="${DATASET1%%/*}"
  zfs_member_checks "$D7"
  echo "single-$(date +%s)" > "$MP_Z1/probe.txt" 2>/dev/null \
    && grep -q "^single-" "$MP_Z1/probe.txt" && ok "数据集写读逐字一致($MP_Z1)" || no "数据集写读失败"
  row="$(db_scalar "SELECT state FROM storage_zfs_pool_records WHERE pool_guid='$GUID1';")"
  echo "    DB zfs record(single)=$row"
  [ "$row" = "MOUNTED" ] && ok "台账直读 zfs 记录 MOUNTED(v070 行=boot 对账器输入;本票创建侧闭环)" \
    || no "台账 zfs 记录缺席/状态漂移($row)"
else
  no "腿6 创建链未结算"
fi
rm -f "$RELAY/create-z1.json"
leg_end "LEG6_RESULT:"

# ---------------- 腿7:ZFS_MIRROR × NASDISK8/9 ----------------
leg_begin "腿7 ZFS_MIRROR × NASDISK8/9 → mirror 组词 + 同腿6 词形"
mkbody "$RELAY/create-z2.json" agg-zfs-mirror ZFS_MIRROR "$MP_Z2" "" \
  "$(mm_of "$D8")|$D8" "$(mm_of "$D9")|$D9"
if create_leg "$RELAY/create-z2.json"; then
  zfs_family_checks "$MP_Z2"
  SPACE2="$(jget spaceUid)"; GUID2="$(jget backendIdentity)"
  DATASET2="$(jget deviceRef)"; POOL2="${DATASET2%%/*}"
  ZP2="$(zpool list -H -o name,guid 2>&1)"
  if printf '%s' "$ZP2" | grep -qF "$GUID2"; then
    st="$(zpool status "$POOL2" 2>&1 | grep -cE 'mirror-0')"
    echo "    zpool status mirror-0 行数=$st"
    [ "$st" -ge 1 ] && ok "池拓扑 mirror-0 组词在册(ZFS_MIRROR 进 argv 组词)" || no "zpool status 缺 mirror-0"
  fi
  zfs_member_checks "$D8" "$D9"
  echo "mirror-$(date +%s)" > "$MP_Z2/probe.txt" 2>/dev/null \
    && grep -q "^mirror-" "$MP_Z2/probe.txt" && ok "数据集写读逐字一致($MP_Z2)" || no "数据集写读失败"
else
  no "腿7 创建链未结算"
fi
rm -f "$RELAY/create-z2.json"
leg_end "LEG7_RESULT:"

# ---------------- 腿8:MERGERFS_AGGREGATE ----------------
leg_begin "腿8 MERGERFS_AGGREGATE(分支=根 fs 两目录)→ 收据(fsname)+ mountinfo/fstab 词形 + 分支落盘"
printf '{"name":"agg-mfs","layout":"MERGERFS_AGGREGATE","branches":["%s","%s"],"mountPoint":"%s"}' \
  "$BR1" "$BR2" "$MP_F" | tr -d '\n' > "$RELAY/create-mfs.json"
chmod 600 "$RELAY/create-mfs.json"
if create_leg "$RELAY/create-mfs.json"; then
  fstab_family_checks "$MP_F"
  F_ID="$(jget backendIdentity)"
  printf '%s' "$F_ID" | grep -qE '^mfs-[0-9a-f]{16}$' && ok "收据 backendIdentity=fsname($F_ID;域铸产品词形)" \
    || no "fsname 词形外: $F_ID"
  echo "-- /proc/self/mountinfo fuse.mergerfs 条目(逐字) --"
  FINFO="$(grep 'fuse.mergerfs' /proc/self/mountinfo || true)"
  printf '%s\n' "$FINFO" | sed 's/^/    /'
  printf '%s' "$FINFO" | grep -q " - fuse.mergerfs " && ok "mountinfo fstype=fuse.mergerfs 逐字在案" || no "mountinfo 缺 fuse.mergerfs 条目"
  printf '%s' "$FINFO" | grep -qF "$F_ID" && ok "source=fsname 逐字在案(身份读回锚)" || no "mountinfo source 缺 fsname"
  FROW="$(grep -F "$MP_F" /etc/fstab || true)"
  printf '%s\n' "$FROW" | sed 's/^/    /'
  printf '%s' "$FROW" | grep -q "fuse.mergerfs" && ok "fstab 行 fuse.mergerfs 词形在册" || no "fstab 行词形不符"
  echo "mfs-probe-$(date +%s)" > "$MP_F/probe.txt"
  grep -q "^mfs-probe-" "$MP_F/probe.txt" && ok "聚合写读逐字一致" || no "聚合写读失败"
  landed=0
  if grep -q "^mfs-probe-" "$BR1/probe.txt" 2>/dev/null; then landed=1; echo "    落盘分支: $BR1"; fi
  if grep -q "^mfs-probe-" "$BR2/probe.txt" 2>/dev/null; then landed=1; echo "    落盘分支: $BR2"; fi
  [ "$landed" = 1 ] && ok "写内容分支落盘确认(分支裁决走分支目录本身)" || no "分支目录无落盘"
else
  no "腿8 创建链未结算"
fi
rm -f "$RELAY/create-mfs.json"
leg_end "LEG8_RESULT:"

# ---------------- 腿9:创建后方案诚实呈现 + 复位保留 zfs 世界 ----------------
leg_begin "腿9 创建后方案诚实呈现 + 复位(块/FUSE 面复原;zfs 世界保留过重启)"
printf '{"goal":"SINGLE_DISK_PROTECTION"}' > "$RELAY/plan.json"
api POST /api/v1/manager/storage/spaces/plan "$RELAY/plan.json"
rm -f "$RELAY/plan.json"
echo "-- plan SINGLE_DISK_PROTECTION(创建后;逐字) --"
printf '%s\n' "$API_OUT"
if printf '%s' "$API_OUT" | grep -qF '"options":[]' && ! printf '%s' "$API_OUT" | grep -qF 'unsupportedReason'; then
  ok "创建后方案诚实空集(成员全部被消费,目标仍支持无 unsupported 签字)"
else
  no "创建后方案展示不符(应空集且无 unsupported 签字)"
fi
printf '{"goal":"CAPACITY_FIRST"}' > "$RELAY/plan.json"
api POST /api/v1/manager/storage/spaces/plan "$RELAY/plan.json"
rm -f "$RELAY/plan.json"
echo "-- plan CAPACITY_FIRST(创建后;mergerfs 不消费盘,如实仍答) --"
printf '%s\n' "$API_OUT"
printf '%s' "$API_OUT" | grep -qF '"kind":"MERGERFS_MOUNT"' \
  && note "mergerfs 方案仍在册(分支不消费盘;诚实语义)" \
  || note "mergerfs 方案缺席(逐字在案,按现词形登记)"
echo "-- 腿9a 产品销毁收口(自建块/FUSE 空间;naslo-zq3u 场景收尾纪律) --"
# agg-btrfs/agg-md/agg-lvm 走产品销毁链(precheck→plan→confirm:卸载腿
# →擦除→写后必观察→台账 External);agg-mfs(mergerfs)的聚合身份是
# FUSE fsname,无扫描行可验证——销毁预检对它 typed 拒绝,停止管理
# (release;不擦除)是诚实收尾动词:分支在根 fs,无盘面可擦。
destroy_block_space(){ # destroy_block_space <name> <tag>
  local name="$1" tag="$2" uid ver pre plan anchor ans
  api GET /api/v1/manager/storage/spaces -
  uid="$(printf '%s' "$API_OUT" | jq -r --arg n "$name" '[.spaces[] | select(.name == $n)][0].uid // empty')"
  if [ -z "$uid" ]; then no "$tag 台账缺空间行($name)"; return 0; fi
  chain_post_retry "/api/v1/manager/storage/spaces/$uid/destroy-precheck" -
  pre="$API_OUT"
  echo "    $tag precheck=$(printf '%s' "$pre" | head -c 160)…"
  if printf '%s' "$pre" | grep -q '"identity":"VERIFIED"'; then
    ok "$tag precheck VERIFIED(成员集身份核验)"
  else
    no "$tag precheck 未放行(逐字见上)"; return 0
  fi
  chain_post_retry "/api/v1/manager/storage/spaces/$uid/destroy-plan" -
  plan="$API_OUT"
  anchor="$(printf '%s' "$plan" | grep -o '"anchor":"[0-9a-f]*"' | head -1 | cut -d'"' -f4)"
  [ "${#anchor}" = 64 ] && ok "$tag 决策锚 64hex" || { no "$tag 决策锚漂移"; return 0; }
  printf '{"anchor":"%s","confirm":true}' "$anchor" > "$RELAY/destroy.json"; chmod 600 "$RELAY/destroy.json"
  chain_post_retry "/api/v1/manager/storage/spaces/$uid/destroy" "$RELAY/destroy.json"
  ans="$API_OUT"; rm -f "$RELAY/destroy.json"
  echo "    $tag destroy=$(printf '%s' "$ans" | head -c 160)…"
  printf '%s' "$ans" | grep -q '"management":"External"' \
    && ok "$tag 产品销毁 200 External(卸载+擦除+台账收口)" \
    || no "$tag 产品销毁未结算(逐字见上)"
}
release_block_space(){ # release_block_space <name> <tag>
  local name="$1" tag="$2" uid ver ans
  api GET /api/v1/manager/storage/spaces -
  uid="$(printf '%s' "$API_OUT" | jq -r --arg n "$name" '[.spaces[] | select(.name == $n)][0].uid // empty')"
  ver="$(printf '%s' "$API_OUT" | jq -r --arg n "$name" '[.spaces[] | select(.name == $n)][0].entityVersion // empty')"
  if [ -z "$uid" ] || [ -z "$ver" ]; then no "$tag 台账缺空间行/版本($name)"; return 0; fi
  # release 的 CAS 词形是 If-Match 头(baseline 同形;storage.go 裁决)。
  # CSRF 从 jar 现取(与 api() 同一管道;全局词可能是旧会话的)。
  local csrf="$(awk '$6=="naslo_csrf"{print $7}' "$JAR" | tail -1)"
  ans="$(curl -sS --max-time 240 -w '\n%{http_code}' -b "$JAR" -X POST \
    -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' -H "If-Match: $ver" \
    -d '{}' "$BASE/api/v1/manager/storage/spaces/$uid/release")"
  echo "    $tag release=$(printf '%s' "$ans" | head -c 200)…"
  # 成功应答只回 UID(api 契约:停止管理后的当前事实由客户端重读获得)
  # ——200 词形断言 + GET 详情复核 External。
  printf '%s' "$ans" | grep -q '"uid":"spc-' \
    && ok "$tag 停止管理 200(解绑不擦除——FUSE 聚合的诚实收尾)" \
    || { no "$tag 停止管理未结算(逐字见上)"; return 0; }
  api GET /api/v1/manager/storage/spaces -
  printf '%s' "$API_OUT" | jq -e --arg n "$name" '[.spaces[] | select(.name == $n)][0].management == "External"' >/dev/null \
    && ok "$tag 详情复核 External" || no "$tag 详情复核未到 External"
}
destroy_block_space agg-btrfs AGG9A-btrfs
destroy_block_space agg-md    AGG9A-md
destroy_block_space agg-lvm   AGG9A-lvm
release_block_space agg-mfs   AGG9A-mfs
echo "    绑定行计数(块/FUSE 收口后)=$(db_scalar 'SELECT COUNT(*) FROM space_bindings;')"

for mp in "$MP_B" "$MP_M" "$MP_L" "$MP_F"; do
  mountpoint -q "$mp" && run "umount $mp" 0 umount "$mp"
  rmdir --ignore-fail-on-non-empty "$mp" 2>/dev/null || true
done
run "fstab 复原(场景前快照)" 0 cp -f "$FSTAB_SNAP" /etc/fstab
note "LVM 拆卸最前(wipefs LV → PV 头部 256MiB 清零 → lvremove/vgremove → PV wipefs;lvm doc.go 实机取证)"
stop_scenario_lvm
note "mdadm --stop:全部在册场景阵列"
stop_scenario_arrays
note "md 成员头部清零(192MiB;组装面 ext4 残留对成员 wipefs 不可见——先例轮实机取证;重跑幂等)"
for d in "$D1" "$D2" "$D3" "$D4" "$D5" "$D6"; do
  dd if=/dev/zero of="$d" bs=1048576 seek=0 count=192 2>/dev/null || true
done
for d in "$D1" "$D2" "$D3" "$D4" "$D5" "$D6"; do
  run "wipefs -a $d" 0 wipefs -a "$d"
done
echo "-- 保留腿:zfs 世界跨重启前提逐项复核 --"
ZP_KEEP="$(zpool list -H -o name,guid 2>&1)"; printf '%s\n' "$ZP_KEEP" | sed 's/^/    /'
printf '%s' "$ZP_KEEP" | grep -qF "$GUID1" && ok "单盘池在册($POOL1,$GUID1)——保留过重启" || no "保留腿失败:zpool 缺单盘池"
printf '%s' "$ZP_KEEP" | grep -qF "$GUID2" && ok "镜像池在册($POOL2,$GUID2)——保留过重启" || no "保留腿失败:zpool 缺镜像池"
[ -f /var/lib/naslo-content/zfs/cachefile ] && ok "受控 cachefile 在册(数据目录派生;池不进系统全局 cache)" \
  || no "受控 cachefile 缺席"
if [ -e /etc/zfs/zpool.cache ]; then
  n="$(grep -ac "nsl-" /etc/zfs/zpool.cache 2>/dev/null || true)"
  [ "$n" = 0 ] && ok "系统全局 zpool.cache 零受管条目(受控 cachefile 纪律)" || no "全局 cache 出现受管条目 n=$n"
else
  ok "系统全局 zpool.cache 不存在(quirk 在案;纪律天然成立)"
fi
[ -f "$PWFILE" ] && [ "$(stat -c %a "$PWFILE")" = "600" ] && ok "口令接力文件在册(0600;值不进日志)" || no "口令接力文件缺席/权限漂移"
grep -qF "$MP_Z1" /proc/self/mountinfo && note "数据集挂载仍在场(A 段不旁路;重启自然退场,boot 腿按漂移恢复)" \
  || note "数据集挂载已退场(boot 腿按缺席恢复;两形皆为合法重启前世界)"
printf 'SPACE1=%s\nGUID1=%s\nDATASET1=%s\nPOOL1=%s\nSPACE2=%s\nGUID2=%s\nDATASET2=%s\nPOOL2=%s\n' \
  "$SPACE1" "$GUID1" "$DATASET1" "$POOL1" "$SPACE2" "$GUID2" "$DATASET2" "$POOL2" > "$FACTS"
chmod 600 "$FACTS"
ok "跨段接力事实落盘(root-only;$FACTS)"
if has '^md[0-9]+ :' "$(cat /proc/mdstat)"; then no "/proc/mdstat 仍见阵列"; else ok "/proc/mdstat 零阵列残留"; fi
if vgs --noheadings 2>/dev/null | grep -q naslo-; then no "vgs 仍见 naslo-* VG"; else ok "vgs 零 naslo-* 残留"; fi
res_sig=0
for d in "$D1" "$D2" "$D3" "$D4" "$D5" "$D6"; do
  s="$(lsblk -no FSTYPE "$(readlink -f "$d")" 2>/dev/null | tr -d '[:space:]')"
  [ -n "$s" ] && { no "盘面残留签名: $d ($s)"; res_sig=1; }
done
[ "$res_sig" = 0 ] && ok "NASDISK1..6 盘面零签名残留(D7/D8/D9 保留给 B 段)"
leg_end "LEG9_RESULT:"

echo
echo "remote summary(A): ok=$PASS_COUNT fail=$FAIL_COUNT"
exit 0
AGG_EOF


echo "-- 节点前置:python3/jq/sqlite3(判定与台账直读依赖;缺则按先例安装,逐字在案) --"
run_logged() {
  local cmd="$1"
  set +e
  ./vm exec "$node" "$cmd" 2>&1 | tee -a "$log"
  local rc="${PIPESTATUS[0]}"
  set -e
  echo "remote-rc=$rc" | tee -a "$log"
  return "$rc"
}
run_logged 'command -v python3 >/dev/null 2>&1 || { sudo apt-get update -qq && sudo apt-get install -y python3; }; command -v sqlite3 >/dev/null 2>&1 || { sudo apt-get update -qq && sudo apt-get install -y sqlite3; }; echo "LEGSETUP python3=$(command -v python3 || echo MISSING)"
echo "LEGSETUP sqlite3=$(command -v sqlite3 || echo MISSING)"' || true
if ! grep -Eq '^LEGSETUP python3=/' "$log" || ! grep -Eq '^LEGSETUP sqlite3=/' "$log"; then
  echo "== PRECONDITION FAILED: 节点工具不在册(逐字日志见上)=="; echo "log: $log"
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi

./vm exec "$node" "sudo rm -rf /tmp/naslo-install-pkg /tmp/naslo-agg-legs.sh /var/tmp/naslo-agg" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" -r "$pkg" "$remote:/tmp/naslo-install-pkg"
scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-agg-legs.sh" "$remote:/tmp/naslo-agg-legs.sh"

# mergerfs 受控安装必须在 install.sh 之前:helper 按本机工具事实条件注册
# 命令类(诚实缺席),golden 无 mergerfs,首启若未见二进制则
# storage.agg.mergerfs.mount.fuse 不注册,腿8 恒 ACTION_UNKNOWN
# (0o2m 首轮实机 20261027-013933/0143xx 两轮逐字)。先装后装栈 =
# helper 首启即注册;leg1 的幂等分支与 2.40.2-5 硬钉保留。
echo "-- mergerfs+attr 受控安装(install.sh 之前;helper 首启注册前提) --"
run_logged "dpkg-query -W -f='\${Status}' mergerfs 2>/dev/null | grep -q 'install ok installed' || { sudo apt-get update -qq && sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y mergerfs attr; }; echo 'PREINSTALL mergerfs='\$(dpkg-query -W -f='\${Version}' mergerfs 2>/dev/null || echo MISSING) attr=\$(dpkg-query -W -f='\${Version}' attr 2>/dev/null || echo MISSING)"

echo "-- 幂等装栈(install.sh;两进程全量形态;幂等重装) --"
run_logged "sudo bash /tmp/naslo-install-pkg/install.sh --bin-dir /tmp/naslo-install-pkg/bin" || true
if ! grep -q '^== INSTALL OK ==$' "$log"; then
  echo "== PRECONDITION FAILED: install.sh 未交付 INSTALL OK =="; echo "log: $log"
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi

echo
echo "== A 段运行: sudo env NASLO_PHASE=A bash /tmp/naslo-agg-legs.sh =="
run_logged "sudo env NASLO_PHASE=A bash /tmp/naslo-agg-legs.sh '$test_pass'" || true
a_fail="$(grep -c -- '^LEG[1-9]_RESULT: FAIL' "$log" || true)"
if [ "$a_fail" != "0" ]; then
  echo "A 段存在 FAIL 腿($a_fail)— 不进重启与 B 段(节点留待诊断)"
  echo "== VERDICT: FAIL (A 段 $a_fail 腿 FAIL, node=$node ip=$ip; 逐字日志见上) =="
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi

# ── A→B:优雅重启节点(唯一世界漂移源;zfs 世界与接力事实存续)──────────
echo
echo "== 重启节点 $node(A→B;唯一破坏性过渡;块/FUSE 面已复原,zfs 世界保留) =="
./vm exec "$node" "sudo systemctl reboot --no-wall" >/dev/null 2>&1 || true
down_seen=0
for i in $(seq 1 30); do
  if ! ssh "${SSH_OPTS[@]}" "$remote" true >/dev/null 2>&1; then down_seen=1; break; fi
  sleep 2
done
[ "$down_seen" = 1 ] && echo "  ssh 掉线已观察(重启进行中)" || echo "  (note: 未观察到 ssh 掉线,继续等回连)"
up_seen=0
for i in $(seq 1 120); do
  if ssh "${SSH_OPTS[@]}" "$remote" true >/dev/null 2>&1; then up_seen=1; break; fi
  sleep 3
done
if [ "$up_seen" != 1 ]; then
  echo "节点重启后未回连 — 停(串口: ./vm console $node;日志: runtime/logs)"
  echo "== VERDICT: FAIL (重启未回连, node=$node) =="
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi
echo "  节点已回连,等待服务面落定…"
sleep 15
./vm identity "$node" || true

echo
# /tmp 是 tmpfs(重启清空;bt4m 收口轮同款教训):重启后重传腿脚本再跑 B 段。
scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-agg-legs.sh" "$remote:/tmp/naslo-agg-legs.sh"
echo "== B 段运行: sudo env NASLO_PHASE=B bash /tmp/naslo-agg-legs.sh =="
run_logged "sudo env NASLO_PHASE=B bash /tmp/naslo-agg-legs.sh '$test_pass'" || true

verdict=PASS
declare -a legs=(
  "LEG1_RESULT:|腿1 前置与范围闸(安装件/工具/九盘裸盘/mergerfs 受控安装/持久性)"
  "LEG2_RESULT:|腿2 栈绿:受控腿全集 + 重置→向导→管理员会话 + 分类首钉 + 方案面三目标"
  "LEG3_RESULT:|腿3 BTRFS_RAID1 创建 200+APPLIED+show/lsblk 认账"
  "LEG4_RESULT:|腿4 MDADM_RAID1 创建 200+APPLIED+detail/mdstat 认账(聚合产物格式化腿=宿主半)"
  "LEG5_RESULT:|腿5 LVM_LINEAR 创建 200+APPLIED+vgs/lvs/pvs 认账"
  "LEG6_RESULT:|腿6 ZFS_SINGLE 创建 200+MOUNTED+GUID/zpool/mountinfo/zfs get 认账+DB 台账行"
  "LEG7_RESULT:|腿7 ZFS_MIRROR 创建 200+MOUNTED+mirror 组词+成员双盘认账"
  "LEG8_RESULT:|腿8 MERGERFS_AGGREGATE 创建 200+APPLIED+fsname/mountinfo/fstab 认账+分支落盘"
  "LEG9_RESULT:|腿9 创建后方案诚实呈现+块/FUSE 面复位复原+zfs 世界保留复核+接力落盘"
  "LEG10_RESULT:|腿10 boot 对账 RESTORED 实机首钉(naslo-rtam)+双池真销毁验收(naslo-zq3u)+九盘零签名终态"
)
for leg in "${legs[@]}"; do
  name="${leg%%|*}"; label="${leg#*|}"
  if grep -q -- "^${name} PASS$" "$log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  %s: %s\n' "$label" "$s"
done

# 现场清理:腿脚本下节点(终态按头注登记:zfs 双空间在管保留;接力目录
# 的使命——跨重启存续——已完结,连口令文件一并移除,凭证不滞留节点)。
./vm exec "$node" "rm -rf /tmp/naslo-install-pkg /tmp/naslo-agg-legs.sh && sudo rm -rf /var/tmp/naslo-agg" 2>/dev/null || true

echo "log: $log"
echo "evidence: $build/(HEAD 快照+四程序+sha256+安装件归档) head=$head_rev"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (10/10 legs, node=$node ip=$ip, head=$head_rev) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
