#!/bin/bash
# On a Pi flashed with the SD image, «tonatiuh estado» repeats the first-run note (/boot/firmware): the code and the
# fingerprint, or why the install failed, even if Tonatiuh is not installed yet.
source "$(dirname "$0")/common.sh"
echo "status with the SD image"
setup debian-13; mkdir -p "$SYS/boot/firmware"
printf 'Tonatiuh 9.9.9: la instalación falló; se vuelve a intentar sola.\n\ntonatiuh: el motor no contesta\n' >"$SYS/boot/firmware/tonatiuh-first-run.txt"
tonatiuh estado >"$tmp/s" 2>&1
grep -q 'la instalación falló' "$tmp/s" && grep -q 'el motor no contesta' "$tmp/s" && ok "not installed, it repeats why it failed" || fail "status: $(cat "$tmp/s")"
setup debian-13; mkdir -p "$SYS/boot/firmware"; with_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1
printf 'Tonatiuh 9.9.9\nOne-time code / Código de un uso:   QWERTY23\n' >"$SYS/boot/firmware/tonatiuh-first-run.txt"; echo QWERTY23 >"$ROOT/data/first-run.txt"
tonatiuh estado >"$tmp/s" 2>&1; grep -q 'QWERTY23' "$tmp/s" && ok "installed, it repeats it too" || fail "status: $(cat "$tmp/s")"
setup debian-13; with_docker; tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1
tonatiuh estado >"$tmp/s" 2>&1 && ! grep -q 'primer-arranque.txt' "$tmp/s" && ok "without the SD image, none of that" || fail "status: $(cat "$tmp/s")"
# the code was already used (the core deletes it when the wizard finishes) or expired (24 h): status does not repeat it
setup debian-13; mkdir -p "$SYS/boot/firmware"; with_docker; tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1
printf 'Tonatiuh 9.9.9\nOne-time code / Código de un uso:   QWERTY23\n' >"$SYS/boot/firmware/tonatiuh-first-run.txt"
tonatiuh estado >"$tmp/s" 2>&1; ! grep -q 'QWERTY23' "$tmp/s" && grep -q 'ya se usó' "$tmp/s" && ok "with the code used, it does not repeat it" || fail "used: $(grep -i 'code\|código' "$tmp/s")"
echo QWERTY23 >"$ROOT/data/first-run.txt"; printf '{"hash":"x","created":%s,"terminado":false}\n' "$(( $(date +%s) - 25 * 3600 ))" >"$ROOT/data/first-run.json"
tonatiuh estado >"$tmp/s" 2>&1; ! grep -q 'QWERTY23' "$tmp/s" && grep -q 'venció' "$tmp/s" && ok "with the code expired (more than 24 h), it does not repeat it" || fail "expired: $(grep -i 'code\|código' "$tmp/s")"
printf '{"hash":"x","created":%s,"terminado":false}\n' "$(date +%s)" >"$ROOT/data/first-run.json"
tonatiuh estado >"$tmp/s" 2>&1; grep -q 'QWERTY23' "$tmp/s" && ok "with the code still valid, it gives it" || fail "valid: $(cat "$tmp/s")"
finish "status with the SD image"
