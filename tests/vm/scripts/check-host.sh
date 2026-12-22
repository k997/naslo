#!/usr/bin/env bash
# tests/vm 宿主机依赖检查
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

fail=0

info "tests/vm 宿主机检查"
hr

for c in virsh qemu-img qemu-system-x86_64 cloud-localds flock ssh ssh-keygen scp curl sha512sum; do
  if command -v "$c" >/dev/null 2>&1; then
    ok "命令 $c"
  else
    warn "命令缺失: $c"
    fail=1
  fi
done

if [ -e /dev/kvm ]; then
  ok "/dev/kvm 存在"
else
  warn "/dev/kvm 不存在（BIOS 未开 VT-x/AMD-V，或内核未加载 kvm 模块）"
  fail=1
fi

accel_list="$("$QEMU_SYSTEM" -accel help 2>/dev/null || true)"
if [[ "$accel_list" == *kvm* ]]; then
  ok "qemu 支持 kvm 加速"
else
  warn "qemu 不支持 kvm 加速（qemu-system-x86_64 缺失或无 kvm 后端）"
  fail=1
fi

if vsh uri >/dev/null 2>&1; then
  ok "libvirt 连接 ($LIBVIRT_URI)"
else
  {
    warn "无法连接 libvirt ($LIBVIRT_URI) — 需要 root 完成一次性准备:"
    cat <<HINT
  sudo systemctl enable --now libvirtd
  # 授权（polkit 方式，立即生效、免重新登录）:
  sudo tee /etc/polkit-1/rules.d/49-nas-lab.rules >/dev/null <<'EOF'
polkit.addRule(function(action, subject) {
  if (action.id == "org.libvirt.unix.manage" && subject.user == "$(id -un)") {
    return polkit.Result.YES;
  }
});
EOF
HINT
  } >&2
  fail=1
fi

avail_gb="$(df -PBG "$LAB_ROOT" 2>/dev/null | awk 'NR==2 {print $4}' | tr -d 'G' || echo 0)"
if [ "${avail_gb:-0}" -ge 25 ]; then
  ok "磁盘余量 ${avail_gb}G ($LAB_ROOT)"
else
  warn "磁盘余量 ${avail_gb}G — 建议至少 25G（base + 四张 golden + zfs 档 10 块稀疏数据盘）"
fi

# 镜像源可达性：Debian 源所有构建都依赖；Docker 源仅 fixture golden 构建/镜像拉取依赖
for u in "$DEBIAN_MIRROR/debian/dists/$DEBIAN_CODENAME/"; do
  if curl -fsSI -m 10 "$u" >/dev/null 2>&1; then
    ok "镜像源可达 $u"
  else
    warn "镜像源不可达（golden 构建会失败）: $u"
  fi
done
for u in "$DOCKER_APT_MIRROR/linux/debian/dists/$DEBIAN_CODENAME/"; do
  if curl -fsSI -m 10 "$u" >/dev/null 2>&1; then
    ok "镜像源可达（fixture 构建）$u"
  else
    warn "镜像源不可达（仅影响 nas-fixture 构建）: $u"
  fi
done

if command -v python3 >/dev/null 2>&1; then
  ok "python3 已安装（install-tools 解压 restic/rclone 用）"
else
  warn "python3 未安装 — ./vm install-tools 不可用（不影响环境本身）"
fi

if command -v go >/dev/null 2>&1; then
  ok "go 已安装（./vm deploy 可用）"
else
  warn "go 未安装 — ./vm deploy 不可用（不影响环境本身）"
fi

hr
if [ "$fail" -eq 0 ]; then
  ok "检查通过"
  exit 0
else
  die "存在关键缺失项，先解决上面的 ! 项"
fi
