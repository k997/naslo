#!/usr/bin/env bash
# 受控版本工具安装：install-tools.sh <node>... [--tools restic,rclone] [--force]
#
# 版本与 SHA256 锁定在 config/artifacts.env（锁定值原样沿用 Nexora tests/vm 的
# ADR-029 冻结口径：Restic 0.19.x / rclone 1.75.x；Debian trixie 自带 restic 0.18.0 /
# rclone 1.60.1，不满足版本要求，因此 golden 不内置——由 M8 Backup / M10 Sync 的测试
# setup 调用本脚本在节点上安装）。
# nvmetcli 0.9-1（naslo-hk3x）：trixie 无此包，锁 Debian pool 的 forky/sid arch:all
# .deb；dpkg-deb -x 自包含解压到 /usr/local（不注册 dpkg，不进 golden）。
# 下载物缓存在 cache/artifacts/，按锁定 SHA256 强校验；安装后再验脚本哈希与
# `--help` 冒烟输出，任何一步不符即失败（fail-closed）。
#
# 镜像源可用 config.env.local 覆盖：RESTIC_DOWNLOAD_URLS / RCLONE_DOWNLOAD_URLS /
# NVMETCLI_DOWNLOAD_URLS（空格分隔多源）。
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/scripts/lib.sh"

# shellcheck disable=SC1091
[ -f "$CONFIG_DIR/artifacts.env" ] && . "$CONFIG_DIR/artifacts.env"

usage() {
  cat >&2 <<EOF
用法: install-tools.sh <node>... [--tools restic|rclone|nvmetcli|逗号组合] [--force]
  node    实验室内任意节点（nas-a/nas-b/fixture-a），须已运行
  默认安装全部锁定工具到 /usr/local/bin（可被后续同名 PATH 命中）
锁定版本:
  restic   ${RESTIC_VERSION:-?}   sha256=${RESTIC_SHA256:0:12}…
  rclone   ${RCLONE_VERSION:-?}   sha256=${RCLONE_SHA256:0:12}…
  nvmetcli ${NVMETCLI_VERSION:-?}   deb sha256=${NVMETCLI_DEB_SHA256:0:12}…
EOF
}

nodes=()
tools="restic rclone nvmetcli"
force=0
while [ $# -gt 0 ]; do
  case "$1" in
    --tools) tools="$2"; shift 2 ;;
    --force) force=1; shift ;;
    -h|--help) usage; exit 0 ;;
    -*) die "install-tools: 未知参数 $1" ;;
    *) nodes+=("$1"); shift ;;
  esac
