#!/usr/bin/env bash
# uninstall.sh — naslo 卸载脚本（naslo-so9.3 配套；docs/architecture.md §13：
# 「卸载默认只移除 NAS 自身；cleanup 必须逐项确认，只清理能证明 NAS 创建且
# 可安全删除的痕迹，保留用户数据和外部配置」）。
#
# 默认移除（NAS 自身，可证明由 install.sh 创建；两进程形态 naslo-mht4）：
#   /usr/local/bin/{contentd,nas-manager,nas-helper,nas-recovery}
#   /usr/local/lib/naslo（A/B 版本根，install.sh --ab-root 采纳）
#   init 服务定义：systemd unit、OpenRC init.d+conf.d、runit /etc/sv 定义
#   /etc/naslo/manager-token（服务令牌；部署共享秘密不是用户数据，随
#   卸载移除——重装由 install.sh 重新铸造）
#   /run/naslo（运行时目录，tmpfs；停服后由 init 清理，兜底再删）
# 默认保留并显式告知（用户数据/控制库/向导状态）：
#   /var/lib/naslo-content（contentd：内容控制库 naslo.db、身份凭据、向导状态）
#   /var/lib/naslo-manager（nas-manager：管理控制库 naslo-manager.db、台账、
#   apps 布局、证书代际）
#   /var/lib/naslo-smb（naslo-b26o/x3ko root 属主 SMB 实例树：passdb 账号
#   凭据库——与两个数据目录同款纪律，--purge-data 才删）
#   系统账号 naslo / naslo-manager —— 刻意随数据目录一起保留：目录 0700
#   归各自 uid 所有，先删用户会把数据目录留成孤儿 uid；将来重装时
#   useradd --system 分配新 uid，业务进程将读不了自己的数据目录。账号只在
#   --purge-data 时随数据一起删。
# --purge-data：额外删除两个数据目录与系统账号 naslo/naslo-manager（破坏性，
# 逐字确认后才执行——本脚本不做交互确认，给出该 flag 即视为已确认）。
#
# NAS 创建资源 cleanup（naslo-so9.4 增量）：NAS 在宿主上创建过的"自身之外"
# 的资源——fstab 条目（ownership 证据 = mount_records 台账 APPLIED 行）与
# fstab 编辑备份（/etc/fstab.naslo-*.bak 命名标记）——由 nas-recovery
# cleanup 子命令逐项盘点：默认 dry-run 列表（零写入），--confirm-cleanup
# 才执行。判定与执行都在 nas-recovery（internal/domain/recovery cleanup
# 面），本脚本只负责在删掉四程序之前调用它。-data-dir 指 Manager 数据
# 目录（两进程拓扑 §1.1：mount_records 台账与 apps 布局归管理控制库）。
# 外部 fstab 条目（无台账命中
# 即使用户写的形状与 NAS 相同）、opaque 行、外部 *.bak、应用面（App 生命
# 周期归 6xx.2）永不触碰。nas-recovery 二进制不在（重复卸载/自解包环境）
# 时盘点跳过并显式告知，可重入。
#
# 残留自检（票面验收「卸载残留检查」）：卸载完成后逐项核对上面「默认移除」
# 清单，全部消失 → `== UNINSTALL CLEAN ==`（退出 0）；有残留 → 逐项列出 →
# `== UNINSTALL RESIDUE ==`（退出 1）。
#
# 失败可重入：目标是「卸载后无残留」，对未安装的干净系统跑本脚本同样得到
# CLEAN（stop/disable 对不存在的单元容忍，rm -f 不因不存在而失败）。
#
# 用法:
#   uninstall.sh [--dest DIR] [--purge-data] [--confirm-cleanup]
#     --dest DIR    与 install.sh --dest 对应的假根（演练用；跳过 init manager 与
#                   userdel；不要求 root）
#     --purge-data  额外删除 /var/lib/naslo-content、/var/lib/naslo-manager
#                   与系统账号 naslo/naslo-manager
#     --confirm-cleanup
#                   执行 NAS 创建资源清理（缺省只盘点列表）；清理失败即中止
#                   卸载（已明确要求清理却静默跳过 = 不诚实）
set -euo pipefail

