#!/usr/bin/env bash
# naslo-so9.1 VM 腿:恢复链真机竖切——安装→nas-recovery 结构性不可 enable→
# 活库在写时停服→离线恢复(Offline Backup 语义+WAL 三件套真实行为)→age 在册
# 宿主端到端加密竖切→恢复后 contentd 重新引导(旧会话失效、登录/向导面正常)→
# 配置重置(naslo-so9.5/naslo-wmp 补腿:preview 失去/保留清单→锚定确认执行→
# 外部世界逐字节对照→check 报 control-db: absent→重启走首装向导)。
#
# 形态:宿主机交叉编译 contentd/nas-manager/nas-helper/nas-recovery(两进程
# 形态 naslo-mht4;install.sh 场景同口径)
# 与 scripts/{install.sh,uninstall.sh}、scripts/systemd/*.service 打包 scp 进
# NAS 节点,以 root(naslab + sudo NOPASSWD)在 VM 内执行。另把
# internal/domain/protection 的既有 age 竖切测试编译为静态测试二进制
# (TestConfigTransferAgeVertical,不新增任何 Go 代码)送节点运行。
#
# 四腿(判词以日志逐字标记为准,全部远端输出不经转述逐字 tee 进证据日志):
#   腿1 nas-recovery 注册形态:Type=oneshot、is-enabled=static、enable 后
#       不产生任何 wants 链接且单元文件 sha256 前后不变=结构性保证(不靠
#       安装脚本自律;systemd 257 实测 deb13:enable 对无 [Install] 单元
#       rc=0 只打印解释,故判「无链接」不判 rc)、`systemctl start` 得
#       failed 是诚实状态(入口不带子命令=rc1+stderr)、`nas-recovery
#       check` 盘点出「结构性不可 enable」;
#   腿2 活库在写→停服→离线恢复:活库写探针(失败登录→audit_events 行)留
#       下真实 WAL 三件套;活库上 Online Backup 快照(sqlite3 .backup,同一
#       API 语义)+manifest+双成员 tar+真 age 加密自制成 wire 正确的归档
#       (格式出处 internal/domain/protection/configexport.go;消费侧四道闸
#       由 nas-recovery 真实把关,格式错即 typed 拒绝);确认门拒绝(无
#       -confirm → rc!=0+stderr,零变更)、活库持有守卫拒绝(naslo-n272:
#       flock 探针先于锚校验与一切变更,换包旧锚 -confirm 在活库上先撞
#       守卫 → rc!=0,零变更)后,SIGSTOP 冻结+SIGKILL contentd(写时停服;
#       干净 stop 会把三件套收干净,配对路径测不到),停服后重放决策锚
#       绑定拒绝(换包旧锚 → rc!=0,零变更;探针已放行,锚校验才是拒绝
#       源),再 `nas-recovery restore -anchor -confirm` 替库:回滚制品
#       按内容世界对照(.pre-restore 主文件开库读回=kill 时刻世界:分歧
#       写审计行在场、ACTIVE 会话计数
#       不变、integrity ok;2026-10-07 实测:恢复面替库前的只读盘点连接
#       关闭即 checkpoint-on-close,活库 side file 收拢消失,制品是
#       checkpoint 后的世界字节——逐字节对照只适用于零打开路径)、
#       会话店改名为墓碑(逐字节)、marker 消费、活路径无旧世界 side
#       file、恢复后化身=归档化身、恢复后审计行数=快照世界(分歧写被
#       替掉)、integrity ok;
#   腿3 age 在册宿主端到端加密竖切:真 age 二进制在 PATH(configvault 的
#       init LookPath 注册语义),TestConfigTransferAgeVertical 全链——
#       真 ExportConfigArchive→错 key 密文面单一拒绝→对 key 预览 digest
#       一致→确认导入换库,以 "--- PASS:" 逐字为准;
#   腿4 恢复后 `systemctl start contentd`:旧会话(恢复前签发)访问 status 面
#       =401、同口令重新登录=200 且新会话真实可用、向导状态面与恢复后
#       世界一致(ESTABLISHED/completed)、会话店文件重建。
#   腿5 配置重置(naslo-so9.5,域级已验的实机腿):先造"外部世界"探针——
#       对 NASDISK1 真数据盘 mkfs.ext4+挂载+写用户文件+手工 fstab 条目
#       (操作员外部配置,不经 NAS 台账);reset -preview 零写入(库 sha
#       前后一致)+失去/保留清单在案;无 -confirm typed 拒绝零变更;
#       -anchor -confirm 执行后:fstab 逐字节未动、挂载仍活、用户文件与
#       数据盘 fs 身份未动、活库 absent、旧世界逐字节留产物目录、
#       `check` 逐字报 control-db: absent、contentd 重启铸造新 bootstrap 走
#       首装向导(FIRST_INSTALL)。
#
# 安全腿(任务红线):恢复脚本绝不破坏源数据——腿2 对源目录(归档/身份/
# 快照/manifest/tar 全部材料)做 sha256 逐文件清单,restore 前后各一份,
# diff 一致才 PASS。替库本身对旧世界零删除:回滚产物与墓碑全部保留
# (删除资源≠删除数据,internal/domain/recovery/layout.go)。
#
# 身份细节:替库以数据目录属主(naslo)身份运行(sudo -u naslo)——提升
# 产物保持 naslo 属主,contentd(naslo 身份)重启才能打开控制库;root 直跑会
# 留 root 属主的活库,重启即 EACCES。
#
# 判词:前置(安装/工具在册/向导前置)失败=总判词 FAIL;五条腿逐腿
# PASS/FAIL(逐字标记)+ 总判词 VERDICT: PASS/FAIL。日志路径见输出
# (取证纪律:无证据不归因)。
#
# 用法:tests/vm/scenarios/recovery-vertical.sh [nas-a]
# 前置:golden nas-core 已构建(缺则先按 tests/vm/README.md 构建;节点宜为
# golden 初始态——已装过的世界会让向导前置红,必要时执行轮自行决定
# `./vm reset system`,本脚本不代跑破坏性命令);节点可出网(缺 age/sqlite3
# 时 apt 安装,逐字在案;后续 golden 纳入两件后此步成为幂等快速路径)。
# 脚本自带 `./vm up`,结束时把节点恢复到发现时的电源态(发现关机则
# `./vm down`)。结束态=已安装且腿5 重置后的首装世界(回滚产物/墓碑/重置
# 产物留在 /var/lib/naslo-content,可指认;NASDISK1 留有 leg5 造的外部 fstab 条目
# 与挂载——nofail 选项,不阻未来启动)。
#
# 执行纪律:VM 实跑属长耗时红线操作,执行需用户指令(本轮只交付脚本,
# 不执行;票面登记见 naslo-so9.1)。本脚本不调用 reset*/crash/FORCE。
# 测试口令与 age 密钥对均为测试夹具(口令每轮随机生成;密钥对出处
# internal/domain/protection/configtransfer_test.go,仓内明示非秘密)。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/recovery-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

# 每轮随机测试口令(≥12 字符,密码策略 password.go);只进本场景与日志。
test_pass="rvp-$(date +%s)-$RANDOM-$RANDOM"

echo "== scenario recovery-vertical (naslo-so9.1), node: $node =="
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
  # 单 lab 纪律:lab 已在运行就不再 ./vm up(对运行中的域重复 up 会撞
  # "Domain is already active",且属主守卫可能动运行中节点的盘文件)。
  echo "lab already running: skipping ./vm up"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

echo "build: 交叉编译四程序 (CGO_ENABLED=0 GOOS=linux GOARCH=amd64, deploy.sh 同口径)"
echo "build: 源基线=git archive HEAD(工作树外来 WIP 不进测试产物;产物对账 HEAD 可复现)"
snapshot="$vm_dir/build/src-head"
rm -rf "$snapshot"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
build_targets=(contentd nas-manager nas-helper nas-recovery)
for t in "${build_targets[@]}"; do
  ( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
      go build -trimpath -buildvcs=false -o "$vm_dir/build/$t" "./cmd/$t" )
