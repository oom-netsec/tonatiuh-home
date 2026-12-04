#!/bin/bash
# La interfaz contra el núcleo, el recolector y el ejecutor de verdad de este repo, con aparatos de mentira. Uso: npm run real [-- argumentos de playwright]
# Todo corre en un espacio de red propio, sin salida: ni la casa ni internet existen ahí dentro (ni para los servicios ni para Chromium),
# (BACKEND=carpeta ensaya con otro backend)
# y en uno de procesos: al terminar, por lo que sea, no queda nada corriendo. Las IP son de documentación. Claves y PIN, al azar cada vez.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/.."
if [ "${1:-}" = --dentro ]; then
  shift
  ip link set lo up
  for i in 1 2 3 4 5 10 50 51 52 71 76 99; do ip addr add "192.0.2.$i/32" dev lo; done # las demás no contestan
  ip addr add 1.1.1.1/32 dev lo
  ip route add unreachable default metric 1 # y se sabe al momento
  echo "0 0" >/proc/sys/net/ipv4/ping_group_range
  printf '127.0.0.1 localhost us.mqtt.bambulab.com api.bambulab.com public-cdn.bblmw.com\n' >"$ENSAYO/hosts"
  mount --bind "$ENSAYO/hosts" /etc/hosts
  exec node_modules/.bin/playwright test -c playwright.real.config.ts "$@"
fi
# shellcheck source=../../release/entorno.sh
source ../release/entorno.sh
command -v go >/dev/null || { echo "real: falta go" >&2; exit 1; }
BACKEND=$(readlink -f "${BACKEND:-../backend}") # otra carpeta backend/ para ensayar antes de integrarla
ENSAYO=$(mktemp -d "${TMPDIR:-/tmp}/tona.XXXXXX"); export ENSAYO # corto: ahí van los sockets
trap 'rm -rf "$ENSAYO"' EXIT
printf '{"Replace":{"%s/cmd/equipos/main.go":"%s/ensayo/equipos.go"}}' "$BACKEND" "$PWD" >"$ENSAYO/overlay.json"
(cd "$BACKEND" && go build -mod=readonly -overlay "$ENSAYO/overlay.json" -o "$ENSAYO/bin/" ./cmd/nucleo ./cmd/recolector ./cmd/ejecutor ./cmd/equipos)
[ -n "${SIN_COMPILAR:-}" ] || npm run build >"$ENSAYO/build.log" 2>&1 || { cat "$ENSAYO/build.log"; exit 1; }
unshare -rmnpf --kill-child --mount-proc bash ensayo/real.sh --dentro "$@"
