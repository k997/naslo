#!/usr/bin/env bash
# 下载 base images（按序尝试镜像目录，校验文件核验，断点续传）
# 用法: download-image.sh [debian|alpine|void]   默认 debian（历史调用兼容）
#   debian  Debian cloud base（SHA512SUMS 整目录校验）——nas-core/nas-fixture 的 parent
#   alpine  Alpine bios-cloudinit 云镜像（.sha512 逐文件校验）——nas-openrc 的 parent（naslo-50r）
#   void    Void x86_64 ROOTFS tarball（sha256sum.txt 逐条校验）——nas-runit 组装原料（naslo-50r）
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

mkdir -p "$CACHE_DIR"

target="${1:-debian}"

# --- debian（原逻辑不变） ----------------------------------------------------
verify_sums() {
  local sums="$CACHE_DIR/SHA512SUMS"
  [ -f "$sums" ] || return 1
  grep -q " $DEBIAN_IMAGE\$" "$sums" || return 1
  (cd "$CACHE_DIR" && sha512sum -c --ignore-missing SHA512SUMS >/dev/null 2>&1)
}

# 修复（naslo-0iz 迁移）：原版在 SHA512SUMS 缺失/过期时把 433MB 的 base 一并删除重下；
# 「校验不过」也可能是校验文件本身没取到。先重取 SHA512SUMS 复验，仍失败才认定镜像损坏。
refresh_sums() {
  local d
  for d in $DEBIAN_IMAGE_DIRS; do
    if curl -fsL --retry 3 --retry-delay 3 -m 60 -o "$CACHE_DIR/SHA512SUMS.tmp" "$d/SHA512SUMS"; then
      mv -f "$CACHE_DIR/SHA512SUMS.tmp" "$CACHE_DIR/SHA512SUMS"
      return 0
    fi
  done
  rm -f "$CACHE_DIR/SHA512SUMS.tmp"
  return 1
}

# --- alpine（naslo-50r）：官方 .sha512 逐文件校验（"<hash>  <file>"，sha512sum -c 兼容） ---
alpine_verify() {
  local sumfile="$CACHE_DIR/$ALPINE_IMAGE.sha512"
  [ -f "$sumfile" ] || return 1
  (cd "$CACHE_DIR" && echo "$(awk '{print $1}' "$sumfile")  $ALPINE_IMAGE" | sha512sum -c --strict >/dev/null 2>&1)
}

alpine_refresh_sum() {
  local d
  for d in $ALPINE_IMAGE_DIRS; do
    if curl -fsL --retry 3 --retry-delay 3 -m 60 -o "$CACHE_DIR/$ALPINE_IMAGE.sha512.tmp" "$d/$ALPINE_IMAGE.sha512"; then
      mv -f "$CACHE_DIR/$ALPINE_IMAGE.sha512.tmp" "$CACHE_DIR/$ALPINE_IMAGE.sha512"
      return 0
    fi
  done
  rm -f "$CACHE_DIR/$ALPINE_IMAGE.sha512.tmp"
  return 1
}

# --- void（naslo-50r）：live/current 的 sha256sum.txt 是 BSD 词形「SHA256 (file) = hash」 ---
void_expected_hash() {
  local sumfile="$CACHE_DIR/void-sha256sum.txt" line
  [ -f "$sumfile" ] || return 1
  line="$(grep -F "$VOID_ROOTFS" "$sumfile" | head -1)"
  [ -n "$line" ] || return 1
  awk '{print $NF}' <<<"$line"
}

void_refresh_sums() {
  local d
  for d in $VOID_IMAGE_DIRS; do
    if curl -fsL --retry 3 --retry-delay 3 -m 60 -o "$CACHE_DIR/void-sha256sum.txt.tmp" "$d/sha256sum.txt"; then
      mv -f "$CACHE_DIR/void-sha256sum.txt.tmp" "$CACHE_DIR/void-sha256sum.txt"
      return 0
    fi
  done
  rm -f "$CACHE_DIR/void-sha256sum.txt.tmp"
  return 1
}

fetch_one() { # fetch_one <file> <dirs…> — 断点续传按序探测
  local file="$1"; shift
  local d
  for d in "$@"; do
    if curl -fsSI -m 15 "$d/$file" >/dev/null 2>&1; then
      info "下载 $d/$file（断点续传）"
      curl -fL --retry 3 --retry-delay 3 -C - -o "$CACHE_DIR/$file" "$d/$file"
      return 0
    fi
  done
  die "所有镜像目录均不可达（$file）: $*"
}

