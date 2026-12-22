#!/usr/bin/env bash
# install.sh — naslo 安装脚本：两进程形态部署 + 服务注册 + 首启
# （naslo-so9.3 + naslo-mht4 部署拓扑迁移，docs/architecture.md §1/§13：
# 安装程序探测能力→部署 contentd/nas-manager/nas-helper/nas-recovery
# →注册服务→初始化）。
#
# 部署内容（两进程全量形态——管理面经 contentd 同源代理可测；§1 裁决：
# nas-manager 可选组件，本脚本按「装上并注册」的默认部署交付，卸载面
# 与 uninstall.sh 对称移除）：
#   /usr/local/bin/{contentd,nas-manager,nas-helper,nas-recovery}
#                                                            四程序（来源见 --bin-dir）
#   init 专属服务文件：systemd unit、OpenRC init.d+conf.d、runit run 脚本
#   contentd / nas-helper / nas-manager                       常驻服务，注册并启动
#   nas-recovery                                              按需恢复入口，不注册为常驻
#                                                             服务（systemd unit 无
#                                                             [Install] 段，结构上不可
#                                                             enable）
#   naslo 系统账号（--system，nologin）                        contentd 运行身份
#   naslo-manager 系统账号（主组 naslo，nologin）              nas-manager 运行身份；
#                                                              其数字 uid 写入
#                                                              nas-helper 单元的
#                                                              -allow-uid（helper 仅
#                                                              接受 Manager 调用，§1）
#   /etc/naslo/manager-token                                  服务令牌（0600 root:root；
#                                                              env NASLO_MANAGER_TOKEN
#                                                              注入两单元）
#   /var/lib/naslo-content                                    contentd 数据目录 0700
#                                                             （内容控制库 naslo.db、
#                                                             身份凭据、向导状态）
#   /var/lib/naslo-manager                                    nas-manager 数据目录 0700
#                                                             （管理控制库
#                                                             naslo-manager.db、台账、
#                                                             apps 布局、证书代际）
#   /var/lib/naslo-manager/smb                                SMB 配置根 0700
#
# 单元语义（§1.1）：contentd 与 nas-manager 无跨单元依赖——Manager 停止、
# 故障或卸载不影响 Core 提供内容服务；反之 Core 启动不依赖 Manager。
# nas-manager 缺席时 contentd 的 /api/v1/manager/* 由代理答 typed 503/404
# 诚实呈现，本脚本不做「两进程必须同时活」的伪断言。
#
# 服务令牌（两进程身份契约，§1.1）：Core→Manager 代理与 Manager 的服务
# 令牌门同值共享（env NASLO_MANAGER_TOKEN；contentcore/managercore 同名
# 常量互钉）。注入方式：install.sh 首次安装以 os urandom 同源（od +
# /dev/urandom，64 hex）铸造，落 /etc/naslo/manager-token（0600
# root:root）；systemd 以 EnvironmentFile 注入（PID1 root 读取，文件不进
# 进程可写面）；OpenRC/runit 由 conf.d/run 脚本 source 注入。重跑不轮转
# （幂等：已存在即沿用——轮转会使正在运行的旧进程与重启后的进程失配，
# 属升级面的显式动作，不在安装脚本顺手做）。令牌永不进 argv。
#
# 初始化边界：本脚本不替首装向导干活——bootstrap token 由 contentd 首启
# 时落在 /var/lib/naslo-content/principals.json（带外发放），Admin/名称/
# timezone/存储等经向导完成（internal/api/setup.go）。安装完成提示里给出
# 读取方式。
#
# 失败可重入（幂等）：useradd/groupadd 有 getent 前置守卫；文件一律覆盖
# 写；enable/restart 本身幂等；任一步失败即带原因退出，重跑安全。
#
# 能力探测（§13「缺依赖时明确说明」）：依赖缺失时逐项点名并拒绝执行，
# 不静默降级、不自动安装依赖包（「经用户确认安装」的交互流程随 CLI 化
# 落地）。
#
# 用法:
#   install.sh [--bin-dir DIR] [--dest DIR] [--no-start] [--ab-root]
#              [--with-sftpgo]
#     --bin-dir DIR  四二进制所在目录（缺省：脚本同级 ../bin，
#                    即 `go build ./cmd/...` 的产物目录；须含
#                    contentd/nas-manager/nas-helper/nas-recovery）
#     --dest DIR     安装进假根（打包/幂等演练）：全部文件路径加前缀，
#                    跳过账户/init manager；helper 的 -allow-uid 取
#                    NASLO_HELPER_ALLOW_UID（缺省 999 演练值）
#     --init KIND    仅与 --dest 同用，选择 systemd/openrc/runit 服务文件布局
#     --no-start     仅安装并注册服务，不启动（仅 live 模式有意义）
#     --with-sftpgo  钉版安装 SFTPGo 2.7.6 二进制（naslo-jlu5m；从钉
#                    digest 镜像 drakkan/sftpgo@sha256:1edd… 抽取，宿主
#                    需 docker）到 /usr/local/bin/sftpgo——SFTP/FTP 协议
#                    面的承载后端；单元 naslo-sftpgo.service 随安装注册
#                    （受管配置缺席时 inactive，首代际落盘后 start 即服务）
#     --ab-root      首装即采纳 A/B 版本布局（naslo-so9.2 部署腿）：四程序
#                    额外布入 /usr/local/lib/naslo/releases/<版本>/，current
#                    指针指 releases/<版本>（相对符号链接），服务启动路径改指
#                    /usr/local/lib/naslo/current/<name>——此后自升级
#                    只切指针。/usr/local/bin 副本保留（nas-recovery 手工
#                    入口与 uninstall 清理面不变；升级后该副本变旧，
#                    以 current 为准）
#   机器可判输出：成功 `== INSTALL OK ==`；失败 `== INSTALL FAILED: <原因> ==`
#
# 本脚本须在目标机以 root 运行（--dest 模式除外）。
set -euo pipefail

