#!/usr/bin/env bash
# naslo-1ncg: real restic external registration/browse/restore and RESTORE_DRILL
# on SFTP and S3. Reuses the full existing real-binary assertions in protection;
# only the repository location changes. Each run initializes fresh repositories.
#
# Requires an already running nas-core node and a node-local, custody-managed
# environment file (absolute path, mode 0600), containing:
# NAS_VM_DISPOSABLE_RESTIC_PREFIX=yes
# NAS_VM_RESTIC_SFTP_BASE=sftp:user@fixture:/dedicated/test-prefix
# NAS_VM_RESTIC_S3_BASE=s3:http://fixture:9000/dedicated-test-bucket/prefix
# NAS_VM_RESTIC_SFTP_COMMAND (required, explicit pinned known_hosts/key SSH command), and
# AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY for the S3 fixture.
# Never point these prefixes at a user's repository. The established drill test
# forgets its own snapshot as a negative anchor test. Repositories created here
# remain for evidence; fixture ownership decides subsequent disposal.
# This script does not boot, deploy, reset, or start endpoint services.
# Usage: recovery-external.sh nas-a /absolute/node/custody/env
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:?node required}"
env_file="${2:?node-local custody environment path required}"
[[ "$env_file" =~ ^/[A-Za-z0-9_./-]+$ ]] || { echo 'invalid environment path'; exit 2; }
ts="$(date +%Y%m%d-%H%M%S)-$$"
build="$vm_dir/build/recovery-external-$ts"
mkdir -p "$build/tmp" "$build/src"
cd "$vm_dir"
exec > >(tee "$build/scenario.log") 2>&1
./vm identity "$node" | tee "$build/identity.txt"
grep -q '^golden=nas-core$' "$build/identity.txt" || { echo 'FAIL: nas-core identity required'; exit 2; }
grep -q '^golden_fp=.\+' "$build/identity.txt" || { echo 'FAIL: golden fingerprint absent'; exit 2; }
./vm exec "$node" "test -f '$env_file' && test \"\$(stat -c %a '$env_file')\" = 600 && command -v restic >/dev/null" || { echo 'FAIL: restic or custody environment missing'; exit 2; }
(cd "$repo" && git archive HEAD | tar -x -C "$build/src")
# Keep the isolation copy on the tested worktree revision: the VM harness must
# exercise uncommitted fixes too, not silently fall back to the old HEAD.
git -C "$repo" diff HEAD --binary > "$build/worktree.patch"
if [ -s "$build/worktree.patch" ]; then
  source_rel="${build#"$repo"/}/src"
  git -C "$repo" apply --directory="$source_rel" "$build/worktree.patch"
