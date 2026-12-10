#!/bin/bash
# The installer and the tonatiuh CLI speak English by default and Spanish when LC_ALL, LC_MESSAGES or LANG starts with «es»
# (LC_ALL wins over LANG). Deleting the data is confirmed by typing «delete data» (or «borrar datos»).
source "$(dirname "$0")/common.sh"
echo "language"
plan() { env "$@" sh "$PKG/tonatiuh" instalar --plan 2>&1; }
setup debian-13
unset LANG; s=$(plan LANG=C); grep -q "install the engine with apt" <<<"$s" && grep -q "plan only: nothing was touched" <<<"$s" && ok "default (LANG=C): English" || fail "default: $s"
s=$(plan LANG=es_MX.UTF-8); grep -q "instalar el motor con apt" <<<"$s" && ok "LANG=es_MX: Spanish" || fail "LANG=es: $s"
s=$(plan LANG=en_US.UTF-8 LC_ALL=es_ES.UTF-8); grep -q "instalar el motor" <<<"$s" && ok "LC_ALL=es wins over LANG=en" || fail "LC_ALL=es: $s"
s=$(plan LANG=es_MX.UTF-8 LC_ALL=en_US.UTF-8); grep -q "install the engine" <<<"$s" && ok "LC_ALL=en wins over LANG=es" || fail "LC_ALL=en: $s"
# an error in English, and the question
setup debian-13; with_docker; printf '  0: 00000000:01BB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' >>"$SYS/proc/net/tcp"
s=$(env LANG=C sh "$PKG/tonatiuh" instalar --si 2>&1); grep -q "port 443/tcp is already in use: use --https-port" <<<"$s" && grep -q "Nothing was touched." <<<"$s" && ok "an error, in English" || fail "error: $s"
setup debian-13; with_docker; : >"$TONATIUH_TTY"
s=$(env LANG=C sh "$PKG/tonatiuh" instalar --cortafuegos no 2>&1); grep -q "Continue? \[y/N\]" <<<"$s" && ok "the question, in English: Continue? [y/N]" || fail "question: $s"
# uninstall with --borrar-datos, confirmed in English
setup debian-13; with_docker; tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1
echo "delete data" >"$TONATIUH_TTY"; s=$(env LANG=C sh "$PKG/tonatiuh" desinstalar --si --borrar-datos 2>&1)
grep -q "Uninstalled, data included." <<<"$s" && [ ! -e "$ROOT" ] && ok "«delete data» confirms, in English" || fail "uninstall: $s"
s=$(env LANG=C sh "$PKG/tonatiuh" bogus 2>&1); grep -q "^Usage: tonatiuh install" <<<"$s" && ok "usage, in English" || fail "usage: $s"
finish "language"
