#!/usr/bin/env bash
# remotemount-vertical.sh — naslo-yao / naslo-d3z.4 remotemount(NFS/CIFS 客户端
# 侧)Provider 真机执行腿 VM 场景(可执行验收合同;编写轮不执行)。
#
# ⚠ 执行需用户指令:本场景操作真实 KVM 节点(启停 systemd 服务、写
#   /etc/exports.d、改 smb.conf 标记块、真实挂载、rpc.nfsd 0/3 断连注入)。
#   按 tests/vm/AGENTS.md,./vm up 与一切节点内特权动作仅在本轮任务确有
#   需要、且用户明确指示时执行。本场景不触数据盘、不调 reset*/crash/FORCE。
#
# doc.go 承诺出处(internal/providers/remotemount/doc.go):
#   「commands.go:mount.nfs/umount.nfs/mount.cifs/umount 经 executil 编译期
#   命令类…全部效果发出型(CancelSafe=false):挂载/卸载被杀时效果范围不可
#   证明,按三态纪律重新观察,永不盲重试」;
#   「observe.go:写后必观察——/proc/self/mountinfo…以及有界可达性探针」;
#   「credentials.go:CIFS 凭据裁决——秘密只走 stdin(PASSWD_FD=0),绝不进
#   argv/env/磁盘」;
#   「断连/重连(§5.1 单独观察的证据分离):服务死而条目仍在——已挂载≠可达」。
#   v4 全链已归 nfsv4-vertical.sh(README 登记),本场景不重复;本场景补
#   CIFS 全链(容器腿已钉分诊表,VM 复钉系统层)与 NFS v3 Provider 竖切。
#
# 解析面/分诊面已钉(引用既有 golden 与票面实测,本场景不复做钉死;2026-10-06):
#   internal/providers/remotemount/testdata/mountinfo-cifs.golden
#     (fstype token = cifs;选项带 username=(无密码);默认即 soft)
#   internal/providers/remotemount/testdata/mountinfo-nfs3.golden
#     (源字段保留挂载时书写形态;fstype token = nfs(v3);mountport=20048)
#   票 naslo-d3z.4 实测分诊表:mount 失败恒 exit 32(缺挂载点 exit 1 唯一
#   例外);error(13)=凭据被拒(错密码与密码带换行同文本)/error(2)=共享不
#   存在/error(22)=选项无效(含 PASSWD_FD 经 -o 传递漏进内核)/NFS 未导出
#   路径也是 "access denied by server"/umount 忙:nfs-utils exit 16 vs
#   util-linux exit 32;stderr 不携带密码。
#
# 实现一腿登一腿:本脚本是可执行的验收合同,不是占位注释——每条腿的判词与
# 命令形状是「实现时逐字能跑」的形状(与 mount.go 的
# 意图校验→写前观察→效果→写后观察结算链同形)。Provider 产品接线每落地一腿,
# 执行轮即按本合同逐字核对并登一腿;判词不为未实现的腿打折。
#
# 单节点形态:nas-a(nas-core)自服务端自客户端(loopback 经节点自身 lab IP,
# 源字段书写形态与 golden 注入口径一致);断连注入 = smbd stop / rpc.nfsd 0,
# 重连注入 = smbd start / rpc.nfsd 3(d3z.4 票评论实测过的机制)。
#
# 前置:
#   - golden nas-core:smbd/nfs-kernel-server 已装、初始 stopped+disabled,
#     /etc/exports 为空(README「初始状态」表);systemd 单元 rpcbind/
#     rpc-statd/nfs-server 自带。缺 golden 先按 tests/vm/README 构建。
#   - cifs-utils 不保证在 golden:载荷内 `command -v mount.cifs` 缺则
#     apt 安装(逐字在案;后续 golden 纳入后成为幂等快速路径)。
#   - 内存/磁盘预飞:`./vm up` 自带内存预飞;本场景不触数据盘。
#   - 结束态:smbd/nfs-server 回 stopped、smb.conf/exports 标记块移除、
#     测试用户移除(teardown 尽力而为; pristine 路径 = world restore)。
#
# 腿清单(4 腿,逐腿 LEGn_RESULT: PASS/FAIL):
#   腿1 CIFS 导入→读写→观察:服务端自备(smb.conf 标记块 share + smbpasswd
#       测试用户,写后必观察 testparm/active)→ printf|PASSWD_FD=0 mount.cifs
#       → mountinfo fstype=cifs + vers=3.1.1(主键=挂载点+fstype,源字段
#       逐字在案不做全等判定)→ 写入读回 → stat -f 探针 ≤5s;
#   腿2 CIFS 凭据通道与分诊:错密码 → error(13) exit 32 且 stderr 不含密码
#       → 密码带尾部换行经 PASSWD_FD=0 → 同 error(13)(通道不剥换行实机
#       复钉)→ 共享不存在 → error(2) → PASSWD_FD 经 -o → error(22) →
#       缺挂载点 → exit 1(唯一非 32 例外);
#   腿3 CIFS 断连→重连:stop smbd → mountinfo 条目仍在(已挂载≠可达)→
#       读 → "Host is down"(默认 soft)→ start smbd → 同条目回读逐字一致
#       → umount(util-linux;cifs 腿)→ mountinfo 无条目;
#   腿4 NFS v3 导入→读写→断连→重连(裁剪自 nfsv4-vertical v3 面):exports
#       标记片段 + rpcbind/nfs-server start → vers=3 挂载 → mountinfo
#       fstype=nfs(=mountinfo-nfs3.golden token)→ 写读 → 未导出路径
#       "access denied by server" → rpc.nfsd 0 → 硬挂载探针 exit 124 +
#       软挂载 EIO → rpc.nfsd 3 → 回读恢复 → umount + exports 移除;
#   teardown(trap,不计判词):umount 尽力 + 服务回 stopped + 配置/用户复原
#       + 复核无远程族条目(nfs|nfs4|cifs)。
#
# 判词:宿主侧仅按日志逐字 grep LEGn_RESULT(不转述),总判词
# VERDICT: PASS/FAIL;载荷与日志逐字存档 tests/vm/build/。
#
# 预计时长:lab 已运行约 4~8 分钟(含 apt/cifs-utils 幂等快速路径与
# rpc.nfsd 重启宽限预算 ≤180s 兜底);lab 关机态另加 ./vm up(约 1 分钟)。
#
# 用法:tests/vm/scenarios/remotemount-vertical.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
node="${1:-nas-a}"
log="$vm_dir/build/remotemount-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

