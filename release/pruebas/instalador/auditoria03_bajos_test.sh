#!/bin/bash
# Audit 0.3, the installer's low findings that are fixed in 0.3 (the rest are in docs/estado/release.md with their reason).
source "$(dirname "$0")/comun.sh"
cd "$tmp" || exit 1
echo "audit 0.3: installer (low)"
# uninstalling after a cut is what the installer recommends, also for an installation with --raiz
preparar debian-13; con_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "install failed"
TONATIUH_RAIZ=/opt/otra-que-no-es tonatiuh desinstalar --si --raiz "$RAIZ" >"$tmp/s" 2>&1
grep -q "^Desinstalado" "$tmp/s" && [ ! -e "$SIS/usr/local/bin/tonatiuh" ] && [ ! -e "$RAIZ/tonatiuh.env" ] && bien "desinstalar --raiz" || mal "desinstalar --raiz: $(tail -2 "$tmp/s")"
# a suggested port is always a valid one
preparar debian-13; con_docker
echo "   0: 00000000:EA60 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0000000000000000 100 0 0 10 0" >"$SIS/proc/net/tcp"
tonatiuh instalar --si --cortafuegos no --puerto-https 60000 >"$tmp/s" 2>&1
n=$(sed -n 's/.*--puerto-https \([0-9]*\).*/\1/p' "$tmp/s" | head -1)
[ -n "$n" ] && [ "$n" -ge 1 ] && [ "$n" -le 65535 ] && [ "$n" != 60000 ] && bien "port 60000 taken: suggests $n" || mal "suggests «$n»: $(grep puerto-https "$tmp/s")"
# a link planted next to a file the installer writes is never followed
preparar debian-13; con_docker; mkdir -p "$RAIZ"; /usr/bin/ln -s "$tmp/victima" "$RAIZ/tonatiuh.env.nuevo"
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "install with a planted link failed"
[ ! -e "$tmp/victima" ] && grep -q '^TONATIUH_VERSION=' "$RAIZ/tonatiuh.env" && bien "a planted link is not followed" || mal "followed the planted link"
# a cut download of Docker's key is fetched again
preparar debian-12; : >"$ESTADO/paquetes"
falso curl 'o=; while [ $# -gt 0 ]; do [ "$1" = -o ] && o=$2; shift; done; echo "a medias" >"$o"; exit 18'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 && mal "a cut download should fail"
[ ! -e "$SIS/etc/apt/keyrings/docker.asc" ] && bien "a cut download of docker.asc leaves no key behind" || mal "left a half key: $(cat "$SIS/etc/apt/keyrings/docker.asc")"
# an empty manifest: nothing to undo, and it says so
preparar debian-13; mkdir -p "$RAIZ"; printf '{"version": "0.1.0", "cosas": [\n]}\n' >"$RAIZ/instalacion.json"
tonatiuh desinstalar --si >"$tmp/s" 2>&1
grep -q 'nada que deshacer' "$tmp/s" && ! grep -q 'Desinstalado' "$tmp/s" && bien "empty manifest: nothing to undo" || mal "empty manifest: $(cat "$tmp/s")"
# systemd waits for the ejecutor's 130 s grace when stopping
preparar debian-13; con_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "install failed"
grep -q '^TimeoutStopSec=150$' "$SIS/etc/systemd/system/tonatiuh.service" && bien "TimeoutStopSec=150 (ejecutor: 130 s)" || mal "no TimeoutStopSec"
# a dependency the user marked as manual is theirs: never marked auto nor removed
preparar debian-13; : >"$ESTADO/paquetes"; falso sleep 'exit 0'
falso apt-get 'case "$1" in install) p=${*: -1}; printf "%s\ndep-de-%s\n" "$p" "$p" >>"$ESTADO/paquetes"; [ "$p" = docker.io ] && echo 27.3.1 >"$ESTADO/docker";; purge) shift 2; for p in "$@"; do grep -vx "$p" "$ESTADO/paquetes" >"$ESTADO/p2"; mv "$ESTADO/p2" "$ESTADO/paquetes"; done;;
  -s) for p in $(cat "$ESTADO/auto" 2>/dev/null); do grep -qx "$p" "$ESTADO/paquetes" && echo "Remv $p [1.0]"; done;; esac; exit 0'
falso apt-mark 'case "$1" in auto) shift; printf "%s\n" "$@" >>"$ESTADO/auto";; showmanual) echo dep-de-docker.io;; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "install failed"
: >"$LOG"; tonatiuh desinstalar --si >/dev/null 2>&1
grep -qx dep-de-docker.io "$ESTADO/paquetes" && ! grep -qx dep-de-docker.io "$ESTADO/auto" 2>/dev/null && bien "a dependency marked manual stays" || mal "touched a manual package: $(cat "$ESTADO/auto" 2>/dev/null)"
fin "audit 0.3: installer (low)"
