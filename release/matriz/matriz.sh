#!/bin/bash
# La matriz: corre celda.sh en serie (una VM a la vez), cada celda con su tope de tiempo, y deja el resultado en
# release/matriz/resultado-<versión menor>.md: celda, commit del paquete, verde o rojo, duración y, si es roja, por qué.
# Uso: matriz.sh (--completa | --amd64 | --arm64 | celda…) <tonatiuh-<versión>.tar.gz>     Sale 0 solo si todas salen verdes.
# REINTENTAR="celda…": esas celdas se repiten hasta 3 veces si fallan por algo de afuera (se anota). Topes: TOPE_AMD64 (3600 s) y TOPE_ARM64 (10800 s: arm64 va emulado). Una celda es verde solo si salió bien, dejó los 7 pasos en
# su pasos.tsv, cada uno con su evidencia, y duró al menos MINIMO segundos (60): un verde sin pasos no cuenta.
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
r=${RESULTADO:-$aqui/resultado-${v%.*}.md}
celda=${CELDA:-$aqui/celda.sh}; corrida=${CORRIDA:-$HOME/.cache/tonatiuh-producto/vm/corrida}
[ -f "$r" ] || printf '# Matriz %s\n\n| Celda | Paquete | Resultado | Duración | Detalle |\n|---|---|---|---|---|\n' "${v%.*}" >"$r"
rojas=0
for c in $celdas; do
  case $c in *-arm64) tope=${TOPE_ARM64:-10800} ;; *) tope=${TOPE_AMD64:-3600} ;; esac
  # REINTENTAR: celdas que dependen de un servidor de afuera que a veces falla (p. ej. el CDN de openSUSE): hasta 3 intentos, anotados
  intentos=1; case " ${REINTENTAR:-} " in *" $c "*) intentos=3 ;; esac
  for i in $(seq 1 "$intentos"); do
    t0=$SECONDS
    rm -f "$corrida/$c/pasos.tsv"
    salida=$(timeout "$tope" "$celda" "$c" "$paquete" 2>&1); e=$?
    [ $e -ne 0 ] || break
  done
  nota=; [ "$intentos" = 1 ] || nota=" (intento $i de $intentos)"
  seg=$((SECONDS - t0)) min=$(((SECONDS - t0) / 60))
  pasos=$(cut -f1 "$corrida/$c/pasos.tsv" 2>/dev/null | sort -un | grep -c '^[1-7]$')
  sin=$(awk -F'\t' '$3 == "" { print $1; exit }' "$corrida/$c/pasos.tsv" 2>/dev/null)
  if [ $e -eq 0 ] && [ "$pasos" = 7 ] && [ -z "$sin" ] && [ "$seg" -ge "${MINIMO:-60}" ]; then
    res=verde detalle=$(cut -f3 "$corrida/$c/pasos.tsv" | paste -sd ';' | sed 's/|/\//g' | cut -c1-300)
  elif [ $e -eq 0 ]; then
    rojas=$((rojas + 1)); res=rojo
    if [ "$pasos" != 7 ]; then detalle="salió bien pero solo hay $pasos de 7 pasos con registro"
    elif [ -n "$sin" ]; then detalle="paso $sin sin evidencia"
    else detalle="demasiado rápido ($seg s < ${MINIMO:-60} s) para ser real"; fi
  else
    rojas=$((rojas + 1)); res=rojo
    if [ $e -eq 124 ]; then detalle="pasó su tope de $((tope / 60)) min"; else detalle=$(grep -m1 '✗' <<<"$salida" | sed 's/^ *✗ [^:]*: //; s/ (diagnóstico en .*//; s/|/\//g' | cut -c1-200); fi
  fi
  grep -v "^| $c |" "$r" >"$r.n"; mv "$r.n" "$r"   # una fila por celda: la de la última corrida
  printf '| %s | %s | %s | %d min %02d s | %s%s |\n' "$c" "$commit" "$res" "$min" $((seg % 60)) "$detalle" "$nota" >>"$r"
  echo "$res $c ($min min) $detalle"
done
echo "$(grep -c '| verde |' "$r") verdes en $r; $rojas rojas en esta corrida"
[ "$rojas" -eq 0 ]
