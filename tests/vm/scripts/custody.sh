#!/usr/bin/env bash
# 证据轮凭证托管（credential custody）：把证据轮产出的凭证（admin 口令、recovery key、
# bundle 等明文材料）seal 到持久托管根，并绑定其安装世代（world 快照 / golden 指纹 /
# nasd sha），供后续轮在「同一世代被 restore」时消费。
#
# 由来（NX-0300）：NX-0190 R2 三位托管凭证随宿主重启丢失（/tmp 是 tmpfs），且对应安装
# 世代已不存在无法重建（重建=编造证据，已裁决否决）。本机制保证今后：
#   - 托管位置在持久文件系统、gitignore、lab teardown 不触碰（runtime/labs/<id> 之外）；
#   - seal 时强制绑定世代（--generation + 节点 identity 快照），读取前可 verify；
#   - 世代消失只能 invalidate，禁止重造旧世代凭证。
#
# 用法:
#   custody.sh seal <seal-id> --generation <world|世代id> [--node <node>] [--ticket <id>]
#                  [--note <text>] -- <file>...
#   custody.sh list
#   custody.sh show <seal-id>          # 只输出 manifest（不含凭证内容）
#   custody.sh verify <seal-id>        # 重算全部文件 sha256 并核对 manifest
#   custody.sh invalidate <seal-id> --reason <text>
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

CUSTODY_ROOT="$LAB_ROOT/custody"
MANIFEST="manifest.txt"

usage_die() { die "用法: custody.sh <seal|list|show|verify|invalidate> …（见文件头注释）"; }

# 托管根必须是持久文件系统且 gitignore：这是 NX-0190 R2 丢失事故的机制化防复发。
guard_root() {
  mkdir -p "$CUSTODY_ROOT"
  chmod 700 "$CUSTODY_ROOT"
  local rp fstype
  rp="$(realpath "$CUSTODY_ROOT")"
  case "$rp" in
    /tmp/*|/tmp|/run/*|/run|/dev/shm/*|/dev/shm)
      die "托管根 $rp 位于易失路径（tmpfs 类）——NX-0190 R2 事故形态，拒绝" ;;
  esac
  fstype="$(stat -f -c %T "$rp")"
  case "$fstype" in
    tmpfs|ramfs|devtmpfs)
      die "托管根 $rp 所在文件系统为 $fstype（重启即失）——拒绝；放根文件系统（如仓库内 tests/vm/custody/）" ;;
  esac
  if ! git -C "$LAB_ROOT" check-ignore -q -- "$CUSTODY_ROOT"; then
    die "托管根 $CUSTODY_ROOT 未被 gitignore——凭证明文绝不入 git，先在 tests/vm/.gitignore 加 custody/"
  fi
}

seal_dir() { echo "$CUSTODY_ROOT/$1"; }

require_seal() {
  local id="${1:-}"
  [ -n "$id" ] || usage_die
  [[ "$id" =~ ^[a-z0-9]([a-z0-9.-]{0,60}[a-z0-9])?$ ]] \
    || die "seal-id 非法: '$id'（小写字母/数字/点/连字符，≤62 字符，字母数字开头结尾）"
  [ -f "$(seal_dir "$id")/$MANIFEST" ] || die "无此 seal: $id（$CUSTODY_ROOT/ 下不存在其 manifest）"
}

manifest_get() { # <seal-id> <key> → value
  sed -n "s/^$2=//p" "$(seal_dir "$1")/$MANIFEST" | head -1
}

# ---------------------------------------------------------------- seal
cmd_seal() {
  local id="${1:-}"; shift || true
  [ -n "$id" ] || usage_die
  [[ "$id" =~ ^[a-z0-9]([a-z0-9.-]{0,60}[a-z0-9])?$ ]] \
    || die "seal-id 非法: '$id'（小写字母/数字/点/连字符，≤62 字符）"
  local generation="" node="" ticket="" note=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --generation) generation="$2"; shift 2 ;;
      --node) node="$2"; shift 2 ;;
      --ticket) ticket="$2"; shift 2 ;;
      --note) note="$2"; shift 2 ;;
      --) shift; break ;;
      *) die "seal: 未知参数 $1" ;;
    esac
  done
  [ $# -ge 1 ] || die "seal: 缺少要托管的凭证文件（-- <file>...）"
  [ -n "$generation" ] || die "seal: 必须提供 --generation（world 快照名或安装世代 id）——无世代绑定的凭证不许入托管"
  guard_root
  [ ! -e "$(seal_dir "$id")" ] || die "seal-id 已存在: $id（seal 不可覆盖；换 id 或先 invalidate 旧件）"

  # 世代绑定：节点 identity 快照（golden/指纹/nasd sha/世界）。节点可省（宿主侧材料），
  # 给了节点就必须有 identity 记录——seal 绑的是真实安装，不是口头声明。
  local golden="" golden_fp="" nasd_sha="" node_world=""
  if [ -n "$node" ]; then
    is_lab_node "$node" || die "seal: 未知节点 $node"
    [ -f "$(identity_path "$node")" ] || die "seal: $node 无 identity 记录——seal 绑定真实安装世代，需先 ./vm up/deploy（或省略 --node）"
    golden="$(identity_get "$node" golden)"
    golden_fp="$(identity_get "$node" golden_fp)"
    nasd_sha="$(identity_get "$node" nasd_sha256)"
    node_world="$(identity_get "$node" world)"
  fi

  local staging="$(mktemp -d "$CUSTODY_ROOT/.staging-${id}.XXXXXX")"
  local fin="$(seal_dir "$id")"
  local f base sha n_files=0
  {
    echo "schema=vm-custody-v1"
    echo "seal_id=$id"
    echo "status=active"
    echo "sealed_at=$(date -Is)"
    [ -n "$ticket" ] && echo "ticket=$ticket"
    echo "lab=${NAS_LAB_DOM_PREFIX:-default}"
    [ -n "$node" ] && echo "node=$node"
    echo "generation=$generation"
    [ -n "$golden" ] && echo "golden=$golden"
    [ -n "$golden_fp" ] && echo "golden_fp=$golden_fp"
    [ -n "$nasd_sha" ] && echo "nasd_sha256=$nasd_sha"
    [ -n "$node_world" ] && echo "node_world_at_seal=$node_world"
    [ -n "$note" ] && echo "note=$note"
  } > "$staging/$MANIFEST"
  mkdir "$staging/files"
  for f in "$@"; do
    [ -f "$f" ] || { rm -rf "$staging"; die "seal: 不是普通文件: $f"; }
    base="$(basename "$f")"
    case "$base" in
      ""|"."|"..") rm -rf "$staging"; die "seal: 非法文件名: $base" ;;
    esac
    install -m 600 "$f" "$staging/files/$base"
    sha="$(sha256sum "$staging/files/$base" | awk '{print $1}')"
    echo "file:$base=sha256:$sha" >> "$staging/$MANIFEST"
    n_files=$((n_files + 1))
  done
  chmod 600 "$staging/$MANIFEST"
  sync "$staging/$MANIFEST" 2>/dev/null || true
  mv "$staging" "$fin"
  chmod 700 "$fin"
  ok "sealed $id（$n_files 个文件；generation=$generation lab=${NAS_LAB_DOM_PREFIX:-default}）→ $fin"
  warn "内容绝不回显入库；消费前用 verify 核对，并确认绑定的世代仍存在（./vm world list）"
}

# ---------------------------------------------------------------- list / show
cmd_list() {
  guard_root
  local d id
  printf '%-34s %-12s %-22s %-8s %-10s %s\n' "SEAL" "STATUS" "GENERATION" "NODE" "LAB" "SEALED_AT"
  for d in "$CUSTODY_ROOT"/*/; do
    [ -f "$d/$MANIFEST" ] || continue
    id="$(basename "$d")"
    printf '%-34s %-12s %-22s %-8s %-10s %s\n' "$id" \
      "$(manifest_get "$id" status)" "$(manifest_get "$id" generation)" \
      "$(manifest_get "$id" node)" "$(manifest_get "$id" lab)" "$(manifest_get "$id" sealed_at)"
  done
}

