#!/usr/bin/env bash
# naslo-c753 VM 腿:naslo-tnh5 单实例护栏 bind-mount 文件级别名实机观察。
# 单测(internal/sqlite/instancelock_test.go TestFileLevelAliasOpenRefused)用
# os.Link 钉了 hardlink 形态;bind-mount(单文件挂载使同一库 inode 有第二条
# 路径)锁语义同构但需真宿主挂载,单测不可达——本腿补真挂载形态。
#
# 被测事实(internal/sqlite/instancelock.go,词形以该文件为准;两进程形态
# naslo-mht4:护栏对 contentd/nas-manager 同构生效,本腿钉 contentd 腿):
#   - 护栏第一腿:锁文件 <db>.instance.lock 的排他 flock,同路径第二打开
#     拒绝消息为 "another process holds this control database"(路径腿);
#   - 护栏第二腿(naslo-tnh5):库主文件 inode 上的排他 flock,别名路径
#     第二打开拒绝消息为 "another holder already flocks this database
#     file's inode; an alias path (hardlink or single-file bind mount)
#     cannot open a second control plane"(别名腿)。
#   - contentd 启动失败把 Open 错误打到 stderr(errs.Error() 形态
#     "<CODE>: <message>",main.go "contentd: %v" 前缀 + wiring.go
#     "contentd: open control database: %w" 包装),退出码 1;reason
#     DB_FILE_ALIAS_HELD 只在 error Details,不进 stderr——别名腿与路径腿
#     以两条消息的原文差异区分(见腿2/腿3 断言)。
#
# 四腿(判词以日志逐字标记为准,全部远端输出逐字 tee 进证据日志):
#   腿1 别名成型:/srv/naslo-alias/naslo.db 经 mount --bind 指到控制库
#       /var/lib/naslo-content/naslo.db——findmnt 挂载表在册,两路径 stat 读回
#       同一 (dev,ino) 身份对(写后必观察,不取信 mount 退出码);
#   腿2 别名双开被拒:经 -data-dir 别名路径起第二个 contentd → 退出码 1,
#       stderr 含 "INSTANCE_HELD:" 与别名腿消息原文;incumbent
#       contentd.service 全程 active(拒绝非破坏);
#   腿3 对照(两腿可分辨):同路径(-data-dir /var/lib/naslo-content)第二打开同样
#       退出码 1,但 stderr 是路径腿消息 "another process holds this
#       control database"——证明腿2 命中的是别名腿,不是通用路径拒绝;
#   腿4 现场恢复:卸载别名挂载(挂载表读回消失)、清别名目录与 stderr
#       产物,incumbent healthz 仍 200(真库不动,导入零触碰同款纪律)。
#
# 判词:前置(节点已装两进程形态且 contentd.service active,二进制含 naslo-tnh5
# 护栏——identity 指纹比对归证据轮)失败=总判词 FAIL;四条腿逐腿
# PASS/FAIL(逐字标记)+ 总判词 VERDICT: PASS/FAIL。日志路径见输出。
#
# 用法:tests/vm/scenarios/instancelock-bindmount-alias-vertical.sh [nas-a]
# 前置:节点已按 scripts/install.sh 装好两进程形态且 contentd.service active(如
# install.sh/recovery-vertical.sh 跑过的节点;本脚本不安装不卸载不重建
# world)。脚本自带 `./vm up`(发现关机则拉起,结束时回归发现时的电源态)。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/instancelock-bindmount-alias-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

echo "== scenario instancelock-bindmount-alias-vertical (naslo-c753), node: $node =="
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

# 场景腿脚本(宿主机生成,逐字 tee 进日志)。
cat > "$vm_dir/build/naslo-alias-legs.sh" <<'LOCK_EOF'
#!/usr/bin/env bash
# naslo-c753 观察腿本体(root 运行)。判据全部读回实测:stat 身份对、
# findmnt 挂载表、第二 contentd 的退出码与 stderr 逐字、incumbent 存活与
# healthz;mount/umount 退出码与单元文件字面都不算证据。
set -u

DB=/var/lib/naslo-content/naslo.db
ALIAS_DIR=/srv/naslo-alias
ALIAS_DB=$ALIAS_DIR/naslo.db
ERR=/tmp/naslo-alias-second-contentd.stderr
ERR_SAMEPATH=/tmp/naslo-samepath-second-contentd.stderr

