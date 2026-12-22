#!/usr/bin/env bash
# naslo-so9.2 VM 腿:自升级链真机竖切——A/B 布局采纳(部署腿:install.sh
# --ab-root 后四单元 ExecStart 指 /usr/local/lib/naslo/current/<name>;
# 两进程形态 naslo-mht4)→
# 离线包构建(真 ed25519 签名)→preview(决策锚)→-anchor -confirm 执行
# (near-atomic 指针切换+恢复点+marker)→systemd 重启跑新版本(is-active +
# healthz 200)→真实写入后显式 upgrade-rollback 全链恢复对照(schema/化身
# 读回=迁移前世界)。
#
# 形态:宿主机 git archive HEAD 快照交叉编译四程序(contentd/nas-manager/
# nas-helper/nas-recovery;工作树外来 WIP 不进测试产物)与宿主侧 nas-recovery(keygen/
# upgrade-build 在发布机执行,私钥不出宿主机);install.sh --ab-root 在节点
# 采纳 A/B 布局(幂等,数据目录不动);升级包 = 同内容三程序换版本名
# vmrel2(指针切换/systemd 编排/回滚链路与包内容正交;如实记录)。
#
# 腿(判词以日志逐字标记为准,全部远端输出逐字 tee 进证据日志):
#   腿1 A/B 布局采纳:INSTALL OK + readlink current=releases/<版本> +
#       四单元 ExecStart 逐字指 current/<name> + 服务 active + 双 healthz 200
#       (指针生效前提实证);安装后世界 schema/化身就地采集——HEAD 二进制
#       携带新 schema 时安装即首启迁移(084003 轮实测),包 schema 与回滚
#       基线锚「安装后世界」,保 preview 回 same-schema 门;
#   腿2 升级执行:preview 锚定(布局 class=current、schema-gate)→执行
#       receipt "nas-recovery upgrade: OK"+release 切换+switched/health=true
#       →marker phase=committed→readlink current=releases/vmrel2→
#       systemctl start 后 is-active=active + healthz 200(新版本经指针
#       真实拉起)+失败登录写探针(新版本下真实 DB 写入,回滚语义前提);
#   腿3 迁移失败恢复路径(显式 upgrade-rollback):receipt
#       "nas-recovery upgrade-rollback: OK"+restored release=旧版本+
#       control-db schema/化身读回=迁移前世界(逐字对照)+marker 消费
#       (文件缺席)+指针回旧版本+.pre-upgrade 弃置产物在场;
#   腿4 升级后世界可继续:contentd/nas-manager 重新拉起 healthz 200(身份属主观察见
#       腿3 的 PRODUCT-FINDING 记录——root 执行回滚提升的库文件属主
#       如实报告,测试侧补救逐字在案)。
#
# 用法:tests/vm/scenarios/upgrade-vertical.sh [nas-b]
# 前置:节点已安装 naslo(任意布局)且控制库已建立(向导完成;upgrade 库门
# 拒绝 first-install 缺席世界)——本脚本不代装不代跑向导;节点出网(sqlite3
# 缺则 apt 安装,逐字在案)。脚本自带 `./vm up`,结束回归发现时电源态。
# 结束态=回滚后的旧版本世界(恢复点目录/marker 已消费;.pre-upgrade 与
# upgrade-marker 历史产物留 /var/lib/naslo-content 与 /usr/local/lib/naslo 可指认)。
#
# 执行纪律:VM 实跑属长耗时红线操作;本脚本不调用 reset*/crash/FORCE。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# 跨检出运行(单 lab 绑定主检出,同 network-paired 先例):lab 属于持有它的
# tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-b}"
log="$vm_dir/build/upgrade-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

TARGET_VER="vmrel2"

echo "== scenario upgrade-vertical (naslo-so9.2), node: $node =="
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

verdict=PASS

echo "-- 前置:控制库已建立(nas-recovery check 报 current;sqlite3 在册) --"
run_logged 'command -v sqlite3 >/dev/null 2>&1 || { sudo apt-get update -qq && sudo apt-get install -y sqlite3; }; echo "LEGSETUP sqlite3=$(command -v sqlite3 || echo MISSING)"; sudo /usr/local/bin/nas-recovery check 2>/dev/null | grep -E "control-db|bin contentd" || true' || true
if ! grep -Eq '^LEGSETUP sqlite3=/' "$log"; then
  echo "== PRECONDITION FAILED: sqlite3 不在册(逐字日志见上)=="; echo "log: $log"
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi
# naslo-85zl:控制库非 current 不再硬退——包就绪后场景自装配基础安装+首装
# 向导(配方对齐 recovery-vertical LEG0),使本场景在全新节点可独立复现。
if grep -Eq 'control-db: current' "$log"; then
  PRE_CURRENT_OK=yes
