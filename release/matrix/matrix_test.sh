#!/bin/bash
# matrix.sh with a fake cell: green only with the 7 steps recorded, each with its evidence, and a minimum duration.
set -u
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
failures=0; ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
mkdir -p "$tmp/0.1.0" "$tmp/corrida"; printf 'version=0.1.0\ncommit=abc1234567\n' >"$tmp/0.1.0/version.txt"; tar -C "$tmp" -czf "$tmp/paquete.tar.gz" 0.1.0
# the fake cell: exits 0 and writes into pasos.tsv the steps $STEPS says (with evidence except step $MISSING)
cat >"$tmp/cell.sh" <<'C'
#!/bin/bash
d=${RUN_DIR:-$CORRIDA}/$1; mkdir -p "$d"; : >"$d/pasos.tsv"
for n in $(seq 1 "$STEPS"); do printf '%s\tstep %s\t%s\n' "$n" "$n" "$([ "$n" = "${MISSING:-0}" ] || echo "evidence $n")" >>"$d/pasos.tsv"; done
exit 0
C
chmod +x "$tmp/cell.sh"
run() { CELL=$tmp/cell.sh RUN_DIR=$tmp/corrida RESULT=$tmp/r.md "$@" "$here/matrix.sh" debian12-amd64 "$tmp/paquete.tar.gz" >/dev/null 2>&1; }
row() { grep '^| debian12-amd64 ' "$tmp/r.md"; }
rm -f "$tmp/r.md"; STEPS=7 MINIMUM=0 run env && row | grep -q '| green |' && ok "7 steps with evidence: green" || fail "7 steps: $(row)"
rm -f "$tmp/r.md"; STEPS=6 MINIMUM=0 run env; row | grep -q '| red | .*6 of 7 steps' && ok "6 steps and exits 0: red" || fail "6 steps: $(row)"
rm -f "$tmp/r.md"; STEPS=7 MISSING=4 MINIMUM=0 run env; row | grep -q '| red | .*step 4 without evidence' && ok "a step without evidence: red" || fail "no evidence: $(row)"
rm -f "$tmp/r.md"; STEPS=7 MINIMUM=60 run env; row | grep -q '| red | .*too fast' && ok "7 steps in less than the minimum: red" || fail "fast: $(row)"
# the old Spanish names still work
rm -f "$tmp/r.md"; CELDA=$tmp/cell.sh CORRIDA=$tmp/corrida RESULTADO=$tmp/r.md STEPS=7 MINIMO=0 "$here/matrix.sh" debian12-amd64 "$tmp/paquete.tar.gz" >/dev/null 2>&1
row | grep -q '| green |' && ok "CELDA, CORRIDA, RESULTADO and MINIMO still work" || fail "old names: $(row)"
# retries (RETRY): a cell that fails for an outside reason is repeated up to 3 times, and it is noted
cat >"$tmp/cell2.sh" <<'C'
#!/bin/bash
n=$(( $(cat "$RUN_DIR/attempts" 2>/dev/null || echo 0) + 1 )); echo $n >"$RUN_DIR/attempts"
d=${RUN_DIR:-$CORRIDA}/$1; mkdir -p "$d"; : >"$d/pasos.tsv"
[ $n -ge 2 ] || { echo "  ✗ $1: Error code: 500"; exit 1; }
for i in 1 2 3 4 5 6 7; do printf '%s\tstep\tevidence %s\n' "$i" "$i" >>"$d/pasos.tsv"; done
C
chmod +x "$tmp/cell2.sh"; rm -f "$tmp/r.md" "$tmp/corrida/attempts"
CELL=$tmp/cell2.sh RUN_DIR=$tmp/corrida RESULT=$tmp/r.md MINIMUM=0 RETRY=debian12-amd64 "$here/matrix.sh" debian12-amd64 "$tmp/paquete.tar.gz" >/dev/null 2>&1
row | grep -q '| green |.*attempt 2 of 3' && ok "fails and then passes: green, noting the attempt" || fail "retry: $(row)"
rm -f "$tmp/r.md" "$tmp/corrida/attempts"
CELL=$tmp/cell2.sh RUN_DIR=$tmp/corrida RESULT=$tmp/r.md MINIMUM=0 REINTENTAR=debian12-amd64 "$here/matrix.sh" debian12-amd64 "$tmp/paquete.tar.gz" >/dev/null 2>&1
row | grep -q '| green |.*attempt 2 of 3' && ok "REINTENTAR (old name) still retries" || fail "REINTENTAR: $(row)"
rm -f "$tmp/r.md" "$tmp/corrida/attempts"
CELL=$tmp/cell2.sh RUN_DIR=$tmp/corrida RESULT=$tmp/r.md MINIMUM=0 "$here/matrix.sh" debian12-amd64 "$tmp/paquete.tar.gz" >/dev/null 2>&1
row | grep -q '| red |' && ok "without RETRY, no retry" || fail "retried without being asked: $(row)"
# audit 0.4, R24: --full (or --amd64) with no cells is an error, never a green
mkdir -p "$tmp/m"; cp "$here/matrix.sh" "$tmp/m/"; printf '# no cells\n' >"$tmp/m/cells.txt"
CELL=$tmp/cell.sh RUN_DIR=$tmp/corrida RESULT=$tmp/r.md STEPS=7 MINIMUM=0 "$tmp/m/matrix.sh" --full "$tmp/paquete.tar.gz" >"$tmp/out" 2>&1 &&
  fail "--full with zero cells exited 0" || { grep -q 'no cells' "$tmp/out" && ok "--full with zero cells: an error, and it says so" || fail "zero cells, red for another reason: $(cat "$tmp/out")"; }
