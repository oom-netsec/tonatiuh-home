#!/bin/bash
# tonatiuh archive: asks the core for an encrypted copy now (the file «request» in archives/, the core's, 0600) and says where it will be.
# Without age recipients in core.json the core makes no copies (never in the clear): it says so and touches nothing.
source "$(dirname "$0")/common.sh"
echo "copiar"
preparar debian-13; con_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "install failed"
: >"$LOG"
tonatiuh copiar >"$tmp/s" 2>&1 && mal "without recipients it should stop"
[ ! -e "$RAIZ/archives/request" ] && grep -q 'recipients' "$tmp/s" && bien "without age recipients: says so, asks for nothing" || mal "no recipients: $(cat "$tmp/s")"
sed -i 's|"recipients": \[\]|"recipients": ["age1prueba"]|' "$RAIZ/config/core.json"
tonatiuh copiar >"$tmp/s" 2>&1 || mal "copiar failed: $(cat "$tmp/s")"
[ -f "$RAIZ/archives/request" ] && [ "$(stat -c %a "$RAIZ/archives/request")" = 600 ] && grep -qx "chown 2001:2001 $RAIZ/archives/request" "$LOG" &&
  bien "archives/request: the core's, 0600" || mal "pedir: $(stat -c %a "$RAIZ/archives/request" 2>/dev/null) $(grep chown "$LOG")"
grep -qF "$RAIZ/archives/" "$tmp/s" && grep -q '.tar.gz.age' "$tmp/s" && bien "says where the copy will be" || mal "where: $(cat "$tmp/s")"
LANG=C.UTF-8 tonatiuh copiar >"$tmp/s" 2>&1; grep -qi 'already asked' "$tmp/s" && bien "asked twice: says it is already asked (in English by default)" || mal "twice: $(cat "$tmp/s")"
fin copiar