done
[ ${#nodes[@]} -gt 0 ] || { usage; die "install-tools: 缺少节点参数"; }
for n in "${nodes[@]}"; do is_lab_node "$n" || die "未知节点: $n"; done

mkdir -p "$ARTIFACTS_DIR"

# download <file> <url...>：按序尝试，断点续传；最终文件必须存在
download() {
  local f="$1"; shift
  local u ok_size=""
  for u in "$@"; do
    info "下载 $u（断点续传）"
    if curl -fsSL --retry 3 --retry-delay 3 -C - -m 1800 -o "$f" "$u"; then ok_size=1; break; fi
    warn "下载失败: $u"
  done
  [ -n "$ok_size" ] && [ -s "$f" ] || die "全部源不可用: $*（可用 config.env.local 覆盖下载源）"
}

# sha_matches <file> <expect> → 0/1（安静）
sha_matches() { [ "$(sha256sum "$1" 2>/dev/null | awk '{print $1}')" = "$2" ]; }

# verify_sha <file> <expect>
verify_sha() {
  local actual
  actual="$(sha256sum "$1" | awk '{print $1}')"
  [ "$actual" = "$2" ] || die "SHA256 不符（锁定值被篡改或下载损坏）:
    文件  : $1
    实际  : $actual
    锁定  : $2"
  ok "SHA256 校验通过: $(basename "$1")"
}

# fetch_tool <name> <version> <sha256> <filename-pattern> <url-prefix...>
# 产物落 $ARTIFACTS_DIR/<name>（已解压二进制）；SKIP when 存在且 --force 未给
fetch_tool() {
  local name="$1" ver="$2" sha="$3" file="$4"; shift 4
  local urls=() u
  for u in "$@"; do urls+=("$u/$file"); done
  local raw="$ARTIFACTS_DIR/$file" out="$ARTIFACTS_DIR/$name"
  if [ -f "$out" ] && [ "$force" != "1" ]; then
    ok "缓存命中: $out（--force 重取）"
    return 0
  fi
  # 原始产物已在缓存且哈希吻合 → 跳过下载（锁定 SHA256 是唯一真值来源）
  if [ -f "$raw" ] && sha_matches "$raw" "$sha"; then
    ok "产物缓存校验通过: $file"
  else
    download "$raw" "${urls[@]}"
  fi
  verify_sha "$raw" "$sha"
  case "$file" in
    *.bz2)
      info "解压 bz2 → $out"
      python3 - "$raw" "$out" <<'PY'
import bz2, shutil, sys
with bz2.open(sys.argv[1]) as src, open(sys.argv[2], "wb") as dst:
    shutil.copyfileobj(src, dst)
PY
      ;;
    *.zip)
      info "解压 zip → $out"
      rm -rf "$ARTIFACTS_DIR/.zip-$name"
      python3 -m zipfile -e "$raw" "$ARTIFACTS_DIR/.zip-$name"
      find "$ARTIFACTS_DIR/.zip-$name" -type f -name "$name" -exec mv -f {} "$out" \;
      rm -rf "$ARTIFACTS_DIR/.zip-$name"
      ;;
    *) die "未知产物格式: $file" ;;
  esac
  chmod 0755 "$out"
  [ -s "$out" ] || die "解压产物缺失: $out"
}

require_libvirt

