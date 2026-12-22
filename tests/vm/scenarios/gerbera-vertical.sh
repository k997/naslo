#!/usr/bin/env bash
# naslo-w0vk VM 真机腿:Gerbera(DLNA/UPnP 媒体服务)Provider 在 KVM 安装态
# 节点(nas-a 生产安装态)上的 plan_apply 全链竖切。缺口定性(票面 2026-10-10
# 用户裁决):S3 gateway 与 Gerbera 已有真实容器竖切测试(宿主 docker),真缺口
# 是安装态 VM 场景——本场景验收聚焦:安装后的生产装配、持久状态、服务重启后
# 的读回、审计真机落账。
#
# 腿清单(判词以节点回显逐字标记为准,宿主逐字 grep):
#   G0  证据轮开头:节点 identity(golden=nas-core + 指纹留档,收尾比对);
#       golden 网络栈事实钉定(节点无 docker——gerbera 生命周期管理面诚实
#       禁用的前提;49160/tcp 空闲)。
#   G1  生产安装:干净化(发现态为已安装则 uninstall --purge-data,公告)+
#       install.sh 一次成功(INSTALL OK 逐字)→ 服务 enabled/active +
#       healthz 200 + helper socket 落盘(写后必观察)。
#   G2  生产装配登记读回:provider_instances 恰一条 gerbera 行
#       (Confirmed/NASCreated/marker=受控 plan.json);受控目录 0700。
#   G3  普通用户管理写拒绝(零触碰):PUT plan 无授权 → 403
#       PERMISSION_DENIED;plan.json/config.xml 零落盘。
#   G5  plan_apply 真机结算(文件面三态):PUT plan → 200 state=applied +
#       restartPending=true(后端无热加载,诚实保留)+ planDigest 非空
#       (config 代际 digest 锚在回执观察的 renderedConfig.expectedDigest
#       ——回执顶层不带 configDigest 字段,真机 2026-10-12 钉定);回执内嵌
#       观察 plan/config Valid、renderedPlan/renderedConfig Match、文件面
#       折叠 Available。
#   G6  落盘与审计读回(root 视角):plan.json 携带 managed 标记且 instance
#       == 登记 UID;config.xml 携带友好名与声明端口;审计行恰一条
#       sharing.gerbera.plan_apply:result=OK、config_state=applied、
#       restart_pending=true、prior_plan_digest=none(首落盘)、plan_digest/
#       config_digest 与回执逐字一致、actor==会话主体(节点 SQLite 读取,
#       只取非敏感词,不含任何凭据)。
#   G7  观察端点真机结算:GET observation → planPersisted=true、
#       renderedPlan/renderedConfig digest 与回执一致(gerbera 观察视图不带
#       顶层 planDigest 字段——digest 锚在 renderedPlan.expectedDigest,真机
#       2026-10-12 钉定);真机事实:face=NotServed(声明端口连接拒绝,确证
#       负)、container present=false running=false(节点无 docker,容器轴缺
#       席)、availability=Unavailable(不可用确证,不冒充健康);占用轴在场。
#   G8  deploy 诚实拒绝两臂:普通用户角色 → 403 PERMISSION_DENIED
#       (角色门先于触碰);NAS Admin → 503 CONTAINER_RUNTIME_UNAVAILABLE
#       (真机钉定 2026-10-12 nas-a:docker 缺席时引擎探测腿先于命令类面回答
#       ——生命周期管理面诚实禁用,typed 拒绝);plan 字节零触碰(两次拒绝
#       前后 sha 逐字)。
#   G9  服务重启读回:systemctl restart nasd nas-helper → healthz → 登记行
#       同 UID 且 identity_state=Confirmed(持久身份连续);观察双 digest 与
#       G5/G6 逐字一致(落盘代际幸存);审计行仍在(恰好一条)。
#   G10 清场与复位:uninstall.sh --purge-data(UNINSTALL CLEAN + 残留 0)→
#       节点回到裸机;golden 指纹与 G0 逐字一致。
#
# 凭证纪律:管理员口令节点侧生成(openssl/urandom),只落节点 root-only 临时
# 文件,不进对话、不进日志、不进 git;节点 SQLite 审计读取只选非敏感词
# (状态词/digest/UID),不触碰凭据列。场景产物(逐字日志/identity 快照/
# HEAD 快照指纹)归档 tests/vm/build/(永不入 git)。
#
# 红线:本场景不调用 reset*/crash/world restore/FORCE=1 image-build;不改
# 节点网络配置;不动 golden。对节点的状态变更(公告):卸载并重装 naslo
# 产品(含 --purge-data 清掉发现态的旧安装数据)、apt 安装 sqlite3(节点出
# 网,upgrade-vertical 同先例)、systemd 服务重启;结束时节点复位为裸机。
# lab 电源态照 smb-vertical 先例——发现关机则本场景 own up/down 周期,发现
# 运行中则退出时不改电源态。
#
# 跨检出运行(单 lab 绑定主检出,同 network-paired 先例):lab 属于持有它的
# tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
#
# 用法:tests/vm/scenarios/gerbera-vertical.sh [nas-a]
set -euo pipefail