echo "== scenario remotemount-vertical (naslo-yao / naslo-d3z.4), node: $node =="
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

# 每轮随机测试口令(只进本场景与日志;d3z.4 票面测试口令同性质,非秘密)。
test_pass="rmp-$(date +%s)-$RANDOM-$RANDOM"

# 载荷生成:宿主只注入 SRV_IP/RMC_PASS/节点名三行,其余逐字为载荷本体,
# 原样存档 build/(口令入日志属测试夹具,同 nfsv4-vertical 取证口径)。
remote_script="$vm_dir/build/remotemount-remote-$(date +%Y%m%d-%H%M%S).sh"
{
  echo "SRV_IP='${ip}'"
  echo "RMC_PASS='${test_pass}'"
  echo "NASLO_NODE='${node}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-yao remotemount 执行腿 — 节点内载荷(由 remotemount-vertical.sh 生成,root 执行)----
# shellcheck shell=bash
# 判词逐字:LEGn_RESULT: PASS/FAIL;每条断言 [ok]/[FAIL] + 逐字证据。
set -u

export SRV_IP RMC_PASS

PASS=0; FAIL=0; LEG_BASE=0
ok(){ PASS=$((PASS+1)); printf '  [ok] %s\n' "$*"; }
no(){ FAIL=$((FAIL+1)); printf '  [FAIL] %s\n' "$*"; }
note(){ printf '  [note] %s\n' "$*"; }

# run <desc> <want_rc> <cmd…>:执行并逐字存档输出,rc 与期望一致才算过。
run(){ local d="$1" w="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  [ -n "$out" ] && printf '%s\n' "$out"
  if [ "$rc" -eq "$w" ]; then ok "$d (rc=$rc)"; else no "$d (rc=$rc != want=$w)"; fi
  return 0; }

# expect_stdout <desc> <want> <cmd…>:stdout 逐字等值断言(写后必观察)。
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

# triage <desc> <want_rc> <ERE> <cmd…>:rc 与 stderr 形态双断言(分诊表复钉)。
triage(){ local d="$1" w="$2" pat="$3"; shift 3
  local out rc
  out=$("$@" 2>&1); rc=$?
  printf '%s\n' "$out"
  if [ "$rc" -eq "$w" ] && printf '%s\n' "$out" | grep -qE -- "$pat"; then
    ok "$d (rc=$rc + stderr 形态在案)"
  else
    no "$d (rc=$rc != want=$w 或 stderr 不含 '$pat')"
  fi
  return 0; }

leg_begin(){ LEG_BASE=$FAIL; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }

mnt_line(){ awk -v mp="$1" '$5==mp' /proc/self/mountinfo; }
fstype_of(){ mnt_line "$1" | awk '{for(i=1;i<=NF;i++) if($i=="-"){print $(i+1); exit}}'; }
source_of(){ mnt_line "$1" | awk '{for(i=1;i<=NF;i++) if($i=="-"){print $(i+2); exit}}'; }

# probe_expect_timeout <预算秒> <挂载点> <desc>:硬挂载上有界探针,预算外
# 必须 exit 124(进程级收场 — observe.go 有界探针的存在理由)。
probe_expect_timeout(){ local t="$1" mp="$2" d="$3" rc
  timeout "$t" stat -f "$mp" >/dev/null 2>&1; rc=$?
  if [ "$rc" -eq 124 ]; then ok "$d: exit 124"; else no "$d: rc=$rc 期望 124"; fi
  return 0; }

# cifs_try <挂载点> <共享> <选项> <密码前缀函数>:统一 PASSWD_FD=0 通道。
cifs_try(){ local mp="$1" share="$2" opt="$3" pwmode="$4"
  case "$pwmode" in
    exact)  printf '%s' "$RMC_PASS" ;;
    newline) printf '%s\n' "$RMC_PASS" ;;
    wrong)  printf '%s' "definitely-wrong-pass" ;;
  esac | PASSWD_FD=0 mount.cifs //"${SRV_IP}"/"$share" "$mp" -o "$opt"
}