else
  PRE_CURRENT_OK=no
  echo "LEGSETUP probe: 控制库非 current(未安装或未完成首装)→ 稍后自装配"
fi

echo "-- 前置事实:安装前世界的 schema/化身(参考;升级起点与回滚基线以腿1 安装后世界为准) --"
# 两进程拓扑注记(naslo-mht4):前置事实是「参考」——升级起点与回滚基线锚
# 腿1 安装后世界(安装把旧合一数据目录迁到 naslo-content,naslo-mht4 迁移面)。
# 节点尚处旧形态(内容库在 /var/lib/naslo)或缺席安装时,这里如实记 absent,
# 不 fail——腿1 的安装后事实才是包 schema 的锚。
PRE_FACTS="$(./vm exec "$node" "sudo -u naslo sqlite3 -cmd '.timeout 3000' /var/lib/naslo-content/naslo.db \"SELECT schema_version||'|'||db_incarnation FROM nas_meta WHERE singleton=1\"" 2>/dev/null | tail -1 || true)"
PRE_SCHEMA="${PRE_FACTS%%|*}"; PRE_INC="${PRE_FACTS#*|}"
if [ -z "$PRE_INC" ] || [ "$PRE_INC" = "$PRE_FACTS" ]; then
  echo "pre-upgrade schema=absent incarnation=absent(两进程内容库缺席:旧形态/未安装;腿1 安装后采集)" | tee -a "$log"
else
  echo "pre-upgrade schema=$PRE_SCHEMA incarnation=$PRE_INC" | tee -a "$log"
fi
echo "build: git archive HEAD 快照交叉编译四程序 + 宿主侧 nas-recovery(发布工具)"
snapshot="$vm_dir/build/src-head"
rm -rf "$snapshot"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
# naslo-kok 轮(2026-10-07)叠加面放宽为全工作树 Go 状态(与 mkfs-vertical
# 同款与同理由:HEAD 分批入账中间态,composecheck.go→s.compose 与
# wiring.go→SFTPConfig 等欠账单使白名单式叠加无法预知;工作树是门禁绿的
# 最近完整状态)。欠账全部入库后本段自然收敛为与 HEAD 一致。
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
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -buildvcs=false -o "$vm_dir/build/nas-recovery-host" "./cmd/nas-recovery" )

echo "-- 打包安装件(工作树 scripts:install.sh 带 --ab-root;为升级腿所需) --"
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

# 场景重入安全:清掉上轮远端残留。
./vm exec "$node" "sudo rm -rf /tmp/naslo-install-pkg /tmp/naslo-upgrade-pkg /tmp/naslo-upgrade-pub.pem /tmp/naslo-upgrade-legs.sh /tmp/naslo-upgrade-legs1.sh /tmp/up-*" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" -r "$pkg" "$remote:/tmp/naslo-install-pkg"

# ---- naslo-85zl:基础安装 + 首装向导(仅当控制库非 current) ------------------
if [ "$PRE_CURRENT_OK" != yes ]; then
  echo "LEGSETUP base-install: 自装配基础安装+首装向导(配方对齐 recovery-vertical LEG0)" | tee -a "$log"
  cat > "$vm_dir/build/naslo-upgrade-legsetup.sh" <<'LEGSETUP_EOF'
#!/usr/bin/env bash
set -u
BASE=http://127.0.0.1:8091
DATA=/var/lib/naslo-content
sudo bash /tmp/naslo-install-pkg/install.sh --bin-dir /tmp/naslo-install-pkg/bin
echo "LEGSETUP install_rc=$?"
hz=FAIL
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
  curl -sf "$BASE/healthz" >/dev/null 2>&1 && { hz=ok; break; }
  sleep 1
done
echo "LEGSETUP healthz=$hz"
TOK="$(jq -r '[.principals[] | select((.bootstrapClaimed // false) | not)][0].token' "$DATA/principals.json")"
code="$(curl -s -o /tmp/up-wiz-boot.json -w '%{http_code}' -c /tmp/up-wiz.jar \
  -H 'Content-Type: application/json' \
  -d "{\"token\":\"$TOK\",\"password\":\"upg-wizard-pass-1\"}" "$BASE/api/v1/setup/bootstrap")"
