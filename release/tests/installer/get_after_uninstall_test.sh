#!/bin/bash
# Verification 0.5 VT1: get.sh and «tonatiuh install» decide «installed» on the same record, the manifest's «done». With the real
# CLI on the fake system: after a default uninstall (the data kept) get.sh installs again over that data, a cut install is carried
# on, never called «up to date», and only a finished install is.
PY=$(command -v python3); CURL=$(command -v curl)   # before the harness narrows PATH to its fakes
source "$(dirname "$0")/common.sh"
echo "get.sh after uninstall"
setup debian-13; with_docker
printf '#!/bin/sh\nexec %s "$@"\n' "$CURL" >"$FAKES/curl"; fake id '[ "$1" = -u ] && echo 0 || exec /usr/bin/id "$@"'   # get.sh downloads for real, and runs as root
# the harness's package as a signed Release (a test key) over local http, and get.sh made for it, as get_test.sh does
ssh-keygen -q -t ed25519 -N '' -C test -f "$tmp/key"
rel=$tmp/www/r/download/v0.1.0; mkdir -p "$rel"
cp -r "$PKG" "$tmp/0.1.0"; tar -C "$tmp" -czf "$rel/tonatiuh-0.1.0.tar.gz" 0.1.0; (cd "$rel" && sha256sum tonatiuh-0.1.0.tar.gz >SHA256SUMS)
for f in tonatiuh-0.1.0.tar.gz SHA256SUMS; do ssh-keygen -q -Y sign -f "$tmp/key" -n tonatiuh-release "$rel/$f"; done
mkdir -p "$tmp/www/r/latest"; cp -r "$rel" "$tmp/www/r/latest/download"
port=$("$PY" -I -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
(cd "$tmp/www" && exec "$PY" -I -m http.server --bind 127.0.0.1 "$port" >/dev/null 2>&1) & srv=$!
trap 'kill "$srv" 2>/dev/null; chmod -R u+w "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT
for _ in $(seq 50); do "$CURL" -fs "http://127.0.0.1:$port/r/latest/download/SHA256SUMS" >/dev/null && break; sleep 0.1; done
"$REPO/release/tools/get-for.sh" "$REPO/release/get.sh" "$tmp/key.pub" "http://127.0.0.1:$port/r" 0.1.0 >"$tmp/get.sh"   # its own release: 0.1.0 || fail "get-for.sh failed"
get() { s=$(LANG=C.UTF-8 TONATIUH_ROOT=$ROOT sh "$tmp/get.sh" --yes --firewall no 2>&1 </dev/null); rc=$?; }
finished() { grep -q '"type": "done", "value": "complete"' "$ROOT/install.json"; }

get
[ "$rc" = 0 ] && grep -q 'Ready: https://' <<<"$s" && finished && ok "a fresh machine: get.sh installs" || fail "fresh ($rc): $(tail -3 <<<"$s")"
get
[ "$rc" = 0 ] && grep -q 'up to date' <<<"$s" && ok "installed, the same version: up to date" || fail "installed ($rc): $(tail -2 <<<"$s")"
# a default uninstall keeps the data and leaves a manifest of it (no «done» record): get.sh installs over it, as install does
echo "household data" >"$ROOT/data/operations.db"
sh "$ROOT/tonatiuh" uninstall --yes >"$tmp/u" 2>&1 </dev/null || fail "uninstall: $(tail -2 "$tmp/u")"
[ -f "$ROOT/install.json" ] && ! finished || fail "(the uninstall did not leave the kept data's manifest)"
get
[ "$rc" = 0 ] && grep -q 'Ready: https://' <<<"$s" && finished && [ "$(cat "$ROOT/data/operations.db")" = "household data" ] &&
  ok "after a default uninstall: get.sh installs again, over the data it kept" || fail "after uninstall ($rc): $(tail -3 <<<"$s")"
# a cut install (no «done» record): carried on, not «up to date»
grep -v '"type": "done"' "$ROOT/install.json" >"$tmp/m" && cp "$tmp/m" "$ROOT/install.json"
get
[ "$rc" = 0 ] && ! grep -q 'up to date' <<<"$s" && grep -q 'Ready: https://' <<<"$s" && finished &&
  ok "a cut install of the same version: get.sh carries it on, never «up to date»" || fail "cut install ($rc): $(tail -3 <<<"$s")"
finish "get.sh after uninstall"