BIN_NAMES=(contentd nas-manager nas-helper nas-recovery)
UNIT_NAMES=(contentd nas-manager nas-helper nas-recovery naslo-smb naslo-sftpgo)
ENABLED_UNITS=(contentd nas-helper nas-manager)
# 开机使能但排除在安装就绪等待门之外的单元（naslo-b26o）：naslo-smb 的
# 启动被配置在场性条件门把守（Manager 首落盘前单元跳过 = SMB 诚实缺席），
# 安装就绪门只等常驻业务服务，不等一个「还没渲染配置就该缺席」的实例。
ENABLE_ONLY_UNITS=(naslo-smb naslo-sftpgo)
RESIDENT_SERVICES=(contentd nas-manager nas-helper)
# 仅注册不等待的 OpenRC/runit 服务（同 naslo-smb 理由：start_pre/run
# 脚本的配置在场性守卫把诚实缺席变成启动前拒绝/等待，不是就绪门该等的东西）。
REGISTER_ONLY_SERVICES=(naslo-smb naslo-sftpgo)
# 需要安装服务定义的完整清单（常驻 + 仅注册；systemd 侧 UNIT_NAMES 同义）。
INSTALL_SERVICES=(contentd nas-manager nas-helper naslo-smb naslo-sftpgo)
NASLO_USER=naslo
NASLO_MANAGER_USER=naslo-manager
CONTENT_DATA_DIR=/var/lib/naslo-content
MANAGER_DATA_DIR=/var/lib/naslo-manager
# root 属主 SMB 实例树（naslo-b26o/x3ko 部署拓扑裁决）：六目录/日志/受管
# 配置迁出 Manager 写面，树根组 naslo 只给 Manager 组读通道（0640 配置
# 读回做基线/L3 观察）；smbd 以 root 常驻（宿主服务管理域）。与
# internal/helper 的 DefaultSMBRoot、nas-manager 装配常量互钉（静态钉
# 测）；helper 的 -smb-config-root 安装时替换为本值。
SMB_ROOT_DIR=/var/lib/naslo-smb
# 旧布局的 SMB 配置根（Manager 数据目录内、Manager 属主——x3ko 的攻击
# 面形状）。升级迁移面：private/state 内容搬进 root 属主树，旧根摘除。
OLD_SMB_DIR=$MANAGER_DATA_DIR/smb
# 旧合一形态数据目录（naslo-mht4 升级迁移面;uninstall 侧保留/清理同款词形）
OLD_DATA_DIR=/var/lib/naslo
TOKEN_DIR=/etc/naslo
TOKEN_FILE=/etc/naslo/manager-token
# 回退产物目录（远程网络修改限时回退的脚本/结局标记）：必须逐字等于
# internal/helper 的 DefaultRollbackRoot（/var/lib/naslo-net-rollback，Go
# 常量与 shell 字面量的同值由 internal/helper 的部署模板静态测试钉住）。
# helper 的 file.write 受控写要求目录链真实存在（缺席层虽会受控创建，安装
# 态自洽仍归安装：root:naslo 0750，nas-manager 以组 naslo 读结局标记）。
# 布局裁决（naslo-2lq3）：根位于 root 属主祖先链下（/var/lib 为 root:root
# 0755），不进业务进程的服务状态目录——schedule 写门的祖先属主纪律
# （naslo-gd7h）拒绝业务 uid 属主祖先（ROOT_UNPROTECTED，每次 Schedule 必
# 拒），豁免被安全裁决排除（业务 uid 持状态目录属主可 rename 回退根换入
# 同 digest 攻击脚本，timer 以 root 执行 = root 提权面）。
ROLLBACK_DIR=/var/lib/naslo-net-rollback
# 旧布局回退根（naslo-2lq3 前部署形状，位于状态目录内）：升级迁移把其
# 产物搬进 ROLLBACK_DIR 并摘除旧根（见迁移段），不静默双读。
OLD_ROLLBACK_DIR=/var/lib/naslo/net-rollback
# /run/naslo 的 tmpfs 子目录由 nas-helper 的 init 专属启动定义创建；关停后
# 可由系统清理，uninstall.sh 另做兜底删除。
LISTEN_ADDR=127.0.0.1:8091 # contentd 明文面（与单元/代码缺省一致；仅裸 loopback）
MANAGER_LISTEN_ADDR=127.0.0.1:8092 # nas-manager 服务令牌面（仅裸 loopback）
HELPER_SOCKET=/run/naslo/helper.sock
AB_ROOT_DIR=/usr/local/lib/naslo # A/B 版本根（recovery upgrade 面缺省同值）
# 产品空间挂载根（naslo-bt4m 部署自足层）：与 internal/domain/storage 的
# DefaultSpacesMountRoot 及 helper 三族 init 单元的 -mount-root 围栏同值
# 同字面量。install.sh 预建并赋服务用户属主；<root>/<name> 叶子归创建链
# 的 mountpoint.ensure 腿（运行自足），根缺席时该腿 typed 拒绝。
SPACES_MOUNT_ROOT=/srv/spaces

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SYSTEMD_TPL_DIR="$SCRIPT_DIR/systemd"
OPENRC_TPL_DIR="$SCRIPT_DIR/openrc"
RUNIT_TPL_DIR="$SCRIPT_DIR/runit"

BIN_DIR=""
WITH_SFTPGO=0
# SFTPGo 钉版镜像（naslo-jlu5m；digest 与 tests/vm 竖切场景同源——VM
# 实跑已验证该 digest 的 2.7.6 抽件可用。宿主 docker 从钉 digest 抽取
# 二进制，不经任何未核验通道）。
SFTPGO_IMAGE="drakkan/sftpgo@sha256:1edd28d80de2a008863fbfc58c8ff7db47b1b410bae48d4e6076192337809b11"
SFTPGO_VERSION_WORD="2.7.6"
DEST=""
NO_START=0
AB_ROOT=0
INIT_KIND=""
RUNIT_RESTART_SERVICES=()

fail() { # fail <原因…> — 机器可判失败出口
  printf '== INSTALL FAILED: %s ==\n' "$*" >&2
  exit 1
}

info() { printf '[install] %s\n' "$*"; }

wait_for_runit_supervisor() {
  local service_link="$1" deadline=$((SECONDS + 20))
  while [ ! -p "$service_link/supervise/control" ]; do
    [ "$SECONDS" -lt "$deadline" ] \
      || fail "runit 监督器未就绪: $service_link/supervise/control 超时"
    sleep 1
  done
}

usage() {
  sed -n '2,81p' "$0" | sed 's/^# \{0,1\}//'
}

while [ $# -gt 0 ]; do
  case "$1" in
    --bin-dir) BIN_DIR="${2:?--bin-dir 需要目录参数}"; shift 2 ;;
    --dest) DEST="${2:?--dest 需要目录参数}"; shift 2 ;;
    --no-start) NO_START=1; shift ;;
    --ab-root) AB_ROOT=1; shift ;;
    --with-sftpgo) WITH_SFTPGO=1; shift ;;
    --init) INIT_KIND="${2:?--init 需要 systemd/openrc/runit}"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) fail "未知参数 $1（--help 看用法）" ;;
  esac
done

[ -n "$DEST" ] || DEST=""
if [ -n "$DEST" ]; then
  [ -d "$DEST" ] || fail "--dest 目录不存在: $DEST（先创建假根）"
fi
# 路径函数：p <绝对路径> → 假根模式加前缀
p() { printf '%s%s' "$DEST" "$1"; }

assert_managed_file_or_absent() {
  local file="$1" name="$2"
  if [ -e "$file" ] || [ -L "$file" ]; then
    [ ! -L "$file" ] && [ -f "$file" ] \
      && grep -Fxq "# naslo-managed-service: $name" "$file" \
      || fail "服务路径已被占用，不覆盖非 NAS 文件: $file"
  fi
}

assert_runit_link_or_absent() {
  local link="$1" target="$2"
  if [ -e "$link" ] || [ -L "$link" ]; then
    [ -L "$link" ] && [ "$(readlink "$link")" = "$target" ] \
      || fail "runit 服务路径已被占用，不覆盖非 NAS 链接: $link"
  fi
}

detect_init() {
  # 与 internal/helper/initsys.go 使用相同的运行时判词；安装不凭已安装
  # 的工具包猜测 init，避免 Debian 等宿主上多套管理工具共存时误分派。
  if [ -d /run/systemd/system ]; then
    printf systemd
  elif [ -d /run/openrc ]; then
    printf openrc
  elif [ -d /run/runit/runsvdir ]; then
    printf runit
  elif [ -r /proc/1/comm ]; then
    case "$(cat /proc/1/comm)" in
      openrc-init) printf openrc ;;
      runit|runit-init) printf runit ;;
      systemd) printf systemd ;;
      *) return 1 ;;
    esac
  else
    return 1
  fi
}

# remove_retired_nasd_service <init>：退役合一形态迁移面（naslo-mht4）。
# 节点从 nasd 单件形态升级时，退役单元仍在运行/enable——不摘除则旧 nasd
# 进程以 naslo 身份与新两进程形态并存（rogue 实例：旧二进制、旧数据目录、
# 8090 监听面），且 --purge-data 的 userdel 会被其占用。仅当服务定义被
# 证明是退役产品单元（systemd ExecStart 指向 /usr/local/bin/nasd；
# OpenRC/runit 带 naslo-managed-service 标记）才动——用户自建同名服务
# 不触碰。退役二进制的删除归 uninstall.sh 清理面，install 不删程序文件。
remove_retired_nasd_service() {
  local kind="$1"
  case "$kind" in
    systemd)
      if [ -f "$(p /etc/systemd/system/nasd.service)" ] \
          && grep -q '^ExecStart=/usr/local/bin/nasd' "$(p /etc/systemd/system/nasd.service)" 2>/dev/null; then
        if [ -z "$DEST" ]; then
          systemctl stop nasd.service 2>/dev/null || true
          systemctl disable nasd.service 2>/dev/null || true
        fi
        rm -f "$(p /etc/systemd/system/nasd.service)"
        [ -z "$DEST" ] && systemctl daemon-reload || true
        info "已摘除退役单元 nasd.service（naslo-mht4 两进程迁移；ExecStart 形状核对通过）"
      fi
      ;;
    openrc)
      local init_f="$(p /etc/init.d/nasd)"
      if [ -f "$init_f" ] && grep -Fxq "# naslo-managed-service: nasd" "$init_f"; then
        if [ -z "$DEST" ]; then
          rc-service nasd stop 2>/dev/null || true
          rc-update del nasd 2>/dev/null || true
        fi
        rm -f "$init_f" "$(p /etc/conf.d/nasd)"
        info "已摘除退役 OpenRC 服务 nasd（naslo-mht4 两进程迁移；managed 标记核对通过）"
      fi
      ;;
    runit)
      local sv_dir="$(p /etc/sv/nasd)"
      if [ -f "$sv_dir/run" ] && grep -Fxq "# naslo-managed-service: nasd" "$sv_dir/run"; then
        if [ -z "$DEST" ] && [ -L "/var/service/nasd" ]; then
          sv down /var/service/nasd 2>/dev/null || true
          rm -f /var/service/nasd
        fi
        rm -rf "$sv_dir"
        info "已摘除退役 runit 服务 nasd（naslo-mht4 两进程迁移；managed 标记核对通过）"
      fi
      ;;
  esac
}