# ── naslo-mht4 阶段 2 语义注记(不粉饰)────────────────────────────
# │ 场景: gerbera-vertical.sh — Gerbera(DLNA)Provider 安装态 plan_apply 全链竖切(naslo-w0vk)
# │
# │ 被测面(Gerbera plan_apply 生产装配、provider_instances 登记读回、审计落账)在两进程形态无生产归属:cmd/nasd/gerberawiring.go 随 c42332e 退役,nas-manager 六协议裁决(naslo-lxg8)把 Gerbera 定为「继续诚实缺席(媒体库/扫描语义归内容域)」
# │ providers/gerbera 的容器竖切(宿主 docker)仍在库;安装态真机腿待协议归属重新裁决后重设计——语义级问题,留注记不粉饰
# │ 处置:静态注记 + 拒绝执行(exit 2)。bash -n 通过;实跑待语义级重设计
# │   落地后解除本守卫(本守卫即登记面,不是静默跳过)。
# └─ GERBERA 六协议缺席裁决 naslo-lxg8;装配宿主退役 c42332e naslo-mht4
echo "SKIP(naslo-mht4 阶段 2): gerbera-vertical.sh — 两进程形态下被测面无生产归属,详见脚本头语义注记"
echo "  证据: GERBERA 六协议缺席裁决 naslo-lxg8;装配宿主退役 c42332e naslo-mht4"
exit 2


here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/gerbera-vertical-$ts"
log="$vm_dir/build/gerbera-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario gerbera-vertical (naslo-w0vk VM 真机腿), node: $node, ts: $ts =="
echo "vm_dir: $vm_dir"
echo "src repo: $repo (HEAD $(git -C "$repo" rev-parse --short HEAD))"

for t in go ssh scp jq sha256sum; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done
[ -d "$vm_dir/runtime" ] && [ -f "$vm_dir/keys/nas-lab" ] \
  || { echo "lab 目录不完整($vm_dir 缺 runtime/keys)——单 lab 绑定主检出,请以 NASLO_VM_DIR=主检出/tests/vm NASLO_SCENARIO_SRC_REPO=本worktree 运行,停"; exit 2; }

# ── G0 证据轮开头:identity + golden/真机事实钉定 ─────────────────────────
was_down=0
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi
if [ "$was_down" -eq 1 ]; then
  ./vm up || { echo "./vm up 被拒(内存预飞/golden 缺失等)— 不绕过,停"; exit 2; }
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- G0 node identity(证据轮开头,golden 指纹留档收尾比对)--"
./vm identity "$node" | tee "$build/identity-start.txt"
grep -q '^golden=nas-core$' "$build/identity-start.txt" || { echo "G0 FAIL: 节点 golden 不是 nas-core,停(不 FORCE 重建)"; exit 2; }
grep -q '^golden_fp=.\+' "$build/identity-start.txt" || { echo "G0 FAIL: golden 指纹缺席,停"; exit 2; }

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
r() { ./vm exec "$node" "$@"; }

GERBERA_PORT=49160
GERBERA_NAME=naslo-vm-leg
GERBERA_IMAGE='gerbera/gerbera@sha256:ae15b8ee665d929405c0e634064ad371c3884840a909e5bac96517848ababc32' # doc.go 钉值同源

echo "-- G0 真机事实钉定(docker 缺席=生命周期诚实禁用前提;端口空闲)--"
if r 'command -v docker >/dev/null 2>&1 || command -v dockerd >/dev/null 2>&1'; then
  echo "G0 FAIL: 节点已有 docker — 生命周期诚实禁用腿的前提不成立,停(如实报告,不拆前提)"; exit 2
fi
echo "G0 docker_absent=yes"
r "ss -ltn | grep -q ':${GERBERA_PORT} ' && exit 1 || echo 'G0 port_free=${GERBERA_PORT}'" \
  || { echo "G0 FAIL: 节点 ${GERBERA_PORT} 端口被占,停"; exit 2; }

# ── 构建:worktree HEAD 快照 → 静态三程序(deploy.sh/install.sh 同口径)────
echo "build: git archive HEAD 快照交叉编译三程序(CGO_ENABLED=0 -trimpath)"
snapshot="$build/src-head"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
for t in nasd nas-helper nas-recovery; do
  ( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
      go build -trimpath -buildvcs=false -o "$build/$t" "./cmd/$t" ) \
    || { echo "build: $t 编译失败,停"; exit 2; }
