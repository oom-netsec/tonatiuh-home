#!/bin/bash
# shellcheck disable=SC2012
# Hace de docker, sync, cp, mv, rm, ln y tar en la prueba de cortes: cada llamada cuenta y, en la número $MATAR_EN, mata al que despliega.
E=/estado; yo=$(basename "$0"); R=/opt/tonatiuh
if [ -n "${MATAR_EN:-}" ]; then
  exec 8>$E/cuenta.candado; flock 8; n=$(( $(cat $E/cuenta 2>/dev/null || echo 0) + 1 )); echo $n >$E/cuenta; flock -u 8
  if [ "$n" = "$MATAR_EN" ]; then kill -9 -- "-$(cut -d' ' -f5 /proc/$$/stat)"; sleep 5; fi
  if [ "$n" -gt "$MATAR_EN" ]; then exit 1; fi
fi
if [ "$yo" != docker ]; then PATH=${PATH#*:} exec "$yo" "$@"; fi
echo "$*" >>$E/orden; corre=$(cat $E/corre 2>/dev/null)
case "$1 ${2:-}" in
  "version "*) echo 1.50;;
  "info "*) cat $E/memoria 2>/dev/null || echo true;;
  "load "*) ;;
  "image inspect") printf 'capa';;
  "image ls") ls $R/versiones | sed 's|^|tonatiuh/nucleo:|';;
  "image "*) ;;
  "ps "*) if [ -s $E/puerto ]; then case "$*" in *Ports*) cat $E/puerto;; esac; fi; if [ -n "$corre" ]; then for i in 1 2 3 4 5 6; do case "$*" in *Image*) echo "tonatiuh/nucleo:$corre";; *) echo c$i;; esac; done; fi;;
  "inspect "*) case "$*" in *"{{.State.Health.Status}}") case "$corre" in *mala*) echo unhealthy;; *) echo healthy;; esac; exit 0;; *"{{.RestartCount}}") case "$*" in *Health*) ;; *) cat $E/reinicios 2>/dev/null || echo 0; exit 0;; esac;; esac; case "$corre" in *mala*) echo "unhealthy 3";; *) n=$(cat $E/reinicios 2>/dev/null || echo 0); echo "healthy $n"; if [ -f $E/reinicia ]; then echo $((n+1)) >$E/reinicios; fi;; esac;;
  "run "*) case " $* " in *" -importar "*) for x in "$@"; do case "$x" in *:/datos) D=${x%:*};; *:/entrada) N=${x%:*};; esac; done
      if grep -q importado "$D/inventario" 2>/dev/null; then echo "ya hay inventario" >&2; exit 1; fi; echo importado >"$D/inventario"; touch $E/guardado
      if [ -f $E/corta-tras-guardar ]; then kill -9 -- "-$(cut -d' ' -f5 /proc/$$/stat)"; sleep 5; fi; cat $E/protegidos 2>/dev/null >"$N/protegidos.json" || echo '{"Gi0/3":"x"}' >"$N/protegidos.json"; exit 0;; esac
    for x in "$@"; do case "$x" in *:/previo:ro) f=${x%%:*}/copia.db; if [ -f "$f" ]; then sha256sum <"$f" >$E/copia; fi;; esac; done; if [ -f $E/una-vez ]; then exit 1; fi; case " $* " in *" -maqueta "*) [ -z "$corre" ] || { echo "detén el núcleo primero" >&2; exit 1; };; esac;;
  "update "*) echo unless-stopped >$E/reinicio;;
  "compose version") ;;
  compose*)
    v=$TONATIUH_VERSION
    case " $* " in
      *" config "*) printf '{"services":{"puerta":{"ports":[{"published":"%s","protocol":"tcp"}]}}}' "$(cat "$R/versiones/$v/puerto" 2>/dev/null || echo 18443)";;
      *" up "*) if [ -f $E/ocupados ] && grep -qx "$RED_BASE" $E/ocupados; then echo "conflicts with network x: networks have overlapping IPv4" >&2; exit 1; fi
        if [ -f $E/puerto ]; then echo "Error response from daemon: Bind for 0.0.0.0:8555 failed: port is already allocated" >&2; exit 1; fi
        echo "$v" >$E/corre; echo "${TONATIUH_REINICIO:-unless-stopped}" >$E/reinicio
        [ "$(cat $R/datos/forma)" -le "${v##*-v}" ] || { echo "$v no entiende datos de forma $(cat $R/datos/forma)" >>$E/quejas; exit 1; }
        echo "${v##*-v}" >$R/datos/forma; echo "arrancó $v" >>$R/datos/diario
        case "$v" in *mala*) exit 1;; esac;;
      *" stop "*|*" down "*) : >$E/corre;;
      *" ps "*) if [ "$corre" = "$v" ]; then printf 'c1\nc2\nc3\nc4\nc5\nc6\n'; fi;;
    esac;;
esac
exit 0
