#!/usr/bin/env bash
# NX-0520 钉测：./vm ssh 带参 fail-fast 守卫（子命令分发表级最小 bash 断言）。
# 无需 libvirt/运行中节点：PATH 前置 stub ssh 记录 argv，断言 vm 脚本的命令分发行为。
#   AC1  ./vm ssh <node> <cmd...>  → 非零退出 + stderr 提示 ./vm exec；ssh 不被触达
#   AC1b ./vm ssh <node>           → 纯交互面不变：ssh 被调用且不带命令参数（exit 0）
#   AC1c ./vm exec <node> <cmd...> → exec 面不回归：命令原样送达 ssh
# 用法: tests/vm/scripts/selftest-ssh-guard.sh   （钉住同树 vm 脚本）
set -euo pipefail
LAB_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VM="$LAB_ROOT/vm"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
export STUB_LOG="$tmp/stub.log"
: > "$STUB_LOG"
mkdir -p "$tmp/bin"
cat > "$tmp/bin/ssh" <<'STUB'
#!/usr/bin/env bash
printf '%s\0' "$*" >> "$STUB_LOG"
exit 0
STUB
chmod +x "$tmp/bin/ssh"
export PATH="$tmp/bin:$PATH"

fails=0
pass() { printf '  ✓ %s\n' "$1"; }
fail_() { printf '  ✗ %s\n' "$1"; fails=1; }

# ---- AC1: 带参调用 fail-fast（修前=静默进交互）
out="$( "$VM" ssh nas-a 'echo hi' 2>&1 )" && rc=0 || rc=$?
[ "$rc" -ne 0 ] && pass "AC1 ./vm ssh nas-a 'echo hi' 退出非零 (rc=$rc)" \
               || fail_ "AC1 带参调用退出 0（守卫未生效）"
grep -q './vm exec' <<<"$out" && pass "AC1 提示文案含 ./vm exec 改用指引" \
                            || fail_ "AC1 提示文案缺 ./vm exec 指引: $out"
[ -s "$STUB_LOG" ] && fail_ "AC1 守卫生效前 ssh 被触达（不应发生）" \
                   || pass "AC1 ssh 未被触达（fail-fast 先于任何连接）"

# ---- AC1b: 纯交互调用行为不变
: > "$STUB_LOG"
"$VM" ssh nas-a >/dev/null 2>&1
n_calls="$(tr -cd '\0' < "$STUB_LOG" | wc -c)"
[ "$n_calls" -eq 1 ] && pass "AC1b ./vm ssh nas-a 仍进入 ssh（stub 调用 1 次）" \
                     || fail_ "AC1b 交互调用面被破坏（stub 调用 $n_calls 次）"
grep -zq 'echo hi' "$STUB_LOG" && fail_ "AC1b 交互调用意外携带命令参数" \
                                || pass "AC1b 交互调用不带命令参数（形态与修前一致）"

# ---- AC1c: ./vm exec 面不回归（命令原样送达 ssh）
: > "$STUB_LOG"
"$VM" exec nas-a echo hi >/dev/null 2>&1
grep -zq 'echo hi' "$STUB_LOG" && pass "AC1c ./vm exec nas-a echo hi 命令送达 ssh" \
                                || fail_ "AC1c exec 命令未送达 ssh"

# ---- 面外回归：无节点用法 die 与未知节点 die 优先级不变
"$VM" ssh >/dev/null 2>&1 && fail_ "./vm ssh（无参）应仍 die 用法" || pass "./vm ssh（无参）仍 die 用法"
out="$( "$VM" ssh badnode 'echo hi' 2>&1 )" && rc=0 || rc=$?
grep -q '未知节点' <<<"$out" && pass "未知节点仍报 未知节点（守卫不遮蔽节点校验）" \
                              || fail_ "未知节点文案被守卫遮蔽: $out"

printf '%s\n' "selftest-ssh-guard: $([ "$fails" -eq 0 ] && echo PASS || echo FAIL)"
exit "$fails"
