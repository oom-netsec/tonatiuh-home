#!/bin/bash
# tonatiuh archive: asks the core for an encrypted copy now (the file «request» in archives/, the core's, 0600) and says where it will be.
# Without age recipients in core.json the core makes no copies (never in the clear): it says so and touches nothing.
source "$(dirname "$0")/common.sh"
echo "archive"
setup debian-13; with_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "install failed"
: >"$LOG"
tonatiuh copiar >"$tmp/s" 2>&1 && fail "without recipients it should stop"
[ ! -e "$ROOT/archives/request" ] && grep -q 'recipients' "$tmp/s" && ok "without age recipients: says so, asks for nothing" || fail "no recipients: $(cat "$tmp/s")"
sed -i 's|"recipients": \[\]|"recipients": ["age1test"]|' "$ROOT/config/core.json"
tonatiuh copiar >"$tmp/s" 2>&1 || fail "copiar failed: $(cat "$tmp/s")"
[ -f "$ROOT/archives/request" ] && [ "$(stat -c %a "$ROOT/archives/request")" = 600 ] && grep -qx "chown 2001:2001 $ROOT/archives/request" "$LOG" &&
  ok "archives/request: the core's, 0600" || fail "request: $(stat -c %a "$ROOT/archives/request" 2>/dev/null) $(grep chown "$LOG")"
grep -qF "$ROOT/archives/" "$tmp/s" && grep -q '.tar.gz.age' "$tmp/s" && ok "says where the copy will be" || fail "where: $(cat "$tmp/s")"
LANG=C.UTF-8 tonatiuh copiar >"$tmp/s" 2>&1; grep -qi 'already asked' "$tmp/s" && ok "asked twice: says it is already asked (in English by default)" || fail "twice: $(cat "$tmp/s")"
finish archive