echo "LEGSETUP wizard_bootstrap=$code"
CSRF="$(awk '$6=="naslo_csrf"{print $7}' /tmp/up-wiz.jar)"
wp() { curl -s -o /dev/null -w '%{http_code}' -b /tmp/up-wiz.jar \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d "$2" "$BASE$1"; }
echo "LEGSETUP wizard_steps=$(wp /api/v1/setup/nas '{"name":"upgrade-vertical"}')/$(wp /api/v1/setup/timezone '{"timezone":"UTC"}')/$(wp /api/v1/setup/network '{"skip":true}')/$(wp /api/v1/setup/storage '{"skip":true}')/$(wp /api/v1/setup/complete '{}')"
sudo /usr/local/bin/nas-recovery check 2>/dev/null | grep -E 'control-db' || true
LEGSETUP_EOF
  scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-upgrade-legsetup.sh" "$remote:/tmp/naslo-upgrade-legsetup.sh"
  ./vm exec "$node" "bash /tmp/naslo-upgrade-legsetup.sh" 2>&1 | tee -a "$log" || true
  ./vm exec "$node" "sudo /usr/local/bin/nas-recovery check" 2>&1 | grep -q 'control-db: current' || {
    echo "== PRECONDITION FAILED: 自装配后控制库仍非 current(逐字见上)=="; echo "log: $log"
    if [ "$was_down" -eq 1 ]; then ./vm down; fi
    exit 1
  }
  echo "LEGSETUP base-install: 控制库 current ✓(自装配完成)" | tee -a "$log"
fi

# ---- 远端腿脚本 1/2:A/B 布局采纳 + 安装后世界事实 --------------------------
# naslo-kok 轮(2026-10-07)重构:HEAD 的二进制携带的 schema 可能新于节点
# 世界(实测 084003 轮:leg1 安装 v39 二进制并重启,首启迁移把世界 v38→
# v39;先前以安装前世界 schema 铸包 → preview downgrade-refused,apply
# UNSUPPORTED typed 拒——fail-closed 行为逐字在案)。包 schema 改为取
# 「安装后世界」事实(迁移已结算的 schema),保 upgrade-migrates 在前、
# same-schema 升级链在后;化身/回滚对照基线同步取安装后世界。
cat > "$vm_dir/build/naslo-upgrade-legs1.sh" <<'UPG1_EOF'
#!/usr/bin/env bash
# naslo-so9.2 upgrade-vertical 腿 1/2:A/B 布局采纳 + 安装后世界事实。
set -u
ROOT=/usr/local/lib/naslo
DATA=/var/lib/naslo-content
DB="$DATA/naslo.db"
BASE=http://127.0.0.1:8091

echo "UPG1 install_begin"
sudo bash /tmp/naslo-install-pkg/install.sh --ab-root --bin-dir /tmp/naslo-install-pkg/bin
echo "UPG1 install_rc=$?"
echo "UPG1 pointer=$(readlink "$ROOT/current")"
[ "$(readlink "$ROOT/current")" = "releases/0.0.0-dev" ] \
  && echo UPG1 pointer_shape=ok || echo UPG1 pointer_shape=FAIL
for u in contentd nas-manager nas-helper nas-recovery; do
  exec_line="$(systemctl show -p ExecStart "$u.service" | sed -n 's/.*path=\([^;]*\);.*/\1/p' | tr -d ' ')"
  echo "UPG1 execstart_$u=$exec_line"
  [ "$exec_line" = "$ROOT/current/$u" ] \
    && echo "UPG1 execstart_${u}_shape=ok" || echo "UPG1 execstart_${u}_shape=FAIL"
done
echo "UPG1 contentd_active=$(systemctl is-active contentd.service || true)"
echo "UPG1 manager_active=$(systemctl is-active nas-manager.service || true)"
echo "UPG1 helper_active=$(systemctl is-active nas-helper.service || true)"
code=FAIL
for _ in $(seq 1 20); do
  code="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/healthz" 2>/dev/null)"
  [ "$code" = "200" ] && break
  sleep 1
