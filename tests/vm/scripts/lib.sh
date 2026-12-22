#!/usr/bin/env bash
# tests/vm 共享库：配置加载、节点寻址、libvirt/ssh 封装、模板渲染、节点生命周期。
# 约定：所有入口脚本第一件事 `source scripts/lib.sh`；本库不执行长任务。
#
# 与 Nexora 原版的差异（naslo-0iz 迁移）：
#   - 单 lab：移除 NAS_LAB_ID 多 lab 并行机制（docs/reusable-code.md 资产#58 适配注记
#     「按单 lab 裁剪」）；跨项目共存改为「每项目独立的 网络名/网段/域名前缀」。

set -euo pipefail

LAB_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SCRIPTS_DIR="$LAB_ROOT/scripts"
CONFIG_DIR="$LAB_ROOT/config"
CACHE_DIR="$LAB_ROOT/cache"
IMAGES_DIR="$LAB_ROOT/images"
RUNTIME_DIR="$LAB_ROOT/runtime"
LOGS_DIR="$LAB_ROOT/runtime/logs"
KEYS_DIR="$LAB_ROOT/keys"
ARTIFACTS_DIR="$CACHE_DIR/artifacts"

# ---------------------------------------------------------------- 日志
# 先于一切可能调用 die 的配置校验定义（原版 die 定义在 NAS_LAB_ID 校验之后，
# 非法 NAS_LAB_ID 会以 "die: command not found" 退出 127 而非给出提示——迁移时修正）。
if [ -t 2 ]; then
  C_R=$'\033[31m'; C_G=$'\033[32m'; C_Y=$'\033[33m'; C_B=$'\033[34m'; C_D=$'\033[2m'; C_0=$'\033[0m'
else
  C_R=''; C_G=''; C_Y=''; C_B=''; C_D=''; C_0=''
fi
info() { printf '%s\n' "${C_B}==>${C_0} $*"; }
ok()   { printf '%s\n' "${C_G}  ✓${C_0} $*"; }
warn() { printf '%s\n' "${C_Y}  ! ${C_0} $*" >&2; }
die()  { printf '%s\n' "${C_R}  ✗ ${C_0} $*" >&2; exit 1; }
hr()   { printf '%s\n' "${C_D}──────────────────────────────────────────────────${C_0}"; }

# 会话环境可能把 grep 包成 ugrep 函数（强制 -G 基本正则 + --ignore-files），
# 会让 -E 交替语法失效、并叠加非 GNU 行为；脚本内一律回归真 grep。
# 另注意：不要对 `cmd | grep -q` 使用 pipefail 场景 —— grep -q 命中即退出并关闭
# 管道，上游可能被 SIGPIPE 毒化管道退出码；解析点请先捕获到变量再匹配。
grep() { command grep "$@"; }

# ---------------------------------------------------------------- 默认配置
# 优先级：本文件默认值 < config.env < config.env.local < config/profiles/<profile>.env
NAS_LAB_PROFILE="${NAS_LAB_PROFILE:-normal}"
NAS_LAB_NODES="${NAS_LAB_NODES:-nas-a nas-b}"
# NAS 节点(SUT)使用的 golden；fixture-* 节点固定 nas-fixture。
# 遗留环境可设 NAS_LAB_GOLDEN=nas-base 沿用旧 Docker 版镜像（不再提供构建）。
NAS_LAB_GOLDEN="${NAS_LAB_GOLDEN:-nas-core}"
NAS_LAB_NET_NAME="${NAS_LAB_NET_NAME:-nas-lab}"
NAS_LAB_NET_PREFIX="${NAS_LAB_NET_PREFIX:-192.168.77}"
NAS_LAB_SSH_USER="${NAS_LAB_SSH_USER:-naslab}"
NAS_LAB_TIMEZONE="${NAS_LAB_TIMEZONE:-Asia/Shanghai}"
LIBVIRT_URI="${LIBVIRT_URI:-qemu:///system}"

# 磁盘与等待预算
DATA_DISK_SIZE="${DATA_DISK_SIZE:-8G}"
DATA_DISK_COUNT="${DATA_DISK_COUNT:-3}"              # profile 可覆盖（zfs=5）
NODE_WAIT_TIMEOUT="${NODE_WAIT_TIMEOUT:-300}"        # 每节点 SSH+cloud-init 等待上限(秒)
NODE_STOP_TIMEOUT="${NODE_STOP_TIMEOUT:-120}"        # 优雅停机等待上限(秒)；超时转 destroy
                                                     # 并标记 crash（world save 将拒绝）。
                                                     # 实测定性：本宿主 swap 压力下新节点
                                                     # 首停 >60s 常态发生，120s 覆盖绝大多数。
IMAGE_BUILD_TIMEOUT="${IMAGE_BUILD_TIMEOUT:-3600}"   # golden 构建上限(秒)；zfs 含 dkms 模块编译，预算 1h
BUILDER_VCPU="${BUILDER_VCPU:-2}"
BUILDER_MEM_MIB="${BUILDER_MEM_MIB:-2048}"

# profile 加载基线：load_profile 每次先回到 config 级取值，避免跨 profile 泄漏
_CFG_DISK_COUNT="$DATA_DISK_COUNT"
_CFG_NODES="$NAS_LAB_NODES"
_CFG_GOLDEN="$NAS_LAB_GOLDEN"

# Debian base image（下载目录按序尝试，SHA512SUMS 校验）
DEBIAN_CODENAME="${DEBIAN_CODENAME:-trixie}"
DEBIAN_IMAGE="${DEBIAN_IMAGE:-debian-13-generic-amd64.qcow2}"
DEBIAN_IMAGE_DIRS="${DEBIAN_IMAGE_DIRS:-https://cloud.debian.org/images/cloud/trixie/latest https://mirrors.tuna.tsinghua.edu.cn/debian-cd/image/cloud/trixie/latest https://mirrors.ustc.edu.cn/debian-cd/image/cloud/trixie/latest}"