done

echo "build: protection age 竖切测试二进制(既有 TestConfigTransferAgeVertical,不新增 Go 代码)"
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go test -c -o "$vm_dir/build/naslo-protection.test" ./internal/domain/protection/ )

echo "-- 打包安装件(scripts + systemd 单元 + bin) --"
pkg="$vm_dir/build/naslo-install-pkg"
rm -rf "$pkg"
mkdir -p "$pkg/systemd" "$pkg/bin"
cp "$repo/scripts/install.sh" "$repo/scripts/uninstall.sh" "$pkg/"
cp "$repo/scripts/systemd/"*.service "$pkg/systemd/"
for t in "${build_targets[@]}"; do
  cp "$vm_dir/build/$t" "$pkg/bin/$t"
done
echo "-- 产物指纹(取证) --"
sha256sum "$pkg/bin/"* | tee -a "$log"

# ---- 场景腿脚本(宿主机生成,逐字 tee 进日志) ------------------------------
# 腿0 前置:向导完成+旧会话标本+真实 DB 写探针(见脚本头注释)。
cat > "$vm_dir/build/naslo-recovery-leg0.sh" <<'LEG0_EOF'
#!/usr/bin/env bash
# naslo-so9.1 recovery-vertical 腿0(场景前置,栈已由 install.sh 拉起):
# 首装向导完成(bootstrap token 带外领取 → 建管理员 → 向导步)+ 管理员口令
# 登录(腿4 的"旧会话"标本)+ 失败登录探针(登录失败审计 = 控制库真实写入,
# loginFailureAuditor 一次 Mutate)。root 运行:naslo-recovery-leg0.sh <口令>。
set -u
PASS="${1:?usage: leg0.sh <test-password>}"
BASE=http://127.0.0.1:8091
DATA=/var/lib/naslo-content
DB="$DATA/naslo.db"

hz=FAIL
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
  if curl -sf "$BASE/healthz" >/dev/null 2>&1; then hz=ok; break; fi
  sleep 1
done
echo "LEG0 healthz=$hz"

# bootstrap token 带外通道 = principals.json 本身(assembly 常量;永不进日志)
TOK="$(jq -r '[.principals[] | select((.bootstrapClaimed // false) | not)][0].token' "$DATA/principals.json")"
if printf '%s' "$TOK" | grep -qE '^[0-9a-f]{64}$'; then echo LEG0 token_shape_ok=yes; else echo LEG0 token_shape_ok=FAIL; fi

code="$(curl -s -o /tmp/rv-boot.json -w '%{http_code}' -c /tmp/rv-admin.jar \
  -H 'Content-Type: application/json' \
  -d "{\"token\":\"$TOK\",\"password\":\"$PASS\"}" "$BASE/api/v1/setup/bootstrap")"
echo "LEG0 bootstrap_code=$code"
grep -q 'FIRST_INSTALL' /tmp/rv-boot.json \
  && echo LEG0 bootstrap_path=FIRST_INSTALL || echo LEG0 bootstrap_path=other

CSRF="$(awk '$6=="naslo_csrf"{print $7}' /tmp/rv-admin.jar)"
wiz_post() { # wiz_post <path> <json> → http code(向导步:会话 cookie+CSRF 回显)
  curl -s -o /tmp/rv-step.json -w '%{http_code}' -b /tmp/rv-admin.jar \
    -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d "$2" "$BASE$1"
}
echo "LEG0 nas_code=$(wiz_post /api/v1/setup/nas '{"name":"recovery-vertical"}')"
echo "LEG0 timezone_code=$(wiz_post /api/v1/setup/timezone '{"timezone":"UTC"}')"
echo "LEG0 network_skip_code=$(wiz_post /api/v1/setup/network '{"skip":true}')"
echo "LEG0 storage_skip_code=$(wiz_post /api/v1/setup/storage '{"skip":true}')"
echo "LEG0 complete_code=$(wiz_post /api/v1/setup/complete '{}')"
curl -s -b /tmp/rv-admin.jar "$BASE/api/v1/setup" > /tmp/rv-setup.json
grep -q '"completed":true' /tmp/rv-setup.json \
  && echo LEG0 wizard_completed=yes || echo LEG0 wizard_completed=FAIL

# 管理员口令登录(旧会话标本;无会话 cookie 的 POST 天然豁免 CSRF 门)
code="$(curl -s -o /tmp/rv-login.json -w '%{http_code}' -c /tmp/rv-old-session.jar \
  -H 'Content-Type: application/json' \
  -d "{\"loginName\":\"admin\",\"password\":\"$PASS\"}" "$BASE/api/v1/login")"
echo "LEG0 login_code=$code"

# 真实 DB 写探针:失败登录 → audit_events 行(写后必观察:计数真实前移)
NBASE="$(sqlite3 -cmd '.timeout 3000' "$DB" 'SELECT COUNT(*) FROM audit_events')"
for _ in 1 2; do
  c="$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' \
    -d '{"loginName":"recovery-probe","password":"wrong-probe-password"}' "$BASE/api/v1/login")"
  echo "LEG0 probe_code=$c"
done
N0="$(sqlite3 -cmd '.timeout 3000' "$DB" 'SELECT COUNT(*) FROM audit_events')"
echo "$N0" > /tmp/rv-audit-count
if [ "$N0" -gt "$NBASE" ]; then
  echo "LEG0 audit_rows_written=yes ($NBASE→$N0)"
else
  echo "LEG0 audit_rows_written=FAIL ($NBASE→$N0)"
fi

# 活库 WAL 三件套真实在场(有写入后的活形态;干净 close 才会收走 side file)
if [ -f "$DB" ] && [ -f "$DB-wal" ] && [ -f "$DB-shm" ]; then
  echo LEG0 live_wal_trio=present
else
  echo LEG0 live_wal_trio=FAIL
fi
LEG0_EOF

# 腿2 离线恢复本体(含安全腿;见脚本头注释)。
cat > "$vm_dir/build/naslo-recovery-leg2.sh" <<'LEG2_EOF'
#!/usr/bin/env bash
# naslo-so9.1 recovery-vertical 腿②:活库在写→SIGKILL 停服→离线替库。
# 安全腿:restore 前后对源目录做 sha256 逐文件清单(恢复绝不破坏源数据)。
# 替库以数据目录属主 naslo 运行(提升产物保持属主,contentd 可重启)。root 运行。
set -u
BASE=http://127.0.0.1:8091
DATA=/var/lib/naslo-content
DB="$DATA/naslo.db"
SRC=/tmp/naslo-recovery-src
BIN=/usr/local/bin/nas-recovery
# 测试密钥对(仅测试,非秘密;出处 internal/domain/protection/
# configtransfer_test.go TestConfigTransferAgeVertical 的固定夹具)。
RECIPIENT='age1seykgy3uut3pat8r6q3vqthe8w52h0j2hzewz5nlzcar22rp3dzss4m3ux'
IDENTITY='AGE-SECRET-KEY-133Q5WAXGS9453DM7P4EFXWS75JFZSG0VNRQ30FLPT44S253CQ9RS6DAFTF'

dir_sha() { # dir_sha <dir> <outfile>:逐文件 sha256 清单(相对路径排序,取证用)
  ( cd "$1" && find . -type f -printf '%P\n' | LC_ALL=C sort \
      | while IFS= read -r f; do sha256sum "$f"; done ) > "$2"
}

echo LEG2 begin
rm -rf "$SRC" /tmp/rv-src.sha256.before /tmp/rv-src.sha256.after
mkdir -m 755 -p "$SRC"

# ---- ① Online Backup 快照(活库在写;internal/sqlite/backup.go 同一 API 语义,
#         绝不复制活 WAL 库文件) ----
sqlite3 -cmd '.timeout 3000' "$DB" ".backup '$SRC/snapshot.db'"
echo "LEG2 snapshot_rc=$?"
sqlite3 "$SRC/snapshot.db" 'PRAGMA integrity_check' | grep -qx ok \
  && echo LEG2 snapshot_integrity=ok || echo LEG2 snapshot_integrity=FAIL