case "$target" in
  debian)
    base="$CACHE_DIR/$DEBIAN_IMAGE"
    if [ -f "$base" ]; then
      if verify_sums; then
        ok "base image 已存在且校验通过: $base"
        exit 0
      fi
      if refresh_sums && verify_sums; then
        ok "base image 已存在（SHA512SUMS 曾缺失/过期，重取后校验通过）: $base"
        exit 0
      fi
      warn "base image 已存在但校验失败 — 重新下载"
      rm -f "$base"
    fi
    chosen=""
    for d in $DEBIAN_IMAGE_DIRS; do
      info "探测镜像目录: $d"
      if curl -fsSI -m 15 "$d/$DEBIAN_IMAGE" >/dev/null 2>&1; then
        chosen="$d"
        break
      fi
    done
    [ -n "$chosen" ] || die "所有镜像目录均不可达: $DEBIAN_IMAGE_DIRS"
    info "下载 $chosen/$DEBIAN_IMAGE（断点续传，约 450MB）"
    curl -fL --retry 3 --retry-delay 3 -C - -o "$base" "$chosen/$DEBIAN_IMAGE"
    info "下载校验文件并验证"
    if curl -fsL --retry 3 -o "$CACHE_DIR/SHA512SUMS" "$chosen/SHA512SUMS"; then
      if (cd "$CACHE_DIR" && sha512sum -c --ignore-missing SHA512SUMS); then
        ok "校验通过"
      else
        rm -f "$base"
        die "SHA512 校验失败 — 已删除损坏文件，请重跑"
      fi
    else
      # base 保留但未校验：下次运行会先走 refresh_sums 复验路径，不会盲目重下
      warn "SHA512SUMS 下载失败 — 暂未校验（下次运行本脚本会先补校验再决定是否重下）"
    fi
    ok "base image 就绪: $base ($(du -h "$base" | cut -f1))"
    ;;

  alpine)
    base="$CACHE_DIR/$ALPINE_IMAGE"
    if [ -f "$base" ]; then
      if alpine_verify; then
        ok "alpine base 已存在且校验通过: $base"
        exit 0
      fi
      if alpine_refresh_sum && alpine_verify; then
        ok "alpine base 已存在（.sha512 曾缺失，重取后校验通过）: $base"
        exit 0
      fi
      warn "alpine base 已存在但校验失败 — 重新下载"
      rm -f "$base"
    fi
    fetch_one "$ALPINE_IMAGE" $ALPINE_IMAGE_DIRS
    if ! alpine_refresh_sum; then
      rm -f "$base"
      die "$ALPINE_IMAGE.sha512 无法取得 — 已删除未校验文件，请重跑"
    fi
    if ! alpine_verify; then
      rm -f "$base"
      die "alpine base SHA512 校验失败 — 已删除损坏文件，请重跑"
    fi
    ok "alpine base 就绪: $base ($(du -h "$base" | cut -f1))"
    ;;

  void)
    base="$CACHE_DIR/$VOID_ROOTFS"
    expected="$(void_expected_hash || true)"
    if [ -f "$base" ] && [ -n "$expected" ]; then
      if [ "$(sha256sum "$base" | awk '{print $1}')" = "$expected" ]; then
        ok "void ROOTFS 已存在且校验通过: $base"
        exit 0
      fi
      warn "void ROOTFS 已存在但校验失败 — 重新下载"
      rm -f "$base"
    fi
    fetch_one "$VOID_ROOTFS" $VOID_IMAGE_DIRS
    expected="$(void_expected_hash || true)"
    if [ -z "$expected" ]; then
      if void_refresh_sums; then
        expected="$(void_expected_hash || true)"
      fi
    fi
    if [ -z "$expected" ]; then
      rm -f "$base"
      die "void sha256sum.txt 无法取得 — 已删除未校验文件，请重跑"
    fi
    if [ "$(sha256sum "$base" | awk '{print $1}')" != "$expected" ]; then
      rm -f "$base"
      die "void ROOTFS SHA256 校验失败 — 已删除损坏文件，请重跑"
    fi
    ok "void ROOTFS 就绪: $base ($(du -h "$base" | cut -f1))"
    ;;

  *)
    die "未知下载目标: $target（debian|alpine|void）" ;;
esac