# 非 systemd init 方言 base（naslo-50r）：
#   Alpine  bios-cloudinit 官方云镜像（OpenRC 内建；.sha512 逐文件校验）——nas-openrc 的 parent
#   Void    官方 ROOTFS tarball（runit 即 PID1；sha256sum.txt 校验）——nas-runit 在 builder 内解包装配
# 文件名钉死发布版本（目录随上游滚动，锁版本与 artifacts.env 同纪律）；目录按序尝试。
ALPINE_RELEASE="${ALPINE_RELEASE:-3.22}"
ALPINE_IMAGE="${ALPINE_IMAGE:-alpine-3.22.6-x86_64-bios-cloudinit-r0.qcow2}"
ALPINE_IMAGE_DIRS="${ALPINE_IMAGE_DIRS:-https://mirrors.ustc.edu.cn/alpine/v${ALPINE_RELEASE}/releases/cloud https://mirrors.tuna.tsinghua.edu.cn/alpine/v${ALPINE_RELEASE}/releases/cloud https://dl-cdn.alpinelinux.org/alpine/v${ALPINE_RELEASE}/releases/cloud}"
VOID_ROOTFS="${VOID_ROOTFS:-void-x86_64-ROOTFS-20250202.tar.xz}"
VOID_IMAGE_DIRS="${VOID_IMAGE_DIRS:-https://mirrors.tuna.tsinghua.edu.cn/voidlinux/live/current https://mirror.sjtu.edu.cn/voidlinux/live/current https://repo-default.voidlinux.org/live/current}"

# 中国大陆镜像源（golden image 内写入；Docker 相关仅 fixture golden 使用）
DEBIAN_MIRROR="${DEBIAN_MIRROR:-https://mirrors.ustc.edu.cn}"
ALPINE_MIRROR="${ALPINE_MIRROR:-https://mirrors.ustc.edu.cn/alpine}"
DOCKER_APT_MIRROR="${DOCKER_APT_MIRROR:-https://mirrors.aliyun.com/docker-ce}"
DOCKER_HUB_MIRROR="${DOCKER_HUB_MIRROR:-https://docker.m.daocloud.io}"

# NAS 项目部署（./vm deploy）：默认取本仓库根（lab 位于 <仓库根>/tests/vm）
NAS_PROJECT_DIR="${NAS_PROJECT_DIR:-$(cd "$LAB_ROOT/../.." && pwd)}"
NAS_BUILD_TARGET="${NAS_BUILD_TARGET:-./cmd/contentd}" # 兼容遗留单目标词（deploy 用 NAS_BUILD_TARGETS 多目标）
NAS_SERVICE_UNIT="${NAS_SERVICE_UNIT:-contentd}"
# 宿主机 /tmp 为小容量 tmpfs 时，在 config.env(.local) 指定 go 构建临时目录
NAS_BUILD_TMPDIR="${NAS_BUILD_TMPDIR:-}"

for _cfg in "$LAB_ROOT/config.env" "$LAB_ROOT/config.env.local"; do
  # shellcheck disable=SC1090
  [ -f "$_cfg" ] && . "$_cfg"
done
unset _cfg

# ---------------------------------------------------------------- lab 身份（跨项目共存）
# naslo 与 Nexora 的 lab 可能同宿主并存：二者用各自独立的项目级身份（写在各自
# config.env，入 git）——网络名/网段互异（naslo: naslo-lab 192.168.79；Nexora:
# nas-lab 192.168.77，已占用段另有 78/80），libvirt 域名以 NAS_LAB_DOM_PREFIX 前缀
# 区分（naslo: naslo-nas-a；Nexora 默认无前缀: nas-a）。节点逻辑名（nas-a/nas-b/
# fixture-a）在两套脚本内保持一致，盘序/MAC 表跨项目复用（各自是独立 L2，不冲突）。
NAS_LAB_DOM_PREFIX="${NAS_LAB_DOM_PREFIX:-}"

# 节点逻辑名 → libvirt 域名
dom_of() {
  if [ -n "$NAS_LAB_DOM_PREFIX" ]; then printf '%s-%s' "$NAS_LAB_DOM_PREFIX" "$1"; else printf '%s' "$1"; fi
}

read -ra NODES <<< "$NAS_LAB_NODES"

# ---------------------------------------------------------------- golden 镜像注册表
# 分层（对应 Stage 0—9 Roadmap，详见 README）：
#   nas-core    Stage 1—4 通用 NAS SUT 底座（无任何容器 daemon）
#   nas-zfs     Stage 5 派生（← core）：OpenZFS + headers + ZED
#   nas-app     Stage 7 派生（← core）：rootless Podman/Quadlet + media 工具
#   nas-app-docker  nas-core 派生：隔离的官方应用 rootful Docker VM 腿
#   nas-block   M18 块共享派生（← core）：LIO/targetcli + open-iscsi + nvme-cli
#   nas-fixture Stage 4/6/7/8 外部依赖模拟器：Docker + NUT（非 NAS 产品环境）
#   nas-openrc  naslo-50r init 方言钉测 golden：Alpine/OpenRC（独立 base，非 Debian 派生）
#   nas-runit   naslo-50r init 方言钉测 golden：Void/runit（独立 base，非 Debian 派生）
# 派生镜像以 qcow2 backing 链挂 core；nas-base 为 legacy（只可用不构建）。
GOLDEN_TARGETS="nas-core nas-zfs nas-app nas-app-docker nas-block nas-fixture nas-openrc nas-runit"
LEGACY_GOLDEN="nas-base"

golden_path() { echo "$IMAGES_DIR/$1.qcow2"; }
GOLDEN_IMAGE="$(golden_path "$NAS_LAB_GOLDEN")"   # 兼容旧变量名（sysprep 默认产物等）