done
( cd "$repo" && git archive HEAD | tar -tf - >/dev/null ) || true
echo "-- 产物指纹(取证)--"
sha256sum "$build"/nasd "$build"/nas-helper "$build"/nas-recovery

# ── 安装件打包 + 节点腿脚本(内容不进日志;日志只收它打印的逐字标记)────────
pkg="$build/naslo-install-pkg"
rm -rf "$pkg"
mkdir -p "$pkg/systemd" "$pkg/bin"
cp -f "$snapshot/scripts/install.sh" "$snapshot/scripts/uninstall.sh" "$pkg/"
cp -f "$snapshot/scripts/systemd/"*.service "$pkg/systemd/"
for t in nasd nas-helper nas-recovery; do cp -f "$build/$t" "$pkg/bin/$t"; done

cat > "$build/gerbera-leg1.sh" <<'LEG1_EOF'
#!/usr/bin/env bash
# naslo-w0vk gerbera-vertical 节点腿1(root):G2 装配登记读回 → G3 未授权拒
# → G4 影响面+授权 → G5 plan_apply → G6 落盘/审计读回 → G7 观察 → G8 deploy
# 诚实拒绝。判词以逐字标记行输出;凭据永不打印。用法:leg1.sh <port> <name> <image>
set -u
PORT="${1:?usage: leg1.sh <port> <friendly-name> <image>}"
FNAME="${2:?}"
IMAGE="${3:?}"
BASE=http://127.0.0.1:8090
DATA=/var/lib/naslo
DB="$DATA/naslo.db"
STATE=/tmp/naslo-gerbera-leg
JAR="$STATE/admin.jar"
PLAN="$DATA/gerbera/plan.json"
CFG="$DATA/gerbera/config/config.xml"
umask 077
mkdir -p "$STATE"

sq() { sqlite3 -cmd '.timeout 3000' "$DB" "$1"; }

for _ in $(seq 1 30); do curl -sf "$BASE/healthz" >/dev/null 2>&1 && break; sleep 1; done
curl -sf "$BASE/healthz" >/dev/null 2>&1 || { echo "GL healthz=FAIL"; exit 3; }
echo "GL healthz=ok"

if ! command -v sqlite3 >/dev/null 2>&1; then
  apt-get install -y sqlite3 >/dev/null 2>&1 \
    || { apt-get update -qq >/dev/null 2>&1 && apt-get install -y sqlite3 >/dev/null 2>&1; } \
    || { echo "GL sqlite3=FAIL(apt 不可用)"; exit 3; }
fi
echo "GL sqlite3=$(command -v sqlite3)"

# setup:bootstrap token 未认领则以场景自生成口令认领(口令只落 root-only
# 文件);已认领(本场景重入)则用存量口令登录。
PASS="$(cat "$STATE/admin.pw" 2>/dev/null || true)"
TOK="$(jq -r '[.principals[] | select((.bootstrapClaimed // false) | not)][0].token // empty' "$DATA/principals.json")"
if [ -n "$TOK" ]; then
  PASS="$(tr -dc 'A-Za-z0-9' < /dev/urandom | head -c 24)"
  printf '%s' "$PASS" > "$STATE/admin.pw"
  code="$(curl -s -o "$STATE/boot.json" -w '%{http_code}' -c "$JAR" -H 'Content-Type: application/json' \
    -d "{\"token\":\"$TOK\",\"password\":\"$PASS\"}" "$BASE/api/v1/setup/bootstrap")"
  echo "G2 bootstrap_code=$code"
  [ "$code" = "200" ] || { echo "GL bootstrap=FAIL"; exit 3; }
  CSRF="$(awk '$6=="naslo_csrf"{print $7}' "$JAR")"
  wiz() { curl -s -o "$STATE/step.json" -w '%{http_code}' -b "$JAR" -H "X-CSRF-Token: $CSRF" \
    -H 'Content-Type: application/json' -d "$2" "$BASE$1"; }
  echo "G2 nas_code=$(wiz /api/v1/setup/nas "{\"name\":\"gerbera-vertical\"}")"
  echo "G2 timezone_code=$(wiz /api/v1/setup/timezone '{"timezone":"UTC"}')"
  echo "G2 network_skip_code=$(wiz /api/v1/setup/network '{"skip":true}')"
  echo "G2 storage_skip_code=$(wiz /api/v1/setup/storage '{"skip":true}')"
  echo "G2 complete_code=$(wiz /api/v1/setup/complete '{}')"
  curl -s -b "$JAR" "$BASE/api/v1/setup" > "$STATE/setup.json"
  grep -q '"completed":true' "$STATE/setup.json" \
    && echo "G2 wizard_completed=yes" || echo "G2 wizard_completed=FAIL"
else
  [ -n "$PASS" ] || { echo "GL reentry=FAIL(bootstrap 已认领且无存量口令)"; exit 3; }
  echo "G2 bootstrap_code=skipped(claimed)"
