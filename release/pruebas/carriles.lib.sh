# shellcheck shell=bash
# Varias órdenes a la vez, cada una en su grupo. Una roja (o que no llegue a decir que terminó) detiene a las demás. Uso: source; CARRILES_D=<carpeta>; lanzar <nombre> orden…; esperar
# El código que cuenta es el que cada carril ESCRIBE al terminar, no el que se espera: con «bash -m», setsid se bifurca y lo que se espera sale en 0 enseguida.
set +m
declare -A CARRIL=(); CARRILES=()
lanzar() { # nombre, orden…  (salida a $CARRILES_D/<nombre>.log; el descriptor 3 de la orden es el 4 de quien llama)
  local n=$1; shift; CARRILES+=("$n"); rm -f "${CARRILES_D:?}/$n.fin"
  # shellcheck disable=SC2016
  setsid bash -c 'f=$1; shift; c=0; "$@" || c=$?; echo "terminé: $c" >"$f.nuevo"; mv -T "$f.nuevo" "$f"; exit "$c"' _ "$CARRILES_D/$n.fin" "$@" >"$CARRILES_D/$n.log" 2>&1 3>&4 & CARRIL[$!]=$n; }
detener_carriles() { local p; for p in "${!CARRIL[@]}"; do kill -TERM -- "-$p" 2>/dev/null || true; done; wait 2>/dev/null || true; CARRIL=(); }
esperar() { # 0 solo si todos escribieron «terminé: 0». En ROJA queda el primero que no
  local cual n; ROJA=
  while [ "${#CARRIL[@]}" -gt 0 ]; do
    wait -n -p cual "${!CARRIL[@]}" || true
    n=${CARRIL[$cual]}; unset "CARRIL[$cual]"
    [ "$(cat "$CARRILES_D/$n.fin" 2>/dev/null)" = "terminé: 0" ] || { ROJA=$n; break; }
  done
  detener_carriles
  if [ -z "$ROJA" ]; then for n in "${CARRILES[@]}"; do [ "$(cat "$CARRILES_D/$n.fin" 2>/dev/null)" = "terminé: 0" ] || ROJA=$n; done; fi
  [ -z "$ROJA" ] && [ "${#CARRILES[@]}" -gt 0 ]
}