echo "LOCK service=$(systemctl is-active contentd.service || true)"
echo "LOCK db=$(stat -c '%d:%i %s' "$DB" 2>/dev/null || echo absent)"

# 场景重入安全:清上轮残留(挂载先卸载再删目录,幂等)。
umount "$ALIAS_DB" 2>/dev/null || true
rm -rf "$ALIAS_DIR" "$ERR" "$ERR_SAMEPATH"

# findmnt --target 在路径自身非挂载点时打印最近父挂载点且退出码 0——
# 必须比对 TARGET 列与路径本身,退出码不算证据。
alias_mounted() { # alias_mounted → yes | no
  local mnt
  mnt="$(findmnt -rn -o TARGET --target "$ALIAS_DB" 2>/dev/null || true)"
  [ "$mnt" = "$ALIAS_DB" ] && echo yes || echo no
}

# ---- 腿1 别名成型(单文件 bind-mount:同一库 inode 两条路径) ----
mkdir -p "$ALIAS_DIR"
touch "$ALIAS_DB" # bind-mount 目标必须是已存在的常规文件
mount --bind "$DB" "$ALIAS_DB" 2>/dev/null || true
src_id="$(stat -c '%d:%i' "$DB" 2>/dev/null || echo absent)"
alias_id="$(stat -c '%d:%i' "$ALIAS_DB" 2>/dev/null || echo absent)"
echo "LOCK1 identity_src=$src_id"
echo "LOCK1 identity_alias=$alias_id"
echo "LOCK1 findmnt_target=$(alias_mounted)"
[ "$(alias_mounted)" = "yes" ] \
  && echo "LOCK1 bindmount=present" || echo "LOCK1 bindmount=FAIL"
[ "$src_id" != "absent" ] && [ "$src_id" = "$alias_id" ] \
  && echo "LOCK1 same_inode=yes" || echo "LOCK1 same_inode=FAIL"

# ---- 腿2 别名双开被拒(typed INSTANCE_HELD,DB_FILE_ALIAS_HELD 腿) ----
/usr/local/bin/contentd serve -data-dir "$ALIAS_DIR" >"$ERR" 2>&1
rc=$?
echo "LOCK2 exit=$rc"
echo "LOCK2 stderr_begin"
cat "$ERR"
echo "LOCK2 stderr_end"
grep -q 'INSTANCE_HELD:' "$ERR" \
  && echo "LOCK2 refusal_typed=yes" || echo "LOCK2 refusal_typed=FAIL"
grep -q "flocks this database file's inode" "$ERR" \
  && echo "LOCK2 refusal_alias_leg=yes" || echo "LOCK2 refusal_alias_leg=FAIL"
[ "$(systemctl is-active contentd.service 2>/dev/null)" = "active" ] \
  && echo "LOCK2 incumbent_still_active=yes" || echo "LOCK2 incumbent_still_active=FAIL"

# ---- 腿3 对照:同路径第二打开走路径腿(两腿消息可分辨) ----
/usr/local/bin/contentd serve -data-dir /var/lib/naslo-content >"$ERR_SAMEPATH" 2>&1
rc2=$?
echo "LOCK3 samepath_exit=$rc2"
echo "LOCK3 samepath_stderr_begin"
cat "$ERR_SAMEPATH"
echo "LOCK3 samepath_stderr_end"
grep -q 'INSTANCE_HELD:' "$ERR_SAMEPATH" \
  && echo "LOCK3 samepath_refusal_typed=yes" || echo "LOCK3 samepath_refusal_typed=FAIL"
grep -q 'another process holds this control database' "$ERR_SAMEPATH" \
  && echo "LOCK3 samepath_refusal_pathleg=yes" || echo "LOCK3 samepath_refusal_pathleg=FAIL"

# ---- 腿4 现场恢复:卸载别名、清产物,incumbent 真库不动 ----
umount "$ALIAS_DB" 2>/dev/null || true
if [ "$(alias_mounted)" = "no" ]; then
  rm -rf "$ALIAS_DIR"
  echo "LOCK4 alias_unmounted=yes"
else
  echo "LOCK4 alias_unmounted=FAIL"
fi
rm -f "$ERR" "$ERR_SAMEPATH"
if bash -c 'exec 3<>/dev/tcp/127.0.0.1/8091 && printf "GET /healthz HTTP/1.0\r\n\r\n" >&3 && head -1 <&3' 2>/dev/null | grep -q 200; then
  echo "LOCK4 healthz=200"