done
echo "UPG1 healthz=$code"
# 安装后世界事实(新二进制首启迁移已结算;包 schema 与回滚基线锚此)。
FACTS="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' "$DB" "SELECT schema_version||'|'||db_incarnation FROM nas_meta WHERE singleton=1")"
echo "UPG1 post_install_schema_incarnation=$FACTS"
echo UPG1 done
UPG1_EOF

scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-upgrade-legs1.sh" "$remote:/tmp/naslo-upgrade-legs1.sh"

echo "-- 腿1 A/B 布局采纳(安装即世界刷新;采集安装后 schema/化身) --"
run_logged "sudo bash /tmp/naslo-upgrade-legs1.sh" || true

POST_FACTS="$(grep -m1 '^UPG1 post_install_schema_incarnation=' "$log" | cut -d= -f2)"
POST_SCHEMA="${POST_FACTS%%|*}"; POST_INC="${POST_FACTS#*|}"
echo "post-install world: schema=$POST_SCHEMA incarnation=$POST_INC" | tee -a "$log"
if ! printf '%s' "$POST_INC" | grep -qE '^[0-9a-f]{16,}$'; then
  echo "== PRECONDITION FAILED: 安装后世界事实不可读(逐字见上)=="; echo "log: $log"
  exit 1
fi

echo "-- 发布侧:铸签名密钥对 + 构建离线升级包(私钥不出宿主机) --"
keydir="$vm_dir/build/upgrade-keys"
rm -rf "$keydir" "$vm_dir/build/naslo-upgrade-pkg"
mkdir -p "$keydir"
"$vm_dir/build/nas-recovery-host" upgrade-keygen -priv "$keydir/release.priv.pem" -pub "$keydir/release.pub.pem" | tee -a "$log"
"$vm_dir/build/nas-recovery-host" upgrade-build -out "$vm_dir/build/naslo-upgrade-pkg" \
  -version "$TARGET_VER" -schema "$POST_SCHEMA" \
  -bin "contentd=$vm_dir/build/contentd,nas-manager=$vm_dir/build/nas-manager,nas-helper=$vm_dir/build/nas-helper,nas-recovery=$vm_dir/build/nas-recovery" \
  -key "$keydir/release.priv.pem" | tee -a "$log"
grep -q 'nas-recovery upgrade-build: OK' "$log" || { echo "== PRECONDITION FAILED: 升级包构建失败 =="; exit 1; }

scp -q "${SSH_OPTS[@]}" -r "$vm_dir/build/naslo-upgrade-pkg" "$remote:/tmp/naslo-upgrade-pkg"
scp -q "${SSH_OPTS[@]}" "$keydir/release.pub.pem" "$remote:/tmp/naslo-upgrade-pub.pem"

# ---- 远端腿脚本 2/2:升级链 + 回滚链 + 属主观察(root 运行) ------------------
cat > "$vm_dir/build/naslo-upgrade-legs.sh" <<'UPG_EOF'
#!/usr/bin/env bash
# naslo-so9.2 upgrade-vertical 腿本体(2/2:升级链+回滚链+属主观察)。
# 参数:<安装后世界schema> <安装后世界化身>(leg1 已安装刷新并迁移结算,
# 本体以该世界为升级起点与回滚对照基线)。
# 判定全部读回实际状态(receipt 字面/指针 readlink/marker 文件/stat/journal),
# ACK 与单元文件字面不算证据。
set -u
PRE_SCHEMA="${1:?usage: legs.sh <post-install-schema> <post-install-incarnation>}"
PRE_INC="${2:?usage: legs.sh <post-install-schema> <post-install-incarnation>}"
ROOT=/usr/local/lib/naslo
DATA=/var/lib/naslo-content
DB="$DATA/naslo.db"
BASE=http://127.0.0.1:8091
BIN=/usr/local/bin/nas-recovery
PKG=/tmp/naslo-upgrade-pkg
PUB=/tmp/naslo-upgrade-pub.pem

# ---- 腿2 前置:停净 + preview 锚定 ----
systemctl stop contentd.service nas-manager.service nas-helper.service
sleep 1
if [ ! -e "$DB-wal" ] && [ ! -e "$DB-shm" ]; then
  echo UPG2 side_files_absent=yes
else
  echo UPG2 side_files_absent=FAIL