fi
code="$(curl -s -o "$STATE/login.json" -w '%{http_code}' -c "$JAR" -H 'Content-Type: application/json' \
  -d "{\"loginName\":\"admin\",\"password\":\"$PASS\"}" "$BASE/api/v1/login")"
echo "G2 login_code=$code"
[ "$code" = "200" ] || { echo "GL login=FAIL"; exit 3; }
CSRF="$(awk '$6=="naslo_csrf"{print $7}' "$JAR")"
api() { # api <METHOD> <path> <bodyfile|- > → http code;响应体落 $STATE/resp.json
  local m="$1" p="$2" bf="$3"
  local args=(-s -o "$STATE/resp.json" -w '%{http_code}' -b "$JAR" -H "X-CSRF-Token: $CSRF"
              -H 'Content-Type: application/json' -X "$m")
  [ "$bf" = "-" ] || args+=(--data-binary @"$bf")
  curl "${args[@]}" "$BASE$p"
}

# G2 生产装配登记读回(SQLite;只读)
n="$(sq "SELECT COUNT(*) FROM provider_instances WHERE provider='gerbera'")"
echo "G2 reg_count=$n"
[ "$n" = "1" ] || { echo "GL reg=FAIL(want exactly one gerbera row)"; exit 3; }
UID_GER="$(sq "SELECT id FROM provider_instances WHERE provider='gerbera'")"
IFS='|' read -r st cr mk <<ROWEOF
$(sq "SELECT identity_state, creation, creation_marker FROM provider_instances WHERE provider='gerbera'")
ROWEOF
echo "G2 uid=$UID_GER"
echo "G2 reg_identity=$st"
echo "G2 reg_creation=$cr"
echo "G2 reg_marker=$mk"
echo "G2 dir_mode=$(stat -c '%a' "$DATA/gerbera")"

# G3 普通用户管理写拒绝(零触碰)
printf '{"expectedPlanDigest":"","friendlyName":"%s","port":%s,"image":"%s","sources":[]}' \
  "$FNAME" "$PORT" "$IMAGE" > "$STATE/plan1.json"
TEST_ACTOR="$(sq "SELECT principal_uid FROM sessions ORDER BY issued_at DESC LIMIT 1")"
test_role() {
  sq "UPDATE principal_roles SET role='$1' WHERE principal_id='$TEST_ACTOR'"
  observed="$(sq "SELECT role FROM principal_roles WHERE principal_id='$TEST_ACTOR'")"
  [ "$observed" = "$1" ] || { echo "role read-back failed"; exit 3; }
}

test_role USER
code="$(api PUT "/api/v1/sharing/gerbera/instances/$UID_GER/plan" "$STATE/plan1.json")"
test_role ADMIN
echo "G3 put_code=$code"
echo "G3 err_code=$(jq -r '.error.code // empty' "$STATE/resp.json")"
if [ ! -e "$PLAN" ] && [ ! -e "$CFG" ]; then echo "G3 zero_touch=yes"; else echo "G3 zero_touch=FAIL"; fi

code="$(api GET "/api/v1/sharing/instances/$UID_GER/impact?action=config.apply" -)"
echo "G4 impact_code=$code"
echo "G4 affected_count=$(jq -r '.affected|length' "$STATE/resp.json")"
jq -e '.affected|length > 0' "$STATE/resp.json" >/dev/null && echo "G4 affected=yes"
echo "G4 scope_store=$(sq "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='instance_scope_grants'")"

# G5 plan_apply 真机结算(文件面三态)
code="$(api PUT "/api/v1/sharing/gerbera/instances/$UID_GER/plan" "$STATE/plan1.json")"
echo "G5 put_code=$code"
echo "G5 state=$(jq -r '.state // empty' "$STATE/resp.json")"
echo "G5 restart_pending=$(jq -r '.restartPending // empty' "$STATE/resp.json")"
echo "G5 plan_digest=$(jq -r '.planDigest // empty' "$STATE/resp.json")"
echo "G5 config_digest=$(jq -r '.observation.renderedConfig.expectedDigest // empty' "$STATE/resp.json")"
echo "G5 obs_plan=$(jq -r '.observation.plan.outcome // empty' "$STATE/resp.json")"
echo "G5 obs_config=$(jq -r '.observation.config.outcome // empty' "$STATE/resp.json")"
echo "G5 obs_rendered_plan=$(jq -r '.observation.renderedPlan.outcome // empty' "$STATE/resp.json")"
echo "G5 obs_rendered_config=$(jq -r '.observation.renderedConfig.outcome // empty' "$STATE/resp.json")"
echo "G5 obs_availability=$(jq -r '.observation.availability // empty' "$STATE/resp.json")"
cp -f "$STATE/resp.json" "$STATE/receipt1.json"