FACTS="$(sqlite3 "$SRC/snapshot.db" "SELECT schema_version||'|'||db_incarnation FROM nas_meta WHERE singleton=1")"
SV="${FACTS%%|*}"; INC="${FACTS#*|}"
LIVE_INC="$(sqlite3 -cmd '.timeout 3000' "$DB" "SELECT db_incarnation FROM nas_meta WHERE singleton=1")"
[ "$INC" = "$LIVE_INC" ] && echo LEG2 incarnation_match=yes || echo LEG2 incarnation_match=FAIL
N0="$(cat /tmp/rv-audit-count)"
SNAP_N="$(sqlite3 "$SRC/snapshot.db" 'SELECT COUNT(*) FROM audit_events')"
[ "$SNAP_N" = "$N0" ] \
  && echo LEG2 snapshot_audit_count_match=yes || echo LEG2 snapshot_audit_count_match="FAIL ($SNAP_N vs $N0)"
DG="$(sha256sum "$SRC/snapshot.db" | awk '{print $1}')"
SZ="$(stat -c %s "$SRC/snapshot.db")"
echo "LEG2 snapshot_sha256=$DG"

# ---- ② 包:manifest + 双成员 tar + 真 age 公钥加密(wire 格式出处
#         internal/domain/protection/configexport.go;格式错会被消费侧
#         四道闸 typed 拒绝——本腿不自证,restore 收货即裁决) ----
jq -n --arg f naslo-config-export --argjson v 1 --argjson sv "$SV" \
   --arg inc "$INC" --arg ca "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
   --arg dg "$DG" --argjson sz "$SZ" \
   '{format:$f,formatVersion:$v,schemaVersion:$sv,dbIncarnation:$inc,createdAt:$ca,snapshotDigest:$dg,snapshotBytes:$sz}' \
   > "$SRC/manifest.json"
tar -C "$SRC" -cf "$SRC/bundle.tar" manifest.json snapshot.db
printf '%s\n' "$IDENTITY" > "$SRC/identity.key"
chmod 600 "$SRC/identity.key"
age -r "$RECIPIENT" -o "$SRC/archive.age" "$SRC/bundle.tar"
echo "LEG2 age_encrypt_rc=$?"
head -c 21 "$SRC/archive.age" | grep -q 'age-encryption.org/v1' \
  && echo LEG2 ciphertext_header=age-v1 || echo LEG2 ciphertext_header=FAIL
ANCHOR="$(sha256sum "$SRC/manifest.json" | awk '{print $1}')"
echo "LEG2 manifest_anchor=$ANCHOR"
chown naslo:naslo "$SRC/archive.age" "$SRC/identity.key"

# ---- ③ 决策锚 preview 前置材料就绪(基线清单移至 ⑨ restore 直前:
#         锚拒绝腿的 v2/ 包也是场景自造源材料,基线必须含它,
#         restore 才是基线后唯一的行动者) ----

# ---- ④ preview(决策锚;contentd 活着,目标只读,零写入) ----
sudo -u naslo "$BIN" restore -preview -archive "$SRC/archive.age" -identity "$SRC/identity.key" \
  > /tmp/rv-preview.out 2> /tmp/rv-preview.err
echo "LEG2 preview_rc=$?"
[ -s /tmp/rv-preview.err ] && echo LEG2 preview_stderr=FAIL || echo LEG2 preview_stderr=empty
ANCHOR_PV="$(grep -F 'manifest-digest' /tmp/rv-preview.out | awk '{print $NF}')"
[ "$ANCHOR_PV" = "$ANCHOR" ] \
  && echo LEG2 anchor_crosscheck=match || echo LEG2 anchor_crosscheck=FAIL
grep -q 'active sessions in target: true' /tmp/rv-preview.out \
  && echo LEG2 preview_sessions_active=yes || echo LEG2 preview_sessions_active=FAIL
sed 's/^/LEG2 preview_out: /' /tmp/rv-preview.out

# ---- ⑤ 确认门拒绝(无 -confirm → typed 拒绝;出口纪律 rc!=0+stderr,零变更) ----
PRE_SHA="$(sha256sum "$DB" | awk '{print $1}')"
sudo -u naslo "$BIN" restore -archive "$SRC/archive.age" -identity "$SRC/identity.key" \
  > /tmp/rv-gate.out 2> /tmp/rv-gate.err
echo "LEG2 gate_refuse_rc=$?"
[ -s /tmp/rv-gate.err ] && echo LEG2 gate_refuse_stderr=nonempty || echo LEG2 gate_refuse_stderr=FAIL
sed 's/^/LEG2 gate_err: /' /tmp/rv-gate.err
[ -s /tmp/rv-gate.out ] && echo LEG2 gate_refuse_stdout=FAIL || echo LEG2 gate_refuse_stdout=empty
grep -q 'requires explicit confirmation' /tmp/rv-gate.err \
  && echo LEG2 gate_refuse_marker=hit || echo LEG2 gate_refuse_marker=FAIL
[ "$(sha256sum "$DB" | awk '{print $1}')" = "$PRE_SHA" ] \
  && echo LEG2 gate_zero_change=yes || echo LEG2 gate_zero_change=FAIL

# ---- ⑥a 活库持有守卫拒绝(naslo-n272:flock 探针先于锚校验与一切
#      数据目录变更;带 -confirm 的换包恢复在 contentd 活持库时先撞守卫) ----
mkdir -p "$SRC/v2"
jq '.createdAt = "2000-01-01T00:00:00Z"' "$SRC/manifest.json" > "$SRC/v2/manifest.json"
cp "$SRC/snapshot.db" "$SRC/v2/snapshot.db"
tar -C "$SRC/v2" -cf "$SRC/v2/bundle.tar" manifest.json snapshot.db
age -r "$RECIPIENT" -o "$SRC/v2/archive.age" "$SRC/v2/bundle.tar"
chown naslo:naslo "$SRC/v2/archive.age"
sudo -u naslo "$BIN" restore -archive "$SRC/v2/archive.age" -identity "$SRC/identity.key" \
  -anchor "$ANCHOR" -confirm > /tmp/rv-anchor.out 2> /tmp/rv-anchor.err
echo "LEG2 livehold_refuse_rc=$?"
grep -q 'still held by a running process' /tmp/rv-anchor.err \
  && echo LEG2 livehold_refuse_marker=hit || echo LEG2 livehold_refuse_marker=FAIL
sed 's/^/LEG2 livehold_err: /' /tmp/rv-anchor.err
[ "$(sha256sum "$DB" | awk '{print $1}')" = "$PRE_SHA" ] \
  && echo LEG2 livehold_zero_change=yes || echo LEG2 livehold_zero_change=FAIL

# ---- ⑦ 分歧写:快照之后的真实写入(替库必须把它替掉——恢复世界=归档世界) ----
D0="$(sqlite3 -cmd '.timeout 3000' "$DB" 'SELECT COUNT(*) FROM audit_events')"
c="$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' \
  -d '{"loginName":"recovery-probe","password":"wrong-probe-password"}' "$BASE/api/v1/login")"
echo "LEG2 divergence_probe_code=$c"
D1="$(sqlite3 -cmd '.timeout 3000' "$DB" 'SELECT COUNT(*) FROM audit_events')"
[ "$D1" -gt "$D0" ] \
  && echo "LEG2 divergence_write_observed=yes ($D0→$D1)" \
  || echo "LEG2 divergence_write_observed=FAIL ($D0→$D1)"