# smbpasswd_register:smbpasswd -s 双行 stdin 口令登记(RMC_PASS 环境导出)。
# shellcheck disable=SC2329  # 作为 run 实参,shellcheck 看不见间接调用
smbpasswd_register(){ printf '%s\n%s\n' "$RMC_PASS" "$RMC_PASS" | smbpasswd -s -a nasloc; }

# cifs_try_optfd:PASSWD_FD 经 -o 传递的反面样本(stdin 备密码避免交互提示)。
# shellcheck disable=SC2329  # 作为 triage 实参,shellcheck 看不见间接调用
cifs_try_optfd(){ printf '%s' "x" | mount.cifs "//${SRV_IP}/smbshare" /mnt/rmtry4 -o "vers=3.1.1,user=nasloc,PASSWD_FD=0"; }

SMBCONF=/etc/samba/smb.conf
EXPORTS_FILE=/etc/exports.d/remotemount-vertical.exports
MP_CIFS=/mnt/rmcifs
MP_NFS=/mnt/rmnfs
MP_NFS_SOFT=/mnt/rmnfssoft

# shellcheck disable=SC2329  # trap cleanup EXIT 回调,shellcheck 看不见间接调用
cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  local mp
  for mp in "$MP_CIFS" "$MP_NFS" "$MP_NFS_SOFT" /mnt/rmtry1 /mnt/rmtry2 /mnt/rmtry3 /mnt/rmtry4 /mnt/rmtry5; do
    if mountpoint -q "$mp" 2>/dev/null; then
      timeout 20 umount -f "$mp" >/dev/null 2>&1 || timeout 20 umount -l "$mp" >/dev/null 2>&1 || true
    fi
    rmdir "$mp" 2>/dev/null || true
  done
  systemctl stop nfs-server.service >/dev/null 2>&1 || true
  systemctl stop rpc-statd.service >/dev/null 2>&1 || true
  systemctl stop smbd.service >/dev/null 2>&1 || true
  sed -i '/^# BEGIN naslo-rmvertical$/,/^# END naslo-rmvertical$/d' "$SMBCONF" 2>/dev/null || true
  rm -f "$EXPORTS_FILE"
  exportfs -ra >/dev/null 2>&1 || true
  rm -rf /srv/smbshare /srv/rmnfs
  id -u nasloc >/dev/null 2>&1 && userdel -r nasloc >/dev/null 2>&1 || true
  echo "-- teardown 后写后观察 --"
  if grep -Eq ' - (nfs|nfs4|cifs) ' /proc/self/mountinfo 2>/dev/null; then
    echo "  残留远程挂载(逐字): "
    grep -E ' - (nfs|nfs4|cifs) ' /proc/self/mountinfo
  else
    echo "  mountinfo 无远程族(nfs|nfs4|cifs)条目"
  fi
  echo "  smbd: $(systemctl is-active smbd.service 2>&1)"
  echo "  nfs-server: $(systemctl is-active nfs-server.service 2>&1)"
  echo "  smb.conf 标记块: $(grep -c 'naslo-rmvertical' "$SMBCONF" 2>/dev/null || true) 处(应为 0)"
  echo "  exports 片段: $([ -e "$EXPORTS_FILE" ] && echo 仍存在 || echo 已移除)"
  echo "TEARDOWN_DONE"
}
trap cleanup EXIT

