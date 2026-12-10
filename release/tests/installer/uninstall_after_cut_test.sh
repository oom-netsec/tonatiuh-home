#!/bin/bash
# Un corte (kill -9) a la mitad de instalar, en cada llamada al motor: desinstalar deshace exactamente lo que quedó en el
# manifiesto. Con --borrar-datos el sistema vuelve a estar como antes; lo ajeno nunca se toca.
source "$(dirname "$0")/common.sh"
echo "desinstalar tras un corte"
# cuántas llamadas al motor hace una instalación completa
preparar debian-13; con_docker; tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1; total=$(grep -c '^docker ' "$LOG")
for n in $(seq 1 "$total"); do
  preparar debian-13; con_docker; echo "imagen-ajena:1" >"$ESTADO/imagenes"; antes=$(foto)
  echo "$n" >"$ESTADO/corte"
  setsid "${SH:-sh}" "$PAQ/tonatiuh" instalar --si --cortafuegos no >/dev/null 2>&1; rm "$ESTADO/corte"
  if [ ! -f "$RAIZ/instalacion.json" ]; then
    [ "$(foto)" = "$antes" ] && bien "corte en la llamada $n: antes de anotar nada, nada cambió" || mal "corte $n: cambió algo sin manifiesto"
    continue
  fi
  echo "borrar datos" >"$TONATIUH_TTY"
  tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || mal "corte $n: desinstalar falló"
  if [ "$(foto)" = "$antes" ] && grep -qx 'imagen-ajena:1' "$ESTADO/imagenes" && ! grep -q tonatiuh-producto "$ESTADO/imagenes"; then
    bien "corte en la llamada $n de $total: queda como estaba"
  else mal "corte $n: $(diff <(echo "$antes") <(foto) | head -5) $(cat "$ESTADO/imagenes")"; fi
done
fin "desinstalar tras un corte"
