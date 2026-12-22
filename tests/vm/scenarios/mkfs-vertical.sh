#!/usr/bin/env bash
# naslo-1pq VM 腿:helper 特权动作族真实格式化(mkfs)全链实机竖切——经
# create-disk API(两进程形态经 contentd 编排,宿主腿在 nas-manager)对
# scratch 数据盘走「安全闸→helper 真实 mkfs→blkid
# 写后读回→台账+挂载+fstab 结算」全链;幂等护栏(同盘再次 create 被
# DEVICE_NO_LONGER_BLANK 拒)与依赖断供护栏(stop helper 后 create 得
# DEPENDENCY_BLOCKED)。Debian 缺省 /sbin/mkfs.ext4+/sbin/blkid 即覆盖
# (xfs 腿需 xfsprogs,不在本轮)。
#
# 形态:contentd(loopback API)+ nas-manager/nas-helper(编排/特权通道)都为本节点
# 已安装栈;管理员会话经配置重置+首装向导现场建立(重置是产品自身路径,
# 旧世界留产物目录;重置理由:上一世界的管理员凭据不在本轮夹具内)。
# create-disk 请求走 plan 展示→创建执行两步(与产品 UI 同序);请求身份
# (deviceMajorMinor/deviceRef)取自 plan 与 by-id 实链,expected* 不预填
# (让闸以扫描事实裁决)。
#
# 销毁族真销毁验收(naslo-zq3u 摘除缺席;eh4 配方转正):两进程装配上
# destroy-precheck/destroy-plan/destroy 经 Manager 链转发到 Core 域链
# (SpaceDestroyer;卸载腿走 mount/call 白名单动词,擦除经 effects/wipe
# 腿——nas-helper disk.wipe)。腿5 按配方执行真销毁全链:预检 VERIFIED →
# 预览决策锚 → 确认门 428 零效应 → 锚失配 409 零效应 → 占用臂
# INVOCATION_FAILED 零效应(busy 卸载拒绝;留下的 RUNNING 尝试行由后续
# 确认放行经 resumeDestroy 恢复路径续作——恢复语义一并实机钉住)→
# helper 写前身份腿(d.1)→ 确认放行 200 → 签名缺席读回 → 同盘再创建
# 成功(回到无主态的正面证明)。
#
# 腿(判词以日志逐字标记为准,全部远端输出逐字 tee 进证据日志):
#   腿1 管理世界就绪:配置重置+向导完成+管理员登录(200)+NASDISK2 空盘
#       在册(plan SINGLE_DISK 列出该盘);
#   腿2 create-disk 全链:200 + 台账回执(spaceUid/fsUuid/mountState/
#       fstabBackupPath)+ blkid 独立读回 fstype=ext4/uuid=fsUuid +
#       findmnt 真挂载 + fstab 条目落盘 + fstab 首次真实编辑后组属主
#       root:naslo(naslo-69j 关票注记的 fstab 观察,随本腿完成)+
#       .naslo-*.bak 备份在场 + bt4m 回归网(挂载点叶子链内建立且属主
#       naslo:naslo、应用直写读回,挂载点目录场景不预建);
#   腿3 幂等护栏:同盘再次 create-disk → 409 + details.reason=
#       DEVICE_NO_LONGER_BLANK(逐字);
#   腿4 依赖断供护栏:systemctl stop nas-helper 后对另一空盘 create-disk
#       → 409 + code=DEPENDENCY_BLOCKED(逐字);restart helper 后通道恢复;
#   腿5 销毁族真销毁验收(naslo-zq3u;eh4 配方转正):
#       NASDISK3 create(台账 APPLIED)→NASDISK2 基线→precheck 200
#       (VERIFIED+fsUuid)→plan 200(64hex 锚+成员集)→unconfirmed 428
#       PRECONDITION_REQUIRED 零效应→错锚 409 RESOURCE_VERSION_CONFLICT
#       零效应→占用臂(cwd 占挂载点)INVOCATION_FAILED 逐字零效应
#       (RUNNING 尝试行在场=持久授权)→d.1 helper 写前身份腿→确认放行
#       200(resumeDestroy 恢复路径续作:卸载→擦除→写后必观察→台账
#       External)→blkid 签名缺席/lsblk 无签名→plan 把该盘列回空盘→
#       同盘再 create 200(空盘闸放行)→NASDISK2 基线复验(销毁只许触
#       目标盘);
#   腿6 收尾删自建空间(naslo-zq3u 场景收尾纪律):vmtest-mkfs 与同盘
#       再创建的 vmtest-destroy 空间各自走全销毁链→200 External→两盘
#       签名缺席/挂载退场/fstab 条目撤净→台账绑定行归零、全部空间行
#       External(销毁=停止管理+擦除,空间行保留是台账历史)、尝试行
#       全 SETTLED→files/roots 列表零空间根(残留注册跨轮零累积)。
#
# 用法:tests/vm/scenarios/mkfs-vertical.sh [nas-b]
# 前置:节点已安装 naslo 两进程形态(contentd/nas-manager/nas-helper active);
# NASDISK2 与
# NASDISK3 为裸盘(无文件系统签名;被占用时换盘或 `./vm reset storage`,由
# 执行轮决定);节点出网(sqlite3/jq 缺则 apt 安装,逐字在案)。脚本自带
# `./vm up`,结束回归发现时电源态。结束态=零在管空间、零绑定(NASDISK2/
# NASDISK3 经腿6 销毁收尾回到空白无主,绑定行归零——多轮重跑残留注册
# 零累积;空间台账行按产品语义保留为 External 历史,重置路径自然清零)。
#
# 执行纪律:VM 实跑属长耗时红线操作;本脚本不调用 reset*/crash/FORCE
# (节点内的 nas-recovery reset 是产品配置面,不是 lab 破坏性命令)。
#
# naslo-eh4 注记(擦除腿配方):销毁族已随 naslo-zq3u 挂载,下述配方
# 已在腿5/腿6 转正执行;其中 g(写前内容身份腿)不依赖产品路由,仍以
# MKFS5d.1 直打 helper 动作面在场执行。
#   腿5 销毁全链(依赖:产品 destroy 路由票接线 StorageSpacesSurface 的
#       Destroy 投影;装配已就绪(两进程编排缝,ca0d)——
#       SpaceDestroyer 启动期构造,helper disk.wipe 动作族已登记):
#       a. 对 NASDISK3 走腿2 的 create-disk 全链(先有在管空间);
#       b. 逐字节对照基准:md5sum NASDISK2 全盘 + blkid NASDISK2(基线
#          留证;销毁只许触目标盘);
#       c. destroy-precheck → Preview 取决策锚(64 hex)→ destroy 执行
#          (Confirm=false 先行:必须 428 PRECONDITION_REQUIRED 逐字、
#          零效应——blkid 仍见签名;再 Confirm=true+锚);
#       d. 写后读回:blkid -p NASDISK3 退 exit 2(签名缺席)+ lsblk -f
#          无 FSTYPE/UUID;plan 再次把该盘列为空盘 ELIGIBLE(回到无主态
#          的正面证明);同盘再次 create-disk 成功(空盘闸放行);
#       e. 非目标盘零触碰(字节级):步骤 b 的 NASDISK2 基线逐字节复验
#          (md5sum 一致 + blkid 输出一致);
#       f. 负向:锚漂移(预览后目标盘世界变过)→ destroy 必须 409
#          RESOURCE_VERSION_CONFLICT 零效应;挂载中的盘 destroy → helper
#          门 TARGET_IN_USE 逐字、零效应。
#       g. 写前内容身份腿:卸载后临时改 FSUUID,直接向 helper 提交仍携带旧
#          FSUUID 的 disk.wipe 请求;必须 WIPE_FSUUID_MISMATCH 且签名留存,
#          恢复原 UUID 后再继续真销毁。
#   工具面:Debian 缺省 /sbin/wipefs+/sbin/blkid(util-linux)即覆盖,
#   无新包;nas-helper 以 -wipefs-tool=/sbin/wipefs 登记 disk.wipe。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-b}"
log="$vm_dir/build/mkfs-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

