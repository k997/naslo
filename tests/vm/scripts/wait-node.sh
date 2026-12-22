#!/usr/bin/env bash
# 等待单个节点就绪：./scripts/wait-node.sh <node>
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

node="${1:-}"; [ -n "$node" ] || die "用法: wait-node.sh <node>"
if wait_node "$node"; then
  ok "$node 就绪"
else
  die "$node 在 ${NODE_WAIT_TIMEOUT}s 内未就绪 — ./vm console $node 排障"
fi
