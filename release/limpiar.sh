#!/bin/bash
# Limpia SOLO lo de Tonatiuh en la laptop: cachés propias por encima de su tope, temporales viejos, versiones construidas y compilados
# de más de 7 días, e imágenes sin uso con etiqueta proyecto=tonatiuh-producto. Uso: limpiar.sh [--ver]   (--ver solo dice qué haría)
# Todo lo que borra está en una lista cerrada, se resuelve a su ruta real y se comprueba que esté dentro de lo nuestro.
set -euo pipefail
case "${HOME:-}" in /?*) ;; *) echo "HOME vacío o raro: no se limpia nada" >&2; exit 1;; esac
# shellcheck source=entorno.sh
source "$(dirname "$(readlink -f "$0")")/entorno.sh"
TOPE_GO_MB=${TOPE_GO_MB:-3072}; TOPE_MOD_MB=${TOPE_MOD_MB:-2048}; TOPE_NPM_MB=${TOPE_NPM_MB:-1024}
for n in "$TOPE_GO_MB" "$TOPE_MOD_MB" "$TOPE_NPM_MB"; do [[ $n =~ ^[0-9]+$ ]] || { echo "tope que no es número: «$n»" >&2; exit 1; }; done
ver=; case "${1:-}" in '') ;; --ver) ver=1;; *) sed -n '2,4p' "$0" >&2; exit 2;; esac
CASA=$(readlink -f "$HOME"); BASE=$CASA/.cache/tonatiuh-producto
[ "$CASA" != / ] && [ "$(readlink -f "$TONATIUH_CACHE")" = "$BASE" ] || { echo "la caché no está donde debe (¿un enlace?): no se limpia nada" >&2; exit 1; }
mb() { if [ -d "$1" ]; then du -sm "$1" | cut -f1; else echo 0; fi; }
quitar() { # ruta: solo dentro de la caché o en las carpetas de compilación de un repo nuestro
  local r; [ -e "$1" ] && [ ! -L "$1" ] || return 0
  r=$(readlink -f "$1")
  case "$r" in
    "$BASE"/go|"$BASE"/mod|"$BASE"/npm|"$BASE"/tmp/?*) ;;
    "$CASA"/tonatiuh/release/salida/?*|"$CASA"/tonatiuh/frontend/build|"$CASA"/tonatiuh/frontend/.svelte-kit) ;;
    "$CASA"/tonatiuh-wt/?*/release/salida/?*|"$CASA"/tonatiuh-wt/?*/frontend/build|"$CASA"/tonatiuh-wt/?*/frontend/.svelte-kit) ;;
    *) echo "fuera de lo nuestro, no se toca: $r" >&2; return 0;;
  esac
  echo "quita $r ($(mb "$r") MB)"; [ -z "$ver" ] || return 0
  chmod -R u+w -- "${r:?}"; rm -rf -- "${r:?}"   # la caché de módulos de Go es de solo lectura
}
compilando() { # ¿alguien usa estas cachés ahora mismo? (otra sesión a medio compilar se quedaría sin ellas)
  local p c
  for p in /proc/[0-9]*; do
    { c=$(cat "$p/comm"); } 2>/dev/null || continue
    case "$c" in go|compile|link|asm|vet|cgo|npm*) if grep -qzsF "$TONATIUH_CACHE/" "$p/environ"; then return 0; fi;; esac
  done
  return 1
}
if compilando; then echo "hay una compilación en curso: las cachés se dejan para otra vez"
else
  [ "$(mb "$GOCACHE")" -le "$TOPE_GO_MB" ] || quitar "$GOCACHE"
  [ "$(mb "$GOMODCACHE")" -le "$TOPE_MOD_MB" ] || quitar "$GOMODCACHE"
  [ "$(mb "$npm_config_cache")" -le "$TOPE_NPM_MB" ] || quitar "$npm_config_cache"
fi
while IFS= read -r -d '' f; do quitar "$f"; done < <(find "$BASE/tmp" -mindepth 1 -maxdepth 1 -mmin +120 -print0)
# el paquete instalado, el de vuelta y los anotados para deshacer el retiro no se borran aunque sean viejos: son la vuelta atrás
guardada() { # carpeta de una versión construida, raíz del repo
  local n c d=${XDG_DATA_HOME:-$CASA/.local/share}/tonatiuh/desplegada; n=$(basename "$1"); c=$(sed -n 's/^commit=//p' "$1/version.txt" 2>/dev/null || true)
  if [ -f "$d" ] && { grep -qF " $n " "$d" || { [ -n "$c" ] && grep -qE " $c\$" "$d"; }; }; then return 0; fi
  if [ -n "$c" ] && grep -qsxF "$c" "$2/release/instalada" "$CASA/tonatiuh/release/instalada"; then return 0; fi
  grep -qsxF "$n" "$CASA/antes-de-6" "$CASA/antes-de-8"
}
for raiz in "$CASA/tonatiuh" "$CASA/tonatiuh-wt"/*; do
  if [ ! -d "$raiz/release" ] || [ -L "$raiz" ] || [ ! -e "$raiz/.git" ]; then continue; fi   # solo repos
  for f in "$raiz/frontend/build" "$raiz/frontend/.svelte-kit"; do if [ -d "$f" ] && [ -n "$(find "$f" -maxdepth 0 -mtime +7)" ]; then quitar "$f"; fi; done
  if [ -d "$raiz/release/salida" ]; then   # las versiones que se pueden desplegar: se conservan las dos más nuevas
    while IFS= read -r -d '' f; do guardada "$f" "$raiz" || quitar "$f"; done < <(
      find "$raiz/release/salida" -mindepth 1 -maxdepth 1 -type d -mtime +7 -printf '%T@ %p\0' | sort -zrn | tail -zn +3 | cut -zd' ' -f2-)
    while IFS= read -r -d '' f; do quitar "$f"; done < <(find "$raiz/release/salida" -mindepth 1 -maxdepth 1 -type d -name '*-ensayo' -mtime +1 -print0)
  fi
done
for motor in docker podman; do
  if command -v "$motor" >/dev/null && "$motor" info >/dev/null 2>&1; then
    if [ -n "$ver" ]; then "$motor" image ls --filter label=proyecto=tonatiuh-producto --format "imagen $motor: {{.Repository}}:{{.Tag}} {{.Size}}"
    else "$motor" image prune -af --filter label=proyecto=tonatiuh-producto --filter until=168h >/dev/null; fi
  fi
done
mkdir -p "$GOCACHE" "$GOMODCACHE" "$GOTMPDIR"
echo "go $(mb "$GOCACHE") MB · módulos $(mb "$GOMODCACHE") MB · npm $(mb "$npm_config_cache") MB · disco libre $(df -BG --output=avail "$CASA" | tail -1 | tr -d ' ')"
