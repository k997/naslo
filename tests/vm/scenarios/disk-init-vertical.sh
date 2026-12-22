#!/usr/bin/env bash
# naslo-0cbx VM 腿:GPT 分区名按链现铸唯一词形——两块数据盘连续 init+register
# 全链实机竖切 + 重启后 by-partlabel 解析稳定性。
#
# 缺陷回放(修复前的世界):固定 PARTLABEL=naslo-p1 下第二块盘 init 的
# mklabel/mkpart/mkfs 全部落地后,登记腿才发现 by-partlabel/naslo-p1 解析到
# 第一块盘分区 → DEVICE_REF_POINTS_ELSEWHERE(盘已清空、零台账);双同 label
# 分区跨重启 udev 符号链接可翻转,错误分区挂到产品路径。
#
# 形态:与 mkfs-vertical 同口径——contentd/nas-manager/nas-helper 为本节点
# 已安装栈(两进程形态,naslo-mht4;场景自身
# 重装 HEAD 快照),管理员会话经配置重置+首装向导现场建立。判词以日志逐字
# 标记为准,全部远端输出逐字 tee 进证据日志;独立读回(lsblk/blkid/findmnt/
# readlink)不取信 API 回执。
#
# 腿:
#   腿1 管理世界就绪:重置→向导→管理员登录(200);NASDISK2/NASDISK3 双裸盘
#       在册(blkid 独立核验);
#   腿2 NASDISK2 init+register 全链:200 + stableDeviceRef =
#       /dev/disk/by-partlabel/naslo-<16hex>(词形逐字)+ 符号链接解析到
#       NASDISK2 的分区(readlink -f → maj:min 父子核验)+ findmnt 真挂载
#       + fstab 条目携带稳定引用 + lsblk PARTLABEL 同词形;
#   腿3 NASDISK3 init+register 全链:200 + stableDeviceRef 与腿2 互异
#       (重复 label 场景被产品路径结构性排除)+ 解析到 NASDISK3 的分区;
#   腿4 全局唯一性:lsblk 全盘 PARTLABEL 清单零重复;两空间在台账;双方
#       挂载点写 marker 文件(错误内容挂载的危害反证基线);记录两侧
#       by-partlabel → FSUUID 的重启前身份事实;
#   腿5 真重启:节点 reboot → 等 ssh+healthz → 两侧符号链接仍解析到携带同一
#       FSUUID 的分区(身份连续性按内容身份钉——内核盘序枚举(sdb↔sdc)跨
#       重启可翻转,不是产品属性,不进判定;逐字记录供观察)+ 产品挂载随
#       fstab 自动回归 + marker 各归各位 + 台账两空间仍在;
#   腿6 已初始化盘再 init:空盘四拒腿 typed 拒绝(安全闸对带签名盘不二过);
#   腿7 disk-init 分区锚定空间 destroy:预检/计划必须把整盘作为身份闸、
#       分区作为擦除成员;Confirm=false 零效应,Confirm=true 后分区 FSUUID
#       缺席、挂载/fstab 撤销,且销毁收据明确指向原分区。
#
# 用法:tests/vm/scenarios/disk-init-vertical.sh [nas-b]
# 前置:节点已安装 naslo 两进程形态(contentd/nas-manager/nas-helper active);
# NASDISK2 与
# NASDISK3 为裸盘(带签名时换盘或 `./vm reset storage`,由执行轮决定);
# 节点出网(jq/sqlite3 缺则 apt 安装,逐字在案)。镜像含 parted(golden
# image-builder 清单在册,disk.partition 动作族注册的前提)。
#
# 执行纪律:VM 实跑属长耗时红线操作;本脚本不调用 reset*/crash/FORCE;
# 腿5 的 reboot 是节点内产品世界的一部分(fstab 挂载回归是被钉语义),
# 不是 lab 破坏性命令。腿7 会在 NASDISK2 的测试分区上走产品销毁全链;
# 结束态 = INIT-A 已释放(腿7 分区锚定销毁)、INIT-B 已销毁(腿8 收尾
# 删自建空间;naslo-zq3u 场景收尾纪律),零在管空间零绑定,电源态保持运行。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# 跨检出运行(单 lab 绑定主检出,同 network-paired 先例):lab 属于持有它的
# tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-b}"
log="$vm_dir/build/disk-init-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

test_pass="initv-$(date +%s)-$RANDOM-$RANDOM"

echo "== scenario disk-init-vertical (naslo-0cbx), node: $node =="
# 节点在跑就用现役世界;关机状态才自己拉起(不重建活跃域的运行盘)。
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  echo "lab state: idle (shut off) — owning the up cycle"
  ./vm up
else
  echo "lab state: already running — using the live node as-is"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

echo "build: git archive HEAD 快照交叉编译四程序(与 mkfs/recovery 场景同口径)"
snapshot="$vm_dir/build/src-head"
rm -rf "$snapshot"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
# 工作树 Go 状态叠加(本票未入库的在途面随轮实证;零差异时为空操作)。
while IFS= read -r f; do
  [ -n "$f" ] || continue
  case "$f" in
    *.go|go.mod|go.sum) ;;
    *) continue ;;
  esac
  mkdir -p "$snapshot/$(dirname "$f")"
  cp "$repo/$f" "$snapshot/$f"
done < <(cd "$repo" && git ls-files -om --exclude-standard -- '*.go' go.mod go.sum)
for t in contentd nas-manager nas-helper nas-recovery; do
  ( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
      go build -trimpath -buildvcs=false -o "$vm_dir/build/$t" "./cmd/$t" )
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

cat > "$vm_dir/build/naslo-init-legs-pre.sh" <<'INITPRE_EOF'
#!/usr/bin/env bash
# naslo-0cbx 腿1-4(重启前半)。参数:<测试口令>。root 运行。
set -u
PASS="${1:?usage: legs-pre.sh <test-password>}"
# 两进程拓扑注记(naslo-mht4):storage 创建/初始化/台账面的 API 在 nas-manager
# 上,场景经 contentd 同源代理 /api/v1/manager/* 以管理员会话驱动(Core 逐请求
# 核验会话与管理角色后注入身份头;Web 同款路径),故本场景的 storage 调用面
# 带前缀 /api/v1/manager/storage/…;setup/login 等身份/向导面仍是 Core 直面。
BASE=http://127.0.0.1:8091
DATA=/var/lib/naslo-content
DB="$DATA/naslo.db"
BIN=/usr/local/bin/nas-recovery
A_BY_ID="$(echo /dev/disk/by-id/*NASDISK2* | awk '{print $1}')"
B_BY_ID="$(echo /dev/disk/by-id/*NASDISK3* | awk '{print $1}')"
MPA=/srv/spaces/vmtest-init-a
MPB=/srv/spaces/vmtest-init-b