test_pass="mkfsp-$(date +%s)-$RANDOM-$RANDOM"

echo "== scenario mkfs-vertical (naslo-1pq), node: $node =="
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
  echo "lab already running: skipping ./vm up"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

echo "build: git archive HEAD 快照交叉编译四程序(与 recovery/upgrade 场景同口径)"
snapshot="$vm_dir/build/src-head"
rm -rf "$snapshot"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
# naslo-w10/naslo-exq 轮(2026-10-07):本轮修复尚未入库(无 commit 纪律),
# 而 git archive 只见 HEAD——按本轮允许修改面白名单把工作树文件叠加到快照
# 上(storage 域 + 两个 storage 装配文件;不携带他人在途面)。命中为零时
# 本段是空操作,快照与 HEAD 一致。
while IFS= read -r f; do
  [ -n "$f" ] || continue
  case "$f" in
    *.go|go.mod|go.sum) ;;
    *) continue ;;
  esac
  mkdir -p "$snapshot/$(dirname "$f")"
  cp "$repo/$f" "$snapshot/$f"
done < <(cd "$repo" && git ls-files -om --exclude-standard -- '*.go' go.mod go.sum)
# naslo-kok 轮(2026-10-07)叠加面放宽为全工作树 Go 状态:HEAD 处于分批
# 入账中间态,两次实测欠账单——composecheck.go 引用 s.compose 字段在途
# (internal/domain/apps)、wiring.go 引用 SFTPConfig/sftpWiring/assembleSFTP
# 在途批——按白名单叠加无法预知下一张欠哪个;
# 工作树是门禁绿的最近完整状态,逐字编译证据在本轮日志。欠账全部入库后
# 本段自然收敛为与 HEAD 一致。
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

cat > "$vm_dir/build/naslo-mkfs-legs.sh" <<'MKFS_EOF'
#!/usr/bin/env bash
# naslo-1pq mkfs-vertical 腿本体。参数:<测试口令>。root 运行。
# 判据全部独立读回:blkid/findmnt/fstab/stat/HTTP 信封逐字,ACK 不算证据。
set -u
PASS="${1:?usage: legs.sh <test-password>}"
# 两进程拓扑注记(naslo-mht4):storage 创建/初始化/台账面的 API 在 nas-manager
# 上,场景经 contentd 同源代理 /api/v1/manager/* 以管理员会话驱动(Core 逐请求
# 核验会话与管理角色后注入身份头;Web 同款路径),故本场景的 storage 调用面
# 带前缀 /api/v1/manager/storage/…;setup/login 等身份/向导面仍是 Core 直面。
BASE=http://127.0.0.1:8091
DATA=/var/lib/naslo-content
DB="$DATA/naslo.db"
BIN=/usr/local/bin/nas-recovery
TARGET_BY_ID="$(echo /dev/disk/by-id/*NASDISK2* | awk '{print $1}')"
OTHER_BY_ID="$(echo /dev/disk/by-id/*NASDISK3* | awk '{print $1}')"
MOUNT=/srv/spaces/vmtest-mkfs

# ---- 腿1 前置:管理世界就绪(配置重置→向导→管理员会话) ----
echo "MKFS1 contentd=$(systemctl is-active contentd.service || true) manager=$(systemctl is-active nas-manager.service || true) helper=$(systemctl is-active nas-helper.service || true)"
systemctl stop contentd.service
sleep 1
ANCHOR="$(sudo -u naslo "$BIN" reset -preview 2>/dev/null | grep -F 'anchor(决策锚)' | awk '{print $NF}')"
echo "MKFS1 reset_anchor=${ANCHOR:0:12}…"
if [ "$ANCHOR" = "absent" ]; then
  echo MKFS1 world_already_fresh=yes
else
  sudo -u naslo "$BIN" reset -anchor "$ANCHOR" -confirm > /tmp/mkfs-reset.out 2>&1 \
    && echo MKFS1 reset_rc=0 || echo MKFS1 reset_rc=FAIL
  grep -qx 'nas-recovery reset: OK' /tmp/mkfs-reset.out \
    && echo MKFS1 reset_ok=verbatim || echo MKFS1 reset_ok=FAIL
fi
systemctl start contentd.service
code=FAIL
for _ in $(seq 1 20); do
  code="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/healthz" 2>/dev/null)"
  [ "$code" = "200" ] && break
  sleep 1
done
echo "MKFS1 healthz=$code"
TOK="$(jq -r '[.principals[] | select((.bootstrapClaimed // false) | not)][0].token' "$DATA/principals.json")"
printf '%s' "$TOK" | grep -qE '^[0-9a-f]{64}$' \
  && echo MKFS1 token_shape_ok=yes || { echo MKFS1 token_shape_ok=FAIL; exit 1; }
code="$(curl -s -o /tmp/mkfs-boot.json -w '%{http_code}' -c /tmp/mkfs-admin.jar \
  -H 'Content-Type: application/json' \
  -d "{\"token\":\"$TOK\",\"password\":\"$PASS\"}" "$BASE/api/v1/setup/bootstrap")"
echo "MKFS1 bootstrap_code=$code"
grep -q 'FIRST_INSTALL' /tmp/mkfs-boot.json \
  && echo MKFS1 bootstrap_path=FIRST_INSTALL || echo MKFS1 bootstrap_path=FAIL
CSRF="$(awk '$6=="naslo_csrf"{print $7}' /tmp/mkfs-admin.jar)"
wiz_post() {
  curl -s -o /tmp/mkfs-step.json -w '%{http_code}' -b /tmp/mkfs-admin.jar \
    -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d "$2" "$BASE$1"
}
echo "MKFS1 nas_code=$(wiz_post /api/v1/setup/nas '{"name":"mkfs-vertical"}')"
echo "MKFS1 timezone_code=$(wiz_post /api/v1/setup/timezone '{"timezone":"UTC"}')"
echo "MKFS1 network_skip_code=$(wiz_post /api/v1/setup/network '{"skip":true}')"
echo "MKFS1 storage_skip_code=$(wiz_post /api/v1/setup/storage '{"skip":true}')"
echo "MKFS1 complete_code=$(wiz_post /api/v1/setup/complete '{}')"
curl -s -b /tmp/mkfs-admin.jar "$BASE/api/v1/setup" | grep -q '"completed":true' \
  && echo MKFS1 wizard_completed=yes || echo MKFS1 wizard_completed=FAIL
code="$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' \
  -d "{\"loginName\":\"admin\",\"password\":\"$PASS\"}" "$BASE/api/v1/login")"
echo "MKFS1 login_code=$code"

