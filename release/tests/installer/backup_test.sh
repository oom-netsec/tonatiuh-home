#!/bin/bash
# tonatiuh respaldar: nadie más lo puede leer ni mientras se escribe, trae todo lo necesario para restaurar (también PIN, secretos,
# certificado del MQTT y ajustes) y, si hay destinatarios age en nucleo.json, sale cifrado.
source "$(dirname "$0")/common.sh"
echo "respaldar"
preparar debian-13; con_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "instalar falló"
echo "PIN_HASH=x" >"$RAIZ/pin/pin.env"; echo "ca" >"$RAIZ/mqtt/ca.crt"; echo '{}' >"$RAIZ/settings/settings.json"
# 0.2: los bloques de los conectores (los escribe el núcleo) y sus secretos cifrados con su llave (en el almacén del recolector)
echo '{}' >"$RAIZ/settings/connectors.json"; echo x >"$RAIZ/store/connector-secrets"; echo k >"$RAIZ/store/connector-secrets.key"
tonatiuh respaldar >"$tmp/s" 2>&1 || mal "respaldar falló: $(cat "$tmp/s")"
f=$(ls "$RAIZ"/backups/tonatiuh-*.tar.gz 2>/dev/null | head -1)
[ -n "$f" ] && [ "$(stat -c %a "$f")" = 600 ] && bien "respaldo en claro, solo para root (600)" || mal "respaldo: ${f:-no hay} $(stat -c %a "$f" 2>/dev/null)"
grep -q '^ *umask 077' <(sed -n '/^respaldar() {/,/^}/p' "$PAQ/tonatiuh") && bien "umask 077 desde el principio (nunca legible a medias)" || mal "sin umask 077"
for x in pin/pin.env secrets mqtt/ca.crt settings/settings.json settings/connectors.json store/connector-secrets store/connector-secrets.key data config tonatiuh.env; do
  tar -tzf "$f" 2>/dev/null | grep -q "^$x" && bien "trae $x" || mal "no trae $x"
done
# con destinatarios age: cifrado con el age de la imagen del núcleo, sin red
sed -i 's|"recipients": \[\]|"recipients": ["age1prueba"]|' "$RAIZ/config/core.json"; : >"$LOG"
tonatiuh respaldar >"$tmp/s" 2>&1 || mal "respaldar cifrado falló: $(cat "$tmp/s")"
ls "$RAIZ"/backups/tonatiuh-*.tar.gz.age >/dev/null 2>&1 && bien "con destinatarios, sale .age" || mal "sin .age: $(ls "$RAIZ/backups")"
grep -q -- '--entrypoint /age .*core:0.1.0 -r age1prueba' "$LOG" && grep -q -- '--network none' "$LOG" && bien "cifra con el age de la imagen, sin red" || mal "age: $(grep run "$LOG")"
[ "$(ls "$RAIZ"/backups/*.tar.gz 2>/dev/null | wc -l)" = 1 ] && bien "y no deja el tar en claro" || mal "dejó un tar en claro además del .age"
fin respaldar
