#!/usr/bin/env bash
# naslo-w0vk VM 真机腿:S3 网关(VersityGW)Provider 在 KVM 安装态节点(nas-a
# 生产安装态)上的 plan_apply 三轴(config/generation/serving)全链竖切。
# 缺口定性(票面 2026-10-10 用户裁决):已有真实容器竖切测试(宿主 docker),
# 真缺口是安装态 VM 场景——验收聚焦:安装后的生产装配、持久状态、服务重启
# 后的读回、审计真机落账。宿主形态 = versitygw 真二进制长驻子进程(doc.go
# 实机钉死:无 daemon 旗标,executil.Start;Pdeathsig=SIGKILL——nasd 死则
# 网关子进程必死,重启读回腿据此钉诚实 not-serving)。
#
# 真实供给:versitygw 二进制由宿主 docker 从钉 digest 镜像抽出(doc.go 钉值
# 同源;NASLO_VM_VERSITYGW_BIN 可覆用本机既有二进制),scp 落节点
# /usr/local/bin/versitygw(nasd 进程 PATH 内,装配期 DefaultTools 解析→命令
# 类注册)。sha256 宿主↔节点逐字比对(传输完整性),版本逐字留档。
#
# 腿清单(判词以节点回显逐字标记为准,宿主逐字 grep):
#   S0  证据轮开头:节点 identity(golden=nas-core + 指纹留档,收尾比对);
#       7070/tcp 空闲;节点无 versitygw(场景供给前提)。
#   S0b 真实后端供给:钉 digest 镜像抽出 → sha 比对 → 节点安装 → 版本钉词。
#   S1  生产安装:干净化(发现态为已安装则 uninstall --purge-data,公告)+
#       install.sh 一次成功(INSTALL OK 逐字)→ 服务 enabled/active +
#       healthz 200 + helper socket(写后必观察)。
#   S2  生产装配登记读回:provider_instances 恰一条 s3gateway 行
#       (Confirmed/NASCreated/marker=受控 plan);受控根/gwroot/iam 0700。
#   S3  普通用户管理写拒绝(零触碰):PUT plan 无授权 → 403
#       PERMISSION_DENIED;plan 文件与 bucket 条目零落盘。
#   S5  plan_apply 三轴真机结算 #1:PUT plan(两 bucket 零授权,root 凭据
#       节点侧生成,只走白名单 env 绝不落盘)→ 200 state=serving +
#       loadKnown=true(逐字)+ planDigest;三链证据:availability=Available、
#       reachability=Reachable、face=Served(逐 bucket 探测 positive)、
#       plan=Match。真机世界读回:versitygw 子进程恰一且父进程是 nasd、
#       7070 LISTEN、gwroot 下 bucket 条目兑现、iam/users.json 对象形状
#       (只验形状不读值)、外部 wire:health 应答 + 匿名请求回 S3 XML 错误。
#       审计行恰一条 sharing.s3gateway.plan_apply:result=OK、
#       config_state=applied、generation_state=serving、serving_state=
#       serving、load_known=true、prior_plan_digest=none(首落盘)、
#       plan_digest 与回执逐字一致、actor==会话主体(节点 SQLite 读取,
#       只取非敏感词)。
#   S6  换代重基 #2:PUT plan(expectedPlanDigest=#1 digest,追加 bucket)
#       → state=serving;审计第二行 prior_plan_digest==#1 digest;子进程
#       更替(pid 变化,恰一);audit_rows=2。
#   S7  服务重启读回:systemctl restart nasd/nas-helper → healthz →
#       Pdeathsig 真机定律:子进程死绝、7070 连接拒绝(确证负,无开机重生
#       ——产品无监督重启语义,诚实 not-serving);登记行同 UID 且
#       Confirmed(IAM+plan 双锚出示);观察 planPersisted + digest==#2
#       (落盘代际幸存)、reachability=Unreachable(L1 确证负)、availability
#       =Unknown(L3 无运行代际可比 → 轴 Unknown 如实折叠,真机 2026-10-12
#       钉定——不可观测 ≠ 不在服务,也不冒充健康;端口拒绝+子进程死绝由世
#       界面独立确证);bucket 条目与 IAM 状态幸存;审计行仍在(恰两条)。
#   S8  清场与复位:uninstall.sh --purge-data(UNINSTALL CLEAN + 残留 0)+
#       移除场景供给的 versitygw 二进制 → 节点回到裸机;golden 指纹与 S0
#       逐字一致。
#
# 凭证纪律:管理员口令与网关 root 凭据对全部节点侧生成,只落节点 root-only
# 临时文件/请求体,不进对话、不进日志、不进 git;IAM 状态只验 JSON 形状
# (键集类型),绝不读取凭据值;节点 SQLite 审计读取只选非敏感词(状态词/
# digest/UID)。场景产物归档 tests/vm/build/(永不入 git)。
#
# 红线:本场景不调用 reset*/crash/world restore/FORCE=1 image-build;不改
# 节点网络配置;不动 golden。对节点的状态变更(公告):卸载并重装 naslo
# 产品(含 --purge-data 清掉发现态旧安装数据)、apt 安装 sqlite3(节点出
# 网,upgrade-vertical 同先例)、放置/移除 /usr/local/bin/versitygw、systemd
# 服务重启;结束时节点复位为裸机。lab 电源态照 smb-vertical 先例——发现关
# 机则本场景 own up/down 周期,发现运行中则退出时不改电源态。
#
# 跨检出运行(单 lab 绑定主检出,同 network-paired 先例):
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
#
# 用法:tests/vm/scenarios/s3gateway-vertical.sh [nas-a]
set -euo pipefail

