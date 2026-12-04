#!/bin/bash
# Ensaya el commit actual y deja el sello que desplegar.sh exige. Uso: ensayar.sh
# Todo corre desde un clon limpio de ESE commit: lo que alguien mueva en el árbol mientras tanto no entra ni se sella. Lo que no se puede correr, no se sella.
set -euo pipefail
# entorno limpio: ni SOLO_CASOS, ni DEJAR, ni ninguna otra variable de quien llama recorta o cambia el ensayo
if [ "${ENSAYO_LIMPIO:-}" != "$$" ]; then exec env -i ENSAYO_LIMPIO="$$" HOME="${HOME:-}" PATH="$PATH" USER="${USER:-}" LOGNAME="${LOGNAME:-}" LANG="${LANG:-C.UTF-8}" TERM="${TERM:-dumb}" XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-}" DBUS_SESSION_BUS_ADDRESS="${DBUS_SESSION_BUS_ADDRESS:-}" bash "$(readlink -f "$0")" "$@"; fi
unset ENSAYO_LIMPIO
RAIZ=$(readlink -f "$(dirname "$(readlink -f "$0")")/.."); cd "$RAIZ"
# shellcheck source=entorno.sh
source release/entorno.sh
[ -z "$(git status --porcelain)" ] || { echo "hay cambios sin commit: se ensaya un commit" >&2; exit 1; }
for x in podman docker node go python3 jq chromium-browser systemd-analyze; do
  command -v "$x" >/dev/null || { echo "falta $x: no se puede ensayar todo y sin eso no hay sello" >&2; exit 1; }; done
release/instalada.sh >/dev/null   # se ensaya la actualización desde lo que de verdad corre: si no se sabe, mejor ahora que al final
commit=$(git rev-parse HEAD); T=$(mktemp -d "$TONATIUH_CACHE/tmp/ensayo.XXXXXX")
# shellcheck source=pruebas/carriles.lib.sh
source release/pruebas/carriles.lib.sh; export CARRILES_D=$T
fin() { local c=$?; trap - EXIT INT TERM; detener_carriles; chmod -R u+w "${T:?}" 2>/dev/null || true; rm -rf "${T:?}"; exit "$c"; }
trap fin EXIT INT TERM
clonar() { git clone -q --no-hardlinks "$RAIZ" "$T/$1" && git -C "$T/$1" checkout -q --detach "$commit"; }
export ENSAYO=1   # nadie puede saltarse nada
clonar ci; (cd "$T/ci" && release/ci/todo.sh)   # la CI en la laptop: sin ella no hay sello
podman build -q --label proyecto=tonatiuh-producto -t tonatiuh-ensayo-pi "$T/ci/release/pruebas/pi" >/dev/null   # la misma para todos
# Tres carriles a la vez: no comparten Pi, red, puertos, clon ni temporales. Dentro de cada uno, en orden. Una roja en cualquiera detiene a los demás: no hay sello.
carril() { local n=$1; shift; clonar "$n"; lanzar "$n" "$T/$n/release/pruebas/carril.sh" "$T/$n" "$commit" "$@"; }   # nombre, carril de la Pi, pruebas…
exec 4>&1   # el avance de cada carril sale en vivo; el detalle, al final
carril aparte 1 "recuperar.sh" "retiro-pasos.sh" "respaldos.sh" "respaldo_unidad_test.sh" "host.sh" "front_real.sh"
carril cortes 2 "arranque-tardio.sh" "cortes.sh primero 0 0 0.1 0.3" "cortes.sh cambio 0.3 0.8 1.2 1.6 2.4 5 8" "despliegue.sh"
carril real 1 "actualizar.sh" "real.sh"
bien=; if esperar; then bien=1; fi
for n in aparte cortes real; do [ "$n" = "$ROJA" ] || { echo "=== carril $n: $(cat "$T/$n.fin" 2>/dev/null || echo 'no terminó')"; cat "$T/$n.log"; }; done
[ -n "$bien" ] || { echo "=== carril $ROJA (ROJO): $(cat "$T/$ROJA.fin" 2>/dev/null || echo 'no terminó')"; cat "$T/$ROJA.log"; echo "el carril $ROJA no salió verde: sin sello" >&2; exit 1; }
[ "$(git rev-parse HEAD)" = "$commit" ] || echo "aviso: mientras, el árbol pasó a otro commit; se sella el ensayado" >&2
mkdir -p "$RAIZ/release/salida"; echo "CI en la laptop y ensayo $(date -u +%Y-%m-%dT%H:%MZ)" >"$RAIZ/release/salida/ensayado-$commit"
echo "ensayado $commit en $((SECONDS / 60)) min"
