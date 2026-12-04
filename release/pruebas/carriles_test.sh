#!/bin/bash
# carriles.lib.sh: nunca da por bueno un carril rojo, muerto o que no terminó; tampoco con «bash -m». Uso: carriles_test.sh [otra lib]
# shellcheck disable=SC2015,SC2016
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"; L=$(readlink -f "${1:-carriles.lib.sh}"); T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; exit 1; }
corre() { # opción de bash, órdenes de los carriles… → código
  local m=$1 c=0; shift; printf 'set -euo pipefail\nexec 4>&1\nCARRILES_D=%q\nsource %q\n' "$T" "$L" >"$T/g"; local i=0 o; for o in "$@"; do i=$((i+1)); printf 'lanzar c%s bash -c %q\n' $i "$o" >>"$T/g"; done; echo 'esperar || { echo "roja: $ROJA"; exit 1; }' >>"$T/g"
  # «-m» solo tiene efecto con terminal: se le da una
  if [ -n "$m" ]; then timeout 30 python3 -I -c 'import os, pty, sys; sys.exit(os.waitstatus_to_exitcode(pty.spawn(sys.argv[1:])))' bash -m "$T/g" >"$T/s" 2>&1 </dev/null || c=$?; grep -q 'no job control' "$T/s" && { echo "sin control de trabajos: no prueba nada"; return; }
  else timeout 30 bash "$T/g" >"$T/s" 2>&1 || c=$?; fi; echo $c; }
for m in "" "-m"; do
  [ "$(corre "$m" 'sleep 0.3' 'true' 'sleep 0.6')" = 0 ] || mal "bash $m: tres verdes y dijo rojo: $(cat "$T/s")"
  [ "$(corre "$m" 'sleep 0.3; exit 3' 'true' 'sleep 0.6')" = 1 ] && grep -q 'roja: c1' "$T/s" || mal "bash $m: selló un carril rojo"
  [ "$(corre "$m" 'true' 'true' 'sleep 0.4; exit 1')" = 1 ] || mal "bash $m: el último rojo pasó"
  [ "$(corre "$m" 'true' 'sleep 0.2; kill -9 $PPID')" = 1 ] || mal "bash $m: un carril muerto pasó"
  t=$SECONDS; rm -f "$T/vivo"; [ "$(corre "$m" 'exit 1' "trap 'exit 0' TERM; sleep 2 & wait; sleep 15; touch $T/vivo")" = 1 ] || mal "bash $m: rojo con otro corriendo"; [ $((SECONDS - t)) -lt 10 ] && [ ! -e "$T/vivo" ] || mal "bash $m: no detuvo a los demás"
  [ "$(corre "$m")" = 1 ] || mal "bash $m: sin carriles dijo verde"
  bien "carriles${m:+ con bash $m}: rojo, muerto o sin terminar nunca es verde; detiene a los demás"
done