# G6 落盘与审计读回(root 视角;只取非敏感词)
echo "G6 plan_marker_uid=$(jq -r '.naslo.instance // empty' "$PLAN")"
grep -q "$FNAME" "$CFG" && echo "G6 config_has_name=yes" || echo "G6 config_has_name=FAIL"
grep -q "<port>$PORT</port>" "$CFG" && echo "G6 config_has_port=yes" || echo "G6 config_has_port=FAIL"
echo "G6 plan_sha=$(sha256sum "$PLAN" | awk '{print $1}')"
echo "G6 config_sha=$(sha256sum "$CFG" | awk '{print $1}')"
ROW="$(sq "SELECT COALESCE(actor_id,'')||'|'||result||'|'|| \
  json_extract(details_json,'\$.config_state')||'|'|| \
  json_extract(details_json,'\$.restart_pending')||'|'|| \
  json_extract(details_json,'\$.prior_plan_digest')||'|'|| \
  json_extract(details_json,'\$.plan_digest')||'|'|| \
  json_extract(details_json,'\$.config_digest') \
  FROM audit_events WHERE action='sharing.gerbera.plan_apply'")"
echo "G6 audit_rows=$(printf '%s\n' "$ROW" | grep -c .)"
IFS='|' read -r a_actor a_result a_cfg a_rp a_prior a_pdig a_cdig <<ROWEOF
$ROW
ROWEOF
echo "G6 audit_result=$a_result"
echo "G6 audit_config_state=$a_cfg"
[ "$a_rp" = "1" ] && a_rp=true   # sqlite json_extract 把 JSON true 折叠成整数 1
echo "G6 audit_restart_pending=$a_rp"
echo "G6 audit_prior_plan=$a_prior"
SESS="$(sq "SELECT principal_uid FROM sessions ORDER BY issued_at DESC LIMIT 1")"
[ "$a_actor" = "$SESS" ] && echo "G6 audit_actor_match=yes" || echo "G6 audit_actor_match=FAIL"
PD="$(jq -r '.planDigest' "$STATE/receipt1.json")"
CD="$(jq -r '.observation.renderedConfig.expectedDigest // empty' "$STATE/receipt1.json")"
[ "$a_pdig" = "$PD" ] && echo "G6 audit_plan_digest_match=yes" || echo "G6 audit_plan_digest_match=FAIL"
[ "$a_cdig" = "$CD" ] && echo "G6 audit_config_digest_match=yes" || echo "G6 audit_config_digest_match=FAIL"

# G7 观察端点真机结算
code="$(api GET "/api/v1/sharing/gerbera/instances/$UID_GER/observation" -)"
echo "G7 obs_code=$code"
echo "G7 obs_persisted=$(jq -r '.planPersisted // empty' "$STATE/resp.json")"
[ "$(jq -r '.renderedPlan.expectedDigest // empty' "$STATE/resp.json")" = "$PD" ] \
  && echo "G7 obs_rendered_digest_match=yes" || echo "G7 obs_rendered_digest_match=FAIL"
echo "G7 face=$(jq -r '.face.outcome // empty' "$STATE/resp.json")"
echo "G7 container_present=$(jq -r '.container.present' "$STATE/resp.json")"
echo "G7 container_running=$(jq -r '.container.running' "$STATE/resp.json")"
echo "G7 availability=$(jq -r '.availability // empty' "$STATE/resp.json")"
jq -e '.occupancy != null' "$STATE/resp.json" >/dev/null \
  && echo "G7 occupancy_present=yes" || echo "G7 occupancy_present=FAIL"

# G8 deploy 诚实拒绝两臂(拒绝不改 plan 字节)
S0PLAN="$(sha256sum "$PLAN" | awk '{print $1}')"
echo '{}' > "$STATE/empty.json"
test_role USER
code="$(api POST "/api/v1/sharing/gerbera/instances/$UID_GER/deploy" -)"
test_role ADMIN
echo "G8 deploy_a_code=$code"
echo "G8 deploy_a_word=$(jq -r '.error.code // empty' "$STATE/resp.json")"
code="$(api POST "/api/v1/sharing/gerbera/instances/$UID_GER/deploy" -)"
echo "G8 deploy_b_code=$code"
echo "G8 deploy_b_word=$(jq -r '.error.code // empty' "$STATE/resp.json")"
[ "$(sha256sum "$PLAN" | awk '{print $1}')" = "$S0PLAN" ] \
  && echo "G8 plan_untouched=yes" || echo "G8 plan_untouched=FAIL"
exit 0
LEG1_EOF