# ---------------------------------------------------------------- 节点寻址
# nas-openrc(.14)/nas-runit(.15) 是非 systemd init 的方言钉测节点（naslo-50r：
# OpenRC=Alpine、runit=Void；与 nas-a/nas-b 不同 golden、可并存运行，互不动
# 对方电源态——单 lab 里并行票各跑各的节点）。
node_kind() {
  case "$1" in
    fixture-*) echo fixture ;;
    nas-*)     echo nas ;;
    *) die "未知节点: $1（受支持: nas-* / fixture-*）" ;;
  esac
}
node_ip() {
  case "$1" in
    nas-a)       echo "${NAS_LAB_NET_PREFIX}.11" ;;
    nas-b)       echo "${NAS_LAB_NET_PREFIX}.12" ;;
    fixture-a)   echo "${NAS_LAB_NET_PREFIX}.13" ;;
    nas-openrc)  echo "${NAS_LAB_NET_PREFIX}.14" ;;
    nas-runit)   echo "${NAS_LAB_NET_PREFIX}.15" ;;
    nas-builder) echo "${NAS_LAB_NET_PREFIX}.10" ;;
    *) die "未知节点: $1（受支持: nas-a nas-b fixture-a nas-openrc nas-runit nas-builder）" ;;
  esac
}
node_mac() {
  case "$1" in
    nas-a)       echo "52:54:00:77:00:11" ;;
    nas-b)       echo "52:54:00:77:00:12" ;;
    fixture-a)   echo "52:54:00:77:00:13" ;;
    nas-openrc)  echo "52:54:00:77:00:14" ;;
    nas-runit)   echo "52:54:00:77:00:15" ;;
    nas-builder) echo "52:54:00:77:00:10" ;;
    *) die "未知节点: $1" ;;
  esac
}
# 节点使用的 golden：fixture 节点固定 nas-fixture；NAS 节点随 profile（NAS_LAB_GOLDEN）
node_golden_name() {
  case "$1" in
    fixture-*) echo "nas-fixture" ;;
    *)         echo "$NAS_LAB_GOLDEN" ;;
  esac
}
# 节点身份按固定命名约定（nas-*/fixture-*），与当前 profile 的 NODES 集合解耦：
# profile 决定 up/down/reset 批量操作的对象；单节点命令（ssh/exec/disk/net）对任何
# 已定义节点都可用（如 normal profile 下操作 profile=full 建出的 fixture-a）。
is_lab_node() {
  case "$1" in
    nas-*|fixture-*) return 0 ;;
    *) return 1 ;;
  esac
}

# ---------------------------------------------------------------- profile
# config/profiles/<name>.env 可覆盖：NAS_LAB_VCPU / NAS_LAB_MEM_MIB /
# DATA_DISK_COUNT / NAS_LAB_NODES / NAS_LAB_GOLDEN
load_profile() {
  NAS_LAB_VCPU=""
  NAS_LAB_MEM_MIB=""
  DATA_DISK_COUNT="$_CFG_DISK_COUNT"
  NAS_LAB_NODES="$_CFG_NODES"
  NAS_LAB_GOLDEN="$_CFG_GOLDEN"
  local p="$1"
  NAS_LAB_LOADED_PROFILE="$p"
  case "$p" in
    lite|normal|heavy|zfs|app|app-docker|block|full|fixture|openrc|runit) ;;
    *) die "未知 profile: $p（lite|normal|heavy|zfs|app|app-docker|block|full|fixture|openrc|runit）" ;;
  esac
  local f="$CONFIG_DIR/profiles/$p.env"
  if [ -f "$f" ]; then
    # shellcheck disable=SC1090
    . "$f"
  fi
  if [ -z "$NAS_LAB_VCPU" ]; then
    case "$p" in
      lite|normal|full|fixture|openrc|runit) NAS_LAB_VCPU=1 ;;
      heavy|zfs|app|app-docker|block)         NAS_LAB_VCPU=2 ;;
    esac
  fi
  if [ -z "$NAS_LAB_MEM_MIB" ]; then
    case "$p" in
      lite|openrc|runit)   NAS_LAB_MEM_MIB=768 ;;
      normal|full|fixture) NAS_LAB_MEM_MIB=1024 ;;
      heavy|zfs|app|app-docker|block) NAS_LAB_MEM_MIB=2048 ;;
    esac
  fi
  read -ra NODES <<< "$NAS_LAB_NODES"
  GOLDEN_IMAGE="$(golden_path "$NAS_LAB_GOLDEN")"
}

# ---------------------------------------------------------------- libvirt 封装
QEMU_SYSTEM="$(command -v qemu-system-x86_64 || true)"

# vsh 强制 C locale：libvirt 文案随系统 locale 变化（中文环境输出「运行/活动: 是」），
# 所有对 domstate/net-info 的文本解析必须建立在稳定英文输出上
vsh() { LC_ALL=C LANG=C virsh -c "$LIBVIRT_URI" "$@"; }
domain_exists() { vsh dominfo "$(dom_of "$1")" >/dev/null 2>&1; }
domain_state() { vsh domstate "$(dom_of "$1")" 2>/dev/null || echo unknown; }
node_running() { [ "$(domain_state "$1")" = "running" ]; }

# ---------------------------------------------------------------- 资产身份链
# 节点身份 sidecar：<node>/identity（key=value）。平台在关键事件点写入，证据轮/
# runbook/doctor 只读消费——证据与 substrate 的绑定从台账手抄变成机制输出：
#   golden / golden_fp   create_node 时写入（fp = golden 的 virtual-size-mtime-bytes
#                        组合指纹；FORCE 重建必改 mtime，doctor 用它检测"golden 被换"）
#   nasd_sha256          deploy 成功后写入（宿主侧对产物求和，零成本）
#   world / world_saved_at  world restore 时从 manifest 抄入
identity_path() { echo "$RUNTIME_DIR/$1/identity"; }

identity_get() { # <node> <key> → value（无记录输出空）
  sed -n "s/^$2=//p" "$(identity_path "$1")" 2>/dev/null | head -1
}

identity_set() { # <node> key=value...  原子更新（存在改写、缺失追加、其余保留）
  local node="$1"; shift
  local f
  f="$(identity_path "$node")"
  [ -d "$RUNTIME_DIR/$node" ] || return 0   # 节点目录不存在时不凭空造身份
  local kv k tmp
  tmp="$f.tmp"
  touch "$f"
  cp "$f" "$tmp"
  for kv in "$@"; do
    k="${kv%%=*}"
    if command grep -q "^$k=" "$tmp"; then
      sed -i "s|^$k=.*|$(printf '%s' "$kv" | sed 's/[&|]/\\&/g')|" "$tmp"
    else
      printf '%s\n' "$kv" >> "$tmp"
    fi
  done
  mv "$tmp" "$f"
}

