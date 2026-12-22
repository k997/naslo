#cloud-config
## tests/vm 节点首启身份配置（网络交给 libvirt DHCP 按 MAC 预留，不走 cloud-init）
## 注意：NAS 节点不启动任何容器 daemon——目标 runtime 是 rootless Podman（随 golden 预置），
## fixture 节点的 Docker 已在其 golden 内 enable。此处只做身份与 guest agent。
hostname: @HOSTNAME@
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

growpart:
  mode: auto
  devices: ['/']
resize_rootfs: true

runcmd:
  ## shadow 位收口（naslo-50r）：golden 里的 naslab 来自 builder 首启
  ## （cloud-init users 模块产物，shadow='!' 锁定）。Alpine/Void 的
  ## openssh 无 PAM，sshd 对 '!' 锁定账号连 pubkey 也拒（实测：'!' 时
  ## publickey Permission denied，'*' 后可达；cloud-init 对 existing user
  ## 忽略 passwd/lock_passwd，修不了这个锁）。这里确定性把 shadow 位钉成
  ## 「无密码但未锁定」；密码认证已在两层关闭（ssh_pwauth: false +
  ## sshd PasswordAuthentication no），'*' 是惰性事实不是凭据。
  - usermod -p '*' naslab || true
  - @GUEST_AGENT_CMD@

final_message: "tests/vm: @HOSTNAME@ cloud-init finished after $UPTIME seconds"