# scratch 盘事实(空盘断言是本腿的安全前提:绝不格式化带数据的盘)。
if [ -n "$TARGET_BY_ID" ] && [ -e "$TARGET_BY_ID" ]; then
  TARGET_DEV="$(readlink -f "$TARGET_BY_ID")"
  echo "MKFS1 target_dev=$TARGET_DEV"
else
  echo MKFS1 target_dev=FAIL; exit 1
fi
if blkid -p "$TARGET_DEV" >/dev/null 2>&1; then
  echo MKFS1 target_blank=FAIL"(目标盘已带签名,拒绝继续)"; exit 1
fi
echo MKFS1 target_blank=yes

# 挂载点目录不再由场景预建(naslo-w10 轮曾 mkdir 自补,掩盖了首盘链
# 不自足——naslo-bt4m):根 /srv/spaces 由 install.sh 部署层预建并赋
# 服务用户属主,叶子 <root>/<name> 由创建链的 mountpoint.ensure 腿
# 链内自足建立。本场景刻意不预建,正是该缺陷的回归网。

api() { # api <method> <path> <json> → "<code> <body>"
  local m="$1" pth="$2" body="$3" out
  out="$(curl -s -w '\n%{http_code}' -b /tmp/mkfs-admin.jar -X "$m" \
    -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d "$body" "$BASE$pth")"
  local code_line resp
  code_line="$(printf '%s\n' "$out" | tail -1)"
  resp="$(printf '%s\n' "$out" | sed '$d')"
  printf '%s %s' "$code_line" "$resp"
}

# plan 展示(SINGLE_DISK;与产品 UI 同序:先选目标看方案,再创建)。
PLAN="$(api POST /api/v1/manager/storage/spaces/plan '{"goal":"SINGLE_DISK"}')"
echo "MKFS1 plan=$PLAN"
printf '%s' "$PLAN" | grep -qF '"goal":"SINGLE_DISK"' \
  && echo MKFS1 plan_goal=ok || echo MKFS1 plan_goal=FAIL

# 从 plan 取 NASDISK2 对应选项的 major:minor(lsblk 实链对照)。
WANT_MM="$(lsblk -no MAJ:MIN "$TARGET_DEV" | tr -d ' ')"
echo "MKFS1 want_maj_min=$WANT_MM"
PLAN_MM="$(printf '%s' "$PLAN" | jq -r --arg mm "$WANT_MM" '[.options[] | select(.deviceMajorMinor == $mm)][0].deviceMajorMinor // empty')"
echo "MKFS1 plan_maj_min=$PLAN_MM"
[ "$PLAN_MM" = "$WANT_MM" ] \
  && echo MKFS1 target_in_plan=yes || echo MKFS1 target_in_plan=FAIL

# ---- 腿2 create-disk 全链(deviceRef 用设备节点路径) ----
CREATE_BODY="$(jq -n --arg name "vmtest-mkfs" --arg mm "$WANT_MM" --arg ref "$TARGET_DEV" --arg mp "$MOUNT" \
  '{name:$name, deviceMajorMinor:$mm, deviceRef:$ref, mountPoint:$mp, fsType:"ext4"}')"
CREATE="$(api POST /api/v1/manager/storage/spaces/create-disk "$CREATE_BODY")"
echo "MKFS2 create=$CREATE"
CREATE_CODE="$(printf '%s' "$CREATE" | awk '{print $1}')"
[ "$CREATE_CODE" = "200" ] && echo MKFS2 create_code=200 || echo MKFS2 create_code=FAIL
FSUUID="$(printf '%s' "$CREATE" | sed 's/^[0-9]* //' | jq -r '.fsUuid // empty')"
echo "MKFS2 fs_uuid=$FSUUID"
[ -n "$FSUUID" ] && echo MKFS2 fs_uuid_present=yes || echo MKFS2 fs_uuid_present=FAIL
# 空间 UID 留证(腿6 收尾按它销毁自建空间——场景收尾纪律 naslo-zq3u)。
MKFS_UID="$(printf '%s' "$CREATE" | sed 's/^[0-9]* //' | jq -r '.spaceUid // empty')"
echo "MKFS2 space_uid=$MKFS_UID"
[ -n "$MKFS_UID" ] && echo MKFS2 space_uid_present=yes || echo MKFS2 space_uid_present=FAIL
printf '%s' "$CREATE" | grep -q '"mountState":"APPLIED"' \
  && echo MKFS2 mount_state_applied=hit || echo MKFS2 mount_state_applied=see-envelope
printf '%s' "$CREATE" | grep -q '"fstabBackupPath":"/etc/fstab.naslo-' \
  && echo MKFS2 fstab_backup_recorded=hit || echo MKFS2 fstab_backup_recorded=FAIL

# 独立读回:blkid(第二道观察,不取信 API/收据)。
BLK_TYPE="$(blkid -s TYPE -o value "$TARGET_DEV")"
BLK_UUID="$(blkid -s UUID -o value "$TARGET_DEV")"
echo "MKFS2 blkid_type=$BLK_TYPE blkid_uuid=$BLK_UUID"
[ "$BLK_TYPE" = "ext4" ] && echo MKFS2 blkid_fstype=ext4 || echo MKFS2 blkid_fstype=FAIL
[ "$BLK_UUID" = "$FSUUID" ] \
  && echo MKFS2 blkid_uuid_matches_ledger=yes || echo MKFS2 blkid_uuid_matches_ledger=FAIL
findmnt -n -o SOURCE,TARGET,FSTYPE "$MOUNT" | sed 's/^/MKFS2 findmnt: /'
findmnt -n -o FSTYPE "$MOUNT" | grep -qx ext4 \
  && echo MKFS2 mounted_fstype=ext4 || echo MKFS2 mounted_fstype=FAIL
grep -F "$MOUNT" /etc/fstab | sed 's/^/MKFS2 fstab-entry: /'
grep -qF "$MOUNT" /etc/fstab \
  && echo MKFS2 fstab_entry_present=yes || echo MKFS2 fstab_entry_present=FAIL
# fstab 首次真实编辑后的组属主(naslo-69j 关票注记:helper 原子写落盘
# 文件组属主随 Group=naslo;权限位与读取面不变)。
echo "MKFS2 fstab_owner=$(stat -c '%04a %U:%G' /etc/fstab)"
[ "$(stat -c '%U:%G' /etc/fstab)" = "root:naslo" ] \
  && echo MKFS2 fstab_group_naslo=yes || echo MKFS2 fstab_group_naslo=observe
ls -l /etc/fstab.naslo-*.bak 2>/dev/null | sed 's/^/MKFS2 fstab-backup: /'
[ "$(ls /etc/fstab.naslo-*.bak 2>/dev/null | wc -l)" -ge 1 ] \
  && echo MKFS2 fstab_backup_present=yes || echo MKFS2 fstab_backup_present=FAIL
# bt4m 回归网:挂载后 fs 根 inode 属主必须是服务用户——应用(naslo)
# 直写并读回(root 探针不算数,产品写面是 naslo;EACCES 即缺陷 2 复活)。
WPROBE="$(sudo -u naslo sh -c "printf bt4m > '$MOUNT/.bt4m-write-probe' && cat '$MOUNT/.bt4m-write-probe'" 2>/dev/null || true)"
[ "$WPROBE" = "bt4m" ] \
  && echo MKFS2 service_user_write_probe=ok || echo MKFS2 service_user_write_probe=FAIL