# ── naslo-mht4 阶段 2 语义注记(不粉饰)────────────────────────────
# │ 场景: s3gateway-vertical.sh — S3 gateway(versitygw)安装态全链竖切
# │
# │ 被测面(S3 serving plan 生产装配)在两进程形态无生产归属:cmd/nasd 装配随 c42332e 退役,nas-manager 六协议裁决(naslo-lxg8)把 S3 定为「继续诚实缺席(serving plan 面接 Core 实例/身份事实)」
# │ S3 容器竖切(宿主 docker)仍在库;安装态真机腿待协议归属重新裁决后重设计——语义级问题,留注记不粉饰
# │ 处置:静态注记 + 拒绝执行(exit 2)。bash -n 通过;实跑待语义级重设计
# │   落地后解除本守卫(本守卫即登记面,不是静默跳过)。
# └─ S3 六协议缺席裁决 naslo-lxg8;装配宿主退役 c42332e naslo-mht4
echo "SKIP(naslo-mht4 阶段 2): s3gateway-vertical.sh — 两进程形态下被测面无生产归属,详见脚本头语义注记"
echo "  证据: S3 六协议缺席裁决 naslo-lxg8;装配宿主退役 c42332e naslo-mht4"
exit 2


here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/s3gateway-vertical-$ts"
log="$vm_dir/build/s3gateway-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario s3gateway-vertical (naslo-w0vk VM 真机腿), node: $node, ts: $ts =="
echo "vm_dir: $vm_dir"
echo "src repo: $repo (HEAD $(git -C "$repo" rev-parse --short HEAD))"

for t in go ssh scp jq sha256sum docker; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done
[ -d "$vm_dir/runtime" ] && [ -f "$vm_dir/keys/nas-lab" ] \
  || { echo "lab 目录不完整($vm_dir 缺 runtime/keys)——单 lab 绑定主检出,请以 NASLO_VM_DIR=主检出/tests/vm NASLO_SCENARIO_SRC_REPO=本worktree 运行,停"; exit 2; }

# ── S0b 真实供给:versitygw 钉版二进制(宿主只抽出,不执行)─────────────────
VERSITYGW_PIN="ghcr.io/versity/versitygw@sha256:30292fc2eeacc67a36993b01f7a7a5e3361a19cced0e80c1d71cfa2a4b0a2499" # doc.go 钉值同源
vers_bin="$build/versitygw"
if [ -n "${NASLO_VM_VERSITYGW_BIN:-}" ] && [ -x "${NASLO_VM_VERSITYGW_BIN}" ]; then
  echo "versitygw: 覆用 NASLO_VM_VERSITYGW_BIN=$NASLO_VM_VERSITYGW_BIN"
  cp -f "$NASLO_VM_VERSITYGW_BIN" "$vers_bin"
else
  echo "versitygw: 从钉版镜像抽出 /usr/local/bin/versitygw($VERSITYGW_PIN)"
  cid="$(docker create "$VERSITYGW_PIN")" || { echo "docker create 钉版镜像失败,停"; exit 2; }
  docker cp "$cid":/usr/local/bin/versitygw "$vers_bin"
  docker rm "$cid" >/dev/null
fi
chmod 755 "$vers_bin"
host_sha="$(sha256sum "$vers_bin" | awk '{print $1}')"
echo "S0b host_sha=$host_sha"

# ── S0 证据轮开头:identity + golden/真机事实钉定 ─────────────────────────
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
echo "-- S0 node identity(证据轮开头,golden 指纹留档收尾比对)--"
./vm identity "$node" | tee "$build/identity-start.txt"
grep -q '^golden=nas-core$' "$build/identity-start.txt" || { echo "S0 FAIL: 节点 golden 不是 nas-core,停(不 FORCE 重建)"; exit 2; }
grep -q '^golden_fp=.\+' "$build/identity-start.txt" || { echo "S0 FAIL: golden 指纹缺席,停"; exit 2; }

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
r() { ./vm exec "$node" "$@"; }

S3_PORT=7070
echo "-- S0 真机事实钉定(端口空闲;供给前提)--"
r "ss -ltn | grep -q ':${S3_PORT} ' && exit 1 || echo 'S0 port_free=${S3_PORT}'" \
  || { echo "S0 FAIL: 节点 ${S3_PORT} 端口被占,停"; exit 2; }
if r 'command -v versitygw >/dev/null 2>&1'; then
  echo "S0 announce: 节点已有 versitygw(残留)— 场景将以钉版件替换并在清场移除"
  r 'command -v versitygw; sha256sum "$(command -v versitygw)" || true'
fi
echo "S0 golden=ok"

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
echo "-- 产物指纹(取证)--"
sha256sum "$build"/nasd "$build"/nas-helper "$build"/nas-recovery

# ── 安装件打包 + 节点腿脚本(内容不进日志;日志只收它打印的逐字标记)────────
pkg="$build/naslo-install-pkg"
rm -rf "$pkg"
mkdir -p "$pkg/systemd" "$pkg/bin"
cp -f "$snapshot/scripts/install.sh" "$snapshot/scripts/uninstall.sh" "$pkg/"
cp -f "$snapshot/scripts/systemd/"*.service "$pkg/systemd/"
for t in nasd nas-helper nas-recovery; do cp -f "$build/$t" "$pkg/bin/$t"; done

