#!/usr/bin/env bash
# 构建 golden images（images/nas-*.qcow2）
# 用法: build-image.sh [nas-core|nas-zfs|nas-app|nas-app-docker|nas-block|nas-fixture|nas-openrc|nas-runit|all|auto ...]   默认 auto
#       auto = 当前 profile + 节点集合所需的 golden；all = 全部 golden（按依赖顺序）
#
# golden 分层（qcow2 backing 链，对应 Stage 0—9 Roadmap）:
#   nas-core    ← cache/Debian base   8G   NAS SUT 底座（Stage 1—4；无任何容器 daemon）
#   nas-zfs     ← images/nas-core     8G   OpenZFS + headers + ZED（Stage 5；dkms 编译最慢）
#   nas-app     ← images/nas-core     8G   rootless Podman/Quadlet + media 工具（Stage 7）
#   nas-app-docker ← images/nas-core  16G  隔离的 rootful Docker/Compose 应用真机测试
#   nas-block   ← images/nas-core     8G   LIO/targetcli + open-iscsi + nvme-cli（M18 块共享）
#   nas-fixture ← cache/Debian base  16G   Docker + NUT 模拟器（Stage 4/6/8 外部依赖；非 NAS 产品环境）
# 派生镜像产物即 builder overlay 本体（backing 指向父 golden），节点 OS 盘再 overlay 其上。
# 注意：FORCE 重建 core 后，派生镜像与节点 overlay 的 backing 内容已过期，应整体重建。
#
# 与方案的一个偏差（延续既有设计）：builder VM 用裸 qemu 进程直跑（KVM），不经过 libvirt。
# builder 只需要出网（slirp 用户态 NAT 即可），image-build 不依赖 libvirt/root。
#
# 成功判定：cloud-init 末段校验全部组件 → 串口 NAS-LAB-GOLDEN-OK → 关机；
#           本脚本 grep 串口日志确认（qemu 进程退出本身不代表构建成功）。
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

# 修复（naslo-0iz 迁移）：原版不加载 profile 文件，`./vm image-build`（auto）在
# config 设 NAS_LAB_PROFILE=zfs 等场景会按 config 级 golden（nas-core）构建，
# 与 usage「auto=当前 profile 所需」不符。load_profile 后 auto 才反映 profile 的
# NODES/GOLDEN；显式指定目标的调用不受影响（up 内部路径传的就是显式目标）。
load_profile "$NAS_LAB_PROFILE"

FORCE="${FORCE:-0}"

normalize_targets() {
  local out="" t n g
  if [ $# -eq 0 ]; then set -- auto; fi
  for t in "$@"; do
    case "$t" in
      auto)
        for n in "${NODES[@]}"; do
          g="$(node_golden_name "$n")"
          case " $out " in *" $g "*) ;; *) out="$out $g" ;; esac
        done
        ;;
      all)
        for g in $GOLDEN_TARGETS; do
          case " $out " in *" $g "*) ;; *) out="$out $g" ;; esac
        done
        ;;
      nas-core|nas-zfs|nas-app|nas-app-docker|nas-block|nas-fixture|nas-openrc|nas-runit) out="$out $t" ;;
      "$LEGACY_GOLDEN")
        die "$LEGACY_GOLDEN 已退役（Docker 版遗留镜像不再构建）。
    遗留文件可直接沿用：config.env.local 设 NAS_LAB_GOLDEN=nas-base；
    新环境请使用 nas-core（./vm image-build nas-core）"
        ;;
      *) die "未知构建目标: $t（nas-core|nas-zfs|nas-app|nas-app-docker|nas-block|nas-fixture|nas-openrc|nas-runit|all|auto）" ;;
    esac
  done
  # 依赖注入：派生镜像的父镜像（core）缺失时前置
  local deps="" g
  for g in $out; do
    case "$g" in
      nas-zfs|nas-app|nas-app-docker|nas-block)
        if [ ! -f "$(golden_path nas-core)" ]; then
          case " $deps " in *" nas-core "*) ;; *) deps="$deps nas-core" ;; esac
        fi
        ;;
    esac
    deps="$deps $g"
  done
  echo $deps
}