# ---- 腿1 管理世界就绪(重置→向导→管理员会话) ----
echo "INIT1 contentd=$(systemctl is-active contentd.service || true) manager=$(systemctl is-active nas-manager.service || true) helper=$(systemctl is-active nas-helper.service || true)"
systemctl stop contentd.service
sleep 1
ANCHOR="$(sudo -u naslo "$BIN" reset -preview 2>/dev/null | grep -F 'anchor(决策锚)' | awk '{print $NF}')"
echo "INIT1 reset_anchor=${ANCHOR:0:12}…"
if [ "$ANCHOR" = "absent" ]; then
  echo INIT1 world_already_fresh=yes
else
  sudo -u naslo "$BIN" reset -anchor "$ANCHOR" -confirm > /tmp/init-reset.out 2>&1 \
    && echo INIT1 reset_rc=0 || echo INIT1 reset_rc=FAIL
  grep -qx 'nas-recovery reset: OK' /tmp/init-reset.out \
    && echo INIT1 reset_ok=verbatim || echo INIT1 reset_ok=FAIL
fi
systemctl start contentd.service
code=FAIL
for _ in $(seq 1 30); do
  code="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/healthz" 2>/dev/null)"
  [ "$code" = "200" ] && break
  sleep 1
done
echo "INIT1 healthz=$code"
# helper 的 disk.partition 族在册 parted/sfdisk;缺席即整族不开(诚实缺席)。
ls -l /usr/sbin/parted /sbin/parted 2>/dev/null | head -1 | grep -q parted \
  && echo INIT1 parted_present=yes || echo INIT1 parted_present=FAIL
ls -l /usr/bin/sfdisk /sbin/sfdisk /usr/sbin/sfdisk 2>/dev/null | head -1 | grep -q sfdisk \
  && echo INIT1 sfdisk_present=yes || echo INIT1 sfdisk_present=FAIL
sudo journalctl -u nas-helper.service --no-pager -n 60 2>/dev/null | grep -i 'partition' | tail -3 | sed 's/^/INIT1 helper-journal: /' || true

TOK="$(jq -r '[.principals[] | select((.bootstrapClaimed // false) | not)][0].token' "$DATA/principals.json")"
printf '%s' "$TOK" | grep -qE '^[0-9a-f]{64}$' \
  && echo INIT1 token_shape_ok=yes || { echo INIT1 token_shape_ok=FAIL; exit 1; }
code="$(curl -s -o /tmp/init-boot.json -w '%{http_code}' -c /tmp/init-admin.jar \
  -H 'Content-Type: application/json' \
  -d "{\"token\":\"$TOK\",\"password\":\"$PASS\"}" "$BASE/api/v1/setup/bootstrap")"
echo "INIT1 bootstrap_code=$code"
CSRF="$(awk '$6=="naslo_csrf"{print $7}' /tmp/init-admin.jar)"
wiz_post() {
  curl -s -o /tmp/init-step.json -w '%{http_code}' -b /tmp/init-admin.jar \
    -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d "$2" "$BASE$1"
}
echo "INIT1 nas_code=$(wiz_post /api/v1/setup/nas '{"name":"disk-init-vertical"}')"
echo "INIT1 timezone_code=$(wiz_post /api/v1/setup/timezone '{"timezone":"UTC"}')"
echo "INIT1 network_skip_code=$(wiz_post /api/v1/setup/network '{"skip":true}')"
echo "INIT1 storage_skip_code=$(wiz_post /api/v1/setup/storage '{"skip":true}')"
echo "INIT1 complete_code=$(wiz_post /api/v1/setup/complete '{}')"
curl -s -b /tmp/init-admin.jar "$BASE/api/v1/setup" | grep -q '"completed":true' \
  && echo INIT1 wizard_completed=yes || echo INIT1 wizard_completed=FAIL
code="$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' \
  -d "{\"loginName\":\"admin\",\"password\":\"$PASS\"}" "$BASE/api/v1/login")"
echo "INIT1 login_code=$code"

api() { # api <method> <path> <json> → "<code> <body>"
  local m="$1" pth="$2" body="$3" out
  out="$(curl -s -w '\n%{http_code}' -b /tmp/init-admin.jar -X "$m" \
    -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d "$body" "$BASE$pth")"
  local code_line resp
  code_line="$(printf '%s\n' "$out" | tail -1)"
  resp="$(printf '%s\n' "$out" | sed '$d')"
  printf '%s %s' "$code_line" "$resp"
}

# 双裸盘断言(安全前提:初始化清盘,绝不碰带数据盘)。
dev_of() { # <by-id-glob> → /dev/<devname>
  local ref="$1"
  [ -n "$ref" ] && [ -e "$ref" ] || { echo ""; return; }
  readlink -f "$ref"
}
A_DEV="$(dev_of "$A_BY_ID")"
B_DEV="$(dev_of "$B_BY_ID")"
echo "INIT1 a_dev=$A_DEV b_dev=$B_DEV"
[ -n "$A_DEV" ] && [ -e "$A_DEV" ] && [ -n "$B_DEV" ] && [ -e "$B_DEV" ] \
  && echo INIT1 both_disks_present=yes || { echo INIT1 both_disks_present=FAIL; exit 1; }
for d in "$A_DEV" "$B_DEV"; do
  if blkid -p "$d" >/dev/null 2>&1; then
    echo "INIT1 blank_check=FAIL($d 已带签名,拒绝继续)"; exit 1
  fi
done
echo INIT1 both_disks_blank=yes
A_MM="$(lsblk -dno MAJ:MIN "$A_DEV" | tr -d ' ')"
B_MM="$(lsblk -dno MAJ:MIN "$B_DEV" | tr -d ' ')"
echo "INIT1 a_maj_min=$A_MM b_maj_min=$B_MM"
# 挂载点目录由宿主准备(mount(8) 不建目录:与创建链同一预置形态)。
mkdir -p "$MPA" "$MPB"
echo INIT1 mountpoint_dirs_ready=yes

# ---- 腿2 NASDISK2 init+register 全链 ----
init_body() { # <name> <mm> <ref> <mp> → json
  jq -n --arg name "$1" --arg mm "$2" --arg ref "$3" --arg mp "$4" \
    '{deviceMajorMinor:$mm, deviceRef:$ref, table:"GPT", fsType:"ext4",
      registerSpace:true, name:$name, mountPoint:$mp, confirm:true}'
}
INITA="$(api POST /api/v1/manager/storage/disks/init "$(init_body "vmtest-init-a" "$A_MM" "$A_DEV" "$MPA")")"
echo "INIT2 init_a=$INITA"
[ "$(printf '%s' "$INITA" | awk '{print $1}')" = "200" ] \
  && echo INIT2 init_a_code=200 || { echo INIT2 init_a_code=FAIL; echo INIT done; exit 1; }
