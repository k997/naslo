#!/usr/bin/env bash
# Run isolated real SMB Apply with ping absent from tool discovery.
# The private PATH changes no packages, services or VM power state.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo="$(cd "$here/../../.." && pwd)"
vm_root="${NASLO_VM_ROOT:-$repo/tests/vm}"
node="${1:-nas-a}"
mkdir -p "$vm_root/build"
binary="$vm_root/build/smb-no-ping.test"
log="$vm_root/build/smb-no-ping-$(date +%Y%m%d-%H%M%S).log"
cd "$vm_root"
./vm check
./vm identity "$node"
./vm exec "$node" '/usr/sbin/smbd --version'
ip="$(./vm ip "$node")"
(cd "$repo" && CGO_ENABLED=0 go test -c -o "$binary" ./internal/providers/smb)
sha256sum "$binary"
remote_dir="$(./vm exec "$node" 'mktemp -d /tmp/sn5o.XXXXXX' | tail -n 1)"
[[ "$remote_dir" =~ ^/tmp/sn5o\.[A-Za-z0-9]+$ ]] || exit 1
cleanup() { ./vm exec "$node" "rm -rf '$remote_dir'"; }
trap cleanup EXIT
scp -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
  -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -i keys/nas-lab \
  "$binary" "naslab@$ip:$remote_dir/smb.test"
# Preserve Samba discovery, excluding only ping; command placement differs
# between distributions (/usr/bin vs /usr/sbin).
./vm exec "$node" "mkdir -p '$remote_dir/bin'; for tool in testparm smbcontrol smbclient smbstatus smbpasswd pdbedit smbd useradd groupadd; do target=\$(command -v \"\$tool\" || true); if [ -n \"\$target\" ]; then ln -s \"\$target\" '$remote_dir/bin/'\"\$tool\"; fi; done"
./vm exec "$node" "sudo env PATH='$remote_dir/bin' '$remote_dir/smb.test' -test.run '^TestVerticalApplyWithoutPing$' -test.v -test.timeout 120s" 2>&1 | tee "$log"
rg -q -- '--- PASS: TestVerticalApplyWithoutPing' "$log"
echo "PASS: real SMB Apply with no ping; evidence: $log"
