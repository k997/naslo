#!/usr/bin/env bash
# golden image 收尾清理（方案 §7 的 virt-sysprep 环节）
# builder 云内清理已做（machine-id / SSH host key / cloud-init clean），
# 本步骤在宿主侧用 virt-sysprep 再清一轮指纹作双保险；失败不阻塞（关键项云内已覆盖）。
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

img="${1:-$(golden_path nas-core)}"
[ -f "$img" ] || die "镜像不存在: $img"
command -v virt-sysprep >/dev/null 2>&1 || die "virt-sysprep 未安装（安装 libguestfs 包）"

info "virt-sysprep 清理指纹: $img ($(du -h "$img" | cut -f1))"
if virt-sysprep -a "$img" \
    --enable machine-id,ssh-hostkeys,net-hwaddr,tmp-files,logfiles,bash-history \
    --quiet; then
  ok "sysprep 完成: $img"
else
  warn "virt-sysprep 失败（常见原因：宿主 /boot 内核不可读）— builder 云内清理已覆盖"
  warn "machine-id / host key / cloud-init 状态，产物仍可用；如需彻底修复见 README『注意点』"
  exit 2
fi
