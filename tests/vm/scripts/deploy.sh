#!/usr/bin/env bash
# 部署 naslo 二进制到节点：./scripts/deploy.sh [node...]
#
# 宿主机交叉编译（不消耗 VM 资源）→ scp → /usr/local/bin → 若节点上已存在
# $NAS_SERVICE_UNIT.service 则 daemon-reload + restart，否则仅安装二进制
# （systemd 单元属于 NAS 软件自身/测试方案的职责，lab 不代劳）。
#
# 与 Nexora 原版的差异（naslo-0iz 迁移）：NAS_BUILD_TARGET 由单目标改为
# NAS_BUILD_TARGETS 多目标列表（config.env，naslo-mht4 起默认
# "./cmd/contentd ./cmd/nas-manager ./cmd/nas-helper"——架构 §1 的两进程
# 部署形态：两个业务进程 + root helper）；identity 按
# <二进制名>_sha256 记录产物哈希（contentd_sha256/nas_manager_sha256/…，
# 键名 = 二进制名的下划线词形）。
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

targets=("$@")
if [ ${#targets[@]} -eq 0 ]; then
  # 默认只部署 NAS 节点（fixture-a 不是被测 NAS，不装产品二进制）
  for n in "${NODES[@]}"; do
    [ "$(node_kind "$n")" = "nas" ] && targets+=("$n")
  done
fi

[ -f "$NAS_PROJECT_DIR/go.mod" ] || die "NAS 项目目录无效: $NAS_PROJECT_DIR（config.env NAS_PROJECT_DIR）"
[ -n "${NAS_BUILD_TARGETS:-}" ] || die "NAS_BUILD_TARGETS 未设置（config.env: 待部署目标列表）"

mkdir -p "$LAB_ROOT/build"

# 逐目标交叉编译；产物 sha 按二进制名记录
declare -A BIN_SHA=()
for tgt in $NAS_BUILD_TARGETS; do
  [ -n "$tgt" ] || continue
  bin_name="$(basename "$tgt")"
  out="$LAB_ROOT/build/$bin_name"
  info "交叉编译 $NAS_PROJECT_DIR $tgt → $out"
  (
    cd "$NAS_PROJECT_DIR"
    # 宿主机 /tmp 为小容量 tmpfs 时，通过 NAS_BUILD_TMPDIR 指定 go 构建临时目录
    if [ -n "$NAS_BUILD_TMPDIR" ]; then
      mkdir -p "$NAS_BUILD_TMPDIR"
      export TMPDIR="$NAS_BUILD_TMPDIR" GOTMPDIR="$NAS_BUILD_TMPDIR"
    fi
    # 可复现构建口径（沿用 Nexora NX-0330 实测定版）：-trimpath 去构建路径烙入，-buildvcs=false 去 git 状态 stamp
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o "$out" "$tgt"
  )
  ok "构建完成: $(du -h "$out" | cut -f1)"
  BIN_SHA[$bin_name]="$(sha256sum "$out" | awk '{print $1}')"
done

for n in "${targets[@]}"; do
  is_lab_node "$n" || die "未知节点: $n"
  if ! node_running "$n"; then
    warn "$n 未运行 — 跳过"
    continue
  fi
  info "部署到 $n: ${NAS_BUILD_TARGETS}"
  for tgt in $NAS_BUILD_TARGETS; do
    [ -n "$tgt" ] || continue
    bin_name="$(basename "$tgt")"
    sha="${BIN_SHA[$bin_name]}"
    info "  安装 $bin_name (sha256=${sha:0:16}…)"
    scp -q "${SSH_OPTS[@]}" "$LAB_ROOT/build/$bin_name" "$NAS_LAB_SSH_USER@$(node_ip "$n"):/tmp/$bin_name"
    ssh_node "$n" "sudo install -m 0755 /tmp/$bin_name /usr/local/bin/$bin_name && rm -f /tmp/$bin_name"
    identity_set "$n" "${bin_name//-/_}_sha256=$sha" "identity_updated_at=$(date -Is)"
  done
  # 重启面（两进程形态）：NAS_SERVICE_UNIT（contentd）+ nas-manager——
  # 两个业务进程的二进制都随本轮部署换新；helper/recovery 无常驻态或
  # 由业务进程按需消费，不在此列。单元缺席 = 节点未按 install.sh 部署
  # （测试方案自装），如实告知不代劳（lab 不替 NAS 软件干活）。
  restarted=0
  for unit in "$NAS_SERVICE_UNIT" nas-manager; do
    if ssh_node "$n" "systemctl cat '$unit.service' >/dev/null 2>&1"; then
      ssh_node "$n" "sudo systemctl daemon-reload && sudo systemctl restart '$unit.service'"
      ok "$n: 已安装并重启 $unit.service"
      restarted=1
    fi
  done
  if [ "$restarted" -eq 0 ]; then
    warn "$n: 已安装 ${NAS_BUILD_TARGETS}（无 $NAS_SERVICE_UNIT.service/nas-manager.service — 单元文件由 NAS 软件侧提供）"
  fi
done

ok "deploy 完成"
