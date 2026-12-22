#cloud-config
## tests/vm golden「nas-block」构建（M18 块共享派生镜像，backing ← nas-core）
## 产物 = builder overlay 本体（qcow2 backing 指向 nas-core），节点 OS 盘再 overlay 其上。
## 内容：LIO/targetcli（iSCSI target 词形）+ open-iscsi（initiator，iscsiadm）+ nvme-cli
## （NVMe-oF initiator 词形）。nvmetcli 不在 Debian trixie 套件内（仅 forky/sid 有 0.9-1，
## sources.debian.org 2026-10 核实）——NVMe-oF target 侧配置走 configfs
## （/sys/kernel/config/nvmet）+ nvme-cli 双端钉测；若后续确需 nvmetcli，走
## artifacts.env 锁 SHA256 的受控下载（restic/rclone 同模式），不混 sid 源。
## 初始态纪律（仿 core golden 对 smbd/nfs 的先例）：工具就绪但不预启任何 target/initiator
## daemon——iscsid/open-iscsi 及其 socket 单元 stopped+disabled，场景用时装起；内核模块
## 不在 boot 预加载（诚实缺席语义），节点角色检查与场景动作按需 modprobe 探测。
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

## targetcli-fb（LIO 管理 shell；python3-rtslib-fb/configshell-fb 等依赖自动带入）、
## open-iscsi（iscsid + iscsiadm）、nvme-cli（NVMe 管理词形）
packages:
  - targetcli-fb
  - open-iscsi
  - nvme-cli

runcmd:
  ## 初始态：iSCSI initiator 服务只装不跑（留给 NAS 软件/场景按需装起）；无任何 target 配置
  - |
    set -eu
    systemctl disable --now iscsid open-iscsi 2>/dev/null || true
    systemctl disable --now iscsid.socket iscsiuio.socket 2>/dev/null || true
  - |
    set -eu
    ## 构建验收：target/initiator 工具在场 + 块共享内核模块可加载
    miss=""
    for b in targetcli iscsiadm nvme; do
      command -v "$b" >/dev/null 2>&1 || miss="$miss $b"
    done
    ## LIO（iSCSI target）与 NVMe-oF target（nvmet）的内核侧在场性：逐一 modprobe
    ## 验证可加载。仅作构建期验证——模块态是 runtime 的，不落盘，不写任何
    ## boot 预加载配置；镜像内保持诚实缺席，由角色检查/场景按需 modprobe。
    for m in configfs target_core_mod iscsi_target_mod target_core_file target_core_iblock nvmet nvmet_tcp; do
      if ! modprobe "$m" 2>/dev/null; then
        miss="$miss mod:$m"
      fi
    done
    if [ -n "$miss" ]; then
      echo "NAS-LAB-GOLDEN-FAIL:$miss" > /dev/ttyS0 2>/dev/null || true
      exit 1
    fi
    ## 证据输出：版本随构建日志落串口
    targetcli --version
    iscsiadm --version
    nvme --version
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
  message: tests/vm nas-block golden image build finished
  timeout: 60
