#!/usr/bin/env bash
# naslo-1ncg: official Jellyfin installation/start/upgrade/stop/uninstall and
# independently confirmed app-owned deletion with an external media canary.
# Requires an already running nas-app-docker node with real Docker+Compose and
# locally cached curated Jellyfin, alpine:3.20, and busybox images. The ordinary nas-app
# profile remains Podman-only; this isolated profile tests architecture §7.
# No boot/deploy/image installation is performed by this evidence script.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)-$$"
build="$vm_dir/build/apps-lifecycle-$ts"
mkdir -p "$build/src" "$build/tmp"
cd "$vm_dir"
exec > >(tee "$build/scenario.log") 2>&1
./vm identity "$node" | tee "$build/identity.txt"
grep -q '^golden=nas-app-docker$' "$build/identity.txt" || { echo 'FAIL: nas-app-docker identity required'; exit 2; }
grep -q '^golden_fp=.\+' "$build/identity.txt" || { echo 'FAIL: golden fingerprint absent'; exit 2; }
./vm exec "$node" 'command -v docker >/dev/null && docker info >/dev/null && docker compose version >/dev/null' || { echo 'FAIL: real Docker+Compose required; podman is insufficient for this runtime'; exit 2; }
(cd "$repo" && git archive HEAD | tar -x -C "$build/src")
python3 - "$build/src" <<'PY'
from pathlib import Path
import sys
p = Path(sys.argv[1]) / "internal/domain/apps/jellyfin_vertical_test.go"
s = p.read_text()
anchor = '\tpurge() // 确认删除路径已销毁数据;容器 root 文件由 purge 兜底(幂等)'
if s.count(anchor) != 1:
    raise SystemExit("Jellyfin deletion observation anchor changed")
# Read back before the cleanup purge, so cleanup cannot make a broken deletion
# look successful. The mapped media is a separate directory outside app.DataDir.
assertion = '''
\tif _, err := os.Stat(uninstalled.DataDir); !errors.Is(err, fs.ErrNotExist) {
\t\tt.Fatalf("app.data.delete did not remove its own directory before cleanup: %v", err)
\t}
\tif got, err := os.ReadFile(marker); err != nil || string(got) != "naslo vertical\\n" {
\t\tt.Fatalf("app.data.delete altered external mapped media: bytes=%q err=%v", got, err)
\t}
\tt.Log("[1ncg/lifecycle] official install/start/upgrade/stop/uninstall/delete completed; own data absent before cleanup and external mapped bytes preserved")
'''
p.write_text(s.replace(anchor, assertion + anchor))
PY
(cd "$build/src" && GOTMPDIR="$build/tmp" CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o "$build/apps.test" ./internal/domain/apps)
remote_bin="/tmp/naslo-1ncg-apps-$ts.test"
ip="$(./vm ip "$node")"
ssh_opts=(-i keys/nas-lab -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR)
cleanup() { ./vm exec "$node" "rm -f '$remote_bin'" || true; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
scp -q "${ssh_opts[@]}" "$build/apps.test" "naslab@$ip:$remote_bin"
./vm exec "$node" "chmod 755 '$remote_bin'; '$remote_bin' -test.run '^TestJellyfinVerticalRealDocker\$' -test.v -test.timeout 900s" | tee "$build/test.log"
grep -qF -- '--- PASS: TestJellyfinVerticalRealDocker' "$build/test.log"
! grep -qF -- '--- SKIP:' "$build/test.log"
echo 'PASS: official lifecycle with external media excluded from app.data.delete'
