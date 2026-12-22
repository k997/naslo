#!/usr/bin/env bash
# manager-split-supervisor.sh — 两进程 e2e 实例的进程监督(naslo-ousq)。
#
# 拉起真 cmd/nas-manager(服务令牌走 env,永不进 argv)与真
# cmd/contentd(-manager-url 指向它),供 playwright 的 manager-split
# 项目做浏览器级两进程腿:同源 /api/v1/manager/* 代理、懒加载 chunk、
# Core 与 Manager 的进程边界(用例可经 pid 文件 SIGTERM 掉 Manager,
# 钉「Manager 死 → 代理 typed 503、Core 内容面不受影响」的分裂形态)。
#
# 生命周期契约(playwright.config.ts webServer 注释同源):
#   - playwright 对本脚本(SIGTERM 经 gracefulShutdown 直达——webServer
#     命令里 exec 本脚本,脚本顶替 shell 成为主进程)发 TERM:trap 转发
#     给两个子进程,等它们走各自的优雅关停再退出;超时后的组级 SIGKILL
#     是急刹兜底(子进程同进程组,一并命中)。
#   - contentd 是就绪探针(/healthz)的宿主:后台启动后 wait 它;它退出
#     时(自然退出或被信号带走)收走 Manager 再以它的状态码退出——不留
#     孤儿 Manager。
#   - Manager 的 pid 落 <manager-data 兄弟目录>/nas-manager.pid:用例读取
#     后可定向 SIGTERM(读不到 pid 文件 = 两进程形态根本没起来,用例
#     会以显式失败呈现,不静默跳过)。
#
# 用法(位置参数均可省略,缺省与 e2e/instances.ts 的缺省逐一相同):
#   manager-split-supervisor.sh [content-addr content-data manager-addr manager-data]

set -u

CONTENT_ADDR="${1:-127.0.0.1:7435}"
CONTENT_DATA="${2:-.e2e-data-manager-split/content}"
MANAGER_ADDR="${3:-127.0.0.1:7436}"
MANAGER_DATA="${4:-.e2e-data-manager-split/manager}"

# 数据目录词形绝对化:脚本自身不假设调用方的 cwd,后续 rm/mkdir/pid 落点
# 与 build 产物路径全部钉在同一绝对事实上。
abs_path() {
	case "$1" in
	/*) printf '%s\n' "$1" ;;
	*) printf '%s\n' "$(pwd)/$1" ;;
	esac
}
CONTENT_DATA="$(abs_path "$CONTENT_DATA")"
MANAGER_DATA="$(abs_path "$MANAGER_DATA")"

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
SPLIT_PARENT="$(dirname "$CONTENT_DATA")"
MANAGER_PID_FILE="$SPLIT_PARENT/nas-manager.pid"

# 部署共享秘密只走 env 白名单(contentd/nas-manager 同一裁决):32 字节
# 确定性外的随机,进程内铸造,不落盘、不进 argv。
NASLO_MANAGER_TOKEN="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
if [ "${#NASLO_MANAGER_TOKEN}" -ne 64 ]; then
	echo "manager-split-supervisor: failed to mint a 64-hex service token" >&2
	exit 1
fi
export NASLO_MANAGER_TOKEN

# 先 build 后启动(naslo-ngm6 同纪律:去掉 shell/go run 中间层,信号直达
# 语义成立;go build 的缓存让它只付首次的全价)。
BIN_MANAGER="$SPLIT_PARENT/nas-manager-bin"
BIN_CONTENT="$SPLIT_PARENT/contentd-bin"
(cd "$REPO_ROOT" && go build -o "$BIN_MANAGER" ./cmd/nas-manager) || exit 1
(cd "$REPO_ROOT" && go build -o "$BIN_CONTENT" ./cmd/contentd) || exit 1

rm -rf "$CONTENT_DATA" "$MANAGER_DATA"
mkdir -p "$CONTENT_DATA" "$MANAGER_DATA"

"$BIN_MANAGER" serve -addr "$MANAGER_ADDR" -data-dir "$MANAGER_DATA" \
	-core-url "http://$CONTENT_ADDR" &
MGD_PID=$!
printf '%s\n' "$MGD_PID" > "$MANAGER_PID_FILE"

"$BIN_CONTENT" serve -addr "$CONTENT_ADDR" -data-dir "$CONTENT_DATA" \
	-manager-url "http://$MANAGER_ADDR" &
CTD_PID=$!

shutdown() {
	trap - TERM INT
	kill -TERM "$MGD_PID" "$CTD_PID" 2>/dev/null
	wait "$MGD_PID" 2>/dev/null
	wait "$CTD_PID" 2>/dev/null
	exit 0
}
trap shutdown TERM INT

# contentd 是就绪探针的宿主:等它,退出即收场(信号路径已由 trap 覆盖,
# wait 被信号打断后 trap 先行)。
wait "$CTD_PID"
STATUS=$?
shutdown
