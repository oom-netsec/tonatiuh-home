#!/bin/bash
# The «nothing is left» checks of a cell never read a failed SSH as «nothing» (audit 0.3): each one stops red if the SSH failed.
# And the Pi cell keeps the Pi's host key between runs (a changed key stops it), and never puts an unchecked value in a remote order.
set -u
aqui=$(cd "$(dirname "$0")" && pwd); fallos=0
for f in celda.sh pi-real.sh; do
  for v in sobra red quedan; do
    # the whole statement, from «v=$(» to the line where its $( … ) closes
    s=$(awk -v v="$v" 'index($0, v "=$(\"${S[@]}\"") { en = 1 } en { print; if ($0 ~ /\)( \|\| rojo .*)?$/ || $0 ~ /\) \|\| rojo/) exit }' "$aqui/$f")
    grep -q '|| rojo' <<<"$s" && echo "  ✓ $f: $v stops red when the SSH fails" || { echo "  ✗ $f: $v=\$(ssh …) without «|| rojo»"; fallos=1; }
  done
done
grep -q 'UserKnownHostsFile="$T/known_hosts"' "$aqui/pi-real.sh" && { echo "  ✗ pi-real.sh: the Pi's host key lives only for one run"; fallos=1; } || echo "  ✓ pi-real.sh: the Pi's host key is kept between runs"
grep -q 'PI_LLAVE_NUEVA' "$aqui/pi-real.sh" && echo "  ✓ pi-real.sh: a re-flashed Pi is accepted only on purpose (PI_LLAVE_NUEVA=1)" || { echo "  ✗ no PI_LLAVE_NUEVA"; fallos=1; }
grep -q 'no es una versión válida' "$aqui/pi-real.sh" && echo "  ✓ pi-real.sh: the version and the package name are checked before going into a remote order" || { echo "  ✗ the version goes unchecked into remote orders"; fallos=1; }
exit "$fallos"