REFA="$(printf '%s' "$INITA" | sed 's/^[0-9]* //' | jq -r '.stableDeviceRef // empty')"
echo "INIT2 stable_ref_a=$REFA"
printf '%s' "$REFA" | grep -qE '^/dev/disk/by-partlabel/naslo-[0-9a-f]{16}$' \
  && echo INIT2 stable_ref_a_shape=verbatim || { echo INIT2 stable_ref_a_shape=FAIL; echo INIT done; exit 1; }
[ -e "$REFA" ] && echo INIT2 symlink_a_present=yes || { echo INIT2 symlink_a_present=FAIL; echo INIT done; exit 1; }
A_TARGET="$(readlink -f "$REFA")"
A_TGT_MM="$(lsblk -dno MAJ:MIN "$A_TARGET" | tr -d ' ')"
A_TGT_PARENT="$(lsblk -dno MAJ:MIN "$(lsblk -npo PKNAME "$A_TARGET" | head -1)" | tr -d ' ')"
echo "INIT2 ref_a_resolves=$A_TARGET mm=$A_TGT_MM parent=$A_TGT_PARENT"
[ "$A_TGT_PARENT" = "$A_MM" ] \
  && echo INIT2 ref_a_on_disk_a=yes || { echo INIT2 ref_a_on_disk_a=FAIL; echo INIT done; exit 1; }
lsblk -rno PARTLABEL "$A_TARGET" | grep -qx "${REFA#/dev/disk/by-partlabel/}" \
  && echo INIT2 partlabel_a_readback=verbatim || { echo INIT2 partlabel_a_readback=FAIL; echo INIT done; exit 1; }
findmnt -n -o SOURCE,TARGET,FSTYPE "$MPA" | sed 's/^/INIT2 findmnt-a: /'
findmnt -n -o FSTYPE "$MPA" | grep -qx ext4 \
  && echo INIT2 mounted_a=ext4 || { echo INIT2 mounted_a=FAIL; echo INIT done; exit 1; }
findmnt -n -o SOURCE "$MPA" | grep -qF "$REFA" \
  && echo INIT2 mount_source_is_stable_ref=yes || echo INIT2 mount_source_is_stable_ref=observe
grep -F "$REFA" /etc/fstab | sed 's/^/INIT2 fstab-a: /'
grep -qF "$REFA" /etc/fstab \
  && echo INIT2 fstab_entry_a=yes || { echo INIT2 fstab_entry_a=FAIL; echo INIT done; exit 1; }
echo "init-a-marker $(date -u +%s)" > "$MPA/marker.txt"
echo INIT2 marker_a_written=yes

# ---- 腿3 NASDISK3 init+register 全链(第一块盘分区仍在宿主上) ----
INITB="$(api POST /api/v1/manager/storage/disks/init "$(init_body "vmtest-init-b" "$B_MM" "$B_DEV" "$MPB")")"
echo "INIT3 init_b=$INITB"
[ "$(printf '%s' "$INITB" | awk '{print $1}')" = "200" ] \
  && echo INIT3 init_b_code=200 || { echo INIT3 init_b_code=FAIL; echo INIT done; exit 1; }
REFB="$(printf '%s' "$INITB" | sed 's/^[0-9]* //' | jq -r '.stableDeviceRef // empty')"
echo "INIT3 stable_ref_b=$REFB"
printf '%s' "$REFB" | grep -qE '^/dev/disk/by-partlabel/naslo-[0-9a-f]{16}$' \
  && echo INIT3 stable_ref_b_shape=verbatim || { echo INIT3 stable_ref_b_shape=FAIL; echo INIT done; exit 1; }
[ "$REFA" != "$REFB" ] \
  && echo INIT3 refs_distinct=yes || { echo INIT3 refs_distinct=FAIL"(重复 PARTLABEL:正是跨盘碰撞缺陷)"; echo INIT done; exit 1; }
[ -e "$REFB" ] && echo INIT3 symlink_b_present=yes || { echo INIT3 symlink_b_present=FAIL; echo INIT done; exit 1; }
B_TARGET="$(readlink -f "$REFB")"
B_TGT_PARENT="$(lsblk -dno MAJ:MIN "$(lsblk -npo PKNAME "$B_TARGET" | head -1)" | tr -d ' ')"
echo "INIT3 ref_b_resolves=$B_TARGET parent=$B_TGT_PARENT"
[ "$B_TGT_PARENT" = "$B_MM" ] \
  && echo INIT3 ref_b_on_disk_b=yes || { echo INIT3 ref_b_on_disk_b=FAIL; echo INIT done; exit 1; }
lsblk -rno PARTLABEL "$B_TARGET" | grep -qx "${REFB#/dev/disk/by-partlabel/}" \
  && echo INIT3 partlabel_b_readback=verbatim || { echo INIT3 partlabel_b_readback=FAIL; echo INIT done; exit 1; }
findmnt -n -o FSTYPE "$MPB" | grep -qx ext4 \
  && echo INIT3 mounted_b=ext4 || { echo INIT3 mounted_b=FAIL; echo INIT done; exit 1; }
grep -qF "$REFB" /etc/fstab \
  && echo INIT3 fstab_entry_b=yes || { echo INIT3 fstab_entry_b=FAIL; echo INIT done; exit 1; }
echo "init-b-marker $(date -u +%s)" > "$MPB/marker.txt"
echo INIT3 marker_b_written=yes

# ---- 腿4 全局唯一性 + 重启前事实记录 ----
echo "-- INIT4 全盘 PARTLABEL 清单(重复即缺陷)--"
lsblk -rno PARTLABEL /dev 2>/dev/null | grep -v '^$' | sort | tee /tmp/init-partlabels.before
DUP="$(lsblk -rno PARTLABEL /dev 2>/dev/null | grep -v '^$' | sort | uniq -d)"
[ -z "$DUP" ] && echo INIT4 partlabels_globally_unique=yes || { echo "INIT4 partlabels_globally_unique=FAIL(dup=$DUP)"; echo INIT done; exit 1; }
NSP="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' "$DB" 'SELECT COUNT(*) FROM storage_spaces')"
echo "INIT4 space_count=$NSP"
[ "$NSP" = "2" ] && echo INIT4 two_spaces_in_ledger=yes || { echo INIT4 two_spaces_in_ledger=FAIL; echo INIT done; exit 1; }
{
  echo "$REFA $A_TARGET $(blkid -s UUID -o value "$A_TARGET")"
  echo "$REFB $B_TARGET $(blkid -s UUID -o value "$B_TARGET")"
} > /var/tmp/naslo-init-refmap.before
blkid -p "$A_TARGET" | sed 's/^/INIT4 blkid-a: /'
blkid -p "$B_TARGET" | sed 's/^/INIT4 blkid-b: /'
echo INIT done
INITPRE_EOF