BIN_NAMES=(contentd nas-manager nas-helper nas-recovery)
UNIT_NAMES=(contentd nas-manager nas-helper nas-recovery naslo-smb naslo-sftpgo)
STOPPABLE_UNITS=(contentd nas-manager nas-helper naslo-smb)
NASLO_USER=naslo
NASLO_MANAGER_USER=naslo-manager
CONTENT_DATA_DIR=/var/lib/naslo-content
MANAGER_DATA_DIR=/var/lib/naslo-manager
# root 属主 SMB 实例树（naslo-b26o/x3ko 部署拓扑裁决）：与 install.sh 的
# SMB_ROOT_DIR 同字面（安装侧建树、卸载侧按同一词形清理）。passdb.tdb
# 是账号凭据库——按数据目录的同款纪律默认保留，--purge-data 才删。
SMB_ROOT_DIR=/var/lib/naslo-smb
TOKEN_DIR=/etc/naslo
RUN_DIR=/run/naslo
FSTAB=/etc/fstab

DEST=""
PURGE_DATA=0
CONFIRM_CLEANUP=0
INIT_KIND=""

fail() {
  printf '== UNINSTALL FAILED: %s ==\n' "$*" >&2
  exit 1
}

info() { printf '[uninstall] %s\n' "$*"; }

shutdown_runit_supervisor() {
  local service_dir="$1" shutdown_output=""
  [ -d "$service_dir/supervise" ] || return 0
  if shutdown_output="$(sv -w 10 shutdown "$service_dir" 2>&1)"; then
    return 0
  fi
  case "$shutdown_output" in
    *"unable to open supervise/control"*|*"unable to open supervise/ok"*|*"file does not exist"*)
      # runsvdir may have exited the supervisor after the service link was removed.
      return 0
      ;;
    *) fail "runit 监督器未能退出: $service_dir ($shutdown_output)" ;;
  esac
}

usage() { sed -n '2,47p' "$0" | sed 's/^# \{0,1\}//'; }

while [ $# -gt 0 ]; do
  case "$1" in
    --dest) DEST="${2:?--dest 需要目录参数}"; shift 2 ;;
    --purge-data) PURGE_DATA=1; shift ;;
    --confirm-cleanup) CONFIRM_CLEANUP=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) fail "未知参数 $1（--help 看用法）" ;;
  esac
done
[ -n "$DEST" ] || DEST=""
if [ -n "$DEST" ]; then
  [ -d "$DEST" ] || fail "--dest 目录不存在: $DEST"
fi
p() { printf '%s%s' "$DEST" "$1"; }

managed_service_file() {
  local file="$1" name="$2"
  [ ! -L "$file" ] && [ -f "$file" ] \
    && grep -Fxq "# naslo-managed-service: $name" "$file"
}

detect_init() {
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

LIVE=0
if [ -z "$DEST" ]; then
  [ "$(id -u)" -eq 0 ] || fail "卸载需 root（sudo ./uninstall.sh）；演练用 --dest"
  LIVE=1
  INIT_KIND="$(detect_init)" || fail "无法识别正在运行的 init（仅支持 systemd、OpenRC、runit）"
  for c in getent; do
    command -v "$c" >/dev/null 2>&1 || fail "宿主缺依赖: 命令 $c"
  done
  case "$INIT_KIND" in
    systemd)
      for c in systemctl; do
        command -v "$c" >/dev/null 2>&1 || fail "宿主缺依赖: 命令 $c"
      done
      ;;
    openrc)
      for c in rc-service rc-update; do
        command -v "$c" >/dev/null 2>&1 || fail "宿主缺依赖: 命令 $c"
      done
      ;;
    runit)
      for c in sv; do
        command -v "$c" >/dev/null 2>&1 || fail "宿主缺依赖: 命令 $c"
      done
      ;;
  esac
  if [ "$PURGE_DATA" -eq 1 ] && ! command -v userdel >/dev/null 2>&1 \
      && { ! command -v busybox >/dev/null 2>&1 \
        || ! busybox --list 2>/dev/null | grep -qx deluser; }; then
    fail "--purge-data 需要 userdel 或 BusyBox deluser 才能移除系统账号 $NASLO_USER/$NASLO_MANAGER_USER"
  fi
fi