cat > "$build/gerbera-leg2.sh" <<'LEG2_EOF'
#!/usr/bin/env bash
# naslo-w0vk gerbera-vertical 节点腿2(root,宿主重启 nasd/nas-helper 后运行):
# G9 服务重启读回(登记身份连续 + 落盘代际幸存 + 审计仍在)。
set -u
BASE=http://127.0.0.1:8090
DATA=/var/lib/naslo
DB="$DATA/naslo.db"
STATE=/tmp/naslo-gerbera-leg
JAR="$STATE/admin.jar"
PLAN="$DATA/gerbera/plan.json"
CFG="$DATA/gerbera/config/config.xml"
umask 077

sq() { sqlite3 -cmd '.timeout 3000' "$DB" "$1"; }

for _ in $(seq 1 40); do curl -sf "$BASE/healthz" >/dev/null 2>&1 && break; sleep 1; done
curl -sf "$BASE/healthz" >/dev/null 2>&1 || { echo "GL2 healthz=FAIL"; exit 3; }
echo "GL2 healthz=ok"
PASS="$(cat "$STATE/admin.pw")"
code="$(curl -s -o "$STATE/login2.json" -w '%{http_code}' -c "$JAR" -H 'Content-Type: application/json' \
  -d "{\"loginName\":\"admin\",\"password\":\"$PASS\"}" "$BASE/api/v1/login")"
echo "G9 login_code=$code"
[ "$code" = "200" ] || { echo "GL2 login=FAIL"; exit 3; }
CSRF="$(awk '$6=="naslo_csrf"{print $7}' "$JAR")"

UID_GER="$(sq "SELECT id FROM provider_instances WHERE provider='gerbera'")"
IFS='|' read -r st mk <<ROWEOF
$(sq "SELECT identity_state, creation_marker FROM provider_instances WHERE provider='gerbera'")
ROWEOF
echo "G9 uid=$UID_GER"
echo "G9 reg_identity=$st"
[ "$(jq -r '.naslo.instance // empty' "$PLAN")" = "$UID_GER" ] \
  && echo "G9 marker_uid_match=yes" || echo "G9 marker_uid_match=FAIL"
[ "$mk" = "$PLAN" ] && echo "G9 marker_path_match=yes" || echo "G9 marker_path_match=FAIL"

curl -s -o "$STATE/obs2.json" -b "$JAR" -H "X-CSRF-Token: $CSRF" \
  "$BASE/api/v1/sharing/gerbera/instances/$UID_GER/observation"
PD="$(jq -r '.planDigest' "$STATE/receipt1.json")"
CD="$(jq -r '.observation.renderedConfig.expectedDigest // empty' "$STATE/receipt1.json")"
[ "$(jq -r '.planPersisted' "$STATE/obs2.json")" = "true" ] \
  && echo "G9 obs_persisted=true" || echo "G9 obs_persisted=FAIL"
[ "$(jq -r '.renderedPlan.expectedDigest // empty' "$STATE/obs2.json")" = "$PD" ] \
  && echo "G9 plan_digest_survived=yes" || echo "G9 plan_digest_survived=FAIL"
[ "$(jq -r '.renderedConfig.expectedDigest // empty' "$STATE/obs2.json")" = "$CD" ] \
  && echo "G9 config_digest_survived=yes" || echo "G9 config_digest_survived=FAIL"
echo "G9 plan_sha=$(sha256sum "$PLAN" | awk '{print $1}')"
echo "G9 config_sha=$(sha256sum "$CFG" | awk '{print $1}')"
echo "G9 audit_rows=$(sq "SELECT COUNT(*) FROM audit_events WHERE action='sharing.gerbera.plan_apply'")"
exit 0
LEG2_EOF

remote="naslab@$ip"

# ── G1 生产安装(发现态已安装则先公告净化)────────────────────────────────
echo "-- G1 生产安装 --"
echo "G1 announce: 节点发现态检查与净化(uninstall --purge-data 幂等;公告项)"
r 'if [ -e /var/lib/naslo ] || [ -e /usr/local/bin/nasd ]; then echo "G1 discovered=installed(purging)"; else echo "G1 discovered=bare"; fi'
r 'sudo systemctl stop nasd.service nas-helper.service 2>/dev/null; sudo bash /tmp/naslo-install-pkg/uninstall.sh --purge-data >/dev/null 2>&1 || true; sudo rm -rf /var/lib/naslo; echo "G1 pre_purge=done"'
r 'rm -rf /tmp/naslo-install-pkg'
scp -q "${SSH_OPTS[@]}" -r "$pkg" "$remote:/tmp/naslo-install-pkg"
set +e
r "sudo bash /tmp/naslo-install-pkg/install.sh --bin-dir /tmp/naslo-install-pkg/bin"
rc_install=$?
set -e
[ "$rc_install" -eq 0 ] && echo "G1 install_rc=0" || echo "G1 install_rc=$rc_install"
grep -c '^== INSTALL OK ==$' "$log" >/dev/null && echo "G1 install_ok=verbatim" || echo "G1 install_ok=FAIL"
set +e
r 'systemctl is-enabled nasd.service; systemctl is-enabled nas-helper.service; systemctl is-active nasd.service nas-helper.service; sudo test -S /run/naslo/helper.sock && echo G1 helper_socket=present'
set -e
grep -q '^enabled$' "$log" && echo "G1 units_enabled=yes" || echo "G1 units_enabled=FAIL"
grep -q '^active$' "$log" && echo "G1 units_active=yes" || echo "G1 units_active=FAIL"
grep -q '^G1 helper_socket=present$' "$log" && echo "G1 helper_socket=yes" || echo "G1 helper_socket=FAIL"
set +e
r 'code=000; for _ in $(seq 1 30); do code=$(curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1:8090/healthz); [ "$code" = 200 ] && break; sleep 1; done; echo G1 healthz=$code'
set -e