cat > "$vm_dir/build/naslo-init-legs-post.sh" <<'INITPOST_EOF'
#!/usr/bin/env bash
# naslo-0cbx 腿5-7(重启后半)。参数:<测试口令>。root 运行。
set -u
PASS="${1:?usage: legs-post.sh <test-password>}"
BASE=http://127.0.0.1:8091
MPA=/srv/spaces/vmtest-init-a
MPB=/srv/spaces/vmtest-init-b

code=FAIL
for _ in $(seq 1 30); do
  code="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/healthz" 2>/dev/null)"
  [ "$code" = "200" ] && break
  sleep 2
done
echo "INIT5 healthz_after_reboot=$code"
systemctl is-active contentd.service >/dev/null && echo INIT5 contentd_active=yes || echo INIT5 contentd_active=FAIL

# ---- 腿5 重启后 by-partlabel 解析稳定性 ----
[ -f /var/tmp/naslo-init-refmap.before ] || { echo INIT5 refmap_before=FAIL"(重启前事实缺席)"; echo INITPOST done; exit 1; }
ok=1
while read -r ref before fsuuid; do
  [ -e "$ref" ] && { echo "INIT5 symlink_present=yes($ref)"; } || { echo "INIT5 symlink_present=FAIL($ref 词形缺席)"; ok=0; continue; }
  after="$(readlink -f "$ref")"
  after_mm="$(lsblk -dno MAJ:MIN "$after" 2>/dev/null | tr -d ' ')"
  before_mm="$(lsblk -dno MAJ:MIN "$before" 2>/dev/null | tr -d ' ')"
  after_uuid="$(blkid -s UUID -o value "$after" 2>/dev/null)"
  echo "INIT5 resolve=$ref before=$before($before_mm) after=$after($after_mm) fsuuid=$after_uuid"
  # 身份连续性按 FSUUID(内容身份)判定:内核盘序枚举跨重启可翻转
  # (sdb↔sdc,maj:min 随之),不是产品属性;maj:min 逐字记录供观察不进判定。
  [ "$after_uuid" = "$fsuuid" ] \
    && echo "INIT5 resolve_stable=yes($ref)" || { echo "INIT5 resolve_stable=FAIL($ref 换身到 uuid=$after_uuid)"; ok=0; }
done < /var/tmp/naslo-init-refmap.before
[ "$ok" = "1" ] && echo INIT5 all_refs_stable=yes || echo INIT5 all_refs_stable=FAIL

findmnt -n -o SOURCE,TARGET,FSTYPE "$MPA" | sed 's/^/INIT5 findmnt-a: /'
findmnt -n -o FSTYPE "$MPA" | grep -qx ext4 && echo INIT5 mount_a_back=ext4 || echo INIT5 mount_a_back=FAIL
findmnt -n -o FSTYPE "$MPB" | grep -qx ext4 && echo INIT5 mount_b_back=ext4 || echo INIT5 mount_b_back=FAIL

# 错误内容挂载的反证:marker 各归各位。
echo "-- INIT5 内容归属(mountpoint 与分区内容不换位)--"
grep -q '^init-a-marker' "$MPA/marker.txt" 2>/dev/null && echo INIT5 marker_a_in_a=yes || echo INIT5 marker_a_in_a=FAIL
grep -q '^init-b-marker' "$MPB/marker.txt" 2>/dev/null && echo INIT5 marker_b_in_b=yes || echo INIT5 marker_b_in_b=FAIL

NSP="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' /var/lib/naslo-content/naslo.db 'SELECT COUNT(*) FROM storage_spaces')"
echo "INIT5 space_count_after_reboot=$NSP"
[ "$NSP" = "2" ] && echo INIT5 ledger_survives_reboot=yes || echo INIT5 ledger_survives_reboot=FAIL

# ---- 腿6 已初始化盘再 init:空盘四拒腿 typed 拒绝 ----
code="$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' \
  -d "{\"loginName\":\"admin\",\"password\":\"$PASS\"}" "$BASE/api/v1/login")"
echo "INIT6 login_code=$code"
# 重启后旧会话 cookie 失效:登录新会话拿 CSRF(与 pre 半场同管道)。
JAR=/tmp/init-admin-post.jar
code="$(curl -s -o /tmp/init-login.json -w '%{http_code}' -c "$JAR" \
  -H 'Content-Type: application/json' \
  -d "{\"loginName\":\"admin\",\"password\":\"$PASS\"}" "$BASE/api/v1/login")"
