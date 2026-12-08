#!/bin/bash
# The installer and the tonatiuh CLI speak English by default and Spanish when LC_ALL, LC_MESSAGES or LANG starts with «es»
# (LC_ALL wins over LANG). Deleting the data is confirmed by typing «delete data» (or «borrar datos»).
source "$(dirname "$0")/comun.sh"
echo "language"
plan() { env "$@" sh "$PAQ/tonatiuh" instalar --plan 2>&1; }
preparar debian-13
unset LANG; s=$(plan LANG=C); grep -q "install the engine with apt" <<<"$s" && grep -q "plan only: nothing was touched" <<<"$s" && bien "default (LANG=C): English" || mal "default: $s"
s=$(plan LANG=es_MX.UTF-8); grep -q "instalar el motor con apt" <<<"$s" && bien "LANG=es_MX: Spanish" || mal "LANG=es: $s"
s=$(plan LANG=en_US.UTF-8 LC_ALL=es_ES.UTF-8); grep -q "instalar el motor" <<<"$s" && bien "LC_ALL=es wins over LANG=en" || mal "LC_ALL=es: $s"
s=$(plan LANG=es_MX.UTF-8 LC_ALL=en_US.UTF-8); grep -q "install the engine" <<<"$s" && bien "LC_ALL=en wins over LANG=es" || mal "LC_ALL=en: $s"
# an error in English, and the question
preparar debian-13; con_docker; printf '  0: 00000000:01BB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' >>"$SIS/proc/net/tcp"
s=$(env LANG=C sh "$PAQ/tonatiuh" instalar --si 2>&1); grep -q "port 443/tcp is already in use: use --puerto-https" <<<"$s" && grep -q "Nothing was touched." <<<"$s" && bien "an error, in English" || mal "error: $s"
preparar debian-13; con_docker; : >"$TONATIUH_TTY"
s=$(env LANG=C sh "$PAQ/tonatiuh" instalar --cortafuegos no 2>&1); grep -q "Continue? \[y/N\]" <<<"$s" && bien "the question, in English: Continue? [y/N]" || mal "question: $s"
# uninstall with --borrar-datos, confirmed in English
preparar debian-13; con_docker; tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1
echo "delete data" >"$TONATIUH_TTY"; s=$(env LANG=C sh "$PAQ/tonatiuh" desinstalar --si --borrar-datos 2>&1)
grep -q "Uninstalled, data included." <<<"$s" && [ ! -e "$RAIZ" ] && bien "«delete data» confirms, in English" || mal "uninstall: $s"
s=$(env LANG=C sh "$PAQ/tonatiuh" nada 2>&1); grep -q "^Usage: tonatiuh instalar" <<<"$s" && bien "usage, in English" || mal "usage: $s"
fin "language"