echo "== 节点环境(逐字) =="
echo "kernel: $(uname -r)"
echo "node: ${NASLO_NODE}"
echo "SRV_IP: ${SRV_IP}"
echo "mount.nfs: $(mount.nfs -V 2>&1 | head -1)"
echo "mount.cifs 在册: $(command -v mount.cifs || echo 缺)"

# ---------------- 腿1:CIFS 导入→读写→观察 ----------------
leg_begin "腿1 CIFS 导入→读写→观察(单节点自服务端;PASSWD_FD=0 通道)"
run "cifs-utils 在册(缺则 apt 安装,逐字在案)" 0 bash -c 'command -v mount.cifs >/dev/null 2>&1 || DEBIAN_FRONTEND=noninteractive apt-get install -y cifs-utils'
run "场景 share 登记幂等清理" 0 sed -i '/^# BEGIN naslo-rmvertical$/,/^# END naslo-rmvertical$/d' "$SMBCONF"
run "服务端目录与用户建立" 0 bash -c 'mkdir -p /srv/smbshare && chmod 0777 /srv/smbshare && id -u nasloc >/dev/null 2>&1 || useradd -m nasloc'
run "smbpasswd 测试用户登记" 0 smbpasswd_register
cat >> "$SMBCONF" <<'SMBCONF_EOF'

# BEGIN naslo-rmvertical
# teardown 移除本块(sed 按 BEGIN/END 整行锚定,标记行不带尾注)
[smbshare]
   path = /srv/smbshare
   read only = no
   guest ok = no
   valid users = nasloc
