#cloud-config
## tests/vm golden「nas-core」构建（NAS SUT 底座，Stage 1—4 通用；构建完 poweroff，产物 images/nas-core.qcow2）
## 红线：core 不含任何容器 daemon —— D6 Managed App 目标 runtime 是 rootless Podman（Stage 7 派生镜像），
## Docker 只允许出现在 nas-fixture（外部依赖模拟器），不得进入被测 NAS 节点环境。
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

## 早期命令：在任何 apt 操作前换源
bootcmd:
  - rm -f /etc/apt/sources.list

write_files:
  ## Debian 官方源 → 国内镜像（DEB822 格式，Debian 13 推荐）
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

  ## NFS：exports 保持空，由 NAS 软件管理
  - path: /etc/exports
    permissions: '0644'
    content: |
      # managed by NAS software

package_update: true
package_upgrade: false

packages:
  # 基础
  - openssh-server
  - curl
  - wget
  - jq
  - rsync
  - ca-certificates
  - iproute2
  - iputils-ping
  - dnsutils
  - qemu-guest-agent
  # 存储
  - mdadm
  - lvm2
  - parted
  - gdisk
  - e2fsprogs
  - xfsprogs
  - btrfs-progs
  - dosfstools
  - smartmontools
  # 网络
  - nftables
  # 权限
  - acl
  - attr
  - quota
  # SMB
  - samba
  - smbclient
  - cifs-utils
  # NFS
  - nfs-kernel-server
  - nfs-common

runcmd:
  ## golden 状态：Samba/NFS 只装不跑（留给 NAS 软件）；guest agent enable
  - systemctl enable qemu-guest-agent
  - |
    set -eu
    cp -n /etc/samba/smb.conf /etc/samba/smb.conf.dist || true
    printf '[global]\n\tserver role = standalone server\n' > /etc/samba/smb.conf
    systemctl disable --now smbd nmbd 2>/dev/null || true
    systemctl disable nfs-kernel-server 2>/dev/null || true
  - |
    set -eu
    ## 构建验收：逐个确认关键组件，缺失则显式失败（不写成功标记）
    miss=""
    for b in smbd nmbd exportfs showmount mdadm vgcreate lvcreate \
             mkfs.ext4 mkfs.xfs mkfs.btrfs mkfs.vfat smartctl setfacl getfattr \
             rpc.mountd sshd nft; do
      command -v "$b" >/dev/null 2>&1 || miss="$miss $b"
    done
    ## NAS SUT 红线验收：容器 daemon 不得存在于 core（含残留的 enabled 单元）
    if command -v dockerd >/dev/null 2>&1 || command -v docker >/dev/null 2>&1; then
      miss="$miss docker-must-be-absent"
    fi
    if systemctl is-enabled docker >/dev/null 2>&1 || systemctl is-enabled containerd >/dev/null 2>&1; then
      miss="$miss container-runtime-unit-enabled"
    fi
    if [ -n "$miss" ]; then
      echo "NAS-LAB-GOLDEN-FAIL:$miss" > /dev/ttyS0 2>/dev/null || true
      exit 1
    fi
    ## 产物清理：抹掉指纹，让每台节点首启生成自己的 machine-id / SSH host key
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
  message: tests/vm nas-core golden image build finished
  timeout: 60
