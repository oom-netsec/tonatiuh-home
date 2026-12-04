#!/bin/bash
# Un carril del ensayo: corre sus pruebas en orden, en SU clon del commit, y se detiene en la primera roja. Lo llama ensayar.sh. Uso: carril.sh <clon> <commit> <carril de la Pi> <prueba con argumentos>…
set -euo pipefail
cd "$1"; commit=$2; export PI_CARRIL=$3 TMPDIR=$1.tmp; shift 3; mkdir -p "$TMPDIR"
intacto() { [ "$(git rev-parse HEAD)" = "$commit" ] && [ -z "$(git status --porcelain)" ] || { echo "el árbol ensayado cambió a media corrida: sin sello" >&2; git status --short | head >&2; exit 1; }; }
for p in "$@"; do
  intacto; echo "== $p"; t=$SECONDS
  # shellcheck disable=SC2086
  release/pruebas/$p
  echo "-- $p: $(( (SECONDS - t) / 60 )) min $(( (SECONDS - t) % 60 )) s"; echo "$(date +%T) ✓ $p ($(( (SECONDS - t) / 60 )) min)" >&3
done
intacto
