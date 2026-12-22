#cloud-config
## tests/vm golden「nas-fixture」构建（外部依赖模拟器节点；构建完 poweroff，产物 images/nas-fixture.qcow2）
## 定位：fixture-a 不是 NAS 产品环境，不受「NAS SUT 不得跑 privileged daemon」约束——
## Docker 在这里是启动第三方 fixture（S3/WebDAV 等）的合法工具。
## 内置：Docker CE（不自动跑任何容器）、NUT dummy-ups 模拟 UPS、测试 CA 脚手架、
##       compose 脚手架（MinIO/rclone WebDAV）。SFTP 端点 = 本机 sshd（测试自建用户）。
hostname: nas-builder
manage_etc_hosts: true
preserve_hostname: false
timezone: @TIMEZONE@
ssh_pwauth: false

users:
  - default
  - name: naslab
    shell: /bin/bash
    groups: [sudo, docker]
    sudo: ["ALL=(ALL) NOPASSWD:ALL"]
    ssh_authorized_keys:
      - @SSH_PUBKEY@

bootcmd:
  - rm -f /etc/apt/sources.list
  - install -d -m 0755 /etc/apt/keyrings
  - curl -fsSL --retry 5 --retry-delay 3 @DOCKER_APT_MIRROR@/linux/debian/gpg -o /etc/apt/keyrings/docker.asc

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

  ## Docker CE 官方包（国内 apt 镜像）；DEB822 必须用 .sources 扩展名
  - path: /etc/apt/sources.list.d/docker.sources
    permissions: '0644'
    content: |
      Types: deb
      URIs: @DOCKER_APT_MIRROR@/linux/debian
      Suites: @DEBIAN_CODENAME@
      Components: stable
      Signed-By: /etc/apt/keyrings/docker.asc

  - path: /etc/docker/daemon.json
    permissions: '0644'
    content: |
      {
        "registry-mirrors": ["@DOCKER_HUB_MIRROR@"],
        "log-driver": "json-file",
        "log-opts": { "max-size": "10m", "max-file": "2" }
      }

  ## NUT：服务端 + dummy-ups 模拟 UPS（Stage 8 PowerGuard 链路: ONLINE→ONBATT→LOWBATT/FSD）
  ## NAS 侧以客户端连 192.168.77.13:3493（只读账号 labmon/labmon；匿名只读默认亦开）。
  ## 注意：write_files 先于包安装执行，此时 nut 组尚不存在——不得写 owner: root:nut，
  ## 属主/权限统一在 runcmd（包安装后）补 chown/chmod（write_files 单条目失败会中止整个模块）。
  ## NUT 运行模式门槛：Debian 默认 MODE=none 时 nut-server/driver 一律不起
  - path: /etc/nut/nut.conf
    permissions: '0644'
    content: |
      MODE=netserver

  - path: /etc/nut/ups.conf
    permissions: '0644'
    content: |
      # tests/vm fixture — dummy-ups 模拟 UPS；driver 周期性重读 port 文件
      [lab-ups]
          driver = dummy-ups
          port = /etc/nut/lab-ups.dev
          desc = "tests/vm fixture UPS simulator"

  - path: /etc/nut/upsd.conf
    permissions: '0644'
    content: |
      LISTEN 0.0.0.0 3493

  - path: /etc/nut/upsd.users
    permissions: '0644'
    content: |
      # 只读监控账号（NAS PowerGuard 客户端用）
      [labmon]
          password = labmon
          upsmon slave

  ## 模拟状态初值 = ONLINE；测试注入方式：cp /opt/fixtures/ups-states/<state>.dev /etc/nut/lab-ups.dev
  - path: /etc/nut/lab-ups.dev
    permissions: '0644'
    content: |
      ups.status: ONLINE
      ups.mfr: tests/vm
      ups.model: LabUPS 1000
      battery.charge: 100
      battery.runtime: 1800
      input.voltage: 230.0
      ups.load: 20

  - path: /opt/fixtures/ups-states/online.dev
    permissions: '0644'
    content: |
      ups.status: ONLINE
      ups.mfr: tests/vm
      ups.model: LabUPS 1000
      battery.charge: 100
      battery.runtime: 1800
      input.voltage: 230.0
      ups.load: 20

  - path: /opt/fixtures/ups-states/onbatt.dev
    permissions: '0644'
    content: |
      ups.status: OB
      ups.mfr: tests/vm
      ups.model: LabUPS 1000
      battery.charge: 80
      battery.runtime: 900
      input.voltage: 0.0
      ups.load: 20

  - path: /opt/fixtures/ups-states/lowbatt.dev
    permissions: '0644'
    content: |
      ups.status: OB LB
      ups.mfr: tests/vm
      ups.model: LabUPS 1000
      battery.charge: 12
      battery.runtime: 120
      input.voltage: 0.0
      ups.load: 35

  - path: /opt/fixtures/ups-states/fsd.dev
    permissions: '0644'
    content: |
      ups.status: FSD
      ups.mfr: tests/vm
      ups.model: LabUPS 1000
      battery.charge: 5
      battery.runtime: 30
      input.voltage: 0.0
      ups.load: 35

  ## S3 兼容端点脚手架（Stage 4 Restic S3 backend / Stage 6 S3 endpoint；镜像钉版 NX-0057）
  - path: /opt/fixtures/minio.compose.yml
    permissions: '0644'
    content: |
      # 用法: fixture-a 上 docker compose -f /opt/fixtures/minio.compose.yml up -d
      # 钉版(NX-0057)：minio 社区末版 release（上游 repo 2026-04 起 archived，此后无新版）。
      # 上游存档后经全部可达 mirror 均解析不出 digest（NX0057-1-pin.log），按任务书 fallback
      # 以官方 release tag 锁定；拉取依赖 mirror 缓存（daocloud/1ms 对该 repo 实测 DENIED/404，
      # 不可用时镜像源由协调者另行裁决）。
      services:
        minio:
          image: minio/minio:RELEASE.2025-10-15T17-29-55Z
          command: server /data --console-address ":9001"
          ports: ["9000:9000", "9001:9001"]
          environment:
            MINIO_ROOT_USER: minioadmin
            MINIO_ROOT_PASSWORD: minioadmin
          volumes: ["minio-data:/data"]
      volumes:
        minio-data: {}

  ## WebDAV 端点脚手架（rclone serve webdav；Stage 6 endpoint / 恶意弱语义端点变体在此改）
  - path: /opt/fixtures/webdav.compose.yml
    permissions: '0644'
    content: |
      # 用法: fixture-a 上 docker compose -f /opt/fixtures/webdav.compose.yml up -d
      # 凭据 webdav/webdav；数据卷 webdav-data
      # 钉版(NX-0057)：digest 对应 tag 1.75.0（ADR-029 锁定版本；2026-09-29 经 1ms.run/daocloud
      # 双 mirror 一致解析，amd64 子清单 sha256:ec1adc2ecacf03f3ae86a20907a76efdb83ddc9ed48ca90ab936a2e50da11afb）
      services:
        webdav:
          image: rclone/rclone@sha256:b06aed988cf5967de7c25be5925240983981c757f4ed1ac9d2fa659d51d60548
          command: serve webdav /data --addr :8080 --user webdav --pass webdav
          ports: ["8080:8080"]
          volumes: ["webdav-data:/data"]
      volumes:
        webdav-data: {}

  ## 测试 CA 生成脚手架（Stage 8 证书导入/轮换/ManagementExposure 用）
  - path: /opt/fixtures/gen-ca.sh
    permissions: '0755'
    content: |
      #!/usr/bin/env bash
      # 生成测试 CA + fixture 服务端证书（幂等）：/opt/fixtures/gen-ca.sh
      set -euo pipefail
      dir=/opt/fixtures/ca
      mkdir -p "$dir"; cd "$dir"
      if [ ! -f ca.crt ]; then
        openssl req -x509 -newkey rsa:4096 -sha256 -days 3650 -nodes \
          -keyout ca.key -out ca.crt -subj "/CN=nas-lab fixture test CA" \
          -addext "basicConstraints=critical,CA:TRUE" \
          -addext "keyUsage=critical,keyCertSign,cRLSign"
      fi
      if [ ! -f server.crt ]; then
        openssl req -newkey rsa:2048 -nodes -keyout server.key -out server.csr \
          -subj "/CN=fixture-a.nas-lab"
        printf 'subjectAltName=DNS:fixture-a.nas-lab,IP:192.168.77.13\nbasicConstraints=CA:FALSE\n' > server.ext
        openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -CAcreateserial \
          -days 825 -sha256 -out server.crt -extfile server.ext
      fi
      echo "CA 就绪: $dir (ca.crt / server.crt / server.key)"

  - path: /opt/fixtures/README.md
    permissions: '0644'
    content: |
      # fixture-a — 外部依赖模拟器（非 NAS 产品环境）
      - SFTP 端点：本机 sshd（测试自行创建专用用户/chroot，不复用 naslab）
      - S3：docker compose -f /opt/fixtures/minio.compose.yml up -d（:9000）
      - WebDAV：docker compose -f /opt/fixtures/webdav.compose.yml up -d（:8080，webdav/webdav）
      - NUT/UPS：已常驻（192.168.77.13:3493，只读 labmon/labmon，匿名只读默认开）
        状态注入：sudo cp /opt/fixtures/ups-states/{online|onbatt|lowbatt|fsd}.dev /etc/nut/lab-ups.dev
      - 测试 CA：/opt/fixtures/gen-ca.sh（幂等，生成 /opt/fixtures/ca/）
      - HTTP 故障代理：按测试套件需要另起容器（本机 Docker 可用）

