#!/usr/bin/env bash
# 节点世界快照（world snapshot）：把节点目录（OS 盘 overlay + 裸数据盘 + golden/profile
# 标记 + cloud-init seed）在停止态下整目录保存/回放。
#
# 用途：证据轮的"fresh install 世界就绪"点打一次 world save，之后每个场景/每次 retake
# 先 world restore 回到 pristine 世界（秒级），替代整轮 reset + 重装 + 重建世界。
#
# 纪律：
#   - save/restore 都要求节点停止（ACPI shutdown 后 sqlite/qcow2 处于一致态）；
#     运行中调用一律拒绝。virsh destroy（断电）之后不要 save——盘面一致性无保证。
#   - restore 把当前目录轮转到 <node>.bak（只保留最近一份），确认无误后可删除。
#   - world 属于本项目 runtime（RUNTIME_DIR），跨项目不共享。
#
# 用法:
#   world.sh save <node> <name>
#   world.sh restore <node> <name>
#   world.sh list [node]
#   world.sh delete <node> <name>
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

action="${1:-}"; shift || true
case "$action" in
  save|restore|delete) ;;
  list) ;;
  *) die "用法: world.sh <save|restore|list|delete> <node> [name]" ;;
esac

node="${1:-}"; [ -n "$node" ] || die "缺 <node>"
is_lab_node "$node" || die "未知节点: $node"
name="${2:-}"

worlds_dir="$RUNTIME_DIR/worlds/$node"
world_dir="$worlds_dir/$name"
manifest="$worlds_dir/$name.manifest"
node_dir="$RUNTIME_DIR/$node"

valid_name() { [[ "$1" =~ ^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$ ]]; }

refuse_if_running() {
  # 只在 domain 已定义时才有"运行中"可言；未定义/已销毁的节点可直接操作
  if domain_exists "$node" && node_running "$node"; then
    die "$node 正在运行 — world $action 需要停止态（./vm stop $node 后重试；不要用 crash 后的状态 save）"
  fi
}

refuse_if_crash_dirty() {
  # save 的前提是盘面处于优雅停止后的一致态。crash（virsh destroy）或优雅停止超时转
  # destroy 都会留 .last-stop=crash 标记；只有下一次优雅停止能清除（start + stop）。
  [ "$action" = "save" ] || return 0
  local st
  st="$(last_stop_state "$node")"
  if [ "$st" = "crash" ]; then
    die "$node 上次停止是断电/crash（.last-stop=crash）— 盘面一致性无保证，禁止 save。
    清除路径: ./vm start $node && ./vm stop $node（优雅停一次，标记转 graceful）后再 save"
  fi
}

require_world() {
  [ -n "$name" ] || die "缺 <name>"
  valid_name "$name" || die "world 名非法: '$name'（小写字母/数字/连字符，≤32，字母或数字开头结尾）"
  [ -d "$world_dir" ] || die "world 不存在: $node/$name（./vm world list 查看）"
}

# save 只需要合法名字（世界尚不存在）；restore/delete 才要求世界已存在
require_name() {
  [ -n "$name" ] || die "缺 <name>"
  valid_name "$name" || die "world 名非法: '$name'（小写字母/数字/连字符，≤32，字母或数字开头结尾）"
}

manifest_write() {
  {
    printf 'world=%s\n' "$name"
    printf 'node=%s\n' "$node"
    printf 'lab=%s\n' "${NAS_LAB_DOM_PREFIX:-default}"
    printf 'golden=%s\n' "$(cat "$node_dir/golden" 2>/dev/null || echo '?')"
    printf 'profile=%s\n' "$(cat "$node_dir/profile" 2>/dev/null || echo '?')"
    printf 'date=%s\n' "$(date -Is)"
    printf 'disks=%s\n' "$(cd "$node_dir" && ls *.qcow2 2>/dev/null | tr '\n' ' ')"
    printf 'size=%s\n' "$(du -sh "$node_dir" | cut -f1)"
  } > "$manifest"
}

