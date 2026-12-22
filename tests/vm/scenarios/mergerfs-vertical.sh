#!/usr/bin/env bash
# mergerfs-vertical.sh — naslo-yao / naslo-d3z.3 mergerfs Provider 真机执行腿
# VM 场景(可执行验收合同;编写轮不执行)。
#
# ⚠ 执行需用户指令:本场景操作真实 KVM 节点(apt 安装、FUSE 挂载、写
#   /etc/fstab 标记块)。按 tests/vm/AGENTS.md,一切节点内特权动作仅在本轮
#   任务确有需要、且用户明确指示时执行。
#   本场景零破坏性:mergerfs 聚合既有目录(§5.1「后端先聚合文件树」,doc.go
#   「不碰盘、零擦除」),分支目录建在根文件系统,不触任何数据盘,无
#   NASLO_STORAGE_ACK 门;teardown 复原 fstab/目录。
#
# doc.go 承诺出处(internal/providers/mergerfs/doc.go):
#   「挂载/卸载动词、fstab 词形与实机竖切归 tests/vm 腿;域执行面对该布局
#   typed UNSUPPORTED(create_redundant.go,不冒充支持)」;
#   「生产实现原生 listxattr/getxattr(不经子进程)」的原生读路径真实挂载
#   竖切归 tests/vm 腿(xattr.go);
#   「版本自报不可信:--version 输出 vunknown…版本判定以包管理器记录为准」。
#
# 解析面已钉(引用既有 golden,本场景不复做解析钉死;testdata/ 2026-10-06):
#   internal/providers/mergerfs/testdata/mergerfs-mountinfo-default.golden
#     (默认 source="0:1" 内部序号——不是分支列表!)
#   internal/providers/mergerfs/testdata/mergerfs-mountinfo-fsname.golden
#     (设 fsname= 后 source 换成 fsname 值)
#   internal/providers/mergerfs/testdata/mergerfs-xattr.golden
#     (user.mergerfs.* 配置族:branches 带 =RW/srcmounts/minfreespace/version)
#
# 实现一腿登一腿:本脚本是可执行的验收合同,不是占位注释——每条腿的判词与
# 命令形状是「实现时逐字能跑」的形状。Provider 执行面每落地一腿,执行轮即按
# 本合同逐字核对并登一腿;判词不为未实现的腿打折。
#
# 前置:
#   - golden nas-core;节点可出网(NAT):mergerfs 不进 golden,场景内
#     `apt-get install mergerfs attr`(Debian trixie 自带 mergerfs
#     2.40.2-5 = 解析钉死版;版本硬钉,漂移即红——先复钉解析面再改判词)。
#   - 内存/磁盘预飞:`./vm up` 自带内存预飞;本场景不触数据盘。
#
# 腿清单(4 腿,逐腿 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与受控安装:apt 安装 mergerfs+attr → dpkg-query 版本硬钉
#       2.40.2-5(包管理器为准,doc.go 裁决)→ `mergerfs --version`
#       「vunknown」自报不可信形态复钉 → 分支目录建立;
#   腿2 挂载与观察面(默认形态):mergerfs 挂载 → mountinfo fstype=
#       fuse.mergerfs + source 为「数字:数字」内部序号(绝不从 source 解析
#       分支)→ .mergerfs 伪文件是文件不是目录 → getfattr 配置族
#       (branches 带 =RW/srcmounts/minfreespace/fsname="0:1"/version 逐字在案);
#   腿3 写入读回+分支落盘:聚合写读逐字 → 分支目录其一可见落盘(分支在
#       挂载表不可见,落盘裁决走分支目录本身)→ df 容量如实记录(方案面
#       不承诺字节)→ umount → mountinfo 无条目(拆卸后必观察);
#   腿4 fsname= 词形与 fstab 词形:fsname= 重挂 → source=fsname 值
#       (=mergerfs-mountinfo-fsname.golden 形态)→ /etc/fstab 标记块登记
#       fuse.mergerfs 词形 → `mount <mp>`(经 fstab)→ 观察 → 卸载 → 复原;
#   teardown(trap,不计判词):umount 尽力 + fstab 标记块移除 + 目录移除
#       + 复核无 fuse.mergerfs 条目。
#
# 判词:宿主侧仅按日志逐字 grep LEGn_RESULT(不转述),总判词
# VERDICT: PASS/FAIL;载荷与日志逐字存档 tests/vm/build/。
#
# 预计时长:lab 已运行约 3~6 分钟(apt 为主);lab 关机态另加 ./vm up。
#
# 用法:tests/vm/scenarios/mergerfs-vertical.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/mergerfs-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

