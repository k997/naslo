#!/usr/bin/env bash
# naslo-1ncg: real contentd HTTP media/photos streams, with genuine installed
# upstream apps. Requires pre-created disposable users/sessions and large assets.
# No synthetic backend or VM deployment is used. Node custody JSON (0600):
# {"disposable":true,"base":"http://127.0.0.1:8091","legs":[
#   {"action":"logout","headers":{"Cookie":"...","X-CSRF-Token":"..."},
#    "media":"/api/media/resources/<ticket>","photos":"/api/photos/assets/<id>/video",
#    "control_headers":{"Cookie":"..."},"control_media":"/api/media/resources/<other-ticket>",
#    "control_photos":"/api/photos/assets/<id>/video"},
#   {"action":"disable","uid":"usr-...","headers":{"Cookie":"..."},
#    "admin_headers":{"Cookie":"...","X-CSRF-Token":"...","X-Naslo-Reauth":"..."},
#    "media":"...","photos":"...","control_headers":{...},"control_media":"...","control_photos":"..."}
# ]}
# Each stream must advertise >=256 MiB Content-Length: small/fully buffered files
# cannot prove in-flight cancellation. Tickets must remain valid for the run.
# Administrative headers must include a fresh production reauthentication ticket.
# Target logout session stays revoked; disabled disposable user stays disabled.
# Usage: apps-stream-revocation.sh nas-a /absolute/node/custody/streams.json
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
node="${1:?node required}"
config="${2:?node-local custody JSON required}"
[[ "$config" =~ ^/[A-Za-z0-9_./-]+$ ]] || { echo 'invalid custody path'; exit 2; }
ts="$(date +%Y%m%d-%H%M%S)-$$"
build="$vm_dir/build/apps-stream-revocation-$ts"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$build/scenario.log") 2>&1
./vm identity "$node" | tee "$build/identity.txt"
grep -q '^golden=nas-app-docker$' "$build/identity.txt" || { echo 'FAIL: nas-app-docker identity required'; exit 2; }
grep -q '^golden_fp=.\+' "$build/identity.txt" || { echo 'FAIL: golden fingerprint absent'; exit 2; }
./vm exec "$node" 'command -v python3 >/dev/null' || { echo 'FAIL: node Python 3 required for the real HTTP probe'; exit 2; }
cat > "$build/probe.py" <<'PY'
import json, os, re, sys, threading, time, urllib.request, urllib.error
path = sys.argv[1]
assert os.stat(path).st_mode & 0o777 == 0o600, "custody file must be 0600"
with open(path) as f:
    config = json.load(f)
assert config["disposable"] is True
assert config["base"] == "http://127.0.0.1:8091"
assert sorted(x["action"] for x in config["legs"]) == ["disable", "logout"]
base = config["base"]

class Stream:
    def __init__(self, route, headers, kind):
        assert route.startswith("/api/media/resources/") if kind == "media" else re.fullmatch(r"/api/photos/assets/[^/]+/(video|original)", route)
        self.response = urllib.request.urlopen(urllib.request.Request(base + route, headers=headers), timeout=15)
        assert self.response.status == 200
        assert self.response.url == base + route, "stream redirected away from the contentd route"
        self.length = int(self.response.headers["Content-Length"])
        assert self.length >= 256 * 1024 * 1024, "asset too small to prove cancellation"
        self.count = 0
        self.started = threading.Event()
        self.ended = threading.Event()
        self.stop = threading.Event()
        self.failure = None
        self.thread = threading.Thread(target=self.read, daemon=True)
        self.thread.start()

    def read(self):
        try:
            while not self.stop.is_set():
                chunk = self.response.read(65536)
                if not chunk:
                    break
                self.count += len(chunk)
                self.started.set()
                # Bounded reader pressure keeps upstream TCP copy in flight.
                self.stop.wait(0.01)
        except (OSError, ValueError, __import__('http.client', fromlist=['IncompleteRead']).IncompleteRead) as exc:
            self.failure = type(exc).__name__
        finally:
            self.ended.set()

    def close(self):
        self.stop.set()
        self.response.close()
        self.thread.join(16)
        assert not self.thread.is_alive(), "reader thread cleanup failed"

for leg in config["legs"]:
    streams = []
    try:
        for prefix in ("", "control_"):
            for kind in ("media", "photos"):
                stream = Stream(leg[prefix + kind], leg[prefix + "headers"], kind)
                streams.append(stream)
                assert stream.started.wait(10), "stream did not produce real bytes"
                assert not stream.ended.is_set(), "stream ended before the action"
        target, control = streams[:2], streams[2:]
        if leg["action"] == "logout":
            route, headers, payload = "/api/v1/logout", leg["headers"], b"{}"
        else:
            assert re.fullmatch(r"[A-Za-z0-9_-]+", leg["uid"])
            route = "/api/v1/identity/accounts/" + leg["uid"] + "/state"
            headers, payload = leg["admin_headers"], b'{"state":"DISABLED"}'
        headers = dict(headers, **{"Content-Type": "application/json"})
        with urllib.request.urlopen(urllib.request.Request(base + route, data=payload, headers=headers), timeout=15) as response:
            assert response.status == 204, "revocation action failed"
        # Re-read the session guard: logout/disable must deny a fresh request.
        try:
            response = urllib.request.urlopen(urllib.request.Request(base + leg["photos"], headers=leg["headers"]), timeout=15)
        except urllib.error.HTTPError as exc:
            assert exc.code in (401, 403), "revoked session produced an unrelated error"
            exc.close()
        else:
            response.close()
            raise AssertionError("revoked session still authorized a fresh stream")
        # Read production identity state after the mutation; ACK alone is not evidence.
        if leg["action"] == "disable":
            with urllib.request.urlopen(urllib.request.Request(base + "/api/v1/identity/accounts", headers=leg["admin_headers"]), timeout=15) as response:
                users = json.load(response)
            if isinstance(users, dict):
                users = users.get("items", users.get("accounts", users.get("users", [])))
            assert any(u.get("uid") == leg["uid"] and u.get("state") == "DISABLED" for u in users), "disabled state not observed"
        deadline = time.monotonic() + 15
        for stream in target:
            assert stream.ended.wait(max(0, deadline-time.monotonic())), "revoked stream stayed open"
            assert 0 < stream.count < stream.length, "stream completed naturally instead of being cut"
            assert stream.failure != "TimeoutError", "socket timeout cannot prove revocation"
        before = [s.count for s in control]
        deadline = time.monotonic() + 5
        while any(s.count <= n for s, n in zip(control, before)) and time.monotonic() < deadline:
            time.sleep(0.02)
        assert all(not s.ended.is_set() and s.count > n for s, n in zip(control, before)), "unrelated user stream was cancelled or stopped producing bytes"
        print("PASS", leg["action"], "media/photos closed before full length; other principal media/photos still producing bytes", flush=True)
    finally:
        for stream in streams:
            stream.close()
PY
remote_probe="/tmp/naslo-1ncg-stream-$ts.py"
cleanup() { ./vm exec "$node" "rm -f '$remote_probe'" || true; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
ip="$(./vm ip "$node")"
scp -q -i keys/nas-lab -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR "$build/probe.py" "naslab@$ip:$remote_probe"
./vm exec "$node" "python3 '$remote_probe' '$config'" | tee "$build/probe.log"
grep -q '^PASS logout ' "$build/probe.log"
grep -q '^PASS disable ' "$build/probe.log"