cat > "$build/s3-leg1.sh" <<'LEG1_EOF'
#!/usr/bin/env bash
# naslo-w0vk s3gateway-vertical 节点腿1(root):S2 装配登记读回 → S3 未授权拒
# → S4 影响面+授权 → S5 plan_apply 三轴+世界读回+审计 → S6 换代重基。
# 判词以逐字标记行输出;凭据永不打印。用法:leg1.sh
set -u
BASE=http://127.0.0.1:8090
DATA=/var/lib/naslo
DB="$DATA/naslo.db"
STATE=/tmp/naslo-s3-leg
JAR="$STATE/admin.jar"
ROOT="$DATA/s3gateway"
PLAN="$ROOT/plan"
GWROOT="$ROOT/gwroot"
IAM="$ROOT/iam"
umask 077
mkdir -p "$STATE"

sq() { sqlite3 -cmd '.timeout 3000' "$DB" "$1"; }

for _ in $(seq 1 30); do curl -sf "$BASE/healthz" >/dev/null 2>&1 && break; sleep 1; done
curl -sf "$BASE/healthz" >/dev/null 2>&1 || { echo "SL healthz=FAIL"; exit 3; }
echo "SL healthz=ok"

if ! command -v sqlite3 >/dev/null 2>&1; then
  apt-get install -y sqlite3 >/dev/null 2>&1 \
    || { apt-get update -qq >/dev/null 2>&1 && apt-get install -y sqlite3 >/dev/null 2>&1; } \
    || { echo "SL sqlite3=FAIL(apt 不可用)"; exit 3; }
fi
echo "SL sqlite3=$(command -v sqlite3)"

# setup:bootstrap 认领(口令节点侧生成,只落 root-only 文件)或重入登录。
PASS="$(cat "$STATE/admin.pw" 2>/dev/null || true)"
TOK="$(jq -r '[.principals[] | select((.bootstrapClaimed // false) | not)][0].token // empty' "$DATA/principals.json")"
if [ -n "$TOK" ]; then
  PASS="$(tr -dc 'A-Za-z0-9' < /dev/urandom | head -c 24)"
  printf '%s' "$PASS" > "$STATE/admin.pw"
  code="$(curl -s -o "$STATE/boot.json" -w '%{http_code}' -c "$JAR" -H 'Content-Type: application/json' \
    -d "{\"token\":\"$TOK\",\"password\":\"$PASS\"}" "$BASE/api/v1/setup/bootstrap")"
  echo "S2 bootstrap_code=$code"
  [ "$code" = "200" ] || { echo "SL bootstrap=FAIL"; exit 3; }
  CSRF="$(awk '$6=="naslo_csrf"{print $7}' "$JAR")"
  wiz() { curl -s -o "$STATE/step.json" -w '%{http_code}' -b "$JAR" -H "X-CSRF-Token: $CSRF" \
    -H 'Content-Type: application/json' -d "$2" "$BASE$1"; }
  echo "S2 nas_code=$(wiz /api/v1/setup/nas "{\"name\":\"s3gateway-vertical\"}")"
  echo "S2 timezone_code=$(wiz /api/v1/setup/timezone '{"timezone":"UTC"}')"
  echo "S2 network_skip_code=$(wiz /api/v1/setup/network '{"skip":true}')"
  echo "S2 storage_skip_code=$(wiz /api/v1/setup/storage '{"skip":true}')"
  echo "S2 complete_code=$(wiz /api/v1/setup/complete '{}')"
  curl -s -b "$JAR" "$BASE/api/v1/setup" > "$STATE/setup.json"
  grep -q '"completed":true' "$STATE/setup.json" \
    && echo "S2 wizard_completed=yes" || echo "S2 wizard_completed=FAIL"
else
  [ -n "$PASS" ] || { echo "SL reentry=FAIL(bootstrap 已认领且无存量口令)"; exit 3; }
  echo "S2 bootstrap_code=skipped(claimed)"
fi
code="$(curl -s -o "$STATE/login.json" -w '%{http_code}' -c "$JAR" -H 'Content-Type: application/json' \
  -d "{\"loginName\":\"admin\",\"password\":\"$PASS\"}" "$BASE/api/v1/login")"
echo "S2 login_code=$code"
[ "$code" = "200" ] || { echo "SL login=FAIL"; exit 3; }
CSRF="$(awk '$6=="naslo_csrf"{print $7}' "$JAR")"
api() { # api <METHOD> <path> <bodyfile|-> → http code;响应体落 $STATE/resp.json
  local m="$1" p="$2" bf="$3"
  local args=(-s -o "$STATE/resp.json" -w '%{http_code}' -b "$JAR" -H "X-CSRF-Token: $CSRF"
              -H 'Content-Type: application/json' -X "$m")
  [ "$bf" = "-" ] || args+=(--data-binary @"$bf")
  curl "${args[@]}" "$BASE$p"
}