# ---- 停止与去注册 -----------------------------------------------------------
# 退役合一形态迁移面（naslo-mht4）：节点从 nasd 单件升级时，退役单元仍在
# 运行/enable——不摘除则 userdel 被其占用（--purge-data 失败），且退役单元
# 指向的二进制随卸载消失后成为开机败笔。仅当定义被证明是退役产品单元
# （systemd ExecStart 指向 /usr/local/bin/nasd；OpenRC/runit 带
# naslo-managed-service 标记）才动，用户自建同名服务不触碰。
RETIRED_BIN=/usr/local/bin/nasd
if [ "$LIVE" -eq 1 ]; then
  case "$INIT_KIND" in
    systemd)
      if systemctl cat nasd.service >/dev/null 2>&1 \
          && systemctl show -p ExecStart nasd.service 2>/dev/null | grep -q "$RETIRED_BIN"; then
        systemctl stop nasd.service 2>/dev/null || true
        systemctl disable nasd.service 2>/dev/null || true
        info "已停止并去注册退役单元 nasd.service（naslo-mht4 两进程迁移）"
      fi
      ;;
    openrc)
      if managed_service_file /etc/init.d/nasd nasd; then
        rc-service nasd stop 2>/dev/null || true
        rc-update del nasd 2>/dev/null || true
        info "已停止并去注册退役 OpenRC 服务 nasd（naslo-mht4 两进程迁移）"
      fi
      ;;
    runit)
      if [ ! -L /etc/sv/nasd ] && managed_service_file /etc/sv/nasd/run nasd \
          && [ -L /var/service/nasd ]; then
        sv down /var/service/nasd 2>/dev/null || true
        rm -f /var/service/nasd
        info "已停止并去注册退役 runit 服务 nasd（naslo-mht4 两进程迁移）"
      fi
      ;;
  esac
fi
if [ "$LIVE" -eq 1 ]; then
  case "$INIT_KIND" in
    systemd)
      systemctl stop "${STOPPABLE_UNITS[@]/%/.service}" 2>/dev/null || true
      systemctl disable "${STOPPABLE_UNITS[@]/%/.service}" 2>/dev/null || true
      systemctl daemon-reload
      systemctl reset-failed 2>/dev/null || true
      ;;
    openrc)
      for svc in "${STOPPABLE_UNITS[@]}"; do
        if managed_service_file "/etc/init.d/$svc" "$svc"; then
          rc-service "$svc" stop 2>/dev/null || true
          rc-update del "$svc" default 2>/dev/null || true
        fi
      done
      ;;
    runit)
      for svc in "${STOPPABLE_UNITS[@]}"; do
        link="/var/service/$svc"
        if [ ! -L "/etc/sv/$svc" ] \
            && managed_service_file "/etc/sv/$svc/run" "$svc" \
            && [ -L "$link" ] && [ "$(readlink "$link")" = "/etc/sv/$svc" ]; then
          sv down "$link" 2>/dev/null || true
          rm -f "$link"
        fi
      done
      ;;
  esac
  info "已停止并去注册 $INIT_KIND 服务: ${STOPPABLE_UNITS[*]}"
fi
# 单元/服务定义删除两种模式都做（文件面残留检查不分 live/假根）。
# 退役形状（naslo-mht4）：定义文件按同款形状核对后移除（假根演练含内）。
if [ -f "$(p /etc/systemd/system/nasd.service)" ] \
    && grep -q "^ExecStart=$RETIRED_BIN" "$(p /etc/systemd/system/nasd.service)" 2>/dev/null; then
  rm -f "$(p /etc/systemd/system/nasd.service)"
  [ "$LIVE" -eq 1 ] && systemctl daemon-reload 2>/dev/null || true
  info "已移除退役单元文件 nasd.service"
fi
if [ -f "$(p /etc/init.d/nasd)" ] && managed_service_file "$(p /etc/init.d/nasd)" nasd; then
  rm -f "$(p /etc/init.d/nasd)" "$(p /etc/conf.d/nasd)"
fi
if [ ! -L "$(p /etc/sv/nasd)" ] && managed_service_file "$(p /etc/sv/nasd/run)" nasd; then
  [ "$LIVE" -eq 1 ] && [ "$INIT_KIND" = runit ] && shutdown_runit_supervisor "$(p /etc/sv/nasd)" || true
  rm -rf "$(p /etc/sv/nasd)"
  [ -L "$(p /var/service/nasd)" ] && rm -f "$(p /var/service/nasd)" || true
fi
for name in "${UNIT_NAMES[@]}"; do
  rm -f "$(p "/etc/systemd/system/$name.service")"