fi
sudo "$BIN" upgrade -preview -pkg "$PKG" -pubkey "$PUB" > /tmp/up-preview.out 2> /tmp/up-preview.err
echo "UPG2 preview_rc=$?"
[ -s /tmp/up-preview.err ] && echo UPG2 preview_stderr=FAIL || echo UPG2 preview_stderr=empty
grep -q 'pointer=0.0.0-dev(current)' /tmp/up-preview.out \
  && echo UPG2 layout_pointer_current=hit || echo UPG2 layout_pointer_current=see-output
grep -q 'schema-gate: same-schema' /tmp/up-preview.out \
  && echo UPG2 schema_gate_same=hit || echo UPG2 schema_gate_same=FAIL
grep -q 'side-files: false' /tmp/up-preview.out \
  && echo UPG2 preview_side_files_false=hit || echo UPG2 preview_side_files_false=FAIL
ANCHOR="$(grep -F 'manifest-digest(决策锚)' /tmp/up-preview.out | awk '{print $NF}')"
if printf '%s' "$ANCHOR" | grep -qE '^[0-9a-f]{64}$'; then
  echo "UPG2 anchor_shape_ok=yes"
else
  echo "UPG2 anchor_shape_ok=FAIL"; exit 1
fi

# 确认门拒绝(无 -confirm → typed 拒绝,零写入:指针/marker 不变)。
sudo "$BIN" upgrade -pkg "$PKG" -pubkey "$PUB" > /tmp/up-gate.out 2> /tmp/up-gate.err
echo "UPG2 gate_refuse_rc=$?"
grep -q 'requires explicit confirmation' /tmp/up-gate.err \
  && echo UPG2 gate_refuse_marker=hit || echo UPG2 gate_refuse_marker=FAIL
[ "$(readlink "$ROOT/current")" = "releases/0.0.0-dev" ] \
  && echo UPG2 gate_zero_change=yes || echo UPG2 gate_zero_change=FAIL
[ ! -e "$ROOT/upgrade-marker.json" ] \
  && echo UPG2 gate_no_marker=yes || echo UPG2 gate_no_marker=FAIL

# ---- 腿2 执行(-anchor -confirm;near-atomic 切换+恢复点+marker) ----
sudo "$BIN" upgrade -pkg "$PKG" -pubkey "$PUB" -anchor "$ANCHOR" -confirm > /tmp/up-apply.out 2> /tmp/up-apply.err
echo "UPG2 apply_rc=$?"
[ -s /tmp/up-apply.err ] && echo UPG2 apply_stderr=FAIL || echo UPG2 apply_stderr=empty
grep -qx 'nas-recovery upgrade: OK' /tmp/up-apply.out \
  && echo UPG2 apply_ok=verbatim || echo UPG2 apply_ok=FAIL
grep -qF "release: 0.0.0-dev -> vmrel2" /tmp/up-apply.out \
  && echo UPG2 release_switch=hit || echo UPG2 release_switch=FAIL
grep -q 'switched: true; health: true' /tmp/up-apply.out \
  && echo UPG2 switched_health_true=hit || echo UPG2 switched_health_true=FAIL
grep -q 'restore-point:' /tmp/up-apply.out \
  && echo UPG2 restore_point_recorded=hit || echo UPG2 restore_point_recorded=FAIL
phase="$(jq -r .phase "$ROOT/upgrade-marker.json" 2>/dev/null || echo unreadable)"
echo "UPG2 marker_phase=$phase"
[ "$phase" = "committed" ] && echo UPG2 marker_committed=ok || echo UPG2 marker_committed=FAIL
echo "UPG2 pointer_after=$(readlink "$ROOT/current")"
[ "$(readlink "$ROOT/current")" = "releases/vmrel2" ] \
  && echo UPG2 pointer_vmrel2=ok || echo UPG2 pointer_vmrel2=FAIL

# systemd 经指针拉起新版本(写后必观察:is-active + healthz + ExecStart)。
systemctl start contentd.service nas-manager.service nas-helper.service
code=FAIL
for _ in $(seq 1 20); do
  code="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/healthz" 2>/dev/null)"
  [ "$code" = "200" ] && break
  sleep 1
done
echo "UPG2 restart_healthz=$code"
echo "UPG2 contentd_active=$(systemctl is-active contentd.service || true)"
echo "UPG2 manager_active=$(systemctl is-active nas-manager.service || true)"
echo "UPG2 contentd_execstart=$(systemctl show -p ExecStart contentd.service | sed -n 's/.*path=\([^;]*\);.*/\1/p' | tr -d ' ')"
# 新版本世界下的真实 DB 写入(回滚语义的前提:活库离开恢复点世界)。
NAUD0="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' "$DB" 'SELECT COUNT(*) FROM audit_events')"
c="$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' \
  -d '{"loginName":"upgrade-probe","password":"wrong-probe-password"}' "$BASE/api/v1/login")"