# ── 腿1 运行(G2..G8)───────────────────────────────────────────────────
r 'sudo rm -rf /tmp/naslo-gerbera-leg'
scp -q "${SSH_OPTS[@]}" "$build/gerbera-leg1.sh" "$remote:/tmp/naslo-gerbera-leg1.sh"
echo "-- run: node leg1 (G2..G8) --"
set +e
r "sudo bash /tmp/naslo-gerbera-leg1.sh $GERBERA_PORT $GERBERA_NAME '$GERBERA_IMAGE'"
leg1_rc=$?
set -e
echo "leg1_rc=$leg1_rc"

# ── G9 重启 + 腿2 ────────────────────────────────────────────────────────
echo "-- G9 restart nasd/nas-helper --"
r 'sudo systemctl restart nasd.service nas-helper.service'
scp -q "${SSH_OPTS[@]}" "$build/gerbera-leg2.sh" "$remote:/tmp/naslo-gerbera-leg2.sh"
set +e
r "sudo bash /tmp/naslo-gerbera-leg2.sh"
leg2_rc=$?
set -e
echo "leg2_rc=$leg2_rc"

# ── 证据轮收尾 identity(golden 指纹前后比对;卸载清场前)──────────────────
echo "-- node identity(证据轮收尾,golden 指纹比对)--"
./vm identity "$node" | tee "$build/identity-end.txt"

# ── G10 清场与复位(公告)────────────────────────────────────────────────
echo "-- G10 清场(uninstall --purge-data;节点复位裸机;公告项)--"
set +e
r 'sudo bash /tmp/naslo-install-pkg/uninstall.sh --purge-data'
g10_rc=$?
set -e
r 'sudo rm -rf /tmp/naslo-gerbera-leg; rm -f /tmp/naslo-gerbera-leg1.sh /tmp/naslo-gerbera-leg2.sh; rm -rf /tmp/naslo-install-pkg'
echo "G10 uninstall_rc=$g10_rc"
grep -q '^== UNINSTALL CLEAN ==$' "$log" && echo "G10 uninstall_clean=verbatim" || echo "G10 uninstall_clean=FAIL"
set +e
r 'for f in /usr/local/bin/nasd /usr/local/bin/nas-helper /usr/local/bin/nas-recovery /etc/systemd/system/nasd.service /run/naslo /var/lib/naslo; do [ ! -e "$f" ] || echo "G10 RESIDUE: $f"; done; echo G10 residue-check-done'
set -e

