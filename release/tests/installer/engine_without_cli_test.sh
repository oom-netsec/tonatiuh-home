#!/bin/bash
# El motor quedó instalado pero sin lo que hace falta (Debian 13 sin docker-cli, o sin compose): el instalador se detiene con
# un error que dice qué falta, y no sigue a medias (no carga imágenes ni escribe la configuración).
source "$(dirname "$0")/common.sh"
echo "motor sin CLI"
caso() { # nombre, lo que debe decir el error
  falso sleep 'exit 0'
  if tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1; then mal "$1: siguió como si nada"; return; fi
  grep -qF "$2" "$tmp/s" && bien "$1: «$2»" || mal "$1: $(grep tonatiuh: "$tmp/s")"
  ! grep -q '^docker load' "$LOG" && [ ! -e "$RAIZ/compose.yml" ] && bien "$1: no siguió a medias" || mal "$1: siguió a medias"
}
preparar debian-13; rm -f "$FALSOS/docker"   # apt instala docker.io, pero la orden docker no aparece
caso "sin la orden docker" "no está la orden docker"
preparar debian-13; con_docker 27.3.1   # el demonio contesta, pero compose no
falso docker 'case "$1 ${2:-}" in "version "*) cat "$ESTADO/docker";; "compose version") exit 1;; esac; exit 0'
rm -f "$ESTADO/docker"; falso apt-get 'case "$1" in install) echo 27.3.1 >"$ESTADO/docker";; esac; exit 0'
caso "sin compose" "falta «docker compose»"
fin "motor sin CLI"
