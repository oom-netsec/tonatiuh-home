#!/bin/bash
# En una Pi grabada con la imagen de SD, «tonatiuh estado» repite la nota del primer arranque (/boot/firmware): el código y la
# huella, o por qué falló la instalación, aunque Tonatiuh todavía no esté instalado.
source "$(dirname "$0")/common.sh"
echo "estado con la imagen de SD"
preparar debian-13; mkdir -p "$SIS/boot/firmware"
printf 'Tonatiuh 9.9.9: la instalación falló; se vuelve a intentar sola.\n\ntonatiuh: el motor no contesta\n' >"$SIS/boot/firmware/tonatiuh-primer-arranque.txt"
tonatiuh estado >"$tmp/s" 2>&1
grep -q 'la instalación falló' "$tmp/s" && grep -q 'el motor no contesta' "$tmp/s" && bien "sin instalar, repite por qué falló" || mal "estado: $(cat "$tmp/s")"
preparar debian-13; mkdir -p "$SIS/boot/firmware"; con_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1
printf 'Tonatiuh 9.9.9\nOne-time code / Código de un uso:   QWERTY23\n' >"$SIS/boot/firmware/tonatiuh-primer-arranque.txt"; echo QWERTY23 >"$RAIZ/datos/primer-arranque.txt"
tonatiuh estado >"$tmp/s" 2>&1; grep -q 'QWERTY23' "$tmp/s" && bien "instalado, la repite también" || mal "estado: $(cat "$tmp/s")"
preparar debian-13; con_docker; tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1
tonatiuh estado >"$tmp/s" 2>&1 && ! grep -q 'primer-arranque.txt' "$tmp/s" && bien "sin imagen de SD, nada de eso" || mal "estado: $(cat "$tmp/s")"
# el código ya se usó (el núcleo lo borra al terminar el asistente) o venció (24 h): estado no lo repite
preparar debian-13; mkdir -p "$SIS/boot/firmware"; con_docker; tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1
printf 'Tonatiuh 9.9.9\nOne-time code / Código de un uso:   QWERTY23\n' >"$SIS/boot/firmware/tonatiuh-primer-arranque.txt"
tonatiuh estado >"$tmp/s" 2>&1; ! grep -q 'QWERTY23' "$tmp/s" && grep -q 'ya se usó' "$tmp/s" && bien "con el código usado, no lo repite" || mal "usado: $(grep -i 'code\|código' "$tmp/s")"
echo QWERTY23 >"$RAIZ/datos/primer-arranque.txt"; printf '{"hash":"x","creado":%s,"terminado":false}\n' "$(( $(date +%s) - 25 * 3600 ))" >"$RAIZ/datos/primer-arranque.json"
tonatiuh estado >"$tmp/s" 2>&1; ! grep -q 'QWERTY23' "$tmp/s" && grep -q 'venció' "$tmp/s" && bien "con el código vencido (más de 24 h), no lo repite" || mal "vencido: $(grep -i 'code\|código' "$tmp/s")"
printf '{"hash":"x","creado":%s,"terminado":false}\n' "$(date +%s)" >"$RAIZ/datos/primer-arranque.json"
tonatiuh estado >"$tmp/s" 2>&1; grep -q 'QWERTY23' "$tmp/s" && bien "con el código vigente, sí lo da" || mal "vigente: $(cat "$tmp/s")"
fin "estado con la imagen de SD"
