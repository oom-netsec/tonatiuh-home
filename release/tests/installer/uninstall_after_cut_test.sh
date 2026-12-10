#!/bin/bash
# A cut (kill -9) halfway through installing, at each call to the engine: uninstalling undoes exactly what was left in the
# manifest. With --borrar-datos the system is back as before; what is foreign is never touched.
source "$(dirname "$0")/common.sh"
echo "uninstall after a cut"
# how many engine calls a complete install makes
setup debian-13; with_docker; tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1; total=$(grep -c '^docker ' "$LOG")
for n in $(seq 1 "$total"); do
  setup debian-13; with_docker; echo "foreign-image:1" >"$STATE/images"; before=$(snapshot)
  echo "$n" >"$STATE/cut"
  setsid "${SH:-sh}" "$PKG/tonatiuh" instalar --si --cortafuegos no >/dev/null 2>&1; rm "$STATE/cut"
  if [ ! -f "$ROOT/install.json" ]; then
    [ "$(snapshot)" = "$before" ] && ok "cut at call $n: before recording anything, nothing changed" || fail "cut $n: changed something without a manifest"
    continue
  fi
  echo "borrar datos" >"$TONATIUH_TTY"
  tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || fail "cut $n: uninstall failed"
  if [ "$(snapshot)" = "$before" ] && grep -qx 'foreign-image:1' "$STATE/images" && ! grep -q tonatiuh-producto "$STATE/images"; then
    ok "cut at call $n of $total: left as it was"
  else fail "cut $n: $(diff <(echo "$before") <(snapshot) | head -5) $(cat "$STATE/images")"; fi
done
finish "uninstall after a cut"