# ---------- restic ----------
case " $tools " in *"restic"*)
  : "${RESTIC_VERSION:?artifacts.env 缺 RESTIC_VERSION}"
  : "${RESTIC_SHA256:?artifacts.env 缺 RESTIC_SHA256}"
  # shellcheck disable=SC2086
  read -ra _RU <<< "${RESTIC_DOWNLOAD_URLS:-}"
  [ ${#_RU[@]} -gt 0 ] || _RU=("https://github.com/restic/restic/releases/download/v$RESTIC_VERSION")
  fetch_tool restic "$RESTIC_VERSION" "$RESTIC_SHA256" \
    "restic_${RESTIC_VERSION}_linux_amd64.bz2" "${_RU[@]}"
  # restic 官方 SHA256SUMS 双重校验（锁定值 × 官方清单；清单缓存即用，主校验是锁定哈希）
  if [ "${RESTIC_VERIFY_UPSTREAM:-1}" = "1" ]; then
    sums="$ARTIFACTS_DIR/restic-SHA256SUMS"
    if ! [ -f "$sums" ] || ! grep -qF "restic_${RESTIC_VERSION}_linux_amd64.bz2" "$sums" 2>/dev/null; then
      # 修复（naslo-0iz 迁移）：原版只试第一个源的 SHA256SUMS，首源不可达而备源可达时
      # 整体失败；改为与产物同样按序尝试全部候选源（本段在脚本顶层，用普通变量）
      sums_urls=()
      for su in "${_RU[@]}"; do sums_urls+=("$su/SHA256SUMS"); done
      download "$sums" "${sums_urls[@]}"
    fi
    (cd "$ARTIFACTS_DIR" && grep -F "restic_${RESTIC_VERSION}_linux_amd64.bz2" restic-SHA256SUMS | sha256sum -c - >/dev/null) \
      || die "restic 官方 SHA256SUMS 校验失败"
    ok "restic 官方 SHA256SUMS 校验通过"
  fi
;; esac

# ---------- rclone ----------
case " $tools " in *"rclone"*)
  : "${RCLONE_VERSION:?artifacts.env 缺 RCLONE_VERSION}"
  : "${RCLONE_SHA256:?artifacts.env 缺 RCLONE_SHA256}"
  read -ra _DU <<< "${RCLONE_DOWNLOAD_URLS:-}"
  [ ${#_DU[@]} -gt 0 ] || _DU=("https://github.com/rclone/rclone/releases/download/v$RCLONE_VERSION")
  fetch_tool rclone "$RCLONE_VERSION" "$RCLONE_SHA256" \
    "rclone-v$RCLONE_VERSION-linux-amd64.zip" "${_DU[@]}"
;; esac

# ---------- nvmetcli（Debian pool .deb；节点侧 dpkg-deb -x 自包含安装，naslo-hk3x）----------
# 只在宿主侧取物+锁哈希；解压/安装全部在节点上用 Debian 原生 dpkg-deb -x 完成
# （节点必有 dpkg-deb；宿主机不一定有）。不 dpkg -i：不注册 dpkg 数据库、不与
# trixie 未来官方包冲突，语义与 restic/rclone 的 /usr/local 安装一致。
case " $tools " in *"nvmetcli"*)
  : "${NVMETCLI_VERSION:?artifacts.env 缺 NVMETCLI_VERSION}"
  : "${NVMETCLI_DEB_SHA256:?artifacts.env 缺 NVMETCLI_DEB_SHA256}"
  : "${NVMETCLI_SCRIPT_SHA256:?artifacts.env 缺 NVMETCLI_SCRIPT_SHA256}"
  read -ra _NU <<< "${NVMETCLI_DOWNLOAD_URLS:-}"
  [ ${#_NU[@]} -gt 0 ] || _NU=("https://deb.debian.org/debian/pool/main/n/nvmetcli")
  _nvdeb="nvmetcli_${NVMETCLI_VERSION}_all.deb"
  _nvraw="$ARTIFACTS_DIR/$_nvdeb"
  if [ -f "$_nvraw" ] && sha_matches "$_nvraw" "$NVMETCLI_DEB_SHA256"; then
    ok "产物缓存校验通过: $_nvdeb"
  else
    _nvurls=()
    for u in "${_NU[@]}"; do _nvurls+=("$u/$_nvdeb"); done
    download "$_nvraw" "${_nvurls[@]}"
  fi
  verify_sha "$_nvraw" "$NVMETCLI_DEB_SHA256"
;; esac

# ---------- 安装到节点 + 版本复核 ----------
for n in "${nodes[@]}"; do
  if ! node_running "$n"; then
    die "$n 未运行 — 先 ./vm up 或 ./vm start $n"
  fi
  info "安装到 $n"
  case " $tools " in
    *"restic"*)
      scp -q "${SSH_OPTS[@]}" "$ARTIFACTS_DIR/restic" "$NAS_LAB_SSH_USER@$(node_ip "$n"):/tmp/restic"
      ssh_node "$n" "sudo install -m 0755 /tmp/restic /usr/local/bin/restic && rm -f /tmp/restic"
      # 先完整捕获再取首行（勿 pipe 到 head：SIGPIPE 会毒化 pipefail 退出码，见 lib.sh 头注释）
      got="$(ssh_node "$n" "restic version" 2>/dev/null || true)"
      got="${got%%$'\n'*}"
      printf '%s\n' "$got" | grep -q "^restic $RESTIC_VERSION" \
        || die "$n: restic 版本复核失败: got [$got], 期望 [$RESTIC_VERSION]"
      ok "$n: $(printf '%s' "$got" | cut -d' ' -f1-2)"
      ;;
  esac
  case " $tools " in
    *"rclone"*)
      scp -q "${SSH_OPTS[@]}" "$ARTIFACTS_DIR/rclone" "$NAS_LAB_SSH_USER@$(node_ip "$n"):/tmp/rclone"
      ssh_node "$n" "sudo install -m 0755 /tmp/rclone /usr/local/bin/rclone && rm -f /tmp/rclone"
      got="$(ssh_node "$n" "rclone version" 2>/dev/null || true)"
      got="${got%%$'\n'*}"
      printf '%s\n' "$got" | grep -qx "rclone v$RCLONE_VERSION" \
        || die "$n: rclone 版本复核失败: got [$got], 期望 [v$RCLONE_VERSION]"
      ok "$n: $got"
      ;;
  esac
  case " $tools " in
    *"nvmetcli"*)
      _nvdeb="nvmetcli_${NVMETCLI_VERSION}_all.deb"
      scp -q "${SSH_OPTS[@]}" "$ARTIFACTS_DIR/$_nvdeb" "$NAS_LAB_SSH_USER@$(node_ip "$n"):/tmp/$_nvdeb"
      # 节点侧全链 fail-closed：deb 哈希复核 → 运行时依赖在场 → dpkg-deb -x →
      # 原样搬运脚本+nvmet 包 → 脚本哈希复核。任一步不符即中止。
      ssh_node "$n" "set -e
        [ \"\$(sha256sum /tmp/$_nvdeb | awk '{print \$1}')\" = \"$NVMETCLI_DEB_SHA256\" ] || { echo 'nvmetcli deb SHA256 mismatch on node' >&2; exit 1; }
        python3 -c 'import configshell' 2>/dev/null || { echo 'python3-configshell-fb absent: nvmetcli runtime dependency not closed' >&2; exit 1; }
        sudo rm -rf /usr/local/lib/nvmetcli /usr/local/bin/nvmetcli
        rm -rf /tmp/nvmetcli-root
        dpkg-deb -x /tmp/$_nvdeb /tmp/nvmetcli-root
        sudo mkdir -p /usr/local/lib/nvmetcli
        sudo cp -a /tmp/nvmetcli-root/usr/lib/python3/dist-packages/nvmet /usr/local/lib/nvmetcli/nvmet
        sudo install -m 0755 /tmp/nvmetcli-root/usr/bin/nvmetcli /usr/local/lib/nvmetcli/nvmetcli
        # deb 自带的 /etc/nvmet/（config.json 缺省父目录）同 pallet 复刻：
        # dpkg -i 会由 data.tar 落盘；自包含安装不补齐它，helper 的持久化
        # 目录门会在首次快照前 typed 拒绝（实机竖切钉过这个词形）。
        sudo install -d -m 0755 /etc/nvmet
        [ \"\$(sha256sum /usr/local/lib/nvmetcli/nvmetcli | awk '{print \$1}')\" = \"$NVMETCLI_SCRIPT_SHA256\" ] || { echo 'nvmetcli script SHA256 mismatch after install' >&2; exit 1; }
        rm -rf /tmp/nvmetcli-root /tmp/$_nvdeb"
      ssh_node "$n" "cat > /tmp/nvmetcli-wrapper" <<'NVMETCLI_WRAPPER'
#!/bin/sh
# tests/vm install-tools（naslo-hk3x）：nvmetcli 0.9-1（Debian forky/sid arch:all）
# 自包含安装的入口包装。deb 的 /usr/bin/nvmetcli 与 dist-packages/nvmet 原样
# 搬到 /usr/local/lib/nvmetcli（不注册 dpkg）；脚本 import 的 configshell 由
# 发行版 python3-configshell-fb 提供，nvmet 包经 PYTHONPATH 就位。
PYTHONPATH=/usr/local/lib/nvmetcli${PYTHONPATH:+:$PYTHONPATH} exec /usr/bin/python3 /usr/local/lib/nvmetcli/nvmetcli "$@"
NVMETCLI_WRAPPER
      ssh_node "$n" "sudo install -m 0755 /tmp/nvmetcli-wrapper /usr/local/bin/nvmetcli && rm -f /tmp/nvmetcli-wrapper"
      # 上游词形：main() 先查 euid 再处理 --help——非 root 只给 stderr 一行
      # "must run as root."（rc 255）；sudo 下 --help 打印用法到 stdout 后以
      # -1 退出（无 --version 词）。冒烟过 = wrapper+import 链在节点上真实
      # 可走（import configshell/nvmet 都在 euid 检查之前，traceback 即失败）。
      got="$(ssh_node "$n" "sudo nvmetcli --help" 2>/dev/null || true)"
      printf '%s\n' "$got" | grep -qF 'save [file_to_save_to]' \
        || die "$n: nvmetcli 冒烟复核失败: got [$got]"
      ok "$n: nvmetcli $NVMETCLI_VERSION 自包含安装 + --help 冒烟通过（上游以非零退出打印用法）"
      ;;
  esac
done

ok "install-tools 完成（nodes: ${nodes[*]}; tools: $tools）"
