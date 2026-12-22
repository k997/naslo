#cloud-config
## tests/vm golden「nas-runit」构建（naslo-50r：runit init 方言钉测底座）
## builder = Debian base（组装器 OS，不用来出产物）；产物 = 第二块 virtio 盘（/dev/vdb）
## 上装配的 Void 系统。原料 = 只读 ISO（卷标 VOIDROOTFS）内的官方 ROOTFS tarball
##（宿主侧 download-image.sh void 已做 sha256 校验）。Void 无官方云镜像
##（live/current 实测 20230628/20240314/20250202 均无 CLOUD 形态），从官方
## ROOTFS 装配是拿到真 runit 宿主的唯一干净路径。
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

package_update: true
packages:
  - xz-utils
  - parted
  - e2fsprogs

write_files:
  - path: /opt/naslo-build/build-void.sh
    permissions: '0700'
    content: |
      #!/bin/bash
      # naslo-50r：在目标盘上装配 Void/runit 底座（builder 内 root 运行）。
      # 盘位（builder 几何，实测于 2026-10-08 串口日志）：vda=builder overlay、
      # vdb=seed、vdc=目标盘、sr0=ROOTFS ISO。grub/fstab 一律用 LABEL（节点上
      # 目标盘独占 vda 位，几何与 builder 不同，LABEL 不随盘位漂移）。
      # 每步失败即停（ERR trap 把 FAIL 词打进串口）；验收不过不写成功标记
      # ——build-image.sh 只认串口 NAS-LAB-GOLDEN-OK。
      set -euxo pipefail
      trap 'echo "NAS-LAB-GOLDEN-FAIL:build-void-step-failed" > /dev/ttyS0 2>/dev/null || true' ERR
      TARGET=/dev/vdc
      ISO=/dev/sr0
      MNT=/mnt/void
      TARBALL=@VOID_ROOTFS@

      mkdir -p /media/iso "$MNT"
      mount -t iso9660 "$ISO" /media/iso
      test -f "/media/iso/$TARBALL"

      parted -s "$TARGET" mklabel msdos mkpart primary ext4 1MiB 100%
      parted -s "$TARGET" set 1 boot on
      ## 分区节点就绪等待（实测竞态：parted 成功退出 ≠ /dev/vdc1 已由
      ## udev 挂出——2026-10-08 构建轮 3 在 mkfs 上输给该窗口）。有界等
      ## 待 + partprobe 补探 + 最终断言，不写死 sleep 赌运气。
      for _ in 1 2 3 4 5 6 7 8 9 10; do
        test -b "${TARGET}1" && break
        sleep 1
      done
      test -b "${TARGET}1" || partprobe "$TARGET"
      test -b "${TARGET}1"
      mkfs.ext4 -F -L voidroot "${TARGET}1"
      mount "${TARGET}1" "$MNT"
      tar -xJf "/media/iso/$TARBALL" -C "$MNT"

      cp /etc/resolv.conf "$MNT/etc/resolv.conf"
      mount --bind /dev  "$MNT/dev"
      mount -t proc none "$MNT/proc"
      mount -t sysfs none "$MNT/sys"

      chroot "$MNT" /bin/bash -eux <<'CHROOT'
      ## xbps 源 → 国内镜像（@VOID_REPO_MIRROR@ 已由宿主渲染时替换）。
      ## ROOTFS 20250202 实测：/etc/xbps.d 不存在，默认源在
      ## /usr/share/xbps.d/00-repository-main.conf（repo-default/current）；
      ## /etc/xbps.d 同名文件按 xbps.d(5) 优先级遮蔽默认副本。
      mkdir -p /etc/xbps.d
      cp /usr/share/xbps.d/00-repository-main.conf /etc/xbps.d/00-repository-main.conf
      sed -i 's|https://repo-default.voidlinux.org|@VOID_REPO_MIRROR@|g' /etc/xbps.d/00-repository-main.conf
      xbps-install -Sy
      xbps-install -yu xbps
      xbps-install -yu
      xbps-install -y linux grub sudo bash
      ## 服务使能：ROOTFS 20250202 实测默认只 enable udevd + agetty-tty1..6，
      ## sshd/dhcpcd 需显式接入 runsvdir default（ln 到 /var/service 词形即
      ## /etc/runit/runsvdir/default —— /var/service -> ../run/runit/runsvdir/current）
      ln -sf /etc/sv/sshd /etc/runit/runsvdir/default/sshd
      ln -sf /etc/sv/dhcpcd /etc/runit/runsvdir/default/dhcpcd
      ln -sf /etc/sv/agetty-ttyS0 /etc/runit/runsvdir/default/agetty-ttyS0
      ## 实验室身份（Void 节点无 cloud-init：naslab + sudo NOPASSWD + lab key 烘焙进 golden）。
      ## usermod -p '*'：shadow 位钉成「无密码但未锁定」——Void 的 openssh
      ## 无 PAM，'!' 锁定账号连 pubkey 也拒（naslo-50r Alpine 实测同因）；
      ## sshd PasswordAuthentication 默认 no，'*' 是惰性事实不是凭据。
      useradd -m -s /bin/bash naslab
      usermod -p '*' naslab
      install -d -m 700 -o naslab -g naslab /home/naslab/.ssh
      echo '@SSH_PUBKEY@' > /home/naslab/.ssh/authorized_keys
      chown naslab:naslab /home/naslab/.ssh/authorized_keys
      chmod 600 /home/naslab/.ssh/authorized_keys
      echo 'naslab ALL=(ALL) NOPASSWD:ALL' > /etc/sudoers.d/naslab
      chmod 440 /etc/sudoers.d/naslab
      echo nas-runit > /etc/hostname
      printf 'LABEL=voidroot / ext4 defaults 0 1\n' > /etc/fstab
      ## 内核与引导（grub BIOS/MBR，装进 builder 几何的 vdc；root 用 LABEL；
      ## 串口控制台供排障）
      KVER=$(cd /boot && ls -1 vmlinuz-* | head -1 | sed 's/^vmlinuz-//')
      test -f "/boot/initramfs-${KVER}.img"
      mkdir -p /boot/grub
      cat > /boot/grub/grub.cfg <<GRUB
      set default=0
      set timeout=1
      menuentry 'void' {
      	linux /boot/vmlinuz-$KVER root=LABEL=voidroot ro loglevel=4 console=tty1 console=ttyS0,115200
      	initrd /boot/initramfs-$KVER.img
      }
      GRUB
      grub-install --target=i386-pc /dev/vdc
      ## 指纹清理（sshd run 脚本实测自带 ssh-keygen -A，首启自动再生 host key）
      rm -f /etc/ssh/ssh_host_*
      rm -f /etc/machine-id /var/lib/dbus/machine-id
      CHROOT

      ## 构建验收（卸载前，逐词形钉）。runsvdir 软链的 test 必须在 chroot
      ## 内做——链接目标是绝对路径 /etc/sv/…，从 builder 视角悬空（2026-
      ## 10-08 构建轮 4 实测误报）；grub 词形是 grub-install（Void 的 grub
      ## 包没有名为 grub 的二进制，同轮实测）。
      miss=""
      for b in sv runsvdir sshd dhcpcd grub-install sudo; do
        chroot "$MNT" /bin/bash -c "command -v $b" >/dev/null 2>&1 || miss="$miss $b"
      done
      test -f "$MNT/boot/grub/grub.cfg" || miss="$miss grub-cfg"
      chroot "$MNT" test -e /etc/runit/runsvdir/default/sshd || miss="$miss sshd-not-enabled"
      chroot "$MNT" test -e /etc/runit/runsvdir/default/dhcpcd || miss="$miss dhcpcd-not-enabled"
      test -x "$MNT/usr/bin/runit-init" || miss="$miss runit-init"
      if [ -n "$miss" ]; then
        echo "NAS-LAB-GOLDEN-FAIL:$miss" > /dev/ttyS0 2>/dev/null || true
        exit 1
      fi
      umount "$MNT/dev" "$MNT/proc" "$MNT/sys"
      umount "$MNT"
      umount /media/iso
      echo "NAS-LAB-GOLDEN-OK" > /dev/ttyS0 2>/dev/null || true

runcmd:
  ## 全程透传串口（排障面）；pipefail 保住脚本退出码不被 tee 吞掉
  - sh -c 'set -o pipefail; /opt/naslo-build/build-void.sh 2>&1 | tee /dev/ttyS0'

power_state:
  mode: poweroff
  message: tests/vm nas-runit golden image build finished
  timeout: 300
