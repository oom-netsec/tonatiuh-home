#!/bin/bash
# release-server.py (the get: cells' fake Release) must listen at once. http.server's HTTPServer asks socket.getfqdn() before
# it listens; in the test VM's isolated namespace that waits ~20 s on DNS where nsswitch puts dns before myhostname (Rocky,
# openSUSE), and get.sh found nothing on port 80 (verification 0.5c). Run here in a user and network namespace of its own (port 80
# without root), with a resolver that never answers.
set -u
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/release/latest/download"; echo sums >"$tmp/release/latest/download/SHA256SUMS"
cat >"$tmp/run.py" <<'EOF'
import os, runpy, socket, sys, time
socket.getfqdn = lambda *a: time.sleep(60) or "never"   # a resolver that never answers
sys.argv = [os.environ["SERVER"], sys.argv[1]]
runpy.run_path(sys.argv[0], run_name="__main__")
EOF
cat >"$tmp/get.py" <<'EOF'
import sys, time, urllib.request
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
for _ in range(50):
    try:
        print(opener.open("http://127.0.0.1/latest/download/SHA256SUMS", timeout=1).read().decode().strip()); sys.exit(0)
    except OSError:
        time.sleep(0.1)
sys.exit(1)
EOF
# shellcheck disable=SC2016  # expands in the namespace's bash
out=$(SERVER=$here/release-server.py timeout 20 unshare -rn bash -c '
  ip link set lo up || exit 2
  python3 -I "$1/run.py" "$1/release" 2>/dev/null & s=$!
  python3 -I "$1/get.py"; e=$?; kill $s 2>/dev/null; exit $e' _ "$tmp")
if [ "$out" = sums ]; then echo "  ✓ release-server.py answers within 5 s, without waiting on the resolver"; exit 0; fi
echo "  ✗ release-server.py did not answer within 5 s with a resolver that never answers (got «$out»)"; exit 1