# bt4m 回归网:叶子挂载点目录是链内建立(非场景预建)且属主=服务用户。
[ "$(stat -c '%U:%G' "$MOUNT")" = "naslo:naslo" ] \
  && echo MKFS2 mountpoint_owner_naslo=yes || echo MKFS2 mountpoint_owner_naslo=FAIL
# helper 特权动作在册(mkfs.ext4/blkid 工具链;诚实缺席即整族不开)。
sudo journalctl -u nas-helper.service --no-pager -n 30 2>/dev/null | grep -i 'format\|registered' | tail -3 | sed 's/^/MKFS2 helper-journal: /' || true

# ---- 腿3 幂等护栏:同盘再次 create → DEVICE_NO_LONGER_BLANK ----
AGAIN_BODY="$(jq -n --arg name "vmtest-mkfs-again" --arg mm "$WANT_MM" --arg ref "$TARGET_DEV" --arg mp "${MOUNT}-again" \
  '{name:$name, deviceMajorMinor:$mm, deviceRef:$ref, mountPoint:$mp, fsType:"ext4"}')"
AGAIN="$(api POST /api/v1/manager/storage/spaces/create-disk "$AGAIN_BODY")"
echo "MKFS3 again=$AGAIN"
AGAIN_CODE="$(printf '%s' "$AGAIN" | awk '{print $1}')"
echo "MKFS3 again_code=$AGAIN_CODE"
[ "$AGAIN_CODE" = "409" ] && echo MKFS3 again_code_409=ok || echo MKFS3 again_code_409=FAIL
printf '%s' "$AGAIN" | grep -qF 'DEVICE_NO_LONGER_BLANK' \
  && echo MKFS3 device_no_longer_blank=verbatim || echo MKFS3 device_no_longer_blank=FAIL
# 拒绝即零写:无第二空间行(台账空间计数不变)。
NSP="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' "$DB" 'SELECT COUNT(*) FROM storage_spaces')"
echo "MKFS3 space_count=$NSP"
[ "$NSP" = "1" ] && echo MKFS3 no_extra_space_row=ok || echo MKFS3 no_extra_space_row=FAIL

# ---- 腿4 依赖断供护栏:stop helper → create → DEPENDENCY_BLOCKED ----
systemctl stop nas-helper.service
sleep 1
echo "MKFS4 helper_after_stop=$(systemctl is-active nas-helper.service || true)"
OTHER_DEV="$(readlink -f "$OTHER_BY_ID" 2>/dev/null || true)"
if [ -z "$OTHER_DEV" ] || [ ! -e "$OTHER_DEV" ]; then
  echo MKFS4 other_dev=FAIL"(NASDISK3 不在场)"; exit 1
fi
OTHER_MM="$(lsblk -no MAJ:MIN "$OTHER_DEV" | tr -d ' ')"
if blkid -p "$OTHER_DEV" >/dev/null 2>&1; then
  echo MKFS4 other_blank=FAIL"(NASDISK3 已带签名,换盘)"; exit 1
fi
echo MKFS4 other_dev="$OTHER_DEV"
OTHER_BODY="$(jq -n --arg name "vmtest-mkfs-nohelper" --arg mm "$OTHER_MM" --arg ref "$OTHER_DEV" --arg mp "${MOUNT}-nh" \
  '{name:$name, deviceMajorMinor:$mm, deviceRef:$ref, mountPoint:$mp, fsType:"ext4"}')"
DEP="$(api POST /api/v1/manager/storage/spaces/create-disk "$OTHER_BODY")"
echo "MKFS4 dep=$DEP"
DEP_CODE="$(printf '%s' "$DEP" | awk '{print $1}')"
echo "MKFS4 dep_code=$DEP_CODE"
printf '%s' "$DEP" | grep -qF 'DEPENDENCY_BLOCKED' \
  && echo MKFS4 dependency_blocked=verbatim || echo MKFS4 dependency_blocked=FAIL
# 拒绝即零效应:NASDISK3 保持裸盘。
blkid -p "$OTHER_DEV" >/dev/null 2>&1 \
  && echo MKFS4 other_still_signed=FAIL || echo MKFS4 other_still_blank=yes
systemctl start nas-helper.service
sleep 2
echo "MKFS4 helper_recovered=$(systemctl is-active nas-helper.service || true)"
[ -S /run/naslo/helper.sock ] \
  && echo MKFS4 socket_back=yes || echo MKFS4 socket_back=FAIL

# ---- 腿5 销毁族真销毁验收(naslo-zq3u;eh4 配方转正)----
# a. NASDISK3 create-disk 全链(先有在管空间;台账 mountState=APPLIED 面);
# b. 非目标盘基线(NASDISK2 blkid 元数据形态;销毁只许触目标盘);
# c. precheck 200(VERIFIED + fsUuid + major:minor);
# d. plan 200(64hex 决策锚 + 成员集);
# e. unconfirmed → 428 PRECONDITION_REQUIRED 零效应;
# f. 错锚 → 409 RESOURCE_VERSION_CONFLICT 零效应;
# g. 占用臂:挂载点活动 cwd + 确认放行 → umount busy typed 拒绝
#    INVOCATION_FAILED 逐字、零效应(RUNNING 尝试行=持久授权在场);
# h. d.1 helper 写前身份腿(预检后临时换 UUID 必须拒擦;恢复后继续);
# i. 确认放行(真实锚):200 + 空间 External + 收据签名缺席
#    (busy 臂留下的 RUNNING 行经 resumeDestroy 恢复路径续作——恢复
#    语义一并实机钉住);
# j. 销毁世界读回:blkid -p 退 2(签名缺席)+ lsblk 无 FSTYPE/UUID +
#    plan 把该盘列回空盘;
# k. 同盘再 create-disk 200(空盘闸放行;回到无主态的正面证明);
# l. 非目标盘零触碰:NASDISK2 基线复验。
echo "== MKFS5 销毁族真销毁验收(NASDISK3)=="
MKFS5=PASS
OTHER_DEV="$(readlink -f "$OTHER_BY_ID")"
OTHER_MM="$(lsblk -no MAJ:MIN "$OTHER_DEV" | tr -d ' ')"
DMOUNT=/srv/spaces/vmtest-destroy
# 叶子不预建(naslo-bt4m 回归网,同腿2):链内 mountpoint.ensure 自足建立。
blkid -p "$OTHER_DEV" >/dev/null 2>&1 \
  && { echo MKFS5a other_blank=FAIL"(NASDISK3 已带签名)"; MKFS5=FAIL; } || echo MKFS5a other_blank=yes
CREATE2_BODY="$(jq -n --arg name "vmtest-destroy" --arg mm "$OTHER_MM" --arg ref "$OTHER_DEV" --arg mp "$DMOUNT" \
  '{name:$name, deviceMajorMinor:$mm, deviceRef:$ref, mountPoint:$mp, fsType:"ext4"}')"