echo "== scenario mergerfs-vertical (naslo-yao / naslo-d3z.3), node: $node =="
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
  # 单 lab 纪律:lab 已在运行就不再 ./vm up(同 smb-vertical.sh)。
  echo "lab already running: skipping ./vm up"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

# 载荷生成:宿主只注入节点名一行,其余逐字为载荷本体。
remote_script="$vm_dir/build/mergerfs-remote-$(date +%Y%m%d-%H%M%S).sh"
{
  echo "NASLO_NODE='${node}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-yao mergerfs 执行腿 — 节点内载荷(由 mergerfs-vertical.sh 生成,root 执行)----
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

expect_stdout(){ local d="$1" want="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  printf '    输出(逐字): %s\n' "$out"
  if [ "$rc" -eq 0 ] && [ "$out" = "$want" ]; then ok "$d"; else no "$d (rc=$rc 或内容不符)"; fi
  return 0; }

write_through(){ local d="$1" path="$2" tok="$3"
  printf '%s\n' "$tok" > "$path"; local rc=$?
  if [ "$rc" -eq 0 ]; then ok "$d"; else no "$d (rc=$rc)"; fi
  return 0; }

has(){ printf '%s\n' "$2" | grep -qE -- "$1"; }

leg_begin(){ LEG_BASE=$FAIL; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }

# mountinfo 投影(nfsv4-vertical 同款;fstype/源字段按「-」分隔段定位)。
mnt_line(){ awk -v mp="$1" '$5==mp' /proc/self/mountinfo; }
fstype_of(){ mnt_line "$1" | awk '{for(i=1;i<=NF;i++) if($i=="-"){print $(i+1); exit}}'; }
source_of(){ mnt_line "$1" | awk '{for(i=1;i<=NF;i++) if($i=="-"){print $(i+2); exit}}'; }

# shellcheck disable=SC2329  # 作为 run 实参与 cleanup 内调用,shellcheck 看不见间接图
umount_mp(){ local mp="$1"
  if umount "$mp" 2>/dev/null; then return 0; fi
  fusermount3 -u "$mp" 2>/dev/null
  return $?; }

MP=/mnt/mfs
MP_FSTAB=/mnt/mfs-fstab
BR0=/srv/mfs-br0
BR1=/srv/mfs-br1

# shellcheck disable=SC2329  # trap cleanup EXIT 回调,shellcheck 看不见间接调用
cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  for mp in "$MP" "$MP_FSTAB"; do
    if mountpoint -q "$mp" 2>/dev/null; then umount_mp "$mp" >/dev/null 2>&1 || true; fi
  done
  sed -i '/^# BEGIN naslo-mergerfs-vertical$/,/^# END naslo-mergerfs-vertical$/d' /etc/fstab 2>/dev/null || true
  rm -rf "$BR0" "$BR1"
  rmdir "$MP" "$MP_FSTAB" 2>/dev/null || true
  echo "-- teardown 后写后观察 --"
  if grep -q 'fuse.mergerfs' /proc/self/mountinfo 2>/dev/null; then
    echo "  残留 mergerfs 挂载(逐字): "
    grep 'fuse.mergerfs' /proc/self/mountinfo
  else
    echo "  mountinfo 无 fuse.mergerfs 条目"
  fi
  if grep -q 'naslo-mergerfs-vertical' /etc/fstab 2>/dev/null; then
    echo "  fstab 标记块残留"
  else
    echo "  fstab 已复原"
  fi
  echo "TEARDOWN_DONE"
}
trap cleanup EXIT

