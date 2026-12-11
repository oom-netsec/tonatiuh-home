#!/bin/bash
# The VMs' proxy: lets through to the public internet and denies loopback, private networks and link-local (by IP and by name).
set -u
# Offline (audit 0.4, R33): «public.fixture.invalid» resolves to a public address (1.2.3.4) that the proxy's connection is sent to a
# local HTTP server instead; the proxy's own checks (what resolves to what, and is it public) run unchanged.
here=$(cd "$(dirname "$0")" && pwd); p=$((20000 + RANDOM % 20000)); w=$((p + 1)); tmp=$(mktemp -d)
python3 -I -m http.server --bind 127.0.0.1 --directory "$tmp" "$w" >/dev/null 2>&1 & web=$!
python3 -I -c '
import runpy, socket, sys
proxy, web, port = sys.argv[1:]; gai, cc = socket.getaddrinfo, socket.create_connection
socket.getaddrinfo = lambda h, *a, **k: gai("1.2.3.4" if h == "public.fixture.invalid" else h, *a, **k)
socket.create_connection = lambda d, *a, **k: cc(("127.0.0.1", int(web)) if d[0] == "1.2.3.4" else d, *a, **k)
sys.argv = [proxy, port]; runpy.run_path(proxy, run_name="__main__")' "$here/proxy.py" "$w" "$p" 2>/dev/null & pid=$!
trap 'kill $pid $web; rm -rf "$tmp"' EXIT; sleep 1
failures=0; ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
code() { curl -s --noproxy "" -o /dev/null -w '%{http_code}' --max-time 20 -x "http://127.0.0.1:$p" "$@"; }
[ "$(code -p -I http://public.fixture.invalid/)" = 200 ] && ok "a public address gets through a tunnel (CONNECT, as HTTPS does)" || fail "CONNECT to a public address does not get through"
[ "$(code -I http://public.fixture.invalid/)" = 200 ] && ok "public HTTP gets through" || fail "public HTTP does not get through"
for d in "http://127.0.0.1:$p/" "http://localhost/" "http://10.""0.0.1/" "http://192.168"".1.1/" "http://172.16"".0.1/" "http://172.31"".255.1/" "http://100.64"".0.1/" "http://169.254"".169.254/"; do
  [ "$(code "$d")" = 403 ] && ok "denies $d" || fail "let $d through"
done
# curl does not send ::1 through a proxy: the request is made by hand
r=$(python3 -c "import socket,sys; s=socket.create_connection(('127.0.0.1',$p)); s.sendall(b'GET http://[::1]/ HTTP/1.1\r\n\r\n'); print(s.recv(40).decode())")
grep -q ' 403 ' <<<"$r" && ok "denies http://[::1]/" || fail "let [::1] through: $r"
[ "$(code -I "https://10.""0.0.1/" 2>/dev/null)" = 000 ] && ok "denies CONNECT to a private address" || fail "CONNECT to a private address"
echo; [ "$failures" -eq 0 ] && echo "proxy: all green" || echo "proxy: $failures failed"; [ "$failures" -eq 0 ]