done
for name in "${STOPPABLE_UNITS[@]}"; do
  init_file="$(p "/etc/init.d/$name")"
  conf_file="$(p "/etc/conf.d/$name")"
  service_dir="$(p "/etc/sv/$name")"
  run_file="$service_dir/run"
  managed_runit=0
  if [ ! -L "$service_dir" ] && managed_service_file "$run_file" "$name"; then
    managed_runit=1
  fi
  managed_service_file "$init_file" "$name" && rm -f "$init_file"
  managed_service_file "$conf_file" "$name" && rm -f "$conf_file"
  if [ "$managed_runit" -eq 1 ]; then
    if [ "$LIVE" -eq 1 ] && [ "$INIT_KIND" = runit ]; then
      shutdown_runit_supervisor "$service_dir"
      rm -rf "$service_dir/supervise"
    fi
    rm -f "$run_file" "$service_dir/down"
    rmdir "$service_dir" 2>/dev/null || true
  fi
  if [ -n "$DEST" ]; then
    link="$(p "/var/service/$name")"
    if [ "$managed_runit" -eq 1 ] && [ -L "$link" ] \
        && [ "$(readlink "$link")" = "/etc/sv/$name" ]; then
      rm -f "$link"
    fi
  elif [ "$managed_runit" -eq 1 ] && [ -L "/var/service/$name" ] \
      && [ "$(readlink "/var/service/$name")" = "/etc/sv/$name" ]; then
    rm -f "/var/service/$name"
  fi
  # 悬空启用链兜底(naslo-ohwv runit 轮实证):/etc/sv/$name 已不在(安装期
  # 方言守卫跳过/golden 烘焙残迹)时,managed_runit=0 的分支不会走到,但
  # 指向它的启用链仍会作为残留报出——悬空链无监督对象,按残留清除。
  if [ "$managed_runit" -eq 0 ] && [ "$INIT_KIND" = runit ] && [ -z "$DEST" ] \
      && [ "$(readlink "/var/service/$name" 2>/dev/null)" = "/etc/sv/$name" ] \
      && [ ! -e "/etc/sv/$name" ]; then
    rm -f "/var/service/$name"
  fi
done

# ---- NAS 创建资源 cleanup（naslo-so9.4；在删三程序之前调用 nas-recovery） --
# 白名单调用：判定与执行全在 nas-recovery（internal/domain/recovery cleanup
# 面），本脚本不解析 fstab、不拼路径写文件。--dest 模式把 fstab/数据目录
# 指进假根，与 install.sh --dest 的演练语义一致。
RECOVERY_BIN="$(p /usr/local/bin/nas-recovery)"
if [ -x "$RECOVERY_BIN" ]; then
  # -data-dir 指向 Manager 数据目录（两进程拓扑 §1.1：mount_records 挂载
  # 台账与 apps/apps-compose 布局归 nas-manager 持有的管理控制库
  # naslo-manager.db，不在 contentd 的库内）。
  CLEANUP_ARGS=(cleanup -fstab "$(p "$FSTAB")" -data-dir "$(p "$MANAGER_DATA_DIR")")
  info "NAS 创建资源盘点（nas-recovery cleanup，dry-run）:"
  "$RECOVERY_BIN" "${CLEANUP_ARGS[@]}"
  if [ "$CONFIRM_CLEANUP" -eq 1 ]; then
    "$RECOVERY_BIN" "${CLEANUP_ARGS[@]}" -confirm \
      || fail "NAS 创建资源清理失败（卸载中止；解决后重跑，重跑幂等）"
    info "已按台账清理 NAS 创建的 fstab 条目与编辑备份"
  else
    info "未加 --confirm-cleanup：NAS 创建资源仅盘点未清理（外部条目/用户数据零触碰）"
  fi
else
  info "跳过资源盘点（$RECOVERY_BIN 不在；已卸载或重复运行）"
fi

# ---- 程序与运行时目录 -------------------------------------------------------
for name in "${BIN_NAMES[@]}"; do
  rm -f "$(p "/usr/local/bin/$name")"
done
# 退役合一形态的二进制（naslo-mht4）：三程序旧件随卸载移除。
rm -f "$(p "$RETIRED_BIN")"
# A/B 版本根（install.sh --ab-root 采纳；含 releases/<版本> 与 current 指针
# ——版本目录是程序区不是用户数据，随卸载整体移除）。服务令牌目录是部署
# 共享秘密不是用户数据，随卸载移除（重装由 install.sh 重新铸造）。
rm -rf "$(p /usr/local/lib/naslo)"
rm -rf "$(p "$TOKEN_DIR")"
rm -rf "$(p "$RUN_DIR")"
info "已移除程序、令牌与运行时目录"