echo "== 节点环境(逐字) =="
echo "kernel: $(uname -r)"
echo "node: ${NASLO_NODE}"

# ---------------- 腿1:前置与受控安装 ----------------
leg_begin "腿1 前置与受控安装(mergerfs 不进 golden;版本以包管理器为准 — doc.go 裁决)"
run "apt 索引刷新" 0 apt-get update
run "mergerfs+attr 安装(Debian trixie 自带)" 0 env DEBIAN_FRONTEND=noninteractive apt-get install -y mergerfs attr
ver="$(dpkg-query -W -f '${Version}' mergerfs 2>/dev/null)"
printf '    mergerfs 包版本(dpkg-query 逐字): %s\n' "$ver"
if [ "$ver" = "2.40.2-5" ]; then
  ok "版本=解析钉死版 2.40.2-5(硬钉;Debian 升版则先复钉解析面再改本判词)"
else
  no "mergerfs 版本漂移: '$ver' ≠ 2.40.2-5(解析 golden 的钉死版)"
fi
echo "-- mergerfs --version(逐字;自报不可信形态复钉) --"
V="$(mergerfs --version 2>&1)"; printf '%s\n' "$V"
if has 'unknown' "$V"; then
  ok "自报 version 含 'unknown'(doc.go:vunknown 形态;版本判定以包管理器为准)"
else
  note "自报形态与钉死记录不同(逐字在案,不判真假)"
fi
run "分支与挂载点目录建立" 0 mkdir -p "$BR0" "$BR1" "$MP" "$MP_FSTAB"
leg_end "LEG1_RESULT:"

# ---------------- 腿2:挂载与观察面(默认形态) ----------------
leg_begin "腿2 挂载与观察面(挂载动词=doc.go 承诺;形态=mergerfs-mountinfo-default.golden)"
run "mergerfs 挂载(默认形态,不设 fsname)" 0 mergerfs -o allow_other,minfreespace=1G "$BR0:$BR1" "$MP"
line="$(mnt_line "$MP")"
if [ -z "$line" ]; then
  no "mountinfo 无 $MP 条目(写后必观察失败)"
else
  printf '    mountinfo: %s\n' "$line"
  if [ "$(fstype_of "$MP")" = "fuse.mergerfs" ]; then
    ok "fstype token = fuse.mergerfs"
  else
    no "fstype token 不符: '$(fstype_of "$MP")'"
  fi
  src="$(source_of "$MP")"
  printf '    source(逐字): %s\n' "$src"
  if printf '%s' "$src" | grep -qE '^[0-9]+:[0-9]+$'; then
    ok "默认 source=内部序号形态「数字:数字」(不是分支列表!挂载表不可见分支 — doc.go 裁决)"
  else
    no "默认 source 非「数字:数字」内部序号形态"
  fi
  if printf '%s' "$src" | grep -q '/srv/'; then
    no "source 携带分支路径(绝不应发生)"
  fi
  if printf '%s\n' "$line" | grep -q 'allow_other'; then ok "super options 含 allow_other"; else no "options 无 allow_other"; fi
fi
if [ -f "$MP/.mergerfs" ] && [ ! -d "$MP/.mergerfs" ]; then
  ok ".mergerfs 伪文件形态(是文件,不是目录 — doc.go 实测)"
else
  no ".mergerfs 形态不符(非文件或成目录)"
fi
echo "-- getfattr -d -m - <MP>/.mergerfs(逐字;键族=testdata/mergerfs-xattr.golden) --"
X="$(getfattr -d -m - "$MP/.mergerfs" 2>&1)"
printf '%s\n' "$X"
if has '^user\.mergerfs\.' "$X"; then
  ok "user.mergerfs.* 配置族在案"