golden_fingerprint() { # <golden_name> → "<virtual_size>-<mtime>-<bytes>"（廉价漂移指纹）
  local f
  f="$(golden_path "$1")"
  if [ ! -f "$f" ]; then
    echo "missing"
    return 0
  fi
  local vs
  vs="$(qemu-img info --output=json "$f" 2>/dev/null | command grep -o '"virtual-size": [0-9]*' | command grep -o '[0-9]*' | head -1)"
  echo "${vs:-?}-$(stat -c %Y "$f")-$(stat -c %s "$f")"
}

# ---------------------------------------------------------------- 资源护栏与停机标记
# 停机方式标记：<node>/.last-stop = graceful|crash。world save 只认 graceful
# （crash/超时 destroy 后的盘面一致性无保证）；只有下一次优雅停止能清除 crash 标记。
mark_stop() { # <node> <graceful|crash>
  local dir="$RUNTIME_DIR/$1"
  [ -d "$dir" ] && printf '%s\n' "$2" > "$dir/.last-stop"
  return 0
}

last_stop_state() { cat "$RUNTIME_DIR/$1/.last-stop" 2>/dev/null || echo ""; }

# mem_guard：up/reset 前的内存预飞。需要的内存 = 本 lab 节点数 × 档位 MiB；
# 可用内存 = MemAvailable，扣掉正在运行的其它域（本 lab 将被 reset 的节点不计，
# 它们销毁后由同规格节点顶替）。可用 < 1.2×需要 即拒绝，OOM 中途杀死证据轮
# 比拒绝启动代价高得多；NAS_LAB_MEM_OVERRIDE=1 显式放行。
mem_guard() {
  if [ "${NAS_LAB_MEM_OVERRIDE:-0}" = "1" ]; then return 0; fi
  local need_mib avail_mib running_mib=0 d line
  need_mib=$(( NAS_LAB_MEM_MIB * ${#NODES[@]} ))
  while IFS= read -r d; do
    [ -n "$d" ] || continue
    local skip=0 n
    for n in "${NODES[@]}"; do [ "$d" = "$(dom_of "$n")" ] && skip=1; done
    [ "$skip" -eq 1 ] && continue
    line="$(vsh dominfo "$d" 2>/dev/null | sed -n 's/^Used memory:[[:space:]]*//p' | awk '{print $1}')"
    [ -n "$line" ] && running_mib=$(( running_mib + line / 1024 ))
  done < <(vsh list --name 2>/dev/null)
  avail_mib="$(awk '/MemAvailable/ {print int($2/1024)}' /proc/meminfo)"
  if [ "$avail_mib" -lt $(( need_mib * 12 / 10 )) ]; then
    die "内存预飞不过: 本 lab 需 ~${need_mib}MiB，宿主 MemAvailable=${avail_mib}MiB（另有运行中域 ${running_mib}MiB 不计入需求）。
    放行需显式 NAS_LAB_MEM_OVERRIDE=1 —— OOM 杀进证据轮的代价比拒绝启动高"
  fi
  info "内存预飞 ✓ 需 ~${need_mib}MiB，MemAvailable=${avail_mib}MiB"
}

require_libvirt() {
  if ! vsh uri >/dev/null 2>&1; then
    die "无法连接 libvirt ($LIBVIRT_URI)。请先完成宿主机准备（README.md『宿主机准备』）:
    sudo systemctl enable --now libvirtd
    并为当前用户授权（polkit 规则或 libvirt 组）。"
  fi
}

ensure_network() {
  if ! vsh net-info "$NAS_LAB_NET_NAME" >/dev/null 2>&1; then
    local net_xml="$RUNTIME_DIR/network.xml"
    render_tpl "$CONFIG_DIR/network.xml.tpl" "$net_xml" \
      "NET_NAME=$NAS_LAB_NET_NAME" \
      "BRIDGE=${NAS_LAB_NET_BRIDGE:-virbr${NAS_LAB_NET_PREFIX##*.}}" \
      "PREFIX=$NAS_LAB_NET_PREFIX"
    info "定义 libvirt 网络 $NAS_LAB_NET_NAME ($NAS_LAB_NET_PREFIX.0/24 NAT)"
    vsh net-define "$net_xml" >/dev/null
  fi
  vsh net-autostart "$NAS_LAB_NET_NAME" >/dev/null 2>&1 || true
  # 捕获到变量再匹配（勿用管道 grep -q：见文件头部注释）。
  # Active 判定必须精确解析该行：net-info 里 Persistent/Autostart 也会输出 yes，
  # 旧的 *'Active:'*yes* 通配会被它们污染而跳过 net-start（全新宿主首次 up 即失败）。
  local ni active
  ni="$(vsh net-info "$NAS_LAB_NET_NAME")" || die "查询网络 $NAS_LAB_NET_NAME 状态失败"
  active="$(printf '%s\n' "$ni" | sed -n 's/^Active:[[:space:]]*//p' | head -1)"
  if [ "$active" != "yes" ]; then
    vsh net-start "$NAS_LAB_NET_NAME" >/dev/null
  fi
  # 已存在网络不会因 config/network.xml 更新而自动补条目：幂等补齐 MAC→IP 预留，
  # 否则新节点（如 fixture-a / 方言钉测节点 nas-openrc/nas-runit）会落到动态池，按名寻址全部失联
  local x n mac ip
  x="$(vsh net-dumpxml "$NAS_LAB_NET_NAME")"
  for n in nas-builder nas-a nas-b fixture-a nas-openrc nas-runit; do
    mac="$(node_mac "$n")"
    case "$x" in *"$mac"*) ;; *)
      ip="$(node_ip "$n")"
      info "网络 $NAS_LAB_NET_NAME 补充 MAC 预留: $n ($ip)"
      vsh net-update "$NAS_LAB_NET_NAME" add ip-dhcp-host \
        "<host mac='$mac' name='$n' ip='$ip'/>" --live --config >/dev/null
      x="$(vsh net-dumpxml "$NAS_LAB_NET_NAME")"
      ;;
    esac
  done
}

# ---------------------------------------------------------------- ssh
SSH_KEY_PATH="$KEYS_DIR/nas-lab"
SSH_OPTS=(-i "$SSH_KEY_PATH" -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
SSH_INTERACTIVE_OPTS=(-i "$SSH_KEY_PATH" -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
                      -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR)

ssh_node() {
  local n="$1"; shift
  ssh "${SSH_OPTS[@]}" "$NAS_LAB_SSH_USER@$(node_ip "$n")" "$@"
}

ensure_key() {
  mkdir -p "$KEYS_DIR"
  if [ ! -f "$SSH_KEY_PATH" ]; then
    info "生成实验室 SSH 密钥 $SSH_KEY_PATH"
    ssh-keygen -q -t ed25519 -N '' -C tests/vm -f "$SSH_KEY_PATH"
  fi
}

# ---------------------------------------------------------------- 模板与 seed
# render_tpl <src> <dst> NAME=VALUE...  替换 @NAME@ 占位符
# 值里的 & 与 \ 必须转义（sed 替换侧元字符）——否则值里的 `&&`（如
# OpenRC 的 `rc-update add … && rc-service … start`，naslo-50r 实测）会被
# 展开成「整个匹配」而静默产出损坏的渲染产物。
render_tpl() {
  local src="$1" dst="$2"; shift 2
  local sed_args=(-e "s|@LAB_ROOT@|$LAB_ROOT|g") kv val
  for kv in "$@"; do
    val="${kv#*=}"
    val="${val//\\/\\\\}"
    val="${val//&/\\&}"
    sed_args+=(-e "s|@${kv%%=*}@|$val|g")
  done
  mkdir -p "$(dirname "$dst")"
  sed "${sed_args[@]}" "$src" > "$dst"
}

make_seed() {
  local out="$1" ud="$2" md="$3"
  if command -v cloud-localds >/dev/null 2>&1; then
    cloud-localds "$out" "$ud" "$md"
  else
    genisoimage -quiet -output "$out" -volid cidata -joliet -rock "$ud" "$md"
  fi
}

# ---------------------------------------------------------------- golden 检查
require_golden_file() {
  local g="$1" f
  f="$(golden_path "$g")"
  [ -f "$f" ] || die "golden image 不存在: $f — 运行 ./vm image-build $g（./vm up 会自动构建所需 golden）"
}
require_node_goldens() {
  local n
  for n in "${NODES[@]}"; do require_golden_file "$(node_golden_name "$n")"; done
}
# 节点 OS 盘 overlay 已存在、但其记录的 golden 与当前要求不一致 → 迁移/切换前必须显式 reset system
node_stale_golden() {
  local dir="$RUNTIME_DIR/$1" prev
  [ -f "$dir/system.qcow2" ] || return 1
  prev="$(cat "$dir/golden" 2>/dev/null || echo '?')"
  [ "$prev" != "$(node_golden_name "$1")" ]
}

# ---------------------------------------------------------------- 盘位
# diskN 序号 → SCSI target 字母（1..26 → a..z）
sd_letter() {
  local i="$1"
  [ "$i" -ge 1 ] && [ "$i" -le 26 ] || die "diskN 序号超出支持范围 1..26: $i"
  printf '%b' "\\$(printf '%03o' $((96 + i)))"
}

# ---------------------------------------------------------------- VM XML
# gen_domain_xml <node> <node|builder>  （内存/CPU 取 NAS_LAB_VCPU/NAS_LAB_MEM_MIB）
# 域名 = dom_of(节点名)；盘/seed 路径始终按节点逻辑名放 $RUNTIME_DIR/<node>。
# fixture 节点不带数据盘（外部依赖模拟器，存储在系统盘上）。
gen_domain_xml() {
  local node="$1" kind="$2"
  local name dir
  name="$(dom_of "$node")"
  dir="$RUNTIME_DIR/$node"
  local data_xml="" i tgt
  if [ "$kind" = "node" ] && [ "$(node_kind "$node")" = "nas" ]; then
    for ((i = 1; i <= DATA_DISK_COUNT; i++)); do
      tgt="sd$(sd_letter "$i")"
      data_xml+="
    <disk type='file' device='disk'>
      <driver name='qemu' type='qcow2' discard='unmap' detect-zeroes='unmap'/>
      <source file='$dir/disk$i.qcow2'/>
      <target dev='$tgt' bus='scsi'/>
      <serial>NASDISK$i</serial>
    </disk>"
    done
  fi
  local title="tests/vm $kind"
  [ -n "$NAS_LAB_DOM_PREFIX" ] && title="tests/vm[$NAS_LAB_DOM_PREFIX] $kind"
  cat <<XML
<domain type='kvm'>
  <name>$name</name>
  <title>$title</title>
  <memory unit='MiB'>$NAS_LAB_MEM_MIB</memory>
  <currentMemory unit='MiB'>$NAS_LAB_MEM_MIB</currentMemory>
  <vcpu placement='static'>$NAS_LAB_VCPU</vcpu>
  <os>
    <type arch='x86_64' machine='q35'>hvm</type>
    <boot dev='hd'/>
  </os>
  <features><acpi/><apic/></features>
  <cpu mode='host-passthrough'/>
  <clock offset='utc'/>
  <on_poweroff>destroy</on_poweroff>
  <on_reboot>restart</on_reboot>
  <on_crash>destroy</on_crash>
  <devices>
    <emulator>$QEMU_SYSTEM</emulator>
    <disk type='file' device='disk'>
      <driver name='qemu' type='qcow2' discard='unmap'/>
      <source file='$dir/system.qcow2'/>
      <target dev='vda' bus='virtio'/>
    </disk>
    <disk type='file' device='disk'>
      <driver name='qemu' type='raw'/>
      <source file='$dir/seed.img'/>
      <target dev='vdb' bus='virtio'/>
      <readonly/>
    </disk>$data_xml
    <controller type='scsi' index='0' model='virtio-scsi'/>
    <interface type='network'>
      <mac address='$(node_mac "$node")'/>
      <source network='$NAS_LAB_NET_NAME'/>
      <model type='virtio'/>
    </interface>
    <channel type='unix'>
      <target type='virtio' name='org.qemu.guest_agent.0'/>
    </channel>
    <console type='pty'>
      <target type='serial' port='0'/>
    </console>
    <!-- 即使 headless 也必须保留 VGA：libvirt 只在有 graphics 设备时才自动补 video，
         缺 VGA 会让 SeaBIOS/GRUB 的 gfxterm 回退异常，内核加载即静默重启（实测复现） -->
    <video>
      <model type='vga' vram='16384' heads='1' primary='yes'/>
    </video>
    <memballoon model='virtio'/>
  </devices>
</domain>
XML
}

# ---------------------------------------------------------------- 节点生命周期
# libvirt dynamic_ownership 会在 VM 启动时把挂载盘属主改为 qemu 用户；
# seed.img 这类 readonly 盘在 VM 停止后可能不恢复属主。文件所在目录归当前用户，
# 删除重建即可修复（避免任何 root 依赖）。
#
# 运行中节点的盘文件永不删除(naslo-dys9 同族加固):节点在跑时 qemu 持有盘
# fd,rm 掉目录项只是制造未链接 inode——VM 继续写旧 inode,文件目录里剩空白
# 壳,停机瞬间世界全丢。属主漂移在运行中的唯一无害处置是如实警告(优雅停止
# 后 libvirt 交还属主;仍有漂移时下一次 up 的自愈路径再重建)。
ensure_rewritable() {
  local f="$1" node="${2:-}"
  if [ -e "$f" ] && [ ! -w "$f" ]; then
    if [ -n "$node" ] && node_running "$node"; then
      warn "$f 属主被 libvirt 动态改写（$(stat -c '%U:%a' "$f" 2>/dev/null)）且 $node 正在运行 — 不删除运行中节点的盘文件；优雅停止后属主交还，仍有漂移由下次 up 自愈"
      return 0
    fi
    warn "文件属主被 libvirt 动态改写且未恢复，删除重建: $f"
    rm -f "$f"
  fi
}

# create_node <node> <profile>：幂等创建 overlay/裸盘/seed 并 define
create_node() {
  local node="$1" profile="$2"
  local dir="$RUNTIME_DIR/$node"
  local gname gfile
  gname="$(node_golden_name "$node")"
  gfile="$(golden_path "$gname")"
  ensure_key
  mkdir -p "$dir" "$LOGS_DIR"

  # ── 守卫段(纯读,零文件变异;先于一切 ensure_rewritable/删除/重建) ──
  # naslo-dys9(qbp6 #11):守卫必须先于任何文件变异——修前 ensure_rewritable
  # 会在换档守卫拒绝之前删掉属主漂移节点的盘文件(守卫拒了盘也没了,运行中
  # 节点被去盘),且 OS 盘删除会顺带绕过 golden 过期闸。
  # G1 OS 盘在场且基于过期 golden → 显式 reset system 路径(overlay 的
  # backing 链不能在 OS 盘不知情时被换掉)。
  if [ -f "$dir/system.qcow2" ] && node_stale_golden "$node"; then
    local prev_g
    prev_g="$(cat "$dir/golden" 2>/dev/null || echo '?')"
    die "$node 的 OS 盘基于 golden [$prev_g]，当前要求 [$gname]。
    golden 切换/首次迁移必须重建 OS 盘：./vm down && ./vm reset system（数据盘保留）"
  fi
  # G2/G3 换档可行性:profile 变化才可能触发重定义——运行中拒;活域有超出
  # 目标档位的 --persistent 热插盘拒(重定义会让它们从域定义静默掉掉)。
  local prev="" dname redefine=0
  dname="$(dom_of "$node")"
  prev="$(cat "$dir/profile" 2>/dev/null || true)"
  if domain_exists "$node" && [ "$prev" != "$profile" ]; then
    if node_running "$node"; then
      die "$node 正在运行且 profile 由 $prev 变为 $profile — 先 ./vm down 再 ./vm up"
    fi
    # profile 护盘：活域里可能有 --persistent 热插的超出档位的数据盘（如 zfs 轮的
    # disk4/5）。重定义会按当前 DATA_DISK_COUNT 生成 XML，这些盘将从域定义里静默
    # 掉掉（盘文件还在，但下次 up 不会挂上）。有此风险时拒绝重定义，指向安全路径。
    local dsk max_extra=0
    for dsk in $(vsh dumpxml "$dname" 2>/dev/null | command grep -oE 'disk[0-9]+\.qcow2' | sed 's/disk\([0-9]*\)\.qcow2/\1/' | sort -un); do
      [ "$dsk" -gt "$max_extra" ] && max_extra="$dsk"
    done
    if [ "$max_extra" -gt "$DATA_DISK_COUNT" ]; then
      die "$node 活域有超出目标档位的数据盘（disk$max_extra > DATA_DISK_COUNT=$DATA_DISK_COUNT），
    重定义会使 disk$((DATA_DISK_COUNT + 1))..$max_extra 从域定义掉掉。安全路径二选一：
    a) ./vm start $node（按既有定义直接上电）；
    b) ./vm disk unplug $node diskN 逐盘拔出后重建，或 ./vm reset all（销毁全部数据）。"
    fi
    redefine=1
  fi
  # G4 OS 盘缺席时 golden 镜像必须在场(创建 overlay 的前提)。
  if [ ! -f "$dir/system.qcow2" ]; then
    require_golden_file "$gname"
  fi

  # ── 变异段(守卫全过,才动盘文件/身份/域定义) ──────────────
  ensure_rewritable "$dir/system.qcow2" "$node"
  if [ ! -f "$dir/system.qcow2" ]; then
    info "创建系统盘 overlay: $node/system.qcow2 (CoW ← $gname)"
    qemu-img create -q -f qcow2 -F qcow2 -b "$gfile" "$dir/system.qcow2"
  fi
  printf '%s\n' "$gname" > "$dir/golden"
  if [ -f "$(identity_path "$node")" ]; then
    identity_set "$node" "node=$node" "lab=${NAS_LAB_DOM_PREFIX:-default}" "golden=$gname" \
      "golden_fp=$(golden_fingerprint "$gname")" "identity_updated_at=$(date -Is)"
  else
    identity_set "$node" "node=$node" "lab=${NAS_LAB_DOM_PREFIX:-default}" "golden=$gname" \
      "golden_fp=$(golden_fingerprint "$gname")" "nasd_sha256=" "world=" "world_saved_at=" \
      "identity_updated_at=$(date -Is)"
  fi

  if [ "$(node_kind "$node")" = "nas" ]; then
    local i
    for ((i = 1; i <= DATA_DISK_COUNT; i++)); do
      ensure_rewritable "$dir/disk$i.qcow2" "$node"
      if [ ! -f "$dir/disk$i.qcow2" ]; then
        info "创建裸数据盘: $node/disk$i.qcow2 ($DATA_DISK_SIZE, sparse)"
        qemu-img create -q -f qcow2 "$dir/disk$i.qcow2" "$DATA_DISK_SIZE"
      fi
    done
  fi

  render_tpl "$CONFIG_DIR/cloud-init/instance.yaml.tpl" "$dir/user-data" \
    "HOSTNAME=$node" "SSH_PUBKEY=$(cat "$SSH_KEY_PATH.pub")" "TIMEZONE=$NAS_LAB_TIMEZONE" \
    "GUEST_AGENT_CMD=$(guest_agent_cmd "$gname")"
  render_tpl "$CONFIG_DIR/cloud-init/meta-data.tpl" "$dir/meta-data" \
    "HOSTNAME=$node" "INSTANCE_ID=nas-lab$( [ -n "$NAS_LAB_DOM_PREFIX" ] && printf -- '-%s' "$NAS_LAB_DOM_PREFIX" )-${node}-001"
  ensure_rewritable "$dir/seed.img" "$node"
  make_seed "$dir/seed.img" "$dir/user-data" "$dir/meta-data"

  # 守卫(运行中换档/热插盘护盘/golden 过期)已在函数前段纯读完成——本段只做
  # 变异(naslo-dys9 qbp6 #11:守卫先于任何文件变异,修前 ensure_rewritable
  # 会在守卫拒绝前删盘)。
  gen_domain_xml "$node" node > "$dir/domain.xml"

  if domain_exists "$node"; then
    if [ "$redefine" -eq 1 ]; then
      info "重新定义 $node（profile 变化: $prev → $profile）"
      vsh undefine "$dname" >/dev/null
      vsh define "$dir/domain.xml" >/dev/null
    fi
  else
    info "定义 VM: $node (域名 $dname, vCPU=$NAS_LAB_VCPU RAM=${NAS_LAB_MEM_MIB}MiB)"
    vsh define "$dir/domain.xml" >/dev/null
  fi
  echo "$profile" > "$dir/profile"
}