# END naslo-rmvertical
SMBCONF_EOF
echo "-- smb.conf 标记块(testparm -s 写后必观察) --"
run "testparm 配置有效" 0 testparm -s
run "systemctl start smbd" 0 systemctl start smbd.service
run "smbd active(写后必观察)" 0 systemctl is-active --quiet smbd.service
mkdir -p "$MP_CIFS"
run "CIFS 导入: PASSWD_FD=0 mount.cifs vers=3.1.1(恰一次效果)" 0 cifs_try "$MP_CIFS" smbshare "vers=3.1.1,user=nasloc" exact
line="$(mnt_line "$MP_CIFS")"
if [ -z "$line" ]; then
  no "mountinfo 无 $MP_CIFS 条目(mount exit 0 而无条目=结果不明,绝不结算 — mount.go 裁决)"
else
  printf '    mountinfo: %s\n' "$line"
  if [ "$(fstype_of "$MP_CIFS")" = "cifs" ] && printf '%s\n' "$line" | grep -q 'vers=3\.1\.1'; then
    ok "mountinfo: fstype=cifs + vers=3.1.1(形态=testdata/mountinfo-cifs.golden;主键=挂载点+fstype)"
  else
    no "mountinfo fstype/选项不符"
  fi
  src="$(source_of "$MP_CIFS")"
  printf '    source(逐字): %s\n' "$src"
  if [ "$src" = "//$SRV_IP/smbshare" ]; then
    ok "源字段保留挂载书写形态(//IP/share;不做源全等判定之外的假设)"
  else
    no "源字段书写形态异常"
  fi
fi
write_through "导入写(CIFS)" "$MP_CIFS/evidence.txt" "naslo-rmcifs-evidence"
expect_stdout "写后必观察: 回读逐字一致" "naslo-rmcifs-evidence" cat "$MP_CIFS/evidence.txt"
run "可达性探针 stat -f(≤5s,CancelSafe=true 观察形态)" 0 timeout 5 stat -f "$MP_CIFS"
leg_end "LEG1_RESULT:"

# ---------------- 腿2:CIFS 凭据通道与分诊 ----------------
leg_begin "腿2 CIFS 凭据通道与分诊(d3z.4 实测表复钉;PASSWD_FD 是环境变量通道)"
mkdir -p /mnt/rmtry1 /mnt/rmtry2 /mnt/rmtry3 /mnt/rmtry4
triage "错密码 → error(13) exit 32(错密码与密码带换行同文本)" 32 'mount error\(13\): Permission denied' \
  cifs_try /mnt/rmtry1 smbshare "vers=3.1.1,user=nasloc" wrong
triage "密码带尾部换行经 PASSWD_FD=0 → 同 error(13)(通道不剥换行 — credentials.go 裁决实机复钉)" 32 'mount error\(13\): Permission denied' \
  cifs_try /mnt/rmtry2 smbshare "vers=3.1.1,user=nasloc" newline
triage "共享不存在 → error(2)" 32 'mount error\(2\): No such file or directory' \
  cifs_try /mnt/rmtry3 noshare "vers=3.1.1,user=nasloc" exact
triage "PASSWD_FD 经 -o 传递 → error(22)(漏进内核:Unknown parameter — doc.go 实测;stdin 备密码避免提示)" 32 'mount error\(22\): Invalid argument' \
  cifs_try_optfd
rmdir /mnt/rmnoexist 2>/dev/null || true
triage "缺挂载点 → exit 1(唯一非 32 例外:Couldn't chdir;PASSWD_FD 备密码免提示)" 1 "Couldn't chdir to /mnt/rmnoexist" \
  cifs_try /mnt/rmnoexist smbshare "vers=3.1.1,user=nasloc" wrong
out="$(cifs_try /mnt/rmtry1 smbshare "vers=3.1.1,user=nasloc" wrong 2>&1 || true)"
if printf '%s' "$out" | grep -qF "definitely-wrong-pass"; then
  no "stderr 回显密码(违反钉死记录)"
else
  ok "stderr 不携带密码(钉死记录复核)"