else
  no "未见 user.mergerfs.* 属性"
fi
# 注:getfattr 对绝对路径恒发「Removing leading '/'」stderr 横幅
# (2026-10-07 nas-b 实跑发现;expect_stdout 按 2>&1 合并,横幅会毒化
# 逐字比较)。改用相对路径调用——与 testdata/mergerfs-xattr.golden 的
# 捕获姿势同源(golden 的 # file: 行即相对形态)。
expect_stdout "user.mergerfs.branches(带 =RW 模式形态)" "${BR0}=RW:${BR1}=RW" \
  bash -c 'cd "$1" && exec getfattr --only-values -n user.mergerfs.branches .mergerfs' bash "$MP"
expect_stdout "user.mergerfs.srcmounts" "${BR0}:${BR1}" \
  bash -c 'cd "$1" && exec getfattr --only-values -n user.mergerfs.srcmounts .mergerfs' bash "$MP"
if has '^user\.mergerfs\.minfreespace="[0-9]+"$' "$X"; then
  ok "minfreespace 字节形态在案"
else
  no "minfreespace 形态不符"
fi
if has '^user\.mergerfs\.fsname="0:1"$' "$X"; then
  ok "fsname xattr 默认 \"0:1\"(与挂载表 source 同源)"
else
  no "fsname xattr 默认形态不符"
fi
if has '^user\.mergerfs\.version=' "$X"; then
  note "version xattr 逐字: $(getfattr --only-values -n user.mergerfs.version "$MP/.mergerfs" 2>/dev/null)(不判真假 — doc.go)"
else
  no "version xattr 缺席"
fi
if has '^user\.mergerfs\.category\.create=' "$X" && has '^user\.mergerfs\.func\.getattr=' "$X"; then
  ok "category/func 族键在案(=mergerfs-xattr.golden 键族)"
else
  no "category/func 族键缺失"
fi
leg_end "LEG2_RESULT:"

# ---------------- 腿3:写入读回 + 分支落盘 ----------------
leg_begin "腿3 写入读回+分支落盘(聚合的文件树语义;分支在挂载表不可见 — doc.go)"
write_through "聚合写入" "$MP/w.txt" "naslo-mergerfs-rw"
expect_stdout "聚合回读逐字一致" "naslo-mergerfs-rw" cat "$MP/w.txt"
landed=""
if [ -f "$BR0/w.txt" ]; then landed="$BR0"; fi
if [ -f "$BR1/w.txt" ]; then landed="$landed $BR1"; fi
printf '    落盘分支(逐字):%s\n' "${landed:-无}"
if [ -n "$landed" ]; then
  ok "分支落盘可见(聚合=文件树合并;落盘裁决走分支目录本身)"
else
  no "文件未落在任何分支目录"
fi
echo "-- df -B1 $MP(逐字;容量取决于执行时分支,如实记录不承诺字节 — doc.go) --"
df -B1 "$MP"
run "umount(拆卸动词)" 0 umount_mp "$MP"
if [ -n "$(mnt_line "$MP")" ]; then
  no "拆卸后 mountinfo 仍有条目"
else
  ok "拆卸后必观察: mountinfo 无条目"
fi
leg_end "LEG3_RESULT:"

# ---------------- 腿4:fsname= 词形与 fstab 词形 ----------------
leg_begin "腿4 fsname= 词形与 fstab 词形(形态=mergerfs-mountinfo-fsname.golden)"
run "fsname= 重挂" 0 mergerfs -o allow_other,minfreespace=1G,fsname=naslo-mfs "$BR0:$BR1" "$MP"
src2="$(source_of "$MP")"
printf '    source(逐字): %s\n' "$src2"
if [ "$(fstype_of "$MP")" = "fuse.mergerfs" ] && [ "$src2" = "naslo-mfs" ]; then
  ok "设 fsname= 后 source 换成 fsname 值(=mergerfs-mountinfo-fsname.golden 形态)"