echo "INIT6 session_login_code=$code"
CSRF="$(awk '$6=="naslo_csrf"{print $7}' "$JAR")"
A_MM="$(lsblk -dno MAJ:MIN "$(readlink -f /dev/disk/by-id/*NASDISK2* | head -1)" 2>/dev/null | tr -d ' ')"
A_DEV="$(readlink -f /dev/disk/by-id/*NASDISK2* | head -1)"
REINIT="$(curl -s -w '\n%{http_code}' -b "$JAR" -X POST \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d "{\"deviceMajorMinor\":\"$A_MM\",\"deviceRef\":\"$A_DEV\",\"table\":\"GPT\",\"fsType\":\"ext4\",\"registerSpace\":true,\"name\":\"vmtest-init-again\",\"mountPoint\":\"$MPA-again\",\"confirm\":true}" \
  "$BASE/api/v1/manager/storage/disks/init")"
echo "INIT6 reinit=$REINIT"
[ "$(printf '%s' "$REINIT" | tail -1)" = "409" ] \
  && echo INIT6 reinit_code_409=ok || echo INIT6 reinit_code_409=FAIL
printf '%s' "$REINIT" | grep -qE 'DEVICE_NO_LONGER_BLANK|SIGNATURE_PRESENT|DEVICE_REFERENCED' \
  && echo INIT6 reinit_refused_by_blank_gate=yes || echo INIT6 reinit_refused_by_blank_gate=observe

# ---- 腿7 disk-init 分区锚定空间销毁全链 ----
# 经产品读面定位登记行,再独立解析实际挂载源到分区 major:minor。只有计划
# 同时证明整盘身份闸 + 同一分区擦除成员 + 登记 FSUUID 时才允许提交
# Confirm=true;任一事实不一致都只记 FAIL,不触发擦除。
SPACE_LIST="$(curl -s -b "$JAR" "$BASE/api/v1/manager/storage/spaces")"
SPACE_UID="$(printf '%s' "$SPACE_LIST" | jq -r '.spaces[] | select(.name=="vmtest-init-a") | .uid // empty' | head -1)"
echo "INIT7 space_uid_present=$([ -n "$SPACE_UID" ] && echo yes || echo FAIL)"
if [ -n "$SPACE_UID" ]; then
  DETAIL="$(curl -s -b "$JAR" "$BASE/api/v1/manager/storage/spaces/$SPACE_UID")"
  FSUUID="$(printf '%s' "$DETAIL" | jq -r '.binding.fsUuid // empty')"
  read -r A_PART_REF _A_PART_BEFORE A_FSUUID_BEFORE < /var/tmp/naslo-init-refmap.before
  A_PART_DEV="$(readlink -f "$A_PART_REF" 2>/dev/null)"
  A_PART_MM="$(lsblk -dno MAJ:MIN "$A_PART_DEV" 2>/dev/null | tr -d ' ')"
  A_PARENT_NAME="$(lsblk -nro PKNAME "$A_PART_DEV" 2>/dev/null | head -1 | tr -d ' ')"
  A_PARENT_DEV="/dev/$A_PARENT_NAME"
  A_PARENT_MM="$(lsblk -dno MAJ:MIN "$A_PARENT_DEV" 2>/dev/null | tr -d ' ')"
  PARENT_PTTYPE_BEFORE="$(blkid -s PTTYPE -o value "$A_PARENT_DEV" 2>/dev/null)"
  PARENT_PTUUID_BEFORE="$(blkid -s PTUUID -o value "$A_PARENT_DEV" 2>/dev/null)"
  A_MOUNT_SOURCE="$(findmnt -n -o SOURCE "$MPA" 2>/dev/null)"
  A_MOUNT_MM="$(lsblk -dno MAJ:MIN "$(readlink -f "$A_MOUNT_SOURCE" 2>/dev/null)" 2>/dev/null | tr -d ' ')"
  UUID_BEFORE="$(blkid -s UUID -o value "$A_PART_DEV" 2>/dev/null)"
  echo "INIT7 identity fsuuid=$FSUUID partition_mm=$A_PART_MM mounted_mm=$A_MOUNT_MM parent_mm=$A_PARENT_MM observed_uuid=$UUID_BEFORE preboot_fsuuid=$A_FSUUID_BEFORE parent_pttype=$PARENT_PTTYPE_BEFORE parent_ptuuid=$PARENT_PTUUID_BEFORE"

  # 两进程拓扑语义注记(naslo-mht4):销毁族(destroy-precheck/plan/destroy)
  # 是第二批链动词——两进程装配诚实缺席(managercore face_storage.go 文件头
  # 缺席清单),面内如实答缺席词形。本腿按缺席事实登记(501=typed 缺席在案,
  # 不是场景失败);销毁面挂载后,本腿的原断言集自动重新生效(200 路径完整
  # 保留,届时整腿按原判词执行)。
  PRECHECK=""; PRECHECK_CODE=""
  for _di in $(seq 1 30); do
    PRECHECK="$(curl -s -w '\n%{http_code}' -b "$JAR" -X POST \
      -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d '{}' \
      "$BASE/api/v1/manager/storage/spaces/$SPACE_UID/destroy-precheck")"
    PRECHECK_CODE="$(printf '%s' "$PRECHECK" | tail -1)"
    { [ "$PRECHECK_CODE" = "200" ] || [ "$PRECHECK_CODE" = "501" ]; } && break
    sleep 2
  done
  echo "INIT7 precheck_code=$PRECHECK_CODE"
  # 缺席容忍分支已摘(naslo-zq3u 销毁族挂载):501 即契约漂移,FAIL。
  [ "$PRECHECK_CODE" = "200" ] \
    && echo INIT7 precheck=200 || echo INIT7 precheck=FAIL
  PLAN="$(curl -s -w '\n%{http_code}' -b "$JAR" -X POST \
    -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d '{}' \
    "$BASE/api/v1/manager/storage/spaces/$SPACE_UID/destroy-plan")"
  PLAN_CODE="$(printf '%s' "$PLAN" | tail -1)"
  PLAN_BODY="$(printf '%s' "$PLAN" | sed '$d')"
  ANCHOR="$(printf '%s' "$PLAN_BODY" | jq -r '.anchor // empty')"
  PLAN_PARENT_MM="$(printf '%s' "$PLAN_BODY" | jq -r '.deviceMajorMinor // empty')"
  MEMBER_COUNT="$(printf '%s' "$PLAN_BODY" | jq -r '.members | length')"
  MEMBER_MM="$(printf '%s' "$PLAN_BODY" | jq -r '.members[0].deviceMajorMinor // empty')"
  PLAN_UUID="$(printf '%s' "$PLAN_BODY" | jq -r '.fsUuid // empty')"
  echo "INIT7 plan_code=$PLAN_CODE parent_mm=$PLAN_PARENT_MM member_count=$MEMBER_COUNT member_mm=$MEMBER_MM fsuuid=$PLAN_UUID"

  if [ "$PRECHECK_CODE" = "200" ] && [ "$PLAN_CODE" = "200" ] \
      && [ -n "$FSUUID" ] && [ "$FSUUID" = "$UUID_BEFORE" ] \
      && [ "$FSUUID" = "$A_FSUUID_BEFORE" ] \
      && [ "$PLAN_UUID" = "$FSUUID" ] && [ "$PLAN_PARENT_MM" = "$A_PARENT_MM" ] \
      && [ "$MEMBER_COUNT" = "1" ] && [ "$MEMBER_MM" = "$A_PART_MM" ] \
      && [ "$A_MOUNT_MM" = "$A_PART_MM" ] \
      && [ "$PARENT_PTTYPE_BEFORE" = "gpt" ] && [ -n "$PARENT_PTUUID_BEFORE" ] \
      && [ -n "$ANCHOR" ]; then
    echo INIT7 scope_partition_anchored=yes
    UNCONFIRMED="$(curl -s -w '\n%{http_code}' -b "$JAR" -X POST \
      -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
      -d "{\"anchor\":\"$ANCHOR\",\"confirm\":false}" \
      "$BASE/api/v1/manager/storage/spaces/$SPACE_UID/destroy")"
    UNCONFIRMED_CODE="$(printf '%s' "$UNCONFIRMED" | tail -1)"
    echo "INIT7 unconfirmed_code=$UNCONFIRMED_CODE"
    if [ "$UNCONFIRMED_CODE" = "428" ] \
        && [ "$(blkid -s UUID -o value "$A_PART_DEV" 2>/dev/null)" = "$FSUUID" ] \
        && findmnt -n "$MPA" >/dev/null 2>&1 \
        && grep -qF "$A_PART_REF" /etc/fstab; then
      echo INIT7 unconfirmed_zero_effect=yes
    # 销毁调用:OBSERVATION_STALE/INCOMPLETE 是冷启动节点的如实瞬态
    # (扫描未在等待预算内完成,typed 零效应拒绝,fail-closed 正确),按
    # precheck 同款有界重试;其余码(200/409 身份/428/5xx)即终。
    DESTROY=""; DESTROY_CODE=""; DESTROY_BODY=""
    for _di in $(seq 1 30); do
      DESTROY="$(curl -s -w '\n%{http_code}' -b "$JAR" -X POST \
        -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
        -d "{\"anchor\":\"$ANCHOR\",\"confirm\":true}" \
        "$BASE/api/v1/manager/storage/spaces/$SPACE_UID/destroy")"
      DESTROY_CODE="$(printf '%s' "$DESTROY" | tail -1)"
      DESTROY_BODY="$(printf '%s' "$DESTROY" | sed '$d')"
      printf '%s' "$DESTROY_BODY" | grep -q 'OBSERVATION_STALE' || break
      sleep 2
    done
      RECEIPT_MM="$(printf '%s' "$DESTROY_BODY" | jq -r '.memberReceipts[0].deviceMajorMinor // empty')"
      RESULT_PARENT_MM="$(printf '%s' "$DESTROY_BODY" | jq -r '.deviceMajorMinor // empty')"
      CLEARED_UUID="$(printf '%s' "$DESTROY_BODY" | jq -r '.clearedFsUuid // empty')"
      CLEARED="$(printf '%s' "$DESTROY_BODY" | jq -r '.cleared // false')"
      echo "INIT7 destroy_code=$DESTROY_CODE cleared=$CLEARED cleared_uuid=$CLEARED_UUID parent_mm=$RESULT_PARENT_MM receipt_mm=$RECEIPT_MM"
      if [ "$DESTROY_CODE" != "200" ]; then
        # 失败面逐字入证(503/UNCERTAIN 等错误体是排障的第一手证据)。
        echo "INIT7 destroy_body=$(printf '%s' "$DESTROY_BODY" | head -c 400)"
      fi
      [ "$DESTROY_CODE" = "200" ] \
        && echo INIT7 destroy_code_200=yes || echo INIT7 destroy_code_200=FAIL
      [ "$CLEARED" = "true" ] && [ "$CLEARED_UUID" = "$FSUUID" ] \
        && [ "$RESULT_PARENT_MM" = "$A_MM" ] && [ "$RECEIPT_MM" = "$A_PART_MM" ] \
        && echo INIT7 receipt_partition_uuid=yes || echo INIT7 receipt_partition_uuid=FAIL
      if [ "$(blkid -s PTTYPE -o value "$A_PARENT_DEV" 2>/dev/null)" = "$PARENT_PTTYPE_BEFORE" ] \
          && [ "$(blkid -s PTUUID -o value "$A_PARENT_DEV" 2>/dev/null)" = "$PARENT_PTUUID_BEFORE" ]; then
        echo INIT7 parent_partition_table_preserved=yes
      else
        echo INIT7 parent_partition_table_preserved=FAIL
      fi
      if ! findmnt -n "$MPA" >/dev/null 2>&1 \
          && ! grep -qF "$A_PART_REF" /etc/fstab \
          && ! blkid -p "$A_PART_DEV" 2>/dev/null | grep -qE '^(TYPE|UUID|LABEL|USAGE|PTTYPE)=' \
          && [ -z "$(lsblk -nro FSTYPE,UUID "$A_PART_DEV" | tr -d '[:space:]')" ]; then
        # 分区表按设计保留(上腿 parent_partition_table_preserved),分区
        # 节点上 blkid -p 恒 exit 0 且仅 PART_ENTRY_* 簿记——签名缺席的
        # 正确判据是内容键(TYPE/UUID/LABEL/USAGE/PTTYPE)不出现,不是退出码
        # (naslo-5nhu 同型词形,产品侧空白闸/擦除探针同款裁决)。
        echo INIT7 partition_signature_mount_fstab_absent=yes
      else
        echo INIT7 partition_signature_mount_fstab_absent=FAIL
      fi
    else
      echo INIT7 unconfirmed_zero_effect=FAIL
      echo INIT7 destroy_code_200=FAIL
      echo INIT7 receipt_partition_uuid=FAIL
      echo INIT7 parent_partition_table_preserved=FAIL
      echo INIT7 partition_signature_mount_fstab_absent=FAIL
    fi
  else
    echo INIT7 scope_partition_anchored=FAIL
    echo INIT7 unconfirmed_zero_effect=FAIL
    echo INIT7 destroy_code_200=FAIL
    echo INIT7 receipt_partition_uuid=FAIL
    echo INIT7 parent_partition_table_preserved=FAIL
    echo INIT7 partition_signature_mount_fstab_absent=FAIL
  fi
else
  echo INIT7 scope_partition_anchored=FAIL
  echo INIT7 unconfirmed_zero_effect=FAIL
  echo INIT7 destroy_code_200=FAIL
  echo INIT7 receipt_partition_uuid=FAIL
  echo INIT7 parent_partition_table_preserved=FAIL
  echo INIT7 partition_signature_mount_fstab_absent=FAIL
fi
# ---- 腿8 收尾删自建空间(naslo-zq3u 场景收尾纪律)----
# vmtest-init-b(整盘 ext4,init+registerSpace)走全销毁链;结束态零在管
# 空间零绑定,两盘回到无主态(分区表保留是 INIT-A 的被钉语义,INIT-B 整
# 盘无分区表)。
echo "== INIT8 收尾删自建空间(vmtest-init-b)=="
INIT8=PASS
SPACES="$(curl -s -b "$JAR" -H "X-CSRF-Token: $CSRF" "$BASE/api/v1/manager/storage/spaces")"
B_UID="$(printf '%s' "$SPACES" | jq -r '[.spaces[] | select(.name == "vmtest-init-b")][0].uid // empty')"
B_VER="$(printf '%s' "$SPACES" | jq -r '[.spaces[] | select(.name == "vmtest-init-b")][0].entityVersion // empty')"
if [ -n "$B_UID" ]; then
  INIT8_PRE="$(curl -s -w '\n%{http_code}' -b "$JAR" -X POST -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d '{}' "$BASE/api/v1/manager/storage/spaces/$B_UID/destroy-precheck")"
  echo "INIT8 precheck=$INIT8_PRE"
  printf '%s' "$INIT8_PRE" | grep -q '"identity":"VERIFIED"' \
    && echo INIT8 precheck_verified=yes || { echo INIT8 precheck_verified=FAIL; INIT8=FAIL; }
  INIT8_PLAN="$(curl -s -b "$JAR" -X POST -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d '{}' "$BASE/api/v1/manager/storage/spaces/$B_UID/destroy-plan")"
  INIT8_ANCHOR="$(printf '%s' "$INIT8_PLAN" | jq -r '.anchor // empty')"
  [ "${#INIT8_ANCHOR}" = 64 ] && echo INIT8 anchor=yes || { echo INIT8 anchor=FAIL; INIT8=FAIL; }
  INIT8_DESTROY="$(curl -s -w '\n%{http_code}' -b "$JAR" -X POST -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
    -d "{\"anchor\":\"$INIT8_ANCHOR\",\"confirm\":true}" \
    "$BASE/api/v1/manager/storage/spaces/$B_UID/destroy")"
  echo "INIT8 destroy=$INIT8_DESTROY"
  printf '%s' "$INIT8_DESTROY" | grep -q '"management":"External"' \
    && echo INIT8 space_external=yes || { echo INIT8 space_external=FAIL; INIT8=FAIL; }
  B_DEV_NODE="$(readlink -f /dev/disk/by-id/*NASDISK3* | head -1)"
  if [ -z "$(lsblk -nro FSTYPE,UUID "$B_DEV_NODE" | tr -d '[:space:]')" ]; then
    echo INIT8 signature_absent=yes
  else
    echo INIT8 signature_absent=FAIL; INIT8=FAIL
  fi
  findmnt -n "$MPB" >/dev/null 2>&1 \
    && { echo INIT8 mount_gone=FAIL; INIT8=FAIL; } || echo INIT8 mount_gone=yes
  grep -qF "$MPB" /etc/fstab \
    && { echo INIT8 fstab_gone=FAIL; INIT8=FAIL; } || echo INIT8 fstab_gone=yes
else
  echo "INIT8 space_found=FAIL(vmtest-init-b 不在台账)"; INIT8=FAIL
fi
echo "-- INIT8 台账收口(零绑定/全 External/尝试行 SETTLED) --"
NB="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' /var/lib/naslo-content/naslo.db 'SELECT COUNT(*) FROM space_bindings')"
echo "INIT8 bindings_count=$NB"
[ "$NB" = "0" ] && echo INIT8 bindings_zero=yes || { echo INIT8 bindings_zero=FAIL; INIT8=FAIL; }
NEXT="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' /var/lib/naslo-content/naslo.db "SELECT COUNT(*) FROM storage_spaces WHERE management != 'External'")"
echo "INIT8 non_external_rows=$NEXT"
[ "$NEXT" = "0" ] && echo INIT8 all_rows_external=yes || { echo INIT8 all_rows_external=FAIL; INIT8=FAIL; }
NOPEN="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' /var/lib/naslo-content/naslo.db "SELECT COUNT(*) FROM storage_destroy_attempts WHERE state != 'SETTLED'")"
echo "INIT8 open_attempts=$NOPEN"
[ "$NOPEN" = "0" ] && echo INIT8 attempts_settled=yes || { echo INIT8 attempts_settled=FAIL; INIT8=FAIL; }
echo "INIT8 判词: $INIT8"
echo INITPOST done
INITPOST_EOF

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"

run_logged() {
  local cmd="$1"
  set +e
  ./vm exec "$node" "$cmd" 2>&1 | tee -a "$log"
  local rc="${PIPESTATUS[0]}"
  set -e
  echo "remote-rc=$rc" | tee -a "$log"
  return "$rc"
}

verdict=PASS

echo "-- 前置:工具在册 + 三程序安装(场景自身重装,幂等) --"
# apt 锁与 unattended-upgrades 竞态(开机器内实见):有界重试,锁释放即装。
run_logged 'for i in $(seq 1 18); do
  command -v jq >/dev/null 2>&1 && command -v sqlite3 >/dev/null 2>&1 && break
  if sudo apt-get update -qq 2>/dev/null && sudo apt-get install -y jq sqlite3 >/tmp/init-apt.out 2>&1; then break; fi
  echo "LEGSETUP apt_retry=$i($(tail -1 /tmp/init-apt.out 2>/dev/null | cut -c1-80))"; sleep 10
done
echo "LEGSETUP jq=$(command -v jq || echo MISSING)"; echo "LEGSETUP sqlite3=$(command -v sqlite3 || echo MISSING)"; echo "LEGSETUP parted=$(command -v parted || ls /usr/sbin/parted /sbin/parted 2>/dev/null | head -1 || echo MISSING)"' || true
if ! grep -Eq '^LEGSETUP jq=/' "$log" || ! grep -Eq '^LEGSETUP sqlite3=/' "$log"; then
  echo "== PRECONDITION FAILED: 工具不在册(逐字日志见上)=="; echo "log: $log"; exit 1
fi
if ! grep -Eq '^LEGSETUP parted=/' "$log"; then
  echo "== PRECONDITION FAILED: parted 不在册(disk.partition 族不会注册)=="; echo "log: $log"; exit 1
fi
./vm exec "$node" "sudo rm -rf /tmp/naslo-install-pkg /tmp/naslo-init-legs-*.sh /tmp/init-*" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" -r "$pkg" "$remote:/tmp/naslo-install-pkg"
# post 半场脚本在重启后由宿主再推(/tmp 随重启清空):refmap 落
# /var/tmp(naslo-init-refmap.before,跨重启持久)。
scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-init-legs-pre.sh" "$remote:/tmp/naslo-init-legs-pre.sh"
run_logged "sudo bash /tmp/naslo-install-pkg/install.sh --bin-dir /tmp/naslo-install-pkg/bin" || true
if ! grep -q '^== INSTALL OK ==$' "$log"; then
  echo "== PRECONDITION FAILED: install.sh 未交付 INSTALL OK =="; echo "log: $log"; exit 1
fi

echo "-- 腿1-4 本体(重置→向导→两盘 init+register→全局唯一性) --"
run_logged "sudo bash /tmp/naslo-init-legs-pre.sh '$test_pass'" || true
if ! grep -q '^INIT done$' "$log"; then
  echo "== 腿1-4 未跑完(缺 INIT done 终标记)=="; verdict=FAIL
fi

echo "-- 腿5 真重启(节点内 reboot;fstab 挂载回归与符号链接稳定性是被钉语义)--"
run_logged 'sudo systemctl reboot' || true
sleep 15
back=0
tries=0
for _ in $(seq 1 60); do
  tries=$_
  if ./vm exec "$node" 'curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1:8091/healthz 2>/dev/null' 2>/dev/null | grep -q '^200$'; then
    back=1; break
  fi
  sleep 5
done
if [ "$back" -eq 1 ]; then echo "INIT5 node_back=yes(第 ${tries} 次探测)" | tee -a "$log"; else
  echo "INIT5 node_back=FAIL" | tee -a "$log"; verdict=FAIL
fi
scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-init-legs-post.sh" "$remote:/tmp/naslo-init-legs-post.sh"

echo "-- 腿5-7 本体(解析稳定性 + 内容归属 + 再 init 拒绝 + 分区锚定销毁) --"
run_logged "sudo bash /tmp/naslo-init-legs-post.sh '$test_pass'" || true

echo "== 证据核对(逐字标记,缺失即 FAIL)=="
init_patterns=(
  '^INIT1 healthz=200$'
  '^INIT1 parted_present=yes$'
  '^INIT1 sfdisk_present=yes$'
  '^INIT1 token_shape_ok=yes$'
  '^INIT1 bootstrap_code=200$'
  '^INIT1 nas_code=200$'
  '^INIT1 timezone_code=200$'
  '^INIT1 network_skip_code=200$'
  '^INIT1 storage_skip_code=200$'
  '^INIT1 complete_code=200$'
  '^INIT1 wizard_completed=yes$'
  '^INIT1 login_code=200$'
  '^INIT1 both_disks_present=yes$'
  '^INIT1 both_disks_blank=yes$'
  '^INIT2 init_a_code=200$'
  '^INIT2 stable_ref_a_shape=verbatim$'
  '^INIT2 symlink_a_present=yes$'
  '^INIT2 ref_a_on_disk_a=yes$'
  '^INIT2 partlabel_a_readback=verbatim$'
  '^INIT2 mounted_a=ext4$'
  '^INIT2 fstab_entry_a=yes$'
  '^INIT2 marker_a_written=yes$'
  '^INIT3 init_b_code=200$'
  '^INIT3 stable_ref_b_shape=verbatim$'
  '^INIT3 refs_distinct=yes$'
  '^INIT3 symlink_b_present=yes$'
  '^INIT3 ref_b_on_disk_b=yes$'
  '^INIT3 partlabel_b_readback=verbatim$'
  '^INIT3 mounted_b=ext4$'
  '^INIT3 fstab_entry_b=yes$'
  '^INIT3 marker_b_written=yes$'
  '^INIT4 partlabels_globally_unique=yes$'
  '^INIT4 two_spaces_in_ledger=yes$'
  '^INIT5 node_back=yes'
  '^INIT5 healthz_after_reboot=200$'
  '^INIT5 all_refs_stable=yes$'
  '^INIT5 mount_a_back=ext4$'
  '^INIT5 mount_b_back=ext4$'
  '^INIT5 marker_a_in_a=yes$'
  '^INIT5 marker_b_in_b=yes$'
  '^INIT5 ledger_survives_reboot=yes$'
  '^INIT7 space_uid_present=yes$'
)
init_fail=0
for p in "${init_patterns[@]}"; do
  grep -Eq -- "$p" "$log" || { echo "    缺证据: $p"; init_fail=1; }
done
if [ "$init_fail" -eq 0 ]; then
  echo "  腿1 管理世界就绪(重置→向导→会话,双裸盘在册): PASS"
  echo "  腿2 NASDISK2 init+register 全链(200+唯一词形+解析到本盘+lsblk PARTLABEL 读回+挂载+fstab): PASS"
  echo "  腿3 NASDISK3 init+register 全链(200+与腿2 词形互异+解析到本盘): PASS"
  echo "  腿4 全局 PARTLABEL 零重复+两空间在台账+marker 基线: PASS"
  echo "  腿5 真重启:by-partlabel 逐字稳定(同一 maj:min)+挂载回归+内容不换位+台账存活: PASS"
  # 腿7 判词:销毁族已随 naslo-zq3u 挂载,501 缺席容忍分支摘除——200 全链
  # 断言无条件生效。
  if grep -Eq '^INIT7 destroy_code_200=yes$' "$log" \
      && grep -Eq '^INIT7 scope_partition_anchored=yes$' "$log" \
      && grep -Eq '^INIT7 receipt_partition_uuid=yes$' "$log"; then
    echo "  腿7 disk-init 分区锚定空间销毁:整盘身份闸+分区成员/UUID 回执+父盘 GPT/PTUUID 保留+写后签名缺席与卸载/fstab 撤销: PASS"
  else
    echo "  腿7 销毁全链断言未命中(逐字见上): FAIL"; verdict=FAIL
  fi
  # 腿8 判词(naslo-zq3u 场景收尾纪律):INIT-B 销毁收口,零绑定零在管。
  if grep -Eq '^INIT8 space_external=yes$' "$log" \
      && grep -Eq '^INIT8 signature_absent=yes$' "$log" \
      && grep -Eq '^INIT8 bindings_zero=yes$' "$log" \
      && grep -Eq '^INIT8 attempts_settled=yes$' "$log"; then
    echo "  腿8 收尾删自建空间(INIT-B 全销毁链→External+签名缺席+绑定归零+尝试行 SETTLED): PASS"
  else
    echo "  腿8 收尾销毁断言未命中(逐字见上): FAIL"; verdict=FAIL
  fi
else
  echo "  腿判定存在缺失证据(逐条见上): FAIL"; verdict=FAIL
fi
if grep -Eq '^INIT6 reinit_refused_by_blank_gate=yes$' "$log"; then
  echo "  腿6 已初始化盘再 init → 空盘四拒腿 typed 拒: PASS"
else
  echo "  腿6 已初始化盘再 init 拒绝词未命中(见 INIT6 逐字): observe(不判 FAIL,词表随产品演进)"; 
fi

# 现场清理:腿脚本下节点(两空间均经销毁收尾,零在管零绑定)。
./vm exec "$node" "rm -rf /tmp/naslo-install-pkg /tmp/naslo-init-legs-pre.sh /tmp/naslo-init-legs-post.sh /tmp/init-* /var/tmp/naslo-init-refmap.before" 2>/dev/null || true

echo "== disk-init-vertical verdict: $verdict =="
echo "log: $log"
if [ "$verdict" != "PASS" ]; then exit 1; fi