case "$INIT_KIND" in
  "")
    if [ -z "$DEST" ]; then
      INIT_KIND="$(detect_init)" \
        || fail "无法识别正在运行的 init（仅支持 systemd、OpenRC、runit；不猜测默认值）"
    else
      INIT_KIND=systemd
    fi
    ;;
  systemd|openrc|runit)
    [ -n "$DEST" ] || fail "--init 只允许与 --dest 同用（真机 init 按运行时状态探测）"
    ;;
  *) fail "未知 init 类型 $INIT_KIND（支持 systemd/openrc/runit）" ;;
esac

# runit 将启用服务定义为软链入监督目录；一旦注册，runsv 会立即启动它。
# 因此它无法兑现 systemd/OpenRC 的“已注册但不启动”语义。
if [ -z "$DEST" ] && [ "$INIT_KIND" = runit ] && [ "$NO_START" -eq 1 ]; then
  fail "runit 注册即交给监督器启动；请省略 --no-start，或暂不运行安装脚本"
fi

# ---- 能力探测（缺依赖明确说明并拒绝，不静默降级） --------------------------
missing=()
if [ -z "$DEST" ]; then
  [ "$(id -u)" -eq 0 ] || fail "安装需 root（sudo ./install.sh）；打包/演练用 --dest"
  for c in id getent install sha256sum stat od; do
    command -v "$c" >/dev/null 2>&1 || missing+=("命令 $c")
  done
  case "$INIT_KIND" in
    systemd)
      for c in systemctl useradd groupadd; do
        command -v "$c" >/dev/null 2>&1 || missing+=("命令 $c")
      done
      ;;
    openrc)
      for c in rc-service rc-update openrc-run supervise-daemon; do
        command -v "$c" >/dev/null 2>&1 || missing+=("命令 $c")
      done
      ;;
    runit)
      for c in sv chpst ln readlink rm; do
        command -v "$c" >/dev/null 2>&1 || missing+=("命令 $c")
      done
      [ -d /var/service ] || missing+=("runit 服务目录 /var/service")
      ;;
  esac
  ACCOUNT_BACKEND=""
  if command -v useradd >/dev/null 2>&1 && command -v groupadd >/dev/null 2>&1; then
    ACCOUNT_BACKEND=shadow
  elif command -v busybox >/dev/null 2>&1; then
    bb_adduser_help="$(busybox adduser --help 2>&1 || true)"
    bb_addgroup_help="$(busybox addgroup --help 2>&1 || true)"
    if [[ "$bb_adduser_help" == *"-S"* && "$bb_adduser_help" == *"-D"* \
        && "$bb_adduser_help" == *"-H"* && "$bb_adduser_help" == *"-G"* \
        && "$bb_adduser_help" == *"-h"* && "$bb_adduser_help" == *"-s"* \
        && "$bb_addgroup_help" == *"-S"* ]]; then
      ACCOUNT_BACKEND=busybox
    else
      missing+=("BusyBox adduser/addgroup 支持 -S/-D/-H/-G/-h/-s")
    fi
  else
    missing+=("账户工具 useradd+groupadd 或 BusyBox adduser+addgroup")
  fi
  NOLOGIN_SHELL=""
  for cand in /usr/sbin/nologin /sbin/nologin; do
    [ -x "$cand" ] && NOLOGIN_SHELL="$cand" && break
  done
  [ -n "$NOLOGIN_SHELL" ] || missing+=("nologin（/usr/sbin/nologin 或 /sbin/nologin）")
  [ ${#missing[@]} -eq 0 ] || fail "宿主缺依赖: ${missing[*]}（补齐后重跑；本脚本不自动安装系统包）"
else
  for c in install sha256sum od; do
    command -v "$c" >/dev/null 2>&1 || missing+=("命令 $c")
  done
  [ ${#missing[@]} -eq 0 ] || fail "宿主缺依赖: ${missing[*]}"
fi

case "$INIT_KIND" in
  systemd)
    [ -f "$SYSTEMD_TPL_DIR/contentd.service" ] && [ -f "$SYSTEMD_TPL_DIR/nas-manager.service" ] \
      && [ -f "$SYSTEMD_TPL_DIR/nas-helper.service" ] && [ -f "$SYSTEMD_TPL_DIR/nas-recovery.service" ] \
      || fail "systemd 单元模板缺失: $SYSTEMD_TPL_DIR/*.service"
    ;;
  openrc)
    for name in "${RESIDENT_SERVICES[@]}"; do
      [ -f "$OPENRC_TPL_DIR/init.d/$name" ] && [ -f "$OPENRC_TPL_DIR/conf.d/$name" ] \
        || fail "OpenRC 模板缺失: $OPENRC_TPL_DIR/{init.d,conf.d}/$name"
    done
    ;;
  runit)
    for name in "${RESIDENT_SERVICES[@]}"; do
      [ -f "$RUNIT_TPL_DIR/$name/run" ] || fail "runit 模板缺失: $RUNIT_TPL_DIR/$name/run"
    done
    ;;
esac

# 新 init 格式只管理带有 NAS 标记的路径。目标同名但无法证明归 NAS 管理时
# 先拒绝，避免覆盖或卸载用户自己的服务。
case "$INIT_KIND" in
  openrc)
    for name in "${RESIDENT_SERVICES[@]}"; do
      assert_managed_file_or_absent "$(p "/etc/init.d/$name")" "$name"
      assert_managed_file_or_absent "$(p "/etc/conf.d/$name")" "$name"
    done
    ;;
  runit)
    for name in "${RESIDENT_SERVICES[@]}"; do
      service_dir="$(p "/etc/sv/$name")"
      if [ -e "$service_dir" ] || [ -L "$service_dir" ]; then
        [ -d "$service_dir" ] && [ ! -L "$service_dir" ] \
          || fail "runit 服务定义路径已被占用，不覆盖非目录: $service_dir"
        [ -f "$service_dir/run" ] \
          || fail "runit 服务定义目录已存在但不含 NAS 标记 run 脚本: $service_dir"
      fi
      assert_managed_file_or_absent "$service_dir/run" "$name"
      link="$(p "/var/service/$name")"
      assert_runit_link_or_absent "$link" "/etc/sv/$name"
      if [ -L "$link" ]; then
        RUNIT_RESTART_SERVICES+=("$name")
      fi
    done
    ;;
esac

# ---- 二进制来源核对（真实构建产物，不造假文件） ----------------------------
if [ -z "$BIN_DIR" ]; then
  BIN_DIR="$SCRIPT_DIR/../bin"
fi
for name in "${BIN_NAMES[@]}"; do
  b="$BIN_DIR/$name"
  [ -f "$b" ] || fail "二进制缺失: $b（先 go build ./cmd/... 或用 --bin-dir 指定）"
  [ -x "$b" ] || fail "二进制不可执行: $b"
done
ver="$("$BIN_DIR/contentd" version 2>/dev/null || echo 'version 不可用')"
info "二进制来源: $BIN_DIR（版本自报: $ver）"