else
  no "fsname= 词形不符(fstype/source 见上)"
fi
fstab_mp="$MP_FSTAB"
if grep -q "^${BR0}:${BR1}[[:space:]]${fstab_mp}[[:space:]]" /etc/fstab 2>/dev/null; then
  note "fstab 已有本场景条目,先移除(幂等重入)"
  sed -i '\|^'"$BR0:$BR1"'[[:space:]]'"$fstab_mp"'[[:space:]]|d' /etc/fstab
fi
{
  echo "# BEGIN naslo-mergerfs-vertical"
  echo "# teardown 移除本块(sed 按 BEGIN/END 整行锚定,标记行不带尾注)"
  echo "${BR0}:${BR1} ${fstab_mp} fuse.mergerfs minfreespace=1G,fsname=naslo-mfs-fstab,allow_other 0 0"
  echo "# END naslo-mergerfs-vertical"
} >> /etc/fstab
echo "-- fstab 标记块(逐字) --"
sed -n '/^# BEGIN naslo-mergerfs-vertical$/,/^# END naslo-mergerfs-vertical$/p' /etc/fstab
run "mount <mp>(经 fstab 装载)" 0 mount "$fstab_mp"
line2="$(mnt_line "$fstab_mp")"
if [ -z "$line2" ]; then
  no "fstab 装载后 mountinfo 无条目(写后必观察失败)"
else
  printf '    mountinfo: %s\n' "$line2"
  if [ "$(fstype_of "$fstab_mp")" = "fuse.mergerfs" ] && [ "$(source_of "$fstab_mp")" = "naslo-mfs-fstab" ]; then
    ok "fstab 词形生效: fstype=fuse.mergerfs + source=fsname 值"
  else
    no "fstab 装载形态不符"
  fi
fi
write_through "fstab 挂载写入" "$fstab_mp/fstab.txt" "naslo-mergerfs-fstab"
expect_stdout "fstab 挂载回读逐字一致" "naslo-mergerfs-fstab" cat "$fstab_mp/fstab.txt"
run "umount fstab 挂载" 0 umount_mp "$fstab_mp"
run "umount fsname 聚合" 0 umount_mp "$MP"
sed -i '/^# BEGIN naslo-mergerfs-vertical$/,/^# END naslo-mergerfs-vertical$/d' /etc/fstab
if grep -q 'naslo-mergerfs-vertical' /etc/fstab 2>/dev/null; then
  no "fstab 标记块未移除"
else
  ok "fstab 复原(标记块已移除)"
fi
leg_end "LEG4_RESULT:"

echo
echo "remote summary: ok=$PASS fail=$FAIL"
exit 0
REMOTE_PAYLOAD_EOF
} > "$remote_script"

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
scp "${SSH_OPTS[@]}" "$remote_script" "$remote:/tmp/naslo-mergerfs-remote.sh"

echo "-- run: sudo bash /tmp/naslo-mergerfs-remote.sh --"
set +e
./vm exec "$node" "sudo bash /tmp/naslo-mergerfs-remote.sh" 2>&1 | tee "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "rm -f /tmp/naslo-mergerfs-remote.sh"

# 判词:逐字 grep LEGn_RESULT(必判清单)。
verdict=PASS
declare -a legs=(
  "LEG1_RESULT:|腿1 前置与受控安装(dpkg 版本硬钉 2.40.2-5 + 自报不可信复钉)"
  "LEG2_RESULT:|腿2 挂载与观察面(fuse.mergerfs + source 内部序号 + xattr 配置族)"
  "LEG3_RESULT:|腿3 写入读回+分支落盘+拆卸"
  "LEG4_RESULT:|腿4 fsname= 词形与 fstab 词形"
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
echo "payload(逐字存档): $remote_script"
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