# S2 生产装配登记读回(SQLite;只读)
n="$(sq "SELECT COUNT(*) FROM provider_instances WHERE provider='s3gateway'")"
echo "S2 reg_count=$n"
[ "$n" = "1" ] || { echo "SL reg=FAIL(want exactly one s3gateway row)"; exit 3; }
UID_S3="$(sq "SELECT id FROM provider_instances WHERE provider='s3gateway'")"
IFS='|' read -r st cr mk <<ROWEOF
$(sq "SELECT identity_state, creation, creation_marker FROM provider_instances WHERE provider='s3gateway'")
ROWEOF
echo "S2 uid=$UID_S3"
echo "S2 reg_identity=$st"
echo "S2 reg_creation=$cr"
echo "S2 reg_marker=$mk"
echo "S2 dir_mode=$(stat -c '%a' "$ROOT")"
echo "S2 gwroot_mode=$(stat -c '%a' "$GWROOT")"
echo "S2 iam_mode=$(stat -c '%a' "$IAM")"

# S3 普通用户管理写拒绝(零触碰)
AK="AKIA$(tr -dc 'A-Z0-9' < /dev/urandom | head -c 13)"
SK="$(tr -dc 'A-Za-z0-9' < /dev/urandom | head -c 32)"
printf '{"expectedPlanDigest":"","rootAccessKey":"%s","rootSecretKey":"%s","probeTLSInsecure":false,"endpoint":{"address":"127.0.0.1","port":7070,"trusted":false},"region":"us-east-1","healthPath":"/health","metadata":"xattr","readOnly":false,"bucketLinks":false,"tls":{},"buckets":[{"name":"media"},{"name":"archive"}]}' \
  "$AK" "$SK" > "$STATE/plan1.json"
TEST_ACTOR="$(sq "SELECT principal_uid FROM sessions ORDER BY issued_at DESC LIMIT 1")"
test_role() {
  sq "UPDATE principal_roles SET role='$1' WHERE principal_id='$TEST_ACTOR'"
  observed="$(sq "SELECT role FROM principal_roles WHERE principal_id='$TEST_ACTOR'")"
  [ "$observed" = "$1" ] || { echo "role read-back failed"; exit 3; }
}

test_role USER
code="$(api PUT "/api/v1/sharing/s3gateway/instances/$UID_S3/plan" "$STATE/plan1.json")"
test_role ADMIN
echo "S3 put_code=$code"
echo "S3 err_code=$(jq -r '.error.code // empty' "$STATE/resp.json")"
if [ ! -e "$PLAN" ] && [ ! -e "$GWROOT/media" ]; then echo "S3 zero_touch=yes"; else echo "S3 zero_touch=FAIL"; fi

code="$(api GET "/api/v1/sharing/instances/$UID_S3/impact?action=config.apply" -)"
echo "S4 impact_code=$code"
echo "S4 affected_count=$(jq -r '.affected|length' "$STATE/resp.json")"
jq -e '.affected|length > 0' "$STATE/resp.json" >/dev/null && echo "S4 affected=yes"
echo "S4 scope_store=$(sq "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='instance_scope_grants'")"

# S5 plan_apply 三轴真机结算 #1
code="$(api PUT "/api/v1/sharing/s3gateway/instances/$UID_S3/plan" "$STATE/plan1.json")"
echo "S5 put_code=$code"
echo "S5 state=$(jq -r '.state // empty' "$STATE/resp.json")"
echo "S5 load_known=$(jq -r '.loadKnown // empty' "$STATE/resp.json")"
echo "S5 addr=$(jq -r '.addr // empty' "$STATE/resp.json")"
echo "S5 plan_digest=$(jq -r '.planDigest // empty' "$STATE/resp.json")"
echo "S5 availability=$(jq -r '.evidence.availability // empty' "$STATE/resp.json")"
echo "S5 reachability=$(jq -r '.evidence.reachability.outcome // empty' "$STATE/resp.json")"
echo "S5 face=$(jq -r '.evidence.face.outcome // empty' "$STATE/resp.json")"
echo "S5 probes=$(jq -r '[.evidence.face.probes[].verdict]|unique|join(",")' "$STATE/resp.json")"
echo "S5 plan_axis=$(jq -r '.evidence.plan.outcome // empty' "$STATE/resp.json")"
cp -f "$STATE/resp.json" "$STATE/receipt1.json"
D1="$(jq -r '.planDigest' "$STATE/receipt1.json")"

# S5 真机世界读回(子进程/监听/兑现/IAM 形状/外部 wire)
CNT="$(pgrep -xc versitygw || true)"
echo "S5 child_count=${CNT:-0}"
PID1="$(pgrep -x versitygw | head -1 || true)"
echo "S5 pid1=${PID1:-none}"
NASD_PID="$(pgrep -x nasd | head -1 || true)"
[ -n "$PID1" ] && [ "$(ps -o ppid= -p "$PID1" | tr -d ' ')" = "$NASD_PID" ] \
  && echo "S5 parent_is_nasd=yes" || echo "S5 parent_is_nasd=FAIL"
ss -ltn | grep -q ':7070 ' && echo "S5 listen_7070=yes" || echo "S5 listen_7070=FAIL"
[ -d "$GWROOT/media" ] && [ -d "$GWROOT/archive" ] \
  && echo "S5 bucket_dirs=yes" || echo "S5 bucket_dirs=FAIL"
jq -e '.accessAccounts | type == "object"' "$IAM/users.json" >/dev/null 2>&1 \
  && echo "S5 iam_shape=yes" || echo "S5 iam_shape=FAIL"
