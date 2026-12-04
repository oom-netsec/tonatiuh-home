#!/bin/bash
# La matriz: corre celda.sh en serie (una VM a la vez) y deja el resultado de cada celda en release/salida/matriz-<versión>.txt.
# Uso: matriz.sh (--completa | --amd64 | --arm64 | celda…) <tonatiuh-<versión>.tar.gz>     Sale 0 solo si todas salen verdes.
set -uo pipefail
aqui=$(cd "$(dirname "$0")" && pwd)
[ $# -ge 2 ] || { sed -n '3p' "$0" >&2; exit 2; }
paquete=${*: -1}; set -- "${@:1:$#-1}"
case $1 in
  --completa) celdas=$(grep -v '^#' "$aqui/celdas.txt" | awk '{ print $1 }' | sort -t- -k2,2 -s) ;;   # amd64 primero: las arm64 son lentas
  --amd64 | --arm64) celdas=$(grep -v '^#' "$aqui/celdas.txt" | awk '{ print $1 }' | grep -- "-${1#--}$") ;;
  *) celdas=$* ;;
esac
v=$(tar -xzOf "$paquete" --wildcards '*/version.txt' | sed -n 's/^version=//p')
mkdir -p "$aqui/../salida"; r=$aqui/../salida/matriz-$v.txt
printf '# matriz %s, %s\n' "$v" "$(date -u +%Y-%m-%dT%H:%MZ)" >"$r"
rojas=0
for c in $celdas; do
  t0=$SECONDS
  if salida=$("$aqui/celda.sh" "$c" "$paquete" 2>&1); then echo "verde $c ($(((SECONDS - t0) / 60)) min)" | tee -a "$r"
  else rojas=$((rojas + 1)); echo "rojo  $c: $(grep -m1 '✗' <<<"$salida" | sed 's/^ *✗ [^:]*: //' | cut -c1-300)" | tee -a "$r"; fi
done
echo "$(grep -c '^verde' "$r") verdes, $rojas rojas → $r"
[ "$rojas" -eq 0 ]
