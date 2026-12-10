#!/bin/bash
# 0.4 (design §A.6, glossary «CLI commands», «CLI flags», «environment variables»): the CLI's commands, flags and environment
# variables are English; the Spanish ones keep working as hidden aliases until 1.0, and when both variables are set the English
# one wins. Usage and messages name only the English ones.
source "$(dirname "$0")/common.sh"
echo "English CLI"
en() { env LANG=C sh "$PKG/tonatiuh" "$@" 2>&1; }

setup debian-13; with_docker
s=$(en install --plan); grep -q "plan only: nothing was touched" <<<"$s" && ok "install --plan" || fail "install --plan: $s"
s=$(en instalar --plan); grep -q "plan only: nothing was touched" <<<"$s" && ok "instalar --plan: the Spanish command still works" || fail "instalar: $s"

s=$(en bogus)
for c in install uninstall status logs recover limit create-admin backup archive update; do
  grep -qE "(^| |\| )$c( |$)" <<<"$s" || fail "usage lacks «$c»: $s"
done
grep -qE '\b(instalar|desinstalar|estado|registro|recuperar|limitar|crear-admin|respaldar|copiar|actualizar)\b|--(si|raiz|puerto|cortafuegos|borrar)' <<<"$s" &&
  fail "usage still names Spanish commands or flags: $s" || ok "usage names only the English commands and flags"

r=$SYS/opt/other
s=$(en install --plan --root "$r" --https-port 8443 --http-port 8080 --syslog-port 5515 --webrtc-port 8556 --mqtt-port 1884 \
  --agents-mqtt-port 8884 --firewall no --avahi no --limit no)
grep -q "root: $r" <<<"$s" && grep -q "plan only" <<<"$s" && ok "every English install flag is accepted" || fail "English flags: $s"
s=$(en install --plan --raiz "$r" --puerto-https 8443 --puerto-http 8080 --puerto-syslog 5515 --puerto-webrtc 8556 --puerto-mqtt 1884 \
  --puerto-mqtt-agentes 8884 --cortafuegos no --avahi no --limitar no)
grep -q "root: $r" <<<"$s" && grep -q "plan only" <<<"$s" && ok "the Spanish install flags still work" || fail "Spanish flags: $s"
s=$(en install --plan --firewall yes --avahi yes --limit yes); grep -q "plan only" <<<"$s" && ok "yes/no values (si/no still accepted)" || fail "yes: $s"

s=$(en install --plan --https-port 99999); grep -q -- "--https-port 99999: the port must be" <<<"$s" && ok "a bad port is reported with the English flag" || fail "bad port: $s"
printf '  0: 00000000:01BB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' >>"$SYS/proc/net/tcp"
s=$(en install --yes); grep -q "port 443/tcp is already in use: use --https-port" <<<"$s" && ok "a busy port suggests the English flag" || fail "busy port: $s"

# environment: the English name, the Spanish one as an alias, English wins
setup debian-13; with_docker
r1=$SYS/opt/en r2=$SYS/opt/es
s=$(env -u TONATIUH_RAIZ TONATIUH_ROOT="$r1" LANG=C sh "$PKG/tonatiuh" install --plan 2>&1); grep -q "root: $r1" <<<"$s" && ok "TONATIUH_ROOT" || fail "TONATIUH_ROOT: $s"
s=$(env -u TONATIUH_ROOT TONATIUH_RAIZ="$r2" LANG=C sh "$PKG/tonatiuh" install --plan 2>&1); grep -q "root: $r2" <<<"$s" && ok "TONATIUH_RAIZ still works" || fail "TONATIUH_RAIZ: $s"
s=$(env TONATIUH_ROOT="$r1" TONATIUH_RAIZ="$r2" LANG=C sh "$PKG/tonatiuh" install --plan 2>&1); grep -q "root: $r1" <<<"$s" && ok "with both, TONATIUH_ROOT wins" || fail "both: $s"
s=$(env -u TONATIUH_SISTEMA TONATIUH_SYSROOT="$SYS" LANG=C sh "$PKG/tonatiuh" install --plan 2>&1); grep -q "plan only" <<<"$s" && ok "TONATIUH_SYSROOT (tests' system root)" || fail "TONATIUH_SYSROOT: $s"

# the other commands answer to both names (uninstall, with its flags, on a real fake install)
setup debian-13; with_docker; tonatiuh install --yes --firewall no >/dev/null 2>&1
[ -f "$ROOT/tonatiuh.env" ] && ok "install --yes --firewall no installs" || fail "install --yes did not install"
s=$(en status); grep -q "Tonatiuh 0.1.0 in" <<<"$s" && ok "status" || fail "status: $s"
s=$(en estado); grep -q "Tonatiuh 0.1.0 in" <<<"$s" && ok "estado still works" || fail "estado: $s"
echo "delete data" >"$TONATIUH_TTY"; s=$(en uninstall --yes --delete-data)
grep -q "Uninstalled, data included." <<<"$s" && [ ! -e "$ROOT" ] && ok "uninstall --yes --delete-data" || fail "uninstall: $s"
finish "English CLI"
