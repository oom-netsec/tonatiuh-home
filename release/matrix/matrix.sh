#!/bin/bash
# The matrix: runs cell.sh serially (one VM at a time), each cell with its time limit, and leaves the result in
# release/matrix/result-<minor version>.md: cell, package commit, green or red, duration and, if red, why.
# Usage: matrix.sh (--full | --completa | --amd64 | --arm64 | cell…) <tonatiuh-<version>.tar.gz>     Exits 0 only if all are green.
# RETRY="cell…": those cells are repeated up to 3 times if they fail for an outside reason (it is noted). Limits: LIMIT_AMD64 (3600 s) and LIMIT_ARM64 (10800 s: arm64 is emulated). A cell is green only if it succeeded, left the 7 steps in
# its pasos.tsv, each with its evidence, and lasted at least MINIMUM seconds (60): a green without steps does not count.
# The old Spanish names still work: REINTENTAR, TOPE_AMD64, TOPE_ARM64, MINIMO, RESULTADO, CELDA, CORRIDA.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
[ $# -ge 2 ] || { sed -n '4p' "$0" >&2; exit 2; }
package=${*: -1}; set -- "${@:1:$#-1}"
case $1 in
  --full | --completa) cells=$(grep -v '^#' "$here/cells.txt" | awk '{ print $1 }' | sort -t- -k2,2 -s) ;;   # amd64 first: the arm64 ones are slow
  --amd64 | --arm64) cells=$(grep -v '^#' "$here/cells.txt" | awk '{ print $1 }' | grep -- "-${1#--}$") ;;
  *) cells=$* ;;
esac
[ -n "${cells//[[:space:]]/}" ] || { echo "matrix.sh: no cells to run ($1): a matrix with nothing in it is not a green" >&2; exit 2; }
retry=${RETRY:-${REINTENTAR:-}} minimum=${MINIMUM:-${MINIMO:-60}}
v=$(tar -xzOf "$package" --wildcards '*/version.txt' | sed -n 's/^version=//p')
commit=$(tar -xzOf "$package" --wildcards '*/version.txt' | sed -n 's/^commit=//p' | cut -c1-10)
# audit 0.5 G3: the default result file is the version being released; an older package never rewrites a recorded result-<minor>.md
[ -n "${RESULT:-${RESULTADO:-}}" ] || [ "$v" = "$(cat "$here/../version" 2>/dev/null)" ] ||
  { echo "matrix.sh: the package is $v but release/version is $(cat "$here/../version" 2>/dev/null): give RESULT=<file> to run it" >&2; exit 2; }
r=${RESULT:-${RESULTADO:-$here/result-${v%.*}.md}}
cell_sh=${CELL:-${CELDA:-$here/cell.sh}}; runs=${RUN_DIR:-${CORRIDA:-$HOME/.cache/tonatiuh-producto/vm/corrida}}
# the results file is public: English header, green/red values (result-0.1.md and result-0.2.md keep the Spanish ones they were written with)
[ -f "$r" ] || printf '# Matrix %s\n\n| Cell | Package | Result | Duration | Evidence |\n|---|---|---|---|---|\n' "${v%.*}" >"$r"
failed=0
for c in $cells; do
  case $c in *-arm64) limit=${LIMIT_ARM64:-${TOPE_ARM64:-10800}} ;; *) limit=${LIMIT_AMD64:-${TOPE_AMD64:-3600}} ;; esac
  # RETRY: cells that depend on an outside server that sometimes fails (e.g. openSUSE's CDN): up to 3 attempts, noted
  attempts=1; case " $retry " in *" $c "*) attempts=3 ;; esac
  for i in $(seq 1 "$attempts"); do
    t0=$SECONDS
    rm -f "$runs/$c/pasos.tsv"
    output=$(timeout "$limit" "$cell_sh" "$c" "$package" 2>&1); e=$?
    [ $e -ne 0 ] || break
  done
  note=; [ "$attempts" = 1 ] || note=" (attempt $i of $attempts)"
  sec=$((SECONDS - t0)) min=$(((SECONDS - t0) / 60))
  steps=$(cut -f1 "$runs/$c/pasos.tsv" 2>/dev/null | sort -un | grep -c '^[1-7]$')
  missing=$(awk -F'\t' '$3 == "" { print $1; exit }' "$runs/$c/pasos.tsv" 2>/dev/null)
  if [ $e -eq 0 ] && [ "$steps" = 7 ] && [ -z "$missing" ] && [ "$sec" -ge "$minimum" ]; then
    res=green detail=$(cut -f3 "$runs/$c/pasos.tsv" | paste -sd ';' | sed 's/|/\//g' | cut -c1-300)
  elif [ $e -eq 0 ]; then
    failed=$((failed + 1)); res=red
    if [ "$steps" != 7 ]; then detail="exited 0 but only $steps of 7 steps were recorded"
    elif [ -n "$missing" ]; then detail="step $missing without evidence"
    else detail="too fast ($sec s < $minimum s) to be real"; fi
  else
    failed=$((failed + 1)); res=red
    if [ $e -eq 124 ]; then detail="went over its limit of $((limit / 60)) min"; else detail=$(grep -m1 '✗' <<<"$output" | sed 's/^ *✗ [^:]*: //; s/ (diagnostics in .*//; s/ (diagnóstico en .*//; s/|/\//g' | cut -c1-200); fi
  fi
  grep -v "^| $c |" "$r" >"$r.n"; mv "$r.n" "$r"   # one row per cell: the one from the last run
  printf '| %s | %s | %s | %d min %02d s | %s%s |\n' "$c" "$commit" "$res" "$min" $((sec % 60)) "$detail" "$note" >>"$r"
  echo "$res $c ($min min) $detail"
done
echo "$(grep -c '| green |' "$r") green in $r; $failed red in this run"
[ "$failed" -eq 0 ]