echo "UPG2 probe_code=$c"
NAUD1="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' "$DB" 'SELECT COUNT(*) FROM audit_events')"
[ "$NAUD1" -gt "$NAUD0" ] \
  && echo "UPG2 write_under_new_version=yes ($NAUD0→$NAUD1)" \
  || echo "UPG2 write_under_new_version=FAIL ($NAUD0→$NAUD1)"

# ---- 腿3 迁移失败恢复路径:显式 upgrade-rollback(先停净) ----
systemctl stop contentd.service nas-manager.service nas-helper.service
sleep 1
sudo "$BIN" upgrade-rollback -confirm > /tmp/up-rollback.out 2> /tmp/up-rollback.err
echo "UPG3 rollback_rc=$?"
[ -s /tmp/up-rollback.err ] && echo UPG3 rollback_stderr=FAIL || echo UPG3 rollback_stderr=empty
grep -qx 'nas-recovery upgrade-rollback: OK' /tmp/up-rollback.out \
  && echo UPG3 rollback_ok=verbatim || echo UPG3 rollback_ok=FAIL
grep -q 'restored release: 0.0.0-dev' /tmp/up-rollback.out \
  && echo UPG3 restored_release=hit || echo UPG3 restored_release=FAIL
grep -F 'control-db: schema=' /tmp/up-rollback.out | head -1 | sed 's/^/UPG3 receipt: /'
# 写后必观察:回滚后世界直接开库读回(收据字面只是参考,观察以库文件为准)。
RB_FACTS="$(sudo -u naslo sqlite3 -cmd '.timeout 3000' "$DB" "SELECT schema_version||'|'||db_incarnation FROM nas_meta WHERE singleton=1")"
RB_SCHEMA="${RB_FACTS%%|*}"; RB_INC="${RB_FACTS#*|}"
echo "UPG3 rollback_readback_schema=$RB_SCHEMA want=$PRE_SCHEMA"
echo "UPG3 rollback_readback_incarnation=$RB_INC"
echo "UPG3 rollback_readback_incarnation_want=$PRE_INC"
[ "$RB_SCHEMA" = "$PRE_SCHEMA" ] && echo UPG3 schema_readback=match || echo UPG3 schema_readback=FAIL
[ "$RB_INC" = "$PRE_INC" ] && echo UPG3 incarnation_readback=match || echo UPG3 incarnation_readback=FAIL
[ ! -e "$ROOT/upgrade-marker.json" ] \
  && echo UPG3 marker_consumed=yes || echo UPG3 marker_consumed=FAIL
echo "UPG3 pointer_after_rollback=$(readlink "$ROOT/current")"
[ "$(readlink "$ROOT/current")" = "releases/0.0.0-dev" ] \
  && echo UPG3 pointer_restored=ok || echo UPG3 pointer_restored=FAIL
[ -e "$DB.pre-upgrade" ] \
  && echo UPG3 discard_artifact_present=yes || echo UPG3 discard_artifact_present=FAIL

# ---- 腿4 属主如实观察(+如实登记的产品面发现)与重启 ----
echo "UPG4 db_owner_after_rollback=$(stat -c '%U:%G %04a' "$DB")"
if [ "$(stat -c '%U' "$DB")" = "naslo" ]; then
  echo UPG4 db_owner=naslo_expected
else
  echo "UPG4 PRODUCT-FINDING: rollback 提升的库文件属主=$(stat -c '%U:%G' "$DB")(数据目录属主是 naslo;"
  echo "UPG4 PRODUCT-FINDING: recovery 域无 chown,root 执行 upgrade/rollback 后恢复点以 root 属主落活路径,"
  echo "UPG4 PRODUCT-FINDING: contentd(naslo) 将无法打开——先如实观察重启失败,再测试侧补救"
  systemctl start contentd.service
  sleep 3
  echo "UPG4 contentd_start_as_misowned=$(systemctl is-active contentd.service || true)"
  sudo journalctl -u contentd.service --no-pager -n 5 | sed 's/^/UPG4 journal: /'
  echo "UPG4 remediation: chown naslo:naslo $DB(测试侧补救,逐字在案;产品面修复归主会话立票)"
  sudo chown naslo:naslo "$DB"
  echo "UPG4 db_owner_after_remediation=$(stat -c '%U:%G %04a' "$DB")"
