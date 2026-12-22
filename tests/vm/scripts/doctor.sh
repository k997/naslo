#!/usr/bin/env bash
# tests/vm 一键体检（只读）：开轮前置检查的脚本化，替代"记着做"。
# 每项输出 OK / WARN / FAIL；FAIL 使退出码为 1（WARN 不影响退出码）。
#
# 检查项：
#   项目身份     —— 域名前缀/网络（与同宿主其它项目的 lab 区分面）
#   内存         —— MemAvailable / swap 占用 / 运行中域内存合计（仅报告）
#   停机标记     —— .last-stop=crash 的节点（world save 将被拒绝）
#   .bak 孤儿    —— restore 轮转出的节点目录备份（占盘，确认无误应删）
#   网络         —— 本 lab 网络定义/激活状态（defined-but-inactive 会让 up/start 失败）
#   盘数一致性   —— 活域数据盘数 vs 节点记录 profile 的档位盘数
#   身份链       —— golden 指纹漂移（节点记录 vs 当前镜像）+ nasd sha + world 一览
#   资源观测     —— 磁盘余量 / CPU steal（物理宿主超卖提示）
#   端口转发     —— 登记 STALE 的隧道
#   backing 链   —— golden/节点盘的 backing 悬空（跨检出绝对路径断裂，naslo-ohwv）
#   worlds       —— 已存世界清单与体积
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

fails=0
ok_line()   { printf '%s\n' "  ✓ $*"; }
warn_line() { printf '%s\n' "  ! $*" >&2; }
fail_line() { printf '%s\n' "  ✗ $*" >&2; fails=1; }

hr
printf '%s\n' "tests/vm doctor  dom_prefix=${NAS_LAB_DOM_PREFIX:-无}  net=$NAS_LAB_NET_NAME ($NAS_LAB_NET_PREFIX.0/24)  runtime=$RUNTIME_DIR"
hr

# ---- 项目身份（与同宿主其它项目 lab 的区分面：域名前缀 + 独立网段）
if [ -n "$NAS_LAB_DOM_PREFIX" ]; then
  ok_line "项目身份: 域名前缀 $NAS_LAB_DOM_PREFIX-  网络 $NAS_LAB_NET_NAME ($NAS_LAB_NET_PREFIX.0/24)"
else
  warn_line "项目身份: 未设域名前缀（NAS_LAB_DOM_PREFIX）——与 Nexora 等同宿主 lab 并存时域名/网段需人工确认互异"
fi

# ---- 内存
avail_mib="$(awk '/MemAvailable/ {print int($2/1024)}' /proc/meminfo)"
swap_used="$(awk '/SwapTotal/ {t=$2} /SwapFree/ {f=$2} END {print int((t-f)/1024)}' /proc/meminfo)"
running_mib=0
if vsh uri >/dev/null 2>&1; then
  while IFS= read -r d; do
    [ -n "$d" ] || continue
    m="$(vsh dominfo "$d" 2>/dev/null | sed -n 's/^Used memory:[[:space:]]*//p' | awk '{print $1}')"
    [ -n "$m" ] && running_mib=$(( running_mib + m / 1024 ))
  done < <(vsh list --name 2>/dev/null)
fi
ok_line "内存: MemAvailable=${avail_mib}MiB  swap已用=${swap_used}MiB  运行中域合计=${running_mib}MiB（up/reset 时按档位自动预飞，<1.2×需求拒绝）"

# ---- 节点级检查（停机标记 / .bak / 盘数 / 身份）；.bak 是备份目录，不按节点检查
node_dirs=()
for d in "$RUNTIME_DIR"/nas-*/ "$RUNTIME_DIR"/fixture-*/; do
  [ -d "$d" ] || continue
  case "$(basename "$d")" in *.bak) continue ;; esac
  is_lab_node "$(basename "$d")" || continue
  node_dirs+=("${d%/}")