fi
for mp in /mnt/rmtry1 /mnt/rmtry2 /mnt/rmtry3 /mnt/rmtry4; do
  if [ -n "$(mnt_line "$mp")" ]; then no "分诊尝试 $mp 意外挂载成功(残留,须清理)"; fi
done
note "四次分诊尝试均应失败,上方 mountinfo 复核为零残留"
rmdir /mnt/rmtry1 /mnt/rmtry2 /mnt/rmtry3 /mnt/rmtry4 2>/dev/null || true
leg_end "LEG2_RESULT:"

# ---------------- 腿3:CIFS 断连→重连(已挂载≠可达) ----------------
leg_begin "腿3 CIFS 断连→重连(证据分离:服务死而条目仍在)"
run "断连注入: systemctl stop smbd" 0 systemctl stop smbd.service
if [ -n "$(mnt_line "$MP_CIFS")" ]; then
  ok "服务死而 mountinfo 条目仍在(已挂载≠可达 — §5.1 单独观察)"
else
  no "断连后 mountinfo 条目消失(与钉死记录不符)"
fi
out="$(timeout 30 cat "$MP_CIFS/evidence.txt" 2>&1)"; rc=$?
printf '    输出(逐字): %s\n' "$out"
if [ "$rc" -ne 0 ] && printf '%s\n' "$out" | grep -q 'Host is down'; then
  ok "断连读 → EHOSTDOWN「Host is down」(CIFS 默认 soft,rc=$rc)"
else
  no "断连读形态不符(rc=$rc)"
fi
run "重连注入: systemctl start smbd" 0 systemctl start smbd.service
run "smbd active(写后必观察)" 0 systemctl is-active --quiet smbd.service
expect_stdout "重连恢复: 同条目回读逐字一致(≤60s)" "naslo-rmcifs-evidence" timeout 60 cat "$MP_CIFS/evidence.txt"
run "umount(CIFS 腿=util-linux umount,doc.go 分诊)" 0 umount "$MP_CIFS"
if [ -n "$(mnt_line "$MP_CIFS")" ]; then
  no "拆卸后 mountinfo 仍有条目"
else
  ok "拆卸后必观察: mountinfo 无条目"
fi
leg_end "LEG3_RESULT:"

# ---------------- 腿4:NFS v3 导入→读写→断连→重连(裁剪自 nfsv4-vertical) ----------------
leg_begin "腿4 NFS v3 Provider 竖切(fstype token=nfs,形态=mountinfo-nfs3.golden)"
run "systemctl start rpcbind.service" 0 systemctl start rpcbind.service
run "systemctl start nfs-server.service" 0 systemctl start nfs-server.service
run "nfs-server active(写后必观察)" 0 systemctl is-active --quiet nfs-server.service
mkdir -p /srv/rmnfs /etc/exports.d
printf 'naslo-rmnfs-content\n' > /srv/rmnfs/evidence.txt
cat > "$EXPORTS_FILE" <<'EXPORTS_EOF'
/srv/rmnfs *(rw,sync,no_subtree_check,no_root_squash)
EXPORTS_EOF
echo "-- $EXPORTS_FILE(逐字) --"; cat "$EXPORTS_FILE"
run "exportfs -ra 装载场景导出" 0 exportfs -ra
mkdir -p "$MP_NFS" "$MP_NFS_SOFT"
run "v3 导入: mount -t nfs -o vers=3,nolock" 0 mount -t nfs -o vers=3,nolock "${SRV_IP}":/srv/rmnfs "$MP_NFS"
line="$(mnt_line "$MP_NFS")"
if [ -z "$line" ]; then
  no "mountinfo 无 $MP_NFS 条目(写后必观察失败)"