# ---- ⑧ 写时停服(SIGKILL:干净 stop 会把 WAL 三件套收干净,配对路径测不到) ----
# naslo-avp:会话是库内事实(naslo-avp 迁库),活性断言=ACTIVE 行计数,不再有 sessions.json。
SESS_LIVE="$(sqlite3 -cmd '.timeout 3000' "$DB" "SELECT COUNT(*) FROM sessions WHERE state='ACTIVE'")"
[ "${SESS_LIVE:-0}" -ge 1 ] && echo LEG2 sessions_live=yes || echo LEG2 sessions_live=FAIL
# 先冻结再取证:SIGSTOP 把活进程冻住,crash_trio 与 kill 看到同一冻结
# 世界(活进程任意写入都不再进入取证时刻;「先 sha 后 kill」对活进程是
# 竞速,制品按内容世界对照,见 ⑩ 的口径注记)。
systemctl kill -s SIGSTOP contentd.service
echo "LEG2 freeze_rc=$?"
systemctl kill -s SIGKILL contentd.service
echo "LEG2 kill_rc=$?"
# 自动重启钉死:单元 Restart=on-failure + RestartSec=5s 会在崩溃后自动拉起
# contentd,其开库 WAL 恢复/checkpoint 会改写三件套——stop 只取消挂起的自动
# 重启(主进程已死,ExecStop 无事可执行),不对库做任何干净关闭。
systemctl stop contentd.service 2>/dev/null || true
sleep 2
echo "LEG2 contentd_after_kill=$(systemctl is-active contentd.service || true)"
if [ -f "$DB" ] && [ -f "$DB-wal" ] && [ -f "$DB-shm" ]; then
  echo LEG2 crash_trio=present
else
  echo LEG2 crash_trio=FAIL
fi

# ---- ⑧b 决策锚绑定拒绝(换包后带旧锚 → typed 冲突,零变更) ----
# naslo-n272 的活库 flock 探针先于锚校验与一切数据目录变更(n272 修前本腿
# 在活库上跑、被守卫拦截——词形未命中):停服后(⑧ 之 stop 已取消自动
# 重启、库无持有者)重放到此,探针放行、锚校验拒绝才是本腿钉的形状。
ANCHOR_PRE_SHA="$(sha256sum "$DB" | awk '{print $1}')"
sudo -u naslo "$BIN" restore -archive "$SRC/v2/archive.age" -identity "$SRC/identity.key" \
  -anchor "$ANCHOR" -confirm > /tmp/rv-anchor.out 2> /tmp/rv-anchor.err
echo "LEG2 anchor_refuse_rc=$?"
grep -q 'changed since the preview' /tmp/rv-anchor.err \
  && echo LEG2 anchor_refuse_marker=hit || echo LEG2 anchor_refuse_marker=FAIL
sed 's/^/LEG2 anchor_err: /' /tmp/rv-anchor.err
[ "$(sha256sum "$DB" | awk '{print $1}')" = "$ANCHOR_PRE_SHA" ] \
  && echo LEG2 anchor_zero_change=yes || echo LEG2 anchor_zero_change=FAIL

# ---- ⑨ 替库(-anchor -confirm;数据目录属主身份) ----
# 安全腿基线:所有场景自造材料(含 ⑥a 的 v2/ 拒绝包)就绪后、restore 动手前
# 取逐文件 sha256;restore 前后 diff 一致 = 源数据零破坏。
dir_sha "$SRC" /tmp/rv-src.sha256.before \
  && echo LEG2 source_manifest=yes || echo LEG2 source_manifest=FAIL
sudo -u naslo "$BIN" restore -archive "$SRC/archive.age" -identity "$SRC/identity.key" \
  -anchor "$ANCHOR" -confirm > /tmp/rv-restore.out 2> /tmp/rv-restore.err
echo "LEG2 restore_rc=$?"
[ -s /tmp/rv-restore.err ] && echo LEG2 restore_stderr=FAIL || echo LEG2 restore_stderr=empty
sed 's/^/LEG2 restore_err: /' /tmp/rv-restore.err
sed 's/^/LEG2 restore_out: /' /tmp/rv-restore.out
grep -qx 'nas-recovery restore: OK' /tmp/rv-restore.out \
  && echo LEG2 restore_ok=verbatim || echo LEG2 restore_ok=FAIL
grep -F 'sessions revoked:' /tmp/rv-restore.out | sed 's/^/LEG2 receipt-line: /'
grep -Eq 'sessions revoked: [1-9][0-9]*' /tmp/rv-restore.out \
  && echo LEG2 receipt_revoked=hit || echo LEG2 receipt_revoked=FAIL
grep -q 'rollback-artifact:' /tmp/rv-restore.out \
  && echo LEG2 receipt_artifact=hit || echo LEG2 receipt_artifact=FAIL

# ---- ⑩ 写后必观察:替库结束态逐项读回 ----
# 制品对照口径(2026-10-07 实测钉死):恢复面替库改名前会经
# OpenReadOnlyFile 盘点活库(会话计数/类/完整性;avp 新增的库内会话计数
# 也走它),该连接 query_only 但句柄可写,关闭即触发 sqlite WAL
# checkpoint-on-close——活库三件套被收拢为主文件、side file 消失。制品
# 因此是「checkpoint 后的世界字节」:内容=SIGKILL 时刻世界(分歧写在
# 案),但不与 kill 时刻逐字节相同。制品断言按内容世界对照(只读开库
# 读回事实+完整性),逐字节对照仅适用于零打开路径(源目录安全腿)。
ART="$DB.pre-restore"
[ -f "$ART" ] \
  && echo LEG2 artifact_main_present=yes || echo LEG2 artifact_main_present=FAIL
# 制品形态先于任何开库观察:sqlite 对 WAL 库的只读连接也会创建 -wal/-shm
# (读取侧效应,2026-10-07 实测),stat 断言必须在开库之前。
if [ ! -e "$ART-wal" ] && [ ! -e "$ART-shm" ]; then
  echo LEG2 artifact_sidecars_checkpointed=yes
else
  echo LEG2 artifact_sidecars_checkpointed=FAIL
  ls -la "$DATA" | grep 'naslo.db' || true
fi
ART_ROW="$(sqlite3 -readonly -cmd '.timeout 3000' "$ART" 'SELECT COUNT(*) FROM audit_events' 2>/dev/null)"
ART_SESS_NOW="$(sqlite3 -readonly -cmd '.timeout 3000' "$ART" "SELECT COUNT(*) FROM sessions WHERE state='ACTIVE'" 2>/dev/null)"
ART_OK="$(sqlite3 -readonly "$ART" 'PRAGMA integrity_check' 2>/dev/null)"
echo "LEG2 artifact_audit_rows=$ART_ROW want=$((N0 + 1))(快照世界 $N0 + 分歧写 1)"
echo "LEG2 artifact_sessions_active=$ART_SESS_NOW want=${SESS_LIVE:-x}"
echo "LEG2 artifact_integrity=$ART_OK"
[ "$ART_ROW" = "$((N0 + 1))" ] \
  && echo LEG2 artifact_world_audit=kill-time-world || echo LEG2 artifact_world_audit=FAIL
[ -n "$ART_SESS_NOW" ] && [ "$ART_SESS_NOW" = "${SESS_LIVE:-x}" ] \
  && echo LEG2 artifact_sessions_preserved=yes || echo LEG2 artifact_sessions_preserved=FAIL
[ "$ART_OK" = "ok" ] \
  && echo LEG2 artifact_integrity_ok=yes || echo LEG2 artifact_integrity_ok=FAIL
# 读取侧效应清理:只读连接留下的空 -wal/-shm 不是世界事实,rm 还原制品原样。
rm -f "$ART-wal" "$ART-shm"
if [ ! -e "$DB-wal" ] && [ ! -e "$DB-shm" ]; then
  echo LEG2 live_sidecars=absent
else
  echo LEG2 live_sidecars=present-see-ls
  ls -la "$DATA" | grep 'naslo.db' || true
fi
SESS_DEAD="$(sqlite3 -cmd '.timeout 3000' "$DB" "SELECT COUNT(*) FROM sessions WHERE state='ACTIVE'")"
[ "${SESS_DEAD:-1}" -eq 0 ] \
  && echo LEG2 sessions_live_gone=yes || echo LEG2 sessions_live_gone=FAIL
[ ! -e "$DATA/recovery/commit-marker.json" ] \
  && echo LEG2 marker_consumed=yes || echo LEG2 marker_consumed=FAIL