done
if [ ${#node_dirs[@]} -eq 0 ]; then
  ok_line "节点: 本 lab 无节点目录（./vm up 创建）"
fi
for d in "${node_dirs[@]}"; do
  n="$(basename "$d")"
  st="$(last_stop_state "$n")"
  if [ "$st" = "crash" ]; then
    fail_line "停机标记: $n = crash — world save 被禁止；./vm start $n && ./vm stop $n 清除"
  elif [ "$st" = "graceful" ]; then
    ok_line "停机标记: $n = graceful"
  else
    ok_line "停机标记: $n = 无（新节点/从未停止，save 前需一次优雅停止）"
  fi
  if [ -d "$d.bak" ]; then
    warn_line ".bak 孤儿: $n.bak ($(du -sh "$d.bak" | cut -f1)) — restore 轮转产物，确认无误后删除"
  fi
  # 盘数一致性：活域 XML 的 diskN 最大序号 vs 记录 profile 的档位盘数
  if domain_exists "$n"; then
    max_extra=0
    for i in $(vsh dumpxml "$(dom_of "$n")" 2>/dev/null | command grep -oE 'disk[0-9]+\.qcow2' | sed 's/disk\([0-9]*\)\.qcow2/\1/' | sort -un); do
      [ "$i" -gt "$max_extra" ] && max_extra=$i
    done
    rec_profile="$(cat "$d/profile" 2>/dev/null || echo '?')"
    rec_disks="$DATA_DISK_COUNT"
    [ -f "$CONFIG_DIR/profiles/$rec_profile.env" ] && \
      rec_disks="$(sed -n 's/^DATA_DISK_COUNT=//p' "$CONFIG_DIR/profiles/$rec_profile.env" | head -1)"
    rec_disks="${rec_disks:-$DATA_DISK_COUNT}"
    if [ "$max_extra" -gt "$rec_disks" ]; then
      warn_line "盘数: $n 活域有 disk$max_extra，记录 profile=$rec_profile 档位为 $rec_disks 盘 — 超出的 persistent 盘重定义会掉（已被护盘拦截），up --profile 需匹配"
    else
      ok_line "盘数: $n 一致（profile=$rec_profile，活域数据盘≤$rec_disks）"
    fi
  fi
  # 身份链：golden 指纹漂移 + nasd/world 一览
  if [ -f "$d/identity" ]; then
    rec_golden="$(identity_get "$n" golden)"
    rec_fp="$(identity_get "$n" golden_fp)"
    now_fp="$(golden_fingerprint "$rec_golden")"
    nasd="$(identity_get "$n" nasd_sha256)"
    world="$(identity_get "$n" world)"
    if [ -n "$rec_fp" ] && [ "$rec_fp" != "$now_fp" ]; then
      warn_line "身份: $n golden[$rec_golden] 指纹漂移（identity=$rec_fp ≠ 当前=$now_fp）— golden 被重建过，节点 OS 盘 backing 内容已过期；证据轮需 reset system + 重建世界"
    else
      ok_line "身份: $n golden=$rec_golden(指纹一致) nasd=${nasd:-未部署} world=${world:-未记录}"
    fi
  else
    warn_line "身份: $n 无 identity（旧世界 — 下次 up 或 save/restore 时补齐）"
  fi
  # OS 盘 backing 存在性（naslo-dys9 qbp6 #12）:overlay 的 backing 指向
  # 已删路径（worktree 清掉后旧 checkout 的 images/ 没了，或 golden 被移
  # 走）时，节点看似在册、qemu-img info 也照读，但 boot/写盘即 ENOENT。
  # 只读检查用 -U（免锁）：运行中域的盘 info 不加 -U 会撞 shared write
  # 锁直接失败。数据盘是空白 qcow2 无 backing,不查。
  if [ -f "$d/system.qcow2" ]; then
    bf="$(qemu-img info -U "$d/system.qcow2" 2>/dev/null | sed -n 's/^backing file:[[:space:]]*//p' | head -1)"
    if [ -z "$bf" ]; then
      ok_line "backing: $n/system.qcow2 无 backing（独立盘）"
    elif [ -e "$bf" ]; then
      ok_line "backing: $n/system.qcow2 ← $bf"
    else
      fail_line "backing: $n/system.qcow2 的 backing 悬空: $bf — 文件不存在，该 OS 盘不可 boot/读写；恢复 backing 路径或 ./vm reset system 重建（golden 切换/迁移同款裁决）"
    fi
  fi
done

# ---- 网络
if vsh uri >/dev/null 2>&1; then
  if vsh net-info "$NAS_LAB_NET_NAME" >/dev/null 2>&1; then
    active="$(vsh net-info "$NAS_LAB_NET_NAME" | sed -n 's/^Active:[[:space:]]*//p' | head -1)"
    if [ "$active" = "yes" ]; then
      ok_line "网络: $NAS_LAB_NET_NAME active"
    else
      fail_line "网络: $NAS_LAB_NET_NAME 已定义未激活 — up/start 会失败；./vm 网络操作或重新 up 触发 net-start"
    fi
  else
    warn_line "网络: $NAS_LAB_NET_NAME 未定义（首次 up 自动创建）"
  fi
else
  warn_line "libvirt 不可达 — 网络与域检查跳过"
fi

# ---- worlds
worlds_root="$RUNTIME_DIR/worlds"
if [ -d "$worlds_root" ]; then
  found=0
  for nd in "$worlds_root"/*/; do
    [ -d "$nd" ] || continue
    node="$(basename "$nd")"
    for wd in "$nd"*/; do
      [ -d "$wd" ] || continue
      found=1
      ok_line "world: $node/$(basename "$wd") ($(du -sh "$wd" | cut -f1))"
    done
  done
  [ "$found" -eq 1 ] || ok_line "worlds: 目录在但为空"
else
  ok_line "worlds: 无（世界就绪点执行 ./vm world save <node> <名>）"
fi

# ---- 磁盘余量 / CPU steal / 端口转发
avail_disk="$(df -Pm "$RUNTIME_DIR" | awk 'NR==2 {print $4}')"
if [ "$avail_disk" -lt 20480 ]; then
  warn_line "磁盘余量: ${avail_disk}MiB（<20G）— world save/restore 与盘写入可能中途失败"
else
  ok_line "磁盘余量: ${avail_disk}MiB"
fi

steal="$(vmstat 1 2 | awk 'NR==2 {for(i=1;i<=NF;i++) c[$i]=i} NR==4 {print $c["st"]}')"
[ -n "$steal" ] || steal=0
if [ "${steal%%.*}" -ge 5 ]; then
  warn_line "CPU steal: ${steal}%（≥5%，物理宿主超卖）— deadline 敏感/耗时分布证据轮建议错峰"
else
  ok_line "CPU steal: ${steal}%"
fi

if [ -d "$RUNTIME_DIR/forwards" ]; then
  found=0
  for pf in "$RUNTIME_DIR/forwards"/*; do
    [ -f "$pf" ] || continue
    found=1
    read -r pid node hp gp < "$pf"
    if kill -0 "$pid" 2>/dev/null; then
      ok_line "转发: 127.0.0.1:$hp → $node:$gp (pid=$pid)"
    else
      warn_line "转发: 127.0.0.1:$hp 登记 STALE（pid=$pid 已退出）— ./vm forward stop $hp 清理"
    fi
  done
  [ "$found" -eq 1 ] || true
fi

hr
# ---- backing 链悬空（naslo-ohwv：golden/节点盘的 backing 指向已删除
#      检出/worktree 时，直到 virsh 启动才炸且报因晦涩；这里提前立判）
backing_bad=0
for q in "$IMAGES_DIR"/*.qcow2 "$RUNTIME_DIR"/*/*.qcow2; do
  [ -f "$q" ] || continue
  bf="$(qemu-img info --output=json "$q" 2>/dev/null | jq -r '."backing-filename" // empty')"
  [ -n "$bf" ] || continue
  if [ ! -e "$bf" ]; then
    fail_line "backing 悬空: $q ← $bf（启动期必炸；golden 用 FORCE=1 重建，节点目录删除后由 up 重建）"
    backing_bad=1
  fi
done
[ "$backing_bad" -eq 0 ] && ok_line "backing 链: 镜像与节点盘的 backing 全部在场"

hr
if [ "$fails" -ne 0 ]; then
  printf '%s\n' "doctor: FAIL（见上 ✗ 项）" >&2
  exit 1
fi
printf '%s\n' "doctor: PASS（! 为 WARN，不阻塞）"