# ---- SFTPGo 钉版安装（naslo-jlu5m；opt-in） --------------------------------
# 从钉 digest 镜像抽取二进制（与 tests/vm 竖切场景同一验证过的通道），
# 版本自报核验后装到 /usr/local/bin/sftpgo。单元 naslo-sftpgo.service 随
# 服务定义安装：受管配置缺席时 inactive（ConditionPathExists），首代际
# 落盘后 start 即服务。许可：SFTPGo AGPL-3.0，naslo 同 AGPL-3.0，聚合
# 合规（feature-provider-matrix 的打包评估以此收口）。
if [ "$WITH_SFTPGO" -eq 1 ]; then
  command -v docker >/dev/null 2>&1 \
    || fail "--with-sftpgo 需要 docker（从钉 digest 镜像抽取二进制）；目标机未装 docker"
  [ "$DEST" = "" ] || fail "--with-sftpgo 只支持 live 安装（--dest 假根模式不抽取外部二进制）"
  info "SFTPGo: 从钉 digest 镜像抽取（$SFTPGO_IMAGE）…"
  cid="$(docker create "$SFTPGO_IMAGE")" || fail "SFTPGo 镜像抽取失败（钉 digest 不可达？）"
  docker cp "$cid:/usr/local/bin/sftpgo" /usr/local/bin/sftpgo \
    || { docker rm "$cid" >/dev/null 2>&1 || true; fail "SFTPGo 二进制抽取失败"; }
  docker rm "$cid" >/dev/null 2>&1 || true
  chmod 0755 /usr/local/bin/sftpgo
  sftpgo_ver="$(/usr/local/bin/sftpgo --version 2>/dev/null || echo '不可用')"
  info "$sftpgo_ver"
  printf '%s\n' "$sftpgo_ver" | grep -q "$SFTPGO_VERSION_WORD" \
    || fail "SFTPGo 版本自报不含 $SFTPGO_VERSION_WORD（钉版漂移？）: $sftpgo_ver"
  info "已安装 /usr/local/bin/sftpgo (sha256=$(sha256sum /usr/local/bin/sftpgo | awk '{print $1}'))"
fi
# 版本号取自 contentd version 自报第二词（"contentd <version>"）；--ab-root
# 用它作 releases/<版本> 目录名，词形与 recovery 的 validReleaseName 同口径
# （受限字符集，路径安全）。
REL_VER="$(printf '%s\n' "$ver" | awk 'NR==1{print $2}')"
if [ "$AB_ROOT" -eq 1 ]; then
  printf '%s' "$REL_VER" | grep -Eq '^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$' \
    || fail "版本号不可作 release 名: $REL_VER（受限词形 [A-Za-z0-9._-]，禁点首）"
fi

# ---- 系统账号（live 模式；数字 uid 是 nas-helper -allow-uid 的真实入参） ----
# 两进程身份（架构 §1）：naslo = contentd（网络面，零特权动作）；naslo-manager
# = nas-manager（helper 的唯一授权调用方，主组 naslo——helper socket 0750
# root:naslo / 0660 root:naslo 的组可达性，三种 init 用同一形状表达）。
if [ -z "$DEST" ]; then
  if ! getent group "$NASLO_USER" >/dev/null; then
    if [ "$ACCOUNT_BACKEND" = shadow ]; then
      groupadd --system "$NASLO_USER"
    else
      busybox addgroup -S "$NASLO_USER"
    fi
    info "已创建系统组 $NASLO_USER"
  fi
  if ! getent passwd "$NASLO_USER" >/dev/null; then
    if [ "$ACCOUNT_BACKEND" = shadow ]; then
      useradd --system --gid "$NASLO_USER" --home-dir "$CONTENT_DATA_DIR" \
        --no-create-home --shell "$NOLOGIN_SHELL" "$NASLO_USER"
    else
      busybox adduser -S -D -H -h "$CONTENT_DATA_DIR" -G "$NASLO_USER" \
        -s "$NOLOGIN_SHELL" "$NASLO_USER"
    fi
    info "已创建系统用户 $NASLO_USER"
  fi
  getent passwd "$NASLO_USER" >/dev/null || fail "系统用户 $NASLO_USER 创建后不可见（写后必观察失败）"
  if ! getent passwd "$NASLO_MANAGER_USER" >/dev/null; then
    if [ "$ACCOUNT_BACKEND" = shadow ]; then
      useradd --system --gid "$NASLO_USER" --home-dir "$MANAGER_DATA_DIR" \
        --no-create-home --shell "$NOLOGIN_SHELL" "$NASLO_MANAGER_USER"
    else
      busybox adduser -S -D -H -h "$MANAGER_DATA_DIR" -G "$NASLO_USER" \
        -s "$NOLOGIN_SHELL" "$NASLO_MANAGER_USER"
    fi
    info "已创建系统用户 $NASLO_MANAGER_USER（主组 $NASLO_USER）"
  fi
  # 写后必观察：主组必须是 naslo（helper socket 组可达性的前提；三种 init
  # 同一形状）。已存在的账号若主组不符，如实拒绝——不猜测改动用户既有账号。
  manager_group="$(id -gn "$NASLO_MANAGER_USER")"
  [ "$manager_group" = "$NASLO_USER" ] \
    || fail "$NASLO_MANAGER_USER 主组观察值异常: $manager_group（期望 $NASLO_USER；helper socket 组可达性要求主组统一）"
  getent passwd "$NASLO_MANAGER_USER" >/dev/null || fail "系统用户 $NASLO_MANAGER_USER 创建后不可见（写后必观察失败）"
  HELPER_ALLOW_UID="$(id -u "$NASLO_MANAGER_USER")"
  info "contentd 运行身份: $NASLO_USER (uid=$(id -u "$NASLO_USER"))"
  info "nas-manager 运行身份: $NASLO_MANAGER_USER (uid=$HELPER_ALLOW_UID; helper -allow-uid)"
else
  HELPER_ALLOW_UID="${NASLO_HELPER_ALLOW_UID:-999}"
  info "假根模式: 跳过 useradd，-allow-uid 用 $HELPER_ALLOW_UID（NASLO_HELPER_ALLOW_UID 可覆盖）"
fi

# ---- 服务令牌（两进程身份契约；先于单元安装——单元引用该文件） --------------
# 首次安装铸造 64 hex 随机令牌（od + /dev/urandom，manager-split-supervisor
# 的进程内铸造同源）；重跑沿用已存在的令牌（不轮转：轮转让运行中旧进程与
# 重启后的进程失配，是升级面的显式动作，不在安装顺手做）。0600 root:root：
# systemd 以 PID1 身份读 EnvironmentFile，文件不进业务进程可写面；
# OpenRC/runit 由 conf.d/run 脚本以 root source 注入。
mint_token() {
  local tok
  tok="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
  [ "${#tok}" -eq 64 ] || fail "服务令牌铸造失败（长度 ${#tok}，期望 64 hex）"
  printf '%s' "$tok"
}
install -d -m 0755 "$(p "$TOKEN_DIR")"
if [ -f "$(p "$TOKEN_FILE")" ] && grep -Eq '^NASLO_MANAGER_TOKEN=[0-9a-f]{64}$' "$(p "$TOKEN_FILE")"; then
  info "服务令牌沿用既有值: $TOKEN_FILE（重跑不轮转）"
else
  tmp_token="$(p "$TOKEN_FILE.tmp")"
  printf 'NASLO_MANAGER_TOKEN=%s\n' "$(mint_token)" > "$tmp_token"
  # 假根模式：文件落假根（演练值也是真随机，不硬编码占位秘密）。
  chown 0:0 "$tmp_token" 2>/dev/null || true
  chmod 0600 "$tmp_token"
  mv -f "$tmp_token" "$(p "$TOKEN_FILE")"
  info "已铸造服务令牌: $TOKEN_FILE (0600 root:root; env NASLO_MANAGER_TOKEN)"
fi
[ "$(stat -c '%04a' "$(p "$TOKEN_FILE")")" = "0600" ] \
  || fail "$TOKEN_FILE 观察值异常（期望 0600）"