RINC="$(sqlite3 "$DB" "SELECT db_incarnation FROM nas_meta WHERE singleton=1")"
[ "$RINC" = "$INC" ] \
  && echo LEG2 restored_incarnation=match || echo LEG2 restored_incarnation=FAIL
RN="$(sqlite3 "$DB" 'SELECT COUNT(*) FROM audit_events')"
[ "$RN" = "$N0" ] \
  && echo "LEG2 restored_audit_count=snapshot-world ($RN)" \
  || echo "LEG2 restored_audit_count=FAIL ($RN vs $N0)"
sqlite3 "$DB" 'PRAGMA integrity_check' | grep -qx ok \
  && echo LEG2 restored_integrity=ok || echo LEG2 restored_integrity=FAIL

# ---- ⑪ 安全腿后置:源目录 sha256 前后一致(恢复绝不破坏源数据) ----
dir_sha "$SRC" /tmp/rv-src.sha256.after
if diff -q /tmp/rv-src.sha256.before /tmp/rv-src.sha256.after >/dev/null; then
  echo LEG2 source_dir_untouched=yes
else
  echo LEG2 source_dir_untouched=FAIL
  diff /tmp/rv-src.sha256.before /tmp/rv-src.sha256.after || true
fi
echo LEG2 done
LEG2_EOF

# 腿4 恢复后重新引导(见脚本头注释)。
cat > "$vm_dir/build/naslo-recovery-leg4.sh" <<'LEG4_EOF'
#!/usr/bin/env bash
# naslo-so9.1 recovery-vertical 腿④:恢复后 systemctl start contentd——旧会话
# 全灭(会话店已整体作废)、登录面重新引导、向导状态面=恢复后世界、
# 新会话落盘。root 运行:naslo-recovery-leg4.sh <口令>。
set -u
PASS="${1:?usage: leg4.sh <test-password>}"
BASE=http://127.0.0.1:8091
DATA=/var/lib/naslo-content
DB="$DATA/naslo.db"

systemctl start contentd.service
echo "LEG4 start_rc=$?"
code=FAIL
for _ in $(seq 1 20); do
  code="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/healthz" 2>/dev/null)"
  [ "$code" = "200" ] && break
  sleep 1
done
echo "LEG4 healthz_code=$code"
echo "LEG4 contentd_active=$(systemctl is-active contentd.service || true)"

# 旧会话(恢复前世界签发)必须全灭:status 面单一 401 答案
code="$(curl -s -o /tmp/rv-old.json -w '%{http_code}' -b /tmp/rv-old-session.jar "$BASE/api/v1/status")"
echo "LEG4 old_session_status_code=$code"
grep -q 'invalid session' /tmp/rv-old.json \
  && echo LEG4 old_session_refusal=hit || echo LEG4 old_session_refusal=see-body

# 登录面重新引导:同一口令重新签发会话(无会话 cookie 的 POST 天然豁免 CSRF)
code="$(curl -s -o /tmp/rv-relogin.json -w '%{http_code}' -c /tmp/rv-new-session.jar \
  -H 'Content-Type: application/json' \
  -d "{\"loginName\":\"admin\",\"password\":\"$PASS\"}" "$BASE/api/v1/login")"
echo "LEG4 relogin_code=$code"

# 写后必观察:新会话真实可用 + 向导状态面=恢复后世界
code="$(curl -s -o /dev/null -w '%{http_code}' -b /tmp/rv-new-session.jar "$BASE/api/v1/status")"
echo "LEG4 new_session_status_code=$code"
curl -s -b /tmp/rv-new-session.jar "$BASE/api/v1/setup" > /tmp/rv-setup2.json
grep -q '"bootstrap":"ESTABLISHED"' /tmp/rv-setup2.json \
  && echo LEG4 wizard_bootstrap=ESTABLISHED || echo LEG4 wizard_bootstrap=FAIL
grep -q '"completed":true' /tmp/rv-setup2.json \
  && echo LEG4 wizard_completed=true || echo LEG4 wizard_completed=FAIL

# 会话在库(恢复把它整体作废过一次;新登录重新落行)——naslo-avp 断言形态。
SESS_NEW="$(sqlite3 -cmd '.timeout 3000' "$DB" "SELECT COUNT(*) FROM sessions WHERE state='ACTIVE'")"
[ "${SESS_NEW:-0}" -ge 1 ] \
  && echo LEG4 sessions_store_reborn=yes || echo LEG4 sessions_store_reborn=FAIL
LEG4_EOF

# 腿5 配置重置(naslo-so9.5 实机腿;见脚本头注释)。
cat > "$vm_dir/build/naslo-recovery-leg5.sh" <<'LEG5_EOF'
#!/usr/bin/env bash
# naslo-so9.5 recovery-vertical 腿⑤:配置重置实机腿。外部世界探针(真数据
# 盘 fstab 条目+挂载+用户文件,操作员手工造、不经 NAS 台账)→preview(零
# 写入)→无确认拒绝→停 contentd(干净停,side file 收净)→-anchor -confirm 执行
# →外部世界逐字节对照→旧世界产物逐字节可指认→check 报 control-db: absent
# →contentd 重启铸新 bootstrap 走首装向导。root 运行:naslo-recovery-leg5.sh <口令>。
set -u
PASS="${1:?usage: leg5.sh <test-password>}"
BASE=http://127.0.0.1:8091
DATA=/var/lib/naslo-content
DB="$DATA/naslo.db"
BIN=/usr/local/bin/nas-recovery
KEEP_MNT=/mnt/reset-keep
KEEP_FILE="$KEEP_MNT/operator-data.txt"

# ---- ① 外部世界探针基线(真数据盘;golden 数据盘是裸盘,本腿自造数据) ----
systemctl start contentd.service 2>/dev/null || true
sleep 1
KEEP_DEV="$(echo /dev/disk/by-id/*NASDISK1* | awk '{print $1}')"
if [ -n "$KEEP_DEV" ] && [ -e "$KEEP_DEV" ]; then
  KEEP_DEV="$(readlink -f "$KEEP_DEV")"
  echo "LEG5 keep_dev=$KEEP_DEV"
else
  echo LEG5 keep_dev=FAIL; exit 1
fi
case "$KEEP_DEV" in
  *vda*|*vdb*) echo LEG5 keep_dev_is_system_disk=FAIL; exit 1 ;;
  *) echo LEG5 keep_dev_is_data_disk=yes ;;
esac
if blkid -p "$KEEP_DEV" >/dev/null 2>&1; then
  echo LEG5 data_disk_initially_blank=FAIL"(已带文件系统,换盘或先清)"; exit 1
fi
echo "LEG5 data_disk_initially_blank=yes"
mkfs.ext4 -q -F "$KEEP_DEV" && echo "LEG5 mkfs_rc=0" || { echo LEG5 mkfs_rc=FAIL; exit 1; }
KEEP_UUID="$(blkid -s UUID -o value "$KEEP_DEV")"
echo "LEG5 keep_uuid=$KEEP_UUID"
mkdir -p "$KEEP_MNT"
mount "$KEEP_DEV" "$KEEP_MNT" && echo LEG5 mount_rc=0 || { echo LEG5 mount_rc=FAIL; exit 1; }
printf 'operator data, must survive config reset\n' > "$KEEP_FILE"
KEEP_SHA="$(sha256sum "$KEEP_FILE" | awk '{print $1}')"
FSTAB_SHA_BEFORE="$(sha256sum /etc/fstab)"
cp /etc/fstab /tmp/rv5-fstab.before
printf 'UUID=%s %s ext4 defaults,nofail 0 2\n' "$KEEP_UUID" "$KEEP_MNT" >> /etc/fstab
sync
findmnt -n -o SOURCE "$KEEP_MNT" >/dev/null && echo LEG5 baseline_mounted=yes || echo LEG5 baseline_mounted=FAIL
FSTAB_SHA_BEFORE="$(sha256sum /etc/fstab)"
echo "LEG5 fstab_sha_before=$FSTAB_SHA_BEFORE"