# ---- 数据目录与账号（默认保留；--purge-data 才删） --------------------------
if [ "$PURGE_DATA" -eq 1 ]; then
  rm -rf "$(p "$CONTENT_DATA_DIR")" "$(p "$MANAGER_DATA_DIR")"
  info "--purge-data: 已删除 $(p "$CONTENT_DATA_DIR") 与 $(p "$MANAGER_DATA_DIR")"
  # SMB 实例树（root 属主）：passdb.tdb 是账号凭据库，与两个数据目录同
  # 款纪律——默认保留，--purge-data 才整体删除。
  rm -rf "$(p "$SMB_ROOT_DIR")"
  info "--purge-data: 已删除 $(p "$SMB_ROOT_DIR")"
  if [ "$LIVE" -eq 1 ]; then
    # 先删 naslo-manager(主组 naslo)再删 naslo——反序会让 userdel naslo 在
    # 摘组时撞「primary group of another user」(组 naslo 仍被 manager 引用)。
    for acct in "$NASLO_MANAGER_USER" "$NASLO_USER"; do
      if getent passwd "$acct" >/dev/null; then
        if command -v userdel >/dev/null 2>&1; then
          userdel "$acct"
        else
          busybox deluser "$acct"
        fi
        getent passwd "$acct" >/dev/null \
          && fail "userdel 后账号 $acct 仍可见（写后必观察失败）"
        info "--purge-data: 已删除系统账号 $acct"
      fi
    done
  fi
else
  [ -e "$(p "$CONTENT_DATA_DIR")" ] \
    && info "保留数据目录（用户数据）: $(p "$CONTENT_DATA_DIR")（彻底清除加 --purge-data）"
  [ -e "/var/lib/naslo" ] && [ ! -e "$(p "$CONTENT_DATA_DIR")" ] \
    && info "保留旧合一形态数据目录（旧安装未升级;install.sh 下轮安装时迁移）: /var/lib/naslo"
  [ -e "$(p "$MANAGER_DATA_DIR")" ] \
    && info "保留数据目录（管理台账/apps 布局）: $(p "$MANAGER_DATA_DIR")（彻底清除加 --purge-data）"
  [ -e "$(p "$SMB_ROOT_DIR")" ] \
    && info "保留 SMB 实例树（root 属主；passdb 账号凭据库）: $(p "$SMB_ROOT_DIR")（彻底清除加 --purge-data）"
  if [ "$LIVE" -eq 1 ]; then
    getent passwd "$NASLO_USER" >/dev/null \
      && info "保留系统账号 $NASLO_USER（$CONTENT_DATA_DIR 的属主；随 --purge-data 一起删除）"
    getent passwd "$NASLO_MANAGER_USER" >/dev/null \
      && info "保留系统账号 $NASLO_MANAGER_USER（$MANAGER_DATA_DIR 的属主；随 --purge-data 一起删除）"
  fi
fi

# ---- 残留自检 ---------------------------------------------------------------
residue=()
for name in "${BIN_NAMES[@]}"; do
  [ -e "$(p "/usr/local/bin/$name")" ] && residue+=("/usr/local/bin/$name")
done
[ -e "$(p "$RETIRED_BIN")" ] && residue+=("$RETIRED_BIN")
[ -e "$(p /usr/local/lib/naslo)" ] && residue+=("/usr/local/lib/naslo")
[ -e "$(p "$TOKEN_DIR")" ] && residue+=("$TOKEN_DIR")
for name in "${UNIT_NAMES[@]}"; do
  [ -e "$(p "/etc/systemd/system/$name.service")" ] && residue+=("/etc/systemd/system/$name.service")
done
for name in "${STOPPABLE_UNITS[@]}"; do
  [ -e "$(p "/etc/init.d/$name")" ] && residue+=("/etc/init.d/$name")
  [ -e "$(p "/etc/conf.d/$name")" ] && residue+=("/etc/conf.d/$name")
  [ -e "$(p "/etc/sv/$name")" ] && residue+=("/etc/sv/$name")
  link="$(p "/var/service/$name")"
  [ -e "$link" ] || [ -L "$link" ] && residue+=("/var/service/$name")
done
[ -e "$(p "$RUN_DIR")" ] && residue+=("$RUN_DIR")

if [ ${#residue[@]} -eq 0 ]; then
  printf '\n== UNINSTALL CLEAN ==\n'
  exit 0
fi
printf '残留 %d 项:\n' "${#residue[@]}"
for r in "${residue[@]}"; do
  printf '  RESIDUE: %s\n' "$r"
done
printf '\n== UNINSTALL RESIDUE ==\n'
exit 1