# ---- 目录（写后必观察） ----------------------------------------------------
install -d -m 0755 "$(p /usr/local/bin)"
# 旧合一数据目录迁移（naslo-mht4 两进程升级路径）：节点从 nasd 单件形态升
# 级时，内容控制库/身份凭据/首装向导状态都在 /var/lib/naslo——contentd 的
# 数据目录是 /var/lib/naslo-content，不迁移则旧世界被搁置（新目录首启铸造
# 新 bootstrap，旧身份/库失效）。仅在旧目录在场且新目录缺席时整体改名
# （属主不变：naslo:naslo 0700，contentd 的布局常量与旧装配逐字同源，
# internal/assembly/identity.go）；新目录已在场 = 已迁移/全新安装，不动。
# 管理面不随迁：manager.db 两进程起为新建（§1.1「Manager 恢复启动后重新
# 发现并关联已有资源」），旧库里的管理域数据按缺席如实重建。
if [ -z "$DEST" ]; then
  if [ -d "$OLD_DATA_DIR" ] && [ ! -e "$CONTENT_DATA_DIR" ]; then
    [ ! -L "$OLD_DATA_DIR" ] || fail "$OLD_DATA_DIR 是符号链接（旧布局形状异常,不猜测处理）"
    mv -f "$OLD_DATA_DIR" "$CONTENT_DATA_DIR" \
      || fail "旧数据目录迁移失败: $OLD_DATA_DIR → $CONTENT_DATA_DIR"
    mode_owner="$(stat -c '%04a %U:%G' "$CONTENT_DATA_DIR")"
    [ "$mode_owner" = "0700 $NASLO_USER:$NASLO_USER" ] \
      || fail "迁移后 $CONTENT_DATA_DIR 观察值异常: $mode_owner（期望 0700 $NASLO_USER:$NASLO_USER）"
    info "已迁移旧合一数据目录: $OLD_DATA_DIR → $CONTENT_DATA_DIR（内容控制库/身份/向导状态随迁,属主不变）"
    info "管理面状态不随迁: nas-manager 以新库起（§1.1 重新发现语义）"
  fi
fi
if [ -z "$DEST" ]; then
  install -d -m 0700 -o "$NASLO_USER" -g "$NASLO_USER" "$(p "$CONTENT_DATA_DIR")"
  mode_owner="$(stat -c '%04a %U:%G' "$(p "$CONTENT_DATA_DIR")")"
  [ "$mode_owner" = "0700 $NASLO_USER:$NASLO_USER" ] \
    || fail "$CONTENT_DATA_DIR 观察值异常: $mode_owner（期望 0700 $NASLO_USER:$NASLO_USER）"
  info "contentd 数据目录就绪: $CONTENT_DATA_DIR ($mode_owner)"
else
  install -d -m 0700 "$(p "$CONTENT_DATA_DIR")"
  info "contentd 数据目录就绪（假根，不 chown）: $(p "$CONTENT_DATA_DIR") ($(stat -c '%a' "$(p "$CONTENT_DATA_DIR")"))"
fi
if [ -z "$DEST" ]; then
  install -d -m 0700 -o "$NASLO_MANAGER_USER" -g "$NASLO_USER" "$(p "$MANAGER_DATA_DIR")"
  mgr_mode_owner="$(stat -c '%04a %U:%G' "$(p "$MANAGER_DATA_DIR")")"
  [ "$mgr_mode_owner" = "0700 $NASLO_MANAGER_USER:$NASLO_USER" ] \
    || fail "$MANAGER_DATA_DIR 观察值异常: $mgr_mode_owner（期望 0700 $NASLO_MANAGER_USER:$NASLO_USER）"
  info "nas-manager 数据目录就绪: $MANAGER_DATA_DIR ($mgr_mode_owner)"
else
  install -d -m 0700 "$(p "$MANAGER_DATA_DIR")"
  info "nas-manager 数据目录就绪（假根，不 chown）: $(p "$MANAGER_DATA_DIR") ($(stat -c '%a' "$(p "$MANAGER_DATA_DIR")"))"
fi
# ── 空间挂载根（naslo-bt4m：部署自足层）─────────────────────────────────
# 产品空间挂载根预建并赋服务用户属主：contentd（User=naslo）对挂载后的
# 空间可寻址，创建链的 mountpoint.ensure 腿能在根下建 <root>/<name> 叶子
# （运行自足层；根缺席 = 该腿 MOUNTPOINT_PARENT_ABSENT typed 拒绝，不代
# 建根）。0755：遍历/读下界、非组写/非他者写（helper 父目录链纪律同界）。
# 空间是用户数据面——本目录不被任何卸载/升级流程删除，重跑幂等沿用。
if [ -z "$DEST" ]; then
  install -d -m 0755 -o "$NASLO_USER" -g "$NASLO_USER" "$(p "$SPACES_MOUNT_ROOT")"
  spaces_mode_owner="$(stat -c '%04a %U:%G' "$(p "$SPACES_MOUNT_ROOT")")"
  [ "$spaces_mode_owner" = "0755 $NASLO_USER:$NASLO_USER" ] \
    || fail "$SPACES_MOUNT_ROOT 观察值异常: $spaces_mode_owner（期望 0755 $NASLO_USER:$NASLO_USER）"
  info "空间挂载根就绪: $SPACES_MOUNT_ROOT ($spaces_mode_owner)"
else
  install -d -m 0755 "$(p "$SPACES_MOUNT_ROOT")"
  info "空间挂载根就绪（假根，不 chown）: $(p "$SPACES_MOUNT_ROOT") ($(stat -c '%04a' "$(p "$SPACES_MOUNT_ROOT")"))"
fi
# ── SMB 实例树（naslo-b26o/x3ko 部署拓扑裁决：root 属主树）─────────────
# root 属主树必须在服务启动前创建：helper 启动期按 config root 登记
# smb.state.init/smb.config.* 动作族（root 缺席 = 整族不注册，诚实缺席），
# Manager 首落盘与 smbd 单元也都以它在场为前提。
#   $SMB_ROOT_DIR            0750 root:naslo（组 naslo = Manager 组读通道：
#                            0640 配置读回做基线/L3 观察；组无写位）
#   $SMB_ROOT_DIR/state/<六> 0700 root:root（x3ko 关闭面：业务 uid 零
#                            属主、零遍历）
#   $SMB_ROOT_DIR/log        0700 root:root（smbd -l 日志基目录）
smb_create_tree() { # smb_create_tree — 建树；live 带属主，假根只建目录
  if [ -z "$DEST" ]; then
    install -d -m 0750 -o root -g "$NASLO_USER" "$(p "$SMB_ROOT_DIR")"
    install -d -m 0700 -o root -g root "$(p "$SMB_ROOT_DIR/state")"
    for sub in lock state cache pid private ncalrpc; do
      install -d -m 0700 -o root -g root "$(p "$SMB_ROOT_DIR/state/$sub")"
    done
    install -d -m 0700 -o root -g root "$(p "$SMB_ROOT_DIR/log")"
    smb_dir_fact="$(stat -c '%04a %U:%G' "$(p "$SMB_ROOT_DIR")")"
    [ "$smb_dir_fact" = "0750 root:$NASLO_USER" ] \
      || fail "$SMB_ROOT_DIR 观察值异常: $smb_dir_fact（期望 0750 root:$NASLO_USER）"
    state_dir_fact="$(stat -c '%04a %U:%G' "$(p "$SMB_ROOT_DIR/state/private")")"
    [ "$state_dir_fact" = "0700 root:root" ] \
      || fail "$SMB_ROOT_DIR/state/private 观察值异常: $state_dir_fact（期望 0700 root:root）"
  else
    install -d -m 0750 "$(p "$SMB_ROOT_DIR")"
    install -d -m 0700 "$(p "$SMB_ROOT_DIR/state")"
    for sub in lock state cache pid private ncalrpc; do
      install -d -m 0700 "$(p "$SMB_ROOT_DIR/state/$sub")"
    done
    install -d -m 0700 "$(p "$SMB_ROOT_DIR/log")"
  fi
  info "SMB 实例树就绪: $SMB_ROOT_DIR (root:$NASLO_USER 0750 + state/{lock,state,cache,pid,private,ncalrpc} 0700 root:root + log)"
}
smb_create_tree