echo "S5 health_code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 http://127.0.0.1:7070/health || echo curl-err)"
curl -s --max-time 5 -o "$STATE/anon.xml" -w '%{http_code}' http://127.0.0.1:7070/ > "$STATE/anon.code" 2>/dev/null || true
echo "S5 anon_code=$(cat "$STATE/anon.code" 2>/dev/null || echo curl-err)"
grep -q '<Error' "$STATE/anon.xml" 2>/dev/null && echo "S5 s3_wire=xml-error" || echo "S5 s3_wire=FAIL"

# S5 审计读回(只取非敏感词)
ROW="$(sq "SELECT COALESCE(actor_id,'')||'|'||result||'|'|| \
  json_extract(details_json,'\$.config_state')||'|'|| \
  json_extract(details_json,'\$.generation_state')||'|'|| \
  json_extract(details_json,'\$.serving_state')||'|'|| \
  json_extract(details_json,'\$.load_known')||'|'|| \
  json_extract(details_json,'\$.prior_plan_digest')||'|'|| \
  json_extract(details_json,'\$.plan_digest') \
  FROM audit_events WHERE action='sharing.s3gateway.plan_apply'")"
echo "S5 audit_rows=$(printf '%s\n' "$ROW" | grep -c .)"
IFS='|' read -r a_actor a_result a_cfg a_gen a_srv a_lk a_prior a_pdig <<ROWEOF
$ROW
ROWEOF
echo "S5 audit_result=$a_result"
echo "S5 audit_config_state=$a_cfg"
echo "S5 audit_generation_state=$a_gen"
echo "S5 audit_serving_state=$a_srv"
[ "$a_lk" = "1" ] && a_lk=true   # sqlite json_extract 把 JSON true 折叠成整数 1
echo "S5 audit_load_known=$a_lk"
echo "S5 audit_prior_plan=$a_prior"
SESS="$(sq "SELECT principal_uid FROM sessions ORDER BY issued_at DESC LIMIT 1")"
[ "$a_actor" = "$SESS" ] && echo "S5 audit_actor_match=yes" || echo "S5 audit_actor_match=FAIL"
[ "$a_pdig" = "$D1" ] && echo "S5 audit_plan_digest_match=yes" || echo "S5 audit_plan_digest_match=FAIL"

# S6 换代重基 #2(追加 bucket;基线=#1 digest)
printf '{"expectedPlanDigest":"%s","rootAccessKey":"%s","rootSecretKey":"%s","probeTLSInsecure":false,"endpoint":{"address":"127.0.0.1","port":7070,"trusted":false},"region":"us-east-1","healthPath":"/health","metadata":"xattr","readOnly":false,"bucketLinks":false,"tls":{},"buckets":[{"name":"media"},{"name":"archive"},{"name":"extra"}]}' \
  "$D1" "$AK" "$SK" > "$STATE/plan2.json"
code="$(api PUT "/api/v1/sharing/s3gateway/instances/$UID_S3/plan" "$STATE/plan2.json")"
echo "S6 put_code=$code"
echo "S6 state=$(jq -r '.state // empty' "$STATE/resp.json")"
echo "S6 load_known=$(jq -r '.loadKnown // empty' "$STATE/resp.json")"
echo "S6 plan_digest=$(jq -r '.planDigest // empty' "$STATE/resp.json")"
echo "S6 availability=$(jq -r '.evidence.availability // empty' "$STATE/resp.json")"
cp -f "$STATE/resp.json" "$STATE/receipt2.json"
PID2="$(pgrep -x versitygw | head -1 || true)"
echo "S6 pid2=${PID2:-none}"
[ -n "$PID1" ] && [ -n "$PID2" ] && [ "$PID1" != "$PID2" ] \
  && echo "S6 pid_changed=yes" || echo "S6 pid_changed=FAIL"
echo "S6 child_count=$(pgrep -xc versitygw || true)"
[ -d "$GWROOT/extra" ] && echo "S6 extra_bucket_dir=yes" || echo "S6 extra_bucket_dir=FAIL"
LAST="$(sq "SELECT json_extract(details_json,'\$.prior_plan_digest') FROM audit_events WHERE action='sharing.s3gateway.plan_apply' ORDER BY at DESC LIMIT 1")"
[ "$LAST" = "$D1" ] && echo "S6 audit_prior_match=yes" || echo "S6 audit_prior_match=FAIL"
echo "S6 audit_rows=$(sq "SELECT COUNT(*) FROM audit_events WHERE action='sharing.s3gateway.plan_apply'")"
exit 0
LEG1_EOF

cat > "$build/s3-leg2.sh" <<'LEG2_EOF'
#!/usr/bin/env bash
# naslo-w0vk s3gateway-vertical 节点腿2(root,宿主重启 nasd/nas-helper 后
# 运行):S7 服务重启读回(子进程死绝/端口拒绝/身份连续/落盘幸存/诚实
# not-serving/审计仍在)。
set -u
BASE=http://127.0.0.1:8090
DATA=/var/lib/naslo
DB="$DATA/naslo.db"
STATE=/tmp/naslo-s3-leg
JAR="$STATE/admin.jar"
ROOT="$DATA/s3gateway"
GWROOT="$ROOT/gwroot"
IAM="$ROOT/iam"
umask 077

sq() { sqlite3 -cmd '.timeout 3000' "$DB" "$1"; }

