#!/bin/bash
# La matriz: corre celda.sh en serie (una VM a la vez), cada celda con su tope de tiempo, y deja el resultado en
# release/matriz/resultado-<versión menor>.md: celda, commit del paquete, verde o rojo, duración y, si es roja, por qué.
# Uso: matriz.sh (--completa | --amd64 | --arm64 | celda…) <tonatiuh-<versión>.tar.gz>     Sale 0 solo si todas salen verdes.
# Topes: TOPE_AMD64 (3600 s) y TOPE_ARM64 (10800 s: arm64 va emulado).
set -uo pipefail
aqui=$(cd "$(dirname "$0")" && pwd)
[ $# -ge 2 ] || { sed -n '4p' "$0" >&2; exit 2; }
paquete=${*: -1}; set -- "${@:1:$#-1}"
case $1 in
  --completa) celdas=$(grep -v '^#' "$aqui/celdas.txt" | awk '{ print $1 }' | sort -t- -k2,2 -s) ;;   # amd64 primero: las arm64 son lentas
  --amd64 | --arm64) celdas=$(grep -v '^#' "$aqui/celdas.txt" | awk '{ print $1 }' | grep -- "-${1#--}$") ;;
  *) celdas=$* ;;
esac
v=$(tar -xzOf "$paquete" --wildcards '*/version.txt' | sed -n 's/^version=//p')
commit=$(tar -xzOf "$paquete" --wildcards '*/version.txt' | sed -n 's/^commit=//p' | cut -c1-10)
r=$aqui/resultado-${v%.*}.md
[ -f "$r" ] || printf '# Matriz %s\n\n| Celda | Paquete | Resultado | Duración | Detalle |\n|---|---|---|---|---|\n' "${v%.*}" >"$r"
rojas=0
for c in $celdas; do
  case $c in *-arm64) tope=${TOPE_ARM64:-10800} ;; *) tope=${TOPE_AMD64:-3600} ;; esac
  t0=$SECONDS
  salida=$(timeout "$tope" "$aqui/celda.sh" "$c" "$paquete" 2>&1); e=$?
  min=$(((SECONDS - t0) / 60))
  if [ $e -eq 0 ]; then res=verde detalle=
  else
    rojas=$((rojas + 1)); res=rojo
    if [ $e -eq 124 ]; then detalle="pasó su tope de $((tope / 60)) min"; else detalle=$(grep -m1 '✗' <<<"$salida" | sed 's/^ *✗ [^:]*: //; s/ (diagnóstico en .*//; s/|/\//g' | cut -c1-200); fi
  fi
  grep -v "^| $c |" "$r" >"$r.n"; mv "$r.n" "$r"   # una fila por celda: la de la última corrida
  printf '| %s | %s | %s | %s min | %s |\n' "$c" "$commit" "$res" "$min" "$detalle" >>"$r"
  echo "$res $c ($min min) $detalle"
done
echo "$(grep -c '| verde |' "$r") verdes en $r; $rojas rojas en esta corrida"
[ "$rojas" -eq 0 ]