CREATE2="$(api POST /api/v1/manager/storage/spaces/create-disk "$CREATE2_BODY")"
echo "MKFS5a create=$CREATE2"
CREATE2_CODE="$(printf '%s' "$CREATE2" | awk '{print $1}')"
[ "$CREATE2_CODE" = "200" ] && echo MKFS5a create_code=200 || { echo MKFS5a create_code=FAIL; MKFS5=FAIL; }
DEST_UID="$(printf '%s' "$CREATE2" | sed 's/^[0-9]* //' | jq -r '.spaceUid // empty')"
DEST_UUID="$(printf '%s' "$CREATE2" | sed 's/^[0-9]* //' | jq -r '.fsUuid // empty')"
echo "MKFS5a space_uid=$DEST_UUID uuid_present=$([ -n "$DEST_UUID" ] && echo yes || echo FAIL)"
[ -n "$DEST_UID" ] && [ -n "$DEST_UUID" ] && echo MKFS5a ledger_identity_present=yes || { echo MKFS5a ledger_identity_present=FAIL; MKFS5=FAIL; }
printf '%s' "$CREATE2" | grep -q '"mountState":"APPLIED"' \
  && echo MKFS5a mount_state_applied=hit || { echo MKFS5a mount_state_applied=FAIL; MKFS5=FAIL; }
findmnt -n -o FSTYPE "$DMOUNT" | grep -qx ext4 \
  && echo MKFS5a mounted=ext4 || { echo MKFS5a mounted=FAIL; MKFS5=FAIL; }
grep -qF "$DMOUNT" /etc/fstab && echo MKFS5a fstab_entry_present=yes || { echo MKFS5a fstab_entry_present=FAIL; MKFS5=FAIL; }

echo "-- MKFS5b 非目标盘基线(NASDISK2 blkid 元数据形态)--"
md5sum "$TARGET_DEV" | tee /tmp/mkfs-nasdisk2.md5.before
BLK_BASE="$(blkid -p "$TARGET_DEV")"
echo "MKFS5b blkid_baseline=$BLK_BASE"

# 零变更观察:拒绝臂之后世界必须不变(签名在场/挂载在场/fstab 条目在场)。
world_unchanged() {
  local tag="$1" sig mnt fst
  blkid -p "$OTHER_DEV" >/dev/null 2>&1 && sig=present || sig=absent
  findmnt -n "$DMOUNT" >/dev/null 2>&1 && mnt=present || mnt=absent
  grep -qF "$DMOUNT" /etc/fstab && fst=present || fst=absent
  echo "MKFS5 detail: $tag signature=$sig mount=$mnt fstab_entry=$fst"
  if [ "$sig" = present ] && [ "$mnt" = present ] && [ "$fst" = present ]; then
    echo "${tag}_zero_change=yes"
  else
    echo "${tag}_zero_change=FAIL"; MKFS5=FAIL
  fi
}

echo "-- MKFS5c 销毁预检与预览(200 事实面) --"
PRECHK="$(api POST "/api/v1/manager/storage/spaces/$DEST_UID/destroy-precheck" '{}')"
echo "MKFS5c precheck=$PRECHK"
[ "$(printf '%s' "$PRECHK" | awk '{print $1}')" = "200" ] \
  && echo MKFS5c precheck_code_200=ok || { echo MKFS5c precheck_code_200=FAIL; MKFS5=FAIL; }
printf '%s' "$PRECHK" | grep -qF '"identity":"VERIFIED"' \
  && echo MKFS5c precheck_identity_verified=hit || { echo MKFS5c precheck_identity_verified=FAIL; MKFS5=FAIL; }
printf '%s' "$PRECHK" | grep -qF "\"fsUuid\":\"$DEST_UUID\"" \
  && echo MKFS5c precheck_fsuuid_match=hit || { echo MKFS5c precheck_fsuuid_match=FAIL; MKFS5=FAIL; }
printf '%s' "$PRECHK" | grep -qF "\"deviceMajorMinor\":\"$OTHER_MM\"" \
  && echo MKFS5c precheck_target_mm=hit || { echo MKFS5c precheck_target_mm=FAIL; MKFS5=FAIL; }
DPLAN="$(api POST "/api/v1/manager/storage/spaces/$DEST_UID/destroy-plan" '{}')"
echo "MKFS5c plan=$DPLAN"
[ "$(printf '%s' "$DPLAN" | awk '{print $1}')" = "200" ] \
  && echo MKFS5c plan_code_200=ok || { echo MKFS5c plan_code_200=FAIL; MKFS5=FAIL; }
ANCHOR="$(printf '%s' "$DPLAN" | sed 's/^[0-9]* //' | jq -r '.anchor // empty')"
case "$ANCHOR" in
  ????????????????????????????????????????????????????????????????) echo MKFS5c anchor_64hex=yes ;;
  *) echo MKFS5c anchor_64hex=FAIL; MKFS5=FAIL ;;
esac
printf '%s' "$DPLAN" | grep -qF "\"deviceMajorMinor\":\"$OTHER_MM\"" \
  && echo MKFS5c plan_member_mm=hit || { echo MKFS5c plan_member_mm=FAIL; MKFS5=FAIL; }

echo "-- MKFS5c 确认门(unconfirmed → 428 零效应) --"
NC="$(api POST "/api/v1/manager/storage/spaces/$DEST_UID/destroy" "{\"anchor\":\"$ANCHOR\",\"confirm\":false}")"
echo "MKFS5c unconfirmed=$NC"
[ "$(printf '%s' "$NC" | awk '{print $1}')" = "428" ] \
  && echo MKFS5c unconfirmed_code_428=ok || { echo MKFS5c unconfirmed_code_428=FAIL; MKFS5=FAIL; }
printf '%s' "$NC" | grep -qF '"code":"PRECONDITION_REQUIRED"' \
  && echo MKFS5c unconfirmed_precondition_required=verbatim || { echo MKFS5c unconfirmed_precondition_required=FAIL; MKFS5=FAIL; }
world_unchanged "MKFS5c unconfirmed"

echo "-- MKFS5c 锚失配(错锚 Confirm=true → 409 零效应) --"
WC="$(api POST "/api/v1/manager/storage/spaces/$DEST_UID/destroy" "{\"anchor\":\"$(printf 'a%.0s' $(seq 64))\",\"confirm\":true}")"
echo "MKFS5c wrong_anchor=$WC"
[ "$(printf '%s' "$WC" | awk '{print $1}')" = "409" ] \
  && echo MKFS5c wrong_anchor_code_409=ok || { echo MKFS5c wrong_anchor_code_409=FAIL; MKFS5=FAIL; }
printf '%s' "$WC" | grep -qF '"code":"RESOURCE_VERSION_CONFLICT"' \
  && echo MKFS5c wrong_anchor_conflict=verbatim || { echo MKFS5c wrong_anchor_conflict=FAIL; MKFS5=FAIL; }
world_unchanged "MKFS5c wrong_anchor"

echo "-- MKFS5d 占用臂(挂载点活动 cwd;umount busy → INVOCATION_FAILED 零效应)--"
# busy 拒绝发生在卸载腿:效应前落行的 RUNNING 尝试行是持久授权,后续
# 确认放行经 resumeDestroy 恢复路径续作(腿5i 即钉该路径)。
(cd "$DMOUNT" && exec sleep 300) &
BUSY_PID=$!
sleep 1
BUSY="$(api POST "/api/v1/manager/storage/spaces/$DEST_UID/destroy" "{\"anchor\":\"$ANCHOR\",\"confirm\":true}")"
echo "MKFS5d busy=$BUSY"
printf '%s' "$BUSY" | grep -qF '"code":"INVOCATION_FAILED"' \
  && echo MKFS5d busy_invocation_failed=verbatim || { echo MKFS5d busy_invocation_failed=FAIL; MKFS5=FAIL; }
[ "$(printf '%s' "$BUSY" | awk '{print $1}')" != "200" ] \
  && echo MKFS5d busy_not_200=ok || { echo MKFS5d busy_not_200=FAIL; MKFS5=FAIL; }
