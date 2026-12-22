#cloud-config
## tests/vm golden「nas-openrc」构建（naslo-50r：OpenRC init 方言钉测底座）
## parent = Alpine 官方 bios-cloudinit 云镜像（OpenRC 即 init）；产物 = builder overlay
## 本体（backing 指向 alpine base）。红线：只装钉测所需（bash/sudo/guest agent），
## 不替 NAS 软件装任何服务——钉测服务由场景腿现场创建。
hostname: nas-builder
manage_etc_hosts: true
preserve_hostname: false
timezone: @TIMEZONE@
ssh_pwauth: false

users:
  - default
  - name: naslab
    shell: /bin/bash
    groups: [sudo]
    sudo: ["ALL=(ALL) NOPASSWD:ALL"]
    ssh_authorized_keys:
      - @SSH_PUBKEY@

## Alpine 源 → 国内镜像（bootcmd 早期改写，先于一切 apk 操作）
bootcmd:
  - sh -c "sed -i 's|^https://dl-cdn.alpinelinux.org/alpine|@ALPINE_MIRROR@|' /etc/apk/repositories"

package_update: true
packages:
  - bash
  - sudo
  - qemu-guest-agent

runcmd:
  ## 根文件系统在线扩容：Alpine 云镜像实测 216MiB 无分区表（SYSLINUX 整盘 ext4，
  ## 实读 MBR + virt-filesystems 钉定），builder overlay 已放大到 2G，直接扩 FS
  - |
    set -eu
    resize2fs /dev/vda || echo "NAS-LAB-GOLDEN-FAIL:resize2fs" > /dev/ttyS0
    df -h /
  - |
    set -eu
    ## 构建验收：OpenRC 词形工具在场、sshd 已 enable、systemd 如实缺席——
    ## 缺失则显式失败（不写成功标记）
    miss=""
    for b in rc-service rc-update rc-status openrc sshd sudo bash resize2fs; do
      command -v "$b" >/dev/null 2>&1 || miss="$miss $b"
    done
    if command -v systemctl >/dev/null 2>&1; then
      miss="$miss systemctl-must-be-absent"
    fi
    rc-update show default 2>/dev/null | grep -qw sshd || miss="$miss sshd-not-enabled"
    if [ -n "$miss" ]; then
      echo "NAS-LAB-GOLDEN-FAIL:$miss" > /dev/ttyS0 2>/dev/null || true
      exit 1
    fi
    ## 产物清理：抹掉指纹，让每台节点首启生成自己的 SSH host key / machine-id
    rm -f /etc/machine-id /var/lib/dbus/machine-id 2>/dev/null || true
    rm -f /etc/ssh/ssh_host_*
    cloud-init clean --logs
    echo "NAS-LAB-GOLDEN-OK" > /dev/ttyS0 2>/dev/null || true

power_state:
  mode: poweroff
  message: tests/vm nas-openrc golden image build finished
  timeout: 60