# ---- ② preview(dry-run 零写入;失去/保留清单+决策锚) ----
systemctl stop contentd.service   # 干净停:side file 收净,preview/execute 之间零写入
sleep 1
DB_SHA_BEFORE="$(sha256sum "$DB" | awk '{print $1}')"
sudo -u naslo "$BIN" reset -preview > /tmp/rv5-preview.out 2> /tmp/rv5-preview.err
echo "LEG5 preview_rc=$?"
[ -s /tmp/rv5-preview.err ] && echo LEG5 preview_stderr=FAIL || echo LEG5 preview_stderr=empty
grep -q 'control-db: class=current' /tmp/rv5-preview.out \
  && echo LEG5 preview_db_class_current=hit || echo LEG5 preview_db_class_current=see-output
grep -q '将失去' /tmp/rv5-preview.out && echo LEG5 preview_lost_list=hit || echo LEG5 preview_lost_list=FAIL
grep -q '数据目录之外的一切:fstab' /tmp/rv5-preview.out \
  && echo LEG5 preview_retained_fstab=hit || echo LEG5 preview_retained_fstab=FAIL
ANCHOR="$(grep -F 'anchor(决策锚)' /tmp/rv5-preview.out | awk '{print $NF}')"
if printf '%s' "$ANCHOR" | grep -qE '^[0-9a-f]{64}$'; then
  echo "LEG5 anchor_shape_ok=yes"
else
  echo "LEG5 anchor_shape_ok=FAIL(anchor=$ANCHOR)"; exit 1
fi
[ "$(sha256sum "$DB" | awk '{print $1}')" = "$DB_SHA_BEFORE" ] \
  && echo LEG5 preview_zero_write=yes || echo LEG5 preview_zero_write=FAIL

# ---- ③ 确认门拒绝(无 -confirm → typed 拒绝,零变更) ----
sudo -u naslo "$BIN" reset > /tmp/rv5-gate.out 2> /tmp/rv5-gate.err
echo "LEG5 gate_refuse_rc=$?"
[ -s /tmp/rv5-gate.err ] && echo LEG5 gate_refuse_stderr=nonempty || echo LEG5 gate_refuse_stderr=FAIL
grep -q 'requires explicit confirmation' /tmp/rv5-gate.err \
  && echo LEG5 gate_refuse_marker=hit || echo LEG5 gate_refuse_marker=FAIL
[ "$(sha256sum "$DB" | awk '{print $1}')" = "$DB_SHA_BEFORE" ] \
  && echo LEG5 gate_zero_change=yes || echo LEG5 gate_zero_change=FAIL

# ---- ④ 执行(-anchor -confirm;数据目录属主身份,提升产物保持属主) ----
sudo -u naslo "$BIN" reset -anchor "$ANCHOR" -confirm > /tmp/rv5-reset.out 2> /tmp/rv5-reset.err
echo "LEG5 reset_rc=$?"
[ -s /tmp/rv5-reset.err ] && echo LEG5 reset_stderr=FAIL || echo LEG5 reset_stderr=empty
grep -qx 'nas-recovery reset: OK' /tmp/rv5-reset.out \
  && echo LEG5 reset_ok=verbatim || echo LEG5 reset_ok=FAIL
grep -q 'old world: schema=v' /tmp/rv5-reset.out \
  && echo LEG5 receipt_old_world=hit || echo LEG5 receipt_old_world=FAIL
grep -q 'BootstrapRequired\|控制面已退回从未首装' /tmp/rv5-reset.out \
  && echo LEG5 receipt_bootstrap_required=hit || echo LEG5 receipt_bootstrap_required=FAIL
ARTDIR="$(grep -F 'artifact-dir:' /tmp/rv5-reset.out | awk '{print $NF}')"
echo "LEG5 artifact_dir=$ARTDIR"

# ---- ⑤ 写后必观察:外部世界零触碰 + 旧世界产物逐字节可指认 ----
[ "$(sha256sum /etc/fstab)" = "$FSTAB_SHA_BEFORE" ] \
  && echo LEG5 fstab_untouched=yes || echo LEG5 fstab_untouched=FAIL
findmnt -n -o SOURCE "$KEEP_MNT" | grep -q "$KEEP_DEV" \
  && echo LEG5 mount_still=yes || echo LEG5 mount_still=FAIL
[ "$(sha256sum "$KEEP_FILE" | awk '{print $1}')" = "$KEEP_SHA" ] \
  && echo LEG5 file_untouched=yes || echo LEG5 file_untouched=FAIL
[ "$(blkid -s UUID -o value "$KEEP_DEV")" = "$KEEP_UUID" ] \
  && echo LEG5 disk_fs_identity_untouched=yes || echo LEG5 disk_fs_identity_untouched=FAIL
[ ! -e "$DB" ] && echo LEG5 live_db_absent=yes || echo LEG5 live_db_absent=FAIL
if [ -d "$ARTDIR" ] && [ -f "$ARTDIR/naslo.db" ]; then
  echo LEG5 artifact_dir_present=yes
  [ "$(sha256sum "$ARTDIR/naslo.db" | awk '{print $1}')" = "$DB_SHA_BEFORE" ] \
    && echo LEG5 artifact_db_byte_identical=yes || echo LEG5 artifact_db_byte_identical=FAIL
  ls "$ARTDIR" | sed 's/^/LEG5 artifact-member: /'
else
  echo LEG5 artifact_dir_present=FAIL
fi
sudo -u naslo "$BIN" check 2>/dev/null | grep -q '^  control-db: absent' \
  && echo LEG5 check_control_db_absent=verbatim || echo LEG5 check_control_db_absent=FAIL

# ---- ⑥ contentd 重启:新 bootstrap 铸造,首装向导重新开始 ----
systemctl start contentd.service
code=FAIL
for _ in $(seq 1 20); do
  code="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/healthz" 2>/dev/null)"
  [ "$code" = "200" ] && break
  sleep 1
done
echo "LEG5 restart_healthz=$code"
TOK="$(jq -r '[.principals[] | select((.bootstrapClaimed // false) | not)][0].token' "$DATA/principals.json")"
if printf '%s' "$TOK" | grep -qE '^[0-9a-f]{64}$'; then
  echo LEG5 new_token_minted=yes
else
  echo LEG5 new_token_minted=FAIL
fi
code="$(curl -s -o /tmp/rv5-boot.json -w '%{http_code}' -c /tmp/rv5-cookie.jar \
  -H 'Content-Type: application/json' \
  -d "{\"token\":\"$TOK\",\"password\":\"$PASS\"}" "$BASE/api/v1/setup/bootstrap")"
echo "LEG5 bootstrap_code=$code"
grep -q 'FIRST_INSTALL' /tmp/rv5-boot.json \
  && echo LEG5 bootstrap_path=FIRST_INSTALL || echo LEG5 bootstrap_path=see-body
# 同 token 重放必须被拒(bootstrap 一次性;首用已认领)。
code="$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' \
  -d "{\"token\":\"$TOK\",\"password\":\"$PASS\"}" "$BASE/api/v1/setup/bootstrap")"
echo "LEG5 bootstrap_replay_refused_code=$code"
CSRF="$(awk '$6=="naslo_csrf"{print $7}' /tmp/rv5-cookie.jar)"
wiz_post() {
  curl -s -o /tmp/rv5-step.json -w '%{http_code}' -b /tmp/rv5-cookie.jar \
    -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d "$2" "$BASE$1"
}
echo "LEG5 nas_code=$(wiz_post /api/v1/setup/nas '{"name":"recovery-vertical-reset"}')"
echo "LEG5 timezone_code=$(wiz_post /api/v1/setup/timezone '{"timezone":"UTC"}')"
echo "LEG5 network_skip_code=$(wiz_post /api/v1/setup/network '{"skip":true}')"
echo "LEG5 storage_skip_code=$(wiz_post /api/v1/setup/storage '{"skip":true}')"
echo "LEG5 complete_code=$(wiz_post /api/v1/setup/complete '{}')"
curl -s -b /tmp/rv5-cookie.jar "$BASE/api/v1/setup" > /tmp/rv5-setup.json
grep -q '"completed":true' /tmp/rv5-setup.json \
  && echo LEG5 wizard_completed=yes || echo LEG5 wizard_completed=FAIL