cmd_show() {
  require_seal "${1:-}"
  cat "$(seal_dir "$1")/$MANIFEST"
}

# ---------------------------------------------------------------- verify
cmd_verify() {
  require_seal "${1:-}"
  local id="$1" dir fails=0 total=0 line name want got
  dir="$(seal_dir "$id")"
  info "verify $id（status=$(manifest_get "$id" status)，generation=$(manifest_get "$id" generation)）"
  while IFS= read -r line; do
    case "$line" in
      file:*=sha256:*) ;;
      *) continue ;;
    esac
    name="${line#file:}"; name="${name%%=sha256:*}"
    want="${line##*sha256:}"
    total=$((total + 1))
    if [ ! -f "$dir/files/$name" ]; then
      warn "  缺失: files/$name"; fails=$((fails + 1)); continue
    fi
    got="$(sha256sum "$dir/files/$name" | awk '{print $1}')"
    if [ "$got" = "$want" ]; then
      ok "  files/$name sha256 一致"
    else
      warn "  files/$name sha256 不符（want=$want got=$got）"; fails=$((fails + 1))
    fi
  done < "$dir/$MANIFEST"
  [ "$total" -gt 0 ] || warn "  manifest 未登记任何文件（空 seal？）"
  [ "$fails" -eq 0 ] || die "verify $id: $fails/$total 个文件异常——不得按 active 消费；世代仍在时可从该世代重新产出并 seal 新件"
  ok "verify $id: $total/$total 文件完整"
  warn "世代核对由消费方执行：绑定的 world/golden_fp 与本轮 ./vm identity 一致才可消费；世代已消失 → invalidate，禁止重造旧世代凭证"
}

# ---------------------------------------------------------------- invalidate
cmd_invalidate() {
  local id="${1:-}"; shift || true
  require_seal "$id"
  local reason=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --reason) reason="$2"; shift 2 ;;
      *) die "invalidate: 未知参数 $1" ;;
    esac
  done
  [ -n "$reason" ] || die "invalidate: 必须给出 --reason（世代消失/泄露/已消费完毕…）"
  local m="$(seal_dir "$id")/$MANIFEST"
  [ "$(manifest_get "$id" status)" = "active" ] || die "seal $id 已非 active（status=$(manifest_get "$id" status)）——不重复 invalidate"
  {
    echo "status=invalidated"
    echo "invalidated_at=$(date -Is)"
    echo "invalidate_reason=$reason"
  } >> "$m"
  # manifest 首部 status=active 已被尾部覆盖语义遮蔽；为免歧义把首行改掉（原地 sed 限于本托管件）
  sed -i '0,/^status=active$/s//status=invalidated/' "$m"
  chmod 600 "$m"
  ok "invalidated $id（reason=$reason）——材料留档仅供审计，不再作为 active 凭证消费"
}

case "${1:-}" in
  seal)       shift; cmd_seal "$@" ;;
  list)       cmd_list ;;
  show)       shift; cmd_show "$@" ;;
  verify)     shift; cmd_verify "$@" ;;
  invalidate) shift; cmd_invalidate "$@" ;;
  *)          usage_die ;;
esac