else
  printf '    mountinfo: %s\n' "$line"
  if [ "$(fstype_of "$MP_NFS")" = "nfs" ]; then
    ok "fstype token = nfs(v3;=mountinfo-nfs3.golden;主键=挂载点+fstype)"
  else
    no "fstype token 不符: '$(fstype_of "$MP_NFS")'"
  fi
  printf '    source(逐字): %s\n' "$(source_of "$MP_NFS")"
fi
write_through "v3 写入" "$MP_NFS/rw.txt" "naslo-rmnfs-write"
expect_stdout "v3 写后必观察: 回读逐字一致" "naslo-rmnfs-write" cat "$MP_NFS/rw.txt"
mkdir -p /mnt/rmtry5
triage "未导出路径 → access denied by server(EXPORT_ABSENT 只认 reason-given)" 32 'access denied by server' \
  mount -t nfs -o vers=3,nolock "${SRV_IP}":/srv/nope /mnt/rmtry5
rmdir /mnt/rmtry5 2>/dev/null || true
run "软挂载 v3 导入: vers=3,soft,nolock,timeo=5,retrans=2" 0 \
  mount -t nfs -o vers=3,soft,nolock,timeo=5,retrans=2 "${SRV_IP}":/srv/rmnfs "$MP_NFS_SOFT"
run "断连注入: rpc.nfsd 0" 0 rpc.nfsd 0
if [ -n "$(mnt_line "$MP_NFS")" ]; then
  ok "服务死而 mountinfo 条目仍在(已挂载≠可达)"
else
  no "断连后 mountinfo 条目消失"
fi
probe_expect_timeout 5 "$MP_NFS" "硬挂载探针 timeout 5(进程级收场)"
out="$(timeout 60 cat "$MP_NFS_SOFT/rw.txt" 2>&1)"; rc=$?
printf '    输出(逐字): %s\n' "$out"
if [ "$rc" -ne 0 ] && printf '%s\n' "$out" | grep -q 'Input/output error'; then
  ok "断连软挂载读 → EIO 族(rc=$rc)"
else
  no "断连软挂载读形态不符(rc=$rc)"
fi
run "重连注入: rpc.nfsd 3" 0 rpc.nfsd 3
expect_stdout "重连恢复: 硬挂载回读逐字一致(≤180s 兜底)" "naslo-rmnfs-content" timeout 180 cat "$MP_NFS/evidence.txt"
expect_stdout "重连恢复: 软挂载回读逐字一致" "naslo-rmnfs-write" timeout 180 cat "$MP_NFS_SOFT/rw.txt"
run "umount 软挂载" 0 umount "$MP_NFS_SOFT"
run "umount 硬挂载" 0 umount "$MP_NFS"
run "exports 片段移除" 0 bash -c "rm -f '$EXPORTS_FILE' && exportfs -ra"
leg_end "LEG4_RESULT:"

echo
echo "remote summary: ok=$PASS fail=$FAIL"
exit 0
REMOTE_PAYLOAD_EOF
} > "$remote_script"

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
scp "${SSH_OPTS[@]}" "$remote_script" "$remote:/tmp/naslo-remotemount-remote.sh"

echo "-- run: sudo bash /tmp/naslo-remotemount-remote.sh --"
set +e
./vm exec "$node" "sudo bash /tmp/naslo-remotemount-remote.sh" 2>&1 | tee "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "rm -f /tmp/naslo-remotemount-remote.sh"

# 判词:逐字 grep LEGn_RESULT(必判清单)。
verdict=PASS
declare -a legs=(
  "LEG1_RESULT:|腿1 CIFS 导入→读写→观察(PASSWD_FD=0 通道 + mountinfo 主键)"
  "LEG2_RESULT:|腿2 CIFS 凭据通道与分诊(error 13/2/22 + exit 1 例外 + stderr 无密码)"
  "LEG3_RESULT:|腿3 CIFS 断连→重连(已挂载≠可达 + Host is down + 恢复)"
  "LEG4_RESULT:|腿4 NFS v3 Provider 竖切(导入/读写/断连/重连 + access denied)"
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
