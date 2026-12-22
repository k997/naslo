#!/usr/bin/env bash
# 销毁单个节点：./scripts/destroy-node.sh <node> <system|storage|all>
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

node="${1:-}"; [ -n "$node" ] || die "用法: destroy-node.sh <node> <system|storage|all>"
scope="${2:-all}"
destroy_node "$node" "$scope"
ok "节点 $node 已销毁 (scope=$scope)"