build_one() {
  local t="$1"
  local parent tpl size
  case "$t" in
    nas-core)    parent="$CACHE_DIR/$DEBIAN_IMAGE";     tpl="image-builder.yaml.tpl";          size="8G" ;;
    nas-zfs)     parent="$(golden_path nas-core)";      tpl="image-builder-zfs.yaml.tpl";      size="8G" ;;
    nas-app)     parent="$(golden_path nas-core)";      tpl="image-builder-app.yaml.tpl";      size="8G" ;;
    nas-app-docker) parent="$(golden_path nas-core)";   tpl="image-builder-app-docker.yaml.tpl"; size="16G" ;;
    nas-block)   parent="$(golden_path nas-core)";      tpl="image-builder-block.yaml.tpl";    size="8G" ;;
    nas-fixture) parent="$CACHE_DIR/$DEBIAN_IMAGE";     tpl="image-builder-fixture.yaml.tpl";  size="16G" ;;
    # naslo-50r 非 systemd init 方言 golden：openrc 的 parent 是 Alpine 官方云镜像；
    # runit 的 builder 是 Debian 组装器（golden 产物 = 第二块盘上装配的 Void 系统）
    nas-openrc)  parent="$CACHE_DIR/$ALPINE_IMAGE";     tpl="image-builder-openrc.yaml.tpl";   size="2G" ;;
    nas-runit)   parent="$CACHE_DIR/$DEBIAN_IMAGE";     tpl="image-builder-runit.yaml.tpl";    size="8G" ;;
    *) die "build_one: 未知目标 $t" ;;
  esac
  local img
  img="$(golden_path "$t")"
  if [ -f "$img" ] && [ "$FORCE" != "1" ]; then
    ok "[$t] 已存在: $img（FORCE=1 重建）"
    return 0
  fi

  # 父镜像确保已下载（幂等，校验过即跳过）
  case "$parent" in
    "$CACHE_DIR/$DEBIAN_IMAGE") "$SCRIPTS_DIR/download-image.sh" debian ;;
    "$CACHE_DIR/$ALPINE_IMAGE") "$SCRIPTS_DIR/download-image.sh" alpine ;;
  esac
  [ -f "$parent" ] || die "父镜像不存在: $parent"
  # nas-runit 的组装原料（Void ROOTFS tarball）宿主侧下载校验，经只读 ISO 进 builder
  local VOID_TARBALL_ISO=""
  local VOID_TARGET_IMG=""
  if [ "$t" = "nas-runit" ]; then
    "$SCRIPTS_DIR/download-image.sh" void
    VOID_TARBALL_ISO="$RUNTIME_DIR/nas-builder/void-rootfs.iso"
    VOID_TARGET_IMG="$RUNTIME_DIR/nas-builder/void-target.qcow2"
    info "[$t] 打包 ROOTFS tarball 进只读 ISO: $VOID_TARBALL_ISO"
    rm -f "$VOID_TARBALL_ISO"
    genisoimage -quiet -output "$VOID_TARBALL_ISO" -volid VOIDROOTFS -joliet -rock "$CACHE_DIR/$VOID_ROOTFS"
  fi

  # golden 是多次并发构建共同写入的目标：同目标并发构建必须串行（flock 后双重检查，
  # 等锁期间可能已被另一 lab 构建完成）
  mkdir -p "$IMAGES_DIR"
  exec 9>"$IMAGES_DIR/.build-$t.lock"
  flock 9
  if [ -f "$img" ] && [ "$FORCE" != "1" ]; then
    ok "[$t] 已存在: $img（等待锁期间由其它构建完成；FORCE=1 重建）"
    return 0
  fi

  # golden 曾作为 backing 被改过属主时，mv/sysprep 需要写权限
  ensure_rewritable "$img"

  # FORCE 重建是破坏性事件：受影响 golden 的所有节点 OS 盘 overlay 的 backing 内容
  # 全部过期，本仓库 runtime 内的受影响节点可精确扫描拒绝。
  if [ "$FORCE" = "1" ]; then
    local affected="$t"
    case "$t" in
      nas-core) affected="nas-core nas-zfs nas-app nas-app-docker nas-block" ;;  # 派生 golden 的 backing 也含 core
    esac
    local stale=() d gf
    for d in "$LAB_ROOT/runtime/nas-"* "$LAB_ROOT/runtime/fixture-"*; do
      [ -f "$d/system.qcow2" ] || continue
      gf="$(cat "$d/golden" 2>/dev/null || true)"
      case " $affected " in *" $gf "*)
        d="${d%/}"; stale+=("${d#$LAB_ROOT/runtime/}")
        ;;
      esac
    done
    if [ ${#stale[@]} -gt 0 ] && [ "${NAS_BUILD_FORCE_ACK:-0}" != "1" ]; then
      die "FORCE=1 重建 $t 将使以下节点 OS 盘 backing 过期: ${stale[*]}
    确认后以 NAS_BUILD_FORCE_ACK=1 重跑，并对受影响节点 ./vm reset system。"
    fi
  fi

  # builder overlay 按 lab 隔离（RUNTIME_DIR 已含 lab 前缀）：不同 golden 的并发构建
  # 各用各的 overlay，互不覆盖；只有 golden 产物本身靠上面的 flock 串行
  mkdir -p "$RUNTIME_DIR/nas-builder" "$LOGS_DIR"
  ensure_key

  local BUILDER_IMG="$RUNTIME_DIR/nas-builder/builder-$t.qcow2"
  local BUILDER_DIR="$RUNTIME_DIR/nas-builder"
  local SEED="$BUILDER_DIR/seed.img"
  local SERIAL_LOG="$LOGS_DIR/image-build-$t.log"
  local APP_IMAGE_ARCHIVE=""
  local JELLYFIN_IMPORTED_MANIFEST_ID=""
  if [ "$t" = "nas-app-docker" ]; then
    command -v docker >/dev/null 2>&1 || die "nas-app-docker 需要宿主 Docker 中缓存的 Jellyfin 12.1.0 契约镜像 (sha256:6370ab0005b4…)"
    local jellyfin_image_id
    jellyfin_image_id="$(docker image inspect jellyfin/jellyfin:12.1.0 --format '{{.Id}}' 2>/dev/null)" \
      || die "宿主 Docker 缺少 jellyfin/jellyfin:12.1.0；官方 registry 当前无此 tag，需先准备契约镜像"
    case "$jellyfin_image_id" in
      sha256:6370ab0005b4*) ;;
      *) die "宿主 Jellyfin 镜像 ID 不符合已验证的 12.1.0 契约: $jellyfin_image_id" ;;
    esac
    local app_images=(
      jellyfin/jellyfin:12.1.0
      alpine:3.20
      busybox:latest
      ghcr.io/immich-app/immich-server:v3.2.4
      ghcr.io/immich-app/immich-machine-learning:v3.2.4
      ghcr.io/immich-app/postgres:14-vectorchord0.4.3-pgvectors0.2.0
      docker.io/valkey/valkey:9
    )
    local image
    for image in "${app_images[@]}"; do
      docker image inspect "$image" >/dev/null 2>&1 || die "nas-app-docker 宿主 Docker 缺少预缓存镜像: $image"
    done
    APP_IMAGE_ARCHIVE="$BUILDER_DIR/app-images.tar"
    rm -f "$APP_IMAGE_ARCHIVE"
    info "[$t] 导出七个已缓存的应用镜像到只读 builder 盘"
    docker save --output "$APP_IMAGE_ARCHIVE" "${app_images[@]}"
    JELLYFIN_IMPORTED_MANIFEST_ID="$(tar -xOf "$APP_IMAGE_ARCHIVE" index.json | python3 -c 'import json,sys; entries=json.load(sys.stdin)["manifests"]; matches=[m for m in entries if m.get("annotations",{}).get("io.containerd.image.name")=="docker.io/jellyfin/jellyfin:12.1.0"]; assert len(matches)==1; print(matches[0]["digest"])')"
    [[ "$JELLYFIN_IMPORTED_MANIFEST_ID" =~ ^sha256:[[:xdigit:]]{64}$ ]] \
      || die "宿主导出的 Jellyfin OCI manifest digest 格式无效: $JELLYFIN_IMPORTED_MANIFEST_ID"
  fi

  info "[$t] 创建 builder overlay ($size, 基于 $(basename "$parent"))"
  rm -f "$BUILDER_IMG" "$SERIAL_LOG"
  if [ -n "$VOID_TARGET_IMG" ]; then
    rm -f "$VOID_TARGET_IMG"
    qemu-img create -q -f qcow2 "$VOID_TARGET_IMG" "3G"
  fi
  qemu-img create -q -f qcow2 -F qcow2 -b "$parent" "$BUILDER_IMG" "$size"

  info "[$t] 渲染 builder cloud-init seed（国内源: $DEBIAN_MIRROR；Docker: $DOCKER_APT_MIRROR）"
  render_tpl "$CONFIG_DIR/cloud-init/$tpl" "$BUILDER_DIR/user-data" \
    "SSH_PUBKEY=$(cat "$SSH_KEY_PATH.pub")" \
    "DEBIAN_MIRROR=$DEBIAN_MIRROR" \
    "DEBIAN_CODENAME=$DEBIAN_CODENAME" \
    "ALPINE_MIRROR=$ALPINE_MIRROR" \
    "DOCKER_APT_MIRROR=$DOCKER_APT_MIRROR" \
    "DOCKER_HUB_MIRROR=$DOCKER_HUB_MIRROR" \
    "JELLYFIN_IMPORTED_MANIFEST_ID=$JELLYFIN_IMPORTED_MANIFEST_ID" \
    "VOID_ROOTFS=$VOID_ROOTFS" \
    "VOID_REPO_MIRROR=${VOID_REPO_MIRROR:-https://mirrors.tuna.tsinghua.edu.cn/voidlinux}" \
    "TIMEZONE=$NAS_LAB_TIMEZONE"
  render_tpl "$CONFIG_DIR/cloud-init/meta-data.tpl" "$BUILDER_DIR/meta-data" \
    "HOSTNAME=nas-builder" "INSTANCE_ID=nas-lab$( [ -n "$NAS_LAB_DOM_PREFIX" ] && printf -- '-%s' "$NAS_LAB_DOM_PREFIX" )-image-builder-001"
  make_seed "$SEED" "$BUILDER_DIR/user-data" "$BUILDER_DIR/meta-data"

  info "[$t] 启动 builder VM（qemu 直跑，rootless；串口日志: $SERIAL_LOG）"
  info "预计 5~25 分钟（apt 拉取$([ "$t" = nas-zfs ] && echo ' + ZFS dkms 模块编译')）；超时上限 ${IMAGE_BUILD_TIMEOUT}s"
  # 注意：这里不能加 -nodefaults —— 裁掉默认 VGA 后，headless 下 GRUB gfxterm 回退异常，
  # 内核加载即静默重启（实测：8 分钟循环 145 次、无一行内核输出）。
  # libvirt 定义的节点会自动带 video 设备，不受此影响。
  local rc=0
  local extra_drives=()
  if [ -n "$VOID_TARGET_IMG" ]; then
    extra_drives+=(
      -drive "file=$VOID_TARGET_IMG,if=virtio,format=qcow2"
      -drive "file=$VOID_TARBALL_ISO,media=cdrom,readonly=on"
    )
  fi
  if [ -n "$APP_IMAGE_ARCHIVE" ]; then
    extra_drives+=(-drive "file=$APP_IMAGE_ARCHIVE,if=virtio,format=raw,readonly=on")
  fi
  timeout -k 30 "$IMAGE_BUILD_TIMEOUT" "$QEMU_SYSTEM" \
    -name "nas-builder$( [ -n "$NAS_LAB_DOM_PREFIX" ] && printf -- '-%s' "$NAS_LAB_DOM_PREFIX" )" \
    -machine q35 \
    -accel kvm \
    -cpu host \
    -smp "$BUILDER_VCPU" \
    -m "$BUILDER_MEM_MIB" \
    -drive "file=$BUILDER_IMG,if=virtio,format=qcow2" \
    -drive "file=$SEED,if=virtio,format=raw,readonly=on" \
    "${extra_drives[@]}" \
    -nic user,model=virtio-net-pci \
    -serial "file:$SERIAL_LOG" \
    -display none \
    -boot c || rc=$?

  if grep -q 'NAS-LAB-GOLDEN-OK' "$SERIAL_LOG" 2>/dev/null; then
    # nas-runit 的产物 = builder 内装配好的第二块盘（Void 系统），不是 builder overlay 本体
    if [ -n "$VOID_TARGET_IMG" ]; then
      mv -f "$VOID_TARGET_IMG" "$img"
      rm -f "$VOID_TARBALL_ISO"
    else
      mv -f "$BUILDER_IMG" "$img"
    fi
    ok "[$t] 构建完成: $img ($(du -h "$img" | cut -f1))"
    if [ "$rc" -ne 0 ]; then
      warn "qemu 退出码 $rc，但成功标记已出现 — 产物有效"
    fi
    # 方案 §7 的宿主侧收尾：virt-sysprep 双保险（machine-id/host key/网络指纹等）
    "$SCRIPTS_DIR/sysprep-image.sh" "$img" || warn "virt-sysprep 未通过 — builder 云内清理已覆盖关键指纹，产物仍可用"
    if [ "$t" = "nas-core" ] && [ "$FORCE" = "1" ]; then
      warn "nas-core 已重建 — 既有 nas-zfs/nas-app/nas-block 与节点 OS 盘 overlay 的 backing 内容已过期"
      warn "请 FORCE=1 重建派生 golden（zfs/app/block），并对使用中的节点执行 ./vm reset system"
    fi
    return 0
  fi

  warn "[$t] 构建未成功（qemu 退出码 $rc；124=超时）。串口日志尾部："
  tail -60 "$SERIAL_LOG" >&2 2>/dev/null || true
  die "[$t] 构建失败 — 可 ./vm ssh nas-builder 看现场（构建期固定 IP $(node_ip nas-builder)），或 FORCE=1 重跑"
}

targets="$(normalize_targets "$@")"
[ -n "$targets" ] || targets=auto
info "构建目标:$targets"
local_rc=0
for t in $targets; do
  build_one "$t" || local_rc=1
done
exit "$local_rc"