for _ in $(seq 1 40); do curl -sf "$BASE/healthz" >/dev/null 2>&1 && break; sleep 1; done
curl -sf "$BASE/healthz" >/dev/null 2>&1 || { echo "SL2 healthz=FAIL"; exit 3; }
echo "SL2 healthz=ok"
PASS="$(cat "$STATE/admin.pw")"
code="$(curl -s -o "$STATE/login2.json" -w '%{http_code}' -c "$JAR" -H 'Content-Type: application/json' \
  -d "{\"loginName\":\"admin\",\"password\":\"$PASS\"}" "$BASE/api/v1/login")"
echo "S7 login_code=$code"
[ "$code" = "200" ] || { echo "SL2 login=FAIL"; exit 3; }
CSRF="$(awk '$6=="naslo_csrf"{print $7}' "$JAR")"

CNT="$(pgrep -xc versitygw || true)"
echo "S7 child_count=${CNT:-0}"
curl -s --max-time 5 -o /dev/null http://127.0.0.1:7070/ \
  && echo "S7 port_refused=FAIL(still answering)" || echo "S7 port_refused=yes"

UID_S3="$(sq "SELECT id FROM provider_instances WHERE provider='s3gateway'")"
IFS='|' read -r st mk <<ROWEOF
$(sq "SELECT identity_state, creation_marker FROM provider_instances WHERE provider='s3gateway'")
ROWEOF
echo "S7 uid=$UID_S3"
echo "S7 reg_identity=$st"
[ "$mk" = "$ROOT/plan" ] && echo "S7 marker_path_match=yes" || echo "S7 marker_path_match=FAIL"

D2="$(jq -r '.planDigest' "$STATE/receipt2.json")"
curl -s -o "$STATE/obs2.json" -b "$JAR" -H "X-CSRF-Token: $CSRF" \
  "$BASE/api/v1/sharing/s3gateway/instances/$UID_S3/observation"
echo "S7 obs_persisted=$(jq -r '.planPersisted // empty' "$STATE/obs2.json")"
[ "$(jq -r '.planDigest // empty' "$STATE/obs2.json")" = "$D2" ] \
  && echo "S7 plan_digest_survived=yes" || echo "S7 plan_digest_survived=FAIL"
echo "S7 availability=$(jq -r '.evidence.availability // empty' "$STATE/obs2.json")"
echo "S7 reachability=$(jq -r '.evidence.reachability.outcome // empty' "$STATE/obs2.json")"
echo "S7 plan_axis=$(jq -r '.evidence.plan.outcome // empty' "$STATE/obs2.json")"
[ -d "$GWROOT/media" ] && [ -d "$GWROOT/extra" ] \
  && echo "S7 bucket_dirs_persist=yes" || echo "S7 bucket_dirs_persist=FAIL"
jq -e '.accessAccounts | type == "object"' "$IAM/users.json" >/dev/null 2>&1 \
  && echo "S7 iam_persist=yes" || echo "S7 iam_persist=FAIL"
echo "S7 audit_rows=$(sq "SELECT COUNT(*) FROM audit_events WHERE action='sharing.s3gateway.plan_apply'")"
exit 0
LEG2_EOF

remote="naslab@$ip"

# ── S0b 节点供给:钉版 versitygw 安装 + sha/版本核验 ──────────────────────
echo "-- S0b 节点供给(versitygw 真二进制;放置公告) --"
r 'rm -f /tmp/naslo-vm-versitygw'
scp -q "${SSH_OPTS[@]}" "$vers_bin" "$remote:/tmp/naslo-vm-versitygw"
r 'sudo install -m 755 /tmp/naslo-vm-versitygw /usr/local/bin/versitygw; rm -f /tmp/naslo-vm-versitygw; sha256sum /usr/local/bin/versitygw'
node_sha="$(r 'sha256sum /usr/local/bin/versitygw' | awk '{print $1}')"
echo "S0b node_sha=$node_sha"
if [ "$node_sha" = "$host_sha" ]; then echo "S0b sha_match=yes"; else echo "S0b sha_match=FAIL(传输损坏)"; exit 2; fi
set +e
r '/usr/local/bin/versitygw --version 2>&1 | head -2 | sed "s/^/S0b version: /"'
set -e
r '/usr/local/bin/versitygw --version 2>&1 | grep -q "v1\.8\." && echo "S0b version_pin=v1.8.x"' \
  || { echo "S0b FAIL: 节点上的 versitygw 不是钉版 1.8.x — 停"; exit 2; }