world_unchanged "MKFS5d busy"
kill "$BUSY_PID" 2>/dev/null || true
wait "$BUSY_PID" 2>/dev/null || true

echo "-- MKFS5d.1 helper 写前 FSUUID 重观察(预检后临时换 UUID 必须拒擦)--"
# 模拟 API 预检以后目标文件系统身份漂移。这里直接调用同一 nas-helper
# 动作面，让请求仍携带刚才记录的 DEST_UUID；helper 必须在 wipefs spawn
# 前读到新 UUID 并 typed 拒绝。随后恢复原 UUID 与挂载，继续完整销毁腿。
if umount "$DMOUNT"; then
  echo MKFS5d1 unmounted=yes
  if tune2fs -U random "$OTHER_DEV" >/dev/null 2>&1; then
    CHANGED_UUID="$(blkid -s UUID -o value "$OTHER_DEV")"
    [ -n "$CHANGED_UUID" ] && [ "$CHANGED_UUID" != "$DEST_UUID" ] \
      && echo MKFS5d1 content_identity_changed=yes \
      || { echo MKFS5d1 content_identity_changed=FAIL; MKFS5=FAIL; }
  else
    CHANGED_UUID=""
    echo MKFS5d1 content_identity_changed=FAIL
    MKFS5=FAIL
  fi
  STALE_WIPE="$(sudo -u naslo python3 - "$OTHER_MM" "$DEST_UUID" <<'PY'
import json
import socket
import struct
import sys

major_minor, stale_uuid = sys.argv[1:]
device = "/dev/block/" + major_minor
size_bytes = int(open("/sys/dev/block/" + major_minor + "/size", encoding="ascii").read().strip()) * 512
request = json.dumps({
    "v": 1,
    "id": "naslo-lqcj-stale-fsuuid",
    "action": "disk.wipe",
    "payload": {
        "device": device,
        "majorMinor": major_minor,
        "sizeBytes": size_bytes,
        "fsUuid": stale_uuid,
    },
}, separators=(",", ":")).encode()

def recv_exact(conn, count):
    parts = bytearray()
    while len(parts) < count:
        chunk = conn.recv(count - len(parts))
        if not chunk:
            raise RuntimeError("helper closed before the full response frame")
        parts.extend(chunk)
    return bytes(parts)

with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as conn:
    conn.settimeout(30)
    conn.connect("/run/naslo/helper.sock")
    conn.sendall(struct.pack(">I", len(request)) + request)
    length = struct.unpack(">I", recv_exact(conn, 4))[0]
    response = json.loads(recv_exact(conn, length))
try:
    print(json.dumps(response, sort_keys=True))
except BrokenPipeError:
    pass  # 拒绝面可能以断连代替应答;响应用尽即止,判据走 rc 与零变更
if response.get("ok"):
    sys.exit(1)
PY
)" \
    && echo MKFS5d1 identity_gate_refused=yes \
    || { echo "MKFS5d1 identity_gate_refused=FAIL response=$STALE_WIPE"; MKFS5=FAIL; }
printf '%s' "$STALE_WIPE" | grep -qF 'HELPER_IDENTITY_REFUSED' \
  && echo MKFS5d1 typed_reason=HELPER_IDENTITY_REFUSED \
  || echo 'MKFS5d1 typed_reason=silent-close-or-other(留证;拒绝面可能以断连代替应答)'
  [ "$(blkid -s UUID -o value "$OTHER_DEV")" = "$CHANGED_UUID" ] \
    && echo MKFS5d1 zero_effect=yes \
    || { echo MKFS5d1 zero_effect=FAIL; MKFS5=FAIL; }
  if [ -n "$DEST_UUID" ] && tune2fs -U "$DEST_UUID" "$OTHER_DEV" >/dev/null 2>&1 \
      && mount "$OTHER_DEV" "$DMOUNT"; then
    echo MKFS5d1 restored_original_identity_and_mount=yes
  else
    echo MKFS5d1 restored_original_identity_and_mount=FAIL
    MKFS5=FAIL
  fi
else
  echo MKFS5d1 unmounted=FAIL
  MKFS5=FAIL
fi

echo "-- MKFS5e 确认放行(真实锚;RUNNING 尝试行经恢复路径续作)--"
DESTROY="$(api POST "/api/v1/manager/storage/spaces/$DEST_UID/destroy" "{\"anchor\":\"$ANCHOR\",\"confirm\":true}")"
echo "MKFS5e destroy=$DESTROY"
[ "$(printf '%s' "$DESTROY" | awk '{print $1}')" = "200" ] \
  && echo MKFS5e destroy_code_200=ok || { echo MKFS5e destroy_code_200=FAIL; MKFS5=FAIL; }
printf '%s' "$DESTROY" | grep -qF '"management":"External"' \
  && echo MKFS5e space_external=hit || { echo MKFS5e space_external=FAIL; MKFS5=FAIL; }
printf '%s' "$DESTROY" | grep -qF "\"clearedFsUuid\":\"$DEST_UUID\"" \
  && echo MKFS5e cleared_fsuuid=hit || { echo MKFS5e cleared_fsuuid=FAIL; MKFS5=FAIL; }
printf '%s' "$DESTROY" | grep -qF '"deviceRef":"/dev/block/'"$OTHER_MM"'"' \
  && echo MKFS5e receipt_device_ref=hit || { echo MKFS5e receipt_device_ref=FAIL; MKFS5=FAIL; }
printf '%s' "$DESTROY" | grep -qF "\"deviceMajorMinor\":\"$OTHER_MM\"" \
  && echo MKFS5e member_receipt_mm=hit || { echo MKFS5e member_receipt_mm=FAIL; MKFS5=FAIL; }

echo "-- MKFS5f 销毁世界独立读回(签名缺席) --"
BLK_RC=0
BLK_NOW="$(blkid -p "$OTHER_DEV" 2>/dev/null)" || BLK_RC=$?
echo "MKFS5f blkid(rc=$BLK_RC)=$BLK_NOW"
[ "$BLK_RC" -eq 2 ] \
  && echo MKFS5f signature_absent_rc2=yes || { echo MKFS5f signature_absent_rc2=FAIL; MKFS5=FAIL; }
[ -z "$(lsblk -rno FSTYPE "$OTHER_DEV")" ] \
  && echo MKFS5f lsblk_fstype_empty=yes || { echo MKFS5f lsblk_fstype_empty=FAIL; MKFS5=FAIL; }
PLAN_AFTER="$(api POST /api/v1/manager/storage/spaces/plan '{"goal":"SINGLE_DISK"}')"
echo "MKFS5f plan_after=$PLAN_AFTER"
printf '%s' "$PLAN_AFTER" | grep -qF "\"deviceMajorMinor\":\"$OTHER_MM\"" \
  && echo MKFS5f plan_lists_blank_again=hit || { echo MKFS5f plan_lists_blank_again=FAIL; MKFS5=FAIL; }
grep -qF "$DMOUNT" /etc/fstab \
  && { echo MKFS5f fstab_entry_gone=FAIL; MKFS5=FAIL; } || echo MKFS5f fstab_entry_gone=yes
findmnt -n "$DMOUNT" >/dev/null 2>&1 \
  && { echo MKFS5f mount_gone=FAIL; MKFS5=FAIL; } || echo MKFS5f mount_gone=yes