# ── 判词(逐字标记为准)────────────────────────────────────────────────
verdict=PASS
need() { # need <逐字行> <说明>
  if grep -qxF "$1" "$log"; then printf '  PASS %s\n' "$2"; else printf '  FAIL %s (missing: %s)\n' "$2" "$1"; verdict=FAIL; fi
}
echo "-- legs --"
# G0
grep -q '^G0 docker_absent=yes$' "$log" && echo "  PASS G0 golden/docker缺席/端口空闲钉定" || { echo "  FAIL G0"; verdict=FAIL; }
# G1
need "G1 install_rc=0" "G1 安装一次成功(INSTALL OK)"
need "G1 units_enabled=yes" "G1 服务注册 enabled"
need "G1 units_active=yes" "G1 服务首启 active"
need "G1 helper_socket=yes" "G1 helper socket 落盘"
need "G1 healthz=200" "G1 healthz 200"
# G2
need "G2 reg_count=1" "G2 登记行恰一条 gerbera"
need "G2 reg_identity=Confirmed" "G2 登记身份 Confirmed"
need "G2 reg_creation=NASCreated" "G2 登记创建词 NASCreated"
need "G2 dir_mode=700" "G2 受控目录 0700"
need "G2 wizard_completed=yes" "G2 首装向导完成"
need "G2 login_code=200" "G2 管理员登录"
# G3
need "G3 put_code=403" "G3 普通用户 PUT 403"
need "G3 err_code=PERMISSION_DENIED" "G3 typed PERMISSION_DENIED"
need "G3 zero_touch=yes" "G3 零触碰(无 plan/config 落盘)"
# G4
need "G4 affected=yes" "G4 影响资源清单"
need "G4 scope_store=0" "G4 无实例授权存储"
# G5
need "G5 put_code=200" "G5 plan_apply 200"
need "G5 state=applied" "G5 config_state=applied(文件面结算)"
need "G5 restart_pending=true" "G5 restart_pending 诚实保留"
need "G5 obs_plan=Valid" "G5 plan 结构轴 Valid"
need "G5 obs_config=Valid" "G5 config 结构轴 Valid"
need "G5 obs_rendered_plan=Match" "G5 plan 字节轴 Match"
need "G5 obs_rendered_config=Match" "G5 config 字节轴 Match"
need "G5 obs_availability=Available" "G5 文件面折叠 Available(applied 语义)"
# G6
need "G6 config_has_name=yes" "G6 config 落盘携带友好名"
need "G6 config_has_port=yes" "G6 config 落盘携带声明端口"
need "G6 audit_rows=1" "G6 审计行恰一条"
need "G6 audit_result=OK" "G6 审计 result=OK"
need "G6 audit_config_state=applied" "G6 审计 config_state=applied"
need "G6 audit_restart_pending=true" "G6 审计 restart_pending=true"
need "G6 audit_prior_plan=none" "G6 审计 prior_plan_digest=none(首落盘)"
need "G6 audit_actor_match=yes" "G6 审计 actor==会话主体"
need "G6 audit_plan_digest_match=yes" "G6 审计 plan_digest==回执"
need "G6 audit_config_digest_match=yes" "G6 审计 config_digest==回执"
MARKER_UID="$(sed -n 's/^G2 uid=//p' "$log" | head -1)"
need "G6 plan_marker_uid=$MARKER_UID" "G6 plan 标记 UID==登记 UID"
# G7
need "G7 obs_persisted=true" "G7 观察 planPersisted"
need "G7 obs_rendered_digest_match=yes" "G7 观察 renderedPlan digest 与回执一致"
need "G7 face=NotServed" "G7 门面确证负(端口无监听)"
need "G7 container_present=false" "G7 容器轴缺席(无 docker)"
need "G7 container_running=false" "G7 容器未运行"
need "G7 availability=Unavailable" "G7 availability 确证负(不冒充健康)"
need "G7 occupancy_present=yes" "G7 占用轴在场"
# G8
need "G8 deploy_a_code=403" "G8 普通用户角色 deploy 403"
need "G8 deploy_a_word=PERMISSION_DENIED" "G8 deploy 403 typed 词"
need "G8 deploy_b_code=503" "G8 docker 缺席 deploy 503(引擎探测先于类面)"
need "G8 deploy_b_word=CONTAINER_RUNTIME_UNAVAILABLE" "G8 生命周期诚实禁用 typed 词(真机钉定)"
need "G8 plan_untouched=yes" "G8 拒绝零触碰(plan 字节不变)"
# G9
need "GL2 healthz=ok" "G9 重启后 healthz"
need "G9 marker_uid_match=yes" "G9 重启后标记 UID==登记 UID"
need "G9 reg_identity=Confirmed" "G9 重启后身份 Confirmed(连续)"
need "G9 plan_digest_survived=yes" "G9 落盘 plan 代际幸存"
need "G9 config_digest_survived=yes" "G9 落盘 config 代际幸存"
need "G9 audit_rows=1" "G9 审计行仍在"
# 退出码与 skip 检查
[ "$leg1_rc" -ne 0 ] && { echo "  FAIL leg1 退出码 $leg1_rc != 0"; verdict=FAIL; }
[ "$leg2_rc" -ne 0 ] && { echo "  FAIL leg2 退出码 $leg2_rc != 0"; verdict=FAIL; }
# G10
need "G10 uninstall_clean=verbatim" "G10 卸载 CLEAN 逐字"
grep -q '^G10 residue-check-done$' "$log" && ! grep -q '^G10 RESIDUE:' "$log" \
  && echo "  PASS G10 卸载残留 0" || { echo "  FAIL G10 卸载残留"; verdict=FAIL; }
# golden 指纹前后一致
fp_start="$(sed -n 's/^golden_fp=//p' "$build/identity-start.txt")"
fp_end="$(sed -n 's/^golden_fp=//p' "$build/identity-end.txt")"
if [ -n "$fp_start" ] && [ "$fp_start" = "$fp_end" ]; then
  echo "  PASS golden 指纹前后一致($fp_start)"
else
  echo "  FAIL golden 指纹漂移(start=$fp_start end=$fp_end)"; verdict=FAIL
fi

echo "log: $log"
echo "evidence: $build/(identity 快照/HEAD 快照/节点腿脚本)"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (gerbera plan_apply 真机腿, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
