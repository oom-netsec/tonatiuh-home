#!/bin/bash
# 0.4 (design §A.6, glossary «CLI commands», «CLI flags», «environment variables»): the CLI's commands, flags and environment
# variables are English; the Spanish ones keep working as hidden aliases until 1.0, and when both variables are set the English
# one wins. Usage and messages name only the English ones.
source "$(dirname "$0")/common.sh"
echo "English CLI"
en() { env LANG=C sh "$PAQ/tonatiuh" "$@" 2>&1; }

preparar debian-13; con_docker
s=$(en install --plan); grep -q "plan only: nothing was touched" <<<"$s" && bien "install --plan" || mal "install --plan: $s"
s=$(en instalar --plan); grep -q "plan only: nothing was touched" <<<"$s" && bien "instalar --plan: the Spanish command still works" || mal "instalar: $s"

s=$(en nada)
for c in install uninstall status logs recover limit create-admin backup archive update; do
  grep -qE "(^| |\| )$c( |$)" <<<"$s" || mal "usage lacks «$c»: $s"
done
grep -qE '\b(instalar|desinstalar|estado|registro|recuperar|limitar|crear-admin|respaldar|copiar|actualizar)\b|--(si|raiz|puerto|cortafuegos|borrar)' <<<"$s" &&
  mal "usage still names Spanish commands or flags: $s" || bien "usage names only the English commands and flags"

r=$SIS/opt/otra
s=$(en install --plan --root "$r" --https-port 8443 --http-port 8080 --syslog-port 5515 --webrtc-port 8556 --mqtt-port 1884 \
  --agents-mqtt-port 8884 --firewall no --avahi no --limit no)
grep -q "root: $r" <<<"$s" && grep -q "plan only" <<<"$s" && bien "every English install flag is accepted" || mal "English flags: $s"
s=$(en install --plan --raiz "$r" --puerto-https 8443 --puerto-http 8080 --puerto-syslog 5515 --puerto-webrtc 8556 --puerto-mqtt 1884 \
  --puerto-mqtt-agentes 8884 --cortafuegos no --avahi no --limitar no)
grep -q "root: $r" <<<"$s" && grep -q "plan only" <<<"$s" && bien "the Spanish install flags still work" || mal "Spanish flags: $s"
s=$(en install --plan --firewall yes --avahi yes --limit yes); grep -q "plan only" <<<"$s" && bien "yes/no values (si/no still accepted)" || mal "yes: $s"

s=$(en install --plan --https-port 99999); grep -q -- "--https-port 99999: the port must be" <<<"$s" && bien "a bad port is reported with the English flag" || mal "bad port: $s"
printf '  0: 00000000:01BB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' >>"$SIS/proc/net/tcp"
s=$(en install --yes); grep -q "port 443/tcp is already in use: use --https-port" <<<"$s" && bien "a busy port suggests the English flag" || mal "busy port: $s"

# environment: the English name, the Spanish one as an alias, English wins
preparar debian-13; con_docker
r1=$SIS/opt/en r2=$SIS/opt/es
s=$(env -u TONATIUH_RAIZ TONATIUH_ROOT="$r1" LANG=C sh "$PAQ/tonatiuh" install --plan 2>&1); grep -q "root: $r1" <<<"$s" && bien "TONATIUH_ROOT" || mal "TONATIUH_ROOT: $s"
s=$(env -u TONATIUH_ROOT TONATIUH_RAIZ="$r2" LANG=C sh "$PAQ/tonatiuh" install --plan 2>&1); grep -q "root: $r2" <<<"$s" && bien "TONATIUH_RAIZ still works" || mal "TONATIUH_RAIZ: $s"
s=$(env TONATIUH_ROOT="$r1" TONATIUH_RAIZ="$r2" LANG=C sh "$PAQ/tonatiuh" install --plan 2>&1); grep -q "root: $r1" <<<"$s" && bien "with both, TONATIUH_ROOT wins" || mal "both: $s"
s=$(env -u TONATIUH_SISTEMA TONATIUH_SYSROOT="$SIS" LANG=C sh "$PAQ/tonatiuh" install --plan 2>&1); grep -q "plan only" <<<"$s" && bien "TONATIUH_SYSROOT (tests' system root)" || mal "TONATIUH_SYSROOT: $s"

# the other commands answer to both names (uninstall, with its flags, on a real fake install)
preparar debian-13; con_docker; tonatiuh install --yes --firewall no >/dev/null 2>&1
[ -f "$RAIZ/tonatiuh.env" ] && bien "install --yes --firewall no installs" || mal "install --yes did not install"
s=$(en status); grep -q "Tonatiuh 0.1.0 in" <<<"$s" && bien "status" || mal "status: $s"
s=$(en estado); grep -q "Tonatiuh 0.1.0 in" <<<"$s" && bien "estado still works" || mal "estado: $s"
echo "delete data" >"$TONATIUH_TTY"; s=$(en uninstall --yes --delete-data)
grep -q "Uninstalled, data included." <<<"$s" && [ ! -e "$RAIZ" ] && bien "uninstall --yes --delete-data" || mal "uninstall: $s"
fin "English CLI"
