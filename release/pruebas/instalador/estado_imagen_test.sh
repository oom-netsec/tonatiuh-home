#!/bin/bash
# En una Pi grabada con la imagen de SD, «tonatiuh estado» repite la nota del primer arranque (/boot/firmware): el código y la
# huella, o por qué falló la instalación, aunque Tonatiuh todavía no esté instalado.
source "$(dirname "$0")/comun.sh"
echo "estado con la imagen de SD"
preparar debian-13; mkdir -p "$SIS/boot/firmware"
printf 'Tonatiuh 9.9.9: la instalación falló; se vuelve a intentar sola.\n\ntonatiuh: el motor no contesta\n' >"$SIS/boot/firmware/tonatiuh-primer-arranque.txt"
tonatiuh estado >"$tmp/s" 2>&1
grep -q 'la instalación falló' "$tmp/s" && grep -q 'el motor no contesta' "$tmp/s" && bien "sin instalar, repite por qué falló" || mal "estado: $(cat "$tmp/s")"
preparar debian-13; mkdir -p "$SIS/boot/firmware"; con_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1
printf 'Tonatiuh 9.9.9\nCódigo de un uso / One-time code:   QWERTY23\n' >"$SIS/boot/firmware/tonatiuh-primer-arranque.txt"
tonatiuh estado >"$tmp/s" 2>&1; grep -q 'QWERTY23' "$tmp/s" && bien "instalado, la repite también" || mal "estado: $(cat "$tmp/s")"
preparar debian-13; con_docker; tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1
tonatiuh estado >"$tmp/s" 2>&1 && ! grep -q 'primer-arranque.txt' "$tmp/s" && bien "sin imagen de SD, nada de eso" || mal "estado: $(cat "$tmp/s")"
fin "estado con la imagen de SD"