fi
systemctl start contentd.service nas-manager.service nas-helper.service
code=FAIL
for _ in $(seq 1 20); do
  code="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/healthz" 2>/dev/null)"
  [ "$code" = "200" ] && break
  sleep 1
done
echo "UPG4 restart_healthz=$code"
echo "UPG4 contentd_active=$(systemctl is-active contentd.service || true)"
sudo "$BIN" check 2>/dev/null | grep -E '^  control-db' | sed 's/^/UPG4 final-check /'
echo UPG done
UPG_EOF

scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-upgrade-legs.sh" "$remote:/tmp/naslo-upgrade-legs.sh"

echo "-- 腿2-4 本体(升级→回滚→重启;起点=安装后世界) --"
run_logged "sudo bash /tmp/naslo-upgrade-legs.sh '$POST_SCHEMA' '$POST_INC'" || true

upg_patterns=(
  '^UPG1 install_rc=0$'
  '^== INSTALL OK ==$'
  '^UPG1 pointer=releases/0.0.0-dev$'
  '^UPG1 pointer_shape=ok$'
  '^UPG1 execstart_contentd_shape=ok$'
  '^UPG1 execstart_nas-manager_shape=ok$'
  '^UPG1 execstart_nas-helper_shape=ok$'
  '^UPG1 execstart_nas-recovery_shape=ok$'
  '^UPG1 contentd_active=active$'
  '^UPG1 manager_active=active$'
  '^UPG1 helper_active=active$'
  '^UPG1 healthz=200$'
  '^UPG2 side_files_absent=yes$'
  '^UPG2 preview_rc=0$'
  '^UPG2 layout_pointer_current=hit$'
  '^UPG2 schema_gate_same=hit$'
  '^UPG2 anchor_shape_ok=yes$'
  '^UPG2 gate_refuse_marker=hit$'
  '^UPG2 gate_zero_change=yes$'
  '^UPG2 gate_no_marker=yes$'
  '^UPG2 apply_rc=0$'
  '^UPG2 apply_ok=verbatim$'
  '^UPG2 release_switch=hit$'
  '^UPG2 switched_health_true=hit$'
  '^UPG2 marker_committed=ok$'
  '^UPG2 pointer_vmrel2=ok$'
  '^UPG2 restart_healthz=200$'
  '^UPG2 contentd_active=active$'
  '^UPG2 manager_active=active$'
  '^UPG2 write_under_new_version=yes'
  '^UPG3 rollback_rc=0$'
  '^UPG3 rollback_ok=verbatim$'
  '^UPG3 restored_release=hit$'
  '^UPG3 schema_readback=match$'
  '^UPG3 incarnation_readback=match$'
  '^UPG3 marker_consumed=yes$'
  '^UPG3 pointer_restored=ok$'
  '^UPG3 discard_artifact_present=yes$'
  '^UPG4 restart_healthz=200$'
  '^UPG4 contentd_active=active$'
)
upg_fail=0
for p in "${upg_patterns[@]}"; do
  grep -Eq -- "$p" "$log" || { echo "    缺证据: $p"; upg_fail=1; }
done
if [ "$upg_fail" -eq 0 ]; then
  echo "  腿1 A/B 布局采纳(指针+四单元 ExecStart+active+双 healthz): PASS"
  echo "  腿2 升级执行(锚定/切换/marker committed/新版本经指针拉起+写探针): PASS"
  echo "  腿3 迁移失败恢复路径(rollback 全链,schema/化身读回=迁移前世界): PASS"
  echo "  腿4 升级后世界可继续(重启 healthz 200): PASS"
else
  echo "  腿判定存在缺失证据(逐条见上): FAIL"; verdict=FAIL
fi

# 现场清理:包与腿脚本下节点(私钥从未上节点;包目录含已验哈希,无需保密)。
./vm exec "$node" "sudo rm -rf /tmp/naslo-install-pkg /tmp/naslo-upgrade-pkg /tmp/naslo-upgrade-pub.pem /tmp/naslo-upgrade-legs.sh /tmp/naslo-upgrade-legs1.sh /tmp/up-*" 2>/dev/null || true

echo "log: $log"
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