# guard_storage_reset_fstab <node>：reset storage 前的驻留 fstab 守卫（naslo-0jvn）。
# 场景把产品写的 fstab 条目（磁盘初始化链的 by-partlabel 稳定引用等）驻留在
# 节点后，reset storage 换掉裸数据盘会使引用悬空——节点重启即 emergency boot
# 不可达（naslo-wijl 复跑轮实证 2026-10-24：by-partlabel 悬空→emergency boot）。
# 守卫在破坏性动作**之前**读真实 fstab（取证纪律：写前观察），命中即
# fail-closed 拒绝并给出处置路径；宿主不可达时无法验证，如实告警后放行
# （operator 可能正在恢复一台已 emergency 的节点，阻塞它等于堵死恢复路径）。
# 检测词形（与产品写面同一事实来源）：
#   - /dev/disk/by-partlabel/*  磁盘初始化链的稳定引用词形（disk_init.go
#     gptStableRefPrefix）；reset storage 后分区消失 → 悬空；
#   - by-id/by-path 含 NASDISK  lab 数据盘的 serial 识别词（QEMU serial）；
#   - by-uuid/by-partuuid       解析符号链接目标后命中 NASDISK 的。
guard_storage_reset_fstab() {
  local node="$1" hits
  if ! ssh_node "$node" true >/dev/null 2>&1; then
    warn "$node: SSH 不可达——无法核验驻留 fstab；reset storage 将换掉全部数据盘，"
    warn "  若节点驻留了对数据盘的 fstab 引用（by-partlabel / NASDISK by-id），重启会进 emergency boot（naslo-0jvn）"
    return 0
  fi
  # 远端三段检测：① by-partlabel 引用；② by-id/by-path 带 NASDISK serial；
  # ③ by-uuid/by-partuuid 解析目标落在大写 NASDISK（lab 数据盘）上。
  hits="$(ssh_node "$node" "grep -nE '^[[:space:]]*/dev/disk/by-partlabel/' /etc/fstab 2>/dev/null; grep -nE '^[[:space:]]*/dev/disk/.*NASDISK' /etc/fstab 2>/dev/null; for u in \$(awk '/^[[:space:]]*#/ {next} NF==0 {next} {print \$1}' /etc/fstab 2>/dev/null | grep -E '^/dev/disk/by-(uuid|partuuid)/' | sort -u); do t=\$(readlink -f \"\$u\" 2>/dev/null); [ -n \"\$t\" ] || continue; d=\$(lsblk -npo PKNAME \"\$t\" 2>/dev/null | tail -1); [ -n \"\$d\" ] || d=\"\$t\"; lsblk -nno SERIAL \"\$d\" 2>/dev/null | grep -q NASDISK && grep -Fn \"\$u\" /etc/fstab 2>/dev/null | head -1; done" 2>/dev/null)" || true
  if [ -n "$hits" ]; then
    printf '%s\n' "$hits" | while IFS= read -r h; do warn "$node fstab: $h"; done
    die "$node: reset storage 前发现驻留 fstab 对数据盘的引用（naslo-0jvn：换盘后引用悬空→emergency boot）。处置：① 清掉相关条目（./vm exec $node 编辑 /etc/fstab，自行核对）；② 或 ./vm world restore $node <name> 回放 pristine 世界（秒级，优先）；③ 或确认放弃数据盘内容后 ./vm reset all（OS 盘一并重建，不受 fstab 悬空影响）"
  fi
  ok "$node: 驻留 fstab 无数据盘引用（storage reset 安全）"
}