# audit 0.5 G3: with no RESULT, only the version being released (release/version) gets its result-<minor>.md: a package that calls
# itself an older version never rewrites that version's recorded rows. In a copy: release/version 0.5.0, a recorded result-0.4.md
mkdir -p "$tmp/g/release/matrix"; cp "$here/matrix.sh" "$tmp/g/release/matrix/"; echo 0.5.0 >"$tmp/g/release/version"
printf '| debian12-amd64 | old | green | 1 min 00 s | recorded |\n' >"$tmp/g/release/matrix/result-0.4.md"; cp "$tmp/g/release/matrix/result-0.4.md" "$tmp/r04.keep"
mkdir -p "$tmp/p4/0.4.0"; printf 'version=0.4.0\ncommit=abc1234567\n' >"$tmp/p4/0.4.0/version.txt"; tar -C "$tmp/p4" -czf "$tmp/p4.tar.gz" 0.4.0
CELL=$tmp/cell.sh RUN_DIR=$tmp/corrida STEPS=7 MINIMUM=0 "$tmp/g/release/matrix/matrix.sh" debian12-amd64 "$tmp/p4.tar.gz" >"$tmp/out" 2>&1; e=$?
[ $e = 2 ] && cmp -s "$tmp/r04.keep" "$tmp/g/release/matrix/result-0.4.md" && grep -q 'RESULT' "$tmp/out" &&
  ok "a 0.4.0 package with release/version at 0.5.0 and no RESULT: refused, result-0.4.md untouched" || fail "older package: exit $e: $(cat "$tmp/out")"
mkdir -p "$tmp/p5/0.5.0"; printf 'version=0.5.0\ncommit=abc1234567\n' >"$tmp/p5/0.5.0/version.txt"; tar -C "$tmp/p5" -czf "$tmp/p5.tar.gz" 0.5.0
CELL=$tmp/cell.sh RUN_DIR=$tmp/corrida STEPS=7 MINIMUM=0 "$tmp/g/release/matrix/matrix.sh" debian12-amd64 "$tmp/p5.tar.gz" >/dev/null 2>&1
grep -q '| green |' "$tmp/g/release/matrix/result-0.5.md" 2>/dev/null && ok "the 0.5.0 package: its row in result-0.5.md" || fail "0.5.0 package: no row in result-0.5.md"
# the result files are public and English is canonical (verification 0.5c): the header matrix.sh writes, and no Spanish in what
# matrix.sh, pi-real.sh and the cells write into a row (results, step names and details); comments aside
rm -f "$tmp/r.md"; STEPS=7 MINIMUM=0 run env
[ "$(head -4 "$tmp/r.md")" = "$(printf '# Matrix 0.1\n\n| Cell | Package | Result | Duration | Evidence |\n|---|---|---|---|---|')" ] &&
  ok "the result file's header: in English" || fail "the result file's header: $(head -4 "$tmp/r.md" | tr '\n' ' ')"
spanish=$(cd "$here" && grep -nE '# Matriz|Celda|Paquete|Resultado \||Duración|Detalle|(res=|finish |=)(verde|rojo)\b|«En tu red»' matrix.sh pi-real.sh cell.sh camera.sh from-0*.sh | grep -vE '^[^:]+:[0-9]+:[[:space:]]*#')
[ -z "$spanish" ] && ok "the matrix scripts write no Spanish into a result file" || fail "Spanish written into a result file: $spanish"
# the get: cells on Alpine: curl first, as a user must on a real (https) Release; BusyBox's wget ignores no_proxy and asked the
# laptop's proxy for the fake Release, which refused it (verification 0.5c)
get=$(sed -n '/^if \[ "$mode" = get \]; then/,/^fi/p' "$here/cell.sh")
grep -qE 'command -v curl .*apk add .*curl' <<<"$get" && ok "get: cells: curl installed first where the VM has only BusyBox's wget (Alpine)" ||
  fail "get: cells: nothing installs curl first on Alpine (BusyBox's wget ignores no_proxy)"
echo; [ "$failures" -eq 0 ] && echo "matrix: all green" || echo "matrix: $failures failed"; [ "$failures" -eq 0 ]
