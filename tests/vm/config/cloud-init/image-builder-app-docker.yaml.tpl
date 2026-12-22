#cloud-config
## tests/vm golden「nas-app-docker」: nas-core 派生，单独承载架构 §7 rootful Docker 真机验收。
## 普通 nas-app 保持 Podman-only；此镜像仅供 apps-lifecycle/apps-stream-revocation。
hostname: nas-builder
manage_etc_hosts: true
preserve_hostname: false
timezone: @TIMEZONE@
ssh_pwauth: false

bootcmd:
  - install -d -m 0755 /etc/apt/keyrings
  - curl -fsSL --retry 5 --retry-delay 3 @DOCKER_APT_MIRROR@/linux/debian/gpg -o /etc/apt/keyrings/docker.asc

write_files:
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

package_update: true
package_upgrade: false

packages:
  - ca-certificates
  - docker-ce
  - docker-ce-cli
  - containerd.io
  - docker-buildx-plugin
  - docker-compose-plugin
  - python3
  - ffmpeg
  - poppler-utils
  - libimage-exiftool-perl

runcmd:
  - |
    set -eu
    usermod -aG docker naslab
    systemctl enable --now docker
    docker compose version >/dev/null
    test -b /dev/vdc
    docker load --input /dev/vdc
    image_id="$(docker image inspect --format '{{.Id}}' jellyfin/jellyfin:12.1.0)"
    test "$image_id" = "@JELLYFIN_IMPORTED_MANIFEST_ID@" \
      || { echo "NAS-LAB-GOLDEN-FAIL:jellyfin-image-id:$image_id" > /dev/ttyS0 2>/dev/null || true; exit 1; }
    image_version="$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.version"}}' jellyfin/jellyfin:12.1.0)"
    test "$image_version" = "12.1" \
      || { echo "NAS-LAB-GOLDEN-FAIL:jellyfin-image-version:$image_version" > /dev/ttyS0 2>/dev/null || true; exit 1; }
    docker run --rm alpine:3.20 true
    docker image inspect jellyfin/jellyfin:12.1.0 >/dev/null
    docker image inspect busybox:latest >/dev/null
    docker image inspect ghcr.io/immich-app/immich-server:v3.2.4 >/dev/null
    docker image inspect ghcr.io/immich-app/immich-machine-learning:v3.2.4 >/dev/null
    docker image inspect ghcr.io/immich-app/postgres:14-vectorchord0.4.3-pgvectors0.2.0 >/dev/null
    docker image inspect docker.io/valkey/valkey:9 >/dev/null
    for b in docker python3; do command -v "$b" >/dev/null 2>&1; done
    systemctl is-active --quiet docker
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
  message: tests/vm nas-app-docker golden image build finished
  timeout: 60