space_guard() { # $1=需要 MB
  local need="$1" avail
  avail="$(df -Pm "$RUNTIME_DIR" | awk 'NR==2 {print $4}')"
  if [ "$avail" -lt "$need" ]; then
    die "磁盘余量不足: 需要 ≥${need}M，仅剩 ${avail}M（$RUNTIME_DIR 所在盘）"
  fi
  [ "$avail" -lt "$((need * 2))" ] && warn "磁盘余量偏紧: ${avail}M（本次需 ~${need}M，restore 还要暂存 .bak）"
  return 0
}

case "$action" in
  save)
    require_name
    [ -d "$node_dir" ] || die "节点目录不存在: $node_dir — 先 ./vm up 创建节点"
    [ -f "$node_dir/system.qcow2" ] || die "$node 没有 OS 盘（system.qcow2）— 空节点无可保存"
    refuse_if_running
    refuse_if_crash_dirty
    if [ -e "$world_dir" ]; then
      die "world 已存在: $node/$name — 先 ./vm world delete $node $name"
    fi
    mkdir -p "$worlds_dir"
    space_guard "$(du -sm "$node_dir" | cut -f1)"
    info "保存世界 $node/$name（停止态整目录复制）…"
    cp -r --preserve=mode,timestamps "$node_dir" "$world_dir"
    manifest_write
    ok "已保存: $world_dir ($(du -sh "$world_dir" | cut -f1)) — manifest: $manifest"
    ;;

  restore)
    require_world
    refuse_if_running
    if [ -d "$node_dir" ]; then
      space_guard "$(du -sm "$world_dir" | cut -f1)"
      info "轮转当前节点目录 → $node.bak（只保留最近一份）"
      rm -rf "$node_dir.bak"
      mv "$node_dir" "$node_dir.bak"
    else
      mkdir -p "$RUNTIME_DIR"
      space_guard "$(du -sm "$world_dir" | cut -f1)"
    fi
    cp -r --preserve=mode,timestamps "$world_dir" "$node_dir"
    restored_g="$(cat "$node_dir/golden" 2>/dev/null || echo '?')"
    ok "已回放世界 $node/$name (golden=$restored_g, profile=$(cat "$node_dir/profile" 2>/dev/null || echo '?'))"
    # 身份链：restore 的事件写进节点 identity（save 随目录带回的是存档时点的身份，
    # 这里补记"当前世界是谁、何时存档"——runbook/证据用它做 fail-fast 比对）
    identity_set "$node" "world=$name" "world_saved_at=$(sed -n 's/^date=//p' "$manifest" | head -1)" \
      "identity_updated_at=$(date -Is)"
    if domain_exists "$node"; then
      info "下一步: ./vm start $node（域已定义）；若 profile 有变化先 ./vm up 重对齐"
    else
      info "下一步: ./vm up（域未定义，up 会按恢复的盘直接 define）"
    fi
    ;;

  list)
    if [ -n "$name" ]; then
      die "list 不接受 <name>（用法: world.sh list [node]）"
    fi
    if [ -n "$node" ]; then
      worlds_dir="$RUNTIME_DIR/worlds/$node"
    fi
    if [ ! -d "$worlds_dir" ]; then
      info "（无已存世界: ${node:-任何节点}）"
      exit 0
    fi
    found=0
    for wd in "$worlds_dir"/*/; do
      [ -d "$wd" ] || continue
      found=1
      mf="${wd%/}.manifest"
      if [ -f "$mf" ]; then
        # shellcheck disable=SC1090
        printf '%-10s %-14s %s\n' "$(basename "$wd")" \
          "$(sed -n 's/^golden=//p' "$mf")" \
          "$(sed -n 's/^date=//p' "$mf")  $(du -sh "$wd" | cut -f1)"
      else
        printf '%-10s %-14s %s\n' "$(basename "$wd")" "?" "$(du -sh "$wd" | cut -f1)  (无 manifest)"
      fi
    done
    [ "$found" -eq 1 ] || info "（无已存世界）"
    ;;

  delete)
    require_world
    rm -rf "$world_dir" "$manifest"
    ok "已删除: $node/$name"
    ;;
esac
