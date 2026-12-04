#!/bin/bash
# Baja las imágenes base de la matriz (celdas.txt) a ~/.cache/tonatiuh-producto/vm y comprueba cada una contra la suma que publica su
# proyecto (sha256 o sha512, el archivo que haya junto a ella). La sha256 queda en imagenes.sha256; una imagen que ya está y coincide
# no se vuelve a bajar. Uso: traer.sh [filtro]   (p. ej. «amd64»; sin filtro, todas)
set -euo pipefail
aqui=$(cd "$(dirname "$0")" && pwd)
d=$HOME/.cache/tonatiuh-producto/vm; mkdir -p "$d"
fijas=$aqui/imagenes.sha256; touch "$fijas"
# oficial <url>: «algoritmo hash» de la suma publicada para ese archivo, o nada
oficial() {
  local u=$1 n dir s
  n=${u##*/}; dir=${u%/*}
  for s in "$u.sha256" "$u.SHA256" "$u.sha512" "$u.CHECKSUM" "$dir/SHA256SUMS" "$dir/SHA512SUMS" "$dir/CHECKSUM" \
    "$dir/$(curl -fsSL --max-time 30 "$dir/" 2>/dev/null | grep -oE '[A-Za-z0-9._-]+-CHECKSUM' | head -1)"; do
    # la suma de un solo archivo a veces viene sin su nombre; en una lista, se busca el renglón del archivo
    curl -fsSL --max-time 30 "$s" 2>/dev/null | tr -d '\r' | { case $s in "$u".*) cat ;; *) grep -F "$n" ;; esac; } | grep -oE '\b[0-9a-f]{128}\b|\b[0-9a-f]{64}\b' | head -1 |
      awk '{ print (length($1) == 128 ? "sha512" : "sha256"), $1 }' | grep . && return 0
  done
  return 1
}
grep -v '^#' "$aqui/celdas.txt" | grep -- "${1:-}" | while read -r celda url; do
  f=$d/$celda.${url##*.}
  if [ -f "$f" ] && grep -q " $celda " "$fijas"; then echo "  = $celda"; continue; fi
  o=$(oficial "$url") || { echo "  ✗ $celda: su proyecto no publica una suma que encuentre; no se baja" >&2; exit 1; }
  curl -fSL --retry 3 --proto '=https' --max-time 3600 -o "$f.parte" "$url"
  [ "$("${o%% *}sum" "$f.parte" | cut -d' ' -f1)" = "${o#* }" ] || { rm -f "$f.parte"; echo "  ✗ $celda: la suma no coincide con la oficial" >&2; exit 1; }
  mv "$f.parte" "$f"
  grep -v " $celda " "$fijas" >"$fijas.n" || true
  printf '%s %s %s\n' "$(sha256sum "$f" | cut -d' ' -f1)" "$celda" "$url" >>"$fijas.n"; sort -k2 "$fijas.n" >"$fijas"; rm "$fijas.n"
  echo "  ✓ $celda (${o%% *} oficial)"
done