# ── S1 生产安装(发现态已安装则先公告净化)────────────────────────────────
echo "-- S1 生产安装 --"
echo "S1 announce: 节点发现态检查与净化(uninstall --purge-data 幂等;公告项)"
r 'if [ -e /var/lib/naslo ] || [ -e /usr/local/bin/nasd ]; then echo "S1 discovered=installed(purging)"; else echo "S1 discovered=bare"; fi'
r 'sudo systemctl stop nasd.service nas-helper.service 2>/dev/null; sudo bash /tmp/naslo-install-pkg/uninstall.sh --purge-data >/dev/null 2>&1 || true; sudo rm -rf /var/lib/naslo; echo "S1 pre_purge=done"'
r 'rm -rf /tmp/naslo-install-pkg'
scp -q "${SSH_OPTS[@]}" -r "$pkg" "$remote:/tmp/naslo-install-pkg"
set +e
r "sudo bash /tmp/naslo-install-pkg/install.sh --bin-dir /tmp/naslo-install-pkg/bin"
rc_install=$?
set -e
[ "$rc_install" -eq 0 ] && echo "S1 install_rc=0" || echo "S1 install_rc=$rc_install"
grep -q '^== INSTALL OK ==$' "$log" && echo "S1 install_ok=verbatim" || echo "S1 install_ok=FAIL"
set +e
r 'systemctl is-enabled nasd.service; systemctl is-enabled nas-helper.service; systemctl is-active nasd.service nas-helper.service; sudo test -S /run/naslo/helper.sock && echo S1 helper_socket=present'
set -e
grep -q '^enabled$' "$log" && echo "S1 units_enabled=yes" || echo "S1 units_enabled=FAIL"
grep -q '^active$' "$log" && echo "S1 units_active=yes" || echo "S1 units_active=FAIL"
grep -q '^S1 helper_socket=present$' "$log" && echo "S1 helper_socket=yes" || echo "S1 helper_socket=FAIL"
set +e
r 'code=000; for _ in $(seq 1 30); do code=$(curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1:8090/healthz); [ "$code" = 200 ] && break; sleep 1; done; echo S1 healthz=$code'
set -e

# ── 腿1 运行(S2..S6)───────────────────────────────────────────────────
r 'sudo rm -rf /tmp/naslo-s3-leg'
scp -q "${SSH_OPTS[@]}" "$build/s3-leg1.sh" "$remote:/tmp/naslo-s3-leg1.sh"
echo "-- run: node leg1 (S2..S6) --"
set +e
r "sudo bash /tmp/naslo-s3-leg1.sh"
leg1_rc=$?
set -e
echo "leg1_rc=$leg1_rc"

# ── S7 重启 + 腿2 ────────────────────────────────────────────────────────
echo "-- S7 restart nasd/nas-helper --"
r 'sudo systemctl restart nasd.service nas-helper.service'
scp -q "${SSH_OPTS[@]}" "$build/s3-leg2.sh" "$remote:/tmp/naslo-s3-leg2.sh"
set +e
r "sudo bash /tmp/naslo-s3-leg2.sh"
leg2_rc=$?
set -e
echo "leg2_rc=$leg2_rc"

# ── 证据轮收尾 identity(golden 指纹前后比对;清场前)──────────────────────
echo "-- node identity(证据轮收尾,golden 指纹比对)--"
./vm identity "$node" | tee "$build/identity-end.txt"

# ── S8 清场与复位(公告)────────────────────────────────────────────────
echo "-- S8 清场(uninstall --purge-data + 移除供给二进制;节点复位裸机;公告项)--"
set +e
r 'sudo bash /tmp/naslo-install-pkg/uninstall.sh --purge-data'
s8_rc=$?
set -e
r 'sudo rm -f /usr/local/bin/versitygw; sudo rm -rf /tmp/naslo-s3-leg; rm -f /tmp/naslo-s3-leg1.sh /tmp/naslo-s3-leg2.sh; rm -rf /tmp/naslo-install-pkg; echo "S8 supply_removed=done"'
echo "S8 uninstall_rc=$s8_rc"
grep -q '^== UNINSTALL CLEAN ==$' "$log" && echo "S8 uninstall_clean=verbatim" || echo "S8 uninstall_clean=FAIL"
set +e
r 'for f in /usr/local/bin/nasd /usr/local/bin/nas-helper /usr/local/bin/nas-recovery /etc/systemd/system/nasd.service /run/naslo /var/lib/naslo /usr/local/bin/versitygw; do [ ! -e "$f" ] || echo "S8 RESIDUE: $f"; done; echo S8 residue-check-done'
set -e