echo LEG5 done
LEG5_EOF

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"

run_logged() { # run_logged <远端命令…> — 逐字 tee 进证据日志,返回远端退出码
  local cmd="$1"
  set +e
  ./vm exec "$node" "$cmd" 2>&1 | tee -a "$log"
  local rc="${PIPESTATUS[0]}"
  set -e
  echo "remote-rc=$rc" | tee -a "$log"
  return "$rc"
}

# 场景自身重入安全:清掉上轮可能残留的远端包(否则 scp -r 会嵌套拷进去)。
./vm exec "$node" "rm -rf /tmp/naslo-install-pkg /tmp/naslo-protection.test \
  /tmp/naslo-recovery-leg0.sh /tmp/naslo-recovery-leg2.sh /tmp/naslo-recovery-leg4.sh \
  /tmp/naslo-recovery-src /tmp/naslo-recovery-src.sha256.before /tmp/naslo-recovery-src.sha256.after \
  /tmp/rv-* /tmp/naslo-recovery-audit-count" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" -r "$pkg" "$remote:/tmp/naslo-install-pkg"
scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-protection.test" "$remote:/tmp/naslo-protection.test"
for l in 0 2 4 5; do
  scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-recovery-leg$l.sh" "$remote:/tmp/naslo-recovery-leg$l.sh"
done

verdict=PASS

echo "-- 前置:安装(与 so9.3 install 场景同口径,幂等) --"
run_logged "sudo bash /tmp/naslo-install-pkg/install.sh --bin-dir /tmp/naslo-install-pkg/bin" || true
if ! grep -q '^== INSTALL OK ==$' "$log"; then
  echo "== PRECONDITION FAILED: install.sh 未交付 INSTALL OK(逐字日志见上)=="
  echo "log: $log"
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi

echo "-- 前置:恢复链工具在册(age + sqlite3;缺则 apt 安装,逐字在案) --"
run_logged 'command -v age >/dev/null 2>&1 && command -v sqlite3 >/dev/null 2>&1 || { sudo apt-get update -qq && sudo apt-get install -y age sqlite3; }; echo "LEGSETUP age=$(command -v age || echo MISSING)"; echo "LEGSETUP sqlite3=$(command -v sqlite3 || echo MISSING)"; age --version 2>/dev/null || true; sqlite3 --version || true' || true
setup_ok=1
grep -Eq '^LEGSETUP age=/' "$log" || { echo "  前置 age 不在册(节点需可出网或后续 golden 纳入)"; setup_ok=0; }
grep -Eq '^LEGSETUP sqlite3=/' "$log" || { echo "  前置 sqlite3 不在册"; setup_ok=0; }
if [ "$setup_ok" -eq 0 ]; then
  echo "== PRECONDITION FAILED: 恢复链工具不在册(逐字日志见上)=="
  echo "log: $log"
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi

echo "-- 腿1 nas-recovery:oneshot、结构性不可 enable、start 的诚实 failed --"
run_logged 'systemctl show -p Type nas-recovery.service; systemctl is-enabled nas-recovery.service || true' || true
run_logged 'U=/etc/systemd/system/nas-recovery.service; B=$(sha256sum "$U"); sudo systemctl enable nas-recovery.service; echo LEG1 enable_rc=$?; W=$(find /etc/systemd/system -type l -name nas-recovery.service 2>/dev/null | head -1); [ -n "$W" ] && echo "LEG1 enable_wants_symlink=present($W)" || echo LEG1 enable_wants_symlink=absent; A=$(sha256sum "$U"); [ "$A" = "$B" ] && echo LEG1 unit_sha_unchanged=yes || echo LEG1 unit_sha_unchanged=FAIL' || true
run_logged 'sudo systemctl start nas-recovery.service; echo LEG1 start_rc=$?; systemctl show nas-recovery.service -p Result -p ExecMainStatus; systemctl is-enabled nas-recovery.service || true; sudo journalctl -u nas-recovery.service --no-pager -n 10' || true
run_logged 'sudo /usr/local/bin/nas-recovery check; sudo systemctl reset-failed nas-recovery.service 2>/dev/null || true' || true

leg1_patterns=(
  '^LEG1 enable_wants_symlink=absent$'
  '^LEG1 unit_sha_unchanged=yes$'
  '^LEG1 start_rc=[1-9]'
  '^Type=oneshot$'
  '^Result=exit-code$'
  '^ExecMainStatus=1$'
  '缺少子命令'
  '结构性不可 enable'
  '^  bin contentd: present'
  '^  bin nas-recovery: present'
)
leg1_fail=0
for p in "${leg1_patterns[@]}"; do
  grep -Eq -- "$p" "$log" || { echo "    缺证据: $p"; leg1_fail=1; }
done
static_count="$(grep -cx 'static' "$log" || true)"
if [ "${static_count:-0}" -ge 2 ]; then
  echo "    is-enabled=static 在案 ×$static_count(enable 拒绝前后各一次)"
else
  echo "    缺证据: is-enabled=static(应 enable 拒绝前后各一次)"; leg1_fail=1
fi
if [ "$leg1_fail" -eq 0 ]; then
  echo "  腿1 oneshot+结构性不可 enable(无 wants 链接且单元 sha 不变;start→failed 诚实): PASS"
else
  echo "  腿1 oneshot+结构性不可 enable: FAIL"; verdict=FAIL
fi

echo "-- 前置:首装向导完成+旧会话标本+真实 DB 写探针 --"
run_logged "sudo bash /tmp/naslo-recovery-leg0.sh '$test_pass'" || true
leg0_patterns=(
  '^LEG0 healthz=ok$'
  '^LEG0 token_shape_ok=yes$'
  '^LEG0 bootstrap_code=200$'
  '^LEG0 bootstrap_path=FIRST_INSTALL$'
  '^LEG0 nas_code=200$'
  '^LEG0 timezone_code=200$'
  '^LEG0 network_skip_code=200$'
  '^LEG0 storage_skip_code=200$'
  '^LEG0 complete_code=200$'
  '^LEG0 wizard_completed=yes$'
  '^LEG0 login_code=200$'
  '^LEG0 probe_code=401$'
  '^LEG0 live_wal_trio=present$'
  '^LEG0 audit_rows_written=yes'
)
leg0_fail=0
for p in "${leg0_patterns[@]}"; do
  grep -Eq -- "$p" "$log" || { echo "    缺证据: $p"; leg0_fail=1; }
done
probe_count="$(grep -cx 'LEG0 probe_code=401' "$log" || true)"
if [ "${probe_count:-0}" -ge 2 ]; then
  echo "    失败登录探针 401 在案 ×$probe_count"
else
  echo "    缺证据: 失败登录探针 401(应 ×2)"; leg0_fail=1
fi
if [ "$leg0_fail" -eq 0 ]; then
  echo "  前置 向导/会话/写探针(逐字在案): OK"
else
  echo "  前置 向导/会话/写探针: FAIL"; verdict=FAIL
fi

