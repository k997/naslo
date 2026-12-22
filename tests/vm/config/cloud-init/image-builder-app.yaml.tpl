#cloud-config
## tests/vm golden「nas-app」构建（Stage 7 Managed Apps/Media 派生镜像，backing ← nas-core）
## 内容 = rootless Podman + systemd user/Quadlet 全套前置 + media processor 工具。
## 红线：不得以「Docker 容器能启动」替代 D6 Managed App Runtime 验证；本镜像刻意不装 Docker。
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

packages:
  # rootless Podman 栈（D6: rootless Podman + systemd user/Quadlet 第一参考路径）
  - podman
  - uidmap
  - slirp4netns
  - passt
  - fuse-overlayfs
  - dbus-user-session
  - catatonit
  # media processor 前置（Stage 7C：JPEG/PNG/WebP、音频、MP4 direct play、PDF）
  - ffmpeg
  - poppler-utils
  - libimage-exiftool-perl

runcmd:
  - |
    set -eu
    ## rootless 前置：subuid/subgid + lingering（user manager 随节点开机启动）
    uid="$(id -u naslab)"
    usermod -v 100000-165535 -w 100000-165535 naslab
    loginctl enable-linger naslab
    ## 构建验收
    miss=""
    for b in podman ffmpeg ffprobe pdfinfo exiftool; do
      command -v "$b" >/dev/null 2>&1 || miss="$miss $b"
    done
    if [ ! -x /usr/libexec/podman/quadlet ] && [ ! -x /usr/lib/systemd/system-generators/quadlet-generator ]; then
      miss="$miss quadlet"
    fi
    grep -q '^naslab:' /etc/subuid || miss="$miss subuid"
    grep -q '^naslab:' /etc/subgid || miss="$miss subgid"
    [ -f /var/lib/systemd/linger/naslab ] || miss="$miss linger"
    if [ -n "$miss" ]; then
      echo "NAS-LAB-GOLDEN-FAIL:$miss" > /dev/ttyS0 2>/dev/null || true
      exit 1
    fi
    ## rootless 冒烟：以 naslab 身份初始化并验证 podman 存储/运行时
    install -d -m 0700 -o naslab -g naslab "/run/user/$uid"
    if ! sudo -u naslab -- env "XDG_RUNTIME_DIR=/run/user/$uid" podman info >/dev/null 2>&1; then
      echo "NAS-LAB-GOLDEN-FAIL:rootless-podman-info" > /dev/ttyS0 2>/dev/null || true
      exit 1
    fi
    ## 产物清理：抹掉指纹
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
  message: tests/vm nas-app golden image build finished
  timeout: 60