echo "-- MKFS5g 同盘再 create-disk(空盘闸放行;回到无主态的正面证明)--"
AGAIN2_BODY="$(jq -n --arg name "vmtest-destroy-again" --arg mm "$OTHER_MM" --arg ref "$OTHER_DEV" --arg mp "$DMOUNT" \
  '{name:$name, deviceMajorMinor:$mm, deviceRef:$ref, mountPoint:$mp, fsType:"ext4"}')"
AGAIN2="$(api POST /api/v1/manager/storage/spaces/create-disk "$AGAIN2_BODY")"
echo "MKFS5g again=$AGAIN2"
[ "$(printf '%s' "$AGAIN2" | awk '{print $1}')" = "200" ] \
  && echo MKFS5g recreate_code_200=ok || { echo MKFS5g recreate_code_200=FAIL; MKFS5=FAIL; }
RECREATED_UID="$(printf '%s' "$AGAIN2" | sed 's/^[0-9]* //' | jq -r '.spaceUid // empty')"
[ -n "$RECREATED_UID" ] \
  && echo MKFS5g recreated_uid_present=yes || { echo MKFS5g recreated_uid_present=FAIL; MKFS5=FAIL; }

echo "-- MKFS5h 非目标盘零触碰(元数据硬断言;md5 留证) --"
# md5 前后对比对挂载中的活 ext4 是过度严格:relatime atime/日志提交都是
# 合法写入方(v8 轮实测字节漂移而 blkid 元数据不变)。零触碰的硬断言取
# blkid -p 元数据形态(类型/UUID/标签),md5 差异只留证不判红。
md5sum "$TARGET_DEV" | tee /tmp/mkfs-nasdisk2.md5.after
diff /tmp/mkfs-nasdisk2.md5.before /tmp/mkfs-nasdisk2.md5.after >/dev/null \
  && echo 'MKFS5h nontarget_md5_unchanged=yes' \
  || echo 'MKFS5h nontarget_md5_unchanged=no(活 fs 日志/relatime 属合法写入,留证)'
[ "$(blkid -p "$TARGET_DEV")" = "$BLK_BASE" ] \
  && echo MKFS5h nontarget_blkid_match=yes || { echo MKFS5h nontarget_blkid_match=FAIL; MKFS5=FAIL; }
echo "MKFS5 判词: $MKFS5"

# ---- 腿6 收尾删自建空间(naslo-zq3u 场景收尾纪律)----
# 本场景创建的全部空间(vmtest-mkfs + 同盘再创建的 vmtest-destroy-again)
# 各走全销毁链;结束态零在管空间、零绑定、两盘签名缺席、files/roots 无
# 空间根——残留注册跨轮零累积(空间台账行按产品语义保留为 External
# 历史;尝试行全 SETTLED)。
echo "== MKFS6 收尾删自建空间 =="
MKFS6=PASS
destroy_space() { # destroy_space <uid> <mount> <dev> <tag>
  local uid="$1" mnt="$2" dev="$3" tag="$4" pre plan ans rc
  pre="$(api POST "/api/v1/manager/storage/spaces/$uid/destroy-precheck" '{}')"
  echo "MKFS6 $tag precheck=$pre"
  printf '%s' "$pre" | grep -qF '"identity":"VERIFIED"' \
    && echo "MKFS6 $tag precheck_verified=hit" || { echo "MKFS6 $tag precheck_verified=FAIL"; MKFS6=FAIL; }
  plan="$(api POST "/api/v1/manager/storage/spaces/$uid/destroy-plan" '{}')"
  local a
  a="$(printf '%s' "$plan" | sed 's/^[0-9]* //' | jq -r '.anchor // empty')"
  [ -n "$a" ] && echo "MKFS6 $tag anchor=yes" || { echo "MKFS6 $tag anchor=FAIL"; MKFS6=FAIL; }
  ans="$(api POST "/api/v1/manager/storage/spaces/$uid/destroy" "{\"anchor\":\"$a\",\"confirm\":true}")"
  echo "MKFS6 $tag destroy=$ans"
  printf '%s' "$ans" | grep -qF '"management":"External"' \
    && echo "MKFS6 $tag external=hit" || { echo "MKFS6 $tag external=FAIL"; MKFS6=FAIL; }
  rc=0
  blkid -p "$dev" >/dev/null 2>&1 || rc=$?
  [ "$rc" -eq 2 ] && echo "MKFS6 $tag signature_absent=yes" || { echo "MKFS6 $tag signature_absent=FAIL"; MKFS6=FAIL; }
  findmnt -n "$mnt" >/dev/null 2>&1 \
    && { echo "MKFS6 $tag mount_gone=FAIL"; MKFS6=FAIL; } || echo "MKFS6 $tag mount_gone=yes"
  grep -qF "$mnt" /etc/fstab \
    && { echo "MKFS6 $tag fstab_gone=FAIL"; MKFS6=FAIL; } || echo "MKFS6 $tag fstab_gone=yes"
}
destroy_space "$MKFS_UID" "$MOUNT" "$TARGET_DEV" mkfs
destroy_space "$RECREATED_UID" "$DMOUNT" "$OTHER_DEV" again
echo "-- MKFS6 台账收口(零绑定/全 External/尝试行 SETTLED)--"
NB="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' "$DB" 'SELECT COUNT(*) FROM space_bindings')"
echo "MKFS6 bindings_count=$NB"
[ "$NB" = "0" ] && echo MKFS6 bindings_zero=yes || { echo MKFS6 bindings_zero=FAIL; MKFS6=FAIL; }
NSP="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' "$DB" 'SELECT COUNT(*) FROM storage_spaces')"
NEXT="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' "$DB" "SELECT COUNT(*) FROM storage_spaces WHERE management != 'External'")"
echo "MKFS6 space_rows=$NSP non_external=$NEXT"
[ "$NEXT" = "0" ] && echo MKFS6 all_rows_external=yes || { echo MKFS6 all_rows_external=FAIL; MKFS6=FAIL; }
NOPEN="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' "$DB" "SELECT COUNT(*) FROM storage_destroy_attempts WHERE state != 'SETTLED'")"
echo "MKFS6 open_attempts=$NOPEN"
[ "$NOPEN" = "0" ] && echo MKFS6 attempts_settled=yes || { echo MKFS6 attempts_settled=FAIL; MKFS6=FAIL; }
echo "-- MKFS6 files/roots 零空间根(残留注册零累积)--"
ROOTS="$(api GET /api/v1/files/roots '{}')"
echo "MKFS6 roots=$ROOTS"
printf '%s' "$ROOTS" | grep -qF '/srv/spaces/' \
  && { echo MKFS6 roots_no_spaces=FAIL; MKFS6=FAIL; } || echo MKFS6 roots_no_spaces=yes
echo "MKFS6 判词: $MKFS6"
echo MKFS done
MKFS_EOF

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