package_update: true
package_upgrade: false

packages:
  - openssh-server
  - curl
  - jq
  - ca-certificates
  - qemu-guest-agent
  # Docker CE（官方包，非 docker.io）——仅 fixture 使用
  - docker-ce
  - docker-ce-cli
  - containerd.io
  - docker-buildx-plugin
  - docker-compose-plugin
  # NUT 模拟 UPS（Stage 8 D7-S16—19 软件链路）
  - nut-server
  - nut-client

runcmd:
  ## Docker ENABLE + RUNNING（容器按需由测试启动）；NUT dummy-ups 常驻
  - systemctl enable --now docker
  - systemctl enable qemu-guest-agent
  - |
    set -eu
    ## NUT 配置属主/权限收紧（nut 组随包安装就绪；write_files 阶段不能做）
    ## /etc/nut/lab-ups.dev 保持 root:root 0644（无密钥；sudo cp 注入新状态后 nut 仍可读）
    chown root:nut /etc/nut/ups.conf /etc/nut/upsd.conf /etc/nut/upsd.users
    chmod 0640 /etc/nut/ups.conf /etc/nut/upsd.conf /etc/nut/upsd.users
    ## upsmon(nut-monitor) 是客户端监视器：netserver 模式下无 MONITOR 项必然启动失败
    systemctl disable --now nut-monitor >/dev/null 2>&1 || true
    systemctl mask nut-monitor >/dev/null 2>&1 || true
    ## Debian nut 2.8 由 nut-driver-enumerator 管理 driver 实例，且其 reconcile 会拉起/
    ## 重启 nut-server——服务启动间存在竞态（实测 enable --now nut-server 被中途掐掉，
    ## 非零退出 + set -e 会静默中止 runcmd）。一律容错化，是否真正可用由下方验收裁决。
    systemctl enable nut-server nut-driver-enumerator >/dev/null 2>&1 || true
    systemctl enable nut-driver@lab-ups >/dev/null 2>&1 || true
    systemctl restart nut-driver@lab-ups >/dev/null 2>&1 || systemctl restart nut-driver-enumerator >/dev/null 2>&1 || true
    sleep 2
    systemctl restart nut-server >/dev/null 2>&1 || true
    sleep 3
    ## 构建验收
    miss=""
    for b in docker upsc upsd upsmon openssl; do
      command -v "$b" >/dev/null 2>&1 || miss="$miss $b"
    done
    docker compose version >/dev/null 2>&1 || miss="$miss docker-compose"
    systemctl is-active --quiet docker || miss="$miss docker-not-active"
    ups_status="$(upsc lab-ups@localhost ups.status 2>/dev/null || true)"
    printf '%s' "$ups_status" | grep -qx 'ONLINE' || miss="$miss nut-upsc($ups_status)"
    if [ -n "$miss" ]; then
      echo "NAS-LAB-GOLDEN-FAIL:$miss" > /dev/ttyS0 2>/dev/null || true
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
  message: tests/vm nas-fixture golden image build finished
  timeout: 60
