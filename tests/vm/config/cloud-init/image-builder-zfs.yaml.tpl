#cloud-config
## tests/vm golden「nas-zfs」构建（Stage 5 完整受管存储派生镜像，backing ← nas-core）
## 产物 = builder overlay 本体（qcow2 backing 指向 nas-core），节点 OS 盘再 overlay 其上。
## 边界：本镜像验证 VM functional certification（stable ID/hotplug/degraded/replace/
## resilver/scrub/snapshot/quota/encryption/crash）；真实 HBA/SATA/NVMe/SMART/断电 flush
## 行为仍归 Stage 9 real-hardware certification，不试图用 qcow2 关掉 FP-R09。
hostname: nas-builder
manage_etc_hosts: true
preserve_hostname: false
timezone: @TIMEZONE@
ssh_pwauth: false

## naslab 用户已存在于父镜像 nas-core，此处不重复创建

bootcmd:
  - rm -f /etc/apt/sources.list

write_files:
  - path: /etc/apt/sources.list.d/debian.sources
    permissions: '0644'
    content: |
      Types: deb
      URIs: @DEBIAN_MIRROR@/debian
      Suites: @DEBIAN_CODENAME@ @DEBIAN_CODENAME@-updates
      Components: main contrib non-free non-free-firmware
      Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg

      Types: deb
      URIs: @DEBIAN_MIRROR@/debian-security
      Suites: @DEBIAN_CODENAME@-security
      Components: main contrib non-free non-free-firmware
      Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg

package_update: true
package_upgrade: false

## zfs-dkms 在 apt 配置阶段为运行中内核编译 zfs 模块（本构建最耗时的一步）
packages:
  - zfsutils-linux
  - zfs-zed
  - zfs-dkms
  - linux-headers-amd64

runcmd:
  - |
    set -eu
    ## 构建验收：模块可加载 + userland/ZED 单元就绪
    miss=""
    for b in zfs zpool; do
      command -v "$b" >/dev/null 2>&1 || miss="$miss $b"
    done
    if ! modprobe zfs 2>/dev/null || ! grep -q '^zfs ' /proc/modules; then
      miss="$miss zfs-kernel-module"
    fi
    if ! systemctl cat zfs-zed.service >/dev/null 2>&1; then
      miss="$miss zfs-zed.service"
    fi
    ## zfs-import-scan/cache + zfs-mount 保持 Debian preset（属被认证 ZFS host profile
    ## 的组成部分；池的创建/导入/挂载语义仍全部由 NAS 软件管理）
    if [ -n "$miss" ]; then
      echo "NAS-LAB-GOLDEN-FAIL:$miss" > /dev/ttyS0 2>/dev/null || true
      exit 1
    fi
    zfs version
    ## 产物清理：抹掉指纹（派生镜像首启同样要生成自己的身份）
    mkdir -p /var/lib/nas-lab
    cp /var/log/cloud-init-output.log /var/lib/nas-lab/build.log 2>/dev/null || true
    apt-get clean
    rm -f /etc/machine-id
    touch /etc/machine-id
    rm -f /etc/ssh/ssh_host_*
    cloud-init clean --logs
    touch /var/lib/nas-lab/golden-ready
    echo "NAS-LAB-GOLDEN-OK" > /dev/ttyS0 2>/dev/null || true

power_state:
  mode: poweroff
  message: tests/vm nas-zfs golden image build finished
  timeout: 60