echo "-- 前置:栈在册 + 工具在册 + 四程序安装形态一致(场景自身重装,幂等) --"
run_logged 'command -v jq >/dev/null 2>&1 && command -v sqlite3 >/dev/null 2>&1 || { sudo apt-get update -qq && sudo apt-get install -y jq sqlite3; }; echo "LEGSETUP jq=$(command -v jq || echo MISSING)"; echo "LEGSETUP sqlite3=$(command -v sqlite3 || echo MISSING)"' || true
if ! grep -Eq '^LEGSETUP jq=/' "$log" || ! grep -Eq '^LEGSETUP sqlite3=/' "$log"; then
  echo "== PRECONDITION FAILED: 工具不在册(逐字日志见上)=="; echo "log: $log"
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi
./vm exec "$node" "sudo rm -rf /tmp/naslo-install-pkg /tmp/naslo-mkfs-legs.sh /tmp/mkfs-*" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" -r "$pkg" "$remote:/tmp/naslo-install-pkg"
scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-mkfs-legs.sh" "$remote:/tmp/naslo-mkfs-legs.sh"
run_logged "sudo bash /tmp/naslo-install-pkg/install.sh --bin-dir /tmp/naslo-install-pkg/bin" || true
if ! grep -q '^== INSTALL OK ==$' "$log"; then
  echo "== PRECONDITION FAILED: install.sh 未交付 INSTALL OK =="; echo "log: $log"
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi

echo "-- 腿1-4 本体(重置→向导→create 全链→幂等护栏→断供护栏) --"
run_logged "sudo bash /tmp/naslo-mkfs-legs.sh '$test_pass'" || true

mkfs_patterns=(
  '^MKFS1 healthz=200$'
  '^MKFS1 token_shape_ok=yes$'
  '^MKFS1 bootstrap_code=200$'
  '^MKFS1 bootstrap_path=FIRST_INSTALL$'
  '^MKFS1 nas_code=200$'
  '^MKFS1 timezone_code=200$'
  '^MKFS1 network_skip_code=200$'
  '^MKFS1 storage_skip_code=200$'
  '^MKFS1 complete_code=200$'
  '^MKFS1 wizard_completed=yes$'
  '^MKFS1 login_code=200$'
  '^MKFS1 target_blank=yes$'
  '^MKFS1 target_in_plan=yes$'
  '^MKFS2 create_code=200$'
  '^MKFS2 fs_uuid_present=yes$'
  '^MKFS2 blkid_fstype=ext4$'
  '^MKFS2 blkid_uuid_matches_ledger=yes$'
  '^MKFS2 mounted_fstype=ext4$'
  '^MKFS2 fstab_entry_present=yes$'
  '^MKFS2 fstab_backup_present=yes$'
  '^MKFS3 again_code_409=ok$'
  '^MKFS3 device_no_longer_blank=verbatim$'
  '^MKFS3 no_extra_space_row=ok$'
  '^MKFS4 dependency_blocked=verbatim$'
  '^MKFS4 other_still_blank=yes$'
  '^MKFS4 helper_recovered=active$'
  '^MKFS4 socket_back=yes$'
  '^MKFS2 space_uid_present=yes$'
  '^MKFS5a other_blank=yes$'
  '^MKFS5a create_code=200$'
  '^MKFS5a ledger_identity_present=yes$'
  '^MKFS5a mount_state_applied=hit$'
  '^MKFS5a mounted=ext4$'
  '^MKFS5a fstab_entry_present=yes$'
  '^MKFS5c precheck_code_200=ok$'
  '^MKFS5c precheck_identity_verified=hit$'
  '^MKFS5c precheck_fsuuid_match=hit$'
  '^MKFS5c precheck_target_mm=hit$'
  '^MKFS5c plan_code_200=ok$'
  '^MKFS5c anchor_64hex=yes$'
  '^MKFS5c plan_member_mm=hit$'
  '^MKFS5c unconfirmed_code_428=ok$'
  '^MKFS5c unconfirmed_precondition_required=verbatim$'
  '^MKFS5c unconfirmed_zero_change=yes$'
  '^MKFS5c wrong_anchor_code_409=ok$'
  '^MKFS5c wrong_anchor_conflict=verbatim$'
  '^MKFS5c wrong_anchor_zero_change=yes$'
  '^MKFS5d busy_invocation_failed=verbatim$'
  '^MKFS5d busy_not_200=ok$'
  '^MKFS5d busy_zero_change=yes$'
  '^MKFS5d1 unmounted=yes$'
  '^MKFS5d1 content_identity_changed=yes$'
  '^MKFS5d1 identity_gate_refused=yes$'
  '^MKFS5d1 typed_reason=HELPER_IDENTITY_REFUSED$'
  '^MKFS5d1 zero_effect=yes$'
  '^MKFS5d1 restored_original_identity_and_mount=yes$'
  '^MKFS5e destroy_code_200=ok$'
  '^MKFS5e space_external=hit$'
  '^MKFS5e cleared_fsuuid=hit$'
  '^MKFS5e receipt_device_ref=hit$'
  '^MKFS5e member_receipt_mm=hit$'
  '^MKFS5f signature_absent_rc2=yes$'
  '^MKFS5f lsblk_fstype_empty=yes$'
  '^MKFS5f plan_lists_blank_again=hit$'
  '^MKFS5f fstab_entry_gone=yes$'
  '^MKFS5f mount_gone=yes$'
  '^MKFS5g recreate_code_200=ok$'
  '^MKFS5g recreated_uid_present=yes$'
  '^MKFS5h nontarget_blkid_match=yes$'
  '^MKFS6 mkfs precheck_verified=hit$'
  '^MKFS6 mkfs external=hit$'
  '^MKFS6 mkfs signature_absent=yes$'
  '^MKFS6 mkfs mount_gone=yes$'
  '^MKFS6 mkfs fstab_gone=yes$'
  '^MKFS6 again precheck_verified=hit$'
  '^MKFS6 again external=hit$'
  '^MKFS6 again signature_absent=yes$'
  '^MKFS6 again mount_gone=yes$'
  '^MKFS6 again fstab_gone=yes$'
  '^MKFS6 bindings_zero=yes$'
  '^MKFS6 all_rows_external=yes$'
  '^MKFS6 attempts_settled=yes$'
  '^MKFS6 roots_no_spaces=yes$'
)
mkfs_fail=0
for p in "${mkfs_patterns[@]}"; do
  grep -Eq -- "$p" "$log" || { echo "    缺证据: $p"; mkfs_fail=1; }
done
if [ "$mkfs_fail" -eq 0 ]; then
  echo "  腿1 管理世界就绪(重置→向导→会话,空盘在 plan): PASS"
  echo "  腿2 create-disk 全链(200+blkid 独立读回 fstype/uuid+挂载+fstab+属主观察): PASS"
  echo "  腿3 幂等护栏(同盘再 create 409 DEVICE_NO_LONGER_BLANK,零第二行): PASS"
  echo "  腿4 依赖断供护栏(stop helper 409 DEPENDENCY_BLOCKED,零效应,通道恢复): PASS"
  echo "  腿5 销毁族真销毁验收(naslo-zq3u;eh4 配方:precheck/plan 200→428/409 零效应→busy 拒→resumeDestroy 续作放行→签名缺席→同盘再 create 200): PASS"
  echo "  腿6 收尾删自建空间(naslo-zq3u 场景收尾纪律:双空间全销毁链→绑定归零/全 External/尝试行 SETTLED/files-roots 零空间根): PASS"
else
  echo "  腿判定存在缺失证据(逐条见上): FAIL"; verdict=FAIL
fi

# 现场清理:腿脚本下节点(两空间经销毁收尾,零在管零绑定)。
./vm exec "$node" "rm -rf /tmp/naslo-install-pkg /tmp/naslo-mkfs-legs.sh /tmp/mkfs-*" 2>/dev/null || true

echo "log: $log"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (6/6 legs, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