else
  echo "LOCK4 healthz=FAIL"
fi
[ "$(systemctl is-active contentd.service 2>/dev/null)" = "active" ] \
  && echo "LOCK4 incumbent_active=yes" || echo "LOCK4 incumbent_active=FAIL"
echo LOCK done
LOCK_EOF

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

# 场景自身重入安全:清掉上轮可能残留的远端腿脚本与别名现场。
./vm exec "$node" "rm -f /tmp/naslo-alias-legs.sh; sudo umount /srv/naslo-alias/naslo.db 2>/dev/null; sudo rm -rf /srv/naslo-alias /tmp/naslo-alias-second-contentd.stderr /tmp/naslo-samepath-second-contentd.stderr" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" "$vm_dir/build/naslo-alias-legs.sh" "$remote:/tmp/naslo-alias-legs.sh"

verdict=PASS

echo "-- 前置:安装形态在册(contentd.service active + 控制库在场;不满足即 FAIL) --"
run_logged 'systemctl is-active contentd.service || true; sudo stat -c "PRECOND db=%n size=%s" /var/lib/naslo-content/naslo.db || echo "PRECOND db=absent"; systemctl cat contentd.service 2>/dev/null | grep -E "^ExecStart=|^User=" || true' || true
if ! ./vm exec "$node" 'systemctl is-active contentd.service' 2>/dev/null | grep -q '^active$'; then
  echo "== PRECONDITION FAILED: contentd.service 未在运行(节点未安装或未启动;本脚本不代装)=="
  echo "log: $log"
  ./vm exec "$node" "rm -f /tmp/naslo-alias-legs.sh" 2>/dev/null || true
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi
if ! ./vm exec "$node" 'sudo test -s /var/lib/naslo-content/naslo.db' 2>/dev/null; then
  echo "== PRECONDITION FAILED: 控制库 /var/lib/naslo-content/naslo.db 缺席或为空 =="
  echo "log: $log"
  ./vm exec "$node" "rm -f /tmp/naslo-alias-legs.sh" 2>/dev/null || true
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
  exit 1
fi

echo "-- 腿1-4 观察本体 --"
run_logged "sudo bash /tmp/naslo-alias-legs.sh" || true

lock_patterns=(
  '^LOCK1 bindmount=present$'
  '^LOCK1 same_inode=yes$'
  '^LOCK2 exit=1$'
  '^LOCK2 refusal_typed=yes$'
  '^LOCK2 refusal_alias_leg=yes$'
  '^LOCK2 incumbent_still_active=yes$'
  '^LOCK3 samepath_exit=1$'
  '^LOCK3 samepath_refusal_typed=yes$'
  '^LOCK3 samepath_refusal_pathleg=yes$'
  '^LOCK4 alias_unmounted=yes$'
  '^LOCK4 healthz=200$'
  '^LOCK4 incumbent_active=yes$'
)
lock_fail=0
for p in "${lock_patterns[@]}"; do
  grep -Eq -- "$p" "$log" || { echo "    缺证据: $p"; lock_fail=1; }
done
if [ "$lock_fail" -eq 0 ]; then
  echo "  腿1 别名成型(bind-mount 在册 + 两路径同 (dev,ino) 读回): PASS"
  echo "  腿2 别名双开被拒(exit=1 + INSTANCE_HELD + 别名腿消息原文,incumbent 不受扰): PASS"
  echo "  腿3 对照(同路径走路径腿消息,两腿可分辨): PASS"
  echo "  腿4 现场恢复(挂载卸净 + healthz 200 + incumbent active): PASS"
else
  echo "  腿判定存在缺失证据(逐条见上): FAIL"; verdict=FAIL
fi

# 现场清理:腿脚本下节点;别名现场已在腿4 卸净,这里兜底一次。
./vm exec "$node" "rm -f /tmp/naslo-alias-legs.sh; sudo umount /srv/naslo-alias/naslo.db 2>/dev/null; sudo rm -rf /srv/naslo-alias /tmp/naslo-alias-second-contentd.stderr /tmp/naslo-samepath-second-contentd.stderr" 2>/dev/null || true

echo "log: $log"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (4/4 legs, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上;若 stderr 出现 listen/端口冲突字样=节点二进制早于 naslo-tnh5,先 deploy 再跑) =="
fi

# 现场恢复:发现关机态则回归关机态(单 lab,礼貌让出)。
if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