echo "-- 腿2 活库在写→停服→离线恢复(Offline Backup+WAL 三件套+安全腿) --"
run_logged "sudo bash /tmp/naslo-recovery-leg2.sh" || true
leg2_patterns=(
  '^LEG2 snapshot_rc=0$'
  '^LEG2 snapshot_integrity=ok$'
  '^LEG2 incarnation_match=yes$'
  '^LEG2 snapshot_audit_count_match=yes$'
  '^LEG2 age_encrypt_rc=0$'
  '^LEG2 ciphertext_header=age-v1$'
  '^LEG2 source_manifest=yes$'
  '^LEG2 preview_rc=0$'
  '^LEG2 preview_stderr=empty$'
  '^LEG2 anchor_crosscheck=match$'
  '^LEG2 preview_sessions_active=yes$'
  '^LEG2 gate_refuse_rc=[1-9]'
  '^LEG2 gate_refuse_stderr=nonempty$'
  '^LEG2 gate_refuse_stdout=empty$'
  '^LEG2 gate_refuse_marker=hit$'
  '^LEG2 gate_zero_change=yes$'
  '^LEG2 livehold_refuse_rc=[1-9]'
  '^LEG2 livehold_refuse_marker=hit$'
  '^LEG2 livehold_zero_change=yes$'
  '^LEG2 anchor_refuse_rc=[1-9]'
  '^LEG2 anchor_refuse_marker=hit$'
  '^LEG2 anchor_zero_change=yes$'
  '^LEG2 divergence_probe_code=401$'
  '^LEG2 divergence_write_observed=yes'
  '^LEG2 sessions_live=yes$'
  '^LEG2 freeze_rc=0$'
  '^LEG2 kill_rc=0$'
  '^LEG2 crash_trio=present$'
  '^LEG2 restore_rc=0$'
  '^LEG2 restore_stderr=empty$'
  '^LEG2 restore_ok=verbatim$'
  '^LEG2 receipt_revoked=hit$'
  '^LEG2 receipt_artifact=hit$'
  '^LEG2 artifact_main_present=yes$'
  '^LEG2 artifact_world_audit=kill-time-world$'
  '^LEG2 artifact_sessions_preserved=yes$'
  '^LEG2 artifact_integrity_ok=yes$'
  '^LEG2 artifact_sidecars_checkpointed=yes$'
  '^LEG2 live_sidecars=absent$'
  '^LEG2 sessions_live_gone=yes$'
  '^LEG2 artifact_sessions_preserved=yes$'
  '^LEG2 marker_consumed=yes$'
  '^LEG2 restored_incarnation=match$'
  '^LEG2 restored_audit_count=snapshot-world'
  '^LEG2 restored_integrity=ok$'
  '^LEG2 source_dir_untouched=yes$'
)
leg2_fail=0
for p in "${leg2_patterns[@]}"; do
  grep -Eq -- "$p" "$log" || { echo "    缺证据: $p"; leg2_fail=1; }
done
if [ "$leg2_fail" -eq 0 ]; then
  echo "  腿2 停服→替库(制品按内容世界对照/墓碑逐字节/marker 消费/恢复世界=快照世界/源目录零破坏): PASS"
else
  echo "  腿2 停服→离线恢复: FAIL"; verdict=FAIL
fi

echo "-- 腿3 age 在册宿主端到端加密竖切(真 age 全链:导出→错 key 拒→预览→确认导入) --"
echo "-- run: <protection.test> -test.run TestConfigTransferAgeVertical -test.v --"
leg3_rc=0
# run_logged 返回远端退出码(函数返回后 PIPESTATUS 已不可靠,用 $? 接)。
run_logged "/tmp/naslo-protection.test -test.run '^TestConfigTransferAgeVertical\$' -test.v -test.timeout 300s" || leg3_rc=$?
if grep -qF -- '--- PASS: TestConfigTransferAgeVertical' "$log" && [ "$leg3_rc" -eq 0 ]; then
  echo "  腿3 age 端到端竖切(--- PASS 逐字在案,rc=0): PASS"
else
  echo "  腿3 age 端到端竖切: FAIL"; verdict=FAIL
fi

echo "-- 腿4 恢复后 systemctl start contentd(旧会话失效、登录/向导面重新引导) --"
run_logged "sudo bash /tmp/naslo-recovery-leg4.sh '$test_pass'" || true
leg4_patterns=(
  '^LEG4 start_rc=0$'
  '^LEG4 healthz_code=200$'
  '^LEG4 contentd_active=active$'
  '^LEG4 old_session_status_code=401$'
  '^LEG4 old_session_refusal=hit$'
  '^LEG4 relogin_code=200$'
  '^LEG4 new_session_status_code=200$'
  '^LEG4 wizard_bootstrap=ESTABLISHED$'
  '^LEG4 wizard_completed=true$'
  '^LEG4 sessions_store_reborn=yes$'
)
leg4_fail=0
for p in "${leg4_patterns[@]}"; do
  grep -Eq -- "$p" "$log" || { echo "    缺证据: $p"; leg4_fail=1; }
done
if [ "$leg4_fail" -eq 0 ]; then
  echo "  腿4 重新引导(旧会话 401/重登录 200 且可用/向导面=恢复后世界/会话店重建): PASS"
else
  echo "  腿4 恢复后重新引导: FAIL"; verdict=FAIL
fi

echo "-- 腿5 配置重置(外部世界探针→preview 零写入→锚定确认→逐字节对照→首装向导) --"
run_logged "sudo bash /tmp/naslo-recovery-leg5.sh '$test_pass'" || true
leg5_patterns=(
  '^LEG5 keep_dev=/dev/'
  '^LEG5 keep_dev_is_data_disk=yes$'
  '^LEG5 data_disk_initially_blank=yes$'
  '^LEG5 mkfs_rc=0$'
  '^LEG5 mount_rc=0$'
  '^LEG5 baseline_mounted=yes$'
  '^LEG5 preview_rc=0$'
  '^LEG5 preview_stderr=empty$'
  '^LEG5 preview_lost_list=hit$'
  '^LEG5 preview_retained_fstab=hit$'
  '^LEG5 anchor_shape_ok=yes$'
  '^LEG5 preview_zero_write=yes$'
  '^LEG5 gate_refuse_rc=[1-9]'
  '^LEG5 gate_refuse_stderr=nonempty$'
  '^LEG5 gate_refuse_marker=hit$'
  '^LEG5 gate_zero_change=yes$'
  '^LEG5 reset_rc=0$'
  '^LEG5 reset_stderr=empty$'
  '^LEG5 reset_ok=verbatim$'
  '^LEG5 receipt_old_world=hit$'
  '^LEG5 receipt_bootstrap_required=hit$'
  '^LEG5 fstab_untouched=yes$'
  '^LEG5 mount_still=yes$'
  '^LEG5 file_untouched=yes$'
  '^LEG5 disk_fs_identity_untouched=yes$'
  '^LEG5 live_db_absent=yes$'
  '^LEG5 artifact_dir_present=yes$'
  '^LEG5 artifact_db_byte_identical=yes$'
  '^LEG5 check_control_db_absent=verbatim$'
  '^LEG5 restart_healthz=200$'
  '^LEG5 new_token_minted=yes$'
  '^LEG5 bootstrap_code=200$'
  '^LEG5 bootstrap_path=FIRST_INSTALL$'
  '^LEG5 bootstrap_replay_refused_code=[^2]'
  '^LEG5 nas_code=200$'
  '^LEG5 timezone_code=200$'
  '^LEG5 network_skip_code=200$'
  '^LEG5 storage_skip_code=200$'
  '^LEG5 complete_code=200$'
  '^LEG5 wizard_completed=yes$'
)
leg5_fail=0
for p in "${leg5_patterns[@]}"; do
  grep -Eq -- "$p" "$log" || { echo "    缺证据: $p"; leg5_fail=1; }
done
if [ "$leg5_fail" -eq 0 ]; then
  echo "  腿5 配置重置(fstab/挂载/数据盘逐字节未动,check 报 absent,重启走首装向导): PASS"
else
  echo "  腿5 配置重置: FAIL"; verdict=FAIL
fi

# 现场清理:安装件与腿脚本下节点(替库产物/墓碑/回滚产物/重置产物按设计
# 留在 /var/lib/naslo 可指认;回 golden 初始态用 `./vm reset system`,由执行
# 轮决定;leg5 造的外部 fstab 条目是操作员外部配置,本脚本不清理)。
./vm exec "$node" "rm -rf /tmp/naslo-install-pkg /tmp/naslo-protection.test \
  /tmp/naslo-recovery-leg0.sh /tmp/naslo-recovery-leg2.sh /tmp/naslo-recovery-leg4.sh \
  /tmp/naslo-recovery-leg5.sh" \
  2>/dev/null || true

echo "log: $log"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (5/5 legs, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

# 现场恢复:发现关机态则回归关机态(单 lab,礼貌让出)。
if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