# destroy_node <node> <system|storage|all>：停止 + 取消定义 + 按范围删盘
destroy_node() {
  local node="$1" scope="$2" dname
  dname="$(dom_of "$node")"
  local dir="$RUNTIME_DIR/$node"
  if node_running "$node"; then
    info "强制停止 $node (virsh destroy)"
    vsh destroy "$dname" >/dev/null
  fi
  if domain_exists "$node"; then
    vsh undefine "$dname" >/dev/null
  fi
  case "$scope" in
    system)  rm -f "$dir/system.qcow2" "$dir/golden" ;;
    storage) rm -f "$dir"/disk*.qcow2 ;;
    all)     rm -rf "$dir" ;;
  esac
}

start_nodes_parallel() {
  local n pids=() dname
  for n in "${NODES[@]}"; do
    dname="$(dom_of "$n")"
    ( vsh start "$dname" >/dev/null ) &
    pids+=($!)
  done
  local rc=0 p
  for p in "${pids[@]}"; do wait "$p" || rc=1; done
  [ "$rc" -eq 0 ] || die "至少一台 VM 启动失败 — 查看 ./vm console <node> 或 $LOGS_DIR"
}

# 就绪判定：SSH + 按 golden 角色的组件检查。普通 NAS profile 不要求容器 daemon；
# nas-app-docker 是受限例外，只供架构 §7 的真实 rootful Docker 应用测试。
node_ready_expr() {
  local g
  g="$(node_golden_name "$1")"
  case "$g" in
    nas-fixture) echo 'systemctl is-active --quiet docker' ;;
    nas-app-docker) echo 'systemctl is-active --quiet docker && docker compose version >/dev/null && docker image inspect --format={{.Config.Labels}} jellyfin/jellyfin:12.1.0 | grep -Fq org.opencontainers.image.version:12.1 && docker image inspect alpine:3.20 >/dev/null && docker image inspect busybox:latest >/dev/null && docker image inspect ghcr.io/immich-app/immich-server:v3.2.4 >/dev/null && docker image inspect ghcr.io/immich-app/immich-machine-learning:v3.2.4 >/dev/null && docker image inspect ghcr.io/immich-app/postgres:14-vectorchord0.4.3-pgvectors0.2.0 >/dev/null && docker image inspect docker.io/valkey/valkey:9 >/dev/null' ;;
    nas-zfs)     echo 'sudo modprobe zfs 2>/dev/null || true; zfs version >/dev/null' ;;
    nas-block)   echo 'sudo modprobe target_core_mod 2>/dev/null || true; sudo targetcli --version >/dev/null && iscsiadm --version >/dev/null && sudo nvme --version >/dev/null' ;;
    nas-app)     echo 'podman --version >/dev/null && sudo -u '"$NAS_LAB_SSH_USER"' -- env XDG_RUNTIME_DIR=/run/user/$(id -u '"$NAS_LAB_SSH_USER"') podman info >/dev/null 2>&1' ;;
    # 非 systemd 方言节点（naslo-50r）：角色检查 = 对应 init 的服务管理词形在场
    nas-openrc)  echo 'command -v rc-service >/dev/null && command -v rc-update >/dev/null' ;;
    nas-runit)   echo 'command -v sv >/dev/null && test -d /var/service' ;;
    *)           echo 'true' ;;
  esac
}