# ── 旧 SMB 树迁移（naslo-b26o/x3ko：六目录迁出 Manager 写面）─────────────
# 旧布局的受控树在 Manager 数据目录内、Manager 属主（x3ko 的攻击面形
# 状）：private/passdb.tdb 等条目可被业务 uid 换成指外符号链接。迁移
# 内容 = private/（passdb/账号凭据库——连续性必需）+ state/（idmap/
# brlock 等运行时 tdb——小且安全）；lock/cache/pid/ncalrpc 是纯运行时
# 形状，不迁（新树由 smbd 重建）。smb.conf 不迁：Manager 的首次 Apply
# 按当前事实重渲染全量片段（新路径 pin 进渲染基线）。
#
# 顺序纪律（先停后搬、逐字节校验、失败即停）：旧 smbd 是 Manager 以
# 进程内 daemon 类拉起的实例（同 uid 无独立单元）——按受管配置的 argv
# 精确寻址停止（只停 NAS 托管实例，不碰发行版 smbd.service）；停止后
# 逐文件 sha256 校验搬运；校验失败 = 旧世界原样保留、安装带原因中止；
# 全部校验通过才摘除旧根。零竞窗：符号链接常驻即生效的攻击面随旧根
# 摘除消失。
if [ -e "$(p "$OLD_SMB_DIR")" ] || [ -L "$(p "$OLD_SMB_DIR")" ]; then
  [ ! -L "$(p "$OLD_SMB_DIR")" ] && [ -d "$(p "$OLD_SMB_DIR")" ] \
    || fail "$OLD_SMB_DIR 存在但不是目录（旧布局形状异常,不猜测处理）"
  if [ -z "$DEST" ]; then
    # 停止全部写入面（用户裁决:迁移 live TDB 前先停写,防混合状态）:
    # ① 旧布局的进程内 smbd（Manager 拉起的实例,按受管配置 argv 精确
    #    寻址）;② 新树上的 naslo-smb 单元（重跑/半迁移态下可能仍在跑,
    #    其 smbd 正写新树 TDB——不停则 copy 与运行写并发,混合状态）。
    # 两者都停后再搬迁;单元的重启归安装尾部（配置在场时）。
    systemctl stop naslo-smb.service 2>/dev/null || true
  fi
  if [ -z "$DEST" ]; then
    # 旧实例是 Manager 进程内拉起的 smbd（旧 argv：--configfile=<旧根>/
    # smb.conf）；精确寻址，只停这一个。发行版 smbd（/etc/samba 配置）
    # 不在寻址面内。
    if pgrep -f -- "--configfile=$OLD_SMB_DIR/smb.conf" >/dev/null 2>&1; then
      pkill -f -- "--configfile=$OLD_SMB_DIR/smb.conf" 2>/dev/null || true
      # 停止证明 = 进程不再在场（枚举才是证据，pkill 的退出码不是）。
      smb_pid_deadline=$((SECONDS + 10))
      while pgrep -f -- "--configfile=$OLD_SMB_DIR/smb.conf" >/dev/null 2>&1; do
        [ "$SECONDS" -lt "$smb_pid_deadline" ] \
          || fail "旧 SMB 实例未能在时限内停止: --configfile=$OLD_SMB_DIR/smb.conf"
        sleep 1
      done
      info "旧 SMB 实例已停止（按受管配置 argv 精确寻址）"
    fi
  fi
  for sub in private state; do
    old_sub="$(p "$OLD_SMB_DIR/state/$sub")"
    new_sub="$(p "$SMB_ROOT_DIR/state/$sub")"
    [ -d "$old_sub" ] || continue
    if [ -z "$DEST" ]; then
      cp -a "$old_sub/." "$new_sub/" || fail "旧 SMB $sub 搬迁失败: $old_sub → $new_sub"
      chown -R root:root "$new_sub"
      chmod 0700 "$new_sub"
      find "$new_sub" -mindepth 1 -type f -exec chmod 0600 {} +
    else
      cp -a "$old_sub/." "$new_sub/" || fail "旧 SMB $sub 搬迁失败: $old_sub → $new_sub"
    fi
    # 写后必观察：逐旧文件 sha256 校验（每个被迁文件在目标处逐字节一
    # 致才算搬成）。语义刻意不是全目录比对：目标树可能有 smbd 自行创建
    # 的状态文件（新树先于迁移投入过运行的升级序），迁移只对「搬过的
    # 文件」负责。
    while IFS= read -r rel; do
      [ -n "$rel" ] || continue
      old_hash="$(sha256sum "$old_sub/$rel" | awk '{print $1}')"
      new_hash="$(sha256sum "$new_sub/$rel" 2>/dev/null | awk '{print $1}')"
      [ "$old_hash" = "$new_hash" ] \
        || fail "旧 SMB $sub 搬运校验失败（$rel 内容不一致）: $old_sub → $new_sub"
    done < <(cd "$old_sub" && find . -type f | sort)
  done
  rm -rf "$(p "$OLD_SMB_DIR")" \
    || fail "旧 SMB 根摘除失败: $OLD_SMB_DIR（搬运已校验通过;摘除失败需人工核查）"
  info "旧 SMB 树已迁移并摘除: $OLD_SMB_DIR → $SMB_ROOT_DIR/state/{private,state}（逐文件 sha256 校验通过）"
fi
# 回退产物目录（naslo-t55k；= helper.DefaultRollbackRoot）：0750 root:naslo
# ——组 naslo 可读（结局标记/脚本的本机诊断读面；nas-manager 以组 naslo
# 达成），组/他者不可写（helper gateWritePath 的目录链保护同款约束）。
if [ -z "$DEST" ]; then
  install -d -m 0750 -o root -g "$NASLO_USER" "$(p "$ROLLBACK_DIR")"
  rb_mode_owner="$(stat -c '%04a %U:%G' "$(p "$ROLLBACK_DIR")")"
  [ "$rb_mode_owner" = "0750 root:$NASLO_USER" ] \
    || fail "$ROLLBACK_DIR 观察值异常: $rb_mode_owner（期望 0750 root:$NASLO_USER）"
  info "回退产物目录就绪: $ROLLBACK_DIR ($rb_mode_owner)"
else
  install -d -m 0750 "$(p "$ROLLBACK_DIR")"
  info "回退产物目录就绪（假根，不 chown）: $(p "$ROLLBACK_DIR") ($(stat -c '%04a' "$(p "$ROLLBACK_DIR")"))"