# ── 判词(逐字标记为准)────────────────────────────────────────────────
verdict=PASS
need() { # need <逐字行> <说明>
  if grep -qxF "$1" "$log"; then printf '  PASS %s\n' "$2"; else printf '  FAIL %s (missing: %s)\n' "$2" "$1"; verdict=FAIL; fi
}
echo "-- legs --"
# S0/S0b
grep -q '^S0 golden=ok$' "$log" && echo "  PASS S0 golden/端口/供给前提钉定" || { echo "  FAIL S0"; verdict=FAIL; }
need "S0b sha_match=yes" "S0b 钉版二进制 sha 宿主↔节点一致"
need "S0b version_pin=v1.8.x" "S0b 钉版版本 1.8.x"
# S1
need "S1 install_rc=0" "S1 安装一次成功(INSTALL OK)"
need "S1 units_enabled=yes" "S1 服务注册 enabled"
need "S1 units_active=yes" "S1 服务首启 active"
need "S1 helper_socket=yes" "S1 helper socket 落盘"
need "S1 healthz=200" "S1 healthz 200"
# S2
need "S2 reg_count=1" "S2 登记行恰一条 s3gateway"
need "S2 reg_identity=Confirmed" "S2 登记身份 Confirmed"
need "S2 reg_creation=NASCreated" "S2 登记创建词 NASCreated"
need "S2 dir_mode=700" "S2 受控根 0700"
need "S2 gwroot_mode=700" "S2 gwroot 0700"
need "S2 iam_mode=700" "S2 iam 目录 0700"
need "S2 wizard_completed=yes" "S2 首装向导完成"
need "S2 login_code=200" "S2 管理员登录"
# S3
need "S3 put_code=403" "S3 普通用户 PUT 403"
need "S3 err_code=PERMISSION_DENIED" "S3 typed PERMISSION_DENIED"
need "S3 zero_touch=yes" "S3 零触碰(无 plan 文件/bucket 条目)"
# S4
need "S4 affected=yes" "S4 影响资源清单"
need "S4 scope_store=0" "S4 无实例授权存储"
# S5 三轴
need "S5 put_code=200" "S5 plan_apply 200"
need "S5 state=serving" "S5 三轴:generation_state=serving(回执)"
need "S5 load_known=true" "S5 load_known=true(逐字)"
need "S5 availability=Available" "S5 三轴:serving=Available(三链折叠)"
need "S5 reachability=Reachable" "S5 L1 可达"
need "S5 face=Served" "S5 L2 协议面 Served"
need "S5 probes=positive" "S5 逐 bucket 探测全 positive"
need "S5 plan_axis=Match" "S5 L3 落盘重发射 Match"
# S5 世界读回
need "S5 child_count=1" "S5 子进程恰一"
need "S5 parent_is_nasd=yes" "S5 子进程父是 nasd(宿主形态)"
need "S5 listen_7070=yes" "S5 7070 LISTEN"
need "S5 bucket_dirs=yes" "S5 bucket 条目兑现"
need "S5 iam_shape=yes" "S5 IAM 持久状态对象形状"
grep -qE '^S5 health_code=[0-9]{3}$' "$log" && echo "  PASS S5 health 端点应答(逐字码在案)" || { echo "  FAIL S5 health_code"; verdict=FAIL; }
need "S5 s3_wire=xml-error" "S5 匿名请求回 S3 XML(协议面 wire 证据)"
# S5 审计
need "S5 audit_rows=1" "S5 审计行恰一条"
need "S5 audit_result=OK" "S5 审计 result=OK"
need "S5 audit_config_state=applied" "S5 审计 config_state=applied"
need "S5 audit_generation_state=serving" "S5 审计 generation_state=serving"
need "S5 audit_serving_state=serving" "S5 审计 serving_state=serving"
need "S5 audit_load_known=true" "S5 审计 load_known=true(逐字保留)"
need "S5 audit_prior_plan=none" "S5 审计 prior_plan_digest=none(首落盘)"
need "S5 audit_actor_match=yes" "S5 审计 actor==会话主体"
need "S5 audit_plan_digest_match=yes" "S5 审计 plan_digest==回执"
# S6
need "S6 put_code=200" "S6 换代提交 200"
need "S6 state=serving" "S6 换代后 serving"
need "S6 pid_changed=yes" "S6 子进程更替(pid 变化)"
need "S6 child_count=1" "S6 换代后仍恰一"
need "S6 extra_bucket_dir=yes" "S6 新 bucket 条目兑现"
need "S6 audit_prior_match=yes" "S6 审计 prior==#1 digest"
need "S6 audit_rows=2" "S6 审计恰两行"
# S7
need "SL2 healthz=ok" "S7 重启后 healthz"
need "S7 child_count=0" "S7 子进程死绝(Pdeathsig 定律)"
need "S7 port_refused=yes" "S7 端口连接拒绝(确证负)"
need "S7 reg_identity=Confirmed" "S7 重启后身份 Confirmed(双锚连续)"
need "S7 marker_path_match=yes" "S7 登记 marker 指向受控 plan"
need "S7 obs_persisted=true" "S7 观察 planPersisted"
need "S7 plan_digest_survived=yes" "S7 落盘 plan 代际幸存(#2 digest)"
need "S7 availability=Unknown" "S7 观察未赚到的轴如实 unknown(L3 无运行代际可比;不冒充健康)"
need "S7 reachability=Unreachable" "S7 L1 确证负"
need "S7 bucket_dirs_persist=yes" "S7 bucket 条目幸存"
need "S7 iam_persist=yes" "S7 IAM 状态幸存"
need "S7 audit_rows=2" "S7 审计行仍在(恰两条)"
# 退出码
[ "$leg1_rc" -ne 0 ] && { echo "  FAIL leg1 退出码 $leg1_rc != 0"; verdict=FAIL; }
[ "$leg2_rc" -ne 0 ] && { echo "  FAIL leg2 退出码 $leg2_rc != 0"; verdict=FAIL; }
# S8
need "S8 uninstall_clean=verbatim" "S8 卸载 CLEAN 逐字"
need "S8 supply_removed=done" "S8 供给二进制移除"
grep -q '^S8 residue-check-done$' "$log" && ! grep -q '^S8 RESIDUE:' "$log" \
  && echo "  PASS S8 卸载残留 0(含 versitygw)" || { echo "  FAIL S8 卸载残留"; verdict=FAIL; }
# golden 指纹前后一致
fp_start="$(sed -n 's/^golden_fp=//p' "$build/identity-start.txt")"
fp_end="$(sed -n 's/^golden_fp=//p' "$build/identity-end.txt")"
if [ -n "$fp_start" ] && [ "$fp_start" = "$fp_end" ]; then
  echo "  PASS golden 指纹前后一致($fp_start)"
else
  echo "  FAIL golden 指纹漂移(start=$fp_start end=$fp_end)"; verdict=FAIL
fi

echo "log: $log"
echo "evidence: $build/(identity 快照/HEAD 快照/钉版二进制 sha/节点腿脚本)"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (s3gateway plan_apply 三轴真机腿, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