# cloud-init 完成门（wait_node 用）：非 systemd golden 里只有 Alpine 带 cloud-init；
# Void 节点无 cloud-init（golden 内身份已烘焙），SSH 可达即过门——cloud-init 命令
# 在场与否本身就是 golden 家族差异的一部分，不假装统一。
node_wait_expr() {
  case "$(node_golden_name "$1")" in
    nas-runit) echo ':' ;;
    *)         echo 'cloud-init status --wait >/dev/null 2>&1' ;;
  esac
}

# guest_agent_cmd <golden>：节点首启 cloud-init 的 guest agent 装配词（随 init 家族分派）。
guest_agent_cmd() {
  case "$1" in
    nas-openrc) echo 'rc-update add qemu-guest-agent default && rc-service qemu-guest-agent start' ;;
    nas-runit)  echo 'true' ;;   # Void golden 无 guest agent（console/ssh 足够钉测）
    *)          echo 'systemctl enable --now qemu-guest-agent' ;;
  esac
}

# wait_node <node>：轮询 SSH + cloud-init 完成（按 golden 家族）+ golden 角色检查
wait_node() {
  local n="$1" ready wait_gate
  ready="$(node_ready_expr "$n")"
  wait_gate="$(node_wait_expr "$n")"
  local deadline=$(( SECONDS + NODE_WAIT_TIMEOUT ))
  info "等待 $n 就绪 (SSH + golden[$(node_golden_name "$n")])…"
  while :; do
    if ssh_node "$n" "$wait_gate && $ready" 2>/dev/null; then
      printf '%s\n' "" >&2
      return 0
    fi
    if [ "$SECONDS" -ge "$deadline" ]; then
      printf '%s\n' "" >&2
      return 1
    fi
    printf '.' >&2
    sleep 5
  done
}

wait_nodes_parallel() {
  local n pids=() p rc=0
  for n in "${NODES[@]}"; do
    ( wait_node "$n" ) &
    pids+=($!)
  done
  for p in "${pids[@]}"; do wait "$p" || rc=1; done
  return "$rc"
}

node_stop_graceful() {
  local n="$1" dname
  dname="$(dom_of "$n")"
  if ! node_running "$n"; then return 0; fi
  vsh shutdown "$dname" >/dev/null 2>&1 || true
  local waited=0
  while [ "$waited" -lt "$NODE_STOP_TIMEOUT" ]; do
    if ! node_running "$n"; then mark_stop "$n" graceful; return 0; fi
    sleep 3
    waited=$((waited + 3))
  done
  warn "$n 未响应 ACPI shutdown（${NODE_STOP_TIMEOUT}s）— 强制 destroy；已标记 crash，world save 将拒绝（start + 优雅 stop 清除）"
  vsh destroy "$dname" >/dev/null 2>&1 || true
  mark_stop "$n" crash
}