fi
# 旧布局迁移（naslo-2lq3；幂等可重入）：旧回退根存在时搬迁其产物并摘除
# 旧根。搬 *.sh（历史脚本,无 timer 指向新根即无执行面）与 *.outcome（
# 结局标记——搬入新根后,nas-manager 的 pending 对账在新根读回真实结局,
# 而不是把已发生的回退误结算成 unknown）。旧根必须摘除,不保留:保留 = 业
# 务 uid 持其父目录（旧合一状态目录）属主仍可换入脚本,而升级前登记的
# pending timer 以 root 执行旧路径脚本,等于留着本票收闭的提权面。不静默
# 双读:新登记只落新根,旧根摘除后不再有可执行面。
# 诚实迁移的已知边界:升级前登记、ExecStart 钉旧路径的 pending timer 到
# 期将执行缺席（systemd 服务失败,零网络效应）;域的惰性对账按「定时器不
# 在 pending 且无结局标记」如实结算 unknown（与重启丢 transient 单元同
# 形）,不伪装成功。安装面不重登记这些 timer:旧根在旧状态目录内,其脚本
# 字节升级前不可信,重登记等于延续收闭中的面。
if [ -e "$(p "$OLD_ROLLBACK_DIR")" ] || [ -L "$(p "$OLD_ROLLBACK_DIR")" ]; then
  [ ! -L "$(p "$OLD_ROLLBACK_DIR")" ] && [ -d "$(p "$OLD_ROLLBACK_DIR")" ] \
    || fail "$OLD_ROLLBACK_DIR 存在但不是目录（旧布局形状异常,不猜测处理）"
  for rb_artifact in "$(p "$OLD_ROLLBACK_DIR")"/*.sh "$(p "$OLD_ROLLBACK_DIR")"/*.outcome; do
    [ -e "$rb_artifact" ] || continue
    mv -f "$rb_artifact" "$(p "$ROLLBACK_DIR")/" \
      || fail "旧回退产物搬迁失败: $rb_artifact → $ROLLBACK_DIR"
  done
  rmdir "$(p "$OLD_ROLLBACK_DIR")" \
    || fail "$OLD_ROLLBACK_DIR 产物搬迁后仍非空（存在迁移词形外的内容,不静默删除;人工核查后重跑）"
  info "旧布局回退根已迁移: $OLD_ROLLBACK_DIR → $ROLLBACK_DIR（产物随迁,旧根已摘除）"
fi
# 指旧路径的 pending 回退定时器提示（仅真机 systemd;非致命,如实告知）。
if [ -z "$DEST" ] && [ "$INIT_KIND" = systemd ]; then
  pend_timers="$(systemctl list-timers 'naslo-net-rollback-*' --all --no-legend 2>/dev/null | wc -l || true)"
  if [ "${pend_timers:-0}" -gt 0 ]; then
    info "警告: $pend_timers 个限时回退定时器在册;其脚本路径属旧布局（已迁移摘除）,到期执行将缺席——请从 Web 未决回退面核查状态"
  fi
fi

# ---- 四程序部署 ------------------------------------------------------------
for name in "${BIN_NAMES[@]}"; do
  install -m 0755 "$BIN_DIR/$name" "$(p "/usr/local/bin/$name")"
  [ -x "$(p "/usr/local/bin/$name")" ] || fail "安装后不可执行: $(p "/usr/local/bin/$name")"
  info "已安装 $(p "/usr/local/bin/$name") (sha256=$(sha256sum "$BIN_DIR/$name" | awk '{print $1}'))"
done

# ---- A/B 版本布局采纳（--ab-root；naslo-so9.2 部署腿） ----------------------
# 布局与 recovery upgrade 面同一形状：<root>/releases/<版本>/四程序 +
# current → releases/<版本>（相对符号链接）。写后必观察：版本目录可执行、
# readlink 回读与期望一致。
if [ "$AB_ROOT" -eq 1 ]; then
  rel_dir="$(p "$AB_ROOT_DIR/releases/$REL_VER")"
  install -d -m 0755 "$(p "$AB_ROOT_DIR/releases")"
  install -d -m 0755 "$rel_dir"
  for name in "${BIN_NAMES[@]}"; do
    install -m 0755 "$BIN_DIR/$name" "$rel_dir/$name"
    [ -x "$rel_dir/$name" ] || fail "版本目录安装后不可执行: $rel_dir/$name"
    info "已布入版本目录 $rel_dir/$name (sha256=$(sha256sum "$rel_dir/$name" | awk '{print $1}'))"
  done
  ln -sfn "releases/$REL_VER" "$(p "$AB_ROOT_DIR/current")"
  got="$(readlink "$(p "$AB_ROOT_DIR/current")")"
  [ "$got" = "releases/$REL_VER" ] \
    || fail "current 指针观察值异常: $got（期望 releases/$REL_VER）"
  info "已采纳 A/B 布局: $(p "$AB_ROOT_DIR/current") -> releases/$REL_VER"
fi

# ---- init 专属服务定义（helper 替换授权 uid 与 SMB 配置根；recovery 保持
# ---- 按需 CLI） ------------------------------------------------------------
case "$INIT_KIND" in
  systemd)
    install -d -m 0755 "$(p /etc/systemd/system)"
    for name in "${UNIT_NAMES[@]}"; do
      dst="$(p "/etc/systemd/system/$name.service")"
      if [ "$name" = nas-helper ]; then
        sed -e "s|@NAS_HELPER_ALLOW_UID@|$HELPER_ALLOW_UID|g" \
          -e "s|@NASLO_SMB_CONFIG_ROOT@|$SMB_ROOT_DIR|g" \
          "$SYSTEMD_TPL_DIR/nas-helper.service" > "$dst"
      else
        install -m 0644 "$SYSTEMD_TPL_DIR/$name.service" "$dst"
      fi
      if [ "$AB_ROOT" -eq 1 ] && grep -qE "^ExecStart=/usr/local/bin/$name( .*)?$" "$dst"; then
        # 四单元 ExecStart 一并改指 current/<name>（升级只切指针；recovery
        # upgrade 面切换后 daemon-reload+restart 即运行新版本）。
        # 仅 A/B 托管产物适用：naslo-smb 的 ExecStart 是系统 smbd
        # （/usr/sbin/smbd，naslo-b26o），不随版本指针切换，无改写可做
        # （upgrade-vertical v7 轮实证：无条件改写+校验使 --ab-root 在
        # 含 smb 单元的节点必炸）。
        sed -i -E "s|^ExecStart=/usr/local/bin/$name( .*)?$|ExecStart=$AB_ROOT_DIR/current/$name\\1|" "$dst"
        grep -q "^ExecStart=$AB_ROOT_DIR/current/$name" "$dst" \
          || fail "ExecStart 未指到 A/B current: $dst"
      fi
      chmod 0644 "$dst"
      grep -q '^ExecStart=' "$dst" || fail "单元缺 ExecStart: $dst"
      if grep -q '@NAS_HELPER_ALLOW_UID@\|@NASLO_SMB_CONFIG_ROOT@' "$dst"; then
        fail "单元占位符未替换: $dst"
      fi
      info "已安装 systemd 单元 $dst"
    done
    ;;
  openrc)
    install -d -m 0755 "$(p /etc/init.d)" "$(p /etc/conf.d)"
    for name in "${INSTALL_SERVICES[@]}"; do
      init_dst="$(p "/etc/init.d/$name")"
      conf_dst="$(p "/etc/conf.d/$name")"
      service_bin="/usr/local/bin/$name"
      [ "$AB_ROOT" -eq 0 ] || service_bin="$AB_ROOT_DIR/current/$name"
      install -m 0755 "$OPENRC_TPL_DIR/init.d/$name" "$init_dst"
      case "$name" in
        nas-helper)
          sed -e "s|@NAS_HELPER_ALLOW_UID@|$HELPER_ALLOW_UID|g" \
            -e "s|@NASLO_SMB_CONFIG_ROOT@|$SMB_ROOT_DIR|g" \
            -e "s|@NAS_HELPER_BIN@|$service_bin|g" \
            "$OPENRC_TPL_DIR/conf.d/$name" > "$conf_dst"
          ;;
        contentd)
          sed -e "s|@CONTENTD_BIN@|$service_bin|g" \
            "$OPENRC_TPL_DIR/conf.d/$name" > "$conf_dst"
          ;;
        nas-manager)
          sed -e "s|@NAS_MANAGER_BIN@|$service_bin|g" \
            "$OPENRC_TPL_DIR/conf.d/$name" > "$conf_dst"
          ;;
        naslo-smb)
          # 路径字面量全部钉死（部署词形），无占位符可替换。
          install -m 0644 "$OPENRC_TPL_DIR/conf.d/$name" "$conf_dst"
          ;;
      esac
      chmod 0644 "$conf_dst"
      [ -x "$init_dst" ] || fail "OpenRC init 脚本安装后不可执行: $init_dst"
      grep -q '^command=' "$init_dst" || fail "OpenRC init 脚本缺 command: $init_dst"
      if grep -q '@[^@]*@' "$conf_dst"; then
        fail "OpenRC 配置占位符未替换: $conf_dst"
      fi
      info "已安装 OpenRC 服务 $name ($init_dst, $conf_dst)"
    done
    ;;
  runit)
    for name in "${INSTALL_SERVICES[@]}"; do
      # 模板缺席=该 init 方言无此服务定义(runit 树只有核心三单元,
      # naslo-smb 是 systemd/OpenRC 专属——naslo-b26o 加名后此处必炸,
      # install-non-systemd runit 腿实证)。诚实跳过,不静默假装注册。
      [ -f "$RUNIT_TPL_DIR/$name/run" ] \
        || { info "runit 无 $name 服务定义,跳过注册(该 init 方言不提供)"; continue; }
      service_dir="$(p "/etc/sv/$name")"
      install -d -m 0755 "$service_dir"
      run_dst="$service_dir/run"
      service_bin="/usr/local/bin/$name"
      [ "$AB_ROOT" -eq 0 ] || service_bin="$AB_ROOT_DIR/current/$name"
      if [ "$name" = nas-helper ]; then
        sed -e "s|@NAS_HELPER_ALLOW_UID@|$HELPER_ALLOW_UID|g" \
          -e "s|@NASLO_SMB_CONFIG_ROOT@|$SMB_ROOT_DIR|g" \
          -e "s|@NAS_HELPER_BIN@|$service_bin|g" \
          "$RUNIT_TPL_DIR/$name/run" > "$run_dst"
        chmod 0755 "$run_dst"
      else
        sed "s|@CONTENTD_BIN@|$service_bin|g; s|@NAS_MANAGER_BIN@|$service_bin|g" \
          "$RUNIT_TPL_DIR/$name/run" > "$run_dst"
        chmod 0755 "$run_dst"
      fi
      [ -x "$run_dst" ] || fail "runit run 脚本安装后不可执行: $run_dst"
      grep -q '^exec ' "$run_dst" || fail "runit run 脚本缺 exec: $run_dst"
      if grep -q '@[^@]*@' "$run_dst"; then
        fail "runit 脚本占位符未替换: $run_dst"
      fi
      info "已安装 runit 服务定义 $run_dst"
    done
    if [ -n "$DEST" ]; then
      install -d -m 0755 "$(p /var/service)"
      for name in "${RESIDENT_SERVICES[@]}"; do
        link="$(p "/var/service/$name")"
        ln -sfn "/etc/sv/$name" "$link"
        [ -L "$link" ] && [ "$(readlink "$link")" = "/etc/sv/$name" ] \
          || fail "runit 服务链接读回异常: $link"
      done
    fi
    ;;
esac

# ---- 服务注册与首启（仅 live 模式；假根模式到此为止） -----------------------
remove_retired_nasd_service "$INIT_KIND"
if [ -z "$DEST" ]; then
  case "$INIT_KIND" in
    systemd)
      systemctl daemon-reload
      systemctl enable "${ENABLED_UNITS[@]/%/.service}" >/dev/null
      for u in "${ENABLED_UNITS[@]}"; do
        state="$(systemctl is-enabled "$u.service" 2>&1)" \
          || fail "enable 后观察异常: $u.service → $state"
        info "已 enable: $u.service ($state)"
      done
      # 开机使能但不进就绪等待门的单元（naslo-smb）：启动被配置在场性条
      # 件门把守——Manager 首落盘前单元跳过 = SMB 诚实缺席，不是部署失
      # 败；就绪门只等常驻业务服务。
      if [ "${#ENABLE_ONLY_UNITS[@]}" -gt 0 ]; then
        systemctl enable "${ENABLE_ONLY_UNITS[@]/%/.service}" >/dev/null
        for u in "${ENABLE_ONLY_UNITS[@]}"; do
          state="$(systemctl is-enabled "$u.service" 2>&1)" \
            || fail "enable 后观察异常: $u.service → $state"
          info "已 enable（条件启动，不进就绪等待门）: $u.service ($state)"
        done
      fi
      state="$(systemctl is-enabled nas-recovery.service 2>/dev/null || true)"
      [ "$state" = "static" ] \
        || fail "nas-recovery.service 应为 static（实际: ${state:-未知}；单元文件被改动？）"
      ;;
    openrc)
      for svc in "${RESIDENT_SERVICES[@]}" "${REGISTER_ONLY_SERVICES[@]}"; do
        rc-update add "$svc" default
      done
      runlevels="$(rc-update show default 2>&1)" \
        || fail "OpenRC 注册后观察失败: rc-update show default"
      for svc in "${RESIDENT_SERVICES[@]}"; do
        printf '%s\n' "$runlevels" | grep -qw "$svc" \
          || fail "OpenRC 注册后未读回 default runlevel: $svc"
        info "已注册 OpenRC 服务: $svc (default runlevel)"
      done
      # 仅注册服务（naslo-smb）：注册读回，但不进就绪等待门（配置在场性
      # 守卫把「未渲染」变成启动前拒绝——诚实缺席）。
      for svc in "${REGISTER_ONLY_SERVICES[@]}"; do
        printf '%s\n' "$runlevels" | grep -qw "$svc" \
          || fail "OpenRC 注册后未读回 default runlevel: $svc"
        info "已注册 OpenRC 服务（配置在场性守卫，不进就绪等待门）: $svc (default runlevel)"
      done
      ;;
    runit)
      for svc in "${RESIDENT_SERVICES[@]}" "${REGISTER_ONLY_SERVICES[@]}"; do
        link="/var/service/$svc"
        ln -sfn "/etc/sv/$svc" "$link"
        [ -L "$link" ] && [ "$(readlink "$link")" = "/etc/sv/$svc" ] \
          || fail "runit 注册后链接读回异常: $link"
        info "已注册 runit 服务: $link -> /etc/sv/$svc"
      done
      ;;
  esac

  if [ "$NO_START" -eq 1 ]; then
    case "$INIT_KIND" in
      systemd) info "--no-start: 未启动服务；手动 systemctl start contentd.service nas-helper.service nas-manager.service" ;;
      openrc) info "--no-start: 未启动服务；手动 rc-service nas-helper start && rc-service contentd start && rc-service nas-manager start" ;;
    esac
  else
    case "$INIT_KIND" in
      # 启动序：helper 先行（contentd 的 PARTIAL 降级窗最短）；contentd 次
      # 之；nas-manager 最后（与 contentd 无依赖，序取「先内容面后管理面」
      # 的可观察顺序，语义上三单元相互独立）。
      systemd)
        # 升级态:迁移后新树已有受管配置——重启单元让 smbd 带迁入数据
        # 恢复服务（新鲜安装无配置,单元保持条件缺席,由 Manager 首次
        # Apply 收敛拉起,纪律不变）。
        if [ -f "$(p "$SMB_ROOT_DIR/smb.conf")" ]; then
          systemctl restart nas-helper.service contentd.service nas-manager.service naslo-smb.service
        else
          systemctl restart nas-helper.service contentd.service nas-manager.service
        fi
        ;;
      openrc)
        rc-service nas-helper restart
        rc-service contentd restart
        rc-service nas-manager restart
        ;;
      runit)
        # A new runit link auto-starts. Restart only services registered before
        # this install began; restarting a fresh contentd can interrupt DB bootstrap.
        for u in "${RUNIT_RESTART_SERVICES[@]}"; do
          link="/var/service/$u"
          wait_for_runit_supervisor "$link"
          sv restart "$link"
        done
        ;;
    esac
    # 写后必观察：服务状态、helper socket 落盘、contentd/nas-manager
    # /healthz 200（各自独立进程，逐个观察；§1.1 无跨单元依赖，不互相
    # 充当就绪证据）。
    deadline=$((SECONDS + 20))
    while :; do
      ok=1
      case "$INIT_KIND" in
        systemd)
          for u in "${ENABLED_UNITS[@]}"; do
            systemctl is-active --quiet "$u.service" || ok=0
          done
          ;;
        openrc)
          for u in "${RESIDENT_SERVICES[@]}"; do
            rc-service "$u" status >/dev/null 2>&1 || ok=0
          done
          ;;
        runit)
          for u in "${RESIDENT_SERVICES[@]}"; do
            sv status "/var/service/$u" >/dev/null 2>&1 || ok=0
          done
          ;;
      esac
      [ -S "$HELPER_SOCKET" ] || ok=0
      [ "$ok" -eq 1 ] && break
      [ "$SECONDS" -lt "$deadline" ] \
        || fail "服务未就绪: $INIT_KIND active/$(test -S "$HELPER_SOCKET" && echo socket || echo no-socket) 超时"
      sleep 1
    done
    info "服务就绪: $INIT_KIND (${RESIDENT_SERVICES[*]})"
    info "helper socket 就绪: $HELPER_SOCKET"

    probe_healthz() { # probe_healthz <host:port> — /healthz 200 判定（裸 /dev/tcp，无 curl 依赖）
      local host="${1%:*}" port="${1##*:}" hz=""
      while [ "$SECONDS" -lt "$deadline" ]; do
        hz="$(exec 3<>"/dev/tcp/$host/$port" && printf 'GET /healthz HTTP/1.0\r\n\r\n' >&3 && head -1 <&3 || true)"
        [[ "$hz" == *200* ]] && return 0
        sleep 1
      done
      printf 'GET /healthz @ %s 最后响应: %s\n' "$1" "${hz:-无}" >&2
      return 1
    }
    probe_healthz "$LISTEN_ADDR" || fail "contentd /healthz 未返回 200（$LISTEN_ADDR）"
    info "存活探针: GET http://$LISTEN_ADDR/healthz → 200 (contentd)"
    probe_healthz "$MANAGER_LISTEN_ADDR" || fail "nas-manager /healthz 未返回 200（$MANAGER_LISTEN_ADDR）"
    info "存活探针: GET http://$MANAGER_LISTEN_ADDR/healthz → 200 (nas-manager)"

    printf '\n'
    info "初始化入口（首装向导，架构 §13）: bootstrap token 在 $CONTENT_DATA_DIR/principals.json"
    info "  读取: sudo cat $CONTENT_DATA_DIR/principals.json —— 带外发放，不进日志"
  fi
else
  info "假根模式: 已写入 $INIT_KIND 服务定义；跳过 init manager 的 enable/start"
fi

printf '\n== INSTALL OK ==\n'
