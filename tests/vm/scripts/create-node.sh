#!/usr/bin/env bash
# 创建单个节点（幂等）：./scripts/create-node.sh <node> [profile]
set -euo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

node="${1:-}"; [ -n "$node" ] || die "用法: create-node.sh <node> [profile]"
profile="${2:-$NAS_LAB_PROFILE}"
load_profile "$profile"
create_node "$node" "$profile"
ok "节点 $node 就绪 (defined, profile=$profile)"