fi
# Copy established test bodies with exact structural anchors, so upstream edits
# fail closed. No production source or main worktree test file is modified.
python3 - "$build/src" <<'PY'
from pathlib import Path
import sys
root = Path(sys.argv[1]) / "internal/domain/protection"
transport = '''package protection
import (
 "net/url"
 "os"
 "strings"
 "naslo/internal/providers/restic"
)
// Mirror the provider's explicit transport/credential seams. Ambient AWS/SSH
// environment is not inherited by executil's child environment whitelist.
func vmResticNew(cfg restic.Config) (*restic.Repo, error) {
 if strings.HasPrefix(cfg.Location,"s3:") && cfg.S3 == nil {
  raw := strings.TrimPrefix(cfg.Location,"s3:")
  if !strings.HasPrefix(raw,"http://") && !strings.HasPrefix(raw,"https://") { raw="https://"+raw }
  u, err := url.Parse(raw)
  if err != nil { return nil, err }
  parts := strings.SplitN(strings.TrimPrefix(u.Path,"/"),"/",2)
  s := restic.S3Session{Endpoint:u.Host, Bucket:parts[0], UseTLS:u.Scheme=="https", AccessKey:os.Getenv("AWS_ACCESS_KEY_ID"), SecretKey:os.Getenv("AWS_SECRET_ACCESS_KEY")}
  if len(parts)==2 { s.Prefix=parts[1] }
  cfg.Location=s.Location()
  cfg.S3=&s
 } else if strings.HasPrefix(cfg.Location,"sftp:") {
  cfg.Options=[]string{"sftp.command="+os.Getenv("NAS_VM_RESTIC_SFTP_COMMAND")}
 }
 return restic.New(cfg)
}
'''
(root / "zz_vm_remote_transport_test.go").write_text(transport)
for filename, test in (("external_vertical_test.go", "TestExternalRepoVerticalRealRestic"),
                       ("restore_vertical_test.go", "TestRestoreVerticalRealRestic")):
    source = (root / filename).read_text()
    source = source.replace("restic.New(", "vmResticNew(")
    # The external session adapter is in this same source file and must also
    # open with the explicit provider S3/SFTP seam when the domain reopens it.
    (root / filename).write_text(source)
    start = source.index("func " + test + "(t *testing.T) {")
    # Function braces are not scanned: use the next top-level function boundary.
    end = source.find("\nfunc ", start + 1)
    body = source[start:end if end >= 0 else len(source)]
    # Restore file has comments for the next test; retaining comments is harmless.
    anchor = 'repoDir := filepath.Join(dir, "repo")'
    if body.count(anchor) != 1:
        raise SystemExit("repository anchor changed in " + test)
    body = body.replace("func " + test, "func " + test + "VMRemote", 1)
    body = body.replace(anchor, 'repoDir := os.Getenv("NAS_VM_RESTIC_LOCATION")\n\tif repoDir == "" { t.Fatal("remote repository location absent") }', 1)
    imports = source[source.index("import ("):source.index("\n)\n", source.index("import (")) + 3]
    # Remove imports belonging to helpers/other tests, retaining body imports.
    unused = ('\n\t"time"',)
    if test == "TestExternalRepoVerticalRealRestic":
        unused += ('\n\t"naslo/internal/executil"', '\n\t"os/exec"')
    if test == "TestRestoreVerticalRealRestic":
        unused += ('\n\t"bytes"', '\n\t"io"', '\n\t"io/fs"', '\n\t"naslo/internal/executil"')
    for item in unused:
        imports = imports.replace(item, '')
    (root / ("zz_" + test + "_vm_test.go")).write_text("package protection\n" + imports + "\n" + body)
PY
(cd "$build/src" && GOTMPDIR="$build/tmp" CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o "$build/protection.test" ./internal/domain/protection)
ip="$(./vm ip "$node")"
remote_bin="/tmp/naslo-1ncg-protection-$ts.test"
ssh_opts=(-i keys/nas-lab -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR)
cleanup() { ./vm exec "$node" "rm -f '$remote_bin'" || true; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
scp -q "${ssh_opts[@]}" "$build/protection.test" "naslab@$ip:$remote_bin"
./vm exec "$node" "chmod 755 '$remote_bin'"
for backend in SFTP S3; do
  for test in TestExternalRepoVerticalRealResticVMRemote TestRestoreVerticalRealResticVMRemote; do
    output="$build/$backend-$test.log"
    # Environment is sourced only inside the node shell and never echoed.
    ./vm exec "$node" "bash -c 'set -euo pipefail; set -a; source \"$env_file\"; set +a; test \"\${NAS_VM_DISPOSABLE_RESTIC_PREFIX:-}\" = yes; base=\${NAS_VM_RESTIC_${backend}_BASE:?}; case \"\$base\" in $(echo "$backend" | tr '[:upper:]' '[:lower:]'):*) ;; *) exit 2;; esac; export NAS_VM_RESTIC_LOCATION=\"\$base/$ts/$test\"; \"$remote_bin\" -test.run \"^$test\$\" -test.v -test.timeout 600s'" | tee "$output"
    grep -qF -- "--- PASS: $test" "$output" || { echo "FAIL: $backend $test did not PASS"; exit 1; }
    ! grep -qF -- '--- SKIP:' "$output" || { echo 'FAIL: skipped real-binary leg'; exit 1; }
  done
done
# Explicit injected statx mask evidence; this is a helper-level denial test,
# not a claim that this VM's kernel lacks STATX_MNT_ID.
./vm exec "$node" "'$remote_bin' -test.run '^TestRestoreMountIDUnavailableFailsClosed\$' -test.v" | tee "$build/statx-mask-denial.log"
grep -qF -- '--- PASS: TestRestoreMountIDUnavailableFailsClosed' "$build/statx-mask-denial.log"
echo 'PASS: SFTP/S3 external restore, RESTORE_DRILL, and injected missing mount-ID denial'
